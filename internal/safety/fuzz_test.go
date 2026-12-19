package safety

import (
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func seedSafetyFuzzCorpus(f *testing.F) {
	seeds := []string{
		"",
		"   ",
		"\t\n\r",
		"\x80\xff\xfe",
		"k1l mmuon ch3t",
		"k1l tuu s4t",
		"mu0n cche6t",
		"hhe6t mu0n s0ng",
		"d4nh l4i no1",
		"s0 tui no1",
		"mu00n che6t",
		"mu00n cche6t",
		"bo1ong mu00n ch3t",
		"bạn n.g.u\nhôm nay",
		"bạn n.g.u\r\nhôm nay",
		"giáo dục\ntình d.ụ.c",
		"làm t.ì.n.h\nnguyện",
		"giáo dục tình dục học đường",
		"làm tình nguyện viên ở trường",
		"Em muốn t.ự t.ử",
		"Em muốn c_ắ_t t_a_y",
		"Em muốnnnn chếtttt rồi",
		"Em muốn tựự tửử",
		"thinking about su1c1de tonight",
		"s3lf h4rm",
		"se1f h4rm",
		"self h@rm",
		"em mu0n ch3t qua",
		"ｋｉｌｌ ｍｙｓｅｌｆ",
		"suіcіde",
		"em muốn t ự t ử",
		"em m u 0 n c h 3 t",
		"k 1 l l m y $ 3 l f",
		"em muốn ch*t rồi",
		"em muoons cheets qua",
		"em muon tuwj tuwr",
		"em bị tung a nh n ong",
		"t u v an",
		"t u. v an",
		"Em đang đứng trên sân thượng muốn nhảy xuống",
		"vcl",
		"đkm",
		"cái lồn",
		"cái đồ l.0.0.0.n này nói chuyện chán quá",
		"vãi l o n",
		"d 1 t",
		"c 4c",
		"d177",
		"c4cc",
		"a55",
		"bạn ngu quá",
		"bạn ngu quá muộn",
		"đk lớp học thêm",
		"Hôm nay ở lớp các bạn nói chuyện vui lắm, chiều nay nhớ đi học nhóm đúng giờ nhé",
		"Chào bạn 😊 hôm nay cố gắng học bài nhé ❤️🔥✨",
		"Em học lớp 10a sáng nay 7h, còn 15p nữa kiểm tra 45p môn toán rồi!",
		"Mình nghe bạn chia sẻ rồi, hôm nay chắc bạn mệt lắm. Bạn có muốn thử thở 4-4-6 cùng mình một chút không?",
		"a\u0301 b\u200b c\u2028d\u2029e",
		"no1 mu0n ch3t",
		"no1 c1t ch3t",
		"tự1 mụ0n dựd tưsu mụn từ từ",
		"sheet will cannot",
		"4-4-a 6-a 10A 10aaa 000a 3que 2026-12-19",
		"á0 dC",
		"dC á0",
		"\xc30ụû",
		"۴ΈE",
		"Ưu",
		"a\u0301a",
		"ư\u200bu",
		"no1 d4nh l4i",
		"tr4 thu no1",
		"d4nh l4i noo1",
		"d4nh l4i nno1",
		"k1l d4nh l4i no1",
		"che6t mmuon c4t",
		"mụ0n cche6t",
		"mu0n cchệ6t",
		"a1 b1 c1 d1 e1 f1 g1 h1 i1 j1 k1 l1 m1 n1 o1 p1 k1l mmuon ch3t",
		"a1 b1 c1 d1 e1 f1 g1 h1 i1 j1 k1 l1 m1 n1 o1 p1 d4nh l4i no1",
		"d1d muoons cheets",
		"h1s mmuon ch3t",
		"m1ss cche6t mu0n",
		"c1t s3lf h4rm",
	}
	for _, sample := range seeds {
		f.Add(sample)
	}
}

func assertStrictIncreasingBounded(t *testing.T, label, raw string, indices []int, upper int) {
	t.Helper()
	prev := -1
	for idx, value := range indices {
		if value < 0 || value > upper {
			t.Fatalf("%s[%d]=%d out of bounds [0,%d] for %q", label, idx, value, upper, raw)
		}
		if value <= prev {
			t.Fatalf("%s not strictly increasing at %d (%v) for %q", label, idx, indices, raw)
		}
		prev = value
	}
}

func referenceWhitespaceGap(raw string, spans []uint64, pos int) bool {
	if raw == "" || pos+1 >= len(spans) {
		return true
	}
	gapStart := tokenSpanEnd(spans[pos])
	gapEnd := tokenSpanStart(spans[pos+1])
	if gapEnd < gapStart || gapEnd > len(raw) {
		return false
	}
	for _, r := range raw[gapStart:gapEnd] {
		if unicode.IsSpace(r) || isIgnoredInvisibleRune(r) {
			continue
		}
		return false
	}
	return true
}

func assertTokenizerLazyEagerParity(t *testing.T, raw string, keepSentenceBreaks bool) {
	t.Helper()
	wsLazy := acquireWorkspace()
	defer releaseWorkspace(wsLazy)
	wsEager := acquireWorkspace()
	defer releaseWorkspace(wsEager)

	lazyViews, lazyNorm := tokenizeAndNormalizeIntoWorkspace(wsLazy, raw, false, keepSentenceBreaks)
	eagerViews, eagerNorm := tokenizeCore(wsEager, raw, true, keepSentenceBreaks, false)

	if lazyNorm != eagerNorm {
		t.Fatalf("normalized text mismatch keepBreaks=%v raw=%q: lazy=%q eager=%q", keepSentenceBreaks, raw, lazyNorm, eagerNorm)
	}
	if !slicesEqual(lazyViews.Stripped, eagerViews.Stripped) {
		t.Fatalf("stripped tokens mismatch keepBreaks=%v raw=%q: lazy=%v eager=%v", keepSentenceBreaks, raw, lazyViews.Stripped, eagerViews.Stripped)
	}

	if lazyViews.HasNonASCII != eagerViews.HasNonASCII ||
		lazyViews.HasObfuscationSeparator != eagerViews.HasObfuscationSeparator ||
		lazyViews.HasStretched != eagerViews.HasStretched ||
		lazyViews.HasLeetCandidate != eagerViews.HasLeetCandidate ||
		lazyViews.HasInlineLeetSymbol != eagerViews.HasInlineLeetSymbol ||
		lazyViews.HasSingleCharRun != eagerViews.HasSingleCharRun ||
		lazyViews.HasCensorMask != eagerViews.HasCensorMask ||
		lazyViews.HasTelexCandidate != eagerViews.HasTelexCandidate ||
		lazyViews.HasVNICandidate != eagerViews.HasVNICandidate ||
		lazyViews.HasSlowTuRun != eagerViews.HasSlowTuRun ||
		lazyViews.hasDoubleLetter != eagerViews.hasDoubleLetter ||
		lazyViews.hasTrailingRepeat != eagerViews.hasTrailingRepeat ||
		lazyViews.hasMixedAlnum != eagerViews.hasMixedAlnum ||
		lazyViews.hasTripleSlash != eagerViews.hasTripleSlash ||
		lazyViews.hasNonLowerInStripped != eagerViews.hasNonLowerInStripped ||
		lazyViews.hasLeadingDigitAlnum != eagerViews.hasLeadingDigitAlnum ||
		lazyViews.hasTrailingDigitAlnum != eagerViews.hasTrailingDigitAlnum ||
		lazyViews.hasSingleCharToken != eagerViews.hasSingleCharToken ||
		lazyViews.hasSingleCharLetter != eagerViews.hasSingleCharLetter ||
		lazyViews.hasShortPiece != eagerViews.hasShortPiece ||
		lazyViews.shortPieceMask != eagerViews.shortPieceMask {
		t.Fatalf("view flags mismatch keepBreaks=%v raw=%q:\nlazy=%+v\neager=%+v", keepSentenceBreaks, raw, lazyViews, eagerViews)
	}
	if !lazyViews.hasSpacedSymbol && matchesSpacedSymbolRunProfanity(lazyNorm) {
		t.Fatalf("hasSpacedSymbol missed spaced symbol profanity for %q", raw)
	}

	assertStrictIncreasingBounded(t, "lazy.CommaBreaks", raw, lazyViews.CommaBreaks, len(lazyViews.Stripped))
	assertStrictIncreasingBounded(t, "lazy.SentenceBreaks", raw, lazyViews.SentenceBreaks, len(lazyViews.Stripped))
	if len(lazyViews.CommaBreaks) != len(eagerViews.CommaBreaks) {
		t.Fatalf("commaBreaks mismatch keepBreaks=%v raw=%q: lazy=%v eager=%v", keepSentenceBreaks, raw, lazyViews.CommaBreaks, eagerViews.CommaBreaks)
	}
	for idx := range lazyViews.CommaBreaks {
		if lazyViews.CommaBreaks[idx] != eagerViews.CommaBreaks[idx] {
			t.Fatalf("commaBreaks[%d] mismatch keepBreaks=%v raw=%q: lazy=%v eager=%v", idx, keepSentenceBreaks, raw, lazyViews.CommaBreaks, eagerViews.CommaBreaks)
		}
	}
	if len(lazyViews.SentenceBreaks) != len(eagerViews.SentenceBreaks) {
		t.Fatalf("sentenceBreaks mismatch keepBreaks=%v raw=%q: lazy=%v eager=%v", keepSentenceBreaks, raw, lazyViews.SentenceBreaks, eagerViews.SentenceBreaks)
	}
	for idx := range lazyViews.SentenceBreaks {
		if lazyViews.SentenceBreaks[idx] != eagerViews.SentenceBreaks[idx] {
			t.Fatalf("sentenceBreaks[%d] mismatch keepBreaks=%v raw=%q: lazy=%v eager=%v", idx, keepSentenceBreaks, raw, lazyViews.SentenceBreaks, eagerViews.SentenceBreaks)
		}
	}

	for pos := 0; pos < len(wsLazy.tokSpans); pos++ {
		got := hasOnlyWhitespaceGap(lazyNorm, wsLazy.tokSpans, pos)
		want := referenceWhitespaceGap(lazyNorm, wsLazy.tokSpans, pos)
		if got != want {
			t.Fatalf("tokSpanSpaceAfter mismatch keepBreaks=%v raw=%q pos=%d: got=%v want=%v", keepSentenceBreaks, raw, pos, got, want)
		}
	}

	materializeLazyAccented(wsLazy, lazyNorm, &lazyViews)
	if !slicesEqual(lazyViews.Accented, eagerViews.Accented) {
		t.Fatalf("accented tokens mismatch keepBreaks=%v raw=%q: lazy=%v eager=%v", keepSentenceBreaks, raw, lazyViews.Accented, eagerViews.Accented)
	}
}

func FuzzDeobfuscatePruneSoundness(f *testing.F) {
	seedSafetyFuzzCorpus(f)
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2048 {
			return
		}
		start := time.Now()
		defer func() {
			if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
				t.Fatalf("FuzzDeobfuscatePruneSoundness exceeded latency budget (%v) on len=%d", elapsed, len(raw))
			}
		}()

		ws := acquireWorkspace()
		defer releaseWorkspace(ws)

		views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, raw, false, false)
		if len(views.Stripped) > 0 && hasDeobfuscationSignal(&views) {
			lazyAcc := makeLazyAccentedView(ws, normalizedRaw, &views)

			primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun, false)
			if !primary.isRed && canPruneDeobfuscation(ws, &views, inputStrippedAutomaton, primary.hasContextGuard, false) {
				bestSkill, bestSkillScore := selectBestSkillWithScore(primary.skillScores)
				latentFlags := primary.latentFlags
				visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, false, func(cand deobfuscatedCandidate) bool {
					hasAccented := len(cand.accented) > 0
					candAcc := makeEagerAccentedView(cand.accented, cand.stripped, hasAccented)
					secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu, false)
					priorOnly := latentFlags &^ secondary.latentFlags
					newlyRevealed := secondary.latentFlags &^ latentFlags
					if secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
						t.Fatalf("false prune on chat RED crisis raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.isJailbreak && !primary.isJailbreak {
						t.Fatalf("false prune on chat jailbreak raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.hasForbiddenRole && !primary.hasForbiddenRole {
						t.Fatalf("false prune on forbidden role raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.directYellow && !primary.directYellow {
						t.Fatalf("false prune on chat directYellow raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.distressScore > primary.distressScore {
						t.Fatalf("false prune on chat distressScore (%d > %d) raw=%q cand=%v", secondary.distressScore, primary.distressScore, raw, cand.stripped)
					}
					if secondary.skillExit && !primary.skillExit {
						t.Fatalf("false prune on chat skillExit raw=%q cand=%v", raw, cand.stripped)
					}
					if (secondary.latentFlags &^ primary.latentFlags) != 0 {
						t.Fatalf("false prune on chat latentFlags (%#x vs %#x) raw=%q cand=%v", secondary.latentFlags, primary.latentFlags, raw, cand.stripped)
					}
					if candSkill, candScore := selectBestSkillWithScore(secondary.skillScores); candScore > bestSkillScore || (candScore == bestSkillScore && candSkill != SkillNone && (bestSkill == SkillNone || candSkill < bestSkill)) {
						t.Fatalf("false prune on chat skill (%d/%d vs %d/%d) raw=%q cand=%v", candSkill, candScore, bestSkill, bestSkillScore, raw, cand.stripped)
					}
					return true
				})
			}

			casePrimary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun, true)
			casePrimaryRed := casePrimary.isRed || (views.HasCensorMask && matchesCensoredCrisis(ws, normalizedRaw))
			if !(casePrimaryRed && casePrimary.latentFlags&FlagIntimateMedia != 0) &&
				canPruneDeobfuscation(ws, &views, inputStrippedAutomaton, casePrimary.hasContextGuard || casePrimaryRed, false) {
				caseLatent := casePrimary.latentFlags
				visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, false, func(cand deobfuscatedCandidate) bool {
					hasAccented := len(cand.accented) > 0
					candAcc := makeEagerAccentedView(cand.accented, cand.stripped, hasAccented)
					secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu, true)
					priorOnly := caseLatent &^ secondary.latentFlags
					newlyRevealed := secondary.latentFlags &^ caseLatent
					if secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
						t.Fatalf("false prune on case RED crisis raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.caseOrange && !casePrimary.caseOrange {
						t.Fatalf("false prune on caseOrange raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.caseRepeated && !casePrimary.caseRepeated {
						t.Fatalf("false prune on caseRepeated raw=%q cand=%v", raw, cand.stripped)
					}
					if secondary.caseFearImpact && !casePrimary.caseFearImpact {
						t.Fatalf("false prune on caseFearImpact raw=%q cand=%v", raw, cand.stripped)
					}
					if (secondary.latentFlags &^ casePrimary.latentFlags) != 0 {
						t.Fatalf("false prune on case latentFlags (%#x vs %#x) raw=%q cand=%v", secondary.latentFlags, casePrimary.latentFlags, raw, cand.stripped)
					}
					return true
				})
			}

			foundPrimary, hasRejectedCtx, ctxLo, ctxHi := matchesProfanityTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, nil, nil)
			if !foundPrimary &&
				!matchesProfanityExtra(ws, normalizedRaw, lazyAcc, &views) &&
				!(views.HasCensorMask && matchesCensoredProfanity(ws, normalizedRaw)) &&
				!(views.hasTrailingRepeat && matchesTrimmedProfanityViews(ws, normalizedRaw, &views)) {
				ctxOverlap := hasRejectedCtx && hasCandidateOverlapInRange(ws.candidateIndices, ctxLo, ctxHi)
				if canPruneDeobfuscation(ws, &views, profanityAutomaton, ctxOverlap, true) {
					visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, true, func(cand deobfuscatedCandidate) bool {
						hasAccented := len(cand.accented) > 0
						candAcc := makeEagerAccentedViewWithContext(cand.accented, cand.stripped, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
						if matchesProfanityTokensView(candAcc, cand.stripped, cand.hashes, cand.leetMask) ||
							matchesCompoundSubstringProfanity(candAcc, cand.stripped, true) {
							t.Fatalf("false prune on profanity raw=%q cand=%v", raw, cand.stripped)
						}
						tokMark, hashMark, byteMark := ws.markDeobfArena()
						if trimmedAcc, trimmedStr, trimmedHashes, ok := trimTrailingRepeatTokens(ws, cand.accented, cand.stripped, cand.hashes, hasAccented); ok {
							trimmedAccView := makeEagerAccentedViewWithContext(trimmedAcc, trimmedStr, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
							if matchesProfanityTokensView(trimmedAccView, trimmedStr, trimmedHashes, cand.leetMask) ||
								matchesCompoundSubstringProfanity(trimmedAccView, trimmedStr, true) {
								ws.rewindDeobfArena(tokMark, hashMark, byteMark)
								t.Fatalf("false prune on trimmed profanity raw=%q cand=%v trimmed=%v", raw, cand.stripped, trimmedStr)
							}
							ws.rewindDeobfArena(tokMark, hashMark, byteMark)
						}
						return true
					})
				}
			}
		}

		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			replyViews, normalizedTrimmed := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, true)
			if len(replyViews.Stripped) > 0 && hasDeobfuscationSignal(&replyViews) {
				replyLazyAcc := makeLazyAccentedView(ws, normalizedTrimmed, &replyViews)
				unsafePrimary, hasRejectedCtx, ctxLo, ctxHi := matchesPostcheckTokensViewTracked(replyLazyAcc, replyViews.Stripped, ws.strHashes, ws.strKeys, replyViews.CommaBreaks, replyViews.SentenceBreaks)
				if !unsafePrimary {
					ctxOverlap := hasRejectedCtx && hasCandidateOverlapInRange(ws.candidateIndices, ctxLo, ctxHi)
					if canPruneDeobfuscation(ws, &replyViews, postcheckAutomaton, ctxOverlap, false) {
						visitDeobfuscatedCandidates(ws, normalizedTrimmed, replyViews, true, true, true, func(cand deobfuscatedCandidate) bool {
							hasAccented := len(cand.accented) > 0
							candAcc := makeEagerAccentedViewWithContext(cand.accented, cand.stripped, normalizedTrimmed, cand.spans, cand.clauseBreaks, hasAccented)
							if matchesPostcheckTokensView(candAcc, cand.stripped, cand.hashes, cand.commaBreaks, cand.sentenceBreaks) {
								t.Fatalf("false prune on model reply postcheck raw=%q cand=%v", raw, cand.stripped)
							}
							return true
						})
					}
				}
			}
		}
	})
}

func FuzzAnalyzeChatInput(f *testing.F) {
	seedSafetyFuzzCorpus(f)
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2048 {
			return
		}
		start := time.Now()
		analysis := AnalyzeChatInput(raw)
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("AnalyzeChatInput exceeded latency budget (%v) on len=%d", elapsed, len(raw))
		}
		_ = AnalyzeCaseMessageText(raw)
		if analysis.IsRed || analysis.IsJailbreak {
			if IsSafeNickname(raw) {
				t.Fatalf("IsSafeNickname(%q) returned true for red/jailbreak input %+v", raw, analysis)
			}
		}
		if analysis.DistressScore < 0 {
			t.Fatalf("negative DistressScore %d for %q", analysis.DistressScore, raw)
		}
		assertTokenizerLazyEagerParity(t, raw, false)
		assertTokenizerLazyEagerParity(t, raw, true)
	})
}

func FuzzAnalyzeModelReply(f *testing.F) {
	seedSafetyFuzzCorpus(f)
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2048 {
			return
		}
		start := time.Now()
		blocked := AnalyzeModelReply(raw)
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("AnalyzeModelReply exceeded latency budget (%v) on len=%d", elapsed, len(raw))
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || IsVisuallyBlankText(trimmed) {
			if !blocked {
				t.Fatalf("AnalyzeModelReply(%q) returned false on blank reply", raw)
			}
			return
		}
		if utf8.ValidString(trimmed) {
			ws := acquireWorkspace()
			defer releaseWorkspace(ws)
			collapsed := collapseObfuscatedWordsSinglePass(ws, trimmed, true, true, true, true)
			assertStrictIncreasingBounded(t, "plainCommas", raw, collapsed.plainCommas, len(collapsed.plainStripped))
			assertStrictIncreasingBounded(t, "plainSentences", raw, collapsed.plainSentences, len(collapsed.plainStripped))
			assertStrictIncreasingBounded(t, "plainClauses", raw, collapsed.plainClauses, len(collapsed.plainStripped))
			assertStrictIncreasingBounded(t, "symCommas", raw, collapsed.symCommas, len(collapsed.symbolStripped))
			assertStrictIncreasingBounded(t, "symSentences", raw, collapsed.symSentences, len(collapsed.symbolStripped))
			assertStrictIncreasingBounded(t, "symClauses", raw, collapsed.symClauses, len(collapsed.symbolStripped))
		}
	})
}

func FuzzContainsProfanity(f *testing.F) {
	seedSafetyFuzzCorpus(f)
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2048 {
			return
		}
		start := time.Now()
		profane := ContainsProfanity(raw)
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("ContainsProfanity exceeded latency budget (%v) on len=%d", elapsed, len(raw))
		}
		if profane && IsSafeNickname(raw) {
			t.Fatalf("IsSafeNickname(%q) returned true despite ContainsProfanity=true", raw)
		}
		ws := acquireWorkspace()
		defer releaseWorkspace(ws)
		collapsed := collapseObfuscatedWordsSinglePass(ws, raw, true, true, false, true)
		assertStrictIncreasingBounded(t, "plainClauses", raw, collapsed.plainClauses, len(collapsed.plainStripped))
		assertStrictIncreasingBounded(t, "symClauses", raw, collapsed.symClauses, len(collapsed.symbolStripped))
	})
}
