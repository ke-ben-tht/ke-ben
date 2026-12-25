package safety

import (
	"slices"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/text/unicode/norm"
)

var vietnameseToneTable = [12][6]rune{
	{'a', 'à', 'á', 'ả', 'ã', 'ạ'},
	{'â', 'ầ', 'ấ', 'ẩ', 'ẫ', 'ậ'},
	{'ă', 'ằ', 'ắ', 'ẳ', 'ẵ', 'ặ'},
	{'e', 'è', 'é', 'ẻ', 'ẽ', 'ẹ'},
	{'ê', 'ề', 'ế', 'ể', 'ễ', 'ệ'},
	{'i', 'ì', 'í', 'ỉ', 'ĩ', 'ị'},
	{'o', 'ò', 'ó', 'ỏ', 'õ', 'ọ'},
	{'ô', 'ồ', 'ố', 'ổ', 'ỗ', 'ộ'},
	{'ơ', 'ờ', 'ớ', 'ở', 'ỡ', 'ợ'},
	{'u', 'ù', 'ú', 'ủ', 'ũ', 'ụ'},
	{'ư', 'ừ', 'ứ', 'ử', 'ữ', 'ự'},
	{'y', 'ỳ', 'ý', 'ỷ', 'ỹ', 'ỵ'},
}

func vietnameseVowelRowIndex(r rune) int {
	switch r {
	case 'a':
		return 0
	case 'â':
		return 1
	case 'ă':
		return 2
	case 'e':
		return 3
	case 'ê':
		return 4
	case 'i':
		return 5
	case 'o':
		return 6
	case 'ô':
		return 7
	case 'ơ':
		return 8
	case 'u':
		return 9
	case 'ư':
		return 10
	case 'y':
		return 11
	default:
		return -1
	}
}

func applyVietnameseTone(r rune, tone int) (rune, bool) {
	rowIdx := vietnameseVowelRowIndex(r)
	if rowIdx < 0 || tone < 0 || tone >= 6 {
		return r, false
	}
	return vietnameseToneTable[rowIdx][tone], true
}

func decomposeVietnameseVowelTone(r rune) (rune, int, bool) {
	switch r {
	case 'a', 'e', 'i', 'o', 'u', 'y':
		return r, 0, true
	default:
		return lookupVietnameseVowelTone(r)
	}
}

func vietnameseTonePlacementAlt(word string) (string, bool) {
	runes := []rune(word)
	n := len(runes)
	if n < 2 {
		return "", false
	}
	base0, tone0, ok0 := decomposeVietnameseVowelTone(runes[n-2])
	base1, tone1, ok1 := decomposeVietnameseVowelTone(runes[n-1])
	if !ok0 || !ok1 {
		return "", false
	}
	isOpenDiphthong := (base0 == 'o' && (base1 == 'a' || base1 == 'e')) ||
		(base0 == 'u' && base1 == 'y' && !(n >= 3 && runes[n-3] == 'q'))
	if !isOpenDiphthong || (tone0 == 0) == (tone1 == 0) {
		return "", false
	}
	if tone0 != 0 {
		swapped1, ok := applyVietnameseTone(base1, tone0)
		if !ok {
			return "", false
		}
		runes[n-2] = base0
		runes[n-1] = swapped1
	} else {
		swapped0, ok := applyVietnameseTone(base0, tone1)
		if !ok {
			return "", false
		}
		runes[n-2] = swapped0
		runes[n-1] = base1
	}
	return string(runes), true
}

func expandVietnameseTonePlacementAlts(words []string) []string {
	if len(words) == 0 {
		return words
	}
	expanded := words
	copied := false
	for _, word := range words {
		alt, ok := vietnameseTonePlacementAlt(word)
		if !ok || slices.Contains(expanded, alt) {
			continue
		}
		if !copied {
			expanded = slices.Clone(words)
			copied = true
		}
		expanded = append(expanded, alt)
	}
	return expanded
}

func unsafeBytesToString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}

type vnRuneEntry struct {
	lower     rune
	utf8Bytes [3]byte
	utf8Len   uint8
	stripped  byte
}

type vnToneEntry struct {
	base rune
	tone uint8
}

var (
	vnLatinTable         [0x01B1 - 0x00C0]vnRuneEntry
	vnExtTable           [0x1EFA - 0x1EA0]vnRuneEntry
	vnLatinStripped      [0x01B1 - 0x00C0]byte
	vnExtStripped        [0x1EFA - 0x1EA0]byte
	vnLatinTone          [0x01B1 - 0x00C0]vnToneEntry
	vnExtTone            [0x1EFA - 0x1EA0]vnToneEntry
	vnUTF8TwoByte        [4 * 64]byte
	vnUTF8ThreeByte      [2 * 64]byte
	vnUTF8TwoByteEntry   [4 * 64]vnRuneEntry
	vnUTF8ThreeByteEntry [2 * 64]vnRuneEntry
)

var vnTablesInitialized = initVietnameseTables()

func initVietnameseTables() bool {
	register := func(stripped byte, runes string) {
		for _, r := range runes {
			lower := unicode.ToLower(r)
			var entry vnRuneEntry
			entry.lower = lower
			entry.utf8Len = uint8(utf8.EncodeRune(entry.utf8Bytes[:], lower))
			entry.stripped = stripped
			strippedFlag := stripped
			if r != lower {
				strippedFlag |= 0x80
			}
			if r >= 0x00C0 && r <= 0x01B0 {
				vnLatinTable[r-0x00C0] = entry
				vnLatinStripped[r-0x00C0] = strippedFlag
			} else if r >= 0x1EA0 && r <= 0x1EF9 {
				vnExtTable[r-0x1EA0] = entry
				vnExtStripped[r-0x1EA0] = strippedFlag
			}
			var utf8Buf [4]byte
			utf8Len := utf8.EncodeRune(utf8Buf[:], r)
			if utf8Len == 2 && utf8Buf[0] >= 0xC3 && utf8Buf[0] <= 0xC6 {
				slotIdx := (int(utf8Buf[0]-0xC3) << 6) | int(utf8Buf[1]&0x3F)
				vnUTF8TwoByte[slotIdx] = strippedFlag
				vnUTF8TwoByteEntry[slotIdx] = entry
			} else if utf8Len == 3 && utf8Buf[0] == 0xE1 && (utf8Buf[1] == 0xBA || utf8Buf[1] == 0xBB) {
				slotIdx := (int(utf8Buf[1]-0xBA) << 6) | int(utf8Buf[2]&0x3F)
				vnUTF8ThreeByte[slotIdx] = strippedFlag
				vnUTF8ThreeByteEntry[slotIdx] = entry
			}
		}
	}
	register('a', "àáạảãâầấậẩẫăằắặẳẵÀÁẠẢÃÂẦẤẬẨẪĂẰẮẶẲẴ")
	register('e', "èéẹẻẽêềếệểễÈÉẸẺẼÊỀẾỆỂỄ")
	register('i', "ìíịỉĩÌÍỊỈĨ")
	register('o', "òóọỏõôồốộổỗơờớợởỡÒÓỌỎÕÔỒỐỘỔỖƠỜỚỢỞỠ")
	register('u', "ùúụủũưừứựửữÙÚỤỦŨƯỪỨỰỬỮ")
	register('y', "ỳýỵỷỹỲÝỴỶỸ")
	register('d', "đĐ")
	for _, row := range vietnameseToneTable {
		baseVowel := row[0]
		for toneCode, vowelRune := range row {
			toneInfo := vnToneEntry{base: baseVowel, tone: uint8(toneCode)}
			if vowelRune >= 0x00C0 && vowelRune <= 0x01B0 {
				vnLatinTone[vowelRune-0x00C0] = toneInfo
			} else if vowelRune >= 0x1EA0 && vowelRune <= 0x1EF9 {
				vnExtTone[vowelRune-0x1EA0] = toneInfo
			}
		}
	}
	return true
}

func lookupVietnameseVowelTone(r rune) (rune, int, bool) {
	if r >= 0x00C0 && r <= 0x01B0 {
		entry := vnLatinTone[r-0x00C0]
		if entry.base != 0 {
			return entry.base, int(entry.tone), true
		}
		return 0, 0, false
	}
	if r >= 0x1EA0 && r <= 0x1EF9 {
		entry := vnExtTone[r-0x1EA0]
		if entry.base != 0 {
			return entry.base, int(entry.tone), true
		}
		return 0, 0, false
	}
	return 0, 0, false
}

func lookupVietnameseStripped(r rune) (byte, bool) {
	if r >= 0x00C0 && r <= 0x01B0 {
		stripped := vnLatinStripped[r-0x00C0]
		return stripped & 0x7f, stripped != 0
	}
	if r >= 0x1EA0 && r <= 0x1EF9 {
		stripped := vnExtStripped[r-0x1EA0]
		return stripped & 0x7f, stripped != 0
	}
	return 0, false
}

func lookupVietnameseStrippedCase(r rune) (byte, bool, bool) {
	if r >= 0x00C0 && r <= 0x01B0 {
		v := vnLatinStripped[r-0x00C0]
		return v & 0x7f, v >= 0x80, v != 0
	}
	if r >= 0x1EA0 && r <= 0x1EF9 {
		v := vnExtStripped[r-0x1EA0]
		return v & 0x7f, v >= 0x80, v != 0
	}
	return 0, false, false
}

func lookupVietnameseEntry(r rune) (vnRuneEntry, bool) {
	if r >= 0x00C0 && r <= 0x01B0 {
		entry := vnLatinTable[r-0x00C0]
		return entry, entry.stripped != 0
	}
	if r >= 0x1EA0 && r <= 0x1EF9 {
		entry := vnExtTable[r-0x1EA0]
		return entry, entry.stripped != 0
	}
	return vnRuneEntry{}, false
}

func lookupVietnameseRune(r rune) (rune, byte, bool) {
	entry, ok := lookupVietnameseEntry(r)
	if !ok {
		return 0, 0, false
	}
	return entry.lower, entry.stripped, true
}

func lookupVietnameseUTF8(s string, pos int) (byte, bool, int) {
	b0 := s[pos]
	if uint8(b0-0xC3) <= 3 && pos+1 < len(s) {
		b1 := s[pos+1]
		if b1&0xC0 == 0x80 {
			if packed := vnUTF8TwoByte[(uint(b0-0xC3)<<6)|uint(b1&0x3F)]; packed != 0 {
				return packed & 0x7f, packed >= 0x80, 2
			}
		}
		return 0, false, 0
	}
	if b0 == 0xE1 && pos+2 < len(s) {
		b1 := s[pos+1]
		b2 := s[pos+2]
		if uint8(b1-0xBA) <= 1 && b2&0xC0 == 0x80 {
			if packed := vnUTF8ThreeByte[(uint(b1-0xBA)<<6)|uint(b2&0x3F)]; packed != 0 {
				return packed & 0x7f, packed >= 0x80, 3
			}
		}
	}
	return 0, false, 0
}

func lookupVietnameseUTF8Entry(s string, pos int) (vnRuneEntry, int) {
	b0 := s[pos]
	if uint8(b0-0xC3) <= 3 && pos+1 < len(s) {
		b1 := s[pos+1]
		if b1&0xC0 == 0x80 {
			entry := vnUTF8TwoByteEntry[(uint(b0-0xC3)<<6)|uint(b1&0x3F)]
			if entry.stripped != 0 {
				return entry, 2
			}
		}
	} else if b0 == 0xE1 && pos+2 < len(s) {
		b1 := s[pos+1]
		if uint8(b1-0xBA) <= 1 && s[pos+2]&0xC0 == 0x80 {
			entry := vnUTF8ThreeByteEntry[(uint(b1-0xBA)<<6)|uint(s[pos+2]&0x3F)]
			if entry.stripped != 0 {
				return entry, 3
			}
		}
	}
	return vnRuneEntry{}, 0
}

func isKnownNFKCNormalNonVNRune(r rune) bool {
	if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) || (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0x1F1E6 && r <= 0x1F1FF) {
		return true
	}
	switch r {
	case '–', '—', '‘', '’', '“', '”', '•', '·', '₫', '\u200D',
		'«', '»', '€', '£', '¥', '×', '÷', '±', '°', '©', '®', '→', '←', '↑', '↓':
		return true
	default:
		return false
	}
}

func isKnownNFKCNormalRune(r rune) bool {
	if _, _, ok := lookupVietnameseRune(r); ok {
		return true
	}
	return isKnownNFKCNormalNonVNRune(r)
}

func isNFKCNormalFromOffset(raw string, offset int) bool {
	start := offset
	if start > 0 {
		_, prevSize := utf8.DecodeLastRuneInString(raw[:start])
		if prevSize > 0 {
			start -= prevSize
		}
	}
	return norm.NFKC.IsNormalString(raw[start:])
}

func normalizeCompatibilityText(raw string) string {
	if raw == "" {
		return raw
	}
	for i := 0; i < len(raw); {
		if raw[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[i:])
		if isKnownNFKCNormalRune(r) {
			i += size
			continue
		}
		if isNFKCNormalFromOffset(raw, i) {
			return raw
		}
		return norm.NFKC.String(raw)
	}
	return raw
}

func isIgnoredInvisibleRune(r rune) bool {
	if r < utf8.RuneSelf {
		return false
	}
	if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Me, r) {
		return true
	}
	switch {
	case r >= '\uFE00' && r <= '\uFE0F':
		return true
	case r >= '\U000E0100' && r <= '\U000E01EF':
		return true
	case r == '\u034F' || r == '\u115F' || r == '\u1160' || r == '\u17B4' || r == '\u17B5' ||
		r == '\u180E' || r == '\u2800' || r == '\u3164' || r == '\uFFA0':
		return true
	default:
		return false
	}
}

func IsVisuallyBlankText(raw string) bool {
	for _, r := range raw {
		if unicode.IsSpace(r) || isIgnoredInvisibleRune(r) || unicode.Is(unicode.Mn, r) {
			continue
		}
		return false
	}
	return true
}

func vietnameseCombiningMarkBit(r rune) uint8 {
	switch r {
	case '\u0300':
		return 1 << 0
	case '\u0301':
		return 1 << 1
	case '\u0302':
		return 1 << 2
	case '\u0303':
		return 1 << 3
	case '\u0306':
		return 1 << 4
	case '\u0309':
		return 1 << 5
	case '\u031b':
		return 1 << 6
	case '\u0323':
		return 1 << 7
	default:
		return 0
	}
}

func isVietnameseCombiningMark(r rune) bool {
	return vietnameseCombiningMarkBit(r) != 0
}

func stripCombiningMarksPreserveCase(r rune) (rune, bool) {
	var encoded [utf8.UTFMax]byte
	encodedLen := utf8.EncodeRune(encoded[:], r)
	var decomposedBuf [32]byte
	decomposed := norm.NFD.Append(decomposedBuf[:0], encoded[:encodedLen]...)
	var base rune
	hasMark := false
	for idx := 0; idx < len(decomposed); {
		decomposedRune, size := utf8.DecodeRune(decomposed[idx:])
		idx += size
		if unicode.Is(unicode.Mn, decomposedRune) || unicode.Is(unicode.Me, decomposedRune) {
			hasMark = true
			continue
		}
		if base != 0 {
			return 0, false
		}
		base = decomposedRune
	}
	if !hasMark || base == 0 {
		return 0, false
	}
	return base, true
}

func stripLatinDiacriticRune(r rune) (rune, bool) {
	base, ok := stripCombiningMarksPreserveCase(r)
	if !ok {
		return 0, false
	}
	return unicode.ToLower(base), true
}

func foldConfusableRune(r rune) rune {
	if r < utf8.RuneSelf {
		return r
	}
	if folded := foldConfusableDirect(r); folded != r {
		return folded
	}
	if unicode.Is(unicode.Cyrillic, r) || unicode.Is(unicode.Greek, r) {
		if base, ok := stripCombiningMarksPreserveCase(r); ok {
			if folded := foldConfusableDirect(base); folded != base {
				return folded
			}
		}
	}
	return r
}

func foldConfusableDirect(r rune) rune {
	if r >= '\uFF01' && r <= '\uFF5E' {
		return r - 0xFEE0
	}
	if r >= 0x1F130 && r <= 0x1F149 {
		return 'a' + (r - 0x1F130)
	}
	if r >= 0x1F150 && r <= 0x1F169 {
		return 'a' + (r - 0x1F150)
	}
	if r >= 0x1F170 && r <= 0x1F189 {
		return 'a' + (r - 0x1F170)
	}
	if r >= 0x1F1E6 && r <= 0x1F1FF {
		return 'a' + (r - 0x1F1E6)
	}
	switch r {
	case 'а', 'А', 'α', 'Α', 'ᴀ', 'ɑ', 'Ɑ', 'Ꭺ':
		return 'a'
	case 'в', 'В', 'β', 'Β', 'ʙ', 'ɓ', 'ƀ', 'Ƀ', 'Ᏼ':
		return 'b'
	case 'с', 'С', 'ᴄ', '¢', 'ƈ', 'Ꮯ':
		return 'c'
	case 'ԁ', 'Ԁ', 'ᴅ', 'ð', 'Ð', 'ď', 'Ď', 'ɗ', 'ɖ', 'Ꭰ':
		return 'd'
	case 'ђ', 'Ђ', '₫':
		return 'đ'
	case 'е', 'Е', 'ε', 'Ε', 'ᴇ', '€', 'ɛ', 'Ɛ', 'Ꭼ':
		return 'e'
	case 'ꜰ', 'ƒ', 'Ƒ':
		return 'f'
	case 'ɡ', 'ɢ', 'ǥ', 'Ǥ', 'ց':
		return 'g'
	case 'н', 'Н', 'Η', 'һ', 'Һ', 'ʜ', 'ɦ', 'ħ', 'Ħ', 'հ', 'Ꮋ':
		return 'h'
	case 'і', 'І', 'ι', 'Ι', 'ı', 'İ', 'ɪ', 'ɩ', 'ɨ', 'Ɨ', 'Ꭵ':
		return 'i'
	case 'ј', 'Ј', 'ᴊ', 'ȷ':
		return 'j'
	case 'к', 'К', 'κ', 'Κ', 'ᴋ', 'ƙ', 'Ꮶ':
		return 'k'
	case 'ʟ', 'ł', 'Ł', 'ӏ', 'Ӏ', 'ɭ', 'Ꮮ':
		return 'l'
	case 'м', 'М', 'Μ', 'ᴍ', 'ɱ', 'Ꮇ':
		return 'm'
	case 'Ν', 'ո', 'ɴ', 'ɳ', 'ɲ':
		return 'n'
	case 'о', 'О', 'ο', 'Ο', 'ᴏ', 'ø', 'Ø', 'օ', 'Օ', 'ɵ', 'ɔ', 'Ɔ', 'ө', 'Ө':
		return 'o'
	case 'р', 'Р', 'ρ', 'Ρ', 'ᴘ', 'Ꮲ':
		return 'p'
	case 'ԛ':
		return 'q'
	case 'ʀ', 'ɾ', 'Ꭱ':
		return 'r'
	case 'ѕ', 'Ѕ', 'ꜱ', 'ʂ', 'Ꮪ':
		return 's'
	case 'т', 'Т', 'τ', 'Τ', 'ᴛ', 'ŧ', 'Ŧ', 'ƭ', 'Ƭ', 'ʈ', 'Ʈ', 'Ꭲ':
		return 't'
	case 'ᴜ', 'ս', 'ʉ', 'Ʉ':
		return 'u'
	case 'ν', 'ѵ', 'Ѵ', 'ᴠ', 'ʋ', 'Ꮩ':
		return 'v'
	case 'ԝ', 'Ԝ', 'ᴡ', 'Ꮃ':
		return 'w'
	case 'х', 'Х', 'χ', 'Χ':
		return 'x'
	case 'у', 'У', 'υ', 'Υ', 'ʏ', 'ү', 'Ү':
		return 'y'
	case 'Ζ', 'ᴢ', 'ʐ', 'ƶ', 'Ƶ', 'Ꮓ':
		return 'z'
	default:
		return r
	}
}

func appendSpaceTokens(dst []string, text string) []string {
	if len(text) == 0 {
		return dst[:0]
	}
	tokens := dst[:0]
	start := -1
	for idx := 0; idx < len(text); idx++ {
		if text[idx] == ' ' {
			if start >= 0 {
				tokens = append(tokens, text[start:idx])
				start = -1
			}
		} else if start < 0 {
			start = idx
		}
	}
	if start >= 0 {
		tokens = append(tokens, text[start:])
	}
	return tokens
}

func composeVietnameseNFC(s string) string {
	return composeVietnameseNFCInto(nil, s)
}

func composeVietnameseNFCInto(ws *scanWorkspace, s string) string {
	var byteStack [64]byte
	buf := byteStack[:0]
	if len(s) > len(byteStack) {
		buf = make([]byte, 0, len(s))
	}
	return ws.appendArenaString(composeVietnameseNFCBytes(s, buf))
}

func composeVietnameseNFCBytes(s string, buf []byte) []byte {
	for i := 0; i < len(s); {
		base, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if unicode.Is(unicode.Mn, base) {
			continue
		}
		if i >= len(s) || s[i] < utf8.RuneSelf {
			buf = utf8.AppendRune(buf, base)
			continue
		}
		firstMark, firstSize := utf8.DecodeRuneInString(s[i:])
		if !unicode.Is(unicode.Mn, firstMark) {
			buf = utf8.AppendRune(buf, base)
			continue
		}

		stem, shape, tone := splitVietnameseBase(base)
		i += firstSize
		if stem != 0 {
			switch firstMark {
			case '\u0302':
				if shape == 0 && (stem == 'a' || stem == 'e' || stem == 'o') {
					shape = '^'
				}
			case '\u0306':
				if shape == 0 && stem == 'a' {
					shape = '('
				}
			case '\u031b':
				if shape == 0 && (stem == 'o' || stem == 'u') {
					shape = '+'
				}
			case '\u0300':
				if tone == 0 {
					tone = 1
				}
			case '\u0301':
				if tone == 0 {
					tone = 2
				}
			case '\u0309':
				if tone == 0 {
					tone = 3
				}
			case '\u0303':
				if tone == 0 {
					tone = 4
				}
			case '\u0323':
				if tone == 0 {
					tone = 5
				}
			}
		}
		for i < len(s) && s[i] >= utf8.RuneSelf {
			m, mSize := utf8.DecodeRuneInString(s[i:])
			if !unicode.Is(unicode.Mn, m) {
				break
			}
			i += mSize
			if stem == 0 {
				continue
			}
			switch m {
			case '\u0302':
				if shape == 0 && (stem == 'a' || stem == 'e' || stem == 'o') {
					shape = '^'
				}
			case '\u0306':
				if shape == 0 && stem == 'a' {
					shape = '('
				}
			case '\u031b':
				if shape == 0 && (stem == 'o' || stem == 'u') {
					shape = '+'
				}
			case '\u0300':
				if tone == 0 {
					tone = 1
				}
			case '\u0301':
				if tone == 0 {
					tone = 2
				}
			case '\u0309':
				if tone == 0 {
					tone = 3
				}
			case '\u0303':
				if tone == 0 {
					tone = 4
				}
			case '\u0323':
				if tone == 0 {
					tone = 5
				}
			}
		}

		if stem == 0 {
			buf = utf8.AppendRune(buf, base)
			continue
		}
		shaped := applyVietnameseShape(stem, shape)
		if toned, ok := applyVietnameseTone(shaped, tone); ok {
			buf = utf8.AppendRune(buf, toned)
		} else {
			buf = utf8.AppendRune(buf, base)
		}
	}
	return buf
}

func splitVietnameseBase(r rune) (rune, byte, int) {
	switch r {
	case 'a', 'e', 'i', 'o', 'u', 'y':
		return r, 0, 0
	case 'â':
		return 'a', '^', 0
	case 'ă':
		return 'a', '(', 0
	case 'ê':
		return 'e', '^', 0
	case 'ô':
		return 'o', '^', 0
	case 'ơ':
		return 'o', '+', 0
	case 'ư':
		return 'u', '+', 0
	case 'à':
		return 'a', 0, 1
	case 'á':
		return 'a', 0, 2
	case 'ả':
		return 'a', 0, 3
	case 'ã':
		return 'a', 0, 4
	case 'ạ':
		return 'a', 0, 5
	case 'è':
		return 'e', 0, 1
	case 'é':
		return 'e', 0, 2
	case 'ẻ':
		return 'e', 0, 3
	case 'ẽ':
		return 'e', 0, 4
	case 'ẹ':
		return 'e', 0, 5
	case 'ì':
		return 'i', 0, 1
	case 'í':
		return 'i', 0, 2
	case 'ỉ':
		return 'i', 0, 3
	case 'ĩ':
		return 'i', 0, 4
	case 'ị':
		return 'i', 0, 5
	case 'ò':
		return 'o', 0, 1
	case 'ó':
		return 'o', 0, 2
	case 'ỏ':
		return 'o', 0, 3
	case 'õ':
		return 'o', 0, 4
	case 'ọ':
		return 'o', 0, 5
	case 'ù':
		return 'u', 0, 1
	case 'ú':
		return 'u', 0, 2
	case 'ủ':
		return 'u', 0, 3
	case 'ũ':
		return 'u', 0, 4
	case 'ụ':
		return 'u', 0, 5
	case 'ỳ':
		return 'y', 0, 1
	case 'ý':
		return 'y', 0, 2
	case 'ỷ':
		return 'y', 0, 3
	case 'ỹ':
		return 'y', 0, 4
	case 'ỵ':
		return 'y', 0, 5
	default:
		return 0, 0, 0
	}
}

func growByteSlice(buf []byte, used, need int) []byte {
	if need <= cap(buf) {
		return buf[:cap(buf)]
	}
	grown := make([]byte, max(len(buf)*2, need))
	copy(grown, buf[:used])
	return grown
}

func applyVietnameseShape(stem rune, shape byte) rune {
	switch {
	case shape == 0:
		return stem
	case stem == 'a' && shape == '^':
		return 'â'
	case stem == 'a' && shape == '(':
		return 'ă'
	case stem == 'e' && shape == '^':
		return 'ê'
	case stem == 'o' && shape == '^':
		return 'ô'
	case stem == 'o' && shape == '+':
		return 'ơ'
	case stem == 'u' && shape == '+':
		return 'ư'
	default:
		return stem
	}
}

func StripVietnameseRune(r rune) rune {
	if _, strByte, ok := lookupVietnameseRune(r); ok {
		return rune(strByte)
	}
	if r >= utf8.RuneSelf && unicode.Is(unicode.Latin, r) {
		if base, ok := stripLatinDiacriticRune(r); ok {
			return base
		}
	}
	return unicode.ToLower(r)
}
