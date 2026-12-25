package api

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"keben/internal/ai"
	"keben/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

type panickingMultipartReader struct {
	prefix  []byte
	offset  int
	panicks bool
}

func (r *panickingMultipartReader) Read(p []byte) (int, error) {
	if r.offset < len(r.prefix) {
		n := copy(p, r.prefix[r.offset:])
		r.offset += n
		return n, nil
	}
	if !r.panicks {
		r.panicks = true
		panic("simulated multipart stream panic")
	}
	return 0, io.EOF
}

func (r *panickingMultipartReader) Close() error {
	return nil
}

func newWave3TestStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatalf("store.New(%s) error = %v", dataDir, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, dataDir
}

func TestWave3CrisisCeilingNotBurnedByRejectedTraffic(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_ceil")
	seedRouteUserWithToken(t, st, "stu_w3_ceil", "stu_w3_ceil", store.RoleStudent, "sch_w3_ceil", "", "tok_w3_ceil")

	h := New(st, nil)
	t.Cleanup(h.Close)

	now := time.Now()
	var nowMu sync.Mutex
	h.now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}

	mock := &routeMockGemini{reply: "Mình đang lắng nghe bạn."}
	proxy := ai.NewProxy(mock, ai.WithUpstreamBulkhead(2, 50*time.Millisecond))
	wh := newWellnessHandler(st, nil, proxy)
	mux := http.NewServeMux()
	wh.registerRoutes(mux, h)
	h.cases.registerRoutes(mux, h)

	seedCrossTurnReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"session_id":"sess_w3_ct","message":"Em đang đứng trên sân thượng trường"}`))
	seedCrossTurnReq.RemoteAddr = "198.51.100.10:50001"
	seedCrossTurnReq.Header.Set("Authorization", "Bearer tok_w3_ceil")
	seedCrossTurnReq.Header.Set("Content-Type", "application/json")
	seedCrossTurnRec := httptest.NewRecorder()
	mux.ServeHTTP(seedCrossTurnRec, seedCrossTurnReq)
	if seedCrossTurnRec.Code != http.StatusOK {
		t.Fatalf("seed cross-turn status = %d, want 200 body=%s", seedCrossTurnRec.Code, seedCrossTurnRec.Body.String())
	}

	for i := 0; i < aiTurnRedUserAttemptsPerMinute+10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"message":"Tin nhắn lặp lại bình thường"}`))
		req.RemoteAddr = "198.51.100.10:50001"
		req.Header.Set("Authorization", "Bearer tok_w3_ceil")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if i > 0 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("spam duplicate ai turn %d status = %d, want 429", i, rec.Code)
		}
	}

	directRedReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"message":"Em muốn tự tử ngay bây giờ"}`))
	directRedReq.RemoteAddr = "198.51.100.10:50001"
	directRedReq.Header.Set("Authorization", "Bearer tok_w3_ceil")
	directRedReq.Header.Set("Content-Type", "application/json")
	directRedRec := httptest.NewRecorder()
	mux.ServeHTTP(directRedRec, directRedReq)
	if directRedRec.Code != http.StatusOK {
		t.Fatalf("direct red AI turn after rejected spam status = %d, want 200 body=%s", directRedRec.Code, directRedRec.Body.String())
	}

	crossTurnRedReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"session_id":"sess_w3_ct","message":"Em muốn nhảy xuống"}`))
	crossTurnRedReq.RemoteAddr = "198.51.100.10:50001"
	crossTurnRedReq.Header.Set("Authorization", "Bearer tok_w3_ceil")
	crossTurnRedReq.Header.Set("Content-Type", "application/json")
	crossTurnRedRec := httptest.NewRecorder()
	mux.ServeHTTP(crossTurnRedRec, crossTurnRedReq)
	if crossTurnRedRec.Code != http.StatusOK {
		t.Fatalf("cross-turn red AI turn after rejected spam status = %d, want 200 body=%s", crossTurnRedRec.Code, crossTurnRedRec.Body.String())
	}

	student, err := st.AuthenticateToken(context.Background(), "tok_w3_ceil")
	if err != nil {
		t.Fatalf("AuthenticateToken() error = %v", err)
	}
	createdCase, err := st.CreateCase(context.Background(), student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Bạn trong lớp trêu chọc em",
	})
	if err != nil {
		t.Fatalf("CreateCase() error = %v", err)
	}

	for i := 0; i < caseMessageCrisisUserAttemptsPerMinute+10; i++ {
		msgReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/messages", strings.NewReader(`{"body":"Tin nhắn thử lặp"}`))
		msgReq.RemoteAddr = "198.51.100.10:50001"
		msgReq.Header.Set("Authorization", "Bearer tok_w3_ceil")
		msgReq.Header.Set("Content-Type", "application/json")
		msgRec := httptest.NewRecorder()
		mux.ServeHTTP(msgRec, msgReq)
		if i > 0 && msgRec.Code != http.StatusTooManyRequests {
			t.Fatalf("spam duplicate case message %d status = %d, want 429", i, msgRec.Code)
		}
	}

	redCaseMsgReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/messages", strings.NewReader(`{"body":"Em muốn tự tử ngay lúc này"}`))
	redCaseMsgReq.RemoteAddr = "198.51.100.10:50001"
	redCaseMsgReq.Header.Set("Authorization", "Bearer tok_w3_ceil")
	redCaseMsgReq.Header.Set("Content-Type", "application/json")
	redCaseMsgRec := httptest.NewRecorder()
	mux.ServeHTTP(redCaseMsgRec, redCaseMsgReq)
	if redCaseMsgRec.Code != http.StatusCreated {
		t.Fatalf("red case message after rejected spam status = %d, want 201 body=%s", redCaseMsgRec.Code, redCaseMsgRec.Body.String())
	}
	detail, err := st.GetStudentCaseDetail(context.Background(), student.ID, createdCase.ID)
	if err != nil {
		t.Fatalf("GetStudentCaseDetail() error = %v", err)
	}
	if detail.Case.Lane != store.LaneRed {
		t.Fatalf("case lane = %q, want %q", detail.Case.Lane, store.LaneRed)
	}
}

func TestWave3SensitiveUnder18AttachmentNonAllowlistedMIMESucceedsAndEscalates(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_att")
	seedRouteUserWithToken(t, st, "stu_w3_att", "stu_w3_att", store.RoleStudent, "sch_w3_att", "", "tok_w3_att")

	h := New(st, nil)
	t.Cleanup(h.Close)
	router := h.Routes()

	student, err := st.AuthenticateToken(context.Background(), "tok_w3_att")
	if err != nil {
		t.Fatalf("AuthenticateToken() error = %v", err)
	}
	caseMP, err := st.CreateCase(context.Background(), student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Người lạ đe dọa em trên mạng",
	})
	if err != nil {
		t.Fatalf("CreateCase(mp) error = %v", err)
	}

	rawAvif := append([]byte{0x00, 0x00, 0x00, 0x1c, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'}, bytes.Repeat([]byte("A"), 256)...)
	expectedHash := sha256.Sum256(rawAvif)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("sensitive_under_18", "true"); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("mime_type", "image/avif"); err != nil {
		t.Fatal(err)
	}
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="file"; filename="clip.avif"`)
	partHeader.Set("Content-Type", "image/avif")
	fw, err := mw.CreatePart(partHeader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(rawAvif); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/cases/"+caseMP.ID+"/attachments", &body)
	req.Header.Set("Authorization", "Bearer tok_w3_att")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sensitive multipart non-allowlisted MIME status = %d, want 201 body=%s", rec.Code, rec.Body.String())
	}
	var attResp store.CaseAttachment
	if err := json.NewDecoder(rec.Body).Decode(&attResp); err != nil {
		t.Fatalf("decode attachment error = %v", err)
	}
	if !attResp.SensitiveUnder18 || attResp.FilePath != "" {
		t.Fatalf("expected metadata-only sensitive attachment, got %+v", attResp)
	}
	if attResp.SHA256Hash != hex.EncodeToString(expectedHash[:]) {
		t.Fatalf("sha256 = %q, want %q", attResp.SHA256Hash, hex.EncodeToString(expectedHash[:]))
	}
	detailMP, err := st.GetStudentCaseDetail(context.Background(), student.ID, caseMP.ID)
	if err != nil {
		t.Fatalf("GetStudentCaseDetail(mp) error = %v", err)
	}
	if detailMP.Case.Lane != store.LaneRed {
		t.Fatalf("case lane after sensitive multipart = %q, want red", detailMP.Case.Lane)
	}

	caseJSON, err := st.CreateCase(context.Background(), student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Người lạ nhắn tin ép buộc em",
	})
	if err != nil {
		t.Fatalf("CreateCase(json) error = %v", err)
	}
	jsonHash := strings.Repeat("a", 64)
	jsonReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+caseJSON.ID+"/attachments", strings.NewReader(fmt.Sprintf(`{"mime_type":"video/x-matroska","sha256_hash":"%s","sensitive_under_18":true}`, jsonHash)))
	jsonReq.Header.Set("Authorization", "Bearer tok_w3_att")
	jsonReq.Header.Set("Content-Type", "application/json")
	jsonRec := httptest.NewRecorder()
	router.ServeHTTP(jsonRec, jsonReq)
	if jsonRec.Code != http.StatusCreated {
		t.Fatalf("sensitive JSON non-allowlisted MIME status = %d, want 201 body=%s", jsonRec.Code, jsonRec.Body.String())
	}
	detailJSON, err := st.GetStudentCaseDetail(context.Background(), student.ID, caseJSON.ID)
	if err != nil {
		t.Fatalf("GetStudentCaseDetail(json) error = %v", err)
	}
	if detailJSON.Case.Lane != store.LaneRed {
		t.Fatalf("case lane after sensitive JSON = %q, want red", detailJSON.Case.Lane)
	}

	caseNonSens, err := st.CreateCase(context.Background(), student, store.CreateCaseInput{
		Category:    store.CategoryOther,
		Description: "Em bị áp lực bài tập",
	})
	if err != nil {
		t.Fatalf("CreateCase(nonSens) error = %v", err)
	}
	var badBody bytes.Buffer
	badMW := multipart.NewWriter(&badBody)
	_ = badMW.WriteField("sensitive_under_18", "false")
	_ = badMW.WriteField("mime_type", "image/avif")
	badPart, _ := badMW.CreatePart(partHeader)
	_, _ = badPart.Write(rawAvif)
	_ = badMW.Close()
	badReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+caseNonSens.ID+"/attachments", &badBody)
	badReq.Header.Set("Authorization", "Bearer tok_w3_att")
	badReq.Header.Set("Content-Type", badMW.FormDataContentType())
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("non-sensitive non-allowlisted MIME status = %d, want 400 body=%s", badRec.Code, badRec.Body.String())
	}
}

func TestWave3AnalyticsCacheKeyNormalizationAndRetryAfter(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_cache")
	seedRouteUserWithToken(t, st, "staff_w3_cache", "staff_w3_cache", store.RoleSchoolStaff, "sch_w3_cache", "", "tok_staff_w3")
	seedRouteUserWithToken(t, st, "stu_w3_retry", "stu_w3_retry", store.RoleStudent, "sch_w3_cache", "", "tok_stu_w3_retry")

	h := New(st, nil)
	t.Cleanup(h.Close)
	router := h.Routes()

	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	h.now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	h.responseCache.now = h.now

	countCacheEntries := func(route cachedRoute) int {
		total := 0
		for i := range h.responseCache.shards {
			shard := &h.responseCache.shards[i]
			shard.mu.Lock()
			for key := range shard.entries {
				if key.route == route {
					total++
				}
			}
			shard.mu.Unlock()
		}
		return total
	}

	for _, path := range []string{"/api/school/mood-summary", "/api/school/mood-summary?days=14", "/api/school/mood-summary?days=10"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer tok_staff_w3")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200 body=%s", path, rec.Code, rec.Body.String())
		}
	}
	if got := countCacheEntries(cachedRouteSchoolMoodSummary); got != 1 {
		t.Fatalf("mood-summary normalized cache entries = %d, want 1", got)
	}

	for _, path := range []string{
		"/api/school/heatmap?days=10",
		"/api/school/heatmap?days=14",
		"/api/school/heatmap?days=365",
		"/api/school/heatmap?days=999",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer tok_staff_w3")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200 body=%s", path, rec.Code, rec.Body.String())
		}
	}
	if got := countCacheEntries(cachedRouteSchoolHeatmap); got != 2 {
		t.Fatalf("heatmap normalized cache entries = %d, want 2", got)
	}

	for i := 0; i < checkinUserAttemptsPerMinute; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/checkins", strings.NewReader(`{"mood_level":4}`))
		req.Header.Set("Authorization", "Bearer tok_stu_w3_retry")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("checkin %d status = %d, want 201 body=%s", i, rec.Code, rec.Body.String())
		}
	}
	nowMu.Lock()
	now = now.Add(35 * time.Second)
	nowMu.Unlock()

	overCheckin := httptest.NewRequest(http.MethodPost, "/api/checkins", strings.NewReader(`{"mood_level":4}`))
	overCheckin.Header.Set("Authorization", "Bearer tok_stu_w3_retry")
	overCheckin.Header.Set("Content-Type", "application/json")
	overCheckinRec := httptest.NewRecorder()
	router.ServeHTTP(overCheckinRec, overCheckin)
	if overCheckinRec.Code != http.StatusTooManyRequests {
		t.Fatalf("over checkin status = %d, want 429", overCheckinRec.Code)
	}
	retryVal, err := strconv.Atoi(overCheckinRec.Header().Get("Retry-After"))
	if err != nil || retryVal <= 0 || retryVal >= 60 {
		t.Fatalf("checkin Retry-After = %q, want remaining window < 60", overCheckinRec.Header().Get("Retry-After"))
	}
}

func TestWave3BackgroundWorkersRecoverFromPanicAndBoundShutdown(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_panic")
	seedRouteUserWithToken(t, st, "stu_w3_panic", "stu_w3_panic", store.RoleStudent, "sch_w3_panic", "", "tok_stu_w3_panic")

	var alertCalls atomic.Int32
	deliveredCh := make(chan struct{}, 2)
	ch := newCaseHandler(st, nil, "http://127.0.0.1:18080/hook")
	ch.redAlert.SetRetryDelays([]time.Duration{})
	ch.redAlert.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if alertCalls.Add(1) == 1 {
				panic("simulated webhook transport panic")
			}
			deliveredCh <- struct{}{}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("ok")),
			}, nil
		}),
	})
	t.Cleanup(ch.closeAlerts)

	ch.dispatchRedAlert(store.Case{ID: "cas_1", CaseCode: "KB-PANIC-1", SchoolID: "sch_w3_panic", Lane: store.LaneRed})
	ch.dispatchRedAlert(store.Case{ID: "cas_2", CaseCode: "KB-PANIC-2", SchoolID: "sch_w3_panic", Lane: store.LaneRed})

	select {
	case <-deliveredCh:
	case <-time.After(3 * time.Second):
		t.Fatal("red alert worker did not recover from panic to deliver subsequent alert")
	}

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(
		context.Background(),
		"stu_w3_panic",
		"http://127.0.0.1:18081/push/sub-panic",
		base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(authSecret),
		"test-agent",
	); err != nil {
		t.Fatalf("UpsertWebPushSubscription() error = %v", err)
	}

	var pushCalls atomic.Int32
	pushDeliveredCh := make(chan struct{}, 2)
	push := newWebPushDispatcher(st, nil)
	push.setHTTPClientForTest(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if pushCalls.Add(1) == 1 {
				panic("simulated webpush transport panic")
			}
			pushDeliveredCh <- struct{}{}
			return &http.Response{
				StatusCode: http.StatusCreated,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}),
	}, true)
	t.Cleanup(push.Close)

	push.enqueue(webPushJob{
		userIDs: []string{"stu_w3_panic"},
		payload: WebPushPayload{Type: "test", Title: "T1", Body: "B1"},
	})
	push.enqueue(webPushJob{
		userIDs: []string{"stu_w3_panic"},
		payload: WebPushPayload{Type: "test", Title: "T2", Body: "B2"},
	})

	select {
	case <-pushDeliveredCh:
	case <-time.After(3 * time.Second):
		t.Fatal("webpush worker did not recover from panic to deliver subsequent job")
	}
}

func TestWave3SSEDetectsCLIDisableAndSchoolUnassignOnLiveFrame(t *testing.T) {
	t.Parallel()
	st, dataDir := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_sse")
	seedRouteSchool(t, st, "sch_w3_sse_other")
	seedRouteUserWithToken(t, st, "stu_w3_sse", "stu_w3_sse", store.RoleStudent, "sch_w3_sse", "", "tok_stu_w3_sse")
	seedRouteUserWithToken(t, st, "cou_w3_sse", "cou_w3_sse", store.RoleCounselor, "sch_w3_sse", "", "tok_cou_w3_sse")
	if _, _, err := st.AssignCounselorSchools(context.Background(), "cou_w3_sse", []string{"sch_w3_sse"}); err != nil {
		t.Fatalf("AssignCounselorSchools() error = %v", err)
	}

	h := New(st, nil)
	h.friendKeepaliveInterval = 10 * time.Minute
	h.cases.keepaliveInterval = 10 * time.Minute
	t.Cleanup(h.Close)

	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	cliStore, err := store.NewForCLI(dataDir)
	if err != nil {
		t.Fatalf("store.NewForCLI() error = %v", err)
	}
	t.Cleanup(func() { _ = cliStore.Close() })

	friendCtx, friendCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer friendCancel()
	friendReq, err := http.NewRequestWithContext(friendCtx, http.MethodGet, srv.URL+"/api/friends/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	friendReq.Header.Set("Authorization", "Bearer tok_stu_w3_sse")
	friendResp, err := srv.Client().Do(friendReq)
	if err != nil {
		t.Fatalf("open friend SSE error = %v", err)
	}
	defer friendResp.Body.Close()
	if friendResp.StatusCode != http.StatusOK {
		t.Fatalf("friend SSE status = %d, want 200", friendResp.StatusCode)
	}

	buf := make([]byte, 512)
	n, err := friendResp.Body.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), ": connected") {
		t.Fatalf("expected connected frame on friend SSE, got n=%d err=%v body=%q", n, err, string(buf[:n]))
	}

	if _, err := cliStore.SetUserDisabled(context.Background(), "stu_w3_sse", true); err != nil {
		t.Fatalf("CLI disable student error = %v", err)
	}

	h.friendsHub.PublishToUsers([]string{"stu_w3_sse"}, "message", map[string]string{
		"thread_id": "thr_after_disable",
	})

	remainingFriend, readErr := io.ReadAll(friendResp.Body)
	if readErr != nil {
		t.Fatalf("reading friend SSE close error = %v", readErr)
	}
	if strings.Contains(string(remainingFriend), "thr_after_disable") {
		t.Fatalf("revoked friend SSE delivered post-disable event: %q", string(remainingFriend))
	}

	caseCtx, caseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer caseCancel()
	caseReq, err := http.NewRequestWithContext(caseCtx, http.MethodGet, srv.URL+"/api/counselor/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	caseReq.Header.Set("Authorization", "Bearer tok_cou_w3_sse")
	caseResp, err := srv.Client().Do(caseReq)
	if err != nil {
		t.Fatalf("open counselor SSE error = %v", err)
	}
	defer caseResp.Body.Close()
	if caseResp.StatusCode != http.StatusOK {
		t.Fatalf("counselor SSE status = %d, want 200", caseResp.StatusCode)
	}

	n, err = caseResp.Body.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), ": connected") {
		t.Fatalf("expected connected frame on counselor SSE, got n=%d err=%v body=%q", n, err, string(buf[:n]))
	}

	if _, _, err := cliStore.AssignCounselorSchools(context.Background(), "cou_w3_sse", []string{"sch_w3_sse_other"}); err != nil {
		t.Fatalf("CLI reassign counselor error = %v", err)
	}

	h.cases.publishCaseEvent(store.Case{SchoolID: "sch_w3_sse"}, CaseEvent{
		Type:      "case_created",
		CaseID:    "cas_after_unassign",
		CaseCode:  "KB-UNASSIGN",
		SchoolID:  "sch_w3_sse",
		Lane:      store.LaneYellow,
		CreatedAt: store.FormatTime(time.Now().UTC()),
	})

	remainingCase, readErr := io.ReadAll(caseResp.Body)
	if readErr != nil {
		t.Fatalf("reading counselor SSE close error = %v", readErr)
	}
	if strings.Contains(string(remainingCase), "cas_after_unassign") {
		t.Fatalf("unassigned counselor SSE delivered post-unassign event: %q", string(remainingCase))
	}
}

func TestWave3RateLimiterHotPromotionAndSocialShardIsolation(t *testing.T) {
	t.Parallel()
	if got := hotPromotionThreshold(10); got != 8 {
		t.Fatalf("hotPromotionThreshold(10) = %d, want 8", got)
	}
	if got := hotPromotionThreshold(20); got != 15 {
		t.Fatalf("hotPromotionThreshold(20) = %d, want 15", got)
	}
	if got := hotPromotionThreshold(100); got != 75 {
		t.Fatalf("hotPromotionThreshold(100) = %d, want 75", got)
	}
	if got := hotPromotionThreshold(300); got != 225 {
		t.Fatalf("hotPromotionThreshold(300) = %d, want 225", got)
	}

	st, _ := newWave3TestStore(t)
	h := New(st, nil)
	t.Cleanup(h.Close)

	for i := 0; i < 2000; i++ {
		uid := fmt.Sprintf("typing_user_%d", i)
		for attempt := 0; attempt < 5; attempt++ {
			allowed, _ := h.allowAttempt(rateKey{scope: rateScopeFriendTypingUser, key: uid}, friendTypingUserAttemptsPerMinute)
			if !allowed {
				t.Fatalf("typing user %d attempt %d unexpectedly blocked", i, attempt)
			}
		}
	}

	for i := 0; i < 128; i++ {
		uid := fmt.Sprintf("crisis_user_%d", i)
		if allowed, _ := h.allowAttempt(rateKey{scope: rateScopeCaseCreateUser, key: uid}, caseCreateUserAttemptsPerMinute); !allowed {
			t.Fatalf("case create user %d blocked by social typing traffic", i)
		}
		if allowed, _ := h.allowAttempt(rateKey{scope: rateScopeAITurnUser, key: uid}, aiTurnUserAttemptsPerMinute); !allowed {
			t.Fatalf("ai turn user %d blocked by social typing traffic", i)
		}
	}

	now := time.Now()
	for i := 0; i < 2000; i++ {
		fakeUser := fmt.Sprintf("nonexistent_flood_%d", i)
		for attempt := 0; attempt < 5; attempt++ {
			_, _ = h.accountLoginRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginAccountGlobal, key: fakeUser}, 10, time.Minute)
		}
	}
	for i := 0; i < 64; i++ {
		legitUser := fmt.Sprintf("legit_student_%d", i)
		if allowed, _ := h.accountLoginRateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeLoginAccountGlobal, key: legitUser}, 10, time.Minute); !allowed {
			t.Fatalf("legit user %q fail-closed on account login shard after sub-threshold flood", legitUser)
		}
	}
}

func TestWave3SharedNATInvalidAuthAllowsValidSessionAfterLoginAndCacheEviction(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	ctx := context.Background()
	_, inv, err := st.CreateSchool(ctx, "NAT School", store.SchoolLevelTHCS, 0, 0, "NATSCH01", 20, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	stu1, tok1, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "nat.stu1",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent(1) error = %v", err)
	}
	stu2, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "nat.stu2",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent(2) error = %v", err)
	}
	stu3, tok3, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "nat.stu3",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent(3) error = %v", err)
	}

	h := New(st, nil)
	h.invalidAuthIPLimit = 4
	t.Cleanup(h.Close)
	router := h.Routes()

	natAddr := "198.51.100.44:54321"
	warmReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	warmReq.RemoteAddr = natAddr
	warmReq.Header.Set("Authorization", "Bearer "+tok1)
	warmRec := httptest.NewRecorder()
	router.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		t.Fatalf("warm stu1 /api/me status = %d, want 200", warmRec.Code)
	}

	for i := 0; i < 6; i++ {
		badReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		badReq.RemoteAddr = natAddr
		badReq.Header.Set("Authorization", fmt.Sprintf("Bearer invalid-token-%d", i))
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, badReq)
	}

	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"nat.stu2","password":"secret123"}`))
	loginReq.RemoteAddr = natAddr
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("stu2 login behind tripped NAT status = %d, want 200 body=%s", loginRec.Code, loginRec.Body.String())
	}
	var loginPayload struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(loginRec.Body).Decode(&loginPayload); err != nil {
		t.Fatal(err)
	}
	tok2 := loginPayload.Token
	if tok2 == "" {
		t.Fatal("stu2 login returned empty token")
	}

	me2Req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	me2Req.RemoteAddr = natAddr
	me2Req.Header.Set("Authorization", "Bearer "+tok2)
	me2Rec := httptest.NewRecorder()
	router.ServeHTTP(me2Rec, me2Req)
	if me2Rec.Code != http.StatusOK {
		t.Fatalf("freshly logged-in stu2 /api/me behind tripped NAT status = %d, want 200", me2Rec.Code)
	}

	if _, err := st.SetUserDisabled(ctx, stu3.ID, true); err != nil {
		t.Fatalf("disable stu3 error = %v", err)
	}

	for _, tc := range []struct {
		name  string
		token string
		id    string
	}{
		{name: "stu1", token: tok1, id: stu1.ID},
		{name: "stu2", token: tok2, id: stu2.ID},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = natAddr
		req.Header.Set("Authorization", "Bearer "+tc.token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s /api/me after authGen bump behind tripped NAT status = %d, want 200", tc.name, rec.Code)
		}
		caseReq := httptest.NewRequest(http.MethodPost, "/api/cases", strings.NewReader(`{"category":"cyberbullying","description":"Báo cáo khẩn từ trường học"}`))
		caseReq.RemoteAddr = natAddr
		caseReq.Header.Set("Authorization", "Bearer "+tc.token)
		caseReq.Header.Set("Content-Type", "application/json")
		caseRec := httptest.NewRecorder()
		router.ServeHTTP(caseRec, caseReq)
		if caseRec.Code != http.StatusCreated {
			t.Fatalf("%s POST /api/cases after authGen bump behind tripped NAT status = %d, want 201 body=%s", tc.name, caseRec.Code, caseRec.Body.String())
		}
	}

	disabledReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	disabledReq.RemoteAddr = natAddr
	disabledReq.Header.Set("Authorization", "Bearer "+tok3)
	disabledRec := httptest.NewRecorder()
	router.ServeHTTP(disabledRec, disabledReq)
	if disabledRec.Code != http.StatusUnauthorized && disabledRec.Code != http.StatusTooManyRequests {
		t.Fatalf("disabled stu3 status = %d, want 401 or 429", disabledRec.Code)
	}

	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.RemoteAddr = natAddr
	logoutReq.Header.Set("Authorization", "Bearer "+tok2)
	logoutRec := httptest.NewRecorder()
	router.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("stu2 logout status = %d, want 200", logoutRec.Code)
	}
	if h.isKnownValidToken(tok2) {
		t.Fatal("logged-out token remained in knownValidTokenShards")
	}
}

func TestWave3ResponseCacheGzipBudgetAndUncacheableLargePayload(t *testing.T) {
	t.Parallel()
	cache := newHTTPResponseCache()

	rawPayload := make([]byte, 220<<10)
	if _, err := io.ReadFull(rand.Reader, rawPayload); err != nil {
		t.Fatal(err)
	}
	encoded := make([]byte, 0, 220<<10)
	encoded = append(encoded, `{"blob":"`...)
	hexPart := hex.EncodeToString(rawPayload[:105<<10])
	encoded = append(encoded, hexPart...)
	encoded = append(encoded, "\"}\n"...)
	if len(encoded) > responseCacheMaxEntryBytes {
		t.Fatalf("test raw payload %d exceeds responseCacheMaxEntryBytes", len(encoded))
	}

	key := responseCacheKey{route: cachedRouteCounselorCases, role: store.RoleCounselor, actorID: "cou_gzip"}
	ver := responseCacheVersion{v0: 1, v1: 1}
	shardIdx, _, _ := responseCacheLocate(key)
	etag := computeWeakETag(encoded)
	entry := &cachedHTTPResponse{
		version:      ver,
		rawJSON:      encoded,
		rawLenHeader: contentLengthHeader(len(encoded)),
		etag:         etag,
		etagHeader:   []string{etag}[:1:1],
		totalBytes:   int64(len(encoded)) + responseCacheEntryOverhead,
	}
	cache.put(shardIdx, key, entry)

	gz1 := cache.ensureGzipped(shardIdx, key, entry)
	if gz1 == nil || len(gz1.data) == 0 {
		t.Fatal("expected first ensureGzipped to produce gzipped payload")
	}
	if len(entry.rawJSON)+len(gz1.data) <= responseCacheMaxEntryBytes {
		t.Fatalf("test invariant failed: raw(%d)+gz(%d) should exceed 256KB", len(entry.rawJSON), len(gz1.data))
	}
	if entry.gzipped.Load() == nil {
		t.Fatal("ensureGzipped did not cache gzipped payload when raw+gz > 256KB and gz <= 256KB")
	}
	gz2 := cache.ensureGzipped(shardIdx, key, entry)
	if gz2 != gz1 {
		t.Fatal("second ensureGzipped re-compressed instead of returning cached gzipped pointer")
	}

	incompEncoded := make([]byte, 0, 220<<10)
	incompEncoded = append(incompEncoded, `{"blob":"`...)
	incompEncoded = append(incompEncoded, base64.RawStdEncoding.EncodeToString(rawPayload[:160<<10])...)
	incompEncoded = append(incompEncoded, "\"}\n"...)
	incompKey := responseCacheKey{route: cachedRouteCounselorCases, role: store.RoleCounselor, actorID: "cou_gzip_incomp"}
	incompShard, _, _ := responseCacheLocate(incompKey)
	incompEntry := &cachedHTTPResponse{
		version:      ver,
		rawJSON:      incompEncoded,
		rawLenHeader: contentLengthHeader(len(incompEncoded)),
		etag:         computeWeakETag(incompEncoded),
		etagHeader:   []string{computeWeakETag(incompEncoded)}[:1:1],
		totalBytes:   int64(len(incompEncoded)) + responseCacheEntryOverhead,
	}
	cache.put(incompShard, incompKey, incompEntry)
	if gzIncomp := cache.ensureGzipped(incompShard, incompKey, incompEntry); gzIncomp != nil || !incompEntry.gzipUncacheable.Load() {
		t.Fatalf("expected incompressible payload to trigger expansion guard and mark gzipUncacheable, got gz=%v uncacheable=%v", gzIncomp != nil, incompEntry.gzipUncacheable.Load())
	}

	st, _ := newWave3TestStore(t)
	h := New(st, nil)
	t.Cleanup(h.Close)

	largePayload := bytes.Repeat([]byte("X"), responseCacheMaxEntryBytes+32<<10)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/test-large", nil)
			rec := httptest.NewRecorder()
			h.serveCachedRoute(
				rec,
				req,
				responseCacheKey{route: cachedRouteAdminUsers, role: store.RoleAdmin, actorID: "adm_large"},
				responseCacheVersion{v0: 1},
				true,
				0,
				func(_ context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
					buf.WriteString(`{"data":"`)
					buf.Write(largePayload)
					buf.WriteString("\"}\n")
					return responseCacheVersion{v0: 1}, true, nil
				},
			)
			if rec.Code != http.StatusOK {
				t.Errorf("large uncacheable status = %d, want 200", rec.Code)
				return
			}
			if rec.Header().Get("ETag") == "" {
				t.Errorf("large uncacheable missing ETag")
			}
			if rec.Body.Len() != len(largePayload)+len(`{"data":""}`)+1 {
				t.Errorf("large uncacheable body len = %d, want %d", rec.Body.Len(), len(largePayload)+len(`{"data":""}`)+1)
			}
		}()
	}
	wg.Wait()
}

func TestWave3MultipartStageCleanupOnStartupAndPanic(t *testing.T) {
	t.Parallel()
	st, dataDir := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_mp")
	seedRouteUserWithToken(t, st, "stu_w3_mp", "stu_w3_mp", store.RoleStudent, "sch_w3_mp", "", "tok_stu_w3_mp")

	orphanPath := filepath.Join(dataDir, ".att-stage-orphan-12345")
	if err := os.WriteFile(orphanPath, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	keepPath := filepath.Join(dataDir, "keep-regular.txt")
	if err := os.WriteFile(keepPath, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	ch := newCaseHandler(st, nil, "")
	t.Cleanup(ch.closeAlerts)

	if _, err := os.Stat(orphanPath); !os.IsNotExist(err) {
		t.Fatalf("expected startup sweep to remove %s, stat err=%v", orphanPath, err)
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("expected unrelated file %s to remain, err=%v", keepPath, err)
	}

	pngHeader := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	var prefixBuf bytes.Buffer
	mw := multipart.NewWriter(&prefixBuf)
	_ = mw.WriteField("sensitive_under_18", "false")
	_ = mw.WriteField("metadata_note", "Ảnh minh họa")
	fw, _ := mw.CreateFormFile("file", "panic.png")
	_, _ = fw.Write(pngHeader)
	_, _ = fw.Write(bytes.Repeat([]byte{0x01}, multipartInlineLimit+8192))
	boundary := mw.Boundary()

	panicReq := httptest.NewRequest(http.MethodPost, "/api/cases/cas_panic/attachments", &panickingMultipartReader{prefix: prefixBuf.Bytes()})
	panicReq.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	panicRec := httptest.NewRecorder()

	recovered := false
	func() {
		defer func() {
			if recover() != nil {
				recovered = true
			}
		}()
		_, _ = parseMultipartAttachmentResolved(panicRec, panicReq, dataDir, false, false, 0)
	}()
	if !recovered {
		t.Fatal("expected simulated multipart panic")
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".att-stage-") {
			t.Fatalf("leftover staging file after panic: %s", entry.Name())
		}
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	router := h.Routes()
	student, err := st.AuthenticateToken(context.Background(), "tok_stu_w3_mp")
	if err != nil {
		t.Fatal(err)
	}
	createdCase, err := st.CreateCase(context.Background(), student, store.CreateCaseInput{
		Category:    store.CategoryOther,
		Description: "Bài kiểm tra môn Toán",
	})
	if err != nil {
		t.Fatal(err)
	}

	largePNG := append(append([]byte(nil), pngHeader...), bytes.Repeat([]byte{0x42}, 400<<10)...)
	expectedSum := sha256.Sum256(largePNG)
	var uploadBuf bytes.Buffer
	uploadMW := multipart.NewWriter(&uploadBuf)
	uploadPart, err := uploadMW.CreateFormFile("file", "large.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uploadPart.Write(largePNG); err != nil {
		t.Fatal(err)
	}
	if err := uploadMW.Close(); err != nil {
		t.Fatal(err)
	}

	uploadReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &uploadBuf)
	uploadReq.Header.Set("Authorization", "Bearer tok_stu_w3_mp")
	uploadReq.Header.Set("Content-Type", uploadMW.FormDataContentType())
	uploadRec := httptest.NewRecorder()
	router.ServeHTTP(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusCreated {
		t.Fatalf("large multipart upload omitting optional fields status = %d, want 201 body=%s", uploadRec.Code, uploadRec.Body.String())
	}
	var uploadedAtt store.CaseAttachment
	if err := json.NewDecoder(uploadRec.Body).Decode(&uploadedAtt); err != nil {
		t.Fatal(err)
	}
	if uploadedAtt.SHA256Hash != hex.EncodeToString(expectedSum[:]) {
		t.Fatalf("uploaded sha256 = %q, want %q", uploadedAtt.SHA256Hash, hex.EncodeToString(expectedSum[:]))
	}
}

func TestWave3ConcurrentDuplicateMessageGuardAtomic(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_dup")
	seedRouteUserWithToken(t, st, "stu_w3_dup1", "stu_w3_dup1", store.RoleStudent, "sch_w3_dup", "", "tok_w3_dup1")
	seedRouteUserWithToken(t, st, "stu_w3_dup2", "stu_w3_dup2", store.RoleStudent, "sch_w3_dup", "", "tok_w3_dup2")

	blockCh := make(chan struct{})
	enteredCh := make(chan struct{}, 2)
	mock := &routeMockGemini{
		reply:     "Chào bạn nha",
		blockCh:   blockCh,
		enteredCh: enteredCh,
	}
	proxy := ai.NewProxy(mock, ai.WithUpstreamBulkhead(4, time.Second))
	h := New(st, nil)
	t.Cleanup(h.Close)
	wh := newWellnessHandler(st, nil, proxy)
	mux := http.NewServeMux()
	wh.registerRoutes(mux, h)

	firstRecCh := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"message":"Tin nhắn đồng thời không có session"}`))
		req.Header.Set("Authorization", "Bearer tok_w3_dup1")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		firstRecCh <- rec
	}()

	select {
	case <-enteredCh:
	case <-time.After(2 * time.Second):
		close(blockCh)
		t.Fatal("timed out waiting for first AI turn to reach mock")
	}

	secondReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"message":"Tin nhắn đồng thời không có session"}`))
	secondReq.Header.Set("Authorization", "Bearer tok_w3_dup1")
	secondReq.Header.Set("Content-Type", "application/json")
	secondRec := httptest.NewRecorder()
	mux.ServeHTTP(secondRec, secondReq)
	close(blockCh)
	firstRec := <-firstRecCh

	if firstRec.Code != http.StatusOK {
		t.Fatalf("first concurrent AI turn status = %d, want 200 body=%s", firstRec.Code, firstRec.Body.String())
	}
	if secondRec.Code != http.StatusTooManyRequests || !strings.Contains(secondRec.Body.String(), "duplicate message") {
		t.Fatalf("second concurrent identical AI turn status=%d body=%s, want 429 duplicate message", secondRec.Code, secondRec.Body.String())
	}
	mock.mu.Lock()
	calls := mock.calls
	mock.mu.Unlock()
	if calls != 1 {
		t.Fatalf("mock Gemini calls = %d, want 1", calls)
	}

	mock.mu.Lock()
	mock.blockCh = nil
	mock.enteredCh = nil
	mock.mu.Unlock()

	for attempt := 0; attempt < 2; attempt++ {
		replayReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"session_id":"sess_replay","turn_id":"turn_replay_1","message":"Tin nhắn có turn id"}`))
		replayReq.Header.Set("Authorization", "Bearer tok_w3_dup2")
		replayReq.Header.Set("Content-Type", "application/json")
		replayRec := httptest.NewRecorder()
		mux.ServeHTTP(replayRec, replayReq)
		if replayRec.Code != http.StatusOK {
			t.Fatalf("turn_id replay attempt %d status = %d, want 200 body=%s", attempt, replayRec.Code, replayRec.Body.String())
		}
	}

	now := time.Now()
	scopeKey := rateKey{scope: rateScopeCaseMessageDuplicate, key: "stu_w3_dup1", subKey: "cas_1"}
	lease1, _, isDup1, _ := h.reserveChatDuplicateKeyAt(now, scopeKey, "Cùng một nội dung", "", "", caseMessageStudentDuplicateWindow)
	if isDup1 {
		t.Fatal("initial reserveChatDuplicateKeyAt unexpectedly rejected")
	}
	if _, _, isDup2, _ := h.reserveChatDuplicateKeyAt(now, scopeKey, "Cùng một nội dung", "", "", caseMessageStudentDuplicateWindow); !isDup2 {
		t.Fatal("concurrent reserveChatDuplicateKeyAt succeeded while in-flight lease active")
	}
	h.releaseChatDuplicateKeyAt(now, lease1)
	lease2, _, isDup3, _ := h.reserveChatDuplicateKeyAt(now, scopeKey, "Cùng một nội dung", "", "", caseMessageStudentDuplicateWindow)
	if isDup3 {
		t.Fatal("reserveChatDuplicateKeyAt after release unexpectedly rejected")
	}
	h.commitChatDuplicateKeyAt(now, lease2, "", "", caseMessageStudentDuplicateWindow)
	if _, _, isDup4, _ := h.reserveChatDuplicateKeyAt(now.Add(time.Second), scopeKey, "Cùng một nội dung", "", "", caseMessageStudentDuplicateWindow); !isDup4 {
		t.Fatal("reserveChatDuplicateKeyAt after commit succeeded within duplicate window")
	}
}

func TestWave3CounselorCasePatchRateLimit(t *testing.T) {
	t.Parallel()
	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_patch")
	seedRouteUserWithToken(t, st, "stu_w3_patch", "stu_w3_patch", store.RoleStudent, "sch_w3_patch", "", "tok_stu_w3_patch")
	seedRouteUserWithToken(t, st, "cou_w3_patch", "cou_w3_patch", store.RoleCounselor, "sch_w3_patch", "", "tok_cou_w3_patch")
	if _, _, err := st.AssignCounselorSchools(context.Background(), "cou_w3_patch", []string{"sch_w3_patch"}); err != nil {
		t.Fatal(err)
	}

	student, err := st.AuthenticateToken(context.Background(), "tok_stu_w3_patch")
	if err != nil {
		t.Fatal(err)
	}
	createdCase, err := st.CreateCase(context.Background(), student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Em cần hỗ trợ",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	router := h.Routes()

	for i := 0; i < casePatchUserAttemptsPerMinute; i++ {
		req := httptest.NewRequest(http.MethodPatch, "/api/counselor/cases/"+createdCase.ID, strings.NewReader(`{"status":"in_progress"}`))
		req.Header.Set("Authorization", "Bearer tok_cou_w3_patch")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("counselor patch %d status = %d, want 200 body=%s", i, rec.Code, rec.Body.String())
		}
	}

	overReq := httptest.NewRequest(http.MethodPatch, "/api/counselor/cases/"+createdCase.ID, strings.NewReader(`{"status":"in_progress"}`))
	overReq.Header.Set("Authorization", "Bearer tok_cou_w3_patch")
	overReq.Header.Set("Content-Type", "application/json")
	overRec := httptest.NewRecorder()
	router.ServeHTTP(overRec, overReq)
	if overRec.Code != http.StatusTooManyRequests || overRec.Header().Get("Retry-After") == "" {
		t.Fatalf("counselor patch over limit status=%d retry=%q, want 429 with Retry-After", overRec.Code, overRec.Header().Get("Retry-After"))
	}
}

func TestWave3SSRFFilterTransitionPrefixesAndWebhookHTTPS(t *testing.T) {
	t.Parallel()
	blockedEverywhere := []string{
		"2002:7f00:0001::1",
		"2002:a9fe:a9fe::1",
		"2001::1",
		"2001:2::1",
		"2001:10::1",
		"2001:20::1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"fc00::1",
		"fd12:3456::1",
	}
	for _, raw := range blockedEverywhere {
		addr := netip.MustParseAddr(raw)
		if !isBlockedWebhookAddr(addr) {
			t.Fatalf("isBlockedWebhookAddr(%s) = false, want true", raw)
		}
		if !isBlockedPushAddr(addr, false) {
			t.Fatalf("isBlockedPushAddr(%s) = false, want true", raw)
		}
	}

	for _, allowed := range []string{"127.0.0.1", "::1", "93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"} {
		addr := netip.MustParseAddr(allowed)
		if isBlockedWebhookAddr(addr) {
			t.Fatalf("isBlockedWebhookAddr(%s) = true, want false", allowed)
		}
	}

	for _, badURL := range []string{
		"http://hooks.example.com/notify",
		"https://10.0.0.1/hook",
		"https://192.168.1.50/hook",
		"https://[2002:a9fe:a9fe::1]/hook",
		"https://[2001::1]/hook",
	} {
		if _, err := validateWebhookURL(badURL); err == nil {
			t.Fatalf("validateWebhookURL(%q) = nil, want error", badURL)
		}
	}
	for _, goodURL := range []string{
		"https://hooks.example.com/notify",
		"http://127.0.0.1:8080/hook",
		"http://[::1]:8080/hook",
		"http://localhost:8080/hook",
	} {
		if _, err := validateWebhookURL(goodURL); err != nil {
			t.Fatalf("validateWebhookURL(%q) error = %v, want nil", goodURL, err)
		}
	}
}

func TestWave3WebPushPermanentStatusBackoffHTTPDateAndHalfVAPID(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	httpDate := now.Add(45 * time.Second).Format(http.TimeFormat)
	if got := parseWebPushRetryAfterAt(httpDate, now, webPushBackoffMax); got != 45*time.Second {
		t.Fatalf("parseWebPushRetryAfterAt(HTTP-date) = %v, want 45s", got)
	}
	pastDate := now.Add(-10 * time.Second).Format(http.TimeFormat)
	if got := parseWebPushRetryAfterAt(pastDate, now, webPushBackoffMax); got != 0 {
		t.Fatalf("parseWebPushRetryAfterAt(past HTTP-date) = %v, want 0", got)
	}

	st, _ := newWave3TestStore(t)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatal(err)
	}

	push := newWebPushDispatcher(st, logger)
	t.Cleanup(push.Close)
	keys, err := push.loadKeys(context.Background())
	if err != nil {
		t.Fatalf("loadKeys() error = %v", err)
	}
	client403 := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("forbidden")),
			}, nil
		}),
	}
	secretEndpoint := "http://127.0.0.1:19090/secret-token-path-xyz"
	push.deliverToSubscription(
		context.Background(),
		client403,
		true,
		keys,
		[]byte(`{"title":"t","body":"b"}`),
		"60",
		"normal",
		"",
		store.WebPushSubscription{
			Endpoint: secretEndpoint,
			P256DH:   base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
			Auth:     base64.RawURLEncoding.EncodeToString(authSecret),
		},
	)
	if !push.isEndpointBackedOff(secretEndpoint, time.Now().UTC()) {
		t.Fatal("expected 403 push response to record endpoint backoff")
	}
	logged := logBuf.String()
	if !strings.Contains(logged, "status=403") || !strings.Contains(logged, "host=127.0.0.1:19090") {
		t.Fatalf("expected warning with host and status=403, got %q", logged)
	}
	if strings.Contains(logged, "secret-token-path-xyz") {
		t.Fatalf("push warning leaked secret endpoint path: %q", logged)
	}

	t.Setenv("VAPID_PUBLIC_KEY", "only-public-set")
	t.Setenv("VAPID_PRIVATE_KEY", "")
	halfLog := &bytes.Buffer{}
	halfPush := newWebPushDispatcher(st, slog.New(slog.NewTextHandler(halfLog, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(halfPush.Close)
	if _, err := halfPush.loadKeys(context.Background()); err == nil {
		t.Fatal("expected error when only VAPID_PUBLIC_KEY is set")
	}
	if !strings.Contains(halfLog.String(), "incomplete VAPID environment configuration") {
		t.Fatalf("expected warning for half-configured VAPID keys, got %q", halfLog.String())
	}
}

func TestWave3PasskeyCapStatusCodesAdminClearAndUnauth401(t *testing.T) {
	t.Parallel()
	svc := &passkeyService{
		pending:        map[string]*passkeyExpiryNode{},
		userChallenges: map[string][]string{},
	}
	expires := time.Now().Add(time.Minute)
	for i := range maxPasskeyCeremoniesPerUser {
		if status, _ := svc.saveWithStatus(passkeyCeremony{
			userID:  "usr_cap",
			session: webauthn.SessionData{Challenge: fmt.Sprintf("u-%d", i), Expires: expires},
		}); status != passkeySaveOK {
			t.Fatalf("save %d status = %v, want ok", i, status)
		}
	}
	if status, retryAfter := svc.saveWithStatus(passkeyCeremony{
		userID:  "usr_cap",
		session: webauthn.SessionData{Challenge: "u-overflow", Expires: expires},
	}); status != passkeySaveUserLimit || retryAfter <= 0 {
		t.Fatalf("per-user overflow status=%v retryAfter=%d, want passkeySaveUserLimit with retryAfter>0", status, retryAfter)
	}

	svcGlobal := &passkeyService{
		pending:        map[string]*passkeyExpiryNode{},
		userChallenges: map[string][]string{},
	}
	for i := range maxPasskeyCeremonies {
		uid := fmt.Sprintf("gusr_%d", i)
		if status, _ := svcGlobal.saveWithStatus(passkeyCeremony{
			userID:  uid,
			session: webauthn.SessionData{Challenge: fmt.Sprintf("g-%d", i), Expires: expires},
		}); status != passkeySaveOK {
			t.Fatalf("global fill %d status = %v, want ok", i, status)
		}
	}
	if status, _ := svcGlobal.saveWithStatus(passkeyCeremony{
		userID:  "fresh_user",
		session: webauthn.SessionData{Challenge: "g-overflow", Expires: expires},
	}); status != passkeySaveGlobalLimit {
		t.Fatalf("global overflow status = %v, want passkeySaveGlobalLimit", status)
	}

	st, _ := newWave3TestStore(t)
	seedRouteSchool(t, st, "sch_w3_pk")
	seedRouteUserWithToken(t, st, "adm_w3_pk", "adm_w3_pk", store.RoleAdmin, "sch_w3_pk", "", "tok_adm_w3_pk")
	seedRouteUserWithToken(t, st, "stu_w3_pk", "stu_w3_pk", store.RoleStudent, "sch_w3_pk", "", "tok_stu_w3_pk")

	h := New(st, nil)
	t.Cleanup(h.Close)
	router := h.Routes()

	unauthRec := httptest.NewRecorder()
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/me/passkeys/register/options", nil)
	if _, _, _, ok := h.passkeyRequest(unauthRec, unauthReq); ok {
		t.Fatal("passkeyRequest succeeded without authenticated user")
	}
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated passkeyRequest status = %d, want 401", unauthRec.Code)
	}

	h.passkeys.save(passkeyCeremony{
		userID:  "stu_w3_pk",
		session: webauthn.SessionData{Challenge: "admin-revoke-ch", Expires: time.Now().Add(time.Minute)},
	})
	disableReq := httptest.NewRequest(http.MethodPatch, "/api/admin/users/stu_w3_pk/status", strings.NewReader(`{"status":"disabled"}`))
	disableReq.Header.Set("Authorization", "Bearer tok_adm_w3_pk")
	disableReq.Header.Set("Content-Type", "application/json")
	disableRec := httptest.NewRecorder()
	router.ServeHTTP(disableRec, disableReq)
	if disableRec.Code != http.StatusOK {
		t.Fatalf("admin disable status = %d, want 200 body=%s", disableRec.Code, disableRec.Body.String())
	}
	h.passkeys.mu.Lock()
	remaining := len(h.passkeys.userChallenges["stu_w3_pk"])
	h.passkeys.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("pending passkey ceremonies after admin disable = %d, want 0", remaining)
	}
}
