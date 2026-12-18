package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sqlite "modernc.org/sqlite"
)

const (
	timeLayout                  = "2006-01-02T15:04:05.000000Z"
	anonAlphabet                = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	anonCodePrefix              = "KB-"
	anonCodeLength              = 8
	friendCodePrefix            = "FR-"
	friendCodeLength            = 8
	sessionTTL                  = 30 * 24 * time.Hour
	sessionPruneInterval        = time.Hour
	sessionPruneGrace           = time.Hour
	sqliteMmapBytes             = 64 << 20
	sqliteJournalLimit          = 64 << 20
	maxWriteBatchSize           = 32
	minLeaderBatchClaimHeadroom = 50 * time.Millisecond
	maxTimeFloorEntriesPerKind  = 4096
	passcodeLockStripeCount     = 256
)

const (
	floorKindMood uint8 = iota
	floorKindCaseMsg
	floorKindCaseAtt
	floorKindStudentCase
	timeFloorKindsCount
)

type writeTimeFloorUpdate struct {
	kind     uint8
	key      string
	microUTC int64
}

type scopedTimeFloor struct {
	extGen   uint64
	microUTC int64
}

type boundedTimeFloorMap struct {
	mu      sync.Mutex
	entries map[string]scopedTimeFloor
}

func (m *boundedTimeFloorMap) get(key string) (scopedTimeFloor, bool) {
	m.mu.Lock()
	if m.entries == nil {
		m.mu.Unlock()
		return scopedTimeFloor{}, false
	}
	floor, ok := m.entries[key]
	m.mu.Unlock()
	return floor, ok
}

func (m *boundedTimeFloorMap) set(key string, floor scopedTimeFloor) {
	m.mu.Lock()
	if m.entries == nil {
		m.entries = make(map[string]scopedTimeFloor, 64)
	} else if _, exists := m.entries[key]; !exists && len(m.entries) >= maxTimeFloorEntriesPerKind {
		clear(m.entries)
	}
	m.entries[key] = floor
	m.mu.Unlock()
}

func (m *boundedTimeFloorMap) delete(key string) {
	m.mu.Lock()
	if m.entries != nil {
		delete(m.entries, key)
	}
	m.mu.Unlock()
}

func (m *boundedTimeFloorMap) clear() {
	m.mu.Lock()
	if m.entries != nil {
		clear(m.entries)
	}
	m.mu.Unlock()
}

func (m *boundedTimeFloorMap) len() int {
	m.mu.Lock()
	count := len(m.entries)
	m.mu.Unlock()
	return count
}

type txCaseOverlayEntry struct {
	caseID  string
	deleted bool
	item    Case
}

type writeBatchItem struct {
	ctx          context.Context
	inFlightMask cacheDomain
	bumpMask     cacheDomain
	fn           func(context.Context, *sql.Conn) error
	onCommit     func()
	done         chan struct{}
	claimed      bool
	aborted      bool
	retryLeader  bool
	handedLeader bool
	err          error
	panicVal     any
}

var errNoOpTx = errors.New("no-op write transaction")

//go:embed migrations/*.sql
var migrationFS embed.FS

var runtimePerformanceIndexes = []struct {
	name string
	ddl  string
}{
	{
		name: "idx_cases_school_heatmap_covering",
		ddl: `CREATE INDEX IF NOT EXISTS idx_cases_school_heatmap_covering
			ON cases(school_id, created_at, reporter_id, incident_location, occurred_at, category)
			WHERE flagged_unreliable = 0`,
	},
	{
		name: "idx_cases_school_active_triage",
		ddl: `CREATE INDEX IF NOT EXISTS idx_cases_school_active_triage ON cases(
			school_id,
			closed_rank,
			lane_rank,
			no_sla_rank,
			sla_due_at,
			created_at
		)`,
	},
	{
		name: "idx_cases_school_lane_active_triage",
		ddl: `CREATE INDEX IF NOT EXISTS idx_cases_school_lane_active_triage ON cases(
			school_id,
			lane_rank,
			closed_rank,
			no_sla_rank,
			sla_due_at,
			created_at
		)`,
	},
	{
		name: "idx_cases_school_escalated_active_triage",
		ddl: `CREATE INDEX IF NOT EXISTS idx_cases_school_escalated_active_triage ON cases(
			school_id,
			closed_rank,
			lane_rank,
			no_sla_rank,
			sla_due_at,
			created_at
		) WHERE escalated_to_school = 1`,
	},
	{
		name: "idx_cases_escalated_active_triage",
		ddl: `CREATE INDEX IF NOT EXISTS idx_cases_escalated_active_triage ON cases(
			closed_rank,
			lane_rank,
			no_sla_rank,
			sla_due_at,
			created_at
		) WHERE escalated_to_school = 1`,
	},
	{
		name: "idx_cases_school_status_triage",
		ddl: `CREATE INDEX IF NOT EXISTS idx_cases_school_status_triage ON cases(
			school_id,
			status,
			lane_rank,
			no_sla_rank,
			sla_due_at,
			created_at
		)`,
	},
	{
		name: "idx_users_active_student_uid",
		ddl: `CREATE UNIQUE INDEX IF NOT EXISTS idx_users_active_student_uid
			ON users(id) WHERE status = 'active' AND role = 'student'`,
	},
	{
		name: "idx_web_push_subscriptions_user_sess_desc",
		ddl: `CREATE INDEX IF NOT EXISTS idx_web_push_subscriptions_user_sess_desc
			ON web_push_subscriptions(user_id, updated_at DESC, id DESC, endpoint, p256dh, auth, session_token_hash)`,
	},
	{
		name: "idx_schools_name_id",
		ddl: `CREATE INDEX IF NOT EXISTS idx_schools_name_id
			ON schools(name ASC, id ASC)`,
	},
	{
		name: "idx_sessions_revoked_at",
		ddl: `CREATE INDEX IF NOT EXISTS idx_sessions_revoked_at
			ON sessions(revoked_at) WHERE revoked_at IS NOT NULL`,
	},
	{
		name: "idx_friendships_low_status_req_high",
		ddl: `CREATE INDEX IF NOT EXISTS idx_friendships_low_status_req_high
			ON friendships(user_low_id, status, requester_id, user_high_id)`,
	},
	{
		name: "idx_friendships_high_status_req_low",
		ddl: `CREATE INDEX IF NOT EXISTS idx_friendships_high_status_req_low
			ON friendships(user_high_id, status, requester_id, user_low_id)`,
	},
	{
		name: "idx_audit_logs_target_type_id",
		ddl: `CREATE INDEX IF NOT EXISTS idx_audit_logs_target_type_id
			ON audit_logs(target_type, id DESC)`,
	},
}

var obsoletePerformanceIndexes = []string{
	"idx_cases_school_lane_status_sla",
	"idx_cases_school_created",
	"idx_cases_school_triage",
	"idx_cases_school_escalated_triage",
	"idx_cases_escalated_triage",
	"idx_friendships_low_status_updated",
	"idx_friendships_high_status_updated",
	"idx_web_push_subscriptions_user",
	"idx_users_active_student_id",
	"idx_web_push_subscriptions_user_desc",
}

type Store struct {
	db               *sql.DB
	writeConn        *sql.Conn
	readDB           *sql.DB
	stmts            *preparedStmts
	dataDir          string
	realDataDir      string
	dbPath           string
	walPath          string
	shmPath          string
	statFDMu         sync.RWMutex
	dbFD             int
	walFD            int
	shmFD            int
	statFDsClosed    bool
	closeOnce        sync.Once
	closeErr         error
	writeSem         chan struct{}
	bcryptSem        chan struct{}
	lastSessionPrune atomic.Int64
	lastWriteDataVer int64
	readCache        *storeReadCache

	closed         atomic.Bool
	writePreNoExt  atomic.Bool
	txWriteWaiters atomic.Int32
	writeSemOwned  atomic.Bool

	writeBatchMu     sync.Mutex
	writeBatchLeader bool
	writeBatchQueue  []*writeBatchItem
	txPrunedSessions bool
	txFloorUpdates   []writeTimeFloorUpdate
	txCaseOverlay    []txCaseOverlayEntry
	timeFloors       [timeFloorKindsCount]boundedTimeFloorMap

	pushSubReconcileMu sync.Mutex
	pushSubHydratedExt atomic.Uint64
	pushSubMutationSeq atomic.Uint64
	totalPushSubs      atomic.Int64
	pushSubShards      [pushSubShardCount]pushSubCountShard

	passcodeLocks [passcodeLockStripeCount]chan struct{}

	_                  [64]byte
	externalGen        atomic.Uint64
	_                  [56]byte
	authGen            atomic.Uint64
	_                  [56]byte
	authMutationSeq    atomic.Uint64
	_                  [56]byte
	knownStamp         atomic.Pointer[dbFileStamp]
	_                  [56]byte
	shmMapping         atomic.Pointer[shmMapping]
	_                  [56]byte
	commitPublishSeq   atomic.Uint64
	_                  [56]byte
	localWriteInFlight atomic.Bool
	_                  [63]byte
	localWritingMask   atomic.Uint32
	_                  [60]byte
	caseGen            atomic.Uint64
	_                  [56]byte
	globalCaseEpoch    atomic.Uint64
	_                  [56]byte
	heatmapGen         atomic.Uint64
	_                  [56]byte
	globalHeatmapEpoch atomic.Uint64
	_                  [56]byte
	moodGen            atomic.Uint64
	_                  [56]byte
	globalMoodEpoch    atomic.Uint64
	_                  [56]byte
	who5Gen            atomic.Uint64
	_                  [56]byte
	globalWHO5Epoch    atomic.Uint64
	_                  [56]byte
	friendGen          atomic.Uint64
	_                  [56]byte
	friendshipMetaGen  atomic.Uint64
	_                  [56]byte
	schoolGen          atomic.Uint64
	_                  [56]byte
	globalSchoolEpoch  atomic.Uint64
	_                  [56]byte
	counselorAssignGen atomic.Uint64
	_                  [56]byte
	globalAssignEpoch  atomic.Uint64
	_                  [56]byte
	passcodeGen        atomic.Uint64
	_                  [56]byte
	invitesGen         atomic.Uint64
	_                  [56]byte
	adminUsersGen      atomic.Uint64
	_                  [56]byte
}

func New(dataDir string) (*Store, error) {
	return newStore(dataDir, true)
}

func NewForCLI(dataDir string) (*Store, error) {
	return newStore(dataDir, false)
}

func newStore(dataDir string, cleanupOrphanedStages bool) (*Store, error) {
	var writeDSN string
	var readDSN string
	var dbPath string
	var realDataDir string
	if dataDir != "" {
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
		if absDir, absErr := filepath.Abs(dataDir); absErr == nil {
			realDataDir = absDir
		}
		if resolved, evalErr := filepath.EvalSymlinks(dataDir); evalErr == nil && resolved != "" {
			realDataDir = resolved
		}
		if cleanupOrphanedStages {
			cleanupOrphanedAttachmentStageFiles(dataDir)
		}
		var err error
		dbPath, err = filepath.Abs(filepath.Join(dataDir, "keben.db"))
		if err != nil {
			return nil, fmt.Errorf("resolve db path: %w", err)
		}
		uriPath := filepath.ToSlash(dbPath)
		if !strings.HasPrefix(uriPath, "/") {
			uriPath = "/" + uriPath
		}
		writeURI := url.URL{
			Scheme: "file",
			Path:   uriPath,
			RawQuery: fmt.Sprintf(
				"_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)&_pragma=mmap_size(%d)&_pragma=wal_autocheckpoint(4000)&_pragma=journal_size_limit(%d)&_txlock=immediate",
				sqliteMmapBytes,
				sqliteJournalLimit,
			),
		}
		readURI := url.URL{
			Scheme: "file",
			Path:   uriPath,
			RawQuery: fmt.Sprintf(
				"_pragma=busy_timeout(5000)&_pragma=query_only(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)&_pragma=mmap_size(%d)",
				sqliteMmapBytes,
			),
		}
		writeDSN = writeURI.String()
		readDSN = readURI.String()
	} else {
		memID, err := randomHex(8)
		if err != nil {
			return nil, fmt.Errorf("generate memory db id: %w", err)
		}
		writeDSN = fmt.Sprintf(
			"file:keben_%s?mode=memory&cache=shared&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)&_txlock=immediate",
			memID,
		)
	}

	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	writeDB.SetMaxOpenConns(2)
	writeDB.SetMaxIdleConns(2)
	writeDB.SetConnMaxLifetime(0)
	writeDB.SetConnMaxIdleTime(0)

	ctx := context.Background()
	if err := writeDB.PingContext(ctx); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	if err := verifyPragmas(ctx, writeDB, dataDir != ""); err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	var walPath string
	var shmPath string
	if dbPath != "" {
		walPath = dbPath + "-wal"
		shmPath = dbPath + "-shm"
	}
	store := &Store{
		db:          writeDB,
		readDB:      writeDB,
		dataDir:     dataDir,
		realDataDir: realDataDir,
		dbPath:      dbPath,
		walPath:     walPath,
		shmPath:     shmPath,
		dbFD:        -1,
		walFD:       -1,
		shmFD:       -1,
		writeSem:    make(chan struct{}, 1),
		bcryptSem:   make(chan struct{}, max(2, runtime.GOMAXPROCS(0))),
	}
	for stripeIndex := range store.passcodeLocks {
		store.passcodeLocks[stripeIndex] = make(chan struct{}, 1)
	}
	store.readCache = newStoreReadCache(store)
	store.externalGen.Store(1)
	store.authMutationSeq.Store(1)

	if err := store.runMigrations(ctx); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	if err := store.ensurePerformanceIndexes(ctx); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("ensure performance indexes: %w", err)
	}

	_, _ = store.db.ExecContext(ctx, "PRAGMA optimize=0x10002")

	if dataDir != "" {
		if err := store.importLegacyState(ctx); err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("import legacy state: %w", err)
		}
	}

	if err := store.ensureFriendCodes(ctx); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("ensure friend codes: %w", err)
	}

	if readDSN != "" {
		openedReadDB, openErr := sql.Open("sqlite", readDSN)
		if openErr != nil {
			_ = store.Close()
			return nil, fmt.Errorf("open sqlite read pool: %w", openErr)
		}
		readerConns := max(4, min(runtime.GOMAXPROCS(0)*2, 12))
		openedReadDB.SetMaxOpenConns(readerConns)
		openedReadDB.SetMaxIdleConns(readerConns)
		openedReadDB.SetConnMaxLifetime(0)
		openedReadDB.SetConnMaxIdleTime(0)
		if pingErr := openedReadDB.PingContext(ctx); pingErr != nil {
			_ = openedReadDB.Close()
			_ = store.Close()
			return nil, fmt.Errorf("ping sqlite read pool: %w", pingErr)
		}
		warmReadDBPool(ctx, openedReadDB, readerConns)
		store.readDB = openedReadDB
	}

	writeConn, err := store.db.Conn(ctx)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("pin sqlite write conn: %w", err)
	}
	if dataDir != "" {
		_ = writeConn.Raw(func(driverConn any) error {
			if fc, ok := driverConn.(sqlite.FileControl); ok {
				_, _ = fc.FileControlPersistWAL("main", 1)
			}
			return nil
		})
	}
	store.writeConn = writeConn

	stmts, err := prepareStoreStatements(ctx, store.readDB, store.db, store.writeConn)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("prepare store statements: %w", err)
	}
	store.stmts = stmts

	if dataDir != "" {
		if permErr := restrictDatabasePermissions(dataDir, dbPath); permErr != nil {
			_ = store.Close()
			return nil, permErr
		}
		store.ensureStatFDsLocked()
		initialStamp := store.statDisk()
		if !initialStamp.shmTorn {
			store.knownStamp.Store(&initialStamp)
		}
		var dataVer int64
		if err := store.stmts.dataVersion.QueryRowContext(ctx).Scan(&dataVer); err == nil {
			store.lastWriteDataVer = dataVer
		}
	}

	store.hydratePushSubCounts(ctx)

	return store, nil
}

func cleanupOrphanedAttachmentStageFiles(dataDir string) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".att-stage-") {
			_ = os.Remove(filepath.Join(dataDir, name))
		}
	}
}

func restrictDatabasePermissions(dataDir, dbPath string) error {
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return fmt.Errorf("chmod data dir: %w", err)
	}
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("chmod database file: %w", err)
		}
	}
	return nil
}

func verifyPragmas(ctx context.Context, db *sql.DB, expectWAL bool) error {
	var foreignKeys int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return fmt.Errorf("check pragma foreign_keys: %w", err)
	}
	if foreignKeys != 1 {
		return fmt.Errorf("pragma foreign_keys = %d, want 1", foreignKeys)
	}

	var busyTimeout int
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		return fmt.Errorf("check pragma busy_timeout: %w", err)
	}
	if busyTimeout < 5000 {
		return fmt.Errorf("pragma busy_timeout = %d, want >= 5000", busyTimeout)
	}

	if expectWAL {
		var journalMode string
		if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
			return fmt.Errorf("check pragma journal_mode: %w", err)
		}
		if !strings.EqualFold(journalMode, "wal") {
			return fmt.Errorf("pragma journal_mode = %q, want wal", journalMode)
		}
		var synchronous int
		if err := db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
			return fmt.Errorf("check pragma synchronous: %w", err)
		}
		if synchronous != 1 {
			return fmt.Errorf("pragma synchronous = %d, want 1 (NORMAL)", synchronous)
		}
	}

	return nil
}

func warmReadDBPool(ctx context.Context, db *sql.DB, count int) {
	if db == nil || count <= 1 {
		return
	}
	conns := make([]*sql.Conn, count)
	var wg sync.WaitGroup
	wg.Add(count)
	for i := 0; i < count; i++ {
		idx := i
		go func() {
			defer wg.Done()
			conn, err := db.Conn(ctx)
			if err != nil {
				return
			}
			var one int
			_ = conn.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
			conns[idx] = conn
		}()
	}
	wg.Wait()
	for _, conn := range conns {
		if conn != nil {
			_ = conn.Close()
		}
	}
}

func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		if s.writeSem != nil {
			s.txWriteWaiters.Add(1)
			s.writeSem <- struct{}{}
			s.txWriteWaiters.Add(-1)
			defer s.handoffOrReleaseWriteLeaderFrom(true)
		}
		s.closeStatFDs()
		var errs []error
		if s.stmts != nil {
			if err := s.stmts.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if s.writeConn != nil {
			_, _ = s.writeConn.ExecContext(context.Background(), "PRAGMA optimize")
			if err := s.writeConn.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if s.readDB != nil && s.readDB != s.db {
			if err := s.readDB.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if s.db != nil {
			if s.writeConn == nil {
				_, _ = s.db.Exec("PRAGMA optimize")
			}
			if err := s.db.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		s.closeErr = errors.Join(errs...)
	})
	return s.closeErr
}

func (s *Store) acquireWriteSem(ctx context.Context) error {
	if ctx == nil {
		s.writeSem <- struct{}{}
		s.writeSemOwned.Store(true)
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.writeSem <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-s.writeSem
			return err
		}
		s.writeSemOwned.Store(true)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Store) tryAcquireWriteSem() bool {
	select {
	case s.writeSem <- struct{}{}:
		s.writeSemOwned.Store(true)
		return true
	default:
		return false
	}
}

func (s *Store) releaseWriteSem() {
	s.writeSemOwned.Store(false)
	<-s.writeSem
}

func (s *Store) DataDir() string {
	return s.dataDir
}

func (s *Store) DB() *sql.DB {
	s.externalGen.Add(1)
	return s.db
}

func (s *Store) readerDB() *sql.DB {
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

func (s *Store) WithWriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return s.withWriteTxExec(ctx, domAll, domAll, false, fn, nil)
}

func (s *Store) withWriteTx(ctx context.Context, domains cacheDomain, fn func(*sql.Tx) error) error {
	return s.withWriteTxExec(ctx, domains, domains, true, fn, nil)
}

func (s *Store) withWriteTxPostCommit(ctx context.Context, domains cacheDomain, fn func(*sql.Tx) error, onCommit func()) error {
	return s.withWriteTxExec(ctx, domains, domains, true, fn, onCommit)
}

func (s *Store) capturePreWriteSHM() ([6]uint64, bool, bool, bool, *dbFileStamp) {
	if s.dbPath == "" {
		return [6]uint64{}, false, false, false, nil
	}
	prevStamp := s.knownStamp.Load()
	preHdr, preValid, preTorn, preMapped := s.readSHMMmapHeader()
	return preHdr, preValid, preTorn, preMapped, prevStamp
}

func (s *Store) tryFastCommitSHM(preHdr [6]uint64, preValid, preTorn, preMapped bool, prevStamp *dbFileStamp) bool {
	if s.dbPath == "" || !preMapped || !preValid || preTorn || prevStamp == nil || !prevStamp.shmHasHdr || preHdr != prevStamp.shmWords {
		return false
	}
	postHdr, postValid, postTorn, postMapped := s.readSHMMmapHeader()
	if !postMapped || !postValid || postTorn {
		return false
	}
	preChange, preSalt := walIndexHeaderChangeAndSalt(preHdr)
	postChange, postSalt := walIndexHeaderChangeAndSalt(postHdr)
	if postSalt != preSalt || postChange != preChange+1 {
		return false
	}
	postStamp := dbFileStamp{
		shmExists: true,
		shmHasHdr: true,
		shmWords:  postHdr,
	}
	s.knownStamp.Store(&postStamp)
	return true
}

func (s *Store) reconcileWriteStamp(committed, fastCommitted bool) {
	if !fastCommitted && s.dbPath != "" {
		var postStamp dbFileStamp
		usedMmap := false
		if hdr, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
			if torn {
				postStamp.shmTorn = true
				usedMmap = true
			} else if valid {
				postStamp = dbFileStamp{
					shmExists: true,
					shmHasHdr: true,
					shmWords:  hdr,
				}
				usedMmap = true
			}
		}
		if !usedMmap {
			s.ensureStatFDsLocked()
			postStamp = s.statDisk()
		}
		prev := s.knownStamp.Load()
		stampChanged := prev == nil || !stampsMatch(prev, &postStamp)
		var curDataVer int64
		var verErr error
		if s.stmts != nil && s.stmts.dataVersion != nil {
			verErr = s.stmts.dataVersion.QueryRowContext(context.Background()).Scan(&curDataVer)
		} else {
			verErr = s.db.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&curDataVer)
		}
		if verErr != nil || curDataVer != s.lastWriteDataVer {
			s.externalGen.Add(1)
			if verErr == nil {
				s.lastWriteDataVer = curDataVer
			}
		} else if !committed && stampChanged {
			s.externalGen.Add(1)
		}
		if postStamp.shmTorn {
			s.externalGen.Add(1)
		} else if stampChanged {
			s.knownStamp.Store(&postStamp)
		}
	}
}

func (s *Store) clearWriteInFlightState() {
	s.localWritingMask.Store(0)
	s.localWriteInFlight.Store(false)
}

func (s *Store) resetTxOverlays() {
	s.txPrunedSessions = false
	for i := range s.txFloorUpdates {
		s.txFloorUpdates[i].key = ""
	}
	s.txFloorUpdates = s.txFloorUpdates[:0]
	for i := range s.txCaseOverlay {
		s.txCaseOverlay[i] = txCaseOverlayEntry{}
	}
	s.txCaseOverlay = s.txCaseOverlay[:0]
}

func (s *Store) publishTxOverlays() {
	if len(s.txFloorUpdates) > 0 {
		extGen := s.externalGen.Load()
		for i := range s.txFloorUpdates {
			upd := &s.txFloorUpdates[i]
			if upd.key == "" || int(upd.kind) >= len(s.timeFloors) {
				continue
			}
			s.timeFloors[upd.kind].set(upd.key, scopedTimeFloor{
				extGen:   extGen,
				microUTC: upd.microUTC,
			})
		}
	}
	if len(s.txCaseOverlay) > 0 && s.readCache != nil {
		extGen := s.externalGen.Load()
		caseEpoch := s.globalCaseEpoch.Load()
		authGen := s.authGen.Load()
		for i := range s.txCaseOverlay {
			entry := &s.txCaseOverlay[i]
			if entry.caseID == "" {
				continue
			}
			s.readCache.caseDetailVer.bump(entry.caseID)
			s.readCache.studentCaseVer.bump(entry.item.ReporterID)
			s.readCache.schoolCaseVer.bump(entry.item.SchoolID)
			if entry.deleted {
				s.readCache.deleteCaseByID(entry.caseID)
			} else {
				newVer := s.readCache.caseDetailVer.get(entry.caseID)
				s.readCache.setCaseByIDDirect(entry.caseID, extGen, caseEpoch, newVer, authGen, entry.item)
			}
		}
	}
	s.resetTxOverlays()
}

func (s *Store) deleteTimeFloor(kind uint8, key string) {
	if key == "" || int(kind) >= len(s.timeFloors) {
		return
	}
	s.timeFloors[kind].delete(key)
}

func (s *Store) resolvedDataDir() string {
	if s == nil {
		return ""
	}
	if s.realDataDir != "" {
		return s.realDataDir
	}
	return s.dataDir
}

func (s *Store) clampWriteFloorMicro(ctx context.Context, kind uint8, key string, wallNow time.Time, queryLatestFn func() (string, error)) (time.Time, error) {
	candidate := wallNow.UTC().Truncate(time.Microsecond)

	for i := len(s.txFloorUpdates) - 1; i >= 0; i-- {
		if s.txFloorUpdates[i].kind == kind && s.txFloorUpdates[i].key == key {
			clamped := clampMicroTime(candidate, s.txFloorUpdates[i].microUTC)
			s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
				kind:     kind,
				key:      key,
				microUTC: clamped.UnixMicro(),
			})
			return clamped, nil
		}
	}

	if s.dbPath != "" && s.writePreNoExt.Load() && int(kind) < len(s.timeFloors) {
		if floor, ok := s.timeFloors[kind].get(key); ok {
			if floor.extGen == s.externalGen.Load() {
				clamped := clampMicroTime(candidate, floor.microUTC)
				s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
					kind:     kind,
					key:      key,
					microUTC: clamped.UnixMicro(),
				})
				return clamped, nil
			}
		}
	}

	latestRaw, err := queryLatestFn()
	if err != nil {
		return time.Time{}, err
	}
	clamped := clampMonotonicTime(candidate, latestRaw)
	s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
		kind:     kind,
		key:      key,
		microUTC: clamped.UnixMicro(),
	})
	return clamped, nil
}

func clampMicroTime(candidateUTC time.Time, latestMicro int64) time.Time {
	candMicro := candidateUTC.UnixMicro()
	if candMicro <= latestMicro {
		return time.UnixMicro(latestMicro + 1).UTC()
	}
	return candidateUTC
}

func (s *Store) findTxCaseOverlay(caseID string) (Case, bool, bool) {
	for i := len(s.txCaseOverlay) - 1; i >= 0; i-- {
		if s.txCaseOverlay[i].caseID == caseID {
			if s.txCaseOverlay[i].deleted {
				return Case{}, false, true
			}
			return s.txCaseOverlay[i].item, true, false
		}
	}
	return Case{}, false, false
}

func (s *Store) recordTxCaseOverlay(item Case) {
	if item.ID == "" {
		return
	}
	s.txCaseOverlay = append(s.txCaseOverlay, txCaseOverlayEntry{
		caseID: item.ID,
		item:   item,
	})
}

func (s *Store) recordTxCaseDeleted(item Case) {
	if item.ID == "" {
		return
	}
	s.txCaseOverlay = append(s.txCaseOverlay, txCaseOverlayEntry{
		caseID:  item.ID,
		deleted: true,
		item:    item,
	})
}

func (s *Store) withWriteTxDomains(ctx context.Context, inFlightMask, bumpMask cacheDomain, fn func(*sql.Tx) error, onCommit func()) error {
	return s.withWriteTxExec(ctx, inFlightMask, bumpMask, true, fn, onCommit)
}

func (s *Store) withWriteTxExec(ctx context.Context, inFlightMask, bumpMask cacheDomain, allowFastCommit bool, fn func(*sql.Tx) error, onCommit func()) error {
	if s.closed.Load() {
		return errors.New("store closed")
	}
	s.txWriteWaiters.Add(1)
	semErr := s.acquireWriteSem(ctx)
	s.txWriteWaiters.Add(-1)
	if semErr != nil {
		if s.tryAcquireWriteSem() {
			s.handoffOrReleaseWriteLeaderFrom(true)
		}
		return semErr
	}
	if s.closed.Load() {
		s.handoffOrReleaseWriteLeaderFrom(true)
		return errors.New("store closed")
	}
	defer s.handoffOrReleaseWriteLeaderFrom(true)

	s.localWriteInFlight.Store(true)
	if inFlightMask != 0 {
		s.localWritingMask.Store(uint32(inFlightMask))
	}
	committed := false
	fastCommitted := false
	reconciled := false
	publishSeqOdd := false
	defer func() {
		if !reconciled && !fastCommitted {
			s.reconcileWriteStamp(committed, false)
		}
		s.clearWriteInFlightState()
		if publishSeqOdd {
			s.commitPublishSeq.Add(1)
		}
	}()

	var tx *sql.Tx
	var err error
	if s.writeConn != nil {
		tx, err = s.writeConn.BeginTx(ctx, nil)
	} else {
		tx, err = s.db.BeginTx(ctx, nil)
	}
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	preHdr, preValid, preTorn, preMapped, prevStamp := s.capturePreWriteSHM()

	if err := fn(tx); err != nil {
		if errors.Is(err, errNoOpTx) {
			_ = tx.Rollback()
			if onCommit != nil {
				onCommit()
			}
			return nil
		}
		return err
	}

	s.commitPublishSeq.Add(1)
	publishSeqOdd = true
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	if allowFastCommit && bumpMask != 0 {
		fastCommitted = s.tryFastCommitSHM(preHdr, preValid, preTorn, preMapped, prevStamp)
	}
	if !fastCommitted {
		s.reconcileWriteStamp(true, false)
		reconciled = true
	}
	s.bumpDomains(bumpMask)
	if !allowFastCommit {
		s.bumpAllGlobalEpochs(bumpMask)
		s.pushSubMutationSeq.Add(1)
		s.pushSubHydratedExt.Store(0)
		for i := range s.timeFloors {
			s.timeFloors[i].clear()
		}
	}
	if onCommit != nil {
		onCommit()
	}
	s.clearWriteInFlightState()
	s.commitPublishSeq.Add(1)
	publishSeqOdd = false
	return nil
}

func (s *Store) withWriteConn(ctx context.Context, domains cacheDomain, fn func(context.Context, *sql.Conn) error) error {
	return s.withWriteConnDomains(ctx, domains, domains, fn, nil)
}

func (s *Store) withWriteConnPostCommit(ctx context.Context, domains cacheDomain, fn func(context.Context, *sql.Conn) error, onCommit func()) error {
	return s.withWriteConnDomains(ctx, domains, domains, fn, onCommit)
}

func (s *Store) execBeginImmediate(ctx context.Context) error {
	if s.stmts != nil && s.stmts.rawBeginImmediate != nil {
		return s.stmts.rawBeginImmediate.execNoArgs(ctx)
	}
	_, err := s.stmts.beginImmediate.ExecContext(ctx)
	return err
}

func (s *Store) execCommitTx(ctx context.Context) error {
	if s.stmts != nil && s.stmts.rawCommitTx != nil {
		return s.stmts.rawCommitTx.execNoArgs(ctx)
	}
	_, err := s.stmts.commitTx.ExecContext(ctx)
	return err
}

func (s *Store) execRollbackTx() {
	if s.stmts != nil && s.stmts.rawRollbackTx != nil {
		_ = s.stmts.rawRollbackTx.execNoArgs(context.Background())
		return
	}
	_, _ = s.stmts.rollbackTx.ExecContext(context.Background())
}

func (s *Store) execBatchSavepoint(ctx context.Context) error {
	if s.stmts != nil && s.stmts.rawSavepoint != nil {
		return s.stmts.rawSavepoint.execNoArgs(ctx)
	}
	_, err := s.writeConn.ExecContext(ctx, `SAVEPOINT keben_batch`)
	return err
}

func (s *Store) execBatchReleaseSavepoint() error {
	if s.stmts != nil && s.stmts.rawReleaseSavepoint != nil {
		return s.stmts.rawReleaseSavepoint.execNoArgs(context.Background())
	}
	_, err := s.writeConn.ExecContext(context.Background(), `RELEASE SAVEPOINT keben_batch`)
	return err
}

func (s *Store) execBatchRollbackSavepoint() {
	if s.stmts != nil && s.stmts.rawRollbackSavepoint != nil {
		_ = s.stmts.rawRollbackSavepoint.execNoArgs(context.Background())
		_ = s.stmts.rawReleaseSavepoint.execNoArgs(context.Background())
		return
	}
	_, _ = s.writeConn.ExecContext(context.Background(), `ROLLBACK TO SAVEPOINT keben_batch`)
	_, _ = s.writeConn.ExecContext(context.Background(), `RELEASE SAVEPOINT keben_batch`)
}

func (s *Store) runWriteConnCallbackSafely(execCtx context.Context, conn *sql.Conn, fn func(context.Context, *sql.Conn) error) (err error, panicVal any) {
	defer func() {
		if recovered := recover(); recovered != nil {
			panicVal = recovered
		}
	}()
	return fn(execCtx, conn), nil
}

var ErrWriteBatchAborted = errors.New("store: write batch aborted")

func leaderCanClaimFollowers(ctx context.Context) bool {
	if ctx == nil {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < minLeaderBatchClaimHeadroom {
		return false
	}
	return true
}

func isWriteInterrupted(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	var coder interface{ Code() int }
	return errors.As(err, &coder) && coder.Code()&0xff == 9
}

func (s *Store) handoffOrReleaseWriteLeader() {
	s.handoffOrReleaseWriteLeaderFrom(false)
}

func (s *Store) handoffOrReleaseWriteLeaderFrom(fromTx bool) {
	var nextLeader *writeBatchItem
	var wakeAll []*writeBatchItem
	yieldedToTx := false

	s.writeBatchMu.Lock()
	if s.closed.Load() {
		s.writeBatchLeader = false
		for _, pending := range s.writeBatchQueue {
			if pending.aborted {
				continue
			}
			pending.claimed = true
			pending.retryLeader = true
			wakeAll = append(wakeAll, pending)
		}
		s.writeBatchQueue = nil
		s.releaseWriteSem()
	} else if !fromTx && s.txWriteWaiters.Load() > 0 {
		s.writeBatchLeader = false
		yieldedToTx = true
		s.releaseWriteSem()
	} else {
		nextIdx := -1
		for i, pending := range s.writeBatchQueue {
			if pending.aborted {
				continue
			}
			if pending.ctx != nil && pending.ctx.Err() != nil {
				pending.aborted = true
				pending.claimed = true
				pending.err = pending.ctx.Err()
				wakeAll = append(wakeAll, pending)
				continue
			}
			nextIdx = i
			break
		}
		if nextIdx >= 0 {
			nextLeader = s.writeBatchQueue[nextIdx]
			nextLeader.claimed = true
			nextLeader.handedLeader = true
			s.writeBatchLeader = true
			rem := len(s.writeBatchQueue) - (nextIdx + 1)
			if rem > 0 {
				copy(s.writeBatchQueue, s.writeBatchQueue[nextIdx+1:])
			}
			for j := rem; j < len(s.writeBatchQueue); j++ {
				s.writeBatchQueue[j] = nil
			}
			s.writeBatchQueue = s.writeBatchQueue[:rem]
		} else {
			s.writeBatchLeader = false
			for j := range s.writeBatchQueue {
				s.writeBatchQueue[j] = nil
			}
			s.writeBatchQueue = s.writeBatchQueue[:0]
			s.releaseWriteSem()
		}
	}
	s.writeBatchMu.Unlock()

	if yieldedToTx && s.txWriteWaiters.Load() == 0 {
		if s.tryAcquireWriteSem() {
			s.handoffOrReleaseWriteLeaderFrom(true)
		}
	}
	for _, pending := range wakeAll {
		close(pending.done)
	}
	if nextLeader != nil {
		close(nextLeader.done)
	}
}

func (s *Store) withWriteConnDomains(ctx context.Context, inFlightMask, bumpMask cacheDomain, fn func(context.Context, *sql.Conn) error, onCommit func()) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.closed.Load() {
			return errors.New("store closed")
		}

		if s.tryAcquireWriteSem() {
			if s.closed.Load() {
				s.handoffOrReleaseWriteLeaderFrom(true)
				return errors.New("store closed")
			}
			return s.runLeaderWriteBatch(ctx, inFlightMask, bumpMask, fn, onCommit, false)
		}

		s.writeBatchMu.Lock()
		if s.closed.Load() {
			s.writeBatchMu.Unlock()
			return errors.New("store closed")
		}
		if !s.writeBatchLeader && s.tryAcquireWriteSem() {
			s.writeBatchLeader = true
			s.writeBatchMu.Unlock()
			if s.closed.Load() {
				s.handoffOrReleaseWriteLeaderFrom(true)
				return errors.New("store closed")
			}
			return s.runLeaderWriteBatch(ctx, inFlightMask, bumpMask, fn, onCommit, true)
		}
		if !s.writeBatchLeader && !s.writeSemOwned.Load() {
			s.writeBatchMu.Unlock()
			s.txWriteWaiters.Add(1)
			semErr := s.acquireWriteSem(ctx)
			s.txWriteWaiters.Add(-1)
			if semErr != nil {
				if s.tryAcquireWriteSem() {
					s.handoffOrReleaseWriteLeaderFrom(true)
				}
				return semErr
			}
			if s.closed.Load() {
				s.handoffOrReleaseWriteLeaderFrom(true)
				return errors.New("store closed")
			}
			return s.runLeaderWriteBatch(ctx, inFlightMask, bumpMask, fn, onCommit, false)
		}
		item := &writeBatchItem{
			ctx:          ctx,
			inFlightMask: inFlightMask,
			bumpMask:     bumpMask,
			fn:           fn,
			onCommit:     onCommit,
			done:         make(chan struct{}),
		}
		s.writeBatchQueue = append(s.writeBatchQueue, item)
		s.writeBatchMu.Unlock()

		select {
		case <-item.done:
			if item.handedLeader {
				if err := ctx.Err(); err != nil {
					s.handoffOrReleaseWriteLeaderFrom(true)
					return err
				}
				if s.closed.Load() {
					s.handoffOrReleaseWriteLeaderFrom(true)
					return errors.New("store closed")
				}
				return s.runLeaderWriteBatch(ctx, inFlightMask, bumpMask, fn, onCommit, true)
			}
			if item.retryLeader {
				continue
			}
			if item.panicVal != nil {
				panic(item.panicVal)
			}
			return item.err
		case <-ctx.Done():
			s.writeBatchMu.Lock()
			claimed := item.claimed
			if !claimed {
				item.aborted = true
			}
			s.writeBatchMu.Unlock()
			if !claimed {
				return ctx.Err()
			}
			<-item.done
			if item.handedLeader {
				s.handoffOrReleaseWriteLeaderFrom(true)
				return ctx.Err()
			}
			if item.retryLeader {
				return ctx.Err()
			}
			if item.panicVal != nil {
				panic(item.panicVal)
			}
			return item.err
		}
	}
}

func (s *Store) runLeaderWriteBatch(ctx context.Context, inFlightMask, bumpMask cacheDomain, fn func(context.Context, *sql.Conn) error, onCommit func(), alreadyLeader bool) (retErr error) {
	if !alreadyLeader {
		s.writeBatchMu.Lock()
		s.writeBatchLeader = true
		s.writeBatchMu.Unlock()
	}

	s.localWriteInFlight.Store(true)
	combinedInFlight := inFlightMask
	if combinedInFlight != 0 {
		s.localWritingMask.Store(uint32(combinedInFlight))
	}

	committed := false
	fastCommitted := false
	reconciled := false
	publishSeqOdd := false
	txOpen := false
	var batch []*writeBatchItem

	defer func() {
		if txOpen {
			s.execRollbackTx()
		}
		s.resetTxOverlays()
		s.writePreNoExt.Store(false)
		if !reconciled && !fastCommitted {
			s.reconcileWriteStamp(committed, false)
		}
		s.clearWriteInFlightState()
		if publishSeqOdd {
			s.commitPublishSeq.Add(1)
		}

		s.handoffOrReleaseWriteLeader()

		if !committed {
			failErr := error(ErrWriteBatchAborted)
			if retErr != nil && !errors.Is(retErr, context.Canceled) && !errors.Is(retErr, context.DeadlineExceeded) {
				if errors.Is(retErr, ErrWriteBatchAborted) {
					failErr = retErr
				} else {
					failErr = fmt.Errorf("%w: %w", ErrWriteBatchAborted, retErr)
				}
			}
			for _, follower := range batch {
				if follower.claimed && follower.err == nil && follower.panicVal == nil {
					if follower.ctx != nil && follower.ctx.Err() != nil {
						follower.err = follower.ctx.Err()
					} else {
						follower.err = failErr
					}
				}
			}
		}
		for _, follower := range batch {
			close(follower.done)
		}
	}()

	if err := s.execBeginImmediate(ctx); err != nil {
		if ctx.Err() != nil {
			s.execRollbackTx()
		}
		return err
	}
	txOpen = true

	preHdr, preValid, preTorn, preMapped, prevStamp := s.capturePreWriteSHM()
	noExt := s.dbPath != "" && preMapped && preValid && !preTorn && prevStamp != nil && prevStamp.shmHasHdr && preHdr == prevStamp.shmWords
	s.writePreNoExt.Store(noExt)

	if err := fn(ctx, s.writeConn); err != nil {
		if errors.Is(err, errNoOpTx) {
			txOpen = false
			s.execRollbackTx()
			if noExt {
				postHdr, postValid, postTorn, postMapped := s.readSHMMmapHeader()
				if postMapped && postValid && !postTorn && postHdr == preHdr {
					reconciled = true
				}
			}
			if onCommit != nil {
				onCommit()
			}
			return nil
		}
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	totalBumpMask := bumpMask

	if !s.closed.Load() && leaderCanClaimFollowers(ctx) {
		s.writeBatchMu.Lock()
		if len(s.writeBatchQueue) > 0 {
			remaining := maxWriteBatchSize - 1
			keptIdx := 0
			for i := 0; i < len(s.writeBatchQueue); i++ {
				item := s.writeBatchQueue[i]
				if item.aborted {
					continue
				}
				if item.ctx != nil && item.ctx.Err() != nil {
					item.aborted = true
					item.err = item.ctx.Err()
					batch = append(batch, item)
					continue
				}
				if remaining > 0 {
					item.claimed = true
					batch = append(batch, item)
					remaining--
					continue
				}
				s.writeBatchQueue[keptIdx] = item
				keptIdx++
			}
			if keptIdx == 0 {
				s.writeBatchQueue = s.writeBatchQueue[:0]
			} else {
				for j := keptIdx; j < len(s.writeBatchQueue); j++ {
					s.writeBatchQueue[j] = nil
				}
				s.writeBatchQueue = s.writeBatchQueue[:keptIdx]
			}
		}
		s.writeBatchMu.Unlock()
	}

	hasMutatingSucceededFollower := false
	for _, item := range batch {
		if !item.claimed {
			continue
		}
		if item.ctx != nil && item.ctx.Err() != nil {
			item.err = item.ctx.Err()
			continue
		}
		if item.inFlightMask != 0 {
			combinedInFlight |= item.inFlightMask
			s.localWritingMask.Store(uint32(combinedInFlight))
		}
		followerExecCtx := context.Background()
		if item.ctx != nil {
			followerExecCtx = context.WithoutCancel(item.ctx)
		}
		if spErr := s.execBatchSavepoint(context.WithoutCancel(ctx)); spErr != nil {
			item.err = spErr
			continue
		}
		prevFloorLen := len(s.txFloorUpdates)
		prevCaseLen := len(s.txCaseOverlay)
		prevPrunedSessions := s.txPrunedSessions

		cbErr, panicVal := s.runWriteConnCallbackSafely(followerExecCtx, s.writeConn, item.fn)
		if panicVal != nil {
			s.txFloorUpdates = s.txFloorUpdates[:prevFloorLen]
			s.txCaseOverlay = s.txCaseOverlay[:prevCaseLen]
			s.txPrunedSessions = prevPrunedSessions
			s.execBatchRollbackSavepoint()
			item.panicVal = panicVal
			continue
		}
		if cbErr != nil {
			if !errors.Is(cbErr, errNoOpTx) && isWriteInterrupted(followerExecCtx, cbErr) {
				item.err = cbErr
				return fmt.Errorf("%w: follower write interrupted: %w", ErrWriteBatchAborted, cbErr)
			}
			s.txFloorUpdates = s.txFloorUpdates[:prevFloorLen]
			s.txCaseOverlay = s.txCaseOverlay[:prevCaseLen]
			s.txPrunedSessions = prevPrunedSessions
			s.execBatchRollbackSavepoint()
			if !errors.Is(cbErr, errNoOpTx) {
				item.err = cbErr
			}
			continue
		}
		if relErr := s.execBatchReleaseSavepoint(); relErr != nil {
			item.err = relErr
			return fmt.Errorf("%w: release savepoint: %w", ErrWriteBatchAborted, relErr)
		}
		hasMutatingSucceededFollower = true
		totalBumpMask |= item.bumpMask
	}

	if !hasMutatingSucceededFollower {
		if err := ctx.Err(); err != nil {
			return err
		}
	}

	s.commitPublishSeq.Add(1)
	publishSeqOdd = true
	if err := s.execCommitTx(context.WithoutCancel(ctx)); err != nil {
		for _, item := range batch {
			if item.claimed && item.err == nil && item.panicVal == nil {
				item.err = err
			}
		}
		return err
	}
	txOpen = false
	committed = true

	fastCommitted = s.tryFastCommitSHM(preHdr, preValid, preTorn, preMapped, prevStamp)
	if !fastCommitted {
		s.reconcileWriteStamp(true, false)
		reconciled = true
	}
	s.bumpDomains(totalBumpMask)
	s.publishTxOverlays()
	if onCommit != nil {
		onCommit()
	}
	for _, item := range batch {
		if item.claimed && item.err == nil && item.panicVal == nil && item.onCommit != nil {
			item.onCommit()
		}
	}
	s.clearWriteInFlightState()
	s.commitPublishSeq.Add(1)
	publishSeqOdd = false
	return nil
}

func (s *Store) ensurePerformanceIndexes(ctx context.Context) error {
	if s.performanceIndexesReady(ctx) {
		return nil
	}
	return s.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for _, idx := range runtimePerformanceIndexes {
			if _, err := tx.ExecContext(ctx, idx.ddl); err != nil {
				return fmt.Errorf("create index %s: %w", idx.name, err)
			}
		}
		for _, obsoleteName := range obsoletePerformanceIndexes {
			if _, err := tx.ExecContext(ctx, `DROP INDEX IF EXISTS `+obsoleteName); err != nil {
				return fmt.Errorf("drop obsolete index %s: %w", obsoleteName, err)
			}
		}
		_, _ = tx.ExecContext(ctx, "PRAGMA optimize")
		return nil
	})
}

func (s *Store) performanceIndexesReady(ctx context.Context) bool {
	if len(runtimePerformanceIndexes) > 0 {
		placeholders := make([]string, len(runtimePerformanceIndexes))
		args := make([]any, len(runtimePerformanceIndexes))
		for i, idx := range runtimePerformanceIndexes {
			placeholders[i] = "?"
			args[i] = idx.name
		}
		var existingCount int
		err := s.readerDB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name IN (`+strings.Join(placeholders, ",")+`)`,
			args...,
		).Scan(&existingCount)
		if err != nil || existingCount != len(runtimePerformanceIndexes) {
			return false
		}
	}
	if len(obsoletePerformanceIndexes) > 0 {
		placeholders := make([]string, len(obsoletePerformanceIndexes))
		args := make([]any, len(obsoletePerformanceIndexes))
		for i, name := range obsoletePerformanceIndexes {
			placeholders[i] = "?"
			args[i] = name
		}
		var obsoleteCount int
		err := s.readerDB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name IN (`+strings.Join(placeholders, ",")+`)`,
			args...,
		).Scan(&obsoleteCount)
		if err != nil || obsoleteCount != 0 {
			return false
		}
	}
	return true
}

func (s *Store) runMigrations(ctx context.Context) error {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return err
	}

	var versions []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			versions = append(versions, entry.Name())
		}
	}
	slices.Sort(versions)

	if s.allMigrationsApplied(ctx, versions) {
		return nil
	}

	if err := s.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			CREATE TABLE IF NOT EXISTS schema_migrations (
				version TEXT PRIMARY KEY,
				applied_at TEXT NOT NULL
			)
		`)
		return err
	}); err != nil {
		return err
	}

	for _, version := range versions {
		sqlBytes, err := migrationFS.ReadFile(path.Join("migrations", version))
		if err != nil {
			return err
		}

		if err := s.WithWriteTx(ctx, func(tx *sql.Tx) error {
			var existing int
			err := tx.QueryRowContext(ctx, "SELECT 1 FROM schema_migrations WHERE version = ?", version).Scan(&existing)
			if err == nil {
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}

			if _, err := tx.ExecContext(ctx, string(sqlBytes)); err != nil {
				return fmt.Errorf("apply migration %s: %w", version, err)
			}
			_, err = tx.ExecContext(
				ctx,
				"INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)",
				version,
				FormatTime(time.Now()),
			)
			return err
		}); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) allMigrationsApplied(ctx context.Context, versions []string) bool {
	if len(versions) == 0 {
		return true
	}
	var tableExists int
	if err := s.readerDB().QueryRowContext(
		ctx,
		"SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'",
	).Scan(&tableExists); err != nil {
		return false
	}

	rows, err := s.readerDB().QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return false
	}
	defer rows.Close()

	applied := make(map[string]struct{}, len(versions))
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return false
		}
		applied[version] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return false
	}
	for _, version := range versions {
		if _, ok := applied[version]; !ok {
			return false
		}
	}
	return true
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	var encoded [sha256.Size * 2]byte
	hex.Encode(encoded[:], sum[:])
	return string(encoded[:])
}

func NewID(prefix string) (string, error) {
	var rawBuf [16]byte
	if _, err := rand.Read(rawBuf[:]); err != nil {
		return "", err
	}
	cleanPrefix := strings.TrimSuffix(strings.TrimSpace(prefix), "_")
	if cleanPrefix == "" {
		var hexBuf [32]byte
		hex.Encode(hexBuf[:], rawBuf[:])
		return string(hexBuf[:]), nil
	}
	if len(cleanPrefix) <= 30 {
		var fullBuf [64]byte
		n := copy(fullBuf[:], cleanPrefix)
		fullBuf[n] = '_'
		hex.Encode(fullBuf[n+1:n+33], rawBuf[:])
		return string(fullBuf[:n+33]), nil
	}
	var hexBuf [32]byte
	hex.Encode(hexBuf[:], rawBuf[:])
	return cleanPrefix + "_" + string(hexBuf[:]), nil
}

func (s *Store) ensureFriendCodes(ctx context.Context) error {
	var missing int
	err := s.db.QueryRowContext(
		ctx,
		`SELECT 1 FROM users WHERE friend_code IS NULL OR trim(friend_code) = '' LIMIT 1`,
	).Scan(&missing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	return s.WithWriteTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, COALESCE(anon_code, '') FROM users WHERE friend_code IS NULL OR trim(friend_code) = '' ORDER BY id ASC`,
		)
		if err != nil {
			return err
		}

		type pendingUser struct {
			id       string
			anonCode string
		}
		var pending []pendingUser
		for rows.Next() {
			var item pendingUser
			if err := rows.Scan(&item.id, &item.anonCode); err != nil {
				_ = rows.Close()
				return err
			}
			pending = append(pending, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}

		for _, item := range pending {
			friendCode, err := allocateUniqueFriendCodeTx(ctx, tx, item.anonCode)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE users SET friend_code = ? WHERE id = ?`,
				friendCode,
				item.id,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

func NewAnonCode() (string, error) {
	return randomBase32Code(anonCodePrefix, anonCodeLength)
}

func NewFriendCode() (string, error) {
	return randomBase32Code(friendCodePrefix, friendCodeLength)
}

func randomBase32Code(prefix string, length int) (string, error) {
	if length < 0 {
		return "", fmt.Errorf("invalid random code length: %d", length)
	}
	entropy := make([]byte, length)
	if _, err := rand.Read(entropy); err != nil {
		return "", err
	}
	var builder strings.Builder
	builder.Grow(len(prefix) + length)
	builder.WriteString(prefix)
	for _, rawByte := range entropy {
		builder.WriteByte(anonAlphabet[rawByte&31])
	}
	return builder.String(), nil
}

func FormatTime(ts time.Time) string {
	var buf [32]byte
	return string(ts.UTC().AppendFormat(buf[:0], timeLayout))
}

func clampMonotonicTime(now time.Time, latestRaw string) time.Time {
	candidate := now.UTC().Truncate(time.Microsecond)
	if latestRaw == "" {
		return candidate
	}
	latest, err := ParseTime(latestRaw)
	if err != nil {
		return candidate
	}
	latest = latest.UTC().Truncate(time.Microsecond)
	if !candidate.After(latest) {
		candidate = latest.Add(time.Microsecond)
	}
	if (strings.HasSuffix(latestRaw, "Z") || strings.HasSuffix(latestRaw, "z")) && FormatTime(candidate) <= latestRaw {
		candidate = latest.Add(time.Second)
	}
	return candidate
}

func ParseTime(raw string) (time.Time, error) {
	if parsed, ok := parseMicroUTCISO(raw); ok {
		return parsed, nil
	}
	if strings.HasSuffix(raw, "z") {
		raw = raw[:len(raw)-1] + "Z"
		if parsed, ok := parseMicroUTCISO(raw); ok {
			return parsed, nil
		}
	}
	if parsed, err := time.Parse(timeLayout, raw); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

func parseMicroUTCISO(raw string) (time.Time, bool) {
	if len(raw) != 27 || raw[4] != '-' || raw[7] != '-' || raw[10] != 'T' ||
		raw[13] != ':' || raw[16] != ':' || raw[19] != '.' || raw[26] != 'Z' {
		return time.Time{}, false
	}
	year, ok1 := parseFourDigits(raw, 0)
	month, ok2 := parseTwoDigits(raw, 5)
	day, ok3 := parseTwoDigits(raw, 8)
	hour, ok4 := parseTwoDigits(raw, 11)
	minute, ok5 := parseTwoDigits(raw, 14)
	sec, ok6 := parseTwoDigits(raw, 17)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return time.Time{}, false
	}
	if month < 1 || month > 12 || day < 1 || day > daysInCalendarMonth(year, month) ||
		hour > 23 || minute > 59 || sec > 59 {
		return time.Time{}, false
	}
	micro := 0
	for idx := 20; idx < 26; idx++ {
		ch := raw[idx]
		if ch < '0' || ch > '9' {
			return time.Time{}, false
		}
		micro = micro*10 + int(ch-'0')
	}
	return time.Date(year, time.Month(month), day, hour, minute, sec, micro*1000, time.UTC), true
}

func NormalizeUsername(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
}

func randomHex(numBytes int) (string, error) {
	if numBytes <= 32 {
		var rawBuf [32]byte
		var hexBuf [64]byte
		if _, err := rand.Read(rawBuf[:numBytes]); err != nil {
			return "", err
		}
		hex.Encode(hexBuf[:numBytes*2], rawBuf[:numBytes])
		return string(hexBuf[:numBytes*2]), nil
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
