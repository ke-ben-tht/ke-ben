package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func seedWellnessTestSchool(t *testing.T, st *Store, schoolID, name string) {
	t.Helper()
	ctx := context.Background()
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO schools (id, name, level, sla_orange_mins, sla_yellow_mins, created_at)
			 VALUES (?, ?, ?, 240, 1440, ?)`,
			schoolID, name, SchoolLevelTHPT, FormatTime(time.Now()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed school %s: %v", schoolID, err)
	}
}

func seedWellnessTestUser(t *testing.T, st *Store, id, username, role, schoolID string) User {
	t.Helper()
	ctx := context.Background()
	var nullableSchool sql.NullString
	if schoolID != "" {
		nullableSchool = sql.NullString{String: schoolID, Valid: true}
	}
	anonCode := ""
	var nullableAnon sql.NullString
	if role == RoleStudent {
		anonCode = "KB-" + strings.ToUpper(strings.ReplaceAll(id, "_", ""))
		if len(anonCode) > 12 {
			anonCode = anonCode[:12]
		}
		nullableAnon = sql.NullString{String: anonCode, Valid: true}
	}
	createdAt := FormatTime(time.Now())
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, prefs_json, status, created_at)
			 VALUES (?, ?, ?, 'hash', ?, ?, ?, '{}', ?, ?)`,
			id, username, username, role, nullableSchool, nullableAnon, UserStatusActive, createdAt,
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed user %s: %v", id, err)
	}
	return User{
		ID:        id,
		Username:  username,
		Name:      username,
		Role:      role,
		SchoolID:  schoolID,
		AnonCode:  anonCode,
		Status:    UserStatusActive,
		CreatedAt: createdAt,
	}
}

func assignCounselorSchool(t *testing.T, st *Store, counselorID, schoolID string) {
	t.Helper()
	ctx := context.Background()
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO counselor_schools (user_id, school_id, created_at) VALUES (?, ?, ?)`,
			counselorID, schoolID, FormatTime(time.Now()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("assign counselor %s to %s: %v", counselorID, schoolID, err)
	}
}

func TestMoodCheckinValidationAndIsolation(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seedWellnessTestSchool(t, st, "sch_1", "THPT Demo")
	studentA := seedWellnessTestUser(t, st, "usr_stu_a", "student_a", RoleStudent, "sch_1")
	studentB := seedWellnessTestUser(t, st, "usr_stu_b", "student_b", RoleStudent, "")
	counselor := seedWellnessTestUser(t, st, "usr_cns_1", "counselor_1", RoleCounselor, "")

	ctx := context.Background()

	if _, err := st.CreateMoodCheckin(ctx, counselor, MoodCheckinInput{MoodLevel: 3}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for counselor check-in, got %v", err)
	}
	for _, badLevel := range []int{-1, 0, 6, 100} {
		if _, err := st.CreateMoodCheckin(ctx, studentA, MoodCheckinInput{MoodLevel: badLevel}); !errors.Is(err, ErrValidation) {
			t.Fatalf("mood_level=%d: expected ErrValidation, got %v", badLevel, err)
		}
	}
	if _, err := st.CreateMoodCheckin(ctx, studentA, MoodCheckinInput{
		MoodLevel:  4,
		ContextTag: strings.Repeat("á", 65),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for >64 rune context_tag, got %v", err)
	}
	if _, err := st.CreateMoodCheckin(ctx, studentA, MoodCheckinInput{
		MoodLevel: 4,
		Note:      strings.Repeat("ế", 501),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for >500 rune note, got %v", err)
	}

	resA, err := st.CreateMoodCheckin(ctx, studentA, MoodCheckinInput{
		MoodLevel:  4,
		ContextTag: "  " + strings.Repeat("á", 64) + "  ",
		Note:       "  " + strings.Repeat("ế", 500) + "  ",
	})
	if err != nil {
		t.Fatalf("valid student A check-in failed: %v", err)
	}
	if resA.Checkin.UserID != studentA.ID || resA.Checkin.SchoolID != "sch_1" || resA.SuggestSupport {
		t.Fatalf("unexpected student A check-in result: %+v", resA)
	}

	resB, err := st.CreateMoodCheckin(ctx, studentB, MoodCheckinInput{MoodLevel: 5, ContextTag: "home"})
	if err != nil {
		t.Fatalf("student B without school_id check-in failed: %v", err)
	}
	if resB.Checkin.SchoolID != "" {
		t.Fatalf("expected empty school_id for student B, got %q", resB.Checkin.SchoolID)
	}

	listA, err := st.ListMoodCheckins(ctx, studentA.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(listA) != 1 || listA[0].ID != resA.Checkin.ID {
		t.Fatalf("student A isolation violated: %+v", listA)
	}

	listB, err := st.ListMoodCheckins(ctx, studentB.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 1 || listB[0].ID != resB.Checkin.ID {
		t.Fatalf("student B isolation violated: %+v", listB)
	}
}

func TestMoodCheckinSuggestSupport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("three consecutive low moods", func(t *testing.T) {
		st, err := New("")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		student := seedWellnessTestUser(t, st, "usr_low", "stu_low", RoleStudent, "")

		for idx, level := range []int{2, 2, 1} {
			res, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: level})
			if err != nil {
				t.Fatal(err)
			}
			wantSuggest := idx == 2
			if res.SuggestSupport != wantSuggest {
				t.Fatalf("step %d (level %d): SuggestSupport=%v, want %v", idx, level, res.SuggestSupport, wantSuggest)
			}
		}
	})

	t.Run("strictly declining ending <= 3", func(t *testing.T) {
		st, err := New("")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		student := seedWellnessTestUser(t, st, "usr_dec", "stu_dec", RoleStudent, "")

		for idx, level := range []int{5, 4, 3} {
			res, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: level})
			if err != nil {
				t.Fatal(err)
			}
			wantSuggest := idx == 2
			if res.SuggestSupport != wantSuggest {
				t.Fatalf("step %d (level %d): SuggestSupport=%v, want %v", idx, level, res.SuggestSupport, wantSuggest)
			}
		}
	})

	t.Run("non-declining or newest >= 4 does not trigger", func(t *testing.T) {
		st, err := New("")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		student := seedWellnessTestUser(t, st, "usr_flat", "stu_flat", RoleStudent, "")

		for idx, level := range []int{5, 4, 4, 5, 3, 4} {
			res, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: level})
			if err != nil {
				t.Fatal(err)
			}
			if res.SuggestSupport {
				t.Fatalf("step %d (level %d): unexpected SuggestSupport=true", idx, level)
			}
		}
	})
}

func who5Input(q1, q2, q3, q4, q5 int) WHO5Input {
	return WHO5Input{Q1: &q1, Q2: &q2, Q3: &q3, Q4: &q4, Q5: &q5}
}

func TestWHO5AssessmentValidationScoringAndGuidance(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	studentA := seedWellnessTestUser(t, st, "usr_w_a", "who_a", RoleStudent, "")
	studentB := seedWellnessTestUser(t, st, "usr_w_b", "who_b", RoleStudent, "")
	staff := seedWellnessTestUser(t, st, "usr_staff", "staff_1", RoleSchoolStaff, "")

	ctx := context.Background()

	if _, err := st.CreateWHO5Assessment(ctx, staff, who5Input(3, 3, 3, 3, 3)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-student WHO-5, got %v", err)
	}

	badInputs := []WHO5Input{
		who5Input(-1, 3, 3, 3, 3),
		who5Input(3, 6, 3, 3, 3),
		who5Input(3, 3, -2, 3, 3),
		who5Input(3, 3, 3, 7, 3),
		who5Input(3, 3, 3, 3, 6),
	}
	for idx, bad := range badInputs {
		if _, err := st.CreateWHO5Assessment(ctx, studentA, bad); !errors.Is(err, ErrValidation) {
			t.Fatalf("badInput[%d] %+v: expected ErrValidation, got %v", idx, bad, err)
		}
	}

	lowRes, err := st.CreateWHO5Assessment(ctx, studentA, who5Input(3, 3, 2, 2, 2))
	if err != nil {
		t.Fatal(err)
	}
	if lowRes.Assessment.TotalScore != 12 || !lowRes.SuggestCounselor {
		t.Fatalf("score 12 should suggest counselor: %+v", lowRes)
	}

	okRes, err := st.CreateWHO5Assessment(ctx, studentB, who5Input(3, 3, 3, 2, 2))
	if err != nil {
		t.Fatal(err)
	}
	if okRes.Assessment.TotalScore != 13 || okRes.SuggestCounselor {
		t.Fatalf("score 13 should NOT suggest counselor: %+v", okRes)
	}

	forbiddenClinical := []string{"trầm cảm", "rối loạn", "chẩn đoán", "bệnh", "depression", "disorder", "diagnos", "clinical"}
	for _, note := range []string{lowRes.GuidanceNote, okRes.GuidanceNote} {
		if strings.TrimSpace(note) == "" {
			t.Fatal("guidance note must not be empty")
		}
		lower := strings.ToLower(note)
		for _, term := range forbiddenClinical {
			if strings.Contains(lower, term) {
				t.Fatalf("guidance note %q contains forbidden clinical term %q", note, term)
			}
		}
	}

	listA, err := st.ListWHO5Assessments(ctx, studentA.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(listA) != 1 || listA[0].ID != lowRes.Assessment.ID {
		t.Fatalf("student A WHO-5 isolation violated: %+v", listA)
	}
}

func TestSchoolMoodSummaryPrivacyThresholdAndRBAC(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seedWellnessTestSchool(t, st, "sch_a", "THPT A")
	seedWellnessTestSchool(t, st, "sch_b", "THPT B")

	staffA := seedWellnessTestUser(t, st, "usr_staff_a", "staff_a", RoleSchoolStaff, "sch_a")
	counselor := seedWellnessTestUser(t, st, "usr_cns_a", "cns_a", RoleCounselor, "")
	assignCounselorSchool(t, st, counselor.ID, "sch_a")

	students := make([]User, 10)
	for i := range 10 {
		students[i] = seedWellnessTestUser(t, st, fmt.Sprintf("usr_s%d", i+1), fmt.Sprintf("stu_%d", i+1), RoleStudent, "sch_a")
	}

	ctx := context.Background()
	now := time.Now().UTC()

	for i := range 30 {
		stu := students[i%9]
		dayOffset := -(i % 3)
		createdAt := FormatTime(now.Add(time.Duration(dayOffset) * 24 * time.Hour))
		checkinID := fmt.Sprintf("chk_seed_%02d", i)
		err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
				 VALUES (?, ?, ?, ?, '', '', ?)`,
				checkinID, stu.ID, "sch_a", (i%5)+1, createdAt,
			)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	belowSummary, err := st.GetSchoolMoodSummary(ctx, staffA, "", 14)
	if err != nil {
		t.Fatal(err)
	}
	if belowSummary.SufficientSample || belowSummary.UniqueStudents != 0 || len(belowSummary.Daily) != 0 || belowSummary.MinStudents != 10 {
		t.Fatalf("privacy threshold violated with 9 students: %+v", belowSummary)
	}
	rawJSON, err := json.Marshal(belowSummary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), "unique_students") {
		t.Fatalf("JSON must omit unique_students when < 10 students, got %s", rawJSON)
	}

	if _, err := st.CreateMoodCheckin(ctx, students[9], MoodCheckinInput{MoodLevel: 5}); err != nil {
		t.Fatal(err)
	}

	aboveSummary, err := st.GetSchoolMoodSummary(ctx, staffA, "sch_a", 14)
	if err != nil {
		t.Fatal(err)
	}
	if !aboveSummary.SufficientSample || aboveSummary.UniqueStudents != 10 || len(aboveSummary.Daily) == 0 {
		t.Fatalf("expected sufficient sample with 10 distinct students, got %+v", aboveSummary)
	}
	for i := 1; i < len(aboveSummary.Daily); i++ {
		if aboveSummary.Daily[i].Date < aboveSummary.Daily[i-1].Date {
			t.Fatalf("daily stats not ascending: %+v", aboveSummary.Daily)
		}
	}

	cnsSummary, err := st.GetSchoolMoodSummary(ctx, counselor, "sch_a", 200)
	if err != nil {
		t.Fatal(err)
	}
	if cnsSummary.Days != 90 || !cnsSummary.SufficientSample {
		t.Fatalf("expected clamped days=90 and sufficient sample for counselor, got %+v", cnsSummary)
	}
	if _, err := st.GetSchoolMoodSummary(ctx, counselor, "sch_b", 14); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for unassigned school, got %v", err)
	}
	if _, err := st.GetSchoolMoodSummary(ctx, counselor, "", 14); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation when counselor omits school_id, got %v", err)
	}
	if _, err := st.GetSchoolMoodSummary(ctx, staffA, "sch_b", 14); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for cross-school staff access, got %v", err)
	}
	if _, err := st.GetSchoolMoodSummary(ctx, students[0], "sch_a", 14); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for student role, got %v", err)
	}
}

func TestSchoolMoodSummarySuppressesSparseDays(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seedWellnessTestSchool(t, st, "sch_daily", "THPT Daily")
	staff := seedWellnessTestUser(t, st, "usr_staff_daily", "staff_daily", RoleSchoolStaff, "sch_daily")

	students := make([]User, 10)
	for i := range 10 {
		students[i] = seedWellnessTestUser(t, st, fmt.Sprintf("usr_ds%d", i+1), fmt.Sprintf("dstu_%d", i+1), RoleStudent, "sch_daily")
	}

	ctx := context.Background()
	now := time.Now().UTC()
	dayA := now.Add(-48 * time.Hour)
	dayB := now.Add(-24 * time.Hour)
	dayADate := dayA.In(vnLocation).Format("2006-01-02")
	dayBDate := dayB.In(vnLocation).Format("2006-01-02")

	for i := range 9 {
		createdAt := FormatTime(dayA.Add(time.Duration(i) * time.Minute))
		err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
				 VALUES (?, ?, 'sch_daily', 4, '', '', ?)`,
				fmt.Sprintf("chk_dayA_%d", i),
				students[i].ID,
				createdAt,
			)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	for j := range 4 {
		createdAt := FormatTime(dayB.Add(time.Duration(j) * time.Minute))
		err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
				 VALUES (?, ?, 'sch_daily', 1, '', '', ?)`,
				fmt.Sprintf("chk_dayB_%d", j),
				students[9].ID,
				createdAt,
			)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	summary, err := st.GetSchoolMoodSummary(ctx, staff, "sch_daily", 14)
	if err != nil {
		t.Fatalf("GetSchoolMoodSummary() error = %v", err)
	}
	if !summary.SufficientSample || summary.UniqueStudents != 10 {
		t.Fatalf("expected SufficientSample=true and UniqueStudents=10, got %+v", summary)
	}
	if len(summary.Daily) != 1 {
		t.Fatalf("expected exactly 1 daily bucket (day B suppressed), got %+v", summary.Daily)
	}
	if summary.Daily[0].Date != dayADate || summary.Daily[0].CheckinCount != 9 {
		t.Fatalf("unexpected daily bucket: %+v (want date=%s count=9)", summary.Daily[0], dayADate)
	}
	for _, stat := range summary.Daily {
		if stat.Date == dayBDate {
			t.Fatalf("sparse day %s must be suppressed, got %+v", dayBDate, summary.Daily)
		}
	}
}

func TestMoodCheckinAdvancedTrendAndNoteDetection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("distressed_note_triggers_on_first_checkin", func(t *testing.T) {
		st, err := New("")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		stu := seedWellnessTestUser(t, st, "usr_note", "stu_note", RoleStudent, "")

		res, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{
			MoodLevel: 4,
			Note:      "Em bị bắt nạt sợ đi học quá",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.SuggestSupport {
			t.Fatalf("expected SuggestSupport=true for distressed mood note")
		}
	})

	t.Run("oscillating_low_density_in_four_window", func(t *testing.T) {
		st, err := New("")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		stu := seedWellnessTestUser(t, st, "usr_osc", "stu_osc", RoleStudent, "")

		want := []bool{false, false, false, true}
		for idx, level := range []int{2, 1, 3, 2} {
			res, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: level})
			if err != nil {
				t.Fatal(err)
			}
			if res.SuggestSupport != want[idx] {
				t.Fatalf("step %d (level %d): SuggestSupport=%v, want %v", idx, level, res.SuggestSupport, want[idx])
			}
		}
	})

	t.Run("personal_baseline_sharp_drop", func(t *testing.T) {
		st, err := New("")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		stu := seedWellnessTestUser(t, st, "usr_drop", "stu_drop", RoleStudent, "")

		want := []bool{false, false, false, true}
		for idx, level := range []int{5, 5, 2, 2} {
			res, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: level})
			if err != nil {
				t.Fatal(err)
			}
			if res.SuggestSupport != want[idx] {
				t.Fatalf("step %d (level %d): SuggestSupport=%v, want %v", idx, level, res.SuggestSupport, want[idx])
			}
		}
	})

	t.Run("chronic_low_ewma", func(t *testing.T) {
		if !shouldSuggestSupport([]int{1, 2, 3, 2, 2, 3}) {
			t.Fatalf("expected chronic low EWMA sequence to trigger support")
		}
		if shouldSuggestSupport([]int{4, 3, 4, 5, 4}) {
			t.Fatalf("expected healthy sequence not to trigger support")
		}
	})

	t.Run("context_clustered_distress_despite_happy_home", func(t *testing.T) {
		now := time.Now().UTC()
		samples := []moodTrendSample{
			{level: 2, contextKey: "lop hoc", createdAt: now},
			{level: 5, contextKey: "nha", createdAt: now.Add(-6 * time.Hour)},
			{level: 5, contextKey: "nha", createdAt: now.Add(-18 * time.Hour)},
			{level: 1, contextKey: "lop hoc", createdAt: now.Add(-24 * time.Hour)},
			{level: 5, contextKey: "nha", createdAt: now.Add(-36 * time.Hour)},
			{level: 2, contextKey: "lop hoc", createdAt: now.Add(-48 * time.Hour)},
		}
		if !shouldSuggestSupportSamples(samples) {
			t.Fatalf("expected 3 low check-ins in same context to trigger support")
		}
	})

	t.Run("stale_history_outside_recency_window_ignored", func(t *testing.T) {
		now := time.Now().UTC()
		samples := []moodTrendSample{
			{level: 2, createdAt: now},
			{level: 2, createdAt: now.Add(-35 * 24 * time.Hour)},
			{level: 1, createdAt: now.Add(-36 * 24 * time.Hour)},
		}
		if shouldSuggestSupportSamples(samples) {
			t.Fatalf("stale check-ins >21d old must not form phantom 3-streak")
		}
	})
}

func TestWHO5LongitudinalDeteriorationAndRepeatedZero(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	stuDrop := seedWellnessTestUser(t, st, "usr_wdrop", "wdrop", RoleStudent, "")
	first, err := st.CreateWHO5Assessment(ctx, stuDrop, who5Input(4, 4, 5, 4, 4))
	if err != nil {
		t.Fatal(err)
	}
	if first.SuggestCounselor {
		t.Fatalf("initial score 21 should not suggest counselor")
	}

	second, err := st.CreateWHO5Assessment(ctx, stuDrop, who5Input(3, 3, 3, 3, 3))
	if err != nil {
		t.Fatal(err)
	}
	if second.Assessment.TotalScore != 15 || !second.SuggestCounselor {
		t.Fatalf("drop from 21 to 15 should suggest counselor: %+v", second)
	}
	for _, forbidden := range []string{"trầm cảm", "rối loạn", "chẩn đoán", "bệnh"} {
		if strings.Contains(strings.ToLower(second.GuidanceNote), forbidden) {
			t.Fatalf("deterioration guidance note contains forbidden term %q: %q", forbidden, second.GuidanceNote)
		}
	}

	stuHigh := seedWellnessTestUser(t, st, "usr_whigh", "whigh", RoleStudent, "")
	if _, err := st.CreateWHO5Assessment(ctx, stuHigh, who5Input(5, 5, 5, 5, 5)); err != nil {
		t.Fatal(err)
	}
	stillHigh, err := st.CreateWHO5Assessment(ctx, stuHigh, who5Input(4, 4, 4, 4, 4))
	if err != nil {
		t.Fatal(err)
	}
	if stillHigh.SuggestCounselor {
		t.Fatalf("score 20 in high zone should not suggest counselor: %+v", stillHigh)
	}

	stuZero := seedWellnessTestUser(t, st, "usr_wzero", "wzero", RoleStudent, "")
	if _, err := st.CreateWHO5Assessment(ctx, stuZero, who5Input(4, 4, 4, 0, 4)); err != nil {
		t.Fatal(err)
	}
	repZero, err := st.CreateWHO5Assessment(ctx, stuZero, who5Input(4, 3, 4, 0, 3))
	if err != nil {
		t.Fatal(err)
	}
	if repZero.Assessment.TotalScore != 14 || !repZero.SuggestCounselor {
		t.Fatalf("repeated zero item with score 14 should suggest counselor: %+v", repZero)
	}

	now := time.Now().UTC()
	severeSuggest, severeDet := evaluateWHO5Support(
		WHO5Assessment{Q1: 4, Q2: 3, Q3: 4, Q4: 3, Q5: 3, TotalScore: 17, CreatedAt: FormatTime(now)},
		&WHO5Assessment{Q1: 5, Q2: 5, Q3: 5, Q4: 5, Q5: 4, TotalScore: 24, CreatedAt: FormatTime(now.Add(-14 * 24 * time.Hour))},
	)
	if !severeSuggest || !severeDet {
		t.Fatalf("expected severe drop 24->17 to suggest counselor (suggest=%v det=%v)", severeSuggest, severeDet)
	}

	multiZeroSuggest, _ := evaluateWHO5Support(
		WHO5Assessment{Q1: 0, Q2: 0, Q3: 5, Q4: 5, Q5: 4, TotalScore: 14, CreatedAt: FormatTime(now)},
		nil,
	)
	if !multiZeroSuggest {
		t.Fatalf("expected >=2 zero WHO-5 items to suggest counselor")
	}

	staleSuggest, _ := evaluateWHO5Support(
		WHO5Assessment{Q1: 3, Q2: 3, Q3: 3, Q4: 3, Q5: 3, TotalScore: 15, CreatedAt: FormatTime(now)},
		&WHO5Assessment{Q1: 5, Q2: 5, Q3: 5, Q4: 5, Q5: 4, TotalScore: 24, CreatedAt: FormatTime(now.Add(-200 * 24 * time.Hour))},
	)
	if staleSuggest {
		t.Fatalf("expected stale >180d previous WHO-5 not to trigger acute drop")
	}
}

func TestSchoolMoodSummaryEqualStudentWeightingAndVNDate(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seedWellnessTestSchool(t, st, "sch_wt", "THPT Weight")
	staff := seedWellnessTestUser(t, st, "usr_stf_wt", "stf_wt", RoleSchoolStaff, "sch_wt")
	ctx := context.Background()

	lateUTC := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month(), time.Now().UTC().Day(), 18, 0, 0, 0, time.UTC).Add(-48 * time.Hour)
	wantVNDate := lateUTC.In(vnLocation).Format("2006-01-02")

	for i := range 10 {
		stu := seedWellnessTestUser(t, st, fmt.Sprintf("usr_wt_%d", i), fmt.Sprintf("stuwt_%d", i), RoleStudent, "sch_wt")
		repeats := 1
		level := 4
		if i == 0 {
			repeats = 8
			level = 1
		}
		for r := range repeats {
			ts := FormatTime(lateUTC.Add(time.Duration(i*10+r) * time.Second))
			if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(
					ctx,
					`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
					 VALUES (?, ?, 'sch_wt', ?, '', '', ?)`,
					fmt.Sprintf("chk_wt_%d_%d", i, r), stu.ID, level, ts,
				)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
	}

	summary, err := st.GetSchoolMoodSummary(ctx, staff, "sch_wt", 14)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.SufficientSample || len(summary.Daily) != 1 {
		t.Fatalf("unexpected weighted mood summary: %+v", summary)
	}
	day := summary.Daily[0]
	if day.Date != wantVNDate || day.CheckinCount != 17 {
		t.Fatalf("day=%+v, want date=%s count=17", day, wantVNDate)
	}
	if day.AvgMood < 3.69 || day.AvgMood > 3.71 {
		t.Fatalf("expected equal per-student avg 3.70, got %.3f", day.AvgMood)
	}
}

func TestSchoolMoodSummaryAggregatesNonMonotonicTimestampsByVNDate(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seedWellnessTestSchool(t, st, "sch_mix", "THPT MixTS")
	staff := seedWellnessTestUser(t, st, "usr_stf_mix", "stf_mix", RoleSchoolStaff, "sch_mix")
	ctx := context.Background()

	base := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	dayOneUTC := base.Add(2 * time.Hour)
	dayTwoUTC := base.Add(20 * time.Hour)
	wantDay1 := dayOneUTC.In(vnLocation).Format("2006-01-02")
	wantDay2 := dayTwoUTC.In(vnLocation).Format("2006-01-02")

	timestamps := []string{
		dayOneUTC.Format("2006-01-02T15:04:05.000000Z"),
		dayOneUTC.Add(time.Minute).In(vnLocation).Format(time.RFC3339),
		dayTwoUTC.Format("2006-01-02T15:04:05Z"),
		dayOneUTC.Add(2 * time.Minute).Format("2006-01-02T15:04:05Z"),
		dayTwoUTC.Add(time.Minute).In(vnLocation).Format(time.RFC3339),
		dayOneUTC.Add(3 * time.Minute).Format("2006-01-02T15:04:05.000000Z"),
		dayTwoUTC.Add(2 * time.Minute).Format("2006-01-02T15:04:05.000000Z"),
		dayOneUTC.Add(4 * time.Minute).In(vnLocation).Format(time.RFC3339),
		dayTwoUTC.Add(3 * time.Minute).Format("2006-01-02T15:04:05.000000Z"),
		dayTwoUTC.Add(4 * time.Minute).Format("2006-01-02T15:04:05Z"),
	}

	for i, ts := range timestamps {
		stu := seedWellnessTestUser(t, st, fmt.Sprintf("usr_mix_%d", i), fmt.Sprintf("stumix_%d", i), RoleStudent, "sch_mix")
		if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
				 VALUES (?, ?, 'sch_mix', 4, '', '', ?)`,
				fmt.Sprintf("chk_mix_%d", i), stu.ID, ts,
			)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	summary, err := st.GetSchoolMoodSummary(ctx, staff, "sch_mix", 14)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.SufficientSample || len(summary.Daily) != 2 {
		t.Fatalf("expected 2 merged VN days, got %+v", summary)
	}
	if summary.Daily[0].Date != wantDay1 || summary.Daily[0].CheckinCount != 5 ||
		summary.Daily[1].Date != wantDay2 || summary.Daily[1].CheckinCount != 5 {
		t.Fatalf("unexpected merged VN daily stats: %+v (want %s and %s with 5 each)", summary.Daily, wantDay1, wantDay2)
	}
}

func TestWHO5NilFieldsRejectedAndWellnessTimestampsMonotonic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	stu := seedWellnessTestUser(t, st, "usr_wmono", "wmono", RoleStudent, "")
	v := 3
	if _, err := st.CreateWHO5Assessment(ctx, stu, WHO5Input{Q1: &v, Q2: &v, Q3: &v, Q4: &v}); !errors.Is(err, ErrValidation) {
		t.Fatalf("missing Q5 err = %v, want ErrValidation", err)
	}

	c1, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: 4})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: 5})
	if err != nil {
		t.Fatal(err)
	}
	if c2.Checkin.CreatedAt <= c1.Checkin.CreatedAt {
		t.Fatalf("expected strictly monotonic mood_checkins created_at: c1=%q c2=%q", c1.Checkin.CreatedAt, c2.Checkin.CreatedAt)
	}

	w1, err := st.CreateWHO5Assessment(ctx, stu, who5Input(3, 3, 3, 3, 3))
	if err != nil {
		t.Fatal(err)
	}
	w2, err := st.CreateWHO5Assessment(ctx, stu, who5Input(4, 4, 4, 4, 4))
	if err != nil {
		t.Fatal(err)
	}
	if w2.Assessment.CreatedAt <= w1.Assessment.CreatedAt {
		t.Fatalf("expected strictly monotonic who5 created_at: w1=%q w2=%q", w1.Assessment.CreatedAt, w2.Assessment.CreatedAt)
	}

	_, label, ok := parseVNDateKey("ngày thứ nhất 2026")
	if !ok || !utf8.ValidString(label) || utf8.RuneCountInString(label) != 10 {
		t.Fatalf("parseVNDateKey multibyte fallback = (%q, %v), want valid UTF-8 with 10 runes", label, ok)
	}
}

func TestSchoolMoodSummaryIgnoresEmptyTimestampForStudentCount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedWellnessTestSchool(t, st, "sch_badts", "THPT BadTS")
	staff := seedWellnessTestUser(t, st, "usr_stf_badts", "stf_badts", RoleSchoolStaff, "sch_badts")
	nowStr := FormatTime(time.Now().UTC())

	for i := range 9 {
		stu := seedWellnessTestUser(t, st, fmt.Sprintf("usr_bt_%d", i), fmt.Sprintf("stubt_%d", i), RoleStudent, "sch_badts")
		if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
				 VALUES (?, ?, 'sch_badts', 4, '', '', ?)`,
				fmt.Sprintf("chk_bt_%d", i), stu.ID, nowStr,
			)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	badStu := seedWellnessTestUser(t, st, "usr_bt_empty", "stubt_empty", RoleStudent, "sch_badts")
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
			 VALUES ('chk_bt_empty', ?, 'sch_badts', 3, '', '', '')`,
			badStu.ID,
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	summary, err := st.GetSchoolMoodSummary(ctx, staff, "sch_badts", 14)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SufficientSample || summary.UniqueStudents != 0 {
		t.Fatalf("empty created_at must not count toward student threshold: %+v", summary)
	}

	fallbackSummary, _, err := st.getSchoolMoodSummaryFallback(ctx, "sch_badts", "", 14)
	if err != nil {
		t.Fatal(err)
	}
	if fallbackSummary.SufficientSample || fallbackSummary.UniqueStudents != 0 {
		t.Fatalf("fallback empty created_at must not count toward student threshold: %+v", fallbackSummary)
	}
}

func TestMoodSummarySingleflightDeduplicationAndCancelIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedWellnessTestSchool(t, st, "sch_sf_mood", "THPT Mood SF")
	staff := seedWellnessTestUser(t, st, "usr_stf_sf_mood", "stf_sf_mood", RoleSchoolStaff, "sch_sf_mood")

	for i := 0; i < 12; i++ {
		stu := seedWellnessTestUser(t, st, fmt.Sprintf("usr_sf_m_%d", i), fmt.Sprintf("stusfm_%d", i), RoleStudent, "sch_sf_mood")
		if _, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: 4}); err != nil {
			t.Fatalf("CreateMoodCheckin(%d) failed: %v", i, err)
		}
	}

	snapExt, ok := st.syncExternalStamp(cacheDomainMood)
	if !ok {
		t.Fatal("expected cacheable mood summary state")
	}
	flightKey := summaryFlightKey{
		schoolID:  "sch_sf_mood",
		days:      14,
		extGen:    snapExt,
		epoch:     st.globalMoodEpoch.Load(),
		scopedVer: st.readCache.schoolMoodVer.get("sch_sf_mood"),
	}
	sentinel := SchoolMoodSummary{
		SchoolID:         "sch_sf_mood",
		Days:             14,
		MinStudents:      minSchoolMoodStudents,
		SufficientSample: true,
		UniqueStudents:   33,
		Daily:            []DailyMoodStat{{Date: "2026-02-01", AvgMood: 4.5, CheckinCount: 15}},
	}
	syntheticCall := &summaryFlightCall[SchoolMoodSummary]{
		done:              make(chan struct{}),
		result:            sentinel,
		cutoff:            FormatTime(time.Now().UTC().Add(-15 * 24 * time.Hour)),
		earliestCreatedAt: FormatTime(time.Now().UTC()),
	}
	st.readCache.moodSummaryFlight.mu.Lock()
	if st.readCache.moodSummaryFlight.calls == nil {
		st.readCache.moodSummaryFlight.calls = make(map[summaryFlightKey]*summaryFlightCall[SchoolMoodSummary])
	}
	st.readCache.moodSummaryFlight.calls[flightKey] = syntheticCall
	st.readCache.moodSummaryFlight.mu.Unlock()

	cancelCtx, cancel := context.WithCancel(ctx)
	cancelErrCh := make(chan error, 1)
	activeResCh := make(chan SchoolMoodSummary, 1)
	activeErrCh := make(chan error, 1)

	var waitersReady sync.WaitGroup
	waitersReady.Add(2)
	go func() {
		waitersReady.Done()
		_, wErr := st.GetSchoolMoodSummary(cancelCtx, staff, "sch_sf_mood", 14)
		cancelErrCh <- wErr
	}()
	go func() {
		waitersReady.Done()
		summary, wErr := st.GetSchoolMoodSummary(ctx, staff, "sch_sf_mood", 14)
		if wErr != nil {
			activeErrCh <- wErr
			return
		}
		activeResCh <- summary
	}()

	waitersReady.Wait()
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case wErr := <-cancelErrCh:
		if !errors.Is(wErr, context.Canceled) {
			t.Fatalf("cancelled mood waiter err = %v, want context.Canceled", wErr)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled mood waiter did not return promptly")
	}

	st.readCache.moodSummaryFlight.mu.Lock()
	delete(st.readCache.moodSummaryFlight.calls, flightKey)
	st.readCache.moodSummaryFlight.mu.Unlock()
	close(syntheticCall.done)

	select {
	case wErr := <-activeErrCh:
		t.Fatalf("active mood waiter failed: %v", wErr)
	case gotSummary := <-activeResCh:
		if gotSummary.UniqueStudents != 33 || len(gotSummary.Daily) != 1 {
			t.Fatalf("active waiter did not reuse singleflight mood summary: %+v", gotSummary)
		}
		gotSummary.Daily[0].Date = "mutated"
		if syntheticCall.result.Daily[0].Date != "2026-02-01" {
			t.Fatal("non-View mood summary singleflight result was not cloned")
		}
	case <-time.After(time.Second):
		t.Fatal("active mood waiter timed out")
	}

	var burstWG sync.WaitGroup
	const burstCount = 8
	burstResults := make([]SchoolMoodSummary, burstCount)
	burstErrs := make([]error, burstCount)
	for i := 0; i < burstCount; i++ {
		idx := i
		burstWG.Add(1)
		go func() {
			defer burstWG.Done()
			if idx%2 == 0 {
				burstResults[idx], burstErrs[idx] = st.GetSchoolMoodSummary(ctx, staff, "sch_sf_mood", 14)
			} else {
				burstResults[idx], burstErrs[idx] = st.GetSchoolMoodSummaryView(ctx, staff, "sch_sf_mood", 14)
			}
		}()
	}
	burstWG.Wait()
	for i := 0; i < burstCount; i++ {
		if burstErrs[i] != nil {
			t.Fatalf("concurrent GetSchoolMoodSummary[%d] err = %v", i, burstErrs[i])
		}
		if !burstResults[i].SufficientSample || burstResults[i].UniqueStudents != 12 || len(burstResults[i].Daily) == 0 {
			t.Fatalf("concurrent GetSchoolMoodSummary[%d] = %+v, want 12 students and daily stats", i, burstResults[i])
		}
	}
	burstResults[0].Daily[0].Date = "caller-mutated"
	if burstResults[2].Daily[0].Date == "caller-mutated" {
		t.Fatal("non-View GetSchoolMoodSummary callers shared mutable Daily slice")
	}
}

func TestMoodSummaryDaysNormalizationAndAvgRounding(t *testing.T) {
	t.Parallel()
	dayCases := []struct {
		in   int
		want int
	}{
		{-1, defaultSummaryDays},
		{0, defaultSummaryDays},
		{1, 7},
		{7, 7},
		{13, 14},
		{14, 14},
		{29, 30},
		{30, 30},
		{60, 90},
		{200, 90},
	}
	for _, tc := range dayCases {
		if got := NormalizeMoodSummaryDays(tc.in); got != tc.want {
			t.Fatalf("NormalizeMoodSummaryDays(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedWellnessTestSchool(t, st, "sch_mround", "THPT MRound")
	staff := seedWellnessTestUser(t, st, "stf_mround", "stfmround", RoleSchoolStaff, "sch_mround")
	nowStr := FormatTime(time.Now().UTC())

	moods := []int{3, 3, 3, 3, 3, 3, 4, 4, 4, 4, 4, 4}
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := range 12 {
			uid := fmt.Sprintf("stu_mr_%02d", i)
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, status, created_at)
				 VALUES (?, ?, ?, 'x', 'student', 'sch_mround', ?, 'active', ?)`,
				uid, uid, uid, fmt.Sprintf("KB-MR%04d", i), nowStr,
			); execErr != nil {
				return execErr
			}
			mood := moods[i]
			if i == 0 {
				mood = 2
			}
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
				 VALUES (?, ?, 'sch_mround', ?, 'study', '', ?)`,
				fmt.Sprintf("mc_mr_%02d", i), uid, mood, nowStr,
			); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	summary, err := st.GetSchoolMoodSummary(ctx, staff, "sch_mround", 13)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Days != 14 {
		t.Fatalf("GetSchoolMoodSummary(13).Days = %d, want 14", summary.Days)
	}
	if !summary.SufficientSample || len(summary.Daily) != 1 {
		t.Fatalf("unexpected mood summary: %+v", summary)
	}
	if summary.Daily[0].AvgMood != 3.4 {
		t.Fatalf("Daily[0].AvgMood = %v, want 3.4 (rounded to 1 decimal)", summary.Daily[0].AvgMood)
	}
}
