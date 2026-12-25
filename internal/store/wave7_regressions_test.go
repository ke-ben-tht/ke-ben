package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSEC02ZeroDiskOnConcurrentSensitiveTOCTOUAndFileName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_sec02", "THPT Sec02", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_sec02", "stusec02", RoleStudent, "sch_sec02", "KB-SEC0201")
	toctouCase, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryOther,
		Description: "em can tu van them",
	})
	if err != nil {
		t.Fatal(err)
	}
	stalePreflight, err := st.PreflightStudentCaseAttachment(ctx, stu, toctouCase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stalePreflight.HasSensitiveMedia {
		t.Fatal("expected initial preflight HasSensitiveMedia=false")
	}

	pngBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 128*1024)...)
	sum := sha256.Sum256(pngBytes)
	pngHash := hex.EncodeToString(sum[:])

	leaderEntered := make(chan struct{})
	releaseLeader := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainCase, func(writeCtx context.Context, _ *sql.Conn) error {
			close(leaderEntered)
			<-releaseLeader
			nowStr := FormatTime(time.Now().UTC())
			_, execErr := st.stmts.touchCaseSensitiveMediaTx.ExecContext(writeCtx, nowStr, toctouCase.ID)
			return execErr
		})
	}()
	<-leaderEntered

	type attResult struct {
		att       CaseAttachment
		upd       Case
		escalated bool
		err       error
	}
	attDone := make(chan attResult, 1)
	go func() {
		att, upd, esc, addErr := st.AddCaseAttachmentWithPreflight(ctx, stu, toctouCase.ID, AddAttachmentInput{
			MIMEType: "image/png",
			Streamed: &StreamedAttachmentContent{
				Size:       int64(len(pngBytes)),
				SHA256Hash: pngHash,
				SniffHead:  pngBytes[:512],
				Inline:     pngBytes,
			},
		}, &stalePreflight)
		attDone <- attResult{att: att, upd: upd, escalated: esc, err: addErr}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		st.writeBatchMu.Lock()
		queued := len(st.writeBatchQueue)
		st.writeBatchMu.Unlock()
		if queued >= 1 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseLeader)
			t.Fatal("timed out waiting for AddCaseAttachmentWithPreflight to queue on writeBatchQueue")
		}
		time.Sleep(time.Millisecond)
	}

	evidenceDir := filepath.Join(dir, "evidence")
	if _, statErr := os.Stat(evidenceDir); !os.IsNotExist(statErr) {
		close(releaseLeader)
		t.Fatalf("SEC-02 violation: evidence directory created before write lock: %v", statErr)
	}

	close(releaseLeader)
	if lErr := <-leaderDone; lErr != nil {
		t.Fatalf("leader write err = %v", lErr)
	}
	res := <-attDone
	if res.err != nil {
		t.Fatalf("AddCaseAttachmentWithPreflight err = %v", res.err)
	}
	if !res.att.SensitiveUnder18 || res.att.FilePath != "" || !res.escalated || res.upd.Lane != LaneRed {
		t.Fatalf("expected sensitive block and red escalation, got att=%+v case=%+v esc=%v", res.att, res.upd, res.escalated)
	}
	if _, statErr := os.Stat(evidenceDir); !os.IsNotExist(statErr) {
		t.Fatalf("SEC-02 violation: evidence directory exists after sensitive TOCTOU block: %v", statErr)
	}

	for idx, fileName := range []string{"anh_nong_cua_em.jpg", "anhNongCuaEm.png"} {
		fnCase, createErr := st.CreateCase(ctx, stu, CreateCaseInput{
			Category:    CategoryOther,
			Description: fmt.Sprintf("em gui bang chung %d", idx),
		})
		if createErr != nil {
			t.Fatal(createErr)
		}
		att, upd, esc, addErr := st.AddCaseAttachmentWithEscalation(ctx, stu, fnCase.ID, AddAttachmentInput{
			MIMEType: "image/png",
			FileName: fileName,
			Content:  pngBytes,
		})
		if addErr != nil {
			t.Fatalf("AddCaseAttachment filename=%q err=%v", fileName, addErr)
		}
		if !att.SensitiveUnder18 || att.FilePath != "" || !esc || upd.Lane != LaneRed {
			t.Fatalf("filename=%q bypassed sensitive-media guard: att=%+v case=%+v esc=%v", fileName, att, upd, esc)
		}
		if _, statErr := os.Stat(evidenceDir); !os.IsNotExist(statErr) {
			t.Fatalf("SEC-02 violation: filename=%q touched evidence dir on disk: %v", fileName, statErr)
		}
	}
}

func TestSTW601WriteBatchPreservesDynamicallyORedAuditMask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_w7mask", "THPT W7Mask", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_w7mask", "stuw7mask", RoleStudent, "sch_w7mask", "KB-W7MSK1")

	if _, err := st.ListAuditLogs(ctx, "case", "cas_w7_mask_target", 20); err != nil {
		t.Fatal(err)
	}

	leaderReady := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainCase, func(writeCtx context.Context, _ *sql.Conn) error {
			if err := st.insertAuditLogConnValuesAt(
				writeCtx,
				stu.ID,
				dvRoleStudent,
				dvActionCaseCreated,
				dvTargetCase,
				"cas_w7_mask_target",
				dvEmptyJSON,
				FormatTime(time.Now().UTC()),
			); err != nil {
				return err
			}
			close(leaderReady)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st.writeBatchMu.Lock()
				queued := len(st.writeBatchQueue)
				st.writeBatchMu.Unlock()
				if queued >= 1 {
					return nil
				}
				time.Sleep(time.Millisecond)
			}
			return fmt.Errorf("timed out waiting for follower")
		})
	}()
	<-leaderReady

	var sawAuditBitInFollower atomic.Bool
	followerErr := st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
		if (st.localWritingMask.Load() & uint32(cacheDomainAudit)) != 0 {
			sawAuditBitInFollower.Store(true)
		}
		return nil
	})
	if lErr := <-leaderDone; lErr != nil {
		t.Fatalf("leader err = %v", lErr)
	}
	if followerErr != nil {
		t.Fatalf("follower err = %v", followerErr)
	}
	if !sawAuditBitInFollower.Load() {
		t.Fatal("ST-W6-01 regression: follower clobbered dynamically OR-ed cacheDomainAudit bit in localWritingMask")
	}

	logs, err := st.ListAuditLogs(ctx, "case", "cas_w7_mask_target", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 audit log after batched commit, got %d", len(logs))
	}
}

func TestSTW602ListAuditLogsDeepClonesDetailAndProtectsStaticEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	nowStr := FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
			 VALUES (NULL, 'admin', 'empty_act', 'case', 'cas_w7_clone', '{}', ?),
			        (NULL, 'admin', 'rich_act', 'case', 'cas_w7_clone', '{"k":"v"}', ?)`,
			nowStr, nowStr,
		); execErr != nil {
			return execErr
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	first, err := st.ListAuditLogs(ctx, "case", "cas_w7_clone", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 {
		t.Fatalf("got %d logs, want 2", len(first))
	}
	for i := range first {
		if cap(first[i].Detail) != len(first[i].Detail) {
			t.Fatalf("log[%d] Detail cap=%d != len=%d", i, cap(first[i].Detail), len(first[i].Detail))
		}
		first[i].Detail[0] = 'X'
	}

	if string(staticEmptyJSONObject) != "{}" {
		t.Fatalf("staticEmptyJSONObject corrupted to %q", string(staticEmptyJSONObject))
	}

	second, err := st.ListAuditLogs(ctx, "case", "cas_w7_clone", 10)
	if err != nil {
		t.Fatal(err)
	}
	view, err := st.ListAuditLogsView(ctx, "case", "cas_w7_clone", 10)
	if err != nil {
		t.Fatal(err)
	}
	for label, batch := range map[string][]AuditLog{"ListAuditLogs": second, "ListAuditLogsView": view} {
		for i, item := range batch {
			if !json.Valid(item.Detail) {
				t.Fatalf("%s[%d] corrupted JSON: %q", label, i, string(item.Detail))
			}
			if item.Action == "empty_act" && string(item.Detail) != "{}" {
				t.Fatalf("%s empty_act detail = %q, want {}", label, string(item.Detail))
			}
			if item.Action == "rich_act" && string(item.Detail) != `{"k":"v"}` {
				t.Fatalf("%s rich_act detail = %q, want {\"k\":\"v\"}", label, string(item.Detail))
			}
		}
	}
}

func TestSTW603ActiveStageFileProtectedAndStageMtimeRefreshed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	agedTime := time.Now().Add(-30 * time.Minute)
	activeDataStage := filepath.Join(dir, ".att-stage-active-live")
	if err := os.WriteFile(activeDataStage, []byte("live-upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(activeDataStage, agedTime, agedTime); err != nil {
		t.Fatal(err)
	}
	st.registerActiveStageFile(filepath.Base(activeDataStage))
	if err := st.ReconcileOrphanedEvidence(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(activeDataStage); statErr != nil {
		t.Fatalf("active stage file deleted by ReconcileOrphanedEvidence: %v", statErr)
	}

	streamed := &StreamedAttachmentContent{TempPath: activeDataStage, Size: 11}
	stageName, ownedStagePath, err := st.prepareEvidenceStageFile(st.resolvedDataDir(), streamed, nil)
	st.unregisterActiveStageFile(filepath.Base(activeDataStage))
	if err != nil {
		t.Fatalf("prepareEvidenceStageFile err = %v", err)
	}
	stageInfo, err := os.Stat(ownedStagePath)
	if err != nil {
		t.Fatalf("stat staged file: %v", err)
	}
	if time.Since(stageInfo.ModTime()) > time.Minute {
		t.Fatalf("ST-W6-03 regression: prepareEvidenceStageFile preserved stale mtime %v after rename", stageInfo.ModTime())
	}

	if err := os.Chtimes(ownedStagePath, agedTime, agedTime); err != nil {
		t.Fatal(err)
	}
	if err := st.ReconcileOrphanedEvidence(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(ownedStagePath); statErr != nil {
		t.Fatalf("active evidence/.stage file deleted while registered: %v", statErr)
	}

	st.unregisterActiveStageFile(stageName)
	if err := st.ReconcileOrphanedEvidence(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(ownedStagePath); !os.IsNotExist(statErr) {
		t.Fatalf("expected unregistered stale stage file cleaned, statErr=%v", statErr)
	}
}

func TestSTW604Migration019RanksValidInvitesAboveCorruptRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "keben.db")
	rawDB, err := sql.Open("sqlite", dbPath+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}

	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	var pre019 []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(name, ".sql") && name < "019_" {
			pre019 = append(pre019, name)
		}
	}
	slices.Sort(pre019)

	now := time.Now().UTC()
	nowStr := FormatTime(now)
	if _, err := rawDB.ExecContext(ctx, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	for _, version := range pre019 {
		sqlBytes, readErr := migrationFS.ReadFile(path.Join("migrations", version))
		if readErr != nil {
			_ = rawDB.Close()
			t.Fatal(readErr)
		}
		if _, execErr := rawDB.ExecContext(ctx, string(sqlBytes)); execErr != nil {
			_ = rawDB.Close()
			t.Fatalf("apply %s: %v", version, execErr)
		}
		if _, execErr := rawDB.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, nowStr); execErr != nil {
			_ = rawDB.Close()
			t.Fatal(execErr)
		}
	}

	past := FormatTime(now.Add(-48 * time.Hour))
	older := FormatTime(now.Add(-24 * time.Hour))
	newer := FormatTime(now.Add(-1 * time.Hour))
	future := FormatTime(now.Add(48 * time.Hour))

	if _, err := rawDB.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_valid', 'THPT Valid', 'thpt', ?), ('sch_corrupt', 'THPT Corrupt', 'thpt', ?)`, older, newer); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO school_invite_codes (code, school_id, max_uses, used_count, expires_at, created_at) VALUES
		('cor1', 'sch_corrupt', 0, 0, '', ?),
		('COR1', 'sch_valid', 5, 5, ?, ?),
		('cor2', 'sch_corrupt', 0, 0, ?, ?),
		('COR2', 'sch_valid', 5, 5, ?, ?),
		('cor3', 'sch_corrupt', 10, 0, '', ?),
		('COR3', 'sch_valid', 5, 5, ?, ?)`,
		newer,
		past, older,
		future, newer,
		past, older,
		newer,
		future, older,
	); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := New(dir)
	if err != nil {
		t.Fatalf("New() applying migration 019 failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	for _, wantCode := range []string{"COR1", "COR2", "COR3"} {
		var gotCode string
		var gotSchool string
		if err := st.readerDB().QueryRowContext(ctx, `SELECT code, school_id FROM school_invite_codes WHERE UPPER(code) = ?`, wantCode).Scan(&gotCode, &gotSchool); err != nil {
			t.Fatalf("lookup %s after migration 019: %v", wantCode, err)
		}
		if gotCode != wantCode || gotSchool != "sch_valid" {
			t.Fatalf("ST-W6-04 regression: code %s survived as (%q, %q), want (%q, %q)", wantCode, gotCode, gotSchool, wantCode, "sch_valid")
		}
	}
}

func TestSTW605MissingSHMAdvancesInodeTickWithoutWriteSemContention(t *testing.T) {
	if !platformSupportsSHMMmap {
		t.Skip("SHM mmap not supported on this platform")
	}
	t.Parallel()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	st.statFDMu.Lock()
	st.shmMapping.Store(nil)
	if st.shmFD >= 0 {
		closeReadOnlyFD(st.shmFD)
		st.shmFD = -1
	}
	st.statFDMu.Unlock()
	if rmErr := os.Remove(st.shmPath); rmErr != nil && !os.IsNotExist(rmErr) {
		t.Fatal(rmErr)
	}
	st.lastSHMInodeTick.Store(0)

	extAfterMissing, ok := st.syncExternalStamp(cacheDomainAuth)
	if !ok || extAfterMissing == 0 {
		t.Fatalf("initial syncExternalStamp with missing -shm returned (%d, %v)", extAfterMissing, ok)
	}
	if st.lastSHMInodeTick.Load() == 0 {
		t.Fatal("ST-W6-05 regression: lastSHMInodeTick remained 0 when -shm was absent")
	}

	if err := st.acquireWriteSem(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer st.releaseWriteSem()

	var wg sync.WaitGroup
	var failed atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if _, fastOK := st.syncExternalStamp(cacheDomainAuth); !fastOK {
					failed.Add(1)
					return
				}
			}
		}()
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("ST-W6-05 regression: %d readers failed fast path / contended on writeSem while -shm was absent", failed.Load())
	}
}

func TestSTW606ReconcileSkipsWriteLockWhenCleanAndAuditPrunerCatchesUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_w7rec", "THPT W7Rec", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_w7rec", "stuw7rec", RoleStudent, "sch_w7rec", "KB-W7REC1")
	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "reconcile two-phase test",
	})
	if err != nil {
		t.Fatal(err)
	}
	att, _, err := st.AddCaseAttachment(ctx, stu, created.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  []byte("\x89PNG\r\n\x1a\nreconcile-live-payload"),
	})
	if err != nil {
		t.Fatal(err)
	}
	livePath := filepath.Join(dir, att.FilePath)
	aged := time.Now().Add(-30 * time.Minute)
	if err := os.Chtimes(livePath, aged, aged); err != nil {
		t.Fatal(err)
	}

	if err := st.acquireWriteSem(ctx); err != nil {
		t.Fatal(err)
	}
	reconcileCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	cleanErr := st.ReconcileOrphanedEvidence(reconcileCtx, 10*time.Minute)
	cancel()
	st.releaseWriteSem()
	if cleanErr != nil {
		t.Fatalf("ST-W6-06 regression: clean ReconcileOrphanedEvidence blocked on write lock: %v", cleanErr)
	}
	if _, statErr := os.Stat(livePath); statErr != nil {
		t.Fatalf("live committed attachment deleted: %v", statErr)
	}

	orphanPath := filepath.Join(dir, "evidence", created.ID, "att_orphan_stale")
	if err := os.WriteFile(orphanPath, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(orphanPath, aged, aged); err != nil {
		t.Fatal(err)
	}
	if err := st.ReconcileOrphanedEvidence(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(orphanPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected orphan attachment removed, statErr=%v", statErr)
	}
	if _, statErr := os.Stat(livePath); statErr != nil {
		t.Fatalf("live committed attachment removed during orphan cleanup: %v", statErr)
	}

	oldTime := FormatTime(time.Now().UTC().Add(-(viewCaseAuditRetention + 24*time.Hour)))
	const oldRows = 1100
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		stmt, prepErr := tx.PrepareContext(
			ctx,
			`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
			 VALUES (NULL, 'counselor', 'view_case', 'case', ?, '{}', ?)`,
		)
		if prepErr != nil {
			return prepErr
		}
		defer stmt.Close()
		for range oldRows {
			if _, execErr := stmt.ExecContext(ctx, created.ID, oldTime); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	deleted, err := st.pruneViewCaseAuditLogsMaintenance(ctx)
	if err != nil {
		t.Fatalf("pruneViewCaseAuditLogsMaintenance err = %v", err)
	}
	if deleted != oldRows {
		t.Fatalf("pruneViewCaseAuditLogsMaintenance deleted %d rows, want %d", deleted, oldRows)
	}
}

func TestSTW609PeriodicOptimizeAndWALCheckpointMaintenance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_w7wal", "THPT W7WAL", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_w7wal", "stuw7wal", RoleStudent, "sch_w7wal", "KB-W7WAL1")
	for i := range 25 {
		if _, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{
			MoodLevel: 4,
			Note:      fmt.Sprintf("wal maintenance checkin %d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	beforeInfo, err := os.Stat(st.walPath)
	if err != nil {
		t.Fatalf("stat wal before checkpoint: %v", err)
	}
	if beforeInfo.Size() == 0 {
		t.Fatal("expected non-empty WAL after 25 writes")
	}

	extBefore := st.externalGen.Load()
	if err := st.runPeriodicOptimize(ctx); err != nil {
		t.Fatalf("runPeriodicOptimize err = %v", err)
	}

	busy, logFrames, checkpointedFrames, ran, err := st.maintainWALCheckpoint(ctx, 1, 1)
	if err != nil {
		t.Fatalf("maintainWALCheckpoint err = %v", err)
	}
	if !ran {
		t.Fatal("expected maintainWALCheckpoint to run when WAL exceeds threshold")
	}
	if busy != 0 || logFrames != 0 || checkpointedFrames != 0 {
		if busy != 0 {
			t.Fatalf("unexpected busy checkpoint under idle readers: busy=%d log=%d ckpt=%d", busy, logFrames, checkpointedFrames)
		}
	}

	afterInfo, err := os.Stat(st.walPath)
	if err != nil {
		t.Fatalf("stat wal after truncate checkpoint: %v", err)
	}
	if afterInfo.Size() >= beforeInfo.Size() {
		t.Fatalf("expected WAL truncated smaller than %d bytes, got %d", beforeInfo.Size(), afterInfo.Size())
	}
	if extAfter := st.externalGen.Load(); extAfter != extBefore {
		t.Fatalf("local WAL maintenance falsely bumped externalGen: %d -> %d", extBefore, extAfter)
	}
}

func TestEnsureRootDirNoSymlinkDoesNotWrapOpenRootOSError(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })

	targetDir := filepath.Join(baseDir, "realdir")
	if err := os.Mkdir(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetDir, filepath.Join(baseDir, "symdir")); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureRootDirNoSymlink(root, "symdir"); !errors.Is(err, ErrValidation) {
		t.Fatalf("symlink err = %v, want ErrValidation", err)
	}

	if err := os.WriteFile(filepath.Join(baseDir, "plainfile"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureRootDirNoSymlink(root, "plainfile"); !errors.Is(err, ErrValidation) {
		t.Fatalf("non-dir err = %v, want ErrValidation", err)
	}

	if os.Geteuid() != 0 {
		lockedDir := filepath.Join(baseDir, "lockeddir")
		if err := os.Mkdir(lockedDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(lockedDir, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o700) })

		if _, err := ensureRootDirNoSymlink(root, "lockeddir"); err == nil {
			t.Fatal("expected OpenRoot failure on chmod 000 directory")
		} else if errors.Is(err, ErrValidation) {
			t.Fatalf("OpenRoot OS failure must not wrap ErrValidation: %v", err)
		}
	}
}
