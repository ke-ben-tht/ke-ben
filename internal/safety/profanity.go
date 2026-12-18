package safety

import (
	"math"
	"math/bits"
	"strings"
	"unicode"
	"unicode/utf8"
)

func matchesProfanityTokensView(acc accentedView, stripped []string, hashes []uint32, leetMask []bool) bool {
	found, _, _, _ := matchesProfanityTokensViewTrackedOverlap(acc, stripped, hashes, nil, leetMask, nil, -1)
	return found
}

func matchesProfanityTokensViewOverlapping(acc accentedView, stripped []string, hashes []uint32, leetMask []bool, mustOverlapPos int) bool {
	found, _, _, _ := matchesProfanityTokensViewTrackedOverlap(acc, stripped, hashes, nil, leetMask, nil, mustOverlapPos)
	return found
}

func matchesProfanityTokensViewTracked(acc accentedView, stripped []string, hashes []uint32, keys []uint64, leetMask, digitStrippedMask []bool) (bool, bool, int, int) {
	return matchesProfanityTokensViewTrackedOverlap(acc, stripped, hashes, keys, leetMask, digitStrippedMask, -1)
}

func matchesProfanityTokensViewTrackedOverlap(acc accentedView, stripped []string, hashes []uint32, keys []uint64, leetMask, digitStrippedMask []bool, mustOverlapPos int) (bool, bool, int, int) {
	if len(stripped) == 0 {
		return false, false, 0, 0
	}
	found := false
	hasRejectedCtx := false
	ctxLo := len(stripped)
	ctxHi := -1
	visitMatch := func(startPos, endPos int, p MatchPayload) bool {
		if mustOverlapPos >= 0 && (endPos < mustOverlapPos || startPos > mustOverlapPos) {
			return true
		}
		lo := startPos
		hi := endPos
		switch p.Kind {
		case profUnconditional:
			found = true
			return false
		case profUnconditionalNoLeet:
			if (leetMask == nil || startPos >= len(leetMask) || !leetMask[startPos]) &&
				(len(stripped[startPos]) > 2 || !hasLeetInSpan(digitStrippedMask, startPos, startPos)) {
				found = true
				return false
			}
		case profAccentedWord:
			if matchesAccentedProfanityWordView(acc, startPos, p.Subkind) {
				found = true
				return false
			}
		case profAccentedWordOrLeet:
			if (leetMask != nil && startPos < len(leetMask) && leetMask[startPos]) ||
				matchesAccentedProfanityWordView(acc, startPos, p.Subkind) {
				found = true
				return false
			}
		case profGuarded, profGuarded2, profGuarded3, profGuarded4, profGuarded5, profGuarded6, profGuarded7:
			guardIdx := (int(p.Kind-profGuarded) << 8) | int(p.Subkind)
			if matchesProfanityGuardView(acc, startPos, endPos, guardIdx) {
				found = true
				return false
			}
		case profContextConDi:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignUnaccentedConDiView(acc, stripped, startPos, endPos)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextDM:
			benign, cLo, cHi := isMessagingDMContextView(acc, stripped, startPos)
			if !benign {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextVL:
			benign, cLo, cHi := isPhysicsVLContext(stripped, startPos)
			if !benign {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextCac:
			if hasLeetInSpan(digitStrippedMask, startPos, startPos) && !(acc.checkAccented && acc.hasDiacriticsAt(startPos)) {
				return true
			}
			profane, cLo, cHi := isProfaneCacContextView(acc, stripped, startPos, leetMask)
			if profane {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextChich:
			if hasLeetInSpan(digitStrippedMask, startPos, startPos) && !(acc.checkAccented && acc.hasDiacriticsAt(startPos)) {
				return true
			}
			profane, cLo, cHi := isProfaneChichContextView(acc, stripped, startPos, leetMask)
			if profane {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextChit:
			profane, cLo, cHi := isProfaneChitContextView(acc, stripped, startPos)
			if profane {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextDai:
			profane, cLo, cHi := isProfaneDaiContextView(acc, stripped, startPos)
			if profane {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextLon:
			profane, cLo, cHi := isProfaneLonContextView(acc, stripped, startPos, leetMask)
			if profane {
				found = true
				return false
			}
			lo, hi = cLo, cHi
		case profContextBacKy:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignUnaccentedBacKyView(acc, stripped, startPos, endPos, leetMask)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextNamKy:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignUnaccentedNamKyView(acc, stripped, startPos, endPos, leetMask)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextTrungKy:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignTrungKyView(acc, stripped, startPos, endPos, leetMask)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextBaQue:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignBaQueContext(stripped, startPos, endPos)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextDogInsult:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				insult, cLo, cHi := isDirectedDogInsult(acc, stripped, startPos, endPos)
				if insult {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextNgu:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				profane, cLo, cHi := isProfaneNguContext(acc, stripped, startPos)
				if profane {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextTinhDuc:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignTinhDucContext(acc, stripped, startPos, endPos)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		case profContextChoiTarget:
			if matchesProfanityGuardView(acc, startPos, endPos, int(p.Subkind)) {
				benign, cLo, cHi := isBenignChoiTargetContext(acc, stripped, startPos, endPos)
				if !benign {
					found = true
					return false
				}
				lo, hi = cLo, cHi
			}
		}
		if !hasRejectedCtx {
			hasRejectedCtx = true
			ctxLo = lo
			ctxHi = hi
		} else {
			if lo < ctxLo {
				ctxLo = lo
			}
			if hi > ctxHi {
				ctxHi = hi
			}
		}
		return true
	}
	if len(hashes) == len(stripped) {
		if len(keys) == len(stripped) {
			profanityAutomaton.ScanHashedKeys(stripped, hashes, keys, visitMatch)
		} else {
			profanityAutomaton.ScanHashed(stripped, hashes, visitMatch)
		}
	} else {
		profanityAutomaton.Scan(stripped, visitMatch)
	}
	return found, hasRejectedCtx, ctxLo, ctxHi
}

func matchesProfanityTokensViewWithFlags(acc accentedView, stripped []string, hashes []uint32, leetMask, digitStrippedMask []bool) bool {
	found, _, _, _ := matchesProfanityTokensViewTracked(acc, stripped, hashes, nil, leetMask, digitStrippedMask)
	return found
}

func trimAccentedTrailingRepeat(ws *scanWorkspace, accTok string, last byte) (string, bool) {
	end := len(accTok)
	if end < 2 {
		return accTok, false
	}
	runCount := 0
	allSame := true
	var lastRune rune
	var accentedRune rune
	accentedHasTone := false
	pos := end
	for pos > 0 {
		r, size := utf8.DecodeLastRuneInString(accTok[:pos])
		if StripVietnameseRune(r) != rune(last) {
			break
		}
		if runCount == 0 {
			lastRune = r
		} else if r != lastRune {
			allSame = false
		}
		if r >= utf8.RuneSelf {
			_, tone, ok := lookupVietnameseVowelTone(r)
			hasTone := ok && tone != 0
			if accentedRune == 0 || hasTone || !accentedHasTone {
				accentedRune = r
				accentedHasTone = hasTone
			}
		}
		runCount++
		pos -= size
	}
	if pos == 0 {
		return accTok, false
	}
	if allSame {
		if runCount < 2 {
			return accTok, false
		}
		_, firstSize := utf8.DecodeRuneInString(accTok[pos:])
		return accTok[:pos+firstSize], true
	}
	if runCount < 3 {
		if runCount != 2 || lastRune < 'a' || lastRune > 'z' || accentedRune == 0 || isVietnameseHornU(accentedRune) {
			return accTok, false
		}
	}
	keep := accentedRune
	if keep == 0 {
		keep = lastRune
	}
	var stackBuf [64]byte
	buf := stackBuf[:0]
	if pos+utf8.UTFMax > len(stackBuf) {
		buf = make([]byte, 0, pos+utf8.UTFMax)
	}
	buf = append(buf, accTok[:pos]...)
	buf = utf8.AppendRune(buf, keep)
	return ws.appendArenaString(buf), true
}

func trimTrailingRepeatTokens(ws *scanWorkspace, accented, stripped []string, baseHashes []uint32, needAccented bool) ([]string, []string, []uint32, bool) {
	hasAcc := needAccented && len(accented) == len(stripped)
	hasHashes := len(baseHashes) == len(stripped)
	changed := false
	var outStr []string
	var outAcc []string
	var outHashes []uint32

	for idx, tok := range stripped {
		n := len(tok)
		if n < 3 {
			continue
		}
		last := tok[n-1]
		if last < 'a' || last > 'z' || tok[n-2] != last {
			continue
		}
		end := n - 1
		for end >= 2 && tok[end-1] == last && tok[end-2] == last {
			end--
		}
		if end < 2 {
			continue
		}
		trimmedStr := tok[:end]
		trimmedHash := hashAutomatonToken(trimmedStr)
		if !profanityAutomaton.HasTokenHashed(trimmedStr, trimmedHash) {
			continue
		}
		trimmedAcc := trimmedStr
		if hasAcc {
			accTok := accented[idx]
			if accTok != tok {
				var accOK bool
				trimmedAcc, accOK = trimAccentedTrailingRepeat(ws, accTok, last)
				if !accOK {
					continue
				}
			}
		}
		if !changed {
			changed = true
			ws.usedCold = true
			outStr = ws.allocArenaTokens(stripped)
			if hasHashes {
				outHashes = ws.allocArenaHashes(baseHashes)
			}
			if hasAcc {
				outAcc = ws.allocArenaTokens(accented)
			}
		}
		outStr[idx] = trimmedStr
		if hasHashes {
			outHashes[idx] = trimmedHash
		}
		if hasAcc {
			outAcc[idx] = trimmedAcc
		}
	}
	if !changed {
		return nil, nil, nil, false
	}
	return outAcc, outStr, outHashes, true
}

func matchesTrimmedProfanityViews(ws *scanWorkspace, normalizedRaw string, views *TokenViews) bool {
	hasVocabMatch := false
	for _, tok := range views.Stripped {
		n := len(tok)
		if n < 3 {
			continue
		}
		last := tok[n-1]
		if last < 'a' || last > 'z' || tok[n-2] != last {
			continue
		}
		end := n - 1
		for end >= 2 && tok[end-1] == last && tok[end-2] == last {
			end--
		}
		if end >= 2 && profanityAutomaton.HasToken(tok[:end]) {
			hasVocabMatch = true
			break
		}
	}
	if !hasVocabMatch {
		return false
	}
	materializeLazyAccented(ws, normalizedRaw, views)
	trimmedAcc, trimmedStr, trimmedHashes, ok := trimTrailingRepeatTokens(ws, views.Accented, views.Stripped, ws.strHashes, views.HasNonASCII)
	if !ok {
		return false
	}
	trimmedAccView := makeEagerAccentedViewWithContext(trimmedAcc, trimmedStr, normalizedRaw, ws.tokSpans, nil, views.HasNonASCII)
	return matchesProfanityTokensView(trimmedAccView, trimmedStr, trimmedHashes, nil)
}

const maxCensoredProfanityLen = 14

func buildCensoredProfanityBuckets() [26][maxCensoredProfanityLen + 1][]censoredProfanityTarget {
	targets := censoredProfanityTargets
	var buckets [26][maxCensoredProfanityLen + 1][]censoredProfanityTarget
	for _, target := range targets {
		w := target.word
		if len(w) < 3 || len(w) > maxCensoredProfanityLen || w[0] < 'a' || w[0] > 'z' {
			continue
		}
		first := w[0] - 'a'
		buckets[first][len(w)] = append(buckets[first][len(w)], target)
	}
	return buckets
}

func stripBalancedOuterStars(tok string) string {
	if len(tok) >= 2 && tok[0] == '*' && tok[len(tok)-1] == '*' {
		for len(tok) > 0 && tok[0] == '*' {
			tok = tok[1:]
		}
		for len(tok) > 0 && tok[len(tok)-1] == '*' {
			tok = tok[:len(tok)-1]
		}
	}
	return tok
}

func matchCensoredPhraseToken(tok, target string, hasWild bool) (int, bool) {
	if !hasWild {
		if tok == target {
			return len(target), true
		}
		return 0, false
	}
	if len(tok) == 0 || tok[0] != target[0] {
		return 0, false
	}
	if len(target) == 2 {
		if (len(tok) == 2 && tok[1] == '*') || (len(tok) == 3 && tok[1] == '*' && tok[2] == '*') {
			return 1, true
		}
		return 0, false
	}
	if len(target) == 3 && len(tok) == 3 && tok[1] == '*' && tok[2] == '*' {
		return 1, true
	}
	if tok[len(tok)-1] == '*' || tok[len(tok)-1] == '?' {
		return 0, false
	}
	var collapsedStack [32]byte
	if len(tok) > len(collapsedStack) {
		return 0, false
	}
	collapsed := collapsedStack[:0]
	revealed := 0
	prevStar := false
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch == '*' {
			if prevStar {
				continue
			}
			prevStar = true
		} else {
			prevStar = false
			if ch != '?' {
				revealed++
			}
		}
		collapsed = append(collapsed, ch)
	}
	if revealed < 2 || len(collapsed) > len(target) {
		return 0, false
	}
	if !matchWildcardMask(unsafeBytesToString(collapsed), target) {
		return 0, false
	}
	return revealed, true
}

func matchesCensoredProfanityPhrases(tokens []string) bool {
	if len(tokens) < 2 {
		return false
	}
	openStar := false
	for idx := 0; idx+1 < len(tokens); idx++ {
		rawLeft := tokens[idx]
		rawRight := tokens[idx+1]
		left := stripBalancedOuterStars(rawLeft)
		right := stripBalancedOuterStars(rawRight)
		leftStartedWithStar := len(left) > 0 && left[0] == '*'
		leftEndedWithStar := len(left) > 0 && left[len(left)-1] == '*'
		if leftStartedWithStar {
			openStar = true
		} else if leftEndedWithStar {
			openStar = false
		}
		for len(left) > 0 && left[0] == '*' {
			left = left[1:]
		}
		if (leftStartedWithStar || openStar) && len(right) > 0 && right[len(right)-1] == '*' {
			for len(right) > 0 && right[len(right)-1] == '*' {
				right = right[:len(right)-1]
			}
		}
		if left == "" || right == "" {
			continue
		}
		leftHasWild := strings.ContainsAny(left, "*?")
		rightHasWild := strings.ContainsAny(right, "*?")
		if !leftHasWild && !rightHasWild {
			continue
		}
		if left[0] < 128 {
			for _, phrase := range censoredProfanityPhraseBucketsLookup(left[0]) {
				leftRevealed, ok := matchCensoredPhraseToken(left, phrase.first, leftHasWild)
				if !ok {
					continue
				}
				rightRevealed, ok := matchCensoredPhraseToken(right, phrase.second, rightHasWild)
				if !ok {
					continue
				}
				totalRevealed := leftRevealed + rightRevealed
				if totalRevealed >= 3 && totalRevealed*2 >= phrase.totalChars {
					return true
				}
			}
		}
	}
	return false
}

func matchesCensoredProfanity(ws *scanWorkspace, raw string) bool {
	tokens, leadDFlags := tokenizeCensoredInto(ws, raw)
	return matchesCensoredProfanityTokens(tokens, leadDFlags)
}

func matchesCensoredProfanityTokens(tokens []string, leadDFlags []bool) bool {
	if len(tokens) == 0 {
		return false
	}

	anyWild := false
	var collapsedStack [64]byte
	for idx, tok := range tokens {
		if !strings.ContainsAny(tok, "*?") {
			continue
		}
		anyWild = true
		trimmed := tok
		if len(trimmed) >= 2 && trimmed[0] == '*' && trimmed[len(trimmed)-1] == '*' {
			for len(trimmed) > 0 && trimmed[0] == '*' {
				trimmed = trimmed[1:]
			}
			for len(trimmed) > 0 && trimmed[len(trimmed)-1] == '*' {
				trimmed = trimmed[:len(trimmed)-1]
			}
		} else {
			for len(trimmed) > 0 && trimmed[0] == '*' {
				trimmed = trimmed[1:]
			}
		}
		if len(trimmed) < 3 {
			continue
		}
		if trimmed[len(trimmed)-1] == '*' {
			withoutTrailing := trimmed
			for len(withoutTrailing) > 0 && withoutTrailing[len(withoutTrailing)-1] == '*' {
				withoutTrailing = withoutTrailing[:len(withoutTrailing)-1]
			}
			if len(withoutTrailing) >= 3 && strings.ContainsAny(withoutTrailing, "*?") {
				trimmed = withoutTrailing
			}
		}
		firstCh := trimmed[0]
		if firstCh < 'a' || firstCh > 'z' {
			continue
		}

		trailingWild := trimmed[len(trimmed)-1] == '*' || trimmed[len(trimmed)-1] == '?'
		trailingDoubleStar := len(trimmed) >= 2 && trimmed[len(trimmed)-1] == '*' && trimmed[len(trimmed)-2] == '*'
		if trailingDoubleStar {
			continue
		}

		collapsed := collapsedStack[:0]
		if len(trimmed) > len(collapsedStack) {
			collapsed = make([]byte, 0, len(trimmed))
		}
		revealed := 0
		starCount := 0
		hasWild := false
		prevStar := false
		for i := 0; i < len(trimmed); i++ {
			ch := trimmed[i]
			if ch == '*' {
				hasWild = true
				if prevStar {
					continue
				}
				prevStar = true
				starCount++
			} else {
				prevStar = false
				if ch == '?' {
					hasWild = true
				} else {
					revealed++
				}
			}
			collapsed = append(collapsed, ch)
		}
		if !hasWild || revealed < 2 || len(collapsed) > maxCensoredProfanityLen {
			continue
		}
		if trailingWild && revealed < 3 {
			continue
		}

		minLen := max(3, len(collapsed))
		maxLen := min(maxCensoredProfanityLen, len(collapsed)+starCount*2)
		maskStr := unsafeBytesToString(collapsed)
		hasLeadD := idx < len(leadDFlags) && leadDFlags[idx]
		firstBuckets := &censoredProfanityBucket[firstCh-'a']

		for targetLen := minLen; targetLen <= maxLen; targetLen++ {
			if trailingWild && (targetLen == 3 || revealed < targetLen-1) {
				continue
			}
			if revealed*2 < targetLen {
				continue
			}
			for _, target := range firstBuckets[targetLen] {
				if target.requireLeadD && !hasLeadD {
					continue
				}
				if matchWildcardMask(maskStr, target.word) {
					return true
				}
			}
		}
	}
	if anyWild && matchesCensoredProfanityPhrases(tokens) {
		return true
	}
	return false
}

func matchesSlashSlur(raw string) bool {
	idx := strings.Index(raw, "///")
	if idx < 0 {
		return false
	}
	for offset := idx; offset >= 0; {
		before := raw[:offset]
		if !strings.HasSuffix(before, ":") {
			trimmed := strings.TrimRight(before, " \t\r\n([{\"'")
			if len(trimmed) > 0 {
				if trimmed[len(trimmed)-1] == '3' {
					if len(trimmed) == 1 {
						return true
					}
					prevRune, _ := utf8.DecodeLastRuneInString(trimmed[:len(trimmed)-1])
					if !unicode.IsLetter(prevRune) && !unicode.IsDigit(prevRune) {
						return true
					}
				}
				wordStart := len(trimmed)
				for wordStart > 0 {
					r, size := utf8.DecodeLastRuneInString(trimmed[:wordStart])
					if !unicode.IsLetter(r) {
						break
					}
					wordStart -= size
				}
				if wordStart < len(trimmed) {
					switch stripProfanitySpecToken(trimmed[wordStart:]) {
					case "ba", "do", "thang", "bon", "lu", "dam", "tui", "con":
						return true
					}
				}
			}
		}
		next := strings.Index(raw[offset+3:], "///")
		if next < 0 {
			return false
		}
		offset += 3 + next
	}
	return false
}

func stripOuterASCIIDigits(tok string, stripLeading bool) (string, bool) {
	n := len(tok)
	if n < 2 {
		return tok, false
	}
	start := 0
	if stripLeading {
		for start < n && tok[start] >= '0' && tok[start] <= '9' {
			start++
		}
	}
	end := n
	for end > start && tok[end-1] >= '0' && tok[end-1] <= '9' {
		end--
	}
	if (start == 0 && end == n) || start == end {
		return tok, false
	}
	return tok[start:end], true
}

func isEligibleDigitAffixStem(ws *scanWorkspace, views *TokenViews, idx int, trimmed string) bool {
	if len(trimmed) >= 3 || trimmed == "ky" || trimmed == "ki" {
		return true
	}
	return len(trimmed) == 2 && views.HasNonASCII && idx < len(ws.tokSpans) && ws.tokSpans[idx]&tokSpanNonASCII != 0
}

func matchesDigitAffixPass(ws *scanWorkspace, normalizedRaw string, views *TokenViews, stripLeading bool) bool {
	needFlag := candFlagTrailingDigit
	if stripLeading {
		needFlag = candFlagLeadingDigit | candFlagTrailingDigit
	}
	useCandFlags := len(ws.candIdxs) > 0 && len(ws.candFlags) == len(ws.candIdxs)
	hasVocabHit := false
	if useCandFlags {
		for cPos, idx := range ws.candIdxs {
			if ws.candFlags[cPos]&needFlag == 0 {
				continue
			}
			tok := views.Stripped[idx]
			trimmed, ok := stripOuterASCIIDigits(tok, stripLeading)
			if !ok || !isEligibleDigitAffixStem(ws, views, idx, trimmed) {
				continue
			}
			if profanityAutomaton.HasToken(trimmed) {
				hasVocabHit = true
				break
			}
		}
	} else {
		for idx, tok := range views.Stripped {
			trimmed, ok := stripOuterASCIIDigits(tok, stripLeading)
			if !ok || !isEligibleDigitAffixStem(ws, views, idx, trimmed) {
				continue
			}
			if profanityAutomaton.HasToken(trimmed) {
				hasVocabHit = true
				break
			}
		}
	}
	if !hasVocabHit {
		return false
	}
	materializeLazyAccented(ws, normalizedRaw, views)
	ws.usedCold = true
	outStr := ws.allocArenaTokens(views.Stripped)
	outHashes := ws.allocArenaHashes(ws.strHashes)
	var outAcc []string
	if views.HasNonASCII {
		outAcc = ws.allocArenaTokens(views.Accented)
	}
	digitMask := ws.allocArenaLeetMask(len(views.Stripped), nil)
	changed := false
	applyToken := func(idx int) {
		tok := views.Stripped[idx]
		trimmed, ok := stripOuterASCIIDigits(tok, stripLeading)
		if !ok || !isEligibleDigitAffixStem(ws, views, idx, trimmed) {
			return
		}
		trimmedHash := hashAutomatonToken(trimmed)
		if !profanityAutomaton.HasTokenHashed(trimmed, trimmedHash) {
			return
		}
		outStr[idx] = trimmed
		outHashes[idx] = trimmedHash
		digitMask[idx] = true
		changed = true
		if views.HasNonASCII && idx < len(outAcc) {
			if trimmedAcc, accOK := stripOuterASCIIDigits(outAcc[idx], stripLeading); accOK {
				outAcc[idx] = trimmedAcc
			}
		}
	}
	if useCandFlags {
		for cPos, idx := range ws.candIdxs {
			if ws.candFlags[cPos]&needFlag == 0 {
				continue
			}
			applyToken(idx)
		}
	} else {
		for idx := range views.Stripped {
			applyToken(idx)
		}
	}
	if !changed {
		return false
	}
	accView := makeEagerAccentedViewWithContext(outAcc, outStr, normalizedRaw, ws.tokSpans, nil, views.HasNonASCII)
	return matchesProfanityTokensViewWithFlags(accView, outStr, outHashes, nil, digitMask)
}

func matchesDigitAffixProfanity(ws *scanWorkspace, normalizedRaw string, views *TokenViews) bool {
	if views.hasTrailingDigitAlnum && matchesDigitAffixPass(ws, normalizedRaw, views, false) {
		return true
	}
	if views.hasLeadingDigitAlnum && matchesDigitAffixPass(ws, normalizedRaw, views, true) {
		return true
	}
	return false
}

func matchesProfanityExtra(ws *scanWorkspace, normalizedRaw string, views *TokenViews) bool {
	if views.hasTripleSlash && matchesSlashSlur(normalizedRaw) {
		return true
	}
	if views.hasMixedAlnum && matchesDigitAffixProfanity(ws, normalizedRaw, views) {
		return true
	}
	lazyAcc := makeLazyAccentedView(ws, normalizedRaw, *views)
	if matchesCompoundSubstringProfanityWithMask(lazyAcc, views.Stripped, views.longTokMask, views.hasLongTokOverflow, false) {
		return true
	}
	if matchesSplitWordProfanity(ws, normalizedRaw, lazyAcc, views) {
		return true
	}
	if views.HasObfuscationSep && views.HasLeetCandidate {
		materializeLazyAccented(ws, normalizedRaw, views)
		ws.usedCold = true
		for _, oneMapping := range [...]rune{'i', 'l'} {
			decoded := decodeMixedLeetTokens(ws, views.Accented, views.Stripped, ws.strHashes, nil, oneMapping, views.HasNonASCII)
			if decoded.changed {
				acc := makeEagerAccentedViewWithContext(decoded.accented, decoded.stripped, normalizedRaw, ws.tokSpans, nil, views.HasNonASCII)
				if matchesProfanityTokensView(acc, decoded.stripped, decoded.hashes, decoded.leetMask) {
					return true
				}
			}
			if !decoded.hasOneInMixed {
				break
			}
		}
	}
	return false
}

func ContainsProfanity(raw string) bool {
	if raw == "" {
		return false
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	return containsProfanityWithWorkspace(ws, raw)
}

func containsProfanityWithWorkspace(ws *scanWorkspace, raw string) bool {
	if raw == "" {
		return false
	}
	if ws.usedCold && len(ws.deobfTokArena) > 0 {
		if len(ws.deobfTokArena) > ws.dirtyDeobfToks {
			ws.dirtyDeobfToks = len(ws.deobfTokArena)
		}
		ws.deobfByteArena = ws.deobfByteArena[:0]
		ws.deobfTokArena = ws.deobfTokArena[:0]
		ws.deobfHashArena = ws.deobfHashArena[:0]
		ws.deobfCommaArena = ws.deobfCommaArena[:0]
		ws.deobfLeetArena = ws.deobfLeetArena[:0]
	}

	views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, raw, false, false)
	if len(views.Stripped) == 0 {
		return false
	}

	lazyAcc := makeLazyAccentedView(ws, normalizedRaw, views)
	foundPrimary, hasRejectedCtx, ctxLo, ctxHi := matchesProfanityTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, nil, nil)
	if foundPrimary {
		return true
	}
	if matchesProfanityExtra(ws, normalizedRaw, &views) {
		return true
	}
	if views.HasCensorMask && matchesCensoredProfanity(ws, normalizedRaw) {
		return true
	}
	if views.hasTrailingRepeat {
		if matchesTrimmedProfanityViews(ws, normalizedRaw, &views) {
			return true
		}
	}

	ctxOverlap := hasRejectedCtx && hasCandOverlapInRange(ws.candIdxs, ctxLo, ctxHi)
	if hasDeobfuscationSignal(views) && !canPruneDeobfuscation(ws, views, profanityAutomaton, ctxOverlap, true) {
		found := false
		visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, true, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedViewWithContext(cand.accented, cand.stripped, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
			if matchesProfanityTokensView(candAcc, cand.stripped, cand.hashes, cand.leetMask) ||
				matchesCompoundSubstringProfanity(candAcc, cand.stripped, true) {
				found = true
				return false
			}
			if trimmedAcc, trimmedStr, trimmedHashes, ok := trimTrailingRepeatTokens(ws, cand.accented, cand.stripped, cand.hashes, hasAccented); ok {
				trimmedAccView := makeEagerAccentedViewWithContext(trimmedAcc, trimmedStr, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
				if matchesProfanityTokensView(trimmedAccView, trimmedStr, trimmedHashes, cand.leetMask) ||
					matchesCompoundSubstringProfanity(trimmedAccView, trimmedStr, true) {
					found = true
					return false
				}
			}
			return true
		})
		if found {
			return true
		}
	}

	return false
}

const (
	compoundTermASCII       uint8  = 1 << 0
	compoundTermStrippedAcc uint8  = 1 << 1
	compoundTermDeobf       uint8  = 1 << 2
	compoundTermMask        uint32 = 7
	compoundTermShift              = 3
)

type mergedCompoundDFA struct {
	byteToSym [256]uint8
	next      []uint32
}

func buildMergedCompoundDFA(asciiPats, strippedAccPats, deobfPats []string) *mergedCompoundDFA {
	var byteToSym [256]uint8
	symCount := 0
	collectSyms := func(pats []string) {
		for _, pat := range pats {
			for i := 0; i < len(pat); i++ {
				b := pat[i]
				if byteToSym[b] == 0 {
					symCount++
					byteToSym[b] = uint8(symCount)
				}
			}
		}
	}
	collectSyms(asciiPats)
	collectSyms(strippedAccPats)
	collectSyms(deobfPats)

	stride := symCount + 1
	rawNext := make([]uint32, stride, 512*stride)
	term := make([]uint8, 1, 512)

	insertPats := func(pats []string, flag uint8) {
		for _, pat := range pats {
			if pat == "" {
				continue
			}
			state := uint32(0)
			for i := 0; i < len(pat); i++ {
				sym := int(byteToSym[pat[i]])
				child := rawNext[int(state)*stride+sym]
				if child == 0 {
					child = uint32(len(term))
					term = append(term, 0)
					rawNext = append(rawNext, make([]uint32, stride)...)
					rawNext[int(state)*stride+sym] = child
				}
				state = child
			}
			term[state] |= flag
		}
	}
	insertPats(asciiPats, compoundTermASCII)
	insertPats(strippedAccPats, compoundTermStrippedAcc)
	insertPats(deobfPats, compoundTermDeobf)

	fail := make([]uint32, len(term))
	queue := make([]uint32, 0, len(term))
	for sym := 1; sym < stride; sym++ {
		if child := rawNext[sym]; child != 0 {
			queue = append(queue, child)
		}
	}
	for head := 0; head < len(queue); head++ {
		curr := queue[head]
		f := fail[curr]
		term[curr] |= term[f]
		currOff := int(curr) * stride
		failOff := int(f) * stride
		for sym := 1; sym < stride; sym++ {
			child := rawNext[currOff+sym]
			if child != 0 {
				fail[child] = rawNext[failOff+sym]
				queue = append(queue, child)
			} else {
				rawNext[currOff+sym] = rawNext[failOff+sym]
			}
		}
	}

	uStride := uint32(stride)
	packed := make([]uint32, len(rawNext))
	for i, child := range rawNext {
		packed[i] = ((child * uStride) << compoundTermShift) | uint32(term[child])
	}
	return &mergedCompoundDFA{
		byteToSym: byteToSym,
		next:      packed,
	}
}

func (ac *mergedCompoundDFA) scanFlags(s string) uint8 {
	if ac == nil || len(s) == 0 {
		return 0
	}
	stateOff := uint32(0)
	var found uint8
	next := ac.next
	byteToSym := &ac.byteToSym
	for i := 0; i < len(s); i++ {
		sym := uint32(byteToSym[s[i]])
		entry := next[stateOff+sym]
		found |= uint8(entry)
		stateOff = entry >> compoundTermShift
	}
	return found & uint8(compoundTermMask)
}

type compoundSubstringAC struct {
	byteToSym [256]uint8
	next      []uint32
}

func buildCompoundSubstringAC(patterns []string) *compoundSubstringAC {
	var byteToSym [256]uint8
	symCount := 0
	for _, pat := range patterns {
		for i := 0; i < len(pat); i++ {
			b := pat[i]
			if byteToSym[b] == 0 {
				symCount++
				byteToSym[b] = uint8(symCount)
			}
		}
	}
	stride := symCount + 1
	rawNext := make([]uint32, stride, 512*stride)
	terminal := make([]bool, 1, 512)

	for _, pat := range patterns {
		if pat == "" {
			continue
		}
		state := uint32(0)
		for i := 0; i < len(pat); i++ {
			sym := int(byteToSym[pat[i]])
			child := rawNext[int(state)*stride+sym]
			if child == 0 {
				if len(terminal) >= math.MaxUint16 {
					panic("safety: compound substring automaton exceeds uint16 limit")
				}
				child = uint32(len(terminal))
				terminal = append(terminal, false)
				rawNext = append(rawNext, make([]uint32, stride)...)
				rawNext[int(state)*stride+sym] = child
			}
			state = child
		}
		terminal[state] = true
	}

	fail := make([]uint32, len(terminal))
	queue := make([]uint32, 0, len(terminal))
	for sym := 1; sym < stride; sym++ {
		if child := rawNext[sym]; child != 0 {
			queue = append(queue, child)
		}
	}
	for head := 0; head < len(queue); head++ {
		curr := queue[head]
		f := fail[curr]
		if terminal[f] {
			terminal[curr] = true
		}
		currOff := int(curr) * stride
		failOff := int(f) * stride
		for sym := 1; sym < stride; sym++ {
			child := rawNext[currOff+sym]
			if child != 0 {
				fail[child] = rawNext[failOff+sym]
				queue = append(queue, child)
			} else {
				rawNext[currOff+sym] = rawNext[failOff+sym]
			}
		}
	}

	uStride := uint32(stride)
	packed := make([]uint32, len(rawNext))
	for i, child := range rawNext {
		var t uint32
		if terminal[child] {
			t = 1
		}
		packed[i] = ((child * uStride) << 1) | t
	}

	return &compoundSubstringAC{
		byteToSym: byteToSym,
		next:      packed,
	}
}

func (ac *compoundSubstringAC) containsMatch(s string) bool {
	if ac == nil || len(s) == 0 {
		return false
	}
	stateOff := uint32(0)
	next := ac.next
	byteToSym := &ac.byteToSym
	for i := 0; i < len(s); i++ {
		sym := uint32(byteToSym[s[i]])
		entry := next[stateOff+sym]
		if entry&1 != 0 {
			return true
		}
		stateOff = entry >> 1
	}
	return false
}

func matchesDeobfCompoundExceptions(tok string) bool {
	if (strings.Contains(tok, "backy") || strings.Contains(tok, "bucky")) && !strings.Contains(tok, "backyard") {
		return true
	}
	if strings.Contains(tok, "namky") {
		return true
	}
	if strings.Contains(tok, "pussy") && !strings.Contains(tok, "pussycat") && !strings.Contains(tok, "pussywillow") {
		return true
	}
	return false
}

func censoredProfanityPhraseBucketsLookup(firstByte byte) []censoredProfanityPhrase {
	if firstByte >= 128 {
		return nil
	}
	return censoredProfanityPhraseTable[firstByte]
}

func checkCompoundTokenMatch(acc accentedView, idx int, tok string, fromDeobf bool, tokBuf *[128]byte) bool {
	checkAcc := acc.checkAccented && acc.hasDiacriticsAt(idx)
	if len(tok) < 6 && !checkAcc {
		return false
	}
	flags := mergedCompoundAC.scanFlags(tok)
	if flags == 0 {
		return false
	}
	if checkAcc && flags&compoundTermStrippedAcc != 0 {
		accTok := acc.tokenAt(idx, tokBuf)
		if len(accTok) >= 5 && accentedCompoundAC.containsMatch(accTok) {
			return true
		}
	}
	if len(tok) >= 6 {
		if flags&compoundTermASCII != 0 {
			return true
		}
		if fromDeobf && flags&compoundTermDeobf != 0 && matchesDeobfCompoundExceptions(tok) {
			return true
		}
	}
	return false
}

func matchesCompoundSubstringProfanityWithMask(acc accentedView, stripped []string, longTokMask uint64, hasLongTokOverflow, fromDeobf bool) bool {
	if !hasLongTokOverflow {
		if longTokMask == 0 {
			return false
		}
		var tokBuf [128]byte
		for mask := longTokMask; mask != 0; mask &= mask - 1 {
			idx := bits.TrailingZeros64(mask)
			if checkCompoundTokenMatch(acc, idx, stripped[idx], fromDeobf, &tokBuf) {
				return true
			}
		}
		return false
	}
	return matchesCompoundSubstringProfanity(acc, stripped, fromDeobf)
}

func matchesCompoundSubstringProfanity(acc accentedView, stripped []string, fromDeobf bool) bool {
	var tokBuf [128]byte
	for idx, tok := range stripped {
		if len(tok) < 5 {
			continue
		}
		if checkCompoundTokenMatch(acc, idx, tok, fromDeobf, &tokBuf) {
			return true
		}
	}
	return false
}

func isQuizOptionByte(ch byte) bool {
	return ch >= 'a' && ch <= 'd'
}

func isSingleSplitAccentedProfanity(accTok string) bool {
	switch accTok {
	case "lồn", "cặc", "cặt", "cằc", "cặk", "cặz",
		"địt", "địk", "địc", "đỵt", "đỵk", "đỵc",
		"đéo", "đếch", "đệch", "đụ", "đĩ", "đỹ", "đỉ",
		"buồi", "bòi", "cứt", "kứt", "chịch", "điếm",
		"nồn", "nòl", "lồl", "lồz", "lỗn", "phắc":
		return true
	default:
		return false
	}
}

func isSingleSplitASCIIProfanity(tok string) bool {
	switch tok {
	case "fuck", "fucks", "fucking", "fuckin", "fucker", "fuckers", "fucked",
		"fuckoff", "fuckyou", "fuckface", "fuckhead", "dumbfuck",
		"motherfucker", "motherfuckers", "motherfucking",
		"shit", "shits", "shitty", "shithead", "bullshit",
		"bitch", "bitches", "bitching", "biotch", "biatch", "beyotch",
		"cunt", "cunts", "dick", "dicks", "dickhead", "cock", "cocks", "cocksucker",
		"pussy", "pussies", "slut", "sluts", "whore", "whores", "bastard",
		"nigger", "nigga", "faggot", "faggots", "retard", "retarded",
		"asshole", "dumbass", "jackass", "blowjob", "handjob", "hentai", "pornhub",
		"vcl", "vkl", "dcm", "dkm", "dmm", "cmm", "clm", "kys", "stfu", "gtfo", "wtf", "omfg",
		"loz", "lozl", "noz", "nol", "cak", "kac", "kec", "cec",
		"djt", "dyt", "fck", "fuk", "fvck", "phuck", "buol", "buoz", "buoj":
		return true
	default:
		return false
	}
}

func hasOnlyWhitespaceGap(raw string, spans []uint64, pos int) bool {
	if raw == "" || pos+1 >= len(spans) {
		return true
	}
	gapStart := tokenSpanEnd(spans[pos])
	gapEnd := tokenSpanStart(spans[pos+1])
	if gapEnd < gapStart || gapEnd > len(raw) {
		return false
	}
	if gapEnd == gapStart+1 && raw[gapStart] == ' ' {
		return true
	}
	for _, r := range raw[gapStart:gapEnd] {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || isIgnoredInvisibleRune(r) {
			continue
		}
		return false
	}
	return true
}

func hasTrailingPauseAfterSpan(raw string, spans []uint64, pos int, commaBreaks []int) bool {
	for _, cb := range commaBreaks {
		if cb == pos+1 {
			return true
		}
	}
	return !hasOnlyWhitespaceGap(raw, spans, pos)
}

func buildJoinedAccentedStack(lazyAcc accentedView, start, end int, accStack *[64]byte) (string, bool) {
	var tokBuf [128]byte
	accJoin := accStack[:0]
	for t := start; t <= end; t++ {
		nextAcc := lazyAcc.tokenAt(t, &tokBuf)
		if len(accJoin)+len(nextAcc) > len(accStack) {
			return "", false
		}
		accJoin = append(accJoin, nextAcc...)
	}
	return unsafeBytesToString(accJoin), true
}

func matchesSplitWordMultiCharOnly(ws *scanWorkspace, normalizedRaw string, lazyAcc accentedView, views *TokenViews) bool {
	stripped := views.Stripped
	commaBreaks := views.CommaBreaks
	n := len(stripped)
	const maxSplitJoinLen = 13

	var strStack [16]byte
	strHashes := ws.strHashes
	strKeys := ws.strKeys
	haveKeys := len(strKeys) == n && len(strHashes) == n
	checkByteStats := views.hasNonLowerInStripped

	commaCursor := 0
	for i := 0; i+1 < n; i++ {
		for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] <= i {
			commaCursor++
		}
		firstTok := stripped[i]
		if len(firstTok) >= maxSplitJoinLen {
			continue
		}
		var firstHash uint32
		var firstKey uint64
		if haveKeys {
			firstHash = strHashes[i]
			firstKey = strKeys[i]
		} else {
			firstHash, firstKey = hashAndKeyToken(firstTok)
		}
		if splitSinglePrefixSet.lookup(firstTok, firstHash, firstKey) == 0 {
			continue
		}
		if checkByteStats && !isAllASCIILower(firstTok) {
			continue
		}
		maxK := min(4, n-i)
		strJoin := append(strStack[:0], firstTok...)
		anyAccented := lazyAcc.checkAccented && lazyAcc.hasDiacriticsAt(i)
		var key64Acc uint64
		keyValid := haveKeys && len(firstTok) <= 8
		if keyValid {
			key64Acc = firstKey
		}

		for end := i + 1; end < i+maxK; end++ {
			for cb := commaCursor; cb < len(commaBreaks) && commaBreaks[cb] <= end; cb++ {
				if commaBreaks[cb] == end {
					maxK = end - i
				}
			}
			if end-i >= maxK || !hasOnlyWhitespaceGap(normalizedRaw, ws.tokSpans, end-1) {
				break
			}
			nextTok := stripped[end]
			prevLen := len(strJoin)
			if prevLen+len(nextTok) > maxSplitJoinLen {
				break
			}
			if checkByteStats && !isAllASCIILower(nextTok) {
				break
			}
			strJoin = append(strJoin, nextTok...)
			if lazyAcc.checkAccented && !anyAccented && lazyAcc.hasDiacriticsAt(end) {
				anyAccented = true
			}
			if keyValid && len(strJoin) <= 8 {
				key64Acc |= strKeys[end] << (uint(prevLen) * 8)
			} else {
				keyValid = false
			}

			k := end - i + 1
			if k == 2 && nextTok == "ck" && (firstTok == "di" || firstTok == "co") {
				continue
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
			targetFlags := splitSingleTargetSet.lookup(joinedStr, joinedHash, joinedKey)
			if targetFlags == 0 {
				if end+1 < i+maxK && splitSinglePrefixSet.lookup(joinedStr, joinedHash, joinedKey) == 0 {
					break
				}
				continue
			}
			if targetFlags&splitTargetASCII != 0 && !(k == 2 && (joinedStr == "dick" || joinedStr == "cock") && nextTok == "ck") {
				return true
			}
			if anyAccented && targetFlags&splitTargetAccented != 0 {
				var accStack [64]byte
				joinedAcc, okAcc := buildJoinedAccentedStack(lazyAcc, i, end, &accStack)
				if !okAcc {
					break
				}
				if isSingleSplitAccentedProfanity(joinedAcc) {
					return true
				}
			}
		}
	}
	return false
}

func isAllASCIILower(tok string) bool {
	for i := 0; i < len(tok); i++ {
		if tok[i] < 'a' || tok[i] > 'z' {
			return false
		}
	}
	return true
}

func matchesSplitWordProfanity(ws *scanWorkspace, normalizedRaw string, lazyAcc accentedView, views *TokenViews) bool {
	n := len(views.Stripped)
	if n < 2 {
		if n == 0 || !views.hasSpacedSym {
			return false
		}
		return matchesSpacedSymbolRunProfanity(normalizedRaw)
	}
	if views.hasSpacedSym && matchesSpacedSymbolRunProfanity(normalizedRaw) {
		return true
	}
	if !views.hasSingleCharTok {
		return matchesSplitWordMultiCharOnly(ws, normalizedRaw, lazyAcc, views)
	}
	return matchesSplitWordWithSingleChar(ws, normalizedRaw, lazyAcc, views)
}

func matchesSplitWordWithSingleChar(ws *scanWorkspace, normalizedRaw string, lazyAcc accentedView, views *TokenViews) bool {
	stripped := views.Stripped
	commaBreaks := views.CommaBreaks
	n := len(stripped)

	const maxSplitJoinLen = 13

	var strStack [16]byte
	var accStack [64]byte
	var tokBuf [128]byte
	var winStr [6]string
	var winAcc [6]string
	var winLeet [6]bool
	var winClauseBreaks [2]int

	strHashes := ws.strHashes
	strKeys := ws.strKeys
	haveKeys := len(strKeys) == n && len(strHashes) == n
	checkByteStats := views.hasNonLowerInStripped

	tokenCharStats := func(tok string) (int, bool, bool) {
		if !checkByteStats {
			return len(tok), false, true
		}
		letters := 0
		leet := false
		for p := 0; p < len(tok); p++ {
			ch := tok[p]
			if ch >= 'a' && ch <= 'z' {
				letters++
			} else if isLeetDigit(rune(ch)) {
				leet = true
			}
		}
		return letters, leet, letters == len(tok)
	}

	buildJoinedAccented := func(start, end int) (string, bool) {
		accJoin := accStack[:0]
		for t := start; t <= end; t++ {
			nextAcc := lazyAcc.tokenAt(t, &tokBuf)
			if len(accJoin)+len(nextAcc) > len(accStack) {
				return "", false
			}
			accJoin = append(accJoin, nextAcc...)
		}
		return unsafeBytesToString(accJoin), true
	}

	commaCursor := 0
	for i := 0; i+1 < n; i++ {
		for commaCursor < len(commaBreaks) && commaBreaks[commaCursor] <= i {
			commaCursor++
		}
		firstTok := stripped[i]
		if len(firstTok) >= maxSplitJoinLen {
			continue
		}
		maxK := min(4, n-i)
		hasOneCharAhead := len(firstTok) == 1 ||
			len(stripped[i+1]) == 1 ||
			(maxK >= 3 && len(stripped[i+2]) == 1) ||
			(maxK >= 4 && len(stripped[i+3]) == 1)
		if !hasOneCharAhead {
			var firstHash uint32
			var firstKey uint64
			if haveKeys {
				firstHash = strHashes[i]
				firstKey = strKeys[i]
			} else {
				firstHash, firstKey = hashAndKeyToken(firstTok)
			}
			if splitSinglePrefixSet.lookup(firstTok, firstHash, firstKey) == 0 {
				continue
			}
		}
		strJoin := strStack[:0]
		strJoin = append(strJoin, firstTok...)
		allLenOne := len(firstTok) == 1
		hasOneCharPiece := allLenOne
		anyAccented := lazyAcc.checkAccented && lazyAcc.hasDiacriticsAt(i)
		letterCount, hasLeetDigit, allLetters := tokenCharStats(firstTok)
		var key64Acc uint64
		keyValid := haveKeys && len(firstTok) <= 8
		if keyValid {
			key64Acc = strKeys[i]
		}

		for end := i + 1; end < i+maxK; end++ {
			for cb := commaCursor; cb < len(commaBreaks) && commaBreaks[cb] <= end; cb++ {
				if commaBreaks[cb] == end {
					maxK = end - i
				}
			}
			if end-i >= maxK || !hasOnlyWhitespaceGap(normalizedRaw, ws.tokSpans, end-1) {
				break
			}
			nextTok := stripped[end]
			prevLen := len(strJoin)
			if prevLen+len(nextTok) > maxSplitJoinLen {
				break
			}
			strJoin = append(strJoin, nextTok...)
			if len(nextTok) != 1 {
				allLenOne = false
			} else {
				hasOneCharPiece = true
			}
			if lazyAcc.checkAccented && !anyAccented && lazyAcc.hasDiacriticsAt(end) {
				anyAccented = true
			}
			nLetters, nLeet, nAllLetters := tokenCharStats(nextTok)
			letterCount += nLetters
			if nLeet {
				hasLeetDigit = true
			}
			if !nAllLetters {
				allLetters = false
			}
			if keyValid && len(strJoin) <= 8 {
				key64Acc |= strKeys[end] << (uint(prevLen) * 8)
			} else {
				keyValid = false
			}

			k := end - i + 1
			if k == 2 && nextTok == "ck" && (firstTok == "di" || firstTok == "co") {
				continue
			}
			if allLenOne && k == 2 && !anyAccented {
				continue
			}

			joinedStr := unsafeBytesToString(strJoin)

			if allLenOne && k == 3 && hasLeetDigit && letterCount >= 2 {
				joinedAcc := joinedStr
				if lazyAcc.checkAccented && anyAccented {
					if builtAcc, okAcc := buildJoinedAccented(i, end); okAcc {
						joinedAcc = builtAcc
					} else {
						break
					}
				}
				var leetStack [32]byte
				var accDecStack [128]byte
				for _, oneMap := range [...]rune{'i', 'l'} {
					dec, ok, _ := decodeMixedLeetBytes(joinedStr, oneMap, leetStack[:0])
					if ok {
						decStr := unsafeBytesToString(dec)
						decAcc := decStr
						if anyAccented {
							decAccBuf, accOK, _ := decodeMixedLeetBytes(joinedAcc, oneMap, accDecStack[:0])
							if accOK {
								decAcc = unsafeBytesToString(decAccBuf)
							}
						}
						winStr[0] = decStr
						winAcc[0] = decAcc
						winLeet[0] = true
						winView := makeEagerAccentedView(winAcc[:1], winStr[:1], true)
						if matchesProfanityTokensView(winView, winStr[:1], nil, winLeet[:1]) {
							return true
						}
					}
				}
			}

			if hasLeetDigit || !allLetters {
				continue
			}

			var joinedHash uint32
			var joinedKey uint64
			if keyValid && len(strJoin) <= 8 {
				joinedKey = key64Acc
				joinedHash = hashWord64(joinedKey, len(strJoin))
			} else {
				joinedHash, joinedKey = hashAndKeyToken(joinedStr)
			}

			if !hasOneCharPiece {
				targetFlags := splitSingleTargetSet.lookup(joinedStr, joinedHash, joinedKey)
				if targetFlags == 0 {
					if !hasOneCharAhead && end+1 < i+maxK && splitSinglePrefixSet.lookup(joinedStr, joinedHash, joinedKey) == 0 {
						break
					}
					continue
				}
				if targetFlags&splitTargetASCII != 0 && !(k == 2 && (joinedStr == "dick" || joinedStr == "cock") && nextTok == "ck") {
					return true
				}
				if anyAccented && targetFlags&splitTargetAccented != 0 {
					joinedAcc, okAcc := buildJoinedAccented(i, end)
					if !okAcc {
						break
					}
					if isSingleSplitAccentedProfanity(joinedAcc) {
						return true
					}
				}
				continue
			}

			if !profanityAutomaton.HasTokenHashedKey(joinedStr, joinedHash, joinedKey) {
				continue
			}

			if allLenOne && k == 3 && !anyAccented && joinedStr == "cac" {
				if (i > 0 && len(stripped[i-1]) == 1 && isQuizOptionByte(stripped[i-1][0])) ||
					(end+1 < n && len(stripped[end+1]) == 1 && isQuizOptionByte(stripped[end+1][0])) {
					continue
				}
			}

			joinedAcc := joinedStr
			if lazyAcc.checkAccented && anyAccented {
				var okAcc bool
				joinedAcc, okAcc = buildJoinedAccented(i, end)
				if !okAcc {
					break
				}
			}

			if anyAccented && isSingleSplitAccentedProfanity(joinedAcc) {
				return true
			}
			if !(k == 2 && (joinedStr == "dick" || joinedStr == "cock") && nextTok == "ck") &&
				isSingleSplitASCIIProfanity(joinedStr) {
				return true
			}

			if allLenOne || len(joinedStr) <= 4 || joinedStr == "trung" || joinedStr == "thang" {
				var prev2Buf, prev1Buf, next1Buf, next2Buf [128]byte
				winLen := 0
				joinedPos := 0
				clauseCount := 0
				if i >= 2 && hasOnlyWhitespaceGap(normalizedRaw, ws.tokSpans, i-1) && hasOnlyWhitespaceGap(normalizedRaw, ws.tokSpans, i-2) {
					winStr[winLen] = stripped[i-2]
					winAcc[winLen] = lazyAcc.tokenAt(i-2, &prev2Buf)
					winLen++
				}
				if i >= 1 && hasOnlyWhitespaceGap(normalizedRaw, ws.tokSpans, i-1) {
					winStr[winLen] = stripped[i-1]
					winAcc[winLen] = lazyAcc.tokenAt(i-1, &prev1Buf)
					winLen++
				}
				joinedPos = winLen
				winStr[winLen] = joinedStr
				winAcc[winLen] = joinedAcc
				winLen++
				if end+1 < n {
					if hasTrailingPauseAfterSpan(normalizedRaw, ws.tokSpans, end, commaBreaks) {
						winClauseBreaks[0] = joinedPos + 1
						clauseCount = 1
					} else {
						winStr[winLen] = stripped[end+1]
						winAcc[winLen] = lazyAcc.tokenAt(end+1, &next1Buf)
						winLen++
						if end+2 < n && hasOnlyWhitespaceGap(normalizedRaw, ws.tokSpans, end+1) {
							winStr[winLen] = stripped[end+2]
							winAcc[winLen] = lazyAcc.tokenAt(end+2, &next2Buf)
							winLen++
						}
					}
				}
				winView := accentedView{
					tokens:        winAcc[:winLen],
					stripped:      winStr[:winLen],
					clauseBreaks:  winClauseBreaks[:clauseCount],
					checkAccented: lazyAcc.checkAccented,
				}
				if matchesProfanityTokensViewOverlapping(winView, winStr[:winLen], nil, nil, joinedPos) {
					return true
				}
			}
		}
	}
	return false
}

func isSpacedSymByte(b byte) bool {
	return b == '*' || b == '?' || b == '@' || b == '$' || b == '!'
}

func hasInteriorSpacedSym(cand string) bool {
	left := 0
	for left < len(cand) && isSpacedSymByte(cand[left]) {
		left++
	}
	right := len(cand)
	for right > left && isSpacedSymByte(cand[right-1]) {
		right--
	}
	for i := left; i < right; i++ {
		if isSpacedSymByte(cand[i]) {
			return true
		}
	}
	return false
}

func matchesSpacedSymbolRunProfanity(raw string) bool {
	if !strings.ContainsAny(raw, "*?@$!") {
		return false
	}
	var run [8]string
	var runLetters [8]uint8
	var runSyms [8]uint8
	var runSingleLetter [8]bool
	runLen := 0
	inTok := false
	tokStart := 0
	for i := 0; i <= len(raw); i++ {
		isSpace := i == len(raw) || raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\n' || raw[i] == '\r'
		if !isSpace {
			if !inTok {
				inTok = true
				tokStart = i
			}
			continue
		}
		if !inTok {
			continue
		}
		inTok = false
		f := raw[tokStart:i]
		rc := 0
		var fSyms, fLetters uint8
		for _, r := range f {
			rc++
			if rc > 2 {
				break
			}
			switch r {
			case '*', '?', '@', '$', '!':
				fSyms++
			default:
				if unicode.IsLetter(r) {
					fLetters++
				}
			}
		}
		if rc > 2 {
			runLen = 0
			continue
		}
		if runLen == len(run) {
			copy(run[:len(run)-1], run[1:])
			copy(runLetters[:len(run)-1], runLetters[1:])
			copy(runSyms[:len(run)-1], runSyms[1:])
			copy(runSingleLetter[:len(run)-1], runSingleLetter[1:])
			runLen--
		}
		run[runLen] = f
		runLetters[runLen] = fLetters
		runSyms[runLen] = fSyms
		runSingleLetter[runLen] = rc == 1 && fLetters == 1
		runLen++
		if runLen < 3 {
			continue
		}
		var glued [48]byte
		totalBytes := 0
		symCount := 0
		letterCount := 0
		hasSingleLetter := false
		for start := runLen - 1; start >= 0; start-- {
			totalBytes += len(run[start])
			if totalBytes > len(glued) {
				break
			}
			symCount += int(runSyms[start])
			letterCount += int(runLetters[start])
			if runSingleLetter[start] {
				hasSingleLetter = true
			}
			if runLen-start < 3 || symCount < 1 || letterCount < 2 {
				continue
			}
			buf := glued[:0]
			for k := start; k < runLen; k++ {
				buf = append(buf, run[k]...)
			}
			cand := unsafeBytesToString(buf)
			trailingPunctSyms := 0
			for t := len(cand) - 1; t >= 0 && (cand[t] == '?' || cand[t] == '!'); t-- {
				trailingPunctSyms++
			}
			if symCount <= trailingPunctSyms {
				continue
			}
			if !hasSingleLetter && !hasInteriorSpacedSym(cand) {
				continue
			}
			if cand != "c**" && cand != "f***" && ContainsProfanity(cand) {
				return true
			}
		}
	}
	return false
}
