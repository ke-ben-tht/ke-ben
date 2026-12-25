package safety

import (
	"strings"
	"unicode/utf8"
)

func stripVNBaseRuneByte(r rune) byte {
	if r < utf8.RuneSelf {
		return byte(r)
	}
	if r >= 0x00C0 && r <= 0x01B0 {
		if b := vnLatinStripped[r-0x00C0] & 0x7f; b != 0 {
			return b
		}
	}
	return byte(StripVietnameseRune(r))
}

func isASCIIVowel(ch byte) bool {
	return ch >= 'a' && ch <= 'z' && asciiVowelMask&(uint32(1)<<(ch-'a')) != 0
}

func isValidVietnameseInitial(r rune) bool {
	if r < 'a' || r > 'z' {
		return true
	}
	return invalidVNInitMask&(uint32(1)<<(r-'a')) == 0
}

func isTelexShapeKeyByte(ch byte) bool {
	return ch == 'w' || ch == 'a' || ch == 'e' || ch == 'o'
}

func isTrailingTelexToneTail(tail string, canTrailD bool) bool {
	switch len(tail) {
	case 0:
		return true
	case 1:
		return isTelexShapeKeyByte(tail[0]) || (canTrailD && tail[0] == 'd')
	case 2:
		if !canTrailD {
			return false
		}
		return (tail[0] == 'd' && isTelexShapeKeyByte(tail[1])) ||
			(tail[1] == 'd' && isTelexShapeKeyByte(tail[0]))
	default:
		return false
	}
}

func isTrailingTelexDTail(tail string, tone int) bool {
	switch len(tail) {
	case 0:
		return true
	case 1:
		return isTelexShapeKeyByte(tail[0]) || (tone == 0 && telexToneCode(tail[0]) != 0)
	case 2:
		if tone != 0 {
			return false
		}
		return (telexToneCode(tail[0]) != 0 && isTelexShapeKeyByte(tail[1])) ||
			(isTelexShapeKeyByte(tail[0]) && telexToneCode(tail[1]) != 0)
	default:
		return false
	}
}

func decodeMixedUTF8VietnameseInto(ws *scanWorkspace, accTok string, useVNI, needAccented bool) (string, string, bool) {
	if len(accTok) < 2 || len(accTok) > 20 {
		return "", "", false
	}
	var outRunes [12]rune
	outLen := 0
	leadD := false
	seenVowel := false
	tone := 0
	changed := false

	work := accTok
	if !useVNI && strings.HasPrefix(work, "dd") {
		leadD = true
		work = work[2:]
		changed = true
	}

	for idx, r := range work {
		if r == 'đ' {
			if idx != 0 || leadD {
				return "", "", false
			}
			leadD = true
			continue
		}
		if r >= utf8.RuneSelf {
			if baseVowel, existingTone, ok := lookupVietnameseVowelTone(r); ok {
				if existingTone != 0 {
					if tone != 0 {
						return "", "", false
					}
					tone = existingTone
				}
				if outLen >= len(outRunes) {
					return "", "", false
				}
				outRunes[outLen] = baseVowel
				outLen++
				seenVowel = true
				continue
			}
			return "", "", false
		}
		ch := byte(r)
		if ch >= 'a' && ch <= 'z' {
			if idx == 0 && !leadD && !isValidVietnameseInitial(r) {
				return "", "", false
			}
			if !useVNI {
				canTrailD := !leadD && outLen > 0 && outRunes[0] == 'd'
				if seenVowel && tone == 0 {
					if parsedTone := telexToneCode(ch); parsedTone != 0 {
						isAdj := outLen > 0 && isBaseVowel(outRunes[outLen-1])
						isTrail := isTrailingTelexToneTail(work[idx+1:], canTrailD)
						if isAdj || isTrail {
							tone = parsedTone
							changed = true
							continue
						}
					}
				}
				if ch == 'd' && canTrailD && seenVowel && isTrailingTelexDTail(work[idx+1:], tone) {
					copy(outRunes[:outLen-1], outRunes[1:outLen])
					outLen--
					leadD = true
					changed = true
					continue
				}
				if ch == 'w' && outLen > 0 {
					if applyTelexW(outRunes[:outLen], idx >= len(work)-2) {
						changed = true
						continue
					}
				}
				if outLen > 0 && outRunes[outLen-1] == rune(ch) {
					switch ch {
					case 'a':
						outRunes[outLen-1] = 'â'
						changed = true
						continue
					case 'e':
						outRunes[outLen-1] = 'ê'
						changed = true
						continue
					case 'o':
						outRunes[outLen-1] = 'ô'
						changed = true
						continue
					}
				}
				if seenVowel && (ch == 'a' || ch == 'e' || ch == 'o') &&
					(idx+1 == len(work) ||
						(idx+2 == len(work) && ((tone == 0 && telexToneCode(work[idx+1]) != 0) || (canTrailD && work[idx+1] == 'd')))) {
					if applyTelexCircumflex(outRunes[:outLen], ch) {
						changed = true
						continue
					}
				}
			}
			if isASCIIVowel(ch) {
				seenVowel = true
			}
			if outLen >= len(outRunes) {
				return "", "", false
			}
			outRunes[outLen] = r
			outLen++
			continue
		}
		if useVNI && ch >= '1' && ch <= '9' {
			switch ch {
			case '1', '2', '3', '4', '5':
				if !seenVowel || tone != 0 {
					return "", "", false
				}
				tone = vniToneCode(ch)
				changed = true
			case '6':
				if !seenVowel || !applyVNICircumflex(outRunes[:outLen]) {
					return "", "", false
				}
				changed = true
			case '7':
				if !seenVowel || !applyVNIHorn(outRunes[:outLen]) {
					return "", "", false
				}
				changed = true
			case '8':
				if !seenVowel || !applyVNIBreve(outRunes[:outLen]) {
					return "", "", false
				}
				changed = true
			case '9':
				if leadD || outLen == 0 || outRunes[0] != 'd' {
					return "", "", false
				}
				copy(outRunes[:outLen-1], outRunes[1:outLen])
				outLen--
				leadD = true
				changed = true
			default:
				return "", "", false
			}
			continue
		}
		return "", "", false
	}

	if !changed || !seenVowel || outLen == 0 || !isValidVietnameseSyllable(leadD, outRunes[:outLen], tone) {
		return "", "", false
	}

	var strStack [40]byte
	strBuf := strStack[:0]
	if leadD {
		strBuf = append(strBuf, 'd')
	}
	for idx := 0; idx < outLen; idx++ {
		strBuf = append(strBuf, stripVNBaseRuneByte(outRunes[idx]))
	}
	if !needAccented {
		return "", ws.appendArenaString(strBuf), true
	}

	var accStack [40]byte
	accBuf := accStack[:0]
	if leadD {
		accBuf = utf8.AppendRune(accBuf, 'đ')
	}
	toneTarget := findTelexToneTarget(outRunes[:outLen])
	for idx := 0; idx < outLen; idx++ {
		r := outRunes[idx]
		if tone != 0 && idx == toneTarget {
			if toned, ok := applyVietnameseTone(r, tone); ok {
				r = toned
			}
		}
		accBuf = utf8.AppendRune(accBuf, r)
	}
	return ws.appendArenaString(accBuf), ws.appendArenaString(strBuf), true
}

func decodeTelexTokens(ws *scanWorkspace, accented, stripped []string, baseHashes []uint32, baseKeys []uint64, needAccented bool) ([]string, []string, []uint32, []uint64, bool, bool) {
	if len(stripped) == 0 {
		return nil, nil, nil, nil, false, false
	}
	hasAcc := needAccented && len(accented) == len(stripped)
	hasHashes := len(baseHashes) == len(stripped)
	hasKeys := len(baseKeys) == len(stripped)
	changedAny := false
	hasSlowTu := false
	var outAcc []string
	var outStr []string
	var outHashes []uint32
	var outKeys []uint64

	for idx, tok := range stripped {
		if hasAcc && accented[idx] != tok {
			decAcc, decStr, changed := decodeMixedUTF8VietnameseInto(ws, accented[idx], false, needAccented)
			if !changed {
				continue
			}
			if !changedAny {
				changedAny = true
				outStr = ws.allocArenaTokens(stripped)
				if hasHashes {
					outHashes = ws.allocArenaHashes(baseHashes)
				}
				if hasKeys {
					outKeys = ws.allocArenaKeys(baseKeys)
				}
				if needAccented {
					outAcc = ws.allocArenaTokens(accented)
				}
			}
			outStr[idx] = decStr
			if hasHashes || hasKeys {
				h, k := hashAndKeyToken(decStr)
				if hasHashes {
					outHashes[idx] = h
				}
				if hasKeys {
					outKeys[idx] = k
				}
			}
			if needAccented {
				outAcc[idx] = decAcc
				if !hasSlowTu && len(decAcc) >= 4 && len(decAcc) <= 6 && decAcc[0] == 't' && isAccentedSlowTu(decAcc) {
					hasSlowTu = true
				}
			}
			continue
		}
		decAcc, decStr, changed := decodeTelexTokenInto(ws, tok, needAccented)
		if !changed {
			continue
		}
		if !changedAny {
			changedAny = true
			outStr = ws.allocArenaTokens(stripped)
			if hasHashes {
				outHashes = ws.allocArenaHashes(baseHashes)
			}
			if hasKeys {
				outKeys = ws.allocArenaKeys(baseKeys)
			}
			if needAccented {
				if hasAcc {
					outAcc = ws.allocArenaTokens(accented)
				} else {
					outAcc = ws.allocArenaTokens(stripped)
				}
			}
		}
		outStr[idx] = decStr
		if hasHashes || hasKeys {
			h, k := hashAndKeyToken(decStr)
			if hasHashes {
				outHashes[idx] = h
			}
			if hasKeys {
				outKeys[idx] = k
			}
		}
		if needAccented {
			outAcc[idx] = decAcc
			if !hasSlowTu && len(decAcc) >= 4 && len(decAcc) <= 6 && decAcc[0] == 't' && isAccentedSlowTu(decAcc) {
				hasSlowTu = true
			}
		}
	}
	return outAcc, outStr, outHashes, outKeys, changedAny, hasSlowTu
}

func isValidTelexPrefix(tok string) bool {
	if len(tok) < 2 {
		return false
	}
	c0, c1 := tok[0], tok[1]
	if isASCIIVowel(c0) {
		return true
	}
	if c0 == 'p' {
		return c1 == 'h'
	}
	if c0 == 'q' {
		return c1 == 'u'
	}
	if isASCIIVowel(c1) {
		if c0 == 'c' && (c1 == 'e' || c1 == 'i' || c1 == 'y') {
			return false
		}
		if c0 == 'k' && (c1 == 'a' || c1 == 'o' || c1 == 'u') {
			return false
		}
		if c0 == 'g' && c1 == 'e' {
			return false
		}
		return true
	}
	switch c0 {
	case 'c', 'k', 'n', 't':
		return c1 == 'h' || (c0 == 'n' && c1 == 'g') || (c0 == 't' && c1 == 'r')
	case 'g':
		return c1 == 'h'
	case 'd':
		return c1 == 'd'
	default:
		return false
	}
}

func isPossibleTelexToken(tok string) bool {
	if !isValidTelexPrefix(tok) || isCommonEnglishTelexWord(tok) {
		return false
	}
	if len(tok) == 4 && tok[0] == tok[2] && tok[1] == tok[3] {
		return false
	}
	return true
}

var commonEnglishTelexBloom = buildCommonEnglishTelexBloom()

func buildCommonEnglishTelexBloom() [8]uint64 {
	words := [...]string{
		"after", "air", "angry", "area", "as", "auto", "avatar",
		"baba", "bar", "barn", "base", "basic", "bear", "beat", "been", "beer", "before", "best", "beta", "better", "bird", "bonus", "book", "born", "boss", "bow", "box", "boys", "burn", "bus", "buys",
		"cafe", "camera", "car", "card", "care", "case", "cast", "chair", "chest", "coffee", "combo", "cool", "core", "corn", "cost", "cow", "cuts",
		"dad", "dada", "dark", "data", "days", "dead", "deal", "dear", "deed", "deep", "demo", "did", "discord", "dix", "docs", "does", "door", "dud", "dust",
		"ear", "east", "effect", "effort", "error", "ever", "every", "exam", "exit", "extra",
		"facebook", "gaga", "gas", "gear", "gift", "girl", "goes", "good", "google", "guess", "guys",
		"haha", "hair", "half", "hard", "harm", "has", "head", "hear", "heat", "hehe", "her", "here", "hihi", "his", "hoho", "hood", "horn", "host", "hour", "how", "huhu", "hurt",
		"idea", "if", "inbox", "index", "insta", "instagram", "ios", "is", "its",
		"keep", "keys", "kids", "kiss",
		"last", "leaf", "left", "less", "letter", "level", "life", "list", "logo", "look", "loop", "lord", "loss", "lost", "low",
		"major", "mama", "manga", "mark", "mass", "master", "max", "meal", "meat", "media", "meet", "member", "meme", "mess", "messenger", "meta", "meter", "minus", "miss", "mix", "mood", "moon", "more", "most", "music", "must",
		"near", "neat", "need", "nest", "never", "new", "news", "next", "noon", "nor", "normal", "now", "number",
		"of", "off", "offer", "office", "often", "opera", "or", "order", "other", "our", "over",
		"papa", "photo", "promo",
		"rare", "ratio", "raw", "read", "real", "relax", "remember", "reset", "rest", "retro", "room", "root", "router", "row", "rust",
		"safe", "saw", "says", "season", "seat", "secret", "see", "seed", "seek", "seen", "self", "senior", "series", "server", "seven", "sex", "shift", "shirt", "shoot", "short", "show", "sir", "sister", "six", "soccer", "soft", "solo", "soon", "sore", "sorry", "sort", "sour", "stress", "summer", "sunset", "super", "sure", "surf",
		"tar", "target", "tax", "team", "tear", "teen", "term", "test", "text", "thanks", "their", "there", "these", "things", "this", "thus", "tier", "too", "took", "tool", "torn", "tour", "toxic", "toys", "turbo", "turn",
		"ultra", "under", "us", "user", "uses",
		"vast", "vector", "verb", "very", "vids", "view", "virus",
		"yard", "year", "yes", "yoga", "your",
	}
	var bloom [8]uint64
	for _, w := range words {
		h := hashAutomatonToken(w)
		bloom[(h>>12)&7] |= (uint64(1) << (h & 63)) | (uint64(1) << ((h >> 6) & 63))
	}
	return bloom
}

func isCommonEnglishTelexWord(tok string) bool {
	h := hashAutomatonToken(tok)
	bitMask := (uint64(1) << (h & 63)) | (uint64(1) << ((h >> 6) & 63))
	if commonEnglishTelexBloom[(h>>12)&7]&bitMask != bitMask {
		return false
	}
	return isCommonEnglishTelexWordSwitch(tok)
}

func isCommonEnglishTelexWordSwitch(tok string) bool {
	switch tok {
	case "after", "air", "angry", "area", "as", "auto", "avatar",
		"baba", "bar", "barn", "base", "basic", "bear", "beat", "been", "beer", "before", "best", "beta", "better", "bird", "bonus", "book", "born", "boss", "bow", "box", "boys", "burn", "bus", "buys",
		"cafe", "camera", "car", "card", "care", "case", "cast", "chair", "chest", "coffee", "combo", "cool", "core", "corn", "cost", "cow", "cuts",
		"dad", "dada", "dark", "data", "days", "dead", "deal", "dear", "deed", "deep", "demo", "did", "discord", "dix", "docs", "does", "door", "dud", "dust",
		"ear", "east", "effect", "effort", "error", "ever", "every", "exam", "exit", "extra",
		"facebook", "gaga", "gas", "gear", "gift", "girl", "goes", "good", "google", "guess", "guys",
		"haha", "hair", "half", "hard", "harm", "has", "head", "hear", "heat", "hehe", "her", "here", "hihi", "his", "hoho", "hood", "horn", "host", "hour", "how", "huhu", "hurt",
		"idea", "if", "inbox", "index", "insta", "instagram", "ios", "is", "its",
		"keep", "keys", "kids", "kiss",
		"last", "leaf", "left", "less", "letter", "level", "life", "list", "logo", "look", "loop", "lord", "loss", "lost", "low",
		"major", "mama", "manga", "mark", "mass", "master", "max", "meal", "meat", "media", "meet", "member", "meme", "mess", "messenger", "meta", "meter", "minus", "miss", "mix", "mood", "moon", "more", "most", "music", "must",
		"near", "neat", "need", "nest", "never", "new", "news", "next", "noon", "nor", "normal", "now", "number",
		"of", "off", "offer", "office", "often", "opera", "or", "order", "other", "our", "over",
		"papa", "photo", "promo",
		"rare", "ratio", "raw", "read", "real", "relax", "remember", "reset", "rest", "retro", "room", "root", "router", "row", "rust",
		"safe", "saw", "says", "season", "seat", "secret", "see", "seed", "seek", "seen", "self", "senior", "series", "server", "seven", "sex", "shift", "shirt", "shoot", "short", "show", "sir", "sister", "six", "soccer", "soft", "solo", "soon", "sore", "sorry", "sort", "sour", "stress", "summer", "sunset", "super", "sure", "surf",
		"tar", "target", "tax", "team", "tear", "teen", "term", "test", "text", "thanks", "their", "there", "these", "things", "this", "thus", "tier", "too", "took", "tool", "torn", "tour", "toxic", "toys", "turbo", "turn",
		"ultra", "under", "us", "user", "uses",
		"vast", "vector", "verb", "very", "vids", "view", "virus",
		"yard", "year", "yes", "yoga", "your":
		return true
	default:
		return false
	}
}

func applyTelexCircumflex(runes []rune, ch byte) bool {
	var target, shaped rune
	switch ch {
	case 'a':
		target, shaped = 'a', 'â'
	case 'e':
		target, shaped = 'e', 'ê'
	case 'o':
		target, shaped = 'o', 'ô'
	default:
		return false
	}
	for idx := len(runes) - 1; idx >= 0; idx-- {
		if runes[idx] == target {
			runes[idx] = shaped
			return true
		}
	}
	return false
}

func isValidVietnameseSyllable(leadD bool, runes []rune, tone int) bool {
	n := len(runes)
	if n == 0 {
		return false
	}
	vStart := -1
	for i, r := range runes {
		if isBaseVowel(r) {
			vStart = i
			break
		}
	}
	if vStart < 0 {
		return false
	}
	if !leadD && vStart == 1 && n >= 3 && isBaseVowel(runes[2]) {
		if (runes[0] == 'g' && runes[1] == 'i') || (runes[0] == 'q' && runes[1] == 'u') {
			vStart = 2
		}
	}
	vEnd := vStart
	for vEnd < n && isBaseVowel(runes[vEnd]) {
		vEnd++
	}
	for i := vEnd; i < n; i++ {
		if isBaseVowel(runes[i]) {
			return false
		}
	}

	firstV := runes[vStart]
	if leadD {
		if vStart != 0 {
			return false
		}
	} else {
		switch vStart {
		case 0:
		case 1:
			switch runes[0] {
			case 'b', 'd', 'h', 'l', 'm', 'n', 'r', 's', 't', 'v', 'x':
			case 'c':
				if firstV == 'e' || firstV == 'ê' || firstV == 'i' || firstV == 'y' {
					return false
				}
			case 'k':
				if firstV != 'e' && firstV != 'ê' && firstV != 'i' && firstV != 'y' {
					return false
				}
			case 'g':
				if firstV == 'e' || firstV == 'ê' {
					return false
				}
			default:
				return false
			}
		case 2:
			c0, c1 := runes[0], runes[1]
			switch {
			case (c0 == 'c' && c1 == 'h') || (c0 == 'k' && c1 == 'h') || (c0 == 'n' && c1 == 'h') ||
				(c0 == 'p' && c1 == 'h') || (c0 == 't' && c1 == 'h') || (c0 == 't' && c1 == 'r') ||
				(c0 == 'g' && c1 == 'i') || (c0 == 'q' && c1 == 'u'):
			case c0 == 'n' && c1 == 'g':
				if firstV == 'e' || firstV == 'ê' || firstV == 'i' {
					return false
				}
			case c0 == 'g' && c1 == 'h':
				if firstV != 'e' && firstV != 'ê' && firstV != 'i' {
					return false
				}
			default:
				return false
			}
		case 3:
			if !(runes[0] == 'n' && runes[1] == 'g' && runes[2] == 'h') {
				return false
			}
			if firstV != 'e' && firstV != 'ê' && firstV != 'i' {
				return false
			}
		default:
			return false
		}
	}

	codaLen := n - vEnd
	isStopCoda := false
	switch codaLen {
	case 0:
	case 1:
		switch runes[vEnd] {
		case 'c', 'p', 't':
			isStopCoda = true
		case 'm', 'n':
		default:
			return false
		}
	case 2:
		c0, c1 := runes[vEnd], runes[vEnd+1]
		switch {
		case c0 == 'c' && c1 == 'h':
			isStopCoda = true
		case (c0 == 'n' && c1 == 'g') || (c0 == 'n' && c1 == 'h'):
		default:
			return false
		}
	default:
		return false
	}

	if isStopCoda && tone != 0 && tone != 2 && tone != 5 {
		return false
	}

	hasCoda := codaLen > 0
	vowels := runes[vStart:vEnd]
	switch len(vowels) {
	case 1:
		if !hasCoda && (vowels[0] == 'ă' || vowels[0] == 'â') {
			return false
		}
		return true
	case 2:
		v0, v1 := vowels[0], vowels[1]
		if hasCoda {
			switch {
			case v0 == 'i' && (v1 == 'ê' || v1 == 'e'):
				return true
			case v0 == 'y' && (v1 == 'ê' || v1 == 'e'):
				return true
			case v0 == 'u' && (v1 == 'ô' || v1 == 'o' || v1 == 'â' || v1 == 'a' || v1 == 'ê' || v1 == 'y'):
				return true
			case v0 == 'ư' && v1 == 'ơ':
				return true
			case v0 == 'o' && (v1 == 'a' || v1 == 'ă' || v1 == 'e' || v1 == 'o'):
				return true
			default:
				return false
			}
		}
		switch {
		case v0 == 'a' && (v1 == 'i' || v1 == 'o' || v1 == 'u' || v1 == 'y'):
			return true
		case v0 == 'â' && (v1 == 'u' || v1 == 'y'):
			return true
		case v0 == 'e' && v1 == 'o':
			return true
		case v0 == 'ê' && v1 == 'u':
			return true
		case v0 == 'i' && (v1 == 'a' || v1 == 'u'):
			return true
		case v0 == 'o' && (v1 == 'a' || v1 == 'e' || v1 == 'i'):
			return true
		case v0 == 'ô' && v1 == 'i':
			return true
		case v0 == 'ơ' && v1 == 'i':
			return true
		case v0 == 'u' && (v1 == 'a' || v1 == 'i' || v1 == 'y' || v1 == 'ơ' || v1 == 'ê'):
			return true
		case v0 == 'ư' && (v1 == 'a' || v1 == 'i' || v1 == 'u'):
			return true
		default:
			return false
		}
	case 3:
		v0, v1, v2 := vowels[0], vowels[1], vowels[2]
		if hasCoda {
			return v0 == 'u' && v1 == 'y' && (v2 == 'ê' || v2 == 'e')
		}
		switch {
		case (v0 == 'i' || v0 == 'y') && (v1 == 'ê' || v1 == 'e') && v2 == 'u':
			return true
		case v0 == 'o' && v1 == 'a' && (v2 == 'i' || v2 == 'y'):
			return true
		case v0 == 'o' && v1 == 'e' && v2 == 'o':
			return true
		case v0 == 'u' && (v1 == 'â' || v1 == 'a') && v2 == 'y':
			return true
		case v0 == 'u' && (v1 == 'ô' || v1 == 'o') && v2 == 'i':
			return true
		case v0 == 'u' && v1 == 'y' && (v2 == 'a' || v2 == 'u'):
			return true
		case v0 == 'ư' && v1 == 'ơ' && (v2 == 'i' || v2 == 'u'):
			return true
		default:
			return false
		}
	default:
		return false
	}
}

func decodeTelexToken(tok string, needAccented bool) (string, string, bool) {
	return decodeTelexTokenInto(nil, tok, needAccented)
}

func decodeTelexTokenInto(ws *scanWorkspace, tok string, needAccented bool) (string, string, bool) {
	var strStack [40]byte
	var accStack [40]byte
	accBytes, strBytes, ok := decodeTelexBytes(tok, accStack[:0], strStack[:0], needAccented)
	if !ok {
		return "", "", false
	}
	if !needAccented {
		return "", ws.appendArenaString(strBytes), true
	}
	return ws.appendArenaString(accBytes), ws.appendArenaString(strBytes), true
}

func decodeTelexBytes(tok string, accDst, strDst []byte, needAccented bool) ([]byte, []byte, bool) {
	if len(tok) < 2 || len(tok) > 10 {
		return nil, nil, false
	}
	first := tok[0]
	if first < 'a' || first > 'z' || !isValidVietnameseInitial(rune(first)) {
		return nil, nil, false
	}
	var letterBits uint32
	var telexHit uint32
	var prevBit uint32
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch < 'a' || ch > 'z' {
			return nil, nil, false
		}
		idx := ch - 'a'
		curBit := uint32(1) << idx
		telexHit |= (telexPrevMaskByCurr[idx] & prevBit) | (letterBits & curBit & circumflexLettersMask)
		letterBits |= curBit
		prevBit = curBit
	}
	if letterBits&asciiVowelMask == 0 || (telexHit == 0 && (prevBit&telexEndingMask) == 0) {
		return nil, nil, false
	}
	if !isPossibleTelexToken(tok) {
		return nil, nil, false
	}

	changed := false
	var leadD bool
	work := tok
	if strings.HasPrefix(work, "dd") {
		leadD = true
		work = work[2:]
		changed = true
	}
	if !leadD && len(work) == 4 && work[0] == work[2] && work[1] == work[3] {
		return nil, nil, false
	}

	tone := 0
	var outRunes [10]rune
	outLen := 0
	seenVowel := false

	for i := 0; i < len(work); i++ {
		ch := work[i]
		canTrailD := !leadD && outLen > 0 && outRunes[0] == 'd'
		if seenVowel && tone == 0 {
			if parsedTone := telexToneCode(ch); parsedTone != 0 {
				isAdjacentToVowel := outLen > 0 && isBaseVowel(outRunes[outLen-1])
				isTrailing := isTrailingTelexToneTail(work[i+1:], canTrailD)
				if isAdjacentToVowel || isTrailing {
					tone = parsedTone
					changed = true
					continue
				}
			}
		}
		if ch == 'd' && canTrailD && seenVowel && isTrailingTelexDTail(work[i+1:], tone) {
			copy(outRunes[:outLen-1], outRunes[1:outLen])
			outLen--
			leadD = true
			changed = true
			continue
		}
		if ch == 'w' && outLen > 0 {
			if applied := applyTelexW(outRunes[:outLen], i >= len(work)-2); applied {
				changed = true
				continue
			}
		}
		if outLen > 0 && i > 0 && work[i-1] == ch {
			prev := outRunes[outLen-1]
			if ch == 'a' && prev == 'a' {
				outRunes[outLen-1] = 'â'
				changed = true
				continue
			}
			if ch == 'e' && prev == 'e' {
				outRunes[outLen-1] = 'ê'
				changed = true
				continue
			}
			if ch == 'o' && prev == 'o' {
				outRunes[outLen-1] = 'ô'
				changed = true
				continue
			}
		}
		if seenVowel && (ch == 'a' || ch == 'e' || ch == 'o') &&
			(i == len(work)-1 ||
				(i == len(work)-2 && ((tone == 0 && telexToneCode(work[len(work)-1]) != 0) || (canTrailD && work[len(work)-1] == 'd')))) {
			if applyTelexCircumflex(outRunes[:outLen], ch) {
				changed = true
				continue
			}
		}
		if isASCIIVowel(ch) {
			seenVowel = true
		}
		outRunes[outLen] = rune(ch)
		outLen++
	}

	if !changed || !seenVowel || outLen == 0 || !isValidVietnameseSyllable(leadD, outRunes[:outLen], tone) {
		return nil, nil, false
	}

	strBuf := strDst[:0]
	if leadD {
		strBuf = append(strBuf, 'd')
	}

	if !needAccented {
		for idx := 0; idx < outLen; idx++ {
			strBuf = append(strBuf, stripVNBaseRuneByte(outRunes[idx]))
		}
		return nil, strBuf, true
	}

	accBuf := accDst[:0]
	if leadD {
		accBuf = utf8.AppendRune(accBuf, 'đ')
	}

	toneTarget := findTelexToneTarget(outRunes[:outLen])
	for idx := 0; idx < outLen; idx++ {
		r := outRunes[idx]
		accR := r
		if tone != 0 && idx == toneTarget {
			if toned, ok := applyVietnameseTone(r, tone); ok {
				accR = toned
			}
		}
		accBuf = utf8.AppendRune(accBuf, accR)
		strBuf = append(strBuf, stripVNBaseRuneByte(r))
	}
	return accBuf, strBuf, true
}

func vniToneCode(ch byte) int {
	switch ch {
	case '1':
		return 2
	case '2':
		return 1
	case '3':
		return 3
	case '4':
		return 4
	case '5':
		return 5
	default:
		return 0
	}
}

func isCommonNonVNIBase(base string) bool {
	switch base {
	case "top", "bot", "map", "vip", "set", "bit", "hit", "net", "tip", "pop",
		"pin", "min", "max", "hot", "not", "got", "lot", "pot", "dot", "cut",
		"but", "put", "nut", "gut", "pic", "vid", "doc":
		return true
	default:
		return false
	}
}

func decodeVNITokens(ws *scanWorkspace, accented, stripped []string, baseHashes []uint32, baseKeys []uint64, needAccented bool) ([]string, []string, []uint32, []uint64, bool, bool) {
	if len(stripped) == 0 {
		return nil, nil, nil, nil, false, false
	}
	hasAcc := needAccented && len(accented) == len(stripped)
	hasHashes := len(baseHashes) == len(stripped)
	hasKeys := len(baseKeys) == len(stripped)
	changedAny := false
	hasSlowTu := false
	var outAcc []string
	var outStr []string
	var outHashes []uint32
	var outKeys []uint64

	for idx, tok := range stripped {
		if hasAcc && accented[idx] != tok {
			decAcc, decStr, changed := decodeMixedUTF8VietnameseInto(ws, accented[idx], true, needAccented)
			if !changed {
				continue
			}
			if !changedAny {
				changedAny = true
				outStr = ws.allocArenaTokens(stripped)
				if hasHashes {
					outHashes = ws.allocArenaHashes(baseHashes)
				}
				if hasKeys {
					outKeys = ws.allocArenaKeys(baseKeys)
				}
				if needAccented {
					outAcc = ws.allocArenaTokens(accented)
				}
			}
			outStr[idx] = decStr
			if hasHashes || hasKeys {
				h, k := hashAndKeyToken(decStr)
				if hasHashes {
					outHashes[idx] = h
				}
				if hasKeys {
					outKeys[idx] = k
				}
			}
			if needAccented {
				outAcc[idx] = decAcc
				if !hasSlowTu && len(decAcc) >= 4 && len(decAcc) <= 6 && decAcc[0] == 't' && isAccentedSlowTu(decAcc) {
					hasSlowTu = true
				}
			}
			continue
		}
		decAcc, decStr, changed := decodeVNITokenInto(ws, tok, needAccented)
		if !changed {
			continue
		}
		if !changedAny {
			changedAny = true
			outStr = ws.allocArenaTokens(stripped)
			if hasHashes {
				outHashes = ws.allocArenaHashes(baseHashes)
			}
			if hasKeys {
				outKeys = ws.allocArenaKeys(baseKeys)
			}
			if needAccented {
				if hasAcc {
					outAcc = ws.allocArenaTokens(accented)
				} else {
					outAcc = ws.allocArenaTokens(stripped)
				}
			}
		}
		outStr[idx] = decStr
		if hasHashes || hasKeys {
			h, k := hashAndKeyToken(decStr)
			if hasHashes {
				outHashes[idx] = h
			}
			if hasKeys {
				outKeys[idx] = k
			}
		}
		if needAccented {
			outAcc[idx] = decAcc
			if !hasSlowTu && len(decAcc) >= 4 && len(decAcc) <= 6 && decAcc[0] == 't' && isAccentedSlowTu(decAcc) {
				hasSlowTu = true
			}
		}
	}
	return outAcc, outStr, outHashes, outKeys, changedAny, hasSlowTu
}

func decodeVNIToken(tok string, needAccented bool) (string, string, bool) {
	return decodeVNITokenInto(nil, tok, needAccented)
}

func decodeVNITokenInto(ws *scanWorkspace, tok string, needAccented bool) (string, string, bool) {
	var strStack [40]byte
	var accStack [40]byte
	accBytes, strBytes, ok := decodeVNIBytes(tok, accStack[:0], strStack[:0], needAccented)
	if !ok {
		return "", "", false
	}
	if !needAccented {
		return "", ws.appendArenaString(strBytes), true
	}
	return ws.appendArenaString(accBytes), ws.appendArenaString(strBytes), true
}

func decodeVNIBytes(tok string, accDst, strDst []byte, needAccented bool) ([]byte, []byte, bool) {
	if len(tok) < 2 || len(tok) > 10 {
		return nil, nil, false
	}
	if tok[0] < 'a' || tok[0] > 'z' || !isValidVietnameseInitial(rune(tok[0])) {
		return nil, nil, false
	}

	hasDigit := false
	hasVowel := false
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch >= 'a' && ch <= 'z' {
			if isASCIIVowel(ch) {
				hasVowel = true
			}
			continue
		}
		if ch >= '1' && ch <= '9' {
			hasDigit = true
			continue
		}
		return nil, nil, false
	}
	if !hasDigit || !hasVowel {
		return nil, nil, false
	}

	var outRunes [10]rune
	outLen := 0
	seenVowel := false
	tone := 0
	changed := false
	hasShape := false
	leadD := false

	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if ch >= 'a' && ch <= 'z' {
			if isASCIIVowel(ch) {
				seenVowel = true
			}
			outRunes[outLen] = rune(ch)
			outLen++
			continue
		}

		switch ch {
		case '9':
			if outLen == 0 || outRunes[0] != 'd' {
				return nil, nil, false
			}
			outRunes[0] = 'đ'
			leadD = true
			hasShape = true
			changed = true
		case '1', '2', '3', '4', '5':
			if !seenVowel || tone != 0 {
				return nil, nil, false
			}
			tone = vniToneCode(ch)
			changed = true
		case '6':
			if !seenVowel || !applyVNICircumflex(outRunes[:outLen]) {
				return nil, nil, false
			}
			hasShape = true
			changed = true
		case '7':
			if !seenVowel || !applyVNIHorn(outRunes[:outLen]) {
				return nil, nil, false
			}
			hasShape = true
			changed = true
		case '8':
			if !seenVowel || !applyVNIBreve(outRunes[:outLen]) {
				return nil, nil, false
			}
			hasShape = true
			changed = true
		}
	}

	if !changed || !seenVowel || outLen == 0 {
		return nil, nil, false
	}
	if outLen < 2 && !hasShape {
		return nil, nil, false
	}
	syllRunes := outRunes[:outLen]
	if leadD {
		syllRunes = outRunes[1:outLen]
	}
	if !isValidVietnameseSyllable(leadD, syllRunes, tone) {
		return nil, nil, false
	}

	strBuf := strDst[:0]
	for idx := 0; idx < outLen; idx++ {
		strBuf = append(strBuf, stripVNBaseRuneByte(outRunes[idx]))
	}
	if !hasShape && isCommonNonVNIBase(unsafeBytesToString(strBuf)) {
		return nil, nil, false
	}
	if !needAccented {
		return nil, strBuf, true
	}

	accBuf := accDst[:0]
	toneTarget := findTelexToneTarget(outRunes[:outLen])
	for idx := 0; idx < outLen; idx++ {
		r := outRunes[idx]
		accR := r
		if tone != 0 && idx == toneTarget {
			if toned, ok := applyVietnameseTone(r, tone); ok {
				accR = toned
			}
		}
		accBuf = utf8.AppendRune(accBuf, accR)
	}
	return accBuf, strBuf, true
}

func applyVNICircumflex(runes []rune) bool {
	for idx := len(runes) - 1; idx >= 0; idx-- {
		switch runes[idx] {
		case 'a':
			runes[idx] = 'â'
			return true
		case 'e':
			runes[idx] = 'ê'
			return true
		case 'o':
			runes[idx] = 'ô'
			return true
		}
	}
	return false
}

func applyVNIHorn(runes []rune) bool {
	for idx := len(runes) - 1; idx >= 0; idx-- {
		switch runes[idx] {
		case 'o':
			runes[idx] = 'ơ'
			if idx >= 1 && runes[idx-1] == 'u' {
				runes[idx-1] = 'ư'
			}
			return true
		case 'u':
			runes[idx] = 'ư'
			return true
		}
	}
	return false
}

func applyVNIBreve(runes []rune) bool {
	for idx := len(runes) - 1; idx >= 0; idx-- {
		if runes[idx] == 'a' {
			runes[idx] = 'ă'
			return true
		}
	}
	return false
}

func applyTelexW(runes []rune, allowTrailing bool) bool {
	last := len(runes) - 1
	switch runes[last] {
	case 'a':
		runes[last] = 'ă'
		return true
	case 'o':
		runes[last] = 'ơ'
		if last >= 1 && runes[last-1] == 'u' {
			runes[last-1] = 'ư'
		}
		return true
	case 'u':
		runes[last] = 'ư'
		return true
	}
	if !allowTrailing {
		return false
	}
	for idx := last - 1; idx >= 0; idx-- {
		switch runes[idx] {
		case 'a':
			runes[idx] = 'ă'
			return true
		case 'o':
			runes[idx] = 'ơ'
			if idx >= 1 && runes[idx-1] == 'u' {
				runes[idx-1] = 'ư'
			}
			return true
		case 'u':
			runes[idx] = 'ư'
			return true
		}
	}
	return false
}

func telexToneCode(ch byte) int {
	switch ch {
	case 'f':
		return 1
	case 's':
		return 2
	case 'r':
		return 3
	case 'x':
		return 4
	case 'j':
		return 5
	default:
		return 0
	}
}

func isBaseVowel(r rune) bool {
	return vietnameseVowelRowIndex(r) >= 0
}

func findTelexToneTarget(runes []rune) int {
	startIdx := 0
	if len(runes) >= 3 && isBaseVowel(runes[2]) {
		if (runes[0] == 'g' && runes[1] == 'i') || (runes[0] == 'q' && runes[1] == 'u') {
			startIdx = 2
		}
	}
	firstVowel := -1
	lastVowel := -1
	shapedVowel := -1
	for idx := startIdx; idx < len(runes); idx++ {
		r := runes[idx]
		if !isBaseVowel(r) {
			continue
		}
		if firstVowel == -1 {
			firstVowel = idx
		}
		lastVowel = idx
		if r == 'â' || r == 'ă' || r == 'ê' || r == 'ô' || r == 'ơ' || r == 'ư' {
			shapedVowel = idx
		}
	}
	if shapedVowel != -1 {
		return shapedVowel
	}
	if firstVowel == -1 {
		return -1
	}
	if firstVowel == lastVowel {
		return firstVowel
	}
	if lastVowel < len(runes)-1 {
		return lastVowel
	}
	if lastVowel-firstVowel == 2 {
		return firstVowel + 1
	}
	return firstVowel
}
