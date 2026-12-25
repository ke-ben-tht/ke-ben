package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestInitEmptyDirAndPragmas(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := os.Stat(filepath.Join(dir, "keben.db")); err != nil {
		t.Fatalf("keben.db missing: %v", err)
	}

	ctx := context.Background()
	var journalMode string
	if err := st.DB().QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}

	var synchronous int
	if err := st.DB().QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatal(err)
	}
	if synchronous != 1 {
		t.Fatalf("synchronous = %d, want 1 (NORMAL)", synchronous)
	}

	var foreignKeys int
	if err := st.DB().QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}

	var busyTimeout int
	if err := st.DB().QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout < 5000 {
		t.Fatalf("busy_timeout = %d, want >= 5000", busyTimeout)
	}

	expectedTables := []string{
		"schema_migrations",
		"schools",
		"school_invite_codes",
		"users",
		"counselor_schools",
		"sessions",
		"cases",
		"case_messages",
		"case_attachments",
		"audit_logs",
		"mood_checkins",
		"who5_assessments",
		"friendships",
		"friend_messages",
		"friend_message_reactions",
	}
	for _, tableName := range expectedTables {
		var name string
		err := st.DB().QueryRowContext(
			ctx,
			"SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?",
			tableName,
		).Scan(&name)
		if err != nil {
			t.Fatalf("table %s missing: %v", tableName, err)
		}
	}

	_, err = st.DB().ExecContext(
		ctx,
		`INSERT INTO school_invite_codes (code, school_id, max_uses, used_count, expires_at, created_at)
		 VALUES ('INV1', 'missing_school', 5, 0, ?, ?)`,
		FormatTime(time.Now().Add(time.Hour)),
		FormatTime(time.Now()),
	)
	if err == nil {
		t.Fatal("expected foreign key error for missing school_id")
	}

	nowStr := FormatTime(time.Now())
	err = st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schools (id, name, level, created_at) VALUES ('sch_1', 'THCS Test', 'thcs', ?)`,
			nowStr,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, status, created_at)
			 VALUES ('usr_1', 'stu1', 'Stu', 'hash', 'student', 'sch_1', 'KB-AAAABBBB', 'active', ?)`,
			nowStr,
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, resolution_note, created_at, updated_at)
			 VALUES ('case_1', 'C-001', 'sch_1', 'usr_1', 'KB-AAAABBBB', 'bullying', 'yellow', 'closed', '   ', ?, ?)`,
			nowStr, nowStr,
		)
		return err
	})
	if err == nil {
		t.Fatal("expected CHECK constraint failure when closing case with blank resolution_note")
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatalf("reopen New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	var migCount int
	if err := reopened.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migCount); err != nil {
		t.Fatal(err)
	}
	if migCount != 22 {
		t.Fatalf("schema_migrations count = %d, want 22", migCount)
	}
}

func TestInMemoryStoreIsolation(t *testing.T) {
	t.Parallel()
	st1, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st1.Close() })

	st2, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })

	ctx := context.Background()
	nowStr := FormatTime(time.Now())
	if err := st1.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, anon_code, status, created_at)
			 VALUES ('usr_mem', 'memuser', 'Mem', 'hash', 'student', 'KB-11112222', 'active', ?)`,
			nowStr,
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := st2.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected isolated in-memory stores, got %d rows in st2", count)
	}
}

func TestLegacyImportAndAuthAcrossRestart(t *testing.T) {
	t.Parallel()
	passStudent, err := bcrypt.GenerateFromPassword([]byte("ábcdf"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	passCounselor, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	legacyPayload := map[string]any{
		"users": map[string]map[string]any{
			"usr_1": {
				"id":           "usr_1",
				"username":     "tester",
				"name":         "Người thử",
				"token":        "old-token",
				"pass_hash":    string(passStudent),
				"role":         "member",
				"friend_code":  "K123",
				"future_field": []string{"keep"},
			},
			"usr_2": {
				"id":        "usr_2",
				"username":  "cns1",
				"name":      "Tư vấn viên",
				"token":     "",
				"pass_hash": string(passCounselor),
				"role":      "counselor",
			},
			"usr_3": {
				"id":        "usr_3",
				"username":  "norole",
				"name":      "No Role",
				"token":     "tok3",
				"pass_hash": string(passStudent),
				"role":      "",
			},
		},
		"sessions": map[string]any{"usr_1": map[string]any{"status": "ended"}},
	}
	originalBytes, err := json.Marshal(legacyPayload)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "state.json")
	if err := os.WriteFile(legacyPath, originalBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q): %v", dir, err)
	}

	if _, err := os.Stat(legacyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected state.json to be renamed, stat err = %v", err)
	}
	bakBytes, err := os.ReadFile(legacyPath + ".bak")
	if err != nil {
		t.Fatalf("read state.json.bak: %v", err)
	}
	if bytes.Contains(bakBytes, []byte("old-token")) || bytes.Contains(bakBytes, []byte("tok3")) ||
		bytes.Contains(bakBytes, passStudent) || bytes.Contains(bakBytes, passCounselor) {
		t.Fatalf("state.json.bak leaked plaintext token or pass_hash: %s", bakBytes)
	}
	var scrubbedBackup map[string]any
	if err := json.Unmarshal(bakBytes, &scrubbedBackup); err != nil {
		t.Fatalf("unmarshal state.json.bak: %v", err)
	}
	if _, hasSessions := scrubbedBackup["sessions"]; !hasSessions {
		t.Fatalf("state.json.bak lost non-secret legacy fields: %s", bakBytes)
	}

	ctx := context.Background()
	user1, err := st.AuthenticateToken(ctx, "old-token")
	if err != nil {
		t.Fatalf("AuthenticateToken(old-token): %v", err)
	}
	if user1.ID != "usr_1" || user1.Role != RoleStudent || user1.Status != UserStatusActive {
		t.Fatalf("unexpected imported user1: %+v", user1)
	}
	if !strings.HasPrefix(user1.AnonCode, anonCodePrefix) || len(user1.AnonCode) != len(anonCodePrefix)+anonCodeLength {
		t.Fatalf("unexpected generated anon_code: %q", user1.AnonCode)
	}

	user3, err := st.AuthenticateToken(ctx, "tok3")
	if err != nil {
		t.Fatalf("AuthenticateToken(tok3): %v", err)
	}
	if user3.Role != RoleStudent {
		t.Fatalf("expected empty legacy role to map to student, got %q", user3.Role)
	}

	var storedHash string
	if err := st.DB().QueryRowContext(ctx, "SELECT token_hash FROM sessions WHERE user_id = 'usr_1'").Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != HashToken("old-token") || storedHash == "old-token" {
		t.Fatalf("session token_hash mismatch: got %q", storedHash)
	}

	if _, _, err := st.Login(ctx, "tester", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	loggedUser, newToken, err := st.Login(ctx, " @ TESTER ", "ábcdf")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if loggedUser.ID != "usr_1" || len(newToken) != 64 || newToken == "old-token" {
		t.Fatalf("unexpected login result: user=%+v tokenLen=%d", loggedUser, len(newToken))
	}
	counselor, _, err := st.Login(ctx, "cns1", "secret123")
	if err != nil {
		t.Fatalf("counselor login: %v", err)
	}
	if counselor.Role != RoleCounselor {
		t.Fatalf("expected counselor role preserved, got %q", counselor.Role)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Close() })

	if _, err := restarted.AuthenticateToken(ctx, "old-token"); err != nil {
		t.Fatalf("expected old-token to authenticate after restart: %v", err)
	}
	if _, err := restarted.AuthenticateToken(ctx, newToken); err != nil {
		t.Fatalf("expected newToken to authenticate after restart: %v", err)
	}

	if err := restarted.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			"UPDATE sessions SET revoked_at = ? WHERE token_hash = ?",
			FormatTime(time.Now()),
			HashToken("old-token"),
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.AuthenticateToken(ctx, "old-token"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for revoked token, got %v", err)
	}

	if err := restarted.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			"UPDATE sessions SET expires_at = ? WHERE token_hash = ?",
			FormatTime(time.Now().Add(-time.Minute)),
			HashToken(newToken),
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.AuthenticateToken(ctx, newToken); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected expired session to be rejected, got %v", err)
	}
}

func TestInvalidLegacyStateDoesNotLoseFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "state.json")
	if err := os.WriteFile(legacyPath, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := New(dir); err == nil {
		t.Fatal("expected error when state.json is malformed")
	}
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("expected state.json to remain untouched on failed import: %v", err)
	}
	if _, err := os.Stat(legacyPath + ".bak"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no .bak file on failed import, stat err = %v", err)
	}
}

func TestDisabledUserRejected(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hash, err := bcrypt.GenerateFromPassword([]byte("pass1234"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	rawToken := "disabled-user-token"

	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, anon_code, status, created_at)
			 VALUES ('usr_dis', 'disabled_user', 'Locked', ?, 'student', 'KB-DIS12345', 'disabled', ?)`,
			string(hash),
			FormatTime(now),
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
			 VALUES (?, 'usr_dis', ?, NULL, ?)`,
			HashToken(rawToken),
			FormatTime(now.Add(time.Hour)),
			FormatTime(now),
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.Login(ctx, "disabled_user", "pass1234"); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("expected ErrAccountDisabled on login, got %v", err)
	}
	if _, _, err := st.Login(ctx, "disabled_user", "wrongpass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials on wrong password, got %v", err)
	}
	if _, err := st.AuthenticateToken(ctx, rawToken); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("expected ErrAccountDisabled on token auth, got %v", err)
	}
}

func TestAuditLogAndNullableActor(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if err := InsertAuditLogTx(ctx, tx, "", RoleAdmin, "school_created", "school", "sch_1", map[string]string{"name": "THCS A"}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, status, created_at)
			 VALUES ('usr_adm', 'admin1', 'Admin', 'hash', 'admin', 'active', ?)`,
			FormatTime(time.Now()),
		); err != nil {
			return err
		}
		return InsertAuditLogTx(ctx, tx, "usr_adm", RoleAdmin, "user_disabled", "user", "usr_2", map[string]string{"reason": "policy"})
	}); err != nil {
		t.Fatalf("InsertAuditLogTx: %v", err)
	}

	schoolLogs, err := st.ListAuditLogs(ctx, "school", "sch_1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(schoolLogs) != 1 || schoolLogs[0].ActorID != "" || schoolLogs[0].Action != "school_created" {
		t.Fatalf("unexpected school audit logs: %+v", schoolLogs)
	}
	var detail map[string]string
	if err := json.Unmarshal(schoolLogs[0].Detail, &detail); err != nil {
		t.Fatal(err)
	}
	if detail["name"] != "THCS A" {
		t.Fatalf("unexpected audit detail: %+v", detail)
	}

	allLogs, err := st.ListAuditLogs(ctx, "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(allLogs) != 2 || allLogs[0].ActorID != "usr_adm" {
		t.Fatalf("unexpected all audit logs: %+v", allLogs)
	}
}

func TestCaseAndMessageJSONRedaction(t *testing.T) {
	t.Parallel()
	c := Case{
		ID:               "case_1",
		CaseCode:         "KB-2026-001",
		SchoolID:         "sch_1",
		ReporterID:       "secret-reporter-id",
		ReporterAnonCode: "KB-ANON1234",
		Category:         "bullying",
		Lane:             LaneOrange,
		Status:           CaseStatusNew,
	}
	caseBytes, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	caseJSON := string(caseBytes)
	if strings.Contains(caseJSON, "secret-reporter-id") || strings.Contains(caseJSON, "reporter_id") {
		t.Fatalf("Case JSON leaked reporter_id: %s", caseJSON)
	}

	msg := CaseMessage{
		ID:         "msg_1",
		CaseID:     "case_1",
		SenderID:   "secret-sender-id",
		SenderRole: RoleStudent,
		Body:       "xin giup do",
	}
	msgBytes, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	msgJSON := string(msgBytes)
	if strings.Contains(msgJSON, "secret-sender-id") || strings.Contains(msgJSON, "sender_id") {
		t.Fatalf("CaseMessage JSON leaked sender_id: %s", msgJSON)
	}
}

func TestConcurrentWrites(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hash, err := bcrypt.GenerateFromPassword([]byte("concurrentpass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, anon_code, status, created_at)
			 VALUES ('usr_conc', 'concuser', 'Conc', ?, 'student', 'KB-CONC1234', 'active', ?)`,
			string(hash),
			FormatTime(time.Now()),
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	const workers = 20
	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for idx := 0; idx < workers; idx++ {
		wg.Add(1)
		go func(workerIndex int) {
			defer wg.Done()
			_, token, err := st.Login(ctx, "concuser", "concurrentpass")
			if err != nil {
				errCh <- fmt.Errorf("worker %d login: %w", workerIndex, err)
				return
			}
			if _, err := st.AuthenticateToken(ctx, token); err != nil {
				errCh <- fmt.Errorf("worker %d auth: %w", workerIndex, err)
				return
			}
			if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
				return InsertAuditLogTx(ctx, tx, "usr_conc", RoleStudent, "concurrent_test", "user", "usr_conc", map[string]int{"worker": workerIndex})
			}); err != nil {
				errCh <- fmt.Errorf("worker %d audit: %w", workerIndex, err)
			}
		}(idx)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatal(err)
	}

	var sessionCount int
	if err := st.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE user_id = 'usr_conc'").Scan(&sessionCount); err != nil {
		t.Fatal(err)
	}
	if sessionCount != workers {
		t.Fatalf("sessionCount = %d, want %d", sessionCount, workers)
	}

	logs, err := st.ListAuditLogs(ctx, "user", "usr_conc", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != workers {
		t.Fatalf("audit logs = %d, want %d", len(logs), workers)
	}
}

func TestMigration003BackfillsSensitiveUnder18(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "keben.db")
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"

	rawDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}

	ctx := context.Background()
	mig001, err := migrationFS.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	mig002, err := migrationFS.ReadFile("migrations/002_case_read_indexes.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, string(mig001)); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, string(mig002)); err != nil {
		t.Fatal(err)
	}
	nowStr := FormatTime(time.Now().UTC())
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES ('001_init.sql', ?), ('002_case_read_indexes.sql', ?)`, nowStr, nowStr); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_m3', 'THCS M3', 'thcs', ?)`, nowStr); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, status, created_at) VALUES ('stu_m3', 'stu_m3', 'Stu M3', 'hash', 'student', 'sch_m3', 'KB-M3AAAAAA', 'active', ?)`, nowStr); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, created_at, updated_at) VALUES
		('cas_sens', 'KB-M3SENS', 'sch_m3', 'stu_m3', 'KB-M3AAAAAA', 'sensitive_media', 'red', 'new', ?, ?),
		('cas_cyb', 'KB-M3CYB1', 'sch_m3', 'stu_m3', 'KB-M3AAAAAA', 'cyberbullying', 'red', 'new', ?, ?)`,
		nowStr, nowStr, nowStr, nowStr); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO case_attachments (id, case_id, sha256_hash, file_path, mime_type, metadata_note, created_at) VALUES
		('att_sens_cat', 'cas_sens', ?, NULL, 'image/jpeg', 'custom note', ?),
		('att_sens_audit', 'cas_cyb', ?, NULL, 'image/png', 'photo without marker', ?),
		('att_normal_18h', 'cas_cyb', ?, NULL, 'image/png', 'taken around 18h chieu', ?)`,
		strings.Repeat("1", 64), nowStr,
		strings.Repeat("2", 64), nowStr,
		strings.Repeat("3", 64), nowStr); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at) VALUES
		('stu_m3', 'student', 'attachment_sensitive_blocked', 'case', 'cas_cyb', '{"attachment_id":"att_sens_audit"}', ?),
		('stu_m3', 'student', 'attachment_added', 'case', 'cas_cyb', '{"attachment_id":"att_normal_18h"}', ?)`,
		nowStr, nowStr); err != nil {
		t.Fatal(err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q) migration 003 upgrade error = %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	detailSens, err := st.GetStudentCaseDetail(ctx, "stu_m3", "cas_sens")
	if err != nil {
		t.Fatal(err)
	}
	if len(detailSens.Attachments) != 1 || !detailSens.Attachments[0].SensitiveUnder18 {
		t.Fatalf("expected att_sens_cat sensitive_under_18=true, got %+v", detailSens.Attachments)
	}

	detailCyb, err := st.GetStudentCaseDetail(ctx, "stu_m3", "cas_cyb")
	if err != nil {
		t.Fatal(err)
	}
	if len(detailCyb.Attachments) != 2 {
		t.Fatalf("expected 2 attachments on cas_cyb, got %+v", detailCyb.Attachments)
	}
	byID := map[string]CaseAttachment{}
	for _, att := range detailCyb.Attachments {
		byID[att.ID] = att
	}
	if !byID["att_sens_audit"].SensitiveUnder18 {
		t.Fatalf("expected att_sens_audit sensitive_under_18=true via audit_logs backfill, got %+v", byID["att_sens_audit"])
	}
	if byID["att_normal_18h"].SensitiveUnder18 {
		t.Fatalf("expected att_normal_18h sensitive_under_18=false (must not match substring 18), got %+v", byID["att_normal_18h"])
	}
}

func explainPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN failed for %q: %v", query, err)
	}
	defer rows.Close()

	var lines []string
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, " | ")
}

func TestMigration004QueryPlansAndSessionPruning(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	planChecks := []struct {
		name           string
		query          string
		args           []any
		wantContains   []string
		forbidContains []string
	}{
		{
			name:           "counselor_single_school_triage",
			query:          counselorCaseSelectColumns + ` FROM cases c LEFT JOIN users u ON u.id = c.assigned_to WHERE c.school_id = ?` + counselorCaseTriageOrder + ` LIMIT 200 OFFSET 0`,
			args:           []any{"sch_1"},
			wantContains:   []string{"idx_cases_school_active_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "counselor_lane_filtered_triage",
			query:          counselorCaseSelectColumns + ` FROM cases c LEFT JOIN users u ON u.id = c.assigned_to WHERE c.school_id = ? AND c.lane_rank = ?` + counselorCaseLaneFilteredTriageOrder + ` LIMIT 200 OFFSET 0`,
			args:           []any{"sch_1", 2},
			wantContains:   []string{"idx_cases_school_lane_active_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "school_escalated_single_school",
			query:          caseSelectColumns + ` FROM cases WHERE school_id = ? AND escalated_to_school = 1` + caseTriageOrder + ` LIMIT 500`,
			args:           []any{"sch_1"},
			wantContains:   []string{"idx_cases_school_escalated_active_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "school_escalated_global",
			query:          caseSelectColumns + ` FROM cases WHERE escalated_to_school = 1` + caseTriageOrder + ` LIMIT 500`,
			wantContains:   []string{"idx_cases_escalated_active_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "student_cases_list",
			query:          caseSelectColumns + ` FROM cases WHERE reporter_id = ? ORDER BY created_at DESC, id DESC LIMIT 500`,
			args:           []any{"usr_1"},
			wantContains:   []string{"idx_cases_reporter_created_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "case_messages_list",
			query:          `SELECT id, case_id, sender_id, sender_role, body, created_at FROM case_messages WHERE case_id = ? ORDER BY created_at DESC, id DESC LIMIT 1001`,
			args:           []any{"cas_1"},
			wantContains:   []string{"idx_case_messages_case_created_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "case_attachments_list",
			query:          `SELECT id, case_id, sha256_hash, file_path, mime_type, metadata_note, sensitive_under_18, created_at FROM case_attachments WHERE case_id = ? ORDER BY created_at ASC, id ASC LIMIT 100`,
			args:           []any{"cas_1"},
			wantContains:   []string{"idx_case_attachments_case_created_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "audit_logs_by_target",
			query:          `SELECT id, actor_id, actor_role, action, detail_json, created_at FROM audit_logs WHERE +target_type = ? AND target_id = ? ORDER BY id DESC LIMIT 100`,
			args:           []any{"case", "cas_1"},
			wantContains:   []string{"idx_audit_logs_target_id"},
			forbidContains: []string{"SCAN audit_logs", "TEMP B-TREE"},
		},
		{
			name: "prune_view_case_audit_logs_indexed",
			query: `DELETE FROM audit_logs
				WHERE id IN (
					SELECT id FROM audit_logs
					WHERE action = 'view_case' AND created_at < ?
					ORDER BY created_at ASC, id ASC
					LIMIT ?
				)`,
			args:           []any{"2026-01-01T00:00:00.000000Z", 500},
			wantContains:   []string{"COVERING INDEX idx_audit_logs_view_case_created"},
			forbidContains: []string{"SCAN audit_logs", "TEMP B-TREE"},
		},
		{
			name:           "invite_code_lookup_case_insensitive",
			query:          `SELECT code, school_id, max_uses, used_count, expires_at FROM school_invite_codes WHERE UPPER(code) = UPPER(?) LIMIT 1`,
			args:           []any{"INV123"},
			wantContains:   []string{"idx_school_invite_codes_upper_code"},
			forbidContains: []string{"SCAN school_invite_codes", "TEMP B-TREE"},
		},
		{
			name:           "invite_codes_by_school",
			query:          `SELECT code, school_id, max_uses, used_count, expires_at, created_at FROM school_invite_codes WHERE school_id = ? ORDER BY created_at DESC, code ASC LIMIT 500`,
			args:           []any{"sch_1"},
			wantContains:   []string{"idx_school_invite_codes_school_created"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:         "mood_summary_covering_index",
			query:        `SELECT COUNT(DISTINCT user_id) FROM mood_checkins WHERE school_id = ? AND created_at >= ?`,
			args:         []any{"sch_1", "2026-01-01T00:00:00.000000Z"},
			wantContains: []string{"COVERING INDEX idx_mood_checkins_school_created_user_mood"},
		},
		{
			name:           "mood_summary_ordered_covering_index",
			query:          `SELECT created_at, user_id, mood_level FROM mood_checkins WHERE school_id = ? AND created_at >= ? ORDER BY created_at ASC`,
			args:           []any{"sch_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_mood_checkins_school_created_user_mood"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "friend_messages_reverse_index",
			query:          `SELECT id, friendship_id, sender_id, body, created_at FROM friend_messages WHERE friendship_id = ? ORDER BY created_at DESC, id DESC LIMIT 50`,
			args:           []any{"frd_1"},
			wantContains:   []string{"idx_friend_messages_friendship_created"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "prune_expired_sessions_index",
			query:          `DELETE FROM sessions WHERE expires_at <= ?`,
			args:           []any{"2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"idx_sessions_expires_at"},
			forbidContains: []string{"SCAN sessions"},
		},
		{
			name:           "prune_revoked_sessions_partial_index",
			query:          `DELETE FROM sessions WHERE revoked_at IS NOT NULL AND revoked_at <= ?`,
			args:           []any{"2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"idx_sessions_revoked_at"},
			forbidContains: []string{"SCAN sessions"},
		},
		{
			name:           "admin_users_by_school_and_role",
			query:          `SELECT id, username, name, role, school_id, status, created_at FROM users WHERE school_id = ? AND role = ? ORDER BY created_at DESC, id DESC LIMIT 200`,
			args:           []any{"sch_1", "student"},
			wantContains:   []string{"idx_users_school_role_created_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "web_push_subs_multi_json_each_driven",
			query:          listWebPushSubsMultiSQL,
			args:           []any{`["usr_1","usr_2"]`, UserStatusActive, "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"SCAN j VIRTUAL TABLE", "SEARCH u USING INDEX sqlite_autoindex_users_1", "SEARCH sub"},
			forbidContains: []string{"SCAN u", "LIST SUBQUERY", "BLOOM FILTER"},
		},
		{
			name:           "list_friends_friendship_driven",
			query:          listFriendsSQL,
			args:           []any{FriendshipStatusAccepted, FriendshipStatusAccepted, FriendshipStatusAccepted, "usr_1", UserStatusActive, RoleStudent, FriendshipStatusAccepted, FriendshipStatusAccepted, FriendshipStatusAccepted, "usr_1", UserStatusActive, RoleStudent},
			wantContains:   []string{"SEARCH f USING INDEX idx_friendships_low_status_req_high", "SEARCH f USING INDEX idx_friendships_high_status_req_low", "SEARCH u USING INDEX idx_users_active_student_uid (id=?)"},
			forbidContains: []string{"SEARCH u USING INDEX idx_users_role_created_id", "SCAN u"},
		},
		{
			name:           "count_active_accepted_pair_friendship_driven",
			query:          sqlCountActiveAcceptedPair,
			args:           []any{"usr_1", "usr_1", "usr_2", "usr_2"},
			wantContains:   []string{"SEARCH f USING COVERING INDEX idx_friendships_low_status_req_high", "SEARCH f USING COVERING INDEX idx_friendships_high_status_req_low", "SEARCH u USING COVERING INDEX idx_users_active_student_uid (id=?)"},
			forbidContains: []string{"SCAN u"},
		},
		{
			name:           "count_friend_pair_limits_friendship_driven",
			query:          sqlCountFriendPairLimits,
			args:           []any{"usr_1", "usr_1", "usr_1", "usr_1", "usr_1", "usr_1", "usr_2", "usr_2", "usr_2", "usr_2"},
			wantContains:   []string{"SEARCH f USING COVERING INDEX idx_friendships_low_status_req_high", "SEARCH f USING COVERING INDEX idx_friendships_high_status_req_low", "SEARCH u USING COVERING INDEX idx_users_active_student_uid (id=?)"},
			forbidContains: []string{"SCAN u"},
		},
		{
			name:           "raw_lookup_active_student_and_pair_friendship_driven",
			query:          rawLookupActiveStudentAndPairSQL,
			args:           []any{"usr_1", "FRIEND123"},
			wantContains:   []string{"idx_users_friend_code", "SEARCH fl USING COVERING INDEX idx_friendships_low_status_req_high", "SEARCH fh USING COVERING INDEX idx_friendships_high_status_req_low", "SEARCH tl USING COVERING INDEX idx_friendships_low_status_req_high", "SEARCH th USING COVERING INDEX idx_friendships_high_status_req_low", "SEARCH ul USING COVERING INDEX idx_users_active_student_uid (id=?)", "SEARCH uh USING COVERING INDEX idx_users_active_student_uid (id=?)"},
			forbidContains: []string{"SCAN ul", "SCAN uh"},
		},
		{
			name:           "raw_count_active_accepted_pair_friendship_driven",
			query:          rawCountActiveAcceptedPairSQL,
			args:           []any{"usr_1", "usr_2"},
			wantContains:   []string{"SEARCH f USING COVERING INDEX idx_friendships_low_status_req_high", "SEARCH f USING COVERING INDEX idx_friendships_high_status_req_low", "SEARCH u USING COVERING INDEX idx_users_active_student_uid (id=?)"},
			forbidContains: []string{"SCAN u"},
		},
		{
			name:           "reconcile_files_pk_lookup",
			query:          reconcileFilesSQL,
			args:           []any{`["att_1","att_2"]`},
			wantContains:   []string{"SCAN j VIRTUAL TABLE", "SEARCH ca USING INDEX sqlite_autoindex_case_attachments_1"},
			forbidContains: []string{"SCAN ca", "LIST SUBQUERY", "BLOOM FILTER"},
		},
		{
			name:           "reconcile_dirs_exists_no_distinct_sort",
			query:          reconcileDirsSQL,
			args:           []any{`["cas_1","cas_2"]`},
			wantContains:   []string{"SCAN j VIRTUAL TABLE", "idx_case_attachments_stored_case_id"},
			forbidContains: []string{"TEMP B-TREE", "DISTINCT"},
		},
	}

	for _, tc := range planChecks {
		t.Run(tc.name, func(t *testing.T) {
			plan := explainPlan(t, st.DB(), tc.query, tc.args...)
			for _, want := range tc.wantContains {
				if !strings.Contains(plan, want) {
					t.Fatalf("plan %q missing expected %q", plan, want)
				}
			}
			for _, forbid := range tc.forbidContains {
				if strings.Contains(plan, forbid) {
					t.Fatalf("plan %q contains forbidden %q", plan, forbid)
				}
			}
		})
	}

	ctx := context.Background()
	hash, err := bcrypt.GenerateFromPassword([]byte("prune123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, anon_code, status, created_at)
			 VALUES ('usr_prune', 'pruneuser', 'Prune', ?, 'student', 'KB-PRUNE123', 'active', ?)`,
			string(hash), FormatTime(now),
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at) VALUES
			 (?, 'usr_prune', ?, NULL, ?),
			 (?, 'usr_prune', ?, ?, ?),
			 (?, 'usr_prune', ?, NULL, ?),
			 (?, 'usr_prune', ?, NULL, ?)`,
			HashToken("expired-old"), FormatTime(now.Add(-2*time.Hour)), FormatTime(now.Add(-48*time.Hour)),
			HashToken("revoked-old"), FormatTime(now.Add(24*time.Hour)), FormatTime(now.Add(-2*time.Hour)), FormatTime(now.Add(-48*time.Hour)),
			HashToken("expired-recent"), FormatTime(now.Add(-5*time.Minute)), FormatTime(now.Add(-2*time.Hour)),
			HashToken("active-token"), FormatTime(now.Add(24*time.Hour)), FormatTime(now),
		)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.Login(ctx, "pruneuser", "prune123"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	var remaining int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE token_hash IN (?, ?)`, HashToken("expired-old"), HashToken("revoked-old")).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("expected long-expired and long-revoked sessions to be pruned, remaining = %d", remaining)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE token_hash IN (?, ?)`, HashToken("expired-recent"), HashToken("active-token")).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 2 {
		t.Fatalf("expected recent-expired and active sessions preserved, remaining = %d", remaining)
	}
}

func BenchmarkHeatmapAggregation(b *testing.B) {
	st, err := New("")
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_b', 'Bench School', 'thpt', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, status, created_at) VALUES ('staff_b', 'staff_b', 'Staff', 'h', 'school_staff', 'sch_b', 'active', ?)`, nowStr); err != nil {
			return err
		}
		for i := range 50 {
			uid := fmt.Sprintf("stu_b_%02d", i)
			if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, status, created_at) VALUES (?, ?, ?, 'h', 'student', 'sch_b', ?, 'active', ?)`, uid, uid, uid, fmt.Sprintf("KB-B%07d", i), nowStr); err != nil {
				return err
			}
			for j := range 10 {
				cid := fmt.Sprintf("cas_b_%02d_%02d", i, j)
				if _, err := tx.ExecContext(ctx, `INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, incident_location, occurred_at, created_at, updated_at) VALUES (?, ?, 'sch_b', ?, ?, 'cyberbullying', 'yellow', 'new', 'San truong', ?, ?, ?)`,
					cid, fmt.Sprintf("KB-%02d%04d", i, j), uid, fmt.Sprintf("KB-B%07d", i), nowStr, nowStr, nowStr); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	staff := User{ID: "staff_b", Role: RoleSchoolStaff, SchoolID: "sch_b"}
	b.ResetTimer()
	for b.Loop() {
		hm, err := st.GetSchoolHeatmap(ctx, staff, 30)
		if err != nil || !hm.SufficientSample || hm.TotalCases != 500 {
			b.Fatalf("unexpected heatmap result: %+v err=%v", hm, err)
		}
	}
}

func TestRuntimePerformanceIndexesAndReadPool(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()

	var queryOnly int
	if err := st.readerDB().QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil {
		t.Fatalf("read pool PRAGMA query_only: %v", err)
	}
	if queryOnly != 1 {
		t.Fatalf("read pool query_only = %d, want 1", queryOnly)
	}
	if st.readerDB() == st.DB() {
		t.Fatal("expected distinct read pool on file-backed store")
	}

	planChecks := []struct {
		name           string
		query          string
		args           []any
		wantContains   []string
		forbidContains []string
	}{
		{
			name:           "heatmap_covering",
			query:          `SELECT reporter_id, incident_location, occurred_at, category FROM cases WHERE school_id = ? AND created_at >= ? AND flagged_unreliable = 0`,
			args:           []any{"sch_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_cases_school_heatmap_covering"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "counselor_status_filtered",
			query:          counselorCaseSelectColumns + ` FROM cases c LEFT JOIN users u ON u.id = c.assigned_to WHERE c.school_id = ? AND c.status = ?` + counselorCaseStatusFilteredTriageOrder + ` LIMIT 50 OFFSET 0`,
			args:           []any{"sch_1", "new"},
			wantContains:   []string{"idx_cases_school_status_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "counselor_lane_status_filtered",
			query:          counselorCaseSelectColumns + ` FROM cases c LEFT JOIN users u ON u.id = c.assigned_to WHERE c.school_id = ? AND c.status = ? AND c.lane_rank = ?` + counselorCaseLaneStatusFilteredTriageOrder + ` LIMIT 50 OFFSET 0`,
			args:           []any{"sch_1", "new", 2},
			wantContains:   []string{"idx_cases_school_status_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "counselor_multi_school_keys_covering",
			query:          `SELECT rowid, 0, lane_rank, sla_due_at, created_at FROM cases WHERE school_id = ? AND status = ?` + caseStatusFilteredTriageOrder + ` LIMIT 50`,
			args:           []any{"sch_1", "new"},
			wantContains:   []string{"INDEX idx_cases_school_status_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "counselor_multi_school_unfiltered_keys_covering",
			query:          `SELECT rowid, closed_rank, lane_rank, sla_due_at, created_at FROM cases WHERE school_id = ?` + caseTriageOrder + ` LIMIT 50`,
			args:           []any{"sch_1"},
			wantContains:   []string{"INDEX idx_cases_school_active_triage"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "school_mood_rows_covering",
			query:          `SELECT created_at, user_id, mood_level FROM mood_checkins WHERE school_id = ? AND created_at >= ? ORDER BY created_at ASC`,
			args:           []any{"sch_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_mood_checkins_school_created_user_mood"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "recent_mood_levels_no_temp_btree",
			query:          `SELECT mood_level, context_tag, created_at FROM mood_checkins WHERE user_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 14`,
			args:           []any{"usr_1"},
			wantContains:   []string{"idx_mood_checkins_user_created"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "prev_who5_no_temp_btree",
			query:          `SELECT q1, q2, q3, q4, q5, total_score, created_at FROM who5_assessments WHERE user_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`,
			args:           []any{"usr_1"},
			wantContains:   []string{"idx_who5_user_created"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "list_schools_ordered",
			query:          `SELECT id, name, level, sla_orange_mins, sla_yellow_mins, created_at FROM schools ORDER BY name ASC, id ASC LIMIT 500`,
			wantContains:   []string{"idx_schools_name_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name: "auth_token_lookup",
			query: `SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.prefs_json, u.status, u.created_at, s.expires_at, s.revoked_at
				FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN schools sch ON sch.id = u.school_id WHERE s.token_hash = ?`,
			args:           []any{"hash"},
			forbidContains: []string{"SCAN"},
		},
		{
			name:           "case_rate_count_audit_logs",
			query:          `SELECT COUNT(*) FROM (SELECT 1 FROM audit_logs WHERE actor_id = ? AND action = 'case_created' AND created_at >= ? LIMIT 5)`,
			args:           []any{"usr_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_audit_logs_actor_case_created"},
			forbidContains: []string{"SCAN audit_logs", "TEMP B-TREE"},
		},
		{
			name: "case_staff_web_push_subs_materialized",
			query: `WITH assigned_ok AS MATERIALIZED (
				SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
				FROM users u
				JOIN counselor_schools cs ON cs.user_id = u.id
				WHERE ? != '' AND u.id = ? AND u.role = 'counselor' AND u.status = 'active' AND cs.school_id = ?
			),
			recipients AS (
				SELECT id, prefs_json FROM assigned_ok
				UNION ALL
				SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
				FROM counselor_schools cs
				CROSS JOIN users u ON u.id = cs.user_id
				WHERE cs.school_id = ? AND u.role = 'counselor' AND u.status = 'active'
				  AND NOT EXISTS (SELECT 1 FROM assigned_ok)
				UNION ALL
				SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
				FROM users u
				WHERE ? = 1 AND u.school_id = ? AND u.role = 'school_staff' AND u.status = 'active'
			)
			SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, r.prefs_json
			FROM recipients r
			JOIN web_push_subscriptions sub ON sub.user_id = r.id
			WHERE (sub.session_token_hash = '' OR EXISTS (
				SELECT 1 FROM sessions s
				WHERE s.token_hash = sub.session_token_hash
				  AND s.user_id = sub.user_id
				  AND s.revoked_at IS NULL
				  AND s.expires_at > ?
			))
			ORDER BY sub.updated_at DESC, sub.id DESC`,
			args:           []any{"cns_1", "cns_1", "sch_1", "sch_1", 1, "sch_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"MATERIALIZE assigned_ok", "idx_counselor_schools_school_user"},
			forbidContains: []string{"SCAN users", "SCAN counselor_schools"},
		},
		{
			name:           "missing_friend_code_partial_index",
			query:          `SELECT id FROM users WHERE friend_code IS NULL OR trim(friend_code) = ''`,
			wantContains:   []string{"USING INDEX idx_users_missing_friend_code"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "unique_code_union_uses_friend_code_index",
			query:          `SELECT 1 FROM users WHERE anon_code = ? UNION ALL SELECT 1 FROM users WHERE friend_code IS NOT NULL AND friend_code = ? LIMIT 1`,
			args:           []any{"KB-11111111", "KB-11111111"},
			wantContains:   []string{"idx_users_friend_code"},
			forbidContains: []string{"SCAN"},
		},
		{
			name:           "recent student case messages uses partial student index without temp sort",
			query:          `SELECT body FROM case_messages WHERE case_id = ? AND sender_role = 'student' ORDER BY created_at DESC, id DESC LIMIT 3`,
			args:           []any{"cas_1"},
			wantContains:   []string{"idx_case_messages_student_case_created_id"},
			forbidContains: []string{"TEMP B-TREE", "SCAN"},
		},
		{
			name:           "student case message snapshot uses covering student_case_created_id index",
			query:          `SELECT COUNT(*), COALESCE(MAX(rowid), 0) FROM case_messages WHERE case_id = ? AND sender_role = 'student'`,
			args:           []any{"cas_1"},
			wantContains:   []string{"COVERING INDEX idx_case_messages_student_case_created_id"},
			forbidContains: []string{"SCAN"},
		},
		{
			name: "student case message snapshot and recent combined uses partial index without temp sort",
			query: `SELECT 0, COUNT(*), COALESCE(MAX(rowid), 0), ''
				FROM case_messages
				WHERE case_id = ? AND sender_role = 'student'
				UNION ALL
				SELECT 1, 0, 0, body
				FROM (
					SELECT body
					FROM case_messages
					WHERE case_id = ? AND sender_role = 'student'
					ORDER BY created_at DESC, id DESC
					LIMIT ?
				)`,
			args:           []any{"cas_1", "cas_1", 3},
			wantContains:   []string{"COVERING INDEX idx_case_messages_student_case_created_id", "SEARCH case_messages USING INDEX idx_case_messages_student_case_created_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name: "who5 with previous uses pk and user_created index without temp sort",
			query: `WITH current_row AS (
					SELECT id, user_id, q1, q2, q3, q4, q5, total_score, created_at
					FROM who5_assessments
					WHERE id = ? AND user_id = ?
					LIMIT 1
				)
				SELECT 0, id, user_id, q1, q2, q3, q4, q5, total_score, created_at
				FROM current_row
				UNION ALL
				SELECT 1, w.id, w.user_id, w.q1, w.q2, w.q3, w.q4, w.q5, w.total_score, w.created_at
				FROM current_row c
				JOIN who5_assessments w ON w.rowid = (
					SELECT p.rowid
					FROM who5_assessments p
					WHERE p.user_id = c.user_id AND p.created_at < c.created_at AND p.id != c.id
					ORDER BY p.created_at DESC, p.rowid DESC
					LIMIT 1
				)`,
			args:           []any{"who5_1", "usr_1"},
			wantContains:   []string{"sqlite_autoindex_who5_assessments_1", "idx_who5_user_created", "INTEGER PRIMARY KEY"},
			forbidContains: []string{"TEMP B-TREE", "SCAN who5_assessments"},
		},
		{
			name:           "stored attachments reconcile list uses covering partial index",
			query:          `SELECT case_id, id FROM case_attachments WHERE file_path IS NOT NULL AND file_path != ''`,
			wantContains:   []string{"COVERING INDEX idx_case_attachments_stored_case_id"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "case has stored attachments uses covering partial index",
			query:          `SELECT 1 FROM case_attachments WHERE case_id = ? AND file_path IS NOT NULL AND file_path != '' LIMIT 1`,
			args:           []any{"cas_1"},
			wantContains:   []string{"COVERING INDEX idx_case_attachments_stored_case_id"},
			forbidContains: []string{"SCAN"},
		},
		{
			name:           "stored attachment point verify uses primary key index",
			query:          `SELECT 1 FROM case_attachments WHERE case_id = ? AND id = ? AND file_path IS NOT NULL AND file_path != '' LIMIT 1`,
			args:           []any{"cas_1", "att_1"},
			wantContains:   []string{"SEARCH case_attachments USING INDEX sqlite_autoindex_case_attachments_1"},
			forbidContains: []string{"SCAN"},
		},
		{
			name:           "all school invite codes uses created index without temp sort",
			query:          `SELECT code, school_id, max_uses, used_count, expires_at, created_at FROM school_invite_codes ORDER BY created_at DESC, code ASC LIMIT 100`,
			wantContains:   []string{"idx_school_invite_codes_created"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "audit logs by target id uses target_id index without temp sort",
			query:          `SELECT id, actor_id, actor_role, action, target_type, target_id, detail_json, created_at FROM audit_logs WHERE target_id = ? ORDER BY id DESC LIMIT 50`,
			args:           []any{"cas_1"},
			wantContains:   []string{"idx_audit_logs_target_id"},
			forbidContains: []string{"TEMP B-TREE", "SCAN"},
		},
		{
			name:           "audit logs by target type uses target_type_id index without temp sort",
			query:          `SELECT id, actor_id, actor_role, action, target_type, target_id, detail_json, created_at FROM audit_logs WHERE target_type = ? ORDER BY id DESC LIMIT 50`,
			args:           []any{"case"},
			wantContains:   []string{"idx_audit_logs_target_type_id"},
			forbidContains: []string{"TEMP B-TREE", "SCAN"},
		},
		{
			name:           "counselor cases by rowid cross join drives from json_each",
			query:          `SELECT c.id FROM json_each(?) j CROSS JOIN cases c ON c.rowid = j.value`,
			args:           []any{"[1,2,3]"},
			wantContains:   []string{"SCAN j VIRTUAL TABLE", "SEARCH c USING INTEGER PRIMARY KEY"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "friend reactions batch cross join drives from json_each",
			query:          `SELECT r.message_id, r.user_id, r.emoji FROM json_each(?) j CROSS JOIN friend_message_reactions r ON r.friendship_id = ? AND r.message_id = j.value`,
			args:           []any{`["fmsg_1","fmsg_2"]`, "frd_1"},
			wantContains:   []string{"SCAN j VIRTUAL TABLE", "SEARCH r USING COVERING INDEX idx_friend_message_reactions_friendship_msg"},
			forbidContains: []string{"TEMP B-TREE"},
		},
		{
			name:           "web push delete by session uses user session index",
			query:          `DELETE FROM web_push_subscriptions WHERE user_id = ? AND session_token_hash = ? AND session_token_hash != ''`,
			args:           []any{"usr_1", "tokhash"},
			wantContains:   []string{"idx_web_push_subs_session_token_hash_user"},
			forbidContains: []string{"SCAN web_push_subscriptions"},
		},
		{
			name:           "web push active session check uses sessions pk",
			query:          `SELECT 1 FROM sessions WHERE token_hash = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > ? LIMIT 1`,
			args:           []any{"tokhash", "usr_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"sqlite_autoindex_sessions_1"},
			forbidContains: []string{"SCAN sessions"},
		},
		{
			name: "web push list single verifies session via pk without temp sort",
			query: `SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, COALESCE(u.prefs_json, '{}')
				FROM web_push_subscriptions sub
				JOIN users u ON u.id = sub.user_id
				WHERE u.status = ?
				  AND sub.user_id = ?
				  AND (sub.session_token_hash = '' OR EXISTS (
				      SELECT 1 FROM sessions s
				      WHERE s.token_hash = sub.session_token_hash
				        AND s.user_id = sub.user_id
				        AND s.revoked_at IS NULL
				        AND s.expires_at > ?
				  ))
				ORDER BY sub.updated_at DESC, sub.id DESC`,
			args:           []any{"active", "usr_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_web_push_subscriptions_user_sess_desc", "sqlite_autoindex_sessions_1"},
			forbidContains: []string{"SCAN sessions", "SCAN web_push_subscriptions", "TEMP B-TREE"},
		},
		{
			name: "web push list multi verifies session via pk",
			query: `SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, COALESCE(u.prefs_json, '{}')
				FROM web_push_subscriptions sub
				JOIN users u ON u.id = sub.user_id
				WHERE u.status = ?
				  AND sub.user_id IN (SELECT value FROM json_each(?))
				  AND (sub.session_token_hash = '' OR EXISTS (
				      SELECT 1 FROM sessions s
				      WHERE s.token_hash = sub.session_token_hash
				        AND s.user_id = sub.user_id
				        AND s.revoked_at IS NULL
				        AND s.expires_at > ?
				  ))
				ORDER BY sub.updated_at DESC, sub.id DESC`,
			args:           []any{"active", `["usr_1","usr_2"]`, "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_web_push_subscriptions_user_sess_desc", "sqlite_autoindex_sessions_1"},
			forbidContains: []string{"SCAN sessions", "SCAN web_push_subscriptions"},
		},
		{
			name: "web push list case staff verifies session via pk",
			query: `WITH assigned_ok AS (
					SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
					FROM users u
					JOIN counselor_schools cs ON cs.user_id = u.id
					WHERE ? != '' AND u.id = ? AND u.role = 'counselor' AND u.status = 'active' AND cs.school_id = ?
				),
				recipients AS (
					SELECT id, prefs_json FROM assigned_ok
					UNION ALL
					SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
					FROM counselor_schools cs
					JOIN users u ON u.id = cs.user_id
					WHERE cs.school_id = ? AND u.role = 'counselor' AND u.status = 'active'
					  AND NOT EXISTS (SELECT 1 FROM assigned_ok)
					UNION ALL
					SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
					FROM users u
					WHERE ? = 1 AND u.school_id = ? AND u.role = 'school_staff' AND u.status = 'active'
				)
				SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, r.prefs_json
				FROM recipients r
				JOIN web_push_subscriptions sub ON sub.user_id = r.id
				WHERE (sub.session_token_hash = '' OR EXISTS (
					SELECT 1 FROM sessions s
					WHERE s.token_hash = sub.session_token_hash
					  AND s.user_id = sub.user_id
					  AND s.revoked_at IS NULL
					  AND s.expires_at > ?
				))
				ORDER BY sub.updated_at DESC, sub.id DESC`,
			args:           []any{"", "", "sch_1", "sch_1", 1, "sch_1", "2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_web_push_subscriptions_user_sess_desc", "sqlite_autoindex_sessions_1"},
			forbidContains: []string{"SCAN sessions", "SCAN web_push_subscriptions"},
		},
		{
			name: "count active accepted friend pair uses unique partial covering user index",
			query: `SELECT
				(
					(SELECT COUNT(*)
					 FROM friendships f
					 JOIN users u ON u.id = f.user_high_id
					 WHERE f.user_low_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
					(SELECT COUNT(*)
					 FROM friendships f
					 JOIN users u ON u.id = f.user_low_id
					 WHERE f.user_high_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student')
				),
				(
					(SELECT COUNT(*)
					 FROM friendships f
					 JOIN users u ON u.id = f.user_high_id
					 WHERE f.user_low_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
					(SELECT COUNT(*)
					 FROM friendships f
					 JOIN users u ON u.id = f.user_low_id
					 WHERE f.user_high_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student')
				)`,
			args: []any{"usr_1", "usr_1", "usr_2", "usr_2"},
			wantContains: []string{
				"COVERING INDEX idx_users_active_student_uid",
				"COVERING INDEX idx_friendships_low_status_req_high",
				"COVERING INDEX idx_friendships_high_status_req_low",
			},
			forbidContains: []string{"SCAN users", "SCAN friendships", "TEMP B-TREE"},
		},
		{
			name: "count friend pair limits uses unique partial covering user index",
			query: `SELECT COALESCE(SUM(actor_cnt), 0), COALESCE(SUM(target_cnt), 0) FROM (
				SELECT 1 AS actor_cnt, 0 AS target_cnt
				FROM friendships f
				JOIN users u ON u.id = f.user_high_id
				WHERE f.user_low_id = ? AND f.status IN ('accepted', 'pending') AND (f.status = 'accepted' OR f.requester_id = ?) AND u.status = 'active' AND u.role = 'student'
				UNION ALL
				SELECT 1 AS actor_cnt, 0 AS target_cnt
				FROM friendships f
				JOIN users u ON u.id = f.user_low_id
				WHERE f.user_high_id = ? AND f.status IN ('accepted', 'pending') AND (f.status = 'accepted' OR f.requester_id = ?) AND u.status = 'active' AND u.role = 'student'
				UNION ALL
				SELECT 0 AS actor_cnt, COUNT(*) AS target_cnt
				FROM friendships f
				JOIN users u ON u.id = f.user_high_id
				WHERE f.user_low_id = ? AND f.status = 'pending' AND f.requester_id != ? AND u.status = 'active' AND u.role = 'student'
				UNION ALL
				SELECT 0 AS actor_cnt, COUNT(*) AS target_cnt
				FROM friendships f
				JOIN users u ON u.id = f.user_low_id
				WHERE f.user_high_id = ? AND f.status = 'pending' AND f.requester_id != ? AND u.status = 'active' AND u.role = 'student'
			)`,
			args: []any{"usr_1", "usr_1", "usr_1", "usr_1", "usr_2", "usr_2", "usr_2", "usr_2"},
			wantContains: []string{
				"COVERING INDEX idx_users_active_student_uid",
				"COVERING INDEX idx_friendships_low_status_req_high",
				"COVERING INDEX idx_friendships_high_status_req_low",
			},
			forbidContains: []string{"SCAN users", "SCAN friendships", "TEMP B-TREE"},
		},
		{
			name: "prune orphaned web push subscriptions drives from session indexes",
			query: `DELETE FROM web_push_subscriptions
				WHERE session_token_hash != ''
				  AND session_token_hash IN (
				      SELECT token_hash FROM (
				          SELECT token_hash FROM sessions WHERE expires_at <= ? LIMIT 500
				      )
				      UNION ALL
				      SELECT token_hash FROM (
				          SELECT token_hash FROM sessions WHERE revoked_at IS NOT NULL AND revoked_at <= ? LIMIT 500
				      )
				  )
				RETURNING user_id`,
			args: []any{"2026-01-01T00:00:00.000000Z", "2026-01-01T00:00:00.000000Z"},
			wantContains: []string{
				"idx_web_push_subs_session_token_hash",
				"idx_sessions_expires_at",
				"idx_sessions_revoked_at",
			},
			forbidContains: []string{"SCAN web_push_subscriptions", "SCAN sessions", "TEMP B-TREE"},
		},
		{
			name: "prune orphaned session web push subs uses covering partial index",
			query: `DELETE FROM web_push_subscriptions
				WHERE rowid IN (
					SELECT sub.rowid
					FROM web_push_subscriptions sub
					WHERE sub.session_token_hash != ''
					  AND NOT EXISTS (
						  SELECT 1 FROM sessions s
						  WHERE s.token_hash = sub.session_token_hash
							AND s.user_id = sub.user_id
							AND s.revoked_at IS NULL
							AND s.expires_at > ?
					  )
					LIMIT 500
				)
				RETURNING user_id`,
			args:           []any{"2026-01-01T00:00:00.000000Z"},
			wantContains:   []string{"COVERING INDEX idx_web_push_subs_session_token_hash_user", "sqlite_autoindex_sessions_1"},
			forbidContains: []string{"SCAN sessions", "TEMP B-TREE"},
		},
		{
			name:           "count user web push subscriptions uses covering index",
			query:          `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`,
			args:           []any{"usr_1"},
			wantContains:   []string{"COVERING INDEX idx_web_push_subscriptions_user_sess_desc"},
			forbidContains: []string{"SCAN web_push_subscriptions"},
		},
		{
			name: "recent sender friend messages uses partial sender active index",
			query: `SELECT body
				FROM friend_messages
				WHERE friendship_id = ? AND sender_id = ? AND recalled_at = '' AND created_at >= ?
				ORDER BY created_at DESC, id DESC
				LIMIT ?`,
			args:           []any{"fr_1", "usr_1", "2026-01-01T00:00:00.000000Z", 23},
			wantContains:   []string{"idx_friend_messages_sender_active_created"},
			forbidContains: []string{"SCAN friend_messages", "TEMP B-TREE"},
		},
		{
			name: "reconcile orphaned files batch uses primary key index",
			query: `SELECT ca.case_id, ca.id
				FROM case_attachments ca
				WHERE ca.id IN (SELECT value FROM json_each(?))
				  AND ca.file_path IS NOT NULL AND ca.file_path != ''`,
			args:           []any{`["att_1","att_2"]`},
			wantContains:   []string{"sqlite_autoindex_case_attachments_1"},
			forbidContains: []string{"SCAN ca"},
		},
		{
			name: "reconcile orphaned dirs batch uses stored covering index",
			query: `SELECT DISTINCT ca.case_id
				FROM json_each(?) j
				CROSS JOIN case_attachments ca ON ca.case_id = j.value
				WHERE ca.file_path IS NOT NULL AND ca.file_path != ''`,
			args:           []any{`["cas_1","cas_2"]`},
			wantContains:   []string{"COVERING INDEX idx_case_attachments_stored_case_id"},
			forbidContains: []string{"SCAN ca"},
		},
	}

	for _, tc := range planChecks {
		t.Run(tc.name, func(t *testing.T) {
			plan := explainPlan(t, st.readerDB(), tc.query, tc.args...)
			t.Logf("plan: %s", plan)
			for _, want := range tc.wantContains {
				if !strings.Contains(plan, want) {
					t.Fatalf("plan %q missing expected %q", plan, want)
				}
			}
			for _, forbid := range tc.forbidContains {
				if strings.Contains(plan, forbid) {
					t.Fatalf("plan %q contains forbidden %q", plan, forbid)
				}
			}
		})
	}

	var migCount int
	if err := st.readerDB().QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migCount); err != nil {
		t.Fatal(err)
	}
	if migCount != 22 {
		t.Fatalf("schema_migrations count = %d, want 22", migCount)
	}

	var obsoleteCount int
	if err := st.readerDB().QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name IN ('idx_cases_school_lane_status_sla', 'idx_cases_school_created', 'idx_users_created_id', 'idx_users_school_created_id', 'idx_friendships_low_status_updated', 'idx_friendships_high_status_updated', 'idx_users_active_student_id', 'idx_web_push_subscriptions_user_desc', 'idx_audit_logs_target', 'idx_case_messages_student_recent', 'idx_case_messages_student_case', 'idx_web_push_subs_session_token_hash')",
	).Scan(&obsoleteCount); err != nil {
		t.Fatal(err)
	}
	if obsoleteCount != 0 {
		t.Fatalf("obsolete indexes still present: count = %d", obsoleteCount)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatalf("reopen New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if !reopened.performanceIndexesReady(ctx) {
		t.Fatal("expected performanceIndexesReady=true on reopened database")
	}
}

func TestParseTimeMicroUTCEdgeCases(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw     string
		wantOK  bool
		wantUTC string
	}{
		{raw: "2026-04-19T12:34:56.789012Z", wantOK: true, wantUTC: "2026-04-19T12:34:56.789012Z"},
		{raw: "2024-02-29T23:59:59.000001Z", wantOK: true, wantUTC: "2024-02-29T23:59:59.000001Z"},
		{raw: "2026-04-19T12:34:56Z", wantOK: true, wantUTC: "2026-04-19T12:34:56.000000Z"},
		{raw: "2026-04-19T19:34:56+07:00", wantOK: true, wantUTC: "2026-04-19T12:34:56.000000Z"},
		{raw: "2025-02-29T12:00:00.000000Z", wantOK: false},
		{raw: "2026-04-31T12:00:00.000000Z", wantOK: false},
		{raw: "2027-01-01T0:00:00Z", wantOK: false},
		{raw: "not-a-timestamp", wantOK: false},
	}
	for _, tc := range cases {
		parsed, err := ParseTime(tc.raw)
		if tc.wantOK {
			if err != nil {
				t.Fatalf("ParseTime(%q) unexpected error: %v", tc.raw, err)
			}
			if got := FormatTime(parsed); got != tc.wantUTC {
				t.Fatalf("FormatTime(ParseTime(%q)) = %q, want %q", tc.raw, got, tc.wantUTC)
			}
		} else if err == nil {
			t.Fatalf("ParseTime(%q) succeeded (%v), want error", tc.raw, parsed)
		}
	}
}

func TestStoreOpenWithSpecialCharsInDataDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "keben#dir?x=1%20test")
	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := os.Stat(filepath.Join(dir, "keben.db")); err != nil {
		t.Fatalf("expected keben.db inside special-char dir: %v", err)
	}
	school, _, err := st.CreateSchool(context.Background(), "THCS Uri", SchoolLevelTHCS, 0, 0, "", 10, time.Time{})
	if err != nil || school.ID == "" {
		t.Fatalf("CreateSchool inside special-char dir failed: school=%+v err=%v", school, err)
	}
}

func TestDatabaseFilePermissionsRestricted(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "db-perms")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("data dir mode = %04o, want 0700", perm)
	}

	dbInfo, err := os.Stat(filepath.Join(dir, "keben.db"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := dbInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("keben.db mode = %04o, want 0600", perm)
	}
}

func TestLegacyImportSkipsDuplicateAndDisabledSessions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	school, inv, err := st.CreateSchool(ctx, "THCS Legacy", SchoolLevelTHCS, 0, 0, "LEG11111", 10, time.Time{})
	if err != nil || school.ID == "" {
		t.Fatalf("CreateSchool error = %v", err)
	}
	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "existing.stu",
		Password:   "secret123",
		Name:       "Existing",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	legacyJSON := `{
		"users": {
			"usr_dup_diff_id": {
				"id": "usr_dup_diff_id",
				"username": "existing.stu",
				"name": "Duplicate",
				"pass_hash": "x",
				"role": "student",
				"status": "active",
				"token": "tok_should_not_attach"
			},
			"usr_disabled_legacy": {
				"id": "usr_disabled_legacy",
				"username": "disabled.legacy",
				"name": "Disabled",
				"pass_hash": "x",
				"role": "student",
				"status": "disabled",
				"token": "tok_disabled_legacy"
			},
			"usr_active_legacy": {
				"id": "usr_active_legacy",
				"username": "active.legacy",
				"name": "Active",
				"pass_hash": "x",
				"role": "student",
				"status": "active",
				"token": "tok_active_legacy"
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	reopened, err := New(dir)
	if err != nil {
		t.Fatalf("reopen with duplicate legacy user failed: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	if _, err := reopened.AuthenticateToken(ctx, "tok_should_not_attach"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("duplicate user token err = %v, want ErrInvalidCredentials", err)
	}
	if _, err := reopened.AuthenticateToken(ctx, "tok_disabled_legacy"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("disabled legacy token err = %v, want ErrInvalidCredentials", err)
	}
	activeUser, err := reopened.AuthenticateToken(ctx, "tok_active_legacy")
	if err != nil || activeUser.ID != "usr_active_legacy" {
		t.Fatalf("active legacy token lookup failed: user=%+v err=%v", activeUser, err)
	}
}

func TestCrossProcessDiskCacheInvalidation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	storeA, err := New(dir)
	if err != nil {
		t.Fatalf("New storeA: %v", err)
	}
	t.Cleanup(func() { _ = storeA.Close() })

	storeB, err := New(dir)
	if err != nil {
		t.Fatalf("New storeB: %v", err)
	}
	t.Cleanup(func() { _ = storeB.Close() })

	ctx := context.Background()
	school, invite, err := storeA.CreateSchool(ctx, "THCS Cache", SchoolLevelTHCS, 240, 1440, "CACHEINV", 50, time.Now().UTC().Add(24*time.Hour))
	if err != nil {
		t.Fatalf("CreateSchool: %v", err)
	}

	stu1, stu1Token, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "cache_stu_1",
		Name:       "Student One",
		Password:   "pass1234",
	})
	if err != nil {
		t.Fatalf("RegisterStudent stu1: %v", err)
	}
	stu2, stu2Token, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "cache_stu_2",
		Name:       "Student Two",
		Password:   "pass1234",
	})
	if err != nil {
		t.Fatalf("RegisterStudent stu2: %v", err)
	}
	counselor, err := storeA.CreateStaffUser(ctx, "cache_cns", "Counselor", "pass1234", RoleCounselor, "")
	if err != nil {
		t.Fatalf("CreateStaffUser counselor: %v", err)
	}
	if _, _, err := storeA.AssignCounselorSchools(ctx, counselor.ID, []string{school.ID}); err != nil {
		t.Fatalf("AssignCounselorSchools: %v", err)
	}
	staff, err := storeA.CreateStaffUser(ctx, "cache_staff", "Staff", "pass1234", RoleSchoolStaff, school.ID)
	if err != nil {
		t.Fatalf("CreateStaffUser staff: %v", err)
	}

	req, _, err := storeA.SendFriendRequest(ctx, stu1, stu2.FriendCode)
	if err != nil {
		t.Fatalf("SendFriendRequest: %v", err)
	}
	if _, err := storeA.AcceptFriendRequest(ctx, stu2, req.FriendshipID); err != nil {
		t.Fatalf("AcceptFriendRequest: %v", err)
	}

	createdCase, err := storeA.CreateCase(ctx, stu1, CreateCaseInput{
		Category:         CategoryCyberbullying,
		Description:      "initial case body",
		IncidentLocation: "hanh lang",
		OccurredAt:       "08:30",
	})
	if err != nil {
		t.Fatalf("CreateCase: %v", err)
	}

	for i := 0; i < 2; i++ {
		if _, err := storeA.AuthenticateToken(ctx, stu1Token); err != nil {
			t.Fatalf("warm auth stu1: %v", err)
		}
		if _, err := storeA.AuthenticateToken(ctx, stu2Token); err != nil {
			t.Fatalf("warm auth stu2: %v", err)
		}
		summary, err := storeA.GetSchoolMoodSummary(ctx, staff, "", 7)
		if err != nil {
			t.Fatalf("warm mood summary: %v", err)
		}
		if summary.SufficientSample {
			t.Fatalf("expected insufficient mood sample initially")
		}
		heatmap, err := storeA.GetSchoolHeatmapForSchool(ctx, staff, "", 30)
		if err != nil {
			t.Fatalf("warm heatmap: %v", err)
		}
		if heatmap.SufficientSample {
			t.Fatalf("expected insufficient heatmap sample initially")
		}
		cases, err := storeA.ListCounselorCases(ctx, counselor, CounselorCaseFilter{})
		if err != nil {
			t.Fatalf("warm counselor cases: %v", err)
		}
		if len(cases) != 1 {
			t.Fatalf("initial counselor cases = %d, want 1", len(cases))
		}
		cases[0].Description = "mutated by caller"

		detail, err := storeA.GetStudentCaseDetail(ctx, stu1.ID, createdCase.ID)
		if err != nil {
			t.Fatalf("warm case detail: %v", err)
		}
		if len(detail.Messages) != 0 {
			t.Fatalf("initial messages = %d, want 0", len(detail.Messages))
		}
		friends, err := storeA.ListFriends(ctx, stu1)
		if err != nil {
			t.Fatalf("warm friends: %v", err)
		}
		if len(friends) != 1 || friends[0].LastMessageBody != "" {
			t.Fatalf("unexpected initial friends: %+v", friends)
		}
		friends[0].LastMessageBody = "mutated by caller"
	}

	reloadedCases, err := storeA.ListCounselorCases(ctx, counselor, CounselorCaseFilter{})
	if err != nil || len(reloadedCases) != 1 || reloadedCases[0].Description != "initial case body" {
		t.Fatalf("defensive copy broken for counselor cases: %+v err=%v", reloadedCases, err)
	}
	reloadedFriends, err := storeA.ListFriends(ctx, stu1)
	if err != nil || len(reloadedFriends) != 1 || reloadedFriends[0].LastMessageBody != "" {
		t.Fatalf("defensive copy broken for friends: %+v err=%v", reloadedFriends, err)
	}

	if _, err := storeB.SetUserDisabled(ctx, stu1.ID, true); err != nil {
		t.Fatalf("storeB SetUserDisabled: %v", err)
	}
	if _, err := storeA.AuthenticateToken(ctx, stu1Token); !errors.Is(err, ErrInvalidCredentials) && !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("storeA did not observe disabled user from storeB: err=%v", err)
	}

	if err := storeB.Logout(ctx, stu2Token); err != nil {
		t.Fatalf("storeB Logout: %v", err)
	}
	if _, err := storeA.AuthenticateToken(ctx, stu2Token); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("storeA did not observe revoked session from storeB: err=%v", err)
	}

	if _, err := storeB.SetUserDisabled(ctx, stu1.ID, false); err != nil {
		t.Fatalf("storeB re-enable stu1: %v", err)
	}

	if _, _, err := storeB.AddCaseMessage(ctx, stu1, createdCase.ID, "follow up from storeB"); err != nil {
		t.Fatalf("storeB AddCaseMessage: %v", err)
	}
	detailAfter, err := storeA.GetStudentCaseDetail(ctx, stu1.ID, createdCase.ID)
	if err != nil {
		t.Fatalf("storeA GetStudentCaseDetail after storeB write: %v", err)
	}
	if len(detailAfter.Messages) != 1 || detailAfter.Messages[0].Body != "follow up from storeB" {
		t.Fatalf("storeA did not observe case message from storeB: %+v", detailAfter.Messages)
	}

	if _, err := storeB.CreateCase(ctx, stu2, CreateCaseInput{
		Category:         CategoryIsolation,
		Description:      "second case from storeB",
		IncidentLocation: "san truong",
		OccurredAt:       "14:00",
	}); err != nil {
		t.Fatalf("storeB CreateCase: %v", err)
	}
	casesAfter, err := storeA.ListCounselorCases(ctx, counselor, CounselorCaseFilter{})
	if err != nil {
		t.Fatalf("storeA ListCounselorCases after storeB write: %v", err)
	}
	if len(casesAfter) != 2 {
		t.Fatalf("storeA counselor cases = %d, want 2", len(casesAfter))
	}

	if _, err := storeB.SendFriendMessage(ctx, stu2, req.FriendshipID, "hello from storeB"); err != nil {
		t.Fatalf("storeB SendFriendMessage: %v", err)
	}
	friendsAfter, err := storeA.ListFriends(ctx, stu1)
	if err != nil {
		t.Fatalf("storeA ListFriends after storeB write: %v", err)
	}
	if len(friendsAfter) != 1 || friendsAfter[0].LastMessageBody != "hello from storeB" {
		t.Fatalf("storeA did not observe friend message from storeB: %+v", friendsAfter)
	}

	for idx := 0; idx < 10; idx++ {
		extraStu, _, regErr := storeB.RegisterStudent(ctx, RegisterStudentInput{
			InviteCode: invite.Code,
			Username:   fmt.Sprintf("hm_stu_%d", idx),
			Name:       "HM",
			Password:   "pass1234",
		})
		if regErr != nil {
			t.Fatalf("storeB RegisterStudent %d: %v", idx, regErr)
		}
		if _, moodErr := storeB.CreateMoodCheckin(ctx, extraStu, MoodCheckinInput{
			MoodLevel:  4,
			ContextTag: "school",
		}); moodErr != nil {
			t.Fatalf("storeB CreateMoodCheckin %d: %v", idx, moodErr)
		}
		if _, caseErr := storeB.CreateCase(ctx, extraStu, CreateCaseInput{
			Category:         CategoryCyberbullying,
			Description:      "heatmap case",
			IncidentLocation: "Cổng trường",
			OccurredAt:       "08:00",
		}); caseErr != nil {
			t.Fatalf("storeB CreateCase %d: %v", idx, caseErr)
		}
	}
	summaryAfter, err := storeA.GetSchoolMoodSummary(ctx, staff, "", 7)
	if err != nil {
		t.Fatalf("storeA GetSchoolMoodSummary after storeB writes: %v", err)
	}
	if !summaryAfter.SufficientSample || summaryAfter.UniqueStudents < minSchoolMoodStudents {
		t.Fatalf("storeA did not observe mood updates from storeB: %+v", summaryAfter)
	}
	heatmapAfter, err := storeA.GetSchoolHeatmapForSchool(ctx, staff, "", 30)
	if err != nil {
		t.Fatalf("storeA GetSchoolHeatmapForSchool after storeB writes: %v", err)
	}
	if !heatmapAfter.SufficientSample || heatmapAfter.DistinctReporters < HeatmapMinReporters {
		t.Fatalf("storeA did not observe heatmap updates from storeB: %+v", heatmapAfter)
	}

	_, freshToken, err := storeA.Login(ctx, "cache_stu_1", "pass1234")
	if err != nil {
		t.Fatalf("storeA Login stu1: %v", err)
	}
	if _, err := storeA.AuthenticateToken(ctx, freshToken); err != nil {
		t.Fatalf("storeA warm freshToken: %v", err)
	}
	if _, err := storeB.SetUserDisabled(ctx, stu1.ID, true); err != nil {
		t.Fatalf("storeB disable stu1 before interleaved mood write: %v", err)
	}
	if _, err := storeA.CreateMoodCheckin(ctx, stu2, MoodCheckinInput{MoodLevel: 5, ContextTag: "home"}); err != nil {
		t.Fatalf("storeA CreateMoodCheckin interleaved: %v", err)
	}
	if _, err := storeA.AuthenticateToken(ctx, freshToken); !errors.Is(err, ErrInvalidCredentials) && !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("storeA missed external auth invalidation across unrelated local write: err=%v", err)
	}
}

func TestCrossProcessSameMtimeInvalidationAndConcurrentClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	storeA, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()

	storeB, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()

	_, inv, err := storeA.CreateSchool(ctx, "THPT SHM", SchoolLevelTHPT, 240, 1440, "SHM001", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, tok, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.shm",
		Password:   "password123",
		Name:       "SHM",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok); err != nil {
		t.Fatal(err)
	}

	if _, err := storeB.SetUserDisabled(ctx, stu.ID, true); err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_ = os.Chtimes(filepath.Join(dir, "keben.db-wal"), fixed, fixed)
	_ = os.Chtimes(filepath.Join(dir, "keben.db-shm"), fixed, fixed)
	if _, err := storeA.AuthenticateToken(ctx, tok); !errors.Is(err, ErrInvalidCredentials) && !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("expected storeA to detect external WAL update even with unchanged mtime, got err=%v", err)
	}

	var closeWG sync.WaitGroup
	for range 4 {
		closeWG.Add(1)
		go func() {
			defer closeWG.Done()
			_ = storeA.Close()
		}()
	}
	closeWG.Wait()
}

func TestLegacyImportBackupFilePermissions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "state.json")
	if err := os.WriteFile(legacyPath, []byte(`{"users":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	info, err := os.Stat(legacyPath + ".bak")
	if err != nil {
		t.Fatalf("expected state.json.bak: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("state.json.bak permissions = %o, want 600", perm)
	}
}

func TestFineGrainedAuthCacheInvalidationAndCounselorSchoolsCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	storeA, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()

	storeB, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()

	sch1, inv1, err := storeA.CreateSchool(ctx, "THPT Fine 1", SchoolLevelTHPT, 240, 1440, "FINE01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	sch2, _, err := storeA.CreateSchool(ctx, "THPT Fine 2", SchoolLevelTHPT, 240, 1440, "FINE02", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	admin, err := storeA.CreateStaffUser(ctx, "fine_admin", "Admin", "pass1234", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := storeA.CreateStaffUser(ctx, "fine_cns", "Counselor", "pass1234", RoleCounselor, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := storeA.AssignCounselorSchools(ctx, counselor.ID, []string{sch1.ID}); err != nil {
		t.Fatal(err)
	}

	stu1, stu1Token, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv1.Code,
		Username:   "fine_stu1",
		Name:       "Student One",
		Password:   "pass1234",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, stu2Token, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv1.Code,
		Username:   "fine_stu2",
		Name:       "Student Two",
		Password:   "pass1234",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := storeA.AuthenticateToken(ctx, stu1Token); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AuthenticateToken(ctx, stu2Token); err != nil {
		t.Fatal(err)
	}

	authGenBefore := storeA.authGen.Load()

	_, stu1SecondToken, err := storeA.Login(ctx, "fine_stu1", "pass1234")
	if err != nil {
		t.Fatal(err)
	}
	if got := storeA.authGen.Load(); got != authGenBefore {
		t.Fatalf("Login bumped authGen from %d to %d", authGenBefore, got)
	}

	if _, _, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv1.Code,
		Username:   "fine_stu3",
		Name:       "Student Three",
		Password:   "pass1234",
	}); err != nil {
		t.Fatal(err)
	}
	if got := storeA.authGen.Load(); got != authGenBefore {
		t.Fatalf("RegisterStudent bumped authGen from %d to %d", authGenBefore, got)
	}

	sosLabel := "SOS"
	if _, err := storeA.PatchPreferences(ctx, stu1.ID, UserPreferencesPatch{QuickReportLabel: &sosLabel}); err != nil {
		t.Fatal(err)
	}
	if got := storeA.authGen.Load(); got != authGenBefore {
		t.Fatalf("PatchPreferences bumped authGen from %d to %d", authGenBefore, got)
	}
	authedStu1, err := storeA.AuthenticateToken(ctx, stu1Token)
	if err != nil {
		t.Fatal(err)
	}
	if authedStu1.Prefs.QuickReportLabel != "SOS" {
		t.Fatalf("QuickReportLabel after PatchPreferences = %q, want %q", authedStu1.Prefs.QuickReportLabel, "SOS")
	}

	if _, err := storeA.SetPasscode(ctx, stu1.ID, SetPasscodeInput{NewPasscode: "2468"}); err != nil {
		t.Fatal(err)
	}
	if got := storeA.authGen.Load(); got != authGenBefore {
		t.Fatalf("SetPasscode bumped authGen from %d to %d", authGenBefore, got)
	}
	authedStu1, err = storeA.AuthenticateToken(ctx, stu1Token)
	if err != nil {
		t.Fatal(err)
	}
	if !authedStu1.HasPasscode {
		t.Fatal("expected HasPasscode=true immediately after SetPasscode")
	}

	if err := storeA.Logout(ctx, stu1Token); err != nil {
		t.Fatal(err)
	}
	if got := storeA.authGen.Load(); got != authGenBefore {
		t.Fatalf("Logout bumped authGen from %d to %d", authGenBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, stu1Token); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("revoked token err = %v, want ErrInvalidCredentials", err)
	}
	if _, err := storeA.AuthenticateToken(ctx, stu1SecondToken); err != nil {
		t.Fatalf("second session should remain valid after single-token Logout: %v", err)
	}
	if _, err := storeA.AuthenticateToken(ctx, stu2Token); err != nil {
		t.Fatalf("unrelated user token should remain valid: %v", err)
	}

	schools, err := storeA.CounselorSchoolIDs(ctx, counselor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(schools) != 1 || schools[0] != sch1.ID {
		t.Fatalf("CounselorSchoolIDs initial = %v, want [%s]", schools, sch1.ID)
	}
	schoolsCached, err := storeA.CounselorSchoolIDs(ctx, counselor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(schoolsCached) != 1 || schoolsCached[0] != sch1.ID {
		t.Fatalf("CounselorSchoolIDs cached = %v, want [%s]", schoolsCached, sch1.ID)
	}

	if _, err := storeA.SetManagedCounselorSchools(ctx, admin, counselor.ID, []string{sch2.ID}); err != nil {
		t.Fatal(err)
	}
	schoolsAfterManaged, err := storeA.CounselorSchoolIDs(ctx, counselor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(schoolsAfterManaged) != 1 || schoolsAfterManaged[0] != sch2.ID {
		t.Fatalf("CounselorSchoolIDs after SetManagedCounselorSchools = %v, want [%s]", schoolsAfterManaged, sch2.ID)
	}

	if _, _, err := storeB.AssignCounselorSchools(ctx, counselor.ID, []string{sch1.ID}); err != nil {
		t.Fatal(err)
	}
	schoolsAfterCrossProcess, err := storeA.CounselorSchoolIDs(ctx, counselor.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantFirst, wantSecond := sch1.ID, sch2.ID
	if wantSecond < wantFirst {
		wantFirst, wantSecond = wantSecond, wantFirst
	}
	if len(schoolsAfterCrossProcess) != 2 || schoolsAfterCrossProcess[0] != wantFirst || schoolsAfterCrossProcess[1] != wantSecond {
		t.Fatalf("CounselorSchoolIDs after cross-process AssignCounselorSchools = %v, want [%s %s]", schoolsAfterCrossProcess, wantFirst, wantSecond)
	}
}

func TestAuthCacheTOCTOUAndMonotonicLowercaseZ(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT CacheRace", SchoolLevelTHPT, 240, 1440, "RACEAUTH1", 50, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, tok, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "race_stu",
		Name:       "Race Student",
		Password:   "pass1234",
	})
	if err != nil {
		t.Fatal(err)
	}

	tokenDigest := sha256.Sum256([]byte(tok))
	snapExt, cacheable := st.syncExternalStamp(cacheDomainAuth)
	if !cacheable {
		t.Fatal("expected cacheable auth state")
	}
	snapAuth := st.authGen.Load()
	snapAuthMut := st.authMutationSeq.Load()
	if !st.canCommitAuthCacheWrite(snapExt, snapAuth, snapAuthMut) {
		t.Fatal("expected initial canCommitAuthCacheWrite=true")
	}

	shard := &st.readCache.authShards[tokenDigest[0]&(authCacheShardCount-1)]
	shard.evictMu.Lock()
	putDone := make(chan struct{})
	go func() {
		defer close(putDone)
		st.readCache.putAuth(tokenDigest, cachedAuthEntry{
			extGen:    snapExt,
			authGen:   snapAuth,
			user:      stu,
			expiresAt: time.Now().UTC().Add(time.Hour),
		}, time.Now().UTC(), func() bool {
			return st.canCommitAuthCacheWrite(snapExt, snapAuth, snapAuthMut)
		})
	}()
	st.authMutationSeq.Add(1)
	if _, loaded := shard.entries.LoadAndDelete(tokenDigest); loaded {
		shard.count.Add(-1)
	}
	shard.evictMu.Unlock()
	<-putDone

	if _, ok := st.readCache.getAuth(tokenDigest, snapExt, snapAuth); ok {
		t.Fatal("stale putAuth populated shard after concurrent authMutationSeq bump")
	}

	for iter := 0; iter < 15; iter++ {
		_, iterTok, err := st.Login(ctx, "race_stu", "pass1234")
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _ = st.AuthenticateToken(ctx, iterTok)
			}()
		}
		wg.Add(1)
		var logoutErr error
		go func() {
			defer wg.Done()
			<-start
			logoutErr = st.Logout(ctx, iterTok)
		}()
		close(start)
		wg.Wait()
		if logoutErr != nil {
			t.Fatalf("Logout iter %d error = %v", iter, logoutErr)
		}
		if _, err := st.AuthenticateToken(ctx, iterTok); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("revoked token iter %d err = %v, want ErrInvalidCredentials", iter, err)
		}
	}

	lowerRaw := "2026-01-01T00:00:00z"
	clamped := clampMonotonicTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), lowerRaw)
	if got := FormatTime(clamped); got <= lowerRaw {
		t.Fatalf("clampMonotonicTime(%q) formatted as %q, want lexicographically greater", lowerRaw, got)
	}
}

func TestScopedInvalidationsAuthFreshAndWriteSemaphoreCancel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	admin, err := st.CreateStaffUser(ctx, "scoped_adm", "Admin", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	sch1, inv1, err := st.CreateSchool(ctx, "THPT Scope 1", SchoolLevelTHPT, 240, 1440, "SCOPE001", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	cns, err := st.CreateStaffUser(ctx, "scoped_cns", "Counselor", "secret123", RoleCounselor, sch1.ID)
	if err != nil {
		t.Fatal(err)
	}
	stu, tok, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv1.Code,
		Username:   "scoped_stu",
		Password:   "secret123",
		Name:       "Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AuthenticateToken(ctx, tok); err != nil {
		t.Fatal(err)
	}

	authGenBefore := st.authGen.Load()
	extSnap, authSeqSnap := st.AuthCacheGen()
	if extSnap == 0 || authSeqSnap == 0 || !st.AuthTokensFresh(extSnap, authSeqSnap) {
		t.Fatalf("expected valid AuthCacheGen & AuthTokensFresh=true, got (%d, %d)", extSnap, authSeqSnap)
	}

	sch2, _, err := st.CreateSchool(ctx, "THPT Scope 2", SchoolLevelTHPT, 240, 1440, "SCOPE002", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got := st.authGen.Load(); got != authGenBefore {
		t.Fatalf("CreateSchool bumped authGen from %d to %d", authGenBefore, got)
	}
	if !st.AuthTokensFresh(extSnap, authSeqSnap) {
		t.Fatal("CreateSchool unexpectedly invalidated AuthTokensFresh")
	}

	if _, err := st.SetManagedCounselorSchools(ctx, admin, cns.ID, []string{sch1.ID, sch2.ID}); err != nil {
		t.Fatal(err)
	}
	if got := st.authGen.Load(); got != authGenBefore {
		t.Fatalf("SetManagedCounselorSchools bumped authGen from %d to %d", authGenBefore, got)
	}
	cnsSchools, err := st.ListCounselorSchools(ctx, cns.ID)
	if err != nil || len(cnsSchools) != 2 {
		t.Fatalf("ListCounselorSchools = (len=%d, err=%v), want 2", len(cnsSchools), err)
	}
	allSchools, err := st.ListSchools(ctx, admin)
	if err != nil || len(allSchools) != 2 {
		t.Fatalf("ListSchools = (len=%d, err=%v), want 2", len(allSchools), err)
	}

	createdCase, err := st.CreateCase(ctx, stu, CreateCaseInput{Category: CategoryCyberbullying, Description: "test case"})
	if err != nil {
		t.Fatal(err)
	}
	hmGenBefore := st.heatmapGen.Load()
	if _, _, err := st.AddCaseMessage(ctx, stu, createdCase.ID, "follow up"); err != nil {
		t.Fatal(err)
	}
	if got := st.heatmapGen.Load(); got != hmGenBefore {
		t.Fatalf("AddCaseMessage bumped heatmapGen from %d to %d", hmGenBefore, got)
	}
	escTrue := true
	if _, err := st.UpdateCounselorCase(ctx, cns, createdCase.ID, CounselorCasePatch{EscalatedToSchool: &escTrue}); err != nil {
		t.Fatal(err)
	}
	if got := st.heatmapGen.Load(); got != hmGenBefore {
		t.Fatalf("UpdateCounselorCase(non-flagged) bumped heatmapGen from %d to %d", hmGenBefore, got)
	}
	flagTrue := true
	if _, err := st.UpdateCounselorCase(ctx, cns, createdCase.ID, CounselorCasePatch{FlaggedUnreliable: &flagTrue}); err != nil {
		t.Fatal(err)
	}
	if got := st.heatmapGen.Load(); got <= hmGenBefore {
		t.Fatalf("UpdateCounselorCase(FlaggedUnreliable) did not bump heatmapGen: %d -> %d", hmGenBefore, got)
	}

	if _, err := st.ResetManagedUserPassword(ctx, admin, stu.ID, "newpass123"); err != nil {
		t.Fatal(err)
	}
	if got := st.authGen.Load(); got != authGenBefore {
		t.Fatalf("ResetManagedUserPassword bumped global authGen from %d to %d", authGenBefore, got)
	}
	if st.AuthTokensFresh(extSnap, authSeqSnap) {
		t.Fatal("AuthTokensFresh remained true after ResetManagedUserPassword")
	}
	if _, err := st.AuthenticateToken(ctx, tok); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("revoked token after password reset err = %v, want ErrInvalidCredentials", err)
	}

	st.writeSem <- struct{}{}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	err = st.WithWriteTx(cancelCtx, func(tx *sql.Tx) error {
		t.Fatal("callback must not execute on canceled context")
		return nil
	})
	<-st.writeSem
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled WithWriteTx err = %v, want context.Canceled", err)
	}
	if st.localWriteInFlight.Load() {
		t.Fatal("localWriteInFlight left true after canceled write")
	}
}

func TestExportedCacheTokensAndWriteConnRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT Token", SchoolLevelTHPT, 240, 1440, "TOKEN001", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	cns, err := st.CreateStaffUser(ctx, "tok_cns", "Counselor", "secret123", RoleCounselor, sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	stu1, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "tok_stu1",
		Password:   "secret123",
		Name:       "Student 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu2, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "tok_stu2",
		Password:   "secret123",
		Name:       "Student 2",
	})
	if err != nil {
		t.Fatal(err)
	}

	_, _, _, cnsCase1, ok := st.CounselorCasesCacheToken(cns.ID)
	if !ok {
		t.Fatal("CounselorCasesCacheToken ok=false")
	}
	_, stuCase1, ok := st.StudentCasesCacheToken()
	if !ok {
		t.Fatal("StudentCasesCacheToken ok=false")
	}
	_, schCase1, ok := st.SchoolCasesCacheToken()
	if !ok {
		t.Fatal("SchoolCasesCacheToken ok=false")
	}
	_, hm1, ok := st.HeatmapCacheToken()
	if !ok {
		t.Fatal("HeatmapCacheToken ok=false")
	}
	if _, err := st.CreateCase(ctx, stu1, CreateCaseInput{Category: CategoryCyberbullying, Description: "token case"}); err != nil {
		t.Fatal(err)
	}
	_, _, _, cnsCase2, ok := st.CounselorCasesCacheToken(cns.ID)
	if !ok || cnsCase2 <= cnsCase1 {
		t.Fatalf("CounselorCasesCacheToken after CreateCase: %d -> %d ok=%v", cnsCase1, cnsCase2, ok)
	}
	_, stuCase2, ok := st.StudentCasesCacheToken()
	if !ok || stuCase2 <= stuCase1 {
		t.Fatalf("StudentCasesCacheToken after CreateCase: %d -> %d ok=%v", stuCase1, stuCase2, ok)
	}
	_, schCase2, ok := st.SchoolCasesCacheToken()
	if !ok || schCase2 <= schCase1 {
		t.Fatalf("SchoolCasesCacheToken after CreateCase: %d -> %d ok=%v", schCase1, schCase2, ok)
	}
	_, hm2, ok := st.HeatmapCacheToken()
	if !ok || hm2 <= hm1 {
		t.Fatalf("HeatmapCacheToken after CreateCase: %d -> %d ok=%v", hm1, hm2, ok)
	}

	_, mood1, ok := st.MoodSummaryCacheToken()
	if !ok {
		t.Fatal("MoodSummaryCacheToken ok=false")
	}
	_, chk1, ok := st.UserCheckinsCacheToken()
	if !ok {
		t.Fatal("UserCheckinsCacheToken ok=false")
	}
	if _, err := st.CreateMoodCheckin(ctx, stu1, MoodCheckinInput{MoodLevel: 4}); err != nil {
		t.Fatal(err)
	}
	_, mood2, ok := st.MoodSummaryCacheToken()
	if !ok || mood2 <= mood1 {
		t.Fatalf("MoodSummaryCacheToken after checkin: %d -> %d ok=%v", mood1, mood2, ok)
	}
	_, chk2, ok := st.UserCheckinsCacheToken()
	if !ok || chk2 <= chk1 {
		t.Fatalf("UserCheckinsCacheToken after checkin: %d -> %d ok=%v", chk1, chk2, ok)
	}

	_, who1, ok := st.UserWHO5CacheToken()
	if !ok {
		t.Fatal("UserWHO5CacheToken ok=false")
	}
	q := 3
	if _, err := st.CreateWHO5Assessment(ctx, stu1, WHO5Input{Q1: &q, Q2: &q, Q3: &q, Q4: &q, Q5: &q}); err != nil {
		t.Fatal(err)
	}
	_, who2, ok := st.UserWHO5CacheToken()
	if !ok || who2 <= who1 {
		t.Fatalf("UserWHO5CacheToken after assessment: %d -> %d ok=%v", who1, who2, ok)
	}

	_, _, _, fVer1, ok := st.FriendsListCacheToken(stu1.ID)
	if !ok {
		t.Fatal("FriendsListCacheToken ok=false")
	}
	req, err := st.SendFriendRequestWithMeta(ctx, stu1, stu2.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, fVer2, ok := st.FriendsListCacheToken(stu1.ID)
	if !ok || fVer2 <= fVer1 {
		t.Fatalf("FriendsListCacheToken after SendFriendRequest: %d -> %d ok=%v", fVer1, fVer2, ok)
	}
	if _, err := st.AcceptFriendRequestWithMeta(ctx, stu2, req.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	_, _, _, mVer1, ok := st.FriendMessagesCacheToken(req.Entry.FriendshipID)
	if !ok {
		t.Fatal("FriendMessagesCacheToken ok=false")
	}
	if _, err := st.SendFriendMessage(ctx, stu1, req.Entry.FriendshipID, "hello"); err != nil {
		t.Fatal(err)
	}
	_, _, _, mVer2, ok := st.FriendMessagesCacheToken(req.Entry.FriendshipID)
	if !ok || mVer2 <= mVer1 {
		t.Fatalf("FriendMessagesCacheToken after SendFriendMessage: %d -> %d ok=%v", mVer1, mVer2, ok)
	}

	_, schGen1, ok := st.SchoolsCacheToken()
	if !ok {
		t.Fatal("SchoolsCacheToken ok=false")
	}
	_, cnsSch1, cnsAsgn1, ok := st.CounselorSchoolsCacheToken()
	if !ok {
		t.Fatal("CounselorSchoolsCacheToken ok=false")
	}
	sch2, _, err := st.CreateSchool(ctx, "THPT Token 2", SchoolLevelTHPT, 240, 1440, "TOKEN002", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	_, schGen2, ok := st.SchoolsCacheToken()
	if !ok || schGen2 <= schGen1 {
		t.Fatalf("SchoolsCacheToken after CreateSchool: %d -> %d ok=%v", schGen1, schGen2, ok)
	}
	if _, _, err := st.AssignCounselorSchools(ctx, cns.ID, []string{sch2.ID}); err != nil {
		t.Fatal(err)
	}
	_, cnsSch2, cnsAsgn2, ok := st.CounselorSchoolsCacheToken()
	if !ok || cnsSch2 <= cnsSch1 || cnsAsgn2 <= cnsAsgn1 {
		t.Fatalf("CounselorSchoolsCacheToken after school+assign: (%d,%d) -> (%d,%d) ok=%v", cnsSch1, cnsAsgn1, cnsSch2, cnsAsgn2, ok)
	}

	st.localWritingMask.Store(uint32(cacheDomainAll))
	if _, _, _, _, ok := st.CounselorCasesCacheToken(cns.ID); ok {
		t.Fatal("CounselorCasesCacheToken should be false during write")
	}
	if _, _, ok := st.StudentCasesCacheToken(); ok {
		t.Fatal("StudentCasesCacheToken should be false during write")
	}
	if _, _, ok := st.SchoolCasesCacheToken(); ok {
		t.Fatal("SchoolCasesCacheToken should be false during write")
	}
	if _, _, ok := st.HeatmapCacheToken(); ok {
		t.Fatal("HeatmapCacheToken should be false during write")
	}
	if _, _, ok := st.MoodSummaryCacheToken(); ok {
		t.Fatal("MoodSummaryCacheToken should be false during write")
	}
	if _, _, _, _, ok := st.FriendsListCacheToken(stu1.ID); ok {
		t.Fatal("FriendsListCacheToken should be false during write")
	}
	if _, _, _, _, ok := st.FriendMessagesCacheToken(req.Entry.FriendshipID); ok {
		t.Fatal("FriendMessagesCacheToken should be false during write")
	}
	if _, _, ok := st.SchoolsCacheToken(); ok {
		t.Fatal("SchoolsCacheToken should be false during write")
	}
	if _, _, _, ok := st.CounselorSchoolsCacheToken(); ok {
		t.Fatal("CounselorSchoolsCacheToken should be false during write")
	}
	if _, _, ok := st.UserCheckinsCacheToken(); ok {
		t.Fatal("UserCheckinsCacheToken should be false during write")
	}
	if _, _, ok := st.UserWHO5CacheToken(); ok {
		t.Fatal("UserWHO5CacheToken should be false during write")
	}
	st.localWritingMask.Store(0)

	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		_ = st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			if _, err := st.stmts.insertMoodCheckin.ExecContext(ctx, "chk_panic", stu1.ID, sch.ID, 5, "", "", FormatTime(time.Now().UTC())); err != nil {
				return err
			}
			panic("writeConn panic sentinel")
		})
	}()
	if recovered == nil {
		t.Fatal("expected panic from withWriteConn")
	}
	if st.localWriteInFlight.Load() || st.localWritingMask.Load() != 0 {
		t.Fatal("write state not cleaned after panic in withWriteConn")
	}
	var panicRows int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM mood_checkins WHERE id = 'chk_panic'`).Scan(&panicRows); err != nil {
		t.Fatal(err)
	}
	if panicRows != 0 {
		t.Fatalf("rolled-back panic row persisted: count=%d", panicRows)
	}
	if _, err := st.CreateMoodCheckin(ctx, stu1, MoodCheckinInput{MoodLevel: 5}); err != nil {
		t.Fatalf("subsequent write after panic failed: %v", err)
	}
}

func TestNoOpWriteDoesNotSwallowExternalCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	storeA, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storeA.Close() })

	storeB, err := NewForCLI(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storeB.Close() })

	_, inv, err := storeA.CreateSchool(ctx, "THPT NoOp", SchoolLevelTHPT, 240, 1440, "NOOP001", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu1, tok1, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "noop_stu1",
		Password:   "secret123",
		Name:       "NoOp 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu2, _, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "noop_stu2",
		Password:   "secret123",
		Name:       "NoOp 2",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu3, tok3, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "noop_stu3",
		Password:   "secret123",
		Name:       "NoOp 3",
	})
	if err != nil {
		t.Fatal(err)
	}

	req, err := storeA.SendFriendRequestWithMeta(ctx, stu1, stu2.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AcceptFriendRequestWithMeta(ctx, stu2, req.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	msg, err := storeA.SendFriendMessage(ctx, stu1, req.Entry.FriendshipID, "hi")
	if err != nil {
		t.Fatal(err)
	}

	preHdr, preInode, preValid, preTorn, preMapped, prevStamp, hasPrev := storeA.capturePreWriteSHM()
	if storeA.tryCommitSHMStamp(preHdr, preInode, preValid, preTorn, preMapped, prevStamp, hasPrev) {
		t.Fatal("tryCommitSHMStamp accepted unchanged SHM change counter")
	}

	if _, err := storeA.AuthenticateToken(ctx, tok1); err != nil {
		t.Fatalf("warm AuthenticateToken(tok1) error = %v", err)
	}
	extBefore := storeA.externalGen.Load()
	if _, err := storeB.SetUserDisabled(ctx, stu1.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := storeA.Logout(ctx, "unknown-session-token"); err != nil {
		t.Fatalf("no-op Logout error = %v", err)
	}
	if got := storeA.externalGen.Load(); got <= extBefore {
		t.Fatalf("no-op Logout did not bump externalGen after external commit: %d -> %d", extBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateToken(tok1) after external disable + no-op Logout = %v, want ErrInvalidCredentials", err)
	}

	if _, err := storeA.SetUserDisabled(ctx, stu1.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok3); err != nil {
		t.Fatalf("warm AuthenticateToken(tok3) error = %v", err)
	}
	extBefore = storeA.externalGen.Load()
	if _, err := storeB.SetUserDisabled(ctx, stu3.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := storeA.ToggleFriendMessageReaction(ctx, stu1, req.Entry.FriendshipID, msg.ID, ""); err != nil {
		t.Fatalf("no-op ToggleFriendMessageReaction error = %v", err)
	}
	if got := storeA.externalGen.Load(); got <= extBefore {
		t.Fatalf("no-op ToggleFriendMessageReaction did not bump externalGen after external commit: %d -> %d", extBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok3); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateToken(tok3) after external disable + no-op reaction = %v, want ErrInvalidCredentials", err)
	}

	if _, err := storeA.SetUserDisabled(ctx, stu3.ID, false); err != nil {
		t.Fatal(err)
	}
	_, tok4, err := storeA.Login(ctx, "noop_stu3", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok4); err != nil {
		t.Fatalf("warm AuthenticateToken(tok4) error = %v", err)
	}
	extBefore = storeA.externalGen.Load()
	if _, err := storeB.SetUserDisabled(ctx, stu3.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := storeA.WithWriteTx(ctx, func(_ *sql.Tx) error { return nil }); err != nil {
		t.Fatalf("0-page WithWriteTx error = %v", err)
	}
	if got := storeA.externalGen.Load(); got <= extBefore {
		t.Fatalf("0-page WithWriteTx did not bump externalGen after external commit: %d -> %d", extBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok4); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateToken(tok4) after external disable + 0-page WithWriteTx = %v, want ErrInvalidCredentials", err)
	}
}

func TestAdminListsAndStaffCaseDetailCacheInvalidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	globalAdmin, err := st.CreateStaffUser(ctx, "adm_global", "Global Admin", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}

	sch1, inv1, err := st.CreateSchool(ctx, "THPT Cache 1", SchoolLevelTHPT, 240, 1440, "CACHEINV1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	sch2, _, err := st.CreateSchool(ctx, "THPT Cache 2", SchoolLevelTHPT, 240, 1440, "CACHEINV2", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	scopedAdmin, err := st.CreateStaffUser(ctx, "adm_sch1", "Scoped Admin", "secret123", RoleAdmin, sch1.ID)
	if err != nil {
		t.Fatal(err)
	}

	invites1, err := st.ListSchoolInviteCodesView(ctx, globalAdmin, sch1.ID)
	if err != nil || len(invites1) != 1 || invites1[0].UsedCount != 0 {
		t.Fatalf("initial invites = %+v, err=%v", invites1, err)
	}

	_, authGenBefore := st.AuthCacheGen()
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv1.Code,
		Username:   "cache_stu1",
		Password:   "secret123",
		Name:       "Cache Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, authGenAfter := st.AuthCacheGen()
	if authGenAfter != authGenBefore {
		t.Fatalf("RegisterStudent bumped authGen unexpectedly: %d -> %d", authGenBefore, authGenAfter)
	}

	invitesAfterReg, err := st.ListSchoolInviteCodesView(ctx, globalAdmin, sch1.ID)
	if err != nil || len(invitesAfterReg) != 1 || invitesAfterReg[0].UsedCount != 1 {
		t.Fatalf("invites after RegisterStudent = %+v, err=%v", invitesAfterReg, err)
	}

	if _, err := st.CreateManagedInviteCode(ctx, globalAdmin, sch1.ID, CreateInviteCodeInput{
		Code:        "CACHEINV1B",
		MaxUses:     5,
		ExpiresDays: 7,
	}); err != nil {
		t.Fatal(err)
	}
	invitesAfterCreate, err := st.ListSchoolInviteCodesView(ctx, globalAdmin, sch1.ID)
	if err != nil || len(invitesAfterCreate) != 2 {
		t.Fatalf("invites after CreateManagedInviteCode = %+v, err=%v", invitesAfterCreate, err)
	}

	createdCounselor, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username:  "cns_cache",
		Name:      "Counselor Cache",
		Password:  "secret123",
		Role:      RoleCounselor,
		SchoolIDs: []string{sch1.ID, sch2.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	createdStaff, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "staff_cache",
		Name:     "Staff Cache",
		Password: "secret123",
		Role:     RoleSchoolStaff,
		SchoolID: sch1.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	globalUsers, err := st.ListManagedUsersFilteredView(ctx, globalAdmin, sch1.ID, RoleCounselor)
	if err != nil || len(globalUsers) != 1 || len(globalUsers[0].SchoolIDs) != 2 {
		t.Fatalf("global admin users = %+v, err=%v", globalUsers, err)
	}
	scopedUsers, err := st.ListManagedUsersFilteredView(ctx, scopedAdmin, sch1.ID, RoleCounselor)
	if err != nil || len(scopedUsers) != 1 || len(scopedUsers[0].SchoolIDs) != 1 || scopedUsers[0].SchoolIDs[0] != sch1.ID {
		t.Fatalf("scoped admin users = %+v, err=%v", scopedUsers, err)
	}

	if _, err := st.SetManagedUserStatus(ctx, globalAdmin, createdCounselor.ID, UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	usersAfterDisable, err := st.ListManagedUsersFilteredView(ctx, globalAdmin, sch1.ID, RoleCounselor)
	if err != nil || len(usersAfterDisable) != 1 || usersAfterDisable[0].Status != UserStatusDisabled {
		t.Fatalf("users after disable = %+v, err=%v", usersAfterDisable, err)
	}
	if _, err := st.SetManagedUserStatus(ctx, globalAdmin, createdCounselor.ID, UserStatusActive); err != nil {
		t.Fatal(err)
	}

	cnsUser := User{ID: createdCounselor.ID, Username: createdCounselor.Username, Role: RoleCounselor}
	staffUser := User{ID: createdStaff.ID, Username: createdStaff.Username, Role: RoleSchoolStaff, SchoolID: sch1.ID}
	createdCase, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryPhysicalAssault,
		Description: "Need support",
	})
	if err != nil {
		t.Fatal(err)
	}

	detail1, err := st.GetCounselorCaseDetail(ctx, cnsUser, createdCase.ID)
	if err != nil || len(detail1.Messages) != 0 {
		t.Fatalf("initial GetCounselorCaseDetail = %+v, err=%v", detail1, err)
	}
	detail2, err := st.GetCounselorCaseDetailView(ctx, cnsUser, createdCase.ID)
	if err != nil || detail2.Case.ID != createdCase.ID {
		t.Fatalf("warm GetCounselorCaseDetailView = %+v, err=%v", detail2, err)
	}

	if _, _, err := st.AddCaseMessage(ctx, stu, createdCase.ID, "update msg"); err != nil {
		t.Fatal(err)
	}
	detailAfterMsg, err := st.GetCounselorCaseDetailView(ctx, cnsUser, createdCase.ID)
	if err != nil || len(detailAfterMsg.Messages) != 1 {
		t.Fatalf("GetCounselorCaseDetailView after message = %+v, err=%v", detailAfterMsg, err)
	}

	escalatedTrue := true
	if _, err := st.UpdateCounselorCase(ctx, cnsUser, createdCase.ID, CounselorCasePatch{
		EscalatedToSchool: &escalatedTrue,
	}); err != nil {
		t.Fatal(err)
	}
	schoolDetail, err := st.GetSchoolEscalatedCaseDetailView(ctx, staffUser, createdCase.ID)
	if err != nil || !schoolDetail.Case.EscalatedToSchool || len(schoolDetail.Messages) != 1 {
		t.Fatalf("GetSchoolEscalatedCaseDetailView = %+v, err=%v", schoolDetail, err)
	}

	if _, err := st.SetManagedCounselorSchools(ctx, globalAdmin, createdCounselor.ID, []string{sch2.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetCounselorCaseDetailView(ctx, cnsUser, createdCase.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("GetCounselorCaseDetailView after unassign = %v, want ErrForbidden", err)
	}
}

func TestLegacyImportAnonCodeCollisionReallocatesAndScrubsBackup(t *testing.T) {
	t.Parallel()
	passHash, err := bcrypt.GenerateFromPassword([]byte("legacyPass123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	legacyPayload := map[string]any{
		"users": map[string]map[string]any{
			"usr_dup_1": {
				"id":        "usr_dup_1",
				"username":  "dup_one",
				"name":      "User One",
				"token":     "secret-token-one",
				"pass_hash": string(passHash),
				"role":      "student",
				"anon_code": "KB-DUP12345",
			},
			"usr_dup_2": {
				"id":        "usr_dup_2",
				"username":  "dup_two",
				"name":      "User Two",
				"token":     "secret-token-two",
				"pass_hash": string(passHash),
				"role":      "student",
				"anon_code": "KB-DUP12345",
			},
		},
	}
	rawBytes, err := json.Marshal(legacyPayload)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "state.json")
	if err := os.WriteFile(legacyPath, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	user1, err := st.AuthenticateToken(ctx, "secret-token-one")
	if err != nil {
		t.Fatalf("user1 AuthenticateToken failed: %v", err)
	}
	user2, err := st.AuthenticateToken(ctx, "secret-token-two")
	if err != nil {
		t.Fatalf("user2 AuthenticateToken failed (silently dropped on anon_code collision): %v", err)
	}
	if user1.AnonCode == "" || user2.AnonCode == "" || user1.AnonCode == user2.AnonCode {
		t.Fatalf("expected distinct allocated anon_codes, got user1=%q user2=%q", user1.AnonCode, user2.AnonCode)
	}
	if user1.FriendCode == "" || user2.FriendCode == "" || user1.FriendCode == user2.FriendCode {
		t.Fatalf("expected distinct friend_codes, got user1=%q user2=%q", user1.FriendCode, user2.FriendCode)
	}

	bakPath := legacyPath + ".bak"
	bakInfo, err := os.Stat(bakPath)
	if err != nil {
		t.Fatalf("expected scrubbed backup %s: %v", bakPath, err)
	}
	if bakInfo.Mode().Perm() != 0o600 {
		t.Fatalf("state.json.bak mode = %o, want 600", bakInfo.Mode().Perm())
	}
	bakBytes, err := os.ReadFile(bakPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(bakBytes, []byte("secret-token-one")) || bytes.Contains(bakBytes, []byte("secret-token-two")) || bytes.Contains(bakBytes, passHash) {
		t.Fatalf("state.json.bak leaked secret credentials: %s", bakBytes)
	}
}

func TestCaseByIDCacheLockSymmetryAndPushDomainInFlight(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var wg sync.WaitGroup
	for worker := range 8 {
		workerID := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			for step := range 100 {
				caseID := fmt.Sprintf("case_%d_%d", workerID, step%16)
				extGen := uint64(1 + step/50)
				item := Case{ID: caseID}
				st.readCache.putCaseByID(caseID, extGen, 1, uint64(step), 1, item, nil)
				st.readCache.setCaseByIDDirect(caseID, extGen, 1, uint64(step+1), 1, item)
				if step%3 == 0 {
					st.readCache.deleteCaseByID(caseID)
				}
			}
		}()
	}
	wg.Wait()
	for idx := range st.readCache.caseByIDShards {
		shard := &st.readCache.caseByIDShards[idx]
		shard.mu.RLock()
		totalBytes := shard.totalBytes
		entryCount := len(shard.entries)
		shard.mu.RUnlock()
		if totalBytes < 0 || totalBytes > maxCaseByIDBytesPerShard {
			t.Fatalf("caseByIDShards[%d] totalBytes = %d, want [0, %d]", idx, totalBytes, maxCaseByIDBytesPerShard)
		}
		if entryCount > maxCaseByIDPerShard {
			t.Fatalf("caseByIDShards[%d] entryCount = %d, exceeds %d", idx, entryCount, maxCaseByIDPerShard)
		}
	}

	ctx := context.Background()
	if st.HasAnyWebPushSubscriptions(ctx) {
		t.Fatal("expected HasAnyWebPushSubscriptions=false initially")
	}
	st.localWritingMask.Store(uint32(cacheDomainPush))
	defer st.localWritingMask.Store(0)
	if !st.HasAnyWebPushSubscriptions(ctx) {
		t.Fatal("expected HasAnyWebPushSubscriptions=true while cacheDomainPush write is in flight")
	}
	if !st.HasWebPushSubscriptionForUser(ctx, "usr_push_check") {
		t.Fatal("expected HasWebPushSubscriptionForUser=true while cacheDomainPush write is in flight")
	}
}

func TestAuthenticateTokenDigestCachedWithExpiry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT AuthExpiry", SchoolLevelTHPT, 240, 1440, "AEXP01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "authexp_stu",
		Password:   "secret123",
		Name:       "Auth Expiry Student",
	})
	if err != nil {
		t.Fatal(err)
	}

	loggedUser, token, err := st.Login(ctx, "authexp_stu", "secret123")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if loggedUser.ID != student.ID {
		t.Fatalf("Login user ID = %q, want %q", loggedUser.ID, student.ID)
	}
	digest := sha256.Sum256([]byte(token))

	cachedUser, cachedExpiry, ok := st.AuthenticateTokenDigestCachedWithExpiry(digest)
	if !ok {
		t.Fatal("expected Login to warm auth cache for AuthenticateTokenDigestCachedWithExpiry")
	}
	if cachedUser.ID != student.ID {
		t.Fatalf("cached user ID = %q, want %q", cachedUser.ID, student.ID)
	}
	nowNano := time.Now().UTC().UnixNano()
	if cachedExpiry <= nowNano || cachedExpiry > nowNano+int64(sessionTTL+time.Minute) {
		t.Fatalf("cached expiry = %d, out of expected range around now+%v", cachedExpiry, sessionTTL)
	}

	if _, _, ok := st.AuthenticateTokenDigestCachedWithExpiry(sha256.Sum256([]byte("unknown-token"))); ok {
		t.Fatal("expected miss for unknown digest")
	}

	if err := st.Logout(ctx, token); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, _, ok := st.AuthenticateTokenDigestCachedWithExpiry(digest); ok {
		t.Fatal("expected miss after Logout revocation")
	}
}

func TestTimeFloorsClearedAfterWithWriteTxAndWebPushUpsertPrune(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, inv, err := st.CreateSchool(ctx, "THPT FloorPush", SchoolLevelTHPT, 240, 1440, "FLR001", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, activeToken, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "floor_stu",
		Password:   "secret123",
		Name:       "Floor Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	pruneStudent, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "prune_push_stu",
		Password:   "secret123",
		Name:       "Prune Push",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: 4}); err != nil {
		t.Fatal(err)
	}
	if st.timeFloors[floorKindMood].len() == 0 {
		t.Fatal("expected floorKindMood populated after CreateMoodCheckin")
	}

	futureCreatedAt := FormatTime(time.Now().UTC().Add(10 * time.Second))
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
			 VALUES ('chk_future_tx', ?, ?, 3, '', '', ?)`,
			student.ID,
			school.ID,
			futureCreatedAt,
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	if got := st.timeFloors[floorKindMood].len(); got != 0 {
		t.Fatalf("expected floorKindMood cleared after WithWriteTx, len = %d", got)
	}
	nextCheckin, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: 5})
	if err != nil {
		t.Fatal(err)
	}
	if nextCheckin.Checkin.CreatedAt <= futureCreatedAt {
		t.Fatalf("CreateMoodCheckin CreatedAt=%q <= future WithWriteTx CreatedAt=%q", nextCheckin.Checkin.CreatedAt, futureCreatedAt)
	}

	firstSub, err := st.UpsertWebPushSubscription(ctx, student.ID, "https://push.example/ep-0", "p256-v1", "auth-v1", "ua-v1")
	if err != nil {
		t.Fatal(err)
	}
	updatedSub, err := st.UpsertWebPushSubscription(ctx, student.ID, "https://push.example/ep-0", "p256-v2", "auth-v2", "ua-v2")
	if err != nil {
		t.Fatal(err)
	}
	if updatedSub.ID != firstSub.ID || updatedSub.CreatedAt != firstSub.CreatedAt {
		t.Fatalf("conflict upsert changed immutable fields: first=%+v updated=%+v", firstSub, updatedSub)
	}
	if updatedSub.P256DH != "p256-v2" || updatedSub.Auth != "auth-v2" || updatedSub.UserAgent != "ua-v2" {
		t.Fatalf("conflict upsert RETURNING missing updated fields: %+v", updatedSub)
	}
	for idx := 1; idx < MaxWebPushSubscriptionsPerUser+2; idx++ {
		endpoint := fmt.Sprintf("https://push.example/ep-%d", idx)
		if _, err := st.UpsertWebPushSubscription(ctx, student.ID, endpoint, "p256", "auth", "ua"); err != nil {
			t.Fatalf("upsert endpoint %d: %v", idx, err)
		}
	}
	var cappedCount int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`, student.ID).Scan(&cappedCount); err != nil {
		t.Fatal(err)
	}
	if cappedCount != MaxWebPushSubscriptionsPerUser {
		t.Fatalf("web_push_subscriptions count after overflow = %d, want %d", cappedCount, MaxWebPushSubscriptionsPerUser)
	}
	if !st.HasWebPushSubscriptionForUser(ctx, student.ID) {
		t.Fatal("expected HasWebPushSubscriptionForUser=true after capped upserts")
	}

	now := time.Now().UTC()
	expiredOldHash := HashToken("prune-expired-old")
	expiredRecentHash := HashToken("prune-expired-recent")
	revokedOldHash := HashToken("prune-revoked-old")
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at) VALUES
			 (?, ?, ?, NULL, ?),
			 (?, ?, ?, NULL, ?),
			 (?, ?, ?, NULL, ?)`,
			expiredOldHash, pruneStudent.ID, FormatTime(now.Add(time.Hour)), FormatTime(now.Add(-48*time.Hour)),
			expiredRecentHash, pruneStudent.ID, FormatTime(now.Add(time.Hour)), FormatTime(now.Add(-2*time.Hour)),
			revokedOldHash, pruneStudent.ID, FormatTime(now.Add(24*time.Hour)), FormatTime(now.Add(-48*time.Hour)),
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, pruneStudent.ID, "https://push.example/exp-old", "p", "a", "ua", expiredOldHash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, pruneStudent.ID, "https://push.example/exp-recent", "p", "a", "ua", expiredRecentHash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, pruneStudent.ID, "https://push.example/rev-old", "p", "a", "ua", revokedOldHash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(ctx, pruneStudent.ID, "https://push.example/legacy-keep", "p", "a", "ua"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, student.ID, "https://push.example/active-keep", "p", "a", "ua", HashToken(activeToken)); err != nil {
		t.Fatal(err)
	}

	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, execErr := tx.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE token_hash = ?`, FormatTime(now.Add(-2*time.Hour)), expiredOldHash); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE token_hash = ?`, FormatTime(now.Add(-5*time.Minute)), expiredRecentHash); execErr != nil {
			return execErr
		}
		_, execErr := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE token_hash = ?`, FormatTime(now.Add(-2*time.Hour)), revokedOldHash)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	st.lastSessionPrune.Store(0)
	if _, _, err := st.Login(ctx, "prune_push_stu", "secret123"); err != nil {
		t.Fatal(err)
	}

	var deletedSessionRows int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE token_hash IN (?, ?)`, expiredOldHash, revokedOldHash).Scan(&deletedSessionRows); err != nil {
		t.Fatal(err)
	}
	if deletedSessionRows != 0 {
		t.Fatalf("expected old expired/revoked sessions pruned, remaining = %d", deletedSessionRows)
	}
	var graceSessionRows int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, expiredRecentHash).Scan(&graceSessionRows); err != nil {
		t.Fatal(err)
	}
	if graceSessionRows != 1 {
		t.Fatalf("expected recently expired session preserved by 1h grace window, count = %d", graceSessionRows)
	}
	var pruneStudentPushCount int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`, pruneStudent.ID).Scan(&pruneStudentPushCount); err != nil {
		t.Fatal(err)
	}
	if pruneStudentPushCount != 1 {
		t.Fatalf("expected only legacy web_push_subscription preserved for pruneStudent, count = %d", pruneStudentPushCount)
	}
	var legacyKept int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE endpoint = 'https://push.example/legacy-keep'`).Scan(&legacyKept); err != nil {
		t.Fatal(err)
	}
	if legacyKept != 1 {
		t.Fatalf("expected legacy unbound push subscription preserved, count = %d", legacyKept)
	}
	var activeKept int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE endpoint = 'https://push.example/active-keep'`).Scan(&activeKept); err != nil {
		t.Fatal(err)
	}
	if activeKept != 1 {
		t.Fatalf("expected active-session push subscription preserved, count = %d", activeKept)
	}
}

func TestStoreConnectionPoolAndSHMInodeInvalidation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	storeA, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storeA.Close() })

	if got := storeA.db.Stats().OpenConnections; got != 1 {
		t.Fatalf("initial writeDB OpenConnections = %d, want 1", got)
	}
	var probe int
	if err := storeA.DB().QueryRowContext(ctx, `SELECT 1`).Scan(&probe); err != nil || probe != 1 {
		t.Fatalf("st.DB() query failed or deadlocked: probe=%d err=%v", probe, err)
	}

	sch, inv, err := storeA.CreateSchool(ctx, "THPT SHM", SchoolLevelTHPT, 240, 1440, "SHMT01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "shm_stu",
		Password:   "secret123",
		Name:       "SHM Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	cns, err := storeA.CreateStaffUser(ctx, "shm_cns", "SHM Counselor", "secret123", RoleCounselor, sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	createdCase, err := storeA.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryOther,
		Description: "SHM view case audit test",
	})
	if err != nil {
		t.Fatal(err)
	}

	storeB, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storeB.Close() })

	if _, err := storeA.GetCounselorCaseDetailView(ctx, cns, createdCase.ID); err != nil {
		t.Fatalf("warm GetCounselorCaseDetailView: %v", err)
	}
	extBeforeView := storeA.externalGen.Load()
	if _, err := storeA.GetCounselorCaseDetailView(ctx, cns, createdCase.ID); err != nil {
		t.Fatalf("GetCounselorCaseDetailView: %v", err)
	}
	if got := storeA.externalGen.Load(); got != extBeforeView {
		t.Fatalf("bumpMask==0 audit write bumped externalGen: %d -> %d", extBeforeView, got)
	}
	if err := storeA.withWriteTxDomains(ctx, 0, 0, func(tx *sql.Tx) error {
		return InsertAuditLogTx(ctx, tx, cns.ID, RoleCounselor, "view_case", "case", createdCase.ID, map[string]any{"probe": true})
	}, nil); err != nil {
		t.Fatalf("withWriteTxDomains(bumpMask=0): %v", err)
	}
	if got := storeA.externalGen.Load(); got != extBeforeView {
		t.Fatalf("withWriteTxDomains(bumpMask=0) bumped externalGen: %d -> %d", extBeforeView, got)
	}

	extBeforeExternal := storeA.externalGen.Load()
	if _, err := storeB.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.ListMoodCheckins(ctx, stu.ID, 10); err != nil {
		t.Fatal(err)
	}
	extAfterRead := storeA.externalGen.Load()
	if extAfterRead != extBeforeExternal+1 {
		t.Fatalf("externalGen after read sync = %d, want %d", extAfterRead, extBeforeExternal+1)
	}

	if err := storeA.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `UPDATE schools SET name = name WHERE id = ?`, sch.ID)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	if got := storeA.externalGen.Load(); got != extAfterRead {
		t.Fatalf("slow-path WithWriteTx double-bumped externalGen after read sync: %d -> %d", extAfterRead, got)
	}

	if platformSupportsSHMMmap {
		curMap := storeA.shmMapping.Load()
		if curMap == nil {
			t.Fatal("expected active SHM mapping on Unix store")
		}
		staleInode := curMap.inode + 1
		storeA.shmMapping.Store(&shmMapping{
			data:  curMap.data,
			inode: staleInode,
		})
		if prev := storeA.knownStamp.Load(); prev != nil {
			clone := *prev
			clone.shmInode = staleInode
			storeA.knownStamp.Store(&clone)
		}
		storeA.lastSHMInodeTick.Store(0)

		extBeforeInode := storeA.externalGen.Load()
		gotExt, ok := storeA.syncExternalStamp(cacheDomainCase)
		if !ok {
			t.Fatal("syncExternalStamp returned ok=false after SHM inode replacement")
		}
		if gotExt <= extBeforeInode {
			t.Fatalf("expected SHM inode mismatch to bump externalGen: %d -> %d", extBeforeInode, gotExt)
		}
		remapped := storeA.shmMapping.Load()
		if remapped == nil || remapped.inode != curMap.inode {
			t.Fatalf("expected SHM mapping refreshed to live inode %d, got %+v", curMap.inode, remapped)
		}
		runtime.KeepAlive(curMap)
	}
}

func TestUniqueInviteCodesCaseInsensitiveConstraint(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT InviteUniq", SchoolLevelTHPT, 240, 1440, "INVU01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	dupErr := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO school_invite_codes (code, school_id, max_uses, used_count, expires_at, created_at)
			 VALUES (?, ?, 10, 0, ?, ?)`,
			strings.ToLower(inv.Code),
			sch.ID,
			FormatTime(time.Now().UTC().Add(24*time.Hour)),
			FormatTime(time.Now().UTC()),
		)
		return execErr
	})
	if dupErr == nil {
		t.Fatal("expected UNIQUE index idx_school_invite_codes_upper_code to reject case-colliding invite code")
	}

	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: strings.ToLower(inv.Code),
		Username:   "inv_case_stu",
		Password:   "secret123",
		Name:       "Invite Case",
	}); err != nil {
		t.Fatalf("RegisterStudent with lowercase invite code failed: %v", err)
	}
}

func TestSessionPruningCleansOrphanedPushSubsPastBatchLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT PushOrphan", SchoolLevelTHPT, 240, 1440, "PUSH01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, activeTok, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_orphan_stu",
		Password:   "secret123",
		Name:       "Push Orphan",
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	var tailSessionHash string
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := range 505 {
			h := HashToken(fmt.Sprintf("expired-sess-%04d", i))
			if i == 504 {
				tailSessionHash = h
			}
			exp := FormatTime(now.Add(-time.Duration(1000-i) * time.Minute))
			created := FormatTime(now.Add(-48 * time.Hour))
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at) VALUES (?, ?, ?, NULL, ?)`,
				h, stu.ID, exp, created,
			); execErr != nil {
				return execErr
			}
		}
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO web_push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, session_token_hash, created_at, updated_at)
			 VALUES (?, ?, ?, 'p', 'a', 'ua', ?, ?, ?),
			        (?, ?, ?, 'p', 'a', 'ua', ?, ?, ?)`,
			"wps_tail", stu.ID, "https://push.example/tail", tailSessionHash, FormatTime(now), FormatTime(now),
			"wps_missing_sess", stu.ID, "https://push.example/missing", HashToken("deleted-session"), FormatTime(now), FormatTime(now),
		); execErr != nil {
			return execErr
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st.totalPushSubs.Store(2)

	var prunedCount int64
	if err := st.withWriteConn(ctx, cacheDomainPush, func(writeCtx context.Context, _ *sql.Conn) error {
		st.lastSessionPrune.Store(0)
		_, deletedByUser, pruneErr := st.pruneExpiredSessionsAndPushConn(writeCtx, now)
		if pruneErr != nil {
			return pruneErr
		}
		prunedCount = deletedByUser[stu.ID]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if prunedCount != 2 {
		t.Fatalf("pruned orphaned push subs = %d, want 2", prunedCount)
	}

	var remaining int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`, stu.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("remaining orphaned push subs = %d, want 0", remaining)
	}

	expiredQuotaHash := HashToken("expired-quota-sess")
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at) VALUES (?, ?, ?, NULL, ?)`,
			expiredQuotaHash, stu.ID, FormatTime(now.Add(-2*time.Hour)), FormatTime(now.Add(-24*time.Hour)),
		); execErr != nil {
			return execErr
		}
		for i := range MaxWebPushSubscriptionsPerUser {
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO web_push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, session_token_hash, created_at, updated_at)
				 VALUES (?, ?, ?, 'p', 'a', 'ua', ?, ?, ?)`,
				fmt.Sprintf("wps_q_%d", i), stu.ID, fmt.Sprintf("https://push.example/q/%d", i), expiredQuotaHash, FormatTime(now), FormatTime(now),
			); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, stu.ID, "https://push.example/fresh-active", "p", "a", "ua", HashToken(activeTok)); err != nil {
		t.Fatalf("UpsertWebPushSubscriptionWithSession failed to reclaim expired quota: %v", err)
	}
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`, stu.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("push subs after reclaiming expired quota = %d, want 1", remaining)
	}
}

func TestPruneViewCaseAuditLogsBefore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Now().UTC()
	oldTime := FormatTime(now.Add(-48 * time.Hour))
	newTime := FormatTime(now.Add(-1 * time.Hour))
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at) VALUES
			 (NULL, 'counselor', 'view_case', 'case', 'cas_1', '{}', ?),
			 (NULL, 'counselor', 'view_case', 'case', 'cas_2', '{}', ?),
			 (NULL, 'counselor', 'case_updated', 'case', 'cas_1', '{}', ?)`,
			oldTime, newTime, oldTime,
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	deleted, err := st.PruneViewCaseAuditLogsBefore(ctx, now.Add(-24*time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("PruneViewCaseAuditLogsBefore deleted = %d, want 1", deleted)
	}
	logs, err := st.ListAuditLogs(ctx, "case", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("remaining case audit logs = %d, want 2", len(logs))
	}
}
