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
	viewFlagNonASCII uint32 = 1 << iota
	viewFlagObfuscationSeparator
	viewFlagStretched
	viewFlagLeetCandidate
	viewFlagInlineLeetSymbol
	viewFlagCensorMask
	viewFlagTelexCandidate
	viewFlagVNICandidate
	viewFlagSingleCharRun
	viewFlagSlowTuRun
	viewFlagTrailingRepeat
	viewFlagMixedAlnum
	viewFlagTripleSlash
	viewFlagSpacedSymbol
	viewFlagNonLowerInStripped
	viewFlagLeadingDigitAlnum
	viewFlagTrailingDigitAlnum
	viewFlagLongTokenOverflow
	viewFlagHasSingleCharToken
	viewFlagHasSingleCharLetter
	viewFlagDoubleLetter
	viewFlagHasShortPiece
)

const (
	asciiDelimNone uint8 = iota
	asciiDelimSpace
	asciiDelimNewline
	asciiDelimComma
	asciiDelimBreakAfterSpace
	asciiDelimBreakSymbolAfterSpace
	asciiDelimPlainAfterSpace
)

var asciiDelimTable = [128]uint8{
	' ':  asciiDelimSpace,
	'\t': asciiDelimSpace,
	'\v': asciiDelimSpace,
	'\f': asciiDelimSpace,
	'\n': asciiDelimNewline,
	'\r': asciiDelimNewline,
	',':  asciiDelimComma,
	'.':  asciiDelimBreakAfterSpace,
	';':  asciiDelimBreakAfterSpace,
	':':  asciiDelimBreakAfterSpace,
	'!':  asciiDelimBreakSymbolAfterSpace,
	'?':  asciiDelimBreakSymbolAfterSpace,
	'(':  asciiDelimPlainAfterSpace,
	')':  asciiDelimPlainAfterSpace,
	']':  asciiDelimPlainAfterSpace,
	'}':  asciiDelimPlainAfterSpace,
	'"':  asciiDelimPlainAfterSpace,
	'\'': asciiDelimPlainAfterSpace,
	'-':  asciiDelimPlainAfterSpace,
}

func checkNonSpaceDelim(raw string, pos int) (uint8, bool) {
	ch := raw[pos]
	if ch >= utf8.RuneSelf {
		return asciiDelimNone, false
	}
	kind := asciiDelimTable[ch]
	if kind == asciiDelimNone {
		return asciiDelimNone, false
	}
	if kind <= asciiDelimNewline {
		return kind, true
	}
	if pos+1 == len(raw) || raw[pos+1] == ' ' || raw[pos+1] == '\n' || raw[pos+1] == '\r' {
		return kind, true
	}
	return asciiDelimNone, false
}

func isShortSpacedSymbolField(raw string, pos int) bool {
	count := 1
	for left := pos; left > 0; {
		if raw[left-1] < utf8.RuneSelf {
			c := raw[left-1]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' {
				break
			}
			left--
		} else {
			r, size := utf8.DecodeLastRuneInString(raw[:left])
			if unicode.IsSpace(r) {
				break
			}
			left -= size
		}
		count++
		if count > 2 {
			return false
		}
	}
	for right := pos + 1; right < len(raw); {
		if raw[right] < utf8.RuneSelf {
			c := raw[right]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' {
				break
			}
			right++
		} else {
			r, size := utf8.DecodeRuneInString(raw[right:])
			if unicode.IsSpace(r) {
				break
			}
			right += size
		}
		count++
		if count > 2 {
			return false
		}
	}
	return true
}

func growLazyTokenSlices(
	strippedTokens []string,
	strHashes []uint32,
	strKeys []uint64,
	tokSpans []uint64,
	tokCount int,
) ([]string, []uint32, []uint64, []uint64) {
	newCap := cap(strippedTokens) * 2
	if newCap < 48 {
		newCap = 48
	}
	if newCap <= tokCount {
		newCap = tokCount + 16
	}
	nextToks := make([]string, newCap)
	copy(nextToks, strippedTokens[:tokCount])
	nextHashes := make([]uint32, newCap)
	copy(nextHashes, strHashes[:tokCount])
	nextKeys := make([]uint64, newCap)
	copy(nextKeys, strKeys[:tokCount])
	nextSpans := make([]uint64, newCap)
	copy(nextSpans, tokSpans[:tokCount])
	return nextToks, nextHashes, nextKeys, nextSpans
}

func applyNonSpaceDelim(
	ws *scanWorkspace,
	raw string,
	pos int,
	delimKind uint8,
	keepSentenceBreaks bool,
	viewFlags uint32,
	prevWasSlowTu bool,
	wordLen int,
	tokCount int,
) (int, uint32, bool, bool) {
	if delimKind == asciiDelimSpace {
		return pos + 1, viewFlags, prevWasSlowTu, true
	}
	if delimKind == asciiDelimComma {
		if keepSentenceBreaks {
			recordWorkspaceCommaBreakAt(ws, tokCount)
		}
		pos++
		if pos < len(raw) && raw[pos] == ' ' {
			pos++
		}
		return pos, viewFlags, prevWasSlowTu, false
	}
	if delimKind == asciiDelimBreakSymbolAfterSpace && wordLen == 1 {
		viewFlags |= viewFlagSpacedSymbol
	}
	if keepSentenceBreaks && delimKind != asciiDelimPlainAfterSpace {
		recordWorkspaceSentenceBreakAt(ws, tokCount)
		prevWasSlowTu = false
	}
	pos++
	if delimKind != asciiDelimNewline && pos < len(raw) && raw[pos] == ' ' {
		pos++
	}
	return pos, viewFlags, prevWasSlowTu, delimKind <= asciiDelimNewline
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

type deferredTokenState struct {
	strStart    int
	rawStart    int
	prevRune    rune
	prevAccRune rune
	firstRune   rune
	repeatRun   int
	runeCount   int
	letterBits  uint32
	telexHit    uint32
	prevBit     uint32
	key64       uint64
	flags       uint8
	hasRepeat2  bool
}

func emitDeferredToken(
	ws *scanWorkspace,
	raw string,
	strippedBuf []byte,
	strLen int,
	tokRawEnd int,
	slow *deferredTokenState,
	viewFlags uint32,
	longTokenMask uint64,
	shortPieceMask uint64,
	singleObfRun, singleObfLetters int,
	prevWasSlowTu bool,
	gapOnlyWhitespace bool,
) (uint32, uint64, uint64, int, int, bool) {
	strTok := unsafeBytesToString(strippedBuf[slow.strStart:strLen])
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
		viewFlags |= viewFlagTrailingRepeat
	}
	if slow.flags&tokFlagNonASCII != 0 && len(strTok) == 2 && strTok[0] == 't' && strTok[1] == 'u' {
		if isSlowTuSpan(raw, span) {
			if prevWasSlowTu {
				viewFlags |= viewFlagSlowTuRun
			}
			prevWasSlowTu = true
		} else {
			prevWasSlowTu = false
		}
	} else {
		prevWasSlowTu = false
	}
	origKey := finalKey
	if len(strTok) >= 2 && len(strTok) <= 4 && uint32(strTok[0]-'a') < 26 && (teencodeFirstCharMask&(uint32(1)<<(strTok[0]-'a'))) != 0 {
		if finalKey != teencodeKeyMun {
			strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
		} else if slow.flags&tokFlagNonASCII == 0 || !isAccentedMunSpan(raw, span) {
			strTok, finalHash, finalKey = "muon", teencodeHashMuon, teencodeKeyMuon
		}
	}
	tokIdx := len(ws.strippedTokens)
	if (len(strTok) <= 2 && isAllASCIILower(strTok)) || origKey == teencodeKeyKh {
		viewFlags |= viewFlagHasShortPiece
		if tokIdx < 64 {
			shortPieceMask |= uint64(1) << uint(tokIdx)
		}
	}
	if len(strTok) == 1 {
		viewFlags |= viewFlagHasSingleCharToken
		if strTok[0] >= 'a' && strTok[0] <= 'z' {
			viewFlags |= viewFlagHasSingleCharLetter
		}
	} else if len(strTok) >= 6 || (span&tokSpanNonASCII != 0 && len(strTok) >= 5) {
		if tokIdx < 64 {
			longTokenMask |= uint64(1) << uint(tokIdx)
		} else {
			viewFlags |= viewFlagLongTokenOverflow
		}
	}
	if gapOnlyWhitespace && tokIdx > 0 {
		ws.tokSpans[tokIdx-1] |= tokSpanSpaceAfter
	}
	if tokIdx >= min(cap(ws.strippedTokens), min(cap(ws.strHashes), min(cap(ws.strKeys), cap(ws.tokSpans)))) {
		ws.strippedTokens, ws.strHashes, ws.strKeys, ws.tokSpans = growLazyTokenSlices(ws.strippedTokens, ws.strHashes, ws.strKeys, ws.tokSpans, tokIdx)
	}
	ws.strippedTokens = ws.strippedTokens[:tokIdx+1]
	ws.strHashes = ws.strHashes[:tokIdx+1]
	ws.strKeys = ws.strKeys[:tokIdx+1]
	ws.tokSpans = ws.tokSpans[:tokIdx+1]
	ws.strippedTokens[tokIdx] = strTok
	ws.strHashes[tokIdx] = finalHash
	ws.strKeys[tokIdx] = finalKey
	ws.tokSpans[tokIdx] = span

	var candidateFlags uint8
	if slow.hasRepeat2 {
		candidateFlags |= candFlagRepeat2
		viewFlags |= viewFlagDoubleLetter
	}
	if slow.flags&tokFlagDigit != 0 {
		candidateFlags |= candFlagDigit
		if slow.flags&tokFlagLeetDigit != 0 {
			candidateFlags |= candFlagLeetDigit
		}
	}
	if slow.flags&(tokFlagLetter|tokFlagDigit) == (tokFlagLetter | tokFlagDigit) {
		viewFlags |= viewFlagMixedAlnum
		candidateFlags |= candFlagMixedAlnum
		if len(strTok) >= 2 {
			if strTok[0] >= '0' && strTok[0] <= '9' {
				candidateFlags |= candFlagLeadingDigit
				viewFlags |= viewFlagLeadingDigitAlnum
			}
			if strTok[len(strTok)-1] >= '0' && strTok[len(strTok)-1] <= '9' {
				candidateFlags |= candFlagTrailingDigit
				viewFlags |= viewFlagTrailingDigitAlnum
			}
		}
		if slow.flags&tokFlagLeetDigit != 0 {
			viewFlags |= viewFlagLeetCandidate
		}
		if viewFlags&viewFlagVNICandidate == 0 && slow.flags&tokFlagZero == 0 && slow.letterBits&asciiVowelMask != 0 &&
			slow.runeCount >= 2 && slow.runeCount <= 10 &&
			slow.firstRune >= 'a' && slow.firstRune <= 'z' && isValidVietnameseInitial(slow.firstRune) {
			viewFlags |= viewFlagVNICandidate
		}
	} else if slow.flags&tokFlagDigit == 0 && slow.letterBits&asciiVowelMask != 0 &&
		slow.runeCount >= 2 && slow.runeCount <= 10 &&
		isValidVietnameseInitial(slow.firstRune) {
		if slow.flags&tokFlagNonASCII == 0 {
			if (slow.telexHit != 0 || (slow.prevBit&telexEndingMask) != 0) && isPossibleTelexToken(strTok) {
				viewFlags |= viewFlagTelexCandidate
				candidateFlags |= candFlagTelex
			}
		} else if slow.telexHit != 0 || (slow.letterBits&telexExplicitKeyMask) != 0 || (slow.prevBit&telexToneEndingMask) != 0 {
			viewFlags |= viewFlagTelexCandidate
			candidateFlags |= candFlagTelex
		}
	}
	if candidateFlags != 0 {
		ws.candidateIndices = append(ws.candidateIndices, tokIdx)
		ws.candidateFlags = append(ws.candidateFlags, candidateFlags)
	}
	if slow.runeCount == 1 && slow.flags&(tokFlagLetter|tokFlagDigit) != 0 {
		singleObfRun++
		if slow.flags&tokFlagLetter != 0 {
			singleObfLetters++
		}
		if singleObfRun >= 4 && singleObfLetters >= 2 {
			viewFlags |= viewFlagSingleCharRun
		}
	} else {
		singleObfRun = 0
		singleObfLetters = 0
	}
	*slow = deferredTokenState{strStart: strLen}
	return viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu
}

func isASCIIWordStartByte(b byte) bool {
	if b < utf8.RuneSelf {
		lower := b | 0x20
		return (lower >= 'a' && lower <= 'z') || (b >= '0' && b <= '9')
	}
	return uint8(b-0xC3) <= 3 || b == 0xE1
}

type deferredScanState struct {
	strippedBuf       []byte
	strLen            int
	bytePos           int
	viewFlags         uint32
	longTokenMask     uint64
	shortPieceMask    uint64
	singleObfRun      int
	singleObfLetters  int
	prevWasSlowTu     bool
	gapOnlyWhitespace bool
	alreadyNormalized bool
	needsNFKC         bool
}

func scanDeferredGeneralRun(
	ws *scanWorkspace,
	raw string,
	keepSentenceBreaks bool,
	state deferredScanState,
	slow deferredTokenState,
	hasOpenToken bool,
) deferredScanState {
	strippedBuf := state.strippedBuf
	strLen := state.strLen
	bytePos := state.bytePos
	viewFlags := state.viewFlags
	longTokenMask := state.longTokenMask
	shortPieceMask := state.shortPieceMask
	singleObfRun := state.singleObfRun
	singleObfLetters := state.singleObfLetters
	prevWasSlowTu := state.prevWasSlowTu
	gapOnlyWhitespace := state.gapOnlyWhitespace
	alreadyNormalized := state.alreadyNormalized

	lastSpace := !hasOpenToken
	prevClass := charClassSpace
	if hasOpenToken {
		prevClass = charClassLetter
	}

	for bytePos < len(raw) {
		b := raw[bytePos]
		if bytePos > state.bytePos && lastSpace && prevClass == charClassSpace && isASCIIWordStartByte(b) {
			break
		}
		if b < utf8.RuneSelf {
			lower := b | 0x20
			if lower >= 'a' && lower <= 'z' {
				if prevClass >= charClassObfSep {
					if prevClass == charClassObfSep {
						viewFlags |= viewFlagObfuscationSeparator
					} else if prevClass == charClassDigitObfSep {
						viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
					} else {
						viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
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
				strippedBuf[strLen] = lower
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
					isHornUPair := lower == 'u' && isVietnameseHornU(slow.prevAccRune)
					if !isHornUPair {
						slow.hasRepeat2 = true
						if slow.repeatRun >= 3 || (slow.repeatRun >= 2 && slow.prevAccRune >= utf8.RuneSelf) {
							viewFlags |= viewFlagStretched
						}
					}
				} else {
					slow.prevRune = rune(lower)
					slow.repeatRun = 1
				}
				slow.prevAccRune = rune(lower)
				bytePos++
				continue
			}
			if b == ' ' {
				if !lastSpace {
					viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitDeferredToken(
						ws, raw, strippedBuf, strLen, bytePos, &slow, viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
					)
					lastSpace = true
					gapOnlyWhitespace = true
				}
				prevClass = charClassSpace
				bytePos++
				continue
			}
			if b >= '0' && b <= '9' {
				viewFlags |= viewFlagNonLowerInStripped
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(b) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strippedBuf[strLen] = b
				strLen++
				lastSpace = false
				r := rune(b)
				if isLeetDigit(r) {
					if prevClass == charClassObfSep {
						viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
					} else if prevClass == charClassLeetSym {
						viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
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
				slow.prevAccRune = 0
				slow.repeatRun = 0
				bytePos++
				continue
			}

			curPos := bytePos
			bytePos++
			r := rune(b)
			if b == '/' {
				if viewFlags&viewFlagTripleSlash == 0 && curPos+2 < len(raw) && raw[curPos+1] == '/' && raw[curPos+2] == '/' {
					viewFlags |= viewFlagTripleSlash
				}
			} else if (b == '*' || b == '?' || b == '@' || b == '$' || b == '!') &&
				viewFlags&viewFlagSpacedSymbol == 0 && isShortSpacedSymbolField(raw, curPos) {
				viewFlags |= viewFlagSpacedSymbol
			}
			isWS := b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
			if !lastSpace {
				viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitDeferredToken(
					ws, raw, strippedBuf, strLen, curPos, &slow, viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
				)
				lastSpace = true
				gapOnlyWhitespace = isWS
			} else if !isWS {
				gapOnlyWhitespace = false
			}
			if b == '*' || b == '?' {
				if isCensorMaskRuneAt(raw, curPos, r, prevClass) {
					viewFlags |= viewFlagCensorMask
				}
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if b == ',' {
					tokCount := len(ws.strippedTokens)
					if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
						ws.commaBreaks = append(ws.commaBreaks, tokCount)
					}
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					recordWorkspaceSentenceBreak(ws)
					prevWasSlowTu = false
				}
			}
			if (b == '@' || b == '$' || b == '!') && isActiveInlineLeetSymbol(raw, curPos, r) {
				if prevClass == charClassLetter || prevClass == charClassLeetDigit || singleObfRun >= 1 {
					viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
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
		if entry, utf8Size := lookupVietnameseUTF8Entry(raw, bytePos); utf8Size > 0 {
			bytePos += utf8Size
			viewFlags |= viewFlagNonASCII
			slow.flags |= tokFlagNonASCII | tokFlagLetter
			if raw[curPos] != entry.utf8Bytes[0] || raw[curPos+1] != entry.utf8Bytes[1] || (utf8Size == 3 && raw[curPos+2] != entry.utf8Bytes[2]) {
				slow.flags |= tokFlagNeedsAccDecode
			}
			if prevClass >= charClassObfSep {
				if prevClass == charClassObfSep {
					viewFlags |= viewFlagObfuscationSeparator
				} else if prevClass == charClassDigitObfSep {
					viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
				} else {
					viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
				}
			}
			prevClass = charClassLetter
			curBit := uint32(1) << (entry.stripped - 'a')
			slow.telexHit |= (slow.letterBits & curBit & circumflexLettersMask) | (slow.prevBit & curBit & (1 << ('d' - 'a')))
			slow.letterBits |= curBit
			slow.prevBit = curBit
			strRune := rune(entry.stripped)
			if strRune == slow.prevRune {
				slow.repeatRun++
				slow.hasRepeat2 = true
				if slow.repeatRun >= 2 {
					viewFlags |= viewFlagStretched
				}
			} else {
				slow.prevRune = strRune
				slow.repeatRun = 1
			}
			slow.prevAccRune = entry.lower
			if slow.runeCount == 0 {
				slow.firstRune = strRune
				slow.rawStart = curPos
			}
			curByteLen := strLen - slow.strStart
			if curByteLen < 8 {
				slow.key64 |= uint64(entry.stripped) << (uint(curByteLen) * 8)
			} else {
				slow.key64 = 0
			}
			strippedBuf[strLen] = entry.stripped
			strLen++
			lastSpace = false
			slow.runeCount++
			continue
		}

		r, size := utf8.DecodeRuneInString(raw[bytePos:])
		bytePos += size

		if entry, ok := lookupVietnameseEntry(r); ok {
			viewFlags |= viewFlagNonASCII
			slow.flags |= tokFlagNonASCII | tokFlagLetter
			if r != entry.lower {
				slow.flags |= tokFlagNeedsAccDecode
			}
			if prevClass >= charClassObfSep {
				if prevClass == charClassObfSep {
					viewFlags |= viewFlagObfuscationSeparator
				} else if prevClass == charClassDigitObfSep {
					viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
				} else {
					viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
				}
			}
			prevClass = charClassLetter
			curBit := uint32(1) << (entry.stripped - 'a')
			slow.telexHit |= (slow.letterBits & curBit & circumflexLettersMask) | (slow.prevBit & curBit & (1 << ('d' - 'a')))
			slow.letterBits |= curBit
			slow.prevBit = curBit
			strRune := rune(entry.stripped)
			if strRune == slow.prevRune {
				slow.repeatRun++
				slow.hasRepeat2 = true
				if slow.repeatRun >= 2 {
					viewFlags |= viewFlagStretched
				}
			} else {
				slow.prevRune = strRune
				slow.repeatRun = 1
			}
			slow.prevAccRune = entry.lower
			if slow.runeCount == 0 {
				slow.firstRune = strRune
				slow.rawStart = curPos
			}
			curByteLen := strLen - slow.strStart
			if curByteLen < 8 {
				slow.key64 |= uint64(entry.stripped) << (uint(curByteLen) * 8)
			} else {
				slow.key64 = 0
			}
			strippedBuf[strLen] = entry.stripped
			strLen++
			lastSpace = false
			slow.runeCount++
			continue
		}

		if isFastPictographObfSepRune(r) {
			if !lastSpace {
				viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitDeferredToken(
					ws, raw, strippedBuf, strLen, curPos, &slow, viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
				)
				lastSpace = true
			}
			gapOnlyWhitespace = false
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

		if !alreadyNormalized && !isKnownNFKCNormalNonVNRune(r) {
			if !isNFKCNormalFromOffset(raw, curPos) {
				state.strippedBuf = strippedBuf
				state.needsNFKC = true
				return state
			}
			alreadyNormalized = true
		}

		if isIgnoredInvisibleRune(r) {
			if !lastSpace {
				slow.flags |= tokFlagNeedsAccDecode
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
						viewFlags |= viewFlagObfuscationSeparator
					} else if prevClass == charClassDigitObfSep {
						viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
					} else {
						viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
					}
				}
				slow.flags |= tokFlagNeedsAccDecode
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(byte(r)) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strippedBuf[strLen] = byte(r)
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
					isHornUPair := r == 'u' && isVietnameseHornU(slow.prevAccRune)
					if !isHornUPair {
						slow.hasRepeat2 = true
						if slow.repeatRun >= 3 || (slow.repeatRun >= 2 && slow.prevAccRune >= utf8.RuneSelf) {
							viewFlags |= viewFlagStretched
						}
					}
				} else {
					slow.prevRune = r
					slow.repeatRun = 1
				}
				slow.prevAccRune = r
				continue
			}
			if r >= '0' && r <= '9' {
				viewFlags |= viewFlagNonLowerInStripped
				slow.flags |= tokFlagNeedsAccDecode
				curByteLen := strLen - slow.strStart
				if curByteLen < 8 {
					slow.key64 |= uint64(byte(r)) << (uint(curByteLen) * 8)
				} else {
					slow.key64 = 0
				}
				strippedBuf[strLen] = byte(r)
				strLen++
				lastSpace = false
				if isLeetDigit(r) {
					if prevClass == charClassObfSep {
						viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
					} else if prevClass == charClassLeetSym {
						viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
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
				slow.prevAccRune = 0
				slow.repeatRun = 0
				continue
			}
			isWS := unicode.IsSpace(origRune)
			if !lastSpace {
				viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitDeferredToken(
					ws, raw, strippedBuf, strLen, curPos, &slow, viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
				)
				lastSpace = true
				gapOnlyWhitespace = isWS
			} else if !isWS {
				gapOnlyWhitespace = false
			}
			flankedSep := isIntraWordFlankedSep(raw, bytePos, r, canBridgeObfPrevClass(prevClass))
			if keepSentenceBreaks {
				if r == ',' {
					tokCount := len(ws.strippedTokens)
					if n := len(ws.commaBreaks); n == 0 || ws.commaBreaks[n-1] != tokCount {
						ws.commaBreaks = append(ws.commaBreaks, tokCount)
					}
				} else if !flankedSep && isSentenceBreakRune(raw, curPos, r) {
					recordWorkspaceSentenceBreak(ws)
					prevWasSlowTu = false
				}
			}
			if isActiveInlineLeetSymbol(raw, curPos, r) {
				if prevClass == charClassLetter || prevClass == charClassLeetDigit || singleObfRun >= 1 {
					viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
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
					viewFlags |= viewFlagNonASCII
					slow.flags |= tokFlagNonASCII | tokFlagCombining
				}
			} else {
				gapOnlyWhitespace = false
			}
			continue
		}

		accRune := unicode.ToLower(r)
		strRune := StripVietnameseRune(r)
		if unicode.IsLetter(strRune) || unicode.IsDigit(strRune) {
			slow.flags |= tokFlagNeedsAccDecode
			if accRune >= utf8.RuneSelf {
				viewFlags |= viewFlagNonASCII
				slow.flags |= tokFlagNonASCII
			}
			if strRune < 'a' || strRune > 'z' {
				viewFlags |= viewFlagNonLowerInStripped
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
						viewFlags |= viewFlagObfuscationSeparator
					} else if prevClass == charClassDigitObfSep {
						viewFlags |= viewFlagObfuscationSeparator | viewFlagLeetCandidate
					} else {
						viewFlags |= viewFlagLeetCandidate | viewFlagInlineLeetSymbol
					}
				}
				prevClass = charClassLetter
				slow.flags |= tokFlagLetter
				if strRune == slow.prevRune {
					slow.repeatRun++
					isHornUPair := accRune == 'u' && isVietnameseHornU(slow.prevAccRune)
					if !isHornUPair {
						slow.hasRepeat2 = true
						if slow.repeatRun >= 3 || (slow.repeatRun >= 2 && (accRune >= utf8.RuneSelf || slow.prevAccRune >= utf8.RuneSelf)) {
							viewFlags |= viewFlagStretched
						}
					}
				} else {
					slow.prevRune = strRune
					slow.repeatRun = 1
				}
				slow.prevAccRune = accRune
			} else {
				slow.prevBit = 0
				prevClass = charClassDigit
				slow.flags |= tokFlagDigit
				slow.prevRune = 0
				slow.prevAccRune = 0
				slow.repeatRun = 0
			}
			if slow.runeCount == 0 {
				slow.firstRune = strRune
				slow.rawStart = curPos
			}
			rem := len(raw) - bytePos
			if strLen+utf8.UTFMax+rem+8 > len(strippedBuf) {
				strippedBuf = growByteSlice(strippedBuf, strLen, strLen+utf8.UTFMax+rem+8)
			}
			written := utf8.EncodeRune(strippedBuf[strLen:], strRune)
			curByteLen := strLen - slow.strStart
			for _, sb := range strippedBuf[strLen : strLen+written] {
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

		isWS := unicode.IsSpace(origRune)
		if !lastSpace {
			viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitDeferredToken(
				ws, raw, strippedBuf, strLen, curPos, &slow, viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
			)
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
		viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu = emitDeferredToken(
			ws, raw, strippedBuf, strLen, len(raw), &slow, viewFlags, longTokenMask, shortPieceMask, singleObfRun, singleObfLetters, prevWasSlowTu, gapOnlyWhitespace,
		)
		gapOnlyWhitespace = false
	}

	return deferredScanState{
		strippedBuf:       strippedBuf,
		strLen:            strLen,
		bytePos:           bytePos,
		viewFlags:         viewFlags,
		longTokenMask:     longTokenMask,
		shortPieceMask:    shortPieceMask,
		singleObfRun:      singleObfRun,
		singleObfLetters:  singleObfLetters,
		prevWasSlowTu:     prevWasSlowTu,
		gapOnlyWhitespace: gapOnlyWhitespace,
		alreadyNormalized: alreadyNormalized,
	}
}

func tokenizeLazyCore(ws *scanWorkspace, raw string, keepSentenceBreaks, alreadyNormalized bool) (TokenViews, string) {
	if len(ws.strippedTokens) > ws.dirtyStrToks {
		ws.dirtyStrToks = len(ws.strippedTokens)
	}
	strippedTokens := ws.strippedTokens[:0]
	strHashes := ws.strHashes[:0]
	strKeys := ws.strKeys[:0]
	tokSpans := ws.tokSpans[:0]
	ws.candidateIndices = ws.candidateIndices[:0]
	ws.candidateFlags = ws.candidateFlags[:0]
	ws.commaBreaks = ws.commaBreaks[:0]
	ws.sentenceBreaks = ws.sentenceBreaks[:0]

	if raw == "" {
		ws.normalizedRaw = ""
		ws.strippedTokens = strippedTokens
		ws.strHashes = strHashes
		ws.strKeys = strKeys
		ws.tokSpans = tokSpans
		return TokenViews{
			Stripped:       strippedTokens,
			CommaBreaks:    ws.commaBreaks,
			SentenceBreaks: ws.sentenceBreaks,
		}, raw
	}

	strippedBuf := ws.strippedBuf
	if cap(strippedBuf) < len(raw)+8 {
		strippedBuf = make([]byte, len(raw)+8)
	} else {
		strippedBuf = strippedBuf[:cap(strippedBuf)]
	}
	strLen := 0
	tokCap := min(cap(strippedTokens), min(cap(strHashes), min(cap(strKeys), cap(tokSpans))))
	strippedTokens = strippedTokens[:tokCap]
	strHashes = strHashes[:tokCap]
	strKeys = strKeys[:tokCap]
	tokSpans = tokSpans[:tokCap]
	tokCount := 0

	prevWasSlowTu := false
	gapOnlyWhitespace := false
	var viewFlags uint32
	var longTokenMask uint64
	var shortPieceMask uint64
	singleObfRun := 0
	singleObfLetters := 0

	for bytePos := 0; bytePos < len(raw); {
		b := raw[bytePos]
		if b == ' ' {
			bytePos++
			continue
		}
		var (
			wordStart         int
			firstByte         byte
			wordStrippedStart int
			wFlags            uint8
			wKey64            uint64
			wLetterBits       uint32
			wTelexHit         uint32
			wPrevBit          uint32
			wPrevByte         byte
			wRepeatRun        int
			wHasRepeat2       bool
			wRuneCount        int
			enterMixed        bool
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
						delimKind := asciiDelimNone
						canFastEmit := isSpace || isEOF
						if !canFastEmit {
							delimKind, canFastEmit = checkNonSpaceDelim(raw, wordEnd)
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
									viewFlags |= viewFlagStretched
								}
								if wordLen >= 3 && ((eqMask>>(uint(wordLen-2)*8))&0x80) != 0 {
									viewFlags |= viewFlagTrailingRepeat
								}
								origKey := finalKey
								if wordLen <= 4 && (teencodeFirstCharMask&(uint32(1)<<(b-'a'))) != 0 {
									strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
								}
								if wordLen <= 2 && (len(strTok) <= 2 || origKey == teencodeKeyKh) {
									viewFlags |= viewFlagHasShortPiece
									if tokCount < 64 {
										shortPieceMask |= uint64(1) << uint(tokCount)
									}
								}
								var candidateFlags uint8
								if eqMask != 0 {
									candidateFlags |= candFlagRepeat2
									viewFlags |= viewFlagDoubleLetter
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
								if !mayTelex && b == 'd' && wordLen >= 3 {
									dTail := (finalKey >> 8) ^ 0x6464646464646464
									mayTelex = (((dTail - swarOnes) &^ dTail) & swarHigh) != 0
								}
								if mayTelex && isValidVietnameseInitial(rune(strTok[0])) && word64MayHaveTelex(finalKey, len(strTok)) && isPossibleTelexToken(strTok) {
									viewFlags |= viewFlagTelexCandidate
									candidateFlags |= candFlagTelex
								}
								if candidateFlags != 0 {
									ws.candidateIndices = append(ws.candidateIndices, tokCount)
									ws.candidateFlags = append(ws.candidateFlags, candidateFlags)
								}
								singleObfRun = 0
								singleObfLetters = 0
							} else {
								viewFlags |= viewFlagHasSingleCharToken | viewFlagHasSingleCharLetter | viewFlagHasShortPiece
								if tokCount < 64 {
									shortPieceMask |= uint64(1) << uint(tokCount)
								}
								singleObfRun++
								singleObfLetters++
								if singleObfRun >= 4 && singleObfLetters >= 2 {
									viewFlags |= viewFlagSingleCharRun
								}
							}
							prevWasSlowTu = false
							if len(strTok) >= 6 {
								if tokCount < 64 {
									longTokenMask |= uint64(1) << uint(tokCount)
								} else {
									viewFlags |= viewFlagLongTokenOverflow
								}
							}
							if gapOnlyWhitespace {
								tokSpans[tokCount-1] |= tokSpanSpaceAfter
							}
							if tokCount == tokCap {
								strippedTokens, strHashes, strKeys, tokSpans = growLazyTokenSlices(strippedTokens, strHashes, strKeys, tokSpans, tokCount)
								tokCap = len(strippedTokens)
							}
							strippedTokens[tokCount] = strTok
							strHashes[tokCount] = finalHash
							strKeys[tokCount] = finalKey
							tokSpans[tokCount] = packTokenSpan(bytePos, wordEnd, 0)
							tokCount++
							if isSpace {
								gapOnlyWhitespace = true
								bytePos = wordEnd + 1
							} else if isEOF {
								gapOnlyWhitespace = false
								bytePos = wordEnd
							} else {
								bytePos, viewFlags, prevWasSlowTu, gapOnlyWhitespace = applyNonSpaceDelim(ws, raw, wordEnd, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wordLen, tokCount)
							}
							continue
						}
						if nextByte := raw[wordEnd]; nextByte >= 0xC3 {
							var strippedByte byte
							var isUpper bool
							var utf8Size int
							if nextByte == 0xE1 && wordEnd+2 < len(raw) {
								b1 := raw[wordEnd+1]
								b2 := raw[wordEnd+2]
								if uint8(b1-0xBA) <= 1 && b2&0xC0 == 0x80 {
									if packed := vnUTF8ThreeByte[(uint(b1-0xBA)<<6)|uint(b2&0x3F)]; packed != 0 {
										strippedByte = packed & 0x7f
										isUpper = packed >= 0x80
										utf8Size = 3
									}
								}
							} else if uint8(nextByte-0xC3) <= 3 && wordEnd+1 < len(raw) {
								b1 := raw[wordEnd+1]
								if b1&0xC0 == 0x80 {
									if packed := vnUTF8TwoByte[(uint(nextByte-0xC3)<<6)|uint(b1&0x3F)]; packed != 0 {
										strippedByte = packed & 0x7f
										isUpper = packed >= 0x80
										utf8Size = 2
									}
								}
							}
							if utf8Size > 0 {
								wordStart = bytePos
								firstByte = b
								wordStrippedStart = strLen
								if wordLen == 1 {
									wKey64 = uint64(b)
									wRuneCount = 1
									wPrevByte = b
									wRepeatRun = 1
									wLetterBits = uint32(1) << (b - 'a')
									wPrevBit = wLetterBits
								} else if wordLen == 2 {
									b1 := byte(word >> 8)
									wKey64 = word & 0xffff
									wRuneCount = 2
									wPrevByte = b1
									bit0 := uint32(1) << (b - 'a')
									idx1 := b1 - 'a'
									bit1 := uint32(1) << idx1
									wTelexHit = (telexPrevMaskByCurr[idx1] & bit0) | (bit0 & bit1 & circumflexLettersMask)
									wLetterBits = bit0 | bit1
									wPrevBit = bit1
									if b == b1 {
										wHasRepeat2 = true
										wRepeatRun = 2
									} else {
										wRepeatRun = 1
									}
								} else {
									prefixKey := word & ((uint64(1) << (uint(wordLen) * 8)) - 1)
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
											viewFlags |= viewFlagStretched
										}
										for k := wordLen - 2; k >= 0 && raw[bytePos+k] == wPrevByte; k-- {
											wRepeatRun++
										}
									}
								}
								viewFlags |= viewFlagNonASCII
								wFlags = tokFlagLetter | tokFlagNonASCII
								if isUpper {
									wFlags |= tokFlagNeedsAccDecode
								}
								curBit := uint32(1) << (strippedByte - 'a')
								wTelexHit |= (wLetterBits & curBit & circumflexLettersMask) | (wPrevBit & curBit & (1 << ('d' - 'a')))
								wLetterBits |= curBit
								wPrevBit = curBit
								wKey64 |= uint64(strippedByte) << (uint(wRuneCount) * 8)
								wRuneCount++
								if strippedByte == wPrevByte {
									wRepeatRun++
									wHasRepeat2 = true
									if wRepeatRun >= 2 {
										viewFlags |= viewFlagStretched
									}
								} else {
									wPrevByte = strippedByte
									wRepeatRun = 1
								}
								bytePos = wordEnd + utf8Size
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
								viewFlags |= viewFlagStretched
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
					delimKind := asciiDelimNone
					canFastEmit := isSpace || isEOF
					if !canFastEmit {
						delimKind, canFastEmit = checkNonSpaceDelim(raw, bytePos)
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
							viewFlags |= viewFlagTrailingRepeat
						}
						var candidateFlags uint8
						if wHasRepeat2 {
							candidateFlags |= candFlagRepeat2
							viewFlags |= viewFlagDoubleLetter
						}
						if wRuneCount >= 2 {
							origKey := finalKey
							if wRuneCount <= 4 && (teencodeFirstCharMask&(uint32(1)<<(firstByte-'a'))) != 0 {
								strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
							}
							if wRuneCount <= 2 && (len(strTok) <= 2 || origKey == teencodeKeyKh) {
								viewFlags |= viewFlagHasShortPiece
								if tokCount < 64 {
									shortPieceMask |= uint64(1) << uint(tokCount)
								}
							}
							if (wTelexHit != 0 || (wPrevBit&telexEndingMask) != 0) &&
								wLetterBits&asciiVowelMask != 0 && wRuneCount <= 10 &&
								isValidVietnameseInitial(rune(firstByte)) && isPossibleTelexToken(strTok) {
								viewFlags |= viewFlagTelexCandidate
								candidateFlags |= candFlagTelex
							}
							singleObfRun = 0
							singleObfLetters = 0
						} else {
							viewFlags |= viewFlagHasSingleCharToken | viewFlagHasSingleCharLetter | viewFlagHasShortPiece
							if tokCount < 64 {
								shortPieceMask |= uint64(1) << uint(tokCount)
							}
							singleObfRun++
							singleObfLetters++
							if singleObfRun >= 4 && singleObfLetters >= 2 {
								viewFlags |= viewFlagSingleCharRun
							}
						}
						if candidateFlags != 0 {
							ws.candidateIndices = append(ws.candidateIndices, tokCount)
							ws.candidateFlags = append(ws.candidateFlags, candidateFlags)
						}
						prevWasSlowTu = false
						if len(strTok) >= 6 {
							if tokCount < 64 {
								longTokenMask |= uint64(1) << uint(tokCount)
							} else {
								viewFlags |= viewFlagLongTokenOverflow
							}
						}
						if gapOnlyWhitespace {
							tokSpans[tokCount-1] |= tokSpanSpaceAfter
						}
						if tokCount == tokCap {
							strippedTokens, strHashes, strKeys, tokSpans = growLazyTokenSlices(strippedTokens, strHashes, strKeys, tokSpans, tokCount)
							tokCap = len(strippedTokens)
						}
						strippedTokens[tokCount] = strTok
						strHashes[tokCount] = finalHash
						strKeys[tokCount] = finalKey
						tokSpans[tokCount] = packTokenSpan(wordStart, bytePos, 0)
						tokCount++
						if isSpace {
							gapOnlyWhitespace = true
							bytePos++
						} else if !isEOF {
							bytePos, viewFlags, prevWasSlowTu, gapOnlyWhitespace = applyNonSpaceDelim(ws, raw, bytePos, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wRuneCount, tokCount)
						} else {
							gapOnlyWhitespace = false
						}
						continue
					}
					wordStrippedStart = strLen
					wFlags = tokFlagLetter
					if wRuneCount > 8 {
						copy(strippedBuf[strLen:strLen+wRuneCount], raw[wordStart:bytePos])
						strLen += wRuneCount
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
				wordStrippedStart = strLen
				wFlags = tokFlagLetter | tokFlagNeedsAccDecode
				wRuneCount = 1
				bytePos++
				enterMixed = true
			} else if b >= '0' && b <= '9' {
				wordStart = bytePos
				wordStrippedStart = strLen
				wFlags = tokFlagDigit
				if b == '0' {
					wFlags |= tokFlagZero | tokFlagLeetDigit
				} else if b <= '8' && b != '2' && b != '6' {
					wFlags |= tokFlagLeetDigit
				}
				wKey64 = uint64(b)
				strippedBuf[strLen] = b
				strLen++
				wRuneCount = 1
				bytePos++
				wStretched := false
				for bytePos < len(raw) {
					c := raw[bytePos]
					if c >= '0' && c <= '9' {
						if c == '0' {
							wFlags |= tokFlagZero | tokFlagLeetDigit
						} else if c <= '8' && c != '2' && c != '6' {
							wFlags |= tokFlagLeetDigit
						}
						if wRuneCount < 8 {
							wKey64 |= uint64(c) << (uint(wRuneCount) * 8)
						}
						strippedBuf[strLen] = c
						strLen++
						wRuneCount++
						wPrevByte = 0
						wRepeatRun = 0
						bytePos++
						continue
					}
					cLower := c | 0x20
					if c < utf8.RuneSelf && cLower >= 'a' && cLower <= 'z' {
						if c < 'a' {
							wFlags |= tokFlagNeedsAccDecode
						}
						wFlags |= tokFlagLetter
						if wRuneCount < 8 {
							wKey64 |= uint64(cLower) << (uint(wRuneCount) * 8)
						}
						strippedBuf[strLen] = cLower
						strLen++
						wRuneCount++
						if cLower == wPrevByte {
							wRepeatRun++
							wHasRepeat2 = true
							if wRepeatRun >= 3 {
								wStretched = true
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
				isEOF := bytePos == len(raw)
				isSpace := !isEOF && raw[bytePos] == ' '
				delimKind := asciiDelimNone
				isDigitHyphen := false
				canFastEmit := isSpace || isEOF
				if !canFastEmit {
					delimKind, canFastEmit = checkNonSpaceDelim(raw, bytePos)
					if !canFastEmit && wFlags&tokFlagLetter == 0 && raw[bytePos] == '-' && bytePos+1 < len(raw) && raw[bytePos+1] >= '0' && raw[bytePos+1] <= '9' {
						isDigitHyphen = true
						canFastEmit = true
					}
				}
				if canFastEmit {
					strTok := unsafeBytesToString(strippedBuf[wordStrippedStart:strLen])
					var finalKey uint64
					var finalHash uint32
					if wRuneCount <= 8 {
						finalKey = wKey64
						finalHash = hashWord64(finalKey, wRuneCount)
					} else {
						finalHash = hashAutomatonToken(strTok)
					}
					span := packTokenSpan(wordStart, bytePos, wFlags)
					viewFlags |= viewFlagNonLowerInStripped
					if wStretched {
						viewFlags |= viewFlagStretched
					}
					if wRuneCount >= 3 && wRepeatRun >= 2 {
						viewFlags |= viewFlagTrailingRepeat
					}
					prevWasSlowTu = false
					if wRuneCount == 1 {
						viewFlags |= viewFlagHasSingleCharToken
						singleObfRun++
						if singleObfRun >= 4 && singleObfLetters >= 2 {
							viewFlags |= viewFlagSingleCharRun
						}
					} else {
						singleObfRun = 0
						singleObfLetters = 0
						if wRuneCount >= 6 {
							if tokCount < 64 {
								longTokenMask |= uint64(1) << uint(tokCount)
							} else {
								viewFlags |= viewFlagLongTokenOverflow
							}
						}
					}
					if gapOnlyWhitespace {
						tokSpans[tokCount-1] |= tokSpanSpaceAfter
					}
					if tokCount == tokCap {
						strippedTokens, strHashes, strKeys, tokSpans = growLazyTokenSlices(strippedTokens, strHashes, strKeys, tokSpans, tokCount)
						tokCap = len(strippedTokens)
					}
					strippedTokens[tokCount] = strTok
					strHashes[tokCount] = finalHash
					strKeys[tokCount] = finalKey
					tokSpans[tokCount] = span
					candidateFlags := candFlagDigit
					if wHasRepeat2 {
						candidateFlags |= candFlagRepeat2
						viewFlags |= viewFlagDoubleLetter
					}
					if wFlags&tokFlagLeetDigit != 0 {
						candidateFlags |= candFlagLeetDigit
					}
					if wFlags&tokFlagLetter != 0 {
						viewFlags |= viewFlagMixedAlnum | viewFlagLeadingDigitAlnum
						candidateFlags |= candFlagMixedAlnum | candFlagLeadingDigit
						if wPrevByte == 0 {
							candidateFlags |= candFlagTrailingDigit
							viewFlags |= viewFlagTrailingDigitAlnum
						}
						if wFlags&tokFlagLeetDigit != 0 {
							viewFlags |= viewFlagLeetCandidate
						}
					}
					ws.candidateIndices = append(ws.candidateIndices, tokCount)
					ws.candidateFlags = append(ws.candidateFlags, candidateFlags)
					tokCount++
					if isSpace {
						gapOnlyWhitespace = true
						bytePos++
					} else if isDigitHyphen {
						gapOnlyWhitespace = false
						bytePos++
					} else if !isEOF {
						bytePos, viewFlags, prevWasSlowTu, gapOnlyWhitespace = applyNonSpaceDelim(ws, raw, bytePos, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wRuneCount, tokCount)
					} else {
						gapOnlyWhitespace = false
					}
					continue
				}
				strLen = wordStrippedStart
				bytePos = wordStart
			}
		} else if strippedByte, isUpper, utf8Size := lookupVietnameseUTF8(raw, bytePos); utf8Size > 0 {
			viewFlags |= viewFlagNonASCII
			wordStart = bytePos
			firstByte = strippedByte
			wLetterBits = uint32(1) << (strippedByte - 'a')
			wPrevBit = wLetterBits
			wKey64 = uint64(strippedByte)
			wPrevByte = strippedByte
			wRepeatRun = 1
			wordStrippedStart = strLen
			wFlags = tokFlagLetter | tokFlagNonASCII
			if isUpper {
				wFlags |= tokFlagNeedsAccDecode
			}
			wRuneCount = 1
			bytePos += utf8Size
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
						} else {
							if wRuneCount == 8 {
								binary.LittleEndian.PutUint64(strippedBuf[strLen:strLen+8], wKey64)
								strLen += 8
							}
							strippedBuf[strLen] = cLower
							strLen++
						}
						wRuneCount++
						cIdx := cLower - 'a'
						cBit := uint32(1) << cIdx
						wTelexHit |= (telexPrevMaskByCurr[cIdx] & wPrevBit) | (wLetterBits & cBit & circumflexLettersMask)
						wLetterBits |= cBit
						wPrevBit = cBit
						if cLower == wPrevByte {
							wRepeatRun++
							prevWasNonASCII := wFlags&tokFlagNonASCII != 0 && bytePos > wordStart && raw[bytePos-1] >= utf8.RuneSelf
							isHornUPair := false
							if prevWasNonASCII && cLower == 'u' {
								prevR, _ := utf8.DecodeLastRuneInString(raw[:bytePos])
								isHornUPair = isVietnameseHornU(prevR)
							}
							if !isHornUPair {
								wHasRepeat2 = true
								if wRepeatRun >= 3 || (wRepeatRun >= 2 && prevWasNonASCII) {
									viewFlags |= viewFlagStretched
								}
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
				var utf8Size int
				if c == 0xE1 && bytePos+2 < len(raw) {
					b1 := raw[bytePos+1]
					b2 := raw[bytePos+2]
					if uint8(b1-0xBA) <= 1 && b2&0xC0 == 0x80 {
						if packed := vnUTF8ThreeByte[(uint(b1-0xBA)<<6)|uint(b2&0x3F)]; packed != 0 {
							strippedByte = packed & 0x7f
							isUpper = packed >= 0x80
							utf8Size = 3
						}
					}
				} else if uint8(c-0xC3) <= 3 && bytePos+1 < len(raw) {
					b1 := raw[bytePos+1]
					if b1&0xC0 == 0x80 {
						if packed := vnUTF8TwoByte[(uint(c-0xC3)<<6)|uint(b1&0x3F)]; packed != 0 {
							strippedByte = packed & 0x7f
							isUpper = packed >= 0x80
							utf8Size = 2
						}
					}
				}
				if utf8Size == 0 {
					break
				}
				viewFlags |= viewFlagNonASCII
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
				} else {
					if wRuneCount == 8 {
						binary.LittleEndian.PutUint64(strippedBuf[strLen:strLen+8], wKey64)
						strLen += 8
					}
					strippedBuf[strLen] = strippedByte
					strLen++
				}
				wRuneCount++
				if strippedByte == wPrevByte {
					wRepeatRun++
					wHasRepeat2 = true
					if wRepeatRun >= 2 {
						viewFlags |= viewFlagStretched
					}
				} else {
					wPrevByte = strippedByte
					wRepeatRun = 1
				}
				bytePos += utf8Size
			}

			if wRuneCount <= 8 {
				binary.LittleEndian.PutUint64(strippedBuf[strLen:strLen+8], wKey64)
				strLen += wRuneCount
			}

			isEOF := bytePos == len(raw)
			isSpace := !isEOF && raw[bytePos] == ' '
			delimKind := asciiDelimNone
			canFastEmit := isSpace || isEOF
			if !canFastEmit {
				delimKind, canFastEmit = checkNonSpaceDelim(raw, bytePos)
			}
			if canFastEmit {
				strTok := unsafeBytesToString(strippedBuf[wordStrippedStart:strLen])
				var finalKey uint64
				var finalHash uint32
				if wRuneCount <= 8 {
					finalKey = wKey64
					finalHash = hashWord64(finalKey, wRuneCount)
				} else {
					finalHash = hashAutomatonToken(strTok)
				}
				span := packTokenSpan(wordStart, bytePos, wFlags)
				if wRepeatRun >= 2 && wRuneCount >= 3 && (wRepeatRun >= 3 || wFlags&tokFlagNonASCII == 0 || hasIdenticalLastTwoRunes(raw, span)) {
					viewFlags |= viewFlagTrailingRepeat
				}
				if finalKey == ('t'|'u'<<8) && wFlags&tokFlagNonASCII != 0 {
					if isSlowTuSpan(raw, span) {
						if prevWasSlowTu {
							viewFlags |= viewFlagSlowTuRun
						}
						prevWasSlowTu = true
					} else {
						prevWasSlowTu = false
					}
				} else {
					prevWasSlowTu = false
				}
				origKey := finalKey
				if wRuneCount >= 2 && wRuneCount <= 4 && (teencodeFirstCharMask&(uint32(1)<<(firstByte-'a'))) != 0 {
					if finalKey != teencodeKeyMun {
						strTok, finalHash, finalKey = canonicalizeTeencodeASCIIWithHashKey(strTok, finalHash, finalKey)
					} else if wFlags&tokFlagNonASCII == 0 || !isAccentedMunSpan(raw, span) {
						strTok, finalHash, finalKey = "muon", teencodeHashMuon, teencodeKeyMuon
					}
				}
				if wRuneCount <= 2 && (len(strTok) <= 2 || origKey == teencodeKeyKh) {
					viewFlags |= viewFlagHasShortPiece
					if tokCount < 64 {
						shortPieceMask |= uint64(1) << uint(tokCount)
					}
				}
				var candidateFlags uint8
				if wHasRepeat2 {
					candidateFlags |= candFlagRepeat2
					viewFlags |= viewFlagDoubleLetter
				}
				if wFlags&tokFlagNonASCII == 0 {
					if (wTelexHit != 0 || (wPrevBit&telexEndingMask) != 0) &&
						wLetterBits&asciiVowelMask != 0 && wRuneCount >= 2 && wRuneCount <= 10 &&
						isValidVietnameseInitial(rune(firstByte)) && isPossibleTelexToken(strTok) {
						viewFlags |= viewFlagTelexCandidate
						candidateFlags |= candFlagTelex
					}
				} else if wFlags&tokFlagDigit == 0 && wLetterBits&asciiVowelMask != 0 &&
					wRuneCount >= 2 && wRuneCount <= 10 && isValidVietnameseInitial(rune(firstByte)) &&
					(wTelexHit != 0 || (wLetterBits&telexExplicitKeyMask) != 0 || (wPrevBit&telexToneEndingMask) != 0) {
					viewFlags |= viewFlagTelexCandidate
					candidateFlags |= candFlagTelex
				}
				if candidateFlags != 0 {
					ws.candidateIndices = append(ws.candidateIndices, tokCount)
					ws.candidateFlags = append(ws.candidateFlags, candidateFlags)
				}
				if wRuneCount == 1 {
					viewFlags |= viewFlagHasSingleCharToken | viewFlagHasSingleCharLetter
					singleObfRun++
					singleObfLetters++
					if singleObfRun >= 4 && singleObfLetters >= 2 {
						viewFlags |= viewFlagSingleCharRun
					}
				} else {
					singleObfRun = 0
					singleObfLetters = 0
				}
				if len(strTok) >= 6 || (span&tokSpanNonASCII != 0 && len(strTok) >= 5) {
					if tokCount < 64 {
						longTokenMask |= uint64(1) << uint(tokCount)
					} else {
						viewFlags |= viewFlagLongTokenOverflow
					}
				}
				if gapOnlyWhitespace {
					tokSpans[tokCount-1] |= tokSpanSpaceAfter
				}
				if tokCount == tokCap {
					strippedTokens, strHashes, strKeys, tokSpans = growLazyTokenSlices(strippedTokens, strHashes, strKeys, tokSpans, tokCount)
					tokCap = len(strippedTokens)
				}
				strippedTokens[tokCount] = strTok
				strHashes[tokCount] = finalHash
				strKeys[tokCount] = finalKey
				tokSpans[tokCount] = span
				tokCount++
				if isSpace {
					gapOnlyWhitespace = true
					bytePos++
				} else if !isEOF {
					bytePos, viewFlags, prevWasSlowTu, gapOnlyWhitespace = applyNonSpaceDelim(ws, raw, bytePos, delimKind, keepSentenceBreaks, viewFlags, prevWasSlowTu, wRuneCount, tokCount)
				} else {
					gapOnlyWhitespace = false
				}
				continue
			}

			openPrevAcc := rune(wPrevByte)
			if wFlags&tokFlagNonASCII != 0 && bytePos > wordStart && raw[bytePos-1] >= utf8.RuneSelf {
				openPrevAcc, _ = utf8.DecodeLastRuneInString(raw[:bytePos])
				openPrevAcc = unicode.ToLower(openPrevAcc)
			}
			openSlow := deferredTokenState{
				strStart:    wordStrippedStart,
				rawStart:    wordStart,
				prevRune:    rune(wPrevByte),
				prevAccRune: openPrevAcc,
				firstRune:   rune(firstByte),
				repeatRun:   wRepeatRun,
				runeCount:   wRuneCount,
				letterBits:  wLetterBits,
				telexHit:    wTelexHit,
				prevBit:     wPrevBit,
				key64:       wKey64,
				flags:       wFlags,
				hasRepeat2:  wHasRepeat2,
			}
			if wRuneCount > 8 {
				openSlow.key64 = 0
			}
			ws.strippedTokens = strippedTokens[:tokCount]
			ws.strHashes = strHashes[:tokCount]
			ws.strKeys = strKeys[:tokCount]
			ws.tokSpans = tokSpans[:tokCount]
			res := scanDeferredGeneralRun(ws, raw, keepSentenceBreaks, deferredScanState{
				strippedBuf:       strippedBuf,
				strLen:            strLen,
				bytePos:           bytePos,
				viewFlags:         viewFlags,
				longTokenMask:     longTokenMask,
				shortPieceMask:    shortPieceMask,
				singleObfRun:      singleObfRun,
				singleObfLetters:  singleObfLetters,
				prevWasSlowTu:     prevWasSlowTu,
				gapOnlyWhitespace: gapOnlyWhitespace,
				alreadyNormalized: alreadyNormalized,
			}, openSlow, true)
			if res.needsNFKC {
				if len(ws.strippedTokens) > ws.dirtyStrToks {
					ws.dirtyStrToks = len(ws.strippedTokens)
				}
				ws.strippedBuf = res.strippedBuf[:0]
				normalized := norm.NFKC.String(raw)
				if len(normalized) > tokSpanOffsetMax {
					return tokenizeCore(ws, normalized, true, keepSentenceBreaks, true)
				}
				return tokenizeLazyCore(ws, normalized, keepSentenceBreaks, true)
			}
			strippedBuf = res.strippedBuf
			strLen = res.strLen
			bytePos = res.bytePos
			viewFlags = res.viewFlags
			longTokenMask = res.longTokenMask
			shortPieceMask = res.shortPieceMask
			singleObfRun = res.singleObfRun
			singleObfLetters = res.singleObfLetters
			prevWasSlowTu = res.prevWasSlowTu
			gapOnlyWhitespace = res.gapOnlyWhitespace
			alreadyNormalized = res.alreadyNormalized
			tokCount = len(ws.strippedTokens)
			tokCap = min(cap(ws.strippedTokens), min(cap(ws.strHashes), min(cap(ws.strKeys), cap(ws.tokSpans))))
			strippedTokens = ws.strippedTokens[:tokCap]
			strHashes = ws.strHashes[:tokCap]
			strKeys = ws.strKeys[:tokCap]
			tokSpans = ws.tokSpans[:tokCap]
			continue
		}

		if b < utf8.RuneSelf {
			if b == '\t' || b == '\v' || b == '\f' {
				bytePos++
				continue
			}
			if b == '\n' || b == '\r' {
				if keepSentenceBreaks {
					recordWorkspaceSentenceBreakAt(ws, tokCount)
					prevWasSlowTu = false
				}
				bytePos++
				continue
			}
			switch b {
			case '(', ')', '[', ']', '{', '}', '"', '\'':
				gapOnlyWhitespace = false
				bytePos++
				continue
			case ',':
				gapOnlyWhitespace = false
				if keepSentenceBreaks {
					recordWorkspaceCommaBreakAt(ws, tokCount)
				}
				bytePos++
				continue
			case ';', ':':
				gapOnlyWhitespace = false
				if keepSentenceBreaks {
					recordWorkspaceSentenceBreakAt(ws, tokCount)
					prevWasSlowTu = false
				}
				bytePos++
				continue
			case '.', '-':
				gapOnlyWhitespace = false
				if keepSentenceBreaks && isSentenceBreakRune(raw, bytePos, rune(b)) {
					recordWorkspaceSentenceBreakAt(ws, tokCount)
					prevWasSlowTu = false
				}
				bytePos++
				continue
			}
		} else if b == 0xF0 && bytePos+3 < len(raw) && raw[bytePos+1] == 0x9F &&
			uint8(raw[bytePos+2]-0x8C) <= (0xAB-0x8C) && raw[bytePos+3]&0xC0 == 0x80 {
			gapOnlyWhitespace = false
			bytePos += 4
			continue
		} else if b == 0xE2 && bytePos+2 < len(raw) {
			b1 := raw[bytePos+1]
			b2 := raw[bytePos+2]
			if uint8(b1-0x98) <= (0x9E-0x98) && b2&0xC0 == 0x80 {
				gapOnlyWhitespace = false
				bytePos += 3
				continue
			}
			if b1 == 0x80 && b2 == 0x8D {
				bytePos += 3
				continue
			}
		} else if b == 0xEF && bytePos+2 < len(raw) && raw[bytePos+1] == 0xB8 && (raw[bytePos+2]&0xF0) == 0x80 {
			bytePos += 3
			continue
		}

		ws.strippedTokens = strippedTokens[:tokCount]
		ws.strHashes = strHashes[:tokCount]
		ws.strKeys = strKeys[:tokCount]
		ws.tokSpans = tokSpans[:tokCount]
		res := scanDeferredGeneralRun(ws, raw, keepSentenceBreaks, deferredScanState{
			strippedBuf:       strippedBuf,
			strLen:            strLen,
			bytePos:           bytePos,
			viewFlags:         viewFlags,
			longTokenMask:     longTokenMask,
			shortPieceMask:    shortPieceMask,
			singleObfRun:      singleObfRun,
			singleObfLetters:  singleObfLetters,
			prevWasSlowTu:     prevWasSlowTu,
			gapOnlyWhitespace: gapOnlyWhitespace,
			alreadyNormalized: alreadyNormalized,
		}, deferredTokenState{strStart: strLen}, false)
		if res.needsNFKC {
			if len(ws.strippedTokens) > ws.dirtyStrToks {
				ws.dirtyStrToks = len(ws.strippedTokens)
			}
			ws.strippedBuf = res.strippedBuf[:0]
			normalized := norm.NFKC.String(raw)
			if len(normalized) > tokSpanOffsetMax {
				return tokenizeCore(ws, normalized, true, keepSentenceBreaks, true)
			}
			return tokenizeLazyCore(ws, normalized, keepSentenceBreaks, true)
		}
		strippedBuf = res.strippedBuf
		strLen = res.strLen
		bytePos = res.bytePos
		viewFlags = res.viewFlags
		longTokenMask = res.longTokenMask
		shortPieceMask = res.shortPieceMask
		singleObfRun = res.singleObfRun
		singleObfLetters = res.singleObfLetters
		prevWasSlowTu = res.prevWasSlowTu
		gapOnlyWhitespace = res.gapOnlyWhitespace
		alreadyNormalized = res.alreadyNormalized
		tokCount = len(ws.strippedTokens)
		tokCap = min(cap(ws.strippedTokens), min(cap(ws.strHashes), min(cap(ws.strKeys), cap(ws.tokSpans))))
		strippedTokens = ws.strippedTokens[:tokCap]
		strHashes = ws.strHashes[:tokCap]
		strKeys = ws.strKeys[:tokCap]
		tokSpans = ws.tokSpans[:tokCap]
	}

	ws.normalizedRaw = raw
	ws.strippedBuf = strippedBuf[:strLen]
	ws.strippedTokens = strippedTokens[:tokCount]
	ws.strHashes = strHashes[:tokCount]
	ws.strKeys = strKeys[:tokCount]
	ws.tokSpans = tokSpans[:tokCount]
	return TokenViews{
		Stripped:                ws.strippedTokens,
		CommaBreaks:             ws.commaBreaks,
		SentenceBreaks:          ws.sentenceBreaks,
		HasNonASCII:             viewFlags&viewFlagNonASCII != 0,
		HasObfuscationSeparator: viewFlags&viewFlagObfuscationSeparator != 0,
		HasStretched:            viewFlags&viewFlagStretched != 0,
		HasLeetCandidate:        viewFlags&viewFlagLeetCandidate != 0,
		HasInlineLeetSymbol:     viewFlags&viewFlagInlineLeetSymbol != 0,
		HasSingleCharRun:        viewFlags&viewFlagSingleCharRun != 0,
		HasCensorMask:           viewFlags&viewFlagCensorMask != 0,
		HasTelexCandidate:       viewFlags&viewFlagTelexCandidate != 0,
		HasVNICandidate:         viewFlags&viewFlagVNICandidate != 0,
		HasSlowTuRun:            viewFlags&viewFlagSlowTuRun != 0,
		hasDoubleLetter:         viewFlags&viewFlagDoubleLetter != 0,
		hasTrailingRepeat:       viewFlags&viewFlagTrailingRepeat != 0,
		hasMixedAlnum:           viewFlags&viewFlagMixedAlnum != 0,
		hasTripleSlash:          viewFlags&viewFlagTripleSlash != 0,
		hasSpacedSymbol:         viewFlags&viewFlagSpacedSymbol != 0,
		hasNonLowerInStripped:   viewFlags&viewFlagNonLowerInStripped != 0,
		hasLeadingDigitAlnum:    viewFlags&viewFlagLeadingDigitAlnum != 0,
		hasTrailingDigitAlnum:   viewFlags&viewFlagTrailingDigitAlnum != 0,
		hasLongTokenOverflow:    viewFlags&viewFlagLongTokenOverflow != 0,
		hasSingleCharToken:      viewFlags&viewFlagHasSingleCharToken != 0,
		hasSingleCharLetter:     viewFlags&viewFlagHasSingleCharLetter != 0,
		hasShortPiece:           viewFlags&viewFlagHasShortPiece != 0,
		longTokenMask:           longTokenMask,
		shortPieceMask:          shortPieceMask,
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

func hasCandidateOverlapInRange(candidateIndices []int, lo, hi int) bool {
	if len(candidateIndices) <= 8 {
		for _, idx := range candidateIndices {
			if idx >= lo {
				return idx <= hi
			}
		}
		return false
	}
	l, r := 0, len(candidateIndices)
	for l < r {
		mid := int(uint(l+r) >> 1)
		if candidateIndices[mid] < lo {
			l = mid + 1
		} else {
			r = mid
		}
	}
	return l < len(candidateIndices) && candidateIndices[l] <= hi
}
