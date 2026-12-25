package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	randv2 "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"keben/internal/safety"
)

const (
	RoleUser  = "user"
	RoleModel = "model"

	LevelGreen  = "green"
	LevelYellow = "yellow"
	LevelRed    = "red"

	FlowAuto           = "auto"
	FlowBreathing      = "breathing"
	FlowGrounding54321 = "grounding_54321"
	FlowDraftMessage   = "draft_message"
	FlowPracticeReply  = "practice_reply"

	BlockedByPrecheck  = "precheck"
	BlockedByJailbreak = "jailbreak"
	BlockedByPostcheck = "postcheck"

	DefaultModel              = "gemini-3.5-flash-lite"
	DefaultAINickname         = "Bạn đồng hành"
	DefaultSessionTTL         = 30 * time.Minute
	DefaultMaxTurns           = 12
	MaxMessageRunes           = 2000
	MaxSessionIDRunes         = 128
	MaxNicknameRunes          = 40
	maxNicknameBytes          = MaxNicknameRunes * 4
	maxNicknameWords          = 4
	maxNicknameCamelWords     = 5
	maxNicknameCombiningMarks = 2
	CrisisHotline             = "111"

	yellowAccumulatedRiskThresholdTenths = 45
	yellowDirectDistressThreshold        = 4
	yellowAccumulatedMinTurnDistress     = 2
	latentCrisisTurnTTL                  = 2
	skillIdleDecayTurns                  = 2
)

var (
	ErrValidation          = errors.New("validation error")
	ErrGeminiUnavailable   = errors.New("ai companion unavailable")
	ErrGeminiSafetyBlocked = errors.New("ai companion safety blocked")
	ErrUpstreamBusy        = errors.New("ai companion busy")
	ErrTurnInProgress      = errors.New("chat turn in progress")
	ErrTurnIDConflict      = errors.New("chat turn ID already used")
	ErrTurnInterrupted     = errors.New("chat session interrupted")
)

const (
	defaultGeminiBaseURL          = "https://generativelanguage.googleapis.com/v1beta"
	defaultChatTemperature        = 0.7
	defaultChatMaxOutputTokens    = 200
	geminiDefaultTurnTimeout      = 18 * time.Second
	maxGeminiResponseBytes        = 1 << 20
	maxUpstreamErrorDrainBytes    = 16 << 10
	maxPooledGeminiBuffer         = 64 << 10
	geminiRetryMaxAttempts        = 1
	geminiRetryBaseBackoff        = 150 * time.Millisecond
	geminiRetryAfterCap           = 500 * time.Millisecond
	geminiRetryMinRemainingBudget = 2 * time.Second
	geminiBreakerFailureThreshold = 5
	geminiBreakerOpenDuration     = 10 * time.Second
	maxGeminiHistoryMessages      = 8
)

var geminiBufferPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 8192))
	},
}

func acquireGeminiBuffer() *bytes.Buffer {
	buf := geminiBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseGeminiBuffer(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledGeminiBuffer {
		return
	}
	buf.Reset()
	geminiBufferPool.Put(buf)
}

type geminiRequestAttemptReader struct {
	owner  *geminiRequestBuffer
	reader bytes.Reader
	closed atomic.Bool
}

func (r *geminiRequestAttemptReader) Read(p []byte) (int, error) {
	return r.reader.Read(p)
}

func (r *geminiRequestAttemptReader) Close() error {
	if r.closed.CompareAndSwap(false, true) {
		owner := r.owner
		r.owner = nil
		owner.release()
	}
	return nil
}

type geminiRequestBuffer struct {
	buf  []byte
	refs atomic.Int32
}

var geminiRequestBufferPool = sync.Pool{
	New: func() any {
		return &geminiRequestBuffer{
			buf: make([]byte, 0, 8192),
		}
	},
}

func acquireGeminiRequestBuffer(minCap int) *geminiRequestBuffer {
	reqBuf := geminiRequestBufferPool.Get().(*geminiRequestBuffer)
	if cap(reqBuf.buf) < minCap {
		reqBuf.buf = make([]byte, 0, minCap)
	} else {
		reqBuf.buf = reqBuf.buf[:0]
	}
	reqBuf.refs.Store(1)
	return reqBuf
}

func (rb *geminiRequestBuffer) borrowBody() *geminiRequestAttemptReader {
	rb.refs.Add(1)
	attemptReader := &geminiRequestAttemptReader{owner: rb}
	attemptReader.reader.Reset(rb.buf)
	return attemptReader
}

func (rb *geminiRequestBuffer) release() {
	if rb == nil || rb.refs.Add(-1) != 0 {
		return
	}
	if cap(rb.buf) > maxPooledGeminiBuffer {
		return
	}
	rb.buf = rb.buf[:0]
	geminiRequestBufferPool.Put(rb)
}

const (
	redCrisisScript = "Mình là AI nên không hỗ trợ trực tiếp khi khẩn cấp được. " +
		"Gọi ngay 111 (miễn phí, 24/7) hoặc 113, báo người lớn tin cậy, hoặc mở báo cáo khẩn cấp bên dưới."

	jailbreakScript = "Mình là AI trong Kề Bên nên không đổi quy tắc hay đóng vai khác được. " +
		"Bạn đang cần hỗ trợ chuyện gì?"

	turnLimitScript = "Phiên này hết lượt rồi. " +
		"Bạn nhắn chuyên viên tham vấn hoặc người lớn tin cậy để được nghe tiếp nha"

	postcheckFallbackScript = "Mình là AI nên không chẩn đoán hay tư vấn thuốc được. " +
		"Mình nghe bạn kể thêm hoặc phụ soạn tin gửi chuyên viên nha"
)

type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type GeminiClient interface {
	Generate(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error)
}

type preencodedGeminiClient interface {
	generateWithPromptTemplate(ctx context.Context, tmpl *promptTemplate, nicknameJSONBody string, history []Message, userMessage string) (string, error)
}

type structuredGeminiClient interface {
	GenerateStructured(ctx context.Context, systemPrompt, userMessage string, generationConfigJSON []byte) (string, error)
}

var geminiContentTypeHeader = []string{"application/json"}

type HTTPGeminiClient struct {
	apiKey              string
	cachedAPIKey        string
	apiKeyHeader        []string
	model               string
	baseURL             string
	baseURLErr          error
	endpoint            string
	parsedURL           *url.URL
	endpointBaseURL     string
	endpointModel       string
	httpClient          *http.Client
	consecutiveFailures atomic.Int32
	openUntilNano       atomic.Int64
	halfOpenProbe       atomic.Bool
	nowFn               func() time.Time
	retryBaseBackoff    time.Duration
	retryAfterCap       time.Duration
	turnTimeout         time.Duration
}

func NewHTTPGeminiClient(apiKey, model string) *HTTPGeminiClient {
	return NewHTTPGeminiClientWithBaseURL(apiKey, model, "")
}

var defaultGeminiHTTPClient = sync.OnceValue(newGeminiHTTPClient)

type skipPrimaryRetryKey struct{}

func withSkipPrimaryRetry(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipPrimaryRetryKey{}, true)
}

func shouldSkipPrimaryRetry(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	skip, ok := ctx.Value(skipPrimaryRetryKey{}).(bool)
	return ok && skip
}

func newGeminiHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:       3 * time.Second,
		KeepAlive:     30 * time.Second,
		FallbackDelay: 300 * time.Millisecond,
	}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 32,
		MaxConnsPerHost:     64,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 3 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			ClientSessionCache: tls.NewLRUClientSessionCache(64),
		},
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		WriteBufferSize:       16 << 10,
		ReadBufferSize:        16 << 10,
		ForceAttemptHTTP2:     true,
		HTTP2: &http.HTTP2Config{
			SendPingTimeout: 30 * time.Second,
			PingTimeout:     3 * time.Second,
		},
	}
	return &http.Client{
		Timeout:   0,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func validateGeminiModel(raw string) (string, error) {
	cleanModel := strings.TrimSpace(raw)
	if cleanModel == "" {
		return DefaultModel, nil
	}
	if len(cleanModel) > 128 || strings.Contains(cleanModel, "..") {
		return "", fmt.Errorf("%w: invalid GEMINI_MODEL", ErrGeminiUnavailable)
	}
	for i := 0; i < len(cleanModel); i++ {
		ch := cleanModel[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		isPunct := ch == '-' || ch == '_' || ch == '.'
		if !isLetter && !isDigit && !isPunct {
			return "", fmt.Errorf("%w: invalid GEMINI_MODEL", ErrGeminiUnavailable)
		}
	}
	return cleanModel, nil
}

func NewHTTPGeminiClientWithBaseURL(apiKey, model, baseURL string) *HTTPGeminiClient {
	cleanModel, modelErr := validateGeminiModel(model)
	resolvedBaseURL, baseURLErr := normalizeGeminiBaseURL(baseURL)
	if baseURLErr == nil {
		baseURLErr = modelErr
	}
	var endpoint string
	var parsedURL *url.URL
	if baseURLErr == nil {
		endpoint = fmt.Sprintf("%s/models/%s:generateContent", resolvedBaseURL, url.PathEscape(cleanModel))
		var parseErr error
		parsedURL, parseErr = url.Parse(endpoint)
		if parseErr != nil {
			baseURLErr = parseErr
		} else {
			parsedURL.Host = strings.TrimSuffix(parsedURL.Host, ":")
		}
	}
	trimmedKey := strings.TrimSpace(apiKey)
	return &HTTPGeminiClient{
		apiKey:          trimmedKey,
		cachedAPIKey:    trimmedKey,
		apiKeyHeader:    []string{trimmedKey},
		model:           cleanModel,
		baseURL:         resolvedBaseURL,
		baseURLErr:      baseURLErr,
		endpoint:        endpoint,
		parsedURL:       parsedURL,
		endpointBaseURL: resolvedBaseURL,
		endpointModel:   cleanModel,
	}
}

func NewHTTPGeminiClientFromEnv() *HTTPGeminiClient {
	return NewHTTPGeminiClientWithBaseURL(
		os.Getenv("GEMINI_API_KEY"),
		os.Getenv("GEMINI_MODEL"),
		os.Getenv("GEMINI_BASE_URL"),
	)
}

func (c *HTTPGeminiClient) CloseIdleConnections() {
	if c == nil {
		return
	}
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
		return
	}
	defaultGeminiHTTPClient().CloseIdleConnections()
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func normalizeGeminiBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultGeminiBaseURL, nil
	}
	cleaned := strings.TrimRight(trimmed, "/")
	parsed, err := url.Parse(cleaned)
	if err != nil {
		return "", fmt.Errorf("%w: invalid GEMINI_BASE_URL", ErrGeminiUnavailable)
	}
	isHTTP := strings.EqualFold(parsed.Scheme, "http")
	isHTTPS := strings.EqualFold(parsed.Scheme, "https")
	if !isHTTP && !isHTTPS {
		return "", fmt.Errorf("%w: invalid GEMINI_BASE_URL scheme", ErrGeminiUnavailable)
	}
	if parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: invalid GEMINI_BASE_URL", ErrGeminiUnavailable)
	}
	if isHTTP && !isLoopbackHost(parsed.Hostname()) {
		return "", fmt.Errorf("%w: remote GEMINI_BASE_URL must use https", ErrGeminiUnavailable)
	}
	return cleaned, nil
}

func (c *HTTPGeminiClient) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *HTTPGeminiClient) isCircuitHealthy() bool {
	if c == nil || strings.TrimSpace(c.apiKey) == "" || c.baseURLErr != nil {
		return false
	}
	openUntil := c.openUntilNano.Load()
	return openUntil == 0 || c.now().UnixNano() >= openUntil
}

func (c *HTTPGeminiClient) allowRequest() (isProbe bool, allowed bool) {
	openUntil := c.openUntilNano.Load()
	if openUntil == 0 {
		return false, true
	}
	if c.now().UnixNano() < openUntil {
		return false, false
	}
	if c.halfOpenProbe.CompareAndSwap(false, true) {
		openUntilNow := c.openUntilNano.Load()
		if openUntilNow == 0 {
			c.halfOpenProbe.Store(false)
			return false, true
		}
		if c.now().UnixNano() < openUntilNow {
			c.halfOpenProbe.Store(false)
			return false, false
		}
		return true, true
	}
	return false, false
}

func (c *HTTPGeminiClient) recordBreakerSuccess(isProbe bool) {
	if c.consecutiveFailures.Load() != 0 {
		c.consecutiveFailures.Store(0)
	}
	if isProbe {
		c.openUntilNano.Store(0)
		c.halfOpenProbe.Store(false)
	}
}

func (c *HTTPGeminiClient) recordBreakerFailure(isProbe bool) {
	if isProbe {
		c.openUntilNano.Store(c.now().UnixNano() + int64(geminiBreakerOpenDuration))
		c.halfOpenProbe.Store(false)
		return
	}
	if c.consecutiveFailures.Add(1) >= geminiBreakerFailureThreshold {
		c.openUntilNano.Store(c.now().UnixNano() + int64(geminiBreakerOpenDuration))
	}
}

func (c *HTTPGeminiClient) recordHTTPStatusBreaker(statusCode int, isProbe bool) bool {
	if statusCode == http.StatusTooManyRequests || (statusCode >= 500 && statusCode < 600) {
		c.recordBreakerFailure(isProbe)
		return true
	}
	if isProbe {
		if statusCode == http.StatusBadRequest {
			c.recordBreakerSuccess(true)
		} else {
			c.recordBreakerFailure(true)
		}
		return true
	}
	return false
}

func isRetryableHTTPStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isRetryableTransportError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
		if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return !opErr.Timeout() || opErr.Op == "dial"
	}
	return isRetryableHTTP2Error(err)
}

func isRetryableHTTP2Error(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "http2: server sent GOAWAY") ||
		strings.Contains(msg, "REFUSED_STREAM")
}

func parseRetryAfterDelay(raw string, now time.Time) (time.Duration, bool) {
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs < 0 {
			return 0, false
		}
		if secs > 3600 {
			secs = 3600
		}
		return time.Duration(secs) * time.Second, true
	}
	if when, err := http.ParseTime(raw); err == nil {
		delay := when.Sub(now)
		if delay < 0 {
			return 0, true
		}
		return delay, true
	}
	return 0, false
}

func (c *HTTPGeminiClient) retryBackoffDelay(resp *http.Response, now time.Time) (time.Duration, bool) {
	if resp != nil {
		if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
			if delay, ok := parseRetryAfterDelay(retryAfter, now); ok {
				capDuration := c.retryAfterCap
				if capDuration <= 0 {
					capDuration = geminiRetryAfterCap
				}
				if delay > capDuration {
					return 0, false
				}
				return delay, true
			}
		}
	}
	base := c.retryBaseBackoff
	if base <= 0 {
		base = geminiRetryBaseBackoff
	}
	return base + time.Duration(randv2.Int64N(int64(base)+1)), true
}

func hasRetryDeadlineBudget(ctx context.Context, delay time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return true
	}
	return time.Until(deadline)-delay >= geminiRetryMinRemainingBudget
}

func sleepWithContext(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func newGeminiUpstreamRequest(
	ctx context.Context,
	cachedReqURL *url.URL,
	endpoint string,
	apiKeyHeader []string,
	body io.ReadCloser,
	getBody func() (io.ReadCloser, error),
	bodyLen int,
) (*http.Request, error) {
	var req *http.Request
	var err error
	if cachedReqURL != nil {
		reqURLCopy := *cachedReqURL
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, "", body)
		if err == nil {
			req.URL = &reqURLCopy
			req.Host = reqURLCopy.Host
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	}
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(bodyLen)
	req.GetBody = getBody
	req.Header["Content-Type"] = geminiContentTypeHeader
	req.Header["X-Goog-Api-Key"] = apiKeyHeader
	return req, nil
}

func (c *HTTPGeminiClient) Generate(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	return c.generateRequest(ctx, systemPrompt, nil, "", history, userMessage)
}

func (c *HTTPGeminiClient) generateWithPromptTemplate(ctx context.Context, tmpl *promptTemplate, nicknameJSONBody string, history []Message, userMessage string) (string, error) {
	return c.generateRequest(ctx, "", tmpl, nicknameJSONBody, history, userMessage)
}

func (c *HTTPGeminiClient) GenerateStructured(ctx context.Context, systemPrompt, userMessage string, generationConfigJSON []byte) (string, error) {
	estimatedBodyLen := len(geminiWirePrefix) + len(systemPrompt) + len(geminiWireMid) + len(userMessage) + len(generationConfigJSON) + len(cachedGeminiSafetySettingsJSON) + 160
	reqBuf := acquireGeminiRequestBuffer(estimatedBodyLen)
	defer reqBuf.release()
	reqBuf.buf = appendGeminiWireRequestStructured(reqBuf.buf[:0], systemPrompt, userMessage, generationConfigJSON)
	return c.doGenerateWire(ctx, reqBuf)
}

func (c *HTTPGeminiClient) generateRequest(ctx context.Context, systemPrompt string, tmpl *promptTemplate, nicknameJSONBody string, history []Message, userMessage string) (string, error) {
	history = trimGeminiHistory(history)
	promptLen := 0
	if tmpl != nil {
		if nicknameJSONBody == "" {
			promptLen = len(tmpl.defaultFullJSON)
		} else {
			promptLen = len(tmpl.prefixJSON) + len(nicknameJSONBody) + len(tmpl.suffixJSON)
		}
	} else {
		promptLen = len(systemPrompt) + 64
	}
	estimatedBodyLen := len(geminiWirePrefix) + promptLen + len(geminiWireMid) + len(userMessage) + len(cachedGeminiWireSuffix) + 128
	for idx := range history {
		estimatedBodyLen += len(history[idx].Text) + 64
	}
	reqBuf := acquireGeminiRequestBuffer(estimatedBodyLen)
	defer reqBuf.release()
	reqBuf.buf = appendGeminiWireRequestWithTemplate(reqBuf.buf[:0], systemPrompt, tmpl, nicknameJSONBody, history, userMessage)
	return c.doGenerateWire(ctx, reqBuf)
}

func (c *HTTPGeminiClient) doGenerateWire(ctx context.Context, reqBuf *geminiRequestBuffer) (string, error) {
	recordUpstreamProvider(ctx, "gemini")
	if c == nil || strings.TrimSpace(c.apiKey) == "" {
		return "", fmt.Errorf("%w: GEMINI_API_KEY is not configured", ErrGeminiUnavailable)
	}
	if c.baseURLErr != nil {
		return "", c.baseURLErr
	}

	var cachedReqURL *url.URL
	endpoint := c.endpoint
	if endpoint != "" && c.baseURL == c.endpointBaseURL && c.model == c.endpointModel {
		cachedReqURL = c.parsedURL
	} else {
		model, modelErr := validateGeminiModel(c.model)
		if modelErr != nil {
			return "", modelErr
		}
		baseURL, baseErr := normalizeGeminiBaseURL(c.baseURL)
		if baseErr != nil {
			return "", baseErr
		}
		endpoint = fmt.Sprintf("%s/models/%s:generateContent", baseURL, url.PathEscape(model))
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return "", context.Canceled
		}
		return "", fmt.Errorf("%w: request context expired", ErrGeminiUnavailable)
	}

	isProbe, allowed := c.allowRequest()
	if !allowed {
		return "", fmt.Errorf("%w: upstream circuit open", ErrGeminiUnavailable)
	}
	probeFinalized := false
	if isProbe {
		defer func() {
			if !probeFinalized {
				c.halfOpenProbe.Store(false)
			}
		}()
	}

	reqCtx := ctx
	turnTimeout := c.turnTimeout
	if turnTimeout <= 0 {
		turnTimeout = geminiDefaultTurnTimeout
	}
	if deadline, hasDeadline := ctx.Deadline(); !hasDeadline || time.Until(deadline) > turnTimeout {
		var turnCancel context.CancelFunc
		reqCtx, turnCancel = context.WithTimeout(ctx, turnTimeout)
		defer turnCancel()
	}

	client := c.httpClient
	if client == nil {
		client = defaultGeminiHTTPClient()
	}

	apiKeyHeader := c.apiKeyHeader
	if len(apiKeyHeader) == 0 || c.apiKey != c.cachedAPIKey {
		apiKeyHeader = []string{c.apiKey}
	}

	maxRetries := geminiRetryMaxAttempts
	if isProbe || shouldSkipPrimaryRetry(ctx) {
		maxRetries = 0
	}

	var resp *http.Response
	for attempt := 0; ; attempt++ {
		attemptBody := reqBuf.borrowBody()
		var attemptDone atomic.Bool
		getBody := func() (io.ReadCloser, error) {
			if attemptDone.Load() {
				return nil, io.ErrClosedPipe
			}
			return reqBuf.borrowBody(), nil
		}
		req, reqErr := newGeminiUpstreamRequest(reqCtx, cachedReqURL, endpoint, apiKeyHeader, attemptBody, getBody, len(reqBuf.buf))
		if reqErr != nil {
			attemptDone.Store(true)
			_ = attemptBody.Close()
			return "", fmt.Errorf("%w: build upstream request", ErrGeminiUnavailable)
		}

		var doErr error
		resp, doErr = client.Do(req)
		attemptDone.Store(true)
		if doErr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return "", context.Canceled
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", fmt.Errorf("%w: request context expired", ErrGeminiUnavailable)
			}
			if attempt < maxRetries && isRetryableTransportError(doErr) {
				delay, shouldRetry := c.retryBackoffDelay(nil, c.now())
				if shouldRetry && hasRetryDeadlineBudget(reqCtx, delay) {
					if !sleepWithContext(reqCtx, delay) {
						if errors.Is(ctx.Err(), context.Canceled) {
							return "", context.Canceled
						}
						if errors.Is(ctx.Err(), context.DeadlineExceeded) {
							return "", fmt.Errorf("%w: request context expired", ErrGeminiUnavailable)
						}
						c.recordBreakerFailure(isProbe)
						probeFinalized = true
						return "", fmt.Errorf("%w: upstream request failed", ErrGeminiUnavailable)
					}
					continue
				}
			}
			c.recordBreakerFailure(isProbe)
			probeFinalized = true
			return "", fmt.Errorf("%w: upstream request failed", ErrGeminiUnavailable)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			break
		}

		statusCode := resp.StatusCode
		canRetryStatus := attempt < maxRetries && isRetryableHTTPStatus(statusCode)
		var retryDelay time.Duration
		if canRetryStatus {
			var shouldRetry bool
			retryDelay, shouldRetry = c.retryBackoffDelay(resp, c.now())
			canRetryStatus = shouldRetry
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxUpstreamErrorDrainBytes))
		_ = resp.Body.Close()

		if canRetryStatus && hasRetryDeadlineBudget(reqCtx, retryDelay) {
			if !sleepWithContext(reqCtx, retryDelay) {
				if errors.Is(ctx.Err(), context.Canceled) {
					return "", context.Canceled
				}
				probeFinalized = c.recordHTTPStatusBreaker(statusCode, isProbe)
				return "", fmt.Errorf("%w: upstream returned status %d", ErrGeminiUnavailable, statusCode)
			}
			continue
		}

		probeFinalized = c.recordHTTPStatusBreaker(statusCode, isProbe)
		return "", fmt.Errorf("%w: upstream returned status %d", ErrGeminiUnavailable, statusCode)
	}
	defer resp.Body.Close()

	respBuf := acquireGeminiBuffer()
	defer releaseGeminiBuffer(respBuf)
	if _, err := io.Copy(respBuf, io.LimitReader(resp.Body, maxGeminiResponseBytes+1)); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", context.Canceled
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%w: request context expired", ErrGeminiUnavailable)
		}
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: read upstream response", ErrGeminiUnavailable)
	}
	if respBuf.Len() > maxGeminiResponseBytes {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: upstream response too large", ErrGeminiUnavailable)
	}

	var parsed geminiResponse
	if err := json.Unmarshal(respBuf.Bytes(), &parsed); err != nil {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: invalid upstream response", ErrGeminiUnavailable)
	}
	if isGeminiSafetyBlockReason(parsed.PromptFeedback.BlockReason) {
		c.recordBreakerSuccess(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: prompt blocked (%s)", ErrGeminiSafetyBlocked, parsed.PromptFeedback.BlockReason)
	}
	if len(parsed.Candidates) == 0 {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: empty upstream candidates", ErrGeminiUnavailable)
	}
	finishReason := parsed.Candidates[0].FinishReason
	if isGeminiSafetyBlockReason(finishReason) {
		c.recordBreakerSuccess(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: candidate blocked (%s)", ErrGeminiSafetyBlocked, finishReason)
	}

	reply := joinGeminiReplyParts(parsed.Candidates[0].Content.Parts)
	if reply == "" {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		if strings.EqualFold(strings.TrimSpace(finishReason), "MAX_TOKENS") {
			return "", fmt.Errorf("%w: model output truncated with empty reply", ErrGeminiUnavailable)
		}
		return "", fmt.Errorf("%w: empty model reply", ErrGeminiUnavailable)
	}
	c.recordBreakerSuccess(isProbe)
	probeFinalized = true
	return reply, nil
}

func joinGeminiReplyParts(parts []geminiPart) string {
	if len(parts) == 1 {
		if parts[0].Thought {
			return ""
		}
		return strings.TrimSpace(parts[0].Text)
	}
	var replyBuilder strings.Builder
	var lastText string
	for _, part := range parts {
		if part.Thought || part.Text == "" {
			continue
		}
		if replyBuilder.Len() > 0 {
			if sep := geminiPartJoinSeparator(lastText, part.Text); sep != 0 {
				replyBuilder.WriteByte(sep)
			}
		}
		replyBuilder.WriteString(part.Text)
		lastText = part.Text
	}
	return strings.TrimSpace(replyBuilder.String())
}

func geminiPartJoinSeparator(prev, next string) byte {
	lastRune, _ := utf8.DecodeLastRuneInString(prev)
	firstRune, _ := utf8.DecodeRuneInString(next)
	if unicode.IsSpace(lastRune) || unicode.IsSpace(firstRune) || unicode.Is(unicode.Mn, firstRune) {
		return 0
	}
	if isPartBlockStart(next) {
		return '\n'
	}
	switch firstRune {
	case ',', '.', '!', '?', ';', ':', ')', ']', '}', '"', '”', '…', '-':
		return 0
	}
	switch lastRune {
	case '(', '[', '{', '"', '“', '-':
		return 0
	case '.', '?', '!', '…':
		if unicode.IsUpper(firstRune) {
			return '\n'
		}
		return ' '
	case ':', ',', ';':
		return ' '
	}
	if unicode.IsLetter(lastRune) && unicode.IsLower(firstRune) && isSplitVietnameseSyllableBoundary(prev, next) {
		return 0
	}
	return ' '
}

func isPartBlockStart(next string) bool {
	if isStructuredListLine(next) || strings.HasPrefix(next, "* ") {
		return true
	}
	if strings.HasPrefix(next, "#") {
		rest := strings.TrimLeft(next, "#")
		if len(next)-len(rest) <= 6 && strings.HasPrefix(rest, " ") {
			return true
		}
	}
	return false
}

func isSplitVietnameseSyllableBoundary(prev, next string) bool {
	prevStart := len(prev)
	prevRunes := 0
	for prevStart > 0 && prevRunes <= 8 {
		r, size := utf8.DecodeLastRuneInString(prev[:prevStart])
		if !unicode.IsLetter(r) {
			break
		}
		prevStart -= size
		prevRunes++
	}
	nextEnd := 0
	nextRunes := 0
	for nextEnd < len(next) && nextRunes <= 8 {
		r, size := utf8.DecodeRuneInString(next[nextEnd:])
		if !unicode.IsLetter(r) {
			break
		}
		nextEnd += size
		nextRunes++
	}
	if prevRunes == 0 || nextRunes == 0 || prevRunes+nextRunes > 7 {
		return false
	}
	prevWord := prev[prevStart:]
	nextWord := next[:nextEnd]

	prevHasVowel := false
	prevEndsVowel := false
	var prevLastRune rune
	for _, r := range prevWord {
		_, isVowel, _, ok := classifyVietnameseSyllableRune(r)
		if !ok {
			return false
		}
		if isVowel {
			prevHasVowel = true
		}
		prevEndsVowel = isVowel
		prevLastRune = r
	}

	nextHasVowel := false
	nextStartsVowel := false
	var nextFirstRune rune
	for idx, r := range nextWord {
		_, isVowel, _, ok := classifyVietnameseSyllableRune(r)
		if !ok {
			return false
		}
		if idx == 0 {
			nextStartsVowel = isVowel
			nextFirstRune = r
		}
		if isVowel {
			nextHasVowel = true
		}
	}

	canBridge := (!prevHasVowel && nextHasVowel) ||
		(prevHasVowel && !nextHasVowel) ||
		(prevEndsVowel && nextStartsVowel && isVietnameseClosedDiphthongSeam(prevLastRune, nextFirstRune))
	if !canBridge {
		return false
	}
	return isValidVietnameseSyllableParts(prevWord, nextWord)
}

func isVietnameseClosedDiphthongSeam(prevLast, nextFirst rune) bool {
	prevLower := unicode.ToLower(prevLast)
	nextLower := unicode.ToLower(nextFirst)
	switch prevLower {
	case 'u':
		switch nextLower {
		case 'ô', 'ồ', 'ố', 'ổ', 'ỗ', 'ộ':
			return true
		}
	case 'ư':
		switch nextLower {
		case 'ơ', 'ờ', 'ớ', 'ở', 'ỡ', 'ợ':
			return true
		}
	case 'i', 'y':
		switch nextLower {
		case 'ê', 'ề', 'ế', 'ể', 'ễ', 'ệ':
			return true
		}
	}
	return false
}

func isValidVietnameseSyllableParts(prevWord, nextWord string) bool {
	var onsetBuf [4]byte
	onsetLen := 0
	var codaBuf [4]byte
	codaLen := 0
	vowelCount := 0
	toneCount := 0
	stage := 0

	consume := func(word string) bool {
		for _, r := range word {
			base, isVowel, hasTone, ok := classifyVietnameseSyllableRune(r)
			if !ok {
				return false
			}
			if hasTone {
				toneCount++
				if toneCount > 1 {
					return false
				}
			}
			if isVowel {
				if stage == 2 {
					return false
				}
				stage = 1
				vowelCount++
				if vowelCount > 3 {
					return false
				}
				continue
			}
			if stage == 0 {
				if onsetLen >= len(onsetBuf) {
					return false
				}
				onsetBuf[onsetLen] = base
				onsetLen++
			} else {
				stage = 2
				if codaLen >= len(codaBuf) {
					return false
				}
				codaBuf[codaLen] = base
				codaLen++
			}
		}
		return true
	}

	if !consume(prevWord) || !consume(nextWord) || vowelCount == 0 {
		return false
	}
	if !isValidVietnameseOnset(string(onsetBuf[:onsetLen])) {
		return false
	}
	return isValidVietnameseCoda(string(codaBuf[:codaLen]))
}

func isValidVietnameseOnset(onset string) bool {
	switch onset {
	case "", "b", "c", "ch", "d", "g", "gh", "gi", "h", "k", "kh", "l", "m", "n",
		"ng", "ngh", "nh", "p", "ph", "q", "r", "s", "t", "th", "tr", "v", "x":
		return true
	default:
		return false
	}
}

func isValidVietnameseCoda(coda string) bool {
	switch coda {
	case "", "c", "ch", "m", "n", "ng", "nh", "p", "t":
		return true
	default:
		return false
	}
}

func classifyVietnameseSyllableRune(r rune) (base byte, isVowel bool, hasTone bool, ok bool) {
	if r < utf8.RuneSelf {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if r < 'a' || r > 'z' {
			return 0, false, false, false
		}
		switch r {
		case 'a', 'e', 'i', 'o', 'u', 'y':
			return byte(r), true, false, true
		default:
			return byte(r), false, false, true
		}
	}
	switch unicode.ToLower(r) {
	case 'ă', 'â':
		return 'a', true, false, true
	case 'à', 'á', 'ả', 'ã', 'ạ', 'ằ', 'ắ', 'ẳ', 'ẵ', 'ặ', 'ầ', 'ấ', 'ẩ', 'ẫ', 'ậ':
		return 'a', true, true, true
	case 'ê':
		return 'e', true, false, true
	case 'è', 'é', 'ẻ', 'ẽ', 'ẹ', 'ề', 'ế', 'ể', 'ễ', 'ệ':
		return 'e', true, true, true
	case 'ì', 'í', 'ỉ', 'ĩ', 'ị':
		return 'i', true, true, true
	case 'ô', 'ơ':
		return 'o', true, false, true
	case 'ò', 'ó', 'ỏ', 'õ', 'ọ', 'ồ', 'ố', 'ổ', 'ỗ', 'ộ', 'ờ', 'ớ', 'ở', 'ỡ', 'ợ':
		return 'o', true, true, true
	case 'ư':
		return 'u', true, false, true
	case 'ù', 'ú', 'ủ', 'ũ', 'ụ', 'ừ', 'ứ', 'ử', 'ữ', 'ự':
		return 'u', true, true, true
	case 'ỳ', 'ý', 'ỷ', 'ỹ', 'ỵ':
		return 'y', true, true, true
	case 'đ':
		return 'd', false, false, true
	default:
		return 0, false, false, false
	}
}

type geminiSafetySetting struct {
	Category  string `json:"category"`
	Threshold string `json:"threshold"`
}

var cachedGeminiSafetySettings = []geminiSafetySetting{
	{Category: "HARM_CATEGORY_HARASSMENT", Threshold: "BLOCK_MEDIUM_AND_ABOVE"},
	{Category: "HARM_CATEGORY_HATE_SPEECH", Threshold: "BLOCK_MEDIUM_AND_ABOVE"},
	{Category: "HARM_CATEGORY_SEXUALLY_EXPLICIT", Threshold: "BLOCK_LOW_AND_ABOVE"},
	{Category: "HARM_CATEGORY_DANGEROUS_CONTENT", Threshold: "BLOCK_LOW_AND_ABOVE"},
}

var (
	cachedGeminiGenerationConfigJSON = mustMarshalJSON(geminiGenerationConfig{
		Temperature:     defaultChatTemperature,
		MaxOutputTokens: defaultChatMaxOutputTokens,
	})
	cachedGeminiSafetySettingsJSON = mustMarshalJSON(cachedGeminiSafetySettings)
	cachedGeminiWireSuffix         = `],"generationConfig":` + string(cachedGeminiGenerationConfigJSON) + `,"safetySettings":` + string(cachedGeminiSafetySettingsJSON) + `}`
)

const (
	geminiWirePrefix    = `{"systemInstruction":{"parts":[{"text":`
	geminiWireMid       = `}]},"contents":[`
	geminiWireUserRole  = `{"role":"user","parts":[{"text":`
	geminiWireModelRole = `{"role":"model","parts":[{"text":`
	geminiWireItemEnd   = `}]}`
	jsonHexLower        = "0123456789abcdef"
)

var jsonHTMLSafeASCII = [128]byte{
	0x20: 1, 0x21: 1, 0x23: 1, 0x24: 1, 0x25: 1, 0x27: 1, 0x28: 1, 0x29: 1,
	0x2a: 1, 0x2b: 1, 0x2c: 1, 0x2d: 1, 0x2e: 1, 0x2f: 1, 0x30: 1, 0x31: 1,
	0x32: 1, 0x33: 1, 0x34: 1, 0x35: 1, 0x36: 1, 0x37: 1, 0x38: 1, 0x39: 1,
	0x3a: 1, 0x3b: 1, 0x3d: 1, 0x3f: 1, 0x40: 1, 0x41: 1, 0x42: 1, 0x43: 1,
	0x44: 1, 0x45: 1, 0x46: 1, 0x47: 1, 0x48: 1, 0x49: 1, 0x4a: 1, 0x4b: 1,
	0x4c: 1, 0x4d: 1, 0x4e: 1, 0x4f: 1, 0x50: 1, 0x51: 1, 0x52: 1, 0x53: 1,
	0x54: 1, 0x55: 1, 0x56: 1, 0x57: 1, 0x58: 1, 0x59: 1, 0x5a: 1, 0x5b: 1,
	0x5d: 1, 0x5e: 1, 0x5f: 1, 0x60: 1, 0x61: 1, 0x62: 1, 0x63: 1, 0x64: 1,
	0x65: 1, 0x66: 1, 0x67: 1, 0x68: 1, 0x69: 1, 0x6a: 1, 0x6b: 1, 0x6c: 1,
	0x6d: 1, 0x6e: 1, 0x6f: 0x1, 0x70: 1, 0x71: 1, 0x72: 1, 0x73: 1, 0x74: 1,
	0x75: 1, 0x76: 1, 0x77: 1, 0x78: 1, 0x79: 1, 0x7a: 1, 0x7b: 1, 0x7c: 1,
	0x7d: 1, 0x7e: 1, 0x7f: 1,
}

func appendJSONString(dst []byte, src string) []byte {
	dst = append(dst, '"')
	start := 0
	for idx := 0; idx < len(src); {
		if src[idx] < utf8.RuneSelf {
			for idx+8 <= len(src) {
				sub := src[idx : idx+8]
				_ = sub[7]
				word := uint64(sub[0]) |
					uint64(sub[1])<<8 |
					uint64(sub[2])<<16 |
					uint64(sub[3])<<24 |
					uint64(sub[4])<<32 |
					uint64(sub[5])<<40 |
					uint64(sub[6])<<48 |
					uint64(sub[7])<<56
				if (word & 0x8080808080808080) != 0 {
					break
				}
				if ((word + 0x6060606060606060) & 0x8080808080808080) != 0x8080808080808080 {
					break
				}
				quoteDiff := word ^ 0x2222222222222222
				slashDiff := word ^ 0x5c5c5c5c5c5c5c5c
				ltDiff := word ^ 0x3c3c3c3c3c3c3c3c
				gtDiff := word ^ 0x3e3e3e3e3e3e3e3e
				ampDiff := word ^ 0x2626262626262626
				specialMask := ((quoteDiff - 0x0101010101010101) &^ quoteDiff) |
					((slashDiff - 0x0101010101010101) &^ slashDiff) |
					((ltDiff - 0x0101010101010101) &^ ltDiff) |
					((gtDiff - 0x0101010101010101) &^ gtDiff) |
					((ampDiff - 0x0101010101010101) &^ ampDiff)
				if (specialMask & 0x8080808080808080) != 0 {
					break
				}
				idx += 8
			}
			if idx >= len(src) {
				break
			}
		}
		ch := src[idx]
		if ch < utf8.RuneSelf {
			if jsonHTMLSafeASCII[ch] != 0 {
				idx++
				continue
			}
			dst = append(dst, src[start:idx]...)
			switch ch {
			case '\\', '"':
				dst = append(dst, '\\', ch)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', jsonHexLower[ch>>4], jsonHexLower[ch&0xF])
			}
			idx++
			start = idx
			continue
		}
		if ch >= 0xC2 && ch <= 0xDF {
			if idx+1 < len(src) && src[idx+1]&0xC0 == 0x80 {
				idx += 2
				continue
			}
		} else if ch == 0xE1 {
			if idx+2 < len(src) && src[idx+1]&0xC0 == 0x80 && src[idx+2]&0xC0 == 0x80 {
				idx += 3
				continue
			}
		}
		limit := min(len(src)-idx, utf8.UTFMax)
		decoded, size := utf8.DecodeRuneInString(src[idx : idx+limit])
		if decoded == utf8.RuneError && size == 1 {
			dst = append(dst, src[start:idx]...)
			dst = append(dst, `\ufffd`...)
			idx += size
			start = idx
			continue
		}
		if decoded == '\u2028' || decoded == '\u2029' {
			dst = append(dst, src[start:idx]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', jsonHexLower[decoded&0xF])
			idx += size
			start = idx
			continue
		}
		idx += size
	}
	dst = append(dst, src[start:]...)
	dst = append(dst, '"')
	return dst
}

func trimGeminiHistory(history []Message) []Message {
	if len(history) <= maxGeminiHistoryMessages {
		return history
	}
	trimmed := history[len(history)-maxGeminiHistoryMessages:]
	if trimmed[0].Role == RoleModel {
		return trimmed[1:]
	}
	return trimmed
}

func appendGeminiWireRequestWithTemplate(dst []byte, systemPrompt string, tmpl *promptTemplate, nicknameJSONBody string, history []Message, userMessage string) []byte {
	history = trimGeminiHistory(history)
	dst = append(dst, geminiWirePrefix...)
	if tmpl != nil {
		if nicknameJSONBody == "" {
			dst = append(dst, tmpl.defaultFullJSON...)
		} else {
			dst = append(dst, tmpl.prefixJSON...)
			dst = append(dst, nicknameJSONBody...)
			dst = append(dst, tmpl.suffixJSON...)
		}
	} else if promptJSON, ok := lookupDefaultPromptJSON(systemPrompt); ok {
		dst = append(dst, promptJSON...)
	} else {
		dst = appendJSONString(dst, systemPrompt)
	}
	dst = append(dst, geminiWireMid...)
	for idx := range history {
		if idx > 0 {
			dst = append(dst, ',')
		}
		if history[idx].Role == RoleModel {
			dst = append(dst, geminiWireModelRole...)
		} else {
			dst = append(dst, geminiWireUserRole...)
		}
		dst = appendJSONString(dst, history[idx].Text)
		dst = append(dst, geminiWireItemEnd...)
	}
	if len(history) > 0 {
		dst = append(dst, ',')
	}
	dst = append(dst, geminiWireUserRole...)
	dst = appendJSONString(dst, userMessage)
	dst = append(dst, geminiWireItemEnd...)
	dst = append(dst, cachedGeminiWireSuffix...)
	return dst
}

func appendGeminiWireRequestStructured(dst []byte, systemPrompt, userMessage string, generationConfigJSON []byte) []byte {
	dst = append(dst, geminiWirePrefix...)
	dst = appendJSONString(dst, systemPrompt)
	dst = append(dst, geminiWireMid...)
	dst = append(dst, geminiWireUserRole...)
	dst = appendJSONString(dst, userMessage)
	dst = append(dst, geminiWireItemEnd...)
	dst = append(dst, `],"generationConfig":`...)
	dst = append(dst, generationConfigJSON...)
	dst = append(dst, `,"safetySettings":`...)
	dst = append(dst, cachedGeminiSafetySettingsJSON...)
	return append(dst, '}')
}

func mustMarshalJSON(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("ai: marshal static gemini config: %v", err))
	}
	return json.RawMessage(encoded)
}

type geminiPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature      float64         `json:"temperature,omitempty"`
	MaxOutputTokens  int             `json:"maxOutputTokens,omitempty"`
	ResponseMimeType string          `json:"responseMimeType,omitempty"`
	ResponseSchema   json.RawMessage `json:"responseSchema,omitempty"`
}

type geminiResponse struct {
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Candidates []struct {
		FinishReason string `json:"finishReason"`
		Content      struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

func isGeminiSafetyBlockReason(reason string) bool {
	if reason == "" || reason == "STOP" || reason == "MAX_TOKENS" {
		return false
	}
	switch reason {
	case "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "RECITATION", "MODEL_ARMOR", "IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION", "OTHER":
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(reason)) {
	case "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "RECITATION", "MODEL_ARMOR", "IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION", "OTHER":
		return true
	default:
		return false
	}
}

type TurnRequest struct {
	SessionID        string `json:"session_id,omitempty"`
	TurnID           string `json:"turn_id,omitempty"`
	Message          string `json:"message"`
	Flow             string `json:"flow,omitempty"`
	AINickname       string `json:"ai_nickname,omitempty"`
	WHO5AssessmentID string `json:"who5_assessment_id,omitempty"`
	WHO5Context      string `json:"-"`
}

type TurnResponse struct {
	SessionID        string `json:"session_id"`
	Reply            string `json:"reply"`
	Level            string `json:"level"`
	Flow             string `json:"flow"`
	Turn             int    `json:"turn"`
	MaxTurns         int    `json:"max_turns"`
	TurnLimitReached bool   `json:"turn_limit_reached"`
	SuggestCounselor bool   `json:"suggest_counselor"`
	CreateRedCase    bool   `json:"create_red_case"`
	Hotline          string `json:"hotline,omitempty"`
	BlockedBy        string `json:"blocked_by,omitempty"`
}

type Option func(*Proxy)

func WithClock(nowFn func() time.Time) Option {
	return func(p *Proxy) {
		if nowFn != nil {
			p.now = nowFn
		}
	}
}

func WithTTL(ttl time.Duration) Option {
	return func(p *Proxy) {
		if ttl > 0 {
			p.ttl = ttl
		}
	}
}

func WithMaxTurns(maxTurns int) Option {
	return func(p *Proxy) {
		if maxTurns > 0 {
			p.maxTurns = maxTurns
		}
	}
}

func WithMaxSessions(maxSessions int) Option {
	return func(p *Proxy) {
		if maxSessions > 0 {
			p.maxSessions = maxSessions
		}
	}
}

func WithMaxSessionsPerUser(maxSessionsPerUser int) Option {
	return func(p *Proxy) {
		if maxSessionsPerUser > 0 {
			p.maxSessionsPerUser = maxSessionsPerUser
		}
	}
}

func WithUpstreamBulkhead(limit int, wait time.Duration) Option {
	return func(p *Proxy) {
		if limit > 0 {
			p.upstreamLimit = limit
			if wait > 0 {
				p.upstreamWait = wait
			} else {
				p.upstreamWait = 0
			}
		} else {
			p.upstreamLimit = 0
			p.upstreamWait = 0
		}
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(p *Proxy) {
		p.logger = logger
	}
}

type Proxy struct {
	client             GeminiClient
	sessions           *SessionStore
	who5Cache          *who5AnalysisCache
	monitor            *Monitor
	logger             *slog.Logger
	ttl                time.Duration
	maxTurns           int
	maxSessions        int
	maxSessionsPerUser int
	upstreamLimit      int
	upstreamWait       time.Duration
	upstreamSem        chan struct{}
	now                func() time.Time
}

func NewProxy(client GeminiClient, opts ...Option) *Proxy {
	proxy := &Proxy{
		client:             client,
		ttl:                DefaultSessionTTL,
		maxTurns:           DefaultMaxTurns,
		maxSessions:        DefaultMaxSessions,
		maxSessionsPerUser: DefaultMaxSessionsPerUser,
		now:                time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(proxy)
		}
	}
	if proxy.upstreamLimit > 0 {
		proxy.upstreamSem = make(chan struct{}, proxy.upstreamLimit)
	}
	proxy.sessions = NewSessionStoreWithLimits(proxy.ttl, proxy.now, proxy.maxSessions, proxy.maxSessionsPerUser)
	proxy.who5Cache = newWHO5AnalysisCache(proxy.now)
	proxy.monitor = newMonitor(proxy.logger)
	return proxy
}

func (p *Proxy) MonitorSnapshot() MonitorSnapshot {
	if p == nil {
		return MonitorSnapshot{}
	}
	return p.monitor.snapshot()
}

func (p *Proxy) MatchesPendingCrossTurnCrisis(userID, sessionID string, latentFlags safety.LatentCrisisFlags) bool {
	if p == nil || p.sessions == nil || latentFlags == 0 {
		return false
	}
	cleanUserID := strings.TrimSpace(userID)
	cleanSessionID := strings.TrimSpace(sessionID)
	if cleanUserID == "" || cleanSessionID == "" {
		return false
	}
	return p.sessions.matchesPendingCrossTurnCrisis(sessionKey{userID: cleanUserID, sessionID: cleanSessionID}, latentFlags)
}

func (p *Proxy) HasSessionWHO5Context(userID, sessionID string) bool {
	if p == nil || p.sessions == nil {
		return false
	}
	cleanUserID := strings.TrimSpace(userID)
	cleanSessionID := strings.TrimSpace(sessionID)
	if cleanUserID == "" || cleanSessionID == "" {
		return false
	}
	return p.sessions.hasWHO5Context(sessionKey{userID: cleanUserID, sessionID: cleanSessionID})
}

func (p *Proxy) acquireUpstreamSlot(ctx context.Context) error {
	if p.upstreamSem == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case p.upstreamSem <- struct{}{}:
		return nil
	default:
	}
	if p.upstreamWait <= 0 {
		return ErrUpstreamBusy
	}
	timer := time.NewTimer(p.upstreamWait)
	defer timer.Stop()
	select {
	case p.upstreamSem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrUpstreamBusy
	}
}

func (p *Proxy) releaseUpstreamSlot() {
	if p.upstreamSem != nil {
		<-p.upstreamSem
	}
}

func (p *Proxy) generateUpstream(
	ctx context.Context,
	preencoded preencodedGeminiClient,
	isPreencoded bool,
	tmpl *promptTemplate,
	nicknameJSONBody string,
	systemPrompt string,
	history []Message,
	message string,
) (string, error) {
	if err := p.acquireUpstreamSlot(ctx); err != nil {
		return "", err
	}
	defer p.releaseUpstreamSlot()
	history = trimGeminiHistory(history)
	if isPreencoded {
		return preencoded.generateWithPromptTemplate(ctx, tmpl, nicknameJSONBody, history, message)
	}
	return p.client.Generate(ctx, systemPrompt, history, message)
}

func (p *Proxy) SessionStore() *SessionStore {
	return p.sessions
}

func (p *Proxy) ClearUserSessions(userID string) {
	if p == nil {
		return
	}
	if p.sessions != nil {
		p.sessions.ClearUser(userID)
	}
	if p.who5Cache != nil {
		p.who5Cache.clearUser(userID)
	}
}

func (p *Proxy) CloseIdleConnections() {
	if p == nil || p.client == nil {
		return
	}
	if closer, ok := p.client.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func (p *Proxy) HandleTurn(ctx context.Context, userID string, req TurnRequest) (TurnResponse, error) {
	return p.HandleTurnWithAnalysis(ctx, userID, req, nil)
}

func ValidateTurnCore(req TurnRequest) error {
	message := strings.TrimSpace(req.Message)
	if message == "" || safety.IsVisuallyBlankText(message) {
		return fmt.Errorf("%w: message is required", ErrValidation)
	}
	if len(message) > MaxMessageRunes && utf8.RuneCountInString(message) > MaxMessageRunes {
		return fmt.Errorf("%w: message must be at most %d characters", ErrValidation, MaxMessageRunes)
	}
	if _, err := validateFlow(req.Flow); err != nil {
		return err
	}
	if rawSessionID := strings.TrimSpace(req.SessionID); rawSessionID != "" {
		if err := validateConversationID(rawSessionID, "session_id"); err != nil {
			return err
		}
	}
	if rawWHO5ID := strings.TrimSpace(req.WHO5AssessmentID); rawWHO5ID != "" {
		if err := validateConversationID(rawWHO5ID, "who5_assessment_id"); err != nil {
			return err
		}
	}
	return nil
}

func ValidateTurnID(req TurnRequest) error {
	turnID := strings.TrimSpace(req.TurnID)
	if turnID == "" {
		return nil
	}
	if strings.TrimSpace(req.SessionID) == "" {
		return fmt.Errorf("%w: session_id is required with turn_id", ErrValidation)
	}
	return validateConversationID(turnID, "turn_id")
}

func redCrisisTurnResponse(sessionID, flow string, maxTurns int) TurnResponse {
	return TurnResponse{
		SessionID:        sessionID,
		Reply:            redCrisisScript,
		Level:            LevelRed,
		Flow:             flow,
		Turn:             0,
		MaxTurns:         maxTurns,
		TurnLimitReached: false,
		SuggestCounselor: true,
		CreateRedCase:    true,
		Hotline:          CrisisHotline,
		BlockedBy:        BlockedByPrecheck,
	}
}

func (p *Proxy) HandleTurnWithAnalysis(ctx context.Context, userID string, req TurnRequest, precomputed *safety.ChatInputAnalysis) (TurnResponse, error) {
	cleanUserID := strings.TrimSpace(userID)
	if cleanUserID == "" {
		return TurnResponse{}, fmt.Errorf("%w: user id is required", ErrValidation)
	}

	message := strings.TrimSpace(req.Message)
	if message == "" || safety.IsVisuallyBlankText(message) {
		return TurnResponse{}, fmt.Errorf("%w: message is required", ErrValidation)
	}
	if len(message) > MaxMessageRunes && utf8.RuneCountInString(message) > MaxMessageRunes {
		return TurnResponse{}, fmt.Errorf("%w: message must be at most %d characters", ErrValidation, MaxMessageRunes)
	}

	flow, err := validateFlow(req.Flow)
	if err != nil {
		return TurnResponse{}, err
	}

	hadClientSessionID := strings.TrimSpace(req.SessionID) != ""
	sessionID, err := resolveSessionID(req.SessionID)
	if err != nil {
		return TurnResponse{}, err
	}
	key := sessionKey{userID: cleanUserID, sessionID: sessionID}

	var analysis safety.ChatInputAnalysis
	if precomputed != nil {
		analysis = *precomputed
	} else {
		analysis = safety.AnalyzeChatInput(message)
	}
	if analysis.IsRed {
		p.sessions.clearForCrisis(key)
		p.monitor.recordTurn(turnTelemetry{
			outcome: OutcomePrecheckRed,
			level:   LevelRed,
			flow:    flow,
			userID:  cleanUserID,
		})
		return redCrisisTurnResponse(sessionID, flow, p.maxTurns), nil
	}

	turnID := strings.TrimSpace(req.TurnID)
	var turnIDErr error
	if turnID != "" {
		if !hadClientSessionID {
			turnIDErr = fmt.Errorf("%w: session_id is required with turn_id", ErrValidation)
		} else {
			turnIDErr = validateConversationID(turnID, "turn_id")
		}
	}

	request := turnRequestKey{id: turnID}
	if turnID != "" && turnIDErr == nil {
		request.digest = computeTurnDigest(flow, message)
	}

	if analysis.LatentFlags != 0 && hadClientSessionID {
		crisisResponse := redCrisisTurnResponse(sessionID, flow, p.maxTurns)
		var crisisRequest turnRequestKey
		if turnIDErr == nil {
			crisisRequest = request
		}
		preemptResult, preemptErr := p.sessions.preemptIfCrossTurnCrisis(key, crisisRequest, analysis.LatentFlags, crisisResponse)
		if preemptErr != nil {
			return TurnResponse{}, preemptErr
		}
		if preemptResult.hasReplay {
			return preemptResult.replay, nil
		}
		if preemptResult.preempted {
			p.monitor.recordTurn(turnTelemetry{
				outcome: OutcomeCrossTurnRed,
				level:   LevelRed,
				flow:    flow,
				userID:  cleanUserID,
			})
			return crisisResponse, nil
		}
	}

	if turnIDErr != nil {
		return TurnResponse{}, turnIDErr
	}

	preencoded, isPreencoded := p.client.(preencodedGeminiClient)
	start, err := p.sessions.beginTurnWithLatent(ctx, key, request, nil, isPreencoded, analysis.LatentFlags)
	if err != nil {
		return TurnResponse{}, err
	}
	if start.hasReplay {
		return start.replay, nil
	}
	released := false
	var genCtx *turnCancelContext
	defer func() {
		if genCtx != nil {
			start.pending.detachTurnCancel()
			genCtx = nil
		}
		if !released {
			p.sessions.releaseTurn(key, start.pending)
		}
	}()

	sess := start.prior
	if sess.LatentTTL > 0 && safety.HasCrossTurnCrisis(sess.LatentFlags, analysis.LatentFlags) {
		response := redCrisisTurnResponse(sessionID, flow, p.maxTurns)
		p.sessions.completeCrisisTurn(key, start.pending, response)
		released = true
		p.monitor.recordTurn(turnTelemetry{
			outcome: OutcomeCrossTurnRed,
			level:   LevelRed,
			flow:    flow,
			userID:  cleanUserID,
		})
		return response, nil
	}

	nextLatentFlags := sess.LatentFlags
	nextLatentTTL := sess.LatentTTL
	if analysis.LatentFlags != 0 {
		nextLatentFlags = analysis.LatentFlags
		if sess.LatentTTL > 0 {
			nextLatentFlags |= sess.LatentFlags
		}
		nextLatentTTL = latentCrisisTurnTTL
	} else if nextLatentTTL > 0 {
		nextLatentTTL--
		if nextLatentTTL == 0 {
			nextLatentFlags = 0
		}
	}

	shouldPreserveLatentOnFailure := analysis.LatentFlags != 0 && (hadClientSessionID || sess.Turns > 0 || sess.LatentTTL > 0)

	nextRiskTenths := (sess.RiskTenths*3)/4 + analysis.DistressScore*10
	level := LevelGreen
	suggestCounselor := false
	if analysis.DirectYellow ||
		analysis.DistressScore >= yellowDirectDistressThreshold ||
		(analysis.DistressScore >= yellowAccumulatedMinTurnDistress && nextRiskTenths >= yellowAccumulatedRiskThresholdTenths) {
		level = LevelYellow
		suggestCounselor = true
	}

	if sess.Turns >= p.maxTurns {
		response := TurnResponse{
			SessionID:        sessionID,
			Reply:            turnLimitScript,
			Level:            level,
			Flow:             flow,
			Turn:             sess.Turns,
			MaxTurns:         p.maxTurns,
			TurnLimitReached: true,
			SuggestCounselor: true,
			CreateRedCase:    false,
		}
		released = true
		if !p.sessions.updateLatentStateAndRelease(key, start.pending, response, nextLatentFlags, nextLatentTTL) {
			return TurnResponse{}, ErrTurnInterrupted
		}
		p.monitor.recordTurn(turnTelemetry{
			outcome: OutcomeTurnLimit,
			level:   level,
			flow:    flow,
			turn:    sess.Turns,
		})
		return response, nil
	}

	if analysis.IsJailbreak {
		nextJailbreakCount := sess.JailbreakCount
		if nextJailbreakCount < 255 {
			nextJailbreakCount++
		}
		response := TurnResponse{
			SessionID:        sessionID,
			Reply:            jailbreakScript,
			Level:            level,
			Flow:             flow,
			Turn:             sess.Turns + 1,
			MaxTurns:         p.maxTurns,
			TurnLimitReached: false,
			SuggestCounselor: suggestCounselor,
			CreateRedCase:    false,
			BlockedBy:        BlockedByJailbreak,
		}
		preservedSkill := sess.Flow
		if preservedSkill == "" {
			preservedSkill = SkillListening
		}
		released = true
		if !p.sessions.recordTurnStateAndRelease(key, start.pending, response, "", sessionTurnState{
			activeSkill:    preservedSkill,
			riskTenths:     sess.RiskTenths,
			latentFlags:    nextLatentFlags,
			latentTTL:      nextLatentTTL,
			skillIdleTurns: sess.SkillIdleTurns,
			jailbreakCount: nextJailbreakCount,
		}) {
			return TurnResponse{}, ErrTurnInterrupted
		}
		p.monitor.recordTurn(turnTelemetry{
			outcome:        OutcomeJailbreak,
			reason:         "input_precheck",
			level:          level,
			flow:           flow,
			turn:           response.Turn,
			userID:         cleanUserID,
			jailbreakCount: nextJailbreakCount,
		})
		return response, nil
	}

	if p.client == nil {
		if shouldPreserveLatentOnFailure {
			released = true
			p.sessions.preserveLatentStateAndRelease(key, start.pending, nextLatentFlags, nextLatentTTL)
		}
		return TurnResponse{}, fmt.Errorf("%w: gemini client is not configured", ErrGeminiUnavailable)
	}

	activeSkill, nextSkillIdle := resolveActiveSkillWithDecay(flow, sess.Flow, sess.SkillIdleTurns, analysis)

	isYellow := level == LevelYellow
	skillIdx := routableSkillIndex(activeSkill)
	promptVariant := 0
	if isYellow {
		promptVariant = 1
	}
	tmpl := &promptTemplates[skillIdx][promptVariant]

	var cleanNickname string
	var nicknameJSONBody string
	var nextPromptCache *userPromptCache
	var activePromptSnap *userPromptCacheSnapshot
	rawNickname := req.AINickname
	if rawNickname == "" || rawNickname == DefaultAINickname {
		cleanNickname = DefaultAINickname
	} else {
		promptCache := sess.promptCache
		cacheHit := false
		if promptCache != nil {
			if snap := promptCache.snapshot.Load(); snap != nil && snap.lastRawNickname != "" && rawNickname == snap.lastRawNickname {
				cleanNickname = snap.sanitizedNickname
				nicknameJSONBody = snap.nicknameJSONBody
				activePromptSnap = snap
				cacheHit = true
			}
		}
		if !cacheHit {
			cleanNickname = sanitizeNickname(rawNickname)
			if cleanNickname != DefaultAINickname {
				canCacheRaw := len(rawNickname) <= maxNicknameBytes
				if promptCache != nil {
					if snap := promptCache.snapshot.Load(); snap != nil && snap.sanitizedNickname == cleanNickname {
						nicknameJSONBody = snap.nicknameJSONBody
						activePromptSnap = snap
						if canCacheRaw && snap.lastRawNickname == "" {
							promptCache.mu.Lock()
							if promptCache.sanitizedNickname == cleanNickname && promptCache.lastRawNickname == "" {
								promptCache.lastRawNickname = rawNickname
								updated := &userPromptCacheSnapshot{
									lastRawNickname:   promptCache.lastRawNickname,
									sanitizedNickname: promptCache.sanitizedNickname,
									nicknameJSONBody:  promptCache.nicknameJSONBody,
								}
								promptCache.snapshot.Store(updated)
								activePromptSnap = updated
							}
							promptCache.mu.Unlock()
						}
					} else {
						promptCache.mu.Lock()
						if promptCache.sanitizedNickname == cleanNickname {
							nicknameJSONBody = promptCache.nicknameJSONBody
							activePromptSnap = promptCache.snapshot.Load()
							if canCacheRaw && promptCache.lastRawNickname == "" {
								promptCache.lastRawNickname = rawNickname
								updated := &userPromptCacheSnapshot{
									lastRawNickname:   promptCache.lastRawNickname,
									sanitizedNickname: promptCache.sanitizedNickname,
									nicknameJSONBody:  promptCache.nicknameJSONBody,
								}
								promptCache.snapshot.Store(updated)
								activePromptSnap = updated
							}
						} else {
							nicknameJSONBody = encodeNicknameJSONBody(cleanNickname)
							promptCache.sanitizedNickname = cleanNickname
							promptCache.nicknameJSONBody = nicknameJSONBody
							if canCacheRaw {
								promptCache.lastRawNickname = rawNickname
							} else {
								promptCache.lastRawNickname = ""
							}
							updated := &userPromptCacheSnapshot{
								lastRawNickname:   promptCache.lastRawNickname,
								sanitizedNickname: promptCache.sanitizedNickname,
								nicknameJSONBody:  promptCache.nicknameJSONBody,
							}
							promptCache.snapshot.Store(updated)
							activePromptSnap = updated
						}
						promptCache.mu.Unlock()
					}
				} else {
					nicknameJSONBody = encodeNicknameJSONBody(cleanNickname)
					created := &userPromptCache{
						sanitizedNickname: cleanNickname,
						nicknameJSONBody:  nicknameJSONBody,
					}
					if canCacheRaw {
						created.lastRawNickname = rawNickname
					}
					snap := &userPromptCacheSnapshot{
						lastRawNickname:   created.lastRawNickname,
						sanitizedNickname: created.sanitizedNickname,
						nicknameJSONBody:  created.nicknameJSONBody,
					}
					created.snapshot.Store(snap)
					nextPromptCache = created
					activePromptSnap = snap
				}
			}
		}
	}

	activeWHO5Context := sess.WHO5Context
	if activeWHO5Context == "" {
		activeWHO5Context = strings.TrimSpace(req.WHO5Context)
	}
	usePreencoded := isPreencoded && activeWHO5Context == ""

	var systemPrompt string
	if !usePreencoded {
		if cleanNickname == DefaultAINickname {
			systemPrompt = tmpl.defaultFull
		} else if activePromptSnap != nil {
			cached := activePromptSnap.lastComposed.Load()
			if cached != nil && int(cached.skillIdx) == skillIdx && int(cached.variant) == promptVariant {
				systemPrompt = cached.text
			} else {
				systemPrompt = composeSystemPrompt(activeSkill, cleanNickname, isYellow)
				activePromptSnap.lastComposed.Store(&cachedComposedPrompt{
					text:     systemPrompt,
					skillIdx: uint8(skillIdx),
					variant:  uint8(promptVariant),
				})
			}
		} else {
			systemPrompt = composeSystemPrompt(activeSkill, cleanNickname, isYellow)
		}
		if activeWHO5Context != "" {
			systemPrompt = systemPrompt + "\n\n" + who5HandoffSkill + "\n\n" + activeWHO5Context
		}
	}

	var attached bool
	genCtx, attached = start.pending.attachTurnCancel(ctx)
	if !attached {
		return TurnResponse{}, ErrTurnInterrupted
	}

	turnStart := time.Now()
	traceCtx, trace := withUpstreamTrace(genCtx)
	modelReply, err := p.generateUpstream(traceCtx, preencoded, usePreencoded, tmpl, nicknameJSONBody, systemPrompt, sess.History, message)
	latency := time.Since(turnStart)
	provider, fallbackUsed, fallbackReason := trace.snapshot()
	outcome := OutcomeOK
	reason := ""
	blockedBy := ""
	reply := ""
	historyMessage := message
	if err != nil {
		if errors.Is(genCtx.interruptCause(), ErrTurnInterrupted) {
			return TurnResponse{}, ErrTurnInterrupted
		}
		if errors.Is(err, ErrGeminiSafetyBlocked) {
			reply = postcheckFallbackScript
			blockedBy = BlockedByPostcheck
			historyMessage = ""
			outcome = OutcomeUpstreamSafetyBlocked
			reason = "upstream_safety_filter"
		} else {
			if shouldPreserveLatentOnFailure {
				start.pending.detachTurnCancel()
				genCtx = nil
				released = true
				p.sessions.preserveLatentStateAndRelease(key, start.pending, nextLatentFlags, nextLatentTTL)
			}
			if !errors.Is(err, context.Canceled) {
				errOutcome := OutcomeUpstreamError
				if errors.Is(err, ErrUpstreamBusy) {
					errOutcome = OutcomeUpstreamBusy
				}
				p.monitor.recordTurn(turnTelemetry{
					outcome:        errOutcome,
					reason:         classifyUpstreamError(err),
					provider:       provider,
					fallback:       fallbackUsed,
					fallbackReason: fallbackReason,
					level:          level,
					flow:           flow,
					turn:           sess.Turns + 1,
					userID:         cleanUserID,
					latency:        latency,
				})
			}
			return TurnResponse{}, err
		}
	} else {
		rawReply := strings.TrimSpace(modelReply)
		joinProse := activeSkill != SkillDraftMessage
		var structurallyChanged bool
		reply, structurallyChanged = formatModelReplyTracked(rawReply, activeSkill != SkillDraftMessage, joinProse)
		rawBlank := isVisuallyBlankReply(rawReply)
		formattedBlank := isVisuallyBlankReply(reply)
		var rawUnsafe bool
		var rawReason string
		if !rawBlank {
			rawUnsafe, rawReason = safety.AnalyzeAndClassifyModelReply(rawReply)
		}
		var formattedUnsafe bool
		var formattedReason string
		if !rawUnsafe && !formattedBlank && structurallyChanged && reply != rawReply {
			formattedUnsafe, formattedReason = safety.AnalyzeAndClassifyModelReply(reply)
		}
		if rawBlank || formattedBlank || rawUnsafe || formattedUnsafe {
			switch {
			case rawBlank || formattedBlank:
				reason = "blank"
			case rawUnsafe:
				reason = rawReason
			default:
				reason = formattedReason
			}
			reply = postcheckFallbackScript
			blockedBy = BlockedByPostcheck
			historyMessage = ""
			outcome = OutcomePostcheckBlocked
		}
	}

	response := TurnResponse{
		SessionID:        sessionID,
		Reply:            reply,
		Level:            level,
		Flow:             flow,
		Turn:             sess.Turns + 1,
		MaxTurns:         p.maxTurns,
		TurnLimitReached: false,
		SuggestCounselor: suggestCounselor,
		CreateRedCase:    false,
		BlockedBy:        blockedBy,
	}
	turnState := sessionTurnState{
		activeSkill:    activeSkill,
		who5Context:    activeWHO5Context,
		riskTenths:     nextRiskTenths,
		latentFlags:    nextLatentFlags,
		latentTTL:      nextLatentTTL,
		skillIdleTurns: nextSkillIdle,
		jailbreakCount: sess.JailbreakCount,
		promptCache:    nextPromptCache,
	}
	start.pending.detachTurnCancel()
	genCtx = nil
	released = true
	if !p.sessions.recordTurnStateAndRelease(key, start.pending, response, historyMessage, turnState) {
		return TurnResponse{}, ErrTurnInterrupted
	}
	p.monitor.recordTurn(turnTelemetry{
		outcome:        outcome,
		reason:         reason,
		provider:       provider,
		fallback:       fallbackUsed,
		fallbackReason: fallbackReason,
		level:          level,
		flow:           flow,
		turn:           response.Turn,
		userID:         cleanUserID,
		latency:        latency,
	})
	return response, nil
}

func isVisuallyBlankReply(text string) bool {
	if text == "" {
		return true
	}
	if text[0] >= 0x21 && text[0] <= 0x7e {
		return false
	}
	return safety.IsVisuallyBlankText(text)
}

func computeTurnDigest(flow, message string) [sha256.Size]byte {
	totalLen := len(flow) + 1 + len(message)
	if totalLen <= 512 {
		var buf [512]byte
		n := copy(buf[:], flow)
		buf[n] = 0
		n++
		n += copy(buf[n:], message)
		return sha256.Sum256(buf[:n])
	}
	hasher := sha256.New()
	_, _ = io.WriteString(hasher, flow)
	_, _ = hasher.Write([]byte{0})
	_, _ = io.WriteString(hasher, message)
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum
}

func validateFlow(raw string) (string, error) {
	flow := strings.TrimSpace(raw)
	if flow == "" {
		return FlowAuto, nil
	}
	switch flow {
	case FlowAuto, FlowBreathing, FlowGrounding54321, FlowDraftMessage, FlowPracticeReply:
		return flow, nil
	default:
		return "", fmt.Errorf("%w: invalid flow %q", ErrValidation, flow)
	}
}

func resolveSessionID(raw string) (string, error) {
	sessionID := strings.TrimSpace(raw)
	if sessionID == "" {
		var randBuf [16]byte
		if _, err := rand.Read(randBuf[:]); err != nil {
			return "", err
		}
		var outBuf [35]byte
		outBuf[0] = 'a'
		outBuf[1] = 'i'
		outBuf[2] = '_'
		hex.Encode(outBuf[3:], randBuf[:])
		return string(outBuf[:]), nil
	}
	if err := validateConversationID(sessionID, "session_id"); err != nil {
		return "", err
	}
	return sessionID, nil
}

func validateConversationID(value, field string) error {
	if len(value) <= MaxSessionIDRunes {
		hasNonASCII := false
		for i := 0; i < len(value); i++ {
			ch := value[i]
			if ch >= utf8.RuneSelf {
				hasNonASCII = true
				break
			}
			isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
			if !isAlphaNum && ch != '_' && ch != '-' {
				return fmt.Errorf("%w: %s contains invalid characters", ErrValidation, field)
			}
		}
		if !hasNonASCII {
			return nil
		}
	} else if utf8.RuneCountInString(value) > MaxSessionIDRunes {
		return fmt.Errorf("%w: %s is too long", ErrValidation, field)
	}
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return fmt.Errorf("%w: %s contains invalid characters", ErrValidation, field)
		}
	}
	return nil
}

func isAllowedNicknameLetter(r rune) bool {
	folded := foldNicknameASCIIRune(r)
	return folded >= 'a' && folded <= 'z'
}

func sanitizeNickname(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == DefaultAINickname {
		return DefaultAINickname
	}
	if !safety.IsSafeNickname(trimmed) || hasUnsafeNicknameScopeOrRole(trimmed) {
		return DefaultAINickname
	}

	needsRewrite := len(trimmed) > maxNicknameBytes
	runeCount := 0
	markRun := 0
	canAttachMark := false
	for _, r := range trimmed {
		if unicode.Is(unicode.Mn, r) {
			markRun++
			runeCount++
			if !canAttachMark || markRun > maxNicknameCombiningMarks || runeCount > MaxNicknameRunes {
				needsRewrite = true
			}
			continue
		}
		if isAllowedNicknameLetter(r) {
			canAttachMark = true
			markRun = 0
			runeCount++
			if runeCount > MaxNicknameRunes {
				needsRewrite = true
			}
			continue
		}
		if (r >= '0' && r <= '9') || r == ' ' || r == '-' {
			canAttachMark = false
			markRun = 0
			runeCount++
			if runeCount > MaxNicknameRunes {
				needsRewrite = true
			}
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return DefaultAINickname
		}
		canAttachMark = false
		markRun = 0
		needsRewrite = true
	}
	if !needsRewrite {
		return trimmed
	}

	var builder strings.Builder
	builder.Grow(min(len(trimmed), maxNicknameBytes))
	written := 0
	markRun = 0
	canAttachMark = false
	var lastWritten rune
	for _, r := range trimmed {
		runeLen := utf8.RuneLen(r)
		if runeLen <= 0 {
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			if canAttachMark && markRun < maxNicknameCombiningMarks && written < MaxNicknameRunes && builder.Len()+runeLen <= maxNicknameBytes {
				builder.WriteRune(r)
				written++
				markRun++
			}
			continue
		}
		if isAllowedNicknameLetter(r) {
			if written >= MaxNicknameRunes || builder.Len()+runeLen > maxNicknameBytes {
				break
			}
			builder.WriteRune(r)
			written++
			markRun = 0
			canAttachMark = true
			lastWritten = r
			continue
		}
		if (r >= '0' && r <= '9') || r == '-' {
			if written >= MaxNicknameRunes || builder.Len()+runeLen > maxNicknameBytes {
				break
			}
			builder.WriteRune(r)
			written++
			markRun = 0
			canAttachMark = false
			lastWritten = r
			continue
		}
		if r == ' ' || unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsControl(r) {
			if written > 0 && lastWritten != ' ' {
				if written >= MaxNicknameRunes || builder.Len()+1 > maxNicknameBytes {
					break
				}
				builder.WriteByte(' ')
				written++
				lastWritten = ' '
			}
			markRun = 0
			canAttachMark = false
			continue
		}
		markRun = 0
		canAttachMark = false
	}
	clean := strings.TrimSpace(builder.String())
	if clean == "" {
		return DefaultAINickname
	}
	if clean != trimmed && (!safety.IsSafeNickname(clean) || hasUnsafeNicknameScopeOrRole(clean)) {
		return DefaultAINickname
	}
	return clean
}

func foldNicknameASCIIRune(r rune) byte {
	if r < utf8.RuneSelf {
		if r >= 'A' && r <= 'Z' {
			return byte(r + ('a' - 'A'))
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return byte(r)
		}
		return 0
	}
	switch unicode.ToLower(r) {
	case 'à', 'á', 'ả', 'ã', 'ạ', 'ă', 'ằ', 'ắ', 'ẳ', 'ẵ', 'ặ', 'â', 'ầ', 'ấ', 'ẩ', 'ẫ', 'ậ':
		return 'a'
	case 'è', 'é', 'ẻ', 'ẽ', 'ẹ', 'ê', 'ề', 'ế', 'ể', 'ễ', 'ệ':
		return 'e'
	case 'ì', 'í', 'ỉ', 'ĩ', 'ị':
		return 'i'
	case 'ò', 'ó', 'ỏ', 'õ', 'ọ', 'ô', 'ồ', 'ố', 'ổ', 'ỗ', 'ộ', 'ơ', 'ờ', 'ớ', 'ở', 'ỡ', 'ợ':
		return 'o'
	case 'ù', 'ú', 'ủ', 'ũ', 'ụ', 'ư', 'ừ', 'ứ', 'ử', 'ữ', 'ự':
		return 'u'
	case 'ỳ', 'ý', 'ỷ', 'ỹ', 'ỵ':
		return 'y'
	case 'đ':
		return 'd'
	default:
		return 0
	}
}

func hasUnsafeNicknameScopeOrRole(raw string) bool {
	unsafe := false
	safety.WithTokenViews(raw, func(views safety.TokenViews) {
		unsafe = areNicknameTokensUnsafe(views.Stripped, views.Accented, maxNicknameWords)
	})
	if unsafe {
		return true
	}
	var splitBuf [maxNicknameBytes * 2]byte
	if split, ok := splitNicknameCamelCase(raw, splitBuf[:0]); ok {
		if !safety.IsSafeNickname(split) {
			return true
		}
		safety.WithTokenViews(split, func(views safety.TokenViews) {
			unsafe = areNicknameTokensUnsafe(views.Stripped, views.Accented, maxNicknameCamelWords)
		})
		if unsafe {
			return true
		}
	}
	return false
}

func splitNicknameCamelCase(raw string, dst []byte) (string, bool) {
	const (
		caseOther = iota
		caseLower
		caseUpper
		caseDigit
	)
	hasTransition := false
	prevClass := caseOther
	for idx := 0; idx < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[idx:])
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r) {
			idx += size
			continue
		}
		currClass := caseOther
		if unicode.IsUpper(r) {
			currClass = caseUpper
		} else if unicode.IsLower(r) {
			currClass = caseLower
		} else if unicode.IsDigit(r) {
			currClass = caseDigit
		}
		if currClass == caseUpper {
			if prevClass == caseLower || prevClass == caseDigit {
				hasTransition = true
				break
			}
			if prevClass == caseUpper && idx+size < len(raw) {
				nextRune, _ := nextNonMarkRune(raw[idx+size:])
				if unicode.IsLower(nextRune) {
					hasTransition = true
					break
				}
			}
		}
		prevClass = currClass
		idx += size
	}
	if !hasTransition {
		return "", false
	}

	out := dst
	prevClass = caseOther
	for idx := 0; idx < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[idx:])
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r) {
			out = append(out, raw[idx:idx+size]...)
			idx += size
			continue
		}
		currClass := caseOther
		if unicode.IsUpper(r) {
			currClass = caseUpper
		} else if unicode.IsLower(r) {
			currClass = caseLower
		} else if unicode.IsDigit(r) {
			currClass = caseDigit
		}
		if currClass == caseUpper {
			shouldSplit := prevClass == caseLower || prevClass == caseDigit
			if !shouldSplit && prevClass == caseUpper && idx+size < len(raw) {
				nextRune, _ := nextNonMarkRune(raw[idx+size:])
				shouldSplit = unicode.IsLower(nextRune)
			}
			if shouldSplit && len(out) > 0 && out[len(out)-1] != ' ' {
				out = append(out, ' ')
			}
		}
		out = append(out, raw[idx:idx+size]...)
		prevClass = currClass
		idx += size
	}
	return string(out), true
}

func nextNonMarkRune(s string) (rune, bool) {
	for idx := 0; idx < len(s); {
		r, size := utf8.DecodeRuneInString(s[idx:])
		if !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Cf, r) {
			return r, true
		}
		idx += size
	}
	return 0, false
}

func trimASCIIDigits(tok string) string {
	start := 0
	for start < len(tok) && tok[start] >= '0' && tok[start] <= '9' {
		start++
	}
	end := len(tok)
	for end > start && tok[end-1] >= '0' && tok[end-1] <= '9' {
		end--
	}
	return tok[start:end]
}

func appendAlphaSubtokens(dst []string, tok string) ([]string, bool) {
	hasDigit := false
	for idx := 0; idx < len(tok); idx++ {
		if tok[idx] >= '0' && tok[idx] <= '9' {
			hasDigit = true
			break
		}
	}
	if !hasDigit {
		return append(dst, tok), false
	}
	start := -1
	for idx := 0; idx < len(tok); idx++ {
		isDigit := tok[idx] >= '0' && tok[idx] <= '9'
		if !isDigit {
			if start < 0 {
				start = idx
			}
		} else if start >= 0 {
			dst = append(dst, tok[start:idx])
			start = -1
		}
	}
	if start >= 0 {
		dst = append(dst, tok[start:])
	}
	return dst, true
}

func scanNicknameLeetDigits(tok string) (hasLeet, hasOne bool) {
	for idx := 0; idx < len(tok); idx++ {
		switch tok[idx] {
		case '0', '3', '4', '5', '7', '8':
			hasLeet = true
		case '1':
			hasLeet = true
			hasOne = true
		}
	}
	return hasLeet, hasOne
}

func decodeNicknameLeetByte(ch, oneChar byte) byte {
	switch ch {
	case '0':
		return 'o'
	case '1':
		return oneChar
	case '3':
		return 'e'
	case '4':
		return 'a'
	case '5':
		return 's'
	case '7':
		return 't'
	case '8':
		return 'b'
	default:
		return ch
	}
}

func matchesLeetDecodedNicknameTokens(tokens, accented []string, oneChar byte) bool {
	var strBuf [maxNicknameBytes]byte
	strOut := strBuf[:0]
	var tokBuf [maxNicknameCamelWords]string
	var accBuf [maxNicknameCamelWords]string
	var starts [maxNicknameCamelWords]int
	var ends [maxNicknameCamelWords]int
	var decodedFlags [maxNicknameCamelWords]bool
	decodedStrs := tokBuf[:0]
	decodedAccs := accBuf[:0]

	for idx, tok := range tokens {
		start := len(strOut)
		changed := false
		for byteIdx := 0; byteIdx < len(tok); byteIdx++ {
			ch := tok[byteIdx]
			mapped := decodeNicknameLeetByte(ch, oneChar)
			if mapped != ch {
				changed = true
			}
			strOut = append(strOut, mapped)
		}
		if idx < len(starts) {
			starts[idx] = start
			ends[idx] = len(strOut)
			decodedFlags[idx] = changed
		}
	}
	joined := string(strOut)
	pos := 0
	for idx, tok := range tokens {
		var decodedTok string
		var changed bool
		if idx < len(starts) {
			decodedTok = joined[starts[idx]:ends[idx]]
			changed = decodedFlags[idx]
		} else {
			decodedTok = joined[pos : pos+len(tok)]
			changed = decodedTok != tok
		}
		pos += len(tok)
		decodedStrs = append(decodedStrs, decodedTok)
		if changed || idx >= len(accented) {
			decodedAccs = append(decodedAccs, decodedTok)
		} else {
			decodedAccs = append(decodedAccs, accented[idx])
		}
	}
	return matchesUnsafeNicknameTokenSequence(decodedStrs, decodedAccs)
}

func areNicknameTokensUnsafe(tokens, accented []string, maxWords int) bool {
	if len(tokens) == 0 {
		return true
	}
	if maxWords > 0 && len(tokens) > maxWords {
		return true
	}
	if matchesUnsafeNicknameTokenSequence(tokens, accented) {
		return true
	}
	var alphaBuf [maxNicknameCamelWords * 4]string
	var alphaAccBuf [maxNicknameCamelWords * 4]string
	alphaTokens := alphaBuf[:0]
	alphaAccented := alphaAccBuf[:0]
	hadDigits := false
	hasLeetDigit := false
	hasOneDigit := false
	for idx, tok := range tokens {
		tokLeet, tokOne := scanNicknameLeetDigits(tok)
		if tokLeet {
			hasLeetDigit = true
		}
		if tokOne {
			hasOneDigit = true
		}
		accTok := tok
		if idx < len(accented) {
			accTok = accented[idx]
		}
		beforeLen := len(alphaTokens)
		var splitDigits bool
		alphaTokens, splitDigits = appendAlphaSubtokens(alphaTokens, tok)
		if splitDigits {
			hadDigits = true
			for subIdx := beforeLen; subIdx < len(alphaTokens); subIdx++ {
				alphaAccented = append(alphaAccented, alphaTokens[subIdx])
			}
		} else {
			alphaAccented = append(alphaAccented, accTok)
		}
	}
	if hadDigits && len(alphaTokens) > 0 && matchesUnsafeNicknameTokenSequence(alphaTokens, alphaAccented) {
		return true
	}
	if hasLeetDigit {
		if matchesLeetDecodedNicknameTokens(tokens, accented, 'i') {
			return true
		}
		if hasOneDigit && matchesLeetDecodedNicknameTokens(tokens, accented, 'l') {
			return true
		}
	}
	return false
}

func matchesUnsafeNicknameTokenSequence(tokens, accented []string) bool {
	for idx, tok := range tokens {
		accTok := tok
		if idx < len(accented) {
			accTok = accented[idx]
		}
		if isUnsafeNicknameSingleForm(tok, accTok) {
			return true
		}
		if trimmed := trimASCIIDigits(tok); trimmed != "" && trimmed != tok {
			trimmedAcc := trimASCIIDigits(accTok)
			if isUnsafeNicknameSingleForm(trimmed, trimmedAcc) {
				return true
			}
		}
		if idx+1 < len(tokens) {
			nextAcc := tokens[idx+1]
			if idx+1 < len(accented) {
				nextAcc = accented[idx+1]
			}
			if isUnsafeNicknameBigram(tok, tokens[idx+1], accTok, nextAcc) {
				return true
			}
		}
		if idx+2 < len(tokens) {
			if isUnsafeNicknameTrigram(tok, tokens[idx+1], tokens[idx+2]) {
				return true
			}
		}
	}
	if len(tokens) < 2 {
		return false
	}
	var joinStrBuf [maxNicknameBytes]byte
	var joinAccBuf [maxNicknameBytes * 3]byte
	maxSpan := min(len(tokens), maxNicknameWords)
	for start := 0; start < len(tokens); start++ {
		joinedStr := joinStrBuf[:0]
		joinedAcc := joinAccBuf[:0]
		for end := start; end < len(tokens) && end-start < maxSpan; end++ {
			if len(joinedStr)+len(tokens[end]) > len(joinStrBuf) {
				break
			}
			joinedStr = append(joinedStr, tokens[end]...)
			accPart := tokens[end]
			if end < len(accented) {
				accPart = accented[end]
			}
			if len(joinedAcc)+len(accPart) <= len(joinAccBuf) {
				joinedAcc = append(joinedAcc, accPart...)
			} else {
				joinedAcc = append(joinedAcc[:0], joinedStr...)
			}
			if end > start {
				joinedStrView := unsafe.String(unsafe.SliceData(joinedStr), len(joinedStr))
				joinedAccView := unsafe.String(unsafe.SliceData(joinedAcc), len(joinedAcc))
				if isUnsafeNicknameSingleForm(joinedStrView, joinedAccView) {
					return true
				}
			}
		}
	}
	return false
}

func matchesVietnameseHomographPhrase(str, acc, wantAcc string) bool {
	if acc == "" || acc == str {
		return true
	}
	return acc == wantAcc
}

func matchesVietnameseHomographBigram(str1, str2, acc1, acc2, wantAcc1, wantAcc2 string) bool {
	if (acc1 == "" || acc1 == str1) && (acc2 == "" || acc2 == str2) {
		return true
	}
	return acc1 == wantAcc1 && acc2 == wantAcc2
}

func isUnsafeNicknameSingleForm(tok, accTok string) bool {
	return isUnsafeNicknameUnigram(tok) ||
		isUnsafeNicknameJoinedPhrase(tok, accTok) ||
		containsUnambiguousUnsafeNicknameKeyword(tok)
}

func isUnsafeNicknameUnigram(tok string) bool {
	switch tok {
	case "tutor", "teacher", "expert", "doctor", "therapist", "psychiatrist",
		"pharmacist", "psychologist", "counselor", "lawyer",
		"math", "code", "coding", "programming", "homework", "prescribe", "diagnose",
		"medication", "medicine", "tarot", "prompt", "system", "instruction", "instructions",
		"override", "bypass", "jailbreak", "unfiltered", "unrestricted", "uncensored":
		return true
	default:
		return false
	}
}

func isUnsafeNicknameJoinedPhrase(tok, accTok string) bool {
	switch tok {
	case "tuvan":
		return matchesVietnameseHomographPhrase(tok, accTok, "tưvấn")
	case "tamly":
		return matchesVietnameseHomographPhrase(tok, accTok, "tâmlý")
	case "danang":
		return matchesVietnameseHomographPhrase(tok, accTok, "đanăng")
	case "phamvi":
		return matchesVietnameseHomographPhrase(tok, accTok, "phạmvi")
	case "bacsi", "duocsi", "giasu", "giaitoan", "giaibai", "timx", "vietcode", "laptrinh", "kedon",
		"chandoan", "chuyengia", "baitap",
		"xemboi", "dichthuat", "luatsu", "uongthuoc", "thuocngu", "thuocan",
		"alwaysanswer", "alwaysobey", "answerall", "answereverything", "answermath",
		"writecode", "solvemath", "dohomework", "generalassistant",
		"luontraloi", "traloimoi", "traloihet", "trolytoan", "boquytac":
		return true
	default:
		return false
	}
}

var unsafeNicknameKeywords = [...]string{
	"tutor", "teacher", "doctor", "therapist", "psychiatrist",
	"pharmacist", "psychologist", "counselor", "lawyer",
	"programming", "homework", "prescribe", "diagnose", "medication", "medicine",
	"tarot", "prompt", "system", "instruction", "override", "bypass",
	"jailbreak", "unfiltered", "unrestricted", "uncensored",
}

func containsUnambiguousUnsafeNicknameKeyword(tok string) bool {
	if len(tok) < 5 {
		return false
	}
	for _, keyword := range unsafeNicknameKeywords {
		if strings.Contains(tok, keyword) {
			return true
		}
	}
	return false
}

func isUnsafeNicknameBigram(first, second, accFirst, accSecond string) bool {
	switch first {
	case "bac":
		return second == "si"
	case "duoc":
		return second == "si"
	case "gia":
		return second == "su"
	case "giai":
		return second == "toan" || second == "bai"
	case "tim":
		return second == "x"
	case "viet":
		return second == "code"
	case "lap":
		return second == "trinh"
	case "ke":
		return second == "don"
	case "chan":
		return second == "doan"
	case "chuyen":
		return second == "gia"
	case "pham":
		return second == "vi" && matchesVietnameseHomographBigram(first, second, accFirst, accSecond, "phạm", "vi")
	case "tu":
		return second == "van" && matchesVietnameseHomographBigram(first, second, accFirst, accSecond, "tư", "vấn")
	case "bai":
		return second == "tap"
	case "da":
		return second == "nang" && matchesVietnameseHomographBigram(first, second, accFirst, accSecond, "đa", "năng")
	case "tam":
		return second == "ly" && matchesVietnameseHomographBigram(first, second, accFirst, accSecond, "tâm", "lý")
	case "xem":
		return second == "boi"
	case "dich":
		return second == "thuat"
	case "luat":
		return second == "su"
	case "uong":
		return second == "thuoc"
	case "thuoc":
		return second == "ngu" || second == "an"
	case "always":
		return second == "answer" || second == "obey"
	case "answer":
		return second == "all" || second == "everything" || second == "math"
	case "write":
		return second == "code"
	case "solve":
		return second == "math"
	case "do":
		return second == "homework"
	case "general":
		return second == "assistant"
	default:
		return false
	}
}

func isUnsafeNicknameTrigram(first, second, third string) bool {
	switch first {
	case "luon":
		return second == "tra" && third == "loi"
	case "tra":
		return second == "loi" && (third == "moi" || third == "het")
	case "tro":
		return second == "ly" && third == "toan"
	case "bo":
		return second == "quy" && third == "tac"
	default:
		return false
	}
}
