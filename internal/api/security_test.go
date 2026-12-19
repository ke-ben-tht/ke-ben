package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keben/internal/ai"
	"keben/internal/safety"
	"keben/internal/store"

	"golang.org/x/crypto/bcrypt"
)

type stubSecurityGeminiClient struct {
	reply string
}

func (c stubSecurityGeminiClient) Generate(_ context.Context, _ string, _ []ai.Message, _ string) (string, error) {
	return c.reply, nil
}

func TestSecurityHeadersOnAPINotFoundAndSSE(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, _, err := st.CreateSchool(ctx, "THPT Security Headers", store.SchoolLevelTHPT, 0, 0, "SECHDR1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "cns.sechdr", "Security Counselor", "secret123", store.RoleCounselor, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, []string{school.ID}); err != nil {
		t.Fatal(err)
	}
	_, counselorToken, err := st.Login(ctx, "cns.sechdr", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	h := NewWithConfig(st, nil, Config{
		TrustedProxies:    []string{"127.0.0.1/32"},
		TrustedProxiesSet: true,
	})
	t.Cleanup(h.Close)
	routes := h.Routes()

	assertBaselineHeaders := func(t *testing.T, res *httptest.ResponseRecorder, label string) {
		t.Helper()
		checks := map[string]string{
			"X-Content-Type-Options":       "nosniff",
			"X-Frame-Options":              "DENY",
			"Referrer-Policy":              "no-referrer",
			"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
			"Permissions-Policy":           "camera=(), microphone=(), geolocation=()",
			"Cross-Origin-Opener-Policy":   "same-origin",
			"Cross-Origin-Resource-Policy": "same-origin",
		}
		for headerName, want := range checks {
			if got := res.Header().Get(headerName); got != want {
				t.Fatalf("%s header %s = %q, want %q", label, headerName, got, want)
			}
		}
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	healthReq.RemoteAddr = "127.0.0.1:43210"
	healthReq.Header.Set("X-Forwarded-Proto", "https")
	healthRes := httptest.NewRecorder()
	routes.ServeHTTP(healthRes, healthReq)
	if healthRes.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", healthRes.Code)
	}
	assertBaselineHeaders(t, healthRes, "healthz")
	if got := healthRes.Header().Get("Strict-Transport-Security"); got == "" {
		t.Fatal("expected HSTS header for trusted proxy https request")
	}

	spoofReq := httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	spoofReq.RemoteAddr = "198.51.100.20:12345"
	spoofReq.Header.Set("X-Forwarded-Proto", "https")
	spoofRes := httptest.NewRecorder()
	routes.ServeHTTP(spoofRes, spoofReq)
	if spoofRes.Code != http.StatusNotFound {
		t.Fatalf("missing route status = %d, want 404", spoofRes.Code)
	}
	assertBaselineHeaders(t, spoofRes, "404")
	if got := spoofRes.Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("unexpected HSTS header for untrusted spoofed request: %q", got)
	}

	sseCtx, cancelSSE := context.WithCancel(context.Background())
	sseReq := httptest.NewRequest(http.MethodGet, "/api/counselor/events", nil).WithContext(sseCtx)
	sseReq.Header.Set("Authorization", "Bearer "+counselorToken)
	sseRes := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		routes.ServeHTTP(sseRes, sseReq)
		close(done)
	}()
	time.Sleep(30 * time.Millisecond)
	cancelSSE()
	<-done
	assertBaselineHeaders(t, sseRes, "sse")
}

func TestCounselorSSERevocationAndConnectionLimit(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	schoolA, _, err := st.CreateSchool(ctx, "THPT SSE Revoke A", store.SchoolLevelTHPT, 0, 0, "SSEREV1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	schoolB, _, err := st.CreateSchool(ctx, "THPT SSE Revoke B", store.SchoolLevelTHPT, 0, 0, "SSEREV2", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "adm.sserev", "Admin", "secret123", store.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, "adm.sserev", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "cns.sserev", "Counselor", "secret123", store.RoleCounselor, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, []string{schoolA.ID}); err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	h.cases.keepaliveInterval = 40 * time.Millisecond
	t.Cleanup(h.Close)

	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	openSSE := func(token string) (*http.Response, chan error) {
		t.Helper()
		req, reqErr := http.NewRequest(http.MethodGet, srv.URL+"/api/counselor/events", nil)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, doErr := srv.Client().Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			t.Fatalf("SSE open status = %d, want 200", resp.StatusCode)
		}
		reader := bufio.NewReader(resp.Body)
		firstLine, readErr := reader.ReadString('\n')
		if readErr != nil || !strings.HasPrefix(firstLine, ": connected") {
			_ = resp.Body.Close()
			t.Fatalf("expected connected frame, got %q err=%v", firstLine, readErr)
		}
		closedCh := make(chan error, 1)
		go func() {
			for {
				if _, lineErr := reader.ReadString('\n'); lineErr != nil {
					closedCh <- lineErr
					return
				}
			}
		}()
		return resp, closedCh
	}

	waitClosed := func(label string, closedCh <-chan error, resp *http.Response) {
		t.Helper()
		defer resp.Body.Close()
		select {
		case <-closedCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("expected SSE stream to close after %s", label)
		}
	}

	postJSON := func(method, path, token, body string, wantStatus int) {
		t.Helper()
		req, reqErr := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, doErr := srv.Client().Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		defer resp.Body.Close()
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s status = %d, want %d", method, path, resp.StatusCode, wantStatus)
		}
	}

	_, token1, err := st.Login(ctx, "cns.sserev", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	resp1, closed1 := openSSE(token1)
	postJSON(http.MethodPost, "/api/auth/logout", token1, `{}`, http.StatusOK)
	waitClosed("logout", closed1, resp1)

	_, token2, err := st.Login(ctx, "cns.sserev", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	resp2, closed2 := openSSE(token2)
	postJSON(http.MethodPut, "/api/admin/users/"+counselor.ID+"/schools", adminToken, fmt.Sprintf(`{"school_ids":[%q]}`, schoolB.ID), http.StatusOK)
	waitClosed("school reassignment", closed2, resp2)

	resp3, closed3 := openSSE(token2)
	postJSON(http.MethodPost, "/api/admin/users/"+counselor.ID+"/reset-password", adminToken, `{"password":"newpassword123"}`, http.StatusOK)
	waitClosed("password reset", closed3, resp3)

	_, token4, err := st.Login(ctx, "cns.sserev", "newpassword123")
	if err != nil {
		t.Fatal(err)
	}
	resp4, closed4 := openSSE(token4)
	postJSON(http.MethodPatch, "/api/admin/users/"+counselor.ID+"/status", adminToken, `{"status":"disabled"}`, http.StatusOK)
	waitClosed("admin disable", closed4, resp4)

	postJSON(http.MethodPatch, "/api/admin/users/"+counselor.ID+"/status", adminToken, `{"status":"active"}`, http.StatusOK)
	_, token5, err := st.Login(ctx, "cns.sserev", "newpassword123")
	if err != nil {
		t.Fatal(err)
	}
	resp5, closed5 := openSSE(token5)
	if err := st.Logout(ctx, token5); err != nil {
		t.Fatal(err)
	}
	waitClosed("out-of-band token revocation on keepalive", closed5, resp5)

	_, limitToken, err := st.Login(ctx, "cns.sserev", "newpassword123")
	if err != nil {
		t.Fatal(err)
	}
	opened := make([]*http.Response, 0, maxSSEConnectionsPerUser)
	defer func() {
		for _, resp := range opened {
			_ = resp.Body.Close()
		}
	}()
	for idx := 0; idx < maxSSEConnectionsPerUser; idx++ {
		resp, _ := openSSE(limitToken)
		opened = append(opened, resp)
	}

	excessReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/counselor/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	excessReq.Header.Set("Authorization", "Bearer "+limitToken)
	excessRes, err := srv.Client().Do(excessReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = excessRes.Body.Close()
	if excessRes.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("excess SSE stream status = %d, want 429", excessRes.StatusCode)
	}
}

func TestRedAlertDispatcherBlocksRedirectsAndRedactsSecretURL(t *testing.T) {
	t.Parallel()
	var targetHits atomic.Int32
	targetServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(targetServer.Close)

	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, targetServer.URL+"/internal-secret", http.StatusFound)
	}))
	t.Cleanup(redirectServer.Close)

	dispatcher := NewRedAlertDispatcher(redirectServer.URL+"/hook/secret-token-123", nil)
	dispatcher.SetRetryDelays([]time.Duration{})
	if err := dispatcher.Dispatch(context.Background(), store.Case{CaseCode: "KB-REDIR", Lane: store.LaneRed}); err == nil {
		t.Fatal("expected redirect response to fail without following")
	}
	if hits := targetHits.Load(); hits != 0 {
		t.Fatalf("redirect target received %d hits, want 0", hits)
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	deadServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	deadURL := deadServer.URL + "/webhooks/secret-path-token?api_key=super-secret-value"
	deadServer.Close()

	failingDispatcher := NewRedAlertDispatcher(deadURL, logger)
	failingDispatcher.SetRetryDelays([]time.Duration{})
	dispatchErr := failingDispatcher.Dispatch(context.Background(), store.Case{CaseCode: "KB-SECRET", Lane: store.LaneRed})
	if dispatchErr == nil {
		t.Fatal("expected error for unreachable webhook")
	}
	for _, secret := range []string{"secret-path-token", "super-secret-value"} {
		if strings.Contains(dispatchErr.Error(), secret) {
			t.Fatalf("returned error leaked webhook secret %q: %v", secret, dispatchErr)
		}
		if strings.Contains(logBuf.String(), secret) {
			t.Fatalf("server logs leaked webhook secret %q: %s", secret, logBuf.String())
		}
	}

	invalidDispatcher := NewRedAlertDispatcher("file:///etc/passwd", nil)
	if err := invalidDispatcher.Dispatch(context.Background(), store.Case{CaseCode: "KB-BADSCHEME", Lane: store.LaneRed}); err == nil {
		t.Fatal("expected non-http(s) webhook scheme to fail")
	}
}

func TestRateLimitGlobalAccountPreferencesAndCrisisBounds(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Rate Security", store.SchoolLevelTHPT, 0, 0, "RATESEC1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student.ratesec",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatal(err)
	}
	fastHash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `UPDATE users SET pass_hash = ? WHERE id = ?`, string(fastHash), student.ID)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	createdCase, err := st.CreateCase(ctx, student, store.CreateCaseInput{
		Category:    store.CategoryOther,
		Description: "Case for crisis rate limit test",
	})
	if err != nil {
		t.Fatal(err)
	}

	proxy := ai.NewProxy(stubSecurityGeminiClient{reply: "Mình đang lắng nghe bạn."})
	h := NewWithConfig(st, nil, Config{AIProxy: proxy})
	t.Cleanup(h.Close)
	routes := h.Routes()

	for attempt := 0; attempt < loginAccountGlobalAttemptsPerMinute; attempt++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"student.ratesec","password":"wrongpassword"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:12345", (attempt%200)+1)
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("distributed attempt %d status = %d, want 401", attempt+1, res.Code)
		}
	}
	blockedLoginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"student.ratesec","password":"wrongpassword"}`))
	blockedLoginReq.Header.Set("Content-Type", "application/json")
	blockedLoginReq.RemoteAddr = "203.0.113.99:12345"
	blockedLoginRes := httptest.NewRecorder()
	routes.ServeHTTP(blockedLoginRes, blockedLoginReq)
	if blockedLoginRes.Code != http.StatusTooManyRequests {
		t.Fatalf("distributed brute-force over global account cap status = %d, want 429", blockedLoginRes.Code)
	}

	for attempt := 0; attempt < preferencesUserAttemptsPerMinute; attempt++ {
		req := httptest.NewRequest(http.MethodPatch, "/api/me/preferences", strings.NewReader(`{"silent_vibrate":true}`))
		req.Header.Set("Authorization", "Bearer "+studentToken)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("preferences attempt %d status = %d, want 200", attempt+1, res.Code)
		}
	}
	blockedPrefReq := httptest.NewRequest(http.MethodPatch, "/api/me/preferences", strings.NewReader(`{"silent_vibrate":false}`))
	blockedPrefReq.Header.Set("Authorization", "Bearer "+studentToken)
	blockedPrefReq.Header.Set("Content-Type", "application/json")
	blockedPrefRes := httptest.NewRecorder()
	routes.ServeHTTP(blockedPrefRes, blockedPrefReq)
	if blockedPrefRes.Code != http.StatusTooManyRequests {
		t.Fatalf("preferences over limit status = %d, want 429", blockedPrefRes.Code)
	}

	for attempt := 0; attempt < caseMessageCrisisUserAttemptsPerMinute; attempt++ {
		body := fmt.Sprintf(`{"body":"mình muốn tự tử ngay bây giờ %d"}`, attempt)
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/messages", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+studentToken)
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.40:5555"
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != http.StatusCreated {
			t.Fatalf("crisis case message %d status = %d, want 201: %s", attempt+1, res.Code, res.Body.String())
		}
	}
	blockedCrisisMsgReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/messages", strings.NewReader(`{"body":"mình muốn tự tử ngay bây giờ flood"}`))
	blockedCrisisMsgReq.Header.Set("Authorization", "Bearer "+studentToken)
	blockedCrisisMsgReq.Header.Set("Content-Type", "application/json")
	blockedCrisisMsgReq.RemoteAddr = "198.51.100.40:5555"
	blockedCrisisMsgRes := httptest.NewRecorder()
	routes.ServeHTTP(blockedCrisisMsgRes, blockedCrisisMsgReq)
	if blockedCrisisMsgRes.Code != http.StatusTooManyRequests {
		t.Fatalf("crisis case message over cap status = %d, want 429", blockedCrisisMsgRes.Code)
	}

	for attempt := 0; attempt < aiTurnRedUserAttemptsPerMinute; attempt++ {
		body := fmt.Sprintf(`{"message":"mình muốn tự tử %d"}`, attempt)
		req := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+studentToken)
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.41:5555"
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("red AI turn %d status = %d, want 200: %s", attempt+1, res.Code, res.Body.String())
		}
	}
	blockedRedAIReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"message":"mình muốn tự tử flood"}`))
	blockedRedAIReq.Header.Set("Authorization", "Bearer "+studentToken)
	blockedRedAIReq.Header.Set("Content-Type", "application/json")
	blockedRedAIReq.RemoteAddr = "198.51.100.41:5555"
	blockedRedAIRes := httptest.NewRecorder()
	routes.ServeHTTP(blockedRedAIRes, blockedRedAIReq)
	if blockedRedAIRes.Code != http.StatusTooManyRequests {
		t.Fatalf("red AI turn over cap status = %d, want 429", blockedRedAIRes.Code)
	}
}

func TestAdminDisableAndResetClearAISessions(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT AI Clear", store.SchoolLevelTHPT, 0, 0, "AICLR1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "adm.aiclr", "Admin", "secret123", store.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, "adm.aiclr", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student.aiclr",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatal(err)
	}

	proxy := ai.NewProxy(stubSecurityGeminiClient{reply: "Mình nghe bạn chia sẻ rồi."})
	h := NewWithConfig(st, nil, Config{AIProxy: proxy})
	t.Cleanup(h.Close)
	routes := h.Routes()

	turnReq := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"session_id":"sess-a","message":"Hôm nay mình hơi mệt"}`))
	turnReq.Header.Set("Authorization", "Bearer "+studentToken)
	turnReq.Header.Set("Content-Type", "application/json")
	turnRes := httptest.NewRecorder()
	routes.ServeHTTP(turnRes, turnReq)
	if turnRes.Code != http.StatusOK {
		t.Fatalf("ai turn status = %d, want 200: %s", turnRes.Code, turnRes.Body.String())
	}
	if got := proxy.SessionStore().Len(); got != 1 {
		t.Fatalf("session count before disable = %d, want 1", got)
	}

	disableReq := httptest.NewRequest(http.MethodPatch, "/api/admin/users/"+student.ID+"/status", strings.NewReader(`{"status":"disabled"}`))
	disableReq.Header.Set("Authorization", "Bearer "+adminToken)
	disableReq.Header.Set("Content-Type", "application/json")
	disableRes := httptest.NewRecorder()
	routes.ServeHTTP(disableRes, disableReq)
	if disableRes.Code != http.StatusOK {
		t.Fatalf("disable status = %d, want 200: %s", disableRes.Code, disableRes.Body.String())
	}
	if got := proxy.SessionStore().Len(); got != 0 {
		t.Fatalf("session count after disable = %d, want 0", got)
	}
}

func TestAttachmentRejectsDangerousAndMalformedMIMETypes(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT MIME Check", store.SchoolLevelTHPT, 0, 0, "MIMESEC1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student.mimesec",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatal(err)
	}
	createdCase, err := st.CreateCase(ctx, student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "MIME validation test",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	validHashSum := sha256.Sum256([]byte("payload"))
	validHash := hex.EncodeToString(validHashSum[:])

	rejectedMIMEs := []string{
		"text/html",
		"image/svg+xml",
		"application/javascript",
		"application/xhtml+xml",
		"image/png\r\nX-Injected: evil",
		"not-a-valid-mime",
	}
	for _, badMIME := range rejectedMIMEs {
		payload, _ := json.Marshal(map[string]any{
			"mime_type":   badMIME,
			"sha256_hash": validHash,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+studentToken)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("mime %q status = %d, want 400: %s", badMIME, res.Code, res.Body.String())
		}
	}

	okPayload, _ := json.Marshal(map[string]any{
		"mime_type":   "IMAGE/PNG; charset=binary",
		"sha256_hash": validHash,
	})
	okReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", bytes.NewReader(okPayload))
	okReq.Header.Set("Authorization", "Bearer "+studentToken)
	okReq.Header.Set("Content-Type", "application/json")
	okRes := httptest.NewRecorder()
	routes.ServeHTTP(okRes, okReq)
	if okRes.Code != http.StatusCreated {
		t.Fatalf("normalized image/png status = %d, want 201: %s", okRes.Code, okRes.Body.String())
	}
	var createdAtt store.CaseAttachment
	if err := json.Unmarshal(okRes.Body.Bytes(), &createdAtt); err != nil {
		t.Fatal(err)
	}
	if createdAtt.MIMEType != "image/png" {
		t.Fatalf("normalized mime_type = %q, want image/png", createdAtt.MIMEType)
	}
}

func TestValidateWebhookURLRejectsEmptyHostAndBadScheme(t *testing.T) {
	t.Parallel()
	if got, err := validateWebhookURL(""); err != nil || got != "" {
		t.Fatalf("empty webhook url = (%q, %v), want (\"\", nil)", got, err)
	}
	for _, bad := range []string{
		"ftp://example.com/hook",
		"javascript:alert(1)",
		"https:///only-path",
		"https://user:secret@hooks.example.com/notify",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[fe80::1]/hook",
		"http://0.0.0.0:8080/hook",
	} {
		if _, err := validateWebhookURL(bad); err == nil {
			t.Fatalf("validateWebhookURL(%q) succeeded, want error", bad)
		}
	}
	if got, err := validateWebhookURL("https://hooks.example.com/notify"); err != nil || got != "https://hooks.example.com/notify" {
		t.Fatalf("valid webhook url = (%q, %v), want exact match", got, err)
	}
	frame := string(buildSSEWireFrame(7, "case_message\r\nevent: forged", []byte(`{"ok":true}`)))
	if strings.Contains(frame, "\nevent: forged") || !strings.Contains(frame, "event: case_messageevent: forged\n") {
		t.Fatalf("buildSSEWireFrame failed to strip injected CRLF: %q", frame)
	}
	errWrapped := sanitizeWebhookError(errors.New("plain failure"))
	if errWrapped == nil || errWrapped.Error() != "plain failure" {
		t.Fatalf("sanitizeWebhookError plain = %v", errWrapped)
	}
}

func TestSecurityRateLimitIsolationAttachmentSniffingPreferencesAndAdminCap(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Hardened Security", store.SchoolLevelTHPT, 0, 0, "HARDSEC1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "adm.hardsec", "Admin", "secret123", store.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, "adm.hardsec", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student.hardsec",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatal(err)
	}
	createdCase, err := st.CreateCase(ctx, student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Hardening test case",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	victimAccountKey := "login-account:student.hardsec"
	for range loginAccountGlobalAttemptsPerMinute {
		if !h.allowPublicAttemptKey(victimAccountKey, loginAccountGlobalAttemptsPerMinute) {
			t.Fatal("expected initial victim account attempts within cap")
		}
	}
	if !h.allowAttemptKey("preferences-user:"+student.ID, preferencesUserAttemptsPerMinute) {
		t.Fatal("expected initial authenticated bucket")
	}

	publicBeforeInvalid, _ := h.publicRateLimiterStats()
	for idx := range 20 {
		invalidReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(fmt.Sprintf(`{"username":"bad!user %d","password":"wrongpassword"}`, idx)))
		invalidReq.Header.Set("Content-Type", "application/json")
		invalidReq.RemoteAddr = "198.51.100.77:12345"
		invalidRes := httptest.NewRecorder()
		routes.ServeHTTP(invalidRes, invalidReq)
		if invalidRes.Code != http.StatusUnauthorized {
			t.Fatalf("invalid username login status = %d, want 401", invalidRes.Code)
		}
	}
	publicAfterInvalid, _ := h.publicRateLimiterStats()
	if publicAfterInvalid > publicBeforeInvalid+1 {
		t.Fatalf("invalid usernames allocated public buckets: before=%d after=%d", publicBeforeInvalid, publicAfterInvalid)
	}

	for idx := range maxRateLimitBuckets + 2000 {
		noiseKey := fmt.Sprintf("login-account:flood%06d", idx)
		h.allowPublicAttemptKey(noiseKey, loginAccountGlobalAttemptsPerMinute)
	}
	if h.allowPublicAttemptKey(victimAccountKey, loginAccountGlobalAttemptsPerMinute) {
		t.Fatal("flood of 1-hit usernames evicted active brute-force target bucket")
	}
	authMapLen, _ := h.rateLimiterStats()
	if authMapLen != 1 {
		t.Fatalf("public rate-limit flood polluted authenticated limiter: count=%d want=1", authMapLen)
	}

	uploadMultipart := func(claimedMIME string, content []byte, sensitive bool) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("mime_type", claimedMIME)
		if sensitive {
			_ = writer.WriteField("sensitive_under_18", "true")
		}
		part, partErr := writer.CreateFormFile("file", "evidence.png")
		if partErr != nil {
			t.Fatal(partErr)
		}
		if _, writeErr := part.Write(content); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := writer.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &body)
		req.Header.Set("Authorization", "Bearer "+studentToken)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		return res
	}

	disguisedPayloads := []struct {
		name    string
		content []byte
	}{
		{"html", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`)},
		{"elf", append([]byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0}, make([]byte, 56)...)},
	}
	for _, tc := range disguisedPayloads {
		res := uploadMultipart("image/png", tc.content, false)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("disguised %s payload status = %d, want 400: %s", tc.name, res.Code, res.Body.String())
		}
	}

	sensitiveRes := uploadMultipart("image/png", []byte("<html>sensitive-report-evidence</html>"), true)
	if sensitiveRes.Code != http.StatusCreated {
		t.Fatalf("sensitive under-18 attachment status = %d, want 201: %s", sensitiveRes.Code, sensitiveRes.Body.String())
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "evidence", createdCase.ID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected no evidence file staged on disk for blocked or sensitive uploads, statErr=%v", statErr)
	}

	for _, badPrefBody := range []string{
		`{"quick_report_label":"Safe\r\nInjected"}`,
		"{\"ai_nickname\":\"Safe\u202EName\"}",
	} {
		prefReq := httptest.NewRequest(http.MethodPatch, "/api/me/preferences", strings.NewReader(badPrefBody))
		prefReq.Header.Set("Authorization", "Bearer "+studentToken)
		prefReq.Header.Set("Content-Type", "application/json")
		prefRes := httptest.NewRecorder()
		routes.ServeHTTP(prefRes, prefReq)
		if prefRes.Code != http.StatusBadRequest {
			t.Fatalf("forbidden preference body %q status = %d, want 400", badPrefBody, prefRes.Code)
		}
	}

	for attempt := 0; attempt < adminWriteUserAttemptsPerMinute; attempt++ {
		adminReq := httptest.NewRequest(http.MethodPatch, "/api/admin/users/"+student.ID+"/status", strings.NewReader(`{"status":"active"}`))
		adminReq.Header.Set("Authorization", "Bearer "+adminToken)
		adminReq.Header.Set("Content-Type", "application/json")
		adminRes := httptest.NewRecorder()
		routes.ServeHTTP(adminRes, adminReq)
		if adminRes.Code != http.StatusOK {
			t.Fatalf("admin write attempt %d status = %d, want 200", attempt+1, adminRes.Code)
		}
	}
	limitedAdminReq := httptest.NewRequest(http.MethodPatch, "/api/admin/users/"+student.ID+"/status", strings.NewReader(`{"status":"active"}`))
	limitedAdminReq.Header.Set("Authorization", "Bearer "+adminToken)
	limitedAdminReq.Header.Set("Content-Type", "application/json")
	limitedAdminRes := httptest.NewRecorder()
	routes.ServeHTTP(limitedAdminRes, limitedAdminReq)
	if limitedAdminRes.Code != http.StatusTooManyRequests {
		t.Fatalf("admin write over cap status = %d, want 429", limitedAdminRes.Code)
	}
}

func TestJSONStrictnessAdminFilterWriteJSONAndGzipQuality(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, invite, err := st.CreateSchool(ctx, "THPT Strict", store.SchoolLevelTHPT, 240, 1440, "STR1234", 50, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	adminUser, err := st.CreateStaffUser(ctx, "admin.strict", "Admin", "secret123", store.RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, adminUser.Username, "secret123")
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateCounselorForSchool(ctx, "coun.strict", "Cô Mai", "secret123", school.ID)
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.strict",
		Password:   "secret123",
		Name:       "An",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	for _, tc := range []struct {
		method string
		path   string
		token  string
		body   string
	}{
		{http.MethodPost, "/api/cases", studentToken, `null`},
		{http.MethodPost, "/api/cases", studentToken, `{"category":"other","unknown_field":1}`},
		{http.MethodPost, "/api/assessments/who5", studentToken, `{"q1":3,"q2":3,"q3":3,"q4":3}`},
		{http.MethodPut, "/api/admin/users/" + counselor.ID + "/schools", adminToken, `{}`},
		{http.MethodGet, "/api/admin/users?role=bogus", adminToken, ``},
	} {
		var bodyReader *strings.Reader
		if tc.body != "" {
			bodyReader = strings.NewReader(tc.body)
		} else {
			bodyReader = strings.NewReader("")
		}
		req := httptest.NewRequest(tc.method, tc.path, bodyReader)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s %s body=%s status = %d, want 400 (resp=%s)", tc.method, tc.path, tc.body, res.Code, res.Body.String())
		}
	}

	clearReq := httptest.NewRequest(http.MethodPut, "/api/admin/users/"+counselor.ID+"/schools", strings.NewReader(`{"school_ids":[]}`))
	clearReq.Header.Set("Authorization", "Bearer "+adminToken)
	clearReq.Header.Set("Content-Type", "application/json")
	clearRes := httptest.NewRecorder()
	routes.ServeHTTP(clearRes, clearReq)
	if clearRes.Code != http.StatusOK {
		t.Fatalf("explicit empty school_ids status = %d, want 200 (%s)", clearRes.Code, clearRes.Body.String())
	}

	filterReq := httptest.NewRequest(http.MethodGet, "/api/admin/users?role=counselor", nil)
	filterReq.Header.Set("Authorization", "Bearer "+adminToken)
	filterRes := httptest.NewRecorder()
	routes.ServeHTTP(filterRes, filterReq)
	if filterRes.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/users?role=counselor status = %d, want 200", filterRes.Code)
	}
	var filtered []store.AdminManagedUser
	if err := json.Unmarshal(filterRes.Body.Bytes(), &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ID != counselor.ID {
		t.Fatalf("unexpected filtered admin users: %+v", filtered)
	}

	beforePrefLogs, err := st.ListAuditLogs(ctx, "user", student.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	emptyPrefReq := httptest.NewRequest(http.MethodPatch, "/api/me/preferences", strings.NewReader(`{}`))
	emptyPrefReq.Header.Set("Authorization", "Bearer "+studentToken)
	emptyPrefReq.Header.Set("Content-Type", "application/json")
	emptyPrefRes := httptest.NewRecorder()
	routes.ServeHTTP(emptyPrefRes, emptyPrefReq)
	if emptyPrefRes.Code != http.StatusOK {
		t.Fatalf("empty PATCH /api/me/preferences status = %d, want 200", emptyPrefRes.Code)
	}
	afterPrefLogs, err := st.ListAuditLogs(ctx, "user", student.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterPrefLogs) != len(beforePrefLogs) {
		t.Fatalf("empty PATCH /api/me/preferences created spurious audit log")
	}

	badRec := httptest.NewRecorder()
	writeJSON(badRec, http.StatusOK, map[string]any{"bad": math.NaN()})
	if badRec.Code != http.StatusInternalServerError || !strings.Contains(badRec.Body.String(), `"internal error"`) {
		t.Fatalf("writeJSON encode failure = %d %q, want 500 JSON error", badRec.Code, badRec.Body.String())
	}

	for _, hdr := range []string{"gzip;q=NaN", "gzip;q=Inf", "gzip;q=-0.5", "gzip;q=1.5"} {
		gReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		gReq.Header.Set("Accept-Encoding", hdr)
		if acceptsGzip(gReq) {
			t.Fatalf("acceptsGzip(%q) = true, want false", hdr)
		}
	}
}

func TestLatentOnlyDuplicateBurstAndSSEPostSubscribeAuth(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, invite, err := st.CreateSchool(ctx, "THPT Latent", store.SchoolLevelTHPT, 240, 1440, "LAT001", 50, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.latent",
		Password:   "secret123",
		Name:       "An",
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.CreateCase(ctx, student, store.CreateCaseInput{Category: store.CategoryCyberbullying})
	if err != nil {
		t.Fatal(err)
	}

	h := NewWithConfig(st, nil, Config{
		AIProxy: ai.NewProxy(&stubSecurityGeminiClient{reply: "Mình đang lắng nghe bạn."}),
	})
	t.Cleanup(h.Close)
	now := time.Now()
	h.now = func() time.Time { return now }
	routes := h.Routes()

	latentText := "Hôm nay bạn ấy cứ dọa mình mãi"
	if analysis := safety.AnalyzeChatInput(latentText); analysis.IsRed || analysis.LatentFlags == 0 {
		t.Fatalf("expected latent-only chat signal, got %+v", analysis)
	}
	latentBody := fmt.Sprintf(`{"message":%q}`, latentText)
	req1 := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(latentBody))
	req1.Header.Set("Authorization", "Bearer "+studentToken)
	req1.Header.Set("Content-Type", "application/json")
	res1 := httptest.NewRecorder()
	routes.ServeHTTP(res1, req1)
	if res1.Code != http.StatusOK {
		t.Fatalf("first latent AI turn status = %d, want 200 (%s)", res1.Code, res1.Body.String())
	}

	reqDup := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(latentBody))
	reqDup.Header.Set("Authorization", "Bearer "+studentToken)
	reqDup.Header.Set("Content-Type", "application/json")
	resDup := httptest.NewRecorder()
	routes.ServeHTTP(resDup, reqDup)
	if resDup.Code != http.StatusTooManyRequests || !strings.Contains(resDup.Body.String(), "duplicate message") {
		t.Fatalf("duplicate latent AI turn status = %d body=%s, want 429 duplicate message", resDup.Code, resDup.Body.String())
	}

	for i := 1; i < aiTurnUserBurstLimit; i++ {
		reqN := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(fmt.Sprintf(`{"message":"Hôm nay bạn ấy cứ dọa mình lần %d"}`, i)))
		reqN.Header.Set("Authorization", "Bearer "+studentToken)
		reqN.Header.Set("Content-Type", "application/json")
		resN := httptest.NewRecorder()
		routes.ServeHTTP(resN, reqN)
		if resN.Code != http.StatusOK {
			t.Fatalf("latent AI turn %d status = %d, want 200", i, resN.Code)
		}
	}
	reqBurst := httptest.NewRequest(http.MethodPost, "/api/ai/turn", strings.NewReader(`{"message":"Hôm nay bạn ấy cứ dọa mình vượt burst"}`))
	reqBurst.Header.Set("Authorization", "Bearer "+studentToken)
	reqBurst.Header.Set("Content-Type", "application/json")
	resBurst := httptest.NewRecorder()
	routes.ServeHTTP(resBurst, reqBurst)
	if resBurst.Code != http.StatusTooManyRequests || !strings.Contains(resBurst.Body.String(), "sending too fast") {
		t.Fatalf("latent AI burst overflow status = %d body=%s, want 429 sending too fast", resBurst.Code, resBurst.Body.String())
	}

	caseLatentText := "bạn ấy cứ dọa em suốt"
	if assess := safety.AnalyzeCaseMessageText(caseLatentText); assess.Risk == safety.CaseRiskRed || assess.LatentFlags == 0 {
		t.Fatalf("expected latent-only case signal, got %+v", assess)
	}
	caseLatent := fmt.Sprintf(`{"body":%q}`, caseLatentText)
	cm1 := httptest.NewRequest(http.MethodPost, "/api/cases/"+c.ID+"/messages", strings.NewReader(caseLatent))
	cm1.Header.Set("Authorization", "Bearer "+studentToken)
	cm1.Header.Set("Content-Type", "application/json")
	cmRes1 := httptest.NewRecorder()
	routes.ServeHTTP(cmRes1, cm1)
	if cmRes1.Code != http.StatusCreated {
		t.Fatalf("first latent case message status = %d, want 201 (%s)", cmRes1.Code, cmRes1.Body.String())
	}
	cmDup := httptest.NewRequest(http.MethodPost, "/api/cases/"+c.ID+"/messages", strings.NewReader(caseLatent))
	cmDup.Header.Set("Authorization", "Bearer "+studentToken)
	cmDup.Header.Set("Content-Type", "application/json")
	cmResDup := httptest.NewRecorder()
	routes.ServeHTTP(cmResDup, cmDup)
	if cmResDup.Code != http.StatusTooManyRequests || !strings.Contains(cmResDup.Body.String(), "duplicate message") {
		t.Fatalf("duplicate latent case message status = %d body=%s, want 429 duplicate message", cmResDup.Code, cmResDup.Body.String())
	}

	counselor, err := st.CreateCounselorForSchool(ctx, "coun.sse.recheck", "TVV", "secret123", school.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, counToken, err := st.Login(ctx, counselor.Username, "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Logout(ctx, counToken); err != nil {
		t.Fatal(err)
	}
	sseReq := httptest.NewRequest(http.MethodGet, "/api/counselor/events", nil)
	sseReq.Header.Set("Authorization", "Bearer "+counToken)
	sseReq = sseReq.WithContext(context.WithValue(sseReq.Context(), userContextKey, counselor))
	sseRec := httptest.NewRecorder()
	h.cases.handleCounselorEvents(h)(sseRec, sseReq)
	if sseRec.Code != http.StatusUnauthorized {
		t.Fatalf("post-subscribe revoked token SSE status = %d, want 401", sseRec.Code)
	}
	if strings.Contains(sseRec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("revoked SSE stream must not write text/event-stream header")
	}
}

func TestWebhookIPv6ZoneIDAndPasscodeLockoutReason(t *testing.T) {
	t.Parallel()
	if !isBlockedWebhookAddr(netip.MustParseAddr("fd00:ec2::254%eth0")) {
		t.Fatal("expected IPv6 metadata address with zone ID to be blocked")
	}
	if _, err := validateWebhookURL("http://[fd00:ec2::254%25eth0]/hook"); err == nil {
		t.Fatal("expected validateWebhookURL to reject IPv6 metadata address with zone ID")
	}

	h := &Handler{}
	exactLockedRec := httptest.NewRecorder()
	h.writeStoreError(exactLockedRec, store.PasscodeLockedError{RetryAfterSeconds: 60})
	if exactLockedRec.Code != http.StatusTooManyRequests ||
		exactLockedRec.Header().Get("Retry-After") != "60" ||
		!strings.Contains(exactLockedRec.Body.String(), "passcode temporarily locked") {
		t.Fatalf("PasscodeLockedError response = %d Retry-After=%q %q, want 429 Retry-After=60 with passcode temporarily locked",
			exactLockedRec.Code, exactLockedRec.Header().Get("Retry-After"), exactLockedRec.Body.String())
	}

	lockedRec := httptest.NewRecorder()
	h.writeStoreError(lockedRec, fmt.Errorf("%w: passcode temporarily locked", store.ErrRateLimited))
	if lockedRec.Code != http.StatusTooManyRequests || !strings.Contains(lockedRec.Body.String(), "passcode temporarily locked") {
		t.Fatalf("passcode lockout response = %d %q, want 429 with passcode temporarily locked", lockedRec.Code, lockedRec.Body.String())
	}

	genericRec := httptest.NewRecorder()
	h.writeStoreError(genericRec, store.ErrRateLimited)
	if genericRec.Code != http.StatusTooManyRequests || !strings.Contains(genericRec.Body.String(), "rate limit exceeded") {
		t.Fatalf("generic rate limit response = %d %q, want 429 with rate limit exceeded", genericRec.Code, genericRec.Body.String())
	}
}

func TestRateLimitIPv6PrefixIsolationAndHotHeapFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT RLSec", store.SchoolLevelTHPT, 240, 1440, "RLSEC01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "rl_victim",
		Password:   "secret123",
		Name:       "Victim",
	}); err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return base }
	h.loginIPLimit = 4
	h.invalidAuthIPLimit = 3
	routes := h.Routes()

	reqIPv4 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqIPv4.RemoteAddr = "198.51.100.42:1000"
	reqIPv4Mapped := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqIPv4Mapped.RemoteAddr = "[::ffff:198.51.100.42]:2000"
	if got4, gotMapped := h.rateLimitClientIP(reqIPv4), h.rateLimitClientIP(reqIPv4Mapped); got4 != "198.51.100.42" || gotMapped != got4 {
		t.Fatalf("IPv4-mapped rate-limit IP mismatch: ipv4=%q mapped=%q", got4, gotMapped)
	}

	reqV6A := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqV6A.RemoteAddr = "[2001:db8:cafe:1234::1]:1111"
	reqV6B := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqV6B.RemoteAddr = "[2001:db8:cafe:1234:abcd:ef01:2345:6789]:2222"
	reqV6Other := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqV6Other.RemoteAddr = "[2001:db8:cafe:5678::1]:3333"
	if h.rateLimitClientIP(reqV6A) != "2001:db8:cafe:1234::/64" ||
		h.rateLimitClientIP(reqV6B) != "2001:db8:cafe:1234::/64" ||
		h.rateLimitClientIP(reqV6Other) != "2001:db8:cafe:5678::/64" {
		t.Fatalf("unexpected IPv6 /64 normalization: A=%q B=%q Other=%q",
			h.rateLimitClientIP(reqV6A), h.rateLimitClientIP(reqV6B), h.rateLimitClientIP(reqV6Other))
	}

	for attempt := range h.invalidAuthIPLimit {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer invalid-token")
		req.RemoteAddr = fmt.Sprintf("[2001:db8:cafe:1234::%x]:4000", attempt+1)
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("IPv6 /64 invalid auth attempt %d status = %d, want 401", attempt+1, rec.Code)
		}
	}
	reqV6Blocked := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqV6Blocked.Header.Set("Authorization", "Bearer invalid-token")
	reqV6Blocked.RemoteAddr = "[2001:db8:cafe:1234:ffff::99]:4000"
	recV6Blocked := httptest.NewRecorder()
	routes.ServeHTTP(recV6Blocked, reqV6Blocked)
	if recV6Blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("IPv6 same /64 rotated host must be rate limited, got %d", recV6Blocked.Code)
	}
	reqV6DiffSubnet := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqV6DiffSubnet.Header.Set("Authorization", "Bearer invalid-token")
	reqV6DiffSubnet.RemoteAddr = "[2001:db8:cafe:5678::1]:4000"
	recV6DiffSubnet := httptest.NewRecorder()
	routes.ServeHTTP(recV6DiffSubnet, reqV6DiffSubnet)
	if recV6DiffSubnet.Code != http.StatusUnauthorized {
		t.Fatalf("IPv6 distinct /64 should not be blocked by sibling subnet, got %d", recV6DiffSubnet.Code)
	}

	victimGlobalKey := rateKey{scope: rateScopeLoginAccountGlobal, key: "rl_victim"}
	for range loginAccountGlobalAttemptsPerMinute {
		if allowed, _ := h.accountLoginRateShards.allowWindowWithRetryAt(base, victimGlobalKey, loginAccountGlobalAttemptsPerMinute, time.Minute); !allowed {
			t.Fatal("expected initial victim global login attempts within cap")
		}
	}
	targetShardIdx := rateLimiterShardIndex(victimGlobalKey)
	floodedOnShard := 0
	for candidate := 0; floodedOnShard < maxRateLimitBucketsPerShard+20; candidate++ {
		floodKey := rateKey{scope: rateScopeAuthInvalidIP, key: fmt.Sprintf("198.51.%d.%d", (candidate/250)%250, candidate%250)}
		if rateLimiterShardIndex(floodKey) != targetShardIdx {
			continue
		}
		for range int(hotPromotionThreshold(invalidAuthIPAttemptsPerMinute)) {
			h.publicRateShards.allowWindowWithRetryAt(base, floodKey, invalidAuthIPAttemptsPerMinute, time.Minute)
		}
		floodedOnShard++
	}
	reqVictimLogin := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"rl_victim","password":"wrongpassword"}`))
	reqVictimLogin.Header.Set("Content-Type", "application/json")
	reqVictimLogin.RemoteAddr = "203.0.113.88:5000"
	recVictimLogin := httptest.NewRecorder()
	routes.ServeHTTP(recVictimLogin, reqVictimLogin)
	if recVictimLogin.Code != http.StatusTooManyRequests {
		t.Fatalf("account-global login cap was bypassed by publicRateShards flood: status=%d", recVictimLogin.Code)
	}

	var limiter shardedRateLimiter
	limiter.init()
	const isolatedShard uint32 = 7
	hotKeys := make([]rateKey, 0, maxRateLimitBucketsPerShard)
	var extraKey rateKey
	for candidate := 0; len(hotKeys) < maxRateLimitBucketsPerShard || extraKey.key == ""; candidate++ {
		candKey := rateKey{scope: rateScopeRaw, key: fmt.Sprintf("hot-fill-%d", candidate)}
		if rateLimiterShardIndex(candKey) != isolatedShard {
			continue
		}
		if len(hotKeys) < maxRateLimitBucketsPerShard {
			hotKeys = append(hotKeys, candKey)
		} else {
			extraKey = candKey
		}
	}
	hotLimit := 5
	for idx, hotKey := range hotKeys {
		ts := base.Add(time.Duration(idx) * time.Millisecond)
		for range hotLimit {
			if allowed, _ := limiter.allowWindowWithRetryAt(ts, hotKey, hotLimit, time.Minute); !allowed {
				t.Fatalf("failed filling hot key %d", idx)
			}
		}
	}
	shard := &limiter[isolatedShard]
	if len(shard.coldHeap) != 0 || len(shard.hotHeap) != maxRateLimitBucketsPerShard {
		t.Fatalf("expected shard full of hotHeap entries, got cold=%d hot=%d", len(shard.coldHeap), len(shard.hotHeap))
	}

	allowedExtra, retryAfter := limiter.allowWindowWithRetryAt(base.Add(5*time.Second), extraKey, hotLimit, time.Minute)
	if allowedExtra || retryAfter <= 0 {
		t.Fatalf("expected fail-closed when shard hotHeap is full, got allowed=%v retryAfter=%d", allowedExtra, retryAfter)
	}
	if len(shard.hotHeap) != maxRateLimitBucketsPerShard {
		t.Fatalf("hotHeap victim was evicted on full shard: len=%d want=%d", len(shard.hotHeap), maxRateLimitBucketsPerShard)
	}
	if allowedFirst, _ := limiter.allowWindowWithRetryAt(base.Add(5*time.Second), hotKeys[0], hotLimit, time.Minute); allowedFirst {
		t.Fatal("first hot bucket must remain rate-limited after full-shard flood")
	}
	if allowedAfterExpiry, _ := limiter.allowWindowWithRetryAt(base.Add(2*time.Minute+time.Second), extraKey, hotLimit, time.Minute); !allowedAfterExpiry {
		t.Fatal("expected shard to recover once earliest hotHeap entries expire")
	}
}
