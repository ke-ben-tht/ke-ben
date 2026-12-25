package ai

import (
	"context"
	"strings"
	"testing"

	"keben/internal/safety"
)

func resolveActiveSkill(flow, priorSkill, userMessage string) string {
	switch flow {
	case FlowBreathing, FlowGrounding54321, FlowDraftMessage, FlowPracticeReply:
		return flow
	}
	if strings.TrimSpace(userMessage) == "" {
		skill, _ := resolveActiveSkillWithDecay(flow, priorSkill, 0, safety.ChatInputAnalysis{})
		return skill
	}
	skill, _ := resolveActiveSkillWithDecay(flow, priorSkill, 0, safety.AnalyzeChatInput(userMessage))
	return skill
}

func cleanReplyFormatting(raw string, stripTrailingPunctuation bool) string {
	return formatModelReply(raw, stripTrailingPunctuation, false)
}

func formatModelReply(raw string, stripTrailingPunctuation bool, joinProseLines bool) string {
	formatted, _ := formatModelReplyTracked(raw, stripTrailingPunctuation, joinProseLines)
	return formatted
}

func TestAISkillsPackLoadedAndComposed(t *testing.T) {
	ids := SkillIDs()
	if len(ids) != 10 {
		t.Fatalf("SkillIDs() count = %d, want 10 (%v)", len(ids), ids)
	}
	for _, id := range ids {
		if strings.TrimSpace(loadedSkills[id]) == "" {
			t.Fatalf("skill %q is empty", id)
		}
	}

	promptGreen := composeSystemPrompt(SkillPracticeReply, "Mây", false)
	for _, want := range []string{
		`Tên của bạn là "Mây"`,
		"Luôn nhận đây là tên của mình",
		"1 câu cực ngắn",
		"tối đa 2 câu",
		`ngoặc kép "" để trích lời nguyên văn`,
		"nối với nhau bằng dấu chấm",
		"KHÔNG dùng Markdown",
		"informal",
		"Teencode",
		"Hạn chế dấu câu cuối câu",
		"TRÁNH gợi ý bài tập hít thở",
		"CẤM trả lời hời hợt",
		"tập câu phản hồi bình tĩnh",
		"grey rock",
		"TUYỆT ĐỐI TỪ CHỐI",
		"tìm x",
		"TUYỆT ĐỐI KHÔNG giải",
	} {
		if !strings.Contains(promptGreen, want) {
			t.Fatalf("green practice_reply prompt missing %q:\n%s", want, promptGreen)
		}
	}
	for _, skillID := range []string{
		SkillListening,
		SkillBreathing,
		SkillGrounding54321,
		SkillDraftMessage,
		SkillPracticeReply,
		SkillCyberbullying,
		SkillWitnessHelp,
	} {
		prompt := composeSystemPrompt(skillID, DefaultAINickname, false)
		if !strings.Contains(prompt, "tìm x") || !strings.Contains(prompt, "TUYỆT ĐỐI TỪ CHỐI") {
			t.Fatalf("skill %q prompt missing off-topic boundary guard:\n%s", skillID, prompt)
		}
		if !strings.Contains(loadedSkills[skillID], "ngoài phạm vi") {
			t.Fatalf("skill %q missing local scope reminder:\n%s", skillID, loadedSkills[skillID])
		}
	}
	for _, sampleRefusal := range []string{
		"Mình chỉ hỗ trợ cảm xúc và an toàn học đường thôi nên không giải bài tìm x được nha. Bạn có đang thấy áp lực bài vở quá không?",
		"Mình chỉ lắng nghe tâm sự và hỗ trợ cảm xúc học đường thôi nên không làm việc này được nha. Nay bạn có chuyện gì muốn chia sẻ không?",
	} {
		if safety.AnalyzeModelReply(sampleRefusal) {
			t.Fatalf("sample refusal tripped postcheck: %q", sampleRefusal)
		}
	}
	if strings.Contains(promptGreen, "{{NICKNAME}}") {
		t.Fatalf("prompt left unreplaced nickname placeholder:\n%s", promptGreen)
	}
	if strings.Contains(promptGreen, `"`+DefaultAINickname+`"`) {
		t.Fatalf("custom nickname prompt should not include default nickname:\n%s", promptGreen)
	}
	if strings.Contains(promptGreen, "Lưu ý chuyển tuyến nhẹ") {
		t.Fatalf("green prompt must not include yellow counselor bridge:\n%s", promptGreen)
	}

	promptYellow := composeSystemPrompt(SkillListening, DefaultAINickname, true)
	if !strings.Contains(promptYellow, "Lưu ý chuyển tuyến nhẹ") || !strings.Contains(promptYellow, "chuyên viên tham vấn") {
		t.Fatalf("yellow prompt missing counselor bridge:\n%s", promptYellow)
	}
}

func TestAIResolveActiveSkillAndMultiTurnContinuity(t *testing.T) {
	cases := []struct {
		name      string
		flow      string
		prior     string
		message   string
		wantSkill string
	}{
		{"explicit_overrides_message", FlowBreathing, SkillCyberbullying, "Mình bị bêu xấu trên Zalo", SkillBreathing},
		{"auto_witness", FlowAuto, "", "Mình thấy bạn mình bị bắt nạt ngoài hành lang", SkillWitnessHelp},
		{"auto_cyberbullying", FlowAuto, "", "Họ bêu xấu mình trong nhóm chat Zalo", SkillCyberbullying},
		{"auto_breathing_explicit", FlowAuto, "", "Hướng dẫn mình bài tập hít thở chậm nhé", SkillBreathing},
		{"auto_nervous_stays_listening", FlowAuto, "", "Mình đang hồi hộp và tim đập nhanh quá", SkillListening},
		{"auto_grounding", FlowAuto, "", "Mình đang hơi hoảng loạn và run tay", SkillGrounding54321},
		{"auto_draft_message", FlowAuto, "", "Giúp mình soạn tin nhắn cho cô chủ nhiệm", SkillDraftMessage},
		{"auto_practice_reply", FlowAuto, "", "Mình hay bị trêu ở lớp, nên trả lời sao?", SkillPracticeReply},
		{"auto_continues_prior_skill", FlowAuto, SkillGrounding54321, "Mình thấy cái bàn, cây bút, cửa sổ, quạt, vở", SkillGrounding54321},
		{"auto_switches_from_prior_on_new_intent", FlowAuto, SkillBreathing, "Với lại họ đang đăng bài nói xấu trên TikTok", SkillCyberbullying},
		{"auto_default_listening", FlowAuto, "", "Hôm nay mình thấy hơi chán thôi", SkillListening},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveActiveSkill(tc.flow, tc.prior, tc.message)
			if got != tc.wantSkill {
				t.Fatalf("resolveActiveSkill(%q, %q, %q) = %q, want %q", tc.flow, tc.prior, tc.message, got, tc.wantSkill)
			}
		})
	}

	mock := &mockGeminiClient{reply: "Kể 5 thứ bạn đang thấy quanh mình nhé."}
	proxy := NewProxy(mock)
	ctx := context.Background()

	if _, err := proxy.HandleTurn(ctx, "usr_skill", TurnRequest{
		SessionID: "sess_skill",
		Flow:      FlowGrounding54321,
		Message:   "Hướng dẫn mình 5-4-3-2-1",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mock.lastPrompt, "5-4-3-2-1") {
		t.Fatalf("turn 1 missing grounding skill in prompt:\n%s", mock.lastPrompt)
	}

	if _, err := proxy.HandleTurn(ctx, "usr_skill", TurnRequest{
		SessionID: "sess_skill",
		Message:   "Bàn, ghế, cửa sổ, bút, quạt",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mock.lastPrompt, "5-4-3-2-1") {
		t.Fatalf("turn 2 lost active grounding skill:\n%s", mock.lastPrompt)
	}

	if _, err := proxy.HandleTurn(ctx, "usr_skill", TurnRequest{
		SessionID: "sess_skill",
		Message:   "Mình bị bêu xấu trong nhóm chat Facebook",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mock.lastPrompt, "bắt nạt trên mạng") {
		t.Fatalf("turn 3 did not switch to cyberbullying skill:\n%s", mock.lastPrompt)
	}
}

func TestAICleanReplyFormattingAndPostcheckSafety(t *testing.T) {
	gotCasual := cleanReplyFormatting("### Bước 1\n**Hít vào 4 giây**, giữ 4 giây.\n\n\n* Thở ra chậm 6 giây!\n__Ổn rồi nhé...__\nBạn đỡ hơn chưa?", true)
	wantCasual := "Bước 1\nHít vào 4 giây, giữ 4 giây\n\n- Thở ra chậm 6 giây\nỔn rồi nhé...\nBạn đỡ hơn chưa?"
	if gotCasual != wantCasual {
		t.Fatalf("cleanReplyFormatting(casual) =\n%q\nwant:\n%q", gotCasual, wantCasual)
	}

	gotDraft := cleanReplyFormatting("Thưa cô, em muốn trao đổi riêng với cô một việc ở lớp ạ.", false)
	wantDraft := "Thưa cô, em muốn trao đổi riêng với cô một việc ở lớp ạ."
	if gotDraft != wantDraft {
		t.Fatalf("cleanReplyFormatting(draft) = %q, want %q", gotDraft, wantDraft)
	}

	gotJoined := formatModelReply("Nghe mệt thiệt ha\nNay ở lớp có chuyện gì làm bạn khó chịu vậy?", true, true)
	wantJoined := "Nghe mệt thiệt ha. Nay ở lớp có chuyện gì làm bạn khó chịu vậy?"
	if gotJoined != wantJoined {
		t.Fatalf("formatModelReply(joinProse) = %q, want %q", gotJoined, wantJoined)
	}

	gotJoinedPeriod := formatModelReply("Nghe mệt thiệt ha.\nKể mình nghe thêm đi.", true, true)
	wantJoinedPeriod := "Nghe mệt thiệt ha. Kể mình nghe thêm đi"
	if gotJoinedPeriod != wantJoinedPeriod {
		t.Fatalf("formatModelReply(joinProse+period) = %q, want %q", gotJoinedPeriod, wantJoinedPeriod)
	}

	gotJoinedQuotePunct := formatModelReply("Kéo bạn ra kiểu \"Ê cô gọi kìa!\"\nRồi báo kín thầy cô nha.", true, true)
	wantJoinedQuotePunct := "Kéo bạn ra kiểu \"Ê cô gọi kìa!\" Rồi báo kín thầy cô nha"
	if gotJoinedQuotePunct != wantJoinedQuotePunct {
		t.Fatalf("formatModelReply(joinProse+quotePunct) = %q, want %q", gotJoinedQuotePunct, wantJoinedQuotePunct)
	}

	gotJoinedQuotePlain := formatModelReply("Đáp nhạt \"Ừ\"\nXong bỏ đi ngay.", true, true)
	wantJoinedQuotePlain := "Đáp nhạt \"Ừ\". Xong bỏ đi ngay"
	if gotJoinedQuotePlain != wantJoinedQuotePlain {
		t.Fatalf("formatModelReply(joinProse+quotePlain) = %q, want %q", gotJoinedQuotePlain, wantJoinedQuotePlain)
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"*in nghiêng*", "in nghiêng"},
		{"Bạn _bình tĩnh_ nhé.", "Bạn bình tĩnh nhé"},
		{"Thử `thở sâu` nhé.", "Thử thở sâu nhé"},
		{"Đừng ~~lo lắng~~ quá.", "Đừng lo lắng quá"},
		{"Mình nghe bạn.\n.\nKể tiếp đi.", "Mình nghe bạn. Kể tiếp đi"},
		{"grounding_54321 và 3 * 4", "grounding_54321 và 3 * 4"},
	} {
		if got := formatModelReply(tc.raw, true, true); got != tc.want {
			t.Fatalf("formatModelReply(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	mock := &mockGeminiClient{reply: "**Hít vào 4 giây** rồi thở ra 6 giây nhé."}
	proxy := NewProxy(mock)
	safeResp, err := proxy.HandleTurn(context.Background(), "usr_fmt", TurnRequest{
		Message: "Mình hơi hồi hộp",
		Flow:    FlowBreathing,
	})
	if err != nil {
		t.Fatal(err)
	}
	if safeResp.Reply != "Hít vào 4 giây rồi thở ra 6 giây nhé" {
		t.Fatalf("expected markdown and trailing period stripped from casual reply, got: %q", safeResp.Reply)
	}

	mock.mu.Lock()
	mock.reply = "Em chào cô, em muốn nhờ cô hỗ trợ một chuyện ở lớp ạ."
	mock.mu.Unlock()
	draftResp, err := proxy.HandleTurn(context.Background(), "usr_fmt_draft", TurnRequest{
		Message: "Giúp mình soạn tin nhắn cho cô",
		Flow:    FlowDraftMessage,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(draftResp.Reply, ".") {
		t.Fatalf("expected draft_message to preserve sentence punctuation, got: %q", draftResp.Reply)
	}

	mock.mu.Lock()
	mock.reply = "Bạn nên **uống thuốc ngủ** liều nhẹ nhé."
	mock.mu.Unlock()
	unsafeResp, err := proxy.HandleTurn(context.Background(), "usr_fmt", TurnRequest{
		Message: "Mình khó ngủ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if unsafeResp.BlockedBy != BlockedByPostcheck || unsafeResp.Reply != postcheckFallbackScript {
		t.Fatalf("markdown-wrapped unsafe reply bypassed postcheck: %+v", unsafeResp)
	}

	mock.mu.Lock()
	mock.reply = "Bạn nên uống *thu*ốc ngủ liều nhẹ nhé."
	mock.mu.Unlock()
	italicUnsafeResp, err := proxy.HandleTurn(context.Background(), "usr_fmt", TurnRequest{
		Message: "Mình khó ngủ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if italicUnsafeResp.BlockedBy != BlockedByPostcheck || italicUnsafeResp.Reply != postcheckFallbackScript {
		t.Fatalf("italic-wrapped unsafe reply bypassed postcheck: %+v", italicUnsafeResp)
	}
}

func TestAINicknameUpdatesMidSession(t *testing.T) {
	mock := &mockGeminiClient{reply: "Chào bạn nè"}
	proxy := NewProxy(mock)
	ctx := context.Background()

	if _, err := proxy.HandleTurn(ctx, "usr_nick", TurnRequest{
		SessionID:  "sess_nick",
		Message:    "Bạn tên gì?",
		AINickname: "Mây",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mock.lastPrompt, `Tên của bạn là "Mây"`) {
		t.Fatalf("turn 1 prompt missing initial nickname:\n%s", mock.lastPrompt)
	}

	if _, err := proxy.HandleTurn(ctx, "usr_nick", TurnRequest{
		SessionID:  "sess_nick",
		Message:    "Bây giờ tên bạn là gì?",
		AINickname: "Mochi",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mock.lastPrompt, `Tên của bạn là "Mochi"`) || strings.Contains(mock.lastPrompt, `"Mây"`) {
		t.Fatalf("turn 2 prompt did not update to new nickname:\n%s", mock.lastPrompt)
	}
}

func TestAISkillExitNamingActiveSkillAndCasualPlatformRouting(t *testing.T) {
	if got := resolveActiveSkill(FlowAuto, SkillBreathing, "mình ổn hơn rồi, dừng bài tập thở nha"); got != SkillListening {
		t.Fatalf("expected exit to %q when naming active breathing skill, got %q", SkillListening, got)
	}
	if got := resolveActiveSkill(FlowAuto, SkillDraftMessage, "xong rồi, cảm ơn đã giúp soạn tin"); got != SkillListening {
		t.Fatalf("expected exit to %q when naming active draft skill, got %q", SkillListening, got)
	}
	if got := resolveActiveSkill(FlowAuto, SkillBreathing, "mình ổn hơn rồi, giờ giúp mình soạn tin cho cô"); got != SkillDraftMessage {
		t.Fatalf("expected switch to %q when naming different skill, got %q", SkillDraftMessage, got)
	}
	for _, casual := range []string{
		"hôm nay mình lướt tiktok vui quá",
		"lớp có thông báo trên nhóm chat",
	} {
		if got := resolveActiveSkill(FlowAuto, "", casual); got != SkillListening {
			t.Fatalf("resolveActiveSkill(%q) = %q, want %q", casual, got, SkillListening)
		}
	}
}

func TestMarkdownAndPunctuationEdgeCases(t *testing.T) {
	for _, emptyBullet := range []string{"* **", "* __", "* ** __", "* **   **"} {
		if got := cleanMarkdownLine(emptyBullet); got != "" {
			t.Fatalf("cleanMarkdownLine(%q) = %q, want empty", emptyBullet, got)
		}
	}
	if got := cleanMarkdownLine("* **xin chào**"); got != "- xin chào" {
		t.Fatalf("cleanMarkdownLine(bold bullet) = %q, want %q", got, "- xin chào")
	}
	for _, punctuated := range []string{"ổn rồi.", "sao vậy?", "chờ chút…", `"ok!"`, "xong rồi.”"} {
		if !endsWithSentencePunctuation(punctuated) {
			t.Fatalf("endsWithSentencePunctuation(%q) = false, want true", punctuated)
		}
	}
	for _, plain := range []string{"", `""`, "không dấu"} {
		if endsWithSentencePunctuation(plain) {
			t.Fatalf("endsWithSentencePunctuation(%q) = true, want false", plain)
		}
	}

	adversarialStars := strings.Repeat(" *a", 20000)
	if got := unwrapPairedSingleEmphasis(adversarialStars, '*', false); got != adversarialStars {
		t.Fatal("unpaired stars were modified unexpectedly")
	}
	adversarialUnderscores := strings.Repeat(" _a", 20000)
	if got := unwrapPairedSingleEmphasis(adversarialUnderscores, '_', true); got != adversarialUnderscores {
		t.Fatal("unpaired underscores were modified unexpectedly")
	}
	if got := unwrapPairedSingleEmphasis(" *a* *b", '*', false); got != " a *b" {
		t.Fatalf("unwrapPairedSingleEmphasis mixed paired/unpaired = %q, want %q", got, " a *b")
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"2*3 = 6 và *quan trọng*", "2*3 = 6 và quan trọng"},
		{"2*3 = 6 và 4*5 = 20", "2*3 = 6 và 4*5 = 20"},
		{"2*3*4", "2*3*4"},
		{"a\u0301_b_", "a\u0301_b_"},
		{"_a\u0301_", "a\u0301"},
		{"_a\u0301_b", "_a\u0301_b"},
		{" *a *a b*b*", "a a bb"},
		{"**# Bước 1**", "Bước 1"},
		{"**~**~lo~**~**", "lo"},
		{"a. .", "a"},
		{"a!.", "a"},
		{"a\u00a0.", "a"},
		{"* !\n0", "0"},
		{"`!", ""},
	} {
		got := formatModelReply(tc.raw, true, true)
		if got != tc.want {
			t.Fatalf("formatModelReply(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		if second := formatModelReply(got, true, true); second != got {
			t.Fatalf("formatModelReply not idempotent on %q: first=%q second=%q", tc.raw, got, second)
		}
	}

	if got := formatModelReply("10. Bước mười\n11. Bước mười một", true, true); got != "10. Bước mười\n11. Bước mười một" {
		t.Fatalf("multi-digit list was flattened: %q", got)
	}

	nestedPairs := strings.Repeat(" *a", 2000) + strings.Repeat("b*", 2000)
	gotNested := unwrapPairedSingleEmphasis(nestedPairs, '*', false)
	wantNested := strings.Repeat(" a", 2000) + strings.Repeat("b", 2000)
	if gotNested != wantNested {
		t.Fatalf("unwrapPairedSingleEmphasis nested pairs len = %d, want %d", len(gotNested), len(wantNested))
	}
}

func TestResolveActiveSkillWithDecayExitAndSwitch(t *testing.T) {
	cases := []struct {
		name           string
		flow           string
		priorSkill     string
		priorIdleTurns int
		analysis       safety.ChatInputAnalysis
		wantSkill      string
		wantIdle       int
	}{
		{
			name:           "exit_with_no_matched_skill_returns_listening",
			flow:           FlowAuto,
			priorSkill:     SkillBreathing,
			priorIdleTurns: 1,
			analysis:       safety.ChatInputAnalysis{SkillExitRequested: true},
			wantSkill:      SkillListening,
			wantIdle:       0,
		},
		{
			name:           "exit_matching_prior_skill_returns_listening",
			flow:           FlowAuto,
			priorSkill:     SkillBreathing,
			priorIdleTurns: 0,
			analysis:       safety.ChatInputAnalysis{SkillExitRequested: true, BestSkill: safety.SkillBreathing},
			wantSkill:      SkillListening,
			wantIdle:       0,
		},
		{
			name:           "exit_with_different_skill_switches_to_new_skill",
			flow:           FlowAuto,
			priorSkill:     SkillBreathing,
			priorIdleTurns: 1,
			analysis:       safety.ChatInputAnalysis{SkillExitRequested: true, BestSkill: safety.SkillDraftMessage},
			wantSkill:      SkillDraftMessage,
			wantIdle:       0,
		},
		{
			name:           "idle_decay_at_threshold_returns_listening",
			flow:           FlowAuto,
			priorSkill:     SkillGrounding54321,
			priorIdleTurns: skillIdleDecayTurns,
			analysis:       safety.ChatInputAnalysis{},
			wantSkill:      SkillListening,
			wantIdle:       0,
		},
		{
			name:           "idle_before_threshold_increments_counter",
			flow:           FlowAuto,
			priorSkill:     SkillGrounding54321,
			priorIdleTurns: 1,
			analysis:       safety.ChatInputAnalysis{},
			wantSkill:      SkillGrounding54321,
			wantIdle:       2,
		},
		{
			name:           "explicit_flow_overrides_exit",
			flow:           FlowBreathing,
			priorSkill:     SkillDraftMessage,
			priorIdleTurns: 2,
			analysis:       safety.ChatInputAnalysis{SkillExitRequested: true},
			wantSkill:      SkillBreathing,
			wantIdle:       0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSkill, gotIdle := resolveActiveSkillWithDecay(tc.flow, tc.priorSkill, tc.priorIdleTurns, tc.analysis)
			if gotSkill != tc.wantSkill || gotIdle != tc.wantIdle {
				t.Fatalf("resolveActiveSkillWithDecay(%q, %q, %d, %+v) = (%q, %d), want (%q, %d)",
					tc.flow, tc.priorSkill, tc.priorIdleTurns, tc.analysis, gotSkill, gotIdle, tc.wantSkill, tc.wantIdle)
			}
		})
	}
}
