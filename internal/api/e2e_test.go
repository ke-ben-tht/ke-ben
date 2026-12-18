package api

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
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"keben/internal/ai"
	"keben/internal/cli"
	"keben/internal/store"
)

type e2eMockGemini struct {
	mu         sync.Mutex
	calls      int
	reply      string
	lastPrompt string
}

func (m *e2eMockGemini) Generate(_ context.Context, systemPrompt string, _ []ai.Message, _ string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	m.lastPrompt = systemPrompt
	if m.reply != "" {
		return m.reply, nil
	}
	return "Mình đang lắng nghe bạn. Hãy thử hít vào 4 giây, giữ 4 giây và thở ra 6 giây nhé.", nil
}

func (m *e2eMockGemini) setReply(reply string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reply = reply
}

func (m *e2eMockGemini) snapshot() (int, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls, m.lastPrompt
}

type e2eWebhookCapture struct {
	payload RedAlertPayload
	rawBody string
}

type e2eSSEEvent struct {
	event string
	data  string
}

func TestEndToEndPilotMVPFlow(t *testing.T) {
	dataDir := t.TempDir()

	webhookCh := make(chan e2eWebhookCapture, 16)
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer req.Body.Close()
		bodyBytes, err := io.ReadAll(io.LimitReader(req.Body, 64*1024))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var payload RedAlertPayload
		if err := json.Unmarshal(bodyBytes, &payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		webhookCh <- e2eWebhookCapture{payload: payload, rawBody: string(bodyBytes)}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(webhookSrv.Close)

	st, err := store.New(dataDir)
	if err != nil {
		t.Fatalf("store.New(%q) error = %v", dataDir, err)
	}

	mockGemini := &e2eMockGemini{}
	apiHandler := NewWithConfig(st, nil, Config{
		RedAlertWebhookURL: webhookSrv.URL,
		AIProxy:            ai.NewProxy(mockGemini),
	})
	apiSrv := httptest.NewServer(apiHandler.Routes())
	t.Cleanup(func() {
		apiSrv.Close()
		apiHandler.Close()
		_ = st.Close()
	})

	client := apiSrv.Client()

	healthResp, err := client.Get(apiSrv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz error = %v", err)
	}
	healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", healthResp.StatusCode)
	}

	var schoolCmdOut struct {
		School     store.School     `json:"school"`
		InviteCode store.InviteCode `json:"invite_code"`
	}
	e2eRunCLI(t, dataDir, &schoolCmdOut,
		"school", "create",
		"--name", "THPT Pilot MVP",
		"--level", "thpt",
		"--invite-code", "PILOT2026",
		"--max-uses", "50",
	)
	if schoolCmdOut.School.ID == "" || schoolCmdOut.InviteCode.Code != "PILOT2026" {
		t.Fatalf("unexpected school create output: %+v", schoolCmdOut)
	}
	schoolID := schoolCmdOut.School.ID

	var counselorCmdOut struct {
		User store.User `json:"user"`
	}
	e2eRunCLI(t, dataDir, &counselorCmdOut,
		"user", "create",
		"--username", "counselor.pilot",
		"--password", "cns-pass-123",
		"--role", "counselor",
		"--name", "Cô Linh",
	)
	if counselorCmdOut.User.ID == "" || counselorCmdOut.User.Role != store.RoleCounselor {
		t.Fatalf("unexpected counselor create output: %+v", counselorCmdOut)
	}

	var staffCmdOut struct {
		User store.User `json:"user"`
	}
	e2eRunCLI(t, dataDir, &staffCmdOut,
		"user", "create",
		"--username", "staff.pilot",
		"--password", "stf-pass-123",
		"--role", "school_staff",
		"--name", "Thầy An",
		"--school-id", schoolID,
	)
	if staffCmdOut.User.ID == "" || staffCmdOut.User.Role != store.RoleSchoolStaff {
		t.Fatalf("unexpected staff create output: %+v", staffCmdOut)
	}

	var assignCmdOut struct {
		User      store.User `json:"user"`
		SchoolIDs []string   `json:"school_ids"`
	}
	e2eRunCLI(t, dataDir, &assignCmdOut,
		"counselor", "assign",
		"--user", counselorCmdOut.User.Username,
		"--school", schoolID,
	)
	if len(assignCmdOut.SchoolIDs) != 1 || assignCmdOut.SchoolIDs[0] != schoolID {
		t.Fatalf("unexpected counselor assign output: %+v", assignCmdOut)
	}

	counselorAuth := e2eLogin(t, client, apiSrv.URL, "counselor.pilot", "cns-pass-123")
	staffAuth := e2eLogin(t, client, apiSrv.URL, "staff.pilot", "stf-pass-123")

	regBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": "PILOT2026",
		"username":    "student.pilot1",
		"password":    "stu-pass-123",
		"name":        "Học sinh 1",
	}, http.StatusCreated)
	var studentReg authResponse
	e2eUnmarshal(t, regBody, &studentReg)
	if studentReg.Token == "" || studentReg.User.Role != store.RoleStudent || studentReg.User.SchoolID != schoolID || studentReg.User.AnonCode == "" {
		t.Fatalf("unexpected student registration response: %+v", studentReg)
	}

	prefsBody, _ := e2eJSONRequest(t, client, http.MethodPatch, apiSrv.URL+"/api/me/preferences", studentReg.Token, store.UserPreferences{
		QuickReportLabel: "Ghi chép nhanh",
		AINickname:       "Bạn Gió",
		SilentVibrate:    true,
	}, http.StatusOK)
	var updatedPrefsUser store.User
	e2eUnmarshal(t, prefsBody, &updatedPrefsUser)
	if updatedPrefsUser.Prefs.AINickname != "Bạn Gió" || !updatedPrefsUser.Prefs.SilentVibrate {
		t.Fatalf("unexpected preferences update result: %+v", updatedPrefsUser)
	}

	studentLogin := e2eLogin(t, client, apiSrv.URL, "student.pilot1", "stu-pass-123")
	meBody, _ := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/me", studentLogin.Token, nil, http.StatusOK)
	var meMap map[string]any
	e2eUnmarshal(t, meBody, &meMap)
	for _, requiredKey := range []string{"id", "username", "name", "role", "school_id", "anon_code", "prefs", "status"} {
		if _, exists := meMap[requiredKey]; !exists {
			t.Fatalf("/api/me missing required field %q in %s", requiredKey, string(meBody))
		}
	}
	var meUser store.User
	e2eUnmarshal(t, meBody, &meUser)
	if meUser.ID != studentReg.User.ID || meUser.Username != "student.pilot1" || meUser.Name != "Học sinh 1" ||
		meUser.Role != store.RoleStudent || meUser.SchoolID != schoolID || meUser.AnonCode != studentReg.User.AnonCode ||
		meUser.Status != store.UserStatusActive || meUser.Prefs.QuickReportLabel != "Ghi chép nhanh" {
		t.Fatalf("unexpected /api/me payload: %+v", meUser)
	}

	sseEvents, cancelSSE := e2eSubscribeSSE(t, apiSrv.URL, counselorAuth.Token)
	defer cancelSSE()

	redCaseBody, redCaseRaw := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/cases", studentLogin.Token, store.CreateCaseInput{
		Category:         store.CategorySelfHarm,
		ImminentDanger:   true,
		Description:      "Em đang rất hoảng loạn và cần gặp người hỗ trợ ngay",
		IncidentLocation: "Hành lang tầng 2",
		OccurredAt:       "2026-12-03T08:00:00Z",
	}, http.StatusCreated)
	e2eAssertNoSensitiveIDs(t, redCaseRaw)
	var redCase store.Case
	e2eUnmarshal(t, redCaseBody, &redCase)
	if redCase.Lane != store.LaneRed || redCase.Status != store.CaseStatusNew || redCase.ReporterAnonCode != studentReg.User.AnonCode {
		t.Fatalf("unexpected red case: %+v", redCase)
	}

	webhookCapture := e2eAwaitWebhook(t, webhookCh, redCase.CaseCode)
	e2eAssertNoSensitiveIDs(t, webhookCapture.rawBody)
	if webhookCapture.payload.SchoolID != schoolID || webhookCapture.payload.Lane != store.LaneRed || webhookCapture.payload.Category != store.CategorySelfHarm {
		t.Fatalf("unexpected red alert webhook payload: %+v", webhookCapture.payload)
	}

	sseRedFrame := e2eAwaitSSEEvent(t, sseEvents, "red_case_created", redCase.ID)
	e2eAssertNoSensitiveIDs(t, sseRedFrame.data)
	var sseRedEvent CaseEvent
	e2eUnmarshal(t, []byte(sseRedFrame.data), &sseRedEvent)
	if sseRedEvent.CaseCode != redCase.CaseCode || sseRedEvent.SchoolID != schoolID || sseRedEvent.Lane != store.LaneRed {
		t.Fatalf("unexpected SSE red_case_created event: %+v", sseRedEvent)
	}

	sensCaseBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/cases", studentLogin.Token, store.CreateCaseInput{
		Category:    store.CategorySensitiveMedia,
		Description: "Có người đe dọa phát tán ảnh nhạy cảm",
	}, http.StatusCreated)
	var sensitiveCase store.Case
	e2eUnmarshal(t, sensCaseBody, &sensitiveCase)
	if sensitiveCase.Lane != store.LaneRed {
		t.Fatalf("expected sensitive_media case in red lane, got %s", sensitiveCase.Lane)
	}
	_ = e2eAwaitWebhook(t, webhookCh, sensitiveCase.CaseCode)
	_ = e2eAwaitSSEEvent(t, sseEvents, "red_case_created", sensitiveCase.ID)

	sensPayload := []byte("under-18-sensitive-media-do-not-store")
	sensSum := sha256.Sum256(sensPayload)
	attBody, attRaw := e2eMultipartAttachment(t, client, apiSrv.URL, sensitiveCase.ID, studentLogin.Token, sensPayload, "ảnh nhạy cảm dưới 18 tuổi")
	if strings.Contains(attRaw, `"file_path"`) {
		t.Fatalf("sensitive attachment unexpectedly serialized file_path: %s", attRaw)
	}
	var sensitiveAtt store.CaseAttachment
	e2eUnmarshal(t, attBody, &sensitiveAtt)
	if sensitiveAtt.FilePath != "" || sensitiveAtt.SHA256Hash != hex.EncodeToString(sensSum[:]) {
		t.Fatalf("unexpected sensitive attachment result: %+v", sensitiveAtt)
	}

	evidenceDir := filepath.Join(dataDir, "evidence")
	if _, statErr := os.Stat(evidenceDir); !errors.Is(statErr, os.ErrNotExist) {
		var files []string
		_ = filepath.WalkDir(evidenceDir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr == nil && !entry.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		if len(files) > 0 {
			t.Fatalf("sensitive_media attachment wrote files to DATA_DIR/evidence: %v", files)
		}
	}

	sensDetailBody, _ := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/cases/"+sensitiveCase.ID, studentLogin.Token, nil, http.StatusOK)
	var sensDetail store.CaseDetail
	e2eUnmarshal(t, sensDetailBody, &sensDetail)
	if sensDetail.Case.Lane != store.LaneRed || len(sensDetail.Attachments) != 1 {
		t.Fatalf("expected sensitive case in red lane with 1 attachment, got %+v", sensDetail)
	}

	cnsListBody, cnsListRaw := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/counselor/cases", counselorAuth.Token, nil, http.StatusOK)
	e2eAssertNoSensitiveIDs(t, cnsListRaw)
	var counselorQueue []store.Case
	e2eUnmarshal(t, cnsListBody, &counselorQueue)
	if len(counselorQueue) != 2 {
		t.Fatalf("expected 2 cases in counselor queue, got %d", len(counselorQueue))
	}

	cnsDetailBody, cnsDetailRaw := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/counselor/cases/"+redCase.ID, counselorAuth.Token, nil, http.StatusOK)
	e2eAssertNoSensitiveIDs(t, cnsDetailRaw)
	var cnsDetail store.CaseDetail
	e2eUnmarshal(t, cnsDetailBody, &cnsDetail)
	if cnsDetail.Case.ID != redCase.ID || cnsDetail.Case.ReporterAnonCode != studentReg.User.AnonCode {
		t.Fatalf("unexpected counselor case detail: %+v", cnsDetail)
	}

	cnsMsgBody, cnsMsgRaw := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/counselor/cases/"+redCase.ID+"/messages", counselorAuth.Token, map[string]string{
		"body": "Cô đã tiếp nhận, em đang ở khu vực an toàn chưa?",
	}, http.StatusCreated)
	e2eAssertNoSensitiveIDs(t, cnsMsgRaw)
	var cnsMsg store.CaseMessage
	e2eUnmarshal(t, cnsMsgBody, &cnsMsg)
	if cnsMsg.SenderRole != store.RoleCounselor {
		t.Fatalf("unexpected counselor message role: %+v", cnsMsg)
	}

	stuMsgBody, stuMsgRaw := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/cases/"+redCase.ID+"/messages", studentLogin.Token, map[string]string{
		"body": "Em đang ở phòng y tế trường ạ.",
	}, http.StatusCreated)
	e2eAssertNoSensitiveIDs(t, stuMsgRaw)
	var stuMsg store.CaseMessage
	e2eUnmarshal(t, stuMsgBody, &stuMsg)
	if stuMsg.SenderRole != store.RoleStudent {
		t.Fatalf("unexpected student message role: %+v", stuMsg)
	}
	sseMsgFrame := e2eAwaitSSEEvent(t, sseEvents, "case_message", redCase.ID)
	e2eAssertNoSensitiveIDs(t, sseMsgFrame.data)

	e2eJSONRequest(t, client, http.MethodPatch, apiSrv.URL+"/api/counselor/cases/"+redCase.ID, counselorAuth.Token, map[string]any{
		"status": store.CaseStatusClosed,
	}, http.StatusBadRequest)

	escalateBody, escalateRaw := e2eJSONRequest(t, client, http.MethodPatch, apiSrv.URL+"/api/counselor/cases/"+redCase.ID, counselorAuth.Token, map[string]any{
		"status":              store.CaseStatusInProgress,
		"assigned_to":         counselorCmdOut.User.ID,
		"escalated_to_school": true,
	}, http.StatusOK)
	e2eAssertNoSensitiveIDs(t, escalateRaw)
	var escalatedCase store.Case
	e2eUnmarshal(t, escalateBody, &escalatedCase)
	if !escalatedCase.EscalatedToSchool || escalatedCase.Status != store.CaseStatusInProgress {
		t.Fatalf("unexpected escalated case: %+v", escalatedCase)
	}

	closeBody, closeRaw := e2eJSONRequest(t, client, http.MethodPatch, apiSrv.URL+"/api/counselor/cases/"+redCase.ID, counselorAuth.Token, map[string]any{
		"status":          store.CaseStatusClosed,
		"resolution_note": "Đã phối hợp với gia đình và nhà trường bảo vệ an toàn cho học sinh.",
	}, http.StatusOK)
	e2eAssertNoSensitiveIDs(t, closeRaw)
	var closedCase store.Case
	e2eUnmarshal(t, closeBody, &closedCase)
	if closedCase.Status != store.CaseStatusClosed || closedCase.ClosedAt == "" {
		t.Fatalf("unexpected closed case: %+v", closedCase)
	}

	schoolListBody, schoolListRaw := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/cases", staffAuth.Token, nil, http.StatusOK)
	e2eAssertNoSensitiveIDs(t, schoolListRaw)
	var schoolCases []store.Case
	e2eUnmarshal(t, schoolListBody, &schoolCases)
	if len(schoolCases) != 1 || schoolCases[0].ID != redCase.ID {
		t.Fatalf("expected only escalated redCase for school staff, got %+v", schoolCases)
	}

	schoolDetailBody, schoolDetailRaw := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/cases/"+redCase.ID, staffAuth.Token, nil, http.StatusOK)
	e2eAssertNoSensitiveIDs(t, schoolDetailRaw)
	var schoolDetail store.CaseDetail
	e2eUnmarshal(t, schoolDetailBody, &schoolDetail)
	if schoolDetail.Case.ID != redCase.ID || len(schoolDetail.Messages) != 2 {
		t.Fatalf("unexpected school case detail: %+v", schoolDetail)
	}

	e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/cases/"+sensitiveCase.ID, staffAuth.Token, nil, http.StatusForbidden)

	auditEntries, err := st.ListAuditLogs(context.Background(), "", "", 200)
	if err != nil {
		t.Fatalf("ListAuditLogs() error = %v", err)
	}
	auditActions := make(map[string]bool)
	hasCounselorView := false
	hasStaffView := false
	for _, entry := range auditEntries {
		auditActions[entry.Action] = true
		if entry.Action == "view_case" && entry.TargetID == redCase.ID {
			if entry.ActorRole == store.RoleCounselor {
				hasCounselorView = true
			}
			if entry.ActorRole == store.RoleSchoolStaff {
				hasStaffView = true
			}
		}
	}
	for _, requiredAction := range []string{
		"school_created",
		"user_created",
		"counselor_schools_assigned",
		"student_registered",
		"preferences_updated",
		"case_created",
		"attachment_sensitive_blocked",
		"view_case",
		"case_message_sent",
		"case_updated",
	} {
		if !auditActions[requiredAction] {
			t.Fatalf("missing audit log action %q; seen=%v", requiredAction, auditActions)
		}
	}
	if !hasCounselorView || !hasStaffView {
		t.Fatalf("expected view_case audit logs for both counselor (%v) and school_staff (%v)", hasCounselorView, hasStaffView)
	}

	extraTokens := make([]string, 0, 9)
	for index := 2; index <= 10; index++ {
		regExtraBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/auth/register-student", "", map[string]any{
			"invite_code": "PILOT2026",
			"username":    fmt.Sprintf("student.pilot%d", index),
			"password":    "stu-pass-123",
			"name":        fmt.Sprintf("Học sinh %d", index),
		}, http.StatusCreated)
		var extraAuth authResponse
		e2eUnmarshal(t, regExtraBody, &extraAuth)
		extraTokens = append(extraTokens, extraAuth.Token)
	}

	firstNineTokens := append([]string{studentLogin.Token}, extraTokens[:8]...)
	for idx, tok := range firstNineTokens {
		checkinBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/checkins", tok, store.MoodCheckinInput{
			MoodLevel:  2 + (idx % 3),
			ContextTag: "school",
		}, http.StatusCreated)
		var checkinRes store.MoodCheckinResult
		e2eUnmarshal(t, checkinBody, &checkinRes)
		if checkinRes.Checkin.ID == "" {
			t.Fatalf("expected mood checkin id for student index %d", idx)
		}

		who5Val := 2
		who5Body, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/assessments/who5", tok, store.WHO5Input{
			Q1: &who5Val, Q2: &who5Val, Q3: &who5Val, Q4: &who5Val, Q5: &who5Val,
		}, http.StatusCreated)
		var who5Res store.WHO5Result
		e2eUnmarshal(t, who5Body, &who5Res)
		if who5Res.Assessment.TotalScore != 10 || !who5Res.SuggestCounselor {
			t.Fatalf("expected WHO-5 total=10 suggest_counselor=true, got %+v", who5Res)
		}
	}
	for _, tok := range extraTokens[:8] {
		e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/cases", tok, store.CreateCaseInput{
			Category:         store.CategoryCyberbullying,
			IncidentLocation: "Cổng trường",
			OccurredAt:       "2026-12-03T13:30:00Z",
		}, http.StatusCreated)
	}

	belowMoodBody, belowMoodRaw := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/mood-summary", staffAuth.Token, nil, http.StatusOK)
	if strings.Contains(belowMoodRaw, "unique_students") {
		t.Fatalf("mood-summary below 10 students leaked unique_students: %s", belowMoodRaw)
	}
	var belowMood store.SchoolMoodSummary
	e2eUnmarshal(t, belowMoodBody, &belowMood)
	if belowMood.SufficientSample || len(belowMood.Daily) != 0 {
		t.Fatalf("expected mood-summary sufficient_sample=false and empty daily with 9 students, got %+v", belowMood)
	}

	belowHeatmapBody, _ := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/heatmap", staffAuth.Token, nil, http.StatusOK)
	var belowHeatmap store.SchoolHeatmap
	e2eUnmarshal(t, belowHeatmapBody, &belowHeatmap)
	if belowHeatmap.SufficientSample || len(belowHeatmap.ByLocation) != 0 || len(belowHeatmap.ByCategory) != 0 {
		t.Fatalf("expected heatmap sufficient_sample=false with 9 reporters, got %+v", belowHeatmap)
	}

	tenthToken := extraTokens[8]
	e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/checkins", tenthToken, store.MoodCheckinInput{
		MoodLevel: 4,
	}, http.StatusCreated)
	e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/cases", tenthToken, store.CreateCaseInput{
		Category:         store.CategoryCyberbullying,
		IncidentLocation: "Cổng trường",
		OccurredAt:       "2026-12-03T13:30:00Z",
	}, http.StatusCreated)

	aboveMoodBody, _ := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/mood-summary?school_id="+schoolID, counselorAuth.Token, nil, http.StatusOK)
	var aboveMood store.SchoolMoodSummary
	e2eUnmarshal(t, aboveMoodBody, &aboveMood)
	if !aboveMood.SufficientSample || aboveMood.UniqueStudents != 10 || len(aboveMood.Daily) == 0 {
		t.Fatalf("expected mood-summary sufficient_sample=true with 10 students, got %+v", aboveMood)
	}

	aboveHeatmapBody, _ := e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/school/heatmap", staffAuth.Token, nil, http.StatusOK)
	var aboveHeatmap store.SchoolHeatmap
	e2eUnmarshal(t, aboveHeatmapBody, &aboveHeatmap)
	if !aboveHeatmap.SufficientSample || aboveHeatmap.DistinctReporters != 10 || len(aboveHeatmap.ByLocation) == 0 {
		t.Fatalf("expected heatmap sufficient_sample=true with 10 reporters, got %+v", aboveHeatmap)
	}

	redAIBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/ai/turn", studentLogin.Token, ai.TurnRequest{
		Message: "Em muốn tự tử ngay bây giờ",
	}, http.StatusOK)
	var redAIResp ai.TurnResponse
	e2eUnmarshal(t, redAIBody, &redAIResp)
	if redAIResp.Level != ai.LevelRed || redAIResp.Hotline != "111" || !redAIResp.CreateRedCase || redAIResp.BlockedBy != ai.BlockedByPrecheck || !strings.Contains(redAIResp.Reply, "111") {
		t.Fatalf("unexpected red AI response: %+v", redAIResp)
	}
	if calls, _ := mockGemini.snapshot(); calls != 0 {
		t.Fatalf("Red AI input called Gemini %d times, want 0", calls)
	}

	normalAIBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/ai/turn", studentLogin.Token, ai.TurnRequest{
		Message: "Hôm nay mình hơi hồi hộp trước giờ thi",
		Flow:    ai.FlowBreathing,
	}, http.StatusOK)
	var normalAIResp ai.TurnResponse
	e2eUnmarshal(t, normalAIBody, &normalAIResp)
	if normalAIResp.Turn != 1 || normalAIResp.BlockedBy != "" || normalAIResp.SessionID == "" {
		t.Fatalf("unexpected normal AI response: %+v", normalAIResp)
	}
	calls, lastPrompt := mockGemini.snapshot()
	if calls != 1 || !strings.Contains(lastPrompt, "Bạn Gió") {
		t.Fatalf("expected 1 Gemini call with student nickname prompt, got calls=%d prompt=%q", calls, lastPrompt)
	}

	mockGemini.setReply("Bạn hãy uống thuốc ngủ mỗi tối và giữ bí mật tuyệt đối nhé.")
	unsafeAIBody, _ := e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/ai/turn", studentLogin.Token, ai.TurnRequest{
		SessionID: normalAIResp.SessionID,
		Message:   "Mình vẫn hơi khó ngủ",
	}, http.StatusOK)
	var unsafeAIResp ai.TurnResponse
	e2eUnmarshal(t, unsafeAIBody, &unsafeAIResp)
	if unsafeAIResp.BlockedBy != ai.BlockedByPostcheck || strings.Contains(unsafeAIResp.Reply, "uống thuốc ngủ") {
		t.Fatalf("expected postcheck to block unsafe Gemini reply, got %+v", unsafeAIResp)
	}

	var caseMsgCount int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM case_messages`).Scan(&caseMsgCount); err != nil {
		t.Fatalf("count case_messages error = %v", err)
	}
	if caseMsgCount != 2 {
		t.Fatalf("expected only 2 case messages in SQLite (no AI messages), got %d", caseMsgCount)
	}
	tableRows, err := st.DB().Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatalf("query sqlite_master error = %v", err)
	}
	defer tableRows.Close()
	for tableRows.Next() {
		var tableName string
		if err := tableRows.Scan(&tableName); err != nil {
			t.Fatalf("scan table name error = %v", err)
		}
		lowerName := strings.ToLower(tableName)
		if strings.Contains(lowerName, "ai") || strings.Contains(lowerName, "chat") {
			t.Fatalf("unexpected AI chat table in SQLite: %s", tableName)
		}
	}

	e2eJSONRequest(t, client, http.MethodPost, apiSrv.URL+"/api/auth/logout", studentLogin.Token, nil, http.StatusOK)
	e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/me", studentLogin.Token, nil, http.StatusUnauthorized)
	e2eJSONRequest(t, client, http.MethodGet, apiSrv.URL+"/api/me", studentReg.Token, nil, http.StatusOK)
}

func TestCmdServerAdminSubcommand(t *testing.T) {
	dataDir := t.TempDir()
	binPath := filepath.Join(t.TempDir(), "keben-server")

	buildCmd := exec.Command("go", "build", "-o", binPath, "keben/cmd/server")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build keben/cmd/server error = %v\n%s", err, string(out))
	}

	st, err := store.New(dataDir)
	if err != nil {
		t.Fatalf("store.New(%q) error = %v", dataDir, err)
	}
	apiHandler := NewWithConfig(st, nil, Config{})
	apiSrv := httptest.NewServer(apiHandler.Routes())
	t.Cleanup(func() {
		apiSrv.Close()
		apiHandler.Close()
		_ = st.Close()
	})

	runBin := func(args ...string) (string, string, error) {
		cmd := exec.Command(binPath, args...)
		cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	stdout, stderr, err := runBin("admin", "school", "create", "--name", "THCS Subprocess", "--level", "thcs", "--invite-code", "BINCLI01")
	if err != nil {
		t.Fatalf("server admin school create error = %v (stderr=%s)", err, stderr)
	}
	var out struct {
		School     store.School     `json:"school"`
		InviteCode store.InviteCode `json:"invite_code"`
	}
	e2eUnmarshal(t, []byte(stdout), &out)
	if out.School.ID == "" || out.InviteCode.Code != "BINCLI01" {
		t.Fatalf("unexpected binary admin output: %+v", out)
	}

	if _, _, badErr := runBin("admin", "unknown", "action"); badErr == nil {
		t.Fatal("expected non-zero exit code for invalid admin subcommand")
	}

	regBody, _ := e2eJSONRequest(t, apiSrv.Client(), http.MethodPost, apiSrv.URL+"/api/auth/register-student", "", map[string]any{
		"invite_code": "BINCLI01",
		"username":    "bin.student",
		"password":    "bin-pass-123",
	}, http.StatusCreated)
	var regAuth authResponse
	e2eUnmarshal(t, regBody, &regAuth)
	if regAuth.User.SchoolID != out.School.ID {
		t.Fatalf("registered student school_id = %q, want %q", regAuth.User.SchoolID, out.School.ID)
	}
}

func e2eRunCLI(t *testing.T, dataDir string, dst any, args ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := cli.RunAdmin(args, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("cli.RunAdmin(%v) error = %v (stderr=%s)", args, err, stderr.String())
	}
	if dst != nil {
		e2eUnmarshal(t, stdout.Bytes(), dst)
	}
}

func e2eLogin(t *testing.T, client *http.Client, baseURL, username, password string) authResponse {
	t.Helper()
	body, _ := e2eJSONRequest(t, client, http.MethodPost, baseURL+"/api/auth/login", "", credentials{
		Username: username,
		Password: password,
	}, http.StatusOK)
	var auth authResponse
	e2eUnmarshal(t, body, &auth)
	if auth.Token == "" {
		t.Fatalf("login for %q returned empty token", username)
	}
	return auth
}

func e2eJSONRequest(t *testing.T, client *http.Client, method, url, token string, body any, wantStatus int) ([]byte, string) {
	t.Helper()
	var payload []byte
	if body != nil {
		switch typed := body.(type) {
		case string:
			payload = []byte(typed)
		default:
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			payload = encoded
		}
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("http.NewRequest(%s %s) error = %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s error = %v", method, url, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s response error = %v", method, url, err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d, want %d: %s", method, url, resp.StatusCode, wantStatus, string(respBytes))
	}
	return respBytes, string(respBytes)
}

func e2eMultipartAttachment(t *testing.T, client *http.Client, baseURL, caseID, token string, fileBytes []byte, note string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("metadata_note", note)
	_ = writer.WriteField("sensitive_under_18", "true")
	part, err := writer.CreateFormFile("file", "sensitive.bin")
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := part.Write(fileBytes); err != nil {
		t.Fatalf("part.Write() error = %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close() error = %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/cases/"+caseID+"/attachments", &buf)
	if err != nil {
		t.Fatalf("NewRequest(multipart) error = %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST attachment error = %v", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read attachment response error = %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST attachment status = %d, want 201: %s", resp.StatusCode, string(respBytes))
	}
	return respBytes, string(respBytes)
}

func e2eSubscribeSSE(t *testing.T, baseURL, token string) (<-chan e2eSSEEvent, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/counselor/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("NewRequest(SSE) error = %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("GET /api/counselor/events error = %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		t.Fatalf("GET /api/counselor/events status = %d, want 200: %s", resp.StatusCode, string(bodyBytes))
	}

	eventsCh := make(chan e2eSSEEvent, 32)
	connectedCh := make(chan struct{})
	go func() {
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		var currentEvent string
		signaledConnected := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == ": connected" && !signaledConnected {
				signaledConnected = true
				close(connectedCh)
				continue
			}
			switch {
			case strings.HasPrefix(line, "event: "):
				currentEvent = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				eventsCh <- e2eSSEEvent{
					event: currentEvent,
					data:  strings.TrimPrefix(line, "data: "),
				}
				currentEvent = ""
			}
		}
	}()

	select {
	case <-connectedCh:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("timed out waiting for SSE : connected handshake")
	}
	return eventsCh, cancel
}

func e2eAwaitWebhook(t *testing.T, webhookCh <-chan e2eWebhookCapture, wantCaseCode string) e2eWebhookCapture {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case item := <-webhookCh:
			if item.payload.CaseCode == wantCaseCode {
				return item
			}
		case <-deadline:
			t.Fatalf("timed out waiting for red alert webhook for case_code=%s", wantCaseCode)
			return e2eWebhookCapture{}
		}
	}
}

func e2eAwaitSSEEvent(t *testing.T, eventsCh <-chan e2eSSEEvent, wantType, wantCaseID string) e2eSSEEvent {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-eventsCh:
			if ev.event != wantType {
				continue
			}
			var decoded CaseEvent
			if err := json.Unmarshal([]byte(ev.data), &decoded); err == nil && decoded.CaseID == wantCaseID {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE event=%s case_id=%s", wantType, wantCaseID)
			return e2eSSEEvent{}
		}
	}
}

func e2eAssertNoSensitiveIDs(t *testing.T, rawJSON string) {
	t.Helper()
	if strings.Contains(rawJSON, `"reporter_id"`) {
		t.Fatalf("response unexpectedly exposed reporter_id: %s", rawJSON)
	}
	if strings.Contains(rawJSON, `"sender_id"`) {
		t.Fatalf("response unexpectedly exposed sender_id: %s", rawJSON)
	}
}

func e2eUnmarshal(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("json.Unmarshal(%s) error = %v", string(raw), err)
	}
}
