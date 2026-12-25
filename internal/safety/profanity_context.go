package safety

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	profUnconditional uint8 = iota + 1
	profUnconditionalNoLeet
	profAccentedWord
	profAccentedWordOrLeet
	profGuardedPage0
	profGuardedPage1
	profGuardedPage2
	profGuardedPage3
	profGuardedPage4
	profGuardedPage5
	profGuardedPage6
	profContextDM
	profContextVL
	profContextConDi
	profContextCac
	profContextChich
	profContextChit
	profContextDai
	profContextLon
	profContextBacKy
	profContextNamKy
	profContextTrungKy
	profContextBaQue
	profContextDogInsult
	profContextNgu
	profContextTinhDuc
	profContextChoiTarget
	profContextThot
	profContextLamTinh
	profContextChoiTapThe
	profContextCBM
	profContextRegionalDog
	profContextVuiVe
	profContextChoiDirectPerson
)

const (
	splitTargetAccented uint8 = 1 << 0
	splitTargetASCII    uint8 = 1 << 1
)

type splitSetSlot struct {
	key64   uint64
	hashLen uint32
	flags   uint8
	_       [3]byte
}

type splitStringSet struct {
	bloom     [64]uint64
	tableMask uint32
	arena     string
	table     []splitSetSlot
}

func buildSplitStringSet(entries map[string]uint8) splitStringSet {
	tableSize := 16
	for tableSize < len(entries)*2 {
		tableSize <<= 1
	}
	tableMask := uint32(tableSize - 1)
	table := make([]splitSetSlot, tableSize)
	var bloom [64]uint64
	var arena strings.Builder
	for tok, flags := range entries {
		tokLen := len(tok)
		hash, key64 := hashAndKeyToken(tok)
		if tokLen > 8 {
			key64 = uint64(arena.Len())
			arena.WriteString(tok)
		}
		wordIdx := (hash >> 12) & 63
		bitMask := (uint64(1) << (hash & 63)) | (uint64(1) << ((hash >> 6) & 63))
		bloom[wordIdx] |= bitMask
		idx := hash & tableMask
		for table[idx].flags != 0 {
			idx = (idx + 1) & tableMask
		}
		table[idx] = splitSetSlot{
			key64:   key64,
			hashLen: (hash &^ 0xff) | uint32(tokLen),
			flags:   flags,
		}
	}
	return splitStringSet{
		bloom:     bloom,
		tableMask: tableMask,
		arena:     arena.String(),
		table:     table,
	}
}

func (s *splitStringSet) mayContain(hash uint32) bool {
	bitMask := (uint64(1) << (hash & 63)) | (uint64(1) << ((hash >> 6) & 63))
	return s.bloom[(hash>>12)&63]&bitMask == bitMask
}

func (s *splitStringSet) lookup(tok string, hash uint32, key64 uint64) uint8 {
	if !s.mayContain(hash) {
		return 0
	}
	return s.lookupSlow(tok, hash, key64)
}

func (s *splitStringSet) lookupSlow(tok string, hash uint32, key64 uint64) uint8 {
	table := s.table
	mask := s.tableMask
	_ = table[mask]
	if key64 != 0 {
		for idx := hash & mask; ; idx = (idx + 1) & mask {
			slot := table[idx]
			if slot.flags == 0 {
				return 0
			}
			if slot.key64 == key64 && uint8(slot.hashLen) <= 8 {
				return slot.flags
			}
		}
	}
	tokLen := len(tok)
	wantHashLen := (hash &^ 0xff) | uint32(tokLen)
	arena := s.arena
	for idx := hash & mask; ; idx = (idx + 1) & mask {
		slot := table[idx]
		if slot.flags == 0 {
			return 0
		}
		if slot.hashLen == wantHashLen {
			start := int(slot.key64)
			if arena[start:start+tokLen] == tok {
				return slot.flags
			}
		}
	}
}

var (
	profGuards                   []homographGuard
	profAccentedWordGroups       [][]string
	profanityAutomaton           *TokenAutomaton
	censoredProfanityBucket      = buildCensoredProfanityBuckets()
	censoredProfanityPhraseTable = buildCensoredProfanityPhraseBuckets()
	splitSinglePrefixSet         splitStringSet
	splitSingleTargetSet         splitStringSet
	splitAnyPrefixSet            splitStringSet
	mergedCompoundAC             *mergedCompoundDFA
	accentedCompoundAC           *compoundSubstringAC
)

func init() {
	var profVocab []string
	profanityAutomaton, profVocab = buildProfanityAutomaton()
	splitSinglePrefixSet, splitSingleTargetSet, splitAnyPrefixSet = buildSplitWordSets(profVocab)
	expandedAccented := expandVietnameseTonePlacementAlts(unambiguousAccentedSubstrings)
	strippedAccented := make([]string, 0, len(expandedAccented))
	for _, s := range expandedAccented {
		strippedAccented = append(strippedAccented, stripProfanitySpecToken(s))
	}
	mergedCompoundAC = buildMergedCompoundDFA(
		unambiguousASCIICompoundSubstrings,
		strippedAccented,
		[]string{"backy", "bucky", "namky", "pussy"},
	)
	accentedCompoundAC = buildCompoundSubstringAC(expandedAccented)
}

func buildCensoredProfanityPhraseBuckets() [128][]censoredProfanityPhrase {
	var buckets [128][]censoredProfanityPhrase
	for _, phrase := range censoredProfanityPhrases {
		if len(phrase.first) > 0 && phrase.first[0] < 128 {
			buckets[phrase.first[0]] = append(buckets[phrase.first[0]], phrase)
		}
	}
	return buckets
}

func buildSplitWordSets(profVocab []string) (splitStringSet, splitStringSet, splitStringSet) {
	prefixes := make(map[string]uint8, 256)
	targets := make(map[string]uint8, 128)
	anyPrefixes := make(map[string]uint8, 512)
	register := func(w string, flag uint8) {
		if !profanityAutomaton.HasToken(w) {
			return
		}
		targets[w] |= flag
		for p := 1; p < len(w); p++ {
			anyPrefixes[w[:p]] = 1
			if p >= 2 {
				prefixes[w[:p]] = 1
			}
		}
	}
	accentedSingleWords := []string{
		"lồn", "cặc", "cặt", "cằc", "cặk", "cặz",
		"địt", "địk", "địc", "đỵt", "đỵk", "đỵc",
		"đéo", "đếch", "đệch", "đụ", "đĩ", "đỹ", "đỉ",
		"buồi", "bòi", "cứt", "kứt", "chịch", "điếm",
		"nồn", "nòl", "lồl", "lồz", "lỗn", "phắc",
	}
	asciiSingleWords := []string{
		"fuck", "fucks", "fucking", "fuckin", "fucker", "fuckers", "fucked",
		"fuckoff", "fuckyou", "fuckface", "fuckhead", "dumbfuck",
		"motherfucker", "motherfuckers", "motherfucking",
		"shit", "shits", "shitty", "shithead", "bullshit",
		"bitch", "bitches", "bitching", "biotch", "biatch", "beyotch",
		"cunt", "cunts", "dick", "dicks", "dickhead", "cock", "cocks", "cocksucker",
		"pussy", "pussies", "slut", "sluts", "whore", "whores", "bastard",
		"nigger", "nigga", "faggot", "faggots", "retard", "retarded",
		"asshole", "dumbass", "jackass", "blowjob", "handjob", "hentai", "pornhub",
		"vcl", "vkl", "dcm", "dkm", "dcmm", "dkmm", "dmcs", "dmm", "cmm", "clm", "cbm", "kys", "stfu", "gtfo", "wtf", "omfg",
		"loz", "lozl", "noz", "nol", "cak", "kac", "kec", "cec",
		"djt", "dyt", "fck", "fuk", "fvck", "phuck", "buol", "buoz", "buoj",
	}
	for _, w := range accentedSingleWords {
		register(stripProfanitySpecToken(w), splitTargetAccented)
	}
	for _, w := range asciiSingleWords {
		register(w, splitTargetASCII)
	}
	for _, w := range profVocab {
		if len(w) < 2 || (len(w) > 4 && w != "trung" && w != "thang") || !isAllASCIILower(w) {
			continue
		}
		for p := 1; p < len(w); p++ {
			anyPrefixes[w[:p]] = 1
		}
	}
	return buildSplitStringSet(prefixes), buildSplitStringSet(targets), buildSplitStringSet(anyPrefixes)
}

func stripProfanitySpecToken(tok string) string {
	var b strings.Builder
	b.Grow(len(tok))
	for _, r := range tok {
		if r == 'đ' || r == 'Đ' {
			b.WriteByte('d')
			continue
		}
		b.WriteRune(StripVietnameseRune(r))
	}
	return b.String()
}

func parseProfanityPhraseSpec(spec string, requireAnyDiacritics bool) ([]string, homographGuard) {
	fields := strings.Fields(spec)
	rules := make([]tokenAccentRule, len(fields))
	patterns := []string{""}
	for idx, field := range fields {
		var tokAlts []string
		if strings.HasPrefix(field, "?") {
			rules[idx] = tokenAccentRule{wildcardAccent: true}
			tokAlts = []string{stripProfanitySpecToken(field[1:])}
		} else {
			reqAccent := false
			if strings.HasPrefix(field, "!") {
				reqAccent = true
				field = field[1:]
			}
			alts := expandVietnameseTonePlacementAlts(strings.Split(field, "|"))
			rules[idx] = tokenAccentRule{
				allowed:       alts,
				requireAccent: reqAccent,
			}
			for _, alt := range alts {
				s := stripProfanitySpecToken(alt)
				if !slices.Contains(tokAlts, s) {
					tokAlts = append(tokAlts, s)
				}
			}
		}
		sep := ""
		if idx > 0 {
			sep = " "
		}
		if len(tokAlts) == 1 {
			for i := range patterns {
				patterns[i] += sep + tokAlts[0]
			}
		} else {
			expanded := make([]string, 0, len(patterns)*len(tokAlts))
			for _, base := range patterns {
				for _, alt := range tokAlts {
					expanded = append(expanded, base+sep+alt)
				}
			}
			patterns = expanded
		}
	}
	return patterns, homographGuard{
		rules:                rules,
		requireAnyDiacritics: requireAnyDiacritics,
	}
}

func buildProfanityAutomaton() (*TokenAutomaton, []string) {
	b := NewAutomatonBuilder()
	guards := make([]homographGuard, 1, 256)
	accentedGroups := make([][]string, 1, 64)
	accentedStrippedIdx := make(map[string]uint8, 64)
	accentedStrippedKind := make(map[string]uint8, 64)

	addUnconditional := func(patterns []string) {
		for _, p := range patterns {
			b.Add(p, profUnconditional, 0, 1)
		}
	}
	addUnconditionalNoLeet := func(patterns []string) {
		for _, p := range patterns {
			b.Add(p, profUnconditionalNoLeet, 0, 1)
		}
	}
	addAccentedWords := func(words []string, allowLeet bool) {
		kind := profAccentedWord
		if allowLeet {
			kind = profAccentedWordOrLeet
		}
		for _, w := range expandVietnameseTonePlacementAlts(words) {
			stripped := stripProfanitySpecToken(w)
			if groupIdx, exists := accentedStrippedIdx[stripped]; exists {
				if accentedStrippedKind[stripped] != kind {
					panic("safety: conflicting accented word kind for " + stripped)
				}
				if !slices.Contains(accentedGroups[groupIdx], w) {
					accentedGroups[groupIdx] = append(accentedGroups[groupIdx], w)
				}
				continue
			}
			if len(accentedGroups) > math.MaxUint8 {
				panic("safety: accented word groups exceed uint8 limit")
			}
			groupIdx := uint8(len(accentedGroups))
			accentedGroups = append(accentedGroups, []string{w})
			accentedStrippedIdx[stripped] = groupIdx
			accentedStrippedKind[stripped] = kind
			b.Add(stripped, kind, groupIdx, 1)
		}
	}
	addGuardedSpec := func(spec string, requireAnyDiacritics bool) {
		patterns, guard := parseProfanityPhraseSpec(spec, requireAnyDiacritics)
		guardIdx := len(guards)
		if guardIdx >= 1792 {
			panic("safety: profanity guards exceed 1792 limit")
		}
		guards = append(guards, guard)
		for _, pattern := range patterns {
			b.Add(pattern, profGuardedPage0+uint8(guardIdx>>8), uint8(guardIdx&0xff), 1)
		}
	}
	addPhrases := func(specs []string) {
		for _, spec := range specs {
			addGuardedSpec(spec, false)
		}
	}
	addStrictPhrases := func(specs []string) {
		for _, spec := range specs {
			addGuardedSpec(spec, true)
		}
	}

	addContextPhrase := func(spec string, kind uint8) {
		patterns, guard := parseProfanityPhraseSpec(spec, false)
		if len(guards) > math.MaxUint8 {
			panic("safety: context profanity guards exceed uint8 limit")
		}
		guardID := uint8(len(guards))
		guards = append(guards, guard)
		for _, pattern := range patterns {
			b.Add(pattern, kind, guardID, 1)
		}
	}
	addStrictContextPhrase := func(spec string, kind uint8) {
		patterns, guard := parseProfanityPhraseSpec(spec, true)
		if len(guards) > math.MaxUint8 {
			panic("safety: context profanity guards exceed uint8 limit")
		}
		guardID := uint8(len(guards))
		guards = append(guards, guard)
		for _, pattern := range patterns {
			b.Add(pattern, kind, guardID, 1)
		}
	}

	addContextPhrase("con đĩ", profContextConDi)
	addContextPhrase("bắc|băc|bấc kỳ|kỷ", profContextBacKy)
	addContextPhrase("bắc|băc|bấc kì|kỉ", profContextBacKy)
	addContextPhrase("nam kỳ|kỷ", profContextNamKy)
	addContextPhrase("nam kì|kỉ", profContextNamKy)
	addContextPhrase("trung kỳ|kỷ", profContextTrungKy)
	addContextPhrase("trung kì|kỉ", profContextTrungKy)
	addContextPhrase("3 que", profContextBaQue)
	addContextPhrase("ba que", profContextBaQue)
	for _, spec := range []string{"là con chó", "là chó", "giống con chó", "giống chó", "như con chó", "như chó"} {
		addContextPhrase(spec, profContextDogInsult)
	}
	addContextPhrase("ngu", profContextNgu)
	addContextPhrase("tình dục", profContextTinhDuc)
	addStrictContextPhrase("làm !tình", profContextLamTinh)
	addStrictContextPhrase("chơi !tập !thể", profContextChoiTapThe)

	for _, target := range profanityChoiTargets {
		addContextPhrase("chơi "+target, profContextChoiTarget)
	}
	for _, target := range profanityChoiDirectTargets {
		addContextPhrase("chơi "+target, profContextChoiDirectPerson)
	}
	for _, spec := range []string{"chó miền bắc", "chó miền nam", "chó miền trung"} {
		addContextPhrase(spec, profContextRegionalDog)
	}
	for _, spec := range []string{
		"đi vui vẻ với mình",
		"đi vui vẻ với anh",
		"đi vui vẻ với a",
		"đi vui vẻ với em",
		"đi vui vẻ với e",
		"đi vui vẻ với bạn",
		"đi vui vẻ với bn",
		"đi vui vẻ với tao",
		"đi vui vẻ với t",
		"đi vui vẻ với tôi",
		"đi vui vẻ với cậu",
		"đi vui vẻ với chú",
		"đi vui vẻ với bác",
		"đi vui vẻ với m",
		"đi vui vẻ với nhau",
		"đi vui vẻ không",
		"đi vui vẻ ko",
		"đi vui vẻ k",
	} {
		addContextPhrase(spec, profContextVuiVe)
	}

	addUnconditional(profanityUnconditionalWords)
	addUnconditionalNoLeet(profanityUnconditionalNoLeetWords)
	addAccentedWords(profanityAccentedLeetWords, true)
	addAccentedWords(profanityAccentedStrictWords, false)
	addPhrases(profanityGuardedPhrases)
	addStrictPhrases(profanityStrictPhrases)

	b.Add("dm", profContextDM, 0, 1)
	b.Add("vl", profContextVL, 0, 1)
	b.Add("cbm", profContextCBM, 0, 1)
	b.Add("cac", profContextCac, 0, 1)
	b.Add("chich", profContextChich, 0, 1)
	b.Add("chit", profContextChit, 0, 1)
	b.Add("dai", profContextDai, 0, 1)
	b.Add("lon", profContextLon, 0, 1)
	b.Add("thot", profContextThot, 0, 1)

	profGuards = guards
	profAccentedWordGroups = accentedGroups
	return b.Build(), b.vocabList
}

func matchesProfanityGuardView(acc accentedView, startPos, endPos, guardIdx int) bool {
	if guardIdx >= len(profGuards) {
		return true
	}
	guard := profGuards[guardIdx]
	if !acc.checkAccented || acc.len() <= endPos || endPos-startPos+1 != len(guard.rules) {
		return !guard.requireAnyDiacritics
	}
	anyDiacritics := false
	for pos := startPos; pos <= endPos; pos++ {
		if acc.hasDiacriticsAt(pos) {
			anyDiacritics = true
			break
		}
	}
	if !anyDiacritics {
		return !guard.requireAnyDiacritics
	}
	var tokBuf [128]byte
	for offset, rule := range guard.rules {
		if rule.wildcardAccent {
			continue
		}
		pos := startPos + offset
		if acc.hasDiacriticsAt(pos) {
			tok := acc.tokenAt(pos, &tokBuf)
			matched := false
			for _, allowed := range rule.allowed {
				if tok == allowed {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		} else if rule.requireAccent {
			return false
		}
	}
	return true
}

func matchesAccentedProfanityWordView(acc accentedView, pos int, groupIdx uint8) bool {
	if !acc.checkAccented || !acc.hasDiacriticsAt(pos) || int(groupIdx) >= len(profAccentedWordGroups) {
		return false
	}
	var tokBuf [128]byte
	tok := acc.tokenAt(pos, &tokBuf)
	tokLen := len(tok)
	for _, candidate := range profAccentedWordGroups[groupIdx] {
		if len(candidate) == tokLen && tok == candidate {
			return true
		}
	}
	return false
}

func isAllASCIIDigits(tok string) bool {
	if len(tok) == 0 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return false
		}
	}
	return true
}

func isMessagingDMContextView(acc accentedView, tokens []string, pos int) (bool, int, int) {
	hasDiacritics := acc.checkAccented && acc.hasDiacriticsAt(pos)
	if hasDiacritics {
		var decBuf [128]byte
		if acc.tokenAt(pos, &decBuf) == "đm" {
			return false, pos, pos
		}
	}
	if pos > 0 {
		prev := tokens[pos-1]
		if !hasDiacritics && isAllASCIIDigits(prev) {
			return true, pos - 1, pos
		}
		switch prev {
		case "nhan", "gui", "check", "rep", "ib", "trong", "qua", "xem", "mo",
			"doc", "inbox", "send", "vao", "chat", "in", "via", "my", "your":
			return true, pos - 1, pos
		}
		if pos >= 2 {
			p2, p1 := tokens[pos-2], prev
			if (p2 == "tin" && p1 == "nhan") || (p2 == "tra" && p1 == "loi") {
				return true, pos - 2, pos
			}
		}
	}
	if pos+1 < len(tokens) && tokens[pos+1] == "cho" {
		return true, pos, pos + 1
	}
	return false, pos, pos
}

func isPhysicsVLContext(tokens []string, pos int) (bool, int, int) {
	if pos > 0 {
		switch tokens[pos-1] {
		case "mon", "hoc", "thi", "de", "bai", "diem", "sach", "co", "thay", "tiet", "lop", "vo":
			return true, pos - 1, pos
		}
	}
	if pos+1 < len(tokens) {
		switch tokens[pos+1] {
		case "6", "7", "8", "9", "10", "11", "12":
			return true, pos, pos + 1
		}
	}
	return false, pos, pos
}

func isBenignUnaccentedConDiView(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	if acc.checkAccented && acc.hasDiacriticsAt(endPos) {
		return false, startPos, endPos
	}
	if endPos+1 >= len(tokens) {
		return false, startPos, endPos
	}
	switch tokens[endPos+1] {
	case "hoc", "choi", "ve", "ngu", "an", "lam", "ra", "vao", "len", "xuong",
		"den", "toi", "qua", "lai", "tim", "mua", "xem", "thi", "tap", "bo",
		"xe", "duong", "chung", "cung", "voi", "truoc", "sau", "nua", "roi":
		return true, startPos, endPos + 1
	default:
		return false, startPos, endPos
	}
}

func hasLeetInSpan(leetMask []bool, startPos, endPos int) bool {
	if leetMask == nil {
		return false
	}
	for pos := startPos; pos <= endPos && pos < len(leetMask); pos++ {
		if leetMask[pos] {
			return true
		}
	}
	return false
}

func isInsultPrefixToken(tok string) bool {
	switch tok {
	case "do", "thang", "bon", "lu", "dam":
		return true
	default:
		return false
	}
}

func isBenignUnaccentedBacKyView(acc accentedView, tokens []string, startPos, endPos int, leetMask []bool) (bool, int, int) {
	if hasLeetInSpan(leetMask, startPos, endPos) {
		return false, startPos, endPos
	}
	if acc.checkAccented && (acc.hasDiacriticsAt(startPos) || acc.hasDiacriticsAt(endPos)) {
		return false, startPos, endPos
	}
	if startPos > 0 && isInsultPrefixToken(tokens[startPos-1]) {
		return false, startPos - 1, endPos
	}
	if endPos+1 >= len(tokens) {
		return false, startPos, endPos
	}
	switch tokens[endPos+1] {
	case "tinh", "ten", "thuat", "han":
		return true, max(0, startPos-1), endPos + 1
	default:
		return false, startPos, endPos
	}
}

func isBenignUnaccentedNamKyView(acc accentedView, tokens []string, startPos, endPos int, leetMask []bool) (bool, int, int) {
	if hasLeetInSpan(leetMask, startPos, endPos) {
		return false, startPos, endPos
	}
	if acc.checkAccented && (acc.hasDiacriticsAt(startPos) || acc.hasDiacriticsAt(endPos)) {
		return false, startPos, endPos
	}
	if startPos > 0 {
		if isInsultPrefixToken(tokens[startPos-1]) {
			return false, startPos - 1, endPos
		}
		switch tokens[startPos-1] {
		case "chua", "phai", "can", "da", "khong", "ko", "k", "nen", "de", "on", "hoc":
			return true, startPos - 1, endPos
		}
	}
	if endPos+1 < len(tokens) {
		switch tokens[endPos+1] {
		case "niem", "thi", "bai", "kien", "ly", "de", "luat", "quy", "cach", "thong", "chi", "noi", "hon", "ro", "chua":
			return true, max(0, startPos-1), endPos + 1
		}
	}
	return false, startPos, endPos
}

func isBenignTrungKyView(acc accentedView, tokens []string, startPos, endPos int, leetMask []bool) (bool, int, int) {
	if hasLeetInSpan(leetMask, startPos, endPos) {
		return false, startPos, endPos
	}
	if startPos > 0 && isInsultPrefixToken(tokens[startPos-1]) {
		return false, startPos - 1, endPos
	}
	if startPos > 0 && tokens[startPos-1] == "thoi" {
		return true, startPos - 1, endPos
	}
	if endPos+2 < len(tokens) {
		n1, n2 := tokens[endPos+1], tokens[endPos+2]
		if (n1 == "do" && n2 == "da") || (n1 == "mang" && n2 == "thai") {
			return true, max(0, startPos-1), endPos + 2
		}
	}
	if acc.checkAccented && (acc.hasDiacriticsAt(startPos) || acc.hasDiacriticsAt(endPos)) {
		return false, startPos, endPos
	}
	if endPos+1 < len(tokens) {
		switch tokens[endPos+1] {
		case "thi", "nghi", "han", "hoc", "lich", "gio", "ngay", "tuan", "thang", "do":
			return true, max(0, startPos-1), endPos + 1
		}
	}
	return false, startPos, endPos
}

func isBenignBaQueContext(tokens []string, startPos, endPos int) (bool, int, int) {
	if endPos+1 >= len(tokens) {
		return false, startPos, endPos
	}
	switch tokens[endPos+1] {
	case "kem", "diem", "tinh", "nhang", "huong", "go", "tre", "sat", "thit",
		"xien", "nem", "cha", "xuc", "banh", "cay", "do", "cui", "keo", "pho", "muc", "ca":
		return true, startPos, endPos + 1
	default:
		return false, startPos, endPos
	}
}

func isDirectedDogInsult(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	if startPos == 0 {
		return false, startPos, endPos
	}
	var tokBuf [128]byte
	targetPos := startPos - 1
	lo := startPos - 1
	if tokens[startPos] != "la" {
		lo = max(0, startPos-2)
		switch acc.tokenAt(targetPos, &tokBuf) {
		case "nhìn", "nhin", "trông", "trong", "y", "hệt", "het":
			targetPos--
		}
	}
	if targetPos < 0 {
		return false, lo, endPos
	}
	switch acc.tokenAt(targetPos, &tokBuf) {
	case "bạn", "ban", "bn", "b", "cậu", "cau", "mày", "may", "m", "mi",
		"anh", "chị", "chi", "em", "e", "ông", "ong", "bà", "ba", "nó", "no", "hắn", "han":
		for pos := targetPos; pos < endPos; pos++ {
			if isInsultClauseFinal(acc, tokens, pos) {
				return false, lo, endPos
			}
		}
		return true, targetPos, endPos
	}
	return false, lo, endPos
}

func isInsultClauseFinal(acc accentedView, tokens []string, pos int) bool {
	if !isClauseFinalAfterSpan(acc, tokens, pos) {
		return false
	}
	if pos+1 >= len(tokens) || len(acc.spans) != len(tokens) {
		return true
	}
	gap := acc.raw[tokenSpanEnd(acc.spans[pos]):tokenSpanStart(acc.spans[pos+1])]
	for _, r := range gap {
		if !isIntraWordObfuscationSep(r) && !isIgnoredInvisibleRune(r) {
			return true
		}
	}
	return false
}

func isBenignTinhDucContext(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	for pos := startPos; pos < endPos; pos++ {
		if isInsultClauseFinal(acc, tokens, pos) {
			return true, startPos, endPos
		}
	}
	lo := max(0, startPos-6)
	clauseStart := startPos
	for p := startPos - 1; p >= lo; p-- {
		if isInsultClauseFinal(acc, tokens, p) {
			break
		}
		clauseStart = p
	}
	for p := clauseStart; p+1 < startPos; p++ {
		switch tokens[p] {
		case "giao":
			if tokens[p+1] == "duc" {
				return true, p, endPos
			}
		case "quay":
			if tokens[p+1] == "roi" {
				return true, p, endPos
			}
		case "xam":
			if tokens[p+1] == "hai" {
				return true, p, endPos
			}
		case "lam":
			if tokens[p+1] == "dung" {
				return true, p, endPos
			}
		case "bao":
			if tokens[p+1] == "luc" {
				return true, p, endPos
			}
		case "phong":
			if tokens[p+1] == "chong" {
				return true, p, endPos
			}
		case "suc":
			if tokens[p+1] == "khoe" {
				return true, p, endPos
			}
		case "kien":
			if tokens[p+1] == "thuc" {
				return true, p, endPos
			}
		case "toi":
			if tokens[p+1] == "pham" {
				return true, p, endPos
			}
		case "nan":
			if tokens[p+1] == "nhan" {
				return true, p, endPos
			}
		case "qua":
			if tokens[p+1] == "duong" {
				return true, p, endPos
			}
		case "lay":
			if tokens[p+1] == "nhiem" || tokens[p+1] == "truyen" {
				return true, p, endPos
			}
		}
	}
	hasSolicitPrefix := false
	if startPos > 0 && !isInsultClauseFinal(acc, tokens, startPos-1) {
		switch tokens[startPos-1] {
		case "muon", "thich", "ga", "ru", "doi", "lam", "choi", "quan", "he":
			hasSolicitPrefix = true
		}
	}
	if !hasSolicitPrefix && endPos+1 < len(tokens) && !isInsultClauseFinal(acc, tokens, endPos) {
		if tokens[endPos+1] == "hoc" {
			return true, max(0, startPos-1), endPos + 1
		}
		if endPos+2 < len(tokens) && !isInsultClauseFinal(acc, tokens, endPos+1) &&
			tokens[endPos+1] == "an" && tokens[endPos+2] == "toan" {
			return true, max(0, startPos-1), endPos + 2
		}
	}
	return false, startPos, endPos
}

func isBenignChoiTargetContext(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	for pos := startPos; pos < endPos; pos++ {
		if isInsultClauseFinal(acc, tokens, pos) {
			return true, startPos, endPos
		}
	}
	if startPos > 0 && !isInsultClauseFinal(acc, tokens, startPos-1) {
		switch tokens[startPos-1] {
		case "do", "tro", "san", "mon", "bo", "may", "cuoc", "luat", "cach":
			return true, startPos - 1, endPos
		case "vui":
			if startPos >= 2 && !isInsultClauseFinal(acc, tokens, startPos-2) && tokens[startPos-2] == "khu" {
				return true, startPos - 2, endPos
			}
		}
	}
	return false, startPos, endPos
}

func isShippingCBMContextView(tokens []string, pos int) (bool, int, int) {
	if pos > 0 {
		prev := tokens[pos-1]
		if isAllASCIIDigits(prev) {
			return true, pos - 1, pos
		}
		switch prev {
		case "tinh", "tich", "cuoc", "phi", "gia", "size", "thuoc", "vi", "khoi", "so":
			return true, pos - 1, pos
		}
	}
	if pos+1 < len(tokens) {
		switch tokens[pos+1] {
		case "kg", "cont", "container", "khoi":
			return true, pos, pos + 1
		}
	}
	return false, pos, pos
}

func isProfaneRegionalDogContext(acc accentedView, tokens []string, startPos, endPos int, leetMask []bool) (bool, int, int) {
	for pos := startPos; pos < endPos; pos++ {
		if isInsultClauseFinal(acc, tokens, pos) {
			return false, startPos, endPos
		}
	}
	lo := max(0, startPos-1)
	hi := min(len(tokens)-1, endPos+1)
	if hasLeetInSpan(leetMask, startPos, endPos) {
		return true, lo, hi
	}
	if acc.checkAccented && acc.hasDiacriticsAt(startPos) {
		return true, lo, hi
	}
	var tokBuf [128]byte
	if acc.checkAccented && (acc.hasDiacriticsAt(startPos+1) || acc.hasDiacriticsAt(startPos+2)) {
		if startPos > 0 && !isInsultClauseFinal(acc, tokens, startPos-1) {
			switch acc.tokenAt(startPos-1, &tokBuf) {
			case "chú", "thằng", "bọn", "lũ", "đám", "tụi":
				return true, startPos - 1, endPos
			}
		}
		return false, lo, endPos
	}
	if startPos > 0 && !isInsultClauseFinal(acc, tokens, startPos-1) {
		prev := tokens[startPos-1]
		switch prev {
		case "chu", "con", "thang", "bon", "lu", "dam", "tui", "mat", "oc", "la", "giong", "nhu", "loai", "thu", "dua":
			return true, startPos - 1, endPos
		case "do":
			if startPos >= 2 {
				switch tokens[startPos-2] {
				case "gui", "mang", "tang", "gop", "chuyen", "mua", "gom", "dong", "soan":
					return false, startPos - 2, endPos
				}
			}
			return true, startPos - 1, endPos
		}
	}
	if endPos+3 < len(tokens) &&
		!isInsultClauseFinal(acc, tokens, endPos) &&
		!isInsultClauseFinal(acc, tokens, endPos+1) &&
		!isInsultClauseFinal(acc, tokens, endPos+2) &&
		tokens[endPos+1] == "an" && tokens[endPos+2] == "ca" && tokens[endPos+3] == "ro" {
		return true, lo, endPos + 3
	}
	return false, lo, hi
}

func isProfaneVuiVeContext(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	for pos := startPos; pos < endPos; pos++ {
		if isInsultClauseFinal(acc, tokens, pos) {
			return false, startPos, endPos
		}
	}
	lo := max(0, startPos-1)
	hi := min(len(tokens)-1, endPos+1)
	var tokBuf [128]byte
	for back := 1; back <= 4 && startPos-back >= 0; back++ {
		p := startPos - back
		if isInsultClauseFinal(acc, tokens, p) {
			break
		}
		if acc.tokenAt(p, &tokBuf) == "chúc" || (back == 1 && (tokens[p] == "chuc" || tokens[p] == "mung")) {
			return false, p, hi
		}
	}
	if endPos+1 < len(tokens) && !isInsultClauseFinal(acc, tokens, endPos) {
		target := tokens[endPos]
		next := tokens[endPos+1]
		switch target {
		case "ban", "bn":
			switch next {
			case "be", "ay", "gai", "trai", "cung", "trong", "hoc", "than", "cu":
				return false, lo, endPos + 1
			}
		case "anh", "a":
			switch next {
			case "ay", "trai", "em", "chi", "ho", "hai", "ba", "tu", "nam", "sau", "bay", "ruot":
				return false, lo, endPos + 1
			}
		case "em", "e":
			switch next {
			case "ay", "gai", "trai", "be", "ho", "ut", "ruot":
				return false, lo, endPos + 1
			}
		case "minh", "cau":
			if next == "ay" {
				return false, lo, endPos + 1
			}
		case "chu", "bac":
			switch next {
			case "ay", "re", "ruot", "ho", "hai", "ba", "tu", "nam", "sau", "bay":
				return false, lo, endPos + 1
			}
		}
	}
	return true, lo, hi
}

func isProfaneChoiDirectPersonContext(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	for pos := startPos; pos < endPos; pos++ {
		if isInsultClauseFinal(acc, tokens, pos) {
			return false, startPos, endPos
		}
	}
	if benign, cLo, cHi := isBenignChoiTargetContext(acc, tokens, startPos, endPos); benign {
		return false, cLo, cHi
	}
	lo := max(0, startPos-1)
	hi := min(len(tokens)-1, endPos+1)
	choiAccented := acc.checkAccented && acc.hasDiacriticsAt(startPos)
	var tokBuf [128]byte
	prevAcc := ""
	if startPos > 0 && !isInsultClauseFinal(acc, tokens, startPos-1) {
		prevAcc = acc.tokenAt(startPos-1, &tokBuf)
		switch prevAcc {
		case "đi", "di", "ra", "vào", "vao", "sang", "qua", "ghé", "ghe",
			"đến", "den", "tới", "lên", "len", "xuống", "xuong", "về", "ve",
			"nghỉ", "nghi", "hết", "het", "xong", "ngừng", "ngung", "dừng", "đừng",
			"thôi", "thoi", "chán", "chan", "buồn", "buon", "ngồi", "ngoi",
			"nằm", "nam", "đứng", "đang", "dang", "vừa", "vua", "mới", "moi",
			"chưa", "chua", "tập", "tap", "học", "hoc", "biết", "biet",
			"dạy", "day", "chỉ", "mải", "mai", "ham", "lười", "luoi",
			"hay", "thường", "thuong", "sợ", "so", "nên", "nen", "cùng", "cung",
			"càng", "cang", "lúc", "luc", "khi", "nếu", "neu", "vì", "vi",
			"sau", "trước", "truoc", "trong", "giờ", "gio", "phút", "phut",
			"người", "nguoi", "kiểu", "kieu", "nơi", "noi", "chỗ", "cho",
			"lượt", "luot", "cặp", "cap", "đội", "doi", "nhóm", "nhom",
			"bài", "bai", "hội", "hoi", "không", "khong", "ko", "k", "kh",
			"hok", "hem", "chẳng", "chang", "chả", "cha", "nhờ", "bận", "máy", "mấy":
			return false, startPos - 1, endPos
		case "từ", "bị", "tu", "bi", "ở", "o":
			if !choiAccented {
				return false, startPos - 1, endPos
			}
		}
	}
	target := tokens[endPos]
	nextAcc := ""
	if endPos+1 < len(tokens) && !isInsultClauseFinal(acc, tokens, endPos) {
		next := tokens[endPos+1]
		nextAcc = acc.tokenAt(endPos+1, &tokBuf)
		if nextAcc == "ơi" || next == "oi" {
			return false, lo, endPos + 1
		}
		if (target == "ban" || target == "bn") && next == "be" {
			return false, lo, endPos + 1
		}
		if !choiAccented {
			switch target {
			case "cau":
				switch next {
				case "long", "truot", "may", "vong", "kinh", "khuyen", "thang", "da", "tien", "hoi", "ca", "bay":
					return false, lo, endPos + 1
				}
			case "ban":
				switch next {
				case "sung", "bi", "ca", "cung", "ten", "phao", "bong", "nhau", "tia", "nuoc", "da", "chim", "cua", "ve", "hang", "do":
					return false, lo, endPos + 1
				}
			case "may":
				switch next {
				case "bay", "tinh", "choi", "game", "gap", "ban", "anh", "quay", "in", "nhac",
					"van", "tran", "gio", "phut", "tieng", "lan", "cai", "bo", "nguoi", "ngay",
					"tuan", "thang", "nam", "phai", "duoc", "man", "cay", "chuc", "tram", "giay", "thieu", "muoi":
					return false, lo, endPos + 1
				}
			case "anh":
				switch next {
				case "hung", "the", "duong", "quoc", "ngu", "van", "sang", "mau":
					return false, lo, endPos + 1
				}
			case "minh":
				if next == "en" {
					return false, lo, endPos + 1
				}
			}
		}
	}
	if prevAcc != "" {
		switch prevAcc {
		case "muốn", "muon", "đòi", "doi", "thèm", "them", "gạ", "ga",
			"định", "dinh", "sắp", "sap", "sẽ", "se", "dám", "dam",
			"thích", "thich", "cứ", "cu":
			return true, lo, hi
		case "tao", "t", "mày", "may", "m", "anh", "em", "e", "mk", "mink",
			"tôi", "toi", "tui", "chú", "chu", "bác", "bac", "hắn", "han",
			"nó", "no", "chị", "bọn", "bon", "lũ", "lu", "tụi", "đám", "bạn", "ban":
			return true, lo, hi
		case "mình", "minh":
			if target != "minh" {
				return true, lo, hi
			}
		}
	}
	if nextAcc != "" {
		switch nextAcc {
		case "đi", "di", "giờ", "gio", "luôn", "luon", "ngay",
			"này", "nay", "nè", "ne", "nhé", "nhe", "nha", "nhá",
			"á", "à", "a", "không", "khong", "ko", "k",
			"được", "duoc", "chưa", "chua", "nát", "nat", "chết", "chet",
			"xong", "thử", "nhi", "nhỉ", "chứ", "chu", "thôi":
			return true, lo, hi
		case "bây", "bay":
			if endPos+2 < len(tokens) && !isInsultClauseFinal(acc, tokens, endPos+1) && tokens[endPos+2] == "gio" {
				return true, lo, endPos + 2
			}
		}
	}
	if startPos == 0 && isClauseFinalAfterSpan(acc, tokens, endPos) {
		return true, lo, hi
	}
	return false, lo, hi
}

func isProfaneThotContextView(acc accentedView, tokens []string, pos int) (bool, int, int) {
	if acc.checkAccented && acc.hasDiacriticsAt(pos) {
		return false, pos, pos
	}
	lo := max(0, pos-1)
	hi := min(len(tokens)-1, pos+1)
	if pos > 0 && !isInsultClauseFinal(acc, tokens, pos-1) {
		switch tokens[pos-1] {
		case "chu", "cai", "con", "mat", "bam", "chat", "cat", "goc", "len", "tren", "chiec":
			return false, pos - 1, pos
		}
	}
	if pos+1 < len(tokens) && !isInsultClauseFinal(acc, tokens, pos) {
		switch tokens[pos+1] {
		case "len", "not", "ra", "loi", "nho", "moi", "go", "nhua", "tre", "da":
			return false, lo, pos + 1
		}
	}
	return true, lo, hi
}

func isBenignLamTinhContext(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	if endPos+1 < len(tokens) && !isInsultClauseFinal(acc, tokens, endPos) {
		switch tokens[endPos+1] {
		case "nguyen", "huong", "bao", "cam", "ban", "than", "yeu", "tiet", "hinh", "trang", "nghia", "co", "tinh":
			return true, startPos, endPos + 1
		}
	}
	return false, startPos, endPos
}

func isBenignChoiTapTheContext(acc accentedView, tokens []string, startPos, endPos int) (bool, int, int) {
	for pos := startPos; pos < endPos; pos++ {
		if isInsultClauseFinal(acc, tokens, pos) {
			return true, startPos, endPos
		}
	}
	if startPos > 0 && !isInsultClauseFinal(acc, tokens, startPos-1) {
		switch tokens[startPos-1] {
		case "tro", "vui", "thich", "game", "san", "khu":
			return true, startPos - 1, endPos
		case "dong":
			if startPos >= 2 && !isInsultClauseFinal(acc, tokens, startPos-2) && tokens[startPos-2] == "hoat" {
				return true, startPos - 2, endPos
			}
		case "chuc":
			if startPos >= 2 && !isInsultClauseFinal(acc, tokens, startPos-2) && tokens[startPos-2] == "to" {
				return true, startPos - 2, endPos
			}
		case "gia":
			if startPos >= 2 && !isInsultClauseFinal(acc, tokens, startPos-2) && tokens[startPos-2] == "tham" {
				return true, startPos - 2, endPos
			}
		case "hoat":
			if startPos >= 2 && !isInsultClauseFinal(acc, tokens, startPos-2) && tokens[startPos-2] == "sinh" {
				return true, startPos - 2, endPos
			}
		}
	}
	return false, startPos, endPos
}

func isProfaneNguContext(acc accentedView, tokens []string, pos int) (bool, int, int) {
	if len(tokens) == 1 {
		return true, pos, pos
	}
	var tokBuf [128]byte
	lo := max(0, pos-1)
	clauseFinal := isInsultClauseFinal(acc, tokens, pos)
	if pos > 0 && !isInsultClauseFinal(acc, tokens, pos-1) {
		prevAcc := acc.tokenAt(pos-1, &tokBuf)
		switch prevAcc {
		case "tui", "no":
			if acc.tokenAt(pos, &tokBuf) != "ngu" {
				return false, pos - 1, pos
			}
			if !clauseFinal && pos+1 < len(tokens) {
				switch tokens[pos+1] {
				case "roi", "chua", "day", "truoc", "ngon", "say", "di", "som", "muon", "tre",
					"khong", "ko", "k", "nha", "nhe", "a", "thoi", "xong", "trua", "toi",
					"dem", "khuya", "tu", "den", "luc", "ti", "chut", "mot", "het":
					return false, pos - 1, pos + 1
				}
			}
			return true, pos - 1, pos
		case "đồ", "do", "thằng", "thang", "con", "bọn", "bon", "lũ", "lu", "tụi", "đám", "dam", "đứa", "dua", "mặt", "mat", "nó":
			return acc.tokenAt(pos, &tokBuf) == "ngu", pos - 1, pos
		case "đi", "di", "buồn", "buon", "giấc", "giac":
			return false, pos - 1, pos
		case "bạn", "ban", "bn", "cậu", "cau", "mày", "may", "m", "mi":
			if clauseFinal {
				return true, pos - 1, pos
			}
		}
	}
	if clauseFinal {
		return false, lo, pos
	}
	hi := min(len(tokens)-1, pos+1)
	switch acc.tokenAt(pos+1, &tokBuf) {
	case "quá", "qua", "qa", "wa":
		if !isInsultClauseFinal(acc, tokens, pos+1) {
			hi = min(len(tokens)-1, pos+2)
			switch acc.tokenAt(pos+2, &tokBuf) {
			case "muộn", "muon", "trễ", "tre", "giờ", "gio", "lâu", "lau", "sớm", "som", "nhiều", "nhieu", "ít", "it", "say":
				return false, lo, hi
			}
		}
		return true, lo, hi
	case "lắm", "ngốc", "ngoc", "v", "vậy", "vay", "thế", "the",
		"vcl", "vkl", "vl", "vđ", "vd", "vãi", "vai", "dốt", "dot", "xuẩn", "xuan", "si", "đần", "dan":
		return acc.tokenAt(pos, &tokBuf) == "ngu", lo, hi
	case "lam", "thật", "that":
		return isInsultClauseFinal(acc, tokens, pos+1), lo, hi
	}
	return false, lo, hi
}

func isClauseFinalAfterSpan(acc accentedView, stripped []string, pos int) bool {
	if pos+1 >= len(stripped) {
		return true
	}
	if len(acc.clauseBreaks) > 0 {
		target := pos + 1
		lo, hi := 0, len(acc.clauseBreaks)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if acc.clauseBreaks[mid] < target {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return lo < len(acc.clauseBreaks) && acc.clauseBreaks[lo] == target
	}
	if acc.spans == nil || pos >= len(acc.spans) || acc.raw == "" {
		return false
	}
	end := tokenSpanEnd(acc.spans[pos])
	if end >= len(acc.raw) {
		return true
	}
	for bytePos := end; bytePos < len(acc.raw); {
		b := acc.raw[bytePos]
		if b == ' ' || b == '\t' {
			bytePos++
			continue
		}
		if b < utf8.RuneSelf {
			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '(' || b == '[' || b == '{' {
				return false
			}
			if (b == '"' || b == '\'') && bytePos > end {
				return false
			}
			return true
		}
		r, size := utf8.DecodeRuneInString(acc.raw[bytePos:])
		if isIgnoredInvisibleRune(r) {
			bytePos += size
			continue
		}
		if (r == '“' || r == '‘') && bytePos > end {
			return false
		}
		r = foldConfusableRune(r)
		if _, ok := lookupVietnameseStripped(r); ok || unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
		if r == '(' || r == '[' || r == '{' || ((r == '"' || r == '\'') && bytePos > end) {
			return false
		}
		return true
	}
	return true
}

func isCommonPluralNounAfterCac(tok string) bool {
	switch tok {
	case "ban", "em", "anh", "chi", "cau", "thay", "co", "lop", "mon", "bai",
		"loai", "phan", "nguoi", "nhom", "truong", "con", "cai", "ngay", "tuan",
		"thang", "nam", "buoc", "cach", "dieu", "thu", "van", "hoat", "su", "viec",
		"chuyen", "hinh", "so", "chu", "tu", "dong", "trang", "tinh", "nuoc",
		"khu", "noi", "cho", "ben", "phia", "nha", "phong", "xe", "may", "file",
		"link", "app", "game", "bo", "goi", "hop", "tui", "chai", "cay", "hoa",
		"qua", "do", "vat", "chat", "nguyen", "tieu", "thong", "tai", "du", "ke",
		"phuong", "giai", "bien", "san", "mat", "gia", "khoan", "phi",
		"mau", "tin", "cuoc", "bua", "hs", "gv", "sv", "bn":
		return true
	default:
		return false
	}
}

func isProfaneCacContextView(acc accentedView, tokens []string, pos int, leetMask []bool) (bool, int, int) {
	if leetMask != nil && pos < len(leetMask) && leetMask[pos] {
		return true, pos, pos
	}
	if acc.checkAccented && acc.hasDiacriticsAt(pos) {
		var tokBuf [128]byte
		return acc.tokenAt(pos, &tokBuf) == "cặc", pos, pos
	}
	if isClauseFinalAfterSpan(acc, tokens, pos) {
		return true, pos, pos
	}
	lo := max(0, pos-1)
	hi := min(len(tokens)-1, pos+1)
	if pos > 0 {
		prev := tokens[pos-1]
		prevHasDiacritics := acc.checkAccented && acc.hasDiacriticsAt(pos-1)
		switch prev {
		case "mut", "liem", "ngam", "nung", "xao", "xam", "oc":
			if !prevHasDiacritics {
				return true, pos - 1, pos
			}
			var prevBuf [128]byte
			switch acc.tokenAt(pos-1, &prevBuf) {
			case "mút", "liếm", "ngậm", "nứng", "xạo", "xàm", "óc":
				return true, pos - 1, pos
			}
		case "bu", "suc", "ham", "ngu", "thang":
			if prevHasDiacritics {
				var prevBuf [128]byte
				switch acc.tokenAt(pos-1, &prevBuf) {
				case "bú", "sục", "hãm", "thằng":
					return true, pos - 1, pos
				}
			} else if pos+1 < len(tokens) && !isCommonPluralNounAfterCac(tokens[pos+1]) {
				return true, pos - 1, pos + 1
			}
		}
	}
	if pos+1 < len(tokens) {
		next := tokens[pos+1]
		switch next {
		case "gi", "tao", "ne", "nhe", "nhi", "luon", "kia", "nay", "oi",
			"ak", "uh", "uk", "ok", "k", "gui", "xem", "chup",
			"vao", "ra", "len", "xuong", "xao", "xam", "ham", "ngu", "chet":
			return true, pos, pos + 1
		case "khong":
			hi = min(len(tokens)-1, pos+2)
			if !(pos+2 < len(tokens) && tokens[pos+2] == "gian") {
				return true, pos, hi
			}
		}
		if acc.checkAccented && acc.hasDiacriticsAt(pos+1) {
			var nextBuf [128]byte
			switch acc.tokenAt(pos+1, &nextBuf) {
			case "à", "ạ", "á", "hả", "há", "hở", "mà", "đi", "mày", "vậy", "thế", "đâu", "đấy", "đó",
				"chứ", "thôi", "rồi", "nữa", "quá", "lắm", "bự", "chó", "điên", "không":
				return true, pos, pos + 1
			}
		}
	}
	return false, lo, hi
}

func isProfaneChichContextView(acc accentedView, tokens []string, pos int, leetMask []bool) (bool, int, int) {
	if leetMask != nil && pos < len(leetMask) && leetMask[pos] {
		return true, pos, pos
	}
	if acc.checkAccented && acc.hasDiacriticsAt(pos) {
		var tokBuf [128]byte
		return acc.tokenAt(pos, &tokBuf) == "chịch", pos, pos
	}
	if pos > 0 {
		switch tokens[pos-1] {
		case "tiem", "mui", "kim", "ong", "muoi", "kien", "chim", "hut", "thuoc", "lich", "phong", "so", "giay":
			return false, pos - 1, pos
		}
	}
	if pos+1 < len(tokens) {
		switch tokens[pos+1] {
		case "ngua", "vac", "vacxin", "vaccine", "thuoc", "dien", "bong", "choe",
			"hut", "mui", "cum", "viem", "soi", "covid", "hpv", "te", "sot":
			return false, pos, pos + 1
		case "ma":
			if pos+2 < len(tokens) && tokens[pos+2] == "tuy" {
				return false, pos, pos + 2
			}
		case "ho":
			if pos+2 < len(tokens) && tokens[pos+2] == "ga" {
				return false, pos, pos + 2
			}
		case "xi":
			if pos+2 < len(tokens) && tokens[pos+2] == "ke" {
				return false, pos, pos + 2
			}
		case "phe":
			if pos+2 < len(tokens) && tokens[pos+2] == "cau" {
				return false, pos, pos + 2
			}
		case "nao":
			if pos+2 < len(tokens) && tokens[pos+2] == "mo" {
				return false, pos, pos + 2
			}
		case "bach":
			if pos+2 < len(tokens) && tokens[pos+2] == "hau" {
				return false, pos, pos + 2
			}
		case "uon":
			if pos+2 < len(tokens) && tokens[pos+2] == "van" {
				return false, pos, pos + 2
			}
		}
	}
	return true, pos, pos
}

func isProfaneChitContextView(acc accentedView, tokens []string, pos int) (bool, int, int) {
	if !acc.checkAccented || !acc.hasDiacriticsAt(pos) {
		return false, pos, pos
	}
	var tokBuf [128]byte
	if acc.tokenAt(pos, &tokBuf) != "chịt" {
		return false, pos, pos
	}
	if pos > 0 && tokens[pos-1] == "chang" {
		return false, pos - 1, pos
	}
	return true, pos, pos
}

func isProfaneDaiContextView(acc accentedView, tokens []string, pos int) (bool, int, int) {
	if !acc.checkAccented || !acc.hasDiacriticsAt(pos) {
		return false, pos, pos
	}
	var tokBuf [128]byte
	if acc.tokenAt(pos, &tokBuf) != "dái" {
		return false, pos, pos
	}
	if pos+1 < len(tokens) && tokens[pos+1] == "tai" {
		return false, pos, pos + 1
	}
	return true, pos, pos
}

func isProfaneLonContextView(acc accentedView, tokens []string, pos int, leetMask []bool) (bool, int, int) {
	if leetMask != nil && pos < len(leetMask) && leetMask[pos] {
		return true, pos, pos
	}
	if !acc.checkAccented || !acc.hasDiacriticsAt(pos) {
		return false, pos, pos
	}
	var tokBuf [128]byte
	tok := acc.tokenAt(pos, &tokBuf)
	if tok == "lồn" {
		return true, pos, pos
	}
	if tok != "lòn" {
		return false, pos, pos
	}
	if pos > 0 && tokens[pos-1] == "chui" {
		return false, pos - 1, pos
	}
	if pos+1 < len(tokens) {
		switch tokens[pos+1] {
		case "qua", "lach", "vao", "ra", "cui":
			return false, pos, pos + 1
		}
	}
	return true, pos, pos
}
