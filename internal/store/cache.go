package store

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	domAuth cacheDomain = 1 << iota
	domCase
	domHeatmap
	domMood
	domWHO5
	domFriend
	domSchool
	domCounselorAssign
	domPasscode
	domInvites
	domAdminUsers
	domPush
	domAll = domAuth | domCase | domHeatmap | domMood | domWHO5 | domFriend | domSchool | domCounselorAssign | domPasscode | domInvites | domAdminUsers | domPush
)

const (
	authCacheShardCount            = 16
	friendCacheShardCount          = 16
	friendCodeCacheShardCount      = 16
	friendPairCacheShardCount      = 16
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
	maxCounselorCasesBytes         = 12 << 20
	maxCounselorCasesEntryBytes    = 512 << 10
	maxStudentCasesEntries         = 512
	maxStudentCasesBytes           = 8 << 20
	maxStudentCasesEntryBytes      = 256 << 10
	maxSchoolEscalatedEntries      = 128
	maxSchoolEscalatedBytes        = 4 << 20
	maxSchoolEscalatedEntryBytes   = 512 << 10
	maxCaseDetailEntries           = 512
	maxCaseDetailBytes             = 12 << 20
	maxCaseDetailEntryBytes        = 512 << 10
	maxCaseByIDEntries             = 2048
	maxFriendsListEntries          = 512
	maxFriendsListBytes            = 8 << 20
	maxFriendsListEntryBytes       = 256 << 10
	maxFriendMessagesPerShard      = 16
	maxFriendMessagesBytesPerShard = 768 << 10
	maxFriendMessagesEntryBytes    = 512 << 10
	maxFriendshipMetaPerShard      = 64
	scopedVersionStripeCount       = 4096
	maxSchoolExistsEntries         = 256
	maxSchoolSLAEntries            = 256
	maxSchoolsListEntries          = 64
	maxCounselorAssignEntries      = 512
	maxCounselorSchoolsEntries     = 512
	maxCounselorSchoolRowsEntries  = 256
	maxAdminListEntries            = 64
	summarySingleflightTimeout     = 15 * time.Second
)

const (
	walIndexHeaderPairBytes = 96
	walIndexHeaderHalfBytes = 48
	shmMmapBytes            = 4096
	shmTornReadRetries      = 3
)

type scopedVersionMap struct {
	stripes [scopedVersionStripeCount]atomic.Uint64
}

func (m *scopedVersionMap) get(key string) uint64 {
	if m == nil || key == "" {
		return 0
	}
	return m.stripes[stringShardIndex(key, scopedVersionStripeCount-1)].Load()
}

func (m *scopedVersionMap) getOrCreatePtr(key string) *atomic.Uint64 {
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
	panicVal          any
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
					call.panicVal = recovered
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
		panic(call.panicVal)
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
	data []byte
}

type dbFileStamp struct {
	dbExists   bool
	dbIno      uint64
	dbSize     int64
	dbModNano  int64
	walExists  bool
	walIno     uint64
	walSize    int64
	walModNano int64
	shmExists  bool
	shmIno     uint64
	shmHasHdr  bool
	shmTorn    bool
	shmWords   [6]uint64
}

type cachedAuthEntry struct {
	extGen        uint64
	authGen       uint64
	userVer       uint64
	userVerPtr    *atomic.Uint64
	user          User
	expiresAt     time.Time
	expiresAtNano int64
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

type schoolVerSnap struct {
	schoolID string
	ver      uint64
}

type cachedCounselorCasesEntry struct {
	extGen     uint64
	authGen    uint64
	assignVer  uint64
	caseEpoch  uint64
	schoolVers []schoolVerSnap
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
	extGen    uint64
	caseEpoch uint64
	caseVer   uint64
	authGen   uint64
	sizeBytes int
	detail    CaseDetail
}

type adminUsersCacheKey struct {
	schoolFilter string
	roleFilter   string
	scoped       bool
}

type cachedVersionedSlice[T any] struct {
	extGen uint64
	v1     uint64
	v2     uint64
	v3     uint64
	items  []T
}

type boundedVersionedSliceCache[K comparable, T any] struct {
	entries  sync.Map
	count    atomic.Int32
	evictMu  sync.Mutex
	genExt   uint64
	genV1    uint64
	genV2    uint64
	genV3    uint64
	maxItems int32
}

type cachedCaseByIDEntry struct {
	extGen    uint64
	caseEpoch uint64
	caseVer   uint64
	authGen   uint64
	item      Case
}

type cachedFriendsListEntry struct {
	extGen     uint64
	authGen    uint64
	friendGen  uint64
	userVer    uint64
	verPtr     *atomic.Uint64
	sizeBytes  int
	entries    []FriendEntry
	byCode     map[string]int
	referenced atomic.Bool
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
	mu         sync.RWMutex
	genExt     uint64
	genAuth    uint64
	genFriend  uint64
	metaGenExt uint64
	metaGenAut uint64
	metaGenFrd uint64
	metaGen    uint64
	totalBytes int
	messages   map[friendMessagesCacheKey]*cachedFriendMessagesEntry
	meta       map[string]cachedFriendshipMetaEntry
	_          [48]byte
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

type cachedSchoolSLAEntry struct {
	extGen     uint64
	schoolGen  uint64
	orangeMins int
	yellowMins int
}

type cachedCounselorSchoolsEntry struct {
	extGen    uint64
	assignVer uint64
	schoolIDs []string
}

type cachedSchoolsEntry struct {
	extGen    uint64
	schoolGen uint64
	assignVer uint64
	schools   []School
}

type storeReadCache struct {
	authShards       [authCacheShardCount]authCacheShard
	friendCodeShards [friendCodeCacheShardCount]friendCodeCacheShard
	friendPairShards [friendPairCacheShardCount]friendPairCacheShard
	friendMsgsShards [friendCacheShardCount]friendMessagesShard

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

	friendsListMap     sync.Map
	friendsListCount   atomic.Int32
	friendsListBytes   atomic.Int64
	friendsListEvictMu sync.Mutex
	friendsListGenExt  uint64
	friendsListGenAuth uint64
	friendsListGenFrd  uint64

	heatmapsMap     sync.Map
	heatmapsCount   atomic.Int32
	heatmapsEvictMu sync.Mutex
	heatmapGenExt   uint64

	moodSummariesMap sync.Map
	moodSummariesCnt atomic.Int32
	moodEvictMu      sync.Mutex
	moodGenExt       uint64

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

	caseByIDMap     sync.Map
	caseByIDCount   atomic.Int32
	caseByIDEvictMu sync.Mutex
	caseByIDGenExt  uint64
	caseByIDGenAuth uint64

	schoolExistsMap     sync.Map
	schoolExistsCount   atomic.Int32
	schoolExistsEvictMu sync.Mutex
	schoolExistsGenExt  uint64
	schoolExistsGenSch  uint64

	schoolSLAMap     sync.Map
	schoolSLACount   atomic.Int32
	schoolSLAEvictMu sync.Mutex
	schoolSLAGenExt  uint64
	schoolSLAGenSch  uint64

	schoolsListMap     sync.Map
	schoolsListCount   atomic.Int32
	schoolsListEvictMu sync.Mutex
	schoolsListGenExt  uint64
	schoolsListGenSch  uint64

	counselorAssignedMap     sync.Map
	counselorAssignedCount   atomic.Int32
	counselorAssignedEvictMu sync.Mutex
	counselorAssignedGenExt  uint64

	counselorSchoolsMap     sync.Map
	counselorSchoolsCount   atomic.Int32
	counselorSchoolsEvictMu sync.Mutex
	counselorSchoolsExt     uint64

	counselorSchoolRowsMap     sync.Map
	counselorSchoolRowsCount   atomic.Int32
	counselorSchoolRowsEvictMu sync.Mutex
	counselorSchoolRowsExt     uint64
	counselorSchoolRowsSch     uint64

	staffCaseDetailsMap    sync.Map
	staffCaseDetailCount   atomic.Int32
	staffCaseDetailBytes   atomic.Int64
	staffCaseDetailEvictMu sync.Mutex
	staffCaseDetailGenExt  uint64

	adminUsersCache   boundedVersionedSliceCache[adminUsersCacheKey, AdminManagedUser]
	adminInvitesCache boundedVersionedSliceCache[string, InviteCode]

	heatmapFlight     summarySingleflight[SchoolHeatmap]
	moodSummaryFlight summarySingleflight[SchoolMoodSummary]
}

func newStoreReadCache(_ *Store) *storeReadCache {
	c := &storeReadCache{
		adminUsersCache:   boundedVersionedSliceCache[adminUsersCacheKey, AdminManagedUser]{maxItems: maxAdminListEntries},
		adminInvitesCache: boundedVersionedSliceCache[string, InviteCode]{maxItems: maxAdminListEntries},
	}

	for i := range c.friendMsgsShards {
		c.friendMsgsShards[i].messages = make(map[friendMessagesCacheKey]*cachedFriendMessagesEntry, 16)
		c.friendMsgsShards[i].meta = make(map[string]cachedFriendshipMetaEntry, 16)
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

func cloneHeatmap(src SchoolHeatmap) SchoolHeatmap {
	out := src
	out.ByLocation = cloneSliceNonNil(src.ByLocation)
	out.ByTimeBucket = cloneSliceNonNil(src.ByTimeBucket)
	out.ByCategory = cloneSliceNonNil(src.ByCategory)
	return out
}

func cloneMoodSummary(src SchoolMoodSummary) SchoolMoodSummary {
	out := src
	out.Daily = cloneSliceNonNil(src.Daily)
	return out
}

func cloneCaseDetail(src CaseDetail) CaseDetail {
	out := src
	out.Messages = cloneSliceNonNil(src.Messages)
	out.Attachments = cloneSliceNonNil(src.Attachments)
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
	for i := range msgs {
		totalReactions += len(msgs[i].Reactions)
		if msgs[i].ReplyTo != nil {
			reply := *msgs[i].ReplyTo
			msgs[i].ReplyTo = &reply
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
		total += int(unsafe.Sizeof(*att)) + len(att.ID) + len(att.CaseID) + len(att.SHA256Hash) + len(att.FilePath) + len(att.MimeType) + len(att.MetadataNote) + len(att.CreatedAt)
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
	iChange := *(*uint32)(unsafe.Pointer(&rawBytes[8]))
	return iChange, hdr[4]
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
		return left.shmWords == right.shmWords
	}
	return *left == *right
}

func readSHMMappingMatchesKnown(m *shmMapping, expected [6]uint64) (bool, bool) {
	if m == nil || len(m.data) < walIndexHeaderPairBytes {
		return false, false
	}
	base := unsafe.Pointer(&m.data[0])
	c1 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 56)))
	w1 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 8)))
	if c1 != w1 || w1 != expected[1] || (*[8]byte)(unsafe.Pointer(&w1))[4] == 0 {
		runtime.KeepAlive(m)
		return false, true
	}
	c5 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 88)))
	w5 := atomic.LoadUint64((*uint64)(unsafe.Add(base, 40)))
	runtime.KeepAlive(m)
	if c5 != w5 || w5 != expected[5] {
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

func (s *Store) readSHMMmapHeader() ([6]uint64, bool, bool, bool) {
	return readSHMMappingHeader(s.shmMapping.Load())
}

func (s *Store) ensureStatFDsLocked() {
	if s.dbPath == "" {
		return
	}
	s.refreshStatFDs(true, true, true)
}

func (s *Store) publishSHMMapping(fd int, size int64) bool {
	if size < shmMmapBytes {
		return false
	}
	data := mmapReadOnlySHM(fd, size)
	if len(data) < walIndexHeaderPairBytes {
		munmapReadOnlySHM(data)
		return false
	}
	mapping := &shmMapping{data: data}
	runtime.AddCleanup(mapping, munmapReadOnlySHM, data)
	s.shmMapping.Store(mapping)
	return true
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
			if _, _, _, ok := fstatStamp(*fd); ok {
				return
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
			if _, size, _, ok := fstatStamp(s.shmFD); ok {
				if s.shmMapping.Load() == nil && size >= shmMmapBytes {
					if s.publishSHMMapping(s.shmFD, size) {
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
				if _, size, _, ok := fstatStamp(newFD); ok && size >= shmMmapBytes {
					s.publishSHMMapping(newFD, size)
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
			stamp.dbIno = ino
			stamp.dbSize = size
			stamp.dbModNano = modNano
		} else {
			needDB = true
			if ino, size, modNano, ok := statPathStamp(s.dbPath); ok {
				stamp.dbExists = true
				stamp.dbIno = ino
				stamp.dbSize = size
				stamp.dbModNano = modNano
			}
		}
	} else if ino, size, modNano, ok := statPathStamp(s.dbPath); ok {
		needDB = true
		stamp.dbExists = true
		stamp.dbIno = ino
		stamp.dbSize = size
		stamp.dbModNano = modNano
	}

	if s.walFD >= 0 {
		if ino, size, modNano, ok := fstatStamp(s.walFD); ok {
			stamp.walExists = true
			stamp.walIno = ino
			stamp.walSize = size
			stamp.walModNano = modNano
		} else {
			needWAL = true
			if ino, size, modNano, ok := statPathStamp(s.walPath); ok {
				stamp.walExists = true
				stamp.walIno = ino
				stamp.walSize = size
				stamp.walModNano = modNano
			}
		}
	} else if ino, size, modNano, ok := statPathStamp(s.walPath); ok {
		needWAL = true
		stamp.walExists = true
		stamp.walIno = ino
		stamp.walSize = size
		stamp.walModNano = modNano
	}

	if s.shmPath != "" {
		if s.shmFD >= 0 {
			if ino, size, _, ok := fstatStamp(s.shmFD); ok {
				stamp.shmExists = true
				stamp.shmIno = ino
				if hdr, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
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
					stamp.shmIno = ino
					if size >= walIndexHeaderPairBytes {
						stamp.shmWords, stamp.shmHasHdr, stamp.shmTorn = readSHMHeaderPath(s.shmPath)
					}
				}
			}
		} else if ino, size, _, ok := statPathStamp(s.shmPath); ok {
			needSHM = true
			stamp.shmExists = true
			stamp.shmIno = ino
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

func (s *Store) stampMatchesKnown() bool {
	if s.dbPath == "" {
		return true
	}
	known := s.knownStamp.Load()
	if known != nil && known.shmHasHdr {
		if matched, mapped := readSHMMappingMatchesKnown(s.shmMapping.Load(), known.shmWords); mapped {
			return matched
		}
	}
	if hdr, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
		if torn {
			return false
		}
		if valid {
			return known != nil && known.shmHasHdr && known.shmWords == hdr
		}
	}
	cur := s.statDisk()
	if cur.shmTorn {
		return false
	}
	known = s.knownStamp.Load()
	return known != nil && stampsMatch(known, &cur)
}

func (s *Store) syncExternalStamp(domain cacheDomain) (uint64, bool) {
	if s.readCache == nil {
		return 0, false
	}
	if s.dbPath == "" {
		return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
	}
	for spin := 0; ; spin++ {
		known := s.knownStamp.Load()
		if known != nil && known.shmHasHdr {
			if matched, mapped := readSHMMappingMatchesKnown(s.shmMapping.Load(), known.shmWords); mapped {
				if matched {
					return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
				}
				if s.knownStamp.Load() != known {
					continue
				}
				if (s.commitPublishSeq.Load()&1) != 0 && (s.localWritingMask.Load()&uint32(domain)) == 0 && spin < 64 {
					runtime.Gosched()
					continue
				}
				return s.syncExternalStampSlow(domain, true)
			}
		}
		break
	}
	if hdr, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
		if torn {
			return 0, false
		}
		if valid {
			known := s.knownStamp.Load()
			if known != nil && known.shmHasHdr && known.shmWords == hdr {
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
		known := s.knownStamp.Load()
		if known != nil && stampsMatch(known, &curStamp) {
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
	if hdr, valid, torn, mapped := s.readSHMMmapHeader(); mapped {
		if torn {
			return 0, false
		}
		if valid {
			recheck := dbFileStamp{
				shmExists: true,
				shmHasHdr: true,
				shmWords:  hdr,
			}
			known := s.knownStamp.Load()
			if known == nil || !stampsMatch(known, &recheck) {
				s.externalGen.Add(1)
				s.knownStamp.Store(&recheck)
			}
			return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
		}
	}
	s.ensureStatFDsLocked()
	recheck := s.statDisk()
	if recheck.shmTorn {
		return 0, false
	}
	known := s.knownStamp.Load()
	if known == nil || !stampsMatch(known, &recheck) {
		s.externalGen.Add(1)
		s.knownStamp.Store(&recheck)
	}
	return s.externalGen.Load(), (s.localWritingMask.Load() & uint32(domain)) == 0
}

func (s *Store) AuthCacheGen() (uint64, uint64) {
	extGen, ok := s.syncExternalStamp(domAuth)
	if !ok {
		return 0, 0
	}
	return extGen, s.authMutationSeq.Load()
}

func (s *Store) AuthTokensFresh(snapExt, snapAuthSeq uint64) bool {
	if snapExt == 0 || snapAuthSeq == 0 {
		return false
	}
	extGen, ok := s.syncExternalStamp(domAuth)
	if !ok {
		return false
	}
	return extGen == snapExt && s.authMutationSeq.Load() == snapAuthSeq
}

func (s *Store) CounselorCasesCacheToken(counselorID string) (extGen, authGen, assignGen, caseGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domAuth | domCounselorAssign | domCase)
	if !ok {
		return 0, 0, 0, 0, false
	}
	return extGen, s.authGen.Load(), s.counselorAssignGen.Load(), s.caseGen.Load(), true
}

func (s *Store) CounselorCasesCacheTokenFor(counselorID, schoolFilter string) (extGen, authGen, assignVer, scopeCaseVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domAuth | domCounselorAssign | domCase)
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
	extGen, ok = s.syncExternalStamp(domCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.caseGen.Load(), true
}

func (s *Store) StudentCasesCacheTokenFor(studentID string) (extGen, studentVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.studentCasesScopedVer(strings.TrimSpace(studentID)), true
}

func (s *Store) CaseDetailCacheTokenFor(caseID string) (extGen, detailVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.caseDetailScopedVer(strings.TrimSpace(caseID)), true
}

func (s *Store) CounselorCaseDetailCacheTokenFor(caseID string) (extGen, detailVer, authGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domCase | domAuth)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.caseDetailScopedVer(strings.TrimSpace(caseID)), s.authGen.Load(), true
}

func (s *Store) SchoolCasesCacheToken() (extGen, caseGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domCase)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.caseGen.Load(), true
}

func (s *Store) SchoolCasesCacheTokenFor(schoolID string) (extGen, schoolCaseVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domCase)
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
	extGen, ok = s.syncExternalStamp(domHeatmap)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.heatmapGen.Load(), true
}

func (s *Store) HeatmapCacheTokenFor(schoolID string) (extGen, schoolHeatmapVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domHeatmap)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.schoolHeatmapScopedVer(strings.TrimSpace(schoolID)), true
}

func (s *Store) HeatmapAndSchoolsCacheToken(schoolID string) (extGen, schoolHeatmapVer, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domHeatmap | domSchool)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.schoolHeatmapScopedVer(strings.TrimSpace(schoolID)), s.schoolGen.Load(), true
}

func (s *Store) MoodSummaryCacheToken() (extGen, moodGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.moodGen.Load(), true
}

func (s *Store) MoodSummaryCacheTokenFor(schoolID string) (extGen, schoolMoodVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.schoolMoodScopedVer(strings.TrimSpace(schoolID)), true
}

func (s *Store) MoodSummaryAndSchoolsCacheToken(schoolID, counselorID string) (extGen, schoolMoodVer, schoolGen, assignVer uint64, ok bool) {
	cleanCounselor := strings.TrimSpace(counselorID)
	mask := domMood | domSchool
	if cleanCounselor != "" {
		mask |= domCounselorAssign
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
	extGen, ok = s.syncExternalStamp(domAuth | domFriend)
	if !ok {
		return 0, 0, 0, 0, false
	}
	userVer = s.readCache.getUserFriendVer(strings.TrimSpace(actorID))
	return extGen, s.authGen.Load(), s.friendGen.Load(), userVer, true
}

func (s *Store) FriendMessagesCacheToken(friendshipID string) (extGen, authGen, friendGen, msgVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domAuth | domFriend)
	if !ok {
		return 0, 0, 0, 0, false
	}
	msgVer = s.readCache.getFriendshipMsgVer(strings.TrimSpace(friendshipID))
	return extGen, s.authGen.Load(), s.friendGen.Load(), msgVer, true
}

func (s *Store) SchoolsCacheToken() (extGen, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domSchool)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.schoolGen.Load(), true
}

func (s *Store) CounselorSchoolsCacheToken() (extGen, schoolGen, assignGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domSchool | domCounselorAssign)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.schoolGen.Load(), s.counselorAssignGen.Load(), true
}

func (s *Store) CounselorSchoolsCacheTokenFor(counselorID string) (extGen, schoolGen, assignVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domSchool | domCounselorAssign)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.schoolGen.Load(), s.counselorAssignScopedVer(strings.TrimSpace(counselorID)), true
}

func (s *Store) AdminInvitesCacheToken() (extGen, invitesGen, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domInvites | domSchool)
	if !ok {
		return 0, 0, 0, false
	}
	return extGen, s.invitesGen.Load(), s.schoolGen.Load(), true
}

func (s *Store) AdminUsersCacheToken() (extGen, adminUsersGen, assignGen, schoolGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domAdminUsers | domCounselorAssign | domSchool)
	if !ok {
		return 0, 0, 0, 0, false
	}
	return extGen, s.adminUsersGen.Load(), s.counselorAssignGen.Load(), s.schoolGen.Load(), true
}

func (s *Store) UserCheckinsCacheToken() (extGen, moodGen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.moodGen.Load(), true
}

func (s *Store) UserCheckinsCacheTokenFor(userID string) (extGen, userMoodVer uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domMood)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.userMoodScopedVer(strings.TrimSpace(userID)), true
}

func (s *Store) UserWHO5CacheToken() (extGen, who5Gen uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domWHO5)
	if !ok {
		return 0, 0, false
	}
	return extGen, s.who5Gen.Load(), true
}

func (s *Store) UserWHO5CacheTokenFor(userID string) (extGen, userWHO5Ver uint64, ok bool) {
	extGen, ok = s.syncExternalStamp(domWHO5)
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

func (s *Store) canCommitCacheWrite(domain cacheDomain, snapExt, snapDom uint64, domCounter *atomic.Uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		domCounter.Load() == snapDom &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitScopedWrite(domain cacheDomain, snapExt, snapEpoch uint64, epochCounter *atomic.Uint64, key string, vers *scopedVersionMap, snapScoped uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		epochCounter.Load() == snapEpoch &&
		vers.get(key) == snapScoped &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitSchoolAssignedWrite(snapExt, snapSchool, snapAssignEpoch uint64, counselorID string, snapAssignScoped uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domSchool|domCounselorAssign)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.schoolGen.Load() == snapSchool &&
		s.globalAssignEpoch.Load() == snapAssignEpoch &&
		s.readCache.counselorAssign.get(counselorID) == snapAssignScoped &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitAuthCacheWrite(snapExt, snapAuth, snapAuthMut uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domAuth)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.authGen.Load() == snapAuth &&
		s.authMutationSeq.Load() == snapAuthMut &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitCacheWrite2(domain cacheDomain, snapExt, snapDom1 uint64, domCounter1 *atomic.Uint64, snapDom2 uint64, domCounter2 *atomic.Uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		domCounter1.Load() == snapDom1 &&
		domCounter2.Load() == snapDom2 &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitCacheWrite3(domain cacheDomain, snapExt, snapDom1 uint64, domCounter1 *atomic.Uint64, snapDom2 uint64, domCounter2 *atomic.Uint64, snapDom3 uint64, domCounter3 *atomic.Uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domain)) == 0 &&
		s.externalGen.Load() == snapExt &&
		domCounter1.Load() == snapDom1 &&
		domCounter2.Load() == snapDom2 &&
		domCounter3.Load() == snapDom3 &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitCounselorCasesCache(snapExt, snapAuth, snapAssignVer, snapCaseEpoch uint64, counselorID string, schoolVers []schoolVerSnap) bool {
	if s.readCache == nil ||
		(s.localWritingMask.Load()&uint32(domAuth|domCounselorAssign|domCase)) != 0 ||
		s.externalGen.Load() != snapExt ||
		s.authGen.Load() != snapAuth ||
		s.counselorAssignScopedVer(counselorID) != snapAssignVer ||
		s.globalCaseEpoch.Load() != snapCaseEpoch ||
		!s.stampMatchesKnown() {
		return false
	}
	for _, sv := range schoolVers {
		if s.readCache.schoolCaseVer.get(sv.schoolID) != sv.ver {
			return false
		}
	}
	return true
}

func (s *Store) canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domAuth|domFriend)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.authGen.Load() == snapAuth &&
		s.friendGen.Load() == snapFriend &&
		s.stampMatchesKnown()
}

func (s *Store) canCommitFriendshipMetaCache(snapExt, snapAuth, snapFriend, snapMetaGen uint64) bool {
	return s.readCache != nil &&
		(s.localWritingMask.Load()&uint32(domAuth|domFriend)) == 0 &&
		s.externalGen.Load() == snapExt &&
		s.authGen.Load() == snapAuth &&
		s.friendGen.Load() == snapFriend &&
		s.friendshipMetaGen.Load() == snapMetaGen &&
		s.stampMatchesKnown()
}

func (s *Store) bumpDomains(domains cacheDomain) {
	if domains&domAuth != 0 {
		s.authGen.Add(1)
		s.authMutationSeq.Add(1)
	}
	if domains&(domAuth|domPasscode) != 0 {
		s.passcodeGen.Add(1)
	}
	if domains&domCase != 0 {
		s.caseGen.Add(1)
	}
	if domains&domHeatmap != 0 {
		s.heatmapGen.Add(1)
	}
	if domains&domMood != 0 {
		s.moodGen.Add(1)
	}
	if domains&domWHO5 != 0 {
		s.who5Gen.Add(1)
	}
	if domains&domFriend != 0 {
		s.friendGen.Add(1)
		s.friendshipMetaGen.Add(1)
	}
	if domains&domSchool != 0 {
		s.schoolGen.Add(1)
	}
	if domains&domCounselorAssign != 0 {
		s.counselorAssignGen.Add(1)
	}
	if domains&domInvites != 0 {
		s.invitesGen.Add(1)
	}
	if domains&domAdminUsers != 0 {
		s.adminUsersGen.Add(1)
	}
}

func (s *Store) bumpAllGlobalEpochs(domains cacheDomain) {
	if domains&domCase != 0 {
		s.globalCaseEpoch.Add(1)
	}
	if domains&domHeatmap != 0 {
		s.globalHeatmapEpoch.Add(1)
	}
	if domains&domMood != 0 {
		s.globalMoodEpoch.Add(1)
	}
	if domains&domWHO5 != 0 {
		s.globalWHO5Epoch.Add(1)
	}
	if domains&domSchool != 0 {
		s.globalSchoolEpoch.Add(1)
	}
	if domains&domCounselorAssign != 0 {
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
	if entry.userVerPtr != nil && entry.userVerPtr.Load() != entry.userVer {
		return cachedAuthEntry{}, false
	}
	markClockReferenced(&slot.referenced)
	return *entry, true
}

func (c *storeReadCache) putAuth(tokenDigest [sha256.Size]byte, entry cachedAuthEntry, now time.Time, canCommit func() bool) {
	if entry.expiresAtNano == 0 && !entry.expiresAt.IsZero() {
		entry.expiresAtNano = entry.expiresAt.UnixNano()
	}
	verPtr := c.userAuthVer.getOrCreatePtr(entry.user.ID)
	entry.userVerPtr = verPtr
	entry.userVer = verPtr.Load()
	shard := &c.authShards[tokenDigest[0]&(authCacheShardCount-1)]
	shard.evictMu.Lock()
	if verPtr.Load() != entry.userVer || (canCommit != nil && !canCommit()) {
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
				staleUser := existing.userVerPtr != nil && existing.userVerPtr.Load() != existing.userVer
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
	entry.heatmap = cloneHeatmap(entry.heatmap)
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
	entry.summary = cloneMoodSummary(entry.summary)
	c.moodEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.moodEvictMu.Unlock()
		return
	}
	if c.moodGenExt != entry.extGen {
		c.moodSummariesMap.Clear()
		c.moodSummariesCnt.Store(0)
		c.moodGenExt = entry.extGen
	} else if c.moodSummariesCnt.Load() >= maxMoodCacheEntries {
		if _, exists := c.moodSummariesMap.Load(key); !exists {
			c.moodSummariesMap.Range(func(k, v any) bool {
				existing := v.(*cachedMoodSummaryEntry)
				mk := k.(schoolDaysCacheKey)
				if existing.extGen != entry.extGen ||
					existing.moodEpoch != entry.moodEpoch ||
					existing.schoolMoodVer != c.schoolMoodVer.get(mk.schoolID) {
					if _, loaded := c.moodSummariesMap.LoadAndDelete(k); loaded {
						c.moodSummariesCnt.Add(-1)
					}
				}
				return true
			})
			if c.moodSummariesCnt.Load() >= maxMoodCacheEntries {
				toEvict := max(1, maxMoodCacheEntries/4)
				c.moodSummariesMap.Range(func(k, _ any) bool {
					if _, loaded := c.moodSummariesMap.LoadAndDelete(k); loaded {
						c.moodSummariesCnt.Add(-1)
						toEvict--
					}
					return toEvict > 0
				})
			}
		}
	}
	stored := entry
	if _, loaded := c.moodSummariesMap.Swap(key, &stored); !loaded {
		c.moodSummariesCnt.Add(1)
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
	sizeBytes := estimateMoodCheckinsBytes(checkins)
	if sizeBytes > maxMoodCheckinsEntryBytes {
		return
	}
	stored := &cachedMoodCheckinsEntry{
		extGen:      extGen,
		moodEpoch:   moodEpoch,
		userMoodVer: userMoodVer,
		sizeBytes:   sizeBytes,
		checkins:    cloneSliceNonNil(checkins),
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
	sizeBytes := estimateWHO5Bytes(assessments)
	if sizeBytes > maxWHO5EntryBytes {
		return
	}
	stored := &cachedWHO5Entry{
		extGen:      extGen,
		who5Epoch:   who5Epoch,
		userWHO5Ver: userWHO5Ver,
		sizeBytes:   sizeBytes,
		assessments: cloneSliceNonNil(assessments),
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
	sizeBytes := estimateCasesSliceBytes(entry.cases)
	if sizeBytes > maxCounselorCasesEntryBytes {
		return
	}
	entry.sizeBytes = sizeBytes
	entry.cases = cloneSliceNonNil(entry.cases)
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
	sizeBytes := estimateCasesSliceBytes(cases)
	if sizeBytes > maxStudentCasesEntryBytes {
		return
	}
	stored := &cachedCasesSliceEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		scopedVer: studentVer,
		sizeBytes: sizeBytes,
		cases:     cloneSliceNonNil(cases),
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
	sizeBytes := estimateCasesSliceBytes(cases)
	if sizeBytes > maxSchoolEscalatedEntryBytes {
		return
	}
	stored := &cachedCasesSliceEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		scopedVer: scopedVer,
		caseGen:   caseGen,
		sizeBytes: sizeBytes,
		cases:     cloneSliceNonNil(cases),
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
	sizeBytes := estimateCaseDetailBytes(entry.detail)
	if sizeBytes > maxCaseDetailEntryBytes {
		return
	}
	entry.sizeBytes = sizeBytes
	entry.detail = cloneCaseDetail(entry.detail)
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
	raw, ok := c.caseByIDMap.Load(caseID)
	if !ok {
		return Case{}, false
	}
	entry := raw.(*cachedCaseByIDEntry)
	if entry.extGen != extGen || entry.caseEpoch != caseEpoch || entry.caseVer != caseVer || entry.authGen != authGen {
		return Case{}, false
	}
	return entry.item, true
}

func (c *storeReadCache) putCaseByID(caseID string, extGen, caseEpoch, caseVer, authGen uint64, item Case, canCommit func() bool) {
	if c == nil || caseID == "" {
		return
	}
	c.caseByIDEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.caseByIDEvictMu.Unlock()
		return
	}
	if c.caseByIDGenExt != extGen || c.caseByIDGenAuth != authGen {
		c.caseByIDMap.Clear()
		c.caseByIDCount.Store(0)
		c.caseByIDGenExt = extGen
		c.caseByIDGenAuth = authGen
	} else if c.caseByIDCount.Load() >= maxCaseByIDEntries {
		if _, exists := c.caseByIDMap.Load(caseID); !exists {
			toEvict := max(1, maxCaseByIDEntries/4)
			c.caseByIDMap.Range(func(k, _ any) bool {
				if _, loaded := c.caseByIDMap.LoadAndDelete(k); loaded {
					c.caseByIDCount.Add(-1)
					toEvict--
				}
				return toEvict > 0
			})
		}
	}
	stored := cachedCaseByIDEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		caseVer:   caseVer,
		authGen:   authGen,
		item:      item,
	}
	if _, loaded := c.caseByIDMap.Swap(caseID, &stored); !loaded {
		c.caseByIDCount.Add(1)
	}
	c.caseByIDEvictMu.Unlock()
}

func (c *storeReadCache) setCaseByIDDirect(caseID string, extGen, caseEpoch, caseVer, authGen uint64, item Case) {
	if c == nil || caseID == "" {
		return
	}
	c.caseByIDEvictMu.Lock()
	if c.caseByIDGenExt != extGen || c.caseByIDGenAuth != authGen {
		c.caseByIDMap.Clear()
		c.caseByIDCount.Store(0)
		c.caseByIDGenExt = extGen
		c.caseByIDGenAuth = authGen
	} else if c.caseByIDCount.Load() >= maxCaseByIDEntries {
		if _, exists := c.caseByIDMap.Load(caseID); !exists {
			toEvict := max(1, maxCaseByIDEntries/4)
			c.caseByIDMap.Range(func(k, _ any) bool {
				if _, loaded := c.caseByIDMap.LoadAndDelete(k); loaded {
					c.caseByIDCount.Add(-1)
					toEvict--
				}
				return toEvict > 0
			})
		}
	}
	stored := cachedCaseByIDEntry{
		extGen:    extGen,
		caseEpoch: caseEpoch,
		caseVer:   caseVer,
		authGen:   authGen,
		item:      item,
	}
	if _, loaded := c.caseByIDMap.Swap(caseID, &stored); !loaded {
		c.caseByIDCount.Add(1)
	}
	c.caseByIDEvictMu.Unlock()
}

func (c *storeReadCache) deleteCaseByID(caseID string) {
	if c == nil || caseID == "" {
		return
	}
	c.caseByIDEvictMu.Lock()
	if _, loaded := c.caseByIDMap.LoadAndDelete(caseID); loaded {
		c.caseByIDCount.Add(-1)
	}
	c.caseByIDEvictMu.Unlock()
}

func (c *storeReadCache) getUserFriendVer(userID string) uint64 {
	return c.userFriendVer.get(userID)
}

func (c *storeReadCache) getOrCreateUserFriendVer(userID string) (uint64, *atomic.Uint64) {
	ptr := c.userFriendVer.getOrCreatePtr(userID)
	return ptr.Load(), ptr
}

func (c *storeReadCache) bumpUserFriendVersions(_ *Store, userIDs ...string) {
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
	if entry.verPtr != nil {
		ver = entry.verPtr.Load()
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
	if entry.byCode != nil {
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
	sizeBytes := estimateFriendsListBytes(entries)
	if sizeBytes > maxFriendsListEntryBytes {
		return
	}
	cloned := cloneSliceNonNil(entries)
	var byCode map[string]int
	if len(cloned) > 8 {
		byCode = make(map[string]int, len(cloned))
		for i := range cloned {
			if cloned[i].FriendCode != "" {
				byCode[cloned[i].FriendCode] = i
			}
		}
	}
	verPtr := c.userFriendVer.getOrCreatePtr(actorID)
	stored := &cachedFriendsListEntry{
		extGen:    extGen,
		authGen:   authGen,
		friendGen: friendGen,
		userVer:   userVer,
		verPtr:    verPtr,
		sizeBytes: sizeBytes,
		entries:   cloned,
		byCode:    byCode,
	}
	c.friendsListEvictMu.Lock()
	if verPtr.Load() != userVer || (canCommit != nil && !canCommit()) {
		c.friendsListEvictMu.Unlock()
		return
	}
	if c.friendsListGenExt != extGen || c.friendsListGenAuth != authGen || c.friendsListGenFrd != friendGen {
		c.friendsListMap.Clear()
		c.friendsListCount.Store(0)
		c.friendsListBytes.Store(0)
		c.friendsListGenExt = extGen
		c.friendsListGenAuth = authGen
		c.friendsListGenFrd = friendGen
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
					if existing.verPtr != nil {
						curVer = existing.verPtr.Load()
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

func (c *storeReadCache) bumpFriendshipMsgVersion(_ *Store, friendshipID string) {
	if friendshipID == "" {
		return
	}
	c.friendshipMsgVer.bump(friendshipID)
}

func (c *storeReadCache) getFriendMessagesEntry(key friendMessagesCacheKey, extGen, authGen, friendGen uint64) (FriendMessagesResult, uint64, bool) {
	shard := &c.friendMsgsShards[stringShardIndex(key.friendshipID, friendCacheShardCount-1)]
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
	shard := &c.friendMsgsShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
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
	sizeBytes := estimateFriendMessagesBytes(result)
	if sizeBytes > maxFriendMessagesEntryBytes {
		return
	}
	item := &cachedFriendMessagesEntry{
		extGen:    extGen,
		authGen:   authGen,
		friendGen: friendGen,
		msgVer:    msgVer,
		sizeBytes: sizeBytes,
		result:    cloneFriendMessagesResult(result),
	}
	verPtr := c.friendshipMsgVer.getOrCreatePtr(key.friendshipID)
	shard := &c.friendMsgsShards[stringShardIndex(key.friendshipID, friendCacheShardCount-1)]
	shard.mu.Lock()
	curVer := uint64(0)
	if verPtr != nil {
		curVer = verPtr.Load()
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
	shard := &c.friendMsgsShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.RLock()
	entry, ok := shard.meta[friendshipID]
	shard.mu.RUnlock()
	if !ok || entry.extGen != extGen || entry.authGen != authGen || entry.friendGen != friendGen || entry.metaGen != metaGen {
		return "", "", false
	}
	return entry.userLowID, entry.userHighID, true
}

func (c *storeReadCache) getFriendshipMetaAndMsgVer(friendshipID string, extGen, authGen, friendGen, metaGen uint64) (string, string, uint64, bool) {
	shard := &c.friendMsgsShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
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
	shard := &c.friendMsgsShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
	shard.mu.Lock()
	if canCommit != nil && !canCommit() {
		shard.mu.Unlock()
		return
	}
	if shard.metaGenExt != extGen || shard.metaGenAut != authGen || shard.metaGenFrd != friendGen || shard.metaGen != metaGen {
		clear(shard.meta)
		shard.metaGenExt = extGen
		shard.metaGenAut = authGen
		shard.metaGenFrd = friendGen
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
	shard := &c.friendMsgsShards[stringShardIndex(friendshipID, friendCacheShardCount-1)]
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
	if c.schoolExistsGenExt != entry.extGen || c.schoolExistsGenSch != entry.domGen {
		c.schoolExistsMap.Clear()
		c.schoolExistsCount.Store(0)
		c.schoolExistsGenExt = entry.extGen
		c.schoolExistsGenSch = entry.domGen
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
	if c.schoolSLAGenExt != extGen || c.schoolSLAGenSch != schoolGen {
		c.schoolSLAMap.Clear()
		c.schoolSLACount.Store(0)
		c.schoolSLAGenExt = extGen
		c.schoolSLAGenSch = schoolGen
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
	entry := cachedSchoolsEntry{
		extGen:    extGen,
		schoolGen: schoolGen,
		schools:   cloneSliceNonNil(schools),
	}
	c.schoolsListEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.schoolsListEvictMu.Unlock()
		return
	}
	if c.schoolsListGenExt != extGen || c.schoolsListGenSch != schoolGen {
		c.schoolsListMap.Clear()
		c.schoolsListCount.Store(0)
		c.schoolsListGenExt = extGen
		c.schoolsListGenSch = schoolGen
	} else if c.schoolsListCount.Load() >= maxSchoolsListEntries {
		if _, exists := c.schoolsListMap.Load(actorSchool); !exists {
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
	stored := entry
	if _, loaded := c.schoolsListMap.Swap(actorSchool, &stored); !loaded {
		c.schoolsListCount.Add(1)
	}
	c.schoolsListEvictMu.Unlock()
}

func (c *storeReadCache) getCounselorAssigned(key counselorSchoolKey, extGen, assignVer uint64) (bool, bool) {
	raw, ok := c.counselorAssignedMap.Load(key)
	if !ok {
		return false, false
	}
	entry := raw.(*cachedBoolEntry)
	if entry.extGen != extGen || entry.domGen != assignVer {
		return false, false
	}
	return entry.value, true
}

func (c *storeReadCache) putCounselorAssigned(key counselorSchoolKey, entry cachedBoolEntry, canCommit func() bool) {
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
				existing := v.(*cachedBoolEntry)
				ck := k.(counselorSchoolKey)
				if existing.extGen != entry.extGen ||
					(ck.counselorID == key.counselorID && existing.domGen != entry.domGen) ||
					existing.domGen < c.counselorAssign.get(ck.counselorID) {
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
	entry.schoolIDs = cloneSliceNonNil(entry.schoolIDs)
	c.counselorSchoolsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.counselorSchoolsEvictMu.Unlock()
		return
	}
	if c.counselorSchoolsExt != entry.extGen {
		c.counselorSchoolsMap.Clear()
		c.counselorSchoolsCount.Store(0)
		c.counselorSchoolsExt = entry.extGen
	} else if c.counselorSchoolsCount.Load() >= maxCounselorSchoolsEntries {
		if _, exists := c.counselorSchoolsMap.Load(counselorID); !exists {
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

func (c *storeReadCache) putCounselorSchoolRows(counselorID string, extGen, schoolGen, assignVer uint64, schools []School, canCommit func() bool) {
	entry := cachedSchoolsEntry{
		extGen:    extGen,
		schoolGen: schoolGen,
		assignVer: assignVer,
		schools:   cloneSliceNonNil(schools),
	}
	c.counselorSchoolRowsEvictMu.Lock()
	if canCommit != nil && !canCommit() {
		c.counselorSchoolRowsEvictMu.Unlock()
		return
	}
	if c.counselorSchoolRowsExt != extGen || c.counselorSchoolRowsSch != schoolGen {
		c.counselorSchoolRowsMap.Clear()
		c.counselorSchoolRowsCount.Store(0)
		c.counselorSchoolRowsExt = extGen
		c.counselorSchoolRowsSch = schoolGen
	} else if c.counselorSchoolRowsCount.Load() >= maxCounselorSchoolRowsEntries {
		if _, exists := c.counselorSchoolRowsMap.Load(counselorID); !exists {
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

func (c *storeReadCache) getStaffCaseDetail(key staffCaseDetailCacheKey, extGen, caseEpoch, caseVer, authGen uint64) (CaseDetail, bool) {
	entry, ok := c.getStaffCaseDetailEntry(key, extGen, caseEpoch, caseVer, authGen)
	if !ok {
		return CaseDetail{}, false
	}
	return cloneCaseDetail(entry.detail), true
}

func (c *storeReadCache) getStaffCaseDetailView(key staffCaseDetailCacheKey, extGen, caseEpoch, caseVer, authGen uint64) (CaseDetail, bool) {
	entry, ok := c.getStaffCaseDetailEntry(key, extGen, caseEpoch, caseVer, authGen)
	if !ok {
		return CaseDetail{}, false
	}
	return entry.detail, true
}

func (c *storeReadCache) putStaffCaseDetail(key staffCaseDetailCacheKey, entry cachedStaffCaseDetailEntry, currentAuthGen uint64, canCommit func() bool) {
	sizeBytes := estimateCaseDetailBytes(entry.detail)
	if sizeBytes > maxCaseDetailEntryBytes {
		return
	}
	entry.sizeBytes = sizeBytes
	entry.detail = cloneCaseDetail(entry.detail)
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
	b.putOwned(key, extGen, v1, v2, v3, cloneSliceNonNil(items), canCommit)
}

func (b *boundedVersionedSliceCache[K, T]) putOwned(key K, extGen, v1, v2, v3 uint64, items []T, canCommit func() bool) {
	if items == nil {
		items = []T{}
	}
	entry := cachedVersionedSlice[T]{
		extGen: extGen,
		v1:     v1,
		v2:     v2,
		v3:     v3,
		items:  items,
	}
	b.evictMu.Lock()
	if canCommit != nil && !canCommit() {
		b.evictMu.Unlock()
		return
	}
	if b.genExt != extGen || b.genV1 != v1 || b.genV2 != v2 || b.genV3 != v3 {
		b.entries.Clear()
		b.count.Store(0)
		b.genExt = extGen
		b.genV1 = v1
		b.genV2 = v2
		b.genV3 = v3
	} else if b.count.Load() >= b.maxItems {
		if _, exists := b.entries.Load(key); !exists {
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
	stored := entry
	if _, loaded := b.entries.Swap(key, &stored); !loaded {
		b.count.Add(1)
	}
	b.evictMu.Unlock()
}
