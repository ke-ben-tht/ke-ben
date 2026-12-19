package e2e

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	kebenBinPath string
	serverRoot   string
)

func TestMain(m *testing.M) {
	absServerRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve server dir: %v\n", err)
		os.Exit(1)
	}
	serverRoot = absServerRoot

	binDir, err := os.MkdirTemp("", "keben-e2e-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp bin dir: %v\n", err)
		os.Exit(1)
	}

	kebenBinPath = filepath.Join(binDir, "keben")
	buildArgs := []string{"build"}
	if strings.TrimSpace(os.Getenv("KEBEN_E2E_RACE")) == "1" {
		buildArgs = append(buildArgs, "-race")
	}
	buildArgs = append(buildArgs, "-o", kebenBinPath, "./cmd/server")
	buildCmd := exec.Command("go", buildArgs...)
	buildCmd.Dir = serverRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(binDir)
		fmt.Fprintf(os.Stderr, "build keben binary failed: %v\n%s\n", err, string(out))
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(binDir)
	os.Exit(code)
}

type apiErrorResponse struct {
	Error string `json:"error"`
}

type userPreferences struct {
	QuickReportLabel string `json:"quick_report_label,omitempty"`
	AINickname       string `json:"ai_nickname,omitempty"`
	SilentVibrate    bool   `json:"silent_vibrate,omitempty"`
}

type apiUser struct {
	ID          string          `json:"id"`
	Username    string          `json:"username,omitempty"`
	Name        string          `json:"name,omitempty"`
	Role        string          `json:"role"`
	SchoolID    string          `json:"school_id,omitempty"`
	SchoolName  string          `json:"school_name,omitempty"`
	AnonCode    string          `json:"anon_code,omitempty"`
	FriendCode  string          `json:"friend_code,omitempty"`
	Prefs       userPreferences `json:"prefs"`
	HasPasscode bool            `json:"has_passcode"`
	Status      string          `json:"status"`
	CreatedAt   string          `json:"created_at,omitempty"`
}

type authResponse struct {
	User  apiUser `json:"user"`
	Token string  `json:"token"`
}

type adminManagedUser struct {
	ID        string   `json:"id"`
	Username  string   `json:"username"`
	Name      string   `json:"name,omitempty"`
	Role      string   `json:"role"`
	SchoolID  string   `json:"school_id,omitempty"`
	SchoolIDs []string `json:"school_ids,omitempty"`
	Status    string   `json:"status"`
	CreatedAt string   `json:"created_at,omitempty"`
}

type apiSchool struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Level         string `json:"level"`
	SLAOrangeMins int    `json:"sla_orange_mins"`
	SLAYellowMins int    `json:"sla_yellow_mins"`
	CreatedAt     string `json:"created_at"`
}

type apiInviteCode struct {
	Code      string `json:"code"`
	SchoolID  string `json:"school_id"`
	MaxUses   int    `json:"max_uses"`
	UsedCount int    `json:"used_count"`
	ExpiresAt string `json:"expires_at"`
	CreatedAt string `json:"created_at"`
}

type cliAddSchoolOutput struct {
	School     apiSchool     `json:"school"`
	InviteCode apiInviteCode `json:"invite_code"`
}

type cliInviteOutput struct {
	InviteCode apiInviteCode `json:"invite_code"`
}

type cliUserOutput struct {
	User      apiUser  `json:"user"`
	SchoolIDs []string `json:"school_ids,omitempty"`
	Status    string   `json:"status,omitempty"`
}

type createCaseRequest struct {
	IsWitness         bool   `json:"is_witness"`
	Category          string `json:"category"`
	ImminentDanger    bool   `json:"imminent_danger"`
	Repeated          bool   `json:"repeated"`
	SleepOrSchoolFear bool   `json:"sleep_or_school_fear"`
	SaveOnly          bool   `json:"save_only"`
	Description       string `json:"description,omitempty"`
	IncidentLocation  string `json:"incident_location,omitempty"`
	OccurredAt        string `json:"occurred_at,omitempty"`
}

type apiCase struct {
	ID                string `json:"id"`
	CaseCode          string `json:"case_code"`
	SchoolID          string `json:"school_id"`
	ReporterAnonCode  string `json:"reporter_anon_code"`
	IsWitness         bool   `json:"is_witness"`
	Category          string `json:"category"`
	ImminentDanger    bool   `json:"imminent_danger"`
	Repeated          bool   `json:"repeated"`
	SleepOrSchoolFear bool   `json:"sleep_or_school_fear"`
	Lane              string `json:"lane"`
	Status            string `json:"status"`
	AssignedTo        string `json:"assigned_to,omitempty"`
	EscalatedToSchool bool   `json:"escalated_to_school"`
	Description       string `json:"description,omitempty"`
	IncidentLocation  string `json:"incident_location,omitempty"`
	OccurredAt        string `json:"occurred_at,omitempty"`
	SLADueAt          string `json:"sla_due_at,omitempty"`
	ResolutionNote    string `json:"resolution_note,omitempty"`
	FlaggedUnreliable bool   `json:"flagged_unreliable"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
	ClosedAt          string `json:"closed_at,omitempty"`
}

type apiCaseMessage struct {
	ID         string `json:"id"`
	CaseID     string `json:"case_id"`
	SenderRole string `json:"sender_role"`
	Body       string `json:"body"`
	CreatedAt  string `json:"created_at"`
}

type apiCaseAttachment struct {
	ID               string `json:"id"`
	CaseID           string `json:"case_id"`
	SHA256Hash       string `json:"sha256_hash"`
	FilePath         string `json:"file_path,omitempty"`
	MIMEType         string `json:"mime_type,omitempty"`
	MetadataNote     string `json:"metadata_note,omitempty"`
	SensitiveUnder18 bool   `json:"sensitive_under_18"`
	CreatedAt        string `json:"created_at"`
}

type apiCaseDetail struct {
	Case            apiCase             `json:"case"`
	Messages        []apiCaseMessage    `json:"messages"`
	HasMoreMessages bool                `json:"has_more_messages,omitempty"`
	Attachments     []apiCaseAttachment `json:"attachments"`
}

type counselorCasePatchRequest struct {
	Status            *string `json:"status,omitempty"`
	Lane              *string `json:"lane,omitempty"`
	LaneReason        string  `json:"lane_reason,omitempty"`
	AssignedTo        *string `json:"assigned_to,omitempty"`
	ResolutionNote    *string `json:"resolution_note,omitempty"`
	FlaggedUnreliable *bool   `json:"flagged_unreliable,omitempty"`
	EscalatedToSchool *bool   `json:"escalated_to_school,omitempty"`
}

type apiCaseEvent struct {
	Type       string `json:"type"`
	CaseID     string `json:"case_id"`
	CaseCode   string `json:"case_code"`
	SchoolID   string `json:"school_id"`
	Lane       string `json:"lane"`
	SenderRole string `json:"sender_role,omitempty"`
	CreatedAt  string `json:"created_at"`
	Raw        string `json:"-"`
}

type redAlertPayload struct {
	CaseCode  string `json:"case_code"`
	SchoolID  string `json:"school_id"`
	Category  string `json:"category"`
	Lane      string `json:"lane"`
	SLADueAt  string `json:"sla_due_at"`
	CreatedAt string `json:"created_at"`
}

type heatmapBucket struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type apiSchoolHeatmap struct {
	SchoolID          string          `json:"school_id"`
	Days              int             `json:"days"`
	MinReporters      int             `json:"min_reporters"`
	SufficientSample  bool            `json:"sufficient_sample"`
	DistinctReporters int             `json:"distinct_reporters"`
	TotalCases        int             `json:"total_cases"`
	ByLocation        []heatmapBucket `json:"by_location"`
	ByTimeBucket      []heatmapBucket `json:"by_time_bucket"`
	ByCategory        []heatmapBucket `json:"by_category"`
}

type apiMoodCheckin struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	SchoolID   string `json:"school_id,omitempty"`
	MoodLevel  int    `json:"mood_level"`
	ContextTag string `json:"context_tag,omitempty"`
	Note       string `json:"note,omitempty"`
	CreatedAt  string `json:"created_at"`
}

type apiMoodCheckinResult struct {
	Checkin        apiMoodCheckin `json:"checkin"`
	SuggestSupport bool           `json:"suggest_support"`
}

type apiCheckinsList struct {
	Checkins []apiMoodCheckin `json:"checkins"`
}

type apiWHO5Input struct {
	Q1 int `json:"q1"`
	Q2 int `json:"q2"`
	Q3 int `json:"q3"`
	Q4 int `json:"q4"`
	Q5 int `json:"q5"`
}

type apiWHO5Assessment struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	Q1         int    `json:"q1"`
	Q2         int    `json:"q2"`
	Q3         int    `json:"q3"`
	Q4         int    `json:"q4"`
	Q5         int    `json:"q5"`
	TotalScore int    `json:"total_score"`
	CreatedAt  string `json:"created_at"`
}

type apiWHO5Result struct {
	Assessment       apiWHO5Assessment `json:"assessment"`
	SuggestCounselor bool              `json:"suggest_counselor"`
	GuidanceNote     string            `json:"guidance_note"`
}

type apiWHO5List struct {
	Assessments []apiWHO5Assessment `json:"assessments"`
}

type dailyMoodStat struct {
	Date         string  `json:"date"`
	AvgMood      float64 `json:"avg_mood"`
	CheckinCount int     `json:"checkin_count"`
}

type apiSchoolMoodSummary struct {
	SchoolID         string          `json:"school_id"`
	Days             int             `json:"days"`
	MinStudents      int             `json:"min_students"`
	SufficientSample bool            `json:"sufficient_sample"`
	UniqueStudents   int             `json:"unique_students,omitempty"`
	Daily            []dailyMoodStat `json:"daily"`
}

type aiTurnRequest struct {
	SessionID  string `json:"session_id,omitempty"`
	TurnID     string `json:"turn_id,omitempty"`
	Message    string `json:"message"`
	Flow       string `json:"flow,omitempty"`
	AINickname string `json:"ai_nickname,omitempty"`
}

type aiTurnResponse struct {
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

type mockWebhookServer struct {
	server *httptest.Server
	URL    string

	mu           sync.Mutex
	failFirst    int
	attempts     int
	events       []redAlertPayload
	notifyCh     chan struct{}
	lastHeaders  http.Header
	rawBodyError string
}

func newMockWebhookServer(t *testing.T, failFirst int) *mockWebhookServer {
	t.Helper()
	m := &mockWebhookServer{
		failFirst: failFirst,
		notifyCh:  make(chan struct{}, 64),
	}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read error", http.StatusBadRequest)
			return
		}
		var payload redAlertPayload
		unmarshalErr := json.Unmarshal(body, &payload)

		m.mu.Lock()
		m.attempts++
		attemptNum := m.attempts
		m.lastHeaders = r.Header.Clone()
		if unmarshalErr != nil {
			m.rawBodyError = unmarshalErr.Error()
		}
		shouldFail := attemptNum <= m.failFirst
		if !shouldFail && unmarshalErr == nil {
			m.events = append(m.events, payload)
		}
		m.mu.Unlock()

		if shouldFail {
			http.Error(w, "simulated webhook failure", http.StatusInternalServerError)
			return
		}
		if unmarshalErr != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		select {
		case m.notifyCh <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	m.URL = m.server.URL
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockWebhookServer) Events() []redAlertPayload {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]redAlertPayload, len(m.events))
	copy(out, m.events)
	return out
}

func (m *mockWebhookServer) Attempts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.attempts
}

func (m *mockWebhookServer) WaitForEvents(t *testing.T, count int, timeout time.Duration) []redAlertPayload {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		events := m.Events()
		if len(events) >= count {
			return events
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			m.mu.Lock()
			attempts := m.attempts
			rawErr := m.rawBodyError
			m.mu.Unlock()
			t.Fatalf("timed out waiting for %d red webhook events (got %d, attempts=%d, err=%q)", count, len(events), attempts, rawErr)
		}
		select {
		case <-m.notifyCh:
		case <-time.After(min(remaining, 50*time.Millisecond)):
		}
	}
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiGenerationConfig struct {
	Temperature     float64 `json:"temperature"`
	MaxOutputTokens int     `json:"maxOutputTokens"`
}

type geminiUpstreamRequest struct {
	SystemInstruction *geminiContent          `json:"systemInstruction"`
	Contents          []geminiContent         `json:"contents"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig"`
}

type capturedGeminiRequest struct {
	Path         string
	Model        string
	APIKey       string
	SystemPrompt string
	Contents     []geminiContent
	Raw          geminiUpstreamRequest
}

type geminiScriptedResponse struct {
	statusCode int
	replyText  string
	rawBody    string
}

type geminiGate struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *geminiGate) closeRelease() {
	g.once.Do(func() {
		close(g.release)
	})
}

type geminiBarrier struct {
	target      int
	mu          sync.Mutex
	count       int
	reached     chan struct{}
	release     chan struct{}
	reachedOnce sync.Once
	releaseOnce sync.Once
}

func (b *geminiBarrier) arrive() {
	b.mu.Lock()
	b.count++
	shouldSignal := b.count >= b.target
	b.mu.Unlock()
	if shouldSignal {
		b.reachedOnce.Do(func() {
			close(b.reached)
		})
	}
}

func (b *geminiBarrier) closeRelease() {
	b.releaseOnce.Do(func() {
		close(b.release)
	})
}

type mockGeminiServer struct {
	server *httptest.Server
	URL    string

	mu            sync.Mutex
	defaultReply  string
	queue         []geminiScriptedResponse
	requests      []capturedGeminiRequest
	schemaErrors  []string
	activeGate    *geminiGate
	activeBarrier *geminiBarrier
}

func newMockGeminiServer(t *testing.T) *mockGeminiServer {
	t.Helper()
	m := &mockGeminiServer{
		defaultReply: "Mình đang lắng nghe bạn. Bạn có muốn thử bài tập thở chậm 4-4-6 cùng mình không?",
	}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			m.recordSchemaError(fmt.Sprintf("unexpected method %s", r.Method))
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasSuffix(r.URL.Path, ":generateContent") ||
			(!strings.HasPrefix(r.URL.Path, "/models/") && !strings.HasPrefix(r.URL.Path, "/v1beta/models/")) {
			m.recordSchemaError(fmt.Sprintf("unexpected path %s", r.URL.Path))
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		apiKey := r.Header.Get("x-goog-api-key")
		if strings.TrimSpace(apiKey) == "" {
			m.recordSchemaError("missing x-goog-api-key header")
			http.Error(w, "missing api key", http.StatusUnauthorized)
			return
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		var reqPayload geminiUpstreamRequest
		if err := json.Unmarshal(body, &reqPayload); err != nil {
			m.recordSchemaError(fmt.Sprintf("invalid json: %v", err))
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}

		systemPrompt := ""
		if reqPayload.SystemInstruction == nil || len(reqPayload.SystemInstruction.Parts) == 0 || strings.TrimSpace(reqPayload.SystemInstruction.Parts[0].Text) == "" {
			m.recordSchemaError("missing systemInstruction.parts[0].text")
		} else {
			systemPrompt = reqPayload.SystemInstruction.Parts[0].Text
		}
		if len(reqPayload.Contents) == 0 {
			m.recordSchemaError("empty contents")
		} else {
			last := reqPayload.Contents[len(reqPayload.Contents)-1]
			if last.Role != "user" {
				m.recordSchemaError(fmt.Sprintf("expected last content role=user, got %q", last.Role))
			}
		}
		if reqPayload.GenerationConfig == nil || reqPayload.GenerationConfig.MaxOutputTokens <= 0 {
			m.recordSchemaError("missing or invalid generationConfig")
		}

		modelPart := strings.TrimPrefix(r.URL.Path, "/v1beta")
		modelPart = strings.TrimPrefix(modelPart, "/models/")
		modelPart = strings.TrimSuffix(modelPart, ":generateContent")

		m.mu.Lock()
		m.requests = append(m.requests, capturedGeminiRequest{
			Path:         r.URL.Path,
			Model:        modelPart,
			APIKey:       apiKey,
			SystemPrompt: systemPrompt,
			Contents:     reqPayload.Contents,
			Raw:          reqPayload,
		})
		gate := m.activeGate
		m.activeGate = nil
		barrier := m.activeBarrier

		resp := geminiScriptedResponse{
			statusCode: http.StatusOK,
			replyText:  m.defaultReply,
		}
		if len(m.queue) > 0 {
			resp = m.queue[0]
			m.queue = m.queue[1:]
		}
		m.mu.Unlock()

		if barrier != nil {
			barrier.arrive()
			select {
			case <-barrier.release:
			case <-r.Context().Done():
				return
			}
		}

		if gate != nil {
			close(gate.entered)
			select {
			case <-gate.release:
			case <-r.Context().Done():
				return
			}
		}

		if resp.statusCode != http.StatusOK {
			w.WriteHeader(resp.statusCode)
			if resp.rawBody != "" {
				_, _ = w.Write([]byte(resp.rawBody))
			} else {
				_, _ = w.Write([]byte(`{"error":{"message":"upstream error"}}`))
			}
			return
		}
		if resp.rawBody != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(resp.rawBody))
			return
		}

		out := map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]string{
							{"text": resp.replyText},
						},
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	m.URL = m.server.URL
	t.Cleanup(func() {
		m.releaseBlocked()
		m.server.Close()
	})
	return m
}

func (m *mockGeminiServer) releaseBlocked() {
	m.mu.Lock()
	gate := m.activeGate
	m.activeGate = nil
	barrier := m.activeBarrier
	m.activeBarrier = nil
	m.mu.Unlock()
	if gate != nil {
		gate.closeRelease()
	}
	if barrier != nil {
		barrier.closeRelease()
	}
}

func (m *mockGeminiServer) recordSchemaError(msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schemaErrors = append(m.schemaErrors, msg)
}

func (m *mockGeminiServer) SetNextReply(reply string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue = append(m.queue, geminiScriptedResponse{statusCode: http.StatusOK, replyText: reply})
}

func (m *mockGeminiServer) SetNextStatus(code int, rawBody string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue = append(m.queue, geminiScriptedResponse{statusCode: code, rawBody: rawBody})
}

func (m *mockGeminiServer) SetNextRawBody(rawBody string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue = append(m.queue, geminiScriptedResponse{statusCode: http.StatusOK, rawBody: rawBody})
}

func (m *mockGeminiServer) SetBlockingGate() (entered <-chan struct{}, release chan<- struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := &geminiGate{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	m.activeGate = g
	return g.entered, g.release
}

func (m *mockGeminiServer) SetBarrier(target int) (reached <-chan struct{}, release func()) {
	b := &geminiBarrier{
		target:  target,
		reached: make(chan struct{}),
		release: make(chan struct{}),
	}
	m.mu.Lock()
	m.activeBarrier = b
	m.mu.Unlock()
	return b.reached, func() {
		m.mu.Lock()
		if m.activeBarrier == b {
			m.activeBarrier = nil
		}
		m.mu.Unlock()
		b.closeRelease()
	}
}

func (m *mockGeminiServer) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func (m *mockGeminiServer) Requests() []capturedGeminiRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]capturedGeminiRequest, len(m.requests))
	copy(out, m.requests)
	return out
}

func (m *mockGeminiServer) SchemaErrors() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.schemaErrors))
	copy(out, m.schemaErrors)
	return out
}

type envConfig struct {
	emptyGeminiKey    bool
	geminiModel       string
	webhookFailFirst  int
	disableWebhook    bool
	trustedProxies    string
	trustedProxiesSet bool
	extraEnv          map[string]string
}

type envOption func(*envConfig)

func withEnv(key, value string) envOption {
	return func(c *envConfig) {
		if c.extraEnv == nil {
			c.extraEnv = make(map[string]string)
		}
		c.extraEnv[key] = value
	}
}

func withEmptyGeminiKey() envOption {
	return func(c *envConfig) { c.emptyGeminiKey = true }
}

func withGeminiModel(model string) envOption {
	return func(c *envConfig) { c.geminiModel = model }
}

func withWebhookFailFirst(n int) envOption {
	return func(c *envConfig) { c.webhookFailFirst = n }
}

func withNoWebhook() envOption {
	return func(c *envConfig) { c.disableWebhook = true }
}

func withTrustedProxies(v string) envOption {
	return func(c *envConfig) {
		c.trustedProxies = v
		c.trustedProxiesSet = true
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type e2eEnv struct {
	DataDir string
	BaseURL string
	Port    string
	Webhook *mockWebhookServer
	Gemini  *mockGeminiServer

	cfg        envConfig
	httpClient *http.Client

	mu        sync.Mutex
	serverCmd *exec.Cmd
	serverLog *syncBuffer
	waitDone  chan error
}

func newTestEnv(t *testing.T, opts ...envOption) *e2eEnv {
	t.Helper()
	return newTestEnvWithDataDir(t, t.TempDir(), opts...)
}

func newTestEnvWithDataDir(t *testing.T, dataDir string, opts ...envOption) *e2eEnv {
	t.Helper()
	cfg := envConfig{
		geminiModel: "gemini-2.5-flash",
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	transport := &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     30 * time.Second,
	}
	env := &e2eEnv{
		DataDir:    dataDir,
		Gemini:     newMockGeminiServer(t),
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 10 * time.Second, Transport: transport},
	}
	if !cfg.disableWebhook {
		env.Webhook = newMockWebhookServer(t, cfg.webhookFailFirst)
	}

	env.StartServer(t)
	t.Cleanup(func() {
		env.StopServer()
		transport.CloseIdleConnections()
		if errs := env.Gemini.SchemaErrors(); len(errs) > 0 {
			t.Errorf("mock Gemini observed schema errors: %v", errs)
		}
	})
	return env
}

func (e *e2eEnv) StartServer(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	if e.serverCmd != nil {
		e.mu.Unlock()
		t.Fatalf("server already running")
	}

	cmd := exec.Command(kebenBinPath, "serve")
	envVars := filteredBaseEnv()
	envVars = append(envVars,
		"HOST=127.0.0.1",
		"PORT=0",
		"DATA_DIR="+e.DataDir,
		"GEMINI_MODEL="+e.cfg.geminiModel,
		"GEMINI_BASE_URL="+e.Gemini.URL,
	)
	if e.cfg.emptyGeminiKey {
		envVars = append(envVars, "GEMINI_API_KEY=")
	} else {
		envVars = append(envVars, "GEMINI_API_KEY=test-gemini-key")
	}
	if e.Webhook != nil {
		envVars = append(envVars, "RED_ALERT_WEBHOOK_URL="+e.Webhook.URL)
	} else {
		envVars = append(envVars, "RED_ALERT_WEBHOOK_URL=")
	}
	if e.cfg.trustedProxiesSet {
		envVars = append(envVars, "TRUSTED_PROXIES="+e.cfg.trustedProxies)
	}
	for k, v := range e.cfg.extraEnv {
		envVars = append(envVars, k+"="+v)
	}
	cmd.Env = envVars

	logBuf := &syncBuffer{}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		e.mu.Unlock()
		t.Fatalf("create keben server stdout pipe: %v", err)
	}
	cmd.Stderr = logBuf

	if err := cmd.Start(); err != nil {
		e.mu.Unlock()
		t.Fatalf("start keben server: %v", err)
	}

	listenAddrCh := make(chan string, 1)
	stdoutDone := make(chan struct{})
	go func() {
		defer close(stdoutDone)
		scanner := bufio.NewScanner(stdoutPipe)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		sentAddr := false
		for scanner.Scan() {
			line := scanner.Bytes()
			_, _ = logBuf.Write(line)
			_, _ = logBuf.Write([]byte{'\n'})
			if !sentAddr && bytes.Contains(line, []byte(`"server listening"`)) {
				var entry struct {
					Msg  string `json:"msg"`
					Addr string `json:"addr"`
				}
				if json.Unmarshal(line, &entry) == nil && entry.Msg == "server listening" && entry.Addr != "" {
					sentAddr = true
					listenAddrCh <- entry.Addr
				}
			}
		}
	}()

	waitCh := make(chan error, 1)
	go func() {
		<-stdoutDone
		waitCh <- cmd.Wait()
	}()

	e.serverCmd = cmd
	e.serverLog = logBuf
	e.waitDone = waitCh
	e.mu.Unlock()

	var listenAddr string
	select {
	case listenAddr = <-listenAddrCh:
	case err := <-waitCh:
		e.mu.Lock()
		e.serverCmd = nil
		e.mu.Unlock()
		t.Fatalf("keben server exited prematurely: %v\nlogs:\n%s", err, logBuf.String())
	case <-time.After(10 * time.Second):
		e.StopServer()
		t.Fatalf("timed out waiting for keben server listening log\nlogs:\n%s", logBuf.String())
	}

	_, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		e.StopServer()
		t.Fatalf("parse server listening addr %q: %v", listenAddr, err)
	}
	e.mu.Lock()
	e.Port = port
	e.BaseURL = "http://" + listenAddr
	e.mu.Unlock()

	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := e.httpClient.Get(e.BaseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		select {
		case waitErr := <-waitCh:
			e.mu.Lock()
			e.serverCmd = nil
			e.mu.Unlock()
			t.Fatalf("keben server exited before /healthz succeeded: %v\nlogs:\n%s", waitErr, logBuf.String())
		default:
		}
		if time.Now().After(deadline) {
			e.StopServer()
			t.Fatalf("timed out waiting for /healthz on %s\nlogs:\n%s", e.BaseURL, logBuf.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *e2eEnv) StopServer() {
	e.mu.Lock()
	cmd := e.serverCmd
	waitCh := e.waitDone
	e.serverCmd = nil
	e.waitDone = nil
	e.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-waitCh:
		return
	case <-time.After(3 * time.Second):
	}
	_ = cmd.Process.Kill()
	select {
	case <-waitCh:
	case <-time.After(2 * time.Second):
	}
}

func (e *e2eEnv) RestartServer(t *testing.T) {
	t.Helper()
	e.StopServer()
	e.StartServer(t)
}

func filteredBaseEnv() []string {
	skip := map[string]bool{
		"HOST":                       true,
		"PORT":                       true,
		"DATA_DIR":                   true,
		"MAX_CONNS":                  true,
		"GOMEMLIMIT":                 true,
		"RED_ALERT_WEBHOOK_URL":      true,
		"GEMINI_API_KEY":             true,
		"GEMINI_MODEL":               true,
		"GEMINI_BASE_URL":            true,
		"TRUSTED_PROXIES":            true,
		"KEBEN_WEB_HOST":             true,
		"KEBEN_API_HOST":             true,
		"KEBEN_LANDING_HOST":         true,
		"PASSKEY_ORIGINS":            true,
		"WEBPUSH_ALLOWED_HOSTS":      true,
		"VAPID_PUBLIC_KEY":           true,
		"VAPID_PRIVATE_KEY":          true,
		"VAPID_SUBJECT":              true,
		"LOGIN_IP_RATE_LIMIT":        true,
		"REGISTER_IP_RATE_LIMIT":     true,
		"AI_TURN_IP_RATE_LIMIT":      true,
		"CASE_MSG_IP_RATE_LIMIT":     true,
		"AUTH_INVALID_IP_RATE_LIMIT": true,
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if ok && skip[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func (e *e2eEnv) CLI(args ...string) (string, string, int) {
	return e.CLIRaw(map[string]string{"DATA_DIR": e.DataDir}, append([]string{"admin"}, args...)...)
}

func (e *e2eEnv) CLIRaw(envOverrides map[string]string, args ...string) (string, string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, kebenBinPath, args...)
	envMap := make(map[string]string)
	for _, kv := range filteredBaseEnv() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	for k, v := range envOverrides {
		if v == "__UNSET__" {
			delete(envMap, k)
		} else {
			envMap[k] = v
		}
	}
	envList := make([]string, 0, len(envMap))
	for k, v := range envMap {
		envList = append(envList, k+"="+v)
	}
	cmd.Env = envList

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return stdout.String(), stderr.String(), exitCode
}

func (e *e2eEnv) CLIAddSchool(t *testing.T, name, level, inviteCode string, slaOrange, slaYellow int) cliAddSchoolOutput {
	t.Helper()
	args := []string{"add-school", "--name", name, "--level", level}
	if slaOrange > 0 {
		args = append(args, "--sla-orange", fmt.Sprintf("%d", slaOrange))
	}
	if slaYellow > 0 {
		args = append(args, "--sla-yellow", fmt.Sprintf("%d", slaYellow))
	}
	if inviteCode != "" {
		args = append(args, "--invite-code", inviteCode)
	}
	stdout, stderr, code := e.CLI(args...)
	if code != 0 {
		t.Fatalf("CLI add-school failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliAddSchoolOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI add-school output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLIInviteCreate(t *testing.T, schoolID, code string, maxUses, expiresDays int) apiInviteCode {
	t.Helper()
	args := []string{"invite", "create", "--school-id", schoolID}
	if code != "" {
		args = append(args, "--code", code)
	}
	if maxUses > 0 {
		args = append(args, "--max-uses", fmt.Sprintf("%d", maxUses))
	}
	if expiresDays > 0 {
		args = append(args, "--expires-days", fmt.Sprintf("%d", expiresDays))
	}
	stdout, stderr, exitCode := e.CLI(args...)
	if exitCode != 0 {
		t.Fatalf("CLI invite create failed (code=%d): stderr=%s stdout=%s", exitCode, stderr, stdout)
	}

	var wrapped cliInviteOutput
	if err := json.Unmarshal([]byte(stdout), &wrapped); err == nil && wrapped.InviteCode.Code != "" {
		return wrapped.InviteCode
	}
	var direct apiInviteCode
	if err := json.Unmarshal([]byte(stdout), &direct); err != nil || direct.Code == "" {
		t.Fatalf("decode CLI invite create output: err=%v stdout=%s", err, stdout)
	}
	return direct
}

func (e *e2eEnv) CLIAddStaff(t *testing.T, username, password, schoolID, name string, triage bool) cliUserOutput {
	t.Helper()
	args := []string{"add-staff", "--username", username, "--password", password, "--school", schoolID}
	if name != "" {
		args = append(args, "--name", name)
	}
	if triage {
		args = append(args, "--triage")
	}
	stdout, stderr, code := e.CLI(args...)
	if code != 0 {
		t.Fatalf("CLI add-staff failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliUserOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI add-staff output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLIUserCreate(t *testing.T, username, password, name, role, schoolID string) cliUserOutput {
	t.Helper()
	args := []string{"user", "create", "--username", username, "--password", password, "--role", role}
	if name != "" {
		args = append(args, "--name", name)
	}
	if schoolID != "" {
		args = append(args, "--school-id", schoolID)
	}
	stdout, stderr, code := e.CLI(args...)
	if code != 0 {
		t.Fatalf("CLI user create failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliUserOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI user create output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLICounselorAssign(t *testing.T, userRef string, schoolIDs ...string) cliUserOutput {
	t.Helper()
	args := []string{"counselor", "assign", "--user", userRef}
	for _, s := range schoolIDs {
		args = append(args, "--school", s)
	}
	stdout, stderr, code := e.CLI(args...)
	if code != 0 {
		t.Fatalf("CLI counselor assign failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliUserOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI counselor assign output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLIUserDisable(t *testing.T, userRef string) cliUserOutput {
	t.Helper()
	stdout, stderr, code := e.CLI("user", "disable", "--user", userRef)
	if code != 0 {
		t.Fatalf("CLI user disable failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliUserOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI user disable output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLIUserEnable(t *testing.T, userRef string) cliUserOutput {
	t.Helper()
	stdout, stderr, code := e.CLI("user", "enable", "--user", userRef)
	if code != 0 {
		t.Fatalf("CLI user enable failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliUserOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI user enable output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLIUserResetPassword(t *testing.T, userRef, newPassword string) cliUserOutput {
	t.Helper()
	stdout, stderr, code := e.CLI("user", "reset-password", "--user", userRef, "--password", newPassword)
	if code != 0 {
		t.Fatalf("CLI user reset-password failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out cliUserOutput
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI user reset-password output: %v\n%s", err, stdout)
	}
	return out
}

func (e *e2eEnv) CLISchoolList(t *testing.T) []apiSchool {
	t.Helper()
	stdout, stderr, code := e.CLI("school", "list")
	if code != 0 {
		t.Fatalf("CLI school list failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out struct {
		Schools []apiSchool `json:"schools"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI school list output: %v\n%s", err, stdout)
	}
	return out.Schools
}

func (e *e2eEnv) CLIUserList(t *testing.T, schoolID, role string) ([]adminManagedUser, string) {
	t.Helper()
	args := []string{"user", "list"}
	if schoolID != "" {
		args = append(args, "--school-id", schoolID)
	}
	if role != "" {
		args = append(args, "--role", role)
	}
	stdout, stderr, code := e.CLI(args...)
	if code != 0 {
		t.Fatalf("CLI user list failed (code=%d): stderr=%s stdout=%s", code, stderr, stdout)
	}
	var out struct {
		Users []adminManagedUser `json:"users"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode CLI user list output: %v\n%s", err, stdout)
	}
	return out.Users, stdout
}

func (e *e2eEnv) doJSON(t *testing.T, method, path, token, xff string, reqBody any, respOut any) (int, []byte) {
	t.Helper()
	var headers map[string]string
	if xff != "" {
		headers = map[string]string{"X-Forwarded-For": xff}
	}
	status, _, raw := e.doJSONWithHeaders(t, method, path, token, headers, reqBody, respOut)
	return status, raw
}

func (e *e2eEnv) doJSONWithHeaders(t *testing.T, method, path, token string, headers map[string]string, reqBody any, respOut any) (int, http.Header, []byte) {
	t.Helper()
	var bodyReader io.Reader
	if reqBody != nil {
		switch v := reqBody.(type) {
		case []byte:
			bodyReader = bytes.NewReader(v)
		case string:
			bodyReader = strings.NewReader(v)
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal request body: %v", err)
			}
			bodyReader = bytes.NewReader(encoded)
		}
	}

	req, err := http.NewRequest(method, e.BaseURL+path, bodyReader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body %s %s: %v", method, path, err)
	}
	if respOut != nil && len(raw) > 0 && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, respOut); err != nil {
			t.Fatalf("unmarshal response %s %s (status=%d): %v\nbody=%s", method, path, resp.StatusCode, err, string(raw))
		}
	}
	return resp.StatusCode, resp.Header, raw
}

type multipartFilePart struct {
	FieldName   string
	FileName    string
	ContentType string
	Data        []byte
}

func (e *e2eEnv) doMultipart(t *testing.T, path, token string, fields map[string]string, files []multipartFilePart, respOut any) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	multipartWriter := multipart.NewWriter(&buf)
	for key, value := range fields {
		if err := multipartWriter.WriteField(key, value); err != nil {
			t.Fatalf("write multipart field %s: %v", key, err)
		}
	}
	for _, filePart := range files {
		fieldName := filePart.FieldName
		if fieldName == "" {
			fieldName = "file"
		}
		fileName := filePart.FileName
		if fileName == "" {
			fileName = "evidence.bin"
		}
		contentType := filePart.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		partHeader := make(textproto.MIMEHeader)
		partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, fileName))
		partHeader.Set("Content-Type", contentType)
		part, err := multipartWriter.CreatePart(partHeader)
		if err != nil {
			t.Fatalf("create multipart file part: %v", err)
		}
		if _, err := part.Write(filePart.Data); err != nil {
			t.Fatalf("write multipart file bytes: %v", err)
		}
	}
	if err := multipartWriter.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, e.BaseURL+path, &buf)
	if err != nil {
		t.Fatalf("new multipart request %s: %v", path, err)
	}
	req.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		t.Fatalf("multipart POST %s failed: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read multipart response %s: %v", path, err)
	}
	if respOut != nil && len(raw) > 0 && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, respOut); err != nil {
			t.Fatalf("unmarshal multipart response %s (status=%d): %v\nbody=%s", path, resp.StatusCode, err, string(raw))
		}
	}
	return resp.StatusCode, raw
}

type orderedMultipartPart struct {
	FieldName string
	Value     string
	File      *multipartFilePart
}

func (e *e2eEnv) doMultipartOrdered(t *testing.T, path, token string, parts []orderedMultipartPart, respOut any) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	multipartWriter := multipart.NewWriter(&buf)
	for _, item := range parts {
		if item.File != nil {
			filePart := *item.File
			fieldName := filePart.FieldName
			if fieldName == "" {
				fieldName = "file"
			}
			fileName := filePart.FileName
			if fileName == "" {
				fileName = "evidence.bin"
			}
			contentType := filePart.ContentType
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			partHeader := make(textproto.MIMEHeader)
			partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, fileName))
			partHeader.Set("Content-Type", contentType)
			part, err := multipartWriter.CreatePart(partHeader)
			if err != nil {
				t.Fatalf("create multipart file part: %v", err)
			}
			if _, err := part.Write(filePart.Data); err != nil {
				t.Fatalf("write multipart file bytes: %v", err)
			}
			continue
		}
		if err := multipartWriter.WriteField(item.FieldName, item.Value); err != nil {
			t.Fatalf("write multipart field %s: %v", item.FieldName, err)
		}
	}
	if err := multipartWriter.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, e.BaseURL+path, &buf)
	if err != nil {
		t.Fatalf("new multipart request %s: %v", path, err)
	}
	req.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		t.Fatalf("multipart POST %s failed: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read multipart response %s: %v", path, err)
	}
	if respOut != nil && len(raw) > 0 && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, respOut); err != nil {
			t.Fatalf("unmarshal multipart response %s (status=%d): %v\nbody=%s", path, resp.StatusCode, err, string(raw))
		}
	}
	return resp.StatusCode, raw
}

type sseClient struct {
	cancel context.CancelFunc
	resp   *http.Response
	events chan apiCaseEvent
	errCh  chan error
	closed chan struct{}
	once   sync.Once
}

func (e *e2eEnv) openSSE(t *testing.T, token string) *sseClient {
	t.Helper()
	return e.openCaseSSE(t, "/api/counselor/events", token)
}

func (e *e2eEnv) openCaseSSE(t *testing.T, path, token string) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.BaseURL+path, nil)
	if err != nil {
		cancel()
		t.Fatalf("new SSE request %s: %v", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open SSE stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("SSE stream expected 200, got %d: %s", resp.StatusCode, string(raw))
	}
	if contentType := resp.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("expected text/event-stream Content-Type, got %q", contentType)
	}

	streamClient := &sseClient{
		cancel: cancel,
		resp:   resp,
		events: make(chan apiCaseEvent, 64),
		errCh:  make(chan error, 1),
		closed: make(chan struct{}),
	}
	connectedCh := make(chan struct{}, 1)

	go func() {
		defer close(streamClient.closed)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
		var eventType, dataLine string
		signaledConnect := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if dataLine != "" {
					var event apiCaseEvent
					if err := json.Unmarshal([]byte(dataLine), &event); err == nil {
						if event.Type == "" {
							event.Type = eventType
						}
						event.Raw = dataLine
						select {
						case streamClient.events <- event:
						case <-ctx.Done():
							return
						}
					}
				}
				eventType = ""
				dataLine = ""
				continue
			}
			if strings.HasPrefix(line, ":") {
				if !signaledConnect && strings.Contains(line, "connected") {
					signaledConnect = true
					connectedCh <- struct{}{}
				}
				continue
			}
			if value, ok := strings.CutPrefix(line, "event:"); ok {
				eventType = strings.TrimSpace(value)
			} else if value, ok := strings.CutPrefix(line, "data:"); ok {
				dataLine = strings.TrimSpace(value)
			}
		}
		if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
			streamClient.errCh <- err
		}
	}()

	select {
	case <-connectedCh:
	case err := <-streamClient.errCh:
		streamClient.Close()
		t.Fatalf("SSE read error before connected frame: %v", err)
	case <-time.After(5 * time.Second):
		streamClient.Close()
		t.Fatalf("timed out waiting for SSE ': connected' frame")
	}

	t.Cleanup(streamClient.Close)
	return streamClient
}

func (s *sseClient) Close() {
	s.once.Do(func() {
		s.cancel()
		_ = s.resp.Body.Close()
		select {
		case <-s.closed:
		case <-time.After(2 * time.Second):
		}
	})
}

func (s *sseClient) WaitClosed(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case <-s.closed:
		return
	case <-time.After(timeout):
		t.Fatalf("timed out after %v waiting for SSE stream to close", timeout)
	}
}

func (s *sseClient) WaitEvent(t *testing.T, timeout time.Duration, pred func(apiCaseEvent) bool) apiCaseEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-s.events:
			if pred == nil || pred(ev) {
				return ev
			}
		case err := <-s.errCh:
			t.Fatalf("SSE stream error while waiting for event: %v", err)
		case <-s.closed:
			for {
				select {
				case ev := <-s.events:
					if pred == nil || pred(ev) {
						return ev
					}
				default:
					t.Fatalf("SSE stream closed before receiving matching event")
				}
			}
		case <-deadline:
			t.Fatalf("timed out after %v waiting for matching SSE event", timeout)
		}
	}
}

func (s *sseClient) AssertNoEvent(t *testing.T, wait time.Duration, pred func(apiCaseEvent) bool) {
	t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case ev := <-s.events:
			if pred == nil || pred(ev) {
				t.Fatalf("unexpected SSE event received: %+v", ev)
			}
		case <-s.closed:
			for {
				select {
				case ev := <-s.events:
					if pred == nil || pred(ev) {
						t.Fatalf("unexpected SSE event received before close: %+v", ev)
					}
				default:
					return
				}
			}
		case <-deadline:
			return
		}
	}
}

func (e *e2eEnv) registerStudent(t *testing.T, inviteCode, username, password, name string) authResponse {
	t.Helper()
	var out authResponse
	status, raw := e.doJSON(t, http.MethodPost, "/api/auth/register-student", "", "", map[string]string{
		"invite_code": inviteCode,
		"username":    username,
		"password":    password,
		"name":        name,
	}, &out)
	if status != http.StatusCreated {
		t.Fatalf("register student %q expected 201, got %d: %s", username, status, string(raw))
	}
	return out
}

func (e *e2eEnv) login(t *testing.T, username, password string) authResponse {
	t.Helper()
	var out authResponse
	status, raw := e.doJSON(t, http.MethodPost, "/api/auth/login", "", "", map[string]string{
		"username": username,
		"password": password,
	}, &out)
	if status != http.StatusOK {
		t.Fatalf("login %q expected 200, got %d: %s", username, status, string(raw))
	}
	return out
}

func (e *e2eEnv) createCase(t *testing.T, studentToken string, req createCaseRequest) apiCase {
	t.Helper()
	var out apiCase
	status, raw := e.doJSON(t, http.MethodPost, "/api/cases", studentToken, "", req, &out)
	if status != http.StatusCreated {
		t.Fatalf("create case expected 201, got %d: %s", status, string(raw))
	}
	return out
}

func (e *e2eEnv) patchCounselorCase(t *testing.T, counselorToken, caseID string, patch counselorCasePatchRequest) apiCase {
	t.Helper()
	var out apiCase
	status, raw := e.doJSON(t, http.MethodPatch, "/api/counselor/cases/"+caseID, counselorToken, "", patch, &out)
	if status != http.StatusOK {
		t.Fatalf("patch counselor case %s expected 200, got %d: %s", caseID, status, string(raw))
	}
	return out
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func assertStatus(t *testing.T, got, want int, raw []byte, contextMsg string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: expected HTTP %d, got %d; body=%s", contextMsg, want, got, string(raw))
	}
}

func assertNoSensitiveMediaStored(t *testing.T, dataDir string, forbiddenRaw []byte) {
	t.Helper()

	evidenceDir := filepath.Join(dataDir, "evidence")
	if _, err := os.Stat(evidenceDir); err == nil {
		if walkErr := filepath.WalkDir(evidenceDir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				t.Fatalf("expected zero files in %s, found %s", evidenceDir, path)
			}
			return nil
		}); walkErr != nil {
			t.Fatalf("walk evidence dir %s: %v", evidenceDir, walkErr)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat evidence dir %s: %v", evidenceDir, err)
	}

	if len(forbiddenRaw) == 0 {
		return
	}
	if walkErr := filepath.WalkDir(dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if bytes.Contains(content, forbiddenRaw) {
			t.Fatalf("sensitive media raw bytes found persisted in %s", path)
		}
		return nil
	}); walkErr != nil {
		t.Fatalf("walk data dir %s: %v", dataDir, walkErr)
	}
}

func assertNoIdentityLeak(t *testing.T, raw []byte, contextMsg string, forbidden ...string) {
	t.Helper()
	s := string(raw)
	if strings.Contains(s, `"reporter_id"`) {
		t.Fatalf("%s leaked \"reporter_id\": %s", contextMsg, s)
	}
	if strings.Contains(s, `"sender_id"`) {
		t.Fatalf("%s leaked \"sender_id\": %s", contextMsg, s)
	}
	for _, needle := range forbidden {
		if needle != "" && strings.Contains(s, needle) {
			t.Fatalf("%s leaked identity string %q: %s", contextMsg, needle, s)
		}
	}
}

func parseRFC3339(t *testing.T, ts string) time.Time {
	t.Helper()
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000000Z"} {
		if parsed, err := time.Parse(layout, ts); err == nil {
			return parsed
		}
	}
	t.Fatalf("unparseable timestamp %q", ts)
	return time.Time{}
}

func ptr[T any](value T) *T { return &value }
