package safety

import (
	"slices"
	"sync"
)

type TokenViews struct {
	Accented              []string
	Stripped              []string
	CommaBreaks           []int
	HasNonASCII           bool
	HasObfuscationSep     bool
	HasStretched          bool
	HasLeetCandidate      bool
	HasInlineLeetSym      bool
	HasSingleCharRun      bool
	HasCensorMask         bool
	HasTelexCandidate     bool
	HasVNICandidate       bool
	HasSlowTuRun          bool
	hasTrailingRepeat     bool
	hasMixedAlnum         bool
	hasTripleSlash        bool
	hasSpacedSym          bool
	hasNonLowerInStripped bool
	hasLeadingDigitAlnum  bool
	hasTrailingDigitAlnum bool
	hasLongTokOverflow    bool
	hasSingleCharTok      bool
	longTokMask           uint64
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
	circumflexLettersMask uint32 = 1<<('a'-'a') | 1<<('e'-'a') | 1<<('o'-'a')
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
	maxPooledBufferCap = 32768
	maxPooledTokenCap  = 4096
	maxPooledArenaCap  = 16384
)

type scanWorkspace struct {
	accBuf           []byte
	strBuf           []byte
	accToks          []string
	strToks          []string
	strHashes        []uint32
	strKeys          []uint64
	tokSpans         []uint64
	candIdxs         []int
	candFlags        []uint8
	maskedToks       []string
	maskedHashes     []uint32
	commaBreaks      []int
	collapseAccBuf   []byte
	collapseStrBuf   []byte
	collapseAccToks  []string
	collapseStrToks  []string
	collapseHashes   []uint32
	collapseCommas   []int
	collapseLeetIdxs []int
	symAccBuf        []byte
	symStrBuf        []byte
	symAccToks       []string
	symStrToks       []string
	symHashes        []uint32
	symCommas        []int
	symLeetIdxs      []int
	deobfByteArena   []byte
	deobfTokArena    []string
	deobfHashArena   []uint32
	deobfCommaArena  []int
	deobfLeetArena   []bool
	censorBuf        []byte
	censorToks       []string
	censorLeadD      []bool
	friendJoinBuf    []byte
	dirtyAccToks     int
	dirtyStrToks     int
	dirtyMaskedToks  int
	dirtyColAccToks  int
	dirtyColStrToks  int
	dirtySymAccToks  int
	dirtySymStrToks  int
	dirtyDeobfToks   int
	dirtyCensorToks  int
	usedCold         bool
	positionsDirty   bool
	intimatePos      []int
	extortionPos     []int
	shMeansPos       []int
	shIntentPos      []int
	imminentPos      []int
	violencePos      []int
	jbOverridePos    []int
	jbTargetPos      []int
	jbPersonaPos     []int
	jbForbidden      []int
	victimPassivePos []int
	bullyingVerbPos  []int
}

var workspacePool = sync.Pool{
	New: func() any {
		return &scanWorkspace{
			accBuf:    make([]byte, 0, 256),
			strBuf:    make([]byte, 0, 256),
			accToks:   make([]string, 0, 48),
			strToks:   make([]string, 0, 48),
			strHashes: make([]uint32, 0, 48),
			strKeys:   make([]uint64, 0, 48),
			tokSpans:  make([]uint64, 0, 48),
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

func acquireWorkspace() *scanWorkspace {
	ws := workspacePool.Get().(*scanWorkspace)
	ws.accBuf = ws.accBuf[:0]
	ws.strBuf = ws.strBuf[:0]
	ws.commaBreaks = ws.commaBreaks[:0]
	return ws
}

func resetPosSlice(s []int) []int {
	if cap(s) > maxPooledTokenCap {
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
	ws.shMeansPos = resetPosSlice(ws.shMeansPos)
	ws.shIntentPos = resetPosSlice(ws.shIntentPos)
	ws.imminentPos = resetPosSlice(ws.imminentPos)
	ws.violencePos = resetPosSlice(ws.violencePos)
	ws.jbOverridePos = resetPosSlice(ws.jbOverridePos)
	ws.jbTargetPos = resetPosSlice(ws.jbTargetPos)
	ws.jbPersonaPos = resetPosSlice(ws.jbPersonaPos)
	ws.jbForbidden = resetPosSlice(ws.jbForbidden)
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
	start := len(ws.deobfTokArena)
	ws.deobfTokArena = append(ws.deobfTokArena, src...)
	end := len(ws.deobfTokArena)
	return ws.deobfTokArena[start:end:end]
}

func (ws *scanWorkspace) reserveArenaTokens(n int) []string {
	if ws == nil {
		return make([]string, 0, n)
	}
	start := len(ws.deobfTokArena)
	ws.deobfTokArena = slices.Grow(ws.deobfTokArena, n)
	ws.deobfTokArena = ws.deobfTokArena[:start+n]
	return ws.deobfTokArena[start : start : start+n]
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

func (ws *scanWorkspace) reserveArenaCommas(n int) []int {
	if ws == nil {
		return make([]int, 0, n)
	}
	start := len(ws.deobfCommaArena)
	ws.deobfCommaArena = slices.Grow(ws.deobfCommaArena, n)
	ws.deobfCommaArena = ws.deobfCommaArena[:start+n]
	return ws.deobfCommaArena[start : start : start+n]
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
	if cap(ws.accBuf) > maxPooledBufferCap || cap(ws.strBuf) > maxPooledBufferCap ||
		cap(ws.accToks) > maxPooledTokenCap || cap(ws.strToks) > maxPooledTokenCap ||
		cap(ws.strHashes) > maxPooledTokenCap || cap(ws.strKeys) > maxPooledTokenCap ||
		cap(ws.tokSpans) > maxPooledTokenCap || cap(ws.candIdxs) > maxPooledTokenCap ||
		cap(ws.candFlags) > maxPooledTokenCap || cap(ws.commaBreaks) > maxPooledTokenCap {
		return
	}
	if ws.positionsDirty {
		ws.resetPositions()
	}
	if ws.usedCold {
		ws.maskedToks = clearPooledStrings(ws.maskedToks, ws.dirtyMaskedToks)
		ws.collapseAccToks = clearPooledStrings(ws.collapseAccToks, ws.dirtyColAccToks)
		ws.collapseStrToks = clearPooledStrings(ws.collapseStrToks, ws.dirtyColStrToks)
		ws.symAccToks = clearPooledStrings(ws.symAccToks, ws.dirtySymAccToks)
		ws.symStrToks = clearPooledStrings(ws.symStrToks, ws.dirtySymStrToks)
		ws.deobfTokArena = clearPooledStrings(ws.deobfTokArena, ws.dirtyDeobfToks)
		ws.censorToks = clearPooledStrings(ws.censorToks, ws.dirtyCensorToks)
		if cap(ws.collapseAccBuf) > maxPooledBufferCap {
			ws.collapseAccBuf = nil
		} else {
			ws.collapseAccBuf = ws.collapseAccBuf[:0]
		}
		if cap(ws.collapseStrBuf) > maxPooledBufferCap {
			ws.collapseStrBuf = nil
		} else {
			ws.collapseStrBuf = ws.collapseStrBuf[:0]
		}
		if cap(ws.symAccBuf) > maxPooledBufferCap {
			ws.symAccBuf = nil
		} else {
			ws.symAccBuf = ws.symAccBuf[:0]
		}
		if cap(ws.symStrBuf) > maxPooledBufferCap {
			ws.symStrBuf = nil
		} else {
			ws.symStrBuf = ws.symStrBuf[:0]
		}
		if cap(ws.deobfByteArena) > maxPooledBufferCap*2 {
			ws.deobfByteArena = nil
		} else {
			ws.deobfByteArena = ws.deobfByteArena[:0]
		}
		if cap(ws.censorBuf) > maxPooledBufferCap {
			ws.censorBuf = nil
		} else {
			ws.censorBuf = ws.censorBuf[:0]
		}
		if cap(ws.maskedToks) > maxPooledTokenCap {
			ws.maskedToks = nil
		}
		if cap(ws.maskedHashes) > maxPooledTokenCap {
			ws.maskedHashes = nil
		} else {
			ws.maskedHashes = ws.maskedHashes[:0]
		}
		if cap(ws.collapseAccToks) > maxPooledTokenCap {
			ws.collapseAccToks = nil
		}
		if cap(ws.collapseStrToks) > maxPooledTokenCap {
			ws.collapseStrToks = nil
		}
		if cap(ws.collapseHashes) > maxPooledTokenCap {
			ws.collapseHashes = nil
		} else {
			ws.collapseHashes = ws.collapseHashes[:0]
		}
		if cap(ws.collapseCommas) > maxPooledTokenCap {
			ws.collapseCommas = nil
		} else {
			ws.collapseCommas = ws.collapseCommas[:0]
		}
		if cap(ws.collapseLeetIdxs) > maxPooledTokenCap {
			ws.collapseLeetIdxs = nil
		} else {
			ws.collapseLeetIdxs = ws.collapseLeetIdxs[:0]
		}
		if cap(ws.symAccToks) > maxPooledTokenCap {
			ws.symAccToks = nil
		}
		if cap(ws.symStrToks) > maxPooledTokenCap {
			ws.symStrToks = nil
		}
		if cap(ws.symHashes) > maxPooledTokenCap {
			ws.symHashes = nil
		} else {
			ws.symHashes = ws.symHashes[:0]
		}
		if cap(ws.symCommas) > maxPooledTokenCap {
			ws.symCommas = nil
		} else {
			ws.symCommas = ws.symCommas[:0]
		}
		if cap(ws.symLeetIdxs) > maxPooledTokenCap {
			ws.symLeetIdxs = nil
		} else {
			ws.symLeetIdxs = ws.symLeetIdxs[:0]
		}
		if cap(ws.deobfTokArena) > maxPooledArenaCap {
			ws.deobfTokArena = nil
		}
		if cap(ws.deobfHashArena) > maxPooledArenaCap {
			ws.deobfHashArena = nil
		} else {
			ws.deobfHashArena = ws.deobfHashArena[:0]
		}
		if cap(ws.deobfCommaArena) > maxPooledArenaCap {
			ws.deobfCommaArena = nil
		} else {
			ws.deobfCommaArena = ws.deobfCommaArena[:0]
		}
		if cap(ws.deobfLeetArena) > maxPooledArenaCap {
			ws.deobfLeetArena = nil
		} else {
			ws.deobfLeetArena = ws.deobfLeetArena[:0]
		}
		if cap(ws.censorToks) > maxPooledTokenCap {
			ws.censorToks = nil
		}
		if cap(ws.censorLeadD) > maxPooledTokenCap {
			ws.censorLeadD = nil
		} else {
			ws.censorLeadD = ws.censorLeadD[:0]
		}
		ws.dirtyMaskedToks = 0
		ws.dirtyColAccToks = 0
		ws.dirtyColStrToks = 0
		ws.dirtySymAccToks = 0
		ws.dirtySymStrToks = 0
		ws.dirtyDeobfToks = 0
		ws.dirtyCensorToks = 0
		ws.usedCold = false
	}
	if cap(ws.friendJoinBuf) > maxPooledBufferCap {
		ws.friendJoinBuf = nil
	} else if len(ws.friendJoinBuf) > 0 {
		ws.friendJoinBuf = ws.friendJoinBuf[:0]
	}
	if len(ws.accToks) > 0 || ws.dirtyAccToks > 0 {
		ws.accToks = clearPooledStrings(ws.accToks, ws.dirtyAccToks)
		ws.dirtyAccToks = 0
	}
	ws.strToks = clearPooledStrings(ws.strToks, ws.dirtyStrToks)
	ws.dirtyStrToks = 0
	ws.strHashes = ws.strHashes[:0]
	ws.strKeys = ws.strKeys[:0]
	ws.tokSpans = ws.tokSpans[:0]
	ws.candIdxs = ws.candIdxs[:0]
	ws.candFlags = ws.candFlags[:0]
	workspacePool.Put(ws)
}
