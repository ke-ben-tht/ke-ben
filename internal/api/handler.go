package api

import (
	"hash/maphash"
	"io"
	"log/slog"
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
	loginIPAttemptsPerMinute            = 120
	loginAccountAttemptsPerMinute       = 20
	loginAccountGlobalAttemptsPerMinute = 60
	registerAttemptsPerMinute           = 60
	invalidAuthIPAttemptsPerMinute      = 120
	preferencesUserAttemptsPerMinute    = 30
	passcodeUserAttemptsPerMinute       = 10
	aiTurnUserAttemptsPerMinute         = 18
	aiTurnRedUserAttemptsPerMinute      = 30
	aiTurnUserBurstLimit                = 4
	aiTurnUserBurstWindow               = 6 * time.Second
	aiTurnDuplicateWindow               = 5 * time.Second
	aiTurnIPAttemptsPerMinute           = 240
	caseCreateUserAttemptsPerMinute     = 15
	caseReopenRedUserAttemptsPerMinute  = 20
	caseMsgStudentAttemptsPerMinute     = 20
	caseMsgStudentBurstLimit            = 4
	caseMsgStaffAttemptsPerMinute       = 60
	caseMsgStaffBurstLimit              = 12
	caseMsgCrisisUserAttemptsPerMinute  = 40
	caseMsgBurstWindow                  = 6 * time.Second
	caseMsgStudentDuplicateWindow       = 5 * time.Second
	caseMsgStaffDuplicateWindow         = 3 * time.Second
	caseMsgIPAttemptsPerMinute          = 240
	attachmentUserAttemptsPerMinute     = 10
	checkinUserAttemptsPerMinute        = 20
	who5UserAttemptsPerMinute           = 10
	adminWriteUserAttemptsPerMinute     = 60
	friendLookupUserAttemptsPerMinute   = 60
	friendActionUserAttemptsPerMinute   = 20
	friendAcceptUserAttemptsPerMinute   = 60
	friendMsgUserAttemptsPerMinute      = 30
	friendMsgUserBurstLimit             = 6
	friendMsgUserBurstWindow            = 6 * time.Second
	friendMsgDuplicateWindow            = 3 * time.Second
	friendReactUserAttemptsPerMinute    = 60
	friendRecallUserAttemptsPerMinute   = 30
	friendTypingUserAttemptsPerMinute   = 60
	sseConnectUserAttemptsPerMinute     = 30
	pushUserAttemptsPerMinute           = 30
	maxRateLimitBuckets                 = 10000
	rateLimiterShardCount               = 64
	maxRateLimitBucketsPerShard         = maxRateLimitBuckets / rateLimiterShardCount
	rateBucketHotThreshold              = 5
	typingCoalesceShardCount            = 16
	maxTypingCoalescePerShard           = maxTypingCoalesceEntries / typingCoalesceShardCount
	alertShutdownGraceTimeout           = 3 * time.Second
)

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
	rateScopeCaseCloseUser
	rateScopeCaseReopenCeilingUser
	rateScopeCaseReopenUser
	rateScopeCaseReopenRedUser
	rateScopeCaseDeleteUser
	rateScopeCaseMsgIP
	rateScopeCaseMsgCeilingUser
	rateScopeCaseMsgUser
	rateScopeCaseMsgCrisisUser
	rateScopeCaseMsgBurstUser
	rateScopeCaseMsgLatentBurstUser
	rateScopeCaseAttachUser
	rateScopeCheckinUser
	rateScopeWHO5User
	rateScopeAdminWriteUser
	rateScopeFriendLookupUser
	rateScopeFriendRequestUser
	rateScopeFriendAcceptUser
	rateScopeFriendDeleteUser
	rateScopeFriendMsgUser
	rateScopeFriendMsgBurstUser
	rateScopeFriendReactUser
	rateScopeFriendRecallUser
	rateScopeFriendTypingUser
	rateScopeSSEConnectUser
	rateScopePushUser
	rateScopeAITurnDup
	rateScopeCaseMsgDup
	rateScopeFriendMsgDup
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
	chatSpamHashSeed1 = maphash.MakeSeed()
	chatSpamHashSeed2 = maphash.MakeSeed()
	rateLimiterSeed   = maphash.MakeSeed()
)

type recentChatMessage struct {
	key           rateKey
	digest        chatSpamDigest
	sessionID     string
	turnID        string
	expiresAtNano int64
	heapIndex     int
}

type recentMessageMinHeap []*recentChatMessage

func (h *recentMessageMinHeap) push(item *recentChatMessage) {
	item.heapIndex = len(*h)
	*h = append(*h, item)
	h.siftUp(item.heapIndex)
}

func (h *recentMessageMinHeap) pop() *recentChatMessage {
	return h.removeAt(0)
}

func (h *recentMessageMinHeap) removeAt(idx int) *recentChatMessage {
	old := *h
	last := len(old) - 1
	item := old[idx]
	if idx != last {
		old[idx] = old[last]
		old[idx].heapIndex = idx
	}
	old[last] = nil
	item.heapIndex = -1
	*h = old[:last]
	if idx < len(*h) {
		h.fix(idx)
	}
	return item
}

func (h *recentMessageMinHeap) fix(idx int) {
	if !h.siftDown(idx) {
		h.siftUp(idx)
	}
}

func (h recentMessageMinHeap) siftDown(startIdx int) bool {
	n := len(h)
	idx := startIdx
	root := h[idx]
	rootExp := root.expiresAtNano
	for {
		left := idx*2 + 1
		if left >= n {
			break
		}
		smallest := left
		smallestNode := h[left]
		if right := left + 1; right < n {
			if rightNode := h[right]; rightNode.expiresAtNano < smallestNode.expiresAtNano {
				smallest = right
				smallestNode = rightNode
			}
		}
		if smallestNode.expiresAtNano >= rootExp {
			break
		}
		h[idx] = smallestNode
		smallestNode.heapIndex = idx
		idx = smallest
	}
	if idx > startIdx {
		h[idx] = root
		root.heapIndex = idx
		return true
	}
	return false
}

func (h recentMessageMinHeap) siftUp(startIdx int) {
	idx := startIdx
	item := h[idx]
	itemExp := item.expiresAtNano
	for idx > 0 {
		parentIdx := (idx - 1) / 2
		parentNode := h[parentIdx]
		if itemExp >= parentNode.expiresAtNano {
			break
		}
		h[idx] = parentNode
		parentNode.heapIndex = idx
		idx = parentIdx
	}
	if idx != startIdx {
		h[idx] = item
		item.heapIndex = idx
	}
}

type rateLimiterShard struct {
	mu             sync.Mutex
	attempts       map[rateKey]*rateBucket
	coldHeap       rateBucketMinHeap
	hotHeap        rateBucketMinHeap
	recentMessages map[rateKey]*recentChatMessage
	recentHeap     recentMessageMinHeap
	_              [32]byte
}

type shardedRateLimiter [rateLimiterShardCount]rateLimiterShard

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
	var h uint32 = 2166136261
	for i := 0; i < len(key.userID); i++ {
		h ^= uint32(key.userID[i])
		h *= 16777619
	}
	h ^= 0xff
	h *= 16777619
	for i := 0; i < len(key.friendshipID); i++ {
		h ^= uint32(key.friendshipID[i])
		h *= 16777619
	}
	return h & (typingCoalesceShardCount - 1)
}

type recoveryResponseWriter struct {
	w             http.ResponseWriter
	wroteHeader   bool
	hasAuthedUser bool
	authedUser    store.User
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

type Handler struct {
	store                   *store.Store
	log                     *slog.Logger
	cases                   *CaseHandler
	wellness                *WellnessHandler
	passkeys                *passkeyService
	friendsHub              *FriendHub
	webPush                 *WebPushDispatcher
	respCache               *httpResponseCache
	friendKeepaliveInterval time.Duration
	typingShards            [typingCoalesceShardCount]typingCoalesceShard
	trustedProxies          []netip.Prefix
	rateShards              shardedRateLimiter
	publicRateShards        shardedRateLimiter
	accountLoginRateShards  shardedRateLimiter
	loginIPLimit            int
	registerIPLimit         int
	aiTurnIPLimit           int
	caseMsgIPLimit          int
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
	hotMin          uint16
	inHotHeap       bool
}

type rateBucketMinHeap []*rateBucket

func (h *rateBucketMinHeap) push(item *rateBucket) {
	item.heapIndex = len(*h)
	*h = append(*h, item)
	h.siftUp(item.heapIndex)
}

func (h *rateBucketMinHeap) pop() *rateBucket {
	return h.removeAt(0)
}

func (h *rateBucketMinHeap) removeAt(idx int) *rateBucket {
	old := *h
	last := len(old) - 1
	item := old[idx]
	if idx != last {
		old[idx] = old[last]
		old[idx].heapIndex = idx
	}
	old[last] = nil
	item.heapIndex = -1
	*h = old[:last]
	if idx < len(*h) {
		h.fix(idx)
	}
	return item
}

func (h *rateBucketMinHeap) fix(idx int) {
	if !h.siftDown(idx) {
		h.siftUp(idx)
	}
}

func (h rateBucketMinHeap) siftDown(startIdx int) bool {
	n := len(h)
	idx := startIdx
	root := h[idx]
	rootExp := root.expiresNano
	for {
		left := idx*2 + 1
		if left >= n {
			break
		}
		smallest := left
		smallestNode := h[left]
		if right := left + 1; right < n {
			if rightNode := h[right]; rightNode.expiresNano < smallestNode.expiresNano {
				smallest = right
				smallestNode = rightNode
			}
		}
		if smallestNode.expiresNano >= rootExp {
			break
		}
		h[idx] = smallestNode
		smallestNode.heapIndex = idx
		idx = smallest
	}
	if idx > startIdx {
		h[idx] = root
		root.heapIndex = idx
		return true
	}
	return false
}

func (h rateBucketMinHeap) siftUp(startIdx int) {
	idx := startIdx
	item := h[idx]
	itemExp := item.expiresNano
	for idx > 0 {
		parentIdx := (idx - 1) / 2
		parentNode := h[parentIdx]
		if itemExp >= parentNode.expiresNano {
			break
		}
		h[idx] = parentNode
		parentNode.heapIndex = idx
		idx = parentIdx
	}
	if idx != startIdx {
		h[idx] = item
		item.heapIndex = idx
	}
}

func hotPromotionThreshold(limit int) uint16 {
	threshold := limit / 4
	if threshold < 3 {
		threshold = 3
	}
	if threshold > rateBucketHotThreshold {
		threshold = rateBucketHotThreshold
	}
	if limit > 0 && limit < threshold {
		threshold = limit
	}
	if threshold < 2 {
		threshold = 2
	}
	return uint16(threshold)
}

func (s *rateLimiterShard) syncBucketHeap(entry *rateBucket) {
	hotMin := int(entry.hotMin)
	if hotMin < 2 {
		hotMin = 2
	}
	wantHot := entry.prevCount+entry.currCount >= hotMin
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
		respCache:               newHTTPResponseCache(),
		friendKeepaliveInterval: defaultSSEKeepaliveInterval,
		trustedProxies:          trusted,
		loginIPLimit:            parsePositiveIntEnv("LOGIN_IP_RATE_LIMIT", loginIPAttemptsPerMinute, 1, 100000),
		registerIPLimit:         parsePositiveIntEnv("REGISTER_IP_RATE_LIMIT", registerAttemptsPerMinute, 1, 100000),
		aiTurnIPLimit:           parsePositiveIntEnv("AI_TURN_IP_RATE_LIMIT", aiTurnIPAttemptsPerMinute, 1, 100000),
		caseMsgIPLimit:          parsePositiveIntEnv("CASE_MSG_IP_RATE_LIMIT", caseMsgIPAttemptsPerMinute, 1, 100000),
		invalidAuthIPLimit:      parsePositiveIntEnv("AUTH_INVALID_IP_RATE_LIMIT", invalidAuthIPAttemptsPerMinute, 1, 100000),
	}
	h.respCache.now = h.currentTime
	for idx := range h.typingShards {
		h.typingShards[idx].lastSent = make(map[typingCoalesceKey]*typingCoalesceEntry, 8)
	}
	h.rateShards.init()
	h.publicRateShards.init()
	h.accountLoginRateShards.init()
	return h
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
		writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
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
	return h.withSecurityHeaders(h.withPanicRecovery(h.withGzip(mux)))
}

func (h *Handler) withPanicRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rw := recoveryResponseWriterPool.Get().(*recoveryResponseWriter)
		rw.w = w
		rw.wroteHeader = false
		rw.hasAuthedUser = false
		defer func() {
			rec := recover()
			wrote := rw.wroteHeader
			rw.w = nil
			rw.wroteHeader = false
			rw.hasAuthedUser = false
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
		headers := w.Header()
		headers["X-Content-Type-Options"] = headerValNoSniff
		headers["X-Frame-Options"] = headerValFrameDeny
		headers["Referrer-Policy"] = headerValReferrerNoReferrer
		headers["Content-Security-Policy"] = headerValCSPDefaultNone
		headers["Permissions-Policy"] = headerValPermissionsRestricted
		headers["Cross-Origin-Opener-Policy"] = headerValCOOPSameOrigin
		headers["Cross-Origin-Resource-Policy"] = headerValCORPSameOrigin
		if isHTTPSRequest(req, h.trustedProxies) {
			headers["Strict-Transport-Security"] = headerValHSTS
		}
		next.ServeHTTP(w, req)
	})
}

func (h *Handler) revokeUserActiveSessions(userID string) {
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
}

func (h *Handler) shouldPublishTyping(userID, friendshipID string, isTyping bool) (bool, time.Time) {
	now := h.currentTime()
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

func (h *Handler) effectiveCaseMsgIPLimit() int {
	if h != nil && h.caseMsgIPLimit > 0 {
		return h.caseMsgIPLimit
	}
	return caseMsgIPAttemptsPerMinute
}

func (h *Handler) effectiveInvalidAuthIPLimit() int {
	if h != nil && h.invalidAuthIPLimit > 0 {
		return h.invalidAuthIPLimit
	}
	return invalidAuthIPAttemptsPerMinute
}

func (h *Handler) checkInvalidAuthRateLimit(req *http.Request) (bool, int) {
	activeUntil := h.invalidAuthActiveUntil.Load()
	if activeUntil == 0 {
		return false, 0
	}
	now := h.currentTime()
	if now.UnixNano() > activeUntil {
		return false, 0
	}
	return h.publicRateShards.peekWindowAt(
		now,
		rateKey{scope: rateScopeAuthInvalidIP, key: h.rateLimitClientIP(req)},
		h.effectiveInvalidAuthIPLimit(),
		time.Minute,
	)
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

func (h *Handler) login(w http.ResponseWriter, req *http.Request) {
	ip := h.rateLimitClientIP(req)
	now := h.currentTime()
	if allowed, _ := h.publicRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginIP, key: ip}, h.effectiveLoginIPLimit(), time.Minute); !allowed {
		writeRateLimited(w, 60)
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
	if allowed, _ := h.publicRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginAccountIP, key: ip, subKey: normalizedUsername}, loginAccountAttemptsPerMinute, time.Minute); !allowed {
		writeRateLimited(w, 60)
		return
	}
	if allowed, _ := h.accountLoginRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginAccountGlobal, key: normalizedUsername}, loginAccountGlobalAttemptsPerMinute, time.Minute); !allowed {
		writeRateLimited(w, 60)
		return
	}

	user, token, err := h.store.LoginContext(req.Context(), in.Username, in.Password)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, authResponse{User: user, Token: token})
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
		user, ok = userPtrFromContext(req.Context())
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	bp := borrowJSONByteSlice()
	*bp = appendUserJSONLine(*bp, user)
	etag := computeWeakETag(*bp)
	writeUncachedJSONBytesWithETag(w, req, *bp, etag)
	releaseJSONByteSlice(bp)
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

func (h *Handler) allowAttempt(key rateKey, limit int) (bool, int) {
	return h.rateShards.allowWindowWithRetryAt(h.currentTime(), key, limit, time.Minute)
}

func (h *Handler) allowPublicAttempt(key rateKey, limit int) (bool, int) {
	return h.publicRateShards.allowWindowWithRetryAt(h.currentTime(), key, limit, time.Minute)
}

func (h *Handler) allowAttemptWindowKey(key rateKey, limit int, window time.Duration) (bool, int) {
	return h.rateShards.allowWindowWithRetryAt(h.currentTime(), key, limit, window)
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

func (h *Handler) allowAttemptWindowWithRetry(key string, limit int, window time.Duration) (bool, int) {
	return h.allowAttemptWindowWithRetryAt(h.currentTime(), key, limit, window)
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
	var h1 maphash.Hash
	var h2 maphash.Hash
	streaming := false
	n := 0
	inWord := false
	hasContent := false

	flush := func() {
		if n > 0 {
			if !streaming {
				h1.SetSeed(chatSpamHashSeed1)
				h2.SetSeed(chatSpamHashSeed2)
				streaming = true
			}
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

	for _, r := range raw {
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
	if !streaming {
		return chatSpamDigest{
			maphash.Bytes(chatSpamHashSeed1, buf[:n]),
			maphash.Bytes(chatSpamHashSeed2, buf[:n]),
		}, true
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

	nowNano := now.UnixNano()
	shard := &h.rateShards[rateLimiterShardIndex(scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	rec, exists := shard.recentMessages[scopeKey]
	if !exists {
		return digest, hasText, false, false, 0
	}
	if nowNano >= rec.expiresAtNano {
		delete(shard.recentMessages, scopeKey)
		if rec.heapIndex >= 0 && rec.heapIndex < len(shard.recentHeap) {
			shard.recentHeap.removeAt(rec.heapIndex)
		}
		return digest, hasText, false, false, 0
	}
	if cleanTurnID != "" && rec.turnID == cleanTurnID && rec.sessionID == cleanSessionID {
		return digest, hasText, true, false, 0
	}
	if !hasText || rec.digest != digest {
		return digest, hasText, false, false, 0
	}
	return digest, hasText, false, true, ceilSeconds(rec.expiresAtNano - nowNano)
}

func (h *Handler) recordChatMessageDigest(scopeKey string, digest chatSpamDigest, hasText bool, sessionID, turnID string, window time.Duration) {
	h.recordChatMessageDigestKey(rateKey{scope: rateScopeRaw, key: scopeKey}, digest, hasText, sessionID, turnID, window)
}

func (h *Handler) recordChatMessageDigestKey(scopeKey rateKey, digest chatSpamDigest, hasText bool, sessionID, turnID string, window time.Duration) {
	h.recordChatMessageDigestKeyAt(h.currentTime(), scopeKey, digest, hasText, sessionID, turnID, window)
}

func (h *Handler) recordChatMessageDigestKeyAt(now time.Time, scopeKey rateKey, digest chatSpamDigest, hasText bool, sessionID, turnID string, window time.Duration) {
	if !hasText || window <= 0 {
		return
	}
	nowNano := now.UnixNano()
	shard := &h.rateShards[rateLimiterShardIndex(scopeKey)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.recentMessages == nil {
		shard.recentMessages = make(map[rateKey]*recentChatMessage)
	}
	for len(shard.recentHeap) > 0 && nowNano >= shard.recentHeap[0].expiresAtNano {
		expired := shard.recentHeap.pop()
		delete(shard.recentMessages, expired.key)
	}

	cleanSessionID := strings.TrimSpace(sessionID)
	cleanTurnID := strings.TrimSpace(turnID)
	expiresAtNano := nowNano + int64(window)

	if existing, exists := shard.recentMessages[scopeKey]; exists {
		existing.digest = digest
		existing.sessionID = cleanSessionID
		existing.turnID = cleanTurnID
		existing.expiresAtNano = expiresAtNano
		shard.recentHeap.fix(existing.heapIndex)
		return
	}

	if len(shard.recentMessages) >= maxRateLimitBucketsPerShard && len(shard.recentHeap) > 0 {
		victim := shard.recentHeap[0]
		delete(shard.recentMessages, victim.key)
		victim.key = scopeKey
		victim.digest = digest
		victim.sessionID = cleanSessionID
		victim.turnID = cleanTurnID
		victim.expiresAtNano = expiresAtNano
		shard.recentMessages[scopeKey] = victim
		shard.recentHeap.fix(0)
		return
	}

	rec := &recentChatMessage{
		key:           scopeKey,
		digest:        digest,
		sessionID:     cleanSessionID,
		turnID:        cleanTurnID,
		expiresAtNano: expiresAtNano,
	}
	shard.recentMessages[scopeKey] = rec
	shard.recentHeap.push(rec)
}

func rateLimiterShardIndex(key rateKey) uint32 {
	var hasher maphash.Hash
	hasher.SetSeed(rateLimiterSeed)
	_ = hasher.WriteByte(byte(key.scope))
	_, _ = hasher.WriteString(key.key)
	_ = hasher.WriteByte(0)
	_, _ = hasher.WriteString(key.subKey)
	return uint32(hasher.Sum64()) & (rateLimiterShardCount - 1)
}

func (l *shardedRateLimiter) init() {
	for idx := range l {
		l[idx].attempts = make(map[rateKey]*rateBucket)
	}
}

func (l *shardedRateLimiter) stats() (int, int) {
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
	if limit <= 0 || window <= 0 {
		return false, 1
	}
	hotMin := hotPromotionThreshold(limit)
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
	for len(shard.coldHeap) > 0 && nowNano >= shard.coldHeap[0].expiresNano {
		expired := shard.coldHeap.pop()
		delete(shard.attempts, expired.key)
		recycled = expired
	}
	for len(shard.hotHeap) > 0 && nowNano >= shard.hotHeap[0].expiresNano {
		expired := shard.hotHeap.pop()
		delete(shard.attempts, expired.key)
		recycled = expired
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
				victim.hotMin = hotMin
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
			entry.hotMin = hotMin
			entry.inHotHeap = false
		} else {
			entry = &rateBucket{
				key:             key,
				currCount:       1,
				windowStartNano: nowNano,
				window:          window,
				expiresNano:     expNano,
				hotMin:          hotMin,
			}
		}
		shard.attempts[key] = entry
		shard.coldHeap.push(entry)
		return true, 0
	}

	entry.hotMin = hotMin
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
