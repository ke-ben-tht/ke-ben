package safety

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type friendMessageFragment struct {
	body                    string
	tokenCount              int
	lastTokenLen            int
	firstChar               byte
	hasAccents              bool
	endsTerminalPunctuation bool
	isNoiseOnly             bool
	singlePiece             string
	singleStrippedLen       int
	hasLeetOrCensor         bool
}

type friendMessageCursor struct {
	ws           *scanWorkspace
	curr         friendMessageFragment
	items        []string
	descending   bool
	scanIdx      int
	fragmentsBuf [24]friendMessageFragment
	fragmentsLen int
}

func newFriendMessageCursor(ws *scanWorkspace, curr friendMessageFragment, history []string, descending bool) friendMessageCursor {
	scanIdx := len(history) - 1
	if descending {
		scanIdx = 0
	}
	return friendMessageCursor{
		ws:         ws,
		curr:       curr,
		items:      history,
		descending: descending,
		scanIdx:    scanIdx,
	}
}

func (c *friendMessageCursor) fragmentAt(revIdx int) (friendMessageFragment, bool) {
	if revIdx == 0 {
		return c.curr, true
	}
	cacheIdx := revIdx - 1
	for c.fragmentsLen <= cacheIdx {
		if c.descending {
			if c.scanIdx >= len(c.items) {
				return friendMessageFragment{}, false
			}
			msg := c.items[c.scanIdx]
			c.scanIdx++
			if strings.TrimSpace(msg) == "" {
				continue
			}
			if c.fragmentsLen >= len(c.fragmentsBuf) {
				return friendMessageFragment{}, false
			}
			c.fragmentsBuf[c.fragmentsLen] = parseFriendMessageFragment(c.ws, msg)
			c.fragmentsLen++
		} else {
			if c.scanIdx < 0 {
				return friendMessageFragment{}, false
			}
			msg := c.items[c.scanIdx]
			c.scanIdx--
			if strings.TrimSpace(msg) == "" {
				continue
			}
			if c.fragmentsLen >= len(c.fragmentsBuf) {
				return friendMessageFragment{}, false
			}
			c.fragmentsBuf[c.fragmentsLen] = parseFriendMessageFragment(c.ws, msg)
			c.fragmentsLen++
		}
	}
	return c.fragmentsBuf[cacheIdx], true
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
	case '*', '?', '@', '$', '!':
		return true
	default:
		return false
	}
}

func lastVisibleNonSpaceRune(s string) rune {
	for pos := len(s); pos > 0; {
		if s[pos-1] < utf8.RuneSelf {
			b := s[pos-1]
			pos--
			if b != ' ' && b != '\t' && b != '\n' && b != '\r' && b != '\v' && b != '\f' {
				return rune(b)
			}
			continue
		}
		r, size := utf8.DecodeLastRuneInString(s[:pos])
		pos -= size
		if !unicode.IsSpace(r) && !isIgnoredInvisibleRune(r) {
			return r
		}
	}
	return 0
}

func buildFriendMessageFragment(trimmed, normalizedRaw string, views *TokenViews) friendMessageFragment {
	frag := friendMessageFragment{
		body:                    trimmed,
		endsTerminalPunctuation: isFriendTerminalPunctRune(lastVisibleNonSpaceRune(trimmed)),
		hasAccents:              views.HasNonASCII,
	}
	if n := len(views.Stripped); n > 0 {
		frag.tokenCount = n
		frag.lastTokenLen = len(views.Stripped[n-1])
		if n == 1 {
			tok0 := views.Stripped[0]
			frag.singleStrippedLen = len(tok0)
			if len(tok0) == 1 {
				frag.firstChar = tok0[0]
			}
			if len(tok0) <= 4 && strings.ContainsAny(trimmed, "*?@$!") {
				frag.hasLeetOrCensor = true
			}
			if len(tok0) <= 3 && views.HasLeetCandidate {
				frag.hasLeetOrCensor = true
			}
		}
		return frag
	}

	if strings.ContainsAny(trimmed, "*?@$!") {
		frag.hasLeetOrCensor = true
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

func parseFriendMessageFragment(ws *scanWorkspace, raw string) friendMessageFragment {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return friendMessageFragment{isNoiseOnly: true}
	}
	if len(trimmed) == 1 {
		b := trimmed[0]
		if lower := b | 0x20; lower >= 'a' && lower <= 'z' {
			return friendMessageFragment{
				body:              trimmed,
				tokenCount:        1,
				lastTokenLen:      1,
				firstChar:         lower,
				singleStrippedLen: 1,
			}
		}
	}
	views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, false)
	return buildFriendMessageFragment(trimmed, normalizedRaw, &views)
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

func fragmentCanStartGlued(frag friendMessageFragment) bool {
	if frag.singleStrippedLen == 1 || (frag.hasLeetOrCensor && frag.singlePiece != "") {
		return true
	}
	return frag.tokenCount == 1 && frag.singleStrippedLen <= 4 && !frag.endsTerminalPunctuation
}

func containsGluedCrossMessageProfanity(c *friendMessageCursor) bool {
	if !fragmentCanStartGlued(c.curr) {
		return false
	}
	var buf [96]byte
	nonNoisePieces := 0
	var pieces [16]string
	pieceHasAccent := [16]bool{}
	pieceSingleChar := [16]bool{}
	pieceNeedsSpaceScan := [16]bool{}
	pieceHasLeetOrCensor := [16]bool{}
	pieceIdx := 0

	for revIdx := 0; pieceIdx < len(pieces); revIdx++ {
		frag, ok := c.fragmentAt(revIdx)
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
			pieceNeedsSpaceScan[pieceIdx] = frag.singlePiece != "" || (pieceIdx > 0 && frag.endsTerminalPunctuation)
			pieceHasLeetOrCensor[pieceIdx] = frag.hasLeetOrCensor
			pieceIdx++
			nonNoisePieces++
			continue
		}
		if frag.tokenCount == 1 && frag.singleStrippedLen <= 4 && !frag.endsTerminalPunctuation {
			pieces[pieceIdx] = frag.body
			pieceHasAccent[pieceIdx] = frag.hasAccents
			pieceSingleChar[pieceIdx] = false
			pieceNeedsSpaceScan[pieceIdx] = false
			pieceHasLeetOrCensor[pieceIdx] = frag.hasLeetOrCensor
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
		anyLeetOrCensor := false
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
			if pieceHasLeetOrCensor[p] {
				anyLeetOrCensor = true
			}
		}
		if tooLong {
			break
		}
		if allSingle {
			if count == 2 && !anyAccent && !anyLeetOrCensor {
				continue
			}
			if count == 3 && !anyAccent && strings.EqualFold(unsafeBytesToString(out), "cac") && pieceIdx > 3 {
				prevPiece := pieces[3]
				if len(prevPiece) == 1 && isQuizOptionByte(prevPiece[0]|0x20) {
					continue
				}
			}
			candidate := unsafeBytesToString(out)
			if !anyAccent && !anyLeetOrCensor && !mayMatchGluedASCIIWord(candidate) {
				continue
			}
			c.ws.friendJoinBuf = append(c.ws.friendJoinBuf[:0], out...)
			if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
				return true
			}
		} else {
			if count <= 3 && anyLeetOrCensor && len(out) <= 8 &&
				pieces[0] != "?" && pieces[0] != "!" && pieces[0] != "*" {
				c.ws.friendJoinBuf = append(c.ws.friendJoinBuf[:0], out...)
				if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
					return true
				}
			}
			if count <= 4 && anyNeedsSpaceScan {
				c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, pieces[:count], " ")
				if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
					return true
				}
			}
		}
	}
	return false
}

func containsBoundarySplitWithPrefix(c *friendMessageCursor) bool {
	if c.curr.tokenCount != 1 || c.curr.singleStrippedLen > 3 || c.curr.endsTerminalPunctuation {
		return false
	}
	var tailPieces [7]string
	tailCount := 0
	var anchorFragment friendMessageFragment
	hasAnchor := false
	for revIdx := 0; tailCount < 6; revIdx++ {
		frag, ok := c.fragmentAt(revIdx)
		if !ok {
			break
		}
		if frag.isNoiseOnly {
			continue
		}
		if frag.tokenCount == 1 && frag.singleStrippedLen <= 3 && !frag.endsTerminalPunctuation {
			tailPieces[tailCount] = frag.body
			tailCount++
			continue
		}
		if frag.tokenCount >= 2 && frag.tokenCount <= 4 && !frag.endsTerminalPunctuation &&
			frag.lastTokenLen <= 2 {
			anchorFragment = frag
			hasAnchor = true
		}
		break
	}
	if !hasAnchor || tailCount == 0 {
		return false
	}
	hasSingleBoundary := anchorFragment.lastTokenLen == 1
	if !hasSingleBoundary {
		for _, tailPiece := range tailPieces[:tailCount] {
			if utf8.RuneCountInString(tailPiece) == 1 {
				hasSingleBoundary = true
				break
			}
		}
	}
	if !hasSingleBoundary {
		return false
	}
	tailPieces[tailCount] = anchorFragment.body
	c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, tailPieces[:tailCount+1], "")
	return containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf))
}

func isQuizOptionFragment(frag friendMessageFragment) bool {
	return frag.tokenCount == 1 && !frag.hasAccents && frag.singleStrippedLen == 1 && isQuizOptionByte(frag.firstChar)
}

func mayMatchGluedASCIIWord(candidate string) bool {
	if len(candidate) == 0 {
		return false
	}
	var lowerBuf [96]byte
	if len(candidate) > len(lowerBuf) {
		return true
	}
	for i := 0; i < len(candidate); i++ {
		b := candidate[i]
		if b >= utf8.RuneSelf || (b >= '0' && b <= '9') {
			return true
		}
		lower := b | 0x20
		if lower < 'a' || lower > 'z' {
			return true
		}
		lowerBuf[i] = lower
	}
	word := unsafeBytesToString(lowerBuf[:len(candidate)])
	if profanityAutomaton.HasToken(word) {
		return true
	}
	if len(word) >= 5 && mergedCompoundAC.scanFlags(word) != 0 {
		return true
	}
	return hasAdjacentDuplicateByte(word) || tokenMayBeTelex(word)
}

func containsShortPhraseCrossMessageProfanity(c *friendMessageCursor) bool {
	if c.curr.tokenCount == 0 || c.curr.tokenCount > 3 {
		return false
	}
	var parts [6]string
	var fragments [6]friendMessageFragment
	partCount := 0
	totalTokens := 0
	allSinglePlainASCII := true
	for revIdx := 0; partCount < len(parts); revIdx++ {
		frag, ok := c.fragmentAt(revIdx)
		if !ok {
			break
		}
		if frag.isNoiseOnly {
			continue
		}
		if revIdx > 0 && frag.endsTerminalPunctuation {
			break
		}
		if frag.tokenCount == 0 || frag.tokenCount > 3 {
			break
		}
		if totalTokens+frag.tokenCount > 14 {
			break
		}
		if allSinglePlainASCII {
			body := frag.body
			if frag.tokenCount != 1 || frag.hasAccents || frag.hasLeetOrCensor || frag.endsTerminalPunctuation ||
				len(body) != 1 || (body[0]|0x20) < 'a' || (body[0]|0x20) > 'z' {
				allSinglePlainASCII = false
			}
		}
		parts[partCount] = frag.body
		fragments[partCount] = frag
		partCount++
		totalTokens += frag.tokenCount
	}
	if partCount < 2 {
		return false
	}
	c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, parts[:partCount], " ")
	found, mayMatchSuffix := containsProfanityForCrossMessageSuffix(c.ws, unsafeBytesToString(c.ws.friendJoinBuf))
	if found {
		return true
	}
	if !mayMatchSuffix || allSinglePlainASCII {
		return false
	}
	for count := 2; count < partCount; count++ {
		if count == 3 && partCount > 3 &&
			isQuizOptionFragment(fragments[0]) && isQuizOptionFragment(fragments[1]) &&
			isQuizOptionFragment(fragments[2]) && isQuizOptionFragment(fragments[3]) {
			continue
		}
		c.ws.friendJoinBuf = joinReversedPartsInto(c.ws.friendJoinBuf, parts[:count], " ")
		if containsProfanityWithWorkspace(c.ws, unsafeBytesToString(c.ws.friendJoinBuf)) {
			return true
		}
	}
	return false
}

func CanTriggerCrossMessageProfanity(currentBody string) bool {
	ws := acquireWorkspace()
	currentFragment := parseFriendMessageFragment(ws, currentBody)
	releaseWorkspace(ws)
	return !currentFragment.isNoiseOnly && currentFragment.tokenCount <= 3
}

func containsFriendMessagesCrossProfanityFromFragment(ws *scanWorkspace, currentFragment friendMessageFragment, history []string, descending bool) bool {
	if len(history) == 0 || currentFragment.isNoiseOnly || currentFragment.tokenCount > 3 {
		return false
	}
	cursor := newFriendMessageCursor(ws, currentFragment, history, descending)
	if _, ok := cursor.fragmentAt(1); !ok {
		return false
	}
	if containsGluedCrossMessageProfanity(&cursor) {
		return true
	}
	if containsBoundarySplitWithPrefix(&cursor) {
		return true
	}
	if containsShortPhraseCrossMessageProfanity(&cursor) {
		return true
	}
	return false
}

func containsFriendMessagesCrossProfanityWithWorkspace(ws *scanWorkspace, currentBody string, history []string, descending bool) bool {
	if len(history) == 0 {
		return false
	}
	currentFragment := parseFriendMessageFragment(ws, currentBody)
	return containsFriendMessagesCrossProfanityFromFragment(ws, currentFragment, history, descending)
}

func containsFriendMessagesCrossProfanity(currentBody string, history []string, descending bool) bool {
	if len(history) == 0 {
		return false
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	return containsFriendMessagesCrossProfanityWithWorkspace(ws, currentBody, history, descending)
}

func ContainsCrossMessageProfanityDescending(currentBody string, recentDescending []string) bool {
	return containsFriendMessagesCrossProfanity(currentBody, recentDescending, true)
}

func ContainsFriendMessagesProfanity(currentBody string, recentAscending []string) bool {
	trimmed := strings.TrimSpace(currentBody)
	if trimmed == "" {
		return false
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	ws.splitCtxChecked = false
	resetDeobfArenaSlices(ws)

	views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, false)
	var currentFragment friendMessageFragment
	canCross := len(recentAscending) > 0 && len(views.Stripped) <= 3
	if canCross {
		currentFragment = buildFriendMessageFragment(trimmed, normalizedRaw, &views)
	}
	if len(views.Stripped) > 0 {
		if found, _ := containsProfanityEvaluatedWithWorkspace(ws, normalizedRaw, &views, false); found {
			return true
		}
	}
	if !canCross {
		return false
	}
	return containsFriendMessagesCrossProfanityFromFragment(ws, currentFragment, recentAscending, false)
}
