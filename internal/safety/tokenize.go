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

func tokenizeNormalizedIntoWorkspaceOpts(ws *scanWorkspace, raw string, needAccented, keepSentenceBreaks bool) TokenViews {
	if !needAccented && len(raw) <= tokSpanOffsetMax {
		views, _ := tokenizeLazyCore(ws, raw, keepSentenceBreaks, true)
		return views
	}
	views, _ := tokenizeCore(ws, raw, needAccented, keepSentenceBreaks, true)
	return views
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
	return uint64(uint32(start)) | (uint64(uint32(end)) << tokSpanEndShift) | (uint64(flags&tokFlagSpanMask) << 56)
}

func isVietnameseHornU(r rune) bool {
	switch r {
	case 'ư', 'ừ', 'ứ', 'ử', 'ữ', 'ự':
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
	r2, s2 := utf8.DecodeLastRuneInString(s)
	if s2 == 0 || s2 >= len(s) {
		return false
	}
	r1, _ := utf8.DecodeLastRuneInString(s[:len(s)-s2])
	return isTrimmableTrailingRunePair(r1, r2)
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
	for bytePos := 0; bytePos < len(segment); {
		ch := segment[bytePos]
		if ch < utf8.RuneSelf {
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
			if folded >= 'A' && folded <= 'Z' {
				dst = append(dst, byte(folded+('a'-'A')))
			} else if (folded >= 'a' && folded <= 'z') || (folded >= '0' && folded <= '9') {
				dst = append(dst, byte(folded))
			}
			continue
		}
		if unicode.Is(unicode.Mn, folded) {
			if isVietnameseCombiningMark(folded) {
				dst = utf8.AppendRune(dst, folded)
			}
			continue
		}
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

func makeLazyAccentedView(ws *scanWorkspace, raw string, views TokenViews) accentedView {
	return accentedView{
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

func (view accentedView) hasDiacriticsAt(pos int) bool {
	if !view.checkAccented {
		return false
	}
	if view.tokens != nil {
		return pos < len(view.tokens) && hasDiacritics(view.tokens[pos])
	}
	if pos < 0 || pos >= len(view.spans) {
		return false
	}
	span := view.spans[pos]
	if span&tokSpanNonASCII == 0 {
		return false
	}
	if span&tokSpanCombining != 0 {
		var decBuf [128]byte
		return hasDiacritics(decodeAccentedTokenFromSpan(view.raw, span, &decBuf))
	}
	return true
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
	if len(ws.accToks) > ws.dirtyAccToks {
		ws.dirtyAccToks = len(ws.accToks)
	}
	ws.accToks = ws.accToks[:0]
	accBuf := ws.accBuf[:0]
	if cap(accBuf) < len(raw) {
		accBuf = make([]byte, 0, len(raw))
	}
	var nfcStack [64]byte
	for idx, strTok := range views.Stripped {
		span := ws.tokSpans[idx]
		if span&tokSpanNonASCII == 0 {
			ws.accToks = append(ws.accToks, strTok)
			continue
		}
		if span&tokSpanNeedsAccDecode == 0 {
			ws.accToks = append(ws.accToks, raw[tokenSpanStart(span):tokenSpanEnd(span)])
			continue
		}
		accStart := len(accBuf)
		segment := raw[tokenSpanStart(span):tokenSpanEnd(span)]
		accBuf = decodeAccentedTokenBytes(segment, accBuf)
		if span&tokSpanCombining != 0 {
			composed := composeVietnameseNFCBytes(unsafeBytesToString(accBuf[accStart:]), nfcStack[:0])
			accBuf = append(accBuf[:accStart], composed...)
		}
		ws.accToks = append(ws.accToks, unsafeBytesToString(accBuf[accStart:]))
	}
	ws.accBuf = accBuf
	views.Accented = ws.accToks
}

func recordWorkspaceCommaBreak(ws *scanWorkspace) {
	tokCount := len(ws.strToks)
	if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
		ws.commaBreaks = append(ws.commaBreaks, tokCount)
	}
}

func emitTokenCold(
	ws *scanWorkspace,
	views *TokenViews,
	raw string,
	accBuf []byte,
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
) (int, int, bool) {
	var accTok string
	if accMaterialized {
		accTok = unsafeBytesToString(accBuf[tokAccStart:])
		if tokFlags&tokFlagCombining != 0 {
			ws.usedCold = true
			accTok = composeVietnameseNFCInto(ws, accTok)
		}
		ws.accToks = append(ws.accToks, accTok)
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

	if len(strTok) >= 2 && len(strTok) <= 4 && uint32(strTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(strTok[0]-'a'))) != 0 {
		strTok, tokHash = canonicalizeTeencodeTokenWithHash(raw, span, accTok, strTok, tokHash, accMaterialized, !accMaterialized)
	}
	tokIdx := len(ws.strToks)
	if len(strTok) == 1 {
		views.hasSingleCharTok = true
	} else if len(strTok) >= 5 {
		if tokIdx < 64 {
			views.longTokMask |= uint64(1) << uint(tokIdx)
		} else {
			views.hasLongTokOverflow = true
		}
	}
	ws.strToks = append(ws.strToks, strTok)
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

	if tokenRuneCount == 1 && tokFlags&(tokFlagLetter|tokFlagLeetDigit) != 0 {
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

func emitTokenFast(
	ws *scanWorkspace,
	views *TokenViews,
	raw string,
	accBuf, strBuf []byte,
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
) (int, int, bool) {
	strTok := unsafeBytesToString(strBuf[tokStrStart:])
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
		if len(strTok) >= 2 && len(strTok) <= 4 && uint32(strTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(strTok[0]-'a'))) != 0 {
			strTok, finalHash = canonicalizeTeencodeTokenWithHash(raw, span, "", strTok, finalHash, false, true)
		}
		tokIdx := len(ws.strToks)
		if len(strTok) == 1 {
			views.hasSingleCharTok = true
		} else if len(strTok) >= 5 {
			if tokIdx < 64 {
				views.longTokMask |= uint64(1) << uint(tokIdx)
			} else {
				views.hasLongTokOverflow = true
			}
		}
		ws.strToks = append(ws.strToks, strTok)
		ws.strHashes = append(ws.strHashes, finalHash)
		ws.tokSpans = append(ws.tokSpans, span)
		return 0, 0, false
	}
	return emitTokenCold(
		ws, views, raw, accBuf, tokAccStart, accMaterialized, span,
		strTok, finalHash, tokFlags, tokLetterBits, telexHit, prevBit,
		tokenRuneCount, tokenFirstRune, singleObfRun, singleObfLetters, prevWasSlowTu,
	)
}

func materializeAccBuffer(ws *scanWorkspace, accBuf, strBuf []byte, tokStrStart, rawLen int) []byte {
	if cap(accBuf) < rawLen {
		accBuf = make([]byte, 0, rawLen)
	}
	accBuf = append(accBuf[:0], strBuf[tokStrStart:]...)
	ws.accToks = append(ws.accToks[:0], ws.strToks...)
	return accBuf
}

func tokenizeCore(ws *scanWorkspace, raw string, needAccented, keepSentenceBreaks, alreadyNormalized bool) (TokenViews, string) {
	if !needAccented && len(raw) <= tokSpanOffsetMax {
		return tokenizeLazyCore(ws, raw, keepSentenceBreaks, alreadyNormalized)
	}
	if len(ws.accToks) > ws.dirtyAccToks {
		ws.dirtyAccToks = len(ws.accToks)
	}
	if len(ws.strToks) > ws.dirtyStrToks {
		ws.dirtyStrToks = len(ws.strToks)
	}
	ws.accToks = ws.accToks[:0]
	ws.strToks = ws.strToks[:0]
	ws.strHashes = ws.strHashes[:0]
	ws.strKeys = ws.strKeys[:0]
	ws.tokSpans = ws.tokSpans[:0]
	ws.candIdxs = ws.candIdxs[:0]
	ws.candFlags = ws.candFlags[:0]
	ws.commaBreaks = ws.commaBreaks[:0]

	strBuf := ws.strBuf[:0]
	if cap(strBuf) < len(raw) {
		strBuf = make([]byte, 0, len(raw))
	}
	accBuf := ws.accBuf[:0]

	if raw == "" {
		ws.accBuf = accBuf
		ws.strBuf = strBuf
		return TokenViews{
			Accented:    ws.strToks,
			Stripped:    ws.strToks,
			CommaBreaks: ws.commaBreaks,
		}, raw
	}

	var views TokenViews
	lastSpace := true
	tokStrStart := 0
	tokAccStart := 0
	tokRawStart := 0
	accMaterialized := false
	hasNonASCII := false
	hasObfSep := false
	hasStretched := false
	hasLeetCandidate := false
	hasInlineLeetSym := false
	hasCensorMask := false
	prevWasSlowTu := false

	prevClass := charClassSpace
	prevStrippedRune := rune(0)
	prevAccRune := rune(0)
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
					accBuf = append(accBuf, lower)
				}
				strBuf = append(strBuf, lower)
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
				if rune(lower) == prevStrippedRune {
					repeatRun++
					sameLastTwo = isTrimmableTrailingRunePair(prevAccRune, rune(lower))
					if repeatRun >= 3 {
						hasStretched = true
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
				if !lastSpace {
					singleObfRun, singleObfLetters, prevWasSlowTu = emitTokenFast(
						ws, &views, raw, accBuf, strBuf, tokAccStart, tokStrStart, tokRawStart, bytePos, accMaterialized,
						tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
						singleObfRun, singleObfLetters, prevWasSlowTu,
					)
					tokStrStart = len(strBuf)
					tokAccStart = len(accBuf)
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
				}
				prevClass = charClassSpace
				bytePos++
				continue
			}
			if b >= '0' && b <= '9' {
				views.hasNonLowerInStripped = true
				if accMaterialized {
					accBuf = append(accBuf, b)
				}
				strBuf = append(strBuf, b)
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
				repeatRun = 0
				sameLastTwo = false
				bytePos++
				continue
			}

			curPos := bytePos
			bytePos++
			r := rune(b)
			if b == '/' {
				if !views.hasTripleSlash && curPos+2 < len(raw) && raw[curPos+1] == '/' && raw[curPos+2] == '/' {
					views.hasTripleSlash = true
				}
			} else if b == '*' || b == '?' || b == '@' || b == '$' || b == '!' {
				views.hasSpacedSym = true
			}
			if !lastSpace {
				singleObfRun, singleObfLetters, prevWasSlowTu = emitTokenFast(
					ws, &views, raw, accBuf, strBuf, tokAccStart, tokStrStart, tokRawStart, curPos, accMaterialized,
					tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
					singleObfRun, singleObfLetters, prevWasSlowTu,
				)
				tokStrStart = len(strBuf)
				tokAccStart = len(accBuf)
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
					if accMaterialized {
						ws.accToks = append(ws.accToks, "_brk_")
					}
					ws.strToks = append(ws.strToks, "_brk_")
					ws.strHashes = append(ws.strHashes, 0)
					ws.tokSpans = append(ws.tokSpans, 0)
					views.hasNonLowerInStripped = true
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
			strRune := rune(entry.stripped)
			if strRune == prevStrippedRune {
				repeatRun++
				sameLastTwo = entry.lower == prevAccRune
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
					accBuf = materializeAccBuffer(ws, accBuf, strBuf, tokStrStart, len(raw))
					tokAccStart = 0
					accMaterialized = true
				}
				if entry.utf8Len == 2 {
					accBuf = append(accBuf, entry.utf8Bytes[0], entry.utf8Bytes[1])
				} else {
					accBuf = append(accBuf, entry.utf8Bytes[0], entry.utf8Bytes[1], entry.utf8Bytes[2])
				}
			}
			if tokenRuneCount == 0 {
				tokenFirstRune = strRune
				tokRawStart = curPos
			}
			strBuf = append(strBuf, entry.stripped)
			lastSpace = false
			tokenRuneCount++
			continue
		}

		if !alreadyNormalized && !isFastNFKCNormalNonVNRune(r) {
			if !norm.NFKC.IsNormalString(raw) {
				ws.accBuf = accBuf[:0]
				ws.strBuf = strBuf[:0]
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
					accBuf = append(accBuf, byte(r))
				}
				strBuf = append(strBuf, byte(r))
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
				if r == prevStrippedRune {
					repeatRun++
					sameLastTwo = r == prevAccRune
					if repeatRun >= 3 {
						hasStretched = true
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
				views.hasNonLowerInStripped = true
				tokFlags |= tokFlagNeedsAccDecode
				if accMaterialized {
					accBuf = append(accBuf, byte(r))
				}
				strBuf = append(strBuf, byte(r))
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
			if !lastSpace {
				singleObfRun, singleObfLetters, prevWasSlowTu = emitTokenFast(
					ws, &views, raw, accBuf, strBuf, tokAccStart, tokStrStart, tokRawStart, curPos, accMaterialized,
					tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
					singleObfRun, singleObfLetters, prevWasSlowTu,
				)
				tokStrStart = len(strBuf)
				tokAccStart = len(accBuf)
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
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if r == ',' {
					recordWorkspaceCommaBreak(ws)
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					if accMaterialized {
						ws.accToks = append(ws.accToks, "_brk_")
					}
					ws.strToks = append(ws.strToks, "_brk_")
					ws.strHashes = append(ws.strHashes, 0)
					ws.tokSpans = append(ws.tokSpans, 0)
					views.hasNonLowerInStripped = true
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
				if isVietnameseCombiningMark(r) {
					hasNonASCII = true
					tokFlags |= tokFlagNonASCII | tokFlagCombining
					if needAccented {
						if !accMaterialized {
							accBuf = materializeAccBuffer(ws, accBuf, strBuf, tokStrStart, len(raw))
							tokAccStart = 0
							accMaterialized = true
						}
						accBuf = utf8.AppendRune(accBuf, r)
					}
				}
			}
			continue
		}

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
					if repeatRun >= 3 || (repeatRun >= 2 && accRune >= utf8.RuneSelf) {
						hasStretched = true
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
					accBuf = materializeAccBuffer(ws, accBuf, strBuf, tokStrStart, len(raw))
					tokAccStart = 0
					accMaterialized = true
				}
				accBuf = utf8.AppendRune(accBuf, accRune)
			}
			if tokenRuneCount == 0 {
				tokenFirstRune = strRune
				tokRawStart = curPos
			}
			strBuf = utf8.AppendRune(strBuf, strRune)
			lastSpace = false
			tokenRuneCount++
			continue
		}

		if !lastSpace {
			singleObfRun, singleObfLetters, prevWasSlowTu = emitTokenFast(
				ws, &views, raw, accBuf, strBuf, tokAccStart, tokStrStart, tokRawStart, curPos, accMaterialized,
				tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
				singleObfRun, singleObfLetters, prevWasSlowTu,
			)
			tokStrStart = len(strBuf)
			tokAccStart = len(accBuf)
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
		}
		flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
		if keepSentenceBreaks && !flankedSep && isSentenceBreakRune(raw, curPos, r) {
			if accMaterialized {
				ws.accToks = append(ws.accToks, "_brk_")
			}
			ws.strToks = append(ws.strToks, "_brk_")
			ws.strHashes = append(ws.strHashes, 0)
			ws.tokSpans = append(ws.tokSpans, 0)
			views.hasNonLowerInStripped = true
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
		emitTokenFast(
			ws, &views, raw, accBuf, strBuf, tokAccStart, tokStrStart, tokRawStart, len(raw), accMaterialized,
			tokFlags, tokLetterBits, telexHit, prevBit, repeatRun, sameLastTwo, tokenRuneCount, tokenFirstRune,
			singleObfRun, singleObfLetters, prevWasSlowTu,
		)
	}

	ws.accBuf = accBuf
	ws.strBuf = strBuf
	if needAccented {
		if accMaterialized {
			views.Accented = ws.accToks
		} else {
			views.Accented = ws.strToks
		}
	}
	views.Stripped = ws.strToks
	views.CommaBreaks = ws.commaBreaks
	views.HasNonASCII = hasNonASCII
	views.HasObfuscationSep = hasObfSep
	views.HasStretched = hasStretched
	views.HasLeetCandidate = views.HasLeetCandidate || hasLeetCandidate
	views.HasInlineLeetSym = hasInlineLeetSym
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
		strBuf:  make([]byte, 0, len(raw)),
		strToks: make([]string, 0, 16),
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
