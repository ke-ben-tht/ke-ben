package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	gzipMinBytes             = 1024
	maxBufferedGzipBytes     = 256 * 1024
	maxSmallPooledGzipBufCap = 8 * 1024
	maxPooledGzipBufCap      = 64 * 1024
)

type gzipMode uint8

const (
	gzipModeUndecided gzipMode = iota
	gzipModePassthrough
	gzipModeBuffering
	gzipModeCompressing
)

var (
	gzipWriterPool = sync.Pool{
		New: func() any {
			gz, err := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
			if err != nil {
				return gzip.NewWriter(io.Discard)
			}
			return gz
		},
	}
	cachedGzipWriterPool = sync.Pool{
		New: func() any {
			gz, err := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
			if err != nil {
				return gzip.NewWriter(io.Discard)
			}
			return gz
		},
	}
	smallGzipBufPool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, 2048))
		},
	}
	largeGzipBufPool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, 16*1024))
		},
	}
)

func borrowGzipWriter(dst io.Writer) *gzip.Writer {
	gz := gzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(dst)
	return gz
}

func releaseGzipWriter(gz *gzip.Writer) {
	if gz == nil {
		return
	}
	gz.Reset(io.Discard)
	gzipWriterPool.Put(gz)
}

func borrowCachedGzipWriter(dst io.Writer) *gzip.Writer {
	gz := cachedGzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(dst)
	return gz
}

func releaseCachedGzipWriter(gz *gzip.Writer) {
	if gz == nil {
		return
	}
	gz.Reset(io.Discard)
	cachedGzipWriterPool.Put(gz)
}

func borrowGzipBuf() *bytes.Buffer {
	buf := smallGzipBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func borrowGzipBufFor(rawLen int) *bytes.Buffer {
	if rawLen > 16*1024 {
		buf := largeGzipBufPool.Get().(*bytes.Buffer)
		buf.Reset()
		return buf
	}
	buf := smallGzipBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseGzipBuf(buf *bytes.Buffer) {
	if buf == nil {
		return
	}
	c := buf.Cap()
	if c <= maxSmallPooledGzipBufCap {
		buf.Reset()
		smallGzipBufPool.Put(buf)
	} else if c <= maxPooledGzipBufCap {
		buf.Reset()
		largeGzipBufPool.Put(buf)
	}
}

var gzipResponseWriterPool = sync.Pool{
	New: func() any {
		return &gzipResponseWriter{}
	},
}

type gzipResponseWriter struct {
	w           http.ResponseWriter
	gz          *gzip.Writer
	mode        gzipMode
	statusCode  int
	wroteHeader bool
	hijacked    bool
	pendingLen  int
	pending     [gzipMinBytes]byte
}

func (g *gzipResponseWriter) Header() http.Header {
	return g.w.Header()
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.w
}

func (g *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := g.w.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	conn, rw, err := hijacker.Hijack()
	if err == nil {
		g.hijacked = true
		if g.gz != nil {
			releaseGzipWriter(g.gz)
			g.gz = nil
		}
		g.mode = gzipModePassthrough
		g.pendingLen = 0
	}
	return conn, rw, err
}

func (g *gzipResponseWriter) writeBufferedResponse(status int, body []byte) bool {
	if g.wroteHeader || g.hijacked {
		return false
	}
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified {
		return false
	}
	if len(body) < gzipMinBytes || len(body) > maxBufferedGzipBytes {
		return false
	}
	headers := g.w.Header()
	if firstHeaderValue(headers, "Content-Encoding") != "" {
		return false
	}
	contentType := firstHeaderValue(headers, "Content-Type")
	if contentType == "" || !isCompressibleContentType(contentType) {
		return false
	}

	compBuf := borrowGzipBufFor(len(body))
	gz := borrowGzipWriter(compBuf)
	_, writeErr := gz.Write(body)
	closeErr := gz.Close()
	releaseGzipWriter(gz)
	if writeErr != nil || closeErr != nil {
		releaseGzipBuf(compBuf)
		return false
	}
	if compBuf.Len() >= len(body) {
		releaseGzipBuf(compBuf)
		addVaryAcceptEncoding(headers)
		headers["Content-Length"] = contentLengthHeader(len(body))
		g.wroteHeader = true
		g.statusCode = status
		g.mode = gzipModePassthrough
		g.w.WriteHeader(status)
		_, _ = g.w.Write(body)
		return true
	}

	headers["Content-Encoding"] = headerContentEncodingGzip
	addVaryAcceptEncoding(headers)
	headers["Content-Length"] = contentLengthHeader(compBuf.Len())
	g.wroteHeader = true
	g.statusCode = status
	g.mode = gzipModePassthrough
	g.w.WriteHeader(status)
	_, _ = g.w.Write(compBuf.Bytes())
	releaseGzipBuf(compBuf)
	return true
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	g.statusCode = status

	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified {
		g.mode = gzipModePassthrough
		g.w.WriteHeader(status)
		return
	}

	headers := g.w.Header()
	if firstHeaderValue(headers, "Content-Encoding") != "" {
		g.mode = gzipModePassthrough
		g.w.WriteHeader(status)
		return
	}

	contentType := firstHeaderValue(headers, "Content-Type")
	if contentType != "" && !isCompressibleContentType(contentType) {
		g.mode = gzipModePassthrough
		g.w.WriteHeader(status)
		return
	}

	if contentLengthRaw := firstHeaderValue(headers, "Content-Length"); contentLengthRaw != "" {
		if contentLength, err := strconv.Atoi(contentLengthRaw); err == nil {
			if contentLength < gzipMinBytes {
				g.mode = gzipModePassthrough
				g.w.WriteHeader(status)
				return
			}
			if contentType != "" {
				g.startCompression()
				return
			}
		}
	}

	g.mode = gzipModeBuffering
}

func (g *gzipResponseWriter) startCompression() {
	headers := g.w.Header()
	delete(headers, "Content-Length")
	headers["Content-Encoding"] = headerContentEncodingGzip
	addVaryAcceptEncoding(headers)
	g.mode = gzipModeCompressing
	g.gz = borrowGzipWriter(g.w)
	g.w.WriteHeader(g.statusCode)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	switch g.mode {
	case gzipModePassthrough:
		return g.w.Write(p)
	case gzipModeCompressing:
		return g.gz.Write(p)
	default:
		if g.pendingLen+len(p) < gzipMinBytes {
			copy(g.pending[g.pendingLen:], p)
			g.pendingLen += len(p)
			return len(p), nil
		}

		headers := g.w.Header()
		contentType := firstHeaderValue(headers, "Content-Type")
		if contentType == "" {
			var sample [512]byte
			n := copy(sample[:], g.pending[:g.pendingLen])
			if n < len(sample) {
				n += copy(sample[n:], p)
			}
			contentType = http.DetectContentType(sample[:n])
			headers["Content-Type"] = []string{contentType}
		}

		if firstHeaderValue(headers, "Content-Encoding") == "" && isCompressibleContentType(contentType) {
			g.startCompression()
			if g.pendingLen > 0 {
				if _, err := g.gz.Write(g.pending[:g.pendingLen]); err != nil {
					g.pendingLen = 0
					return 0, err
				}
				g.pendingLen = 0
			}
			return g.gz.Write(p)
		}

		g.mode = gzipModePassthrough
		g.w.WriteHeader(g.statusCode)
		if g.pendingLen > 0 {
			if _, err := g.w.Write(g.pending[:g.pendingLen]); err != nil {
				g.pendingLen = 0
				return 0, err
			}
			g.pendingLen = 0
		}
		return g.w.Write(p)
	}
}

func (g *gzipResponseWriter) flushPendingPassthrough() {
	g.mode = gzipModePassthrough
	if g.pendingLen > 0 {
		headers := g.w.Header()
		if firstHeaderValue(headers, "Content-Type") == "" {
			headers["Content-Type"] = []string{http.DetectContentType(g.pending[:g.pendingLen])}
		}
	}
	g.w.WriteHeader(g.statusCode)
	if g.pendingLen > 0 {
		_, _ = g.w.Write(g.pending[:g.pendingLen])
		g.pendingLen = 0
	}
}

func (g *gzipResponseWriter) Flush() {
	if g.hijacked {
		return
	}
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.mode == gzipModeBuffering {
		g.flushPendingPassthrough()
	} else if g.mode == gzipModeCompressing && g.gz != nil {
		_ = g.gz.Flush()
	}
	if flusher, ok := g.w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (g *gzipResponseWriter) finish() {
	if g.hijacked {
		if g.gz != nil {
			releaseGzipWriter(g.gz)
			g.gz = nil
		}
	} else if g.mode == gzipModeCompressing && g.gz != nil {
		_ = g.gz.Close()
		releaseGzipWriter(g.gz)
		g.gz = nil
	} else if g.mode == gzipModeBuffering {
		g.flushPendingPassthrough()
	}
	g.w = nil
	g.mode = gzipModeUndecided
	g.statusCode = 0
	g.wroteHeader = false
	g.hijacked = false
	g.pendingLen = 0
	gzipResponseWriterPool.Put(g)
}

func containsASCIIFold(haystack, lowerNeedle string) bool {
	needleLen := len(lowerNeedle)
	if needleLen == 0 {
		return true
	}
	if len(haystack) < needleLen {
		return false
	}
	limit := len(haystack) - needleLen
	firstLower := lowerNeedle[0]
	firstUpper := firstLower
	if firstLower >= 'a' && firstLower <= 'z' {
		firstUpper = firstLower - ('a' - 'A')
	}
	for i := 0; i <= limit; i++ {
		ch := haystack[i]
		if ch != firstLower && ch != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < needleLen; j++ {
			b := haystack[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != lowerNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func isSSERequest(req *http.Request) bool {
	switch req.URL.Path {
	case "/api/counselor/events", "/api/friends/events", "/api/cases/events", "/api/school/events":
		return true
	}
	for _, accept := range req.Header["Accept"] {
		if containsASCIIFold(accept, "text/event-stream") {
			return true
		}
	}
	return false
}

func isSinglePathSegment(s string) bool {
	return s != "" && strings.IndexByte(s, '/') < 0
}

func isSelfGzipAPIPath(path string) bool {
	switch path {
	case "/healthz",
		"/api/me",
		"/api/counselor/cases",
		"/api/counselor/schools",
		"/api/cases",
		"/api/school/cases",
		"/api/school/heatmap",
		"/api/school/mood-summary",
		"/api/friends",
		"/api/friends/lookup",
		"/api/checkins",
		"/api/assessments/who5",
		"/api/admin/schools",
		"/api/admin/invites",
		"/api/admin/users":
		return true
	}
	if strings.HasPrefix(path, "/api/friends/") && strings.HasSuffix(path, "/messages") {
		mid := path[len("/api/friends/") : len(path)-len("/messages")]
		return isSinglePathSegment(mid)
	}
	if strings.HasPrefix(path, "/api/cases/") {
		id := path[len("/api/cases/"):]
		return id != "events" && isSinglePathSegment(id)
	}
	if strings.HasPrefix(path, "/api/counselor/cases/") {
		return isSinglePathSegment(path[len("/api/counselor/cases/"):])
	}
	if strings.HasPrefix(path, "/api/school/cases/") {
		return isSinglePathSegment(path[len("/api/school/cases/"):])
	}
	return false
}

func writeDirectGzipResponse(w http.ResponseWriter, status int, body []byte) bool {
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified {
		return false
	}
	if len(body) < gzipMinBytes {
		return false
	}
	headers := w.Header()
	if firstHeaderValue(headers, "Content-Encoding") != "" {
		return false
	}
	if len(body) <= maxBufferedGzipBytes {
		compBuf := borrowGzipBufFor(len(body))
		gz := borrowGzipWriter(compBuf)
		_, writeErr := gz.Write(body)
		closeErr := gz.Close()
		releaseGzipWriter(gz)
		if writeErr != nil || closeErr != nil || compBuf.Len() >= len(body) {
			releaseGzipBuf(compBuf)
			return false
		}
		headers["Content-Encoding"] = headerContentEncodingGzip
		addVaryAcceptEncoding(headers)
		headers["Content-Length"] = contentLengthHeader(compBuf.Len())
		w.WriteHeader(status)
		_, _ = w.Write(compBuf.Bytes())
		releaseGzipBuf(compBuf)
		return true
	}
	delete(headers, "Content-Length")
	headers["Content-Encoding"] = headerContentEncodingGzip
	addVaryAcceptEncoding(headers)
	gz := borrowGzipWriter(w)
	w.WriteHeader(status)
	_, _ = gz.Write(body)
	_ = gz.Close()
	releaseGzipWriter(gz)
	return true
}

func isCompressionForbiddenPath(path string) bool {
	switch path {
	case "/api/auth/login",
		"/api/auth/logout",
		"/api/auth/register-student",
		"/api/me/passcode/verify",
		"/api/admin/invites":
		return true
	}
	return false
}

func shouldBypassGzipPath(path string) bool {
	if isCompressionForbiddenPath(path) {
		return true
	}
	switch path {
	case "/healthz", "/api/me":
		return true
	}
	return strings.HasSuffix(path, "/typing")
}

func (h *Handler) withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if (req.Method == http.MethodGet && isSelfGzipAPIPath(req.URL.Path)) ||
			req.Method == http.MethodHead ||
			firstHeaderValue(req.Header, "Upgrade") != "" ||
			shouldBypassGzipPath(req.URL.Path) ||
			isSSERequest(req) ||
			!acceptsGzip(req) {
			next.ServeHTTP(w, req)
			return
		}
		gzipWriter := gzipResponseWriterPool.Get().(*gzipResponseWriter)
		gzipWriter.w = w
		gzipWriter.gz = nil
		gzipWriter.mode = gzipModeUndecided
		gzipWriter.statusCode = 0
		gzipWriter.wroteHeader = false
		gzipWriter.hijacked = false
		gzipWriter.pendingLen = 0

		completed := false
		defer func() {
			if completed {
				gzipWriter.finish()
			} else {
				if gzipWriter.gz != nil {
					releaseGzipWriter(gzipWriter.gz)
				}
				gzipWriter.w = nil
				gzipWriter.gz = nil
			}
		}()

		next.ServeHTTP(gzipWriter, req)
		completed = true
	})
}

func acceptsGzip(req *http.Request) bool {
	values := req.Header["Accept-Encoding"]
	if len(values) == 0 {
		return false
	}
	if len(values) == 1 {
		switch values[0] {
		case "gzip", "gzip, deflate", "gzip, deflate, br", "gzip, deflate, br, zstd", "br, gzip, deflate", "br, gzip", "zstd, br, gzip", "gzip, br":
			return true
		}
	}
	matched := false
	for _, raw := range values {
		remaining := raw
		for remaining != "" {
			var part string
			if comma := strings.IndexByte(remaining, ','); comma >= 0 {
				part = remaining[:comma]
				remaining = remaining[comma+1:]
			} else {
				part = remaining
				remaining = ""
			}
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			coding := part
			params := ""
			if semi := strings.IndexByte(part, ';'); semi >= 0 {
				coding = strings.TrimSpace(part[:semi])
				params = part[semi+1:]
			}
			if !strings.EqualFold(coding, "gzip") {
				continue
			}
			q, ok := parseQualityParam(params)
			if !ok || q <= 0 {
				return false
			}
			matched = true
		}
	}
	return matched
}

func parseQualityParam(params string) (float64, bool) {
	if params == "" {
		return 1.0, true
	}
	remaining := params
	for remaining != "" {
		var item string
		if semi := strings.IndexByte(remaining, ';'); semi >= 0 {
			item = remaining[:semi]
			remaining = remaining[semi+1:]
		} else {
			item = remaining
			remaining = ""
		}
		item = strings.TrimSpace(item)
		if len(item) >= 2 && (item[0] == 'q' || item[0] == 'Q') {
			eq := strings.IndexByte(item, '=')
			if eq < 0 || strings.TrimSpace(item[:eq]) != item[:1] {
				continue
			}
			qualityStr := strings.TrimSpace(item[eq+1:])
			q, err := strconv.ParseFloat(qualityStr, 64)
			if err != nil || math.IsNaN(q) || math.IsInf(q, 0) || q < 0 || q > 1 {
				return 0, false
			}
			return q, true
		}
	}
	return 1.0, true
}

func isCompressibleContentType(contentType string) bool {
	if contentType == "application/json" {
		return true
	}
	if semi := strings.IndexByte(contentType, ';'); semi >= 0 {
		contentType = contentType[:semi]
	}
	trimmed := strings.TrimSpace(contentType)
	if strings.EqualFold(trimmed, "text/event-stream") {
		return false
	}
	if strings.EqualFold(trimmed, "application/json") ||
		strings.EqualFold(trimmed, "application/javascript") ||
		strings.EqualFold(trimmed, "application/xml") ||
		strings.EqualFold(trimmed, "image/svg+xml") {
		return true
	}
	if len(trimmed) >= 5 && strings.EqualFold(trimmed[:5], "text/") {
		return true
	}
	if len(trimmed) >= 5 && strings.EqualFold(trimmed[len(trimmed)-5:], "+json") {
		return true
	}
	return false
}

func addVaryAcceptEncoding(headers http.Header) {
	existing := headers["Vary"]
	if len(existing) == 0 {
		headers["Vary"] = headerVaryAcceptEncoding
		return
	}
	for _, raw := range existing {
		remaining := raw
		for remaining != "" {
			var part string
			if comma := strings.IndexByte(remaining, ','); comma >= 0 {
				part = remaining[:comma]
				remaining = remaining[comma+1:]
			} else {
				part = remaining
				remaining = ""
			}
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return
			}
		}
	}
	headers.Add("Vary", "Accept-Encoding")
}
