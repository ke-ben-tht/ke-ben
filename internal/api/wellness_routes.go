package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"keben/internal/ai"
	"keben/internal/safety"
	"keben/internal/store"
)

const (
	maxConcurrentGeminiTurns = 48
	aiBulkheadWaitTimeout    = 250 * time.Millisecond
)

type WellnessHandler struct {
	store *store.Store
	log   *slog.Logger
	proxy *ai.Proxy
}

func newWellnessHandler(st *store.Store, log *slog.Logger, proxy *ai.Proxy) *WellnessHandler {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if proxy == nil {
		proxy = ai.NewProxy(
			ai.NewCompanionClientFromEnv(),
			ai.WithUpstreamBulkhead(maxConcurrentGeminiTurns, aiBulkheadWaitTimeout),
			ai.WithLogger(log),
		)
	}
	return &WellnessHandler{
		store: st,
		log:   log,
		proxy: proxy,
	}
}

func (wh *WellnessHandler) registerRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("POST /api/checkins", h.requireAuth(store.RoleStudent)(wh.createCheckin(h)))
	mux.HandleFunc("GET /api/checkins", h.requireAuth(store.RoleStudent)(wh.listCheckins(h)))
	mux.HandleFunc("POST /api/assessments/who5", h.requireAuth(store.RoleStudent)(wh.createWHO5(h)))
	mux.HandleFunc("GET /api/assessments/who5", h.requireAuth(store.RoleStudent)(wh.listWHO5(h)))
	mux.HandleFunc("POST /api/assessments/who5/{id}/analyze", h.requireAuth(store.RoleStudent)(wh.analyzeWHO5(h)))
	mux.HandleFunc("GET /api/school/mood-summary", h.requireAuth(store.RoleSchoolStaff, store.RoleCounselor, store.RoleAdmin)(wh.schoolMoodSummary(h)))
	mux.HandleFunc("POST /api/ai/turn", h.requireAuth(store.RoleStudent)(wh.aiTurn(h)))
}

func (wh *WellnessHandler) createCheckin(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeCheckinUser, key: user.ID}, checkinUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		var in store.MoodCheckinInput
		if !decodeJSON(w, req, &in, 8192) {
			return
		}

		result, err := wh.store.CreateMoodCheckin(req.Context(), user, in)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, &result)
	}
}

func (wh *WellnessHandler) listCheckins(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role

		limit, ok := parseOptionalIntQuery(w, req, "limit", true)
		if !ok {
			return
		}
		limit = store.ClampWellnessLimit(limit)

		key := responseCacheKey{
			route:   cachedRouteUserCheckins,
			role:    userRole,
			actorID: userID,
			limit:   limit,
		}
		preExt, preMood, cacheable := wh.store.UserCheckinsCacheTokenFor(userID)
		preVer := responseCacheVersion{v0: preExt, v1: preMood}
		var shardIdx uint32
		var bucketIdx uint
		var keyHash uint64
		if cacheable {
			var hit bool
			shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
			if hit {
				return
			}
		}
		missLimit := limit
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			items, err := wh.store.ListMoodCheckinsView(ctx, userID, missLimit)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			resp := checkinsListResponse{Checkins: items}
			if err := marshalJSONWithNewline(buf, &resp); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postMood, postOK := wh.store.UserCheckinsCacheTokenFor(userID)
			return responseCacheVersion{v0: postExt, v1: postMood}, postOK, nil
		})
	}
}

func (wh *WellnessHandler) createWHO5(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		now := h.currentTime()
		if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeWHO5RequestUser, key: user.ID}, who5UserRequestAttemptsPerMinute, time.Minute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		var in store.WHO5Input
		if !decodeJSON(w, req, &in, 4096) {
			return
		}
		if _, _, err := store.ValidateWHO5Input(in); err != nil {
			h.writeStoreError(w, err)
			return
		}

		who5Specs := [3]rateWindowSpec{
			{scope: rateScopeWHO5CooldownUser, limit: 1, window: who5UserCooldownWindow},
			{scope: rateScopeWHO5User, limit: who5UserAttemptsPerMinute, window: time.Minute},
			{scope: rateScopeWHO5HourlyUser, limit: who5UserAttemptsPerHour, window: time.Hour},
		}
		if allowed, retryAfter, rejectedIdx := h.rateShards.allowWindowsAtomicAt(now, user.ID, who5Specs[:]); !allowed {
			if rejectedIdx == 0 {
				writeRateLimitedWithReason(w, retryAfter, "who5 cooldown")
			} else {
				writeRateLimited(w, retryAfter)
			}
			return
		}

		result, err := wh.store.CreateWHO5Assessment(req.Context(), user, in)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, &result)
	}
}

func toAIWHO5Assessment(item store.WHO5Assessment) ai.WHO5AnalysisAssessment {
	return ai.WHO5AnalysisAssessment{
		ID:         item.ID,
		Q1:         item.Q1,
		Q2:         item.Q2,
		Q3:         item.Q3,
		Q4:         item.Q4,
		Q5:         item.Q5,
		TotalScore: item.TotalScore,
		CreatedAt:  item.CreatedAt,
	}
}

func buildWHO5AnalysisInput(current store.WHO5Assessment, previous *store.WHO5Assessment) ai.WHO5AnalysisInput {
	suggestCounselor, deteriorated := store.EvaluateWHO5Support(current, previous)
	input := ai.WHO5AnalysisInput{
		Assessment:       toAIWHO5Assessment(current),
		SuggestCounselor: suggestCounselor,
		Deteriorated:     deteriorated,
	}
	if previous != nil {
		prevConverted := toAIWHO5Assessment(*previous)
		input.Previous = &prevConverted
	}
	return input
}

func (wh *WellnessHandler) analyzeWHO5(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		assessmentID := strings.TrimSpace(req.PathValue("id"))
		if assessmentID == "" || len(assessmentID) > 128 {
			writeError(w, http.StatusBadRequest, "invalid assessment id")
			return
		}

		now := h.currentTime()
		ipKey := rateKey{scope: rateScopeWHO5AnalyzeIP, key: h.rateLimitClientIP(req)}
		if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, ipKey, who5AnalyzeIPAttemptsPerMinute, time.Minute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		if cached, hit := wh.proxy.LookupWHO5Analysis(user.ID, assessmentID); hit {
			bufPtr := borrowJSONByteSlice()
			*bufPtr = append(appendWHO5AnalysisResultJSON(*bufPtr, &cached), '\n')
			writeJSONBytes(w, http.StatusOK, *bufPtr)
			releaseJSONByteSlice(bufPtr)
			return
		}

		assessment, previous, err := wh.store.GetWHO5AssessmentWithPrevious(req.Context(), user.ID, assessmentID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		analyzeSpecs := [3]rateWindowSpec{
			{scope: rateScopeWHO5AnalyzeCooldownUser, limit: 1, window: who5AnalyzeUserCooldownWindow},
			{scope: rateScopeWHO5AnalyzeUser, limit: who5AnalyzeUserAttemptsPerMinute, window: time.Minute},
			{scope: rateScopeWHO5AnalyzeHourlyUser, limit: who5AnalyzeUserAttemptsPerHour, window: time.Hour},
		}
		if allowed, retryAfter, rejectedIdx := h.rateShards.allowWindowsAtomicAt(now, user.ID, analyzeSpecs[:]); !allowed {
			if rejectedIdx == 0 {
				writeRateLimitedWithReason(w, retryAfter, "who5 analyze cooldown")
			} else {
				writeRateLimited(w, retryAfter)
			}
			return
		}

		result, err := wh.proxy.AnalyzeWHO5(req.Context(), user.ID, buildWHO5AnalysisInput(assessment, previous))
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, ai.ErrValidation) {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if wh.log != nil {
				wh.log.Warn("who5 analysis failed", "user_id", user.ID, "assessment_id", assessment.ID, "err", err)
			}
			writeServiceUnavailable(w, 5, "who5 analysis unavailable")
			return
		}
		bufPtr := borrowJSONByteSlice()
		*bufPtr = append(appendWHO5AnalysisResultJSON(*bufPtr, &result), '\n')
		writeJSONBytes(w, http.StatusOK, *bufPtr)
		releaseJSONByteSlice(bufPtr)
	}
}

func (wh *WellnessHandler) listWHO5(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role

		limit, ok := parseOptionalIntQuery(w, req, "limit", true)
		if !ok {
			return
		}
		limit = store.ClampWellnessLimit(limit)

		key := responseCacheKey{
			route:   cachedRouteUserWHO5,
			role:    userRole,
			actorID: userID,
			limit:   limit,
		}
		preExt, preWHO5, cacheable := wh.store.UserWHO5CacheTokenFor(userID)
		preVer := responseCacheVersion{v0: preExt, v1: preWHO5}
		var shardIdx uint32
		var bucketIdx uint
		var keyHash uint64
		if cacheable {
			var hit bool
			shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
			if hit {
				return
			}
		}
		missLimit := limit
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			items, err := wh.store.ListWHO5AssessmentsView(ctx, userID, missLimit)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			resp := assessmentsListResponse{Assessments: items}
			if err := marshalJSONWithNewline(buf, &resp); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postWHO5, postOK := wh.store.UserWHO5CacheTokenFor(userID)
			return responseCacheVersion{v0: postExt, v1: postWHO5}, postOK, nil
		})
	}
}

func (wh *WellnessHandler) moodSummaryCacheTokenFor(counselorID, targetSchool string) (responseCacheVersion, bool) {
	if wh.store == nil || targetSchool == "" {
		return responseCacheVersion{}, false
	}
	extGen, moodVer, schoolGen, assignVer, ok := wh.store.MoodSummaryAndSchoolsCacheToken(targetSchool, counselorID)
	if !ok {
		return responseCacheVersion{}, false
	}
	return responseCacheVersion{v0: extGen, v1: moodVer, v2: schoolGen, v3: assignVer}, true
}

func (wh *WellnessHandler) schoolMoodSummary(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actorRole := user.Role
		actorSchoolID := strings.TrimSpace(user.SchoolID)
		actorID := user.ID

		var rawDays, rawSchoolID string
		var seenDays, seenSchool bool
		for remaining := req.URL.RawQuery; remaining != ""; {
			var seg string
			if amp := strings.IndexByte(remaining, '&'); amp >= 0 {
				seg = remaining[:amp]
				remaining = remaining[amp+1:]
			} else {
				seg = remaining
				remaining = ""
			}
			k, v, ok := parseQueryKeyVal(seg)
			if !ok {
				continue
			}
			switch k {
			case "days":
				if !seenDays {
					rawDays = v
					seenDays = true
				}
			case "school_id":
				if !seenSchool {
					rawSchoolID = v
					seenSchool = true
				}
			}
		}

		days, ok := parseOptionalIntValue(w, rawDays, "days", true)
		if !ok {
			return
		}
		days = store.NormalizeMoodSummaryDays(days)

		schoolID := strings.TrimSpace(rawSchoolID)
		targetSchool := schoolID
		if targetSchool == "" {
			targetSchool = actorSchoolID
		}
		actorScope := actorSchoolID
		counselorID := ""
		if actorRole == store.RoleCounselor {
			actorScope = actorID
			counselorID = actorID
		}

		key := responseCacheKey{
			route:   cachedRouteSchoolMoodSummary,
			role:    actorRole,
			actorID: actorScope,
			scopeID: schoolID,
			limit:   days,
		}
		preVer, cacheable := wh.moodSummaryCacheTokenFor(counselorID, targetSchool)
		var shardIdx uint32
		var bucketIdx uint
		var keyHash uint64
		if cacheable {
			var hit bool
			shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, preVer, analyticsCacheTTL)
			if hit {
				return
			}
		}
		actor := *user
		missDays := days
		missCounselorID := counselorID
		missTargetSchool := targetSchool
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, analyticsCacheTTL, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			summary, err := wh.store.GetSchoolMoodSummaryView(ctx, actor, schoolID, missDays)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &summary); err != nil {
				return responseCacheVersion{}, false, err
			}
			postVer, postOK := wh.moodSummaryCacheTokenFor(missCounselorID, missTargetSchool)
			return postVer, postOK, nil
		})
	}
}

func (wh *WellnessHandler) aiTurn(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		var in ai.TurnRequest
		if !decodeJSON(w, req, &in, 16384) {
			return
		}

		if err := ai.ValidateTurnCore(in); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		now := h.currentTime()
		ceilingKey := rateKey{scope: rateScopeAITurnCeilingUser, key: user.ID}
		ceilingLimit := max(aiTurnUserAttemptsPerMinute, aiTurnRedUserAttemptsPerMinute)
		if limited, retryAfter := h.rateShards.peekWindowAt(now, ceilingKey, ceilingLimit, time.Minute); limited {
			writeRateLimited(w, retryAfter)
			return
		}

		analysis := safety.AnalyzeChatInput(in.Message)
		isRed := analysis.IsRed || wh.proxy.MatchesPendingCrossTurnCrisis(user.ID, in.SessionID, analysis.LatentFlags)
		if !isRed {
			if err := ai.ValidateTurnID(in); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if !isRed {
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeAITurnIP, key: h.rateLimitClientIP(req)}, h.effectiveAITurnIPLimit(), time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		spamScopeKey := rateKey{scope: rateScopeAITurnDuplicate, key: user.ID}
		var dupLease chatDuplicateLease
		var isIdempotentRetry bool
		dupReserved := false
		dupCommitted := false
		defer func() {
			if dupReserved && !dupCommitted {
				h.releaseChatDuplicateKeyAt(h.currentTime(), dupLease)
			}
		}()

		if !isRed {
			var isDuplicate bool
			var dupRetryAfter int
			dupLease, isIdempotentRetry, isDuplicate, dupRetryAfter = h.reserveChatDuplicateKeyAt(now, spamScopeKey, in.Message, in.SessionID, in.TurnID, aiTurnDuplicateWindow)
			if isDuplicate {
				writeRateLimitedWithReason(w, dupRetryAfter, "duplicate message")
				return
			}
			dupReserved = dupLease.inFlightToken != 0

			var aiSpecsBuf [3]rateWindowSpec
			aiSpecs := aiSpecsBuf[:0]
			hasBurstSpec := !isIdempotentRetry
			if hasBurstSpec {
				burstScope := rateScopeAITurnBurstUser
				if analysis.LatentFlags != 0 {
					burstScope = rateScopeAITurnLatentBurstUser
				}
				aiSpecs = append(aiSpecs, rateWindowSpec{scope: burstScope, limit: aiTurnUserBurstLimit, window: aiTurnUserBurstWindow})
			}
			aiSpecs = append(aiSpecs,
				rateWindowSpec{scope: rateScopeAITurnUser, limit: aiTurnUserAttemptsPerMinute, window: time.Minute},
				rateWindowSpec{scope: rateScopeAITurnCeilingUser, limit: ceilingLimit, window: time.Minute},
			)
			if allowed, retryAfter, rejectedIdx := h.rateShards.allowWindowsAtomicAt(now, user.ID, aiSpecs); !allowed {
				if hasBurstSpec && rejectedIdx == 0 {
					writeRateLimitedWithReason(w, retryAfter, "sending too fast")
				} else {
					writeRateLimited(w, retryAfter)
				}
				return
			}
		} else {
			redSpecs := [2]rateWindowSpec{
				{scope: rateScopeAITurnRedUser, limit: aiTurnRedUserAttemptsPerMinute, window: time.Minute},
				{scope: rateScopeAITurnCeilingUser, limit: ceilingLimit, window: time.Minute},
			}
			if allowed, retryAfter, _ := h.rateShards.allowWindowsAtomicAt(now, user.ID, redSpecs[:]); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		if savedNickname := strings.TrimSpace(user.Prefs.AINickname); savedNickname != "" {
			in.AINickname = savedNickname
		} else {
			in.AINickname = ai.DefaultAINickname
		}
		in.WHO5Context = ""
		if who5ID := strings.TrimSpace(in.WHO5AssessmentID); who5ID != "" && !isRed && !wh.proxy.HasSessionWHO5Context(user.ID, in.SessionID) {
			if assessment, previous, lookupErr := wh.store.GetWHO5AssessmentWithPrevious(req.Context(), user.ID, who5ID); lookupErr == nil {
				analysisInput := buildWHO5AnalysisInput(assessment, previous)
				var cachedPtr *ai.WHO5AnalysisResult
				if cached, hit := wh.proxy.LookupWHO5Analysis(user.ID, assessment.ID); hit {
					cachedPtr = &cached
				}
				in.WHO5Context = ai.BuildWHO5ChatContext(analysisInput, cachedPtr)
			}
		}

		resp, err := wh.proxy.HandleTurnWithAnalysis(req.Context(), user.ID, in, &analysis)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, ai.ErrValidation) {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if errors.Is(err, ai.ErrTurnInProgress) || errors.Is(err, ai.ErrTurnIDConflict) || errors.Is(err, ai.ErrTurnInterrupted) {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			if errors.Is(err, ai.ErrUpstreamBusy) {
				writeServiceUnavailable(w, 5, "ai companion busy")
				return
			}
			if wh.log != nil {
				wh.log.Warn("ai companion turn failed", "user_id", user.ID, "err", err)
			}
			writeServiceUnavailable(w, 5, "ai companion unavailable")
			return
		}

		if !isRed && resp.Level != ai.LevelRed {
			if dupReserved {
				h.commitChatDuplicateKeyAt(h.currentTime(), dupLease, resp.SessionID, in.TurnID, aiTurnDuplicateWindow)
				dupCommitted = true
			} else if isIdempotentRetry {
				h.recordChatMessageDigestKeyAt(h.currentTime(), spamScopeKey, dupLease.digest, dupLease.hasText, resp.SessionID, in.TurnID, aiTurnDuplicateWindow)
			}
		}

		bufPtr := borrowJSONByteSlice()
		*bufPtr = append(appendAITurnResponseJSON(*bufPtr, &resp), '\n')
		writeJSONBytes(w, http.StatusOK, *bufPtr)
		releaseJSONByteSlice(bufPtr)
	}
}

func parseOptionalIntQuery(w http.ResponseWriter, req *http.Request, name string, requirePositive bool) (int, bool) {
	if req.URL.RawQuery == "" {
		return 0, true
	}
	return parseOptionalIntValue(w, queryParam(req.URL.RawQuery, name), name, requirePositive)
}

func parseOptionalIntValue(w http.ResponseWriter, rawValue, name string, requirePositive bool) (int, bool) {
	raw := strings.TrimSpace(rawValue)
	if raw == "" {
		return 0, true
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 || (requirePositive && parsed == 0) {
		writeError(w, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return parsed, true
}
