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
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/crypto/bcrypt"
)

func TestWriteBatchQueueClearsBackingPointersDirtyRollbackAndNoOpSkipsOnCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT W5Batch", SchoolLevelTHPT, 240, 1440, "W5BAT01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu1, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "w5_batch_stu1",
		Password:   "matkhau123",
		Name:       "W5 Batch 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu2, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "w5_batch_stu2",
		Password:   "matkhau123",
		Name:       "W5 Batch 2",
	})
	if err != nil {
		t.Fatal(err)
	}

	waitQueued := func(want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			st.writeBatchMu.Lock()
			queued := len(st.writeBatchQueue)
			st.writeBatchMu.Unlock()
			if queued >= want {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("timed out waiting for writeBatchQueue >= %d", want)
	}

	leaderReady := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			close(leaderReady)
			waitQueued(2)
			return nil
		})
	}()
	<-leaderReady

	var followerNoOpOnCommit atomic.Bool
	f1Done := make(chan error, 1)
	go func() {
		f1Done <- st.withWriteConnPostCommit(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			return errNoOpTx
		}, func() {
			followerNoOpOnCommit.Store(true)
		})
	}()
	waitQueued(1)

	f2Done := make(chan error, 1)
	go func() {
		f2Done <- st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			return nil
		})
	}()

	if err := <-leaderDone; err != nil {
		t.Fatalf("leader err = %v", err)
	}
	if err := <-f1Done; err != nil {
		t.Fatalf("no-op follower err = %v", err)
	}
	if err := <-f2Done; err != nil {
		t.Fatalf("follower 2 err = %v", err)
	}
	if followerNoOpOnCommit.Load() {
		t.Fatal("onCommit ran for follower returning errNoOpTx")
	}

	st.writeBatchMu.Lock()
	rawBacking := st.writeBatchQueue[:cap(st.writeBatchQueue)]
	leakedCount := 0
	for _, ptr := range rawBacking {
		if ptr != nil {
			leakedCount++
		}
	}
	st.writeBatchMu.Unlock()
	if leakedCount != 0 {
		t.Fatalf("writeBatchQueue backing array leaked %d non-nil pointers after full drain", leakedCount)
	}

	var leaderNoOpOnCommit atomic.Bool
	if err := st.withWriteConnPostCommit(ctx, cacheDomainAuth, func(_ context.Context, _ *sql.Conn) error {
		return errNoOpTx
	}, func() {
		leaderNoOpOnCommit.Store(true)
	}); err != nil {
		t.Fatalf("leader no-op err = %v", err)
	}
	if leaderNoOpOnCommit.Load() {
		t.Fatal("onCommit ran for leader returning errNoOpTx")
	}

	var txNoOpOnCommit atomic.Bool
	if err := st.withWriteTxPostCommit(ctx, cacheDomainAuth, func(_ *sql.Tx) error {
		return errNoOpTx
	}, func() {
		txNoOpOnCommit.Store(true)
	}); err != nil {
		t.Fatalf("withWriteTx no-op err = %v", err)
	}
	if txNoOpOnCommit.Load() {
		t.Fatal("onCommit ran for withWriteTx returning errNoOpTx")
	}

	authSeqBefore := st.authMutationSeq.Load()
	if err := st.Logout(ctx, "definitely-unknown-session-token"); err != nil {
		t.Fatalf("no-op Logout err = %v", err)
	}
	if got := st.authMutationSeq.Load(); got != authSeqBefore {
		t.Fatalf("no-op Logout bumped authMutationSeq: %d -> %d", authSeqBefore, got)
	}

	reqMut, err := st.SendFriendRequestWithMeta(ctx, stu1, stu2.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequestWithMeta(ctx, stu2, reqMut.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	msg, err := st.SendFriendMessage(ctx, stu1, reqMut.Entry.FriendshipID, "xin chao ban")
	if err != nil {
		t.Fatal(err)
	}
	msgVerBefore := st.readCache.getFriendshipMsgVer(reqMut.Entry.FriendshipID)
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, stu1, reqMut.Entry.FriendshipID, msg.ID, ""); err != nil {
		t.Fatalf("no-op clear reaction err = %v", err)
	}
	if got := st.readCache.getFriendshipMsgVer(reqMut.Entry.FriendshipID); got != msgVerBefore {
		t.Fatalf("no-op ToggleFriendMessageReaction bumped friendshipMsgVer: %d -> %d", msgVerBefore, got)
	}

	dirtyLeaderCtx, cancelDirtyLeader := context.WithCancel(ctx)
	defer cancelDirtyLeader()

	dirtyReady := make(chan struct{})
	dirtyLeaderDone := make(chan error, 1)
	go func() {
		dirtyLeaderDone <- st.withWriteConn(dirtyLeaderCtx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
			if _, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_w5_dirty_leader", stu1.ID, stu1.SchoolID, 4, "", "", FormatTime(time.Now().UTC())); execErr != nil {
				return execErr
			}
			close(dirtyReady)
			waitQueued(1)
			return nil
		})
	}()
	<-dirtyReady

	dirtyFollowerErr := st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, conn *sql.Conn) error {
		var seen int
		if scanErr := conn.QueryRowContext(writeCtx, `SELECT COUNT(*) FROM mood_checkins WHERE id = 'chk_w5_dirty_leader'`).Scan(&seen); scanErr != nil {
			return scanErr
		}
		cancelDirtyLeader()
		if seen == 1 {
			return ErrConflict
		}
		return nil
	})
	dirtyLeaderErr := <-dirtyLeaderDone
	if !errors.Is(dirtyLeaderErr, context.Canceled) {
		t.Fatalf("dirty leader err = %v, want context.Canceled", dirtyLeaderErr)
	}
	if !errors.Is(dirtyFollowerErr, ErrWriteBatchAborted) {
		t.Fatalf("dirty follower err = %v, want ErrWriteBatchAborted instead of phantom ErrConflict", dirtyFollowerErr)
	}
	if errors.Is(dirtyFollowerErr, ErrConflict) {
		t.Fatalf("dirty follower leaked phantom ErrConflict on rolled-back batch: %v", dirtyFollowerErr)
	}
}

func TestEvidenceStagingInEvidenceDirUpdatesMtimeAndReconcileTOCTOUSafe(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedCaseTestSchool(t, st, "sch_w5ev", "THPT W5Ev", 240, 1440)
	stu := seedCaseTestUser(t, st, "stu_w5ev", "stuw5ev", RoleStudent, "sch_w5ev", "KB-W5EV01")
	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "evidence mtime and toctou test",
	})
	if err != nil {
		t.Fatal(err)
	}

	oldTempPath := filepath.Join(dir, ".att-stage-aged-upload")
	pngPayload := []byte("\x89PNG\r\n\x1a\naged-stage-payload")
	if err := os.WriteFile(oldTempPath, pngPayload, 0o600); err != nil {
		t.Fatal(err)
	}
	agedTime := time.Now().Add(-30 * time.Minute)
	if err := os.Chtimes(oldTempPath, agedTime, agedTime); err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(pngPayload)
	att, _, err := st.AddCaseAttachment(ctx, stu, created.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Streamed: &StreamedAttachmentContent{
			TempPath:   oldTempPath,
			SniffHead:  pngPayload,
			SHA256Hash: hex.EncodeToString(sum[:]),
			Size:       int64(len(pngPayload)),
		},
	})
	if err != nil {
		t.Fatalf("AddCaseAttachment with aged stage file failed: %v", err)
	}
	promotedPath := filepath.Join(dir, att.FilePath)
	info, err := os.Stat(promotedPath)
	if err != nil {
		t.Fatalf("stat promoted attachment: %v", err)
	}
	if time.Since(info.ModTime()) > time.Minute {
		t.Fatalf("promoted attachment retained stale mtime %v; expected refreshed promotion mtime", info.ModTime())
	}

	stageDir := filepath.Join(dir, "evidence", ".stage")
	staleSubStage := filepath.Join(stageDir, ".att-stage-stale-sub")
	freshSubStage := filepath.Join(stageDir, ".att-stage-fresh-sub")
	if err := os.WriteFile(staleSubStage, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleSubStage, agedTime, agedTime); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshSubStage, []byte("fresh"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := st.ReconcileOrphanedEvidence(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(promotedPath); err != nil {
		t.Fatalf("live promoted attachment deleted: %v", err)
	}
	if _, err := os.Stat(staleSubStage); !os.IsNotExist(err) {
		t.Fatalf("stale evidence/.stage file not cleaned: %v", err)
	}
	if _, err := os.Stat(freshSubStage); err != nil {
		t.Fatalf("fresh evidence/.stage file deleted: %v", err)
	}
	_ = os.Remove(freshSubStage)

	var wg sync.WaitGroup
	stopReconcile := make(chan struct{})
	var reconcileErr atomic.Value
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stopReconcile:
				return
			default:
				if rErr := st.ReconcileOrphanedEvidence(ctx, 0); rErr != nil && !errors.Is(rErr, ErrWriteBatchAborted) {
					reconcileErr.CompareAndSwap(nil, rErr)
					return
				}
			}
		}
	}()

	uploadedPaths := make([]string, 0, 8)
	for i := range 8 {
		body := append([]byte("\x89PNG\r\n\x1a\n"), []byte(fmt.Sprintf("concurrent-evidence-%02d", i))...)
		uploaded, _, upErr := st.AddCaseAttachment(ctx, stu, created.ID, AddAttachmentInput{
			MIMEType: "image/png",
			Content:  body,
		})
		if upErr != nil {
			close(stopReconcile)
			wg.Wait()
			t.Fatalf("concurrent AddCaseAttachment %d failed: %v", i, upErr)
		}
		uploadedPaths = append(uploadedPaths, filepath.Join(dir, uploaded.FilePath))
	}
	close(stopReconcile)
	wg.Wait()

	if rErr := reconcileErr.Load(); rErr != nil {
		t.Fatalf("concurrent ReconcileOrphanedEvidence error: %v", rErr.(error))
	}
	for _, p := range uploadedPaths {
		if _, statErr := os.Stat(p); statErr != nil {
			t.Fatalf("committed live evidence file %q deleted by concurrent ReconcileOrphanedEvidence(0): %v", p, statErr)
		}
	}
}

func TestMigration019KeepsActiveNewerDuplicateInviteCode(t *testing.T) {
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

	if _, err := rawDB.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_old', 'THPT Old', 'thpt', ?), ('sch_new', 'THPT New', 'thpt', ?)`, older, newer); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO school_invite_codes (code, school_id, max_uses, used_count, expires_at, created_at) VALUES
		('dup1', 'sch_old', 10, 0, ?, ?),
		('DUP1', 'sch_new', 10, 0, ?, ?),
		('exh1', 'sch_old', 5, 5, ?, ?),
		('EXH1', 'sch_new', 10, 1, ?, ?),
		('act1', 'sch_old', 10, 0, ?, ?),
		('ACT1', 'sch_new', 10, 0, ?, ?)`,
		past, older,
		future, newer,
		future, older,
		future, newer,
		future, older,
		future, newer,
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

	for _, wantCode := range []string{"DUP1", "EXH1", "ACT1"} {
		var gotCode string
		var gotSchool string
		if err := st.readerDB().QueryRowContext(ctx, `SELECT code, school_id FROM school_invite_codes WHERE UPPER(code) = ?`, wantCode).Scan(&gotCode, &gotSchool); err != nil {
			t.Fatalf("lookup %s after migration 019: %v", wantCode, err)
		}
		if gotCode != wantCode || gotSchool != "sch_new" {
			t.Fatalf("code %s survived as (%q, %q), want (%q, %q)", wantCode, gotCode, gotSchool, wantCode, "sch_new")
		}
	}
}

func TestSHMInodeTickConcurrentReadersAndStampMatchesKnownRejectsStaleInode(t *testing.T) {
	if !platformSupportsSHMMmap {
		t.Skip("SHM mmap not supported on this platform")
	}
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	curMap := st.shmMapping.Load()
	if curMap == nil {
		t.Fatal("expected active SHM mapping")
	}
	liveInode := curMap.inode
	staleInode := liveInode + 1

	st.shmMapping.Store(&shmMapping{data: curMap.data, inode: staleInode})
	if known, ok := st.loadKnownStamp(); ok {
		known.shmInode = staleInode
		st.storeKnownStamp(&known)
	}
	st.lastSHMInodeTick.Store(shmCoarseClockTick.Load())

	if st.stampMatchesKnownForDomain(cacheDomainAuth) {
		t.Fatal("stampMatchesKnownForDomain approved stale SHM inode within same coarse tick")
	}
	if refreshed := st.shmMapping.Load(); refreshed == nil || refreshed.inode != liveInode {
		t.Fatalf("expected stampMatchesKnownForDomain to refresh mapping to live inode %d, got %+v", liveInode, refreshed)
	}

	st.shmMapping.Store(&shmMapping{data: curMap.data, inode: staleInode})
	if known, ok := st.loadKnownStamp(); ok {
		known.shmInode = staleInode
		st.storeKnownStamp(&known)
	}
	st.lastSHMInodeTick.Store(0)
	extBefore := st.externalGen.Load()

	const readers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	var staleSeen atomic.Int32
	wg.Add(readers)
	for range readers {
		go func() {
			defer wg.Done()
			<-start
			extGot, ok := st.syncExternalStamp(cacheDomainAuth)
			if ok && extGot <= extBefore {
				staleSeen.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if staleSeen.Load() != 0 {
		t.Fatalf("%d concurrent readers bypassed SHM inode verification on tick rollover", staleSeen.Load())
	}
	if _, err := st.ListAuditLogs(ctx, "", "", 10); err != nil {
		t.Fatalf("ListAuditLogs after SHM recovery: %v", err)
	}
	runtime.KeepAlive(curMap)
}

func TestListAuditLogsCacheInvalidationAndStaticEmptyDetail(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT W5Audit", SchoolLevelTHPT, 240, 1440, "W5AUD01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "w5_audit_stu",
		Password:   "matkhau123",
		Name:       "W5 Audit Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	cns, err := st.CreateStaffUser(ctx, "w5_audit_cns", "W5 Audit Cns", "matkhau123", RoleCounselor, sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryOther,
		Description: "audit cache invalidation test",
	})
	if err != nil {
		t.Fatal(err)
	}

	logsBefore, err := st.ListAuditLogs(ctx, "case", created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	viewBefore, err := st.ListAuditLogsView(ctx, "case", created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(viewBefore) != len(logsBefore) {
		t.Fatalf("view len=%d != list len=%d", len(viewBefore), len(logsBefore))
	}

	if _, err := st.GetCounselorCaseDetailView(ctx, cns, created.ID); err != nil {
		t.Fatal(err)
	}
	logsAfterView, err := st.ListAuditLogs(ctx, "case", created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logsAfterView) != len(logsBefore)+1 {
		t.Fatalf("ListAuditLogs after GetCounselorCaseDetailView = %d, want %d", len(logsAfterView), len(logsBefore)+1)
	}

	if _, _, err := st.AddCaseMessage(ctx, stu, created.ID, "tin nhan kiem tra audit cache"); err != nil {
		t.Fatal(err)
	}
	logsAfterMsg, err := st.ListAuditLogs(ctx, "case", created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logsAfterMsg) != len(logsAfterView)+1 {
		t.Fatalf("ListAuditLogs after AddCaseMessage = %d, want %d", len(logsAfterMsg), len(logsAfterView)+1)
	}

	oldTime := FormatTime(time.Now().UTC().Add(-72 * time.Hour))
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
			 VALUES (NULL, 'counselor', 'view_case', 'case', ?, '{}', ?)`,
			created.ID, oldTime,
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	logsWithOld, err := st.ListAuditLogs(ctx, "case", created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logsWithOld) != len(logsAfterMsg)+1 {
		t.Fatalf("ListAuditLogs after WithWriteTx insert = %d, want %d", len(logsWithOld), len(logsAfterMsg)+1)
	}
	if string(logsWithOld[0].Detail) != "{}" || cap(logsWithOld[0].Detail) != 2 {
		t.Fatalf("expected static capped empty JSON object, got %q cap=%d", string(logsWithOld[0].Detail), cap(logsWithOld[0].Detail))
	}

	pruned, err := st.PruneViewCaseAuditLogsBefore(ctx, time.Now().UTC().Add(-24*time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 1 {
		t.Fatalf("PruneViewCaseAuditLogsBefore = %d, want 1", pruned)
	}
	logsAfterPrune, err := st.ListAuditLogs(ctx, "case", created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logsAfterPrune) != len(logsAfterMsg) {
		t.Fatalf("ListAuditLogs after PruneViewCaseAuditLogsBefore = %d, want %d", len(logsAfterPrune), len(logsAfterMsg))
	}
}

func TestListCounselorCasesStreamingMultiChunkDeepOffsetParity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	const schoolCount = 35
	schoolIDs := make([]string, schoolCount)
	for i := range schoolCount {
		sid := fmt.Sprintf("sch_st_%02d", i)
		schoolIDs[i] = sid
		seedCaseTestSchool(t, st, sid, fmt.Sprintf("THPT ST%02d", i), 180, 1440)
	}
	cns := seedCaseTestUser(t, st, "cns_stream", "cnsstream", RoleCounselor, "", "")
	if _, _, err := st.AssignCounselorSchools(ctx, cns.ID, schoolIDs); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i, sid := range schoolIDs {
			uid := fmt.Sprintf("stu_st_%02d", i)
			anon := fmt.Sprintf("KB-ST%05d", i)
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, status, created_at)
				 VALUES (?, ?, ?, 'h', 'student', ?, ?, 'active', ?)`,
				uid, uid, uid, sid, anon, FormatTime(now),
			); execErr != nil {
				return execErr
			}
			for j := range 4 {
				lane := LaneYellow
				if (i+j)%7 == 0 {
					lane = LaneRed
				} else if (i+j)%3 == 0 {
					lane = LaneOrange
				}
				status := CaseStatusNew
				resNote := ""
				if j == 3 {
					status = CaseStatusClosed
					resNote = "done"
				}
				created := FormatTime(now.Add(-time.Duration(i*10+j) * time.Minute))
				slaDue := ""
				if status != CaseStatusClosed {
					slaDue = FormatTime(now.Add(time.Duration((i*5+j)%37+1) * time.Minute))
				}
				if _, execErr := tx.ExecContext(
					ctx,
					`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, description, sla_due_at, resolution_note, created_at, updated_at)
					 VALUES (?, ?, ?, ?, ?, 'other', ?, ?, 'stream', ?, ?, ?, ?)`,
					fmt.Sprintf("cas_st_%02d_%d", i, j),
					fmt.Sprintf("KB-S%02d%03d", i, j),
					sid, uid, anon, lane, status, slaDue, resNote, created, created,
				); execErr != nil {
					return execErr
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	allCases, err := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(allCases) != schoolCount*4 {
		t.Fatalf("full streaming len = %d, want %d", len(allCases), schoolCount*4)
	}
	wantIDs := caseIDs(allCases)

	for _, tc := range []struct {
		offset int
		limit  int
	}{
		{40, 15},
		{75, 25},
		{130, 20},
	} {
		page, pageErr := st.ListCounselorCases(ctx, cns, CounselorCaseFilter{Offset: tc.offset, Limit: tc.limit})
		if pageErr != nil {
			t.Fatalf("offset=%d limit=%d err=%v", tc.offset, tc.limit, pageErr)
		}
		end := min(tc.offset+tc.limit, len(wantIDs))
		if fmt.Sprint(caseIDs(page)) != fmt.Sprint(wantIDs[tc.offset:end]) {
			t.Fatalf("offset=%d limit=%d mismatch:\ngot:  %v\nwant: %v", tc.offset, tc.limit, caseIDs(page), wantIDs[tc.offset:end])
		}
	}
}

func TestCaseStructPackedAlignmentAndProductionBcryptDefault(t *testing.T) {
	t.Parallel()
	if got := unsafe.Sizeof(Case{}); got != 296 {
		t.Fatalf("unsafe.Sizeof(Case{}) = %d, want 296", got)
	}
	if defaultPasswordHashCost != bcrypt.DefaultCost {
		t.Fatalf("defaultPasswordHashCost = %d, want %d", defaultPasswordHashCost, bcrypt.DefaultCost)
	}
	if got := effectiveBcryptCost(bcrypt.DefaultCost); got != bcrypt.DefaultCost {
		t.Fatalf("effectiveBcryptCost(DefaultCost) = %d, want %d", got, bcrypt.DefaultCost)
	}

	sample := Case{
		ID:                "cas_align",
		CaseCode:          "KB-ALGN01",
		SchoolID:          "sch_align",
		ReporterID:        "stu_secret",
		ReporterAnonCode:  "KB-ANON01",
		IsWitness:         true,
		Category:          CategoryCyberbullying,
		ImminentDanger:    true,
		Repeated:          true,
		SleepOrSchoolFear: false,
		Lane:              LaneRed,
		Status:            CaseStatusNew,
		EscalatedToSchool: true,
		FlaggedUnreliable: false,
		HasSensitiveMedia: true,
		CreatedAt:         "2026-12-10T00:00:00.000000Z",
		UpdatedAt:         "2026-12-10T00:00:00.000000Z",
	}
	raw, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "stu_secret") || strings.Contains(string(raw), "has_sensitive_media") {
		t.Fatalf("redacted fields leaked in JSON: %s", raw)
	}
	var decoded Case
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ID != sample.ID || !decoded.IsWitness || !decoded.ImminentDanger || !decoded.EscalatedToSchool || decoded.ReporterID != "" {
		t.Fatalf("JSON roundtrip mismatch: %+v", decoded)
	}
}
