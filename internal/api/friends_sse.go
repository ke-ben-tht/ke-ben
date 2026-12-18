package api

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"keben/internal/store"
)

const (
	friendSSEChannelBuffer         = 96
	initialFriendReplayCap         = 4
	maxFriendReplayEventsPerUser   = 64
	friendReplayEventMaxAge        = 5 * time.Minute
	maxFriendSSEConnectionsPerUser = 8
	maxFriendSSEConnectionsTotal   = 4096
	friendReplayShardCount         = 32
	maxFriendReplayUsersPerShard   = 256
	maxFriendReplayTotalBytes      = 24 << 20
	maxFriendReplayBytesPerShard   = maxFriendReplayTotalBytes / friendReplayShardCount
	maxSSECoalesceFrames           = 16
	maxSSECoalesceBufCap           = 4 * 1024
	friendTypingExpiresInMS        = 4500
	friendTypingCoalesceWindow     = 1500 * time.Millisecond
	maxTypingCoalesceEntries       = 4096
)

var sseBatchBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 1024))
	},
}

func borrowSSEBatchBuf() *bytes.Buffer {
	buf := sseBatchBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseSSEBatchBuf(buf *bytes.Buffer) {
	if buf != nil && buf.Cap() <= maxSSECoalesceBufCap {
		buf.Reset()
		sseBatchBufPool.Put(buf)
	}
}

type FriendEvent struct {
	ID        string
	Seq       uint64
	Type      string
	wireFrame []byte
}

type friendResyncSSEPayload struct {
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
}

func newFriendHubBootNonce() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return strconv.FormatInt(time.Now().UTC().UnixNano(), 16)
	}
	var encoded [16]byte
	hex.Encode(encoded[:], raw[:])
	return string(encoded[:])
}

func buildFriendSSEWireFrame(eventID, safeEventType string, payload []byte) []byte {
	frame := make([]byte, 0, len("id: \nevent: \ndata: \n\n")+len(eventID)+len(safeEventType)+len(payload))
	if eventID != "" {
		frame = append(frame, "id: "...)
		frame = append(frame, eventID...)
		frame = append(frame, '\n')
	}
	frame = append(frame, "event: "...)
	frame = append(frame, safeEventType...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, payload...)
	frame = append(frame, "\n\n"...)
	return frame
}

func parseFriendLastEventID(raw string) (bootNonce string, seq uint64, hasValue bool, valid bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, false, false
	}
	prefix, numStr, found := strings.Cut(trimmed, "-")
	if !found || prefix == "" || numStr == "" {
		return "", 0, true, false
	}
	parsed, err := strconv.ParseUint(numStr, 10, 64)
	if err != nil || parsed == 0 {
		return "", 0, true, false
	}
	return prefix, parsed, true, true
}

func friendReplayShardIndex(userID string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(userID); i++ {
		h ^= uint32(userID[i])
		h *= 16777619
	}
	return h & (friendReplayShardCount - 1)
}

func friendEventBytes(ev FriendEvent) int64 {
	return int64(80 + len(ev.ID) + len(ev.Type) + len(ev.wireFrame))
}

type bufferedFriendEvent struct {
	event      FriendEvent
	recordedAt time.Time
}

type userFriendEventRing struct {
	userID        string
	items         []bufferedFriendEvent
	head          int
	count         int
	evictedMaxSeq uint64
	totalBytes    int64
	lastActivity  time.Time
	nextTicket    uint64
	deliveryTicketGate
	inLRU   bool
	lruPrev *userFriendEventRing
	lruNext *userFriendEventRing
}

func (r *userFriendEventRing) hasInFlightDelivery() bool {
	return r.deliverTicket.Load() <= r.nextTicket
}

func (r *userFriendEventRing) pruneBefore(cutoff time.Time) int64 {
	capLen := len(r.items)
	if capLen == 0 {
		return 0
	}
	var freedBytes int64
	for r.count > 0 && r.items[r.head].recordedAt.Before(cutoff) {
		if r.items[r.head].event.Seq > r.evictedMaxSeq {
			r.evictedMaxSeq = r.items[r.head].event.Seq
		}
		evBytes := friendEventBytes(r.items[r.head].event)
		r.totalBytes -= evBytes
		freedBytes += evBytes
		r.items[r.head] = bufferedFriendEvent{}
		r.head = (r.head + 1) % capLen
		r.count--
	}
	if r.totalBytes < 0 {
		r.totalBytes = 0
	}
	return freedBytes
}

func (r *userFriendEventRing) push(ev FriendEvent, recordedAt time.Time) int64 {
	r.lastActivity = recordedAt
	if len(r.items) == 0 {
		r.items = make([]bufferedFriendEvent, initialFriendReplayCap)
	} else if r.count == len(r.items) && len(r.items) < maxFriendReplayEventsPerUser {
		newCap := min(len(r.items)*2, maxFriendReplayEventsPerUser)
		grown := make([]bufferedFriendEvent, newCap)
		oldCap := len(r.items)
		for i := 0; i < r.count; i++ {
			grown[i] = r.items[(r.head+i)%oldCap]
		}
		r.items = grown
		r.head = 0
	}
	capLen := len(r.items)
	newBytes := friendEventBytes(ev)
	var deltaBytes int64
	if r.count == capLen {
		if r.items[r.head].event.Seq > r.evictedMaxSeq {
			r.evictedMaxSeq = r.items[r.head].event.Seq
		}
		oldBytes := friendEventBytes(r.items[r.head].event)
		deltaBytes = newBytes - oldBytes
		r.items[r.head] = bufferedFriendEvent{event: ev, recordedAt: recordedAt}
		r.head = (r.head + 1) % capLen
	} else {
		deltaBytes = newBytes
		tail := (r.head + r.count) % capLen
		r.items[tail] = bufferedFriendEvent{event: ev, recordedAt: recordedAt}
		r.count++
	}
	r.totalBytes += deltaBytes
	if r.totalBytes < 0 {
		r.totalBytes = 0
	}
	for offset := r.count - 1; offset > 0; offset-- {
		curIdx := (r.head + offset) % capLen
		prevIdx := (r.head + offset - 1) % capLen
		if r.items[prevIdx].event.Seq <= r.items[curIdx].event.Seq {
			break
		}
		r.items[prevIdx], r.items[curIdx] = r.items[curIdx], r.items[prevIdx]
	}
	return deltaBytes
}

func (r *userFriendEventRing) maxSeq() uint64 {
	maxVal := r.evictedMaxSeq
	capLen := len(r.items)
	if r.count > 0 && capLen > 0 {
		newest := r.items[(r.head+r.count-1)%capLen].event.Seq
		if newest > maxVal {
			maxVal = newest
		}
	}
	return maxVal
}

func (r *userFriendEventRing) clearAndAdvanceEvicted() int64 {
	if maxVal := r.maxSeq(); maxVal > r.evictedMaxSeq {
		r.evictedMaxSeq = maxVal
	}
	freedBytes := r.totalBytes
	for i := range r.items {
		r.items[i] = bufferedFriendEvent{}
	}
	r.items = nil
	r.head = 0
	r.count = 0
	r.totalBytes = 0
	return freedBytes
}

func (r *userFriendEventRing) replayAfter(lastSeq uint64, cutoff time.Time) ([]FriendEvent, bool, uint64, int64) {
	freedBytes := r.pruneBefore(cutoff)
	if r.evictedMaxSeq > 0 && lastSeq < r.evictedMaxSeq {
		return nil, true, 0, freedBytes
	}
	capLen := len(r.items)
	if r.count == 0 || capLen == 0 {
		return nil, false, 0, freedBytes
	}
	newest := r.items[(r.head+r.count-1)%capLen]
	if newest.event.Seq <= lastSeq {
		return nil, false, 0, freedBytes
	}
	lo, hi := 0, r.count
	for lo < hi {
		mid := lo + (hi-lo)/2
		if r.items[(r.head+mid)%capLen].event.Seq <= lastSeq {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	out := make([]FriendEvent, 0, r.count-lo)
	for offset := lo; offset < r.count; offset++ {
		out = append(out, r.items[(r.head+offset)%capLen].event)
	}
	var lastReplayedSeq uint64
	if len(out) > 0 {
		lastReplayedSeq = out[len(out)-1].Seq
	}
	return out, false, lastReplayedSeq, freedBytes
}

type friendReplayShard struct {
	mu                sync.Mutex
	rings             map[string]*userFriendEventRing
	evictedRingMaxSeq uint64
	totalBytes        int64
	lruHead           *userFriendEventRing
	lruTail           *userFriendEventRing
	_                 [16]byte
}

func (s *friendReplayShard) unlinkLRULocked(ring *userFriendEventRing) {
	if ring == nil || !ring.inLRU {
		return
	}
	if ring.lruPrev != nil {
		ring.lruPrev.lruNext = ring.lruNext
	} else {
		s.lruHead = ring.lruNext
	}
	if ring.lruNext != nil {
		ring.lruNext.lruPrev = ring.lruPrev
	} else {
		s.lruTail = ring.lruPrev
	}
	ring.lruPrev = nil
	ring.lruNext = nil
	ring.inLRU = false
}

func (s *friendReplayShard) touchLRULocked(ring *userFriendEventRing) {
	if ring == nil {
		return
	}
	if ring.inLRU && s.lruTail == ring {
		return
	}
	s.unlinkLRULocked(ring)
	ring.lruPrev = s.lruTail
	ring.lruNext = nil
	if s.lruTail != nil {
		s.lruTail.lruNext = ring
	} else {
		s.lruHead = ring
	}
	s.lruTail = ring
	ring.inLRU = true
}

func (s *friendReplayShard) moveToLRUHeadLocked(ring *userFriendEventRing) {
	if ring == nil {
		return
	}
	if ring.inLRU && s.lruHead == ring {
		return
	}
	s.unlinkLRULocked(ring)
	ring.lruPrev = nil
	ring.lruNext = s.lruHead
	if s.lruHead != nil {
		s.lruHead.lruPrev = ring
	} else {
		s.lruTail = ring
	}
	s.lruHead = ring
	ring.inLRU = true
}

func (s *friendReplayShard) deleteRingLocked(userID string, ring *userFriendEventRing) {
	if ring == nil {
		return
	}
	if maxVal := ring.maxSeq(); maxVal > s.evictedRingMaxSeq {
		s.evictedRingMaxSeq = maxVal
	}
	s.totalBytes -= ring.totalBytes
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}
	s.unlinkLRULocked(ring)
	delete(s.rings, userID)
}

func (s *friendReplayShard) evictLocked(cutoff time.Time, protectUserID string, needSlot bool) {
	for node := s.lruHead; node != nil; {
		next := node.lruNext
		if !node.lastActivity.Before(cutoff) {
			break
		}
		freed := node.pruneBefore(cutoff)
		s.totalBytes -= freed
		if node.count == 0 && node.userID != protectUserID && !node.hasInFlightDelivery() {
			s.deleteRingLocked(node.userID, node)
		}
		node = next
	}
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}

	if s.totalBytes > maxFriendReplayBytesPerShard && len(s.rings) > 1 {
		for uid, existing := range s.rings {
			freed := existing.pruneBefore(cutoff)
			s.totalBytes -= freed
			if existing.count == 0 && uid != protectUserID && !existing.hasInFlightDelivery() {
				s.deleteRingLocked(uid, existing)
			}
		}
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
	}

	for node := s.lruHead; node != nil &&
		((needSlot && len(s.rings) >= maxFriendReplayUsersPerShard) ||
			(s.totalBytes > maxFriendReplayBytesPerShard && len(s.rings) > 1)); {
		next := node.lruNext
		if node.userID != protectUserID && !node.hasInFlightDelivery() {
			s.deleteRingLocked(node.userID, node)
		}
		node = next
	}
}

type friendSubscriber struct {
	hub       *FriendHub
	id        uint64
	userID    string
	tokenHash string
	mu        sync.Mutex
	closed    bool
	removed   atomic.Bool
	events    chan FriendEvent
}

func (s *friendSubscriber) send(ev FriendEvent) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return true
	}
	select {
	case s.events <- ev:
		s.mu.Unlock()
		return true
	default:
		s.closed = true
		close(s.events)
		s.mu.Unlock()
		return false
	}
}

func (s *friendSubscriber) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.events)
	}
	s.mu.Unlock()
}

func (s *friendSubscriber) unsubscribe() {
	s.hub.removeSubscriber(s)
}

type friendSubSlot struct {
	primary  *friendSubscriber
	single   [1]*friendSubscriber
	overflow []*friendSubscriber
	snapshot []*friendSubscriber
}

func (slot *friendSubSlot) count() int {
	if slot == nil || slot.primary == nil {
		return 0
	}
	return 1 + len(slot.overflow)
}

func (slot *friendSubSlot) add(sub *friendSubscriber) {
	if slot.primary == nil {
		slot.primary = sub
		slot.single[0] = sub
		slot.snapshot = slot.single[:1:1]
		return
	}
	slot.overflow = append(slot.overflow, sub)
	next := make([]*friendSubscriber, 0, 1+len(slot.overflow))
	next = append(next, slot.primary)
	next = append(next, slot.overflow...)
	slot.snapshot = next
}

func (slot *friendSubSlot) remove(sub *friendSubscriber) bool {
	if slot == nil || slot.primary == nil {
		return false
	}
	if slot.primary == sub {
		if len(slot.overflow) == 0 {
			slot.primary = nil
			slot.snapshot = nil
			return true
		}
		lastIdx := len(slot.overflow) - 1
		slot.primary = slot.overflow[lastIdx]
		slot.overflow[lastIdx] = nil
		slot.overflow = slot.overflow[:lastIdx]
		next := make([]*friendSubscriber, 0, 1+len(slot.overflow))
		next = append(next, slot.primary)
		next = append(next, slot.overflow...)
		slot.snapshot = next
		return true
	}
	for idx, cur := range slot.overflow {
		if cur == sub {
			lastIdx := len(slot.overflow) - 1
			slot.overflow[idx] = slot.overflow[lastIdx]
			slot.overflow[lastIdx] = nil
			slot.overflow = slot.overflow[:lastIdx]
			next := make([]*friendSubscriber, 0, 1+len(slot.overflow))
			next = append(next, slot.primary)
			next = append(next, slot.overflow...)
			slot.snapshot = next
			return true
		}
	}
	return false
}

type friendSubShard struct {
	mu     sync.RWMutex
	closed bool
	slots  map[string]*friendSubSlot
	_      [32]byte
}

type FriendHub struct {
	bootNonce    string
	nextEventSeq atomic.Uint64
	nextSubID    atomic.Uint64
	activeCount  atomic.Int64
	closedAtomic atomic.Bool
	done         chan struct{}
	closeOnce    sync.Once
	userShards   [friendReplayShardCount]friendSubShard
	tokenShards  [friendReplayShardCount]friendSubShard
	replayShards [friendReplayShardCount]friendReplayShard
	maxPerUser   int
	maxTotal     int
	now          func() time.Time
}

func NewFriendHub() *FriendHub {
	hub := &FriendHub{
		bootNonce:  newFriendHubBootNonce(),
		done:       make(chan struct{}),
		maxPerUser: maxFriendSSEConnectionsPerUser,
		maxTotal:   maxFriendSSEConnectionsTotal,
		now:        time.Now,
	}
	for i := range hub.replayShards {
		hub.replayShards[i].rings = make(map[string]*userFriendEventRing, 16)
		hub.userShards[i].slots = make(map[string]*friendSubSlot, 16)
		hub.tokenShards[i].slots = make(map[string]*friendSubSlot, 16)
	}
	return hub
}

func (hub *FriendHub) formatEventID(seq uint64) string {
	var buf [40]byte
	out := append(buf[:0], hub.bootNonce...)
	out = append(out, '-')
	out = strconv.AppendUint(out, seq, 10)
	return string(out)
}

func (hub *FriendHub) currentTime() time.Time {
	if hub != nil && hub.now != nil {
		return hub.now()
	}
	return time.Now()
}

func (hub *FriendHub) Done() <-chan struct{} {
	return hub.done
}

func (hub *FriendHub) Close() {
	if hub == nil {
		return
	}
	hub.closeOnce.Do(func() {
		hub.closedAtomic.Store(true)
		close(hub.done)
		for i := range hub.userShards {
			shard := &hub.userShards[i]
			shard.mu.Lock()
			shard.closed = true
			shard.mu.Unlock()
		}
		for i := range hub.tokenShards {
			shard := &hub.tokenShards[i]
			shard.mu.Lock()
			shard.closed = true
			shard.mu.Unlock()
		}
	})
}

func (hub *FriendHub) removeSubscriber(sub *friendSubscriber) {
	if hub == nil || sub == nil {
		return
	}
	if !sub.removed.CompareAndSwap(false, true) {
		return
	}
	hub.activeCount.Add(-1)
	if sub.userID != "" {
		userShard := &hub.userShards[friendReplayShardIndex(sub.userID)]
		userShard.mu.Lock()
		if slot := userShard.slots[sub.userID]; slot != nil {
			slot.remove(sub)
			if slot.count() == 0 {
				delete(userShard.slots, sub.userID)
			}
		}
		userShard.mu.Unlock()
	}
	if sub.tokenHash != "" {
		tokenShard := &hub.tokenShards[friendReplayShardIndex(sub.tokenHash)]
		tokenShard.mu.Lock()
		if slot := tokenShard.slots[sub.tokenHash]; slot != nil {
			slot.remove(sub)
			if slot.count() == 0 {
				delete(tokenShard.slots, sub.tokenHash)
			}
		}
		tokenShard.mu.Unlock()
	}
	sub.close()
}

func (hub *FriendHub) tryAcquireConnectionSlot() bool {
	if hub.maxTotal <= 0 {
		hub.activeCount.Add(1)
		return true
	}
	for {
		cur := hub.activeCount.Load()
		if cur >= int64(hub.maxTotal) {
			return false
		}
		if hub.activeCount.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

func (hub *FriendHub) SubscribeSessionFrom(
	userID, tokenHash, rawLastEventID string,
) (<-chan FriendEvent, []FriendEvent, bool, []byte, uint64, func(), error) {
	cleanUserID := strings.TrimSpace(userID)
	cleanTokenHash := strings.TrimSpace(tokenHash)

	if hub.closedAtomic.Load() {
		return nil, nil, false, nil, 0, func() {}, errHubClosed
	}
	if !hub.tryAcquireConnectionSlot() {
		return nil, nil, false, nil, 0, func() {}, errSSEConnectionLimitReached
	}

	subID := hub.nextSubID.Add(1)
	sub := &friendSubscriber{
		hub:       hub,
		id:        subID,
		userID:    cleanUserID,
		tokenHash: cleanTokenHash,
		events:    make(chan FriendEvent, friendSSEChannelBuffer),
	}

	if cleanUserID != "" {
		userShard := &hub.userShards[friendReplayShardIndex(cleanUserID)]
		userShard.mu.Lock()
		if userShard.closed || hub.closedAtomic.Load() {
			userShard.mu.Unlock()
			hub.activeCount.Add(-1)
			return nil, nil, false, nil, 0, func() {}, errHubClosed
		}
		slot := userShard.slots[cleanUserID]
		if hub.maxPerUser > 0 && slot.count() >= hub.maxPerUser {
			userShard.mu.Unlock()
			hub.activeCount.Add(-1)
			return nil, nil, false, nil, 0, func() {}, errSSEConnectionLimitReached
		}
		if slot == nil {
			slot = &friendSubSlot{}
			userShard.slots[cleanUserID] = slot
		}
		slot.add(sub)
		userShard.mu.Unlock()
	} else {
		if hub.closedAtomic.Load() {
			hub.activeCount.Add(-1)
			return nil, nil, false, nil, 0, func() {}, errHubClosed
		}
	}

	if cleanTokenHash != "" {
		tokenShard := &hub.tokenShards[friendReplayShardIndex(cleanTokenHash)]
		tokenShard.mu.Lock()
		if tokenShard.closed || hub.closedAtomic.Load() {
			tokenShard.mu.Unlock()
			hub.removeSubscriber(sub)
			return nil, nil, false, nil, 0, func() {}, errHubClosed
		}
		if sub.removed.Load() {
			tokenShard.mu.Unlock()
			return sub.events, nil, false, nil, 0, sub.unsubscribe, nil
		}
		slot := tokenShard.slots[cleanTokenHash]
		if slot == nil {
			slot = &friendSubSlot{}
			tokenShard.slots[cleanTokenHash] = slot
		}
		slot.add(sub)
		tokenShard.mu.Unlock()
	}

	var replay []FriendEvent
	var needsResync bool
	var resyncFrame []byte
	var lastReplayedSeq uint64

	reqBoot, reqSeq, hasLastID, validLastID := parseFriendLastEventID(rawLastEventID)
	if hasLastID {
		currentSeq := hub.nextEventSeq.Load()
		if !validLastID || reqBoot != hub.bootNonce || reqSeq > currentSeq {
			needsResync = true
		} else if cleanUserID != "" {
			now := hub.currentTime()
			cutoff := now.Add(-friendReplayEventMaxAge)
			shard := &hub.replayShards[friendReplayShardIndex(cleanUserID)]
			shard.mu.Lock()
			ring := shard.rings[cleanUserID]
			if ring != nil {
				var freedBytes int64
				replay, needsResync, lastReplayedSeq, freedBytes = ring.replayAfter(reqSeq, cutoff)
				shard.totalBytes -= freedBytes
				if shard.totalBytes < 0 {
					shard.totalBytes = 0
				}
				if ring.count == 0 && !ring.hasInFlightDelivery() {
					shard.deleteRingLocked(cleanUserID, ring)
				}
			} else if shard.evictedRingMaxSeq > 0 && reqSeq < shard.evictedRingMaxSeq {
				needsResync = true
			}
			shard.mu.Unlock()
		}
	}

	if needsResync {
		replay = nil
		resyncSeq := hub.nextEventSeq.Add(1)
		lastReplayedSeq = resyncSeq
		var stack [128]byte
		resyncPayload := appendResyncPayloadJSON(stack[:0], "resync", store.FormatTime(hub.currentTime().UTC()))
		resyncFrame = buildFriendSSEWireFrame(hub.formatEventID(resyncSeq), "resync", resyncPayload)
	}

	return sub.events, replay, needsResync, resyncFrame, lastReplayedSeq, sub.unsubscribe, nil
}

func (hub *FriendHub) DisconnectUser(userID string) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" {
		return
	}
	userShard := &hub.userShards[friendReplayShardIndex(cleanUserID)]
	userShard.mu.Lock()
	slot := userShard.slots[cleanUserID]
	var targets []*friendSubscriber
	if slot != nil {
		targets = slot.snapshot
		delete(userShard.slots, cleanUserID)
	}
	userShard.mu.Unlock()

	for _, sub := range targets {
		hub.removeSubscriber(sub)
	}
}

func (hub *FriendHub) DisconnectToken(tokenHash string) {
	cleanHash := strings.TrimSpace(tokenHash)
	if hub == nil || cleanHash == "" {
		return
	}
	tokenShard := &hub.tokenShards[friendReplayShardIndex(cleanHash)]
	tokenShard.mu.Lock()
	slot := tokenShard.slots[cleanHash]
	var targets []*friendSubscriber
	if slot != nil {
		targets = slot.snapshot
		delete(tokenShard.slots, cleanHash)
	}
	tokenShard.mu.Unlock()

	for _, sub := range targets {
		hub.removeSubscriber(sub)
	}
}

func (hub *FriendHub) InvalidateReplay(userIDs ...string) {
	if hub == nil || len(userIDs) == 0 {
		return
	}
	for _, userID := range userIDs {
		cleanUserID := strings.TrimSpace(userID)
		if cleanUserID == "" {
			continue
		}
		shard := &hub.replayShards[friendReplayShardIndex(cleanUserID)]
		shard.mu.Lock()
		ring := shard.rings[cleanUserID]
		if ring != nil {
			freed := ring.clearAndAdvanceEvicted()
			shard.totalBytes -= freed
			if shard.totalBytes < 0 {
				shard.totalBytes = 0
			}
			shard.moveToLRUHeadLocked(ring)
		}
		shard.mu.Unlock()
	}
}

func (hub *FriendHub) Publish(userID, eventType string, payload any) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || hub.closedAtomic.Load() {
		return
	}

	rawPayload, bp, buf, err := encodeSSEPayloadPooled(payload)
	if err != nil {
		return
	}
	safeType := sanitizeSSEFieldValue(eventType)
	hub.publishRaw(cleanUserID, safeType, rawPayload)
	releaseSSEPayloadPooled(bp, buf)
}

func (hub *FriendHub) PublishToUsers(userIDs []string, eventType string, payload any) {
	if hub == nil || len(userIDs) == 0 || hub.closedAtomic.Load() {
		return
	}
	rawPayload, bp, buf, err := encodeSSEPayloadPooled(payload)
	if err != nil {
		return
	}
	safeType := sanitizeSSEFieldValue(eventType)
	for _, userID := range userIDs {
		cleanUserID := strings.TrimSpace(userID)
		if cleanUserID == "" {
			continue
		}
		hub.publishRaw(cleanUserID, safeType, rawPayload)
	}
	releaseSSEPayloadPooled(bp, buf)
}

func (hub *FriendHub) publishRaw(cleanUserID, safeType string, rawPayload []byte) {
	shardIdx := friendReplayShardIndex(cleanUserID)
	shard := &hub.replayShards[shardIdx]
	userShard := &hub.userShards[shardIdx]

	shard.mu.Lock()
	if hub.closedAtomic.Load() {
		shard.mu.Unlock()
		return
	}
	seq := hub.nextEventSeq.Add(1)
	eventID := hub.formatEventID(seq)
	ev := FriendEvent{
		ID:        eventID,
		Seq:       seq,
		Type:      safeType,
		wireFrame: buildFriendSSEWireFrame(eventID, safeType, rawPayload),
	}

	now := hub.currentTime()
	cutoff := now.Add(-friendReplayEventMaxAge)
	ring := shard.rings[cleanUserID]
	if ring == nil {
		if len(shard.rings) >= maxFriendReplayUsersPerShard || shard.totalBytes >= maxFriendReplayBytesPerShard {
			shard.evictLocked(cutoff, "", true)
		}
		ring = &userFriendEventRing{
			userID:        cleanUserID,
			evictedMaxSeq: shard.evictedRingMaxSeq,
		}
		ring.deliverTicket.Store(1)
		shard.rings[cleanUserID] = ring
	}
	freed := ring.pruneBefore(cutoff)
	delta := ring.push(ev, now)
	shard.touchLRULocked(ring)
	shard.totalBytes += delta - freed
	if shard.totalBytes < 0 {
		shard.totalBytes = 0
	}
	if shard.totalBytes > maxFriendReplayBytesPerShard && len(shard.rings) > 1 {
		shard.evictLocked(cutoff, cleanUserID, false)
	}

	userShard.mu.RLock()
	closed := userShard.closed
	var subs []*friendSubscriber
	if slot := userShard.slots[cleanUserID]; slot != nil {
		subs = slot.snapshot
	}
	userShard.mu.RUnlock()
	var myTicket uint64
	if !closed && len(subs) > 0 {
		ring.nextTicket++
		myTicket = ring.nextTicket
	}
	shard.mu.Unlock()
	if closed || len(subs) == 0 {
		return
	}

	ring.wait(myTicket)
	var overflowed []*friendSubscriber
	for _, sub := range subs {
		if !sub.send(ev) {
			overflowed = append(overflowed, sub)
		}
	}
	ring.advance(myTicket)
	for _, sub := range overflowed {
		hub.removeSubscriber(sub)
	}
}

func (hub *FriendHub) PublishEphemeral(userID, eventType string, payload any) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || hub.closedAtomic.Load() {
		return
	}

	userShard := &hub.userShards[friendReplayShardIndex(cleanUserID)]
	userShard.mu.RLock()
	closed := userShard.closed
	var subs []*friendSubscriber
	if slot := userShard.slots[cleanUserID]; slot != nil {
		subs = slot.snapshot
	}
	userShard.mu.RUnlock()
	if closed || len(subs) == 0 {
		return
	}

	rawPayload, bp, buf, err := encodeSSEPayloadPooled(payload)
	if err != nil {
		return
	}
	safeType := sanitizeSSEFieldValue(eventType)
	ev := FriendEvent{
		Type:      safeType,
		wireFrame: buildFriendSSEWireFrame("", safeType, rawPayload),
	}
	releaseSSEPayloadPooled(bp, buf)

	hub.fanout(subs, ev)
}

func (hub *FriendHub) fanout(subs []*friendSubscriber, ev FriendEvent) {
	var overflowed []*friendSubscriber
	for _, sub := range subs {
		if !sub.send(ev) {
			overflowed = append(overflowed, sub)
		}
	}
	for _, sub := range overflowed {
		hub.removeSubscriber(sub)
	}
}
