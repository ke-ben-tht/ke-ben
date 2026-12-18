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

func isSentenceBreakRune(raw string, bytePos int, r rune) bool {
	switch r {
	case '\n', '\r', ';', '?', ':', '—', '–':
		return true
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

func isPictographObfSepRune(r rune) bool {
	return (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF)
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

func tokenizeCensored(raw string) []string {
	tokens, _ := tokenizeCensoredInto(nil, raw)
	return tokens
}

func tokenizeCensoredInto(ws *scanWorkspace, raw string) ([]string, []bool) {
	var buf []byte
	var tokens []string
	var leadDFlags []bool
	if ws != nil {
		ws.usedCold = true
		if len(ws.censorToks) > ws.dirtyCensorToks {
			ws.dirtyCensorToks = len(ws.censorToks)
		}
		buf = ws.censorBuf[:0]
		if cap(buf) < len(raw) {
			buf = make([]byte, 0, len(raw))
		}
		tokens = ws.censorToks[:0]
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
		ws.censorToks = tokens
		ws.censorLeadD = leadDFlags
	}
	return tokens, leadDFlags
}

func MaskSlowTuTuTokens(accented, stripped []string) ([]string, bool) {
	return maskSlowTuTuInto(nil, accented, stripped)
}

func maskSlowTuTuInto(dst, accented, stripped []string) ([]string, bool) {
	if len(accented) < 2 || len(accented) != len(stripped) {
		return stripped, false
	}

	hasRun := false
	for idx := 0; idx+1 < len(accented); idx++ {
		tok := accented[idx]
		if len(tok) >= 4 && len(tok) <= 6 && tok[0] == 't' && isAccentedSlowTu(tok) {
			next := accented[idx+1]
			if len(next) >= 4 && len(next) <= 6 && next[0] == 't' && isAccentedSlowTu(next) {
				hasRun = true
				break
			}
		}
	}
	if !hasRun {
		return stripped, false
	}

	masked := append(dst[:0], stripped...)
	for idx := 0; idx < len(accented); {
		tok := accented[idx]
		if len(tok) >= 4 && len(tok) <= 6 && tok[0] == 't' && isAccentedSlowTu(tok) {
			runEnd := idx + 1
			for runEnd < len(accented) {
				nt := accented[runEnd]
				if len(nt) >= 4 && len(nt) <= 6 && nt[0] == 't' && isAccentedSlowTu(nt) {
					runEnd++
					continue
				}
				break
			}
			if runEnd-idx >= 2 {
				for pos := idx; pos < runEnd; pos++ {
					masked[pos] = "_slow_"
				}
				idx = runEnd
				continue
			}
		}
		idx++
	}
	return masked, true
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
	if len(ws.maskedToks) > ws.dirtyMaskedToks {
		ws.dirtyMaskedToks = len(ws.maskedToks)
	}
	masked := append(ws.maskedToks[:0], stripped...)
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
	ws.maskedToks = masked
	ws.maskedHashes = maskedHashes
	return masked, maskedHashes, true
}

func isAccentedSlowTu(token string) bool {
	return token == "từ" || token == "tư\u0300" || token == "tu\u031b\u0300" || token == "tu\u0300\u031b"
}

type deobfuscatedCandidate struct {
	accented     []string
	stripped     []string
	hashes       []uint32
	spans        []uint64
	commaBreaks  []int
	clauseBreaks []int
	leetMask     []bool
	hasSlowTu    bool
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
	var prev rune
	run := 0
	for _, r := range tok {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= utf8.RuneSelf && unicode.IsLetter(r))
		if r == prev && isLetter {
			run++
			if run >= 3 || (run >= 2 && r >= utf8.RuneSelf) {
				return true
			}
		} else {
			prev = r
			run = 1
		}
	}
	return false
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

type candPipeKind uint8

const (
	candPipeLeetI candPipeKind = iota
	candPipeLeetISq1
	candPipeLeetISq2
	candPipeLeetISq1Telex
	candPipeLeetISq1VNI
	candPipeLeetISq2Telex
	candPipeLeetISq2VNI
	candPipeLeetITelex
	candPipeLeetIVNI
	candPipeLeetL
	candPipeLeetLSq1
	candPipeLeetLSq2
	candPipeLeetLSq1Telex
	candPipeLeetLSq1VNI
	candPipeLeetLSq2Telex
	candPipeLeetLSq2VNI
	candPipeLeetLTelex
	candPipeLeetLVNI
	candPipeSq1
	candPipeSq2
	candPipeSq1Telex
	candPipeSq1VNI
	candPipeSq2Telex
	candPipeSq2VNI
	candPipeTelex
	candPipeVNI
	candPipeVNILeetI
	candPipeVNILeetL
	candPipeSq1VNILeetI
	candPipeSq1VNILeetL
	candPipeSq2VNILeetI
	candPipeSq2VNILeetL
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

func applyPipelineToToken(tok string, nonASCII bool, pipe candPipeKind, bufA, bufB *[64]byte) (string, bool) {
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
		out, ok, _ := decodeMixedLeetBytes(curr, oneMapping, nextBuf())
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
	case candPipeLeetI:
		changed = applyLeet('i')
	case candPipeLeetISq1:
		changed = applyLeet('i')
		changed = applySquash(1) || changed
	case candPipeLeetISq2:
		changed = applyLeet('i')
		changed = applySquash(2) || changed
	case candPipeLeetISq1Telex:
		changed = applyLeet('i')
		changed = applySquash(1) || changed
		changed = applyTelex() || changed
	case candPipeLeetISq1VNI:
		changed = applyLeet('i')
		changed = applySquash(1) || changed
		changed = applyVNI() || changed
	case candPipeLeetISq2Telex:
		changed = applyLeet('i')
		changed = applySquash(2) || changed
		changed = applyTelex() || changed
	case candPipeLeetISq2VNI:
		changed = applyLeet('i')
		changed = applySquash(2) || changed
		changed = applyVNI() || changed
	case candPipeLeetITelex:
		changed = applyLeet('i')
		changed = applyTelex() || changed
	case candPipeLeetIVNI:
		changed = applyLeet('i')
		changed = applyVNI() || changed
	case candPipeLeetL:
		changed = applyLeet('l')
	case candPipeLeetLSq1:
		changed = applyLeet('l')
		changed = applySquash(1) || changed
	case candPipeLeetLSq2:
		changed = applyLeet('l')
		changed = applySquash(2) || changed
	case candPipeLeetLSq1Telex:
		changed = applyLeet('l')
		changed = applySquash(1) || changed
		changed = applyTelex() || changed
	case candPipeLeetLSq1VNI:
		changed = applyLeet('l')
		changed = applySquash(1) || changed
		changed = applyVNI() || changed
	case candPipeLeetLSq2Telex:
		changed = applyLeet('l')
		changed = applySquash(2) || changed
		changed = applyTelex() || changed
	case candPipeLeetLSq2VNI:
		changed = applyLeet('l')
		changed = applySquash(2) || changed
		changed = applyVNI() || changed
	case candPipeLeetLTelex:
		changed = applyLeet('l')
		changed = applyTelex() || changed
	case candPipeLeetLVNI:
		changed = applyLeet('l')
		changed = applyVNI() || changed
	case candPipeSq1:
		changed = applySquash(1)
	case candPipeSq2:
		changed = applySquash(2)
	case candPipeSq1Telex:
		changed = applySquash(1)
		changed = applyTelex() || changed
	case candPipeSq1VNI:
		changed = applySquash(1)
		changed = applyVNI() || changed
	case candPipeSq2Telex:
		changed = applySquash(2)
		changed = applyTelex() || changed
	case candPipeSq2VNI:
		changed = applySquash(2)
		changed = applyVNI() || changed
	case candPipeTelex:
		changed = applyTelex()
	case candPipeVNI:
		changed = applyVNI()
	case candPipeVNILeetI:
		changed = applyVNI()
		if !changed {
			changed = applyLeet('i')
		}
	case candPipeVNILeetL:
		changed = applyVNI()
		if !changed {
			changed = applyLeet('l')
		}
	case candPipeSq1VNILeetI:
		changed = applySquash(1)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('i') || changed
		}
	case candPipeSq1VNILeetL:
		changed = applySquash(1)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('l') || changed
		}
	case candPipeSq2VNILeetI:
		changed = applySquash(2)
		if applyVNI() {
			changed = true
		} else {
			changed = applyLeet('i') || changed
		}
	case candPipeSq2VNILeetL:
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

func checkCandVocabHit(candTok string, hasNonASCII, allowTrailingTrim bool, automaton *TokenAutomaton) (bool, bool) {
	if allowTrailingTrim {
		if trimTrailingRepeatInAutomaton(candTok, automaton) {
			return true, false
		}
		if len(candTok) >= 6 || (hasNonASCII && len(candTok) >= 5) {
			flags := mergedCompoundAC.scanFlags(candTok)
			if flags != 0 {
				if hasNonASCII && flags&compoundTermStrippedAcc != 0 {
					return true, false
				}
				if len(candTok) >= 6 {
					if flags&compoundTermASCII != 0 {
						return true, false
					}
					if flags&compoundTermDeobf != 0 && matchesDeobfCompoundExceptions(candTok) {
						return true, false
					}
				}
			}
		}
	}
	hash, key64 := hashAndKeyToken(candTok)
	teencoded, teencHash, teencKey := candTok, hash, key64
	if len(candTok) >= 2 && len(candTok) <= 4 && uint32(candTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(candTok[0]-'a'))) != 0 {
		teencoded, teencHash, teencKey = canonicalizeTeencodeASCIIWithHashKey(candTok, hash, key64)
	}
	hitsVocab := automaton.HasTokenHashedKey(teencoded, teencHash, teencKey)
	if !hitsVocab && hasNonASCII && candTok == "mun" {
		hitsVocab = automaton.HasTokenHashedKey("mun", hash, key64)
	}
	return false, hitsVocab
}

func canPruneDeobfuscationWindow(
	ws *scanWorkspace,
	stripped []string,
	hasNonASCII bool,
	automaton *TokenAutomaton,
	pipe candPipeKind,
	cPos, idx, radius int,
	centerTok string,
	checkTrailingTrim bool,
) bool {
	var winToks [32]string
	var winHashes [32]uint32
	var winKeys [32]uint64
	var winBuf [256]byte
	var tmpA, tmpB [64]byte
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
	for start > 0 && ws.candIdxs[start-1] >= winStart {
		start--
	}
	for _, wPos := range ws.candIdxs[start:] {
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
			wTok, wChanged = applyPipelineToToken(origTok, wNonASCII, pipe, &tmpA, &tmpB)
		}
		if wChanged {
			if hasNonASCII && wTok == "mun" {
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
			return false
		}
	}
	return true
}

func pipeBaseAndSuffix(pipe candPipeKind) (int, int) {
	switch pipe {
	case candPipeSq1:
		return 1, 0
	case candPipeSq2:
		return 2, 0
	case candPipeSq1Telex:
		return 1, 1
	case candPipeSq2Telex:
		return 2, 1
	case candPipeSq1VNI:
		return 1, 2
	case candPipeSq2VNI:
		return 2, 2
	case candPipeTelex:
		return 0, 1
	case candPipeVNI:
		return 0, 2
	case candPipeVNILeetI:
		return 0, 3
	case candPipeVNILeetL:
		return 0, 4
	case candPipeSq1VNILeetI:
		return 1, 3
	case candPipeSq1VNILeetL:
		return 1, 4
	case candPipeSq2VNILeetI:
		return 2, 3
	case candPipeSq2VNILeetL:
		return 2, 4
	case candPipeLeetI:
		return 3, 0
	case candPipeLeetISq1:
		return 4, 0
	case candPipeLeetISq2:
		return 5, 0
	case candPipeLeetITelex:
		return 3, 1
	case candPipeLeetIVNI:
		return 3, 2
	case candPipeLeetISq1Telex:
		return 4, 1
	case candPipeLeetISq1VNI:
		return 4, 2
	case candPipeLeetISq2Telex:
		return 5, 1
	case candPipeLeetISq2VNI:
		return 5, 2
	case candPipeLeetL:
		return 6, 0
	case candPipeLeetLSq1:
		return 7, 0
	case candPipeLeetLSq2:
		return 8, 0
	case candPipeLeetLTelex:
		return 6, 1
	case candPipeLeetLVNI:
		return 6, 2
	case candPipeLeetLSq1Telex:
		return 7, 1
	case candPipeLeetLSq1VNI:
		return 7, 2
	case candPipeLeetLSq2Telex:
		return 8, 1
	case candPipeLeetLSq2VNI:
		return 8, 2
	default:
		return 0, 0
	}
}

func lookupDedupCandTok(seen *[12][32]byte, seenLens *[12]uint8, seenHits *[12]bool, seenCount *int, candTok string, hasNonASCII, allowTrailingTrim bool, automaton *TokenAutomaton) (bool, bool) {
	n := len(candTok)
	if n <= 32 {
		for s := 0; s < *seenCount; s++ {
			if int(seenLens[s]) == n && string(seen[s][:n]) == candTok {
				return false, seenHits[s]
			}
		}
	}
	mustReject, hit := checkCandVocabHit(candTok, hasNonASCII, allowTrailingTrim, automaton)
	if mustReject {
		return true, false
	}
	if n <= 32 && *seenCount < len(*seen) {
		idx := *seenCount
		copy(seen[idx][:n], candTok)
		seenLens[idx] = uint8(n)
		seenHits[idx] = hit
		*seenCount = idx + 1
	}
	return false, hit
}

func canPruneDeobfuscation(ws *scanWorkspace, views TokenViews, automaton *TokenAutomaton, primaryMatchedAny, allowTrailingTrim bool) bool {
	if primaryMatchedAny || automaton == nil || len(views.Stripped) == 0 ||
		views.HasObfuscationSep || views.HasInlineLeetSym || views.HasSingleCharRun {
		return false
	}
	if len(ws.candIdxs) == 0 {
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
		bufA           [64]byte
		bufB           [64]byte
	)

	stripped := views.Stripped
	hasNonASCII := views.HasNonASCII
	spans := ws.tokSpans
	candFlags := ws.candFlags
	useFlags := len(candFlags) == len(ws.candIdxs)

	for cPos, idx := range ws.candIdxs {
		var cFlags uint8
		if useFlags {
			cFlags = candFlags[cPos]
		}
		tok := stripped[idx]
		nonASCII := hasNonASCII && idx < len(spans) && spans[idx]&tokSpanNonASCII != 0
		if views.HasLeetCandidate && (!useFlags || cFlags&(candFlagMixedAlnum|candFlagLeetDigit) == (candFlagMixedAlnum|candFlagLeetDigit)) {
			if out, ok, hasOne := decodeMixedLeetBytes(tok, 'i', bufA[:0]); ok {
				if hasOne {
					hasOneInMixed = true
				}
				dStr := unsafeBytesToString(out)
				needStretched := !leetIStretched || (!hasOne && !leetLStretched)
				needTelex := !leetITelex || (!hasOne && !leetLTelex)
				needVNI := !leetIVNI || (!hasOne && !leetLVNI)
				dStretched := needStretched && tokenIsStretched(dStr)
				dTelex := needTelex && tokenMayBeTelexForOrigin(dStr, nonASCII)
				dVNI := needVNI && tokenMayBeVNI(dStr)
				if ((needTelex && !dTelex) || (needVNI && !dVNI)) && hasAdjacentDuplicateByte(dStr) {
					for _, maxRep := range [2]int{1, 2} {
						if sqOut, sqOK := squashTokenRepeatsBytes(dStr, maxRep, bufB[:0]); sqOK {
							sqStr := unsafeBytesToString(sqOut)
							if needTelex && !dTelex && tokenMayBeTelexForOrigin(sqStr, nonASCII) {
								dTelex = true
							}
							if needVNI && !dVNI && tokenMayBeVNI(sqStr) {
								dVNI = true
							}
						}
					}
				}
				if dStretched {
					leetIStretched = true
				}
				if dTelex {
					leetITelex = true
				}
				if dVNI {
					leetIVNI = true
				}
				if !hasOne {
					if dStretched {
						leetLStretched = true
					}
					if dTelex {
						leetLTelex = true
					}
					if dVNI {
						leetLVNI = true
					}
				} else if !(tok == "no1" && !nonASCII) {
					if outL, okL, _ := decodeMixedLeetBytes(tok, 'l', bufA[:0]); okL {
						dStrL := unsafeBytesToString(outL)
						if !leetLStretched && tokenIsStretched(dStrL) {
							leetLStretched = true
						}
						if !leetLTelex && tokenMayBeTelexForOrigin(dStrL, nonASCII) {
							leetLTelex = true
						}
						if !leetLVNI && tokenMayBeVNI(dStrL) {
							leetLVNI = true
						}
						if (!leetLTelex || !leetLVNI) && hasAdjacentDuplicateByte(dStrL) {
							for _, maxRep := range [2]int{1, 2} {
								if sqOut, sqOK := squashTokenRepeatsBytes(dStrL, maxRep, bufB[:0]); sqOK {
									sqStr := unsafeBytesToString(sqOut)
									if !leetLTelex && tokenMayBeTelexForOrigin(sqStr, nonASCII) {
										leetLTelex = true
									}
									if !leetLVNI && tokenMayBeVNI(sqStr) {
										leetLVNI = true
									}
								}
							}
						}
					}
				}
			}
		}
		if views.HasStretched && (!sqTelex || !sqVNI) && (!useFlags || cFlags&candFlagRepeat2 != 0) && hasAdjacentDuplicateByte(tok) {
			for _, maxRep := range [2]int{1, 2} {
				if sqOut, sqOK := squashTokenRepeatsBytes(tok, maxRep, bufB[:0]); sqOK {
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
		activePipes |= 1 << candPipeLeetI
		allowStretchI := views.HasStretched || leetIStretched
		allowTelexI := views.HasTelexCandidate || leetITelex
		allowVNII := views.HasVNICandidate || leetIVNI
		if allowStretchI {
			activePipes |= (1 << candPipeLeetISq1) | (1 << candPipeLeetISq2)
			if allowTelexI || sqTelex {
				activePipes |= (1 << candPipeLeetISq1Telex) | (1 << candPipeLeetISq2Telex)
			}
			if allowVNII || sqVNI {
				activePipes |= (1 << candPipeLeetISq1VNI) | (1 << candPipeLeetISq2VNI)
			}
		}
		if allowTelexI {
			activePipes |= 1 << candPipeLeetITelex
		}
		if allowVNII {
			activePipes |= 1 << candPipeLeetIVNI
		}
		if (views.HasVNICandidate || (views.HasStretched && sqVNI)) && (leetIStretched || leetLStretched) {
			return false
		}
		if views.HasVNICandidate {
			activePipes |= 1 << candPipeVNILeetI
			if hasOneInMixed {
				activePipes |= 1 << candPipeVNILeetL
			}
		}
		if views.HasStretched && (views.HasVNICandidate || sqVNI) {
			activePipes |= (1 << candPipeSq1VNILeetI) | (1 << candPipeSq2VNILeetI)
			if hasOneInMixed {
				activePipes |= (1 << candPipeSq1VNILeetL) | (1 << candPipeSq2VNILeetL)
			}
		}
		if hasOneInMixed {
			activePipes |= 1 << candPipeLeetL
			allowStretchL := views.HasStretched || leetLStretched
			allowTelexL := views.HasTelexCandidate || leetLTelex
			allowVNIL := views.HasVNICandidate || leetLVNI
			if allowStretchL {
				activePipes |= (1 << candPipeLeetLSq1) | (1 << candPipeLeetLSq2)
				if allowTelexL || sqTelex {
					activePipes |= (1 << candPipeLeetLSq1Telex) | (1 << candPipeLeetLSq2Telex)
				}
				if allowVNIL || sqVNI {
					activePipes |= (1 << candPipeLeetLSq1VNI) | (1 << candPipeLeetLSq2VNI)
				}
			}
			if allowTelexL {
				activePipes |= 1 << candPipeLeetLTelex
			}
			if allowVNIL {
				activePipes |= 1 << candPipeLeetLVNI
			}
		}
	}
	if views.HasStretched {
		activePipes |= (1 << candPipeSq1) | (1 << candPipeSq2)
		if views.HasTelexCandidate || sqTelex {
			activePipes |= (1 << candPipeSq1Telex) | (1 << candPipeSq2Telex)
		}
		if views.HasVNICandidate || sqVNI {
			activePipes |= (1 << candPipeSq1VNI) | (1 << candPipeSq2VNI)
		}
	}
	if views.HasTelexCandidate {
		activePipes |= 1 << candPipeTelex
	}
	if views.HasVNICandidate {
		activePipes |= 1 << candPipeVNI
	}

	radius := max(automaton.maxPatLen, 1) - 1
	if radius*2+1 > 32 {
		return false
	}

	var bufSq1 [64]byte
	var bufSq2 [64]byte
	var bufLeetI [64]byte
	var bufLeetISq1 [64]byte
	var bufLeetISq2 [64]byte
	var bufLeetL [64]byte
	var bufLeetLSq1 [64]byte
	var bufLeetLSq2 [64]byte
	var auxBuf [64]byte

	var seenBuf [12][32]byte
	var seenLens [12]uint8
	var seenHits [12]bool

	for cPos, idx := range ws.candIdxs {
		var cFlags uint8
		if useFlags {
			cFlags = candFlags[cPos]
		}
		tok := stripped[idx]
		nonASCII := hasNonASCII && idx < len(spans) && spans[idx]&tokSpanNonASCII != 0

		seenCount := 0
		var tokHasRepeat bool
		if useFlags {
			tokHasRepeat = cFlags&candFlagRepeat2 != 0
		} else {
			tokHasRepeat = hasAdjacentDuplicateByte(tok)
		}

		var sq1Str, sq2Str string
		var sq1Chg, sq2Chg bool
		sq1Ready, sq2Ready := false, false

		var leetIStr, leetISq1Str, leetISq2Str string
		var leetIChg, leetISq1Chg, leetISq2Chg, leetHasOne bool
		leetIReady, leetISq1Ready, leetISq2Ready := false, false, false
		if useFlags && cFlags&(candFlagMixedAlnum|candFlagLeetDigit) != (candFlagMixedAlnum|candFlagLeetDigit) {
			leetIReady = true
			leetIStr = tok
		}

		var leetLStr, leetLSq1Str, leetLSq2Str string
		var leetLChg, leetLSq1Chg, leetLSq2Chg bool
		leetLReady, leetLSq1Ready, leetLSq2Ready := false, false, false

		for pipes := activePipes; pipes != 0; {
			pipe := candPipeKind(bits.TrailingZeros32(pipes))
			pipes &= pipes - 1

			baseIdx, suffixKind := pipeBaseAndSuffix(pipe)
			var baseStr string
			var baseChg bool

			switch baseIdx {
			case 0:
				baseStr = tok
			case 1:
				if !sq1Ready {
					sq1Ready = true
					if tokHasRepeat {
						if out, ok := squashTokenRepeatsBytes(tok, 1, bufSq1[:0]); ok {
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
						if out, ok := squashTokenRepeatsBytes(tok, 2, bufSq2[:0]); ok {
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
						if out, ok, hasOne := decodeMixedLeetBytes(tok, 'i', bufLeetI[:0]); ok {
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
							if out, ok := squashTokenRepeatsBytes(leetIStr, 1, bufLeetISq1[:0]); ok {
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
							if out, ok := squashTokenRepeatsBytes(leetIStr, 2, bufLeetISq2[:0]); ok {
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
						if out, ok, hasOne := decodeMixedLeetBytes(tok, 'i', bufLeetI[:0]); ok {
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
					continue
				}
				if !leetLReady {
					leetLReady = true
					if !(tok == "no1" && !nonASCII) && !(len(tok) == 1 && tok[0] == '1') {
						if out, ok, _ := decodeMixedLeetBytes(tok, 'l', bufLeetL[:0]); ok {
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
							if out, ok := squashTokenRepeatsBytes(leetLStr, 1, bufLeetLSq1[:0]); ok {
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
							if out, ok := squashTokenRepeatsBytes(leetLStr, 2, bufLeetLSq2[:0]); ok {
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
				if nonASCII && tokenMayBeMixedTelex(baseStr) {
					return false
				}
				if baseChg || !useFlags || nonASCII || cFlags&candFlagTelex != 0 {
					if _, strOut, ok := decodeTelexBytes(baseStr, nil, auxBuf[:0], false); ok {
						candTok = unsafeBytesToString(strOut)
						changed = true
					}
				}
			} else if suffixKind == 2 {
				if nonASCII && tokenMayBeVNI(baseStr) {
					return false
				}
				if baseChg || !useFlags || cFlags&candFlagMixedAlnum != 0 {
					if _, strOut, ok := decodeVNIBytes(baseStr, nil, auxBuf[:0], false); ok {
						candTok = unsafeBytesToString(strOut)
						changed = true
					}
				}
			} else if suffixKind == 3 || suffixKind == 4 {
				if nonASCII && tokenMayBeVNI(baseStr) {
					return false
				}
				vniDecoded := false
				if baseChg || !useFlags || cFlags&candFlagMixedAlnum != 0 {
					if _, strOut, ok := decodeVNIBytes(baseStr, nil, auxBuf[:0], false); ok {
						candTok = unsafeBytesToString(strOut)
						changed = true
						vniDecoded = true
					}
				}
				if !vniDecoded && !(len(baseStr) == 1 && baseStr[0] == '1') {
					oneMapping := rune('i')
					if suffixKind == 4 {
						oneMapping = 'l'
					}
					if !(oneMapping == 'l' && baseStr == "no1" && !nonASCII) {
						if out, ok, _ := decodeMixedLeetBytes(baseStr, oneMapping, auxBuf[:0]); ok {
							candTok = unsafeBytesToString(out)
							changed = true
						}
					}
				}
			}
			if !changed {
				continue
			}
			mustReject, hitsVocab := lookupDedupCandTok(&seenBuf, &seenLens, &seenHits, &seenCount, candTok, nonASCII, allowTrailingTrim, automaton)
			if mustReject {
				return false
			}
			if !hitsVocab {
				continue
			}
			if !canPruneDeobfuscationWindow(ws, stripped, hasNonASCII, automaton, pipe, cPos, idx, radius, candTok, allowTrailingTrim && views.hasTrailingRepeat) {
				return false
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
	if len(ws.deobfTokArena) > ws.dirtyDeobfToks {
		ws.dirtyDeobfToks = len(ws.deobfTokArena)
	}
	ws.deobfByteArena = ws.deobfByteArena[:0]
	ws.deobfTokArena = ws.deobfTokArena[:0]
	ws.deobfHashArena = ws.deobfHashArena[:0]
	ws.deobfCommaArena = ws.deobfCommaArena[:0]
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

	emitCandidate := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, leetMask []bool, hasSlowTu bool) bool {
		if len(str) == 0 {
			return true
		}
		canonicalizeTeencodeInPlace(acc, str, hashes)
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
			accented:     acc,
			stripped:     str,
			hashes:       hashes,
			spans:        spans,
			commaBreaks:  commas,
			clauseBreaks: clauses,
			leetMask:     leetMask,
			hasSlowTu:    hasSlowTu,
		})
	}
	emitSquashedPair := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, leetMask []bool, baseSlowTu bool) bool {
		sq1 := squashTokenPair(ws, acc, str, hashes, 1, needAccented)
		if sq1.changed {
			if !emitCandidate(sq1.accented, sq1.stripped, sq1.hashes, spans, commas, clauses, leetMask, baseSlowTu || sq1.hasSlowTu) {
				return false
			}
		}
		sq2 := squashTokenPair(ws, acc, str, hashes, 2, needAccented)
		if sq2.changed {
			if !emitCandidate(sq2.accented, sq2.stripped, sq2.hashes, spans, commas, clauses, leetMask, baseSlowTu || sq2.hasSlowTu) {
				return false
			}
		}
		return true
	}
	emitVNICandidate := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, baseSlowTu bool) bool {
		vAcc, vStr, vHashes, ok, vSlow := decodeVNITokens(ws, acc, str, hashes, needAccented)
		if !ok {
			return true
		}
		vSlowTu := baseSlowTu || vSlow
		if !emitCandidate(vAcc, vStr, vHashes, spans, commas, clauses, nil, vSlowTu) {
			return false
		}
		if hasLeetCandidateInTokens(vStr) {
			vLeetI := decodeMixedLeetTokens(ws, vAcc, vStr, vHashes, nil, 'i', needAccented)
			if vLeetI.changed {
				if !emitCandidate(vLeetI.accented, vLeetI.stripped, vLeetI.hashes, spans, commas, clauses, vLeetI.leetMask, vSlowTu) {
					return false
				}
				if vLeetI.changedStretched {
					if !emitSquashedPair(vLeetI.accented, vLeetI.stripped, vLeetI.hashes, spans, commas, clauses, vLeetI.leetMask, vSlowTu) {
						return false
					}
				}
			}
			if vLeetI.hasOneInMixed {
				vLeetL := decodeMixedLeetTokens(ws, vAcc, vStr, vHashes, nil, 'l', needAccented)
				if vLeetL.changed {
					if !emitCandidate(vLeetL.accented, vLeetL.stripped, vLeetL.hashes, spans, commas, clauses, vLeetL.leetMask, vSlowTu) {
						return false
					}
					if vLeetL.changedStretched {
						if !emitSquashedPair(vLeetL.accented, vLeetL.stripped, vLeetL.hashes, spans, commas, clauses, vLeetL.leetMask, vSlowTu) {
							return false
						}
					}
				}
			}
		}
		return true
	}
	emitTelexAndVNIIfPresent := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, baseSlowTu, allowTelex, allowVNI bool) bool {
		if allowTelex {
			if tAcc, tStr, tHashes, ok, tSlow := decodeTelexTokens(ws, acc, str, hashes, needAccented); ok {
				if !emitCandidate(tAcc, tStr, tHashes, spans, commas, clauses, nil, baseSlowTu || tSlow) {
					return false
				}
			}
		}
		if allowVNI {
			return emitVNICandidate(acc, str, hashes, spans, commas, clauses, baseSlowTu)
		}
		return true
	}
	emitSquashedVariants := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, leetMask []bool, baseSlowTu, allowTelex, allowVNI bool) bool {
		sq1 := squashTokenPair(ws, acc, str, hashes, 1, needAccented)
		if sq1.changed {
			if !emitCandidate(sq1.accented, sq1.stripped, sq1.hashes, spans, commas, clauses, leetMask, baseSlowTu || sq1.hasSlowTu) {
				return false
			}
		}
		sq2 := squashTokenPair(ws, acc, str, hashes, 2, needAccented)
		if sq2.changed {
			if !emitCandidate(sq2.accented, sq2.stripped, sq2.hashes, spans, commas, clauses, leetMask, baseSlowTu || sq2.hasSlowTu) {
				return false
			}
			if !emitTelexAndVNIIfPresent(sq2.accented, sq2.stripped, sq2.hashes, spans, commas, clauses, baseSlowTu || sq2.hasSlowTu, allowTelex || sq2.changedTelex, allowVNI || sq2.changedVNI) {
				return false
			}
		}
		if sq1.changed {
			return emitTelexAndVNIIfPresent(sq1.accented, sq1.stripped, sq1.hashes, spans, commas, clauses, baseSlowTu || sq1.hasSlowTu, allowTelex || sq1.changedTelex, allowVNI || sq1.changedVNI)
		}
		return true
	}
	emitSingleCharRunFollowup := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, leetMask []bool, decodeLeet bool, oneMapping rune, baseSlowTu bool) bool {
		srcClauses := clauses
		if trackClauseBreaks && len(srcClauses) == 0 && len(spans) == len(str) {
			srcClauses = collectClauseBreaksFromSpans(ws, raw, spans, str)
		}
		joined := collapseSingleObfCharRuns(ws, acc, str, hashes, commas, srcClauses, leetMask, decodeLeet, oneMapping)
		jAcc := joined.accented
		if !needAccented {
			jAcc = nil
		}
		if !emitCandidate(jAcc, joined.stripped, joined.hashes, nil, joined.commaBreaks, joined.clauseBreaks, joined.leetMask, baseSlowTu || joined.hasSlowTu) {
			return false
		}
		if hasStretchedToken(joined.stripped) || (needAccented && !slicesSameHeader(jAcc, joined.stripped) && hasStretchedToken(jAcc)) {
			if !emitSquashedPair(jAcc, joined.stripped, joined.hashes, nil, joined.commaBreaks, joined.clauseBreaks, joined.leetMask, baseSlowTu || joined.hasSlowTu) {
				return false
			}
		}
		return true
	}
	emitComposedFollowups := func(acc, str []string, hashes []uint32, spans []uint64, commas, clauses []int, leetMask []bool, decodeLeet bool, oneMapping rune, baseSlowTu, allowStretch, allowTelex, allowVNI, allowSingleChar bool) bool {
		if allowStretch && (hasStretchedToken(str) || (needAccented && !slicesSameHeader(acc, str) && hasStretchedToken(acc))) {
			if !emitSquashedVariants(acc, str, hashes, spans, commas, clauses, leetMask, baseSlowTu, allowTelex, allowVNI) {
				return false
			}
		}
		if allowTelex || allowVNI {
			if !emitTelexAndVNIIfPresent(acc, str, hashes, spans, commas, clauses, baseSlowTu, allowTelex, allowVNI) {
				return false
			}
		}
		if allowSingleChar && hasSingleObfCharRunInTokens(str) {
			return emitSingleCharRunFollowup(acc, str, hashes, spans, commas, clauses, leetMask, decodeLeet, oneMapping, baseSlowTu)
		}
		return true
	}

	if views.HasObfuscationSep || views.HasLeetCandidate {
		var (
			symAcc            []string
			symStr            []string
			symHashes         []uint32
			symSpans          []uint64
			symCommas         []int
			symClauses        []int
			symLeetMask       []bool
			symHasSlowTu      bool
			symMapped         bool
			symBaseStretched  bool
			symBaseTelex      bool
			symBaseVNI        bool
			symBaseSingleChar bool
			plainAcc          []string
			plainStr          []string
			plainHashes       []uint32
			plainCommas       []int
			plainClauses      []int
			plainHasSlowTu    bool
			plainHasTelex     bool
			plainHasVNI       bool
			runLeet           = views.HasLeetCandidate
		)
		if views.HasObfuscationSep || views.HasInlineLeetSym {
			collapsed := collapseObfuscatedWordsSinglePass(
				ws,
				raw,
				views.HasObfuscationSep,
				needAccented,
				keepSentenceBreaks,
				trackClauseBreaks,
			)
			plainAcc = collapsed.plainAcc
			plainStr = collapsed.plainStr
			plainHashes = collapsed.plainHashes
			plainHasSlowTu = collapsed.plainHasSlowTu
			plainHasTelex = collapsed.plainHasTelex
			plainHasVNI = collapsed.plainHasVNI
			symAcc = collapsed.symAcc
			symStr = collapsed.symStr
			symHashes = collapsed.symHashes
			symLeetMask = collapsed.symLeetMask
			symHasSlowTu = collapsed.symHasSlowTu
			symMapped = collapsed.symMapped
			symBaseStretched = true
			symBaseTelex = collapsed.symHasTelex
			symBaseVNI = collapsed.symHasVNI
			symBaseSingleChar = true
			if trackClauseBreaks {
				plainClauses = collapsed.plainCommas
				symClauses = collapsed.symCommas
			} else {
				plainCommas = collapsed.plainCommas
				symCommas = collapsed.symCommas
			}
			if views.HasObfuscationSep {
				if !runLeet && hasLeetCandidateInTokens(plainStr) {
					runLeet = true
				}
				if !emitCandidate(plainAcc, plainStr, plainHashes, nil, plainCommas, plainClauses, nil, plainHasSlowTu) {
					return
				}
			}
		} else {
			ensureAccented()
			symAcc = views.Accented
			symStr = views.Stripped
			symHashes = ws.strHashes
			symSpans = ws.tokSpans
			symCommas = views.CommaBreaks
			symHasSlowTu = views.HasSlowTuRun
			symBaseStretched = views.HasStretched
			symBaseTelex = views.HasTelexCandidate
			symBaseVNI = views.HasVNICandidate
			symBaseSingleChar = views.HasSingleCharRun
		}

		hasOneInMixed := false
		hasStandaloneOne := false
		if runLeet {
			leetI := decodeMixedLeetTokens(ws, symAcc, symStr, symHashes, symLeetMask, 'i', needAccented)
			hasOneInMixed = leetI.hasOneInMixed
			hasStandaloneOne = leetI.hasStandaloneOne
			if leetI.changed {
				if !emitCandidate(leetI.accented, leetI.stripped, leetI.hashes, symSpans, symCommas, symClauses, leetI.leetMask, symHasSlowTu) {
					return
				}
				if !emitComposedFollowups(
					leetI.accented, leetI.stripped, leetI.hashes, symSpans, symCommas, symClauses, leetI.leetMask,
					true, 'i', symHasSlowTu,
					symBaseStretched || leetI.changedStretched,
					symBaseTelex || leetI.changedTelex,
					symBaseVNI || leetI.changedVNI,
					symBaseSingleChar,
				) {
					return
				}
			} else if symMapped {
				if !emitCandidate(symAcc, symStr, symHashes, symSpans, symCommas, symClauses, symLeetMask, symHasSlowTu) {
					return
				}
				if !emitComposedFollowups(
					symAcc, symStr, symHashes, symSpans, symCommas, symClauses, symLeetMask,
					true, 'i', symHasSlowTu,
					symBaseStretched, symBaseTelex, symBaseVNI, symBaseSingleChar,
				) {
					return
				}
			} else if symBaseSingleChar && hasSingleObfCharRunInTokens(symStr) {
				if !emitSingleCharRunFollowup(symAcc, symStr, symHashes, symSpans, symCommas, symClauses, symLeetMask, true, 'i', symHasSlowTu) {
					return
				}
			}
		}
		if views.HasObfuscationSep {
			if !emitComposedFollowups(plainAcc, plainStr, plainHashes, nil, plainCommas, plainClauses, nil, false, 'i', plainHasSlowTu, true, plainHasTelex, plainHasVNI, true) {
				return
			}
		}
		if runLeet && (hasOneInMixed || (hasStandaloneOne && symBaseSingleChar && hasSingleObfCharRunInTokens(symStr))) {
			leetL := decodeMixedLeetTokens(ws, symAcc, symStr, symHashes, symLeetMask, 'l', needAccented)
			if leetL.changed {
				if !emitCandidate(leetL.accented, leetL.stripped, leetL.hashes, symSpans, symCommas, symClauses, leetL.leetMask, symHasSlowTu) {
					return
				}
				if !emitComposedFollowups(
					leetL.accented, leetL.stripped, leetL.hashes, symSpans, symCommas, symClauses, leetL.leetMask,
					true, 'l', symHasSlowTu,
					symBaseStretched || leetL.changedStretched,
					symBaseTelex || leetL.changedTelex,
					symBaseVNI || leetL.changedVNI,
					symBaseSingleChar,
				) {
					return
				}
			} else if hasStandaloneOne && symBaseSingleChar && hasSingleObfCharRunInTokens(symStr) {
				if !emitSingleCharRunFollowup(symAcc, symStr, symHashes, symSpans, symCommas, symClauses, symLeetMask, true, 'l', symHasSlowTu) {
					return
				}
			}
		}
	}

	if views.HasStretched {
		ensureAccented()
		if !emitSquashedVariants(views.Accented, views.Stripped, ws.strHashes, ws.tokSpans, views.CommaBreaks, nil, nil, views.HasSlowTuRun, views.HasTelexCandidate, views.HasVNICandidate) {
			return
		}
	}

	if views.HasSingleCharRun {
		ensureAccented()
		var srcClauses []int
		if trackClauseBreaks {
			srcClauses = collectClauseBreaksFromSpans(ws, raw, ws.tokSpans, views.Stripped)
		}
		joined := collapseSingleObfCharRuns(ws, views.Accented, views.Stripped, ws.strHashes, views.CommaBreaks, srcClauses, nil, false, 'i')
		joinedAcc := joined.accented
		if !needAccented {
			joinedAcc = nil
		}
		if !emitCandidate(joinedAcc, joined.stripped, joined.hashes, nil, joined.commaBreaks, joined.clauseBreaks, nil, views.HasSlowTuRun || joined.hasSlowTu) {
			return
		}
		if hasStretchedToken(joined.stripped) || (needAccented && !slicesSameHeader(joinedAcc, joined.stripped) && hasStretchedToken(joinedAcc)) {
			if !emitSquashedPair(joinedAcc, joined.stripped, joined.hashes, nil, joined.commaBreaks, joined.clauseBreaks, nil, views.HasSlowTuRun || joined.hasSlowTu) {
				return
			}
		}
		if views.HasLeetCandidate || hasLeetCandidateInTokens(joined.stripped) {
			leetJoinedI := collapseSingleObfCharRuns(ws, views.Accented, views.Stripped, ws.strHashes, views.CommaBreaks, srcClauses, nil, true, 'i')
			leetJoinedAccI := leetJoinedI.accented
			if !needAccented {
				leetJoinedAccI = nil
			}
			if !emitCandidate(leetJoinedAccI, leetJoinedI.stripped, leetJoinedI.hashes, nil, leetJoinedI.commaBreaks, leetJoinedI.clauseBreaks, leetJoinedI.leetMask, views.HasSlowTuRun || leetJoinedI.hasSlowTu) {
				return
			}
			if hasStretchedToken(leetJoinedI.stripped) || (needAccented && !slicesSameHeader(leetJoinedAccI, leetJoinedI.stripped) && hasStretchedToken(leetJoinedAccI)) {
				if !emitSquashedPair(leetJoinedAccI, leetJoinedI.stripped, leetJoinedI.hashes, nil, leetJoinedI.commaBreaks, leetJoinedI.clauseBreaks, leetJoinedI.leetMask, views.HasSlowTuRun || leetJoinedI.hasSlowTu) {
					return
				}
			}
			if hasMixedOneToken(joined.stripped) {
				leetJoinedL := collapseSingleObfCharRuns(ws, views.Accented, views.Stripped, ws.strHashes, views.CommaBreaks, srcClauses, nil, true, 'l')
				leetJoinedAccL := leetJoinedL.accented
				if !needAccented {
					leetJoinedAccL = nil
				}
				if !emitCandidate(leetJoinedAccL, leetJoinedL.stripped, leetJoinedL.hashes, nil, leetJoinedL.commaBreaks, leetJoinedL.clauseBreaks, leetJoinedL.leetMask, views.HasSlowTuRun || leetJoinedL.hasSlowTu) {
					return
				}
				if hasStretchedToken(leetJoinedL.stripped) || (needAccented && !slicesSameHeader(leetJoinedAccL, leetJoinedL.stripped) && hasStretchedToken(leetJoinedAccL)) {
					if !emitSquashedPair(leetJoinedAccL, leetJoinedL.stripped, leetJoinedL.hashes, nil, leetJoinedL.commaBreaks, leetJoinedL.clauseBreaks, leetJoinedL.leetMask, views.HasSlowTuRun || leetJoinedL.hasSlowTu) {
						return
					}
				}
			}
		}
	}

	if views.HasTelexCandidate {
		ensureAccented()
		if telexAcc, telexStr, telexHashes, ok, telexSlow := decodeTelexTokens(ws, views.Accented, views.Stripped, ws.strHashes, needAccented); ok {
			if !emitCandidate(telexAcc, telexStr, telexHashes, ws.tokSpans, views.CommaBreaks, nil, nil, views.HasSlowTuRun || telexSlow) {
				return
			}
		}
	}

	if views.HasVNICandidate {
		ensureAccented()
		emitVNICandidate(views.Accented, views.Stripped, ws.strHashes, ws.tokSpans, views.CommaBreaks, nil, views.HasSlowTuRun)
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
