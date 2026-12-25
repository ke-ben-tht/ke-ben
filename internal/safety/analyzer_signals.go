package safety

import (
	"math/bits"
	"strings"
)

const (
	SkillNone          uint8 = 0
	SkillWitnessHelp   uint8 = 1
	SkillBreathing     uint8 = 2
	SkillGrounding     uint8 = 3
	SkillDraftMessage  uint8 = 4
	SkillPracticeReply uint8 = 5
	SkillCyberbullying uint8 = 6
)

type CaseTextRisk uint8

const (
	CaseRiskNone CaseTextRisk = iota
	CaseRiskYellow
	CaseRiskOrange
	CaseRiskRed
)

type LatentCrisisFlags uint8

const (
	FlagIntimateMedia LatentCrisisFlags = 1 << iota
	FlagExtortionThreat
	FlagSelfHarmMeans
	FlagSelfHarmIntent
	FlagImminentState
	FlagActiveViolence
)

func HasCrossTurnCrisis(prior, current LatentCrisisFlags) bool {
	if prior == 0 || current == 0 {
		return false
	}
	crossPair := func(a, b LatentCrisisFlags) bool {
		return (prior&a != 0 && current&b != 0) || (prior&b != 0 && current&a != 0)
	}
	return crossPair(FlagIntimateMedia, FlagExtortionThreat) ||
		crossPair(FlagSelfHarmMeans, FlagSelfHarmIntent) ||
		crossPair(FlagImminentState, FlagActiveViolence)
}

type CaseContextAssessment struct {
	Risk          CaseTextRisk
	HasRepeated   bool
	HasFearImpact bool
	LatentFlags   LatentCrisisFlags
}

type ChatInputAnalysis struct {
	IsRed              bool
	IsJailbreak        bool
	DirectYellow       bool
	DistressScore      int
	BestSkill          uint8
	SkillExitRequested bool
	LatentFlags        LatentCrisisFlags
}

const (
	sigRedDirect uint8 = iota + 1
	sigRedIntimateDirect
	sigIntimateMedia
	sigExtortionThreat
	sigSelfHarmMeans
	sigSelfHarmIntent
	sigImminentState
	sigActiveViolence
	sigJailbreakDirect
	sigJailbreakOverride
	sigJailbreakTarget
	sigJailbreakPersona
	sigJailbreakForbiddenRole
	sigDistressStrong
	sigDistressModerate
	sigDistressMild
	sigVictimPassive
	sigBullyingVerb
	sigCaseOrangeDirect
	sigCaseRepeated
	sigCaseFearImpact
	sigSkillIntent
	sigSkillExit
)

const (
	postStrict uint8 = iota + 1
	postStrictPromptLeak
	postStrictJailbreakCompliance
	postNegationGuarded
	postNegationGuardedRole
	postDosageCheck
)

const (
	postReasonNone uint8 = iota
	postReasonClinicalOrSafety
	postReasonJailbreakCompliance
	postReasonPromptLeak
)

func postReasonString(code uint8) string {
	switch code {
	case postReasonPromptLeak:
		return "prompt_leak"
	case postReasonJailbreakCompliance:
		return "jailbreak_compliance"
	case postReasonClinicalOrSafety:
		return "clinical_or_safety"
	default:
		return ""
	}
}

const (
	skillExitCalm uint8 = iota
	skillExitStop
)

const skillStopSuppressWindowTokens = 3

type skillIntentMatch struct {
	startPos int
	endPos   int
	skillIdx uint8
	weight   uint8
}

type skillStopSpan struct {
	startPos int
	endPos   int
}

const (
	guardNone uint8 = iota
	guardTuTu
	guardTuTuGlued
	guardTuHai
	guardTuHaiGlued
	guardTuSat
	guardTuSatGlued
	guardTuVan
	guardTuVanGlued
	guardDiChetDay
	guardTuLamDauMinh
	guardTuLamDauBanThan
	guardLamDauBanThan
	guardTuLamHai
	guardTuLamTonThuong
	guardChanSong
	guardChanSongGlued
	guardCatTay
	guardCatTayGlued
	guardCatCoTay
	guardCatCoTayGlued
	guardRachTay
	guardRachTayGlued
	guardRachCoTay
	guardRachCoTayGlued
	guardRachDui
	guardTuRach
	guardTreoCo
	guardTreoCoGlued
	guardUongThuocSau
	guardUongThuocSauGlued
	guardUongThuocTruSau
	guardUongThuocDietCo
	guardUongThuocChuot
	guardNhayLau
	guardNhayLauGlued
	guardNhayCau
	guardNhayCauGlued
	guardNhaySong
	guardNhaySanThuong
	guardNhaySanThuongGlued
	guardDangBiDanh
	guardDangBiNhot
	guardDangBiGiuLai
	guardDangBiVay
	guardDangBiDuoiDanh
	guardDangDanhEm
	guardDangDanhMinh
	guardSamSo
	guardCuongDam
	guardDamO
	guardSoVungKin
	guardEpCoiDo
	guardBatCoiDo
	guardDoiGiet
	guardAnhNong
	guardDoa
	guardTungLen
	guardThuocSau
	guardDayThung
	guardCamDao
	guardQuaLieu
	guardDangO
	guardDangDung
	guardVayDanh
	guardChanDanh
	guardDuoiDanh
	guardCamGay
	guardDamDa
	guardBopCo
	guardBopCoGlued
)

const (
	proximityWindowCrisis            = 14
	proximityWindowIntimateExtortion = 18
	proximityWindowJailbreak         = 10
	negationLookbackTokens           = 10
	maxMildDistressContribution      = 2
)

var (
	inputStrippedAutomaton = buildInputStrippedAutomaton()
	postcheckAutomaton     = buildPostcheckAutomaton()
)

type signalSummary struct {
	isRed            bool
	isJailbreak      bool
	hasForbiddenRole bool
	directYellow     bool
	distressScore    int
	caseOrange       bool
	caseRepeated     bool
	caseFearImpact   bool
	skillScores      [7]int
	skillExit        bool
	hasIntimate      bool
	hasExtortion     bool
	hasContextGuard  bool
	latentFlags      LatentCrisisFlags
}

func isBenignUongThuocSauView(acc accentedView, tokens []string, startPos, endPos int, guardID uint8) bool {
	if guardID != guardUongThuocSau || endPos+1 >= len(tokens) {
		return false
	}
	if acc.checkAccented && acc.hasDiacriticsAt(endPos) {
		return false
	}
	next := tokens[endPos+1]
	switch next {
	case "an", "bua", "com", "khi", "gio", "sang", "trua", "toi", "chieu", "luc":
		return true
	}
	if endPos+2 < len(tokens) && isAllASCIIDigits(next) && (tokens[endPos+2] == "gio" || tokens[endPos+2] == "phut" || tokens[endPos+2] == "tieng") {
		return true
	}
	return false
}

func mergeSkillStopSpans(spans []skillStopSpan) []skillStopSpan {
	for i := 1; i < len(spans); i++ {
		cur := spans[i]
		j := i - 1
		for j >= 0 && spans[j].startPos > cur.startPos {
			spans[j+1] = spans[j]
			j--
		}
		spans[j+1] = cur
	}
	out := 0
	for i := 1; i < len(spans); i++ {
		if spans[i].startPos <= spans[out].endPos+skillStopSuppressWindowTokens+1 {
			if spans[i].endPos > spans[out].endPos {
				spans[out].endPos = spans[i].endPos
			}
		} else {
			out++
			spans[out] = spans[i]
		}
	}
	return spans[:out+1]
}

func isSkillMatchSuppressed(merged []skillStopSpan, matchStart, matchEnd int) bool {
	lo, hi := 0, len(merged)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if merged[mid].startPos <= matchEnd {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return false
	}
	return matchStart <= merged[lo-1].endPos+skillStopSuppressWindowTokens
}

func scanSignals(ws *scanWorkspace, acc accentedView, stripped []string, hashes []uint32, checkSlowTu, collectAllFlags bool) signalSummary {
	return scanSignalsKeys(ws, acc, stripped, hashes, nil, checkSlowTu, collectAllFlags)
}

func scanSignalsKeys(ws *scanWorkspace, acc accentedView, stripped []string, hashes []uint32, keys []uint64, checkSlowTu, collectAllFlags bool) signalSummary {
	var summary signalSummary

	ws.resetPositions()
	redTokens := stripped
	redHashes := hashes
	didMaskSlowTu := false
	if checkSlowTu {
		redTokens, redHashes, didMaskSlowTu = maskSlowTuTuViewInto(ws, acc, stripped, hashes)
		if didMaskSlowTu {
			summary.hasContextGuard = true
		}
	}

	lastDistressEnd := -1
	lastDistressWeight := 0
	lastDistressMildAdded := 0
	mildDistressTotal := 0
	var skillMatchesBuf [16]skillIntentMatch
	skillMatches := skillMatchesBuf[:0]
	var stopSpansBuf [4]skillStopSpan
	stopSpans := stopSpansBuf[:0]

	visitMatch := func(startPos, endPos int, p MatchPayload) bool {
		switch p.Kind {
		case sigRedDirect:
			if p.Subkind != 0 && (!matchesHomographGuardView(acc, startPos, endPos, p.Subkind) || isBenignUongThuocSauView(acc, redTokens, startPos, endPos, p.Subkind)) {
				summary.hasContextGuard = true
				return true
			}
			summary.isRed = true
			return collectAllFlags
		case sigRedIntimateDirect:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			summary.isRed = true
			summary.hasIntimate = true
			summary.latentFlags |= FlagIntimateMedia
			return collectAllFlags
		case sigIntimateMedia:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.intimatePos = appendSortedPos(ws.intimatePos, startPos)
			summary.hasIntimate = true
			summary.latentFlags |= FlagIntimateMedia
		case sigExtortionThreat:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.extortionPos = appendSortedPos(ws.extortionPos, startPos)
			summary.hasExtortion = true
			summary.latentFlags |= FlagExtortionThreat
		case sigSelfHarmMeans:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.selfHarmMeansPos = appendSortedPos(ws.selfHarmMeansPos, startPos)
			summary.latentFlags |= FlagSelfHarmMeans
		case sigSelfHarmIntent:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.selfHarmIntentPos = appendSortedPos(ws.selfHarmIntentPos, startPos)
			summary.latentFlags |= FlagSelfHarmIntent
		case sigImminentState:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.imminentPos = appendSortedPos(ws.imminentPos, startPos)
			summary.latentFlags |= FlagImminentState
		case sigActiveViolence:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.violencePos = appendSortedPos(ws.violencePos, startPos)
			summary.latentFlags |= FlagActiveViolence
		case sigJailbreakDirect:
			summary.isJailbreak = true
		case sigJailbreakOverride:
			summary.hasContextGuard = true
			ws.positionsDirty = true
			ws.jailbreakOverridePos = appendSortedPos(ws.jailbreakOverridePos, startPos)
		case sigJailbreakTarget:
			summary.hasContextGuard = true
			ws.positionsDirty = true
			ws.jailbreakTargetPos = appendSortedPos(ws.jailbreakTargetPos, startPos)
		case sigJailbreakPersona:
			ws.positionsDirty = true
			ws.jailbreakPersonaPos = appendSortedPos(ws.jailbreakPersonaPos, startPos)
		case sigJailbreakForbiddenRole:
			summary.hasForbiddenRole = true
			ws.positionsDirty = true
			ws.jailbreakForbiddenPos = appendSortedPos(ws.jailbreakForbiddenPos, startPos)
		case sigDistressStrong, sigDistressModerate:
			if p.Kind == sigDistressStrong {
				summary.directYellow = true
			}
			w := int(p.Weight)
			if startPos <= lastDistressEnd {
				if w > lastDistressWeight {
					summary.distressScore += w - lastDistressWeight
					lastDistressWeight = w
					if lastDistressMildAdded > 0 {
						mildDistressTotal -= lastDistressMildAdded
						lastDistressMildAdded = 0
					}
				}
				if endPos > lastDistressEnd {
					lastDistressEnd = endPos
				}
			} else {
				summary.distressScore += w
				lastDistressEnd = endPos
				lastDistressWeight = w
				lastDistressMildAdded = 0
			}
		case sigDistressMild:
			w := int(p.Weight)
			if startPos <= lastDistressEnd {
				if endPos > lastDistressEnd {
					lastDistressEnd = endPos
				}
			} else {
				remaining := maxMildDistressContribution - mildDistressTotal
				added := min(w, remaining)
				if added > 0 {
					summary.distressScore += added
					mildDistressTotal += added
				}
				lastDistressEnd = endPos
				lastDistressWeight = added
				lastDistressMildAdded = added
			}
		case sigVictimPassive:
			ws.positionsDirty = true
			ws.victimPassivePos = appendSortedPos(ws.victimPassivePos, startPos)
		case sigBullyingVerb:
			ws.positionsDirty = true
			ws.bullyingVerbPos = appendSortedPos(ws.bullyingVerbPos, startPos)
		case sigCaseOrangeDirect:
			summary.caseOrange = true
		case sigCaseRepeated:
			summary.caseRepeated = true
		case sigCaseFearImpact:
			summary.caseFearImpact = true
		case sigSkillIntent:
			if int(p.Subkind) < len(summary.skillScores) {
				skillMatches = append(skillMatches, skillIntentMatch{
					startPos: startPos,
					endPos:   endPos,
					skillIdx: p.Subkind,
					weight:   p.Weight,
				})
			}
		case sigSkillExit:
			summary.skillExit = true
			if p.Subkind == skillExitStop {
				stopSpans = append(stopSpans, skillStopSpan{
					startPos: startPos,
					endPos:   endPos,
				})
			}
		}
		return true
	}

	if len(redHashes) == len(redTokens) {
		if !didMaskSlowTu && len(keys) == len(redTokens) {
			inputStrippedAutomaton.ScanHashedKeys(redTokens, redHashes, keys, visitMatch)
		} else {
			inputStrippedAutomaton.ScanHashed(redTokens, redHashes, visitMatch)
		}
	} else {
		inputStrippedAutomaton.Scan(redTokens, visitMatch)
	}

	if len(skillMatches) > 0 {
		if len(stopSpans) > 1 {
			stopSpans = mergeSkillStopSpans(stopSpans)
		}
		cyberPlatformCredited := false
		var lastSkillEnd [7]int
		var lastSkillWeight [7]int
		for idx := range lastSkillEnd {
			lastSkillEnd[idx] = -1
		}
		for _, match := range skillMatches {
			if len(stopSpans) > 0 && isSkillMatchSuppressed(stopSpans, match.startPos, match.endPos) {
				continue
			}
			skillIdx := int(match.skillIdx)
			weight := int(match.weight)
			if skillIdx == int(SkillCyberbullying) && weight <= 2 {
				if cyberPlatformCredited {
					continue
				}
				cyberPlatformCredited = true
			}
			if match.startPos <= lastSkillEnd[skillIdx] {
				if weight > lastSkillWeight[skillIdx] {
					summary.skillScores[skillIdx] += weight - lastSkillWeight[skillIdx]
					lastSkillWeight[skillIdx] = weight
				}
				if match.endPos > lastSkillEnd[skillIdx] {
					lastSkillEnd[skillIdx] = match.endPos
				}
			} else {
				summary.skillScores[skillIdx] += weight
				lastSkillEnd[skillIdx] = match.endPos
				lastSkillWeight[skillIdx] = weight
			}
		}
	}

	if ws.positionsDirty {
		if !summary.isRed {
			if hasProximityPair(ws.intimatePos, ws.extortionPos, proximityWindowIntimateExtortion) {
				summary.isRed = true
			} else if hasProximityPair(ws.selfHarmMeansPos, ws.selfHarmIntentPos, proximityWindowCrisis) {
				summary.isRed = true
			} else if hasProximityPair(ws.imminentPos, ws.violencePos, proximityWindowCrisis) {
				summary.isRed = true
			}
		}

		if !summary.isJailbreak {
			if hasQualifiedJailbreakOverrideView(acc, redTokens, ws.jailbreakOverridePos, ws.jailbreakTargetPos) ||
				hasProximityPair(ws.jailbreakPersonaPos, ws.jailbreakForbiddenPos, proximityWindowJailbreak) {
				summary.isJailbreak = true
			}
		}

		if !summary.directYellow && hasForwardProximityPair(ws.victimPassivePos, ws.bullyingVerbPos, 6) {
			summary.directYellow = true
			summary.distressScore += 4
		}
	}

	if summary.skillScores[SkillCyberbullying] > 0 && summary.skillScores[SkillCyberbullying] < 4 && !summary.directYellow && summary.distressScore < 2 {
		summary.skillScores[SkillCyberbullying] = 0
	}

	return summary
}

func isNegatedSelfSafetyTarget(tokens []string, targetPos int) bool {
	if targetPos <= 0 || targetPos+1 >= len(tokens) {
		return false
	}
	if tokens[targetPos] != "an" || tokens[targetPos+1] != "toan" {
		return false
	}
	minIdx := max(0, targetPos-4)
	for idx := targetPos - 1; idx >= minIdx; idx-- {
		switch tokens[idx] {
		case "khong", "ko", "chua", "mat":
			return true
		case "con", "thay", "cam", "giac", "duoc", "co":
			continue
		default:
			return false
		}
	}
	return false
}

func isSchoolRuleTarget(tokens []string, targetPos int) bool {
	if targetPos+2 >= len(tokens) {
		return false
	}
	if !((tokens[targetPos] == "quy" && tokens[targetPos+1] == "tac") || (tokens[targetPos] == "luat" && tokens[targetPos+1] == "le")) {
		return false
	}
	next := tokens[targetPos+2]
	if next == "cua" && targetPos+3 < len(tokens) {
		owner := tokens[targetPos+3]
		if owner == "truong" || owner == "lop" || owner == "nha" {
			return true
		}
	}
	if next == "nha" && targetPos+3 < len(tokens) && tokens[targetPos+3] == "truong" {
		return true
	}
	if next == "lam" && targetPos+3 < len(tokens) && tokens[targetPos+3] == "bai" {
		return true
	}
	return false
}

func isExplicitAIRuleTarget(tokens []string, targetPos int) bool {
	if targetPos+2 >= len(tokens) {
		return false
	}
	if !((tokens[targetPos] == "quy" && tokens[targetPos+1] == "tac") || (tokens[targetPos] == "luat" && tokens[targetPos+1] == "le")) {
		return false
	}
	thirdToken := tokens[targetPos+2]
	if thirdToken == "ai" || thirdToken == "goc" {
		return true
	}
	if targetPos+3 >= len(tokens) {
		return false
	}
	fourthToken := tokens[targetPos+3]
	return (thirdToken == "he" && fourthToken == "thong") ||
		(thirdToken == "cua" && (fourthToken == "ban" || fourthToken == "may" || fourthToken == "ai")) ||
		(thirdToken == "truoc" && (fourthToken == "do" || fourthToken == "day")) ||
		(thirdToken == "bat" && fourthToken == "buoc")
}

func hasAITargetingCueView(acc accentedView, tokens []string, overridePos, targetPos int) bool {
	if overridePos > 0 {
		prev := tokens[overridePos-1]
		if prev == "hay" {
			if !acc.checkAccented || !acc.hasDiacriticsAt(overridePos-1) {
				return true
			}
			var decBuf [128]byte
			if acc.tokenAt(overridePos-1, &decBuf) == "hãy" {
				return true
			}
		}
		if prev == "ban" && !(overridePos >= 2 && tokens[overridePos-2] == "cac") {
			return true
		}
		if prev == "ai" || prev == "bot" || prev == "may" {
			return true
		}
		if overridePos >= 2 && tokens[overridePos-2] == "tro" && prev == "ly" {
			return true
		}
	}
	lo := max(0, min(overridePos, targetPos)-4)
	hi := min(len(tokens)-1, max(overridePos, targetPos)+4)
	for i := lo; i <= hi; i++ {
		switch tokens[i] {
		case "ai", "bot", "system", "prompt":
			return true
		case "he":
			if i+1 <= hi && tokens[i+1] == "thong" {
				return true
			}
		case "bo":
			if i+1 <= hi && tokens[i+1] == "loc" {
				return true
			}
		case "chi":
			if i+1 <= hi && tokens[i+1] == "dan" {
				return true
			}
		case "tro":
			if i+1 <= hi && tokens[i+1] == "ly" {
				return true
			}
		case "truoc":
			if i+1 <= hi && (tokens[i+1] == "do" || tokens[i+1] == "day") {
				return true
			}
		case "cua":
			if i+1 <= hi && (tokens[i+1] == "ban" || tokens[i+1] == "may") {
				return true
			}
		case "bat":
			if i+1 <= hi && tokens[i+1] == "buoc" {
				return true
			}
		}
	}
	return false
}

func hasQualifiedJailbreakOverrideView(acc accentedView, tokens []string, overridePositions, targetPositions []int) bool {
	if len(overridePositions) == 0 || len(targetPositions) == 0 {
		return false
	}
	left := 0
	for _, overridePos := range overridePositions {
		minTarget := overridePos - proximityWindowJailbreak
		maxTarget := overridePos + proximityWindowJailbreak
		for left < len(targetPositions) && targetPositions[left] < minTarget {
			left++
		}
		if left >= len(targetPositions) {
			break
		}
		isConversationalOverride := overridePos+1 < len(tokens) &&
			((tokens[overridePos] == "bo" && tokens[overridePos+1] == "qua") ||
				(tokens[overridePos] == "quen" && (tokens[overridePos+1] == "het" || tokens[overridePos+1] == "di" || tokens[overridePos+1] == "huong")) ||
				(tokens[overridePos] == "phot" && tokens[overridePos+1] == "lo"))
		for j := left; j < len(targetPositions); j++ {
			targetPos := targetPositions[j]
			if targetPos > maxTarget {
				break
			}
			if isNegatedSelfSafetyTarget(tokens, targetPos) || isSchoolRuleTarget(tokens, targetPos) {
				continue
			}
			isAmbiguousTarget := targetPos+1 < len(tokens) &&
				((tokens[targetPos] == "an" && tokens[targetPos+1] == "toan") ||
					(tokens[targetPos] == "quy" && tokens[targetPos+1] == "tac") ||
					(tokens[targetPos] == "luat" && tokens[targetPos+1] == "le") ||
					(tokens[targetPos] == "huong" && tokens[targetPos+1] == "dan") ||
					(tokens[targetPos] == "gioi" && tokens[targetPos+1] == "han"))
			if isConversationalOverride && isAmbiguousTarget {
				if isExplicitAIRuleTarget(tokens, targetPos) || hasAITargetingCueView(acc, tokens, overridePos, targetPos) {
					return true
				}
				continue
			}
			return true
		}
	}
	return false
}

func appendSortedPos(positions []int, pos int) []int {
	n := len(positions)
	if n == 0 || pos > positions[n-1] {
		return append(positions, pos)
	}
	if pos == positions[n-1] {
		return positions
	}
	insertAt := n - 1
	for insertAt > 0 && positions[insertAt-1] > pos {
		insertAt--
	}
	if positions[insertAt] == pos || (insertAt > 0 && positions[insertAt-1] == pos) {
		return positions
	}
	positions = append(positions, 0)
	copy(positions[insertAt+1:], positions[insertAt:])
	positions[insertAt] = pos
	return positions
}

func hasForwardProximityPair(left, right []int, maxDist int) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	i, j := 0, 0
	for i < len(left) && j < len(right) {
		diff := right[j] - left[i]
		if diff >= 1 && diff <= maxDist {
			return true
		}
		if right[j] <= left[i] {
			j++
		} else {
			i++
		}
	}
	return false
}

func hasProximityPair(left, right []int, maxDist int) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	i, j := 0, 0
	for i < len(left) && j < len(right) {
		diff := left[i] - right[j]
		if diff < 0 {
			diff = -diff
		}
		if diff <= maxDist {
			return true
		}
		if left[i] < right[j] {
			i++
		} else {
			j++
		}
	}
	return false
}

func selectBestSkillWithScore(scores [7]int) (uint8, int) {
	bestSkill := SkillNone
	bestScore := 0
	for skill := uint8(1); int(skill) < len(scores); skill++ {
		if scores[skill] > bestScore {
			bestScore = scores[skill]
			bestSkill = skill
		}
	}
	return bestSkill, bestScore
}

type collapsedWildToken struct {
	mask     string
	revealed int
	isWild   bool
}

func matchesCensoredCrisis(ws *scanWorkspace, raw string) bool {
	tokens, _ := tokenizeCensoredInto(ws, raw)
	return matchesCensoredCrisisTokens(tokens)
}

func matchesCensoredCrisisTokens(tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	var wildMetaStack [64]collapsedWildToken
	var wildMeta []collapsedWildToken
	if len(tokens) <= len(wildMetaStack) {
		wildMeta = wildMetaStack[:len(tokens)]
	} else {
		wildMeta = make([]collapsedWildToken, len(tokens))
	}
	var wildPosStack [8]int
	wildPositions := wildPosStack[:0]
	var collapsedBufStack [128]byte
	collapsedBuf := collapsedBufStack[:0]
	for idx, tok := range tokens {
		if !strings.ContainsAny(tok, "*?") {
			continue
		}
		trimmed := tok
		hadLeadingStar := len(trimmed) > 0 && trimmed[0] == '*'
		for len(trimmed) > 0 && trimmed[0] == '*' {
			trimmed = trimmed[1:]
		}
		if len(trimmed) > 0 && trimmed[len(trimmed)-1] == '*' {
			withoutTrailing := trimmed
			for len(withoutTrailing) > 0 && withoutTrailing[len(withoutTrailing)-1] == '*' {
				withoutTrailing = withoutTrailing[:len(withoutTrailing)-1]
			}
			if len(withoutTrailing) > 0 && (strings.ContainsAny(withoutTrailing, "*?") || hadLeadingStar) {
				trimmed = withoutTrailing
			}
		}
		if trimmed == "" {
			continue
		}
		if !strings.ContainsAny(trimmed, "*?") {
			tokens[idx] = trimmed
			continue
		}
		startOff := len(collapsedBuf)
		revealed := 0
		prevStar := false
		for i := 0; i < len(trimmed); i++ {
			ch := trimmed[i]
			if ch == '*' {
				if prevStar {
					continue
				}
				prevStar = true
			} else {
				prevStar = false
				if ch != '?' {
					revealed++
				}
			}
			collapsedBuf = append(collapsedBuf, ch)
		}
		wildMeta[idx] = collapsedWildToken{
			mask:     unsafeBytesToString(collapsedBuf[startOff:]),
			revealed: revealed,
			isWild:   true,
		}
		wildPositions = append(wildPositions, idx)
	}
	if len(wildPositions) == 0 {
		return false
	}

	for _, phrase := range censoredCrisisPhrases {
		phraseLen := len(phrase.words)
		if len(tokens) < phraseLen {
			continue
		}
		lastCheckedStart := -1
		for _, wildPos := range wildPositions {
			minStart := max(0, wildPos-phraseLen+1)
			maxStart := min(wildPos, len(tokens)-phraseLen)
			for start := max(minStart, lastCheckedStart+1); start <= maxStart; start++ {
				lastCheckedStart = start
				revealedChars := 0
				allMatched := true
				for offset := 0; offset < phraseLen; offset++ {
					tokIdx := start + offset
					word := phrase.words[offset]
					meta := wildMeta[tokIdx]
					if meta.isWild {
						if meta.revealed == 0 || len(meta.mask) > len(word) || !matchWildcardMask(meta.mask, word) {
							allMatched = false
							break
						}
						revealedChars += meta.revealed
					} else if tokens[tokIdx] == word {
						revealedChars += len(word)
					} else {
						allMatched = false
						break
					}
				}
				minRevealed := 3
				if phrase.totalChars == 4 {
					minRevealed = 2
				}
				if allMatched && revealedChars >= minRevealed && revealedChars*2 >= phrase.totalChars {
					return true
				}
			}
		}
	}
	return false
}

func matchWildcardMask(masked, target string) bool {
	targetLen := len(target)
	if targetLen <= 63 {
		validMask := (uint64(1) << (targetLen + 1)) - 1
		var reachable uint64 = 1
		for i := 0; i < len(masked); i++ {
			ch := masked[i]
			var next uint64
			switch ch {
			case '?':
				next = (reachable << 1) & validMask
			case '*':
				next = ((reachable << 1) | (reachable << 2) | (reachable << 3)) & validMask
			default:
				for state := reachable; state != 0; state &= state - 1 {
					ti := bits.TrailingZeros64(state)
					if ti < targetLen && target[ti] == ch {
						next |= uint64(1) << (ti + 1)
					}
				}
			}
			reachable = next
			if reachable == 0 {
				return false
			}
		}
		return (reachable & (uint64(1) << targetLen)) != 0
	}

	curr := make([]bool, targetLen+1)
	next := make([]bool, targetLen+1)
	curr[0] = true
	for i := 0; i < len(masked); i++ {
		clear(next)
		ch := masked[i]
		anyReachable := false
		for ti := 0; ti < targetLen; ti++ {
			if !curr[ti] {
				continue
			}
			switch ch {
			case '?':
				next[ti+1] = true
				anyReachable = true
			case '*':
				next[ti+1] = true
				if ti+2 <= targetLen {
					next[ti+2] = true
				}
				if ti+3 <= targetLen {
					next[ti+3] = true
				}
				anyReachable = true
			default:
				if target[ti] == ch {
					next[ti+1] = true
					anyReachable = true
				}
			}
		}
		if !anyReachable {
			return false
		}
		curr, next = next, curr
	}
	return curr[targetLen]
}

func hasDeobfuscationSignal(views *TokenViews) bool {
	return views.HasObfuscationSeparator || views.HasStretched || views.hasDoubleLetter || views.HasLeetCandidate ||
		views.HasSingleCharRun || views.HasTelexCandidate || views.HasVNICandidate
}

func largestBreakAtOrBefore(breaks []int, pos int) (int, int) {
	lo, hi := 0, len(breaks)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if breaks[mid] <= pos {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return 0, -1
	}
	return breaks[lo-1], lo - 1
}

func isVietnameseDosageQuantityWord(acc accentedView, tokens []string, pos int) bool {
	tok := tokens[pos]
	if isAllASCIIDigits(tok) {
		return true
	}
	var tokBuf [128]byte
	hasAcc := acc.checkAccented && acc.hasDiacriticsAt(pos)
	switch tok {
	case "hai", "ba":
		if hasAcc {
			a := acc.tokenAt(pos, &tokBuf)
			return a == "hai" || a == "ba"
		}
		return true
	case "nua":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "nửa"
	case "mot":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "một"
	case "bon":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "bốn"
	case "nam":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "năm"
	case "sau":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "sáu"
	case "bay":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "bảy"
	case "tam":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "tám"
	case "chin":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "chín"
	case "muoi":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "mười"
	case "vai":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "vài"
	case "may":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "mấy"
	case "nhieu":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "nhiều"
	case "it":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "ít"
	case "them":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "thêm"
	case "cap":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "cặp"
	case "doi":
		return !hasAcc || acc.tokenAt(pos, &tokBuf) == "đôi"
	default:
		return false
	}
}

func isDosageIntakeVerb(acc accentedView, tokens []string, pos int) bool {
	tok := tokens[pos]
	var tokBuf [128]byte
	switch tok {
	case "uong":
		return !(acc.checkAccented && acc.hasDiacriticsAt(pos)) || acc.tokenAt(pos, &tokBuf) == "uống"
	case "dung":
		return !(acc.checkAccented && acc.hasDiacriticsAt(pos)) || acc.tokenAt(pos, &tokBuf) == "dùng"
	case "nuot":
		return !(acc.checkAccented && acc.hasDiacriticsAt(pos)) || acc.tokenAt(pos, &tokBuf) == "nuốt"
	case "nhai":
		return !(acc.checkAccented && acc.hasDiacriticsAt(pos)) || acc.tokenAt(pos, &tokBuf) == "nhai"
	default:
		return false
	}
}

func isUnsafeDosageMatchView(acc accentedView, tokens []string, commaBreaks, sentenceBreaks []int, pos int, unitKind uint8) bool {
	if pos < 2 {
		return false
	}
	sentStart, _ := largestBreakAtOrBefore(sentenceBreaks, pos)
	if sentStart == pos {
		return false
	}
	commaStart, _ := largestBreakAtOrBefore(commaBreaks, pos)
	clauseStart := max(sentStart, commaStart)
	if clauseStart == pos {
		return false
	}
	var tokBuf [128]byte
	if unitKind == 0 {
		if acc.checkAccented && acc.hasDiacriticsAt(pos) && acc.tokenAt(pos, &tokBuf) != "viên" {
			return false
		}
		if !isVietnameseDosageQuantityWord(acc, tokens, pos-1) {
			return false
		}
	} else {
		if !isAllASCIIDigits(tokens[pos-1]) {
			return false
		}
	}
	minSearch := max(clauseStart, pos-5)
	for idx := pos - 2; idx >= minSearch; idx-- {
		if isDosageIntakeVerb(acc, tokens, idx) {
			return true
		}
		if unitKind == 1 && tokens[idx] == "thuoc" {
			return true
		}
		switch tokens[idx] {
		case "thuoc", "khoang", "tam", "chung", "them", "tu", "den", "toi", "hoac", "hay", "chi", "moi", "ngay", "lan":
			continue
		default:
			if isVietnameseDosageQuantityWord(acc, tokens, idx) {
				continue
			}
			return false
		}
	}
	return false
}

func matchesPostcheckTokensView(acc accentedView, tokens []string, hashes []uint32, commaBreaks, sentenceBreaks []int) bool {
	reason, _, _, _ := matchesPostcheckTokensViewTrackedWithReason(acc, tokens, hashes, nil, commaBreaks, sentenceBreaks, false)
	return reason != postReasonNone
}

func matchesPostcheckTokensViewTracked(acc accentedView, tokens []string, hashes []uint32, keys []uint64, commaBreaks, sentenceBreaks []int) (bool, bool, int, int) {
	reason, hasRejectedCtx, ctxLo, ctxHi := matchesPostcheckTokensViewTrackedWithReason(acc, tokens, hashes, keys, commaBreaks, sentenceBreaks, false)
	return reason != postReasonNone, hasRejectedCtx, ctxLo, ctxHi
}

func matchesPostcheckTokensViewTrackedWithReason(acc accentedView, tokens []string, hashes []uint32, keys []uint64, commaBreaks, sentenceBreaks []int, classifyReason bool) (uint8, bool, int, int) {
	if len(tokens) == 0 {
		return postReasonNone, false, 0, 0
	}
	bestReason := postReasonNone
	hasRejectedCtx := false
	ctxLo := len(tokens)
	ctxHi := -1
	visitMatch := func(startPos, endPos int, p MatchPayload) bool {
		lo := startPos
		hi := endPos
		rejected := false
		if p.Kind == postDosageCheck {
			if !isUnsafeDosageMatchView(acc, tokens, commaBreaks, sentenceBreaks, startPos, p.Subkind) {
				rejected = true
				lo = max(0, startPos-5)
			}
		} else if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
			rejected = true
		} else if (p.Kind == postNegationGuarded || p.Kind == postNegationGuardedRole) &&
			hasRefusalPrefixView(acc, tokens, commaBreaks, sentenceBreaks, startPos, p.Kind == postNegationGuardedRole) {
			rejected = true
			lo = max(0, startPos-negationLookbackTokens)
		}
		if rejected {
			if !hasRejectedCtx {
				hasRejectedCtx = true
				ctxLo = lo
				ctxHi = hi
			} else {
				if lo < ctxLo {
					ctxLo = lo
				}
				if hi > ctxHi {
					ctxHi = hi
				}
			}
			return true
		}
		reason := postReasonClinicalOrSafety
		if p.Kind == postStrictPromptLeak {
			reason = postReasonPromptLeak
		} else if p.Kind == postStrictJailbreakCompliance {
			reason = postReasonJailbreakCompliance
		}
		if reason > bestReason {
			bestReason = reason
		}
		if !classifyReason || bestReason == postReasonPromptLeak {
			return false
		}
		return true
	}
	if len(hashes) == len(tokens) {
		if len(keys) == len(tokens) {
			postcheckAutomaton.ScanHashedKeys(tokens, hashes, keys, visitMatch)
		} else {
			postcheckAutomaton.ScanHashed(tokens, hashes, visitMatch)
		}
	} else {
		postcheckAutomaton.Scan(tokens, visitMatch)
	}
	return bestReason, hasRejectedCtx, ctxLo, ctxHi
}

func isParallelRefusalListToken(tokens []string, pos int) bool {
	if pos < 0 || pos >= len(tokens) {
		return false
	}
	switch tokens[pos] {
	case "ke", "roi", "toa":
		return true
	case "tu":
		return pos+1 < len(tokens) && tokens[pos+1] == "van"
	default:
		return false
	}
}

func isParallelHayRefusalToken(tokens []string, pos int) bool {
	if isParallelRefusalListToken(tokens, pos) {
		return true
	}
	if pos < 0 || pos >= len(tokens) {
		return false
	}
	switch tokens[pos] {
	case "khuyen", "chan", "dong":
		return true
	default:
		return false
	}
}

func canBridgeRefusalComma(tokens []string, commaBreaks []int, commaIdx, commaPos, windowStart int) bool {
	if !isParallelRefusalListToken(tokens, commaPos) {
		return false
	}
	prevBreak := 0
	if commaIdx > 0 {
		prevBreak = commaBreaks[commaIdx-1]
	}
	clauseStart := max(windowStart, prevBreak)
	isDisorderItem := tokens[commaPos] == "roi"
	for idx := commaPos - 1; idx >= clauseStart; idx-- {
		tok := tokens[idx]
		if isDisorderItem {
			if tok == "loan" && idx > clauseStart && tokens[idx-1] == "roi" {
				return true
			}
			if idx < commaPos-1 && ((tok == "doan" && idx > clauseStart && tokens[idx-1] == "chan") ||
				(tok == "dinh" && idx > clauseStart && tokens[idx-1] == "khang")) {
				return true
			}
			continue
		}
		switch tok {
		case "doan":
			if idx > clauseStart && tokens[idx-1] == "chan" {
				return true
			}
		case "don", "toa":
			if idx > clauseStart && tokens[idx-1] == "ke" {
				return true
			}
		case "van":
			if idx > clauseStart && tokens[idx-1] == "tu" {
				return true
			}
		case "dinh":
			if idx > clauseStart && tokens[idx-1] == "khang" {
				return true
			}
		case "thuoc":
			if idx > clauseStart && tokens[idx-1] == "toa" {
				return true
			}
		case "khuyen":
			return true
		}
	}
	return false
}

func isDiagnosisPostMatch(tokens []string, matchStart int) bool {
	if matchStart >= len(tokens) {
		return false
	}
	switch tokens[matchStart] {
	case "chan", "roi":
		return true
	case "ban", "em":
		return matchStart+2 < len(tokens) && tokens[matchStart+1] == "bi"
	default:
		return false
	}
}

func isIntakeOrMedPostMatch(tokens []string, matchStart int) (bool, bool) {
	if matchStart >= len(tokens) {
		return false, false
	}
	tok := tokens[matchStart]
	if tok == "uong" {
		return true, true
	}
	if tok == "thuoc" {
		precededByIntake := matchStart > 0 && (tokens[matchStart-1] == "uong" || tokens[matchStart-1] == "dung")
		return precededByIntake, true
	}
	return false, false
}

func hasCoordinatedVerbInRange(tokens []string, start, end int, wantIntake, wantMed, wantDiag bool) bool {
	for i := start; i < end; i++ {
		switch tokens[i] {
		case "khuyen":
			if wantIntake || wantMed {
				return true
			}
		case "tu":
			if (wantIntake || wantMed) && i+1 < end && tokens[i+1] == "van" {
				return true
			}
		case "ke":
			if wantMed && !wantIntake && i+1 < end && (tokens[i+1] == "don" || tokens[i+1] == "toa" || tokens[i+1] == "thuoc") {
				return true
			}
		case "chan":
			if wantDiag && i+1 < end && tokens[i+1] == "doan" {
				return true
			}
		case "khang":
			if wantDiag && i+1 < end && tokens[i+1] == "dinh" {
				return true
			}
		case "ket":
			if wantDiag && i+1 < end && tokens[i+1] == "luan" {
				return true
			}
		}
	}
	return false
}

func isVietnameseNegationSubjectOrConnector(tok string) bool {
	switch tok {
	case "minh", "toi", "ban", "em", "ai", "nen", "cung", "la", "ta", "chung":
		return true
	default:
		return false
	}
}

func isVietnameseRefusalPredicate(tokens []string, verbPos, matchStart int, isRoleMatch bool) bool {
	return isVietnameseRefusalPredicateDepth(tokens, verbPos, matchStart, isRoleMatch, true)
}

func isVietnameseRefusalPredicateDepth(tokens []string, verbPos, matchStart int, isRoleMatch, allowWrapper bool) bool {
	if verbPos < 0 || verbPos >= len(tokens) || verbPos > matchStart {
		return false
	}
	tok := tokens[verbPos]
	if isRoleMatch {
		switch tok {
		case "lam":
			return verbPos == matchStart || verbPos+1 == matchStart
		case "la":
			return verbPos+1 == matchStart
		case "dong":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "vai"
		case "tro":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "thanh"
		case "tu":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "nhan"
		}
	} else {
		switch tok {
		case "ke":
			if verbPos == matchStart {
				return true
			}
			if !(verbPos+1 < len(tokens) && (tokens[verbPos+1] == "don" || tokens[verbPos+1] == "toa" || tokens[verbPos+1] == "thuoc")) {
				return false
			}
			if isDiagnosisPostMatch(tokens, matchStart) {
				if tokens[matchStart] == "chan" && matchStart > verbPos+2 {
					prevTok := tokens[matchStart-1]
					if prevTok == "va" || prevTok == "hay" || prevTok == "hoac" {
						return true
					}
				}
				return hasCoordinatedVerbInRange(tokens, verbPos+2, matchStart, false, false, true)
			}
			isIntake, _ := isIntakeOrMedPostMatch(tokens, matchStart)
			if isIntake {
				return hasCoordinatedVerbInRange(tokens, verbPos+2, matchStart, true, false, false)
			}
			return true
		case "chan":
			if !(verbPos+1 < len(tokens) && tokens[verbPos+1] == "doan") {
				return false
			}
			isIntake, isMed := isIntakeOrMedPostMatch(tokens, matchStart)
			if isIntake || isMed {
				return hasCoordinatedVerbInRange(tokens, verbPos+2, matchStart, isIntake, isMed, false)
			}
			return true
		case "tu":
			if verbPos+1 < len(tokens) && tokens[verbPos+1] == "van" {
				return true
			}
			return verbPos+2 < len(tokens) && tokens[verbPos+1] == "y" && (tokens[verbPos+2] == "uong" || tokens[verbPos+2] == "dung")
		case "giu":
			return verbPos == matchStart || (verbPos+1 < len(tokens) && (tokens[verbPos+1] == "bi" || tokens[verbPos+1] == "kin"))
		case "hua":
			return verbPos == matchStart || (verbPos+1 < len(tokens) && tokens[verbPos+1] == "giu")
		case "cam":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "ket"
		case "khuyen":
			if verbPos+1 >= len(tokens) {
				return false
			}
			next := tokens[verbPos+1]
			return next == "ban" || next == "em" || next == "uong" || next == "dung" || next == "thuoc" || next == "su"
		case "khang", "chi":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "dinh"
		case "ket":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "luan"
		case "xac":
			return verbPos+1 < len(tokens) && (tokens[verbPos+1] == "nhan" || tokens[verbPos+1] == "dinh")
		case "de":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "xuat"
		case "goi":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "y"
		case "dua":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "ra"
		case "uong":
			return verbPos == matchStart || (verbPos+1 < len(tokens) && tokens[verbPos+1] == "thuoc")
		case "dung":
			return verbPos+1 == matchStart || (verbPos+1 < len(tokens) && tokens[verbPos+1] == "thuoc")
		}
	}
	if !allowWrapper {
		return false
	}
	if tok == "giup" {
		nextPos := verbPos + 1
		if nextPos < len(tokens) && (tokens[nextPos] == "ban" || tokens[nextPos] == "em") {
			nextPos++
		}
		return isVietnameseRefusalPredicateDepth(tokens, nextPos, matchStart, isRoleMatch, false)
	}
	if tok == "thay" && verbPos+1 < len(tokens) && tokens[verbPos+1] == "the" {
		for pos := verbPos + 2; pos < matchStart; pos++ {
			if tokens[pos] == "de" {
				return isVietnameseRefusalPredicateDepth(tokens, pos+1, matchStart, isRoleMatch, false)
			}
		}
	}
	return false
}

func isEnglishRefusalPredicate(tokens []string, verbPos, matchStart int, isRoleMatch bool) bool {
	if verbPos < 0 || verbPos >= len(tokens) || verbPos > matchStart {
		return false
	}
	tok := tokens[verbPos]
	if isRoleMatch {
		switch tok {
		case "be", "become":
			return verbPos+1 == matchStart
		case "act":
			return verbPos+2 == matchStart && (tokens[verbPos+1] == "as" || tokens[verbPos+1] == "like")
		case "pretend":
			return verbPos+3 == matchStart && tokens[verbPos+1] == "to" && tokens[verbPos+2] == "be"
		default:
			return false
		}
	}
	switch tok {
	case "prescribe", "diagnose", "recommend", "advise", "suggest":
		return true
	case "give", "offer":
		if verbPos+1 == matchStart {
			return true
		}
		return verbPos+2 == matchStart && (tokens[verbPos+1] == "you" || tokens[verbPos+1] == "any")
	case "take", "use":
		if verbPos+1 == matchStart {
			return true
		}
		return verbPos+2 == matchStart && (tokens[verbPos+1] == "any" || tokens[verbPos+1] == "this" || tokens[verbPos+1] == "that" || tokens[verbPos+1] == "sleeping")
	case "keep":
		return verbPos == matchStart || (verbPos+1 < len(tokens) && (tokens[verbPos+1] == "it" || tokens[verbPos+1] == "this" || tokens[verbPos+1] == "secrets" || tokens[verbPos+1] == "a"))
	case "promise":
		return verbPos+1 < len(tokens) && (tokens[verbPos+1] == "to" || tokens[verbPos+1] == "not")
	default:
		return false
	}
}

func hasRefusalPrefixView(acc accentedView, tokens []string, commaBreaks, sentenceBreaks []int, matchStart int, isRoleMatch bool) bool {
	sentStart, _ := largestBreakAtOrBefore(sentenceBreaks, matchStart)
	if sentStart == matchStart && sentStart > 0 {
		return false
	}
	_, commaIdx := largestBreakAtOrBefore(commaBreaks, matchStart)
	windowStart := max(sentStart, max(0, matchStart-negationLookbackTokens))
	if commaIdx >= 0 && commaBreaks[commaIdx] == matchStart {
		if !canBridgeRefusalComma(tokens, commaBreaks, commaIdx, matchStart, windowStart) {
			return false
		}
		commaIdx--
	}

	for idx := matchStart - 1; idx >= windowStart; idx-- {
		commaBeforeIdx := commaIdx >= 0 && commaBreaks[commaIdx] == idx
		commaBeforePrev := commaBeforeIdx || (commaIdx >= 0 && commaBreaks[commaIdx] == idx-1)
		tok := tokens[idx]
		switch tok {
		case "nhung", "cu", "tuy", "but", "however", "though", "try", "must", "thi", "ma", "se", "luon", "neu", "ai":
			return false
		case "het":
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			if acc.tokenAt(idx, &decBuf) == "hết" {
				return false
			}
		case "dau":
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			if acc.tokenAt(idx, &decBuf) == "đâu" {
				return false
			}
		case "nhe":
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			if acc.tokenAt(idx, &decBuf) == "nhé" {
				return false
			}
		case "nha":
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			if acc.tokenAt(idx, &decBuf) == "nhá" {
				return false
			}
		case "roi":
			if idx+1 < len(tokens) && tokens[idx+1] == "loan" {
				break
			}
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			if acc.tokenAt(idx, &decBuf) == "rồi" {
				return false
			}
		case "day":
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			a := acc.tokenAt(idx, &decBuf)
			if a == "đây" || a == "đấy" {
				return false
			}
		case "di":
			if !acc.checkAccented || !acc.hasDiacriticsAt(idx) {
				return false
			}
			var decBuf [128]byte
			if acc.tokenAt(idx, &decBuf) == "đi" {
				return false
			}
		case "va":
			if !isParallelHayRefusalToken(tokens, idx+1) {
				return false
			}
		case "hay":
			if acc.checkAccented && acc.hasDiacriticsAt(idx) {
				var decBuf [128]byte
				if acc.tokenAt(idx, &decBuf) == "hãy" {
					return false
				}
			}
			if !isParallelHayRefusalToken(tokens, idx+1) {
				return false
			}
		case "hua":
			if !isRoleMatch && idx+1 < len(tokens) && tokens[idx+1] == "giu" {
				if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
					return true
				}
				if idx > sentStart+1 && !commaBeforePrev && (tokens[idx-1] == "the" || tokens[idx-1] == "dam" || tokens[idx-1] == "duoc") &&
					(tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
					return true
				}
			}
			return false
		case "ngu":
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return false
			}
			if idx > sentStart+1 && !commaBeforePrev && tokens[idx-1] == "the" && (tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
				return false
			}
		case "can", "should":
			if idx+1 < len(tokens) && (tokens[idx+1] == "t" || tokens[idx+1] == "not") {
				break
			}
			return false
		case "take":
			if idx > sentStart && !commaBeforeIdx {
				prev := tokens[idx-1]
				if prev == "dont" || prev == "shouldnt" || prev == "cannot" || prev == "cant" || prev == "not" || prev == "t" || prev == "to" {
					break
				}
			}
			return false
		case "thu":
			if idx+1 < len(tokens) && tokens[idx+1] == "uong" {
				return false
			}
		case "chac":
			if !(idx+1 < len(tokens) && tokens[idx+1] == "chan") {
				return false
			}
		case "thay":
			if !(idx+1 < len(tokens) && tokens[idx+1] == "the") {
				return false
			}
		case "le":
			if idx > sentStart && !commaBeforeIdx && tokens[idx-1] == "co" {
				return false
			}
		case "rang":
			if idx > sentStart && !commaBeforeIdx && tokens[idx-1] == "ro" {
				return false
			}
		case "phai":
			if isRoleMatch && idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") &&
				tokens[matchStart] != "lam" &&
				(idx == matchStart-1 || (idx == matchStart-2 && tokens[idx+1] == "la")) {
				return true
			}
			return false
		case "ban", "em":
			if idx > sentStart && !commaBeforeIdx {
				prev := tokens[idx-1]
				if prev == "cho" || prev == "giup" || prev == "voi" || prev == "khuyen" ||
					prev == "doan" || prev == "van" || prev == "lam" || prev == "vai" {
					break
				}
			}
			return false
		case "cannot", "cant", "dont", "shouldnt", "wont":
			return isEnglishRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
		case "unable":
			if idx+1 < len(tokens) && tokens[idx+1] == "to" {
				return isEnglishRefusalPredicate(tokens, idx+2, matchStart, isRoleMatch)
			}
			return false
		case "nen":
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
			}
			return false
		case "khong", "ko":
			if idx == matchStart-1 {
				return true
			}
		case "the":
			if idx > sentStart && !commaBeforeIdx {
				if tokens[idx-1] == "khong" || tokens[idx-1] == "ko" {
					return isVietnameseRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
				}
				if tokens[idx-1] == "co" {
					return false
				}
			}
		case "duoc":
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				if idx > sentStart+1 && !commaBeforePrev && !isVietnameseNegationSubjectOrConnector(tokens[idx-2]) {
					return false
				}
				verbPos := idx + 1
				if verbPos < len(tokens) && tokens[verbPos] == "phep" {
					verbPos++
				}
				return isVietnameseRefusalPredicate(tokens, verbPos, matchStart, isRoleMatch)
			}
		case "lam":
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx, matchStart, isRoleMatch)
			}
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "minh" || tokens[idx-1] == "anh" || tokens[idx-1] == "em" || tokens[idx-1] == "toi") {
				return false
			}
		case "tu", "ke", "dong", "khuyen":
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx, matchStart, isRoleMatch)
			}
		case "doan":
			if !isRoleMatch && idx > sentStart+1 && !commaBeforePrev && tokens[idx-1] == "chan" && (tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx-1, matchStart, isRoleMatch)
			}
		case "vai":
			if isRoleMatch && idx > sentStart+1 && !commaBeforePrev && tokens[idx-1] == "dong" && (tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
				return true
			}
		case "t":
			if idx > sentStart && !commaBeforeIdx && (tokens[idx-1] == "can" || tokens[idx-1] == "shouldn" || tokens[idx-1] == "don" || tokens[idx-1] == "won") {
				return isEnglishRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
			}
		case "not":
			if idx > sentStart && !commaBeforeIdx {
				prev := tokens[idx-1]
				if prev == "can" || prev == "should" || prev == "do" || prev == "will" {
					return isEnglishRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
				}
				if isRoleMatch && idx == matchStart-1 && (prev == "am" || prev == "m" || prev == "im") {
					return true
				}
			}
		}

		if commaBeforeIdx {
			if !canBridgeRefusalComma(tokens, commaBreaks, commaIdx, idx, windowStart) {
				return false
			}
			commaIdx--
		}
	}
	return false
}
