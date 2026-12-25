package api

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"hash/maphash"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"keben/internal/store"
)

const (
	defaultMaxJSONBytes   int64 = 64 * 1024
	defaultJSONBufferCap        = 2048
	maxPooledJSONBufCap         = 64 * 1024
	internalErrorJSONBody       = "{\"error\":\"internal error\"}\n"
)

var (
	etagHashSeed                = maphash.MakeSeed()
	jsonNullLiteral             = []byte("null")
	headerNoSniff               = []string{"nosniff"}[:1:1]
	headerFrameDeny             = []string{"DENY"}[:1:1]
	headerReferrerNoReferrer    = []string{"no-referrer"}[:1:1]
	headerCSPDefaultNone        = []string{"default-src 'none'; frame-ancestors 'none'"}[:1:1]
	headerPermissionsRestricted = []string{"camera=(), microphone=(), geolocation=()"}[:1:1]
	headerCOOPSameOrigin        = []string{"same-origin"}[:1:1]
	headerCORPSameOrigin        = []string{"same-origin"}[:1:1]
	headerHSTS                  = []string{"max-age=31536000; includeSubDomains"}[:1:1]
	headerContentTypeJSON       = []string{"application/json"}[:1:1]
	headerContentTypeSSE        = []string{"text/event-stream"}[:1:1]
	headerConnectionKeepAlive   = []string{"keep-alive"}[:1:1]
	headerAccelBufferingNo      = []string{"no"}[:1:1]
	headerCacheControlNoStore   = []string{"no-store"}[:1:1]
	headerCacheControlSSE       = []string{"no-cache, no-store, no-transform"}[:1:1]
	headerContentEncodingGzip   = []string{"gzip"}[:1:1]
	headerVaryAcceptEncoding    = []string{"Accept-Encoding"}[:1:1]
	headerInternalErrorLen      = []string{strconv.Itoa(len(internalErrorJSONBody))}[:1:1]
	errUnauthorizedJSONBody     = []byte("{\"error\":\"unauthorized\"}\n")
	errForbiddenJSONBody        = []byte("{\"error\":\"forbidden\"}\n")
	errRateLimitedJSONBody      = []byte("{\"error\":\"rate limit exceeded\"}\n")
	errInvalidJSONBody          = []byte("{\"error\":\"invalid json body\"}\n")
	errInternalJSONBodyBytes    = []byte(internalErrorJSONBody)
	contentLengthHeaderCache    = buildContentLengthHeaderCache()
)

func buildContentLengthHeaderCache() [1024][]string {
	var table [1024][]string
	for i := range table {
		table[i] = []string{strconv.Itoa(i)}[:1:1]
	}
	return table
}

func contentLengthHeader(n int) []string {
	if n >= 0 && n < len(contentLengthHeaderCache) {
		return contentLengthHeaderCache[n]
	}
	return []string{strconv.Itoa(n)}[:1:1]
}

func needsQueryUnescape(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] == '%' || raw[i] == '+' {
			return true
		}
	}
	return false
}

func parseQueryKeyVal(seg string) (string, string, bool) {
	if seg == "" || strings.IndexByte(seg, ';') >= 0 {
		return "", "", false
	}
	rawKey, rawVal, hasEq := strings.Cut(seg, "=")
	key := rawKey
	if needsQueryUnescape(rawKey) {
		var err error
		key, err = url.QueryUnescape(rawKey)
		if err != nil {
			return "", "", false
		}
	}
	if !hasEq || rawVal == "" {
		return key, "", true
	}
	if !needsQueryUnescape(rawVal) {
		return key, rawVal, true
	}
	val, err := url.QueryUnescape(rawVal)
	if err != nil {
		return "", "", false
	}
	return key, val, true
}

func queryParam(rawQuery, key string) string {
	if rawQuery == "" || key == "" {
		return ""
	}
	remaining := rawQuery
	for remaining != "" {
		var seg string
		if amp := strings.IndexByte(remaining, '&'); amp >= 0 {
			seg = remaining[:amp]
			remaining = remaining[amp+1:]
		} else {
			seg = remaining
			remaining = ""
		}
		if seg == "" || strings.IndexByte(seg, ';') >= 0 {
			continue
		}
		rawKey, rawVal, hasEq := strings.Cut(seg, "=")
		matched := rawKey == key
		if !matched {
			if !needsQueryUnescape(rawKey) {
				continue
			}
			unescapedKey, err := url.QueryUnescape(rawKey)
			if err != nil || unescapedKey != key {
				continue
			}
		}
		if !hasEq || rawVal == "" {
			return ""
		}
		if !needsQueryUnescape(rawVal) {
			return rawVal
		}
		unescapedVal, err := url.QueryUnescape(rawVal)
		if err != nil {
			continue
		}
		return unescapedVal
	}
	return ""
}

func hasSecurityHeadersSet(w http.ResponseWriter) bool {
	switch typed := w.(type) {
	case *recoveryResponseWriter:
		return typed.securityHeadersSet
	case *gzipResponseWriter:
		if rw, ok := typed.w.(*recoveryResponseWriter); ok {
			return rw.securityHeadersSet
		}
	}
	return false
}

func writeInternalErrorJSON(w http.ResponseWriter) {
	headers := w.Header()
	headers["Content-Type"] = headerContentTypeJSON
	headers["Cache-Control"] = headerCacheControlNoStore
	if !hasSecurityHeadersSet(w) {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	headers["Content-Length"] = headerInternalErrorLen
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = io.WriteString(w, internalErrorJSONBody)
}

func firstHeaderValue(headers http.Header, canonicalKey string) string {
	if vals := headers[canonicalKey]; len(vals) > 0 {
		return vals[0]
	}
	return ""
}

type connPeerContextKey struct{}

var connPeerKey = connPeerContextKey{}

type connPeerInfo struct {
	addr    netip.Addr
	addrStr string
	trusted bool
}

var jsonBufferPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, defaultJSONBufferCap))
	},
}

func borrowJSONBuffer() *bytes.Buffer {
	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseJSONBuffer(buf *bytes.Buffer) {
	if buf != nil && buf.Cap() <= maxPooledJSONBufCap {
		buf.Reset()
		jsonBufferPool.Put(buf)
	}
}

type codeErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

type statusResponse struct {
	Status string `json:"status"`
}

type passcodeValidResponse struct {
	Valid bool `json:"valid"`
}

type deletedCaseResponse struct {
	Status   string `json:"status"`
	CaseID   string `json:"case_id"`
	CaseCode string `json:"case_code"`
}

type friendsListResponse struct {
	Friends []store.FriendEntry `json:"friends"`
}

type checkinsListResponse struct {
	Checkins []store.MoodCheckin `json:"checkins"`
}

type assessmentsListResponse struct {
	Assessments []store.WHO5Assessment `json:"assessments"`
}

type pushSubscriptionResponse struct {
	Status   string `json:"status"`
	ID       string `json:"id"`
	Endpoint string `json:"endpoint"`
}

var defaultTrustedProxies = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
}

func writeJSONBytes(w http.ResponseWriter, status int, body []byte) {
	headers := w.Header()
	headers["Content-Type"] = headerContentTypeJSON
	headers["Cache-Control"] = headerCacheControlNoStore
	var req *http.Request
	securitySet := false
	switch typed := w.(type) {
	case *recoveryResponseWriter:
		securitySet = typed.securityHeadersSet
		req = typed.req
	case *gzipResponseWriter:
		if rw, ok := typed.w.(*recoveryResponseWriter); ok {
			securitySet = rw.securityHeadersSet
		}
		if !securitySet {
			headers["X-Content-Type-Options"] = headerNoSniff
		}
		if typed.writeBufferedResponse(status, body) {
			return
		}
		headers["Content-Length"] = contentLengthHeader(len(body))
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	default:
		if rw := recoveryWriterFromResponse(w); rw != nil {
			securitySet = rw.securityHeadersSet
			req = rw.req
		}
	}
	if !securitySet {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	if len(body) >= gzipMinBytes && shouldServeGzipped(w, req) && writeDirectGzipResponse(w, status, body) {
		return
	}
	headers["Content-Length"] = contentLengthHeader(len(body))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	buf := borrowJSONBuffer()
	if err := marshalJSONWithNewline(buf, payload); err != nil {
		releaseJSONBuffer(buf)
		writeInternalErrorJSON(w)
		return
	}
	writeJSONBytes(w, status, buf.Bytes())
	releaseJSONBuffer(buf)
}

func computeWeakETag(body []byte) string {
	sum := maphash.Bytes(etagHashSeed, body)
	var buf [48]byte
	out := append(buf[:0], `W/"`...)
	out = strconv.AppendUint(out, sum, 16)
	out = append(out, '-')
	out = strconv.AppendInt(out, int64(len(body)), 10)
	out = append(out, '"')
	return string(out)
}

func stripWeakETagPrefix(tag string) string {
	trimmed := strings.TrimSpace(tag)
	if len(trimmed) >= 2 && trimmed[0] == 'W' && trimmed[1] == '/' {
		return strings.TrimSpace(trimmed[2:])
	}
	return trimmed
}

func ifNoneMatchMatches(headerValues []string, etag string) bool {
	if len(headerValues) == 0 || etag == "" {
		return false
	}
	if len(headerValues) == 1 && headerValues[0] == etag {
		return true
	}
	targetOpaque := stripWeakETagPrefix(etag)
	for _, raw := range headerValues {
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
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if trimmed == "*" {
				return true
			}
			if stripWeakETagPrefix(trimmed) == targetOpaque {
				return true
			}
		}
	}
	return false
}

func writeJSONWithETag(w http.ResponseWriter, req *http.Request, status int, payload any) {
	buf := borrowJSONBuffer()
	if err := marshalJSONWithNewline(buf, payload); err != nil {
		releaseJSONBuffer(buf)
		writeInternalErrorJSON(w)
		return
	}
	body := buf.Bytes()
	etag := computeWeakETag(body)
	headers := w.Header()
	headers["Etag"] = []string{etag}[:1:1]
	headers["Cache-Control"] = headerCacheControlNoStore
	if !hasSecurityHeadersSet(w) {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	if status == http.StatusOK && req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag) {
		if len(body) >= gzipMinBytes {
			addVaryAcceptEncoding(headers)
		}
		w.WriteHeader(http.StatusNotModified)
		releaseJSONBuffer(buf)
		return
	}
	headers["Content-Type"] = headerContentTypeJSON
	if gzipWriter, ok := w.(*gzipResponseWriter); ok && gzipWriter.writeBufferedResponse(status, body) {
		releaseJSONBuffer(buf)
		return
	}
	if len(body) >= gzipMinBytes && shouldServeGzipped(w, req) && writeDirectGzipResponse(w, status, body) {
		releaseJSONBuffer(buf)
		return
	}
	if len(body) >= gzipMinBytes {
		addVaryAcceptEncoding(headers)
	}
	headers["Content-Length"] = contentLengthHeader(len(body))
	w.WriteHeader(status)
	_, _ = w.Write(body)
	releaseJSONBuffer(buf)
}

func (h *Handler) writeFriendMessagesResultWithETag(w http.ResponseWriter, req *http.Request, result *store.FriendMessagesResult) {
	if len(result.Messages) == 0 && h != nil {
		cache := h.getOrInitEmptyFriendMsgCache()
		slot := uint(maphash.String(emptyFriendMessagesCacheSeed, result.Friendship.FriendshipID)) & (meCacheSlotCount - 1)
		messagesNil := result.Messages == nil
		entry := cache.slots[slot].Load()
		if entry == nil || entry.friendship != result.Friendship || entry.hasMore != result.HasMore || entry.messagesNil != messagesNil {
			bufPtr := borrowJSONByteSlice()
			*bufPtr = append(appendFriendMessagesResultJSON(*bufPtr, result), '\n')
			rawCopy := make([]byte, len(*bufPtr))
			copy(rawCopy, *bufPtr)
			releaseJSONByteSlice(bufPtr)
			etag := computeWeakETag(rawCopy)
			entry = &cachedEmptyFriendMessagesEntry{
				friendship:   result.Friendship,
				hasMore:      result.HasMore,
				messagesNil:  messagesNil,
				rawJSON:      rawCopy,
				rawLenHeader: contentLengthHeader(len(rawCopy)),
				etag:         etag,
				etagHeader:   []string{etag}[:1:1],
			}
			cache.slots[slot].Store(entry)
		}
		headers := w.Header()
		headers["Etag"] = entry.etagHeader
		headers["Cache-Control"] = headerCacheControlNoStore
		if !hasSecurityHeadersSet(w) {
			headers["X-Content-Type-Options"] = headerNoSniff
		}
		if req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag) {
			if len(entry.rawJSON) >= gzipMinBytes {
				addVaryAcceptEncoding(headers)
			}
			w.WriteHeader(http.StatusNotModified)
			return
		}
		headers["Content-Type"] = headerContentTypeJSON
		if gzipWriter, ok := w.(*gzipResponseWriter); ok && gzipWriter.writeBufferedResponse(http.StatusOK, entry.rawJSON) {
			return
		}
		if len(entry.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req) && writeDirectGzipResponse(w, http.StatusOK, entry.rawJSON) {
			return
		}
		if len(entry.rawJSON) >= gzipMinBytes {
			addVaryAcceptEncoding(headers)
		}
		headers["Content-Length"] = entry.rawLenHeader
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(entry.rawJSON)
		return
	}

	pooledBuf := borrowJSONByteSlice()
	*pooledBuf = append(appendFriendMessagesResultJSON(*pooledBuf, result), '\n')
	body := *pooledBuf
	etag := computeWeakETag(body)
	headers := w.Header()
	headers["Etag"] = []string{etag}[:1:1]
	headers["Cache-Control"] = headerCacheControlNoStore
	if !hasSecurityHeadersSet(w) {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	if req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag) {
		if len(body) >= gzipMinBytes {
			addVaryAcceptEncoding(headers)
		}
		w.WriteHeader(http.StatusNotModified)
		releaseJSONByteSlice(pooledBuf)
		return
	}
	headers["Content-Type"] = headerContentTypeJSON
	if gzipWriter, ok := w.(*gzipResponseWriter); ok && gzipWriter.writeBufferedResponse(http.StatusOK, body) {
		releaseJSONByteSlice(pooledBuf)
		return
	}
	if len(body) >= gzipMinBytes && shouldServeGzipped(w, req) && writeDirectGzipResponse(w, http.StatusOK, body) {
		releaseJSONByteSlice(pooledBuf)
		return
	}
	if len(body) >= gzipMinBytes {
		addVaryAcceptEncoding(headers)
	}
	headers["Content-Length"] = contentLengthHeader(len(body))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	releaseJSONByteSlice(pooledBuf)
}

func writeError(w http.ResponseWriter, status int, message string) {
	switch message {
	case "unauthorized":
		writeJSONBytes(w, status, errUnauthorizedJSONBody)
		return
	case "forbidden":
		writeJSONBytes(w, status, errForbiddenJSONBody)
		return
	case "rate limit exceeded":
		writeJSONBytes(w, status, errRateLimitedJSONBody)
		return
	case "invalid json body":
		writeJSONBytes(w, status, errInvalidJSONBody)
		return
	case "internal error":
		writeJSONBytes(w, status, errInternalJSONBodyBytes)
		return
	}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = appendErrorJSON(*bufPtr, message)
	writeJSONBytes(w, status, *bufPtr)
	releaseJSONByteSlice(bufPtr)
}

func writeRateLimited(w http.ResponseWriter, retryAfterSeconds int) {
	writeRateLimitedWithReason(w, retryAfterSeconds, "rate limit exceeded")
}

func writeRateLimitedWithReason(w http.ResponseWriter, retryAfterSeconds int, message string) {
	if retryAfterSeconds <= 0 {
		retryAfterSeconds = 60
	}
	if strings.TrimSpace(message) == "" {
		message = "rate limit exceeded"
	}
	w.Header()["Retry-After"] = contentLengthHeader(retryAfterSeconds)
	writeError(w, http.StatusTooManyRequests, message)
}

func writeServiceUnavailable(w http.ResponseWriter, retryAfterSeconds int, message string) {
	if retryAfterSeconds <= 0 {
		retryAfterSeconds = 5
	}
	if strings.TrimSpace(message) == "" {
		message = "service unavailable"
	}
	w.Header()["Retry-After"] = contentLengthHeader(retryAfterSeconds)
	writeError(w, http.StatusServiceUnavailable, message)
}

func decodeOptionalJSON(w http.ResponseWriter, req *http.Request, dst any, maxBytes int64) bool {
	return decodeJSONBody(w, req, dst, maxBytes, true)
}

func decodeJSON(w http.ResponseWriter, req *http.Request, dst any, maxBytes int64) bool {
	return decodeJSONBody(w, req, dst, maxBytes, false)
}

func decodeJSONBody(w http.ResponseWriter, req *http.Request, dst any, maxBytes int64, allowEmpty bool) bool {
	if req.Body == nil {
		if allowEmpty {
			return true
		}
		writeError(w, http.StatusBadRequest, "invalid json body")
		return false
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxJSONBytes
	}
	if req.ContentLength > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}

	req.Body = http.MaxBytesReader(w, req.Body, maxBytes)
	buf := borrowJSONBuffer()
	defer releaseJSONBuffer(buf)
	if req.ContentLength > defaultJSONBufferCap && req.ContentLength <= maxBytes {
		buf.Grow(int(req.ContentLength))
	}
	if _, err := buf.ReadFrom(req.Body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid json body")
		}
		return false
	}

	trimmed := bytes.TrimSpace(buf.Bytes())
	if len(trimmed) == 0 {
		if allowEmpty {
			return true
		}
		writeError(w, http.StatusBadRequest, "invalid json body")
		return false
	}
	if bytes.Equal(trimmed, jsonNullLiteral) {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return false
	}

	if err := jsonv2.Unmarshal(trimmed, dst, jsonDecodeOptsV1); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return false
	}
	return true
}

func (h *Handler) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrWriteBatchAborted):
		writeServiceUnavailable(w, 5, "server busy")
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, store.ErrServerBusy), errors.Is(err, context.DeadlineExceeded):
		writeServiceUnavailable(w, 5, "server busy")
	case errors.Is(err, store.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, store.ErrAccountDisabled), errors.Is(err, store.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrRateLimited):
		var lockedErr store.PasscodeLockedError
		if errors.As(err, &lockedErr) {
			retryAfter := lockedErr.RetryAfterSeconds
			if retryAfter <= 0 {
				retryAfter = 60
			}
			writeRateLimitedWithReason(w, retryAfter, "passcode temporarily locked")
		} else if strings.Contains(err.Error(), "passcode temporarily locked") {
			writeRateLimitedWithReason(w, 600, "passcode temporarily locked")
		} else {
			writeRateLimited(w, 600)
		}
	case errors.Is(err, store.ErrMessageProfanity):
		writeJSON(w, http.StatusUnprocessableEntity, &codeErrorResponse{
			Error: store.ErrMessageProfanity.Error(),
			Code:  "profanity_blocked",
		})
	case errors.Is(err, store.ErrValidation),
		errors.Is(err, store.ErrInvalidInviteCode),
		errors.Is(err, store.ErrInvalidTransition),
		errors.Is(err, store.ErrResolutionRequired):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		if h.log != nil {
			h.log.Error("request failed", "err", err)
		}
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func parseTrustedProxiesFromEnv() ([]netip.Prefix, error) {
	raw, set := os.LookupEnv("TRUSTED_PROXIES")
	if !set {
		return slices.Clone(defaultTrustedProxies), nil
	}
	return parseTrustedProxies(strings.Split(raw, ","))
}

func parseTrustedProxies(values []string) ([]netip.Prefix, error) {
	cleaned := make([]string, 0, len(values))
	for _, raw := range values {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	if len(cleaned) == 1 && (strings.EqualFold(cleaned[0], "none") || strings.EqualFold(cleaned[0], "off")) {
		return nil, nil
	}

	prefixes := make([]netip.Prefix, 0, len(cleaned))
	for _, item := range cleaned {
		if strings.EqualFold(item, "none") || strings.EqualFold(item, "off") {
			return nil, errors.New("trusted proxies cannot mix none/off with addresses")
		}
		if strings.Contains(item, "/") {
			prefix, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, err
			}
			addr := prefix.Addr().Unmap().WithZone("")
			bits := prefix.Bits()
			if prefix.Addr().Is4In6() {
				if bits < 96 {
					return nil, errors.New("ipv4-mapped ipv6 prefix must be /96 or longer")
				}
				bits -= 96
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits).Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, err
		}
		addr = addr.Unmap().WithZone("")
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	unmapped := addr.Unmap().WithZone("")
	for _, prefix := range trusted {
		if prefix.Contains(unmapped) {
			return true
		}
	}
	return false
}

func clientIP(req *http.Request) string {
	return clientIPWithTrusted(req, defaultTrustedProxies)
}

func (h *Handler) ConnContext(ctx context.Context, conn net.Conn) context.Context {
	if h == nil || conn == nil || conn.RemoteAddr() == nil {
		return ctx
	}
	var peerAddr netip.Addr
	if tcpAddr, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		if parsed, addrOK := netip.AddrFromSlice(tcpAddr.IP); addrOK {
			peerAddr = parsed.Unmap().WithZone("")
		}
	}
	if !peerAddr.IsValid() {
		raw := conn.RemoteAddr().String()
		if ap, err := netip.ParseAddrPort(raw); err == nil {
			peerAddr = ap.Addr().Unmap().WithZone("")
		} else {
			host, _, splitErr := net.SplitHostPort(raw)
			if splitErr != nil {
				host = strings.Trim(strings.TrimSpace(raw), "[]")
			}
			if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
				peerAddr = parsed.Unmap().WithZone("")
			}
		}
	}
	if !peerAddr.IsValid() {
		return ctx
	}
	return context.WithValue(ctx, connPeerKey, &connPeerInfo{
		addr:    peerAddr,
		addrStr: peerAddr.String(),
		trusted: len(h.trustedProxies) > 0 && isTrustedProxy(peerAddr, h.trustedProxies),
	})
}

func resolveRequestPeerAddr(req *http.Request, trusted []netip.Prefix) (netip.Addr, string, bool, bool) {
	if peer, ok := req.Context().Value(connPeerKey).(*connPeerInfo); ok && peer != nil {
		return peer.addr, peer.addrStr, peer.trusted, true
	}
	if ap, err := netip.ParseAddrPort(req.RemoteAddr); err == nil {
		peerAddr := ap.Addr().Unmap().WithZone("")
		return peerAddr, "", isTrustedProxy(peerAddr, trusted), true
	}
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = strings.Trim(strings.TrimSpace(req.RemoteAddr), "[]")
	}
	peerAddr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, host, false, false
	}
	peerAddr = peerAddr.Unmap().WithZone("")
	return peerAddr, "", isTrustedProxy(peerAddr, trusted), true
}

func parseForwardedAddr(raw string) (netip.Addr, bool) {
	if addr, err := netip.ParseAddr(raw); err == nil {
		return addr.Unmap().WithZone(""), true
	}
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}

func clientIPWithTrusted(req *http.Request, trusted []netip.Prefix) string {
	peerAddr, peerStr, peerTrusted, valid := resolveRequestPeerAddr(req, trusted)
	if !valid {
		return peerStr
	}

	if peerTrusted {
		if forwardedValues := req.Header["X-Forwarded-For"]; len(forwardedValues) > 0 {
			sawAnyHop := false
			for headerIdx := len(forwardedValues) - 1; headerIdx >= 0; headerIdx-- {
				remaining := forwardedValues[headerIdx]
				for {
					commaIdx := strings.LastIndexByte(remaining, ',')
					var rawHop string
					if commaIdx >= 0 {
						rawHop = remaining[commaIdx+1:]
						remaining = remaining[:commaIdx]
					} else {
						rawHop = remaining
					}
					hop := strings.TrimSpace(rawHop)
					if hop != "" || commaIdx >= 0 || sawAnyHop {
						sawAnyHop = true
						hopAddr, ok := parseForwardedAddr(hop)
						if !ok {
							if peerStr != "" {
								return peerStr
							}
							return peerAddr.String()
						}
						if !isTrustedProxy(hopAddr, trusted) {
							return hopAddr.String()
						}
					}
					if commaIdx < 0 {
						break
					}
				}
			}
			if peerStr != "" {
				return peerStr
			}
			return peerAddr.String()
		}
		if realValues := req.Header["X-Real-Ip"]; len(realValues) > 0 {
			if xReal := strings.TrimSpace(realValues[len(realValues)-1]); xReal != "" {
				if realAddr, ok := parseForwardedAddr(xReal); ok && !isTrustedProxy(realAddr, trusted) {
					return realAddr.String()
				}
			}
		}
	}

	if peerStr != "" {
		return peerStr
	}
	return peerAddr.String()
}

func normalizeRateLimitIP(rawIP string) string {
	if strings.IndexByte(rawIP, ':') < 0 {
		return rawIP
	}
	addr, err := netip.ParseAddr(rawIP)
	if err != nil {
		return rawIP
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().String()
	}
	return addr.String()
}

func bearerToken(req *http.Request) string {
	auth := strings.TrimSpace(firstHeaderValue(req.Header, "Authorization"))
	if len(auth) <= 7 || !strings.EqualFold(auth[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(auth[7:])
}

func isHTTPSRequest(req *http.Request, trusted []netip.Prefix) bool {
	if req.TLS != nil {
		return true
	}
	if len(trusted) == 0 {
		return false
	}
	forwardedValues := req.Header["X-Forwarded-Proto"]
	if len(forwardedValues) == 0 {
		return false
	}
	if peer, ok := req.Context().Value(connPeerKey).(*connPeerInfo); ok && peer != nil {
		if !peer.trusted {
			return false
		}
	} else {
		if ap, err := netip.ParseAddrPort(req.RemoteAddr); err == nil {
			if !isTrustedProxy(ap.Addr(), trusted) {
				return false
			}
		} else {
			host, _, splitErr := net.SplitHostPort(req.RemoteAddr)
			if splitErr != nil {
				host = strings.Trim(strings.TrimSpace(req.RemoteAddr), "[]")
			}
			peerAddr, parseErr := netip.ParseAddr(host)
			if parseErr != nil || !isTrustedProxy(peerAddr, trusted) {
				return false
			}
		}
	}
	forwardedProto := forwardedValues[len(forwardedValues)-1]
	if commaIdx := strings.LastIndexByte(forwardedProto, ','); commaIdx >= 0 {
		forwardedProto = forwardedProto[commaIdx+1:]
	}
	return strings.EqualFold(strings.TrimSpace(forwardedProto), "https")
}

func parsePositiveIntEnv(name string, defaultValue, minValue, maxValue int) int {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return defaultValue
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultValue
	}
	parsed, err := strconv.Atoi(trimmed)
	if err != nil || parsed < minValue {
		return defaultValue
	}
	if maxValue > 0 && parsed > maxValue {
		return maxValue
	}
	return parsed
}

func jitterKeepalive(base time.Duration) time.Duration {
	if base <= 0 {
		base = defaultSSEKeepaliveInterval
	}
	span := base / 5
	if span <= 0 {
		return base
	}
	offset := rand.Int64N(int64(span)*2+1) - int64(span)
	jittered := base + time.Duration(offset)
	if jittered <= 0 {
		return base
	}
	return jittered
}
