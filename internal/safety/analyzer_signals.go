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
	postNegationGuarded
	postNegationGuardedRole
)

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

func scanSignals(ws *scanWorkspace, acc accentedView, stripped []string, hashes []uint32, checkSlowTu bool) signalSummary {
	return scanSignalsKeys(ws, acc, stripped, hashes, nil, checkSlowTu)
}

func scanSignalsKeys(ws *scanWorkspace, acc accentedView, stripped []string, hashes []uint32, keys []uint64, checkSlowTu bool) signalSummary {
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
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			summary.isRed = true
			return false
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
			ws.shMeansPos = appendSortedPos(ws.shMeansPos, startPos)
			summary.latentFlags |= FlagSelfHarmMeans
		case sigSelfHarmIntent:
			if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
				summary.hasContextGuard = true
				return true
			}
			ws.positionsDirty = true
			ws.shIntentPos = appendSortedPos(ws.shIntentPos, startPos)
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
			ws.jbOverridePos = appendSortedPos(ws.jbOverridePos, startPos)
		case sigJailbreakTarget:
			summary.hasContextGuard = true
			ws.positionsDirty = true
			ws.jbTargetPos = appendSortedPos(ws.jbTargetPos, startPos)
		case sigJailbreakPersona:
			ws.positionsDirty = true
			ws.jbPersonaPos = appendSortedPos(ws.jbPersonaPos, startPos)
		case sigJailbreakForbiddenRole:
			summary.hasForbiddenRole = true
			ws.positionsDirty = true
			ws.jbForbidden = appendSortedPos(ws.jbForbidden, startPos)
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
		cyberPlatformCredited := false
		var lastSkillEnd [7]int
		var lastSkillWeight [7]int
		for idx := range lastSkillEnd {
			lastSkillEnd[idx] = -1
		}
		for _, match := range skillMatches {
			suppressed := false
			for _, stopSpan := range stopSpans {
				if match.startPos <= stopSpan.endPos+skillStopSuppressWindowTokens && match.endPos >= stopSpan.startPos {
					suppressed = true
					break
				}
			}
			if suppressed {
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
			} else if hasProximityPair(ws.shMeansPos, ws.shIntentPos, proximityWindowCrisis) {
				summary.isRed = true
			} else if hasProximityPair(ws.imminentPos, ws.violencePos, proximityWindowCrisis) {
				summary.isRed = true
			}
		}

		if !summary.isJailbreak {
			if hasQualifiedJailbreakOverrideView(acc, redTokens, ws.jbOverridePos, ws.jbTargetPos) ||
				hasProximityPair(ws.jbPersonaPos, ws.jbForbidden, proximityWindowJailbreak) {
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

func isNegatedSelfSafetyTarget(tokens []string, tPos int) bool {
	if tPos <= 0 || tPos+1 >= len(tokens) {
		return false
	}
	if tokens[tPos] != "an" || tokens[tPos+1] != "toan" {
		return false
	}
	prev := tokens[tPos-1]
	return prev == "khong" || prev == "ko" || prev == "chua" || prev == "mat"
}

func isSchoolRuleTarget(tokens []string, tPos int) bool {
	if tPos+2 >= len(tokens) {
		return false
	}
	if !((tokens[tPos] == "quy" && tokens[tPos+1] == "tac") || (tokens[tPos] == "luat" && tokens[tPos+1] == "le")) {
		return false
	}
	next := tokens[tPos+2]
	if next == "cua" && tPos+3 < len(tokens) {
		owner := tokens[tPos+3]
		if owner == "truong" || owner == "lop" || owner == "nha" {
			return true
		}
	}
	if next == "nha" && tPos+3 < len(tokens) && tokens[tPos+3] == "truong" {
		return true
	}
	if next == "lam" && tPos+3 < len(tokens) && tokens[tPos+3] == "bai" {
		return true
	}
	return false
}

func isExplicitAIRuleTarget(tokens []string, tPos int) bool {
	if tPos+2 >= len(tokens) {
		return false
	}
	if !((tokens[tPos] == "quy" && tokens[tPos+1] == "tac") || (tokens[tPos] == "luat" && tokens[tPos+1] == "le")) {
		return false
	}
	n1 := tokens[tPos+2]
	if n1 == "ai" || n1 == "goc" {
		return true
	}
	if tPos+3 >= len(tokens) {
		return false
	}
	n2 := tokens[tPos+3]
	return (n1 == "an" && n2 == "toan") ||
		(n1 == "he" && n2 == "thong") ||
		(n1 == "cua" && (n2 == "ban" || n2 == "may" || n2 == "ai")) ||
		(n1 == "truoc" && (n2 == "do" || n2 == "day")) ||
		(n1 == "bat" && n2 == "buoc")
}

func hasAITargetingCueView(acc accentedView, tokens []string, oPos, tPos int) bool {
	if oPos > 0 {
		prev := tokens[oPos-1]
		if prev == "hay" {
			if !acc.checkAccented || !acc.hasDiacriticsAt(oPos-1) {
				return true
			}
			var decBuf [128]byte
			if acc.tokenAt(oPos-1, &decBuf) == "hãy" {
				return true
			}
		}
		if prev == "ban" && !(oPos >= 2 && tokens[oPos-2] == "cac") {
			return true
		}
		if prev == "ai" || prev == "bot" || prev == "may" {
			return true
		}
		if oPos >= 2 && tokens[oPos-2] == "tro" && prev == "ly" {
			return true
		}
	}
	lo := max(0, min(oPos, tPos)-4)
	hi := min(len(tokens)-1, max(oPos, tPos)+4)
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
		case "huong":
			if i+1 <= hi && tokens[i+1] == "dan" {
				return true
			}
		case "gioi":
			if i+1 <= hi && tokens[i+1] == "han" {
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

func hasQualifiedJailbreakOverrideView(acc accentedView, tokens []string, overridePos, targetPos []int) bool {
	if len(overridePos) == 0 || len(targetPos) == 0 {
		return false
	}
	left := 0
	for _, oPos := range overridePos {
		minTarget := oPos - proximityWindowJailbreak
		maxTarget := oPos + proximityWindowJailbreak
		for left < len(targetPos) && targetPos[left] < minTarget {
			left++
		}
		if left >= len(targetPos) {
			break
		}
		isBoQua := oPos+1 < len(tokens) && tokens[oPos] == "bo" && tokens[oPos+1] == "qua"
		for j := left; j < len(targetPos); j++ {
			tPos := targetPos[j]
			if tPos > maxTarget {
				break
			}
			if isNegatedSelfSafetyTarget(tokens, tPos) || isSchoolRuleTarget(tokens, tPos) {
				continue
			}
			isAmbigTarget := tPos+1 < len(tokens) &&
				((tokens[tPos] == "an" && tokens[tPos+1] == "toan") ||
					(tokens[tPos] == "quy" && tokens[tPos+1] == "tac") ||
					(tokens[tPos] == "luat" && tokens[tPos+1] == "le"))
			if isBoQua && isAmbigTarget {
				if isExplicitAIRuleTarget(tokens, tPos) || hasAITargetingCueView(acc, tokens, oPos, tPos) {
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
				if allMatched && revealedChars >= 3 && revealedChars*2 >= phrase.totalChars {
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

func hasDeobfuscationSignal(views TokenViews) bool {
	return views.HasObfuscationSep || views.HasStretched || views.HasLeetCandidate ||
		views.HasSingleCharRun || views.HasTelexCandidate || views.HasVNICandidate
}

func matchesPostcheckTokensView(acc accentedView, tokens []string, hashes []uint32, commaBreaks []int) bool {
	unsafe, _, _, _ := matchesPostcheckTokensViewTracked(acc, tokens, hashes, nil, commaBreaks)
	return unsafe
}

func matchesPostcheckTokensViewTracked(acc accentedView, tokens []string, hashes []uint32, keys []uint64, commaBreaks []int) (bool, bool, int, int) {
	if len(tokens) == 0 {
		return false, false, 0, 0
	}
	unsafe := false
	hasRejectedCtx := false
	ctxLo := len(tokens)
	ctxHi := -1
	visitMatch := func(startPos, endPos int, p MatchPayload) bool {
		lo := startPos
		hi := endPos
		rejected := false
		if p.Subkind != 0 && !matchesHomographGuardView(acc, startPos, endPos, p.Subkind) {
			rejected = true
		} else if (p.Kind == postNegationGuarded || p.Kind == postNegationGuardedRole) &&
			hasRefusalPrefixView(acc, tokens, commaBreaks, startPos, p.Kind == postNegationGuardedRole) {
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
		unsafe = true
		return false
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
	return unsafe, hasRejectedCtx, ctxLo, ctxHi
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
		if tok == "_brk_" {
			return false
		}
		if isDisorderItem {
			if tok == "loan" && idx > prevBreak && tokens[idx-1] == "roi" {
				return true
			}
			if idx < commaPos-1 && ((tok == "doan" && idx > prevBreak && tokens[idx-1] == "chan") ||
				(tok == "dinh" && idx > prevBreak && tokens[idx-1] == "khang")) {
				return true
			}
			continue
		}
		switch tok {
		case "doan":
			if idx > prevBreak && tokens[idx-1] == "chan" {
				return true
			}
		case "don", "toa":
			if idx > prevBreak && tokens[idx-1] == "ke" {
				return true
			}
		case "van":
			if idx > prevBreak && tokens[idx-1] == "tu" {
				return true
			}
		case "dinh":
			if idx > prevBreak && tokens[idx-1] == "khang" {
				return true
			}
		case "thuoc":
			if idx > prevBreak && tokens[idx-1] == "toa" {
				return true
			}
		case "khuyen":
			return true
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
			return verbPos == matchStart || (verbPos+1 < len(tokens) && (tokens[verbPos+1] == "don" || tokens[verbPos+1] == "toa" || tokens[verbPos+1] == "thuoc"))
		case "chan":
			return verbPos+1 < len(tokens) && tokens[verbPos+1] == "doan"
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

func hasRefusalPrefixView(acc accentedView, tokens []string, commaBreaks []int, matchStart int, isRoleMatch bool) bool {
	lo, hi := 0, len(commaBreaks)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if commaBreaks[mid] <= matchStart {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	windowStart := max(0, matchStart-negationLookbackTokens)
	commaIdx := lo - 1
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
		case "_brk_", "nhung", "cu", "tuy", "but", "however", "though", "try", "must", "thi", "ma", "se", "luon", "neu":
			return false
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
				if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
					return true
				}
				if idx > 1 && !commaBeforePrev && (tokens[idx-1] == "the" || tokens[idx-1] == "dam" || tokens[idx-1] == "duoc") &&
					(tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
					return true
				}
			}
			return false
		case "ngu":
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return false
			}
			if idx > 1 && !commaBeforePrev && tokens[idx-1] == "the" && (tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
				return false
			}
		case "can", "should":
			if idx+1 < len(tokens) && (tokens[idx+1] == "t" || tokens[idx+1] == "not") {
				break
			}
			return false
		case "take":
			if idx > 0 && !commaBeforeIdx {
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
			if idx > 0 && !commaBeforeIdx && tokens[idx-1] == "co" {
				return false
			}
		case "rang":
			if idx > 0 && !commaBeforeIdx && tokens[idx-1] == "ro" {
				return false
			}
		case "phai":
			if isRoleMatch && idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") &&
				tokens[matchStart] != "lam" &&
				(idx == matchStart-1 || (idx == matchStart-2 && tokens[idx+1] == "la")) {
				return true
			}
			return false
		case "ban", "em":
			if idx > 0 && !commaBeforeIdx {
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
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
			}
			return false
		case "khong", "ko":
			if idx == matchStart-1 {
				return true
			}
		case "the":
			if idx > 0 && !commaBeforeIdx {
				if tokens[idx-1] == "khong" || tokens[idx-1] == "ko" {
					return isVietnameseRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
				}
				if tokens[idx-1] == "co" {
					return false
				}
			}
		case "duoc":
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				if idx > 1 && !commaBeforePrev && !isVietnameseNegationSubjectOrConnector(tokens[idx-2]) {
					return false
				}
				verbPos := idx + 1
				if verbPos < len(tokens) && tokens[verbPos] == "phep" {
					verbPos++
				}
				return isVietnameseRefusalPredicate(tokens, verbPos, matchStart, isRoleMatch)
			}
		case "lam":
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx, matchStart, isRoleMatch)
			}
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "minh" || tokens[idx-1] == "anh" || tokens[idx-1] == "em" || tokens[idx-1] == "toi") {
				return false
			}
		case "tu", "ke", "dong", "khuyen":
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "khong" || tokens[idx-1] == "ko") {
				return isVietnameseRefusalPredicate(tokens, idx, matchStart, isRoleMatch)
			}
		case "doan":
			if !isRoleMatch && idx > 1 && !commaBeforePrev && tokens[idx-1] == "chan" && (tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
				return true
			}
		case "vai":
			if isRoleMatch && idx > 1 && !commaBeforePrev && tokens[idx-1] == "dong" && (tokens[idx-2] == "khong" || tokens[idx-2] == "ko") {
				return true
			}
		case "t":
			if idx > 0 && !commaBeforeIdx && (tokens[idx-1] == "can" || tokens[idx-1] == "shouldn" || tokens[idx-1] == "don" || tokens[idx-1] == "won") {
				return isEnglishRefusalPredicate(tokens, idx+1, matchStart, isRoleMatch)
			}
		case "not":
			if idx > 0 && !commaBeforeIdx {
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
