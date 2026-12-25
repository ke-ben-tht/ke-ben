package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	DefaultGroqModel              = "qwen/qwen3.8-27b"
	defaultGroqBaseURL            = "https://api.groq.com/openai/v1"
	groqDefaultTurnTimeout        = 8 * time.Second
	fallbackPrimaryAttemptTimeout = 12 * time.Second
	fallbackTotalTurnTimeout      = 22 * time.Second
	groqBreakerFailureThreshold   = 5
	groqBreakerOpenDuration       = 10 * time.Second
)

type groqChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type groqResponseFormat struct {
	Type string `json:"type"`
}

type groqChatRequest struct {
	Model           string              `json:"model"`
	Messages        []groqChatMessage   `json:"messages"`
	Temperature     float64             `json:"temperature"`
	MaxTokens       int                 `json:"max_tokens"`
	ReasoningEffort string              `json:"reasoning_effort,omitempty"`
	ResponseFormat  *groqResponseFormat `json:"response_format,omitempty"`
}

func defaultGroqReasoningEffort(model string) string {
	switch {
	case strings.HasPrefix(model, "qwen/"):
		return "none"
	case strings.HasPrefix(model, "openai/gpt-oss-"):
		return "low"
	default:
		return ""
	}
}

type groqChatResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

const (
	groqWireSystemRole    = `{"role":"system","content":`
	groqWireUserRole      = `{"role":"user","content":`
	groqWireAssistantRole = `{"role":"assistant","content":`
)

type HTTPGroqClient struct {
	apiKey               string
	cachedAPIKey         string
	authHeader           []string
	model                string
	baseURL              string
	baseURLErr           error
	endpoint             string
	parsedURL            *url.URL
	endpointBaseURL      string
	endpointModel        string
	wirePrefix           string
	wireChatSuffix       string
	wireStructuredSuffix string
	httpClient           *http.Client
	consecutiveFailures  atomic.Int32
	openUntilNano        atomic.Int64
	halfOpenProbe        atomic.Bool
	nowFn                func() time.Time
	turnTimeout          time.Duration
}

func buildGroqWireFragments(model string) (prefix, chatSuffix, structuredSuffix string) {
	prefixBuf := make([]byte, 0, len(model)+24)
	prefixBuf = append(prefixBuf, `{"model":`...)
	prefixBuf = appendJSONString(prefixBuf, model)
	prefixBuf = append(prefixBuf, `,"messages":[`...)

	effort := defaultGroqReasoningEffort(model)
	var effortPart string
	if effort != "" {
		effortBuf := make([]byte, 0, len(effort)+24)
		effortBuf = append(effortBuf, `,"reasoning_effort":`...)
		effortBuf = appendJSONString(effortBuf, effort)
		effortPart = string(effortBuf)
	}

	chatSuffix = `],"temperature":` +
		strconv.FormatFloat(defaultChatTemperature, 'g', -1, 64) +
		`,"max_tokens":` + strconv.Itoa(defaultChatMaxOutputTokens) +
		effortPart + `}`

	structuredSuffix = `],"temperature":` +
		strconv.FormatFloat(who5AnalysisTemperature, 'g', -1, 64) +
		`,"max_tokens":` + strconv.Itoa(who5AnalysisMaxOutputTokens) +
		effortPart + `,"response_format":{"type":"json_object"}}`

	return string(prefixBuf), chatSuffix, structuredSuffix
}

func validateGroqModel(raw string) (string, error) {
	cleanModel := strings.TrimSpace(raw)
	if cleanModel == "" {
		return DefaultGroqModel, nil
	}
	if len(cleanModel) > 128 ||
		strings.Contains(cleanModel, "..") ||
		strings.Contains(cleanModel, "//") ||
		strings.HasPrefix(cleanModel, "/") ||
		strings.HasSuffix(cleanModel, "/") {
		return "", fmt.Errorf("%w: invalid GROQ_MODEL", ErrGeminiUnavailable)
	}
	for i := 0; i < len(cleanModel); i++ {
		ch := cleanModel[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		isPunct := ch == '-' || ch == '_' || ch == '.' || ch == '/'
		if !isLetter && !isDigit && !isPunct {
			return "", fmt.Errorf("%w: invalid GROQ_MODEL", ErrGeminiUnavailable)
		}
	}
	return cleanModel, nil
}

func normalizeGroqBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultGroqBaseURL, nil
	}
	cleaned := strings.TrimRight(trimmed, "/")
	parsed, err := url.Parse(cleaned)
	if err != nil {
		return "", fmt.Errorf("%w: invalid GROQ_BASE_URL", ErrGeminiUnavailable)
	}
	isHTTP := strings.EqualFold(parsed.Scheme, "http")
	isHTTPS := strings.EqualFold(parsed.Scheme, "https")
	if !isHTTP && !isHTTPS {
		return "", fmt.Errorf("%w: invalid GROQ_BASE_URL scheme", ErrGeminiUnavailable)
	}
	if parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: invalid GROQ_BASE_URL", ErrGeminiUnavailable)
	}
	if isHTTP && !isLoopbackHost(parsed.Hostname()) {
		return "", fmt.Errorf("%w: remote GROQ_BASE_URL must use https", ErrGeminiUnavailable)
	}
	return cleaned, nil
}

func NewHTTPGroqClientWithBaseURL(apiKey, model, baseURL string) *HTTPGroqClient {
	cleanModel, modelErr := validateGroqModel(model)
	resolvedBaseURL, baseURLErr := normalizeGroqBaseURL(baseURL)
	if baseURLErr == nil {
		baseURLErr = modelErr
	}
	endpoint := ""
	var parsedURL *url.URL
	if baseURLErr == nil {
		endpoint = resolvedBaseURL + "/chat/completions"
		var parseErr error
		parsedURL, parseErr = url.Parse(endpoint)
		if parseErr != nil {
			baseURLErr = parseErr
		} else {
			parsedURL.Host = strings.TrimSuffix(parsedURL.Host, ":")
		}
	}
	wirePrefix, wireChatSuffix, wireStructuredSuffix := buildGroqWireFragments(cleanModel)
	trimmedKey := strings.TrimSpace(apiKey)
	var authHeader []string
	if trimmedKey != "" {
		authHeader = []string{"Bearer " + trimmedKey}
	}
	return &HTTPGroqClient{
		apiKey:               trimmedKey,
		cachedAPIKey:         trimmedKey,
		authHeader:           authHeader,
		model:                cleanModel,
		baseURL:              resolvedBaseURL,
		baseURLErr:           baseURLErr,
		endpoint:             endpoint,
		parsedURL:            parsedURL,
		endpointBaseURL:      resolvedBaseURL,
		endpointModel:        cleanModel,
		wirePrefix:           wirePrefix,
		wireChatSuffix:       wireChatSuffix,
		wireStructuredSuffix: wireStructuredSuffix,
	}
}

func NewHTTPGroqClientFromEnv() *HTTPGroqClient {
	return NewHTTPGroqClientWithBaseURL(
		os.Getenv("GROQ_API_KEY"),
		os.Getenv("GROQ_MODEL"),
		os.Getenv("GROQ_BASE_URL"),
	)
}

func NewCompanionClientFromEnv() GeminiClient {
	geminiClient := NewHTTPGeminiClientFromEnv()
	if strings.TrimSpace(os.Getenv("GROQ_API_KEY")) == "" {
		return geminiClient
	}
	return NewFallbackClient(geminiClient, NewHTTPGroqClientFromEnv())
}

func (c *HTTPGroqClient) CloseIdleConnections() {
	if c == nil {
		return
	}
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
		return
	}
	defaultGeminiHTTPClient().CloseIdleConnections()
}

func (c *HTTPGroqClient) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *HTTPGroqClient) allowRequest() (isProbe bool, allowed bool) {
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

func (c *HTTPGroqClient) recordBreakerSuccess(isProbe bool) {
	if c.consecutiveFailures.Load() != 0 {
		c.consecutiveFailures.Store(0)
	}
	if isProbe {
		c.openUntilNano.Store(0)
		c.halfOpenProbe.Store(false)
	}
}

func (c *HTTPGroqClient) recordBreakerFailure(isProbe bool) {
	if isProbe {
		c.openUntilNano.Store(c.now().UnixNano() + int64(groqBreakerOpenDuration))
		c.halfOpenProbe.Store(false)
		return
	}
	if c.consecutiveFailures.Add(1) >= groqBreakerFailureThreshold {
		c.openUntilNano.Store(c.now().UnixNano() + int64(groqBreakerOpenDuration))
	}
}

func (c *HTTPGroqClient) recordHTTPStatusBreaker(statusCode int, isProbe bool) bool {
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

func (c *HTTPGroqClient) isCircuitHealthy() bool {
	if c == nil || strings.TrimSpace(c.apiKey) == "" || c.baseURLErr != nil {
		return false
	}
	openUntil := c.openUntilNano.Load()
	return openUntil == 0 || c.now().UnixNano() >= openUntil
}

func (c *HTTPGroqClient) resolveWireConfig(structured bool) (cachedURL *url.URL, endpoint, prefix, suffix string, err error) {
	if c.endpoint != "" && c.baseURL == c.endpointBaseURL && c.model == c.endpointModel && c.wirePrefix != "" {
		if structured {
			return c.parsedURL, c.endpoint, c.wirePrefix, c.wireStructuredSuffix, nil
		}
		return c.parsedURL, c.endpoint, c.wirePrefix, c.wireChatSuffix, nil
	}
	cleanModel, modelErr := validateGroqModel(c.model)
	if modelErr != nil {
		return nil, "", "", "", modelErr
	}
	resolvedBaseURL, baseErr := normalizeGroqBaseURL(c.baseURL)
	if baseErr != nil {
		return nil, "", "", "", baseErr
	}
	builtPrefix, builtChatSuffix, builtStructuredSuffix := buildGroqWireFragments(cleanModel)
	if structured {
		return nil, resolvedBaseURL + "/chat/completions", builtPrefix, builtStructuredSuffix, nil
	}
	return nil, resolvedBaseURL + "/chat/completions", builtPrefix, builtChatSuffix, nil
}

func appendGroqWireRequestWithTemplate(
	dst []byte,
	wirePrefix string,
	wireSuffix string,
	systemPrompt string,
	tmpl *promptTemplate,
	nicknameJSONBody string,
	history []Message,
	userMessage string,
) []byte {
	dst = append(dst, wirePrefix...)
	wroteMessage := false
	if tmpl != nil {
		dst = append(dst, groqWireSystemRole...)
		if nicknameJSONBody == "" {
			dst = append(dst, tmpl.defaultFullJSON...)
		} else {
			dst = append(dst, tmpl.prefixJSON...)
			dst = append(dst, nicknameJSONBody...)
			dst = append(dst, tmpl.suffixJSON...)
		}
		dst = append(dst, '}')
		wroteMessage = true
	} else if systemPrompt != "" {
		dst = append(dst, groqWireSystemRole...)
		if promptJSON, ok := lookupDefaultPromptJSON(systemPrompt); ok {
			dst = append(dst, promptJSON...)
		} else {
			dst = appendJSONString(dst, systemPrompt)
		}
		dst = append(dst, '}')
		wroteMessage = true
	}
	for idx := range history {
		if wroteMessage {
			dst = append(dst, ',')
		}
		if history[idx].Role == RoleModel {
			dst = append(dst, groqWireAssistantRole...)
		} else {
			dst = append(dst, groqWireUserRole...)
		}
		dst = appendJSONString(dst, history[idx].Text)
		dst = append(dst, '}')
		wroteMessage = true
	}
	if wroteMessage {
		dst = append(dst, ',')
	}
	dst = append(dst, groqWireUserRole...)
	dst = appendJSONString(dst, userMessage)
	dst = append(dst, '}')
	dst = append(dst, wireSuffix...)
	return dst
}

func newGroqUpstreamRequest(
	ctx context.Context,
	cachedReqURL *url.URL,
	endpoint string,
	authHeader []string,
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
	req.Header["Authorization"] = authHeader
	return req, nil
}

func (c *HTTPGroqClient) Generate(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	return c.generateRequest(ctx, systemPrompt, nil, "", history, userMessage, false)
}

func (c *HTTPGroqClient) generateWithPromptTemplate(ctx context.Context, tmpl *promptTemplate, nicknameJSONBody string, history []Message, userMessage string) (string, error) {
	return c.generateRequest(ctx, "", tmpl, nicknameJSONBody, history, userMessage, false)
}

func (c *HTTPGroqClient) GenerateStructured(ctx context.Context, systemPrompt, userMessage string, _ []byte) (string, error) {
	return c.generateRequest(ctx, systemPrompt, nil, "", nil, userMessage, true)
}

func (c *HTTPGroqClient) generateRequest(
	ctx context.Context,
	systemPrompt string,
	tmpl *promptTemplate,
	nicknameJSONBody string,
	history []Message,
	userMessage string,
	structured bool,
) (string, error) {
	recordUpstreamProvider(ctx, "groq")
	if c == nil || strings.TrimSpace(c.apiKey) == "" {
		return "", fmt.Errorf("%w: GROQ_API_KEY is not configured", ErrGeminiUnavailable)
	}
	if c.baseURLErr != nil {
		return "", c.baseURLErr
	}
	cachedReqURL, endpoint, wirePrefix, wireSuffix, resolveErr := c.resolveWireConfig(structured)
	if resolveErr != nil {
		return "", resolveErr
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return "", context.Canceled
		}
		return "", fmt.Errorf("%w: request context expired", ErrGeminiUnavailable)
	}

	isProbe, allowed := c.allowRequest()
	if !allowed {
		return "", fmt.Errorf("%w: groq circuit open", ErrGeminiUnavailable)
	}
	probeFinalized := false
	if isProbe {
		defer func() {
			if !probeFinalized {
				c.halfOpenProbe.Store(false)
			}
		}()
	}

	trimmedHistory := trimGeminiHistory(history)
	promptLen := 0
	if tmpl != nil {
		if nicknameJSONBody == "" {
			promptLen = len(tmpl.defaultFullJSON)
		} else {
			promptLen = len(tmpl.prefixJSON) + len(nicknameJSONBody) + len(tmpl.suffixJSON)
		}
	} else if systemPrompt != "" {
		promptLen = len(systemPrompt) + 64
	}
	estimatedBodyLen := len(wirePrefix) + promptLen + len(userMessage) + len(wireSuffix) + 128
	for idx := range trimmedHistory {
		estimatedBodyLen += len(trimmedHistory[idx].Text) + 48
	}
	reqBuf := acquireGeminiRequestBuffer(estimatedBodyLen)
	defer reqBuf.release()
	reqBuf.buf = appendGroqWireRequestWithTemplate(
		reqBuf.buf[:0],
		wirePrefix,
		wireSuffix,
		systemPrompt,
		tmpl,
		nicknameJSONBody,
		trimmedHistory,
		userMessage,
	)

	reqCtx := ctx
	turnTimeout := c.turnTimeout
	if turnTimeout <= 0 {
		turnTimeout = groqDefaultTurnTimeout
	}
	if deadline, hasDeadline := ctx.Deadline(); !hasDeadline || time.Until(deadline) > turnTimeout {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, turnTimeout)
		defer cancel()
	}

	authHeader := c.authHeader
	if len(authHeader) == 0 || c.apiKey != c.cachedAPIKey {
		authHeader = []string{"Bearer " + strings.TrimSpace(c.apiKey)}
	}

	attemptBody := reqBuf.borrowBody()
	var attemptDone atomic.Bool
	getBody := func() (io.ReadCloser, error) {
		if attemptDone.Load() {
			return nil, io.ErrClosedPipe
		}
		return reqBuf.borrowBody(), nil
	}
	req, err := newGroqUpstreamRequest(reqCtx, cachedReqURL, endpoint, authHeader, attemptBody, getBody, len(reqBuf.buf))
	if err != nil {
		attemptDone.Store(true)
		_ = attemptBody.Close()
		return "", fmt.Errorf("%w: build groq request", ErrGeminiUnavailable)
	}

	client := c.httpClient
	if client == nil {
		client = defaultGeminiHTTPClient()
	}
	resp, err := client.Do(req)
	attemptDone.Store(true)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", context.Canceled
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%w: request context expired", ErrGeminiUnavailable)
		}
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: groq request failed", ErrGeminiUnavailable)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxUpstreamErrorDrainBytes))
		probeFinalized = c.recordHTTPStatusBreaker(resp.StatusCode, isProbe)
		return "", fmt.Errorf("%w: groq returned status %d", ErrGeminiUnavailable, resp.StatusCode)
	}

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
		return "", fmt.Errorf("%w: read groq response", ErrGeminiUnavailable)
	}
	if respBuf.Len() > maxGeminiResponseBytes {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: groq response too large", ErrGeminiUnavailable)
	}

	var parsed groqChatResponse
	if err := json.Unmarshal(respBuf.Bytes(), &parsed); err != nil {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: invalid groq response", ErrGeminiUnavailable)
	}
	if len(parsed.Choices) == 0 {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: empty groq choices", ErrGeminiUnavailable)
	}
	finishReason := parsed.Choices[0].FinishReason
	if strings.EqualFold(strings.TrimSpace(finishReason), "content_filter") {
		c.recordBreakerSuccess(isProbe)
		probeFinalized = true
		return "", fmt.Errorf("%w: groq candidate blocked (content_filter)", ErrGeminiSafetyBlocked)
	}
	reply := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if reply == "" {
		c.recordBreakerFailure(isProbe)
		probeFinalized = true
		if strings.EqualFold(strings.TrimSpace(finishReason), "length") {
			return "", fmt.Errorf("%w: groq output truncated with empty reply", ErrGeminiUnavailable)
		}
		return "", fmt.Errorf("%w: empty groq reply", ErrGeminiUnavailable)
	}
	c.recordBreakerSuccess(isProbe)
	probeFinalized = true
	return reply, nil
}

type FallbackClient struct {
	primary        GeminiClient
	fallback       GeminiClient
	primaryTimeout time.Duration
	totalTimeout   time.Duration
}

func NewFallbackClient(primary, fallback GeminiClient) GeminiClient {
	if fallback == nil {
		return primary
	}
	if primary == nil {
		return fallback
	}
	return &FallbackClient{
		primary:        primary,
		fallback:       fallback,
		primaryTimeout: fallbackPrimaryAttemptTimeout,
		totalTimeout:   fallbackTotalTurnTimeout,
	}
}

func shouldFallbackUpstream(callerCtx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrGeminiSafetyBlocked) {
		return false
	}
	if callerCtx.Err() != nil {
		return false
	}
	return !errors.Is(err, context.Canceled)
}

type circuitHealthChecker interface {
	isCircuitHealthy() bool
}

func (f *FallbackClient) isFallbackHealthy() bool {
	if f == nil || f.fallback == nil {
		return false
	}
	if checker, ok := f.fallback.(circuitHealthChecker); ok {
		return checker.isCircuitHealthy()
	}
	return true
}

func (f *FallbackClient) withAttemptContext(ctx context.Context) (context.Context, context.CancelFunc, context.Context, context.CancelFunc) {
	totalCtx := ctx
	totalCancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && f.totalTimeout > 0 {
		totalCtx, totalCancel = context.WithTimeout(ctx, f.totalTimeout)
	}
	fallbackHealthy := f.isFallbackHealthy()
	primaryCtx := totalCtx
	primaryCancel := func() {}
	if fallbackHealthy {
		effectivePrimaryTimeout := f.primaryTimeout
		if deadline, hasDeadline := totalCtx.Deadline(); hasDeadline {
			remaining := time.Until(deadline)
			if remaining > 0 {
				fallbackReserve := min(remaining/3, groqDefaultTurnTimeout)
				cappedTimeout := remaining - fallbackReserve
				if cappedTimeout > 0 && (effectivePrimaryTimeout <= 0 || cappedTimeout < effectivePrimaryTimeout) {
					effectivePrimaryTimeout = cappedTimeout
				}
			}
		}
		if effectivePrimaryTimeout > 0 {
			primaryCtx, primaryCancel = context.WithTimeout(totalCtx, effectivePrimaryTimeout)
		}
		primaryCtx = withSkipPrimaryRetry(primaryCtx)
	} else if f.primaryTimeout > 0 {
		primaryCtx, primaryCancel = context.WithTimeout(totalCtx, f.primaryTimeout)
	}
	return totalCtx, totalCancel, primaryCtx, primaryCancel
}

func promptFromTemplate(tmpl *promptTemplate, nicknameJSONBody string) string {
	if tmpl == nil {
		return ""
	}
	if nicknameJSONBody == "" {
		return tmpl.defaultFull
	}
	var nickname string
	if err := json.Unmarshal([]byte(`"`+nicknameJSONBody+`"`), &nickname); err != nil {
		return tmpl.defaultFull
	}
	return tmpl.prefix + nickname + tmpl.suffix
}

func (f *FallbackClient) Generate(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	totalCtx, totalCancel, primaryCtx, primaryCancel := f.withAttemptContext(ctx)
	defer totalCancel()

	reply, err := f.primary.Generate(primaryCtx, systemPrompt, history, userMessage)
	primaryCancel()
	if !shouldFallbackUpstream(totalCtx, err) {
		return reply, err
	}
	recordUpstreamFallback(totalCtx, classifyUpstreamError(err))
	return f.fallback.Generate(totalCtx, systemPrompt, history, userMessage)
}

func (f *FallbackClient) generateWithPromptTemplate(ctx context.Context, tmpl *promptTemplate, nicknameJSONBody string, history []Message, userMessage string) (string, error) {
	totalCtx, totalCancel, primaryCtx, primaryCancel := f.withAttemptContext(ctx)
	defer totalCancel()

	var reply string
	var err error
	if preencoded, ok := f.primary.(preencodedGeminiClient); ok {
		reply, err = preencoded.generateWithPromptTemplate(primaryCtx, tmpl, nicknameJSONBody, history, userMessage)
	} else {
		reply, err = f.primary.Generate(primaryCtx, promptFromTemplate(tmpl, nicknameJSONBody), history, userMessage)
	}
	primaryCancel()
	if !shouldFallbackUpstream(totalCtx, err) {
		return reply, err
	}
	recordUpstreamFallback(totalCtx, classifyUpstreamError(err))
	if preencodedFallback, ok := f.fallback.(preencodedGeminiClient); ok {
		return preencodedFallback.generateWithPromptTemplate(totalCtx, tmpl, nicknameJSONBody, history, userMessage)
	}
	systemPrompt := promptFromTemplate(tmpl, nicknameJSONBody)
	return f.fallback.Generate(totalCtx, systemPrompt, history, userMessage)
}

func (f *FallbackClient) GenerateStructured(ctx context.Context, systemPrompt, userMessage string, generationConfigJSON []byte) (string, error) {
	totalCtx, totalCancel, primaryCtx, primaryCancel := f.withAttemptContext(ctx)
	defer totalCancel()

	var reply string
	var err error
	if structured, ok := f.primary.(structuredGeminiClient); ok {
		reply, err = structured.GenerateStructured(primaryCtx, systemPrompt, userMessage, generationConfigJSON)
	} else {
		reply, err = f.primary.Generate(primaryCtx, systemPrompt, nil, userMessage)
	}
	primaryCancel()
	if !shouldFallbackUpstream(totalCtx, err) {
		return reply, err
	}
	recordUpstreamFallback(totalCtx, classifyUpstreamError(err))
	if structured, ok := f.fallback.(structuredGeminiClient); ok {
		return structured.GenerateStructured(totalCtx, systemPrompt, userMessage, generationConfigJSON)
	}
	return f.fallback.Generate(totalCtx, systemPrompt, nil, userMessage)
}

func (f *FallbackClient) CloseIdleConnections() {
	if f == nil {
		return
	}
	if closer, ok := f.primary.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
	if closer, ok := f.fallback.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}
