package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"keben/internal/ai"
	"keben/internal/safety"
	"keben/internal/store"
)

func seedWave5SessionWithExpiry(t *testing.T, st *store.Store, userID, rawToken string, expiresAt time.Time) {
	t.Helper()
	sum := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(sum[:])
	nowStr := store.FormatTime(time.Now().UTC())
	expStr := store.FormatTime(expiresAt.UTC())
	if err := st.WithWriteTx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO sessions (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
			tokenHash,
			userID,
			expStr,
			nowStr,
		)
		return err
	}); err != nil {
		t.Fatalf("seedWave5SessionWithExpiry(%s): %v", userID, err)
	}
}

func TestWave5SSEPassiveSessionExpiryAndSchoolVersionTOCTOU(t *testing.T) {
	t.Parallel()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedRouteSchool(t, st, "sch_w5_exp_a")
	seedRouteSchool(t, st, "sch_w5_exp_b")
	seedRouteUserWithToken(t, st, "adm_w5_exp", "adm_w5_exp", store.RoleAdmin, "", "", "tok_w5_adm_exp")
	seedRouteUserWithToken(t, st, "stu_w5_exp", "stu_w5_exp", store.RoleStudent, "sch_w5_exp_a", "", "tok_w5_stu_long")
	seedRouteUserWithToken(t, st, "cns_w5_exp", "cns_w5_exp", store.RoleCounselor, "", "", "tok_w5_cns_long")
	if _, _, err := st.AssignCounselorSchools(context.Background(), "cns_w5_exp", []string{"sch_w5_exp_a", "sch_w5_exp_b"}); err != nil {
		t.Fatal(err)
	}

	shortExp := time.Now().UTC().Add(220 * time.Millisecond)
	seedWave5SessionWithExpiry(t, st, "stu_w5_exp", "tok_w5_stu_short_case", shortExp)
	seedWave5SessionWithExpiry(t, st, "stu_w5_exp", "tok_w5_stu_short_friend", shortExp)

	h := New(st, nil)
	h.friendKeepaliveInterval = 10 * time.Minute
	h.cases.keepaliveInterval = 10 * time.Minute
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	openStream := func(path, tok string) (*http.Response, context.CancelFunc) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		if reqErr != nil {
			cancel()
			t.Fatal(reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, doErr := srv.Client().Do(req)
		if doErr != nil {
			cancel()
			t.Fatalf("open %s error = %v", path, doErr)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			cancel()
			t.Fatalf("%s status = %d, want 200", path, resp.StatusCode)
		}
		buf := make([]byte, 512)
		n, readErr := resp.Body.Read(buf)
		if readErr != nil || !strings.Contains(string(buf[:n]), ": connected") {
			_ = resp.Body.Close()
			cancel()
			t.Fatalf("%s did not send connected frame; n=%d err=%v body=%q", path, n, readErr, string(buf[:n]))
		}
		return resp, cancel
	}

	caseResp, caseCancel := openStream("/api/cases/events", "tok_w5_stu_short_case")
	defer caseCancel()
	defer caseResp.Body.Close()
	friendResp, friendCancel := openStream("/api/friends/events", "tok_w5_stu_short_friend")
	defer friendCancel()
	defer friendResp.Body.Close()

	time.Sleep(300 * time.Millisecond)

	h.cases.studentHub.Publish("stu_w5_exp", CaseEvent{
		Type:      "case_updated",
		CaseID:    "cas_after_expiry",
		CaseCode:  "KB-EXP01",
		SchoolID:  "sch_w5_exp_a",
		Lane:      store.LaneYellow,
		CreatedAt: store.FormatTime(time.Now().UTC()),
	})
	h.friendsHub.PublishFriendMessage("stu_w5_exp", &friendMessageSSEPayload{
		Type:         "friend_message",
		FriendshipID: "frd_after_expiry",
		Message:      store.FriendMessage{ID: "fmsg_exp", FriendshipID: "frd_after_expiry", Body: "secret after expiry"},
		CreatedAt:    store.FormatTime(time.Now().UTC()),
	})

	caseRest, caseErr := io.ReadAll(caseResp.Body)
	if caseErr != nil {
		t.Fatalf("read student case SSE after expiry: %v", caseErr)
	}
	if strings.Contains(string(caseRest), "cas_after_expiry") {
		t.Fatalf("student case SSE leaked post-expiry event: %q", string(caseRest))
	}

	friendRest, friendErr := io.ReadAll(friendResp.Body)
	if friendErr != nil {
		t.Fatalf("read friend SSE after expiry: %v", friendErr)
	}
	if strings.Contains(string(friendRest), "secret after expiry") {
		t.Fatalf("friend SSE leaked post-expiry event: %q", string(friendRest))
	}

	cnsResp, cnsCancel := openStream("/api/counselor/events", "tok_w5_cns_long")
	defer cnsCancel()
	defer cnsResp.Body.Close()

	if _, err := st.SetManagedCounselorSchools(
		context.Background(),
		store.User{ID: "adm_w5_exp", Role: store.RoleAdmin, Status: store.UserStatusActive},
		"cns_w5_exp",
		[]string{"sch_w5_exp_a"},
	); err != nil {
		t.Fatal(err)
	}
	h.cases.hub.Publish("sch_w5_exp_b", CaseEvent{
		Type:      "case_updated",
		CaseID:    "cas_unassigned_b",
		CaseCode:  "KB-UNASS1",
		SchoolID:  "sch_w5_exp_b",
		Lane:      store.LaneOrange,
		CreatedAt: store.FormatTime(time.Now().UTC()),
	})

	cnsRest, cnsErr := io.ReadAll(cnsResp.Body)
	if cnsErr != nil {
		t.Fatalf("read counselor SSE after unassignment: %v", cnsErr)
	}
	if strings.Contains(string(cnsRest), "cas_unassigned_b") {
		t.Fatalf("counselor SSE leaked event from unassigned school: %q", string(cnsRest))
	}
}

func TestWave5KnownValidTokenRaceAdminRevocationAndHighCardinality(t *testing.T) {
	t.Parallel()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedRouteSchool(t, st, "sch_w5_tok")
	seedRouteUserWithToken(t, st, "usr_w5_a", "usr_w5_a", store.RoleStudent, "sch_w5_tok", "", "tok_w5_a_1")
	seedRouteUserWithToken(t, st, "usr_w5_b", "usr_w5_b", store.RoleStudent, "sch_w5_tok", "", "tok_w5_b_1")
	seedWave5SessionWithExpiry(t, st, "usr_w5_a", "tok_w5_a_2", time.Now().UTC().Add(time.Hour))

	h := New(st, nil)
	t.Cleanup(h.Close)

	snapExt, snapSeq := st.AuthCacheGen()
	digestA1 := sha256.Sum256([]byte("tok_w5_a_1"))
	digestA2 := sha256.Sum256([]byte("tok_w5_a_2"))
	digestB1 := sha256.Sum256([]byte("tok_w5_b_1"))

	h.rememberValidTokenIfFresh(digestA1, "usr_w5_a", snapExt, snapSeq)
	h.rememberValidTokenIfFresh(digestA2, "usr_w5_a", snapExt, snapSeq)
	h.rememberValidTokenIfFresh(digestB1, "usr_w5_b", snapExt, snapSeq)

	if !h.isKnownValidTokenDigest(digestA1) || !h.isKnownValidTokenDigest(digestA2) || !h.isKnownValidTokenDigest(digestB1) {
		t.Fatal("expected remembered valid tokens to be present")
	}

	preLogoutExt, preLogoutSeq := st.AuthCacheGen()
	if err := st.Logout(context.Background(), "tok_w5_a_1"); err != nil {
		t.Fatal(err)
	}
	h.forgetValidTokenDigest(digestA1)
	h.rememberValidTokenIfFresh(digestA1, "usr_w5_a", preLogoutExt, preLogoutSeq)
	if h.isKnownValidTokenDigest(digestA1) {
		t.Fatal("stale pre-logout snapshot re-inserted logged-out token digest")
	}

	h.revokeUserActiveSessions("usr_w5_a")
	if h.isKnownValidTokenDigest(digestA2) {
		t.Fatal("revokeUserActiveSessions did not purge remaining token digest for usr_w5_a")
	}
	if !h.isKnownValidTokenDigest(digestB1) {
		t.Fatal("revokeUserActiveSessions evicted unrelated usr_w5_b token digest")
	}

	var firstDigest [32]byte
	firstDigest[0] = 0
	firstDigest[1] = 1
	h.rememberValidTokenDigestInternal(firstDigest, "usr_card_0", false, 0, 0)
	h.forgetValidTokenDigest(firstDigest)
	h.rememberValidTokenDigestInternal(firstDigest, "usr_card_0", false, 0, 0)

	for i := 2; i <= 700; i++ {
		var d [32]byte
		d[0] = 0
		d[1] = byte(i & 0xff)
		d[2] = byte((i >> 8) & 0xff)
		h.rememberValidTokenDigestInternal(d, fmt.Sprintf("usr_card_%d", i), false, 0, 0)
	}
	if !h.isKnownValidTokenDigest(firstDigest) {
		t.Fatal("re-added digest was prematurely evicted at 700 tokens/shard")
	}
	for i := 2; i <= 700; i++ {
		var d [32]byte
		d[0] = 0
		d[1] = byte(i & 0xff)
		d[2] = byte((i >> 8) & 0xff)
		if !h.isKnownValidTokenDigest(d) {
			t.Fatalf("high-cardinality token %d missing from shard 0", i)
		}
	}
}

func TestWave5AtomicDuplicateLeaseSiblingIsolationAndSocialShard(t *testing.T) {
	t.Parallel()
	h := New(nil, nil)
	t.Cleanup(h.Close)

	if h.limiterForScope(rateScopeFriendMessageDuplicate) != h.socialRateShards {
		t.Fatal("friend duplicate scope must route to socialRateShards")
	}
	if h.limiterForScope(rateScopeCaseMessageDuplicate) != h.rateShards {
		t.Fatal("case duplicate scope must route to crisis rateShards")
	}
	if h.limiterForScope(rateScopeAITurnDuplicate) != h.rateShards {
		t.Fatal("ai duplicate scope must route to crisis rateShards")
	}

	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	friendScope := rateKey{scope: rateScopeFriendMessageDuplicate, key: "stu_dup_1", subKey: "frd_dup_1"}

	leaseA, _, dupA, _ := h.reserveChatDuplicateKeyAt(now, friendScope, "hello duplicate", "", "", friendMessageDuplicateWindow)
	if dupA || leaseA.inFlightToken == 0 {
		t.Fatalf("initial reserve failed: dup=%v token=%d", dupA, leaseA.inFlightToken)
	}

	leaseB, _, dupB, _ := h.reserveChatDuplicateKeyAt(now.Add(10*time.Millisecond), friendScope, "distinct sibling text", "", "", friendMessageDuplicateWindow)
	if dupB || leaseB.inFlightToken == 0 {
		t.Fatalf("distinct sibling reserve failed: dup=%v token=%d", dupB, leaseB.inFlightToken)
	}

	if _, _, dupAfterSibling, _ := h.reserveChatDuplicateKeyAt(now.Add(20*time.Millisecond), friendScope, "hello duplicate", "", "", friendMessageDuplicateWindow); !dupAfterSibling {
		t.Fatal("concurrent distinct message bypassed active in-flight duplicate lease")
	}

	h.releaseChatDuplicateKeyAt(now.Add(30*time.Millisecond), leaseB)
	if _, _, dupAfterReleaseB, _ := h.reserveChatDuplicateKeyAt(now.Add(40*time.Millisecond), friendScope, "hello duplicate", "", "", friendMessageDuplicateWindow); !dupAfterReleaseB {
		t.Fatal("releasing distinct sibling lease cleared active in-flight duplicate lease")
	}

	h.commitChatDuplicateKeyAt(now.Add(50*time.Millisecond), leaseA, "", "", friendMessageDuplicateWindow)

	leaseC, _, dupC, _ := h.reserveChatDuplicateKeyAt(now.Add(60*time.Millisecond), friendScope, "third failing text", "", "", friendMessageDuplicateWindow)
	if dupC || leaseC.inFlightToken == 0 {
		t.Fatalf("third reserve failed: dup=%v token=%d", dupC, leaseC.inFlightToken)
	}
	h.releaseChatDuplicateKeyAt(now.Add(70*time.Millisecond), leaseC)

	if _, _, dupAfterCommitAndFail, _ := h.reserveChatDuplicateKeyAt(now.Add(80*time.Millisecond), friendScope, "hello duplicate", "", "", friendMessageDuplicateWindow); !dupAfterCommitAndFail {
		t.Fatal("failing sibling release wiped committed duplicate window")
	}

	crisisScope := rateKey{scope: rateScopeCaseMessageDuplicate, key: "stu_dup_1", subKey: "cas_dup_1"}
	crisisLease, _, crisisDup, _ := h.reserveChatDuplicateKeyAt(now, crisisScope, "crisis message", "", "", caseMessageStudentDuplicateWindow)
	if crisisDup || crisisLease.inFlightToken == 0 {
		t.Fatal("crisis reserve failed")
	}
	h.commitChatDuplicateKeyAt(now, crisisLease, "", "", caseMessageStudentDuplicateWindow)

	for i := 0; i < 400; i++ {
		floodScope := rateKey{scope: rateScopeFriendMessageDuplicate, key: fmt.Sprintf("flood_%d", i), subKey: "frd_flood"}
		fl, _, _, _ := h.reserveChatDuplicateKeyAt(now.Add(time.Duration(i)*time.Millisecond), floodScope, "spam", "", "", friendMessageDuplicateWindow)
		h.commitChatDuplicateKeyAt(now.Add(time.Duration(i)*time.Millisecond), fl, "", "", friendMessageDuplicateWindow)
	}
	if _, _, stillCrisisDup, _ := h.reserveChatDuplicateKeyAt(now.Add(time.Second), crisisScope, "crisis message", "", "", caseMessageStudentDuplicateWindow); !stillCrisisDup {
		t.Fatal("social duplicate flood evicted crisis duplicate entry")
	}
}

func TestWave5RedAlertSSRFControlBlocksExternalLoopbackRebind(t *testing.T) {
	t.Parallel()
	blockedForExternal := []string{
		"127.0.0.1:443",
		"[::1]:443",
		"[::ffff:127.0.0.1]:443",
		"[::1%lo0]:443",
		"10.0.0.1:443",
		"169.254.169.254:443",
		"[fd00:ec2::254]:443",
	}
	for _, addr := range blockedForExternal {
		if err := validateRedAlertDialAddress(addr, false, false); err == nil {
			t.Fatalf("external https webhook allowed dialing %q, want error", addr)
		}
	}
	if err := validateRedAlertDialAddress("93.184.216.34:443", false, false); err != nil {
		t.Fatalf("external https webhook rejected public IP: %v", err)
	}

	if err := validateRedAlertDialAddress("127.0.0.1:18080", true, true); err != nil {
		t.Fatalf("loopback http webhook rejected 127.0.0.1: %v", err)
	}
	if err := validateRedAlertDialAddress("[::1]:18080", true, true); err != nil {
		t.Fatalf("loopback http webhook rejected ::1: %v", err)
	}
	if err := validateRedAlertDialAddress("93.184.216.34:80", true, true); err == nil {
		t.Fatal("cleartext http webhook allowed non-loopback public IP")
	}
	if err := validateRedAlertDialAddress("127.0.0.1:18443", false, true); err != nil {
		t.Fatalf("loopback https webhook rejected 127.0.0.1: %v", err)
	}
	if !isLoopbackWebhookHost("::1%lo0") {
		t.Fatal("isLoopbackWebhookHost failed to recognize zoned IPv6 loopback")
	}
}

func TestWave5SensitiveAttachmentMIMEParityC1ControlAndMemSemLease(t *testing.T) {
	if isAllowedEarlyDeclaredMIME("image/png; x=\"\u0085\"") {
		t.Fatal("isAllowedEarlyDeclaredMIME must reject C1 control character")
	}

	env := setupCaseRouteTestEnv(t, "")
	t.Cleanup(env.caseHandler.hub.Close)
	t.Cleanup(env.handler.Close)

	seedRouteSchool(t, env.store, "sch_w5_att")
	const stuToken = "tok_w5_att"
	seedRouteUserWithToken(t, env.store, "stu_w5_att", "stu_w5_att", store.RoleStudent, "sch_w5_att", "", stuToken)

	caseRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, `{"category":"other","description":"em cần trao đổi"}`, http.StatusCreated)
	var created store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	validSHA := strings.Repeat("a", 64)
	c1JSONBody := fmt.Sprintf(`{"sha256_hash":%q,"mime_type":"image/png; x=\"\u0085\"","sensitive_under_18":true}`, validSHA)
	doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases/"+created.ID+"/attachments", stuToken, c1JSONBody, http.StatusCreated)

	crossCaseRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, `{"category":"other","description":"trao đổi với cô"}`, http.StatusCreated)
	var crossCase store.Case
	if err := json.Unmarshal(crossCaseRes.Body.Bytes(), &crossCase); err != nil {
		t.Fatal(err)
	}
	doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases/"+crossCase.ID+"/messages", stuToken, `{"body":"em đang ở nhà vệ sinh"}`, http.StatusCreated)

	crossJSONBody := fmt.Sprintf(`{"sha256_hash":%q,"mime_type":"application/x-msdownload","metadata_note":"bạn ấy chặn đánh em"}`, validSHA)
	doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases/"+crossCase.ID+"/attachments", stuToken, crossJSONBody, http.StatusCreated)

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "evidence.bin")
	if err != nil {
		t.Fatal(err)
	}
	largeBytes := bytes.Repeat([]byte("A"), multipartInlineLimit+8192)
	if _, err := fw.Write(largeBytes); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("metadata_note", "bạn ấy chặn đánh em"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/cases/"+crossCase.ID+"/attachments", bytes.NewReader(mpBuf.Bytes()))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	beforeSem := len(multipartMemoryBufferSem)
	parsed, releaseMemBuf, ok := parseMultipartAttachmentWithLease(rec, req, env.store.DataDir(), false, false, safety.LatentCrisisFlags(0))
	if !ok {
		t.Fatalf("parseMultipartAttachmentWithLease failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if parsed.Streamed != nil {
		defer parsed.Streamed.Cleanup()
	}
	if releaseMemBuf == nil {
		t.Fatal("expected non-nil releaseMemBuf when >64 KiB payload remains in RAM")
	}
	if len(multipartMemoryBufferSem) != beforeSem+1 {
		t.Fatalf("multipartMemoryBufferSem len = %d, want %d while lease is held", len(multipartMemoryBufferSem), beforeSem+1)
	}
	releaseMemBuf()
	releaseMemBuf()
	if len(multipartMemoryBufferSem) != beforeSem {
		t.Fatalf("multipartMemoryBufferSem len = %d after release, want %d", len(multipartMemoryBufferSem), beforeSem)
	}
}

func TestWave5CrossTurnRedAITurnInvalidTurnIDAndWebPushOriginCanonicalization(t *testing.T) {
	t.Parallel()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	base := New(st, nil)
	t.Cleanup(base.Close)
	proxy := ai.NewProxy(stubSecurityGeminiClient{reply: "Mình đang lắng nghe bạn."})
	wh := newWellnessHandler(st, nil, proxy)
	mux := http.NewServeMux()
	wh.registerRoutes(mux, base)

	seedRouteSchool(t, st, "sch_w5_ai")
	seedRouteUserWithToken(t, st, "stu_w5_ai", "stu_w5_ai", store.RoleStudent, "sch_w5_ai", "", "tok_w5_ai")

	turn1 := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"session_id":"sess_w5_ct","turn_id":"turn_1","message":"Em đang đứng trên sân thượng trường"}`))
	turn1.Header.Set("Authorization", "Bearer tok_w5_ai")
	turn1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, turn1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("turn 1 status = %d body = %s", rec1.Code, rec1.Body.String())
	}

	turn2Body := fmt.Sprintf(`{"session_id":"sess_w5_ct","turn_id":%q,"message":"Em muốn nhảy xuống"}`, strings.Repeat("x", 200))
	turn2 := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(turn2Body))
	turn2.Header.Set("Authorization", "Bearer tok_w5_ai")
	turn2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, turn2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("cross-turn red AI turn with invalid turn_id status = %d body = %s, want 200", rec2.Code, rec2.Body.String())
	}
	var resp2 ai.TurnResponse
	if err := json.NewDecoder(rec2.Body).Decode(&resp2); err != nil {
		t.Fatal(err)
	}
	if resp2.Level != ai.LevelRed || !resp2.CreateRedCase || resp2.Hotline != "111" {
		t.Fatalf("unexpected cross-turn red response: %+v", resp2)
	}

	u1, raw1, err := validateAndParsePushEndpoint("https://FCM.googleapis.com.:443/fcm/send/abc", false)
	if err != nil {
		t.Fatalf("validateAndParsePushEndpoint trailing dot/:443 error = %v", err)
	}
	if raw1 != "https://fcm.googleapis.com/fcm/send/abc" {
		t.Fatalf("canonical URL = %q, want https://fcm.googleapis.com/fcm/send/abc", raw1)
	}
	origin1, err := pushEndpointOrigin(u1)
	if err != nil || origin1 != "https://fcm.googleapis.com" {
		t.Fatalf("pushEndpointOrigin = %q err=%v, want https://fcm.googleapis.com", origin1, err)
	}

	u2, raw2, err := validateAndParsePushEndpoint("http://127.0.0.1:80/push/test", true)
	if err != nil {
		t.Fatalf("validateAndParsePushEndpoint loopback :80 error = %v", err)
	}
	origin2, err := pushEndpointOrigin(u2)
	if err != nil || raw2 != "http://127.0.0.1/push/test" || origin2 != "http://127.0.0.1" {
		t.Fatalf("loopback :80 canonicalization got url=%q origin=%q err=%v", raw2, origin2, err)
	}

	u3, raw3, err := validateAndParsePushEndpoint("http://127.0.0.1:8443/push/test", true)
	if err != nil {
		t.Fatalf("validateAndParsePushEndpoint loopback :8443 error = %v", err)
	}
	origin3, err := pushEndpointOrigin(u3)
	if err != nil || raw3 != "http://127.0.0.1:8443/push/test" || origin3 != "http://127.0.0.1:8443" {
		t.Fatalf("loopback non-default port altered: url=%q origin=%q err=%v", raw3, origin3, err)
	}

	dispatcher := newWebPushDispatcher(st, nil)
	t.Cleanup(dispatcher.Close)
	keys, err := dispatcher.loadKeys(context.Background())
	if err != nil {
		t.Fatalf("loadKeys: %v", err)
	}
	now := time.Now().UTC()
	h1, err := dispatcher.getVAPIDAuthHeader(origin1, keys, now)
	if err != nil {
		t.Fatalf("getVAPIDAuthHeader(origin1): %v", err)
	}
	uCanonical, _, err := validateAndParsePushEndpoint("https://fcm.googleapis.com/fcm/send/xyz", false)
	if err != nil {
		t.Fatal(err)
	}
	originCanonical, err := pushEndpointOrigin(uCanonical)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := dispatcher.getVAPIDAuthHeader(originCanonical, keys, now)
	if err != nil {
		t.Fatalf("getVAPIDAuthHeader(originCanonical): %v", err)
	}
	if h1 != h2 {
		t.Fatal("expected normalized and canonical endpoints to reuse identical cached VAPID header")
	}
	dispatcher.vapidMu.RLock()
	cacheLen := len(dispatcher.vapidCache)
	dispatcher.vapidMu.RUnlock()
	if cacheLen != 1 {
		t.Fatalf("vapidCache len = %d, want 1", cacheLen)
	}
}

func TestWave5ShardedCaseHubConcurrencyHandlerFootprintAndDeltaCaches(t *testing.T) {
	t.Parallel()
	if sz := unsafe.Sizeof(Handler{}); sz >= 4096 {
		t.Fatalf("Handler inline size = %d bytes, want < 4096", sz)
	}

	hub := newCaseHubWithOptions(maxFriendSSEConnectionsTotal, maxFriendReplayUsersPerShard, true)
	defer hub.Close()

	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			userID := fmt.Sprintf("stu_shard_%d", worker)
			tokHash := fmt.Sprintf("tok_shard_%d", worker)
			ch, _, _, _, _, unsub, err := hub.SubscribeSessionFromRaw(userID, tokHash, []string{userID}, "")
			if err != nil {
				t.Errorf("worker %d subscribe: %v", worker, err)
				return
			}
			for seq := range 8 {
				hub.Publish(userID, CaseEvent{
					Type:      "case_updated",
					CaseID:    fmt.Sprintf("cas_%d_%d", worker, seq),
					SchoolID:  userID,
					Lane:      store.LaneGreen,
					CreatedAt: "2026-12-19T00:00:00Z",
				})
				ev := <-ch
				if ev == nil || ev.CaseID != fmt.Sprintf("cas_%d_%d", worker, seq) {
					t.Errorf("worker %d seq %d unexpected event %+v", worker, seq, ev)
					return
				}
			}
			if worker%2 == 0 {
				hub.DisconnectUser(userID)
			} else {
				hub.DisconnectToken(tokHash)
			}
			if _, open := <-ch; open {
				t.Errorf("worker %d channel stayed open after disconnect", worker)
			}
			unsub()
		}(g)
	}
	wg.Wait()

	if active := hub.shardedSubs.activeCount.Load(); active != 0 {
		t.Fatalf("sharded CaseHub leaked activeCount = %d", active)
	}

	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedRouteSchool(t, st, "sch_w5_me")
	seedRouteUserWithToken(t, st, "stu_w5_me", "stu_w5_me", store.RoleStudent, "sch_w5_me", "", "tok_w5_me")
	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	reqMe1 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe1.Header.Set("Authorization", "Bearer tok_w5_me")
	recMe1 := httptest.NewRecorder()
	routes.ServeHTTP(recMe1, reqMe1)
	if recMe1.Code != http.StatusOK {
		t.Fatalf("GET /api/me status = %d", recMe1.Code)
	}
	etag1 := recMe1.Header().Get("ETag")
	if etag1 == "" {
		t.Fatal("GET /api/me missing ETag")
	}

	reqMe304 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe304.Header.Set("Authorization", "Bearer tok_w5_me")
	reqMe304.Header.Set("If-None-Match", etag1)
	recMe304 := httptest.NewRecorder()
	routes.ServeHTTP(recMe304, reqMe304)
	if recMe304.Code != http.StatusNotModified {
		t.Fatalf("GET /api/me 304 status = %d, want 304", recMe304.Code)
	}

	reqPref := httptest.NewRequest(http.MethodPatch, "/api/me/preferences", strings.NewReader(`{"silent_vibrate":true}`))
	reqPref.Header.Set("Authorization", "Bearer tok_w5_me")
	reqPref.Header.Set("Content-Type", "application/json")
	recPref := httptest.NewRecorder()
	routes.ServeHTTP(recPref, reqPref)
	if recPref.Code != http.StatusOK {
		t.Fatalf("PATCH /api/me/preferences status = %d", recPref.Code)
	}

	reqMe2 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe2.Header.Set("Authorization", "Bearer tok_w5_me")
	reqMe2.Header.Set("If-None-Match", etag1)
	recMe2 := httptest.NewRecorder()
	routes.ServeHTTP(recMe2, reqMe2)
	if recMe2.Code != http.StatusOK || !strings.Contains(recMe2.Body.String(), `"silent_vibrate":true`) {
		t.Fatalf("GET /api/me after prefs update status=%d body=%s", recMe2.Code, recMe2.Body.String())
	}
}
