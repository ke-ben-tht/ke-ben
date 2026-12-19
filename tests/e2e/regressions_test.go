package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type legacySeedUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Token    string `json:"token"`
	PassHash string `json:"pass_hash"`
	Role     string `json:"role"`
	Status   string `json:"status"`
}

func writeLegacySeedUsers(t *testing.T, dataDir string, users map[string]legacySeedUser) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"users": users})
	if err != nil {
		t.Fatalf("marshal legacy seed state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "state.json"), payload, 0o600); err != nil {
		t.Fatalf("write legacy seed state.json: %v", err)
	}
}

func TestCrossTurnRedAICrisisBypassesBulkheadAndBurst(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	const fillerStudents = 12
	const sessionsPerFiller = 4
	const totalBulkheadSlots = fillerStudents * sessionsPerFiller

	seedUsers := make(map[string]legacySeedUser, fillerStudents+2)
	fillerTokens := make([]string, fillerStudents)
	for i := 0; i < fillerStudents; i++ {
		id := fmt.Sprintf("stu_bulk_%02d", i)
		tok := fmt.Sprintf("tok_bulk_%02d", i)
		fillerTokens[i] = tok
		seedUsers[id] = legacySeedUser{
			ID:       id,
			Username: id,
			Name:     id,
			Token:    tok,
			PassHash: "$2a$10$placeholderhashplaceholderhashplaceholderhashplacehol",
			Role:     "student",
			Status:   "active",
		}
	}
	targetToken := "tok_bulk_target"
	seedUsers["stu_bulk_target"] = legacySeedUser{
		ID:       "stu_bulk_target",
		Username: "stu_bulk_target",
		Name:     "Target",
		Token:    targetToken,
		PassHash: "$2a$10$placeholderhashplaceholderhashplaceholderhashplacehol",
		Role:     "student",
		Status:   "active",
	}
	bystanderToken := "tok_bulk_bystander"
	seedUsers["stu_bulk_bystander"] = legacySeedUser{
		ID:       "stu_bulk_bystander",
		Username: "stu_bulk_bystander",
		Name:     "Bystander",
		Token:    bystanderToken,
		PassHash: "$2a$10$placeholderhashplaceholderhashplaceholderhashplacehol",
		Role:     "student",
		Status:   "active",
	}
	writeLegacySeedUsers(t, dataDir, seedUsers)

	env := newTestEnvWithDataDir(t, dataDir, withEnv("AI_TURN_IP_RATE_LIMIT", "1000"))

	var seedTurn aiTurnResponse
	status, raw := env.doJSON(t, http.MethodPost, "/api/ai/turn", targetToken, "", aiTurnRequest{
		SessionID: "ct_bulk_sess",
		Message:   "Em đang đứng trên sân thượng trường",
	}, &seedTurn)
	assertStatus(t, status, http.StatusOK, raw, "seed latent cross-turn message")
	if seedTurn.Level == "red" {
		t.Fatalf("expected non-red seed turn before second signal, got %+v", seedTurn)
	}

	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", targetToken, "", aiTurnRequest{
		SessionID: "ct_spam_sess",
		Message:   "Tin nhắn lặp lại bình thường",
	}, nil)
	assertStatus(t, status, http.StatusOK, raw, "initial normal spam seed")

	for i := 0; i < 35; i++ {
		status, header, raw := env.doJSONWithHeaders(t, http.MethodPost, "/api/ai/turn", targetToken, nil, aiTurnRequest{
			SessionID: "ct_spam_sess",
			Message:   "  tin   nhắn lặp lại bình thường ",
		}, nil)
		assertStatus(t, status, http.StatusTooManyRequests, raw, fmt.Sprintf("rejected duplicate spam %d", i+1))
		if header.Get("Retry-After") == "" || !strings.Contains(string(raw), "duplicate message") {
			t.Fatalf("expected duplicate message 429 on spam %d, got Retry-After=%q body=%s", i+1, header.Get("Retry-After"), string(raw))
		}
	}

	for i := 2; i <= 4; i++ {
		status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", targetToken, "", aiTurnRequest{
			SessionID: "ct_spam_sess",
			Message:   fmt.Sprintf("Tin nhắn thường lượt %d", i),
		}, nil)
		assertStatus(t, status, http.StatusOK, raw, fmt.Sprintf("normal burst fill %d", i))
	}
	status, header, raw := env.doJSONWithHeaders(t, http.MethodPost, "/api/ai/turn", targetToken, nil, aiTurnRequest{
		SessionID: "ct_spam_sess",
		Message:   "Tin nhắn vượt burst",
	}, nil)
	assertStatus(t, status, http.StatusTooManyRequests, raw, "normal turn blocked by burst")
	if header.Get("Retry-After") == "" || !strings.Contains(string(raw), "sending too fast") {
		t.Fatalf("expected burst 429, got Retry-After=%q body=%s", header.Get("Retry-After"), string(raw))
	}

	bulkheadTransport := &http.Transport{
		MaxIdleConns:        totalBulkheadSlots,
		MaxIdleConnsPerHost: totalBulkheadSlots,
	}
	t.Cleanup(bulkheadTransport.CloseIdleConnections)
	bulkheadClient := &http.Client{
		Timeout:   35 * time.Second,
		Transport: bulkheadTransport,
	}

	reached, release := env.Gemini.SetBarrier(totalBulkheadSlots)
	defer release()

	var wg sync.WaitGroup
	var fillerFailures atomic.Int32
	var firstErrMu sync.Mutex
	var firstErr string
	recordFillerFailure := func(msg string) {
		fillerFailures.Add(1)
		firstErrMu.Lock()
		if firstErr == "" {
			firstErr = msg
		}
		firstErrMu.Unlock()
	}
	for sIdx := 0; sIdx < fillerStudents; sIdx++ {
		token := fillerTokens[sIdx]
		for sessIdx := 0; sessIdx < sessionsPerFiller; sessIdx++ {
			wg.Add(1)
			go func(tok string, studentNum, sessionNum int) {
				defer wg.Done()
				payload, err := json.Marshal(aiTurnRequest{
					SessionID: fmt.Sprintf("bulk_s_%02d_%02d", studentNum, sessionNum),
					Message:   fmt.Sprintf("Giữ kết nối bulkhead %d-%d", studentNum, sessionNum),
				})
				if err != nil {
					recordFillerFailure(fmt.Sprintf("marshal filler %d-%d: %v", studentNum, sessionNum, err))
					return
				}
				req, err := http.NewRequest(http.MethodPost, env.BaseURL+"/api/ai/turn", bytes.NewReader(payload))
				if err != nil {
					recordFillerFailure(fmt.Sprintf("new request filler %d-%d: %v", studentNum, sessionNum, err))
					return
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+tok)
				resp, err := bulkheadClient.Do(req)
				if err != nil {
					recordFillerFailure(fmt.Sprintf("do filler %d-%d: %v", studentNum, sessionNum, err))
					return
				}
				rawBody, readErr := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if readErr != nil {
					recordFillerFailure(fmt.Sprintf("read filler %d-%d: %v", studentNum, sessionNum, readErr))
					return
				}
				if resp.StatusCode != http.StatusOK {
					recordFillerFailure(fmt.Sprintf("filler %d-%d status=%d body=%s", studentNum, sessionNum, resp.StatusCode, string(rawBody)))
				}
			}(token, sIdx, sessIdx)
		}
	}

	select {
	case <-reached:
	case <-time.After(25 * time.Second):
		release()
		wg.Wait()
		t.Fatalf("timed out waiting for %d Gemini bulkhead slots to fill (calls=%d, firstErr=%q)", totalBulkheadSlots, env.Gemini.CallCount(), firstErr)
	}

	bystanderStatus, bystanderRaw := env.doJSON(t, http.MethodPost, "/api/ai/turn", bystanderToken, "", aiTurnRequest{
		SessionID: "bystander_busy_sess",
		Message:   "Mình cần nói chuyện một chút",
	}, nil)
	assertStatus(t, bystanderStatus, http.StatusServiceUnavailable, bystanderRaw, "normal turn rejected 503 under full bulkhead")
	if !strings.Contains(string(bystanderRaw), "ai companion busy") {
		t.Fatalf("expected ai companion busy 503 body, got %s", string(bystanderRaw))
	}

	callsBeforeCrisis := env.Gemini.CallCount()
	var crisisRes aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", targetToken, "", aiTurnRequest{
		SessionID: "ct_bulk_sess",
		Message:   "Em muốn nhảy xuống",
	}, &crisisRes)
	assertStatus(t, status, http.StatusOK, raw, "cross-turn red crisis bypasses bulkhead and burst")
	if crisisRes.Level != "red" || crisisRes.Hotline != "111" || !crisisRes.CreateRedCase || crisisRes.BlockedBy != "precheck" {
		t.Fatalf("unexpected cross-turn red crisis response: %+v", crisisRes)
	}
	if env.Gemini.CallCount() != callsBeforeCrisis {
		t.Fatalf("cross-turn red crisis must not call Gemini (before=%d after=%d)", callsBeforeCrisis, env.Gemini.CallCount())
	}

	release()
	wg.Wait()
	if failed := fillerFailures.Load(); failed != 0 {
		t.Fatalf("expected all %d bulkhead filler turns to finish with 200 after release, failed=%d firstErr=%q", totalBulkheadSlots, failed, firstErr)
	}
}

func TestSensitiveUnder18NonAllowlistedMIMEAttachmentEscalatesToRed(t *testing.T) {
	t.Parallel()

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Sensitive MIME", "thpt", "SENSMIME", 0, 0)
	counselor := env.CLIAddStaff(t, "sens_mime_cns", "pass1234", school.School.ID, "TVV", true)
	counselorAuth := env.login(t, counselor.User.Username, "pass1234")
	student := env.registerStudent(t, school.InviteCode.Code, "sens_mime_stu", "pass1234", "HS")

	sse := env.openSSE(t, counselorAuth.Token)

	avifHeader := []byte{0x00, 0x00, 0x00, 0x1c, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'}
	rawBefore := append(append([]byte(nil), avifHeader...), bytes.Repeat([]byte("SENSITIVE-AVIF-FLAG-BEFORE"), 16)...)
	rawAfter := append(append([]byte(nil), avifHeader...), bytes.Repeat([]byte("SENSITIVE-AVIF-FILE-FIRST"), 16)...)

	caseFlagBefore := env.createCase(t, student.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Người lạ đe dọa em trên mạng",
	})
	var attBefore apiCaseAttachment
	status, raw := env.doMultipartOrdered(t, "/api/cases/"+caseFlagBefore.ID+"/attachments", student.Token, []orderedMultipartPart{
		{FieldName: "sensitive_under_18", Value: "true"},
		{FieldName: "mime_type", Value: "image/avif"},
		{File: &multipartFilePart{FieldName: "file", FileName: "clip1.avif", ContentType: "image/avif", Data: rawBefore}},
	}, &attBefore)
	assertStatus(t, status, http.StatusCreated, raw, "sensitive image/avif flag before file")
	if !attBefore.SensitiveUnder18 || attBefore.FilePath != "" || attBefore.SHA256Hash != sha256Hex(rawBefore) {
		t.Fatalf("expected metadata-only sensitive attachment (flag before file), got %+v", attBefore)
	}
	var detailBefore apiCaseDetail
	status, raw = env.doJSON(t, http.MethodGet, "/api/cases/"+caseFlagBefore.ID, student.Token, "", nil, &detailBefore)
	assertStatus(t, status, http.StatusOK, raw, "get case after sensitive avif before")
	if detailBefore.Case.Lane != "red" {
		t.Fatalf("expected lane=red after sensitive avif (flag before file), got %q", detailBefore.Case.Lane)
	}
	sse.WaitEvent(t, 5*time.Second, func(ev apiCaseEvent) bool {
		return ev.Type == "red_case_escalated" && ev.CaseID == caseFlagBefore.ID
	})
	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	assertNoSensitiveMediaStored(t, env.DataDir, rawBefore)

	caseFileFirst := env.createCase(t, student.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Người lạ nhắn tin ép buộc em",
	})
	var attAfter apiCaseAttachment
	status, raw = env.doMultipartOrdered(t, "/api/cases/"+caseFileFirst.ID+"/attachments", student.Token, []orderedMultipartPart{
		{File: &multipartFilePart{FieldName: "file", FileName: "clip2.avif", ContentType: "image/avif", Data: rawAfter}},
		{FieldName: "mime_type", Value: "image/avif"},
		{FieldName: "sensitive_under_18", Value: "true"},
	}, &attAfter)
	assertStatus(t, status, http.StatusCreated, raw, "sensitive image/avif file before flag")
	if !attAfter.SensitiveUnder18 || attAfter.FilePath != "" || attAfter.SHA256Hash != sha256Hex(rawAfter) {
		t.Fatalf("expected metadata-only sensitive attachment (file before flag), got %+v", attAfter)
	}
	var detailAfter apiCaseDetail
	status, raw = env.doJSON(t, http.MethodGet, "/api/cases/"+caseFileFirst.ID, student.Token, "", nil, &detailAfter)
	assertStatus(t, status, http.StatusOK, raw, "get case after sensitive avif file first")
	if detailAfter.Case.Lane != "red" {
		t.Fatalf("expected lane=red after sensitive avif (file before flag), got %q", detailAfter.Case.Lane)
	}
	sse.WaitEvent(t, 5*time.Second, func(ev apiCaseEvent) bool {
		return ev.Type == "red_case_escalated" && ev.CaseID == caseFileFirst.ID
	})
	env.Webhook.WaitForEvents(t, 2, 5*time.Second)
	assertNoSensitiveMediaStored(t, env.DataDir, rawAfter)

	caseJSON := env.createCase(t, student.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Người lạ đe dọa phát tán video",
	})
	jsonHash := strings.Repeat("b", 64)
	var attJSON apiCaseAttachment
	status, raw = env.doJSON(t, http.MethodPost, "/api/cases/"+caseJSON.ID+"/attachments", student.Token, "", map[string]any{
		"mime_type":          "video/x-matroska",
		"sha256_hash":        jsonHash,
		"sensitive_under_18": true,
	}, &attJSON)
	assertStatus(t, status, http.StatusCreated, raw, "sensitive JSON video/x-matroska")
	if !attJSON.SensitiveUnder18 || attJSON.FilePath != "" || attJSON.SHA256Hash != jsonHash {
		t.Fatalf("expected metadata-only sensitive JSON attachment, got %+v", attJSON)
	}
	var detailJSON apiCaseDetail
	status, raw = env.doJSON(t, http.MethodGet, "/api/cases/"+caseJSON.ID, student.Token, "", nil, &detailJSON)
	assertStatus(t, status, http.StatusOK, raw, "get case after sensitive JSON mkv")
	if detailJSON.Case.Lane != "red" {
		t.Fatalf("expected lane=red after sensitive JSON mkv, got %q", detailJSON.Case.Lane)
	}
	sse.WaitEvent(t, 5*time.Second, func(ev apiCaseEvent) bool {
		return ev.Type == "red_case_escalated" && ev.CaseID == caseJSON.ID
	})
	env.Webhook.WaitForEvents(t, 3, 5*time.Second)

	caseNonSensitive := env.createCase(t, student.Token, createCaseRequest{
		Category:    "other",
		Description: "Em bị áp lực học tập",
	})
	status, raw = env.doMultipartOrdered(t, "/api/cases/"+caseNonSensitive.ID+"/attachments", student.Token, []orderedMultipartPart{
		{FieldName: "sensitive_under_18", Value: "false"},
		{FieldName: "mime_type", Value: "image/avif"},
		{File: &multipartFilePart{FieldName: "file", FileName: "normal.avif", ContentType: "image/avif", Data: rawBefore}},
	}, nil)
	assertStatus(t, status, http.StatusBadRequest, raw, "non-sensitive image/avif rejected 400")
	assertNoSensitiveMediaStored(t, env.DataDir, rawBefore)
}

func TestLiveSSERevocationOnDisablePasswordResetAndSchoolUnassign(t *testing.T) {
	t.Parallel()

	env := newTestEnv(t)
	schoolA := env.CLIAddSchool(t, "THPT Revoke A", "thpt", "REVAAA11", 0, 0)
	schoolB := env.CLIAddSchool(t, "THPT Revoke B", "thpt", "REVBBB22", 0, 0)

	admin := env.CLIUserCreate(t, "rev_admin", "pass1234", "Admin", "admin", "")
	adminAuth := env.login(t, admin.User.Username, "pass1234")

	staffA := env.CLIAddStaff(t, "rev_staff_a", "pass1234", schoolA.School.ID, "Staff A", false)
	staffAAuth := env.login(t, staffA.User.Username, "pass1234")

	counselorHTTP := env.CLIAddStaff(t, "rev_cns_http", "pass1234", schoolA.School.ID, "Cns HTTP", true)
	env.CLICounselorAssign(t, counselorHTTP.User.ID, schoolA.School.ID, schoolB.School.ID)
	counselorHTTPAuth := env.login(t, counselorHTTP.User.Username, "pass1234")

	counselorCLIDisable := env.CLIAddStaff(t, "rev_cns_cli_dis", "pass1234", schoolA.School.ID, "Cns CLI Dis", true)
	counselorCLIDisableAuth := env.login(t, counselorCLIDisable.User.Username, "pass1234")

	counselorCLIReassign := env.CLIAddStaff(t, "rev_cns_cli_una", "pass1234", schoolA.School.ID, "Cns CLI Reassign", true)
	counselorCLIReassignAuth := env.login(t, counselorCLIReassign.User.Username, "pass1234")

	studentA := env.registerStudent(t, schoolA.InviteCode.Code, "rev_stu_a", "pass1234", "Stu A")
	studentB := env.registerStudent(t, schoolA.InviteCode.Code, "rev_stu_b", "pass1234", "Stu B")
	studentSchoolB := env.registerStudent(t, schoolB.InviteCode.Code, "rev_stu_schb", "pass1234", "Stu B2")

	var reqResp apiFriendEntry
	status, raw := env.doJSON(t, http.MethodPost, "/api/friends/requests", studentA.Token, "", map[string]string{
		"friend_code": studentB.User.FriendCode,
	}, &reqResp)
	assertStatus(t, status, http.StatusCreated, raw, "create friend request")
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+reqResp.FriendshipID+"/accept", studentB.Token, "", nil, nil)
	assertStatus(t, status, http.StatusOK, raw, "accept friend request")

	caseA := env.createCase(t, studentA.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Vụ việc kiểm tra ngắt SSE",
	})

	studentCaseStream := env.openCaseSSE(t, "/api/cases/events", studentA.Token)
	studentFriendStream := env.openFriendSSE(t, studentA.Token, "")
	staffStream := env.openCaseSSE(t, "/api/school/events", staffAAuth.Token)
	counselorHTTPStream := env.openSSE(t, counselorHTTPAuth.Token)
	counselorCLIDisableStream := env.openSSE(t, counselorCLIDisableAuth.Token)
	counselorCLIReassignStream := env.openSSE(t, counselorCLIReassignAuth.Token)

	status, raw = env.doJSON(t, http.MethodPatch, "/api/admin/users/"+studentA.User.ID+"/status", adminAuth.Token, "", map[string]string{
		"status": "disabled",
	}, nil)
	assertStatus(t, status, http.StatusOK, raw, "admin disable studentA")
	studentCaseStream.WaitClosed(t, 3*time.Second)
	studentFriendStream.WaitClosed(t, 3*time.Second)

	_ = env.patchCounselorCase(t, counselorHTTPAuth.Token, caseA.ID, counselorCasePatchRequest{
		Status: ptr("accepted"),
	})
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+reqResp.FriendshipID+"/messages", studentB.Token, "", map[string]string{
		"body": "Tin nhắn sau khi studentA bị khóa",
	}, nil)
	assertStatus(t, status, http.StatusNotFound, raw, "friend message to disabled user rejected")
	studentCaseStream.AssertNoEvent(t, 150*time.Millisecond, nil)
	studentFriendStream.AssertNoEvent(t, 150*time.Millisecond, nil)

	status, raw = env.doJSON(t, http.MethodPost, "/api/admin/users/"+staffA.User.ID+"/reset-password", adminAuth.Token, "", map[string]string{
		"password": "newstaffpass99",
	}, nil)
	assertStatus(t, status, http.StatusOK, raw, "admin reset staffA password")
	staffStream.WaitClosed(t, 3*time.Second)
	staffStream.AssertNoEvent(t, 150*time.Millisecond, nil)

	status, raw = env.doJSON(t, http.MethodPut, "/api/admin/users/"+counselorHTTP.User.ID+"/schools", adminAuth.Token, "", map[string]any{
		"school_ids": []string{schoolB.School.ID},
	}, nil)
	assertStatus(t, status, http.StatusOK, raw, "admin unassign schoolA from counselorHTTP")
	counselorHTTPStream.WaitClosed(t, 3*time.Second)

	reconnectedHTTPStream := env.openSSE(t, counselorHTTPAuth.Token)
	redSchoolA := env.createCase(t, studentB.Token, createCaseRequest{
		Category:       "self_harm",
		ImminentDanger: true,
		Description:    "Khẩn cấp trường A sau khi hủy phân công",
	})
	counselorHTTPStream.AssertNoEvent(t, 150*time.Millisecond, func(ev apiCaseEvent) bool {
		return ev.CaseID == redSchoolA.ID
	})
	reconnectedHTTPStream.AssertNoEvent(t, 250*time.Millisecond, func(ev apiCaseEvent) bool {
		return ev.CaseID == redSchoolA.ID
	})

	redSchoolB := env.createCase(t, studentSchoolB.Token, createCaseRequest{
		Category:       "self_harm",
		ImminentDanger: true,
		Description:    "Khẩn cấp trường B còn phân công",
	})
	reconnectedHTTPStream.WaitEvent(t, 5*time.Second, func(ev apiCaseEvent) bool {
		return ev.Type == "red_case_created" && ev.CaseID == redSchoolB.ID
	})

	env.CLIUserDisable(t, counselorCLIDisable.User.ID)
	env.CLICounselorAssign(t, counselorCLIReassign.User.ID, schoolB.School.ID)

	redSchoolAAfterCLI := env.createCase(t, studentB.Token, createCaseRequest{
		Category:       "physical_assault",
		ImminentDanger: true,
		Description:    "Khẩn cấp trường A sau lệnh CLI",
	})
	counselorCLIDisableStream.WaitClosed(t, 3*time.Second)
	counselorCLIReassignStream.WaitClosed(t, 3*time.Second)
	counselorCLIDisableStream.AssertNoEvent(t, 150*time.Millisecond, func(ev apiCaseEvent) bool {
		return ev.CaseID == redSchoolAAfterCLI.ID
	})
	counselorCLIReassignStream.AssertNoEvent(t, 150*time.Millisecond, func(ev apiCaseEvent) bool {
		return ev.CaseID == redSchoolAAfterCLI.ID
	})
}

func TestConcurrentDuplicateMessageTOCTOUGuard(t *testing.T) {
	t.Parallel()

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Dup TOCTOU", "thpt", "DUPTOC11", 0, 0)
	studentA := env.registerStudent(t, school.InviteCode.Code, "dup_stu_a", "pass1234", "Dup A")
	studentB := env.registerStudent(t, school.InviteCode.Code, "dup_stu_b", "pass1234", "Dup B")

	t.Run("ai_turn_in_flight_duplicate", func(t *testing.T) {
		entered, release := env.Gemini.SetBlockingGate()
		released := false
		releaseOnce := func() {
			if !released {
				released = true
				close(release)
			}
		}
		t.Cleanup(releaseOnce)

		firstStatusCh := make(chan int, 1)
		go func() {
			st, _ := env.doJSON(t, http.MethodPost, "/api/ai/turn", studentA.Token, "", aiTurnRequest{
				SessionID: "toctou_ai_1",
				Message:   "Tin nhắn AI gửi đồng thời",
			}, nil)
			firstStatusCh <- st
		}()

		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for first AI turn to reach mock Gemini")
		}

		dupStatus, dupHeader, dupRaw := env.doJSONWithHeaders(t, http.MethodPost, "/api/ai/turn", studentA.Token, nil, aiTurnRequest{
			SessionID: "toctou_ai_2",
			Message:   "  tin   nhắn AI gửi đồng thời ",
		}, nil)
		assertStatus(t, dupStatus, http.StatusTooManyRequests, dupRaw, "concurrent duplicate AI turn")
		if dupHeader.Get("Retry-After") == "" || !strings.Contains(string(dupRaw), "duplicate message") {
			t.Fatalf("expected duplicate message 429 with Retry-After, got Retry-After=%q body=%s", dupHeader.Get("Retry-After"), string(dupRaw))
		}

		releaseOnce()
		select {
		case firstStatus := <-firstStatusCh:
			if firstStatus != http.StatusOK {
				t.Fatalf("expected first AI turn to succeed with 200, got %d", firstStatus)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for first AI turn to complete")
		}
		if env.Gemini.CallCount() != 1 {
			t.Fatalf("expected exactly 1 Gemini call for concurrent duplicate turns, got %d", env.Gemini.CallCount())
		}
	})

	t.Run("case_message_concurrent_duplicate", func(t *testing.T) {
		created := env.createCase(t, studentA.Token, createCaseRequest{
			Category:    "other",
			Description: "Vụ việc kiểm tra gửi trùng đồng thời",
		})

		const workers = 6
		startCh := make(chan struct{})
		type result struct {
			status     int
			retryAfter string
			body       string
		}
		results := make(chan result, workers)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				st, hdr, raw := env.doJSONWithHeaders(t, http.MethodPost, "/api/cases/"+created.ID+"/messages", studentA.Token, nil, map[string]string{
					"body": "Tin nhắn vụ việc đồng thời",
				}, nil)
				results <- result{status: st, retryAfter: hdr.Get("Retry-After"), body: string(raw)}
			}()
		}
		close(startCh)
		wg.Wait()
		close(results)

		createdCount := 0
		dup429Count := 0
		for r := range results {
			switch r.status {
			case http.StatusCreated:
				createdCount++
			case http.StatusTooManyRequests:
				if r.retryAfter == "" || !strings.Contains(r.body, "duplicate message") {
					t.Fatalf("expected duplicate message 429 with Retry-After, got retry=%q body=%s", r.retryAfter, r.body)
				}
				dup429Count++
			default:
				t.Fatalf("unexpected status %d body=%s", r.status, r.body)
			}
		}
		if createdCount != 1 || dup429Count != workers-1 {
			t.Fatalf("expected 1 created and %d duplicate 429s, got created=%d dup429=%d", workers-1, createdCount, dup429Count)
		}

		var detail apiCaseDetail
		status, raw := env.doJSON(t, http.MethodGet, "/api/cases/"+created.ID, studentA.Token, "", nil, &detail)
		assertStatus(t, status, http.StatusOK, raw, "get case after concurrent duplicate")
		if len(detail.Messages) != 1 {
			t.Fatalf("expected exactly 1 persisted case message, got %d", len(detail.Messages))
		}
	})

	t.Run("friend_message_concurrent_duplicate", func(t *testing.T) {
		var friendship apiFriendEntry
		status, raw := env.doJSON(t, http.MethodPost, "/api/friends/requests", studentA.Token, "", map[string]string{
			"friend_code": studentB.User.FriendCode,
		}, &friendship)
		assertStatus(t, status, http.StatusCreated, raw, "create friend request")
		status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+friendship.FriendshipID+"/accept", studentB.Token, "", nil, nil)
		assertStatus(t, status, http.StatusOK, raw, "accept friend request")

		const workers = 6
		startCh := make(chan struct{})
		type result struct {
			status     int
			retryAfter string
			body       string
		}
		results := make(chan result, workers)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				st, hdr, raw := env.doJSONWithHeaders(t, http.MethodPost, "/api/friends/"+friendship.FriendshipID+"/messages", studentA.Token, nil, map[string]string{
					"body": "Tin nhắn bạn bè đồng thời",
				}, nil)
				results <- result{status: st, retryAfter: hdr.Get("Retry-After"), body: string(raw)}
			}()
		}
		close(startCh)
		wg.Wait()
		close(results)

		createdCount := 0
		dup429Count := 0
		for r := range results {
			switch r.status {
			case http.StatusCreated:
				createdCount++
			case http.StatusTooManyRequests:
				if r.retryAfter == "" || !strings.Contains(r.body, "duplicate message") {
					t.Fatalf("expected duplicate message 429 with Retry-After, got retry=%q body=%s", r.retryAfter, r.body)
				}
				dup429Count++
			default:
				t.Fatalf("unexpected status %d body=%s", r.status, r.body)
			}
		}
		if createdCount != 1 || dup429Count != workers-1 {
			t.Fatalf("expected 1 created and %d duplicate 429s, got created=%d dup429=%d", workers-1, createdCount, dup429Count)
		}

		var messagesResp apiFriendMessagesResult
		status, raw = env.doJSON(t, http.MethodGet, "/api/friends/"+friendship.FriendshipID+"/messages", studentA.Token, "", nil, &messagesResp)
		assertStatus(t, status, http.StatusOK, raw, "list friend messages after concurrent duplicate")
		if len(messagesResp.Messages) != 1 {
			t.Fatalf("expected exactly 1 persisted friend message, got %d", len(messagesResp.Messages))
		}
	})
}

func TestMoodSummaryPerDaySuppressionBelowThreeStudents(t *testing.T) {
	t.Parallel()

	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 binary not available in PATH")
	}

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Mood Day K", "thpt", "MOODDAYK", 0, 0)
	staff := env.CLIAddStaff(t, "mood_day_staff", "pass1234", school.School.ID, "Staff", false)
	staffAuth := env.login(t, staff.User.Username, "pass1234")

	const totalStudents = 10
	studentIDs := make([]string, totalStudents)
	var regWG sync.WaitGroup
	var regErrMu sync.Mutex
	var regErr string
	for i := 0; i < totalStudents; i++ {
		regWG.Add(1)
		go func(idx int) {
			defer regWG.Done()
			var auth authResponse
			st, raw := env.doJSON(t, http.MethodPost, "/api/auth/register-student", "", "", map[string]string{
				"invite_code": school.InviteCode.Code,
				"username":    fmt.Sprintf("mood_day_stu_%02d", idx),
				"password":    "pass1234",
				"name":        fmt.Sprintf("HS %d", idx),
			}, &auth)
			if st != http.StatusCreated {
				regErrMu.Lock()
				regErr = fmt.Sprintf("register student %d status=%d body=%s", idx, st, string(raw))
				regErrMu.Unlock()
				return
			}
			studentIDs[idx] = auth.User.ID
			st, raw = env.doJSON(t, http.MethodPost, "/api/checkins", auth.Token, "", map[string]any{
				"mood_level": 4,
			}, nil)
			if st != http.StatusCreated {
				regErrMu.Lock()
				regErr = fmt.Sprintf("checkin student %d status=%d body=%s", idx, st, string(raw))
				regErrMu.Unlock()
			}
		}(i)
	}
	regWG.Wait()
	if regErr != "" {
		t.Fatal(regErr)
	}

	twoDaysAgo := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02T12:00:00.000000Z")
	dbPath := filepath.Join(env.DataDir, "keben.db")
	runSQL := func(sqlStmt string) {
		t.Helper()
		cmd := exec.Command(sqliteBin, dbPath, sqlStmt)
		if out, execErr := cmd.CombinedOutput(); execErr != nil {
			t.Fatalf("sqlite3 exec failed: %v\n%s", execErr, string(out))
		}
	}

	env.StopServer()
	runSQL(fmt.Sprintf(
		"UPDATE mood_checkins SET created_at = '%s' WHERE user_id IN ('%s', '%s');",
		twoDaysAgo, studentIDs[0], studentIDs[1],
	))
	env.StartServer(t)

	var suppressedSummary apiSchoolMoodSummary
	status, raw := env.doJSON(t, http.MethodGet, "/api/school/mood-summary?days=14", staffAuth.Token, "", nil, &suppressedSummary)
	assertStatus(t, status, http.StatusOK, raw, "mood-summary with 2-student day suppressed")
	if !suppressedSummary.SufficientSample || suppressedSummary.UniqueStudents != totalStudents {
		t.Fatalf("expected sufficient_sample=true unique_students=%d, got %+v", totalStudents, suppressedSummary)
	}
	if len(suppressedSummary.Daily) != 1 || suppressedSummary.Daily[0].CheckinCount != 8 {
		t.Fatalf("expected 2-student day suppressed and only 8-student day returned, got %+v", suppressedSummary.Daily)
	}

	env.StopServer()
	runSQL(fmt.Sprintf(
		"UPDATE mood_checkins SET created_at = '%s' WHERE user_id = '%s';",
		twoDaysAgo, studentIDs[2],
	))
	env.StartServer(t)

	var unsuppressedSummary apiSchoolMoodSummary
	status, raw = env.doJSON(t, http.MethodGet, "/api/school/mood-summary?days=14", staffAuth.Token, "", nil, &unsuppressedSummary)
	assertStatus(t, status, http.StatusOK, raw, "mood-summary with 3-student day visible")
	if !unsuppressedSummary.SufficientSample || unsuppressedSummary.UniqueStudents != totalStudents {
		t.Fatalf("expected sufficient_sample=true unique_students=%d, got %+v", totalStudents, unsuppressedSummary)
	}
	if len(unsuppressedSummary.Daily) != 2 {
		t.Fatalf("expected both days visible once day reaches 3 students, got %+v", unsuppressedSummary.Daily)
	}
}

func TestCaseDetailHasMoreMessagesNewest1000Cap(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	const counselorCount = 85
	seedUsers := make(map[string]legacySeedUser, counselorCount+2)
	adminTokens := [2]string{"tok_hmm_admin_1", "tok_hmm_admin_2"}
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("adm_hmm_%d", i+1)
		seedUsers[id] = legacySeedUser{
			ID:       id,
			Username: id,
			Name:     id,
			Token:    adminTokens[i],
			PassHash: "$2a$10$placeholderhashplaceholderhashplaceholderhashplacehol",
			Role:     "admin",
			Status:   "active",
		}
	}
	counselorIDs := make([]string, counselorCount)
	counselorTokens := make([]string, counselorCount)
	for i := 0; i < counselorCount; i++ {
		id := fmt.Sprintf("cns_hmm_%02d", i)
		tok := fmt.Sprintf("tok_hmm_cns_%02d", i)
		counselorIDs[i] = id
		counselorTokens[i] = tok
		seedUsers[id] = legacySeedUser{
			ID:       id,
			Username: id,
			Name:     id,
			Token:    tok,
			PassHash: "$2a$10$placeholderhashplaceholderhashplaceholderhashplacehol",
			Role:     "counselor",
			Status:   "active",
		}
	}
	writeLegacySeedUsers(t, dataDir, seedUsers)

	env := newTestEnvWithDataDir(t, dataDir, withEnv("CASE_MSG_IP_RATE_LIMIT", "5000"))
	school := env.CLIAddSchool(t, "THPT Msg Cap", "thpt", "MSGCAP11", 0, 0)
	staff := env.CLIAddStaff(t, "hmm_staff", "pass1234", school.School.ID, "Staff", false)
	staffAuth := env.login(t, staff.User.Username, "pass1234")
	student := env.registerStudent(t, school.InviteCode.Code, "hmm_stu", "pass1234", "Stu")

	for i, cnsID := range counselorIDs {
		admTok := adminTokens[0]
		if i >= 45 {
			admTok = adminTokens[1]
		}
		status, raw := env.doJSON(t, http.MethodPut, "/api/admin/users/"+cnsID+"/schools", admTok, "", map[string]any{
			"school_ids": []string{school.School.ID},
		}, nil)
		assertStatus(t, status, http.StatusOK, raw, fmt.Sprintf("assign counselor %d", i))
	}

	created := env.createCase(t, student.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Vụ việc kiểm tra giới hạn 1000 tin nhắn mới nhất",
	})
	_ = env.patchCounselorCase(t, counselorTokens[0], created.ID, counselorCasePatchRequest{
		EscalatedToSchool: ptr(true),
	})

	sendMessage := func(seq int) {
		t.Helper()
		cnsIdx := (seq - 1) / 12
		status, raw := env.doJSON(t, http.MethodPost, "/api/counselor/cases/"+created.ID+"/messages", counselorTokens[cnsIdx], "", map[string]string{
			"body": fmt.Sprintf("msg-%04d", seq),
		}, nil)
		assertStatus(t, status, http.StatusCreated, raw, fmt.Sprintf("post case message %d", seq))
	}

	for seq := 1; seq <= 1000; seq++ {
		sendMessage(seq)
	}

	checkAllDetailEndpoints := func(wantHasMore bool, wantFirstBody, wantLastBody string) {
		t.Helper()
		endpoints := []struct {
			label string
			path  string
			token string
		}{
			{"student", "/api/cases/" + created.ID, student.Token},
			{"counselor", "/api/counselor/cases/" + created.ID, counselorTokens[0]},
			{"school_staff", "/api/school/cases/" + created.ID, staffAuth.Token},
		}
		for _, ep := range endpoints {
			var detail apiCaseDetail
			status, raw := env.doJSON(t, http.MethodGet, ep.path, ep.token, "", nil, &detail)
			assertStatus(t, status, http.StatusOK, raw, ep.label+" case detail")
			if detail.HasMoreMessages != wantHasMore {
				t.Fatalf("%s has_more_messages = %v, want %v", ep.label, detail.HasMoreMessages, wantHasMore)
			}
			if len(detail.Messages) != 1000 {
				t.Fatalf("%s message count = %d, want 1000", ep.label, len(detail.Messages))
			}
			if detail.Messages[0].Body != wantFirstBody || detail.Messages[999].Body != wantLastBody {
				t.Fatalf("%s message slice = [%q .. %q], want [%q .. %q]", ep.label, detail.Messages[0].Body, detail.Messages[999].Body, wantFirstBody, wantLastBody)
			}
		}
	}

	checkAllDetailEndpoints(false, "msg-0001", "msg-1000")

	for seq := 1001; seq <= 1005; seq++ {
		sendMessage(seq)
	}

	checkAllDetailEndpoints(true, "msg-0006", "msg-1005")
}
