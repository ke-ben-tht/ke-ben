package ai

import (
	"embed"
	"fmt"
	"slices"
	"strings"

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
	loadedSkills    = loadEmbeddedSkills()
	promptTemplates = buildPromptTemplates(loadedSkills)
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

func loadEmbeddedSkills() map[string]string {
	skills := make(map[string]string, len(orderedSkillIDs))
	for _, id := range orderedSkillIDs {
		raw, err := embeddedSkillsFS.ReadFile("skills/" + id + ".md")
		if err != nil {
			panic(fmt.Sprintf("ai: missing embedded skill %q: %v", id, err))
		}
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" {
			panic(fmt.Sprintf("ai: empty embedded skill %q", id))
		}
		skills[id] = trimmed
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
	var nickBuf [256]byte
	nickEncoded := appendJSONString(nickBuf[:0], cleanNickname)
	return string(nickEncoded[1 : len(nickEncoded)-1])
}

func composeSystemPromptJSON(skillIdx, variant int, cleanNickname string) string {
	tmpl := &promptTemplates[skillIdx][variant]
	if cleanNickname == DefaultAINickname {
		return tmpl.defaultFullJSON
	}
	nickBody := encodeNicknameJSONBody(cleanNickname)
	var builder strings.Builder
	builder.Grow(len(tmpl.prefixJSON) + len(nickBody) + len(tmpl.suffixJSON))
	builder.WriteString(tmpl.prefixJSON)
	builder.WriteString(nickBody)
	builder.WriteString(tmpl.suffixJSON)
	return builder.String()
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

func resolveActiveSkill(flow, priorSkill, userMessage string) string {
	switch flow {
	case FlowBreathing, FlowGrounding54321, FlowDraftMessage, FlowPracticeReply:
		return flow
	}
	if strings.TrimSpace(userMessage) == "" {
		return resolveActiveSkillFromAnalysis(flow, priorSkill, safety.ChatInputAnalysis{})
	}
	return resolveActiveSkillFromAnalysis(flow, priorSkill, safety.AnalyzeChatInput(userMessage))
}

func resolveActiveSkillFromAnalysis(flow, priorSkill string, analysis safety.ChatInputAnalysis) string {
	skill, _ := resolveActiveSkillWithDecay(flow, priorSkill, 0, analysis)
	return skill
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

func cleanReplyFormatting(raw string, stripTrailingPunctuation bool) string {
	return formatModelReply(raw, stripTrailingPunctuation, false)
}

func formatModelReply(raw string, stripTrailingPunctuation bool, joinProseLines bool) string {
	formatted, _ := formatModelReplyTracked(raw, stripTrailingPunctuation, joinProseLines)
	return formatted
}

func hasMarkdownOrNewlineFast(raw string) bool {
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
		hitMask := ((newlineDiff - 0x0101010101010101) &^ newlineDiff) |
			((crDiff - 0x0101010101010101) &^ crDiff) |
			((starDiff - 0x0101010101010101) &^ starDiff) |
			((underDiff - 0x0101010101010101) &^ underDiff)
		if (hitMask & 0x8080808080808080) != 0 {
			for lane := 0; lane < 8; lane++ {
				pos := idx + lane
				ch := raw[pos]
				if ch == '\n' || ch == '\r' {
					return true
				}
				if (ch == '*' || ch == '_') && pos+1 < len(raw) && raw[pos+1] == ch {
					return true
				}
			}
		}
		idx += 8
	}
	for ; idx < len(raw); idx++ {
		ch := raw[idx]
		if ch == '\n' || ch == '\r' {
			return true
		}
		if (ch == '*' || ch == '_') && idx+1 < len(raw) && raw[idx+1] == ch {
			return true
		}
	}
	return false
}

func scanMarkdownMarkers(line string) (hasBold bool, hasUnderline bool) {
	for idx := 0; idx+1 < len(line); idx++ {
		ch := line[idx]
		if ch == '*' && line[idx+1] == '*' {
			hasBold = true
			if hasUnderline {
				return true, true
			}
			idx++
		} else if ch == '_' && line[idx+1] == '_' {
			hasUnderline = true
			if hasBold {
				return true, true
			}
			idx++
		}
	}
	return hasBold, hasUnderline
}

func cleanMarkdownLine(trimmed string) string {
	hasBullet := len(trimmed) >= 2 && trimmed[0] == '*' && trimmed[1] == ' '
	scanStart := 0
	if hasBullet {
		scanStart = 2
	}
	hasBold, hasUnderline := scanMarkdownMarkers(trimmed[scanStart:])
	if !hasBullet && !hasBold && !hasUnderline {
		return trimmed
	}
	work := trimmed
	if hasBullet {
		work = strings.TrimSpace(trimmed[2:])
	}
	if !hasBold && !hasUnderline {
		if work == "" {
			return ""
		}
		return "- " + work
	}
	var lineBuilder strings.Builder
	extra := 0
	if hasBullet {
		extra = 2
	}
	lineBuilder.Grow(len(work) + extra)
	if hasBullet {
		lineBuilder.WriteString("- ")
	}
	if hasBold && hasUnderline {
		segStart := 0
		for idx := 0; idx < len(work); {
			if idx+1 < len(work) && ((work[idx] == '*' && work[idx+1] == '*') || (work[idx] == '_' && work[idx+1] == '_')) {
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
	} else {
		marker := byte('*')
		if hasUnderline {
			marker = '_'
		}
		segStart := 0
		for idx := 0; idx < len(work); {
			if idx+1 < len(work) && work[idx] == marker && work[idx+1] == marker {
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
	}
	cleaned := strings.TrimSpace(lineBuilder.String())
	if hasBullet && cleaned == "-" {
		return ""
	}
	return cleaned
}

func formatModelReplyTracked(raw string, stripTrailingPunctuation bool, joinProseLines bool) (string, bool) {
	trimmedRaw := strings.TrimSpace(raw)
	if trimmedRaw == "" {
		return "", false
	}
	if trimmedRaw[0] != '#' && !(len(trimmedRaw) >= 2 && trimmedRaw[0] == '*' && trimmedRaw[1] == ' ') {
		if !hasMarkdownOrNewlineFast(trimmedRaw) {
			if stripTrailingPunctuation {
				return stripTrailingTrimmedLinePunctuation(trimmedRaw), false
			}
			return trimmedRaw, false
		}
	}

	var cleanedStack [16]string
	cleaned := cleanedStack[:0]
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

		for strings.HasPrefix(trimmed, "#") {
			rest := strings.TrimLeft(trimmed, "#")
			if strings.HasPrefix(rest, " ") {
				trimmed = strings.TrimSpace(rest)
				mayAlterTokens = true
			} else {
				break
			}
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
		if isStructuredListLine(trimmed) {
			hasStructuredList = true
		}
		if stripTrailingPunctuation && !joinProseLines {
			trimmed = stripTrailingLinePunctuation(trimmed)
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
		joined, joinedMultiple := joinConversationalLines(cleaned, totalBytes)
		if joinedMultiple {
			mayAlterTokens = true
		}
		if stripTrailingPunctuation {
			return stripTrailingLinePunctuation(joined), mayAlterTokens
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
			line = stripTrailingLinePunctuation(line)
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

func isStructuredListLine(line string) bool {
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "• ") {
		return true
	}
	if len(line) >= 3 && line[0] >= '1' && line[0] <= '9' && (line[1] == '.' || line[1] == ')') && line[2] == ' ' {
		return true
	}
	return false
}

func joinConversationalLines(lines []string, estimatedLen int) (string, bool) {
	var builder strings.Builder
	builder.Grow(estimatedLen + len(lines))
	lastTrimmed := ""
	joinedMultiple := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if lastTrimmed != "" {
			joinedMultiple = true
			if endsWithSentencePunctuation(lastTrimmed) {
				builder.WriteByte(' ')
			} else {
				builder.WriteString(". ")
			}
		}
		builder.WriteString(trimmed)
		lastTrimmed = trimmed
	}
	return strings.TrimSpace(builder.String()), joinedMultiple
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
	return stripTrailingTrimmedLinePunctuation(strings.TrimSpace(line))
}

func stripTrailingTrimmedLinePunctuation(trimmed string) string {
	if trimmed == "" {
		return ""
	}
	last := trimmed[len(trimmed)-1]
	if last != '.' && last != '!' {
		return trimmed
	}
	if last == '.' {
		if len(trimmed) >= 2 && trimmed[len(trimmed)-2] == '.' {
			return trimmed
		}
		return strings.TrimRight(trimmed[:len(trimmed)-1], " ")
	}
	if len(trimmed) >= 2 && trimmed[len(trimmed)-2] == '?' {
		return trimmed
	}
	return strings.TrimRight(strings.TrimRight(trimmed, "!"), " ")
}
