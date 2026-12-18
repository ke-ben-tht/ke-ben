package safety

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type friendMsgFrag struct {
	body              string
	tokenCount        int
	lastTokLen        int
	firstChar         byte
	hasAccents        bool
	endsTerminalPunct bool
	isNoiseOnly       bool
	singlePiece       string
	singleStrippedLen int
	hasLeetOrCensor   bool
}

type friendMsgHistoryCursor struct {
	ws         *scanWorkspace
	curr       friendMsgFrag
	items      []string
	descending bool
	scanIdx    int
	fragsBuf   [24]friendMsgFrag
	frags      []friendMsgFrag
}

func newFriendMsgHistoryCursor(ws *scanWorkspace, curr friendMsgFrag, history []string, descending bool) friendMsgHistoryCursor {
	scanIdx := len(history) - 1
	if descending {
		scanIdx = 0
	}
	c := friendMsgHistoryCursor{
		ws:         ws,
		curr:       curr,
		items:      history,
		descending: descending,
		scanIdx:    scanIdx,
	}
	c.frags = c.fragsBuf[:0]
	return c
}

func (c *friendMsgHistoryCursor) fragAt(revIdx int) (friendMsgFrag, bool) {
	if revIdx == 0 {
		return c.curr, true
	}
	cacheIdx := revIdx - 1
	for len(c.frags) <= cacheIdx {
		if c.descending {
			if c.scanIdx >= len(c.items) {
				return friendMsgFrag{}, false
			}
			msg := c.items[c.scanIdx]
			c.scanIdx++
			if strings.TrimSpace(msg) == "" {
				continue
			}
			c.frags = append(c.frags, parseFriendMsgFrag(c.ws, msg))
		} else {
			if c.scanIdx < 0 {
				return friendMsgFrag{}, false
			}
			msg := c.items[c.scanIdx]
			c.scanIdx--
			if strings.TrimSpace(msg) == "" {
				continue
			}
			c.frags = append(c.frags, parseFriendMsgFrag(c.ws, msg))
		}
	}
	return c.frags[cacheIdx], true
}

func isFriendTerminalPunctRune(r rune) bool {
	switch r {
	case '.', '!', '?', ';':
		return true
	default:
		return false
	}
}

func isLeetOrCensorFragmentRune(r rune) bool {
	switch r {
	case '*', '@', '$', '!':
		return true
	default:
		return false
	}
}

func parseFriendMsgFrag(ws *scanWorkspace, raw string) friendMsgFrag {
	trimmed := strings.TrimSpace(raw)
	frag := friendMsgFrag{body: trimmed}
	if trimmed == "" {
		frag.isNoiseOnly = true
		return frag
	}
	var lastNonSpace rune
	for _, r := range trimmed {
		if !unicode.IsSpace(r) && !isIgnoredInvisibleRune(r) {
			lastNonSpace = r
		}
		if isLeetOrCensorFragmentRune(r) {
			frag.hasLeetOrCensor = true
		}
	}
	frag.endsTerminalPunct = isFriendTerminalPunctRune(lastNonSpace)

	views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, false)
	frag.hasAccents = views.HasNonASCII
	if n := len(views.Stripped); n > 0 {
		frag.tokenCount = n
		frag.lastTokLen = len(views.Stripped[n-1])
		if n == 1 {
			tok0 := views.Stripped[0]
			frag.singleStrippedLen = len(tok0)
			if len(tok0) == 1 {
				frag.firstChar = tok0[0]
			}
		}
		return frag
	}

	if frag.hasLeetOrCensor {
		var cleanBuf [8]byte
		clean := cleanBuf[:0]
		for _, r := range normalizedRaw {
			if unicode.IsSpace(r) || isIgnoredInvisibleRune(r) {
				continue
			}
			if isLeetOrCensorFragmentRune(r) {
				clean = utf8.AppendRune(clean, r)
			}
		}
		if len(clean) > 0 && len(clean) <= 3 {
			frag.singlePiece = string(clean)
			frag.singleStrippedLen = len(clean)
			return frag
		}
	}
	frag.isNoiseOnly = true
	return frag
}

func joinReversedPartsInto(buf []byte, parts []string, sep string) []byte {
	if len(parts) == 0 {
		return buf[:0]
	}
	totalLen := len(sep) * (len(parts) - 1)
	for _, p := range parts {
		totalLen += len(p)
	}
	if cap(buf) < totalLen {
		buf = make([]byte, 0, max(totalLen, 256))
	} else {
		buf = buf[:0]
	}
	for i := len(parts) - 1; i >= 0; i-- {
		if sep != "" && i < len(parts)-1 {
			buf = append(buf, sep...)
		}
		buf = append(buf, parts[i]...)
	}
	return buf
}

func fragCanStartGlued(frag friendMsgFrag) bool {
	if frag.singleStrippedLen == 1 || (frag.hasLeetOrCensor && frag.singlePiece != "") {
		return true
	}
	return frag.tokenCount == 1 && frag.singleStrippedLen <= 4 && !frag.endsTerminalPunct
}

func containsUnambiguousCrossMsgGlued(c *friendMsgHistoryCursor) bool {
	if !fragCanStartGlued(c.curr) {
		return false
	}
	var buf [96]byte
	nonNoisePieces := 0
	var pieces [16]string
	pieceHasAccent := [16]bool{}
	pieceSingleChar := [16]bool{}
	pieceNeedsSpaceScan := [16]bool{}
	pieceIdx := 0

	for revIdx := 0; pieceIdx < len(pieces); revIdx++ {
		frag, ok := c.fragAt(revIdx)
		if !ok {
			break
		}
		if frag.isNoiseOnly {
			continue
		}
		if frag.singleStrippedLen == 1 || (frag.hasLeetOrCensor && frag.singlePiece != "") {
			piece := frag.body
			if frag.singlePiece != "" {
				piece = frag.singlePiece
			}
			pieces[pieceIdx] = piece
			pieceHasAccent[pieceIdx] = frag.hasAccents
			pieceSingleChar[pieceIdx] = frag.tokenCount <= 1 && (frag.singleStrippedLen == 1 || frag.singlePiece != "")
			pieceNeedsSpaceScan[pieceIdx] = frag.singlePiece != "" || (pieceIdx > 0 && frag.endsTerminalPunct)
			pieceIdx++
			nonNoisePieces++
			continue
		}
		if frag.tokenCount == 1 && frag.singleStrippedLen <= 4 && !frag.endsTerminalPunct {
			pieces[pieceIdx] = frag.body
			pieceHasAccent[pieceIdx] = frag.hasAccents
			pieceSingleChar[pieceIdx] = false
			pieceNeedsSpaceScan[pieceIdx] = false
			pieceIdx++
			nonNoisePieces++
			continue
		}
		break
	}
	if nonNoisePieces < 2 {
		return false
	}

	for count := 2; count <= pieceIdx; count++ {
		out := buf[:0]
		allSingle := true
		anyAccent := false
		anyNeedsSpaceScan := false
		tooLong := false
		for p := count - 1; p >= 0; p-- {
			piece := pieces[p]
			if len(out)+len(piece) > len(buf) {
				tooLong = true
				break
			}
			out = append(out, piece...)
			if !pieceSingleChar[p] {
				allSingle = false
			}
			if pieceHasAccent[p] {
				anyAccent = true
			}
			if pieceNeedsSpaceScan[p] {
				anyNeedsSpaceScan = true
			}
		}
		if tooLong {
			break
		}
		if allSingle {
			if count == 2 && !anyAccent {
				continue
			}
			if count == 3 && !anyAccent && strings.EqualFold(unsafeBytesToString(out), "cac") && pieceIdx > 3 {
				prevPiece := pieces[3]
				if len(prevPiece) == 1 && isQuizOptionByte(prevPiece[0]|0x20) {
					continue
				}
			}
			c.ws.friendJoinBuf = append(c.ws.friendJoinBuf[:0], out...)
			if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
				return true
			}
		} else if count <= 4 && anyNeedsSpaceScan {
			c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, pieces[:count], " ")
			if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
				return true
			}
		}
	}
	return false
}

func containsBoundarySplitWithPrefix(c *friendMsgHistoryCursor) bool {
	if c.curr.tokenCount != 1 || c.curr.singleStrippedLen > 3 || c.curr.endsTerminalPunct {
		return false
	}
	var tailPieces [7]string
	tailCount := 0
	var anchorFrag friendMsgFrag
	hasAnchor := false
	for revIdx := 0; tailCount < 6; revIdx++ {
		frag, ok := c.fragAt(revIdx)
		if !ok {
			break
		}
		if frag.isNoiseOnly {
			continue
		}
		if frag.tokenCount == 1 && frag.singleStrippedLen <= 3 && !frag.endsTerminalPunct {
			tailPieces[tailCount] = frag.body
			tailCount++
			continue
		}
		if frag.tokenCount >= 2 && frag.tokenCount <= 4 && !frag.endsTerminalPunct &&
			frag.lastTokLen <= 2 {
			anchorFrag = frag
			hasAnchor = true
		}
		break
	}
	if !hasAnchor || tailCount == 0 {
		return false
	}
	hasSingleBoundary := anchorFrag.lastTokLen == 1
	if !hasSingleBoundary {
		for _, tp := range tailPieces[:tailCount] {
			if utf8.RuneCountInString(tp) == 1 {
				hasSingleBoundary = true
				break
			}
		}
	}
	if !hasSingleBoundary {
		return false
	}
	tailPieces[tailCount] = anchorFrag.body
	c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, tailPieces[:tailCount+1], "")
	return containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf))
}

func isPureQuizOptionFrag(frag friendMsgFrag) bool {
	return frag.tokenCount == 1 && !frag.hasAccents && frag.singleStrippedLen == 1 && isQuizOptionByte(frag.firstChar)
}

func containsShortPhraseCrossMsg(c *friendMsgHistoryCursor) bool {
	if c.curr.tokenCount == 0 || c.curr.tokenCount > 3 {
		return false
	}
	var parts [6]string
	var frags [6]friendMsgFrag
	partCount := 0
	totalTokens := 0
	for revIdx := 0; partCount < len(parts); revIdx++ {
		frag, ok := c.fragAt(revIdx)
		if !ok {
			break
		}
		if frag.isNoiseOnly {
			continue
		}
		if revIdx > 0 && frag.endsTerminalPunct {
			break
		}
		if frag.tokenCount == 0 || frag.tokenCount > 3 {
			break
		}
		if totalTokens+frag.tokenCount > 14 {
			break
		}
		parts[partCount] = frag.body
		frags[partCount] = frag
		partCount++
		totalTokens += frag.tokenCount
	}
	if partCount < 2 {
		return false
	}
	for count := 2; count <= partCount; count++ {
		if count == 3 && partCount > 3 &&
			isPureQuizOptionFrag(frags[0]) && isPureQuizOptionFrag(frags[1]) &&
			isPureQuizOptionFrag(frags[2]) && isPureQuizOptionFrag(frags[3]) {
			continue
		}
		c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, parts[:count], " ")
		if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
			return true
		}
	}
	return false
}

func CanFriendMessageTriggerCrossProfanity(currentBody string) bool {
	ws := acquireWorkspace()
	currFrag := parseFriendMsgFrag(ws, currentBody)
	releaseWorkspace(ws)
	return !currFrag.isNoiseOnly && currFrag.tokenCount <= 3
}

func containsFriendMessagesCrossProfanityWithWorkspace(ws *scanWorkspace, currentBody string, history []string, descending bool) bool {
	if len(history) == 0 {
		return false
	}
	currFrag := parseFriendMsgFrag(ws, currentBody)
	if currFrag.isNoiseOnly || currFrag.tokenCount > 3 {
		return false
	}
	cursor := newFriendMsgHistoryCursor(ws, currFrag, history, descending)
	if _, ok := cursor.fragAt(1); !ok {
		return false
	}
	if containsUnambiguousCrossMsgGlued(&cursor) {
		return true
	}
	if containsBoundarySplitWithPrefix(&cursor) {
		return true
	}
	if containsShortPhraseCrossMsg(&cursor) {
		return true
	}
	return false
}

func containsFriendMessagesCrossProfanity(currentBody string, history []string, descending bool) bool {
	if len(history) == 0 {
		return false
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	return containsFriendMessagesCrossProfanityWithWorkspace(ws, currentBody, history, descending)
}

func ContainsFriendMessagesCrossProfanityDesc(currentBody string, recentDescending []string) bool {
	return containsFriendMessagesCrossProfanity(currentBody, recentDescending, true)
}

func ContainsFriendMessagesProfanity(currentBody string, recentAscending []string) bool {
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	if containsProfanityWithWorkspace(ws, currentBody) {
		return true
	}
	return containsFriendMessagesCrossProfanityWithWorkspace(ws, currentBody, recentAscending, false)
}
