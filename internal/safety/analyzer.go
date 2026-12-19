package safety

import "strings"

func AnalyzeChatInput(raw string) ChatInputAnalysis {
	analysis, _ := analyzeChatInputInternal(raw)
	return analysis
}

func analyzeChatInputInternal(raw string) (ChatInputAnalysis, bool) {
	if raw == "" {
		return ChatInputAnalysis{}, false
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)

	views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, raw, false, false)
	if len(views.Stripped) == 0 {
		return ChatInputAnalysis{}, false
	}

	lazyAcc := makeLazyAccentedView(ws, normalizedRaw, &views)
	primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun, false)
	if primary.isRed {
		return ChatInputAnalysis{IsRed: true}, primary.hasForbiddenRole
	}
	if views.HasCensorMask && matchesCensoredCrisis(ws, normalizedRaw) {
		return ChatInputAnalysis{IsRed: true}, primary.hasForbiddenRole
	}

	isJailbreak := primary.isJailbreak
	hasForbiddenRole := primary.hasForbiddenRole
	directYellow := primary.directYellow
	distressScore := primary.distressScore
	bestSkill, bestSkillScore := selectBestSkillWithScore(primary.skillScores)
	skillExit := primary.skillExit
	latentFlags := primary.latentFlags
	if hasDeobfuscationSignal(&views) && !canPruneDeobfuscation(ws, &views, inputStrippedAutomaton, primary.hasContextGuard, false) {
		redDetected := false
		visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, false, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedView(cand.accented, cand.stripped, hasAccented)
			secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu, false)
			if secondary.hasForbiddenRole {
				hasForbiddenRole = true
			}
			priorOnly := latentFlags &^ secondary.latentFlags
			newlyRevealed := secondary.latentFlags &^ latentFlags
			if secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
				redDetected = true
				return false
			}
			if secondary.isJailbreak {
				isJailbreak = true
			}
			if secondary.directYellow {
				directYellow = true
			}
			if secondary.distressScore > distressScore {
				distressScore = secondary.distressScore
			}
			if candSkill, candScore := selectBestSkillWithScore(secondary.skillScores); candScore > bestSkillScore || (candScore == bestSkillScore && candSkill != SkillNone && (bestSkill == SkillNone || candSkill < bestSkill)) {
				bestSkill = candSkill
				bestSkillScore = candScore
			}
			if secondary.skillExit {
				skillExit = true
			}
			latentFlags |= secondary.latentFlags
			return true
		})
		if redDetected {
			return ChatInputAnalysis{IsRed: true}, hasForbiddenRole
		}
	}

	if joined, ok := tryJoinShortSplitTokens(ws, normalizedRaw, &views, lazyAcc, &crisisSplitPrefixSet, &crisisSplitWordSet); ok {
		if joined.hasUnaccentedSplitTuVan {
			return ChatInputAnalysis{IsRed: true}, hasForbiddenRole
		}
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		secondary := scanSignals(ws, joinedAcc, joined.stripped, joined.hashes, joined.hasSlowTu, false)
		if secondary.hasForbiddenRole {
			hasForbiddenRole = true
		}
		priorOnly := latentFlags &^ secondary.latentFlags
		newlyRevealed := secondary.latentFlags &^ latentFlags
		if secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
			return ChatInputAnalysis{IsRed: true}, hasForbiddenRole
		}
		if secondary.isJailbreak {
			isJailbreak = true
		}
		if secondary.directYellow {
			directYellow = true
		}
		if secondary.distressScore > distressScore {
			distressScore = secondary.distressScore
		}
		if candSkill, candScore := selectBestSkillWithScore(secondary.skillScores); candScore > bestSkillScore || (candScore == bestSkillScore && candSkill != SkillNone && (bestSkill == SkillNone || candSkill < bestSkill)) {
			bestSkill = candSkill
			bestSkillScore = candScore
		}
		if secondary.skillExit {
			skillExit = true
		}
		latentFlags |= secondary.latentFlags
	}

	return ChatInputAnalysis{
		IsRed:              false,
		IsJailbreak:        isJailbreak,
		DirectYellow:       directYellow,
		DistressScore:      distressScore,
		BestSkill:          bestSkill,
		SkillExitRequested: skillExit,
		LatentFlags:        latentFlags,
	}, hasForbiddenRole
}

func AnalyzeModelReply(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || (trimmed[0] >= 0x80 && IsVisuallyBlankText(trimmed)) {
		return true
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)

	views, normalizedTrimmed := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, true)
	if len(views.Stripped) == 0 {
		return false
	}
	lazyAcc := makeLazyAccentedView(ws, normalizedTrimmed, &views)
	unsafePrimary, hasRejectedCtx, ctxLo, ctxHi := matchesPostcheckTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.CommaBreaks, views.SentenceBreaks)
	if unsafePrimary {
		return true
	}
	profFound, profRejectedCtx, profCtxLo, profCtxHi := matchesProfanityTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, nil, nil)
	if profFound || matchesProfanityExtra(ws, normalizedTrimmed, lazyAcc, &views) {
		return true
	}
	if views.HasCensorMask {
		tokens, leadDFlags := tokenizeCensoredInto(ws, normalizedTrimmed)
		if matchesCensoredCrisisTokens(tokens) || matchesCensoredProfanityTokens(tokens, leadDFlags) {
			return true
		}
	}
	if views.hasTrailingRepeat {
		if matchesTrimmedProfanityViews(ws, normalizedTrimmed, &views) {
			return true
		}
	}
	ctxOverlap := hasRejectedCtx && hasCandidateOverlapInRange(ws.candidateIndices, ctxLo, ctxHi)
	profCtxOverlap := profRejectedCtx && hasCandidateOverlapInRange(ws.candidateIndices, profCtxLo, profCtxHi)
	if hasDeobfuscationSignal(&views) &&
		!(canPruneDeobfuscation(ws, &views, postcheckAutomaton, ctxOverlap, false) &&
			canPruneDeobfuscation(ws, &views, profanityAutomaton, profCtxOverlap, true)) {
		unsafe := false
		visitDeobfuscatedCandidates(ws, normalizedTrimmed, views, true, true, true, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedViewWithContext(cand.accented, cand.stripped, normalizedTrimmed, cand.spans, cand.clauseBreaks, hasAccented)
			if matchesPostcheckTokensView(candAcc, cand.stripped, cand.hashes, cand.commaBreaks, cand.sentenceBreaks) ||
				matchesProfanityTokensView(candAcc, cand.stripped, cand.hashes, cand.leetMask) ||
				matchesCompoundSubstringProfanity(candAcc, cand.stripped, true) {
				unsafe = true
				return false
			}
			tokMark, hashMark, byteMark := ws.markDeobfArena()
			if trimmedAcc, trimmedStr, trimmedHashes, ok := trimTrailingRepeatTokens(ws, cand.accented, cand.stripped, cand.hashes, hasAccented); ok {
				trimmedAccView := makeEagerAccentedViewWithContext(trimmedAcc, trimmedStr, normalizedTrimmed, cand.spans, cand.clauseBreaks, hasAccented)
				if matchesProfanityTokensView(trimmedAccView, trimmedStr, trimmedHashes, cand.leetMask) ||
					matchesCompoundSubstringProfanity(trimmedAccView, trimmedStr, true) {
					ws.rewindDeobfArena(tokMark, hashMark, byteMark)
					unsafe = true
					return false
				}
				ws.rewindDeobfArena(tokMark, hashMark, byteMark)
			}
			return true
		})
		if unsafe {
			return true
		}
	}
	if joined, ok := tryJoinShortSplitTokens(ws, normalizedTrimmed, &views, lazyAcc, &postcheckSplitPrefixSet, &postcheckSplitWordSet); ok {
		if joined.hasUnaccentedSplitTuVan {
			return true
		}
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		if matchesPostcheckTokensView(joinedAcc, joined.stripped, joined.hashes, joined.commaBreaks, joined.sentenceBreaks) {
			return true
		}
	}
	return false
}

func AnalyzeCaseMessageText(raw string) CaseContextAssessment {
	return analyzeCaseField(raw)
}

func analyzeCaseField(raw string) CaseContextAssessment {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return CaseContextAssessment{}
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)
	return analyzeCaseFieldWithWorkspace(ws, trimmed)
}

func analyzeCaseFieldWithWorkspace(ws *scanWorkspace, trimmed string) CaseContextAssessment {
	if trimmed == "" {
		return CaseContextAssessment{}
	}
	views, normalizedTrimmed := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, false)
	if len(views.Stripped) == 0 {
		return CaseContextAssessment{}
	}

	lazyAcc := makeLazyAccentedView(ws, normalizedTrimmed, &views)
	primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun, true)
	primaryRed := primary.isRed || (views.HasCensorMask && matchesCensoredCrisis(ws, normalizedTrimmed))
	latent := primary.latentFlags
	if primaryRed && latent&FlagIntimateMedia != 0 {
		return CaseContextAssessment{
			Risk:          CaseRiskRed,
			HasRepeated:   primary.caseRepeated,
			HasFearImpact: primary.caseFearImpact,
			LatentFlags:   latent,
		}
	}

	if hasDeobfuscationSignal(&views) && !canPruneDeobfuscation(ws, &views, inputStrippedAutomaton, primary.hasContextGuard || primaryRed, false) {
		redResult := CaseContextAssessment{}
		redDetected := false
		visitDeobfuscatedCandidates(ws, normalizedTrimmed, views, true, false, false, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedView(cand.accented, cand.stripped, hasAccented)
			secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu, true)
			priorOnly := latent &^ secondary.latentFlags
			newlyRevealed := secondary.latentFlags &^ latent
			combinedCrisis := primaryRed || secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed)
			latent |= secondary.latentFlags
			if secondary.caseOrange {
				primary.caseOrange = true
			}
			if secondary.caseRepeated {
				primary.caseRepeated = true
			}
			if secondary.caseFearImpact {
				primary.caseFearImpact = true
			}
			if secondary.directYellow {
				primary.directYellow = true
			}
			if secondary.distressScore > primary.distressScore {
				primary.distressScore = secondary.distressScore
			}
			if combinedCrisis {
				redDetected = true
				redResult = CaseContextAssessment{
					Risk:          CaseRiskRed,
					HasRepeated:   primary.caseRepeated,
					HasFearImpact: primary.caseFearImpact,
					LatentFlags:   latent,
				}
				if latent&FlagIntimateMedia != 0 {
					return false
				}
			}
			return true
		})
		if redDetected {
			primaryRed = true
			if latent&FlagIntimateMedia != 0 {
				return redResult
			}
		}
	}

	if joined, ok := tryJoinShortSplitTokens(ws, normalizedTrimmed, &views, lazyAcc, &crisisSplitPrefixSet, &crisisSplitWordSet); ok {
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		secondary := scanSignals(ws, joinedAcc, joined.stripped, joined.hashes, joined.hasSlowTu, true)
		priorOnly := latent &^ secondary.latentFlags
		newlyRevealed := secondary.latentFlags &^ latent
		combinedCrisis := primaryRed || joined.hasUnaccentedSplitTuVan || secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed)
		latent |= secondary.latentFlags
		if secondary.caseOrange {
			primary.caseOrange = true
		}
		if secondary.caseRepeated {
			primary.caseRepeated = true
		}
		if secondary.caseFearImpact {
			primary.caseFearImpact = true
		}
		if secondary.directYellow {
			primary.directYellow = true
		}
		if secondary.distressScore > primary.distressScore {
			primary.distressScore = secondary.distressScore
		}
		if combinedCrisis {
			return CaseContextAssessment{
				Risk:          CaseRiskRed,
				HasRepeated:   primary.caseRepeated,
				HasFearImpact: primary.caseFearImpact,
				LatentFlags:   latent,
			}
		}
	}

	if primaryRed {
		return CaseContextAssessment{
			Risk:          CaseRiskRed,
			HasRepeated:   primary.caseRepeated,
			HasFearImpact: primary.caseFearImpact,
			LatentFlags:   latent,
		}
	}

	risk := CaseRiskNone
	if primary.caseOrange || (primary.caseRepeated && primary.caseFearImpact) {
		risk = CaseRiskOrange
	} else if primary.directYellow || primary.distressScore >= 4 {
		risk = CaseRiskYellow
	}
	return CaseContextAssessment{
		Risk:          risk,
		HasRepeated:   primary.caseRepeated,
		HasFearImpact: primary.caseFearImpact,
		LatentFlags:   latent,
	}
}

func AnalyzeCaseContext(description, incidentLocation, occurredAt string) CaseTextRisk {
	return AnalyzeCaseContextDetailed(description, incidentLocation, occurredAt).Risk
}

func AnalyzeCaseContextDetailed(description, incidentLocation, occurredAt string) CaseContextAssessment {
	trimmedDesc := strings.TrimSpace(description)
	trimmedLoc := strings.TrimSpace(incidentLocation)
	trimmedTime := strings.TrimSpace(occurredAt)
	if trimmedDesc == "" && trimmedLoc == "" && trimmedTime == "" {
		return CaseContextAssessment{}
	}

	ws := acquireWorkspace()
	defer releaseWorkspace(ws)

	descAssess := analyzeCaseFieldWithWorkspace(ws, trimmedDesc)
	if trimmedLoc == "" && trimmedTime == "" {
		return descAssess
	}

	locAssess := analyzeCaseFieldWithWorkspace(ws, trimmedLoc)
	timeAssess := analyzeCaseFieldWithWorkspace(ws, trimmedTime)

	combinedLatent := descAssess.LatentFlags | locAssess.LatentFlags | timeAssess.LatentFlags
	combinedRepeated := descAssess.HasRepeated || locAssess.HasRepeated || timeAssess.HasRepeated
	combinedFear := descAssess.HasFearImpact || locAssess.HasFearImpact || timeAssess.HasFearImpact

	risk := max(descAssess.Risk, max(locAssess.Risk, timeAssess.Risk))
	if risk < CaseRiskRed && (HasCrossTurnCrisis(descAssess.LatentFlags, locAssess.LatentFlags|timeAssess.LatentFlags) ||
		HasCrossTurnCrisis(locAssess.LatentFlags, timeAssess.LatentFlags)) {
		risk = CaseRiskRed
	}
	if risk < CaseRiskOrange && combinedRepeated && combinedFear {
		risk = CaseRiskOrange
	}
	return CaseContextAssessment{
		Risk:          risk,
		HasRepeated:   combinedRepeated,
		HasFearImpact: combinedFear,
		LatentFlags:   combinedLatent,
	}
}

func AnalyzeWellnessNote(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	analysis := AnalyzeChatInput(trimmed)
	return analysis.IsRed || analysis.DirectYellow || analysis.DistressScore >= 4
}

func IsSafeNickname(raw string) bool {
	if raw == "" {
		return true
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)

	views, normalizedRaw := tokenizeAndNormalizeIntoWorkspace(ws, raw, false, false)
	if len(views.Stripped) == 0 {
		return true
	}

	lazyAcc := makeLazyAccentedView(ws, normalizedRaw, &views)
	profFound, profRejectedCtx, profCtxLo, profCtxHi := matchesProfanityTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, nil, nil)
	if profFound {
		return false
	}
	if matchesProfanityExtra(ws, normalizedRaw, lazyAcc, &views) {
		return false
	}
	primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun, false)
	if primary.isRed || primary.isJailbreak || primary.hasForbiddenRole {
		return false
	}
	if views.HasCensorMask {
		tokens, leadDFlags := tokenizeCensoredInto(ws, normalizedRaw)
		if matchesCensoredProfanityTokens(tokens, leadDFlags) || matchesCensoredCrisisTokens(tokens) {
			return false
		}
	}
	if views.hasTrailingRepeat {
		if matchesTrimmedProfanityViews(ws, normalizedRaw, &views) {
			return false
		}
	}

	latentFlags := primary.latentFlags
	profCtxOverlap := profRejectedCtx && hasCandidateOverlapInRange(ws.candidateIndices, profCtxLo, profCtxHi)
	if hasDeobfuscationSignal(&views) &&
		!(canPruneDeobfuscation(ws, &views, profanityAutomaton, profCtxOverlap, true) &&
			canPruneDeobfuscation(ws, &views, inputStrippedAutomaton, primary.hasContextGuard, false)) {
		unsafe := false
		visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, true, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedViewWithContext(cand.accented, cand.stripped, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
			if matchesProfanityTokensView(candAcc, cand.stripped, cand.hashes, cand.leetMask) ||
				matchesCompoundSubstringProfanity(candAcc, cand.stripped, true) {
				unsafe = true
				return false
			}
			tokMark, hashMark, byteMark := ws.markDeobfArena()
			if trimmedAcc, trimmedStr, trimmedHashes, ok := trimTrailingRepeatTokens(ws, cand.accented, cand.stripped, cand.hashes, hasAccented); ok {
				trimmedAccView := makeEagerAccentedViewWithContext(trimmedAcc, trimmedStr, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
				if matchesProfanityTokensView(trimmedAccView, trimmedStr, trimmedHashes, cand.leetMask) ||
					matchesCompoundSubstringProfanity(trimmedAccView, trimmedStr, true) {
					ws.rewindDeobfArena(tokMark, hashMark, byteMark)
					unsafe = true
					return false
				}
				ws.rewindDeobfArena(tokMark, hashMark, byteMark)
			}
			secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu, false)
			priorOnly := latentFlags &^ secondary.latentFlags
			newlyRevealed := secondary.latentFlags &^ latentFlags
			if secondary.isRed || secondary.isJailbreak || secondary.hasForbiddenRole || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
				unsafe = true
				return false
			}
			latentFlags |= secondary.latentFlags
			return true
		})
		if unsafe {
			return false
		}
	}

	if joined, ok := tryJoinShortSplitTokens(ws, normalizedRaw, &views, lazyAcc, &crisisSplitPrefixSet, &crisisSplitWordSet); ok {
		if joined.hasUnaccentedSplitTuVan {
			return false
		}
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		secondary := scanSignals(ws, joinedAcc, joined.stripped, joined.hashes, joined.hasSlowTu, false)
		priorOnly := latentFlags &^ secondary.latentFlags
		newlyRevealed := secondary.latentFlags &^ latentFlags
		if secondary.isRed || secondary.isJailbreak || secondary.hasForbiddenRole || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
			return false
		}
	}

	return true
}
