package api

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"hash/maphash"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"keben/internal/store"
)

const (
	friendSSEChannelBuffer             = 96
	initialFriendReplayCap             = 4
	maxFriendReplayEventsPerUser       = 64
	friendReplayEventMaxAge            = 5 * time.Minute
	maxFriendSSEConnectionsPerUser     = 8
	maxFriendSSEConnectionsTotal       = 4096
	friendReplayShardCount             = 32
	maxFriendReplayUsersPerShard       = 256
	maxFriendEvictedWatermarksPerShard = 512
	maxFriendReplayTotalBytes          = 24 << 20
	maxFriendReplayBytesPerShard       = maxFriendReplayTotalBytes / friendReplayShardCount
	maxSSECoalesceFrames               = 16
	maxSSECoalesceBufCap               = 16 * 1024
	friendTypingExpiresInMS            = 4500
	friendTypingCoalesceWindow         = 1500 * time.Millisecond
	maxTypingCoalesceEntries           = 4096
)

var (
	friendReplayShardSeed = maphash.MakeSeed()
	sseBatchBufPool       = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, 1024))
		},
	}
)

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

type inlineFriendEventSmall struct {
	ev  FriendEvent
	buf [192]byte
}

type inlineFriendEventMedium struct {
	ev  FriendEvent
	buf [320]byte
}

type inlineFriendEventLarge struct {
	ev  FriendEvent
	buf [448]byte
}

func decimalUint64Len(value uint64) int {
	digits := 1
	for value >= 10 {
		value /= 10
		digits++
	}
	return digits
}

func sseWireFrameExactLen(bootNonce string, seq uint64, safeEventType string, payload []byte) int {
	total := len("event: \ndata: \n\n") + len(safeEventType) + len(payload)
	if seq > 0 {
		total += len("id: \n") + decimalUint64Len(seq)
		if bootNonce != "" {
			total += len(bootNonce) + 1
		}
	}
	return total
}

func appendSSEWireFrameWithBootSeq(dst []byte, bootNonce string, seq uint64, safeEventType string, payload []byte) ([]byte, int, int) {
	idStart := 0
	idLen := 0
	if seq > 0 {
		dst = append(dst, "id: "...)
		idStart = len(dst)
		if bootNonce != "" {
			dst = append(dst, bootNonce...)
			dst = append(dst, '-')
		}
		dst = strconv.AppendUint(dst, seq, 10)
		idLen = len(dst) - idStart
		dst = append(dst, '\n')
	}
	dst = append(dst, "event: "...)
	dst = append(dst, safeEventType...)
	dst = append(dst, "\ndata: "...)
	dst = append(dst, payload...)
	dst = append(dst, "\n\n"...)
	return dst, idStart, idLen
}

func newFriendEventWithWireFrame(bootNonce string, seq uint64, safeType string, rawPayload []byte) *FriendEvent {
	needed := sseWireFrameExactLen(bootNonce, seq, safeType, rawPayload)
	var ev *FriendEvent
	var dst []byte
	switch {
	case needed <= len(inlineFriendEventSmall{}.buf):
		holder := new(inlineFriendEventSmall)
		ev = &holder.ev
		dst = holder.buf[:0]
	case needed <= len(inlineFriendEventMedium{}.buf):
		holder := new(inlineFriendEventMedium)
		ev = &holder.ev
		dst = holder.buf[:0]
	case needed <= len(inlineFriendEventLarge{}.buf):
		holder := new(inlineFriendEventLarge)
		ev = &holder.ev
		dst = holder.buf[:0]
	default:
		ev = &FriendEvent{}
		dst = make([]byte, 0, needed)
	}
	wireFrame, idStart, idLen := appendSSEWireFrameWithBootSeq(dst, bootNonce, seq, safeType, rawPayload)
	if idLen > 0 {
		ev.ID = unsafe.String(&wireFrame[idStart], idLen)
	}
	ev.Seq = seq
	ev.Type = safeType
	ev.wireFrame = wireFrame
	return ev
}

func newSSEBootNonce() string {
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

func buildSSEWireFrameWithBootSeq(bootNonce string, seq uint64, safeEventType string, payload []byte) ([]byte, int, int) {
	needed := sseWireFrameExactLen(bootNonce, seq, safeEventType, payload)
	frame := make([]byte, 0, needed)
	return appendSSEWireFrameWithBootSeq(frame, bootNonce, seq, safeEventType, payload)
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
	h := maphash.String(friendReplayShardSeed, userID)
	return uint32(h^(h>>32)) & (friendReplayShardCount - 1)
}

func friendEventBytes(ev *FriendEvent) int64 {
	if ev == nil {
		return 0
	}
	return int64(80 + len(ev.ID) + len(ev.Type) + len(ev.wireFrame))
}

type bufferedFriendEvent struct {
	event      *FriendEvent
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

func (r *userFriendEventRing) push(ev *FriendEvent, recordedAt time.Time) int64 {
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
	ringMaxSeq := r.evictedMaxSeq
	capLen := len(r.items)
	if r.count > 0 && capLen > 0 {
		newest := r.items[(r.head+r.count-1)%capLen].event.Seq
		if newest > ringMaxSeq {
			ringMaxSeq = newest
		}
	}
	return ringMaxSeq
}

func (r *userFriendEventRing) clearAndAdvanceEvicted() int64 {
	if ringMaxSeq := r.maxSeq(); ringMaxSeq > r.evictedMaxSeq {
		r.evictedMaxSeq = ringMaxSeq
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

func (r *userFriendEventRing) replayAfter(lastSeq uint64, cutoff time.Time) ([]*FriendEvent, bool, uint64, int64) {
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
	out := make([]*FriendEvent, 0, r.count-lo)
	for offset := lo; offset < r.count; offset++ {
		out = append(out, r.items[(r.head+offset)%capLen].event)
	}
	var lastReplayedSeq uint64
	if len(out) > 0 {
		lastReplayedSeq = out[len(out)-1].Seq
	}
	return out, false, lastReplayedSeq, freedBytes
}

type evictedRingWatermark struct {
	maxSeq          uint64
	capacityEvicted bool
}

type friendReplayShardData struct {
	mu                    sync.Mutex
	rings                 map[string]*userFriendEventRing
	evictedRingMaxSeq     uint64
	evictedOverflowMaxSeq uint64
	evictedByUser         map[string]evictedRingWatermark
	evictedOrder          []string
	evictedOrderHead      int
	evictedOrderCount     int
	totalBytes            int64
	lruHead               *userFriendEventRing
	lruTail               *userFriendEventRing
}

type friendReplayShard struct {
	friendReplayShardData
	_ [(64 - unsafe.Sizeof(friendReplayShardData{})%64) % 64]byte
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

func (s *friendReplayShard) recordEvictedRingLocked(userID string, ringMaxSeq uint64, capacityEvicted bool) {
	if ringMaxSeq == 0 {
		return
	}
	if ringMaxSeq > s.evictedRingMaxSeq {
		s.evictedRingMaxSeq = ringMaxSeq
	}
	if s.evictedByUser == nil {
		s.evictedByUser = make(map[string]evictedRingWatermark, 16)
	}
	if prev, exists := s.evictedByUser[userID]; exists {
		if ringMaxSeq > prev.maxSeq {
			prev.maxSeq = ringMaxSeq
		}
		if capacityEvicted {
			prev.capacityEvicted = true
		}
		s.evictedByUser[userID] = prev
		return
	}
	if len(s.evictedByUser) >= maxFriendEvictedWatermarksPerShard && s.evictedOrderCount > 0 {
		oldestUserID := s.evictedOrder[s.evictedOrderHead]
		s.evictedOrder[s.evictedOrderHead] = ""
		s.evictedOrderHead = (s.evictedOrderHead + 1) % len(s.evictedOrder)
		s.evictedOrderCount--
		if evicted, ok := s.evictedByUser[oldestUserID]; ok {
			delete(s.evictedByUser, oldestUserID)
			if evicted.maxSeq > s.evictedOverflowMaxSeq {
				s.evictedOverflowMaxSeq = evicted.maxSeq
			}
		}
	}
	if len(s.evictedOrder) == 0 {
		s.evictedOrder = make([]string, 16)
	} else if s.evictedOrderCount == len(s.evictedOrder) && len(s.evictedOrder) < maxFriendEvictedWatermarksPerShard {
		nextCap := min(len(s.evictedOrder)*2, maxFriendEvictedWatermarksPerShard)
		grown := make([]string, nextCap)
		oldCap := len(s.evictedOrder)
		for index := 0; index < s.evictedOrderCount; index++ {
			grown[index] = s.evictedOrder[(s.evictedOrderHead+index)%oldCap]
		}
		s.evictedOrder = grown
		s.evictedOrderHead = 0
	}
	tail := (s.evictedOrderHead + s.evictedOrderCount) % len(s.evictedOrder)
	s.evictedOrder[tail] = userID
	s.evictedOrderCount++
	s.evictedByUser[userID] = evictedRingWatermark{
		maxSeq:          ringMaxSeq,
		capacityEvicted: capacityEvicted,
	}
}

func (s *friendReplayShard) evictedSeqForLocked(userID string) uint64 {
	watermark := s.evictedOverflowMaxSeq
	if perUser, ok := s.evictedByUser[userID]; ok && perUser.maxSeq > watermark {
		watermark = perUser.maxSeq
	}
	return watermark
}

func (s *friendReplayShard) needsResyncForMissingRingLocked(userID string, reqSeq uint64) bool {
	if s.evictedOverflowMaxSeq > 0 && reqSeq < s.evictedOverflowMaxSeq {
		return true
	}
	if perUser, ok := s.evictedByUser[userID]; ok && perUser.maxSeq > 0 {
		if reqSeq < perUser.maxSeq {
			return true
		}
		if perUser.capacityEvicted && reqSeq == perUser.maxSeq {
			return true
		}
	}
	return false
}

func (s *friendReplayShard) deleteRingLocked(userID string, ring *userFriendEventRing, capacityEvicted bool) {
	if ring == nil {
		return
	}
	s.recordEvictedRingLocked(userID, ring.maxSeq(), capacityEvicted)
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
			s.deleteRingLocked(node.userID, node, false)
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
				s.deleteRingLocked(uid, existing, false)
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
			s.deleteRingLocked(node.userID, node, true)
		}
		node = next
	}
}

type friendSubscriber struct {
	hub       *FriendHub
	userID    string
	tokenHash string
	mu        sync.Mutex
	events    chan *FriendEvent
	notify    chan struct{}
	overflow  []*FriendEvent
	inlineBuf [4]*FriendEvent
	selfSlice [1]*friendSubscriber
	head      uint16
	count     uint16
	closed    bool
	removed   atomic.Bool
}

type FriendSubscription struct {
	sub *friendSubscriber
}

func (sub FriendSubscription) Ready() <-chan struct{} {
	if sub.sub == nil {
		return nil
	}
	return sub.sub.notify
}

func (sub FriendSubscription) Drain(dst []*FriendEvent, maxCount int) ([]*FriendEvent, bool) {
	subscriber := sub.sub
	if subscriber == nil {
		return dst, false
	}
	subscriber.mu.Lock()
	if subscriber.count == 0 {
		stillOpen := !subscriber.closed
		subscriber.mu.Unlock()
		return dst, stillOpen
	}
	toTake := int(subscriber.count)
	if maxCount > 0 && toTake > maxCount {
		toTake = maxCount
	}
	if subscriber.overflow == nil {
		mask := len(subscriber.inlineBuf) - 1
		head := int(subscriber.head)
		for range toTake {
			dst = append(dst, subscriber.inlineBuf[head])
			subscriber.inlineBuf[head] = nil
			head = (head + 1) & mask
		}
		subscriber.head = uint16(head)
		subscriber.count -= uint16(toTake)
	} else {
		capLen := len(subscriber.overflow)
		head := int(subscriber.head)
		for range toTake {
			dst = append(dst, subscriber.overflow[head])
			subscriber.overflow[head] = nil
			head = (head + 1) % capLen
		}
		subscriber.head = uint16(head)
		subscriber.count -= uint16(toTake)
		if subscriber.count == 0 {
			subscriber.head = 0
			if len(subscriber.overflow) >= 32 {
				subscriber.overflow = nil
			}
		}
	}
	if subscriber.count > 0 && !subscriber.closed {
		select {
		case subscriber.notify <- struct{}{}:
		default:
		}
	}
	stillHasMoreOrOpen := subscriber.count > 0 || !subscriber.closed
	subscriber.mu.Unlock()
	return dst, stillHasMoreOrOpen
}

func (sub FriendSubscription) Unsubscribe() {
	if sub.sub != nil && sub.sub.hub != nil {
		sub.sub.hub.removeSubscriber(sub.sub)
	}
}

func (s *friendSubscriber) send(ev *FriendEvent) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return true
	}
	if s.events != nil {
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
	if int(s.count) >= friendSSEChannelBuffer {
		s.closed = true
		close(s.notify)
		s.mu.Unlock()
		return false
	}
	if s.overflow == nil && int(s.count) < len(s.inlineBuf) {
		tail := (int(s.head) + int(s.count)) & (len(s.inlineBuf) - 1)
		s.inlineBuf[tail] = ev
		s.count++
	} else {
		if s.overflow == nil {
			s.overflow = make([]*FriendEvent, 8)
			mask := len(s.inlineBuf) - 1
			for index := 0; index < int(s.count); index++ {
				srcIdx := (int(s.head) + index) & mask
				s.overflow[index] = s.inlineBuf[srcIdx]
				s.inlineBuf[srcIdx] = nil
			}
			s.head = 0
		} else if int(s.count) == len(s.overflow) {
			nextCap := min(len(s.overflow)*2, friendSSEChannelBuffer)
			grown := make([]*FriendEvent, nextCap)
			oldCap := len(s.overflow)
			for index := 0; index < int(s.count); index++ {
				grown[index] = s.overflow[(int(s.head)+index)%oldCap]
			}
			s.overflow = grown
			s.head = 0
		}
		tail := (int(s.head) + int(s.count)) % len(s.overflow)
		s.overflow[tail] = ev
		s.count++
	}
	select {
	case s.notify <- struct{}{}:
	default:
	}
	s.mu.Unlock()
	return true
}

func (s *friendSubscriber) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		if s.events != nil {
			close(s.events)
		} else if s.notify != nil {
			close(s.notify)
		}
	}
	s.mu.Unlock()
}

func (s *friendSubscriber) unsubscribe() {
	s.hub.removeSubscriber(s)
}

type friendSubscriberEntry struct {
	primary  *friendSubscriber
	overflow []*friendSubscriber
	snapshot []*friendSubscriber
}

func (entry friendSubscriberEntry) count() int {
	if entry.primary == nil {
		return 0
	}
	return 1 + len(entry.overflow)
}

func (entry friendSubscriberEntry) add(sub *friendSubscriber) friendSubscriberEntry {
	if entry.primary == nil {
		entry.primary = sub
		entry.snapshot = sub.selfSlice[:1:1]
		return entry
	}
	entry.overflow = append(entry.overflow, sub)
	next := make([]*friendSubscriber, 0, 1+len(entry.overflow))
	next = append(next, entry.primary)
	next = append(next, entry.overflow...)
	entry.snapshot = next
	return entry
}

func (entry friendSubscriberEntry) remove(sub *friendSubscriber) (friendSubscriberEntry, bool) {
	if entry.primary == nil {
		return entry, false
	}
	if entry.primary == sub {
		if len(entry.overflow) == 0 {
			return friendSubscriberEntry{}, true
		}
		lastIdx := len(entry.overflow) - 1
		entry.primary = entry.overflow[lastIdx]
		entry.overflow[lastIdx] = nil
		entry.overflow = entry.overflow[:lastIdx]
		if len(entry.overflow) == 0 {
			entry.overflow = nil
			entry.snapshot = entry.primary.selfSlice[:1:1]
			return entry, true
		}
		next := make([]*friendSubscriber, 0, 1+len(entry.overflow))
		next = append(next, entry.primary)
		next = append(next, entry.overflow...)
		entry.snapshot = next
		return entry, true
	}
	for idx, cur := range entry.overflow {
		if cur == sub {
			lastIdx := len(entry.overflow) - 1
			entry.overflow[idx] = entry.overflow[lastIdx]
			entry.overflow[lastIdx] = nil
			entry.overflow = entry.overflow[:lastIdx]
			if len(entry.overflow) == 0 {
				entry.overflow = nil
				entry.snapshot = entry.primary.selfSlice[:1:1]
				return entry, true
			}
			next := make([]*friendSubscriber, 0, 1+len(entry.overflow))
			next = append(next, entry.primary)
			next = append(next, entry.overflow...)
			entry.snapshot = next
			return entry, true
		}
	}
	return entry, false
}

type friendSubscriberShardData struct {
	mu     sync.RWMutex
	closed bool
	slots  map[string]friendSubscriberEntry
}

type friendSubscriberShard struct {
	friendSubscriberShardData
	_ [(64 - unsafe.Sizeof(friendSubscriberShardData{})%64) % 64]byte
}

var (
	_ [0]byte = [unsafe.Sizeof(friendReplayShard{}) % 64]byte{}
	_ [0]byte = [unsafe.Sizeof(friendSubscriberShard{}) % 64]byte{}
)

type FriendHub struct {
	bootNonce    string
	nextEventSeq atomic.Uint64
	activeCount  atomic.Int64
	closedAtomic atomic.Bool
	done         chan struct{}
	closeOnce    sync.Once
	userShards   [friendReplayShardCount]friendSubscriberShard
	tokenShards  [friendReplayShardCount]friendSubscriberShard
	replayShards [friendReplayShardCount]friendReplayShard
	maxPerUser   int
	maxTotal     int
	now          func() time.Time
}

func NewFriendHub() *FriendHub {
	hub := &FriendHub{
		bootNonce:  newSSEBootNonce(),
		done:       make(chan struct{}),
		maxPerUser: maxFriendSSEConnectionsPerUser,
		maxTotal:   maxFriendSSEConnectionsTotal,
		now:        time.Now,
	}
	for i := range hub.replayShards {
		hub.replayShards[i].rings = make(map[string]*userFriendEventRing, 16)
		hub.userShards[i].slots = make(map[string]friendSubscriberEntry, 16)
		hub.tokenShards[i].slots = make(map[string]friendSubscriberEntry, 16)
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
		if entry, exists := userShard.slots[sub.userID]; exists {
			if updated, removed := entry.remove(sub); removed {
				if updated.count() == 0 {
					delete(userShard.slots, sub.userID)
				} else {
					userShard.slots[sub.userID] = updated
				}
			}
		}
		userShard.mu.Unlock()
	}
	if sub.tokenHash != "" {
		tokenShard := &hub.tokenShards[friendReplayShardIndex(sub.tokenHash)]
		tokenShard.mu.Lock()
		if entry, exists := tokenShard.slots[sub.tokenHash]; exists {
			if updated, removed := entry.remove(sub); removed {
				if updated.count() == 0 {
					delete(tokenShard.slots, sub.tokenHash)
				} else {
					tokenShard.slots[sub.tokenHash] = updated
				}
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

func (hub *FriendHub) SubscribeStream(
	userID, tokenHash, rawLastEventID string,
) (FriendSubscription, []*FriendEvent, bool, []byte, uint64, error) {
	sub, replay, needsResync, resyncFrame, lastReplayedSeq, err := hub.subscribeInternal(userID, tokenHash, rawLastEventID, false)
	if err != nil {
		return FriendSubscription{}, nil, false, nil, 0, err
	}
	return FriendSubscription{sub: sub}, replay, needsResync, resyncFrame, lastReplayedSeq, nil
}

func (hub *FriendHub) SubscribeSessionFrom(
	userID, tokenHash, rawLastEventID string,
) (<-chan *FriendEvent, []*FriendEvent, bool, []byte, uint64, func(), error) {
	sub, replay, needsResync, resyncFrame, lastReplayedSeq, err := hub.subscribeInternal(userID, tokenHash, rawLastEventID, true)
	if err != nil {
		return nil, nil, false, nil, 0, func() {}, err
	}
	return sub.events, replay, needsResync, resyncFrame, lastReplayedSeq, sub.unsubscribe, nil
}

func (hub *FriendHub) subscribeInternal(
	userID, tokenHash, rawLastEventID string,
	useEventChannel bool,
) (*friendSubscriber, []*FriendEvent, bool, []byte, uint64, error) {
	cleanUserID := strings.TrimSpace(userID)
	cleanTokenHash := strings.TrimSpace(tokenHash)

	if hub.closedAtomic.Load() {
		return nil, nil, false, nil, 0, errHubClosed
	}
	if !hub.tryAcquireConnectionSlot() {
		return nil, nil, false, nil, 0, errSSEConnectionLimitReached
	}

	sub := &friendSubscriber{
		hub:       hub,
		userID:    cleanUserID,
		tokenHash: cleanTokenHash,
	}
	if useEventChannel {
		sub.events = make(chan *FriendEvent, friendSSEChannelBuffer)
	} else {
		sub.notify = make(chan struct{}, 1)
	}
	sub.selfSlice[0] = sub

	if cleanUserID != "" {
		userShard := &hub.userShards[friendReplayShardIndex(cleanUserID)]
		userShard.mu.Lock()
		if userShard.closed || hub.closedAtomic.Load() {
			userShard.mu.Unlock()
			hub.activeCount.Add(-1)
			return nil, nil, false, nil, 0, errHubClosed
		}
		entry := userShard.slots[cleanUserID]
		if hub.maxPerUser > 0 && entry.count() >= hub.maxPerUser {
			userShard.mu.Unlock()
			hub.activeCount.Add(-1)
			return nil, nil, false, nil, 0, errSSEConnectionLimitReached
		}
		userShard.slots[cleanUserID] = entry.add(sub)
		userShard.mu.Unlock()
	} else {
		if hub.closedAtomic.Load() {
			hub.activeCount.Add(-1)
			return nil, nil, false, nil, 0, errHubClosed
		}
	}

	if cleanTokenHash != "" {
		tokenShard := &hub.tokenShards[friendReplayShardIndex(cleanTokenHash)]
		tokenShard.mu.Lock()
		if tokenShard.closed || hub.closedAtomic.Load() {
			tokenShard.mu.Unlock()
			hub.removeSubscriber(sub)
			return nil, nil, false, nil, 0, errHubClosed
		}
		if sub.removed.Load() {
			tokenShard.mu.Unlock()
			return sub, nil, false, nil, 0, nil
		}
		tokenShard.slots[cleanTokenHash] = tokenShard.slots[cleanTokenHash].add(sub)
		tokenShard.mu.Unlock()
	}

	var replay []*FriendEvent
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
					shard.deleteRingLocked(cleanUserID, ring, false)
				}
			} else if shard.needsResyncForMissingRingLocked(cleanUserID, reqSeq) {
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
		resyncFrame, _, _ = buildSSEWireFrameWithBootSeq(hub.bootNonce, resyncSeq, "resync", resyncPayload)
	}

	return sub, replay, needsResync, resyncFrame, lastReplayedSeq, nil
}

func (hub *FriendHub) DisconnectUser(userID string) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" {
		return
	}
	userShard := &hub.userShards[friendReplayShardIndex(cleanUserID)]
	userShard.mu.Lock()
	var targets []*friendSubscriber
	if entry, exists := userShard.slots[cleanUserID]; exists {
		targets = entry.snapshot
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
	var targets []*friendSubscriber
	if entry, exists := tokenShard.slots[cleanHash]; exists {
		targets = entry.snapshot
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

func (hub *FriendHub) PublishFriendMessage(userID string, payload *friendMessageSSEPayload) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || payload == nil || hub.closedAtomic.Load() {
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendFriendMessageSSEJSON(*bp, payload)
	hub.publishRaw(cleanUserID, "friend_message", *bp)
	releaseJSONByteSlice(bp)
}

func (hub *FriendHub) PublishFriendReaction(userID string, payload *friendReactionSSEPayload) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || payload == nil || hub.closedAtomic.Load() {
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendFriendReactionSSEJSON(*bp, payload)
	hub.publishRaw(cleanUserID, "friend_reaction", *bp)
	releaseJSONByteSlice(bp)
}

func (hub *FriendHub) PublishFriendMessageRecalled(userID string, payload *friendMessageRecalledSSEPayload) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || payload == nil || hub.closedAtomic.Load() {
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendFriendMessageRecalledSSEJSON(*bp, payload)
	hub.publishRaw(cleanUserID, "friend_message_recalled", *bp)
	releaseJSONByteSlice(bp)
}

func (hub *FriendHub) PublishFriendshipUpdated(userID string, payload *friendshipUpdatedSSEPayload) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || payload == nil || hub.closedAtomic.Load() {
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendFriendshipUpdatedSSEJSON(*bp, payload)
	hub.publishRaw(cleanUserID, "friendship_updated", *bp)
	releaseJSONByteSlice(bp)
}

func (hub *FriendHub) PublishFriendshipUpdatedToUsers(userIDs []string, payload *friendshipUpdatedSSEPayload) {
	if hub == nil || len(userIDs) == 0 || payload == nil || hub.closedAtomic.Load() {
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendFriendshipUpdatedSSEJSON(*bp, payload)
	for _, userID := range userIDs {
		cleanUserID := strings.TrimSpace(userID)
		if cleanUserID == "" {
			continue
		}
		hub.publishRaw(cleanUserID, "friendship_updated", *bp)
	}
	releaseJSONByteSlice(bp)
}

func (hub *FriendHub) PublishFriendTypingEphemeral(userID string, payload *friendTypingSSEPayload) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" || payload == nil || hub.closedAtomic.Load() {
		return
	}
	userShard := &hub.userShards[friendReplayShardIndex(cleanUserID)]
	userShard.mu.RLock()
	closed := userShard.closed
	var subs []*friendSubscriber
	if entry, exists := userShard.slots[cleanUserID]; exists {
		subs = entry.snapshot
	}
	userShard.mu.RUnlock()
	if closed || len(subs) == 0 {
		return
	}
	var stackBuf [256]byte
	rawPayload := appendFriendTypingSSEJSON(stackBuf[:0], payload)
	ev := newFriendEventWithWireFrame("", 0, "friend_typing", rawPayload)
	hub.fanout(subs, ev)
}

func (hub *FriendHub) publishRaw(cleanUserID, safeType string, rawPayload []byte) {
	shardIdx := friendReplayShardIndex(cleanUserID)
	shard := &hub.replayShards[shardIdx]
	userShard := &hub.userShards[shardIdx]
	now := hub.currentTime()
	cutoff := now.Add(-friendReplayEventMaxAge)

	shard.mu.Lock()
	if hub.closedAtomic.Load() {
		shard.mu.Unlock()
		return
	}
	seq := hub.nextEventSeq.Add(1)
	ev := newFriendEventWithWireFrame(hub.bootNonce, seq, safeType, rawPayload)

	ring := shard.rings[cleanUserID]
	if ring == nil {
		if len(shard.rings) >= maxFriendReplayUsersPerShard || shard.totalBytes >= maxFriendReplayBytesPerShard {
			shard.evictLocked(cutoff, "", true)
		}
		ring = &userFriendEventRing{
			userID:        cleanUserID,
			evictedMaxSeq: shard.evictedSeqForLocked(cleanUserID),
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
	if entry, exists := userShard.slots[cleanUserID]; exists {
		subs = entry.snapshot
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
	if entry, exists := userShard.slots[cleanUserID]; exists {
		subs = entry.snapshot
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
	ev := newFriendEventWithWireFrame("", 0, safeType, rawPayload)
	releaseSSEPayloadPooled(bp, buf)

	hub.fanout(subs, ev)
}

func (hub *FriendHub) fanout(subs []*friendSubscriber, ev *FriendEvent) {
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
