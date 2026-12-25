package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gabriel-vasile/mimetype"

	"keben/internal/safety"
)

const (
	CategoryPhysicalAssault = "physical_assault"
	CategoryCyberbullying   = "cyberbullying"
	CategorySensitiveMedia  = "sensitive_media"
	CategoryIsolation       = "isolation"
	CategoryWitness         = "witness"
	CategorySelfHarm        = "self_harm"
	CategoryOther           = "other"

	MaxAttachmentBytes      = 5 << 20
	MaxAttachmentsPerCase   = 20
	HeatmapMinReporters     = 10
	HeatmapMinBucketSize    = 3
	HeatmapDefaultDays      = 30
	defaultCaseListLimit    = 200
	maxCaseListLimit        = 500
	maxCaseListOffset       = 10000
	maxCaseMessagesLimit    = 1000
	maxCaseAttachmentsLimit = 100

	caseRateWindow              = 10 * time.Minute
	caseRateLimit               = 5
	redCaseRateLimit            = 10
	caseMsgCrisisLookback       = 3
	redSLAMinutes               = 15
	caseCodeSuffixLength        = 6
	maxDescriptionRunes         = 8000
	maxLocationRunes            = 500
	maxOccurredAtRunes          = 128
	maxMessageRunes             = 4000
	maxResolutionRunes          = 4000
	maxMetadataNoteRunes        = 1000
	maxMIMETypeRunes            = 128
	defaultSensitiveNote        = "under-18 sensitive media blocked from disk storage"
	defaultStudentCloseNote     = "Học sinh đã đóng hồ sơ."
	defaultStudentReopenMessage = "Chuyện vẫn tiếp diễn."
)

var validCaseCategories = map[string]bool{
	CategoryPhysicalAssault: true,
	CategoryCyberbullying:   true,
	CategorySensitiveMedia:  true,
	CategoryIsolation:       true,
	CategoryWitness:         true,
	CategorySelfHarm:        true,
	CategoryOther:           true,
}

var validCaseLanes = map[string]bool{
	LaneRed:    true,
	LaneOrange: true,
	LaneYellow: true,
	LaneGreen:  true,
}

var allowedCaseTransitions = map[string]map[string]bool{
	CaseStatusNew: {
		CaseStatusAccepted:   true,
		CaseStatusInProgress: true,
		CaseStatusClosed:     true,
	},
	CaseStatusAccepted: {
		CaseStatusInProgress:          true,
		CaseStatusPendingVerification: true,
		CaseStatusClosed:              true,
	},
	CaseStatusInProgress: {
		CaseStatusPendingVerification: true,
		CaseStatusClosed:              true,
	},
	CaseStatusPendingVerification: {
		CaseStatusInProgress: true,
		CaseStatusClosed:     true,
	},
	CaseStatusClosed: {},
}

type CreateCaseInput struct {
	IsWitness         bool   `json:"is_witness"`
	Category          string `json:"category"`
	ImminentDanger    bool   `json:"imminent_danger"`
	Repeated          bool   `json:"repeated"`
	SleepOrSchoolFear bool   `json:"sleep_or_school_fear"`
	SaveOnly          bool   `json:"save_only"`
	Description       string `json:"description"`
	IncidentLocation  string `json:"incident_location"`
	OccurredAt        string `json:"occurred_at"`
}

type ReopenCaseInput struct {
	Note           string `json:"note"`
	ImminentDanger bool   `json:"imminent_danger"`
}

type ReopenCaseResult struct {
	Detail  CaseDetail
	Message CaseMessage
}

type CaseDetail struct {
	Case            Case             `json:"case"`
	Messages        []CaseMessage    `json:"messages"`
	HasMoreMessages bool             `json:"has_more_messages,omitempty"`
	Attachments     []CaseAttachment `json:"attachments"`
}

type StreamedAttachmentContent struct {
	Size       int64
	SHA256Hash string
	SniffHead  []byte
	TempPath   string
	Inline     []byte
}

func (c *StreamedAttachmentContent) Cleanup() {
	if c == nil || c.TempPath == "" {
		return
	}
	_ = os.Remove(c.TempPath)
	c.TempPath = ""
}

type StudentAttachmentPreflight struct {
	Case              Case
	Count             int
	RecentMsgLatent   safety.LatentCrisisFlags
	HasSensitiveMedia bool
}

type AddAttachmentInput struct {
	MIMEType         string                     `json:"mime_type"`
	MetadataNote     string                     `json:"metadata_note"`
	FileName         string                     `json:"file_name,omitempty"`
	SHA256Hash       string                     `json:"sha256_hash"`
	Content          []byte                     `json:"-"`
	SensitiveUnder18 bool                       `json:"sensitive_under_18"`
	Streamed         *StreamedAttachmentContent `json:"-"`
}

type CounselorCaseFilter struct {
	SchoolID string
	Lane     string
	Status   string
	Limit    int
	Offset   int
	AfterID  string
}

type CounselorCaseUpdateResult struct {
	Case              Case
	PreviousLane      string
	PreviousStatus    string
	PreviousEscalated bool
	EscalatedToRed    bool
	LaneChanged       bool
	StatusChanged     bool
	EscalatedChanged  bool
	Changed           bool
}

type CounselorCasePatch struct {
	Status            *string `json:"status,omitempty"`
	Lane              *string `json:"lane,omitempty"`
	LaneReason        string  `json:"lane_reason,omitempty"`
	AssignedTo        *string `json:"assigned_to,omitempty"`
	ResolutionNote    *string `json:"resolution_note,omitempty"`
	FlaggedUnreliable *bool   `json:"flagged_unreliable,omitempty"`
	EscalatedToSchool *bool   `json:"escalated_to_school,omitempty"`
}

type HeatmapBucket struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type SchoolHeatmap struct {
	SchoolID          string          `json:"school_id"`
	Days              int             `json:"days"`
	MinReporters      int             `json:"min_reporters"`
	SufficientSample  bool            `json:"sufficient_sample"`
	DistinctReporters int             `json:"distinct_reporters"`
	TotalCases        int             `json:"total_cases"`
	ByLocation        []HeatmapBucket `json:"by_location"`
	ByTimeBucket      []HeatmapBucket `json:"by_time_bucket"`
	ByCategory        []HeatmapBucket `json:"by_category"`
}

func ClassifyLane(in CreateCaseInput) string {
	assessment := safety.AnalyzeCaseContextDetailed(in.Description, in.IncidentLocation, in.OccurredAt)
	return classifyLaneWithAssessment(in, assessment)
}

func classifyLaneWithAssessment(in CreateCaseInput, assessment safety.CaseContextAssessment) string {
	category := strings.TrimSpace(in.Category)
	effectiveRepeated := in.Repeated || assessment.HasRepeated
	effectiveFear := in.SleepOrSchoolFear || assessment.HasFearImpact
	if in.ImminentDanger || category == CategorySelfHarm || category == CategorySensitiveMedia || assessment.Risk == safety.CaseRiskRed {
		return LaneRed
	}
	if category == CategoryPhysicalAssault || (effectiveRepeated && effectiveFear) || assessment.Risk == safety.CaseRiskOrange {
		return LaneOrange
	}
	if in.SaveOnly {
		return LaneGreen
	}
	if effectiveRepeated || effectiveFear || in.IsWitness ||
		category == CategoryCyberbullying || category == CategoryIsolation || category == CategoryWitness ||
		assessment.Risk == safety.CaseRiskYellow {
		return LaneYellow
	}
	return LaneGreen
}

func (s *Store) CreateCase(ctx context.Context, student User, in CreateCaseInput) (Case, error) {
	if student.Role != RoleStudent {
		return Case{}, ErrForbidden
	}
	studentID := strings.TrimSpace(student.ID)
	schoolID := strings.TrimSpace(student.SchoolID)
	if studentID == "" || schoolID == "" {
		return Case{}, ErrValidation
	}

	category := strings.TrimSpace(in.Category)
	if !validCaseCategories[category] {
		return Case{}, ErrValidation
	}

	description := strings.TrimSpace(in.Description)
	incidentLocation := strings.TrimSpace(in.IncidentLocation)
	occurredAt := strings.TrimSpace(in.OccurredAt)
	if utf8.RuneCountInString(description) > maxDescriptionRunes ||
		utf8.RuneCountInString(incidentLocation) > maxLocationRunes ||
		utf8.RuneCountInString(occurredAt) > maxOccurredAtRunes {
		return Case{}, ErrValidation
	}

	caseID, err := NewID("cas")
	if err != nil {
		return Case{}, err
	}

	in.Category = category
	assessment := safety.AnalyzeCaseContextDetailed(description, incidentLocation, occurredAt)
	lane := classifyLaneWithAssessment(in, assessment)
	hasSensitiveMedia := category == CategorySensitiveMedia || (assessment.LatentFlags&safety.FlagIntimateMedia != 0)
	effectiveRateLimit := caseRateLimit
	if lane == LaneRed {
		effectiveRateLimit = redCaseRateLimit
	}
	inFlightDomains := cacheDomainCase | cacheDomainHeatmap
	needAuthEvict := strings.TrimSpace(student.AnonCode) == ""
	if needAuthEvict {
		inFlightDomains |= cacheDomainAuth
	}
	var created Case
	err = s.withWriteConnDomains(ctx, inFlightDomains, cacheDomainCase|cacheDomainHeatmap, func(ctx context.Context, conn *sql.Conn) error {
		wallNow := time.Now().UTC()
		now, floorErr := s.clampWriteFloorMicro(floorKindStudentCase, studentID, wallNow, func() (string, error) {
			var latestCreatedAt string
			if err := s.stmts.latestStudentCaseCreatedAtTx.QueryRowContext(
				ctx,
				studentID,
			).Scan(&latestCreatedAt); err != nil {
				return "", err
			}
			return latestCreatedAt, nil
		})
		if floorErr != nil {
			return floorErr
		}
		nowStr := FormatTime(now)
		rateCutoff := FormatTime(wallNow.Add(-caseRateWindow))

		var recentCount int
		if err := s.stmts.caseRateCount.QueryRowContext(
			ctx,
			studentID,
			rateCutoff,
			effectiveRateLimit,
		).Scan(&recentCount); err != nil {
			return err
		}
		if recentCount >= effectiveRateLimit {
			return ErrRateLimited
		}

		slaOrangeMins, slaYellowMins, err := s.loadSchoolSLAConn(ctx, schoolID)
		if err != nil {
			return err
		}

		anonCode, err := s.ensureUserAnonCodeConn(ctx, conn, studentID, student.AnonCode)
		if err != nil {
			return err
		}

		caseCode, err := s.generateUniqueCaseCodeConn(ctx)
		if err != nil {
			return err
		}

		slaDueAt := computeSLADueAt(now, lane, slaOrangeMins, slaYellowMins)

		created = Case{
			ID:                caseID,
			CaseCode:          caseCode,
			SchoolID:          schoolID,
			ReporterID:        studentID,
			ReporterAnonCode:  anonCode,
			IsWitness:         in.IsWitness,
			Category:          category,
			ImminentDanger:    in.ImminentDanger,
			Repeated:          in.Repeated,
			SleepOrSchoolFear: in.SleepOrSchoolFear,
			Lane:              lane,
			Status:            CaseStatusNew,
			Description:       description,
			IncidentLocation:  incidentLocation,
			OccurredAt:        occurredAt,
			SLADueAt:          slaDueAt,
			HasSensitiveMedia: hasSensitiveMedia,
			CreatedAt:         nowStr,
			UpdatedAt:         nowStr,
		}

		if s.stmts.rawInsertCase != nil {
			raw := s.stmts.rawInsertCase
			raw.args[0].Value = created.ID
			raw.args[1].Value = created.CaseCode
			raw.args[2].Value = created.SchoolID
			raw.args[3].Value = created.ReporterID
			raw.args[4].Value = created.ReporterAnonCode
			raw.args[5].Value = int64(boolToInt(created.IsWitness))
			raw.args[6].Value = created.Category
			raw.args[7].Value = int64(boolToInt(created.ImminentDanger))
			raw.args[8].Value = int64(boolToInt(created.Repeated))
			raw.args[9].Value = int64(boolToInt(created.SleepOrSchoolFear))
			raw.args[10].Value = created.Lane
			raw.args[11].Value = created.Status
			raw.args[12].Value = created.Description
			raw.args[13].Value = created.IncidentLocation
			raw.args[14].Value = created.OccurredAt
			raw.args[15].Value = created.SLADueAt
			raw.args[16].Value = int64(boolToInt(created.HasSensitiveMedia))
			raw.args[17].Value = created.CreatedAt
			raw.args[18].Value = created.UpdatedAt
			if err := raw.execArgs(ctx, 19); err != nil {
				return err
			}
		} else if _, err := s.stmts.insertCase.ExecContext(
			ctx,
			created.ID,
			created.CaseCode,
			created.SchoolID,
			created.ReporterID,
			created.ReporterAnonCode,
			boolToInt(created.IsWitness),
			created.Category,
			boolToInt(created.ImminentDanger),
			boolToInt(created.Repeated),
			boolToInt(created.SleepOrSchoolFear),
			created.Lane,
			created.Status,
			created.Description,
			created.IncidentLocation,
			created.OccurredAt,
			created.SLADueAt,
			boolToInt(created.HasSensitiveMedia),
			created.CreatedAt,
			created.UpdatedAt,
		); err != nil {
			return err
		}

		var detailBuf [224]byte
		detailRaw := detailBuf[:0]
		detailRaw = append(detailRaw, `{"case_code":`...)
		detailRaw = appendJSONString(detailRaw, created.CaseCode)
		detailRaw = append(detailRaw, `,"category":`...)
		detailRaw = appendJSONString(detailRaw, created.Category)
		detailRaw = append(detailRaw, `,"is_witness":`...)
		detailRaw = strconv.AppendBool(detailRaw, created.IsWitness)
		detailRaw = append(detailRaw, `,"lane":`...)
		detailRaw = appendJSONString(detailRaw, created.Lane)
		detailRaw = append(detailRaw, `,"school_id":`...)
		detailRaw = appendJSONString(detailRaw, created.SchoolID)
		detailRaw = append(detailRaw, '}')

		if err := s.insertAuditLogConnRawAt(
			ctx,
			studentID,
			RoleStudent,
			"case_created",
			"case",
			created.ID,
			string(detailRaw),
			nowStr,
		); err != nil {
			return err
		}
		s.recordTxCaseOverlay(created)
		return nil
	}, func() {
		if needAuthEvict {
			s.authMutationSeq.Add(1)
			s.readCache.evictAuthUser(studentID)
		}
		if s.readCache != nil {
			s.readCache.schoolHeatmapVer.bump(created.SchoolID)
		}
	})
	if err != nil {
		return Case{}, err
	}
	return created, nil
}

func (s *Store) ListStudentCases(ctx context.Context, studentID string) ([]Case, error) {
	return s.listStudentCases(ctx, studentID, false)
}

func (s *Store) ListStudentCasesView(ctx context.Context, studentID string) ([]Case, error) {
	return s.listStudentCases(ctx, studentID, true)
}

func (s *Store) listStudentCases(ctx context.Context, studentID string, readOnlyView bool) ([]Case, error) {
	studentID = strings.TrimSpace(studentID)
	if studentID == "" {
		return nil, ErrValidation
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCase)
	var snapCaseEpoch uint64
	var snapStudentVer uint64
	if cacheAllowed {
		snapCaseEpoch = s.globalCaseEpoch.Load()
		snapStudentVer = s.readCache.studentCaseVer.get(studentID)
		var cached []Case
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getStudentCasesView(studentID, extGen, snapCaseEpoch, snapStudentVer)
		} else {
			cached, ok = s.readCache.getStudentCases(studentID, extGen, snapCaseEpoch, snapStudentVer)
		}
		if ok {
			return cached, nil
		}
	}

	rows, err := s.stmts.studentCases.QueryContext(
		ctx,
		studentID,
		maxCaseListLimit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cases, err := scanCases(rows)
	if err != nil {
		return nil, err
	}
	if cacheAllowed && s.canCommitScopedWrite(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, studentID, &s.readCache.studentCaseVer, snapStudentVer) {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, studentID, &s.readCache.studentCaseVer, snapStudentVer)
		}
		if readOnlyView {
			cases = trimOwnedSlice(cases)
			s.readCache.putStudentCasesOwned(studentID, extGen, snapCaseEpoch, snapStudentVer, cases, canCommitLocked)
		} else {
			s.readCache.putStudentCases(studentID, extGen, snapCaseEpoch, snapStudentVer, cases, canCommitLocked)
		}
	}
	return cases, nil
}

func (s *Store) GetStudentCaseDetail(ctx context.Context, studentID, caseID string) (CaseDetail, error) {
	return s.getStudentCaseDetail(ctx, studentID, caseID, false)
}

func (s *Store) GetStudentCaseDetailView(ctx context.Context, studentID, caseID string) (CaseDetail, error) {
	return s.getStudentCaseDetail(ctx, studentID, caseID, true)
}

func (s *Store) getStudentCaseDetail(ctx context.Context, studentID, caseID string, readOnlyView bool) (CaseDetail, error) {
	studentID = strings.TrimSpace(studentID)
	caseID = strings.TrimSpace(caseID)
	if studentID == "" || caseID == "" {
		return CaseDetail{}, ErrValidation
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCase)
	var snapCaseEpoch uint64
	var snapCaseVer uint64
	cacheKey := studentCaseDetailCacheKey{studentID: studentID, caseID: caseID}
	if cacheAllowed {
		snapCaseEpoch = s.globalCaseEpoch.Load()
		snapCaseVer = s.readCache.caseDetailVer.get(caseID)
		var cached CaseDetail
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getStudentCaseDetailView(cacheKey, extGen, snapCaseEpoch, snapCaseVer)
		} else {
			cached, ok = s.readCache.getStudentCaseDetail(cacheKey, extGen, snapCaseEpoch, snapCaseVer)
		}
		if ok {
			return cached, nil
		}
	}

	var foundCase Case
	var messages []CaseMessage
	var hasMoreMessages bool
	var attachments []CaseAttachment
	if err := s.withReadSnapshot(ctx, func(snap *readSnapshot) error {
		if snap.pinned != nil {
			if err := snap.pinned.ensureCaseDetailStmts(ctx); err != nil {
				return err
			}
		}
		var snapErr error
		foundCase, snapErr = s.loadCaseByIDSnapshot(ctx, snap, caseID)
		if snapErr != nil {
			return snapErr
		}
		if foundCase.ReporterID != studentID {
			return ErrForbidden
		}
		messages, hasMoreMessages, snapErr = s.loadCaseMessagesSnapshot(ctx, snap, caseID)
		if snapErr != nil {
			return snapErr
		}
		attachments, snapErr = s.loadCaseAttachmentsSnapshot(ctx, snap, caseID)
		return snapErr
	}); err != nil {
		return CaseDetail{}, err
	}

	detail := CaseDetail{
		Case:            foundCase,
		Messages:        messages,
		HasMoreMessages: hasMoreMessages,
		Attachments:     attachments,
	}
	if cacheAllowed && s.canCommitScopedWrite(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer) {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer)
		}
		if readOnlyView {
			detail = trimOwnedCaseDetail(detail)
			s.readCache.putStudentCaseDetailOwned(cacheKey, cachedStudentCaseDetailEntry{
				extGen:    extGen,
				caseEpoch: snapCaseEpoch,
				caseVer:   snapCaseVer,
				detail:    detail,
			}, canCommitLocked)
		} else {
			s.readCache.putStudentCaseDetail(cacheKey, cachedStudentCaseDetailEntry{
				extGen:    extGen,
				caseEpoch: snapCaseEpoch,
				caseVer:   snapCaseVer,
				detail:    detail,
			}, canCommitLocked)
		}
	}
	return detail, nil
}

func (s *Store) CloseStudentCase(ctx context.Context, student User, caseID, note string) (Case, error) {
	if student.Role != RoleStudent {
		return Case{}, ErrForbidden
	}
	studentID := strings.TrimSpace(student.ID)
	caseID = strings.TrimSpace(caseID)
	if studentID == "" || caseID == "" {
		return Case{}, ErrValidation
	}
	trimmedNote := strings.TrimSpace(note)
	if utf8.RuneCountInString(trimmedNote) > maxResolutionRunes {
		return Case{}, ErrValidation
	}

	var updatedCase Case

	err := s.withWriteConn(ctx, cacheDomainCase, func(ctx context.Context, _ *sql.Conn) error {
		foundCase, err := s.loadCaseByIDWriteConn(ctx, caseID)
		if err != nil {
			return err
		}
		if foundCase.ReporterID != studentID {
			return ErrForbidden
		}
		if foundCase.Status == CaseStatusClosed {
			return ErrInvalidTransition
		}

		now := clampMonotonicTime(time.Now().UTC(), foundCase.UpdatedAt)
		now = clampMonotonicTime(now, foundCase.CreatedAt)
		nowStr := FormatTime(now)

		prevStatus := foundCase.Status
		if trimmedNote != "" {
			foundCase.ResolutionNote = trimmedNote
		} else if strings.TrimSpace(foundCase.ResolutionNote) == "" {
			foundCase.ResolutionNote = defaultStudentCloseNote
		}
		foundCase.Status = CaseStatusClosed
		foundCase.SLADueAt = ""
		foundCase.UpdatedAt = nowStr
		foundCase.ClosedAt = nowStr

		if _, execErr := s.stmts.closeStudentCaseTx.ExecContext(
			ctx,
			foundCase.Status,
			foundCase.ResolutionNote,
			foundCase.UpdatedAt,
			foundCase.ClosedAt,
			foundCase.ID,
		); execErr != nil {
			return execErr
		}

		var auditBuf [256]byte
		auditDetail := append(auditBuf[:0], `{"case_code":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.CaseCode)
		auditDetail = append(auditDetail, `,"lane":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Lane)
		auditDetail = append(auditDetail, `,"prev_status":`...)
		auditDetail = appendJSONString(auditDetail, prevStatus)
		auditDetail = append(auditDetail, `,"status":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Status)
		auditDetail = append(auditDetail, '}')
		if err := s.insertAuditLogConnRawAt(
			ctx,
			studentID,
			RoleStudent,
			"case_closed_by_student",
			"case",
			foundCase.ID,
			string(auditDetail),
			nowStr,
		); err != nil {
			return err
		}

		updatedCase = foundCase
		s.recordTxCaseOverlay(foundCase)
		return nil
	})
	if err != nil {
		return Case{}, err
	}
	return updatedCase, nil
}

func higherPriorityLane(currentLane, candidateLane string) string {
	if lanePriorityRank(candidateLane) < lanePriorityRank(currentLane) {
		return candidateLane
	}
	return currentLane
}

func (s *Store) ReopenStudentCase(ctx context.Context, student User, caseID string, in ReopenCaseInput) (ReopenCaseResult, error) {
	if student.Role != RoleStudent {
		return ReopenCaseResult{}, ErrForbidden
	}
	studentID := strings.TrimSpace(student.ID)
	caseID = strings.TrimSpace(caseID)
	if studentID == "" || caseID == "" {
		return ReopenCaseResult{}, ErrValidation
	}
	trimmedNote := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(trimmedNote) > maxMessageRunes {
		return ReopenCaseResult{}, ErrValidation
	}
	msgBody := trimmedNote
	if msgBody == "" {
		msgBody = defaultStudentReopenMessage
	}

	var noteAssess safety.CaseContextAssessment
	if trimmedNote != "" {
		noteAssess = safety.AnalyzeCaseMessageText(trimmedNote)
	}

	msgID, err := NewID("msg")
	if err != nil {
		return ReopenCaseResult{}, err
	}

	var createdMsg CaseMessage

	err = s.withWriteConn(ctx, cacheDomainCase, func(ctx context.Context, _ *sql.Conn) error {
		foundCase, err := s.loadCaseByIDWriteConn(ctx, caseID)
		if err != nil {
			return err
		}
		if foundCase.ReporterID != studentID {
			return ErrForbidden
		}
		if foundCase.Status != CaseStatusClosed {
			return fmt.Errorf("%w: only closed cases can be reopened", ErrInvalidTransition)
		}

		baseWall := clampMonotonicTime(time.Now().UTC(), foundCase.UpdatedAt)
		baseWall = clampMonotonicTime(baseWall, foundCase.CreatedAt)
		baseWall = clampMonotonicTime(baseWall, foundCase.ClosedAt)
		now, floorErr := s.clampWriteFloorMicro(floorKindCaseMsg, foundCase.ID, baseWall, func() (string, error) {
			var latestMsgCreatedAt string
			if err := s.stmts.latestCaseMessageCreatedAtTx.QueryRowContext(
				ctx,
				foundCase.ID,
			).Scan(&latestMsgCreatedAt); err != nil {
				return "", err
			}
			return latestMsgCreatedAt, nil
		})
		if floorErr != nil {
			return floorErr
		}
		nowStr := FormatTime(now)

		isRed := in.ImminentDanger || foundCase.ImminentDanger
		if !isRed && trimmedNote != "" {
			if noteAssess.Risk == safety.CaseRiskRed {
				isRed = true
			} else if noteAssess.LatentFlags != 0 {
				crossTurnCrisis, crossErr := s.hasCrossTurnCrisisConn(ctx, foundCase, noteAssess.LatentFlags)
				if crossErr != nil {
					return crossErr
				}
				isRed = crossTurnCrisis
			}
		}

		targetLane := LaneYellow
		if isRed {
			targetLane = LaneRed
		} else if foundCase.SleepOrSchoolFear ||
			foundCase.Category == CategoryPhysicalAssault ||
			noteAssess.Risk == safety.CaseRiskOrange ||
			noteAssess.HasFearImpact {
			targetLane = LaneOrange
		}
		nextLane := higherPriorityLane(foundCase.Lane, targetLane)

		nextAssignedTo := strings.TrimSpace(foundCase.AssignedTo)
		nextStatus := CaseStatusNew
		if nextAssignedTo != "" {
			_, validAssignee, assignErr := s.resolveSchoolCounselorConn(ctx, nextAssignedTo, foundCase.SchoolID)
			if assignErr != nil {
				return assignErr
			}
			if validAssignee {
				nextStatus = CaseStatusInProgress
			} else {
				nextAssignedTo = ""
			}
		}

		slaOrangeMins, slaYellowMins, slaErr := s.loadSchoolSLAConn(ctx, foundCase.SchoolID)
		if slaErr != nil {
			return slaErr
		}
		nextSLADueAt := computeSLADueAt(now, nextLane, slaOrangeMins, slaYellowMins)

		prevStatus := foundCase.Status
		prevLane := foundCase.Lane
		prevClosedAt := foundCase.ClosedAt
		prevResolutionNote := foundCase.ResolutionNote
		prevAssignedTo := foundCase.AssignedTo

		if noteAssess.LatentFlags&safety.FlagIntimateMedia != 0 {
			foundCase.HasSensitiveMedia = true
		}
		foundCase.Status = nextStatus
		foundCase.Lane = nextLane
		foundCase.ImminentDanger = foundCase.ImminentDanger || in.ImminentDanger
		foundCase.Repeated = true
		foundCase.SLADueAt = nextSLADueAt
		foundCase.AssignedTo = nextAssignedTo
		foundCase.AssignedToName = ""
		foundCase.ResolutionNote = ""
		foundCase.UpdatedAt = nowStr
		foundCase.ClosedAt = ""

		var assignedToNull sql.NullString
		if foundCase.AssignedTo != "" {
			assignedToNull = sql.NullString{String: foundCase.AssignedTo, Valid: true}
		}

		if _, execErr := s.stmts.reopenStudentCaseTx.ExecContext(
			ctx,
			foundCase.Status,
			foundCase.Lane,
			boolToInt(foundCase.ImminentDanger),
			foundCase.SLADueAt,
			assignedToNull,
			foundCase.UpdatedAt,
			boolToInt(foundCase.HasSensitiveMedia),
			foundCase.ID,
		); execErr != nil {
			return execErr
		}

		createdMsg = CaseMessage{
			ID:         msgID,
			CaseID:     foundCase.ID,
			SenderID:   studentID,
			SenderRole: RoleStudent,
			Body:       msgBody,
			CreatedAt:  nowStr,
		}
		if insertErr := s.insertCaseMessageConn(ctx, createdMsg); insertErr != nil {
			return insertErr
		}

		var auditBuf [512]byte
		auditDetail := append(auditBuf[:0], `{"assigned_to":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.AssignedTo)
		auditDetail = append(auditDetail, `,"case_code":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.CaseCode)
		auditDetail = append(auditDetail, `,"imminent_danger":`...)
		auditDetail = strconv.AppendBool(auditDetail, foundCase.ImminentDanger)
		auditDetail = append(auditDetail, `,"lane":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Lane)
		auditDetail = append(auditDetail, `,"message_id":`...)
		auditDetail = appendJSONString(auditDetail, createdMsg.ID)
		auditDetail = append(auditDetail, `,"prev_assigned_to":`...)
		auditDetail = appendJSONString(auditDetail, prevAssignedTo)
		auditDetail = append(auditDetail, `,"prev_closed_at":`...)
		auditDetail = appendJSONString(auditDetail, prevClosedAt)
		auditDetail = append(auditDetail, `,"prev_lane":`...)
		auditDetail = appendJSONString(auditDetail, prevLane)
		auditDetail = append(auditDetail, `,"prev_resolution_note":`...)
		auditDetail = appendJSONString(auditDetail, prevResolutionNote)
		auditDetail = append(auditDetail, `,"prev_status":`...)
		auditDetail = appendJSONString(auditDetail, prevStatus)
		auditDetail = append(auditDetail, `,"status":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Status)
		auditDetail = append(auditDetail, '}')
		if auditErr := s.insertAuditLogConnRawAt(
			ctx,
			studentID,
			RoleStudent,
			"case_reopened_by_student",
			"case",
			foundCase.ID,
			string(auditDetail),
			nowStr,
		); auditErr != nil {
			return auditErr
		}

		s.recordTxCaseOverlay(foundCase)
		return nil
	})
	if err != nil {
		return ReopenCaseResult{}, err
	}

	detail, err := s.GetStudentCaseDetail(ctx, studentID, caseID)
	if err != nil {
		return ReopenCaseResult{}, err
	}
	return ReopenCaseResult{
		Detail:  detail,
		Message: createdMsg,
	}, nil
}

func (s *Store) DeleteStudentCase(ctx context.Context, student User, caseID, confirmCaseCode string) (Case, error) {
	if student.Role != RoleStudent {
		return Case{}, ErrForbidden
	}
	studentID := strings.TrimSpace(student.ID)
	caseID = strings.TrimSpace(caseID)
	if studentID == "" || caseID == "" {
		return Case{}, ErrValidation
	}

	var deletedCase Case
	var storedAttachmentIDs []string

	err := s.withWriteConnPostCommit(ctx, cacheDomainCase|cacheDomainHeatmap, func(ctx context.Context, _ *sql.Conn) error {
		foundCase, err := s.loadCaseByIDWriteConn(ctx, caseID)
		if err != nil {
			return err
		}
		if foundCase.ReporterID != studentID {
			return ErrForbidden
		}
		if foundCase.Status != CaseStatusClosed {
			return fmt.Errorf("%w: only closed cases can be deleted", ErrInvalidTransition)
		}

		trimmedConfirm := strings.TrimSpace(confirmCaseCode)
		expectedCode := strings.TrimSpace(foundCase.CaseCode)
		if trimmedConfirm == "" || expectedCode == "" || !strings.EqualFold(trimmedConfirm, expectedCode) {
			return fmt.Errorf("%w: confirm_case_code does not match", ErrValidation)
		}

		rows, err := s.stmts.listCaseStoredAttachmentIDsTx.QueryContext(ctx, foundCase.ID)
		if err != nil {
			return err
		}
		attachmentIDs := make([]string, 0, 4)
		var attachmentID string
		attDest := [1]any{&attachmentID}
		attDestSlice := attDest[:]
		for rows.Next() {
			if scanErr := rows.Scan(attDestSlice...); scanErr != nil {
				_ = rows.Close()
				return scanErr
			}
			attachmentIDs = append(attachmentIDs, attachmentID)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			_ = rows.Close()
			return rowsErr
		}
		if closeErr := rows.Close(); closeErr != nil {
			return closeErr
		}

		if _, err := s.stmts.deleteCaseMessagesByCaseTx.ExecContext(ctx, foundCase.ID); err != nil {
			return err
		}
		if _, err := s.stmts.deleteCaseAttachmentsByCaseTx.ExecContext(ctx, foundCase.ID); err != nil {
			return err
		}
		execResult, err := s.stmts.deleteCaseByIDTx.ExecContext(ctx, foundCase.ID)
		if err != nil {
			return err
		}
		affected, err := execResult.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return ErrNotFound
		}

		var auditBuf [256]byte
		auditDetail := append(auditBuf[:0], `{"case_code":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.CaseCode)
		auditDetail = append(auditDetail, `,"deleted_attachments":`...)
		auditDetail = strconv.AppendInt(auditDetail, int64(len(attachmentIDs)), 10)
		auditDetail = append(auditDetail, `,"lane":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Lane)
		auditDetail = append(auditDetail, `,"status":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Status)
		auditDetail = append(auditDetail, '}')
		if err := s.insertAuditLogConnRaw(
			ctx,
			studentID,
			RoleStudent,
			"case_deleted_by_student",
			"case",
			foundCase.ID,
			string(auditDetail),
		); err != nil {
			return err
		}

		deletedCase = foundCase
		storedAttachmentIDs = attachmentIDs
		s.recordTxCaseDeleted(foundCase)
		return nil
	}, func() {
		s.deleteTimeFloor(floorKindCaseMsg, deletedCase.ID)
		s.deleteTimeFloor(floorKindCaseAtt, deletedCase.ID)
		if s.readCache != nil && deletedCase.SchoolID != "" {
			s.readCache.schoolHeatmapVer.bump(deletedCase.SchoolID)
		}
	})
	if err != nil {
		return Case{}, err
	}

	s.removeCaseEvidenceFiles(s.resolvedDataDir(), deletedCase.ID, storedAttachmentIDs)
	return deletedCase, nil
}

func (s *Store) AddCaseMessage(ctx context.Context, actor User, caseID, body string) (CaseMessage, Case, error) {
	msg, updatedCase, _, err := s.AddCaseMessageWithEscalation(ctx, actor, caseID, body)
	return msg, updatedCase, err
}

func (s *Store) AddCaseMessageWithEscalation(ctx context.Context, actor User, caseID, body string) (CaseMessage, Case, bool, error) {
	return s.AddCaseMessageWithAnalysis(ctx, actor, caseID, body, nil)
}

func ValidateCaseMessageBody(body string) error {
	trimmedBody := strings.TrimSpace(body)
	if trimmedBody == "" || utf8.RuneCountInString(trimmedBody) > maxMessageRunes {
		return ErrValidation
	}
	return nil
}

type preCaseCrisisSnapshot struct {
	id               string
	description      string
	incidentLocation string
	occurredAt       string
}

type addCaseMessageOp struct {
	actor                 User
	caseID                string
	trimmedBody           string
	msgID                 string
	msgAssess             safety.CaseContextAssessment
	preCaseMeta           preCaseCrisisSnapshot
	hasPreCaseMeta        bool
	precomputedCaseLatent safety.LatentCrisisFlags
	precomputedPrior      safety.LatentCrisisFlags
	precomputedCaseCrisis bool
	precomputedReady      bool
	seenMsgCount          int
	seenMaxRowID          int64
	createdMsg            CaseMessage
	updatedCase           Case
	escalatedToRed        bool
}

func (s *Store) execAddCaseMessageConn(ctx context.Context, _ *sql.Conn, op *addCaseMessageOp) error {
	op.escalatedToRed = false
	escalatedToOrange := false
	foundCase, err := s.loadCaseByIDWriteConn(ctx, op.caseID)
	if err != nil {
		return err
	}
	if err := s.authorizeCaseActorConn(ctx, op.actor, foundCase); err != nil {
		return err
	}
	if foundCase.Status == CaseStatusClosed {
		return ErrInvalidTransition
	}

	baseWall := clampMonotonicTime(time.Now().UTC(), foundCase.UpdatedAt)
	now, ok := s.tryClampWriteFloorFast(floorKindCaseMsg, foundCase.ID, baseWall)
	if !ok {
		var latestMsgCreatedAt string
		if scanErr := s.stmts.latestCaseMessageCreatedAtTx.QueryRowContext(
			ctx,
			foundCase.ID,
		).Scan(&latestMsgCreatedAt); scanErr != nil {
			return scanErr
		}
		now = s.recordWriteFloorRaw(floorKindCaseMsg, foundCase.ID, now, latestMsgCreatedAt)
	}
	nowStr := FormatTime(now)

	if op.actor.Role == RoleStudent && foundCase.Lane != LaneRed {
		if op.msgAssess.Risk == safety.CaseRiskRed {
			op.escalatedToRed = true
		} else if op.msgAssess.LatentFlags != 0 {
			canReusePrecomputed := op.precomputedReady &&
				op.hasPreCaseMeta &&
				op.preCaseMeta.id == foundCase.ID &&
				op.preCaseMeta.description == foundCase.Description &&
				op.preCaseMeta.incidentLocation == foundCase.IncidentLocation &&
				op.preCaseMeta.occurredAt == foundCase.OccurredAt
			if canReusePrecomputed {
				if op.precomputedCaseCrisis {
					op.escalatedToRed = true
				} else {
					curCount, curMaxRowID, snapErr := s.loadStudentMessageSnapshotConn(ctx, foundCase.ID)
					if snapErr != nil {
						return snapErr
					}
					if curCount == op.seenMsgCount && curMaxRowID == op.seenMaxRowID {
						op.escalatedToRed = safety.HasCrossTurnCrisis(op.precomputedPrior, op.msgAssess.LatentFlags)
					} else {
						priorLatent := op.precomputedCaseLatent
						priorMsgs, err := s.loadRecentStudentMessageBodiesConn(ctx, foundCase.ID, caseMsgCrisisLookback)
						if err != nil {
							return err
						}
						for _, priorBody := range priorMsgs {
							priorLatent |= safety.AnalyzeCaseMessageText(priorBody).LatentFlags
							if safety.HasCrossTurnCrisis(priorLatent, op.msgAssess.LatentFlags) {
								op.escalatedToRed = true
								break
							}
						}
					}
				}
			} else {
				crossTurnCrisis, crossErr := s.hasCrossTurnCrisisConn(ctx, foundCase, op.msgAssess.LatentFlags)
				if crossErr != nil {
					return crossErr
				}
				op.escalatedToRed = crossTurnCrisis
			}
		}

		if !op.escalatedToRed && (foundCase.Lane == LaneGreen || foundCase.Lane == LaneYellow) {
			if op.msgAssess.Risk == safety.CaseRiskOrange ||
				(foundCase.Repeated && op.msgAssess.HasFearImpact) ||
				(foundCase.SleepOrSchoolFear && op.msgAssess.HasRepeated) {
				escalatedToOrange = true
			}
		}
	}

	markSensitiveMedia := op.actor.Role == RoleStudent && (op.msgAssess.LatentFlags&safety.FlagIntimateMedia != 0)
	if markSensitiveMedia {
		foundCase.HasSensitiveMedia = true
	}

	op.createdMsg = CaseMessage{
		ID:         op.msgID,
		CaseID:     foundCase.ID,
		SenderID:   op.actor.ID,
		SenderRole: op.actor.Role,
		Body:       op.trimmedBody,
		CreatedAt:  nowStr,
	}

	var caseIDVal driver.Value = foundCase.ID
	var actorIDVal driver.Value = op.actor.ID
	var nowVal driver.Value = nowStr
	roleVal := driverValueForRole(op.actor.Role)

	if s.stmts.rawInsertCaseMessage != nil {
		rawMsg := s.stmts.rawInsertCaseMessage
		rawMsg.args[0].Value = op.msgID
		rawMsg.args[1].Value = caseIDVal
		rawMsg.args[2].Value = actorIDVal
		rawMsg.args[3].Value = roleVal
		rawMsg.args[4].Value = op.trimmedBody
		rawMsg.args[5].Value = nowVal
		if err := rawMsg.execArgs(ctx, 6); err != nil {
			return err
		}
	} else if err := s.insertCaseMessageConn(ctx, op.createdMsg); err != nil {
		return err
	}

	if op.escalatedToRed {
		foundCase.Lane = LaneRed
		foundCase.SLADueAt = FormatTime(now.Add(redSLAMinutes * time.Minute))
		foundCase.UpdatedAt = nowStr
		if s.stmts.rawEscalateCaseLaneTx != nil {
			rawEsc := s.stmts.rawEscalateCaseLaneTx
			rawEsc.args[0].Value = driverValueForLane(foundCase.Lane)
			rawEsc.args[1].Value = foundCase.SLADueAt
			rawEsc.args[2].Value = nowVal
			rawEsc.args[3].Value = driverValueForBoolInt(foundCase.HasSensitiveMedia)
			rawEsc.args[4].Value = caseIDVal
			if execErr := rawEsc.execArgs(ctx, 5); execErr != nil {
				return execErr
			}
		} else if _, execErr := s.stmts.escalateCaseLaneTx.ExecContext(
			ctx,
			foundCase.Lane,
			foundCase.SLADueAt,
			foundCase.UpdatedAt,
			boolToInt(foundCase.HasSensitiveMedia),
			foundCase.ID,
		); execErr != nil {
			return execErr
		}
	} else if escalatedToOrange {
		slaOrangeMins, slaYellowMins, err := s.loadSchoolSLAConn(ctx, foundCase.SchoolID)
		if err != nil {
			return err
		}
		foundCase.Lane = LaneOrange
		foundCase.SLADueAt = computeSLADueAt(now, LaneOrange, slaOrangeMins, slaYellowMins)
		foundCase.UpdatedAt = nowStr
		if s.stmts.rawEscalateCaseLaneTx != nil {
			rawEsc := s.stmts.rawEscalateCaseLaneTx
			rawEsc.args[0].Value = driverValueForLane(foundCase.Lane)
			rawEsc.args[1].Value = foundCase.SLADueAt
			rawEsc.args[2].Value = nowVal
			rawEsc.args[3].Value = driverValueForBoolInt(foundCase.HasSensitiveMedia)
			rawEsc.args[4].Value = caseIDVal
			if execErr := rawEsc.execArgs(ctx, 5); execErr != nil {
				return execErr
			}
		} else if _, execErr := s.stmts.escalateCaseLaneTx.ExecContext(
			ctx,
			foundCase.Lane,
			foundCase.SLADueAt,
			foundCase.UpdatedAt,
			boolToInt(foundCase.HasSensitiveMedia),
			foundCase.ID,
		); execErr != nil {
			return execErr
		}
	} else if markSensitiveMedia {
		if _, err := s.stmts.touchCaseSensitiveMediaTx.ExecContext(
			ctx,
			nowStr,
			foundCase.ID,
		); err != nil {
			return err
		}
		foundCase.UpdatedAt = nowStr
	} else {
		if s.stmts.rawTouchCaseUpdatedAt != nil {
			rawTouch := s.stmts.rawTouchCaseUpdatedAt
			rawTouch.args[0].Value = nowVal
			rawTouch.args[1].Value = caseIDVal
			if err := rawTouch.execArgs(ctx, 2); err != nil {
				return err
			}
		} else if _, err := s.stmts.touchCaseUpdatedAt.ExecContext(
			ctx,
			nowStr,
			foundCase.ID,
		); err != nil {
			return err
		}
		foundCase.UpdatedAt = nowStr
	}

	op.updatedCase = foundCase
	s.recordTxCaseOverlay(foundCase)

	var detailBuf [160]byte
	detailRaw := detailBuf[:0]
	detailRaw = append(detailRaw, '{')
	if op.escalatedToRed {
		detailRaw = append(detailRaw, `"escalated_to_red":true,`...)
	} else if escalatedToOrange {
		detailRaw = append(detailRaw, `"escalated_to_orange":true,`...)
	}
	detailRaw = append(detailRaw, `"message_id":`...)
	detailRaw = appendJSONString(detailRaw, op.createdMsg.ID)
	detailRaw = append(detailRaw, `,"sender_role":`...)
	detailRaw = appendJSONString(detailRaw, op.actor.Role)
	detailRaw = append(detailRaw, '}')

	return s.insertAuditLogConnValuesAt(
		ctx,
		actorIDVal,
		roleVal,
		dvActionCaseMsgSent,
		dvTargetCase,
		caseIDVal,
		string(detailRaw),
		nowVal,
	)
}

func (s *Store) AddCaseMessageWithAnalysis(ctx context.Context, actor User, caseID, body string, precomputed *safety.CaseContextAssessment) (CaseMessage, Case, bool, error) {
	trimmedBody := strings.TrimSpace(body)
	if err := ValidateCaseMessageBody(trimmedBody); err != nil {
		return CaseMessage{}, Case{}, false, err
	}
	if actor.Role != RoleStudent && actor.Role != RoleCounselor && actor.Role != RoleSchoolStaff {
		return CaseMessage{}, Case{}, false, ErrForbidden
	}
	actorID := strings.TrimSpace(actor.ID)
	caseID = strings.TrimSpace(caseID)
	if actorID == "" || caseID == "" {
		return CaseMessage{}, Case{}, false, ErrValidation
	}
	actor.ID = actorID

	msgID, err := NewID("msg")
	if err != nil {
		return CaseMessage{}, Case{}, false, err
	}

	op := addCaseMessageOp{
		actor:       actor,
		caseID:      caseID,
		trimmedBody: trimmedBody,
		msgID:       msgID,
	}

	if actor.Role == RoleStudent {
		if precomputed != nil {
			op.msgAssess = *precomputed
		} else {
			op.msgAssess = safety.AnalyzeCaseMessageText(trimmedBody)
		}
		if op.msgAssess.Risk != safety.CaseRiskRed && op.msgAssess.LatentFlags != 0 {
			if loadedCase, loadErr := s.loadCaseByIDRead(ctx, caseID); loadErr == nil &&
				loadedCase.ReporterID == actorID &&
				loadedCase.Status != CaseStatusClosed &&
				loadedCase.Lane != LaneRed {
				op.hasPreCaseMeta = true
				op.preCaseMeta = preCaseCrisisSnapshot{
					id:               loadedCase.ID,
					description:      loadedCase.Description,
					incidentLocation: loadedCase.IncidentLocation,
					occurredAt:       loadedCase.OccurredAt,
				}
				op.precomputedCaseLatent = safety.AnalyzeCaseContextDetailed(
					loadedCase.Description,
					loadedCase.IncidentLocation,
					loadedCase.OccurredAt,
				).LatentFlags
				op.precomputedPrior = op.precomputedCaseLatent
				if safety.HasCrossTurnCrisis(op.precomputedCaseLatent, op.msgAssess.LatentFlags) {
					op.precomputedCaseCrisis = true
					op.precomputedReady = true
				} else if count, maxRowID, recentLatent, recentErr := s.analyzeRecentStudentMessagesRead(
					ctx,
					loadedCase.ID,
					caseMsgCrisisLookback,
					op.precomputedCaseLatent,
					op.msgAssess.LatentFlags,
				); recentErr == nil {
					op.seenMsgCount = count
					op.seenMaxRowID = maxRowID
					op.precomputedPrior = recentLatent
					op.precomputedReady = true
				}
			}
		}
	}

	const domains = cacheDomainCase | cacheDomainAudit
	var lb leaderWriteBatch
	started, beginErr := s.tryBeginLeaderWrite(ctx, &lb, domains)
	if beginErr != nil {
		return CaseMessage{}, Case{}, false, beginErr
	}
	if started {
		defer s.finishLeaderWrite(&lb)
		opErr := s.execAddCaseMessageConn(ctx, s.writeConn, &op)
		_, err = s.commitLeaderWrite(ctx, &lb, domains, opErr)
		if err == nil {
			s.finishLeaderWrite(&lb)
		}
	} else {
		err = enqueueWriteConnOp(s, ctx, domains, domains, &op, (*Store).execAddCaseMessageConn, nil)
	}
	if err != nil {
		return CaseMessage{}, Case{}, false, err
	}
	return op.createdMsg, op.updatedCase, op.escalatedToRed, nil
}

func (s *Store) hasCrossTurnCrisisConn(ctx context.Context, foundCase Case, msgLatent safety.LatentCrisisFlags) (bool, error) {
	if msgLatent == 0 {
		return false, nil
	}
	priorLatent := safety.AnalyzeCaseContextDetailed(
		foundCase.Description,
		foundCase.IncidentLocation,
		foundCase.OccurredAt,
	).LatentFlags
	if safety.HasCrossTurnCrisis(priorLatent, msgLatent) {
		return true, nil
	}
	priorMsgs, err := s.loadRecentStudentMessageBodiesConn(ctx, foundCase.ID, caseMsgCrisisLookback)
	if err != nil {
		return false, err
	}
	for _, priorBody := range priorMsgs {
		priorLatent |= safety.AnalyzeCaseMessageText(priorBody).LatentFlags
		if safety.HasCrossTurnCrisis(priorLatent, msgLatent) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) insertCaseMessageConn(ctx context.Context, msg CaseMessage) error {
	if s.stmts.rawInsertCaseMessage != nil {
		rawMsg := s.stmts.rawInsertCaseMessage
		rawMsg.args[0].Value = msg.ID
		rawMsg.args[1].Value = msg.CaseID
		rawMsg.args[2].Value = msg.SenderID
		rawMsg.args[3].Value = driverValueForRole(msg.SenderRole)
		rawMsg.args[4].Value = msg.Body
		rawMsg.args[5].Value = msg.CreatedAt
		return rawMsg.execArgs(ctx, 6)
	}
	_, err := s.stmts.insertCaseMessage.ExecContext(
		ctx,
		msg.ID,
		msg.CaseID,
		msg.SenderID,
		msg.SenderRole,
		msg.Body,
		msg.CreatedAt,
	)
	return err
}

func (s *Store) analyzeRecentStudentMessagesRead(
	ctx context.Context,
	caseID string,
	limit int,
	baseLatent safety.LatentCrisisFlags,
	currentLatent safety.LatentCrisisFlags,
) (int, int64, safety.LatentCrisisFlags, error) {
	rows, err := s.stmts.studentCaseMsgSnapshotAndRecentRead.QueryContext(ctx, caseID, caseID, limit)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()

	var msgCount int
	var maxRowID int64
	priorLatent := baseLatent
	triggered := safety.HasCrossTurnCrisis(priorLatent, currentLatent)
	var rowKind int
	var rowCount int
	var rowMaxRowID int64
	var body string
	dest := [4]any{&rowKind, &rowCount, &rowMaxRowID, &body}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return 0, 0, 0, err
		}
		if rowKind == 0 {
			msgCount = rowCount
			maxRowID = rowMaxRowID
			continue
		}
		if triggered {
			continue
		}
		priorLatent |= safety.AnalyzeCaseMessageText(body).LatentFlags
		if safety.HasCrossTurnCrisis(priorLatent, currentLatent) {
			triggered = true
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, 0, err
	}
	return msgCount, maxRowID, priorLatent, nil
}

func (s *Store) loadStudentMessageSnapshotConn(ctx context.Context, caseID string) (int, int64, error) {
	var msgCount int
	var maxRowID int64
	if err := s.stmts.studentCaseMsgSnapshotTx.QueryRowContext(ctx, caseID).Scan(&msgCount, &maxRowID); err != nil {
		return 0, 0, err
	}
	return msgCount, maxRowID, nil
}

func (s *Store) loadRecentStudentMessageBodiesConn(ctx context.Context, caseID string, limit int) ([]string, error) {
	rows, err := s.stmts.recentStudentCaseMessages.QueryContext(ctx, caseID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bodies := make([]string, 0, limit)
	var body string
	dest := [1]any{&body}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		bodies = append(bodies, body)
	}
	return bodies, rows.Err()
}

func (s *Store) PreflightStudentCaseAttachment(ctx context.Context, student User, caseID string) (StudentAttachmentPreflight, error) {
	if student.Role != RoleStudent {
		return StudentAttachmentPreflight{}, ErrForbidden
	}
	studentID := strings.TrimSpace(student.ID)
	caseID = strings.TrimSpace(caseID)
	if studentID == "" || caseID == "" {
		return StudentAttachmentPreflight{}, ErrValidation
	}
	foundCase, err := s.loadCaseByIDRead(ctx, caseID)
	if err != nil {
		return StudentAttachmentPreflight{}, err
	}
	if foundCase.ReporterID != studentID {
		return StudentAttachmentPreflight{}, ErrForbidden
	}
	if foundCase.Status == CaseStatusClosed {
		return StudentAttachmentPreflight{}, ErrInvalidTransition
	}
	count, err := s.countCaseAttachmentsRead(ctx, foundCase.ID)
	if err != nil {
		return StudentAttachmentPreflight{}, err
	}
	if count >= MaxAttachmentsPerCase {
		return StudentAttachmentPreflight{}, fmt.Errorf("%w: maximum attachments per case reached", ErrValidation)
	}
	var recentLatent safety.LatentCrisisFlags
	msgRows, err := s.stmts.recentStudentCaseMessagesRead.QueryContext(ctx, foundCase.ID, caseMsgCrisisLookback)
	if err != nil {
		return StudentAttachmentPreflight{}, err
	}
	var body string
	msgDest := [1]any{&body}
	msgDestSlice := msgDest[:]
	for msgRows.Next() {
		if scanErr := msgRows.Scan(msgDestSlice...); scanErr != nil {
			_ = msgRows.Close()
			return StudentAttachmentPreflight{}, scanErr
		}
		recentLatent |= safety.AnalyzeCaseMessageText(body).LatentFlags
	}
	if rowsErr := msgRows.Err(); rowsErr != nil {
		_ = msgRows.Close()
		return StudentAttachmentPreflight{}, rowsErr
	}
	_ = msgRows.Close()
	hasSensitiveMedia := foundCase.HasSensitiveMedia ||
		foundCase.Category == CategorySensitiveMedia ||
		(recentLatent&safety.FlagIntimateMedia != 0)
	if !hasSensitiveMedia {
		caseLatent := safety.AnalyzeCaseContextDetailed(
			foundCase.Description,
			foundCase.IncidentLocation,
			foundCase.OccurredAt,
		).LatentFlags
		if caseLatent&safety.FlagIntimateMedia != 0 {
			hasSensitiveMedia = true
		}
	}
	return StudentAttachmentPreflight{
		Case:              foundCase,
		Count:             count,
		RecentMsgLatent:   recentLatent,
		HasSensitiveMedia: hasSensitiveMedia,
	}, nil
}

func (s *Store) CheckStudentCaseAttachmentAccess(ctx context.Context, student User, caseID string) error {
	_, err := s.PreflightStudentCaseAttachment(ctx, student, caseID)
	return err
}

func (s *Store) AddCaseAttachment(ctx context.Context, student User, caseID string, in AddAttachmentInput) (CaseAttachment, Case, error) {
	att, updatedCase, _, err := s.addCaseAttachment(ctx, student, caseID, in, nil)
	return att, updatedCase, err
}

func (s *Store) AddCaseAttachmentWithEscalation(ctx context.Context, student User, caseID string, in AddAttachmentInput) (CaseAttachment, Case, bool, error) {
	return s.addCaseAttachment(ctx, student, caseID, in, nil)
}

func (s *Store) AddCaseAttachmentWithPreflight(ctx context.Context, student User, caseID string, in AddAttachmentInput, preflight *StudentAttachmentPreflight) (CaseAttachment, Case, bool, error) {
	return s.addCaseAttachment(ctx, student, caseID, in, preflight)
}

func (s *Store) addCaseAttachment(ctx context.Context, student User, caseID string, in AddAttachmentInput, preflight *StudentAttachmentPreflight) (CaseAttachment, Case, bool, error) {
	if in.Streamed != nil {
		if in.Streamed.TempPath != "" {
			incomingStageName := filepath.Base(in.Streamed.TempPath)
			s.registerActiveStageFile(incomingStageName)
			defer s.unregisterActiveStageFile(incomingStageName)
		}
		defer in.Streamed.Cleanup()
	}
	if student.Role != RoleStudent {
		return CaseAttachment{}, Case{}, false, ErrForbidden
	}
	studentID := strings.TrimSpace(student.ID)
	caseID = strings.TrimSpace(caseID)
	if studentID == "" || caseID == "" {
		return CaseAttachment{}, Case{}, false, ErrValidation
	}
	student.ID = studentID
	hasStreamed := in.Streamed != nil && in.Streamed.Size > 0
	if hasStreamed {
		if in.Streamed.Size > MaxAttachmentBytes {
			return CaseAttachment{}, Case{}, false, ErrValidation
		}
	} else if len(in.Content) > MaxAttachmentBytes {
		return CaseAttachment{}, Case{}, false, ErrValidation
	}

	mimeType, mimeErr := normalizeAndValidateAttachmentMIME(in.MIMEType)
	if mimeErr != nil {
		return CaseAttachment{}, Case{}, false, mimeErr
	}
	metadataNote := strings.TrimSpace(in.MetadataNote)
	if utf8.RuneCountInString(metadataNote) > maxMetadataNoteRunes {
		return CaseAttachment{}, Case{}, false, ErrValidation
	}
	fileName := strings.TrimSpace(in.FileName)
	if utf8.RuneCountInString(fileName) > maxMetadataNoteRunes {
		return CaseAttachment{}, Case{}, false, ErrValidation
	}

	providedHash := strings.ToLower(strings.TrimSpace(in.SHA256Hash))
	var sha256Hash string
	if hasStreamed {
		computedHash := strings.ToLower(strings.TrimSpace(in.Streamed.SHA256Hash))
		if !isValidSHA256Hex(computedHash) {
			return CaseAttachment{}, Case{}, false, ErrValidation
		}
		if providedHash != "" && providedHash != computedHash {
			return CaseAttachment{}, Case{}, false, ErrValidation
		}
		sha256Hash = computedHash
	} else if len(in.Content) > 0 {
		sum := sha256.Sum256(in.Content)
		computedHash := hex.EncodeToString(sum[:])
		if providedHash != "" && providedHash != computedHash {
			return CaseAttachment{}, Case{}, false, ErrValidation
		}
		sha256Hash = computedHash
	} else {
		if !isValidSHA256Hex(providedHash) {
			return CaseAttachment{}, Case{}, false, ErrValidation
		}
		sha256Hash = providedHash
	}

	var preCase Case
	if preflight != nil && preflight.Case.ID == caseID && preflight.Case.ReporterID == student.ID {
		preCase = preflight.Case
		if !preCase.HasSensitiveMedia {
			if freshCase, freshErr := s.loadCaseByIDRead(ctx, caseID); freshErr == nil && freshCase.ID == caseID {
				preCase = freshCase
			}
		}
	} else {
		var err error
		preCase, err = s.loadCaseByIDRead(ctx, caseID)
		if err != nil {
			return CaseAttachment{}, Case{}, false, err
		}
		if preCase.ReporterID != student.ID {
			return CaseAttachment{}, Case{}, false, ErrForbidden
		}
		if preCase.Status == CaseStatusClosed {
			return CaseAttachment{}, Case{}, false, ErrInvalidTransition
		}
		preCount, err := s.countCaseAttachmentsRead(ctx, preCase.ID)
		if err != nil {
			return CaseAttachment{}, Case{}, false, err
		}
		if preCount >= MaxAttachmentsPerCase {
			return CaseAttachment{}, Case{}, false, fmt.Errorf("%w: maximum attachments per case reached", ErrValidation)
		}
	}

	attachmentID, err := NewID("att")
	if err != nil {
		return CaseAttachment{}, Case{}, false, err
	}

	var noteAssess safety.CaseContextAssessment
	scanFileName := normalizeAttachmentFileNameForScan(fileName)
	if metadataNote != "" || scanFileName != "" {
		noteAssess = safety.AnalyzeCaseContextDetailed(metadataNote, scanFileName, "")
	}
	noteDirectSensitiveOrRed := noteAssess.Risk == safety.CaseRiskRed || (noteAssess.LatentFlags&safety.FlagIntimateMedia != 0)
	preNoteSensitiveOrRed := noteDirectSensitiveOrRed
	var preCaseLatent safety.LatentCrisisFlags
	var prePriorLatent safety.LatentCrisisFlags
	preCaseLatentComputed := false
	preCrossTurnCaseCrisis := false
	preCrossTurnReady := false
	seenMsgCount := 0
	var seenMaxRowID int64

	preCaseSensitive := preCase.Category == CategorySensitiveMedia || preCase.HasSensitiveMedia
	if preflight != nil && preflight.Case.ID == caseID && preflight.Case.ReporterID == student.ID {
		if preflight.HasSensitiveMedia || (preflight.RecentMsgLatent&safety.FlagIntimateMedia != 0) {
			preCaseSensitive = true
		}
	}
	if !preCaseSensitive && !in.SensitiveUnder18 && !preNoteSensitiveOrRed {
		preCaseLatent = safety.AnalyzeCaseContextDetailed(
			preCase.Description,
			preCase.IncidentLocation,
			preCase.OccurredAt,
		).LatentFlags
		preCaseLatentComputed = true
		if preCaseLatent&safety.FlagIntimateMedia != 0 {
			preCaseSensitive = true
		} else if noteAssess.LatentFlags != 0 {
			prePriorLatent = preCaseLatent
			if safety.HasCrossTurnCrisis(preCaseLatent, noteAssess.LatentFlags) {
				preCrossTurnCaseCrisis = true
				preCrossTurnReady = true
				preNoteSensitiveOrRed = true
			} else if count, maxRowID, recentLatent, recentErr := s.analyzeRecentStudentMessagesRead(
				ctx,
				preCase.ID,
				caseMsgCrisisLookback,
				preCaseLatent,
				noteAssess.LatentFlags,
			); recentErr == nil {
				seenMsgCount = count
				seenMaxRowID = maxRowID
				prePriorLatent = recentLatent
				preCrossTurnReady = true
				if (recentLatent&safety.FlagIntimateMedia != 0) || safety.HasCrossTurnCrisis(recentLatent, noteAssess.LatentFlags) {
					preNoteSensitiveOrRed = true
				}
			}
		}
	}

	preSensitive := preCaseSensitive || in.SensitiveUnder18 || preNoteSensitiveOrRed
	if preSensitive && in.Streamed != nil {
		in.Streamed.Cleanup()
	}
	mimeValidated := false
	if !preSensitive && noteAssess.LatentFlags == 0 && (hasStreamed || len(in.Content) > 0) {
		sniffBytes := in.Content
		if hasStreamed {
			sniffBytes = in.Streamed.SniffHead
		}
		detectedMIME, detectErr := validateAttachmentContentMIME(sniffBytes)
		if detectErr != nil {
			if in.Streamed != nil {
				in.Streamed.Cleanup()
			}
			return CaseAttachment{}, Case{}, false, detectErr
		}
		if !isCompatibleAttachmentMIME(mimeType, detectedMIME) {
			if in.Streamed != nil {
				in.Streamed.Cleanup()
			}
			return CaseAttachment{}, Case{}, false, fmt.Errorf("%w: attachment mime_type does not match content", ErrValidation)
		}
		mimeType = detectedMIME
		mimeValidated = true
	}

	var inlinePayload []byte
	if hasStreamed && in.Streamed.TempPath == "" && len(in.Streamed.Inline) > 0 {
		inlinePayload = in.Streamed.Inline
	} else if !hasStreamed && len(in.Content) > 0 {
		inlinePayload = in.Content
	}

	realDataDir := s.resolvedDataDir()
	hasPayloadToStore := (hasStreamed && in.Streamed.TempPath != "") || len(inlinePayload) > 0

	var preStageName string
	var preStagedPath string
	if realDataDir != "" && hasStreamed && in.Streamed.TempPath != "" && !preSensitive && noteAssess.LatentFlags == 0 {
		var preStageErr error
		preStageName, preStagedPath, preStageErr = s.prepareEvidenceStageFile(realDataDir, in.Streamed, nil)
		if preStageErr != nil {
			return CaseAttachment{}, Case{}, false, preStageErr
		}
		defer func() {
			if preStagedPath != "" {
				_ = os.Remove(preStagedPath)
			}
			if preStageName != "" {
				s.unregisterActiveStageFile(preStageName)
			}
		}()
	}

	var stagedFilePath string
	var stagedRelPath string
	var stagedCaseID string
	var createdAtt CaseAttachment
	var updatedCase Case
	var escalatedToRed bool

	err = s.withWriteConn(ctx, cacheDomainCase|cacheDomainAudit, func(ctx context.Context, _ *sql.Conn) error {
		escalatedToRed = false
		stagedFilePath = ""
		stagedRelPath = ""
		stagedCaseID = ""
		foundCase, err := s.loadCaseByIDConn(ctx, caseID)
		if err != nil {
			return err
		}
		if foundCase.ReporterID != student.ID {
			return ErrForbidden
		}
		if foundCase.Status == CaseStatusClosed {
			return ErrInvalidTransition
		}
		attCount, err := s.countCaseAttachmentsConn(ctx, foundCase.ID)
		if err != nil {
			return err
		}
		if attCount >= MaxAttachmentsPerCase {
			return fmt.Errorf("%w: maximum attachments per case reached", ErrValidation)
		}

		baseWall := clampMonotonicTime(time.Now().UTC(), foundCase.UpdatedAt)
		now, floorErr := s.clampWriteFloorMicro(floorKindCaseAtt, foundCase.ID, baseWall, func() (string, error) {
			var latestAttCreatedAt string
			if err := s.stmts.latestCaseAttachmentCreatedAtTx.QueryRowContext(
				ctx,
				foundCase.ID,
			).Scan(&latestAttCreatedAt); err != nil {
				return "", err
			}
			return latestAttCreatedAt, nil
		})
		if floorErr != nil {
			return floorErr
		}
		nowStr := FormatTime(now)

		caseHasSensitiveMedia := foundCase.Category == CategorySensitiveMedia || foundCase.HasSensitiveMedia
		caseFieldsMatchPre := preCaseLatentComputed &&
			preCase.ID == foundCase.ID &&
			preCase.Description == foundCase.Description &&
			preCase.IncidentLocation == foundCase.IncidentLocation &&
			preCase.OccurredAt == foundCase.OccurredAt
		if !caseHasSensitiveMedia && !preSensitive && !in.SensitiveUnder18 && !noteDirectSensitiveOrRed {
			if caseFieldsMatchPre {
				if preCaseLatent&safety.FlagIntimateMedia != 0 {
					caseHasSensitiveMedia = true
				}
			} else {
				foundCaseLatent := safety.AnalyzeCaseContextDetailed(
					foundCase.Description,
					foundCase.IncidentLocation,
					foundCase.OccurredAt,
				).LatentFlags
				if foundCaseLatent&safety.FlagIntimateMedia != 0 {
					caseHasSensitiveMedia = true
				}
			}
		}

		noteSensitiveOrRed := noteDirectSensitiveOrRed
		if !preSensitive && !caseHasSensitiveMedia && !in.SensitiveUnder18 && !noteSensitiveOrRed && noteAssess.LatentFlags != 0 {
			canReusePre := preCrossTurnReady && caseFieldsMatchPre
			if canReusePre {
				if preCrossTurnCaseCrisis {
					noteSensitiveOrRed = true
				} else {
					curCount, curMaxRowID, snapErr := s.loadStudentMessageSnapshotConn(ctx, foundCase.ID)
					if snapErr != nil {
						return snapErr
					}
					if curCount == seenMsgCount && curMaxRowID == seenMaxRowID {
						noteSensitiveOrRed = (prePriorLatent&safety.FlagIntimateMedia != 0) ||
							safety.HasCrossTurnCrisis(prePriorLatent, noteAssess.LatentFlags)
					} else {
						priorLatent := preCaseLatent
						priorMsgs, msgsErr := s.loadRecentStudentMessageBodiesConn(ctx, foundCase.ID, caseMsgCrisisLookback)
						if msgsErr != nil {
							return msgsErr
						}
						for _, priorBody := range priorMsgs {
							priorLatent |= safety.AnalyzeCaseMessageText(priorBody).LatentFlags
							if (priorLatent&safety.FlagIntimateMedia != 0) ||
								safety.HasCrossTurnCrisis(priorLatent, noteAssess.LatentFlags) {
								noteSensitiveOrRed = true
								break
							}
						}
					}
				}
			} else {
				priorLatent := safety.AnalyzeCaseContextDetailed(
					foundCase.Description,
					foundCase.IncidentLocation,
					foundCase.OccurredAt,
				).LatentFlags
				if (priorLatent&safety.FlagIntimateMedia != 0) ||
					safety.HasCrossTurnCrisis(priorLatent, noteAssess.LatentFlags) {
					noteSensitiveOrRed = true
				} else {
					priorMsgs, msgsErr := s.loadRecentStudentMessageBodiesConn(ctx, foundCase.ID, caseMsgCrisisLookback)
					if msgsErr != nil {
						return msgsErr
					}
					for _, priorBody := range priorMsgs {
						priorLatent |= safety.AnalyzeCaseMessageText(priorBody).LatentFlags
						if (priorLatent&safety.FlagIntimateMedia != 0) ||
							safety.HasCrossTurnCrisis(priorLatent, noteAssess.LatentFlags) {
							noteSensitiveOrRed = true
							break
						}
					}
				}
			}
		}

		sensitiveBlocked := preSensitive || caseHasSensitiveMedia || in.SensitiveUnder18 || noteSensitiveOrRed
		var nullablePath sql.NullString
		filePath := ""
		storedMetadataNote := metadataNote
		effectiveMIME := mimeType

		if sensitiveBlocked {
			if preStagedPath != "" {
				_ = os.Remove(preStagedPath)
				preStagedPath = ""
			}
			if preStageName != "" {
				s.unregisterActiveStageFile(preStageName)
				preStageName = ""
			}
			if in.Streamed != nil {
				in.Streamed.Cleanup()
			}
			if storedMetadataNote == "" {
				storedMetadataNote = defaultSensitiveNote
			}

			escalatedToRed = foundCase.Lane != LaneRed
			if escalatedToRed {
				foundCase.Lane = LaneRed
				foundCase.SLADueAt = FormatTime(now.Add(redSLAMinutes * time.Minute))
			}
			foundCase.HasSensitiveMedia = true
			foundCase.UpdatedAt = nowStr

			if s.stmts.rawEscalateCaseLaneTx != nil {
				rawEsc := s.stmts.rawEscalateCaseLaneTx
				rawEsc.args[0].Value = foundCase.Lane
				rawEsc.args[1].Value = foundCase.SLADueAt
				rawEsc.args[2].Value = foundCase.UpdatedAt
				rawEsc.args[3].Value = int64(1)
				rawEsc.args[4].Value = foundCase.ID
				if execErr := rawEsc.execArgs(ctx, 5); execErr != nil {
					return execErr
				}
			} else if _, execErr := s.stmts.escalateCaseLaneTx.ExecContext(
				ctx,
				foundCase.Lane,
				foundCase.SLADueAt,
				foundCase.UpdatedAt,
				1,
				foundCase.ID,
			); execErr != nil {
				return execErr
			}

			var auditBuf [256]byte
			auditDetail := append(auditBuf[:0], `{"attachment_id":`...)
			auditDetail = appendJSONString(auditDetail, attachmentID)
			auditDetail = append(auditDetail, `,"escalated_to_red":`...)
			auditDetail = strconv.AppendBool(auditDetail, escalatedToRed)
			auditDetail = append(auditDetail, `,"sha256_hash":`...)
			auditDetail = appendJSONString(auditDetail, sha256Hash)
			auditDetail = append(auditDetail, '}')
			if err := s.insertAuditLogConnRawAt(
				ctx,
				student.ID,
				RoleStudent,
				"attachment_sensitive_blocked",
				"case",
				foundCase.ID,
				string(auditDetail),
				nowStr,
			); err != nil {
				return err
			}
		} else {
			if !mimeValidated && (hasStreamed || len(in.Content) > 0) {
				sniffBytes := in.Content
				if hasStreamed {
					sniffBytes = in.Streamed.SniffHead
				}
				detectedMIME, detectErr := validateAttachmentContentMIME(sniffBytes)
				if detectErr != nil {
					return detectErr
				}
				if !isCompatibleAttachmentMIME(effectiveMIME, detectedMIME) {
					return fmt.Errorf("%w: attachment mime_type does not match content", ErrValidation)
				}
				effectiveMIME = detectedMIME
			}

			if realDataDir != "" && (preStageName != "" || hasPayloadToStore) {
				var stageErr error
				if preStageName != "" {
					stagedFilePath, stagedRelPath, stageErr = s.promoteStagedEvidenceFile(realDataDir, foundCase.ID, attachmentID, preStageName)
					if stageErr == nil {
						preStagedPath = ""
					}
				} else {
					stagedFilePath, stagedRelPath, stageErr = s.stageAndPromoteEvidenceFile(realDataDir, foundCase.ID, attachmentID, in.Streamed, inlinePayload)
				}
				if stageErr != nil {
					return stageErr
				}
				stagedCaseID = foundCase.ID
			}

			if stagedRelPath != "" {
				filePath = stagedRelPath
				nullablePath = sql.NullString{String: filePath, Valid: true}
			}

			foundCase.UpdatedAt = nowStr
			if s.stmts.rawTouchCaseUpdatedAt != nil {
				rawTouch := s.stmts.rawTouchCaseUpdatedAt
				rawTouch.args[0].Value = foundCase.UpdatedAt
				rawTouch.args[1].Value = foundCase.ID
				if err := rawTouch.execArgs(ctx, 2); err != nil {
					return err
				}
			} else if _, err := s.stmts.touchCaseUpdatedAt.ExecContext(
				ctx,
				foundCase.UpdatedAt,
				foundCase.ID,
			); err != nil {
				return err
			}

			var auditBuf [256]byte
			auditDetail := append(auditBuf[:0], `{"attachment_id":`...)
			auditDetail = appendJSONString(auditDetail, attachmentID)
			auditDetail = append(auditDetail, `,"has_file":`...)
			auditDetail = strconv.AppendBool(auditDetail, filePath != "")
			auditDetail = append(auditDetail, `,"sha256_hash":`...)
			auditDetail = appendJSONString(auditDetail, sha256Hash)
			auditDetail = append(auditDetail, '}')
			if err := s.insertAuditLogConnRawAt(
				ctx,
				student.ID,
				RoleStudent,
				"attachment_added",
				"case",
				foundCase.ID,
				string(auditDetail),
				nowStr,
			); err != nil {
				return err
			}
		}

		if _, execErr := s.stmts.insertCaseAttachmentTx.ExecContext(
			ctx,
			attachmentID,
			foundCase.ID,
			sha256Hash,
			nullablePath,
			effectiveMIME,
			storedMetadataNote,
			boolToInt(sensitiveBlocked),
			nowStr,
		); execErr != nil {
			return execErr
		}

		createdAtt = CaseAttachment{
			ID:               attachmentID,
			CaseID:           foundCase.ID,
			SHA256Hash:       sha256Hash,
			FilePath:         filePath,
			MIMEType:         effectiveMIME,
			MetadataNote:     storedMetadataNote,
			SensitiveUnder18: sensitiveBlocked,
			CreatedAt:        nowStr,
		}
		updatedCase = foundCase
		s.recordTxCaseOverlay(foundCase)
		return nil
	})
	if stagedFilePath != "" && err != nil {
		s.removeStagedEvidenceFile(s.resolvedDataDir(), stagedCaseID, attachmentID)
	}
	if err != nil {
		return CaseAttachment{}, Case{}, false, err
	}
	return createdAtt, updatedCase, escalatedToRed, nil
}

func (s *Store) CounselorSchoolIDs(ctx context.Context, counselorID string) ([]string, error) {
	return s.counselorSchoolIDs(ctx, counselorID, false)
}

func (s *Store) CounselorSchoolIDsView(ctx context.Context, counselorID string) ([]string, error) {
	return s.counselorSchoolIDs(ctx, counselorID, true)
}

func (s *Store) counselorSchoolIDs(ctx context.Context, counselorID string, readOnlyView bool) ([]string, error) {
	counselorID = strings.TrimSpace(counselorID)
	if counselorID == "" {
		return nil, ErrValidation
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCounselorAssign)
	var snapAssignEpoch uint64
	var snapAssignScoped uint64
	var snapAssignVer uint64
	if cacheAllowed {
		snapAssignEpoch = s.globalAssignEpoch.Load()
		snapAssignScoped = s.readCache.counselorAssign.get(counselorID)
		snapAssignVer = snapAssignEpoch + snapAssignScoped
		var cached []string
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getCounselorSchoolsView(counselorID, extGen, snapAssignVer)
		} else {
			cached, ok = s.readCache.getCounselorSchools(counselorID, extGen, snapAssignVer)
		}
		if ok {
			return cached, nil
		}
	}

	rows, err := s.stmts.counselorSchools.QueryContext(
		ctx,
		counselorID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	schools := make([]string, 0, 4)
	var schoolID string
	dest := [1]any{&schoolID}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		schools = append(schools, schoolID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheAllowed && s.canCommitScopedWrite(cacheDomainCounselorAssign, extGen, snapAssignEpoch, &s.globalAssignEpoch, counselorID, &s.readCache.counselorAssign, snapAssignScoped) {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCounselorAssign, extGen, snapAssignEpoch, &s.globalAssignEpoch, counselorID, &s.readCache.counselorAssign, snapAssignScoped)
		}
		if readOnlyView {
			schools = trimOwnedSlice(schools)
			s.readCache.putCounselorSchoolsOwned(counselorID, cachedCounselorSchoolsEntry{
				extGen:      extGen,
				assignEpoch: snapAssignEpoch,
				assignVer:   snapAssignVer,
				schoolIDs:   schools,
			}, canCommitLocked)
		} else {
			s.readCache.putCounselorSchools(counselorID, cachedCounselorSchoolsEntry{
				extGen:      extGen,
				assignEpoch: snapAssignEpoch,
				assignVer:   snapAssignVer,
				schoolIDs:   schools,
			}, canCommitLocked)
		}
	}
	return schools, nil
}

func (s *Store) ListCounselorSchools(ctx context.Context, counselorID string) ([]School, error) {
	return s.listCounselorSchools(ctx, counselorID, false)
}

func (s *Store) ListCounselorSchoolsView(ctx context.Context, counselorID string) ([]School, error) {
	return s.listCounselorSchools(ctx, counselorID, true)
}

func (s *Store) listCounselorSchools(ctx context.Context, counselorID string, readOnlyView bool) ([]School, error) {
	counselorID = strings.TrimSpace(counselorID)
	if counselorID == "" {
		return nil, ErrValidation
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainSchool | cacheDomainCounselorAssign)
	var snapSchoolGen uint64
	var snapAssignEpoch uint64
	var snapAssignScoped uint64
	var snapAssignVer uint64
	if cacheAllowed {
		snapSchoolGen = s.schoolGen.Load()
		snapAssignEpoch = s.globalAssignEpoch.Load()
		snapAssignScoped = s.readCache.counselorAssign.get(counselorID)
		snapAssignVer = snapAssignEpoch + snapAssignScoped
		var cached []School
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getCounselorSchoolRowsView(counselorID, extGen, snapSchoolGen, snapAssignVer)
		} else {
			cached, ok = s.readCache.getCounselorSchoolRows(counselorID, extGen, snapSchoolGen, snapAssignVer)
		}
		if ok {
			return cached, nil
		}
	}

	rows, err := s.stmts.counselorSchoolRows.QueryContext(
		ctx,
		counselorID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	schools := make([]School, 0, 4)
	var school School
	dest := [6]any{
		&school.ID,
		&school.Name,
		&school.Level,
		&school.SLAOrangeMins,
		&school.SLAYellowMins,
		&school.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		school = School{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		schools = append(schools, school)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheAllowed && s.canCommitSchoolAssignedWrite(extGen, snapSchoolGen, snapAssignEpoch, counselorID, snapAssignScoped) {
		canCommitLocked := func() bool {
			return s.canCommitSchoolAssignedWriteLocked(extGen, snapSchoolGen, snapAssignEpoch, counselorID, snapAssignScoped)
		}
		if readOnlyView {
			schools = trimOwnedSlice(schools)
			s.readCache.putCounselorSchoolRowsOwned(counselorID, extGen, snapSchoolGen, snapAssignEpoch, snapAssignVer, schools, canCommitLocked)
		} else {
			s.readCache.putCounselorSchoolRows(counselorID, extGen, snapSchoolGen, snapAssignEpoch, snapAssignVer, schools, canCommitLocked)
		}
	}
	return schools, nil
}

func (s *Store) ListCounselorCases(ctx context.Context, counselor User, filter CounselorCaseFilter) ([]Case, error) {
	return s.listCounselorCases(ctx, counselor, filter, false)
}

func (s *Store) ListCounselorCasesView(ctx context.Context, counselor User, filter CounselorCaseFilter) ([]Case, error) {
	return s.listCounselorCases(ctx, counselor, filter, true)
}

func (s *Store) listCounselorCases(ctx context.Context, counselor User, filter CounselorCaseFilter, readOnlyView bool) ([]Case, error) {
	if counselor.Role != RoleCounselor {
		return nil, ErrForbidden
	}
	counselorID := strings.TrimSpace(counselor.ID)

	schoolFilter := strings.TrimSpace(filter.SchoolID)
	laneFilter := strings.TrimSpace(filter.Lane)
	statusFilter := strings.TrimSpace(filter.Status)
	if laneFilter != "" && !validCaseLanes[laneFilter] {
		return nil, ErrValidation
	}
	if statusFilter != "" && !isValidCaseStatus(statusFilter) {
		return nil, ErrValidation
	}
	afterID := strings.TrimSpace(filter.AfterID)
	if afterID != "" && (filter.Offset != 0 || len(afterID) > maxCaseCursorIDLen) {
		return nil, ErrValidation
	}

	limit := ClampCaseListLimit(filter.Limit)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	} else if offset > maxCaseListOffset {
		offset = maxCaseListOffset
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainAuth | cacheDomainCounselorAssign | cacheDomainCase)
	var snapAuthGen uint64
	var snapAssignVer uint64
	var snapCaseEpoch uint64
	cacheKey := counselorCasesCacheKey{
		counselorID:  counselorID,
		schoolFilter: schoolFilter,
		laneFilter:   laneFilter,
		statusFilter: statusFilter,
		afterID:      afterID,
		limit:        limit,
		offset:       offset,
	}
	if cacheAllowed {
		snapAuthGen = s.authGen.Load()
		snapAssignVer = s.counselorAssignScopedVer(counselorID)
		snapCaseEpoch = s.globalCaseEpoch.Load()
		var cached []Case
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getCounselorCasesView(cacheKey, extGen, snapAuthGen, snapAssignVer, snapCaseEpoch)
		} else {
			cached, ok = s.readCache.getCounselorCases(cacheKey, extGen, snapAuthGen, snapAssignVer, snapCaseEpoch)
		}
		if ok {
			return cached, nil
		}
	}

	var targetSchools []string
	var schoolVers []schoolVersionSnapshot
	if schoolFilter != "" {
		if cacheAllowed {
			schoolVers = []schoolVersionSnapshot{{
				schoolID: schoolFilter,
				ver:      s.readCache.schoolCaseVer.get(schoolFilter),
			}}
		}
		assigned, err := s.isCounselorAssignedRead(ctx, counselorID, schoolFilter)
		if err != nil {
			return nil, err
		}
		if !assigned {
			return nil, ErrForbidden
		}
		targetSchools = []string{schoolFilter}
	} else {
		assignedSchools, err := s.CounselorSchoolIDsView(ctx, counselorID)
		if err != nil {
			return nil, err
		}
		if len(assignedSchools) == 0 {
			empty := []Case{}
			if cacheAllowed && s.canCommitCounselorCasesCache(extGen, snapAuthGen, snapAssignVer, snapCaseEpoch, counselorID, nil) {
				canCommitLocked := func() bool {
					return s.canCommitCounselorCasesCacheLocked(extGen, snapAuthGen, snapAssignVer, snapCaseEpoch, counselorID, nil)
				}
				if readOnlyView {
					s.readCache.putCounselorCasesOwned(cacheKey, cachedCounselorCasesEntry{
						extGen:    extGen,
						authGen:   snapAuthGen,
						assignVer: snapAssignVer,
						caseEpoch: snapCaseEpoch,
						cases:     empty,
					}, canCommitLocked)
				} else {
					s.readCache.putCounselorCases(cacheKey, cachedCounselorCasesEntry{
						extGen:    extGen,
						authGen:   snapAuthGen,
						assignVer: snapAssignVer,
						caseEpoch: snapCaseEpoch,
						cases:     empty,
					}, canCommitLocked)
				}
			}
			return empty, nil
		}
		targetSchools = assignedSchools
		if cacheAllowed {
			schoolVers = make([]schoolVersionSnapshot, len(targetSchools))
			for i, sid := range targetSchools {
				schoolVers[i] = schoolVersionSnapshot{
					schoolID: sid,
					ver:      s.readCache.schoolCaseVer.get(sid),
				}
			}
		}
	}

	var result []Case
	var err error
	if len(targetSchools) == 1 {
		schoolID := targetSchools[0]
		if afterID == "" {
			if offset == 0 {
				var rows *sql.Rows
				switch {
				case laneFilter == "" && statusFilter == "":
					rows, err = s.stmts.counselorCasesSingle.QueryContext(ctx, schoolID, limit)
				case laneFilter == "" && statusFilter != "":
					rows, err = s.stmts.counselorCasesSingleStatus.QueryContext(ctx, schoolID, statusFilter, limit)
				case laneFilter != "" && statusFilter == "":
					rows, err = s.stmts.counselorCasesSingleLane.QueryContext(ctx, schoolID, lanePriorityRank(laneFilter), limit)
				default:
					rows, err = s.stmts.counselorCasesSingleLaneStatus.QueryContext(ctx, schoolID, statusFilter, lanePriorityRank(laneFilter), limit)
				}
				if err != nil {
					return nil, err
				}
				defer rows.Close()
				result, err = scanCounselorCasesWithCap(rows, min(limit, 64))
				if err != nil {
					return nil, err
				}
			} else {
				result, err = s.listCounselorCasesSingleSchoolOffset(ctx, schoolID, laneFilter, statusFilter, limit, offset)
				if err != nil {
					return nil, err
				}
			}
		} else {
			anchor, anchorErr := loadCaseKeysetAnchor(ctx, s.stmts.counselorCaseKeysetAnchor, afterID)
			if anchorErr != nil {
				return nil, anchorErr
			}
			if anchor.schoolID != schoolID {
				return nil, ErrValidation
			}
			seekMode, effAnchor := resolveCaseKeysetSeekMode(laneFilter, statusFilter, anchor)
			switch seekMode {
			case caseKeysetSeekEmpty:
				result = []Case{}
			case caseKeysetSeekFromStart:
				var rows *sql.Rows
				switch {
				case laneFilter == "" && statusFilter == "":
					rows, err = s.stmts.counselorCasesSingle.QueryContext(ctx, schoolID, limit)
				case laneFilter == "" && statusFilter != "":
					rows, err = s.stmts.counselorCasesSingleStatus.QueryContext(ctx, schoolID, statusFilter, limit)
				case laneFilter != "" && statusFilter == "":
					rows, err = s.stmts.counselorCasesSingleLane.QueryContext(ctx, schoolID, lanePriorityRank(laneFilter), limit)
				default:
					rows, err = s.stmts.counselorCasesSingleLaneStatus.QueryContext(ctx, schoolID, statusFilter, lanePriorityRank(laneFilter), limit)
				}
				if err != nil {
					return nil, err
				}
				defer rows.Close()
				result, err = scanCounselorCasesWithCap(rows, min(limit, 64))
				if err != nil {
					return nil, err
				}
			default:
				laneRank := 0
				if laneFilter != "" {
					laneRank = lanePriorityRank(laneFilter)
				}
				var argsBuf [10]any
				args := appendCaseKeyQueryArgs(argsBuf[:0], schoolID, laneFilter, statusFilter, laneRank, true, effAnchor, limit)
				rows, qErr := s.counselorCaseHydratedKeysetStmt(laneFilter, statusFilter).QueryContext(ctx, args...)
				if qErr != nil {
					return nil, qErr
				}
				defer rows.Close()
				result, err = scanCounselorCasesWithCap(rows, min(limit, 64))
				if err != nil {
					return nil, err
				}
			}
		}
	} else if len(targetSchools) <= 32 && (afterID != "" || offset <= 1000-limit) {
		result, err = s.listCounselorCasesMultiSchoolMerge(ctx, targetSchools, laneFilter, statusFilter, afterID, limit, offset)
		if err != nil {
			return nil, err
		}
	} else {
		result, err = s.listCounselorCasesMultiSchoolStreaming(ctx, targetSchools, laneFilter, statusFilter, afterID, limit, offset)
		if err != nil {
			return nil, err
		}
	}

	if cacheAllowed && s.canCommitCounselorCasesCache(extGen, snapAuthGen, snapAssignVer, snapCaseEpoch, counselorID, schoolVers) {
		canCommitLocked := func() bool {
			return s.canCommitCounselorCasesCacheLocked(extGen, snapAuthGen, snapAssignVer, snapCaseEpoch, counselorID, schoolVers)
		}
		if readOnlyView {
			result = trimOwnedSlice(result)
			s.readCache.putCounselorCasesOwned(cacheKey, cachedCounselorCasesEntry{
				extGen:     extGen,
				authGen:    snapAuthGen,
				assignVer:  snapAssignVer,
				caseEpoch:  snapCaseEpoch,
				schoolVers: schoolVers,
				cases:      result,
			}, canCommitLocked)
		} else {
			s.readCache.putCounselorCases(cacheKey, cachedCounselorCasesEntry{
				extGen:     extGen,
				authGen:    snapAuthGen,
				assignVer:  snapAssignVer,
				caseEpoch:  snapCaseEpoch,
				schoolVers: schoolVers,
				cases:      result,
			}, canCommitLocked)
		}
	}
	return result, nil
}

type caseTriageKey struct {
	rowid      int64
	closedRank int
	laneRank   int
	slaDueAt   string
	createdAt  string
}

func caseTriageKeyPrecedes(left, right caseTriageKey) bool {
	if left.closedRank != right.closedRank {
		return left.closedRank < right.closedRank
	}
	if left.laneRank != right.laneRank {
		return left.laneRank < right.laneRank
	}
	leftNoSLA := left.slaDueAt == ""
	rightNoSLA := right.slaDueAt == ""
	if leftNoSLA != rightNoSLA {
		return !leftNoSLA
	}
	if left.slaDueAt != right.slaDueAt {
		return left.slaDueAt < right.slaDueAt
	}
	if left.createdAt != right.createdAt {
		return left.createdAt < right.createdAt
	}
	return left.rowid < right.rowid
}

func siftUpCaseTriageMaxHeap(heap []caseTriageKey, idx int) {
	for idx > 0 {
		parent := (idx - 1) / 2
		if !caseTriageKeyPrecedes(heap[parent], heap[idx]) {
			return
		}
		heap[parent], heap[idx] = heap[idx], heap[parent]
		idx = parent
	}
}

func siftDownCaseTriageMaxHeap(heap []caseTriageKey, idx int) {
	n := len(heap)
	for {
		left := idx*2 + 1
		if left >= n {
			return
		}
		worst := left
		right := left + 1
		if right < n && caseTriageKeyPrecedes(heap[left], heap[right]) {
			worst = right
		}
		if !caseTriageKeyPrecedes(heap[idx], heap[worst]) {
			return
		}
		heap[idx], heap[worst] = heap[worst], heap[idx]
		idx = worst
	}
}

func extractTopCaseRowIDs(topHeap []caseTriageKey, offset, limit int) []int64 {
	if len(topHeap) <= offset {
		return nil
	}
	for end := len(topHeap) - 1; end > 0; end-- {
		topHeap[0], topHeap[end] = topHeap[end], topHeap[0]
		siftDownCaseTriageMaxHeap(topHeap[:end], 0)
	}
	pageKeys := topHeap[offset:]
	if len(pageKeys) > limit {
		pageKeys = pageKeys[:limit]
	}
	out := make([]int64, len(pageKeys))
	for idx, key := range pageKeys {
		out[idx] = key.rowid
	}
	return out
}

func encodeInt64JSONArray(values []int64) string {
	var stackBuf [512]byte
	buf := stackBuf[:0]
	needed := len(values)*8 + 2
	if needed > len(stackBuf) {
		buf = make([]byte, 0, needed)
	}
	buf = append(buf, '[')
	for idx, value := range values {
		if idx > 0 {
			buf = append(buf, ',')
		}
		buf = strconv.AppendInt(buf, value, 10)
	}
	buf = append(buf, ']')
	return string(buf)
}

func (s *Store) listCounselorCasesMultiSchoolMerge(
	ctx context.Context,
	schoolIDs []string,
	laneFilter, statusFilter, afterID string,
	limit, offset int,
) ([]Case, error) {
	limit = ClampCaseListLimit(limit)
	if offset < 0 {
		offset = 0
	} else if offset > maxCaseListOffset {
		offset = maxCaseListOffset
	}

	var result []Case
	err := s.withReadSnapshot(ctx, func(snap *readSnapshot) error {
		if snap.pinned != nil {
			if err := snap.pinned.ensureMultiSchoolStmts(ctx); err != nil {
				return err
			}
		}

		keyset := afterID != ""
		var anchor caseKeysetAnchor
		if keyset {
			offset = 0
			var anchorErr error
			if snap.pinned != nil {
				anchor, anchorErr = loadCaseKeysetAnchor(ctx, snap.pinned.caseKeysetAnchor, afterID)
			} else {
				anchorStmt := snap.tx.StmtContext(ctx, s.stmts.counselorCaseKeysetAnchor)
				anchor, anchorErr = loadCaseKeysetAnchor(ctx, anchorStmt, afterID)
				_ = anchorStmt.Close()
			}
			if anchorErr != nil {
				return anchorErr
			}
			if !slices.Contains(schoolIDs, anchor.schoolID) {
				return ErrValidation
			}
			seekMode, effAnchor := resolveCaseKeysetSeekMode(laneFilter, statusFilter, anchor)
			switch seekMode {
			case caseKeysetSeekEmpty:
				result = []Case{}
				return nil
			case caseKeysetSeekFromStart:
				keyset = false
				anchor = caseKeysetAnchor{}
			default:
				anchor = effAnchor
			}
		}

		laneRank := 0
		if laneFilter != "" {
			laneRank = lanePriorityRank(laneFilter)
		}
		stmtIdx := caseFilterStmtIndex(laneFilter, statusFilter)
		var keyStmt *sql.Stmt
		if snap.pinned != nil {
			if keyset {
				keyStmt = snap.pinned.caseKeysKeyset[stmtIdx]
			} else {
				keyStmt = snap.pinned.caseKeysSingle[stmtIdx]
			}
		} else {
			var baseStmt *sql.Stmt
			if keyset {
				baseStmt = s.counselorCaseKeysetStmt(laneFilter, statusFilter)
			} else {
				baseStmt = s.counselorCaseKeysSingleStmt(laneFilter, statusFilter)
			}
			keyStmt = snap.tx.StmtContext(ctx, baseStmt)
			defer keyStmt.Close()
		}

		perSchoolLimit := limit + offset
		var argsBuf [10]any
		topHeap := make([]caseTriageKey, 0, min(perSchoolLimit, 64))
		var k caseTriageKey
		dest := [5]any{&k.rowid, &k.closedRank, &k.laneRank, &k.slaDueAt, &k.createdAt}
		destSlice := dest[:]
		for _, schoolID := range schoolIDs {
			queryArgs := appendCaseKeyQueryArgs(argsBuf[:0], schoolID, laneFilter, statusFilter, laneRank, keyset, anchor, perSchoolLimit)
			rows, queryErr := keyStmt.QueryContext(ctx, queryArgs...)
			if queryErr != nil {
				return queryErr
			}
			for rows.Next() {
				k = caseTriageKey{}
				if scanErr := rows.Scan(destSlice...); scanErr != nil {
					_ = rows.Close()
					return scanErr
				}
				if len(topHeap) < perSchoolLimit {
					topHeap = append(topHeap, k)
					siftUpCaseTriageMaxHeap(topHeap, len(topHeap)-1)
				} else if caseTriageKeyPrecedes(k, topHeap[0]) {
					topHeap[0] = k
					siftDownCaseTriageMaxHeap(topHeap, 0)
				} else {
					break
				}
			}
			rowsErr := rows.Err()
			_ = rows.Close()
			if rowsErr != nil {
				return rowsErr
			}
		}

		if len(topHeap) <= offset {
			result = []Case{}
			return nil
		}

		selectedRowIDs := extractTopCaseRowIDs(topHeap, offset, limit)
		if len(selectedRowIDs) == 0 {
			result = []Case{}
			return nil
		}

		var hydrateErr error
		result, hydrateErr = s.hydrateCounselorCasesByRowIDsSnapshot(ctx, snap, selectedRowIDs)
		return hydrateErr
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) counselorCasesSingleOffsetStmt(laneFilter, statusFilter string) *sql.Stmt {
	switch {
	case laneFilter == "" && statusFilter == "":
		return s.stmts.counselorCasesSingleOffset
	case laneFilter == "" && statusFilter != "":
		return s.stmts.counselorCasesSingleStatusOffset
	case laneFilter != "" && statusFilter == "":
		return s.stmts.counselorCasesSingleLaneOffset
	default:
		return s.stmts.counselorCasesSingleLaneStatusOffset
	}
}

func (s *Store) listCounselorCasesSingleSchoolOffset(
	ctx context.Context,
	schoolID, laneFilter, statusFilter string,
	limit, offset int,
) ([]Case, error) {
	laneRank := 0
	if laneFilter != "" {
		laneRank = lanePriorityRank(laneFilter)
	}
	var argsBuf [6]any
	args := appendCaseKeyQueryArgs(argsBuf[:0], schoolID, laneFilter, statusFilter, laneRank, false, caseKeysetAnchor{}, limit)
	args = append(args, offset)

	rows, err := s.counselorCasesSingleOffsetStmt(laneFilter, statusFilter).QueryContext(ctx, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanCounselorCasesWithCap(rows, min(limit, 64))
}

func (s *Store) counselorCaseKeysSingleStmt(laneFilter, statusFilter string) *sql.Stmt {
	switch {
	case laneFilter == "" && statusFilter == "":
		return s.stmts.counselorCaseKeysSingle
	case laneFilter == "" && statusFilter != "":
		return s.stmts.counselorCaseKeysSingleStatus
	case laneFilter != "" && statusFilter == "":
		return s.stmts.counselorCaseKeysSingleLane
	default:
		return s.stmts.counselorCaseKeysSingleLaneStatus
	}
}

type schoolKeyStream struct {
	schoolID   string
	keys       []caseTriageKey
	pos        int
	refillSize int
	exhausted  bool
}

type schoolStreamHeapItem struct {
	streamIdx int
	key       caseTriageKey
}

func siftUpSchoolStreamMinHeap(heap []schoolStreamHeapItem, idx int) {
	for idx > 0 {
		parent := (idx - 1) / 2
		if !caseTriageKeyPrecedes(heap[idx].key, heap[parent].key) {
			return
		}
		heap[parent], heap[idx] = heap[idx], heap[parent]
		idx = parent
	}
}

func siftDownSchoolStreamMinHeap(heap []schoolStreamHeapItem, idx int) {
	n := len(heap)
	for {
		left := idx*2 + 1
		if left >= n {
			return
		}
		best := left
		right := left + 1
		if right < n && caseTriageKeyPrecedes(heap[right].key, heap[left].key) {
			best = right
		}
		if !caseTriageKeyPrecedes(heap[best].key, heap[idx].key) {
			return
		}
		heap[idx], heap[best] = heap[best], heap[idx]
		idx = best
	}
}

func (s *Store) listCounselorCasesMultiSchoolStreaming(
	ctx context.Context,
	schoolIDs []string,
	laneFilter, statusFilter, afterID string,
	limit, offset int,
) ([]Case, error) {
	limit = ClampCaseListLimit(limit)
	if offset < 0 {
		offset = 0
	} else if offset > maxCaseListOffset {
		offset = maxCaseListOffset
	}

	var result []Case
	err := s.withReadSnapshot(ctx, func(snap *readSnapshot) error {
		if snap.pinned != nil {
			if err := snap.pinned.ensureMultiSchoolStmts(ctx); err != nil {
				return err
			}
		}

		keyset := afterID != ""
		var anchor caseKeysetAnchor
		if keyset {
			offset = 0
			var anchorErr error
			if snap.pinned != nil {
				anchor, anchorErr = loadCaseKeysetAnchor(ctx, snap.pinned.caseKeysetAnchor, afterID)
			} else {
				anchorStmt := snap.tx.StmtContext(ctx, s.stmts.counselorCaseKeysetAnchor)
				anchor, anchorErr = loadCaseKeysetAnchor(ctx, anchorStmt, afterID)
				_ = anchorStmt.Close()
			}
			if anchorErr != nil {
				return anchorErr
			}
			if !slices.Contains(schoolIDs, anchor.schoolID) {
				return ErrValidation
			}
			seekMode, effAnchor := resolveCaseKeysetSeekMode(laneFilter, statusFilter, anchor)
			switch seekMode {
			case caseKeysetSeekEmpty:
				result = []Case{}
				return nil
			case caseKeysetSeekFromStart:
				keyset = false
				anchor = caseKeysetAnchor{}
			default:
				anchor = effAnchor
			}
		}

		laneRank := 0
		if laneFilter != "" {
			laneRank = lanePriorityRank(laneFilter)
		}
		stmtIdx := caseFilterStmtIndex(laneFilter, statusFilter)

		var initialStmt *sql.Stmt
		var refillStmt *sql.Stmt
		if snap.pinned != nil {
			if keyset {
				initialStmt = snap.pinned.caseKeysKeyset[stmtIdx]
				refillStmt = initialStmt
			} else {
				initialStmt = snap.pinned.caseKeysSingle[stmtIdx]
				refillStmt = snap.pinned.caseKeysKeyset[stmtIdx]
			}
		} else {
			var initialBaseStmt *sql.Stmt
			if keyset {
				initialBaseStmt = s.counselorCaseKeysetStmt(laneFilter, statusFilter)
			} else {
				initialBaseStmt = s.counselorCaseKeysSingleStmt(laneFilter, statusFilter)
			}
			initialStmt = snap.tx.StmtContext(ctx, initialBaseStmt)
			defer initialStmt.Close()
			defer func() {
				if refillStmt != nil && refillStmt != initialStmt {
					_ = refillStmt.Close()
				}
			}()
		}

		totalNeeded := offset + limit
		chunkSize := min(totalNeeded, 32)
		if offset > 0 {
			chunkSize = min(totalNeeded, 64)
		}
		if chunkSize < 1 {
			chunkSize = 1
		}

		var argsBuf [10]any
		var scanKey caseTriageKey
		dest := [5]any{&scanKey.rowid, &scanKey.closedRank, &scanKey.laneRank, &scanKey.slaDueAt, &scanKey.createdAt}
		destSlice := dest[:]
		fetchChunk := func(stmt *sql.Stmt, schoolID string, useKeyset bool, curAnchor caseKeysetAnchor, chunkLimit int) ([]caseTriageKey, error) {
			queryArgs := appendCaseKeyQueryArgs(argsBuf[:0], schoolID, laneFilter, statusFilter, laneRank, useKeyset, curAnchor, chunkLimit)
			rows, qErr := stmt.QueryContext(ctx, queryArgs...)
			if qErr != nil {
				return nil, qErr
			}
			keys := make([]caseTriageKey, 0, min(chunkLimit, 64))
			for rows.Next() {
				scanKey = caseTriageKey{}
				if scanErr := rows.Scan(destSlice...); scanErr != nil {
					_ = rows.Close()
					return nil, scanErr
				}
				keys = append(keys, scanKey)
			}
			rowsErr := rows.Err()
			_ = rows.Close()
			if rowsErr != nil {
				return nil, rowsErr
			}
			return keys, nil
		}

		streams := make([]schoolKeyStream, len(schoolIDs))
		minHeap := make([]schoolStreamHeapItem, 0, len(schoolIDs))
		for idx, schoolID := range schoolIDs {
			chunk, chunkErr := fetchChunk(initialStmt, schoolID, keyset, anchor, chunkSize)
			if chunkErr != nil {
				return chunkErr
			}
			if len(chunk) == 0 {
				streams[idx] = schoolKeyStream{schoolID: schoolID, exhausted: true}
				continue
			}
			streams[idx] = schoolKeyStream{
				schoolID:   schoolID,
				keys:       chunk,
				pos:        0,
				refillSize: 64,
				exhausted:  len(chunk) < chunkSize,
			}
			minHeap = append(minHeap, schoolStreamHeapItem{streamIdx: idx, key: chunk[0]})
			siftUpSchoolStreamMinHeap(minHeap, len(minHeap)-1)
		}

		selectedRowIDs := make([]int64, 0, min(limit, 64))
		skipped := 0
		for len(minHeap) > 0 && len(selectedRowIDs) < limit {
			top := minHeap[0]
			if skipped < offset {
				skipped++
			} else {
				selectedRowIDs = append(selectedRowIDs, top.key.rowid)
			}
			stream := &streams[top.streamIdx]
			stream.pos++
			if stream.pos >= len(stream.keys) && !stream.exhausted && len(selectedRowIDs) < limit {
				lastKey := stream.keys[len(stream.keys)-1]
				noSLARank := 0
				if lastKey.slaDueAt == "" {
					noSLARank = 1
				}
				nextAnchor := caseKeysetAnchor{
					schoolID:   stream.schoolID,
					rowid:      lastKey.rowid,
					closedRank: lastKey.closedRank,
					laneRank:   lastKey.laneRank,
					noSLARank:  noSLARank,
					slaDueAt:   lastKey.slaDueAt,
					createdAt:  lastKey.createdAt,
				}
				if refillStmt == nil {
					if keyset {
						refillStmt = initialStmt
					} else {
						refillStmt = snap.tx.StmtContext(ctx, s.counselorCaseKeysetStmt(laneFilter, statusFilter))
					}
				}
				remainingNeeded := totalNeeded - skipped - len(selectedRowIDs)
				refillLimit := min(max(limit, stream.refillSize), remainingNeeded)
				if refillLimit < 1 {
					refillLimit = 1
				}
				nextChunk, refillErr := fetchChunk(refillStmt, stream.schoolID, true, nextAnchor, refillLimit)
				if refillErr != nil {
					return refillErr
				}
				stream.keys = nextChunk
				stream.pos = 0
				stream.exhausted = len(nextChunk) < refillLimit
				if stream.refillSize < 512 {
					stream.refillSize = min(stream.refillSize*2, 512)
				}
			}
			if stream.pos < len(stream.keys) {
				minHeap[0] = schoolStreamHeapItem{streamIdx: top.streamIdx, key: stream.keys[stream.pos]}
				siftDownSchoolStreamMinHeap(minHeap, 0)
			} else {
				lastIdx := len(minHeap) - 1
				minHeap[0] = minHeap[lastIdx]
				minHeap = minHeap[:lastIdx]
				if len(minHeap) > 0 {
					siftDownSchoolStreamMinHeap(minHeap, 0)
				}
			}
		}

		if len(selectedRowIDs) == 0 {
			result = []Case{}
			return nil
		}
		var hydrateErr error
		result, hydrateErr = s.hydrateCounselorCasesByRowIDsSnapshot(ctx, snap, selectedRowIDs)
		return hydrateErr
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) hydrateCounselorCasesByRowIDsSnapshot(ctx context.Context, snap *readSnapshot, selectedRowIDs []int64) ([]Case, error) {
	var hydrateStmt *sql.Stmt
	if snap.pinned != nil {
		hydrateStmt = snap.pinned.casesByRowIDJSON
	} else {
		hydrateStmt = snap.tx.StmtContext(ctx, s.stmts.counselorCasesByRowIDJSON)
		defer hydrateStmt.Close()
	}

	rows, err := hydrateStmt.QueryContext(ctx, encodeInt64JSONArray(selectedRowIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ordered := make([]Case, len(selectedRowIDs))
	filled := make([]bool, len(selectedRowIDs))
	filledCount := 0
	var pos int
	var found Case
	var isWitness int
	var imminentDanger int
	var repeated int
	var sleepOrFear int
	var escalated int
	var flagged int
	var hasSensitiveMedia int
	var assignedTo sql.NullString
	var assignedToName sql.NullString
	var closedAt sql.NullString
	dest := [26]any{
		&pos,
		&found.ID,
		&found.CaseCode,
		&found.SchoolID,
		&found.ReporterID,
		&found.ReporterAnonCode,
		&isWitness,
		&found.Category,
		&imminentDanger,
		&repeated,
		&sleepOrFear,
		&found.Lane,
		&found.Status,
		&assignedTo,
		&assignedToName,
		&escalated,
		&found.Description,
		&found.IncidentLocation,
		&found.OccurredAt,
		&found.SLADueAt,
		&found.ResolutionNote,
		&flagged,
		&hasSensitiveMedia,
		&found.CreatedAt,
		&found.UpdatedAt,
		&closedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		found = Case{}
		assignedTo = sql.NullString{}
		assignedToName = sql.NullString{}
		closedAt = sql.NullString{}
		if scanErr := rows.Scan(destSlice...); scanErr != nil {
			return nil, scanErr
		}
		found.IsWitness = isWitness == 1
		found.ImminentDanger = imminentDanger == 1
		found.Repeated = repeated == 1
		found.SleepOrSchoolFear = sleepOrFear == 1
		found.EscalatedToSchool = escalated == 1
		found.FlaggedUnreliable = flagged == 1
		found.HasSensitiveMedia = hasSensitiveMedia == 1
		if assignedTo.Valid {
			found.AssignedTo = assignedTo.String
			if assignedToName.Valid {
				found.AssignedToName = assignedToName.String
			}
		}
		if closedAt.Valid {
			found.ClosedAt = closedAt.String
		}
		if pos >= 0 && pos < len(ordered) && !filled[pos] {
			ordered[pos] = found
			filled[pos] = true
			filledCount++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if filledCount == len(ordered) {
		return ordered, nil
	}
	result := make([]Case, 0, filledCount)
	for idx, ok := range filled {
		if ok {
			result = append(result, ordered[idx])
		}
	}
	return result, nil
}

type viewCaseAuditOp struct {
	actorIDVal driver.Value
	roleVal    driver.Value
	caseIDVal  driver.Value
	detailVal  driver.Value
}

func (s *Store) execViewCaseAuditConn(ctx context.Context, _ *sql.Conn, op *viewCaseAuditOp) error {
	return s.insertAuditLogConnValuesAt(
		ctx,
		op.actorIDVal,
		op.roleVal,
		dvActionViewCase,
		dvTargetCase,
		op.caseIDVal,
		op.detailVal,
		FormatTime(time.Now()),
	)
}

func (s *Store) recordViewCaseAudit(ctx context.Context, actorID, actorRole string, caseIDVal, detailVal driver.Value) error {
	var actorIDVal driver.Value
	if actorID != "" {
		actorIDVal = actorID
	}
	op := viewCaseAuditOp{
		actorIDVal: actorIDVal,
		roleVal:    driverValueForRole(actorRole),
		caseIDVal:  caseIDVal,
		detailVal:  detailVal,
	}
	var lb leaderWriteBatch
	started, beginErr := s.tryBeginLeaderWrite(ctx, &lb, cacheDomainAudit)
	if beginErr != nil {
		return beginErr
	}
	if started {
		defer s.finishLeaderWrite(&lb)
		opErr := s.execViewCaseAuditConn(ctx, s.writeConn, &op)
		_, err := s.commitLeaderWrite(ctx, &lb, cacheDomainAudit, opErr)
		if err == nil {
			s.finishLeaderWrite(&lb)
		}
		return err
	}
	return enqueueWriteConnOp(s, ctx, cacheDomainAudit, cacheDomainAudit, &op, (*Store).execViewCaseAuditConn, nil)
}

func (s *Store) GetCounselorCaseDetailView(ctx context.Context, counselor User, caseID string) (CaseDetail, error) {
	return s.getCounselorCaseDetail(ctx, counselor, caseID, true)
}

func (s *Store) GetCounselorCaseDetail(ctx context.Context, counselor User, caseID string) (CaseDetail, error) {
	return s.getCounselorCaseDetail(ctx, counselor, caseID, false)
}

func (s *Store) getCounselorCaseDetail(ctx context.Context, counselor User, caseID string, readOnlyView bool) (CaseDetail, error) {
	if counselor.Role != RoleCounselor {
		return CaseDetail{}, ErrForbidden
	}
	counselorID := strings.TrimSpace(counselor.ID)
	caseID = strings.TrimSpace(caseID)
	if counselorID == "" || caseID == "" {
		return CaseDetail{}, ErrValidation
	}

	detail, caseIDVal, detailVal, err := s.loadCounselorCaseDetailSnapshot(ctx, counselorID, caseID, readOnlyView)
	if err != nil {
		return CaseDetail{}, err
	}

	if err := s.recordViewCaseAudit(ctx, counselorID, RoleCounselor, caseIDVal, detailVal); err != nil {
		return CaseDetail{}, err
	}

	return detail, nil
}

func (s *Store) loadCounselorCaseDetailSnapshot(ctx context.Context, counselorID, caseID string, readOnlyView bool) (CaseDetail, driver.Value, driver.Value, error) {
	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCase | cacheDomainAuth)
	var snapCaseEpoch uint64
	var snapCaseVer uint64
	var snapAuthGen uint64
	cacheKey := staffCaseDetailCacheKey{isCounselor: true, caseID: caseID}
	if cacheAllowed && s.readCache != nil {
		snapCaseEpoch = s.globalCaseEpoch.Load()
		snapCaseVer = s.readCache.caseDetailVer.get(caseID)
		snapAuthGen = s.authGen.Load()
		if entry, ok := s.readCache.getStaffCaseDetailEntry(cacheKey, extGen, snapCaseEpoch, snapCaseVer, snapAuthGen); ok {
			assigned, err := s.isCounselorAssignedRead(ctx, counselorID, entry.detail.Case.SchoolID)
			if err != nil {
				return CaseDetail{}, nil, nil, err
			}
			if !assigned {
				return CaseDetail{}, nil, nil, ErrForbidden
			}
			if readOnlyView {
				return entry.detail, entry.caseIDVal, entry.viewAuditDetailVal, nil
			}
			return cloneCaseDetail(entry.detail), entry.caseIDVal, entry.viewAuditDetailVal, nil
		}
	}

	var foundCase Case
	var messages []CaseMessage
	var hasMoreMessages bool
	var attachments []CaseAttachment
	if err := s.withReadSnapshot(ctx, func(snap *readSnapshot) error {
		if snap.pinned != nil {
			if err := snap.pinned.ensureCaseDetailStmts(ctx); err != nil {
				return err
			}
		}
		var snapErr error
		foundCase, snapErr = s.loadCounselorCaseByIDSnapshot(ctx, snap, caseID)
		if snapErr != nil {
			return snapErr
		}
		assigned, snapErr := s.isCounselorAssignedSnapshot(ctx, snap, counselorID, foundCase.SchoolID)
		if snapErr != nil {
			return snapErr
		}
		if !assigned {
			return ErrForbidden
		}
		messages, hasMoreMessages, snapErr = s.loadCaseMessagesSnapshot(ctx, snap, foundCase.ID)
		if snapErr != nil {
			return snapErr
		}
		attachments, snapErr = s.loadCaseAttachmentsSnapshot(ctx, snap, foundCase.ID)
		return snapErr
	}); err != nil {
		return CaseDetail{}, nil, nil, err
	}
	detail := CaseDetail{
		Case:            foundCase,
		Messages:        messages,
		HasMoreMessages: hasMoreMessages,
		Attachments:     attachments,
	}
	var detailBuf [160]byte
	var caseIDVal driver.Value = foundCase.ID
	var viewAuditDetailVal driver.Value = string(appendAuditCaseSchoolJSON(detailBuf[:0], foundCase.CaseCode, foundCase.SchoolID))
	if cacheAllowed && s.readCache != nil &&
		s.canCommitScopedWrite(cacheDomainCase|cacheDomainAuth, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer) &&
		s.authGen.Load() == snapAuthGen {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCase|cacheDomainAuth, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer) &&
				s.authGen.Load() == snapAuthGen
		}
		if readOnlyView {
			detail = trimOwnedCaseDetail(detail)
			s.readCache.putStaffCaseDetailOwned(cacheKey, cachedStaffCaseDetailEntry{
				extGen:             extGen,
				caseEpoch:          snapCaseEpoch,
				caseVer:            snapCaseVer,
				authGen:            snapAuthGen,
				detail:             detail,
				caseIDVal:          caseIDVal,
				viewAuditDetailVal: viewAuditDetailVal,
			}, snapAuthGen, canCommitLocked)
		} else {
			s.readCache.putStaffCaseDetail(cacheKey, cachedStaffCaseDetailEntry{
				extGen:             extGen,
				caseEpoch:          snapCaseEpoch,
				caseVer:            snapCaseVer,
				authGen:            snapAuthGen,
				detail:             detail,
				caseIDVal:          caseIDVal,
				viewAuditDetailVal: viewAuditDetailVal,
			}, snapAuthGen, canCommitLocked)
		}
	}
	return detail, caseIDVal, viewAuditDetailVal, nil
}

func (s *Store) UpdateCounselorCase(ctx context.Context, counselor User, caseID string, patch CounselorCasePatch) (Case, error) {
	updateResult, err := s.UpdateCounselorCaseWithResult(ctx, counselor, caseID, patch)
	return updateResult.Case, err
}

func (s *Store) UpdateCounselorCaseWithResult(ctx context.Context, counselor User, caseID string, patch CounselorCasePatch) (CounselorCaseUpdateResult, error) {
	if counselor.Role != RoleCounselor {
		return CounselorCaseUpdateResult{}, ErrForbidden
	}
	counselorID := strings.TrimSpace(counselor.ID)
	caseID = strings.TrimSpace(caseID)
	if counselorID == "" || caseID == "" {
		return CounselorCaseUpdateResult{}, ErrValidation
	}
	if patch.Status == nil && patch.Lane == nil && patch.AssignedTo == nil &&
		patch.ResolutionNote == nil && patch.FlaggedUnreliable == nil && patch.EscalatedToSchool == nil {
		return CounselorCaseUpdateResult{}, ErrValidation
	}
	if utf8.RuneCountInString(strings.TrimSpace(patch.LaneReason)) > maxMetadataNoteRunes {
		return CounselorCaseUpdateResult{}, ErrValidation
	}

	inFlightDomains := cacheDomainCase
	if patch.FlaggedUnreliable != nil {
		inFlightDomains |= cacheDomainHeatmap
	}
	var result CounselorCaseUpdateResult
	flaggedChanged := false

	err := s.withWriteConnDomains(ctx, inFlightDomains, cacheDomainCase, func(ctx context.Context, _ *sql.Conn) error {
		flaggedChanged = false
		foundCase, err := s.loadCounselorCaseByIDConn(ctx, caseID)
		if err != nil {
			return err
		}
		assigned, err := s.isCounselorAssignedConn(ctx, counselorID, foundCase.SchoolID)
		if err != nil {
			return err
		}
		if !assigned {
			return ErrForbidden
		}
		if foundCase.Status == CaseStatusClosed {
			return ErrInvalidTransition
		}

		now := clampMonotonicTime(time.Now().UTC(), foundCase.UpdatedAt)
		now = clampMonotonicTime(now, foundCase.CreatedAt)
		nowStr := FormatTime(now)

		prevStatus := foundCase.Status
		prevLane := foundCase.Lane
		prevEscalated := foundCase.EscalatedToSchool
		prevAssigned := foundCase.AssignedTo
		prevResolution := foundCase.ResolutionNote
		prevFlagged := foundCase.FlaggedUnreliable

		if patch.ResolutionNote != nil {
			note := strings.TrimSpace(*patch.ResolutionNote)
			if utf8.RuneCountInString(note) > maxResolutionRunes {
				return ErrValidation
			}
			foundCase.ResolutionNote = note
		}

		if patch.Status != nil {
			nextStatus := strings.TrimSpace(*patch.Status)
			if !isValidCaseStatus(nextStatus) {
				return ErrInvalidTransition
			}
			if nextStatus != foundCase.Status {
				if !allowedCaseTransitions[foundCase.Status][nextStatus] {
					return ErrInvalidTransition
				}
				if nextStatus == CaseStatusClosed {
					if strings.TrimSpace(foundCase.ResolutionNote) == "" {
						return ErrResolutionRequired
					}
					foundCase.ClosedAt = nowStr
					foundCase.SLADueAt = ""
				}
				foundCase.Status = nextStatus
			}
		}

		if patch.Lane != nil {
			nextLane := strings.TrimSpace(*patch.Lane)
			if !validCaseLanes[nextLane] {
				return ErrValidation
			}
			if nextLane != foundCase.Lane {
				if strings.TrimSpace(patch.LaneReason) == "" {
					return ErrValidation
				}
				foundCase.Lane = nextLane
				if foundCase.Status == CaseStatusClosed {
					foundCase.SLADueAt = ""
				} else {
					slaOrangeMins, slaYellowMins, err := s.loadSchoolSLAConn(ctx, foundCase.SchoolID)
					if err != nil {
						return err
					}
					foundCase.SLADueAt = computeSLADueAt(now, nextLane, slaOrangeMins, slaYellowMins)
				}
			}
		}

		if patch.AssignedTo != nil {
			assigneeID := strings.TrimSpace(*patch.AssignedTo)
			if assigneeID != "" {
				assigneeName, validAssignee, err := s.resolveSchoolCounselorConn(ctx, assigneeID, foundCase.SchoolID)
				if err != nil {
					return err
				}
				if !validAssignee {
					return ErrValidation
				}
				foundCase.AssignedTo = assigneeID
				foundCase.AssignedToName = assigneeName
			} else {
				foundCase.AssignedTo = ""
				foundCase.AssignedToName = ""
			}
		}

		if patch.FlaggedUnreliable != nil {
			foundCase.FlaggedUnreliable = *patch.FlaggedUnreliable
		}
		if patch.EscalatedToSchool != nil {
			foundCase.EscalatedToSchool = *patch.EscalatedToSchool
		}

		foundCase.UpdatedAt = nowStr

		var assignedToNull sql.NullString
		if foundCase.AssignedTo != "" {
			assignedToNull = sql.NullString{String: foundCase.AssignedTo, Valid: true}
		}
		var closedAtNull sql.NullString
		if foundCase.ClosedAt != "" {
			closedAtNull = sql.NullString{String: foundCase.ClosedAt, Valid: true}
		}

		if _, err := s.stmts.updateCounselorCase.ExecContext(
			ctx,
			foundCase.Status,
			foundCase.Lane,
			foundCase.SLADueAt,
			assignedToNull,
			foundCase.ResolutionNote,
			boolToInt(foundCase.FlaggedUnreliable),
			boolToInt(foundCase.EscalatedToSchool),
			foundCase.UpdatedAt,
			closedAtNull,
			foundCase.ID,
		); err != nil {
			return err
		}

		var auditBuf [384]byte
		auditDetail := append(auditBuf[:0], `{"assigned_to":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.AssignedTo)
		auditDetail = append(auditDetail, `,"escalated_to_school":`...)
		auditDetail = strconv.AppendBool(auditDetail, foundCase.EscalatedToSchool)
		auditDetail = append(auditDetail, `,"flagged_unreliable":`...)
		auditDetail = strconv.AppendBool(auditDetail, foundCase.FlaggedUnreliable)
		auditDetail = append(auditDetail, `,"lane":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Lane)
		if reason := strings.TrimSpace(patch.LaneReason); reason != "" {
			auditDetail = append(auditDetail, `,"lane_reason":`...)
			auditDetail = appendJSONString(auditDetail, reason)
		}
		auditDetail = append(auditDetail, `,"prev_lane":`...)
		auditDetail = appendJSONString(auditDetail, prevLane)
		auditDetail = append(auditDetail, `,"prev_status":`...)
		auditDetail = appendJSONString(auditDetail, prevStatus)
		auditDetail = append(auditDetail, `,"status":`...)
		auditDetail = appendJSONString(auditDetail, foundCase.Status)
		auditDetail = append(auditDetail, '}')

		if err := s.insertAuditLogConnRawAt(
			ctx,
			counselorID,
			RoleCounselor,
			"case_updated",
			"case",
			foundCase.ID,
			string(auditDetail),
			nowStr,
		); err != nil {
			return err
		}

		laneChanged := prevLane != foundCase.Lane
		statusChanged := prevStatus != foundCase.Status
		escalatedChanged := prevEscalated != foundCase.EscalatedToSchool
		flaggedChanged = prevFlagged != foundCase.FlaggedUnreliable
		changed := laneChanged ||
			statusChanged ||
			escalatedChanged ||
			prevAssigned != foundCase.AssignedTo ||
			prevResolution != foundCase.ResolutionNote ||
			flaggedChanged

		result = CounselorCaseUpdateResult{
			Case:              foundCase,
			PreviousLane:      prevLane,
			PreviousStatus:    prevStatus,
			PreviousEscalated: prevEscalated,
			EscalatedToRed:    prevLane != LaneRed && foundCase.Lane == LaneRed && foundCase.Status != CaseStatusClosed,
			LaneChanged:       laneChanged,
			StatusChanged:     statusChanged,
			EscalatedChanged:  escalatedChanged,
			Changed:           changed,
		}
		overlayCase := foundCase
		overlayCase.AssignedToName = ""
		s.recordTxCaseOverlay(overlayCase)
		return nil
	}, func() {
		if flaggedChanged {
			s.heatmapGen.Add(1)
			if s.readCache != nil {
				s.readCache.schoolHeatmapVer.bump(result.Case.SchoolID)
			}
		}
	})
	if err != nil {
		return CounselorCaseUpdateResult{}, err
	}
	return result, nil
}

func (s *Store) ListSchoolEscalatedCases(ctx context.Context, staff User) ([]Case, error) {
	return s.listSchoolEscalatedCasesForActor(ctx, staff, "", false)
}

func (s *Store) ListSchoolEscalatedCasesForActorView(ctx context.Context, actor User, filterSchoolID string) ([]Case, error) {
	return s.listSchoolEscalatedCasesForActor(ctx, actor, filterSchoolID, true)
}

func (s *Store) listSchoolEscalatedCasesForActor(ctx context.Context, actor User, filterSchoolID string, readOnlyView bool) ([]Case, error) {
	requestedSchool := strings.TrimSpace(filterSchoolID)
	actorSchool := strings.TrimSpace(actor.SchoolID)

	var targetSchool string
	switch actor.Role {
	case RoleSchoolStaff:
		if actorSchool == "" {
			return nil, ErrForbidden
		}
		if requestedSchool != "" && requestedSchool != actorSchool {
			return nil, ErrForbidden
		}
		targetSchool = actorSchool
	case RoleAdmin:
		if actorSchool != "" {
			if requestedSchool != "" && requestedSchool != actorSchool {
				return nil, ErrForbidden
			}
			targetSchool = actorSchool
		} else if requestedSchool != "" {
			found, err := s.schoolExistsRead(ctx, requestedSchool)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, fmt.Errorf("%w: school not found", ErrNotFound)
			}
			targetSchool = requestedSchool
		}
	default:
		return nil, ErrForbidden
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCase)
	var snapCaseEpoch uint64
	var snapScopedVer uint64
	var snapCaseGen uint64
	if cacheAllowed {
		snapCaseEpoch = s.globalCaseEpoch.Load()
		if targetSchool != "" {
			snapScopedVer = s.readCache.schoolCaseVer.get(targetSchool)
		} else {
			snapCaseGen = s.caseGen.Load()
		}
		var cached []Case
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getSchoolEscalatedCasesView(targetSchool, extGen, snapCaseEpoch, snapScopedVer, snapCaseGen)
		} else {
			cached, ok = s.readCache.getSchoolEscalatedCases(targetSchool, extGen, snapCaseEpoch, snapScopedVer, snapCaseGen)
		}
		if ok {
			return cached, nil
		}
	}

	var rows *sql.Rows
	var err error
	if targetSchool != "" {
		rows, err = s.stmts.schoolEscalatedCases.QueryContext(
			ctx,
			targetSchool,
			maxCaseListLimit,
		)
	} else {
		rows, err = s.stmts.schoolEscalatedCasesAll.QueryContext(
			ctx,
			maxCaseListLimit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cases, err := scanCases(rows)
	if err != nil {
		return nil, err
	}
	if cacheAllowed {
		canCommitPre := false
		if targetSchool != "" {
			canCommitPre = s.canCommitScopedWrite(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, targetSchool, &s.readCache.schoolCaseVer, snapScopedVer)
		} else {
			canCommitPre = s.canCommitCacheWrite(cacheDomainCase, extGen, snapCaseGen, &s.caseGen) && s.globalCaseEpoch.Load() == snapCaseEpoch
		}
		if canCommitPre {
			canCommitLocked := func() bool {
				if targetSchool != "" {
					return s.canCommitScopedWriteLocked(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, targetSchool, &s.readCache.schoolCaseVer, snapScopedVer)
				}
				return s.canCommitCacheWriteLocked(cacheDomainCase, extGen, snapCaseGen, &s.caseGen) && s.globalCaseEpoch.Load() == snapCaseEpoch
			}
			if readOnlyView {
				cases = trimOwnedSlice(cases)
				s.readCache.putSchoolEscalatedCasesOwned(targetSchool, extGen, snapCaseEpoch, snapScopedVer, snapCaseGen, cases, canCommitLocked)
			} else {
				s.readCache.putSchoolEscalatedCases(targetSchool, extGen, snapCaseEpoch, snapScopedVer, snapCaseGen, cases, canCommitLocked)
			}
		}
	}
	return cases, nil
}

func (s *Store) GetSchoolEscalatedCaseDetailView(ctx context.Context, actor User, caseID string) (CaseDetail, error) {
	return s.getSchoolEscalatedCaseDetail(ctx, actor, caseID, true)
}

func (s *Store) GetSchoolEscalatedCaseDetail(ctx context.Context, actor User, caseID string) (CaseDetail, error) {
	return s.getSchoolEscalatedCaseDetail(ctx, actor, caseID, false)
}

func (s *Store) getSchoolEscalatedCaseDetail(ctx context.Context, actor User, caseID string, readOnlyView bool) (CaseDetail, error) {
	actorSchool := strings.TrimSpace(actor.SchoolID)
	switch actor.Role {
	case RoleSchoolStaff:
		if actorSchool == "" {
			return CaseDetail{}, ErrForbidden
		}
	case RoleAdmin:
	default:
		return CaseDetail{}, ErrForbidden
	}
	actorID := strings.TrimSpace(actor.ID)
	caseID = strings.TrimSpace(caseID)
	if caseID == "" {
		return CaseDetail{}, ErrValidation
	}

	detail, caseIDVal, detailVal, err := s.loadSchoolEscalatedCaseDetailSnapshot(ctx, actor.Role, actorSchool, caseID, readOnlyView)
	if err != nil {
		return CaseDetail{}, err
	}

	if err := s.recordViewCaseAudit(ctx, actorID, actor.Role, caseIDVal, detailVal); err != nil {
		return CaseDetail{}, err
	}

	return detail, nil
}

func (s *Store) loadSchoolEscalatedCaseDetailSnapshot(ctx context.Context, actorRole, actorSchool, caseID string, readOnlyView bool) (CaseDetail, driver.Value, driver.Value, error) {
	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCase)
	var snapCaseEpoch uint64
	var snapCaseVer uint64
	cacheKey := staffCaseDetailCacheKey{isCounselor: false, caseID: caseID}
	if cacheAllowed && s.readCache != nil {
		snapCaseEpoch = s.globalCaseEpoch.Load()
		snapCaseVer = s.readCache.caseDetailVer.get(caseID)
		if entry, ok := s.readCache.getStaffCaseDetailEntry(cacheKey, extGen, snapCaseEpoch, snapCaseVer, 0); ok {
			if !entry.detail.Case.EscalatedToSchool {
				return CaseDetail{}, nil, nil, ErrForbidden
			}
			if actorRole == RoleSchoolStaff || actorSchool != "" {
				if entry.detail.Case.SchoolID != actorSchool {
					return CaseDetail{}, nil, nil, ErrForbidden
				}
			}
			if readOnlyView {
				return entry.detail, entry.caseIDVal, entry.viewAuditDetailVal, nil
			}
			return cloneCaseDetail(entry.detail), entry.caseIDVal, entry.viewAuditDetailVal, nil
		}
	}

	var foundCase Case
	var messages []CaseMessage
	var hasMoreMessages bool
	var attachments []CaseAttachment
	if err := s.withReadSnapshot(ctx, func(snap *readSnapshot) error {
		if snap.pinned != nil {
			if err := snap.pinned.ensureCaseDetailStmts(ctx); err != nil {
				return err
			}
		}
		var snapErr error
		foundCase, snapErr = s.loadCaseByIDSnapshot(ctx, snap, caseID)
		if snapErr != nil {
			return snapErr
		}
		if !foundCase.EscalatedToSchool {
			return ErrForbidden
		}
		if actorRole == RoleSchoolStaff || actorSchool != "" {
			if foundCase.SchoolID != actorSchool {
				return ErrForbidden
			}
		}
		messages, hasMoreMessages, snapErr = s.loadCaseMessagesSnapshot(ctx, snap, foundCase.ID)
		if snapErr != nil {
			return snapErr
		}
		attachments, snapErr = s.loadCaseAttachmentsSnapshot(ctx, snap, foundCase.ID)
		return snapErr
	}); err != nil {
		return CaseDetail{}, nil, nil, err
	}
	detail := CaseDetail{
		Case:            foundCase,
		Messages:        messages,
		HasMoreMessages: hasMoreMessages,
		Attachments:     attachments,
	}
	var detailBuf [160]byte
	var caseIDVal driver.Value = foundCase.ID
	var viewAuditDetailVal driver.Value = string(appendAuditCaseSchoolJSON(detailBuf[:0], foundCase.CaseCode, foundCase.SchoolID))
	if cacheAllowed && s.readCache != nil &&
		s.canCommitScopedWrite(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer) {
		canCommitLocked := func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCase, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer)
		}
		if readOnlyView {
			detail = trimOwnedCaseDetail(detail)
			s.readCache.putStaffCaseDetailOwned(cacheKey, cachedStaffCaseDetailEntry{
				extGen:             extGen,
				caseEpoch:          snapCaseEpoch,
				caseVer:            snapCaseVer,
				detail:             detail,
				caseIDVal:          caseIDVal,
				viewAuditDetailVal: viewAuditDetailVal,
			}, s.authGen.Load(), canCommitLocked)
		} else {
			s.readCache.putStaffCaseDetail(cacheKey, cachedStaffCaseDetailEntry{
				extGen:             extGen,
				caseEpoch:          snapCaseEpoch,
				caseVer:            snapCaseVer,
				detail:             detail,
				caseIDVal:          caseIDVal,
				viewAuditDetailVal: viewAuditDetailVal,
			}, s.authGen.Load(), canCommitLocked)
		}
	}
	return detail, caseIDVal, viewAuditDetailVal, nil
}

func (s *Store) GetSchoolHeatmap(ctx context.Context, staff User, days int) (SchoolHeatmap, error) {
	return s.getSchoolHeatmapForSchool(ctx, staff, "", days, false)
}

func (s *Store) GetSchoolHeatmapForSchool(ctx context.Context, actor User, requestedSchoolID string, days int) (SchoolHeatmap, error) {
	return s.getSchoolHeatmapForSchool(ctx, actor, requestedSchoolID, days, false)
}

func (s *Store) GetSchoolHeatmapForSchoolView(ctx context.Context, actor User, requestedSchoolID string, days int) (SchoolHeatmap, error) {
	return s.getSchoolHeatmapForSchool(ctx, actor, requestedSchoolID, days, true)
}

func NormalizeHeatmapDays(days int) int {
	if days <= 0 {
		return HeatmapDefaultDays
	}
	switch {
	case days <= 7:
		return 7
	case days <= 14:
		return 14
	case days <= 30:
		return 30
	case days <= 90:
		return 90
	default:
		return 365
	}
}

func vnMidnightWindowCutoff(now time.Time, days int) string {
	vnNow := now.In(vnLocation)
	startOfDay := time.Date(vnNow.Year(), vnNow.Month(), vnNow.Day(), 0, 0, 0, 0, vnLocation)
	return FormatTime(startOfDay.AddDate(0, 0, -(days - 1)).UTC())
}

func (s *Store) getSchoolHeatmapForSchool(ctx context.Context, actor User, requestedSchoolID string, days int, readOnlyView bool) (SchoolHeatmap, error) {
	targetSchoolID, err := s.resolveSchoolOrAdminTargetSchoolIDRead(ctx, actor, requestedSchoolID)
	if err != nil {
		return SchoolHeatmap{}, err
	}
	days = NormalizeHeatmapDays(days)

	cutoff := vnMidnightWindowCutoff(time.Now(), days)

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainHeatmap)
	var snapHeatmapEpoch uint64
	var snapSchoolHeatmapVer uint64
	cacheKey := schoolDaysCacheKey{schoolID: targetSchoolID, days: days}
	if cacheAllowed {
		snapHeatmapEpoch = s.globalHeatmapEpoch.Load()
		snapSchoolHeatmapVer = s.readCache.schoolHeatmapVer.get(targetSchoolID)
		var cached SchoolHeatmap
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getHeatmapView(cacheKey, extGen, snapHeatmapEpoch, snapSchoolHeatmapVer, cutoff)
		} else {
			cached, ok = s.readCache.getHeatmap(cacheKey, extGen, snapHeatmapEpoch, snapSchoolHeatmapVer, cutoff)
		}
		if ok {
			return cached, nil
		}
		flightKey := summaryFlightKey{
			schoolID:  targetSchoolID,
			days:      days,
			extGen:    extGen,
			epoch:     snapHeatmapEpoch,
			scopedVer: snapSchoolHeatmapVer,
		}
		heatmap, reused, flightErr := s.readCache.heatmapFlight.do(ctx, flightKey, cutoff, func(flightCtx context.Context) (SchoolHeatmap, string, error) {
			computed, earliestCreatedAt, queryErr := s.querySchoolHeatmap(flightCtx, targetSchoolID, cutoff, days)
			if queryErr != nil {
				return SchoolHeatmap{}, "", queryErr
			}
			if s.canCommitScopedWrite(cacheDomainHeatmap, extGen, snapHeatmapEpoch, &s.globalHeatmapEpoch, targetSchoolID, &s.readCache.schoolHeatmapVer, snapSchoolHeatmapVer) {
				computed = trimOwnedHeatmap(computed)
				s.readCache.putHeatmapOwned(cacheKey, cachedHeatmapEntry{
					extGen:            extGen,
					heatmapEpoch:      snapHeatmapEpoch,
					schoolHeatmapVer:  snapSchoolHeatmapVer,
					cachedCutoff:      cutoff,
					earliestCreatedAt: earliestCreatedAt,
					heatmap:           computed,
				}, func() bool {
					return s.canCommitScopedWriteLocked(cacheDomainHeatmap, extGen, snapHeatmapEpoch, &s.globalHeatmapEpoch, targetSchoolID, &s.readCache.schoolHeatmapVer, snapSchoolHeatmapVer)
				})
			}
			return computed, earliestCreatedAt, nil
		})
		if flightErr != nil {
			return SchoolHeatmap{}, flightErr
		}
		if reused {
			if readOnlyView {
				return heatmap, nil
			}
			return cloneHeatmap(heatmap), nil
		}
		computed, earliestCreatedAt, queryErr := s.querySchoolHeatmap(ctx, targetSchoolID, cutoff, days)
		if queryErr != nil {
			return SchoolHeatmap{}, queryErr
		}
		if s.canCommitScopedWrite(cacheDomainHeatmap, extGen, snapHeatmapEpoch, &s.globalHeatmapEpoch, targetSchoolID, &s.readCache.schoolHeatmapVer, snapSchoolHeatmapVer) {
			canCommitLocked := func() bool {
				return s.canCommitScopedWriteLocked(cacheDomainHeatmap, extGen, snapHeatmapEpoch, &s.globalHeatmapEpoch, targetSchoolID, &s.readCache.schoolHeatmapVer, snapSchoolHeatmapVer)
			}
			if readOnlyView {
				computed = trimOwnedHeatmap(computed)
				s.readCache.putHeatmapOwned(cacheKey, cachedHeatmapEntry{
					extGen:            extGen,
					heatmapEpoch:      snapHeatmapEpoch,
					schoolHeatmapVer:  snapSchoolHeatmapVer,
					cachedCutoff:      cutoff,
					earliestCreatedAt: earliestCreatedAt,
					heatmap:           computed,
				}, canCommitLocked)
			} else {
				s.readCache.putHeatmap(cacheKey, cachedHeatmapEntry{
					extGen:            extGen,
					heatmapEpoch:      snapHeatmapEpoch,
					schoolHeatmapVer:  snapSchoolHeatmapVer,
					cachedCutoff:      cutoff,
					earliestCreatedAt: earliestCreatedAt,
					heatmap:           computed,
				}, canCommitLocked)
			}
		}
		return computed, nil
	}

	heatmap, _, err := s.querySchoolHeatmap(ctx, targetSchoolID, cutoff, days)
	if err != nil {
		return SchoolHeatmap{}, err
	}
	return heatmap, nil
}

func (s *Store) querySchoolHeatmap(ctx context.Context, targetSchoolID, cutoff string, days int) (SchoolHeatmap, string, error) {
	heatmap := SchoolHeatmap{
		SchoolID:     targetSchoolID,
		Days:         days,
		MinReporters: HeatmapMinReporters,
		ByLocation:   []HeatmapBucket{},
		ByTimeBucket: []HeatmapBucket{},
		ByCategory:   []HeatmapBucket{},
	}

	rows, err := s.stmts.schoolHeatmap.QueryContext(
		ctx,
		targetSchoolID,
		cutoff,
	)
	if err != nil {
		return SchoolHeatmap{}, "", err
	}
	defer rows.Close()

	const maxHeatmapQueryLocalCacheEntries = 4096

	type cachedLocationTarget struct {
		display  string
		richness uint8
		bucket   *heatmapBucketStats
	}

	reporterIDToIdx := make(map[string]uint32, 32)
	locationBuckets := make(map[string]*heatmapBucketStats, 16)
	locationTargetCache := make(map[string]cachedLocationTarget, 16)
	var timeBucketCache map[string]int
	var timeBucketStats [5]heatmapBucketStats
	var categoryStats [7]heatmapBucketStats
	var extraCategoryBuckets map[string]*heatmapBucketStats
	totalCases := 0
	earliestCreatedAt := ""
	unknownRichness := locationDisplayRichness("unknown")

	var createdAt string
	var reporterID string
	var location string
	var occurredAt string
	var category string
	dest := [5]any{&createdAt, &reporterID, &location, &occurredAt, &category}
	destSlice := dest[:]

	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return SchoolHeatmap{}, "", err
		}
		if earliestCreatedAt == "" || createdAt < earliestCreatedAt {
			earliestCreatedAt = createdAt
		}
		reporterIdx, seenReporter := reporterIDToIdx[reporterID]
		if !seenReporter {
			reporterIdx = uint32(len(reporterIDToIdx))
			reporterIDToIdx[reporterID] = reporterIdx
		}
		totalCases++

		cleanLocation := strings.TrimSpace(location)
		if cleanLocation == "" {
			addHeatmapLocationBucketWithRichness(locationBuckets, "unknown", "unknown", unknownRichness, reporterIdx)
		} else if cached, ok := locationTargetCache[cleanLocation]; ok {
			updateHeatmapLocationBucketWithRichness(cached.bucket, cached.display, cached.richness, reporterIdx)
		} else {
			canonicalLocation := safety.CanonicalLocationKey(cleanLocation)
			displayLocation := cleanLocation
			if canonicalLocation == "unknown" {
				displayLocation = "unknown"
			}
			richness := locationDisplayRichness(displayLocation)
			bucket := addHeatmapLocationBucketWithRichness(locationBuckets, canonicalLocation, displayLocation, richness, reporterIdx)
			if len(locationTargetCache) < maxHeatmapQueryLocalCacheEntries {
				locationTargetCache[cleanLocation] = cachedLocationTarget{
					display:  displayLocation,
					richness: richness,
					bucket:   bucket,
				}
			}
		}

		timeKey := strings.TrimSpace(occurredAt)
		bucketIdx := 4
		if timeKey != "" {
			if hour, ok := tryExtractISOHourVN(timeKey); ok {
				bucketIdx = timeBucketIndexFromHour(hour)
			} else {
				if timeBucketCache == nil {
					timeBucketCache = make(map[string]int, 16)
				}
				if cachedIdx, ok := timeBucketCache[timeKey]; ok {
					bucketIdx = cachedIdx
				} else {
					bucketIdx = timeBucketIndexFromLabel(classifyTimeBucket(timeKey))
					if len(timeBucketCache) < maxHeatmapQueryLocalCacheEntries {
						timeBucketCache[timeKey] = bucketIdx
					}
				}
			}
		}
		recordHeatmapReporter(&timeBucketStats[bucketIdx], reporterIdx)

		if catIdx := knownCategoryIndex(category); catIdx >= 0 {
			recordHeatmapReporter(&categoryStats[catIdx], reporterIdx)
		} else {
			if extraCategoryBuckets == nil {
				extraCategoryBuckets = make(map[string]*heatmapBucketStats, 4)
			}
			addHeatmapBucket(extraCategoryBuckets, category, reporterIdx)
		}
	}
	if err := rows.Err(); err != nil {
		return SchoolHeatmap{}, "", err
	}

	if len(reporterIDToIdx) < HeatmapMinReporters {
		heatmap.SufficientSample = false
	} else {
		heatmap.SufficientSample = true
		heatmap.DistinctReporters = len(reporterIDToIdx)
		heatmap.TotalCases = totalCases
		heatmap.ByLocation = suppressAndSortBuckets(locationBuckets, HeatmapMinBucketSize)
		heatmap.ByTimeBucket = suppressAndSortFixedBuckets(heatmapTimeBucketKeys[:], timeBucketStats[:], nil, HeatmapMinBucketSize)
		heatmap.ByCategory = suppressAndSortFixedBuckets(heatmapCategoryKeys[:], categoryStats[:], extraCategoryBuckets, HeatmapMinBucketSize)
	}
	return heatmap, earliestCreatedAt, nil
}

type queryRunner interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const caseSelectColumns = `SELECT
	id, case_code, school_id, reporter_id, reporter_anon_code, is_witness,
	category, imminent_danger, repeated, sleep_or_school_fear, lane, status,
	assigned_to, escalated_to_school, description, incident_location, occurred_at,
	sla_due_at, resolution_note, flagged_unreliable, has_sensitive_media, created_at, updated_at, closed_at`

const counselorCaseSelectColumns = `SELECT
	c.id, c.case_code, c.school_id, c.reporter_id, c.reporter_anon_code, c.is_witness,
	c.category, c.imminent_danger, c.repeated, c.sleep_or_school_fear, c.lane, c.status,
	c.assigned_to, COALESCE(NULLIF(trim(u.name), ''), u.username, ''), c.escalated_to_school, c.description, c.incident_location, c.occurred_at,
	c.sla_due_at, c.resolution_note, c.flagged_unreliable, c.has_sensitive_media, c.created_at, c.updated_at, c.closed_at`

const caseTriageOrder = ` ORDER BY
	closed_rank ASC,
	lane_rank ASC,
	no_sla_rank ASC,
	sla_due_at ASC,
	created_at ASC,
	rowid ASC`

const caseStatusFilteredTriageOrder = ` ORDER BY
	lane_rank ASC,
	no_sla_rank ASC,
	sla_due_at ASC,
	created_at ASC,
	rowid ASC`

const caseLaneFilteredTriageOrder = ` ORDER BY
	closed_rank ASC,
	no_sla_rank ASC,
	sla_due_at ASC,
	created_at ASC,
	rowid ASC`

const caseLaneStatusFilteredTriageOrder = ` ORDER BY
	no_sla_rank ASC,
	sla_due_at ASC,
	created_at ASC,
	rowid ASC`

const counselorCaseTriageOrder = ` ORDER BY
	c.closed_rank ASC,
	c.lane_rank ASC,
	c.no_sla_rank ASC,
	c.sla_due_at ASC,
	c.created_at ASC,
	c.rowid ASC`

const counselorCaseStatusFilteredTriageOrder = ` ORDER BY
	c.lane_rank ASC,
	c.no_sla_rank ASC,
	c.sla_due_at ASC,
	c.created_at ASC,
	c.rowid ASC`

const counselorCaseLaneFilteredTriageOrder = ` ORDER BY
	c.closed_rank ASC,
	c.no_sla_rank ASC,
	c.sla_due_at ASC,
	c.created_at ASC,
	c.rowid ASC`

const counselorCaseLaneStatusFilteredTriageOrder = ` ORDER BY
	c.no_sla_rank ASC,
	c.sla_due_at ASC,
	c.created_at ASC,
	c.rowid ASC`

const (
	counselorCaseRowIDsSingleOffsetQuery           = `SELECT rowid FROM cases WHERE school_id = ?` + caseTriageOrder + ` LIMIT ? OFFSET ?`
	counselorCaseRowIDsSingleStatusOffsetQuery     = `SELECT rowid FROM cases WHERE school_id = ? AND status = ?` + caseStatusFilteredTriageOrder + ` LIMIT ? OFFSET ?`
	counselorCaseRowIDsSingleLaneOffsetQuery       = `SELECT rowid FROM cases WHERE school_id = ? AND lane_rank = ?` + caseLaneFilteredTriageOrder + ` LIMIT ? OFFSET ?`
	counselorCaseRowIDsSingleLaneStatusOffsetQuery = `SELECT rowid FROM cases WHERE school_id = ? AND status = ? AND lane_rank = ?` + caseLaneStatusFilteredTriageOrder + ` LIMIT ? OFFSET ?`

	counselorCasesSingleOffsetQuery           = `WITH page(rid) AS MATERIALIZED (` + counselorCaseRowIDsSingleOffsetQuery + `) ` + counselorCaseSelectColumns + ` FROM page CROSS JOIN cases c ON c.rowid = page.rid LEFT JOIN users u ON u.id = c.assigned_to`
	counselorCasesSingleStatusOffsetQuery     = `WITH page(rid) AS MATERIALIZED (` + counselorCaseRowIDsSingleStatusOffsetQuery + `) ` + counselorCaseSelectColumns + ` FROM page CROSS JOIN cases c ON c.rowid = page.rid LEFT JOIN users u ON u.id = c.assigned_to`
	counselorCasesSingleLaneOffsetQuery       = `WITH page(rid) AS MATERIALIZED (` + counselorCaseRowIDsSingleLaneOffsetQuery + `) ` + counselorCaseSelectColumns + ` FROM page CROSS JOIN cases c ON c.rowid = page.rid LEFT JOIN users u ON u.id = c.assigned_to`
	counselorCasesSingleLaneStatusOffsetQuery = `WITH page(rid) AS MATERIALIZED (` + counselorCaseRowIDsSingleLaneStatusOffsetQuery + `) ` + counselorCaseSelectColumns + ` FROM page CROSS JOIN cases c ON c.rowid = page.rid LEFT JOIN users u ON u.id = c.assigned_to`
)

func lanePriorityRank(lane string) int {
	switch lane {
	case LaneRed:
		return 1
	case LaneOrange:
		return 2
	case LaneYellow:
		return 3
	default:
		return 4
	}
}

func (s *Store) loadCaseByIDRead(ctx context.Context, caseID string) (Case, error) {
	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCase | cacheDomainAuth)
	var snapCaseEpoch uint64
	var snapCaseVer uint64
	var snapAuthGen uint64
	if cacheAllowed {
		snapCaseEpoch = s.globalCaseEpoch.Load()
		snapCaseVer = s.readCache.caseDetailVer.get(caseID)
		snapAuthGen = s.authGen.Load()
		if cached, ok := s.readCache.getCaseByID(caseID, extGen, snapCaseEpoch, snapCaseVer, snapAuthGen); ok {
			return cached, nil
		}
	}
	found, err := scanCaseRow(s.stmts.caseByID.QueryRowContext(ctx, caseID))
	if errors.Is(err, sql.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	if err != nil {
		return Case{}, err
	}
	if cacheAllowed &&
		s.canCommitScopedWrite(cacheDomainCase|cacheDomainAuth, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer) &&
		s.authGen.Load() == snapAuthGen {
		s.readCache.putCaseByID(caseID, extGen, snapCaseEpoch, snapCaseVer, snapAuthGen, found, func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCase|cacheDomainAuth, extGen, snapCaseEpoch, &s.globalCaseEpoch, caseID, &s.readCache.caseDetailVer, snapCaseVer) &&
				s.authGen.Load() == snapAuthGen
		})
	}
	return found, nil
}

func (s *Store) loadCaseByIDSnapshot(ctx context.Context, snap *readSnapshot, caseID string) (Case, error) {
	var stmt *sql.Stmt
	if snap.pinned != nil {
		stmt = snap.pinned.caseByID
	} else {
		stmt = snap.tx.StmtContext(ctx, s.stmts.caseByID)
		defer stmt.Close()
	}
	found, err := scanCaseRow(stmt.QueryRowContext(ctx, caseID))
	if errors.Is(err, sql.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	return found, err
}

func (s *Store) loadCaseByIDWriteConn(ctx context.Context, caseID string) (Case, error) {
	if item, ok, deleted := s.findTxCaseOverlay(caseID); deleted {
		return Case{}, ErrNotFound
	} else if ok {
		return item, nil
	}
	if s.dbPath != "" && s.writeSawNoExternalChange.Load() && s.readCache != nil {
		extGen := s.externalGen.Load()
		caseEpoch := s.globalCaseEpoch.Load()
		caseVer := s.readCache.caseDetailVer.get(caseID)
		authGen := s.authGen.Load()
		if item, ok := s.readCache.getCaseByID(caseID, extGen, caseEpoch, caseVer, authGen); ok {
			return item, nil
		}
		found, err := scanCaseRow(s.stmts.caseByIDTx.QueryRowContext(ctx, caseID))
		if errors.Is(err, sql.ErrNoRows) {
			return Case{}, ErrNotFound
		}
		if err != nil {
			return Case{}, err
		}
		s.readCache.putCaseByID(caseID, extGen, caseEpoch, caseVer, authGen, found, nil)
		return found, nil
	}
	return s.loadCaseByIDConn(ctx, caseID)
}

func (s *Store) loadCaseByIDConn(ctx context.Context, caseID string) (Case, error) {
	found, err := scanCaseRow(s.stmts.caseByIDTx.QueryRowContext(ctx, caseID))
	if errors.Is(err, sql.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	return found, err
}

func (s *Store) loadCounselorCaseByIDSnapshot(ctx context.Context, snap *readSnapshot, caseID string) (Case, error) {
	var stmt *sql.Stmt
	if snap.pinned != nil {
		stmt = snap.pinned.counselorCaseByID
	} else {
		stmt = snap.tx.StmtContext(ctx, s.stmts.counselorCaseByID)
		defer stmt.Close()
	}
	found, err := scanCounselorCaseRow(stmt.QueryRowContext(ctx, caseID))
	if errors.Is(err, sql.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	return found, err
}

func (s *Store) loadCounselorCaseByIDConn(ctx context.Context, caseID string) (Case, error) {
	found, err := scanCounselorCaseRow(s.stmts.counselorCaseByIDTx.QueryRowContext(ctx, caseID))
	if errors.Is(err, sql.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	return found, err
}

func scanCases(rows *sql.Rows) ([]Case, error) {
	return scanCaseRows(rows, false, 16)
}

func scanCounselorCasesWithCap(rows *sql.Rows, initialCap int) ([]Case, error) {
	return scanCaseRows(rows, true, initialCap)
}

func scanCaseRows(rows *sql.Rows, withAssignedName bool, initialCap int) ([]Case, error) {
	if initialCap < 0 {
		initialCap = 0
	}
	cases := make([]Case, 0, initialCap)
	var found Case
	var isWitness int
	var imminentDanger int
	var repeated int
	var sleepOrFear int
	var escalated int
	var flagged int
	var hasSensitiveMedia int
	var assignedTo sql.NullString
	var assignedToName sql.NullString
	var closedAt sql.NullString

	var dest [25]any
	var destSlice []any
	if withAssignedName {
		dest = [25]any{
			&found.ID,
			&found.CaseCode,
			&found.SchoolID,
			&found.ReporterID,
			&found.ReporterAnonCode,
			&isWitness,
			&found.Category,
			&imminentDanger,
			&repeated,
			&sleepOrFear,
			&found.Lane,
			&found.Status,
			&assignedTo,
			&assignedToName,
			&escalated,
			&found.Description,
			&found.IncidentLocation,
			&found.OccurredAt,
			&found.SLADueAt,
			&found.ResolutionNote,
			&flagged,
			&hasSensitiveMedia,
			&found.CreatedAt,
			&found.UpdatedAt,
			&closedAt,
		}
		destSlice = dest[:25]
	} else {
		dest = [25]any{
			&found.ID,
			&found.CaseCode,
			&found.SchoolID,
			&found.ReporterID,
			&found.ReporterAnonCode,
			&isWitness,
			&found.Category,
			&imminentDanger,
			&repeated,
			&sleepOrFear,
			&found.Lane,
			&found.Status,
			&assignedTo,
			&escalated,
			&found.Description,
			&found.IncidentLocation,
			&found.OccurredAt,
			&found.SLADueAt,
			&found.ResolutionNote,
			&flagged,
			&hasSensitiveMedia,
			&found.CreatedAt,
			&found.UpdatedAt,
			&closedAt,
		}
		destSlice = dest[:24]
	}

	for rows.Next() {
		found = Case{}
		assignedTo = sql.NullString{}
		assignedToName = sql.NullString{}
		closedAt = sql.NullString{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		found.IsWitness = isWitness == 1
		found.ImminentDanger = imminentDanger == 1
		found.Repeated = repeated == 1
		found.SleepOrSchoolFear = sleepOrFear == 1
		found.EscalatedToSchool = escalated == 1
		found.FlaggedUnreliable = flagged == 1
		found.HasSensitiveMedia = hasSensitiveMedia == 1
		if assignedTo.Valid {
			found.AssignedTo = assignedTo.String
			if withAssignedName && assignedToName.Valid {
				found.AssignedToName = assignedToName.String
			}
		}
		if closedAt.Valid {
			found.ClosedAt = closedAt.String
		}
		cases = append(cases, found)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cases, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCaseRow(scanner rowScanner) (Case, error) {
	return scanCaseWithAssignee(scanner, false)
}

func scanCounselorCaseRow(scanner rowScanner) (Case, error) {
	return scanCaseWithAssignee(scanner, true)
}

func scanCaseWithAssignee(scanner rowScanner, withAssignedName bool) (Case, error) {
	var found Case
	var isWitness int
	var imminentDanger int
	var repeated int
	var sleepOrFear int
	var escalated int
	var flagged int
	var hasSensitiveMedia int
	var assignedTo sql.NullString
	var assignedToName sql.NullString
	var closedAt sql.NullString

	var err error
	if withAssignedName {
		err = scanner.Scan(
			&found.ID,
			&found.CaseCode,
			&found.SchoolID,
			&found.ReporterID,
			&found.ReporterAnonCode,
			&isWitness,
			&found.Category,
			&imminentDanger,
			&repeated,
			&sleepOrFear,
			&found.Lane,
			&found.Status,
			&assignedTo,
			&assignedToName,
			&escalated,
			&found.Description,
			&found.IncidentLocation,
			&found.OccurredAt,
			&found.SLADueAt,
			&found.ResolutionNote,
			&flagged,
			&hasSensitiveMedia,
			&found.CreatedAt,
			&found.UpdatedAt,
			&closedAt,
		)
	} else {
		err = scanner.Scan(
			&found.ID,
			&found.CaseCode,
			&found.SchoolID,
			&found.ReporterID,
			&found.ReporterAnonCode,
			&isWitness,
			&found.Category,
			&imminentDanger,
			&repeated,
			&sleepOrFear,
			&found.Lane,
			&found.Status,
			&assignedTo,
			&escalated,
			&found.Description,
			&found.IncidentLocation,
			&found.OccurredAt,
			&found.SLADueAt,
			&found.ResolutionNote,
			&flagged,
			&hasSensitiveMedia,
			&found.CreatedAt,
			&found.UpdatedAt,
			&closedAt,
		)
	}
	if err != nil {
		return Case{}, err
	}

	found.IsWitness = isWitness == 1
	found.ImminentDanger = imminentDanger == 1
	found.Repeated = repeated == 1
	found.SleepOrSchoolFear = sleepOrFear == 1
	found.EscalatedToSchool = escalated == 1
	found.FlaggedUnreliable = flagged == 1
	found.HasSensitiveMedia = hasSensitiveMedia == 1
	if assignedTo.Valid {
		found.AssignedTo = assignedTo.String
		if withAssignedName && assignedToName.Valid {
			found.AssignedToName = assignedToName.String
		}
	}
	if closedAt.Valid {
		found.ClosedAt = closedAt.String
	}
	return found, nil
}

func (s *Store) loadCaseMessagesSnapshot(ctx context.Context, snap *readSnapshot, caseID string) ([]CaseMessage, bool, error) {
	var stmt *sql.Stmt
	if snap.pinned != nil {
		stmt = snap.pinned.caseMessages
	} else {
		stmt = snap.tx.StmtContext(ctx, s.stmts.caseMessages)
		defer stmt.Close()
	}
	rows, err := stmt.QueryContext(
		ctx,
		caseID,
		maxCaseMessagesLimit+1,
	)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	messages := make([]CaseMessage, 0, 32)
	hasMore := false
	var msg CaseMessage
	dest := [6]any{
		&msg.ID,
		&msg.CaseID,
		&msg.SenderID,
		&msg.SenderRole,
		&msg.Body,
		&msg.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		msg = CaseMessage{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, false, err
		}
		if len(messages) == maxCaseMessagesLimit {
			hasMore = true
			continue
		}
		messages = append(messages, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	slices.Reverse(messages)
	return messages, hasMore, nil
}

func (s *Store) loadCaseAttachmentsSnapshot(ctx context.Context, snap *readSnapshot, caseID string) ([]CaseAttachment, error) {
	var stmt *sql.Stmt
	if snap.pinned != nil {
		stmt = snap.pinned.caseAttachments
	} else {
		stmt = snap.tx.StmtContext(ctx, s.stmts.caseAttachments)
		defer stmt.Close()
	}
	rows, err := stmt.QueryContext(
		ctx,
		caseID,
		maxCaseAttachmentsLimit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	attachments := make([]CaseAttachment, 0, 4)
	var att CaseAttachment
	var filePath sql.NullString
	var sensitiveInt int
	dest := [8]any{
		&att.ID,
		&att.CaseID,
		&att.SHA256Hash,
		&filePath,
		&att.MIMEType,
		&att.MetadataNote,
		&sensitiveInt,
		&att.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		att = CaseAttachment{}
		filePath = sql.NullString{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		att.SensitiveUnder18 = sensitiveInt == 1
		if filePath.Valid && !att.SensitiveUnder18 {
			att.FilePath = filePath.String
		}
		attachments = append(attachments, att)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return attachments, nil
}

func (s *Store) authorizeCaseActorConn(ctx context.Context, actor User, foundCase Case) error {
	switch actor.Role {
	case RoleStudent:
		if foundCase.ReporterID != actor.ID {
			return ErrForbidden
		}
		return nil
	case RoleCounselor:
		assigned, err := s.isCounselorAssignedConn(ctx, actor.ID, foundCase.SchoolID)
		if err != nil {
			return err
		}
		if !assigned {
			return ErrForbidden
		}
		return nil
	case RoleSchoolStaff:
		if strings.TrimSpace(actor.SchoolID) == "" || foundCase.SchoolID != actor.SchoolID || !foundCase.EscalatedToSchool {
			return ErrForbidden
		}
		return nil
	default:
		return ErrForbidden
	}
}

func (s *Store) isCounselorAssignedRead(ctx context.Context, counselorID, schoolID string) (bool, error) {
	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainCounselorAssign)
	var snapAssignEpoch uint64
	var snapAssignScoped uint64
	cacheKey := counselorSchoolKey{counselorID: counselorID, schoolID: schoolID}
	if cacheAllowed {
		snapAssignEpoch = s.globalAssignEpoch.Load()
		snapAssignScoped = s.readCache.counselorAssign.get(counselorID)
		if assigned, ok := s.readCache.getCounselorAssigned(cacheKey, extGen, snapAssignEpoch, snapAssignScoped); ok {
			return assigned, nil
		}
	}

	var exists int
	err := s.stmts.isCounselorAssigned.QueryRowContext(
		ctx,
		counselorID,
		schoolID,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		if cacheAllowed && s.canCommitScopedWrite(cacheDomainCounselorAssign, extGen, snapAssignEpoch, &s.globalAssignEpoch, counselorID, &s.readCache.counselorAssign, snapAssignScoped) {
			s.readCache.putCounselorAssigned(cacheKey, cachedCounselorAssignedEntry{
				extGen:       extGen,
				assignEpoch:  snapAssignEpoch,
				assignScoped: snapAssignScoped,
				value:        false,
			}, func() bool {
				return s.canCommitScopedWriteLocked(cacheDomainCounselorAssign, extGen, snapAssignEpoch, &s.globalAssignEpoch, counselorID, &s.readCache.counselorAssign, snapAssignScoped)
			})
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if cacheAllowed && s.canCommitScopedWrite(cacheDomainCounselorAssign, extGen, snapAssignEpoch, &s.globalAssignEpoch, counselorID, &s.readCache.counselorAssign, snapAssignScoped) {
		s.readCache.putCounselorAssigned(cacheKey, cachedCounselorAssignedEntry{
			extGen:       extGen,
			assignEpoch:  snapAssignEpoch,
			assignScoped: snapAssignScoped,
			value:        true,
		}, func() bool {
			return s.canCommitScopedWriteLocked(cacheDomainCounselorAssign, extGen, snapAssignEpoch, &s.globalAssignEpoch, counselorID, &s.readCache.counselorAssign, snapAssignScoped)
		})
	}
	return true, nil
}

func (s *Store) isCounselorAssignedSnapshot(ctx context.Context, snap *readSnapshot, counselorID, schoolID string) (bool, error) {
	var stmt *sql.Stmt
	if snap.pinned != nil {
		stmt = snap.pinned.isCounselorAssigned
	} else {
		stmt = snap.tx.StmtContext(ctx, s.stmts.isCounselorAssigned)
		defer stmt.Close()
	}
	var exists int
	err := stmt.QueryRowContext(
		ctx,
		counselorID,
		schoolID,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) isCounselorAssignedConn(ctx context.Context, counselorID, schoolID string) (bool, error) {
	canCache := s.dbPath != "" && s.writeSawNoExternalChange.Load() && (s.localWritingMask.Load()&uint32(cacheDomainCounselorAssign)) == 0
	var extGen, assignEpoch, assignScoped uint64
	var key counselorSchoolKey
	if canCache && s.readCache != nil {
		extGen = s.externalGen.Load()
		assignEpoch = s.globalAssignEpoch.Load()
		assignScoped = s.readCache.counselorAssign.get(counselorID)
		key = counselorSchoolKey{counselorID: counselorID, schoolID: schoolID}
		if assigned, ok := s.readCache.getCounselorAssigned(key, extGen, assignEpoch, assignScoped); ok {
			return assigned, nil
		}
	}
	var exists int
	err := s.stmts.isCounselorAssignedTx.QueryRowContext(
		ctx,
		counselorID,
		schoolID,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		if canCache && s.readCache != nil {
			s.readCache.putCounselorAssigned(key, cachedCounselorAssignedEntry{
				extGen:       extGen,
				assignEpoch:  assignEpoch,
				assignScoped: assignScoped,
				value:        false,
			}, nil)
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if canCache && s.readCache != nil {
		s.readCache.putCounselorAssigned(key, cachedCounselorAssignedEntry{
			extGen:       extGen,
			assignEpoch:  assignEpoch,
			assignScoped: assignScoped,
			value:        true,
		}, nil)
	}
	return true, nil
}

func (s *Store) resolveSchoolCounselorConn(ctx context.Context, counselorID, schoolID string) (string, bool, error) {
	var displayName string
	err := s.stmts.resolveSchoolCounselorTx.QueryRowContext(
		ctx,
		counselorID,
		RoleCounselor,
		UserStatusActive,
		schoolID,
	).Scan(&displayName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return displayName, true, nil
}

func (s *Store) loadSchoolSLAConn(ctx context.Context, schoolID string) (int, int, error) {
	canCache := s.dbPath != "" && s.writeSawNoExternalChange.Load() && (s.localWritingMask.Load()&uint32(cacheDomainSchool)) == 0
	var extGen, schoolGen uint64
	if canCache && s.readCache != nil {
		extGen = s.externalGen.Load()
		schoolGen = s.schoolGen.Load()
		if orangeMins, yellowMins, ok := s.readCache.getSchoolSLA(schoolID, extGen, schoolGen); ok {
			return orangeMins, yellowMins, nil
		}
	}
	var orangeMins int
	var yellowMins int
	err := s.stmts.schoolSLA.QueryRowContext(
		ctx,
		schoolID,
	).Scan(&orangeMins, &yellowMins)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrValidation
	}
	if err != nil {
		return 0, 0, err
	}
	if orangeMins <= 0 {
		orangeMins = 240
	}
	if yellowMins <= 0 {
		yellowMins = 1440
	}
	if canCache && s.readCache != nil {
		s.readCache.putSchoolSLA(schoolID, extGen, schoolGen, orangeMins, yellowMins, nil)
	}
	return orangeMins, yellowMins, nil
}

func (s *Store) ensureUserAnonCodeConn(ctx context.Context, conn *sql.Conn, userID, cachedAnonCode string) (string, error) {
	if trimmed := strings.TrimSpace(cachedAnonCode); trimmed != "" {
		return trimmed, nil
	}

	var stored sql.NullString
	var scanErr error
	if s.stmts != nil && s.stmts.userAnonCodeByIDTx != nil {
		scanErr = s.stmts.userAnonCodeByIDTx.QueryRowContext(ctx, userID).Scan(&stored)
	} else {
		scanErr = conn.QueryRowContext(ctx, `SELECT anon_code FROM users WHERE id = ?`, userID).Scan(&stored)
	}
	if scanErr != nil {
		return "", scanErr
	}
	if stored.Valid && strings.TrimSpace(stored.String) != "" {
		return strings.TrimSpace(stored.String), nil
	}

	generated, err := s.allocateUniqueAnonCodeConn(ctx)
	if err != nil {
		return "", err
	}
	if s.stmts != nil && s.stmts.updateUserAnonCodeTx != nil {
		_, err = s.stmts.updateUserAnonCodeTx.ExecContext(ctx, generated, userID)
	} else {
		_, err = conn.ExecContext(ctx, `UPDATE users SET anon_code = ? WHERE id = ?`, generated, userID)
	}
	if err != nil {
		return "", err
	}
	return generated, nil
}

func (s *Store) generateUniqueCaseCodeConn(ctx context.Context) (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		code, err := randomBase32Code(anonCodePrefix, caseCodeSuffixLength)
		if err != nil {
			return "", err
		}
		var clash int
		err = s.stmts.caseCodeExists.QueryRowContext(ctx, code).Scan(&clash)
		if errors.Is(err, sql.ErrNoRows) {
			return code, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("failed to generate unique case_code")
}

func computeSLADueAt(now time.Time, lane string, orangeMins, yellowMins int) string {
	switch lane {
	case LaneRed:
		return FormatTime(now.Add(redSLAMinutes * time.Minute))
	case LaneOrange:
		return FormatTime(now.Add(time.Duration(orangeMins) * time.Minute))
	case LaneYellow:
		return FormatTime(now.Add(time.Duration(yellowMins) * time.Minute))
	default:
		return ""
	}
}

func isValidCaseStatus(status string) bool {
	_, ok := allowedCaseTransitions[status]
	return ok
}

func isValidSHA256Hex(raw string) bool {
	if len(raw) != 64 {
		return false
	}
	for index := 0; index < len(raw); index++ {
		ch := raw[index]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

var (
	vnLocation       = loadVietnamLocation()
	heatmapTZLayouts = [3]string{
		timeLayout,
		time.RFC3339Nano,
		time.RFC3339,
	}
	heatmapLocalLayouts = [6]string{
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
)

func loadVietnamLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil || loc == nil {
		return time.FixedZone("Asia/Ho_Chi_Minh", 7*3600)
	}
	return loc
}

func hasISODatePrefix(s string) bool {
	return len(s) >= 10 &&
		s[4] == '-' && s[7] == '-' &&
		s[0] >= '0' && s[0] <= '9' &&
		s[1] >= '0' && s[1] <= '9' &&
		s[2] >= '0' && s[2] <= '9' &&
		s[3] >= '0' && s[3] <= '9' &&
		s[5] >= '0' && s[5] <= '9' &&
		s[6] >= '0' && s[6] <= '9' &&
		s[8] >= '0' && s[8] <= '9' &&
		s[9] >= '0' && s[9] <= '9'
}

func classifyTimeBucket(occurredAt string) string {
	trimmed := strings.TrimSpace(occurredAt)
	if trimmed == "" {
		return "unknown"
	}

	if hour, ok := tryExtractISOHourVN(trimmed); ok {
		return hourToTimeBucket(hour)
	}

	if hasISODatePrefix(trimmed) {
		for _, layout := range heatmapTZLayouts {
			if parsed, err := time.Parse(layout, trimmed); err == nil {
				return hourToTimeBucket(parsed.In(vnLocation).Hour())
			}
		}

		for _, layout := range heatmapLocalLayouts {
			if parsed, err := time.ParseInLocation(layout, trimmed, vnLocation); err == nil {
				return hourToTimeBucket(parsed.Hour())
			}
		}
	}

	if bucket, ok := tryParseVietnameseTimeBucket(trimmed); ok {
		return bucket
	}
	return "unknown"
}

func parseTwoDigits(s string, offset int) (int, bool) {
	if offset+2 > len(s) {
		return 0, false
	}
	d1, d2 := s[offset], s[offset+1]
	if d1 < '0' || d1 > '9' || d2 < '0' || d2 > '9' {
		return 0, false
	}
	return int(d1-'0')*10 + int(d2-'0'), true
}

func parseFourDigits(s string, offset int) (int, bool) {
	hi, ok1 := parseTwoDigits(s, offset)
	lo, ok2 := parseTwoDigits(s, offset+2)
	if !ok1 || !ok2 {
		return 0, false
	}
	return hi*100 + lo, true
}

func daysInCalendarMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if (year%4 == 0 && year%100 != 0) || year%400 == 0 {
			return 29
		}
		return 28
	default:
		return 0
	}
}

func tryExtractISOHourVN(s string) (int, bool) {
	if len(s) < 16 {
		return 0, false
	}
	if s[4] != '-' || s[7] != '-' || s[13] != ':' {
		return 0, false
	}
	if s[10] != 'T' && s[10] != 't' && s[10] != ' ' {
		return 0, false
	}

	year, ok := parseFourDigits(s, 0)
	if !ok {
		return 0, false
	}
	month, ok := parseTwoDigits(s, 5)
	if !ok || month < 1 || month > 12 {
		return 0, false
	}
	day, ok := parseTwoDigits(s, 8)
	if !ok || day < 1 || day > daysInCalendarMonth(year, month) {
		return 0, false
	}
	hour, ok := parseTwoDigits(s, 11)
	if !ok || hour > 23 {
		return 0, false
	}
	minute, ok := parseTwoDigits(s, 14)
	if !ok || minute > 59 {
		return 0, false
	}

	pos := 16
	if pos < len(s) && s[pos] == ':' {
		sec, secOK := parseTwoDigits(s, pos+1)
		if !secOK || sec > 59 {
			return 0, false
		}
		pos += 3
		if pos < len(s) && s[pos] == '.' {
			pos++
			fracStart := pos
			for pos < len(s) && s[pos] >= '0' && s[pos] <= '9' {
				pos++
			}
			if pos == fracStart {
				return 0, false
			}
		}
	}

	if pos == len(s) {
		return hour, true
	}
	if pos+1 == len(s) && (s[pos] == 'Z' || s[pos] == 'z') {
		return (hour + 7) % 24, true
	}
	if pos+6 == len(s) && (s[pos] == '+' || s[pos] == '-') && s[pos+3] == ':' {
		offH, okH := parseTwoDigits(s, pos+1)
		offM, okM := parseTwoDigits(s, pos+4)
		if !okH || !okM || offH > 23 || offM > 59 {
			return 0, false
		}
		signedOffMins := offH*60 + offM
		if s[pos] == '-' {
			signedOffMins = -signedOffMins
		}
		vnTotalMins := (hour*60 + minute - signedOffMins + 7*60) % 1440
		if vnTotalMins < 0 {
			vnTotalMins += 1440
		}
		return vnTotalMins / 60, true
	}
	return 0, false
}

func tryParseVietnameseTimeBucket(raw string) (string, bool) {
	var resultBucket string
	var matched bool
	safety.WithTokenViews(raw, func(views safety.TokenViews) {
		if len(views.Stripped) == 0 {
			return
		}

		hasSang := false
		hasTrua := false
		hasChieu := false
		hasToi := false
		hasDem := false
		hasAM := false
		hasPM := false

		for idx, tok := range views.Stripped {
			acc := ""
			if idx < len(views.Accented) {
				acc = views.Accented[idx]
			}
			switch tok {
			case "am":
				hasAM = true
			case "pm":
				hasPM = true
			case "trua":
				hasTrua = true
			case "chieu":
				hasChieu = true
			case "khuya":
				hasDem = true
			case "sang":
				if idx > 0 && views.Stripped[idx-1] == "rang" {
					hasDem = true
				} else if acc == "sáng" || hasTimeContextNeighbor(views.Stripped, idx) {
					hasSang = true
				}
			case "toi":
				if acc == "tối" || hasTimeContextNeighbor(views.Stripped, idx) {
					hasToi = true
				}
			case "dem":
				if acc == "đêm" || hasTimeContextNeighbor(views.Stripped, idx) {
					hasDem = true
				}
			case "tan":
				if idx+1 < len(views.Stripped) && (views.Stripped[idx+1] == "hoc" || views.Stripped[idx+1] == "truong") {
					hasChieu = true
				}
			case "ra":
				if idx+1 < len(views.Stripped) && views.Stripped[idx+1] == "choi" {
					hasSang = true
				}
			case "dau":
				if idx+1 < len(views.Stripped) && views.Stripped[idx+1] == "gio" {
					hasSang = true
				}
			case "cuoi":
				if idx+1 < len(views.Stripped) && views.Stripped[idx+1] == "gio" {
					hasChieu = true
				}
			case "gio", "luc":
				if idx+1 < len(views.Stripped) && views.Stripped[idx+1] == "ve" {
					hasChieu = true
				}
			case "tiet":
				if idx+1 < len(views.Stripped) && len(views.Stripped[idx+1]) == 1 && views.Stripped[idx+1][0] >= '1' && views.Stripped[idx+1][0] <= '5' {
					hasSang = true
				}
			default:
				if len(tok) > 2 && tok[0] >= '0' && tok[0] <= '9' {
					if strings.HasSuffix(tok, "pm") {
						hasPM = true
					} else if strings.HasSuffix(tok, "am") {
						hasAM = true
					}
				}
			}
		}

		if hour, ok := extractExplicitVietnameseHour(raw, views.Stripped); ok {
			switch {
			case (hasChieu || hasPM) && hour >= 1 && hour <= 11:
				hour += 12
			case hasTrua && hour >= 1 && hour <= 3:
				hour += 12
			case hasToi:
				if hour >= 5 && hour <= 11 {
					hour += 12
				} else if hour == 12 {
					hour = 0
				}
			case hasDem:
				if hour >= 8 && hour <= 11 {
					hour += 12
				} else if hour == 12 {
					hour = 0
				}
			case (hasSang || hasAM) && hour == 12:
				hour = 0
			}
			resultBucket = hourToTimeBucket(hour)
			matched = true
			return
		}

		switch {
		case hasDem:
			resultBucket = "22-06"
			matched = true
		case hasToi:
			resultBucket = "18-22"
			matched = true
		case hasChieu || hasTrua:
			resultBucket = "12-18"
			matched = true
		case hasSang:
			resultBucket = "06-12"
			matched = true
		}
	})
	return resultBucket, matched
}

func hasTimeContextNeighbor(tokens []string, idx int) bool {
	if idx > 0 {
		prev := tokens[idx-1]
		switch prev {
		case "buoi", "ban", "nua", "gio", "ra", "choi":
			return true
		}
		if len(prev) > 0 && prev[0] >= '0' && prev[0] <= '9' {
			return true
		}
	}
	if idx+1 < len(tokens) {
		switch tokens[idx+1] {
		case "nay", "qua", "hom", "som", "muon":
			return true
		}
	}
	return false
}

func extractExplicitVietnameseHour(raw string, stripped []string) (int, bool) {
	for idx := 0; idx < len(raw); idx++ {
		if raw[idx] < '0' || raw[idx] > '9' {
			continue
		}
		if idx > 0 {
			prevRune, _ := utf8.DecodeLastRuneInString(raw[:idx])
			if unicode.IsDigit(prevRune) || unicode.IsLetter(prevRune) {
				continue
			}
		}
		end := idx
		for end < len(raw) && raw[end] >= '0' && raw[end] <= '9' {
			end++
		}
		if end-idx > 2 || end >= len(raw) {
			continue
		}
		hour := 0
		for pos := idx; pos < end; pos++ {
			hour = hour*10 + int(raw[pos]-'0')
		}
		if hour > 23 {
			continue
		}
		sep := raw[end]
		if sep == ':' {
			minute, ok := parseTwoDigits(raw, end+1)
			if ok && minute <= 59 {
				after := end + 3
				if after >= len(raw) || raw[after] < '0' || raw[after] > '9' {
					return hour, true
				}
			}
		} else if sep == 'h' || sep == 'H' || sep == 'g' || sep == 'G' {
			after := end + 1
			nextIsLetter := false
			if after < len(raw) {
				nextRune, _ := utf8.DecodeRuneInString(raw[after:])
				nextIsLetter = unicode.IsLetter(nextRune)
			}
			if !nextIsLetter {
				if after < len(raw) && raw[after] >= '0' && raw[after] <= '9' {
					minEnd := after
					for minEnd < len(raw) && raw[minEnd] >= '0' && raw[minEnd] <= '9' {
						minEnd++
					}
					if minEnd-after <= 2 {
						minute := 0
						for pos := after; pos < minEnd; pos++ {
							minute = minute*10 + int(raw[pos]-'0')
						}
						if minute <= 59 {
							return hour, true
						}
					}
				} else if !isPrecededByNonTimeUnit(raw[:idx]) || hasFollowingTimeQualifier(raw[after:]) {
					return hour, true
				}
			}
		}
	}

	for idx := 0; idx < len(stripped); idx++ {
		tok := stripped[idx]
		if len(tok) >= 3 && len(tok) <= 4 && (strings.HasSuffix(tok, "am") || strings.HasSuffix(tok, "pm")) {
			if hour, ok := parseSmallHour(tok[:len(tok)-2], 1, 12); ok {
				return hour, true
			}
		}
		if idx+1 < len(stripped) {
			next := stripped[idx+1]
			if next == "gio" {
				if hour, ok := parseSmallHour(tok, 0, 23); ok {
					return hour, true
				}
			} else if next == "am" || next == "pm" {
				if hour, ok := parseSmallHour(tok, 1, 12); ok {
					return hour, true
				}
			}
		}
	}
	return 0, false
}

func isPrecededByNonTimeUnit(prefix string) bool {
	end := len(prefix)
	for end > 0 {
		r, size := utf8.DecodeLastRuneInString(prefix[:end])
		if !unicode.IsSpace(r) {
			break
		}
		end -= size
	}
	if end == 0 {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(prefix[:end])
	if !unicode.IsLetter(lastRune) && !unicode.Is(unicode.Mn, lastRune) {
		return false
	}
	start := end
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(prefix[:start])
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r) {
			break
		}
		start -= size
	}
	var stack [32]byte
	buf := stack[:0]
	for _, r := range prefix[start:end] {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		stripped := safety.StripVietnameseRune(r)
		if stripped == 0 || len(buf)+utf8.RuneLen(stripped) > len(stack) {
			return false
		}
		buf = utf8.AppendRune(buf, stripped)
	}
	switch string(buf) {
	case "lop", "phong", "khoi", "toa", "day", "tang", "nhom", "so", "ma", "xe", "khu", "can", "lo":
		return true
	default:
		return false
	}
}

func hasFollowingTimeQualifier(suffix string) bool {
	start := 0
	for start < len(suffix) {
		r, size := utf8.DecodeRuneInString(suffix[start:])
		if !unicode.IsSpace(r) {
			break
		}
		start += size
	}
	if start >= len(suffix) {
		return false
	}
	firstRune, _ := utf8.DecodeRuneInString(suffix[start:])
	if !unicode.IsLetter(firstRune) {
		return false
	}
	end := start
	for end < len(suffix) {
		r, size := utf8.DecodeRuneInString(suffix[end:])
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r) {
			break
		}
		end += size
	}
	var stack [32]byte
	buf := stack[:0]
	for _, r := range suffix[start:end] {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		stripped := safety.StripVietnameseRune(r)
		if stripped == 0 || len(buf)+utf8.RuneLen(stripped) > len(stack) {
			return false
		}
		buf = utf8.AppendRune(buf, stripped)
	}
	switch string(buf) {
	case "sang", "trua", "chieu", "toi", "dem", "khuya", "am", "pm", "ruoi", "kem", "phut", "hon", "dung":
		return true
	default:
		return false
	}
}

func parseSmallHour(raw string, minHour, maxHour int) (int, bool) {
	if len(raw) < 1 || len(raw) > 2 {
		return 0, false
	}
	hour := 0
	for pos := 0; pos < len(raw); pos++ {
		ch := raw[pos]
		if ch < '0' || ch > '9' {
			return 0, false
		}
		hour = hour*10 + int(ch-'0')
	}
	if hour < minHour || hour > maxHour {
		return 0, false
	}
	return hour, true
}

func hourToTimeBucket(hour int) string {
	switch {
	case hour >= 6 && hour < 12:
		return "06-12"
	case hour >= 12 && hour < 18:
		return "12-18"
	case hour >= 18 && hour < 22:
		return "18-22"
	default:
		return "22-06"
	}
}

var heatmapTimeBucketKeys = [5]string{"06-12", "12-18", "18-22", "22-06", "unknown"}

var heatmapCategoryKeys = [7]string{
	CategoryPhysicalAssault,
	CategoryCyberbullying,
	CategorySensitiveMedia,
	CategoryIsolation,
	CategoryWitness,
	CategorySelfHarm,
	CategoryOther,
}

func timeBucketIndexFromHour(hour int) int {
	switch {
	case hour >= 6 && hour < 12:
		return 0
	case hour >= 12 && hour < 18:
		return 1
	case hour >= 18 && hour < 22:
		return 2
	default:
		return 3
	}
}

func timeBucketIndexFromLabel(label string) int {
	switch label {
	case "06-12":
		return 0
	case "12-18":
		return 1
	case "18-22":
		return 2
	case "22-06":
		return 3
	default:
		return 4
	}
}

func knownCategoryIndex(category string) int {
	switch category {
	case CategoryPhysicalAssault:
		return 0
	case CategoryCyberbullying:
		return 1
	case CategorySensitiveMedia:
		return 2
	case CategoryIsolation:
		return 3
	case CategoryWitness:
		return 4
	case CategorySelfHarm:
		return 5
	case CategoryOther:
		return 6
	default:
		return -1
	}
}

type heatmapBucketStats struct {
	count           int
	uniqueReporters uint8
	seenReporters   [HeatmapMinBucketSize]uint32
	displayLabel    string
	displayRichness uint8
	displayCount    int
	variantCounts   map[string]int
}

func addHeatmapBucket(buckets map[string]*heatmapBucketStats, key string, reporterIdx uint32) {
	entry, ok := buckets[key]
	if !ok {
		entry = &heatmapBucketStats{displayLabel: key}
		buckets[key] = entry
	}
	recordHeatmapReporter(entry, reporterIdx)
}

func addHeatmapLocationBucketWithRichness(buckets map[string]*heatmapBucketStats, canonicalKey, displayLabel string, richness uint8, reporterIdx uint32) *heatmapBucketStats {
	entry, ok := buckets[canonicalKey]
	if !ok {
		entry = &heatmapBucketStats{
			displayLabel:    displayLabel,
			displayRichness: richness,
			displayCount:    1,
		}
		buckets[canonicalKey] = entry
		recordHeatmapReporter(entry, reporterIdx)
		return entry
	}
	updateHeatmapLocationBucketWithRichness(entry, displayLabel, richness, reporterIdx)
	return entry
}

func updateHeatmapLocationBucketWithRichness(entry *heatmapBucketStats, displayLabel string, candRichness uint8, reporterIdx uint32) {
	recordHeatmapReporter(entry, reporterIdx)
	if displayLabel == entry.displayLabel {
		entry.displayCount++
		if entry.variantCounts != nil {
			entry.variantCounts[displayLabel] = entry.displayCount
		}
		return
	}

	if entry.variantCounts == nil {
		entry.variantCounts = map[string]int{entry.displayLabel: entry.displayCount}
	}
	candCount := entry.variantCounts[displayLabel] + 1
	entry.variantCounts[displayLabel] = candCount

	if candRichness > entry.displayRichness ||
		(candRichness == entry.displayRichness && (candCount > entry.displayCount ||
			(candCount == entry.displayCount && displayLabel < entry.displayLabel))) {
		entry.displayLabel = displayLabel
		entry.displayRichness = candRichness
		entry.displayCount = candCount
	}
}

func recordHeatmapReporter(entry *heatmapBucketStats, reporterIdx uint32) {
	entry.count++
	if int(entry.uniqueReporters) < len(entry.seenReporters) {
		for idx := uint8(0); idx < entry.uniqueReporters; idx++ {
			if entry.seenReporters[idx] == reporterIdx {
				return
			}
		}
		entry.seenReporters[entry.uniqueReporters] = reporterIdx
		entry.uniqueReporters++
	}
}

func locationDisplayRichness(label string) uint8 {
	var score uint8
	firstChecked := false
	hasNonASCII := false
	for _, r := range label {
		if !firstChecked && unicode.IsLetter(r) {
			firstChecked = true
			if unicode.IsUpper(r) {
				score++
			}
		}
		if r >= utf8.RuneSelf {
			hasNonASCII = true
		}
	}
	if hasNonASCII {
		score += 2
	}
	if !startsWithLocationPreposition(label) {
		score++
	}
	return score
}

func startsWithLocationPreposition(label string) bool {
	var firstBuf [8]byte
	var secondBuf [8]byte
	firstLen := 0
	secondLen := 0
	firstOverflow := false
	secondOverflow := false
	wordCount := 0
	inWord := false

	for _, r := range label {
		if r >= 0x2000 {
			tokens := safety.TokenizeStripped(label)
			if len(tokens) < 2 {
				return false
			}
			switch tokens[0] {
			case "o", "tai", "tren", "trong", "ngoai", "gan", "truoc", "sau", "ben", "phia":
				return true
			case "khu":
				return len(tokens) >= 3 && tokens[1] == "vuc"
			default:
				return false
			}
		}
		var ch byte
		isWordChar := false
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				ch = byte(r + ('a' - 'A'))
				isWordChar = true
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				ch = byte(r)
				isWordChar = true
			}
		} else if unicode.Is(unicode.Mn, r) {
			continue
		} else {
			stripped := safety.StripVietnameseRune(r)
			if stripped < utf8.RuneSelf && ((stripped >= 'a' && stripped <= 'z') || (stripped >= '0' && stripped <= '9')) {
				ch = byte(stripped)
				isWordChar = true
			} else if unicode.IsLetter(stripped) || unicode.IsDigit(stripped) {
				isWordChar = true
			}
		}

		if isWordChar {
			if !inWord {
				inWord = true
				wordCount++
				if wordCount >= 3 {
					break
				}
			}
			if wordCount == 1 {
				if ch != 0 && firstLen < len(firstBuf) {
					firstBuf[firstLen] = ch
					firstLen++
				} else {
					firstOverflow = true
				}
			} else if wordCount == 2 {
				if ch != 0 && secondLen < len(secondBuf) {
					secondBuf[secondLen] = ch
					secondLen++
				} else {
					secondOverflow = true
				}
			}
		} else {
			inWord = false
		}
	}

	if wordCount < 2 || firstOverflow {
		return false
	}
	switch string(firstBuf[:firstLen]) {
	case "o", "tai", "tren", "trong", "ngoai", "gan", "truoc", "sau", "ben", "phia":
		return true
	case "khu":
		return wordCount >= 3 && !secondOverflow && string(secondBuf[:secondLen]) == "vuc"
	default:
		return false
	}
}

func suppressAndSortFixedBuckets(
	keys []string,
	fixed []heatmapBucketStats,
	extra map[string]*heatmapBucketStats,
	minReporters int,
) []HeatmapBucket {
	buckets := make([]HeatmapBucket, 0, len(fixed)+len(extra))
	for idx := range fixed {
		stats := &fixed[idx]
		if int(stats.uniqueReporters) < minReporters || stats.count < minReporters {
			continue
		}
		buckets = append(buckets, HeatmapBucket{Key: keys[idx], Count: stats.count})
	}
	for key, stats := range extra {
		if int(stats.uniqueReporters) < minReporters || stats.count < minReporters {
			continue
		}
		buckets = append(buckets, HeatmapBucket{Key: key, Count: stats.count})
	}
	slices.SortFunc(buckets, func(left, right HeatmapBucket) int {
		if left.Count != right.Count {
			return right.Count - left.Count
		}
		return strings.Compare(left.Key, right.Key)
	})
	return buckets
}

func suppressAndSortBuckets(statsByKey map[string]*heatmapBucketStats, minReporters int) []HeatmapBucket {
	buckets := make([]HeatmapBucket, 0, len(statsByKey))
	for key, stats := range statsByKey {
		if int(stats.uniqueReporters) < minReporters || stats.count < minReporters {
			continue
		}
		label := stats.displayLabel
		if label == "" {
			label = key
		}
		buckets = append(buckets, HeatmapBucket{Key: label, Count: stats.count})
	}
	slices.SortFunc(buckets, func(left, right HeatmapBucket) int {
		if left.Count != right.Count {
			return right.Count - left.Count
		}
		return strings.Compare(left.Key, right.Key)
	})
	return buckets
}

func ClampCaseListLimit(limit int) int {
	if limit <= 0 {
		return defaultCaseListLimit
	}
	if limit > maxCaseListLimit {
		return maxCaseListLimit
	}
	return limit
}

func (s *Store) countCaseAttachmentsRead(ctx context.Context, caseID string) (int, error) {
	var count int
	if err := s.stmts.caseAttachmentCount.QueryRowContext(ctx, caseID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) countCaseAttachmentsConn(ctx context.Context, caseID string) (int, error) {
	var count int
	if err := s.stmts.caseAttachmentCountTx.QueryRowContext(ctx, caseID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

var evidenceCopyBufPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 32*1024)
		return &buf
	},
}

func normalizeAttachmentFileNameForScan(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	hasCamelBoundary := false
	prevLower := false
	for _, r := range trimmed {
		if prevLower && unicode.IsUpper(r) {
			hasCamelBoundary = true
			break
		}
		prevLower = unicode.IsLower(r)
	}
	if !hasCamelBoundary {
		return trimmed
	}
	var builder strings.Builder
	builder.Grow(len(trimmed) + 8)
	prevLower = false
	for _, r := range trimmed {
		if prevLower && unicode.IsUpper(r) {
			builder.WriteByte(' ')
		}
		builder.WriteRune(r)
		prevLower = unicode.IsLower(r)
	}
	return builder.String()
}

func validateEvidencePathSegment(segment string, allowDotStage bool) bool {
	if segment == "" || segment == "." || segment == ".." {
		return false
	}
	if !allowDotStage && segment == ".stage" {
		return false
	}
	if strings.Contains(segment, "..") || strings.ContainsAny(segment, `/\`) || strings.IndexByte(segment, 0) >= 0 {
		return false
	}
	return true
}

func (s *Store) registerActiveStageFile(name string) {
	if s == nil || name == "" || !strings.HasPrefix(name, ".att-stage-") {
		return
	}
	s.evidenceDirMu.Lock()
	if s.activeStageFiles == nil {
		s.activeStageFiles = make(map[string]int, 8)
	}
	s.activeStageFiles[name]++
	s.evidenceDirMu.Unlock()
}

func (s *Store) unregisterActiveStageFile(name string) {
	if s == nil || name == "" || !strings.HasPrefix(name, ".att-stage-") {
		return
	}
	s.evidenceDirMu.Lock()
	if s.activeStageFiles != nil {
		if count := s.activeStageFiles[name]; count <= 1 {
			delete(s.activeStageFiles, name)
		} else {
			s.activeStageFiles[name] = count - 1
		}
	}
	s.evidenceDirMu.Unlock()
}

func (s *Store) isStageFileActiveLocked(name string) bool {
	if s == nil || s.activeStageFiles == nil {
		return false
	}
	return s.activeStageFiles[name] > 0
}

func (s *Store) stageAndPromoteEvidenceFile(realDataDir, caseID, attachmentID string, streamed *StreamedAttachmentContent, inlinePayload []byte) (string, string, error) {
	stageName, ownedStagePath, err := s.prepareEvidenceStageFile(realDataDir, streamed, inlinePayload)
	if err != nil {
		return "", "", err
	}
	if stageName == "" {
		return "", "", nil
	}
	defer s.unregisterActiveStageFile(stageName)

	stagedFilePath, stagedRelPath, err := s.promoteStagedEvidenceFile(realDataDir, caseID, attachmentID, stageName)
	if err != nil {
		if ownedStagePath != "" {
			_ = os.Remove(ownedStagePath)
		}
		return "", "", err
	}
	ownedStagePath = ""
	return stagedFilePath, stagedRelPath, nil
}

func (s *Store) prepareEvidenceStageFile(realDataDir string, streamed *StreamedAttachmentContent, inlinePayload []byte) (string, string, error) {
	if realDataDir == "" {
		return "", "", ErrValidation
	}
	hasTempPath := streamed != nil && streamed.TempPath != ""
	if !hasTempPath && len(inlinePayload) == 0 {
		return "", "", nil
	}

	dataRoot, err := os.OpenRoot(realDataDir)
	if err != nil {
		return "", "", err
	}
	defer dataRoot.Close()

	evidenceRoot, err := ensureRootDirNoSymlink(dataRoot, "evidence")
	if err != nil {
		return "", "", err
	}
	defer evidenceRoot.Close()

	stageRoot, err := ensureRootDirNoSymlink(evidenceRoot, ".stage")
	if err != nil {
		return "", "", err
	}
	defer stageRoot.Close()

	stageToken, tokErr := randomHex(12)
	if tokErr != nil {
		return "", "", tokErr
	}
	stageName := ".att-stage-" + stageToken
	stageDir := filepath.Join(realDataDir, "evidence", ".stage")
	ownedPath := filepath.Join(stageDir, stageName)

	s.registerActiveStageFile(stageName)
	stageSucceeded := false
	defer func() {
		if !stageSucceeded {
			s.unregisterActiveStageFile(stageName)
		}
	}()

	if hasTempPath {
		if srcRel, relErr := filepath.Rel(realDataDir, streamed.TempPath); relErr == nil &&
			validateEvidencePathSegment(srcRel, false) {
			if fi, statErr := dataRoot.Lstat(srcRel); statErr == nil && fi.Mode().IsRegular() {
				dstStageRel := filepath.Join("evidence", ".stage", stageName)
				if renameErr := dataRoot.Rename(srcRel, dstStageRel); renameErr == nil {
					now := time.Now()
					_ = stageRoot.Chtimes(stageName, now, now)
					streamed.TempPath = ""
					syncFile, openErr := stageRoot.OpenFile(stageName, os.O_RDWR, 0)
					if openErr != nil {
						_ = stageRoot.Remove(stageName)
						return "", "", openErr
					}
					chmodErr := syncFile.Chmod(0o600)
					syncErr := syncFile.Sync()
					closeErr := syncFile.Close()
					if chmodErr != nil {
						_ = stageRoot.Remove(stageName)
						return "", "", chmodErr
					}
					if syncErr != nil {
						_ = stageRoot.Remove(stageName)
						return "", "", syncErr
					}
					if closeErr != nil {
						_ = stageRoot.Remove(stageName)
						return "", "", closeErr
					}
					stageSucceeded = true
					return stageName, ownedPath, nil
				}
			}
		}

		srcFile, openErr := os.Open(streamed.TempPath)
		if openErr != nil {
			return "", "", openErr
		}
		defer srcFile.Close()

		stagedFile, createErr := stageRoot.OpenFile(stageName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if createErr != nil {
			return "", "", createErr
		}
		if chmodErr := stagedFile.Chmod(0o600); chmodErr != nil {
			_ = stagedFile.Close()
			_ = stageRoot.Remove(stageName)
			return "", "", chmodErr
		}
		bufPtr := evidenceCopyBufPool.Get().(*[]byte)
		_, copyErr := io.CopyBuffer(stagedFile, srcFile, *bufPtr)
		evidenceCopyBufPool.Put(bufPtr)
		if copyErr != nil {
			_ = stagedFile.Close()
			_ = stageRoot.Remove(stageName)
			return "", "", copyErr
		}
		if syncErr := stagedFile.Sync(); syncErr != nil {
			_ = stagedFile.Close()
			_ = stageRoot.Remove(stageName)
			return "", "", syncErr
		}
		if closeErr := stagedFile.Close(); closeErr != nil {
			_ = stageRoot.Remove(stageName)
			return "", "", closeErr
		}
		streamed.Cleanup()
		stageSucceeded = true
		return stageName, ownedPath, nil
	}

	stagedFile, createErr := stageRoot.OpenFile(stageName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if createErr != nil {
		return "", "", createErr
	}
	if chmodErr := stagedFile.Chmod(0o600); chmodErr != nil {
		_ = stagedFile.Close()
		_ = stageRoot.Remove(stageName)
		return "", "", chmodErr
	}
	if _, writeErr := stagedFile.Write(inlinePayload); writeErr != nil {
		_ = stagedFile.Close()
		_ = stageRoot.Remove(stageName)
		return "", "", writeErr
	}
	if syncErr := stagedFile.Sync(); syncErr != nil {
		_ = stagedFile.Close()
		_ = stageRoot.Remove(stageName)
		return "", "", syncErr
	}
	if closeErr := stagedFile.Close(); closeErr != nil {
		_ = stageRoot.Remove(stageName)
		return "", "", closeErr
	}
	stageSucceeded = true
	return stageName, ownedPath, nil
}

func (s *Store) promoteStagedEvidenceFile(realDataDir, caseID, attachmentID, stageName string) (string, string, error) {
	if realDataDir == "" ||
		!validateEvidencePathSegment(caseID, false) ||
		!validateEvidencePathSegment(attachmentID, false) ||
		!validateEvidencePathSegment(stageName, false) {
		return "", "", ErrValidation
	}

	s.evidenceDirMu.Lock()
	defer s.evidenceDirMu.Unlock()

	dataRoot, err := os.OpenRoot(realDataDir)
	if err != nil {
		return "", "", err
	}
	defer dataRoot.Close()

	evidenceRoot, err := ensureRootDirNoSymlink(dataRoot, "evidence")
	if err != nil {
		return "", "", err
	}
	defer evidenceRoot.Close()

	caseRoot, err := ensureRootDirNoSymlink(evidenceRoot, caseID)
	if err != nil {
		return "", "", err
	}
	defer caseRoot.Close()

	srcRel := filepath.Join(".stage", stageName)
	fi, statErr := evidenceRoot.Lstat(srcRel)
	if statErr != nil {
		return "", "", statErr
	}
	if !fi.Mode().IsRegular() {
		return "", "", ErrValidation
	}

	dstRel := filepath.Join(caseID, attachmentID)
	if renameErr := evidenceRoot.Rename(srcRel, dstRel); renameErr != nil {
		return "", "", renameErr
	}
	now := time.Now()
	_ = caseRoot.Chtimes(attachmentID, now, now)

	targetPath := filepath.Join(realDataDir, "evidence", caseID, attachmentID)
	relPath := filepath.ToSlash(filepath.Join("evidence", caseID, attachmentID))
	return targetPath, relPath, nil
}

func (s *Store) removeStagedEvidenceFile(realDataDir, caseID, attachmentID string) {
	if realDataDir == "" || caseID == "" || attachmentID == "" {
		return
	}
	s.evidenceDirMu.Lock()
	defer s.evidenceDirMu.Unlock()

	dataRoot, err := os.OpenRoot(realDataDir)
	if err != nil {
		return
	}
	defer dataRoot.Close()

	evidenceRoot, err := dataRoot.OpenRoot("evidence")
	if err != nil {
		return
	}
	defer evidenceRoot.Close()

	caseRoot, err := evidenceRoot.OpenRoot(caseID)
	if err != nil {
		return
	}
	defer caseRoot.Close()

	_ = caseRoot.Remove(attachmentID)
}

func (s *Store) removeCaseEvidenceFiles(realDataDir, caseID string, attachmentIDs []string) {
	if realDataDir == "" || caseID == "" || caseID == ".stage" ||
		strings.Contains(caseID, "..") || strings.ContainsAny(caseID, `/\`) {
		return
	}
	s.evidenceDirMu.Lock()
	defer s.evidenceDirMu.Unlock()

	dataRoot, err := os.OpenRoot(realDataDir)
	if err != nil {
		return
	}
	defer dataRoot.Close()

	evidenceRoot, err := dataRoot.OpenRoot("evidence")
	if err != nil {
		return
	}
	defer evidenceRoot.Close()

	caseRoot, err := evidenceRoot.OpenRoot(caseID)
	if err != nil {
		return
	}
	if dirFile, openErr := caseRoot.Open("."); openErr == nil {
		entries, _ := dirFile.ReadDir(-1)
		_ = dirFile.Close()
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
				continue
			}
			_ = caseRoot.Remove(name)
		}
	}
	for _, attachmentID := range attachmentIDs {
		if attachmentID == "" || strings.Contains(attachmentID, "..") || strings.ContainsAny(attachmentID, `/\`) {
			continue
		}
		_ = caseRoot.Remove(attachmentID)
	}
	_ = caseRoot.Close()
	_ = evidenceRoot.Remove(caseID)
}

func (s *Store) cleanStaleStageFilesInRoot(root *os.Root, cutoff time.Time) {
	dirFile, err := root.Open(".")
	if err != nil {
		return
	}
	entries, readErr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if readErr != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, ".att-stage-") {
			continue
		}
		info, statErr := root.Lstat(name)
		if statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		s.evidenceDirMu.Lock()
		if !s.isStageFileActiveLocked(name) {
			if recheck, recheckErr := root.Lstat(name); recheckErr == nil &&
				!recheck.IsDir() &&
				recheck.Mode()&os.ModeSymlink == 0 &&
				recheck.ModTime().Before(cutoff) {
				_ = root.Remove(name)
			}
		}
		s.evidenceDirMu.Unlock()
	}
}

func (s *Store) ReconcileOrphanedEvidence(ctx context.Context, minAge time.Duration) error {
	if s == nil {
		return nil
	}
	realDataDir := s.resolvedDataDir()
	if realDataDir == "" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	dataRoot, err := os.OpenRoot(realDataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer dataRoot.Close()

	cutoff := time.Now().Add(-minAge)
	if minAge > 0 {
		s.cleanStaleStageFilesInRoot(dataRoot, cutoff)
	}

	evidenceRoot, err := dataRoot.OpenRoot("evidence")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer evidenceRoot.Close()

	if minAge > 0 {
		if stageRoot, stageErr := evidenceRoot.OpenRoot(".stage"); stageErr == nil {
			s.cleanStaleStageFilesInRoot(stageRoot, cutoff)
			_ = stageRoot.Close()
		}
	}

	evDirFile, err := evidenceRoot.Open(".")
	if err != nil {
		return err
	}
	caseDirs, readErr := evDirFile.ReadDir(-1)
	_ = evDirFile.Close()
	if readErr != nil {
		return readErr
	}
	if len(caseDirs) == 0 {
		return nil
	}

	type evidenceRefKey struct {
		caseID       string
		attachmentID string
	}
	var candidateFiles []evidenceRefKey
	var candidateEmptyDirs []string

	for _, caseEntry := range caseDirs {
		caseID := caseEntry.Name()
		if !validateEvidencePathSegment(caseID, false) {
			continue
		}
		dirInfo, dirStatErr := evidenceRoot.Lstat(caseID)
		if dirStatErr != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
			continue
		}
		caseRoot, openCaseErr := evidenceRoot.OpenRoot(caseID)
		if openCaseErr != nil {
			continue
		}
		caseDirFile, openDotErr := caseRoot.Open(".")
		if openDotErr != nil {
			_ = caseRoot.Close()
			continue
		}
		attEntries, attReadErr := caseDirFile.ReadDir(-1)
		_ = caseDirFile.Close()
		if attReadErr != nil {
			_ = caseRoot.Close()
			continue
		}
		hasFreshEntry := false
		for _, attEntry := range attEntries {
			attID := attEntry.Name()
			if !validateEvidencePathSegment(attID, false) {
				continue
			}
			fileInfo, fileStatErr := caseRoot.Lstat(attID)
			if fileStatErr != nil || fileInfo.IsDir() || fileInfo.Mode()&os.ModeSymlink != 0 {
				hasFreshEntry = true
				continue
			}
			if minAge > 0 && !fileInfo.ModTime().Before(cutoff) {
				hasFreshEntry = true
				continue
			}
			candidateFiles = append(candidateFiles, evidenceRefKey{caseID: caseID, attachmentID: attID})
		}
		_ = caseRoot.Close()
		if !hasFreshEntry && (minAge <= 0 || dirInfo.ModTime().Before(cutoff)) {
			candidateEmptyDirs = append(candidateEmptyDirs, caseID)
		}
	}

	if len(candidateFiles) == 0 && len(candidateEmptyDirs) == 0 {
		return nil
	}

	const reconcileEvidenceBatchSize = 512

	referenced := make(map[evidenceRefKey]struct{}, len(candidateFiles))
	if len(candidateFiles) > 0 {
		batchCap := min(len(candidateFiles), reconcileEvidenceBatchSize)
		attIDs := make([]string, 0, batchCap)
		idsBuf := make([]byte, 0, batchCap*24+2)
		var key evidenceRefKey
		keyDest := [2]any{&key.caseID, &key.attachmentID}
		keyDestSlice := keyDest[:]
		for start := 0; start < len(candidateFiles); start += reconcileEvidenceBatchSize {
			end := min(start+reconcileEvidenceBatchSize, len(candidateFiles))
			attIDs = attIDs[:0]
			for _, cand := range candidateFiles[start:end] {
				attIDs = append(attIDs, cand.attachmentID)
			}
			idsBuf = appendJSONStringArray(idsBuf[:0], attIDs)
			var readRows *sql.Rows
			var readQueryErr error
			if s.stmts != nil && s.stmts.reconcileFilesRead != nil {
				readRows, readQueryErr = s.stmts.reconcileFilesRead.QueryContext(ctx, string(idsBuf))
			} else {
				readRows, readQueryErr = s.readerDB().QueryContext(ctx, reconcileFilesSQL, string(idsBuf))
			}
			if readQueryErr != nil {
				return readQueryErr
			}
			for readRows.Next() {
				if scanErr := readRows.Scan(keyDestSlice...); scanErr != nil {
					_ = readRows.Close()
					return scanErr
				}
				referenced[key] = struct{}{}
			}
			rowsErr := readRows.Err()
			_ = readRows.Close()
			if rowsErr != nil {
				return rowsErr
			}
		}
	}

	referencedCases := make(map[string]struct{}, len(candidateEmptyDirs))
	if len(candidateEmptyDirs) > 0 {
		batchCap := min(len(candidateEmptyDirs), reconcileEvidenceBatchSize)
		caseIDsBuf := make([]byte, 0, batchCap*24+2)
		var caseID string
		caseDest := [1]any{&caseID}
		caseDestSlice := caseDest[:]
		for start := 0; start < len(candidateEmptyDirs); start += reconcileEvidenceBatchSize {
			end := min(start+reconcileEvidenceBatchSize, len(candidateEmptyDirs))
			caseIDsBuf = appendJSONStringArray(caseIDsBuf[:0], candidateEmptyDirs[start:end])
			var readRows *sql.Rows
			var readQueryErr error
			if s.stmts != nil && s.stmts.reconcileDirsRead != nil {
				readRows, readQueryErr = s.stmts.reconcileDirsRead.QueryContext(ctx, string(caseIDsBuf))
			} else {
				readRows, readQueryErr = s.readerDB().QueryContext(ctx, reconcileDirsSQL, string(caseIDsBuf))
			}
			if readQueryErr != nil {
				return readQueryErr
			}
			for readRows.Next() {
				if scanErr := readRows.Scan(caseDestSlice...); scanErr != nil {
					_ = readRows.Close()
					return scanErr
				}
				referencedCases[caseID] = struct{}{}
			}
			rowsErr := readRows.Err()
			_ = readRows.Close()
			if rowsErr != nil {
				return rowsErr
			}
		}
	}

	unreferencedFiles := candidateFiles[:0]
	for _, cand := range candidateFiles {
		if _, ok := referenced[cand]; !ok {
			unreferencedFiles = append(unreferencedFiles, cand)
		}
	}
	unreferencedDirs := candidateEmptyDirs[:0]
	for _, caseID := range candidateEmptyDirs {
		if _, ok := referencedCases[caseID]; !ok {
			unreferencedDirs = append(unreferencedDirs, caseID)
		}
	}
	if len(unreferencedFiles) == 0 && len(unreferencedDirs) == 0 {
		return nil
	}

	confirmedOrphanFiles := make([]evidenceRefKey, 0, len(unreferencedFiles))
	confirmedOrphanDirs := make([]string, 0, len(unreferencedDirs))
	verifyErr := s.withWriteConn(ctx, 0, func(writeCtx context.Context, conn *sql.Conn) error {
		confirmedOrphanFiles = confirmedOrphanFiles[:0]
		confirmedOrphanDirs = confirmedOrphanDirs[:0]
		if len(unreferencedFiles) == 1 {
			cand := unreferencedFiles[0]
			var found int
			var queryErr error
			if s.stmts != nil && s.stmts.storedAttachmentExistsTx != nil {
				queryErr = s.stmts.storedAttachmentExistsTx.QueryRowContext(writeCtx, cand.caseID, cand.attachmentID).Scan(&found)
			} else {
				queryErr = conn.QueryRowContext(
					writeCtx,
					`SELECT 1 FROM case_attachments WHERE case_id = ? AND id = ? AND file_path IS NOT NULL AND file_path != '' LIMIT 1`,
					cand.caseID,
					cand.attachmentID,
				).Scan(&found)
			}
			if errors.Is(queryErr, sql.ErrNoRows) {
				confirmedOrphanFiles = append(confirmedOrphanFiles, cand)
			} else if queryErr != nil {
				return queryErr
			}
		} else if len(unreferencedFiles) > 1 {
			batchCap := min(len(unreferencedFiles), reconcileEvidenceBatchSize)
			attIDs := make([]string, 0, batchCap)
			idsBuf := make([]byte, 0, batchCap*24+2)
			present := make(map[evidenceRefKey]struct{}, len(unreferencedFiles))
			var key evidenceRefKey
			keyDest := [2]any{&key.caseID, &key.attachmentID}
			keyDestSlice := keyDest[:]
			for start := 0; start < len(unreferencedFiles); start += reconcileEvidenceBatchSize {
				end := min(start+reconcileEvidenceBatchSize, len(unreferencedFiles))
				attIDs = attIDs[:0]
				for _, cand := range unreferencedFiles[start:end] {
					attIDs = append(attIDs, cand.attachmentID)
				}
				idsBuf = appendJSONStringArray(idsBuf[:0], attIDs)
				var rows *sql.Rows
				var queryErr error
				if s.stmts != nil && s.stmts.reconcileFilesTx != nil {
					rows, queryErr = s.stmts.reconcileFilesTx.QueryContext(writeCtx, string(idsBuf))
				} else {
					rows, queryErr = conn.QueryContext(writeCtx, reconcileFilesSQL, string(idsBuf))
				}
				if queryErr != nil {
					return queryErr
				}
				for rows.Next() {
					if scanErr := rows.Scan(keyDestSlice...); scanErr != nil {
						_ = rows.Close()
						return scanErr
					}
					present[key] = struct{}{}
				}
				rowsErr := rows.Err()
				_ = rows.Close()
				if rowsErr != nil {
					return rowsErr
				}
			}
			for _, cand := range unreferencedFiles {
				if _, exists := present[cand]; !exists {
					confirmedOrphanFiles = append(confirmedOrphanFiles, cand)
				}
			}
		}
		if len(unreferencedDirs) == 1 {
			caseID := unreferencedDirs[0]
			var found int
			var queryErr error
			if s.stmts != nil && s.stmts.caseHasStoredAttachmentsTx != nil {
				queryErr = s.stmts.caseHasStoredAttachmentsTx.QueryRowContext(writeCtx, caseID).Scan(&found)
			} else {
				queryErr = conn.QueryRowContext(
					writeCtx,
					`SELECT 1 FROM case_attachments WHERE case_id = ? AND file_path IS NOT NULL AND file_path != '' LIMIT 1`,
					caseID,
				).Scan(&found)
			}
			if errors.Is(queryErr, sql.ErrNoRows) {
				confirmedOrphanDirs = append(confirmedOrphanDirs, caseID)
			} else if queryErr != nil {
				return queryErr
			}
		} else if len(unreferencedDirs) > 1 {
			batchCap := min(len(unreferencedDirs), reconcileEvidenceBatchSize)
			caseIDsBuf := make([]byte, 0, batchCap*24+2)
			presentCases := make(map[string]struct{}, len(unreferencedDirs))
			var caseID string
			caseDest := [1]any{&caseID}
			caseDestSlice := caseDest[:]
			for start := 0; start < len(unreferencedDirs); start += reconcileEvidenceBatchSize {
				end := min(start+reconcileEvidenceBatchSize, len(unreferencedDirs))
				caseIDsBuf = appendJSONStringArray(caseIDsBuf[:0], unreferencedDirs[start:end])
				var rows *sql.Rows
				var queryErr error
				if s.stmts != nil && s.stmts.reconcileDirsTx != nil {
					rows, queryErr = s.stmts.reconcileDirsTx.QueryContext(writeCtx, string(caseIDsBuf))
				} else {
					rows, queryErr = conn.QueryContext(writeCtx, reconcileDirsSQL, string(caseIDsBuf))
				}
				if queryErr != nil {
					return queryErr
				}
				for rows.Next() {
					if scanErr := rows.Scan(caseDestSlice...); scanErr != nil {
						_ = rows.Close()
						return scanErr
					}
					presentCases[caseID] = struct{}{}
				}
				rowsErr := rows.Err()
				_ = rows.Close()
				if rowsErr != nil {
					return rowsErr
				}
			}
			for _, caseID := range unreferencedDirs {
				if _, exists := presentCases[caseID]; !exists {
					confirmedOrphanDirs = append(confirmedOrphanDirs, caseID)
				}
			}
		}
		return errNoOpTx
	})
	if verifyErr != nil {
		return verifyErr
	}
	if len(confirmedOrphanFiles) == 0 && len(confirmedOrphanDirs) == 0 {
		return nil
	}

	removedInDir := make(map[string]bool, len(confirmedOrphanDirs))
	for start := 0; start < len(confirmedOrphanFiles); {
		caseID := confirmedOrphanFiles[start].caseID
		end := start + 1
		for end < len(confirmedOrphanFiles) && confirmedOrphanFiles[end].caseID == caseID {
			end++
		}
		s.evidenceDirMu.Lock()
		if caseRoot, openErr := evidenceRoot.OpenRoot(caseID); openErr == nil {
			for _, cand := range confirmedOrphanFiles[start:end] {
				fileInfo, fileStatErr := caseRoot.Lstat(cand.attachmentID)
				if fileStatErr != nil || fileInfo.IsDir() || fileInfo.Mode()&os.ModeSymlink != 0 {
					continue
				}
				if minAge > 0 && !fileInfo.ModTime().Before(cutoff) {
					continue
				}
				if removeErr := caseRoot.Remove(cand.attachmentID); removeErr == nil {
					removedInDir[caseID] = true
				}
			}
			_ = caseRoot.Close()
		}
		s.evidenceDirMu.Unlock()
		start = end
	}

	for _, caseID := range confirmedOrphanDirs {
		s.evidenceDirMu.Lock()
		dirInfo, dirStatErr := evidenceRoot.Lstat(caseID)
		if dirStatErr == nil && dirInfo.IsDir() && dirInfo.Mode()&os.ModeSymlink == 0 {
			if removedInDir[caseID] || minAge <= 0 || dirInfo.ModTime().Before(cutoff) {
				_ = evidenceRoot.Remove(caseID)
			}
		}
		s.evidenceDirMu.Unlock()
	}
	return nil
}

func ensureRootDirNoSymlink(parent *os.Root, name string) (*os.Root, error) {
	if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: symlink not allowed at %s", ErrValidation, name)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: expected directory at %s", ErrValidation, name)
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return child, nil
}

var allowedAttachmentMIMETypes = map[string]struct{}{
	"image/jpeg":               {},
	"image/png":                {},
	"image/webp":               {},
	"image/gif":                {},
	"image/heic":               {},
	"image/heif":               {},
	"video/mp4":                {},
	"video/quicktime":          {},
	"video/webm":               {},
	"video/x-m4v":              {},
	"audio/mpeg":               {},
	"audio/mp4":                {},
	"audio/wav":                {},
	"audio/webm":               {},
	"application/pdf":          {},
	"application/octet-stream": {},
	"text/plain":               {},
}

var allowedSniffedAttachmentMIMETypes = map[string]struct{}{
	"image/jpeg":      {},
	"image/png":       {},
	"image/webp":      {},
	"image/gif":       {},
	"image/heic":      {},
	"image/heif":      {},
	"video/mp4":       {},
	"video/quicktime": {},
	"video/webm":      {},
	"video/x-m4v":     {},
	"audio/mpeg":      {},
	"audio/mp4":       {},
	"audio/wav":       {},
	"audio/webm":      {},
	"application/pdf": {},
	"text/plain":      {},
}

var canonicalAttachmentMIMEAliases = map[string]string{
	"image/jpg":           "image/jpeg",
	"image/apng":          "image/png",
	"image/heic-sequence": "image/heic",
	"image/heif-sequence": "image/heif",
	"audio/x-m4a":         "audio/mp4",
}

func canonicalizeAttachmentMIME(normalized string) string {
	if mapped, ok := canonicalAttachmentMIMEAliases[normalized]; ok {
		return mapped
	}
	return normalized
}

func isCompatibleAttachmentMIME(claimed, detected string) bool {
	if claimed == "" || claimed == "application/octet-stream" || claimed == detected {
		return true
	}
	switch claimed {
	case "image/heic", "image/heif":
		return detected == "image/heic" || detected == "image/heif"
	case "video/quicktime", "video/mp4", "video/x-m4v":
		return detected == "video/quicktime" || detected == "video/mp4" || detected == "video/x-m4v"
	case "audio/mp4":
		return detected == "audio/mp4" || detected == "video/mp4"
	case "audio/webm", "video/webm":
		return detected == "audio/webm" || detected == "video/webm"
	default:
		return false
	}
}

func validateAttachmentContentMIME(content []byte) (string, error) {
	if len(content) == 0 {
		return "", nil
	}
	detected := mimetype.Detect(content)
	if detected == nil {
		return "", fmt.Errorf("%w: unrecognized attachment content type", ErrValidation)
	}
	baseType, _, _ := strings.Cut(detected.String(), ";")
	normalized := canonicalizeAttachmentMIME(strings.ToLower(strings.TrimSpace(baseType)))
	if _, ok := allowedSniffedAttachmentMIMETypes[normalized]; ok {
		return normalized, nil
	}
	return "", fmt.Errorf("%w: unsupported attachment content type", ErrValidation)
}

func normalizeAndValidateAttachmentMIME(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxMIMETypeRunes {
		return "", ErrValidation
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: invalid attachment mime_type", ErrValidation)
		}
	}
	mediaType, _, err := mime.ParseMediaType(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: invalid attachment mime_type", ErrValidation)
	}
	normalized := canonicalizeAttachmentMIME(strings.ToLower(strings.TrimSpace(mediaType)))
	if _, ok := allowedAttachmentMIMETypes[normalized]; !ok {
		return "", fmt.Errorf("%w: unsupported attachment mime_type", ErrValidation)
	}
	return normalized, nil
}
