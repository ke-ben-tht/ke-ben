package ai

import (
	"embed"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"keben/internal/safety"
)

const (
	SkillCore            = "core"
	SkillStyleConcise    = "style_concise"
	SkillListening       = "listening"
	SkillBreathing       = FlowBreathing
	SkillGrounding54321  = FlowGrounding54321
	SkillDraftMessage    = FlowDraftMessage
	SkillPracticeReply   = FlowPracticeReply
	SkillCyberbullying   = "cyberbullying"
	SkillWitnessHelp     = "witness_help"
	SkillCounselorBridge = "counselor_bridge"
	SkillWHO5Analysis    = "who5_analysis"
	SkillWHO5Handoff     = "who5_handoff"
)

//go:embed skills/*.md
var embeddedSkillsFS embed.FS

var orderedSkillIDs = []string{
	SkillCore,
	SkillStyleConcise,
	SkillListening,
	SkillBreathing,
	SkillGrounding54321,
	SkillDraftMessage,
	SkillPracticeReply,
	SkillCyberbullying,
	SkillWitnessHelp,
	SkillCounselorBridge,
}

const (
	skillIndexListening = iota
	skillIndexBreathing
	skillIndexGrounding54321
	skillIndexDraftMessage
	skillIndexPracticeReply
	skillIndexCyberbullying
	skillIndexWitnessHelp
	routableSkillCount
)

type promptTemplate struct {
	prefix          string
	suffix          string
	prefixJSON      string
	suffixJSON      string
	defaultFull     string
	defaultFullJSON string
}

var (
	loadedSkills      = loadEmbeddedSkills()
	who5AnalysisSkill = loadEmbeddedSkill(SkillWHO5Analysis)
	who5HandoffSkill  = loadEmbeddedSkill(SkillWHO5Handoff)
	promptTemplates   = buildPromptTemplates(loadedSkills)
)

func routableSkillIndex(activeSkill string) int {
	switch activeSkill {
	case SkillListening:
		return skillIndexListening
	case SkillBreathing:
		return skillIndexBreathing
	case SkillGrounding54321:
		return skillIndexGrounding54321
	case SkillDraftMessage:
		return skillIndexDraftMessage
	case SkillPracticeReply:
		return skillIndexPracticeReply
	case SkillCyberbullying:
		return skillIndexCyberbullying
	case SkillWitnessHelp:
		return skillIndexWitnessHelp
	default:
		return skillIndexListening
	}
}

func loadEmbeddedSkill(id string) string {
	raw, err := embeddedSkillsFS.ReadFile("skills/" + id + ".md")
	if err != nil {
		panic(fmt.Sprintf("ai: missing embedded skill %q: %v", id, err))
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		panic(fmt.Sprintf("ai: empty embedded skill %q", id))
	}
	return trimmed
}

func loadEmbeddedSkills() map[string]string {
	skills := make(map[string]string, len(orderedSkillIDs))
	for _, id := range orderedSkillIDs {
		skills[id] = loadEmbeddedSkill(id)
	}
	return skills
}

func buildPromptTemplates(skills map[string]string) [routableSkillCount][2]promptTemplate {
	corePrefix, coreSuffix, found := strings.Cut(skills[SkillCore], "{{NICKNAME}}")
	if !found {
		corePrefix = skills[SkillCore]
		coreSuffix = ""
	}

	routable := [routableSkillCount]string{
		skillIndexListening:      SkillListening,
		skillIndexBreathing:      SkillBreathing,
		skillIndexGrounding54321: SkillGrounding54321,
		skillIndexDraftMessage:   SkillDraftMessage,
		skillIndexPracticeReply:  SkillPracticeReply,
		skillIndexCyberbullying:  SkillCyberbullying,
		skillIndexWitnessHelp:    SkillWitnessHelp,
	}

	var templates [routableSkillCount][2]promptTemplate
	corePrefixEncoded := appendJSONString(make([]byte, 0, len(corePrefix)+32), corePrefix)
	corePrefixJSON := string(corePrefixEncoded[:len(corePrefixEncoded)-1])
	for idx, id := range routable {
		body := skills[id]
		greenSuffix := coreSuffix + "\n\n" + skills[SkillStyleConcise] + "\n\n" + body
		yellowSuffix := greenSuffix + "\n\n" + skills[SkillCounselorBridge]
		greenFull := corePrefix + DefaultAINickname + greenSuffix
		yellowFull := corePrefix + DefaultAINickname + yellowSuffix
		greenSuffixEncoded := appendJSONString(make([]byte, 0, len(greenSuffix)+64), greenSuffix)
		yellowSuffixEncoded := appendJSONString(make([]byte, 0, len(yellowSuffix)+64), yellowSuffix)
		templates[idx] = [2]promptTemplate{
			{
				prefix:          corePrefix,
				suffix:          greenSuffix,
				prefixJSON:      corePrefixJSON,
				suffixJSON:      string(greenSuffixEncoded[1:]),
				defaultFull:     greenFull,
				defaultFullJSON: string(appendJSONString(make([]byte, 0, len(greenFull)+64), greenFull)),
			},
			{
				prefix:          corePrefix,
				suffix:          yellowSuffix,
				prefixJSON:      corePrefixJSON,
				suffixJSON:      string(yellowSuffixEncoded[1:]),
				defaultFull:     yellowFull,
				defaultFullJSON: string(appendJSONString(make([]byte, 0, len(yellowFull)+64), yellowFull)),
			},
		}
	}
	return templates
}

func encodeNicknameJSONBody(cleanNickname string) string {
	var nicknameBuf [256]byte
	nickEncoded := appendJSONString(nicknameBuf[:0], cleanNickname)
	return string(nickEncoded[1 : len(nickEncoded)-1])
}

func lookupDefaultPromptJSON(systemPrompt string) (string, bool) {
	promptLen := len(systemPrompt)
	for skillIdx := range promptTemplates {
		for variantIdx := range promptTemplates[skillIdx] {
			tmpl := &promptTemplates[skillIdx][variantIdx]
			if len(tmpl.defaultFull) == promptLen && tmpl.defaultFull == systemPrompt {
				return tmpl.defaultFullJSON, true
			}
		}
	}
	return "", false
}

func SkillIDs() []string {
	return slices.Clone(orderedSkillIDs)
}

func mapSafetySkill(code uint8) string {
	switch code {
	case safety.SkillWitnessHelp:
		return SkillWitnessHelp
	case safety.SkillBreathing:
		return SkillBreathing
	case safety.SkillGrounding:
		return SkillGrounding54321
	case safety.SkillDraftMessage:
		return SkillDraftMessage
	case safety.SkillPracticeReply:
		return SkillPracticeReply
	case safety.SkillCyberbullying:
		return SkillCyberbullying
	default:
		return ""
	}
}

func resolveActiveSkillWithDecay(flow, priorSkill string, priorIdleTurns int, analysis safety.ChatInputAnalysis) (string, int) {
	switch flow {
	case FlowBreathing, FlowGrounding54321, FlowDraftMessage, FlowPracticeReply:
		return flow, 0
	}

	matched := mapSafetySkill(analysis.BestSkill)
	if analysis.SkillExitRequested && (matched == "" || matched == priorSkill) {
		return SkillListening, 0
	}
	if matched != "" {
		return matched, 0
	}

	switch priorSkill {
	case SkillBreathing, SkillGrounding54321, SkillDraftMessage, SkillPracticeReply, SkillCyberbullying, SkillWitnessHelp:
		if priorIdleTurns >= skillIdleDecayTurns {
			return SkillListening, 0
		}
		return priorSkill, priorIdleTurns + 1
	default:
		return SkillListening, 0
	}
}

func composeSystemPrompt(activeSkill, nickname string, suggestAdultSupport bool) string {
	variant := 0
	if suggestAdultSupport {
		variant = 1
	}
	tmpl := promptTemplates[routableSkillIndex(activeSkill)][variant]
	if nickname == DefaultAINickname {
		return tmpl.defaultFull
	}

	var builder strings.Builder
	builder.Grow(len(tmpl.prefix) + len(nickname) + len(tmpl.suffix))
	builder.WriteString(tmpl.prefix)
	builder.WriteString(nickname)
	builder.WriteString(tmpl.suffix)
	return builder.String()
}

func hasMarkdownOrNewline(raw string) bool {
	idx := 0
	for idx+8 <= len(raw) {
		sub := raw[idx : idx+8]
		_ = sub[7]
		word := uint64(sub[0]) |
			uint64(sub[1])<<8 |
			uint64(sub[2])<<16 |
			uint64(sub[3])<<24 |
			uint64(sub[4])<<32 |
			uint64(sub[5])<<40 |
			uint64(sub[6])<<48 |
			uint64(sub[7])<<56
		newlineDiff := word ^ 0x0a0a0a0a0a0a0a0a
		crDiff := word ^ 0x0d0d0d0d0d0d0d0d
		starDiff := word ^ 0x2a2a2a2a2a2a2a2a
		underDiff := word ^ 0x5f5f5f5f5f5f5f5f
		tickDiff := word ^ 0x6060606060606060
		tildeDiff := word ^ 0x7e7e7e7e7e7e7e7e
		hitMask := ((newlineDiff - 0x0101010101010101) &^ newlineDiff) |
			((crDiff - 0x0101010101010101) &^ crDiff) |
			((starDiff - 0x0101010101010101) &^ starDiff) |
			((underDiff - 0x0101010101010101) &^ underDiff) |
			((tickDiff - 0x0101010101010101) &^ tickDiff) |
			((tildeDiff - 0x0101010101010101) &^ tildeDiff)
		if (hitMask & 0x8080808080808080) != 0 {
			for lane := 0; lane < 8; lane++ {
				pos := idx + lane
				ch := raw[pos]
				if ch == '\n' || ch == '\r' || ch == '*' || ch == '_' || ch == '`' {
					return true
				}
				if ch == '~' && pos+1 < len(raw) && raw[pos+1] == '~' {
					return true
				}
			}
		}
		idx += 8
	}
	for ; idx < len(raw); idx++ {
		ch := raw[idx]
		if ch == '\n' || ch == '\r' || ch == '*' || ch == '_' || ch == '`' {
			return true
		}
		if ch == '~' && idx+1 < len(raw) && raw[idx+1] == '~' {
			return true
		}
	}
	return false
}

func isWordBoundaryAlphaNumBefore(s string, pos int) bool {
	for pos > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:pos])
		if unicode.Is(unicode.Mn, r) {
			pos -= size
			continue
		}
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	return false
}

func isWordBoundaryAlphaNumAt(s string, pos int) bool {
	for pos < len(s) {
		r, size := utf8.DecodeRuneInString(s[pos:])
		if unicode.Is(unicode.Mn, r) {
			pos += size
			continue
		}
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	return false
}

func isWhitespaceBefore(s string, pos int) bool {
	if pos <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:pos])
	return unicode.IsSpace(r)
}

func isWhitespaceAt(s string, pos int) bool {
	if pos >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[pos:])
	return unicode.IsSpace(r)
}

func stripDoubleMarkers(work string, hasBold, hasUnderline bool) string {
	var lineBuilder strings.Builder
	lineBuilder.Grow(len(work))
	segStart := 0
	for idx := 0; idx < len(work); {
		if idx+1 < len(work) &&
			((hasBold && work[idx] == '*' && work[idx+1] == '*') ||
				(hasUnderline && work[idx] == '_' && work[idx+1] == '_')) {
			if idx > segStart {
				lineBuilder.WriteString(work[segStart:idx])
			}
			idx += 2
			segStart = idx
			continue
		}
		idx++
	}
	if segStart < len(work) {
		lineBuilder.WriteString(work[segStart:])
	}
	return lineBuilder.String()
}

func unwrapPairedDoubleTilde(work string) string {
	if !strings.Contains(work, "~~") {
		return work
	}
	var builder strings.Builder
	segStart := 0
	changed := false
	for idx := 0; idx+1 < len(work); {
		if work[idx] == '~' && work[idx+1] == '~' {
			closeRel := strings.Index(work[idx+2:], "~~")
			if closeRel < 0 {
				break
			}
			closePos := idx + 2 + closeRel
			if !changed {
				builder.Grow(len(work))
			}
			builder.WriteString(work[segStart:idx])
			builder.WriteString(work[idx+2 : closePos])
			idx = closePos + 2
			segStart = idx
			changed = true
			continue
		}
		idx++
	}
	if !changed {
		return work
	}
	if segStart < len(work) {
		builder.WriteString(work[segStart:])
	}
	return builder.String()
}

func unwrapPairedBackticks(work string) string {
	if strings.IndexByte(work, '`') < 0 {
		return work
	}
	if strings.Trim(work, "`") == "" {
		return ""
	}
	var builder strings.Builder
	segStart := 0
	changed := false
	for idx := 0; idx < len(work); {
		if work[idx] == '`' {
			closeRel := strings.IndexByte(work[idx+1:], '`')
			if closeRel < 0 {
				break
			}
			closePos := idx + 1 + closeRel
			if !changed {
				builder.Grow(len(work))
			}
			builder.WriteString(work[segStart:idx])
			builder.WriteString(work[idx+1 : closePos])
			idx = closePos + 1
			segStart = idx
			changed = true
			continue
		}
		idx++
	}
	if !changed {
		return work
	}
	if segStart < len(work) {
		builder.WriteString(work[segStart:])
	}
	return builder.String()
}

func unwrapPairedSingleEmphasis(work string, marker byte, requireWordBoundary bool) string {
	if strings.IndexByte(work, marker) < 0 {
		return work
	}
	var openBuf [16]int
	openStack := openBuf[:0]
	var removeMaskBuf [256]bool
	var removeMask []bool
	if len(work) <= len(removeMaskBuf) {
		removeMask = removeMaskBuf[:len(work)]
	} else {
		removeMask = make([]bool, len(work))
	}
	removedCount := 0

	for idx := 0; idx < len(work); idx++ {
		if work[idx] != marker {
			continue
		}
		if len(openStack) > 0 && !isWhitespaceBefore(work, idx) && (!requireWordBoundary || !isWordBoundaryAlphaNumAt(work, idx+1)) {
			openPos := openStack[len(openStack)-1]
			openStack = openStack[:len(openStack)-1]
			removeMask[openPos] = true
			removeMask[idx] = true
			removedCount += 2
			continue
		}
		if idx+1 >= len(work) || work[idx+1] == marker || isWhitespaceAt(work, idx+1) {
			continue
		}
		if requireWordBoundary {
			if isWordBoundaryAlphaNumBefore(work, idx) {
				continue
			}
		} else if isWordBoundaryAlphaNumBefore(work, idx) && isWordBoundaryAlphaNumAt(work, idx+1) {
			continue
		}
		openStack = append(openStack, idx)
	}
	if removedCount == 0 {
		return work
	}
	var builder strings.Builder
	builder.Grow(len(work) - removedCount)
	segStart := 0
	for pos := 0; pos < len(work); pos++ {
		if !removeMask[pos] {
			continue
		}
		if pos > segStart {
			builder.WriteString(work[segStart:pos])
		}
		segStart = pos + 1
	}
	if segStart < len(work) {
		builder.WriteString(work[segStart:])
	}
	return builder.String()
}

func scanMarkdownLineMarkers(line string) (hasBold, hasUnderline, hasSingleStar, hasSingleUnder, hasBacktick, hasDoubleTilde bool) {
	for idx := 0; idx < len(line); idx++ {
		ch := line[idx]
		switch ch {
		case '*':
			if idx+1 < len(line) && line[idx+1] == '*' {
				hasBold = true
				idx++
			} else {
				hasSingleStar = true
			}
		case '_':
			if idx+1 < len(line) && line[idx+1] == '_' {
				hasUnderline = true
				idx++
			} else {
				hasSingleUnder = true
			}
		case '`':
			hasBacktick = true
		case '~':
			if idx+1 < len(line) && line[idx+1] == '~' {
				hasDoubleTilde = true
				idx++
			}
		}
	}
	return hasBold, hasUnderline, hasSingleStar, hasSingleUnder, hasBacktick, hasDoubleTilde
}

func stripLeadingMarkdownHeadings(trimmed string) string {
	for strings.HasPrefix(trimmed, "#") {
		rest := strings.TrimLeft(trimmed, "#")
		if strings.HasPrefix(rest, " ") {
			trimmed = strings.TrimSpace(rest)
		} else {
			break
		}
	}
	return trimmed
}

func cleanMarkdownLine(trimmed string) string {
	work := stripLeadingMarkdownHeadings(trimmed)
	hasBullet := false
	for {
		prev := work
		if !hasBullet && len(work) >= 2 && work[0] == '*' && work[1] == ' ' {
			hasBullet = true
			work = strings.TrimSpace(work[2:])
		}
		hasBold, hasUnderline, hasSingleStar, hasSingleUnder, hasBacktick, hasDoubleTilde := scanMarkdownLineMarkers(work)
		if !hasBold && !hasUnderline && !hasSingleStar && !hasSingleUnder && !hasBacktick && !hasDoubleTilde {
			work = stripLeadingMarkdownHeadings(work)
			if work == prev {
				break
			}
			continue
		}
		if hasBold || hasUnderline {
			work = stripDoubleMarkers(work, hasBold, hasUnderline)
		}
		if hasDoubleTilde {
			work = unwrapPairedDoubleTilde(work)
		}
		if hasBacktick {
			work = unwrapPairedBackticks(work)
		}
		if hasSingleStar || hasBold {
			work = unwrapPairedSingleEmphasis(work, '*', false)
		}
		if hasSingleUnder || hasUnderline {
			work = unwrapPairedSingleEmphasis(work, '_', true)
		}
		work = strings.TrimSpace(work)
		if !hasBullet {
			work = stripLeadingMarkdownHeadings(work)
		}
		if work == prev {
			break
		}
	}
	cleaned := strings.TrimSpace(work)
	if cleaned == "" {
		return ""
	}
	if hasBullet {
		return "- " + cleaned
	}
	return cleaned
}

func isPunctuationOnlyLine(s string) bool {
	hasVisible := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		hasVisible = true
		if !unicode.IsPunct(r) {
			return false
		}
	}
	return hasVisible
}

func formatModelReplyTracked(raw string, stripTrailingPunctuation bool, joinProseLines bool) (string, bool) {
	trimmedRaw := strings.TrimSpace(raw)
	if trimmedRaw == "" {
		return "", false
	}
	if trimmedRaw[0] != '#' && !(len(trimmedRaw) >= 2 && trimmedRaw[0] == '*' && trimmedRaw[1] == ' ') {
		if !hasMarkdownOrNewline(trimmedRaw) {
			if stripTrailingPunctuation {
				return stripTrailingPunctuationTrimmed(trimmedRaw), false
			}
			return trimmedRaw, false
		}
	}

	var cleanedBuf [16]string
	cleaned := cleanedBuf[:0]
	blankRun := 0
	hasStructuredList := false
	mayAlterTokens := false
	totalBytes := 0

	hasCR := strings.IndexByte(raw, '\r') >= 0
	for pos := 0; pos <= len(raw); {
		var lineEnd int
		if !hasCR {
			if rel := strings.IndexByte(raw[pos:], '\n'); rel >= 0 {
				lineEnd = pos + rel
			} else {
				lineEnd = len(raw)
			}
		} else {
			rel := strings.IndexAny(raw[pos:], "\r\n")
			if rel >= 0 {
				lineEnd = pos + rel
			} else {
				lineEnd = len(raw)
			}
		}
		line := raw[pos:lineEnd]
		if lineEnd < len(raw) {
			if raw[lineEnd] == '\r' && lineEnd+1 < len(raw) && raw[lineEnd+1] == '\n' {
				pos = lineEnd + 2
			} else {
				pos = lineEnd + 1
			}
		} else {
			pos = len(raw) + 1
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(cleaned) > 0 && blankRun == 0 {
				cleaned = append(cleaned, "")
				blankRun = 1
				totalBytes++
			}
			continue
		}

		afterMarkdown := cleanMarkdownLine(trimmed)
		if afterMarkdown != trimmed {
			mayAlterTokens = true
			trimmed = afterMarkdown
		}
		if trimmed == "" {
			mayAlterTokens = true
			continue
		}
		if bodyOff := listLineBodyOffset(trimmed); bodyOff > 0 {
			if stripTrailingPunctuation {
				if bodyCleaned, _ := stripTrailingAndCleanLine(trimmed[bodyOff:]); bodyCleaned == "" {
					mayAlterTokens = true
					continue
				}
			}
			hasStructuredList = true
		}
		if stripTrailingPunctuation && !joinProseLines {
			var altered bool
			trimmed, altered = stripTrailingAndCleanLine(trimmed)
			if altered {
				mayAlterTokens = true
			}
			if trimmed == "" {
				mayAlterTokens = true
				continue
			}
		}
		blankRun = 0
		cleaned = append(cleaned, trimmed)
		totalBytes += len(trimmed) + 1
	}

	if joinProseLines && !hasStructuredList {
		joined, alteredByJoin := joinConversationalLines(cleaned, totalBytes)
		if alteredByJoin {
			mayAlterTokens = true
		}
		if joined != "" && (joined[0] == '#' || (len(joined) >= 2 && joined[0] == '*' && joined[1] == ' ') || hasMarkdownOrNewline(joined)) {
			if cleanedJoined := cleanMarkdownLine(joined); cleanedJoined != joined {
				mayAlterTokens = true
				joined = cleanedJoined
			}
		}
		if stripTrailingPunctuation {
			var altered bool
			joined, altered = stripTrailingAndCleanLine(joined)
			if altered {
				mayAlterTokens = true
			}
		}
		return joined, mayAlterTokens
	}

	var out strings.Builder
	out.Grow(totalBytes)
	prevBlank := false
	wroteAny := false
	for _, line := range cleaned {
		if line == "" {
			if wroteAny {
				prevBlank = true
			}
			continue
		}
		if stripTrailingPunctuation && joinProseLines {
			var altered bool
			line, altered = stripTrailingAndCleanLine(line)
			if altered {
				mayAlterTokens = true
			}
			if line == "" {
				mayAlterTokens = true
				continue
			}
		}
		if wroteAny {
			if prevBlank {
				out.WriteString("\n\n")
			} else {
				out.WriteByte('\n')
			}
		}
		out.WriteString(line)
		wroteAny = true
		prevBlank = false
	}

	return strings.TrimSpace(out.String()), mayAlterTokens
}

func listLineBodyOffset(line string) int {
	if strings.HasPrefix(line, "- ") {
		return 2
	}
	if strings.HasPrefix(line, "• ") {
		return len("• ")
	}
	idx := 0
	for idx < len(line) && line[idx] >= '0' && line[idx] <= '9' {
		idx++
	}
	if idx > 0 && idx+1 < len(line) && line[0] != '0' && (line[idx] == '.' || line[idx] == ')') && line[idx+1] == ' ' {
		return idx + 2
	}
	return 0
}

func isStructuredListLine(line string) bool {
	return listLineBodyOffset(line) > 0
}

func joinConversationalLines(lines []string, estimatedLen int) (string, bool) {
	var builder strings.Builder
	builder.Grow(estimatedLen + len(lines))
	lastTrimmed := ""
	altered := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if isPunctuationOnlyLine(trimmed) {
			altered = true
			continue
		}
		if lastTrimmed != "" {
			altered = true
			if endsWithSentencePunctuation(lastTrimmed) {
				builder.WriteByte(' ')
			} else {
				builder.WriteString(". ")
			}
		}
		builder.WriteString(trimmed)
		lastTrimmed = trimmed
	}
	return strings.TrimSpace(builder.String()), altered
}

func endsWithSentencePunctuation(s string) bool {
	trimmed := s
	for len(trimmed) > 0 {
		if trimmed[len(trimmed)-1] == '"' {
			trimmed = trimmed[:len(trimmed)-1]
		} else if strings.HasSuffix(trimmed, "”") {
			trimmed = trimmed[:len(trimmed)-len("”")]
		} else {
			break
		}
	}
	if trimmed == "" {
		return false
	}
	switch trimmed[len(trimmed)-1] {
	case '.', '?', '!', ':', ',', ';':
		return true
	default:
		return strings.HasSuffix(trimmed, "…")
	}
}

func stripTrailingLinePunctuation(line string) string {
	return stripTrailingPunctuationTrimmed(strings.TrimSpace(line))
}

func stripTrailingAndCleanLine(line string) (string, bool) {
	stripped := stripTrailingLinePunctuation(line)
	if stripped == "" {
		return "", true
	}
	if stripped != line {
		if recleaned := cleanMarkdownLine(stripped); recleaned != stripped {
			return stripTrailingLinePunctuation(recleaned), true
		}
	}
	return stripped, false
}

func trimRightSpace(s string) string {
	for len(s) > 0 {
		if s[len(s)-1] < utf8.RuneSelf {
			switch s[len(s)-1] {
			case ' ', '\t', '\n', '\v', '\f', '\r':
				s = s[:len(s)-1]
				continue
			default:
				return s
			}
		}
		r, size := utf8.DecodeLastRuneInString(s)
		if !unicode.IsSpace(r) {
			return s
		}
		s = s[:len(s)-size]
	}
	return s
}

func stripTrailingPunctuationTrimmed(trimmed string) string {
	for trimmed != "" {
		last := trimmed[len(trimmed)-1]
		if last == '.' {
			if len(trimmed) >= 2 && trimmed[len(trimmed)-2] == '.' {
				return trimmed
			}
			trimmed = trimRightSpace(trimmed[:len(trimmed)-1])
			continue
		}
		if last == '!' {
			if len(trimmed) >= 2 && trimmed[len(trimmed)-2] == '?' {
				return trimmed
			}
			trimmed = trimRightSpace(strings.TrimRight(trimmed, "!"))
			continue
		}
		return trimmed
	}
	return ""
}
