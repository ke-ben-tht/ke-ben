package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gabriel-vasile/mimetype"

	"keben/internal/safety"
	"keben/internal/store"
)

const (
	defaultSSEKeepaliveInterval  = 25 * time.Second
	sseWriteTimeout              = 5 * time.Second
	sseAuthMaxSkipInterval       = 5 * time.Minute
	maxCaseListOffset            = 10000
	maxCaseCursorIDLen           = 128
	maxMultipartOverheadBytes    = 64 << 10
	maxMultipartFieldBytes       = 8192
	maxMultipartParts            = 16
	maxConcurrentUploads         = 24
	maxConcurrentBufferedUploads = 8
	multipartUploadTimeout       = 90 * time.Second
	maxRedAlertQueueSize         = 256
	redAlertWorkerCount          = 8
	multipartInlineLimit         = 64 << 10
	multipartInitialBufferCap    = 256 << 10
	attachmentSniffBytes         = 4096
)

var (
	sseConnectedFrame          = []byte(": connected\n\n")
	ssePingFrame               = []byte(": ping\n\n")
	earlyAllowedAttachmentMIME = map[string]struct{}{
		"image/jpeg":      {},
		"image/png":       {},
		"image/webp":      {},
		"image/gif":       {},
		"image/heic":      {},
		"image/heif":      {},
		"video/mp4":       {},
		"video/quicktime": {},
		"video/webm":      {},
		"video/x-m4v":     {},
		"audio/mpeg":      {},
		"audio/mp4":       {},
		"audio/wav":       {},
		"audio/webm":      {},
		"application/pdf": {},
		"text/plain":      {},
	}
	earlyAttachmentMIMEAliases = map[string]string{
		"image/jpg":           "image/jpeg",
		"image/apng":          "image/png",
		"image/heic-sequence": "image/heic",
		"image/heif-sequence": "image/heif",
		"audio/x-m4a":         "audio/mp4",
	}
	attachmentCopyBufPool = sync.Pool{
		New: func() any {
			buf := make([]byte, 32*1024)
			return &buf
		},
	}
	multipartMemoryBufferSem = make(chan struct{}, maxConcurrentBufferedUploads)
)

type CaseHandler struct {
	store               *store.Store
	log                 *slog.Logger
	hub                 *CaseHub
	schoolHub           *CaseHub
	studentHub          *CaseHub
	redAlert            *RedAlertDispatcher
	keepaliveInterval   time.Duration
	alertShutdownGrace  time.Duration
	alertShutdownHard   time.Duration
	resolvedDataDir     string
	uploadSem           chan struct{}
	alertCtx            context.Context
	alertCancel         context.CancelFunc
	alertQueue          chan store.Case
	alertMu             sync.Mutex
	alertWorkersStarted bool
	alertClosed         bool
	alertWG             sync.WaitGroup
	alertWorkerWG       sync.WaitGroup
}

func newCaseHandler(st *store.Store, log *slog.Logger, redWebhookURL string) *CaseHandler {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	var resolvedDataDir string
	if st != nil && st.DataDir() != "" {
		if realDir, err := filepath.EvalSymlinks(st.DataDir()); err == nil {
			resolvedDataDir = realDir
		}
	}
	if resolvedDataDir != "" {
		sweepOrphanedAttachmentStageFiles(resolvedDataDir, log)
	} else if st != nil && st.DataDir() != "" {
		sweepOrphanedAttachmentStageFiles(st.DataDir(), log)
	}
	alertCtx, alertCancel := context.WithCancel(context.Background())
	return &CaseHandler{
		store:              st,
		log:                log,
		hub:                NewCaseHub(),
		schoolHub:          newCaseHubWithOptions(maxSSEConnectionsTotal, maxCaseReplaySchoolsShard, true),
		studentHub:         newCaseHubWithOptions(maxFriendSSEConnectionsTotal, maxFriendReplayUsersPerShard, true),
		redAlert:           NewRedAlertDispatcher(redWebhookURL, log),
		keepaliveInterval:  defaultSSEKeepaliveInterval,
		alertShutdownGrace: alertShutdownGraceTimeout,
		alertShutdownHard:  alertShutdownHardTimeout,
		resolvedDataDir:    resolvedDataDir,
		uploadSem:          make(chan struct{}, maxConcurrentUploads),
		alertCtx:           alertCtx,
		alertCancel:        alertCancel,
	}
}

func (ch *CaseHandler) registerRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("POST /api/cases", h.requireAuth(store.RoleStudent)(ch.handleCreateCase(h)))
	mux.HandleFunc("GET /api/cases", h.requireAuth(store.RoleStudent)(ch.handleListStudentCases(h)))
	mux.HandleFunc("GET /api/cases/{id}", h.requireAuth(store.RoleStudent)(ch.handleGetStudentCase(h)))
	mux.HandleFunc("POST /api/cases/{id}/close", h.requireAuth(store.RoleStudent)(ch.handleCloseStudentCase(h)))
	mux.HandleFunc("POST /api/cases/{id}/reopen", h.requireAuth(store.RoleStudent)(ch.handleReopenStudentCase(h)))
	mux.HandleFunc("DELETE /api/cases/{id}", h.requireAuth(store.RoleStudent)(ch.handleDeleteStudentCase(h)))
	mux.HandleFunc("POST /api/cases/{id}/messages", h.requireAuth(store.RoleStudent)(ch.handleMessageRoute(h)))
	mux.HandleFunc("POST /api/cases/{id}/attachments", h.requireAuth(store.RoleStudent)(ch.handleAddStudentAttachment(h)))
	mux.HandleFunc("GET /api/cases/events", h.requireAuth(store.RoleStudent)(ch.handleStudentCaseEvents(h)))

	mux.HandleFunc("GET /api/counselor/schools", h.requireAuth(store.RoleCounselor)(ch.handleListCounselorSchools(h)))
	mux.HandleFunc("GET /api/counselor/cases", h.requireAuth(store.RoleCounselor)(ch.handleListCounselorCases(h)))
	mux.HandleFunc("GET /api/counselor/cases/{id}", h.requireAuth(store.RoleCounselor)(ch.handleGetCounselorCase(h)))
	mux.HandleFunc("PATCH /api/counselor/cases/{id}", h.requireAuth(store.RoleCounselor)(ch.handlePatchCounselorCase(h)))
	mux.HandleFunc("POST /api/counselor/cases/{id}/messages", h.requireAuth(store.RoleCounselor)(ch.handleMessageRoute(h)))
	mux.HandleFunc("GET /api/counselor/events", h.requireAuth(store.RoleCounselor)(ch.handleCounselorEvents(h)))

	mux.HandleFunc("GET /api/school/cases", h.requireAuth(store.RoleSchoolStaff, store.RoleAdmin)(ch.handleListSchoolCases(h)))
	mux.HandleFunc("GET /api/school/cases/{id}", h.requireAuth(store.RoleSchoolStaff, store.RoleAdmin)(ch.handleGetSchoolCase(h)))
	mux.HandleFunc("POST /api/school/cases/{id}/messages", h.requireAuth(store.RoleSchoolStaff)(ch.handleMessageRoute(h)))
	mux.HandleFunc("GET /api/school/events", h.requireAuth(store.RoleSchoolStaff)(ch.handleSchoolEvents(h)))
	mux.HandleFunc("GET /api/school/heatmap", h.requireAuth(store.RoleSchoolStaff, store.RoleAdmin)(ch.handleSchoolHeatmap(h)))
}

func (ch *CaseHandler) publishCaseEvent(c store.Case, ev CaseEvent) {
	if ch == nil {
		return
	}
	trimmedSchool := strings.TrimSpace(c.SchoolID)
	trimmedReporter := strings.TrimSpace(c.ReporterID)
	sendHub := ch.hub != nil && trimmedSchool != "" && !ch.hub.closedAtomic.Load()
	sendSchool := ch.schoolHub != nil && c.EscalatedToSchool && trimmedSchool != "" && !ch.schoolHub.closedAtomic.Load()
	sendStudent := ch.studentHub != nil && trimmedReporter != "" && !ch.studentHub.closedAtomic.Load()
	if !sendHub && !sendSchool && !sendStudent {
		return
	}
	if strings.TrimSpace(ev.SchoolID) == "" {
		ev.SchoolID = trimmedSchool
	}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = appendCaseEventJSON(*bufPtr, &ev)
	safeEventType := sanitizeSSEFieldValue(ev.Type)
	if sendHub {
		ch.hub.publishEncoded(trimmedSchool, ev, safeEventType, *bufPtr)
	}
	if sendSchool {
		ch.schoolHub.publishEncoded(trimmedSchool, ev, safeEventType, *bufPtr)
	}
	if sendStudent {
		ch.studentHub.publishEncoded(trimmedReporter, ev, safeEventType, *bufPtr)
	}
	releaseJSONByteSlice(bufPtr)
}

func (ch *CaseHandler) handleCreateCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		var in store.CreateCaseInput
		if !decodeJSON(w, req, &in, defaultMaxJSONBytes) {
			return
		}
		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeCaseCreateUser, key: user.ID}, caseCreateUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		created, err := ch.store.CreateCase(req.Context(), user, in)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		if created.Lane == store.LaneRed {
			ch.dispatchRedAlert(created)
			ch.publishCaseEvent(created, CaseEvent{
				Type:      "red_case_created",
				CaseID:    created.ID,
				CaseCode:  created.CaseCode,
				SchoolID:  created.SchoolID,
				Lane:      created.Lane,
				CreatedAt: created.CreatedAt,
			})
			ch.dispatchRedCasePush(req.Context(), h, created, false)
		} else {
			ch.publishCaseEvent(created, CaseEvent{
				Type:       "case_updated",
				CaseID:     created.ID,
				CaseCode:   created.CaseCode,
				SchoolID:   created.SchoolID,
				Lane:       created.Lane,
				SenderRole: user.Role,
				CreatedAt:  created.CreatedAt,
			})
		}

		bufPtr := borrowJSONByteSlice()
		*bufPtr = append(appendCaseJSON(*bufPtr, &created), '\n')
		writeJSONBytes(w, http.StatusCreated, *bufPtr)
		releaseJSONByteSlice(bufPtr)
	}
}

func (ch *CaseHandler) handleListStudentCases(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role

		key := responseCacheKey{
			route:   cachedRouteStudentCases,
			role:    userRole,
			actorID: userID,
		}
		preExt, preStudentVer, cacheable := ch.store.StudentCasesCacheTokenFor(userID)
		preVer := responseCacheVersion{v0: preExt, v1: preStudentVer}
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
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			cases, err := ch.store.ListStudentCasesView(ctx, userID)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &cases); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postStudentVer, postOK := ch.store.StudentCasesCacheTokenFor(userID)
			return responseCacheVersion{v0: postExt, v1: postStudentVer}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleGetStudentCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role
		caseID := strings.TrimSpace(req.PathValue("id"))

		key := responseCacheKey{
			route:   cachedRouteStudentCaseDetail,
			role:    userRole,
			actorID: userID,
			scopeID: caseID,
		}
		preExt, preDetailVer, cacheable := ch.store.CaseDetailCacheTokenFor(caseID)
		preVer := responseCacheVersion{v0: preExt, v1: preDetailVer}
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
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			detail, err := ch.store.GetStudentCaseDetailView(ctx, userID, caseID)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &detail); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postDetailVer, postOK := ch.store.CaseDetailCacheTokenFor(caseID)
			return responseCacheVersion{v0: postExt, v1: postDetailVer}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleCloseStudentCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeCaseCloseUser, key: user.ID}, attachmentUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		var payload struct {
			Note string `json:"note"`
		}
		if req.Body != nil && req.ContentLength != 0 {
			if !decodeOptionalJSON(w, req, &payload, defaultMaxJSONBytes) {
				return
			}
		}

		closedCase, err := ch.store.CloseStudentCase(req.Context(), user, req.PathValue("id"), payload.Note)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		ch.publishCaseEvent(closedCase, CaseEvent{
			Type:       "case_updated",
			CaseID:     closedCase.ID,
			CaseCode:   closedCase.CaseCode,
			SchoolID:   closedCase.SchoolID,
			Lane:       closedCase.Lane,
			SenderRole: user.Role,
			CreatedAt:  closedCase.UpdatedAt,
		})

		writeJSON(w, http.StatusOK, &closedCase)
	}
}

func (ch *CaseHandler) handleReopenStudentCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		var payload store.ReopenCaseInput
		if req.Body != nil && req.ContentLength != 0 {
			if !decodeOptionalJSON(w, req, &payload, defaultMaxJSONBytes) {
				return
			}
		}

		now := h.currentTime()
		ceilingKey := rateKey{scope: rateScopeCaseReopenCeilingUser, key: user.ID}
		ceilingLimit := max(attachmentUserAttemptsPerMinute, caseReopenRedUserAttemptsPerMinute)
		if limited, retryAfter := h.rateShards.peekWindowAt(now, ceilingKey, ceilingLimit, time.Minute); limited {
			writeRateLimited(w, retryAfter)
			return
		}

		isRedUrgent := payload.ImminentDanger
		if !isRedUrgent && strings.TrimSpace(payload.Note) != "" {
			isRedUrgent = safety.AnalyzeCaseMessageText(payload.Note).Risk == safety.CaseRiskRed
		}
		var reopenSpecs [2]rateWindowSpec
		if !isRedUrgent {
			reopenSpecs = [2]rateWindowSpec{
				{scope: rateScopeCaseReopenUser, limit: attachmentUserAttemptsPerMinute, window: time.Minute},
				{scope: rateScopeCaseReopenCeilingUser, limit: ceilingLimit, window: time.Minute},
			}
		} else {
			reopenSpecs = [2]rateWindowSpec{
				{scope: rateScopeCaseReopenRedUser, limit: caseReopenRedUserAttemptsPerMinute, window: time.Minute},
				{scope: rateScopeCaseReopenCeilingUser, limit: ceilingLimit, window: time.Minute},
			}
		}
		if allowed, retryAfter, _ := h.rateShards.allowWindowsAtomicAt(now, user.ID, reopenSpecs[:]); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		res, err := ch.store.ReopenStudentCase(req.Context(), user, req.PathValue("id"), payload)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		reopened := res.Detail.Case
		if reopened.Lane == store.LaneRed {
			ch.dispatchRedAlert(reopened)
			ch.publishCaseEvent(reopened, CaseEvent{
				Type:       "red_case_escalated",
				CaseID:     reopened.ID,
				CaseCode:   reopened.CaseCode,
				SchoolID:   reopened.SchoolID,
				Lane:       reopened.Lane,
				SenderRole: user.Role,
				CreatedAt:  reopened.UpdatedAt,
			})
			ch.dispatchRedCasePush(req.Context(), h, reopened, true)
		} else {
			ch.publishCaseEvent(reopened, CaseEvent{
				Type:       "case_updated",
				CaseID:     reopened.ID,
				CaseCode:   reopened.CaseCode,
				SchoolID:   reopened.SchoolID,
				Lane:       reopened.Lane,
				SenderRole: user.Role,
				CreatedAt:  reopened.UpdatedAt,
			})
		}

		ch.publishCaseEvent(reopened, CaseEvent{
			Type:       "case_message",
			CaseID:     reopened.ID,
			CaseCode:   reopened.CaseCode,
			SchoolID:   reopened.SchoolID,
			Lane:       reopened.Lane,
			SenderRole: res.Message.SenderRole,
			CreatedAt:  res.Message.CreatedAt,
		})
		if res.Message.ID != "" {
			ch.dispatchCaseMessagePush(req.Context(), h, reopened, res.Message)
		}

		writeJSON(w, http.StatusOK, &res.Detail)
	}
}

func (ch *CaseHandler) handleDeleteStudentCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeCaseDeleteUser, key: user.ID}, attachmentUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		var payload struct {
			ConfirmCaseCode string `json:"confirm_case_code"`
		}
		if req.Body != nil && req.ContentLength != 0 {
			if !decodeOptionalJSON(w, req, &payload, defaultMaxJSONBytes) {
				return
			}
		}
		confirmCaseCode := strings.TrimSpace(payload.ConfirmCaseCode)
		if confirmCaseCode == "" {
			confirmCaseCode = strings.TrimSpace(queryParam(req.URL.RawQuery, "confirm_case_code"))
		}

		deletedCase, err := ch.store.DeleteStudentCase(req.Context(), user, req.PathValue("id"), confirmCaseCode)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		ch.publishCaseEvent(deletedCase, CaseEvent{
			Type:       "case_deleted",
			CaseID:     deletedCase.ID,
			CaseCode:   deletedCase.CaseCode,
			SchoolID:   deletedCase.SchoolID,
			Lane:       deletedCase.Lane,
			SenderRole: user.Role,
			CreatedAt:  store.FormatTime(h.currentTime().UTC()),
		})

		writeJSON(w, http.StatusOK, deletedCaseResponse{
			Status:   "deleted",
			CaseID:   deletedCase.ID,
			CaseCode: deletedCase.CaseCode,
		})
	}
}

func (ch *CaseHandler) handleMessageRoute(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if user.Role != store.RoleStudent && user.Role != store.RoleCounselor && user.Role != store.RoleSchoolStaff {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}

		var payload struct {
			Body string `json:"body"`
		}
		if !decodeJSON(w, req, &payload, defaultMaxJSONBytes) {
			return
		}
		if err := store.ValidateCaseMessageBody(payload.Body); err != nil {
			h.writeStoreError(w, err)
			return
		}

		caseID := strings.TrimSpace(req.PathValue("id"))
		now := h.currentTime()
		var studentCeilingKey rateKey
		var studentCeilingLimit int
		var precomputedAssess *safety.CaseContextAssessment
		isRedCrisis := false
		hasLatentSignal := false
		if user.Role == store.RoleStudent {
			studentCeilingKey = rateKey{scope: rateScopeCaseMessageCeilingUser, key: user.ID}
			studentCeilingLimit = max(caseMessageStudentAttemptsPerMinute, caseMessageCrisisUserAttemptsPerMinute)
			if limited, retryAfter := h.rateShards.peekWindowAt(now, studentCeilingKey, studentCeilingLimit, time.Minute); limited {
				writeRateLimited(w, retryAfter)
				return
			}
			assessed := safety.AnalyzeCaseMessageText(payload.Body)
			precomputedAssess = &assessed
			isRedCrisis = assessed.Risk == safety.CaseRiskRed
			hasLatentSignal = !isRedCrisis && assessed.LatentFlags != 0
		}

		if !isRedCrisis {
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseMessageIP, key: h.rateLimitClientIP(req)}, h.effectiveCaseMessageIPLimit(), time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		msgLimit := caseMessageStaffAttemptsPerMinute
		burstLimit := caseMessageStaffBurstLimit
		duplicateWindow := caseMessageStaffDuplicateWindow
		if user.Role == store.RoleStudent {
			msgLimit = caseMessageStudentAttemptsPerMinute
			burstLimit = caseMessageStudentBurstLimit
			duplicateWindow = caseMessageStudentDuplicateWindow
		}

		spamScopeKey := rateKey{scope: rateScopeCaseMessageDuplicate, key: user.ID, subKey: caseID}
		var dupLease chatDuplicateLease
		dupReserved := false
		dupCommitted := false
		defer func() {
			if dupReserved && !dupCommitted {
				h.releaseChatDuplicateKeyAt(h.currentTime(), dupLease)
			}
		}()

		if !isRedCrisis {
			var isDuplicate bool
			var dupRetryAfter int
			dupLease, _, isDuplicate, dupRetryAfter = h.reserveChatDuplicateKeyAt(now, spamScopeKey, payload.Body, "", "", duplicateWindow)
			if isDuplicate {
				writeRateLimitedWithReason(w, dupRetryAfter, "duplicate message")
				return
			}
			dupReserved = dupLease.inFlightToken != 0

			burstScope := rateScopeCaseMessageBurstUser
			if hasLatentSignal {
				burstScope = rateScopeCaseMessageLatentBurstUser
			}
			var msgSpecsBuf [3]rateWindowSpec
			msgSpecs := msgSpecsBuf[:0]
			msgSpecs = append(msgSpecs,
				rateWindowSpec{scope: burstScope, limit: burstLimit, window: caseMessageBurstWindow},
				rateWindowSpec{scope: rateScopeCaseMessageUser, limit: msgLimit, window: time.Minute},
			)
			if user.Role == store.RoleStudent {
				msgSpecs = append(msgSpecs, rateWindowSpec{scope: rateScopeCaseMessageCeilingUser, limit: studentCeilingLimit, window: time.Minute})
			}
			if allowed, retryAfter, rejectedIdx := h.rateShards.allowWindowsAtomicAt(now, user.ID, msgSpecs); !allowed {
				if rejectedIdx == 0 {
					writeRateLimitedWithReason(w, retryAfter, "sending too fast")
				} else {
					writeRateLimited(w, retryAfter)
				}
				return
			}
		} else {
			var crisisSpecsBuf [2]rateWindowSpec
			crisisSpecs := crisisSpecsBuf[:0]
			crisisSpecs = append(crisisSpecs, rateWindowSpec{scope: rateScopeCaseMessageCrisisUser, limit: caseMessageCrisisUserAttemptsPerMinute, window: time.Minute})
			if user.Role == store.RoleStudent {
				crisisSpecs = append(crisisSpecs, rateWindowSpec{scope: rateScopeCaseMessageCeilingUser, limit: studentCeilingLimit, window: time.Minute})
			}
			if allowed, retryAfter, _ := h.rateShards.allowWindowsAtomicAt(now, user.ID, crisisSpecs); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		msg, updatedCase, escalatedToRed, err := ch.store.AddCaseMessageWithAnalysis(req.Context(), user, caseID, payload.Body, precomputedAssess)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		if !isRedCrisis && !escalatedToRed && dupReserved {
			h.commitChatDuplicateKeyAt(h.currentTime(), dupLease, "", "", duplicateWindow)
			dupCommitted = true
		}

		if escalatedToRed {
			ch.dispatchRedAlert(updatedCase)
			ch.publishCaseEvent(updatedCase, CaseEvent{
				Type:       "red_case_escalated",
				CaseID:     updatedCase.ID,
				CaseCode:   updatedCase.CaseCode,
				SchoolID:   updatedCase.SchoolID,
				Lane:       updatedCase.Lane,
				SenderRole: msg.SenderRole,
				CreatedAt:  updatedCase.UpdatedAt,
			})
			ch.dispatchRedCasePush(req.Context(), h, updatedCase, true)
		}

		ch.publishCaseEvent(updatedCase, CaseEvent{
			Type:       "case_message",
			CaseID:     updatedCase.ID,
			CaseCode:   updatedCase.CaseCode,
			SchoolID:   updatedCase.SchoolID,
			Lane:       updatedCase.Lane,
			SenderRole: msg.SenderRole,
			CreatedAt:  msg.CreatedAt,
		})
		ch.dispatchCaseMessagePush(req.Context(), h, updatedCase, msg)

		bufPtr := borrowJSONByteSlice()
		*bufPtr = append(appendCaseMessageJSON(*bufPtr, &msg), '\n')
		writeJSONBytes(w, http.StatusCreated, *bufPtr)
		releaseJSONByteSlice(bufPtr)
	}
}

func (ch *CaseHandler) handleAddStudentAttachment(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeCaseAttachUser, key: user.ID}, attachmentUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		contentType := strings.TrimSpace(firstHeaderValue(req.Header, "Content-Type"))
		isMultipart := false
		if contentType != "" {
			mediaType, _, err := mime.ParseMediaType(contentType)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid content-type header")
				return
			}
			switch mediaType {
			case "application/json":
			case "multipart/form-data":
				isMultipart = true
			default:
				writeError(w, http.StatusUnsupportedMediaType, "unsupported content type")
				return
			}
		}

		if isMultipart {
			if req.ContentLength > store.MaxAttachmentBytes+maxMultipartOverheadBytes {
				writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			if ch.uploadSem != nil {
				select {
				case ch.uploadSem <- struct{}{}:
					defer func() { <-ch.uploadSem }()
				default:
					writeServiceUnavailable(w, 5, "upload capacity busy")
					return
				}
			}
		}

		caseID := strings.TrimSpace(req.PathValue("id"))
		preflight, err := ch.store.PreflightStudentCaseAttachment(req.Context(), user, caseID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		stageDir := ch.resolvedDataDir
		stageDirResolved := stageDir != ""
		if !stageDirResolved {
			stageDir = ch.store.DataDir()
		}

		caseLatent := safety.AnalyzeCaseContextDetailed(
			preflight.Case.Description,
			preflight.Case.IncidentLocation,
			preflight.Case.OccurredAt,
		).LatentFlags | preflight.RecentMsgLatent
		caseHasIntimateMedia := preflight.HasSensitiveMedia || preflight.Case.HasSensitiveMedia || (caseLatent&safety.FlagIntimateMedia != 0)
		caseIsSensitive := preflight.Case.Category == store.CategorySensitiveMedia || caseHasIntimateMedia

		var in store.AddAttachmentInput
		var releaseMemBuf func()
		if isMultipart {
			in, releaseMemBuf, ok = parseMultipartAttachmentWithLease(w, req, stageDir, stageDirResolved, caseIsSensitive, caseLatent)
			if releaseMemBuf != nil {
				defer releaseMemBuf()
			}
		} else {
			ok = decodeJSON(w, req, &in, defaultMaxJSONBytes)
		}
		if !ok {
			return
		}
		if caseHasIntimateMedia {
			in.SensitiveUnder18 = true
		}
		if !isMultipart {
			noteAssess := assessAttachmentMetadata(in.MetadataNote, in.FileName)
			isSensitiveJSON := caseIsSensitive || in.SensitiveUnder18 || isSensitiveMetadataAssessment(noteAssess, caseLatent)
			in.MIMEType = sanitizeSensitiveMIME(in.MIMEType, isSensitiveJSON)
		}
		if in.Streamed != nil {
			defer in.Streamed.Cleanup()
		}

		att, updatedCase, escalatedToRed, err := ch.store.AddCaseAttachmentWithPreflight(req.Context(), user, caseID, in, &preflight)
		if releaseMemBuf != nil {
			releaseMemBuf()
		}
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		if escalatedToRed {
			ch.dispatchRedAlert(updatedCase)
			ch.publishCaseEvent(updatedCase, CaseEvent{
				Type:       "red_case_escalated",
				CaseID:     updatedCase.ID,
				CaseCode:   updatedCase.CaseCode,
				SchoolID:   updatedCase.SchoolID,
				Lane:       updatedCase.Lane,
				SenderRole: user.Role,
				CreatedAt:  updatedCase.UpdatedAt,
			})
			ch.dispatchRedCasePush(req.Context(), h, updatedCase, true)
		} else {
			ch.publishCaseEvent(updatedCase, CaseEvent{
				Type:       "case_updated",
				CaseID:     updatedCase.ID,
				CaseCode:   updatedCase.CaseCode,
				SchoolID:   updatedCase.SchoolID,
				Lane:       updatedCase.Lane,
				SenderRole: user.Role,
				CreatedAt:  updatedCase.UpdatedAt,
			})
		}

		writeJSON(w, http.StatusCreated, &att)
	}
}

func isAllowedEarlyAttachmentMIME(sniffHead []byte) bool {
	if len(sniffHead) == 0 {
		return true
	}
	detected := mimetype.Detect(sniffHead)
	if detected == nil {
		return false
	}
	baseType, _, _ := strings.Cut(detected.String(), ";")
	normalized := strings.ToLower(strings.TrimSpace(baseType))
	if mapped, ok := earlyAttachmentMIMEAliases[normalized]; ok {
		normalized = mapped
	}
	_, allowed := earlyAllowedAttachmentMIME[normalized]
	return allowed
}

func isAllowedEarlyDeclaredMIME(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	if len(trimmed) > 128 && utf8.RuneCountInString(trimmed) > 128 {
		return false
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return false
		}
	}
	mediaType, _, err := mime.ParseMediaType(trimmed)
	if err != nil {
		return false
	}
	normalized := strings.ToLower(strings.TrimSpace(mediaType))
	if mapped, ok := earlyAttachmentMIMEAliases[normalized]; ok {
		normalized = mapped
	}
	if normalized == "application/octet-stream" {
		return true
	}
	_, allowed := earlyAllowedAttachmentMIME[normalized]
	return allowed
}

func writeMultipartReadError(w http.ResponseWriter, err error, fallbackMsg string) {
	if errors.Is(err, context.Canceled) {
		return
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		writeError(w, http.StatusRequestTimeout, "upload timed out")
		return
	}
	writeError(w, http.StatusBadRequest, fallbackMsg)
}

func sanitizeSensitiveMIME(raw string, isSensitive bool) string {
	if !isSensitive {
		return raw
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || isAllowedEarlyDeclaredMIME(trimmed) {
		return raw
	}
	return "application/octet-stream"
}

func normalizeAttachmentFileNameForScan(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	hasCamelBoundary := false
	prevLower := false
	for _, r := range trimmed {
		if prevLower && unicode.IsUpper(r) {
			hasCamelBoundary = true
			break
		}
		prevLower = unicode.IsLower(r)
	}
	if !hasCamelBoundary {
		return trimmed
	}
	var builder strings.Builder
	builder.Grow(len(trimmed) + 8)
	prevLower = false
	for _, r := range trimmed {
		if prevLower && unicode.IsUpper(r) {
			builder.WriteByte(' ')
		}
		builder.WriteRune(r)
		prevLower = unicode.IsLower(r)
	}
	return builder.String()
}

func assessAttachmentMetadata(metadataNote, fileName string) safety.CaseContextAssessment {
	trimmedNote := strings.TrimSpace(metadataNote)
	scannedFileName := normalizeAttachmentFileNameForScan(fileName)
	if trimmedNote == "" && scannedFileName == "" {
		return safety.CaseContextAssessment{}
	}
	return safety.AnalyzeCaseContextDetailed(trimmedNote, scannedFileName, "")
}

func isSensitiveMetadataAssessment(assessment safety.CaseContextAssessment, caseLatent safety.LatentCrisisFlags) bool {
	return assessment.Risk == safety.CaseRiskRed ||
		(assessment.LatentFlags&safety.FlagIntimateMedia != 0) ||
		safety.HasCrossTurnCrisis(caseLatent, assessment.LatentFlags)
}

func parseMultipartAttachment(w http.ResponseWriter, req *http.Request, dataDir string, caseIsSensitiveMedia bool) (store.AddAttachmentInput, bool) {
	return parseMultipartAttachmentResolved(w, req, dataDir, false, caseIsSensitiveMedia, 0)
}

func parseMultipartAttachmentResolved(w http.ResponseWriter, req *http.Request, dataDir string, dataDirResolved bool, caseIsSensitiveMedia bool, caseLatent safety.LatentCrisisFlags) (store.AddAttachmentInput, bool) {
	in, releaseMemBuf, ok := parseMultipartAttachmentWithLease(w, req, dataDir, dataDirResolved, caseIsSensitiveMedia, caseLatent)
	if releaseMemBuf != nil {
		releaseMemBuf()
	}
	return in, ok
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	var encoded [sha256.Size * 2]byte
	hex.Encode(encoded[:], sum[:])
	return string(encoded[:])
}

func parseMultipartAttachmentWithLease(w http.ResponseWriter, req *http.Request, dataDir string, _ bool, caseIsSensitiveMedia bool, caseLatent safety.LatentCrisisFlags) (store.AddAttachmentInput, func(), bool) {
	if req.Body == nil {
		writeError(w, http.StatusBadRequest, "missing multipart body")
		return store.AddAttachmentInput{}, nil, false
	}
	const maxMultipartBodyBytes = store.MaxAttachmentBytes + maxMultipartOverheadBytes
	if req.ContentLength > maxMultipartBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return store.AddAttachmentInput{}, nil, false
	}

	rc := http.NewResponseController(w)
	deadline := time.Now().Add(multipartUploadTimeout)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)

	req.Body = http.MaxBytesReader(w, req.Body, maxMultipartBodyBytes)
	reader, err := req.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return store.AddAttachmentInput{}, nil, false
	}

	var in store.AddAttachmentInput
	var fileMIMEType string
	cleanupStreamed := func() {
		if in.Streamed != nil {
			in.Streamed.Cleanup()
			in.Streamed = nil
		}
	}
	success := false
	defer func() {
		if !success {
			cleanupStreamed()
		}
	}()
	caseIsSensitive := caseIsSensitiveMedia || (caseLatent&safety.FlagIntimateMedia != 0)
	hasFile := false
	seenSensitiveField := false
	seenMetadataNote := false
	streamedKnownSensitive := false
	var noteAssess safety.CaseContextAssessment
	noteAssessed := false
	earlyMIMERejected := false
	hasMemBufSlot := false
	transferredMemBufSlot := false
	defer func() {
		if hasMemBufSlot && !transferredMemBufSlot {
			<-multipartMemoryBufferSem
		}
	}()
	partCount := 0

	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanupStreamed()
			writeMultipartReadError(w, err, "invalid multipart form")
			return store.AddAttachmentInput{}, nil, false
		}
		partCount++
		if partCount > maxMultipartParts {
			if part != nil {
				_ = part.Close()
			}
			cleanupStreamed()
			writeError(w, http.StatusBadRequest, "too many multipart parts")
			return store.AddAttachmentInput{}, nil, false
		}

		name := part.FormName()
		if name == "file" {
			if hasFile {
				_ = part.Close()
				cleanupStreamed()
				writeError(w, http.StatusBadRequest, "multiple file parts are not supported")
				return store.AddAttachmentInput{}, nil, false
			}
			hasFile = true
			fileMIMEType = strings.TrimSpace(part.Header.Get("Content-Type"))
			in.FileName = strings.TrimSpace(part.FileName())
			if (seenMetadataNote || in.FileName != "") && !noteAssessed {
				noteAssess = assessAttachmentMetadata(in.MetadataNote, in.FileName)
				noteAssessed = true
			}
			noteSensitive := isSensitiveMetadataAssessment(noteAssess, caseLatent)
			knownSensitive := caseIsSensitive || in.SensitiveUnder18 || noteSensitive
			streamedKnownSensitive = knownSensitive
			needInlineBuffer := !knownSensitive && dataDir != ""
			earlyMIMEChecked := false

			bufPtr := attachmentCopyBufPool.Get().(*[]byte)
			buf := *bufPtr
			var hasher hash.Hash
			if !needInlineBuffer {
				hasher = sha256.New()
			}
			var sniffHead []byte
			var inlineBuf []byte
			var totalSize int64
			expandedUploadBuf := false

			var readErr error
			for {
				n, partReadErr := part.Read(buf)
				if n > 0 {
					totalSize += int64(n)
					if totalSize > store.MaxAttachmentBytes {
						attachmentCopyBufPool.Put(bufPtr)
						_ = part.Close()
						cleanupStreamed()
						writeError(w, http.StatusRequestEntityTooLarge, "attachment exceeds 5MB limit")
						return store.AddAttachmentInput{}, nil, false
					}
					chunk := buf[:n]
					if !knownSensitive && len(sniffHead) < attachmentSniffBytes {
						rem := attachmentSniffBytes - len(sniffHead)
						if len(chunk) < rem {
							rem = len(chunk)
						}
						sniffHead = append(sniffHead, chunk[:rem]...)
					}
					if !knownSensitive && !earlyMIMEChecked && len(sniffHead) >= attachmentSniffBytes {
						earlyMIMEChecked = true
						if !isAllowedEarlyAttachmentMIME(sniffHead) {
							earlyMIMERejected = true
							if hasher == nil {
								hasher = sha256.New()
								if len(inlineBuf) > 0 {
									_, _ = hasher.Write(inlineBuf)
								}
							}
							needInlineBuffer = false
							inlineBuf = nil
						}
					}
					if !needInlineBuffer {
						_, _ = hasher.Write(chunk)
					} else {
						if len(inlineBuf)+n <= multipartInlineLimit {
							inlineBuf = append(inlineBuf, chunk...)
						} else {
							if !hasMemBufSlot {
								select {
								case multipartMemoryBufferSem <- struct{}{}:
									hasMemBufSlot = true
								default:
									attachmentCopyBufPool.Put(bufPtr)
									_ = part.Close()
									cleanupStreamed()
									writeServiceUnavailable(w, 5, "upload capacity busy")
									return store.AddAttachmentInput{}, nil, false
								}
								if req.ContentLength > int64(cap(inlineBuf)) {
									targetCap := min(req.ContentLength, int64(multipartInitialBufferCap))
									if targetCap > int64(cap(inlineBuf)) {
										grown := make([]byte, len(inlineBuf), int(targetCap))
										copy(grown, inlineBuf)
										inlineBuf = grown
									}
								}
							} else if !expandedUploadBuf && len(inlineBuf)+n > multipartInitialBufferCap && req.ContentLength > int64(cap(inlineBuf)) {
								expandedUploadBuf = true
								targetCap := min(req.ContentLength, store.MaxAttachmentBytes)
								if needCap := int64(len(inlineBuf) + n); needCap > targetCap {
									targetCap = min(needCap, store.MaxAttachmentBytes)
								}
								if targetCap > int64(cap(inlineBuf)) {
									grown := make([]byte, len(inlineBuf), int(targetCap))
									copy(grown, inlineBuf)
									inlineBuf = grown
								}
							}
							inlineBuf = append(inlineBuf, chunk...)
						}
					}
				}
				if partReadErr != nil {
					if !errors.Is(partReadErr, io.EOF) {
						readErr = partReadErr
					}
					break
				}
			}
			attachmentCopyBufPool.Put(bufPtr)
			_ = part.Close()
			if readErr != nil {
				cleanupStreamed()
				writeMultipartReadError(w, readErr, "failed to read file part")
				return store.AddAttachmentInput{}, nil, false
			}
			var fileHash string
			if !knownSensitive && !earlyMIMEChecked && len(sniffHead) > 0 {
				earlyMIMEChecked = true
				if !isAllowedEarlyAttachmentMIME(sniffHead) {
					earlyMIMERejected = true
					if hasher == nil && len(inlineBuf) > 0 {
						fileHash = sha256HexBytes(inlineBuf)
					}
					inlineBuf = nil
				}
			}
			if totalSize > 0 {
				if fileHash == "" && hasher != nil {
					var sum [sha256.Size]byte
					hasher.Sum(sum[:0])
					var encoded [sha256.Size * 2]byte
					hex.Encode(encoded[:], sum[:])
					fileHash = string(encoded[:])
				}
				in.Streamed = &store.StreamedAttachmentContent{
					Size:       totalSize,
					SHA256Hash: fileHash,
					SniffHead:  sniffHead,
					Inline:     inlineBuf,
				}
			}
			continue
		}

		fieldBytes, readErr := io.ReadAll(io.LimitReader(part, maxMultipartFieldBytes+1))
		_ = part.Close()
		if readErr != nil {
			cleanupStreamed()
			writeMultipartReadError(w, readErr, "failed to read form field")
			return store.AddAttachmentInput{}, nil, false
		}
		if len(fieldBytes) > maxMultipartFieldBytes {
			cleanupStreamed()
			writeError(w, http.StatusBadRequest, "form field too large")
			return store.AddAttachmentInput{}, nil, false
		}

		fieldValue := string(fieldBytes)
		switch name {
		case "metadata_note":
			if seenMetadataNote {
				cleanupStreamed()
				writeError(w, http.StatusBadRequest, "duplicate metadata_note field")
				return store.AddAttachmentInput{}, nil, false
			}
			seenMetadataNote = true
			in.MetadataNote = fieldValue
			noteAssessed = false
		case "sha256_hash":
			in.SHA256Hash = fieldValue
		case "mime_type":
			in.MIMEType = fieldValue
		case "sensitive_under_18":
			if seenSensitiveField {
				cleanupStreamed()
				writeError(w, http.StatusBadRequest, "duplicate sensitive_under_18 field")
				return store.AddAttachmentInput{}, nil, false
			}
			seenSensitiveField = true
			trimmedBool := strings.TrimSpace(fieldValue)
			if trimmedBool != "" {
				parsed, parseErr := strconv.ParseBool(trimmedBool)
				if parseErr != nil {
					cleanupStreamed()
					writeError(w, http.StatusBadRequest, "invalid sensitive_under_18 value")
					return store.AddAttachmentInput{}, nil, false
				}
				if !(hasFile && streamedKnownSensitive && !parsed) {
					in.SensitiveUnder18 = parsed
				}
			}
		}
	}

	if (seenMetadataNote || in.FileName != "") && !noteAssessed {
		noteAssess = assessAttachmentMetadata(in.MetadataNote, in.FileName)
		noteAssessed = true
	}
	noteSensitiveAfter := isSensitiveMetadataAssessment(noteAssess, caseLatent)
	isSensitiveAfter := caseIsSensitive || in.SensitiveUnder18 || noteSensitiveAfter
	if isSensitiveAfter {
		if in.Streamed != nil {
			if in.Streamed.SHA256Hash == "" && len(in.Streamed.Inline) > 0 {
				in.Streamed.SHA256Hash = sha256HexBytes(in.Streamed.Inline)
			}
			in.Streamed.Cleanup()
			in.Streamed.Inline = nil
			in.Streamed.SniffHead = nil
		}
	} else if earlyMIMERejected {
		if noteAssess.LatentFlags == 0 {
			cleanupStreamed()
			writeError(w, http.StatusBadRequest, "validation error: unsupported attachment content type")
			return store.AddAttachmentInput{}, nil, false
		}
	} else if in.Streamed != nil && len(in.Streamed.Inline) > 0 {
		providedHash := strings.ToLower(strings.TrimSpace(in.SHA256Hash))
		if providedHash != "" {
			if in.Streamed.SHA256Hash == "" {
				in.Streamed.SHA256Hash = sha256HexBytes(in.Streamed.Inline)
			}
			if providedHash == in.Streamed.SHA256Hash {
				if sanitizedBytes, stripped := stripImageMetadataInPlace(in.Streamed.Inline); stripped {
					in.Streamed.Inline = sanitizedBytes
					in.Streamed.Size = int64(len(sanitizedBytes))
					sniffLen := min(len(sanitizedBytes), attachmentSniffBytes)
					in.Streamed.SniffHead = sanitizedBytes[:sniffLen]
					sanitizedHash := sha256HexBytes(sanitizedBytes)
					in.Streamed.SHA256Hash = sanitizedHash
					in.SHA256Hash = sanitizedHash
				}
			}
		} else {
			if sanitizedBytes, stripped := stripImageMetadataInPlace(in.Streamed.Inline); stripped {
				in.Streamed.Inline = sanitizedBytes
				in.Streamed.Size = int64(len(sanitizedBytes))
				sniffLen := min(len(sanitizedBytes), attachmentSniffBytes)
				in.Streamed.SniffHead = sanitizedBytes[:sniffLen]
			}
			in.Streamed.SHA256Hash = sha256HexBytes(in.Streamed.Inline)
		}
	}
	if strings.TrimSpace(in.MIMEType) == "" && fileMIMEType != "" {
		in.MIMEType = fileMIMEType
	}
	in.MIMEType = sanitizeSensitiveMIME(in.MIMEType, isSensitiveAfter)
	var releaseMemBuf func()
	if hasMemBufSlot && in.Streamed != nil && len(in.Streamed.Inline) > multipartInlineLimit {
		transferredMemBufSlot = true
		var releaseOnce sync.Once
		releaseMemBuf = func() {
			releaseOnce.Do(func() {
				<-multipartMemoryBufferSem
			})
		}
	}
	success = true
	return in, releaseMemBuf, true
}

func sweepOrphanedAttachmentStageFiles(dir string, log *slog.Logger) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	dirFile, err := root.Open(".")
	if err != nil {
		return
	}
	entries, err := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, ".att-stage-") {
			continue
		}
		info, statErr := root.Lstat(name)
		if statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if removeErr := root.Remove(name); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) && log != nil {
			log.Warn("failed to remove orphaned attachment staging file", "name", name, "err", removeErr)
		}
	}
}

func (ch *CaseHandler) handleListCounselorSchools(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role

		key := responseCacheKey{
			route:   cachedRouteCounselorSchools,
			role:    userRole,
			actorID: userID,
		}
		preExt, preSchool, preAssign, cacheable := ch.store.CounselorSchoolsCacheTokenFor(userID)
		preVer := responseCacheVersion{v0: preExt, v1: preSchool, v2: preAssign}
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
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			schools, err := ch.store.ListCounselorSchoolsView(ctx, userID)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &schools); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postSchool, postAssign, postOK := ch.store.CounselorSchoolsCacheTokenFor(userID)
			return responseCacheVersion{v0: postExt, v1: postSchool, v2: postAssign}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleListCounselorCases(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actorRole := user.Role
		actorID := user.ID

		var filter store.CounselorCaseFilter
		if rawQuery := req.URL.RawQuery; rawQuery != "" {
			var rawLimit, rawOffset, rawSchoolID, rawLane, rawStatus, rawAfterID string
			var seenLimit, seenOffset, seenSchool, seenLane, seenStatus, seenAfter bool
			for remaining := rawQuery; remaining != ""; {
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
				case "limit":
					if !seenLimit {
						rawLimit = v
						seenLimit = true
					}
				case "offset":
					if !seenOffset {
						rawOffset = v
						seenOffset = true
					}
				case "school_id":
					if !seenSchool {
						rawSchoolID = v
						seenSchool = true
					}
				case "lane":
					if !seenLane {
						rawLane = v
						seenLane = true
					}
				case "status":
					if !seenStatus {
						rawStatus = v
						seenStatus = true
					}
				case "after_id":
					if !seenAfter {
						rawAfterID = v
						seenAfter = true
					}
				}
			}
			limit, ok := parseOptionalIntValue(w, rawLimit, "limit", true)
			if !ok {
				return
			}
			offset, ok := parseOptionalIntValue(w, rawOffset, "offset", false)
			if !ok {
				return
			}
			if offset > maxCaseListOffset {
				writeError(w, http.StatusBadRequest, "invalid offset")
				return
			}
			filter = store.CounselorCaseFilter{
				SchoolID: strings.TrimSpace(rawSchoolID),
				Lane:     strings.TrimSpace(rawLane),
				Status:   strings.TrimSpace(rawStatus),
				Limit:    limit,
				Offset:   offset,
				AfterID:  strings.TrimSpace(rawAfterID),
			}
			if filter.AfterID != "" && (filter.Offset != 0 || len(filter.AfterID) > maxCaseCursorIDLen) {
				writeError(w, http.StatusBadRequest, "invalid after_id")
				return
			}
		}
		filter.Limit = store.ClampCaseListLimit(filter.Limit)

		route := cachedRouteCounselorCases
		if filter.SchoolID != "" {
			route = cachedRouteCounselorSchoolCases
		}
		key := responseCacheKey{
			route:           route,
			role:            actorRole,
			actorID:         actorID,
			scopeID:         filter.SchoolID,
			primaryFilter:   filter.Lane,
			secondaryFilter: filter.Status,
			afterID:         filter.AfterID,
			limit:           filter.Limit,
			offset:          filter.Offset,
		}
		preExt, preAuth, preAssign, preCase, cacheable := ch.store.CounselorCasesCacheTokenFor(actorID, filter.SchoolID)
		preVer := responseCacheVersion{v0: preExt, v1: preAuth, v2: preAssign, v3: preCase}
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
		actor := *user
		missFilter := filter
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			cases, err := ch.store.ListCounselorCasesView(ctx, actor, missFilter)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &cases); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postAuth, postAssign, postCase, postOK := ch.store.CounselorCasesCacheTokenFor(actorID, missFilter.SchoolID)
			return responseCacheVersion{v0: postExt, v1: postAuth, v2: postAssign, v3: postCase}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleGetCounselorCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		caseID := strings.TrimSpace(req.PathValue("id"))
		preExt, preCaseVer, preAuthGen, preOK := ch.store.CounselorCaseDetailCacheTokenFor(caseID)
		detail, err := ch.store.GetCounselorCaseDetailView(req.Context(), *user, caseID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		if preOK {
			postExt, postCaseVer, postAuthGen, postOK := ch.store.CounselorCaseDetailCacheTokenFor(caseID)
			preVer := responseCacheVersion{v0: preExt, v1: preCaseVer, v2: preAuthGen}
			postVer := responseCacheVersion{v0: postExt, v1: postCaseVer, v2: postAuthGen}
			if postOK && postVer == preVer {
				key := responseCacheKey{
					route:   cachedRouteCounselorCaseDetail,
					scopeID: caseID,
				}
				shardIdx, bucketIdx, keyHash, hit := h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
				if hit {
					return
				}
				h.writeAndCacheJSONLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, postVer, postOK, &detail)
				return
			}
		}
		writeJSONWithETag(w, req, http.StatusOK, &detail)
	}
}

func (ch *CaseHandler) handlePatchCounselorCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeCasePatchUser, key: user.ID}, casePatchUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		var patch store.CounselorCasePatch
		if !decodeJSON(w, req, &patch, defaultMaxJSONBytes) {
			return
		}

		res, err := ch.store.UpdateCounselorCaseWithResult(req.Context(), user, req.PathValue("id"), patch)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		if res.EscalatedToRed {
			ch.dispatchRedAlert(res.Case)
			ch.publishCaseEvent(res.Case, CaseEvent{
				Type:       "red_case_escalated",
				CaseID:     res.Case.ID,
				CaseCode:   res.Case.CaseCode,
				SchoolID:   res.Case.SchoolID,
				Lane:       res.Case.Lane,
				SenderRole: user.Role,
				CreatedAt:  res.Case.UpdatedAt,
			})
			ch.dispatchRedCasePush(req.Context(), h, res.Case, true)
		} else if res.Changed {
			ch.publishCaseEvent(res.Case, CaseEvent{
				Type:       "case_updated",
				CaseID:     res.Case.ID,
				CaseCode:   res.Case.CaseCode,
				SchoolID:   res.Case.SchoolID,
				Lane:       res.Case.Lane,
				SenderRole: user.Role,
				CreatedAt:  res.Case.UpdatedAt,
			})
		}
		if res.PreviousEscalated && !res.Case.EscalatedToSchool && ch.schoolHub != nil {
			trimmedSchool := strings.TrimSpace(res.Case.SchoolID)
			if trimmedSchool != "" {
				ch.schoolHub.Publish(trimmedSchool, CaseEvent{
					Type:       "case_updated",
					CaseID:     res.Case.ID,
					CaseCode:   res.Case.CaseCode,
					SchoolID:   trimmedSchool,
					Lane:       res.Case.Lane,
					SenderRole: user.Role,
					CreatedAt:  res.Case.UpdatedAt,
				})
			}
		}

		writeJSON(w, http.StatusOK, &res.Case)
	}
}

func (ch *CaseHandler) handleCounselorEvents(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		schools, err := ch.store.CounselorSchoolIDsView(req.Context(), user.ID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		ch.streamCaseEvents(w, req, h, ch.hub, store.RoleCounselor, schools, func(currentUser store.User) (bool, error) {
			currentSchools, schoolErr := ch.store.CounselorSchoolIDsView(req.Context(), currentUser.ID)
			if schoolErr != nil {
				return false, schoolErr
			}
			return slices.Equal(currentSchools, schools), nil
		}, "counselor school assignments changed")
	}
}

func (ch *CaseHandler) handleSchoolEvents(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		schoolID := user.SchoolID
		if strings.TrimSpace(schoolID) == "" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		subscribedSchools := []string{schoolID}
		ch.streamCaseEvents(w, req, h, ch.schoolHub, store.RoleSchoolStaff, subscribedSchools, func(currentUser store.User) (bool, error) {
			return currentUser.SchoolID == schoolID, nil
		}, "forbidden")
	}
}

func (ch *CaseHandler) handleStudentCaseEvents(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		subscribedScopes := []string{user.ID}
		ch.streamCaseEvents(w, req, h, ch.studentHub, store.RoleStudent, subscribedScopes, nil, "")
	}
}

func (ch *CaseHandler) streamCaseEvents(
	w http.ResponseWriter,
	req *http.Request,
	h *Handler,
	targetHub *CaseHub,
	allowedRole string,
	subscribedScopes []string,
	verifyAccess func(store.User) (bool, error),
	scopeMismatchMessage string,
) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	userID := user.ID
	userSchoolID := user.SchoolID
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeSSEConnectUser, key: userID}, sseConnectUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}
	if targetHub == nil {
		writeServiceUnavailable(w, 5, "event stream unavailable")
		return
	}

	tokenDigest, tokenHash, hasToken := tokenDigestAndHashFromRequest(w, req)
	if !hasToken {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	rawLastEventID := strings.TrimSpace(firstHeaderValue(req.Header, "Last-Event-Id"))
	if rawLastEventID == "" {
		rawLastEventID = strings.TrimSpace(queryParam(req.URL.RawQuery, "last_event_id"))
	}
	sub, replayedEvents, needsResync, resyncFrame, resyncBarrierID, subErr := targetHub.SubscribeStream(
		userID,
		tokenHash,
		subscribedScopes,
		rawLastEventID,
	)
	if subErr != nil {
		if errors.Is(subErr, errSSEConnectionLimitReached) {
			writeRateLimitedWithReason(w, 10, "too many concurrent event streams")
			return
		}
		writeServiceUnavailable(w, 5, "event stream unavailable")
		return
	}
	defer sub.Unsubscribe()
	snapExt, snapAuthSeq := ch.store.AuthCacheGen()
	var snapAssignExt, snapAssignVer uint64
	snapAssignOK := false
	if allowedRole == store.RoleCounselor {
		snapAssignExt, _, snapAssignVer, snapAssignOK = ch.store.CounselorSchoolsCacheTokenFor(userID)
	}
	currentUser, authErr := ch.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
	if authErr != nil {
		h.writeStoreError(w, authErr)
		return
	}
	if currentUser.ID != userID || currentUser.Status != store.UserStatusActive || currentUser.Role != allowedRole {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	verifiedUser := currentUser
	var tokenExpiresAtNano int64
	if cachedUser, expNano, cachedOK := ch.store.AuthenticateTokenDigestCachedWithExpiry(tokenDigest); cachedOK && cachedUser.ID == userID {
		tokenExpiresAtNano = expNano
	}
	lastAuthVerifiedAt := time.Now()
	if verifyAccess != nil {
		accessOK, accessErr := verifyAccess(currentUser)
		if accessErr != nil {
			h.writeStoreError(w, accessErr)
			return
		}
		if !accessOK {
			msg := scopeMismatchMessage
			if msg == "" {
				msg = "forbidden"
			}
			writeError(w, http.StatusForbidden, msg)
			return
		}
	}

	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	fw := newSSEFrameWriter(w, req.ProtoMajor)

	headers := w.Header()
	headers["Content-Type"] = headerContentTypeSSE
	headers["Cache-Control"] = headerCacheControlSSE
	if req.ProtoMajor == 1 {
		headers["Connection"] = headerConnectionKeepAlive
	}
	headers["X-Accel-Buffering"] = headerAccelBufferingNo

	w.WriteHeader(http.StatusOK)
	var lastReplayedByScope map[string]uint64
	hasInitialExtra := (needsResync && len(resyncFrame) > 0) || (!needsResync && len(replayedEvents) > 0)
	if !hasInitialExtra {
		if err := fw.writeAndFlush(sseConnectedFrame); err != nil {
			return
		}
	} else {
		batchBuf := borrowSSEBatchBuf()
		batchBuf.Write(sseConnectedFrame)
		if needsResync {
			if len(resyncFrame) > 0 {
				batchBuf.Write(resyncFrame)
			}
		} else {
			lastReplayedByScope = make(map[string]uint64, len(subscribedScopes))
			for _, ev := range replayedEvents {
				if ev.ID > lastReplayedByScope[ev.SchoolID] {
					lastReplayedByScope[ev.SchoolID] = ev.ID
				}
				frame := ev.wireFrame
				if len(frame) == 0 {
					var marshalErr error
					frame, marshalErr = ev.encodeSSEFrame(targetHub.bootNonce)
					if marshalErr != nil {
						continue
					}
				}
				batchBuf.Write(frame)
			}
		}
		writeErr := fw.writeAndFlush(batchBuf.Bytes())
		releaseSSEBatchBuf(batchBuf)
		if writeErr != nil {
			return
		}
	}

	keepalive := ch.keepaliveInterval
	if keepalive <= 0 {
		keepalive = defaultSSEKeepaliveInterval
	}
	var wheelSlot uint32
	var wheelTickCh <-chan struct{}
	var timer *time.Timer
	var timerCh <-chan time.Time
	useWheel := false
	if keepalive == defaultSSEKeepaliveInterval && h != nil && h.sseHeartbeat != nil {
		if slot, assigned := h.sseHeartbeat.assignBucket(); assigned {
			useWheel = true
			wheelSlot = slot
			wheelTickCh = h.sseHeartbeat.bucketChan(wheelSlot)
		}
	}
	if !useWheel {
		timer = time.NewTimer(jitterKeepalive(keepalive))
		defer timer.Stop()
		timerCh = timer.C
	}
	wroteFrameSincePing := false

	resolveCaseFrame := func(ev *CaseEvent) []byte {
		if ev == nil {
			return nil
		}
		if ev.ID > 0 {
			if resyncBarrierID > 0 && ev.ID <= resyncBarrierID {
				return nil
			}
			if ev.ID <= lastReplayedByScope[ev.SchoolID] {
				return nil
			}
		}
		if len(ev.wireFrame) > 0 {
			return ev.wireFrame
		}
		frame, marshalErr := ev.encodeSSEFrame(targetHub.bootNonce)
		if marshalErr != nil {
			return nil
		}
		return frame
	}

	verifyStreamAccess := func(forceAuth, checkAccessOnFresh bool) bool {
		if ch.store == nil {
			return true
		}
		authFresh := false
		if !forceAuth && ch.store.AuthTokensFresh(snapExt, snapAuthSeq) {
			if tokenExpiresAtNano > 0 && time.Now().UnixNano() < tokenExpiresAtNano {
				authFresh = true
			} else if u, expNano, ok := ch.store.AuthenticateTokenDigestCachedWithExpiry(tokenDigest); ok &&
				u.ID == userID && u.Status == store.UserStatusActive && u.Role == allowedRole {
				verifiedUser = u
				tokenExpiresAtNano = expNano
				authFresh = true
			}
		}
		if !authFresh {
			nextExt, nextAuthSeq := ch.store.AuthCacheGen()
			var nextAssignExt, nextAssignVer uint64
			nextAssignOK := false
			if allowedRole == store.RoleCounselor {
				nextAssignExt, _, nextAssignVer, nextAssignOK = ch.store.CounselorSchoolsCacheTokenFor(userID)
			}
			reauthedUser, reauthErr := ch.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
			if reauthErr != nil || reauthedUser.ID != userID || reauthedUser.Status != store.UserStatusActive || reauthedUser.Role != allowedRole {
				return false
			}
			snapExt = nextExt
			snapAuthSeq = nextAuthSeq
			verifiedUser = reauthedUser
			tokenExpiresAtNano = 0
			if cachedUser, expNano, cachedOK := ch.store.AuthenticateTokenDigestCachedWithExpiry(tokenDigest); cachedOK && cachedUser.ID == userID {
				tokenExpiresAtNano = expNano
			}
			lastAuthVerifiedAt = time.Now()
			if verifyAccess != nil {
				if accessOK, accessErr := verifyAccess(reauthedUser); accessErr != nil || !accessOK {
					return false
				}
			}
			if allowedRole == store.RoleCounselor {
				snapAssignExt = nextAssignExt
				snapAssignVer = nextAssignVer
				snapAssignOK = nextAssignOK
			}
			return true
		}
		if allowedRole == store.RoleSchoolStaff {
			return verifiedUser.SchoolID == userSchoolID
		}
		if allowedRole == store.RoleCounselor && verifyAccess != nil {
			curAssignExt, _, curAssignVer, curAssignOK := ch.store.CounselorSchoolsCacheTokenFor(userID)
			if !snapAssignOK || !curAssignOK || curAssignExt != snapAssignExt || curAssignVer != snapAssignVer {
				if accessOK, accessErr := verifyAccess(verifiedUser); accessErr != nil || !accessOK {
					return false
				}
				snapAssignExt = curAssignExt
				snapAssignVer = curAssignVer
				snapAssignOK = curAssignOK
			}
			return true
		}
		if checkAccessOnFresh && verifyAccess != nil {
			if accessOK, accessErr := verifyAccess(verifiedUser); accessErr != nil || !accessOK {
				return false
			}
		}
		return true
	}

	var drainBatch [maxSSECoalesceFrames]*CaseEvent
	for {
		select {
		case <-req.Context().Done():
			return
		case <-targetHub.Done():
			return
		case <-sub.Ready():
			drainedEvents, stillOpen := sub.Drain(drainBatch[:0], maxSSECoalesceFrames)
			if len(drainedEvents) == 0 {
				if !stillOpen {
					return
				}
				continue
			}
			if !verifyStreamAccess(false, false) {
				return
			}
			var firstFrame []byte
			var batchBuf *bytes.Buffer
			for _, ev := range drainedEvents {
				frame := resolveCaseFrame(ev)
				if len(frame) == 0 {
					continue
				}
				if len(firstFrame) == 0 && batchBuf == nil {
					firstFrame = frame
					continue
				}
				if batchBuf == nil {
					batchBuf = borrowSSEBatchBuf()
					batchBuf.Write(firstFrame)
				}
				batchBuf.Write(frame)
			}
			for index := range drainedEvents {
				drainBatch[index] = nil
			}
			if batchBuf != nil {
				writeErr := fw.writeAndFlush(batchBuf.Bytes())
				releaseSSEBatchBuf(batchBuf)
				if writeErr != nil {
					return
				}
				wroteFrameSincePing = true
			} else if len(firstFrame) > 0 {
				if err := fw.writeAndFlush(firstFrame); err != nil {
					return
				}
				wroteFrameSincePing = true
			}
			if !stillOpen {
				return
			}
		case <-wheelTickCh:
			wheelTickCh = h.sseHeartbeat.bucketChan(wheelSlot)
			if !verifyStreamAccess(time.Since(lastAuthVerifiedAt) >= sseAuthMaxSkipInterval, true) {
				return
			}
			if wroteFrameSincePing {
				wroteFrameSincePing = false
				continue
			}
			if err := fw.writeAndFlush(ssePingFrame); err != nil {
				return
			}
		case <-timerCh:
			if !verifyStreamAccess(time.Since(lastAuthVerifiedAt) >= sseAuthMaxSkipInterval, true) {
				return
			}
			if wroteFrameSincePing {
				wroteFrameSincePing = false
				timer.Reset(jitterKeepalive(keepalive))
				continue
			}
			if err := fw.writeAndFlush(ssePingFrame); err != nil {
				return
			}
			timer.Reset(jitterKeepalive(keepalive))
		}
	}
}

func (ch *CaseHandler) handleListSchoolCases(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actorRole := user.Role
		actorSchoolID := strings.TrimSpace(user.SchoolID)

		schoolID := strings.TrimSpace(queryParam(req.URL.RawQuery, "school_id"))
		targetSchool := schoolID
		if targetSchool == "" {
			targetSchool = actorSchoolID
		}
		route := cachedRouteSchoolCases
		if targetSchool != "" {
			route = cachedRouteSchoolScopedCases
		}
		key := responseCacheKey{
			route:   route,
			role:    actorRole,
			actorID: actorSchoolID,
			scopeID: schoolID,
		}
		preExt, preCase, cacheable := ch.store.SchoolCasesCacheTokenFor(targetSchool)
		preVer := responseCacheVersion{v0: preExt, v1: preCase}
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
		actor := *user
		missTargetSchool := targetSchool
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			cases, err := ch.store.ListSchoolEscalatedCasesForActorView(ctx, actor, schoolID)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &cases); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postCase, postOK := ch.store.SchoolCasesCacheTokenFor(missTargetSchool)
			return responseCacheVersion{v0: postExt, v1: postCase}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleGetSchoolCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		caseID := strings.TrimSpace(req.PathValue("id"))
		preExt, preCaseVer, preOK := ch.store.CaseDetailCacheTokenFor(caseID)
		detail, err := ch.store.GetSchoolEscalatedCaseDetailView(req.Context(), *user, caseID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		if preOK {
			postExt, postCaseVer, postOK := ch.store.CaseDetailCacheTokenFor(caseID)
			preVer := responseCacheVersion{v0: preExt, v1: preCaseVer}
			postVer := responseCacheVersion{v0: postExt, v1: postCaseVer}
			if postOK && postVer == preVer {
				key := responseCacheKey{
					route:   cachedRouteSchoolCaseDetail,
					scopeID: caseID,
				}
				shardIdx, bucketIdx, keyHash, hit := h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
				if hit {
					return
				}
				h.writeAndCacheJSONLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, postVer, postOK, &detail)
				return
			}
		}
		writeJSONWithETag(w, req, http.StatusOK, &detail)
	}
}

func (ch *CaseHandler) heatmapCacheToken(targetSchool string) (responseCacheVersion, bool) {
	if ch.store == nil || targetSchool == "" {
		return responseCacheVersion{}, false
	}
	extGen, hVer, sGen, ok := ch.store.HeatmapAndSchoolsCacheToken(targetSchool)
	if !ok {
		return responseCacheVersion{}, false
	}
	return responseCacheVersion{v0: extGen, v1: hVer, v2: sGen}, true
}

func (ch *CaseHandler) handleSchoolHeatmap(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userRefFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actorRole := user.Role
		actorSchoolID := strings.TrimSpace(user.SchoolID)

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

		days := store.HeatmapDefaultDays
		if trimmedDays := strings.TrimSpace(rawDays); trimmedDays != "" {
			parsed, err := strconv.Atoi(trimmedDays)
			if err != nil || parsed <= 0 {
				writeError(w, http.StatusBadRequest, "invalid days parameter")
				return
			}
			days = parsed
		}
		days = store.NormalizeHeatmapDays(days)

		schoolID := strings.TrimSpace(rawSchoolID)
		targetSchool := schoolID
		if targetSchool == "" {
			targetSchool = actorSchoolID
		}
		key := responseCacheKey{
			route:   cachedRouteSchoolHeatmap,
			role:    actorRole,
			actorID: actorSchoolID,
			scopeID: schoolID,
			limit:   days,
		}
		preVer, cacheable := ch.heatmapCacheToken(targetSchool)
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
		missTargetSchool := targetSchool
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, analyticsCacheTTL, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			heatmap, err := ch.store.GetSchoolHeatmapForSchoolView(ctx, actor, schoolID, missDays)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &heatmap); err != nil {
				return responseCacheVersion{}, false, err
			}
			postVer, postOK := ch.heatmapCacheToken(missTargetSchool)
			return postVer, postOK, nil
		})
	}
}

func digestAndHashBearerToken(rawToken string) ([sha256.Size]byte, string, bool) {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return [sha256.Size]byte{}, "", false
	}
	var digest [sha256.Size]byte
	if len(trimmed) <= 128 {
		var stackToken [128]byte
		n := copy(stackToken[:], trimmed)
		digest = sha256.Sum256(stackToken[:n])
	} else {
		digest = sha256.Sum256([]byte(trimmed))
	}
	var encoded [sha256.Size * 2]byte
	hex.Encode(encoded[:], digest[:])
	return digest, string(encoded[:]), true
}

func hashBearerToken(rawToken string) string {
	_, tokenHash, ok := digestAndHashBearerToken(rawToken)
	if !ok {
		return ""
	}
	return tokenHash
}

type sseFlushErrorer interface {
	FlushError() error
}

type sseWriteDeadliner interface {
	SetWriteDeadline(time.Time) error
}

type sseFrameWriter struct {
	w             http.ResponseWriter
	flushErr      sseFlushErrorer
	flusher       http.Flusher
	deadliner     sseWriteDeadliner
	skipDeadlines bool
}

func newSSEFrameWriter(w http.ResponseWriter, protoMajor int) sseFrameWriter {
	fw := sseFrameWriter{
		w:             w,
		skipDeadlines: protoMajor >= 2,
	}
	cur := w
	for cur != nil {
		if fw.flushErr == nil {
			if fe, ok := cur.(sseFlushErrorer); ok {
				fw.flushErr = fe
			}
		}
		if fw.flusher == nil {
			if f, ok := cur.(http.Flusher); ok {
				fw.flusher = f
			}
		}
		if !fw.skipDeadlines && fw.deadliner == nil {
			if d, ok := cur.(sseWriteDeadliner); ok {
				fw.deadliner = d
			}
		}
		if fw.flushErr != nil && (fw.skipDeadlines || fw.deadliner != nil) {
			break
		}
		unwrapper, ok := cur.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		cur = unwrapper.Unwrap()
	}
	return fw
}

func (fw *sseFrameWriter) writeAndFlush(frame []byte) error {
	if !fw.skipDeadlines && fw.deadliner != nil {
		_ = fw.deadliner.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	}
	_, writeErr := fw.w.Write(frame)
	var flushErr error
	if writeErr == nil {
		if fw.flushErr != nil {
			flushErr = fw.flushErr.FlushError()
		} else if fw.flusher != nil {
			fw.flusher.Flush()
		}
	}
	if !fw.skipDeadlines && fw.deadliner != nil {
		_ = fw.deadliner.SetWriteDeadline(time.Time{})
	}
	if writeErr != nil {
		return writeErr
	}
	return flushErr
}

func writeAndFlushSSEFrame(w http.ResponseWriter, rc *http.ResponseController, frame []byte) error {
	_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	_, writeErr := w.Write(frame)
	var flushErr error
	if writeErr == nil {
		flushErr = rc.Flush()
	}
	_ = rc.SetWriteDeadline(time.Time{})
	if writeErr != nil {
		return writeErr
	}
	return flushErr
}

func (ch *CaseHandler) runRedAlertWorker() {
	defer ch.alertWorkerWG.Done()
	ctx := ch.alertCtx
	if ctx == nil {
		ctx = context.Background()
	}
	for c := range ch.alertQueue {
		func() {
			defer ch.alertWG.Done()
			defer func() {
				if rec := recover(); rec != nil && ch.log != nil {
					ch.log.Error(
						"red alert worker panic recovered",
						"case_code", c.CaseCode,
						"panic", rec,
						"stack", string(debug.Stack()),
					)
				}
			}()
			if ctx.Err() != nil {
				return
			}
			_ = ch.redAlert.Dispatch(ctx, c)
		}()
	}
}

func (ch *CaseHandler) closeAlerts() {
	if ch == nil {
		return
	}
	ch.alertMu.Lock()
	alreadyClosed := ch.alertClosed
	ch.alertClosed = true
	if !alreadyClosed && ch.alertWorkersStarted && ch.alertQueue != nil {
		close(ch.alertQueue)
	}
	ch.alertMu.Unlock()

	done := make(chan struct{})
	go func() {
		ch.alertWG.Wait()
		ch.alertWorkerWG.Wait()
		close(done)
	}()

	graceTimeout := ch.alertShutdownGrace
	if graceTimeout <= 0 {
		graceTimeout = alertShutdownGraceTimeout
	}
	hardTimeout := ch.alertShutdownHard
	if hardTimeout <= 0 {
		hardTimeout = alertShutdownHardTimeout
	}

	timer := time.NewTimer(graceTimeout)
	defer timer.Stop()

	select {
	case <-done:
		if ch.alertCancel != nil {
			ch.alertCancel()
		}
	case <-timer.C:
		if ch.alertCancel != nil {
			ch.alertCancel()
		}
		hardTimer := time.NewTimer(hardTimeout)
		defer hardTimer.Stop()
		select {
		case <-done:
		case <-hardTimer.C:
			if ch.log != nil {
				ch.log.Warn("red alert workers did not exit before shutdown deadline")
			}
		}
	}
}

func (ch *CaseHandler) dispatchRedAlert(c store.Case) {
	if ch.redAlert == nil {
		return
	}
	if ch.redAlert.webhookURL == "" {
		_ = ch.redAlert.Dispatch(context.Background(), c)
		return
	}
	ch.alertMu.Lock()
	if ch.alertClosed {
		ch.alertMu.Unlock()
		return
	}
	if !ch.alertWorkersStarted {
		ch.alertWorkersStarted = true
		if ch.alertQueue == nil {
			ch.alertQueue = make(chan store.Case, maxRedAlertQueueSize)
		}
		for range redAlertWorkerCount {
			ch.alertWorkerWG.Add(1)
			go ch.runRedAlertWorker()
		}
	}
	ch.alertWG.Add(1)
	select {
	case ch.alertQueue <- c:
	default:
		ch.alertWG.Done()
		if ch.log != nil {
			ch.log.Warn("red alert webhook queue full, dropping alert", "case_code", c.CaseCode, "school_id", c.SchoolID)
		}
	}
	ch.alertMu.Unlock()
}
