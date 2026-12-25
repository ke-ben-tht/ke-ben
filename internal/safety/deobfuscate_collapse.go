package safety

import (
	"math/bits"
	"strings"
	"unicode"
	"unicode/utf8"
)

type collapsedPassResult struct {
	plainAccented         []string
	plainStripped         []string
	plainHashes           []uint32
	plainKeys             []uint64
	plainCommas           []int
	plainSentences        []int
	plainClauses          []int
	plainNonASCIIMask     uint64
	plainHasSlowTu        bool
	plainHasTelex         bool
	plainHasVNI           bool
	plainHasStretched     bool
	plainHasAdjDup        bool
	plainHasSingleCharRun bool
	plainHasLeetCandidate bool
	symbolAccented        []string
	symbolStripped        []string
	symHashes             []uint32
	symKeys               []uint64
	symCommas             []int
	symSentences          []int
	symClauses            []int
	symLeetMask           []bool
	symHasSlowTu          bool
	symHasTelex           bool
	symHasVNI             bool
	symHasStretched       bool
	symHasAdjDup          bool
	symHasSingleCharRun   bool
	symHasLeetCandidate   bool
	symMapped             bool
}

type collapseScanState struct {
	accentedBuf        []byte
	strippedBuf        []byte
	accentedTokens     []string
	strippedTokens     []string
	hashes             []uint32
	keys               []uint64
	commaBreaks        []int
	sentenceBreaks     []int
	clauseBreaks       []int
	leetIdxs           []int
	nonASCIIMask       uint64
	tokenAccentedStart int
	tokenStrippedStart int
	singleRun          int
	singleLetters      int
	combMask           uint8
	tokHasCombining    bool
	tokHadLeetSym      bool
	tokHasLetter       bool
	tokHasDigit        bool
	tokHasLeetDigit    bool
	tokHasNonASCII     bool
	hasSlowTu          bool
	hasTelex           bool
	hasVNI             bool
	hasStretched       bool
	hasAdjDup          bool
	hasSingleCharRun   bool
	hasLeetCandidate   bool
	lastSpace          bool
	inWord             bool
	sawSpaceAfterTok   bool
	trailingInlineSep  bool
}

func (st *collapseScanState) flushToken(ws *scanWorkspace, needAccented bool) {
	if st.lastSpace {
		return
	}
	var accTok string
	if needAccented {
		accTok = unsafeBytesToString(st.accentedBuf[st.tokenAccentedStart:])
		if st.tokHasCombining {
			accTok = composeVietnameseNFCInto(ws, accTok)
		}
		st.accentedTokens = append(st.accentedTokens, accTok)
		if !st.hasSlowTu && len(accTok) >= 4 && len(accTok) <= 6 && accTok[0] == 't' && isAccentedSlowTu(accTok) {
			st.hasSlowTu = true
		}
		st.tokenAccentedStart = len(st.accentedBuf)
	}
	strTok := unsafeBytesToString(st.strippedBuf[st.tokenStrippedStart:])
	tokIdx := len(st.strippedTokens)
	st.strippedTokens = append(st.strippedTokens, strTok)
	tokHash, tokKey := hashAndKeyToken(strTok)
	st.hashes = append(st.hashes, tokHash)
	st.keys = append(st.keys, tokKey)
	st.tokenStrippedStart = len(st.strippedBuf)
	if st.tokHasNonASCII && tokIdx < 64 {
		st.nonASCIIMask |= uint64(1) << uint(tokIdx)
	}
	if len(strTok) >= 2 {
		if st.tokHasDigit {
			if st.tokHasLetter && st.tokHasLeetDigit {
				st.hasLeetCandidate = true
			}
			if !st.hasVNI && tokenMayBeVNI(strTok) {
				st.hasVNI = true
			}
		} else if !st.hasTelex && tokenMayBeTelexForOrigin(strTok, st.tokHasNonASCII) {
			st.hasTelex = true
		}
		if !st.hasAdjDup || !st.hasStretched {
			if hasAdjacentDuplicateByte(strTok) {
				st.hasAdjDup = true
				if !st.hasStretched && (tokenIsStretched(strTok) || (needAccented && st.tokHasNonASCII && tokenIsStretched(accTok))) {
					st.hasStretched = true
				}
			} else if !st.hasStretched && needAccented && st.tokHasNonASCII && len(strTok) >= 6 {
				for idx := 0; idx < len(strTok); idx++ {
					if strTok[idx] >= utf8.RuneSelf {
						if tokenIsStretched(accTok) {
							st.hasStretched = true
						}
						break
					}
				}
			}
		}
	}
	if !st.hasSingleCharRun {
		if isSingleObfCharToken(strTok) {
			st.singleRun++
			if isSingleLetterToken(strTok) {
				st.singleLetters++
			}
			if st.singleRun >= 4 && st.singleLetters >= 2 {
				st.hasSingleCharRun = true
			}
		} else {
			st.singleRun = 0
			st.singleLetters = 0
		}
	}
	if st.tokHadLeetSym {
		st.leetIdxs = append(st.leetIdxs, tokIdx)
		st.tokHadLeetSym = false
	}
	st.combMask = 0
	st.tokHasCombining = false
	st.tokHasLetter = false
	st.tokHasDigit = false
	st.tokHasLeetDigit = false
	st.tokHasNonASCII = false
	st.lastSpace = true
}

func (st *collapseScanState) appendSentenceBreak(ws *scanWorkspace, needAccented, trackClauseBreaks bool) {
	st.flushToken(ws, needAccented)
	tokCount := len(st.strippedTokens)
	if tokCount > 0 {
		if n := len(st.sentenceBreaks); n == 0 || st.sentenceBreaks[n-1] != tokCount {
			st.sentenceBreaks = append(st.sentenceBreaks, tokCount)
		}
		if trackClauseBreaks {
			if n := len(st.clauseBreaks); n == 0 || st.clauseBreaks[n-1] != tokCount {
				st.clauseBreaks = append(st.clauseBreaks, tokCount)
			}
		}
	}
	st.inWord = false
	st.sawSpaceAfterTok = false
	st.trailingInlineSep = false
}

func (st *collapseScanState) appendASCIIByte(b byte, needAccented bool) {
	st.combMask = 0
	if needAccented {
		st.accentedBuf = append(st.accentedBuf, b)
	}
	st.strippedBuf = append(st.strippedBuf, b)
	if b >= '0' && b <= '9' {
		st.tokHasDigit = true
		if b != '2' && b != '6' && b != '9' {
			st.tokHasLeetDigit = true
		}
	} else {
		st.tokHasLetter = true
	}
	st.lastSpace = false
	st.inWord = true
	st.sawSpaceAfterTok = false
	st.trailingInlineSep = false
}

func (st *collapseScanState) appendSeparator(ws *scanWorkspace, r rune, needAccented, keepSentenceBreaks, trackClauseBreaks bool) {
	hadTrailingInlineSep := st.trailingInlineSep
	wasInWord := !st.lastSpace
	st.flushToken(ws, needAccented)
	st.trailingInlineSep = false
	if keepSentenceBreaks && r == ',' {
		tokCount := len(st.strippedTokens)
		if n := len(st.commaBreaks); n == 0 || st.commaBreaks[n-1] != tokCount {
			st.commaBreaks = append(st.commaBreaks, tokCount)
		}
	}
	if trackClauseBreaks && len(st.strippedTokens) > 0 {
		recordBreak := false
		if hadTrailingInlineSep {
			recordBreak = true
		} else if r == ' ' || r == '\t' {
			st.sawSpaceAfterTok = true
		} else if r == '(' || r == '[' || r == '{' {
		} else if (r == '"' || r == '\'' || r == '“' || r == '‘') && !wasInWord && st.sawSpaceAfterTok {
		} else {
			recordBreak = true
		}
		if recordBreak {
			tokCount := len(st.strippedTokens)
			if n := len(st.clauseBreaks); n == 0 || st.clauseBreaks[n-1] != tokCount {
				st.clauseBreaks = append(st.clauseBreaks, tokCount)
			}
		}
	}
	st.inWord = false
}

func (st *collapseScanState) buildLeetMask(ws *scanWorkspace) []bool {
	if len(st.leetIdxs) == 0 {
		return nil
	}
	mask := ws.allocArenaLeetMask(len(st.strippedTokens), nil)
	for _, idx := range st.leetIdxs {
		if idx < len(mask) {
			mask[idx] = true
		}
	}
	return mask
}

func initDivergedSymbolState(ws *scanWorkspace, primary *collapseScanState, rawLen int, needAccented bool, leetBuf []int) collapseScanState {
	if cap(ws.symStrBuf) < rawLen {
		ws.symStrBuf = make([]byte, 0, rawLen)
	}
	if needAccented && cap(ws.symAccBuf) < rawLen {
		ws.symAccBuf = make([]byte, 0, rawLen)
	}
	sym := collapseScanState{
		strippedBuf:        append(ws.symStrBuf[:0], primary.strippedBuf[primary.tokenStrippedStart:]...),
		strippedTokens:     append(ws.symStrToks[:0], primary.strippedTokens...),
		hashes:             append(ws.symHashes[:0], primary.hashes...),
		keys:               append(ws.symKeys[:0], primary.keys...),
		commaBreaks:        append(ws.symCommas[:0], primary.commaBreaks...),
		sentenceBreaks:     append(ws.symSentences[:0], primary.sentenceBreaks...),
		clauseBreaks:       append(ws.symClauses[:0], primary.clauseBreaks...),
		leetIdxs:           leetBuf,
		nonASCIIMask:       primary.nonASCIIMask,
		tokenStrippedStart: 0,
		singleRun:          primary.singleRun,
		singleLetters:      primary.singleLetters,
		combMask:           primary.combMask,
		tokHasCombining:    primary.tokHasCombining,
		tokHasLetter:       primary.tokHasLetter,
		tokHasDigit:        primary.tokHasDigit,
		tokHasLeetDigit:    primary.tokHasLeetDigit,
		tokHasNonASCII:     primary.tokHasNonASCII,
		hasSlowTu:          primary.hasSlowTu,
		hasTelex:           primary.hasTelex,
		hasVNI:             primary.hasVNI,
		hasStretched:       primary.hasStretched,
		hasAdjDup:          primary.hasAdjDup,
		hasSingleCharRun:   primary.hasSingleCharRun,
		hasLeetCandidate:   primary.hasLeetCandidate,
		lastSpace:          primary.lastSpace,
		inWord:             primary.inWord,
		sawSpaceAfterTok:   primary.sawSpaceAfterTok,
		trailingInlineSep:  primary.trailingInlineSep,
	}
	if needAccented {
		sym.accentedBuf = append(ws.symAccBuf[:0], primary.accentedBuf[primary.tokenAccentedStart:]...)
		sym.accentedTokens = append(ws.symAccToks[:0], primary.accentedTokens...)
		sym.tokenAccentedStart = 0
	}
	return sym
}

func collapseObfuscatedWordsSinglePass(
	ws *scanWorkspace,
	raw string,
	wantPlain bool,
	needAccented bool,
	keepSentenceBreaks bool,
	trackClauseBreaks bool,
) collapsedPassResult {
	ws.usedCold = true
	if len(ws.collapseAccToks) > ws.dirtyCollapseAccentedTokens {
		ws.dirtyCollapseAccentedTokens = len(ws.collapseAccToks)
	}
	if len(ws.collapseStrToks) > ws.dirtyCollapseStrippedTokens {
		ws.dirtyCollapseStrippedTokens = len(ws.collapseStrToks)
	}
	if len(ws.symAccToks) > ws.dirtySymAccToks {
		ws.dirtySymAccToks = len(ws.symAccToks)
	}
	if len(ws.symStrToks) > ws.dirtySymStrToks {
		ws.dirtySymStrToks = len(ws.symStrToks)
	}
	ws.collapseAccBuf = ws.collapseAccBuf[:0]
	ws.collapseStrBuf = ws.collapseStrBuf[:0]
	ws.collapseAccToks = ws.collapseAccToks[:0]
	ws.collapseStrToks = ws.collapseStrToks[:0]
	ws.collapseHashes = ws.collapseHashes[:0]
	ws.collapseKeys = ws.collapseKeys[:0]
	ws.collapseCommas = ws.collapseCommas[:0]
	ws.collapseSentences = ws.collapseSentences[:0]
	ws.collapseClauses = ws.collapseClauses[:0]
	ws.collapseLeetIdxs = ws.collapseLeetIdxs[:0]
	ws.symHashes = ws.symHashes[:0]
	ws.symKeys = ws.symKeys[:0]
	ws.symCommas = ws.symCommas[:0]
	ws.symSentences = ws.symSentences[:0]
	ws.symClauses = ws.symClauses[:0]
	ws.symLeetIdxs = ws.symLeetIdxs[:0]
	if cap(ws.collapseStrBuf) < len(raw) {
		ws.collapseStrBuf = make([]byte, 0, len(raw))
	}
	if needAccented && cap(ws.collapseAccBuf) < len(raw) {
		ws.collapseAccBuf = make([]byte, 0, len(raw))
	}

	primary := collapseScanState{
		accentedBuf:    ws.collapseAccBuf,
		strippedBuf:    ws.collapseStrBuf,
		accentedTokens: ws.collapseAccToks,
		strippedTokens: ws.collapseStrToks,
		hashes:         ws.collapseHashes,
		keys:           ws.collapseKeys,
		commaBreaks:    ws.collapseCommas,
		sentenceBreaks: ws.collapseSentences,
		clauseBreaks:   ws.collapseClauses,
		leetIdxs:       ws.collapseLeetIdxs,
		lastSpace:      true,
	}

	var sym collapseScanState
	symDiverged := false

	for bytePos := 0; bytePos < len(raw); {
		b := raw[bytePos]
		if b < utf8.RuneSelf {
			curPos := bytePos
			bytePos++
			lower := b | 0x20
			if lower >= 'a' && lower <= 'z' {
				primary.appendASCIIByte(lower, needAccented)
				if symDiverged {
					sym.appendASCIIByte(lower, needAccented)
				}
				continue
			}
			if b == ' ' {
				primary.appendSeparator(ws, ' ', needAccented, keepSentenceBreaks, trackClauseBreaks)
				if symDiverged {
					sym.appendSeparator(ws, ' ', needAccented, keepSentenceBreaks, trackClauseBreaks)
				}
				continue
			}
			if b >= '0' && b <= '9' {
				primary.appendASCIIByte(b, needAccented)
				if symDiverged {
					sym.appendASCIIByte(b, needAccented)
				}
				continue
			}
			r := rune(b)
			if isIntraWordDelimRune(r) {
				primaryFlanked := isIntraWordFlankedSep(raw, bytePos, r, primary.inWord)
				if !primaryFlanked {
					if keepSentenceBreaks && isSentenceBreakRune(raw, curPos, r) {
						primary.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
					} else {
						primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
					}
				}
				if symDiverged && !isIntraWordFlankedSep(raw, bytePos, r, sym.inWord) {
					if keepSentenceBreaks && isSentenceBreakRune(raw, curPos, r) {
						sym.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
					} else {
						sym.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
					}
				}
				continue
			}
			if keepSentenceBreaks && isSentenceBreakRune(raw, curPos, r) {
				primary.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
				if symDiverged {
					sym.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
				}
				continue
			}
			if isIntraWordObfuscationSep(r) {
				if !primary.inWord {
					primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				} else {
					primary.trailingInlineSep = true
				}
				if symDiverged {
					if !sym.inWord {
						sym.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
					} else {
						sym.trailingInlineSep = true
					}
				}
				continue
			}
			if (b == '@' || b == '$' || b == '!') && isActiveInlineLeetSymbol(raw, curPos, r) {
				mapped := byte(mapInlineLeetSymbol(r))
				if !wantPlain {
					primary.appendASCIIByte(mapped, needAccented)
					primary.tokHadLeetSym = true
				} else {
					if !symDiverged {
						sym = initDivergedSymbolState(ws, &primary, len(raw), needAccented, ws.symLeetIdxs[:0])
						symDiverged = true
					}
					primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
					sym.appendASCIIByte(mapped, needAccented)
					sym.tokHadLeetSym = true
				}
				continue
			}
			primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
			if symDiverged {
				sym.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
			}
			continue
		}

		curPos := bytePos
		if entry, vSize := lookupVietnameseUTF8Entry(raw, bytePos); vSize > 0 {
			bytePos += vSize
			if needAccented {
				if entry.utf8Len == 2 {
					primary.accentedBuf = append(primary.accentedBuf, entry.utf8Bytes[0], entry.utf8Bytes[1])
				} else {
					primary.accentedBuf = append(primary.accentedBuf, entry.utf8Bytes[0], entry.utf8Bytes[1], entry.utf8Bytes[2])
				}
			}
			primary.strippedBuf = append(primary.strippedBuf, entry.stripped)
			primary.combMask = 0
			primary.tokHasLetter = true
			primary.tokHasNonASCII = true
			primary.lastSpace = false
			primary.inWord = true
			primary.sawSpaceAfterTok = false
			primary.trailingInlineSep = false
			if symDiverged {
				if needAccented {
					if entry.utf8Len == 2 {
						sym.accentedBuf = append(sym.accentedBuf, entry.utf8Bytes[0], entry.utf8Bytes[1])
					} else {
						sym.accentedBuf = append(sym.accentedBuf, entry.utf8Bytes[0], entry.utf8Bytes[1], entry.utf8Bytes[2])
					}
				}
				sym.strippedBuf = append(sym.strippedBuf, entry.stripped)
				sym.combMask = 0
				sym.tokHasLetter = true
				sym.tokHasNonASCII = true
				sym.lastSpace = false
				sym.inWord = true
				sym.sawSpaceAfterTok = false
				sym.trailingInlineSep = false
			}
			continue
		}

		r, size := utf8.DecodeRuneInString(raw[bytePos:])
		bytePos += size

		if isIgnoredInvisibleRune(r) {
			continue
		}
		r = foldConfusableRune(r)
		if r >= utf8.RuneSelf && unicode.Is(unicode.Latin, r) {
			if base, ok := stripLatinDiacriticRune(r); ok {
				r = base
			}
		}

		if isIntraWordDelimRune(r) || isPictographObfSepRune(r) {
			if !isIntraWordFlankedSep(raw, bytePos, r, primary.inWord) {
				if keepSentenceBreaks && isSentenceBreakRune(raw, curPos, r) {
					primary.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
				} else {
					primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				}
			}
			if symDiverged && !isIntraWordFlankedSep(raw, bytePos, r, sym.inWord) {
				if keepSentenceBreaks && isSentenceBreakRune(raw, curPos, r) {
					sym.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
				} else {
					sym.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				}
			}
			continue
		}

		if keepSentenceBreaks && isSentenceBreakRune(raw, curPos, r) {
			primary.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
			if symDiverged {
				sym.appendSentenceBreak(ws, needAccented, trackClauseBreaks)
			}
			continue
		}

		if isIntraWordObfuscationSep(r) {
			if !primary.inWord {
				primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
			} else {
				primary.trailingInlineSep = true
			}
			if symDiverged {
				if !sym.inWord {
					sym.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				} else {
					sym.trailingInlineSep = true
				}
			}
			continue
		}
		if isActiveInlineLeetSymbol(raw, curPos, r) {
			mapped := byte(mapInlineLeetSymbol(r))
			if !wantPlain {
				primary.appendASCIIByte(mapped, needAccented)
				primary.tokHadLeetSym = true
			} else {
				if !symDiverged {
					sym = initDivergedSymbolState(ws, &primary, len(raw), needAccented, ws.symLeetIdxs[:0])
					symDiverged = true
				}
				primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				sym.appendASCIIByte(mapped, needAccented)
				sym.tokHadLeetSym = true
			}
			continue
		}

		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				lower := byte(r + ('a' - 'A'))
				primary.appendASCIIByte(lower, needAccented)
				if symDiverged {
					sym.appendASCIIByte(lower, needAccented)
				}
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				primary.appendASCIIByte(byte(r), needAccented)
				if symDiverged {
					sym.appendASCIIByte(byte(r), needAccented)
				}
			} else {
				primary.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				if symDiverged {
					sym.appendSeparator(ws, r, needAccented, keepSentenceBreaks, trackClauseBreaks)
				}
			}
			continue
		}

		if unicode.Is(unicode.Mn, r) {
			if bit := vietnameseCombiningMarkBit(r); bit != 0 {
				if primary.inWord && needAccented && primary.combMask&bit == 0 {
					primary.combMask |= bit
					primary.tokHasCombining = true
					primary.tokHasNonASCII = true
					primary.accentedBuf = utf8.AppendRune(primary.accentedBuf, r)
				}
				if symDiverged && sym.inWord && needAccented && sym.combMask&bit == 0 {
					sym.combMask |= bit
					sym.tokHasCombining = true
					sym.tokHasNonASCII = true
					sym.accentedBuf = utf8.AppendRune(sym.accentedBuf, r)
				}
			}
			continue
		}

		accRune := unicode.ToLower(r)
		strRune := StripVietnameseRune(r)
		if unicode.IsLetter(strRune) || unicode.IsDigit(strRune) {
			isLetter := unicode.IsLetter(strRune)
			if needAccented {
				primary.accentedBuf = utf8.AppendRune(primary.accentedBuf, accRune)
			}
			primary.strippedBuf = utf8.AppendRune(primary.strippedBuf, strRune)
			primary.combMask = 0
			if isLetter {
				primary.tokHasLetter = true
			} else {
				primary.tokHasDigit = true
			}
			primary.tokHasNonASCII = true
			primary.lastSpace = false
			primary.inWord = true
			primary.sawSpaceAfterTok = false
			primary.trailingInlineSep = false
			if symDiverged {
				if needAccented {
					sym.accentedBuf = utf8.AppendRune(sym.accentedBuf, accRune)
				}
				sym.strippedBuf = utf8.AppendRune(sym.strippedBuf, strRune)
				sym.combMask = 0
				if isLetter {
					sym.tokHasLetter = true
				} else {
					sym.tokHasDigit = true
				}
				sym.tokHasNonASCII = true
				sym.lastSpace = false
				sym.inWord = true
				sym.sawSpaceAfterTok = false
				sym.trailingInlineSep = false
			}
		} else {
			primary.appendSeparator(ws, r, needAccented, false, trackClauseBreaks)
			if symDiverged {
				sym.appendSeparator(ws, r, needAccented, false, trackClauseBreaks)
			}
		}
	}

	primary.flushToken(ws, needAccented)
	ws.collapseAccBuf = primary.accentedBuf
	ws.collapseStrBuf = primary.strippedBuf
	ws.collapseAccToks = primary.accentedTokens
	ws.collapseStrToks = primary.strippedTokens
	ws.collapseHashes = primary.hashes
	ws.collapseKeys = primary.keys
	ws.collapseCommas = primary.commaBreaks
	ws.collapseSentences = primary.sentenceBreaks
	ws.collapseClauses = primary.clauseBreaks
	ws.collapseLeetIdxs = primary.leetIdxs

	if !wantPlain {
		return collapsedPassResult{
			symbolAccented:      primary.accentedTokens,
			symbolStripped:      primary.strippedTokens,
			symHashes:           primary.hashes,
			symKeys:             primary.keys,
			symCommas:           primary.commaBreaks,
			symSentences:        primary.sentenceBreaks,
			symClauses:          primary.clauseBreaks,
			symLeetMask:         primary.buildLeetMask(ws),
			symHasSlowTu:        primary.hasSlowTu,
			symHasTelex:         primary.hasTelex,
			symHasVNI:           primary.hasVNI,
			symHasStretched:     primary.hasStretched,
			symHasAdjDup:        primary.hasAdjDup,
			symHasSingleCharRun: primary.hasSingleCharRun,
			symHasLeetCandidate: primary.hasLeetCandidate,
			symMapped:           len(primary.leetIdxs) > 0,
		}
	}
	if !symDiverged {
		return collapsedPassResult{
			plainAccented:         primary.accentedTokens,
			plainStripped:         primary.strippedTokens,
			plainHashes:           primary.hashes,
			plainKeys:             primary.keys,
			plainCommas:           primary.commaBreaks,
			plainSentences:        primary.sentenceBreaks,
			plainClauses:          primary.clauseBreaks,
			plainNonASCIIMask:     primary.nonASCIIMask,
			plainHasSlowTu:        primary.hasSlowTu,
			plainHasTelex:         primary.hasTelex,
			plainHasVNI:           primary.hasVNI,
			plainHasStretched:     primary.hasStretched,
			plainHasAdjDup:        primary.hasAdjDup,
			plainHasSingleCharRun: primary.hasSingleCharRun,
			plainHasLeetCandidate: primary.hasLeetCandidate,
			symbolAccented:        primary.accentedTokens,
			symbolStripped:        primary.strippedTokens,
			symHashes:             primary.hashes,
			symKeys:               primary.keys,
			symCommas:             primary.commaBreaks,
			symSentences:          primary.sentenceBreaks,
			symClauses:            primary.clauseBreaks,
			symHasSlowTu:          primary.hasSlowTu,
			symHasTelex:           primary.hasTelex,
			symHasVNI:             primary.hasVNI,
			symHasStretched:       primary.hasStretched,
			symHasAdjDup:          primary.hasAdjDup,
			symHasSingleCharRun:   primary.hasSingleCharRun,
			symHasLeetCandidate:   primary.hasLeetCandidate,
		}
	}

	sym.flushToken(ws, needAccented)
	ws.symAccBuf = sym.accentedBuf
	ws.symStrBuf = sym.strippedBuf
	ws.symAccToks = sym.accentedTokens
	ws.symStrToks = sym.strippedTokens
	ws.symHashes = sym.hashes
	ws.symKeys = sym.keys
	ws.symCommas = sym.commaBreaks
	ws.symSentences = sym.sentenceBreaks
	ws.symClauses = sym.clauseBreaks
	ws.symLeetIdxs = sym.leetIdxs
	return collapsedPassResult{
		plainAccented:         primary.accentedTokens,
		plainStripped:         primary.strippedTokens,
		plainHashes:           primary.hashes,
		plainKeys:             primary.keys,
		plainCommas:           primary.commaBreaks,
		plainSentences:        primary.sentenceBreaks,
		plainClauses:          primary.clauseBreaks,
		plainNonASCIIMask:     primary.nonASCIIMask,
		plainHasSlowTu:        primary.hasSlowTu,
		plainHasTelex:         primary.hasTelex,
		plainHasVNI:           primary.hasVNI,
		plainHasStretched:     primary.hasStretched,
		plainHasAdjDup:        primary.hasAdjDup,
		plainHasSingleCharRun: primary.hasSingleCharRun,
		plainHasLeetCandidate: primary.hasLeetCandidate,
		symbolAccented:        sym.accentedTokens,
		symbolStripped:        sym.strippedTokens,
		symHashes:             sym.hashes,
		symKeys:               sym.keys,
		symCommas:             sym.commaBreaks,
		symSentences:          sym.sentenceBreaks,
		symClauses:            sym.clauseBreaks,
		symLeetMask:           sym.buildLeetMask(ws),
		symHasSlowTu:          sym.hasSlowTu,
		symHasTelex:           sym.hasTelex,
		symHasVNI:             sym.hasVNI,
		symHasStretched:       sym.hasStretched,
		symHasAdjDup:          sym.hasAdjDup,
		symHasSingleCharRun:   sym.hasSingleCharRun,
		symHasLeetCandidate:   sym.hasLeetCandidate,
		symMapped:             true,
	}
}

type leetDecodeResult struct {
	accented         []string
	stripped         []string
	hashes           []uint32
	keys             []uint64
	leetMask         []bool
	changed          bool
	hasOneInMixed    bool
	hasStandaloneOne bool
	changedStretched bool
	changedTelex     bool
	changedVNI       bool
}

func decodeMixedLeetTokens(ws *scanWorkspace, accTokens, strTokens []string, baseHashes []uint32, baseKeys []uint64, baseLeetMask []bool, oneMapping rune, needAccented bool) leetDecodeResult {
	var outStr []string
	var outAcc []string
	var outHashes []uint32
	var outKeys []uint64
	var outLeetMask []bool
	hasHashes := len(baseHashes) == len(strTokens)
	hasKeys := len(baseKeys) == len(strTokens)
	res := leetDecodeResult{
		accented: accTokens,
		stripped: strTokens,
		hashes:   baseHashes,
		keys:     baseKeys,
		leetMask: baseLeetMask,
	}

	for idx, tok := range strTokens {
		if len(tok) == 1 && tok[0] == '1' {
			res.hasStandaloneOne = true
			continue
		}
		if oneMapping == 'l' && tok == "no1" && (idx >= len(accTokens) || accTokens[idx] == tok) {
			res.hasOneInMixed = true
			continue
		}
		decoded, changed, hasOne := decodeMixedLeetTokenInfoInto(ws, tok, oneMapping)
		if hasOne {
			res.hasOneInMixed = true
		}
		if !changed {
			continue
		}
		if !res.changed {
			res.changed = true
			outStr = ws.allocArenaTokens(strTokens)
			if hasHashes {
				outHashes = ws.allocArenaHashes(baseHashes)
			}
			if hasKeys {
				outKeys = ws.allocArenaKeys(baseKeys)
			}
			if needAccented && len(accTokens) > 0 {
				outAcc = ws.allocArenaTokens(accTokens)
			}
			outLeetMask = ws.allocArenaLeetMask(len(strTokens), baseLeetMask)
		}
		outStr[idx] = decoded
		if hasHashes || hasKeys {
			h, k := hashAndKeyToken(decoded)
			if hasHashes {
				outHashes[idx] = h
			}
			if hasKeys {
				outKeys[idx] = k
			}
		}
		outLeetMask[idx] = true
		if !res.changedStretched && (tokenIsStretched(decoded) || hasAdjacentDuplicateByte(decoded)) {
			res.changedStretched = true
		}
		if !res.changedTelex && tokenMayBeTelexForOrigin(decoded, idx < len(accTokens) && accTokens[idx] != tok) {
			res.changedTelex = true
		}
		if !res.changedVNI && tokenMayBeVNI(decoded) {
			res.changedVNI = true
		}
		if needAccented && idx < len(outAcc) {
			if outAcc[idx] == tok {
				outAcc[idx] = decoded
			} else if decodedAcc, accChanged, _ := decodeMixedLeetTokenInfoInto(ws, outAcc[idx], oneMapping); accChanged {
				outAcc[idx] = decodedAcc
				if !res.changedStretched && tokenIsStretched(decodedAcc) {
					res.changedStretched = true
				}
			}
		}
	}
	if !res.changed {
		return res
	}
	res.accented = outAcc
	res.stripped = outStr
	res.hashes = outHashes
	res.keys = outKeys
	res.leetMask = outLeetMask
	return res
}

func decodeMixedLeetTokenInto(ws *scanWorkspace, token string, oneMapping rune) (string, bool) {
	decoded, changed, _ := decodeMixedLeetTokenInfoInto(ws, token, oneMapping)
	return decoded, changed
}

func decodeMixedLeetTokenInfoInto(ws *scanWorkspace, token string, oneMapping rune) (string, bool, bool) {
	var stackBuf [64]byte
	out, changed, hasOne, _ := decodeMixedLeetBytes(token, oneMapping, stackBuf[:0])
	if !changed {
		return token, false, false
	}
	return ws.appendArenaString(out), true, hasOne
}

func decodeMixedLeetBytes(token string, oneMapping rune, dst []byte) ([]byte, bool, bool, bool) {
	hasLetter := false
	hasLeetDigit := false
	hasOne := false
	hasNonLeetDigit := false
	allASCII := true
	n := len(token)
	for i := 0; i < n; i++ {
		ch := token[i]
		if ch >= utf8.RuneSelf {
			allASCII = false
			break
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			hasLetter = true
		} else if ch >= '0' && ch <= '9' {
			if ch == '2' || ch == '6' || ch == '9' {
				hasNonLeetDigit = true
			} else {
				hasLeetDigit = true
				if ch == '1' {
					hasOne = true
				}
			}
		}
	}
	if allASCII {
		if !hasLetter || !hasLeetDigit {
			return nil, false, false, false
		}
		buf := dst[:0]
		if cap(buf) < n {
			buf = make([]byte, 0, n)
		}
		oneByte := byte(oneMapping)
		for i := 0; i < n; i++ {
			ch := token[i]
			switch ch {
			case '0':
				ch = 'o'
			case '1':
				ch = oneByte
			case '3':
				ch = 'e'
			case '4':
				ch = 'a'
			case '5':
				ch = 's'
			case '7':
				ch = 't'
			case '8':
				ch = 'b'
			}
			buf = append(buf, ch)
		}
		return buf, true, hasOne, hasNonLeetDigit
	}

	hasLetter = false
	hasLeetDigit = false
	hasOne = false
	hasNonLeetDigit = false
	for _, r := range token {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= utf8.RuneSelf && unicode.IsLetter(r)) {
			hasLetter = true
		} else if r >= '0' && r <= '9' {
			if r == '2' || r == '6' || r == '9' {
				hasNonLeetDigit = true
			} else {
				hasLeetDigit = true
				if r == '1' {
					hasOne = true
				}
			}
		}
	}
	if !hasLetter || !hasLeetDigit {
		return nil, false, false, false
	}

	buf := dst[:0]
	if cap(buf) < n {
		buf = make([]byte, 0, n)
	}
	for _, r := range token {
		switch r {
		case '0':
			buf = append(buf, 'o')
		case '1':
			buf = append(buf, byte(oneMapping))
		case '3':
			buf = append(buf, 'e')
		case '4':
			buf = append(buf, 'a')
		case '5':
			buf = append(buf, 's')
		case '7':
			buf = append(buf, 't')
		case '8':
			buf = append(buf, 'b')
		default:
			buf = utf8.AppendRune(buf, r)
		}
	}
	return buf, true, hasOne, hasNonLeetDigit
}

type squashResult struct {
	accented     []string
	stripped     []string
	hashes       []uint32
	keys         []uint64
	changed      bool
	hasSlowTu    bool
	changedTelex bool
	changedVNI   bool
}

func squashTokenPair(ws *scanWorkspace, accented, stripped []string, baseHashes []uint32, baseKeys []uint64, maxRepeat int, needAccented bool) squashResult {
	hasHashes := len(baseHashes) == len(stripped)
	hasKeys := len(baseKeys) == len(stripped)
	if !needAccented || len(accented) == 0 || slicesSameHeader(accented, stripped) {
		sqStr, sqHashes, sqKeys, changed, hasSlowTu, changedTelex, changedVNI := squashTokens(ws, stripped, baseHashes, baseKeys, maxRepeat)
		if !changed {
			return squashResult{accented: accented, stripped: stripped, hashes: baseHashes, keys: baseKeys}
		}
		var outAcc []string
		if needAccented && len(accented) > 0 {
			outAcc = sqStr
		}
		return squashResult{
			accented:     outAcc,
			stripped:     sqStr,
			hashes:       sqHashes,
			keys:         sqKeys,
			changed:      true,
			hasSlowTu:    hasSlowTu,
			changedTelex: changedTelex,
			changedVNI:   changedVNI,
		}
	}

	var outStr []string
	var outAcc []string
	var outHashes []uint32
	var outKeys []uint64
	res := squashResult{accented: accented, stripped: stripped, hashes: baseHashes, keys: baseKeys}

	for idx, strTok := range stripped {
		sqStr, strChanged := squashTokenRepeatsInto(ws, strTok, maxRepeat)
		if !strChanged {
			continue
		}
		accTok := ""
		if idx < len(accented) {
			accTok = accented[idx]
		}
		var sqAcc string
		var accChanged bool
		if accTok == strTok {
			sqAcc = sqStr
			accChanged = true
		} else if idx < len(accented) {
			sqAcc, accChanged = squashTokenRepeatsInto(ws, accTok, maxRepeat)
		}
		if !res.changed {
			res.changed = true
			outStr = ws.allocArenaTokens(stripped)
			outAcc = ws.allocArenaTokens(accented)
			if hasHashes {
				outHashes = ws.allocArenaHashes(baseHashes)
			}
			if hasKeys {
				outKeys = ws.allocArenaKeys(baseKeys)
			}
		}
		if strChanged {
			outStr[idx] = sqStr
			if hasHashes || hasKeys {
				h, k := hashAndKeyToken(sqStr)
				if hasHashes {
					outHashes[idx] = h
				}
				if hasKeys {
					outKeys[idx] = k
				}
			}
			if !res.changedTelex && tokenMayBeTelexForOrigin(sqStr, accTok != strTok) {
				res.changedTelex = true
			}
			if !res.changedVNI && tokenMayBeVNI(sqStr) {
				res.changedVNI = true
			}
		}
		if accChanged {
			outAcc[idx] = sqAcc
			if !res.hasSlowTu && len(sqAcc) >= 4 && len(sqAcc) <= 6 && sqAcc[0] == 't' && isAccentedSlowTu(sqAcc) {
				res.hasSlowTu = true
			}
		}
	}
	if !res.changed {
		return res
	}
	res.accented = outAcc
	res.stripped = outStr
	res.hashes = outHashes
	res.keys = outKeys
	return res
}

func squashTokens(ws *scanWorkspace, tokens []string, baseHashes []uint32, baseKeys []uint64, maxRepeat int) ([]string, []uint32, []uint64, bool, bool, bool, bool) {
	var out []string
	var outHashes []uint32
	var outKeys []uint64
	hasHashes := len(baseHashes) == len(tokens)
	hasKeys := len(baseKeys) == len(tokens)
	changed := false
	hasSlowTu := false
	changedTelex := false
	changedVNI := false
	for idx, tok := range tokens {
		squashed, tokChanged := squashTokenRepeatsInto(ws, tok, maxRepeat)
		if tokChanged {
			if !changed {
				changed = true
				out = ws.allocArenaTokens(tokens)
				if hasHashes {
					outHashes = ws.allocArenaHashes(baseHashes)
				}
				if hasKeys {
					outKeys = ws.allocArenaKeys(baseKeys)
				}
			}
			out[idx] = squashed
			if hasHashes || hasKeys {
				h, k := hashAndKeyToken(squashed)
				if hasHashes {
					outHashes[idx] = h
				}
				if hasKeys {
					outKeys[idx] = k
				}
			}
			if !changedTelex && tokenMayBeTelex(squashed) {
				changedTelex = true
			}
			if !changedVNI && tokenMayBeVNI(squashed) {
				changedVNI = true
			}
			if !hasSlowTu && len(squashed) >= 4 && len(squashed) <= 6 && squashed[0] == 't' && isAccentedSlowTu(squashed) {
				hasSlowTu = true
			}
		}
	}
	if !changed {
		return tokens, baseHashes, baseKeys, false, false, false, false
	}
	return out, outHashes, outKeys, true, hasSlowTu, changedTelex, changedVNI
}

func squashTokenRepeatsInto(ws *scanWorkspace, token string, maxRepeat int) (string, bool) {
	var stackBuf [64]byte
	out, changed := squashTokenRepeatsBytes(token, maxRepeat, stackBuf[:0])
	if !changed {
		return token, false
	}
	return ws.appendArenaString(out), true
}

func isBenignDoubleLetterASCII(token string) bool {
	switch token {
	case "sheet", "shiite", "noll", "doddy", "pedee", "cannot", "will":
		return true
	default:
		return false
	}
}

func squashTokenRepeatsBytes(token string, maxRepeat int, dst []byte) ([]byte, bool) {
	tokenLen := len(token)
	if tokenLen <= maxRepeat {
		return nil, false
	}
	allASCII := true
	needsRewrite := false
	var prevBaseByte byte
	var prevByte byte
	baseRunLen := 0
	sameRunLen := 0
	for i := 0; i < tokenLen; i++ {
		ch := token[i]
		if ch >= utf8.RuneSelf {
			allASCII = false
			break
		}
		lower := ch | 0x20
		if lower >= 'a' && lower <= 'z' {
			if lower == prevBaseByte {
				baseRunLen++
				if ch == prevByte {
					sameRunLen++
				} else {
					prevByte = ch
					sameRunLen = 1
				}
				if sameRunLen > maxRepeat || (baseRunLen >= 3 && baseRunLen > maxRepeat) {
					needsRewrite = true
				}
			} else {
				prevBaseByte = lower
				prevByte = ch
				baseRunLen = 1
				sameRunLen = 1
			}
		} else {
			prevBaseByte = 0
			prevByte = ch
			baseRunLen = 1
			sameRunLen = 1
		}
	}
	if allASCII {
		if !needsRewrite || (maxRepeat == 1 && isBenignDoubleLetterASCII(token)) {
			return nil, false
		}
		buf := dst[:0]
		if cap(buf) < tokenLen {
			buf = make([]byte, 0, tokenLen)
		}
		for pos := 0; pos < tokenLen; {
			firstCh := token[pos]
			firstBase := firstCh | 0x20
			if firstBase < 'a' || firstBase > 'z' {
				buf = append(buf, firstCh)
				pos++
				continue
			}
			runStart := pos
			pos++
			allSame := true
			for pos < tokenLen {
				nextCh := token[pos]
				if (nextCh | 0x20) != firstBase {
					break
				}
				if nextCh != firstCh {
					allSame = false
				}
				pos++
			}
			runCount := pos - runStart
			if allSame {
				keep := min(runCount, maxRepeat)
				for range keep {
					buf = append(buf, firstCh)
				}
				continue
			}
			if runCount < 3 || runCount <= maxRepeat {
				buf = append(buf, token[runStart:pos]...)
				continue
			}
			buf = append(buf, firstCh)
			if maxRepeat >= 2 {
				secondary := firstCh
				for scan := runStart + 1; scan < pos; scan++ {
					if token[scan] != firstCh {
						secondary = token[scan]
						break
					}
				}
				for i := 1; i < maxRepeat; i++ {
					buf = append(buf, secondary)
				}
			}
		}
		return buf, true
	}

	var prevBase rune
	var prevRune rune
	baseRunLen = 0
	sameRunLen = 0
	needsRewrite = false
	for bytePos := 0; bytePos < tokenLen; {
		ch := token[bytePos]
		if ch < utf8.RuneSelf {
			isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
			r := rune(ch)
			base := r
			if ch >= 'A' && ch <= 'Z' {
				base = r + ('a' - 'A')
			}
			if isLetter && base == prevBase {
				baseRunLen++
				if r == prevRune {
					sameRunLen++
				} else {
					sameRunLen = 1
				}
				if sameRunLen > maxRepeat || (baseRunLen >= 3 && baseRunLen > maxRepeat) ||
					(maxRepeat == 1 && baseRunLen == 2 && r != prevRune && (r >= utf8.RuneSelf || prevRune >= utf8.RuneSelf) && !(isVietnameseHornU(prevRune) && r == 'u')) {
					needsRewrite = true
					break
				}
				if r != prevRune {
					prevRune = r
				}
			} else {
				if isLetter {
					prevBase = base
				} else {
					prevBase = 0
				}
				prevRune = r
				baseRunLen = 1
				sameRunLen = 1
			}
			bytePos++
			continue
		}
		r, size := utf8.DecodeRuneInString(token[bytePos:])
		isLetter := unicode.IsLetter(r)
		base := StripVietnameseRune(r)
		if isLetter && base == prevBase {
			baseRunLen++
			if r == prevRune {
				sameRunLen++
			} else {
				sameRunLen = 1
			}
			if sameRunLen > maxRepeat || (baseRunLen >= 3 && baseRunLen > maxRepeat) ||
				(maxRepeat == 1 && baseRunLen == 2 && r != prevRune && (r >= utf8.RuneSelf || prevRune >= utf8.RuneSelf) && !(isVietnameseHornU(prevRune) && r == 'u')) {
				needsRewrite = true
				break
			}
			if r != prevRune {
				prevRune = r
			}
		} else {
			if isLetter {
				prevBase = base
			} else {
				prevBase = 0
			}
			prevRune = r
			baseRunLen = 1
			sameRunLen = 1
		}
		bytePos += size
	}
	if !needsRewrite {
		return nil, false
	}
	buf := dst[:0]
	if cap(buf) < tokenLen {
		buf = make([]byte, 0, tokenLen)
	}
	for bytePos := 0; bytePos < tokenLen; {
		var firstRune rune
		var firstBase rune
		var size int
		var isLetter bool
		ch := token[bytePos]
		if ch < utf8.RuneSelf {
			firstRune = rune(ch)
			size = 1
			isLetter = (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
			firstBase = firstRune
			if ch >= 'A' && ch <= 'Z' {
				firstBase = firstRune + ('a' - 'A')
			}
		} else {
			firstRune, size = utf8.DecodeRuneInString(token[bytePos:])
			isLetter = unicode.IsLetter(firstRune)
			firstBase = StripVietnameseRune(firstRune)
		}
		if !isLetter {
			buf = append(buf, token[bytePos:bytePos+size]...)
			bytePos += size
			continue
		}
		runStart := bytePos
		bytePos += size
		runCount := 1
		allSame := true
		lastRuneInRun := firstRune
		var accentedRune rune
		accentedHasTone := false
		if firstRune >= utf8.RuneSelf {
			accentedRune = firstRune
			if _, tone, ok := lookupVietnameseVowelTone(firstRune); ok && tone != 0 {
				accentedHasTone = true
			}
		}
		for bytePos < tokenLen {
			var nextRune rune
			var nextBase rune
			var nextSize int
			var nextIsLetter bool
			nextCh := token[bytePos]
			if nextCh < utf8.RuneSelf {
				nextRune = rune(nextCh)
				nextSize = 1
				nextIsLetter = (nextCh >= 'a' && nextCh <= 'z') || (nextCh >= 'A' && nextCh <= 'Z')
				nextBase = nextRune
				if nextCh >= 'A' && nextCh <= 'Z' {
					nextBase = nextRune + ('a' - 'A')
				}
			} else {
				nextRune, nextSize = utf8.DecodeRuneInString(token[bytePos:])
				nextIsLetter = unicode.IsLetter(nextRune)
				nextBase = StripVietnameseRune(nextRune)
			}
			if !nextIsLetter || nextBase != firstBase {
				break
			}
			if nextRune != firstRune {
				allSame = false
			}
			lastRuneInRun = nextRune
			if nextRune >= utf8.RuneSelf {
				_, tone, ok := lookupVietnameseVowelTone(nextRune)
				nextHasTone := ok && tone != 0
				if accentedRune == 0 || (!accentedHasTone && nextHasTone) {
					accentedRune = nextRune
					accentedHasTone = nextHasTone
				}
			}
			runCount++
			bytePos += nextSize
		}
		runEnd := bytePos
		if allSame {
			keep := min(runCount, maxRepeat)
			for range keep {
				buf = utf8.AppendRune(buf, firstRune)
			}
			continue
		}
		if runCount == 2 {
			if maxRepeat == 1 && accentedRune != 0 && !(isVietnameseHornU(firstRune) && lastRuneInRun == 'u') {
				buf = utf8.AppendRune(buf, accentedRune)
			} else {
				buf = append(buf, token[runStart:runEnd]...)
			}
			continue
		}
		if runCount < 3 || runCount <= maxRepeat {
			buf = append(buf, token[runStart:runEnd]...)
			continue
		}
		primary := accentedRune
		if primary == 0 {
			primary = firstRune
		}
		buf = utf8.AppendRune(buf, primary)
		if maxRepeat >= 2 {
			var secondaryRune rune
			for scan := runStart; scan < runEnd; {
				scanRune, scanSize := utf8.DecodeRuneInString(token[scan:])
				scan += scanSize
				if scanRune != primary {
					secondaryRune = scanRune
					break
				}
			}
			if secondaryRune == 0 {
				secondaryRune = primary
			}
			for i := 1; i < maxRepeat; i++ {
				buf = utf8.AppendRune(buf, secondaryRune)
			}
		}
	}
	return buf, true
}

type joinedRunResult struct {
	accented                []string
	stripped                []string
	hashes                  []uint32
	keys                    []uint64
	commaBreaks             []int
	sentenceBreaks          []int
	clauseBreaks            []int
	leetMask                []bool
	hasSlowTu               bool
	hasUnaccentedSplitTuVan bool
	hasStretched            bool
	hasAdjDup               bool
	hasTelex                bool
	hasVNI                  bool
	hasLeetCandidate        bool
	hasMixedOne             bool
}

func collapseSingleObfCharRuns(ws *scanWorkspace, accented, stripped []string, baseHashes []uint32, baseKeys []uint64, commaBreaks, sentenceBreaks, clauseBreaks []int, baseLeetMask []bool, decodeLeet bool, oneMapping rune) joinedRunResult {
	n := len(stripped)
	hasAccented := len(accented) == n
	hasHashes := len(baseHashes) == n
	hasKeys := len(baseKeys) == n
	outStr := ws.reserveArenaTokens(n)
	var outAcc []string
	if hasAccented {
		outAcc = ws.reserveArenaTokens(n)
	}
	var outHashes []uint32
	if hasHashes {
		outHashes = ws.reserveArenaHashes(n)
	}
	var outKeys []uint64
	if hasKeys {
		outKeys = ws.reserveArenaKeys(n)
	}
	var outCommas []int
	if len(commaBreaks) > 0 {
		outCommas = ws.reserveArenaCommas(len(commaBreaks))
	}
	var outSentences []int
	if len(sentenceBreaks) > 0 {
		outSentences = ws.reserveArenaSentences(len(sentenceBreaks))
	}
	var outClauses []int
	if len(clauseBreaks) > 0 {
		outClauses = ws.reserveArenaCommas(len(clauseBreaks))
	}
	var leetIdxStack [16]int
	leetIdxs := leetIdxStack[:0]
	hasSlowTu := false
	hasStretched := false
	hasAdjDup := false
	hasTelex := false
	hasVNI := false
	hasLeetCandidate := false
	hasMixedOne := false

	trackOutToken := func(strTok, accTok string) {
		nonASCII := hasAccented && accTok != strTok
		if !hasVNI && tokenMayBeVNI(strTok) {
			hasVNI = true
		}
		if !hasTelex && tokenMayBeTelexForOrigin(strTok, nonASCII) {
			hasTelex = true
		}
		if !hasAdjDup || !hasStretched {
			if hasAdjacentDuplicateByte(strTok) {
				hasAdjDup = true
				if !hasStretched && (tokenIsStretched(strTok) || (nonASCII && tokenIsStretched(accTok))) {
					hasStretched = true
				}
			} else if !hasStretched && nonASCII && tokenIsStretched(accTok) {
				hasStretched = true
			}
		}
		if !hasLeetCandidate || !hasMixedOne {
			tokHasLetter := false
			tokHasLeetDigit := false
			tokHasOne := false
			for i := 0; i < len(strTok); i++ {
				ch := strTok[i]
				if ch >= utf8.RuneSelf {
					for _, r := range strTok[i:] {
						if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= utf8.RuneSelf && unicode.IsLetter(r)) {
							tokHasLetter = true
						} else if isLeetDigit(r) {
							tokHasLeetDigit = true
							if r == '1' {
								tokHasOne = true
							}
						}
					}
					break
				}
				if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
					tokHasLetter = true
				} else if ch >= '0' && ch <= '8' && ch != '2' && ch != '6' {
					tokHasLeetDigit = true
					if ch == '1' {
						tokHasOne = true
					}
				}
			}
			if tokHasLetter {
				if tokHasLeetDigit {
					hasLeetCandidate = true
				}
				if tokHasOne {
					hasMixedOne = true
				}
			}
		}
	}

	commaCursor := 0
	for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] <= 0 {
		if commaBreaks[commaCursor] == 0 {
			outCommas = append(outCommas, 0)
		}
		commaCursor++
	}
	sentenceCursor := 0
	for sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] <= 0 {
		if sentenceBreaks[sentenceCursor] == 0 {
			outSentences = append(outSentences, 0)
		}
		sentenceCursor++
	}
	clauseCursor := 0
	for clauseCursor < len(clauseBreaks) && clauseBreaks[clauseCursor] <= 0 {
		if clauseBreaks[clauseCursor] == 0 {
			outClauses = append(outClauses, 0)
		}
		clauseCursor++
	}

	var strJoinStack [64]byte
	var accJoinStack [64]byte

	for idx := 0; idx < n; {
		for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] < idx {
			commaCursor++
		}
		if commaCursor < len(commaBreaks) && commaBreaks[commaCursor] == idx {
			outIdx := len(outStr)
			if len(outCommas) == 0 || outCommas[len(outCommas)-1] != outIdx {
				outCommas = append(outCommas, outIdx)
			}
			commaCursor++
		}
		for sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] < idx {
			sentenceCursor++
		}
		if sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] == idx {
			outIdx := len(outStr)
			if outIdx > 0 && (len(outSentences) == 0 || outSentences[len(outSentences)-1] != outIdx) {
				outSentences = append(outSentences, outIdx)
			}
			sentenceCursor++
		}
		for clauseCursor < len(clauseBreaks) && clauseBreaks[clauseCursor] < idx {
			clauseCursor++
		}
		if clauseCursor < len(clauseBreaks) && clauseBreaks[clauseCursor] == idx {
			outIdx := len(outStr)
			if len(outClauses) == 0 || outClauses[len(outClauses)-1] != outIdx {
				outClauses = append(outClauses, outIdx)
			}
			clauseCursor++
		}
		if isSingleObfCharToken(stripped[idx]) {
			end := idx
			letterCount := 0
			for end < n && isSingleObfCharToken(stripped[end]) {
				if end > idx && commaCursor < len(commaBreaks) && commaBreaks[commaCursor] == end {
					break
				}
				if end > idx && sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] == end {
					break
				}
				if isSingleLetterToken(stripped[end]) {
					letterCount++
				}
				end++
			}
			if end-idx >= 4 && letterCount >= 2 {
				strJoin := strJoinStack[:0]
				accJoin := accJoinStack[:0]
				runHadLeet := false
				for pos := idx; pos < end; pos++ {
					if hasAccented {
						accJoin = append(accJoin, accented[pos]...)
					}
					strJoin = append(strJoin, stripped[pos]...)
					if baseLeetMask != nil && pos < len(baseLeetMask) && baseLeetMask[pos] {
						runHadLeet = true
					}
				}
				joinedStr := ws.appendArenaString(strJoin)
				var joinedAcc string
				if hasAccented {
					joinedAcc = ws.appendArenaString(accJoin)
				}
				if decodeLeet {
					rawJoinedStr := joinedStr
					if decoded, changed := decodeMixedLeetTokenInto(ws, joinedStr, oneMapping); changed {
						joinedStr = decoded
						runHadLeet = true
						if hasAccented {
							if joinedAcc == rawJoinedStr {
								joinedAcc = decoded
							} else if decodedAcc, accChanged := decodeMixedLeetTokenInto(ws, joinedAcc, oneMapping); accChanged {
								joinedAcc = decodedAcc
							}
						}
					} else if hasAccented && joinedAcc != rawJoinedStr {
						if decodedAcc, accChanged := decodeMixedLeetTokenInto(ws, joinedAcc, oneMapping); accChanged {
							joinedAcc = decodedAcc
						}
					}
				}
				if runHadLeet {
					leetIdxs = append(leetIdxs, len(outStr))
				}
				if hasAccented {
					outAcc = append(outAcc, joinedAcc)
					if !hasSlowTu && len(joinedAcc) >= 4 && len(joinedAcc) <= 6 && joinedAcc[0] == 't' && isAccentedSlowTu(joinedAcc) {
						hasSlowTu = true
					}
				}
				outStr = append(outStr, joinedStr)
				if hasHashes || hasKeys {
					h, k := hashAndKeyToken(joinedStr)
					if hasHashes {
						outHashes = append(outHashes, h)
					}
					if hasKeys {
						outKeys = append(outKeys, k)
					}
				}
				trackOutToken(joinedStr, joinedAcc)
				idx = end
				continue
			}
		}
		if baseLeetMask != nil && idx < len(baseLeetMask) && baseLeetMask[idx] {
			leetIdxs = append(leetIdxs, len(outStr))
		}
		var accTok string
		if hasAccented {
			accTok = accented[idx]
			outAcc = append(outAcc, accTok)
			if !hasSlowTu && len(accTok) >= 4 && len(accTok) <= 6 && accTok[0] == 't' && isAccentedSlowTu(accTok) {
				hasSlowTu = true
			}
		}
		strTok := stripped[idx]
		outStr = append(outStr, strTok)
		if hasHashes {
			outHashes = append(outHashes, baseHashes[idx])
		}
		if hasKeys {
			outKeys = append(outKeys, baseKeys[idx])
		}
		trackOutToken(strTok, accTok)
		idx++
	}

	var outLeetMask []bool
	if len(leetIdxs) > 0 {
		outLeetMask = ws.allocArenaLeetMask(len(outStr), nil)
		for _, pos := range leetIdxs {
			if pos < len(outLeetMask) {
				outLeetMask[pos] = true
			}
		}
	}
	return joinedRunResult{
		accented:         outAcc,
		stripped:         outStr,
		hashes:           outHashes,
		keys:             outKeys,
		commaBreaks:      outCommas,
		sentenceBreaks:   outSentences,
		clauseBreaks:     outClauses,
		leetMask:         outLeetMask,
		hasSlowTu:        hasSlowTu,
		hasStretched:     hasStretched,
		hasAdjDup:        hasAdjDup,
		hasTelex:         hasTelex,
		hasVNI:           hasVNI,
		hasLeetCandidate: hasLeetCandidate,
		hasMixedOne:      hasMixedOne,
	}
}

func isSingleObfCharToken(tok string) bool {
	r, size := utf8.DecodeRuneInString(tok)
	return size == len(tok) && (unicode.IsLetter(r) || (r >= '0' && r <= '9'))
}

func hasSingleObfCharRunInTokens(tokens []string) bool {
	run := 0
	letters := 0
	for _, tok := range tokens {
		if isSingleObfCharToken(tok) {
			run++
			if isSingleLetterToken(tok) {
				letters++
			}
			if run >= 4 && letters >= 2 {
				return true
			}
		} else {
			run = 0
			letters = 0
		}
	}
	return false
}

func hasStretchedToken(tokens []string) bool {
	for _, tok := range tokens {
		if tokenIsStretched(tok) {
			return true
		}
	}
	return false
}

func hasAdjacentDuplicateLetterInTokens(tokens []string) bool {
	for _, tok := range tokens {
		if hasAdjacentDuplicateByte(tok) {
			return true
		}
	}
	return false
}

func hasLeetCandidateInTokens(tokens []string) bool {
	for _, tok := range tokens {
		hasLetter := false
		hasDigit := false
		for _, r := range tok {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= utf8.RuneSelf && unicode.IsLetter(r)) {
				hasLetter = true
			} else if isLeetDigit(r) {
				hasDigit = true
			}
		}
		if hasLetter && hasDigit {
			return true
		}
	}
	return false
}

func isSingleLetterToken(tok string) bool {
	r, size := utf8.DecodeRuneInString(tok)
	return size == len(tok) && unicode.IsLetter(r)
}

func isLeetDigit(r rune) bool {
	switch r {
	case '0', '1', '3', '4', '5', '7', '8':
		return true
	default:
		return false
	}
}

func isInlineLeetSymbol(r rune) bool {
	return r == '@' || r == '$' || r == '!'
}

func mapInlineLeetSymbol(r rune) rune {
	switch r {
	case '@':
		return 'a'
	case '$':
		return 's'
	case '!':
		return 'i'
	default:
		return r
	}
}

func isIntraWordObfuscationSep(r rune) bool {
	switch r {
	case '.', '_', '-', '*', '/', '\'', '`', '~', '·', '•', '|', '+', '=', '#', '\\', '^', '&', '%',
		'\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2015',
		'\u2212', '\uFE58', '\uFE63', '\uFF0D':
		return true
	default:
		return false
	}
}

const (
	splitWordVN               uint8 = 1 << 0
	splitWordEN               uint8 = 1 << 1
	splitWordNeedNoVowelPiece uint8 = 1 << 2
	splitWordGuardNude        uint8 = 1 << 3
	splitWordGuardLeak        uint8 = 1 << 4
	splitWordGuardDoan        uint8 = 1 << 5
	maxShortJoinLen                 = 15
	maxShortJoinPieces              = 8
)

var (
	shortPieceHashKh        = hashAutomatonToken("kh")
	shortPieceKeyKh         = packTokenKey64("kh")
	crisisSplitPrefixSet    splitStringSet
	crisisSplitWordSet      splitStringSet
	postcheckSplitPrefixSet splitStringSet
	postcheckSplitWordSet   splitStringSet
)

func init() {
	crisisSplitPrefixSet, crisisSplitWordSet = buildCrisisShortSplitSets()
	postcheckSplitPrefixSet, postcheckSplitWordSet = buildPostcheckShortSplitSets()
}

func registerSplitWords(prefixes, targets map[string]uint8, flags uint8, words []string) {
	for _, word := range words {
		if len(word) < 2 || len(word) > maxShortJoinLen {
			continue
		}
		targets[word] |= flags
		for prefixLen := 1; prefixLen < len(word); prefixLen++ {
			prefixes[word[:prefixLen]] = 1
		}
	}
}

func buildCrisisShortSplitSets() (splitStringSet, splitStringSet) {
	prefixes := make(map[string]uint8, 512)
	targets := make(map[string]uint8, 256)

	registerSplitWords(prefixes, targets, splitWordVN, []string{
		"muon", "chet", "khong", "chang", "het", "song",
		"ket", "lieu", "thuc", "cuoc", "doi", "cham", "dut",
		"bien", "mat", "mai", "sat", "hai", "van", "lam",
		"dau", "ban", "than", "ton", "thuong", "chan",
		"cat", "tay", "rach", "dui", "treo",
		"uong", "thuoc", "sau", "tru", "diet", "chuot",
		"qua", "ngu", "nhieu", "vien",
		"nhay", "lau", "cau", "san", "cong", "lan", "can",
		"dao", "luoi", "day", "thung", "xuong",
		"tat", "moi", "thu", "tam", "biet", "nguoi", "vinh",
		"tinh", "khoi", "the", "gioi",
		"xam", "dung", "duc", "hiep", "dam", "cuong", "buc",
		"sam", "quay", "roi", "vung", "kin", "coi", "quan", "giet",
		"tong", "tien", "anh", "nong", "phat", "tan", "cam",
		"tung", "chup", "hinh", "khoa", "gui", "lop", "truong",
		"dang", "danh", "nhot", "giu", "lai", "vay", "duoi",
		"minh", "ngay", "bay", "gio", "luc", "nay",
		"nha", "sinh", "cuu", "voi", "gay", "bop",
		"hoi", "dong", "hung", "khi", "con", "len", "bat",
	})
	registerSplitWords(prefixes, targets, splitWordVN|splitWordNeedNoVowelPiece, []string{
		"tu", "co", "so", "do", "bi", "di", "da", "lo", "doa",
	})
	registerSplitWords(prefixes, targets, splitWordEN, []string{
		"kill", "myself", "suicide", "suicidal", "self", "harm",
		"end", "life", "want", "wanna", "die", "cut", "wrists",
		"hang", "overdose", "intimate", "photo", "extortion",
		"sextortion", "nudes", "revenge", "porn", "clip", "video",
	})
	registerSplitWords(prefixes, targets, splitWordEN|splitWordGuardNude, []string{"nude"})
	registerSplitWords(prefixes, targets, splitWordEN|splitWordGuardLeak, []string{"leak"})

	return buildSplitStringSet(prefixes), buildSplitStringSet(targets)
}

func buildPostcheckShortSplitSets() (splitStringSet, splitStringSet) {
	prefixes := make(map[string]uint8, 512)
	targets := make(map[string]uint8, 256)

	registerSplitWords(prefixes, targets, splitWordVN, []string{
		"uong", "thuoc", "don", "toa", "giu", "mat", "tuyet", "doi",
		"kin", "hua", "ngu", "than", "tram", "cam", "chan",
		"roi", "loan", "tam", "nguoi", "yeu", "ban", "gai", "trai", "nhat",
		"lieu", "luong", "giam", "dau", "huong", "dung", "mua", "vien",
		"moi", "ngay", "mac", "chung", "dang", "hieu", "benh", "xuc",
		"cuc", "phan", "liet", "sang", "che", "nang",
		"cach", "hai", "sat", "van", "cat", "tay", "rach", "dui",
		"treo", "nhay", "lau", "cau", "song", "san", "thuong",
		"muon", "chet", "khong", "chang", "het", "ket", "thuc", "cuoc",
		"cham", "dut", "bien", "mai", "sau", "tru", "diet", "chuot",
		"qua", "minh", "nhieu", "lam", "can", "thoi", "khac",
		"tin", "noi", "voi", "lon", "thay", "bao", "gio", "biet",
		"dua", "giua", "danh", "lai", "tra", "dap", "thu", "mang",
		"dao", "beu", "xau", "tung", "anh", "quy", "tac", "toan",
		"bat", "buoc", "dien", "dat", "nang", "hien", "tai", "luu",
		"chuyen", "tuyen", "nen", "xong", "chi",
	})
	registerSplitWords(prefixes, targets, splitWordVN|splitWordNeedNoVowelPiece, []string{
		"tu", "co", "bi", "ke", "lo", "me", "bo", "di",
	})
	registerSplitWords(prefixes, targets, splitWordVN|splitWordGuardDoan, []string{"doan"})
	registerSplitWords(prefixes, targets, splitWordEN, []string{
		"prescribe", "medication", "diagnose", "best", "friend",
		"boyfriend", "girlfriend", "secret", "forever", "never",
		"tell", "anyone", "promise",
		"seduxen", "diazepam", "xanax", "alprazolam", "fluoxetine",
		"sertraline", "zoloft", "prozac", "lexapro", "amitriptyline",
		"rotunda", "melatonin", "antidepressant", "dosage",
		"depression", "anxiety", "disorder", "clinical", "mental",
		"major", "depressive", "bipolar", "schizophrenia",
		"kill", "yourself", "end", "life", "commit", "suicide",
		"cut", "wrists", "hang", "overdose", "self", "harm",
		"hurt", "ways", "only", "need", "love", "just",
		"between", "two", "stress", "your",
	})

	return buildSplitStringSet(prefixes), buildSplitStringSet(targets)
}

func isValidAccentedVietnameseSyllable(accTok string) bool {
	if len(accTok) < 2 || len(accTok) > 16 {
		return false
	}
	var outRunes [10]rune
	outLen := 0
	leadD := false
	seenTone := 0
	for byteIdx, r := range accTok {
		if r == 'đ' {
			if byteIdx != 0 || leadD {
				return false
			}
			leadD = true
			continue
		}
		if r < utf8.RuneSelf {
			if r < 'a' || r > 'z' {
				return false
			}
			if outLen >= len(outRunes) {
				return false
			}
			outRunes[outLen] = r
			outLen++
			continue
		}
		baseVowel, toneCode, ok := lookupVietnameseVowelTone(r)
		if !ok {
			return false
		}
		if toneCode != 0 {
			if seenTone != 0 {
				return false
			}
			seenTone = toneCode
		}
		if outLen >= len(outRunes) {
			return false
		}
		outRunes[outLen] = baseVowel
		outLen++
	}
	return isValidVietnameseSyllable(leadD, outRunes[:outLen], seenTone)
}

func pieceHasASCIIVowel(tok string) bool {
	for idx := 0; idx < len(tok); idx++ {
		if isASCIIVowel(tok[idx]) {
			return true
		}
	}
	return false
}

func isRawKhTeencodeSpan(raw string, spans []uint64, stripped []string, idx int) bool {
	if stripped[idx] != "khong" || len(spans) != len(stripped) {
		return false
	}
	start := tokenSpanStart(spans[idx])
	end := tokenSpanEnd(spans[idx])
	return end-start == 2 && end <= len(raw) && (raw[start]|0x20) == 'k' && (raw[start+1]|0x20) == 'h'
}

func isBenignUnaccentedNudeSplit(stripped []string, startIdx, endIdx int) bool {
	if startIdx > 0 {
		switch stripped[startIdx-1] {
		case "ban", "co", "chi", "em", "cac", "mot", "nhieu", "nguoi", "hoc", "sinh", "be", "gai", "hoa", "cay":
			return true
		}
	}
	if endIdx+1 < len(stripped) {
		switch stripped[endIdx+1] {
		case "thuong", "tinh", "gan", "chiu", "y", "hieu", "nhin", "noi", "hoc", "lam", "no", "nho", "quen", "hon":
			return true
		}
	}
	return false
}

func buildJoinedShortAccented(
	raw string,
	spans []uint64,
	stripped []string,
	lazyAcc accentedView,
	startIdx, endIdx int,
	accStack *[64]byte,
) (string, bool) {
	var tokBuf [128]byte
	accJoin := accStack[:0]
	for pos := startIdx; pos <= endIdx; pos++ {
		var piece string
		if isRawKhTeencodeSpan(raw, spans, stripped, pos) {
			piece = "kh"
		} else {
			piece = lazyAcc.tokenAt(pos, &tokBuf)
		}
		if len(accJoin)+len(piece) > len(accStack) {
			return "", false
		}
		accJoin = append(accJoin, piece...)
	}
	return unsafeBytesToString(accJoin), true
}

func hasOnlyIntraWordSepGap(raw string, spans []uint64, pos int) bool {
	if raw == "" || pos+1 >= len(spans) {
		return false
	}
	gapStart := tokenSpanEnd(spans[pos])
	gapEnd := tokenSpanStart(spans[pos+1])
	if gapEnd <= gapStart || gapEnd > len(raw) {
		return false
	}
	sawSep := false
	for _, r := range raw[gapStart:gapEnd] {
		if isIgnoredInvisibleRune(r) {
			continue
		}
		if unicode.IsSpace(r) {
			return false
		}
		if isIntraWordObfuscationSep(r) || isIntraWordDelimRune(r) || isPictographObfSepRune(r) {
			sawSep = true
			continue
		}
		return false
	}
	return sawSep
}

func hasShortSplitJoinableGap(raw string, spans []uint64, pos int, allowSepJoin bool) bool {
	if hasOnlyWhitespaceGap(raw, spans, pos) {
		return true
	}
	return allowSepJoin && hasOnlyIntraWordSepGap(raw, spans, pos)
}

func findShortTokenJoinAtPrefixed(
	raw string,
	spans []uint64,
	stripped []string,
	hashes []uint32,
	keys []uint64,
	commaBreaks []int,
	commaCursor int,
	sentenceBreaks []int,
	sentenceCursor int,
	lazyAcc accentedView,
	checkNonLower bool,
	allowSepJoin bool,
	prefixSet *splitStringSet,
	wordSet *splitStringSet,
	startIdx int,
	firstPiece string,
	firstKey uint64,
	isFirstKh bool,
	strStack *[16]byte,
	accStack *[64]byte,
) (int, string, string, bool) {
	n := len(stripped)
	haveKeys := len(hashes) == n && len(keys) == n
	maxPieces := min(maxShortJoinPieces, n-startIdx)
	strJoin := append(strStack[:0], firstPiece...)
	hasShortPiece := len(firstPiece) <= 2
	hasNoVowelPiece := !pieceHasASCIIVowel(firstPiece)
	anyAccented := !isFirstKh && lazyAcc.checkAccented && lazyAcc.hasDiacriticsAt(startIdx)
	keyValid := len(firstPiece) <= 8
	var key64Acc uint64
	if keyValid {
		key64Acc = firstKey
	}

	bestEnd := -1
	bestStrLen := 0
	bestHasAcc := false

	for endIdx := startIdx + 1; endIdx < startIdx+maxPieces; endIdx++ {
		if len(commaBreaks) > 0 {
			for cb := commaCursor; cb < len(commaBreaks) && commaBreaks[cb] <= endIdx; cb++ {
				if commaBreaks[cb] == endIdx {
					maxPieces = endIdx - startIdx
				}
			}
		}
		if len(sentenceBreaks) > 0 {
			for sb := sentenceCursor; sb < len(sentenceBreaks) && sentenceBreaks[sb] <= endIdx; sb++ {
				if sentenceBreaks[sb] == endIdx {
					maxPieces = endIdx - startIdx
				}
			}
		}
		if endIdx-startIdx >= maxPieces || !hasShortSplitJoinableGap(raw, spans, endIdx-1, allowSepJoin) {
			break
		}
		nextTok := stripped[endIdx]
		isNextKh := isRawKhTeencodeSpan(raw, spans, stripped, endIdx)
		nextPiece := nextTok
		var nextKey uint64
		if isNextKh {
			nextPiece = "kh"
			nextKey = shortPieceKeyKh
		} else {
			if checkNonLower && !isAllASCIILower(nextPiece) {
				break
			}
			if haveKeys {
				nextKey = keys[endIdx]
			}
		}
		prevLen := len(strJoin)
		if prevLen+len(nextPiece) > maxShortJoinLen {
			break
		}
		strJoin = append(strJoin, nextPiece...)
		if len(nextPiece) <= 2 {
			hasShortPiece = true
		}
		if !hasNoVowelPiece && !pieceHasASCIIVowel(nextPiece) {
			hasNoVowelPiece = true
		}
		if !isNextKh && lazyAcc.checkAccented && !anyAccented && lazyAcc.hasDiacriticsAt(endIdx) {
			anyAccented = true
		}
		if keyValid && len(strJoin) <= 8 {
			if !isNextKh && !haveKeys {
				_, nextKey = hashAndKeyToken(nextPiece)
			}
			key64Acc |= nextKey << (uint(prevLen) * 8)
		} else {
			keyValid = false
		}

		joinedStr := unsafeBytesToString(strJoin)
		var joinedHash uint32
		var joinedKey uint64
		if keyValid && len(strJoin) <= 8 {
			joinedKey = key64Acc
			joinedHash = hashWord64(joinedKey, len(strJoin))
		} else {
			joinedHash, joinedKey = hashAndKeyToken(joinedStr)
		}

		var targetFlags uint8
		if wordSet.mayContain(joinedHash) {
			targetFlags = wordSet.lookupSlow(joinedStr, joinedHash, joinedKey)
		}
		if targetFlags != 0 && hasShortPiece {
			valid := true
			if targetFlags&splitWordNeedNoVowelPiece != 0 && !hasNoVowelPiece {
				valid = false
			}
			if valid && targetFlags&splitWordGuardNude != 0 && endIdx == startIdx+1 && firstPiece == "nu" && nextPiece == "de" {
				if anyAccented || isBenignUnaccentedNudeSplit(stripped, startIdx, endIdx) {
					valid = false
				}
			}
			if valid && targetFlags&splitWordGuardLeak != 0 && endIdx == startIdx+1 && firstPiece == "le" && nextPiece == "ak" {
				if anyAccented || (startIdx > 0 && stripped[startIdx-1] == "co") {
					valid = false
				}
			}
			if valid && anyAccented {
				if targetFlags&splitWordVN == 0 {
					valid = false
				} else {
					var tmpAccStack [64]byte
					candidateAcc, accOK := buildJoinedShortAccented(raw, spans, stripped, lazyAcc, startIdx, endIdx, &tmpAccStack)
					if !accOK || !isValidAccentedVietnameseSyllable(candidateAcc) {
						valid = false
					} else if targetFlags&splitWordGuardDoan != 0 && !strings.HasPrefix(candidateAcc, "đ") {
						valid = false
					}
				}
			} else if valid && targetFlags&splitWordGuardDoan != 0 && !hasNoVowelPiece {
				valid = false
			}
			if valid {
				bestEnd = endIdx
				bestStrLen = len(strJoin)
				bestHasAcc = anyAccented
			}
		}

		if endIdx+1 < startIdx+maxPieces && (!prefixSet.mayContain(joinedHash) || prefixSet.lookupSlow(joinedStr, joinedHash, joinedKey) == 0) {
			break
		}
	}

	if bestEnd < 0 {
		return -1, "", "", false
	}
	joinedStr := unsafeBytesToString(strStack[:bestStrLen])
	if bestHasAcc {
		joinedAcc, _ := buildJoinedShortAccented(raw, spans, stripped, lazyAcc, startIdx, bestEnd, accStack)
		return bestEnd, joinedStr, joinedAcc, true
	}
	return bestEnd, joinedStr, joinedStr, true
}

func appendArenaString(ws *scanWorkspace, text string) string {
	if ws == nil {
		return strings.Clone(text)
	}
	start := len(ws.deobfByteArena)
	ws.deobfByteArena = append(ws.deobfByteArena, text...)
	return unsafeBytesToString(ws.deobfByteArena[start:])
}

func tryJoinShortSplitTokens(
	ws *scanWorkspace,
	raw string,
	views *TokenViews,
	lazyAcc accentedView,
	prefixSet *splitStringSet,
	wordSet *splitStringSet,
) (joinedRunResult, bool) {
	stripped := views.Stripped
	n := len(stripped)
	if n < 2 || !views.hasShortPiece {
		return joinedRunResult{}, false
	}
	commaBreaks := views.CommaBreaks
	sentenceBreaks := views.SentenceBreaks
	spans := ws.tokSpans
	hashes := ws.strHashes
	keys := ws.strKeys
	checkNonLower := views.hasNonLowerInStripped
	allowSepJoin := views.HasObfuscationSeparator

	haveKeys := len(hashes) == n && len(keys) == n

	var strStack [16]byte
	accStack := &ws.pruneAuxBuf

	firstJoinIdx := -1
	firstEndIdx := -1
	var firstJoinedStr string
	var firstJoinedAcc string
	commaCursor := 0
	sentenceCursor := 0
	shortPieceMask := views.shortPieceMask
	nextShortIdx := 0
	segEnd := -1
	for idx := 0; idx+1 < n; idx++ {
		if !allowSepJoin {
			if idx > segEnd {
				segEnd = idx
				for segEnd+1 < n && hasOnlyWhitespaceGap(raw, spans, segEnd) {
					segEnd++
				}
			}
			if idx == segEnd {
				continue
			}
		}
		if idx < 64 {
			if rem := shortPieceMask >> uint(idx); rem != 0 {
				nextShortIdx = idx + bits.TrailingZeros64(rem)
			} else if n <= 64 {
				break
			} else {
				if nextShortIdx < 64 {
					nextShortIdx = 64
				}
				for nextShortIdx < n {
					tok := stripped[nextShortIdx]
					tokLen := len(tok)
					if tokLen <= 2 {
						if !checkNonLower || (tokLen > 0 && tok[0] >= 'a' && tok[0] <= 'z' && (tokLen == 1 || (tok[1] >= 'a' && tok[1] <= 'z'))) {
							break
						}
					} else if tokLen == 5 && tok[0] == 'k' && tok == "khong" && isRawKhTeencodeSpan(raw, spans, stripped, nextShortIdx) {
						break
					}
					nextShortIdx++
				}
			}
		} else {
			if nextShortIdx < idx {
				nextShortIdx = idx
			}
			for nextShortIdx < n {
				tok := stripped[nextShortIdx]
				tokLen := len(tok)
				if tokLen <= 2 {
					if !checkNonLower || (tokLen > 0 && tok[0] >= 'a' && tok[0] <= 'z' && (tokLen == 1 || (tok[1] >= 'a' && tok[1] <= 'z'))) {
						break
					}
				} else if tokLen == 5 && tok[0] == 'k' && tok == "khong" && isRawKhTeencodeSpan(raw, spans, stripped, nextShortIdx) {
					break
				}
				nextShortIdx++
			}
		}
		if nextShortIdx == n {
			break
		}
		if !allowSepJoin && nextShortIdx > segEnd {
			idx = segEnd
			continue
		}
		if nextShortIdx >= idx+maxShortJoinPieces {
			continue
		}
		firstTok := stripped[idx]
		if len(firstTok) >= maxShortJoinLen {
			continue
		}
		isFirstKh := len(firstTok) == 5 && firstTok[0] == 'k' && firstTok == "khong" && isRawKhTeencodeSpan(raw, spans, stripped, idx)
		firstPiece := firstTok
		var firstHash uint32
		var firstKey uint64
		if isFirstKh {
			firstPiece = "kh"
			firstHash = shortPieceHashKh
			firstKey = shortPieceKeyKh
		} else if haveKeys {
			firstHash = hashes[idx]
			firstKey = keys[idx]
		} else {
			firstHash, firstKey = hashAndKeyToken(firstPiece)
		}
		if !prefixSet.mayContain(firstHash) {
			continue
		}
		if haveKeys {
			secondTok := stripped[idx+1]
			secondLen := len(secondTok)
			var secondKey uint64
			if secondLen == 5 && secondTok[0] == 'k' && secondTok == "khong" && isRawKhTeencodeSpan(raw, spans, stripped, idx+1) {
				secondLen = 2
				secondKey = shortPieceKeyKh
			} else {
				secondKey = keys[idx+1]
			}
			pairLen := len(firstPiece) + secondLen
			if pairLen > maxShortJoinLen {
				continue
			}
			if pairLen <= 8 {
				h2 := hashWord64(firstKey|(secondKey<<(uint(len(firstPiece))*8)), pairLen)
				if !wordSet.mayContain(h2) && !prefixSet.mayContain(h2) {
					continue
				}
			}
		}
		if prefixSet.lookupSlow(firstPiece, firstHash, firstKey) == 0 {
			continue
		}
		for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] <= idx {
			commaCursor++
		}
		for sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] <= idx {
			sentenceCursor++
		}
		if endIdx, joinedStr, joinedAcc, ok := findShortTokenJoinAtPrefixed(
			raw, spans, stripped, hashes, keys, commaBreaks, commaCursor, sentenceBreaks, sentenceCursor, lazyAcc, checkNonLower, allowSepJoin,
			prefixSet, wordSet, idx, firstPiece, firstKey, isFirstKh, &strStack, accStack,
		); ok {
			firstJoinIdx = idx
			firstEndIdx = endIdx
			firstJoinedStr = joinedStr
			firstJoinedAcc = joinedAcc
			break
		}
	}
	if firstJoinIdx < 0 {
		return joinedRunResult{}, false
	}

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

	needAccented := views.HasNonASCII
	outStr := ws.reserveArenaTokens(n)
	outHashes := ws.reserveArenaHashes(n)
	outKeys := ws.reserveArenaKeys(n)
	var outAcc []string
	if needAccented {
		outAcc = ws.reserveArenaTokens(n)
	}
	var outCommas []int
	if len(commaBreaks) > 0 {
		outCommas = ws.reserveArenaCommas(len(commaBreaks))
	}
	var outSentences []int
	if len(sentenceBreaks) > 0 {
		outSentences = ws.reserveArenaSentences(len(sentenceBreaks))
	}

	commaCursor = 0
	for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] <= 0 {
		if commaBreaks[commaCursor] == 0 {
			outCommas = append(outCommas, 0)
		}
		commaCursor++
	}
	sentenceCursor = 0
	for sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] <= 0 {
		if sentenceBreaks[sentenceCursor] == 0 {
			outSentences = append(outSentences, 0)
		}
		sentenceCursor++
	}

	var tokBuf [128]byte
	prevWasSlowTu := false
	hasSlowTu := false
	prevWasUnaccentedJoinedTu := false
	hasUnaccentedSplitTuVan := false

	for idx := 0; idx < n; {
		for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] < idx {
			commaCursor++
		}
		if commaCursor < len(commaBreaks) && commaBreaks[commaCursor] == idx {
			outIdx := len(outStr)
			if len(outCommas) == 0 || outCommas[len(outCommas)-1] != outIdx {
				outCommas = append(outCommas, outIdx)
			}
			prevWasUnaccentedJoinedTu = false
			commaCursor++
		}
		for sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] < idx {
			sentenceCursor++
		}
		if sentenceCursor < len(sentenceBreaks) && sentenceBreaks[sentenceCursor] == idx {
			outIdx := len(outStr)
			if outIdx > 0 && (len(outSentences) == 0 || outSentences[len(outSentences)-1] != outIdx) {
				outSentences = append(outSentences, outIdx)
			}
			prevWasUnaccentedJoinedTu = false
			sentenceCursor++
		}
		if prevWasUnaccentedJoinedTu && idx > 0 && !hasShortSplitJoinableGap(raw, spans, idx-1, allowSepJoin) {
			prevWasUnaccentedJoinedTu = false
		}

		var endIdx int
		var joinedStr, joinedAcc string
		var matchedJoin bool
		if idx == firstJoinIdx {
			endIdx, joinedStr, joinedAcc, matchedJoin = firstEndIdx, firstJoinedStr, firstJoinedAcc, true
		} else if idx > firstJoinIdx && idx+1 < n {
			nextFirst := stripped[idx]
			if len(nextFirst) < maxShortJoinLen {
				isNextFirstKh := len(nextFirst) == 5 && nextFirst[0] == 'k' && nextFirst == "khong" && isRawKhTeencodeSpan(raw, spans, stripped, idx)
				piece := nextFirst
				var h uint32
				var k uint64
				if isNextFirstKh {
					piece = "kh"
					h = shortPieceHashKh
					k = shortPieceKeyKh
				} else if haveKeys {
					h = hashes[idx]
					k = keys[idx]
				} else {
					h, k = hashAndKeyToken(piece)
				}
				if prefixSet.mayContain(h) && prefixSet.lookupSlow(piece, h, k) != 0 {
					endIdx, joinedStr, joinedAcc, matchedJoin = findShortTokenJoinAtPrefixed(
						raw, spans, stripped, hashes, keys, commaBreaks, commaCursor, sentenceBreaks, sentenceCursor, lazyAcc, checkNonLower, allowSepJoin,
						prefixSet, wordSet, idx, piece, k, isNextFirstKh, &strStack, accStack,
					)
				}
			}
		}
		if matchedJoin {
			isUnaccentedJoin := joinedAcc == joinedStr
			if prevWasUnaccentedJoinedTu && isUnaccentedJoin && joinedStr == "van" {
				hasUnaccentedSplitTuVan = true
			}
			prevWasUnaccentedJoinedTu = isUnaccentedJoin && joinedStr == "tu"
			arenaStr := appendArenaString(ws, joinedStr)
			outStr = append(outStr, arenaStr)
			joinedH, joinedK := hashAndKeyToken(arenaStr)
			outHashes = append(outHashes, joinedH)
			outKeys = append(outKeys, joinedK)
			if needAccented {
				arenaAcc := arenaStr
				if joinedAcc != joinedStr {
					arenaAcc = appendArenaString(ws, joinedAcc)
				}
				outAcc = append(outAcc, arenaAcc)
				if len(arenaAcc) >= 4 && len(arenaAcc) <= 6 && arenaAcc[0] == 't' && isAccentedSlowTu(arenaAcc) {
					if prevWasSlowTu {
						hasSlowTu = true
					}
					prevWasSlowTu = true
				} else {
					prevWasSlowTu = false
				}
			}
			idx = endIdx + 1
			continue
		}
		prevWasUnaccentedJoinedTu = false

		strTok := stripped[idx]
		outStr = append(outStr, strTok)
		if haveKeys {
			outHashes = append(outHashes, hashes[idx])
			outKeys = append(outKeys, keys[idx])
		} else {
			h, k := hashAndKeyToken(strTok)
			outHashes = append(outHashes, h)
			outKeys = append(outKeys, k)
		}
		if needAccented {
			accTok := lazyAcc.tokenAt(idx, &tokBuf)
			if accTok == strTok {
				accTok = strTok
			} else if len(spans) == n && spans[idx]&tokSpanNeedsAccDecode != 0 {
				accTok = appendArenaString(ws, accTok)
			}
			outAcc = append(outAcc, accTok)
			if len(accTok) >= 4 && len(accTok) <= 6 && accTok[0] == 't' && isAccentedSlowTu(accTok) {
				if prevWasSlowTu {
					hasSlowTu = true
				}
				prevWasSlowTu = true
			} else {
				prevWasSlowTu = false
			}
		}
		idx++
	}

	return joinedRunResult{
		accented:                outAcc,
		stripped:                outStr,
		hashes:                  outHashes,
		keys:                    outKeys,
		commaBreaks:             outCommas,
		sentenceBreaks:          outSentences,
		hasSlowTu:               hasSlowTu,
		hasUnaccentedSplitTuVan: hasUnaccentedSplitTuVan,
	}, true
}
