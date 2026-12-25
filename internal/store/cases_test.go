package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func seedCaseTestSchool(t *testing.T, st *Store, schoolID, name string, orangeMins, yellowMins int) {
	t.Helper()
	ctx := context.Background()
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO schools (id, name, level, sla_orange_mins, sla_yellow_mins, created_at)
			 VALUES (?, ?, 'thcs', ?, ?, ?)`,
			schoolID, name, orangeMins, yellowMins, FormatTime(time.Now().UTC()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed school %s: %v", schoolID, err)
	}
}

func seedCaseTestUser(t *testing.T, st *Store, id, username, role, schoolID, anonCode string) User {
	t.Helper()
	ctx := context.Background()
	var nullableSchool sql.NullString
	if schoolID != "" {
		nullableSchool = sql.NullString{String: schoolID, Valid: true}
	}
	var nullableAnon sql.NullString
	if anonCode != "" {
		nullableAnon = sql.NullString{String: anonCode, Valid: true}
	}

	createdAt := FormatTime(time.Now().UTC())
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, prefs_json, status, created_at)
			 VALUES (?, ?, ?, 'unused-hash', ?, ?, ?, '{}', 'active', ?)`,
			id, username, username, role, nullableSchool, nullableAnon, createdAt,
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

func seedCaseTestCounselorSchool(t *testing.T, st *Store, counselorID, schoolID string) {
	t.Helper()
	ctx := context.Background()
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO counselor_schools (user_id, school_id, created_at) VALUES (?, ?, ?)`,
			counselorID, schoolID, FormatTime(time.Now().UTC()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed counselor_school (%s, %s): %v", counselorID, schoolID, err)
	}
}

func TestCaseClassifyLane(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input CreateCaseInput
		want  string
	}{
		{
			name:  "imminent danger overrides save_only",
			input: CreateCaseInput{Category: CategoryOther, ImminentDanger: true, SaveOnly: true},
			want:  LaneRed,
		},
		{
			name:  "self_harm is red even with save_only",
			input: CreateCaseInput{Category: CategorySelfHarm, SaveOnly: true},
			want:  LaneRed,
		},
		{
			name:  "sensitive_media is red even with save_only",
			input: CreateCaseInput{Category: CategorySensitiveMedia, SaveOnly: true},
			want:  LaneRed,
		},
		{
			name:  "physical_assault is orange even with save_only",
			input: CreateCaseInput{Category: CategoryPhysicalAssault, SaveOnly: true},
			want:  LaneOrange,
		},
		{
			name:  "repeated and sleep_or_school_fear is orange even with save_only",
			input: CreateCaseInput{Category: CategoryOther, Repeated: true, SleepOrSchoolFear: true, SaveOnly: true},
			want:  LaneOrange,
		},
		{
			name:  "save_only downgrades cyberbullying to green",
			input: CreateCaseInput{Category: CategoryCyberbullying, SaveOnly: true},
			want:  LaneGreen,
		},
		{
			name:  "save_only downgrades witness to green",
			input: CreateCaseInput{Category: CategoryWitness, IsWitness: true, SaveOnly: true},
			want:  LaneGreen,
		},
		{
			name:  "cyberbullying without save_only is yellow",
			input: CreateCaseInput{Category: CategoryCyberbullying},
			want:  LaneYellow,
		},
		{
			name:  "isolation is yellow",
			input: CreateCaseInput{Category: CategoryIsolation},
			want:  LaneYellow,
		},
		{
			name:  "witness flag with other category is yellow",
			input: CreateCaseInput{Category: CategoryOther, IsWitness: true},
			want:  LaneYellow,
		},
		{
			name:  "repeated alone is yellow",
			input: CreateCaseInput{Category: CategoryOther, Repeated: true},
			want:  LaneYellow,
		},
		{
			name:  "sleep_or_school_fear alone is yellow",
			input: CreateCaseInput{Category: CategoryOther, SleepOrSchoolFear: true},
			want:  LaneYellow,
		},
		{
			name:  "other with no flags is green",
			input: CreateCaseInput{Category: CategoryOther},
			want:  LaneGreen,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyLane(tc.input); got != tc.want {
				t.Fatalf("ClassifyLane(%+v) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCaseCreateRateLimitSLAAndAudit(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 120, 720)
	studentNoAnon := seedCaseTestUser(t, st, "stu_1", "student1", RoleStudent, "sch_1", "")
	studentNoSchool := seedCaseTestUser(t, st, "stu_nosch", "student_nosch", RoleStudent, "", "KB-NO111111")
	counselor := seedCaseTestUser(t, st, "coun_1", "counselor1", RoleCounselor, "", "")

	if _, err := st.CreateCase(ctx, counselor, CreateCaseInput{Category: CategoryOther}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-student, got %v", err)
	}
	if _, err := st.CreateCase(ctx, studentNoSchool, CreateCaseInput{Category: CategoryOther}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for student without school_id, got %v", err)
	}
	if _, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: "invalid_cat"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid category, got %v", err)
	}

	redCase, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{
		Category:    CategorySelfHarm,
		Description: "Need help immediately",
	})
	if err != nil {
		t.Fatalf("create red case: %v", err)
	}
	if !strings.HasPrefix(redCase.CaseCode, "KB-") || len(redCase.CaseCode) != 9 {
		t.Fatalf("unexpected case_code %q", redCase.CaseCode)
	}
	if !strings.HasPrefix(redCase.ReporterAnonCode, "KB-") {
		t.Fatalf("expected fallback reporter_anon_code, got %q", redCase.ReporterAnonCode)
	}
	if redCase.Lane != LaneRed || redCase.Status != CaseStatusNew {
		t.Fatalf("unexpected lane/status: %s/%s", redCase.Lane, redCase.Status)
	}
	createdAt, _ := ParseTime(redCase.CreatedAt)
	slaDue, _ := ParseTime(redCase.SLADueAt)
	if diff := slaDue.Sub(createdAt); diff < 14*time.Minute || diff > 16*time.Minute {
		t.Fatalf("red sla diff = %v, want ~15m", diff)
	}

	logs, err := st.ListAuditLogs(ctx, "case", redCase.ID, 10)
	if err != nil || len(logs) != 1 || logs[0].Action != "case_created" {
		t.Fatalf("expected case_created audit log, got %+v, err=%v", logs, err)
	}

	orangeCase, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: CategoryPhysicalAssault})
	if err != nil {
		t.Fatalf("create orange case: %v", err)
	}
	orangeCreated, _ := ParseTime(orangeCase.CreatedAt)
	orangeSLA, _ := ParseTime(orangeCase.SLADueAt)
	if diff := orangeSLA.Sub(orangeCreated); diff < 119*time.Minute || diff > 121*time.Minute {
		t.Fatalf("orange sla diff = %v, want 120m", diff)
	}

	yellowCase, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatalf("create yellow case: %v", err)
	}
	yellowCreated, _ := ParseTime(yellowCase.CreatedAt)
	yellowSLA, _ := ParseTime(yellowCase.SLADueAt)
	if diff := yellowSLA.Sub(yellowCreated); diff < 719*time.Minute || diff > 721*time.Minute {
		t.Fatalf("yellow sla diff = %v, want 720m", diff)
	}

	greenCase, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: CategoryOther})
	if err != nil {
		t.Fatalf("create green case: %v", err)
	}
	if greenCase.Lane != LaneGreen || greenCase.SLADueAt != "" {
		t.Fatalf("expected green lane with empty sla_due_at, got %s/%q", greenCase.Lane, greenCase.SLADueAt)
	}

	if _, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: CategoryOther}); err != nil {
		t.Fatalf("create 5th case: %v", err)
	}
	if _, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: CategoryOther}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 6th case, got %v", err)
	}

	otherStudent := seedCaseTestUser(t, st, "stu_2", "student2", RoleStudent, "sch_1", "KB-STU22222")
	if _, err := st.CreateCase(ctx, otherStudent, CreateCaseInput{Category: CategoryOther}); err != nil {
		t.Fatalf("other student create case failed: %v", err)
	}

	oldTime := FormatTime(time.Now().UTC().Add(-11 * time.Minute))
	err = st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE cases SET created_at = ? WHERE reporter_id = ?`, oldTime, studentNoAnon.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE audit_logs SET created_at = ? WHERE actor_id = ? AND action = 'case_created'`, oldTime, studentNoAnon.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCase(ctx, studentNoAnon, CreateCaseInput{Category: CategoryOther}); err != nil {
		t.Fatalf("expected create to succeed after old cases aged out of 10m window, got %v", err)
	}
}

func TestWitnessCaseAndStudentAccess(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	student1 := seedCaseTestUser(t, st, "stu_1", "student1", RoleStudent, "sch_1", "KB-WIT11111")
	student2 := seedCaseTestUser(t, st, "stu_2", "student2", RoleStudent, "sch_1", "KB-WIT22222")

	witnessCase, err := st.CreateCase(ctx, student1, CreateCaseInput{
		IsWitness:        true,
		Category:         CategoryOther,
		Description:      "Saw someone pushed near stairs",
		IncidentLocation: "Stairwell B",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !witnessCase.IsWitness || witnessCase.Lane != LaneYellow {
		t.Fatalf("expected witness yellow case, got is_witness=%v lane=%s", witnessCase.IsWitness, witnessCase.Lane)
	}

	list1, err := st.ListStudentCases(ctx, student1.ID)
	if err != nil || len(list1) != 1 || list1[0].ID != witnessCase.ID {
		t.Fatalf("unexpected student1 cases: %+v, err=%v", list1, err)
	}
	list2, err := st.ListStudentCases(ctx, student2.ID)
	if err != nil || len(list2) != 0 {
		t.Fatalf("expected empty cases for student2, got %+v, err=%v", list2, err)
	}

	if _, err := st.GetStudentCaseDetail(ctx, student2.ID, witnessCase.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for other student, got %v", err)
	}
	if _, err := st.GetStudentCaseDetail(ctx, student1.ID, "cas_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing case, got %v", err)
	}
}

func TestAttachmentUnder18SensitiveBlockAndStorage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	student := seedCaseTestUser(t, st, "stu_1", "student1", RoleStudent, "sch_1", "KB-ATT11111")
	otherStudent := seedCaseTestUser(t, st, "stu_2", "student2", RoleStudent, "sch_1", "KB-ATT22222")

	yellowCase, err := st.CreateCase(ctx, student, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}

	safeBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	safeSum := sha256.Sum256(safeBytes)
	safeHex := hex.EncodeToString(safeSum[:])
	safeAtt, afterSafe, err := st.AddCaseAttachment(ctx, student, yellowCase.ID, AddAttachmentInput{
		MIMEType:     "image/png",
		MetadataNote: "chat screenshot",
		SHA256Hash:   strings.ToUpper(safeHex),
		Content:      safeBytes,
	})
	if err != nil {
		t.Fatalf("add safe attachment: %v", err)
	}
	if afterSafe.Lane != LaneYellow || safeAtt.FilePath == "" || safeAtt.SHA256Hash != safeHex {
		t.Fatalf("unexpected safe attachment: %+v, lane=%s", safeAtt, afterSafe.Lane)
	}
	absSafePath := filepath.Join(dir, filepath.FromSlash(safeAtt.FilePath))
	diskBytes, err := os.ReadFile(absSafePath)
	if err != nil || string(diskBytes) != string(safeBytes) {
		t.Fatalf("expected stored evidence file at %s, err=%v", absSafePath, err)
	}

	if _, _, err := st.AddCaseAttachment(ctx, otherStudent, yellowCase.ID, AddAttachmentInput{
		SHA256Hash: safeHex,
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong student, got %v", err)
	}
	if _, _, err := st.AddCaseAttachment(ctx, student, yellowCase.ID, AddAttachmentInput{
		SHA256Hash: strings.Repeat("0", 64),
		Content:    safeBytes,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for mismatched hash, got %v", err)
	}
	if _, _, err := st.AddCaseAttachment(ctx, student, yellowCase.ID, AddAttachmentInput{
		SHA256Hash: "not-hex",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid sha256_hash, got %v", err)
	}
	if _, _, err := st.AddCaseAttachment(ctx, student, yellowCase.ID, AddAttachmentInput{
		Content: make([]byte, MaxAttachmentBytes+1),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for >5MB content, got %v", err)
	}

	sensitiveBytes := []byte("under-18 sensitive photo bytes - must never touch disk")
	sensSum := sha256.Sum256(sensitiveBytes)
	sensHex := hex.EncodeToString(sensSum[:])
	sensAtt, escalatedCase, err := st.AddCaseAttachment(ctx, student, yellowCase.ID, AddAttachmentInput{
		MIMEType:         "image/jpeg",
		Content:          sensitiveBytes,
		SensitiveUnder18: true,
	})
	if err != nil {
		t.Fatalf("add sensitive attachment: %v", err)
	}
	if sensAtt.FilePath != "" || sensAtt.SHA256Hash != sensHex || sensAtt.MetadataNote == "" {
		t.Fatalf("unexpected sensitive attachment: %+v", sensAtt)
	}
	if escalatedCase.Lane != LaneRed || escalatedCase.SLADueAt == "" {
		t.Fatalf("expected escalated red lane, got %s (%s)", escalatedCase.Lane, escalatedCase.SLADueAt)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "evidence", yellowCase.ID))
	if err != nil {
		t.Fatalf("read evidence dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != safeAtt.ID {
		t.Fatalf("sensitive bytes leaked to disk! entries=%v", entries)
	}

	mediaCase, err := st.CreateCase(ctx, student, CreateCaseInput{Category: CategorySensitiveMedia})
	if err != nil {
		t.Fatal(err)
	}
	mediaAtt, _, err := st.AddCaseAttachment(ctx, student, mediaCase.ID, AddAttachmentInput{
		MIMEType:     "video/mp4",
		MetadataNote: "intimate video threat",
		Content:      sensitiveBytes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if mediaAtt.FilePath != "" {
		t.Fatalf("expected empty file_path for sensitive_media category, got %q", mediaAtt.FilePath)
	}
	if _, err := os.Stat(filepath.Join(dir, "evidence", mediaCase.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no evidence directory for sensitive_media case, got err=%v", err)
	}

	logs, err := st.ListAuditLogs(ctx, "case", yellowCase.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	foundBlocked := false
	for _, entry := range logs {
		if entry.Action == "attachment_sensitive_blocked" {
			foundBlocked = true
		}
	}
	if !foundBlocked {
		t.Fatalf("expected attachment_sensitive_blocked audit log, got %+v", logs)
	}
}

func TestCounselorQueueStateMachineMessagesAndAudit(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	seedCaseTestSchool(t, st, "sch_2", "THCS 2", 240, 1440)

	stu1 := seedCaseTestUser(t, st, "stu_1", "stu1", RoleStudent, "sch_1", "KB-STU11111")
	stu2 := seedCaseTestUser(t, st, "stu_2", "stu2", RoleStudent, "sch_2", "KB-STU22222")
	counselor1 := seedCaseTestUser(t, st, "coun_1", "coun1", RoleCounselor, "", "")
	counselor1b := seedCaseTestUser(t, st, "coun_1b", "coun1b", RoleCounselor, "", "")
	counselor2 := seedCaseTestUser(t, st, "coun_2", "coun2", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, counselor1.ID, "sch_1")
	seedCaseTestCounselorSchool(t, st, counselor1b.ID, "sch_1")
	seedCaseTestCounselorSchool(t, st, counselor2.ID, "sch_2")

	greenCase, err := st.CreateCase(ctx, stu1, CreateCaseInput{Category: CategoryOther})
	if err != nil {
		t.Fatal(err)
	}
	yellowCase, err := st.CreateCase(ctx, stu1, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}
	orangeCase, err := st.CreateCase(ctx, stu1, CreateCaseInput{Category: CategoryPhysicalAssault})
	if err != nil {
		t.Fatal(err)
	}
	redCase, err := st.CreateCase(ctx, stu1, CreateCaseInput{Category: CategorySelfHarm})
	if err != nil {
		t.Fatal(err)
	}
	otherSchoolCase, err := st.CreateCase(ctx, stu2, CreateCaseInput{Category: CategorySelfHarm})
	if err != nil {
		t.Fatal(err)
	}

	queue, err := st.ListCounselorCases(ctx, counselor1, CounselorCaseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(queue) != 4 {
		t.Fatalf("expected 4 cases for counselor1, got %d", len(queue))
	}
	if queue[0].ID != redCase.ID || queue[1].ID != orangeCase.ID || queue[2].ID != yellowCase.ID || queue[3].ID != greenCase.ID {
		t.Fatalf("unexpected queue priority order: [%s, %s, %s, %s]", queue[0].Lane, queue[1].Lane, queue[2].Lane, queue[3].Lane)
	}

	redQueue, err := st.ListCounselorCases(ctx, counselor1, CounselorCaseFilter{Lane: LaneRed, Status: CaseStatusNew})
	if err != nil {
		t.Fatal(err)
	}
	if len(redQueue) != 1 || redQueue[0].ID != redCase.ID {
		t.Fatalf("expected only the assigned school's red case, got %+v", redQueue)
	}

	if _, err := st.ListCounselorCases(ctx, counselor1, CounselorCaseFilter{SchoolID: "sch_2"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for unassigned school filter, got %v", err)
	}
	if _, err := st.GetCounselorCaseDetail(ctx, counselor1, otherSchoolCase.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for other school detail, got %v", err)
	}

	detail, err := st.GetCounselorCaseDetail(ctx, counselor1, redCase.ID)
	if err != nil || detail.Case.ID != redCase.ID {
		t.Fatalf("GetCounselorCaseDetail failed: %v", err)
	}

	orangeLane := LaneOrange
	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Lane: &orangeLane,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation when changing lane without reason, got %v", err)
	}

	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		AssignedTo: &counselor2.ID,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation assigning unassigned counselor2, got %v", err)
	}

	pending := CaseStatusPendingVerification
	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status: &pending,
	}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition new->pending_verification, got %v", err)
	}

	closedStatus := CaseStatusClosed
	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status: &closedStatus,
	}); !errors.Is(err, ErrResolutionRequired) {
		t.Fatalf("expected ErrResolutionRequired, got %v", err)
	}

	accepted := CaseStatusAccepted
	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status:     &accepted,
		AssignedTo: &counselor1b.ID,
		Lane:       &orangeLane,
		LaneReason: "Verified false alarm of self-harm, physical risk remains",
	}); err != nil {
		t.Fatalf("accept case: %v", err)
	}

	inProgress := CaseStatusInProgress
	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status: &inProgress,
	}); err != nil {
		t.Fatalf("in_progress transition: %v", err)
	}
	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status: &pending,
	}); err != nil {
		t.Fatalf("pending_verification transition: %v", err)
	}

	msg, _, err := st.AddCaseMessage(ctx, counselor1, redCase.ID, "Checking in with you today.")
	if err != nil || msg.SenderRole != RoleCounselor {
		t.Fatalf("counselor AddCaseMessage failed: %+v, err=%v", msg, err)
	}
	if _, _, err := st.AddCaseMessage(ctx, counselor1, redCase.ID, "   "); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for blank message, got %v", err)
	}

	resolution := "Met with student and safety plan established"
	closedCase, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status:         &closedStatus,
		ResolutionNote: &resolution,
	})
	if err != nil || closedCase.Status != CaseStatusClosed || closedCase.ClosedAt == "" {
		t.Fatalf("close case failed: %+v, err=%v", closedCase, err)
	}

	if _, err := st.UpdateCounselorCase(ctx, counselor1, redCase.ID, CounselorCasePatch{
		Status: &inProgress,
	}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition on closed case, got %v", err)
	}
	if _, _, err := st.AddCaseMessage(ctx, stu1, redCase.ID, "Reply after close"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition messaging closed case, got %v", err)
	}

	logs, err := st.ListAuditLogs(ctx, "case", redCase.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, entry := range logs {
		actions[entry.Action] = true
	}
	for _, wantAction := range []string{"case_created", "view_case", "case_updated", "case_message_sent"} {
		if !actions[wantAction] {
			t.Fatalf("missing audit action %q in %+v", wantAction, actions)
		}
	}
}

func TestSchoolCaseEscalationAndHeatmap(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	seedCaseTestSchool(t, st, "sch_2", "THCS 2", 240, 1440)

	counselor := seedCaseTestUser(t, st, "coun_1", "coun1", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, counselor.ID, "sch_1")
	staff1 := seedCaseTestUser(t, st, "stf_1", "staff1", RoleSchoolStaff, "sch_1", "")
	staff2 := seedCaseTestUser(t, st, "stf_2", "staff2", RoleSchoolStaff, "sch_2", "")

	var firstCaseID string
	for index := 0; index < 9; index++ {
		stu := seedCaseTestUser(
			t, st,
			"stu_"+string(rune('a'+index)),
			"student_hm_"+string(rune('a'+index)),
			RoleStudent,
			"sch_1",
			"KB-HM"+strings.Repeat(string(rune('A'+index)), 6),
		)
		created, err := st.CreateCase(ctx, stu, CreateCaseInput{
			Category:         CategoryCyberbullying,
			IncidentLocation: "Gate A",
			OccurredAt:       "2026-12-03T08:15:00Z",
		})
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			firstCaseID = created.ID
			for extra := 0; extra < 3; extra++ {
				if _, err := st.CreateCase(ctx, stu, CreateCaseInput{
					Category:         CategoryCyberbullying,
					IncidentLocation: "Gate A",
					OccurredAt:       "2026-12-03T08:15:00Z",
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	escalatedList, err := st.ListSchoolEscalatedCases(ctx, staff1)
	if err != nil || len(escalatedList) != 0 {
		t.Fatalf("expected 0 escalated cases, got %d, err=%v", len(escalatedList), err)
	}
	if _, err := st.GetSchoolEscalatedCaseDetail(ctx, staff1, firstCaseID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden on unescalated case, got %v", err)
	}

	escalateTrue := true
	if _, err := st.UpdateCounselorCase(ctx, counselor, firstCaseID, CounselorCasePatch{
		EscalatedToSchool: &escalateTrue,
	}); err != nil {
		t.Fatal(err)
	}
	escalatedList, err = st.ListSchoolEscalatedCases(ctx, staff1)
	if err != nil || len(escalatedList) != 1 || escalatedList[0].ID != firstCaseID {
		t.Fatalf("expected 1 escalated case for staff1, got %+v, err=%v", escalatedList, err)
	}
	if _, err := st.GetSchoolEscalatedCaseDetail(ctx, staff2, firstCaseID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for staff2 from other school, got %v", err)
	}
	detail, err := st.GetSchoolEscalatedCaseDetail(ctx, staff1, firstCaseID)
	if err != nil || detail.Case.ID != firstCaseID {
		t.Fatalf("GetSchoolEscalatedCaseDetail failed: %v", err)
	}
	staffAuditLogs, err := st.ListAuditLogs(ctx, "case", firstCaseID, 20)
	if err != nil {
		t.Fatal(err)
	}
	foundStaffView := false
	for _, entry := range staffAuditLogs {
		if entry.Action == "view_case" && entry.ActorRole == RoleSchoolStaff && entry.ActorID == staff1.ID {
			foundStaffView = true
		}
	}
	if !foundStaffView {
		t.Fatalf("expected school_staff view_case audit log, got %+v", staffAuditLogs)
	}

	belowThreshold, err := st.GetSchoolHeatmap(ctx, staff1, 30)
	if err != nil {
		t.Fatal(err)
	}
	if belowThreshold.SufficientSample || len(belowThreshold.ByLocation) != 0 || len(belowThreshold.ByTimeBucket) != 0 || len(belowThreshold.ByCategory) != 0 {
		t.Fatalf("expected suppressed heatmap for 9 distinct reporters, got %+v", belowThreshold)
	}

	stuOld := seedCaseTestUser(t, st, "stu_old", "student_hm_old", RoleStudent, "sch_1", "KB-HMOLD111")
	oldCase, err := st.CreateCase(ctx, stuOld, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE cases SET created_at = ? WHERE id = ?`, FormatTime(time.Now().UTC().Add(-15*24*time.Hour)), oldCase.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sevenDayHeatmap, err := st.GetSchoolHeatmap(ctx, staff1, 7)
	if err != nil {
		t.Fatal(err)
	}
	if sevenDayHeatmap.SufficientSample {
		t.Fatalf("expected 7-day heatmap to exclude 15-day-old reporter, got %+v", sevenDayHeatmap)
	}

	stu10 := seedCaseTestUser(t, st, "stu_z", "student_hm_z", RoleStudent, "sch_1", "KB-HMZZZZZZ")
	if _, err := st.CreateCase(ctx, stu10, CreateCaseInput{
		Category:         CategoryIsolation,
		IncidentLocation: "Library Corner 3",
		OccurredAt:       "2026-12-03T19:30:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	sufficient, err := st.GetSchoolHeatmap(ctx, staff1, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !sufficient.SufficientSample || sufficient.DistinctReporters != 10 {
		t.Fatalf("expected sufficient_sample=true with 10 reporters, got %+v", sufficient)
	}
	if len(sufficient.ByLocation) != 1 || sufficient.ByLocation[0].Key != "Gate A" || sufficient.ByLocation[0].Count != 12 {
		t.Fatalf("expected rare location suppressed and Gate A=12, got %+v", sufficient.ByLocation)
	}
	if len(sufficient.ByTimeBucket) != 1 || sufficient.ByTimeBucket[0].Key != "12-18" {
		t.Fatalf("expected 22-06 suppressed and 12-18 (08:15Z in Asia/Ho_Chi_Minh) kept, got %+v", sufficient.ByTimeBucket)
	}
	if len(sufficient.ByCategory) != 1 || sufficient.ByCategory[0].Key != CategoryCyberbullying {
		t.Fatalf("expected isolation suppressed and cyberbullying kept, got %+v", sufficient.ByCategory)
	}
}

func TestCheckStudentCaseAttachmentAccessAndEscalationFlag(t *testing.T) {
	t.Parallel()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 120, 720)
	student1 := seedCaseTestUser(t, st, "stu_1", "student1", RoleStudent, "sch_1", "KB-ANON11")
	student2 := seedCaseTestUser(t, st, "stu_2", "student2", RoleStudent, "sch_1", "KB-ANON22")
	counselor := seedCaseTestUser(t, st, "coun_1", "counselor1", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, counselor.ID, "sch_1")

	openCase, err := st.CreateCase(ctx, student1, CreateCaseInput{
		Category: CategoryCyberbullying,
	})
	if err != nil {
		t.Fatalf("CreateCase(open) error = %v", err)
	}
	if openCase.Lane != LaneYellow {
		t.Fatalf("openCase.Lane = %q, want %q", openCase.Lane, LaneYellow)
	}

	if err := st.CheckStudentCaseAttachmentAccess(ctx, counselor, openCase.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CheckStudentCaseAttachmentAccess(counselor) = %v, want ErrForbidden", err)
	}
	if err := st.CheckStudentCaseAttachmentAccess(ctx, student1, " "); !errors.Is(err, ErrValidation) {
		t.Fatalf("CheckStudentCaseAttachmentAccess(blank id) = %v, want ErrValidation", err)
	}
	if err := st.CheckStudentCaseAttachmentAccess(ctx, student1, "cas_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CheckStudentCaseAttachmentAccess(missing) = %v, want ErrNotFound", err)
	}
	if err := st.CheckStudentCaseAttachmentAccess(ctx, student2, openCase.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CheckStudentCaseAttachmentAccess(other student) = %v, want ErrForbidden", err)
	}
	if err := st.CheckStudentCaseAttachmentAccess(ctx, student1, openCase.ID); err != nil {
		t.Fatalf("CheckStudentCaseAttachmentAccess(owner open) = %v, want nil", err)
	}

	normalBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	normalSum := sha256.Sum256(normalBytes)
	_, updated, escalated, err := st.AddCaseAttachmentWithEscalation(ctx, student1, openCase.ID, AddAttachmentInput{
		SHA256Hash: hex.EncodeToString(normalSum[:]),
		MIMEType:   "image/png",
		Content:    normalBytes,
	})
	if err != nil {
		t.Fatalf("AddCaseAttachmentWithEscalation(normal) error = %v", err)
	}
	if escalated || updated.Lane != LaneYellow {
		t.Fatalf("expected escalated=false and lane=%q, got escalated=%v lane=%q", LaneYellow, escalated, updated.Lane)
	}

	sensitiveHash := strings.Repeat("a", 64)
	_, updated, escalated, err = st.AddCaseAttachmentWithEscalation(ctx, student1, openCase.ID, AddAttachmentInput{
		SHA256Hash:       sensitiveHash,
		MIMEType:         "image/jpeg",
		SensitiveUnder18: true,
	})
	if err != nil {
		t.Fatalf("AddCaseAttachmentWithEscalation(sensitive 1) error = %v", err)
	}
	if !escalated || updated.Lane != LaneRed {
		t.Fatalf("expected escalated=true and lane=%q, got escalated=%v lane=%q", LaneRed, escalated, updated.Lane)
	}

	_, updated, escalated, err = st.AddCaseAttachmentWithEscalation(ctx, student1, openCase.ID, AddAttachmentInput{
		SHA256Hash:       strings.Repeat("b", 64),
		MIMEType:         "image/jpeg",
		SensitiveUnder18: true,
	})
	if err != nil {
		t.Fatalf("AddCaseAttachmentWithEscalation(sensitive 2) error = %v", err)
	}
	if escalated || updated.Lane != LaneRed {
		t.Fatalf("expected escalated=false when already red, got escalated=%v lane=%q", escalated, updated.Lane)
	}

	acceptStatus := CaseStatusAccepted
	if _, err := st.UpdateCounselorCase(ctx, counselor, openCase.ID, CounselorCasePatch{Status: &acceptStatus}); err != nil {
		t.Fatalf("accept case error = %v", err)
	}
	closeStatus := CaseStatusClosed
	note := "Handled safely"
	if _, err := st.UpdateCounselorCase(ctx, counselor, openCase.ID, CounselorCasePatch{
		Status:         &closeStatus,
		ResolutionNote: &note,
	}); err != nil {
		t.Fatalf("close case error = %v", err)
	}
	if err := st.CheckStudentCaseAttachmentAccess(ctx, student1, openCase.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("CheckStudentCaseAttachmentAccess(closed) = %v, want ErrInvalidTransition", err)
	}
}

func TestHeatmapDistinctReportersAndExcludesUnreliable(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	counselor := seedCaseTestUser(t, st, "coun_hm", "counhm", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, counselor.ID, "sch_1")
	staff := seedCaseTestUser(t, st, "stf_hm", "staffhm", RoleSchoolStaff, "sch_1", "")

	var unreliableCaseIDs []string
	for index := 0; index < 10; index++ {
		stu := seedCaseTestUser(
			t, st,
			fmt.Sprintf("stu_k_%d", index),
			fmt.Sprintf("stuk%d", index),
			RoleStudent,
			"sch_1",
			fmt.Sprintf("KB-KHM%04d", index),
		)
		c, err := st.CreateCase(ctx, stu, CreateCaseInput{
			Category:         CategoryCyberbullying,
			IncidentLocation: "Hallway",
			OccurredAt:       "2026-12-03T08:30:00+07:00",
		})
		if err != nil {
			t.Fatal(err)
		}
		if index == 9 {
			unreliableCaseIDs = append(unreliableCaseIDs, c.ID)
		}
		if index == 0 {
			for extra := 0; extra < 4; extra++ {
				if _, err := st.CreateCase(ctx, stu, CreateCaseInput{
					Category:         CategoryIsolation,
					IncidentLocation: "Locker 42",
					OccurredAt:       "2026-12-03T19:30:00+07:00",
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	hm, err := st.GetSchoolHeatmap(ctx, staff, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !hm.SufficientSample || hm.DistinctReporters != 10 {
		t.Fatalf("expected sufficient sample with 10 reporters, got %+v", hm)
	}
	for _, b := range hm.ByLocation {
		if b.Key == "Locker 42" {
			t.Fatalf("single-reporter Locker 42 bucket must be suppressed: %+v", hm.ByLocation)
		}
	}
	for _, b := range hm.ByTimeBucket {
		if b.Key == "18-22" {
			t.Fatalf("single-reporter 18-22 bucket must be suppressed: %+v", hm.ByTimeBucket)
		}
	}
	for _, b := range hm.ByCategory {
		if b.Key == CategoryIsolation {
			t.Fatalf("single-reporter isolation bucket must be suppressed: %+v", hm.ByCategory)
		}
	}

	flaggedTrue := true
	if _, err := st.UpdateCounselorCase(ctx, counselor, unreliableCaseIDs[0], CounselorCasePatch{
		FlaggedUnreliable: &flaggedTrue,
	}); err != nil {
		t.Fatal(err)
	}
	afterFlag, err := st.GetSchoolHeatmap(ctx, staff, 30)
	if err != nil {
		t.Fatal(err)
	}
	if afterFlag.SufficientSample || afterFlag.DistinctReporters != 0 || afterFlag.TotalCases != 0 {
		t.Fatalf("expected flagged_unreliable case excluded so sample becomes insufficient: %+v", afterFlag)
	}
}

func TestClassifyTimeBucketLayouts(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"2026-12-03T01:15:00Z":          "06-12",
		"2026-12-03T08:15:00Z":          "12-18",
		"2026-12-03T13:30:00Z":          "18-22",
		"2026-12-03T19:30:00Z":          "22-06",
		"2026-12-03T08:15:00+07:00":     "06-12",
		"2026-12-03T08:15:00.123+07:00": "06-12",
		"2026-12-03T15:04:05.123":       "12-18",
		"2026-12-03 20:15:30.456789":    "18-22",
		"2026-12-03T08:15:00":           "06-12",
		"2026-12-03T08:15":              "06-12",
		"2026-12-03T13:00:00+07:00":     "12-18",
		"2026-12-03T19:45:00":           "18-22",
		"2026-12-03T23:00:00":           "22-06",
		"not-a-timestamp":               "unknown",
	}
	for input, want := range cases {
		if got := classifyTimeBucket(input); got != want {
			t.Fatalf("classifyTimeBucket(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestAttachmentCapSensitiveFlagAndStagingRollback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_cap", "stucap", RoleStudent, "sch_1", "KB-CAP1111")
	c, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	normalAtt, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawNormal, err := json.Marshal(normalAtt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawNormal), `"sensitive_under_18":false`) || normalAtt.FilePath == "" {
		t.Fatalf("expected sensitive_under_18:false and non-empty FilePath, got %s", rawNormal)
	}

	sensAtt, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType:         "image/jpeg",
		SHA256Hash:       strings.Repeat("d", 64),
		SensitiveUnder18: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawSens, err := json.Marshal(sensAtt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawSens), `"sensitive_under_18":true`) || sensAtt.FilePath != "" {
		t.Fatalf("expected sensitive_under_18:true and empty FilePath, got %s", rawSens)
	}

	if _, err := st.DB().ExecContext(ctx, `CREATE TRIGGER fail_att_insert
		BEFORE INSERT ON case_attachments BEGIN SELECT RAISE(ABORT, 'tx failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType: "text/plain",
		Content:  []byte("should-rollback"),
	}); err == nil {
		t.Fatal("expected trigger error on attachment insert")
	}
	if _, err := st.DB().ExecContext(ctx, `DROP TRIGGER fail_att_insert`); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "evidence", c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != normalAtt.ID {
		t.Fatalf("expected only normalAtt on disk after rollback, got %v", entries)
	}

	for i := 2; i < MaxAttachmentsPerCase; i++ {
		if _, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
			SHA256Hash: strings.Repeat("e", 64),
		}); err != nil {
			t.Fatalf("attachment %d failed: %v", i, err)
		}
	}
	if _, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		SHA256Hash: strings.Repeat("f", 64),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("21st attachment err = %v, want ErrValidation", err)
	}

	symDir := t.TempDir()
	stSym, err := New(symDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stSym.Close() })
	seedCaseTestSchool(t, stSym, "sch_s", "THCS Sym", 240, 1440)
	stuSym := seedCaseTestUser(t, stSym, "stu_sym", "stusym", RoleStudent, "sch_s", "KB-SYM1111")
	cSym, err := stSym.CreateCase(ctx, stuSym, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}
	targetOutside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(symDir, "evidence"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetOutside, filepath.Join(symDir, "evidence", cSym.ID)); err == nil {
		if _, _, err := stSym.AddCaseAttachment(ctx, stuSym, cSym.ID, AddAttachmentInput{
			MIMEType: "text/plain",
			Content:  []byte("blocked-via-symlink"),
		}); !errors.Is(err, ErrValidation) {
			t.Fatalf("symlink evidence dir err = %v, want ErrValidation", err)
		}
		outsideEntries, err := os.ReadDir(targetOutside)
		if err != nil || len(outsideEntries) != 0 {
			t.Fatalf("symlink target modified unexpectedly: entries=%v err=%v", outsideEntries, err)
		}
	}
}

func TestUpdateCounselorCaseWithResultIdempotentStatusAndRedSignal(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_1", "THCS 1", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_p", "stup", RoleStudent, "sch_1", "KB-PAT1111")
	coun := seedCaseTestUser(t, st, "coun_p", "counp", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, coun.ID, "sch_1")

	c, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}

	sameStatus := CaseStatusNew
	redLane := LaneRed
	escalatedTrue := true
	res, err := st.UpdateCounselorCaseWithResult(ctx, coun, c.ID, CounselorCasePatch{
		Status:            &sameStatus,
		Lane:              &redLane,
		LaneReason:        "Escalated after counselor review",
		EscalatedToSchool: &escalatedTrue,
	})
	if err != nil {
		t.Fatalf("UpdateCounselorCaseWithResult() error = %v", err)
	}
	if !res.EscalatedToRed || !res.LaneChanged || res.StatusChanged || !res.EscalatedChanged || !res.Changed {
		t.Fatalf("unexpected transition flags: %+v", res)
	}

	inProgress := CaseStatusInProgress
	res2, err := st.UpdateCounselorCaseWithResult(ctx, coun, c.ID, CounselorCasePatch{
		Status: &inProgress,
		Lane:   &redLane,
	})
	if err != nil {
		t.Fatalf("second UpdateCounselorCaseWithResult() error = %v", err)
	}
	if res2.EscalatedToRed || res2.LaneChanged || !res2.StatusChanged || !res2.Changed {
		t.Fatalf("unexpected second transition flags: %+v", res2)
	}

	orangeLane := LaneOrange
	if _, err := st.UpdateCounselorCaseWithResult(ctx, coun, c.ID, CounselorCasePatch{
		Lane:       &orangeLane,
		LaneReason: strings.Repeat("x", maxMetadataNoteRunes+1),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("overlong LaneReason err = %v, want ErrValidation", err)
	}
}

func TestCaseClassifyLaneTextEscalation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input CreateCaseInput
		want  string
	}{
		{
			name:  "red_text_overrides_other_and_save_only",
			input: CreateCaseInput{Category: CategoryOther, SaveOnly: true, Description: "Em mệt quá muốn t.ự t.ử"},
			want:  LaneRed,
		},
		{
			name:  "red_active_assault_text_overrides_cyberbullying",
			input: CreateCaseInput{Category: CategoryCyberbullying, Description: "Cứu em với tụi nó đang vây đánh ở cổng trường"},
			want:  LaneRed,
		},
		{
			name:  "orange_after_school_threat_text",
			input: CreateCaseInput{Category: CategoryOther, SaveOnly: true, Description: "Tụi nó hẹn đánh em sau giờ học"},
			want:  LaneOrange,
		},
		{
			name:  "orange_repeated_plus_fear_in_text",
			input: CreateCaseInput{Category: CategoryOther, Description: "Bị trêu chọc nhiều ngày làm em mất ngủ và sợ đi học"},
			want:  LaneOrange,
		},
		{
			name:  "yellow_bullying_in_text",
			input: CreateCaseInput{Category: CategoryOther, Description: "Em bị các bạn trong lớp tẩy chay"},
			want:  LaneYellow,
		},
		{
			name:  "yellow_passive_voice_bullying_in_text",
			input: CreateCaseInput{Category: CategoryOther, Description: "Em bị mấy bạn lớp bên đe dọa trên mạng"},
			want:  LaneYellow,
		},
		{
			name:  "benign_other_stays_green",
			input: CreateCaseInput{Category: CategoryOther, Description: "Ghi chú bình thường"},
			want:  LaneGreen,
		},
		{
			name:  "cross_modal_repeated_checkbox_plus_fear_description",
			input: CreateCaseInput{Category: CategoryOther, Repeated: true, Description: "Em mất ngủ cả tuần không dám đi học"},
			want:  LaneOrange,
		},
		{
			name:  "cross_modal_fear_checkbox_plus_repeated_description",
			input: CreateCaseInput{Category: CategoryOther, SleepOrSchoolFear: true, Description: "Chuyện này lặp đi lặp lại nhiều ngày rồi"},
			want:  LaneOrange,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyLane(tc.input); got != tc.want {
				t.Fatalf("ClassifyLane(%+v) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestHeatmapLocationCanonicalizationAndVietnameseTimeBuckets(t *testing.T) {
	t.Parallel()
	timeCases := map[string]string{
		"7h30 sáng":        "06-12",
		"buổi sáng":        "06-12",
		"8 giờ sáng":       "06-12",
		"2h chiều":         "12-18",
		"14:30":            "12-18",
		"tan học chiều":    "12-18",
		"8h tối":           "18-22",
		"buổi tối":         "18-22",
		"11h đêm":          "22-06",
		"nửa đêm":          "22-06",
		"khuya hôm qua":    "22-06",
		"rạng sáng":        "22-06",
		"giờ ra chơi":      "06-12",
		"ra chơi chiều":    "12-18",
		"tiết 3":           "06-12",
		"cuối giờ":         "12-18",
		"8pm":              "18-22",
		"7 am":             "06-12",
		"12am":             "22-06",
		"tôi quên mất rồi": "unknown",
	}
	for input, want := range timeCases {
		if got := classifyTimeBucket(input); got != want {
			t.Fatalf("classifyTimeBucket(%q) = %q, want %q", input, got, want)
		}
	}

	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_canon", "THPT Canon", 240, 1440)
	staff := seedCaseTestUser(t, st, "stf_canon", "staffcanon", RoleSchoolStaff, "sch_canon", "")

	locationVariants := []string{
		"cong truong",
		"Cổng trường",
		"cổng   trường.",
		"Cổng trường",
		"Sân sau",
		"sân sau",
		"san sau",
		"Thư viện",
		"Phòng y tế",
		"Nhà xe",
	}
	timeVariants := []string{
		"7h30 sáng",
		"8 giờ sáng",
		"buổi sáng",
		"14:30",
		"2h chiều",
		"tan học chiều",
		"8h tối",
		"buổi tối",
		"20:15",
		"nửa đêm",
	}

	for idx := range 10 {
		stu := seedCaseTestUser(
			t, st,
			fmt.Sprintf("stu_c_%d", idx),
			fmt.Sprintf("stuc%d", idx),
			RoleStudent,
			"sch_canon",
			fmt.Sprintf("KB-CAN%04d", idx),
		)
		if _, err := st.CreateCase(ctx, stu, CreateCaseInput{
			Category:         CategoryCyberbullying,
			IncidentLocation: locationVariants[idx],
			OccurredAt:       timeVariants[idx],
		}); err != nil {
			t.Fatal(err)
		}
	}

	hm, err := st.GetSchoolHeatmap(ctx, staff, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !hm.SufficientSample || hm.DistinctReporters != 10 {
		t.Fatalf("expected sufficient sample, got %+v", hm)
	}

	locCounts := make(map[string]int, len(hm.ByLocation))
	for _, b := range hm.ByLocation {
		locCounts[b.Key] = b.Count
	}
	if locCounts["Cổng trường"] != 4 || locCounts["Sân sau"] != 3 {
		t.Fatalf("expected canonical merged locations Cổng trường=4, Sân sau=3, got %+v", locCounts)
	}

	timeCounts := make(map[string]int, len(hm.ByTimeBucket))
	for _, b := range hm.ByTimeBucket {
		timeCounts[b.Key] = b.Count
	}
	if timeCounts["06-12"] != 3 || timeCounts["12-18"] != 3 || timeCounts["18-22"] != 3 {
		t.Fatalf("expected Vietnamese time buckets 06-12=3, 12-18=3, 18-22=3, got %+v", timeCounts)
	}
}

func TestMultiSchoolKWayMergePaginationAndCrossFieldTriage(t *testing.T) {
	t.Parallel()
	if lane := ClassifyLane(CreateCaseInput{
		Category:         CategoryOther,
		Description:      "Nhóm bạn đang vây đánh",
		IncidentLocation: "Nhà vệ sinh tầng 2",
		OccurredAt:       "ngay bây giờ",
	}); lane != LaneRed {
		t.Fatalf("expected cross-field active violence + imminent time -> LaneRed, got %q", lane)
	}

	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)

	seedCaseTestSchool(t, st, "sch_k1", "THPT K1", 240, 1440)
	seedCaseTestSchool(t, st, "sch_k2", "THPT K2", 240, 1440)
	seedCaseTestSchool(t, st, "sch_k3", "THPT K3", 240, 1440)
	cns := seedCaseTestUser(t, st, "cns_k", "cns_k", RoleCounselor, "", "")
	assignCounselorSchool(t, st, cns.ID, "sch_k1")
	assignCounselorSchool(t, st, cns.ID, "sch_k2")
	assignCounselorSchool(t, st, cns.ID, "sch_k3")

	stu1 := seedCaseTestUser(t, st, "stu_k1", "stu_k1", RoleStudent, "sch_k1", "KB-K111111")
	stu2 := seedCaseTestUser(t, st, "stu_k2", "stu_k2", RoleStudent, "sch_k2", "KB-K222222")
	stu3 := seedCaseTestUser(t, st, "stu_k3", "stu_k3", RoleStudent, "sch_k3", "KB-K333333")

	rows := []struct {
		id       string
		schoolID string
		stuID    string
		lane     string
		status   string
		slaDue   string
		created  string
	}{
		{"c_green", "sch_k1", stu1.ID, LaneGreen, CaseStatusNew, "", FormatTime(now.Add(-5 * time.Minute))},
		{"c_yellow_2", "sch_k2", stu2.ID, LaneYellow, CaseStatusNew, FormatTime(now.Add(2 * time.Hour)), FormatTime(now.Add(-4 * time.Minute))},
		{"c_red_2", "sch_k3", stu3.ID, LaneRed, CaseStatusNew, FormatTime(now.Add(15 * time.Minute)), FormatTime(now.Add(-3 * time.Minute))},
		{"c_orange_1", "sch_k2", stu2.ID, LaneOrange, CaseStatusNew, FormatTime(now.Add(30 * time.Minute)), FormatTime(now.Add(-2 * time.Minute))},
		{"c_red_1", "sch_k1", stu1.ID, LaneRed, CaseStatusNew, FormatTime(now.Add(10 * time.Minute)), FormatTime(now.Add(-1 * time.Minute))},
		{"c_yellow_1", "sch_k3", stu3.ID, LaneYellow, CaseStatusNew, FormatTime(now.Add(1 * time.Hour)), FormatTime(now.Add(-6 * time.Minute))},
		{"c_closed", "sch_k1", stu1.ID, LaneRed, CaseStatusClosed, FormatTime(now.Add(1 * time.Minute)), nowStr},
	}

	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for idx, r := range rows {
			resNote := ""
			if r.status == CaseStatusClosed {
				resNote = "Đã xử lý"
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, description, sla_due_at, resolution_note, created_at, updated_at)
				 VALUES (?, ?, ?, ?, 'KB-K000000', 'other', ?, ?, 'desc', ?, ?, ?, ?)`,
				r.id, fmt.Sprintf("KB-KM%04d", idx), r.schoolID, r.stuID, r.lane, r.status, r.slaDue, resNote, r.created, r.created,
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	gotAll, err := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{Status: CaseStatusNew, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"c_red_1", "c_red_2", "c_orange_1", "c_yellow_1", "c_yellow_2", "c_green"}
	if len(gotAll) != len(wantOrder) {
		t.Fatalf("len(gotAll)=%d, want %d", len(gotAll), len(wantOrder))
	}
	for i, wantID := range wantOrder {
		if gotAll[i].ID != wantID {
			t.Fatalf("index %d: got %q, want %q (all=%v)", i, gotAll[i].ID, wantID, gotAll)
		}
	}

	page, err := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{Status: CaseStatusNew, Offset: 2, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].ID != "c_orange_1" || page[1].ID != "c_yellow_1" {
		t.Fatalf("unexpected page [2:4]: %+v", page)
	}

	reds, err := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{Lane: LaneRed, Status: CaseStatusNew, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(reds) != 2 || reds[0].ID != "c_red_1" || reds[1].ID != "c_red_2" {
		t.Fatalf("unexpected lane+status merge: %+v", reds)
	}

	unfiltered, err := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(unfiltered) != 7 || unfiltered[len(unfiltered)-1].ID != "c_closed" {
		t.Fatalf("closed red case must sort after all active cases, got last=%+v", unfiltered[len(unfiltered)-1])
	}

	singleSchoolUnfiltered, err := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{SchoolID: "sch_k1", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(singleSchoolUnfiltered) != 3 || singleSchoolUnfiltered[0].ID != "c_red_1" || singleSchoolUnfiltered[1].ID != "c_green" || singleSchoolUnfiltered[2].ID != "c_closed" {
		t.Fatalf("single-school unfiltered must place closed red after active cases, got %+v", singleSchoolUnfiltered)
	}
}

func TestCaseMessageMultiTurnEscalationAndRedRateHeadroom(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_esc", "THPT Esc", 180, 1440)
	stu := seedCaseTestUser(t, st, "stu_esc", "stuesc", RoleStudent, "sch_esc", "KB-ESC1111")

	rooftopCase, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:         CategoryCyberbullying,
		Description:      "Các bạn nói xấu em",
		IncidentLocation: "Sân thượng khu B",
	})
	if err != nil || rooftopCase.Lane != LaneYellow {
		t.Fatalf("expected initial yellow case, got lane=%q err=%v", rooftopCase.Lane, err)
	}

	_, afterRedMsg, escalatedRed, err := st.AddCaseMessageWithEscalation(ctx, stu, rooftopCase.ID, "Tạm biệt mọi người, em muốn nhảy xuống")
	if err != nil || !escalatedRed || afterRedMsg.Lane != LaneRed {
		t.Fatalf("expected cross-context rooftop + jump intent to escalate Red, got lane=%q escalated=%v err=%v", afterRedMsg.Lane, escalatedRed, err)
	}

	yellowCase, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category: CategoryCyberbullying,
		Repeated: true,
	})
	if err != nil || yellowCase.Lane != LaneYellow {
		t.Fatalf("expected yellow repeated case, got lane=%q err=%v", yellowCase.Lane, err)
	}
	_, afterOrangeMsg, escalatedRed2, err := st.AddCaseMessageWithEscalation(ctx, stu, yellowCase.ID, "Mấy hôm nay em mất ngủ và sợ đi học quá")
	if err != nil || escalatedRed2 || afterOrangeMsg.Lane != LaneOrange {
		t.Fatalf("expected repeated case + fear message to escalate Orange, got lane=%q red=%v err=%v", afterOrangeMsg.Lane, escalatedRed2, err)
	}

	for range 3 {
		if _, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryOther}); err != nil {
			t.Fatalf("fill non-red quota: %v", err)
		}
	}
	if _, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryOther}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected 6th non-red case rate limited, got %v", err)
	}
	if redAfterQuota, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategorySelfHarm}); err != nil || redAfterQuota.Lane != LaneRed {
		t.Fatalf("expected red crisis case allowed under emergency headroom, got lane=%q err=%v", redAfterQuota.Lane, err)
	}
}

func TestListCounselorCasesLargeOffsetNoOverflow(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_ov1", "THPT OV1", 180, 1440)
	seedCaseTestSchool(t, st, "sch_ov2", "THPT OV2", 180, 1440)
	stu1 := seedCaseTestUser(t, st, "stu_ov1", "stuov1", RoleStudent, "sch_ov1", "KB-OV11111")
	stu2 := seedCaseTestUser(t, st, "stu_ov2", "stuov2", RoleStudent, "sch_ov2", "KB-OV22222")
	counselor := seedCaseTestUser(t, st, "cns_ov", "cnsov", RoleCounselor, "", "")
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, []string{"sch_ov1", "sch_ov2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCase(ctx, stu1, CreateCaseInput{Category: CategoryOther}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCase(ctx, stu2, CreateCaseInput{Category: CategoryOther}); err != nil {
		t.Fatal(err)
	}

	got, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{
		Limit:  50,
		Offset: math.MaxInt,
	})
	if err != nil {
		t.Fatalf("ListCounselorCases(MaxInt offset) error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListCounselorCases(MaxInt offset) len = %d, want 0", len(got))
	}

	gotNeg, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{
		Limit:  50,
		Offset: -10,
	})
	if err != nil || len(gotNeg) != 2 {
		t.Fatalf("ListCounselorCases(negative offset) = (len=%d, err=%v), want (2, nil)", len(gotNeg), err)
	}

	directMerge, err := st.listCounselorCasesMultiSchoolMerge(ctx, []string{"sch_ov1", "sch_ov2"}, "", "", "", 50, math.MaxInt)
	if err != nil || len(directMerge) != 0 {
		t.Fatalf("listCounselorCasesMultiSchoolMerge(MaxInt offset) = (len=%d, err=%v), want (0, nil)", len(directMerge), err)
	}
}

func TestDeleteStudentClosedCaseRequiresCodeAndCleansEvidence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_del", "THPT Xoa Ho So", 180, 1440)
	owner := seedCaseTestUser(t, st, "stu_del_owner", "studelowner", RoleStudent, "sch_del", "KB-DEL1111")
	other := seedCaseTestUser(t, st, "stu_del_other", "studelother", RoleStudent, "sch_del", "KB-DEL2222")
	counselor := seedCaseTestUser(t, st, "cns_del", "cnsdel", RoleCounselor, "", "")

	created, err := st.CreateCase(ctx, owner, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "Can xoa sau khi dong",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddCaseMessage(ctx, owner, created.ID, "Tin nhan trong ho so"); err != nil {
		t.Fatal(err)
	}
	att, _, err := st.AddCaseAttachment(ctx, owner, created.ID, AddAttachmentInput{
		MIMEType:     "text/plain",
		MetadataNote: "ghi chu tep",
		Content:      []byte("bang chung luu tru cho ho so"),
	})
	if err != nil {
		t.Fatal(err)
	}
	evidenceFilePath := filepath.Join(dir, "evidence", created.ID, att.ID)
	if _, err := os.Stat(evidenceFilePath); err != nil {
		t.Fatalf("expected evidence file on disk before delete: %v", err)
	}

	if _, err := st.DeleteStudentCase(ctx, owner, created.ID, created.CaseCode); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition deleting open case, got %v", err)
	}

	if _, err := st.CloseStudentCase(ctx, owner, created.ID, "Da xong"); err != nil {
		t.Fatal(err)
	}

	if _, err := st.DeleteStudentCase(ctx, other, created.ID, created.CaseCode); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner, got %v", err)
	}
	if _, err := st.DeleteStudentCase(ctx, counselor, created.ID, created.CaseCode); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for counselor, got %v", err)
	}
	if _, err := st.DeleteStudentCase(ctx, owner, created.ID, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for empty confirm code, got %v", err)
	}
	if _, err := st.DeleteStudentCase(ctx, owner, created.ID, "KB-WRONG999"); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for mismatched confirm code, got %v", err)
	}
	if _, err := os.Stat(evidenceFilePath); err != nil {
		t.Fatalf("expected evidence file untouched after rejected delete: %v", err)
	}

	deleted, err := st.DeleteStudentCase(ctx, owner, created.ID, "  "+strings.ToLower(created.CaseCode)+"  ")
	if err != nil {
		t.Fatalf("DeleteStudentCase failed: %v", err)
	}
	if deleted.ID != created.ID || deleted.CaseCode != created.CaseCode {
		t.Fatalf("unexpected deleted case: %+v", deleted)
	}

	if _, err := st.GetStudentCaseDetail(ctx, owner.ID, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	remaining, err := st.ListStudentCases(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 remaining cases, got %d", len(remaining))
	}
	if _, err := os.Stat(evidenceFilePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected evidence file removed after delete, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "evidence", created.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected case evidence dir removed after delete, got err=%v", err)
	}

	logs, err := st.ListAuditLogs(ctx, "case", created.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	foundDeleteLog := false
	for _, entry := range logs {
		if entry.Action == "case_deleted_by_student" {
			foundDeleteLog = true
		}
	}
	if !foundDeleteLog {
		t.Fatalf("expected case_deleted_by_student audit log, got %+v", logs)
	}
}

func TestDeleteCaseDoesNotResetRateLimitMonotonicAndSimultaneousClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_rl", "THPT RL", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_rl", "sturl", RoleStudent, "sch_rl", "KB-RL1111")
	coun := seedCaseTestUser(t, st, "coun_rl", "counrl", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, coun.ID, "sch_rl")

	var first Case
	prevCreated := ""
	for i := 0; i < caseRateLimit; i++ {
		created, createErr := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryOther})
		if createErr != nil {
			t.Fatalf("CreateCase(%d) err = %v", i, createErr)
		}
		if prevCreated != "" && created.CreatedAt <= prevCreated {
			t.Fatalf("expected strictly monotonic case created_at: prev=%q cur=%q", prevCreated, created.CreatedAt)
		}
		prevCreated = created.CreatedAt
		if i == 0 {
			first = created
		}
	}
	if _, err := st.CloseStudentCase(ctx, stu, first.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteStudentCase(ctx, stu, first.ID, first.CaseCode); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryOther}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("DeleteStudentCase must not reset CreateCase rate limit: err=%v", err)
	}

	stu2 := seedCaseTestUser(t, st, "stu_rl2", "sturl2", RoleStudent, "sch_rl", "KB-RL2222")
	openCase, err := st.CreateCase(ctx, stu2, CreateCaseInput{Category: CategoryOther})
	if err != nil {
		t.Fatal(err)
	}
	futureTS := FormatTime(time.Now().UTC().Add(10 * time.Second))
	if _, err := st.DB().ExecContext(ctx, `UPDATE cases SET updated_at = ? WHERE id = ?`, futureTS, openCase.ID); err != nil {
		t.Fatal(err)
	}
	msg1, _, err := st.AddCaseMessage(ctx, stu2, openCase.ID, "first msg")
	if err != nil {
		t.Fatal(err)
	}
	msg2, _, err := st.AddCaseMessage(ctx, stu2, openCase.ID, "second msg")
	if err != nil {
		t.Fatal(err)
	}
	if msg1.CreatedAt <= futureTS || msg2.CreatedAt <= msg1.CreatedAt {
		t.Fatalf("expected strictly monotonic message timestamps past futureTS=%q: m1=%q m2=%q", futureTS, msg1.CreatedAt, msg2.CreatedAt)
	}

	closedStatus := CaseStatusClosed
	redLane := LaneRed
	resNote := "Resolved and closed"
	upd, err := st.UpdateCounselorCaseWithResult(ctx, coun, openCase.ID, CounselorCasePatch{
		Status:         &closedStatus,
		Lane:           &redLane,
		LaneReason:     "retrospective severity tag",
		ResolutionNote: &resNote,
	})
	if err != nil {
		t.Fatalf("simultaneous close+red err = %v", err)
	}
	if upd.Case.Status != CaseStatusClosed || upd.Case.SLADueAt != "" || upd.EscalatedToRed {
		t.Fatalf("simultaneous close+red must clear SLA and not fire EscalatedToRed: %+v", upd)
	}
}

func TestAttachmentStrictMIMESniffingAndMetadataNoteSafety(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_mime", "THPT MIME", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_mime", "stumime", RoleStudent, "sch_mime", "KB-MM1111")
	c, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}

	rawBinary := []byte{0x00, 0x01, 0x02, 0x03, 0x7F, 0x45, 0x4C, 0x46, 0x00, 0x00}
	if _, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType: "application/octet-stream",
		Content:  rawBinary,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("raw binary octet-stream must be rejected, got %v", err)
	}

	if _, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  []byte("plain text pretending to be png"),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("mismatched mime_type must be rejected, got %v", err)
	}

	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	canonicalAtt, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType: "application/octet-stream",
		Content:  pngBytes,
	})
	if err != nil {
		t.Fatalf("png with generic octet-stream hint err = %v", err)
	}
	if canonicalAtt.MIMEType != "image/png" {
		t.Fatalf("expected canonical server-detected image/png persisted, got %q", canonicalAtt.MIMEType)
	}

	metaAtt, _, err := st.AddCaseAttachment(ctx, stu, c.ID, AddAttachmentInput{
		MIMEType:   "application/octet-stream",
		SHA256Hash: strings.Repeat("1", 64),
	})
	if err != nil || metaAtt.MIMEType != "application/octet-stream" || metaAtt.FilePath != "" {
		t.Fatalf("metadata-only octet-stream attachment failed: att=%+v err=%v", metaAtt, err)
	}

	c2, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}
	blockedAtt, escCase, escalated, err := st.AddCaseAttachmentWithEscalation(ctx, stu, c2.ID, AddAttachmentInput{
		MIMEType:     "image/png",
		MetadataNote: "Đây là ảnh nhạy cảm bạn ấy dọa phát tán",
		Content:      pngBytes,
	})
	if err != nil {
		t.Fatalf("metadata_note sensitive attachment err = %v", err)
	}
	if !blockedAtt.SensitiveUnder18 || blockedAtt.FilePath != "" || !escalated || escCase.Lane != LaneRed {
		t.Fatalf("metadata_note intimate media must block disk storage and escalate red: att=%+v case=%+v esc=%v", blockedAtt, escCase, escalated)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "evidence", c2.ID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected zero disk files for metadata_note blocked attachment, statErr=%v", statErr)
	}
}

func TestVietnameseTimeBucketsAndHeatmapUnknownHandling(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"12h tối":            "22-06",
		"lớp 10H":            "unknown",
		"10học":              "unknown",
		"lớp 10H buổi chiều": "12-18",
		"phòng 10H 14h30":    "12-18",
	}
	for input, want := range cases {
		if got := classifyTimeBucket(input); got != want {
			t.Fatalf("classifyTimeBucket(%q) = %q, want %q", input, got, want)
		}
	}

	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedCaseTestSchool(t, st, "sch_unk", "THPT Unk", 240, 1440)
	staff := seedCaseTestUser(t, st, "stf_unk", "stfunk", RoleSchoolStaff, "sch_unk", "")

	for i := 0; i < HeatmapMinReporters; i++ {
		stu := seedCaseTestUser(t, st, fmt.Sprintf("stu_unk_%d", i), fmt.Sprintf("stuunk%d", i), RoleStudent, "sch_unk", fmt.Sprintf("KB-U%05d", i))
		loc := "!!!"
		if i == 0 {
			loc = ""
		}
		if _, err := st.CreateCase(ctx, stu, CreateCaseInput{
			Category:         CategoryCyberbullying,
			IncidentLocation: loc,
		}); err != nil {
			t.Fatal(err)
		}
	}
	hm, err := st.GetSchoolHeatmapForSchool(ctx, staff, "", 30)
	if err != nil {
		t.Fatal(err)
	}
	if !hm.SufficientSample || len(hm.ByLocation) != 1 || hm.ByLocation[0].Key != "unknown" {
		t.Fatalf("punctuation-only locations must aggregate under display label \"unknown\", got %+v", hm.ByLocation)
	}
}

func TestCloseStudentCaseClearsSLADueAt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_close_sla", "THPT Close SLA", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_close_sla", "stuclosesla", RoleStudent, "sch_close_sla", "KB-CS1111")

	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryPhysicalAssault,
		Description: "Bạn đẩy em ở hành lang",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.SLADueAt == "" {
		t.Fatalf("expected non-empty SLADueAt for open orange case, got %+v", created)
	}

	closed, err := st.CloseStudentCase(ctx, stu, created.ID, "Đã ổn hơn")
	if err != nil {
		t.Fatalf("CloseStudentCase error = %v", err)
	}
	if closed.Status != CaseStatusClosed || closed.SLADueAt != "" {
		t.Fatalf("CloseStudentCase must clear SLADueAt: status=%q sla_due_at=%q", closed.Status, closed.SLADueAt)
	}

	detail, err := st.GetStudentCaseDetail(ctx, stu.ID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Case.SLADueAt != "" {
		t.Fatalf("persisted closed case still has sla_due_at=%q", detail.Case.SLADueAt)
	}
}

func TestAddCaseAttachmentMonotonicSensitiveBlockedAndMIMEAliases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_mono_att", "THPT Mono Att", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_mono_att", "stumonoatt", RoleStudent, "sch_mono_att", "KB-MA1111")

	aliasCases := map[string]string{
		"image/jpg":           "image/jpeg",
		"image/apng":          "image/png",
		"image/heic-sequence": "image/heic",
		"image/heif-sequence": "image/heif",
		"audio/x-m4a":         "audio/mp4",
	}
	for input, want := range aliasCases {
		got, aliasErr := normalizeAndValidateAttachmentMIME(input)
		if aliasErr != nil || got != want {
			t.Fatalf("normalizeAndValidateAttachmentMIME(%q) = (%q, %v), want (%q, nil)", input, got, aliasErr, want)
		}
	}

	cAlias, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryOther})
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	aliasAtt, _, err := st.AddCaseAttachment(ctx, stu, cAlias.ID, AddAttachmentInput{
		MIMEType: "image/apng",
		Content:  pngBytes,
	})
	if err != nil || aliasAtt.MIMEType != "image/png" {
		t.Fatalf("image/apng upload = (%+v, %v), want image/png", aliasAtt, err)
	}

	cCross, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryOther,
		Description: "Em muốn trao đổi thêm",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddCaseMessage(ctx, stu, cCross.ID, "Nhóm bạn đang vây đánh"); err != nil {
		t.Fatal(err)
	}

	tempPath := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(tempPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pngBytes)
	streamed := &StreamedAttachmentContent{
		Size:       int64(len(pngBytes)),
		SHA256Hash: hex.EncodeToString(sum[:]),
		SniffHead:  pngBytes,
		TempPath:   tempPath,
	}

	type attResult struct {
		att       CaseAttachment
		updCase   Case
		escalated bool
		err       error
	}
	resCh := make(chan attResult, 1)

	st.writeSem <- struct{}{}
	go func() {
		att, upd, esc, addErr := st.AddCaseAttachmentWithEscalation(ctx, stu, cCross.ID, AddAttachmentInput{
			MIMEType:     "image/png",
			MetadataNote: "ngay bây giờ",
			Streamed:     streamed,
		})
		resCh <- attResult{att: att, updCase: upd, escalated: esc, err: addErr}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, statErr := os.Stat(tempPath); errors.Is(statErr, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			<-st.writeSem
			t.Fatal("timed out waiting for preSensitive cleanup of streamed temp file")
		}
		time.Sleep(time.Millisecond)
	}

	baseTime := time.Now().UTC().Add(time.Minute)
	for i := 0; i < caseMsgCrisisLookback; i++ {
		if _, execErr := st.db.ExecContext(
			ctx,
			`INSERT INTO case_messages (id, case_id, sender_id, sender_role, body, created_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("msg_shift_%d", i),
			cCross.ID,
			stu.ID,
			RoleStudent,
			"em gửi thêm tin nhắn bình thường",
			FormatTime(baseTime.Add(time.Duration(i+1)*time.Second)),
		); execErr != nil {
			<-st.writeSem
			t.Fatal(execErr)
		}
	}
	<-st.writeSem

	res := <-resCh
	if res.err != nil {
		t.Fatalf("AddCaseAttachmentWithEscalation error = %v", res.err)
	}
	if !res.att.SensitiveUnder18 || res.att.FilePath != "" || !res.escalated || res.updCase.Lane != LaneRed {
		t.Fatalf("preSensitive latch failed after lookback shift: att=%+v case=%+v escalated=%v", res.att, res.updCase, res.escalated)
	}

	mismatchTemp := filepath.Join(dir, ".att-stage-mismatch")
	textBytes := []byte("plain text pretending to be png")
	if err := os.WriteFile(mismatchTemp, textBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	textSum := sha256.Sum256(textBytes)
	mismatchStreamed := &StreamedAttachmentContent{
		Size:       int64(len(textBytes)),
		SHA256Hash: hex.EncodeToString(textSum[:]),
		SniffHead:  textBytes,
		TempPath:   mismatchTemp,
	}
	if _, _, err := st.AddCaseAttachment(ctx, stu, cAlias.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Streamed: mismatchStreamed,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("MIME mismatch err = %v, want ErrValidation", err)
	}
	if _, statErr := os.Stat(mismatchTemp); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected MIME mismatch temp file cleaned up, stat err = %v", statErr)
	}

	orphanPath := filepath.Join(dir, ".att-stage-orphan-startup")
	if err := os.WriteFile(orphanPath, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if _, statErr := os.Stat(orphanPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected orphaned .att-stage-* file cleaned on startup, stat err = %v", statErr)
	}
}

func TestStudentReopenClosedCase(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	seedCaseTestSchool(t, st, "sch_reopen", "THCS Reopen", 240, 1440)
	stuOwner := seedCaseTestUser(t, st, "stu_reopen_1", "reopen1", RoleStudent, "sch_reopen", "HS-R1")
	stuOther := seedCaseTestUser(t, st, "stu_reopen_2", "reopen2", RoleStudent, "sch_reopen", "HS-R2")
	counselor1 := seedCaseTestUser(t, st, "cns_reopen_1", "cns_r1", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, counselor1.ID, "sch_reopen")

	greenCase, err := st.CreateCase(ctx, stuOwner, CreateCaseInput{
		Category:    CategoryIsolation,
		SaveOnly:    true,
		Description: "Nhóm lớp cô lập em mấy hôm nay",
	})
	if err != nil {
		t.Fatal(err)
	}
	if greenCase.Lane != LaneGreen {
		t.Fatalf("expected green lane for save_only case, got %q", greenCase.Lane)
	}

	if _, err := st.ReopenStudentCase(ctx, stuOwner, greenCase.ID, ReopenCaseInput{}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition reopening open case, got %v", err)
	}

	closedGreen, err := st.CloseStudentCase(ctx, stuOwner, greenCase.ID, "Tạm ổn rồi")
	if err != nil {
		t.Fatal(err)
	}
	if closedGreen.Status != CaseStatusClosed {
		t.Fatalf("status = %q, want %q", closedGreen.Status, CaseStatusClosed)
	}

	if _, err := st.ReopenStudentCase(ctx, stuOther, greenCase.ID, ReopenCaseInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner student, got %v", err)
	}
	if _, err := st.ReopenStudentCase(ctx, counselor1, greenCase.ID, ReopenCaseInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for counselor, got %v", err)
	}

	reopenedRes, err := st.ReopenStudentCase(ctx, stuOwner, greenCase.ID, ReopenCaseInput{})
	if err != nil {
		t.Fatalf("ReopenStudentCase: %v", err)
	}
	if reopenedRes.Detail.Case.Status != CaseStatusNew {
		t.Fatalf("status = %q, want %q", reopenedRes.Detail.Case.Status, CaseStatusNew)
	}
	if !reopenedRes.Detail.Case.Repeated {
		t.Fatal("expected repeated = true after reopen")
	}
	if reopenedRes.Detail.Case.Lane != LaneYellow {
		t.Fatalf("lane = %q, want %q", reopenedRes.Detail.Case.Lane, LaneYellow)
	}
	if reopenedRes.Detail.Case.ClosedAt != "" {
		t.Fatalf("expected empty closed_at, got %q", reopenedRes.Detail.Case.ClosedAt)
	}
	if reopenedRes.Detail.Case.ResolutionNote != "" {
		t.Fatalf("expected empty resolution_note, got %q", reopenedRes.Detail.Case.ResolutionNote)
	}
	if reopenedRes.Detail.Case.SLADueAt == "" {
		t.Fatal("expected sla_due_at to be recomputed")
	}
	if reopenedRes.Message.Body != defaultStudentReopenMessage || reopenedRes.Message.SenderRole != RoleStudent {
		t.Fatalf("unexpected reopen message: %+v", reopenedRes.Message)
	}
	if len(reopenedRes.Detail.Messages) != 1 || reopenedRes.Detail.Messages[0].ID != reopenedRes.Message.ID {
		t.Fatalf("expected reopen message in detail messages, got %+v", reopenedRes.Detail.Messages)
	}

	followMsg, _, err := st.AddCaseMessage(ctx, stuOwner, greenCase.ID, "Chiều nay nhóm đó lại chặn đường")
	if err != nil {
		t.Fatalf("AddCaseMessage after reopen: %v", err)
	}
	if followMsg.Body == "" {
		t.Fatal("expected non-empty follow-up message")
	}

	if _, err := st.CloseStudentCase(ctx, stuOwner, greenCase.ID, "Đóng tạm lần 2"); err != nil {
		t.Fatal(err)
	}
	redRes, err := st.ReopenStudentCase(ctx, stuOwner, greenCase.ID, ReopenCaseInput{
		Note:           "Họ đứng đợi ngay cổng trường",
		ImminentDanger: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if redRes.Detail.Case.Lane != LaneRed || !redRes.Detail.Case.ImminentDanger {
		t.Fatalf("expected red lane and imminent_danger=true, got %+v", redRes.Detail.Case)
	}
	if redRes.Message.Body != "Họ đứng đợi ngay cổng trường" {
		t.Fatalf("reopen message = %q", redRes.Message.Body)
	}

	inProgressCase, err := st.CreateCase(ctx, stuOwner, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "Bị nhắn tin đe dọa",
	})
	if err != nil {
		t.Fatal(err)
	}
	acceptedStatus := CaseStatusAccepted
	if _, err := st.UpdateCounselorCase(ctx, counselor1, inProgressCase.ID, CounselorCasePatch{
		Status:     &acceptedStatus,
		AssignedTo: &counselor1.ID,
	}); err != nil {
		t.Fatal(err)
	}
	closedStatus := CaseStatusClosed
	resolutionText := "Đã trao đổi hai bên"
	if _, err := st.UpdateCounselorCase(ctx, counselor1, inProgressCase.ID, CounselorCasePatch{
		Status:         &closedStatus,
		ResolutionNote: &resolutionText,
	}); err != nil {
		t.Fatal(err)
	}

	reopenedAssigned, err := st.ReopenStudentCase(ctx, stuOwner, inProgressCase.ID, ReopenCaseInput{
		Note: "Em sợ đến trường quá",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reopenedAssigned.Detail.Case.Status != CaseStatusInProgress {
		t.Fatalf("expected %q for active assigned counselor, got %q", CaseStatusInProgress, reopenedAssigned.Detail.Case.Status)
	}
	if reopenedAssigned.Detail.Case.AssignedTo != counselor1.ID {
		t.Fatalf("expected assigned_to preserved (%q), got %q", counselor1.ID, reopenedAssigned.Detail.Case.AssignedTo)
	}
	if reopenedAssigned.Detail.Case.AssignedToName != "" {
		t.Fatalf("student case detail must not expose assigned_to_name, got %q", reopenedAssigned.Detail.Case.AssignedToName)
	}
	if reopenedAssigned.Detail.Case.Lane != LaneOrange {
		t.Fatalf("expected orange lane on fear note, got %q", reopenedAssigned.Detail.Case.Lane)
	}

	if _, err := st.CloseStudentCase(ctx, stuOwner, inProgressCase.ID, "Đóng trước khi vô hiệu hóa TVV"); err != nil {
		t.Fatal(err)
	}
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE users SET status = 'disabled' WHERE id = ?`, counselor1.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reopenedStale, err := st.ReopenStudentCase(ctx, stuOwner, inProgressCase.ID, ReopenCaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if reopenedStale.Detail.Case.Status != CaseStatusNew || reopenedStale.Detail.Case.AssignedTo != "" {
		t.Fatalf("expected stale disabled counselor cleared and status reset to new, got status=%q assigned_to=%q", reopenedStale.Detail.Case.Status, reopenedStale.Detail.Case.AssignedTo)
	}
	if reopenedStale.Detail.Case.Lane != LaneOrange {
		t.Fatalf("expected lane not downgraded from orange, got %q", reopenedStale.Detail.Case.Lane)
	}

	logs, err := st.ListAuditLogs(ctx, "case", greenCase.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	hasReopenAudit := false
	for _, entry := range logs {
		if entry.Action == "case_reopened_by_student" {
			hasReopenAudit = true
			break
		}
	}
	if !hasReopenAudit {
		t.Fatalf("missing case_reopened_by_student audit log in %+v", logs)
	}
}

func TestCounselorCasesDeferredJoinAndMultiSchoolStreamingHeapEquivalence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	multiCounselor := seedCaseTestUser(t, st, "usr_cns_multi", "cns_multi", RoleCounselor, "", "")
	wideCounselor := seedCaseTestUser(t, st, "usr_cns_wide", "cns_wide", RoleCounselor, "", "")
	assignee := seedCaseTestUser(t, st, "usr_cns_assign", "Counselor Assignee", RoleCounselor, "", "")

	const mergeSchools = 6
	const wideSchools = 34
	schoolIDs := make([]string, wideSchools)
	for i := 0; i < wideSchools; i++ {
		sid := fmt.Sprintf("sch_heap_%02d", i)
		schoolIDs[i] = sid
		seedCaseTestSchool(t, st, sid, fmt.Sprintf("School %02d", i), 240, 1440)
		seedCaseTestUser(t, st, fmt.Sprintf("usr_stu_h_%02d", i), fmt.Sprintf("stu_h_%02d", i), RoleStudent, sid, fmt.Sprintf("KB-H%05d", i))
		seedCaseTestCounselorSchool(t, st, wideCounselor.ID, sid)
		if i < mergeSchools {
			seedCaseTestCounselorSchool(t, st, multiCounselor.ID, sid)
		}
	}

	lanes := []string{LaneRed, LaneOrange, LaneYellow, LaneGreen}
	statuses := []string{CaseStatusNew, CaseStatusAccepted, CaseStatusInProgress, CaseStatusClosed}
	baseTime := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)

	err = st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		caseSeq := 0
		insertCaseRow := func(schoolIdx int, lane, status, slaDueAt, createdAt string, withAssignee bool) error {
			caseSeq++
			sid := schoolIDs[schoolIdx]
			repID := fmt.Sprintf("usr_stu_h_%02d", schoolIdx)
			anonCode := fmt.Sprintf("KB-H%05d", schoolIdx)
			var assignedTo sql.NullString
			if withAssignee {
				assignedTo = sql.NullString{String: assignee.ID, Valid: true}
			}
			var resolutionNote string
			var closedAt sql.NullString
			if status == CaseStatusClosed {
				resolutionNote = "resolved"
				closedAt = sql.NullString{String: createdAt, Valid: true}
				slaDueAt = ""
			}
			_, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO cases (
					id, case_code, school_id, reporter_id, reporter_anon_code,
					category, lane, status, assigned_to, description,
					sla_due_at, resolution_note, created_at, updated_at, closed_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				fmt.Sprintf("case_h_%04d", caseSeq),
				fmt.Sprintf("KB-C%05d", caseSeq),
				sid,
				repID,
				anonCode,
				CategoryOther,
				lane,
				status,
				assignedTo,
				fmt.Sprintf("case payload %d", caseSeq),
				slaDueAt,
				resolutionNote,
				createdAt,
				createdAt,
				closedAt,
			)
			return execErr
		}

		for round := 0; round < 10; round++ {
			for sIdx := 0; sIdx < mergeSchools; sIdx++ {
				lane := lanes[(round+sIdx)%len(lanes)]
				status := statuses[(round*3+sIdx)%len(statuses)]
				ts := FormatTime(baseTime.Add(time.Duration(round*5+(sIdx%2)) * time.Minute))
				sla := ""
				if lane != LaneGreen && status != CaseStatusClosed {
					sla = FormatTime(baseTime.Add(time.Duration(round*10+(sIdx%3)*5) * time.Minute))
				}
				if err := insertCaseRow(sIdx, lane, status, sla, ts, (round+sIdx)%2 == 0); err != nil {
					return err
				}
			}
		}

		tiedTS := FormatTime(baseTime.Add(2 * time.Minute))
		tiedSLA := FormatTime(baseTime.Add(15 * time.Minute))
		for sIdx := mergeSchools - 1; sIdx >= 0; sIdx-- {
			if err := insertCaseRow(sIdx, LaneOrange, CaseStatusNew, tiedSLA, tiedTS, true); err != nil {
				return err
			}
		}

		for sIdx := mergeSchools; sIdx < wideSchools; sIdx++ {
			lane := lanes[sIdx%len(lanes)]
			status := statuses[sIdx%len(statuses)]
			ts := FormatTime(baseTime.Add(time.Duration(sIdx) * time.Minute))
			sla := ""
			if lane != LaneGreen && status != CaseStatusClosed {
				sla = FormatTime(baseTime.Add(time.Duration(sIdx*3) * time.Minute))
			}
			if err := insertCaseRow(sIdx, lane, status, sla, ts, sIdx%2 == 0); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed cases failed: %v", err)
	}

	queryFullSQLOrder := func(targetSchools []string, laneFilter, statusFilter string) []string {
		t.Helper()
		placeholders := make([]string, len(targetSchools))
		args := make([]any, 0, len(targetSchools)+2)
		for i, sid := range targetSchools {
			placeholders[i] = "?"
			args = append(args, sid)
		}
		q := `SELECT id FROM cases WHERE school_id IN (` + strings.Join(placeholders, ",") + `)`
		if laneFilter != "" {
			q += ` AND lane_rank = ?`
			args = append(args, lanePriorityRank(laneFilter))
		}
		if statusFilter != "" {
			q += ` AND status = ?`
			args = append(args, statusFilter)
		}
		q += caseTriageOrder
		rows, qErr := st.readerDB().QueryContext(ctx, q, args...)
		if qErr != nil {
			t.Fatalf("reference SQL query failed: %v", qErr)
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if scanErr := rows.Scan(&id); scanErr != nil {
				t.Fatalf("scan reference id: %v", scanErr)
			}
			ids = append(ids, id)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			t.Fatalf("reference rows err: %v", rowsErr)
		}
		return ids
	}

	assertIDsEqual := func(label string, gotCases []Case, wantIDs []string) {
		t.Helper()
		if len(gotCases) != len(wantIDs) {
			t.Fatalf("%s len = %d, want %d", label, len(gotCases), len(wantIDs))
		}
		for i := range wantIDs {
			if gotCases[i].ID != wantIDs[i] {
				t.Fatalf("%s[%d] = %s, want %s", label, i, gotCases[i].ID, wantIDs[i])
			}
			if gotCases[i].AssignedTo == assignee.ID && gotCases[i].AssignedToName != assignee.Name {
				t.Fatalf("%s[%d] assigned_to_name = %q, want %q", label, i, gotCases[i].AssignedToName, assignee.Name)
			}
		}
	}

	filters := []struct {
		name   string
		lane   string
		status string
	}{
		{name: "all"},
		{name: "lane_orange", lane: LaneOrange},
		{name: "status_new", status: CaseStatusNew},
		{name: "lane_orange_status_new", lane: LaneOrange, status: CaseStatusNew},
	}

	singleSchoolExpected := queryFullSQLOrder(schoolIDs[:1], "", "")
	for _, f := range filters {
		wantSingle := queryFullSQLOrder(schoolIDs[:1], f.lane, f.status)
		for _, page := range [][2]int{{3, 1}, {4, 2}, {5, len(wantSingle) + 3}} {
			limit, offset := page[0], page[1]
			got, listErr := st.ListCounselorCases(ctx, multiCounselor, CounselorCaseFilter{
				SchoolID: schoolIDs[0],
				Lane:     f.lane,
				Status:   f.status,
				Limit:    limit,
				Offset:   offset,
			})
			if listErr != nil {
				t.Fatalf("single-school deferred join (%s limit=%d offset=%d) error: %v", f.name, limit, offset, listErr)
			}
			var wantSlice []string
			if offset < len(wantSingle) {
				wantSlice = wantSingle[offset:min(len(wantSingle), offset+limit)]
			}
			assertIDsEqual(fmt.Sprintf("single/%s/l%d/o%d", f.name, limit, offset), got, wantSlice)
		}
	}
	if len(singleSchoolExpected) < 5 {
		t.Fatalf("expected at least 5 cases in first school, got %d", len(singleSchoolExpected))
	}

	mergeSchoolSlice := schoolIDs[:mergeSchools]
	for _, f := range filters {
		wantMerge := queryFullSQLOrder(mergeSchoolSlice, f.lane, f.status)
		for _, page := range [][2]int{{5, 0}, {7, 4}, {12, 10}, {8, len(wantMerge) + 5}} {
			limit, offset := page[0], page[1]
			got, listErr := st.ListCounselorCases(ctx, multiCounselor, CounselorCaseFilter{
				Lane:   f.lane,
				Status: f.status,
				Limit:  limit,
				Offset: offset,
			})
			if listErr != nil {
				t.Fatalf("multi-school streaming heap (%s limit=%d offset=%d) error: %v", f.name, limit, offset, listErr)
			}
			var wantSlice []string
			if offset < len(wantMerge) {
				wantSlice = wantMerge[offset:min(len(wantMerge), offset+limit)]
			}
			assertIDsEqual(fmt.Sprintf("merge/%s/l%d/o%d", f.name, limit, offset), got, wantSlice)
		}

		var keysetIDs []string
		afterID := ""
		for {
			page, pageErr := st.ListCounselorCases(ctx, multiCounselor, CounselorCaseFilter{
				Lane:    f.lane,
				Status:  f.status,
				Limit:   6,
				AfterID: afterID,
			})
			if pageErr != nil {
				t.Fatalf("multi-school keyset (%s after=%q) error: %v", f.name, afterID, pageErr)
			}
			if len(page) == 0 {
				break
			}
			for _, item := range page {
				keysetIDs = append(keysetIDs, item.ID)
			}
			afterID = page[len(page)-1].ID
		}
		if len(keysetIDs) != len(wantMerge) {
			t.Fatalf("multi-school keyset (%s) count = %d, want %d", f.name, len(keysetIDs), len(wantMerge))
		}
		for i := range wantMerge {
			if keysetIDs[i] != wantMerge[i] {
				t.Fatalf("multi-school keyset (%s)[%d] = %s, want %s", f.name, i, keysetIDs[i], wantMerge[i])
			}
		}
	}

	for _, f := range filters {
		wantWide := queryFullSQLOrder(schoolIDs, f.lane, f.status)
		for _, page := range [][2]int{{10, 0}, {10, 7}} {
			limit, offset := page[0], page[1]
			got, listErr := st.ListCounselorCases(ctx, wideCounselor, CounselorCaseFilter{
				Lane:   f.lane,
				Status: f.status,
				Limit:  limit,
				Offset: offset,
			})
			if listErr != nil {
				t.Fatalf("wide IN fallback (%s limit=%d offset=%d) error: %v", f.name, limit, offset, listErr)
			}
			var wantSlice []string
			if offset < len(wantWide) {
				wantSlice = wantWide[offset:min(len(wantWide), offset+limit)]
			}
			assertIDsEqual(fmt.Sprintf("wide/%s/l%d/o%d", f.name, limit, offset), got, wantSlice)
		}
	}
}

func TestHeatmapSingleflightAndStaffCaseDetailPreservation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seedCaseTestSchool(t, st, "sch_sf_hm", "THPT Singleflight", 240, 1440)
	staff := seedCaseTestUser(t, st, "usr_stf_sf_hm", "stf_sf_hm", RoleSchoolStaff, "sch_sf_hm", "")
	counselor := seedCaseTestUser(t, st, "usr_cns_sf_hm", "cns_sf_hm", RoleCounselor, "", "")
	seedCaseTestCounselorSchool(t, st, counselor.ID, "sch_sf_hm")

	var escalatedCaseID string
	for i := 0; i < 12; i++ {
		stu := seedCaseTestUser(t, st, fmt.Sprintf("usr_stu_sf_%d", i), fmt.Sprintf("stu_sf_%d", i), RoleStudent, "sch_sf_hm", fmt.Sprintf("KB-SF%04d", i))
		created, cErr := st.CreateCase(ctx, stu, CreateCaseInput{
			Category:         CategoryCyberbullying,
			Description:      "Repeated harassment near gate",
			IncidentLocation: "Main Gate",
			OccurredAt:       "2026-02-01T10:00:00Z",
		})
		if cErr != nil {
			t.Fatalf("CreateCase(%d) failed: %v", i, cErr)
		}
		if i == 0 {
			escalatedCaseID = created.ID
			escalate := true
			if _, uErr := st.UpdateCounselorCase(ctx, counselor, created.ID, CounselorCasePatch{EscalatedToSchool: &escalate}); uErr != nil {
				t.Fatalf("escalate case failed: %v", uErr)
			}
		}
	}

	snapExt, ok := st.syncExternalStamp(cacheDomainHeatmap)
	if !ok {
		t.Fatal("expected cacheable heatmap state")
	}
	flightKey := summaryFlightKey{
		schoolID:  "sch_sf_hm",
		days:      30,
		extGen:    snapExt,
		epoch:     st.globalHeatmapEpoch.Load(),
		scopedVer: st.readCache.schoolHeatmapVer.get("sch_sf_hm"),
	}
	sentinel := SchoolHeatmap{
		SchoolID:          "sch_sf_hm",
		Days:              30,
		MinReporters:      HeatmapMinReporters,
		SufficientSample:  true,
		DistinctReporters: 42,
		TotalCases:        77,
		ByLocation:        []HeatmapBucket{{Key: "Main Gate", Count: 12}},
		ByTimeBucket:      []HeatmapBucket{{Key: "morning", Count: 12}},
		ByCategory:        []HeatmapBucket{{Key: CategoryCyberbullying, Count: 12}},
	}
	syntheticCall := &summaryFlightCall[SchoolHeatmap]{
		done:              make(chan struct{}),
		result:            sentinel,
		cutoff:            FormatTime(time.Now().UTC().Add(-31 * 24 * time.Hour)),
		earliestCreatedAt: FormatTime(time.Now().UTC()),
	}
	st.readCache.heatmapFlight.mu.Lock()
	if st.readCache.heatmapFlight.calls == nil {
		st.readCache.heatmapFlight.calls = make(map[summaryFlightKey]*summaryFlightCall[SchoolHeatmap])
	}
	st.readCache.heatmapFlight.calls[flightKey] = syntheticCall
	st.readCache.heatmapFlight.mu.Unlock()

	cancelCtx, cancel := context.WithCancel(ctx)
	cancelErrCh := make(chan error, 1)
	activeResCh := make(chan SchoolHeatmap, 1)
	activeErrCh := make(chan error, 1)

	var waitersReady sync.WaitGroup
	waitersReady.Add(2)
	go func() {
		waitersReady.Done()
		_, wErr := st.GetSchoolHeatmap(cancelCtx, staff, 30)
		cancelErrCh <- wErr
	}()
	go func() {
		waitersReady.Done()
		hm, wErr := st.GetSchoolHeatmap(ctx, staff, 30)
		if wErr != nil {
			activeErrCh <- wErr
			return
		}
		activeResCh <- hm
	}()

	waitersReady.Wait()
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case wErr := <-cancelErrCh:
		if !errors.Is(wErr, context.Canceled) {
			t.Fatalf("cancelled heatmap waiter err = %v, want context.Canceled", wErr)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled heatmap waiter did not return promptly")
	}

	st.readCache.heatmapFlight.mu.Lock()
	delete(st.readCache.heatmapFlight.calls, flightKey)
	st.readCache.heatmapFlight.mu.Unlock()
	close(syntheticCall.done)

	select {
	case wErr := <-activeErrCh:
		t.Fatalf("active heatmap waiter failed: %v", wErr)
	case gotHM := <-activeResCh:
		if gotHM.DistinctReporters != 42 || len(gotHM.ByLocation) != 1 {
			t.Fatalf("active waiter did not reuse singleflight heatmap: %+v", gotHM)
		}
		gotHM.ByLocation[0].Count = 999
		if syntheticCall.result.ByLocation[0].Count != 12 {
			t.Fatal("non-View heatmap singleflight result was not cloned")
		}
	case <-time.After(time.Second):
		t.Fatal("active heatmap waiter timed out")
	}

	var burstWG sync.WaitGroup
	const burstCount = 8
	burstResults := make([]SchoolHeatmap, burstCount)
	burstErrs := make([]error, burstCount)
	for i := 0; i < burstCount; i++ {
		idx := i
		burstWG.Add(1)
		go func() {
			defer burstWG.Done()
			burstResults[idx], burstErrs[idx] = st.GetSchoolHeatmap(ctx, staff, 30)
		}()
	}
	burstWG.Wait()
	for i := 0; i < burstCount; i++ {
		if burstErrs[i] != nil {
			t.Fatalf("concurrent GetSchoolHeatmap[%d] err = %v", i, burstErrs[i])
		}
		if !burstResults[i].SufficientSample || burstResults[i].DistinctReporters != 12 || burstResults[i].TotalCases != 12 {
			t.Fatalf("concurrent GetSchoolHeatmap[%d] = %+v, want 12 reporters/cases", i, burstResults[i])
		}
	}

	detailExt, _ := st.syncExternalStamp(cacheDomainCase | cacheDomainAuth)
	caseEpoch := st.globalCaseEpoch.Load()
	liveAuthGen := st.authGen.Load()
	for i := 0; i < maxCaseDetailEntries; i++ {
		cid := fmt.Sprintf("case_cns_live_%d", i)
		st.readCache.putStaffCaseDetail(
			staffCaseDetailCacheKey{isCounselor: true, caseID: cid},
			cachedStaffCaseDetailEntry{
				extGen:    detailExt,
				caseEpoch: caseEpoch,
				caseVer:   0,
				authGen:   liveAuthGen,
				detail:    CaseDetail{Case: Case{ID: cid, SchoolID: "sch_sf_hm"}},
			},
			liveAuthGen,
			nil,
		)
	}
	if _, ok := st.readCache.getStaffCaseDetailView(staffCaseDetailCacheKey{isCounselor: true, caseID: "case_cns_live_0"}, detailExt, caseEpoch, 0, liveAuthGen); !ok {
		t.Fatal("expected hot counselor detail cached before school staff lookup")
	}
	if _, err := st.GetSchoolEscalatedCaseDetail(ctx, staff, escalatedCaseID); err != nil {
		t.Fatalf("GetSchoolEscalatedCaseDetail failed: %v", err)
	}
	if _, ok := st.readCache.getStaffCaseDetailView(staffCaseDetailCacheKey{isCounselor: true, caseID: "case_cns_live_0"}, detailExt, caseEpoch, 0, liveAuthGen); !ok {
		t.Fatal("GetSchoolEscalatedCaseDetail wiped live counselor case detail")
	}
}

func TestCaseDetailReturnsNewest1000Messages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_msgcap", "THPT MsgCap", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_msgcap", "stumsgcap", RoleStudent, "sch_msgcap", "KB-MC0001")
	cns := seedCaseTestUser(t, st, "cns_msgcap", "cnsmsgcap", RoleCounselor, "", "")
	staff := seedCaseTestUser(t, st, "stf_msgcap", "stfmsgcap", RoleSchoolStaff, "sch_msgcap", "")
	if _, _, err := st.AssignCounselorSchools(ctx, cns.ID, []string{"sch_msgcap"}); err != nil {
		t.Fatal(err)
	}

	smallCase, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryOther,
		Description: "small case",
	})
	if err != nil {
		t.Fatal(err)
	}
	smallDetail, err := st.GetStudentCaseDetail(ctx, stu.ID, smallCase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if smallDetail.HasMoreMessages {
		t.Fatal("expected HasMoreMessages=false for case with <= 1000 messages")
	}

	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryOther,
		Description: "many messages case",
	})
	if err != nil {
		t.Fatal(err)
	}
	escalate := true
	if _, err := st.UpdateCounselorCase(ctx, cns, created.ID, CounselorCasePatch{
		EscalatedToSchool: &escalate,
	}); err != nil {
		t.Fatal(err)
	}

	const totalMessages = 1005
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		stmt, prepErr := tx.PrepareContext(
			ctx,
			`INSERT INTO case_messages (id, case_id, sender_id, sender_role, body, created_at) VALUES (?, ?, ?, 'student', ?, ?)`,
		)
		if prepErr != nil {
			return prepErr
		}
		defer stmt.Close()
		for i := range totalMessages {
			id := fmt.Sprintf("msg_%04d", i)
			ts := FormatTime(baseTime.Add(time.Duration(i) * time.Second))
			if _, execErr := stmt.ExecContext(ctx, id, created.ID, stu.ID, fmt.Sprintf("message %d", i), ts); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	assertNewest1000 := func(t *testing.T, detail CaseDetail) {
		t.Helper()
		if !detail.HasMoreMessages {
			t.Fatal("expected HasMoreMessages=true when > 1000 messages exist")
		}
		if len(detail.Messages) != 1000 {
			t.Fatalf("len(Messages) = %d, want 1000", len(detail.Messages))
		}
		if detail.Messages[0].ID != "msg_0005" {
			t.Fatalf("first returned message = %q, want %q", detail.Messages[0].ID, "msg_0005")
		}
		if detail.Messages[999].ID != "msg_1004" {
			t.Fatalf("last returned message = %q, want %q", detail.Messages[999].ID, "msg_1004")
		}
		for i := 1; i < len(detail.Messages); i++ {
			if detail.Messages[i-1].CreatedAt >= detail.Messages[i].CreatedAt {
				t.Fatalf("messages not strictly ascending at %d: %q >= %q", i, detail.Messages[i-1].CreatedAt, detail.Messages[i].CreatedAt)
			}
		}
	}

	stuDetail, err := st.GetStudentCaseDetail(ctx, stu.ID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertNewest1000(t, stuDetail)

	cnsDetail, err := st.GetCounselorCaseDetail(ctx, cns, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertNewest1000(t, cnsDetail)

	staffDetail, err := st.GetSchoolEscalatedCaseDetail(ctx, staff, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertNewest1000(t, staffDetail)
}

func TestEvidenceOrphanReconciliationAndDeleteCleanup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	seedCaseTestSchool(t, st, "sch_evrec", "THPT EvRec", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_evrec", "stuevrec", RoleStudent, "sch_evrec", "KB-ER0001")
	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "evidence orphan reconciliation test",
	})
	if err != nil {
		t.Fatal(err)
	}

	att, _, err := st.AddCaseAttachment(ctx, stu, created.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  []byte("\x89PNG\r\n\x1a\nvalid-evidence-payload"),
	})
	if err != nil {
		t.Fatal(err)
	}
	realEvidencePath := filepath.Join(dir, att.FilePath)
	caseEvDir := filepath.Dir(realEvidencePath)

	oldTime := time.Now().Add(-30 * time.Minute)
	orphanInCase := filepath.Join(caseEvDir, "att_crash_orphan")
	if err := os.WriteFile(orphanInCase, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(orphanInCase, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	orphanInCaseSecond := filepath.Join(caseEvDir, "att_crash_orphan_2")
	if err := os.WriteFile(orphanInCaseSecond, []byte("orphan-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(orphanInCaseSecond, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	ghostDir := filepath.Join(dir, "evidence", "cas_ghost")
	if err := os.MkdirAll(ghostDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ghostFile := filepath.Join(ghostDir, "att_ghost")
	if err := os.WriteFile(ghostFile, []byte("ghost"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(ghostFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(ghostDir, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	ghostDirSecond := filepath.Join(dir, "evidence", "cas_ghost_2")
	if err := os.MkdirAll(ghostDirSecond, 0o700); err != nil {
		t.Fatal(err)
	}
	ghostFileSecond := filepath.Join(ghostDirSecond, "att_ghost_2")
	if err := os.WriteFile(ghostFileSecond, []byte("ghost-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(ghostFileSecond, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(ghostDirSecond, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	freshStage := filepath.Join(dir, ".att-stage-fresh")
	if err := os.WriteFile(freshStage, []byte("in-flight"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldStage := filepath.Join(dir, ".att-stage-old")
	if err := os.WriteFile(oldStage, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldStage, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	if err := st.ReconcileOrphanedEvidence(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(realEvidencePath); err != nil {
		t.Fatalf("referenced attachment was removed: %v", err)
	}
	if _, err := os.Stat(freshStage); err != nil {
		t.Fatalf("fresh staging file was removed: %v", err)
	}
	if _, err := os.Stat(orphanInCase); !os.IsNotExist(err) {
		t.Fatalf("orphan file in case dir still exists: %v", err)
	}
	if _, err := os.Stat(orphanInCaseSecond); !os.IsNotExist(err) {
		t.Fatalf("second orphan file in case dir still exists: %v", err)
	}
	if _, err := os.Stat(ghostDir); !os.IsNotExist(err) {
		t.Fatalf("ghost evidence dir still exists: %v", err)
	}
	if _, err := os.Stat(ghostDirSecond); !os.IsNotExist(err) {
		t.Fatalf("second ghost evidence dir still exists: %v", err)
	}
	if _, err := os.Stat(oldStage); !os.IsNotExist(err) {
		t.Fatalf("stale stage file still exists: %v", err)
	}
	_ = os.Remove(freshStage)

	extraOrphan := filepath.Join(caseEvDir, "att_extra_orphan")
	if err := os.WriteFile(extraOrphan, []byte("extra"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CloseStudentCase(ctx, stu, created.ID, "closed before deletion"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteStudentCase(ctx, stu, created.ID, created.CaseCode); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(caseEvDir); !os.IsNotExist(err) {
		t.Fatalf("case evidence dir still exists after DeleteStudentCase: %v", err)
	}

	startupGhostDir := filepath.Join(dir, "evidence", "cas_startup_orphan")
	if err := os.MkdirAll(startupGhostDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(startupGhostDir, "blob"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err := os.Stat(startupGhostDir); !os.IsNotExist(err) {
		t.Fatalf("startup reconciliation did not remove orphaned evidence dir: %v", err)
	}
}

func TestHeatmapDaysNormalizationAndVNMidnightCutoff(t *testing.T) {
	t.Parallel()
	dayCases := []struct {
		in   int
		want int
	}{
		{-5, HeatmapDefaultDays},
		{0, HeatmapDefaultDays},
		{1, 7},
		{7, 7},
		{8, 14},
		{13, 14},
		{14, 14},
		{29, 30},
		{30, 30},
		{60, 90},
		{90, 90},
		{91, 365},
		{500, 365},
	}
	for _, tc := range dayCases {
		if got := NormalizeHeatmapDays(tc.in); got != tc.want {
			t.Fatalf("NormalizeHeatmapDays(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	sampleNow := time.Date(2026, 6, 15, 14, 23, 45, 987654000, vnLocation)
	gotCutoff := vnMidnightWindowCutoff(sampleNow, 7)
	wantCutoff := FormatTime(time.Date(2026, 6, 9, 0, 0, 0, 0, vnLocation).UTC())
	if gotCutoff != wantCutoff {
		t.Fatalf("vnMidnightWindowCutoff = %q, want %q", gotCutoff, wantCutoff)
	}

	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedCaseTestSchool(t, st, "sch_hmnorm", "THPT HMNorm", 240, 1440)
	staff := seedCaseTestUser(t, st, "stf_hmnorm", "stfhmnorm", RoleSchoolStaff, "sch_hmnorm", "")

	hm, err := st.GetSchoolHeatmap(ctx, staff, 29)
	if err != nil {
		t.Fatal(err)
	}
	if hm.Days != 30 {
		t.Fatalf("GetSchoolHeatmap(29).Days = %d, want 30", hm.Days)
	}
}
