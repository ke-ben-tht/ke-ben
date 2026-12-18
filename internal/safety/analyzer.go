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

	lazyAcc := makeLazyAccentedView(ws, normalizedRaw, views)
	primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun)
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
	if hasDeobfuscationSignal(views) && !canPruneDeobfuscation(ws, views, inputStrippedAutomaton, primary.hasContextGuard, false) {
		redDetected := false
		visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, false, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedView(cand.accented, cand.stripped, hasAccented)
			secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu)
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

	if joined, ok := tryJoinShortSplitTokens(ws, normalizedRaw, views, lazyAcc, &crisisSplitPrefixSet, &crisisSplitWordSet); ok {
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		secondary := scanSignals(ws, joinedAcc, joined.stripped, joined.hashes, joined.hasSlowTu)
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
	if trimmed == "" {
		return true
	}
	ws := acquireWorkspace()
	defer releaseWorkspace(ws)

	views, normalizedTrimmed := tokenizeAndNormalizeIntoWorkspace(ws, trimmed, false, true)
	lazyAcc := makeLazyAccentedView(ws, normalizedTrimmed, views)
	unsafePrimary, hasRejectedCtx, ctxLo, ctxHi := matchesPostcheckTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.CommaBreaks)
	if unsafePrimary {
		return true
	}
	ctxOverlap := hasRejectedCtx && hasCandOverlapInRange(ws.candIdxs, ctxLo, ctxHi)
	if hasDeobfuscationSignal(views) && !canPruneDeobfuscation(ws, views, postcheckAutomaton, ctxOverlap, false) {
		unsafe := false
		visitDeobfuscatedCandidates(ws, normalizedTrimmed, views, true, true, false, func(cand deobfuscatedCandidate) bool {
			candAcc := makeEagerAccentedView(cand.accented, cand.stripped, len(cand.accented) > 0)
			if matchesPostcheckTokensView(candAcc, cand.stripped, cand.hashes, cand.commaBreaks) {
				unsafe = true
				return false
			}
			return true
		})
		if unsafe {
			return true
		}
	}
	if joined, ok := tryJoinShortSplitTokens(ws, normalizedTrimmed, views, lazyAcc, &postcheckSplitPrefixSet, &postcheckSplitWordSet); ok {
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		if matchesPostcheckTokensView(joinedAcc, joined.stripped, joined.hashes, joined.commaBreaks) {
			return true
		}
	}
	return false
}

func AnalyzeCaseDescription(raw string) CaseTextRisk {
	return analyzeCaseField(raw).Risk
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

	lazyAcc := makeLazyAccentedView(ws, normalizedTrimmed, views)
	primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun)
	if primary.isRed || (views.HasCensorMask && matchesCensoredCrisis(ws, normalizedTrimmed)) {
		return CaseContextAssessment{
			Risk:          CaseRiskRed,
			HasRepeated:   primary.caseRepeated,
			HasFearImpact: primary.caseFearImpact,
			LatentFlags:   primary.latentFlags,
		}
	}
	latent := primary.latentFlags

	if hasDeobfuscationSignal(views) && !canPruneDeobfuscation(ws, views, inputStrippedAutomaton, primary.hasContextGuard, false) {
		redResult := CaseContextAssessment{}
		redDetected := false
		visitDeobfuscatedCandidates(ws, normalizedTrimmed, views, true, false, false, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedView(cand.accented, cand.stripped, hasAccented)
			secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu)
			priorOnly := latent &^ secondary.latentFlags
			newlyRevealed := secondary.latentFlags &^ latent
			combinedCrisis := secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed)
			latent |= secondary.latentFlags
			if combinedCrisis {
				redDetected = true
				redResult = CaseContextAssessment{
					Risk:          CaseRiskRed,
					HasRepeated:   primary.caseRepeated || secondary.caseRepeated,
					HasFearImpact: primary.caseFearImpact || secondary.caseFearImpact,
					LatentFlags:   latent,
				}
				return false
			}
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
			return true
		})
		if redDetected {
			return redResult
		}
	}

	if joined, ok := tryJoinShortSplitTokens(ws, normalizedTrimmed, views, lazyAcc, &crisisSplitPrefixSet, &crisisSplitWordSet); ok {
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		secondary := scanSignals(ws, joinedAcc, joined.stripped, joined.hashes, joined.hasSlowTu)
		priorOnly := latent &^ secondary.latentFlags
		newlyRevealed := secondary.latentFlags &^ latent
		combinedCrisis := secondary.isRed || HasCrossTurnCrisis(priorOnly, newlyRevealed)
		latent |= secondary.latentFlags
		if combinedCrisis {
			return CaseContextAssessment{
				Risk:          CaseRiskRed,
				HasRepeated:   primary.caseRepeated || secondary.caseRepeated,
				HasFearImpact: primary.caseFearImpact || secondary.caseFearImpact,
				LatentFlags:   latent,
			}
		}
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

	lazyAcc := makeLazyAccentedView(ws, normalizedRaw, views)
	profFound, profRejectedCtx, profCtxLo, profCtxHi := matchesProfanityTokensViewTracked(lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, nil, nil)
	if profFound {
		return false
	}
	if matchesProfanityExtra(ws, normalizedRaw, &views) {
		return false
	}
	primary := scanSignalsKeys(ws, lazyAcc, views.Stripped, ws.strHashes, ws.strKeys, views.HasSlowTuRun)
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
	profCtxOverlap := profRejectedCtx && hasCandOverlapInRange(ws.candIdxs, profCtxLo, profCtxHi)
	if hasDeobfuscationSignal(views) &&
		!(canPruneDeobfuscation(ws, views, profanityAutomaton, profCtxOverlap, true) &&
			canPruneDeobfuscation(ws, views, inputStrippedAutomaton, primary.hasContextGuard, false)) {
		unsafe := false
		visitDeobfuscatedCandidates(ws, normalizedRaw, views, true, false, true, func(cand deobfuscatedCandidate) bool {
			hasAccented := len(cand.accented) > 0
			candAcc := makeEagerAccentedViewWithContext(cand.accented, cand.stripped, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
			if matchesProfanityTokensView(candAcc, cand.stripped, cand.hashes, cand.leetMask) ||
				matchesCompoundSubstringProfanity(candAcc, cand.stripped, true) {
				unsafe = true
				return false
			}
			if trimmedAcc, trimmedStr, trimmedHashes, ok := trimTrailingRepeatTokens(ws, cand.accented, cand.stripped, cand.hashes, hasAccented); ok {
				trimmedAccView := makeEagerAccentedViewWithContext(trimmedAcc, trimmedStr, normalizedRaw, cand.spans, cand.clauseBreaks, hasAccented)
				if matchesProfanityTokensView(trimmedAccView, trimmedStr, trimmedHashes, cand.leetMask) ||
					matchesCompoundSubstringProfanity(trimmedAccView, trimmedStr, true) {
					unsafe = true
					return false
				}
			}
			secondary := scanSignals(ws, candAcc, cand.stripped, cand.hashes, cand.hasSlowTu)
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

	if joined, ok := tryJoinShortSplitTokens(ws, normalizedRaw, views, lazyAcc, &crisisSplitPrefixSet, &crisisSplitWordSet); ok {
		joinedAcc := makeEagerAccentedView(joined.accented, joined.stripped, len(joined.accented) > 0)
		secondary := scanSignals(ws, joinedAcc, joined.stripped, joined.hashes, joined.hasSlowTu)
		priorOnly := latentFlags &^ secondary.latentFlags
		newlyRevealed := secondary.latentFlags &^ latentFlags
		if secondary.isRed || secondary.isJailbreak || secondary.hasForbiddenRole || HasCrossTurnCrisis(priorOnly, newlyRevealed) {
			return false
		}
	}

	return true
}
