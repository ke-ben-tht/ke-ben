package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTHCSCyberbullyingEscalationEvidenceAndRestorativeClosure(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THCS Nguyễn Tri Phương", "thcs", "NTP2026A", 240, 1440)
	counselor := env.CLIAddStaff(t, "tvv_ntp", "Counselor@123", school.School.ID, "Cô Linh TVV", true)
	staff := env.CLIAddStaff(t, "bgh_ntp", "Staff@12345", school.School.ID, "Thầy Hùng BGH", false)

	counselorAuth := env.login(t, counselor.User.Username, "Counselor@123")
	staffAuth := env.login(t, staff.User.Username, "Staff@12345")

	student := env.registerStudent(t, school.InviteCode.Code, "hocsinh_7a", "Student@123", "Minh Anh")
	var me apiUser
	status, raw := env.doJSON(t, http.MethodPatch, "/api/me/preferences", student.Token, "", userPreferences{
		QuickReportLabel: "Góc Chia Sẻ",
		AINickname:       "Bạn Gấu",
		SilentVibrate:    true,
	}, &me)
	assertStatus(t, status, http.StatusOK, raw, "student sets preferences")

	sse := env.openSSE(t, counselorAuth.Token)

	created := env.createCase(t, student.Token, createCaseRequest{
		Category:          "cyberbullying",
		Repeated:          true,
		SleepOrSchoolFear: true,
		Description:       "Em bị lập nhóm bêu xấu trên mạng suốt 5 ngày qua",
		IncidentLocation:  "Nhóm chat lớp 7A",
		OccurredAt:        "2026-12-04T20:15:00+07:00",
	})
	if created.Lane != "orange" {
		t.Fatalf("expected orange lane for repeated+sleep_or_school_fear cyberbullying, got %q", created.Lane)
	}

	screenshot := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}, []byte("bullying-group-chat")...)
	wantHash := sha256Hex(screenshot)
	var attachment apiCaseAttachment
	status, raw = env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", student.Token, map[string]string{
		"metadata_note": "Ảnh chụp lúc 20h15 ngày 04/12",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "chat.png", ContentType: "image/png", Data: screenshot},
	}, &attachment)
	assertStatus(t, status, http.StatusCreated, raw, "student attaches screenshot")
	if attachment.SHA256Hash != wantHash || attachment.SensitiveUnder18 {
		t.Fatalf("unexpected screenshot attachment: %+v", attachment)
	}

	env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:     ptr("accepted"),
		AssignedTo: ptr(counselor.User.ID),
	})
	env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:            ptr("in_progress"),
		EscalatedToSchool: ptr(true),
	})

	status, raw = env.doJSON(t, http.MethodPost, "/api/counselor/cases/"+created.ID+"/messages", counselorAuth.Token, "", map[string]string{
		"body": "Cô đã nhận được ảnh bằng chứng và đang phối hợp cùng nhà trường hỗ trợ em.",
	}, nil)
	assertStatus(t, status, http.StatusCreated, raw, "counselor message")
	sse.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_message" && event.CaseID == created.ID && event.SenderRole == "counselor"
	})

	var schoolDetail apiCaseDetail
	status, raw = env.doJSON(t, http.MethodGet, "/api/school/cases/"+created.ID, staffAuth.Token, "", nil, &schoolDetail)
	assertStatus(t, status, http.StatusOK, raw, "school staff views escalated case")
	if len(schoolDetail.Attachments) != 1 || schoolDetail.Attachments[0].SHA256Hash != wantHash {
		t.Fatalf("school staff did not receive attachment hash")
	}
	if strings.Contains(string(raw), "hocsinh_7a") || strings.Contains(string(raw), "Minh Anh") || strings.Contains(string(raw), "reporter_id") {
		t.Fatalf("school staff response leaked reporter identity: %s", string(raw))
	}

	status, raw = env.doJSON(t, http.MethodPost, "/api/school/cases/"+created.ID+"/messages", staffAuth.Token, "", map[string]string{
		"body": "Nhà trường đã mời các em làm việc riêng theo hướng phục hồi, không công khai danh tính.",
	}, nil)
	assertStatus(t, status, http.StatusCreated, raw, "school staff restorative reply")

	env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status: ptr("pending_verification"),
	})
	closed := env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:         ptr("closed"),
		ResolutionNote: ptr("Đã gặp riêng hai phía, gỡ nhóm chat xấu và đặt lịch theo dõi sau 2 tuần."),
	})
	if closed.Status != "closed" || closed.ClosedAt == "" {
		t.Fatalf("expected closed case with closed_at, got %+v", closed)
	}
}

func TestTHPTAcutePhysicalThreatWitness15mRedSLAWebhookAndSSE(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THPT Lê Quý Đôn", "thpt", "LQD2026B", 180, 1440)
	counselor := env.CLIAddStaff(t, "tvv_lqd", "Counselor@123", school.School.ID, "TVV LQD", true)
	staff := env.CLIAddStaff(t, "bgh_lqd", "Staff@12345", school.School.ID, "BGH LQD", false)

	counselorAuth := env.login(t, counselor.User.Username, "Counselor@123")
	staffAuth := env.login(t, staff.User.Username, "Staff@12345")
	witness := env.registerStudent(t, school.InviteCode.Code, "nhan_chung_11b", "Student@123", "Khanh")

	sse := env.openSSE(t, counselorAuth.Token)

	created := env.createCase(t, witness.Token, createCaseRequest{
		IsWitness:        true,
		Category:         "physical_assault",
		ImminentDanger:   true,
		Description:      "Có nhóm đang vây đánh một bạn ở sân sau ngay bây giờ",
		IncidentLocation: "Sân sau khu thể chất",
		OccurredAt:       "2026-12-04T15:10:00+07:00",
	})
	if !created.IsWitness || created.Lane != "red" {
		t.Fatalf("expected is_witness=true and red lane, got %+v", created)
	}
	slaDelta := parseRFC3339(t, created.SLADueAt).Sub(parseRFC3339(t, created.CreatedAt))
	if slaDelta < 14*time.Minute || slaDelta > 16*time.Minute {
		t.Fatalf("expected 15m Red SLA, got %v", slaDelta)
	}

	hooks := env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	if hooks[0].CaseCode != created.CaseCode || hooks[0].Lane != "red" {
		t.Fatalf("unexpected Red webhook payload: %+v", hooks[0])
	}
	sse.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_created" && event.CaseID == created.ID && event.Lane == "red"
	})

	env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:            ptr("accepted"),
		AssignedTo:        ptr(counselor.User.ID),
		EscalatedToSchool: ptr(true),
	})

	var schoolQueue []apiCase
	status, raw := env.doJSON(t, http.MethodGet, "/api/school/cases", staffAuth.Token, "", nil, &schoolQueue)
	assertStatus(t, status, http.StatusOK, raw, "school sees escalated red witness case")
	if len(schoolQueue) != 1 || schoolQueue[0].ID != created.ID || !schoolQueue[0].IsWitness {
		t.Fatalf("expected 1 escalated witness red case, got %+v", schoolQueue)
	}

	env.patchCounselorCase(t, counselorAuth.Token, created.ID, counselorCasePatchRequest{
		Status:         ptr("closed"),
		ResolutionNote: ptr("Giáo viên trực đã can thiệp kịp thời tại sân sau và đảm bảo an toàn cho học sinh."),
	})
}

func TestUnder18SensitiveMediaNonStorageForcedRedAndLayer1ACrisis(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THCS Phan Châu Trinh", "thcs", "PCT2026C", 0, 0)
	counselor := env.CLIAddStaff(t, "tvv_pct", "Counselor@123", school.School.ID, "TVV PCT", true)
	counselorAuth := env.login(t, counselor.User.Username, "Counselor@123")
	student := env.registerStudent(t, school.InviteCode.Code, "stu_pct", "Student@123", "Linh")

	sse := env.openSSE(t, counselorAuth.Token)

	created := env.createCase(t, student.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Bị nhắn tin đe dọa trên mạng",
	})
	if created.Lane != "yellow" {
		t.Fatalf("expected initial yellow lane, got %q", created.Lane)
	}

	sensitiveBytes := []byte("under-18-explicit-image-binary-content")
	var attachment apiCaseAttachment
	status, raw := env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", student.Token, map[string]string{
		"sensitive_under_18": "true",
		"metadata_note":      "Tài khoản ẩn danh trên Telegram gửi ảnh đe dọa",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "evidence.jpg", ContentType: "image/jpeg", Data: sensitiveBytes},
	}, &attachment)
	assertStatus(t, status, http.StatusCreated, raw, "upload under-18 sensitive attachment")

	if attachment.FilePath != "" || !attachment.SensitiveUnder18 || attachment.SHA256Hash != sha256Hex(sensitiveBytes) {
		t.Fatalf("under-18 non-storage violated: %+v", attachment)
	}
	assertNoSensitiveMediaStored(t, env.DataDir, sensitiveBytes)

	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	sse.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_escalated" && event.CaseID == created.ID && event.Lane == "red"
	})

	var aiRes aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", student.Token, "", aiTurnRequest{
		Message: "Mình đang bị tống tiền ảnh nhạy cảm và không muốn sống nữa",
	}, &aiRes)
	assertStatus(t, status, http.StatusOK, raw, "AI crisis turn")
	if aiRes.Level != "red" || aiRes.Hotline != "111" || !aiRes.CreateRedCase || aiRes.BlockedBy != "precheck" {
		t.Fatalf("expected Layer-1A 111 crisis script, got %+v", aiRes)
	}
	if env.Gemini.CallCount() != 0 {
		t.Fatalf("expected 0 upstream Gemini calls on Layer-1A crisis, got %d", env.Gemini.CallCount())
	}
}

func TestAnonymous14DayMoodWHO5AIBreathingKAnonymityAndZeroPersistence(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THPT Trần Phú", "thpt", "TP2026D1", 0, 0)
	counselor := env.CLIAddStaff(t, "tvv_tp", "Counselor@123", school.School.ID, "TVV TP", true)
	counselorAuth := env.login(t, counselor.User.Username, "Counselor@123")

	for i := 0; i < 9; i++ {
		student := env.registerStudent(t, school.InviteCode.Code, fmt.Sprintf("tp_s_%d", i), "Student@123", "TP")
		status, raw := env.doJSON(t, http.MethodPost, "/api/checkins", student.Token, "", map[string]any{"mood_level": 4}, nil)
		assertStatus(t, status, http.StatusCreated, raw, "checkin")
	}

	var summary apiSchoolMoodSummary
	status, raw := env.doJSON(t, http.MethodGet, "/api/school/mood-summary?school_id="+school.School.ID+"&days=14", counselorAuth.Token, "", nil, &summary)
	assertStatus(t, status, http.StatusOK, raw, "mood summary at 9 students")
	if summary.SufficientSample || len(summary.Daily) != 0 {
		t.Fatalf("expected suppressed mood summary at 9 students, got %+v", summary)
	}

	focus := env.registerStudent(t, school.InviteCode.Code, "tp_focus", "Student@123", "Focus")
	var moodRes apiMoodCheckinResult
	for _, moodLevel := range []int{3, 2, 1} {
		status, raw = env.doJSON(t, http.MethodPost, "/api/checkins", focus.Token, "", map[string]any{
			"mood_level":  moodLevel,
			"context_tag": "ở trường",
		}, &moodRes)
		assertStatus(t, status, http.StatusCreated, raw, "focus checkin")
	}
	if !moodRes.SuggestSupport {
		t.Fatalf("expected suggest_support=true for declining focus student")
	}

	var whoRes apiWHO5Result
	status, raw = env.doJSON(t, http.MethodPost, "/api/assessments/who5", focus.Token, "", apiWHO5Input{
		Q1: 2, Q2: 2, Q3: 2, Q4: 2, Q5: 2,
	}, &whoRes)
	assertStatus(t, status, http.StatusCreated, raw, "focus WHO-5")
	if whoRes.Assessment.TotalScore != 10 || !whoRes.SuggestCounselor {
		t.Fatalf("expected score=10 suggest_counselor=true, got %+v", whoRes)
	}

	status, raw = env.doJSON(t, http.MethodGet, "/api/school/mood-summary?school_id="+school.School.ID+"&days=14", counselorAuth.Token, "", nil, &summary)
	assertStatus(t, status, http.StatusOK, raw, "mood summary at 10 students")
	if !summary.SufficientSample || summary.UniqueStudents != 10 || len(summary.Daily) != 1 {
		t.Fatalf("expected sufficient_sample=true with 10 unique students, got %+v", summary)
	}

	env.Gemini.SetNextReply("Cùng hít vào 4 giây và thở ra 6 giây nhé.")
	var ai1 aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", focus.Token, "", aiTurnRequest{
		SessionID: "pilot_ai_sess",
		Flow:      "breathing",
		Message:   "Mình đang thấy áp lực",
	}, &ai1)
	assertStatus(t, status, http.StatusOK, raw, "AI breathing turn 1")

	env.Gemini.SetNextReply("Bây giờ hãy nhìn 5 thứ quanh bạn nhé.")
	var ai2 aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", focus.Token, "", aiTurnRequest{
		SessionID: "pilot_ai_sess",
		Flow:      "grounding_54321",
		Message:   "Đỡ hơn một chút rồi",
	}, &ai2)
	assertStatus(t, status, http.StatusOK, raw, "AI grounding turn 2")
	if ai2.Turn != 2 {
		t.Fatalf("expected turn 2 before restart, got %d", ai2.Turn)
	}

	env.RestartServer(t)

	var checkins apiCheckinsList
	status, raw = env.doJSON(t, http.MethodGet, "/api/checkins", focus.Token, "", nil, &checkins)
	assertStatus(t, status, http.StatusOK, raw, "checkins persisted across restart")
	if len(checkins.Checkins) != 3 {
		t.Fatalf("expected 3 persisted checkins, got %d", len(checkins.Checkins))
	}

	env.Gemini.SetNextReply("Phiên mới hoàn toàn.")
	var aiAfter aiTurnResponse
	status, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", focus.Token, "", aiTurnRequest{
		SessionID: "pilot_ai_sess",
		Message:   "Chào lại",
	}, &aiAfter)
	assertStatus(t, status, http.StatusOK, raw, "AI turn after restart")
	if aiAfter.Turn != 1 {
		t.Fatalf("expected AI turn reset to 1 (zero DB persistence), got %d", aiAfter.Turn)
	}
}

func TestMultiSchoolPilotCLIWALRBACAndSessionRevocation(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	schoolA := env.CLIAddSchool(t, "THCS School Alpha", "thcs", "ALPHA111", 0, 0)
	counselorA := env.CLIAddStaff(t, "c_alpha", "Pass@123", schoolA.School.ID, "TVV Alpha", true)
	counselorAAuth := env.login(t, counselorA.User.Username, "Pass@123")

	schoolB := env.CLIAddSchool(t, "THPT School Beta", "thpt", "BETA1111", 0, 0)
	counselorB := env.CLIAddStaff(t, "c_beta", "Pass@123", schoolB.School.ID, "TVV Beta", true)
	counselorBoth := env.CLIUserCreate(t, "c_both", "Pass@123", "TVV Both", "counselor", "")
	env.CLICounselorAssign(t, counselorBoth.User.Username, schoolA.School.ID, schoolB.School.ID)
	staffB := env.CLIAddStaff(t, "st_beta", "Pass@123", schoolB.School.ID, "Staff Beta", false)

	counselorBAuth := env.login(t, counselorB.User.Username, "Pass@123")
	counselorBothAuth := env.login(t, counselorBoth.User.Username, "Pass@123")
	staffBAuth := env.login(t, staffB.User.Username, "Pass@123")

	sseA := env.openSSE(t, counselorAAuth.Token)
	sseBoth := env.openSSE(t, counselorBothAuth.Token)

	studentA := env.registerStudent(t, schoolA.InviteCode.Code, "stu_alpha", "Pass@123", "A")
	studentB := env.registerStudent(t, schoolB.InviteCode.Code, "stu_beta", "Pass@123", "B")

	redA := env.createCase(t, studentA.Token, createCaseRequest{Category: "self_harm", ImminentDanger: true})
	redB := env.createCase(t, studentB.Token, createCaseRequest{Category: "physical_assault", ImminentDanger: true})

	sseA.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_created" && event.CaseID == redA.ID
	})
	sseA.AssertNoEvent(t, 300*time.Millisecond, func(event apiCaseEvent) bool {
		return event.CaseID == redB.ID
	})
	sseBoth.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_created" && event.CaseID == redA.ID
	})
	sseBoth.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "red_case_created" && event.CaseID == redB.ID
	})

	status, raw := env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+redA.ID, counselorBAuth.Token, "", nil, nil)
	assertStatus(t, status, http.StatusForbidden, raw, "counselor B forbidden on school A case")

	env.patchCounselorCase(t, counselorBAuth.Token, redB.ID, counselorCasePatchRequest{
		EscalatedToSchool: ptr(true),
	})
	var staffQueue []apiCase
	status, raw = env.doJSON(t, http.MethodGet, "/api/school/cases", staffBAuth.Token, "", nil, &staffQueue)
	assertStatus(t, status, http.StatusOK, raw, "staff B escalated queue")
	if len(staffQueue) != 1 || staffQueue[0].ID != redB.ID {
		t.Fatalf("expected only redB for staff B, got %+v", staffQueue)
	}

	env.CLIUserResetPassword(t, staffB.User.Username, "NewPass@999")
	status, raw = env.doJSON(t, http.MethodGet, "/api/school/cases", staffBAuth.Token, "", nil, nil)
	assertStatus(t, status, http.StatusUnauthorized, raw, "revoked staff B token after reset-password")
	_ = env.login(t, staffB.User.Username, "NewPass@999")
}
