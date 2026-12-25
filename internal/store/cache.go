package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type cacheDomain uint32

const (
	cacheDomainAuth cacheDomain = 1 << iota
	cacheDomainCase
	cacheDomainHeatmap
	cacheDomainMood
	cacheDomainWHO5
	cacheDomainFriend
	cacheDomainSchool
	cacheDomainCounselorAssign
	cacheDomainPasscode
	cacheDomainInvites
	cacheDomainAdminUsers
	cacheDomainPush
	cacheDomainAudit
	cacheDomainAll = cacheDomainAuth | cacheDomainCase | cacheDomainHeatmap | cacheDomainMood | cacheDomainWHO5 | cacheDomainFriend | cacheDomainSchool | cacheDomainCounselorAssign | cacheDomainPasscode | cacheDomainInvites | cacheDomainAdminUsers | cacheDomainPush | cacheDomainAudit
)

const (
	authCacheShardCount            = 16
	friendCacheShardCount          = 16
	friendCodeCacheShardCount      = 16
	friendPairCacheShardCount      = 16
	caseByIDShardCount             = 32
	caseByIDShardMask              = caseByIDShardCount - 1
	maxAuthCachePerShard           = 512
	maxFriendCodePerShard          = 512
	maxFriendPairPerShard          = 256
	maxHeatmapCacheEntries         = 128
	maxMoodCacheEntries            = 128
	maxMoodCheckinsEntries         = 512
	maxMoodCheckinsBytes           = 4 << 20
	maxMoodCheckinsEntryBytes      = 128 << 10
	maxWHO5Entries                 = 512
	maxWHO5Bytes                   = 2 << 20
	maxWHO5EntryBytes              = 64 << 10
	maxCounselorCasesEntries       = 256
	maxCounselorCasesBytes         = 6 << 20
	maxCounselorCasesEntryBytes    = 512 << 10
	maxStudentCasesEntries         = 512
	maxStudentCasesBytes           = 4 << 20
	maxStudentCasesEntryBytes      = 256 << 10
	maxSchoolEscalatedEntries      = 128
	maxSchoolEscalatedBytes        = 4 << 20
	maxSchoolEscalatedEntryBytes   = 512 << 10
	maxCaseDetailEntries           = 512
	maxCaseDetailBytes             = 6 << 20
	maxCaseDetailEntryBytes        = 512 << 10
	maxCaseByIDPerShard            = 64
	maxCaseByIDBytesPerShard       = 128 << 10
	maxCaseByIDEntryBytes          = 64 << 10
	maxFriendsListEntries          = 512
	maxFriendsListBytes            = 8 << 20
	maxFriendsListEntryBytes       = 256 << 10
	maxFriendMessagesPerShard      = 16
	maxFriendMessagesBytesPerShard = 384 << 10
	maxFriendMessagesEntryBytes    = 256 << 10
	maxFriendshipMetaPerShard      = 64
	scopedVersionStripeCount       = 4096
	maxSchoolExistsEntries         = 256
	maxSchoolSLAEntries            = 256
	maxSchoolsListEntries          = 64
	maxCounselorAssignEntries      = 512
	maxCounselorSchoolsEntries     = 512
	maxCounselorSchoolRowsEntries  = 256
	maxAdminListEntries            = 64
	maxAuditLogsEntries            = 64
	maxAuditLogsBytes              = 4 << 20
	maxAuditLogsEntryBytes         = 256 << 10
	summarySingleflightTimeout     = 15 * time.Second
)

const (
	walIndexHeaderPairBytes = 96
	walIndexHeaderHalfBytes = 48
	shmMmapBytes            = 4096
	shmTornReadRetries      = 3
	shmInodeVerifyInterval  = 250 * time.Millisecond
	nonMmapStatInterval     = 50 * time.Millisecond
)

var (
	shmCoarseClockMu    sync.Mutex
	shmCoarseClockUsers int
	shmCoarseClockStop  chan struct{}
	_                   [64]byte
	shmCoarseClockTick  atomic.Uint64
	_                   [56]byte
)

func acquireSHMCoarseClock() {
	shmCoarseClockMu.Lock()
	if shmCoarseClockUsers == 0 {
		if shmCoarseClockTick.Load() == 0 {
			shmCoarseClockTick.Store(1)
		}
		stopCh := make(chan struct{})
		shmCoarseClockStop = stopCh
		go runSHMCoarseClock(stopCh)
	}
	shmCoarseClockUsers++
	shmCoarseClockMu.Unlock()
}

func releaseSHMCoarseClock() {
	shmCoarseClockMu.Lock()
	if shmCoarseClockUsers > 0 {
		shmCoarseClockUsers--
		if shmCoarseClockUsers == 0 && shmCoarseClockStop != nil {
			close(shmCoarseClockStop)
			shmCoarseClockStop = nil
		}
	}
	shmCoarseClockMu.Unlock()
}

func runSHMCoarseClock(stopCh <-chan struct{}) {
	ticker := time.NewTicker(shmInodeVerifyInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			shmCoarseClockTick.Add(1)
		}
	}
}

type scopedVersionMap struct {
	stripes [scopedVersionStripeCount]atomic.Uint64
}

func (m *scopedVersionMap) get(key string) uint64 {
	if m == nil || key == "" {
		return 0
	}
	return m.stripes[stringShardIndex(key, scopedVersionStripeCount-1)].Load()
}

func (m *scopedVersionMap) counterFor(key string) *atomic.Uint64 {
	if m == nil || key == "" {
		return nil
	}
	return &m.stripes[stringShardIndex(key, scopedVersionStripeCount-1)]
}

func (m *scopedVersionMap) bump(key string) {
	if m == nil || key == "" {
		return
	}
	m.stripes[stringShardIndex(key, scopedVersionStripeCount-1)].Add(1)
}

type clockCacheEntry[T any] struct {
	entry      T
	referenced atomic.Bool
}

func markClockReferenced(flag *atomic.Bool) {
	if !flag.Load() {
		flag.Store(true)
	}
}

func evictByteBoundedSyncMap(
	entries *sync.Map,
	count *atomic.Int32,
	bytes *atomic.Int64,
	skipKey any,
	exists bool,
	prevBytes int64,
	sizeBytes int,
	maxEntries int32,
	maxBytes int64,
	entrySize func(any) int,
	isStale func(any, any) bool,
	refFlag func(any) *atomic.Bool,
) {
	needsEviction := func() bool {
		nextCount := count.Load()
		if !exists {
			nextCount++
		}
		return nextCount > maxEntries || bytes.Load()-prevBytes+int64(sizeBytes) > maxBytes
	}
	if !needsEviction() {
		return
	}
	entries.Range(func(k, v any) bool {
		if k == skipKey {
			return true
		}
		if isStale(k, v) {
			if prev, loaded := entries.LoadAndDelete(k); loaded {
				count.Add(-1)
				bytes.Add(-int64(entrySize(prev)))
			}
		}
		return true
	})
	if !needsEviction() {
		return
	}
	toEvict := max(1, int(count.Load())/4)
	entries.Range(func(k, v any) bool {
		if k == skipKey {
			return true
		}
		if refFlag(v).Load() {
			return true
		}
		if prev, loaded := entries.LoadAndDelete(k); loaded {
			count.Add(-1)
			bytes.Add(-int64(entrySize(prev)))
			toEvict--
		}
		return toEvict > 0 || needsEviction()
	})
	if !needsEviction() {
		return
	}
	entries.Range(func(k, v any) bool {
		if k == skipKey {
			return true
		}
		refFlag(v).Store(false)
		return true
	})
	entries.Range(func(k, _ any) bool {
		if k == skipKey {
			return true
		}
		if prev, loaded := entries.LoadAndDelete(k); loaded {
			count.Add(-1)
			bytes.Add(-int64(entrySize(prev)))
			toEvict--
		}
		return toEvict > 0 || needsEviction()
	})
}

type summaryFlightKey struct {
	schoolID  string
	days      int
	extGen    uint64
	epoch     uint64
	scopedVer uint64
}

type summaryFlightCall[T any] struct {
	done              chan struct{}
	result            T
	cutoff            string
	earliestCreatedAt string
	err               error
	recovered         any
	panicked          bool
}

type summarySingleflight[T any] struct {
	mu    sync.Mutex
	calls map[summaryFlightKey]*summaryFlightCall[T]
}

func (g *summarySingleflight[T]) do(
	ctx context.Context,
	key summaryFlightKey,
	cutoff string,
	fn func(context.Context) (T, string, error),
) (T, bool, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, false, err
	}

	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[summaryFlightKey]*summaryFlightCall[T])
	}
	call, exists := g.calls[key]
	if !exists {
		call = &summaryFlightCall[T]{
			done:   make(chan struct{}),
			cutoff: cutoff,
		}
		g.calls[key] = call
		g.mu.Unlock()

		leaderCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), summarySingleflightTimeout)
		go func() {
			defer func() {
				cancel()
				g.mu.Lock()
				if g.calls[key] == call {
					delete(g.calls, key)
				}
				g.mu.Unlock()
				close(call.done)
			}()
			defer func() {
				if recovered := recover(); recovered != nil {
					call.recovered = recovered
					call.panicked = true
				}
			}()
			call.result, call.earliestCreatedAt, call.err = fn(leaderCtx)
		}()
	} else {
		g.mu.Unlock()
	}

	select {
	case <-call.done:
	case <-ctx.Done():
		return zero, false, ctx.Err()
	}

	if call.panicked {
		panic(call.recovered)
	}
	if call.err != nil {
		return zero, false, call.err
	}
	if cutoff < call.cutoff || (call.earliestCreatedAt != "" && cutoff > call.earliestCreatedAt) {
		return zero, false, nil
	}
	return call.result, true, nil
}

type shmMapping struct {
	data  []byte
	inode uint64
}

type dbFileStamp struct {
	dbExists   bool
	dbInode    uint64
	dbSize     int64
	dbModNano  int64
	walExists  bool
	walInode   uint64
	walSize    int64
	walModNano int64
	shmExists  bool
	shmInode   uint64
	shmHasHdr  bool
	shmTorn    bool
	shmWords   [6]uint64
}

type cachedAuthEntry struct {
	extGen             uint64
	authGen            uint64
	userVer            uint64
	userVersionCounter *atomic.Uint64
	user               User
	expiresAt          time.Time
	expiresAtNano      int64
}

type authCacheShard struct {
	entries sync.Map
	count   atomic.Int32
	evictMu sync.Mutex
	genExt  uint64
	genAuth uint64
	_       [48]byte
}

type activeStudentProfile struct {
	id         string
	username   string
	name       string
	friendCode string
}

type cachedFriendCodeEntry struct {
	extGen  uint64
	authGen uint64
	profile activeStudentProfile
}

type friendCodeCacheShard struct {
	entries sync.Map
	count   atomic.Int32
	evictMu sync.Mutex
	genExt  uint64
	genAuth uint64
	_       [48]byte
}

type friendPairKey struct {
	lowID  string
	highID string
}

type cachedFriendPairEntry struct {
	extGen       uint64
	friendGen    uint64
	lowVer       uint64
	highVer      uint64
	exists       bool
	friendshipID string
	requesterID  string
	status       string
}

type friendPairCacheShard struct {
	entries   sync.Map
	count     atomic.Int32
	evictMu   sync.Mutex
	genExt    uint64
	genFriend uint64
	_         [48]byte
}

type schoolDaysCacheKey struct {
	schoolID string
	days     int
}

type userLimitCacheKey struct {
	userID string
	limit  int
}

type cachedHeatmapEntry struct {
	extGen            uint64
	heatmapEpoch      uint64
	schoolHeatmapVer  uint64
	cachedCutoff      string
	earliestCreatedAt string
	heatmap           SchoolHeatmap
}

type cachedMoodSummaryEntry struct {
	extGen            uint64
	moodEpoch         uint64
	schoolMoodVer     uint64
	cachedCutoff      string
	earliestCreatedAt string
	summary           SchoolMoodSummary
}

type cachedMoodCheckinsEntry struct {
	extGen      uint64
	moodEpoch   uint64
	userMoodVer uint64
	sizeBytes   int
	checkins    []MoodCheckin
	referenced  atomic.Bool
}

type cachedWHO5Entry struct {
	extGen      uint64
	who5Epoch   uint64
	userWHO5Ver uint64
	sizeBytes   int
	assessments []WHO5Assessment
	referenced  atomic.Bool
}

type counselorCasesCacheKey struct {
	counselorID  string
	schoolFilter string
	laneFilter   string
	statusFilter string
	afterID      string
	limit        int
	offset       int
}

type schoolVersionSnapshot struct {
	schoolID string
	ver      uint64
}

type cachedCounselorCasesEntry struct {
	extGen     uint64
	authGen    uint64
	assignVer  uint64
	caseEpoch  uint64
	schoolVers []schoolVersionSnapshot
	sizeBytes  int
	cases      []Case
}

type cachedCasesSliceEntry struct {
	extGen     uint64
	caseEpoch  uint64
	scopedVer  uint64
	caseGen    uint64
	sizeBytes  int
	cases      []Case
	referenced atomic.Bool
}

type studentCaseDetailCacheKey struct {
	studentID string
	caseID    string
}

type cachedStudentCaseDetailEntry struct {
	extGen    uint64
	caseEpoch uint64
	caseVer   uint64
	sizeBytes int
	detail    CaseDetail
}

type staffCaseDetailCacheKey struct {
	isCounselor bool
	caseID      string
}

type cachedStaffCaseDetailEntry struct {
	extGen             uint64
	caseEpoch          uint64
	caseVer            uint64
	authGen            uint64
	sizeBytes          int
	detail             CaseDetail
	caseIDVal          driver.Value
	viewAuditDetailVal driver.Value
}

type adminUsersCacheKey struct {
	schoolFilter string
	roleFilter   string
	scoped       bool
}

type auditLogsCacheKey struct {
	targetType string
	targetID   string
	limit      int
}

type cachedVersionedSlice[T any] struct {
	extGen     uint64
	v1         uint64
	v2         uint64
	v3         uint64
	sizeBytes  int
	items      []T
	referenced atomic.Bool
}

type boundedVersionedSliceCache[K comparable, T any] struct {
	entries  sync.Map
	count    atomic.Int32
	bytes    atomic.Int64
	evictMu  sync.Mutex
	genExt   uint64
	genV1    uint64
	genV2    uint64
	genV3    uint64
	maxItems int32
	maxBytes int64
}

type cachedCaseByIDEntry struct {
	extGen     uint64
	caseEpoch  uint64
	caseVer    uint64
	authGen    uint64
	sizeBytes  int
	item       Case
	referenced atomic.Bool
}

type caseByIDShard struct {
	mu         sync.RWMutex
	genExt     uint64
	genAuth    uint64
	totalBytes int
	entries    map[string]*cachedCaseByIDEntry
	_          [24]byte
}

type cachedFriendsListEntry struct {
	extGen         uint64
	authGen        uint64
	friendGen      uint64
	userVer        uint64
	versionCounter *atomic.Uint64
	sizeBytes      int
	entries        []FriendEntry
	byCodeOnce     sync.Once
	byCode         map[string]int
	referenced     atomic.Bool
}

type friendMessagesCacheKey struct {
	actorID      string
	friendshipID string
	limit        int
}

type cachedFriendMessagesEntry struct {
	extGen     uint64
	authGen    uint64
	friendGen  uint64
	msgVer     uint64
	sizeBytes  int
	result     FriendMessagesResult
	referenced atomic.Bool
}

type cachedFriendshipMetaEntry struct {
	extGen     uint64
	authGen    uint64
	friendGen  uint64
	metaGen    uint64
	userLowID  string
	userHighID string
}

type friendMessagesShard struct {
	mu            sync.RWMutex
	genExt        uint64
	genAuth       uint64
	genFriend     uint64
	metaGenExt    uint64
	metaGenAuth   uint64
	metaGenFriend uint64
	metaGen       uint64
	totalBytes    int
	messages      map[friendMessagesCacheKey]*cachedFriendMessagesEntry
	meta          map[string]cachedFriendshipMetaEntry
	_             [48]byte
}

type counselorSchoolKey struct {
	counselorID string
	schoolID    string
}

type cachedBoolEntry struct {
	extGen uint64
	domGen uint64
	value  bool
}

type cachedCounselorAssignedEntry struct {
	extGen       uint64
	assignEpoch  uint64
	assignScoped uint64
	value        bool
}

type cachedSchoolSLAEntry struct {
	extGen     uint64
	schoolGen  uint64
	orangeMins int
	yellowMins int
}

type cachedCounselorSchoolsEntry struct {
	extGen      uint64
	assignEpoch uint64
	assignVer   uint64
	schoolIDs   []string
}

type cachedSchoolsEntry struct {
	extGen      uint64
	schoolGen   uint64
	assignEpoch uint64
	assignVer   uint64
	schools     []School
}

type storeReadCache struct {
	authShards           [authCacheShardCount]authCacheShard
	friendCodeShards     [friendCodeCacheShardCount]friendCodeCacheShard
	friendPairShards     [friendPairCacheShardCount]friendPairCacheShard
	friendMessagesShards [friendCacheShardCount]friendMessagesShard

	userAuthVer      scopedVersionMap
	userFriendVer    scopedVersionMap
	friendshipMsgVer scopedVersionMap
	studentCaseVer   scopedVersionMap
	schoolCaseVer    scopedVersionMap
	caseDetailVer    scopedVersionMap
	schoolHeatmapVer scopedVersionMap
	userMoodVer      scopedVersionMap
	schoolMoodVer    scopedVersionMap
	userWHO5Ver      scopedVersionMap
	counselorAssign  scopedVersionMap
	schoolMetaVer    scopedVersionMap

	friendsListMap       sync.Map
	friendsListCount     atomic.Int32
	friendsListBytes     atomic.Int64
	friendsListEvictMu   sync.Mutex
	friendsListGenExt    uint64
	friendsListGenAuth   uint64
	friendsListGenFriend uint64

	heatmapsMap     sync.Map
	heatmapsCount   atomic.Int32
	heatmapsEvictMu sync.Mutex
	heatmapGenExt   uint64

	moodSummariesMap   sync.Map
	moodSummariesCount atomic.Int32
	moodEvictMu        sync.Mutex
	moodGenExt         uint64

	moodCheckinsMap     sync.Map
	moodCheckinsCount   atomic.Int32
	moodCheckinsBytes   atomic.Int64
	moodCheckinsEvictMu sync.Mutex
	moodCheckinsGenExt  uint64

	who5Map     sync.Map
	who5Count   atomic.Int32
	who5Bytes   atomic.Int64
	who5EvictMu sync.Mutex
	who5GenExt  uint64

	counselorCasesMap     sync.Map
	counselorCasesCount   atomic.Int32
	counselorCasesBytes   atomic.Int64
	counselorCasesEvictMu sync.Mutex
	counselorCasesGenExt  uint64
	counselorCasesGenAuth uint64

	studentCasesMap     sync.Map
	studentCasesCount   atomic.Int32
	studentCasesBytes   atomic.Int64
	studentCasesEvictMu sync.Mutex
	studentCasesGenExt  uint64

	schoolEscalatedMap     sync.Map
	schoolEscalatedCount   atomic.Int32
	schoolEscalatedBytes   atomic.Int64
	schoolEscalatedEvictMu sync.Mutex
	schoolEscalatedGenExt  uint64

	studentCaseDetailsMap sync.Map
	caseDetailCount       atomic.Int32
	caseDetailBytes       atomic.Int64
	caseDetailEvictMu     sync.Mutex
	caseDetailGenExt      uint64

	caseByIDShards [caseByIDShardCount]caseByIDShard

	schoolExistsMap       sync.Map
	schoolExistsCount     atomic.Int32
	schoolExistsEvictMu   sync.Mutex
	schoolExistsGenExt    uint64
	schoolExistsGenSchool uint64

	schoolSLAMap       sync.Map
	schoolSLACount     atomic.Int32
	schoolSLAEvictMu   sync.Mutex
	schoolSLAGenExt    uint64
	schoolSLAGenSchool uint64

	schoolsListMap       sync.Map
	schoolsListCount     atomic.Int32
	schoolsListEvictMu   sync.Mutex
	schoolsListGenExt    uint64
	schoolsListGenSchool uint64

	counselorAssignedMap     sync.Map
	counselorAssignedCount   atomic.Int32
	counselorAssignedEvictMu sync.Mutex
	counselorAssignedGenExt  uint64

	counselorSchoolsMap     sync.Map
	counselorSchoolsCount   atomic.Int32
	counselorSchoolsEvictMu sync.Mutex
	counselorSchoolsGenExt  uint64

	counselorSchoolRowsMap       sync.Map
	counselorSchoolRowsCount     atomic.Int32
	counselorSchoolRowsEvictMu   sync.Mutex
	counselorSchoolRowsGenExt    uint64
	counselorSchoolRowsGenSchool uint64

	staffCaseDetailsMap    sync.Map
	staffCaseDetailCount   atomic.Int32
	staffCaseDetailBytes   atomic.Int64
	staffCaseDetailEvictMu sync.Mutex
	staffCaseDetailGenExt  uint64

	adminUsersCache   boundedVersionedSliceCache[adminUsersCacheKey, AdminManagedUser]
	adminInvitesCache boundedVersionedSliceCache[string, InviteCode]
	auditLogsCache    boundedVersionedSliceCache[auditLogsCacheKey, AuditLog]

	userPrefsEvictMu sync.Mutex
	userPrefsCount   atomic.Int32
	userPrefsCache   sync.Map

	heatmapFlight     summarySingleflight[SchoolHeatmap]
	moodSummaryFlight summarySingleflight[SchoolMoodSummary]
}

func newStoreReadCache() *storeReadCache {
	c := &storeReadCache{
		adminUsersCache:   boundedVersionedSliceCache[adminUsersCacheKey, AdminManagedUser]{maxItems: maxAdminListEntries},
		adminInvitesCache: boundedVersionedSliceCache[string, InviteCode]{maxItems: maxAdminListEntries},
		auditLogsCache:    boundedVersionedSliceCache[auditLogsCacheKey, AuditLog]{maxItems: maxAuditLogsEntries, maxBytes: maxAuditLogsBytes},
	}

	for i := range c.friendMessagesShards {
		c.friendMessagesShards[i].messages = make(map[friendMessagesCacheKey]*cachedFriendMessagesEntry, 16)
		c.friendMessagesShards[i].meta = make(map[string]cachedFriendshipMetaEntry, 16)
	}
	for i := range c.caseByIDShards {
		c.caseByIDShards[i].entries = make(map[string]*cachedCaseByIDEntry, 16)
	}
	return c
}

func stringShardIndex(key string, shardMask uint32) uint32 {
	var hashVal uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		hashVal ^= uint32(key[i])
		hashVal *= 16777619
	}
	hashVal ^= hashVal >> 16
	return hashVal & shardMask
}

func friendPairShardIndex(lowID, highID string, shardMask uint32) uint32 {
	var hashVal uint32 = 2166136261
	for i := 0; i < len(lowID); i++ {
		hashVal ^= uint32(lowID[i])
		hashVal *= 16777619
	}
	hashVal ^= 0xff
	hashVal *= 16777619
	for i := 0; i < len(highID); i++ {
		hashVal ^= uint32(highID[i])
		hashVal *= 16777619
	}
	return hashVal & shardMask
}

func cloneSliceNonNil[T any](src []T) []T {
	if len(src) == 0 {
		return []T{}
	}
	dst := make([]T, len(src))
	copy(dst, src)
	return dst
}

func trimOwnedSlice[T any](src []T) []T {
	if len(src) == 0 {
		return []T{}
	}
	if cap(src) > len(src)+max(8, len(src)/4) {
		dst := make([]T, len(src))
		copy(dst, src)
		return dst
	}
	return src[:len(src):len(src)]
}

func cloneHeatmap(src SchoolHeatmap) SchoolHeatmap {
	out := src
	out.ByLocation = cloneSliceNonNil(src.ByLocation)
	out.ByTimeBucket = cloneSliceNonNil(src.ByTimeBucket)
	out.ByCategory = cloneSliceNonNil(src.ByCategory)
	return out
}

func trimOwnedHeatmap(src SchoolHeatmap) SchoolHeatmap {
	out := src
	out.ByLocation = trimOwnedSlice(src.ByLocation)
	out.ByTimeBucket = trimOwnedSlice(src.ByTimeBucket)
	out.ByCategory = trimOwnedSlice(src.ByCategory)
	return out
}

func cloneMoodSummary(src SchoolMoodSummary) SchoolMoodSummary {
	out := src
	out.Daily = cloneSliceNonNil(src.Daily)
	return out
}

func trimOwnedMoodSummary(src SchoolMoodSummary) SchoolMoodSummary {
	out := src
	out.Daily = trimOwnedSlice(src.Daily)
	return out
}

func cloneCaseDetail(src CaseDetail) CaseDetail {
	out := src
	out.Messages = cloneSliceNonNil(src.Messages)
	out.Attachments = cloneSliceNonNil(src.Attachments)
	return out
}

func trimOwnedCaseDetail(src CaseDetail) CaseDetail {
	out := src
	out.Messages = trimOwnedSlice(src.Messages)
	out.Attachments = trimOwnedSlice(src.Attachments)
	return out
}

func trimOwnedFriendMessagesResult(src FriendMessagesResult) FriendMessagesResult {
	out := src
	out.Messages = trimOwnedSlice(src.Messages)
	return out
}

func cloneFriendMessagesResult(src FriendMessagesResult) FriendMessagesResult {
	out := src
	if len(src.Messages) == 0 {
		out.Messages = []FriendMessage{}
		return out
	}
	msgs := make([]FriendMessage, len(src.Messages))
	copy(msgs, src.Messages)
	totalReactions := 0
	totalReplies := 0
	for i := range msgs {
		totalReactions += len(msgs[i].Reactions)
		if msgs[i].ReplyTo != nil {
			totalReplies++
		}
	}
	if totalReplies > 0 {
		replySlab := make([]FriendMessageReply, totalReplies)
		replyIdx := 0
		for i := range msgs {
			if msgs[i].ReplyTo != nil {
				replySlab[replyIdx] = *msgs[i].ReplyTo
				msgs[i].ReplyTo = &replySlab[replyIdx]
				replyIdx++
			}
		}
	}
	if totalReactions > 0 {
		backing := make([]FriendMessageReaction, totalReactions)
		offset := 0
		for i := range msgs {
			n := len(msgs[i].Reactions)
			if n > 0 {
				copy(backing[offset:offset+n], msgs[i].Reactions)
				msgs[i].Reactions = backing[offset : offset+n : offset+n]
				offset += n
			}
		}
	}
	out.Messages = msgs
	return out
}

func estimateCaseBytes(c Case) int {
	return int(unsafe.Sizeof(c)) +
		len(c.ID) + len(c.CaseCode) + len(c.SchoolID) + len(c.ReporterID) + len(c.ReporterAnonCode) +
		len(c.Category) + len(c.Lane) + len(c.Status) + len(c.AssignedTo) + len(c.AssignedToName) +
		len(c.Description) + len(c.IncidentLocation) + len(c.OccurredAt) + len(c.SLADueAt) +
		len(c.ResolutionNote) + len(c.CreatedAt) + len(c.UpdatedAt) + len(c.ClosedAt)
}

func estimateCasesSliceBytes(items []Case) int {
	total := 64
	for i := range items {
		total += estimateCaseBytes(items[i])
	}
	return total
}

func estimateCaseDetailBytes(d CaseDetail) int {
	total := 128 + estimateCaseBytes(d.Case)
	for i := range d.Messages {
		m := &d.Messages[i]
		total += int(unsafe.Sizeof(*m)) + len(m.ID) + len(m.CaseID) + len(m.SenderID) + len(m.SenderRole) + len(m.Body) + len(m.CreatedAt)
	}
	for i := range d.Attachments {
		att := &d.Attachments[i]
		total += int(unsafe.Sizeof(*att)) + len(att.ID) + len(att.CaseID) + len(att.SHA256Hash) + len(att.FilePath) + len(att.MIMEType) + len(att.MetadataNote) + len(att.CreatedAt)
	}
	return total
}

func estimateFriendEntryBytes(e FriendEntry) int {
	return int(unsafe.Sizeof(e)) +
		len(e.FriendshipID) + len(e.FriendCode) + len(e.DisplayName) + len(e.Status) + len(e.Direction) +
		len(e.LastMessageBody) + len(e.LastMessageAt) + len(e.CreatedAt) + len(e.UpdatedAt)
}

func estimateFriendsListBytes(items []FriendEntry) int {
	total := 64
	for i := range items {
		total += estimateFriendEntryBytes(items[i])
	}
	if len(items) > 8 {
		total += 64 + len(items)*32
	}
	return total
}

func estimateFriendMessagesBytes(r FriendMessagesResult) int {
	total := 128 + estimateFriendEntryBytes(r.Friendship)
	for i := range r.Messages {
		m := &r.Messages[i]
		total += int(unsafe.Sizeof(*m)) + len(m.ID) + len(m.FriendshipID) + len(m.SenderID) + len(m.SenderName) + len(m.Body) + len(m.CreatedAt) + len(m.RecalledAt)
		if reply := m.ReplyTo; reply != nil {
			total += int(unsafe.Sizeof(*reply)) + len(reply.MessageID) + len(reply.SenderName) + len(reply.Body)
		}
		for j := range m.Reactions {
			total += int(unsafe.Sizeof(m.Reactions[j])) + len(m.Reactions[j].Emoji)
		}
	}
	return total
}

func estimateMoodCheckinsBytes(items []MoodCheckin) int {
	total := 64
	for i := range items {
		m := &items[i]
		total += int(unsafe.Sizeof(*m)) + len(m.ID) + len(m.UserID) + len(m.SchoolID) + len(m.ContextTag) + len(m.Note) + len(m.CreatedAt)
	}
	return total
}

func estimateWHO5Bytes(items []WHO5Assessment) int {
	total := 64
	for i := range items {
		item := &items[i]
		total += int(unsafe.Sizeof(*item)) + len(item.ID) + len(item.UserID) + len(item.CreatedAt)
	}
	return total
}

func walIndexHeaderChangeAndSalt(hdr [6]uint64) (uint32, uint64) {
	rawBytes := (*[48]byte)(unsafe.Pointer(&hdr[0]))
	changeCounter := *(*uint32)(unsafe.Pointer(&rawBytes[8]))
	return changeCounter, hdr[4]
}

func parseWALIndexHeaderPair(buf []byte) ([6]uint64, bool, bool) {
	if len(buf) < walIndexHeaderPairBytes {
		return [6]uint64{}, false, false
	}
	if !bytes.Equal(buf[0:walIndexHeaderHalfBytes], buf[walIndexHeaderHalfBytes:walIndexHeaderPairBytes]) {
		return [6]uint64{}, false, true
	}
	if buf[12] == 0 {
		return [6]uint64{}, false, false
	}
	var hdr [6]uint64
	rawBytes := (*[48]byte)(unsafe.Pointer(&hdr[0]))
	copy(rawBytes[:], buf[0:walIndexHeaderHalfBytes])
	return hdr, true, false
}

func readSHMHeaderFD(fd int) ([6]uint64, bool, bool) {
	var buf [walIndexHeaderPairBytes]byte
	for attempt := 0; attempt < shmTornReadRetries; attempt++ {
		n2, err2 := preadReadOnlyFD(fd, buf[walIndexHeaderHalfBytes:walIndexHeaderPairBytes], walIndexHeaderHalfBytes)
		if err2 != nil || n2 != walIndexHeaderHalfBytes {
			return [6]uint64{}, false, false
		}
		n1, err1 := preadReadOnlyFD(fd, buf[0:walIndexHeaderHalfBytes], 0)
		if err1 != nil || n1 != walIndexHeaderHalfBytes {
			return [6]uint64{}, false, false
		}
		hdr, valid, torn := parseWALIndexHeaderPair(buf[:])
		if !torn {
			return hdr, valid, false
		}
	}
	return [6]uint64{}, false, true
}

func readSHMHeaderPath(path string) ([6]uint64, bool, bool) {
	f, err := os.Open(path)
	if err != nil {
		return [6]uint64{}, false, false
	}
	defer f.Close()
	var buf [walIndexHeaderPairBytes]byte
	for attempt := 0; attempt < shmTornReadRetries; attempt++ {
		if n, err := f.ReadAt(buf[walIndexHeaderHalfBytes:walIndexHeaderPairBytes], walIndexHeaderHalfBytes); err != nil || n != walIndexHeaderHalfBytes {
			return [6]uint64{}, false, false
		}
		if n, err := f.ReadAt(buf[0:walIndexHeaderHalfBytes], 0); err != nil || n != walIndexHeaderHalfBytes {
			return [6]uint64{}, false, false
		}
		hdr, valid, torn := parseWALIndexHeaderPair(buf[:])
		if !torn {
			return hdr, valid, false
		}
	}
	return [6]uint64{}, false, true
}

func stampsMatch(left, right *dbFileStamp) bool {
	if left.shmHasHdr && right.shmHasHdr {
		if left.shmInode != 0 && right.shmInode != 0 && left.shmInode != right.shmInode {
			return false
		}
		return left.shmWords == right.shmWords
	}
	return *left == *right
}

type atomicSHMStamp struct {
	seq   atomic.Uint64
	inode atomic.Uint64
	w1    atomic.Uint64
	w5    atomic.Uint64
	w0    atomic.Uint64
	w2    atomic.Uint64
	w3    atomic.Uint64
	w4    atomic.Uint64
}

func (a *atomicSHMStamp) store(inode uint64, hdr [6]uint64) {
	a.seq.Add(1)
	a.inode.Store(inode)
	a.w1.Store(hdr[1])
	a.w5.Store(hdr[5])
	a.w0.Store(hdr[0])
	a.w2.Store(hdr[2])
	a.w3.Store(hdr[3])
	a.w4.Store(hdr[4])
	a.seq.Add(1)
}

func (a *atomicSHMStamp) loadFull() (uint64, [6]uint64, bool) {
	for {
		seq1 := a.seq.Load()
		if seq1 == 0 {
			return 0, [6]uint64{}, false
		}
		if seq1&1 != 0 {
			runtime.Gosched()
			continue
		}
		inode := a.inode.Load()
		hdr := [6]uint64{
			a.w0.Load(),
			a.w1.Load(),
			a.w2.Load(),
			a.w3.Load(),
			a.w4.Load(),
			a.w5.Load(),
		}
		if a.seq.Load() == seq1 {
			return inode, hdr, true
		}
	}
}

func (a *atomicSHMStamp) loadFast() (uint64, uint64, uint64, uint64, bool) {
	seq1 := a.seq.Load()
	if seq1 == 0 || seq1&1 != 0 {
		return 0, 0, 0, seq1, false
	}
	inode := a.inode.Load()
	w1 := a.w1.Load()
	w5 := a.w5.Load()
	if a.seq.Load() != seq1 {
		return 0, 0, 0, seq1, false
	}
	return inode, w1, w5, seq1, true
}

func (s *Store) storeKnownStamp(stamp *dbFileStamp) {
	if stamp == nil {
		s.shmStampBase.Store(nil)
		s.knownStamp.Store(nil)
		return
	}
	if stamp.shmHasHdr {
		s.shmStamp.store(stamp.shmInode, stamp.shmWords)
		s.shmStampBase.Store(stamp)
	} else {
		s.shmStampBase.Store(nil)
	}
	s.knownStamp.Store(stamp)
}

func (s *Store) updateFastSHMStamp(inode uint64, hdr [6]uint64) {
	known := s.knownStamp.Load()
	if known != nil && known == s.shmStampBase.Load() {
		s.shmStamp.store(inode, hdr)
		return
	}
	postStamp := dbFileStamp{
		shmExists: true,
		shmInode:  inode,
		shmHasHdr: true,
		shmWords:  hdr,
	}
	s.storeKnownStamp(&postStamp)
}

func (s *Store) loadKnownStamp() (dbFileStamp, bool) {
	known := s.knownStamp.Load()
	if known == nil {
		return dbFileStamp{}, false
	}
	if base := s.shmStampBase.Load(); base != nil && base == known {
		if inode, hdr, ok := s.shmStamp.loadFull(); ok {
			return dbFileStamp{
				shmExists: true,
				shmInode:  inode,
				shmHasHdr: true,
				shmWords:  hdr,
			}, true
		}
	}
	return *known, true
}

func readSHMMappingMatchesKnownWords(m *shmMapping, expectedW1, expectedW5 uint64) (bool, bool) {
	if m == nil || len(m.data) < walIndexHeaderPairBytes {
		return false, false
	}
	base := unsafe.Pointer(&m.data[0])
	c1 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 56)))
	w1 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 8)))
	if c1 != w1 || w1 != expectedW1 || (*[8]byte)(unsafe.Pointer(&w1))[4] == 0 {
		runtime.KeepAlive(m)
		return false, true
	}
	c5 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 88)))
	w5 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 40)))
	runtime.KeepAlive(m)
	if c5 != w5 || w5 != expectedW5 {
		return false, true
	}
	return true, true
}

func readSHMMappingHeader(m *shmMapping) ([6]uint64, bool, bool, bool) {
	if m == nil || len(m.data) < walIndexHeaderPairBytes {
		return [6]uint64{}, false, false, false
	}
	base := unsafe.Pointer(&m.data[0])
	for attempt := 0; attempt < shmTornReadRetries; attempt++ {
		c0 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 48)))
		c1 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 56)))
		c2 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 64)))
		c3 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 72)))
		c4 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 80)))
		c5 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 88)))
		w0 := atomic.LoadUint64((*uint64)(base))
		w1 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 8)))
		w2 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 16)))
		w3 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 24)))
		w4 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 32)))
		w5 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 40)))
		if w0 == c0 && w1 == c1 && w2 == c2 && w3 == c3 && w4 == c4 && w5 == c5 {
			runtime.KeepAlive(m)
			if (*[8]byte)(unsafe.Pointer(&w1))[4] == 0 {
				return [6]uint64{}, false, false, true
			}
			return [6]uint64{w0, w1, w2, w3, w4, w5}, true, false, true
		}
	}
	runtime.KeepAlive(m)
	return [6]uint64{}, false, true, true
}

func (s *Store) readSHMMmapHeader() ([6]uint64, uint64, bool, bool, bool) {
	m := s.shmMapping.Load()
	hdr, valid, torn, mapped := readSHMMappingHeader(m)
	if !mapped {
		return [6]uint64{}, 0, false, false, false
	}
	return hdr, m.inode, valid, torn, true
}

func (s *Store) ensureStatFDsLocked() {
	if s.dbPath == "" {
		return
	}
	s.refreshStatFDs(true, true, true)
}

func (s *Store) publishSHMMapping(fd int, inode uint64, size int64) bool {
	if size < shmMmapBytes {
		return false
	}
	data := mmapReadOnlySHM(fd, size)
	if len(data) < walIndexHeaderPairBytes {
		munmapReadOnlySHM(data)
		return false
	}
	mapping := &shmMapping{data: data, inode: inode}
	runtime.AddCleanup(mapping, munmapReadOnlySHM, data)
	s.shmMapping.Store(mapping)
	return true
}

func (s *Store) verifySHMInodeLive() bool {
	if s.dbPath == "" || s.shmPath == "" || !platformSupportsSHMMmap {
		return true
	}
	if s.closed.Load() {
		return true
	}
	if m := s.shmMapping.Load(); m != nil && m.inode != 0 {
		pathIno, _, _, pathOK := statPathStamp(s.shmPath)
		return pathOK && pathIno == m.inode
	}
	s.statFDMu.RLock()
	if s.statFDsClosed {
		s.statFDMu.RUnlock()
		return true
	}
	fd := s.shmFD
	if fd < 0 {
		s.statFDMu.RUnlock()
		return false
	}
	fdIno, _, _, fdOK := fstatStamp(fd)
	s.statFDMu.RUnlock()
	if !fdOK {
		return false
	}
	pathIno, _, _, pathOK := statPathStamp(s.shmPath)
	return pathOK && pathIno == fdIno
}

func (s *Store) refreshWriteDataVersionLocked() {
	if s.stmts == nil || s.stmts.dataVersion == nil || s.closed.Load() {
		return
	}
	var curDataVer int64
	if err := s.stmts.dataVersion.QueryRowContext(context.Background()).Scan(&curDataVer); err == nil {
		s.lastWriteDataVer = curDataVer
	}
}

func (s *Store) refreshStatFDs(checkDB, checkWAL, checkSHM bool) bool {
	if s.dbPath == "" {
		return false
	}
	s.statFDMu.Lock()
	defer s.statFDMu.Unlock()
	if s.statFDsClosed {
		return false
	}
	changed := false
	refreshOne := func(fd *int, path string) {
		if path == "" {
			return
		}
		if *fd >= 0 {
			if fdIno, _, _, ok := fstatStamp(*fd); ok {
				if pathIno, _, _, pathOK := statPathStamp(path); pathOK && pathIno == fdIno {
					return
				}
			}
			closeReadOnlyFD(*fd)
			*fd = -1
			changed = true
		}
		if newFD := openReadOnlyFD(path); newFD >= 0 {
			*fd = newFD
			changed = true
		}
	}
	if checkDB {
		refreshOne(&s.dbFD, s.dbPath)
	}
	if checkWAL {
		refreshOne(&s.walFD, s.walPath)
	}
	if checkSHM && s.shmPath != "" {
		if s.shmFD >= 0 {
			fdIno, size, _, ok := fstatStamp(s.shmFD)
			pathIno, _, _, pathOK := statPathStamp(s.shmPath)
			if ok && pathOK && fdIno == pathIno {
				curMap := s.shmMapping.Load()
				if (curMap == nil || curMap.inode != fdIno) && size >= shmMmapBytes {
					if s.publishSHMMapping(s.shmFD, fdIno, size) {
						changed = true
					}
				}
			} else {
				s.shmMapping.Store(nil)
				closeReadOnlyFD(s.shmFD)
				s.shmFD = -1
				changed = true
			}
		}
		if s.shmFD < 0 {
			if newFD := openReadOnlyFD(s.shmPath); newFD >= 0 {
				s.shmFD = newFD
				if fdIno, size, _, ok := fstatStamp(newFD); ok && size >= shmMmapBytes {
					s.publishSHMMapping(newFD, fdIno, size)
				}
				changed = true
			}
		}
	}
	return changed
}

func (s *Store) closeStatFDs() {
	s.statFDMu.Lock()
	s.statFDsClosed = true
	s.shmMapping.Store(nil)
	if s.shmFD >= 0 {
		closeReadOnlyFD(s.shmFD)
		s.shmFD = -1
	}
	if s.walFD >= 0 {
		closeReadOnlyFD(s.walFD)
		s.walFD = -1
	}
	if s.dbFD >= 0 {
		closeReadOnlyFD(s.dbFD)
		s.dbFD = -1
	}
	s.statFDMu.Unlock()
}

func (s *Store) statDiskOnce() (dbFileStamp, bool, bool, bool) {
	var stamp dbFileStamp
	var needDB, needWAL, needSHM bool

	s.statFDMu.RLock()
	if s.statFDsClosed {
		s.statFDMu.RUnlock()
		return stamp, false, false, false
	}

	if s.dbFD >= 0 {
		if ino, size, modNano, ok := fstatStamp(s.dbFD); ok {
			stamp.dbExists = true
			stamp.dbInode = ino
			stamp.dbSize = size
			stamp.dbModNano = modNano
		} else {
			needDB = true
			if ino, size, modNano, ok := statPathStamp(s.dbPath); ok {
				stamp.dbExists = true
				stamp.dbInode = ino
				stamp.dbSize = size
				stamp.dbModNano = modNano
			}
		}
	} else if ino, size, modNano, ok := statPathStamp(s.dbPath); ok {
		needDB = true
		stamp.dbExists = true
		stamp.dbInode = ino
		stamp.dbSize = size
		stamp.dbModNano = modNano
	}

	if s.walFD >= 0 {
		if ino, size, modNano, ok := fstatStamp(s.walFD); ok {
			stamp.walExists = true
			stamp.walInode = ino
			stamp.walSize = size
			stamp.walModNano = modNano
		} else {
			needWAL = true
			if ino, size, modNano, ok := statPathStamp(s.walPath); ok {
				stamp.walExists = true
				stamp.walInode = ino
				stamp.walSize = size
				stamp.walModNano = modNano
			}
		}
	} else if ino, size, modNano, ok := statPathStamp(s.walPath); ok {
		needWAL = true
		stamp.walExists = true
		stamp.walInode = ino
		stamp.walSize = size
		stamp.walModNano = modNano
	}

	if s.shmPath != "" {
		if s.shmFD >= 0 {
			if ino, size, _, ok := fstatStamp(s.shmFD); ok {
				stamp.shmExists = true
				stamp.shmInode = ino
				if hdr, mappedIno, valid, torn, mapped := s.readSHMMmapHeader(); mapped && (mappedIno == 0 || mappedIno == ino) {
					stamp.shmWords = hdr
					stamp.shmHasHdr = valid
					stamp.shmTorn = torn
				} else if size >= walIndexHeaderPairBytes {
					if size >= shmMmapBytes {
						needSHM = true
					}
					stamp.shmWords, stamp.shmHasHdr, stamp.shmTorn = readSHMHeaderFD(s.shmFD)
				}
			} else {
				needSHM = true
				if ino, size, _, ok := statPathStamp(s.shmPath); ok {
					stamp.shmExists = true
					stamp.shmInode = ino
					if size >= walIndexHeaderPairBytes {
						stamp.shmWords, stamp.shmHasHdr, stamp.shmTorn = readSHMHeaderPath(s.shmPath)
					}
				}
			}
		} else if ino, size, _, ok := statPathStamp(s.shmPath); ok {
			needSHM = true
			stamp.shmExists = true
			stamp.shmInode = ino
			if size >= walIndexHeaderPairBytes {
				stamp.shmWords, stamp.shmHasHdr, stamp.shmTorn = readSHMHeaderPath(s.shmPath)
			}
		}
	}

	s.statFDMu.RUnlock()
	return stamp, needDB, needWAL, needSHM
}

func (s *Store) statDisk() dbFileStamp {
	stamp, needDB, needWAL, needSHM := s.statDiskOnce()
	if needDB || needWAL || needSHM {
		if s.refreshStatFDs(needDB, needWAL, needSHM) {
			stamp, _, _, _ = s.statDiskOnce()
		}
	}
	return stamp
}

func (s *Store) ensureSHMInodeFresh() bool {
	if s.dbPath == "" || !platformSupportsSHMMmap {
		return true
	}
	curTick := shmCoarseClockTick.Load()
	if curTick == s.lastSHMInodeTick.Load() {
		return true
	}
	s.shmInodeVerifyMu.Lock()
	if curTick == s.lastSHMInodeTick.Load() {
		s.shmInodeVerifyMu.Unlock()
		return true
	}
	if !s.verifySHMInodeLive() {
		s.refreshStatFDs(true, true, true)
		if s.shmMapping.Load() == nil {
			known := s.knownStamp.Load()
			if known != nil && !known.shmExists {
				s.lastSHMInodeTick.Store(curTick)
				s.shmInodeVerifyMu.Unlock()
				return true
			}
		}
		s.shmInodeVerifyMu.Unlock()
		return false
	}
	s.lastSHMInodeTick.Store(curTick)
	s.shmInodeVerifyMu.Unlock()
	return true
}

func (s *Store) stampMatchesKnownNoSyscall(domain cacheDomain) bool {
	if s.dbPath == "" {
		return true
	}
	if platformSupportsSHMMmap {
		for spin := 0; spin < 4; spin++ {
			known := s.knownStamp.Load()
			if known == nil {
				return false
			}
			base := s.shmStampBase.Load()
			useFast := base != nil && base == known
			var expectedInode, expectedW1, expectedW5, stampSeq uint64
			hasExpected := false
			if useFast {
				expectedInode, expectedW1, expectedW5, stampSeq, hasExpected = s.shmStamp.loadFast()
				if !hasExpected && (stampSeq&1) != 0 {
					runtime.Gosched()
					continue
				}
			} else if known.shmHasHdr {
				expectedInode = known.shmInode
				expectedW1 = known.shmWords[1]
				expectedW5 = known.shmWords[5]
				hasExpected = true
			}
			m := s.shmMapping.Load()
			if m == nil {
				return !known.shmExists
			}
			if !hasExpected || (expectedInode != 0 && m.inode != 0 && expectedInode != m.inode) {
				return false
			}
			matched, mapped := readSHMMappingMatchesKnownWords(m, expectedW1, expectedW5)
			if !mapped {
				return false
			}
			if matched {
				return true
			}
			if s.knownStamp.Load() != known || (useFast && s.shmStamp.seq.Load() != stampSeq) {
				continue
			}
			if (s.commitPublishSeq.Load()&1) != 0 && (s.localWritingMask.Load()&uint32(domain)) == 0 {
				return false
			}
			return false
		}
		return false
	}
	known := s.knownStamp.Load()
	lastNano := s.lastFallbackStatNano.Load()
	return known != nil && lastNano != 0 && time.Now().UnixNano()-lastNano < int64(nonMmapStatInterval)
}

func (s *Store) stampMatchesKnown() bool {
	return s.stampMatchesKnownForDomain(cacheDomainAll)
}

func (s *Store) stampMatchesKnownForDomain(domain cacheDomain) bool {
	if s.dbPath == "" {
		return true
	}
	if platformSupportsSHMMmap && s.shmMapping.Load() != nil {
		if !s.verifySHMInodeLive() {
			s.refreshStatFDs(true, true, true)
			return false
		}
	}
	for spin := 0; ; spin++ {
		known := s.knownStamp.Load()
		if known != nil {
			base := s.shmStampBase.Load()
			useFast := base != nil && base == known
			var expectedInode, expectedW1, expectedW5, stampSeq uint64
			hasExpected := false
			if useFast {
				expectedInode, expectedW1, expectedW5, stampSeq, hasExpected = s.shmStamp.loadFast()
				if !hasExpected && spin < 256 && (stampSeq&1) != 0 {
					runtime.Gosched()
					continue
				}
			} else if known.shmHasHdr {
				expectedInode = known.shmInode
				expectedW1 = known.shmWords[1]
				expectedW5 = known.shmWords[5]
				hasExpected = true
			}
			if hasExpected {
				m := s.shmMapping.Load()
				if m != nil && (expectedInode == 0 || m.inode == 0 || expectedInode == m.inode) {
					if matched, mapped := readSHMMappingMatchesKnownWords(m, expectedW1, expectedW5); mapped {
						if matched {
							return true
						}
						if s.knownStamp.Load() != known || (useFast && s.shmStamp.seq.Load() != stampSeq) {
							continue
						}
						if (s.commitPublishSeq.Load()&1) != 0 && (s.localWritingMask.Load()&uint32(domain)) == 0 && spin < 256 {
							runtime.Gosched()
							continue
						}
						return false
					}
				}
			}
		}
		break
	}
	if hdr, inode, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
		if torn {
			return false
		}
		if valid {
			known, hasKnown := s.loadKnownStamp()
			return hasKnown && known.shmHasHdr &&
				(known.shmInode == 0 || inode == 0 || known.shmInode == inode) &&
				known.shmWords == hdr
		}
	}
	if !platformSupportsSHMMmap {
		known := s.knownStamp.Load()
		lastNano := s.lastFallbackStatNano.Load()
		if known != nil && lastNano != 0 && time.Now().UnixNano()-lastNano < int64(nonMmapStatInterval) {
			return true
		}
	}
	cur := s.statDisk()
	if cur.shmTorn {
		return false
	}
	known, hasKnown := s.loadKnownStamp()
	return hasKnown && stampsMatch(&known, &cur)
}

func (s *Store) syncExternalStamp(domain cacheDomain) (uint64, bool) {
	if s.readCache == nil {
		return 0, false
	}
	if s.dbPath == "" {
		return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
	}
	if !platformSupportsSHMMmap {
		known := s.knownStamp.Load()
		lastNano := s.lastFallbackStatNano.Load()
		if known != nil && lastNano != 0 && time.Now().UnixNano()-lastNano < int64(nonMmapStatInterval) {
			return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
		}
	} else {
		if !s.ensureSHMInodeFresh() {
			return s.syncExternalStampSlow(domain, true)
		}
		if s.shmMapping.Load() == nil {
			known := s.knownStamp.Load()
			lastNano := s.lastFallbackStatNano.Load()
			if known != nil && !known.shmExists && lastNano != 0 && time.Now().UnixNano()-lastNano < int64(nonMmapStatInterval) {
				return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
			}
		}
	}
	for spin := 0; ; spin++ {
		known := s.knownStamp.Load()
		if known != nil {
			base := s.shmStampBase.Load()
			useFast := base != nil && base == known
			var expectedInode, expectedW1, expectedW5, stampSeq uint64
			hasExpected := false
			if useFast {
				expectedInode, expectedW1, expectedW5, stampSeq, hasExpected = s.shmStamp.loadFast()
				if !hasExpected && spin < 256 && (stampSeq&1) != 0 {
					runtime.Gosched()
					continue
				}
			} else if known.shmHasHdr {
				expectedInode = known.shmInode
				expectedW1 = known.shmWords[1]
				expectedW5 = known.shmWords[5]
				hasExpected = true
			}
			if hasExpected {
				m := s.shmMapping.Load()
				if m != nil && (expectedInode == 0 || m.inode == 0 || expectedInode == m.inode) {
					if matched, mapped := readSHMMappingMatchesKnownWords(m, expectedW1, expectedW5); mapped {
						if matched {
							return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
						}
						if s.knownStamp.Load() != known || (useFast && s.shmStamp.seq.Load() != stampSeq) {
							continue
						}
						if (s.commitPublishSeq.Load()&1) != 0 && (s.localWritingMask.Load()&uint32(domain)) == 0 && spin < 256 {
							runtime.Gosched()
							continue
						}
						return s.syncExternalStampSlow(domain, true)
					}
				}
			}
		}
		break
	}
	if hdr, inode, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
		if torn {
			return 0, false
		}
		if valid {
			known, hasKnown := s.loadKnownStamp()
			if hasKnown && known.shmHasHdr &&
				(known.shmInode == 0 || inode == 0 || known.shmInode == inode) &&
				known.shmWords == hdr {
				return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
			}
			return s.syncExternalStampSlow(domain, true)
		}
	}
	return s.syncExternalStampSlow(domain, false)
}

func (s *Store) syncExternalStampSlow(domain cacheDomain, alreadyMismatched bool) (uint64, bool) {
	if !alreadyMismatched {
		curStamp := s.statDisk()
		if curStamp.shmTorn {
			return 0, false
		}
		known, hasKnown := s.loadKnownStamp()
		if hasKnown && stampsMatch(&known, &curStamp) {
			if !platformSupportsSHMMmap || s.shmMapping.Load() == nil {
				s.lastFallbackStatNano.Store(time.Now().UnixNano())
			}
			return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
		}
	}
	if s.localWriteInFlight.Load() {
		return 0, false
	}
	if !s.tryAcquireWriteSem() {
		return 0, false
	}
	defer s.handoffOrReleaseWriteLeaderFrom(true)
	if s.closed.Load() {
		return 0, false
	}
	if platformSupportsSHMMmap && !s.verifySHMInodeLive() {
		s.refreshStatFDs(true, true, true)
	}
	if hdr, inode, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
		if torn {
			return 0, false
		}
		if valid {
			recheck := dbFileStamp{
				shmExists: true,
				shmInode:  inode,
				shmHasHdr: true,
				shmWords:  hdr,
			}
			known, hasKnown := s.loadKnownStamp()
			if !hasKnown || !stampsMatch(&known, &recheck) {
				s.externalGen.Add(1)
				s.storeKnownStamp(&recheck)
				s.refreshWriteDataVersionLocked()
			}
			if platformSupportsSHMMmap {
				s.lastSHMInodeTick.Store(shmCoarseClockTick.Load())
			}
			return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
		}
	}
	s.ensureStatFDsLocked()
	recheck := s.statDisk()
	if recheck.shmTorn {
		return 0, false
	}
	known, hasKnown := s.loadKnownStamp()
	if !hasKnown || !stampsMatch(&known, &recheck) {
		s.externalGen.Add(1)
		s.storeKnownStamp(&recheck)
		s.refreshWriteDataVersionLocked()
	}
	if !platformSupportsSHMMmap || s.shmMapping.Load() == nil {
		s.lastFallbackStatNano.Store(time.Now().UnixNano())
	}
	if platformSupportsSHMMmap {
		s.lastSHMInodeTick.Store(shmCoarseClockTick.Load())
	}
	return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
}

func (s *Store) AuthCacheGen() (uint64, uint64) {
	extGen, ok := s.syncExternalStamp(cacheDomainAuth)
	if !ok {
		return 0, 0
	}
	return extGen, s.authMutationSeq.Load()
}

func (s *Store) AuthTokensFresh(snapExt, snapAuthSeq uint64) bool {
	if snapExt == 0 || snapAuthSeq == 0 {
		return false
	}
	extGen, ok := s.syncExternalStamp(cacheDomainAuth)
	if !ok {
		return false
	}
	return extGen == snapExt && s.authMutationSeq.Load() == snapAuthSeq
}

func (s *Store) CounselorCasesCacheToken(counselorID string) (extGen, authGen, assignGen, caseGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainAuth | cacheDomainCounselorAssign | cacheDomainCase)
	if !ok {
		return 0, 0, 0, 0, false
	}
	return extGen, s.authGen.Load(), s.counselorAssignGen.Load(), s.caseGen.Load(), true
}

func (s *Store) CounselorCasesCacheTokenFor(counselorID, schoolFilter string) (extGen, authGen, assignVer, scopeCaseVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainAuth | cacheDomainCounselorAssign | cacheDomainCase)
	if !ok {
		return 0, 0, 0, 0, false
	}
	cleanCID := strings.TrimSpace(counselorID)
	assignVer = s.counselorAssignScopedVer(cleanCID)
	cleanSchool := strings.TrimSpace(schoolFilter)
	if cleanSchool != "" {
		scopeCaseVer = s.schoolCasesScopedVer(cleanSchool)
	} else {
		scopeCaseVer = s.caseGen.Load()
	}
	return extGen, s.authGen.Load(), assignVer, scopeCaseVer, true
}

func (s *Store) StudentCasesCacheToken() (extGen, caseGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.caseGen.Load(), true
}

func (s *Store) StudentCasesCacheTokenFor(studentID string) (extGen, studentVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.studentCasesScopedVer(strings.TrimSpace(studentID)), true
}

func (s *Store) CaseDetailCacheTokenFor(caseID string) (extGen, detailVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.caseDetailScopedVer(strings.TrimSpace(caseID)), true
}

func (s *Store) CounselorCaseDetailCacheTokenFor(caseID string) (extGen, detailVer, authGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainCase | cacheDomainAuth)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.caseDetailScopedVer(strings.TrimSpace(caseID)), s.authGen.Load(), true
}

func (s *Store) SchoolCasesCacheToken() (extGen, caseGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.caseGen.Load(), true
}

func (s *Store) SchoolCasesCacheTokenFor(schoolID string) (extGen, schoolCaseVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainCase)
	if !ok {
		return 0, 0, false
	}
	cleanSchool := strings.TrimSpace(schoolID)
	if cleanSchool == "" {
		return extGen, s.caseGen.Load(), true
	}
	return extGen, s.schoolCasesScopedVer(cleanSchool), true
}

func (s *Store) HeatmapCacheToken() (extGen, heatmapGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainHeatmap)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.heatmapGen.Load(), true
}

func (s *Store) HeatmapAndSchoolsCacheToken(schoolID string) (extGen, schoolHeatmapVer, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainHeatmap | cacheDomainSchool)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.schoolHeatmapScopedVer(strings.TrimSpace(schoolID)), s.schoolGen.Load(), true
}

func (s *Store) MoodSummaryCacheToken() (extGen, moodGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.moodGen.Load(), true
}

func (s *Store) MoodSummaryAndSchoolsCacheToken(schoolID, counselorID string) (extGen, schoolMoodVer, schoolGen, assignVer uint64, ok bool) {
	cleanCounselor := strings.TrimSpace(counselorID)
	mask := cacheDomainMood | cacheDomainSchool
	if cleanCounselor != "" {
		mask |= cacheDomainCounselorAssign
	}
	extGen, ok = s.syncExternalStamp(mask)
	if !ok {
		return 0, 0, 0, 0, false
	}
	if cleanCounselor != "" {
		assignVer = s.counselorAssignScopedVer(cleanCounselor)
	}
	return extGen, s.schoolMoodScopedVer(strings.TrimSpace(schoolID)), s.schoolGen.Load(), assignVer, true
}

func (s *Store) FriendsListCacheToken(actorID string) (extGen, authGen, friendGen, userVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
	if !ok {
		return 0, 0, 0, 0, false
	}
	userVer = s.readCache.getUserFriendVer(strings.TrimSpace(actorID))
	return extGen, s.authGen.Load(), s.friendGen.Load(), userVer, true
}

func (s *Store) FriendMessagesCacheToken(friendshipID string) (extGen, authGen, friendGen, msgVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
	if !ok {
		return 0, 0, 0, 0, false
	}
	msgVer = s.readCache.getFriendshipMsgVer(strings.TrimSpace(friendshipID))
	return extGen, s.authGen.Load(), s.friendGen.Load(), msgVer, true
}

func (s *Store) SchoolsCacheToken() (extGen, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainSchool)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.schoolGen.Load(), true
}

func (s *Store) CounselorSchoolsCacheToken() (extGen, schoolGen, assignGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainSchool | cacheDomainCounselorAssign)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.schoolGen.Load(), s.counselorAssignGen.Load(), true
}

func (s *Store) CounselorSchoolsCacheTokenFor(counselorID string) (extGen, schoolGen, assignVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainSchool | cacheDomainCounselorAssign)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.schoolGen.Load(), s.counselorAssignScopedVer(strings.TrimSpace(counselorID)), true
}

func (s *Store) AdminInvitesCacheToken() (extGen, invitesGen, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainInvites | cacheDomainSchool)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.invitesGen.Load(), s.schoolGen.Load(), true
}

func (s *Store) AdminUsersCacheToken() (extGen, adminUsersGen, assignGen, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainAdminUsers | cacheDomainCounselorAssign | cacheDomainSchool)
	if !ok {
		return 0, 0, 0, 0, false
	}
	return extGen, s.adminUsersGen.Load(), s.counselorAssignGen.Load(), s.schoolGen.Load(), true
}

func (s *Store) UserCheckinsCacheToken() (extGen, moodGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.moodGen.Load(), true
}

func (s *Store) UserCheckinsCacheTokenFor(userID string) (extGen, userMoodVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.userMoodScopedVer(strings.TrimSpace(userID)), true
}

func (s *Store) UserWHO5CacheToken() (extGen, who5Gen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainWHO5)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.who5Gen.Load(), true
}

func (s *Store) UserWHO5CacheTokenFor(userID string) (extGen, userWHO5Ver uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(cacheDomainWHO5)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.userWHO5ScopedVer(strings.TrimSpace(userID)), true
}

func (s *Store) studentCasesScopedVer(studentID string) uint64 {
	return s.globalCaseEpoch.Load() + s.readCache.studentCaseVer.get(studentID)
}

func (s *Store) schoolCasesScopedVer(schoolID string) uint64 {
	return s.globalCaseEpoch.Load() + s.readCache.schoolCaseVer.get(schoolID)
}

func (s *Store) caseDetailScopedVer(caseID string) uint64 {
	return s.globalCaseEpoch.Load() + s.readCache.caseDetailVer.get(caseID)
}

func (s *Store) schoolHeatmapScopedVer(schoolID string) uint64 {
	return s.globalHeatmapEpoch.Load() + s.readCache.schoolHeatmapVer.get(schoolID)
}

func (s *Store) userMoodScopedVer(userID string) uint64 {
	return s.globalMoodEpoch.Load() + s.readCache.userMoodVer.get(userID)
}

func (s *Store) schoolMoodScopedVer(schoolID string) uint64 {
	return s.globalMoodEpoch.Load() + s.readCache.schoolMoodVer.get(schoolID)
}

func (s *Store) userWHO5ScopedVer(userID string) uint64 {
	return s.globalWHO5Epoch.Load() + s.readCache.userWHO5Ver.get(userID)
}

func (s *Store) counselorAssignScopedVer(counselorID string) uint64 {
	return s.globalAssignEpoch.Load() + s.readCache.counselorAssign.get(counselorID)
}

func (s *Store) canCommitCacheWriteLocked(domain cacheDomain, snapExt, snapDom uint64, domCounter *atomic.Uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(domain) &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		domCounter.Load() == snapDom
}

func (s *Store) canCommitCacheWrite(domain cacheDomain, snapExt, snapDom uint64, domCounter *atomic.Uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(domain) &&
		s.canCommitCacheWriteLocked(domain, snapExt, snapDom, domCounter)
}

func (s *Store) canCommitScopedWriteLocked(domain cacheDomain, snapExt, snapEpoch uint64, epochCounter *atomic.Uint64, key string, vers *scopedVersionMap, snapScoped uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(domain) &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		epochCounter.Load() == snapEpoch &&
		vers.get(key) == snapScoped
}

func (s *Store) canCommitScopedWrite(domain cacheDomain, snapExt, snapEpoch uint64, epochCounter *atomic.Uint64, key string, vers *scopedVersionMap, snapScoped uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(domain) &&
		s.canCommitScopedWriteLocked(domain, snapExt, snapEpoch, epochCounter, key, vers, snapScoped)
}

func (s *Store) canCommitSchoolAssignedWriteLocked(snapExt, snapSchool, snapAssignEpoch uint64, counselorID string, snapAssignScoped uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(cacheDomainSchool|cacheDomainCounselorAssign) &&
		(s.localWritingMask.Load()&uint32(cacheDomainSchool|cacheDomainCounselorAssign)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.schoolGen.Load() == snapSchool &&
		s.globalAssignEpoch.Load() == snapAssignEpoch &&
		s.readCache.counselorAssign.get(counselorID) == snapAssignScoped
}

func (s *Store) canCommitSchoolAssignedWrite(snapExt, snapSchool, snapAssignEpoch uint64, counselorID string, snapAssignScoped uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(cacheDomainSchool|cacheDomainCounselorAssign) &&
		s.canCommitSchoolAssignedWriteLocked(snapExt, snapSchool, snapAssignEpoch, counselorID, snapAssignScoped)
}

func (s *Store) canCommitAuthCacheWriteLocked(snapExt, snapAuth, snapAuthMut uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(cacheDomainAuth) &&
		(s.localWritingMask.Load()&uint32(cacheDomainAuth)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.authGen.Load() == snapAuth &&
		s.authMutationSeq.Load() == snapAuthMut
}

func (s *Store) canCommitAuthCacheWrite(snapExt, snapAuth, snapAuthMut uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(cacheDomainAuth) &&
		s.canCommitAuthCacheWriteLocked(snapExt, snapAuth, snapAuthMut)
}

func (s *Store) canCommitCacheWritePairLocked(domain cacheDomain, snapExt, snapDom1 uint64, domCounter1 *atomic.Uint64, snapDom2 uint64, domCounter2 *atomic.Uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(domain) &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		domCounter1.Load() == snapDom1 &&
		domCounter2.Load() == snapDom2
}

func (s *Store) canCommitCacheWritePair(domain cacheDomain, snapExt, snapDom1 uint64, domCounter1 *atomic.Uint64, snapDom2 uint64, domCounter2 *atomic.Uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(domain) &&
		s.canCommitCacheWritePairLocked(domain, snapExt, snapDom1, domCounter1, snapDom2, domCounter2)
}

func (s *Store) canCommitCacheWriteTripleLocked(domain cacheDomain, snapExt, snapDom1 uint64, domCounter1 *atomic.Uint64, snapDom2 uint64, domCounter2 *atomic.Uint64, snapDom3 uint64, domCounter3 *atomic.Uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(domain) &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		domCounter1.Load() == snapDom1 &&
		domCounter2.Load() == snapDom2 &&
		domCounter3.Load() == snapDom3
}

func (s *Store) canCommitCacheWriteTriple(domain cacheDomain, snapExt, snapDom1 uint64, domCounter1 *atomic.Uint64, snapDom2 uint64, domCounter2 *atomic.Uint64, snapDom3 uint64, domCounter3 *atomic.Uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(domain) &&
		s.canCommitCacheWriteTripleLocked(domain, snapExt, snapDom1, domCounter1, snapDom2, domCounter2, snapDom3, domCounter3)
}

func (s *Store) canCommitCounselorCasesCacheLocked(snapExt, snapAuth, snapAssignVer, snapCaseEpoch uint64, counselorID string, schoolVers []schoolVersionSnapshot) bool {
	if s.readCache == nil ||
		!s.stampMatchesKnownNoSyscall(cacheDomainAuth|cacheDomainCounselorAssign|cacheDomainCase) ||
		(s.localWritingMask.Load()&uint32(cacheDomainAuth|cacheDomainCounselorAssign|cacheDomainCase)) != 0 ||
		s.externalGen.Load() != snapExt ||
		s.authGen.Load() != snapAuth ||
		s.counselorAssignScopedVer(counselorID) != snapAssignVer ||
		s.globalCaseEpoch.Load() != snapCaseEpoch {
		return false
	}
	for _, sv := range schoolVers {
		if s.readCache.schoolCaseVer.get(sv.schoolID) != sv.ver {
			return false
		}
	}
	return true
}

func (s *Store) canCommitCounselorCasesCache(snapExt, snapAuth, snapAssignVer, snapCaseEpoch uint64, counselorID string, schoolVers []schoolVersionSnapshot) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(cacheDomainAuth|cacheDomainCounselorAssign|cacheDomainCase) &&
		s.canCommitCounselorCasesCacheLocked(snapExt, snapAuth, snapAssignVer, snapCaseEpoch, counselorID, schoolVers)
}

func (s *Store) canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(cacheDomainAuth|cacheDomainFriend) &&
		(s.localWritingMask.Load()&uint32(cacheDomainAuth|cacheDomainFriend)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.authGen.Load() == snapAuth &&
		s.friendGen.Load() == snapFriend
}

func (s *Store) canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(cacheDomainAuth|cacheDomainFriend) &&
		s.canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend)
}

func (s *Store) canCommitFriendshipMetaCacheLocked(snapExt, snapAuth, snapFriend, snapMetaGen uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownNoSyscall(cacheDomainAuth|cacheDomainFriend) &&
		(s.localWritingMask.Load()&uint32(cacheDomainAuth|cacheDomainFriend)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.authGen.Load() == snapAuth &&
		s.friendGen.Load() == snapFriend &&
		s.friendshipMetaGen.Load() == snapMetaGen
}

func (s *Store) canCommitFriendshipMetaCache(snapExt, snapAuth, snapFriend, snapMetaGen uint64) bool {
	return s.readCache != nil &&
		s.stampMatchesKnownForDomain(cacheDomainAuth|cacheDomainFriend) &&
		s.canCommitFriendshipMetaCacheLocked(snapExt, snapAuth, snapFriend, snapMetaGen)
}

func (s *Store) bumpDomains(domains cacheDomain) {
	if domains&cacheDomainAuth != 0 {
		s.authGen.Add(1)
		s.authMutationSeq.Add(1)
	}
	if domains&(cacheDomainAuth|cacheDomainPasscode) != 0 {
		s.passcodeGen.Add(1)
	}
	if domains&cacheDomainCase != 0 {
		s.caseGen.Add(1)
	}
	if domains&cacheDomainHeatmap != 0 {
		s.heatmapGen.Add(1)
	}
	if domains&cacheDomainMood != 0 {
		s.moodGen.Add(1)
	}
	if domains&cacheDomainWHO5 != 0 {
		s.who5Gen.Add(1)
	}
	if domains&cacheDomainFriend != 0 {
		s.friendGen.Add(1)
		s.friendshipMetaGen.Add(1)
	}
	if domains&cacheDomainSchool != 0 {
		s.schoolGen.Add(1)
	}
	if domains&cacheDomainCounselorAssign != 0 {
		s.counselorAssignGen.Add(1)
	}
	if domains&cacheDomainInvites != 0 {
		s.invitesGen.Add(1)
	}
	if domains&cacheDomainAdminUsers != 0 {
		s.adminUsersGen.Add(1)
	}
	if domains&cacheDomainAudit != 0 {
		s.auditGen.Add(1)
	}
}

func (s *Store) bumpAllGlobalEpochs(domains cacheDomain) {
	if domains&cacheDomainCase != 0 {
		s.globalCaseEpoch.Add(1)
	}
	if domains&cacheDomainHeatmap != 0 {
		s.globalHeatmapEpoch.Add(1)
	}
	if domains&cacheDomainMood != 0 {
		s.globalMoodEpoch.Add(1)
	}
	if domains&cacheDomainWHO5 != 0 {
		s.globalWHO5Epoch.Add(1)
	}
	if domains&cacheDomainSchool != 0 {
		s.globalSchoolEpoch.Add(1)
	}
	if domains&cacheDomainCounselorAssign != 0 {
		s.globalAssignEpoch.Add(1)
	}
}

func (c *storeReadCache) getAuth(tokenDigest [sha256.Size]byte, extGen, authGen uint64) (cachedAuthEntry, bool) {
	shard := &c.authShards[tokenDigest[0]&(authCacheShardCount-1)]
	raw, ok := shard.entries.Load(tokenDigest)
	if !ok {
		return cachedAuthEntry{}, false
	}
	slot := raw.(*clockCacheEntry[cachedAuthEntry])
	entry := &slot.entry
	if entry.extGen != extGen || entry.authGen != authGen {
		return cachedAuthEntry{}, false
	}
	if entry.userVersionCounter != nil && entry.userVersionCounter.Load() != entry.userVer {
		return cachedAuthEntry{}, false
	}
	markClockReferenced(&slot.referenced)
	return *entry, true
}

func (c *storeReadCache) putAuth(tokenDigest [sha256.Size]byte, entry cachedAuthEntry, now time.Time, canCommit func() bool) {
	if entry.expiresAtNano == 0 && !entry.expiresAt.IsZero() {
		entry.expiresAtNano = entry.expiresAt.UnixNano()
	}
	versionCounter := c.userAuthVer.counterFor(entry.user.ID)
	entry.userVersionCounter = versionCounter
	entry.userVer = versionCounter.Load()
	shard := &c.authShards[tokenDigest[0]&(authCacheShardCount-1)]
	shard.evictMu.Lock()
	if versionCounter.Load() != entry.userVer || (canCommit != nil && !canCommit()) {
		shard.evictMu.Unlock()
		return
	}
	if shard.genExt != entry.extGen || shard.genAuth != entry.authGen {
		shard.entries.Clear()
		shard.count.Store(0)
		shard.genExt = entry.extGen
		shard.genAuth = entry.authGen
	} else if shard.count.Load() >= maxAuthCachePerShard {
		if _, exists := shard.entries.Load(tokenDigest); !exists {
			shard.entries.Range(func(k, v any) bool {
				existing := &v.(*clockCacheEntry[cachedAuthEntry]).entry
				staleUser := existing.userVersionCounter != nil && existing.userVersionCounter.Load() != existing.userVer
				if staleUser || existing.extGen != entry.extGen || existing.authGen != entry.authGen || !now.Before(existing.expiresAt) {
					if _, loaded := shard.entries.LoadAndDelete(k); loaded {
						shard.count.Add(-1)
					}
				}
				return true
			})
			if shard.count.Load() >= maxAuthCachePerShard {
				toEvict := max(1, maxAuthCachePerShard/4)
				shard.entries.Range(func(k, v any) bool {
					slot := v.(*clockCacheEntry[cachedAuthEntry])
					if slot.referenced.Load() {
						return true
					}
					if _, loaded := shard.entries.LoadAndDelete(k); loaded {
						shard.count.Add(-1)
						toEvict--
					}
					return toEvict > 0 || shard.count.Load() >= maxAuthCachePerShard
				})
				if shard.count.Load() >= maxAuthCachePerShard {
					shard.entries.Range(func(_, v any) bool {
						v.(*clockCacheEntry[cachedAuthEntry]).referenced.Store(false)
						return true
					})
					shard.entries.Range(func(k, _ any) bool {
						if _, loaded := shard.entries.LoadAndDelete(k); loaded {
							shard.count.Add(-1)
							toEvict--
						}
						return toEvict > 0 || shard.count.Load() >= maxAuthCachePerShard
					})
				}
			}
		}
	}
	stored := &clockCacheEntry[cachedAuthEntry]{entry: entry}
	if _, loaded := shard.entries.Swap(tokenDigest, stored); !loaded {
		shard.count.Add(1)
	}
	shard.evictMu.Unlock()
}

func (c *storeReadCache) evictAuthToken(tokenDigest [sha256.Size]byte) {
	if c == nil {
		return
	}
	shard := &c.authShards[tokenDigest[0]&(authCacheShardCount-1)]
	shard.evictMu.Lock()
	if _, loaded := shard.entries.LoadAndDelete(tokenDigest); loaded {
		shard.count.Add(-1)
	}
	shard.evictMu.Unlock()
}

func (c *storeReadCache) evictAuthUser(userID string) {
	if c == nil || userID == "" {
		return
	}
	c.userAuthVer.bump(userID)
}

func (c *storeReadCache) getFriendCode(code string, extGen, authGen uint64) (activeStudentProfile, bool) {
	shard := &c.friendCodeShards[stringShardIndex(code, friendCodeCacheShardCount-1)]
	raw, ok := shard.entries.Load(code)
	if !ok {
		return activeStudentProfile{}, false
	}
	entry := raw.(*cachedFriendCodeEntry)
	if entry.extGen != extGen || entry.authGen != authGen {
		return activeStudentProfile{}, false
	}
	return entry.profile, true
}

func (c *storeReadCache) putFriendCode(code string, entry cachedFriendCodeEntry, canCommit func() bool) {
	shard := &c.friendCodeShards[stringShardIndex(code, friendCodeCacheShardCount-1)]
	shard.evictMu.Lock()
	if canCommit != nil && !canCommit() {
		shard.evictMu.Unlock()
		return
	}
	if shard.genExt != entry.extGen || shard.genAuth != entry.authGen {
		shard.entries.Clear()
		shard.count.Store(0)
		shard.genExt = entry.extGen
		shard.genAuth = entry.authGen
	} else if shard.count.Load() >= maxFriendCodePerShard {
		if _, exists := shard.entries.Load(code); !exists {
			shard.entries.Range(func(k, v any) bool {
				existing := v.(*cachedFriendCodeEntry)
				if existing.extGen != entry.extGen || existing.authGen != entry.authGen {
					if _, loaded := shard.entries.LoadAndDelete(k); loaded {
						shard.count.Add(-1)
					}
				}
				return true
			})
			if shard.count.Load() >= maxFriendCodePerShard {
				toEvict := max(1, maxFriendCodePerShard/4)
				shard.entries.Range(func(k, _ any) bool {
					if _, loaded := shard.entries.LoadAndDelete(k); loaded {
						shard.count.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := shard.entries.Swap(code, &stored); !loaded {
		shard.count.Add(1)
	}
	shard.evictMu.Unlock()
}

func (c *storeReadCache) getFriendPair(key friendPairKey, extGen, friendGen, lowVer, highVer uint64) (cachedFriendPairEntry, bool) {
	shard := &c.friendPairShards[friendPairShardIndex(key.lowID, key.highID, friendPairCacheShardCount-1)]
	raw, ok := shard.entries.Load(key)
	if !ok {
		return cachedFriendPairEntry{}, false
	}
	entry := raw.(*cachedFriendPairEntry)
	if entry.extGen != extGen || entry.friendGen != friendGen || entry.lowVer != lowVer || entry.highVer != highVer {
		return cachedFriendPairEntry{}, false
	}
	return *entry, true
}

func (c *storeReadCache) putFriendPair(key friendPairKey, entry cachedFriendPairEntry, canCommit func() bool) {
	shard := &c.friendPairShards[friendPairShardIndex(key.lowID, key.highID, friendPairCacheShardCount-1)]
	shard.evictMu.Lock()
	if canCommit != nil && !canCommit() {
		shard.evictMu.Unlock()
		return
	}
	if shard.genExt != entry.extGen || shard.genFriend != entry.friendGen {
		shard.entries.Clear()
		shard.count.Store(0)
		shard.genExt = entry.extGen
		shard.genFriend = entry.friendGen
	} else if shard.count.Load() >= maxFriendPairPerShard {
		if _, exists := shard.entries.Load(key); !exists {
			shard.entries.Range(func(k, v any) bool {
				existing := v.(*cachedFriendPairEntry)
				pk := k.(friendPairKey)
				if existing.extGen != entry.extGen ||
					existing.friendGen != entry.friendGen ||
					existing.lowVer != c.userFriendVer.get(pk.lowID) ||
					existing.highVer != c.userFriendVer.get(pk.highID) {
					if _, loaded := shard.entries.LoadAndDelete(k); loaded {
						shard.count.Add(-1)
					}
				}
				return true
			})
			if shard.count.Load() >= maxFriendPairPerShard {
				toEvict := max(1, maxFriendPairPerShard/4)
				shard.entries.Range(func(k, _ any) bool {
					if _, loaded := shard.entries.LoadAndDelete(k); loaded {
						shard.count.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := shard.entries.Swap(key, &stored); !loaded {
		shard.count.Add(1)
	}
	shard.evictMu.Unlock()
}

func (c *storeReadCache) getHeatmapEntry(key schoolDaysCacheKey, extGen, heatmapEpoch, schoolHeatmapVer uint64, cutoff string) (*cachedHeatmapEntry, bool) {
	raw, ok := c.heatmapsMap.Load(key)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedHeatmapEntry)
	if entry.extGen != extGen || entry.heatmapEpoch != heatmapEpoch || entry.schoolHeatmapVer != schoolHeatmapVer {
		return nil, false
	}
	if cutoff < entry.cachedCutoff || (entry.earliestCreatedAt != "" && cutoff > entry.earliestCreatedAt) {
		return nil, false
	}
	return entry, true
}

func (c *storeReadCache) getHeatmap(key schoolDaysCacheKey, extGen, heatmapEpoch, schoolHeatmapVer uint64, cutoff string) (SchoolHeatmap, bool) {
	entry, ok := c.getHeatmapEntry(key, extGen, heatmapEpoch, schoolHeatmapVer, cutoff)
	if !ok {
		return SchoolHeatmap{}, false
	}
	return cloneHeatmap(entry.heatmap), true
}

func (c *storeReadCache) getHeatmapView(key schoolDaysCacheKey, extGen, heatmapEpoch, schoolHeatmapVer uint64, cutoff string) (SchoolHeatmap, bool) {
	entry, ok := c.getHeatmapEntry(key, extGen, heatmapEpoch, schoolHeatmapVer, cutoff)
	if !ok {
		return SchoolHeatmap{}, false
	}
	return entry.heatmap, true
}

func (c *storeReadCache) putHeatmap(key schoolDaysCacheKey, entry cachedHeatmapEntry, canCommit func() bool) {
	c.storeHeatmap(key, entry, false, canCommit)
}

func (c *storeReadCache) putHeatmapOwned(key schoolDaysCacheKey, entry cachedHeatmapEntry, canCommit func() bool) {
	c.storeHeatmap(key, entry, true, canCommit)
}

func (c *storeReadCache) storeHeatmap(key schoolDaysCacheKey, entry cachedHeatmapEntry, owned bool, canCommit func() bool) {
	if owned {
		entry.heatmap = trimOwnedHeatmap(entry.heatmap)
	} else {
		entry.heatmap = cloneHeatmap(entry.heatmap)
	}
	c.heatmapsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.heatmapsEvictMu.Unlock()
		return
	}
	if c.heatmapGenExt != entry.extGen {
		c.heatmapsMap.Clear()
		c.heatmapsCount.Store(0)
		c.heatmapGenExt = entry.extGen
	} else if c.heatmapsCount.Load() >= maxHeatmapCacheEntries {
		if _, exists := c.heatmapsMap.Load(key); !exists {
			c.heatmapsMap.Range(func(k, v any) bool {
				existing := v.(*cachedHeatmapEntry)
				hk := k.(schoolDaysCacheKey)
				if existing.extGen != entry.extGen ||
					existing.heatmapEpoch != entry.heatmapEpoch ||
					existing.schoolHeatmapVer != c.schoolHeatmapVer.get(hk.schoolID) {
					if _, loaded := c.heatmapsMap.LoadAndDelete(k); loaded {
						c.heatmapsCount.Add(-1)
					}
				}
				return true
			})
			if c.heatmapsCount.Load() >= maxHeatmapCacheEntries {
				toEvict := max(1, maxHeatmapCacheEntries/4)
				c.heatmapsMap.Range(func(k, _ any) bool {
					if _, loaded := c.heatmapsMap.LoadAndDelete(k); loaded {
						c.heatmapsCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.heatmapsMap.Swap(key, &stored); !loaded {
		c.heatmapsCount.Add(1)
	}
	c.heatmapsEvictMu.Unlock()
}

func (c *storeReadCache) getMoodSummaryEntry(key schoolDaysCacheKey, extGen, moodEpoch, schoolMoodVer uint64, cutoff string) (*cachedMoodSummaryEntry, bool) {
	raw, ok := c.moodSummariesMap.Load(key)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedMoodSummaryEntry)
	if entry.extGen != extGen || entry.moodEpoch != moodEpoch || entry.schoolMoodVer != schoolMoodVer {
		return nil, false
	}
	if cutoff < entry.cachedCutoff || (entry.earliestCreatedAt != "" && cutoff > entry.earliestCreatedAt) {
		return nil, false
	}
	return entry, true
}

func (c *storeReadCache) getMoodSummary(key schoolDaysCacheKey, extGen, moodEpoch, schoolMoodVer uint64, cutoff string) (SchoolMoodSummary, bool) {
	entry, ok := c.getMoodSummaryEntry(key, extGen, moodEpoch, schoolMoodVer, cutoff)
	if !ok {
		return SchoolMoodSummary{}, false
	}
	return cloneMoodSummary(entry.summary), true
}

func (c *storeReadCache) getMoodSummaryView(key schoolDaysCacheKey, extGen, moodEpoch, schoolMoodVer uint64, cutoff string) (SchoolMoodSummary, bool) {
	entry, ok := c.getMoodSummaryEntry(key, extGen, moodEpoch, schoolMoodVer, cutoff)
	if !ok {
		return SchoolMoodSummary{}, false
	}
	return entry.summary, true
}

func (c *storeReadCache) putMoodSummary(key schoolDaysCacheKey, entry cachedMoodSummaryEntry, canCommit func() bool) {
	c.storeMoodSummary(key, entry, false, canCommit)
}

func (c *storeReadCache) putMoodSummaryOwned(key schoolDaysCacheKey, entry cachedMoodSummaryEntry, canCommit func() bool) {
	c.storeMoodSummary(key, entry, true, canCommit)
}

func (c *storeReadCache) storeMoodSummary(key schoolDaysCacheKey, entry cachedMoodSummaryEntry, owned bool, canCommit func() bool) {
	if owned {
		entry.summary = trimOwnedMoodSummary(entry.summary)
	} else {
		entry.summary = cloneMoodSummary(entry.summary)
	}
	c.moodEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.moodEvictMu.Unlock()
		return
	}
	if c.moodGenExt != entry.extGen {
		c.moodSummariesMap.Clear()
		c.moodSummariesCount.Store(0)
		c.moodGenExt = entry.extGen
	} else if c.moodSummariesCount.Load() >= maxMoodCacheEntries {
		if _, exists := c.moodSummariesMap.Load(key); !exists {
			c.moodSummariesMap.Range(func(k, v any) bool {
				existing := v.(*cachedMoodSummaryEntry)
				mk := k.(schoolDaysCacheKey)
				if existing.extGen != entry.extGen ||
					existing.moodEpoch != entry.moodEpoch ||
					existing.schoolMoodVer != c.schoolMoodVer.get(mk.schoolID) {
					if _, loaded := c.moodSummariesMap.LoadAndDelete(k); loaded {
						c.moodSummariesCount.Add(-1)
					}
				}
				return true
			})
			if c.moodSummariesCount.Load() >= maxMoodCacheEntries {
				toEvict := max(1, maxMoodCacheEntries/4)
				c.moodSummariesMap.Range(func(k, _ any) bool {
					if _, loaded := c.moodSummariesMap.LoadAndDelete(k); loaded {
						c.moodSummariesCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.moodSummariesMap.Swap(key, &stored); !loaded {
		c.moodSummariesCount.Add(1)
	}
	c.moodEvictMu.Unlock()
}

func (c *storeReadCache) getMoodCheckinsEntry(key userLimitCacheKey, extGen, moodEpoch, userMoodVer uint64) (*cachedMoodCheckinsEntry, bool) {
	raw, ok := c.moodCheckinsMap.Load(key)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedMoodCheckinsEntry)
	if entry.extGen != extGen || entry.moodEpoch != moodEpoch || entry.userMoodVer != userMoodVer {
		return nil, false
	}
	markClockReferenced(&entry.referenced)
	return entry, true
}

func (c *storeReadCache) getMoodCheckins(key userLimitCacheKey, extGen, moodEpoch, userMoodVer uint64) ([]MoodCheckin, bool) {
	entry, ok := c.getMoodCheckinsEntry(key, extGen, moodEpoch, userMoodVer)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.checkins), true
}

func (c *storeReadCache) getMoodCheckinsView(key userLimitCacheKey, extGen, moodEpoch, userMoodVer uint64) ([]MoodCheckin, bool) {
	entry, ok := c.getMoodCheckinsEntry(key, extGen, moodEpoch, userMoodVer)
	if !ok {
		return nil, false
	}
	return entry.checkins, true
}

func (c *storeReadCache) putMoodCheckins(key userLimitCacheKey, extGen, moodEpoch, userMoodVer uint64, checkins []MoodCheckin, canCommit func() bool) {
	c.storeMoodCheckins(key, extGen, moodEpoch, userMoodVer, checkins, false, canCommit)
}

func (c *storeReadCache) putMoodCheckinsOwned(key userLimitCacheKey, extGen, moodEpoch, userMoodVer uint64, checkins []MoodCheckin, canCommit func() bool) {
	c.storeMoodCheckins(key, extGen, moodEpoch, userMoodVer, checkins, true, canCommit)
}

func (c *storeReadCache) storeMoodCheckins(key userLimitCacheKey, extGen, moodEpoch, userMoodVer uint64, checkins []MoodCheckin, owned bool, canCommit func() bool) {
	sizeBytes := estimateMoodCheckinsBytes(checkins)
	if sizeBytes > maxMoodCheckinsEntryBytes {
		return
	}
	storedCheckins := checkins
	if owned {
		storedCheckins = trimOwnedSlice(checkins)
	} else {
		storedCheckins = cloneSliceNonNil(checkins)
	}
	stored := &cachedMoodCheckinsEntry{
		extGen:      extGen,
		moodEpoch:   moodEpoch,
		userMoodVer: userMoodVer,
		sizeBytes:   sizeBytes,
		checkins:    storedCheckins,
	}
	c.moodCheckinsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.moodCheckinsEvictMu.Unlock()
		return
	}
	if c.moodCheckinsGenExt != extGen {
		c.moodCheckinsMap.Clear()
		c.moodCheckinsCount.Store(0)
		c.moodCheckinsBytes.Store(0)
		c.moodCheckinsGenExt = extGen
	} else {
		var prevBytes int64
		prev, exists := c.moodCheckinsMap.Load(key)
		if exists {
			prevBytes = int64(prev.(*cachedMoodCheckinsEntry).sizeBytes)
		}
		projectedCount := c.moodCheckinsCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.moodCheckinsBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxMoodCheckinsEntries || projectedBytes > maxMoodCheckinsBytes {
			evictByteBoundedSyncMap(
				&c.moodCheckinsMap,
				&c.moodCheckinsCount,
				&c.moodCheckinsBytes,
				key,
				exists,
				prevBytes,
				sizeBytes,
				maxMoodCheckinsEntries,
				maxMoodCheckinsBytes,
				func(v any) int { return v.(*cachedMoodCheckinsEntry).sizeBytes },
				func(k, v any) bool {
					existing := v.(*cachedMoodCheckinsEntry)
					uk := k.(userLimitCacheKey)
					return existing.extGen != extGen || existing.moodEpoch != moodEpoch || existing.userMoodVer != c.userMoodVer.get(uk.userID)
				},
				func(v any) *atomic.Bool { return &v.(*cachedMoodCheckinsEntry).referenced },
			)
		}
	}
	if prev, loaded := c.moodCheckinsMap.Swap(key, stored); !loaded {
		c.moodCheckinsCount.Add(1)
		c.moodCheckinsBytes.Add(int64(sizeBytes))
	} else {
		c.moodCheckinsBytes.Add(int64(sizeBytes) - int64(prev.(*cachedMoodCheckinsEntry).sizeBytes))
	}
	c.moodCheckinsEvictMu.Unlock()
}

func (c *storeReadCache) getWHO5Entry(key userLimitCacheKey, extGen, who5Epoch, userWHO5Ver uint64) (*cachedWHO5Entry, bool) {
	raw, ok := c.who5Map.Load(key)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedWHO5Entry)
	if entry.extGen != extGen || entry.who5Epoch != who5Epoch || entry.userWHO5Ver != userWHO5Ver {
		return nil, false
	}
	markClockReferenced(&entry.referenced)
	return entry, true
}

func (c *storeReadCache) getWHO5Assessments(key userLimitCacheKey, extGen, who5Epoch, userWHO5Ver uint64) ([]WHO5Assessment, bool) {
	entry, ok := c.getWHO5Entry(key, extGen, who5Epoch, userWHO5Ver)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.assessments), true
}

func (c *storeReadCache) getWHO5AssessmentsView(key userLimitCacheKey, extGen, who5Epoch, userWHO5Ver uint64) ([]WHO5Assessment, bool) {
	entry, ok := c.getWHO5Entry(key, extGen, who5Epoch, userWHO5Ver)
	if !ok {
		return nil, false
	}
	return entry.assessments, true
}

func (c *storeReadCache) putWHO5Assessments(key userLimitCacheKey, extGen, who5Epoch, userWHO5Ver uint64, assessments []WHO5Assessment, canCommit func() bool) {
	c.storeWHO5Assessments(key, extGen, who5Epoch, userWHO5Ver, assessments, false, canCommit)
}

func (c *storeReadCache) putWHO5AssessmentsOwned(key userLimitCacheKey, extGen, who5Epoch, userWHO5Ver uint64, assessments []WHO5Assessment, canCommit func() bool) {
	c.storeWHO5Assessments(key, extGen, who5Epoch, userWHO5Ver, assessments, true, canCommit)
}

func (c *storeReadCache) storeWHO5Assessments(key userLimitCacheKey, extGen, who5Epoch, userWHO5Ver uint64, assessments []WHO5Assessment, owned bool, canCommit func() bool) {
	sizeBytes := estimateWHO5Bytes(assessments)
	if sizeBytes > maxWHO5EntryBytes {
		return
	}
	storedAssessments := assessments
	if owned {
		storedAssessments = trimOwnedSlice(assessments)
	} else {
		storedAssessments = cloneSliceNonNil(assessments)
	}
	stored := &cachedWHO5Entry{
		extGen:      extGen,
		who5Epoch:   who5Epoch,
		userWHO5Ver: userWHO5Ver,
		sizeBytes:   sizeBytes,
		assessments: storedAssessments,
	}
	c.who5EvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.who5EvictMu.Unlock()
		return
	}
	if c.who5GenExt != extGen {
		c.who5Map.Clear()
		c.who5Count.Store(0)
		c.who5Bytes.Store(0)
		c.who5GenExt = extGen
	} else {
		var prevBytes int64
		prev, exists := c.who5Map.Load(key)
		if exists {
			prevBytes = int64(prev.(*cachedWHO5Entry).sizeBytes)
		}
		projectedCount := c.who5Count.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.who5Bytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxWHO5Entries || projectedBytes > maxWHO5Bytes {
			evictByteBoundedSyncMap(
				&c.who5Map,
				&c.who5Count,
				&c.who5Bytes,
				key,
				exists,
				prevBytes,
				sizeBytes,
				maxWHO5Entries,
				maxWHO5Bytes,
				func(v any) int { return v.(*cachedWHO5Entry).sizeBytes },
				func(k, v any) bool {
					existing := v.(*cachedWHO5Entry)
					uk := k.(userLimitCacheKey)
					return existing.extGen != extGen || existing.who5Epoch != who5Epoch || existing.userWHO5Ver != c.userWHO5Ver.get(uk.userID)
				},
				func(v any) *atomic.Bool { return &v.(*cachedWHO5Entry).referenced },
			)
		}
	}
	if prev, loaded := c.who5Map.Swap(key, stored); !loaded {
		c.who5Count.Add(1)
		c.who5Bytes.Add(int64(sizeBytes))
	} else {
		c.who5Bytes.Add(int64(sizeBytes) - int64(prev.(*cachedWHO5Entry).sizeBytes))
	}
	c.who5EvictMu.Unlock()
}

func (c *storeReadCache) getCounselorCasesEntry(key counselorCasesCacheKey, extGen, authGen, assignVer, caseEpoch uint64) (*cachedCounselorCasesEntry, bool) {
	raw, ok := c.counselorCasesMap.Load(key)
	if !ok {
		return nil, false
	}
	slot := raw.(*clockCacheEntry[cachedCounselorCasesEntry])
	entry := &slot.entry
	if entry.extGen != extGen || entry.authGen != authGen || entry.assignVer != assignVer || entry.caseEpoch != caseEpoch {
		return nil, false
	}
	for _, sv := range entry.schoolVers {
		if c.schoolCaseVer.get(sv.schoolID) != sv.ver {
			return nil, false
		}
	}
	markClockReferenced(&slot.referenced)
	return entry, true
}

func (c *storeReadCache) getCounselorCases(key counselorCasesCacheKey, extGen, authGen, assignVer, caseEpoch uint64) ([]Case, bool) {
	entry, ok := c.getCounselorCasesEntry(key, extGen, authGen, assignVer, caseEpoch)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.cases), true
}

func (c *storeReadCache) getCounselorCasesView(key counselorCasesCacheKey, extGen, authGen, assignVer, caseEpoch uint64) ([]Case, bool) {
	entry, ok := c.getCounselorCasesEntry(key, extGen, authGen, assignVer, caseEpoch)
	if !ok {
		return nil, false
	}
	return entry.cases, true
}

func (c *storeReadCache) putCounselorCases(key counselorCasesCacheKey, entry cachedCounselorCasesEntry, canCommit func() bool) {
	c.storeCounselorCases(key, entry, false, canCommit)
}

func (c *storeReadCache) putCounselorCasesOwned(key counselorCasesCacheKey, entry cachedCounselorCasesEntry, canCommit func() bool) {
	c.storeCounselorCases(key, entry, true, canCommit)
}

func (c *storeReadCache) storeCounselorCases(key counselorCasesCacheKey, entry cachedCounselorCasesEntry, owned bool, canCommit func() bool) {
	sizeBytes := estimateCasesSliceBytes(entry.cases)
	if sizeBytes > maxCounselorCasesEntryBytes {
		return
	}
	entry.sizeBytes = sizeBytes
	if owned {
		entry.cases = trimOwnedSlice(entry.cases)
	} else {
		entry.cases = cloneSliceNonNil(entry.cases)
	}
	c.counselorCasesEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.counselorCasesEvictMu.Unlock()
		return
	}
	if c.counselorCasesGenExt != entry.extGen || c.counselorCasesGenAuth != entry.authGen {
		c.counselorCasesMap.Clear()
		c.counselorCasesCount.Store(0)
		c.counselorCasesBytes.Store(0)
		c.counselorCasesGenExt = entry.extGen
		c.counselorCasesGenAuth = entry.authGen
	} else {
		var prevBytes int64
		prev, exists := c.counselorCasesMap.Load(key)
		if exists {
			prevBytes = int64(prev.(*clockCacheEntry[cachedCounselorCasesEntry]).entry.sizeBytes)
		}
		projectedCount := c.counselorCasesCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.counselorCasesBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxCounselorCasesEntries || projectedBytes > maxCounselorCasesBytes {
			evictByteBoundedSyncMap(
				&c.counselorCasesMap,
				&c.counselorCasesCount,
				&c.counselorCasesBytes,
				key,
				exists,
				prevBytes,
				sizeBytes,
				maxCounselorCasesEntries,
				maxCounselorCasesBytes,
				func(v any) int { return v.(*clockCacheEntry[cachedCounselorCasesEntry]).entry.sizeBytes },
				func(_, v any) bool {
					existing := &v.(*clockCacheEntry[cachedCounselorCasesEntry]).entry
					if existing.extGen != entry.extGen || existing.authGen != entry.authGen || existing.caseEpoch != entry.caseEpoch {
						return true
					}
					for _, sv := range existing.schoolVers {
						if c.schoolCaseVer.get(sv.schoolID) != sv.ver {
							return true
						}
					}
					return false
				},
				func(v any) *atomic.Bool { return &v.(*clockCacheEntry[cachedCounselorCasesEntry]).referenced },
			)
		}
	}
	stored := &clockCacheEntry[cachedCounselorCasesEntry]{entry: entry}
	if prev, loaded := c.counselorCasesMap.Swap(key, stored); !loaded {
		c.counselorCasesCount.Add(1)
		c.counselorCasesBytes.Add(int64(sizeBytes))
	} else {
		c.counselorCasesBytes.Add(int64(sizeBytes) - int64(prev.(*clockCacheEntry[cachedCounselorCasesEntry]).entry.sizeBytes))
	}
	c.counselorCasesEvictMu.Unlock()
}

func (c *storeReadCache) getStudentCasesEntry(studentID string, extGen, caseEpoch, studentVer uint64) (*cachedCasesSliceEntry, bool) {
	raw, ok := c.studentCasesMap.Load(studentID)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedCasesSliceEntry)
	if entry.extGen != extGen || entry.caseEpoch != caseEpoch || entry.scopedVer != studentVer {
		return nil, false
	}
	markClockReferenced(&entry.referenced)
	return entry, true
}

func (c *storeReadCache) getStudentCases(studentID string, extGen, caseEpoch, studentVer uint64) ([]Case, bool) {
	entry, ok := c.getStudentCasesEntry(studentID, extGen, caseEpoch, studentVer)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.cases), true
}

func (c *storeReadCache) getStudentCasesView(studentID string, extGen, caseEpoch, studentVer uint64) ([]Case, bool) {
	entry, ok := c.getStudentCasesEntry(studentID, extGen, caseEpoch, studentVer)
	if !ok {
		return nil, false
	}
	return entry.cases, true
}

func (c *storeReadCache) putStudentCases(studentID string, extGen, caseEpoch, studentVer uint64, cases []Case, canCommit func() bool) {
	c.storeStudentCases(studentID, extGen, caseEpoch, studentVer, cases, false, canCommit)
}

func (c *storeReadCache) putStudentCasesOwned(studentID string, extGen, caseEpoch, studentVer uint64, cases []Case, canCommit func() bool) {
	c.storeStudentCases(studentID, extGen, caseEpoch, studentVer, cases, true, canCommit)
}

func (c *storeReadCache) storeStudentCases(studentID string, extGen, caseEpoch, studentVer uint64, cases []Case, owned bool, canCommit func() bool) {
	sizeBytes := estimateCasesSliceBytes(cases)
	if sizeBytes > maxStudentCasesEntryBytes {
		return
	}
	storedCases := cases
	if owned {
		storedCases = trimOwnedSlice(cases)
	} else {
		storedCases = cloneSliceNonNil(cases)
	}
	stored := &cachedCasesSliceEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		scopedVer: studentVer,
		sizeBytes: sizeBytes,
		cases:     storedCases,
	}
	c.studentCasesEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.studentCasesEvictMu.Unlock()
		return
	}
	if c.studentCasesGenExt != extGen {
		c.studentCasesMap.Clear()
		c.studentCasesCount.Store(0)
		c.studentCasesBytes.Store(0)
		c.studentCasesGenExt = extGen
	} else {
		var prevBytes int64
		prev, exists := c.studentCasesMap.Load(studentID)
		if exists {
			prevBytes = int64(prev.(*cachedCasesSliceEntry).sizeBytes)
		}
		projectedCount := c.studentCasesCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.studentCasesBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxStudentCasesEntries || projectedBytes > maxStudentCasesBytes {
			evictByteBoundedSyncMap(
				&c.studentCasesMap,
				&c.studentCasesCount,
				&c.studentCasesBytes,
				studentID,
				exists,
				prevBytes,
				sizeBytes,
				maxStudentCasesEntries,
				maxStudentCasesBytes,
				func(v any) int { return v.(*cachedCasesSliceEntry).sizeBytes },
				func(k, v any) bool {
					existing := v.(*cachedCasesSliceEntry)
					sid := k.(string)
					return existing.extGen != extGen || existing.caseEpoch != caseEpoch || existing.scopedVer != c.studentCaseVer.get(sid)
				},
				func(v any) *atomic.Bool { return &v.(*cachedCasesSliceEntry).referenced },
			)
		}
	}
	if prev, loaded := c.studentCasesMap.Swap(studentID, stored); !loaded {
		c.studentCasesCount.Add(1)
		c.studentCasesBytes.Add(int64(sizeBytes))
	} else {
		c.studentCasesBytes.Add(int64(sizeBytes) - int64(prev.(*cachedCasesSliceEntry).sizeBytes))
	}
	c.studentCasesEvictMu.Unlock()
}

func (c *storeReadCache) getSchoolEscalatedEntry(targetSchool string, extGen, caseEpoch, scopedVer, caseGen uint64) (*cachedCasesSliceEntry, bool) {
	raw, ok := c.schoolEscalatedMap.Load(targetSchool)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedCasesSliceEntry)
	if entry.extGen != extGen || entry.caseEpoch != caseEpoch {
		return nil, false
	}
	if targetSchool != "" {
		if entry.scopedVer != scopedVer {
			return nil, false
		}
	} else if entry.caseGen != caseGen {
		return nil, false
	}
	markClockReferenced(&entry.referenced)
	return entry, true
}

func (c *storeReadCache) getSchoolEscalatedCases(targetSchool string, extGen, caseEpoch, scopedVer, caseGen uint64) ([]Case, bool) {
	entry, ok := c.getSchoolEscalatedEntry(targetSchool, extGen, caseEpoch, scopedVer, caseGen)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.cases), true
}

func (c *storeReadCache) getSchoolEscalatedCasesView(targetSchool string, extGen, caseEpoch, scopedVer, caseGen uint64) ([]Case, bool) {
	entry, ok := c.getSchoolEscalatedEntry(targetSchool, extGen, caseEpoch, scopedVer, caseGen)
	if !ok {
		return nil, false
	}
	return entry.cases, true
}

func (c *storeReadCache) putSchoolEscalatedCases(targetSchool string, extGen, caseEpoch, scopedVer, caseGen uint64, cases []Case, canCommit func() bool) {
	c.storeSchoolEscalatedCases(targetSchool, extGen, caseEpoch, scopedVer, caseGen, cases, false, canCommit)
}

func (c *storeReadCache) putSchoolEscalatedCasesOwned(targetSchool string, extGen, caseEpoch, scopedVer, caseGen uint64, cases []Case, canCommit func() bool) {
	c.storeSchoolEscalatedCases(targetSchool, extGen, caseEpoch, scopedVer, caseGen, cases, true, canCommit)
}

func (c *storeReadCache) storeSchoolEscalatedCases(targetSchool string, extGen, caseEpoch, scopedVer, caseGen uint64, cases []Case, owned bool, canCommit func() bool) {
	sizeBytes := estimateCasesSliceBytes(cases)
	if sizeBytes > maxSchoolEscalatedEntryBytes {
		return
	}
	storedCases := cases
	if owned {
		storedCases = trimOwnedSlice(cases)
	} else {
		storedCases = cloneSliceNonNil(cases)
	}
	stored := &cachedCasesSliceEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		scopedVer: scopedVer,
		caseGen:   caseGen,
		sizeBytes: sizeBytes,
		cases:     storedCases,
	}
	c.schoolEscalatedEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.schoolEscalatedEvictMu.Unlock()
		return
	}
	if c.schoolEscalatedGenExt != extGen {
		c.schoolEscalatedMap.Clear()
		c.schoolEscalatedCount.Store(0)
		c.schoolEscalatedBytes.Store(0)
		c.schoolEscalatedGenExt = extGen
	} else {
		var prevBytes int64
		prev, exists := c.schoolEscalatedMap.Load(targetSchool)
		if exists {
			prevBytes = int64(prev.(*cachedCasesSliceEntry).sizeBytes)
		}
		projectedCount := c.schoolEscalatedCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.schoolEscalatedBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxSchoolEscalatedEntries || projectedBytes > maxSchoolEscalatedBytes {
			evictByteBoundedSyncMap(
				&c.schoolEscalatedMap,
				&c.schoolEscalatedCount,
				&c.schoolEscalatedBytes,
				targetSchool,
				exists,
				prevBytes,
				sizeBytes,
				maxSchoolEscalatedEntries,
				maxSchoolEscalatedBytes,
				func(v any) int { return v.(*cachedCasesSliceEntry).sizeBytes },
				func(k, v any) bool {
					existing := v.(*cachedCasesSliceEntry)
					if existing.extGen != extGen || existing.caseEpoch != caseEpoch {
						return true
					}
					sk := k.(string)
					if sk != "" {
						return existing.scopedVer != c.schoolCaseVer.get(sk)
					}
					return caseGen != 0 && existing.caseGen != caseGen
				},
				func(v any) *atomic.Bool { return &v.(*cachedCasesSliceEntry).referenced },
			)
		}
	}
	if prev, loaded := c.schoolEscalatedMap.Swap(targetSchool, stored); !loaded {
		c.schoolEscalatedCount.Add(1)
		c.schoolEscalatedBytes.Add(int64(sizeBytes))
	} else {
		c.schoolEscalatedBytes.Add(int64(sizeBytes) - int64(prev.(*cachedCasesSliceEntry).sizeBytes))
	}
	c.schoolEscalatedEvictMu.Unlock()
}

func (c *storeReadCache) getStudentCaseDetailEntry(key studentCaseDetailCacheKey, extGen, caseEpoch, caseVer uint64) (*cachedStudentCaseDetailEntry, bool) {
	raw, ok := c.studentCaseDetailsMap.Load(key)
	if !ok {
		return nil, false
	}
	slot := raw.(*clockCacheEntry[cachedStudentCaseDetailEntry])
	entry := &slot.entry
	if entry.extGen != extGen || entry.caseEpoch != caseEpoch || entry.caseVer != caseVer {
		return nil, false
	}
	markClockReferenced(&slot.referenced)
	return entry, true
}

func (c *storeReadCache) getStudentCaseDetail(key studentCaseDetailCacheKey, extGen, caseEpoch, caseVer uint64) (CaseDetail, bool) {
	entry, ok := c.getStudentCaseDetailEntry(key, extGen, caseEpoch, caseVer)
	if !ok {
		return CaseDetail{}, false
	}
	return cloneCaseDetail(entry.detail), true
}

func (c *storeReadCache) getStudentCaseDetailView(key studentCaseDetailCacheKey, extGen, caseEpoch, caseVer uint64) (CaseDetail, bool) {
	entry, ok := c.getStudentCaseDetailEntry(key, extGen, caseEpoch, caseVer)
	if !ok {
		return CaseDetail{}, false
	}
	return entry.detail, true
}

func (c *storeReadCache) putStudentCaseDetail(key studentCaseDetailCacheKey, entry cachedStudentCaseDetailEntry, canCommit func() bool) {
	c.storeStudentCaseDetail(key, entry, false, canCommit)
}

func (c *storeReadCache) putStudentCaseDetailOwned(key studentCaseDetailCacheKey, entry cachedStudentCaseDetailEntry, canCommit func() bool) {
	c.storeStudentCaseDetail(key, entry, true, canCommit)
}

func (c *storeReadCache) storeStudentCaseDetail(key studentCaseDetailCacheKey, entry cachedStudentCaseDetailEntry, owned bool, canCommit func() bool) {
	sizeBytes := estimateCaseDetailBytes(entry.detail)
	if sizeBytes > maxCaseDetailEntryBytes {
		return
	}
	entry.sizeBytes = sizeBytes
	if owned {
		entry.detail = trimOwnedCaseDetail(entry.detail)
	} else {
		entry.detail = cloneCaseDetail(entry.detail)
	}
	c.caseDetailEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.caseDetailEvictMu.Unlock()
		return
	}
	if c.caseDetailGenExt != entry.extGen {
		c.studentCaseDetailsMap.Clear()
		c.caseDetailCount.Store(0)
		c.caseDetailBytes.Store(0)
		c.caseDetailGenExt = entry.extGen
	} else {
		var prevBytes int64
		prev, exists := c.studentCaseDetailsMap.Load(key)
		if exists {
			prevBytes = int64(prev.(*clockCacheEntry[cachedStudentCaseDetailEntry]).entry.sizeBytes)
		}
		projectedCount := c.caseDetailCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.caseDetailBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxCaseDetailEntries || projectedBytes > maxCaseDetailBytes {
			evictByteBoundedSyncMap(
				&c.studentCaseDetailsMap,
				&c.caseDetailCount,
				&c.caseDetailBytes,
				key,
				exists,
				prevBytes,
				sizeBytes,
				maxCaseDetailEntries,
				maxCaseDetailBytes,
				func(v any) int { return v.(*clockCacheEntry[cachedStudentCaseDetailEntry]).entry.sizeBytes },
				func(k, v any) bool {
					existing := &v.(*clockCacheEntry[cachedStudentCaseDetailEntry]).entry
					ck := k.(studentCaseDetailCacheKey)
					return existing.extGen != entry.extGen || existing.caseEpoch != entry.caseEpoch || existing.caseVer != c.caseDetailVer.get(ck.caseID)
				},
				func(v any) *atomic.Bool { return &v.(*clockCacheEntry[cachedStudentCaseDetailEntry]).referenced },
			)
		}
	}
	stored := &clockCacheEntry[cachedStudentCaseDetailEntry]{entry: entry}
	if prev, loaded := c.studentCaseDetailsMap.Swap(key, stored); !loaded {
		c.caseDetailCount.Add(1)
		c.caseDetailBytes.Add(int64(sizeBytes))
	} else {
		c.caseDetailBytes.Add(int64(sizeBytes) - int64(prev.(*clockCacheEntry[cachedStudentCaseDetailEntry]).entry.sizeBytes))
	}
	c.caseDetailEvictMu.Unlock()
}

func (c *storeReadCache) getCaseByID(caseID string, extGen, caseEpoch, caseVer, authGen uint64) (Case, bool) {
	if c == nil || caseID == "" {
		return Case{}, false
	}
	shard := &c.caseByIDShards[stringShardIndex(caseID, caseByIDShardMask)]
	shard.mu.RLock()
	entry, ok := shard.entries[caseID]
	if !ok || entry.extGen != extGen || entry.caseEpoch != caseEpoch || entry.caseVer != caseVer || entry.authGen != authGen {
		shard.mu.RUnlock()
		return Case{}, false
	}
	item := entry.item
	markClockReferenced(&entry.referenced)
	shard.mu.RUnlock()
	return item, true
}

func (c *storeReadCache) putCaseByID(caseID string, extGen, caseEpoch, caseVer, authGen uint64, item Case, canCommit func() bool) {
	c.storeCaseByID(caseID, extGen, caseEpoch, caseVer, authGen, item, canCommit)
}

func (c *storeReadCache) setCaseByIDDirect(caseID string, extGen, caseEpoch, caseVer, authGen uint64, item Case) {
	c.storeCaseByID(caseID, extGen, caseEpoch, caseVer, authGen, item, nil)
}

func (c *storeReadCache) storeCaseByID(caseID string, extGen, caseEpoch, caseVer, authGen uint64, item Case, canCommit func() bool) {
	if c == nil || caseID == "" {
		return
	}
	sizeBytes := estimateCaseBytes(item)
	if sizeBytes > maxCaseByIDEntryBytes {
		return
	}
	shard := &c.caseByIDShards[stringShardIndex(caseID, caseByIDShardMask)]
	shard.mu.Lock()
	if canCommit != nil && !canCommit() {
		shard.mu.Unlock()
		return
	}
	if shard.genExt != extGen || shard.genAuth != authGen {
		clear(shard.entries)
		shard.totalBytes = 0
		shard.genExt = extGen
		shard.genAuth = authGen
	} else if existing, exists := shard.entries[caseID]; exists {
		nextBytes := shard.totalBytes - existing.sizeBytes + sizeBytes
		if nextBytes <= maxCaseByIDBytesPerShard {
			existing.extGen = extGen
			existing.caseEpoch = caseEpoch
			existing.caseVer = caseVer
			existing.authGen = authGen
			existing.sizeBytes = sizeBytes
			existing.item = item
			existing.referenced.Store(false)
			shard.totalBytes = nextBytes
			shard.mu.Unlock()
			return
		}
		shard.totalBytes -= existing.sizeBytes
		delete(shard.entries, caseID)
	}
	if len(shard.entries) >= maxCaseByIDPerShard || shard.totalBytes+sizeBytes > maxCaseByIDBytesPerShard {
		for k, existing := range shard.entries {
			if existing.extGen != extGen ||
				existing.caseEpoch != caseEpoch ||
				existing.authGen != authGen ||
				existing.caseVer != c.caseDetailVer.get(k) {
				shard.totalBytes -= existing.sizeBytes
				delete(shard.entries, k)
			}
		}
		if len(shard.entries) >= maxCaseByIDPerShard || shard.totalBytes+sizeBytes > maxCaseByIDBytesPerShard {
			toEvict := max(1, len(shard.entries)/4)
			for k, existing := range shard.entries {
				if existing.referenced.Load() {
					continue
				}
				shard.totalBytes -= existing.sizeBytes
				delete(shard.entries, k)
				toEvict--
				if toEvict <= 0 && len(shard.entries) < maxCaseByIDPerShard && shard.totalBytes+sizeBytes <= maxCaseByIDBytesPerShard {
					break
				}
			}
			if len(shard.entries) >= maxCaseByIDPerShard || shard.totalBytes+sizeBytes > maxCaseByIDBytesPerShard {
				for _, existing := range shard.entries {
					existing.referenced.Store(false)
				}
				for k, existing := range shard.entries {
					shard.totalBytes -= existing.sizeBytes
					delete(shard.entries, k)
					toEvict--
					if toEvict <= 0 && len(shard.entries) < maxCaseByIDPerShard && shard.totalBytes+sizeBytes <= maxCaseByIDBytesPerShard {
						break
					}
				}
			}
		}
	}
	shard.entries[caseID] = &cachedCaseByIDEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		caseVer:   caseVer,
		authGen:   authGen,
		sizeBytes: sizeBytes,
		item:      item,
	}
	shard.totalBytes += sizeBytes
	shard.mu.Unlock()
}

func (c *storeReadCache) deleteCaseByID(caseID string) {
	if c == nil || caseID == "" {
		return
	}
	shard := &c.caseByIDShards[stringShardIndex(caseID, caseByIDShardMask)]
	shard.mu.Lock()
	if existing, ok := shard.entries[caseID]; ok {
		delete(shard.entries, caseID)
		shard.totalBytes -= existing.sizeBytes
	}
	shard.mu.Unlock()
}

func (c *storeReadCache) getUserFriendVer(userID string) uint64 {
	return c.userFriendVer.get(userID)
}

func (c *storeReadCache) getOrCreateUserFriendVer(userID string) (uint64, *atomic.Uint64) {
	ptr := c.userFriendVer.counterFor(userID)
	return ptr.Load(), ptr
}

func (c *storeReadCache) bumpUserFriendVersions(userIDs ...string) {
	for _, userID := range userIDs {
		if userID == "" {
			continue
		}
		c.userFriendVer.bump(userID)
	}
}

func (c *storeReadCache) getFriendsListEntryAndVer(actorID string, extGen, authGen, friendGen uint64) (*cachedFriendsListEntry, uint64, bool) {
	raw, ok := c.friendsListMap.Load(actorID)
	if !ok {
		return nil, c.userFriendVer.get(actorID), false
	}
	entry := raw.(*cachedFriendsListEntry)
	var ver uint64
	if entry.versionCounter != nil {
		ver = entry.versionCounter.Load()
	} else {
		ver = c.userFriendVer.get(actorID)
	}
	if entry.extGen != extGen || entry.authGen != authGen || entry.friendGen != friendGen || entry.userVer != ver {
		return nil, ver, false
	}
	markClockReferenced(&entry.referenced)
	return entry, ver, true
}

func (c *storeReadCache) getFriendsListAndVer(actorID string, extGen, authGen, friendGen uint64) ([]FriendEntry, uint64, bool) {
	entry, ver, ok := c.getFriendsListEntryAndVer(actorID, extGen, authGen, friendGen)
	if !ok {
		return nil, ver, false
	}
	return cloneSliceNonNil(entry.entries), ver, true
}

func (c *storeReadCache) getFriendsListViewAndVer(actorID string, extGen, authGen, friendGen uint64) ([]FriendEntry, uint64, bool) {
	entry, ver, ok := c.getFriendsListEntryAndVer(actorID, extGen, authGen, friendGen)
	if !ok {
		return nil, ver, false
	}
	return entry.entries, ver, true
}

func (c *storeReadCache) lookupRelationInFriendsList(actorID, targetFriendCode string, extGen, authGen, friendGen uint64) (string, string, uint64, bool) {
	entry, ver, ok := c.getFriendsListEntryAndVer(actorID, extGen, authGen, friendGen)
	if !ok {
		return "", "", ver, false
	}
	if len(entry.entries) > 8 {
		entry.byCodeOnce.Do(func() {
			byCode := make(map[string]int, len(entry.entries))
			for i := range entry.entries {
				if entry.entries[i].FriendCode != "" {
					byCode[entry.entries[i].FriendCode] = i
				}
			}
			entry.byCode = byCode
		})
		idx, hit := entry.byCode[targetFriendCode]
		if !hit {
			return FriendRelationNone, "", ver, true
		}
		item := &entry.entries[idx]
		return friendRelationFromEntry(item), item.FriendshipID, ver, true
	}
	for i := range entry.entries {
		item := &entry.entries[i]
		if item.FriendCode != targetFriendCode {
			continue
		}
		return friendRelationFromEntry(item), item.FriendshipID, ver, true
	}
	return FriendRelationNone, "", ver, true
}

func friendRelationFromEntry(item *FriendEntry) string {
	if item.Status != FriendshipStatusPending {
		return FriendRelationFriends
	}
	if item.Direction == friendDirectionOutgoing {
		return FriendRelationOutgoingPending
	}
	return FriendRelationIncomingPending
}

func (c *storeReadCache) putFriendsList(actorID string, extGen, authGen, friendGen, userVer uint64, entries []FriendEntry, canCommit func() bool) {
	c.storeFriendsList(actorID, extGen, authGen, friendGen, userVer, entries, false, canCommit)
}

func (c *storeReadCache) putFriendsListOwned(actorID string, extGen, authGen, friendGen, userVer uint64, entries []FriendEntry, canCommit func() bool) {
	c.storeFriendsList(actorID, extGen, authGen, friendGen, userVer, entries, true, canCommit)
}

func (c *storeReadCache) storeFriendsList(actorID string, extGen, authGen, friendGen, userVer uint64, entries []FriendEntry, owned bool, canCommit func() bool) {
	sizeBytes := estimateFriendsListBytes(entries)
	if sizeBytes > maxFriendsListEntryBytes {
		return
	}
	storedEntries := entries
	if owned {
		storedEntries = trimOwnedSlice(entries)
	} else {
		storedEntries = cloneSliceNonNil(entries)
	}
	versionCounter := c.userFriendVer.counterFor(actorID)
	stored := &cachedFriendsListEntry{
		extGen:         extGen,
		authGen:        authGen,
		friendGen:      friendGen,
		userVer:        userVer,
		versionCounter: versionCounter,
		sizeBytes:      sizeBytes,
		entries:        storedEntries,
	}
	c.friendsListEvictMu.Lock()
	if versionCounter.Load() != userVer || (canCommit != nil && !canCommit()) {
		c.friendsListEvictMu.Unlock()
		return
	}
	if c.friendsListGenExt != extGen || c.friendsListGenAuth != authGen || c.friendsListGenFriend != friendGen {
		c.friendsListMap.Clear()
		c.friendsListCount.Store(0)
		c.friendsListBytes.Store(0)
		c.friendsListGenExt = extGen
		c.friendsListGenAuth = authGen
		c.friendsListGenFriend = friendGen
	} else {
		var prevBytes int64
		prev, exists := c.friendsListMap.Load(actorID)
		if exists {
			prevBytes = int64(prev.(*cachedFriendsListEntry).sizeBytes)
		}
		projectedCount := c.friendsListCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.friendsListBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxFriendsListEntries || projectedBytes > maxFriendsListBytes {
			evictByteBoundedSyncMap(
				&c.friendsListMap,
				&c.friendsListCount,
				&c.friendsListBytes,
				actorID,
				exists,
				prevBytes,
				sizeBytes,
				maxFriendsListEntries,
				maxFriendsListBytes,
				func(v any) int { return v.(*cachedFriendsListEntry).sizeBytes },
				func(k, v any) bool {
					existing := v.(*cachedFriendsListEntry)
					uid := k.(string)
					curVer := uint64(0)
					if existing.versionCounter != nil {
						curVer = existing.versionCounter.Load()
					} else {
						curVer = c.userFriendVer.get(uid)
					}
					return existing.extGen != extGen || existing.authGen != authGen || existing.friendGen != friendGen || existing.userVer != curVer
				},
				func(v any) *atomic.Bool { return &v.(*cachedFriendsListEntry).referenced },
			)
		}
	}
	if prev, loaded := c.friendsListMap.Swap(actorID, stored); !loaded {
		c.friendsListCount.Add(1)
		c.friendsListBytes.Add(int64(sizeBytes))
	} else {
		c.friendsListBytes.Add(int64(sizeBytes) - int64(prev.(*cachedFriendsListEntry).sizeBytes))
	}
	c.friendsListEvictMu.Unlock()
}

func (c *storeReadCache) getFriendshipMsgVer(friendshipID string) uint64 {
	return c.friendshipMsgVer.get(friendshipID)
}

func (c *storeReadCache) bumpFriendshipMsgVersion(friendshipID string) {
	if friendshipID == "" {
		return
	}
	c.friendshipMsgVer.bump(friendshipID)
}

func (c *storeReadCache) getFriendMessagesEntry(key friendMessagesCacheKey, extGen, authGen, friendGen uint64) (FriendMessagesResult, uint64, bool) {
	shard := &c.friendMessagesShards[stringShardIndex(key.friendshipID, friendCacheShardCount-1)]
	shard.mu.RLock()
	ver := c.friendshipMsgVer.get(key.friendshipID)
	entry, ok := shard.messages[key]
	if !ok || entry.extGen != extGen || entry.authGen != authGen || entry.friendGen != friendGen || entry.msgVer != ver {
		shard.mu.RUnlock()
		return FriendMessagesResult{}, ver, false
	}
	markClockReferenced(&entry.referenced)
	resRef := entry.result
	shard.mu.RUnlock()
	return resRef, ver, true
}

func (c *storeReadCache) getFriendMessagesAndVer(key friendMessagesCacheKey, extGen, authGen, friendGen uint64) (FriendMessagesResult, uint64, bool) {
	resRef, ver, ok := c.getFriendMessagesEntry(key, extGen, authGen, friendGen)
	if !ok {
		return FriendMessagesResult{}, ver, false
	}
	return cloneFriendMessagesResult(resRef), ver, true
}

func (c *storeReadCache) getFriendMessagesViewAndVer(key friendMessagesCacheKey, extGen, authGen, friendGen uint64) (FriendMessagesResult, uint64, bool) {
	return c.getFriendMessagesEntry(key, extGen, authGen, friendGen)
}

func (c *storeReadCache) matchLatestFriendMessageID(actorID, friendshipID, afterID string, limit int, extGen, authGen, friendGen uint64) (FriendEntry, bool) {
	shard := &c.friendMessagesShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.RLock()
	ver := c.friendshipMsgVer.get(friendshipID)
	checkEntry := func(entry *cachedFriendMessagesEntry) (FriendEntry, bool) {
		if entry.extGen != extGen || entry.authGen != authGen || entry.friendGen != friendGen || entry.msgVer != ver {
			return FriendEntry{}, false
		}
		msgs := entry.result.Messages
		if len(msgs) > 0 && msgs[len(msgs)-1].ID == afterID {
			markClockReferenced(&entry.referenced)
			return entry.result.Friendship, true
		}
		return FriendEntry{}, false
	}
	if entry, ok := shard.messages[friendMessagesCacheKey{actorID: actorID, friendshipID: friendshipID, limit: limit}]; ok {
		if friendship, matched := checkEntry(entry); matched {
			shard.mu.RUnlock()
			return friendship, true
		}
	}
	if limit != defaultFriendMessagesLimit {
		if entry, ok := shard.messages[friendMessagesCacheKey{actorID: actorID, friendshipID: friendshipID, limit: defaultFriendMessagesLimit}]; ok {
			if friendship, matched := checkEntry(entry); matched {
				shard.mu.RUnlock()
				return friendship, true
			}
		}
	}
	for k, entry := range shard.messages {
		if k.actorID == actorID && k.friendshipID == friendshipID {
			if friendship, matched := checkEntry(entry); matched {
				shard.mu.RUnlock()
				return friendship, true
			}
		}
	}
	shard.mu.RUnlock()
	return FriendEntry{}, false
}

func (c *storeReadCache) putFriendMessages(key friendMessagesCacheKey, extGen, authGen, friendGen, msgVer uint64, result FriendMessagesResult, canCommit func() bool) {
	c.storeFriendMessages(key, extGen, authGen, friendGen, msgVer, result, false, canCommit)
}

func (c *storeReadCache) putFriendMessagesOwned(key friendMessagesCacheKey, extGen, authGen, friendGen, msgVer uint64, result FriendMessagesResult, canCommit func() bool) {
	c.storeFriendMessages(key, extGen, authGen, friendGen, msgVer, result, true, canCommit)
}

func (c *storeReadCache) storeFriendMessages(key friendMessagesCacheKey, extGen, authGen, friendGen, msgVer uint64, result FriendMessagesResult, owned bool, canCommit func() bool) {
	sizeBytes := estimateFriendMessagesBytes(result)
	if sizeBytes > maxFriendMessagesEntryBytes {
		return
	}
	storedResult := result
	if owned {
		storedResult = trimOwnedFriendMessagesResult(result)
	} else {
		storedResult = cloneFriendMessagesResult(result)
	}
	item := &cachedFriendMessagesEntry{
		extGen:    extGen,
		authGen:   authGen,
		friendGen: friendGen,
		msgVer:    msgVer,
		sizeBytes: sizeBytes,
		result:    storedResult,
	}
	versionCounter := c.friendshipMsgVer.counterFor(key.friendshipID)
	shard := &c.friendMessagesShards[stringShardIndex(key.friendshipID, friendCacheShardCount-1)]
	shard.mu.Lock()
	curVer := uint64(0)
	if versionCounter != nil {
		curVer = versionCounter.Load()
	}
	if curVer != msgVer || (canCommit != nil && !canCommit()) {
		shard.mu.Unlock()
		return
	}
	if shard.genExt != extGen || shard.genAuth != authGen || shard.genFriend != friendGen {
		clear(shard.messages)
		shard.totalBytes = 0
		shard.genExt = extGen
		shard.genAuth = authGen
		shard.genFriend = friendGen
	} else if prev, exists := shard.messages[key]; exists {
		shard.totalBytes -= prev.sizeBytes
		delete(shard.messages, key)
	}
	if len(shard.messages) >= maxFriendMessagesPerShard || shard.totalBytes+sizeBytes > maxFriendMessagesBytesPerShard {
		for k, existing := range shard.messages {
			if existing.extGen != extGen || existing.authGen != authGen || existing.friendGen != friendGen || existing.msgVer != c.friendshipMsgVer.get(k.friendshipID) {
				shard.totalBytes -= existing.sizeBytes
				delete(shard.messages, k)
			}
		}
		if len(shard.messages) >= maxFriendMessagesPerShard || shard.totalBytes+sizeBytes > maxFriendMessagesBytesPerShard {
			toEvict := max(1, len(shard.messages)/4)
			for k, existing := range shard.messages {
				if existing.referenced.Load() {
					continue
				}
				shard.totalBytes -= existing.sizeBytes
				delete(shard.messages, k)
				toEvict--
				if toEvict <= 0 && len(shard.messages) < maxFriendMessagesPerShard && shard.totalBytes+sizeBytes <= maxFriendMessagesBytesPerShard {
					break
				}
			}
			if len(shard.messages) >= maxFriendMessagesPerShard || shard.totalBytes+sizeBytes > maxFriendMessagesBytesPerShard {
				for _, existing := range shard.messages {
					existing.referenced.Store(false)
				}
				for k, existing := range shard.messages {
					shard.totalBytes -= existing.sizeBytes
					delete(shard.messages, k)
					toEvict--
					if toEvict <= 0 && len(shard.messages) < maxFriendMessagesPerShard && shard.totalBytes+sizeBytes <= maxFriendMessagesBytesPerShard {
						break
					}
				}
			}
		}
	}
	shard.messages[key] = item
	shard.totalBytes += sizeBytes
	shard.mu.Unlock()
}

func (c *storeReadCache) getFriendshipMeta(friendshipID string, extGen, authGen, friendGen, metaGen uint64) (string, string, bool) {
	shard := &c.friendMessagesShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.RLock()
	entry, ok := shard.meta[friendshipID]
	shard.mu.RUnlock()
	if !ok || entry.extGen != extGen || entry.authGen != authGen || entry.friendGen != friendGen || entry.metaGen != metaGen {
		return "", "", false
	}
	return entry.userLowID, entry.userHighID, true
}

func (c *storeReadCache) getFriendshipMetaAndMsgVer(friendshipID string, extGen, authGen, friendGen, metaGen uint64) (string, string, uint64, bool) {
	shard := &c.friendMessagesShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.RLock()
	entry, ok := shard.meta[friendshipID]
	msgVer := c.friendshipMsgVer.get(friendshipID)
	shard.mu.RUnlock()
	if !ok || entry.extGen != extGen || entry.authGen != authGen || entry.friendGen != friendGen || entry.metaGen != metaGen {
		return "", "", 0, false
	}
	return entry.userLowID, entry.userHighID, msgVer, true
}

func (c *storeReadCache) putFriendshipMeta(friendshipID string, extGen, authGen, friendGen, metaGen uint64, userLowID, userHighID string, canCommit func() bool) {
	item := cachedFriendshipMetaEntry{
		extGen:     extGen,
		authGen:    authGen,
		friendGen:  friendGen,
		metaGen:    metaGen,
		userLowID:  userLowID,
		userHighID: userHighID,
	}
	shard := &c.friendMessagesShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.Lock()
	if canCommit != nil && !canCommit() {
		shard.mu.Unlock()
		return
	}
	if shard.metaGenExt != extGen || shard.metaGenAuth != authGen || shard.metaGenFriend != friendGen || shard.metaGen != metaGen {
		clear(shard.meta)
		shard.metaGenExt = extGen
		shard.metaGenAuth = authGen
		shard.metaGenFriend = friendGen
		shard.metaGen = metaGen
	} else if _, exists := shard.meta[friendshipID]; !exists && len(shard.meta) >= maxFriendshipMetaPerShard {
		toEvict := max(1, maxFriendshipMetaPerShard/4)
		for k := range shard.meta {
			delete(shard.meta, k)
			toEvict--
			if toEvict == 0 {
				break
			}
		}
	}
	shard.meta[friendshipID] = item
	shard.mu.Unlock()
}

func (c *storeReadCache) deleteFriendshipMeta(friendshipID string) {
	shard := &c.friendMessagesShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.Lock()
	delete(shard.meta, friendshipID)
	shard.mu.Unlock()
}

func (c *storeReadCache) getSchoolExists(schoolID string, extGen, schoolGen uint64) (bool, bool) {
	raw, ok := c.schoolExistsMap.Load(schoolID)
	if !ok {
		return false, false
	}
	entry := raw.(*cachedBoolEntry)
	if entry.extGen != extGen || entry.domGen != schoolGen {
		return false, false
	}
	return entry.value, true
}

func (c *storeReadCache) putSchoolExists(schoolID string, entry cachedBoolEntry, canCommit func() bool) {
	c.schoolExistsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.schoolExistsEvictMu.Unlock()
		return
	}
	if c.schoolExistsGenExt != entry.extGen || c.schoolExistsGenSchool != entry.domGen {
		c.schoolExistsMap.Clear()
		c.schoolExistsCount.Store(0)
		c.schoolExistsGenExt = entry.extGen
		c.schoolExistsGenSchool = entry.domGen
	} else if c.schoolExistsCount.Load() >= maxSchoolExistsEntries {
		if _, exists := c.schoolExistsMap.Load(schoolID); !exists {
			c.schoolExistsMap.Range(func(k, v any) bool {
				existing := v.(*cachedBoolEntry)
				if existing.extGen != entry.extGen || existing.domGen != entry.domGen {
					if _, loaded := c.schoolExistsMap.LoadAndDelete(k); loaded {
						c.schoolExistsCount.Add(-1)
					}
				}
				return true
			})
			if c.schoolExistsCount.Load() >= maxSchoolExistsEntries {
				toEvict := max(1, maxSchoolExistsEntries/4)
				c.schoolExistsMap.Range(func(k, _ any) bool {
					if _, loaded := c.schoolExistsMap.LoadAndDelete(k); loaded {
						c.schoolExistsCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.schoolExistsMap.Swap(schoolID, &stored); !loaded {
		c.schoolExistsCount.Add(1)
	}
	c.schoolExistsEvictMu.Unlock()
}

func (c *storeReadCache) getSchoolSLA(schoolID string, extGen, schoolGen uint64) (int, int, bool) {
	raw, ok := c.schoolSLAMap.Load(schoolID)
	if !ok {
		return 0, 0, false
	}
	entry := raw.(*cachedSchoolSLAEntry)
	if entry.extGen != extGen || entry.schoolGen != schoolGen {
		return 0, 0, false
	}
	return entry.orangeMins, entry.yellowMins, true
}

func (c *storeReadCache) putSchoolSLA(schoolID string, extGen, schoolGen uint64, orangeMins, yellowMins int, canCommit func() bool) {
	c.schoolSLAEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.schoolSLAEvictMu.Unlock()
		return
	}
	if c.schoolSLAGenExt != extGen || c.schoolSLAGenSchool != schoolGen {
		c.schoolSLAMap.Clear()
		c.schoolSLACount.Store(0)
		c.schoolSLAGenExt = extGen
		c.schoolSLAGenSchool = schoolGen
	} else if c.schoolSLACount.Load() >= maxSchoolSLAEntries {
		if _, exists := c.schoolSLAMap.Load(schoolID); !exists {
			c.schoolSLAMap.Range(func(k, v any) bool {
				existing := v.(*cachedSchoolSLAEntry)
				if existing.extGen != extGen || existing.schoolGen != schoolGen {
					if _, loaded := c.schoolSLAMap.LoadAndDelete(k); loaded {
						c.schoolSLACount.Add(-1)
					}
				}
				return true
			})
			if c.schoolSLACount.Load() >= maxSchoolSLAEntries {
				toEvict := max(1, maxSchoolSLAEntries/4)
				c.schoolSLAMap.Range(func(k, _ any) bool {
					if _, loaded := c.schoolSLAMap.LoadAndDelete(k); loaded {
						c.schoolSLACount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := cachedSchoolSLAEntry{
		extGen:     extGen,
		schoolGen:  schoolGen,
		orangeMins: orangeMins,
		yellowMins: yellowMins,
	}
	if _, loaded := c.schoolSLAMap.Swap(schoolID, &stored); !loaded {
		c.schoolSLACount.Add(1)
	}
	c.schoolSLAEvictMu.Unlock()
}

func (c *storeReadCache) getSchoolsListEntry(actorSchool string, extGen, schoolGen uint64) (*cachedSchoolsEntry, bool) {
	raw, ok := c.schoolsListMap.Load(actorSchool)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedSchoolsEntry)
	if entry.extGen != extGen || entry.schoolGen != schoolGen {
		return nil, false
	}
	return entry, true
}

func (c *storeReadCache) getSchoolsList(actorSchool string, extGen, schoolGen uint64) ([]School, bool) {
	entry, ok := c.getSchoolsListEntry(actorSchool, extGen, schoolGen)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.schools), true
}

func (c *storeReadCache) getSchoolsListView(actorSchool string, extGen, schoolGen uint64) ([]School, bool) {
	entry, ok := c.getSchoolsListEntry(actorSchool, extGen, schoolGen)
	if !ok {
		return nil, false
	}
	return entry.schools, true
}

func (c *storeReadCache) putSchoolsList(actorSchool string, extGen, schoolGen uint64, schools []School, canCommit func() bool) {
	c.storeSchoolsList(actorSchool, extGen, schoolGen, schools, false, canCommit)
}

func (c *storeReadCache) putSchoolsListOwned(actorSchool string, extGen, schoolGen uint64, schools []School, canCommit func() bool) {
	c.storeSchoolsList(actorSchool, extGen, schoolGen, schools, true, canCommit)
}

func (c *storeReadCache) storeSchoolsList(actorSchool string, extGen, schoolGen uint64, schools []School, owned bool, canCommit func() bool) {
	storedSchools := schools
	if owned {
		storedSchools = trimOwnedSlice(schools)
	} else {
		storedSchools = cloneSliceNonNil(schools)
	}
	entry := cachedSchoolsEntry{
		extGen:    extGen,
		schoolGen: schoolGen,
		schools:   storedSchools,
	}
	c.schoolsListEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.schoolsListEvictMu.Unlock()
		return
	}
	if c.schoolsListGenExt != extGen || c.schoolsListGenSchool != schoolGen {
		c.schoolsListMap.Clear()
		c.schoolsListCount.Store(0)
		c.schoolsListGenExt = extGen
		c.schoolsListGenSchool = schoolGen
	} else if c.schoolsListCount.Load() >= maxSchoolsListEntries {
		if _, exists := c.schoolsListMap.Load(actorSchool); !exists {
			c.schoolsListMap.Range(func(k, v any) bool {
				existing := v.(*cachedSchoolsEntry)
				if existing.extGen != extGen || existing.schoolGen != schoolGen {
					if _, loaded := c.schoolsListMap.LoadAndDelete(k); loaded {
						c.schoolsListCount.Add(-1)
					}
				}
				return true
			})
			if c.schoolsListCount.Load() >= maxSchoolsListEntries {
				toEvict := max(1, maxSchoolsListEntries/4)
				c.schoolsListMap.Range(func(k, _ any) bool {
					if _, loaded := c.schoolsListMap.LoadAndDelete(k); loaded {
						c.schoolsListCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.schoolsListMap.Swap(actorSchool, &stored); !loaded {
		c.schoolsListCount.Add(1)
	}
	c.schoolsListEvictMu.Unlock()
}

func (c *storeReadCache) getCounselorAssigned(key counselorSchoolKey, extGen, assignEpoch, assignScoped uint64) (bool, bool) {
	raw, ok := c.counselorAssignedMap.Load(key)
	if !ok {
		return false, false
	}
	entry := raw.(*cachedCounselorAssignedEntry)
	if entry.extGen != extGen || entry.assignEpoch != assignEpoch || entry.assignScoped != assignScoped {
		return false, false
	}
	return entry.value, true
}

func (c *storeReadCache) putCounselorAssigned(key counselorSchoolKey, entry cachedCounselorAssignedEntry, canCommit func() bool) {
	c.counselorAssignedEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.counselorAssignedEvictMu.Unlock()
		return
	}
	if c.counselorAssignedGenExt != entry.extGen {
		c.counselorAssignedMap.Clear()
		c.counselorAssignedCount.Store(0)
		c.counselorAssignedGenExt = entry.extGen
	} else if c.counselorAssignedCount.Load() >= maxCounselorAssignEntries {
		if _, exists := c.counselorAssignedMap.Load(key); !exists {
			c.counselorAssignedMap.Range(func(k, v any) bool {
				existing := v.(*cachedCounselorAssignedEntry)
				ck := k.(counselorSchoolKey)
				if existing.extGen != entry.extGen ||
					existing.assignEpoch != entry.assignEpoch ||
					existing.assignScoped != c.counselorAssign.get(ck.counselorID) {
					if _, loaded := c.counselorAssignedMap.LoadAndDelete(k); loaded {
						c.counselorAssignedCount.Add(-1)
					}
				}
				return true
			})
			if c.counselorAssignedCount.Load() >= maxCounselorAssignEntries {
				toEvict := max(1, maxCounselorAssignEntries/4)
				c.counselorAssignedMap.Range(func(k, _ any) bool {
					if _, loaded := c.counselorAssignedMap.LoadAndDelete(k); loaded {
						c.counselorAssignedCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.counselorAssignedMap.Swap(key, &stored); !loaded {
		c.counselorAssignedCount.Add(1)
	}
	c.counselorAssignedEvictMu.Unlock()
}

func (c *storeReadCache) getCounselorSchoolsEntry(counselorID string, extGen, assignVer uint64) (*cachedCounselorSchoolsEntry, bool) {
	raw, ok := c.counselorSchoolsMap.Load(counselorID)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedCounselorSchoolsEntry)
	if entry.extGen != extGen || entry.assignVer != assignVer {
		return nil, false
	}
	return entry, true
}

func (c *storeReadCache) getCounselorSchools(counselorID string, extGen, assignVer uint64) ([]string, bool) {
	entry, ok := c.getCounselorSchoolsEntry(counselorID, extGen, assignVer)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.schoolIDs), true
}

func (c *storeReadCache) getCounselorSchoolsView(counselorID string, extGen, assignVer uint64) ([]string, bool) {
	entry, ok := c.getCounselorSchoolsEntry(counselorID, extGen, assignVer)
	if !ok {
		return nil, false
	}
	return entry.schoolIDs, true
}

func (c *storeReadCache) putCounselorSchools(counselorID string, entry cachedCounselorSchoolsEntry, canCommit func() bool) {
	c.storeCounselorSchools(counselorID, entry, false, canCommit)
}

func (c *storeReadCache) putCounselorSchoolsOwned(counselorID string, entry cachedCounselorSchoolsEntry, canCommit func() bool) {
	c.storeCounselorSchools(counselorID, entry, true, canCommit)
}

func (c *storeReadCache) storeCounselorSchools(counselorID string, entry cachedCounselorSchoolsEntry, owned bool, canCommit func() bool) {
	if owned {
		entry.schoolIDs = trimOwnedSlice(entry.schoolIDs)
	} else {
		entry.schoolIDs = cloneSliceNonNil(entry.schoolIDs)
	}
	c.counselorSchoolsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.counselorSchoolsEvictMu.Unlock()
		return
	}
	if c.counselorSchoolsGenExt != entry.extGen {
		c.counselorSchoolsMap.Clear()
		c.counselorSchoolsCount.Store(0)
		c.counselorSchoolsGenExt = entry.extGen
	} else if c.counselorSchoolsCount.Load() >= maxCounselorSchoolsEntries {
		if _, exists := c.counselorSchoolsMap.Load(counselorID); !exists {
			c.counselorSchoolsMap.Range(func(k, v any) bool {
				existing := v.(*cachedCounselorSchoolsEntry)
				cid := k.(string)
				if existing.extGen != entry.extGen ||
					existing.assignEpoch != entry.assignEpoch ||
					existing.assignVer != entry.assignEpoch+c.counselorAssign.get(cid) {
					if _, loaded := c.counselorSchoolsMap.LoadAndDelete(k); loaded {
						c.counselorSchoolsCount.Add(-1)
					}
				}
				return true
			})
			if c.counselorSchoolsCount.Load() >= maxCounselorSchoolsEntries {
				toEvict := max(1, maxCounselorSchoolsEntries/4)
				c.counselorSchoolsMap.Range(func(k, _ any) bool {
					if _, loaded := c.counselorSchoolsMap.LoadAndDelete(k); loaded {
						c.counselorSchoolsCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.counselorSchoolsMap.Swap(counselorID, &stored); !loaded {
		c.counselorSchoolsCount.Add(1)
	}
	c.counselorSchoolsEvictMu.Unlock()
}

func (c *storeReadCache) getCounselorSchoolRowsEntry(counselorID string, extGen, schoolGen, assignVer uint64) (*cachedSchoolsEntry, bool) {
	raw, ok := c.counselorSchoolRowsMap.Load(counselorID)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedSchoolsEntry)
	if entry.extGen != extGen || entry.schoolGen != schoolGen || entry.assignVer != assignVer {
		return nil, false
	}
	return entry, true
}

func (c *storeReadCache) getCounselorSchoolRows(counselorID string, extGen, schoolGen, assignVer uint64) ([]School, bool) {
	entry, ok := c.getCounselorSchoolRowsEntry(counselorID, extGen, schoolGen, assignVer)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(entry.schools), true
}

func (c *storeReadCache) getCounselorSchoolRowsView(counselorID string, extGen, schoolGen, assignVer uint64) ([]School, bool) {
	entry, ok := c.getCounselorSchoolRowsEntry(counselorID, extGen, schoolGen, assignVer)
	if !ok {
		return nil, false
	}
	return entry.schools, true
}

func (c *storeReadCache) putCounselorSchoolRows(counselorID string, extGen, schoolGen, assignEpoch, assignVer uint64, schools []School, canCommit func() bool) {
	c.storeCounselorSchoolRows(counselorID, extGen, schoolGen, assignEpoch, assignVer, schools, false, canCommit)
}

func (c *storeReadCache) putCounselorSchoolRowsOwned(counselorID string, extGen, schoolGen, assignEpoch, assignVer uint64, schools []School, canCommit func() bool) {
	c.storeCounselorSchoolRows(counselorID, extGen, schoolGen, assignEpoch, assignVer, schools, true, canCommit)
}

func (c *storeReadCache) storeCounselorSchoolRows(counselorID string, extGen, schoolGen, assignEpoch, assignVer uint64, schools []School, owned bool, canCommit func() bool) {
	storedSchools := schools
	if owned {
		storedSchools = trimOwnedSlice(schools)
	} else {
		storedSchools = cloneSliceNonNil(schools)
	}
	entry := cachedSchoolsEntry{
		extGen:      extGen,
		schoolGen:   schoolGen,
		assignEpoch: assignEpoch,
		assignVer:   assignVer,
		schools:     storedSchools,
	}
	c.counselorSchoolRowsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.counselorSchoolRowsEvictMu.Unlock()
		return
	}
	if c.counselorSchoolRowsGenExt != extGen || c.counselorSchoolRowsGenSchool != schoolGen {
		c.counselorSchoolRowsMap.Clear()
		c.counselorSchoolRowsCount.Store(0)
		c.counselorSchoolRowsGenExt = extGen
		c.counselorSchoolRowsGenSchool = schoolGen
	} else if c.counselorSchoolRowsCount.Load() >= maxCounselorSchoolRowsEntries {
		if _, exists := c.counselorSchoolRowsMap.Load(counselorID); !exists {
			c.counselorSchoolRowsMap.Range(func(k, v any) bool {
				existing := v.(*cachedSchoolsEntry)
				cid := k.(string)
				if existing.extGen != extGen ||
					existing.schoolGen != schoolGen ||
					existing.assignEpoch != assignEpoch ||
					existing.assignVer != assignEpoch+c.counselorAssign.get(cid) {
					if _, loaded := c.counselorSchoolRowsMap.LoadAndDelete(k); loaded {
						c.counselorSchoolRowsCount.Add(-1)
					}
				}
				return true
			})
			if c.counselorSchoolRowsCount.Load() >= maxCounselorSchoolRowsEntries {
				toEvict := max(1, maxCounselorSchoolRowsEntries/4)
				c.counselorSchoolRowsMap.Range(func(k, _ any) bool {
					if _, loaded := c.counselorSchoolRowsMap.LoadAndDelete(k); loaded {
						c.counselorSchoolRowsCount.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.counselorSchoolRowsMap.Swap(counselorID, &stored); !loaded {
		c.counselorSchoolRowsCount.Add(1)
	}
	c.counselorSchoolRowsEvictMu.Unlock()
}

func (c *storeReadCache) getStaffCaseDetailEntry(key staffCaseDetailCacheKey, extGen, caseEpoch, caseVer, authGen uint64) (*cachedStaffCaseDetailEntry, bool) {
	raw, ok := c.staffCaseDetailsMap.Load(key)
	if !ok {
		return nil, false
	}
	slot := raw.(*clockCacheEntry[cachedStaffCaseDetailEntry])
	entry := &slot.entry
	if entry.extGen != extGen || entry.caseEpoch != caseEpoch || entry.caseVer != caseVer || entry.authGen != authGen {
		return nil, false
	}
	markClockReferenced(&slot.referenced)
	return entry, true
}

func (c *storeReadCache) getStaffCaseDetailView(key staffCaseDetailCacheKey, extGen, caseEpoch, caseVer, authGen uint64) (CaseDetail, bool) {
	entry, ok := c.getStaffCaseDetailEntry(key, extGen, caseEpoch, caseVer, authGen)
	if !ok {
		return CaseDetail{}, false
	}
	return entry.detail, true
}

func (c *storeReadCache) putStaffCaseDetail(key staffCaseDetailCacheKey, entry cachedStaffCaseDetailEntry, currentAuthGen uint64, canCommit func() bool) {
	c.storeStaffCaseDetail(key, entry, currentAuthGen, false, canCommit)
}

func (c *storeReadCache) putStaffCaseDetailOwned(key staffCaseDetailCacheKey, entry cachedStaffCaseDetailEntry, currentAuthGen uint64, canCommit func() bool) {
	c.storeStaffCaseDetail(key, entry, currentAuthGen, true, canCommit)
}

func (c *storeReadCache) storeStaffCaseDetail(key staffCaseDetailCacheKey, entry cachedStaffCaseDetailEntry, currentAuthGen uint64, owned bool, canCommit func() bool) {
	sizeBytes := estimateCaseDetailBytes(entry.detail)
	if sizeBytes > maxCaseDetailEntryBytes {
		return
	}
	entry.sizeBytes = sizeBytes
	if owned {
		entry.detail = trimOwnedCaseDetail(entry.detail)
	} else {
		entry.detail = cloneCaseDetail(entry.detail)
	}
	if entry.caseIDVal == nil {
		entry.caseIDVal = entry.detail.Case.ID
	}
	if entry.viewAuditDetailVal == nil {
		var detailBuf [160]byte
		entry.viewAuditDetailVal = string(appendAuditCaseSchoolJSON(detailBuf[:0], entry.detail.Case.CaseCode, entry.detail.Case.SchoolID))
	}
	c.staffCaseDetailEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.staffCaseDetailEvictMu.Unlock()
		return
	}
	if c.staffCaseDetailGenExt != entry.extGen {
		c.staffCaseDetailsMap.Clear()
		c.staffCaseDetailCount.Store(0)
		c.staffCaseDetailBytes.Store(0)
		c.staffCaseDetailGenExt = entry.extGen
	} else {
		var prevBytes int64
		prev, exists := c.staffCaseDetailsMap.Load(key)
		if exists {
			prevBytes = int64(prev.(*clockCacheEntry[cachedStaffCaseDetailEntry]).entry.sizeBytes)
		}
		projectedCount := c.staffCaseDetailCount.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := c.staffCaseDetailBytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > maxCaseDetailEntries || projectedBytes > maxCaseDetailBytes {
			evictByteBoundedSyncMap(
				&c.staffCaseDetailsMap,
				&c.staffCaseDetailCount,
				&c.staffCaseDetailBytes,
				key,
				exists,
				prevBytes,
				sizeBytes,
				maxCaseDetailEntries,
				maxCaseDetailBytes,
				func(v any) int { return v.(*clockCacheEntry[cachedStaffCaseDetailEntry]).entry.sizeBytes },
				func(k, v any) bool {
					existing := &v.(*clockCacheEntry[cachedStaffCaseDetailEntry]).entry
					ck := k.(staffCaseDetailCacheKey)
					return existing.extGen != entry.extGen ||
						existing.caseEpoch != entry.caseEpoch ||
						existing.caseVer != c.caseDetailVer.get(ck.caseID) ||
						(ck.isCounselor && currentAuthGen != 0 && existing.authGen != currentAuthGen)
				},
				func(v any) *atomic.Bool { return &v.(*clockCacheEntry[cachedStaffCaseDetailEntry]).referenced },
			)
		}
	}
	stored := &clockCacheEntry[cachedStaffCaseDetailEntry]{entry: entry}
	if prev, loaded := c.staffCaseDetailsMap.Swap(key, stored); !loaded {
		c.staffCaseDetailCount.Add(1)
		c.staffCaseDetailBytes.Add(int64(sizeBytes))
	} else {
		c.staffCaseDetailBytes.Add(int64(sizeBytes) - int64(prev.(*clockCacheEntry[cachedStaffCaseDetailEntry]).entry.sizeBytes))
	}
	c.staffCaseDetailEvictMu.Unlock()
}

func (b *boundedVersionedSliceCache[K, T]) getView(key K, extGen, v1, v2, v3 uint64) ([]T, bool) {
	raw, ok := b.entries.Load(key)
	if !ok {
		return nil, false
	}
	entry := raw.(*cachedVersionedSlice[T])
	if entry.extGen != extGen || entry.v1 != v1 || entry.v2 != v2 || entry.v3 != v3 {
		return nil, false
	}
	if b.maxBytes > 0 {
		markClockReferenced(&entry.referenced)
	}
	return entry.items, true
}

func (b *boundedVersionedSliceCache[K, T]) get(key K, extGen, v1, v2, v3 uint64) ([]T, bool) {
	items, ok := b.getView(key, extGen, v1, v2, v3)
	if !ok {
		return nil, false
	}
	return cloneSliceNonNil(items), true
}

func (b *boundedVersionedSliceCache[K, T]) put(key K, extGen, v1, v2, v3 uint64, items []T, canCommit func() bool) {
	b.putOwnedSized(key, extGen, v1, v2, v3, cloneSliceNonNil(items), 0, canCommit)
}

func (b *boundedVersionedSliceCache[K, T]) putOwned(key K, extGen, v1, v2, v3 uint64, items []T, canCommit func() bool) {
	b.putOwnedSized(key, extGen, v1, v2, v3, trimOwnedSlice(items), 0, canCommit)
}

func (b *boundedVersionedSliceCache[K, T]) putOwnedSized(key K, extGen, v1, v2, v3 uint64, items []T, sizeBytes int, canCommit func() bool) {
	items = trimOwnedSlice(items)
	stored := &cachedVersionedSlice[T]{
		extGen:    extGen,
		v1:        v1,
		v2:        v2,
		v3:        v3,
		sizeBytes: sizeBytes,
		items:     items,
	}
	b.evictMu.Lock()
	if canCommit != nil && !canCommit() {
		b.evictMu.Unlock()
		return
	}
	if b.genExt != extGen || b.genV1 != v1 || b.genV2 != v2 || b.genV3 != v3 {
		b.entries.Clear()
		b.count.Store(0)
		b.bytes.Store(0)
		b.genExt = extGen
		b.genV1 = v1
		b.genV2 = v2
		b.genV3 = v3
	} else if b.maxBytes > 0 {
		var prevBytes int64
		prev, exists := b.entries.Load(key)
		if exists {
			prevBytes = int64(prev.(*cachedVersionedSlice[T]).sizeBytes)
		}
		projectedCount := b.count.Load()
		if !exists {
			projectedCount++
		}
		projectedBytes := b.bytes.Load() - prevBytes + int64(sizeBytes)
		if projectedCount > b.maxItems || projectedBytes > b.maxBytes {
			evictByteBoundedSyncMap(
				&b.entries,
				&b.count,
				&b.bytes,
				key,
				exists,
				prevBytes,
				sizeBytes,
				b.maxItems,
				b.maxBytes,
				func(v any) int { return v.(*cachedVersionedSlice[T]).sizeBytes },
				func(_, v any) bool {
					existing := v.(*cachedVersionedSlice[T])
					return existing.extGen != extGen || existing.v1 != v1 || existing.v2 != v2 || existing.v3 != v3
				},
				func(v any) *atomic.Bool { return &v.(*cachedVersionedSlice[T]).referenced },
			)
		}
	} else if b.count.Load() >= b.maxItems {
		if _, exists := b.entries.Load(key); !exists {
			b.entries.Range(func(k, v any) bool {
				existing := v.(*cachedVersionedSlice[T])
				if existing.extGen != extGen || existing.v1 != v1 || existing.v2 != v2 || existing.v3 != v3 {
					if _, loaded := b.entries.LoadAndDelete(k); loaded {
						b.count.Add(-1)
					}
				}
				return true
			})
			if b.count.Load() >= b.maxItems {
				toEvict := max(1, int(b.maxItems)/4)
				b.entries.Range(func(k, _ any) bool {
					if _, loaded := b.entries.LoadAndDelete(k); loaded {
						b.count.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	if prev, loaded := b.entries.Swap(key, stored); !loaded {
		b.count.Add(1)
		if b.maxBytes > 0 {
			b.bytes.Add(int64(sizeBytes))
		}
	} else if b.maxBytes > 0 {
		b.bytes.Add(int64(sizeBytes) - int64(prev.(*cachedVersionedSlice[T]).sizeBytes))
	}
	b.evictMu.Unlock()
}
