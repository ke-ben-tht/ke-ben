package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"keben/internal/store"
)

func TestLoginPreservesLegacyState(t *testing.T) {
	t.Parallel()
	password := "ábcdf"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]any{
		"users": map[string]map[string]any{
			"usr_1": {
				"id": "usr_1", "username": "tester", "name": "Người thử",
				"token": "old-token", "pass_hash": string(hash), "role": "member",
				"friend_code": "K123", "future_field": []string{"keep"},
			},
		},
		"sessions":    map[string]any{"usr_1": map[string]any{"status": "ended"}},
		"friend_reqs": map[string]any{"one": map[string]any{"status": "pending"}},
	}
	data, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	makeHandler := func() http.Handler {
		t.Helper()
		st, err := store.New(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return New(st, slog.New(slog.NewTextHandler(io.Discard, nil))).Routes()
	}
	call := func(handler http.Handler, method, route, token, body string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != expected {
			t.Fatalf("%s %s returned %d, want %d: %s", method, route, res.Code, expected, res.Body)
		}
		return res
	}

	handler := makeHandler()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected state.json to be removed after migration, got err=%v", err)
	}
	bakData, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("read state.json.bak: %v", err)
	}
	if bytes.Contains(bakData, []byte("old-token")) || bytes.Contains(bakData, hash) {
		t.Fatalf("state.json.bak leaked plaintext token or pass_hash: %s", bakData)
	}
	var scrubbedBackup map[string]any
	if err := json.Unmarshal(bakData, &scrubbedBackup); err != nil {
		t.Fatalf("unmarshal state.json.bak: %v", err)
	}
	if _, hasFriendReqs := scrubbedBackup["friend_reqs"]; !hasFriendReqs {
		t.Fatalf("state.json.bak lost non-secret legacy fields: %s", bakData)
	}

	meRes := call(handler, "GET", "/api/me", "old-token", "", http.StatusOK)
	var meUser store.User
	if err := json.NewDecoder(meRes.Body).Decode(&meUser); err != nil {
		t.Fatal(err)
	}
	if meUser.ID != "usr_1" || meUser.Role != store.RoleStudent || meUser.Status != store.UserStatusActive || meUser.AnonCode == "" {
		t.Fatalf("unexpected /api/me user after migration: %+v", meUser)
	}

	call(handler, "GET", "/healthz", "", "", http.StatusOK)
	call(handler, "POST", "/api/auth/login", "", `{"username":"tester","password":"x"}`, http.StatusUnauthorized)
	call(handler, "POST", "/api/auth/login", "", `{"username":"tester"} {}`, http.StatusBadRequest)
	call(handler, "POST", "/api/auth/login", "", `{"username":"tester","password":"`+strings.Repeat("a", 5000)+`"}`, http.StatusRequestEntityTooLarge)
	call(handler, "GET", "/api/checkin", "old-token", "", http.StatusNotFound)
	call(handler, "POST", "/api/auth/register", "", "", http.StatusNotFound)

	res := call(handler, "POST", "/api/auth/login", "", `{"username":" @ TESTER ","password":"ábcdf"}`, http.StatusOK)
	var auth authResponse
	if err := json.NewDecoder(res.Body).Decode(&auth); err != nil {
		t.Fatal(err)
	}
	if auth.User.ID != "usr_1" || auth.User.Role != store.RoleStudent || auth.Token == "old-token" || len(auth.Token) != 64 {
		t.Fatalf("unexpected login result: %+v", auth)
	}

	reloaded := makeHandler()
	call(reloaded, "GET", "/api/me", "old-token", "", http.StatusOK)
	call(reloaded, "GET", "/api/me", auth.Token, "", http.StatusOK)
	call(reloaded, "GET", "/api/me", "nonexistent-token", "", http.StatusUnauthorized)
}

func TestAuthMiddlewareAndRBAC(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hash, err := bcrypt.GenerateFromPassword([]byte("pass1234"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	now := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		users := []struct {
			id       string
			username string
			role     string
			anonCode string
			status   string
			token    string
		}{
			{"usr_stu", "student1", store.RoleStudent, "KB-STU11111", store.UserStatusActive, "stu-token"},
			{"usr_cns", "counselor1", store.RoleCounselor, "KB-CNS11111", store.UserStatusActive, "cns-token"},
			{"usr_dis", "locked1", store.RoleStudent, "KB-LCK11111", store.UserStatusDisabled, "dis-token"},
		}
		for _, item := range users {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, anon_code, status, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				item.id, item.username, item.username, string(hash), item.role, item.anonCode, item.status, store.FormatTime(now),
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
				 VALUES (?, ?, ?, NULL, ?)`,
				store.HashToken(item.token), item.id, store.FormatTime(now.Add(time.Hour)), store.FormatTime(now),
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	handler := New(st, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/me", handler.requireAuth()(handler.me))
	mux.HandleFunc("POST /api/auth/login", handler.login)
	mux.HandleFunc("GET /api/counselor/only", handler.requireAuth(store.RoleCounselor)(func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromContext(req.Context())
		if !ok {
			writeError(w, http.StatusInternalServerError, "missing user")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"id": user.ID, "role": user.Role})
	}))

	runReq := func(method, target, authHeader, body string, wantCode int) {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != wantCode {
			t.Fatalf("%s %s returned %d, want %d: %s", method, target, res.Code, wantCode, res.Body.String())
		}
	}

	runReq("GET", "/api/me", "", "", http.StatusUnauthorized)
	runReq("GET", "/api/me", "Basic abc", "", http.StatusUnauthorized)
	runReq("GET", "/api/me", "Bearer ", "", http.StatusUnauthorized)
	runReq("GET", "/api/me", "Bearer wrong-token", "", http.StatusUnauthorized)

	runReq("GET", "/api/me", "Bearer dis-token", "", http.StatusForbidden)
	runReq("POST", "/api/auth/login", "", `{"username":"locked1","password":"pass1234"}`, http.StatusForbidden)

	runReq("GET", "/api/counselor/only", "Bearer stu-token", "", http.StatusForbidden)
	runReq("GET", "/api/counselor/only", "Bearer cns-token", "", http.StatusOK)
}

func TestRateLimiterMinHeapEvictionAndExpiry(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)

	if !h.allowAttemptWindow("ephemeral", 1, 15*time.Millisecond) {
		t.Fatal("expected first ephemeral attempt allowed")
	}
	if h.allowAttemptWindow("ephemeral", 1, 15*time.Millisecond) {
		t.Fatal("expected second ephemeral attempt blocked within window")
	}
	time.Sleep(25 * time.Millisecond)
	if !h.allowAttemptWindow("ephemeral", 1, 15*time.Millisecond) {
		t.Fatal("expected ephemeral attempt allowed after window expiry")
	}

	for i := range maxRateLimitBuckets + 2000 {
		key := fmt.Sprintf("flood-%d", i)
		if !h.allowAttemptWindow(key, 5, time.Minute) {
			t.Fatalf("expected new key %s allowed", key)
		}
	}
	mapLen, heapLen := h.rateLimiterStats()
	if mapLen == 0 || mapLen > maxRateLimitBuckets || heapLen != mapLen {
		t.Fatalf("rate limiter size = (map=%d, heap=%d), want 0 < map == heap <= %d", mapLen, heapLen, maxRateLimitBuckets)
	}
}

func BenchmarkRateLimiterFullBucketCap(b *testing.B) {
	h := New(nil, nil)
	for i := range maxRateLimitBuckets {
		h.allowAttemptWindow(fmt.Sprintf("seed-%d", i), 10, time.Minute)
	}
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		h.allowAttemptWindow(fmt.Sprintf("burst-%d", i), 10, time.Minute)
	}
}

func BenchmarkRateLimiterParallel(b *testing.B) {
	h := New(nil, nil)
	keys := make([]string, 256)
	for i := range keys {
		keys[i] = fmt.Sprintf("user-%d", i)
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		idx := 0
		for pb.Next() {
			h.allowAttemptWindow(keys[idx&255], 1000000, time.Minute)
			idx++
		}
	})
}

func TestRateLimiterSlidingWindowPreventsBoundaryBurst(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	window := time.Minute
	limit := 10

	for i := range limit {
		if !h.allowAttemptWindowAt(base.Add(time.Duration(i)*time.Second), "attacker", limit, window) {
			t.Fatalf("attempt %d within limit should be allowed", i)
		}
	}
	if h.allowAttemptWindowAt(base.Add(59*time.Second), "attacker", limit, window) {
		t.Fatal("11th attempt inside same window must be blocked")
	}

	passedAfterBoundary := 0
	for range limit {
		if h.allowAttemptWindowAt(base.Add(61*time.Second), "attacker", limit, window) {
			passedAfterBoundary++
		}
	}
	if passedAfterBoundary > 1 {
		t.Fatalf("sliding window allowed %d boundary-burst attempts at +61s, want <= 1", passedAfterBoundary)
	}

	passedAtHalfWindow := 0
	for range limit {
		if h.allowAttemptWindowAt(base.Add(90*time.Second), "attacker", limit, window) {
			passedAtHalfWindow++
		}
	}
	if passedAtHalfWindow < 3 || passedAtHalfWindow > 5 {
		t.Fatalf("sliding window at +90s allowed %d attempts, expected smooth ~50%% recovery", passedAtHalfWindow)
	}

	passedAfterFullExpiry := 0
	for range limit {
		if h.allowAttemptWindowAt(base.Add(211*time.Second), "attacker", limit, window) {
			passedAfterFullExpiry++
		}
	}
	if passedAfterFullExpiry != limit {
		t.Fatalf("full budget after 2x window = %d, want %d", passedAfterFullExpiry, limit)
	}
}

func TestParseTrustedProxiesRejectsShortIPv4MappedPrefix(t *testing.T) {
	t.Parallel()
	if _, err := parseTrustedProxies([]string{"::ffff:10.0.0.0/64"}); err == nil {
		t.Fatal("expected error for ipv4-mapped ipv6 prefix shorter than /96")
	}
	prefixes, err := parseTrustedProxies([]string{"::ffff:10.0.0.0/104"})
	if err != nil {
		t.Fatalf("parseTrustedProxies(/104) unexpected error: %v", err)
	}
	if len(prefixes) != 1 || prefixes[0].String() != "10.0.0.0/8" {
		t.Fatalf("parseTrustedProxies(/104) = %v, want [10.0.0.0/8]", prefixes)
	}
}

func TestHandlerCloseConcurrentDispatchRedAlertSafe(t *testing.T) {
	t.Parallel()
	h := NewWithConfig(nil, nil, Config{})
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.cases.dispatchRedAlert(store.Case{CaseCode: "KB-RACE", SchoolID: "sch_1", Lane: store.LaneRed})
		}()
	}
	h.Close()
	wg.Wait()
	h.cases.dispatchRedAlert(store.Case{CaseCode: "KB-AFTER", SchoolID: "sch_1", Lane: store.LaneRed})
}

func TestRateLimiterTwoHeapInvariantsAndHotProtection(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	window := time.Minute

	assertHeapInvariants := func() {
		t.Helper()
		for shardIdx := range h.rateShards {
			shard := &h.rateShards[shardIdx]
			if len(shard.coldHeap)+len(shard.hotHeap) != len(shard.attempts) {
				t.Fatalf("shard %d count mismatch: cold=%d hot=%d map=%d", shardIdx, len(shard.coldHeap), len(shard.hotHeap), len(shard.attempts))
			}
			for i, b := range shard.coldHeap {
				if b.inHotHeap || b.heapIndex != i || b.prevCount+b.currCount >= int(b.hotThreshold) {
					t.Fatalf("shard %d invalid coldHeap[%d]: %+v", shardIdx, i, b)
				}
				if i > 0 && b.expiresNano < shard.coldHeap[(i-1)/2].expiresNano {
					t.Fatalf("shard %d coldHeap order violation at %d", shardIdx, i)
				}
			}
			for i, b := range shard.hotHeap {
				if !b.inHotHeap || b.heapIndex != i || b.prevCount+b.currCount < int(b.hotThreshold) {
					t.Fatalf("shard %d invalid hotHeap[%d]: %+v", shardIdx, i, b)
				}
				if i > 0 && b.expiresNano < shard.hotHeap[(i-1)/2].expiresNano {
					t.Fatalf("shard %d hotHeap order violation at %d", shardIdx, i)
				}
			}
		}
	}

	hotKey := "hot-target"
	for range 5 {
		if !h.allowAttemptWindowAt(base, hotKey, 5, window) {
			t.Fatal("expected initial hotKey attempts to pass")
		}
	}
	assertHeapInvariants()

	for i := range maxRateLimitBuckets + 1000 {
		noiseKey := fmt.Sprintf("noise-%d", i)
		h.allowAttemptWindowAt(base.Add(time.Second+time.Duration(i)*time.Microsecond), noiseKey, 20, window)
		h.allowAttemptWindowAt(base.Add(2*time.Second+time.Duration(i)*time.Microsecond), noiseKey, 20, window)
	}
	assertHeapInvariants()

	if h.allowAttemptWindowAt(base.Add(10*time.Second), hotKey, 5, window) {
		t.Fatal("hotKey must remain blocked after 2-hit noise flood")
	}

	slideKey := "slide-demote"
	if !h.allowAttemptWindowAt(base, slideKey, 1, window) {
		t.Fatal("first attempt on slideKey should pass")
	}
	if !h.allowAttemptWindowAt(base.Add(time.Second), slideKey, 2, window) {
		t.Fatal("second attempt on slideKey should promote to hotHeap")
	}
	if !h.allowAttemptWindowAt(base.Add(window+2*time.Second), slideKey, 1, window) {
		if h.allowAttemptWindowAt(base.Add(2*window+5*time.Second), slideKey, 1, window) != true {
			t.Fatal("slideKey should reset after 2*window")
		}
	}
	assertHeapInvariants()

	if !h.allowAttemptWindowAt(base.Add(2*window+10*time.Second), hotKey, 5, window) {
		t.Fatal("hotKey should expire cleanly after 2*window")
	}
	assertHeapInvariants()
}

func TestCaseHubRingBufferWraparoundAndBinarySearchReplay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	hub := NewCaseHub()
	hub.now = func() time.Time { return now }

	total := maxReplayEventsPerSchool*2 + 17
	for i := range total {
		now = now.Add(time.Millisecond)
		hub.Publish("sch_ring", CaseEvent{
			Type:   "case_created",
			CaseID: fmt.Sprintf("cas_%03d", i),
			Lane:   store.LaneYellow,
		})
	}

	_, replayMid, unsubMid := hub.SubscribeFrom([]string{"sch_ring"}, uint64(total-10))
	unsubMid()
	if len(replayMid) != 10 {
		t.Fatalf("replayMid len = %d, want 10", len(replayMid))
	}
	for i, ev := range replayMid {
		wantID := uint64(total - 10 + i + 1)
		if ev.ID != wantID {
			t.Fatalf("replayMid[%d].ID = %d, want %d", i, ev.ID, wantID)
		}
	}

	_, replayCaughtUp, unsubCaughtUp := hub.SubscribeFrom([]string{"sch_ring"}, uint64(total))
	unsubCaughtUp()
	if len(replayCaughtUp) != 0 {
		t.Fatalf("replayCaughtUp len = %d, want 0", len(replayCaughtUp))
	}

	_, replayAll, unsubAll := hub.SubscribeFrom([]string{"sch_ring"}, 1)
	unsubAll()
	if len(replayAll) != maxReplayEventsPerSchool {
		t.Fatalf("replayAll len = %d, want %d", len(replayAll), maxReplayEventsPerSchool)
	}
	if replayAll[0].ID != uint64(total-maxReplayEventsPerSchool+1) || replayAll[len(replayAll)-1].ID != uint64(total) {
		t.Fatalf("unexpected replayAll ID range: [%d..%d]", replayAll[0].ID, replayAll[len(replayAll)-1].ID)
	}

	now = now.Add(replayEventMaxAge + time.Second)
	_, replayExpired, unsubExpired := hub.SubscribeFrom([]string{"sch_ring"}, 1)
	unsubExpired()
	if len(replayExpired) != 0 {
		t.Fatalf("replayExpired len = %d, want 0", len(replayExpired))
	}
}

func BenchmarkRateLimiterFullBucketCapWithHotRoot(b *testing.B) {
	h := New(nil, nil)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i := range 64 {
		key := fmt.Sprintf("hot-%d", i)
		for range int(hotPromotionThreshold(10)) {
			h.allowAttemptWindowAt(base, key, 10, time.Minute)
		}
	}
	for i := range maxRateLimitBuckets {
		h.allowAttemptWindowAt(base.Add(time.Second), fmt.Sprintf("seed-%d", i), 10, time.Minute)
	}
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		h.allowAttemptWindowAt(base.Add(2*time.Second+time.Duration(i)*time.Nanosecond), fmt.Sprintf("burst-%d", i), 10, time.Minute)
	}
}

func TestRecentChatMessageHeapBoundsAndEviction(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }

	digest, hasText := hashChatSpamText("xin chào")
	if !hasText {
		t.Fatal("expected non-empty digest")
	}

	assertHeap := func() {
		t.Helper()
		for shardIdx := range h.rateShards {
			shard := &h.rateShards[shardIdx]
			if len(shard.recentMessages) > maxRateLimitBucketsPerShard {
				t.Fatalf("shard %d recentMessages=%d exceeds cap %d", shardIdx, len(shard.recentMessages), maxRateLimitBucketsPerShard)
			}
			if len(shard.recentMessages) != len(shard.recentHeap) {
				t.Fatalf("shard %d map=%d heap=%d mismatch", shardIdx, len(shard.recentMessages), len(shard.recentHeap))
			}
			for i, rec := range shard.recentHeap {
				if rec.heapIndex != i || shard.recentMessages[rec.key] != rec {
					t.Fatalf("shard %d corrupted recentHeap[%d]: %+v", shardIdx, i, rec)
				}
				if i > 0 && rec.expiresAtNano < shard.recentHeap[(i-1)/2].expiresAtNano {
					t.Fatalf("shard %d recentHeap order violation at %d", shardIdx, i)
				}
			}
		}
	}

	for i := range maxRateLimitBuckets + 500 {
		now = now.Add(time.Microsecond)
		h.recordChatMessageDigest(fmt.Sprintf("scope-%d", i), digest, true, "sess", "turn", 10*time.Second)
	}
	assertHeap()

	now = now.Add(11 * time.Second)
	_, _, _, isDup, _ := h.checkChatDuplicate("scope-0", "xin chào", "sess", "turn-2")
	if isDup {
		t.Fatal("expected expired message not to be reported as duplicate")
	}
	h.recordChatMessageDigest("fresh-scope", digest, true, "sess", "turn-3", 5*time.Second)
	assertHeap()
}

func BenchmarkChatDuplicateGuardFullCap(b *testing.B) {
	h := New(nil, nil)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }
	digest, _ := hashChatSpamText("xin chào bạn")
	for i := range maxRateLimitBuckets {
		h.recordChatMessageDigest(fmt.Sprintf("seed-%d", i), digest, true, "s", "t", time.Minute)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		now = now.Add(time.Nanosecond)
		h.recordChatMessageDigest(fmt.Sprintf("burst-%d", i), digest, true, "s", "t", time.Minute)
	}
}

func TestAuthPanicRecoveryStoreBusyAndAdminETag(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, _, err := st.CreateSchool(ctx, "THPT Guard", store.SchoolLevelTHPT, 240, 1440, "GRD12345", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "adm.guard", "Admin", "secret123", store.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, "adm.guard", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	h := New(st, slog.New(slog.NewTextHandler(&logBuf, nil)))
	h.invalidAuthIPLimit = 3
	t.Cleanup(h.Close)
	routes := h.Routes()

	oversizedReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	oversizedReq.RemoteAddr = "198.51.100.10:1234"
	oversizedReq.Header.Set("Authorization", "Bearer "+strings.Repeat("x", maxBearerTokenBytes+1))
	oversizedRec := httptest.NewRecorder()
	routes.ServeHTTP(oversizedRec, oversizedReq)
	if oversizedRec.Code != http.StatusUnauthorized {
		t.Fatalf("oversized bearer token status = %d, want 401", oversizedRec.Code)
	}

	for attempt := 0; attempt < 2; attempt++ {
		badReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		badReq.RemoteAddr = "198.51.100.10:1234"
		badReq.Header.Set("Authorization", "Bearer invalid-token")
		badRec := httptest.NewRecorder()
		routes.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusUnauthorized {
			t.Fatalf("invalid token attempt %d status = %d, want 401", attempt+2, badRec.Code)
		}
	}
	floodReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	floodReq.RemoteAddr = "198.51.100.10:1234"
	floodReq.Header.Set("Authorization", "Bearer invalid-token")
	floodRec := httptest.NewRecorder()
	routes.ServeHTTP(floodRec, floodReq)
	if floodRec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th invalid auth attempt status = %d, want 429", floodRec.Code)
	}

	busyRec := httptest.NewRecorder()
	h.writeStoreError(busyRec, store.ErrServerBusy)
	if busyRec.Code != http.StatusServiceUnavailable || busyRec.Header().Get("Retry-After") != "5" {
		t.Fatalf("ErrServerBusy status=%d retry=%q, want 503/5", busyRec.Code, busyRec.Header().Get("Retry-After"))
	}

	timeoutRec := httptest.NewRecorder()
	h.writeStoreError(timeoutRec, context.DeadlineExceeded)
	if timeoutRec.Code != http.StatusServiceUnavailable || timeoutRec.Header().Get("Retry-After") != "5" {
		t.Fatalf("DeadlineExceeded status=%d retry=%q, want 503/5", timeoutRec.Code, timeoutRec.Header().Get("Retry-After"))
	}

	cancelRec := httptest.NewRecorder()
	h.writeStoreError(cancelRec, context.Canceled)
	if cancelRec.Body.Len() != 0 {
		t.Fatalf("context.Canceled should be silent, got body=%q", cancelRec.Body.String())
	}

	abortedRec := httptest.NewRecorder()
	h.writeStoreError(abortedRec, store.ErrWriteBatchAborted)
	if abortedRec.Code != http.StatusServiceUnavailable || abortedRec.Header().Get("Retry-After") != "5" {
		t.Fatalf("ErrWriteBatchAborted status=%d retry=%q, want 503/5", abortedRec.Code, abortedRec.Header().Get("Retry-After"))
	}

	wrappedAbortedRec := httptest.NewRecorder()
	h.writeStoreError(wrappedAbortedRec, fmt.Errorf("%w: %w", store.ErrWriteBatchAborted, context.Canceled))
	if wrappedAbortedRec.Code != http.StatusServiceUnavailable || wrappedAbortedRec.Header().Get("Retry-After") != "5" {
		t.Fatalf("wrapped ErrWriteBatchAborted status=%d retry=%q, want 503/5", wrappedAbortedRec.Code, wrappedAbortedRec.Header().Get("Retry-After"))
	}

	panicHandler := h.withSecurityHeaders(h.withPanicRecovery(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	panicRec := httptest.NewRecorder()
	panicHandler.ServeHTTP(panicRec, httptest.NewRequest(http.MethodGet, "/panic-test", nil))
	if panicRec.Code != http.StatusInternalServerError || !strings.Contains(panicRec.Body.String(), "internal error") {
		t.Fatalf("panic recovery status=%d body=%q, want 500 internal error", panicRec.Code, panicRec.Body.String())
	}
	if !strings.Contains(logBuf.String(), "http handler panic recovered") {
		t.Fatalf("expected structured panic log, got %q", logBuf.String())
	}

	abortHandler := h.withPanicRecovery(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	var repanicked any
	func() {
		defer func() { repanicked = recover() }()
		abortHandler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/abort", nil))
	}()
	if repanicked != http.ErrAbortHandler {
		t.Fatalf("expected http.ErrAbortHandler to re-panic, got %v", repanicked)
	}

	reqZone1 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	reqZone1.RemoteAddr = "[fe80::1%eth0]:12345"
	reqZone2 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	reqZone2.RemoteAddr = "[fe80::1%en0]:54321"
	if ip1, ip2 := clientIPWithTrusted(reqZone1, nil), clientIPWithTrusted(reqZone2, nil); ip1 != "fe80::1" || ip1 != ip2 {
		t.Fatalf("IPv6 zone stripping mismatch: ip1=%q ip2=%q", ip1, ip2)
	}

	noCases := &Handler{friendsHub: NewFriendHub()}
	noCases.Close()
	select {
	case <-noCases.friendsHub.Done():
	default:
		t.Fatal("Handler.Close() with nil cases must still close friendsHub")
	}

	for _, path := range []string{"/api/admin/schools", "/api/admin/invites?school_id=" + school.ID, "/api/admin/users"} {
		req1 := httptest.NewRequest(http.MethodGet, path, nil)
		req1.Header.Set("Authorization", "Bearer "+adminToken)
		rec1 := httptest.NewRecorder()
		routes.ServeHTTP(rec1, req1)
		etag := rec1.Header().Get("ETag")
		if rec1.Code != http.StatusOK || etag == "" {
			t.Fatalf("GET %s status=%d etag=%q", path, rec1.Code, etag)
		}
		req2 := httptest.NewRequest(http.MethodGet, path, nil)
		req2.Header.Set("Authorization", "Bearer "+adminToken)
		req2.Header.Set("If-None-Match", etag)
		rec2 := httptest.NewRecorder()
		routes.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusNotModified {
			t.Fatalf("conditional GET %s status=%d, want 304", path, rec2.Code)
		}
	}
}

func TestAuthenticatedCachedSessionBypassesNATInvalidAuthLimit(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Shared NAT", store.SchoolLevelTHPT, 240, 1440, "NAT2026A", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	_, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student.nat",
		Password:   "matkhau123",
		Name:       "Học sinh NAT",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.invalidAuthIPLimit = 3
	t.Cleanup(h.Close)
	routes := h.Routes()

	const sharedSchoolNAT = "198.51.100.77:51000"

	warmReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	warmReq.RemoteAddr = sharedSchoolNAT
	warmReq.Header.Set("Authorization", "Bearer "+studentToken)
	warmRec := httptest.NewRecorder()
	routes.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		t.Fatalf("initial /api/me status = %d, want 200", warmRec.Code)
	}

	for attempt := 0; attempt < 3; attempt++ {
		badReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		badReq.RemoteAddr = sharedSchoolNAT
		badReq.Header.Set("Authorization", "Bearer invalid-attacker-token")
		badRec := httptest.NewRecorder()
		routes.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusUnauthorized {
			t.Fatalf("bad attempt %d status = %d, want 401", attempt+1, badRec.Code)
		}
	}

	blockedReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	blockedReq.RemoteAddr = sharedSchoolNAT
	blockedReq.Header.Set("Authorization", "Bearer invalid-attacker-token")
	blockedRec := httptest.NewRecorder()
	routes.ServeHTTP(blockedRec, blockedReq)
	if blockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("exhausted unauthenticated request status = %d, want 429", blockedRec.Code)
	}

	authedMeReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	authedMeReq.RemoteAddr = sharedSchoolNAT
	authedMeReq.Header.Set("Authorization", "Bearer "+studentToken)
	authedMeRec := httptest.NewRecorder()
	routes.ServeHTTP(authedMeRec, authedMeReq)
	if authedMeRec.Code != http.StatusOK {
		t.Fatalf("valid cached session /api/me under NAT flood status = %d, want 200", authedMeRec.Code)
	}

	redCaseReq := httptest.NewRequest(
		http.MethodPost,
		"/api/cases",
		strings.NewReader(`{"category":"physical_assault","imminent_danger":true,"description":"Em đang bị đe dọa ở cổng trường"}`),
	)
	redCaseReq.RemoteAddr = sharedSchoolNAT
	redCaseReq.Header.Set("Authorization", "Bearer "+studentToken)
	redCaseReq.Header.Set("Content-Type", "application/json")
	redCaseRec := httptest.NewRecorder()
	routes.ServeHTTP(redCaseRec, redCaseReq)
	if redCaseRec.Code != http.StatusCreated {
		t.Fatalf("valid student RED-alert case submission under NAT flood status = %d body=%s, want 201", redCaseRec.Code, redCaseRec.Body.String())
	}

	stillBlockedReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	stillBlockedReq.RemoteAddr = sharedSchoolNAT
	stillBlockedReq.Header.Set("Authorization", "Bearer another-bad-token")
	stillBlockedRec := httptest.NewRecorder()
	routes.ServeHTTP(stillBlockedRec, stillBlockedReq)
	if stillBlockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("subsequent unauthenticated request status = %d, want 429", stillBlockedRec.Code)
	}
}

func TestTypingCoalesceFIFOEvictionAndInvariants(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	t.Cleanup(h.Close)
	base := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	now := base
	h.now = func() time.Time { return now }

	assertShardInvariants := func(shard *typingCoalesceShard) {
		t.Helper()
		shard.mu.Lock()
		defer shard.mu.Unlock()
		if len(shard.lastSent) > maxTypingCoalescePerShard {
			t.Fatalf("shard len=%d exceeds cap %d", len(shard.lastSent), maxTypingCoalescePerShard)
		}
		count := 0
		var prev *typingCoalesceEntry
		for cur := shard.head; cur != nil; cur = cur.next {
			if cur.prev != prev {
				t.Fatalf("broken prev pointer at index %d", count)
			}
			if shard.lastSent[cur.key] != cur {
				t.Fatalf("map mismatch for key %+v", cur.key)
			}
			if prev != nil && cur.lastSent.Before(prev.lastSent) {
				t.Fatalf("FIFO timestamp order violation at index %d", count)
			}
			prev = cur
			count++
		}
		if prev != shard.tail {
			t.Fatal("tail pointer does not match last list node")
		}
		if count != len(shard.lastSent) {
			t.Fatalf("list count=%d != map len=%d", count, len(shard.lastSent))
		}
	}

	keys := make([]typingCoalesceKey, 0, maxTypingCoalescePerShard+2)
	for i := 0; len(keys) < maxTypingCoalescePerShard+2; i++ {
		cand := typingCoalesceKey{userID: fmt.Sprintf("u_%d", i), friendshipID: "fr_fifo"}
		if typingCoalesceShardIndex(cand) == 0 {
			keys = append(keys, cand)
		}
	}

	shard := &h.typingShards[0]
	for i := range maxTypingCoalescePerShard {
		now = base.Add(time.Duration(i) * time.Millisecond)
		ok, _ := h.shouldPublishTyping(keys[i].userID, keys[i].friendshipID, true)
		if !ok {
			t.Fatalf("initial typing publish %d unexpectedly coalesced", i)
		}
	}
	assertShardInvariants(shard)

	if ok, _ := h.shouldPublishTyping(keys[0].userID, keys[0].friendshipID, true); ok {
		t.Fatal("expected active key within coalesce window to be coalesced")
	}

	overflowKey := keys[maxTypingCoalescePerShard]
	now = base.Add(time.Duration(maxTypingCoalescePerShard) * time.Millisecond)
	if ok, _ := h.shouldPublishTyping(overflowKey.userID, overflowKey.friendshipID, true); !ok {
		t.Fatal("expected overflow key to publish")
	}
	assertShardInvariants(shard)

	shard.mu.Lock()
	afterOverflowLen := len(shard.lastSent)
	_, oldestPresent := shard.lastSent[keys[0]]
	shard.mu.Unlock()
	if afterOverflowLen != maxTypingCoalescePerShard {
		t.Fatalf("len after single overflow = %d, want %d", afterOverflowLen, maxTypingCoalescePerShard)
	}
	if oldestPresent {
		t.Fatal("expected only oldest head key to be evicted at cap")
	}
	if ok, _ := h.shouldPublishTyping(keys[1].userID, keys[1].friendshipID, true); ok {
		t.Fatal("expected keys[1] to remain coalesced after single head eviction")
	}
	if ok, _ := h.shouldPublishTyping(keys[maxTypingCoalescePerShard-1].userID, keys[maxTypingCoalescePerShard-1].friendshipID, true); ok {
		t.Fatal("expected recent key to remain coalesced after single head eviction")
	}

	now = base.Add(friendTypingCoalesceWindow + time.Millisecond)
	if ok, _ := h.shouldPublishTyping(keys[1].userID, keys[1].friendshipID, true); !ok {
		t.Fatal("expected keys[1] to publish after its coalesce window elapsed")
	}
	assertShardInvariants(shard)
	shard.mu.Lock()
	if shard.head == nil || shard.head.key != keys[2] || shard.tail == nil || shard.tail.key != keys[1] {
		shard.mu.Unlock()
		t.Fatalf("expected refresh to move keys[1] to tail and expose keys[2] at head")
	}
	shard.mu.Unlock()

	now = base.Add(friendTypingCoalesceWindow + 51*time.Millisecond)
	afterExpiryKey := keys[maxTypingCoalescePerShard+1]
	if ok, _ := h.shouldPublishTyping(afterExpiryKey.userID, afterExpiryKey.friendshipID, true); !ok {
		t.Fatal("expected new key after partial expiry to publish")
	}
	assertShardInvariants(shard)
	shard.mu.Lock()
	afterPartialExpiryLen := len(shard.lastSent)
	shard.mu.Unlock()
	if afterPartialExpiryLen != maxTypingCoalescePerShard-50+1 {
		t.Fatalf("len after popping 50 expired + adding 1 = %d, want %d", afterPartialExpiryLen, maxTypingCoalescePerShard-50+1)
	}
	if ok, _ := h.shouldPublishTyping(keys[52].userID, keys[52].friendshipID, true); ok {
		t.Fatal("expected unexpired keys[52] to stay coalesced")
	}
	if ok, _ := h.shouldPublishTyping(keys[1].userID, keys[1].friendshipID, true); ok {
		t.Fatal("expected recently refreshed keys[1] to stay coalesced")
	}

	if ok, _ := h.shouldPublishTyping(keys[1].userID, keys[1].friendshipID, false); !ok {
		t.Fatal("expected stop-typing event to always publish")
	}
	h.clearTypingCoalesce(keys[52].userID, keys[52].friendshipID)
	assertShardInvariants(shard)
}

func TestRateLimiterLimitOneHotHeapPromotion(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	t.Cleanup(h.Close)
	base := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	window := time.Minute

	assertShardHeapsValid := func(shardIdx uint32) {
		t.Helper()
		shard := &h.rateShards[shardIdx]
		shard.mu.Lock()
		defer shard.mu.Unlock()
		if len(shard.coldHeap)+len(shard.hotHeap) != len(shard.attempts) {
			t.Fatalf("shard %d count mismatch: cold=%d hot=%d map=%d", shardIdx, len(shard.coldHeap), len(shard.hotHeap), len(shard.attempts))
		}
		for i, bucket := range shard.coldHeap {
			if bucket.inHotHeap || bucket.heapIndex != i || shard.attempts[bucket.key] != bucket {
				t.Fatalf("shard %d invalid coldHeap[%d]: %+v", shardIdx, i, bucket)
			}
			if i > 0 && bucket.expiresNano < shard.coldHeap[(i-1)/2].expiresNano {
				t.Fatalf("shard %d coldHeap order violation at %d", shardIdx, i)
			}
		}
		for i, bucket := range shard.hotHeap {
			if !bucket.inHotHeap || bucket.heapIndex != i || shard.attempts[bucket.key] != bucket {
				t.Fatalf("shard %d invalid hotHeap[%d]: %+v", shardIdx, i, bucket)
			}
			if i > 0 && bucket.expiresNano < shard.hotHeap[(i-1)/2].expiresNano {
				t.Fatalf("shard %d hotHeap order violation at %d", shardIdx, i)
			}
		}
	}

	targetKey := rateKey{scope: rateScopeRaw, key: "limit-one-target"}
	targetShardIdx := rateLimiterShardIndex(targetKey)
	if allowed, _ := h.rateShards.allowWindowWithRetryAt(base, targetKey, 1, window); !allowed {
		t.Fatal("expected first limit==1 attempt to pass")
	}
	if allowed, _ := h.rateShards.allowWindowWithRetryAt(base.Add(time.Second), targetKey, 1, window); allowed {
		t.Fatal("expected second limit==1 attempt within window to be rejected")
	}
	targetShard := &h.rateShards[targetShardIdx]
	targetShard.mu.Lock()
	targetEntry := targetShard.attempts[targetKey]
	promoted := targetEntry != nil && targetEntry.inHotHeap
	targetShard.mu.Unlock()
	if !promoted {
		t.Fatal("expected rejected limit==1 bucket to be promoted to hotHeap")
	}
	assertShardHeapsValid(targetShardIdx)

	for i, flooded := 0, 0; flooded < maxRateLimitBucketsPerShard*3; i++ {
		noiseKey := rateKey{scope: rateScopeRaw, key: fmt.Sprintf("flood-l1-%d", i)}
		if rateLimiterShardIndex(noiseKey) != targetShardIdx {
			continue
		}
		h.rateShards.allowWindowWithRetryAt(base.Add(2*time.Second+time.Duration(flooded)*time.Microsecond), noiseKey, 10, window)
		flooded++
	}
	assertShardHeapsValid(targetShardIdx)

	if allowed, _ := h.rateShards.allowWindowWithRetryAt(base.Add(10*time.Second), targetKey, 1, window); allowed {
		t.Fatal("saturated limit==1 key was evicted by single-hit flood keys")
	}
	if allowed, _ := h.rateShards.allowWindowWithRetryAt(base.Add(2*window+5*time.Second), targetKey, 1, window); !allowed {
		t.Fatal("limit==1 key should recover after 2*window expiry")
	}
	assertShardHeapsValid(targetShardIdx)

	boundaryKey := rateKey{scope: rateScopeRaw, key: "limit-one-boundary"}
	boundaryShardIdx := rateLimiterShardIndex(boundaryKey)
	if allowed, _ := h.rateShards.allowWindowWithRetryAt(base, boundaryKey, 1, window); !allowed {
		t.Fatal("expected first boundary limit==1 attempt to pass")
	}
	if allowed, _ := h.rateShards.allowWindowWithRetryAt(base.Add(window), boundaryKey, 1, window); allowed {
		t.Fatal("expected exact-boundary limit==1 attempt to be rejected")
	}
	boundaryShard := &h.rateShards[boundaryShardIdx]
	boundaryShard.mu.Lock()
	boundaryEntry := boundaryShard.attempts[boundaryKey]
	boundaryPromoted := boundaryEntry != nil && boundaryEntry.inHotHeap
	boundaryShard.mu.Unlock()
	if !boundaryPromoted {
		t.Fatal("expected boundary-rejected limit==1 bucket to be promoted to hotHeap")
	}
	assertShardHeapsValid(boundaryShardIdx)
}

func TestAllowWindowsAtomicAtAtomicity(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	specs := []rateWindowSpec{
		{scope: rateScopeWHO5CooldownUser, limit: 1, window: 10 * time.Second},
		{scope: rateScopeWHO5User, limit: 2, window: time.Minute},
		{scope: rateScopeWHO5HourlyUser, limit: 2, window: time.Hour},
	}

	if allowed, _, _ := h.rateShards.allowWindowsAtomicAt(base, "usr_atomic", specs); !allowed {
		t.Fatal("first atomic attempt should pass")
	}
	if allowed, retryAfter, rejectedIdx := h.rateShards.allowWindowsAtomicAt(base.Add(2*time.Second), "usr_atomic", specs); allowed || rejectedIdx != 0 || retryAfter <= 0 {
		t.Fatalf("second attempt during cooldown: allowed=%v rejectedIdx=%d retryAfter=%d", allowed, rejectedIdx, retryAfter)
	}
	if allowed, _, _ := h.rateShards.allowWindowsAtomicAt(base.Add(11*time.Second), "usr_atomic", specs); !allowed {
		t.Fatal("attempt after cooldown should pass")
	}

	if allowed, _, rejectedIdx := h.rateShards.allowWindowsAtomicAt(base.Add(25*time.Second), "usr_atomic", specs); allowed || rejectedIdx != 1 {
		t.Fatalf("third attempt within minute should reject on minute window: allowed=%v rejectedIdx=%d", allowed, rejectedIdx)
	}

	shard := &h.rateShards[rateLimiterShardIndex(rateKey{key: "usr_atomic"})]
	shard.mu.Lock()
	cooldownEntry := shard.attempts[rateKey{scope: rateScopeWHO5CooldownUser, key: "usr_atomic"}]
	cooldownStart := cooldownEntry.windowStartNano
	cooldownCount := cooldownEntry.currCount
	shard.mu.Unlock()
	if cooldownStart != base.Add(10*time.Second).UnixNano() || cooldownCount != 1 {
		t.Fatalf("rejected minute window mutated cooldown bucket: start=%d count=%d want start=%d count=1", cooldownStart, cooldownCount, base.Add(10*time.Second).UnixNano())
	}
}

func TestSSEHeartbeatWheelBroadcastAndClose(t *testing.T) {
	t.Parallel()
	wheel := newSSEHeartbeatWheel(64 * time.Millisecond)
	defer wheel.Close()

	slot, ok := wheel.assignBucket()
	if !ok {
		t.Fatal("expected wheel bucket assignment to succeed")
	}
	ch1 := wheel.bucketChan(slot)
	select {
	case <-ch1:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for heartbeat wheel tick")
	}
	ch2 := wheel.bucketChan(slot)
	select {
	case <-ch2:
		t.Fatal("next heartbeat channel should not already be closed immediately after tick")
	default:
	}
	wheel.Close()
	if _, ok := wheel.assignBucket(); ok {
		t.Fatal("assignBucket should fail after Close")
	}
}
