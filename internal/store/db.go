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
	"testing"
	"time"

	sqlite "modernc.org/sqlite"
)

const (
	timeLayout                      = "2006-01-02T15:04:05.000000Z"
	anonAlphabet                    = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	anonCodePrefix                  = "KB-"
	anonCodeLength                  = 8
	friendCodePrefix                = "FR-"
	friendCodeLength                = 8
	sessionTTL                      = 30 * 24 * time.Hour
	sessionPruneInterval            = time.Hour
	sessionPruneMaintenanceInterval = 50 * time.Minute
	sessionPruneGrace               = time.Hour
	sqliteMmapBytes                 = 64 << 20
	sqliteJournalLimit              = 64 << 20
	maxWriteBatchSize               = 32
	minLeaderBatchClaimHeadroom     = 50 * time.Millisecond
	maxTimeFloorEntriesPerKind      = 4096
	passcodeLockStripeCount         = 1024
	evidenceReconcileInterval       = 15 * time.Minute
	evidenceOrphanMinAge            = 10 * time.Minute
	viewCaseAuditPruneInterval      = time.Hour
	viewCaseAuditRetention          = 30 * 24 * time.Hour
	viewCaseAuditPruneBatch         = 500
	viewCaseAuditPruneMaxBatches    = 20
	viewCaseAuditPruneYield         = 50 * time.Millisecond
	sqliteOptimizeInterval          = 6 * time.Hour
	walCheckpointInterval           = 45 * time.Second
	walPassiveCheckpointThreshold   = 8 << 20
	walTruncateCheckpointThreshold  = 48 << 20
)

var (
	testReaderConns       int
	fastTemplateDBEnabled atomic.Bool
	testTemplateDBOnce    sync.Once
	testTemplateDBBytes   []byte
	testTemplateDBErr     error
)

func EnableFastTemplateDBForTesting() {
	if !testing.Testing() {
		panic("store: EnableFastTemplateDBForTesting called outside tests")
	}
	fastTemplateDBEnabled.Store(true)
}

func loadTestTemplateDBBytes() ([]byte, error) {
	testTemplateDBOnce.Do(func() {
		templateDir, err := os.MkdirTemp("", "keben-template-db-*")
		if err != nil {
			testTemplateDBErr = fmt.Errorf("create template db dir: %w", err)
			return
		}
		defer os.RemoveAll(templateDir)

		templateStore, err := newStoreWithOptions(templateDir, false, false)
		if err != nil {
			testTemplateDBErr = fmt.Errorf("init template db: %w", err)
			return
		}
		if templateStore.writeConn != nil {
			_, _ = templateStore.writeConn.ExecContext(context.Background(), "PRAGMA wal_checkpoint(TRUNCATE)")
		}
		if err := templateStore.Close(); err != nil {
			testTemplateDBErr = fmt.Errorf("close template db: %w", err)
			return
		}
		raw, err := os.ReadFile(filepath.Join(templateDir, "keben.db"))
		if err != nil {
			testTemplateDBErr = fmt.Errorf("read template db: %w", err)
			return
		}
		testTemplateDBBytes = raw
	})
	return testTemplateDBBytes, testTemplateDBErr
}

func seedTemplateDBIfEmpty(dataDir, dbPath string) error {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return nil
	}
	raw, err := loadTestTemplateDBBytes()
	if err != nil {
		return err
	}
	if err := os.WriteFile(dbPath, raw, 0o600); err != nil {
		return fmt.Errorf("seed template db: %w", err)
	}
	return nil
}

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
		for k, existing := range m.entries {
			if existing.extGen != floor.extGen {
				delete(m.entries, k)
			}
		}
		if len(m.entries) >= maxTimeFloorEntriesPerKind {
			toEvict := max(1, maxTimeFloorEntriesPerKind/4)
			for k := range m.entries {
				delete(m.entries, k)
				toEvict--
				if toEvict == 0 {
					break
				}
			}
		}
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
	ctx               context.Context
	inFlightMask      cacheDomain
	bumpMask          cacheDomain
	fn                func(context.Context, *sql.Conn) error
	onCommit          func()
	done              chan struct{}
	claimed           bool
	aborted           bool
	noOp              bool
	ranDirty          bool
	keepErrOnRollback bool
	retryLeader       bool
	handedLeader      bool
	err               error
	recovered         any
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
	{
		name: "idx_audit_logs_view_case_created",
		ddl: `CREATE INDEX IF NOT EXISTS idx_audit_logs_view_case_created
			ON audit_logs(created_at, id) WHERE action = 'view_case'`,
	},
	{
		name: "idx_web_push_subs_session_token_hash_user",
		ddl: `CREATE INDEX IF NOT EXISTS idx_web_push_subs_session_token_hash_user
			ON web_push_subscriptions(session_token_hash, user_id) WHERE session_token_hash != ''`,
	},
	{
		name: "idx_case_messages_student_case_created_id",
		ddl: `CREATE INDEX IF NOT EXISTS idx_case_messages_student_case_created_id
			ON case_messages(case_id, created_at DESC, id DESC) WHERE sender_role = 'student'`,
	},
	{
		name: "idx_case_attachments_stored_case_id",
		ddl: `CREATE INDEX IF NOT EXISTS idx_case_attachments_stored_case_id
			ON case_attachments(case_id, id, file_path) WHERE file_path IS NOT NULL AND file_path != ''`,
	},
	{
		name: "idx_friend_messages_sender_active_created",
		ddl: `CREATE INDEX IF NOT EXISTS idx_friend_messages_sender_active_created
			ON friend_messages(friendship_id, sender_id, created_at DESC, id DESC) WHERE recalled_at = ''`,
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
	"idx_audit_logs_target",
	"idx_case_messages_student_recent",
	"idx_case_messages_student_case",
	"idx_web_push_subs_session_token_hash",
}

type Store struct {
	db                     *sql.DB
	writeConn              *sql.Conn
	readDB                 *sql.DB
	readSnapPool           *readSnapshotPool
	stmts                  *preparedStatements
	dataDir                string
	realDataDir            string
	dbPath                 string
	walPath                string
	shmPath                string
	statFDMu               sync.RWMutex
	dbFD                   int
	walFD                  int
	shmFD                  int
	statFDsClosed          bool
	closeOnce              sync.Once
	closeErr               error
	writeSem               chan struct{}
	bcryptSem              chan struct{}
	lastSessionPrune       atomic.Int64
	lastWriteDataVer       int64
	bcryptCostOverride     int
	shmCoarseClockAcquired bool
	shmInodeVerifyMu       sync.Mutex
	evidenceDirMu          sync.Mutex
	activeStageFiles       map[string]int
	maintenanceCancel      context.CancelFunc
	maintenanceWG          sync.WaitGroup
	lastFallbackStatNano   atomic.Int64
	readCache              *storeReadCache

	closed                   atomic.Bool
	writeSawNoExternalChange atomic.Bool
	txWriteWaiters           atomic.Int32
	writeSemOwned            atomic.Bool

	writeBatchMu      sync.Mutex
	writeBatchLeader  bool
	writeBatchQueue   []*writeBatchItem
	writeBatchBacking []*writeBatchItem
	txPrunedSessions  bool
	txWroteAudit      bool
	txFloorUpdates    []writeTimeFloorUpdate
	txCaseOverlay     []txCaseOverlayEntry
	timeFloors        [timeFloorKindsCount]boundedTimeFloorMap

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
	shmStampBase       atomic.Pointer[dbFileStamp]
	_                  [56]byte
	shmStamp           atomicSHMStamp
	_                  [64]byte
	shmMapping         atomic.Pointer[shmMapping]
	_                  [56]byte
	lastSHMInodeTick   atomic.Uint64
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
	auditGen           atomic.Uint64
	_                  [56]byte
}

func New(dataDir string) (*Store, error) {
	return newStoreWithOptions(dataDir, true, true)
}

func NewForCLI(dataDir string) (*Store, error) {
	return newStoreWithOptions(dataDir, false, true)
}

func newStoreWithOptions(dataDir string, cleanupOrphanedStages, allowTemplate bool) (*Store, error) {
	var writeDSN string
	var readDSN string
	var readSnapDSN string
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
		if allowTemplate && fastTemplateDBEnabled.Load() {
			if err := seedTemplateDBIfEmpty(dataDir, dbPath); err != nil {
				return nil, err
			}
		}
		uriPath := filepath.ToSlash(dbPath)
		if !strings.HasPrefix(uriPath, "/") {
			uriPath = "/" + uriPath
		}
		walAutoCheckpoint := 4000
		if cleanupOrphanedStages {
			walAutoCheckpoint = 10000
		}
		writeURI := url.URL{
			Scheme: "file",
			Path:   uriPath,
			RawQuery: fmt.Sprintf(
				"_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)&_pragma=mmap_size(%d)&_pragma=wal_autocheckpoint(%d)&_pragma=journal_size_limit(%d)&_txlock=immediate",
				sqliteMmapBytes,
				walAutoCheckpoint,
				sqliteJournalLimit,
			),
		}
		readURI := url.URL{
			Scheme: "file",
			Path:   uriPath,
			RawQuery: fmt.Sprintf(
				"_pragma=busy_timeout(5000)&_pragma=query_only(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-3000)&_pragma=mmap_size(%d)",
				sqliteMmapBytes,
			),
		}
		readSnapURI := url.URL{
			Scheme: "file",
			Path:   uriPath,
			RawQuery: fmt.Sprintf(
				"_pragma=busy_timeout(5000)&_pragma=query_only(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-2000)&_pragma=mmap_size(%d)",
				sqliteMmapBytes,
			),
		}
		writeDSN = writeURI.String()
		readDSN = readURI.String()
		readSnapDSN = readSnapURI.String()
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
	store.readCache = newStoreReadCache()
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
		readerConns := max(2, min(runtime.GOMAXPROCS(0), 6))
		if testReaderConns > 0 {
			readerConns = testReaderConns
		}
		openedReadDB.SetMaxOpenConns(readerConns)
		openedReadDB.SetMaxIdleConns(min(4, readerConns))
		openedReadDB.SetConnMaxLifetime(0)
		openedReadDB.SetConnMaxIdleTime(5 * time.Minute)
		if pingErr := openedReadDB.PingContext(ctx); pingErr != nil {
			_ = openedReadDB.Close()
			_ = store.Close()
			return nil, fmt.Errorf("ping sqlite read pool: %w", pingErr)
		}
		warmReadDBPool(ctx, openedReadDB, min(2, readerConns))
		store.readDB = openedReadDB

		snapPool, snapErr := newReadSnapshotPool(readSnapDSN, max(2, min(readerConns, 4)))
		if snapErr != nil {
			_ = store.Close()
			return nil, fmt.Errorf("open sqlite read snapshot pool: %w", snapErr)
		}
		store.readSnapPool = snapPool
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
	if dataDir != "" {
		store.db.SetMaxIdleConns(0)
	}

	stmts, err := prepareStoreStatements(ctx, store.readDB, store.writeConn)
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
			store.storeKnownStamp(&initialStamp)
			if !platformSupportsSHMMmap {
				store.lastFallbackStatNano.Store(time.Now().UnixNano())
			}
		}
		var dataVer int64
		if err := store.stmts.dataVersion.QueryRowContext(ctx).Scan(&dataVer); err == nil {
			store.lastWriteDataVer = dataVer
		}
	}

	store.hydratePushSubCounts(ctx)
	if cleanupOrphanedStages && dataDir != "" {
		_ = store.ReconcileOrphanedEvidence(ctx, 0)
	}
	if platformSupportsSHMMmap && dataDir != "" {
		acquireSHMCoarseClock()
		store.shmCoarseClockAcquired = true
		store.lastSHMInodeTick.Store(shmCoarseClockTick.Load())
	}
	if cleanupOrphanedStages && dataDir != "" {
		store.startMaintenanceLoop()
	}

	return store, nil
}

func (s *Store) startMaintenanceLoop() {
	maintCtx, cancel := context.WithCancel(context.Background())
	s.maintenanceCancel = cancel
	s.maintenanceWG.Add(1)
	go s.runMaintenanceLoop(maintCtx)
}

func (s *Store) runMaintenanceLoop(ctx context.Context) {
	defer s.maintenanceWG.Done()
	evidenceTicker := time.NewTicker(evidenceReconcileInterval)
	auditTicker := time.NewTicker(viewCaseAuditPruneInterval)
	sessionTicker := time.NewTicker(sessionPruneMaintenanceInterval)
	walTicker := time.NewTicker(walCheckpointInterval)
	optimizeTicker := time.NewTicker(sqliteOptimizeInterval)
	defer evidenceTicker.Stop()
	defer auditTicker.Stop()
	defer sessionTicker.Stop()
	defer walTicker.Stop()
	defer optimizeTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-evidenceTicker.C:
			if s.closed.Load() {
				return
			}
			_ = s.ReconcileOrphanedEvidence(ctx, evidenceOrphanMinAge)
		case <-auditTicker.C:
			if s.closed.Load() {
				return
			}
			_, _ = s.pruneViewCaseAuditLogsMaintenance(ctx)
		case <-sessionTicker.C:
			if s.closed.Load() {
				return
			}
			_ = s.pruneExpiredSessionsMaintenance(ctx)
		case <-walTicker.C:
			if s.closed.Load() {
				return
			}
			_, _, _, _, _ = s.maintainWALCheckpoint(ctx, walPassiveCheckpointThreshold, walTruncateCheckpointThreshold)
		case <-optimizeTicker.C:
			if s.closed.Load() {
				return
			}
			_ = s.runPeriodicOptimize(ctx)
		}
	}
}

func (s *Store) pruneExpiredSessionsMaintenance(ctx context.Context) error {
	if s == nil || s.closed.Load() {
		return nil
	}
	var prunedSessions bool
	var prunedAtNano int64
	var deletedPushByUser map[string]int64
	return s.withWriteConnDomains(ctx, cacheDomainPush, 0, func(writeCtx context.Context, _ *sql.Conn) error {
		prunedSessions = false
		prunedAtNano = 0
		deletedPushByUser = nil
		now := time.Now().UTC()
		pruned, prunedPush, err := s.pruneExpiredSessionsAndPushConnAt(writeCtx, now, sessionPruneMaintenanceInterval-time.Minute)
		if err != nil {
			return err
		}
		if !pruned {
			return errNoOpTx
		}
		prunedSessions = true
		prunedAtNano = now.UnixNano()
		deletedPushByUser = prunedPush
		return nil
	}, func() {
		if prunedSessions {
			s.lastSessionPrune.Store(prunedAtNano)
		}
		for prunedUserID, deletedCount := range deletedPushByUser {
			s.decrementUserPushSubCount(prunedUserID, deletedCount)
		}
	})
}

func (s *Store) pruneViewCaseAuditLogsMaintenance(ctx context.Context) (int64, error) {
	cutoff := time.Now().UTC().Add(-viewCaseAuditRetention)
	var totalDeleted int64
	for batchIdx := 0; batchIdx < viewCaseAuditPruneMaxBatches; batchIdx++ {
		if s.closed.Load() || ctx.Err() != nil {
			break
		}
		deleted, err := s.PruneViewCaseAuditLogsBefore(ctx, cutoff, viewCaseAuditPruneBatch)
		totalDeleted += deleted
		if err != nil {
			return totalDeleted, err
		}
		if deleted < int64(viewCaseAuditPruneBatch) {
			break
		}
		if batchIdx+1 < viewCaseAuditPruneMaxBatches && viewCaseAuditPruneYield > 0 {
			timer := time.NewTimer(viewCaseAuditPruneYield)
			select {
			case <-ctx.Done():
				timer.Stop()
				return totalDeleted, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return totalDeleted, nil
}

func (s *Store) hasQueuedWriters() bool {
	if s.txWriteWaiters.Load() > 0 {
		return true
	}
	s.writeBatchMu.Lock()
	queued := len(s.writeBatchQueue) > 0
	s.writeBatchMu.Unlock()
	return queued
}

func (s *Store) maintainWALCheckpoint(ctx context.Context, passiveThreshold, truncateThreshold int64) (busy, logFrames, checkpointedFrames int, ran bool, err error) {
	if s == nil || s.closed.Load() || s.walPath == "" || s.writeConn == nil {
		return 0, 0, 0, false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	walInfo, statErr := os.Stat(s.walPath)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return 0, 0, 0, false, nil
		}
		return 0, 0, 0, false, statErr
	}
	walSize := walInfo.Size()
	if walSize < passiveThreshold {
		return 0, 0, 0, false, nil
	}

	s.txWriteWaiters.Add(1)
	semErr := s.acquireWriteSem(ctx)
	s.txWriteWaiters.Add(-1)
	if semErr != nil {
		if s.tryAcquireWriteSem() {
			s.handoffOrReleaseWriteLeaderFrom(true)
		}
		return 0, 0, 0, false, semErr
	}
	if s.closed.Load() {
		s.handoffOrReleaseWriteLeaderFrom(true)
		return 0, 0, 0, false, nil
	}
	defer s.handoffOrReleaseWriteLeaderFrom(true)

	s.localWriteInFlight.Store(true)
	defer func() {
		s.reconcileWriteStamp(true, false)
		s.clearWriteInFlightState()
	}()

	mode := "PASSIVE"
	if truncateThreshold > 0 && walSize >= truncateThreshold && !s.hasQueuedWriters() {
		mode = "TRUNCATE"
	}
	query := "PRAGMA wal_checkpoint(" + mode + ")"
	if scanErr := s.writeConn.QueryRowContext(ctx, query).Scan(&busy, &logFrames, &checkpointedFrames); scanErr != nil {
		return 0, 0, 0, true, scanErr
	}
	return busy, logFrames, checkpointedFrames, true, nil
}

func (s *Store) runPeriodicOptimize(ctx context.Context) error {
	if s == nil || s.closed.Load() || s.writeConn == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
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
		return nil
	}
	defer s.handoffOrReleaseWriteLeaderFrom(true)

	s.localWriteInFlight.Store(true)
	defer func() {
		s.reconcileWriteStamp(true, false)
		s.clearWriteInFlightState()
	}()

	if _, err := s.writeConn.ExecContext(ctx, "PRAGMA analysis_limit=400"); err != nil {
		return err
	}
	_, err := s.writeConn.ExecContext(ctx, "PRAGMA optimize")
	return err
}

func cleanupOrphanedAttachmentStageFilesInDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".att-stage-") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func cleanupOrphanedAttachmentStageFiles(dataDir string) {
	cleanupOrphanedAttachmentStageFilesInDir(dataDir)
	cleanupOrphanedAttachmentStageFilesInDir(filepath.Join(dataDir, "evidence", ".stage"))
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
		if s.maintenanceCancel != nil {
			s.maintenanceCancel()
			s.maintenanceWG.Wait()
		}
		if s.writeSem != nil {
			s.txWriteWaiters.Add(1)
			s.writeSem <- struct{}{}
			s.txWriteWaiters.Add(-1)
			defer s.handoffOrReleaseWriteLeaderFrom(true)
		}
		s.closeStatFDs()
		if s.shmCoarseClockAcquired {
			releaseSHMCoarseClock()
		}
		if s.readCache != nil {
			s.readCache.clearUserPreferences()
		}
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
		if s.readSnapPool != nil {
			if err := s.readSnapPool.close(); err != nil {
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

type readSnapshotPool struct {
	db     *sql.DB
	sem    chan struct{}
	idle   chan *pinnedReadConn
	inUse  sync.WaitGroup
	mu     sync.Mutex
	closed bool
}

type readSnapshot struct {
	store  *Store
	pinned *pinnedReadConn
	tx     *sql.Tx
}

func newReadSnapshotPool(dsn string, maxConns int) (*readSnapshotPool, error) {
	if maxConns < 1 {
		maxConns = 1
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(0)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
	return &readSnapshotPool{
		db:   db,
		sem:  make(chan struct{}, maxConns),
		idle: make(chan *pinnedReadConn, maxConns),
	}, nil
}

func (p *readSnapshotPool) acquire(ctx context.Context) (*pinnedReadConn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case p.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		<-p.sem
		return nil, errors.New("store closed")
	}
	p.inUse.Add(1)
	p.mu.Unlock()

	select {
	case rc := <-p.idle:
		return rc, nil
	default:
	}

	rc, err := newPinnedReadConn(ctx, p.db)
	if err != nil {
		p.inUse.Done()
		<-p.sem
		return nil, err
	}
	return rc, nil
}

func (p *readSnapshotPool) release(rc *pinnedReadConn, broken bool) {
	if broken {
		_ = rc.close()
		p.inUse.Done()
		<-p.sem
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = rc.close()
		p.inUse.Done()
		<-p.sem
		return
	}
	p.idle <- rc
	p.mu.Unlock()
	p.inUse.Done()
	<-p.sem
}

func (p *readSnapshotPool) close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()

	p.inUse.Wait()

	var errs []error
	for {
		select {
		case rc := <-p.idle:
			if err := rc.close(); err != nil {
				errs = append(errs, err)
			}
		default:
			if err := p.db.Close(); err != nil {
				errs = append(errs, err)
			}
			return errors.Join(errs...)
		}
	}
}

func isBenignReadSnapshotErr(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrForbidden) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrInvalidTransition) ||
		errors.Is(err, ErrConflict)
}

func (s *Store) withReadSnapshot(ctx context.Context, fn func(*readSnapshot) error) error {
	if s.readSnapPool == nil {
		readTx, err := s.readerDB().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer func() {
			_ = readTx.Rollback()
		}()
		return fn(&readSnapshot{store: s, tx: readTx})
	}

	rc, err := s.readSnapPool.acquire(ctx)
	if err != nil {
		return err
	}
	if _, err := rc.beginDeferred.ExecContext(ctx); err != nil {
		s.readSnapPool.release(rc, true)
		return err
	}
	panicked := true
	broken := false
	defer func() {
		_, rbErr := rc.rollback.ExecContext(context.Background())
		s.readSnapPool.release(rc, panicked || broken || rbErr != nil || (ctx != nil && ctx.Err() != nil))
	}()

	fnErr := fn(&readSnapshot{store: s, pinned: rc})
	panicked = false
	if fnErr != nil && !isBenignReadSnapshotErr(fnErr) {
		broken = true
	}
	return fnErr
}

func (s *Store) WithWriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return s.withWriteTxExec(ctx, cacheDomainAll, cacheDomainAll, false, fn, nil)
}

func (s *Store) withWriteTx(ctx context.Context, domains cacheDomain, fn func(*sql.Tx) error) error {
	return s.withWriteTxExec(ctx, domains, domains, true, fn, nil)
}

func (s *Store) withWriteTxPostCommit(ctx context.Context, domains cacheDomain, fn func(*sql.Tx) error, onCommit func()) error {
	return s.withWriteTxExec(ctx, domains, domains, true, fn, onCommit)
}

func (s *Store) capturePreWriteSHM() ([6]uint64, uint64, bool, bool, bool, dbFileStamp, bool) {
	if s.dbPath == "" {
		return [6]uint64{}, 0, false, false, false, dbFileStamp{}, false
	}
	prevStamp, hasPrev := s.loadKnownStamp()
	preHdr, preInode, preValid, preTorn, preMapped := s.readSHMMmapHeader()
	return preHdr, preInode, preValid, preTorn, preMapped, prevStamp, hasPrev
}

func (s *Store) tryCommitSHMStamp(preHdr [6]uint64, preInode uint64, preValid, preTorn, preMapped bool, prevStamp dbFileStamp, hasPrev bool) bool {
	if s.dbPath == "" || !preMapped || !preValid || preTorn || !hasPrev || !prevStamp.shmHasHdr || preHdr != prevStamp.shmWords {
		return false
	}
	if prevStamp.shmInode != 0 && preInode != 0 && prevStamp.shmInode != preInode {
		return false
	}
	postHdr, postInode, postValid, postTorn, postMapped := s.readSHMMmapHeader()
	if !postMapped || !postValid || postTorn {
		return false
	}
	if preInode != 0 && postInode != 0 && postInode != preInode {
		return false
	}
	preChange, preSalt := walIndexHeaderChangeAndSalt(preHdr)
	postChange, postSalt := walIndexHeaderChangeAndSalt(postHdr)
	if postSalt != preSalt || postChange != preChange+1 {
		return false
	}
	s.updateFastSHMStamp(postInode, postHdr)
	return true
}

func (s *Store) reconcileWriteStamp(committed, fastCommitted bool) {
	if !fastCommitted && s.dbPath != "" {
		if !platformSupportsSHMMmap {
			s.lastFallbackStatNano.Store(0)
		} else if !s.verifySHMInodeLive() {
			s.refreshStatFDs(true, true, true)
		}
		var postStamp dbFileStamp
		usedMmap := false
		if hdr, inode, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
			if torn {
				postStamp.shmTorn = true
				usedMmap = true
			} else if valid {
				postStamp = dbFileStamp{
					shmExists: true,
					shmInode:  inode,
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
		prev, hasPrev := s.loadKnownStamp()
		stampChanged := !hasPrev || !stampsMatch(&prev, &postStamp)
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
			s.storeKnownStamp(&postStamp)
			if !platformSupportsSHMMmap {
				s.lastFallbackStatNano.Store(time.Now().UnixNano())
			} else if postStamp.shmExists {
				s.lastSHMInodeTick.Store(shmCoarseClockTick.Load())
			}
		}
	}
}

func (s *Store) clearWriteInFlightState() {
	s.localWritingMask.Store(0)
	s.localWriteInFlight.Store(false)
}

func (s *Store) restoreTxOverlays(prevFloorLen, prevCaseLen int, prevPrunedSessions, prevWroteAudit bool) {
	for i := prevFloorLen; i < len(s.txFloorUpdates); i++ {
		s.txFloorUpdates[i].key = ""
	}
	s.txFloorUpdates = s.txFloorUpdates[:prevFloorLen]
	for i := prevCaseLen; i < len(s.txCaseOverlay); i++ {
		s.txCaseOverlay[i] = txCaseOverlayEntry{}
	}
	s.txCaseOverlay = s.txCaseOverlay[:prevCaseLen]
	s.txPrunedSessions = prevPrunedSessions
	s.txWroteAudit = prevWroteAudit
}

func withoutCancelIfNeeded(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	if ctx.Done() == nil {
		return ctx
	}
	return context.WithoutCancel(ctx)
}

func (s *Store) resetTxOverlays() {
	s.txPrunedSessions = false
	s.txWroteAudit = false
	clear(s.txFloorUpdates)
	if cap(s.txFloorUpdates) > 64 {
		s.txFloorUpdates = nil
	} else {
		s.txFloorUpdates = s.txFloorUpdates[:0]
	}
	clear(s.txCaseOverlay)
	if cap(s.txCaseOverlay) > 64 {
		s.txCaseOverlay = nil
	} else {
		s.txCaseOverlay = s.txCaseOverlay[:0]
	}
}

func (s *Store) publishTxOverlays() {
	if len(s.txFloorUpdates) > 0 {
		extGen := s.externalGen.Load()
		for i := range s.txFloorUpdates {
			update := &s.txFloorUpdates[i]
			if update.key == "" || int(update.kind) >= len(s.timeFloors) {
				continue
			}
			s.timeFloors[update.kind].set(update.key, scopedTimeFloor{
				extGen:   extGen,
				microUTC: update.microUTC,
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

func (s *Store) tryClampWriteFloorFast(kind uint8, key string, wallNow time.Time) (time.Time, bool) {
	candidate := wallNow.UTC().Truncate(time.Microsecond)

	for i := len(s.txFloorUpdates) - 1; i >= 0; i-- {
		if s.txFloorUpdates[i].kind == kind && s.txFloorUpdates[i].key == key {
			clamped := clampMicroTime(candidate, s.txFloorUpdates[i].microUTC)
			s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
				kind:     kind,
				key:      key,
				microUTC: clamped.UnixMicro(),
			})
			return clamped, true
		}
	}

	if s.dbPath != "" && s.writeSawNoExternalChange.Load() && int(kind) < len(s.timeFloors) {
		if floor, ok := s.timeFloors[kind].get(key); ok {
			if floor.extGen == s.externalGen.Load() {
				clamped := clampMicroTime(candidate, floor.microUTC)
				s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
					kind:     kind,
					key:      key,
					microUTC: clamped.UnixMicro(),
				})
				return clamped, true
			}
		}
	}

	return candidate, false
}

func (s *Store) recordWriteFloorRaw(kind uint8, key string, candidate time.Time, latestRaw string) time.Time {
	clamped := clampMonotonicTime(candidate, latestRaw)
	s.txFloorUpdates = append(s.txFloorUpdates, writeTimeFloorUpdate{
		kind:     kind,
		key:      key,
		microUTC: clamped.UnixMicro(),
	})
	return clamped
}

func (s *Store) clampWriteFloorMicro(kind uint8, key string, wallNow time.Time, queryLatestFn func() (string, error)) (time.Time, error) {
	candidate, ok := s.tryClampWriteFloorFast(kind, key, wallNow)
	if ok {
		return candidate, nil
	}

	latestRaw, err := queryLatestFn()
	if err != nil {
		return time.Time{}, err
	}
	return s.recordWriteFloorRaw(kind, key, candidate, latestRaw), nil
}

func clampMicroTime(candidateUTC time.Time, latestMicro int64) time.Time {
	candidateMicro := candidateUTC.UnixMicro()
	if candidateMicro <= latestMicro {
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
		s.txWroteAudit = false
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

	preHdr, preInode, preValid, preTorn, preMapped, prevStamp, hasPrev := s.capturePreWriteSHM()
	s.txWroteAudit = false

	if err := fn(tx); err != nil {
		if errors.Is(err, errNoOpTx) {
			_ = tx.Rollback()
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
	if allowFastCommit {
		fastCommitted = s.tryCommitSHMStamp(preHdr, preInode, preValid, preTorn, preMapped, prevStamp, hasPrev)
	}
	if !fastCommitted {
		s.reconcileWriteStamp(true, false)
		reconciled = true
	}
	effectiveBumpMask := bumpMask
	if s.txWroteAudit {
		effectiveBumpMask |= cacheDomainAudit
		s.txWroteAudit = false
	}
	s.bumpDomains(effectiveBumpMask)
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

func (s *Store) execBatchRollbackSavepoint() error {
	if s.stmts != nil && s.stmts.rawRollbackSavepoint != nil {
		if err := s.stmts.rawRollbackSavepoint.execNoArgs(context.Background()); err != nil {
			return err
		}
		return s.execBatchReleaseSavepoint()
	}
	if _, err := s.writeConn.ExecContext(context.Background(), `ROLLBACK TO SAVEPOINT keben_batch`); err != nil {
		return err
	}
	return s.execBatchReleaseSavepoint()
}

func (s *Store) runWriteConnCallbackSafely(execCtx context.Context, conn *sql.Conn, fn func(context.Context, *sql.Conn) error) (err error, recovered any) {
	defer func() {
		if caught := recover(); caught != nil {
			recovered = caught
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

func (s *Store) resetWriteBatchQueueLocked() {
	clear(s.writeBatchQueue)
	if cap(s.writeBatchBacking) > 256 {
		clear(s.writeBatchBacking)
		s.writeBatchBacking = nil
		s.writeBatchQueue = nil
		return
	}
	if len(s.writeBatchBacking) > 0 {
		s.writeBatchQueue = s.writeBatchBacking[:0]
	} else {
		s.writeBatchQueue = nil
	}
}

func (s *Store) enqueueWriteBatchItemLocked(item *writeBatchItem) {
	if len(s.writeBatchQueue) == cap(s.writeBatchQueue) {
		if len(s.writeBatchQueue) < cap(s.writeBatchBacking) {
			copy(s.writeBatchBacking, s.writeBatchQueue)
			clear(s.writeBatchBacking[len(s.writeBatchQueue):])
			s.writeBatchQueue = s.writeBatchBacking[:len(s.writeBatchQueue)]
		} else {
			newCap := max(16, cap(s.writeBatchBacking)*2)
			nextBacking := make([]*writeBatchItem, len(s.writeBatchQueue), newCap)
			copy(nextBacking, s.writeBatchQueue)
			clear(s.writeBatchBacking)
			s.writeBatchBacking = nextBacking[:cap(nextBacking)]
			s.writeBatchQueue = nextBacking
		}
	}
	s.writeBatchQueue = append(s.writeBatchQueue, item)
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
		clear(s.writeBatchQueue)
		clear(s.writeBatchBacking)
		s.writeBatchQueue = nil
		s.writeBatchBacking = nil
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
			consumed := nextIdx + 1
			clear(s.writeBatchQueue[:consumed])
			s.writeBatchQueue = s.writeBatchQueue[consumed:]
			if len(s.writeBatchQueue) == 0 {
				s.resetWriteBatchQueueLocked()
			}
		} else {
			s.writeBatchLeader = false
			s.resetWriteBatchQueueLocked()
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
		s.enqueueWriteBatchItemLocked(item)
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
			if item.recovered != nil {
				panic(item.recovered)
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
			if item.recovered != nil {
				panic(item.recovered)
			}
			return item.err
		}
	}
}

type leaderWriteBatch struct {
	active        bool
	committed     bool
	fastCommitted bool
	reconciled    bool
	publishSeqOdd bool
	txOpen        bool
	noExt         bool
	preValid      bool
	preTorn       bool
	preMapped     bool
	hasPrev       bool
	preInode      uint64
	preHdr        [6]uint64
	prevStamp     dbFileStamp
	batchLen      int
	batchBuf      [maxWriteBatchSize]*writeBatchItem
	batchOverflow []*writeBatchItem
	retErr        error
}

func (lb *leaderWriteBatch) appendBatch(item *writeBatchItem) {
	if lb.batchLen < len(lb.batchBuf) {
		lb.batchBuf[lb.batchLen] = item
		lb.batchLen++
		return
	}
	lb.batchOverflow = append(lb.batchOverflow, item)
}

func (lb *leaderWriteBatch) batchCount() int {
	return lb.batchLen + len(lb.batchOverflow)
}

func (lb *leaderWriteBatch) batchItem(index int) *writeBatchItem {
	if index < lb.batchLen {
		return lb.batchBuf[index]
	}
	return lb.batchOverflow[index-lb.batchLen]
}

func enqueueWriteConnOp[T any](
	s *Store,
	ctx context.Context,
	inFlightMask, bumpMask cacheDomain,
	op *T,
	execFn func(*Store, context.Context, *sql.Conn, *T) error,
	postCommitFn func(*Store, *T),
) error {
	heapOp := new(T)
	*heapOp = *op
	var onCommit func()
	if postCommitFn != nil {
		onCommit = func() {
			postCommitFn(s, heapOp)
		}
	}
	err := s.withWriteConnDomains(ctx, inFlightMask, bumpMask, func(wCtx context.Context, conn *sql.Conn) error {
		return execFn(s, wCtx, conn, heapOp)
	}, onCommit)
	*op = *heapOp
	return err
}

func (s *Store) tryBeginLeaderWrite(ctx context.Context, lb *leaderWriteBatch, inFlightMask cacheDomain) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil || s.closed.Load() {
		return false, nil
	}
	if !s.tryAcquireWriteSem() {
		return false, nil
	}
	if s.closed.Load() {
		s.handoffOrReleaseWriteLeaderFrom(true)
		return false, nil
	}
	if err := s.beginLeaderWrite(ctx, lb, inFlightMask, false); err != nil {
		return true, err
	}
	return true, nil
}

func (s *Store) beginLeaderWrite(ctx context.Context, lb *leaderWriteBatch, inFlightMask cacheDomain, alreadyLeader bool) error {
	if !alreadyLeader {
		s.writeBatchMu.Lock()
		s.writeBatchLeader = true
		s.writeBatchMu.Unlock()
	}

	s.localWriteInFlight.Store(true)
	if inFlightMask != 0 {
		s.localWritingMask.Store(uint32(inFlightMask))
	}
	lb.active = true
	lb.batchLen = 0
	lb.batchOverflow = nil

	if err := s.execBeginImmediate(ctx); err != nil {
		if ctx.Err() != nil {
			s.execRollbackTx()
		}
		lb.retErr = err
		s.finishLeaderWrite(lb)
		return err
	}
	lb.txOpen = true

	lb.preHdr, lb.preInode, lb.preValid, lb.preTorn, lb.preMapped, lb.prevStamp, lb.hasPrev = s.capturePreWriteSHM()
	lb.noExt = s.dbPath != "" && lb.preMapped && lb.preValid && !lb.preTorn && lb.hasPrev && lb.prevStamp.shmHasHdr &&
		(lb.prevStamp.shmInode == 0 || lb.preInode == 0 || lb.prevStamp.shmInode == lb.preInode) &&
		lb.preHdr == lb.prevStamp.shmWords
	s.writeSawNoExternalChange.Store(lb.noExt)
	return nil
}

func (s *Store) commitLeaderWrite(ctx context.Context, lb *leaderWriteBatch, bumpMask cacheDomain, opErr error) (bool, error) {
	if opErr != nil {
		if errors.Is(opErr, errNoOpTx) {
			lb.txOpen = false
			s.execRollbackTx()
			if lb.noExt {
				postHdr, postInode, postValid, postTorn, postMapped := s.readSHMMmapHeader()
				if postMapped && postValid && !postTorn && postHdr == lb.preHdr && (lb.preInode == 0 || postInode == 0 || postInode == lb.preInode) {
					lb.reconciled = true
				}
			}
			lb.retErr = nil
			s.finishLeaderWrite(lb)
			return false, nil
		}
		lb.retErr = opErr
		s.finishLeaderWrite(lb)
		return false, opErr
	}
	if err := ctx.Err(); err != nil {
		lb.retErr = err
		s.finishLeaderWrite(lb)
		return false, err
	}

	totalBumpMask := bumpMask

	if !s.closed.Load() && leaderCanClaimFollowers(ctx) {
		s.writeBatchMu.Lock()
		if len(s.writeBatchQueue) > 0 {
			remaining := maxWriteBatchSize - 1
			consumed := 0
			for consumed < len(s.writeBatchQueue) {
				item := s.writeBatchQueue[consumed]
				if item.aborted {
					consumed++
					continue
				}
				if item.ctx != nil && item.ctx.Err() != nil {
					item.aborted = true
					item.err = item.ctx.Err()
					lb.appendBatch(item)
					consumed++
					continue
				}
				if remaining == 0 {
					break
				}
				item.claimed = true
				lb.appendBatch(item)
				remaining--
				consumed++
			}
			clear(s.writeBatchQueue[:consumed])
			s.writeBatchQueue = s.writeBatchQueue[consumed:]
			if len(s.writeBatchQueue) == 0 {
				s.resetWriteBatchQueueLocked()
			}
		}
		s.writeBatchMu.Unlock()
	}

	commitCtx := withoutCancelIfNeeded(ctx)
	hasMutatingSucceededFollower := false
	batchCount := lb.batchCount()
	for idx := 0; idx < batchCount; idx++ {
		item := lb.batchItem(idx)
		if !item.claimed {
			continue
		}
		if item.ctx != nil && item.ctx.Err() != nil {
			item.err = item.ctx.Err()
			item.keepErrOnRollback = true
			continue
		}
		if item.inFlightMask != 0 {
			s.localWritingMask.Or(uint32(item.inFlightMask))
		}
		followerExecCtx := withoutCancelIfNeeded(item.ctx)
		if spErr := s.execBatchSavepoint(commitCtx); spErr != nil {
			abortErr := fmt.Errorf("%w: create savepoint: %w", ErrWriteBatchAborted, spErr)
			item.err = abortErr
			item.keepErrOnRollback = true
			lb.retErr = abortErr
			s.finishLeaderWrite(lb)
			return false, abortErr
		}
		prevFloorLen := len(s.txFloorUpdates)
		prevCaseLen := len(s.txCaseOverlay)
		prevPrunedSessions := s.txPrunedSessions
		prevWroteAudit := s.txWroteAudit

		item.ranDirty = true
		cbErr, recovered := s.runWriteConnCallbackSafely(followerExecCtx, s.writeConn, item.fn)
		if recovered != nil {
			s.restoreTxOverlays(prevFloorLen, prevCaseLen, prevPrunedSessions, prevWroteAudit)
			item.recovered = recovered
			if rbErr := s.execBatchRollbackSavepoint(); rbErr != nil {
				abortErr := fmt.Errorf("%w: rollback savepoint after panic: %w", ErrWriteBatchAborted, rbErr)
				lb.retErr = abortErr
				s.finishLeaderWrite(lb)
				return false, abortErr
			}
			continue
		}
		if cbErr != nil {
			if !errors.Is(cbErr, errNoOpTx) && isWriteInterrupted(followerExecCtx, cbErr) {
				item.err = cbErr
				item.keepErrOnRollback = true
				abortErr := fmt.Errorf("%w: follower write interrupted: %w", ErrWriteBatchAborted, cbErr)
				lb.retErr = abortErr
				s.finishLeaderWrite(lb)
				return false, abortErr
			}
			s.restoreTxOverlays(prevFloorLen, prevCaseLen, prevPrunedSessions, prevWroteAudit)
			if errors.Is(cbErr, errNoOpTx) {
				item.noOp = true
			} else {
				item.err = cbErr
			}
			if rbErr := s.execBatchRollbackSavepoint(); rbErr != nil {
				abortErr := fmt.Errorf("%w: rollback savepoint: %w", ErrWriteBatchAborted, rbErr)
				if item.err == nil {
					item.err = abortErr
				}
				item.keepErrOnRollback = true
				lb.retErr = abortErr
				s.finishLeaderWrite(lb)
				return false, abortErr
			}
			continue
		}
		if relErr := s.execBatchReleaseSavepoint(); relErr != nil {
			abortErr := fmt.Errorf("%w: release savepoint: %w", ErrWriteBatchAborted, relErr)
			item.err = abortErr
			item.keepErrOnRollback = true
			lb.retErr = abortErr
			s.finishLeaderWrite(lb)
			return false, abortErr
		}
		hasMutatingSucceededFollower = true
		totalBumpMask |= item.bumpMask
	}

	if !hasMutatingSucceededFollower {
		if err := ctx.Err(); err != nil {
			lb.retErr = err
			s.finishLeaderWrite(lb)
			return false, err
		}
	}

	s.commitPublishSeq.Add(1)
	lb.publishSeqOdd = true
	if err := s.execCommitTx(commitCtx); err != nil {
		lb.retErr = err
		s.finishLeaderWrite(lb)
		return false, err
	}
	lb.txOpen = false
	lb.committed = true

	lb.fastCommitted = s.tryCommitSHMStamp(lb.preHdr, lb.preInode, lb.preValid, lb.preTorn, lb.preMapped, lb.prevStamp, lb.hasPrev)
	if !lb.fastCommitted {
		s.reconcileWriteStamp(true, false)
		lb.reconciled = true
	}
	if s.txWroteAudit {
		totalBumpMask |= cacheDomainAudit
	}
	if totalBumpMask != 0 {
		s.bumpDomains(totalBumpMask)
	}
	if len(s.txFloorUpdates) > 0 || len(s.txCaseOverlay) > 0 || s.txPrunedSessions || s.txWroteAudit {
		s.publishTxOverlays()
	}
	return true, nil
}

func (s *Store) finishLeaderWrite(lb *leaderWriteBatch) {
	if !lb.active {
		return
	}
	lb.active = false

	defer func() {
		if lb.txOpen {
			s.execRollbackTx()
			lb.txOpen = false
		}
		s.resetTxOverlays()
		s.writeSawNoExternalChange.Store(false)
		if !lb.reconciled && !lb.fastCommitted {
			s.reconcileWriteStamp(lb.committed, false)
		}
		s.clearWriteInFlightState()
		if lb.publishSeqOdd {
			s.commitPublishSeq.Add(1)
			lb.publishSeqOdd = false
		}

		s.handoffOrReleaseWriteLeader()

		batchCount := lb.batchCount()
		if !lb.committed && batchCount > 0 {
			failErr := error(ErrWriteBatchAborted)
			if lb.retErr != nil && !errors.Is(lb.retErr, context.Canceled) && !errors.Is(lb.retErr, context.DeadlineExceeded) {
				if errors.Is(lb.retErr, ErrWriteBatchAborted) {
					failErr = lb.retErr
				} else {
					failErr = fmt.Errorf("%w: %w", ErrWriteBatchAborted, lb.retErr)
				}
			}
			for idx := 0; idx < batchCount; idx++ {
				follower := lb.batchItem(idx)
				if !follower.claimed || follower.recovered != nil || follower.keepErrOnRollback {
					continue
				}
				if follower.err == nil || follower.ranDirty {
					if follower.ctx != nil && follower.ctx.Err() != nil {
						follower.err = follower.ctx.Err()
					} else {
						follower.err = failErr
					}
				}
			}
		}
		for idx := 0; idx < batchCount; idx++ {
			close(lb.batchItem(idx).done)
		}
	}()

	if lb.committed {
		batchCount := lb.batchCount()
		for idx := 0; idx < batchCount; idx++ {
			item := lb.batchItem(idx)
			if item.claimed && !item.noOp && item.err == nil && item.recovered == nil && item.onCommit != nil {
				item.onCommit()
			}
		}
	}
}

func (s *Store) runLeaderWriteBatch(ctx context.Context, inFlightMask, bumpMask cacheDomain, fn func(context.Context, *sql.Conn) error, onCommit func(), alreadyLeader bool) error {
	var lb leaderWriteBatch
	if err := s.beginLeaderWrite(ctx, &lb, inFlightMask, alreadyLeader); err != nil {
		return err
	}
	defer s.finishLeaderWrite(&lb)

	opErr := fn(ctx, s.writeConn)
	committed, err := s.commitLeaderWrite(ctx, &lb, bumpMask, opErr)
	if err != nil {
		return err
	}
	if committed && onCommit != nil {
		onCommit()
	}
	s.finishLeaderWrite(&lb)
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
	if latest, ok := parseMicroUTCISO(latestRaw); ok {
		if !candidate.After(latest) {
			candidate = latest.Add(time.Microsecond)
		}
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
	if strings.HasSuffix(latestRaw, "Z") || strings.HasSuffix(latestRaw, "z") {
		var buf [32]byte
		if string(candidate.AppendFormat(buf[:0], timeLayout)) <= latestRaw {
			candidate = latest.Add(time.Second)
		}
	}
	return candidate
}

func ParseTime(raw string) (time.Time, error) {
	if parsed, ok := parseMicroUTCISO(raw); ok {
		return parsed, nil
	}
	if len(raw) < 20 || raw[4] != '-' || raw[7] != '-' || raw[10] != 'T' || raw[13] != ':' || raw[16] != ':' {
		return time.Time{}, fmt.Errorf("invalid timestamp %q", raw)
	}
	if strings.HasSuffix(raw, "z") {
		raw = raw[:len(raw)-1] + "Z"
		if parsed, ok := parseMicroUTCISO(raw); ok {
			return parsed, nil
		}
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
