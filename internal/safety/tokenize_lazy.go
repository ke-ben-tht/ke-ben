package safety

import (
	"encoding/binary"
	"math/bits"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/text/unicode/norm"
)

const (
	vfNonASCII uint32 = 1 << iota
	vfObfSep
	vfStretched
	vfLeetCandidate
	vfInlineLeetSym
	vfCensorMask
	vfTelexCandidate
	vfVNICandidate
	vfSingleCharRun
	vfSlowTuRun
	vfTrailingRepeat
	vfMixedAlnum
	vfTripleSlash
	vfSpacedSym
	vfNonLowerInStripped
	vfLeadingDigitAlnum
	vfTrailingDigitAlnum
	vfLongTokOverflow
	vfHasSingleCharTok
)

const (
	fastDelimNone uint8 = iota
	fastDelimSpace
	fastDelimNewline
	fastDelimComma
	fastDelimBreakAfterSpace
	fastDelimBreakSymAfterSpace
	fastDelimPlainAfterSpace
)

var asciiFastDelim = [128]uint8{
	' ':  fastDelimSpace,
	'\t': fastDelimSpace,
	'\n': fastDelimNewline,
	'\r': fastDelimNewline,
	',':  fastDelimComma,
	'.':  fastDelimBreakAfterSpace,
	';':  fastDelimBreakAfterSpace,
	':':  fastDelimBreakAfterSpace,
	'!':  fastDelimBreakSymAfterSpace,
	'?':  fastDelimBreakSymAfterSpace,
	'(':  fastDelimPlainAfterSpace,
	')':  fastDelimPlainAfterSpace,
	']':  fastDelimPlainAfterSpace,
	'}':  fastDelimPlainAfterSpace,
	'"':  fastDelimPlainAfterSpace,
	'\'': fastDelimPlainAfterSpace,
	'-':  fastDelimPlainAfterSpace,
}

func checkNonSpaceFastDelim(raw string, pos int) (uint8, bool) {
	ch := raw[pos]
	if ch >= utf8.RuneSelf {
		return fastDelimNone, false
	}
	kind := asciiFastDelim[ch]
	if kind == fastDelimNone {
		return fastDelimNone, false
	}
	if kind <= fastDelimNewline {
		return kind, true
	}
	if pos+1 == len(raw) || raw[pos+1] == ' ' {
		return kind, true
	}
	return fastDelimNone, false
}

func applyNonSpaceFastDelim(
	ws *scanWorkspace,
	raw string,
	pos int,
	delimKind uint8,
	keepSentenceBreaks bool,
	viewFlags uint32,
	prevWasSlowTu bool,
	wordLen int,
) (int, uint32, bool) {
	if delimKind == fastDelimSpace {
		return pos + 1, viewFlags, prevWasSlowTu
	}
	if delimKind == fastDelimComma {
		if keepSentenceBreaks {
			tokCount := len(ws.strToks)
			if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
				ws.commaBreaks = append(ws.commaBreaks, tokCount)
			}
		}
		pos++
		if pos < len(raw) {
			pos++
		}
		return pos, viewFlags, prevWasSlowTu
	}
	if delimKind == fastDelimBreakSymAfterSpace && wordLen == 1 {
		viewFlags |= vfSpacedSym
	}
	if keepSentenceBreaks && delimKind != fastDelimPlainAfterSpace {
		ws.strToks = append(ws.strToks, "_brk_")
		ws.strHashes = append(ws.strHashes, 0)
		ws.strKeys = append(ws.strKeys, 0)
		ws.tokSpans = append(ws.tokSpans, 0)
		viewFlags |= vfNonLowerInStripped
		prevWasSlowTu = false
	}
	pos++
	if delimKind != fastDelimNewline && pos < len(raw) {
		pos++
	}
	return pos, viewFlags, prevWasSlowTu
}

func isAccentedMunSpanCold(raw string, span uint64) bool {
	var decBuf [128]byte
	return decodeAccentedTokenFromSpan(raw, span, &decBuf) == "mụn"
}

func isSlowTuSpanCold(raw string, span uint64) bool {
	var decBuf [128]byte
	return isAccentedSlowTu(decodeAccentedTokenFromSpan(raw, span, &decBuf))
}

func isAccentedMunSpan(raw string, span uint64) bool {
	if span&tokSpanNeedsAccDecode == 0 {
		return raw[tokenSpanStart(span):tokenSpanEnd(span)] == "mụn"
	}
	return isAccentedMunSpanCold(raw, span)
}

func isSlowTuSpan(raw string, span uint64) bool {
	if span&tokSpanNeedsAccDecode == 0 {
		return isAccentedSlowTu(raw[tokenSpanStart(span):tokenSpanEnd(span)])
	}
	return isSlowTuSpanCold(raw, span)
}

type lazySlowToken struct {
	strStart   int
	rawStart   int
	prevRune   rune
	firstRune  rune
	repeatRun  int
	runeCount  int
	letterBits uint32
	telexHit   uint32
	prevBit    uint32
	key64      uint64
	flags      uint8
	hasRepeat2 bool
}

func emitLazySlowToken(
	ws *scanWorkspace,
	raw string,
	strBuf []byte,
	strLen int,
	tokRawEnd int,
	slow *lazySlowToken,
	viewFlags uint32,
	longTokMask uint64,
	singleObfRun, singleObfLetters int,
	prevWasSlowTu bool,
) (uint32, uint64, int, int, bool) {
	strTok := unsafeBytesToString(strBuf[slow.strStart:strLen])
	finalKey := slow.key64
	var finalHash uint32
	if len(strTok) <= 8 {
		finalHash = hashWord64(finalKey, len(strTok))
	} else {
		finalKey = 0
		finalHash = hashAutomatonToken(strTok)
	}
	span := packTokenSpan(slow.rawStart, tokRawEnd, slow.flags)
	if len(strTok) >= 3 && (slow.repeatRun >= 3 || (slow.repeatRun == 2 && (slow.flags&tokFlagNonASCII == 0 || hasIdenticalLastTwoRunes(raw, span)))) {
		viewFlags |= vfTrailingRepeat
	}
	if slow.flags&tokFlagNonASCII != 0 && len(strTok) == 2 && strTok[0] == 't' && strTok[1] == 'u' {
		if isSlowTuSpan(raw, span) {
			if prevWasSlowTu {
				viewFlags |= vfSlowTuRun
			}
			prevWasSlowTu = true
		} else {
			prevWasSlowTu = false
		}
	} else {
		prevWasSlowTu = false
	}
	if len(strTok) >= 2 && len(strTok) <= 4 && uint32(strTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(strTok[0]-'a'))) != 0 {
		if finalKey != teencodeKeyMun {
			strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
		} else if slow.flags&tokFlagNonASCII == 0 || !isAccentedMunSpan(raw, span) {
			strTok, finalHash, finalKey = "muon", teencodeHashMuon, teencodeKeyMuon
		}
	}
	tokIdx := len(ws.strToks)
	if len(strTok) == 1 {
		viewFlags |= vfHasSingleCharTok
	} else if len(strTok) >= 6 || (span&tokSpanNonASCII != 0 && len(strTok) >= 5) {
		if tokIdx < 64 {
			longTokMask |= uint64(1) << uint(tokIdx)
		} else {
			viewFlags |= vfLongTokOverflow
		}
	}
	ws.strToks = append(ws.strToks, strTok)
	ws.strHashes = append(ws.strHashes, finalHash)
	ws.strKeys = append(ws.strKeys, finalKey)
	ws.tokSpans = append(ws.tokSpans, span)

	var cFlags uint8
	if slow.hasRepeat2 {
		cFlags |= candFlagRepeat2
	}
	if slow.flags&tokFlagDigit != 0 {
		cFlags |= candFlagDigit
		if slow.flags&tokFlagLeetDigit != 0 {
			cFlags |= candFlagLeetDigit
		}
	}
	if slow.flags&(tokFlagLetter|tokFlagDigit) == (tokFlagLetter | tokFlagDigit) {
		viewFlags |= vfMixedAlnum
		cFlags |= candFlagMixedAlnum
		if len(strTok) >= 2 {
			if strTok[0] >= '0' && strTok[0] <= '9' {
				cFlags |= candFlagLeadingDigit
				viewFlags |= vfLeadingDigitAlnum
			}
			if strTok[len(strTok)-1] >= '0' && strTok[len(strTok)-1] <= '9' {
				cFlags |= candFlagTrailingDigit
				viewFlags |= vfTrailingDigitAlnum
			}
		}
		if slow.flags&tokFlagLeetDigit != 0 {
			viewFlags |= vfLeetCandidate
		}
		if viewFlags&vfVNICandidate == 0 && slow.flags&tokFlagZero == 0 && slow.letterBits&asciiVowelMask != 0 &&
			slow.runeCount >= 2 && slow.runeCount <= 10 &&
			slow.firstRune >= 'a' && slow.firstRune <= 'z' && isValidVietnameseInitial(slow.firstRune) {
			viewFlags |= vfVNICandidate
		}
	} else if slow.flags&tokFlagDigit == 0 && slow.letterBits&asciiVowelMask != 0 &&
		slow.runeCount >= 2 && slow.runeCount <= 10 &&
		isValidVietnameseInitial(slow.firstRune) {
		if slow.flags&tokFlagNonASCII == 0 {
			if (slow.telexHit != 0 || (slow.prevBit&telexEndingMask) != 0) && isPossibleTelexToken(strTok) {
				viewFlags |= vfTelexCandidate
				cFlags |= candFlagTelex
			}
		} else if slow.telexHit != 0 || (slow.letterBits&telexExplicitKeyMask) != 0 || (slow.prevBit&telexToneEndingMask) != 0 {
			viewFlags |= vfTelexCandidate
			cFlags |= candFlagTelex
		}
	}
	if cFlags != 0 {
		ws.candIdxs = append(ws.candIdxs, tokIdx)
		ws.candFlags = append(ws.candFlags, cFlags)
	}
	if slow.runeCount == 1 && slow.flags&(tokFlagLetter|tokFlagLeetDigit) != 0 {
		singleObfRun++
		if slow.flags&tokFlagLetter != 0 {
			singleObfLetters++
		}
		if singleObfRun >= 4 && singleObfLetters >= 2 {
			viewFlags |= vfSingleCharRun
		}
	} else {
		singleObfRun = 0
		singleObfLetters = 0
	}
	*slow = lazySlowToken{strStart: strLen}
	return viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu
}

func isFastStartByte(b byte) bool {
	if b < utf8.RuneSelf {
		lower := b | 0x20
		return lower >= 'a' && lower <= 'z'
	}
	return uint8(b-0xC3) <= 3 || b == 0xE1
}

type lazySlowRunState struct {
	strBuf            []byte
	strLen            int
	bytePos           int
	viewFlags         uint32
	longTokMask       uint64
	singleObfRun      int
	singleObfLetters  int
	prevWasSlowTu     bool
	alreadyNormalized bool
	needsNFKC         bool
}

func tokenizeLazySlowRun(
	ws *scanWorkspace,
	raw string,
	keepSentenceBreaks bool,
	st lazySlowRunState,
	slow lazySlowToken,
	hasOpenToken bool,
) lazySlowRunState {
	strBuf := st.strBuf
	strLen := st.strLen
	bytePos := st.bytePos
	viewFlags := st.viewFlags
	longTokMask := st.longTokMask
	singleObfRun := st.singleObfRun
	singleObfLetters := st.singleObfLetters
	prevWasSlowTu := st.prevWasSlowTu
	alreadyNormalized := st.alreadyNormalized

	lastSpace := !hasOpenToken
	prevClass := charClassSpace
	if hasOpenToken {
		prevClass = charClassLetter
	}

	for bytePos < len(raw) {
		b := raw[bytePos]
		if bytePos > st.bytePos && lastSpace && prevClass == charClassSpace && isFastStartByte(b) {
			break
		}
		if b < utf8.RuneSelf {
			lower := b | 0x20
			if lower >= 'a' && lower <= 'z' {
				if prevClass >= charClassObfSep {
					if prevClass == charClassObfSep {
						viewFlags |= vfObfSep
					} else if prevClass == charClassDigitObfSep {
						viewFlags |= vfObfSep | vfLeetCandidate
					} else {
						viewFlags |= vfLeetCandidate | vfInlineLeetSym
					}
				}
				if b < 'a' {
					slow.flags |= tokFlagNeedsAccDecode
				}
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(lower) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strBuf[strLen] = lower
				strLen++
				lastSpace = false
				prevClass = charClassLetter
				if slow.runeCount == 0 {
					slow.firstRune = rune(lower)
					slow.rawStart = bytePos
				}
				slow.runeCount++
				slow.flags |= tokFlagLetter
				idx := lower - 'a'
				curBit := uint32(1) << idx
				slow.telexHit |= (telexPrevMaskByCurr[idx] & slow.prevBit) | (slow.letterBits & curBit & circumflexLettersMask)
				slow.letterBits |= curBit
				slow.prevBit = curBit
				if rune(lower) == slow.prevRune {
					slow.repeatRun++
					slow.hasRepeat2 = true
					if slow.repeatRun >= 3 {
						viewFlags |= vfStretched
					}
				} else {
					slow.prevRune = rune(lower)
					slow.repeatRun = 1
				}
				bytePos++
				continue
			}
			if b == ' ' {
				if !lastSpace {
					viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitLazySlowToken(
						ws, raw, strBuf, strLen, bytePos, &slow, viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu,
					)
					lastSpace = true
				}
				prevClass = charClassSpace
				bytePos++
				continue
			}
			if b >= '0' && b <= '9' {
				viewFlags |= vfNonLowerInStripped
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(b) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strBuf[strLen] = b
				strLen++
				lastSpace = false
				r := rune(b)
				if isLeetDigit(r) {
					if prevClass == charClassObfSep {
						viewFlags |= vfObfSep | vfLeetCandidate
					} else if prevClass == charClassLeetSym {
						viewFlags |= vfLeetCandidate | vfInlineLeetSym
					}
					prevClass = charClassLeetDigit
					slow.flags |= tokFlagLeetDigit
				} else {
					prevClass = charClassDigit
				}
				if slow.runeCount == 0 {
					slow.firstRune = r
					slow.rawStart = bytePos
				}
				slow.runeCount++
				slow.flags |= tokFlagDigit
				if b == '0' {
					slow.flags |= tokFlagZero
				}
				slow.prevBit = 0
				slow.prevRune = 0
				slow.repeatRun = 0
				bytePos++
				continue
			}

			curPos := bytePos
			bytePos++
			r := rune(b)
			if b == '/' {
				if viewFlags&vfTripleSlash == 0 && curPos+2 < len(raw) && raw[curPos+1] == '/' && raw[curPos+2] == '/' {
					viewFlags |= vfTripleSlash
				}
			} else if b == '*' || b == '?' || b == '@' || b == '$' || b == '!' {
				viewFlags |= vfSpacedSym
			}
			if !lastSpace {
				viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitLazySlowToken(
					ws, raw, strBuf, strLen, curPos, &slow, viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu,
				)
				lastSpace = true
			}
			if b == '*' || b == '?' {
				if isCensorMaskRuneAt(raw, curPos, r, prevClass) {
					viewFlags |= vfCensorMask
				}
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if b == ',' {
					tokCount := len(ws.strToks)
					if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
						ws.commaBreaks = append(ws.commaBreaks, tokCount)
					}
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					ws.strToks = append(ws.strToks, "_brk_")
					ws.strHashes = append(ws.strHashes, 0)
					ws.strKeys = append(ws.strKeys, 0)
					ws.tokSpans = append(ws.tokSpans, 0)
					viewFlags |= vfNonLowerInStripped
					prevWasSlowTu = false
				}
			}
			if (b == '@' || b == '$' || b == '!') && isActiveInlineLeetSymbol(raw, curPos, r) {
				if prevClass == charClassLetter || prevClass == charClassLeetDigit || singleObfRun >= 1 {
					viewFlags |= vfLeetCandidate | vfInlineLeetSym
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
		if strippedByte, isUpper, vSize := lookupVietnameseUTF8(raw, bytePos); vSize > 0 {
			bytePos += vSize
			viewFlags |= vfNonASCII
			slow.flags |= tokFlagNonASCII | tokFlagLetter
			if isUpper {
				slow.flags |= tokFlagNeedsAccDecode
			}
			if prevClass >= charClassObfSep {
				if prevClass == charClassObfSep {
					viewFlags |= vfObfSep
				} else if prevClass == charClassDigitObfSep {
					viewFlags |= vfObfSep | vfLeetCandidate
				} else {
					viewFlags |= vfLeetCandidate | vfInlineLeetSym
				}
			}
			prevClass = charClassLetter
			curBit := uint32(1) << (strippedByte - 'a')
			slow.telexHit |= (slow.letterBits & curBit & circumflexLettersMask) | (slow.prevBit & curBit & (1 << ('d' - 'a')))
			slow.letterBits |= curBit
			slow.prevBit = curBit
			strRune := rune(strippedByte)
			if strRune == slow.prevRune {
				slow.repeatRun++
				slow.hasRepeat2 = true
				if slow.repeatRun >= 2 {
					viewFlags |= vfStretched
				}
			} else {
				slow.prevRune = strRune
				slow.repeatRun = 1
			}
			if slow.runeCount == 0 {
				slow.firstRune = strRune
				slow.rawStart = curPos
			}
			curByteLen := strLen - slow.strStart
			if curByteLen < 8 {
				slow.key64 |= uint64(strippedByte) << (uint(curByteLen) * 8)
			} else {
				slow.key64 = 0
			}
			strBuf[strLen] = strippedByte
			strLen++
			lastSpace = false
			slow.runeCount++
			continue
		}

		r, size := utf8.DecodeRuneInString(raw[bytePos:])
		bytePos += size

		if strippedByte, isUpper, ok := lookupVietnameseStrippedCase(r); ok {
			viewFlags |= vfNonASCII
			slow.flags |= tokFlagNonASCII | tokFlagLetter
			if isUpper {
				slow.flags |= tokFlagNeedsAccDecode
			}
			if prevClass >= charClassObfSep {
				if prevClass == charClassObfSep {
					viewFlags |= vfObfSep
				} else if prevClass == charClassDigitObfSep {
					viewFlags |= vfObfSep | vfLeetCandidate
				} else {
					viewFlags |= vfLeetCandidate | vfInlineLeetSym
				}
			}
			prevClass = charClassLetter
			curBit := uint32(1) << (strippedByte - 'a')
			slow.telexHit |= (slow.letterBits & curBit & circumflexLettersMask) | (slow.prevBit & curBit & (1 << ('d' - 'a')))
			slow.letterBits |= curBit
			slow.prevBit = curBit
			strRune := rune(strippedByte)
			if strRune == slow.prevRune {
				slow.repeatRun++
				slow.hasRepeat2 = true
				if slow.repeatRun >= 2 {
					viewFlags |= vfStretched
				}
			} else {
				slow.prevRune = strRune
				slow.repeatRun = 1
			}
			if slow.runeCount == 0 {
				slow.firstRune = strRune
				slow.rawStart = curPos
			}
			curByteLen := strLen - slow.strStart
			if curByteLen < 8 {
				slow.key64 |= uint64(strippedByte) << (uint(curByteLen) * 8)
			} else {
				slow.key64 = 0
			}
			strBuf[strLen] = strippedByte
			strLen++
			lastSpace = false
			slow.runeCount++
			continue
		}

		if isPictographObfSepRune(r) {
			if !lastSpace {
				viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitLazySlowToken(
					ws, raw, strBuf, strLen, curPos, &slow, viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu,
				)
				lastSpace = true
			}
			if isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass)) {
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
		if (r >= 0xFE00 && r <= 0xFE0F) || r == '\u200D' {
			if !lastSpace {
				slow.flags |= tokFlagNeedsAccDecode
			}
			continue
		}

		if !alreadyNormalized && !isFastNFKCNormalNonVNRune(r) {
			if !norm.NFKC.IsNormalString(raw) {
				st.strBuf = strBuf
				st.needsNFKC = true
				return st
			}
			alreadyNormalized = true
		}

		if isIgnoredInvisibleRune(r) {
			if !lastSpace {
				slow.flags |= tokFlagNeedsAccDecode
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
						viewFlags |= vfObfSep
					} else if prevClass == charClassDigitObfSep {
						viewFlags |= vfObfSep | vfLeetCandidate
					} else {
						viewFlags |= vfLeetCandidate | vfInlineLeetSym
					}
				}
				slow.flags |= tokFlagNeedsAccDecode
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(byte(r)) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strBuf[strLen] = byte(r)
				strLen++
				lastSpace = false
				prevClass = charClassLetter
				if slow.runeCount == 0 {
					slow.firstRune = r
					slow.rawStart = curPos
				}
				slow.runeCount++
				slow.flags |= tokFlagLetter
				idx := byte(r) - 'a'
				curBit := uint32(1) << idx
				slow.telexHit |= (telexPrevMaskByCurr[idx] & slow.prevBit) | (slow.letterBits & curBit & circumflexLettersMask)
				slow.letterBits |= curBit
				slow.prevBit = curBit
				if r == slow.prevRune {
					slow.repeatRun++
					slow.hasRepeat2 = true
					if slow.repeatRun >= 3 {
						viewFlags |= vfStretched
					}
				} else {
					slow.prevRune = r
					slow.repeatRun = 1
				}
				continue
			}
			if r >= '0' && r <= '9' {
				viewFlags |= vfNonLowerInStripped
				slow.flags |= tokFlagNeedsAccDecode
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(byte(r)) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strBuf[strLen] = byte(r)
				strLen++
				lastSpace = false
				if isLeetDigit(r) {
					if prevClass == charClassObfSep {
						viewFlags |= vfObfSep | vfLeetCandidate
					} else if prevClass == charClassLeetSym {
						viewFlags |= vfLeetCandidate | vfInlineLeetSym
					}
					prevClass = charClassLeetDigit
					slow.flags |= tokFlagLeetDigit
				} else {
					prevClass = charClassDigit
				}
				if slow.runeCount == 0 {
					slow.firstRune = r
					slow.rawStart = curPos
				}
				slow.runeCount++
				slow.flags |= tokFlagDigit
				if r == '0' {
					slow.flags |= tokFlagZero
				}
				slow.prevBit = 0
				slow.prevRune = 0
				slow.repeatRun = 0
				continue
			}
			if !lastSpace {
				viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitLazySlowToken(
					ws, raw, strBuf, strLen, curPos, &slow, viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu,
				)
				lastSpace = true
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if r == ',' {
					tokCount := len(ws.strToks)
					if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
						ws.commaBreaks = append(ws.commaBreaks, tokCount)
					}
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					ws.strToks = append(ws.strToks, "_brk_")
					ws.strHashes = append(ws.strHashes, 0)
					ws.strKeys = append(ws.strKeys, 0)
					ws.tokSpans = append(ws.tokSpans, 0)
					viewFlags |= vfNonLowerInStripped
					prevWasSlowTu = false
				}
			}
			if isActiveInlineLeetSymbol(raw, curPos, r) {
				if prevClass == charClassLetter || prevClass == charClassLeetDigit || singleObfRun >= 1 {
					viewFlags |= vfLeetCandidate | vfInlineLeetSym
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
				slow.flags |= tokFlagNeedsAccDecode
				if isVietnameseCombiningMark(r) {
					viewFlags |= vfNonASCII
					slow.flags |= tokFlagNonASCII | tokFlagCombining
				}
			}
			continue
		}

		accRune := unicode.ToLower(r)
		strRune := StripVietnameseRune(r)
		if unicode.IsLetter(strRune) || unicode.IsDigit(strRune) {
			slow.flags |= tokFlagNeedsAccDecode
			if accRune >= utf8.RuneSelf {
				viewFlags |= vfNonASCII
				slow.flags |= tokFlagNonASCII
			}
			if strRune < 'a' || strRune > 'z' {
				viewFlags |= vfNonLowerInStripped
			}
			if unicode.IsLetter(strRune) {
				if strRune >= 'a' && strRune <= 'z' {
					strippedIdx := byte(strRune) - 'a'
					curBit := uint32(1) << strippedIdx
					slow.telexHit |= (telexPrevMaskByCurr[strippedIdx] & slow.prevBit) | (slow.letterBits & curBit & circumflexLettersMask)
					slow.letterBits |= curBit
					slow.prevBit = curBit
				} else {
					slow.prevBit = 0
				}
				if prevClass >= charClassObfSep {
					if prevClass == charClassObfSep {
						viewFlags |= vfObfSep
					} else if prevClass == charClassDigitObfSep {
						viewFlags |= vfObfSep | vfLeetCandidate
					} else {
						viewFlags |= vfLeetCandidate | vfInlineLeetSym
					}
				}
				prevClass = charClassLetter
				slow.flags |= tokFlagLetter
				if strRune == slow.prevRune {
					slow.repeatRun++
					slow.hasRepeat2 = true
					if slow.repeatRun >= 3 || (slow.repeatRun >= 2 && accRune >= utf8.RuneSelf) {
						viewFlags |= vfStretched
					}
				} else {
					slow.prevRune = strRune
					slow.repeatRun = 1
				}
			} else {
				slow.prevBit = 0
				prevClass = charClassDigit
				slow.flags |= tokFlagDigit
				slow.prevRune = 0
				slow.repeatRun = 0
			}
			if slow.runeCount == 0 {
				slow.firstRune = strRune
				slow.rawStart = curPos
			}
			rem := len(raw) - bytePos
			if strLen+utf8.UTFMax+rem > len(strBuf) {
				strBuf = growByteSlice(strBuf, strLen, strLen+utf8.UTFMax+rem)
			}
			written := utf8.EncodeRune(strBuf[strLen:], strRune)
			curByteLen := strLen - slow.strStart
			for _, sb := range strBuf[strLen : strLen+written] {
				if curByteLen < 8 {
					slow.key64 |= uint64(sb) << (uint(curByteLen) * 8)
					curByteLen++
				} else {
					slow.key64 = 0
				}
			}
			strLen += written
			lastSpace = false
			slow.runeCount++
			continue
		}

		if !lastSpace {
			viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitLazySlowToken(
				ws, raw, strBuf, strLen, curPos, &slow, viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu,
			)
			lastSpace = true
		}
		flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
		if keepSentenceBreaks && !flankedSep && isSentenceBreakRune(raw, curPos, r) {
			ws.strToks = append(ws.strToks, "_brk_")
			ws.strHashes = append(ws.strHashes, 0)
			ws.strKeys = append(ws.strKeys, 0)
			ws.tokSpans = append(ws.tokSpans, 0)
			viewFlags |= vfNonLowerInStripped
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
		viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitLazySlowToken(
			ws, raw, strBuf, strLen, len(raw), &slow, viewFlags, longTokMask, singleObfRun, singleObfLetters, prevWasSlowTu,
		)
	}

	return lazySlowRunState{
		strBuf:            strBuf,
		strLen:            strLen,
		bytePos:           bytePos,
		viewFlags:         viewFlags,
		longTokMask:       longTokMask,
		singleObfRun:      singleObfRun,
		singleObfLetters:  singleObfLetters,
		prevWasSlowTu:     prevWasSlowTu,
		alreadyNormalized: alreadyNormalized,
	}
}

func tokenizeLazyCore(ws *scanWorkspace, raw string, keepSentenceBreaks, alreadyNormalized bool) (TokenViews, string) {
	if len(ws.strToks) > ws.dirtyStrToks {
		ws.dirtyStrToks = len(ws.strToks)
	}
	strToks := ws.strToks[:0]
	strHashes := ws.strHashes[:0]
	strKeys := ws.strKeys[:0]
	tokSpans := ws.tokSpans[:0]
	ws.candIdxs = ws.candIdxs[:0]
	ws.candFlags = ws.candFlags[:0]
	ws.commaBreaks = ws.commaBreaks[:0]

	if raw == "" {
		ws.strToks = strToks
		ws.strHashes = strHashes
		ws.strKeys = strKeys
		ws.tokSpans = tokSpans
		return TokenViews{
			Stripped:    strToks,
			CommaBreaks: ws.commaBreaks,
		}, raw
	}

	strBuf := ws.strBuf
	if cap(strBuf) < len(raw) {
		strBuf = make([]byte, len(raw))
	} else {
		strBuf = strBuf[:cap(strBuf)]
	}
	strLen := 0

	prevWasSlowTu := false
	var viewFlags uint32
	var longTokMask uint64
	singleObfRun := 0
	singleObfLetters := 0

	for bytePos := 0; bytePos < len(raw); {
		b := raw[bytePos]
		if b == ' ' {
			bytePos++
			continue
		}
		var (
			wordStart   int
			firstByte   byte
			wStrStart   int
			wFlags      uint8
			wKey64      uint64
			wLetterBits uint32
			wTelexHit   uint32
			wPrevBit    uint32
			wPrevByte   byte
			wRepeatRun  int
			wHasRepeat2 bool
			wRuneCount  int
			enterMixed  bool
		)
		if b < utf8.RuneSelf {
			if b >= 'a' && b <= 'z' {
				if bytePos+8 <= len(raw) {
					word := binary.LittleEndian.Uint64(unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(unsafe.StringData(raw)), bytePos)), 8))
					bad := (word | (word + 0x0505050505050505) | (((word | 0x8080808080808080) - 0x6161616161616161) ^ 0x8080808080808080)) & 0x8080808080808080
					if bad != 0 {
						wordLen := bits.TrailingZeros64(bad) >> 3
						wordEnd := bytePos + wordLen
						isSpace := wordEnd < len(raw) && raw[wordEnd] == ' '
						isEOF := wordEnd == len(raw)
						delimKind := fastDelimNone
						canFastEmit := isSpace || isEOF
						if !canFastEmit {
							delimKind, canFastEmit = checkNonSpaceFastDelim(raw, wordEnd)
						}
						if canFastEmit {
							finalKey := word & ((uint64(1) << (uint(wordLen) * 8)) - 1)
							finalHash := hashWord64(finalKey, wordLen)
							strTok := raw[bytePos:wordEnd]
							if wordLen >= 2 {
								pairMask := (uint64(1) << (uint(wordLen-1) * 8)) - 1
								diff := finalKey ^ (finalKey >> 8)
								eqMask := ^((diff & 0x7f7f7f7f7f7f7f7f) + 0x7f7f7f7f7f7f7f7f) &^ diff & 0x8080808080808080 & pairMask
								if (eqMask & (eqMask >> 8)) != 0 {
									viewFlags |= vfStretched
								}
								if wordLen >= 3 && ((eqMask>>(uint(wordLen-2)*8))&0x80) != 0 {
									viewFlags |= vfTrailingRepeat
								}
								if wordLen <= 4 && (teencodeFirstCharMask&(uint32(1)<<(b-'a'))) != 0 {
									strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
								}
								var cFlags uint8
								if eqMask != 0 {
									cFlags |= candFlagRepeat2
								}
								const swarOnes = 0x0101010101010101
								const swarHigh = 0x8080808080808080
								k := finalKey ^ 0x6060606060606060
								dF := k ^ 0x0606060606060606
								dJ := (k ^ 0x0808080808080808) ^ 0x0202020202020202
								dRS := ((k &^ swarOnes) ^ 0x1010101010101010) ^ 0x0202020202020202
								dW := finalKey ^ 0x7777777777777777
								dX := k ^ 0x1818181818181818
								dA := k ^ swarOnes
								dE := (k ^ 0x0404040404040404) ^ swarOnes
								dO := k ^ 0x0f0f0f0f0f0f0f0f
								mAEO := (((dA - swarOnes) &^ dA) | ((dE - swarOnes) &^ dE) | ((dO - swarOnes) &^ dO)) & swarHigh
								mayTelex := (eqMask |
									((((dF - swarOnes) &^ dF) |
										((dJ - swarOnes) &^ dJ) |
										((dRS - swarOnes) &^ dRS) |
										((dW - swarOnes) &^ dW) |
										((dX - swarOnes) &^ dX)) & swarHigh) |
									(mAEO & (mAEO - 1))) != 0
								if mayTelex && isValidVietnameseInitial(rune(strTok[0])) && word64MayHaveTelex(finalKey, len(strTok)) && isPossibleTelexToken(strTok) {
									viewFlags |= vfTelexCandidate
									cFlags |= candFlagTelex
								}
								if cFlags != 0 {
									ws.candIdxs = append(ws.candIdxs, len(strToks))
									ws.candFlags = append(ws.candFlags, cFlags)
								}
								singleObfRun = 0
								singleObfLetters = 0
							} else {
								viewFlags |= vfHasSingleCharTok
								singleObfRun++
								singleObfLetters++
								if singleObfRun >= 4 && singleObfLetters >= 2 {
									viewFlags |= vfSingleCharRun
								}
							}
							prevWasSlowTu = false
							if len(strTok) >= 6 {
								tokIdx := len(strToks)
								if tokIdx < 64 {
									longTokMask |= uint64(1) << uint(tokIdx)
								} else {
									viewFlags |= vfLongTokOverflow
								}
							}
							strToks = append(strToks, strTok)
							strHashes = append(strHashes, finalHash)
							strKeys = append(strKeys, finalKey)
							tokSpans = append(tokSpans, uint64(uint32(bytePos))|(uint64(uint32(wordEnd))<<tokSpanEndShift))
							if isSpace {
								bytePos = wordEnd + 1
							} else if isEOF {
								bytePos = wordEnd
							} else {
								ws.strToks = strToks
								ws.strHashes = strHashes
								ws.strKeys = strKeys
								ws.tokSpans = tokSpans
								bytePos, viewFlags, prevWasSlowTu = applyNonSpaceFastDelim(ws, raw, wordEnd, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wordLen)
								strToks = ws.strToks
								strHashes = ws.strHashes
								strKeys = ws.strKeys
								tokSpans = ws.tokSpans
							}
							continue
						}
						if nextB := raw[wordEnd]; nextB >= 0xC3 {
							var strippedByte byte
							var isUpper bool
							var vSize int
							if nextB == 0xE1 && wordEnd+2 < len(raw) {
								b1 := raw[wordEnd+1]
								b2 := raw[wordEnd+2]
								if uint8(b1-0xBA) <= 1 && b2&0xC0 == 0x80 {
									if val := vnUTF8_3B[(uint(b1-0xBA)<<6)|uint(b2&0x3F)]; val != 0 {
										strippedByte = val & 0x7f
										isUpper = val >= 0x80
										vSize = 3
									}
								}
							} else if uint8(nextB-0xC3) <= 3 && wordEnd+1 < len(raw) {
								b1 := raw[wordEnd+1]
								if b1&0xC0 == 0x80 {
									if val := vnUTF8_2B[(uint(nextB-0xC3)<<6)|uint(b1&0x3F)]; val != 0 {
										strippedByte = val & 0x7f
										isUpper = val >= 0x80
										vSize = 2
									}
								}
							}
							if vSize > 0 {
								wordStart = bytePos
								firstByte = b
								wStrStart = strLen
								if wordLen == 1 {
									strBuf[strLen] = b
									strLen++
									wKey64 = uint64(b)
									wRuneCount = 1
									wPrevByte = b
									wRepeatRun = 1
									wLetterBits = uint32(1) << (b - 'a')
									wPrevBit = wLetterBits
								} else {
									prefixKey := word & ((uint64(1) << (uint(wordLen) * 8)) - 1)
									if strLen+8 <= len(strBuf) {
										binary.LittleEndian.PutUint64(strBuf[strLen:strLen+8], word)
									} else {
										copy(strBuf[strLen:strLen+wordLen], raw[bytePos:wordEnd])
									}
									strLen += wordLen
									wKey64 = prefixKey
									wRuneCount = wordLen
									wPrevByte = byte(prefixKey >> (uint(wordLen-1) * 8))
									wRepeatRun = 1
									for prefixShifted := prefixKey; prefixShifted != 0; prefixShifted >>= 8 {
										prefixIdx := (byte(prefixShifted) - 'a') & 31
										prefixBit := uint32(1) << prefixIdx
										wTelexHit |= (telexPrevMaskByCurr[prefixIdx] & wPrevBit) | (wLetterBits & prefixBit & circumflexLettersMask)
										wLetterBits |= prefixBit
										wPrevBit = prefixBit
									}
									pairMask := (uint64(1) << (uint(wordLen-1) * 8)) - 1
									diff := prefixKey ^ (prefixKey >> 8)
									eqMask := ^((diff & 0x7f7f7f7f7f7f7f7f) + 0x7f7f7f7f7f7f7f7f) &^ diff & 0x8080808080808080 & pairMask
									if eqMask != 0 {
										wHasRepeat2 = true
										if (eqMask & (eqMask >> 8)) != 0 {
											viewFlags |= vfStretched
										}
										for k := wordLen - 2; k >= 0 && raw[bytePos+k] == wPrevByte; k-- {
											wRepeatRun++
										}
									}
								}
								viewFlags |= vfNonASCII
								wFlags = tokFlagLetter | tokFlagNonASCII
								if isUpper {
									wFlags |= tokFlagNeedsAccDecode
								}
								curBit := uint32(1) << (strippedByte - 'a')
								wTelexHit |= (wLetterBits & curBit & circumflexLettersMask) | (wPrevBit & curBit & (1 << ('d' - 'a')))
								wLetterBits |= curBit
								wPrevBit = curBit
								if wRuneCount < 8 {
									wKey64 |= uint64(strippedByte) << (uint(wRuneCount) * 8)
								}
								strBuf[strLen] = strippedByte
								strLen++
								wRuneCount++
								if strippedByte == wPrevByte {
									wRepeatRun++
									wHasRepeat2 = true
									if wRepeatRun >= 2 {
										viewFlags |= vfStretched
									}
								} else {
									wPrevByte = strippedByte
									wRepeatRun = 1
								}
								bytePos = wordEnd + vSize
								enterMixed = true
							}
						}
					}
				}
				if !enterMixed {
					wordStart = bytePos
					firstByte = b
					wLetterBits = uint32(1) << (b - 'a')
					wPrevBit = wLetterBits
					wPrevByte = b
					wRepeatRun = 1
					wKey64 = uint64(b)
					wRuneCount = 1
					bytePos++
					for bytePos < len(raw) {
						c := raw[bytePos]
						if c < 'a' || c > 'z' {
							break
						}
						if wRuneCount < 8 {
							wKey64 |= uint64(c) << (uint(wRuneCount) * 8)
						}
						cIdx := c - 'a'
						cBit := uint32(1) << cIdx
						wTelexHit |= (telexPrevMaskByCurr[cIdx] & wPrevBit) | (wLetterBits & cBit & circumflexLettersMask)
						wLetterBits |= cBit
						wPrevBit = cBit
						if c == wPrevByte {
							wRepeatRun++
							wHasRepeat2 = true
							if wRepeatRun >= 3 {
								viewFlags |= vfStretched
							}
						} else {
							wPrevByte = c
							wRepeatRun = 1
						}
						wRuneCount++
						bytePos++
					}
					isEOF := bytePos == len(raw)
					isSpace := !isEOF && raw[bytePos] == ' '
					delimKind := fastDelimNone
					canFastEmit := isSpace || isEOF
					if !canFastEmit {
						delimKind, canFastEmit = checkNonSpaceFastDelim(raw, bytePos)
					}
					if canFastEmit {
						strTok := raw[wordStart:bytePos]
						var finalKey uint64
						var finalHash uint32
						if wRuneCount <= 8 {
							finalKey = wKey64
							finalHash = hashWord64(finalKey, wRuneCount)
						} else {
							finalHash = hashAutomatonToken(strTok)
						}
						if wRepeatRun >= 2 && wRuneCount >= 3 {
							viewFlags |= vfTrailingRepeat
						}
						var cFlags uint8
						if wHasRepeat2 {
							cFlags |= candFlagRepeat2
						}
						if wRuneCount >= 2 {
							if wRuneCount <= 4 && (teencodeFirstCharMask&(uint32(1)<<(firstByte-'a'))) != 0 {
								strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
							}
							if (wTelexHit != 0 || (wPrevBit&telexEndingMask) != 0) &&
								wLetterBits&asciiVowelMask != 0 && wRuneCount <= 10 &&
								isValidVietnameseInitial(rune(firstByte)) && isPossibleTelexToken(strTok) {
								viewFlags |= vfTelexCandidate
								cFlags |= candFlagTelex
							}
							singleObfRun = 0
							singleObfLetters = 0
						} else {
							viewFlags |= vfHasSingleCharTok
							singleObfRun++
							singleObfLetters++
							if singleObfRun >= 4 && singleObfLetters >= 2 {
								viewFlags |= vfSingleCharRun
							}
						}
						if cFlags != 0 {
							ws.candIdxs = append(ws.candIdxs, len(strToks))
							ws.candFlags = append(ws.candFlags, cFlags)
						}
						prevWasSlowTu = false
						if len(strTok) >= 6 {
							tokIdx := len(strToks)
							if tokIdx < 64 {
								longTokMask |= uint64(1) << uint(tokIdx)
							} else {
								viewFlags |= vfLongTokOverflow
							}
						}
						strToks = append(strToks, strTok)
						strHashes = append(strHashes, finalHash)
						strKeys = append(strKeys, finalKey)
						tokSpans = append(tokSpans, uint64(uint32(wordStart))|(uint64(uint32(bytePos))<<tokSpanEndShift))
						if isSpace {
							bytePos++
						} else if !isEOF {
							ws.strToks = strToks
							ws.strHashes = strHashes
							ws.strKeys = strKeys
							ws.tokSpans = tokSpans
							bytePos, viewFlags, prevWasSlowTu = applyNonSpaceFastDelim(ws, raw, bytePos, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wRuneCount)
							strToks = ws.strToks
							strHashes = ws.strHashes
							strKeys = ws.strKeys
							tokSpans = ws.tokSpans
						}
						continue
					}
					wStrStart = strLen
					wFlags = tokFlagLetter
					copy(strBuf[strLen:strLen+wRuneCount], raw[wordStart:bytePos])
					strLen += wRuneCount
					if wRuneCount > 8 {
						wKey64 = 0
					}
					enterMixed = true
				}
			} else if b >= 'A' && b <= 'Z' {
				wordStart = bytePos
				firstByte = b | 0x20
				idx := firstByte - 'a'
				curBit := uint32(1) << idx
				wKey64 = uint64(firstByte)
				wLetterBits = curBit
				wPrevBit = curBit
				wPrevByte = firstByte
				wRepeatRun = 1
				wStrStart = strLen
				wFlags = tokFlagLetter | tokFlagNeedsAccDecode
				strBuf[strLen] = firstByte
				strLen++
				wRuneCount = 1
				bytePos++
				enterMixed = true
			}
		} else if strippedByte, isUpper, vSize := lookupVietnameseUTF8(raw, bytePos); vSize > 0 {
			viewFlags |= vfNonASCII
			wordStart = bytePos
			firstByte = strippedByte
			wLetterBits = uint32(1) << (strippedByte - 'a')
			wPrevBit = wLetterBits
			wKey64 = uint64(strippedByte)
			wPrevByte = strippedByte
			wRepeatRun = 1
			wStrStart = strLen
			wFlags = tokFlagLetter | tokFlagNonASCII
			if isUpper {
				wFlags |= tokFlagNeedsAccDecode
			}
			strBuf[strLen] = strippedByte
			strLen++
			wRuneCount = 1
			bytePos += vSize
			enterMixed = true
		}

		if enterMixed {
			for bytePos < len(raw) {
				c := raw[bytePos]
				if c < utf8.RuneSelf {
					cLower := c | 0x20
					if cLower >= 'a' && cLower <= 'z' {
						if c < 'a' {
							wFlags |= tokFlagNeedsAccDecode
						}
						if wRuneCount < 8 {
							wKey64 |= uint64(cLower) << (uint(wRuneCount) * 8)
						}
						strBuf[strLen] = cLower
						strLen++
						wRuneCount++
						cIdx := cLower - 'a'
						cBit := uint32(1) << cIdx
						wTelexHit |= (telexPrevMaskByCurr[cIdx] & wPrevBit) | (wLetterBits & cBit & circumflexLettersMask)
						wLetterBits |= cBit
						wPrevBit = cBit
						if cLower == wPrevByte {
							wRepeatRun++
							wHasRepeat2 = true
							if wRepeatRun >= 3 {
								viewFlags |= vfStretched
							}
						} else {
							wPrevByte = cLower
							wRepeatRun = 1
						}
						bytePos++
						continue
					}
					break
				}
				var strippedByte byte
				var isUpper bool
				var vSize int
				if c == 0xE1 && bytePos+2 < len(raw) {
					b1 := raw[bytePos+1]
					b2 := raw[bytePos+2]
					if uint8(b1-0xBA) <= 1 && b2&0xC0 == 0x80 {
						if val := vnUTF8_3B[(uint(b1-0xBA)<<6)|uint(b2&0x3F)]; val != 0 {
							strippedByte = val & 0x7f
							isUpper = val >= 0x80
							vSize = 3
						}
					}
				} else if uint8(c-0xC3) <= 3 && bytePos+1 < len(raw) {
					b1 := raw[bytePos+1]
					if b1&0xC0 == 0x80 {
						if val := vnUTF8_2B[(uint(c-0xC3)<<6)|uint(b1&0x3F)]; val != 0 {
							strippedByte = val & 0x7f
							isUpper = val >= 0x80
							vSize = 2
						}
					}
				}
				if vSize == 0 {
					break
				}
				viewFlags |= vfNonASCII
				wFlags |= tokFlagNonASCII
				if isUpper {
					wFlags |= tokFlagNeedsAccDecode
				}
				curBit := uint32(1) << (strippedByte - 'a')
				wTelexHit |= (wLetterBits & curBit & circumflexLettersMask) | (wPrevBit & curBit & (1 << ('d' - 'a')))
				wLetterBits |= curBit
				wPrevBit = curBit
				if wRuneCount < 8 {
					wKey64 |= uint64(strippedByte) << (uint(wRuneCount) * 8)
				}
				strBuf[strLen] = strippedByte
				strLen++
				wRuneCount++
				if strippedByte == wPrevByte {
					wRepeatRun++
					wHasRepeat2 = true
					if wRepeatRun >= 2 {
						viewFlags |= vfStretched
					}
				} else {
					wPrevByte = strippedByte
					wRepeatRun = 1
				}
				bytePos += vSize
			}

			isEOF := bytePos == len(raw)
			isSpace := !isEOF && raw[bytePos] == ' '
			delimKind := fastDelimNone
			canFastEmit := isSpace || isEOF
			if !canFastEmit {
				delimKind, canFastEmit = checkNonSpaceFastDelim(raw, bytePos)
			}
			if canFastEmit {
				strTok := unsafeBytesToString(strBuf[wStrStart:strLen])
				var finalKey uint64
				var finalHash uint32
				if len(strTok) <= 8 {
					finalKey = wKey64
					finalHash = hashWord64(finalKey, len(strTok))
				} else {
					finalHash = hashAutomatonToken(strTok)
				}
				span := packTokenSpan(wordStart, bytePos, wFlags)
				if len(strTok) >= 3 && (wRepeatRun >= 3 || (wRepeatRun == 2 && (wFlags&tokFlagNonASCII == 0 || hasIdenticalLastTwoRunes(raw, span)))) {
					viewFlags |= vfTrailingRepeat
				}
				if wFlags&tokFlagNonASCII != 0 && len(strTok) == 2 && strTok[0] == 't' && strTok[1] == 'u' {
					if isSlowTuSpan(raw, span) {
						if prevWasSlowTu {
							viewFlags |= vfSlowTuRun
						}
						prevWasSlowTu = true
					} else {
						prevWasSlowTu = false
					}
				} else {
					prevWasSlowTu = false
				}
				if len(strTok) >= 2 && len(strTok) <= 4 && (teencodeFirstCharMask&(uint32(1)<<(firstByte-'a'))) != 0 {
					if finalKey != teencodeKeyMun {
						strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
					} else if wFlags&tokFlagNonASCII == 0 || !isAccentedMunSpan(raw, span) {
						strTok, finalHash, finalKey = "muon", teencodeHashMuon, teencodeKeyMuon
					}
				}
				var cFlags uint8
				if wHasRepeat2 {
					cFlags |= candFlagRepeat2
				}
				if wFlags&tokFlagNonASCII == 0 {
					if (wTelexHit != 0 || (wPrevBit&telexEndingMask) != 0) &&
						wLetterBits&asciiVowelMask != 0 && wRuneCount >= 2 && wRuneCount <= 10 &&
						isValidVietnameseInitial(rune(firstByte)) && isPossibleTelexToken(strTok) {
						viewFlags |= vfTelexCandidate
						cFlags |= candFlagTelex
					}
				} else if wFlags&tokFlagDigit == 0 && wLetterBits&asciiVowelMask != 0 &&
					wRuneCount >= 2 && wRuneCount <= 10 && isValidVietnameseInitial(rune(firstByte)) &&
					(wTelexHit != 0 || (wLetterBits&telexExplicitKeyMask) != 0 || (wPrevBit&telexToneEndingMask) != 0) {
					viewFlags |= vfTelexCandidate
					cFlags |= candFlagTelex
				}
				if cFlags != 0 {
					ws.candIdxs = append(ws.candIdxs, len(strToks))
					ws.candFlags = append(ws.candFlags, cFlags)
				}
				if wRuneCount == 1 {
					viewFlags |= vfHasSingleCharTok
					singleObfRun++
					singleObfLetters++
					if singleObfRun >= 4 && singleObfLetters >= 2 {
						viewFlags |= vfSingleCharRun
					}
				} else {
					singleObfRun = 0
					singleObfLetters = 0
				}
				if len(strTok) >= 6 || (span&tokSpanNonASCII != 0 && len(strTok) >= 5) {
					tokIdx := len(strToks)
					if tokIdx < 64 {
						longTokMask |= uint64(1) << uint(tokIdx)
					} else {
						viewFlags |= vfLongTokOverflow
					}
				}
				strToks = append(strToks, strTok)
				strHashes = append(strHashes, finalHash)
				strKeys = append(strKeys, finalKey)
				tokSpans = append(tokSpans, span)
				if isSpace {
					bytePos++
				} else if !isEOF {
					ws.strToks = strToks
					ws.strHashes = strHashes
					ws.strKeys = strKeys
					ws.tokSpans = tokSpans
					bytePos, viewFlags, prevWasSlowTu = applyNonSpaceFastDelim(ws, raw, bytePos, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wRuneCount)
					strToks = ws.strToks
					strHashes = ws.strHashes
					strKeys = ws.strKeys
					tokSpans = ws.tokSpans
				}
				continue
			}

			openSlow := lazySlowToken{
				strStart:   wStrStart,
				rawStart:   wordStart,
				prevRune:   rune(wPrevByte),
				firstRune:  rune(firstByte),
				repeatRun:  wRepeatRun,
				runeCount:  wRuneCount,
				letterBits: wLetterBits,
				telexHit:   wTelexHit,
				prevBit:    wPrevBit,
				key64:      wKey64,
				flags:      wFlags,
				hasRepeat2: wHasRepeat2,
			}
			if wRuneCount > 8 {
				openSlow.key64 = 0
			}
			ws.strToks = strToks
			ws.strHashes = strHashes
			ws.strKeys = strKeys
			ws.tokSpans = tokSpans
			res := tokenizeLazySlowRun(ws, raw, keepSentenceBreaks, lazySlowRunState{
				strBuf:            strBuf,
				strLen:            strLen,
				bytePos:           bytePos,
				viewFlags:         viewFlags,
				longTokMask:       longTokMask,
				singleObfRun:      singleObfRun,
				singleObfLetters:  singleObfLetters,
				prevWasSlowTu:     prevWasSlowTu,
				alreadyNormalized: alreadyNormalized,
			}, openSlow, true)
			if res.needsNFKC {
				if len(ws.strToks) > ws.dirtyStrToks {
					ws.dirtyStrToks = len(ws.strToks)
				}
				ws.strBuf = res.strBuf[:0]
				return tokenizeLazyCore(ws, norm.NFKC.String(raw), keepSentenceBreaks, true)
			}
			strBuf = res.strBuf
			strLen = res.strLen
			bytePos = res.bytePos
			viewFlags = res.viewFlags
			longTokMask = res.longTokMask
			singleObfRun = res.singleObfRun
			singleObfLetters = res.singleObfLetters
			prevWasSlowTu = res.prevWasSlowTu
			alreadyNormalized = res.alreadyNormalized
			strToks = ws.strToks
			strHashes = ws.strHashes
			strKeys = ws.strKeys
			tokSpans = ws.tokSpans
			continue
		}

		ws.strToks = strToks
		ws.strHashes = strHashes
		ws.strKeys = strKeys
		ws.tokSpans = tokSpans
		res := tokenizeLazySlowRun(ws, raw, keepSentenceBreaks, lazySlowRunState{
			strBuf:            strBuf,
			strLen:            strLen,
			bytePos:           bytePos,
			viewFlags:         viewFlags,
			longTokMask:       longTokMask,
			singleObfRun:      singleObfRun,
			singleObfLetters:  singleObfLetters,
			prevWasSlowTu:     prevWasSlowTu,
			alreadyNormalized: alreadyNormalized,
		}, lazySlowToken{strStart: strLen}, false)
		if res.needsNFKC {
			if len(ws.strToks) > ws.dirtyStrToks {
				ws.dirtyStrToks = len(ws.strToks)
			}
			ws.strBuf = res.strBuf[:0]
			return tokenizeLazyCore(ws, norm.NFKC.String(raw), keepSentenceBreaks, true)
		}
		strBuf = res.strBuf
		strLen = res.strLen
		bytePos = res.bytePos
		viewFlags = res.viewFlags
		longTokMask = res.longTokMask
		singleObfRun = res.singleObfRun
		singleObfLetters = res.singleObfLetters
		prevWasSlowTu = res.prevWasSlowTu
		alreadyNormalized = res.alreadyNormalized
		strToks = ws.strToks
		strHashes = ws.strHashes
		strKeys = ws.strKeys
		tokSpans = ws.tokSpans
	}

	ws.strBuf = strBuf[:strLen]
	ws.strToks = strToks
	ws.strHashes = strHashes
	ws.strKeys = strKeys
	ws.tokSpans = tokSpans
	return TokenViews{
		Stripped:              strToks,
		CommaBreaks:           ws.commaBreaks,
		HasNonASCII:           viewFlags&vfNonASCII != 0,
		HasObfuscationSep:     viewFlags&vfObfSep != 0,
		HasStretched:          viewFlags&vfStretched != 0,
		HasLeetCandidate:      viewFlags&vfLeetCandidate != 0,
		HasInlineLeetSym:      viewFlags&vfInlineLeetSym != 0,
		HasSingleCharRun:      viewFlags&vfSingleCharRun != 0,
		HasCensorMask:         viewFlags&vfCensorMask != 0,
		HasTelexCandidate:     viewFlags&vfTelexCandidate != 0,
		HasVNICandidate:       viewFlags&vfVNICandidate != 0,
		HasSlowTuRun:          viewFlags&vfSlowTuRun != 0,
		hasTrailingRepeat:     viewFlags&vfTrailingRepeat != 0,
		hasMixedAlnum:         viewFlags&vfMixedAlnum != 0,
		hasTripleSlash:        viewFlags&vfTripleSlash != 0,
		hasSpacedSym:          viewFlags&vfSpacedSym != 0,
		hasNonLowerInStripped: viewFlags&vfNonLowerInStripped != 0,
		hasLeadingDigitAlnum:  viewFlags&vfLeadingDigitAlnum != 0,
		hasTrailingDigitAlnum: viewFlags&vfTrailingDigitAlnum != 0,
		hasLongTokOverflow:    viewFlags&vfLongTokOverflow != 0,
		hasSingleCharTok:      viewFlags&vfHasSingleCharTok != 0,
		longTokMask:           longTokMask,
	}, raw
}

func word64MayHaveTelex(key64 uint64, wordLen int) bool {
	if wordLen < 2 || wordLen > 10 {
		return false
	}
	var letterBits uint32
	var prevBit uint32
	shifted := key64
	for idx := 0; idx < wordLen; idx++ {
		ch := byte(shifted)
		shifted >>= 8
		cIdx := ch - 'a'
		curBit := uint32(1) << cIdx
		if (telexPrevMaskByCurr[cIdx]&prevBit)|(letterBits&curBit&circumflexLettersMask) != 0 {
			return (letterBits|curBit)&asciiVowelMask != 0 || hasVowelTail64(shifted, wordLen-idx-1)
		}
		letterBits |= curBit
		prevBit = curBit
	}
	return letterBits&asciiVowelMask != 0 && (prevBit&telexEndingMask) != 0
}

func hasVowelTail64(rest uint64, remain int) bool {
	for idx := 0; idx < remain; idx++ {
		ch := byte(rest)
		rest >>= 8
		if asciiVowelMask&(uint32(1)<<(ch-'a')) != 0 {
			return true
		}
	}
	return false
}

func hasCandOverlapInRange(candIdxs []int, lo, hi int) bool {
	if len(candIdxs) <= 8 {
		for _, idx := range candIdxs {
			if idx >= lo {
				return idx <= hi
			}
		}
		return false
	}
	l, r := 0, len(candIdxs)
	for l < r {
		mid := int(uint(l+r) >> 1)
		if candIdxs[mid] < lo {
			l = mid + 1
		} else {
			r = mid
		}
	}
	return l < len(candIdxs) && candIdxs[l] <= hi
}
