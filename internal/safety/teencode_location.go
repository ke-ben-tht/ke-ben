package safety

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	teencodeKeyKo   uint64 = 'k' | 'o'<<8
	teencodeKeyKhg  uint64 = 'k' | 'h'<<8 | 'g'<<16
	teencodeKeyKh   uint64 = 'k' | 'h'<<8
	teencodeKeyHok  uint64 = 'h' | 'o'<<8 | 'k'<<16
	teencodeKeyK0   uint64 = 'k' | '0'<<8
	teencodeKeyDc   uint64 = 'd' | 'c'<<8
	teencodeKeyDk   uint64 = 'd' | 'k'<<8
	teencodeKeyDuok uint64 = 'd' | 'u'<<8 | 'o'<<16 | 'k'<<24
	teencodeKeyMik  uint64 = 'm' | 'i'<<8 | 'k'<<16
	teencodeKeyMk   uint64 = 'm' | 'k'<<8
	teencodeKeyMjh  uint64 = 'm' | 'j'<<8 | 'h'<<16
	teencodeKeyDag  uint64 = 'd' | 'a'<<8 | 'g'<<16
	teencodeKeyBjt  uint64 = 'b' | 'j'<<8 | 't'<<16
	teencodeKeyBik  uint64 = 'b' | 'i'<<8 | 'k'<<16
	teencodeKeyMun  uint64 = 'm' | 'u'<<8 | 'n'<<16
)

func canonicalizeTeencodeASCIIWithHashKey(strippedToken string, tokHash uint32, tokKey64 uint64) (string, uint32, uint64) {
	switch tokKey64 {
	case teencodeKeyKo, teencodeKeyKhg, teencodeKeyKh, teencodeKeyHok, teencodeKeyK0:
		return "khong", teencodeHashKhong, teencodeKeyKhong
	case teencodeKeyDc, teencodeKeyDk, teencodeKeyDuok:
		return "duoc", teencodeHashDuoc, teencodeKeyDuoc
	case teencodeKeyMik, teencodeKeyMk, teencodeKeyMjh:
		return "minh", teencodeHashMinh, teencodeKeyMinh
	case teencodeKeyDag:
		return "dang", teencodeHashDang, teencodeKeyDang
	case teencodeKeyBjt, teencodeKeyBik:
		return "biet", teencodeHashBiet, teencodeKeyBiet
	case teencodeKeyMun:
		return "muon", teencodeHashMuon, teencodeKeyMuon
	}
	return strippedToken, tokHash, tokKey64
}

var locationLeadingPrepositions = [11]string{
	"khu vuc ",
	"truoc ",
	"ngoai ",
	"trong ",
	"phia ",
	"tren ",
	"tai ",
	"gan ",
	"sau ",
	"ben ",
	"o ",
}

var locationAliases = [19]struct {
	prefix      string
	replacement string
}{
	{"phong ve sinh", "nha ve sinh"},
	{"toilet", "nha ve sinh"},
	{"nvs", "nha ve sinh"},
	{"wc", "nha ve sinh"},
	{"canteen", "cang tin"},
	{"cangtin", "cang tin"},
	{"cantin", "cang tin"},
	{"can tin", "cang tin"},
	{"bai giu xe", "nha xe"},
	{"nha de xe", "nha xe"},
	{"bai xe", "nha xe"},
	{"group chat", "nhom chat"},
	{"tik tok", "tiktok"},
	{"insta", "instagram"},
	{"face", "facebook"},
	{"mess", "messenger"},
	{"fb", "facebook"},
	{"zl", "zalo"},
	{"ig", "instagram"},
}

func CanonicalLocationKey(raw string) string {
	return canonicalLocationKeyNormalized(raw, false)
}

func canonicalLocationKeyNormalized(raw string, alreadyNormalized bool) string {
	var inlineBuf [128]byte
	buf := inlineBuf[:0]
	lastSpace := true

	for bytePos := 0; bytePos < len(raw); {
		ch := raw[bytePos]
		if ch < utf8.RuneSelf {
			lower := ch | 0x20
			if lower >= 'a' && lower <= 'z' {
				buf = append(buf, lower)
				lastSpace = false
			} else if ch >= '0' && ch <= '9' {
				buf = append(buf, ch)
				lastSpace = false
			} else if !lastSpace {
				buf = append(buf, ' ')
				lastSpace = true
			}
			bytePos++
			continue
		}
		if strByte, _, size := lookupVietnameseUTF8(raw, bytePos); size > 0 {
			buf = append(buf, strByte)
			lastSpace = false
			bytePos += size
			continue
		}
		curPos := bytePos
		r, size := utf8.DecodeRuneInString(raw[bytePos:])
		bytePos += size
		if _, strByte, ok := lookupVietnameseRune(r); ok {
			buf = append(buf, strByte)
			lastSpace = false
			continue
		}
		if !alreadyNormalized && !isKnownNFKCNormalNonVNRune(r) {
			if !isNFKCNormalFromOffset(raw, curPos) {
				return canonicalLocationKeyNormalized(norm.NFKC.String(raw), true)
			}
			alreadyNormalized = true
		}
		if isIgnoredInvisibleRune(r) {
			continue
		}
		r = foldConfusableRune(r)
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				buf = append(buf, byte(r+('a'-'A')))
				lastSpace = false
			} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				buf = append(buf, byte(r))
				lastSpace = false
			} else if !lastSpace {
				buf = append(buf, ' ')
				lastSpace = true
			}
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		r = StripVietnameseRune(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			buf = utf8.AppendRune(buf, r)
			lastSpace = false
		} else if !lastSpace {
			buf = append(buf, ' ')
			lastSpace = true
		}
	}

	if len(buf) > 0 && buf[len(buf)-1] == ' ' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) == 0 {
		return "unknown"
	}
	return canonicalizeLocationAliases(stripLeadingLocationPrepositions(string(buf)))
}

func stripLeadingLocationPrepositions(normalized string) string {
	current := normalized
	for range 2 {
		stripped := false
		for _, prefix := range locationLeadingPrepositions {
			if len(current) > len(prefix) && strings.HasPrefix(current, prefix) {
				rest := strings.TrimSpace(current[len(prefix):])
				if rest != "" {
					current = rest
					stripped = true
					break
				}
			}
		}
		if !stripped {
			break
		}
	}
	return current
}

func canonicalizeLocationAliases(normalized string) string {
	for _, alias := range locationAliases {
		if normalized == alias.prefix {
			return alias.replacement
		}
		if len(normalized) > len(alias.prefix) &&
			strings.HasPrefix(normalized, alias.prefix) &&
			normalized[len(alias.prefix)] == ' ' {
			return alias.replacement + normalized[len(alias.prefix):]
		}
	}
	return normalized
}

func isAccentedMunToken(raw string, span uint64, accentedToken string, hasAccented, lazyAccented bool) bool {
	if lazyAccented {
		if span&tokSpanNonASCII != 0 {
			var decBuf [128]byte
			return decodeAccentedTokenFromSpan(raw, span, &decBuf) == "mụn"
		}
		return false
	}
	return hasAccented && accentedToken == "mụn"
}

func canonicalizeTeencodeTokenWithHashKey(raw string, span uint64, accentedToken, strippedToken string, tokHash uint32, tokKey64 uint64, hasAccented, lazyAccented bool) (string, uint32, uint64) {
	switch tokKey64 {
	case teencodeKeyKo, teencodeKeyKhg, teencodeKeyKh, teencodeKeyHok, teencodeKeyK0:
		return "khong", teencodeHashKhong, teencodeKeyKhong
	case teencodeKeyDc, teencodeKeyDk, teencodeKeyDuok:
		return "duoc", teencodeHashDuoc, teencodeKeyDuoc
	case teencodeKeyMik, teencodeKeyMk, teencodeKeyMjh:
		return "minh", teencodeHashMinh, teencodeKeyMinh
	case teencodeKeyDag:
		return "dang", teencodeHashDang, teencodeKeyDang
	case teencodeKeyBjt, teencodeKeyBik:
		return "biet", teencodeHashBiet, teencodeKeyBiet
	case teencodeKeyMun:
		if !isAccentedMunToken(raw, span, accentedToken, hasAccented, lazyAccented) {
			return "muon", teencodeHashMuon, teencodeKeyMuon
		}
	}
	return strippedToken, tokHash, tokKey64
}

func canonicalizeTeencodeTokenWithHash(raw string, span uint64, accentedToken, strippedToken string, tokHash uint32, hasAccented, lazyAccented bool) (string, uint32) {
	tok, hash, _ := canonicalizeTeencodeTokenWithHashKey(raw, span, accentedToken, strippedToken, tokHash, packTokenKey64(strippedToken), hasAccented, lazyAccented)
	return tok, hash
}

func canonicalizeTeencodeToken(accentedToken, strippedToken string, hasAccented bool) string {
	switch strippedToken {
	case "ko", "khg", "kh", "hok", "k0":
		return "khong"
	case "dc", "dk", "duok":
		return "duoc"
	case "mik", "mk", "mjh":
		return "minh"
	case "dag":
		return "dang"
	case "bjt", "bik":
		return "biet"
	case "mun":
		if !hasAccented || accentedToken != "mụn" {
			return "muon"
		}
	}
	return strippedToken
}

func canonicalizeTeencodeInPlace(accented, tokens []string, hashes []uint32, keys []uint64) {
	hasAccented := len(accented) == len(tokens)
	hasHashes := len(hashes) == len(tokens)
	hasKeys := len(keys) == len(tokens)
	for idx, tok := range tokens {
		if len(tok) < 2 || len(tok) > 4 || uint32(tok[0]-'a') >= 26 || (teencodeFirstCharMask&(uint32(1)<<(tok[0]-'a'))) == 0 {
			continue
		}
		var h uint32
		if hasHashes {
			h = hashes[idx]
		}
		var key64 uint64
		if hasKeys {
			key64 = keys[idx]
		} else {
			key64 = packTokenKey64(tok)
		}
		var newTok string
		var newHash uint32
		var newKey uint64
		if key64 != teencodeKeyMun {
			newTok, newHash, newKey = canonicalizeTeencodeASCIIWithHashKey(tok, h, key64)
		} else if !hasAccented || accented[idx] != "mụn" {
			newTok, newHash, newKey = "muon", teencodeHashMuon, teencodeKeyMuon
		} else {
			continue
		}
		if newTok != tok {
			tokens[idx] = newTok
			if hasHashes {
				hashes[idx] = newHash
			}
			if hasKeys {
				keys[idx] = newKey
			}
		}
	}
}
