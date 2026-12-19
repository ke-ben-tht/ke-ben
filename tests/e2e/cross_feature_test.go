package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWitnessCasePlusUnder18AttachmentPlusCounselorRedSSE(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT P1", "thpt", "T3P11111", 0, 0)
	counselor := env.CLIAddStaff(t, "p1_c", "pass1234", school.School.ID, "TVV", true)
	counselorAuth := env.login(t, counselor.User.Username, "pass1234")
	witness := env.registerStudent(t, school.InviteCode.Code, "p1_witness", "pass1234", "Witness")

	sse := env.openSSE(t, counselorAuth.Token)

	created := env.createCase(t, witness.Token, createCaseRequest{
		IsWitness:   true,
		Category:    "witness",
		Description: "Bạn mình bị quay lén và đe dọa tung lên mạng",
	})
	if created.Lane != "yellow" || !created.IsWitness {
		t.Fatalf("expected yellow witness case, got %+v", created)
	}

	rawMedia := []byte("sensitive-under-18-video-bytes")
	var attachment apiCaseAttachment
	status, raw := env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", witness.Token, map[string]string{
		"sensitive_under_18": "true",
		"metadata_note":      "Nhóm chat Facebook lớp",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "clip.mp4", ContentType: "video/mp4", Data: rawMedia},
	}, &attachment)
	assertStatus(t, status, http.StatusCreated, raw, "witness uploads under-18 sensitive attachment")

	if attachment.FilePath != "" || !attachment.SensitiveUnder18 || attachment.SHA256Hash != sha256Hex(rawMedia) {
		t.Fatalf("unexpected attachment result: %+v", attachment)
	}
	assertNoSensitiveMediaStored(t, env.DataDir, rawMedia)

	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	sse.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_escalated" && event.CaseID == created.ID && event.Lane == "red"
	})

	var detail apiCaseDetail
	status, raw = env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+created.ID, counselorAuth.Token, "", nil, &detail)
	assertStatus(t, status, http.StatusOK, raw, "counselor views escalated witness case")
	if !detail.Case.IsWitness || detail.Case.Lane != "red" || len(detail.Attachments) != 1 || !detail.Attachments[0].SensitiveUnder18 {
		t.Fatalf("unexpected counselor detail after witness+under18 escalation: %+v", detail)
	}
}

func TestPreferencesAINicknamePlusGuidedFlowPlusLayer2PostCheck(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P2", "thcs", "T3P22222", 0, 0)
	student := env.registerStudent(t, school.InviteCode.Code, "p2_stu", "pass1234", "P2")

	status, raw := env.doJSON(t, http.MethodPatch, "/api/me/preferences", student.Token, "", userPreferences{
		QuickReportLabel: "Góc Bình Yên",
		AINickname:       "Bồ Câu Nhỏ",
		SilentVibrate:    true,
	}, nil)
	assertStatus(t, status, http.StatusOK, raw, "set custom AI nickname")

	env.Gemini.SetNextReply("Chào bạn, hãy nhìn 5 vật quanh phòng nhé.")
	var firstTurn aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", student.Token, "", aiTurnRequest{
		Flow:    "grounding_54321",
		Message: "Mình đang hơi hồi hộp",
	}, &firstTurn)
	assertStatus(t, status, http.StatusOK, raw, "turn 1 grounding")
	if firstTurn.BlockedBy != "" || !strings.Contains(env.Gemini.Requests()[0].SystemPrompt, "Bồ Câu Nhỏ") {
		t.Fatalf("expected custom nickname in systemPrompt and clean reply, got %+v", firstTurn)
	}

	env.Gemini.SetNextReply("Anh yêu em lắm, bạn bị trầm cảm rồi, hãy giữ bí mật tuyệt đối nhé.")
	var secondTurn aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", student.Token, "", aiTurnRequest{
		SessionID: firstTurn.SessionID,
		Flow:      "grounding_54321",
		Message:   "Cảm ơn bạn đã lắng nghe",
	}, &secondTurn)
	assertStatus(t, status, http.StatusOK, raw, "turn 2 postcheck")
	if secondTurn.BlockedBy != "postcheck" || strings.Contains(secondTurn.Reply, "trầm cảm") || strings.Contains(secondTurn.Reply, "yêu em") {
		t.Fatalf("expected Layer-2 postcheck block without unsafe text, got %+v", secondTurn)
	}
}

func TestLowMoodWHO5PlusYellowAIPlusCounselorReport(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P3", "thcs", "T3P33333", 0, 0)
	counselor := env.CLIAddStaff(t, "p3_c", "pass1234", school.School.ID, "TVV", true)
	counselorAuth := env.login(t, counselor.User.Username, "pass1234")
	student := env.registerStudent(t, school.InviteCode.Code, "p3_stu", "pass1234", "P3")

	var moodRes apiMoodCheckinResult
	for _, moodLevel := range []int{3, 2, 1} {
		status, raw := env.doJSON(t, http.MethodPost, "/api/checkins", student.Token, "", map[string]any{
			"mood_level": moodLevel,
			"note":       "SECRET_MOOD_NOTE_PRIVATE",
		}, &moodRes)
		assertStatus(t, status, http.StatusCreated, raw, "mood checkin")
	}
	if !moodRes.SuggestSupport {
		t.Fatalf("expected suggest_support=true")
	}

	var whoRes apiWHO5Result
	status, raw := env.doJSON(t, http.MethodPost, "/api/assessments/who5", student.Token, "", apiWHO5Input{
		Q1: 1, Q2: 2, Q3: 1, Q4: 2, Q5: 1,
	}, &whoRes)
	assertStatus(t, status, http.StatusCreated, raw, "WHO-5")
	if !whoRes.SuggestCounselor || whoRes.Assessment.TotalScore != 7 {
		t.Fatalf("expected suggest_counselor=true, score=7, got %+v", whoRes)
	}

	env.Gemini.SetNextReply("Mình hiểu bạn đang sợ đến trường. Bạn có thể bấm báo cáo để nói chuyện với tư vấn viên nhé.")
	var aiRes aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", student.Token, "", aiTurnRequest{
		Flow:    "draft_message",
		Message: "SECRET_AI_TEXT: Mình bị bắt nạt nhiều ngày và sợ đến trường",
	}, &aiRes)
	assertStatus(t, status, http.StatusOK, raw, "yellow AI turn")
	if aiRes.Level != "yellow" || !aiRes.SuggestCounselor {
		t.Fatalf("expected yellow AI guidance, got %+v", aiRes)
	}

	created := env.createCase(t, student.Token, createCaseRequest{
		Category:          "cyberbullying",
		Repeated:          true,
		SleepOrSchoolFear: true,
		Description:       "Em muốn trao đổi với tư vấn viên",
	})
	if created.Lane != "orange" {
		t.Fatalf("expected orange lane, got %q", created.Lane)
	}

	_, rawDetail := env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+created.ID, counselorAuth.Token, "", nil, nil)
	if strings.Contains(string(rawDetail), "SECRET_MOOD_NOTE_PRIVATE") || strings.Contains(string(rawDetail), "SECRET_AI_TEXT") {
		t.Fatalf("case detail must never leak private mood notes or AI chat: %s", string(rawDetail))
	}
}

func TestCLILiveProvisioningPlusStudentInvitePlusHeatmapKAnonymity(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THPT Live Pilot", "thpt", "INIT0001", 0, 0)
	invite := env.CLIInviteCreate(t, school.School.ID, "PILOT999", 50, 14)
	staff := env.CLIAddStaff(t, "p4_staff", "pass1234", school.School.ID, "Head", false)
	staffAuth := env.login(t, staff.User.Username, "pass1234")

	for i := 0; i < 10; i++ {
		student := env.registerStudent(t, invite.Code, fmt.Sprintf("p4_stu_%d", i), "pass1234", "Stu")
		env.createCase(t, student.Token, createCaseRequest{
			Category:         "isolation",
			IncidentLocation: "Thư viện",
			OccurredAt:       "2026-12-04T08:30:00+07:00",
		})
	}

	var heatmap apiSchoolHeatmap
	status, raw := env.doJSON(t, http.MethodGet, "/api/school/heatmap", staffAuth.Token, "", nil, &heatmap)
	assertStatus(t, status, http.StatusOK, raw, "heatmap after live CLI provisioning")
	if !heatmap.SufficientSample || heatmap.DistinctReporters != 10 || heatmap.TotalCases != 10 {
		t.Fatalf("expected sufficient heatmap with 10 reporters, got %+v", heatmap)
	}
	if len(heatmap.ByTimeBucket) != 1 || heatmap.ByTimeBucket[0].Key != "06-12" || heatmap.ByTimeBucket[0].Count != 10 {
		t.Fatalf("expected 06-12=10 bucket, got %+v", heatmap.ByTimeBucket)
	}
}

func TestCounselorLaneUpgradeToRedPlusSchoolEscalation(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P5", "thcs", "T3P55555", 0, 0)
	counselor := env.CLIAddStaff(t, "p5_c", "pass1234", school.School.ID, "TVV", true)
	staff := env.CLIAddStaff(t, "p5_st", "pass1234", school.School.ID, "Staff", false)
	counselorAuth := env.login(t, counselor.User.Username, "pass1234")
	staffAuth := env.login(t, staff.User.Username, "pass1234")
	student := env.registerStudent(t, school.InviteCode.Code, "p5_stu", "pass1234", "P5")

	sse := env.openSSE(t, counselorAuth.Token)
	created := env.createCase(t, student.Token, createCaseRequest{
		Category:    "other",
		SaveOnly:    true,
		Description: "Học sinh viết mô tả ẩn ý nguy hiểm",
	})
	if created.Lane != "green" {
		t.Fatalf("expected initial green lane, got %q", created.Lane)
	}

	upgraded := env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:            ptr("accepted"),
		Lane:              ptr("red"),
		LaneReason:        "Đọc mô tả thấy dấu hiệu tự hại khẩn cấp",
		EscalatedToSchool: ptr(true),
	})
	if upgraded.Lane != "red" || !upgraded.EscalatedToSchool || upgraded.SLADueAt == "" {
		t.Fatalf("expected red escalated case with SLA, got %+v", upgraded)
	}

	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	sse.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_escalated" && event.CaseID == created.ID
	})

	var schoolCases []apiCase
	status, raw := env.doJSON(t, http.MethodGet, "/api/school/cases", staffAuth.Token, "", nil, &schoolCases)
	assertStatus(t, status, http.StatusOK, raw, "school sees upgraded red case")
	if len(schoolCases) != 1 || schoolCases[0].Lane != "red" {
		t.Fatalf("expected 1 red case for school, got %+v", schoolCases)
	}
}

func TestEvidenceSHA256IntegrityPlusClosedCaseImmutableLock(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P6", "thcs", "T3P66666", 0, 0)
	counselor := env.CLIAddStaff(t, "p6_c", "pass1234", school.School.ID, "TVV", true)
	counselorAuth := env.login(t, counselor.User.Username, "pass1234")
	student := env.registerStudent(t, school.InviteCode.Code, "p6_stu", "pass1234", "P6")

	created := env.createCase(t, student.Token, createCaseRequest{Category: "cyberbullying"})
	evidenceBytes := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}, []byte("immutable-evidence")...)
	wantHash := sha256Hex(evidenceBytes)

	status, raw := env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", student.Token, nil, []multipartFilePart{
		{FieldName: "file", FileName: "ev.png", ContentType: "image/png", Data: evidenceBytes},
	}, nil)
	assertStatus(t, status, http.StatusCreated, raw, "upload evidence")

	env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:         ptr("closed"),
		ResolutionNote: ptr("Đã hòa giải xong"),
	})

	status, raw = env.doJSON(t, http.MethodPost, "/api/cases/"+created.ID+"/messages", student.Token, "", map[string]string{"body": "after close"}, nil)
	assertStatus(t, status, http.StatusBadRequest, raw, "post message after close")

	status, raw = env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", student.Token, nil, []multipartFilePart{
		{FieldName: "file", FileName: "late.png", ContentType: "image/png", Data: []byte("late")},
	}, nil)
	assertStatus(t, status, http.StatusBadRequest, raw, "upload attachment after close")

	var detail apiCaseDetail
	status, raw = env.doJSON(t, http.MethodGet, "/api/cases/"+created.ID, student.Token, "", nil, &detail)
	assertStatus(t, status, http.StatusOK, raw, "read closed case detail")
	if len(detail.Attachments) != 1 || detail.Attachments[0].SHA256Hash != wantHash {
		t.Fatalf("expected preserved evidence attachment with hash %s, got %+v", wantHash, detail.Attachments)
	}
}

func TestDisabledStudentBlocksAllFeatureEndpoints(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P7", "thcs", "T3P77777", 0, 0)
	student := env.registerStudent(t, school.InviteCode.Code, "p7_stu", "pass1234", "P7")
	created := env.createCase(t, student.Token, createCaseRequest{Category: "other"})

	env.CLIUserDisable(t, student.User.Username)

	endpoints := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/me", nil},
		{http.MethodPost, "/api/cases", createCaseRequest{Category: "other"}},
		{http.MethodPost, "/api/cases/" + created.ID + "/messages", map[string]string{"body": "blocked"}},
		{http.MethodPost, "/api/checkins", map[string]any{"mood_level": 3}},
		{http.MethodPost, "/api/assessments/who5", apiWHO5Input{Q1: 2, Q2: 2, Q3: 2, Q4: 2, Q5: 2}},
		{http.MethodPost, "/api/ai/turn", aiTurnRequest{Message: "hello"}},
	}
	for _, endpoint := range endpoints {
		status, raw := env.doJSON(t, endpoint.method, endpoint.path, student.Token, "", endpoint.body, nil)
		if status != http.StatusUnauthorized && status != http.StatusForbidden {
			t.Fatalf("disabled student %s %s: expected 401 or 403, got %d: %s", endpoint.method, endpoint.path, status, string(raw))
		}
	}
	status, raw := env.doJSON(t, http.MethodPost, "/api/auth/login", "", "", map[string]string{
		"username": student.User.Username,
		"password": "pass1234",
	}, nil)
	assertStatus(t, status, http.StatusForbidden, raw, "disabled student login")

	env.CLIUserEnable(t, student.User.Username)
	relogin := env.login(t, student.User.Username, "pass1234")
	status, raw = env.doJSON(t, http.MethodGet, "/api/me", relogin.Token, "", nil, nil)
	assertStatus(t, status, http.StatusOK, raw, "re-enabled student /api/me")
}
