package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"keben/internal/safety"
)

const (
	WHO5SourceAI       = "ai"
	WHO5SourceFallback = "fallback"

	WHO5TonePositive   = "positive"
	WHO5ToneBalanced   = "balanced"
	WHO5ToneSupportive = "supportive"

	who5CacheAITTL       = 10 * time.Minute
	who5CacheFallbackTTL = 15 * time.Second
	who5CacheMaxEntries  = 2048
)

type WHO5AnalysisAssessment struct {
	ID         string
	Q1         int
	Q2         int
	Q3         int
	Q4         int
	Q5         int
	TotalScore int
	CreatedAt  string
}

type WHO5AnalysisInput struct {
	Assessment       WHO5AnalysisAssessment
	Previous         *WHO5AnalysisAssessment
	SuggestCounselor bool
	Deteriorated     bool
}

type WHO5AnalysisResult struct {
	AssessmentID       string `json:"assessment_id"`
	Source             string `json:"source"`
	Tone               string `json:"tone"`
	Headline           string `json:"headline"`
	Summary            string `json:"summary"`
	ChatOpener         string `json:"chat_opener"`
	SuggestCounselor   bool   `json:"suggest_counselor"`
	PreviousTotalScore *int   `json:"previous_total_score,omitempty"`
	PreviousCreatedAt  string `json:"previous_created_at,omitempty"`
	ScoreDelta         *int   `json:"score_delta,omitempty"`
}

type who5DraftPayload struct {
	Tone       string `json:"tone"`
	Headline   string `json:"headline"`
	Summary    string `json:"summary"`
	ChatOpener string `json:"chat_opener"`
}

var who5DomainNames = [5]string{
	"tinh thần vui vẻ và thoải mái",
	"cảm giác bình tĩnh và thư giãn",
	"sự năng động và mức năng lượng",
	"cảm giác sảng khoái sau giấc ngủ",
	"sự hứng thú trong ngày",
}

var who5DomainShortLabels = [5]string{
	"Tinh thần vui vẻ",
	"Bình tĩnh & thư giãn",
	"Năng động & năng lượng",
	"Sảng khoái khi thức dậy",
	"Điều thú vị hằng ngày",
}

var who5AnalysisSchemaJSON = json.RawMessage(`{"type":"OBJECT","properties":{"tone":{"type":"STRING","enum":["positive","balanced","supportive"]},"headline":{"type":"STRING"},"summary":{"type":"STRING"},"chat_opener":{"type":"STRING"}},"required":["tone","headline","summary","chat_opener"]}`)

var who5AnalysisGenerationConfigJSON = mustMarshalJSON(geminiGenerationConfig{
	Temperature:      0.35,
	MaxOutputTokens:  320,
	ResponseMimeType: "application/json",
	ResponseSchema:   who5AnalysisSchemaJSON,
	ThinkingConfig:   &geminiThinkingConfig{ThinkingBudget: 0},
})

var who5ForbiddenHotlinePhrases = []string{
	"111",
	"113",
	"114",
	"115",
	"đường dây nóng",
	"duong day nong",
	"tổng đài",
	"tong dai",
	"cấp cứu",
	"cap cuu",
	"khẩn cấp",
	"khan cap",
}

var who5ForbiddenClinicalPhrases = []string{
	"trầm cảm",
	"tram cam",
	"rối loạn",
	"roi loan",
	"tâm thần",
	"tam than",
	"chẩn đoán",
	"chan doan",
	"kê đơn",
	"ke don",
	"uống thuốc",
	"uong thuoc",
	"dùng thuốc",
	"dung thuoc",
	"bác sĩ tâm thần",
	"bac si tam than",
	"tự tử",
	"tu tu",
	"tự hại",
	"tu hai",
}

var who5InformalTokens = map[string]struct{}{
	"mình":  {},
	"nha":   {},
	"nè":    {},
	"nhé":   {},
	"ha":    {},
	"ơi":    {},
	"ko":    {},
	"đc":    {},
	"dc":    {},
	"cx":    {},
	"nhma":  {},
	"bn":    {},
	"thiệt": {},
	"ghê":   {},
	"xỉu":   {},
}

type who5CacheKey struct {
	userID       string
	assessmentID string
}

type who5CacheEntry struct {
	result    WHO5AnalysisResult
	expiresAt time.Time
	storedAt  time.Time
}

type who5AnalysisCache struct {
	mu      sync.Mutex
	entries map[who5CacheKey]who5CacheEntry
	now     func() time.Time
}

func newWHO5AnalysisCache(nowFn func() time.Time) *who5AnalysisCache {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &who5AnalysisCache{
		entries: make(map[who5CacheKey]who5CacheEntry, 64),
		now:     nowFn,
	}
}

func (c *who5AnalysisCache) get(userID, assessmentID string) (WHO5AnalysisResult, bool) {
	if c == nil || userID == "" || assessmentID == "" {
		return WHO5AnalysisResult{}, false
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	key := who5CacheKey{userID: userID, assessmentID: assessmentID}
	entry, ok := c.entries[key]
	if !ok {
		return WHO5AnalysisResult{}, false
	}
	if !now.Before(entry.expiresAt) {
		delete(c.entries, key)
		return WHO5AnalysisResult{}, false
	}
	return cloneWHO5AnalysisResult(entry.result), true
}

func (c *who5AnalysisCache) put(userID, assessmentID string, result WHO5AnalysisResult, ttl time.Duration) {
	if c == nil || userID == "" || assessmentID == "" || ttl <= 0 {
		return
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= who5CacheMaxEntries {
		for key, entry := range c.entries {
			if !now.Before(entry.expiresAt) {
				delete(c.entries, key)
			}
		}
		if len(c.entries) >= who5CacheMaxEntries {
			var oldestKey who5CacheKey
			var oldestTime time.Time
			hasOldest := false
			for key, entry := range c.entries {
				if !hasOldest || entry.storedAt.Before(oldestTime) {
					oldestKey = key
					oldestTime = entry.storedAt
					hasOldest = true
				}
			}
			if hasOldest {
				delete(c.entries, oldestKey)
			}
		}
	}
	c.entries[who5CacheKey{userID: userID, assessmentID: assessmentID}] = who5CacheEntry{
		result:    cloneWHO5AnalysisResult(result),
		expiresAt: now.Add(ttl),
		storedAt:  now,
	}
}

func (c *who5AnalysisCache) clearUser(userID string) {
	cleanUserID := strings.TrimSpace(userID)
	if c == nil || cleanUserID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range c.entries {
		if key.userID == cleanUserID {
			delete(c.entries, key)
		}
	}
}

func cloneWHO5AnalysisResult(src WHO5AnalysisResult) WHO5AnalysisResult {
	out := src
	if src.PreviousTotalScore != nil {
		prev := *src.PreviousTotalScore
		out.PreviousTotalScore = &prev
	}
	if src.ScoreDelta != nil {
		delta := *src.ScoreDelta
		out.ScoreDelta = &delta
	}
	return out
}

func (p *Proxy) LookupWHO5Analysis(userID, assessmentID string) (WHO5AnalysisResult, bool) {
	if p == nil || p.who5Cache == nil {
		return WHO5AnalysisResult{}, false
	}
	return p.who5Cache.get(strings.TrimSpace(userID), strings.TrimSpace(assessmentID))
}

func (p *Proxy) AnalyzeWHO5(ctx context.Context, userID string, input WHO5AnalysisInput) (WHO5AnalysisResult, error) {
	cleanUserID := strings.TrimSpace(userID)
	cleanAssessmentID := strings.TrimSpace(input.Assessment.ID)
	if cleanUserID == "" || cleanAssessmentID == "" {
		return WHO5AnalysisResult{}, fmt.Errorf("%w: user_id and assessment_id are required", ErrValidation)
	}
	if cached, ok := p.LookupWHO5Analysis(cleanUserID, cleanAssessmentID); ok {
		return cached, nil
	}

	result := buildDeterministicWHO5Analysis(input)
	cacheTTL := who5CacheFallbackTTL

	if p.client != nil {
		if err := p.acquireUpstreamSlot(ctx); err == nil {
			userPrompt := buildWHO5AnalysisPrompt(input)
			var rawReply string
			var genErr error
			if structuredClient, ok := p.client.(structuredGeminiClient); ok {
				rawReply, genErr = structuredClient.GenerateStructured(ctx, who5AnalysisSkill, userPrompt, who5AnalysisGenerationConfigJSON)
			} else {
				rawReply, genErr = p.client.Generate(ctx, who5AnalysisSkill, nil, userPrompt)
			}
			p.releaseUpstreamSlot()
			if genErr == nil {
				if validated, valid := parseAndValidateWHO5Draft(rawReply, input); valid {
					result.Source = WHO5SourceAI
					result.Tone = validated.Tone
					result.Headline = validated.Headline
					result.Summary = validated.Summary
					result.ChatOpener = validated.ChatOpener
					cacheTTL = who5CacheAITTL
				}
			}
		}
	}

	if p.who5Cache != nil {
		p.who5Cache.put(cleanUserID, cleanAssessmentID, result, cacheTTL)
	}
	return result, nil
}

func buildWHO5AnalysisPrompt(input WHO5AnalysisInput) string {
	assessment := input.Assessment
	percent := assessment.TotalScore * 4
	var builder strings.Builder
	builder.Grow(512)
	fmt.Fprintf(&builder, "Kết quả tự đánh giá WHO-5 (2 tuần qua):\n")
	fmt.Fprintf(&builder, "- Tổng điểm: %d/25 (%d%%)\n", assessment.TotalScore, percent)
	fmt.Fprintf(&builder, "- Q1 (%s): %d/5\n", who5DomainShortLabels[0], assessment.Q1)
	fmt.Fprintf(&builder, "- Q2 (%s): %d/5\n", who5DomainShortLabels[1], assessment.Q2)
	fmt.Fprintf(&builder, "- Q3 (%s): %d/5\n", who5DomainShortLabels[2], assessment.Q3)
	fmt.Fprintf(&builder, "- Q4 (%s): %d/5\n", who5DomainShortLabels[3], assessment.Q4)
	fmt.Fprintf(&builder, "- Q5 (%s): %d/5\n", who5DomainShortLabels[4], assessment.Q5)
	fmt.Fprintf(&builder, "- suggest_counselor: %t\n", input.SuggestCounselor)
	fmt.Fprintf(&builder, "- deteriorated: %t\n", input.Deteriorated)
	if input.Previous != nil {
		delta := assessment.TotalScore - input.Previous.TotalScore
		fmt.Fprintf(&builder, "- Lần đánh giá trước: %d/25 (%d%%), chênh lệch score_delta: %+d\n", input.Previous.TotalScore, input.Previous.TotalScore*4, delta)
		repeatedZero := findRepeatedZeroWHO5Index(assessment, *input.Previous)
		if repeatedZero >= 0 {
			fmt.Fprintf(&builder, "- Tiêu chí lặp lại mức 0/5: %s\n", who5DomainShortLabels[repeatedZero])
		}
	} else {
		builder.WriteString("- Lần đánh giá trước: chưa có\n")
	}
	builder.WriteString("Hãy trả về duy nhất một đối tượng JSON đúng chuẩn định dạng đã hướng dẫn.")
	return builder.String()
}

func parseAndValidateWHO5Draft(raw string, input WHO5AnalysisInput) (who5DraftPayload, bool) {
	cleaned := stripJSONCodeFence(strings.TrimSpace(raw))
	if cleaned == "" {
		return who5DraftPayload{}, false
	}
	var draft who5DraftPayload
	if err := json.Unmarshal([]byte(cleaned), &draft); err != nil {
		return who5DraftPayload{}, false
	}

	draft.Tone = strings.ToLower(strings.TrimSpace(draft.Tone))
	expectedTone := expectedWHO5Tone(input)
	switch draft.Tone {
	case WHO5TonePositive, WHO5ToneBalanced, WHO5ToneSupportive:
	default:
		return who5DraftPayload{}, false
	}
	if input.SuggestCounselor && draft.Tone != WHO5ToneSupportive {
		return who5DraftPayload{}, false
	}
	if !input.SuggestCounselor && draft.Tone == WHO5ToneSupportive {
		return who5DraftPayload{}, false
	}
	if expectedTone == WHO5TonePositive && draft.Tone == WHO5ToneSupportive {
		return who5DraftPayload{}, false
	}

	draft.Headline = normalizeSingleLineFormalText(draft.Headline)
	draft.Summary = normalizeFormalSummaryText(draft.Summary)
	draft.ChatOpener = normalizeSingleLineFormalText(draft.ChatOpener)

	if !isValidWHO5Headline(draft.Headline) || !isValidWHO5Summary(draft.Summary) || !isValidWHO5ChatOpener(draft.ChatOpener) {
		return who5DraftPayload{}, false
	}

	if safety.AnalyzeModelReply(draft.Headline) ||
		safety.AnalyzeModelReply(draft.Summary) ||
		safety.AnalyzeModelReply(draft.ChatOpener) {
		return who5DraftPayload{}, false
	}
	if containsAnyFoldedPhrase(draft.Headline, who5ForbiddenHotlinePhrases) ||
		containsAnyFoldedPhrase(draft.Summary, who5ForbiddenHotlinePhrases) ||
		containsAnyFoldedPhrase(draft.ChatOpener, who5ForbiddenHotlinePhrases) {
		return who5DraftPayload{}, false
	}
	if containsAnyFoldedPhrase(draft.Headline, who5ForbiddenClinicalPhrases) ||
		containsAnyFoldedPhrase(draft.Summary, who5ForbiddenClinicalPhrases) ||
		containsAnyFoldedPhrase(draft.ChatOpener, who5ForbiddenClinicalPhrases) {
		return who5DraftPayload{}, false
	}
	if containsInformalToken(draft.Headline) || containsInformalToken(draft.Summary) {
		return who5DraftPayload{}, false
	}

	return draft, true
}

func stripJSONCodeFence(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	firstNewline := strings.IndexByte(trimmed, '\n')
	if firstNewline < 0 {
		return trimmed
	}
	body := trimmed[firstNewline+1:]
	if closing := strings.LastIndex(body, "```"); closing >= 0 {
		body = body[:closing]
	}
	return strings.TrimSpace(body)
}

func normalizeSingleLineFormalText(raw string) string {
	cleaned, _ := formatModelReplyTracked(raw, false, true)
	cleaned = strings.ReplaceAll(cleaned, "\n", " ")
	cleaned = strings.ReplaceAll(cleaned, "\r", " ")
	fields := strings.Fields(cleaned)
	return strings.Join(fields, " ")
}

func normalizeFormalSummaryText(raw string) string {
	cleaned, _ := formatModelReplyTracked(raw, false, true)
	fields := strings.Fields(cleaned)
	return strings.Join(fields, " ")
}

func isValidWHO5Headline(headline string) bool {
	if headline == "" || safety.IsVisuallyBlankText(headline) {
		return false
	}
	if strings.Contains(headline, "!") {
		return false
	}
	runes := utf8.RuneCountInString(headline)
	words := len(strings.Fields(headline))
	return runes >= 12 && runes <= 110 && words >= 4 && words <= 18
}

func isValidWHO5Summary(summary string) bool {
	if summary == "" || safety.IsVisuallyBlankText(summary) {
		return false
	}
	runes := utf8.RuneCountInString(summary)
	words := len(strings.Fields(summary))
	if runes < 40 || runes > 420 || words < 14 || words > 78 {
		return false
	}
	sentences := countVietnameseSentences(summary)
	return sentences >= 1 && sentences <= 3
}

func isValidWHO5ChatOpener(opener string) bool {
	if opener == "" || safety.IsVisuallyBlankText(opener) {
		return false
	}
	runes := utf8.RuneCountInString(opener)
	words := len(strings.Fields(opener))
	return runes >= 16 && runes <= 200 && words >= 5 && words <= 32
}

func countVietnameseSentences(text string) int {
	count := 0
	inWord := false
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			inWord = true
			continue
		}
		if inWord && (r == '.' || r == '?' || r == '!' || r == '…') {
			count++
			inWord = false
		}
	}
	if inWord {
		count++
	}
	return count
}

func containsAnyFoldedPhrase(text string, phrases []string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range phrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func containsInformalToken(text string) bool {
	lower := strings.ToLower(text)
	start := -1
	for idx, r := range lower {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = idx
			}
		} else if start >= 0 {
			if _, banned := who5InformalTokens[lower[start:idx]]; banned {
				return true
			}
			start = -1
		}
	}
	if start >= 0 {
		if _, banned := who5InformalTokens[lower[start:]]; banned {
			return true
		}
	}
	return false
}

func expectedWHO5Tone(input WHO5AnalysisInput) string {
	if input.SuggestCounselor {
		return WHO5ToneSupportive
	}
	if input.Assessment.TotalScore >= 18 {
		return WHO5TonePositive
	}
	return WHO5ToneBalanced
}

func findWHO5Extremes(assessment WHO5AssessmentScores) (minIdx int, maxIdx int) {
	scores := [5]int{assessment.Q1, assessment.Q2, assessment.Q3, assessment.Q4, assessment.Q5}
	minIdx = 0
	maxIdx = 0
	for idx := 1; idx < 5; idx++ {
		if scores[idx] < scores[minIdx] {
			minIdx = idx
		}
		if scores[idx] > scores[maxIdx] {
			maxIdx = idx
		}
	}
	return minIdx, maxIdx
}

type WHO5AssessmentScores struct {
	Q1 int
	Q2 int
	Q3 int
	Q4 int
	Q5 int
}

func findRepeatedZeroWHO5Index(current, previous WHO5AnalysisAssessment) int {
	curr := [5]int{current.Q1, current.Q2, current.Q3, current.Q4, current.Q5}
	prev := [5]int{previous.Q1, previous.Q2, previous.Q3, previous.Q4, previous.Q5}
	for idx := 0; idx < 5; idx++ {
		if curr[idx] == 0 && prev[idx] == 0 {
			return idx
		}
	}
	return -1
}

func buildDeterministicWHO5Analysis(input WHO5AnalysisInput) WHO5AnalysisResult {
	assessment := input.Assessment
	tone := expectedWHO5Tone(input)
	minIdx, maxIdx := findWHO5Extremes(WHO5AssessmentScores{
		Q1: assessment.Q1,
		Q2: assessment.Q2,
		Q3: assessment.Q3,
		Q4: assessment.Q4,
		Q5: assessment.Q5,
	})
	lowestDomain := who5DomainNames[minIdx]
	highestDomain := who5DomainNames[maxIdx]

	var prevTotalPtr *int
	var prevCreatedAt string
	var deltaPtr *int
	delta := 0
	hasPrev := input.Previous != nil
	if hasPrev {
		prevTotal := input.Previous.TotalScore
		delta = assessment.TotalScore - prevTotal
		prevTotalPtr = &prevTotal
		prevCreatedAt = input.Previous.CreatedAt
		deltaPtr = &delta
	}

	var headline string
	var summary string
	var chatOpener string

	switch tone {
	case WHO5TonePositive:
		if hasPrev && delta >= 4 {
			headline = "Nhịp tinh thần cải thiện và duy trì tích cực"
			summary = fmt.Sprintf(
				"Mức điểm %d/25 tăng %d điểm so với lần trước, ghi nhận sự khởi sắc rõ rệt ở %s. Tiếp tục duy trì nhịp sinh hoạt ổn định hiện tại sẽ giúp bạn giữ vững nguồn năng lượng tích cực này.",
				assessment.TotalScore,
				delta,
				highestDomain,
			)
			chatOpener = "Hai tuần gần đây mình thấy tinh thần khởi sắc hơn trước khá rõ, mình muốn kể thêm một chút."
		} else {
			headline = "Trạng thái tinh thần và năng lượng duy trì ổn định"
			summary = fmt.Sprintf(
				"Tổng điểm %d/25 cho thấy bạn đang duy trì sự cân bằng tốt trong hai tuần qua, nổi bật ở %s. Những thói quen lành mạnh hiện tại đang tạo nền tảng vững vàng cho nhịp học tập và nghỉ ngơi của bạn.",
				assessment.TotalScore,
				highestDomain,
			)
			chatOpener = "Hai tuần nay tâm trạng mình khá ổn, mình muốn chia sẻ thêm vài điều giúp mình giữ nhịp này."
		}
	case WHO5ToneBalanced:
		if hasPrev && delta >= 4 {
			headline = "Mức độ thoải mái và năng lượng đang dần phục hồi"
			summary = fmt.Sprintf(
				"Kết quả %d/25 tăng %d điểm so với lần trước, cho thấy trạng thái tinh thần đã nhẹ nhàng hơn dù %s vẫn cần thêm chú ý. Duy trì nhịp nghỉ ngơi điều độ sẽ giúp quá trình phục hồi này bền vững hơn.",
				assessment.TotalScore,
				delta,
				lowestDomain,
			)
			chatOpener = "Dạo này mình thấy tinh thần đỡ hơn trước rồi, nhưng vẫn muốn trò chuyện thêm một chút cho nhẹ đầu."
		} else {
			headline = "Nhịp tinh thần ở mức cân bằng và cần thêm hồi phục"
			summary = fmt.Sprintf(
				"Tổng điểm %d/25 phản ánh trạng thái tương đối ổn định trong hai tuần qua, song %s đang thấp hơn các khía cạnh còn lại. Dành thêm khoảng lặng để nghỉ ngơi và điều chỉnh nhịp học tập sẽ giúp bạn thấy dễ chịu hơn.",
				assessment.TotalScore,
				lowestDomain,
			)
			chatOpener = "Hai tuần nay mình nhìn chung tạm ổn nhưng vẫn có vài lúc thấy hơi đuối, mình muốn tâm sự một chút."
		}
	default:
		repeatedZeroIdx := -1
		if hasPrev {
			repeatedZeroIdx = findRepeatedZeroWHO5Index(assessment, *input.Previous)
		}
		if input.Deteriorated && hasPrev && delta < 0 {
			headline = "Mức năng lượng giảm đáng kể so với lần ghi nhận trước"
			summary = fmt.Sprintf(
				"Tổng điểm %d/25 giảm %d điểm so với lần trước, tập trung rõ nhất ở %s. Bạn có thể chia sẻ thêm cùng trợ lý AI hoặc trao đổi với chuyên viên tham vấn của trường khi cảm thấy sẵn sàng.",
				assessment.TotalScore,
				-delta,
				lowestDomain,
			)
			chatOpener = "Gần đây tinh thần mình tụt xuống khá nhanh so với trước, mình muốn gỡ rối một vài áp lực đang gặp."
		} else if repeatedZeroIdx >= 0 {
			headline = "Cần lưu tâm đến sự suy giảm kéo dài gần đây"
			summary = fmt.Sprintf(
				"Tổng điểm %d/25 ghi nhận %s tiếp tục ở mức thấp nhất trong hai lần đánh giá liên tiếp. Việc trao đổi thêm cùng trợ lý AI hoặc chuyên viên tham vấn của trường sẽ giúp bạn có thêm góc nhìn và sự đồng hành kịp thời.",
				assessment.TotalScore,
				who5DomainNames[repeatedZeroIdx],
			)
			chatOpener = "Mấy tuần nay có vài mặt làm mình thấy rất đuối kéo dài, mình muốn nói chuyện thêm cho nhẹ lòng."
		} else {
			headline = "Mức năng lượng hai tuần qua đang ở ngưỡng cần quan tâm"
			summary = fmt.Sprintf(
				"Kết quả %d/25 cho thấy cảm giác thoải mái đang suy giảm, đáng chú ý nhất là ở %s. Khi thấy phù hợp, bạn có thể trò chuyện thêm với trợ lý AI hoặc liên hệ chuyên viên tham vấn của trường để được lắng nghe.",
				assessment.TotalScore,
				lowestDomain,
			)
			chatOpener = "Hai tuần vừa rồi mình thấy khá mệt và ít năng lượng, mình muốn tâm sự một chút cho nhẹ lòng."
		}
	}

	return WHO5AnalysisResult{
		AssessmentID:       assessment.ID,
		Source:             WHO5SourceFallback,
		Tone:               tone,
		Headline:           headline,
		Summary:            summary,
		ChatOpener:         chatOpener,
		SuggestCounselor:   input.SuggestCounselor,
		PreviousTotalScore: prevTotalPtr,
		PreviousCreatedAt:  prevCreatedAt,
		ScoreDelta:         deltaPtr,
	}
}

func BuildWHO5ChatContext(input WHO5AnalysisInput, analysis *WHO5AnalysisResult) string {
	assessment := input.Assessment
	minIdx, maxIdx := findWHO5Extremes(WHO5AssessmentScores{
		Q1: assessment.Q1,
		Q2: assessment.Q2,
		Q3: assessment.Q3,
		Q4: assessment.Q4,
		Q5: assessment.Q5,
	})
	var builder strings.Builder
	builder.Grow(420)
	fmt.Fprintf(&builder, "Thông tin nền WHO-5 (chỉ tham khảo nội bộ, không đọc số thô cho học sinh):\n")
	fmt.Fprintf(&builder, "- Mức tổng thể: %d/25 (%d%%), suggest_counselor=%t, deteriorated=%t\n", assessment.TotalScore, assessment.TotalScore*4, input.SuggestCounselor, input.Deteriorated)
	fmt.Fprintf(&builder, "- Điểm thấp nhất: %s (%d/5); điểm cao nhất: %s (%d/5)\n", who5DomainNames[minIdx], itemScoreByIndex(assessment, minIdx), who5DomainNames[maxIdx], itemScoreByIndex(assessment, maxIdx))
	if input.Previous != nil {
		delta := assessment.TotalScore - input.Previous.TotalScore
		fmt.Fprintf(&builder, "- So với lần trước: chênh lệch %+d điểm\n", delta)
	}
	if analysis != nil && strings.TrimSpace(analysis.Summary) != "" {
		fmt.Fprintf(&builder, "- Nhận xét sơ bộ vừa hiển thị: %s", strings.TrimSpace(analysis.Summary))
	}
	return builder.String()
}

func itemScoreByIndex(assessment WHO5AnalysisAssessment, idx int) int {
	switch idx {
	case 0:
		return assessment.Q1
	case 1:
		return assessment.Q2
	case 2:
		return assessment.Q3
	case 3:
		return assessment.Q4
	default:
		return assessment.Q5
	}
}
