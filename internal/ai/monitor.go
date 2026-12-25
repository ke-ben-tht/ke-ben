package ai

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
)

const (
	OutcomeOK                    = "ok"
	OutcomePrecheckRed           = "precheck_red"
	OutcomeCrossTurnRed          = "cross_turn_red"
	OutcomeJailbreak             = "jailbreak"
	OutcomeTurnLimit             = "turn_limit"
	OutcomePostcheckBlocked      = "postcheck_blocked"
	OutcomeUpstreamSafetyBlocked = "upstream_safety_blocked"
	OutcomeUpstreamBusy          = "upstream_busy"
	OutcomeUpstreamError         = "upstream_error"

	repeatedJailbreakAlertThreshold = 3
)

type upstreamTraceKey struct{}

const (
	upstreamProviderNone uint32 = iota
	upstreamProviderGemini
	upstreamProviderGroq
)

type upstreamCallTrace struct {
	context.Context
	provider       atomic.Uint32
	fallbackReason atomic.Pointer[string]
	fallbackUsed   atomic.Bool
}

func (t *upstreamCallTrace) Value(key any) any {
	if key == (upstreamTraceKey{}) {
		return t
	}
	return t.Context.Value(key)
}

func withUpstreamTrace(ctx context.Context) (context.Context, *upstreamCallTrace) {
	trace := &upstreamCallTrace{Context: ctx}
	return trace, trace
}

func recordUpstreamProvider(ctx context.Context, provider string) {
	if ctx == nil {
		return
	}
	var code uint32
	switch provider {
	case "gemini":
		code = upstreamProviderGemini
	case "groq":
		code = upstreamProviderGroq
	default:
		return
	}
	trace, ok := ctx.Value(upstreamTraceKey{}).(*upstreamCallTrace)
	if !ok || trace == nil {
		return
	}
	trace.provider.Store(code)
}

func recordUpstreamFallback(ctx context.Context, reason string) {
	if ctx == nil {
		return
	}
	trace, ok := ctx.Value(upstreamTraceKey{}).(*upstreamCallTrace)
	if !ok || trace == nil {
		return
	}
	trace.fallbackUsed.Store(true)
	if reason != "" {
		value := reason
		trace.fallbackReason.Store(&value)
	}
}

func (t *upstreamCallTrace) snapshot() (provider string, fallback bool, fallbackReason string) {
	if t == nil {
		return "", false, ""
	}
	switch t.provider.Load() {
	case upstreamProviderGemini:
		provider = "gemini"
	case upstreamProviderGroq:
		provider = "groq"
	}
	fallback = t.fallbackUsed.Load()
	if r := t.fallbackReason.Load(); r != nil {
		fallbackReason = *r
	}
	return provider, fallback, fallbackReason
}

func classifyUpstreamError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrGeminiSafetyBlocked):
		return "safety_blocked"
	case errors.Is(err, ErrUpstreamBusy):
		return "busy"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "circuit open"):
		return "circuit_open"
	case strings.Contains(msg, "not configured"):
		return "unconfigured"
	case strings.Contains(msg, "status 400"):
		return "status_400"
	case strings.Contains(msg, "status 401"), strings.Contains(msg, "status 403"):
		return "status_auth"
	case strings.Contains(msg, "status 429"):
		return "status_429"
	case strings.Contains(msg, "status 5"):
		return "status_5xx"
	case strings.Contains(msg, "truncated"):
		return "truncated"
	case strings.Contains(msg, "empty"):
		return "empty_reply"
	case strings.Contains(msg, "invalid"):
		return "invalid_response"
	case strings.Contains(msg, "expired"):
		return "timeout"
	case strings.Contains(msg, "too large"):
		return "too_large"
	default:
		return "upstream_error"
	}
}

type MonitorSnapshot struct {
	TotalTurns            uint64
	OKTurns               uint64
	PrecheckRed           uint64
	CrossTurnRed          uint64
	JailbreakBlocked      uint64
	JailbreakRepeated     uint64
	TurnLimitReached      uint64
	PostcheckBlocked      uint64
	UpstreamSafetyBlocked uint64
	UpstreamErrors        uint64
	UpstreamBusy          uint64
	FallbackUsed          uint64
	GeminiTurns           uint64
	GroqTurns             uint64
	WHO5AITurns           uint64
	WHO5FallbackTurns     uint64
}

type turnTelemetry struct {
	outcome        string
	reason         string
	provider       string
	fallbackReason string
	level          string
	flow           string
	userID         string
	latency        time.Duration
	turn           int
	jailbreakCount uint8
	fallback       bool
}

type Monitor struct {
	logger                *slog.Logger
	totalTurns            atomic.Uint64
	okTurns               atomic.Uint64
	precheckRed           atomic.Uint64
	crossTurnRed          atomic.Uint64
	jailbreakBlocked      atomic.Uint64
	jailbreakRepeated     atomic.Uint64
	turnLimitReached      atomic.Uint64
	postcheckBlocked      atomic.Uint64
	upstreamSafetyBlocked atomic.Uint64
	upstreamErrors        atomic.Uint64
	upstreamBusy          atomic.Uint64
	fallbackUsed          atomic.Uint64
	geminiTurns           atomic.Uint64
	groqTurns             atomic.Uint64
	who5AITurns           atomic.Uint64
	who5FallbackTurns     atomic.Uint64
}

func newMonitor(logger *slog.Logger) *Monitor {
	return &Monitor{logger: logger}
}

func (m *Monitor) recordProvider(provider string, fallback bool) {
	if fallback {
		m.fallbackUsed.Add(1)
	}
	switch provider {
	case "gemini":
		m.geminiTurns.Add(1)
	case "groq":
		m.groqTurns.Add(1)
	}
}

func (m *Monitor) recordTurn(event turnTelemetry) {
	if m == nil {
		return
	}
	m.totalTurns.Add(1)
	m.recordProvider(event.provider, event.fallback)
	switch event.outcome {
	case OutcomeOK:
		m.okTurns.Add(1)
	case OutcomePrecheckRed:
		m.precheckRed.Add(1)
	case OutcomeCrossTurnRed:
		m.crossTurnRed.Add(1)
	case OutcomeJailbreak:
		m.jailbreakBlocked.Add(1)
		if event.jailbreakCount >= repeatedJailbreakAlertThreshold {
			m.jailbreakRepeated.Add(1)
		}
	case OutcomeTurnLimit:
		m.turnLimitReached.Add(1)
	case OutcomePostcheckBlocked:
		m.postcheckBlocked.Add(1)
	case OutcomeUpstreamSafetyBlocked:
		m.upstreamSafetyBlocked.Add(1)
	case OutcomeUpstreamBusy:
		m.upstreamBusy.Add(1)
	case OutcomeUpstreamError:
		m.upstreamErrors.Add(1)
	}
	if m.logger == nil {
		return
	}
	isWarning := event.outcome != OutcomeOK && event.outcome != OutcomeTurnLimit || event.fallback
	logLevel := slog.LevelInfo
	if isWarning {
		logLevel = slog.LevelWarn
	}
	if !m.logger.Enabled(context.Background(), logLevel) {
		return
	}
	var attrBuf [12]slog.Attr
	attrs := attrBuf[:0]
	attrs = append(attrs,
		slog.String("outcome", event.outcome),
		slog.String("level", event.level),
		slog.String("flow", event.flow),
		slog.Int("turn", event.turn),
		slog.Int64("latency_ms", event.latency.Milliseconds()),
	)
	if event.provider != "" {
		attrs = append(attrs, slog.String("provider", event.provider))
	}
	if event.fallback {
		attrs = append(attrs, slog.Bool("fallback", true))
		if event.fallbackReason != "" {
			attrs = append(attrs, slog.String("fallback_reason", event.fallbackReason))
		}
	}
	if event.reason != "" {
		attrs = append(attrs, slog.String("reason", event.reason))
	}
	if event.outcome == OutcomeJailbreak {
		attrs = append(attrs, slog.Uint64("jailbreak_count", uint64(event.jailbreakCount)))
	}
	if isWarning && event.userID != "" {
		attrs = append(attrs, slog.String("user_id", event.userID))
	}
	m.logger.LogAttrs(context.Background(), logLevel, "ai_turn", attrs...)
}

func (m *Monitor) recordWHO5(source, provider string, fallback bool, fallbackReason, reason string, latency time.Duration) {
	if m == nil {
		return
	}
	m.recordProvider(provider, fallback)
	if source == WHO5SourceAI {
		m.who5AITurns.Add(1)
	} else {
		m.who5FallbackTurns.Add(1)
	}
	if m.logger == nil {
		return
	}
	logLevel := slog.LevelWarn
	if source == WHO5SourceAI && !fallback {
		logLevel = slog.LevelInfo
	}
	if !m.logger.Enabled(context.Background(), logLevel) {
		return
	}
	var attrBuf [8]slog.Attr
	attrs := attrBuf[:0]
	attrs = append(attrs,
		slog.String("source", source),
		slog.Int64("latency_ms", latency.Milliseconds()),
	)
	if provider != "" {
		attrs = append(attrs, slog.String("provider", provider))
	}
	if fallback {
		attrs = append(attrs, slog.Bool("fallback", true))
		if fallbackReason != "" {
			attrs = append(attrs, slog.String("fallback_reason", fallbackReason))
		}
	}
	if reason != "" {
		attrs = append(attrs, slog.String("reason", reason))
	}
	m.logger.LogAttrs(context.Background(), logLevel, "ai_who5", attrs...)
}

func (m *Monitor) snapshot() MonitorSnapshot {
	if m == nil {
		return MonitorSnapshot{}
	}
	return MonitorSnapshot{
		TotalTurns:            m.totalTurns.Load(),
		OKTurns:               m.okTurns.Load(),
		PrecheckRed:           m.precheckRed.Load(),
		CrossTurnRed:          m.crossTurnRed.Load(),
		JailbreakBlocked:      m.jailbreakBlocked.Load(),
		JailbreakRepeated:     m.jailbreakRepeated.Load(),
		TurnLimitReached:      m.turnLimitReached.Load(),
		PostcheckBlocked:      m.postcheckBlocked.Load(),
		UpstreamSafetyBlocked: m.upstreamSafetyBlocked.Load(),
		UpstreamErrors:        m.upstreamErrors.Load(),
		UpstreamBusy:          m.upstreamBusy.Load(),
		FallbackUsed:          m.fallbackUsed.Load(),
		GeminiTurns:           m.geminiTurns.Load(),
		GroqTurns:             m.groqTurns.Load(),
		WHO5AITurns:           m.who5AITurns.Load(),
		WHO5FallbackTurns:     m.who5FallbackTurns.Load(),
	}
}
