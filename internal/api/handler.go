package api

import (
	"crypto/sha256"
	"hash/maphash"
	"io"
	"log/slog"
	"math/bits"
	"net/http"
	"net/netip"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"keben/internal/ai"
	"keben/internal/store"
)

const (
	loginIPAttemptsPerMinute               = 120
	loginAccountAttemptsPerMinute          = 20
	loginAccountGlobalAttemptsPerMinute    = 60
	registerAttemptsPerMinute              = 60
	invalidAuthIPAttemptsPerMinute         = 120
	preferencesUserAttemptsPerMinute       = 30
	passcodeUserAttemptsPerMinute          = 10
	aiTurnUserAttemptsPerMinute            = 18
	aiTurnRedUserAttemptsPerMinute         = 30
	aiTurnUserBurstLimit                   = 4
	aiTurnUserBurstWindow                  = 6 * time.Second
	aiTurnDuplicateWindow                  = 5 * time.Second
	aiTurnIPAttemptsPerMinute              = 240
	caseCreateUserAttemptsPerMinute        = 15
	caseReopenRedUserAttemptsPerMinute     = 20
	caseMessageStudentAttemptsPerMinute    = 20
	caseMessageStudentBurstLimit           = 4
	caseMessageStaffAttemptsPerMinute      = 60
	caseMessageStaffBurstLimit             = 12
	caseMessageCrisisUserAttemptsPerMinute = 40
	caseMessageBurstWindow                 = 6 * time.Second
	caseMessageStudentDuplicateWindow      = 5 * time.Second
	caseMessageStaffDuplicateWindow        = 3 * time.Second
	caseMessageIPAttemptsPerMinute         = 240
	casePatchUserAttemptsPerMinute         = 60
	attachmentUserAttemptsPerMinute        = 10
	checkinUserAttemptsPerMinute           = 20
	who5UserRequestAttemptsPerMinute       = 20
	who5UserCooldownWindow                 = 10 * time.Second
	who5UserAttemptsPerMinute              = 3
	who5UserAttemptsPerHour                = 12
	who5AnalyzeUserCooldownWindow          = 10 * time.Second
	who5AnalyzeUserAttemptsPerMinute       = 3
	who5AnalyzeUserAttemptsPerHour         = 10
	who5AnalyzeIPAttemptsPerMinute         = 120
	adminWriteUserAttemptsPerMinute        = 60
	friendLookupUserAttemptsPerMinute      = 60
	friendActionUserAttemptsPerMinute      = 20
	friendAcceptUserAttemptsPerMinute      = 60
	friendMessageUserAttemptsPerMinute     = 30
	friendMessageUserBurstLimit            = 6
	friendMessageUserBurstWindow           = 6 * time.Second
	friendMessageDuplicateWindow           = 3 * time.Second
	friendReactUserAttemptsPerMinute       = 60
	friendRecallUserAttemptsPerMinute      = 30
	friendTypingUserAttemptsPerMinute      = 60
	sseConnectUserAttemptsPerMinute        = 30
	pushUserAttemptsPerMinute              = 30
	maxRateLimitBuckets                    = 10000
	rateLimiterShardCount                  = 64
	maxRateLimitBucketsPerShard            = maxRateLimitBuckets / rateLimiterShardCount
	typingCoalesceShardCount               = 16
	maxTypingCoalescePerShard              = maxTypingCoalesceEntries / typingCoalesceShardCount
	alertShutdownGraceTimeout              = 3 * time.Second
	alertShutdownHardTimeout               = 2 * time.Second
	duplicateInFlightLeaseWindow           = 30 * time.Second
	maxInFlightChatLeasesPerKey            = 32
	knownValidTokenShardCount              = 32
	knownValidTokenBucketsPerShard         = 64
	maxKnownValidTokensPerShard            = 2048
	knownValidTokenTTL                     = 24 * time.Hour
	meCacheSlotCount                       = 1024
	maxOpportunisticExpiryPops             = 8
	sseHeartbeatWheelBuckets               = 32
)

var healthzOKBody = []byte("{\"status\":\"ok\"}\n")

type rateScope uint8

const (
	rateScopeRaw rateScope = iota
	rateScopeLoginIP
	rateScopeLoginAccountIP
	rateScopeLoginAccountGlobal
	rateScopeRegisterIP
	rateScopeAuthInvalidIP
	rateScopePreferencesUser
	rateScopePasscodeUser
	rateScopePasskeyUser
	rateScopeAITurnIP
	rateScopeAITurnCeilingUser
	rateScopeAITurnUser
	rateScopeAITurnRedUser
	rateScopeAITurnBurstUser
	rateScopeAITurnLatentBurstUser
	rateScopeCaseCreateUser
	rateScopeCasePatchUser
	rateScopeCaseCloseUser
	rateScopeCaseReopenCeilingUser
	rateScopeCaseReopenUser
	rateScopeCaseReopenRedUser
	rateScopeCaseDeleteUser
	rateScopeCaseMessageIP
	rateScopeCaseMessageCeilingUser
	rateScopeCaseMessageUser
	rateScopeCaseMessageCrisisUser
	rateScopeCaseMessageBurstUser
	rateScopeCaseMessageLatentBurstUser
	rateScopeCaseAttachUser
	rateScopeCheckinUser
	rateScopeWHO5RequestUser
	rateScopeWHO5CooldownUser
	rateScopeWHO5User
	rateScopeWHO5HourlyUser
	rateScopeWHO5AnalyzeIP
	rateScopeWHO5AnalyzeCooldownUser
	rateScopeWHO5AnalyzeUser
	rateScopeWHO5AnalyzeHourlyUser
	rateScopeAdminWriteUser
	rateScopeFriendLookupUser
	rateScopeFriendRequestUser
	rateScopeFriendAcceptUser
	rateScopeFriendDeleteUser
	rateScopeFriendMessageUser
	rateScopeFriendMessageBurstUser
	rateScopeFriendReactUser
	rateScopeFriendRecallUser
	rateScopeFriendTypingUser
	rateScopeSSEConnectUser
	rateScopePushUser
	rateScopeAITurnDuplicate
	rateScopeCaseMessageDuplicate
	rateScopeFriendMessageDuplicate
)

type rateKey struct {
	scope  rateScope
	key    string
	subKey string
}

type Config struct {
	RedAlertWebhookURL string
	AIProxy            *ai.Proxy
	TrustedProxies     []string
	TrustedProxiesSet  bool
}

type chatSpamDigest [2]uint64

var (
	chatSpamHashSeed1            = maphash.MakeSeed()
	chatSpamHashSeed2            = maphash.MakeSeed()
	rateLimiterSeed              = maphash.MakeSeed()
	typingCoalesceSeed           = maphash.MakeSeed()
	meCacheSeed                  = maphash.MakeSeed()
	emptyFriendMessagesCacheSeed = maphash.MakeSeed()
)

type inFlightChatLease struct {
	token         uint64
	digest        chatSpamDigest
	sessionID     string
	turnID        string
	expiresAtNano int64
}

type recentChatMessage struct {
	key                    rateKey
	hasCommitted           bool
	digest                 chatSpamDigest
	sessionID              string
	turnID                 string
	committedExpiresAtNano int64
	expiresAtNano          int64
	heapIndex              int
	inFlight               []inFlightChatLease
	inFlightBuf            [4]inFlightChatLease
}

func (m *recentChatMessage) heapBefore(other *recentChatMessage) bool {
	return m.expiresAtNano < other.expiresAtNano
}

func (m *recentChatMessage) setHeapIndex(idx int) {
	m.heapIndex = idx
}

func (m *recentChatMessage) pruneAndRecomputeExpiry(nowNano int64) bool {
	if m.hasCommitted && nowNano >= m.committedExpiresAtNano {
		m.hasCommitted = false
		m.digest = chatSpamDigest{}
		m.sessionID = ""
		m.turnID = ""
		m.committedExpiresAtNano = 0
	}
	if len(m.inFlight) > 0 {
		kept := m.inFlight[:0]
		for i := range m.inFlight {
			if nowNano < m.inFlight[i].expiresAtNano {
				kept = append(kept, m.inFlight[i])
			}
		}
		for i := len(kept); i < len(m.inFlight); i++ {
			m.inFlight[i] = inFlightChatLease{}
		}
		m.inFlight = kept
	}
	var maxExp int64
	if m.hasCommitted {
		maxExp = m.committedExpiresAtNano
	}
	for i := range m.inFlight {
		if m.inFlight[i].expiresAtNano > maxExp {
			maxExp = m.inFlight[i].expiresAtNano
		}
	}
	m.expiresAtNano = maxExp
	return m.hasCommitted || len(m.inFlight) > 0
}

func (m *recentChatMessage) removeInFlightToken(token uint64) {
	if token == 0 || len(m.inFlight) == 0 {
		return
	}
	for i := range m.inFlight {
		if m.inFlight[i].token == token {
			last := len(m.inFlight) - 1
			if i != last {
				m.inFlight[i] = m.inFlight[last]
			}
			m.inFlight[last] = inFlightChatLease{}
			m.inFlight = m.inFlight[:last]
			return
		}
	}
}

func (m *recentChatMessage) addInFlightLease(entry inFlightChatLease) {
	if m.inFlight == nil {
		m.inFlight = m.inFlightBuf[:0]
	}
	if len(m.inFlight) >= maxInFlightChatLeasesPerKey {
		oldestIdx := 0
		for i := 1; i < len(m.inFlight); i++ {
			if m.inFlight[i].expiresAtNano < m.inFlight[oldestIdx].expiresAtNano {
				oldestIdx = i
			}
		}
		m.inFlight[oldestIdx] = entry
		return
	}
	m.inFlight = append(m.inFlight, entry)
}

func (m *recentChatMessage) resetForReuse(scopeKey rateKey) {
	m.key = scopeKey
	m.hasCommitted = false
	m.digest = chatSpamDigest{}
	m.sessionID = ""
	m.turnID = ""
	m.committedExpiresAtNano = 0
	m.expiresAtNano = 0
	clear(m.inFlight)
	clear(m.inFlightBuf[:])
	m.inFlight = m.inFlightBuf[:0]
}

type chatDuplicateLease struct {
	scopeKey      rateKey
	digest        chatSpamDigest
	hasText       bool
	inFlightToken uint64
}

type rateLimiterShard struct {
	mu             sync.Mutex
	attempts       map[rateKey]*rateBucket
	coldHeap       indexedMinHeap[*rateBucket]
	hotHeap        indexedMinHeap[*rateBucket]
	recentMessages map[rateKey]*recentChatMessage
	recentHeap     indexedMinHeap[*recentChatMessage]
	nextLeaseToken uint64
	_              [24]byte
}

type shardedRateLimiter [rateLimiterShardCount]rateLimiterShard

func (l *shardedRateLimiter) init() {}

type typingCoalesceKey struct {
	userID       string
	friendshipID string
}

type typingCoalesceEntry struct {
	key      typingCoalesceKey
	lastSent time.Time
	prev     *typingCoalesceEntry
	next     *typingCoalesceEntry
}

type typingCoalesceShard struct {
	mu       sync.Mutex
	lastSent map[typingCoalesceKey]*typingCoalesceEntry
	head     *typingCoalesceEntry
	tail     *typingCoalesceEntry
	_        [32]byte
}

func (s *typingCoalesceShard) pushTailLocked(entry *typingCoalesceEntry) {
	entry.prev = s.tail
	entry.next = nil
	if s.tail != nil {
		s.tail.next = entry
	} else {
		s.head = entry
	}
	s.tail = entry
}

func (s *typingCoalesceShard) unlinkLocked(entry *typingCoalesceEntry) {
	if entry.prev != nil {
		entry.prev.next = entry.next
	} else if s.head == entry {
		s.head = entry.next
	}
	if entry.next != nil {
		entry.next.prev = entry.prev
	} else if s.tail == entry {
		s.tail = entry.prev
	}
	entry.prev = nil
	entry.next = nil
}

func (s *typingCoalesceShard) moveToTailLocked(entry *typingCoalesceEntry) {
	if s.tail == entry {
		return
	}
	s.unlinkLocked(entry)
	s.pushTailLocked(entry)
}

func typingCoalesceShardIndex(key typingCoalesceKey) uint32 {
	h := maphash.String(typingCoalesceSeed, key.userID) ^ (maphash.String(typingCoalesceSeed, key.friendshipID) * 0x9e3779b97f4a7c15)
	return uint32(h^(h>>32)) & (typingCoalesceShardCount - 1)
}

type recoveryResponseWriter struct {
	w                  http.ResponseWriter
	req                *http.Request
	wroteHeader        bool
	securityHeadersSet bool
	hasAuthedUser      bool
	hasTokenDigest     bool
	tokenDigest        [sha256.Size]byte
	authedUser         store.User
}

var recoveryResponseWriterPool = sync.Pool{
	New: func() any {
		return &recoveryResponseWriter{}
	},
}

func (r *recoveryResponseWriter) Header() http.Header {
	return r.w.Header()
}

func (r *recoveryResponseWriter) WriteHeader(status int) {
	r.wroteHeader = true
	r.w.WriteHeader(status)
}

func (r *recoveryResponseWriter) Write(p []byte) (int, error) {
	r.wroteHeader = true
	return r.w.Write(p)
}

func (r *recoveryResponseWriter) Flush() {
	r.wroteHeader = true
	if flusher, ok := r.w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *recoveryResponseWriter) Unwrap() http.ResponseWriter {
	return r.w
}

type knownValidTokenBucketEntry struct {
	digest        [32]byte
	expiresAtNano int64
}

type knownValidTokenBucket struct {
	entries []knownValidTokenBucketEntry
}

type knownValidTokenNode struct {
	digest        [32]byte
	userID        string
	expiresAtNano int64
	prev          *knownValidTokenNode
	next          *knownValidTokenNode
}

type knownValidTokenShard struct {
	mu      sync.Mutex
	entries map[[32]byte]*knownValidTokenNode
	byUser  map[string][][32]byte
	head    *knownValidTokenNode
	tail    *knownValidTokenNode
	buckets [knownValidTokenBucketsPerShard]atomic.Pointer[knownValidTokenBucket]
	_       [24]byte
}

type knownValidTokenStore struct {
	shards [knownValidTokenShardCount]knownValidTokenShard
}

type cachedMeEntry struct {
	user            store.User
	rawJSON         []byte
	rawLenHeader    []string
	etag            string
	etagHeader      []string
	gzipMu          sync.Mutex
	gzipped         atomic.Pointer[cachedGzipPayload]
	gzipUncacheable atomic.Bool
}

type sseHeartbeatTick struct {
	ch chan struct{}
}

type sseHeartbeatWheel struct {
	interval     time.Duration
	cursor       atomic.Uint32
	nextSlot     atomic.Uint32
	closedAtomic atomic.Bool
	mu           sync.Mutex
	started      bool
	closed       bool
	stopCh       chan struct{}
	doneCh       chan struct{}
	buckets      [sseHeartbeatWheelBuckets]atomic.Pointer[sseHeartbeatTick]
}

func newSSEHeartbeatWheel(interval time.Duration) *sseHeartbeatWheel {
	if interval <= 0 {
		interval = defaultSSEKeepaliveInterval
	}
	return &sseHeartbeatWheel{
		interval: interval,
	}
}

func (w *sseHeartbeatWheel) ensureStarted() bool {
	if w == nil || w.closedAtomic.Load() {
		return false
	}
	if w.buckets[0].Load() != nil {
		return !w.closedAtomic.Load()
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return false
	}
	if w.started {
		w.mu.Unlock()
		return true
	}
	for i := range w.buckets {
		w.buckets[i].Store(&sseHeartbeatTick{ch: make(chan struct{})})
	}
	w.stopCh = make(chan struct{})
	w.doneCh = make(chan struct{})
	w.started = true
	stopCh := w.stopCh
	doneCh := w.doneCh
	step := w.interval / sseHeartbeatWheelBuckets
	if step <= 0 {
		step = time.Millisecond
	}
	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(step)
		defer ticker.Stop()
		var idx uint32
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				idx = (idx + 1) & (sseHeartbeatWheelBuckets - 1)
				w.cursor.Store(idx)
				next := &sseHeartbeatTick{ch: make(chan struct{})}
				prev := w.buckets[idx].Swap(next)
				if prev != nil {
					close(prev.ch)
				}
			}
		}
	}()
	w.mu.Unlock()
	return true
}

func (w *sseHeartbeatWheel) assignBucket() (uint32, bool) {
	if !w.ensureStarted() {
		return 0, false
	}
	cur := w.cursor.Load()
	jitter := w.nextSlot.Add(1) & 7
	return (cur + 25 + jitter) & (sseHeartbeatWheelBuckets - 1), true
}

func (w *sseHeartbeatWheel) bucketChan(slot uint32) <-chan struct{} {
	tick := w.buckets[slot&(sseHeartbeatWheelBuckets-1)].Load()
	if tick == nil {
		return nil
	}
	return tick.ch
}

func (w *sseHeartbeatWheel) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.closedAtomic.Store(true)
	started := w.started
	stopCh := w.stopCh
	doneCh := w.doneCh
	w.mu.Unlock()
	if started {
		close(stopCh)
		<-doneCh
	}
}

type meResponseCache struct {
	slots [meCacheSlotCount]atomic.Pointer[cachedMeEntry]
}

type cachedEmptyFriendMessagesEntry struct {
	friendship   store.FriendEntry
	hasMore      bool
	messagesNil  bool
	rawJSON      []byte
	rawLenHeader []string
	etag         string
	etagHeader   []string
}

type emptyFriendMessagesCache struct {
	slots [meCacheSlotCount]atomic.Pointer[cachedEmptyFriendMessagesEntry]
}

func knownValidTokenShardIndex(digest [32]byte) uint32 {
	return uint32(digest[0]) & (knownValidTokenShardCount - 1)
}

func knownValidTokenBucketIndex(digest [32]byte) uint {
	return uint(digest[1]) & (knownValidTokenBucketsPerShard - 1)
}

func (s *knownValidTokenShard) pushTailLocked(node *knownValidTokenNode) {
	node.prev = s.tail
	node.next = nil
	if s.tail != nil {
		s.tail.next = node
	} else {
		s.head = node
	}
	s.tail = node
}

func (s *knownValidTokenShard) unlinkLocked(node *knownValidTokenNode) {
	if node.prev != nil {
		node.prev.next = node.next
	} else if s.head == node {
		s.head = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else if s.tail == node {
		s.tail = node.prev
	}
	node.prev = nil
	node.next = nil
}

func (s *knownValidTokenShard) moveToTailLocked(node *knownValidTokenNode) {
	if s.tail == node {
		return
	}
	s.unlinkLocked(node)
	s.pushTailLocked(node)
}

func (s *knownValidTokenShard) removeFromUserIndexLocked(userID string, digest [32]byte) {
	if userID == "" || s.byUser == nil {
		return
	}
	digests := s.byUser[userID]
	for i := range digests {
		if digests[i] == digest {
			last := len(digests) - 1
			if i != last {
				digests[i] = digests[last]
			}
			digests[last] = [32]byte{}
			digests = digests[:last]
			if len(digests) == 0 {
				delete(s.byUser, userID)
			} else {
				s.byUser[userID] = digests
			}
			return
		}
	}
}

func (s *knownValidTokenShard) addToUserIndexLocked(userID string, digest [32]byte) {
	if userID == "" {
		return
	}
	if s.byUser == nil {
		s.byUser = make(map[string][][32]byte, 8)
	}
	digests := s.byUser[userID]
	for i := range digests {
		if digests[i] == digest {
			return
		}
	}
	s.byUser[userID] = append(digests, digest)
}

func (s *knownValidTokenShard) sweepExpiredLocked(nowNano int64) (uint64, *knownValidTokenNode) {
	var dirtyMask uint64
	var recycled *knownValidTokenNode
	for s.head != nil && nowNano >= s.head.expiresAtNano {
		expired := s.head
		s.unlinkLocked(expired)
		delete(s.entries, expired.digest)
		if expired.userID != "" {
			s.removeFromUserIndexLocked(expired.userID, expired.digest)
		}
		dirtyMask |= uint64(1) << knownValidTokenBucketIndex(expired.digest)
		recycled = expired
	}
	return dirtyMask, recycled
}

func (s *knownValidTokenShard) upsertBucketLocked(bucketIdx uint, digest [32]byte, expiresAtNano int64) {
	old := s.buckets[bucketIdx].Load()
	if old == nil {
		s.buckets[bucketIdx].Store(&knownValidTokenBucket{
			entries: []knownValidTokenBucketEntry{{digest: digest, expiresAtNano: expiresAtNano}},
		})
		return
	}
	for index := range old.entries {
		if old.entries[index].digest == digest {
			if old.entries[index].expiresAtNano == expiresAtNano {
				return
			}
			next := make([]knownValidTokenBucketEntry, len(old.entries))
			copy(next, old.entries)
			next[index].expiresAtNano = expiresAtNano
			s.buckets[bucketIdx].Store(&knownValidTokenBucket{entries: next})
			return
		}
	}
	next := make([]knownValidTokenBucketEntry, len(old.entries)+1)
	copy(next, old.entries)
	next[len(old.entries)] = knownValidTokenBucketEntry{digest: digest, expiresAtNano: expiresAtNano}
	s.buckets[bucketIdx].Store(&knownValidTokenBucket{entries: next})
}

func (s *knownValidTokenShard) rebuildBucketLocked(bucketIdx uint) {
	old := s.buckets[bucketIdx].Load()
	if old == nil {
		return
	}
	var kept []knownValidTokenBucketEntry
	for index := range old.entries {
		digest := old.entries[index].digest
		if node, alive := s.entries[digest]; alive {
			kept = append(kept, knownValidTokenBucketEntry{
				digest:        digest,
				expiresAtNano: node.expiresAtNano,
			})
		}
	}
	if len(kept) == 0 {
		s.buckets[bucketIdx].Store(nil)
		return
	}
	s.buckets[bucketIdx].Store(&knownValidTokenBucket{entries: kept})
}

func (s *knownValidTokenShard) rebuildDirtyBucketsLocked(dirtyMask uint64) {
	for dirtyMask != 0 {
		bucketIdx := uint(bits.TrailingZeros64(dirtyMask))
		dirtyMask &= dirtyMask - 1
		s.rebuildBucketLocked(bucketIdx)
	}
}

type Handler struct {
	store                   *store.Store
	log                     *slog.Logger
	cases                   *CaseHandler
	wellness                *WellnessHandler
	passkeys                *passkeyService
	friendsHub              *FriendHub
	webPush                 *WebPushDispatcher
	responseCache           *httpResponseCache
	sseHeartbeat            *sseHeartbeatWheel
	friendKeepaliveInterval time.Duration
	typingShards            *[typingCoalesceShardCount]typingCoalesceShard
	trustedProxies          []netip.Prefix
	rateShards              *shardedRateLimiter
	socialRateShards        *shardedRateLimiter
	publicRateShards        *shardedRateLimiter
	accountLoginRateShards  *shardedRateLimiter
	knownValidTokens        atomic.Pointer[knownValidTokenStore]
	meCache                 atomic.Pointer[meResponseCache]
	emptyFriendMsgCache     atomic.Pointer[emptyFriendMessagesCache]
	loginIPLimit            int
	registerIPLimit         int
	aiTurnIPLimit           int
	caseMessageIPLimit      int
	invalidAuthIPLimit      int
	invalidAuthActiveUntil  atomic.Int64
	now                     func() time.Time
}

type rateBucket struct {
	key             rateKey
	prevCount       int
	currCount       int
	windowStartNano int64
	window          time.Duration
	expiresNano     int64
	heapIndex       int
	hotThreshold    uint16
	inHotHeap       bool
}

func (b *rateBucket) heapBefore(other *rateBucket) bool {
	return b.expiresNano < other.expiresNano
}

func (b *rateBucket) setHeapIndex(idx int) {
	b.heapIndex = idx
}

func hotPromotionThreshold(limit int) uint16 {
	if limit <= 2 {
		return 2
	}
	threshold := (limit*3 + 3) / 4
	if threshold < 2 {
		threshold = 2
	}
	if threshold > limit {
		threshold = limit
	}
	if threshold > 65535 {
		threshold = 65535
	}
	return uint16(threshold)
}

func (s *rateLimiterShard) syncBucketHeap(entry *rateBucket) {
	hotThreshold := int(entry.hotThreshold)
	if hotThreshold < 2 {
		hotThreshold = 2
	}
	wantHot := entry.prevCount+entry.currCount >= hotThreshold
	if wantHot == entry.inHotHeap {
		if entry.inHotHeap {
			s.hotHeap.fix(entry.heapIndex)
		} else {
			s.coldHeap.fix(entry.heapIndex)
		}
		return
	}
	if entry.inHotHeap {
		s.hotHeap.removeAt(entry.heapIndex)
		entry.inHotHeap = false
		s.coldHeap.push(entry)
	} else {
		s.coldHeap.removeAt(entry.heapIndex)
		entry.inHotHeap = true
		s.hotHeap.push(entry)
	}
}

func (s *rateLimiterShard) promoteRejectedBucket(entry *rateBucket, slidWindow bool) {
	if !entry.inHotHeap {
		s.coldHeap.removeAt(entry.heapIndex)
		entry.inHotHeap = true
		s.hotHeap.push(entry)
		return
	}
	if slidWindow {
		s.hotHeap.fix(entry.heapIndex)
	}
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authResponse struct {
	User  store.User `json:"user"`
	Token string     `json:"token"`
}

func New(st *store.Store, log *slog.Logger) *Handler {
	return NewWithConfig(st, log, Config{
		RedAlertWebhookURL: strings.TrimSpace(os.Getenv("RED_ALERT_WEBHOOK_URL")),
	})
}

func NewWithConfig(st *store.Store, log *slog.Logger, cfg Config) *Handler {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	var trusted []netip.Prefix
	var parseErr error
	if cfg.TrustedProxiesSet || len(cfg.TrustedProxies) > 0 {
		trusted, parseErr = parseTrustedProxies(cfg.TrustedProxies)
	} else {
		trusted, parseErr = parseTrustedProxiesFromEnv()
	}
	if parseErr != nil {
		log.Warn("invalid trusted proxies configuration, ignoring forwarded headers", "err", parseErr)
		trusted = nil
	}
	h := &Handler{
		store:                   st,
		log:                     log,
		cases:                   newCaseHandler(st, log, strings.TrimSpace(cfg.RedAlertWebhookURL)),
		wellness:                newWellnessHandler(st, log, cfg.AIProxy),
		passkeys:                newPasskeyService(log, os.Getenv("KEBEN_WEB_HOST"), os.Getenv("PASSKEY_ORIGINS")),
		friendsHub:              NewFriendHub(),
		webPush:                 newWebPushDispatcher(st, log),
		responseCache:           newHTTPResponseCache(),
		sseHeartbeat:            newSSEHeartbeatWheel(defaultSSEKeepaliveInterval),
		friendKeepaliveInterval: defaultSSEKeepaliveInterval,
		typingShards:            new([typingCoalesceShardCount]typingCoalesceShard),
		trustedProxies:          trusted,
		rateShards:              new(shardedRateLimiter),
		socialRateShards:        new(shardedRateLimiter),
		publicRateShards:        new(shardedRateLimiter),
		accountLoginRateShards:  new(shardedRateLimiter),
		loginIPLimit:            parsePositiveIntEnv("LOGIN_IP_RATE_LIMIT", loginIPAttemptsPerMinute, 1, 100000),
		registerIPLimit:         parsePositiveIntEnv("REGISTER_IP_RATE_LIMIT", registerAttemptsPerMinute, 1, 100000),
		aiTurnIPLimit:           parsePositiveIntEnv("AI_TURN_IP_RATE_LIMIT", aiTurnIPAttemptsPerMinute, 1, 100000),
		caseMessageIPLimit:      parsePositiveIntEnv("CASE_MSG_IP_RATE_LIMIT", caseMessageIPAttemptsPerMinute, 1, 100000),
		invalidAuthIPLimit:      parsePositiveIntEnv("AUTH_INVALID_IP_RATE_LIMIT", invalidAuthIPAttemptsPerMinute, 1, 100000),
	}
	h.responseCache.now = h.currentTime
	return h
}

func (h *Handler) TrustedProxyCount() int {
	if h == nil {
		return 0
	}
	return len(h.trustedProxies)
}

func (h *Handler) Shutdown() {
	if h == nil {
		return
	}
	if h.cases != nil {
		if h.cases.hub != nil {
			h.cases.hub.Close()
		}
		if h.cases.schoolHub != nil {
			h.cases.schoolHub.Close()
		}
		if h.cases.studentHub != nil {
			h.cases.studentHub.Close()
		}
	}
	if h.friendsHub != nil {
		h.friendsHub.Close()
	}
	if h.sseHeartbeat != nil {
		h.sseHeartbeat.Close()
	}
}

func (h *Handler) Close() {
	if h == nil {
		return
	}
	h.Shutdown()
	if h.webPush != nil {
		h.webPush.Close()
	}
	if h.cases != nil {
		h.cases.closeAlerts()
		if h.cases.redAlert != nil {
			h.cases.redAlert.CloseIdleConnections()
		}
	}
	if h.wellness != nil && h.wellness.proxy != nil {
		h.wellness.proxy.CloseIdleConnections()
	}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONBytes(w, http.StatusOK, healthzOKBody)
	})
	mux.HandleFunc("POST /api/auth/login", h.login)
	mux.HandleFunc("GET /api/me", h.requireAuth()(h.me))
	h.registerAuthRoutes(mux)
	h.registerPushRoutes(mux)
	h.registerAdminRoutes(mux)
	h.registerFriendRoutes(mux)
	if h.cases != nil {
		h.cases.registerRoutes(mux, h)
	}
	if h.wellness != nil {
		h.wellness.registerRoutes(mux, h)
	}
	return h.serveWithMiddleware(mux)
}

func (h *Handler) applySecurityHeaders(w http.ResponseWriter, req *http.Request) {
	headers := w.Header()
	headers["X-Content-Type-Options"] = headerNoSniff
	headers["X-Frame-Options"] = headerFrameDeny
	headers["Referrer-Policy"] = headerReferrerNoReferrer
	headers["Content-Security-Policy"] = headerCSPDefaultNone
	headers["Permissions-Policy"] = headerPermissionsRestricted
	headers["Cross-Origin-Opener-Policy"] = headerCOOPSameOrigin
	headers["Cross-Origin-Resource-Policy"] = headerCORPSameOrigin
	if isHTTPSRequest(req, h.trustedProxies) {
		headers["Strict-Transport-Security"] = headerHSTS
	}
}

func (h *Handler) serveWithMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h.applySecurityHeaders(w, req)
		rw := recoveryResponseWriterPool.Get().(*recoveryResponseWriter)
		rw.w = w
		rw.req = req
		rw.wroteHeader = false
		rw.securityHeadersSet = true
		rw.hasAuthedUser = false
		rw.hasTokenDigest = false
		defer func() {
			rec := recover()
			wrote := rw.wroteHeader
			rw.w = nil
			rw.req = nil
			rw.wroteHeader = false
			rw.securityHeadersSet = false
			rw.hasAuthedUser = false
			rw.hasTokenDigest = false
			rw.tokenDigest = [sha256.Size]byte{}
			rw.authedUser = store.User{}
			recoveryResponseWriterPool.Put(rw)
			if rec == nil {
				return
			}
			if err, ok := rec.(error); ok && err == http.ErrAbortHandler {
				panic(http.ErrAbortHandler)
			}
			if h.log != nil {
				h.log.Error(
					"http handler panic recovered",
					"method", req.Method,
					"path", req.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
			}
			if !wrote {
				headers := w.Header()
				delete(headers, "Content-Encoding")
				delete(headers, "Content-Length")
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()

		next.ServeHTTP(rw, req)
	})
}

func (h *Handler) withPanicRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rw := recoveryResponseWriterPool.Get().(*recoveryResponseWriter)
		rw.w = w
		rw.req = req
		rw.wroteHeader = false
		rw.securityHeadersSet = false
		rw.hasAuthedUser = false
		rw.hasTokenDigest = false
		defer func() {
			rec := recover()
			wrote := rw.wroteHeader
			rw.w = nil
			rw.req = nil
			rw.wroteHeader = false
			rw.securityHeadersSet = false
			rw.hasAuthedUser = false
			rw.hasTokenDigest = false
			rw.tokenDigest = [sha256.Size]byte{}
			rw.authedUser = store.User{}
			recoveryResponseWriterPool.Put(rw)
			if rec == nil {
				return
			}
			if err, ok := rec.(error); ok && err == http.ErrAbortHandler {
				panic(http.ErrAbortHandler)
			}
			if h.log != nil {
				h.log.Error(
					"http handler panic recovered",
					"method", req.Method,
					"path", req.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
			}
			if !wrote {
				headers := w.Header()
				delete(headers, "Content-Encoding")
				delete(headers, "Content-Length")
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(rw, req)
	})
}

func (h *Handler) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h.applySecurityHeaders(w, req)
		next.ServeHTTP(w, req)
	})
}

func (h *Handler) revokeUserActiveSessions(userID string) {
	h.forgetValidTokensForUser(userID)
	if h.cases != nil {
		if h.cases.hub != nil {
			h.cases.hub.DisconnectUser(userID)
		}
		if h.cases.schoolHub != nil {
			h.cases.schoolHub.DisconnectUser(userID)
		}
		if h.cases.studentHub != nil {
			h.cases.studentHub.DisconnectUser(userID)
		}
	}
	if h.friendsHub != nil {
		h.friendsHub.DisconnectUser(userID)
	}
	if h.wellness != nil && h.wellness.proxy != nil {
		h.wellness.proxy.ClearUserSessions(userID)
	}
	if h.passkeys != nil {
		h.passkeys.clearUser(userID)
	}
}

func (h *Handler) shouldPublishTyping(userID, friendshipID string, isTyping bool) (bool, time.Time) {
	now := h.currentTime()
	if h == nil || h.typingShards == nil {
		return true, now
	}
	key := typingCoalesceKey{userID: userID, friendshipID: friendshipID}
	shard := &h.typingShards[typingCoalesceShardIndex(key)]
	shard.mu.Lock()
	defer shard.mu.Unlock()
	if shard.lastSent == nil {
		shard.lastSent = make(map[typingCoalesceKey]*typingCoalesceEntry, 8)
	}
	if !isTyping {
		if entry, exists := shard.lastSent[key]; exists {
			shard.unlinkLocked(entry)
			delete(shard.lastSent, key)
		}
		return true, now
	}
	if entry, exists := shard.lastSent[key]; exists {
		if now.Sub(entry.lastSent) < friendTypingCoalesceWindow {
			return false, now
		}
		entry.lastSent = now
		shard.moveToTailLocked(entry)
		return true, now
	}
	var recycled *typingCoalesceEntry
	cutoff := now.Add(-friendTypingCoalesceWindow)
	for shard.head != nil && !shard.head.lastSent.After(cutoff) {
		expired := shard.head
		shard.unlinkLocked(expired)
		delete(shard.lastSent, expired.key)
		recycled = expired
	}
	if len(shard.lastSent) >= maxTypingCoalescePerShard && shard.head != nil {
		victim := shard.head
		shard.unlinkLocked(victim)
		delete(shard.lastSent, victim.key)
		recycled = victim
	}
	entry := recycled
	if entry == nil {
		entry = &typingCoalesceEntry{}
	}
	entry.key = key
	entry.lastSent = now
	shard.lastSent[key] = entry
	shard.pushTailLocked(entry)
	return true, now
}

func (h *Handler) clearTypingCoalesce(userID, friendshipID string) {
	if h == nil || h.typingShards == nil {
		return
	}
	key := typingCoalesceKey{userID: userID, friendshipID: friendshipID}
	shard := &h.typingShards[typingCoalesceShardIndex(key)]
	shard.mu.Lock()
	if entry, exists := shard.lastSent[key]; exists {
		shard.unlinkLocked(entry)
		delete(shard.lastSent, key)
	}
	shard.mu.Unlock()
}

func (h *Handler) effectiveLoginIPLimit() int {
	if h != nil && h.loginIPLimit > 0 {
		return h.loginIPLimit
	}
	return loginIPAttemptsPerMinute
}

func (h *Handler) effectiveRegisterIPLimit() int {
	if h != nil && h.registerIPLimit > 0 {
		return h.registerIPLimit
	}
	return registerAttemptsPerMinute
}

func (h *Handler) effectiveAITurnIPLimit() int {
	if h != nil && h.aiTurnIPLimit > 0 {
		return h.aiTurnIPLimit
	}
	return aiTurnIPAttemptsPerMinute
}

func (h *Handler) effectiveCaseMessageIPLimit() int {
	if h != nil && h.caseMessageIPLimit > 0 {
		return h.caseMessageIPLimit
	}
	return caseMessageIPAttemptsPerMinute
}

func (h *Handler) effectiveInvalidAuthIPLimit() int {
	if h != nil && h.invalidAuthIPLimit > 0 {
		return h.invalidAuthIPLimit
	}
	return invalidAuthIPAttemptsPerMinute
}

func (h *Handler) checkInvalidAuthRateLimit(req *http.Request) (bool, int) {
	limited, retryAfter, _ := h.checkInvalidAuthRateLimitAt(req)
	return limited, retryAfter
}

func (h *Handler) checkInvalidAuthRateLimitAt(req *http.Request) (bool, int, int64) {
	activeUntil := h.invalidAuthActiveUntil.Load()
	if activeUntil == 0 {
		return false, 0, 0
	}
	now := h.currentTime()
	nowNano := now.UnixNano()
	if nowNano > activeUntil {
		return false, 0, nowNano
	}
	limited, retryAfter := h.publicRateShards.peekWindowAt(
		now,
		rateKey{scope: rateScopeAuthInvalidIP, key: h.rateLimitClientIP(req)},
		h.effectiveInvalidAuthIPLimit(),
		time.Minute,
	)
	return limited, retryAfter, nowNano
}

func (h *Handler) recordInvalidAuthAttempt(req *http.Request) (bool, int) {
	now := h.currentTime()
	until := now.Add(2 * time.Minute).UnixNano()
	for {
		cur := h.invalidAuthActiveUntil.Load()
		if cur >= until || h.invalidAuthActiveUntil.CompareAndSwap(cur, until) {
			break
		}
	}
	return h.publicRateShards.allowWindowWithRetryAt(
		now,
		rateKey{scope: rateScopeAuthInvalidIP, key: h.rateLimitClientIP(req)},
		h.effectiveInvalidAuthIPLimit(),
		time.Minute,
	)
}

func (h *Handler) getOrInitKnownValidTokens() *knownValidTokenStore {
	if ks := h.knownValidTokens.Load(); ks != nil {
		return ks
	}
	created := new(knownValidTokenStore)
	if h.knownValidTokens.CompareAndSwap(nil, created) {
		return created
	}
	return h.knownValidTokens.Load()
}

func (h *Handler) getOrInitMeCache() *meResponseCache {
	if mc := h.meCache.Load(); mc != nil {
		return mc
	}
	created := new(meResponseCache)
	if h.meCache.CompareAndSwap(nil, created) {
		return created
	}
	return h.meCache.Load()
}

func (h *Handler) getOrInitEmptyFriendMsgCache() *emptyFriendMessagesCache {
	if existing := h.emptyFriendMsgCache.Load(); existing != nil {
		return existing
	}
	created := new(emptyFriendMessagesCache)
	if h.emptyFriendMsgCache.CompareAndSwap(nil, created) {
		return created
	}
	return h.emptyFriendMsgCache.Load()
}

func (h *Handler) rememberValidToken(rawToken string) {
	h.rememberValidTokenForUser(rawToken, "")
}

func (h *Handler) rememberValidTokenForUser(rawToken, userID string) {
	if h == nil {
		return
	}
	digest, _, ok := digestAndHashBearerToken(rawToken)
	if !ok {
		return
	}
	h.rememberValidTokenDigestInternal(digest, strings.TrimSpace(userID), false, 0, 0)
}

func (h *Handler) rememberValidTokenIfFreshRaw(rawToken, userID string, preExt, preAuthSeq uint64) {
	if h == nil {
		return
	}
	digest, _, ok := digestAndHashBearerToken(rawToken)
	if !ok {
		return
	}
	h.rememberValidTokenIfFresh(digest, userID, preExt, preAuthSeq)
}

func (h *Handler) rememberValidTokenIfFresh(digest [32]byte, userID string, preExt, preAuthSeq uint64) {
	if h == nil {
		return
	}
	h.rememberValidTokenDigestInternal(digest, strings.TrimSpace(userID), true, preExt, preAuthSeq)
}

func (h *Handler) rememberValidTokenDigest(digest [32]byte) {
	if h == nil {
		return
	}
	h.rememberValidTokenDigestInternal(digest, "", false, 0, 0)
}

func (h *Handler) rememberValidTokenDigestInternal(digest [32]byte, userID string, checkFresh bool, preExt, preAuthSeq uint64) {
	if h == nil {
		return
	}
	ks := h.getOrInitKnownValidTokens()
	shard := &ks.shards[knownValidTokenShardIndex(digest)]
	nowNano := h.currentTime().UnixNano()
	expiresAtNano := nowNano + int64(knownValidTokenTTL)

	shard.mu.Lock()
	if checkFresh && h.store != nil && !h.store.AuthTokensFresh(preExt, preAuthSeq) {
		shard.mu.Unlock()
		return
	}
	if shard.entries == nil {
		shard.entries = make(map[[32]byte]*knownValidTokenNode, 16)
	}
	if existing, exists := shard.entries[digest]; exists {
		if existing.userID == "" && userID != "" {
			existing.userID = userID
			shard.addToUserIndexLocked(userID, digest)
		}
		existing.expiresAtNano = expiresAtNano
		shard.moveToTailLocked(existing)
		dirtyMask, _ := shard.sweepExpiredLocked(nowNano)
		bucketIdx := knownValidTokenBucketIndex(digest)
		if dirtyMask&(uint64(1)<<bucketIdx) != 0 {
			shard.rebuildDirtyBucketsLocked(dirtyMask)
		} else {
			if dirtyMask != 0 {
				shard.rebuildDirtyBucketsLocked(dirtyMask)
			}
			shard.upsertBucketLocked(bucketIdx, digest, expiresAtNano)
		}
		shard.mu.Unlock()
		return
	}

	dirtyMask, recycled := shard.sweepExpiredLocked(nowNano)
	if len(shard.entries) >= maxKnownValidTokensPerShard && shard.head != nil {
		victim := shard.head
		shard.unlinkLocked(victim)
		delete(shard.entries, victim.digest)
		if victim.userID != "" {
			shard.removeFromUserIndexLocked(victim.userID, victim.digest)
		}
		dirtyMask |= uint64(1) << knownValidTokenBucketIndex(victim.digest)
		recycled = victim
	}

	node := recycled
	if node == nil {
		node = &knownValidTokenNode{}
	}
	node.digest = digest
	node.userID = userID
	node.expiresAtNano = expiresAtNano
	shard.entries[digest] = node
	if userID != "" {
		shard.addToUserIndexLocked(userID, digest)
	}
	shard.pushTailLocked(node)
	if dirtyMask != 0 {
		shard.rebuildDirtyBucketsLocked(dirtyMask)
	}
	shard.upsertBucketLocked(knownValidTokenBucketIndex(digest), digest, expiresAtNano)
	shard.mu.Unlock()
}

func (h *Handler) forgetValidToken(rawToken string) {
	if h == nil {
		return
	}
	digest, _, ok := digestAndHashBearerToken(rawToken)
	if !ok {
		return
	}
	h.forgetValidTokenDigest(digest)
}

func (h *Handler) forgetValidTokenDigest(digest [32]byte) {
	if h == nil {
		return
	}
	ks := h.knownValidTokens.Load()
	if ks == nil {
		return
	}
	shard := &ks.shards[knownValidTokenShardIndex(digest)]
	shard.mu.Lock()
	if node, exists := shard.entries[digest]; exists {
		shard.unlinkLocked(node)
		delete(shard.entries, digest)
		if node.userID != "" {
			shard.removeFromUserIndexLocked(node.userID, digest)
		}
		shard.rebuildBucketLocked(knownValidTokenBucketIndex(digest))
	}
	shard.mu.Unlock()
}

func (h *Handler) forgetValidTokensForUser(userID string) {
	cleanUserID := strings.TrimSpace(userID)
	if h == nil || cleanUserID == "" {
		return
	}
	ks := h.knownValidTokens.Load()
	if ks == nil {
		return
	}
	for i := range ks.shards {
		shard := &ks.shards[i]
		shard.mu.Lock()
		if digests := shard.byUser[cleanUserID]; len(digests) > 0 {
			delete(shard.byUser, cleanUserID)
			var dirtyMask uint64
			for _, d := range digests {
				if node, exists := shard.entries[d]; exists {
					shard.unlinkLocked(node)
					delete(shard.entries, d)
					dirtyMask |= uint64(1) << knownValidTokenBucketIndex(d)
				}
			}
			if dirtyMask != 0 {
				shard.rebuildDirtyBucketsLocked(dirtyMask)
			}
		}
		shard.mu.Unlock()
	}
}

func (h *Handler) isKnownValidTokenDigest(digest [32]byte) bool {
	return h.isKnownValidTokenDigestAt(digest, 0)
}

func (h *Handler) isKnownValidTokenDigestAt(digest [32]byte, nowNano int64) bool {
	if h == nil {
		return false
	}
	ks := h.knownValidTokens.Load()
	if ks == nil {
		return false
	}
	shard := &ks.shards[knownValidTokenShardIndex(digest)]
	bucket := shard.buckets[knownValidTokenBucketIndex(digest)].Load()
	if bucket == nil {
		return false
	}
	for index := range bucket.entries {
		if bucket.entries[index].digest == digest {
			if nowNano == 0 {
				nowNano = h.currentTime().UnixNano()
			}
			return nowNano < bucket.entries[index].expiresAtNano
		}
	}
	return false
}

func (h *Handler) isKnownValidToken(rawToken string) bool {
	if h == nil {
		return false
	}
	digest, _, ok := digestAndHashBearerToken(rawToken)
	if !ok {
		return false
	}
	return h.isKnownValidTokenDigest(digest)
}

func (h *Handler) login(w http.ResponseWriter, req *http.Request) {
	ip := h.rateLimitClientIP(req)
	now := h.currentTime()
	if allowed, retryAfter := h.publicRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginIP, key: ip}, h.effectiveLoginIPLimit(), time.Minute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in credentials
	if !decodeJSON(w, req, &in, 4096) {
		return
	}

	normalizedUsername := store.NormalizeUsername(in.Username)
	if !isValidLoginUsernameFormat(normalizedUsername) {
		writeError(w, http.StatusUnauthorized, store.ErrInvalidCredentials.Error())
		return
	}
	if allowed, retryAfter := h.publicRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginAccountIP, key: ip, subKey: normalizedUsername}, loginAccountAttemptsPerMinute, time.Minute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}
	if allowed, retryAfter := h.accountLoginRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginAccountGlobal, key: normalizedUsername}, loginAccountGlobalAttemptsPerMinute, time.Minute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	preExt, preAuthSeq := h.store.AuthCacheGen()
	user, token, err := h.store.Login(req.Context(), in.Username, in.Password)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if user.Status == store.UserStatusActive {
		h.rememberValidTokenIfFreshRaw(token, user.ID, preExt, preAuthSeq)
	}
	resp := authResponse{User: user, Token: token}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = append(appendAuthResponseJSON(*bufPtr, &resp), '\n')
	writeJSONBytes(w, http.StatusOK, *bufPtr)
	releaseJSONByteSlice(bufPtr)
}

func isValidLoginUsernameFormat(normalizedUsername string) bool {
	if len(normalizedUsername) < 3 || len(normalizedUsername) > 32 {
		return false
	}
	for i := 0; i < len(normalizedUsername); i++ {
		ch := normalizedUsername[i]
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		isAllowedPunct := ch == '_' || ch == '.' || ch == '-'
		if !isLower && !isDigit && !isAllowedPunct {
			return false
		}
	}
	return true
}

func (h *Handler) me(w http.ResponseWriter, req *http.Request) {
	rw := recoveryWriterFromResponse(w)
	var user *store.User
	var ok bool
	if rw != nil && rw.hasAuthedUser {
		user = &rw.authedUser
		ok = true
	} else {
		user, ok = userRefFromContext(req.Context())
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var entry *cachedMeEntry
	var slot uint
	var mc *meResponseCache
	if h != nil {
		mc = h.getOrInitMeCache()
		slot = uint(maphash.String(meCacheSeed, user.ID)) & (meCacheSlotCount - 1)
		if cached := mc.slots[slot].Load(); cached != nil && cached.user == *user {
			entry = cached
		}
	}
	if entry == nil {
		var stackBuf [512]byte
		encoded := appendUserJSONLine(stackBuf[:0], user)
		rawCopy := make([]byte, len(encoded))
		copy(rawCopy, encoded)
		etag := computeWeakETag(rawCopy)
		entry = &cachedMeEntry{
			user:         *user,
			rawJSON:      rawCopy,
			rawLenHeader: contentLengthHeader(len(rawCopy)),
			etag:         etag,
			etagHeader:   []string{etag}[:1:1],
		}
		if mc != nil {
			mc.slots[slot].Store(entry)
		}
	}

	headers := w.Header()
	headers["Etag"] = entry.etagHeader
	headers["Cache-Control"] = headerCacheControlNoStore
	if rw == nil || !rw.securityHeadersSet {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	compressible := len(entry.rawJSON) >= gzipMinBytes
	if req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag) {
		if compressible {
			addVaryAcceptEncoding(headers)
		}
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers["Content-Type"] = headerContentTypeJSON
	if compressible {
		if shouldServeGzipped(w, req) {
			if gz := entry.gzipped.Load(); gz != nil {
				addVaryAcceptEncoding(headers)
				headers["Content-Encoding"] = headerContentEncodingGzip
				headers["Content-Length"] = gz.lenHeader
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(gz.data)
				return
			}
			if !entry.gzipUncacheable.Load() {
				entry.gzipMu.Lock()
				gz := entry.gzipped.Load()
				if gz == nil && !entry.gzipUncacheable.Load() {
					if comp, ok := compressGzipOnce(entry.rawJSON); ok {
						gz = &cachedGzipPayload{
							data:      comp,
							lenHeader: contentLengthHeader(len(comp)),
						}
						entry.gzipped.Store(gz)
					} else {
						entry.gzipUncacheable.Store(true)
					}
				}
				entry.gzipMu.Unlock()
				if gz != nil {
					addVaryAcceptEncoding(headers)
					headers["Content-Encoding"] = headerContentEncodingGzip
					headers["Content-Length"] = gz.lenHeader
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(gz.data)
					return
				}
			}
		}
		addVaryAcceptEncoding(headers)
	}
	headers["Content-Length"] = entry.rawLenHeader
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.rawJSON)
}

func (h *Handler) clientIP(req *http.Request) string {
	return clientIPWithTrusted(req, h.trustedProxies)
}

func (h *Handler) rateLimitClientIP(req *http.Request) string {
	return normalizeRateLimitIP(h.clientIP(req))
}

func (h *Handler) currentTime() time.Time {
	if h != nil && h.now != nil {
		return h.now()
	}
	return time.Now()
}

func isNonCrisisRateScope(scope rateScope) bool {
	switch scope {
	case rateScopePreferencesUser,
		rateScopePasscodeUser,
		rateScopePasskeyUser,
		rateScopeCasePatchUser,
		rateScopeCaseCloseUser,
		rateScopeCaseDeleteUser,
		rateScopeCaseAttachUser,
		rateScopeCheckinUser,
		rateScopeWHO5User,
		rateScopeAdminWriteUser,
		rateScopeFriendLookupUser,
		rateScopeFriendRequestUser,
		rateScopeFriendAcceptUser,
		rateScopeFriendDeleteUser,
		rateScopeFriendMessageUser,
		rateScopeFriendMessageBurstUser,
		rateScopeFriendMessageDuplicate,
		rateScopeFriendReactUser,
		rateScopeFriendRecallUser,
		rateScopeFriendTypingUser,
		rateScopeSSEConnectUser,
		rateScopePushUser:
		return true
	default:
		return false
	}
}

func (h *Handler) limiterForScope(scope rateScope) *shardedRateLimiter {
	if isNonCrisisRateScope(scope) {
		return h.socialRateShards
	}
	return h.rateShards
}

func (h *Handler) allowAttempt(key rateKey, limit int) (bool, int) {
	return h.limiterForScope(key.scope).allowWindowWithRetryAt(h.currentTime(), key, limit, time.Minute)
}

func (h *Handler) allowPublicAttempt(key rateKey, limit int) (bool, int) {
	return h.publicRateShards.allowWindowWithRetryAt(h.currentTime(), key, limit, time.Minute)
}

func (h *Handler) allowAttemptKey(key string, limit int) bool {
	allowed, _ := h.allowAttempt(rateKey{scope: rateScopeRaw, key: key}, limit)
	return allowed
}

func (h *Handler) allowPublicAttemptKey(key string, limit int) bool {
	allowed, _ := h.allowPublicAttempt(rateKey{scope: rateScopeRaw, key: key}, limit)
	return allowed
}

func (h *Handler) allowAttemptWindow(key string, limit int, window time.Duration) bool {
	allowed, _ := h.allowAttemptWindowWithRetryAt(h.currentTime(), key, limit, window)
	return allowed
}

func hashChatSpamText(raw string) (chatSpamDigest, bool) {
	alnumSum, hasAlnum := hashChatSpamRunes(raw, true)
	if hasAlnum {
		return alnumSum, true
	}
	return hashChatSpamRunes(raw, false)
}

func hashChatSpamRunes(raw string, alnumOnly bool) (chatSpamDigest, bool) {
	var buf [512]byte
	n := 0
	inWord := false
	hasContent := false

	for i, r := range raw {
		if r < utf8.RuneSelf {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' {
				inWord = false
				continue
			}
			var outByte byte
			if r >= 'A' && r <= 'Z' {
				outByte = byte(r + ('a' - 'A'))
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				outByte = byte(r)
			} else if alnumOnly {
				inWord = false
				continue
			} else {
				outByte = byte(r)
			}
			need := 1
			if hasContent && !inWord {
				need = 2
			}
			if n+need > len(buf) {
				return hashChatSpamRunesStreaming(buf[:n], raw[i:], alnumOnly, inWord, hasContent)
			}
			if need == 2 {
				buf[n] = ' '
				n++
			}
			buf[n] = outByte
			n++
			inWord = true
			hasContent = true
			continue
		}
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if unicode.IsSpace(r) {
			inWord = false
			continue
		}
		if alnumOnly && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			inWord = false
			continue
		}
		lower := unicode.ToLower(r)
		sep := 0
		if hasContent && !inWord {
			sep = 1
		}
		if lower < utf8.RuneSelf {
			if n+sep+1 > len(buf) {
				return hashChatSpamRunesStreaming(buf[:n], raw[i:], alnumOnly, inWord, hasContent)
			}
			if sep == 1 {
				buf[n] = ' '
				n++
			}
			buf[n] = byte(lower)
			n++
		} else {
			if n+sep+utf8.UTFMax > len(buf) {
				return hashChatSpamRunesStreaming(buf[:n], raw[i:], alnumOnly, inWord, hasContent)
			}
			if sep == 1 {
				buf[n] = ' '
				n++
			}
			n += utf8.EncodeRune(buf[n:], lower)
		}
		inWord = true
		hasContent = true
	}
	if !hasContent {
		return chatSpamDigest{}, false
	}
	return chatSpamDigest{
		maphash.Bytes(chatSpamHashSeed1, buf[:n]),
		maphash.Bytes(chatSpamHashSeed2, buf[:n]),
	}, true
}

func hashChatSpamRunesStreaming(prefix []byte, rest string, alnumOnly, inWord, hasContent bool) (chatSpamDigest, bool) {
	var buf [512]byte
	var h1 maphash.Hash
	var h2 maphash.Hash
	h1.SetSeed(chatSpamHashSeed1)
	h2.SetSeed(chatSpamHashSeed2)
	if len(prefix) > 0 {
		_, _ = h1.Write(prefix)
		_, _ = h2.Write(prefix)
	}
	n := 0
	flush := func() {
		if n > 0 {
			_, _ = h1.Write(buf[:n])
			_, _ = h2.Write(buf[:n])
			n = 0
		}
	}
	writeByte := func(b byte) {
		if n >= len(buf) {
			flush()
		}
		buf[n] = b
		n++
	}
	for _, r := range rest {
		if r < utf8.RuneSelf {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' {
				inWord = false
				continue
			}
			if r >= 'A' && r <= 'Z' {
				if hasContent && !inWord {
					writeByte(' ')
				}
				writeByte(byte(r + ('a' - 'A')))
				inWord = true
				hasContent = true
				continue
			}
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				if hasContent && !inWord {
					writeByte(' ')
				}
				writeByte(byte(r))
				inWord = true
				hasContent = true
				continue
			}
			if alnumOnly {
				inWord = false
				continue
			}
			if hasContent && !inWord {
				writeByte(' ')
			}
			writeByte(byte(r))
			inWord = true
			hasContent = true
			continue
		}
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if unicode.IsSpace(r) {
			inWord = false
			continue
		}
		if alnumOnly && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			inWord = false
			continue
		}
		if hasContent && !inWord {
			writeByte(' ')
		}
		lower := unicode.ToLower(r)
		if lower < utf8.RuneSelf {
			writeByte(byte(lower))
		} else {
			if n+utf8.UTFMax > len(buf) {
				flush()
			}
			n += utf8.EncodeRune(buf[n:], lower)
		}
		inWord = true
		hasContent = true
	}
	if !hasContent {
		return chatSpamDigest{}, false
	}
	flush()
	return chatSpamDigest{h1.Sum64(), h2.Sum64()}, true
}

func ceilSeconds(ns int64) int {
	if ns <= 0 {
		return 1
	}
	secs := int((ns + int64(time.Second) - 1) / int64(time.Second))
	if secs < 1 {
		return 1
	}
	return secs
}

func (h *Handler) checkChatDuplicate(scopeKey, rawMessage, sessionID, turnID string) (digest chatSpamDigest, hasText bool, isSameTurn bool, isDuplicate bool, retryAfterSeconds int) {
	return h.checkChatDuplicateKey(rateKey{scope: rateScopeRaw, key: scopeKey}, rawMessage, sessionID, turnID)
}

func (h *Handler) checkChatDuplicateKey(scopeKey rateKey, rawMessage, sessionID, turnID string) (digest chatSpamDigest, hasText bool, isSameTurn bool, isDuplicate bool, retryAfterSeconds int) {
	return h.checkChatDuplicateKeyAt(h.currentTime(), scopeKey, rawMessage, sessionID, turnID)
}

func (h *Handler) checkChatDuplicateKeyAt(now time.Time, scopeKey rateKey, rawMessage, sessionID, turnID string) (digest chatSpamDigest, hasText bool, isSameTurn bool, isDuplicate bool, retryAfterSeconds int) {
	digest, hasText = hashChatSpamText(rawMessage)
	cleanTurnID := strings.TrimSpace(turnID)
	cleanSessionID := strings.TrimSpace(sessionID)

	limiter := h.limiterForScope(scopeKey.scope)
	if limiter == nil {
		return digest, hasText, false, false, 0
	}
	nowNano := now.UnixNano()
	shard := &limiter[rateLimiterShardIndex(scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	rec, exists := shard.recentMessages[scopeKey]
	if !exists {
		return digest, hasText, false, false, 0
	}
	if !rec.pruneAndRecomputeExpiry(nowNano) {
		delete(shard.recentMessages, scopeKey)
		if rec.heapIndex >= 0 && rec.heapIndex < len(shard.recentHeap) {
			shard.recentHeap.removeAt(rec.heapIndex)
		}
		return digest, hasText, false, false, 0
	}
	if rec.heapIndex >= 0 && rec.heapIndex < len(shard.recentHeap) {
		shard.recentHeap.fix(rec.heapIndex)
	}
	if cleanTurnID != "" {
		if rec.hasCommitted && rec.turnID == cleanTurnID && rec.sessionID == cleanSessionID {
			return digest, hasText, true, false, 0
		}
		for i := range rec.inFlight {
			if rec.inFlight[i].turnID == cleanTurnID && rec.inFlight[i].sessionID == cleanSessionID {
				return digest, hasText, true, false, 0
			}
		}
	}
	if !hasText {
		return digest, hasText, false, false, 0
	}
	if rec.hasCommitted && rec.digest == digest {
		return digest, hasText, false, true, ceilSeconds(rec.committedExpiresAtNano - nowNano)
	}
	for i := range rec.inFlight {
		if rec.inFlight[i].digest == digest {
			return digest, hasText, false, true, ceilSeconds(rec.inFlight[i].expiresAtNano - nowNano)
		}
	}
	return digest, hasText, false, false, 0
}

func (h *Handler) recordChatMessageDigest(scopeKey string, digest chatSpamDigest, hasText bool, sessionID, turnID string, window time.Duration) {
	h.recordChatMessageDigestKey(rateKey{scope: rateScopeRaw, key: scopeKey}, digest, hasText, sessionID, turnID, window)
}

func (h *Handler) recordChatMessageDigestKey(scopeKey rateKey, digest chatSpamDigest, hasText bool, sessionID, turnID string, window time.Duration) {
	h.recordChatMessageDigestKeyAt(h.currentTime(), scopeKey, digest, hasText, sessionID, turnID, window)
}

func (h *Handler) reserveChatDuplicateKeyAt(
	now time.Time,
	scopeKey rateKey,
	rawMessage, sessionID, turnID string,
	duplicateWindow time.Duration,
) (lease chatDuplicateLease, isSameTurn bool, isDuplicate bool, retryAfterSeconds int) {
	digest, hasText := hashChatSpamText(rawMessage)
	cleanTurnID := strings.TrimSpace(turnID)
	cleanSessionID := strings.TrimSpace(sessionID)

	limiter := h.limiterForScope(scopeKey.scope)
	if limiter == nil {
		return chatDuplicateLease{scopeKey: scopeKey, digest: digest, hasText: hasText}, false, false, 0
	}
	nowNano := now.UnixNano()
	shard := &limiter[rateLimiterShardIndex(scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.recentMessages == nil {
		shard.recentMessages = make(map[rateKey]*recentChatMessage)
	}
	pops := 0
	for len(shard.recentHeap) > 0 && nowNano >= shard.recentHeap[0].expiresAtNano && (len(shard.recentMessages) >= maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.recentHeap.pop()
		delete(shard.recentMessages, expired.key)
		pops++
	}

	rec, exists := shard.recentMessages[scopeKey]
	if exists {
		if !rec.pruneAndRecomputeExpiry(nowNano) {
			delete(shard.recentMessages, scopeKey)
			if rec.heapIndex >= 0 && rec.heapIndex < len(shard.recentHeap) {
				shard.recentHeap.removeAt(rec.heapIndex)
			}
			exists = false
			rec = nil
		} else {
			if cleanTurnID != "" {
				if rec.hasCommitted && rec.turnID == cleanTurnID && rec.sessionID == cleanSessionID {
					shard.recentHeap.fix(rec.heapIndex)
					return chatDuplicateLease{scopeKey: scopeKey, digest: digest, hasText: hasText}, true, false, 0
				}
				for i := range rec.inFlight {
					if rec.inFlight[i].turnID == cleanTurnID && rec.inFlight[i].sessionID == cleanSessionID {
						shard.recentHeap.fix(rec.heapIndex)
						return chatDuplicateLease{scopeKey: scopeKey, digest: digest, hasText: hasText}, true, false, 0
					}
				}
			}
			if hasText {
				if rec.hasCommitted && rec.digest == digest {
					shard.recentHeap.fix(rec.heapIndex)
					return chatDuplicateLease{}, false, true, ceilSeconds(rec.committedExpiresAtNano - nowNano)
				}
				for i := range rec.inFlight {
					if rec.inFlight[i].digest == digest {
						retryNS := rec.inFlight[i].expiresAtNano - nowNano
						if duplicateWindow > 0 && retryNS > int64(duplicateWindow) {
							retryNS = int64(duplicateWindow)
						}
						shard.recentHeap.fix(rec.heapIndex)
						return chatDuplicateLease{}, false, true, ceilSeconds(retryNS)
					}
				}
			}
		}
	}

	if !hasText {
		if exists {
			shard.recentHeap.fix(rec.heapIndex)
		}
		return chatDuplicateLease{scopeKey: scopeKey}, false, false, 0
	}

	leaseWindow := duplicateInFlightLeaseWindow
	if duplicateWindow > leaseWindow {
		leaseWindow = duplicateWindow
	}
	expiresAtNano := nowNano + int64(leaseWindow)
	shard.nextLeaseToken++
	leaseToken := shard.nextLeaseToken
	lease = chatDuplicateLease{
		scopeKey:      scopeKey,
		digest:        digest,
		hasText:       true,
		inFlightToken: leaseToken,
	}
	inFlightEntry := inFlightChatLease{
		token:         leaseToken,
		digest:        digest,
		sessionID:     cleanSessionID,
		turnID:        cleanTurnID,
		expiresAtNano: expiresAtNano,
	}

	if exists {
		rec.addInFlightLease(inFlightEntry)
		if expiresAtNano > rec.expiresAtNano {
			rec.expiresAtNano = expiresAtNano
		}
		shard.recentHeap.fix(rec.heapIndex)
		return lease, false, false, 0
	}

	if len(shard.recentMessages) >= maxRateLimitBucketsPerShard && len(shard.recentHeap) > 0 {
		victim := shard.recentHeap[0]
		delete(shard.recentMessages, victim.key)
		victim.resetForReuse(scopeKey)
		victim.addInFlightLease(inFlightEntry)
		victim.expiresAtNano = expiresAtNano
		shard.recentMessages[scopeKey] = victim
		shard.recentHeap.fix(0)
		return lease, false, false, 0
	}

	created := &recentChatMessage{
		key:           scopeKey,
		expiresAtNano: expiresAtNano,
	}
	created.addInFlightLease(inFlightEntry)
	shard.recentMessages[scopeKey] = created
	shard.recentHeap.push(created)
	return lease, false, false, 0
}

func (h *Handler) commitChatDuplicateKeyAt(now time.Time, lease chatDuplicateLease, sessionID, turnID string, window time.Duration) {
	if !lease.hasText || window <= 0 {
		return
	}
	limiter := h.limiterForScope(lease.scopeKey.scope)
	if limiter == nil {
		return
	}
	nowNano := now.UnixNano()
	shard := &limiter[rateLimiterShardIndex(lease.scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.recentMessages == nil {
		shard.recentMessages = make(map[rateKey]*recentChatMessage)
	}
	pops := 0
	for len(shard.recentHeap) > 0 && nowNano >= shard.recentHeap[0].expiresAtNano && (len(shard.recentMessages) >= maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.recentHeap.pop()
		delete(shard.recentMessages, expired.key)
		pops++
	}

	cleanSessionID := strings.TrimSpace(sessionID)
	cleanTurnID := strings.TrimSpace(turnID)
	committedExpiresAtNano := nowNano + int64(window)

	if existing, exists := shard.recentMessages[lease.scopeKey]; exists {
		existing.removeInFlightToken(lease.inFlightToken)
		existing.hasCommitted = true
		existing.digest = lease.digest
		existing.sessionID = cleanSessionID
		existing.turnID = cleanTurnID
		existing.committedExpiresAtNano = committedExpiresAtNano
		existing.pruneAndRecomputeExpiry(nowNano)
		shard.recentHeap.fix(existing.heapIndex)
		return
	}

	if len(shard.recentMessages) >= maxRateLimitBucketsPerShard && len(shard.recentHeap) > 0 {
		victim := shard.recentHeap[0]
		delete(shard.recentMessages, victim.key)
		victim.resetForReuse(lease.scopeKey)
		victim.hasCommitted = true
		victim.digest = lease.digest
		victim.sessionID = cleanSessionID
		victim.turnID = cleanTurnID
		victim.committedExpiresAtNano = committedExpiresAtNano
		victim.expiresAtNano = committedExpiresAtNano
		shard.recentMessages[lease.scopeKey] = victim
		shard.recentHeap.fix(0)
		return
	}

	rec := &recentChatMessage{
		key:                    lease.scopeKey,
		hasCommitted:           true,
		digest:                 lease.digest,
		sessionID:              cleanSessionID,
		turnID:                 cleanTurnID,
		committedExpiresAtNano: committedExpiresAtNano,
		expiresAtNano:          committedExpiresAtNano,
	}
	shard.recentMessages[lease.scopeKey] = rec
	shard.recentHeap.push(rec)
}

func (h *Handler) releaseChatDuplicateKeyAt(now time.Time, lease chatDuplicateLease) {
	if lease.inFlightToken == 0 {
		return
	}
	limiter := h.limiterForScope(lease.scopeKey.scope)
	if limiter == nil {
		return
	}
	nowNano := now.UnixNano()
	shard := &limiter[rateLimiterShardIndex(lease.scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	existing, exists := shard.recentMessages[lease.scopeKey]
	if !exists {
		return
	}
	existing.removeInFlightToken(lease.inFlightToken)
	if !existing.pruneAndRecomputeExpiry(nowNano) {
		delete(shard.recentMessages, lease.scopeKey)
		if existing.heapIndex >= 0 && existing.heapIndex < len(shard.recentHeap) {
			shard.recentHeap.removeAt(existing.heapIndex)
		}
		return
	}
	if existing.heapIndex >= 0 && existing.heapIndex < len(shard.recentHeap) {
		shard.recentHeap.fix(existing.heapIndex)
	}
}

func (h *Handler) recordChatMessageDigestKeyAt(now time.Time, scopeKey rateKey, digest chatSpamDigest, hasText bool, sessionID, turnID string, window time.Duration) {
	if !hasText || window <= 0 {
		return
	}
	limiter := h.limiterForScope(scopeKey.scope)
	if limiter == nil {
		return
	}
	nowNano := now.UnixNano()
	shard := &limiter[rateLimiterShardIndex(scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.recentMessages == nil {
		shard.recentMessages = make(map[rateKey]*recentChatMessage)
	}
	pops := 0
	for len(shard.recentHeap) > 0 && nowNano >= shard.recentHeap[0].expiresAtNano && (len(shard.recentMessages) >= maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.recentHeap.pop()
		delete(shard.recentMessages, expired.key)
		pops++
	}

	cleanSessionID := strings.TrimSpace(sessionID)
	cleanTurnID := strings.TrimSpace(turnID)
	committedExpiresAtNano := nowNano + int64(window)

	if existing, exists := shard.recentMessages[scopeKey]; exists {
		existing.hasCommitted = true
		existing.digest = digest
		existing.sessionID = cleanSessionID
		existing.turnID = cleanTurnID
		existing.committedExpiresAtNano = committedExpiresAtNano
		existing.pruneAndRecomputeExpiry(nowNano)
		shard.recentHeap.fix(existing.heapIndex)
		return
	}

	if len(shard.recentMessages) >= maxRateLimitBucketsPerShard && len(shard.recentHeap) > 0 {
		victim := shard.recentHeap[0]
		delete(shard.recentMessages, victim.key)
		victim.resetForReuse(scopeKey)
		victim.hasCommitted = true
		victim.digest = digest
		victim.sessionID = cleanSessionID
		victim.turnID = cleanTurnID
		victim.committedExpiresAtNano = committedExpiresAtNano
		victim.expiresAtNano = committedExpiresAtNano
		shard.recentMessages[scopeKey] = victim
		shard.recentHeap.fix(0)
		return
	}

	rec := &recentChatMessage{
		key:                    scopeKey,
		hasCommitted:           true,
		digest:                 digest,
		sessionID:              cleanSessionID,
		turnID:                 cleanTurnID,
		committedExpiresAtNano: committedExpiresAtNano,
		expiresAtNano:          committedExpiresAtNano,
	}
	shard.recentMessages[scopeKey] = rec
	shard.recentHeap.push(rec)
}

func rateLimiterShardIndex(key rateKey) uint32 {
	h := maphash.String(rateLimiterSeed, key.key)
	if key.subKey != "" {
		h ^= maphash.String(rateLimiterSeed, key.subKey) * 0xbf58476d1ce4e5b9
	}
	return uint32(h^(h>>32)) & (rateLimiterShardCount - 1)
}

type rateWindowSpec struct {
	scope  rateScope
	limit  int
	window time.Duration
}

type rateWindowEval struct {
	key        rateKey
	entry      *rateBucket
	windowNS   int64
	expNano    int64
	hotThresh  uint16
	prevCount  int
	currCount  int
	winStart   int64
	exists     bool
	reset      bool
	slidWindow bool
}

func (l *shardedRateLimiter) allowWindowsAtomicAt(now time.Time, key string, specs []rateWindowSpec) (bool, int, int) {
	if l == nil || len(specs) == 0 {
		return true, 0, -1
	}
	for i := range specs {
		if specs[i].limit <= 0 || specs[i].window <= 0 {
			return false, 1, i
		}
	}
	nowNano := now.UnixNano()
	shard := &l[rateLimiterShardIndex(rateKey{key: key})]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.attempts == nil {
		shard.attempts = make(map[rateKey]*rateBucket)
	}

	var recycled [4]*rateBucket
	recycledCount := 0
	pops := 0
	for len(shard.coldHeap) > 0 && nowNano >= shard.coldHeap[0].expiresNano && (len(shard.attempts)+len(specs) > maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.coldHeap.pop()
		delete(shard.attempts, expired.key)
		if recycledCount < len(recycled) {
			recycled[recycledCount] = expired
			recycledCount++
		}
		pops++
	}
	for len(shard.hotHeap) > 0 && nowNano >= shard.hotHeap[0].expiresNano && (len(shard.attempts)+len(specs) > maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.hotHeap.pop()
		delete(shard.attempts, expired.key)
		if recycledCount < len(recycled) {
			recycled[recycledCount] = expired
			recycledCount++
		}
		pops++
	}

	var evalBuf [4]rateWindowEval
	var evals []rateWindowEval
	if len(specs) <= len(evalBuf) {
		evals = evalBuf[:len(specs)]
	} else {
		evals = make([]rateWindowEval, len(specs))
	}

	missingCount := 0
	selfCold := 0
	for i := range specs {
		spec := specs[i]
		rk := rateKey{scope: spec.scope, key: key}
		windowNS := int64(spec.window)
		ev := &evals[i]
		ev.key = rk
		ev.windowNS = windowNS
		ev.expNano = nowNano + 2*windowNS
		ev.hotThresh = hotPromotionThreshold(spec.limit)

		entry, exists := shard.attempts[rk]
		if !exists {
			missingCount++
			continue
		}
		ev.exists = true
		ev.entry = entry
		if !entry.inHotHeap {
			selfCold++
		}
		elapsedNS := nowNano - entry.windowStartNano
		if entry.window != spec.window || elapsedNS >= 2*windowNS {
			ev.reset = true
			continue
		}
		if elapsedNS < 0 {
			elapsedNS = 0
		}
		prevCount := entry.prevCount
		currCount := entry.currCount
		winStart := entry.windowStartNano
		slidWindow := false
		if elapsedNS >= windowNS {
			prevCount = currCount
			currCount = 0
			winStart += windowNS
			elapsedNS = nowNano - winStart
			if elapsedNS < 0 {
				elapsedNS = 0
			}
			slidWindow = true
		}
		if prevCount == 0 {
			if currCount >= spec.limit {
				entry.hotThreshold = ev.hotThresh
				if slidWindow {
					entry.prevCount = prevCount
					entry.currCount = currCount
					entry.windowStartNano = winStart
					entry.expiresNano = winStart + 2*windowNS
				}
				shard.promoteRejectedBucket(entry, slidWindow)
				return false, ceilSeconds(windowNS - elapsedNS), i
			}
		} else {
			remainingNS := windowNS - elapsedNS
			effectiveScaled := int64(prevCount)*remainingNS + int64(currCount)*windowNS
			limitScaled := int64(spec.limit) * windowNS
			if effectiveScaled >= limitScaled {
				entry.hotThreshold = ev.hotThresh
				if slidWindow {
					entry.prevCount = prevCount
					entry.currCount = currCount
					entry.windowStartNano = winStart
					entry.expiresNano = winStart + 2*windowNS
				}
				shard.promoteRejectedBucket(entry, slidWindow)
				var waitNS int64
				if currCount < spec.limit {
					deficit := int64(spec.limit - currCount)
					maxRemainingNS := (deficit*windowNS - 1) / int64(prevCount)
					waitNS = remainingNS - maxRemainingNS
				} else {
					waitNS = windowNS - elapsedNS
				}
				return false, ceilSeconds(waitNS), i
			}
		}
		ev.prevCount = prevCount
		ev.currCount = currCount
		ev.winStart = winStart
		ev.slidWindow = slidWindow
	}

	neededEvictions := len(shard.attempts) + missingCount - maxRateLimitBucketsPerShard
	if neededEvictions > 0 && len(shard.coldHeap)-selfCold < neededEvictions {
		if len(shard.hotHeap) > 0 {
			return false, ceilSeconds(shard.hotHeap[0].expiresNano - nowNano), 0
		}
		return false, 60, 0
	}

	for i := range evals {
		ev := &evals[i]
		if !ev.exists {
			continue
		}
		entry := ev.entry
		entry.hotThreshold = ev.hotThresh
		if ev.reset {
			entry.prevCount = 0
			entry.currCount = 1
			entry.windowStartNano = nowNano
			entry.window = specs[i].window
			entry.expiresNano = ev.expNano
			shard.syncBucketHeap(entry)
			continue
		}
		if ev.slidWindow {
			entry.prevCount = ev.prevCount
			entry.currCount = ev.currCount + 1
			entry.windowStartNano = ev.winStart
			entry.expiresNano = ev.winStart + 2*ev.windowNS
			shard.syncBucketHeap(entry)
			continue
		}
		entry.currCount++
		if !entry.inHotHeap {
			shard.syncBucketHeap(entry)
		}
	}

	isSpecEntry := func(rk rateKey) bool {
		if rk.key != key || rk.subKey != "" {
			return false
		}
		for j := range specs {
			if specs[j].scope == rk.scope {
				return true
			}
		}
		return false
	}
	for i := range evals {
		ev := &evals[i]
		if ev.exists {
			continue
		}
		if len(shard.attempts) >= maxRateLimitBucketsPerShard {
			var skippedBuf [4]*rateBucket
			skipped := skippedBuf[:0]
			var victim *rateBucket
			for len(shard.coldHeap) > 0 {
				cand := shard.coldHeap[0]
				if isSpecEntry(cand.key) {
					skipped = append(skipped, shard.coldHeap.pop())
					continue
				}
				victim = cand
				break
			}
			if victim != nil {
				delete(shard.attempts, victim.key)
				victim.key = ev.key
				victim.prevCount = 0
				victim.currCount = 1
				victim.windowStartNano = nowNano
				victim.window = specs[i].window
				victim.expiresNano = ev.expNano
				victim.hotThreshold = ev.hotThresh
				shard.attempts[ev.key] = victim
				shard.coldHeap.fix(0)
			}
			for _, s := range skipped {
				shard.coldHeap.push(s)
			}
			if victim != nil {
				continue
			}
		}
		var entry *rateBucket
		if recycledCount > 0 {
			recycledCount--
			entry = recycled[recycledCount]
			entry.key = ev.key
			entry.prevCount = 0
			entry.currCount = 1
			entry.windowStartNano = nowNano
			entry.window = specs[i].window
			entry.expiresNano = ev.expNano
			entry.hotThreshold = ev.hotThresh
			entry.inHotHeap = false
		} else {
			entry = &rateBucket{
				key:             ev.key,
				currCount:       1,
				windowStartNano: nowNano,
				window:          specs[i].window,
				expiresNano:     ev.expNano,
				hotThreshold:    ev.hotThresh,
			}
		}
		shard.attempts[ev.key] = entry
		shard.coldHeap.push(entry)
	}
	return true, 0, -1
}

func (l *shardedRateLimiter) stats() (int, int) {
	if l == nil {
		return 0, 0
	}
	totalMap := 0
	totalHeap := 0
	for idx := range l {
		shard := &l[idx]
		shard.mu.Lock()
		totalMap += len(shard.attempts)
		totalHeap += len(shard.coldHeap) + len(shard.hotHeap)
		shard.mu.Unlock()
	}
	return totalMap, totalHeap
}

func (h *Handler) rateLimiterStats() (int, int) {
	return h.rateShards.stats()
}

func (h *Handler) publicRateLimiterStats() (int, int) {
	return h.publicRateShards.stats()
}

func (h *Handler) allowAttemptWindowAt(now time.Time, key string, limit int, window time.Duration) bool {
	allowed, _ := h.allowAttemptWindowWithRetryAt(now, key, limit, window)
	return allowed
}

func (h *Handler) allowAttemptWindowWithRetryAt(now time.Time, key string, limit int, window time.Duration) (bool, int) {
	return h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeRaw, key: key}, limit, window)
}

func (l *shardedRateLimiter) peekWindowAt(now time.Time, key rateKey, limit int, window time.Duration) (bool, int) {
	if l == nil {
		return false, 0
	}
	if limit <= 0 || window <= 0 {
		return true, 1
	}
	nowNano := now.UnixNano()
	windowNS := int64(window)
	shard := &l[rateLimiterShardIndex(key)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	entry, exists := shard.attempts[key]
	if !exists || entry.window != window {
		return false, 0
	}
	elapsedNS := nowNano - entry.windowStartNano
	if elapsedNS >= 2*windowNS {
		return false, 0
	}
	if elapsedNS < 0 {
		elapsedNS = 0
	}
	prevCount := entry.prevCount
	currCount := entry.currCount
	if elapsedNS >= windowNS {
		prevCount = currCount
		currCount = 0
		elapsedNS -= windowNS
	}
	if prevCount == 0 {
		if currCount < limit {
			return false, 0
		}
		return true, ceilSeconds(windowNS - elapsedNS)
	}
	remainingNS := windowNS - elapsedNS
	effectiveScaled := int64(prevCount)*remainingNS + int64(currCount)*windowNS
	limitScaled := int64(limit) * windowNS
	if effectiveScaled < limitScaled {
		return false, 0
	}
	var waitNS int64
	if currCount < limit {
		deficit := int64(limit - currCount)
		maxRemainingNS := (deficit*windowNS - 1) / int64(prevCount)
		waitNS = remainingNS - maxRemainingNS
	} else {
		waitNS = windowNS - elapsedNS
	}
	return true, ceilSeconds(waitNS)
}

func (l *shardedRateLimiter) allowWindowWithRetryAt(now time.Time, key rateKey, limit int, window time.Duration) (bool, int) {
	if l == nil {
		return true, 0
	}
	if limit <= 0 || window <= 0 {
		return false, 1
	}
	hotThreshold := hotPromotionThreshold(limit)
	nowNano := now.UnixNano()
	windowNS := int64(window)
	expNano := nowNano + 2*windowNS
	shard := &l[rateLimiterShardIndex(key)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.attempts == nil {
		shard.attempts = make(map[rateKey]*rateBucket)
	}

	var recycled *rateBucket
	pops := 0
	for len(shard.coldHeap) > 0 && nowNano >= shard.coldHeap[0].expiresNano && (len(shard.attempts) >= maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.coldHeap.pop()
		delete(shard.attempts, expired.key)
		recycled = expired
		pops++
	}
	for len(shard.hotHeap) > 0 && nowNano >= shard.hotHeap[0].expiresNano && (len(shard.attempts) >= maxRateLimitBucketsPerShard || pops < maxOpportunisticExpiryPops) {
		expired := shard.hotHeap.pop()
		delete(shard.attempts, expired.key)
		recycled = expired
		pops++
	}

	entry, exists := shard.attempts[key]
	if !exists {
		if len(shard.attempts) >= maxRateLimitBucketsPerShard {
			if len(shard.coldHeap) > 0 {
				victim := shard.coldHeap[0]
				delete(shard.attempts, victim.key)
				victim.key = key
				victim.prevCount = 0
				victim.currCount = 1
				victim.windowStartNano = nowNano
				victim.window = window
				victim.expiresNano = expNano
				victim.hotThreshold = hotThreshold
				shard.attempts[key] = victim
				shard.coldHeap.fix(0)
				return true, 0
			}
			if len(shard.hotHeap) > 0 {
				return false, ceilSeconds(shard.hotHeap[0].expiresNano - nowNano)
			}
			return false, 60
		}
		if recycled != nil {
			entry = recycled
			entry.key = key
			entry.prevCount = 0
			entry.currCount = 1
			entry.windowStartNano = nowNano
			entry.window = window
			entry.expiresNano = expNano
			entry.hotThreshold = hotThreshold
			entry.inHotHeap = false
		} else {
			entry = &rateBucket{
				key:             key,
				currCount:       1,
				windowStartNano: nowNano,
				window:          window,
				expiresNano:     expNano,
				hotThreshold:    hotThreshold,
			}
		}
		shard.attempts[key] = entry
		shard.coldHeap.push(entry)
		return true, 0
	}

	entry.hotThreshold = hotThreshold
	elapsedNS := nowNano - entry.windowStartNano
	if entry.window != window || elapsedNS >= 2*windowNS {
		entry.prevCount = 0
		entry.currCount = 1
		entry.windowStartNano = nowNano
		entry.window = window
		entry.expiresNano = expNano
		shard.syncBucketHeap(entry)
		return true, 0
	}
	if elapsedNS < 0 {
		elapsedNS = 0
	}

	slidWindow := false
	if elapsedNS >= windowNS {
		entry.prevCount = entry.currCount
		entry.currCount = 0
		entry.windowStartNano += windowNS
		elapsedNS = nowNano - entry.windowStartNano
		if elapsedNS < 0 {
			elapsedNS = 0
		}
		entry.expiresNano = entry.windowStartNano + 2*windowNS
		slidWindow = true
	}

	if entry.prevCount == 0 {
		if entry.currCount >= limit {
			shard.promoteRejectedBucket(entry, slidWindow)
			return false, ceilSeconds(windowNS - elapsedNS)
		}
		entry.currCount++
		if slidWindow || !entry.inHotHeap {
			shard.syncBucketHeap(entry)
		}
		return true, 0
	}

	remainingNS := windowNS - elapsedNS
	effectiveScaled := int64(entry.prevCount)*remainingNS + int64(entry.currCount)*windowNS
	limitScaled := int64(limit) * windowNS
	if effectiveScaled >= limitScaled {
		shard.promoteRejectedBucket(entry, slidWindow)
		var waitNS int64
		if entry.currCount < limit {
			deficit := int64(limit - entry.currCount)
			maxRemainingNS := (deficit*windowNS - 1) / int64(entry.prevCount)
			waitNS = remainingNS - maxRemainingNS
		} else {
			waitNS = windowNS - elapsedNS
		}
		return false, ceilSeconds(waitNS)
	}
	entry.currCount++
	if slidWindow || !entry.inHotHeap {
		shard.syncBucketHeap(entry)
	}
	return true, 0
}
