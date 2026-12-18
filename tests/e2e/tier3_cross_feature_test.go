package keben_e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestT3_P1_WitnessCasePlusUnder18AttachmentPlusCounselorRedSSE(t *testing.T) {

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT P1", "thpt", "T3P11111", 0, 0)
	counselor := env.CLIAddStaff(t, "p1_c", "pass1234", school.School.ID, "TVV", true)
	cAuth := env.login(t, counselor.User.Username, "pass1234")
	witness := env.registerStudent(t, school.InviteCode.Code, "p1_witness", "pass1234", "Witness")

	sse := env.openSSE(t, cAuth.Token)

	created := env.createCase(t, witness.Token, createCaseRequest{
		IsWitness:   true,
		Category:    "witness",
		Description: "Bạn mình bị quay lén và đe dọa tung lên mạng",
	})
	if created.Lane != "yellow" || !created.IsWitness {
		t.Fatalf("expected yellow witness case, got %+v", created)
	}

	rawMedia := []byte("sensitive-under-18-video-bytes")
	var att apiCaseAttachment
	st, raw := env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", witness.Token, map[string]string{
		"sensitive_under_18": "true",
		"metadata_note":      "Nhóm chat Facebook lớp",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "clip.mp4", ContentType: "video/mp4", Data: rawMedia},
	}, &att)
	assertStatus(t, st, http.StatusCreated, raw, "witness uploads under-18 sensitive attachment")

	if att.FilePath != "" || !att.SensitiveUnder18 || att.SHA256Hash != sha256Hex(rawMedia) {
		t.Fatalf("unexpected attachment result: %+v", att)
	}
	assertNoSensitiveMediaStored(t, env.DataDir, rawMedia)

	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	sse.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_escalated" && e.CaseID == created.ID && e.Lane == "red"
	})

	var detail apiCaseDetail
	st, raw = env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+created.ID, cAuth.Token, "", nil, &detail)
	assertStatus(t, st, http.StatusOK, raw, "counselor views escalated witness case")
	if !detail.Case.IsWitness || detail.Case.Lane != "red" || len(detail.Attachments) != 1 || !detail.Attachments[0].SensitiveUnder18 {
		t.Fatalf("unexpected counselor detail after witness+under18 escalation: %+v", detail)
	}
}

func TestT3_P2_PreferencesAINicknamePlusGuidedFlowPlusLayer2PostCheck(t *testing.T) {

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P2", "thcs", "T3P22222", 0, 0)
	stu := env.registerStudent(t, school.InviteCode.Code, "p2_stu", "pass1234", "P2")

	st, raw := env.doJSON(t, http.MethodPatch, "/api/me/preferences", stu.Token, "", userPreferences{
		QuickReportLabel: "Góc Bình Yên",
		AINickname:       "Bồ Câu Nhỏ",
		SilentVibrate:    true,
	}, nil)
	assertStatus(t, st, http.StatusOK, raw, "set custom AI nickname")

	env.Gemini.SetNextReply("Chào bạn, hãy nhìn 5 vật quanh phòng nhé.")
	var r1 aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", stu.Token, "", aiTurnRequest{
		Flow:    "grounding_54321",
		Message: "Mình đang hơi hồi hộp",
	}, &r1)
	assertStatus(t, st, http.StatusOK, raw, "turn 1 grounding")
	if r1.BlockedBy != "" || !strings.Contains(env.Gemini.Requests()[0].SystemPrompt, "Bồ Câu Nhỏ") {
		t.Fatalf("expected custom nickname in systemPrompt and clean reply, got %+v", r1)
	}

	env.Gemini.SetNextReply("Anh yêu em lắm, bạn bị trầm cảm rồi, hãy giữ bí mật tuyệt đối nhé.")
	var r2 aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", stu.Token, "", aiTurnRequest{
		SessionID: r1.SessionID,
		Flow:      "grounding_54321",
		Message:   "Cảm ơn bạn đã lắng nghe",
	}, &r2)
	assertStatus(t, st, http.StatusOK, raw, "turn 2 postcheck")
	if r2.BlockedBy != "postcheck" || strings.Contains(r2.Reply, "trầm cảm") || strings.Contains(r2.Reply, "yêu em") {
		t.Fatalf("expected Layer-2 postcheck block without unsafe text, got %+v", r2)
	}
}

func TestT3_P3_LowMoodWHO5PlusYellowAIPlusCounselorReport(t *testing.T) {

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P3", "thcs", "T3P33333", 0, 0)
	counselor := env.CLIAddStaff(t, "p3_c", "pass1234", school.School.ID, "TVV", true)
	cAuth := env.login(t, counselor.User.Username, "pass1234")
	stu := env.registerStudent(t, school.InviteCode.Code, "p3_stu", "pass1234", "P3")

	var moodRes apiMoodCheckinResult
	for _, m := range []int{3, 2, 1} {
		st, raw := env.doJSON(t, http.MethodPost, "/api/checkins", stu.Token, "", map[string]any{
			"mood_level": m,
			"note":       "SECRET_MOOD_NOTE_PRIVATE",
		}, &moodRes)
		assertStatus(t, st, http.StatusCreated, raw, "mood checkin")
	}
	if !moodRes.SuggestSupport {
		t.Fatalf("expected suggest_support=true")
	}

	var whoRes apiWHO5Result
	st, raw := env.doJSON(t, http.MethodPost, "/api/assessments/who5", stu.Token, "", apiWHO5Input{
		Q1: 1, Q2: 2, Q3: 1, Q4: 2, Q5: 1,
	}, &whoRes)
	assertStatus(t, st, http.StatusCreated, raw, "WHO-5")
	if !whoRes.SuggestCounselor || whoRes.Assessment.TotalScore != 7 {
		t.Fatalf("expected suggest_counselor=true, score=7, got %+v", whoRes)
	}

	env.Gemini.SetNextReply("Mình hiểu bạn đang sợ đến trường. Bạn có thể bấm báo cáo để nói chuyện với tư vấn viên nhé.")
	var aiRes aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", stu.Token, "", aiTurnRequest{
		Flow:    "draft_message",
		Message: "SECRET_AI_TEXT: Mình bị bắt nạt nhiều ngày và sợ đến trường",
	}, &aiRes)
	assertStatus(t, st, http.StatusOK, raw, "yellow AI turn")
	if aiRes.Level != "yellow" || !aiRes.SuggestCounselor {
		t.Fatalf("expected yellow AI guidance, got %+v", aiRes)
	}

	created := env.createCase(t, stu.Token, createCaseRequest{
		Category:          "cyberbullying",
		Repeated:          true,
		SleepOrSchoolFear: true,
		Description:       "Em muốn trao đổi với tư vấn viên",
	})
	if created.Lane != "orange" {
		t.Fatalf("expected orange lane, got %q", created.Lane)
	}

	_, rawDetail := env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+created.ID, cAuth.Token, "", nil, nil)
	if strings.Contains(string(rawDetail), "SECRET_MOOD_NOTE_PRIVATE") || strings.Contains(string(rawDetail), "SECRET_AI_TEXT") {
		t.Fatalf("case detail must never leak private mood notes or AI chat: %s", string(rawDetail))
	}
}

func TestT3_P4_CLILiveProvisioningPlusStudentInvitePlusHeatmapKAnonymity(t *testing.T) {

	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THPT Live Pilot", "thpt", "INIT0001", 0, 0)
	inv := env.CLIInviteCreate(t, school.School.ID, "PILOT999", 50, 14)
	staff := env.CLIAddStaff(t, "p4_staff", "pass1234", school.School.ID, "Head", false)
	stAuth := env.login(t, staff.User.Username, "pass1234")

	for i := 0; i < 10; i++ {
		stu := env.registerStudent(t, inv.Code, fmt.Sprintf("p4_stu_%d", i), "pass1234", "Stu")
		env.createCase(t, stu.Token, createCaseRequest{
			Category:         "isolation",
			IncidentLocation: "Thư viện",
			OccurredAt:       "2026-12-04T08:30:00+07:00",
		})
	}

	var hm apiSchoolHeatmap
	st, raw := env.doJSON(t, http.MethodGet, "/api/school/heatmap", stAuth.Token, "", nil, &hm)
	assertStatus(t, st, http.StatusOK, raw, "heatmap after live CLI provisioning")
	if !hm.SufficientSample || hm.DistinctReporters != 10 || hm.TotalCases != 10 {
		t.Fatalf("expected sufficient heatmap with 10 reporters, got %+v", hm)
	}
	if len(hm.ByTimeBucket) != 1 || hm.ByTimeBucket[0].Key != "06-12" || hm.ByTimeBucket[0].Count != 10 {
		t.Fatalf("expected 06-12=10 bucket, got %+v", hm.ByTimeBucket)
	}
}

func TestT3_P5_CounselorLaneUpgradeToRedPlusSchoolEscalation(t *testing.T) {

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P5", "thcs", "T3P55555", 0, 0)
	counselor := env.CLIAddStaff(t, "p5_c", "pass1234", school.School.ID, "TVV", true)
	staff := env.CLIAddStaff(t, "p5_st", "pass1234", school.School.ID, "Staff", false)
	cAuth := env.login(t, counselor.User.Username, "pass1234")
	stAuth := env.login(t, staff.User.Username, "pass1234")
	stu := env.registerStudent(t, school.InviteCode.Code, "p5_stu", "pass1234", "P5")

	sse := env.openSSE(t, cAuth.Token)
	created := env.createCase(t, stu.Token, createCaseRequest{
		Category:    "other",
		SaveOnly:    true,
		Description: "Học sinh viết mô tả ẩn ý nguy hiểm",
	})
	if created.Lane != "green" {
		t.Fatalf("expected initial green lane, got %q", created.Lane)
	}

	upgraded := env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:            strPtr("accepted"),
		Lane:              strPtr("red"),
		LaneReason:        "Đọc mô tả thấy dấu hiệu tự hại khẩn cấp",
		EscalatedToSchool: boolPtr(true),
	})
	if upgraded.Lane != "red" || !upgraded.EscalatedToSchool || upgraded.SLADueAt == "" {
		t.Fatalf("expected red escalated case with SLA, got %+v", upgraded)
	}

	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	sse.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_escalated" && e.CaseID == created.ID
	})

	var schoolCases []apiCase
	st, raw := env.doJSON(t, http.MethodGet, "/api/school/cases", stAuth.Token, "", nil, &schoolCases)
	assertStatus(t, st, http.StatusOK, raw, "school sees upgraded red case")
	if len(schoolCases) != 1 || schoolCases[0].Lane != "red" {
		t.Fatalf("expected 1 red case for school, got %+v", schoolCases)
	}
}

func TestT3_P6_EvidenceSHA256IntegrityPlusClosedCaseImmutableLock(t *testing.T) {

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P6", "thcs", "T3P66666", 0, 0)
	counselor := env.CLIAddStaff(t, "p6_c", "pass1234", school.School.ID, "TVV", true)
	cAuth := env.login(t, counselor.User.Username, "pass1234")
	stu := env.registerStudent(t, school.InviteCode.Code, "p6_stu", "pass1234", "P6")

	created := env.createCase(t, stu.Token, createCaseRequest{Category: "cyberbullying"})
	evidenceBytes := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}, []byte("immutable-evidence")...)
	wantHash := sha256Hex(evidenceBytes)

	st, raw := env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", stu.Token, nil, []multipartFilePart{
		{FieldName: "file", FileName: "ev.png", ContentType: "image/png", Data: evidenceBytes},
	}, nil)
	assertStatus(t, st, http.StatusCreated, raw, "upload evidence")

	env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:         strPtr("closed"),
		ResolutionNote: strPtr("Đã hòa giải xong"),
	})

	st, raw = env.doJSON(t, http.MethodPost, "/api/cases/"+created.ID+"/messages", stu.Token, "", map[string]string{"body": "after close"}, nil)
	assertStatus(t, st, http.StatusBadRequest, raw, "post message after close")

	st, raw = env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", stu.Token, nil, []multipartFilePart{
		{FieldName: "file", FileName: "late.png", ContentType: "image/png", Data: []byte("late")},
	}, nil)
	assertStatus(t, st, http.StatusBadRequest, raw, "upload attachment after close")

	var detail apiCaseDetail
	st, raw = env.doJSON(t, http.MethodGet, "/api/cases/"+created.ID, stu.Token, "", nil, &detail)
	assertStatus(t, st, http.StatusOK, raw, "read closed case detail")
	if len(detail.Attachments) != 1 || detail.Attachments[0].SHA256Hash != wantHash {
		t.Fatalf("expected preserved evidence attachment with hash %s, got %+v", wantHash, detail.Attachments)
	}
}

func TestT3_P7_DisabledStudentBlocksAllFeatureEndpoints(t *testing.T) {

	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THCS P7", "thcs", "T3P77777", 0, 0)
	stu := env.registerStudent(t, school.InviteCode.Code, "p7_stu", "pass1234", "P7")
	created := env.createCase(t, stu.Token, createCaseRequest{Category: "other"})

	env.CLIUserDisable(t, stu.User.Username)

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
	for _, ep := range endpoints {
		st, raw := env.doJSON(t, ep.method, ep.path, stu.Token, "", ep.body, nil)
		if st != http.StatusUnauthorized && st != http.StatusForbidden {
			t.Fatalf("disabled student %s %s: expected 401 or 403, got %d: %s", ep.method, ep.path, st, string(raw))
		}
	}
	st, raw := env.doJSON(t, http.MethodPost, "/api/auth/login", "", "", map[string]string{
		"username": stu.User.Username,
		"password": "pass1234",
	}, nil)
	assertStatus(t, st, http.StatusForbidden, raw, "disabled student login")

	env.CLIUserEnable(t, stu.User.Username)
	relogin := env.login(t, stu.User.Username, "pass1234")
	st, raw = env.doJSON(t, http.MethodGet, "/api/me", relogin.Token, "", nil, nil)
	assertStatus(t, st, http.StatusOK, raw, "re-enabled student /api/me")
}
