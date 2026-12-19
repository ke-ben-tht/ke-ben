package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"keben/internal/store"
)

func TestResponseCacheBoundsEvictionAndQueryParam(t *testing.T) {
	cache := newHTTPResponseCache()

	oversizedKey := responseCacheKey{route: cachedRouteCounselorCases, actorID: "cns_big"}
	oversizedRaw := bytes.Repeat([]byte("x"), responseCacheMaxEntryBytes+1)
	oversizedEntry := &cachedHTTPResponse{
		version:      responseCacheVersion{v0: 1, v1: 1, v2: 1, v3: 1},
		rawJSON:      oversizedRaw,
		rawLenHeader: contentLengthHeader(len(oversizedRaw)),
		etag:         `W/"big"`,
		etagHeader:   []string{`W/"big"`}[:1:1],
		totalBytes:   int64(responseCacheEntryOverhead + len(oversizedRaw) + 7),
	}
	cache.put(responseCacheShardIndex(oversizedKey), oversizedKey, oversizedEntry)
	if cache.totalBytes() != 0 {
		t.Fatalf("oversized entry must be skipped, got totalBytes=%d", cache.totalBytes())
	}

	staleVer := responseCacheVersion{v0: 1, v1: 1, v2: 1, v3: 1}
	freshVer := responseCacheVersion{v0: 1, v1: 1, v2: 1, v3: 2}
	chunkPayload := bytes.Repeat([]byte("a"), 32*1024)
	var staleKeys []responseCacheKey
	for i := 0; len(staleKeys) < 24; i++ {
		k := responseCacheKey{route: cachedRouteCounselorCases, actorID: fmt.Sprintf("stale_%d", i)}
		if responseCacheShardIndex(k) != 0 {
			continue
		}
		staleKeys = append(staleKeys, k)
		cache.put(0, k, &cachedHTTPResponse{
			version:      staleVer,
			rawJSON:      chunkPayload,
			rawLenHeader: contentLengthHeader(len(chunkPayload)),
			etag:         `W/"stale"`,
			etagHeader:   []string{`W/"stale"`}[:1:1],
			totalBytes:   int64(responseCacheEntryOverhead + len(chunkPayload) + 9),
		})
	}

	var freshKeys []responseCacheKey
	for i := 0; len(freshKeys) < 40; i++ {
		k := responseCacheKey{route: cachedRouteCounselorCases, actorID: fmt.Sprintf("fresh_%d", i)}
		if responseCacheShardIndex(k) != 0 {
			continue
		}
		freshKeys = append(freshKeys, k)
		cache.put(0, k, &cachedHTTPResponse{
			version:      freshVer,
			rawJSON:      chunkPayload,
			rawLenHeader: contentLengthHeader(len(chunkPayload)),
			etag:         `W/"fresh"`,
			etagHeader:   []string{`W/"fresh"`}[:1:1],
			totalBytes:   int64(responseCacheEntryOverhead + len(chunkPayload) + 9),
		})
	}

	cache.shards[0].mu.RLock()
	shardBytes := cache.shards[0].totalBytes
	shardEntries := len(cache.shards[0].entries)
	staleRemaining := 0
	for _, k := range staleKeys {
		if _, ok := cache.shards[0].entries[k]; ok {
			staleRemaining++
		}
	}
	cache.shards[0].mu.RUnlock()

	if shardBytes > responseCacheMaxBytesPerShard {
		t.Fatalf("shard 0 bytes=%d exceeds cap %d", shardBytes, responseCacheMaxBytesPerShard)
	}
	if shardEntries > responseCacheMaxEntriesPerShard {
		t.Fatalf("shard 0 entries=%d exceeds cap %d", shardEntries, responseCacheMaxEntriesPerShard)
	}
	if staleRemaining != 0 {
		t.Fatalf("expected stale-first eviction to drop all stale entries, %d remaining", staleRemaining)
	}
	if total := cache.totalBytes(); total > responseCacheMaxTotalBytes {
		t.Fatalf("global cache bytes=%d exceeds cap %d", total, responseCacheMaxTotalBytes)
	}

	queryCases := []struct {
		raw string
		key string
	}{
		{"", "code"},
		{"code=ABCD-1234", "code"},
		{"limit=20&lane=red&status=new", "lane"},
		{"limit=20&lane=red&status=new", "status"},
		{"limit=20&lane=red&status=new", "missing"},
		{"code=AB+CD%2012&other=1", "code"},
		{"school%5Fid=sch_1&limit=10", "school_id"},
		{"limit=&limit=20", "limit"},
		{"code=bad%ZZ&code=good", "code"},
		{"bad;semi=1&code=ok", "code"},
		{"flag&code=yes", "flag"},
		{"flag&code=yes", "code"},
	}
	for _, tc := range queryCases {
		parsed, _ := url.ParseQuery(tc.raw)
		want := parsed.Get(tc.key)
		got := queryParam(tc.raw, tc.key)
		if got != want {
			t.Fatalf("queryParam(%q, %q) = %q, want %q", tc.raw, tc.key, got, want)
		}
	}
}

func TestHighTrafficInviteSurgeMemoryBounds(t *testing.T) {
	runtime.GC()
	baselineGoroutines := runtime.NumGoroutine()

	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	school, _, err := st.CreateSchool(ctx, "THPT Crowd Surge", store.SchoolLevelTHPT, 240, 1440, "SURGE001", 200, time.Now().UTC().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	minHash, err := bcrypt.GenerateFromPassword([]byte("pass1234"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	nowUTC := time.Now().UTC()
	nowStr := store.FormatTime(nowUTC)
	expStr := store.FormatTime(nowUTC.Add(24 * time.Hour))

	cnsID := "usr_surge_cns"
	cnsToken := "tok_surge_counselor_0001"
	hostUser := store.User{
		ID:         "usr_surge_host",
		Username:   "surge.host",
		Name:       "Host Student",
		Role:       store.RoleStudent,
		SchoolID:   school.ID,
		AnonCode:   "HS-HOST01",
		FriendCode: "KB-HOST-0001",
		Status:     store.UserStatusActive,
	}
	hostToken := "tok_surge_host_0001"

	const studentCount = 60
	type seededStudent struct {
		user  store.User
		token string
	}
	students := make([]seededStudent, studentCount)
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
			 VALUES (?, 'surge_cns', 'Surge Counselor', ?, ?, NULL, NULL, NULL, '{}', 'active', ?)`,
			cnsID, string(minHash), store.RoleCounselor, nowStr,
		); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
			hashBearerToken(cnsToken), cnsID, expStr, nowStr,
		); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '{}', 'active', ?)`,
			hostUser.ID, hostUser.Username, hostUser.Name, string(minHash), store.RoleStudent, school.ID, hostUser.AnonCode, hostUser.FriendCode, nowStr,
		); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
			hashBearerToken(hostToken), hostUser.ID, expStr, nowStr,
		); execErr != nil {
			return execErr
		}
		for i := 0; i < studentCount; i++ {
			u := store.User{
				ID:         fmt.Sprintf("usr_surge_%02d", i),
				Username:   fmt.Sprintf("surge.stu.%02d", i),
				Name:       fmt.Sprintf("Student %02d", i),
				Role:       store.RoleStudent,
				SchoolID:   school.ID,
				AnonCode:   fmt.Sprintf("HS-SRG%02d", i),
				FriendCode: fmt.Sprintf("KB-SRG0-%04d", i+1),
				Status:     store.UserStatusActive,
			}
			tok := fmt.Sprintf("tok_surge_stu_%04d", i)
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '{}', 'active', ?)`,
				u.ID, u.Username, u.Name, string(minHash), store.RoleStudent, school.ID, u.AnonCode, u.FriendCode, nowStr,
			); execErr != nil {
				return execErr
			}
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO sessions (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
				hashBearerToken(tok), u.ID, expStr, nowStr,
			); execErr != nil {
				return execErr
			}
			students[i] = seededStudent{user: u, token: tok}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed surge users: %v", err)
	}
	if _, _, err := st.AssignCounselorSchools(ctx, cnsID, []string{school.ID}); err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	h.friendKeepaliveInterval = 15 * time.Second
	h.cases.keepaliveInterval = 15 * time.Second
	srv := httptest.NewServer(h.Routes())

	transport := &http.Transport{
		MaxIdleConns:        160,
		MaxIdleConnsPerHost: 160,
		MaxConnsPerHost:     160,
		DisableCompression:  true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
	}

	var totalReqs atomic.Int64
	var err5xx atomic.Int64
	var lookup200 atomic.Int64
	var cns200Plain atomic.Int64
	var cns200Gzip atomic.Int64
	var cns304 atomic.Int64
	var sseFriendEvents atomic.Int64
	var firstErrMu sync.Mutex
	var firstErr error
	recordErr := func(format string, args ...any) {
		firstErrMu.Lock()
		if firstErr == nil {
			firstErr = fmt.Errorf(format, args...)
		}
		firstErrMu.Unlock()
	}

	doReq := func(method, path, token string, body []byte, extraHeaders map[string]string) (int, http.Header, []byte, error) {
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		req, reqErr := http.NewRequestWithContext(ctx, method, srv.URL+path, bodyReader)
		if reqErr != nil {
			return 0, nil, nil, reqErr
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, respErr := client.Do(req)
		totalReqs.Add(1)
		if respErr != nil {
			return 0, nil, nil, respErr
		}
		defer resp.Body.Close()
		raw, readErr := io.ReadAll(resp.Body)
		if resp.StatusCode >= 500 {
			err5xx.Add(1)
		}
		return resp.StatusCode, resp.Header, raw, readErr
	}

	sseCtx, sseCancel := context.WithCancel(context.Background())
	sseClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 32,
			DisableCompression:  true,
		},
	}
	var sseWG sync.WaitGroup
	openSSE := func(path, token string, onLine func(string)) {
		req, reqErr := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+path, nil)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, respErr := sseClient.Do(req)
		if respErr != nil {
			t.Fatalf("open SSE %s: %v", path, respErr)
		}
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			t.Fatalf("open SSE %s status=%d body=%s", path, resp.StatusCode, string(raw))
		}
		reader := bufio.NewReader(resp.Body)
		connectedLine, lineErr := reader.ReadString('\n')
		if lineErr != nil || !strings.HasPrefix(connectedLine, ": connected") {
			_ = resp.Body.Close()
			t.Fatalf("SSE %s initial line=%q err=%v", path, connectedLine, lineErr)
		}
		sseWG.Add(1)
		go func() {
			defer sseWG.Done()
			defer resp.Body.Close()
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if onLine != nil {
					onLine(line)
				}
			}
		}()
	}

	openSSE("/api/friends/events", hostToken, func(line string) {
		if strings.HasPrefix(line, "event: friendship_updated") {
			sseFriendEvents.Add(1)
		}
	})
	for i := 0; i < 8; i++ {
		openSSE("/api/friends/events", students[i].token, func(line string) {
			if strings.HasPrefix(line, "event: friendship_updated") {
				sseFriendEvents.Add(1)
			}
		})
	}
	openSSE("/api/counselor/events", cnsToken, nil)

	startTime := time.Now()
	pollStop := make(chan struct{})
	var pollWG sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		pollWG.Add(1)
		go func(id int) {
			defer pollWG.Done()
			var lastETag string
			for iter := 0; ; iter++ {
				select {
				case <-pollStop:
					return
				default:
				}
				switch iter % 3 {
				case 0:
					status, hdr, _, reqErr := doReq(http.MethodGet, "/api/counselor/cases", cnsToken, nil, nil)
					if reqErr != nil || status != http.StatusOK {
						recordErr("counselor plain poll worker=%d status=%d err=%v", id, status, reqErr)
						return
					}
					cns200Plain.Add(1)
					if tag := hdr.Get("ETag"); tag != "" {
						lastETag = tag
					}
				case 1:
					status, hdr, body, reqErr := doReq(http.MethodGet, "/api/counselor/cases", cnsToken, nil, map[string]string{
						"Accept-Encoding": "gzip",
					})
					if reqErr != nil || status != http.StatusOK {
						recordErr("counselor gzip poll worker=%d status=%d err=%v", id, status, reqErr)
						return
					}
					if hdr.Get("Content-Encoding") == "gzip" {
						gzR, gzErr := gzip.NewReader(bytes.NewReader(body))
						if gzErr != nil {
							recordErr("counselor gzip reader err=%v", gzErr)
							return
						}
						_, readErr := io.ReadAll(gzR)
						_ = gzR.Close()
						if readErr != nil {
							recordErr("counselor gunzip err=%v", readErr)
							return
						}
					}
					cns200Gzip.Add(1)
					if tag := hdr.Get("ETag"); tag != "" {
						lastETag = tag
					}
				default:
					if lastETag == "" {
						continue
					}
					status, _, _, reqErr := doReq(http.MethodGet, "/api/counselor/cases", cnsToken, nil, map[string]string{
						"If-None-Match":   lastETag,
						"Accept-Encoding": "gzip",
					})
					if reqErr != nil || (status != http.StatusNotModified && status != http.StatusOK) {
						recordErr("counselor 304 poll worker=%d status=%d err=%v", id, status, reqErr)
						return
					}
					if status == http.StatusNotModified {
						cns304.Add(1)
					}
				}
			}
		}(worker)
	}

	var surgeWG sync.WaitGroup
	for i := 0; i < studentCount; i++ {
		surgeWG.Add(1)
		go func(idx int) {
			defer surgeWG.Done()
			stu := students[idx]
			for wave := 0; wave < 3; wave++ {
				status, _, _, reqErr := doReq(http.MethodGet, "/api/friends/lookup?code="+hostUser.FriendCode, stu.token, nil, nil)
				if reqErr != nil || status != http.StatusOK {
					recordErr("student %d lookup wave %d status=%d err=%v", idx, wave, status, reqErr)
					return
				}
				lookup200.Add(1)
			}
			if idx < 30 {
				payload := []byte(fmt.Sprintf(`{"friend_code":%q}`, hostUser.FriendCode))
				status, _, raw, reqErr := doReq(http.MethodPost, "/api/friends/requests", stu.token, payload, nil)
				if reqErr != nil || (status != http.StatusCreated && status != http.StatusOK) {
					recordErr("student %d friend request to host status=%d body=%s err=%v", idx, status, string(raw), reqErr)
					return
				}
			} else {
				peerIdx := idx ^ 1
				payload := []byte(fmt.Sprintf(`{"friend_code":%q}`, students[peerIdx].user.FriendCode))
				status, _, raw, reqErr := doReq(http.MethodPost, "/api/friends/requests", stu.token, payload, nil)
				if reqErr != nil || (status != http.StatusCreated && status != http.StatusOK) {
					recordErr("student %d mutual friend request status=%d body=%s err=%v", idx, status, string(raw), reqErr)
					return
				}
			}
			if idx < 10 {
				caseBody := []byte(fmt.Sprintf(`{"category":"cyberbullying","description":"Surge case report %02d with realistic detail for counselor queue payload size"}`, idx))
				status, _, raw, reqErr := doReq(http.MethodPost, "/api/cases", stu.token, caseBody, nil)
				if reqErr != nil || status != http.StatusCreated {
					recordErr("student %d create case status=%d body=%s err=%v", idx, status, string(raw), reqErr)
					return
				}
				var created store.Case
				if unmarshalErr := json.Unmarshal(raw, &created); unmarshalErr != nil {
					recordErr("student %d unmarshal case: %v", idx, unmarshalErr)
					return
				}
				msgBody := []byte(`{"body":"Follow up note during surge"}`)
				msgStatus, _, msgRaw, msgErr := doReq(http.MethodPost, "/api/cases/"+created.ID+"/messages", stu.token, msgBody, nil)
				if msgErr != nil || msgStatus != http.StatusCreated {
					recordErr("student %d case message status=%d body=%s err=%v", idx, msgStatus, string(msgRaw), msgErr)
					return
				}
			}
		}(i)
	}
	surgeWG.Wait()

	status, hdr, rawFriends, reqErr := doReq(http.MethodGet, "/api/friends", hostToken, nil, nil)
	if reqErr != nil || status != http.StatusOK {
		t.Fatalf("host GET /api/friends status=%d err=%v body=%s", status, reqErr, string(rawFriends))
	}
	hostFriendsETag := hdr.Get("ETag")
	status304, _, _, reqErr := doReq(http.MethodGet, "/api/friends", hostToken, nil, map[string]string{
		"If-None-Match": hostFriendsETag,
	})
	if reqErr != nil || status304 != http.StatusNotModified {
		t.Fatalf("host GET /api/friends 304 status=%d err=%v", status304, reqErr)
	}
	var hostFriends friendsListResponse
	if err := json.Unmarshal(rawFriends, &hostFriends); err != nil {
		t.Fatal(err)
	}
	if len(hostFriends.Friends) != 30 {
		t.Fatalf("host pending friend requests=%d, want 30", len(hostFriends.Friends))
	}
	for _, entry := range hostFriends.Friends {
		accStatus, _, accRaw, accErr := doReq(http.MethodPost, "/api/friends/"+entry.FriendshipID+"/accept", hostToken, nil, nil)
		if accErr != nil || accStatus != http.StatusOK {
			t.Fatalf("host accept %s status=%d err=%v body=%s", entry.FriendshipID, accStatus, accErr, string(accRaw))
		}
	}

	for pair := 0; pair < 15; pair++ {
		idx := 30 + pair*2
		stCode, _, raw, err := doReq(http.MethodGet, "/api/friends", students[idx].token, nil, nil)
		if err != nil || stCode != http.StatusOK {
			t.Fatalf("pair %d GET /api/friends status=%d err=%v", pair, stCode, err)
		}
		var fl friendsListResponse
		if err := json.Unmarshal(raw, &fl); err != nil {
			t.Fatal(err)
		}
		if len(fl.Friends) != 1 || fl.Friends[0].Status != store.FriendshipStatusAccepted {
			t.Fatalf("pair %d expected auto-accepted friendship, got %+v", pair, fl.Friends)
		}
	}

	close(pollStop)
	pollWG.Wait()

	finalStatus, _, finalRaw, err := doReq(http.MethodGet, "/api/counselor/cases", cnsToken, nil, nil)
	if err != nil || finalStatus != http.StatusOK {
		t.Fatalf("final GET /api/counselor/cases status=%d err=%v", finalStatus, err)
	}
	var finalCases []store.Case
	if err := json.Unmarshal(finalRaw, &finalCases); err != nil {
		t.Fatal(err)
	}
	if len(finalCases) != 10 {
		t.Fatalf("final counselor cases=%d, want 10 (stale cache check)", len(finalCases))
	}

	elapsed := time.Since(startTime)
	reqPerSec := float64(totalReqs.Load()) / elapsed.Seconds()
	cacheBytes := h.responseCache.totalBytes()

	sseCancel()
	sseClient.CloseIdleConnections()
	sseWG.Wait()
	transport.CloseIdleConnections()
	srv.Close()
	h.Close()
	_ = st.Close()

	if firstErr != nil {
		t.Fatalf("surge worker failure: %v", firstErr)
	}
	if err5xx.Load() != 0 {
		t.Fatalf("expected 0 HTTP 5xx errors, got %d", err5xx.Load())
	}
	if lookup200.Load() != int64(studentCount*3) {
		t.Fatalf("lookup200=%d, want %d", lookup200.Load(), studentCount*3)
	}
	if sseFriendEvents.Load() == 0 {
		t.Fatalf("expected live SSE friendship_updated events, got 0")
	}
	if cns200Plain.Load() == 0 || cns200Gzip.Load() == 0 || cns304.Load() == 0 {
		t.Fatalf("counselor polls plain=%d gzip=%d 304=%d, want all > 0", cns200Plain.Load(), cns200Gzip.Load(), cns304.Load())
	}
	if cacheBytes > responseCacheMaxTotalBytes {
		t.Fatalf("responseCache bytes=%d exceeds cap %d", cacheBytes, responseCacheMaxTotalBytes)
	}

	var finalGoroutines int
	deadline := time.Now().Add(2 * time.Second)
	for {
		runtime.GC()
		finalGoroutines = runtime.NumGoroutine()
		if finalGoroutines <= baselineGoroutines+8 || time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finalGoroutines > baselineGoroutines+8 {
		t.Fatalf("goroutine leak detected: baseline=%d final=%d", baselineGoroutines, finalGoroutines)
	}

	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	const maxHeapBytes = 64 << 20
	if ms.HeapAlloc >= maxHeapBytes {
		t.Fatalf("HeapAlloc=%d bytes (>= 64 MiB)", ms.HeapAlloc)
	}

	t.Logf(
		"surge_ok total_reqs=%d elapsed=%s req_per_sec=%.1f sse_events=%d cns_plain=%d cns_gzip=%d cns_304=%d cache_bytes=%d heap_alloc_mib=%.2f goroutines=%d->%d",
		totalReqs.Load(),
		elapsed.Round(time.Millisecond),
		reqPerSec,
		sseFriendEvents.Load(),
		cns200Plain.Load(),
		cns200Gzip.Load(),
		cns304.Load(),
		cacheBytes,
		float64(ms.HeapAlloc)/(1024*1024),
		baselineGoroutines,
		finalGoroutines,
	)
}

func BenchmarkHTTPListCounselorCases304(b *testing.B) {
	routes, _, cnsToken := seedHTTPBenchHandler(b)
	warmReq := httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil)
	warmReq.Header.Set("Authorization", "Bearer "+cnsToken)
	warmRec := httptest.NewRecorder()
	routes.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm status = %d", warmRec.Code)
	}
	etag := warmRec.Header().Get("ETag")
	if etag == "" {
		b.Fatal("expected ETag from warm response")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil)
	req.Header.Set("Authorization", "Bearer "+cnsToken)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", etag)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotModified {
			b.Fatalf("status = %d, want 304", rec.Code)
		}
	}
}

func seedFriendsListBenchHandler(b *testing.B) (http.Handler, string) {
	b.Helper()
	st, err := store.New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Friends Bench", store.SchoolLevelTHPT, 0, 0, "FRLST001", 100, time.Time{})
	if err != nil {
		b.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "frlist.alice",
		Name:       "Alice",
		Password:   "pass1234",
	})
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		peer, _, regErr := st.RegisterStudent(ctx, store.RegisterStudentInput{
			InviteCode: invite.Code,
			Username:   "frlist.peer." + strconv.Itoa(i),
			Name:       "Peer " + strconv.Itoa(i),
			Password:   "pass1234",
		})
		if regErr != nil {
			b.Fatal(regErr)
		}
		mut, reqErr := st.SendFriendRequestWithMeta(ctx, alice, peer.FriendCode)
		if reqErr != nil {
			b.Fatal(reqErr)
		}
		if _, accErr := st.AcceptFriendRequestWithMeta(ctx, peer, mut.Entry.FriendshipID); accErr != nil {
			b.Fatal(accErr)
		}
	}

	h := New(st, nil)
	b.Cleanup(h.Close)
	return h.Routes(), aliceToken
}

func BenchmarkHTTPListFriendsWarm(b *testing.B) {
	routes, aliceToken := seedFriendsListBenchHandler(b)
	req := httptest.NewRequest(http.MethodGet, "/api/friends", nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)

	warmRec := httptest.NewRecorder()
	routes.ServeHTTP(warmRec, req)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm status = %d", warmRec.Code)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkHTTPListFriends304(b *testing.B) {
	routes, aliceToken := seedFriendsListBenchHandler(b)
	warmReq := httptest.NewRequest(http.MethodGet, "/api/friends", nil)
	warmReq.Header.Set("Authorization", "Bearer "+aliceToken)
	warmRec := httptest.NewRecorder()
	routes.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm status = %d", warmRec.Code)
	}
	etag := warmRec.Header().Get("ETag")
	if etag == "" {
		b.Fatal("expected ETag from warm friends response")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/friends", nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	req.Header.Set("If-None-Match", etag)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotModified {
			b.Fatalf("status = %d, want 304", rec.Code)
		}
	}
}

func TestHTTPResponseCacheScopedEntityIsolationAndClockEviction(t *testing.T) {
	cache := newHTTPResponseCache()
	makeEntry := func(ver responseCacheVersion, payload []byte) *cachedHTTPResponse {
		return &cachedHTTPResponse{
			version:      ver,
			rawJSON:      payload,
			rawLenHeader: contentLengthHeader(len(payload)),
			etag:         `W/"v"`,
			etagHeader:   []string{`W/"v"`}[:1:1],
			totalBytes:   int64(responseCacheEntryOverhead + len(payload) + 4),
		}
	}

	var keyA, keyB responseCacheKey
	for i := 0; i < 256; i++ {
		cand := responseCacheKey{route: cachedRouteStudentCases, actorID: fmt.Sprintf("stu_%d", i)}
		if responseCacheShardIndex(cand) == 0 {
			if keyA.actorID == "" {
				keyA = cand
			} else {
				keyB = cand
				break
			}
		}
	}
	if keyA.actorID == "" || keyB.actorID == "" {
		t.Fatal("failed to find two keys on shard 0")
	}

	verA := responseCacheVersion{v0: 1, v1: 5}
	verB := responseCacheVersion{v0: 1, v1: 1}
	cache.put(0, keyA, makeEntry(verA, []byte("{\"a\":1}\n")))
	cache.put(0, keyB, makeEntry(verB, []byte("{\"b\":1}\n")))

	shardIdx, bIdx, keyHash := responseCacheLocate(keyB)
	if got, ok := cache.getWithHash(shardIdx, bIdx, keyHash, keyB, verB, 0); !ok || got == nil {
		t.Fatalf("student B cache entry poisoned by student A higher scoped version")
	}

	chunk := bytes.Repeat([]byte("x"), 32*1024)
	hotKey := responseCacheKey{route: cachedRouteStudentCaseDetail, scopeID: "case_hot_clock"}
	hotShard := responseCacheShardIndex(hotKey)
	hotVer := responseCacheVersion{v0: 1, v1: 1}
	cache.put(hotShard, hotKey, makeEntry(hotVer, chunk))

	hsIdx, hbIdx, hHash := responseCacheLocate(hotKey)
	for i, coldCount := 0, 0; coldCount < 64; i++ {
		if _, ok := cache.getWithHash(hsIdx, hbIdx, hHash, hotKey, hotVer, 0); !ok {
			t.Fatalf("hot entry evicted prematurely at coldCount=%d", coldCount)
		}
		k := responseCacheKey{route: cachedRouteStudentCaseDetail, scopeID: fmt.Sprintf("case_cold_%d", i)}
		if responseCacheShardIndex(k) != hotShard {
			continue
		}
		cache.put(hotShard, k, makeEntry(hotVer, chunk))
		coldCount++
	}
	shard := &cache.shards[hotShard]
	shard.mu.RLock()
	entryCount := len(shard.entries)
	shard.mu.RUnlock()
	if entryCount >= 64 {
		t.Fatalf("expected clock eviction to bound entries below 64, got %d", entryCount)
	}
	if _, ok := cache.getWithHash(hsIdx, hbIdx, hHash, hotKey, hotVer, 0); !ok {
		t.Fatalf("expected frequently hit entry to survive second-chance clock eviction")
	}
}

type blockingResponseWriter struct {
	header       http.Header
	status       int
	body         bytes.Buffer
	writeStarted chan struct{}
	releaseWrite chan struct{}
	startedOnce  sync.Once
}

func newBlockingResponseWriter() *blockingResponseWriter {
	return &blockingResponseWriter{
		header:       make(http.Header),
		writeStarted: make(chan struct{}),
		releaseWrite: make(chan struct{}),
	}
}

func (b *blockingResponseWriter) Header() http.Header {
	return b.header
}

func (b *blockingResponseWriter) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *blockingResponseWriter) Write(payload []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	b.startedOnce.Do(func() {
		close(b.writeStarted)
	})
	<-b.releaseWrite
	return b.body.Write(payload)
}

func TestServeCachedRouteWakesFollowerBeforeLeaderWrite(t *testing.T) {
	h := New(nil, nil)
	t.Cleanup(h.Close)

	runWakeCase := func(name string, postOK bool) {
		t.Helper()
		key := responseCacheKey{route: cachedRouteCounselorCases, actorID: "sf_" + name}
		ver := responseCacheVersion{v0: 1, v1: 1}
		leaderWriter := newBlockingResponseWriter()
		leaderReq := httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil)
		followerRec := httptest.NewRecorder()
		followerReq := httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil)

		fetchEntered := make(chan struct{})
		releaseFetch := make(chan struct{})
		var fetchCalls atomic.Int32
		fetch := func(_ context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			fetchCalls.Add(1)
			close(fetchEntered)
			<-releaseFetch
			buf.WriteString(`{"status":"ok"}` + "\n")
			return ver, postOK, nil
		}

		leaderDone := make(chan struct{})
		go func() {
			defer close(leaderDone)
			h.serveCachedRoute(leaderWriter, leaderReq, key, ver, true, 0, fetch)
		}()

		<-fetchEntered
		followerDone := make(chan struct{})
		go func() {
			defer close(followerDone)
			h.serveCachedRoute(followerRec, followerReq, key, ver, true, 0, fetch)
		}()

		time.Sleep(20 * time.Millisecond)
		close(releaseFetch)

		select {
		case <-leaderWriter.writeStarted:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: leader never reached Write", name)
		}

		select {
		case <-followerDone:
		case <-time.After(2 * time.Second):
			close(leaderWriter.releaseWrite)
			t.Fatalf("%s: follower stayed blocked while leader HTTP write was stalled", name)
		}

		if followerRec.Code != http.StatusOK || followerRec.Body.String() != "{\"status\":\"ok\"}\n" {
			close(leaderWriter.releaseWrite)
			t.Fatalf("%s: follower response code=%d body=%q", name, followerRec.Code, followerRec.Body.String())
		}
		if fetchCalls.Load() != 1 {
			close(leaderWriter.releaseWrite)
			t.Fatalf("%s: expected 1 singleflight fetch, got %d", name, fetchCalls.Load())
		}

		close(leaderWriter.releaseWrite)
		<-leaderDone
		if leaderWriter.status != http.StatusOK || leaderWriter.body.String() != "{\"status\":\"ok\"}\n" {
			t.Fatalf("%s: leader response code=%d body=%q", name, leaderWriter.status, leaderWriter.body.String())
		}
	}

	runWakeCase("cached", true)
	runWakeCase("uncached", false)

	panicKey := responseCacheKey{route: cachedRouteCounselorCases, actorID: "sf_panic"}
	panicVer := responseCacheVersion{v0: 1, v1: 1}
	panicEntered := make(chan struct{})
	releasePanic := make(chan struct{})
	panicLeaderDone := make(chan struct{})
	go func() {
		defer close(panicLeaderDone)
		defer func() { _ = recover() }()
		h.serveCachedRoute(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil), panicKey, panicVer, true, 0, func(_ context.Context, _ *bytes.Buffer) (responseCacheVersion, bool, error) {
			close(panicEntered)
			<-releasePanic
			panic("simulated fetch panic")
		})
	}()

	<-panicEntered
	panicFollowerRec := httptest.NewRecorder()
	panicFollowerDone := make(chan struct{})
	go func() {
		defer close(panicFollowerDone)
		h.serveCachedRoute(panicFollowerRec, httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil), panicKey, panicVer, true, 0, func(_ context.Context, _ *bytes.Buffer) (responseCacheVersion, bool, error) {
			return panicVer, true, nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	close(releasePanic)

	select {
	case <-panicFollowerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("follower hung after leader panic")
	}
	<-panicLeaderDone
	if panicFollowerRec.Code != http.StatusInternalServerError {
		t.Fatalf("follower status after leader panic = %d, want 500", panicFollowerRec.Code)
	}
}

func TestResponseCacheLazyClockExpiryEvictionPriority(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	var nowCalls atomic.Int32

	makeEntry := func(ver responseCacheVersion, payload []byte, expiresAtNano int64) *cachedHTTPResponse {
		return &cachedHTTPResponse{
			version:       ver,
			expiresAtNano: expiresAtNano,
			rawJSON:       payload,
			rawLenHeader:  contentLengthHeader(len(payload)),
			etag:          `W/"v"`,
			etagHeader:    []string{`W/"v"`}[:1:1],
			totalBytes:    int64(responseCacheEntryOverhead + len(payload) + 5),
		}
	}

	nonTTLCache := newHTTPResponseCache()
	nonTTLCache.now = func() time.Time {
		nowCalls.Add(1)
		return now
	}
	chunk60K := bytes.Repeat([]byte("n"), 60*1024)
	ver := responseCacheVersion{v0: 1, v1: 1}
	for i, placed := 0, 0; placed < 20; i++ {
		cand := responseCacheKey{route: cachedRouteStudentCaseDetail, scopeID: fmt.Sprintf("non_ttl_%d", i)}
		if responseCacheShardIndex(cand) != 0 {
			continue
		}
		nonTTLCache.put(0, cand, makeEntry(ver, chunk60K, 0))
		placed++
	}
	if nowCalls.Load() != 0 {
		t.Fatalf("expected 0 clock calls during non-TTL eviction, got %d", nowCalls.Load())
	}

	ttlCache := newHTTPResponseCache()
	ttlCache.now = func() time.Time {
		nowCalls.Add(1)
		return now
	}
	var liveKeys []responseCacheKey
	for i := 0; len(liveKeys) < 14; i++ {
		cand := responseCacheKey{route: cachedRouteStudentCaseDetail, scopeID: fmt.Sprintf("live_hot_%d", i)}
		if responseCacheShardIndex(cand) == 0 {
			liveKeys = append(liveKeys, cand)
		}
	}
	var ttlKeys []responseCacheKey
	for i := 0; len(ttlKeys) < 2; i++ {
		cand := responseCacheKey{route: cachedRouteSchoolHeatmap, scopeID: fmt.Sprintf("ttl_exp_%d", i)}
		if responseCacheShardIndex(cand) == 0 {
			ttlKeys = append(ttlKeys, cand)
		}
	}
	var triggerKey responseCacheKey
	for i := 0; ; i++ {
		cand := responseCacheKey{route: cachedRouteStudentCaseDetail, scopeID: fmt.Sprintf("trigger_%d", i)}
		if responseCacheShardIndex(cand) == 0 {
			triggerKey = cand
			break
		}
	}

	for _, k := range liveKeys {
		ttlCache.put(0, k, makeEntry(ver, chunk60K, 0))
		sIdx, bIdx, hash := responseCacheLocate(k)
		if _, ok := ttlCache.getWithHash(sIdx, bIdx, hash, k, ver, 0); !ok {
			t.Fatalf("expected live key %+v hit", k)
		}
	}
	expiresAt := now.Add(analyticsCacheTTL).UnixNano()
	for _, k := range ttlKeys {
		ttlCache.putAt(0, k, makeEntry(ver, chunk60K, expiresAt), now.UnixNano())
		sIdx, bIdx, hash := responseCacheLocate(k)
		if _, ok := ttlCache.getWithHash(sIdx, bIdx, hash, k, ver, now.UnixNano()); !ok {
			t.Fatalf("expected ttl key %+v hit before expiry", k)
		}
	}

	now = now.Add(analyticsCacheTTL + time.Second)
	nowCalls.Store(0)
	chunk120K := bytes.Repeat([]byte("t"), 120*1024)
	ttlCache.put(0, triggerKey, makeEntry(ver, chunk120K, 0))

	if nowCalls.Load() != 1 {
		t.Fatalf("expected lazy clock to be fetched once during eviction, got %d", nowCalls.Load())
	}
	ttlCache.shards[0].mu.RLock()
	for _, k := range ttlKeys {
		if _, exists := ttlCache.shards[0].entries[k]; exists {
			ttlCache.shards[0].mu.RUnlock()
			t.Fatalf("expected expired TTL key %+v to be evicted on first pass", k)
		}
	}
	for _, k := range liveKeys {
		if _, exists := ttlCache.shards[0].entries[k]; !exists {
			ttlCache.shards[0].mu.RUnlock()
			t.Fatalf("expected live hot key %+v to survive ahead of expired TTL entries", k)
		}
	}
	ttlCache.shards[0].mu.RUnlock()

	h := New(nil, nil)
	t.Cleanup(h.Close)
	customNow := time.Date(2026, 12, 20, 12, 30, 0, 0, time.UTC)
	h.now = func() time.Time { return customNow }
	if got := h.responseCache.currentTimeNano(); got != customNow.UnixNano() {
		t.Fatalf("handler responseCache clock = %d, want %d", got, customNow.UnixNano())
	}
}

func TestAppendPayloadJSONLineParityAndSingleAlloc(t *testing.T) {
	cases := make([]store.Case, 30)
	for i := range cases {
		cases[i] = store.Case{
			ID:                fmt.Sprintf("cas_%04d", i),
			CaseCode:          fmt.Sprintf("KB-%04d", i),
			SchoolID:          "sch_001",
			ReporterAnonCode:  fmt.Sprintf("HS-%04d", i),
			IsWitness:         i%2 == 0,
			Category:          store.CategoryCyberbullying,
			ImminentDanger:    i%5 == 0,
			Repeated:          true,
			SleepOrSchoolFear: i%3 == 0,
			Lane:              store.LaneOrange,
			Status:            store.CaseStatusInProgress,
			AssignedTo:        "usr_cns_1",
			AssignedToName:    "Cô Hoa",
			EscalatedToSchool: i%4 == 0,
			Description:       fmt.Sprintf("Nội dung báo cáo <%d> & \"chi tiết\" dài hơn bình thường một chút", i),
			IncidentLocation:  "Hành lang tầng 2",
			OccurredAt:        "2026-12-18T08:00:00Z",
			SLADueAt:          "2026-12-18T12:00:00Z",
			CreatedAt:         "2026-12-18T08:05:00Z",
			UpdatedAt:         "2026-12-18T08:10:00Z",
		}
	}

	messages := make([]store.FriendMessage, 30)
	for i := range messages {
		messages[i] = store.FriendMessage{
			ID:           fmt.Sprintf("msg_%04d", i),
			FriendshipID: "fr_001",
			IsMine:       i%2 == 0,
			SenderName:   "Minh Anh",
			Body:         fmt.Sprintf("Tin nhắn số %d: hôm nay cậu ổn không?", i),
			CreatedAt:    "2026-12-18T08:00:00Z",
			Reactions: []store.FriendMessageReaction{
				{Emoji: "❤️", Count: 2, ReactedByMe: true},
			},
			ReplyTo: &store.FriendMessageReply{
				MessageID:  "msg_0000",
				SenderName: "Lan Chi",
				Body:       "Chào cậu",
			},
		}
	}
	friendMessagesResult := store.FriendMessagesResult{
		Friendship: store.FriendEntry{
			FriendshipID:    "fr_001",
			FriendCode:      "KB-1234-5678",
			DisplayName:     "Minh Anh",
			Status:          store.FriendshipStatusAccepted,
			LastMessageBody: "Tin nhắn mới nhất",
			LastMessageAt:   "2026-12-18T08:00:00Z",
			CreatedAt:       "2026-12-01T08:00:00Z",
			UpdatedAt:       "2026-12-18T08:00:00Z",
		},
		Messages: messages,
		HasMore:  true,
	}

	caseDetail := store.CaseDetail{
		Case: cases[0],
		Messages: []store.CaseMessage{
			{ID: "cm_1", CaseID: cases[0].ID, SenderRole: store.RoleStudent, Body: "Em cần hỗ trợ", CreatedAt: "2026-12-18T08:06:00Z"},
		},
		Attachments: []store.CaseAttachment{
			{ID: "att_1", CaseID: cases[0].ID, SHA256Hash: strings.Repeat("a", 64), MIMEType: "image/png", SensitiveUnder18: true, CreatedAt: "2026-12-18T08:07:00Z"},
		},
	}
	caseDetailMore := caseDetail
	caseDetailMore.HasMoreMessages = true

	var nilCases *[]store.Case
	var nilCase *store.Case
	payloads := []any{
		cases,
		&cases,
		friendMessagesResult,
		&friendMessagesResult,
		caseDetail,
		caseDetailMore,
		friendsListResponse{Friends: []store.FriendEntry{friendMessagesResult.Friendship}},
		checkinsListResponse{Checkins: []store.MoodCheckin{{ID: "chk_1", UserID: "usr_1", MoodLevel: 4, Note: "Ổn", CreatedAt: "2026-12-18T08:00:00Z"}}},
		assessmentsListResponse{Assessments: []store.WHO5Assessment{{ID: "who_1", UserID: "usr_1", Q1: 4, Q2: 4, Q3: 3, Q4: 4, Q5: 5, TotalScore: 80, CreatedAt: "2026-12-18T08:00:00Z"}}},
		store.SchoolHeatmap{SchoolID: "sch_001", Days: 14, MinReporters: 5, SufficientSample: true, DistinctReporters: 6, TotalCases: 9, ByCategory: []store.HeatmapBucket{{Key: store.CategoryCyberbullying, Count: 9}}},
		store.SchoolMoodSummary{SchoolID: "sch_001", Days: 14, MinStudents: 5, SufficientSample: true, UniqueStudents: 7, Daily: []store.DailyMoodStat{{Date: "2026-12-18", AvgMood: 4.25, CheckinCount: 7}}},
		[]store.School{{ID: "sch_001", Name: "THPT Demo", Level: store.SchoolLevelTHPT, SLAOrangeMins: 240, SLAYellowMins: 1440, CreatedAt: "2026-12-01T00:00:00Z"}},
		[]store.AdminManagedUser{{ID: "usr_1", Username: "cns1", Name: "Cô Hoa", Role: store.RoleCounselor, SchoolIDs: []string{"sch_001"}, Status: store.UserStatusActive, CreatedAt: "2026-12-01T00:00:00Z"}},
		[]store.InviteCode{{Code: "INV001", SchoolID: "sch_001", MaxUses: 50, UsedCount: 10, ExpiresAt: "2027-01-01T00:00:00Z", CreatedAt: "2026-12-01T00:00:00Z"}},
		statusResponse{Status: "ok"},
		passcodeValidResponse{Valid: true},
		deletedCaseResponse{Status: "deleted", CaseID: "cas_0001", CaseCode: "KB-0001"},
		nilCases,
		nilCase,
	}

	for idx, payload := range payloads {
		var fastBuf bytes.Buffer
		if !appendPayloadJSONLine(&fastBuf, payload) {
			t.Fatalf("payload[%d] (%T) rejected by appendPayloadJSONLine", idx, payload)
		}
		var stdBuf bytes.Buffer
		if err := jsonv2.MarshalWrite(&stdBuf, payload, jsonWriteOptsV1); err != nil {
			t.Fatalf("payload[%d] jsonv2 marshal error: %v", idx, err)
		}
		stdBuf.WriteByte('\n')
		if !bytes.Equal(fastBuf.Bytes(), stdBuf.Bytes()) {
			t.Fatalf("payload[%d] (%T) mismatch:\nfast=%s\nstd =%s", idx, payload, fastBuf.Bytes(), stdBuf.Bytes())
		}
	}

	var reusableBuf bytes.Buffer
	var casesPayload any = cases
	casesGrowBaseline := testing.AllocsPerRun(5, func() {
		reusableBuf = bytes.Buffer{}
		reusableBuf.Grow(estimatePayloadJSONBytes(casesPayload))
	})
	casesAllocs := testing.AllocsPerRun(5, func() {
		reusableBuf = bytes.Buffer{}
		if !appendPayloadJSONLine(&reusableBuf, casesPayload) {
			t.Fatal("appendPayloadJSONLine failed for cases")
		}
	})
	if casesAllocs > casesGrowBaseline {
		t.Fatalf("expected <= %.1f allocations (single pre-size grow) for large []store.Case write, got %.1f", casesGrowBaseline, casesAllocs)
	}
	casesReuseAllocs := testing.AllocsPerRun(5, func() {
		reusableBuf.Reset()
		if !appendPayloadJSONLine(&reusableBuf, casesPayload) {
			t.Fatal("appendPayloadJSONLine failed for reused cases buffer")
		}
	})
	if casesReuseAllocs != 0 {
		t.Fatalf("expected 0 allocations for reused []store.Case buffer, got %.1f", casesReuseAllocs)
	}

	var msgsPayload any = &friendMessagesResult
	msgsGrowBaseline := testing.AllocsPerRun(5, func() {
		reusableBuf = bytes.Buffer{}
		reusableBuf.Grow(estimatePayloadJSONBytes(msgsPayload))
	})
	msgsAllocs := testing.AllocsPerRun(5, func() {
		reusableBuf = bytes.Buffer{}
		if !appendPayloadJSONLine(&reusableBuf, msgsPayload) {
			t.Fatal("appendPayloadJSONLine failed for friendMessagesResult")
		}
	})
	if msgsAllocs > msgsGrowBaseline {
		t.Fatalf("expected <= %.1f allocations (single pre-size grow) for large FriendMessagesResult write, got %.1f", msgsGrowBaseline, msgsAllocs)
	}
	msgsReuseAllocs := testing.AllocsPerRun(5, func() {
		reusableBuf.Reset()
		if !appendPayloadJSONLine(&reusableBuf, msgsPayload) {
			t.Fatal("appendPayloadJSONLine failed for reused friendMessagesResult buffer")
		}
	})
	if msgsReuseAllocs != 0 {
		t.Fatalf("expected 0 allocations for reused FriendMessagesResult buffer, got %.1f", msgsReuseAllocs)
	}

	var unsupportedBuf bytes.Buffer
	if appendPayloadJSONLine(&unsupportedBuf, map[string]int{"count": 1}) {
		t.Fatal("expected unsupported map payload to return false")
	}
	if unsupportedBuf.Len() != 0 || unsupportedBuf.Cap() != 0 {
		t.Fatalf("expected unsupported payload not to grow buffer, got len=%d cap=%d", unsupportedBuf.Len(), unsupportedBuf.Cap())
	}
}
