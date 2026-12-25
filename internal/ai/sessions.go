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
	maxPendingTurnWaiters     = 8

	sessionShardCount        = 64
	sessionShardMask         = sessionShardCount - 1
	inlineUserSessionCap     = 8
	inlineSessionHistoryCap  = 4
	inlineSessionReceiptCap  = 2
	defaultMaxCrisisReceipts = 1024
)

const (
	sessionLRUShard = iota
	sessionLRUUser
	sessionLRUHistory
	sessionLRUCount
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

type cachedComposedPrompt struct {
	text     string
	skillIdx uint8
	variant  uint8
}

type userPromptCacheSnapshot struct {
	lastRawNickname   string
	sanitizedNickname string
	nicknameJSONBody  string
	lastComposed      atomic.Pointer[cachedComposedPrompt]
}

type userPromptCache struct {
	mu                sync.Mutex
	snapshot          atomic.Pointer[userPromptCacheSnapshot]
	lastRawNickname   string
	sanitizedNickname string
	nicknameJSONBody  string
}

type turnReceiptEntry struct {
	turnID  string
	receipt turnReceipt
}

type sessionLRULink struct {
	prev *Session
	next *Session
}

type sessionLRUList struct {
	head  *Session
	tail  *Session
	count int
}

func (sess *Session) isLRULinked(slot int) bool {
	return sess.lruLinkedMask&(uint8(1)<<uint(slot)) != 0
}

func (sess *Session) setLRULinked(slot int) {
	sess.lruLinkedMask |= uint8(1) << uint(slot)
}

func (sess *Session) clearLRULinked(slot int) {
	sess.lruLinkedMask &^= uint8(1) << uint(slot)
}

func (l *sessionLRUList) pushFront(sess *Session, slot int) {
	link := &sess.lruLinks[slot]
	link.prev = nil
	link.next = l.head
	if l.head != nil {
		l.head.lruLinks[slot].prev = sess
	} else {
		l.tail = sess
	}
	l.head = sess
	sess.setLRULinked(slot)
	l.count++
}

func (l *sessionLRUList) remove(sess *Session, slot int) {
	if !sess.isLRULinked(slot) {
		return
	}
	link := &sess.lruLinks[slot]
	if link.prev != nil {
		link.prev.lruLinks[slot].next = link.next
	} else {
		l.head = link.next
	}
	if link.next != nil {
		link.next.lruLinks[slot].prev = link.prev
	} else {
		l.tail = link.prev
	}
	*link = sessionLRULink{}
	sess.clearLRULinked(slot)
	l.count--
}

func (l *sessionLRUList) moveToFront(sess *Session, slot int) {
	if !sess.isLRULinked(slot) {
		l.pushFront(sess, slot)
		return
	}
	if l.head == sess {
		return
	}
	l.remove(sess, slot)
	l.pushFront(sess, slot)
}

type sessionHistorySlab struct {
	msgs [DefaultMaxTurns * 2]Message
}

var sessionHistoryPool = sync.Pool{
	New: func() any {
		return &sessionHistorySlab{}
	},
}

func acquireSessionHistorySlab(initLen int) (*sessionHistorySlab, []Message) {
	slab := sessionHistoryPool.Get().(*sessionHistorySlab)
	return slab, slab.msgs[: initLen : DefaultMaxTurns*2]
}

func releaseSessionHistorySlab(slab *sessionHistorySlab) {
	if slab == nil {
		return
	}
	clear(slab.msgs[:])
	sessionHistoryPool.Put(slab)
}

type Session struct {
	History            []Message
	inlineHistory      [inlineSessionHistoryCap]Message
	Flow               string
	WHO5Context        string
	sessionID          string
	owner              *userState
	historySlab        *sessionHistorySlab
	receipts           []turnReceiptEntry
	lruLinks           [sessionLRUCount]sessionLRULink
	inlineReceipts     [inlineSessionReceiptCap]turnReceiptEntry
	LastActiveAt       time.Time
	Turns              int
	RiskTenths         int
	LatentTTL          int
	SkillIdleTurns     int
	historyBytes       int32
	receiptBytes       int32
	LatentFlags        safety.LatentCrisisFlags
	JailbreakCount     uint8
	inlineReceiptCount uint8
	lruLinkedMask      uint8
	inlineHistoryUsed  bool
	isActive           bool
	historyExposed     bool
	heapHistoryExposed bool
}

func (sess *Session) retainedBytes() int {
	return int(sess.historyBytes) + int(sess.receiptBytes)
}

func (sess *Session) usesInlineHistory() bool {
	return len(sess.History) > 0 && &sess.History[0] == &sess.inlineHistory[0]
}

func (sess *Session) releaseUnusedInlineHistory() {
	if !sess.historyExposed && sess.inlineHistoryUsed && !sess.usesInlineHistory() {
		clear(sess.inlineHistory[:])
		sess.inlineHistoryUsed = false
	}
}

func receiptByteSize(turnID, reply string) int {
	return len(turnID) + len(reply)
}

func (sess *Session) getReceipt(turnID string) (turnReceipt, bool) {
	if sess.receipts != nil {
		for idx := range sess.receipts {
			if sess.receipts[idx].turnID == turnID {
				return sess.receipts[idx].receipt, true
			}
		}
		return turnReceipt{}, false
	}
	for idx := uint8(0); idx < sess.inlineReceiptCount; idx++ {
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
	return int(sess.inlineReceiptCount)
}

func (sess *Session) storeReceipt(turnID string, receipt turnReceipt) int {
	if turnID == "" {
		return 0
	}
	newBytes := receiptByteSize(turnID, receipt.reply)
	if sess.receipts == nil {
		for idx := uint8(0); idx < sess.inlineReceiptCount; idx++ {
			if sess.inlineReceipts[idx].turnID == turnID {
				oldBytes := receiptByteSize(turnID, sess.inlineReceipts[idx].receipt.reply)
				sess.inlineReceipts[idx].receipt = receipt
				delta := newBytes - oldBytes
				sess.receiptBytes += int32(delta)
				return delta
			}
		}
		if sess.inlineReceiptCount < inlineSessionReceiptCap {
			sess.inlineReceipts[sess.inlineReceiptCount] = turnReceiptEntry{
				turnID:  turnID,
				receipt: receipt,
			}
			sess.inlineReceiptCount++
			sess.receiptBytes += int32(newBytes)
			return newBytes
		}
		promoted := make([]turnReceiptEntry, 0, 8)
		for idx := uint8(0); idx < sess.inlineReceiptCount; idx++ {
			promoted = append(promoted, sess.inlineReceipts[idx])
			sess.inlineReceipts[idx] = turnReceiptEntry{}
		}
		sess.inlineReceiptCount = 0
		sess.receipts = promoted
	}
	for idx := range sess.receipts {
		if sess.receipts[idx].turnID == turnID {
			oldBytes := receiptByteSize(turnID, sess.receipts[idx].receipt.reply)
			sess.receipts[idx].receipt = receipt
			delta := newBytes - oldBytes
			sess.receiptBytes += int32(delta)
			return delta
		}
	}
	delta := newBytes
	if len(sess.receipts) >= maxSessionReceipts {
		evicted := sess.receipts[0]
		delta -= receiptByteSize(evicted.turnID, evicted.receipt.reply)
		copy(sess.receipts, sess.receipts[1:])
		sess.receipts[len(sess.receipts)-1] = turnReceiptEntry{
			turnID:  turnID,
			receipt: receipt,
		}
	} else {
		sess.receipts = append(sess.receipts, turnReceiptEntry{
			turnID:  turnID,
			receipt: receipt,
		})
	}
	sess.receiptBytes += int32(delta)
	return delta
}

func (sess *Session) trimReceiptsToBudget(maxSessionBytes int) int {
	dropped := 0
	if sess.receipts == nil {
		for sess.inlineReceiptCount > 1 && sess.retainedBytes() > maxSessionBytes {
			evicted := sess.inlineReceipts[0]
			evictedBytes := receiptByteSize(evicted.turnID, evicted.receipt.reply)
			copy(sess.inlineReceipts[:sess.inlineReceiptCount-1], sess.inlineReceipts[1:sess.inlineReceiptCount])
			sess.inlineReceipts[sess.inlineReceiptCount-1] = turnReceiptEntry{}
			sess.inlineReceiptCount--
			sess.receiptBytes -= int32(evictedBytes)
			dropped += evictedBytes
		}
		return dropped
	}
	dropCount := 0
	for len(sess.receipts)-dropCount > 1 && sess.retainedBytes() > maxSessionBytes {
		evicted := sess.receipts[dropCount]
		evictedBytes := receiptByteSize(evicted.turnID, evicted.receipt.reply)
		sess.receiptBytes -= int32(evictedBytes)
		dropped += evictedBytes
		dropCount++
	}
	if dropCount > 0 {
		remaining := len(sess.receipts) - dropCount
		copy(sess.receipts, sess.receipts[dropCount:])
		clear(sess.receipts[remaining:])
		sess.receipts = sess.receipts[:remaining]
	}
	return dropped
}

type sessionSnapshot struct {
	Turns          int
	History        []Message
	Flow           string
	WHO5Context    string
	RiskTenths     int
	LatentFlags    safety.LatentCrisisFlags
	LatentTTL      int
	SkillIdleTurns int
	JailbreakCount uint8
	promptCache    *userPromptCache
}

type userState struct {
	userID         string
	inlineSessions [inlineUserSessionCap]*Session
	inlineCount    int
	sessions       map[string]*Session
	lru            sessionLRUList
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
	who5Context    string
	riskTenths     int
	latentFlags    safety.LatentCrisisFlags
	latentTTL      int
	skillIdleTurns int
	jailbreakCount uint8
	promptCache    *userPromptCache
}

type turnRequestKey struct {
	id     string
	digest [sha256.Size]byte
}

const (
	receiptLevelEmpty uint8 = iota
	receiptLevelGreen
	receiptLevelYellow
	receiptLevelRed
)

const (
	receiptFlowEmpty uint8 = iota
	receiptFlowAuto
	receiptFlowBreathing
	receiptFlowGrounding54321
	receiptFlowDraftMessage
	receiptFlowPracticeReply
)

const (
	receiptBlockedEmpty uint8 = iota
	receiptBlockedPrecheck
	receiptBlockedJailbreak
	receiptBlockedPostcheck
)

const (
	receiptFlagTurnLimitReached uint8 = 1 << iota
	receiptFlagSuggestCounselor
	receiptFlagCreateRedCase
	receiptFlagCrisisHotline
	receiptFlagHasSessionID
)

type turnReceipt struct {
	reply     string
	digest    [sha256.Size]byte
	turn      int32
	maxTurns  int32
	level     uint8
	flow      uint8
	blockedBy uint8
	flags     uint8
}

func packTurnReceipt(digest [sha256.Size]byte, response TurnResponse, sessionID string) turnReceipt {
	var level uint8
	switch response.Level {
	case LevelGreen:
		level = receiptLevelGreen
	case LevelYellow:
		level = receiptLevelYellow
	case LevelRed:
		level = receiptLevelRed
	}
	var flow uint8
	switch response.Flow {
	case FlowAuto:
		flow = receiptFlowAuto
	case FlowBreathing:
		flow = receiptFlowBreathing
	case FlowGrounding54321:
		flow = receiptFlowGrounding54321
	case FlowDraftMessage:
		flow = receiptFlowDraftMessage
	case FlowPracticeReply:
		flow = receiptFlowPracticeReply
	}
	var blockedBy uint8
	switch response.BlockedBy {
	case BlockedByPrecheck:
		blockedBy = receiptBlockedPrecheck
	case BlockedByJailbreak:
		blockedBy = receiptBlockedJailbreak
	case BlockedByPostcheck:
		blockedBy = receiptBlockedPostcheck
	}
	var flags uint8
	if response.TurnLimitReached {
		flags |= receiptFlagTurnLimitReached
	}
	if response.SuggestCounselor {
		flags |= receiptFlagSuggestCounselor
	}
	if response.CreateRedCase {
		flags |= receiptFlagCreateRedCase
	}
	if response.Hotline == CrisisHotline {
		flags |= receiptFlagCrisisHotline
	}
	if response.SessionID != "" && response.SessionID == sessionID {
		flags |= receiptFlagHasSessionID
	}
	return turnReceipt{
		reply:     response.Reply,
		digest:    digest,
		turn:      int32(response.Turn),
		maxTurns:  int32(response.MaxTurns),
		level:     level,
		flow:      flow,
		blockedBy: blockedBy,
		flags:     flags,
	}
}

func (r turnReceipt) toTurnResponse(sessionID string) TurnResponse {
	resp := TurnResponse{
		Reply:            r.reply,
		Turn:             int(r.turn),
		MaxTurns:         int(r.maxTurns),
		TurnLimitReached: r.flags&receiptFlagTurnLimitReached != 0,
		SuggestCounselor: r.flags&receiptFlagSuggestCounselor != 0,
		CreateRedCase:    r.flags&receiptFlagCreateRedCase != 0,
	}
	if r.flags&receiptFlagHasSessionID != 0 {
		resp.SessionID = sessionID
	}
	if r.flags&receiptFlagCrisisHotline != 0 {
		resp.Hotline = CrisisHotline
	}
	switch r.level {
	case receiptLevelGreen:
		resp.Level = LevelGreen
	case receiptLevelYellow:
		resp.Level = LevelYellow
	case receiptLevelRed:
		resp.Level = LevelRed
	}
	switch r.flow {
	case receiptFlowAuto:
		resp.Flow = FlowAuto
	case receiptFlowBreathing:
		resp.Flow = FlowBreathing
	case receiptFlowGrounding54321:
		resp.Flow = FlowGrounding54321
	case receiptFlowDraftMessage:
		resp.Flow = FlowDraftMessage
	case receiptFlowPracticeReply:
		resp.Flow = FlowPracticeReply
	}
	switch r.blockedBy {
	case receiptBlockedPrecheck:
		resp.BlockedBy = BlockedByPrecheck
	case receiptBlockedJailbreak:
		resp.BlockedBy = BlockedByJailbreak
	case receiptBlockedPostcheck:
		resp.BlockedBy = BlockedByPostcheck
	}
	return resp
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

var (
	interruptedCancelSentinel context.CancelCauseFunc = func(error) {}
	turnCtxCancelSentinel     context.CancelCauseFunc = func(error) {}
	closedTurnCancelChan                              = func() chan struct{} {
		ch := make(chan struct{})
		close(ch)
		return ch
	}()
)

type turnCancelContext struct {
	parent     context.Context
	mu         sync.Mutex
	done       chan struct{}
	err        error
	cause      error
	stopParent func() bool
	stopped    atomic.Bool
}

func (tc *turnCancelContext) init(parent context.Context) {
	tc.parent = parent
	tc.done = nil
	tc.err = nil
	tc.cause = nil
	tc.stopParent = nil
	tc.stopped.Store(false)
}

func (tc *turnCancelContext) Deadline() (time.Time, bool) {
	if tc.parent == nil {
		return time.Time{}, false
	}
	return tc.parent.Deadline()
}

func (tc *turnCancelContext) Value(key any) any {
	if tc.parent == nil {
		return nil
	}
	return tc.parent.Value(key)
}

func (tc *turnCancelContext) Err() error {
	if tc.stopped.Load() {
		tc.mu.Lock()
		err := tc.err
		tc.mu.Unlock()
		return err
	}
	if tc.parent != nil {
		return tc.parent.Err()
	}
	return nil
}

func (tc *turnCancelContext) interruptCause() error {
	if !tc.stopped.Load() {
		return nil
	}
	tc.mu.Lock()
	cause := tc.cause
	tc.mu.Unlock()
	return cause
}

func (tc *turnCancelContext) cancelFromParent() {
	tc.cancel(tc.parent.Err(), context.Cause(tc.parent))
}

func (tc *turnCancelContext) cancel(err, cause error) {
	if err == nil {
		err = context.Canceled
	}
	tc.mu.Lock()
	if tc.err != nil {
		tc.mu.Unlock()
		return
	}
	tc.err = err
	tc.cause = cause
	tc.stopped.Store(true)
	ch := tc.done
	stopParent := tc.stopParent
	tc.stopParent = nil
	tc.mu.Unlock()
	if ch != nil && ch != closedTurnCancelChan {
		close(ch)
	}
	if stopParent != nil {
		stopParent()
	}
}

func (tc *turnCancelContext) Done() <-chan struct{} {
	tc.mu.Lock()
	ch := tc.done
	if ch == nil {
		if tc.err != nil {
			ch = closedTurnCancelChan
			tc.done = ch
		} else if tc.parent != nil && tc.parent.Done() != nil {
			if err := tc.parent.Err(); err != nil {
				tc.err = err
				tc.cause = context.Cause(tc.parent)
				tc.stopped.Store(true)
				ch = closedTurnCancelChan
				tc.done = ch
			} else {
				ch = make(chan struct{})
				tc.done = ch
				tc.stopParent = context.AfterFunc(tc.parent, tc.cancelFromParent)
			}
		} else {
			ch = make(chan struct{})
			tc.done = ch
		}
	}
	tc.mu.Unlock()
	return ch
}

func (tc *turnCancelContext) detach(owned bool) bool {
	tc.mu.Lock()
	stopParent := tc.stopParent
	tc.stopParent = nil
	usedDone := tc.done != nil
	if owned && !usedDone {
		tc.parent = nil
		tc.err = nil
		tc.cause = nil
		tc.stopped.Store(false)
	}
	tc.mu.Unlock()
	if stopParent != nil {
		if !stopParent() {
			return false
		}
	}
	return owned && !usedDone
}

type pendingTurn struct {
	request            turnRequestKey
	sessionID          string
	cancel             context.CancelCauseFunc
	cancelPtr          atomic.Pointer[context.CancelCauseFunc]
	turnCtx            turnCancelContext
	done               chan struct{}
	waiters            atomic.Int32
	latentFlags        safety.LatentCrisisFlags
	interrupted        bool
	skipPool           bool
	hasCompletedReplay bool
	completedReplay    TurnResponse
}

var pendingTurnPool = sync.Pool{
	New: func() any {
		return &pendingTurn{}
	},
}

func acquirePendingTurn(
	sessionID string,
	request turnRequestKey,
	cancel context.CancelCauseFunc,
	latentFlags safety.LatentCrisisFlags,
) *pendingTurn {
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
	pending.waiters.Store(0)
	pending.latentFlags = latentFlags
	pending.interrupted = false
	pending.skipPool = false
	pending.hasCompletedReplay = false
	pending.completedReplay = TurnResponse{}
	return pending
}

func recyclePendingTurn(pending *pendingTurn) {
	if pending.skipPool {
		return
	}
	pending.request = turnRequestKey{}
	pending.sessionID = ""
	pending.cancel = nil
	pending.cancelPtr.Store(nil)
	pending.turnCtx = turnCancelContext{}
	pending.done = nil
	pending.waiters.Store(0)
	pending.latentFlags = 0
	pending.interrupted = false
	pending.skipPool = false
	pending.hasCompletedReplay = false
	pending.completedReplay = TurnResponse{}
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

func (pending *pendingTurn) attachTurnCancel(parent context.Context) (*turnCancelContext, bool) {
	pending.turnCtx.init(parent)
	if !pending.cancelPtr.CompareAndSwap(nil, &turnCtxCancelSentinel) {
		pending.turnCtx.parent = nil
		return nil, false
	}
	return &pending.turnCtx, true
}

func (pending *pendingTurn) detachCancel() bool {
	prev := pending.cancelPtr.Swap(&interruptedCancelSentinel)
	return prev != &interruptedCancelSentinel
}

func (pending *pendingTurn) detachTurnCancel() {
	prev := pending.cancelPtr.Swap(&interruptedCancelSentinel)
	if !pending.turnCtx.detach(prev == &turnCtxCancelSentinel) {
		pending.skipPool = true
	}
}

func (pending *pendingTurn) interrupt() {
	pending.interrupted = true
	prev := pending.cancelPtr.Swap(&interruptedCancelSentinel)
	if prev == &turnCtxCancelSentinel {
		pending.turnCtx.cancel(context.Canceled, ErrTurnInterrupted)
		return
	}
	if prev != nil && prev != &interruptedCancelSentinel {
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

func extractReusableHistorySlab(sess *Session) *sessionHistorySlab {
	if sess == nil || sess.heapHistoryExposed || sess.historySlab == nil {
		return nil
	}
	slab := sess.historySlab
	sess.historySlab = nil
	clear(slab.msgs[:])
	return slab
}

func recycleEvictedSession(sess *Session) {
	if sess == nil {
		return
	}
	reusableSlab := extractReusableHistorySlab(sess)
	if sess.historyExposed {
		releaseSessionHistorySlab(reusableSlab)
		return
	}
	*sess = Session{historySlab: reusableSlab}
	sessionPool.Put(sess)
}

type sessionShard struct {
	mu                     sync.Mutex
	users                  map[string]*userState
	crisisReceipts         map[crisisReceiptKey]*crisisReceiptNode
	crisisHead             *crisisReceiptNode
	crisisTail             *crisisReceiptNode
	lru                    sessionLRUList
	historyLRU             sessionLRUList
	historyBytes           int
	nextPurge              time.Time
	oldestIdleNano         atomic.Int64
	oldestIdleHistoryNano  atomic.Int64
	oldestCrisisSeq        atomic.Uint64
	oldestCrisisExpiryNano atomic.Int64
	_                      [64]byte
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
		store.shards[idx].oldestIdleHistoryNano.Store(math.MaxInt64)
		store.shards[idx].oldestCrisisSeq.Store(math.MaxUint64)
		store.shards[idx].oldestCrisisExpiryNano.Store(math.MaxInt64)
	}
	store.maxHistoryBytes.Store(DefaultMaxHistoryBytes)
	return store
}

func syncSessionEvictSummaryLocked(shard *sessionShard) {
	idleNano := int64(math.MaxInt64)
	for sess := shard.lru.tail; sess != nil; sess = sess.lruLinks[sessionLRUShard].prev {
		if !sess.isActive {
			idleNano = sess.LastActiveAt.UnixNano()
			break
		}
	}
	idleHistoryNano := int64(math.MaxInt64)
	for sess := shard.historyLRU.tail; sess != nil; sess = sess.lruLinks[sessionLRUHistory].prev {
		if !sess.isActive {
			idleHistoryNano = sess.LastActiveAt.UnixNano()
			break
		}
	}
	if shard.oldestIdleNano.Load() != idleNano {
		shard.oldestIdleNano.Store(idleNano)
	}
	if shard.oldestIdleHistoryNano.Load() != idleHistoryNano {
		shard.oldestIdleHistoryNano.Store(idleHistoryNano)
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
	expiryNano := int64(math.MaxInt64)
	if shard.crisisHead != nil {
		seq = shard.crisisHead.seq
		expiryNano = shard.crisisHead.expiresAt.UnixNano()
	}
	if shard.oldestCrisisSeq.Load() != seq {
		shard.oldestCrisisSeq.Store(seq)
	}
	if shard.oldestCrisisExpiryNano.Load() != expiryNano {
		shard.oldestCrisisExpiryNano.Store(expiryNano)
	}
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
		prev := sess.lruLinks[sessionLRUShard].prev
		if now.Before(sess.LastActiveAt.Add(ss.ttl)) {
			break
		}
		if !sess.isActive {
			ss.deleteSessionNodeNoSyncLocked(shard, sess, true)
			recycleEvictedSession(sess)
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
	if retained := sess.retainedBytes(); retained != 0 {
		shard.historyBytes -= retained
		ss.totalHistoryBytes.Add(-int64(retained))
		sess.historyBytes = 0
		sess.receiptBytes = 0
	}
	shard.historyLRU.remove(sess, sessionLRUHistory)
	wasInGlobal := sess.isLRULinked(sessionLRUShard)
	user := sess.owner
	if user != nil {
		user.deleteSession(sess.sessionID)
		user.lru.remove(sess, sessionLRUUser)
		if user.lru.count == 0 && user.singleActive == nil && len(user.activeMap) == 0 {
			user.promptCache = nil
		}
	}
	shard.lru.remove(sess, sessionLRUShard)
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
		for sess := shard.historyLRU.tail; sess != nil; sess = sess.lruLinks[sessionLRUHistory].prev {
			if !sess.isActive && !matchesSessionKey(sess, excludeKey) {
				return sess
			}
		}
		return nil
	}
	for sess := shard.lru.tail; sess != nil; sess = sess.lruLinks[sessionLRUShard].prev {
		if !sess.isActive && !matchesSessionKey(sess, excludeKey) {
			return sess
		}
	}
	return nil
}

func (ss *SessionStore) evictOldestIdleUserLocked(shard *sessionShard, user *userState, excludeSessionID string) *Session {
	for sess := user.lru.tail; sess != nil; sess = sess.lruLinks[sessionLRUUser].prev {
		if !sess.isActive && (excludeSessionID == "" || sess.sessionID != excludeSessionID) {
			ss.deleteSessionNodeLocked(shard, sess, false)
			return sess
		}
	}
	return nil
}

func (ss *SessionStore) evictExcessIdleUserSessionsLocked(shard *sessionShard, user *userState, excludeSessionID string, dst []*Session) []*Session {
	if ss.maxSessionsPerUser <= 0 || user == nil || user.userID == "" {
		return dst
	}
	for user.lru.count > ss.maxSessionsPerUser {
		evicted := ss.evictOldestIdleUserLocked(shard, user, excludeSessionID)
		if evicted == nil {
			break
		}
		dst = append(dst, evicted)
	}
	return dst
}

func (ss *SessionStore) needGlobalEviction(maxHistoryBytes int64) bool {
	return (ss.maxSessions > 0 && ss.totalSessions.Load() > int64(ss.maxSessions)) ||
		(maxHistoryBytes > 0 && ss.totalHistoryBytes.Load() > maxHistoryBytes)
}

type shardEvictCandidate struct {
	shardIdx   int
	oldestNano int64
}

func insertSortedEvictCandidate(candidates []shardEvictCandidate, count int, maxCount int, shardIdx int, oldestNano int64, boundNano int64) (int, int64) {
	if oldestNano >= boundNano {
		return count, boundNano
	}
	if count == maxCount && oldestNano >= candidates[count-1].oldestNano {
		if oldestNano < boundNano {
			return count, oldestNano
		}
		return count, boundNano
	}
	insertPos := count
	if insertPos == maxCount {
		if candidates[maxCount-1].oldestNano < boundNano {
			boundNano = candidates[maxCount-1].oldestNano
		}
		insertPos = maxCount - 1
	} else {
		count++
	}
	for insertPos > 0 && oldestNano < candidates[insertPos-1].oldestNano {
		candidates[insertPos] = candidates[insertPos-1]
		insertPos--
	}
	candidates[insertPos] = shardEvictCandidate{shardIdx: shardIdx, oldestNano: oldestNano}
	return count, boundNano
}

func (ss *SessionStore) evictGlobalSessions(excludeKey sessionKey, maxSessions int, maxHistoryBytes int64) {
	ss.evictMu.Lock()
	defer ss.evictMu.Unlock()

	now := ss.now().UTC()
	expireCutoffNano := now.Add(-ss.ttl).UnixNano()
	excludeShardIdx := shardIndexForUser(excludeKey.userID)

	sessionTarget := maxSessions
	if maxSessions >= 32 && ss.totalSessions.Load() > int64(maxSessions) {
		batchSlack := min(max(maxSessions/8, 8), 16)
		sessionTarget = maxSessions - batchSlack
	}

	const maxBatchCandidates = 16
	var candidatesBuf [maxBatchCandidates]shardEvictCandidate
	var evictedBuf [16]*Session
	var skipMask uint64
	hasExcludeOverride := false
	excludeOverrideNano := int64(0)
	lastRequireHistory := false

	for {
		curSessions := ss.totalSessions.Load()
		overSessions := sessionTarget > 0 && curSessions > int64(sessionTarget)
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

		candCap := 4
		if overSessions {
			excess := int(curSessions - int64(sessionTarget))
			if excess < 1 {
				excess = 1
			}
			candCap = min(excess, maxBatchCandidates)
		}

		candCount := 0
		boundNano := int64(math.MaxInt64)
		worstTrackedNano := int64(math.MaxInt64)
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
			candidateNano := idleNano
			if requireHistory {
				candidateNano = shard.oldestIdleHistoryNano.Load()
			}
			if excludeKey.userID != "" && shardIdx == excludeShardIdx && hasExcludeOverride && candidateNano < excludeOverrideNano {
				candidateNano = excludeOverrideNano
			}
			if candidateNano >= worstTrackedNano {
				if candidateNano < boundNano {
					boundNano = candidateNano
				}
				continue
			}
			if candCap == 1 {
				if candCount == 1 {
					if candidatesBuf[0].oldestNano < boundNano {
						boundNano = candidatesBuf[0].oldestNano
					}
				} else {
					candCount = 1
				}
				candidatesBuf[0] = shardEvictCandidate{shardIdx: shardIdx, oldestNano: candidateNano}
				worstTrackedNano = candidateNano
				continue
			}
			candCount, boundNano = insertSortedEvictCandidate(candidatesBuf[:], candCount, candCap, shardIdx, candidateNano, boundNano)
			if candCount == candCap {
				worstTrackedNano = candidatesBuf[candCap-1].oldestNano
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
		if candCount == 0 {
			return
		}

		evictedAnyInPass := false
		for candCount > 0 {
			overSessions = sessionTarget > 0 && ss.totalSessions.Load() > int64(sessionTarget)
			overHistory = maxHistoryBytes > 0 && ss.totalHistoryBytes.Load() > maxHistoryBytes
			if !overSessions && !overHistory {
				return
			}
			if !overSessions != requireHistory {
				break
			}

			selected := candidatesBuf[0]
			candCount--
			if candCount > 0 {
				copy(candidatesBuf[:candCount], candidatesBuf[1:candCount+1])
			}
			limitNano := boundNano
			if candCount > 0 && candidatesBuf[0].oldestNano < limitNano {
				limitNano = candidatesBuf[0].oldestNano
			}

			shard := &ss.shards[selected.shardIdx]
			evicted := evictedBuf[:0]
			noCandidate := false
			nextVictimNano := int64(math.MaxInt64)
			var nextExcludeOverride int64
			setExcludeOverride := false

			shard.mu.Lock()
			ss.removeExpiredLocked(shard, now)
			for {
				overSessions = sessionTarget > 0 && ss.totalSessions.Load() > int64(sessionTarget)
				overHistory = maxHistoryBytes > 0 && ss.totalHistoryBytes.Load() > maxHistoryBytes
				if !overSessions && !overHistory {
					break
				}
				requireHistoryNow := !overSessions
				if requireHistoryNow != requireHistory {
					break
				}
				victim := ss.findOldestIdleShardSessionLocked(shard, excludeKey, requireHistoryNow)
				if victim == nil {
					if len(evicted) == 0 {
						noCandidate = true
					}
					break
				}
				victimNano := victim.LastActiveAt.UnixNano()
				if victimNano > limitNano {
					nextVictimNano = victimNano
					if len(evicted) == 0 && excludeKey.userID != "" && selected.shardIdx == excludeShardIdx {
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
				evictedAnyInPass = true
				skipMask = 0
				hasExcludeOverride = false
				if nextVictimNano < boundNano {
					candCount, boundNano = insertSortedEvictCandidate(candidatesBuf[:], candCount, maxBatchCandidates, selected.shardIdx, nextVictimNano, boundNano)
				}
				continue
			}
			if setExcludeOverride {
				hasExcludeOverride = true
				excludeOverrideNano = nextExcludeOverride
				if nextVictimNano < boundNano {
					candCount, boundNano = insertSortedEvictCandidate(candidatesBuf[:], candCount, maxBatchCandidates, selected.shardIdx, nextVictimNano, boundNano)
				}
				continue
			}
			if noCandidate {
				skipMask |= uint64(1) << uint(selected.shardIdx)
				if skipMask == ^uint64(0) {
					return
				}
			}
		}
		if !evictedAnyInPass && !hasExcludeOverride && skipMask == ^uint64(0) {
			return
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
			expiryNano := shard.oldestCrisisExpiryNano.Load()
			if expiryNano <= nowNano {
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

type crossTurnPreemptResult struct {
	preempted bool
	replay    TurnResponse
	hasReplay bool
}

func (ss *SessionStore) matchesPendingCrossTurnCrisis(key sessionKey, latentFlags safety.LatentCrisisFlags) bool {
	if ss == nil || latentFlags == 0 || key.userID == "" || key.sessionID == "" {
		return false
	}
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[key.userID]
	if user == nil {
		return false
	}
	sess := user.getSession(key.sessionID)
	active := user.getActive(key.sessionID)
	var priorLatent safety.LatentCrisisFlags
	if sess != nil && sess.LatentTTL > 0 && (active != nil || ss.now().UTC().Before(sess.LastActiveAt.Add(ss.ttl))) {
		priorLatent |= sess.LatentFlags
	}
	if active != nil {
		priorLatent |= active.latentFlags
	}
	return safety.HasCrossTurnCrisis(priorLatent, latentFlags)
}

func (ss *SessionStore) hasWHO5Context(key sessionKey) bool {
	if ss == nil || key.userID == "" || key.sessionID == "" {
		return false
	}
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	user := shard.users[key.userID]
	if user == nil {
		return false
	}
	sess := user.getSession(key.sessionID)
	if sess == nil || sess.WHO5Context == "" {
		return false
	}
	return user.getActive(key.sessionID) != nil || ss.now().UTC().Before(sess.LastActiveAt.Add(ss.ttl))
}

func (ss *SessionStore) preemptIfCrossTurnCrisis(
	key sessionKey,
	request turnRequestKey,
	latentFlags safety.LatentCrisisFlags,
	response TurnResponse,
) (crossTurnPreemptResult, error) {
	if ss == nil || latentFlags == 0 || key.userID == "" || key.sessionID == "" {
		return crossTurnPreemptResult{}, nil
	}
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	now := ss.now().UTC()
	user := shard.users[key.userID]
	if user == nil {
		shard.mu.Unlock()
		return crossTurnPreemptResult{}, nil
	}
	sess := user.getSession(key.sessionID)
	active := user.getActive(key.sessionID)
	var expiredSess *Session
	if sess != nil && active == nil && !now.Before(sess.LastActiveAt.Add(ss.ttl)) {
		ss.deleteSessionNodeLocked(shard, sess, false)
		expiredSess = sess
		sess = nil
	}

	if request.id != "" {
		if len(shard.crisisReceipts) > 0 {
			receiptKey := crisisReceiptKey{sessionKey: key, turnID: request.id}
			if node, ok := shard.crisisReceipts[receiptKey]; ok {
				if now.Before(node.expiresAt) {
					if node.digest != request.digest {
						ss.pruneUserIfEmptyLocked(shard, user)
						shard.mu.Unlock()
						recycleEvictedSession(expiredSess)
						return crossTurnPreemptResult{}, ErrTurnIDConflict
					}
					replay := node.response
					ss.pruneUserIfEmptyLocked(shard, user)
					shard.mu.Unlock()
					recycleEvictedSession(expiredSess)
					return crossTurnPreemptResult{replay: replay, hasReplay: true}, nil
				}
				ss.deleteCrisisReceiptLocked(shard, node)
				user = shard.users[key.userID]
				if user == nil {
					shard.mu.Unlock()
					recycleEvictedSession(expiredSess)
					return crossTurnPreemptResult{}, nil
				}
				sess = user.getSession(key.sessionID)
				active = user.getActive(key.sessionID)
			}
		}
		if sess != nil {
			if receipt, ok := sess.getReceipt(request.id); ok {
				if receipt.digest != request.digest {
					shard.mu.Unlock()
					recycleEvictedSession(expiredSess)
					return crossTurnPreemptResult{}, ErrTurnIDConflict
				}
				replay := receipt.toTurnResponse(sess.sessionID)
				shard.mu.Unlock()
				recycleEvictedSession(expiredSess)
				return crossTurnPreemptResult{replay: replay, hasReplay: true}, nil
			}
		}
		if active != nil && active.request.id == request.id {
			if active.request.digest != request.digest {
				shard.mu.Unlock()
				recycleEvictedSession(expiredSess)
				return crossTurnPreemptResult{}, ErrTurnIDConflict
			}
			shard.mu.Unlock()
			recycleEvictedSession(expiredSess)
			return crossTurnPreemptResult{}, nil
		}
	}

	var priorLatent safety.LatentCrisisFlags
	if sess != nil && sess.LatentTTL > 0 {
		priorLatent |= sess.LatentFlags
	}
	if active != nil {
		priorLatent |= active.latentFlags
	}
	if !safety.HasCrossTurnCrisis(priorLatent, latentFlags) {
		ss.pruneUserIfEmptyLocked(shard, user)
		shard.mu.Unlock()
		recycleEvictedSession(expiredSess)
		return crossTurnPreemptResult{}, nil
	}

	ss.purgeExpiredLocked(shard, now)
	user = shard.users[key.userID]
	if user != nil {
		if currentActive := user.getActive(key.sessionID); currentActive != nil {
			user.removeActive(key.sessionID, currentActive)
			currentActive.interrupt()
			if currentActive.done != nil {
				close(currentActive.done)
			}
		}
		if currentSess := user.getSession(key.sessionID); currentSess != nil {
			ss.deleteSessionNodeLocked(shard, currentSess, false)
		}
	}
	recordedReceipt := false
	if request.id != "" {
		ss.recordCrisisReceiptLocked(shard, key, request, response, now)
		recordedReceipt = true
	}
	user = shard.users[key.userID]
	ss.pruneUserIfEmptyLocked(shard, user)
	maxReceipts := max(ss.maxSessions, defaultMaxCrisisReceipts)
	needReceiptEvict := recordedReceipt && ss.totalCrisisReceipts.Load() > int64(maxReceipts)
	shard.mu.Unlock()

	recycleEvictedSession(expiredSess)
	if needReceiptEvict {
		ss.evictCrisisReceiptsOverflow(maxReceipts)
	}
	return crossTurnPreemptResult{preempted: true}, nil
}

func (ss *SessionStore) beginTurn(ctx context.Context, key sessionKey, request turnRequestKey, cancel context.CancelCauseFunc) (turnStart, error) {
	return ss.beginTurnWithLatent(ctx, key, request, cancel, false, 0)
}

func (ss *SessionStore) beginTurnInternal(ctx context.Context, key sessionKey, request turnRequestKey, cancel context.CancelCauseFunc, borrowHistory bool) (turnStart, error) {
	return ss.beginTurnWithLatent(ctx, key, request, cancel, borrowHistory, 0)
}

func (ss *SessionStore) beginTurnWithLatent(
	ctx context.Context,
	key sessionKey,
	request turnRequestKey,
	cancel context.CancelCauseFunc,
	borrowHistory bool,
	latentFlags safety.LatentCrisisFlags,
) (turnStart, error) {
	for ctx.Err() == nil {
		start, err := ss.reserveTurn(key, request, cancel, borrowHistory, latentFlags)
		if err != nil || start.waitFor == nil {
			return start, err
		}
		select {
		case <-start.waitDone:
			start.waitFor.waiters.Add(-1)
			if start.waitFor.hasCompletedReplay && request.id != "" && request.id == start.waitFor.request.id {
				if request.digest != start.waitFor.request.digest {
					return turnStart{}, ErrTurnIDConflict
				}
				return turnStart{replay: start.waitFor.completedReplay, hasReplay: true}, nil
			}
			if start.waitFor.interrupted {
				return turnStart{}, ErrTurnInterrupted
			}
		case <-ctx.Done():
			start.waitFor.waiters.Add(-1)
			return turnStart{}, ctx.Err()
		}
	}
	return turnStart{}, ctx.Err()
}

func (ss *SessionStore) reserveTurn(
	key sessionKey,
	request turnRequestKey,
	cancel context.CancelCauseFunc,
	borrowHistory bool,
	latentFlags safety.LatentCrisisFlags,
) (turnStart, error) {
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
			return turnStart{replay: receipt.toTurnResponse(sess.sessionID), hasReplay: true}, nil
		}
	}
	if active != nil {
		if request.id == "" || active.request.id == request.id {
			if request.id != "" && active.request.digest != request.digest {
				return turnStart{}, ErrTurnIDConflict
			}
			if active.waiters.Load() >= maxPendingTurnWaiters {
				return turnStart{}, ErrTurnInProgress
			}
			if active.done == nil {
				active.done = make(chan struct{})
			}
			active.waiters.Add(1)
			return turnStart{waitFor: active, waitDone: active.done}, nil
		}
		return turnStart{}, ErrTurnInProgress
	}

	if user == nil {
		user = ss.getOrCreateUserLocked(shard, key.userID)
	}
	pending := acquirePendingTurn(key.sessionID, request, cancel, latentFlags)
	user.setActive(key.sessionID, pending)

	start := turnStart{pending: pending}
	start.prior.promptCache = user.promptCache
	if sess != nil {
		sess.isActive = true
		syncSessionEvictSummaryLocked(shard)
		var historyView []Message
		if historyLen := len(sess.History); historyLen > 0 {
			if !borrowHistory {
				if sess.usesInlineHistory() {
					sess.historyExposed = true
				} else {
					sess.heapHistoryExposed = true
				}
			}
			historyView = sess.History[:historyLen:historyLen]
		}
		start.prior.Turns = sess.Turns
		start.prior.History = historyView
		start.prior.Flow = sess.Flow
		start.prior.WHO5Context = sess.WHO5Context
		start.prior.RiskTenths = sess.RiskTenths
		start.prior.LatentFlags = sess.LatentFlags
		start.prior.LatentTTL = sess.LatentTTL
		start.prior.SkillIdleTurns = sess.SkillIdleTurns
		start.prior.JailbreakCount = sess.JailbreakCount
	}
	return start, nil
}

func (ss *SessionStore) recordReceiptLocked(shard *sessionShard, sess *Session, pending *pendingTurn, response TurnResponse, maxHistoryBytes int64) {
	if pending.request.id == "" {
		return
	}
	delta := sess.storeReceipt(pending.request.id, packTurnReceipt(pending.request.digest, response, sess.sessionID))
	if maxHistoryBytes > 0 {
		maxSessionHistoryBytes := int(min(maxHistoryBytes/4, 256<<10))
		if sess.retainedBytes() > maxSessionHistoryBytes && sess.receiptCount() > 1 {
			delta -= sess.trimReceiptsToBudget(maxSessionHistoryBytes)
		}
	}
	if delta != 0 {
		shard.historyBytes += delta
		ss.totalHistoryBytes.Add(int64(delta))
	}
}

func (ss *SessionStore) createSessionLocked(shard *sessionShard, user *userState, sessionID string, now time.Time) (*Session, time.Time) {
	ss.purgeExpiredLocked(shard, now)
	atUserCap := ss.maxSessionsPerUser > 0 && user.userID != "" && user.lru.count >= ss.maxSessionsPerUser
	atGlobalCap := ss.maxSessions > 0 && ss.totalSessions.Load() >= int64(ss.maxSessions)
	if atUserCap || atGlobalCap {
		ss.removeExpiredLocked(shard, now)
	}
	var recycled *Session
	for ss.maxSessionsPerUser > 0 && user.userID != "" && user.lru.count >= ss.maxSessionsPerUser {
		evicted := ss.evictOldestIdleUserLocked(shard, user, "")
		if evicted == nil {
			break
		}
		if !evicted.historyExposed {
			if recycled != nil {
				recycleEvictedSession(recycled)
			}
			recycled = evicted
		} else {
			releaseSessionHistorySlab(extractReusableHistorySlab(evicted))
		}
	}
	lastActive := clampSessionLastActiveLocked(shard, now)
	var sess *Session
	var reusableSlab *sessionHistorySlab
	if recycled != nil {
		sess = recycled
		reusableSlab = extractReusableHistorySlab(sess)
	} else {
		sess = sessionPool.Get().(*Session)
		reusableSlab = sess.historySlab
		sess.historySlab = nil
	}
	*sess = Session{
		owner:     user,
		sessionID: sessionID,
		isActive:  true,
	}
	if reusableSlab != nil {
		sess.historySlab = reusableSlab
		sess.History = reusableSlab.msgs[: 0 : DefaultMaxTurns*2]
	} else {
		sess.History = sess.inlineHistory[:0]
	}
	user.putSession(sess)
	shard.lru.pushFront(sess, sessionLRUShard)
	user.lru.pushFront(sess, sessionLRUUser)
	ss.totalSessions.Add(1)
	return sess, lastActive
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
		sess, lastActive = ss.createSessionLocked(shard, user, key.sessionID, now)
	} else {
		lastActive = clampSessionLastActiveLocked(shard, now)
		shard.lru.moveToFront(sess, sessionLRUShard)
		user.lru.moveToFront(sess, sessionLRUUser)
	}

	sess.Turns = response.Turn
	sess.RiskTenths = state.riskTenths
	sess.LatentFlags = state.latentFlags
	sess.LatentTTL = state.latentTTL
	sess.SkillIdleTurns = state.skillIdleTurns
	sess.JailbreakCount = state.jailbreakCount
	if state.activeSkill != "" {
		sess.Flow = state.activeSkill
	} else if response.Flow != "" && response.Flow != FlowAuto {
		sess.Flow = response.Flow
	}
	if state.promptCache != nil && user.promptCache == nil {
		user.promptCache = state.promptCache
	}
	if state.who5Context != "" && sess.WHO5Context == "" {
		sess.WHO5Context = state.who5Context
		ctxBytes := len(state.who5Context)
		sess.historyBytes += int32(ctxBytes)
		shard.historyBytes += ctxBytes
		ss.totalHistoryBytes.Add(int64(ctxBytes))
	}
	sess.LastActiveAt = lastActive
	maxHistoryBytes := ss.maxHistoryBytes.Load()
	if userMessage != "" {
		addedBytes := len(userMessage) + len(response.Reply)
		neededLen := len(sess.History) + 2
		if neededLen > cap(sess.History) {
			targetCap := max(neededLen, cap(sess.History)*2)
			withinBudget := maxHistoryBytes <= 0 || int(sess.historyBytes)+addedBytes <= int(min(maxHistoryBytes/4, 256<<10))
			if withinBudget && targetCap < DefaultMaxTurns*2 {
				targetCap = DefaultMaxTurns * 2
			}
			oldSlab := sess.historySlab
			oldHeapExposed := sess.heapHistoryExposed
			var grown []Message
			if targetCap == DefaultMaxTurns*2 {
				var slab *sessionHistorySlab
				slab, grown = acquireSessionHistorySlab(len(sess.History))
				sess.historySlab = slab
			} else {
				grown = make([]Message, len(sess.History), targetCap)
				sess.historySlab = nil
			}
			copy(grown, sess.History)
			sess.History = grown
			sess.heapHistoryExposed = false
			if !oldHeapExposed && oldSlab != nil {
				releaseSessionHistorySlab(oldSlab)
			}
		}
		sess.History = append(sess.History,
			Message{Role: RoleUser, Text: userMessage},
			Message{Role: RoleModel, Text: response.Reply},
		)
		if sess.usesInlineHistory() {
			sess.inlineHistoryUsed = true
		}
		sess.historyBytes += int32(addedBytes)
		shard.historyBytes += addedBytes
		ss.totalHistoryBytes.Add(int64(addedBytes))
		if maxHistoryBytes > 0 {
			maxSessionHistoryBytes := int(min(maxHistoryBytes/4, 256<<10))
			if int(sess.historyBytes) > maxSessionHistoryBytes && len(sess.History) > 2 {
				dropPairs := 0
				droppedBytes := 0
				for len(sess.History)-dropPairs*2 > 2 && int(sess.historyBytes)-droppedBytes > maxSessionHistoryBytes {
					pairIdx := dropPairs * 2
					droppedBytes += len(sess.History[pairIdx].Text) + len(sess.History[pairIdx+1].Text)
					dropPairs++
				}
				if dropPairs > 0 {
					remaining := sess.History[dropPairs*2:]
					oldSlab := sess.historySlab
					oldHeapExposed := sess.heapHistoryExposed
					compactedCap := min(len(remaining)+2, DefaultMaxTurns*2)
					compacted := make([]Message, len(remaining), compactedCap)
					copy(compacted, remaining)
					sess.History = compacted
					sess.historySlab = nil
					sess.heapHistoryExposed = false
					if !oldHeapExposed && oldSlab != nil {
						releaseSessionHistorySlab(oldSlab)
					}
					sess.historyBytes -= int32(droppedBytes)
					shard.historyBytes -= droppedBytes
					ss.totalHistoryBytes.Add(-int64(droppedBytes))
				}
			}
		}
		sess.releaseUnusedInlineHistory()
	}
	ss.recordReceiptLocked(shard, sess, pending, response, maxHistoryBytes)
	if sess.retainedBytes() > 0 {
		shard.historyLRU.moveToFront(sess, sessionLRUHistory)
	} else if sess.isLRULinked(sessionLRUHistory) {
		shard.historyLRU.remove(sess, sessionLRUHistory)
	}

	var userEvictedBuf [4]*Session
	userEvicted := userEvictedBuf[:0]
	if release {
		user.removeActive(key.sessionID, pending)
		sess.isActive = false
		if pending.done != nil {
			if pending.request.id != "" {
				pending.completedReplay = response
				pending.hasCompletedReplay = true
			}
			close(pending.done)
		} else {
			recyclePendingTurn(pending)
		}
		if ss.maxSessionsPerUser > 0 && user.lru.count > ss.maxSessionsPerUser {
			userEvicted = ss.evictExcessIdleUserSessionsLocked(shard, user, key.sessionID, userEvicted)
		}
	}

	syncSessionEvictSummaryLocked(shard)
	needGlobalEvict := ss.needGlobalEviction(maxHistoryBytes)
	shard.mu.Unlock()

	for idx, evicted := range userEvicted {
		recycleEvictedSession(evicted)
		userEvicted[idx] = nil
	}
	if needGlobalEvict {
		ss.evictGlobalSessions(key, ss.maxSessions, maxHistoryBytes)
	}
	return true
}

func (ss *SessionStore) updateLatentStateAndRelease(key sessionKey, pending *pendingTurn, response TurnResponse, latentFlags safety.LatentCrisisFlags, latentTTL int) bool {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	now := ss.now().UTC()
	var userEvictedBuf [4]*Session
	ok, userEvicted, needGlobalEvict, maxHistoryBytes := ss.updateLatentStateLocked(shard, key, pending, response, latentFlags, latentTTL, now, true, userEvictedBuf[:0])
	shard.mu.Unlock()

	for idx, evicted := range userEvicted {
		recycleEvictedSession(evicted)
		userEvicted[idx] = nil
	}
	if needGlobalEvict {
		ss.evictGlobalSessions(key, ss.maxSessions, maxHistoryBytes)
	}
	return ok
}

func (ss *SessionStore) updateLatentStateLocked(
	shard *sessionShard,
	key sessionKey,
	pending *pendingTurn,
	response TurnResponse,
	latentFlags safety.LatentCrisisFlags,
	latentTTL int,
	now time.Time,
	release bool,
	userEvicted []*Session,
) (bool, []*Session, bool, int64) {
	user := shard.users[key.userID]
	if user == nil || user.getActive(key.sessionID) != pending {
		return false, userEvicted, false, 0
	}
	maxHistoryBytes := ss.maxHistoryBytes.Load()
	sess := user.getSession(key.sessionID)
	if sess != nil {
		lastActive := clampSessionLastActiveLocked(shard, now)
		sess.LatentFlags = latentFlags
		sess.LatentTTL = latentTTL
		sess.LastActiveAt = lastActive
		ss.recordReceiptLocked(shard, sess, pending, response, maxHistoryBytes)
		shard.lru.moveToFront(sess, sessionLRUShard)
		user.lru.moveToFront(sess, sessionLRUUser)
		if sess.retainedBytes() > 0 {
			shard.historyLRU.moveToFront(sess, sessionLRUHistory)
		}
	}
	if release {
		user.removeActive(key.sessionID, pending)
		if sess != nil {
			sess.isActive = false
		}
		if pending.done != nil {
			if pending.request.id != "" {
				pending.completedReplay = response
				pending.hasCompletedReplay = true
			}
			close(pending.done)
		} else {
			recyclePendingTurn(pending)
		}
		if ss.maxSessionsPerUser > 0 && user.lru.count > ss.maxSessionsPerUser {
			userEvicted = ss.evictExcessIdleUserSessionsLocked(shard, user, key.sessionID, userEvicted)
		}
		ss.pruneUserIfEmptyLocked(shard, user)
	}
	if sess != nil || len(userEvicted) > 0 {
		syncSessionEvictSummaryLocked(shard)
	}
	return true, userEvicted, release && ss.needGlobalEviction(maxHistoryBytes), maxHistoryBytes
}

func (ss *SessionStore) preserveLatentStateAndRelease(key sessionKey, pending *pendingTurn, latentFlags safety.LatentCrisisFlags, latentTTL int) {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	now := ss.now().UTC()
	user := shard.users[key.userID]
	if user == nil || user.getActive(key.sessionID) != pending {
		shard.mu.Unlock()
		return
	}
	sess := user.getSession(key.sessionID)
	var lastActive time.Time
	if sess == nil {
		sess, lastActive = ss.createSessionLocked(shard, user, key.sessionID, now)
	} else {
		lastActive = clampSessionLastActiveLocked(shard, now)
		shard.lru.moveToFront(sess, sessionLRUShard)
		user.lru.moveToFront(sess, sessionLRUUser)
	}
	sess.LatentFlags = latentFlags
	sess.LatentTTL = latentTTL
	sess.LastActiveAt = lastActive
	if sess.retainedBytes() > 0 {
		shard.historyLRU.moveToFront(sess, sessionLRUHistory)
	}

	user.removeActive(key.sessionID, pending)
	sess.isActive = false
	if pending.done != nil {
		close(pending.done)
	} else {
		recyclePendingTurn(pending)
	}

	var userEvictedBuf [4]*Session
	userEvicted := userEvictedBuf[:0]
	if ss.maxSessionsPerUser > 0 && user.lru.count > ss.maxSessionsPerUser {
		userEvicted = ss.evictExcessIdleUserSessionsLocked(shard, user, key.sessionID, userEvicted)
	}
	syncSessionEvictSummaryLocked(shard)
	maxHistoryBytes := ss.maxHistoryBytes.Load()
	needGlobalEvict := ss.needGlobalEviction(maxHistoryBytes)
	shard.mu.Unlock()

	for idx, evicted := range userEvicted {
		recycleEvictedSession(evicted)
		userEvicted[idx] = nil
	}
	if needGlobalEvict {
		ss.evictGlobalSessions(key, ss.maxSessions, maxHistoryBytes)
	}
}

func (ss *SessionStore) releaseTurn(key sessionKey, pending *pendingTurn) {
	shard := ss.shardFor(key.userID)
	shard.mu.Lock()
	user := shard.users[key.userID]
	if user == nil || !user.removeActive(key.sessionID, pending) {
		shard.mu.Unlock()
		return
	}
	sess := user.getSession(key.sessionID)
	if sess != nil {
		sess.isActive = false
	}
	if pending.done != nil {
		close(pending.done)
	} else {
		recyclePendingTurn(pending)
	}
	var userEvictedBuf [4]*Session
	userEvicted := userEvictedBuf[:0]
	if ss.maxSessionsPerUser > 0 && user.lru.count > ss.maxSessionsPerUser {
		userEvicted = ss.evictExcessIdleUserSessionsLocked(shard, user, "", userEvicted)
	}
	if sess != nil || len(userEvicted) > 0 {
		syncSessionEvictSummaryLocked(shard)
	}
	ss.pruneUserIfEmptyLocked(shard, user)
	maxHistoryBytes := ss.maxHistoryBytes.Load()
	needGlobalEvict := ss.needGlobalEviction(maxHistoryBytes)
	shard.mu.Unlock()

	for idx, evicted := range userEvicted {
		recycleEvictedSession(evicted)
		userEvicted[idx] = nil
	}
	if needGlobalEvict {
		ss.evictGlobalSessions(sessionKey{}, ss.maxSessions, maxHistoryBytes)
	}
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
			pending.completedReplay = response
			pending.hasCompletedReplay = true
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
		next := sess.lruLinks[sessionLRUUser].next
		wasActive := sess.isActive
		retained := sess.retainedBytes()
		shard.historyBytes -= retained
		removedHistoryBytes += int64(retained)
		sess.historyBytes = 0
		sess.receiptBytes = 0
		shard.historyLRU.remove(sess, sessionLRUHistory)
		if sess.isLRULinked(sessionLRUShard) {
			shard.lru.remove(sess, sessionLRUShard)
			removedSessions++
		}
		sess.lruLinks[sessionLRUUser] = sessionLRULink{}
		sess.clearLRULinked(sessionLRUUser)
		sess.owner = nil
		if !wasActive {
			recycleEvictedSession(sess)
		}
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
