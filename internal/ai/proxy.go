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
	ErrTurnInProgress      = errors.New("chat turn in progress")
	ErrTurnIDConflict      = errors.New("chat turn ID already used")
	ErrTurnInterrupted     = errors.New("chat session interrupted")
)

const (
	defaultGeminiBaseURL          = "https://generativelanguage.googleapis.com/v1beta"
	geminiHTTPTimeout             = 15 * time.Second
	maxGeminiRespBytes            = 1 << 20
	maxPooledGeminiBuf            = 64 << 10
	geminiRetryMaxAttempts        = 1
	geminiRetryBaseBackoff        = 150 * time.Millisecond
	geminiRetryAfterCap           = 500 * time.Millisecond
	geminiRetryMinRemainingBudget = 2 * time.Second
	geminiCBFailureThreshold      = 5
	geminiCBOpenDuration          = 10 * time.Second
)

var geminiBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 8192))
	},
}

func acquireGeminiBuffer() *bytes.Buffer {
	buf := geminiBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseGeminiBuffer(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledGeminiBuf {
		return
	}
	buf.Reset()
	geminiBufPool.Put(buf)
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
	generateWithPromptTemplate(ctx context.Context, tmpl *promptTemplate, nickJSONBody string, history []Message, userMessage string) (string, error)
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
}

func NewHTTPGeminiClient(apiKey, model string) *HTTPGeminiClient {
	return NewHTTPGeminiClientWithBaseURL(apiKey, model, "")
}

var defaultGeminiHTTPClient = sync.OnceValue(newGeminiHTTPClient)

func newGeminiHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   32,
		MaxConnsPerHost:       64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		WriteBufferSize:       16 << 10,
		ReadBufferSize:        16 << 10,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Timeout:   geminiHTTPTimeout,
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
	if !strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https") {
		return "", fmt.Errorf("%w: invalid GEMINI_BASE_URL scheme", ErrGeminiUnavailable)
	}
	if parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: invalid GEMINI_BASE_URL", ErrGeminiUnavailable)
	}
	return cleaned, nil
}

func (c *HTTPGeminiClient) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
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
		c.openUntilNano.Store(c.now().UnixNano() + int64(geminiCBOpenDuration))
		c.halfOpenProbe.Store(false)
		return
	}
	if c.consecutiveFailures.Add(1) >= geminiCBFailureThreshold {
		c.openUntilNano.Store(c.now().UnixNano() + int64(geminiCBOpenDuration))
	}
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
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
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

func (c *HTTPGeminiClient) retryBackoffDelay(resp *http.Response, now time.Time) time.Duration {
	if resp != nil {
		if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
			if delay, ok := parseRetryAfterDelay(retryAfter, now); ok {
				capDuration := c.retryAfterCap
				if capDuration <= 0 {
					capDuration = geminiRetryAfterCap
				}
				if delay > capDuration {
					return capDuration
				}
				return delay
			}
		}
	}
	base := c.retryBaseBackoff
	if base <= 0 {
		base = geminiRetryBaseBackoff
	}
	return base + time.Duration(randv2.Int64N(int64(base)+1))
}

func hasRetryDeadlineBudget(ctx context.Context, now time.Time, delay time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return true
	}
	remaining := deadline.Sub(now)
	return remaining >= geminiRetryMinRemainingBudget && remaining-delay > 0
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

func newGeminiUpstreamRequest(ctx context.Context, cachedReqURL *url.URL, endpoint string, apiKeyHdr []string, encodedBody []byte) (*http.Request, error) {
	bodyReader := bytes.NewReader(encodedBody)
	var req *http.Request
	var err error
	if cachedReqURL != nil {
		reqURLCopy := *cachedReqURL
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, "", bodyReader)
		if err == nil {
			req.URL = &reqURLCopy
			req.Host = reqURLCopy.Host
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bodyReader)
	}
	if err != nil {
		return nil, err
	}
	req.Header["Content-Type"] = geminiContentTypeHeader
	req.Header["X-Goog-Api-Key"] = apiKeyHdr
	return req, nil
}

func (c *HTTPGeminiClient) Generate(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	return c.generateRequest(ctx, systemPrompt, nil, "", history, userMessage)
}

func (c *HTTPGeminiClient) generateWithPromptTemplate(ctx context.Context, tmpl *promptTemplate, nickJSONBody string, history []Message, userMessage string) (string, error) {
	return c.generateRequest(ctx, "", tmpl, nickJSONBody, history, userMessage)
}

func (c *HTTPGeminiClient) generateRequest(ctx context.Context, systemPrompt string, tmpl *promptTemplate, nickJSONBody string, history []Message, userMessage string) (string, error) {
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
	if errors.Is(ctx.Err(), context.Canceled) {
		return "", context.Canceled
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

	client := c.httpClient
	if client == nil {
		client = defaultGeminiHTTPClient()
	}

	promptLen := 0
	if tmpl != nil {
		if nickJSONBody == "" {
			promptLen = len(tmpl.defaultFullJSON)
		} else {
			promptLen = len(tmpl.prefixJSON) + len(nickJSONBody) + len(tmpl.suffixJSON)
		}
	} else {
		promptLen = len(systemPrompt) + 64
	}
	estimatedBodyLen := len(geminiWirePrefix) + promptLen + len(geminiWireMid) + len(userMessage) + len(cachedGeminiWireSuffix) + 128
	for idx := range history {
		estimatedBodyLen += len(history[idx].Text) + 64
	}
	encodedBody := appendGeminiWireRequestWithTemplate(make([]byte, 0, estimatedBodyLen), systemPrompt, tmpl, nickJSONBody, history, userMessage)

	apiKeyHdr := c.apiKeyHeader
	if len(apiKeyHdr) == 0 || c.apiKey != c.cachedAPIKey {
		apiKeyHdr = []string{c.apiKey}
	}

	maxRetries := geminiRetryMaxAttempts
	if isProbe {
		maxRetries = 0
	}

	var resp *http.Response
	for attempt := 0; ; attempt++ {
		req, reqErr := newGeminiUpstreamRequest(ctx, cachedReqURL, endpoint, apiKeyHdr, encodedBody)
		if reqErr != nil {
			return "", fmt.Errorf("%w: build upstream request", ErrGeminiUnavailable)
		}

		var doErr error
		resp, doErr = client.Do(req)
		if doErr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return "", context.Canceled
			}
			if attempt < maxRetries && isRetryableTransportError(doErr) {
				now := c.now()
				delay := c.retryBackoffDelay(nil, now)
				if hasRetryDeadlineBudget(ctx, now, delay) {
					if !sleepWithContext(ctx, delay) {
						if errors.Is(ctx.Err(), context.Canceled) {
							return "", context.Canceled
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
		var retryNow time.Time
		var retryDelay time.Duration
		if canRetryStatus {
			retryNow = c.now()
			retryDelay = c.retryBackoffDelay(resp, retryNow)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		if canRetryStatus && hasRetryDeadlineBudget(ctx, retryNow, retryDelay) {
			if !sleepWithContext(ctx, retryDelay) {
				if errors.Is(ctx.Err(), context.Canceled) {
					return "", context.Canceled
				}
				if statusCode >= 500 && statusCode < 600 {
					c.recordBreakerFailure(isProbe)
					probeFinalized = true
				}
				return "", fmt.Errorf("%w: upstream returned status %d", ErrGeminiUnavailable, statusCode)
			}
			continue
		}

		if statusCode >= 500 && statusCode < 600 {
			c.recordBreakerFailure(isProbe)
			probeFinalized = true
		}
		return "", fmt.Errorf("%w: upstream returned status %d", ErrGeminiUnavailable, statusCode)
	}
	defer resp.Body.Close()

	respBuf := acquireGeminiBuffer()
	defer releaseGeminiBuffer(respBuf)
	if _, err := io.Copy(respBuf, io.LimitReader(resp.Body, maxGeminiRespBytes+1)); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", context.Canceled
		}
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: read upstream response", ErrGeminiUnavailable)
	}
	if respBuf.Len() > maxGeminiRespBytes {
		return "", fmt.Errorf("%w: upstream response too large", ErrGeminiUnavailable)
	}

	var parsed geminiResponse
	if err := json.Unmarshal(respBuf.Bytes(), &parsed); err != nil {
		return "", fmt.Errorf("%w: invalid upstream response", ErrGeminiUnavailable)
	}
	if isGeminiSafetyBlockReason(parsed.PromptFeedback.BlockReason) {
		c.recordBreakerSuccess(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: prompt blocked (%s)", ErrGeminiSafetyBlocked, parsed.PromptFeedback.BlockReason)
	}
	if len(parsed.Candidates) == 0 {
		return "", fmt.Errorf("%w: empty upstream candidates", ErrGeminiUnavailable)
	}
	if isGeminiSafetyBlockReason(parsed.Candidates[0].FinishReason) {
		c.recordBreakerSuccess(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: candidate blocked (%s)", ErrGeminiSafetyBlocked, parsed.Candidates[0].FinishReason)
	}

	respParts := parsed.Candidates[0].Content.Parts
	var reply string
	if len(respParts) == 1 {
		if !respParts[0].Thought {
			reply = strings.TrimSpace(respParts[0].Text)
		}
	} else {
		var replyBuilder strings.Builder
		for _, part := range respParts {
			if part.Thought {
				continue
			}
			if part.Text != "" {
				if replyBuilder.Len() > 0 {
					replyBuilder.WriteByte('\n')
				}
				replyBuilder.WriteString(part.Text)
			}
		}
		reply = strings.TrimSpace(replyBuilder.String())
	}
	if reply == "" {
		return "", fmt.Errorf("%w: empty model reply", ErrGeminiUnavailable)
	}
	c.recordBreakerSuccess(isProbe)
	probeFinalized = true
	return reply, nil
}

type geminiRequest struct {
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	Contents          []geminiContent         `json:"contents"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
	SafetySettings    []geminiSafetySetting   `json:"safetySettings,omitempty"`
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
		Temperature:     0.7,
		MaxOutputTokens: 450,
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

func appendGeminiWireRequest(dst []byte, systemPrompt string, history []Message, userMessage string) []byte {
	return appendGeminiWireRequestWithTemplate(dst, systemPrompt, nil, "", history, userMessage)
}

func appendGeminiWireRequestWithTemplate(dst []byte, systemPrompt string, tmpl *promptTemplate, nickJSONBody string, history []Message, userMessage string) []byte {
	dst = append(dst, geminiWirePrefix...)
	if tmpl != nil {
		if nickJSONBody == "" {
			dst = append(dst, tmpl.defaultFullJSON...)
		} else {
			dst = append(dst, tmpl.prefixJSON...)
			dst = append(dst, nickJSONBody...)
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

func mustMarshalJSON(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("ai: marshal static gemini config: %v", err))
	}
	return json.RawMessage(encoded)
}

func defaultGeminiSafetySettings() []geminiSafetySetting {
	return cachedGeminiSafetySettings
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature     float64 `json:"temperature,omitempty"`
	MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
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
	if reason == "" || reason == "STOP" {
		return false
	}
	switch reason {
	case "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII":
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(reason)) {
	case "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII":
		return true
	default:
		return false
	}
}

type TurnRequest struct {
	SessionID  string `json:"session_id,omitempty"`
	TurnID     string `json:"turn_id,omitempty"`
	Message    string `json:"message"`
	Flow       string `json:"flow,omitempty"`
	AINickname string `json:"ai_nickname,omitempty"`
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

type Proxy struct {
	client             GeminiClient
	sessions           *SessionStore
	ttl                time.Duration
	maxTurns           int
	maxSessions        int
	maxSessionsPerUser int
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
	proxy.sessions = NewSessionStoreWithLimits(proxy.ttl, proxy.now, proxy.maxSessions, proxy.maxSessionsPerUser)
	return proxy
}

func (p *Proxy) SessionStore() *SessionStore {
	return p.sessions
}

func (p *Proxy) ClearUserSessions(userID string) {
	if p == nil || p.sessions == nil {
		return
	}
	p.sessions.ClearUser(userID)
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
	if message == "" {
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

func (p *Proxy) HandleTurnWithAnalysis(ctx context.Context, userID string, req TurnRequest, precomputed *safety.ChatInputAnalysis) (TurnResponse, error) {
	cleanUserID := strings.TrimSpace(userID)
	if cleanUserID == "" {
		return TurnResponse{}, fmt.Errorf("%w: user id is required", ErrValidation)
	}

	message := strings.TrimSpace(req.Message)
	if message == "" {
		return TurnResponse{}, fmt.Errorf("%w: message is required", ErrValidation)
	}
	if len(message) > MaxMessageRunes && utf8.RuneCountInString(message) > MaxMessageRunes {
		return TurnResponse{}, fmt.Errorf("%w: message must be at most %d characters", ErrValidation, MaxMessageRunes)
	}

	flow, err := validateFlow(req.Flow)
	if err != nil {
		return TurnResponse{}, err
	}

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
		return TurnResponse{
			SessionID:        sessionID,
			Reply:            redCrisisScript,
			Level:            LevelRed,
			Flow:             flow,
			Turn:             0,
			MaxTurns:         p.maxTurns,
			TurnLimitReached: false,
			SuggestCounselor: true,
			CreateRedCase:    true,
			Hotline:          CrisisHotline,
			BlockedBy:        BlockedByPrecheck,
		}, nil
	}

	turnID := strings.TrimSpace(req.TurnID)
	if turnID != "" {
		if strings.TrimSpace(req.SessionID) == "" {
			return TurnResponse{}, fmt.Errorf("%w: session_id is required with turn_id", ErrValidation)
		}
		if err := validateConversationID(turnID, "turn_id"); err != nil {
			return TurnResponse{}, err
		}
	}

	request := turnRequestKey{id: turnID}
	if turnID != "" {
		request.digest = computeTurnDigest(flow, message)
	}
	start, err := p.sessions.beginTurn(ctx, key, request, nil)
	if err != nil {
		return TurnResponse{}, err
	}
	if start.hasReplay {
		return start.replay, nil
	}
	released := false
	var generationCtx turnGenerationContext
	defer func() {
		if generationCtx.active() {
			generationCtx.release(start.pending)
		}
		if !released {
			p.sessions.releaseTurn(key, start.pending)
		}
	}()

	sess := start.prior
	if sess.LatentTTL > 0 && safety.HasCrossTurnCrisis(sess.LatentFlags, analysis.LatentFlags) {
		response := TurnResponse{
			SessionID:        sessionID,
			Reply:            redCrisisScript,
			Level:            LevelRed,
			Flow:             flow,
			Turn:             0,
			MaxTurns:         p.maxTurns,
			TurnLimitReached: false,
			SuggestCounselor: true,
			CreateRedCase:    true,
			Hotline:          CrisisHotline,
			BlockedBy:        BlockedByPrecheck,
		}
		p.sessions.completeCrisisTurn(key, start.pending, response)
		released = true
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
		return response, nil
	}

	if analysis.IsJailbreak {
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
		}) {
			return TurnResponse{}, ErrTurnInterrupted
		}
		return response, nil
	}

	if p.client == nil {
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
	preencoded, isPreencoded := p.client.(preencodedGeminiClient)

	var cleanNickname string
	var nickJSONBody string
	var nextPromptCache *userPromptCache
	rawNickname := req.AINickname
	if rawNickname == "" || rawNickname == DefaultAINickname {
		cleanNickname = DefaultAINickname
	} else {
		promptCache := sess.promptCache
		cacheHit := false
		if promptCache != nil {
			if snap := promptCache.snapshot.Load(); snap != nil && snap.lastRawNickname != "" && rawNickname == snap.lastRawNickname {
				cleanNickname = snap.sanitizedNickname
				nickJSONBody = snap.nickJSONBody
				cacheHit = true
			}
		}
		if !cacheHit {
			cleanNickname = sanitizeNickname(rawNickname)
			if cleanNickname != DefaultAINickname {
				canCacheRaw := len(rawNickname) <= maxNicknameBytes
				if promptCache != nil {
					if snap := promptCache.snapshot.Load(); snap != nil && snap.sanitizedNickname == cleanNickname {
						nickJSONBody = snap.nickJSONBody
						if canCacheRaw && snap.lastRawNickname == "" {
							promptCache.mu.Lock()
							if promptCache.sanitizedNickname == cleanNickname && promptCache.lastRawNickname == "" {
								promptCache.lastRawNickname = rawNickname
								promptCache.snapshot.Store(&userPromptCacheSnapshot{
									lastRawNickname:   promptCache.lastRawNickname,
									sanitizedNickname: promptCache.sanitizedNickname,
									nickJSONBody:      promptCache.nickJSONBody,
								})
							}
							promptCache.mu.Unlock()
						}
					} else {
						promptCache.mu.Lock()
						if promptCache.sanitizedNickname == cleanNickname {
							nickJSONBody = promptCache.nickJSONBody
							if canCacheRaw && promptCache.lastRawNickname == "" {
								promptCache.lastRawNickname = rawNickname
								promptCache.snapshot.Store(&userPromptCacheSnapshot{
									lastRawNickname:   promptCache.lastRawNickname,
									sanitizedNickname: promptCache.sanitizedNickname,
									nickJSONBody:      promptCache.nickJSONBody,
								})
							}
						} else {
							nickJSONBody = encodeNicknameJSONBody(cleanNickname)
							promptCache.sanitizedNickname = cleanNickname
							promptCache.nickJSONBody = nickJSONBody
							if canCacheRaw {
								promptCache.lastRawNickname = rawNickname
							} else {
								promptCache.lastRawNickname = ""
							}
							promptCache.snapshot.Store(&userPromptCacheSnapshot{
								lastRawNickname:   promptCache.lastRawNickname,
								sanitizedNickname: promptCache.sanitizedNickname,
								nickJSONBody:      promptCache.nickJSONBody,
							})
						}
						promptCache.mu.Unlock()
					}
				} else {
					nickJSONBody = encodeNicknameJSONBody(cleanNickname)
					created := &userPromptCache{
						sanitizedNickname: cleanNickname,
						nickJSONBody:      nickJSONBody,
					}
					if canCacheRaw {
						created.lastRawNickname = rawNickname
					}
					created.snapshot.Store(&userPromptCacheSnapshot{
						lastRawNickname:   created.lastRawNickname,
						sanitizedNickname: created.sanitizedNickname,
						nickJSONBody:      created.nickJSONBody,
					})
					nextPromptCache = created
				}
			}
		}
	}

	generationCtx = acquireTurnGenerationContext(ctx)
	if !start.pending.attachCancel(generationCtx.cancel) {
		return TurnResponse{}, ErrTurnInterrupted
	}

	var modelReply string
	if isPreencoded {
		modelReply, err = preencoded.generateWithPromptTemplate(generationCtx.ctx, tmpl, nickJSONBody, sess.History, message)
	} else {
		systemPrompt := composeSystemPrompt(activeSkill, cleanNickname, isYellow)
		modelReply, err = p.client.Generate(generationCtx.ctx, systemPrompt, sess.History, message)
	}
	blockedBy := ""
	reply := ""
	historyMessage := message
	if err != nil {
		if errors.Is(generationCtx.cause(), ErrTurnInterrupted) {
			return TurnResponse{}, ErrTurnInterrupted
		}
		if errors.Is(err, ErrGeminiSafetyBlocked) {
			reply = postcheckFallbackScript
			blockedBy = BlockedByPostcheck
			historyMessage = ""
		} else {
			return TurnResponse{}, err
		}
	} else {
		rawReply := strings.TrimSpace(modelReply)
		joinProse := activeSkill != SkillDraftMessage
		var structurallyChanged bool
		reply, structurallyChanged = formatModelReplyTracked(rawReply, activeSkill != SkillDraftMessage, joinProse)
		if rawReply == "" || reply == "" || safety.AnalyzeModelReply(rawReply) || (structurallyChanged && reply != rawReply && safety.AnalyzeModelReply(reply)) {
			reply = postcheckFallbackScript
			blockedBy = BlockedByPostcheck
			historyMessage = ""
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
		riskTenths:     nextRiskTenths,
		latentFlags:    nextLatentFlags,
		latentTTL:      nextLatentTTL,
		skillIdleTurns: nextSkillIdle,
		promptCache:    nextPromptCache,
	}
	generationCtx.release(start.pending)
	released = true
	if !p.sessions.recordTurnStateAndRelease(key, start.pending, response, historyMessage, turnState) {
		return TurnResponse{}, ErrTurnInterrupted
	}
	return response, nil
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

func sanitizeNickname(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == DefaultAINickname {
		return DefaultAINickname
	}
	if !safety.IsSafeNickname(trimmed) {
		return DefaultAINickname
	}

	needsRewrite := len(trimmed) > maxNicknameBytes
	if !needsRewrite {
		runeCount := 0
		markRun := 0
		for _, r := range trimmed {
			if unicode.Is(unicode.Mn, r) {
				markRun++
				if runeCount == 0 || markRun > maxNicknameCombiningMarks {
					needsRewrite = true
					break
				}
				continue
			}
			if unicode.IsControl(r) || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-') {
				needsRewrite = true
				break
			}
			markRun = 0
			runeCount++
			if runeCount > MaxNicknameRunes {
				needsRewrite = true
				break
			}
		}
	}
	if !needsRewrite {
		return trimmed
	}

	var builder strings.Builder
	builder.Grow(min(len(trimmed), maxNicknameBytes))
	written := 0
	markRun := 0
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			continue
		}
		rLen := utf8.RuneLen(r)
		if rLen <= 0 {
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			if written > 0 && markRun < maxNicknameCombiningMarks && builder.Len()+rLen <= maxNicknameBytes {
				builder.WriteRune(r)
				markRun++
			}
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' {
			if written >= MaxNicknameRunes || builder.Len()+rLen > maxNicknameBytes {
				break
			}
			builder.WriteRune(r)
			written++
			markRun = 0
		}
	}
	clean := strings.TrimSpace(builder.String())
	if clean == "" {
		return DefaultAINickname
	}
	if clean != trimmed && !safety.IsSafeNickname(clean) {
		return DefaultAINickname
	}
	return clean
}

func buildSystemPrompt(flow, nickname string, suggestAdultSupport bool) string {
	return composeSystemPrompt(resolveActiveSkill(flow, "", ""), nickname, suggestAdultSupport)
}

func matchesRedPrecheck(raw string) bool {
	return safety.AnalyzeChatInput(raw).IsRed
}

func matchesJailbreak(raw string) bool {
	return safety.AnalyzeChatInput(raw).IsJailbreak
}

func matchesYellowSignal(raw string) bool {
	analysis := safety.AnalyzeChatInput(raw)
	return analysis.DirectYellow || analysis.DistressScore >= yellowDirectDistressThreshold
}

func matchesPostcheck(raw string) bool {
	return safety.AnalyzeModelReply(raw)
}
