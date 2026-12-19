package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"keben/internal/store"
)

type authRoutesTestEnv struct {
	store  *store.Store
	server *httptest.Server
}

func newAuthRoutesTestEnv(t *testing.T, extraRoutes func(*Handler, *http.ServeMux)) *authRoutesTestEnv {
	t.Helper()

	st, err := store.New("")
	if err != nil {
		t.Fatalf("store.New(\"\") error = %v", err)
	}
	h := New(st, nil)
	mux := http.NewServeMux()
	h.registerAuthRoutes(mux)
	mux.HandleFunc("POST /api/auth/login", h.login)
	mux.HandleFunc("GET /api/me", h.requireAuth()(h.me))
	if extraRoutes != nil {
		extraRoutes(h, mux)
	}

	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		srv.Close()
		_ = st.Close()
	})
	return &authRoutesTestEnv{store: st, server: srv}
}

func doAuthJSONRequest(t *testing.T, client *http.Client, method, url, token string, body any) *http.Response {
	t.Helper()

	var payload []byte
	if body != nil {
		switch typed := body.(type) {
		case string:
			payload = []byte(typed)
		default:
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			payload = encoded
		}
	}

	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("http.NewRequest() error = %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do(%s %s) error = %v", method, url, err)
	}
	return resp
}

func TestRegisterStudentRouteLifecycleAndErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newAuthRoutesTestEnv(t, nil)
	client := env.server.Client()

	school, inv, err := env.store.CreateSchool(ctx, "THCS Kim Dong", store.SchoolLevelTHCS, 0, 0, "KD-2026", 2, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	_, expiredInv, err := env.store.CreateSchool(ctx, "THCS Old", store.SchoolLevelTHCS, 0, 0, "KD-OLD", 5, time.Now().UTC().Add(-time.Minute))
	if err != nil {
		t.Fatalf("CreateSchool(expired) error = %v", err)
	}

	resp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": inv.Code,
		"username":    "student.lan",
		"password":    "secret123",
		"name":        "Lan",
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d, want 201", resp.StatusCode)
	}
	var regAuth authResponse
	if err := json.NewDecoder(resp.Body).Decode(&regAuth); err != nil {
		t.Fatalf("decode authResponse error = %v", err)
	}
	if regAuth.Token == "" || regAuth.User.Role != store.RoleStudent || regAuth.User.SchoolID != school.ID {
		t.Fatalf("unexpected regAuth = %+v", regAuth)
	}

	dupResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": inv.Code,
		"username":    "student.lan",
		"password":    "secret123",
	})
	dupResp.Body.Close()
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate register status = %d, want 409", dupResp.StatusCode)
	}

	expResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": expiredInv.Code,
		"username":    "student.exp",
		"password":    "secret123",
	})
	expResp.Body.Close()
	if expResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expired invite status = %d, want 400", expResp.StatusCode)
	}

	secondResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": inv.Code,
		"username":    "student.mai",
		"password":    "secret123",
	})
	secondResp.Body.Close()
	if secondResp.StatusCode != http.StatusCreated {
		t.Fatalf("second register status = %d, want 201", secondResp.StatusCode)
	}

	exhaustedResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": inv.Code,
		"username":    "student.nam",
		"password":    "secret123",
	})
	exhaustedResp.Body.Close()
	if exhaustedResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("exhausted invite status = %d, want 400", exhaustedResp.StatusCode)
	}

	bigBody, _ := json.Marshal(map[string]any{
		"invite_code": inv.Code,
		"username":    "student.big",
		"password":    "secret123",
		"name":        strings.Repeat("x", 4200),
	})
	bigResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", string(bigBody))
	bigResp.Body.Close()
	if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", bigResp.StatusCode)
	}
}

func TestRegisterStudentRouteConcurrentLastInviteUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newAuthRoutesTestEnv(t, nil)
	client := env.server.Client()

	_, raceInv, err := env.store.CreateSchool(ctx, "THPT Race", store.SchoolLevelTHPT, 0, 0, "HTTPRACE1", 1, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	statuses := make(chan int, workers)

	for idx := 0; idx < workers; idx++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			<-start
			resp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
				"invite_code": raceInv.Code,
				"username":    "httpracer_" + string(rune('a'+workerIdx)),
				"password":    "secret123",
			})
			resp.Body.Close()
			statuses <- resp.StatusCode
		}(idx)
	}
	close(start)
	wg.Wait()
	close(statuses)

	createdCount := 0
	badReqCount := 0
	for code := range statuses {
		switch code {
		case http.StatusCreated:
			createdCount++
		case http.StatusBadRequest:
			badReqCount++
		default:
			t.Fatalf("unexpected concurrent register status = %d", code)
		}
	}
	if createdCount != 1 || badReqCount != workers-1 {
		t.Fatalf("concurrent HTTP race: 201=%d 400=%d, want 1 and %d", createdCount, badReqCount, workers-1)
	}
}

func TestRegisterStudentRouteRateLimit(t *testing.T) {
	t.Parallel()
	env := newAuthRoutesTestEnv(t, nil)
	client := env.server.Client()

	for attempt := 0; attempt < registerAttemptsPerMinute; attempt++ {
		resp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
			"invite_code": "MISSING",
			"username":    "ratelimit_user",
			"password":    "secret123",
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("attempt %d status = %d, want 400", attempt, resp.StatusCode)
		}
	}

	limited := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": "MISSING",
		"username":    "ratelimit_user",
		"password":    "secret123",
	})
	limited.Body.Close()
	if limited.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("%dth attempt status = %d, want 429", registerAttemptsPerMinute+1, limited.StatusCode)
	}

	loginResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/login", "", credentials{
		Username: "unknown_user",
		Password: "secret123",
	})
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("login after register rate limit status = %d, want 401", loginResp.StatusCode)
	}
}

func TestClientIPProxyTrust(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		remoteAddr string
		xRealIP    []string
		xFF        []string
		want       string
	}{
		{
			name:       "loopback prefers X-Forwarded-For over X-Real-IP when both are present",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"203.0.113.5"},
			xFF:        []string{"198.51.100.1, 10.0.0.1"},
			want:       "10.0.0.1",
		},
		{
			name:       "loopback uses valid untrusted X-Real-IP when X-Forwarded-For is absent",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"203.0.113.5"},
			want:       "203.0.113.5",
		},
		{
			name:       "loopback uses last X-Real-IP header when duplicate headers are present",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"198.51.100.99", "203.0.113.5"},
			want:       "203.0.113.5",
		},
		{
			name:       "loopback does not fall through to X-Real-IP when X-Forwarded-For is blank",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"203.0.113.5"},
			xFF:        []string{"   "},
			want:       "127.0.0.1",
		},
		{
			name:       "loopback parses ip:port hops in X-Forwarded-For",
			remoteAddr: "127.0.0.1:4321",
			xFF:        []string{"203.0.113.5:54321"},
			want:       "203.0.113.5",
		},
		{
			name:       "loopback parses bracketed ipv6:port hops in X-Forwarded-For",
			remoteAddr: "127.0.0.1:4321",
			xFF:        []string{"[2001:db8::1]:443, 127.0.0.1:8080"},
			want:       "2001:db8::1",
		},
		{
			name:       "loopback rejects X-Real-IP when it is a trusted proxy IP",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"127.0.0.2"},
			want:       "127.0.0.1",
		},
		{
			name:       "loopback does not fall back to X-Real-IP when X-Forwarded-For only has trusted hops",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"203.0.113.5"},
			xFF:        []string{"127.0.0.2"},
			want:       "127.0.0.1",
		},
		{
			name:       "loopback parses multiple X-Forwarded-For header lines right-to-left",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"192.0.2.99"},
			xFF:        []string{"10.0.0.1", "203.0.113.55"},
			want:       "203.0.113.55",
		},
		{
			name:       "loopback walks across multiple X-Forwarded-For header lines past trusted hop",
			remoteAddr: "127.0.0.1:4321",
			xFF:        []string{"198.51.100.7", "127.0.0.1"},
			want:       "198.51.100.7",
		},
		{
			name:       "loopback walks X-Forwarded-For right-to-left to rightmost untrusted hop",
			remoteAddr: "127.0.0.1:4321",
			xRealIP:    []string{"not-an-ip"},
			xFF:        []string{"garbage, 198.51.100.7, 10.0.0.1"},
			want:       "10.0.0.1",
		},
		{
			name:       "loopback ignores spoofed leftmost X-Forwarded-For entry",
			remoteAddr: "127.0.0.1:4321",
			xFF:        []string{"1.2.3.4, 198.51.100.7"},
			want:       "198.51.100.7",
		},
		{
			name:       "loopback stops on malformed rightmost X-Forwarded-For hop",
			remoteAddr: "127.0.0.1:4321",
			xFF:        []string{"198.51.100.7, garbage"},
			want:       "127.0.0.1",
		},
		{
			name:       "ipv6 loopback trusts X-Forwarded-For",
			remoteAddr: "[::1]:4321",
			xFF:        []string{"2001:db8::5, 127.0.0.1"},
			want:       "2001:db8::5",
		},
		{
			name:       "loopback without forwarded headers returns peer IP",
			remoteAddr: "127.0.0.1:4321",
			want:       "127.0.0.1",
		},
		{
			name:       "non-loopback ignores X-Real-IP and X-Forwarded-For",
			remoteAddr: "198.51.100.99:4321",
			xRealIP:    []string{"203.0.113.5"},
			xFF:        []string{"198.51.100.1"},
			want:       "198.51.100.99",
		},
		{
			name:       "non-loopback ipv6 ignores forwarded headers",
			remoteAddr: "[2001:db8::99]:4321",
			xRealIP:    []string{"203.0.113.5"},
			xFF:        []string{"198.51.100.1"},
			want:       "2001:db8::99",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			req.RemoteAddr = tc.remoteAddr
			for _, xReal := range tc.xRealIP {
				req.Header.Add("X-Real-IP", xReal)
			}
			for _, xff := range tc.xFF {
				req.Header.Add("X-Forwarded-For", xff)
			}
			if got := clientIP(req); got != tc.want {
				t.Fatalf("clientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoginRateLimitBucketsAndSpoofResistance(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatalf("store.New(\"\") error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	h := New(st, nil)
	mux := http.NewServeMux()
	h.registerAuthRoutes(mux)
	mux.HandleFunc("POST /api/auth/login", h.login)

	send := func(method, path, remoteAddr string, headers map[string]string, payload any) int {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.RemoteAddr = remoteAddr
		req.Header.Set("Content-Type", "application/json")
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	for attempt := 0; attempt < loginAccountAttemptsPerMinute; attempt++ {
		username := "alice.nat"
		if attempt%2 == 1 {
			username = " @ALICE.NAT "
		}
		code := send(http.MethodPost, "/api/auth/login", "198.51.100.50:1000", map[string]string{
			"X-Forwarded-For": fmt.Sprintf("203.0.113.%d", attempt+1),
		}, credentials{
			Username: username,
			Password: "wrong",
		})
		if code != http.StatusUnauthorized {
			t.Fatalf("alice attempt %d status = %d, want 401", attempt, code)
		}
	}
	if code := send(http.MethodPost, "/api/auth/login", "198.51.100.50:2000", map[string]string{
		"X-Real-IP": "203.0.113.250",
	}, credentials{
		Username: "alice.nat",
		Password: "wrong",
	}); code != http.StatusTooManyRequests {
		t.Fatalf("alice 21st attempt with spoofed header status = %d, want 429", code)
	}

	if code := send(http.MethodPost, "/api/auth/login", "198.51.100.50:2001", nil, credentials{
		Username: "bob.nat",
		Password: "wrong",
	}); code != http.StatusUnauthorized {
		t.Fatalf("bob on shared NAT IP status = %d, want 401", code)
	}
	if code := send(http.MethodPost, "/api/auth/register-student", "198.51.100.50:2002", nil, map[string]any{
		"invite_code": "MISSING",
		"username":    "bob.nat",
		"password":    "secret123",
	}); code != http.StatusBadRequest {
		t.Fatalf("register on shared NAT IP after login exhaustion status = %d, want 400", code)
	}

	for attempt := 0; attempt < loginAccountAttemptsPerMinute; attempt++ {
		code := send(http.MethodPost, "/api/auth/login", "127.0.0.1:9001", map[string]string{
			"X-Real-IP": "203.0.113.10",
		}, credentials{
			Username: "shared.user",
			Password: "wrong",
		})
		if code != http.StatusUnauthorized {
			t.Fatalf("proxied client A attempt %d status = %d, want 401", attempt, code)
		}
	}
	if code := send(http.MethodPost, "/api/auth/login", "127.0.0.1:9002", map[string]string{
		"X-Real-IP": "203.0.113.10",
	}, credentials{
		Username: "shared.user",
		Password: "wrong",
	}); code != http.StatusTooManyRequests {
		t.Fatalf("proxied client A 21st attempt status = %d, want 429", code)
	}
	if code := send(http.MethodPost, "/api/auth/login", "127.0.0.1:9003", map[string]string{
		"X-Real-IP": "203.0.113.11",
	}, credentials{
		Username: "shared.user",
		Password: "wrong",
	}); code != http.StatusUnauthorized {
		t.Fatalf("proxied client B status = %d, want 401", code)
	}

	for attempt := 0; attempt < loginIPAttemptsPerMinute; attempt++ {
		code := send(http.MethodPost, "/api/auth/login", "198.51.100.88:3000", nil, credentials{
			Username: fmt.Sprintf("classroom.user.%d", attempt),
			Password: "wrong",
		})
		if code != http.StatusUnauthorized {
			t.Fatalf("per-IP login attempt %d status = %d, want 401", attempt, code)
		}
	}
	if code := send(http.MethodPost, "/api/auth/login", "198.51.100.88:3001", nil, credentials{
		Username: "classroom.user.fresh",
		Password: "wrong",
	}); code != http.StatusTooManyRequests {
		t.Fatalf("121st per-IP login status = %d, want 429", code)
	}
	if code := send(http.MethodPost, "/api/auth/register-student", "198.51.100.88:3002", nil, map[string]any{
		"invite_code": "MISSING",
		"username":    "classroom.user.fresh",
		"password":    "secret123",
	}); code != http.StatusBadRequest {
		t.Fatalf("register after login per-IP exhaustion status = %d, want 400", code)
	}

	for attempt := 0; attempt <= loginAccountAttemptsPerMinute; attempt++ {
		raw, err := json.Marshal(credentials{
			Username: "multi.xff.user",
			Password: "wrong",
		})
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(raw))
		req.RemoteAddr = "127.0.0.1:9004"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", fmt.Sprintf("192.0.2.%d", attempt+1))
		req.Header.Add("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", attempt+1))
		req.Header.Add("X-Forwarded-For", "203.0.113.55")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		want := http.StatusUnauthorized
		if attempt == loginAccountAttemptsPerMinute {
			want = http.StatusTooManyRequests
		}
		if rec.Code != want {
			t.Fatalf("multi-XFF attempt %d status = %d, want %d", attempt, rec.Code, want)
		}
	}
}

func TestLogoutRouteRevokesOnlyCurrentSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newAuthRoutesTestEnv(t, nil)
	client := env.server.Client()

	_, inv, err := env.store.CreateSchool(ctx, "Logout API School", store.SchoolLevelTHCS, 0, 0, "LOGAPI1", 5, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	user, token1, err := env.store.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "api.logout",
		Password:   "secret123",
		Name:       "API Logout Student",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}
	_, token2, err := env.store.Login(ctx, user.Username, "secret123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	unauth := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/logout", "", nil)
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("logout without auth status = %d, want 401", unauth.StatusCode)
	}

	logoutResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/logout", token1, nil)
	defer logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusOK {
		t.Fatalf("logout status = %d, want 200", logoutResp.StatusCode)
	}
	var payload map[string]string
	if err := json.NewDecoder(logoutResp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode logout response error = %v", err)
	}
	if payload["status"] != "logged_out" {
		t.Fatalf("logout payload = %+v, want status=logged_out", payload)
	}

	me1 := doAuthJSONRequest(t, client, http.MethodGet, env.server.URL+"/api/me", token1, nil)
	me1.Body.Close()
	if me1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me with revoked token1 status = %d, want 401", me1.StatusCode)
	}

	me2 := doAuthJSONRequest(t, client, http.MethodGet, env.server.URL+"/api/me", token2, nil)
	defer me2.Body.Close()
	if me2.StatusCode != http.StatusOK {
		t.Fatalf("me with active token2 status = %d, want 200", me2.StatusCode)
	}
	var meMap map[string]any
	if err := json.NewDecoder(me2.Body).Decode(&meMap); err != nil {
		t.Fatalf("decode /api/me error = %v", err)
	}
	for _, requiredKey := range []string{"id", "username", "name", "role", "school_id", "anon_code", "prefs", "status"} {
		if _, exists := meMap[requiredKey]; !exists {
			t.Fatalf("/api/me missing required key %q: %+v", requiredKey, meMap)
		}
	}
}

func TestPreferencesRouteUpdateAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newAuthRoutesTestEnv(t, nil)
	client := env.server.Client()

	_, inv, err := env.store.CreateSchool(ctx, "Prefs API School", store.SchoolLevelTHCS, 0, 0, "PREFAPI1", 5, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	_, token, err := env.store.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "api.prefs",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}

	unauth := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", "", store.UserPreferences{
		SilentVibrate: true,
	})
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth prefs status = %d, want 401", unauth.StatusCode)
	}

	badResp := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", token, store.UserPreferences{
		AINickname: strings.Repeat("a", 41),
	})
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid prefs status = %d, want 400", badResp.StatusCode)
	}

	resp := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", token, store.UserPreferences{
		QuickReportLabel: "  Ghi chú nhanh  ",
		AINickname:       "  Bạn Kề Bên  ",
		SilentVibrate:    true,
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid prefs status = %d, want 200", resp.StatusCode)
	}
	var updated store.User
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		t.Fatalf("decode updated user error = %v", err)
	}
	if updated.Prefs.QuickReportLabel != "Ghi chú nhanh" || updated.Prefs.AINickname != "Bạn Kề Bên" || !updated.Prefs.SilentVibrate {
		t.Fatalf("unexpected updated prefs = %+v", updated.Prefs)
	}

	partialNickResp := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", token, `{"ai_nickname":"  Bạn Mây  "}`)
	defer partialNickResp.Body.Close()
	if partialNickResp.StatusCode != http.StatusOK {
		t.Fatalf("partial nickname prefs status = %d, want 200", partialNickResp.StatusCode)
	}
	var afterNick store.User
	if err := json.NewDecoder(partialNickResp.Body).Decode(&afterNick); err != nil {
		t.Fatalf("decode afterNick error = %v", err)
	}
	if afterNick.Prefs.QuickReportLabel != "Ghi chú nhanh" || afterNick.Prefs.AINickname != "Bạn Mây" || !afterNick.Prefs.SilentVibrate {
		t.Fatalf("partial nickname PATCH overwrote omitted fields: %+v", afterNick.Prefs)
	}

	partialSilentResp := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", token, `{"silent_vibrate":false}`)
	defer partialSilentResp.Body.Close()
	if partialSilentResp.StatusCode != http.StatusOK {
		t.Fatalf("partial silent prefs status = %d, want 200", partialSilentResp.StatusCode)
	}
	var afterSilent store.User
	if err := json.NewDecoder(partialSilentResp.Body).Decode(&afterSilent); err != nil {
		t.Fatalf("decode afterSilent error = %v", err)
	}
	if afterSilent.Prefs.QuickReportLabel != "Ghi chú nhanh" || afterSilent.Prefs.AINickname != "Bạn Mây" || afterSilent.Prefs.SilentVibrate {
		t.Fatalf("partial silent PATCH overwrote omitted fields: %+v", afterSilent.Prefs)
	}

	clearNickResp := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", token, `{"ai_nickname":""}`)
	defer clearNickResp.Body.Close()
	if clearNickResp.StatusCode != http.StatusOK {
		t.Fatalf("clear nickname prefs status = %d, want 200", clearNickResp.StatusCode)
	}
	var afterClear store.User
	if err := json.NewDecoder(clearNickResp.Body).Decode(&afterClear); err != nil {
		t.Fatalf("decode afterClear error = %v", err)
	}
	if afterClear.Prefs.QuickReportLabel != "Ghi chú nhanh" || afterClear.Prefs.AINickname != "" || afterClear.Prefs.SilentVibrate {
		t.Fatalf("explicit clear PATCH behaved unexpectedly: %+v", afterClear.Prefs)
	}
}

func TestDisabledUserAndWrongRoleReturn403(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newAuthRoutesTestEnv(t, func(h *Handler, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/counselor-only", h.requireAuth(store.RoleCounselor)(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"ok": "yes"})
		}))
	})
	client := env.server.Client()

	_, inv, err := env.store.CreateSchool(ctx, "RBAC School", store.SchoolLevelTHCS, 0, 0, "RBAC01", 5, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	student, studentToken, err := env.store.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "rbac.student",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}
	counselor, err := env.store.CreateStaffUser(ctx, "rbac.counselor", "Counselor", "secret123", store.RoleCounselor, "")
	if err != nil {
		t.Fatalf("CreateStaffUser() error = %v", err)
	}
	_, counselorToken, err := env.store.Login(ctx, counselor.Username, "secret123")
	if err != nil {
		t.Fatalf("Login(counselor) error = %v", err)
	}

	wrongRole := doAuthJSONRequest(t, client, http.MethodGet, env.server.URL+"/api/counselor-only", studentToken, nil)
	wrongRole.Body.Close()
	if wrongRole.StatusCode != http.StatusForbidden {
		t.Fatalf("student on counselor-only status = %d, want 403", wrongRole.StatusCode)
	}

	rightRole := doAuthJSONRequest(t, client, http.MethodGet, env.server.URL+"/api/counselor-only", counselorToken, nil)
	rightRole.Body.Close()
	if rightRole.StatusCode != http.StatusOK {
		t.Fatalf("counselor on counselor-only status = %d, want 200", rightRole.StatusCode)
	}

	if _, err := env.store.SetUserDisabled(ctx, student.ID, true); err != nil {
		t.Fatalf("SetUserDisabled() error = %v", err)
	}
	disabledLogin := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/login", "", credentials{
		Username: student.Username,
		Password: "secret123",
	})
	disabledLogin.Body.Close()
	if disabledLogin.StatusCode != http.StatusForbidden {
		t.Fatalf("disabled user login status = %d, want 403", disabledLogin.StatusCode)
	}

	revokedTokenResp := doAuthJSONRequest(t, client, http.MethodPatch, env.server.URL+"/api/me/preferences", studentToken, store.UserPreferences{
		SilentVibrate: true,
	})
	revokedTokenResp.Body.Close()
	if revokedTokenResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("disabled user's revoked token status = %d, want 401", revokedTokenResp.StatusCode)
	}

	if _, err := env.store.DB().ExecContext(ctx, `UPDATE users SET status = ? WHERE id = ?`, store.UserStatusDisabled, counselor.ID); err != nil {
		t.Fatalf("disable counselor directly error = %v", err)
	}
	disabledTokenResp := doAuthJSONRequest(t, client, http.MethodGet, env.server.URL+"/api/counselor-only", counselorToken, nil)
	disabledTokenResp.Body.Close()
	if disabledTokenResp.StatusCode != http.StatusForbidden {
		t.Fatalf("disabled counselor active session status = %d, want 403", disabledTokenResp.StatusCode)
	}
}

func TestTrustedProxiesConfigAndRateLimitBucketBounds(t *testing.T) {
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	t.Setenv("TRUSTED_PROXIES", "none")
	hNone := New(st, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:4321"
	req.Header.Set("X-Real-IP", "203.0.113.5")
	req.Header.Set("X-Forwarded-For", "198.51.100.7")
	if got := hNone.clientIP(req); got != "127.0.0.1" {
		t.Fatalf("TRUSTED_PROXIES=none clientIP() = %q, want 127.0.0.1", got)
	}

	hCIDR := NewWithConfig(st, nil, Config{
		TrustedProxies:    []string{"172.17.0.0/16", "10.0.0.0/8"},
		TrustedProxiesSet: true,
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req2.RemoteAddr = "172.17.0.5:9000"
	req2.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7, 10.0.0.1")
	if got := hCIDR.clientIP(req2); got != "198.51.100.7" {
		t.Fatalf("CIDR trusted proxy clientIP() = %q, want 198.51.100.7", got)
	}

	for i := range maxRateLimitBuckets + 250 {
		hCIDR.allowAttemptKey(fmt.Sprintf("k:%d", i), 5)
	}
	bucketCount, _ := hCIDR.rateLimiterStats()
	if bucketCount > maxRateLimitBuckets {
		t.Fatalf("attempts bucket count = %d, want <= %d", bucketCount, maxRateLimitBuckets)
	}

	mux := hNone.Routes()
	recHealth := httptest.NewRecorder()
	mux.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if got := recHealth.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}

	for range registerAttemptsPerMinute {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/register-student", strings.NewReader(`{}`))
		r.RemoteAddr = "198.51.100.22:1000"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
	}
	r429 := httptest.NewRequest(http.MethodPost, "/api/auth/register-student", strings.NewReader(`{}`))
	r429.RemoteAddr = "198.51.100.22:1001"
	rec429 := httptest.NewRecorder()
	mux.ServeHTTP(rec429, r429)
	if rec429.Code != http.StatusTooManyRequests || rec429.Header().Get("Retry-After") != "60" {
		t.Fatalf("429 response code=%d Retry-After=%q, want 429 and 60", rec429.Code, rec429.Header().Get("Retry-After"))
	}
}

func TestPasscodeRoutes(t *testing.T) {
	t.Parallel()
	env := newAuthRoutesTestEnv(t, nil)
	client := env.server.Client()

	_, invite, err := env.store.CreateSchool(
		context.Background(),
		"THPT Passcode",
		store.SchoolLevelTHPT,
		240,
		1440,
		"PASS2026",
		10,
		time.Now().UTC().Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}

	regResp := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": invite.Code,
		"username":    "passcode_student",
		"password":    "secret123",
	})
	defer regResp.Body.Close()
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d, want 201", regResp.StatusCode)
	}
	var regBody authResponse
	if err := json.NewDecoder(regResp.Body).Decode(&regBody); err != nil {
		t.Fatal(err)
	}
	if regBody.User.HasPasscode {
		t.Fatalf("new user HasPasscode = true, want false")
	}

	verifyMissing := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/me/passcode/verify", regBody.Token, map[string]any{
		"passcode": "1234",
	})
	verifyMissing.Body.Close()
	if verifyMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("verify before setup status = %d, want 404", verifyMissing.StatusCode)
	}

	invalidSet := doAuthJSONRequest(t, client, http.MethodPut, env.server.URL+"/api/me/passcode", regBody.Token, map[string]any{
		"new_passcode": "12ab",
	})
	invalidSet.Body.Close()
	if invalidSet.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-4-digit set status = %d, want 400", invalidSet.StatusCode)
	}

	setResp := doAuthJSONRequest(t, client, http.MethodPut, env.server.URL+"/api/me/passcode", regBody.Token, map[string]any{
		"new_passcode": "2580",
	})
	defer setResp.Body.Close()
	if setResp.StatusCode != http.StatusOK {
		t.Fatalf("initial set status = %d, want 200", setResp.StatusCode)
	}
	var setUser store.User
	if err := json.NewDecoder(setResp.Body).Decode(&setUser); err != nil {
		t.Fatal(err)
	}
	if !setUser.HasPasscode {
		t.Fatalf("after set HasPasscode = false, want true")
	}

	verifyWrong := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/me/passcode/verify", regBody.Token, map[string]any{
		"passcode": "0000",
	})
	defer verifyWrong.Body.Close()
	if verifyWrong.StatusCode != http.StatusOK {
		t.Fatalf("verify wrong status = %d, want 200", verifyWrong.StatusCode)
	}
	var wrongRes struct {
		Valid bool `json:"valid"`
	}
	if err := json.NewDecoder(verifyWrong.Body).Decode(&wrongRes); err != nil {
		t.Fatal(err)
	}
	if wrongRes.Valid {
		t.Fatalf("wrong passcode returned valid=true")
	}

	verifyRight := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/me/passcode/verify", regBody.Token, map[string]any{
		"passcode": "2580",
	})
	defer verifyRight.Body.Close()
	var rightRes struct {
		Valid bool `json:"valid"`
	}
	if err := json.NewDecoder(verifyRight.Body).Decode(&rightRes); err != nil {
		t.Fatal(err)
	}
	if !rightRes.Valid {
		t.Fatalf("correct passcode returned valid=false")
	}

	changeBadCurrent := doAuthJSONRequest(t, client, http.MethodPut, env.server.URL+"/api/me/passcode", regBody.Token, map[string]any{
		"current_passcode": "9999",
		"new_passcode":     "4321",
	})
	changeBadCurrent.Body.Close()
	if changeBadCurrent.StatusCode != http.StatusBadRequest {
		t.Fatalf("change with wrong current status = %d, want 400", changeBadCurrent.StatusCode)
	}

	changeOK := doAuthJSONRequest(t, client, http.MethodPut, env.server.URL+"/api/me/passcode", regBody.Token, map[string]any{
		"current_passcode": "2580",
		"new_passcode":     "4321",
	})
	changeOK.Body.Close()
	if changeOK.StatusCode != http.StatusOK {
		t.Fatalf("change with right current status = %d, want 200", changeOK.StatusCode)
	}

	verifyUpdated := doAuthJSONRequest(t, client, http.MethodPost, env.server.URL+"/api/me/passcode/verify", regBody.Token, map[string]any{
		"passcode": "4321",
	})
	defer verifyUpdated.Body.Close()
	var updatedRes struct {
		Valid bool `json:"valid"`
	}
	if err := json.NewDecoder(verifyUpdated.Body).Decode(&updatedRes); err != nil {
		t.Fatal(err)
	}
	if !updatedRes.Valid {
		t.Fatalf("updated passcode returned valid=false")
	}
}
