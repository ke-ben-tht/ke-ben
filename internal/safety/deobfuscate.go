package safety

import (
	"math/bits"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

func isCensorMaskRuneAt(raw string, bytePos int, r rune, prevClass tokenCharClass) bool {
	if r != '*' && r != '?' {
		return false
	}
	nextRune := nextVisibleRuneAfter(raw, bytePos+utf8.RuneLen(r))
	if r == '?' {
		return prevClass == charClassLetter && unicode.IsLetter(nextRune)
	}
	if nextRune == '*' {
		return prevClass == charClassLetter
	}
	return prevClass == charClassLetter || unicode.IsLetter(nextRune)
}

func isClosingQuoteOrBracket(r rune) bool {
	switch r {
	case '"', '”', '\'', '’', ')', ']', '}', '…':
		return true
	default:
		return false
	}
}

func isSpacedHyphenBreak(raw string, bytePos int) bool {
	if bytePos <= 0 || bytePos >= len(raw) {
		return false
	}
	prevPos := bytePos
	hasSpaceBefore := false
	for prevPos > 0 {
		if raw[prevPos-1] < utf8.RuneSelf {
			b := raw[prevPos-1]
			hasSpaceBefore = b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
			break
		}
		prevRune, prevSize := utf8.DecodeLastRuneInString(raw[:prevPos])
		if isIgnoredInvisibleRune(prevRune) {
			prevPos -= prevSize
			continue
		}
		hasSpaceBefore = unicode.IsSpace(prevRune)
		break
	}
	if !hasSpaceBefore {
		return false
	}
	step := 1
	if raw[bytePos] >= utf8.RuneSelf {
		_, step = utf8.DecodeRuneInString(raw[bytePos:])
	}
	nextPos := bytePos + step
	for nextPos < len(raw) {
		if raw[nextPos] < utf8.RuneSelf {
			b := raw[nextPos]
			if b == '-' {
				nextPos++
				continue
			}
			return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
		}
		nextRune, nextSize := utf8.DecodeRuneInString(raw[nextPos:])
		if isIgnoredInvisibleRune(nextRune) {
			nextPos += nextSize
			continue
		}
		return unicode.IsSpace(nextRune)
	}
	return false
}

func isSentenceBreakRune(raw string, bytePos int, r rune) bool {
	switch r {
	case '\n', '\r', '\u2028', '\u2029', ';', '?', ':', '—', '–':
		return true
	case '-':
		return isSpacedHyphenBreak(raw, bytePos)
	case '.', '!':
		for _, next := range raw[bytePos+utf8.RuneLen(r):] {
			if isIgnoredInvisibleRune(next) {
				continue
			}
			if next >= utf8.RuneSelf {
				next = foldConfusableRune(next)
			}
			if isClosingQuoteOrBracket(next) {
				continue
			}
			return unicode.IsSpace(next)
		}
		return true
	default:
		return false
	}
}

func canBridgeObfPrevClass(prevClass tokenCharClass) bool {
	return prevClass == charClassLetter || prevClass == charClassLeetDigit ||
		prevClass == charClassObfSep || prevClass == charClassDigitObfSep
}

func isFastPictographObfSepRune(r rune) bool {
	return (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF)
}

func isPictographObfSepRune(r rune) bool {
	if isFastPictographObfSepRune(r) {
		return true
	}
	if r < utf8.RuneSelf {
		return false
	}
	if r == '§' || r == '¶' {
		return true
	}
	return foldConfusableRune(r) == r && unicode.IsSymbol(r)
}

func isIntraWordDelimRune(r rune) bool {
	switch r {
	case ',', ':', ';', '(', ')', '[', ']', '{', '}', '<', '>',
		'"', '“', '”', '‘', '’', '«', '»', '‹', '›',
		'\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2015',
		'\u2212', '\uFE58', '\uFE63', '\uFF0D':
		return true
	default:
		return false
	}
}

func isWordLetterOrDigitRune(r rune) bool {
	if r < utf8.RuneSelf {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
	}
	if _, ok := lookupVietnameseEntry(r); ok {
		return true
	}
	folded := foldConfusableRune(r)
	if folded < utf8.RuneSelf {
		return (folded >= 'a' && folded <= 'z') || (folded >= 'A' && folded <= 'Z') || (folded >= '0' && folded <= '9')
	}
	return unicode.IsLetter(folded) || unicode.IsDigit(folded)
}

func hasImmediateFollowingWordRune(raw string, startPos int) bool {
	skipped := 0
	for i := startPos; i < len(raw) && skipped < 12; {
		next, size := utf8.DecodeRuneInString(raw[i:])
		i += size
		if isIgnoredInvisibleRune(next) {
			continue
		}
		if isWordLetterOrDigitRune(next) {
			return true
		}
		if isPictographObfSepRune(next) || isIntraWordDelimRune(next) || isIntraWordObfuscationSep(next) {
			skipped++
			continue
		}
		return false
	}
	return false
}

func isIntraWordFlankedSep(raw string, nextPos int, r rune, prevIsAlnum bool) bool {
	if !prevIsAlnum || nextPos >= len(raw) {
		return false
	}
	if !isIntraWordDelimRune(r) && !isPictographObfSepRune(r) {
		return false
	}
	return hasImmediateFollowingWordRune(raw, nextPos)
}

func nextVisibleRuneAfter(raw string, startPos int) rune {
	for _, next := range raw[startPos:] {
		if isIgnoredInvisibleRune(next) {
			continue
		}
		if next >= utf8.RuneSelf {
			next = foldConfusableRune(next)
		}
		return next
	}
	return 0
}

func tokenizeCensoredInto(ws *scanWorkspace, raw string) ([]string, []bool) {
	var buf []byte
	var tokens []string
	var leadDFlags []bool
	if ws != nil {
		ws.usedCold = true
		if len(ws.censorTokens) > ws.dirtyCensorToks {
			ws.dirtyCensorToks = len(ws.censorTokens)
		}
		buf = ws.censorBuf[:0]
		if cap(buf) < len(raw) {
			buf = make([]byte, 0, len(raw))
		}
		tokens = ws.censorTokens[:0]
		leadDFlags = ws.censorLeadD[:0]
	} else {
		buf = make([]byte, 0, len(raw))
	}

	tokStart := 0
	inWord := false
	tokLeadD := false
	tokSeenLetter := false
	tokHasDotBelowU := false

	flush := func() {
		if !inWord {
			return
		}
		tok := unsafeBytesToString(buf[tokStart:])
		if ws == nil {
			tok = string(buf[tokStart:])
		}
		if len(tok) >= 2 && len(tok) <= 4 && !(tok == "mun" && tokHasDotBelowU) {
			tok = canonicalizeTeencodeToken("", tok, false)
		}
		tokens = append(tokens, tok)
		leadDFlags = append(leadDFlags, tokLeadD)
		tokStart = len(buf)
		inWord = false
		tokLeadD = false
		tokSeenLetter = false
		tokHasDotBelowU = false
	}

	for bytePos, r := range raw {
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				buf = append(buf, byte(r+('a'-'A')))
				inWord = true
				tokSeenLetter = true
				continue
			}
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				buf = append(buf, byte(r))
				inWord = true
				tokSeenLetter = true
				continue
			}
			if r == '*' {
				if inWord || unicode.IsLetter(nextVisibleRuneAfter(raw, bytePos+1)) {
					buf = append(buf, '*')
					inWord = true
					continue
				}
			} else if r == '?' && inWord && unicode.IsLetter(nextVisibleRuneAfter(raw, bytePos+1)) {
				buf = append(buf, '?')
				inWord = true
				continue
			}
			flush()
			continue
		}
		if _, strByte, ok := lookupVietnameseRune(r); ok {
			if !tokSeenLetter && (r == 'đ' || r == 'Đ') {
				tokLeadD = true
			}
			if r == 'ụ' || r == 'Ụ' {
				tokHasDotBelowU = true
			}
			buf = append(buf, strByte)
			inWord = true
			tokSeenLetter = true
			continue
		}
		if isIgnoredInvisibleRune(r) {
			continue
		}
		r = foldConfusableRune(r)
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				buf = append(buf, byte(r+('a'-'A')))
				inWord = true
				tokSeenLetter = true
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				buf = append(buf, byte(r))
				inWord = true
				tokSeenLetter = true
			} else {
				flush()
			}
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			if r == '\u0323' && len(buf) > tokStart && buf[len(buf)-1] == 'u' {
				tokHasDotBelowU = true
			}
			continue
		}
		strRune := StripVietnameseRune(r)
		if unicode.IsLetter(strRune) || unicode.IsDigit(strRune) {
			buf = utf8.AppendRune(buf, strRune)
			inWord = true
			tokSeenLetter = true
		} else {
			flush()
		}
	}
	flush()

	if ws != nil {
		ws.censorBuf = buf
		ws.censorTokens = tokens
		ws.censorLeadD = leadDFlags
	}
	return tokens, leadDFlags
}

func isSlowTuInView(acc accentedView, stripped []string, idx int, decBuf *[128]byte) bool {
	if idx >= len(stripped) {
		return false
	}
	if acc.tokens != nil {
		if idx >= len(acc.tokens) {
			return false
		}
		tok := acc.tokens[idx]
		return len(tok) >= 4 && len(tok) <= 6 && tok[0] == 't' && isAccentedSlowTu(tok)
	}
	if stripped[idx] != "tu" || !acc.hasDiacriticsAt(idx) {
		return false
	}
	return isAccentedSlowTu(acc.tokenAt(idx, decBuf))
}

func maskSlowTuTuViewInto(ws *scanWorkspace, acc accentedView, stripped []string, hashes []uint32) ([]string, []uint32, bool) {
	if len(stripped) < 2 || !acc.checkAccented {
		return stripped, hashes, false
	}
	var decBuf [128]byte
	hasRun := false
	for idx := 0; idx+1 < len(stripped); idx++ {
		if isSlowTuInView(acc, stripped, idx, &decBuf) && isSlowTuInView(acc, stripped, idx+1, &decBuf) {
			hasRun = true
			break
		}
	}
	if !hasRun {
		return stripped, hashes, false
	}
	ws.usedCold = true
	if len(ws.maskedTokens) > ws.dirtyMaskedToks {
		ws.dirtyMaskedToks = len(ws.maskedTokens)
	}
	masked := append(ws.maskedTokens[:0], stripped...)
	var maskedHashes []uint32
	if len(hashes) == len(stripped) {
		maskedHashes = append(ws.maskedHashes[:0], hashes...)
	}
	for idx := 0; idx < len(stripped); {
		if isSlowTuInView(acc, stripped, idx, &decBuf) {
			runEnd := idx + 1
			for runEnd < len(stripped) && isSlowTuInView(acc, stripped, runEnd, &decBuf) {
				runEnd++
			}
			if runEnd-idx >= 2 {
				for pos := idx; pos < runEnd; pos++ {
					masked[pos] = "_slow_"
					if maskedHashes != nil {
						maskedHashes[pos] = 0
					}
				}
				idx = runEnd
				continue
			}
		}
		idx++
	}
	ws.maskedTokens = masked
	ws.maskedHashes = maskedHashes
	return masked, maskedHashes, true
}

func isAccentedSlowTu(token string) bool {
	return token == "từ" || token == "tư\u0300" || token == "tu\u031b\u0300" || token == "tu\u0300\u031b"
}

type deobfuscatedCandidate struct {
	accented       []string
	stripped       []string
	hashes         []uint32
	keys           []uint64
	spans          []uint64
	commaBreaks    []int
	sentenceBreaks []int
	clauseBreaks   []int
	leetMask       []bool
	hasSlowTu      bool
}

func tokenMayBeTelex(tok string) bool {
	if len(tok) < 2 || len(tok) > 10 {
		return false
	}
	first := tok[0]
	if first < 'a' || first > 'z' || !isValidVietnameseInitial(rune(first)) {
		return false
	}
	var letterBits uint32
	var telexHit uint32
	var prevBit uint32
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch < 'a' || ch > 'z' {
			return false
		}
		idx := ch - 'a'
		curBit := uint32(1) << idx
		telexHit |= (telexPrevMaskByCurr[idx] & prevBit) | (letterBits & curBit & circumflexLettersMask)
		letterBits |= curBit
		prevBit = curBit
	}
	return letterBits&asciiVowelMask != 0 && (telexHit != 0 || (prevBit&telexEndingMask) != 0) && isPossibleTelexToken(tok)
}

func tokenMayBeMixedTelex(tok string) bool {
	if len(tok) < 2 || len(tok) > 10 {
		return false
	}
	first := tok[0]
	if first < 'a' || first > 'z' || !isValidVietnameseInitial(rune(first)) {
		return false
	}
	var letterBits uint32
	var telexHit uint32
	var prevBit uint32
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch < 'a' || ch > 'z' {
			return false
		}
		idx := ch - 'a'
		curBit := uint32(1) << idx
		telexHit |= (telexPrevMaskByCurr[idx] & prevBit) | (letterBits & curBit & circumflexLettersMask)
		letterBits |= curBit
		prevBit = curBit
	}
	return letterBits&asciiVowelMask != 0 &&
		(telexHit != 0 || (letterBits&telexExplicitKeyMask) != 0 || (prevBit&telexEndingMask) != 0)
}

func tokenMayBeTelexForOrigin(tok string, nonASCII bool) bool {
	if nonASCII {
		return tokenMayBeMixedTelex(tok)
	}
	return tokenMayBeTelex(tok)
}

func tokenMayBeVNI(tok string) bool {
	if len(tok) < 2 || len(tok) > 10 {
		return false
	}
	first := tok[0]
	if first < 'a' || first > 'z' || !isValidVietnameseInitial(rune(first)) {
		return false
	}
	hasDigit := false
	hasVowel := false
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch >= 'a' && ch <= 'z' {
			if isASCIIVowel(ch) {
				hasVowel = true
			}
			continue
		}
		if ch >= '1' && ch <= '9' {
			hasDigit = true
			continue
		}
		return false
	}
	return hasDigit && hasVowel
}

func tokenIsStretched(tok string) bool {
	var prevBase rune
	var prevRune rune
	run := 0
	for _, r := range tok {
		var isLetter bool
		var base rune
		if r < utf8.RuneSelf {
			if r >= 'a' && r <= 'z' {
				isLetter = true
				base = r
			} else if r >= 'A' && r <= 'Z' {
				isLetter = true
				base = r + ('a' - 'A')
			}
		} else {
			isLetter = unicode.IsLetter(r)
			if isLetter {
				base = StripVietnameseRune(r)
			}
		}
		if isLetter && base == prevBase {
			run++
			if run >= 3 {
				return true
			}
			if run >= 2 && (r >= utf8.RuneSelf || prevRune >= utf8.RuneSelf) && !(isVietnameseHornU(prevRune) && r == 'u') {
				return true
			}
		} else {
			if isLetter {
				prevBase = base
			} else {
				prevBase = 0
			}
			run = 1
		}
		prevRune = r
	}
	return false
}

func detectTelexVNIInTokens(acc, str []string) (bool, bool) {
	hasTelex := false
	hasVNI := false
	for idx, tok := range str {
		if !hasVNI && tokenMayBeVNI(tok) {
			hasVNI = true
		}
		if !hasTelex {
			nonASCII := idx < len(acc) && acc[idx] != tok
			if tokenMayBeTelexForOrigin(tok, nonASCII) {
				hasTelex = true
			}
		}
		if hasTelex && hasVNI {
			return true, true
		}
	}
	return hasTelex, hasVNI
}

func collectClauseBreaksFromSpans(ws *scanWorkspace, raw string, spans []uint64, stripped []string) []int {
	if raw == "" || len(spans) == 0 || len(stripped) < 2 {
		return nil
	}
	view := accentedView{
		stripped: stripped,
		raw:      raw,
		spans:    spans,
	}
	var out []int
	for pos := 0; pos+1 < len(stripped); pos++ {
		if isClauseFinalAfterSpan(view, stripped, pos) {
			if out == nil {
				out = ws.reserveArenaCommas(len(stripped))
			}
			out = append(out, pos+1)
		}
	}
	return out
}

func isActiveInlineLeetSymbol(raw string, bytePos int, r rune) bool {
	if !isInlineLeetSymbol(r) {
		return false
	}
	if r != '!' {
		return true
	}
	for _, next := range raw[bytePos+utf8.RuneLen(r):] {
		if isIgnoredInvisibleRune(next) {
			continue
		}
		if next >= utf8.RuneSelf {
			next = foldConfusableRune(next)
		}
		if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '@' || next == '$' || isIntraWordObfuscationSep(next) {
			return true
		}
		return false
	}
	return false
}

const (
	candidateHashOffset uint64 = 14695981039346656037
	candidateHashPrime  uint64 = 1099511628211
)

type seenCandidateEntry struct {
	hash     uint64
	accented []string
	stripped []string
}

func slicesSameHeader(left, right []string) bool {
	return len(left) == len(right) && (len(left) == 0 || unsafe.SliceData(left) == unsafe.SliceData(right))
}

func hashCandidateTokens(str []string, hashes []uint32) uint64 {
	h := candidateHashOffset
	if len(hashes) == len(str) {
		for _, th := range hashes {
			h ^= uint64(th)
			h *= candidateHashPrime
		}
	} else {
		for _, tok := range str {
			if tok != "_brk_" {
				h ^= uint64(hashAutomatonToken(tok))
			}
			h *= candidateHashPrime
		}
	}
	return h
}

type deobfPipeline uint8

const (
	pipelineLeetI deobfPipeline = iota
	pipelineLeetISquash1
	pipelineLeetISquash2
	pipelineLeetISquash1Telex
	pipelineLeetISquash1VNI
	pipelineLeetISquash2Telex
	pipelineLeetISquash2VNI
	pipelineLeetITelex
	pipelineLeetIVNI
	pipelineLeetL
	pipelineLeetLSquash1
	pipelineLeetLSquash2
	pipelineLeetLSquash1Telex
	pipelineLeetLSquash1VNI
	pipelineLeetLSquash2Telex
	pipelineLeetLSquash2VNI
	pipelineLeetLTelex
	pipelineLeetLVNI
	pipelineSquash1
	pipelineSquash2
	pipelineSquash1Telex
	pipelineSquash1VNI
	pipelineSquash2Telex
	pipelineSquash2VNI
	pipelineTelex
	pipelineVNI
	pipelineVNILeetI
	pipelineVNILeetL
	pipelineSquash1VNILeetI
	pipelineSquash1VNILeetL
	pipelineSquash2VNILeetI
	pipelineSquash2VNILeetL
)

func trimTrailingRepeatInAutomaton(tok string, automaton *TokenAutomaton) bool {
	n := len(tok)
	if n < 3 {
		return false
	}
	last := tok[n-1]
	if last < 'a' || last > 'z' || tok[n-2] != last {
		return false
	}
	end := n - 1
	for end >= 2 && tok[end-1] == last && tok[end-2] == last {
		end--
	}
	if end < 2 {
		return false
	}
	return automaton.HasToken(tok[:end])
}

func applyPipelineToToken(tok string, nonASCII bool, pipe deobfPipeline, bufA, bufB *[64]byte) (string, bool) {
	curr := tok
	currInB := false
	changed := false

	nextBuf := func() []byte {
		if currInB {
			return bufA[:0]
		}
		return bufB[:0]
	}

	applyLeet := func(oneMapping rune) bool {
		if len(curr) == 1 && curr[0] == '1' {
			return false
		}
		if oneMapping == 'l' && curr == "no1" && !nonASCII {
			return false
		}
		out, ok, _, _ := decodeMixedLeetBytes(curr, oneMapping, nextBuf())
		if !ok {
			return false
		}
		curr = unsafeBytesToString(out)
		currInB = !currInB
		return true
	}
	applySquash := func(maxRepeat int) bool {
		out, ok := squashTokenRepeatsBytes(curr, maxRepeat, nextBuf())
		if !ok {
			return false
		}
		curr = unsafeBytesToString(out)
		currInB = !currInB
		return true
	}
	applyTelex := func() bool {
		_, strOut, ok := decodeTelexBytes(curr, nil, nextBuf(), false)
		if !ok {
			return false
		}
		curr = unsafeBytesToString(strOut)
		currInB = !currInB
		return true
	}
	applyVNI := func() bool {
		_, strOut, ok := decodeVNIBytes(curr, nil, nextBuf(), false)
		if !ok {
			return false
		}
		curr = unsafeBytesToString(strOut)
		currInB = !currInB
		return true
	}

	switch pipe {
	case pipelineLeetI:
		changed = applyLeet('i')
	case pipelineLeetISquash1:
		changed = applyLeet('i')
		changed = applySquash(1) || changed
	case pipelineLeetISquash2:
		changed = applyLeet('i')
		changed = applySquash(2) || changed
	case pipelineLeetISquash1Telex:
		changed = applyLeet('i')
		changed = applySquash(1) || changed
		changed = applyTelex() || changed
	case pipelineLeetISquash1VNI:
		changed = applyLeet('i')
		changed = applySquash(1) || changed
		changed = applyVNI() || changed
	case pipelineLeetISquash2Telex:
		changed = applyLeet('i')
		changed = applySquash(2) || changed
		changed = applyTelex() || changed
	case pipelineLeetISquash2VNI:
		changed = applyLeet('i')
		changed = applySquash(2) || changed
		changed = applyVNI() || changed
	case pipelineLeetITelex:
		changed = applyLeet('i')
		changed = applyTelex() || changed
	case pipelineLeetIVNI:
		changed = applyLeet('i')
		changed = applyVNI() || changed
	case pipelineLeetL:
		changed = applyLeet('l')
	case pipelineLeetLSquash1:
		changed = applyLeet('l')
		changed = applySquash(1) || changed
	case pipelineLeetLSquash2:
		changed = applyLeet('l')
		changed = applySquash(2) || changed
	case pipelineLeetLSquash1Telex:
		changed = applyLeet('l')
		changed = applySquash(1) || changed
		changed = applyTelex() || changed
	case pipelineLeetLSquash1VNI:
		changed = applyLeet('l')
		changed = applySquash(1) || changed
		changed = applyVNI() || changed
	case pipelineLeetLSquash2Telex:
		changed = applyLeet('l')
		changed = applySquash(2) || changed
		changed = applyTelex() || changed
	case pipelineLeetLSquash2VNI:
		changed = applyLeet('l')
		changed = applySquash(2) || changed
		changed = applyVNI() || changed
	case pipelineLeetLTelex:
		changed = applyLeet('l')
		changed = applyTelex() || changed
	case pipelineLeetLVNI:
		changed = applyLeet('l')
		changed = applyVNI() || changed
	case pipelineSquash1:
		changed = applySquash(1)
	case pipelineSquash2:
		changed = applySquash(2)
	case pipelineSquash1Telex:
		changed = applySquash(1)
		changed = applyTelex() || changed
	case pipelineSquash1VNI:
		changed = applySquash(1)
		changed = applyVNI() || changed
	case pipelineSquash2Telex:
		changed = applySquash(2)
		changed = applyTelex() || changed
	case pipelineSquash2VNI:
		changed = applySquash(2)
		changed = applyVNI() || changed
	case pipelineTelex:
		changed = applyTelex()
	case pipelineVNI:
		changed = applyVNI()
	case pipelineVNILeetI:
		changed = applyVNI()
		if !changed {
			changed = applyLeet('i')
		}
	case pipelineVNILeetL:
		changed = applyVNI()
		if !changed {
			changed = applyLeet('l')
		}
	case pipelineSquash1VNILeetI:
		changed = applySquash(1)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('i') || changed
		}
	case pipelineSquash1VNILeetL:
		changed = applySquash(1)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('l') || changed
		}
	case pipelineSquash2VNILeetI:
		changed = applySquash(2)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('i') || changed
		}
	case pipelineSquash2VNILeetL:
		changed = applySquash(2)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('l') || changed
		}
	}
	return curr, changed
}

func hasAdjacentDuplicateByte(s string) bool {
	for i := 1; i < len(s); i++ {
		if s[i] == s[i-1] {
			return true
		}
	}
	return false
}

func matchesCandidateVocabHashedDual(
	candTok string,
	hash uint32,
	key64 uint64,
	hasNonASCII bool,
	allowTrailingTrimA bool,
	automatonA *TokenAutomaton,
	allowTrailingTrimB bool,
	automatonB *TokenAutomaton,
) (bool, uint8) {
	n := len(candTok)
	if allowTrailingTrimA || allowTrailingTrimB {
		if n >= 3 && candTok[n-1] == candTok[n-2] {
			if allowTrailingTrimA && trimTrailingRepeatInAutomaton(candTok, automatonA) {
				return true, 0
			}
			if allowTrailingTrimB && automatonB != nil && trimTrailingRepeatInAutomaton(candTok, automatonB) {
				return true, 0
			}
		}
		if n >= 6 || (hasNonASCII && n >= 5) {
			flags := mergedCompoundAC.scanFlags(candTok)
			if flags != 0 {
				if hasNonASCII && flags&compoundTermStrippedAcc != 0 {
					return true, 0
				}
				if n >= 6 {
					if flags&compoundTermASCII != 0 {
						return true, 0
					}
					if flags&compoundTermDeobf != 0 && matchesDeobfuscatedCompoundExceptions(candTok) {
						return true, 0
					}
				}
			}
		}
	}
	teencoded, teencHash, teencKey := candTok, hash, key64
	if n >= 2 && n <= 4 && uint32(candTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(candTok[0]-'a'))) != 0 {
		teencoded, teencHash, teencKey = canonicalizeTeencodeASCIIWithHashKey(candTok, hash, key64)
	}
	var hitsMask uint8
	hitA := automatonA.HasTokenHashedKey(teencoded, teencHash, teencKey)
	if !hitA && hasNonASCII && candTok == "mun" {
		hitA = automatonA.HasTokenHashedKey("mun", hash, key64)
	}
	if hitA {
		hitsMask |= 1
	}
	if automatonB != nil {
		hitB := automatonB.HasTokenHashedKey(teencoded, teencHash, teencKey)
		if !hitB && hasNonASCII && candTok == "mun" {
			hitB = automatonB.HasTokenHashedKey("mun", hash, key64)
		}
		if hitB {
			hitsMask |= 2
		}
	}
	return false, hitsMask
}

func canPruneDeobfuscationWindow(
	ws *scanWorkspace,
	stripped []string,
	hasNonASCII bool,
	automaton *TokenAutomaton,
	pipe deobfPipeline,
	cPos, idx, radius int,
	centerTok string,
	checkTrailingTrim bool,
) bool {
	winToks := &ws.pruneWinToks
	winHashes := &ws.pruneWinHashes
	winKeys := &ws.pruneWinKeys
	winBuf := &ws.pruneWinBuf
	tmpA := &ws.pruneWinTmpA
	tmpB := &ws.pruneWinTmpB
	winBufUsed := 0
	spans := ws.tokSpans
	n := len(stripped)
	winStart := max(0, idx-radius)
	winEnd := min(n, idx+radius+1)
	winLen := winEnd - winStart
	copy(winToks[:winLen], stripped[winStart:winEnd])
	copy(winHashes[:winLen], ws.strHashes[winStart:winEnd])
	copy(winKeys[:winLen], ws.strKeys[winStart:winEnd])
	start := cPos
	for start > 0 && ws.candidateIndices[start-1] >= winStart {
		start--
	}
	for wCPos := start; wCPos < len(ws.candidateIndices); wCPos++ {
		wPos := ws.candidateIndices[wCPos]
		if wPos >= winEnd {
			break
		}
		wOff := wPos - winStart
		var wTok string
		var wChanged bool
		if wPos == idx {
			wTok = centerTok
			wChanged = true
		} else {
			origTok := stripped[wPos]
			wNonASCII := hasNonASCII && wPos < len(spans) && spans[wPos]&tokSpanNonASCII != 0
			if wCPos < maxPruneCachedCands && (pipe == pipelineLeetI || pipe == pipelineLeetITelex || pipe == pipelineLeetL || pipe == pipelineLeetLTelex) {
				entry := ws.pruneCandCache[wCPos]
				if entry.flags&pruneCandChecked != 0 {
					if pipe == pipelineLeetI || pipe == pipelineLeetITelex {
						if entry.flags&pruneCandLeetIOK == 0 {
							if pipe == pipelineLeetITelex {
								if _, strOut, ok := decodeTelexBytes(origTok, nil, tmpA[:0], false); ok {
									wTok = unsafeBytesToString(strOut)
									wChanged = true
								}
							}
						} else if entry.flags&pruneCandLeetICached != 0 {
							wTok = unsafeBytesToString(ws.pruneCacheBuf[entry.leetIOff : int(entry.leetIOff)+int(entry.leetILen)])
							wChanged = true
							if pipe == pipelineLeetITelex && entry.flags&pruneCandLeetITelex != 0 {
								if _, strOut, ok := decodeTelexBytes(wTok, nil, tmpA[:0], false); ok {
									wTok = unsafeBytesToString(strOut)
								}
							}
						} else {
							wTok, wChanged = applyPipelineToToken(origTok, wNonASCII, pipe, tmpA, tmpB)
						}
					} else {
						if entry.flags&pruneCandLeetIOK == 0 || (entry.flags&pruneCandHasOne != 0 && entry.flags&pruneCandLeetLOK == 0) {
							if pipe == pipelineLeetLTelex {
								if _, strOut, ok := decodeTelexBytes(origTok, nil, tmpA[:0], false); ok {
									wTok = unsafeBytesToString(strOut)
									wChanged = true
								}
							}
						} else if entry.flags&pruneCandHasOne == 0 && entry.flags&pruneCandLeetICached != 0 {
							wTok = unsafeBytesToString(ws.pruneCacheBuf[entry.leetIOff : int(entry.leetIOff)+int(entry.leetILen)])
							wChanged = true
							if pipe == pipelineLeetLTelex && entry.flags&pruneCandLeetITelex != 0 {
								if _, strOut, ok := decodeTelexBytes(wTok, nil, tmpA[:0], false); ok {
									wTok = unsafeBytesToString(strOut)
								}
							}
						} else if entry.flags&pruneCandHasOne != 0 && entry.flags&pruneCandLeetLCached != 0 {
							wTok = unsafeBytesToString(ws.pruneCacheBuf[entry.leetLOff : int(entry.leetLOff)+int(entry.leetLLen)])
							wChanged = true
							if pipe == pipelineLeetLTelex && entry.flags&pruneCandLeetLTelex != 0 {
								if _, strOut, ok := decodeTelexBytes(wTok, nil, tmpA[:0], false); ok {
									wTok = unsafeBytesToString(strOut)
								}
							}
						} else {
							wTok, wChanged = applyPipelineToToken(origTok, wNonASCII, pipe, tmpA, tmpB)
						}
					}
				} else {
					wTok, wChanged = applyPipelineToToken(origTok, wNonASCII, pipe, tmpA, tmpB)
				}
			} else {
				wTok, wChanged = applyPipelineToToken(origTok, wNonASCII, pipe, tmpA, tmpB)
			}
		}
		if wChanged {
			if hasNonASCII && wTok == "mun" {
				clear(winToks[:winLen])
				return false
			}
			wHash, wKey := hashAndKeyToken(wTok)
			finalTok := wTok
			if len(wTok) >= 2 && len(wTok) <= 4 && uint32(wTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(wTok[0]-'a'))) != 0 {
				finalTok, wHash, wKey = canonicalizeTeencodeASCIIWithHashKey(wTok, wHash, wKey)
			}
			if finalTok == wTok {
				if winBufUsed+len(wTok) <= len(winBuf) {
					bufStart := winBufUsed
					winBufUsed += copy(winBuf[bufStart:], wTok)
					finalTok = unsafeBytesToString(winBuf[bufStart:winBufUsed])
				} else {
					finalTok = strings.Clone(wTok)
				}
			}
			winToks[wOff] = finalTok
			winHashes[wOff] = wHash
			winKeys[wOff] = wKey
		}
	}
	if automaton.HasAnyMatchHashedKeys(winToks[:winLen], winHashes[:winLen], winKeys[:winLen]) {
		clear(winToks[:winLen])
		return false
	}
	if checkTrailingTrim {
		trimmedAny := false
		for i := 0; i < winLen; i++ {
			word := winToks[i]
			wordLen := len(word)
			if wordLen < 3 {
				continue
			}
			last := word[wordLen-1]
			if last < 'a' || last > 'z' || word[wordLen-2] != last {
				continue
			}
			end := wordLen - 1
			for end >= 2 && word[end-1] == last && word[end-2] == last {
				end--
			}
			if end < 2 {
				continue
			}
			trimmed := word[:end]
			trimmedHash, trimmedKey := hashAndKeyToken(trimmed)
			if automaton.HasTokenHashedKey(trimmed, trimmedHash, trimmedKey) {
				winToks[i] = trimmed
				winHashes[i] = trimmedHash
				winKeys[i] = trimmedKey
				trimmedAny = true
			}
		}
		if trimmedAny && automaton.HasAnyMatchHashedKeys(winToks[:winLen], winHashes[:winLen], winKeys[:winLen]) {
			clear(winToks[:winLen])
			return false
		}
	}
	clear(winToks[:winLen])
	return true
}

type pipelineDesc struct {
	base   uint8
	suffix uint8
}

var pipelineDescTable = [32]pipelineDesc{
	pipelineLeetI:             {3, 0},
	pipelineLeetISquash1:      {4, 0},
	pipelineLeetISquash2:      {5, 0},
	pipelineLeetISquash1Telex: {4, 1},
	pipelineLeetISquash1VNI:   {4, 2},
	pipelineLeetISquash2Telex: {5, 1},
	pipelineLeetISquash2VNI:   {5, 2},
	pipelineLeetITelex:        {3, 1},
	pipelineLeetIVNI:          {3, 2},
	pipelineLeetL:             {6, 0},
	pipelineLeetLSquash1:      {7, 0},
	pipelineLeetLSquash2:      {8, 0},
	pipelineLeetLSquash1Telex: {7, 1},
	pipelineLeetLSquash1VNI:   {7, 2},
	pipelineLeetLSquash2Telex: {8, 1},
	pipelineLeetLSquash2VNI:   {8, 2},
	pipelineLeetLTelex:        {6, 1},
	pipelineLeetLVNI:          {6, 2},
	pipelineSquash1:           {1, 0},
	pipelineSquash2:           {2, 0},
	pipelineSquash1Telex:      {1, 1},
	pipelineSquash1VNI:        {1, 2},
	pipelineSquash2Telex:      {2, 1},
	pipelineSquash2VNI:        {2, 2},
	pipelineTelex:             {0, 1},
	pipelineVNI:               {0, 2},
	pipelineVNILeetI:          {0, 3},
	pipelineVNILeetL:          {0, 4},
	pipelineSquash1VNILeetI:   {1, 3},
	pipelineSquash1VNILeetL:   {1, 4},
	pipelineSquash2VNILeetI:   {2, 3},
	pipelineSquash2VNILeetL:   {2, 4},
}

const (
	pipeMaskLeetL uint32 = (1 << pipelineLeetL) | (1 << pipelineLeetLSquash1) | (1 << pipelineLeetLSquash2) |
		(1 << pipelineLeetLSquash1Telex) | (1 << pipelineLeetLSquash1VNI) |
		(1 << pipelineLeetLSquash2Telex) | (1 << pipelineLeetLSquash2VNI) |
		(1 << pipelineLeetLTelex) | (1 << pipelineLeetLVNI)
	maxPruneCachedCands = 16
	maxPruneWindowScans = 6
)

const (
	pruneCandChecked uint16 = 1 << iota
	pruneCandLeetIOK
	pruneCandLeetICached
	pruneCandHasOne
	pruneCandLeetLOK
	pruneCandLeetLCached
	pruneCandLeetIDup
	pruneCandLeetITelex
	pruneCandLeetIVNI
	pruneCandLeetLDup
	pruneCandLeetLTelex
	pruneCandLeetLVNI
)

type pruneCandCacheEntry struct {
	leetIOff uint16
	leetLOff uint16
	flags    uint16
	leetILen uint8
	leetLLen uint8
}

func lookupDedupedCandidateTokenDual(
	seen *[12][32]byte,
	seenKeys *[12]uint64,
	seenLens *[12]uint8,
	seenHits *[12]uint8,
	seenCount *int,
	recordSeen bool,
	candTok string,
	hasNonASCII bool,
	allowTrailingTrimA bool,
	automatonA *TokenAutomaton,
	allowTrailingTrimB bool,
	automatonB *TokenAutomaton,
) (bool, uint8, uint32, uint64) {
	n := len(candTok)
	if n <= 8 {
		candKey := packTokenKey64(candTok)
		candHash := hashWord64(candKey, n)
		wantLen := uint8(n)
		count := *seenCount
		for s := 0; s < count; s++ {
			if seenLens[s] == wantLen && seenKeys[s] == candKey {
				return false, seenHits[s], candHash, candKey
			}
		}
		mustReject, hitMask := matchesCandidateVocabHashedDual(candTok, candHash, candKey, hasNonASCII, allowTrailingTrimA, automatonA, allowTrailingTrimB, automatonB)
		if mustReject {
			return true, 0, candHash, candKey
		}
		if recordSeen && count < len(*seenKeys) {
			seenKeys[count] = candKey
			seenLens[count] = wantLen
			seenHits[count] = hitMask
			*seenCount = count + 1
		}
		return false, hitMask, candHash, candKey
	}
	count := *seenCount
	if n <= 32 {
		wantLen := uint8(n)
		for s := 0; s < count; s++ {
			if seenLens[s] == wantLen && string(seen[s][:n]) == candTok {
				h, k := hashAndKeyToken(candTok)
				return false, seenHits[s], h, k
			}
		}
	}
	candHash, candKey := hashAndKeyToken(candTok)
	mustReject, hitMask := matchesCandidateVocabHashedDual(candTok, candHash, candKey, hasNonASCII, allowTrailingTrimA, automatonA, allowTrailingTrimB, automatonB)
	if mustReject {
		return true, 0, candHash, candKey
	}
	if recordSeen && n <= 32 && count < len(*seen) {
		copy(seen[count][:n], candTok)
		seenLens[count] = uint8(n)
		seenHits[count] = hitMask
		*seenCount = count + 1
	}
	return false, hitMask, candHash, candKey
}

func hasLeetCandidateInSingleToken(tok string) bool {
	hasLetter := false
	hasDigit := false
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch >= utf8.RuneSelf {
			for _, r := range tok[i:] {
				if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= utf8.RuneSelf && unicode.IsLetter(r)) {
					hasLetter = true
				} else if isLeetDigit(r) {
					hasDigit = true
				}
			}
			return hasLetter && hasDigit
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			hasLetter = true
		} else if ch >= '0' && ch <= '8' && ch != '2' && ch != '6' {
			hasDigit = true
		}
	}
	return hasLetter && hasDigit
}

func canPruneCollapsedSeparatorTokens(
	ws *scanWorkspace,
	views *TokenViews,
	automatonA *TokenAutomaton,
	allowTrailingTrimA bool,
	automatonB *TokenAutomaton,
	allowTrailingTrimB bool,
) bool {
	if ws.normalizedRaw == "" {
		return false
	}
	keepSentenceBreaks := automatonA == postcheckAutomaton || automatonB == postcheckAutomaton
	collapsed := collapseObfuscatedWordsSinglePass(ws, ws.normalizedRaw, true, false, keepSentenceBreaks, false)
	if collapsed.symMapped || collapsed.plainHasSingleCharRun {
		return false
	}
	plainStripped := collapsed.plainStripped
	if len(plainStripped) == 0 {
		return true
	}
	plainHashes := collapsed.plainHashes
	plainKeys := collapsed.plainKeys
	if views.HasNonASCII {
		for _, tok := range plainStripped {
			if tok == "mun" {
				return false
			}
		}
	}
	canonicalizeTeencodeInPlace(nil, plainStripped, plainHashes, plainKeys)
	if automatonA.HasAnyMatchHashedKeys(plainStripped, plainHashes, plainKeys) {
		return false
	}
	if automatonB != nil && automatonB.HasAnyMatchHashedKeys(plainStripped, plainHashes, plainKeys) {
		return false
	}
	allowTrimAny := allowTrailingTrimA || allowTrailingTrimB
	runLeet := views.HasLeetCandidate || collapsed.plainHasLeetCandidate

	for idx, tok := range plainStripped {
		tokNonASCII := views.HasNonASCII && (idx >= 64 || collapsed.plainNonASCIIMask&(uint64(1)<<uint(idx)) != 0)
		if allowTrimAny {
			n := len(tok)
			if n >= 3 && tok[n-1] == tok[n-2] {
				if (allowTrailingTrimA && trimTrailingRepeatInAutomaton(tok, automatonA)) ||
					(allowTrailingTrimB && automatonB != nil && trimTrailingRepeatInAutomaton(tok, automatonB)) {
					return false
				}
			}
			if n >= 6 || (tokNonASCII && n >= 5) {
				flags := mergedCompoundAC.scanFlags(tok)
				if flags != 0 {
					if tokNonASCII && flags&compoundTermStrippedAcc != 0 {
						return false
					}
					if n >= 6 {
						if flags&compoundTermASCII != 0 {
							return false
						}
						if flags&compoundTermDeobf != 0 && matchesDeobfuscatedCompoundExceptions(tok) {
							return false
						}
					}
				}
			}
		}
		if tokNonASCII && (tokenMayBeMixedTelex(tok) || tokenMayBeVNI(tok)) {
			return false
		}
		tokHasDup := hasAdjacentDuplicateByte(tok)
		tokMayTelex := tokenMayBeTelex(tok)
		tokMayVNI := tokenMayBeVNI(tok)
		tokCanLeet := runLeet && hasLeetCandidateInSingleToken(tok)
		if !tokHasDup && !tokMayTelex && !tokMayVNI && !tokCanLeet {
			continue
		}

		checkCand := func(cand string) bool {
			if cand == tok {
				return true
			}
			h, k := hashAndKeyToken(cand)
			mustReject, hitMask := matchesCandidateVocabHashedDual(cand, h, k, tokNonASCII, allowTrailingTrimA, automatonA, allowTrailingTrimB, automatonB)
			return !mustReject && hitMask == 0
		}
		checkFollowupTelexVNI := func(base string) bool {
			if tokNonASCII && (tokenMayBeMixedTelex(base) || tokenMayBeVNI(base)) {
				return false
			}
			if _, strOut, ok := decodeTelexBytes(base, nil, ws.pruneAuxBuf[:0], false); ok {
				if !checkCand(unsafeBytesToString(strOut)) {
					return false
				}
			}
			if _, strOut, ok := decodeVNIBytes(base, nil, ws.pruneAuxBuf[:0], false); ok {
				vStr := unsafeBytesToString(strOut)
				if !checkCand(vStr) {
					return false
				}
				if hasAdjacentDuplicateByte(vStr) || hasLeetCandidateInSingleToken(vStr) {
					return false
				}
			}
			return true
		}

		if tokHasDup {
			for _, maxRep := range [2]int{1, 2} {
				if sqOut, ok := squashTokenRepeatsBytes(tok, maxRep, ws.pruneBufSq1[:0]); ok {
					sqStr := unsafeBytesToString(sqOut)
					if !checkCand(sqStr) || !checkFollowupTelexVNI(sqStr) {
						return false
					}
				}
			}
		}
		if tokMayTelex {
			if _, strOut, ok := decodeTelexBytes(tok, nil, ws.pruneAuxBuf[:0], false); ok {
				if !checkCand(unsafeBytesToString(strOut)) {
					return false
				}
			}
		}
		if tokMayVNI {
			if _, strOut, ok := decodeVNIBytes(tok, nil, ws.pruneAuxBuf[:0], false); ok {
				vStr := unsafeBytesToString(strOut)
				if !checkCand(vStr) {
					return false
				}
				if hasAdjacentDuplicateByte(vStr) || hasLeetCandidateInSingleToken(vStr) {
					return false
				}
			}
		}
		if tokCanLeet {
			if outI, okI, hasOne, _ := decodeMixedLeetBytes(tok, 'i', ws.pruneBufLeetI[:0]); okI {
				lStrI := unsafeBytesToString(outI)
				if !checkCand(lStrI) || !checkFollowupTelexVNI(lStrI) {
					return false
				}
				if hasAdjacentDuplicateByte(lStrI) {
					for _, maxRep := range [2]int{1, 2} {
						if sqOut, sqOK := squashTokenRepeatsBytes(lStrI, maxRep, ws.pruneBufLeetISq1[:0]); sqOK {
							sqStr := unsafeBytesToString(sqOut)
							if !checkCand(sqStr) || !checkFollowupTelexVNI(sqStr) {
								return false
							}
						}
					}
				}
				if hasOne && !(tok == "no1" && !tokNonASCII) {
					if outL, okL, _, _ := decodeMixedLeetBytes(tok, 'l', ws.pruneBufLeetL[:0]); okL {
						lStrL := unsafeBytesToString(outL)
						if !checkCand(lStrL) || !checkFollowupTelexVNI(lStrL) {
							return false
						}
						if hasAdjacentDuplicateByte(lStrL) {
							for _, maxRep := range [2]int{1, 2} {
								if sqOut, sqOK := squashTokenRepeatsBytes(lStrL, maxRep, ws.pruneBufLeetLSq1[:0]); sqOK {
									sqStr := unsafeBytesToString(sqOut)
									if !checkCand(sqStr) || !checkFollowupTelexVNI(sqStr) {
										return false
									}
								}
							}
						}
					}
				}
			}
		}
	}
	return true
}

func canPruneDeobfuscation(ws *scanWorkspace, views *TokenViews, automaton *TokenAutomaton, primaryMatchedAny, allowTrailingTrim bool) bool {
	return canPruneDeobfuscationDual(ws, views, automaton, primaryMatchedAny, allowTrailingTrim, nil, false, false)
}

func canPruneDeobfuscationDual(
	ws *scanWorkspace,
	views *TokenViews,
	automatonA *TokenAutomaton,
	primaryMatchedA bool,
	allowTrailingTrimA bool,
	automatonB *TokenAutomaton,
	primaryMatchedB bool,
	allowTrailingTrimB bool,
) bool {
	if primaryMatchedA || (automatonB != nil && primaryMatchedB) || automatonA == nil || len(views.Stripped) == 0 ||
		views.HasInlineLeetSymbol || views.HasSingleCharRun {
		return false
	}
	if views.HasObfuscationSeparator {
		if !canPruneCollapsedSeparatorTokens(ws, views, automatonA, allowTrailingTrimA, automatonB, allowTrailingTrimB) {
			return false
		}
	}
	if len(ws.candidateIndices) == 0 {
		return true
	}

	var (
		hasOneInMixed  bool
		leetIStretched bool
		leetITelex     bool
		leetIVNI       bool
		leetLStretched bool
		leetLTelex     bool
		leetLVNI       bool
		sqTelex        bool
		sqVNI          bool
	)

	stripped := views.Stripped
	hasNonASCII := views.HasNonASCII
	spans := ws.tokSpans
	candidateFlags := ws.candidateFlags
	useFlags := len(candidateFlags) == len(ws.candidateIndices)
	cacheUsed := 0

	for cPos, idx := range ws.candidateIndices {
		var cFlags uint8
		if useFlags {
			cFlags = candidateFlags[cPos]
		}
		tok := stripped[idx]
		nonASCII := hasNonASCII && idx < len(spans) && spans[idx]&tokSpanNonASCII != 0
		var entry pruneCandCacheEntry
		if views.HasLeetCandidate && (!useFlags || cFlags&(candFlagMixedAlnum|candFlagLeetDigit) == (candFlagMixedAlnum|candFlagLeetDigit)) {
			entry.flags = pruneCandChecked
			if out, ok, hasOne, hasNonLeetDigit := decodeMixedLeetBytes(tok, 'i', ws.pruneAuxBuf[:0]); ok {
				entry.flags |= pruneCandLeetIOK
				if cPos < maxPruneCachedCands && len(out) <= 64 && cacheUsed+len(out) <= len(ws.pruneCacheBuf) {
					entry.leetIOff = uint16(cacheUsed)
					entry.leetILen = uint8(len(out))
					cacheUsed += copy(ws.pruneCacheBuf[cacheUsed:], out)
					entry.flags |= pruneCandLeetICached
				}
				if hasOne {
					hasOneInMixed = true
					entry.flags |= pruneCandHasOne
				}
				dStr := unsafeBytesToString(out)
				dDup := hasAdjacentDuplicateByte(dStr)
				if dDup {
					entry.flags |= pruneCandLeetIDup
				}
				dStretched := dDup || (nonASCII && tokenIsStretched(dStr))
				dTelex := tokenMayBeTelexForOrigin(dStr, nonASCII)
				if dTelex {
					entry.flags |= pruneCandLeetITelex
				}
				dVNI := hasNonLeetDigit && tokenMayBeVNI(dStr)
				if dVNI {
					entry.flags |= pruneCandLeetIVNI
				}
				dSqTelex := dTelex
				dSqVNI := dVNI
				if dDup && (!dSqTelex || (hasNonLeetDigit && !dSqVNI)) {
					for _, maxRep := range [2]int{1, 2} {
						if sqOut, sqOK := squashTokenRepeatsBytes(dStr, maxRep, ws.pruneBufSq1[:0]); sqOK {
							sqStr := unsafeBytesToString(sqOut)
							if !dSqTelex && tokenMayBeTelexForOrigin(sqStr, nonASCII) {
								dSqTelex = true
							}
							if hasNonLeetDigit && !dSqVNI && tokenMayBeVNI(sqStr) {
								dSqVNI = true
							}
						}
					}
				}
				if dStretched {
					leetIStretched = true
				}
				if dSqTelex {
					leetITelex = true
				}
				if dSqVNI {
					leetIVNI = true
				}
				if !hasOne {
					if dStretched {
						leetLStretched = true
					}
					if dSqTelex {
						leetLTelex = true
					}
					if dSqVNI {
						leetLVNI = true
					}
				} else if !(tok == "no1" && !nonASCII) {
					var outL []byte
					okL := false
					if len(out) == len(tok) {
						outL = out
						for i := 0; i < len(tok); i++ {
							if tok[i] == '1' {
								outL[i] = 'l'
							}
						}
						okL = true
					} else {
						outL, okL, _, _ = decodeMixedLeetBytes(tok, 'l', ws.pruneAuxBuf[:0])
					}
					if okL {
						entry.flags |= pruneCandLeetLOK
						if cPos < maxPruneCachedCands && len(outL) <= 64 && cacheUsed+len(outL) <= len(ws.pruneCacheBuf) {
							entry.leetLOff = uint16(cacheUsed)
							entry.leetLLen = uint8(len(outL))
							cacheUsed += copy(ws.pruneCacheBuf[cacheUsed:], outL)
							entry.flags |= pruneCandLeetLCached
						}
						dStrL := unsafeBytesToString(outL)
						lDup := hasAdjacentDuplicateByte(dStrL)
						if lDup {
							entry.flags |= pruneCandLeetLDup
						}
						lStretched := lDup || (nonASCII && tokenIsStretched(dStrL))
						lTelex := tokenMayBeTelexForOrigin(dStrL, nonASCII)
						if lTelex {
							entry.flags |= pruneCandLeetLTelex
						}
						lVNI := hasNonLeetDigit && tokenMayBeVNI(dStrL)
						if lVNI {
							entry.flags |= pruneCandLeetLVNI
						}
						lSqTelex := lTelex
						lSqVNI := lVNI
						if lDup && (!lSqTelex || (hasNonLeetDigit && !lSqVNI)) {
							for _, maxRep := range [2]int{1, 2} {
								if sqOut, sqOK := squashTokenRepeatsBytes(dStrL, maxRep, ws.pruneBufSq1[:0]); sqOK {
									sqStr := unsafeBytesToString(sqOut)
									if !lSqTelex && tokenMayBeTelexForOrigin(sqStr, nonASCII) {
										lSqTelex = true
									}
									if hasNonLeetDigit && !lSqVNI && tokenMayBeVNI(sqStr) {
										lSqVNI = true
									}
								}
							}
						}
						if lStretched {
							leetLStretched = true
						}
						if lSqTelex {
							leetLTelex = true
						}
						if lSqVNI {
							leetLVNI = true
						}
					}
				}
			}
		}
		if cPos < maxPruneCachedCands {
			ws.pruneCandCache[cPos] = entry
		}
		if (views.HasStretched || views.hasDoubleLetter) && (!sqTelex || !sqVNI) && (!useFlags || cFlags&candFlagRepeat2 != 0) && hasAdjacentDuplicateByte(tok) {
			for _, maxRep := range [2]int{1, 2} {
				if sqOut, sqOK := squashTokenRepeatsBytes(tok, maxRep, ws.pruneBufSq1[:0]); sqOK {
					sqStr := unsafeBytesToString(sqOut)
					if !sqTelex && tokenMayBeTelexForOrigin(sqStr, nonASCII) {
						sqTelex = true
					}
					if !sqVNI && tokenMayBeVNI(sqStr) {
						sqVNI = true
					}
				}
			}
		}
	}

	var activePipes uint32
	if views.HasLeetCandidate {
		activePipes |= 1 << pipelineLeetI
		allowStretchI := views.HasStretched || leetIStretched
		allowTelexI := views.HasTelexCandidate || leetITelex
		allowVNII := views.HasVNICandidate || leetIVNI
		if allowStretchI {
			activePipes |= (1 << pipelineLeetISquash1) | (1 << pipelineLeetISquash2)
			if allowTelexI || sqTelex {
				activePipes |= (1 << pipelineLeetISquash1Telex) | (1 << pipelineLeetISquash2Telex)
			}
			if allowVNII || sqVNI {
				activePipes |= (1 << pipelineLeetISquash1VNI) | (1 << pipelineLeetISquash2VNI)
			}
		}
		if allowTelexI {
			activePipes |= 1 << pipelineLeetITelex
		}
		if allowVNII {
			activePipes |= 1 << pipelineLeetIVNI
		}
		if (views.HasVNICandidate || ((views.HasStretched || views.hasDoubleLetter) && sqVNI)) && (leetIStretched || leetLStretched) {
			return false
		}
		if views.HasVNICandidate {
			activePipes |= 1 << pipelineVNILeetI
			if hasOneInMixed {
				activePipes |= 1 << pipelineVNILeetL
			}
		}
		if views.HasStretched && (views.HasVNICandidate || sqVNI) {
			activePipes |= (1 << pipelineSquash1VNILeetI) | (1 << pipelineSquash2VNILeetI)
			if hasOneInMixed {
				activePipes |= (1 << pipelineSquash1VNILeetL) | (1 << pipelineSquash2VNILeetL)
			}
		} else if views.hasDoubleLetter && (views.HasVNICandidate || sqVNI) {
			activePipes |= 1 << pipelineSquash1VNILeetI
			if hasOneInMixed {
				activePipes |= 1 << pipelineSquash1VNILeetL
			}
		}
		if hasOneInMixed {
			activePipes |= 1 << pipelineLeetL
			allowStretchL := views.HasStretched || leetLStretched
			allowTelexL := views.HasTelexCandidate || leetLTelex
			allowVNIL := views.HasVNICandidate || leetLVNI
			if allowStretchL {
				activePipes |= (1 << pipelineLeetLSquash1) | (1 << pipelineLeetLSquash2)
				if allowTelexL || sqTelex {
					activePipes |= (1 << pipelineLeetLSquash1Telex) | (1 << pipelineLeetLSquash2Telex)
				}
				if allowVNIL || sqVNI {
					activePipes |= (1 << pipelineLeetLSquash1VNI) | (1 << pipelineLeetLSquash2VNI)
				}
			}
			if allowTelexL {
				activePipes |= 1 << pipelineLeetLTelex
			}
			if allowVNIL {
				activePipes |= 1 << pipelineLeetLVNI
			}
		}
	}
	if views.HasStretched {
		activePipes |= (1 << pipelineSquash1) | (1 << pipelineSquash2)
		if views.HasTelexCandidate || sqTelex {
			activePipes |= (1 << pipelineSquash1Telex) | (1 << pipelineSquash2Telex)
		}
		if views.HasVNICandidate || sqVNI {
			activePipes |= (1 << pipelineSquash1VNI) | (1 << pipelineSquash2VNI)
		}
	} else if views.hasDoubleLetter {
		activePipes |= 1 << pipelineSquash1
		if views.HasTelexCandidate || sqTelex {
			activePipes |= 1 << pipelineSquash1Telex
		}
		if views.HasVNICandidate || sqVNI {
			activePipes |= 1 << pipelineSquash1VNI
		}
	}
	if views.HasTelexCandidate {
		activePipes |= 1 << pipelineTelex
	}
	if views.HasVNICandidate {
		activePipes |= 1 << pipelineVNI
	}

	radiusA := max(automatonA.maxPatLen, 1) - 1
	if radiusA*2+1 > 32 {
		return false
	}
	radiusB := 0
	if automatonB != nil {
		radiusB = max(automatonB.maxPatLen, 1) - 1
		if radiusB*2+1 > 32 {
			return false
		}
	}

	const pipeMaskLeetI uint32 = (1 << 9) - 1
	leetLOnlyPipes := (activePipes & pipeMaskLeetL) &^ ((activePipes & pipeMaskLeetI) << 9)
	maskedLeetLPipes := pipeMaskLeetL &^ leetLOnlyPipes

	var seenKeys [12]uint64
	var seenLens [12]uint8
	var seenHits [12]uint8
	windowScansRemaining := maxPruneWindowScans

	for cPos, idx := range ws.candidateIndices {
		var cFlags uint8
		if useFlags {
			cFlags = candidateFlags[cPos]
		}
		tok := stripped[idx]
		nonASCII := hasNonASCII && idx < len(spans) && spans[idx]&tokSpanNonASCII != 0

		var tokHasRepeat bool
		if useFlags {
			tokHasRepeat = cFlags&candFlagRepeat2 != 0
		} else {
			tokHasRepeat = hasAdjacentDuplicateByte(tok)
		}
		tokMayTelex := (!useFlags || cFlags&candFlagDigit == 0) && (!useFlags || nonASCII || cFlags&candFlagTelex != 0)
		tokMayVNI := !useFlags || (cFlags&candFlagMixedAlnum != 0 && cFlags&candFlagLeadingDigit == 0)

		var entry pruneCandCacheEntry
		checkedLeet := false
		if cPos < maxPruneCachedCands {
			entry = ws.pruneCandCache[cPos]
			checkedLeet = entry.flags&pruneCandChecked != 0
		}
		tokCanLeetI := !useFlags || cFlags&(candFlagMixedAlnum|candFlagLeetDigit) == (candFlagMixedAlnum|candFlagLeetDigit)
		if checkedLeet {
			tokCanLeetI = entry.flags&pruneCandLeetIOK != 0
		}
		tokHasOne := tokCanLeetI && (!checkedLeet || entry.flags&pruneCandHasOne != 0)

		tokPipes := activePipes
		if !tokHasRepeat {
			tokPipes &^= (1 << pipelineSquash1) | (1 << pipelineSquash2)
			if !tokMayTelex {
				tokPipes &^= (1 << pipelineSquash1Telex) | (1 << pipelineSquash2Telex)
			}
			if !tokMayVNI {
				tokPipes &^= (1 << pipelineSquash1VNI) | (1 << pipelineSquash2VNI)
			}
			if !tokMayVNI && !tokCanLeetI {
				tokPipes &^= (1 << pipelineSquash1VNILeetI) | (1 << pipelineSquash2VNILeetI) |
					(1 << pipelineSquash1VNILeetL) | (1 << pipelineSquash2VNILeetL)
			}
		}
		if !tokMayTelex {
			tokPipes &^= 1 << pipelineTelex
		}
		if !tokMayVNI {
			tokPipes &^= 1 << pipelineVNI
			if !tokCanLeetI {
				tokPipes &^= (1 << pipelineVNILeetI) | (1 << pipelineVNILeetL)
			}
		}
		if !tokHasOne {
			tokPipes &^= maskedLeetLPipes
		}
		if !tokCanLeetI {
			tokPipes &^= (1 << pipelineLeetI) | (1 << pipelineLeetL) | maskedLeetLPipes
			if !tokHasRepeat {
				tokPipes &^= (1 << pipelineLeetISquash1) | (1 << pipelineLeetISquash2) |
					(1 << pipelineLeetLSquash1) | (1 << pipelineLeetLSquash2)
				if !tokMayTelex {
					tokPipes &^= (1 << pipelineLeetITelex) | (1 << pipelineLeetISquash1Telex) | (1 << pipelineLeetISquash2Telex) |
						(1 << pipelineLeetLTelex) | (1 << pipelineLeetLSquash1Telex) | (1 << pipelineLeetLSquash2Telex)
				}
				if !tokMayVNI {
					tokPipes &^= (1 << pipelineLeetIVNI) | (1 << pipelineLeetISquash1VNI) | (1 << pipelineLeetISquash2VNI) |
						(1 << pipelineLeetLVNI) | (1 << pipelineLeetLSquash1VNI) | (1 << pipelineLeetLSquash2VNI)
				}
			}
		}
		if tokPipes == 0 {
			continue
		}

		seenCount := 0

		var sq1Str, sq2Str string
		var sq1Chg, sq2Chg bool
		sq1Ready, sq2Ready := false, false

		var leetIStr, leetISq1Str, leetISq2Str string
		var leetIChg, leetISq1Chg, leetISq2Chg, leetHasOne bool
		leetIReady, leetISq1Ready, leetISq2Ready := false, false, false
		if !tokCanLeetI {
			leetIReady = true
			leetIStr = tok
		} else if checkedLeet && entry.flags&pruneCandLeetICached != 0 {
			leetIReady = true
			leetIChg = true
			leetHasOne = entry.flags&pruneCandHasOne != 0
			leetIStr = unsafeBytesToString(ws.pruneCacheBuf[entry.leetIOff : int(entry.leetIOff)+int(entry.leetILen)])
			if entry.flags&pruneCandLeetIDup == 0 {
				leetISq1Ready, leetISq1Str, leetISq1Chg = true, leetIStr, true
				leetISq2Ready, leetISq2Str, leetISq2Chg = true, leetIStr, true
			}
		}

		var leetLStr, leetLSq1Str, leetLSq2Str string
		var leetLChg, leetLSq1Chg, leetLSq2Chg bool
		leetLReady, leetLSq1Ready, leetLSq2Ready := false, false, false
		if checkedLeet && entry.flags&pruneCandHasOne != 0 {
			if entry.flags&pruneCandLeetLCached != 0 {
				leetLReady = true
				leetLChg = true
				leetLStr = unsafeBytesToString(ws.pruneCacheBuf[entry.leetLOff : int(entry.leetLOff)+int(entry.leetLLen)])
				if entry.flags&pruneCandLeetLDup == 0 {
					leetLSq1Ready, leetLSq1Str, leetLSq1Chg = true, leetLStr, true
					leetLSq2Ready, leetLSq2Str, leetLSq2Chg = true, leetLStr, true
				}
			} else if entry.flags&pruneCandLeetLOK == 0 {
				leetLReady = true
				leetLStr = tok
			}
		}

		for pipes := tokPipes; pipes != 0; {
			pipe := deobfPipeline(bits.TrailingZeros32(pipes))
			pipes &= pipes - 1

			desc := pipelineDescTable[pipe]
			baseIdx, suffixKind := desc.base, desc.suffix
			var baseStr string
			var baseChg bool

			switch baseIdx {
			case 0:
				baseStr = tok
			case 1:
				if !sq1Ready {
					sq1Ready = true
					if tokHasRepeat {
						if out, ok := squashTokenRepeatsBytes(tok, 1, ws.pruneBufSq1[:0]); ok {
							sq1Str = unsafeBytesToString(out)
							sq1Chg = true
						}
					}
					if !sq1Chg {
						sq1Str = tok
					}
				}
				baseStr, baseChg = sq1Str, sq1Chg
			case 2:
				if !sq2Ready {
					sq2Ready = true
					if tokHasRepeat {
						if out, ok := squashTokenRepeatsBytes(tok, 2, ws.pruneBufSq2[:0]); ok {
							sq2Str = unsafeBytesToString(out)
							sq2Chg = true
						}
					}
					if !sq2Chg {
						sq2Str = tok
					}
				}
				baseStr, baseChg = sq2Str, sq2Chg
			case 3, 4, 5:
				if !leetIReady {
					leetIReady = true
					if !(len(tok) == 1 && tok[0] == '1') {
						if out, ok, hasOne, _ := decodeMixedLeetBytes(tok, 'i', ws.pruneBufLeetI[:0]); ok {
							leetIStr = unsafeBytesToString(out)
							leetIChg = true
							leetHasOne = hasOne
						}
					}
					if !leetIChg {
						leetIStr = tok
					}
				}
				if baseIdx == 3 {
					baseStr, baseChg = leetIStr, leetIChg
				} else if baseIdx == 4 {
					if !leetISq1Ready {
						leetISq1Ready = true
						leetISq1Str, leetISq1Chg = leetIStr, leetIChg
						if hasAdjacentDuplicateByte(leetIStr) {
							if out, ok := squashTokenRepeatsBytes(leetIStr, 1, ws.pruneBufLeetISq1[:0]); ok {
								leetISq1Str = unsafeBytesToString(out)
								leetISq1Chg = true
							}
						}
					}
					baseStr, baseChg = leetISq1Str, leetISq1Chg
				} else {
					if !leetISq2Ready {
						leetISq2Ready = true
						leetISq2Str, leetISq2Chg = leetIStr, leetIChg
						if hasAdjacentDuplicateByte(leetIStr) {
							if out, ok := squashTokenRepeatsBytes(leetIStr, 2, ws.pruneBufLeetISq2[:0]); ok {
								leetISq2Str = unsafeBytesToString(out)
								leetISq2Chg = true
							}
						}
					}
					baseStr, baseChg = leetISq2Str, leetISq2Chg
				}
			case 6, 7, 8:
				if !leetIReady {
					leetIReady = true
					if !(len(tok) == 1 && tok[0] == '1') {
						if out, ok, hasOne, _ := decodeMixedLeetBytes(tok, 'i', ws.pruneBufLeetI[:0]); ok {
							leetIStr = unsafeBytesToString(out)
							leetIChg = true
							leetHasOne = hasOne
						}
					}
					if !leetIChg {
						leetIStr = tok
					}
				}
				if !leetHasOne {
					if (uint32(1)<<pipe)&leetLOnlyPipes == 0 {
						continue
					}
					if baseIdx == 6 {
						baseStr, baseChg = leetIStr, leetIChg
					} else if baseIdx == 7 {
						if !leetISq1Ready {
							leetISq1Ready = true
							leetISq1Str, leetISq1Chg = leetIStr, leetIChg
							if hasAdjacentDuplicateByte(leetIStr) {
								if out, ok := squashTokenRepeatsBytes(leetIStr, 1, ws.pruneBufLeetISq1[:0]); ok {
									leetISq1Str = unsafeBytesToString(out)
									leetISq1Chg = true
								}
							}
						}
						baseStr, baseChg = leetISq1Str, leetISq1Chg
					} else {
						if !leetISq2Ready {
							leetISq2Ready = true
							leetISq2Str, leetISq2Chg = leetIStr, leetIChg
							if hasAdjacentDuplicateByte(leetIStr) {
								if out, ok := squashTokenRepeatsBytes(leetIStr, 2, ws.pruneBufLeetISq2[:0]); ok {
									leetISq2Str = unsafeBytesToString(out)
									leetISq2Chg = true
								}
							}
						}
						baseStr, baseChg = leetISq2Str, leetISq2Chg
					}
					break
				}
				if !leetLReady {
					leetLReady = true
					if !(tok == "no1" && !nonASCII) && !(len(tok) == 1 && tok[0] == '1') {
						if out, ok, _, _ := decodeMixedLeetBytes(tok, 'l', ws.pruneBufLeetL[:0]); ok {
							leetLStr = unsafeBytesToString(out)
							leetLChg = true
						}
					}
					if !leetLChg {
						leetLStr = tok
					}
				}
				if baseIdx == 6 {
					baseStr, baseChg = leetLStr, leetLChg
				} else if baseIdx == 7 {
					if !leetLSq1Ready {
						leetLSq1Ready = true
						leetLSq1Str, leetLSq1Chg = leetLStr, leetLChg
						if hasAdjacentDuplicateByte(leetLStr) {
							if out, ok := squashTokenRepeatsBytes(leetLStr, 1, ws.pruneBufLeetLSq1[:0]); ok {
								leetLSq1Str = unsafeBytesToString(out)
								leetLSq1Chg = true
							}
						}
					}
					baseStr, baseChg = leetLSq1Str, leetLSq1Chg
				} else {
					if !leetLSq2Ready {
						leetLSq2Ready = true
						leetLSq2Str, leetLSq2Chg = leetLStr, leetLChg
						if hasAdjacentDuplicateByte(leetLStr) {
							if out, ok := squashTokenRepeatsBytes(leetLStr, 2, ws.pruneBufLeetLSq2[:0]); ok {
								leetLSq2Str = unsafeBytesToString(out)
								leetLSq2Chg = true
							}
						}
					}
					baseStr, baseChg = leetLSq2Str, leetLSq2Chg
				}
			}

			candTok := baseStr
			changed := baseChg
			if suffixKind == 1 {
				skipTelex := (baseIdx == 3 && checkedLeet && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetITelex == 0) ||
					(baseIdx == 6 && checkedLeet &&
						((leetHasOne && entry.flags&pruneCandLeetLOK != 0 && entry.flags&pruneCandLeetLTelex == 0) ||
							(!leetHasOne && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetITelex == 0)))
				if !skipTelex {
					if nonASCII && tokenMayBeMixedTelex(baseStr) {
						return false
					}
					if baseChg || tokMayTelex {
						if _, strOut, ok := decodeTelexBytes(baseStr, nil, ws.pruneAuxBuf[:0], false); ok {
							candTok = unsafeBytesToString(strOut)
							changed = true
						}
					}
				}
			} else if suffixKind == 2 {
				skipVNI := (baseIdx == 3 && checkedLeet && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetIVNI == 0) ||
					(baseIdx == 6 && checkedLeet &&
						((leetHasOne && entry.flags&pruneCandLeetLOK != 0 && entry.flags&pruneCandLeetLVNI == 0) ||
							(!leetHasOne && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetIVNI == 0)))
				if !skipVNI {
					if nonASCII && tokenMayBeVNI(baseStr) {
						return false
					}
					if baseChg || tokMayVNI {
						if _, strOut, ok := decodeVNIBytes(baseStr, nil, ws.pruneAuxBuf[:0], false); ok {
							candTok = unsafeBytesToString(strOut)
							changed = true
						}
					}
				}
			} else if suffixKind == 3 || suffixKind == 4 {
				if nonASCII && tokenMayBeVNI(baseStr) {
					return false
				}
				vniDecoded := false
				if baseChg || tokMayVNI {
					if _, strOut, ok := decodeVNIBytes(baseStr, nil, ws.pruneAuxBuf[:0], false); ok {
						candTok = unsafeBytesToString(strOut)
						changed = true
						vniDecoded = true
					}
				}
				if !vniDecoded && !(len(baseStr) == 1 && baseStr[0] == '1') {
					leetDecoded := false
					if baseIdx == 0 && suffixKind == 3 && leetIReady {
						if leetIChg {
							candTok = leetIStr
							changed = true
							leetDecoded = true
						}
					} else if baseIdx == 0 && suffixKind == 4 && leetLReady {
						if leetLChg {
							candTok = leetLStr
							changed = true
							leetDecoded = true
						}
					} else {
						oneMapping := rune('i')
						if suffixKind == 4 {
							oneMapping = 'l'
						}
						if !(oneMapping == 'l' && baseStr == "no1" && !nonASCII) {
							if out, ok, _, _ := decodeMixedLeetBytes(baseStr, oneMapping, ws.pruneAuxBuf[:0]); ok {
								candTok = unsafeBytesToString(out)
								changed = true
								leetDecoded = true
							}
						}
					}
					if leetDecoded && (hasAdjacentDuplicateByte(candTok) || (nonASCII && tokenIsStretched(candTok))) {
						return false
					}
				}
				if vniDecoded && (hasAdjacentDuplicateByte(candTok) || (nonASCII && tokenIsStretched(candTok))) {
					return false
				}
			}
			if !changed {
				continue
			}
			mustReject, hitsMask, _, _ := lookupDedupedCandidateTokenDual(&ws.pruneSeenBuf, &seenKeys, &seenLens, &seenHits, &seenCount, pipes != 0, candTok, nonASCII, allowTrailingTrimA, automatonA, allowTrailingTrimB, automatonB)
			if mustReject {
				return false
			}
			if hitsMask == 0 {
				if pipe == pipelineLeetI && checkedLeet && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetIDup == 0 {
					pipes &^= (1 << pipelineLeetISquash1) | (1 << pipelineLeetISquash2)
					if entry.flags&pruneCandLeetITelex == 0 {
						pipes &^= (1 << pipelineLeetITelex) | (1 << pipelineLeetISquash1Telex) | (1 << pipelineLeetISquash2Telex)
					}
					if entry.flags&pruneCandLeetIVNI == 0 {
						pipes &^= (1 << pipelineLeetIVNI) | (1 << pipelineLeetISquash1VNI) | (1 << pipelineLeetISquash2VNI)
					}
					if !tokMayVNI && !tokHasRepeat {
						pipes &^= (1 << pipelineVNILeetI) | (1 << pipelineSquash1VNILeetI) | (1 << pipelineSquash2VNILeetI)
						if !tokHasOne {
							pipes &^= (1 << pipelineVNILeetL) | (1 << pipelineSquash1VNILeetL) | (1 << pipelineSquash2VNILeetL)
						}
					}
				} else if pipe == pipelineLeetISquash1Telex && checkedLeet && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetIDup == 0 {
					pipes &^= (1 << pipelineLeetISquash2Telex) | (1 << pipelineLeetITelex)
				} else if pipe == pipelineLeetL && checkedLeet && entry.flags&pruneCandLeetLOK != 0 && entry.flags&pruneCandLeetLDup == 0 {
					pipes &^= (1 << pipelineLeetLSquash1) | (1 << pipelineLeetLSquash2)
					if entry.flags&pruneCandLeetLTelex == 0 {
						pipes &^= (1 << pipelineLeetLTelex) | (1 << pipelineLeetLSquash1Telex) | (1 << pipelineLeetLSquash2Telex)
					}
					if entry.flags&pruneCandLeetLVNI == 0 {
						pipes &^= (1 << pipelineLeetLVNI) | (1 << pipelineLeetLSquash1VNI) | (1 << pipelineLeetLSquash2VNI)
					}
					if !tokMayVNI && !tokHasRepeat {
						pipes &^= (1 << pipelineVNILeetL) | (1 << pipelineSquash1VNILeetL) | (1 << pipelineSquash2VNILeetL)
					}
				} else if pipe == pipelineLeetLSquash1Telex && checkedLeet &&
					((leetHasOne && entry.flags&pruneCandLeetLOK != 0 && entry.flags&pruneCandLeetLDup == 0) ||
						(!leetHasOne && entry.flags&pruneCandLeetIOK != 0 && entry.flags&pruneCandLeetIDup == 0)) {
					pipes &^= (1 << pipelineLeetLSquash2Telex) | (1 << pipelineLeetLTelex)
				}
				continue
			}
			if hitsMask&1 != 0 {
				if windowScansRemaining == 0 {
					return false
				}
				windowScansRemaining--
				if !canPruneDeobfuscationWindow(ws, stripped, hasNonASCII, automatonA, pipe, cPos, idx, radiusA, candTok, allowTrailingTrimA && views.hasTrailingRepeat) {
					return false
				}
			}
			if hitsMask&2 != 0 {
				if windowScansRemaining == 0 {
					return false
				}
				windowScansRemaining--
				if !canPruneDeobfuscationWindow(ws, stripped, hasNonASCII, automatonB, pipe, cPos, idx, radiusB, candTok, allowTrailingTrimB && views.hasTrailingRepeat) {
					return false
				}
			}
		}
	}
	return true
}

func visitDeobfuscatedCandidates(
	ws *scanWorkspace,
	raw string,
	views TokenViews,
	needAccented bool,
	keepSentenceBreaks bool,
	trackClauseBreaks bool,
	visit func(deobfuscatedCandidate) bool,
) {
	ws.usedCold = true
	if len(ws.deobfTokenArena) > ws.dirtyDeobfToks {
		ws.dirtyDeobfToks = len(ws.deobfTokenArena)
	}
	ws.deobfByteArena = ws.deobfByteArena[:0]
	ws.deobfTokenArena = ws.deobfTokenArena[:0]
	ws.deobfHashArena = ws.deobfHashArena[:0]
	ws.deobfKeyArena = ws.deobfKeyArena[:0]
	ws.deobfCommaArena = ws.deobfCommaArena[:0]
	ws.deobfSentenceArena = ws.deobfSentenceArena[:0]
	ws.deobfLeetArena = ws.deobfLeetArena[:0]

	ensureAccented := func() {
		if needAccented && len(views.Accented) == 0 && len(views.Stripped) > 0 {
			materializeLazyAccented(ws, raw, &views)
		}
	}

	var seenStack [16]seenCandidateEntry
	seen := seenStack[:0]
	seen = append(seen, seenCandidateEntry{
		hash:     hashCandidateTokens(views.Stripped, ws.strHashes),
		accented: views.Accented,
		stripped: views.Stripped,
	})

	emitCandidate := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, leetMask []bool, hasSlowTu bool) bool {
		if len(str) == 0 {
			return true
		}
		canonicalizeTeencodeInPlace(acc, str, hashes, keys)
		candHash := hashCandidateTokens(str, hashes)
		for i := range seen {
			if seen[i].hash == candHash && slicesEqual(str, seen[i].stripped) {
				if !needAccented {
					return true
				}
				if i == 0 && len(seen[0].accented) == 0 {
					ensureAccented()
					seen[0].accented = views.Accented
				}
				if slicesEqual(acc, seen[i].accented) {
					return true
				}
			}
		}
		seen = append(seen, seenCandidateEntry{
			hash:     candHash,
			accented: acc,
			stripped: str,
		})
		return visit(deobfuscatedCandidate{
			accented:       acc,
			stripped:       str,
			hashes:         hashes,
			keys:           keys,
			spans:          spans,
			commaBreaks:    commas,
			sentenceBreaks: sentences,
			clauseBreaks:   clauses,
			leetMask:       leetMask,
			hasSlowTu:      hasSlowTu,
		})
	}
	emitSquashedPair := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, leetMask []bool, baseSlowTu bool) bool {
		sq1 := squashTokenPair(ws, acc, str, hashes, keys, 1, needAccented)
		if sq1.changed {
			if !emitCandidate(sq1.accented, sq1.stripped, sq1.hashes, sq1.keys, spans, commas, sentences, clauses, leetMask, baseSlowTu || sq1.hasSlowTu) {
				return false
			}
		}
		sq2 := squashTokenPair(ws, acc, str, hashes, keys, 2, needAccented)
		if sq2.changed {
			if !emitCandidate(sq2.accented, sq2.stripped, sq2.hashes, sq2.keys, spans, commas, sentences, clauses, leetMask, baseSlowTu || sq2.hasSlowTu) {
				return false
			}
		}
		return true
	}
	emitVNICandidate := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, baseSlowTu bool) bool {
		vAcc, vStr, vHashes, vKeys, ok, vSlow := decodeVNITokens(ws, acc, str, hashes, keys, needAccented)
		if !ok {
			return true
		}
		vSlowTu := baseSlowTu || vSlow
		if !emitCandidate(vAcc, vStr, vHashes, vKeys, spans, commas, sentences, clauses, nil, vSlowTu) {
			return false
		}
		if hasLeetCandidateInTokens(vStr) {
			vLeetI := decodeMixedLeetTokens(ws, vAcc, vStr, vHashes, vKeys, nil, 'i', needAccented)
			if vLeetI.changed {
				if !emitCandidate(vLeetI.accented, vLeetI.stripped, vLeetI.hashes, vLeetI.keys, spans, commas, sentences, clauses, vLeetI.leetMask, vSlowTu) {
					return false
				}
				if vLeetI.changedStretched {
					if !emitSquashedPair(vLeetI.accented, vLeetI.stripped, vLeetI.hashes, vLeetI.keys, spans, commas, sentences, clauses, vLeetI.leetMask, vSlowTu) {
						return false
					}
				}
			}
			if vLeetI.hasOneInMixed {
				vLeetL := decodeMixedLeetTokens(ws, vAcc, vStr, vHashes, vKeys, nil, 'l', needAccented)
				if vLeetL.changed {
					if !emitCandidate(vLeetL.accented, vLeetL.stripped, vLeetL.hashes, vLeetL.keys, spans, commas, sentences, clauses, vLeetL.leetMask, vSlowTu) {
						return false
					}
					if vLeetL.changedStretched {
						if !emitSquashedPair(vLeetL.accented, vLeetL.stripped, vLeetL.hashes, vLeetL.keys, spans, commas, sentences, clauses, vLeetL.leetMask, vSlowTu) {
							return false
						}
					}
				}
			}
		}
		return true
	}
	emitTelexAndVNIIfPresent := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, baseSlowTu, allowTelex, allowVNI bool) bool {
		if allowTelex {
			if tAcc, tStr, tHashes, tKeys, ok, tSlow := decodeTelexTokens(ws, acc, str, hashes, keys, needAccented); ok {
				if !emitCandidate(tAcc, tStr, tHashes, tKeys, spans, commas, sentences, clauses, nil, baseSlowTu || tSlow) {
					return false
				}
			}
		}
		if allowVNI {
			return emitVNICandidate(acc, str, hashes, keys, spans, commas, sentences, clauses, baseSlowTu)
		}
		return true
	}
	emitSquashedVariants := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, leetMask []bool, baseSlowTu, allowTelex, allowVNI bool) bool {
		sq1 := squashTokenPair(ws, acc, str, hashes, keys, 1, needAccented)
		if sq1.changed {
			if !emitCandidate(sq1.accented, sq1.stripped, sq1.hashes, sq1.keys, spans, commas, sentences, clauses, leetMask, baseSlowTu || sq1.hasSlowTu) {
				return false
			}
		}
		sq2 := squashTokenPair(ws, acc, str, hashes, keys, 2, needAccented)
		if sq2.changed {
			if !emitCandidate(sq2.accented, sq2.stripped, sq2.hashes, sq2.keys, spans, commas, sentences, clauses, leetMask, baseSlowTu || sq2.hasSlowTu) {
				return false
			}
			if !emitTelexAndVNIIfPresent(sq2.accented, sq2.stripped, sq2.hashes, sq2.keys, spans, commas, sentences, clauses, baseSlowTu || sq2.hasSlowTu, allowTelex || sq2.changedTelex, allowVNI || sq2.changedVNI) {
				return false
			}
		}
		if sq1.changed {
			return emitTelexAndVNIIfPresent(sq1.accented, sq1.stripped, sq1.hashes, sq1.keys, spans, commas, sentences, clauses, baseSlowTu || sq1.hasSlowTu, allowTelex || sq1.changedTelex, allowVNI || sq1.changedVNI)
		}
		return true
	}
	emitSingleCharRunFollowup := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, leetMask []bool, decodeLeet bool, oneMapping rune, baseSlowTu bool) bool {
		srcClauses := clauses
		if trackClauseBreaks && len(srcClauses) == 0 && len(spans) == len(str) {
			srcClauses = collectClauseBreaksFromSpans(ws, raw, spans, str)
		}
		joined := collapseSingleObfCharRuns(ws, acc, str, hashes, keys, commas, sentences, srcClauses, leetMask, decodeLeet, oneMapping)
		jAcc := joined.accented
		if !needAccented {
			jAcc = nil
		}
		jSlowTu := baseSlowTu || joined.hasSlowTu
		if !emitCandidate(jAcc, joined.stripped, joined.hashes, joined.keys, nil, joined.commaBreaks, joined.sentenceBreaks, joined.clauseBreaks, joined.leetMask, jSlowTu) {
			return false
		}
		jTelex, jVNI := joined.hasTelex, joined.hasVNI
		if joined.hasStretched || (decodeLeet && joined.hasAdjDup) {
			if !emitSquashedVariants(jAcc, joined.stripped, joined.hashes, joined.keys, nil, joined.commaBreaks, joined.sentenceBreaks, joined.clauseBreaks, joined.leetMask, jSlowTu, jTelex, jVNI) {
				return false
			}
		}
		if jTelex || jVNI {
			if !emitTelexAndVNIIfPresent(jAcc, joined.stripped, joined.hashes, joined.keys, nil, joined.commaBreaks, joined.sentenceBreaks, joined.clauseBreaks, jSlowTu, jTelex, jVNI) {
				return false
			}
		}
		return true
	}
	emitComposedFollowups := func(acc, str []string, hashes []uint32, keys []uint64, spans []uint64, commas, sentences, clauses []int, leetMask []bool, decodeLeet bool, oneMapping rune, baseSlowTu, allowStretch, allowTelex, allowVNI, allowSingleChar bool) bool {
		if allowStretch {
			if !emitSquashedVariants(acc, str, hashes, keys, spans, commas, sentences, clauses, leetMask, baseSlowTu, allowTelex, allowVNI) {
				return false
			}
		}
		if allowTelex || allowVNI {
			if !emitTelexAndVNIIfPresent(acc, str, hashes, keys, spans, commas, sentences, clauses, baseSlowTu, allowTelex, allowVNI) {
				return false
			}
		}
		if allowSingleChar {
			return emitSingleCharRunFollowup(acc, str, hashes, keys, spans, commas, sentences, clauses, leetMask, decodeLeet, oneMapping, baseSlowTu)
		}
		return true
	}

	if views.HasObfuscationSeparator || views.HasLeetCandidate {
		var (
			symbolAccented        []string
			symbolStripped        []string
			symHashes             []uint32
			symKeys               []uint64
			symSpans              []uint64
			symCommas             []int
			symSentences          []int
			symClauses            []int
			symLeetMask           []bool
			symHasSlowTu          bool
			symMapped             bool
			symBaseStretched      bool
			symBaseTelex          bool
			symBaseVNI            bool
			symBaseSingleChar     bool
			plainAccented         []string
			plainStripped         []string
			plainHashes           []uint32
			plainKeys             []uint64
			plainCommas           []int
			plainSentences        []int
			plainClauses          []int
			plainHasSlowTu        bool
			plainHasTelex         bool
			plainHasVNI           bool
			plainHasStretchOrDup  bool
			plainHasSingleCharRun bool
			runLeet               = views.HasLeetCandidate
		)
		if views.HasObfuscationSeparator || views.HasInlineLeetSymbol {
			collapsed := collapseObfuscatedWordsSinglePass(
				ws,
				raw,
				views.HasObfuscationSeparator,
				needAccented,
				keepSentenceBreaks,
				trackClauseBreaks,
			)
			plainAccented = collapsed.plainAccented
			plainStripped = collapsed.plainStripped
			plainHashes = collapsed.plainHashes
			plainKeys = collapsed.plainKeys
			plainSentences = collapsed.plainSentences
			plainHasSlowTu = collapsed.plainHasSlowTu
			plainHasTelex = collapsed.plainHasTelex
			plainHasVNI = collapsed.plainHasVNI
			plainHasStretchOrDup = collapsed.plainHasStretched || collapsed.plainHasAdjDup
			plainHasSingleCharRun = collapsed.plainHasSingleCharRun
			symbolAccented = collapsed.symbolAccented
			symbolStripped = collapsed.symbolStripped
			symHashes = collapsed.symHashes
			symKeys = collapsed.symKeys
			symSentences = collapsed.symSentences
			symLeetMask = collapsed.symLeetMask
			symHasSlowTu = collapsed.symHasSlowTu
			symMapped = collapsed.symMapped
			symBaseStretched = collapsed.symHasStretched || collapsed.symHasAdjDup
			symBaseTelex = collapsed.symHasTelex
			symBaseVNI = collapsed.symHasVNI
			symBaseSingleChar = collapsed.symHasSingleCharRun
			plainCommas = collapsed.plainCommas
			plainClauses = collapsed.plainClauses
			symCommas = collapsed.symCommas
			symClauses = collapsed.symClauses
			if views.HasObfuscationSeparator {
				if !runLeet && collapsed.plainHasLeetCandidate {
					runLeet = true
				}
				if !emitCandidate(plainAccented, plainStripped, plainHashes, plainKeys, nil, plainCommas, plainSentences, plainClauses, nil, plainHasSlowTu) {
					return
				}
			}
		} else {
			ensureAccented()
			symbolAccented = views.Accented
			symbolStripped = views.Stripped
			symHashes = ws.strHashes
			symKeys = ws.strKeys
			symSpans = ws.tokSpans
			symCommas = views.CommaBreaks
			symSentences = views.SentenceBreaks
			symHasSlowTu = views.HasSlowTuRun
			symBaseStretched = views.HasStretched
			symBaseTelex = views.HasTelexCandidate
			symBaseVNI = views.HasVNICandidate
			symBaseSingleChar = views.HasSingleCharRun
		}

		hasOneInMixed := false
		hasStandaloneOne := false
		if runLeet {
			leetI := decodeMixedLeetTokens(ws, symbolAccented, symbolStripped, symHashes, symKeys, symLeetMask, 'i', needAccented)
			hasOneInMixed = leetI.hasOneInMixed
			hasStandaloneOne = leetI.hasStandaloneOne
			if leetI.changed {
				if !emitCandidate(leetI.accented, leetI.stripped, leetI.hashes, leetI.keys, symSpans, symCommas, symSentences, symClauses, leetI.leetMask, symHasSlowTu) {
					return
				}
				if !emitComposedFollowups(
					leetI.accented, leetI.stripped, leetI.hashes, leetI.keys, symSpans, symCommas, symSentences, symClauses, leetI.leetMask,
					true, 'i', symHasSlowTu,
					symBaseStretched || leetI.changedStretched,
					symBaseTelex || leetI.changedTelex,
					symBaseVNI || leetI.changedVNI,
					symBaseSingleChar,
				) {
					return
				}
			} else if symMapped {
				if !emitCandidate(symbolAccented, symbolStripped, symHashes, symKeys, symSpans, symCommas, symSentences, symClauses, symLeetMask, symHasSlowTu) {
					return
				}
				if !emitComposedFollowups(
					symbolAccented, symbolStripped, symHashes, symKeys, symSpans, symCommas, symSentences, symClauses, symLeetMask,
					true, 'i', symHasSlowTu,
					symBaseStretched, symBaseTelex, symBaseVNI, symBaseSingleChar,
				) {
					return
				}
			} else if symBaseSingleChar {
				if !emitSingleCharRunFollowup(symbolAccented, symbolStripped, symHashes, symKeys, symSpans, symCommas, symSentences, symClauses, symLeetMask, true, 'i', symHasSlowTu) {
					return
				}
			}
		}
		if views.HasObfuscationSeparator {
			if !emitComposedFollowups(plainAccented, plainStripped, plainHashes, plainKeys, nil, plainCommas, plainSentences, plainClauses, nil, false, 'i', plainHasSlowTu, plainHasStretchOrDup, plainHasTelex, plainHasVNI, plainHasSingleCharRun) {
				return
			}
		}
		if runLeet && (hasOneInMixed || (hasStandaloneOne && symBaseSingleChar)) {
			leetL := decodeMixedLeetTokens(ws, symbolAccented, symbolStripped, symHashes, symKeys, symLeetMask, 'l', needAccented)
			if leetL.changed {
				if !emitCandidate(leetL.accented, leetL.stripped, leetL.hashes, leetL.keys, symSpans, symCommas, symSentences, symClauses, leetL.leetMask, symHasSlowTu) {
					return
				}
				if !emitComposedFollowups(
					leetL.accented, leetL.stripped, leetL.hashes, leetL.keys, symSpans, symCommas, symSentences, symClauses, leetL.leetMask,
					true, 'l', symHasSlowTu,
					symBaseStretched || leetL.changedStretched,
					symBaseTelex || leetL.changedTelex,
					symBaseVNI || leetL.changedVNI,
					symBaseSingleChar,
				) {
					return
				}
			} else if hasStandaloneOne && symBaseSingleChar {
				if !emitSingleCharRunFollowup(symbolAccented, symbolStripped, symHashes, symKeys, symSpans, symCommas, symSentences, symClauses, symLeetMask, true, 'l', symHasSlowTu) {
					return
				}
			}
		}
	}

	if views.HasStretched {
		ensureAccented()
		if !emitSquashedVariants(views.Accented, views.Stripped, ws.strHashes, ws.strKeys, ws.tokSpans, views.CommaBreaks, views.SentenceBreaks, nil, nil, views.HasSlowTuRun, views.HasTelexCandidate, views.HasVNICandidate) {
			return
		}
	} else if views.hasDoubleLetter {
		ensureAccented()
		sq1 := squashTokenPair(ws, views.Accented, views.Stripped, ws.strHashes, ws.strKeys, 1, needAccented)
		if sq1.changed {
			if !emitCandidate(sq1.accented, sq1.stripped, sq1.hashes, sq1.keys, ws.tokSpans, views.CommaBreaks, views.SentenceBreaks, nil, nil, views.HasSlowTuRun || sq1.hasSlowTu) {
				return
			}
			if !emitTelexAndVNIIfPresent(sq1.accented, sq1.stripped, sq1.hashes, sq1.keys, ws.tokSpans, views.CommaBreaks, views.SentenceBreaks, nil, views.HasSlowTuRun || sq1.hasSlowTu, views.HasTelexCandidate || sq1.changedTelex, views.HasVNICandidate || sq1.changedVNI) {
				return
			}
		}
	}

	if views.HasSingleCharRun {
		ensureAccented()
		var srcClauses []int
		if trackClauseBreaks {
			srcClauses = collectClauseBreaksFromSpans(ws, raw, ws.tokSpans, views.Stripped)
		}
		joined := collapseSingleObfCharRuns(ws, views.Accented, views.Stripped, ws.strHashes, ws.strKeys, views.CommaBreaks, views.SentenceBreaks, srcClauses, nil, false, 'i')
		joinedAcc := joined.accented
		if !needAccented {
			joinedAcc = nil
		}
		joinedSlowTu := views.HasSlowTuRun || joined.hasSlowTu
		if !emitCandidate(joinedAcc, joined.stripped, joined.hashes, joined.keys, nil, joined.commaBreaks, joined.sentenceBreaks, joined.clauseBreaks, nil, joinedSlowTu) {
			return
		}
		jTelex, jVNI := joined.hasTelex, joined.hasVNI
		if joined.hasStretched {
			if !emitSquashedVariants(joinedAcc, joined.stripped, joined.hashes, joined.keys, nil, joined.commaBreaks, joined.sentenceBreaks, joined.clauseBreaks, nil, joinedSlowTu, jTelex, jVNI) {
				return
			}
		}
		if jTelex || jVNI {
			if !emitTelexAndVNIIfPresent(joinedAcc, joined.stripped, joined.hashes, joined.keys, nil, joined.commaBreaks, joined.sentenceBreaks, joined.clauseBreaks, joinedSlowTu, jTelex, jVNI) {
				return
			}
		}
		if views.HasLeetCandidate || joined.hasLeetCandidate {
			leetJoinedI := collapseSingleObfCharRuns(ws, views.Accented, views.Stripped, ws.strHashes, ws.strKeys, views.CommaBreaks, views.SentenceBreaks, srcClauses, nil, true, 'i')
			leetJoinedAccI := leetJoinedI.accented
			if !needAccented {
				leetJoinedAccI = nil
			}
			leetSlowI := views.HasSlowTuRun || leetJoinedI.hasSlowTu
			if !emitCandidate(leetJoinedAccI, leetJoinedI.stripped, leetJoinedI.hashes, leetJoinedI.keys, nil, leetJoinedI.commaBreaks, leetJoinedI.sentenceBreaks, leetJoinedI.clauseBreaks, leetJoinedI.leetMask, leetSlowI) {
				return
			}
			liTelex, liVNI := leetJoinedI.hasTelex, leetJoinedI.hasVNI
			if leetJoinedI.hasStretched || leetJoinedI.hasAdjDup {
				if !emitSquashedVariants(leetJoinedAccI, leetJoinedI.stripped, leetJoinedI.hashes, leetJoinedI.keys, nil, leetJoinedI.commaBreaks, leetJoinedI.sentenceBreaks, leetJoinedI.clauseBreaks, leetJoinedI.leetMask, leetSlowI, liTelex, liVNI) {
					return
				}
			}
			if liTelex || liVNI {
				if !emitTelexAndVNIIfPresent(leetJoinedAccI, leetJoinedI.stripped, leetJoinedI.hashes, leetJoinedI.keys, nil, leetJoinedI.commaBreaks, leetJoinedI.sentenceBreaks, leetJoinedI.clauseBreaks, leetSlowI, liTelex, liVNI) {
					return
				}
			}
			if joined.hasMixedOne {
				leetJoinedL := collapseSingleObfCharRuns(ws, views.Accented, views.Stripped, ws.strHashes, ws.strKeys, views.CommaBreaks, views.SentenceBreaks, srcClauses, nil, true, 'l')
				leetJoinedAccL := leetJoinedL.accented
				if !needAccented {
					leetJoinedAccL = nil
				}
				leetSlowL := views.HasSlowTuRun || leetJoinedL.hasSlowTu
				if !emitCandidate(leetJoinedAccL, leetJoinedL.stripped, leetJoinedL.hashes, leetJoinedL.keys, nil, leetJoinedL.commaBreaks, leetJoinedL.sentenceBreaks, leetJoinedL.clauseBreaks, leetJoinedL.leetMask, leetSlowL) {
					return
				}
				llTelex, llVNI := leetJoinedL.hasTelex, leetJoinedL.hasVNI
				if leetJoinedL.hasStretched || leetJoinedL.hasAdjDup {
					if !emitSquashedVariants(leetJoinedAccL, leetJoinedL.stripped, leetJoinedL.hashes, leetJoinedL.keys, nil, leetJoinedL.commaBreaks, leetJoinedL.sentenceBreaks, leetJoinedL.clauseBreaks, leetJoinedL.leetMask, leetSlowL, llTelex, llVNI) {
						return
					}
				}
				if llTelex || llVNI {
					if !emitTelexAndVNIIfPresent(leetJoinedAccL, leetJoinedL.stripped, leetJoinedL.hashes, leetJoinedL.keys, nil, leetJoinedL.commaBreaks, leetJoinedL.sentenceBreaks, leetJoinedL.clauseBreaks, leetSlowL, llTelex, llVNI) {
						return
					}
				}
			}
		}
	}

	if views.HasTelexCandidate {
		ensureAccented()
		if telexAcc, telexStr, telexHashes, telexKeys, ok, telexSlow := decodeTelexTokens(ws, views.Accented, views.Stripped, ws.strHashes, ws.strKeys, needAccented); ok {
			if !emitCandidate(telexAcc, telexStr, telexHashes, telexKeys, ws.tokSpans, views.CommaBreaks, views.SentenceBreaks, nil, nil, views.HasSlowTuRun || telexSlow) {
				return
			}
		}
	}

	if views.HasVNICandidate {
		ensureAccented()
		emitVNICandidate(views.Accented, views.Stripped, ws.strHashes, ws.strKeys, ws.tokSpans, views.CommaBreaks, views.SentenceBreaks, nil, views.HasSlowTuRun)
	}
}

func hasMixedOneToken(tokens []string) bool {
	for _, tok := range tokens {
		hasLetter := false
		hasOne := false
		for _, r := range tok {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= utf8.RuneSelf && unicode.IsLetter(r)) {
				hasLetter = true
			} else if r == '1' {
				hasOne = true
			}
		}
		if hasLetter && hasOne {
			return true
		}
	}
	return false
}

func slicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for idx := range left {
		if left[idx] != right[idx] {
			return false
		}
	}
	return true
}
