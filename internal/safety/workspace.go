package safety

import (
	"slices"
	"sync"
)

type TokenViews struct {
	Accented                []string
	Stripped                []string
	CommaBreaks             []int
	SentenceBreaks          []int
	HasNonASCII             bool
	HasObfuscationSeparator bool
	HasStretched            bool
	HasLeetCandidate        bool
	HasInlineLeetSymbol     bool
	HasSingleCharRun        bool
	HasCensorMask           bool
	HasTelexCandidate       bool
	HasVNICandidate         bool
	HasSlowTuRun            bool
	hasDoubleLetter         bool
	hasTrailingRepeat       bool
	hasMixedAlnum           bool
	hasTripleSlash          bool
	hasSpacedSymbol         bool
	hasNonLowerInStripped   bool
	hasLeadingDigitAlnum    bool
	hasTrailingDigitAlnum   bool
	hasLongTokenOverflow    bool
	hasSingleCharToken      bool
	hasSingleCharLetter     bool
	hasShortPiece           bool
	longTokenMask           uint64
	shortPieceMask          uint64
}

const (
	candFlagRepeat2 uint8 = 1 << iota
	candFlagDigit
	candFlagLeetDigit
	candFlagMixedAlnum
	candFlagTelex
	candFlagLeadingDigit
	candFlagTrailingDigit
)

const (
	asciiVowelMask        uint32 = 1<<('a'-'a') | 1<<('e'-'a') | 1<<('i'-'a') | 1<<('o'-'a') | 1<<('u'-'a') | 1<<('y'-'a')
	circumflexLettersMask uint32 = 1<<('a'-'a') | 1<<('d'-'a') | 1<<('e'-'a') | 1<<('o'-'a')
	telexEndingMask       uint32 = 1<<('f'-'a') | 1<<('j'-'a') | 1<<('r'-'a') | 1<<('s'-'a') | 1<<('x'-'a') | 1<<('w'-'a')
	telexToneEndingMask   uint32 = 1<<('f'-'a') | 1<<('j'-'a') | 1<<('r'-'a') | 1<<('s'-'a') | 1<<('x'-'a')
	telexExplicitKeyMask  uint32 = 1<<('f'-'a') | 1<<('j'-'a') | 1<<('w'-'a')
	invalidVNInitMask     uint32 = 1<<('f'-'a') | 1<<('j'-'a') | 1<<('w'-'a') | 1<<('z'-'a')
)

var telexPrevMaskByCurr = [32]uint32{
	'a' - 'a': 1 << ('a' - 'a'),
	'd' - 'a': 1 << ('d' - 'a'),
	'e' - 'a': 1 << ('e' - 'a'),
	'f' - 'a': asciiVowelMask,
	'j' - 'a': asciiVowelMask,
	'o' - 'a': 1 << ('o' - 'a'),
	'r' - 'a': asciiVowelMask,
	's' - 'a': asciiVowelMask,
	'w' - 'a': 1<<('a'-'a') | 1<<('o'-'a') | 1<<('u'-'a'),
	'x' - 'a': asciiVowelMask,
}

type tokenCharClass uint8

const (
	charClassSpace tokenCharClass = iota
	charClassLetter
	charClassDigit
	charClassLeetDigit
	charClassObfSep
	charClassDigitObfSep
	charClassLeetSym
)

const (
	maxHotPooledBufferCap  = 8192
	maxHotPooledTokenCap   = 256
	maxColdPooledBufferCap = 4096
	maxColdPooledTokenCap  = 128
	maxColdPooledArenaCap  = 512
	maxPooledPositionCap   = 64
)

type scanWorkspace struct {
	normalizedRaw               string
	accentedBuf                 []byte
	strippedBuf                 []byte
	accentedTokens              []string
	strippedTokens              []string
	strHashes                   []uint32
	strKeys                     []uint64
	tokSpans                    []uint64
	candidateIndices            []int
	candidateFlags              []uint8
	maskedTokens                []string
	maskedHashes                []uint32
	commaBreaks                 []int
	sentenceBreaks              []int
	collapseAccBuf              []byte
	collapseStrBuf              []byte
	collapseAccToks             []string
	collapseStrToks             []string
	collapseHashes              []uint32
	collapseKeys                []uint64
	collapseCommas              []int
	collapseSentences           []int
	collapseClauses             []int
	collapseLeetIdxs            []int
	symAccBuf                   []byte
	symStrBuf                   []byte
	symAccToks                  []string
	symStrToks                  []string
	symHashes                   []uint32
	symKeys                     []uint64
	symCommas                   []int
	symSentences                []int
	symClauses                  []int
	symLeetIdxs                 []int
	deobfByteArena              []byte
	deobfTokenArena             []string
	deobfHashArena              []uint32
	deobfKeyArena               []uint64
	deobfCommaArena             []int
	deobfSentenceArena          []int
	deobfLeetArena              []bool
	censorBuf                   []byte
	censorTokens                []string
	censorLeadD                 []bool
	friendJoinBuf               []byte
	dirtyAccToks                int
	dirtyStrToks                int
	dirtyMaskedToks             int
	dirtyCollapseAccentedTokens int
	dirtyCollapseStrippedTokens int
	dirtySymAccToks             int
	dirtySymStrToks             int
	dirtyDeobfToks              int
	dirtyCensorToks             int
	usedCold                    bool
	positionsDirty              bool
	splitCtxChecked             bool
	intimatePos                 []int
	extortionPos                []int
	selfHarmMeansPos            []int
	selfHarmIntentPos           []int
	imminentPos                 []int
	violencePos                 []int
	jailbreakOverridePos        []int
	jailbreakTargetPos          []int
	jailbreakPersonaPos         []int
	jailbreakForbiddenPos       []int
	victimPassivePos            []int
	bullyingVerbPos             []int
	pruneCacheBuf               [256]byte
	pruneBufSq1                 [64]byte
	pruneBufSq2                 [64]byte
	pruneBufLeetI               [64]byte
	pruneBufLeetISq1            [64]byte
	pruneBufLeetISq2            [64]byte
	pruneBufLeetL               [64]byte
	pruneBufLeetLSq1            [64]byte
	pruneBufLeetLSq2            [64]byte
	pruneAuxBuf                 [64]byte
	pruneSeenBuf                [12][32]byte
	pruneCandCache              [16]pruneCandCacheEntry
	pruneWinToks                [32]string
	pruneWinHashes              [32]uint32
	pruneWinKeys                [32]uint64
	pruneWinBuf                 [256]byte
	pruneWinTmpA                [64]byte
	pruneWinTmpB                [64]byte
}

var workspacePool = sync.Pool{
	New: func() any {
		return &scanWorkspace{
			accentedBuf:    make([]byte, 0, 256),
			strippedBuf:    make([]byte, 0, 256),
			accentedTokens: make([]string, 0, 48),
			strippedTokens: make([]string, 0, 48),
			strHashes:      make([]uint32, 0, 48),
			strKeys:        make([]uint64, 0, 48),
			tokSpans:       make([]uint64, 0, 48),
		}
	},
}

func clearPooledStrings(s []string, dirty int) []string {
	n := max(len(s), min(dirty, cap(s)))
	if n > 0 {
		clear(s[:n])
	}
	return s[:0]
}

func resetColdStrings(s []string, dirty, maxCap int) []string {
	if cap(s) > maxCap {
		return nil
	}
	return clearPooledStrings(s, dirty)
}

func acquireWorkspace() *scanWorkspace {
	ws := workspacePool.Get().(*scanWorkspace)
	ws.accentedBuf = ws.accentedBuf[:0]
	ws.strippedBuf = ws.strippedBuf[:0]
	ws.commaBreaks = ws.commaBreaks[:0]
	ws.sentenceBreaks = ws.sentenceBreaks[:0]
	return ws
}

func resetPosSlice(s []int) []int {
	if cap(s) > maxPooledPositionCap {
		return nil
	}
	return s[:0]
}

func (ws *scanWorkspace) resetPositions() {
	if !ws.positionsDirty {
		return
	}
	ws.positionsDirty = false
	ws.intimatePos = resetPosSlice(ws.intimatePos)
	ws.extortionPos = resetPosSlice(ws.extortionPos)
	ws.selfHarmMeansPos = resetPosSlice(ws.selfHarmMeansPos)
	ws.selfHarmIntentPos = resetPosSlice(ws.selfHarmIntentPos)
	ws.imminentPos = resetPosSlice(ws.imminentPos)
	ws.violencePos = resetPosSlice(ws.violencePos)
	ws.jailbreakOverridePos = resetPosSlice(ws.jailbreakOverridePos)
	ws.jailbreakTargetPos = resetPosSlice(ws.jailbreakTargetPos)
	ws.jailbreakPersonaPos = resetPosSlice(ws.jailbreakPersonaPos)
	ws.jailbreakForbiddenPos = resetPosSlice(ws.jailbreakForbiddenPos)
	ws.victimPassivePos = resetPosSlice(ws.victimPassivePos)
	ws.bullyingVerbPos = resetPosSlice(ws.bullyingVerbPos)
}

func (ws *scanWorkspace) appendArenaString(b []byte) string {
	if ws == nil {
		return string(b)
	}
	start := len(ws.deobfByteArena)
	ws.deobfByteArena = append(ws.deobfByteArena, b...)
	return unsafeBytesToString(ws.deobfByteArena[start:])
}

func (ws *scanWorkspace) allocArenaTokens(src []string) []string {
	if ws == nil {
		return slices.Clone(src)
	}
	start := len(ws.deobfTokenArena)
	ws.deobfTokenArena = append(ws.deobfTokenArena, src...)
	end := len(ws.deobfTokenArena)
	return ws.deobfTokenArena[start:end:end]
}

func (ws *scanWorkspace) reserveArenaTokens(n int) []string {
	if ws == nil {
		return make([]string, 0, n)
	}
	start := len(ws.deobfTokenArena)
	ws.deobfTokenArena = slices.Grow(ws.deobfTokenArena, n)
	ws.deobfTokenArena = ws.deobfTokenArena[:start+n]
	return ws.deobfTokenArena[start : start : start+n]
}

func (ws *scanWorkspace) allocArenaHashes(src []uint32) []uint32 {
	if ws == nil {
		return slices.Clone(src)
	}
	start := len(ws.deobfHashArena)
	ws.deobfHashArena = append(ws.deobfHashArena, src...)
	end := len(ws.deobfHashArena)
	return ws.deobfHashArena[start:end:end]
}

func (ws *scanWorkspace) reserveArenaHashes(n int) []uint32 {
	if ws == nil {
		return make([]uint32, 0, n)
	}
	start := len(ws.deobfHashArena)
	ws.deobfHashArena = slices.Grow(ws.deobfHashArena, n)
	ws.deobfHashArena = ws.deobfHashArena[:start+n]
	return ws.deobfHashArena[start : start : start+n]
}

func (ws *scanWorkspace) allocArenaKeys(src []uint64) []uint64 {
	if ws == nil {
		return slices.Clone(src)
	}
	start := len(ws.deobfKeyArena)
	ws.deobfKeyArena = append(ws.deobfKeyArena, src...)
	end := len(ws.deobfKeyArena)
	return ws.deobfKeyArena[start:end:end]
}

func (ws *scanWorkspace) reserveArenaKeys(n int) []uint64 {
	if ws == nil {
		return make([]uint64, 0, n)
	}
	start := len(ws.deobfKeyArena)
	ws.deobfKeyArena = slices.Grow(ws.deobfKeyArena, n)
	ws.deobfKeyArena = ws.deobfKeyArena[:start+n]
	return ws.deobfKeyArena[start : start : start+n]
}

func (ws *scanWorkspace) reserveArenaCommas(n int) []int {
	if ws == nil {
		return make([]int, 0, n)
	}
	start := len(ws.deobfCommaArena)
	ws.deobfCommaArena = slices.Grow(ws.deobfCommaArena, n)
	ws.deobfCommaArena = ws.deobfCommaArena[:start+n]
	return ws.deobfCommaArena[start : start : start+n]
}

func (ws *scanWorkspace) reserveArenaSentences(n int) []int {
	if ws == nil {
		return make([]int, 0, n)
	}
	start := len(ws.deobfSentenceArena)
	ws.deobfSentenceArena = slices.Grow(ws.deobfSentenceArena, n)
	ws.deobfSentenceArena = ws.deobfSentenceArena[:start+n]
	return ws.deobfSentenceArena[start : start : start+n]
}

func (ws *scanWorkspace) markDeobfArena() (int, int, int) {
	if ws == nil {
		return 0, 0, 0
	}
	return len(ws.deobfTokenArena), len(ws.deobfHashArena), len(ws.deobfByteArena)
}

func (ws *scanWorkspace) rewindDeobfArena(tokMark, hashMark, byteMark int) {
	if ws == nil {
		return
	}
	if len(ws.deobfTokenArena) > ws.dirtyDeobfToks {
		ws.dirtyDeobfToks = len(ws.deobfTokenArena)
	}
	if tokMark <= len(ws.deobfTokenArena) {
		ws.deobfTokenArena = ws.deobfTokenArena[:tokMark]
	}
	if hashMark <= len(ws.deobfHashArena) {
		ws.deobfHashArena = ws.deobfHashArena[:hashMark]
	}
	if byteMark <= len(ws.deobfByteArena) {
		ws.deobfByteArena = ws.deobfByteArena[:byteMark]
	}
}

func (ws *scanWorkspace) allocArenaLeetMask(n int, base []bool) []bool {
	if ws == nil {
		out := make([]bool, n)
		copy(out, base)
		return out
	}
	start := len(ws.deobfLeetArena)
	ws.deobfLeetArena = slices.Grow(ws.deobfLeetArena, n)
	end := start + n
	ws.deobfLeetArena = ws.deobfLeetArena[:end]
	out := ws.deobfLeetArena[start:end:end]
	clear(out)
	copy(out, base)
	return out
}

func releaseWorkspace(ws *scanWorkspace) {
	ws.normalizedRaw = ""
	if cap(ws.accentedBuf) > maxHotPooledBufferCap || cap(ws.strippedBuf) > maxHotPooledBufferCap ||
		cap(ws.accentedTokens) > maxHotPooledTokenCap || cap(ws.strippedTokens) > maxHotPooledTokenCap ||
		cap(ws.strHashes) > maxHotPooledTokenCap || cap(ws.strKeys) > maxHotPooledTokenCap ||
		cap(ws.tokSpans) > maxHotPooledTokenCap || cap(ws.candidateIndices) > maxHotPooledTokenCap ||
		cap(ws.candidateFlags) > maxHotPooledTokenCap || cap(ws.commaBreaks) > maxHotPooledTokenCap ||
		cap(ws.sentenceBreaks) > maxHotPooledTokenCap {
		return
	}
	if ws.positionsDirty {
		ws.resetPositions()
	}
	if ws.usedCold {
		ws.maskedTokens = resetColdStrings(ws.maskedTokens, ws.dirtyMaskedToks, maxColdPooledTokenCap)
		ws.collapseAccToks = resetColdStrings(ws.collapseAccToks, ws.dirtyCollapseAccentedTokens, maxColdPooledTokenCap)
		ws.collapseStrToks = resetColdStrings(ws.collapseStrToks, ws.dirtyCollapseStrippedTokens, maxColdPooledTokenCap)
		ws.symAccToks = resetColdStrings(ws.symAccToks, ws.dirtySymAccToks, maxColdPooledTokenCap)
		ws.symStrToks = resetColdStrings(ws.symStrToks, ws.dirtySymStrToks, maxColdPooledTokenCap)
		ws.deobfTokenArena = resetColdStrings(ws.deobfTokenArena, ws.dirtyDeobfToks, maxColdPooledArenaCap)
		ws.censorTokens = resetColdStrings(ws.censorTokens, ws.dirtyCensorToks, maxColdPooledTokenCap)
		if cap(ws.collapseAccBuf) > maxColdPooledBufferCap {
			ws.collapseAccBuf = nil
		} else {
			ws.collapseAccBuf = ws.collapseAccBuf[:0]
		}
		if cap(ws.collapseStrBuf) > maxColdPooledBufferCap {
			ws.collapseStrBuf = nil
		} else {
			ws.collapseStrBuf = ws.collapseStrBuf[:0]
		}
		if cap(ws.symAccBuf) > maxColdPooledBufferCap {
			ws.symAccBuf = nil
		} else {
			ws.symAccBuf = ws.symAccBuf[:0]
		}
		if cap(ws.symStrBuf) > maxColdPooledBufferCap {
			ws.symStrBuf = nil
		} else {
			ws.symStrBuf = ws.symStrBuf[:0]
		}
		if cap(ws.deobfByteArena) > maxColdPooledBufferCap {
			ws.deobfByteArena = nil
		} else {
			ws.deobfByteArena = ws.deobfByteArena[:0]
		}
		if cap(ws.censorBuf) > maxColdPooledBufferCap {
			ws.censorBuf = nil
		} else {
			ws.censorBuf = ws.censorBuf[:0]
		}
		if cap(ws.maskedHashes) > maxColdPooledTokenCap {
			ws.maskedHashes = nil
		} else {
			ws.maskedHashes = ws.maskedHashes[:0]
		}
		if cap(ws.collapseHashes) > maxColdPooledTokenCap {
			ws.collapseHashes = nil
		} else {
			ws.collapseHashes = ws.collapseHashes[:0]
		}
		if cap(ws.collapseKeys) > maxColdPooledTokenCap {
			ws.collapseKeys = nil
		} else {
			ws.collapseKeys = ws.collapseKeys[:0]
		}
		if cap(ws.collapseCommas) > maxColdPooledTokenCap {
			ws.collapseCommas = nil
		} else {
			ws.collapseCommas = ws.collapseCommas[:0]
		}
		if cap(ws.collapseSentences) > maxColdPooledTokenCap {
			ws.collapseSentences = nil
		} else {
			ws.collapseSentences = ws.collapseSentences[:0]
		}
		if cap(ws.collapseClauses) > maxColdPooledTokenCap {
			ws.collapseClauses = nil
		} else {
			ws.collapseClauses = ws.collapseClauses[:0]
		}
		if cap(ws.collapseLeetIdxs) > maxColdPooledTokenCap {
			ws.collapseLeetIdxs = nil
		} else {
			ws.collapseLeetIdxs = ws.collapseLeetIdxs[:0]
		}
		if cap(ws.symHashes) > maxColdPooledTokenCap {
			ws.symHashes = nil
		} else {
			ws.symHashes = ws.symHashes[:0]
		}
		if cap(ws.symKeys) > maxColdPooledTokenCap {
			ws.symKeys = nil
		} else {
			ws.symKeys = ws.symKeys[:0]
		}
		if cap(ws.symCommas) > maxColdPooledTokenCap {
			ws.symCommas = nil
		} else {
			ws.symCommas = ws.symCommas[:0]
		}
		if cap(ws.symSentences) > maxColdPooledTokenCap {
			ws.symSentences = nil
		} else {
			ws.symSentences = ws.symSentences[:0]
		}
		if cap(ws.symClauses) > maxColdPooledTokenCap {
			ws.symClauses = nil
		} else {
			ws.symClauses = ws.symClauses[:0]
		}
		if cap(ws.symLeetIdxs) > maxColdPooledTokenCap {
			ws.symLeetIdxs = nil
		} else {
			ws.symLeetIdxs = ws.symLeetIdxs[:0]
		}
		if cap(ws.deobfHashArena) > maxColdPooledArenaCap {
			ws.deobfHashArena = nil
		} else {
			ws.deobfHashArena = ws.deobfHashArena[:0]
		}
		if cap(ws.deobfKeyArena) > maxColdPooledArenaCap {
			ws.deobfKeyArena = nil
		} else {
			ws.deobfKeyArena = ws.deobfKeyArena[:0]
		}
		if cap(ws.deobfCommaArena) > maxColdPooledArenaCap {
			ws.deobfCommaArena = nil
		} else {
			ws.deobfCommaArena = ws.deobfCommaArena[:0]
		}
		if cap(ws.deobfSentenceArena) > maxColdPooledArenaCap {
			ws.deobfSentenceArena = nil
		} else {
			ws.deobfSentenceArena = ws.deobfSentenceArena[:0]
		}
		if cap(ws.deobfLeetArena) > maxColdPooledArenaCap {
			ws.deobfLeetArena = nil
		} else {
			ws.deobfLeetArena = ws.deobfLeetArena[:0]
		}
		if cap(ws.censorLeadD) > maxColdPooledTokenCap {
			ws.censorLeadD = nil
		} else {
			ws.censorLeadD = ws.censorLeadD[:0]
		}
		ws.dirtyMaskedToks = 0
		ws.dirtyCollapseAccentedTokens = 0
		ws.dirtyCollapseStrippedTokens = 0
		ws.dirtySymAccToks = 0
		ws.dirtySymStrToks = 0
		ws.dirtyDeobfToks = 0
		ws.dirtyCensorToks = 0
		ws.usedCold = false
	}
	if cap(ws.friendJoinBuf) > maxColdPooledBufferCap {
		ws.friendJoinBuf = nil
	} else if len(ws.friendJoinBuf) > 0 {
		ws.friendJoinBuf = ws.friendJoinBuf[:0]
	}
	if len(ws.accentedTokens) > 0 || ws.dirtyAccToks > 0 {
		ws.accentedTokens = clearPooledStrings(ws.accentedTokens, ws.dirtyAccToks)
		ws.dirtyAccToks = 0
	}
	ws.strippedTokens = clearPooledStrings(ws.strippedTokens, ws.dirtyStrToks)
	ws.dirtyStrToks = 0
	ws.strHashes = ws.strHashes[:0]
	ws.strKeys = ws.strKeys[:0]
	ws.tokSpans = ws.tokSpans[:0]
	ws.candidateIndices = ws.candidateIndices[:0]
	ws.candidateFlags = ws.candidateFlags[:0]
	workspacePool.Put(ws)
}
