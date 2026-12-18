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
	etagHashSeed                   = maphash.MakeSeed()
	jsonNullLiteral                = []byte("null")
	headerValNoSniff               = []string{"nosniff"}[:1:1]
	headerValFrameDeny             = []string{"DENY"}[:1:1]
	headerValReferrerNoReferrer    = []string{"no-referrer"}[:1:1]
	headerValCSPDefaultNone        = []string{"default-src 'none'; frame-ancestors 'none'"}[:1:1]
	headerValPermissionsRestricted = []string{"camera=(), microphone=(), geolocation=()"}[:1:1]
	headerValCOOPSameOrigin        = []string{"same-origin"}[:1:1]
	headerValCORPSameOrigin        = []string{"same-origin"}[:1:1]
	headerValHSTS                  = []string{"max-age=31536000; includeSubDomains"}[:1:1]
	headerValContentTypeJSON       = []string{"application/json"}[:1:1]
	headerValCacheControlNoStore   = []string{"no-store"}[:1:1]
	headerValCacheControlSSE       = []string{"no-cache, no-store, no-transform"}[:1:1]
	headerValContentEncodingGzip   = []string{"gzip"}[:1:1]
	headerValVaryAcceptEncoding    = []string{"Accept-Encoding"}[:1:1]
	headerValRetryAfterBusy        = []string{"5"}[:1:1]
	headerValInternalErrorLen      = []string{strconv.Itoa(len(internalErrorJSONBody))}[:1:1]
	contentLengthHeaderCache       = buildContentLengthHeaderCache()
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

func queryParamFast(rawQuery, key string) string {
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

func writeInternalErrorJSON(w http.ResponseWriter) {
	headers := w.Header()
	headers["Content-Type"] = headerValContentTypeJSON
	headers["Cache-Control"] = headerValCacheControlNoStore
	headers["X-Content-Type-Options"] = headerValNoSniff
	headers["Content-Length"] = headerValInternalErrorLen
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

func borrowJSONBuf() *bytes.Buffer {
	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseJSONBuf(buf *bytes.Buffer) {
	if buf != nil && buf.Cap() <= maxPooledJSONBufCap {
		buf.Reset()
		jsonBufferPool.Put(buf)
	}
}

type errorResponse struct {
	Error string `json:"error"`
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

var defaultTrustedProxies = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
}

func writeJSONBytes(w http.ResponseWriter, status int, body []byte) {
	headers := w.Header()
	headers["Content-Type"] = headerValContentTypeJSON
	headers["Cache-Control"] = headerValCacheControlNoStore
	headers["X-Content-Type-Options"] = headerValNoSniff
	if grw, ok := w.(*gzipResponseWriter); ok && grw.writeBufferedResponse(status, body) {
		return
	}
	headers["Content-Length"] = contentLengthHeader(len(body))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	buf := borrowJSONBuf()
	if err := marshalJSONWithNewline(buf, payload); err != nil {
		releaseJSONBuf(buf)
		writeInternalErrorJSON(w)
		return
	}
	writeJSONBytes(w, status, buf.Bytes())
	releaseJSONBuf(buf)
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
	buf := borrowJSONBuf()
	if err := marshalJSONWithNewline(buf, payload); err != nil {
		releaseJSONBuf(buf)
		writeInternalErrorJSON(w)
		return
	}
	body := buf.Bytes()
	etag := computeWeakETag(body)
	headers := w.Header()
	headers["Etag"] = []string{etag}[:1:1]
	headers["Cache-Control"] = headerValCacheControlNoStore
	headers["X-Content-Type-Options"] = headerValNoSniff
	if status == http.StatusOK && req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag) {
		if len(body) >= gzipMinBytes {
			addVaryAcceptEncoding(headers)
		}
		w.WriteHeader(http.StatusNotModified)
		releaseJSONBuf(buf)
		return
	}
	headers["Content-Type"] = headerValContentTypeJSON
	if grw, ok := w.(*gzipResponseWriter); ok && grw.writeBufferedResponse(status, body) {
		releaseJSONBuf(buf)
		return
	}
	if len(body) >= gzipMinBytes {
		addVaryAcceptEncoding(headers)
	}
	headers["Content-Length"] = contentLengthHeader(len(body))
	w.WriteHeader(status)
	_, _ = w.Write(body)
	releaseJSONBuf(buf)
}

func writeError(w http.ResponseWriter, status int, message string) {
	if len(message) <= 192 {
		var stack [256]byte
		writeJSONBytes(w, status, appendErrorJSON(stack[:0], message))
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendErrorJSON(*bp, message)
	writeJSONBytes(w, status, *bp)
	releaseJSONByteSlice(bp)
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
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	writeError(w, http.StatusTooManyRequests, message)
}

func writeServiceUnavailable(w http.ResponseWriter, retryAfterSeconds int, message string) {
	if retryAfterSeconds <= 0 {
		retryAfterSeconds = 5
	}
	if strings.TrimSpace(message) == "" {
		message = "service unavailable"
	}
	if retryAfterSeconds == 5 {
		w.Header()["Retry-After"] = headerValRetryAfterBusy
	} else {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	}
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
	buf := borrowJSONBuf()
	defer releaseJSONBuf(buf)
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
		writeJSON(w, http.StatusUnprocessableEntity, codeErrorResponse{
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

func clientIPWithTrusted(req *http.Request, trusted []netip.Prefix) string {
	peerAddr, peerStr, peerTrusted, valid := resolveRequestPeerAddr(req, trusted)
	if !valid {
		return peerStr
	}

	if peerTrusted {
		if forwardedValues := req.Header.Values("X-Forwarded-For"); len(forwardedValues) > 0 {
			sawAnyHop := false
			for vIdx := len(forwardedValues) - 1; vIdx >= 0; vIdx-- {
				remaining := forwardedValues[vIdx]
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
						hopAddr, hopErr := netip.ParseAddr(hop)
						if hopErr != nil {
							if peerStr != "" {
								return peerStr
							}
							return peerAddr.String()
						}
						hopAddr = hopAddr.Unmap().WithZone("")
						if !isTrustedProxy(hopAddr, trusted) {
							return hopAddr.String()
						}
					}
					if commaIdx < 0 {
						break
					}
				}
			}
			if sawAnyHop {
				if peerStr != "" {
					return peerStr
				}
				return peerAddr.String()
			}
		}
		if xReal := strings.TrimSpace(req.Header.Get("X-Real-IP")); xReal != "" {
			if realAddr, realErr := netip.ParseAddr(xReal); realErr == nil {
				realAddr = realAddr.Unmap().WithZone("")
				if !isTrustedProxy(realAddr, trusted) {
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

func parsePositiveIntEnv(name string, defaultVal, minVal, maxVal int) int {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return defaultVal
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultVal
	}
	parsed, err := strconv.Atoi(trimmed)
	if err != nil || parsed < minVal {
		return defaultVal
	}
	if maxVal > 0 && parsed > maxVal {
		return maxVal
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
