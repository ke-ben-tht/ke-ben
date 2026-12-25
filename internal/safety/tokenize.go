package safety

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func tokenizeIntoWorkspace(ws *scanWorkspace, raw string, needAccented bool) TokenViews {
	views, _ := tokenizeCore(ws, raw, needAccented, false, false)
	return views
}

func tokenizeAndNormalizeIntoWorkspace(ws *scanWorkspace, raw string, needAccented, keepSentenceBreaks bool) (TokenViews, string) {
	if !needAccented && len(raw) <= tokSpanOffsetMax {
		return tokenizeLazyCore(ws, raw, keepSentenceBreaks, false)
	}
	return tokenizeCore(ws, raw, needAccented, keepSentenceBreaks, false)
}

const (
	tokFlagLetter uint8 = 1 << iota
	tokFlagDigit
	tokFlagZero
	tokFlagLeetDigit
	_
	tokFlagNeedsAccDecode
	tokFlagNonASCII
	tokFlagCombining
)

const (
	tokSpanEndShift       = 30
	tokSpanOffsetMax      = (1 << 30) - 1
	tokFlagSpanMask       = tokFlagNeedsAccDecode | tokFlagNonASCII | tokFlagCombining
	tokSpanSpaceAfter     = uint64(1) << 60
	tokSpanNeedsAccDecode = uint64(tokFlagNeedsAccDecode) << 56
	tokSpanNonASCII       = uint64(tokFlagNonASCII) << 56
	tokSpanCombining      = uint64(tokFlagCombining) << 56
	teencodeFirstCharMask = uint32(1<<('b'-'a') | 1<<('d'-'a') | 1<<('h'-'a') | 1<<('k'-'a') | 1<<('m'-'a'))
)

var (
	teencodeHashKhong = hashAutomatonToken("khong")
	teencodeHashDuoc  = hashAutomatonToken("duoc")
	teencodeHashMinh  = hashAutomatonToken("minh")
	teencodeHashDang  = hashAutomatonToken("dang")
	teencodeHashBiet  = hashAutomatonToken("biet")
	teencodeHashMuon  = hashAutomatonToken("muon")
	teencodeKeyKhong  = packTokenKey64("khong")
	teencodeKeyDuoc   = packTokenKey64("duoc")
	teencodeKeyMinh   = packTokenKey64("minh")
	teencodeKeyDang   = packTokenKey64("dang")
	teencodeKeyBiet   = packTokenKey64("biet")
	teencodeKeyMuon   = packTokenKey64("muon")
)

func packTokenSpan(start, end int, flags uint8) uint64 {
	return (uint64(start) & tokSpanOffsetMax) | ((uint64(end) & tokSpanOffsetMax) << tokSpanEndShift) | (uint64(flags&tokFlagSpanMask) << 56)
}

func isVietnameseHornU(r rune) bool {
	switch r {
	case 'ư', 'ừ', 'ứ', 'ử', 'ữ', 'ự', 'Ư', 'Ừ', 'Ứ', 'Ử', 'Ữ', 'Ự':
		return true
	default:
		return false
	}
}

func isTrimmableTrailingRunePair(prev, curr rune) bool {
	if prev == curr {
		return true
	}
	return curr >= 'a' && curr <= 'z' && prev >= utf8.RuneSelf && !isVietnameseHornU(prev)
}

func hasIdenticalLastTwoRunesInString(s string) bool {
	lastRune, lastSize := utf8.DecodeLastRuneInString(s)
	if lastSize == 0 || lastSize >= len(s) {
		return false
	}
	prevRune, _ := utf8.DecodeLastRuneInString(s[:len(s)-lastSize])
	return isTrimmableTrailingRunePair(prevRune, lastRune)
}

func hasIdenticalLastTwoRunes(raw string, span uint64) bool {
	var decBuf [128]byte
	return hasIdenticalLastTwoRunesInString(decodeAccentedTokenFromSpan(raw, span, &decBuf))
}

func tokenSpanStart(span uint64) int {
	return int(span & tokSpanOffsetMax)
}

func tokenSpanEnd(span uint64) int {
	return int((span >> tokSpanEndShift) & tokSpanOffsetMax)
}

func decodeAccentedTokenBytes(segment string, dst []byte) []byte {
	var combMask uint8
	for bytePos := 0; bytePos < len(segment); {
		ch := segment[bytePos]
		if ch < utf8.RuneSelf {
			combMask = 0
			lower := ch | 0x20
			if lower >= 'a' && lower <= 'z' {
				dst = append(dst, lower)
			} else if ch >= '0' && ch <= '9' {
				dst = append(dst, ch)
			}
			bytePos++
			continue
		}
		if entry, size := lookupVietnameseUTF8Entry(segment, bytePos); size > 0 {
			combMask = 0
			bytePos += size
			if entry.utf8Len == 2 {
				dst = append(dst, entry.utf8Bytes[0], entry.utf8Bytes[1])
			} else {
				dst = append(dst, entry.utf8Bytes[0], entry.utf8Bytes[1], entry.utf8Bytes[2])
			}
			continue
		}
		currRune, size := utf8.DecodeRuneInString(segment[bytePos:])
		bytePos += size
		if entry, ok := lookupVietnameseEntry(currRune); ok {
			combMask = 0
			if entry.utf8Len == 2 {
				dst = append(dst, entry.utf8Bytes[0], entry.utf8Bytes[1])
			} else {
				dst = append(dst, entry.utf8Bytes[0], entry.utf8Bytes[1], entry.utf8Bytes[2])
			}
			continue
		}
		if isIgnoredInvisibleRune(currRune) {
			continue
		}
		folded := foldConfusableRune(currRune)
		if folded >= utf8.RuneSelf && unicode.Is(unicode.Latin, folded) {
			if base, ok := stripLatinDiacriticRune(folded); ok {
				folded = base
			}
		}
		if folded < utf8.RuneSelf {
			combMask = 0
			if folded >= 'A' && folded <= 'Z' {
				dst = append(dst, byte(folded+('a'-'A')))
			} else if (folded >= 'a' && folded <= 'z') || (folded >= '0' && folded <= '9') {
				dst = append(dst, byte(folded))
			}
			continue
		}
		if unicode.Is(unicode.Mn, folded) {
			if bit := vietnameseCombiningMarkBit(folded); bit != 0 && combMask&bit == 0 {
				combMask |= bit
				dst = utf8.AppendRune(dst, folded)
			}
			continue
		}
		combMask = 0
		strRune := StripVietnameseRune(folded)
		if unicode.IsLetter(strRune) || unicode.IsDigit(strRune) {
			dst = utf8.AppendRune(dst, unicode.ToLower(folded))
		}
	}
	return dst
}

func decodeAccentedTokenFromSpan(raw string, span uint64, buf *[128]byte) string {
	segment := raw[tokenSpanStart(span):tokenSpanEnd(span)]
	if span&tokSpanNeedsAccDecode == 0 {
		return segment
	}
	if span&tokSpanCombining != 0 {
		decoded := decodeAccentedTokenBytes(segment, buf[:0:64])
		composed := composeVietnameseNFCBytes(unsafeBytesToString(decoded), buf[64:64:128])
		return unsafeBytesToString(composed)
	}
	decoded := decodeAccentedTokenBytes(segment, buf[:0:128])
	return unsafeBytesToString(decoded)
}

type accentedView struct {
	tokens        []string
	stripped      []string
	raw           string
	spans         []uint64
	clauseBreaks  []int
	checkAccented bool
}

func makeEagerAccentedView(accented, stripped []string, checkAccented bool) accentedView {
	return accentedView{
		tokens:        accented,
		stripped:      stripped,
		checkAccented: checkAccented,
	}
}

func makeEagerAccentedViewWithContext(accented, stripped []string, raw string, spans []uint64, clauseBreaks []int, checkAccented bool) accentedView {
	return accentedView{
		tokens:        accented,
		stripped:      stripped,
		raw:           raw,
		spans:         spans,
		clauseBreaks:  clauseBreaks,
		checkAccented: checkAccented,
	}
}

func makeLazyAccentedView(ws *scanWorkspace, raw string, views *TokenViews) accentedView {
	return accentedView{
		tokens:        views.Accented,
		stripped:      views.Stripped,
		raw:           raw,
		spans:         ws.tokSpans,
		checkAccented: views.HasNonASCII,
	}
}

func (view accentedView) len() int {
	if view.tokens != nil {
		return len(view.tokens)
	}
	return len(view.spans)
}

func (view accentedView) hasDiacriticsAtSlow(pos int) bool {
	if view.tokens != nil {
		return pos < len(view.tokens) && hasDiacritics(view.tokens[pos])
	}
	var decBuf [128]byte
	return hasDiacritics(decodeAccentedTokenFromSpan(view.raw, view.spans[pos], &decBuf))
}

func (view accentedView) hasDiacriticsAt(pos int) bool {
	if !view.checkAccented {
		return false
	}
	if view.tokens == nil {
		if uint(pos) >= uint(len(view.spans)) {
			return false
		}
		span := view.spans[pos]
		if span&tokSpanNonASCII == 0 {
			return false
		}
		if span&tokSpanCombining == 0 {
			return true
		}
	}
	return view.hasDiacriticsAtSlow(pos)
}

func (view accentedView) tokenAt(pos int, buf *[128]byte) string {
	if view.tokens != nil {
		if pos < len(view.tokens) {
			return view.tokens[pos]
		}
		return ""
	}
	if pos >= len(view.spans) {
		return ""
	}
	span := view.spans[pos]
	if span&tokSpanNonASCII == 0 {
		if pos < len(view.stripped) {
			return view.stripped[pos]
		}
		return ""
	}
	if span&tokSpanNeedsAccDecode == 0 {
		return view.raw[tokenSpanStart(span):tokenSpanEnd(span)]
	}
	return decodeAccentedTokenFromSpan(view.raw, span, buf)
}

func materializeLazyAccented(ws *scanWorkspace, raw string, views *TokenViews) {
	if views.Accented != nil {
		return
	}
	if !views.HasNonASCII {
		views.Accented = views.Stripped
		return
	}
	if len(ws.accentedTokens) > ws.dirtyAccToks {
		ws.dirtyAccToks = len(ws.accentedTokens)
	}
	ws.accentedTokens = ws.accentedTokens[:0]
	accentedBuf := ws.accentedBuf[:0]
	if cap(accentedBuf) < len(raw) {
		accentedBuf = make([]byte, 0, len(raw))
	}
	var nfcStack [64]byte
	for idx, strTok := range views.Stripped {
		span := ws.tokSpans[idx]
		if span&tokSpanNonASCII == 0 {
			ws.accentedTokens = append(ws.accentedTokens, strTok)
			continue
		}
		if span&tokSpanNeedsAccDecode == 0 {
			ws.accentedTokens = append(ws.accentedTokens, raw[tokenSpanStart(span):tokenSpanEnd(span)])
			continue
		}
		accStart := len(accentedBuf)
		segment := raw[tokenSpanStart(span):tokenSpanEnd(span)]
		accentedBuf = decodeAccentedTokenBytes(segment, accentedBuf)
		if span&tokSpanCombining != 0 {
			composed := composeVietnameseNFCBytes(unsafeBytesToString(accentedBuf[accStart:]), nfcStack[:0])
			accentedBuf = append(accentedBuf[:accStart], composed...)
		}
		ws.accentedTokens = append(ws.accentedTokens, unsafeBytesToString(accentedBuf[accStart:]))
	}
	ws.accentedBuf = accentedBuf
	views.Accented = ws.accentedTokens
}

func recordWorkspaceCommaBreakAt(ws *scanWorkspace, tokCount int) {
	if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
		ws.commaBreaks = append(ws.commaBreaks, tokCount)
	}
}

func recordWorkspaceCommaBreak(ws *scanWorkspace) {
	recordWorkspaceCommaBreakAt(ws, len(ws.strippedTokens))
}

func recordWorkspaceSentenceBreakAt(ws *scanWorkspace, tokCount int) {
	if tokCount == 0 {
		return
	}
	if n := len(ws.sentenceBreaks); n == 0 || ws.sentenceBreaks[n-1] != tokCount {
		ws.sentenceBreaks = append(ws.sentenceBreaks, tokCount)
	}
}

func recordWorkspaceSentenceBreak(ws *scanWorkspace) {
	recordWorkspaceSentenceBreakAt(ws, len(ws.strippedTokens))
}

func emitFullToken(
	ws *scanWorkspace,
	views *TokenViews,
	raw string,
	accentedBuf []byte,
	tokAccStart int,
	accMaterialized bool,
	span uint64,
	strTok string,
	tokHash uint32,
	tokFlags uint8,
	tokLetterBits uint32,
	telexHit uint32,
	prevBit uint32,
	tokenRuneCount int,
	tokenFirstRune rune,
	singleObfRun, singleObfLetters int,
	prevWasSlowTu bool,
	gapOnlyWhitespace bool,
) (int, int, bool) {
	var accTok string
	if accMaterialized {
		accTok = unsafeBytesToString(accentedBuf[tokAccStart:])
		if tokFlags&tokFlagCombining != 0 {
			ws.usedCold = true
			accTok = composeVietnameseNFCInto(ws, accTok)
		}
		if tokFlags&tokFlagNonASCII != 0 && len(accTok) >= 4 && len(accTok) <= 6 && accTok[0] == 't' && isAccentedSlowTu(accTok) {
			if prevWasSlowTu {
				views.HasSlowTuRun = true
			}
			prevWasSlowTu = true
		} else {
			prevWasSlowTu = false
		}
	} else if tokFlags&tokFlagNonASCII != 0 && len(strTok) == 2 && strTok[0] == 't' && strTok[1] == 'u' {
		var decBuf [128]byte
		if isAccentedSlowTu(decodeAccentedTokenFromSpan(raw, span, &decBuf)) {
			if prevWasSlowTu {
				views.HasSlowTuRun = true
			}
			prevWasSlowTu = true
		} else {
			prevWasSlowTu = false
		}
	} else {
		prevWasSlowTu = false
	}

	origStrTok := strTok
	if len(strTok) >= 2 && len(strTok) <= 4 && uint32(strTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(strTok[0]-'a'))) != 0 {
		strTok, tokHash = canonicalizeTeencodeTokenWithHash(raw, span, accTok, strTok, tokHash, accMaterialized, !accMaterialized)
	}
	if accMaterialized {
		if tokFlags&tokFlagNonASCII == 0 {
			ws.accentedTokens = append(ws.accentedTokens, strTok)
		} else {
			ws.accentedTokens = append(ws.accentedTokens, accTok)
		}
	}
	tokIdx := len(ws.strippedTokens)
	if (len(strTok) <= 2 && isAllASCIILower(strTok)) || origStrTok == "kh" {
		views.hasShortPiece = true
		if tokIdx < 64 {
			views.shortPieceMask |= uint64(1) << uint(tokIdx)
		}
	}
	if len(strTok) == 1 {
		views.hasSingleCharToken = true
		if strTok[0] >= 'a' && strTok[0] <= 'z' {
			views.hasSingleCharLetter = true
		}
	} else if len(strTok) >= 5 {
		if tokIdx < 64 {
			views.longTokenMask |= uint64(1) << uint(tokIdx)
		} else {
			views.hasLongTokenOverflow = true
		}
	}
	if gapOnlyWhitespace && len(ws.tokSpans) > 0 {
		ws.tokSpans[len(ws.tokSpans)-1] |= tokSpanSpaceAfter
	}
	ws.strippedTokens = append(ws.strippedTokens, strTok)
	ws.strHashes = append(ws.strHashes, tokHash)
	ws.tokSpans = append(ws.tokSpans, span)

	if tokFlags&(tokFlagLetter|tokFlagDigit) == (tokFlagLetter | tokFlagDigit) {
		views.hasMixedAlnum = true
		if len(strTok) >= 2 {
			if strTok[0] >= '0' && strTok[0] <= '9' {
				views.hasLeadingDigitAlnum = true
			}
			if strTok[len(strTok)-1] >= '0' && strTok[len(strTok)-1] <= '9' {
				views.hasTrailingDigitAlnum = true
			}
		}
		if tokFlags&tokFlagLeetDigit != 0 {
			views.HasLeetCandidate = true
		}
		if !views.HasVNICandidate && tokFlags&tokFlagZero == 0 && tokLetterBits&asciiVowelMask != 0 &&
			tokenRuneCount >= 2 && tokenRuneCount <= 10 &&
			tokenFirstRune >= 'a' && tokenFirstRune <= 'z' && isValidVietnameseInitial(tokenFirstRune) {
			views.HasVNICandidate = true
		}
	} else if !views.HasTelexCandidate && tokFlags&tokFlagDigit == 0 && tokLetterBits&asciiVowelMask != 0 &&
		tokenRuneCount >= 2 && tokenRuneCount <= 10 &&
		isValidVietnameseInitial(tokenFirstRune) {
		if tokFlags&tokFlagNonASCII == 0 {
			if (telexHit != 0 || (prevBit&telexEndingMask) != 0) && isPossibleTelexToken(strTok) {
				views.HasTelexCandidate = true
			}
		} else if telexHit != 0 || (tokLetterBits&telexExplicitKeyMask) != 0 || (prevBit&telexToneEndingMask) != 0 {
			views.HasTelexCandidate = true
		}
	}

	if tokenRuneCount == 1 && tokFlags&(tokFlagLetter|tokFlagDigit) != 0 {
		singleObfRun++
		if tokFlags&tokFlagLetter != 0 {
			singleObfLetters++
		}
		if singleObfRun >= 4 && singleObfLetters >= 2 {
			views.HasSingleCharRun = true
		}
	} else {
		singleObfRun = 0
		singleObfLetters = 0
	}
	return singleObfRun, singleObfLetters, prevWasSlowTu
}

func emitSimpleToken(
	ws *scanWorkspace,
	views *TokenViews,
	raw string,
	accentedBuf, strippedBuf []byte,
	tokAccStart, tokStrStart, tokRawStart, tokRawEnd int,
	accMaterialized bool,
	tokFlags uint8,
	tokLetterBits, telexHit, prevBit uint32,
	repeatRun int,
	sameLastTwo bool,
	tokenRuneCount int,
	tokenFirstRune rune,
	singleObfRun, singleObfLetters int,
	prevWasSlowTu bool,
	gapOnlyWhitespace bool,
) (int, int, bool) {
	strTok := unsafeBytesToString(strippedBuf[tokStrStart:])
	finalHash := hashAutomatonToken(strTok)
	span := packTokenSpan(tokRawStart, tokRawEnd, tokFlags)
	if len(strTok) >= 3 && (repeatRun >= 3 || (repeatRun == 2 && sameLastTwo)) {
		views.hasTrailingRepeat = true
	}
	if !accMaterialized &&
		tokFlags&tokFlagDigit == 0 &&
		tokenRuneCount > 1 &&
		!(tokFlags&tokFlagNonASCII != 0 && len(strTok) == 2 && strTok[0] == 't' && strTok[1] == 'u') &&
		(views.HasTelexCandidate ||
			(tokFlags&tokFlagNonASCII == 0 && telexHit == 0 && (prevBit&telexEndingMask) == 0) ||
			(tokFlags&tokFlagNonASCII != 0 && telexHit == 0 && (tokLetterBits&telexExplicitKeyMask) == 0 && (prevBit&telexToneEndingMask) == 0)) {
		origStrTok := strTok
		if len(strTok) >= 2 && len(strTok) <= 4 && uint32(strTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(strTok[0]-'a'))) != 0 {
			strTok, finalHash = canonicalizeTeencodeTokenWithHash(raw, span, "", strTok, finalHash, false, true)
		}
		tokIdx := len(ws.strippedTokens)
		if (len(strTok) <= 2 && isAllASCIILower(strTok)) || origStrTok == "kh" {
			views.hasShortPiece = true
			if tokIdx < 64 {
				views.shortPieceMask |= uint64(1) << uint(tokIdx)
			}
		}
		if len(strTok) == 1 {
			views.hasSingleCharToken = true
		} else if len(strTok) >= 5 {
			if tokIdx < 64 {
				views.longTokenMask |= uint64(1) << uint(tokIdx)
			} else {
				views.hasLongTokenOverflow = true
			}
		}
		if gapOnlyWhitespace && len(ws.tokSpans) > 0 {
			ws.tokSpans[len(ws.tokSpans)-1] |= tokSpanSpaceAfter
		}
		ws.strippedTokens = append(ws.strippedTokens, strTok)
		ws.strHashes = append(ws.strHashes, finalHash)
		ws.tokSpans = append(ws.tokSpans, span)
		return 0, 0, false
	}
	return emitFullToken(
		ws, views, raw, accentedBuf, tokAccStart, accMaterialized, span,
		strTok, finalHash, tokFlags, tokLetterBits, telexHit, prevBit,
		tokenRuneCount, tokenFirstRune, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
	)
}

func materializeAccentedBuffer(ws *scanWorkspace, accentedBuf, strippedBuf []byte, tokStrStart, rawLen int) []byte {
	if cap(accentedBuf) < rawLen {
		accentedBuf = make([]byte, 0, rawLen)
	}
	accentedBuf = append(accentedBuf[:0], strippedBuf[tokStrStart:]...)
	ws.accentedTokens = append(ws.accentedTokens[:0], ws.strippedTokens...)
	return accentedBuf
}

func tokenizeCore(ws *scanWorkspace, raw string, needAccented, keepSentenceBreaks, alreadyNormalized bool) (TokenViews, string) {
	if !needAccented && len(raw) <= tokSpanOffsetMax {
		return tokenizeLazyCore(ws, raw, keepSentenceBreaks, alreadyNormalized)
	}
	if len(raw) > tokSpanOffsetMax {
		needAccented = true
	}
	if len(ws.accentedTokens) > ws.dirtyAccToks {
		ws.dirtyAccToks = len(ws.accentedTokens)
	}
	if len(ws.strippedTokens) > ws.dirtyStrToks {
		ws.dirtyStrToks = len(ws.strippedTokens)
	}
	ws.accentedTokens = ws.accentedTokens[:0]
	ws.strippedTokens = ws.strippedTokens[:0]
	ws.strHashes = ws.strHashes[:0]
	ws.strKeys = ws.strKeys[:0]
	ws.tokSpans = ws.tokSpans[:0]
	ws.candidateIndices = ws.candidateIndices[:0]
	ws.candidateFlags = ws.candidateFlags[:0]
	ws.commaBreaks = ws.commaBreaks[:0]
	ws.sentenceBreaks = ws.sentenceBreaks[:0]

	strippedBuf := ws.strippedBuf[:0]
	if cap(strippedBuf) < len(raw) {
		strippedBuf = make([]byte, 0, len(raw))
	}
	accentedBuf := ws.accentedBuf[:0]

	if raw == "" {
		ws.normalizedRaw = ""
		ws.accentedBuf = accentedBuf
		ws.strippedBuf = strippedBuf
		return TokenViews{
			Accented:       ws.strippedTokens,
			Stripped:       ws.strippedTokens,
			CommaBreaks:    ws.commaBreaks,
			SentenceBreaks: ws.sentenceBreaks,
		}, raw
	}

	var views TokenViews
	lastSpace := true
	gapOnlyWhitespace := false
	tokStrStart := 0
	tokAccStart := 0
	tokRawStart := 0
	accMaterialized := false
	hasNonASCII := false
	hasObfSep := false
	hasStretched := false
	hasDoubleLetter := false
	hasLeetCandidate := false
	hasInlineLeetSym := false
	hasCensorMask := false
	prevWasSlowTu := false

	prevClass := charClassSpace
	prevStrippedRune := rune(0)
	prevAccRune := rune(0)
	var combMask uint8
	repeatRun := 0
	sameLastTwo := false
	tokenRuneCount := 0
	tokenFirstRune := rune(0)
	var tokFlags uint8
	var tokLetterBits uint32
	var telexHit uint32
	var prevBit uint32
	singleObfRun := 0
	singleObfLetters := 0

	for bytePos := 0; bytePos < len(raw); {
		b := raw[bytePos]
		if b < utf8.RuneSelf {
			lower := b | 0x20
			if lower >= 'a' && lower <= 'z' {
				if prevClass >= charClassObfSep {
					if prevClass == charClassObfSep {
						hasObfSep = true
					} else if prevClass == charClassDigitObfSep {
						hasObfSep = true
						hasLeetCandidate = true
					} else {
						hasLeetCandidate = true
						hasInlineLeetSym = true
					}
				}
				if b < 'a' {
					tokFlags |= tokFlagNeedsAccDecode
				}
				if accMaterialized {
					accentedBuf = append(accentedBuf, lower)
				}
				strippedBuf = append(strippedBuf, lower)
				lastSpace = false
				prevClass = charClassLetter
				if tokenRuneCount == 0 {
					tokenFirstRune = rune(lower)
					tokRawStart = bytePos
				}
				tokenRuneCount++
				idx := lower - 'a'
				curBit := uint32(1) << idx
				tokFlags |= tokFlagLetter
				if !views.HasTelexCandidate {
					telexHit |= (telexPrevMaskByCurr[idx] & prevBit) | (tokLetterBits & curBit & circumflexLettersMask)
				}
				tokLetterBits |= curBit
				prevBit = curBit
				combMask = 0
				if rune(lower) == prevStrippedRune {
					repeatRun++
					sameLastTwo = isTrimmableTrailingRunePair(prevAccRune, rune(lower))
					isHornUPair := lower == 'u' && isVietnameseHornU(prevAccRune)
					if !isHornUPair {
						hasDoubleLetter = true
						if repeatRun >= 3 || (repeatRun >= 2 && prevAccRune >= utf8.RuneSelf) {
							hasStretched = true
						}
					}
				} else {
					prevStrippedRune = rune(lower)
					repeatRun = 1
					sameLastTwo = false
				}
				prevAccRune = rune(lower)
				bytePos++
				continue
			}
			if b == ' ' {
				combMask = 0
				if !lastSpace {
					singleObfRun, singleObfLetters, prevWasSlowTu = emitSimpleToken(
						ws, &views, raw, accentedBuf, strippedBuf, tokAccStart, tokStrStart, tokRawStart, bytePos, accMaterialized,
						tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
						singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
					)
					tokStrStart = len(strippedBuf)
					tokAccStart = len(accentedBuf)
					tokFlags = 0
					tokLetterBits = 0
					telexHit = 0
					prevBit = 0
					prevStrippedRune = 0
					prevAccRune = 0
					repeatRun = 0
					sameLastTwo = false
					tokenRuneCount = 0
					tokenFirstRune = 0
					lastSpace = true
					gapOnlyWhitespace = true
				}
				prevClass = charClassSpace
				bytePos++
				continue
			}
			if b >= '0' && b <= '9' {
				views.hasNonLowerInStripped = true
				if accMaterialized {
					accentedBuf = append(accentedBuf, b)
				}
				strippedBuf = append(strippedBuf, b)
				lastSpace = false
				r := rune(b)
				if isLeetDigit(r) {
					if prevClass == charClassObfSep {
						hasObfSep = true
						hasLeetCandidate = true
					} else if prevClass == charClassLeetSym {
						hasLeetCandidate = true
						hasInlineLeetSym = true
					}
					prevClass = charClassLeetDigit
					tokFlags |= tokFlagLeetDigit
				} else {
					prevClass = charClassDigit
				}
				if tokenRuneCount == 0 {
					tokenFirstRune = r
					tokRawStart = bytePos
				}
				tokenRuneCount++
				tokFlags |= tokFlagDigit
				if b == '0' {
					tokFlags |= tokFlagZero
				}
				prevBit = 0
				prevStrippedRune = 0
				prevAccRune = 0
				combMask = 0
				repeatRun = 0
				sameLastTwo = false
				bytePos++
				continue
			}

			combMask = 0
			curPos := bytePos
			bytePos++
			r := rune(b)
			if b == '/' {
				if !views.hasTripleSlash && curPos+2 < len(raw) && raw[curPos+1] == '/' && raw[curPos+2] == '/' {
					views.hasTripleSlash = true
				}
			} else if (b == '*' || b == '?' || b == '@' || b == '$' || b == '!') &&
				!views.hasSpacedSymbol && isShortSpacedSymbolField(raw, curPos) {
				views.hasSpacedSymbol = true
			}
			isWS := b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
			if !lastSpace {
				singleObfRun, singleObfLetters, prevWasSlowTu = emitSimpleToken(
					ws, &views, raw, accentedBuf, strippedBuf, tokAccStart, tokStrStart, tokRawStart, curPos, accMaterialized,
					tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
					singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
				)
				tokStrStart = len(strippedBuf)
				tokAccStart = len(accentedBuf)
				tokFlags = 0
				tokLetterBits = 0
				telexHit = 0
				prevBit = 0
				prevStrippedRune = 0
				prevAccRune = 0
				repeatRun = 0
				sameLastTwo = false
				tokenRuneCount = 0
				tokenFirstRune = 0
				lastSpace = true
				gapOnlyWhitespace = isWS
			} else if !isWS {
				gapOnlyWhitespace = false
			}
			if b == '*' || b == '?' {
				if isCensorMaskRuneAt(raw, curPos, r, prevClass) {
					hasCensorMask = true
				}
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if b == ',' {
					recordWorkspaceCommaBreak(ws)
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					recordWorkspaceSentenceBreak(ws)
					prevWasSlowTu = false
				}
			}
			if (b == '@' || b == '$' || b == '!') && isActiveInlineLeetSymbol(raw, curPos, r) {
				if prevClass == charClassLetter || prevClass == charClassLeetDigit || singleObfRun >= 1 {
					hasLeetCandidate = true
					hasInlineLeetSym = true
				}
				prevClass = charClassLeetSym
			} else if isIntraWordObfuscationSep(r) || flankedSep {
				if prevClass == charClassLetter {
					prevClass = charClassObfSep
				} else if prevClass == charClassLeetDigit {
					prevClass = charClassDigitObfSep
				}
			} else {
				prevClass = charClassSpace
			}
			continue
		}

		curPos := bytePos
		var r rune
		if b >= 0xC3 && b <= 0xC6 && bytePos+1 < len(raw) {
			b1 := raw[bytePos+1]
			if b1&0xC0 == 0x80 {
				r = rune(b&0x1F)<<6 | rune(b1&0x3F)
				bytePos += 2
			} else {
				var size int
				r, size = utf8.DecodeRuneInString(raw[bytePos:])
				bytePos += size
			}
		} else if b == 0xE1 && bytePos+2 < len(raw) {
			b1 := raw[bytePos+1]
			b2 := raw[bytePos+2]
			if (b1 == 0xBA || b1 == 0xBB) && b2&0xC0 == 0x80 {
				r = rune(0x1000) | rune(b1&0x3F)<<6 | rune(b2&0x3F)
				bytePos += 3
			} else {
				var size int
				r, size = utf8.DecodeRuneInString(raw[bytePos:])
				bytePos += size
			}
		} else {
			var size int
			r, size = utf8.DecodeRuneInString(raw[bytePos:])
			bytePos += size
		}

		if entry, ok := lookupVietnameseEntry(r); ok {
			hasNonASCII = true
			tokFlags |= tokFlagNonASCII | tokFlagLetter
			if r != entry.lower {
				tokFlags |= tokFlagNeedsAccDecode
			}
			if prevClass >= charClassObfSep {
				if prevClass == charClassObfSep {
					hasObfSep = true
				} else if prevClass == charClassDigitObfSep {
					hasObfSep = true
					hasLeetCandidate = true
				} else {
					hasLeetCandidate = true
					hasInlineLeetSym = true
				}
			}
			prevClass = charClassLetter
			curBit := uint32(1) << (entry.stripped - 'a')
			if !views.HasTelexCandidate {
				telexHit |= (tokLetterBits & curBit & circumflexLettersMask) | (prevBit & curBit & (1 << ('d' - 'a')))
			}
			tokLetterBits |= curBit
			prevBit = curBit
			combMask = 0
			strRune := rune(entry.stripped)
			if strRune == prevStrippedRune {
				repeatRun++
				sameLastTwo = entry.lower == prevAccRune
				hasDoubleLetter = true
				if repeatRun >= 2 {
					hasStretched = true
				}
			} else {
				prevStrippedRune = strRune
				repeatRun = 1
				sameLastTwo = false
			}
			prevAccRune = entry.lower
			if needAccented {
				if !accMaterialized {
					accentedBuf = materializeAccentedBuffer(ws, accentedBuf, strippedBuf, tokStrStart, len(raw))
					tokAccStart = 0
					accMaterialized = true
				}
				if entry.utf8Len == 2 {
					accentedBuf = append(accentedBuf, entry.utf8Bytes[0], entry.utf8Bytes[1])
				} else {
					accentedBuf = append(accentedBuf, entry.utf8Bytes[0], entry.utf8Bytes[1], entry.utf8Bytes[2])
				}
			}
			if tokenRuneCount == 0 {
				tokenFirstRune = strRune
				tokRawStart = curPos
			}
			strippedBuf = append(strippedBuf, entry.stripped)
			lastSpace = false
			tokenRuneCount++
			continue
		}

		if !alreadyNormalized && !isKnownNFKCNormalNonVNRune(r) {
			if !isNFKCNormalFromOffset(raw, curPos) {
				ws.accentedBuf = accentedBuf[:0]
				ws.strippedBuf = strippedBuf[:0]
				return tokenizeCore(ws, norm.NFKC.String(raw), needAccented, keepSentenceBreaks, true)
			}
			alreadyNormalized = true
		}

		if isIgnoredInvisibleRune(r) {
			if !lastSpace {
				tokFlags |= tokFlagNeedsAccDecode
			}
			continue
		}
		origRune := r
		folded := foldConfusableRune(r)
		if folded >= utf8.RuneSelf && unicode.Is(unicode.Latin, folded) {
			if base, ok := stripLatinDiacriticRune(folded); ok {
				folded = base
			}
		}
		if folded < utf8.RuneSelf {
			r = folded
			if r >= 'A' && r <= 'Z' {
				r = r + ('a' - 'A')
			}
			if r >= 'a' && r <= 'z' {
				if prevClass >= charClassObfSep {
					if prevClass == charClassObfSep {
						hasObfSep = true
					} else if prevClass == charClassDigitObfSep {
						hasObfSep = true
						hasLeetCandidate = true
					} else {
						hasLeetCandidate = true
						hasInlineLeetSym = true
					}
				}
				tokFlags |= tokFlagNeedsAccDecode
				if accMaterialized {
					accentedBuf = append(accentedBuf, byte(r))
				}
				strippedBuf = append(strippedBuf, byte(r))
				lastSpace = false
				prevClass = charClassLetter
				if tokenRuneCount == 0 {
					tokenFirstRune = r
					tokRawStart = curPos
				}
				tokenRuneCount++
				idx := byte(r) - 'a'
				curBit := uint32(1) << idx
				tokFlags |= tokFlagLetter
				if !views.HasTelexCandidate {
					telexHit |= (telexPrevMaskByCurr[idx] & prevBit) | (tokLetterBits & curBit & circumflexLettersMask)
				}
				tokLetterBits |= curBit
				prevBit = curBit
				combMask = 0
				if r == prevStrippedRune {
					repeatRun++
					sameLastTwo = isTrimmableTrailingRunePair(prevAccRune, r)
					isHornUPair := r == 'u' && isVietnameseHornU(prevAccRune)
					if !isHornUPair {
						hasDoubleLetter = true
						if repeatRun >= 3 || (repeatRun >= 2 && prevAccRune >= utf8.RuneSelf) {
							hasStretched = true
						}
					}
				} else {
					prevStrippedRune = r
					repeatRun = 1
					sameLastTwo = false
				}
				prevAccRune = r
				continue
			}
			if r >= '0' && r <= '9' {
				combMask = 0
				views.hasNonLowerInStripped = true
				tokFlags |= tokFlagNeedsAccDecode
				if accMaterialized {
					accentedBuf = append(accentedBuf, byte(r))
				}
				strippedBuf = append(strippedBuf, byte(r))
				lastSpace = false
				if isLeetDigit(r) {
					if prevClass == charClassObfSep {
						hasObfSep = true
						hasLeetCandidate = true
					} else if prevClass == charClassLeetSym {
						hasLeetCandidate = true
						hasInlineLeetSym = true
					}
					prevClass = charClassLeetDigit
					tokFlags |= tokFlagLeetDigit
				} else {
					prevClass = charClassDigit
				}
				if tokenRuneCount == 0 {
					tokenFirstRune = r
					tokRawStart = curPos
				}
				tokenRuneCount++
				tokFlags |= tokFlagDigit
				if r == '0' {
					tokFlags |= tokFlagZero
				}
				prevBit = 0
				prevStrippedRune = 0
				prevAccRune = 0
				repeatRun = 0
				sameLastTwo = false
				continue
			}
			combMask = 0
			isWS := unicode.IsSpace(origRune)
			if !lastSpace {
				singleObfRun, singleObfLetters, prevWasSlowTu = emitSimpleToken(
					ws, &views, raw, accentedBuf, strippedBuf, tokAccStart, tokStrStart, tokRawStart, curPos, accMaterialized,
					tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
					singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
				)
				tokStrStart = len(strippedBuf)
				tokAccStart = len(accentedBuf)
				tokFlags = 0
				tokLetterBits = 0
				telexHit = 0
				prevBit = 0
				prevStrippedRune = 0
				prevAccRune = 0
				repeatRun = 0
				sameLastTwo = false
				tokenRuneCount = 0
				tokenFirstRune = 0
				lastSpace = true
				gapOnlyWhitespace = isWS
			} else if !isWS {
				gapOnlyWhitespace = false
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if r == ',' {
					recordWorkspaceCommaBreak(ws)
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					recordWorkspaceSentenceBreak(ws)
					prevWasSlowTu = false
				}
			}
			if isActiveInlineLeetSymbol(raw, curPos, r) {
				if prevClass == charClassLetter || prevClass == charClassLeetDigit || singleObfRun >= 1 {
					hasLeetCandidate = true
					hasInlineLeetSym = true
				}
				prevClass = charClassLeetSym
			} else if isIntraWordObfuscationSep(r) || flankedSep {
				if prevClass == charClassLetter {
					prevClass = charClassObfSep
				} else if prevClass == charClassLeetDigit {
					prevClass = charClassDigitObfSep
				}
			} else {
				prevClass = charClassSpace
			}
			continue
		}
		r = folded

		if unicode.Is(unicode.Mn, r) {
			if !lastSpace {
				tokFlags |= tokFlagNeedsAccDecode
				if bit := vietnameseCombiningMarkBit(r); bit != 0 {
					hasNonASCII = true
					tokFlags |= tokFlagNonASCII | tokFlagCombining
					if needAccented && combMask&bit == 0 {
						combMask |= bit
						if !accMaterialized {
							accentedBuf = materializeAccentedBuffer(ws, accentedBuf, strippedBuf, tokStrStart, len(raw))
							tokAccStart = 0
							accMaterialized = true
						}
						accentedBuf = utf8.AppendRune(accentedBuf, r)
					}
				}
			} else {
				gapOnlyWhitespace = false
			}
			continue
		}

		combMask = 0
		accRune := unicode.ToLower(r)
		strRune := StripVietnameseRune(r)
		if unicode.IsLetter(strRune) || unicode.IsDigit(strRune) {
			tokFlags |= tokFlagNeedsAccDecode
			if accRune >= utf8.RuneSelf {
				hasNonASCII = true
				tokFlags |= tokFlagNonASCII
			}
			if strRune < 'a' || strRune > 'z' {
				views.hasNonLowerInStripped = true
			}
			if unicode.IsLetter(strRune) {
				if strRune >= 'a' && strRune <= 'z' {
					strippedIdx := byte(strRune) - 'a'
					curBit := uint32(1) << strippedIdx
					if !views.HasTelexCandidate {
						telexHit |= (telexPrevMaskByCurr[strippedIdx] & prevBit) | (tokLetterBits & curBit & circumflexLettersMask)
					}
					tokLetterBits |= curBit
					prevBit = curBit
				} else {
					prevBit = 0
				}
				if prevClass >= charClassObfSep {
					if prevClass == charClassObfSep {
						hasObfSep = true
					} else if prevClass == charClassDigitObfSep {
						hasObfSep = true
						hasLeetCandidate = true
					} else {
						hasLeetCandidate = true
						hasInlineLeetSym = true
					}
				}
				prevClass = charClassLetter
				tokFlags |= tokFlagLetter
				if strRune == prevStrippedRune {
					repeatRun++
					sameLastTwo = accRune == prevAccRune
					isHornUPair := accRune == 'u' && isVietnameseHornU(prevAccRune)
					if !isHornUPair {
						hasDoubleLetter = true
						if repeatRun >= 3 || (repeatRun >= 2 && (accRune >= utf8.RuneSelf || prevAccRune >= utf8.RuneSelf)) {
							hasStretched = true
						}
					}
				} else {
					prevStrippedRune = strRune
					repeatRun = 1
					sameLastTwo = false
				}
				prevAccRune = accRune
			} else {
				prevBit = 0
				prevClass = charClassDigit
				tokFlags |= tokFlagDigit
				prevStrippedRune = 0
				prevAccRune = 0
				repeatRun = 0
				sameLastTwo = false
			}
			if needAccented {
				if !accMaterialized {
					accentedBuf = materializeAccentedBuffer(ws, accentedBuf, strippedBuf, tokStrStart, len(raw))
					tokAccStart = 0
					accMaterialized = true
				}
				accentedBuf = utf8.AppendRune(accentedBuf, accRune)
			}
			if tokenRuneCount == 0 {
				tokenFirstRune = strRune
				tokRawStart = curPos
			}
			strippedBuf = utf8.AppendRune(strippedBuf, strRune)
			lastSpace = false
			tokenRuneCount++
			continue
		}

		isWS := unicode.IsSpace(origRune)
		if !lastSpace {
			singleObfRun, singleObfLetters, prevWasSlowTu = emitSimpleToken(
				ws, &views, raw, accentedBuf, strippedBuf, tokAccStart, tokStrStart, tokRawStart, curPos, accMaterialized,
				tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
				singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
			)
			tokStrStart = len(strippedBuf)
			tokAccStart = len(accentedBuf)
			tokFlags = 0
			tokLetterBits = 0
			telexHit = 0
			prevBit = 0
			prevStrippedRune = 0
			prevAccRune = 0
			repeatRun = 0
			sameLastTwo = false
			tokenRuneCount = 0
			tokenFirstRune = 0
			lastSpace = true
			gapOnlyWhitespace = isWS
		} else if !isWS {
			gapOnlyWhitespace = false
		}
		flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
		if keepSentenceBreaks && !flankedSep && isSentenceBreakRune(raw, curPos, r) {
			recordWorkspaceSentenceBreak(ws)
			prevWasSlowTu = false
		}
		if isIntraWordObfuscationSep(r) || flankedSep {
			if prevClass == charClassLetter {
				prevClass = charClassObfSep
			} else if prevClass == charClassLeetDigit {
				prevClass = charClassDigitObfSep
			}
		} else {
			prevClass = charClassSpace
		}
	}

	if !lastSpace {
		emitSimpleToken(
			ws, &views, raw, accentedBuf, strippedBuf, tokAccStart, tokStrStart, tokRawStart, len(raw), accMaterialized,
			tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
			singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
		)
	}

	if len(raw) > tokSpanOffsetMax {
		ws.tokSpans = ws.tokSpans[:0]
	}
	ws.normalizedRaw = raw
	ws.accentedBuf = accentedBuf
	ws.strippedBuf = strippedBuf
	if needAccented {
		if accMaterialized {
			views.Accented = ws.accentedTokens
		} else {
			views.Accented = ws.strippedTokens
		}
	}
	views.Stripped = ws.strippedTokens
	views.CommaBreaks = ws.commaBreaks
	views.SentenceBreaks = ws.sentenceBreaks
	views.HasNonASCII = hasNonASCII
	views.HasObfuscationSeparator = hasObfSep
	views.HasStretched = hasStretched
	views.hasDoubleLetter = hasDoubleLetter
	views.HasLeetCandidate = views.HasLeetCandidate || hasLeetCandidate
	views.HasInlineLeetSymbol = hasInlineLeetSym
	views.HasCensorMask = hasCensorMask
	return views, raw
}

func WithTokenViews(raw string, fn func(TokenViews)) {
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	fn(tokenizeIntoWorkspace(ws, raw, true))
}

func TokenizeViews(raw string) TokenViews {
	ws := &scanWorkspace{
		strippedBuf:    make([]byte, 0, len(raw)),
		strippedTokens: make([]string, 0, 16),
	}
	views := tokenizeIntoWorkspace(ws, raw, true)
	accCopy := make([]string, len(views.Accented))
	for i, tok := range views.Accented {
		accCopy[i] = strings.Clone(tok)
	}
	strCopy := make([]string, len(views.Stripped))
	for i, tok := range views.Stripped {
		strCopy[i] = strings.Clone(tok)
	}
	views.Accented = accCopy
	views.Stripped = strCopy
	return views
}

func TokenizeStripped(raw string) []string {
	raw = normalizeCompatibilityText(raw)
	var builder strings.Builder
	builder.Grow(len(raw))
	lastSpace := true

	for _, r := range raw {
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				builder.WriteByte(byte(r + ('a' - 'A')))
				lastSpace = false
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				builder.WriteByte(byte(r))
				lastSpace = false
			} else if !lastSpace {
				builder.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if _, strByte, ok := lookupVietnameseRune(r); ok {
			builder.WriteByte(strByte)
			lastSpace = false
			continue
		}
		if isIgnoredInvisibleRune(r) {
			continue
		}
		r = foldConfusableRune(r)
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				builder.WriteByte(byte(r + ('a' - 'A')))
				lastSpace = false
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				builder.WriteByte(byte(r))
				lastSpace = false
			} else if !lastSpace {
				builder.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		r = StripVietnameseRune(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			builder.WriteByte(' ')
			lastSpace = true
		}
	}
	return appendSpaceTokens(nil, builder.String())
}
