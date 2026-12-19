package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWriteBatchMutatingFollowerCommitsWhenLeaderCancelsBeforeCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT Batch", SchoolLevelTHPT, 240, 1440, "BATCH01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "batch_stu",
		Password:   "matkhau123",
		Name:       "Batch",
	})
	if err != nil {
		t.Fatal(err)
	}

	leaderCtx, cancelLeader := context.WithCancel(ctx)
	defer cancelLeader()

	leaderInFn := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(leaderCtx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			close(leaderInFn)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st.writeBatchMu.Lock()
				queued := len(st.writeBatchQueue)
				st.writeBatchMu.Unlock()
				if queued > 0 {
					return nil
				}
				time.Sleep(time.Millisecond)
			}
			return errors.New("follower never queued")
		})
	}()
	<-leaderInFn

	var followerOnCommit atomic.Bool
	followerErr := st.withWriteConnPostCommit(ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
		if _, err := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_batch_committed", stu.ID, sch.ID, 4, "", "", FormatTime(time.Now().UTC())); err != nil {
			return err
		}
		cancelLeader()
		return nil
	}, func() { followerOnCommit.Store(true) })

	leaderErr := <-leaderDone
	if leaderErr != nil {
		t.Fatalf("leader err = %v, want nil when mutating follower committed", leaderErr)
	}
	if followerErr != nil {
		t.Fatalf("follower err = %v, want nil", followerErr)
	}
	if !followerOnCommit.Load() {
		t.Fatal("follower onCommit did not run for committed write")
	}
	var rows int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM mood_checkins WHERE id = 'chk_batch_committed'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("committed follower row count=%d, want 1", rows)
	}
}

func TestWriteBatchMutatingFollowerAbortedWhenSiblingInterrupted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT BatchAbort", SchoolLevelTHPT, 240, 1440, "BABRT01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "batch_abort_stu",
		Password:   "matkhau123",
		Name:       "Batch Abort",
	})
	if err != nil {
		t.Fatal(err)
	}

	leaderInFn := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			close(leaderInFn)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st.writeBatchMu.Lock()
				queued := len(st.writeBatchQueue)
				st.writeBatchMu.Unlock()
				if queued >= 2 {
					return nil
				}
				time.Sleep(time.Millisecond)
			}
			return errors.New("followers never queued")
		})
	}()
	<-leaderInFn

	var mutatingOnCommit atomic.Bool
	mutatingDone := make(chan error, 1)
	go func() {
		mutatingDone <- st.withWriteConnPostCommit(ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
			_, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_batch_rolled_back", stu.ID, sch.ID, 4, "", "", FormatTime(time.Now().UTC()))
			return execErr
		}, func() { mutatingOnCommit.Store(true) })
	}()

	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) {
		st.writeBatchMu.Lock()
		queued := len(st.writeBatchQueue)
		st.writeBatchMu.Unlock()
		if queued >= 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}

	interruptedDone := make(chan error, 1)
	go func() {
		interruptedDone <- st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			return context.Canceled
		})
	}()

	leaderErr := <-leaderDone
	mutatingErr := <-mutatingDone
	interruptedErr := <-interruptedDone

	if !errors.Is(leaderErr, ErrWriteBatchAborted) {
		t.Fatalf("leader err = %v, want ErrWriteBatchAborted", leaderErr)
	}
	if !errors.Is(mutatingErr, ErrWriteBatchAborted) {
		t.Fatalf("mutating follower err = %v, want ErrWriteBatchAborted", mutatingErr)
	}
	if errors.Is(mutatingErr, context.Canceled) || errors.Is(mutatingErr, context.DeadlineExceeded) {
		t.Fatalf("connected follower err must not wrap context cancel/deadline: %v", mutatingErr)
	}
	if !errors.Is(interruptedErr, context.Canceled) {
		t.Fatalf("interrupted follower err = %v, want context.Canceled", interruptedErr)
	}
	if mutatingOnCommit.Load() {
		t.Fatal("mutating follower onCommit ran for a rolled-back write")
	}
	var rows int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM mood_checkins WHERE id = 'chk_batch_rolled_back'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("rolled-back follower row persisted: count=%d", rows)
	}
	if _, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: 5}); err != nil {
		t.Fatalf("write after aborted batch failed: %v", err)
	}
}

func TestWriteBatchNoOpFollowerFailsWhenLeaderCancelsBeforeCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT NoOpBatch", SchoolLevelTHPT, 240, 1440, "NOOPB01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "noop_batch_stu",
		Password:   "matkhau123",
		Name:       "NoOp Batch",
	})
	if err != nil {
		t.Fatal(err)
	}

	leaderCtx, cancelLeader := context.WithCancel(ctx)
	defer cancelLeader()

	leaderInFn := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(leaderCtx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			if _, execErr := st.stmts.insertMoodCheckin.ExecContext(ctx, "chk_leader_uncommitted", stu.ID, sch.ID, 3, "", "", FormatTime(time.Now().UTC())); execErr != nil {
				return execErr
			}
			close(leaderInFn)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st.writeBatchMu.Lock()
				queued := len(st.writeBatchQueue)
				st.writeBatchMu.Unlock()
				if queued > 0 {
					return nil
				}
				time.Sleep(time.Millisecond)
			}
			return errors.New("follower never queued")
		})
	}()
	<-leaderInFn

	var followerOnCommit atomic.Bool
	followerErr := st.withWriteConnPostCommit(ctx, cacheDomainMood, func(writeCtx context.Context, conn *sql.Conn) error {
		var count int
		if scanErr := conn.QueryRowContext(writeCtx, `SELECT COUNT(*) FROM mood_checkins WHERE id = 'chk_leader_uncommitted'`).Scan(&count); scanErr != nil {
			return scanErr
		}
		if count != 1 {
			return errors.New("expected follower to observe leader uncommitted row")
		}
		cancelLeader()
		return errNoOpTx
	}, func() { followerOnCommit.Store(true) })

	leaderErr := <-leaderDone
	if !errors.Is(leaderErr, context.Canceled) {
		t.Fatalf("leader err = %v, want context.Canceled", leaderErr)
	}
	if !errors.Is(followerErr, ErrWriteBatchAborted) {
		t.Fatalf("no-op follower err = %v, want ErrWriteBatchAborted", followerErr)
	}
	if errors.Is(followerErr, context.Canceled) || errors.Is(followerErr, context.DeadlineExceeded) {
		t.Fatalf("connected no-op follower err must not wrap context cancel/deadline: %v", followerErr)
	}
	if followerOnCommit.Load() {
		t.Fatal("no-op follower onCommit ran for a rolled-back batch")
	}
}

type fakeSQLiteCodeErr int

func (e fakeSQLiteCodeErr) Error() string { return "sqlite error" }
func (e fakeSQLiteCodeErr) Code() int     { return int(e) }

func TestIsWriteInterrupted(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"canceled", context.Background(), context.Canceled, true},
		{"deadline wrapped", context.Background(), errors.Join(errors.New("x"), context.DeadlineExceeded), true},
		{"ctx done", cancelled, errors.New("interrupted"), true},
		{"sqlite interrupt", context.Background(), fakeSQLiteCodeErr(9), true},
		{"sqlite constraint", context.Background(), fakeSQLiteCodeErr(19), false},
		{"plain", context.Background(), errors.New("boom"), false},
	}
	for _, tc := range cases {
		if got := isWriteInterrupted(tc.ctx, tc.err); got != tc.want {
			t.Errorf("%s: isWriteInterrupted = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWriteBatchConcurrentHandoffAndCancellation(t *testing.T) {
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT Handoff", SchoolLevelTHPT, 240, 1440, "HAND01", 100, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "handoff_stu",
		Password:   "matkhau123",
		Name:       "Handoff",
	})
	if err != nil {
		t.Fatal(err)
	}

	const totalWriters = 72
	start := make(chan struct{})
	var committed atomic.Int64
	var canceled atomic.Int64
	var unexpectedErr atomic.Value
	var wg sync.WaitGroup
	wg.Add(totalWriters)

	for i := range totalWriters {
		idx := i
		go func() {
			defer wg.Done()
			<-start
			wCtx := ctx
			var cancel context.CancelFunc
			if idx%9 == 0 {
				wCtx, cancel = context.WithTimeout(ctx, 200*time.Microsecond)
				defer cancel()
			}
			_, wErr := st.CreateMoodCheckin(wCtx, stu, MoodCheckinInput{
				MoodLevel:  (idx % 5) + 1,
				ContextTag: fmt.Sprintf("w_%d", idx),
			})
			if wErr == nil {
				committed.Add(1)
				return
			}
			if idx%9 == 0 && (errors.Is(wErr, context.DeadlineExceeded) || errors.Is(wErr, context.Canceled) || errors.Is(wErr, ErrWriteBatchAborted)) {
				canceled.Add(1)
				return
			}
			unexpectedErr.Store(fmt.Errorf("writer %d failed unexpectedly: %w", idx, wErr))
		}()
	}
	close(start)
	wg.Wait()

	if v := unexpectedErr.Load(); v != nil {
		t.Fatal(v.(error))
	}
	if committed.Load() == 0 {
		t.Fatalf("expected committed writers > 0, got 0 (canceled=%d)", canceled.Load())
	}
	if committed.Load()+canceled.Load() != totalWriters {
		t.Fatalf("committed=%d + canceled=%d != %d", committed.Load(), canceled.Load(), totalWriters)
	}
	var dbCount int64
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM mood_checkins WHERE user_id = ?`, stu.ID).Scan(&dbCount); err != nil {
		t.Fatal(err)
	}
	if dbCount != committed.Load() {
		t.Fatalf("dbCount=%d != committed=%d", dbCount, committed.Load())
	}
}

func TestWriteBatchFollowerCancellationDoesNotAbortLeaderOrSiblings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT CancelSafe", SchoolLevelTHPT, 240, 1440, "CSAFE01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "cancelsafe_stu",
		Password:   "matkhau123",
		Name:       "CancelSafe",
	})
	if err != nil {
		t.Fatal(err)
	}

	leaderInFn := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
			if _, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_leader_safe", stu.ID, sch.ID, 5, "", "", FormatTime(time.Now().UTC())); execErr != nil {
				return execErr
			}
			close(leaderInFn)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st.writeBatchMu.Lock()
				queued := len(st.writeBatchQueue)
				st.writeBatchMu.Unlock()
				if queued >= 3 {
					return nil
				}
				time.Sleep(time.Millisecond)
			}
			return errors.New("followers never queued")
		})
	}()
	<-leaderInFn

	follower1Ctx, cancelFollower1 := context.WithCancel(ctx)
	defer cancelFollower1()
	follower2Ctx, cancelFollower2 := context.WithCancel(ctx)
	defer cancelFollower2()

	follower1Done := make(chan error, 1)
	go func() {
		follower1Done <- st.withWriteConn(follower1Ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
			cancelFollower1()
			_, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_follower1_safe", stu.ID, sch.ID, 4, "", "", FormatTime(time.Now().UTC()))
			return execErr
		})
	}()

	follower2Done := make(chan error, 1)
	go func() {
		follower2Done <- st.withWriteConn(follower2Ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
			if _, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_follower2_rolledback", stu.ID, sch.ID, 2, "", "", FormatTime(time.Now().UTC())); execErr != nil {
				return execErr
			}
			cancelFollower2()
			return ErrValidation
		})
	}()

	follower3Done := make(chan error, 1)
	go func() {
		follower3Done <- st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
			_, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, "chk_follower3_safe", stu.ID, sch.ID, 3, "", "", FormatTime(time.Now().UTC()))
			return execErr
		})
	}()

	if leaderErr := <-leaderDone; leaderErr != nil {
		t.Fatalf("leader err = %v, want nil", leaderErr)
	}
	if follower1Err := <-follower1Done; follower1Err != nil {
		t.Fatalf("follower1 err = %v, want nil", follower1Err)
	}
	if follower2Err := <-follower2Done; !errors.Is(follower2Err, ErrValidation) {
		t.Fatalf("follower2 err = %v, want ErrValidation", follower2Err)
	}
	if follower3Err := <-follower3Done; follower3Err != nil {
		t.Fatalf("follower3 err = %v, want nil", follower3Err)
	}

	for _, id := range []string{"chk_leader_safe", "chk_follower1_safe", "chk_follower3_safe"} {
		var count int
		if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM mood_checkins WHERE id = ?`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("expected persisted row %q, got count=%d", id, count)
		}
	}
	var rolledBackCount int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM mood_checkins WHERE id = 'chk_follower2_rolledback'`).Scan(&rolledBackCount); err != nil {
		t.Fatal(err)
	}
	if rolledBackCount != 0 {
		t.Fatalf("expected follower2 savepoint rollback, got count=%d", rolledBackCount)
	}
}

func TestWriteBatchWithWriteTxFairnessAndHandoff(t *testing.T) {
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	txEntered := make(chan struct{})
	releaseTx := make(chan struct{})
	txDone := make(chan error, 1)
	go func() {
		txDone <- st.WithWriteTx(ctx, func(_ *sql.Tx) error {
			close(txEntered)
			<-releaseTx
			return nil
		})
	}()
	<-txEntered

	const batchCallers = 8
	var batchExecuted atomic.Int32
	batchErrCh := make(chan error, batchCallers)
	for range batchCallers {
		go func() {
			batchErrCh <- st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, conn *sql.Conn) error {
				var one int
				if scanErr := conn.QueryRowContext(writeCtx, `SELECT 1`).Scan(&one); scanErr != nil {
					return scanErr
				}
				batchExecuted.Add(1)
				return nil
			})
		}()
	}

	queueDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(queueDeadline) {
		st.writeBatchMu.Lock()
		queued := len(st.writeBatchQueue)
		st.writeBatchMu.Unlock()
		if queued == batchCallers {
			break
		}
		time.Sleep(time.Millisecond)
	}
	st.writeBatchMu.Lock()
	queuedWhileTxHeld := len(st.writeBatchQueue)
	st.writeBatchMu.Unlock()
	if queuedWhileTxHeld != batchCallers {
		close(releaseTx)
		t.Fatalf("writeBatchQueue len while WithWriteTx held writeSem = %d, want %d", queuedWhileTxHeld, batchCallers)
	}

	close(releaseTx)
	if txErr := <-txDone; txErr != nil {
		t.Fatalf("WithWriteTx err = %v", txErr)
	}
	for range batchCallers {
		if batchErr := <-batchErrCh; batchErr != nil {
			t.Fatalf("queued withWriteConn err = %v", batchErr)
		}
	}
	if got := batchExecuted.Load(); got != batchCallers {
		t.Fatalf("batchExecuted = %d, want %d", got, batchCallers)
	}

	var stopWorkers atomic.Bool
	var workerErr atomic.Value
	var workerWG sync.WaitGroup
	for range 8 {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for !stopWorkers.Load() {
				if err := st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, conn *sql.Conn) error {
					var one int
					return conn.QueryRowContext(writeCtx, `SELECT 1`).Scan(&one)
				}); err != nil {
					workerErr.CompareAndSwap(nil, err)
					return
				}
			}
		}()
	}

	for iter := range 5 {
		txCtx, cancelTx := context.WithTimeout(ctx, 5*time.Second)
		txErr := st.WithWriteTx(txCtx, func(tx *sql.Tx) error {
			var one int
			return tx.QueryRowContext(txCtx, `SELECT 1`).Scan(&one)
		})
		cancelTx()
		if txErr != nil {
			stopWorkers.Store(true)
			workerWG.Wait()
			t.Fatalf("WithWriteTx iter %d starved under batch traffic: %v", iter, txErr)
		}
	}
	stopWorkers.Store(true)
	workerWG.Wait()
	if err := workerErr.Load(); err != nil {
		t.Fatalf("background withWriteConn worker failed: %v", err.(error))
	}

	leaderEntered := make(chan struct{})
	releaseLeader := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			close(leaderEntered)
			<-releaseLeader
			return nil
		})
	}()
	<-leaderEntered

	followerDone := make(chan error, 1)
	go func() {
		followerDone <- st.withWriteConn(ctx, cacheDomainMood, func(_ context.Context, _ *sql.Conn) error {
			return nil
		})
	}()
	waitFollowerDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(waitFollowerDeadline) {
		st.writeBatchMu.Lock()
		queued := len(st.writeBatchQueue)
		st.writeBatchMu.Unlock()
		if queued == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}

	cancelTxCtx, cancelWaitingTx := context.WithCancel(ctx)
	waitingTxDone := make(chan error, 1)
	go func() {
		waitingTxDone <- st.WithWriteTx(cancelTxCtx, func(_ *sql.Tx) error {
			return nil
		})
	}()
	waitTxDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(waitTxDeadline) {
		if st.txWriteWaiters.Load() == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancelWaitingTx()
	close(releaseLeader)

	if txErr := <-waitingTxDone; !errors.Is(txErr, context.Canceled) {
		t.Fatalf("canceled WithWriteTx err = %v, want context.Canceled", txErr)
	}
	if leaderErr := <-leaderDone; leaderErr != nil {
		t.Fatalf("leader err = %v", leaderErr)
	}
	select {
	case followerErr := <-followerDone:
		if followerErr != nil {
			t.Fatalf("follower err = %v", followerErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued follower stranded after waiting WithWriteTx canceled")
	}
}

func TestWriteBatchSessionPruneDeduplicationAndSavepointRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	st.lastSessionPrune.Store(0)

	leaderEntered := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		leaderDone <- st.withWriteConn(ctx, cacheDomainPush, func(_ context.Context, _ *sql.Conn) error {
			close(leaderEntered)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st.writeBatchMu.Lock()
				queued := len(st.writeBatchQueue)
				st.writeBatchMu.Unlock()
				if queued >= 3 {
					return nil
				}
				time.Sleep(time.Millisecond)
			}
			return errors.New("followers never queued")
		})
	}()
	<-leaderEntered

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

	var firstPruned atomic.Bool
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- st.withWriteConn(ctx, cacheDomainPush, func(writeCtx context.Context, _ *sql.Conn) error {
			pruned, _, pruneErr := st.pruneExpiredSessionsAndPushConn(writeCtx, time.Now().UTC())
			if pruneErr != nil {
				return pruneErr
			}
			firstPruned.Store(pruned)
			return ErrValidation
		})
	}()
	waitQueued(1)

	var secondPruned atomic.Bool
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- st.withWriteConn(ctx, cacheDomainPush, func(writeCtx context.Context, _ *sql.Conn) error {
			pruned, _, pruneErr := st.pruneExpiredSessionsAndPushConn(writeCtx, time.Now().UTC())
			if pruneErr != nil {
				return pruneErr
			}
			secondPruned.Store(pruned)
			return nil
		})
	}()
	waitQueued(2)

	var thirdPruned atomic.Bool
	thirdDone := make(chan error, 1)
	go func() {
		thirdDone <- st.withWriteConn(ctx, cacheDomainPush, func(writeCtx context.Context, _ *sql.Conn) error {
			pruned, _, pruneErr := st.pruneExpiredSessionsAndPushConn(writeCtx, time.Now().UTC())
			if pruneErr != nil {
				return pruneErr
			}
			thirdPruned.Store(pruned)
			return nil
		})
	}()

	if leaderErr := <-leaderDone; leaderErr != nil {
		t.Fatalf("leader err = %v", leaderErr)
	}
	if firstErr := <-firstDone; !errors.Is(firstErr, ErrValidation) {
		t.Fatalf("first follower err = %v, want ErrValidation", firstErr)
	}
	if secondErr := <-secondDone; secondErr != nil {
		t.Fatalf("second follower err = %v", secondErr)
	}
	if thirdErr := <-thirdDone; thirdErr != nil {
		t.Fatalf("third follower err = %v", thirdErr)
	}
	if !firstPruned.Load() {
		t.Fatal("expected first follower to run prune before savepoint rollback")
	}
	if !secondPruned.Load() {
		t.Fatal("expected second follower to run prune after first follower savepoint rollback")
	}
	if thirdPruned.Load() {
		t.Fatal("expected third follower to short-circuit duplicate session prune within same batch")
	}
	if st.txPrunedSessions {
		t.Fatal("expected txPrunedSessions reset to false after batch commit")
	}
}

func TestWriteBatchSavepointFailureAbortsBatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sch, inv, err := st.CreateSchool(ctx, "THPT SavepointAbort", SchoolLevelTHPT, 240, 1440, "SPAB01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "sp_abort_stu",
		Password:   "matkhau123",
		Name:       "SP Abort",
	})
	if err != nil {
		t.Fatal(err)
	}

	waitQueued := func(want int) {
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
		t.Fatalf("timed out waiting for %d queued followers", want)
	}

	runCase := func(t *testing.T, prefix string, followerMode string) {
		t.Helper()
		leaderRowID := "chk_" + prefix + "_leader"
		follower1RowID := "chk_" + prefix + "_f1"
		follower2RowID := "chk_" + prefix + "_f2"

		leaderReady := make(chan struct{})
		leaderDone := make(chan error, 1)
		go func() {
			leaderDone <- st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
				if _, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, leaderRowID, stu.ID, sch.ID, 4, "", "", FormatTime(time.Now().UTC())); execErr != nil {
					return execErr
				}
				close(leaderReady)
				waitQueued(2)
				return nil
			})
		}()
		<-leaderReady

		var follower2Ran atomic.Bool
		var follower1Panicked atomic.Bool
		follower1Done := make(chan error, 1)
		go func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					follower1Panicked.Store(true)
					follower1Done <- nil
				}
			}()
			follower1Done <- st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, conn *sql.Conn) error {
				if _, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, follower1RowID, stu.ID, sch.ID, 3, "", "", FormatTime(time.Now().UTC())); execErr != nil {
					return execErr
				}
				if _, spErr := conn.ExecContext(writeCtx, `RELEASE SAVEPOINT keben_batch`); spErr != nil {
					return spErr
				}
				switch followerMode {
				case "error":
					return ErrValidation
				case "panic":
					panic("savepoint_destroyed_panic")
				default:
					return nil
				}
			})
		}()
		waitQueued(1)

		follower2Done := make(chan error, 1)
		go func() {
			follower2Done <- st.withWriteConn(ctx, cacheDomainMood, func(writeCtx context.Context, _ *sql.Conn) error {
				follower2Ran.Store(true)
				_, execErr := st.stmts.insertMoodCheckin.ExecContext(writeCtx, follower2RowID, stu.ID, sch.ID, 2, "", "", FormatTime(time.Now().UTC()))
				return execErr
			})
		}()

		leaderErr := <-leaderDone
		follower1Err := <-follower1Done
		follower2Err := <-follower2Done

		if !errors.Is(leaderErr, ErrWriteBatchAborted) {
			t.Fatalf("leader err = %v, want ErrWriteBatchAborted", leaderErr)
		}
		if !errors.Is(follower2Err, ErrWriteBatchAborted) {
			t.Fatalf("follower2 err = %v, want ErrWriteBatchAborted", follower2Err)
		}
		if follower2Ran.Load() {
			t.Fatal("follower2 callback executed after savepoint failure")
		}
		switch followerMode {
		case "error":
			if !errors.Is(follower1Err, ErrValidation) {
				t.Fatalf("follower1 err = %v, want ErrValidation", follower1Err)
			}
		case "panic":
			if !follower1Panicked.Load() {
				t.Fatal("expected follower1 panic to propagate to caller")
			}
		case "release":
			if !errors.Is(follower1Err, ErrWriteBatchAborted) {
				t.Fatalf("follower1 err = %v, want ErrWriteBatchAborted", follower1Err)
			}
		}

		var persisted int
		if err := st.readerDB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM mood_checkins WHERE id IN (?, ?, ?)`,
			leaderRowID,
			follower1RowID,
			follower2RowID,
		).Scan(&persisted); err != nil {
			t.Fatal(err)
		}
		if persisted != 0 {
			t.Fatalf("persisted rows after savepoint failure = %d, want 0", persisted)
		}
	}

	t.Run("rollback_savepoint_error", func(t *testing.T) {
		runCase(t, "err", "error")
	})
	t.Run("release_savepoint_error", func(t *testing.T) {
		runCase(t, "rel", "release")
	})
	t.Run("panic_rollback_savepoint_error", func(t *testing.T) {
		runCase(t, "pan", "panic")
	})

	if _, err := st.CreateMoodCheckin(ctx, stu, MoodCheckinInput{MoodLevel: 5}); err != nil {
		t.Fatalf("subsequent write after savepoint aborts failed: %v", err)
	}
}
