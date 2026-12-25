package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"keben/internal/safety"
)

const (
	maxMoodContextTagRunes    = 64
	maxMoodNoteRunes          = 500
	defaultWellnessLimit      = 50
	maxWellnessLimit          = 200
	defaultSummaryDays        = 14
	MaxSummaryDays            = 90
	minSchoolMoodStudents     = 10
	minDailyMoodStudents      = 3
	moodTrendLookbackLimit    = 7
	moodTrendQueryLimit       = 14
	moodTrendRecencyWindow    = 21 * 24 * time.Hour
	moodContextClusterWindow  = 14 * 24 * time.Hour
	moodContextClusterMinLow  = 3
	moodEWMAAlpha             = 0.45
	moodEWMADecayDays         = 3.5
	moodEWMALowThreshold      = 2.15
	moodBaselineMinMean       = 3.5
	moodBaselineMinDrop       = 1.8
	who5CounselorThreshold    = 12
	who5DeteriorationMaxScore = 16
	who5DeteriorationMinDrop  = 4
	who5SevereDropMin         = 6
	who5SevereDropMaxScore    = 18
	who5ComparisonMaxAge      = 180 * 24 * time.Hour
)

type MoodCheckinInput struct {
	MoodLevel  int    `json:"mood_level"`
	ContextTag string `json:"context_tag,omitempty"`
	Note       string `json:"note,omitempty"`
}

type MoodCheckinResult struct {
	Checkin        MoodCheckin `json:"checkin"`
	SuggestSupport bool        `json:"suggest_support"`
}

type WHO5Input struct {
	Q1 *int `json:"q1"`
	Q2 *int `json:"q2"`
	Q3 *int `json:"q3"`
	Q4 *int `json:"q4"`
	Q5 *int `json:"q5"`
}

type WHO5Result struct {
	Assessment         WHO5Assessment `json:"assessment"`
	SuggestCounselor   bool           `json:"suggest_counselor"`
	GuidanceNote       string         `json:"guidance_note"`
	PreviousTotalScore *int           `json:"previous_total_score,omitempty"`
	PreviousCreatedAt  string         `json:"previous_created_at,omitempty"`
	ScoreDelta         *int           `json:"score_delta,omitempty"`
	Deteriorated       bool           `json:"deteriorated,omitempty"`
}

type DailyMoodStat struct {
	Date         string  `json:"date"`
	AvgMood      float64 `json:"avg_mood"`
	CheckinCount int     `json:"checkin_count"`
}

type SchoolMoodSummary struct {
	SchoolID         string          `json:"school_id"`
	Days             int             `json:"days"`
	MinStudents      int             `json:"min_students"`
	SufficientSample bool            `json:"sufficient_sample"`
	UniqueStudents   int             `json:"unique_students,omitempty"`
	Daily            []DailyMoodStat `json:"daily"`
}

type rawRecentMoodRow struct {
	level int
	tag   string
	tsRaw string
}

type createMoodCheckinOp struct {
	studentID       string
	schoolID        string
	nullableSchool  sql.NullString
	trendQueryLimit int
	checkin         MoodCheckin
	rawRecent       []rawRecentMoodRow
	checkinNowUTC   time.Time
}

func (s *Store) execCreateMoodCheckinConn(ctx context.Context, _ *sql.Conn, op *createMoodCheckinOp) error {
	op.rawRecent = op.rawRecent[:0]
	wallNow := time.Now().UTC()
	if op.trendQueryLimit > 1 {
		latestCreatedAt := ""
		rows, err := s.stmts.recentMoodLevels.QueryContext(
			ctx,
			op.studentID,
			op.trendQueryLimit-1,
		)
		if err != nil {
			return err
		}
		var row rawRecentMoodRow
		dest := [3]any{&row.level, &row.tag, &row.tsRaw}
		destSlice := dest[:]
		for rows.Next() {
			if err := rows.Scan(destSlice...); err != nil {
				_ = rows.Close()
				return err
			}
			if latestCreatedAt == "" {
				latestCreatedAt = row.tsRaw
			}
			op.rawRecent = append(op.rawRecent, row)
		}
		rowsErr := rows.Err()
		_ = rows.Close()
		if rowsErr != nil {
			return rowsErr
		}
		op.checkinNowUTC = clampMonotonicTime(wallNow, latestCreatedAt)
		s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
			kind:     floorKindMood,
			key:      op.studentID,
			microUTC: op.checkinNowUTC.UTC().Truncate(time.Microsecond).UnixMicro(),
		})
	} else {
		candidate, ok := s.tryClampWriteFloorFast(floorKindMood, op.studentID, wallNow)
		if ok {
			op.checkinNowUTC = candidate
		} else {
			var latestCreatedAt string
			if s.stmts.rawLatestMoodCheckinCreatedAtTx != nil {
				raw := s.stmts.rawLatestMoodCheckinCreatedAtTx
				raw.args[0].Value = op.studentID
				queryErr := raw.queryOne(ctx, 1, raw.dest[:1])
				latestCreatedAt = driverValueString(raw.dest[0])
				raw.clearDest(1)
				if queryErr != nil && !errors.Is(queryErr, sql.ErrNoRows) {
					return queryErr
				}
			} else {
				queryErr := s.stmts.latestMoodCheckinCreatedAtTx.QueryRowContext(ctx, op.studentID).Scan(&latestCreatedAt)
				if queryErr != nil && !errors.Is(queryErr, sql.ErrNoRows) {
					return queryErr
				}
			}
			op.checkinNowUTC = s.recordWriteFloorRaw(floorKindMood, op.studentID, candidate, latestCreatedAt)
		}
	}

	op.checkin.CreatedAt = FormatTime(op.checkinNowUTC)

	if s.stmts.rawInsertMoodCheckin != nil {
		raw := s.stmts.rawInsertMoodCheckin
		raw.args[0].Value = op.checkin.ID
		raw.args[1].Value = op.checkin.UserID
		if op.schoolID != "" {
			raw.args[2].Value = op.schoolID
		} else {
			raw.args[2].Value = nil
		}
		raw.args[3].Value = driverValueForSmallInt(op.checkin.MoodLevel)
		raw.args[4].Value = driverValueForString(op.checkin.ContextTag)
		raw.args[5].Value = driverValueForString(op.checkin.Note)
		raw.args[6].Value = op.checkin.CreatedAt
		return raw.execArgs(ctx, 7)
	}

	if _, err := s.stmts.insertMoodCheckin.ExecContext(
		ctx,
		op.checkin.ID,
		op.checkin.UserID,
		op.nullableSchool,
		op.checkin.MoodLevel,
		op.checkin.ContextTag,
		op.checkin.Note,
		op.checkin.CreatedAt,
	); err != nil {
		return err
	}
	return nil
}

func (s *Store) postCommitCreateMoodCheckin(op *createMoodCheckinOp) {
	if s.readCache != nil {
		s.readCache.userMoodVer.bump(op.studentID)
		if op.schoolID != "" {
			s.readCache.schoolMoodVer.bump(op.schoolID)
		}
	}
}

func (s *Store) CreateMoodCheckin(ctx context.Context, student User, in MoodCheckinInput) (MoodCheckinResult, error) {
	if student.Role != RoleStudent {
		return MoodCheckinResult{}, fmt.Errorf("%w: only students can submit mood check-ins", ErrForbidden)
	}
	studentID := strings.TrimSpace(student.ID)
	if studentID == "" {
		return MoodCheckinResult{}, fmt.Errorf("%w: student id is required", ErrValidation)
	}
	if in.MoodLevel < 1 || in.MoodLevel > 5 {
		return MoodCheckinResult{}, fmt.Errorf("%w: mood_level must be between 1 and 5", ErrValidation)
	}

	contextTag := strings.TrimSpace(in.ContextTag)
	if utf8.RuneCountInString(contextTag) > maxMoodContextTagRunes {
		return MoodCheckinResult{}, fmt.Errorf("%w: context_tag must be at most %d characters", ErrValidation, maxMoodContextTagRunes)
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxMoodNoteRunes {
		return MoodCheckinResult{}, fmt.Errorf("%w: note must be at most %d characters", ErrValidation, maxMoodNoteRunes)
	}

	checkinID, err := NewID("chk")
	if err != nil {
		return MoodCheckinResult{}, err
	}

	schoolID := strings.TrimSpace(student.SchoolID)
	var nullableSchool sql.NullString
	if schoolID != "" {
		nullableSchool = sql.NullString{String: schoolID, Valid: true}
	}

	noteDistressed := safety.AnalyzeWellnessNote(note)
	trendQueryLimit := 0
	needContextKeys := false
	currentContextKey := ""
	if !noteDistressed && in.MoodLevel <= 3 {
		if in.MoodLevel == 3 {
			trendQueryLimit = 3
		} else {
			currentContextKey = normalizeMoodContextTag(contextTag)
			if currentContextKey != "" {
				trendQueryLimit = moodTrendQueryLimit
				needContextKeys = true
			} else {
				trendQueryLimit = moodTrendLookbackLimit
			}
		}
	}

	op := createMoodCheckinOp{
		studentID:       studentID,
		schoolID:        schoolID,
		nullableSchool:  nullableSchool,
		trendQueryLimit: trendQueryLimit,
		checkin: MoodCheckin{
			ID:         checkinID,
			UserID:     studentID,
			SchoolID:   schoolID,
			MoodLevel:  in.MoodLevel,
			ContextTag: contextTag,
			Note:       note,
		},
	}
	if trendQueryLimit > 1 {
		op.rawRecent = make([]rawRecentMoodRow, 0, trendQueryLimit-1)
	}

	var lb leaderWriteBatch
	started, beginErr := s.tryBeginLeaderWrite(ctx, &lb, cacheDomainMood)
	if beginErr != nil {
		return MoodCheckinResult{}, beginErr
	}
	if started {
		defer s.finishLeaderWrite(&lb)
		opErr := s.execCreateMoodCheckinConn(ctx, s.writeConn, &op)
		committed, commitErr := s.commitLeaderWrite(ctx, &lb, cacheDomainMood, opErr)
		if commitErr != nil {
			return MoodCheckinResult{}, commitErr
		}
		if committed {
			s.postCommitCreateMoodCheckin(&op)
		}
		s.finishLeaderWrite(&lb)
	} else {
		if err := enqueueWriteConnOp(s, ctx, cacheDomainMood, cacheDomainMood, &op, (*Store).execCreateMoodCheckinConn, (*Store).postCommitCreateMoodCheckin); err != nil {
			return MoodCheckinResult{}, err
		}
	}

	checkin := op.checkin
	rawRecent := op.rawRecent
	checkinNowUTC := op.checkinNowUTC

	var recentSamples []moodTrendSample
	if trendQueryLimit > 0 {
		recentSamples = make([]moodTrendSample, 0, len(rawRecent)+1)
		var curCtxKey string
		if needContextKeys && checkin.MoodLevel <= 2 && contextTag != "" {
			curCtxKey = currentContextKey
		}
		recentSamples = append(recentSamples, moodTrendSample{
			level:      checkin.MoodLevel,
			contextKey: curCtxKey,
			createdAt:  checkinNowUTC,
		})
		for _, row := range rawRecent {
			parsedAt, _ := ParseTime(row.tsRaw)
			var contextKey string
			if needContextKeys && row.level <= 2 && row.tag != "" {
				if row.tag == contextTag {
					contextKey = currentContextKey
				} else {
					contextKey = normalizeMoodContextTag(row.tag)
				}
			}
			recentSamples = append(recentSamples, moodTrendSample{
				level:      row.level,
				contextKey: contextKey,
				createdAt:  parsedAt,
			})
		}
	}

	return MoodCheckinResult{
		Checkin:        checkin,
		SuggestSupport: noteDistressed || shouldSuggestSupportSamples(recentSamples),
	}, nil
}

type moodTrendSample struct {
	level      int
	contextKey string
	createdAt  time.Time
}

func normalizeMoodContextTag(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	key := safety.CanonicalLocationKey(trimmed)
	if key == "unknown" {
		return ""
	}
	return key
}

func shouldSuggestSupport(recentDesc []int) bool {
	if len(recentDesc) == 0 {
		return false
	}
	samples := make([]moodTrendSample, len(recentDesc))
	for idx, level := range recentDesc {
		samples[idx] = moodTrendSample{level: level}
	}
	return shouldSuggestSupportSamples(samples)
}

func shouldSuggestSupportSamples(samplesDesc []moodTrendSample) bool {
	if len(samplesDesc) == 0 {
		return false
	}

	anchorTime := samplesDesc[0].createdAt
	hasTimestamps := !anchorTime.IsZero()
	recent := samplesDesc
	if hasTimestamps {
		cutoff := anchorTime.Add(-moodTrendRecencyWindow)
		end := 0
		for end < len(samplesDesc) {
			ts := samplesDesc[end].createdAt
			if !ts.IsZero() && ts.Before(cutoff) {
				break
			}
			end++
		}
		recent = samplesDesc[:end]
	}

	if len(recent) == 0 {
		return false
	}

	if recent[0].level <= 2 && recent[0].contextKey != "" {
		targetCtx := recent[0].contextKey
		ctxCutoff := anchorTime.Add(-moodContextClusterWindow)
		lowInContext := 0
		for _, sample := range recent {
			if hasTimestamps && !sample.createdAt.IsZero() && sample.createdAt.Before(ctxCutoff) {
				break
			}
			if sample.contextKey == targetCtx && sample.level <= 2 {
				lowInContext++
				if lowInContext >= moodContextClusterMinLow {
					return true
				}
			}
		}
	}

	if len(recent) > moodTrendLookbackLimit {
		recent = recent[:moodTrendLookbackLimit]
	}
	if len(recent) < 3 {
		return false
	}

	newest, middle, oldest := recent[0].level, recent[1].level, recent[2].level
	if newest <= 2 && middle <= 2 && oldest <= 2 {
		return true
	}
	if oldest > middle && middle > newest && newest <= 3 {
		return true
	}
	if newest > 2 {
		return false
	}

	if len(recent) >= 4 {
		lowInWindow := 0
		for _, sample := range recent[:4] {
			if sample.level <= 2 {
				lowInWindow++
			}
		}
		if lowInWindow >= 3 {
			return true
		}

		if middle <= 2 {
			baselineSum := 0
			for _, sample := range recent[2:] {
				baselineSum += sample.level
			}
			baselineMean := float64(baselineSum) / float64(len(recent)-2)
			recentMean := float64(newest+middle) / 2.0
			if baselineMean >= moodBaselineMinMean && baselineMean-recentMean >= moodBaselineMinDrop {
				return true
			}
		}
	}

	if len(recent) >= 5 {
		ewma := float64(recent[len(recent)-1].level)
		for idx := len(recent) - 2; idx >= 0; idx-- {
			alpha := moodEWMAAlpha
			if hasTimestamps && !recent[idx].createdAt.IsZero() && !recent[idx+1].createdAt.IsZero() {
				dtDays := recent[idx].createdAt.Sub(recent[idx+1].createdAt).Hours() / 24.0
				if dtDays > 1.0 {
					timeAlpha := 1.0 - math.Exp(-dtDays/moodEWMADecayDays)
					if timeAlpha > alpha {
						alpha = timeAlpha
					}
				}
			}
			ewma = alpha*float64(recent[idx].level) + (1.0-alpha)*ewma
		}
		if ewma <= moodEWMALowThreshold {
			return true
		}
	}
	return false
}

func (s *Store) ListMoodCheckins(ctx context.Context, studentID string, limit int) ([]MoodCheckin, error) {
	return s.listMoodCheckins(ctx, studentID, limit, false)
}

func (s *Store) ListMoodCheckinsView(ctx context.Context, studentID string, limit int) ([]MoodCheckin, error) {
	return s.listMoodCheckins(ctx, studentID, limit, true)
}

func (s *Store) listMoodCheckins(ctx context.Context, studentID string, limit int, readOnlyView bool) ([]MoodCheckin, error) {
	cleanID := strings.TrimSpace(studentID)
	if cleanID == "" {
		return nil, fmt.Errorf("%w: student id is required", ErrValidation)
	}
	limit = ClampWellnessLimit(limit)

	cacheKey := userLimitCacheKey{userID: cleanID, limit: limit}
	snapExt, cacheable := s.syncExternalStamp(cacheDomainMood)
	var snapEpoch uint64
	var snapScoped uint64
	if cacheable {
		snapEpoch = s.globalMoodEpoch.Load()
		snapScoped = s.readCache.userMoodVer.get(cleanID)
		var cached []MoodCheckin
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getMoodCheckinsView(cacheKey, snapExt, snapEpoch, snapScoped)
		} else {
			cached, ok = s.readCache.getMoodCheckins(cacheKey, snapExt, snapEpoch, snapScoped)
		}
		if ok {
			return cached, nil
		}
	}

	rows, err := s.stmts.listMoodCheckins.QueryContext(
		ctx,
		cleanID,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	checkins := make([]MoodCheckin, 0, min(limit, 32))
	var item MoodCheckin
	var schoolID sql.NullString
	dest := [7]any{
		&item.ID,
		&item.UserID,
		&schoolID,
		&item.MoodLevel,
		&item.ContextTag,
		&item.Note,
		&item.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		item = MoodCheckin{}
		schoolID = sql.NullString{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		if schoolID.Valid {
			item.SchoolID = schoolID.String
		}
		checkins = append(checkins, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheable && s.canCommitScopedWrite(cacheDomainMood, snapExt, snapEpoch, &s.globalMoodEpoch, cleanID, &s.readCache.userMoodVer, snapScoped) {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainMood, snapExt, snapEpoch, &s.globalMoodEpoch, cleanID, &s.readCache.userMoodVer, snapScoped)
		}
		if readOnlyView {
			checkins = trimOwnedSlice(checkins)
			s.readCache.putMoodCheckinsOwned(cacheKey, snapExt, snapEpoch, snapScoped, checkins, canCommitLocked)
		} else {
			s.readCache.putMoodCheckins(cacheKey, snapExt, snapEpoch, snapScoped, checkins, canCommitLocked)
		}
	}
	return checkins, nil
}

func ValidateWHO5Input(in WHO5Input) ([5]int, int, error) {
	rawScores := [5]*int{in.Q1, in.Q2, in.Q3, in.Q4, in.Q5}
	var scores [5]int
	totalScore := 0
	for index, scorePtr := range rawScores {
		if scorePtr == nil {
			return [5]int{}, 0, fmt.Errorf("%w: q%d is required", ErrValidation, index+1)
		}
		score := *scorePtr
		if score < 0 || score > 5 {
			return [5]int{}, 0, fmt.Errorf("%w: q%d must be between 0 and 5", ErrValidation, index+1)
		}
		scores[index] = score
		totalScore += score
	}
	return scores, totalScore, nil
}

func (s *Store) CreateWHO5Assessment(ctx context.Context, student User, in WHO5Input) (WHO5Result, error) {
	if student.Role != RoleStudent {
		return WHO5Result{}, fmt.Errorf("%w: only students can submit WHO-5 assessments", ErrForbidden)
	}
	studentID := strings.TrimSpace(student.ID)
	if studentID == "" {
		return WHO5Result{}, fmt.Errorf("%w: student id is required", ErrValidation)
	}

	scores, totalScore, err := ValidateWHO5Input(in)
	if err != nil {
		return WHO5Result{}, err
	}

	assessmentID, err := NewID("who5")
	if err != nil {
		return WHO5Result{}, err
	}

	assessment := WHO5Assessment{
		ID:         assessmentID,
		UserID:     studentID,
		Q1:         scores[0],
		Q2:         scores[1],
		Q3:         scores[2],
		Q4:         scores[3],
		Q5:         scores[4],
		TotalScore: totalScore,
	}

	var previousAssessment *WHO5Assessment
	if err := s.withWriteConnPostCommit(ctx, cacheDomainWHO5, func(ctx context.Context, _ *sql.Conn) error {
		previousAssessment = nil
		var prev WHO5Assessment
		prevCreatedAt := ""
		prevErr := s.stmts.previousWHO5.QueryRowContext(
			ctx,
			studentID,
		).Scan(&prev.Q1, &prev.Q2, &prev.Q3, &prev.Q4, &prev.Q5, &prev.TotalScore, &prev.CreatedAt)
		if prevErr == nil {
			previousAssessment = &prev
			prevCreatedAt = prev.CreatedAt
		} else if !errors.Is(prevErr, sql.ErrNoRows) {
			return prevErr
		}

		assessment.CreatedAt = FormatTime(clampMonotonicTime(time.Now().UTC(), prevCreatedAt))

		_, err := s.stmts.insertWHO5.ExecContext(
			ctx,
			assessment.ID,
			assessment.UserID,
			assessment.Q1,
			assessment.Q2,
			assessment.Q3,
			assessment.Q4,
			assessment.Q5,
			assessment.TotalScore,
			assessment.CreatedAt,
		)
		return err
	}, func() {
		if s.readCache != nil {
			s.readCache.userWHO5Ver.bump(studentID)
		}
	}); err != nil {
		return WHO5Result{}, err
	}

	recentPrev := recentPreviousWHO5(assessment, previousAssessment)
	suggestCounselor, deteriorated := evaluateWHO5Support(assessment, recentPrev)
	result := WHO5Result{
		Assessment:       assessment,
		SuggestCounselor: suggestCounselor,
		GuidanceNote:     who5GuidanceNote(suggestCounselor, deteriorated),
		Deteriorated:     deteriorated,
	}
	if recentPrev != nil {
		prevTotal := recentPrev.TotalScore
		delta := assessment.TotalScore - prevTotal
		result.PreviousTotalScore = &prevTotal
		result.PreviousCreatedAt = recentPrev.CreatedAt
		result.ScoreDelta = &delta
	}
	return result, nil
}

func (s *Store) GetWHO5AssessmentWithPrevious(ctx context.Context, studentID, assessmentID string) (WHO5Assessment, *WHO5Assessment, error) {
	cleanStudentID := strings.TrimSpace(studentID)
	if cleanStudentID == "" {
		return WHO5Assessment{}, nil, fmt.Errorf("%w: student id is required", ErrValidation)
	}
	cleanAssessmentID := strings.TrimSpace(assessmentID)
	if cleanAssessmentID == "" {
		return WHO5Assessment{}, nil, fmt.Errorf("%w: assessment id is required", ErrValidation)
	}

	rows, err := s.stmts.who5WithPreviousForUser.QueryContext(ctx, cleanAssessmentID, cleanStudentID)
	if err != nil {
		return WHO5Assessment{}, nil, err
	}
	defer rows.Close()

	var current WHO5Assessment
	var previous WHO5Assessment
	hasCurrent := false
	hasPrevious := false
	var rowKind int
	var item WHO5Assessment
	dest := [10]any{
		&rowKind,
		&item.ID,
		&item.UserID,
		&item.Q1,
		&item.Q2,
		&item.Q3,
		&item.Q4,
		&item.Q5,
		&item.TotalScore,
		&item.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return WHO5Assessment{}, nil, err
		}
		if rowKind == 0 {
			current = item
			hasCurrent = true
		} else {
			previous = item
			hasPrevious = true
		}
	}
	if err := rows.Err(); err != nil {
		return WHO5Assessment{}, nil, err
	}
	if !hasCurrent {
		return WHO5Assessment{}, nil, ErrNotFound
	}
	if !hasPrevious {
		return current, nil, nil
	}
	return current, recentPreviousWHO5(current, &previous), nil
}

func recentPreviousWHO5(current WHO5Assessment, previous *WHO5Assessment) *WHO5Assessment {
	if previous == nil {
		return nil
	}
	if current.CreatedAt != "" && previous.CreatedAt != "" {
		currTime, currErr := ParseTime(current.CreatedAt)
		prevTime, prevErr := ParseTime(previous.CreatedAt)
		if currErr == nil && prevErr == nil && currTime.Sub(prevTime) > who5ComparisonMaxAge {
			return nil
		}
	}
	return previous
}

func EvaluateWHO5Support(current WHO5Assessment, previous *WHO5Assessment) (suggestCounselor bool, deteriorated bool) {
	return evaluateWHO5Support(current, previous)
}

func evaluateWHO5Support(current WHO5Assessment, previous *WHO5Assessment) (suggestCounselor bool, deteriorated bool) {
	recentPrev := recentPreviousWHO5(current, previous)

	dropped := recentPrev != nil && recentPrev.TotalScore-current.TotalScore >= who5DeteriorationMinDrop
	severeDrop := recentPrev != nil &&
		recentPrev.TotalScore-current.TotalScore >= who5SevereDropMin &&
		current.TotalScore <= who5SevereDropMaxScore

	if current.TotalScore <= who5CounselorThreshold {
		return true, dropped
	}
	if severeDrop {
		return true, true
	}
	if countZeroWHO5Items(current) >= 2 {
		return true, dropped
	}
	if recentPrev == nil || current.TotalScore > who5DeteriorationMaxScore {
		return false, false
	}
	if dropped {
		return true, true
	}
	if hasRepeatedZeroWHO5Item(current, *recentPrev) {
		return true, false
	}
	return false, false
}

func countZeroWHO5Items(assessment WHO5Assessment) int {
	zeros := 0
	for _, score := range [5]int{assessment.Q1, assessment.Q2, assessment.Q3, assessment.Q4, assessment.Q5} {
		if score == 0 {
			zeros++
		}
	}
	return zeros
}

func hasRepeatedZeroWHO5Item(current, previous WHO5Assessment) bool {
	return (current.Q1 == 0 && previous.Q1 == 0) ||
		(current.Q2 == 0 && previous.Q2 == 0) ||
		(current.Q3 == 0 && previous.Q3 == 0) ||
		(current.Q4 == 0 && previous.Q4 == 0) ||
		(current.Q5 == 0 && previous.Q5 == 0)
}

func who5GuidanceNote(suggestCounselor, deteriorated bool) string {
	if suggestCounselor && deteriorated {
		return "Gần đây điểm thoải mái và mức năng lượng của bạn giảm rõ rệt so với lần trước. Nếu có điều gì khiến bạn thấy nặng lòng, bạn có thể nhắn cho chuyên viên tham vấn của trường để được lắng nghe và đồng hành nhẹ nhàng nhé."
	}
	if suggestCounselor {
		return "Gần đây mức năng lượng và sự thoải mái của bạn có thể đang hơi thấp. Nếu bạn thấy cần một người lắng nghe, bạn có thể nhắn cho chuyên viên tham vấn của trường để được đồng hành nhẹ nhàng nhé."
	}
	return "Cảm ơn bạn đã dành chút thời gian tự lắng nghe bản thân hôm nay. Hãy tiếp tục giữ những thói quen lành mạnh giúp bạn thấy dễ chịu và cân bằng nhé."
}

func (s *Store) ListWHO5Assessments(ctx context.Context, studentID string, limit int) ([]WHO5Assessment, error) {
	return s.listWHO5Assessments(ctx, studentID, limit, false)
}

func (s *Store) ListWHO5AssessmentsView(ctx context.Context, studentID string, limit int) ([]WHO5Assessment, error) {
	return s.listWHO5Assessments(ctx, studentID, limit, true)
}

func (s *Store) listWHO5Assessments(ctx context.Context, studentID string, limit int, readOnlyView bool) ([]WHO5Assessment, error) {
	cleanID := strings.TrimSpace(studentID)
	if cleanID == "" {
		return nil, fmt.Errorf("%w: student id is required", ErrValidation)
	}
	limit = ClampWellnessLimit(limit)

	cacheKey := userLimitCacheKey{userID: cleanID, limit: limit}
	snapExt, cacheable := s.syncExternalStamp(cacheDomainWHO5)
	var snapEpoch uint64
	var snapScoped uint64
	if cacheable {
		snapEpoch = s.globalWHO5Epoch.Load()
		snapScoped = s.readCache.userWHO5Ver.get(cleanID)
		var cached []WHO5Assessment
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getWHO5AssessmentsView(cacheKey, snapExt, snapEpoch, snapScoped)
		} else {
			cached, ok = s.readCache.getWHO5Assessments(cacheKey, snapExt, snapEpoch, snapScoped)
		}
		if ok {
			return cached, nil
		}
	}

	rows, err := s.stmts.listWHO5.QueryContext(
		ctx,
		cleanID,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	assessments := make([]WHO5Assessment, 0, min(limit, 32))
	var item WHO5Assessment
	dest := [9]any{
		&item.ID,
		&item.UserID,
		&item.Q1,
		&item.Q2,
		&item.Q3,
		&item.Q4,
		&item.Q5,
		&item.TotalScore,
		&item.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		assessments = append(assessments, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheable && s.canCommitScopedWrite(cacheDomainWHO5, snapExt, snapEpoch, &s.globalWHO5Epoch, cleanID, &s.readCache.userWHO5Ver, snapScoped) {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainWHO5, snapExt, snapEpoch, &s.globalWHO5Epoch, cleanID, &s.readCache.userWHO5Ver, snapScoped)
		}
		if readOnlyView {
			assessments = trimOwnedSlice(assessments)
			s.readCache.putWHO5AssessmentsOwned(cacheKey, snapExt, snapEpoch, snapScoped, assessments, canCommitLocked)
		} else {
			s.readCache.putWHO5Assessments(cacheKey, snapExt, snapEpoch, snapScoped, assessments, canCommitLocked)
		}
	}
	return assessments, nil
}

func (s *Store) GetSchoolMoodSummary(ctx context.Context, actor User, schoolID string, days int) (SchoolMoodSummary, error) {
	return s.getSchoolMoodSummary(ctx, actor, schoolID, days, false)
}

func (s *Store) GetSchoolMoodSummaryView(ctx context.Context, actor User, schoolID string, days int) (SchoolMoodSummary, error) {
	return s.getSchoolMoodSummary(ctx, actor, schoolID, days, true)
}

func NormalizeMoodSummaryDays(days int) int {
	if days <= 0 {
		return defaultSummaryDays
	}
	switch {
	case days <= 7:
		return 7
	case days <= 14:
		return 14
	case days <= 30:
		return 30
	default:
		return MaxSummaryDays
	}
}

func roundMoodAverage(avg float64) float64 {
	return math.Round(avg*10) / 10
}

func (s *Store) getSchoolMoodSummary(ctx context.Context, actor User, schoolID string, days int, readOnlyView bool) (SchoolMoodSummary, error) {
	targetSchoolID, err := s.resolveSchoolSummaryAccess(ctx, actor, schoolID)
	if err != nil {
		return SchoolMoodSummary{}, err
	}

	days = NormalizeMoodSummaryDays(days)

	cutoff := vnMidnightWindowCutoff(time.Now(), days)

	cacheKey := schoolDaysCacheKey{schoolID: targetSchoolID, days: days}
	snapExt, cacheable := s.syncExternalStamp(cacheDomainMood)
	var snapEpoch uint64
	var snapScoped uint64
	if cacheable {
		snapEpoch = s.globalMoodEpoch.Load()
		snapScoped = s.readCache.schoolMoodVer.get(targetSchoolID)
		var cached SchoolMoodSummary
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getMoodSummaryView(cacheKey, snapExt, snapEpoch, snapScoped, cutoff)
		} else {
			cached, ok = s.readCache.getMoodSummary(cacheKey, snapExt, snapEpoch, snapScoped, cutoff)
		}
		if ok {
			return cached, nil
		}
		flightKey := summaryFlightKey{
			schoolID:  targetSchoolID,
			days:      days,
			extGen:    snapExt,
			epoch:     snapEpoch,
			scopedVer: snapScoped,
		}
		summary, reused, flightErr := s.readCache.moodSummaryFlight.do(ctx, flightKey, cutoff, func(flightCtx context.Context) (SchoolMoodSummary, string, error) {
			computed, earliestCreatedAt, queryErr := s.querySchoolMoodSummary(flightCtx, targetSchoolID, cutoff, days)
			if queryErr != nil {
				return SchoolMoodSummary{}, "", queryErr
			}
			computed = trimOwnedMoodSummary(computed)
			if s.canCommitScopedWrite(cacheDomainMood, snapExt, snapEpoch, &s.globalMoodEpoch, targetSchoolID, &s.readCache.schoolMoodVer, snapScoped) {
				s.readCache.putMoodSummaryOwned(cacheKey, cachedMoodSummaryEntry{
					extGen:            snapExt,
					moodEpoch:         snapEpoch,
					schoolMoodVer:     snapScoped,
					cachedCutoff:      cutoff,
					earliestCreatedAt: earliestCreatedAt,
					summary:           computed,
				}, func() bool {
					return s.canCommitScopedWriteLocked(cacheDomainMood, snapExt, snapEpoch, &s.globalMoodEpoch, targetSchoolID, &s.readCache.schoolMoodVer, snapScoped)
				})
			}
			return computed, earliestCreatedAt, nil
		})
		if flightErr != nil {
			return SchoolMoodSummary{}, flightErr
		}
		if reused {
			if readOnlyView {
				return summary, nil
			}
			return cloneMoodSummary(summary), nil
		}
		computed, earliestCreatedAt, queryErr := s.querySchoolMoodSummary(ctx, targetSchoolID, cutoff, days)
		if queryErr != nil {
			return SchoolMoodSummary{}, queryErr
		}
		if s.canCommitScopedWrite(cacheDomainMood, snapExt, snapEpoch, &s.globalMoodEpoch, targetSchoolID, &s.readCache.schoolMoodVer, snapScoped) {
			canCommitLocked := func() bool {
				return s.canCommitScopedWriteLocked(cacheDomainMood, snapExt, snapEpoch, &s.globalMoodEpoch, targetSchoolID, &s.readCache.schoolMoodVer, snapScoped)
			}
			if readOnlyView {
				computed = trimOwnedMoodSummary(computed)
				s.readCache.putMoodSummaryOwned(cacheKey, cachedMoodSummaryEntry{
					extGen:            snapExt,
					moodEpoch:         snapEpoch,
					schoolMoodVer:     snapScoped,
					cachedCutoff:      cutoff,
					earliestCreatedAt: earliestCreatedAt,
					summary:           computed,
				}, canCommitLocked)
			} else {
				s.readCache.putMoodSummary(cacheKey, cachedMoodSummaryEntry{
					extGen:            snapExt,
					moodEpoch:         snapEpoch,
					schoolMoodVer:     snapScoped,
					cachedCutoff:      cutoff,
					earliestCreatedAt: earliestCreatedAt,
					summary:           computed,
				}, canCommitLocked)
			}
		}
		return computed, nil
	}

	summary, _, err := s.querySchoolMoodSummary(ctx, targetSchoolID, cutoff, days)
	if err != nil {
		return SchoolMoodSummary{}, err
	}
	return summary, nil
}

func (s *Store) querySchoolMoodSummary(ctx context.Context, targetSchoolID, cutoff string, days int) (SchoolMoodSummary, string, error) {
	rows, err := s.stmts.schoolMoodRows.QueryContext(
		ctx,
		targetSchoolID,
		cutoff,
	)
	if err != nil {
		return SchoolMoodSummary{}, "", err
	}
	defer rows.Close()

	type dayMoodBucket struct {
		dateKey         uint32
		count           int
		uniqueStudents  int
		weightedMeanSum float64
	}
	type userDayMoodState struct {
		gen       uint32
		moodSum   int64
		moodCount int32
	}

	userIDToIdx := make(map[string]uint32, 32)
	userStates := make([]userDayMoodState, 0, 32)
	activeUsers := make([]uint32, 0, 32)
	dayBuckets := make([]dayMoodBucket, 0, min(days, 31))

	currentDateKey := uint32(0)
	currentDayGen := uint32(0)
	currentDayCount := 0
	earliestCreatedAt := ""
	needFallback := false

	flushCurrentDay := func() {
		if currentDateKey == 0 || currentDayCount == 0 {
			return
		}
		uniqueCount := len(activeUsers)
		var weightedMeanSum float64
		if uniqueCount >= minDailyMoodStudents {
			for _, uIdx := range activeUsers {
				st := userStates[uIdx]
				weightedMeanSum += float64(st.moodSum) / float64(st.moodCount)
			}
		}
		dayBuckets = append(dayBuckets, dayMoodBucket{
			dateKey:         currentDateKey,
			count:           currentDayCount,
			uniqueStudents:  uniqueCount,
			weightedMeanSum: weightedMeanSum,
		})
		activeUsers = activeUsers[:0]
		currentDayCount = 0
	}

	var createdAt string
	var userID string
	var moodLevel int
	dest := [3]any{&createdAt, &userID, &moodLevel}
	destSlice := dest[:]

	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return SchoolMoodSummary{}, "", err
		}
		if earliestCreatedAt == "" || createdAt < earliestCreatedAt {
			earliestCreatedAt = createdAt
		}
		dateKey, _, ok := parseVNDateKey(createdAt)
		if !ok {
			continue
		}
		if dateKey == 0 || dateKey < currentDateKey {
			needFallback = true
			break
		}
		userIdx, seenUser := userIDToIdx[userID]
		if !seenUser {
			userIdx = uint32(len(userIDToIdx))
			userIDToIdx[userID] = userIdx
			userStates = append(userStates, userDayMoodState{})
		}
		if dateKey != currentDateKey {
			flushCurrentDay()
			currentDateKey = dateKey
			currentDayGen++
		}
		currentDayCount++
		st := &userStates[userIdx]
		if st.gen != currentDayGen {
			st.gen = currentDayGen
			st.moodSum = int64(moodLevel)
			st.moodCount = 1
			activeUsers = append(activeUsers, userIdx)
		} else {
			st.moodSum += int64(moodLevel)
			st.moodCount++
		}
	}
	if needFallback {
		_ = rows.Close()
		return s.getSchoolMoodSummaryFallback(ctx, targetSchoolID, cutoff, days)
	}
	if err := rows.Err(); err != nil {
		return SchoolMoodSummary{}, "", err
	}
	flushCurrentDay()

	distinctStudents := len(userIDToIdx)
	if distinctStudents < minSchoolMoodStudents {
		return SchoolMoodSummary{
			SchoolID:         targetSchoolID,
			Days:             days,
			MinStudents:      minSchoolMoodStudents,
			SufficientSample: false,
			Daily:            []DailyMoodStat{},
		}, earliestCreatedAt, nil
	}

	daily := make([]DailyMoodStat, 0, len(dayBuckets))
	for idx := range dayBuckets {
		bucket := &dayBuckets[idx]
		if bucket.uniqueStudents < minDailyMoodStudents || bucket.count <= 0 {
			continue
		}
		daily = append(daily, DailyMoodStat{
			Date:         formatVNDateKey(bucket.dateKey),
			AvgMood:      roundMoodAverage(bucket.weightedMeanSum / float64(bucket.uniqueStudents)),
			CheckinCount: bucket.count,
		})
	}

	return SchoolMoodSummary{
		SchoolID:         targetSchoolID,
		Days:             days,
		MinStudents:      minSchoolMoodStudents,
		SufficientSample: true,
		UniqueStudents:   distinctStudents,
		Daily:            daily,
	}, earliestCreatedAt, nil
}

func (s *Store) getSchoolMoodSummaryFallback(ctx context.Context, targetSchoolID, cutoff string, days int) (SchoolMoodSummary, string, error) {
	rows, err := s.stmts.schoolMoodRows.QueryContext(
		ctx,
		targetSchoolID,
		cutoff,
	)
	if err != nil {
		return SchoolMoodSummary{}, "", err
	}
	defer rows.Close()

	type moodSampleRow struct {
		bucketIdx uint32
		userIdx   uint32
		moodLevel int32
	}
	type dayMoodBucket struct {
		dateKey         uint32
		rawDate         string
		count           int
		uniqueStudents  int
		weightedMeanSum float64
	}

	userIDToIdx := make(map[string]uint32, 32)
	dayBuckets := make([]dayMoodBucket, 0, min(days, 31))
	dayIndexByKey := make(map[uint32]int, min(days, 31))
	samples := make([]moodSampleRow, 0, 128)
	var dayIndexByRaw map[string]int
	lastDateKey := uint32(0)
	lastBucketIdx := -1
	earliestCreatedAt := ""

	var createdAt string
	var userID string
	var moodLevel int
	dest := [3]any{&createdAt, &userID, &moodLevel}
	destSlice := dest[:]

	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return SchoolMoodSummary{}, "", err
		}
		if earliestCreatedAt == "" || createdAt < earliestCreatedAt {
			earliestCreatedAt = createdAt
		}
		dateKey, rawDate, ok := parseVNDateKey(createdAt)
		if !ok {
			continue
		}
		userIdx, seenUser := userIDToIdx[userID]
		if !seenUser {
			userIdx = uint32(len(userIDToIdx))
			userIDToIdx[userID] = userIdx
		}

		var bucketIdx int
		if dateKey != 0 {
			if dateKey == lastDateKey && lastBucketIdx >= 0 {
				bucketIdx = lastBucketIdx
			} else if idx, exists := dayIndexByKey[dateKey]; exists {
				lastDateKey = dateKey
				lastBucketIdx = idx
				bucketIdx = idx
			} else {
				idx := len(dayBuckets)
				dayBuckets = append(dayBuckets, dayMoodBucket{
					dateKey: dateKey,
				})
				dayIndexByKey[dateKey] = idx
				lastDateKey = dateKey
				lastBucketIdx = idx
				bucketIdx = idx
			}
		} else {
			if dayIndexByRaw == nil {
				dayIndexByRaw = make(map[string]int, 4)
			}
			idx, exists := dayIndexByRaw[rawDate]
			if !exists {
				idx = len(dayBuckets)
				dayBuckets = append(dayBuckets, dayMoodBucket{
					rawDate: rawDate,
				})
				dayIndexByRaw[rawDate] = idx
			}
			bucketIdx = idx
		}

		dayBuckets[bucketIdx].count++
		samples = append(samples, moodSampleRow{
			bucketIdx: uint32(bucketIdx),
			userIdx:   userIdx,
			moodLevel: int32(moodLevel),
		})
	}
	if err := rows.Err(); err != nil {
		return SchoolMoodSummary{}, "", err
	}

	distinctStudents := len(userIDToIdx)
	if distinctStudents < minSchoolMoodStudents {
		return SchoolMoodSummary{
			SchoolID:         targetSchoolID,
			Days:             days,
			MinStudents:      minSchoolMoodStudents,
			SufficientSample: false,
			Daily:            []DailyMoodStat{},
		}, earliestCreatedAt, nil
	}

	slices.SortFunc(samples, func(left, right moodSampleRow) int {
		if left.bucketIdx != right.bucketIdx {
			if left.bucketIdx < right.bucketIdx {
				return -1
			}
			return 1
		}
		if left.userIdx < right.userIdx {
			return -1
		}
		if left.userIdx > right.userIdx {
			return 1
		}
		return 0
	})

	for idx := 0; idx < len(samples); {
		bucketIdx := samples[idx].bucketIdx
		userIdx := samples[idx].userIdx
		moodSum := int64(samples[idx].moodLevel)
		sampleCount := 1
		idx++
		for idx < len(samples) && samples[idx].bucketIdx == bucketIdx && samples[idx].userIdx == userIdx {
			moodSum += int64(samples[idx].moodLevel)
			sampleCount++
			idx++
		}
		bucket := &dayBuckets[bucketIdx]
		bucket.uniqueStudents++
		bucket.weightedMeanSum += float64(moodSum) / float64(sampleCount)
	}

	daily := make([]DailyMoodStat, 0, len(dayBuckets))
	for idx := range dayBuckets {
		bucket := &dayBuckets[idx]
		if bucket.uniqueStudents < minDailyMoodStudents || bucket.count <= 0 {
			continue
		}
		dayLabel := bucket.rawDate
		if bucket.dateKey != 0 {
			dayLabel = formatVNDateKey(bucket.dateKey)
		}
		daily = append(daily, DailyMoodStat{
			Date:         dayLabel,
			AvgMood:      roundMoodAverage(bucket.weightedMeanSum / float64(bucket.uniqueStudents)),
			CheckinCount: bucket.count,
		})
	}
	slices.SortFunc(daily, func(left, right DailyMoodStat) int {
		return strings.Compare(left.Date, right.Date)
	})

	return SchoolMoodSummary{
		SchoolID:         targetSchoolID,
		Days:             days,
		MinStudents:      minSchoolMoodStudents,
		SufficientSample: true,
		UniqueStudents:   distinctStudents,
		Daily:            daily,
	}, earliestCreatedAt, nil
}

func (s *Store) resolveSchoolSummaryAccess(ctx context.Context, actor User, requestedSchoolID string) (string, error) {
	schoolID := strings.TrimSpace(requestedSchoolID)

	switch actor.Role {
	case RoleSchoolStaff, RoleAdmin:
		return s.resolveSchoolOrAdminTargetSchoolIDRead(ctx, actor, schoolID)

	case RoleCounselor:
		if schoolID == "" {
			return "", fmt.Errorf("%w: school_id is required for counselor", ErrValidation)
		}
		assigned, err := s.isCounselorAssignedRead(ctx, actor.ID, schoolID)
		if err != nil {
			return "", err
		}
		if !assigned {
			return "", fmt.Errorf("%w: counselor is not assigned to this school", ErrForbidden)
		}
		return schoolID, nil

	default:
		return "", fmt.Errorf("%w: forbidden", ErrForbidden)
	}
}

func (s *Store) resolveSchoolOrAdminTargetSchoolIDRead(ctx context.Context, actor User, requestedSchoolID string) (string, error) {
	schoolID := strings.TrimSpace(requestedSchoolID)
	actorSchoolID := strings.TrimSpace(actor.SchoolID)

	switch actor.Role {
	case RoleSchoolStaff:
		if actorSchoolID == "" {
			return "", fmt.Errorf("%w: school staff has no assigned school", ErrForbidden)
		}
		if schoolID != "" && schoolID != actorSchoolID {
			return "", fmt.Errorf("%w: cannot access another school", ErrForbidden)
		}
		return actorSchoolID, nil

	case RoleAdmin:
		if actorSchoolID != "" {
			if schoolID != "" && schoolID != actorSchoolID {
				return "", fmt.Errorf("%w: cannot access another school", ErrForbidden)
			}
			return actorSchoolID, nil
		}
		if schoolID == "" {
			return "", fmt.Errorf("%w: school_id is required for admin", ErrValidation)
		}
		found, err := s.schoolExistsRead(ctx, schoolID)
		if err != nil {
			return "", err
		}
		if !found {
			return "", fmt.Errorf("%w: school not found", ErrNotFound)
		}
		return schoolID, nil

	default:
		return "", fmt.Errorf("%w: forbidden", ErrForbidden)
	}
}

func (s *Store) schoolExistsRead(ctx context.Context, schoolID string) (bool, error) {
	snapExt, cacheable := s.syncExternalStamp(cacheDomainSchool)
	snapSchool := s.schoolGen.Load()
	if cacheable {
		if found, ok := s.readCache.getSchoolExists(schoolID, snapExt, snapSchool); ok {
			return found, nil
		}
	}
	var exists int
	err := s.stmts.schoolExists.QueryRowContext(ctx, schoolID).Scan(&exists)
	found := true
	if errors.Is(err, sql.ErrNoRows) {
		found = false
	} else if err != nil {
		return false, err
	}
	if cacheable && s.canCommitCacheWrite(cacheDomainSchool, snapExt, snapSchool, &s.schoolGen) {
		s.readCache.putSchoolExists(schoolID, cachedBoolEntry{
			extGen: snapExt,
			domGen: snapSchool,
			value:  found,
		}, func() bool {
			return s.canCommitCacheWriteLocked(cacheDomainSchool, snapExt, snapSchool, &s.schoolGen)
		})
	}
	return found, nil
}

func parseVNDateKey(raw string) (uint32, string, bool) {
	n := len(raw)
	if n >= 20 && raw[4] == '-' && raw[7] == '-' && raw[10] == 'T' && raw[13] == ':' && raw[16] == ':' &&
		(raw[n-1] == 'Z' || raw[n-1] == 'z') {
		validFrac := n == 20
		if !validFrac && n > 21 && raw[19] == '.' {
			validFrac = true
			for idx := 20; idx < n-1; idx++ {
				if raw[idx] < '0' || raw[idx] > '9' {
					validFrac = false
					break
				}
			}
		}
		if validFrac {
			year, okY := parseFourDigits(raw, 0)
			month, okMo := parseTwoDigits(raw, 5)
			day, okD := parseTwoDigits(raw, 8)
			hour, okH := parseTwoDigits(raw, 11)
			minute, okMi := parseTwoDigits(raw, 14)
			second, okS := parseTwoDigits(raw, 17)
			if okY && okMo && okD && okH && okMi && okS &&
				month >= 1 && month <= 12 &&
				day >= 1 && day <= daysInCalendarMonth(year, month) &&
				hour <= 23 && minute <= 59 && second <= 59 {
				if hour+7 >= 24 {
					day++
					if day > daysInCalendarMonth(year, month) {
						day = 1
						month++
						if month > 12 {
							month = 1
							year++
						}
					}
				}
				return uint32(year*10000 + month*100 + day), "", true
			}
		}
	}

	if parsed, err := ParseTime(raw); err == nil {
		vn := parsed.In(vnLocation)
		return uint32(vn.Year()*10000 + int(vn.Month())*100 + vn.Day()), "", true
	}
	if raw == "" {
		return 0, "", false
	}
	if len(raw) > 10 {
		runeCount := 0
		for idx := range raw {
			if runeCount == 10 {
				raw = raw[:idx]
				break
			}
			runeCount++
		}
	}
	return 0, raw, true
}

func formatVNDateKey(dateKey uint32) string {
	year := dateKey / 10000
	month := (dateKey / 100) % 100
	day := dateKey % 100
	var buf [10]byte
	buf[0] = byte('0' + (year/1000)%10)
	buf[1] = byte('0' + (year/100)%10)
	buf[2] = byte('0' + (year/10)%10)
	buf[3] = byte('0' + year%10)
	buf[4] = '-'
	buf[5] = byte('0' + (month/10)%10)
	buf[6] = byte('0' + month%10)
	buf[7] = '-'
	buf[8] = byte('0' + (day/10)%10)
	buf[9] = byte('0' + day%10)
	return string(buf[:])
}

func ClampWellnessLimit(limit int) int {
	if limit <= 0 {
		return defaultWellnessLimit
	}
	if limit > maxWellnessLimit {
		return maxWellnessLimit
	}
	return limit
}
