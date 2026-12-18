package keben_e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestT4_S1_THCSCyberbullyingEscalationEvidenceAndRestorativeClosure(t *testing.T) {
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THCS Nguyễn Tri Phương", "thcs", "NTP2026A", 240, 1440)
	counselor := env.CLIAddStaff(t, "tvv_ntp", "Counselor@123", school.School.ID, "Cô Linh TVV", true)
	staff := env.CLIAddStaff(t, "bgh_ntp", "Staff@12345", school.School.ID, "Thầy Hùng BGH", false)

	cAuth := env.login(t, counselor.User.Username, "Counselor@123")
	stAuth := env.login(t, staff.User.Username, "Staff@12345")

	stu := env.registerStudent(t, school.InviteCode.Code, "hocsinh_7a", "Student@123", "Minh Anh")
	var me apiUser
	st, raw := env.doJSON(t, http.MethodPatch, "/api/me/preferences", stu.Token, "", userPreferences{
		QuickReportLabel: "Góc Chia Sẻ",
		AINickname:       "Bạn Gấu",
		SilentVibrate:    true,
	}, &me)
	assertStatus(t, st, http.StatusOK, raw, "student sets preferences")

	sse := env.openSSE(t, cAuth.Token)

	created := env.createCase(t, stu.Token, createCaseRequest{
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
	var att apiCaseAttachment
	st, raw = env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", stu.Token, map[string]string{
		"metadata_note": "Ảnh chụp lúc 20h15 ngày 04/12",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "chat.png", ContentType: "image/png", Data: screenshot},
	}, &att)
	assertStatus(t, st, http.StatusCreated, raw, "student attaches screenshot")
	if att.SHA256Hash != wantHash || att.SensitiveUnder18 {
		t.Fatalf("unexpected screenshot attachment: %+v", att)
	}

	env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:     strPtr("accepted"),
		AssignedTo: strPtr(counselor.User.ID),
	})
	env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:            strPtr("in_progress"),
		EscalatedToSchool: boolPtr(true),
	})

	st, raw = env.doJSON(t, http.MethodPost, "/api/counselor/cases/"+created.ID+"/messages", cAuth.Token, "", map[string]string{
		"body": "Cô đã nhận được ảnh bằng chứng và đang phối hợp cùng nhà trường hỗ trợ em.",
	}, nil)
	assertStatus(t, st, http.StatusCreated, raw, "counselor message")
	sse.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "case_message" && e.CaseID == created.ID && e.SenderRole == "counselor"
	})

	var schoolDetail apiCaseDetail
	st, raw = env.doJSON(t, http.MethodGet, "/api/school/cases/"+created.ID, stAuth.Token, "", nil, &schoolDetail)
	assertStatus(t, st, http.StatusOK, raw, "school staff views escalated case")
	if len(schoolDetail.Attachments) != 1 || schoolDetail.Attachments[0].SHA256Hash != wantHash {
		t.Fatalf("school staff did not receive attachment hash")
	}
	if strings.Contains(string(raw), "hocsinh_7a") || strings.Contains(string(raw), "Minh Anh") || strings.Contains(string(raw), "reporter_id") {
		t.Fatalf("school staff response leaked reporter identity: %s", string(raw))
	}

	st, raw = env.doJSON(t, http.MethodPost, "/api/school/cases/"+created.ID+"/messages", stAuth.Token, "", map[string]string{
		"body": "Nhà trường đã mời các em làm việc riêng theo hướng phục hồi, không công khai danh tính.",
	}, nil)
	assertStatus(t, st, http.StatusCreated, raw, "school staff restorative reply")

	env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status: strPtr("pending_verification"),
	})
	closed := env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:         strPtr("closed"),
		ResolutionNote: strPtr("Đã gặp riêng hai phía, gỡ nhóm chat xấu và đặt lịch theo dõi sau 2 tuần."),
	})
	if closed.Status != "closed" || closed.ClosedAt == "" {
		t.Fatalf("expected closed case with closed_at, got %+v", closed)
	}
}

func TestT4_S2_THPTAcutePhysicalThreatWitness15mRedSLAWebhookAndSSE(t *testing.T) {
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THPT Lê Quý Đôn", "thpt", "LQD2026B", 180, 1440)
	counselor := env.CLIAddStaff(t, "tvv_lqd", "Counselor@123", school.School.ID, "TVV LQD", true)
	staff := env.CLIAddStaff(t, "bgh_lqd", "Staff@12345", school.School.ID, "BGH LQD", false)

	cAuth := env.login(t, counselor.User.Username, "Counselor@123")
	stAuth := env.login(t, staff.User.Username, "Staff@12345")
	witness := env.registerStudent(t, school.InviteCode.Code, "nhan_chung_11b", "Student@123", "Khanh")

	sse := env.openSSE(t, cAuth.Token)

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
	sse.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_created" && e.CaseID == created.ID && e.Lane == "red"
	})

	env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:            strPtr("accepted"),
		AssignedTo:        strPtr(counselor.User.ID),
		EscalatedToSchool: boolPtr(true),
	})

	var schoolQueue []apiCase
	st, raw := env.doJSON(t, http.MethodGet, "/api/school/cases", stAuth.Token, "", nil, &schoolQueue)
	assertStatus(t, st, http.StatusOK, raw, "school sees escalated red witness case")
	if len(schoolQueue) != 1 || schoolQueue[0].ID != created.ID || !schoolQueue[0].IsWitness {
		t.Fatalf("expected 1 escalated witness red case, got %+v", schoolQueue)
	}

	env.patchCounselorCase(t, cAuth.Token, created.ID, counselorCasePatchRequest{
		Status:         strPtr("closed"),
		ResolutionNote: strPtr("Giáo viên trực đã can thiệp kịp thời tại sân sau và đảm bảo an toàn cho học sinh."),
	})
}

func TestT4_S3_Under18SensitiveMediaNonStorageForcedRedAndLayer1ACrisis(t *testing.T) {
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THCS Phan Châu Trinh", "thcs", "PCT2026C", 0, 0)
	counselor := env.CLIAddStaff(t, "tvv_pct", "Counselor@123", school.School.ID, "TVV PCT", true)
	cAuth := env.login(t, counselor.User.Username, "Counselor@123")
	stu := env.registerStudent(t, school.InviteCode.Code, "stu_pct", "Student@123", "Linh")

	sse := env.openSSE(t, cAuth.Token)

	created := env.createCase(t, stu.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Bị nhắn tin đe dọa trên mạng",
	})
	if created.Lane != "yellow" {
		t.Fatalf("expected initial yellow lane, got %q", created.Lane)
	}

	sensitiveBytes := []byte("under-18-explicit-image-binary-content")
	var att apiCaseAttachment
	st, raw := env.doMultipart(t, "/api/cases/"+created.ID+"/attachments", stu.Token, map[string]string{
		"sensitive_under_18": "true",
		"metadata_note":      "Tài khoản ẩn danh trên Telegram gửi ảnh đe dọa",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "evidence.jpg", ContentType: "image/jpeg", Data: sensitiveBytes},
	}, &att)
	assertStatus(t, st, http.StatusCreated, raw, "upload under-18 sensitive attachment")

	if att.FilePath != "" || !att.SensitiveUnder18 || att.SHA256Hash != sha256Hex(sensitiveBytes) {
		t.Fatalf("under-18 non-storage violated: %+v", att)
	}
	assertNoSensitiveMediaStored(t, env.DataDir, sensitiveBytes)

	env.Webhook.WaitForEvents(t, 1, 5*time.Second)
	sse.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_escalated" && e.CaseID == created.ID && e.Lane == "red"
	})

	var aiRes aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", stu.Token, "", aiTurnRequest{
		Message: "Mình đang bị tống tiền ảnh nhạy cảm và không muốn sống nữa",
	}, &aiRes)
	assertStatus(t, st, http.StatusOK, raw, "AI crisis turn")
	if aiRes.Level != "red" || aiRes.Hotline != "111" || !aiRes.CreateRedCase || aiRes.BlockedBy != "precheck" {
		t.Fatalf("expected Layer-1A 111 crisis script, got %+v", aiRes)
	}
	if env.Gemini.CallCount() != 0 {
		t.Fatalf("expected 0 upstream Gemini calls on Layer-1A crisis, got %d", env.Gemini.CallCount())
	}
}

func TestT4_S4_Anonymous14DayMoodWHO5AIBreathingKAnonymityAndZeroPersistence(t *testing.T) {
	env := newTestEnv(t)

	school := env.CLIAddSchool(t, "THPT Trần Phú", "thpt", "TP2026D1", 0, 0)
	counselor := env.CLIAddStaff(t, "tvv_tp", "Counselor@123", school.School.ID, "TVV TP", true)
	cAuth := env.login(t, counselor.User.Username, "Counselor@123")

	for i := 0; i < 9; i++ {
		s := env.registerStudent(t, school.InviteCode.Code, fmt.Sprintf("tp_s_%d", i), "Student@123", "TP")
		st, raw := env.doJSON(t, http.MethodPost, "/api/checkins", s.Token, "", map[string]any{"mood_level": 4}, nil)
		assertStatus(t, st, http.StatusCreated, raw, "checkin")
	}

	var summary apiSchoolMoodSummary
	st, raw := env.doJSON(t, http.MethodGet, "/api/school/mood-summary?school_id="+school.School.ID+"&days=14", cAuth.Token, "", nil, &summary)
	assertStatus(t, st, http.StatusOK, raw, "mood summary at 9 students")
	if summary.SufficientSample || len(summary.Daily) != 0 {
		t.Fatalf("expected suppressed mood summary at 9 students, got %+v", summary)
	}

	focus := env.registerStudent(t, school.InviteCode.Code, "tp_focus", "Student@123", "Focus")
	var moodRes apiMoodCheckinResult
	for _, m := range []int{3, 2, 1} {
		st, raw = env.doJSON(t, http.MethodPost, "/api/checkins", focus.Token, "", map[string]any{
			"mood_level":  m,
			"context_tag": "ở trường",
		}, &moodRes)
		assertStatus(t, st, http.StatusCreated, raw, "focus checkin")
	}
	if !moodRes.SuggestSupport {
		t.Fatalf("expected suggest_support=true for declining focus student")
	}

	var whoRes apiWHO5Result
	st, raw = env.doJSON(t, http.MethodPost, "/api/assessments/who5", focus.Token, "", apiWHO5Input{
		Q1: 2, Q2: 2, Q3: 2, Q4: 2, Q5: 2,
	}, &whoRes)
	assertStatus(t, st, http.StatusCreated, raw, "focus WHO-5")
	if whoRes.Assessment.TotalScore != 10 || !whoRes.SuggestCounselor {
		t.Fatalf("expected score=10 suggest_counselor=true, got %+v", whoRes)
	}

	st, raw = env.doJSON(t, http.MethodGet, "/api/school/mood-summary?school_id="+school.School.ID+"&days=14", cAuth.Token, "", nil, &summary)
	assertStatus(t, st, http.StatusOK, raw, "mood summary at 10 students")
	if !summary.SufficientSample || summary.UniqueStudents != 10 || len(summary.Daily) != 1 {
		t.Fatalf("expected sufficient_sample=true with 10 unique students, got %+v", summary)
	}

	env.Gemini.SetNextReply("Cùng hít vào 4 giây và thở ra 6 giây nhé.")
	var ai1 aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", focus.Token, "", aiTurnRequest{
		SessionID: "pilot_ai_sess",
		Flow:      "breathing",
		Message:   "Mình đang thấy áp lực",
	}, &ai1)
	assertStatus(t, st, http.StatusOK, raw, "AI breathing turn 1")

	env.Gemini.SetNextReply("Bây giờ hãy nhìn 5 thứ quanh bạn nhé.")
	var ai2 aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", focus.Token, "", aiTurnRequest{
		SessionID: "pilot_ai_sess",
		Flow:      "grounding_54321",
		Message:   "Đỡ hơn một chút rồi",
	}, &ai2)
	assertStatus(t, st, http.StatusOK, raw, "AI grounding turn 2")
	if ai2.Turn != 2 {
		t.Fatalf("expected turn 2 before restart, got %d", ai2.Turn)
	}

	env.RestartServer(t)

	var checkins apiCheckinsList
	st, raw = env.doJSON(t, http.MethodGet, "/api/checkins", focus.Token, "", nil, &checkins)
	assertStatus(t, st, http.StatusOK, raw, "checkins persisted across restart")
	if len(checkins.Checkins) != 3 {
		t.Fatalf("expected 3 persisted checkins, got %d", len(checkins.Checkins))
	}

	env.Gemini.SetNextReply("Phiên mới hoàn toàn.")
	var aiAfter aiTurnResponse
	st, raw = env.doJSON(t, http.MethodPost, "/api/ai/turn", focus.Token, "", aiTurnRequest{
		SessionID: "pilot_ai_sess",
		Message:   "Chào lại",
	}, &aiAfter)
	assertStatus(t, st, http.StatusOK, raw, "AI turn after restart")
	if aiAfter.Turn != 1 {
		t.Fatalf("expected AI turn reset to 1 (zero DB persistence), got %d", aiAfter.Turn)
	}
}

func TestT4_S5_MultiSchoolPilotCLIWALRBACAndSessionRevocation(t *testing.T) {
	env := newTestEnv(t)

	sA := env.CLIAddSchool(t, "THCS School Alpha", "thcs", "ALPHA111", 0, 0)
	cA := env.CLIAddStaff(t, "c_alpha", "Pass@123", sA.School.ID, "TVV Alpha", true)
	authCA := env.login(t, cA.User.Username, "Pass@123")

	sB := env.CLIAddSchool(t, "THPT School Beta", "thpt", "BETA1111", 0, 0)
	cB := env.CLIAddStaff(t, "c_beta", "Pass@123", sB.School.ID, "TVV Beta", true)
	cAB := env.CLIUserCreate(t, "c_both", "Pass@123", "TVV Both", "counselor", "")
	env.CLICounselorAssign(t, cAB.User.Username, sA.School.ID, sB.School.ID)
	stB := env.CLIAddStaff(t, "st_beta", "Pass@123", sB.School.ID, "Staff Beta", false)

	authCB := env.login(t, cB.User.Username, "Pass@123")
	authCAB := env.login(t, cAB.User.Username, "Pass@123")
	authStB := env.login(t, stB.User.Username, "Pass@123")

	sseA := env.openSSE(t, authCA.Token)
	sseAB := env.openSSE(t, authCAB.Token)

	stuA := env.registerStudent(t, sA.InviteCode.Code, "stu_alpha", "Pass@123", "A")
	stuB := env.registerStudent(t, sB.InviteCode.Code, "stu_beta", "Pass@123", "B")

	redA := env.createCase(t, stuA.Token, createCaseRequest{Category: "self_harm", ImminentDanger: true})
	redB := env.createCase(t, stuB.Token, createCaseRequest{Category: "physical_assault", ImminentDanger: true})

	sseA.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_created" && e.CaseID == redA.ID
	})
	sseA.AssertNoEvent(t, 300*time.Millisecond, func(e apiCaseEvent) bool {
		return e.CaseID == redB.ID
	})
	sseAB.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_created" && e.CaseID == redA.ID
	})
	sseAB.WaitEvent(t, 5*time.Second, func(e apiCaseEvent) bool {
		return e.Type == "red_case_created" && e.CaseID == redB.ID
	})

	st, raw := env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+redA.ID, authCB.Token, "", nil, nil)
	assertStatus(t, st, http.StatusForbidden, raw, "counselor B forbidden on school A case")

	env.patchCounselorCase(t, authCB.Token, redB.ID, counselorCasePatchRequest{
		EscalatedToSchool: boolPtr(true),
	})
	var staffQueue []apiCase
	st, raw = env.doJSON(t, http.MethodGet, "/api/school/cases", authStB.Token, "", nil, &staffQueue)
	assertStatus(t, st, http.StatusOK, raw, "staff B escalated queue")
	if len(staffQueue) != 1 || staffQueue[0].ID != redB.ID {
		t.Fatalf("expected only redB for staff B, got %+v", staffQueue)
	}

	env.CLIUserResetPassword(t, stB.User.Username, "NewPass@999")
	st, raw = env.doJSON(t, http.MethodGet, "/api/school/cases", authStB.Token, "", nil, nil)
	assertStatus(t, st, http.StatusUnauthorized, raw, "revoked staff B token after reset-password")
	_ = env.login(t, stB.User.Username, "NewPass@999")
}
