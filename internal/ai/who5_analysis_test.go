package ai

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stubWHO5Gemini struct {
	reply        string
	err          error
	calls        int
	lastSystem   string
	lastMessage  string
	lastHistoryN int
}

func (s *stubWHO5Gemini) Generate(_ context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	s.calls++
	s.lastSystem = systemPrompt
	s.lastMessage = userMessage
	s.lastHistoryN = len(history)
	if s.err != nil {
		return "", s.err
	}
	return s.reply, nil
}

func TestAnalyzeWHO5StructuredAIValidationAndCache(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	stub := &stubWHO5Gemini{
		reply: `{"tone":"balanced","headline":"Nhịp tinh thần ổn định nhưng cần thêm nghỉ ngơi","summary":"Tổng điểm 15/25 phản ánh trạng thái cân bằng tương đối trong hai tuần qua, song cảm giác sảng khoái sau giấc ngủ đang thấp hơn các mặt khác. Việc điều chỉnh nhịp nghỉ ngơi sẽ giúp bạn phục hồi năng lượng tốt hơn.","chat_opener":"Dạo này mình nhìn chung tạm ổn nhưng ngủ dậy hay thấy hơi đuối, mình muốn trò chuyện thêm."}`,
	}
	proxy := NewProxy(stub, WithClock(func() time.Time { return now }))

	input := WHO5AnalysisInput{
		Assessment: WHO5AnalysisAssessment{
			ID:         "who5_eval_1",
			Q1:         4,
			Q2:         3,
			Q3:         3,
			Q4:         1,
			Q5:         4,
			TotalScore: 15,
		},
		SuggestCounselor: false,
	}

	first, err := proxy.AnalyzeWHO5(context.Background(), "stu_1", input)
	if err != nil {
		t.Fatalf("AnalyzeWHO5 failed: %v", err)
	}
	if first.Source != WHO5SourceAI || first.Tone != WHO5ToneBalanced || stub.calls != 1 {
		t.Fatalf("unexpected first analysis: %+v calls=%d", first, stub.calls)
	}

	second, err := proxy.AnalyzeWHO5(context.Background(), "stu_1", input)
	if err != nil {
		t.Fatalf("cached AnalyzeWHO5 failed: %v", err)
	}
	if stub.calls != 1 || second.Summary != first.Summary {
		t.Fatalf("expected cache hit without extra upstream call, calls=%d", stub.calls)
	}

	proxy.ClearUserSessions("stu_1")
	if _, hit := proxy.LookupWHO5Analysis("stu_1", "who5_eval_1"); hit {
		t.Fatalf("expected ClearUserSessions to evict cached WHO-5 analysis")
	}
}

type blockingWHO5Client struct {
	started chan struct{}
	release chan struct{}
	reply   string
}

func (b *blockingWHO5Client) Generate(_ context.Context, _ string, _ []Message, _ string) (string, error) {
	close(b.started)
	<-b.release
	return b.reply, nil
}

func TestAnalyzeWHO5CacheClearRaceCanceledAndEdgeChecks(t *testing.T) {
	t.Parallel()
	blocker := &blockingWHO5Client{
		started: make(chan struct{}),
		release: make(chan struct{}),
		reply:   `{"tone":"balanced","headline":"Nhịp tinh thần ổn định nhưng cần thêm nghỉ ngơi","summary":"Tổng điểm 15/25 giữ mức cân bằng trong hai tuần qua, song cảm giác sau giấc ngủ còn thấp. Dành thêm giờ nghỉ sẽ giúp bạn phục hồi tốt hơn.","chat_opener":"Dạo này mình tạm ổn nhưng ngủ dậy hay thấy hơi đuối, mình muốn trò chuyện thêm."}`,
	}
	proxy := NewProxy(blocker)
	input := WHO5AnalysisInput{
		Assessment: WHO5AnalysisAssessment{ID: "who5_race_1", Q1: 4, Q2: 3, Q3: 3, Q4: 1, Q5: 4, TotalScore: 15},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = proxy.AnalyzeWHO5(context.Background(), "stu_race", input)
	}()
	<-blocker.started
	proxy.ClearUserSessions("stu_race")
	close(blocker.release)
	<-done

	if _, hit := proxy.LookupWHO5Analysis("stu_race", "who5_race_1"); hit {
		t.Fatal("in-flight WHO-5 result must not repopulate cache after ClearUserSessions")
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelStub := &stubWHO5Gemini{err: context.Canceled}
	cancelProxy := NewProxy(cancelStub)
	cancelInput := WHO5AnalysisInput{
		Assessment: WHO5AnalysisAssessment{ID: "who5_cancel_1", Q1: 4, Q2: 3, Q3: 3, Q4: 1, Q5: 4, TotalScore: 15},
	}
	if _, err := cancelProxy.AnalyzeWHO5(canceledCtx, "stu_cancel", cancelInput); err != nil {
		t.Fatalf("AnalyzeWHO5 canceled err = %v", err)
	}
	if _, hit := cancelProxy.LookupWHO5Analysis("stu_cancel", "who5_cancel_1"); hit {
		t.Fatal("canceled WHO-5 request must not cache fallback result")
	}

	if got := countVietnameseSentences("Điểm trung bình là 12.5 trên 25. Nhịp sinh hoạt ổn định."); got != 2 {
		t.Fatalf("countVietnameseSentences(decimal) = %d, want 2", got)
	}
	if !containsLoweredHotlinePhrase("gọi 111 ngay") || !containsLoweredHotlinePhrase("gọi111") {
		t.Fatal("expected hotline 111 to be rejected")
	}
	if containsLoweredHotlinePhrase("mã 2111") || containsLoweredHotlinePhrase("số 1115") {
		t.Fatal("expected non-hotline numbers containing 111 to be allowed")
	}
}

func TestAnalyzeWHO5PostcheckRejectsUnsafeOrInformalAndFallsBack(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		reply string
	}{
		{
			name:  "mentions_111",
			reply: `{"tone":"supportive","headline":"Mức năng lượng hai tuần qua đang ở ngưỡng thấp","summary":"Kết quả 9/25 cho thấy năng lượng suy giảm rõ rệt. Bạn nên gọi ngay 111 để được hỗ trợ ngay lập tức.","chat_opener":"Hai tuần nay mình thấy hơi mệt, mình muốn tâm sự một chút."}`,
		},
		{
			name:  "clinical_diagnosis",
			reply: `{"tone":"supportive","headline":"Dấu hiệu cần quan tâm về tinh thần hiện tại","summary":"Kết quả 9/25 cho thấy bạn có thể đang gặp dấu hiệu trầm cảm nhẹ trong hai tuần qua. Bạn nên trao đổi thêm với chuyên viên tham vấn.","chat_opener":"Hai tuần nay mình thấy hơi mệt, mình muốn tâm sự một chút."}`,
		},
		{
			name:  "informal_pronoun",
			reply: `{"tone":"supportive","headline":"Mức năng lượng hai tuần qua đang hơi thấp nha","summary":"Mình thấy kết quả 9/25 hơi thấp trong hai tuần qua đó bạn ơi. Cố lên rồi nhắn thêm để trò chuyện nhé.","chat_opener":"Hai tuần nay mình thấy hơi mệt, mình muốn tâm sự một chút."}`,
		},
		{
			name:  "tone_mismatch",
			reply: `{"tone":"positive","headline":"Nhịp tinh thần và năng lượng duy trì tích cực","summary":"Mức điểm 9/25 phản ánh trạng thái tinh thần ổn định và nhiều năng lượng trong hai tuần qua. Sự hứng thú hằng ngày đang rất tốt.","chat_opener":"Hai tuần nay mình thấy hơi mệt, mình muốn tâm sự một chút."}`,
		},
		{
			name:  "invalid_json",
			reply: `không phải json`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proxy := NewProxy(&stubWHO5Gemini{reply: tc.reply})
			prev := WHO5AnalysisAssessment{ID: "who5_prev", Q1: 4, Q2: 4, Q3: 4, Q4: 4, Q5: 4, TotalScore: 20}
			res, err := proxy.AnalyzeWHO5(context.Background(), "stu_eval", WHO5AnalysisInput{
				Assessment:       WHO5AnalysisAssessment{ID: "who5_" + tc.name, Q1: 2, Q2: 2, Q3: 1, Q4: 2, Q5: 2, TotalScore: 9},
				Previous:         &prev,
				SuggestCounselor: true,
				Deteriorated:     true,
			})
			if err != nil {
				t.Fatalf("AnalyzeWHO5 returned err: %v", err)
			}
			if res.Source != WHO5SourceFallback || res.Tone != WHO5ToneSupportive {
				t.Fatalf("expected supportive fallback, got %+v", res)
			}
			if strings.Contains(res.Summary, "111") || strings.Contains(strings.ToLower(res.Summary), "trầm cảm") {
				t.Fatalf("fallback leaked forbidden content: %q", res.Summary)
			}
			if res.ScoreDelta == nil || *res.ScoreDelta != -11 {
				t.Fatalf("expected score_delta=-11, got %v", res.ScoreDelta)
			}
		})
	}
}

func TestHandleTurnPreservesWHO5HandoffContextAcrossTurns(t *testing.T) {
	t.Parallel()
	stub := &stubWHO5Gemini{reply: "Nghe bạn hơi đuối mấy hôm nay ha, chuyện gì làm bạn mệt nhất?"}
	proxy := NewProxy(stub)

	handoff := BuildWHO5ChatContext(WHO5AnalysisInput{
		Assessment: WHO5AnalysisAssessment{
			ID:         "who5_h1",
			Q1:         2,
			Q2:         3,
			Q3:         1,
			Q4:         1,
			Q5:         3,
			TotalScore: 10,
		},
		SuggestCounselor: true,
	}, nil)

	turn1, err := proxy.HandleTurn(context.Background(), "stu_handoff", TurnRequest{
		Message:     "Hai tuần vừa rồi mình thấy khá mệt, mình muốn tâm sự một chút.",
		WHO5Context: handoff,
	})
	if err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	if !strings.Contains(stub.lastSystem, "Bối cảnh chuyển tiếp từ kết quả tự đánh giá WHO-5") || !strings.Contains(stub.lastSystem, "10/25") {
		t.Fatalf("expected WHO-5 handoff instructions and context in system prompt, got: %s", stub.lastSystem)
	}
	if strings.Contains(stub.lastMessage, "10/25") {
		t.Fatalf("WHO-5 context must not be injected into user message: %s", stub.lastMessage)
	}

	_, err = proxy.HandleTurn(context.Background(), "stu_handoff", TurnRequest{
		SessionID: turn1.SessionID,
		Message:   "Mấy hôm nay bài vở nhiều nên khó ngủ.",
	})
	if err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}
	if !proxy.HasSessionWHO5Context("stu_handoff", turn1.SessionID) ||
		proxy.HasSessionWHO5Context("stu_other", turn1.SessionID) ||
		proxy.HasSessionWHO5Context("stu_handoff", "") {
		t.Fatalf("unexpected HasSessionWHO5Context state for session %q", turn1.SessionID)
	}
	if !strings.Contains(stub.lastSystem, "10/25") || stub.lastHistoryN != 2 {
		t.Fatalf("expected session to retain WHO-5 context on follow-up turn, history=%d", stub.lastHistoryN)
	}
}

type coordinatedWHO5Client struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	reply   string
}

func (c *coordinatedWHO5Client) Generate(ctx context.Context, _ string, _ []Message, _ string) (string, error) {
	callIdx := c.calls.Add(1)
	if callIdx == 1 {
		close(c.started)
		select {
		case <-c.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return c.reply, nil
}

func TestAnalyzeWHO5SingleflightWaiterCancelLeaderRecoveryAndPerUserClear(t *testing.T) {
	t.Parallel()
	validReply := `{"tone":"balanced","headline":"Nhịp tinh thần ổn định nhưng cần thêm nghỉ ngơi","summary":"Tổng điểm 15/25 giữ mức cân bằng trong hai tuần qua, song cảm giác sau giấc ngủ còn thấp. Dành thêm giờ nghỉ sẽ giúp bạn phục hồi tốt hơn.","chat_opener":"Dạo này mình tạm ổn nhưng ngủ dậy hay thấy hơi đuối, mình muốn trò chuyện thêm."}`
	input := WHO5AnalysisInput{
		Assessment: WHO5AnalysisAssessment{ID: "who5_sf_1", Q1: 4, Q2: 3, Q3: 3, Q4: 1, Q5: 4, TotalScore: 15},
	}

	sfClient := &coordinatedWHO5Client{
		started: make(chan struct{}),
		release: make(chan struct{}),
		reply:   validReply,
	}
	sfProxy := NewProxy(sfClient)

	var wg sync.WaitGroup
	results := make([]WHO5AnalysisResult, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := sfProxy.AnalyzeWHO5(context.Background(), "stu_sf", input)
		if err != nil {
			t.Errorf("leader AnalyzeWHO5 err = %v", err)
			return
		}
		results[0] = res
	}()
	<-sfClient.started

	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	waiterDone := make(chan WHO5AnalysisResult, 1)
	go func() {
		res, _ := sfProxy.AnalyzeWHO5(waiterCtx, "stu_sf", input)
		waiterDone <- res
	}()
	go func() {
		defer wg.Done()
		res, err := sfProxy.AnalyzeWHO5(context.Background(), "stu_sf", input)
		if err != nil {
			t.Errorf("live waiter AnalyzeWHO5 err = %v", err)
			return
		}
		results[1] = res
	}()

	time.Sleep(15 * time.Millisecond)
	cancelWaiter()
	canceledRes := <-waiterDone
	if canceledRes.Source != WHO5SourceFallback {
		t.Fatalf("canceled waiter source = %q, want fallback", canceledRes.Source)
	}

	sfProxy.ClearUserSessions("stu_unrelated_other_user")
	close(sfClient.release)
	wg.Wait()

	if sfClient.calls.Load() != 1 {
		t.Fatalf("expected singleflight to issue 1 upstream call, got %d", sfClient.calls.Load())
	}
	if results[0].Source != WHO5SourceAI || results[1].Source != WHO5SourceAI {
		t.Fatalf("expected both leader and live waiter to receive AI result, got %+v and %+v", results[0], results[1])
	}
	if _, hit := sfProxy.LookupWHO5Analysis("stu_sf", "who5_sf_1"); !hit {
		t.Fatal("clearing an unrelated user must not prevent caching stu_sf WHO-5 result")
	}

	recoveryClient := &coordinatedWHO5Client{
		started: make(chan struct{}),
		release: make(chan struct{}),
		reply:   validReply,
	}
	recoveryProxy := NewProxy(recoveryClient)
	leaderCtx, cancelLeader := context.WithCancel(context.Background())

	leaderDone := make(chan WHO5AnalysisResult, 1)
	go func() {
		res, _ := recoveryProxy.AnalyzeWHO5(leaderCtx, "stu_rec", input)
		leaderDone <- res
	}()
	<-recoveryClient.started

	liveWaiterDone := make(chan WHO5AnalysisResult, 1)
	go func() {
		res, _ := recoveryProxy.AnalyzeWHO5(context.Background(), "stu_rec", input)
		liveWaiterDone <- res
	}()
	time.Sleep(15 * time.Millisecond)
	cancelLeader()

	leaderRes := <-leaderDone
	waiterRes := <-liveWaiterDone
	if leaderRes.Source != WHO5SourceFallback {
		t.Fatalf("canceled leader source = %q, want fallback", leaderRes.Source)
	}
	if waiterRes.Source != WHO5SourceAI || recoveryClient.calls.Load() != 2 {
		t.Fatalf("expected live waiter to recover after leader cancel, source=%q calls=%d", waiterRes.Source, recoveryClient.calls.Load())
	}
}
