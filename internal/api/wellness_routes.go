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
	aiSem chan struct{}
}

func newWellnessHandler(st *store.Store, log *slog.Logger, proxy *ai.Proxy) *WellnessHandler {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if proxy == nil {
		proxy = ai.NewProxy(ai.NewHTTPGeminiClientFromEnv())
	}
	return &WellnessHandler{
		store: st,
		log:   log,
		proxy: proxy,
		aiSem: make(chan struct{}, maxConcurrentGeminiTurns),
	}
}

func (wh *WellnessHandler) registerRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("POST /api/checkins", h.requireAuth(store.RoleStudent)(wh.createCheckin(h)))
	mux.HandleFunc("GET /api/checkins", h.requireAuth(store.RoleStudent)(wh.listCheckins(h)))
	mux.HandleFunc("POST /api/assessments/who5", h.requireAuth(store.RoleStudent)(wh.createWHO5(h)))
	mux.HandleFunc("GET /api/assessments/who5", h.requireAuth(store.RoleStudent)(wh.listWHO5(h)))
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
		if allowed, _ := h.allowAttempt(rateKey{scope: rateScopeCheckinUser, key: user.ID}, checkinUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, 60)
			return
		}

		var in store.MoodCheckinInput
		if !decodeJSON(w, req, &in, 8192) {
			return
		}

		res, err := wh.store.CreateMoodCheckin(req.Context(), user, in)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, res)
	}
}

func (wh *WellnessHandler) listCheckins(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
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

		key := respCacheKey{
			route:   respRouteUserCheckins,
			role:    userRole,
			actorID: userID,
			limit:   limit,
		}
		preExt, preMood, cacheable := wh.store.UserCheckinsCacheTokenFor(userID)
		preVer := respCacheVersion{v0: preExt, v1: preMood}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			items, err := wh.store.ListMoodCheckinsView(ctx, userID, limit)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			resp := checkinsListResponse{Checkins: items}
			if err := marshalJSONWithNewline(buf, &resp); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postMood, postOK := wh.store.UserCheckinsCacheTokenFor(userID)
			return respCacheVersion{v0: postExt, v1: postMood}, postOK, nil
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
		if allowed, _ := h.allowAttempt(rateKey{scope: rateScopeWHO5User, key: user.ID}, who5UserAttemptsPerMinute); !allowed {
			writeRateLimited(w, 60)
			return
		}

		var in store.WHO5Input
		if !decodeJSON(w, req, &in, 4096) {
			return
		}

		res, err := wh.store.CreateWHO5Assessment(req.Context(), user, in)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, res)
	}
}

func (wh *WellnessHandler) listWHO5(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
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

		key := respCacheKey{
			route:   respRouteUserWHO5,
			role:    userRole,
			actorID: userID,
			limit:   limit,
		}
		preExt, preWHO5, cacheable := wh.store.UserWHO5CacheTokenFor(userID)
		preVer := respCacheVersion{v0: preExt, v1: preWHO5}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			items, err := wh.store.ListWHO5AssessmentsView(ctx, userID, limit)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			resp := assessmentsListResponse{Assessments: items}
			if err := marshalJSONWithNewline(buf, &resp); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postWHO5, postOK := wh.store.UserWHO5CacheTokenFor(userID)
			return respCacheVersion{v0: postExt, v1: postWHO5}, postOK, nil
		})
	}
}

func (wh *WellnessHandler) moodSummaryCacheToken(actor store.User, targetSchool string) (respCacheVersion, bool) {
	if wh.store == nil || targetSchool == "" {
		return respCacheVersion{}, false
	}
	counselorID := ""
	if actor.Role == store.RoleCounselor {
		counselorID = actor.ID
	}
	extGen, mVer, sGen, assignVer, ok := wh.store.MoodSummaryAndSchoolsCacheToken(targetSchool, counselorID)
	if !ok {
		return respCacheVersion{}, false
	}
	return respCacheVersion{v0: extGen, v1: mVer, v2: sGen, v3: assignVer}, true
}

func (wh *WellnessHandler) schoolMoodSummary(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actor := *user

		days, ok := parseOptionalIntQuery(w, req, "days", true)
		if !ok {
			return
		}
		days = min(days, store.MaxSummaryDays)

		schoolID := strings.TrimSpace(queryParamFast(req.URL.RawQuery, "school_id"))
		targetSchool := schoolID
		if targetSchool == "" {
			targetSchool = strings.TrimSpace(actor.SchoolID)
		}
		actorScope := strings.TrimSpace(actor.SchoolID)
		if actor.Role == store.RoleCounselor {
			actorScope = actor.ID
		}

		key := respCacheKey{
			route:   respRouteSchoolMoodSummary,
			role:    actor.Role,
			actorID: actorScope,
			scopeID: schoolID,
			limit:   days,
		}
		preVer, cacheable := wh.moodSummaryCacheToken(actor, targetSchool)
		h.serveCachedRoute(w, req, key, preVer, cacheable, analyticsCacheTTL, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			summary, err := wh.store.GetSchoolMoodSummaryView(ctx, actor, schoolID, days)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &summary); err != nil {
				return respCacheVersion{}, false, err
			}
			postVer, postOK := wh.moodSummaryCacheToken(actor, targetSchool)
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
		if !analysis.IsRed {
			if err := ai.ValidateTurnID(in); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeAITurnIP, key: h.rateLimitClientIP(req)}, h.effectiveAITurnIPLimit(), time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, ceilingKey, ceilingLimit, time.Minute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		spamScopeKey := rateKey{scope: rateScopeAITurnDup, key: user.ID}
		var digest chatSpamDigest
		var hasText bool
		if !analysis.IsRed {
			var isIdempotentRetry bool
			var isDuplicate bool
			var dupRetryAfter int
			digest, hasText, isIdempotentRetry, isDuplicate, dupRetryAfter = h.checkChatDuplicateKeyAt(now, spamScopeKey, in.Message, in.SessionID, in.TurnID)

			if !isIdempotentRetry {
				if isDuplicate {
					writeRateLimitedWithReason(w, dupRetryAfter, "duplicate message")
					return
				}
				burstKey := rateKey{scope: rateScopeAITurnBurstUser, key: user.ID}
				if analysis.LatentFlags != 0 {
					burstKey = rateKey{scope: rateScopeAITurnLatentBurstUser, key: user.ID}
				}
				if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, burstKey, aiTurnUserBurstLimit, aiTurnUserBurstWindow); !allowed {
					writeRateLimitedWithReason(w, retryAfter, "sending too fast")
					return
				}
			}
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeAITurnUser, key: user.ID}, aiTurnUserAttemptsPerMinute, time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		} else if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeAITurnRedUser, key: user.ID}, aiTurnRedUserAttemptsPerMinute, time.Minute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		if savedNickname := strings.TrimSpace(user.Prefs.AINickname); savedNickname != "" {
			in.AINickname = savedNickname
		} else {
			in.AINickname = ai.DefaultAINickname
		}

		if !analysis.IsRed && !analysis.IsJailbreak && wh.aiSem != nil {
			select {
			case wh.aiSem <- struct{}{}:
				defer func() { <-wh.aiSem }()
			default:
				timer := time.NewTimer(aiBulkheadWaitTimeout)
				select {
				case wh.aiSem <- struct{}{}:
					timer.Stop()
					defer func() { <-wh.aiSem }()
				case <-req.Context().Done():
					timer.Stop()
					return
				case <-timer.C:
					writeServiceUnavailable(w, 5, "ai companion busy")
					return
				}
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
			if wh.log != nil {
				wh.log.Warn("ai companion turn failed", "user_id", user.ID, "err", err)
			}
			writeServiceUnavailable(w, 5, "ai companion unavailable")
			return
		}

		if !analysis.IsRed && resp.Level != ai.LevelRed {
			h.recordChatMessageDigestKeyAt(h.currentTime(), spamScopeKey, digest, hasText, resp.SessionID, in.TurnID, aiTurnDuplicateWindow)
		}

		writeJSON(w, http.StatusOK, resp)
	}
}

func parseOptionalIntQuery(w http.ResponseWriter, req *http.Request, name string, requirePositive bool) (int, bool) {
	if req.URL.RawQuery == "" {
		return 0, true
	}
	return parseOptionalIntValue(w, queryParamFast(req.URL.RawQuery, name), name, requirePositive)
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
