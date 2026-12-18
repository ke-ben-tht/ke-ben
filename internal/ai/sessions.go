package ai

import (
	"context"
	"crypto/sha256"
	"math"
	"math/bits"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"keben/internal/safety"
)

const (
	DefaultMaxSessions        = 4096
	DefaultMaxSessionsPerUser = 8
	DefaultMaxHistoryBytes    = 32 << 20
	maxSessionReceipts        = 32

	sessionShardCount        = 64
	sessionShardMask         = sessionShardCount - 1
	inlineUserSessionCap     = 8
	inlineSessionHistoryCap  = 4
	inlineSessionReceiptCap  = 4
	defaultMaxCrisisReceipts = 1024
)

func shardIndexForUser(userID string) int {
	hash := uint32(2166136261)
	for idx := 0; idx < len(userID); idx++ {
		hash ^= uint32(userID[idx])
		hash *= 16777619
	}
	return int(hash & sessionShardMask)
}

type sessionKey struct {
	userID    string
	sessionID string
}

type userPromptCacheSnapshot struct {
	lastRawNickname   string
	sanitizedNickname string
	nickJSONBody      string
}

type userPromptCache struct {
	mu                sync.RWMutex
	snapshot          atomic.Pointer[userPromptCacheSnapshot]
	lastRawNickname   string
	sanitizedNickname string
	nickJSONBody      string
}

type turnReceiptEntry struct {
	turnID  string
	receipt turnReceipt
}

type Session struct {
	Turns              int
	History            []Message
	inlineHistory      [inlineSessionHistoryCap]Message
	historyBytes       int
	Flow               string
	RiskTenths         int
	LatentFlags        safety.LatentCrisisFlags
	LatentTTL          int
	SkillIdleTurns     int
	LastActiveAt       time.Time
	inlineReceipts     [inlineSessionReceiptCap]turnReceiptEntry
	inlineReceiptCount int
	receipts           map[string]turnReceipt
	receiptOrder       []string
	owner              *userState
	sessionID          string
	isActive           bool
	historyExposed     bool
	lruPrev            *Session
	lruNext            *Session
	inLRU              bool
	histPrev           *Session
	histNext           *Session
	inHistLRU          bool
	userPrev           *Session
	userNext           *Session
	inUserLRU          bool
}

func (sess *Session) getReceipt(turnID string) (turnReceipt, bool) {
	if sess.receipts != nil {
		receipt, ok := sess.receipts[turnID]
		return receipt, ok
	}
	for idx := 0; idx < sess.inlineReceiptCount; idx++ {
		if sess.inlineReceipts[idx].turnID == turnID {
			return sess.inlineReceipts[idx].receipt, true
		}
	}
	return turnReceipt{}, false
}

func (sess *Session) receiptCount() int {
	if sess.receipts != nil {
		return len(sess.receipts)
	}
	return sess.inlineReceiptCount
}

func (sess *Session) storeReceipt(turnID string, receipt turnReceipt) {
	if turnID == "" {
		return
	}
	if sess.receipts == nil {
		for idx := 0; idx < sess.inlineReceiptCount; idx++ {
			if sess.inlineReceipts[idx].turnID == turnID {
				sess.inlineReceipts[idx].receipt = receipt
				return
			}
		}
		if sess.inlineReceiptCount < inlineSessionReceiptCap {
			sess.inlineReceipts[sess.inlineReceiptCount] = turnReceiptEntry{
				turnID:  turnID,
				receipt: receipt,
			}
			sess.inlineReceiptCount++
			return
		}
		sess.receipts = make(map[string]turnReceipt, 8)
		sess.receiptOrder = make([]string, 0, 8)
		for idx := 0; idx < sess.inlineReceiptCount; idx++ {
			entry := sess.inlineReceipts[idx]
			sess.receipts[entry.turnID] = entry.receipt
			sess.receiptOrder = append(sess.receiptOrder, entry.turnID)
			sess.inlineReceipts[idx] = turnReceiptEntry{}
		}
		sess.inlineReceiptCount = 0
	}
	if _, exists := sess.receipts[turnID]; !exists {
		if len(sess.receipts) >= maxSessionReceipts && len(sess.receiptOrder) > 0 {
			evictedID := sess.receiptOrder[0]
			copy(sess.receiptOrder, sess.receiptOrder[1:])
			sess.receiptOrder = sess.receiptOrder[:len(sess.receiptOrder)-1]
			delete(sess.receipts, evictedID)
		}
		sess.receiptOrder = append(sess.receiptOrder, turnID)
	}
	sess.receipts[turnID] = receipt
}

type sessionSnapshot struct {
	Turns          int
	History        []Message
	Flow           string
	RiskTenths     int
	LatentFlags    safety.LatentCrisisFlags
	LatentTTL      int
	SkillIdleTurns int
	promptCache    *userPromptCache
}

type sessionGlobalLRU struct {
	head  *Session
	tail  *Session
	count int
}

func (l *sessionGlobalLRU) pushFront(sess *Session) {
	sess.lruPrev = nil
	sess.lruNext = l.head
	if l.head != nil {
		l.head.lruPrev = sess
	} else {
		l.tail = sess
	}
	l.head = sess
	sess.inLRU = true
	l.count++
}

func (l *sessionGlobalLRU) remove(sess *Session) {
	if !sess.inLRU {
		return
	}
	if sess.lruPrev != nil {
		sess.lruPrev.lruNext = sess.lruNext
	} else {
		l.head = sess.lruNext
	}
	if sess.lruNext != nil {
		sess.lruNext.lruPrev = sess.lruPrev
	} else {
		l.tail = sess.lruPrev
	}
	sess.lruPrev = nil
	sess.lruNext = nil
	sess.inLRU = false
	l.count--
}

func (l *sessionGlobalLRU) moveToFront(sess *Session) {
	if !sess.inLRU {
		l.pushFront(sess)
		return
	}
	if l.head == sess {
		return
	}
	l.remove(sess)
	l.pushFront(sess)
}

type sessionUserLRU struct {
	head  *Session
	tail  *Session
	count int
}

func (l *sessionUserLRU) pushFront(sess *Session) {
	sess.userPrev = nil
	sess.userNext = l.head
	if l.head != nil {
		l.head.userPrev = sess
	} else {
		l.tail = sess
	}
	l.head = sess
	sess.inUserLRU = true
	l.count++
}

func (l *sessionUserLRU) remove(sess *Session) {
	if !sess.inUserLRU {
		return
	}
	if sess.userPrev != nil {
		sess.userPrev.userNext = sess.userNext
	} else {
		l.head = sess.userNext
	}
	if sess.userNext != nil {
		sess.userNext.userPrev = sess.userPrev
	} else {
		l.tail = sess.userPrev
	}
	sess.userPrev = nil
	sess.userNext = nil
	sess.inUserLRU = false
	l.count--
}

func (l *sessionUserLRU) moveToFront(sess *Session) {
	if !sess.inUserLRU {
		l.pushFront(sess)
		return
	}
	if l.head == sess {
		return
	}
	l.remove(sess)
	l.pushFront(sess)
}

type sessionHistLRU struct {
	head  *Session
	tail  *Session
	count int
}

func (l *sessionHistLRU) pushFront(sess *Session) {
	sess.histPrev = nil
	sess.histNext = l.head
	if l.head != nil {
		l.head.histPrev = sess
	} else {
		l.tail = sess
	}
	l.head = sess
	sess.inHistLRU = true
	l.count++
}

func (l *sessionHistLRU) remove(sess *Session) {
	if !sess.inHistLRU {
		return
	}
	if sess.histPrev != nil {
		sess.histPrev.histNext = sess.histNext
	} else {
		l.head = sess.histNext
	}
	if sess.histNext != nil {
		sess.histNext.histPrev = sess.histPrev
	} else {
		l.tail = sess.histPrev
	}
	sess.histPrev = nil
	sess.histNext = nil
	sess.inHistLRU = false
	l.count--
}

func (l *sessionHistLRU) moveToFront(sess *Session) {
	if !sess.inHistLRU {
		l.pushFront(sess)
		return
	}
	if l.head == sess {
		return
	}
	l.remove(sess)
	l.pushFront(sess)
}

type userState struct {
	userID         string
	inlineSessions [inlineUserSessionCap]*Session
	inlineCount    int
	sessions       map[string]*Session
	lru            sessionUserLRU
	singleActive   *pendingTurn
	activeMap      map[string]*pendingTurn
	crisisHead     *crisisReceiptNode
	promptCache    *userPromptCache
}

func (user *userState) getSession(sessionID string) *Session {
	if user.sessions != nil {
		return user.sessions[sessionID]
	}
	for idx := 0; idx < user.inlineCount; idx++ {
		if user.inlineSessions[idx].sessionID == sessionID {
			return user.inlineSessions[idx]
		}
	}
	return nil
}

func (user *userState) putSession(sess *Session) {
	if user.sessions != nil {
		user.sessions[sess.sessionID] = sess
		return
	}
	for idx := 0; idx < user.inlineCount; idx++ {
		if user.inlineSessions[idx].sessionID == sess.sessionID {
			user.inlineSessions[idx] = sess
			return
		}
	}
	if user.inlineCount < inlineUserSessionCap {
		user.inlineSessions[user.inlineCount] = sess
		user.inlineCount++
		return
	}
	promoted := make(map[string]*Session, inlineUserSessionCap*2)
	for idx := 0; idx < user.inlineCount; idx++ {
		existing := user.inlineSessions[idx]
		promoted[existing.sessionID] = existing
		user.inlineSessions[idx] = nil
	}
	user.inlineCount = 0
	promoted[sess.sessionID] = sess
	user.sessions = promoted
}

func (user *userState) deleteSession(sessionID string) {
	if user.sessions != nil {
		delete(user.sessions, sessionID)
		return
	}
	for idx := 0; idx < user.inlineCount; idx++ {
		if user.inlineSessions[idx].sessionID == sessionID {
			lastIdx := user.inlineCount - 1
			user.inlineSessions[idx] = user.inlineSessions[lastIdx]
			user.inlineSessions[lastIdx] = nil
			user.inlineCount = lastIdx
			return
		}
	}
}

func (user *userState) sessionCount() int {
	if user.sessions != nil {
		return len(user.sessions)
	}
	return user.inlineCount
}

func (user *userState) clearSessions() {
	for idx := 0; idx < user.inlineCount; idx++ {
		user.inlineSessions[idx] = nil
	}
	user.inlineCount = 0
	user.sessions = nil
}

func (user *userState) isEmpty() bool {
	return user.sessionCount() == 0 && user.singleActive == nil && len(user.activeMap) == 0 && user.crisisHead == nil
}

func (user *userState) getActive(sessionID string) *pendingTurn {
	if user.activeMap != nil {
		return user.activeMap[sessionID]
	}
	if user.singleActive != nil && user.singleActive.sessionID == sessionID {
		return user.singleActive
	}
	return nil
}

func (user *userState) setActive(sessionID string, pending *pendingTurn) {
	if user.activeMap != nil {
		user.activeMap[sessionID] = pending
		return
	}
	if user.singleActive == nil || user.singleActive.sessionID == sessionID {
		user.singleActive = pending
		return
	}
	user.activeMap = make(map[string]*pendingTurn, 4)
	user.activeMap[user.singleActive.sessionID] = user.singleActive
	user.activeMap[sessionID] = pending
	user.singleActive = nil
}

func (user *userState) removeActive(sessionID string, pending *pendingTurn) bool {
	if user.activeMap != nil {
		if user.activeMap[sessionID] != pending {
			return false
		}
		delete(user.activeMap, sessionID)
		if len(user.activeMap) == 0 {
			user.activeMap = nil
		}
		return true
	}
	if user.singleActive != pending || pending.sessionID != sessionID {
		return false
	}
	user.singleActive = nil
	return true
}

type sessionTurnState struct {
	activeSkill    string
	riskTenths     int
	latentFlags    safety.LatentCrisisFlags
	latentTTL      int
	skillIdleTurns int
	promptCache    *userPromptCache
}

type turnRequestKey struct {
	id     string
	digest [sha256.Size]byte
}

type turnReceipt struct {
	digest   [sha256.Size]byte
	response TurnResponse
}

type crisisReceiptKey struct {
	sessionKey sessionKey
	turnID     string
}

type crisisReceiptNode struct {
	key       crisisReceiptKey
	owner     *userState
	seq       uint64
	digest    [sha256.Size]byte
	response  TurnResponse
	expiresAt time.Time
	fifoPrev  *crisisReceiptNode
	fifoNext  *crisisReceiptNode
	userPrev  *crisisReceiptNode
	userNext  *crisisReceiptNode
}

var interruptedCancelSentinel context.CancelCauseFunc = func(error) {}

type turnCancelState struct {
	err   error
	cause error
}

var (
	interruptedTurnCancelState = &turnCancelState{
		err:   context.Canceled,
		cause: ErrTurnInterrupted,
	}
	plainCanceledTurnState = &turnCancelState{
		err:   context.Canceled,
		cause: context.Canceled,
	}
)

type turnCancelContext struct {
	parent     context.Context
	cancelFn   context.CancelCauseFunc
	state      atomic.Pointer[turnCancelState]
	touched    atomic.Bool
	doneMu     sync.Mutex
	doneClosed bool
	done       chan struct{}
}

var turnCancelContextPool = sync.Pool{
	New: func() any {
		tc := &turnCancelContext{}
		tc.cancelFn = tc.cancelWithCause
		return tc
	},
}

func (tc *turnCancelContext) markTouched() {
	if !tc.touched.Load() {
		tc.touched.Store(true)
	}
}

func (tc *turnCancelContext) Deadline() (time.Time, bool) {
	if tc.parent == nil {
		return time.Time{}, false
	}
	tc.markTouched()
	return tc.parent.Deadline()
}

func (tc *turnCancelContext) Done() <-chan struct{} {
	tc.markTouched()
	tc.doneMu.Lock()
	ch := tc.done
	if ch == nil {
		ch = make(chan struct{})
		if tc.doneClosed {
			close(ch)
		}
		tc.done = ch
	}
	tc.doneMu.Unlock()
	return ch
}

func (tc *turnCancelContext) Err() error {
	if st := tc.state.Load(); st != nil {
		return st.err
	}
	if tc.parent != nil {
		return tc.parent.Err()
	}
	return nil
}

func (tc *turnCancelContext) Value(key any) any {
	if tc.parent == nil {
		return nil
	}
	tc.markTouched()
	return tc.parent.Value(key)
}

func (tc *turnCancelContext) cause() error {
	if st := tc.state.Load(); st != nil {
		return st.cause
	}
	if tc.parent != nil {
		return context.Cause(tc.parent)
	}
	return nil
}

func (tc *turnCancelContext) markCanceled(nextState *turnCancelState) {
	if !tc.state.CompareAndSwap(nil, nextState) {
		return
	}
	tc.doneMu.Lock()
	tc.doneClosed = true
	if tc.done != nil {
		close(tc.done)
	}
	tc.doneMu.Unlock()
}

func (tc *turnCancelContext) cancelWithCause(cause error) {
	nextState := &turnCancelState{
		err:   context.Canceled,
		cause: cause,
	}
	if cause == nil || cause == context.Canceled {
		nextState = plainCanceledTurnState
	} else if cause == ErrTurnInterrupted {
		nextState = interruptedTurnCancelState
	}
	tc.markCanceled(nextState)
}

func (tc *turnCancelContext) release(pending *pendingTurn) {
	wonDetach := pending.detachCancel()
	if wonDetach && tc.state.Load() == nil && !tc.touched.Load() {
		tc.parent = nil
		turnCancelContextPool.Put(tc)
	}
}

type turnGenerationContext struct {
	ctx        context.Context
	cancel     context.CancelCauseFunc
	pooled     *turnCancelContext
	usesStdlib bool
}

func acquireTurnGenerationContext(parent context.Context) turnGenerationContext {
	if parent != nil && parent.Done() != nil {
		genCtx, cancel := context.WithCancelCause(parent)
		return turnGenerationContext{
			ctx:        genCtx,
			cancel:     cancel,
			usesStdlib: true,
		}
	}
	tc := turnCancelContextPool.Get().(*turnCancelContext)
	tc.parent = parent
	tc.state.Store(nil)
	tc.touched.Store(false)
	tc.doneClosed = false
	tc.done = nil
	return turnGenerationContext{
		ctx:    tc,
		cancel: tc.cancelFn,
		pooled: tc,
	}
}

func (g *turnGenerationContext) active() bool {
	return g.ctx != nil
}

func (g *turnGenerationContext) cause() error {
	if g.usesStdlib {
		return context.Cause(g.ctx)
	}
	if g.pooled != nil {
		return g.pooled.cause()
	}
	return nil
}

func (g *turnGenerationContext) release(pending *pendingTurn) {
	if !g.active() {
		return
	}
	if g.usesStdlib {
		pending.detachCancel()
		g.cancel(nil)
		g.ctx = nil
		g.cancel = nil
		g.usesStdlib = false
		return
	}
	tc := g.pooled
	g.ctx = nil
	g.cancel = nil
	g.pooled = nil
	tc.release(pending)
}

type pendingTurn struct {
	request      turnRequestKey
	sessionID    string
	cancel       context.CancelCauseFunc
	cancelPtr    atomic.Pointer[context.CancelCauseFunc]
	done         chan struct{}
	interrupted  bool
	crisisReplay *TurnResponse
}

var pendingTurnPool = sync.Pool{
	New: func() any {
		return &pendingTurn{}
	},
}

func acquirePendingTurn(sessionID string, request turnRequestKey, cancel context.CancelCauseFunc) *pendingTurn {
	pending := pendingTurnPool.Get().(*pendingTurn)
	pending.request = request
	pending.sessionID = sessionID
	pending.cancel = cancel
	if cancel != nil {
		pending.cancelPtr.Store(&pending.cancel)
	} else {
		pending.cancelPtr.Store(nil)
	}
	pending.done = nil
	pending.interrupted = false
	pending.crisisReplay = nil
	return pending
}

func recyclePendingTurn(pending *pendingTurn) {
	pending.request = turnRequestKey{}
	pending.sessionID = ""
	pending.cancel = nil
	pending.cancelPtr.Store(nil)
	pending.done = nil
	pending.interrupted = false
	pending.crisisReplay = nil
	pendingTurnPool.Put(pending)
}

func (pending *pendingTurn) attachCancel(cancel context.CancelCauseFunc) bool {
	pending.cancel = cancel
	if !pending.cancelPtr.CompareAndSwap(nil, &pending.cancel) {
		pending.cancel = nil
		return false
	}
	return true
}

func (pending *pendingTurn) detachCancel() bool {
	prev := pending.cancelPtr.Swap(&interruptedCancelSentinel)
	return prev != &interruptedCancelSentinel
}

func (pending *pendingTurn) interrupt() {
	pending.interrupted = true
	if prev := pending.cancelPtr.Swap(&interruptedCancelSentinel); prev != nil && prev != &interruptedCancelSentinel {
		if cancelFn := *prev; cancelFn != nil {
			cancelFn(ErrTurnInterrupted)
		}
	}
}

type turnStart struct {
	prior     sessionSnapshot
	pending   *pendingTurn
	replay    TurnResponse
	hasReplay bool
	waitFor   *pendingTurn
	waitDone  <-chan struct{}
}

var sessionPool = sync.Pool{
	New: func() any {
		return &Session{}
	},
}

func recycleEvictedSession(sess *Session) {
	if sess == nil || sess.historyExposed {
		return
	}
	*sess = Session{}
	sessionPool.Put(sess)
}

type sessionShard struct {
	mu                 sync.Mutex
	users              map[string]*userState
	crisisReceipts     map[crisisReceiptKey]*crisisReceiptNode
	crisisHead         *crisisReceiptNode
	crisisTail         *crisisReceiptNode
	lru                sessionGlobalLRU
	histLRU            sessionHistLRU
	historyBytes       int
	nextPurge          time.Time
	oldestIdleNano     atomic.Int64
	oldestIdleHistNano atomic.Int64
	oldestCrisisSeq    atomic.Uint64
	oldestCrisisExp    atomic.Int64
	_                  [64]byte
}

type SessionStore struct {
	shards              [sessionShardCount]sessionShard
	evictMu             sync.Mutex
	crisisEvictMu       sync.Mutex
	ttl                 time.Duration
	maxSessions         int
	maxSessionsPerUser  int
	maxHistoryBytes     atomic.Int64
	totalSessions       atomic.Int64
	totalHistoryBytes   atomic.Int64
	totalCrisisReceipts atomic.Int64
	nextCrisisSeq       atomic.Uint64
	now                 func() time.Time
}

func NewSessionStore(ttl time.Duration, nowFn func() time.Time) *SessionStore {
	return NewSessionStoreWithLimits(ttl, nowFn, DefaultMaxSessions, DefaultMaxSessionsPerUser)
}

func NewSessionStoreWithLimits(ttl time.Duration, nowFn func() time.Time, maxSessions, maxSessionsPerUser int) *SessionStore {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	if maxSessions <= 0 {
		maxSessions = DefaultMaxSessions
	}
	if maxSessionsPerUser <= 0 {
		maxSessionsPerUser = DefaultMaxSessionsPerUser
	}
	store := &SessionStore{
		ttl:                ttl,
		maxSessions:        maxSessions,
		maxSessionsPerUser: maxSessionsPerUser,
		now:                nowFn,
	}
	for idx := range store.shards {
		store.shards[idx].oldestIdleNano.Store(math.MaxInt64)
		store.shards[idx].oldestIdleHistNano.Store(math.MaxInt64)
		store.shards[idx].oldestCrisisSeq.Store(math.MaxUint64)
		store.shards[idx].oldestCrisisExp.Store(math.MaxInt64)
	}
	store.maxHistoryBytes.Store(DefaultMaxHistoryBytes)
	return store
}

func syncSessionEvictSummaryLocked(shard *sessionShard) {
	idleNano := int64(math.MaxInt64)
	for sess := shard.lru.tail; sess != nil; sess = sess.lruPrev {
		if !sess.isActive {
			idleNano = sess.LastActiveAt.UnixNano()
			break
		}
	}
	idleHistNano := int64(math.MaxInt64)
	for sess := shard.histLRU.tail; sess != nil; sess = sess.histPrev {
		if !sess.isActive {
			idleHistNano = sess.LastActiveAt.UnixNano()
			break
		}
	}
	if shard.oldestIdleNano.Load() != idleNano {
		shard.oldestIdleNano.Store(idleNano)
	}
	if shard.oldestIdleHistNano.Load() != idleHistNano {
		shard.oldestIdleHistNano.Store(idleHistNano)
	}
}

func clampSessionLastActiveLocked(shard *sessionShard, now time.Time) time.Time {
	if shard.lru.head != nil && now.Before(shard.lru.head.LastActiveAt) {
		return shard.lru.head.LastActiveAt
	}
	return now
}

func clampCrisisExpiresAtLocked(shard *sessionShard, expiresAt time.Time) time.Time {
	if shard.crisisTail != nil && expiresAt.Before(shard.crisisTail.expiresAt) {
		return shard.crisisTail.expiresAt
	}
	return expiresAt
}

func syncCrisisSummaryLocked(shard *sessionShard) {
	seq := uint64(math.MaxUint64)
	expNano := int64(math.MaxInt64)
	if shard.crisisHead != nil {
		seq = shard.crisisHead.seq
		expNano = shard.crisisHead.expiresAt.UnixNano()
	}
	if shard.oldestCrisisSeq.Load() != seq {
		shard.oldestCrisisSeq.Store(seq)
	}
	if shard.oldestCrisisExp.Load() != expNano {
		shard.oldestCrisisExp.Store(expNano)
	}
}

func (ss *SessionStore) setMaxHistoryBytes(limit int) {
	ss.maxHistoryBytes.Store(int64(limit))
}

func (ss *SessionStore) maxHistoryByteLimit() int {
	return int(ss.maxHistoryBytes.Load())
}

func (ss *SessionStore) historyByteCount() int {
	return int(ss.totalHistoryBytes.Load())
}

func (ss *SessionStore) shardFor(userID string) *sessionShard {
	return &ss.shards[shardIndexForUser(userID)]
}

var userStatePool = sync.Pool{
	New: func() any {
		return &userState{}
	},
}

func (ss *SessionStore) getOrCreateUserLocked(shard *sessionShard, userID string) *userState {
	if shard.users == nil {
		shard.users = make(map[string]*userState, 8)
	}
	user := shard.users[userID]
	if user == nil {
		user = userStatePool.Get().(*userState)
		user.userID = userID
		shard.users[userID] = user
	}
	return user
}

func (ss *SessionStore) pruneUserIfEmptyLocked(shard *sessionShard, user *userState) {
	if user != nil && user.isEmpty() && shard.users[user.userID] == user {
		delete(shard.users, user.userID)
		*user = userState{}
		userStatePool.Put(user)
	}
}

func (ss *SessionStore) insertCrisisReceiptLocked(shard *sessionShard, user *userState, node *crisisReceiptNode) {
	if shard.crisisReceipts == nil {
		shard.crisisReceipts = make(map[crisisReceiptKey]*crisisReceiptNode, 8)
	}
	shard.crisisReceipts[node.key] = node
	node.owner = user
	node.fifoPrev = shard.crisisTail
	node.fifoNext = nil
	if shard.crisisTail != nil {
		shard.crisisTail.fifoNext = node
	} else {
		shard.crisisHead = node
	}
	shard.crisisTail = node

	node.userPrev = nil
	node.userNext = user.crisisHead
	if user.crisisHead != nil {
		user.crisisHead.userPrev = node
	}
	user.crisisHead = node
	ss.totalCrisisReceipts.Add(1)
	syncCrisisSummaryLocked(shard)
}

func (ss *SessionStore) deleteCrisisReceiptNoSyncLocked(shard *sessionShard, node *crisisReceiptNode) {
	delete(shard.crisisReceipts, node.key)
	if node.fifoPrev != nil {
		node.fifoPrev.fifoNext = node.fifoNext
	} else {
		shard.crisisHead = node.fifoNext
	}
	if node.fifoNext != nil {
		node.fifoNext.fifoPrev = node.fifoPrev
	} else {
		shard.crisisTail = node.fifoPrev
	}
	node.fifoPrev = nil
	node.fifoNext = nil
	ss.totalCrisisReceipts.Add(-1)

	user := node.owner
	if user != nil {
		if node.userPrev != nil {
			node.userPrev.userNext = node.userNext
		} else {
			user.crisisHead = node.userNext
		}
		if node.userNext != nil {
			node.userNext.userPrev = node.userPrev
		}
		node.userPrev = nil
		node.userNext = nil
		node.owner = nil
		ss.pruneUserIfEmptyLocked(shard, user)
	}
}

func (ss *SessionStore) deleteCrisisReceiptLocked(shard *sessionShard, node *crisisReceiptNode) {
	ss.deleteCrisisReceiptNoSyncLocked(shard, node)
	syncCrisisSummaryLocked(shard)
}

func (ss *SessionStore) purgeExpiredLocked(shard *sessionShard, now time.Time) {
	if !shard.nextPurge.IsZero() && now.Before(shard.nextPurge) {
		return
	}
	ss.removeExpiredLocked(shard, now)
	shard.nextPurge = now.Add(max(ss.ttl/2, time.Second))
}

func (ss *SessionStore) removeExpiredLocked(shard *sessionShard, now time.Time) {
	removedSessions := false
	for sess := shard.lru.tail; sess != nil; {
		prev := sess.lruPrev
		if now.Before(sess.LastActiveAt.Add(ss.ttl)) {
			break
		}
		if !sess.isActive {
			ss.deleteSessionNodeNoSyncLocked(shard, sess, true)
			removedSessions = true
		}
		sess = prev
	}
	if removedSessions {
		syncSessionEvictSummaryLocked(shard)
	}
	removedReceipts := false
	for node := shard.crisisHead; node != nil; {
		if now.Before(node.expiresAt) {
			break
		}
		next := node.fifoNext
		ss.deleteCrisisReceiptNoSyncLocked(shard, node)
		removedReceipts = true
		node = next
	}
	if removedReceipts {
		syncCrisisSummaryLocked(shard)
	}
}

func (ss *SessionStore) deleteSessionNodeNoSyncLocked(shard *sessionShard, sess *Session, pruneOwner bool) {
	if sess.historyBytes != 0 {
		shard.historyBytes -= sess.historyBytes
		ss.totalHistoryBytes.Add(-int64(sess.historyBytes))
		sess.historyBytes = 0
	}
	shard.histLRU.remove(sess)
	wasInGlobal := sess.inLRU
	user := sess.owner
	if user != nil {
		user.deleteSession(sess.sessionID)
		user.lru.remove(sess)
	}
	shard.lru.remove(sess)
	if wasInGlobal {
		ss.totalSessions.Add(-1)
	}
	if pruneOwner {
		ss.pruneUserIfEmptyLocked(shard, user)
	}
}

func (ss *SessionStore) deleteSessionNodeLocked(shard *sessionShard, sess *Session, pruneOwner bool) {
	ss.deleteSessionNodeNoSyncLocked(shard, sess, pruneOwner)
	syncSessionEvictSummaryLocked(shard)
}

func matchesSessionKey(sess *Session, key sessionKey) bool {
	return sess.sessionID == key.sessionID && sess.owner != nil && sess.owner.userID == key.userID
}

func (ss *SessionStore) findOldestIdleShardSessionLocked(shard *sessionShard, excludeKey sessionKey, requireHistory bool) *Session {
	if requireHistory {
		for sess := shard.histLRU.tail; sess != nil; sess = sess.histPrev {
			if !sess.isActive && !matchesSessionKey(sess, excludeKey) {
				return sess
			}
		}
		return nil
	}
	for sess := shard.lru.tail; sess != nil; sess = sess.lruPrev {
		if !sess.isActive && !matchesSessionKey(sess, excludeKey) {
			return sess
		}
	}
	return nil
}

func (ss *SessionStore) evictOldestIdleUserLocked(shard *sessionShard, user *userState) *Session {
	for sess := user.lru.tail; sess != nil; sess = sess.userPrev {
		if !sess.isActive {
			ss.deleteSessionNodeLocked(shard, sess, false)
			return sess
		}
	}
	return nil
}

func (ss *SessionStore) evictGlobalSessions(excludeKey sessionKey, maxSessions int, maxHistoryBytes int64) {
	ss.evictMu.Lock()
	defer ss.evictMu.Unlock()

	now := ss.now().UTC()
	expireCutoffNano := now.Add(-ss.ttl).UnixNano()
	excludeShardIdx := shardIndexForUser(excludeKey.userID)
	var skipMask uint64
	hasExcludeOverride := false
	excludeOverrideNano := int64(0)
	lastRequireHistory := false
	var evictedBuf [8]*Session

	for {
		overSessions := maxSessions > 0 && ss.totalSessions.Load() > int64(maxSessions)
		overHistory := maxHistoryBytes > 0 && ss.totalHistoryBytes.Load() > maxHistoryBytes
		if !overSessions && !overHistory {
			return
		}
		requireHistory := !overSessions
		if requireHistory != lastRequireHistory {
			skipMask = 0
			hasExcludeOverride = false
			lastRequireHistory = requireHistory
		}

		bestShard := -1
		bestNano := int64(math.MaxInt64)
		secondBestNano := int64(math.MaxInt64)
		var expiredMask uint64
		for shardIdx := range sessionShardCount {
			shard := &ss.shards[shardIdx]
			idleNano := shard.oldestIdleNano.Load()
			if idleNano <= expireCutoffNano {
				expiredMask |= uint64(1) << uint(shardIdx)
			}
			if skipMask&(uint64(1)<<uint(shardIdx)) != 0 {
				continue
			}
			candNano := idleNano
			if requireHistory {
				candNano = shard.oldestIdleHistNano.Load()
			}
			if shardIdx == excludeShardIdx && hasExcludeOverride && candNano < excludeOverrideNano {
				candNano = excludeOverrideNano
			}
			if candNano < bestNano {
				secondBestNano = bestNano
				bestNano = candNano
				bestShard = shardIdx
			} else if candNano < secondBestNano {
				secondBestNano = candNano
			}
		}
		if expiredMask != 0 {
			purgedAny := false
			for mask := expiredMask; mask != 0; mask &= mask - 1 {
				shardIdx := bits.TrailingZeros64(mask)
				shard := &ss.shards[shardIdx]
				shard.mu.Lock()
				before := shard.lru.count
				ss.removeExpiredLocked(shard, now)
				if shard.lru.count < before {
					purgedAny = true
				}
				shard.mu.Unlock()
			}
			if purgedAny {
				skipMask = 0
				hasExcludeOverride = false
				continue
			}
		}
		if bestShard < 0 {
			return
		}

		shard := &ss.shards[bestShard]
		evicted := evictedBuf[:0]
		noCandidate := false
		var nextExcludeOverride int64
		setExcludeOverride := false

		shard.mu.Lock()
		ss.removeExpiredLocked(shard, now)
		for {
			overSessions = maxSessions > 0 && ss.totalSessions.Load() > int64(maxSessions)
			overHistory = maxHistoryBytes > 0 && ss.totalHistoryBytes.Load() > maxHistoryBytes
			if !overSessions && !overHistory {
				break
			}
			reqHist := !overSessions
			if reqHist != requireHistory {
				break
			}
			victim := ss.findOldestIdleShardSessionLocked(shard, excludeKey, reqHist)
			if victim == nil {
				if len(evicted) == 0 {
					noCandidate = true
				}
				break
			}
			victimNano := victim.LastActiveAt.UnixNano()
			if victimNano > secondBestNano {
				if len(evicted) == 0 && bestShard == excludeShardIdx {
					setExcludeOverride = true
					nextExcludeOverride = victimNano
				}
				break
			}
			ss.deleteSessionNodeNoSyncLocked(shard, victim, true)
			evicted = append(evicted, victim)
		}
		if len(evicted) > 0 {
			syncSessionEvictSummaryLocked(shard)
		}
		shard.mu.Unlock()

		for idx, victim := range evicted {
			recycleEvictedSession(victim)
			evicted[idx] = nil
		}
		if len(evicted) > 0 {
			skipMask = 0
			hasExcludeOverride = false
			continue
		}
		if setExcludeOverride {
			hasExcludeOverride = true
			excludeOverrideNano = nextExcludeOverride
			continue
		}
		if noCandidate {
			skipMask |= uint64(1) << uint(bestShard)
			if skipMask == ^uint64(0) {
				return
			}
		}
	}
}

func (ss *SessionStore) evictCrisisReceiptsOverflow(maxReceipts int) {
	ss.crisisEvictMu.Lock()
	defer ss.crisisEvictMu.Unlock()

	now := ss.now().UTC()
	nowNano := now.UnixNano()
	for ss.totalCrisisReceipts.Load() > int64(maxReceipts) {
		bestShard := -1
		bestSeq := uint64(math.MaxUint64)
		secondBestSeq := uint64(math.MaxUint64)
		var expiredMask uint64
		for shardIdx := range sessionShardCount {
			shard := &ss.shards[shardIdx]
			expNano := shard.oldestCrisisExp.Load()
			if expNano <= nowNano {
				expiredMask |= uint64(1) << uint(shardIdx)
			}
			seq := shard.oldestCrisisSeq.Load()
			if seq < bestSeq {
				secondBestSeq = bestSeq
				bestSeq = seq
				bestShard = shardIdx
			} else if seq < secondBestSeq {
				secondBestSeq = seq
			}
		}
		if expiredMask != 0 {
			purgedAny := false
			for mask := expiredMask; mask != 0; mask &= mask - 1 {
				shardIdx := bits.TrailingZeros64(mask)
				shard := &ss.shards[shardIdx]
				shard.mu.Lock()
				removedInShard := false
				for node := shard.crisisHead; node != nil; {
					if now.Before(node.expiresAt) {
						break
					}
					next := node.fifoNext
					ss.deleteCrisisReceiptNoSyncLocked(shard, node)
					removedInShard = true
					node = next
				}
				if removedInShard {
					syncCrisisSummaryLocked(shard)
					purgedAny = true
				}
				shard.mu.Unlock()
			}
			if purgedAny {
				continue
			}
		}
		if bestShard < 0 || ss.totalCrisisReceipts.Load() <= int64(maxReceipts) {
			return
		}
		shard := &ss.shards[bestShard]
		shard.mu.Lock()
		removedInShard := false
		for ss.totalCrisisReceipts.Load() > int64(maxReceipts) && shard.crisisHead != nil && shard.crisisHead.seq <= secondBestSeq {
			ss.deleteCrisisReceiptNoSyncLocked(shard, shard.crisisHead)
			removedInShard = true
		}
		if removedInShard {
			syncCrisisSummaryLocked(shard)
		}
		shard.mu.Unlock()
	}
}

func (ss *SessionStore) beginTurn(ctx context.Context, key sessionKey, request turnRequestKey, cancel context.CancelCauseFunc) (turnStart, error) {
	for ctx.Err() == nil {
		start, err := ss.reserveTurn(key, request, cancel)
		if err != nil || start.waitFor == nil {
			return start, err
		}
		select {
		case <-start.waitDone:
			if start.waitFor.crisisReplay != nil && request.id != "" && request.id == start.waitFor.request.id {
				if request.digest != start.waitFor.request.digest {
					return turnStart{}, ErrTurnIDConflict
				}
				return turnStart{replay: *start.waitFor.crisisReplay, hasReplay: true}, nil
			}
			if start.waitFor.interrupted {
				return turnStart{}, ErrTurnInterrupted
			}
		case <-ctx.Done():
			return turnStart{}, ctx.Err()
		}
	}
	return turnStart{}, ctx.Err()
}

func (ss *SessionStore) reserveTurn(key sessionKey, request turnRequestKey, cancel context.CancelCauseFunc) (turnStart, error) {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	now := ss.now().UTC()

	ss.purgeExpiredLocked(shard, now)

	user := shard.users[key.userID]
	var sess *Session
	var active *pendingTurn
	if user != nil {
		sess = user.getSession(key.sessionID)
		active = user.getActive(key.sessionID)
		if sess != nil && active == nil && !now.Before(sess.LastActiveAt.Add(ss.ttl)) {
			ss.deleteSessionNodeLocked(shard, sess, false)
			sess = nil
		}
	}

	if request.id != "" && len(shard.crisisReceipts) > 0 {
		receiptKey := crisisReceiptKey{sessionKey: key, turnID: request.id}
		if node, ok := shard.crisisReceipts[receiptKey]; ok {
			if now.Before(node.expiresAt) {
				if node.digest != request.digest {
					return turnStart{}, ErrTurnIDConflict
				}
				return turnStart{replay: node.response, hasReplay: true}, nil
			}
			ss.deleteCrisisReceiptLocked(shard, node)
			user = shard.users[key.userID]
		}
	}
	if sess != nil && request.id != "" {
		if receipt, ok := sess.getReceipt(request.id); ok {
			if receipt.digest != request.digest {
				return turnStart{}, ErrTurnIDConflict
			}
			return turnStart{replay: receipt.response, hasReplay: true}, nil
		}
	}
	if active != nil {
		if request.id == "" || active.request.id == request.id {
			if request.id != "" && active.request.digest != request.digest {
				return turnStart{}, ErrTurnIDConflict
			}
			if active.done == nil {
				active.done = make(chan struct{})
			}
			return turnStart{waitFor: active, waitDone: active.done}, nil
		}
		return turnStart{}, ErrTurnInProgress
	}

	if user == nil {
		user = ss.getOrCreateUserLocked(shard, key.userID)
	}
	pending := acquirePendingTurn(key.sessionID, request, cancel)
	user.setActive(key.sessionID, pending)

	start := turnStart{pending: pending}
	start.prior.promptCache = user.promptCache
	if sess != nil {
		sess.isActive = true
		syncSessionEvictSummaryLocked(shard)
		var historyView []Message
		if histLen := len(sess.History); histLen > 0 {
			sess.historyExposed = true
			historyView = sess.History[:histLen:histLen]
		}
		start.prior.Turns = sess.Turns
		start.prior.History = historyView
		start.prior.Flow = sess.Flow
		start.prior.RiskTenths = sess.RiskTenths
		start.prior.LatentFlags = sess.LatentFlags
		start.prior.LatentTTL = sess.LatentTTL
		start.prior.SkillIdleTurns = sess.SkillIdleTurns
	}
	return start, nil
}

func (ss *SessionStore) recordTurn(key sessionKey, pending *pendingTurn, response TurnResponse, userMessage, activeSkill string) bool {
	return ss.recordTurnState(key, pending, response, userMessage, sessionTurnState{
		activeSkill: activeSkill,
	})
}

func (ss *SessionStore) recordTurnState(
	key sessionKey,
	pending *pendingTurn,
	response TurnResponse,
	userMessage string,
	state sessionTurnState,
) bool {
	return ss.recordTurnStateInternal(key, pending, response, userMessage, state, false)
}

func (ss *SessionStore) recordTurnStateAndRelease(
	key sessionKey,
	pending *pendingTurn,
	response TurnResponse,
	userMessage string,
	state sessionTurnState,
) bool {
	return ss.recordTurnStateInternal(key, pending, response, userMessage, state, true)
}

func (ss *SessionStore) recordTurnStateInternal(
	key sessionKey,
	pending *pendingTurn,
	response TurnResponse,
	userMessage string,
	state sessionTurnState,
	release bool,
) bool {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	now := ss.now().UTC()

	user := shard.users[key.userID]
	if user == nil || user.getActive(key.sessionID) != pending {
		shard.mu.Unlock()
		return false
	}

	sess := user.getSession(key.sessionID)
	var lastActive time.Time
	if sess == nil {
		ss.purgeExpiredLocked(shard, now)
		atUserCap := ss.maxSessionsPerUser > 0 && key.userID != "" && user.lru.count >= ss.maxSessionsPerUser
		atGlobalCap := ss.maxSessions > 0 && ss.totalSessions.Load() >= int64(ss.maxSessions)
		if atUserCap || atGlobalCap {
			ss.removeExpiredLocked(shard, now)
		}
		var recycled *Session
		for ss.maxSessionsPerUser > 0 && key.userID != "" && user.lru.count >= ss.maxSessionsPerUser {
			evicted := ss.evictOldestIdleUserLocked(shard, user)
			if evicted == nil {
				break
			}
			if !evicted.historyExposed {
				recycled = evicted
			}
		}
		lastActive = clampSessionLastActiveLocked(shard, now)
		if recycled != nil {
			*recycled = Session{
				owner:     user,
				sessionID: key.sessionID,
				isActive:  true,
			}
			recycled.History = recycled.inlineHistory[:0]
			sess = recycled
		} else {
			pooled := sessionPool.Get().(*Session)
			*pooled = Session{
				owner:     user,
				sessionID: key.sessionID,
				isActive:  true,
			}
			pooled.History = pooled.inlineHistory[:0]
			sess = pooled
		}
		user.putSession(sess)
		shard.lru.pushFront(sess)
		user.lru.pushFront(sess)
		ss.totalSessions.Add(1)
	} else {
		lastActive = clampSessionLastActiveLocked(shard, now)
		shard.lru.moveToFront(sess)
		user.lru.moveToFront(sess)
	}

	sess.Turns = response.Turn
	sess.RiskTenths = state.riskTenths
	sess.LatentFlags = state.latentFlags
	sess.LatentTTL = state.latentTTL
	sess.SkillIdleTurns = state.skillIdleTurns
	if state.activeSkill != "" {
		sess.Flow = state.activeSkill
	} else if response.Flow != "" && response.Flow != FlowAuto {
		sess.Flow = response.Flow
	}
	if state.promptCache != nil && user.promptCache == nil {
		user.promptCache = state.promptCache
	}
	sess.LastActiveAt = lastActive
	maxHistBytes := ss.maxHistoryBytes.Load()
	if userMessage != "" {
		addedBytes := len(userMessage) + len(response.Reply)
		sess.History = append(sess.History,
			Message{Role: RoleUser, Text: userMessage},
			Message{Role: RoleModel, Text: response.Reply},
		)
		sess.historyBytes += addedBytes
		shard.historyBytes += addedBytes
		ss.totalHistoryBytes.Add(int64(addedBytes))
		if maxHistBytes > 0 {
			maxSessionHistBytes := int(min(maxHistBytes/4, 256<<10))
			if sess.historyBytes > maxSessionHistBytes && len(sess.History) > 2 {
				dropPairs := 0
				droppedBytes := 0
				for len(sess.History)-dropPairs*2 > 2 && sess.historyBytes-droppedBytes > maxSessionHistBytes {
					pairIdx := dropPairs * 2
					droppedBytes += len(sess.History[pairIdx].Text) + len(sess.History[pairIdx+1].Text)
					dropPairs++
				}
				if dropPairs > 0 {
					remaining := sess.History[dropPairs*2:]
					compacted := make([]Message, len(remaining))
					copy(compacted, remaining)
					sess.History = compacted
					sess.historyBytes -= droppedBytes
					shard.historyBytes -= droppedBytes
					ss.totalHistoryBytes.Add(-int64(droppedBytes))
				}
			}
		}
	}
	if sess.historyBytes > 0 {
		shard.histLRU.moveToFront(sess)
	} else if sess.inHistLRU {
		shard.histLRU.remove(sess)
	}
	if pending.request.id != "" {
		sess.storeReceipt(pending.request.id, turnReceipt{digest: pending.request.digest, response: response})
	}
	if release {
		user.removeActive(key.sessionID, pending)
		sess.isActive = false
		if pending.done != nil {
			close(pending.done)
		} else {
			recyclePendingTurn(pending)
		}
	}

	syncSessionEvictSummaryLocked(shard)
	needGlobalEvict := (ss.maxSessions > 0 && ss.totalSessions.Load() > int64(ss.maxSessions)) ||
		(maxHistBytes > 0 && ss.totalHistoryBytes.Load() > maxHistBytes)
	shard.mu.Unlock()

	if needGlobalEvict {
		ss.evictGlobalSessions(key, ss.maxSessions, maxHistBytes)
	}
	return true
}

func (ss *SessionStore) updateLatentState(key sessionKey, pending *pendingTurn, response TurnResponse, latentFlags safety.LatentCrisisFlags, latentTTL int) bool {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	now := ss.now().UTC()
	return ss.updateLatentStateLocked(shard, key, pending, response, latentFlags, latentTTL, now, false)
}

func (ss *SessionStore) updateLatentStateAndRelease(key sessionKey, pending *pendingTurn, response TurnResponse, latentFlags safety.LatentCrisisFlags, latentTTL int) bool {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	now := ss.now().UTC()
	return ss.updateLatentStateLocked(shard, key, pending, response, latentFlags, latentTTL, now, true)
}

func (ss *SessionStore) updateLatentStateLocked(shard *sessionShard, key sessionKey, pending *pendingTurn, response TurnResponse, latentFlags safety.LatentCrisisFlags, latentTTL int, now time.Time, release bool) bool {
	user := shard.users[key.userID]
	if user == nil || user.getActive(key.sessionID) != pending {
		return false
	}
	sess := user.getSession(key.sessionID)
	if sess != nil {
		lastActive := clampSessionLastActiveLocked(shard, now)
		sess.LatentFlags = latentFlags
		sess.LatentTTL = latentTTL
		sess.LastActiveAt = lastActive
		if pending.request.id != "" {
			sess.storeReceipt(pending.request.id, turnReceipt{digest: pending.request.digest, response: response})
		}
		shard.lru.moveToFront(sess)
		user.lru.moveToFront(sess)
		if sess.historyBytes > 0 {
			shard.histLRU.moveToFront(sess)
		}
	}
	if release {
		user.removeActive(key.sessionID, pending)
		if sess != nil {
			sess.isActive = false
		}
		if pending.done != nil {
			close(pending.done)
		} else {
			recyclePendingTurn(pending)
		}
		ss.pruneUserIfEmptyLocked(shard, user)
	}
	if sess != nil {
		syncSessionEvictSummaryLocked(shard)
	}
	return true
}

func (ss *SessionStore) releaseTurn(key sessionKey, pending *pendingTurn) {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[key.userID]
	if user == nil || !user.removeActive(key.sessionID, pending) {
		return
	}
	if sess := user.getSession(key.sessionID); sess != nil {
		sess.isActive = false
		syncSessionEvictSummaryLocked(shard)
	}
	if pending.done != nil {
		close(pending.done)
	} else {
		recyclePendingTurn(pending)
	}
	ss.pruneUserIfEmptyLocked(shard, user)
}

func (ss *SessionStore) recordCrisisReceiptLocked(shard *sessionShard, key sessionKey, request turnRequestKey, response TurnResponse, now time.Time) {
	if request.id == "" {
		return
	}
	receiptTTL := min(ss.ttl, 5*time.Minute)
	if receiptTTL <= 0 {
		receiptTTL = 5 * time.Minute
	}
	receiptKey := crisisReceiptKey{sessionKey: key, turnID: request.id}
	if existing, ok := shard.crisisReceipts[receiptKey]; ok {
		ss.deleteCrisisReceiptLocked(shard, existing)
	}
	expiresAt := clampCrisisExpiresAtLocked(shard, now.Add(receiptTTL))
	user := ss.getOrCreateUserLocked(shard, key.userID)
	ss.insertCrisisReceiptLocked(shard, user, &crisisReceiptNode{
		key:       receiptKey,
		seq:       ss.nextCrisisSeq.Add(1),
		digest:    request.digest,
		response:  response,
		expiresAt: expiresAt,
	})
}

func (ss *SessionStore) completeCrisisTurn(key sessionKey, pending *pendingTurn, response TurnResponse) {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	now := ss.now().UTC()
	ss.purgeExpiredLocked(shard, now)
	user := shard.users[key.userID]
	if user != nil {
		if sess := user.getSession(key.sessionID); sess != nil {
			ss.deleteSessionNodeLocked(shard, sess, false)
		}
	}
	recordedReceipt := false
	if pending != nil && user != nil && user.removeActive(key.sessionID, pending) {
		pending.interrupt()
		if pending.request.id != "" {
			ss.recordCrisisReceiptLocked(shard, key, pending.request, response, now)
			recordedReceipt = true
		}
		if pending.done != nil {
			respCopy := response
			pending.crisisReplay = &respCopy
			close(pending.done)
		} else {
			recyclePendingTurn(pending)
		}
	}
	user = shard.users[key.userID]
	ss.pruneUserIfEmptyLocked(shard, user)
	maxReceipts := max(ss.maxSessions, defaultMaxCrisisReceipts)
	needReceiptEvict := recordedReceipt && ss.totalCrisisReceipts.Load() > int64(maxReceipts)
	shard.mu.Unlock()

	if needReceiptEvict {
		ss.evictCrisisReceiptsOverflow(maxReceipts)
	}
}

func (ss *SessionStore) clearForCrisis(key sessionKey) {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	now := ss.now().UTC()
	ss.purgeExpiredLocked(shard, now)
	user := shard.users[key.userID]
	if user == nil {
		return
	}
	if pending := user.getActive(key.sessionID); pending != nil {
		user.removeActive(key.sessionID, pending)
		pending.interrupt()
		if pending.done != nil {
			close(pending.done)
		}
	}
	if sess := user.getSession(key.sessionID); sess != nil {
		ss.deleteSessionNodeLocked(shard, sess, false)
	}
	ss.pruneUserIfEmptyLocked(shard, user)
}

func (ss *SessionStore) ClearUser(userID string) {
	cleanUserID := strings.TrimSpace(userID)
	if ss == nil || cleanUserID == "" {
		return
	}
	shard := ss.shardFor(cleanUserID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[cleanUserID]
	if user == nil {
		return
	}
	if user.singleActive != nil {
		pending := user.singleActive
		user.singleActive = nil
		pending.interrupt()
		if pending.done != nil {
			close(pending.done)
		}
	}
	if user.activeMap != nil {
		for _, pending := range user.activeMap {
			pending.interrupt()
			if pending.done != nil {
				close(pending.done)
			}
		}
		user.activeMap = nil
	}
	removedReceipts := int64(0)
	for node := user.crisisHead; node != nil; {
		next := node.userNext
		delete(shard.crisisReceipts, node.key)
		if node.fifoPrev != nil {
			node.fifoPrev.fifoNext = node.fifoNext
		} else {
			shard.crisisHead = node.fifoNext
		}
		if node.fifoNext != nil {
			node.fifoNext.fifoPrev = node.fifoPrev
		} else {
			shard.crisisTail = node.fifoPrev
		}
		node.fifoPrev = nil
		node.fifoNext = nil
		node.userPrev = nil
		node.userNext = nil
		node.owner = nil
		removedReceipts++
		node = next
	}
	if removedReceipts != 0 {
		ss.totalCrisisReceipts.Add(-removedReceipts)
		syncCrisisSummaryLocked(shard)
	}
	user.crisisHead = nil
	removedSessions := int64(0)
	removedHistoryBytes := int64(0)
	for sess := user.lru.head; sess != nil; {
		next := sess.userNext
		shard.historyBytes -= sess.historyBytes
		removedHistoryBytes += int64(sess.historyBytes)
		sess.historyBytes = 0
		shard.histLRU.remove(sess)
		if sess.inLRU {
			shard.lru.remove(sess)
			removedSessions++
		}
		sess.userPrev = nil
		sess.userNext = nil
		sess.inUserLRU = false
		sess.owner = nil
		sess = next
	}
	if removedHistoryBytes != 0 {
		ss.totalHistoryBytes.Add(-removedHistoryBytes)
	}
	if removedSessions != 0 {
		ss.totalSessions.Add(-removedSessions)
		syncSessionEvictSummaryLocked(shard)
	}
	user.lru.head = nil
	user.lru.tail = nil
	user.lru.count = 0
	user.clearSessions()
	user.promptCache = nil
	delete(shard.users, cleanUserID)
	*user = userState{}
	userStatePool.Put(user)
}

func (ss *SessionStore) hasSession(key sessionKey) bool {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[key.userID]
	return user != nil && user.getSession(key.sessionID) != nil
}

func (ss *SessionStore) Len() int {
	now := ss.now().UTC()
	total := 0
	for shardIdx := range sessionShardCount {
		shard := &ss.shards[shardIdx]
		shard.mu.Lock()
		ss.removeExpiredLocked(shard, now)
		total += shard.lru.count
		shard.mu.Unlock()
	}
	return total
}

func (ss *SessionStore) crisisReceiptStats() (int, *crisisReceiptNode) {
	total := 0
	var oldest *crisisReceiptNode
	for shardIdx := range sessionShardCount {
		shard := &ss.shards[shardIdx]
		shard.mu.Lock()
		total += len(shard.crisisReceipts)
		if shard.crisisHead != nil && (oldest == nil || shard.crisisHead.seq < oldest.seq) {
			oldest = shard.crisisHead
		}
		shard.mu.Unlock()
	}
	return total, oldest
}

func (ss *SessionStore) pendingHasWaiter(userID string, pending *pendingTurn) bool {
	shard := ss.shardFor(userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	return pending.done != nil
}

func (ss *SessionStore) sessionReceiptCount(userID, sessionID string) int {
	shard := ss.shardFor(userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[userID]
	if user == nil {
		return 0
	}
	sess := user.getSession(sessionID)
	if sess == nil {
		return 0
	}
	return sess.receiptCount()
}

func (ss *SessionStore) hasHeadCrisisReceipt(userID, turnID string) bool {
	shard := ss.shardFor(userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[userID]
	return user != nil && user.crisisHead != nil && user.crisisHead.key.turnID == turnID
}

func (ss *SessionStore) userPromptCachePtr(userID string) *userPromptCache {
	shard := ss.shardFor(userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[userID]
	if user == nil {
		return nil
	}
	return user.promptCache
}
