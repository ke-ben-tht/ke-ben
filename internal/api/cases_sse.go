package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"keben/internal/store"
)

const (
	sseChannelBuffer           = 32
	initialCaseReplayCap       = 4
	maxReplayEventsPerSchool   = 64
	replayEventMaxAge          = 5 * time.Minute
	redWebhookTimeout          = 5 * time.Second
	maxSSEConnectionsPerUser   = 8
	maxSSEConnectionsTotal     = 512
	casePubShardCount          = 16
	maxCaseReplaySchoolsShard  = 16
	maxCaseReplayTotalBytes    = 16 << 20
	maxCaseReplayBytesPerShard = maxCaseReplayTotalBytes / casePubShardCount
)

var (
	errSSEConnectionLimitReached = errors.New("too many concurrent event streams")
	errHubClosed                 = errors.New("event hub closed")
)

var defaultRedWebhookRetryDelays = []time.Duration{
	250 * time.Millisecond,
	750 * time.Millisecond,
}

type CaseEvent struct {
	ID         uint64 `json:"-"`
	Type       string `json:"type"`
	CaseID     string `json:"case_id"`
	CaseCode   string `json:"case_code"`
	SchoolID   string `json:"school_id"`
	Lane       string `json:"lane"`
	SenderRole string `json:"sender_role,omitempty"`
	CreatedAt  string `json:"created_at"`
	wireFrame  []byte
}

func formatBootEventID(bootNonce string, id uint64) string {
	if id == 0 {
		return ""
	}
	if bootNonce == "" {
		return strconv.FormatUint(id, 10)
	}
	var buf [40]byte
	out := append(buf[:0], bootNonce...)
	out = append(out, '-')
	out = strconv.AppendUint(out, id, 10)
	return string(out)
}

func (ev CaseEvent) encodeSSEFrame(bootNonce string) ([]byte, error) {
	bp := borrowJSONByteSlice()
	*bp = appendCaseEventJSON(*bp, &ev)
	frame := buildFriendSSEWireFrame(formatBootEventID(bootNonce, ev.ID), sanitizeSSEFieldValue(ev.Type), *bp)
	releaseJSONByteSlice(bp)
	return frame, nil
}

func buildSSEWireFrame(eventID uint64, eventType string, payload []byte) []byte {
	return buildSSEWireFrameSanitized(eventID, sanitizeSSEFieldValue(eventType), payload)
}

func buildSSEWireFrameSanitized(eventID uint64, safeEventType string, payload []byte) []byte {
	frame := make([]byte, 0, len("id: \nevent: \ndata: \n\n")+20+len(safeEventType)+len(payload))
	if eventID > 0 {
		frame = append(frame, "id: "...)
		frame = strconv.AppendUint(frame, eventID, 10)
		frame = append(frame, '\n')
	}
	frame = append(frame, "event: "...)
	frame = append(frame, safeEventType...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, payload...)
	frame = append(frame, "\n\n"...)
	return frame
}

func sanitizeSSEFieldValue(raw string) string {
	if !strings.ContainsAny(raw, "\r\n") {
		return raw
	}
	return strings.NewReplacer("\r", "", "\n", "").Replace(raw)
}

type caseResyncSSEPayload struct {
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
}

func parseCaseLastEventID(raw string) (bootNonce string, id uint64, hasValue bool, valid bool, legacyNumeric bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, false, false, false
	}
	if prefix, numStr, found := strings.Cut(trimmed, "-"); found {
		if prefix == "" || numStr == "" {
			return "", 0, true, false, false
		}
		parsed, err := strconv.ParseUint(numStr, 10, 64)
		if err != nil || parsed == 0 {
			return "", 0, true, false, false
		}
		return prefix, parsed, true, true, false
	}
	parsed, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil || parsed == 0 {
		return "", 0, true, false, false
	}
	return "", parsed, true, true, true
}

type deliveryTicketGate struct {
	deliverTicket atomic.Uint64
	waiterCount   atomic.Int32
	waitMu        sync.Mutex
	waiters       map[uint64]chan struct{}
}

func (gate *deliveryTicketGate) wait(myTicket uint64) {
	if gate.deliverTicket.Load() == myTicket {
		return
	}
	gate.waitMu.Lock()
	gate.waiterCount.Add(1)
	if gate.deliverTicket.Load() == myTicket {
		gate.waiterCount.Add(-1)
		gate.waitMu.Unlock()
		return
	}
	if gate.waiters == nil {
		gate.waiters = make(map[uint64]chan struct{}, 2)
	}
	waiterCh := make(chan struct{})
	gate.waiters[myTicket] = waiterCh
	gate.waitMu.Unlock()
	<-waiterCh
}

func (gate *deliveryTicketGate) advance(myTicket uint64) {
	nextTicket := myTicket + 1
	gate.deliverTicket.Store(nextTicket)
	if gate.waiterCount.Load() == 0 {
		return
	}
	gate.waitMu.Lock()
	waiterCh, found := gate.waiters[nextTicket]
	if found {
		delete(gate.waiters, nextTicket)
		gate.waiterCount.Add(-1)
	}
	gate.waitMu.Unlock()
	if found {
		close(waiterCh)
	}
}

func caseEventBytes(ev CaseEvent) int64 {
	return int64(168 + len(ev.Type) + len(ev.CaseID) + len(ev.CaseCode) +
		len(ev.SchoolID) + len(ev.Lane) + len(ev.SenderRole) +
		len(ev.CreatedAt) + len(ev.wireFrame))
}

type bufferedCaseEvent struct {
	event      CaseEvent
	recordedAt time.Time
}

type schoolEventRing struct {
	schoolID     string
	items        []bufferedCaseEvent
	head         int
	count        int
	evictedMaxID uint64
	totalBytes   int64
	lastActivity time.Time
	nextTicket   uint64
	deliveryTicketGate
	inLRU   bool
	lruPrev *schoolEventRing
	lruNext *schoolEventRing
}

func (r *schoolEventRing) hasInFlightDelivery() bool {
	return r.deliverTicket.Load() <= r.nextTicket
}

func (r *schoolEventRing) pruneBefore(cutoff time.Time) int64 {
	capLen := len(r.items)
	if capLen == 0 {
		return 0
	}
	var freedBytes int64
	for r.count > 0 && r.items[r.head].recordedAt.Before(cutoff) {
		if r.items[r.head].event.ID > r.evictedMaxID {
			r.evictedMaxID = r.items[r.head].event.ID
		}
		evBytes := caseEventBytes(r.items[r.head].event)
		r.totalBytes -= evBytes
		freedBytes += evBytes
		r.items[r.head] = bufferedCaseEvent{}
		r.head = (r.head + 1) % capLen
		r.count--
	}
	if r.totalBytes < 0 {
		r.totalBytes = 0
	}
	return freedBytes
}

func (r *schoolEventRing) push(ev CaseEvent, recordedAt time.Time) int64 {
	r.lastActivity = recordedAt
	if len(r.items) == 0 {
		r.items = make([]bufferedCaseEvent, initialCaseReplayCap)
	} else if r.count == len(r.items) && len(r.items) < maxReplayEventsPerSchool {
		newCap := min(len(r.items)*2, maxReplayEventsPerSchool)
		grown := make([]bufferedCaseEvent, newCap)
		oldCap := len(r.items)
		for i := 0; i < r.count; i++ {
			grown[i] = r.items[(r.head+i)%oldCap]
		}
		r.items = grown
		r.head = 0
	}
	capLen := len(r.items)
	newBytes := caseEventBytes(ev)
	var deltaBytes int64
	if r.count == capLen {
		if r.items[r.head].event.ID > r.evictedMaxID {
			r.evictedMaxID = r.items[r.head].event.ID
		}
		oldBytes := caseEventBytes(r.items[r.head].event)
		deltaBytes = newBytes - oldBytes
		r.items[r.head] = bufferedCaseEvent{event: ev, recordedAt: recordedAt}
		r.head = (r.head + 1) % capLen
	} else {
		deltaBytes = newBytes
		tail := (r.head + r.count) % capLen
		r.items[tail] = bufferedCaseEvent{event: ev, recordedAt: recordedAt}
		r.count++
	}
	r.totalBytes += deltaBytes
	if r.totalBytes < 0 {
		r.totalBytes = 0
	}
	return deltaBytes
}

func (r *schoolEventRing) maxID() uint64 {
	maxVal := r.evictedMaxID
	capLen := len(r.items)
	if r.count > 0 && capLen > 0 {
		newest := r.items[(r.head+r.count-1)%capLen].event.ID
		if newest > maxVal {
			maxVal = newest
		}
	}
	return maxVal
}

func (r *schoolEventRing) appendReplayAfter(dst []CaseEvent, lastEventID, maxEventID uint64, cutoff time.Time) []CaseEvent {
	capLen := len(r.items)
	if r.count == 0 || capLen == 0 || maxEventID <= lastEventID {
		return dst
	}
	newest := r.items[(r.head+r.count-1)%capLen]
	if newest.event.ID <= lastEventID || newest.recordedAt.Before(cutoff) {
		return dst
	}
	if r.items[r.head].event.ID > maxEventID {
		return dst
	}
	lo, hi := 0, r.count
	for lo < hi {
		mid := lo + (hi-lo)/2
		if r.items[(r.head+mid)%capLen].event.ID <= lastEventID {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for offset := lo; offset < r.count; offset++ {
		item := r.items[(r.head+offset)%capLen]
		if item.event.ID > maxEventID {
			break
		}
		if item.recordedAt.Before(cutoff) {
			continue
		}
		dst = append(dst, item.event)
	}
	return dst
}

func (r *schoolEventRing) appendReplayAfterWithGap(dst []CaseEvent, lastEventID, maxEventID uint64, cutoff time.Time) ([]CaseEvent, bool, int64) {
	freedBytes := r.pruneBefore(cutoff)
	if r.evictedMaxID > 0 && lastEventID < r.evictedMaxID {
		return nil, true, freedBytes
	}
	return r.appendReplayAfter(dst, lastEventID, maxEventID, cutoff), false, freedBytes
}

type caseSubscriber struct {
	id        uint64
	userID    string
	tokenHash string
	schools   []string
	mu        sync.Mutex
	closed    bool
	events    chan CaseEvent
}

func (s *caseSubscriber) send(ev CaseEvent) bool {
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

func (s *caseSubscriber) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.events)
	}
	s.mu.Unlock()
}

type casePubShard struct {
	mu               sync.Mutex
	history          map[string]*schoolEventRing
	evictedRingMaxID uint64
	totalBytes       int64
	lruHead          *schoolEventRing
	lruTail          *schoolEventRing
	_                [16]byte
}

func (s *casePubShard) unlinkLRULocked(ring *schoolEventRing) {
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

func (s *casePubShard) touchLRULocked(ring *schoolEventRing) {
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

func (s *casePubShard) deleteRingLocked(schoolID string, ring *schoolEventRing) {
	if ring == nil {
		return
	}
	if maxVal := ring.maxID(); maxVal > s.evictedRingMaxID {
		s.evictedRingMaxID = maxVal
	}
	s.totalBytes -= ring.totalBytes
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}
	s.unlinkLRULocked(ring)
	delete(s.history, schoolID)
}

func (s *casePubShard) evictLocked(cutoff time.Time, protectSchoolID string, needSlot bool, maxRings int, maxBytes int64) {
	for node := s.lruHead; node != nil; {
		next := node.lruNext
		if !node.lastActivity.Before(cutoff) {
			break
		}
		freed := node.pruneBefore(cutoff)
		s.totalBytes -= freed
		if node.count == 0 && node.schoolID != protectSchoolID && !node.hasInFlightDelivery() {
			s.deleteRingLocked(node.schoolID, node)
		}
		node = next
	}
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}

	if maxBytes > 0 && s.totalBytes > maxBytes && len(s.history) > 1 {
		for sid, existing := range s.history {
			freed := existing.pruneBefore(cutoff)
			s.totalBytes -= freed
			if existing.count == 0 && sid != protectSchoolID && !existing.hasInFlightDelivery() {
				s.deleteRingLocked(sid, existing)
			}
		}
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
	}

	for node := s.lruHead; node != nil &&
		((needSlot && len(s.history) >= maxRings) ||
			(maxBytes > 0 && s.totalBytes > maxBytes && len(s.history) > 1)); {
		next := node.lruNext
		if node.schoolID != protectSchoolID && !node.hasInFlightDelivery() {
			s.deleteRingLocked(node.schoolID, node)
		}
		node = next
	}
}

func casePubShardIndex(schoolID string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(schoolID); i++ {
		h ^= uint32(schoolID[i])
		h *= 16777619
	}
	return h & (casePubShardCount - 1)
}

type caseSchoolSnap struct {
	subs []*caseSubscriber
}

type CaseHub struct {
	bootNonce         string
	pubShards         [casePubShardCount]casePubShard
	deliveryMu        sync.Mutex
	nextDeliverTicket uint64
	deliveryTicketGate
	nextEventID            atomic.Uint64
	closedAtomic           atomic.Bool
	schoolSnaps            sync.Map
	mu                     sync.RWMutex
	nextID                 uint64
	closed                 bool
	done                   chan struct{}
	closeOnce              sync.Once
	byID                   map[uint64]*caseSubscriber
	bySchool               map[string]map[uint64]*caseSubscriber
	byUser                 map[string]map[uint64]*caseSubscriber
	byTokenHash            map[string]map[uint64]*caseSubscriber
	maxPerUser             int
	maxTotal               int
	maxReplayPerShard      int
	maxReplayBytesPerShard int64
	singleScopePerSub      bool
	now                    func() time.Time
}

func NewCaseHub() *CaseHub {
	return newCaseHubWithOptions(maxSSEConnectionsTotal, maxCaseReplaySchoolsShard, false)
}

func newCaseHubWithOptions(maxTotal, maxReplayPerShard int, singleScopePerSub bool) *CaseHub {
	if maxTotal <= 0 {
		maxTotal = maxSSEConnectionsTotal
	}
	if maxReplayPerShard <= 0 {
		maxReplayPerShard = maxCaseReplaySchoolsShard
	}
	hub := &CaseHub{
		bootNonce:              newFriendHubBootNonce(),
		done:                   make(chan struct{}),
		byID:                   make(map[uint64]*caseSubscriber),
		bySchool:               make(map[string]map[uint64]*caseSubscriber),
		byUser:                 make(map[string]map[uint64]*caseSubscriber),
		byTokenHash:            make(map[string]map[uint64]*caseSubscriber),
		maxPerUser:             maxSSEConnectionsPerUser,
		maxTotal:               maxTotal,
		maxReplayPerShard:      maxReplayPerShard,
		maxReplayBytesPerShard: maxCaseReplayBytesPerShard,
		singleScopePerSub:      singleScopePerSub,
		now:                    time.Now,
	}
	for i := range hub.pubShards {
		hub.pubShards[i].history = make(map[string]*schoolEventRing, 4)
	}
	hub.deliverTicket.Store(1)
	return hub
}

func (hub *CaseHub) formatEventID(id uint64) string {
	return formatBootEventID(hub.bootNonce, id)
}

func (hub *CaseHub) rebuildSchoolSnapshotLocked(schoolID string) {
	schoolSubs := hub.bySchool[schoolID]
	if len(schoolSubs) == 0 {
		hub.schoolSnaps.Delete(schoolID)
		return
	}
	snapshot := make([]*caseSubscriber, 0, len(schoolSubs))
	for _, sub := range schoolSubs {
		snapshot = append(snapshot, sub)
	}
	hub.schoolSnaps.Store(schoolID, &caseSchoolSnap{subs: snapshot})
}

func (hub *CaseHub) Done() <-chan struct{} {
	return hub.done
}

func (hub *CaseHub) Close() {
	hub.closeOnce.Do(func() {
		hub.closedAtomic.Store(true)
		hub.mu.Lock()
		hub.closed = true
		close(hub.done)
		hub.mu.Unlock()
	})
}

func (hub *CaseHub) Subscribe(schools []string) (<-chan CaseEvent, func()) {
	ch, _, unsub := hub.SubscribeFrom(schools, 0)
	return ch, unsub
}

func (hub *CaseHub) SubscribeFrom(schools []string, lastEventID uint64) (<-chan CaseEvent, []CaseEvent, func()) {
	ch, replay, unsub, _ := hub.subscribe("", "", schools, lastEventID, false)
	return ch, replay, unsub
}

func (hub *CaseHub) SubscribeSessionFrom(userID, tokenHash string, schools []string, lastEventID uint64) (<-chan CaseEvent, []CaseEvent, func(), error) {
	return hub.subscribe(strings.TrimSpace(userID), strings.TrimSpace(tokenHash), schools, lastEventID, true)
}

func (hub *CaseHub) SubscribeSessionFromRaw(
	userID, tokenHash string,
	schools []string,
	rawLastEventID string,
) (<-chan CaseEvent, []CaseEvent, bool, []byte, uint64, func(), error) {
	cleanUserID := strings.TrimSpace(userID)
	cleanTokenHash := strings.TrimSpace(tokenHash)
	uniqueSchools := dedupeSchoolIDs(schools)

	sub, unsubscribe, err := hub.registerSubscriber(cleanUserID, cleanTokenHash, uniqueSchools, true)
	if err != nil {
		return nil, nil, false, nil, 0, func() {}, err
	}

	var replay []CaseEvent
	var needsResync bool
	var resyncFrame []byte
	var resyncBarrierID uint64

	reqBoot, reqID, hasLastID, validLastID, legacyNumeric := parseCaseLastEventID(rawLastEventID)
	if hasLastID {
		var snapshotMaxID uint64
		if hub.singleScopePerSub {
			snapshotMaxID = hub.nextEventID.Load()
		} else {
			hub.deliveryMu.Lock()
			snapshotMaxID = hub.nextEventID.Load()
			hub.deliveryMu.Unlock()
		}
		if !validLastID || (!legacyNumeric && reqBoot != hub.bootNonce) || reqID > snapshotMaxID {
			needsResync = true
		} else {
			cutoff := hub.currentTime().Add(-replayEventMaxAge)
			for _, schoolID := range uniqueSchools {
				shard := &hub.pubShards[casePubShardIndex(schoolID)]
				shard.mu.Lock()
				ring := shard.history[schoolID]
				if ring != nil {
					var gap bool
					var freedBytes int64
					replay, gap, freedBytes = ring.appendReplayAfterWithGap(replay, reqID, snapshotMaxID, cutoff)
					shard.totalBytes -= freedBytes
					if shard.totalBytes < 0 {
						shard.totalBytes = 0
					}
					if ring.count == 0 && ring.lastActivity.Before(cutoff) && !ring.hasInFlightDelivery() {
						shard.deleteRingLocked(schoolID, ring)
					}
					if gap {
						needsResync = true
					}
				} else if shard.evictedRingMaxID > 0 && reqID < shard.evictedRingMaxID {
					needsResync = true
				}
				shard.mu.Unlock()
				if needsResync {
					break
				}
			}
		}
	}

	if needsResync {
		replay = nil
		var resyncID uint64
		if hub.singleScopePerSub {
			resyncID = hub.nextEventID.Add(1)
		} else {
			hub.deliveryMu.Lock()
			resyncID = hub.nextEventID.Add(1)
			hub.deliveryMu.Unlock()
		}
		resyncBarrierID = resyncID
		var stack [128]byte
		resyncPayload := appendResyncPayloadJSON(stack[:0], "resync", store.FormatTime(hub.currentTime().UTC()))
		resyncFrame = buildFriendSSEWireFrame(hub.formatEventID(resyncID), "resync", resyncPayload)
	} else if len(replay) > 1 {
		slices.SortFunc(replay, func(left, right CaseEvent) int {
			if left.ID < right.ID {
				return -1
			}
			if left.ID > right.ID {
				return 1
			}
			return 0
		})
	}

	return sub.events, replay, needsResync, resyncFrame, resyncBarrierID, unsubscribe, nil
}

func dedupeSchoolIDs(schools []string) []string {
	seen := make(map[string]struct{}, len(schools))
	uniqueSchools := make([]string, 0, len(schools))
	for _, schoolID := range schools {
		trimmed := strings.TrimSpace(schoolID)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		uniqueSchools = append(uniqueSchools, trimmed)
	}
	return uniqueSchools
}

func (hub *CaseHub) registerSubscriber(
	userID, tokenHash string,
	uniqueSchools []string,
	enforceLimits bool,
) (*caseSubscriber, func(), error) {
	hub.mu.Lock()
	if hub.closed {
		hub.mu.Unlock()
		return nil, func() {}, errHubClosed
	}

	if enforceLimits {
		if hub.maxTotal > 0 && len(hub.byID) >= hub.maxTotal {
			hub.mu.Unlock()
			return nil, func() {}, errSSEConnectionLimitReached
		}
		if userID != "" && hub.maxPerUser > 0 && len(hub.byUser[userID]) >= hub.maxPerUser {
			hub.mu.Unlock()
			return nil, func() {}, errSSEConnectionLimitReached
		}
	}

	hub.nextID++
	subID := hub.nextID
	sub := &caseSubscriber{
		id:        subID,
		userID:    userID,
		tokenHash: tokenHash,
		schools:   uniqueSchools,
		events:    make(chan CaseEvent, sseChannelBuffer),
	}
	hub.byID[subID] = sub
	for _, schoolID := range uniqueSchools {
		schoolSubs := hub.bySchool[schoolID]
		if schoolSubs == nil {
			schoolSubs = make(map[uint64]*caseSubscriber)
			hub.bySchool[schoolID] = schoolSubs
		}
		schoolSubs[subID] = sub
		hub.rebuildSchoolSnapshotLocked(schoolID)
	}
	if userID != "" {
		userSubs := hub.byUser[userID]
		if userSubs == nil {
			userSubs = make(map[uint64]*caseSubscriber)
			hub.byUser[userID] = userSubs
		}
		userSubs[subID] = sub
	}
	if tokenHash != "" {
		tokenSubs := hub.byTokenHash[tokenHash]
		if tokenSubs == nil {
			tokenSubs = make(map[uint64]*caseSubscriber)
			hub.byTokenHash[tokenHash] = tokenSubs
		}
		tokenSubs[subID] = sub
	}
	hub.mu.Unlock()

	var unsubOnce sync.Once
	unsubscribe := func() {
		unsubOnce.Do(func() {
			hub.mu.Lock()
			hub.removeSubscriberLocked(sub)
			hub.mu.Unlock()
		})
	}
	return sub, unsubscribe, nil
}

func (hub *CaseHub) subscribe(
	userID, tokenHash string,
	schools []string,
	lastEventID uint64,
	enforceLimits bool,
) (<-chan CaseEvent, []CaseEvent, func(), error) {
	uniqueSchools := dedupeSchoolIDs(schools)
	sub, unsubscribe, err := hub.registerSubscriber(userID, tokenHash, uniqueSchools, enforceLimits)
	if err != nil {
		if errors.Is(err, errHubClosed) && !enforceLimits {
			closedCh := make(chan CaseEvent)
			close(closedCh)
			return closedCh, nil, func() {}, nil
		}
		return nil, nil, func() {}, err
	}

	var replay []CaseEvent
	if lastEventID > 0 {
		var snapshotMaxID uint64
		if hub.singleScopePerSub {
			snapshotMaxID = hub.nextEventID.Load()
		} else {
			hub.deliveryMu.Lock()
			snapshotMaxID = hub.nextEventID.Load()
			hub.deliveryMu.Unlock()
		}
		cutoff := hub.currentTime().Add(-replayEventMaxAge)
		for _, schoolID := range uniqueSchools {
			shard := &hub.pubShards[casePubShardIndex(schoolID)]
			shard.mu.Lock()
			if ring := shard.history[schoolID]; ring != nil {
				replay = ring.appendReplayAfter(replay, lastEventID, snapshotMaxID, cutoff)
			}
			shard.mu.Unlock()
		}
		if len(replay) > 1 {
			slices.SortFunc(replay, func(left, right CaseEvent) int {
				if left.ID < right.ID {
					return -1
				}
				if left.ID > right.ID {
					return 1
				}
				return 0
			})
		}
	}

	return sub.events, replay, unsubscribe, nil
}

func (hub *CaseHub) removeSubscriberNoRebuildLocked(sub *caseSubscriber, dirtySchools map[string]struct{}) bool {
	if sub == nil {
		return false
	}
	if _, exists := hub.byID[sub.id]; !exists {
		return false
	}
	delete(hub.byID, sub.id)
	for _, schoolID := range sub.schools {
		if schoolSubs := hub.bySchool[schoolID]; schoolSubs != nil {
			delete(schoolSubs, sub.id)
			if len(schoolSubs) == 0 {
				delete(hub.bySchool, schoolID)
			}
			if dirtySchools != nil {
				dirtySchools[schoolID] = struct{}{}
			}
		}
	}
	if sub.userID != "" {
		if userSubs := hub.byUser[sub.userID]; userSubs != nil {
			delete(userSubs, sub.id)
			if len(userSubs) == 0 {
				delete(hub.byUser, sub.userID)
			}
		}
	}
	if sub.tokenHash != "" {
		if tokenSubs := hub.byTokenHash[sub.tokenHash]; tokenSubs != nil {
			delete(tokenSubs, sub.id)
			if len(tokenSubs) == 0 {
				delete(hub.byTokenHash, sub.tokenHash)
			}
		}
	}
	sub.close()
	return true
}

func (hub *CaseHub) removeSubscriberLocked(sub *caseSubscriber) {
	if !hub.removeSubscriberNoRebuildLocked(sub, nil) {
		return
	}
	for _, schoolID := range sub.schools {
		hub.rebuildSchoolSnapshotLocked(schoolID)
	}
}

func (hub *CaseHub) removeSubscribersBatchLocked(targets []*caseSubscriber) {
	if len(targets) == 0 {
		return
	}
	if len(targets) == 1 {
		hub.removeSubscriberLocked(targets[0])
		return
	}
	dirtySchools := make(map[string]struct{}, 4)
	for _, sub := range targets {
		hub.removeSubscriberNoRebuildLocked(sub, dirtySchools)
	}
	for schoolID := range dirtySchools {
		hub.rebuildSchoolSnapshotLocked(schoolID)
	}
}

func (hub *CaseHub) DisconnectUser(userID string) {
	cleanUserID := strings.TrimSpace(userID)
	if hub == nil || cleanUserID == "" {
		return
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	userSubs := hub.byUser[cleanUserID]
	if len(userSubs) == 0 {
		return
	}
	targets := make([]*caseSubscriber, 0, len(userSubs))
	for _, sub := range userSubs {
		targets = append(targets, sub)
	}
	hub.removeSubscribersBatchLocked(targets)
}

func (hub *CaseHub) DisconnectToken(tokenHash string) {
	cleanHash := strings.TrimSpace(tokenHash)
	if hub == nil || cleanHash == "" {
		return
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	tokenSubs := hub.byTokenHash[cleanHash]
	if len(tokenSubs) == 0 {
		return
	}
	targets := make([]*caseSubscriber, 0, len(tokenSubs))
	for _, sub := range tokenSubs {
		targets = append(targets, sub)
	}
	hub.removeSubscribersBatchLocked(targets)
}

func (hub *CaseHub) currentTime() time.Time {
	if hub != nil && hub.now != nil {
		return hub.now()
	}
	return time.Now()
}

func (hub *CaseHub) Publish(schoolID string, ev CaseEvent) {
	trimmedSchool := strings.TrimSpace(schoolID)
	if hub == nil || trimmedSchool == "" || hub.closedAtomic.Load() {
		return
	}

	if strings.TrimSpace(ev.SchoolID) == "" {
		ev.SchoolID = trimmedSchool
	}
	bp := borrowJSONByteSlice()
	*bp = appendCaseEventJSON(*bp, &ev)
	safeEventType := sanitizeSSEFieldValue(ev.Type)
	hub.publishEncoded(trimmedSchool, ev, safeEventType, *bp)
	releaseJSONByteSlice(bp)
}

func (hub *CaseHub) PublishRaw(scopeID, eventType string, rawPayload []byte) {
	trimmedScope := strings.TrimSpace(scopeID)
	if hub == nil || trimmedScope == "" || hub.closedAtomic.Load() {
		return
	}
	safeEventType := sanitizeSSEFieldValue(eventType)
	ev := CaseEvent{
		Type:     eventType,
		SchoolID: trimmedScope,
	}
	hub.publishEncoded(trimmedScope, ev, safeEventType, rawPayload)
}

func (hub *CaseHub) recordReplayLocked(
	shard *casePubShard,
	trimmedScope string,
	ev CaseEvent,
	safeEventType string,
	rawPayload []byte,
) (*schoolEventRing, CaseEvent) {
	now := hub.currentTime()
	cutoff := now.Add(-replayEventMaxAge)
	maxReplayPerShard := hub.maxReplayPerShard
	if maxReplayPerShard <= 0 {
		maxReplayPerShard = maxCaseReplaySchoolsShard
	}
	maxBytesPerShard := hub.maxReplayBytesPerShard
	if maxBytesPerShard <= 0 {
		maxBytesPerShard = maxCaseReplayBytesPerShard
	}

	ring := shard.history[trimmedScope]
	if ring == nil {
		if len(shard.history) >= maxReplayPerShard || shard.totalBytes >= maxBytesPerShard {
			shard.evictLocked(cutoff, "", true, maxReplayPerShard, maxBytesPerShard)
		}
		ring = &schoolEventRing{
			schoolID:     trimmedScope,
			evictedMaxID: shard.evictedRingMaxID,
		}
		ring.deliverTicket.Store(1)
		shard.history[trimmedScope] = ring
	}

	freed := ring.pruneBefore(cutoff)
	ev.ID = hub.nextEventID.Add(1)
	ev.wireFrame = buildFriendSSEWireFrame(hub.formatEventID(ev.ID), safeEventType, rawPayload)
	delta := ring.push(ev, now)
	shard.touchLRULocked(ring)
	shard.totalBytes += delta - freed
	if shard.totalBytes < 0 {
		shard.totalBytes = 0
	}
	if shard.totalBytes > maxBytesPerShard && len(shard.history) > 1 {
		shard.evictLocked(cutoff, trimmedScope, false, maxReplayPerShard, maxBytesPerShard)
	}
	return ring, ev
}

func (hub *CaseHub) publishEncoded(trimmedScope string, ev CaseEvent, safeEventType string, rawPayload []byte) {
	if hub == nil || trimmedScope == "" || hub.closedAtomic.Load() {
		return
	}

	shard := &hub.pubShards[casePubShardIndex(trimmedScope)]
	if hub.singleScopePerSub {
		shard.mu.Lock()
		if hub.closedAtomic.Load() {
			shard.mu.Unlock()
			return
		}
		ring, publishedEvent := hub.recordReplayLocked(shard, trimmedScope, ev, safeEventType, rawPayload)

		var subs []*caseSubscriber
		if rawSnap, ok := hub.schoolSnaps.Load(trimmedScope); ok && rawSnap != nil {
			subs = rawSnap.(*caseSchoolSnap).subs
		}
		var myTicket uint64
		if len(subs) > 0 {
			ring.nextTicket++
			myTicket = ring.nextTicket
		}
		shard.mu.Unlock()

		if len(subs) == 0 {
			return
		}
		ring.wait(myTicket)
		var overflowed []*caseSubscriber
		for _, sub := range subs {
			if !sub.send(publishedEvent) {
				overflowed = append(overflowed, sub)
			}
		}
		ring.advance(myTicket)
		if len(overflowed) > 0 {
			hub.mu.Lock()
			hub.removeSubscribersBatchLocked(overflowed)
			hub.mu.Unlock()
		}
		return
	}

	hub.deliveryMu.Lock()
	if hub.closedAtomic.Load() {
		hub.deliveryMu.Unlock()
		return
	}
	shard.mu.Lock()
	_, publishedEvent := hub.recordReplayLocked(shard, trimmedScope, ev, safeEventType, rawPayload)
	shard.mu.Unlock()

	var subs []*caseSubscriber
	if rawSnap, ok := hub.schoolSnaps.Load(trimmedScope); ok && rawSnap != nil {
		subs = rawSnap.(*caseSchoolSnap).subs
	}
	var myTicket uint64
	if len(subs) > 0 {
		hub.nextDeliverTicket++
		myTicket = hub.nextDeliverTicket
	}
	hub.deliveryMu.Unlock()

	if len(subs) == 0 {
		return
	}
	hub.deliveryTicketGate.wait(myTicket)
	var overflowed []*caseSubscriber
	for _, sub := range subs {
		if !sub.send(publishedEvent) {
			overflowed = append(overflowed, sub)
		}
	}
	hub.deliveryTicketGate.advance(myTicket)
	if len(overflowed) > 0 {
		hub.mu.Lock()
		hub.removeSubscribersBatchLocked(overflowed)
		hub.mu.Unlock()
	}
}

type RedAlertPayload struct {
	CaseCode  string `json:"case_code"`
	SchoolID  string `json:"school_id"`
	Category  string `json:"category"`
	Lane      string `json:"lane"`
	SLADueAt  string `json:"sla_due_at"`
	CreatedAt string `json:"created_at"`
}

type RedAlertDispatcher struct {
	webhookURL string
	webhookErr error
	log        *slog.Logger

	mu          sync.RWMutex
	client      *http.Client
	retryDelays []time.Duration
}

var (
	awsMetadataIPv6Addr      = netip.MustParseAddr("fd00:ec2::254")
	alibabaMetadataAddr      = netip.MustParseAddr("100.100.100.200")
	ipv4CompatibleIPv6Prefix = netip.MustParsePrefix("::/96")
	blockedNonGlobalPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("100::/64"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("fec0::/10"),
		netip.MustParsePrefix("::ffff:0:0:0/96"),
	}
)

func isBlockedNonGlobalPrefix(addr netip.Addr) bool {
	if !addr.IsLoopback() && ipv4CompatibleIPv6Prefix.Contains(addr) {
		return true
	}
	for _, prefix := range blockedNonGlobalPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isBlockedWebhookAddr(addr netip.Addr) bool {
	unmapped := addr.Unmap().WithZone("")
	if !unmapped.IsValid() {
		return true
	}
	if unmapped.IsUnspecified() ||
		unmapped.IsLinkLocalUnicast() ||
		unmapped.IsLinkLocalMulticast() ||
		unmapped.IsMulticast() {
		return true
	}
	if isBlockedNonGlobalPrefix(unmapped) {
		return true
	}
	return unmapped == awsMetadataIPv6Addr || unmapped == alibabaMetadataAddr
}

func isBlockedWebhookHost(host string) bool {
	cleaned := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	switch cleaned {
	case "metadata.google.internal", "metadata.goog", "metadata.azure.internal", "instance-data":
		return true
	}
	if addr, err := netip.ParseAddr(cleaned); err == nil {
		return isBlockedWebhookAddr(addr)
	}
	return false
}

func validateWebhookURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", errors.New("invalid red alert webhook url")
	}
	if !strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https") {
		return "", errors.New("invalid red alert webhook scheme")
	}
	if parsed.User != nil {
		return "", errors.New("invalid red alert webhook userinfo")
	}
	hostname := strings.TrimSpace(parsed.Hostname())
	if hostname == "" {
		return "", errors.New("invalid red alert webhook host")
	}
	if isBlockedWebhookHost(hostname) {
		return "", errors.New("blocked red alert webhook target")
	}
	return trimmed, nil
}

func sanitizeWebhookError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		host := ""
		if parsed, parseErr := url.Parse(urlErr.URL); parseErr == nil {
			host = parsed.Host
		}
		if host != "" {
			return fmt.Errorf("%s %s: %w", urlErr.Op, host, urlErr.Err)
		}
		return fmt.Errorf("%s webhook: %w", urlErr.Op, urlErr.Err)
	}
	return err
}

func NewRedAlertDispatcher(webhookURL string, log *slog.Logger) *RedAlertDispatcher {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	validatedURL, webhookErr := validateWebhookURL(webhookURL)
	if webhookErr != nil {
		log.Warn("invalid red alert webhook configuration", "err", webhookErr)
	}
	var client *http.Client
	if validatedURL != "" {
		dialer := &net.Dialer{
			Timeout:   redWebhookTimeout,
			KeepAlive: 30 * time.Second,
			Control: func(_ string, address string, _ syscall.RawConn) error {
				host, _, splitErr := net.SplitHostPort(address)
				if splitErr != nil {
					return errors.New("invalid red alert webhook address")
				}
				addr, parseErr := netip.ParseAddr(host)
				if parseErr != nil {
					return errors.New("invalid red alert webhook ip")
				}
				if isBlockedWebhookAddr(addr) {
					return errors.New("blocked red alert webhook target")
				}
				return nil
			},
		}
		transport := &http.Transport{
			DialContext:         dialer.DialContext,
			MaxIdleConns:        8,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     60 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2:   true,
		}
		client = &http.Client{
			Timeout:   redWebhookTimeout,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &RedAlertDispatcher{
		webhookURL:  validatedURL,
		webhookErr:  webhookErr,
		log:         log,
		client:      client,
		retryDelays: slices.Clone(defaultRedWebhookRetryDelays),
	}
}

func (d *RedAlertDispatcher) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	d.mu.Lock()
	d.client = client
	d.mu.Unlock()
}

func (d *RedAlertDispatcher) SetRetryDelays(delays []time.Duration) {
	d.mu.Lock()
	d.retryDelays = slices.Clone(delays)
	d.mu.Unlock()
}

func (d *RedAlertDispatcher) CloseIdleConnections() {
	d.mu.RLock()
	client := d.client
	d.mu.RUnlock()
	if client != nil {
		client.CloseIdleConnections()
	}
}

func (d *RedAlertDispatcher) Dispatch(ctx context.Context, c store.Case) error {
	d.log.Warn(
		"red alert case triggered",
		"case_code", c.CaseCode,
		"school_id", c.SchoolID,
		"category", c.Category,
		"lane", c.Lane,
		"sla_due_at", c.SLADueAt,
	)

	if d.webhookErr != nil {
		return d.webhookErr
	}
	if d.webhookURL == "" {
		return nil
	}

	payload := RedAlertPayload{
		CaseCode:  c.CaseCode,
		SchoolID:  c.SchoolID,
		Category:  c.Category,
		Lane:      c.Lane,
		SLADueAt:  c.SLADueAt,
		CreatedAt: c.CreatedAt,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	d.mu.RLock()
	client := d.client
	retryDelays := slices.Clone(d.retryDelays)
	d.mu.RUnlock()

	var lastErr error
	for attempt := 0; attempt <= len(retryDelays); attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		reqCtx, cancel := context.WithTimeout(ctx, redWebhookTimeout)
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, d.webhookURL, bytes.NewReader(encoded))
		if reqErr != nil {
			cancel()
			return reqErr
		}
		req.Header.Set("Content-Type", "application/json")

		resp, doErr := client.Do(req)
		if doErr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancel()

			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				d.log.Info("red alert webhook delivered", "case_code", c.CaseCode, "status", resp.StatusCode, "attempt", attempt+1)
				return nil
			}
			lastErr = fmt.Errorf("red alert webhook returned status %d", resp.StatusCode)
			d.log.Warn("red alert webhook non-2xx status", "case_code", c.CaseCode, "status", resp.StatusCode, "attempt", attempt+1)

			retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
			if !retryable || attempt == len(retryDelays) {
				return lastErr
			}
		} else {
			cancel()
			safeErr := sanitizeWebhookError(doErr)
			lastErr = safeErr
			d.log.Warn("red alert webhook request failed", "case_code", c.CaseCode, "attempt", attempt+1, "err", safeErr)
			if ctx.Err() != nil || attempt == len(retryDelays) {
				return lastErr
			}
		}

		delay := retryDelays[attempt]
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}

	return lastErr
}
