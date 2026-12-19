package api

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

func collectSameCaseShardScopes(shardIdx uint32, prefix string, count int) []string {
	scopes := make([]string, 0, count)
	for candidate := 0; len(scopes) < count; candidate++ {
		scopeID := fmt.Sprintf("%s_%d", prefix, candidate)
		if caseReplayShardIndex(scopeID) == shardIdx {
			scopes = append(scopes, scopeID)
		}
	}
	return scopes
}

func collectSameFriendShardUsers(shardIdx uint32, prefix string, count int) []string {
	users := make([]string, 0, count)
	for candidate := 0; len(users) < count; candidate++ {
		userID := fmt.Sprintf("%s_%d", prefix, candidate)
		if friendReplayShardIndex(userID) == shardIdx {
			users = append(users, userID)
		}
	}
	return users
}

func assertCaseShardAccounting(t *testing.T, shard *caseReplayShard) {
	t.Helper()
	var sumBytes int64
	for key, ring := range shard.history {
		if ring.schoolID != key {
			t.Fatalf("ring schoolID mismatch: key=%q ring.schoolID=%q", key, ring.schoolID)
		}
		if !ring.inLRU {
			t.Fatalf("ring %q missing from LRU list", key)
		}
		sumBytes += ring.totalBytes
	}
	if shard.totalBytes != sumBytes {
		t.Fatalf("shard.totalBytes = %d, want exact sum %d", shard.totalBytes, sumBytes)
	}
	lruCount := 0
	var prev *schoolEventRing
	for node := shard.lruHead; node != nil; node = node.lruNext {
		if node.lruPrev != prev {
			t.Fatalf("broken lruPrev pointer at %q", node.schoolID)
		}
		prev = node
		lruCount++
	}
	if prev != shard.lruTail {
		t.Fatalf("lruTail mismatch: got %v, want %v", shard.lruTail, prev)
	}
	if lruCount != len(shard.history) {
		t.Fatalf("LRU length = %d, want len(history) = %d", lruCount, len(shard.history))
	}
}

func assertFriendShardAccounting(t *testing.T, shard *friendReplayShard) {
	t.Helper()
	var sumBytes int64
	for key, ring := range shard.rings {
		if ring.userID != key {
			t.Fatalf("ring userID mismatch: key=%q ring.userID=%q", key, ring.userID)
		}
		if !ring.inLRU {
			t.Fatalf("ring %q missing from LRU list", key)
		}
		sumBytes += ring.totalBytes
	}
	if shard.totalBytes != sumBytes {
		t.Fatalf("shard.totalBytes = %d, want exact sum %d", shard.totalBytes, sumBytes)
	}
	lruCount := 0
	var prev *userFriendEventRing
	for node := shard.lruHead; node != nil; node = node.lruNext {
		if node.lruPrev != prev {
			t.Fatalf("broken lruPrev pointer at %q", node.userID)
		}
		prev = node
		lruCount++
	}
	if prev != shard.lruTail {
		t.Fatalf("lruTail mismatch: got %v, want %v", shard.lruTail, prev)
	}
	if lruCount != len(shard.rings) {
		t.Fatalf("LRU length = %d, want len(rings) = %d", lruCount, len(shard.rings))
	}
}

func TestDeliveryTicketGateContendedParkingOrder(t *testing.T) {
	t.Parallel()
	const totalTickets = 16
	var gate deliveryTicketGate
	gate.deliverTicket.Store(1)

	delivered := make([]uint64, 0, totalTickets)
	var wg sync.WaitGroup
	wg.Add(totalTickets - 1)
	for ticket := uint64(2); ticket <= totalTickets; ticket++ {
		go func(myTicket uint64) {
			defer wg.Done()
			gate.wait(myTicket)
			delivered = append(delivered, myTicket)
			gate.advance(myTicket)
		}(ticket)
	}

	deadline := time.Now().Add(2 * time.Second)
	for gate.waiterCount.Load() < totalTickets-1 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d parked waiters, got %d", totalTickets-1, gate.waiterCount.Load())
		}
		time.Sleep(time.Millisecond)
	}

	delivered = append(delivered, 1)
	gate.advance(1)
	wg.Wait()

	want := make([]uint64, totalTickets)
	for idx := range totalTickets {
		want[idx] = uint64(idx + 1)
	}
	if !slices.Equal(delivered, want) {
		t.Fatalf("ticket delivery order = %v, want %v", delivered, want)
	}
	if got := gate.waiterCount.Load(); got != 0 {
		t.Fatalf("remaining waiterCount = %d, want 0", got)
	}
	if got := gate.deliverTicket.Load(); got != totalTickets+1 {
		t.Fatalf("final deliverTicket = %d, want %d", got, totalTickets+1)
	}
	gate.waitMu.Lock()
	remainingWaiters := len(gate.waiters)
	gate.waitMu.Unlock()
	if remainingWaiters != 0 {
		t.Fatalf("remaining waiters map entries = %d, want 0", remainingWaiters)
	}
}

func TestSSEConcurrentPublishStrictMonotonicOrder(t *testing.T) {
	const rounds = 4
	const publishers = 8
	const perPublisher = sseChannelBuffer / publishers
	const eventsPerRound = publishers * perPublisher

	for _, procs := range []int{1, 4} {
		t.Run(fmt.Sprintf("GOMAXPROCS_%d", procs), func(t *testing.T) {
			prevProcs := runtime.GOMAXPROCS(procs)
			defer runtime.GOMAXPROCS(prevProcs)

			t.Run("CaseHubMultiSchool", func(t *testing.T) {
				hub := NewCaseHub()
				defer hub.Close()

				schoolA := "sch_mono_a"
				schoolB := "sch_mono_b_0"
				for candidate := 0; caseReplayShardIndex(schoolB) == caseReplayShardIndex(schoolA); candidate++ {
					schoolB = fmt.Sprintf("sch_mono_b_%d", candidate)
				}
				ch, unsub := hub.Subscribe([]string{schoolA, schoolB})
				defer unsub()

				var prevID uint64
				for round := range rounds {
					var wg sync.WaitGroup
					wg.Add(publishers)
					for worker := range publishers {
						go func(workerID int) {
							defer wg.Done()
							scope := schoolA
							if workerID%2 == 1 {
								scope = schoolB
							}
							for seq := range perPublisher {
								hub.Publish(scope, CaseEvent{
									Type:   "case_updated",
									CaseID: fmt.Sprintf("r%d_c_%d_%d", round, workerID, seq),
								})
							}
						}(worker)
					}
					wg.Wait()

					for idx := range eventsPerRound {
						select {
						case ev, open := <-ch:
							if !open {
								t.Fatalf("round %d: channel closed at event %d/%d", round, idx, eventsPerRound)
							}
							if ev.ID <= prevID {
								t.Fatalf("round %d: non-monotonic CaseHub multi-school event ID %d after %d", round, ev.ID, prevID)
							}
							prevID = ev.ID
						case <-time.After(5 * time.Second):
							t.Fatalf("round %d: timed out at event %d/%d", round, idx, eventsPerRound)
						}
					}
				}
				if got := hub.waiterCount.Load(); got != 0 {
					t.Fatalf("CaseHub waiterCount = %d, want 0", got)
				}
			})

			t.Run("CaseHubSingleScope", func(t *testing.T) {
				hub := newCaseHubWithOptions(maxFriendSSEConnectionsTotal, maxFriendReplayUsersPerShard, true)
				defer hub.Close()

				const scopeID = "stu_mono_single"
				ch, unsub := hub.Subscribe([]string{scopeID})
				defer unsub()

				var prevID uint64
				for round := range rounds {
					var wg sync.WaitGroup
					wg.Add(publishers)
					for worker := range publishers {
						go func(workerID int) {
							defer wg.Done()
							for seq := range perPublisher {
								hub.PublishRaw(scopeID, "case_updated", []byte(fmt.Sprintf(`{"r":%d,"w":%d,"s":%d}`, round, workerID, seq)))
							}
						}(worker)
					}
					wg.Wait()

					for idx := range eventsPerRound {
						select {
						case ev, open := <-ch:
							if !open {
								t.Fatalf("round %d: channel closed at event %d/%d", round, idx, eventsPerRound)
							}
							if ev.ID <= prevID {
								t.Fatalf("round %d: non-monotonic single-scope event ID %d after %d", round, ev.ID, prevID)
							}
							prevID = ev.ID
						case <-time.After(5 * time.Second):
							t.Fatalf("round %d: timed out at event %d/%d", round, idx, eventsPerRound)
						}
					}
				}
				shard := &hub.replayShards[caseReplayShardIndex(scopeID)]
				shard.mu.Lock()
				ring := shard.history[scopeID]
				inFlight := ring != nil && ring.hasInFlightDelivery()
				waiters := int32(0)
				if ring != nil {
					waiters = ring.waiterCount.Load()
				}
				shard.mu.Unlock()
				if inFlight || waiters != 0 {
					t.Fatalf("single-scope ring left inFlight=%v waiters=%d", inFlight, waiters)
				}
			})

			t.Run("FriendHub", func(t *testing.T) {
				hub := NewFriendHub()
				defer hub.Close()

				const userID = "usr_mono_friend"
				ch, _, _, _, _, unsub, err := hub.SubscribeSessionFrom(userID, "tok_mono", "")
				if err != nil {
					t.Fatal(err)
				}
				defer unsub()

				var prevSeq uint64
				for round := range rounds {
					var wg sync.WaitGroup
					wg.Add(publishers)
					for worker := range publishers {
						go func(workerID int) {
							defer wg.Done()
							for seq := range perPublisher {
								hub.Publish(userID, "friend_message", map[string]int{"r": round, "w": workerID, "s": seq})
							}
						}(worker)
					}
					wg.Wait()

					for idx := range eventsPerRound {
						select {
						case ev, open := <-ch:
							if !open {
								t.Fatalf("round %d: channel closed at event %d/%d", round, idx, eventsPerRound)
							}
							if ev.Seq <= prevSeq {
								t.Fatalf("round %d: non-monotonic FriendHub event seq %d after %d", round, ev.Seq, prevSeq)
							}
							prevSeq = ev.Seq
						case <-time.After(5 * time.Second):
							t.Fatalf("round %d: timed out at event %d/%d", round, idx, eventsPerRound)
						}
					}
				}
				shard := &hub.replayShards[friendReplayShardIndex(userID)]
				shard.mu.Lock()
				ring := shard.rings[userID]
				inFlight := ring != nil && ring.hasInFlightDelivery()
				waiters := int32(0)
				if ring != nil {
					waiters = ring.waiterCount.Load()
				}
				shard.mu.Unlock()
				if inFlight || waiters != 0 {
					t.Fatalf("friend ring left inFlight=%v waiters=%d", inFlight, waiters)
				}
			})
		})
	}
}

func TestCaseHubBatchOverflowAndDisconnectSnapshotCorrectness(t *testing.T) {
	t.Parallel()
	hub := NewCaseHub()
	defer hub.Close()

	const slowCount = 16
	const healthyCount = 2
	sharedSchools := []string{"sch_batch_a", "sch_batch_b"}

	slowChans := make([]<-chan *CaseEvent, 0, slowCount)
	for range slowCount {
		ch, _ := hub.Subscribe(sharedSchools)
		slowChans = append(slowChans, ch)
	}
	healthyChans := make([]<-chan *CaseEvent, 0, healthyCount)
	healthyUnsubs := make([]func(), 0, healthyCount)
	for range healthyCount {
		ch, unsub := hub.Subscribe(sharedSchools)
		healthyChans = append(healthyChans, ch)
		healthyUnsubs = append(healthyUnsubs, unsub)
	}
	defer func() {
		for _, unsub := range healthyUnsubs {
			unsub()
		}
	}()

	for idx := range sseChannelBuffer {
		hub.Publish("sch_batch_a", CaseEvent{
			Type:   "case_updated",
			CaseID: fmt.Sprintf("fill_%d", idx),
		})
	}
	for _, ch := range healthyChans {
		for range sseChannelBuffer {
			<-ch
		}
	}

	hub.Publish("sch_batch_a", CaseEvent{
		Type:   "case_updated",
		CaseID: "trigger_overflow",
	})

	for idx, ch := range slowChans {
		drained := 0
		for range ch {
			drained++
		}
		if drained != sseChannelBuffer {
			t.Fatalf("slow subscriber %d drained %d events before close, want %d", idx, drained, sseChannelBuffer)
		}
	}

	hub.mu.RLock()
	activeByID := len(hub.byID)
	activeSchoolA := len(hub.bySchool["sch_batch_a"])
	activeSchoolB := len(hub.bySchool["sch_batch_b"])
	hub.mu.RUnlock()
	if activeByID != healthyCount || activeSchoolA != healthyCount || activeSchoolB != healthyCount {
		t.Fatalf("post-overflow active counts: byID=%d schA=%d schB=%d, want %d", activeByID, activeSchoolA, activeSchoolB, healthyCount)
	}

	for _, schoolID := range sharedSchools {
		rawSnap, ok := hub.schoolSnapshots.Load(schoolID)
		if !ok || rawSnap == nil {
			t.Fatalf("missing snapshot for %q after batch overflow", schoolID)
		}
		if snapLen := len(rawSnap.(*caseSchoolSubscribers).subs); snapLen != healthyCount {
			t.Fatalf("snapshot len for %q = %d, want %d", schoolID, snapLen, healthyCount)
		}
	}

	hub.Publish("sch_batch_b", CaseEvent{Type: "case_updated", CaseID: "after_overflow_b"})
	for idx, ch := range healthyChans {
		evA := <-ch
		evB := <-ch
		if evA.CaseID != "trigger_overflow" || evB.CaseID != "after_overflow_b" {
			t.Fatalf("healthy subscriber %d got [%q %q], want [trigger_overflow after_overflow_b]", idx, evA.CaseID, evB.CaseID)
		}
	}

	for _, unsub := range healthyUnsubs {
		unsub()
	}

	bystanderCh, _, bystanderUnsub, err := hub.SubscribeSessionFrom("usr_bystander", "tok_bystander", []string{"sch_u1"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer bystanderUnsub()

	tok1Chans := make([]<-chan *CaseEvent, 0, 4)
	for range 4 {
		ch, _, _, subErr := hub.SubscribeSessionFrom("usr_batch", "tok_batch_1", []string{"sch_u1", "sch_u2"}, 0)
		if subErr != nil {
			t.Fatal(subErr)
		}
		tok1Chans = append(tok1Chans, ch)
	}
	tok2Chans := make([]<-chan *CaseEvent, 0, 2)
	for range 2 {
		ch, _, _, subErr := hub.SubscribeSessionFrom("usr_batch", "tok_batch_2", []string{"sch_u1", "sch_u2"}, 0)
		if subErr != nil {
			t.Fatal(subErr)
		}
		tok2Chans = append(tok2Chans, ch)
	}

	hub.DisconnectToken("tok_batch_1")
	for idx, ch := range tok1Chans {
		if _, open := <-ch; open {
			t.Fatalf("tok_batch_1 subscriber %d still open after DisconnectToken", idx)
		}
	}
	if snapA, ok := hub.schoolSnapshots.Load("sch_u1"); !ok || len(snapA.(*caseSchoolSubscribers).subs) != 3 {
		t.Fatalf("sch_u1 snapshot after DisconnectToken mismatch: ok=%v", ok)
	}
	if snapB, ok := hub.schoolSnapshots.Load("sch_u2"); !ok || len(snapB.(*caseSchoolSubscribers).subs) != 2 {
		t.Fatalf("sch_u2 snapshot after DisconnectToken mismatch: ok=%v", ok)
	}

	hub.DisconnectUser("usr_batch")
	for idx, ch := range tok2Chans {
		if _, open := <-ch; open {
			t.Fatalf("tok_batch_2 subscriber %d still open after DisconnectUser", idx)
		}
	}
	if _, exists := hub.schoolSnapshots.Load("sch_u2"); exists {
		t.Fatal("expected sch_u2 snapshot to be deleted when no subscribers remain")
	}
	snapU1, ok := hub.schoolSnapshots.Load("sch_u1")
	if !ok || len(snapU1.(*caseSchoolSubscribers).subs) != 1 {
		t.Fatalf("sch_u1 snapshot after DisconnectUser must contain only bystander")
	}
	hub.Publish("sch_u1", CaseEvent{Type: "case_updated", CaseID: "bystander_alive"})
	if ev := <-bystanderCh; ev.CaseID != "bystander_alive" {
		t.Fatalf("bystander received %q, want bystander_alive", ev.CaseID)
	}
}

func TestStudentHubBoundedReplayBytesAndLRUEviction(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	studentHub := newCaseHubWithOptions(maxFriendSSEConnectionsTotal, maxFriendReplayUsersPerShard, true)
	studentHub.now = func() time.Time { return now }
	defer studentHub.Close()

	const targetShard uint32 = 3
	const studentCount = 64
	studentScopes := collectSameCaseShardScopes(targetShard, "stu_bytecap", studentCount)
	largePayload := bytes.Repeat([]byte("x"), 32*1024)
	shard := &studentHub.replayShards[targetShard]

	var firstEventID uint64
	for idx, scopeID := range studentScopes {
		now = now.Add(time.Second)
		studentHub.PublishRaw(scopeID, "case_updated", largePayload)
		if idx == 0 {
			firstEventID = studentHub.nextEventID.Load()
		}

		shard.mu.Lock()
		if shard.totalBytes > maxCaseReplayBytesPerShard {
			gotBytes := shard.totalBytes
			shard.mu.Unlock()
			t.Fatalf("after publish %d: shard.totalBytes=%d exceeded cap %d", idx, gotBytes, maxCaseReplayBytesPerShard)
		}
		assertCaseShardAccounting(t, shard)
		shard.mu.Unlock()
	}

	shard.mu.Lock()
	_, oldestStillPresent := shard.history[studentScopes[0]]
	_, newestStillPresent := shard.history[studentScopes[studentCount-1]]
	evictedMaxID := shard.evictedRingMaxID
	ringCount := len(shard.history)
	shard.mu.Unlock()

	if oldestStillPresent {
		t.Fatalf("expected oldest student ring %q to be evicted under byte cap", studentScopes[0])
	}
	if !newestStillPresent {
		t.Fatalf("expected newest student ring %q to remain cached", studentScopes[studentCount-1])
	}
	if ringCount >= studentCount {
		t.Fatalf("expected byte-cap eviction to drop rings below %d, got %d", studentCount, ringCount)
	}
	if evictedMaxID <= firstEventID {
		t.Fatalf("evictedRingMaxID=%d, want > %d", evictedMaxID, firstEventID)
	}

	_, _, needsResync, _, _, unsub, err := studentHub.SubscribeSessionFromRaw(
		studentScopes[0],
		"tok_evicted_student",
		[]string{studentScopes[0]},
		studentHub.formatEventID(firstEventID),
	)
	if err != nil {
		t.Fatal(err)
	}
	unsub()
	if !needsResync {
		t.Fatal("expected resync for evicted student scope with cursor below evictedRingMaxID")
	}

	lruNow := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	lruHub := newCaseHubWithOptions(64, 3, true)
	lruHub.now = func() time.Time { return lruNow }
	defer lruHub.Close()

	lruScopes := collectSameCaseShardScopes(1, "stu_lru", 4)
	lruShard := &lruHub.replayShards[1]

	lruHub.PublishRaw(lruScopes[0], "case_updated", []byte(`{"step":0}`))
	lruNow = lruNow.Add(time.Second)
	lruHub.PublishRaw(lruScopes[1], "case_updated", []byte(`{"step":1}`))
	lruNow = lruNow.Add(time.Second)
	lruHub.PublishRaw(lruScopes[2], "case_updated", []byte(`{"step":2}`))
	lruNow = lruNow.Add(time.Second)
	lruHub.PublishRaw(lruScopes[0], "case_updated", []byte(`{"step":3}`))
	lruNow = lruNow.Add(time.Second)
	lruHub.PublishRaw(lruScopes[3], "case_updated", []byte(`{"step":4}`))

	lruShard.mu.Lock()
	_, hasS0 := lruShard.history[lruScopes[0]]
	_, hasS1 := lruShard.history[lruScopes[1]]
	_, hasS2 := lruShard.history[lruScopes[2]]
	_, hasS3 := lruShard.history[lruScopes[3]]
	assertCaseShardAccounting(t, lruShard)
	lruShard.mu.Unlock()
	if hasS1 || !hasS0 || !hasS2 || !hasS3 {
		t.Fatalf("LRU eviction mismatch: s0=%v s1=%v s2=%v s3=%v, want only s1 evicted", hasS0, hasS1, hasS2, hasS3)
	}

	lruNow = lruNow.Add(replayEventMaxAge + time.Second)
	lruHub.PublishRaw(lruScopes[1], "case_updated", []byte(`{"step":5}`))

	lruShard.mu.Lock()
	remainingAfterExpiry := len(lruShard.history)
	onlyS1 := lruShard.history[lruScopes[1]] != nil
	assertCaseShardAccounting(t, lruShard)
	lruShard.mu.Unlock()
	if remainingAfterExpiry != 1 || !onlyS1 {
		t.Fatalf("expired pruning mismatch: remaining=%d onlyS1=%v, want 1/true", remainingAfterExpiry, onlyS1)
	}
}

func TestFriendHubSingleRingCountCapEvictionAndInvalidatedPriority(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	hub := NewFriendHub()
	hub.now = func() time.Time { return now }
	defer hub.Close()

	const targetShard uint32 = 5
	users := collectSameFriendShardUsers(targetShard, "usr_cntcap", maxFriendReplayUsersPerShard+2)
	shard := &hub.replayShards[targetShard]

	for idx := range maxFriendReplayUsersPerShard {
		hub.Publish(users[idx], "friend_message", map[string]int{"idx": idx})
	}

	shard.mu.Lock()
	if len(shard.rings) != maxFriendReplayUsersPerShard {
		shard.mu.Unlock()
		t.Fatalf("filled shard len=%d, want %d", len(shard.rings), maxFriendReplayUsersPerShard)
	}
	if shard.totalBytes >= maxFriendReplayBytesPerShard {
		shard.mu.Unlock()
		t.Fatalf("unexpected byte pressure in count-cap test: totalBytes=%d cap=%d", shard.totalBytes, maxFriendReplayBytesPerShard)
	}
	assertFriendShardAccounting(t, shard)
	shard.mu.Unlock()

	now = now.Add(time.Second)
	hub.Publish(users[maxFriendReplayUsersPerShard], "friend_message", map[string]int{"idx": maxFriendReplayUsersPerShard})

	shard.mu.Lock()
	if len(shard.rings) != maxFriendReplayUsersPerShard {
		gotLen := len(shard.rings)
		shard.mu.Unlock()
		t.Fatalf("single-slot count-cap eviction over-evicted: len=%d, want %d", gotLen, maxFriendReplayUsersPerShard)
	}
	if shard.rings[users[0]] != nil {
		shard.mu.Unlock()
		t.Fatalf("expected oldest ring %q to be evicted", users[0])
	}
	for idx := 1; idx <= maxFriendReplayUsersPerShard; idx++ {
		if shard.rings[users[idx]] == nil {
			shard.mu.Unlock()
			t.Fatalf("active ring %q (idx=%d) was unexpectedly over-evicted", users[idx], idx)
		}
	}
	mostRecentUser := users[maxFriendReplayUsersPerShard]
	origLastActivity := shard.rings[mostRecentUser].lastActivity
	assertFriendShardAccounting(t, shard)
	shard.mu.Unlock()

	hub.InvalidateReplay(mostRecentUser)

	shard.mu.Lock()
	invalidatedRing := shard.rings[mostRecentUser]
	if invalidatedRing == nil {
		shard.mu.Unlock()
		t.Fatal("expected invalidated ring to remain until eviction pressure")
	}
	if shard.lruHead != invalidatedRing {
		shard.mu.Unlock()
		t.Fatal("InvalidateReplay must move cleared ring to lruHead")
	}
	if !invalidatedRing.lastActivity.Equal(origLastActivity) {
		shard.mu.Unlock()
		t.Fatalf("InvalidateReplay modified lastActivity: got %v, want %v", invalidatedRing.lastActivity, origLastActivity)
	}
	if invalidatedRing.count != 0 || invalidatedRing.totalBytes != 0 {
		shard.mu.Unlock()
		t.Fatalf("invalidated ring not empty: count=%d totalBytes=%d", invalidatedRing.count, invalidatedRing.totalBytes)
	}
	assertFriendShardAccounting(t, shard)
	shard.mu.Unlock()

	now = now.Add(time.Second)
	newestUser := users[maxFriendReplayUsersPerShard+1]
	hub.Publish(newestUser, "friend_message", map[string]int{"idx": maxFriendReplayUsersPerShard + 1})

	shard.mu.Lock()
	if len(shard.rings) != maxFriendReplayUsersPerShard {
		gotLen := len(shard.rings)
		shard.mu.Unlock()
		t.Fatalf("post-invalidation eviction len=%d, want %d", gotLen, maxFriendReplayUsersPerShard)
	}
	if shard.rings[mostRecentUser] != nil {
		shard.mu.Unlock()
		t.Fatalf("expected invalidated ring %q to be evicted first", mostRecentUser)
	}
	if shard.rings[users[1]] == nil {
		shard.mu.Unlock()
		t.Fatalf("expected active ring %q to be preserved when invalidated ring was available", users[1])
	}
	if shard.rings[newestUser] == nil {
		shard.mu.Unlock()
		t.Fatalf("expected newly published ring %q to be present", newestUser)
	}
	assertFriendShardAccounting(t, shard)
	shard.mu.Unlock()

	byteHub := NewFriendHub()
	byteHub.now = func() time.Time { return now }
	defer byteHub.Close()

	byteUsers := collectSameFriendShardUsers(targetShard, "usr_bytecap_frd", 40)
	byteShard := &byteHub.replayShards[targetShard]
	largeMsg := map[string]string{"body": string(bytes.Repeat([]byte("m"), 32*1024))}
	for idx, uid := range byteUsers {
		byteHub.Publish(uid, "friend_message", largeMsg)
		byteShard.mu.Lock()
		if byteShard.totalBytes > maxFriendReplayBytesPerShard {
			gotBytes := byteShard.totalBytes
			byteShard.mu.Unlock()
			t.Fatalf("after publish %d: friend shard totalBytes=%d exceeded cap %d", idx, gotBytes, maxFriendReplayBytesPerShard)
		}
		assertFriendShardAccounting(t, byteShard)
		byteShard.mu.Unlock()
	}

	byteShard.mu.Lock()
	retained := len(byteShard.rings)
	byteShard.mu.Unlock()
	minExpectedRetained := int(maxFriendReplayBytesPerShard / (34 * 1024))
	if retained < minExpectedRetained {
		t.Fatalf("byte-cap eviction over-evicted: retained=%d rings, want >= %d", retained, minExpectedRetained)
	}
}
