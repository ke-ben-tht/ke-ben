package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"keben/internal/store"
)

type hijackTestResponseWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackTestResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return nil, nil, nil
}

type flushRecordingResponseWriter struct {
	*httptest.ResponseRecorder
	flushes int
}

func (f *flushRecordingResponseWriter) Flush() {
	f.flushes++
	f.ResponseRecorder.Flush()
}

func gunzipBytes(t *testing.T, compressed []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer reader.Close()
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read gunzip: %v", err)
	}
	return out
}

func TestGzipMiddlewareBehavior(t *testing.T) {
	t.Parallel()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	h := New(st, nil)
	t.Cleanup(h.Close)

	largePayload := struct {
		Items []string `json:"items"`
	}{
		Items: make([]string, 64),
	}
	for i := range largePayload.Items {
		largePayload.Items[i] = fmt.Sprintf("counselor-case-entry-%03d-with-repeatable-vietnamese-summary-text", i)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /large-json", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, largePayload)
	})
	mux.HandleFunc("GET /small-json", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
	})
	mux.HandleFunc("GET /sse", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		rc := http.NewResponseController(w)
		_, _ = w.Write([]byte("event: connected\ndata: {}\n\n"))
		_ = rc.Flush()
	})
	mux.HandleFunc("GET /no-content", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /binary", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("A"), 4096))
	})
	mux.HandleFunc("GET /pre-encoded", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "identity")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("a"), 2048))
	})
	mux.HandleFunc("GET /stream-large", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		chunk := bytes.Repeat([]byte("hello world "), 30)
		for i := 0; i < 6; i++ {
			_, _ = w.Write(chunk)
		}
	})
	mux.HandleFunc("GET /stream-small", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("tiny payload"))
	})

	wrapped := h.withSecurityHeaders(h.withGzip(mux))

	t.Run("compresses large json when accepted", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/large-json", nil)
		req.Header.Set("Accept-Encoding", "br, gzip, deflate")
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("Vary = %q, want Accept-Encoding", rec.Header().Get("Vary"))
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", got)
		}
		if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(rec.Body.Len()) {
			t.Fatalf("Content-Length = %q, want %d", got, rec.Body.Len())
		}

		raw := gunzipBytes(t, rec.Body.Bytes())
		if rec.Body.Len() >= len(raw) {
			t.Fatalf("expected compressed size (%d) < raw size (%d)", rec.Body.Len(), len(raw))
		}
		var decoded struct {
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal gunzipped json: %v", err)
		}
		if len(decoded.Items) != len(largePayload.Items) || decoded.Items[0] != largePayload.Items[0] {
			t.Fatalf("decoded payload mismatch")
		}
	})

	t.Run("skips small json and sets content length", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/small-json", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)

		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("small response should not be compressed, got %q", got)
		}
		if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(rec.Body.Len()) {
			t.Fatalf("Content-Length = %q, want %d", got, rec.Body.Len())
		}
	})

	t.Run("respects gzip q=0", func(t *testing.T) {
		for _, headerVal := range []string{"gzip;q=0", "deflate, gzip; q=0.000", "br"} {
			req := httptest.NewRequest(http.MethodGet, "/large-json", nil)
			req.Header.Set("Accept-Encoding", headerVal)
			rec := httptest.NewRecorder()
			wrapped.ServeHTTP(rec, req)

			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("Accept-Encoding %q should not compress, got %q", headerVal, got)
			}
		}
	})

	t.Run("skips HEAD, 204, binary, and pre-encoded", func(t *testing.T) {
		for _, tc := range []struct {
			method string
			path   string
		}{
			{http.MethodHead, "/large-json"},
			{http.MethodGet, "/no-content"},
			{http.MethodGet, "/binary"},
			{http.MethodGet, "/pre-encoded"},
		} {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			wrapped.ServeHTTP(rec, req)
			if got := rec.Header().Get("Content-Encoding"); got == "gzip" {
				t.Fatalf("%s %s should not gzip", tc.method, tc.path)
			}
		}
	})

	t.Run("sse passes through and flushes immediately", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sse", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := &flushRecordingResponseWriter{ResponseRecorder: httptest.NewRecorder()}
		wrapped.ServeHTTP(rec, req)

		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("SSE should not be compressed, got %q", got)
		}
		if rec.flushes == 0 {
			t.Fatal("expected SSE Flush() to reach underlying ResponseWriter")
		}
		if !strings.Contains(rec.Body.String(), "event: connected") {
			t.Fatalf("unexpected SSE body: %q", rec.Body.String())
		}
	})

	t.Run("buffered fallback compresses >=1KB and passes <1KB", func(t *testing.T) {
		reqLarge := httptest.NewRequest(http.MethodGet, "/stream-large", nil)
		reqLarge.Header.Set("Accept-Encoding", "gzip")
		recLarge := httptest.NewRecorder()
		wrapped.ServeHTTP(recLarge, reqLarge)
		if got := recLarge.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("stream-large Content-Encoding = %q, want gzip", got)
		}
		raw := gunzipBytes(t, recLarge.Body.Bytes())
		if len(raw) != 6*30*len("hello world ") {
			t.Fatalf("stream-large gunzip len = %d, want %d", len(raw), 6*30*len("hello world "))
		}

		reqSmall := httptest.NewRequest(http.MethodGet, "/stream-small", nil)
		reqSmall.Header.Set("Accept-Encoding", "gzip")
		recSmall := httptest.NewRecorder()
		wrapped.ServeHTTP(recSmall, reqSmall)
		if got := recSmall.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("stream-small should not compress, got %q", got)
		}
		if recSmall.Body.String() != "tiny payload" {
			t.Fatalf("stream-small body = %q, want tiny payload", recSmall.Body.String())
		}
	})

	t.Run("flush sniffs content type when buffered under threshold", func(t *testing.T) {
		sniffMux := http.NewServeMux()
		sniffMux.HandleFunc("GET /sniff-flush", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>hi</body></html>"))
			w.(http.Flusher).Flush()
		})
		req := httptest.NewRequest(http.MethodGet, "/sniff-flush", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.withGzip(sniffMux).ServeHTTP(rec, req)
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("Content-Type after buffered Flush = %q, want text/html", ct)
		}
	})

	t.Run("hijacked response writer skips finish write", func(t *testing.T) {
		hijackMux := http.NewServeMux()
		hijackMux.HandleFunc("GET /hijack", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("buffered-before-hijack"))
			if _, _, err := http.NewResponseController(w).Hijack(); err != nil {
				t.Fatalf("Hijack() error = %v", err)
			}
		})
		req := httptest.NewRequest(http.MethodGet, "/hijack", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := &hijackTestResponseWriter{ResponseRecorder: httptest.NewRecorder()}
		h.withGzip(hijackMux).ServeHTTP(rec, req)
		if !rec.hijacked || rec.Body.Len() != 0 {
			t.Fatalf("expected hijacked response with empty body, hijacked=%v bodyLen=%d", rec.hijacked, rec.Body.Len())
		}
	})

	t.Run("detects sse across multiple accept headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/custom-stream", nil)
		req.Header.Add("Accept", "application/json")
		req.Header.Add("Accept", "text/event-stream")
		if !isSSERequest(req) {
			t.Fatal("expected isSSERequest=true when second Accept header includes text/event-stream")
		}
	})

	t.Run("pre-gzipped cached json passes through without double compression", func(t *testing.T) {
		cacheKey := responseCacheKey{route: cachedRouteCounselorCases, actorID: "cns_gz_test"}
		cacheVer := responseCacheVersion{v0: 1, v1: 1, v2: 1, v3: 1}
		loads := 0

		cachedMux := http.NewServeMux()
		cachedMux.HandleFunc("GET /cached-large", func(w http.ResponseWriter, req *http.Request) {
			if h.tryServeCachedJSON(w, req, cacheKey, cacheVer) {
				return
			}
			loads++
			h.writeAndCacheJSON(w, req, cacheKey, cacheVer, cacheVer, true, &largePayload)
		})
		cachedWrapped := h.withSecurityHeaders(h.withGzip(cachedMux))

		plainReq := httptest.NewRequest(http.MethodGet, "/cached-large", nil)
		plainRec := httptest.NewRecorder()
		cachedWrapped.ServeHTTP(plainRec, plainReq)
		if plainRec.Code != http.StatusOK || plainRec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("plain miss status=%d encoding=%q", plainRec.Code, plainRec.Header().Get("Content-Encoding"))
		}
		etag := plainRec.Header().Get("ETag")
		if etag == "" || loads != 1 {
			t.Fatalf("plain miss etag=%q loads=%d", etag, loads)
		}

		for attempt := 0; attempt < 2; attempt++ {
			gzReq := httptest.NewRequest(http.MethodGet, "/cached-large", nil)
			gzReq.Header.Set("Accept-Encoding", "gzip")
			gzRec := httptest.NewRecorder()
			cachedWrapped.ServeHTTP(gzRec, gzReq)
			if gzRec.Code != http.StatusOK {
				t.Fatalf("attempt %d gzip hit status=%d, want 200", attempt, gzRec.Code)
			}
			if got := gzRec.Header().Get("Content-Encoding"); got != "gzip" {
				t.Fatalf("attempt %d Content-Encoding=%q, want gzip", attempt, got)
			}
			if got := gzRec.Header().Get("Content-Length"); got != strconv.Itoa(gzRec.Body.Len()) {
				t.Fatalf("attempt %d Content-Length=%q, want %d", attempt, got, gzRec.Body.Len())
			}
			if got := gzRec.Header().Get("ETag"); got != etag {
				t.Fatalf("attempt %d ETag=%q, want %q", attempt, got, etag)
			}
			if !strings.Contains(gzRec.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatalf("attempt %d Vary=%q, want Accept-Encoding", attempt, gzRec.Header().Get("Vary"))
			}
			raw := gunzipBytes(t, gzRec.Body.Bytes())
			if !bytes.Equal(raw, plainRec.Body.Bytes()) {
				t.Fatalf("attempt %d gunzipped body mismatch (double-compressed?)", attempt)
			}
		}
		if loads != 1 {
			t.Fatalf("expected 1 load after cache warm, got %d", loads)
		}

		notModReq := httptest.NewRequest(http.MethodGet, "/cached-large", nil)
		notModReq.Header.Set("Accept-Encoding", "gzip")
		notModReq.Header.Set("If-None-Match", etag)
		notModRec := httptest.NewRecorder()
		cachedWrapped.ServeHTTP(notModRec, notModReq)
		if notModRec.Code != http.StatusNotModified || notModRec.Body.Len() != 0 {
			t.Fatalf("304 status=%d bodyLen=%d", notModRec.Code, notModRec.Body.Len())
		}
		if got := notModRec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("304 Cache-Control=%q, want no-store", got)
		}
		if !strings.Contains(notModRec.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("304 Vary=%q, want Accept-Encoding", notModRec.Header().Get("Vary"))
		}
	})

	t.Run("bypasses gzip on auth and admin invite routes", func(t *testing.T) {
		sensitiveMux := http.NewServeMux()
		sensitiveMux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, largePayload)
		})
		sensitiveMux.HandleFunc("POST /api/auth/register-student", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusCreated, largePayload)
		})
		sensitiveMux.HandleFunc("GET /api/admin/invites", func(w http.ResponseWriter, req *http.Request) {
			h.writeAndCacheJSON(
				w,
				req,
				responseCacheKey{route: cachedRouteAdminInvites, role: store.RoleAdmin},
				responseCacheVersion{v0: 1},
				responseCacheVersion{v0: 1},
				true,
				&largePayload,
			)
		})
		sensitiveWrapped := h.withSecurityHeaders(h.withGzip(sensitiveMux))

		for _, tc := range []struct {
			method string
			path   string
		}{
			{http.MethodPost, "/api/auth/login"},
			{http.MethodPost, "/api/auth/register-student"},
			{http.MethodGet, "/api/admin/invites"},
		} {
			if !shouldBypassGzipPath(tc.path) {
				t.Fatalf("shouldBypassGzipPath(%q) = false, want true", tc.path)
			}
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			sensitiveWrapped.ServeHTTP(rec, req)
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("%s %s must not be gzip-encoded, got %q", tc.method, tc.path, got)
			}
			if rec.Body.Len() < gzipMinBytes {
				t.Fatalf("%s %s test payload too small (%d bytes)", tc.method, tc.path, rec.Body.Len())
			}
		}
	})
}

func seedHTTPBenchHandler(b *testing.B) (http.Handler, string, string) {
	b.Helper()
	st, err := store.New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, invite, err := st.CreateSchool(ctx, "THCS Bench HTTP", store.SchoolLevelTHCS, 240, 1440, "HTTPBNCH", 200, time.Now().UTC().Add(24*time.Hour))
	if err != nil {
		b.Fatal(err)
	}
	student, stuToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "http_bench_stu",
		Name:       "Bench Student",
		Password:   "pass1234",
	})
	if err != nil {
		b.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "http_bench_cns", "Bench Counselor", "pass1234", store.RoleCounselor, "")
	if err != nil {
		b.Fatal(err)
	}
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, []string{school.ID}); err != nil {
		b.Fatal(err)
	}
	_, cnsToken, err := st.Login(ctx, "http_bench_cns", "pass1234")
	if err != nil {
		b.Fatal(err)
	}

	nowStr := store.FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for idx := 0; idx < 40; idx++ {
			id := fmt.Sprintf("cas_http_%03d", idx)
			code := fmt.Sprintf("KB-H%05d", idx)
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, is_witness, category, imminent_danger, repeated, sleep_or_school_fear, lane, status, description, incident_location, occurred_at, sla_due_at, resolution_note, flagged_unreliable, escalated_to_school, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, 0, 'cyberbullying', 0, 1, 0, 'yellow', 'new', 'Em bị các bạn trêu chọc trên nhóm chat lớp nhiều lần trong tuần này', 'nhom chat lop', '2026-03-01T14:00:00Z', ?, '', 0, 0, ?, ?)`,
				id, code, school.ID, student.ID, student.AnonCode, nowStr, nowStr, nowStr,
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	h := New(st, nil)
	b.Cleanup(h.Close)
	return h.Routes(), stuToken, cnsToken
}

func BenchmarkHTTPAuthenticateMe(b *testing.B) {
	routes, stuToken, _ := seedHTTPBenchHandler(b)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+stuToken)
	req.Header.Set("Accept-Encoding", "gzip")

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

func BenchmarkHTTPListCounselorCases(b *testing.B) {
	routes, _, cnsToken := seedHTTPBenchHandler(b)
	req := httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil)
	req.Header.Set("Authorization", "Bearer "+cnsToken)

	var bodyBytes int
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
		bodyBytes = rec.Body.Len()
	}
	b.ReportMetric(float64(bodyBytes), "wire_B/op")
}

func BenchmarkHTTPListCounselorCasesGzip(b *testing.B) {
	routes, _, cnsToken := seedHTTPBenchHandler(b)
	req := httptest.NewRequest(http.MethodGet, "/api/counselor/cases", nil)
	req.Header.Set("Authorization", "Bearer "+cnsToken)
	req.Header.Set("Accept-Encoding", "gzip")

	var bodyBytes int
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
			b.Fatalf("status = %d encoding = %q", rec.Code, rec.Header().Get("Content-Encoding"))
		}
		bodyBytes = rec.Body.Len()
	}
	b.ReportMetric(float64(bodyBytes), "wire_B/op")
}
