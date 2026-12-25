package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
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

type HTTPGroqClient struct {
	apiKey              string
	authHeader          []string
	model               string
	baseURL             string
	baseURLErr          error
	endpoint            string
	httpClient          *http.Client
	consecutiveFailures atomic.Int32
	openUntilNano       atomic.Int64
	halfOpenProbe       atomic.Bool
	nowFn               func() time.Time
	turnTimeout         time.Duration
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
	if baseURLErr == nil {
		endpoint = resolvedBaseURL + "/chat/completions"
	}
	trimmedKey := strings.TrimSpace(apiKey)
	var authHeader []string
	if trimmedKey != "" {
		authHeader = []string{"Bearer " + trimmedKey}
	}
	return &HTTPGroqClient{
		apiKey:     trimmedKey,
		authHeader: authHeader,
		model:      cleanModel,
		baseURL:    resolvedBaseURL,
		baseURLErr: baseURLErr,
		endpoint:   endpoint,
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

func (c *HTTPGroqClient) Generate(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	trimmedHistory := trimGeminiHistory(history)
	messages := make([]groqChatMessage, 0, len(trimmedHistory)+2)
	if systemPrompt != "" {
		messages = append(messages, groqChatMessage{Role: "system", Content: systemPrompt})
	}
	for idx := range trimmedHistory {
		role := "user"
		if trimmedHistory[idx].Role == RoleModel {
			role = "assistant"
		}
		messages = append(messages, groqChatMessage{Role: role, Content: trimmedHistory[idx].Text})
	}
	messages = append(messages, groqChatMessage{Role: "user", Content: userMessage})
	return c.doChat(ctx, groqChatRequest{
		Model:           c.model,
		Messages:        messages,
		Temperature:     defaultChatTemperature,
		MaxTokens:       defaultChatMaxOutputTokens,
		ReasoningEffort: defaultGroqReasoningEffort(c.model),
	})
}

func (c *HTTPGroqClient) GenerateStructured(ctx context.Context, systemPrompt, userMessage string, _ []byte) (string, error) {
	messages := make([]groqChatMessage, 0, 2)
	if systemPrompt != "" {
		messages = append(messages, groqChatMessage{Role: "system", Content: systemPrompt})
	}
	messages = append(messages, groqChatMessage{Role: "user", Content: userMessage})
	return c.doChat(ctx, groqChatRequest{
		Model:           c.model,
		Messages:        messages,
		Temperature:     who5AnalysisTemperature,
		MaxTokens:       who5AnalysisMaxOutputTokens,
		ReasoningEffort: defaultGroqReasoningEffort(c.model),
		ResponseFormat:  &groqResponseFormat{Type: "json_object"},
	})
}

func (c *HTTPGroqClient) doChat(ctx context.Context, payload groqChatRequest) (string, error) {
	recordUpstreamProvider(ctx, "groq")
	if c == nil || c.apiKey == "" {
		return "", fmt.Errorf("%w: GROQ_API_KEY is not configured", ErrGeminiUnavailable)
	}
	if c.baseURLErr != nil {
		return "", c.baseURLErr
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

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("%w: encode groq request", ErrGeminiUnavailable)
	}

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

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("%w: build groq request", ErrGeminiUnavailable)
	}
	req.Header["Content-Type"] = geminiContentTypeHeader
	req.Header["Authorization"] = c.authHeader

	client := c.httpClient
	if client == nil {
		client = defaultGeminiHTTPClient()
	}
	resp, err := client.Do(req)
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
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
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

func (f *FallbackClient) withAttemptContext(ctx context.Context) (context.Context, context.CancelFunc, context.Context, context.CancelFunc) {
	totalCtx := ctx
	totalCancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && f.totalTimeout > 0 {
		totalCtx, totalCancel = context.WithTimeout(ctx, f.totalTimeout)
	}
	primaryCtx := totalCtx
	primaryCancel := func() {}
	if f.primaryTimeout > 0 {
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
