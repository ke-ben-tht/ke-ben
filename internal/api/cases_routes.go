package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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
	alertCtx, alertCancel := context.WithCancel(context.Background())
	return &CaseHandler{
		store:             st,
		log:               log,
		hub:               NewCaseHub(),
		schoolHub:         newCaseHubWithOptions(maxSSEConnectionsTotal, maxCaseReplaySchoolsShard, true),
		studentHub:        newCaseHubWithOptions(maxFriendSSEConnectionsTotal, maxFriendReplayUsersPerShard, true),
		redAlert:          NewRedAlertDispatcher(redWebhookURL, log),
		keepaliveInterval: defaultSSEKeepaliveInterval,
		resolvedDataDir:   resolvedDataDir,
		uploadSem:         make(chan struct{}, maxConcurrentUploads),
		alertCtx:          alertCtx,
		alertCancel:       alertCancel,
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
	bp := borrowJSONByteSlice()
	*bp = appendCaseEventJSON(*bp, &ev)
	safeEventType := sanitizeSSEFieldValue(ev.Type)
	if sendHub {
		ch.hub.publishEncoded(trimmedSchool, ev, safeEventType, *bp)
	}
	if sendSchool {
		ch.schoolHub.publishEncoded(trimmedSchool, ev, safeEventType, *bp)
	}
	if sendStudent {
		ch.studentHub.publishEncoded(trimmedReporter, ev, safeEventType, *bp)
	}
	releaseJSONByteSlice(bp)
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

		writeJSON(w, http.StatusCreated, created)
	}
}

func (ch *CaseHandler) handleListStudentCases(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role

		key := respCacheKey{
			route:   respRouteStudentCases,
			role:    userRole,
			actorID: userID,
		}
		preExt, preStudentVer, cacheable := ch.store.StudentCasesCacheTokenFor(userID)
		preVer := respCacheVersion{v0: preExt, v1: preStudentVer}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			cases, err := ch.store.ListStudentCasesView(ctx, userID)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &cases); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postStudentVer, postOK := ch.store.StudentCasesCacheTokenFor(userID)
			return respCacheVersion{v0: postExt, v1: postStudentVer}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleGetStudentCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role
		caseID := strings.TrimSpace(req.PathValue("id"))

		key := respCacheKey{
			route:   respRouteStudentCaseDetail,
			role:    userRole,
			actorID: userID,
			scopeID: caseID,
		}
		preExt, preDetailVer, cacheable := ch.store.CaseDetailCacheTokenFor(caseID)
		preVer := respCacheVersion{v0: preExt, v1: preDetailVer}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			detail, err := ch.store.GetStudentCaseDetailView(ctx, userID, caseID)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &detail); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postDetailVer, postOK := ch.store.CaseDetailCacheTokenFor(caseID)
			return respCacheVersion{v0: postExt, v1: postDetailVer}, postOK, nil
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

		writeJSON(w, http.StatusOK, closedCase)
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
		if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, ceilingKey, ceilingLimit, time.Minute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}
		if !isRedUrgent {
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseReopenUser, key: user.ID}, attachmentUserAttemptsPerMinute, time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		} else if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseReopenRedUser, key: user.ID}, caseReopenRedUserAttemptsPerMinute, time.Minute); !allowed {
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

		writeJSON(w, http.StatusOK, res.Detail)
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
			confirmCaseCode = strings.TrimSpace(queryParamFast(req.URL.RawQuery, "confirm_case_code"))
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
			studentCeilingKey = rateKey{scope: rateScopeCaseMsgCeilingUser, key: user.ID}
			studentCeilingLimit = max(caseMsgStudentAttemptsPerMinute, caseMsgCrisisUserAttemptsPerMinute)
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
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseMsgIP, key: h.rateLimitClientIP(req)}, h.effectiveCaseMsgIPLimit(), time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		if user.Role == store.RoleStudent {
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, studentCeilingKey, studentCeilingLimit, time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}
		msgLimit := caseMsgStaffAttemptsPerMinute
		burstLimit := caseMsgStaffBurstLimit
		duplicateWindow := caseMsgStaffDuplicateWindow
		if user.Role == store.RoleStudent {
			msgLimit = caseMsgStudentAttemptsPerMinute
			burstLimit = caseMsgStudentBurstLimit
			duplicateWindow = caseMsgStudentDuplicateWindow
		}

		spamScopeKey := rateKey{scope: rateScopeCaseMsgDup, key: user.ID, subKey: caseID}
		var digest chatSpamDigest
		var hasText bool
		if !isRedCrisis {
			var isDuplicate bool
			var dupRetryAfter int
			digest, hasText, _, isDuplicate, dupRetryAfter = h.checkChatDuplicateKeyAt(now, spamScopeKey, payload.Body, "", "")
			if isDuplicate {
				writeRateLimitedWithReason(w, dupRetryAfter, "duplicate message")
				return
			}
			burstKey := rateKey{scope: rateScopeCaseMsgBurstUser, key: user.ID}
			if hasLatentSignal {
				burstKey = rateKey{scope: rateScopeCaseMsgLatentBurstUser, key: user.ID}
			}
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, burstKey, burstLimit, caseMsgBurstWindow); !allowed {
				writeRateLimitedWithReason(w, retryAfter, "sending too fast")
				return
			}
			if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseMsgUser, key: user.ID}, msgLimit, time.Minute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		} else if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseMsgCrisisUser, key: user.ID}, caseMsgCrisisUserAttemptsPerMinute, time.Minute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}

		msg, updatedCase, escalatedToRed, err := ch.store.AddCaseMessageWithAnalysis(req.Context(), user, caseID, payload.Body, precomputedAssess)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}

		if !isRedCrisis && !escalatedToRed {
			h.recordChatMessageDigestKeyAt(h.currentTime(), spamScopeKey, digest, hasText, "", "", duplicateWindow)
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

		writeJSON(w, http.StatusCreated, msg)
	}
}

func (ch *CaseHandler) handleAddStudentAttachment(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		if allowed, _ := h.allowAttempt(rateKey{scope: rateScopeCaseAttachUser, key: user.ID}, attachmentUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, 60)
			return
		}

		contentType := strings.TrimSpace(req.Header.Get("Content-Type"))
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
		if isMultipart {
			in, ok = parseMultipartAttachmentResolved(w, req, stageDir, stageDirResolved, caseIsSensitive, caseLatent)
		} else {
			ok = decodeJSON(w, req, &in, defaultMaxJSONBytes)
		}
		if !ok {
			return
		}
		if caseHasIntimateMedia {
			in.SensitiveUnder18 = true
		}
		if in.Streamed != nil {
			defer in.Streamed.Cleanup()
		}

		att, updatedCase, escalatedToRed, err := ch.store.AddCaseAttachmentWithPreflight(req.Context(), user, caseID, in, &preflight)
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

		writeJSON(w, http.StatusCreated, att)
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
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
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

func assessMetadataNote(raw string) safety.CaseContextAssessment {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return safety.CaseContextAssessment{}
	}
	return safety.AnalyzeCaseMessageText(trimmed)
}

func isSensitiveMetadataAssessment(assess safety.CaseContextAssessment, caseLatent safety.LatentCrisisFlags) bool {
	return assess.Risk == safety.CaseRiskRed ||
		(assess.LatentFlags&safety.FlagIntimateMedia != 0) ||
		safety.HasCrossTurnCrisis(caseLatent, assess.LatentFlags)
}

func parseMultipartAttachment(w http.ResponseWriter, req *http.Request, dataDir string, caseIsSensitiveMedia bool) (store.AddAttachmentInput, bool) {
	return parseMultipartAttachmentResolved(w, req, dataDir, false, caseIsSensitiveMedia, 0)
}

func parseMultipartAttachmentResolved(w http.ResponseWriter, req *http.Request, dataDir string, dataDirResolved bool, caseIsSensitiveMedia bool, caseLatent safety.LatentCrisisFlags) (store.AddAttachmentInput, bool) {
	if req.Body == nil {
		writeError(w, http.StatusBadRequest, "missing multipart body")
		return store.AddAttachmentInput{}, false
	}
	const maxMultipartBodyBytes = store.MaxAttachmentBytes + maxMultipartOverheadBytes
	if req.ContentLength > maxMultipartBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return store.AddAttachmentInput{}, false
	}

	rc := http.NewResponseController(w)
	deadline := time.Now().Add(multipartUploadTimeout)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)

	req.Body = http.MaxBytesReader(w, req.Body, maxMultipartBodyBytes)
	reader, err := req.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return store.AddAttachmentInput{}, false
	}

	var in store.AddAttachmentInput
	var fileMimeType string
	var streamedTempPath string
	cleanupStreamed := func() {
		if streamedTempPath != "" {
			_ = os.Remove(streamedTempPath)
			streamedTempPath = ""
		}
		if in.Streamed != nil {
			in.Streamed.Cleanup()
			in.Streamed = nil
		}
	}
	caseIsSensitive := caseIsSensitiveMedia || (caseLatent&safety.FlagIntimateMedia != 0)
	hasFile := false
	seenSensitiveField := false
	seenMetadataNote := false
	streamedKnownSensitive := false
	var noteAssess safety.CaseContextAssessment
	noteAssessed := false
	earlyMIMERejected := false
	hasMemBufSlot := false
	defer func() {
		if hasMemBufSlot {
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
			return store.AddAttachmentInput{}, false
		}
		partCount++
		if partCount > maxMultipartParts {
			if part != nil {
				_ = part.Close()
			}
			cleanupStreamed()
			writeError(w, http.StatusBadRequest, "too many multipart parts")
			return store.AddAttachmentInput{}, false
		}

		name := part.FormName()
		if name == "file" {
			if hasFile {
				_ = part.Close()
				cleanupStreamed()
				writeError(w, http.StatusBadRequest, "multiple file parts are not supported")
				return store.AddAttachmentInput{}, false
			}
			hasFile = true
			fileMimeType = strings.TrimSpace(part.Header.Get("Content-Type"))
			if seenMetadataNote && !noteAssessed {
				noteAssess = assessMetadataNote(in.MetadataNote)
				noteAssessed = true
			}
			noteSensitive := isSensitiveMetadataAssessment(noteAssess, caseLatent)
			knownSensitive := caseIsSensitive || in.SensitiveUnder18 || noteSensitive
			streamedKnownSensitive = knownSensitive
			needFileOnDisk := !knownSensitive && dataDir != ""
			canSpillDuringRead := !knownSensitive && seenSensitiveField && seenMetadataNote && noteAssess.LatentFlags == 0
			earlyMIMEChecked := false

			bufPtr := attachmentCopyBufPool.Get().(*[]byte)
			buf := *bufPtr
			hasher := sha256.New()
			var sniffHead []byte
			var inlineBuf []byte
			var tempFile *os.File
			var totalSize int64

			var readErr error
			for {
				n, partReadErr := part.Read(buf)
				if n > 0 {
					totalSize += int64(n)
					if totalSize > store.MaxAttachmentBytes {
						attachmentCopyBufPool.Put(bufPtr)
						_ = part.Close()
						if tempFile != nil {
							_ = tempFile.Close()
						}
						cleanupStreamed()
						writeError(w, http.StatusRequestEntityTooLarge, "attachment exceeds 5MB limit")
						return store.AddAttachmentInput{}, false
					}
					chunk := buf[:n]
					_, _ = hasher.Write(chunk)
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
							needFileOnDisk = false
							inlineBuf = nil
						}
					}
					if needFileOnDisk {
						if tempFile == nil && len(inlineBuf)+n <= multipartInlineLimit {
							inlineBuf = append(inlineBuf, chunk...)
						} else if !canSpillDuringRead {
							if !hasMemBufSlot {
								select {
								case multipartMemoryBufferSem <- struct{}{}:
									hasMemBufSlot = true
								default:
									attachmentCopyBufPool.Put(bufPtr)
									_ = part.Close()
									cleanupStreamed()
									writeServiceUnavailable(w, 5, "upload capacity busy")
									return store.AddAttachmentInput{}, false
								}
							}
							inlineBuf = append(inlineBuf, chunk...)
						} else {
							if tempFile == nil {
								realDataDir := dataDir
								if !dataDirResolved {
									resolved, evalErr := filepath.EvalSymlinks(dataDir)
									if evalErr != nil {
										attachmentCopyBufPool.Put(bufPtr)
										_ = part.Close()
										cleanupStreamed()
										writeError(w, http.StatusInternalServerError, "internal error")
										return store.AddAttachmentInput{}, false
									}
									realDataDir = resolved
								}
								tf, createErr := os.CreateTemp(realDataDir, ".att-stage-*")
								if createErr != nil {
									attachmentCopyBufPool.Put(bufPtr)
									_ = part.Close()
									cleanupStreamed()
									writeError(w, http.StatusInternalServerError, "internal error")
									return store.AddAttachmentInput{}, false
								}
								_ = tf.Chmod(0o600)
								tempFile = tf
								streamedTempPath = tf.Name()
								if len(inlineBuf) > 0 {
									if _, writeErr := tempFile.Write(inlineBuf); writeErr != nil {
										attachmentCopyBufPool.Put(bufPtr)
										_ = part.Close()
										_ = tempFile.Close()
										cleanupStreamed()
										writeError(w, http.StatusInternalServerError, "internal error")
										return store.AddAttachmentInput{}, false
									}
									inlineBuf = nil
								}
							}
							if _, writeErr := tempFile.Write(chunk); writeErr != nil {
								attachmentCopyBufPool.Put(bufPtr)
								_ = part.Close()
								_ = tempFile.Close()
								cleanupStreamed()
								writeError(w, http.StatusInternalServerError, "internal error")
								return store.AddAttachmentInput{}, false
							}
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
			if tempFile != nil {
				if closeErr := tempFile.Close(); closeErr != nil && readErr == nil {
					cleanupStreamed()
					writeError(w, http.StatusInternalServerError, "internal error")
					return store.AddAttachmentInput{}, false
				}
			}
			if readErr != nil {
				cleanupStreamed()
				writeMultipartReadError(w, readErr, "failed to read file part")
				return store.AddAttachmentInput{}, false
			}
			if !knownSensitive && !earlyMIMEChecked && len(sniffHead) > 0 {
				earlyMIMEChecked = true
				if !isAllowedEarlyAttachmentMIME(sniffHead) {
					earlyMIMERejected = true
					inlineBuf = nil
				}
			}
			if totalSize > 0 {
				var sum [sha256.Size]byte
				hasher.Sum(sum[:0])
				var encoded [sha256.Size * 2]byte
				hex.Encode(encoded[:], sum[:])
				in.Streamed = &store.StreamedAttachmentContent{
					Size:       totalSize,
					SHA256Hash: string(encoded[:]),
					SniffHead:  sniffHead,
					TempPath:   streamedTempPath,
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
			return store.AddAttachmentInput{}, false
		}
		if len(fieldBytes) > maxMultipartFieldBytes {
			cleanupStreamed()
			writeError(w, http.StatusBadRequest, "form field too large")
			return store.AddAttachmentInput{}, false
		}

		fieldValue := string(fieldBytes)
		switch name {
		case "metadata_note":
			if seenMetadataNote {
				cleanupStreamed()
				writeError(w, http.StatusBadRequest, "duplicate metadata_note field")
				return store.AddAttachmentInput{}, false
			}
			seenMetadataNote = true
			in.MetadataNote = fieldValue
		case "sha256_hash":
			in.SHA256Hash = fieldValue
		case "mime_type":
			in.MimeType = fieldValue
		case "sensitive_under_18":
			if seenSensitiveField {
				cleanupStreamed()
				writeError(w, http.StatusBadRequest, "duplicate sensitive_under_18 field")
				return store.AddAttachmentInput{}, false
			}
			seenSensitiveField = true
			trimmedBool := strings.TrimSpace(fieldValue)
			if trimmedBool != "" {
				parsed, parseErr := strconv.ParseBool(trimmedBool)
				if parseErr != nil {
					cleanupStreamed()
					writeError(w, http.StatusBadRequest, "invalid sensitive_under_18 value")
					return store.AddAttachmentInput{}, false
				}
				if !(hasFile && streamedKnownSensitive && !parsed) {
					in.SensitiveUnder18 = parsed
				}
			}
		}
	}

	if seenMetadataNote && !noteAssessed {
		noteAssess = assessMetadataNote(in.MetadataNote)
		noteAssessed = true
	}
	noteSensitiveAfter := isSensitiveMetadataAssessment(noteAssess, caseLatent)
	isSensitiveAfter := caseIsSensitive || in.SensitiveUnder18 || noteSensitiveAfter
	deferMIMERejectToStore := false
	if isSensitiveAfter {
		if in.Streamed != nil {
			in.Streamed.Cleanup()
			in.Streamed.Inline = nil
			in.Streamed.SniffHead = nil
		}
	} else if earlyMIMERejected {
		if noteAssess.LatentFlags != 0 {
			deferMIMERejectToStore = true
		} else {
			cleanupStreamed()
			writeError(w, http.StatusBadRequest, "validation error: unsupported attachment content type")
			return store.AddAttachmentInput{}, false
		}
	} else if in.Streamed != nil && in.Streamed.TempPath == "" && len(in.Streamed.Inline) > multipartInlineLimit && dataDir != "" && noteAssess.LatentFlags == 0 {
		realDataDir := dataDir
		if !dataDirResolved {
			resolved, evalErr := filepath.EvalSymlinks(dataDir)
			if evalErr != nil {
				cleanupStreamed()
				writeError(w, http.StatusInternalServerError, "internal error")
				return store.AddAttachmentInput{}, false
			}
			realDataDir = resolved
		}
		stagedFile, createErr := os.CreateTemp(realDataDir, ".att-stage-*")
		if createErr != nil {
			cleanupStreamed()
			writeError(w, http.StatusInternalServerError, "internal error")
			return store.AddAttachmentInput{}, false
		}
		streamedTempPath = stagedFile.Name()
		_ = stagedFile.Chmod(0o600)
		if _, writeErr := stagedFile.Write(in.Streamed.Inline); writeErr != nil {
			_ = stagedFile.Close()
			cleanupStreamed()
			writeError(w, http.StatusInternalServerError, "internal error")
			return store.AddAttachmentInput{}, false
		}
		if closeErr := stagedFile.Close(); closeErr != nil {
			cleanupStreamed()
			writeError(w, http.StatusInternalServerError, "internal error")
			return store.AddAttachmentInput{}, false
		}
		in.Streamed.TempPath = streamedTempPath
		in.Streamed.Inline = nil
	}
	if strings.TrimSpace(in.MimeType) == "" && fileMimeType != "" {
		if (isSensitiveAfter || deferMIMERejectToStore) && !isAllowedEarlyDeclaredMIME(fileMimeType) {
			in.MimeType = "application/octet-stream"
		} else {
			in.MimeType = fileMimeType
		}
	}
	return in, true
}

func (ch *CaseHandler) handleListCounselorSchools(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID := user.ID
		userRole := user.Role

		key := respCacheKey{
			route:   respRouteCounselorSchools,
			role:    userRole,
			actorID: userID,
		}
		preExt, preSchool, preAssign, cacheable := ch.store.CounselorSchoolsCacheTokenFor(userID)
		preVer := respCacheVersion{v0: preExt, v1: preSchool, v2: preAssign}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			schools, err := ch.store.ListCounselorSchoolsView(ctx, userID)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &schools); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postSchool, postAssign, postOK := ch.store.CounselorSchoolsCacheTokenFor(userID)
			return respCacheVersion{v0: postExt, v1: postSchool, v2: postAssign}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleListCounselorCases(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actor := *user

		var filter store.CounselorCaseFilter
		if rawQuery := req.URL.RawQuery; rawQuery != "" {
			limit, ok := parseOptionalIntValue(w, queryParamFast(rawQuery, "limit"), "limit", true)
			if !ok {
				return
			}
			offset, ok := parseOptionalIntValue(w, queryParamFast(rawQuery, "offset"), "offset", false)
			if !ok {
				return
			}
			if offset > maxCaseListOffset {
				writeError(w, http.StatusBadRequest, "invalid offset")
				return
			}
			filter = store.CounselorCaseFilter{
				SchoolID: strings.TrimSpace(queryParamFast(rawQuery, "school_id")),
				Lane:     strings.TrimSpace(queryParamFast(rawQuery, "lane")),
				Status:   strings.TrimSpace(queryParamFast(rawQuery, "status")),
				Limit:    limit,
				Offset:   offset,
				AfterID:  strings.TrimSpace(queryParamFast(rawQuery, "after_id")),
			}
			if filter.AfterID != "" && (filter.Offset != 0 || len(filter.AfterID) > maxCaseCursorIDLen) {
				writeError(w, http.StatusBadRequest, "invalid after_id")
				return
			}
		}
		filter.Limit = store.ClampCaseListLimit(filter.Limit)

		route := respRouteCounselorCases
		if filter.SchoolID != "" {
			route = respRouteCounselorSchoolCases
		}
		key := respCacheKey{
			route:   route,
			role:    actor.Role,
			actorID: actor.ID,
			scopeID: filter.SchoolID,
			filter1: filter.Lane,
			filter2: filter.Status,
			afterID: filter.AfterID,
			limit:   filter.Limit,
			offset:  filter.Offset,
		}
		preExt, preAuth, preAssign, preCase, cacheable := ch.store.CounselorCasesCacheTokenFor(actor.ID, filter.SchoolID)
		preVer := respCacheVersion{v0: preExt, v1: preAuth, v2: preAssign, v3: preCase}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			cases, err := ch.store.ListCounselorCasesView(ctx, actor, filter)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &cases); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postAuth, postAssign, postCase, postOK := ch.store.CounselorCasesCacheTokenFor(actor.ID, filter.SchoolID)
			return respCacheVersion{v0: postExt, v1: postAuth, v2: postAssign, v3: postCase}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleGetCounselorCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		caseID := strings.TrimSpace(req.PathValue("id"))
		preExt, preCaseVer, preAuthGen, preOK := ch.store.CounselorCaseDetailCacheTokenFor(caseID)
		detail, err := ch.store.GetCounselorCaseDetailView(req.Context(), user, caseID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		if preOK {
			postExt, postCaseVer, postAuthGen, postOK := ch.store.CounselorCaseDetailCacheTokenFor(caseID)
			preVer := respCacheVersion{v0: preExt, v1: preCaseVer, v2: preAuthGen}
			postVer := respCacheVersion{v0: postExt, v1: postCaseVer, v2: postAuthGen}
			if postOK && postVer == preVer {
				key := respCacheKey{
					route:   respRouteCounselorCaseDetail,
					scopeID: caseID,
				}
				if h.tryServeCachedJSON(w, req, key, preVer) {
					return
				}
				h.writeAndCacheJSON(w, req, key, preVer, postVer, postOK, &detail)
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

		writeJSON(w, http.StatusOK, res.Case)
	}
}

func (ch *CaseHandler) handleCounselorEvents(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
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
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if strings.TrimSpace(user.SchoolID) == "" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		subscribedSchools := []string{user.SchoolID}
		ch.streamCaseEvents(w, req, h, ch.schoolHub, store.RoleSchoolStaff, subscribedSchools, func(currentUser store.User) (bool, error) {
			return currentUser.SchoolID == user.SchoolID, nil
		}, "forbidden")
	}
}

func (ch *CaseHandler) handleStudentCaseEvents(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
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
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeSSEConnectUser, key: user.ID}, sseConnectUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}
	if targetHub == nil {
		writeServiceUnavailable(w, 5, "event stream unavailable")
		return
	}

	rawToken := bearerToken(req)
	tokenDigest, tokenHash, hasToken := digestAndHashBearerToken(rawToken)

	rawLastEventID := strings.TrimSpace(req.Header.Get("Last-Event-ID"))
	if rawLastEventID == "" {
		rawLastEventID = strings.TrimSpace(queryParamFast(req.URL.RawQuery, "last_event_id"))
	}
	eventsCh, replayedEvents, needsResync, resyncFrame, resyncBarrierID, unsubscribe, subErr := targetHub.SubscribeSessionFromRaw(
		user.ID,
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
	defer unsubscribe()

	if !hasToken {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	snapExt, snapAuthSeq := ch.store.AuthCacheGen()
	currentUser, authErr := ch.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
	if authErr != nil {
		h.writeStoreError(w, authErr)
		return
	}
	if currentUser.ID != user.ID || currentUser.Status != store.UserStatusActive || currentUser.Role != allowedRole {
		writeError(w, http.StatusForbidden, "forbidden")
		return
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

	headers := w.Header()
	headers.Set("Content-Type", "text/event-stream")
	headers["Cache-Control"] = headerValCacheControlSSE
	if req.ProtoMajor == 1 {
		headers.Set("Connection", "keep-alive")
	}
	headers.Set("X-Accel-Buffering", "no")

	w.WriteHeader(http.StatusOK)
	var lastReplayedByScope map[string]uint64
	hasInitialExtra := (needsResync && len(resyncFrame) > 0) || (!needsResync && len(replayedEvents) > 0)
	if !hasInitialExtra {
		if err := writeAndFlushSSEFrame(w, rc, sseConnectedFrame); err != nil {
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
		writeErr := writeAndFlushSSEFrame(w, rc, batchBuf.Bytes())
		releaseSSEBatchBuf(batchBuf)
		if writeErr != nil {
			return
		}
	}

	keepalive := ch.keepaliveInterval
	if keepalive <= 0 {
		keepalive = defaultSSEKeepaliveInterval
	}
	timer := time.NewTimer(jitterKeepalive(keepalive))
	defer timer.Stop()

	resolveCaseFrame := func(ev CaseEvent) []byte {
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

	for {
		select {
		case <-req.Context().Done():
			return
		case <-targetHub.Done():
			return
		case ev, open := <-eventsCh:
			if !open {
				return
			}
			firstFrame := resolveCaseFrame(ev)
			closedAfterBatch := false
			var batchBuf *bytes.Buffer
			for drained := 1; drained < maxSSECoalesceFrames; drained++ {
				select {
				case nextEv, nextOpen := <-eventsCh:
					if !nextOpen {
						closedAfterBatch = true
						drained = maxSSECoalesceFrames
						continue
					}
					nextFrame := resolveCaseFrame(nextEv)
					if len(nextFrame) == 0 {
						continue
					}
					if len(firstFrame) == 0 && batchBuf == nil {
						firstFrame = nextFrame
						continue
					}
					if batchBuf == nil {
						batchBuf = borrowSSEBatchBuf()
						batchBuf.Write(firstFrame)
					}
					batchBuf.Write(nextFrame)
				default:
					drained = maxSSECoalesceFrames
				}
			}
			if batchBuf != nil {
				writeErr := writeAndFlushSSEFrame(w, rc, batchBuf.Bytes())
				releaseSSEBatchBuf(batchBuf)
				if writeErr != nil {
					return
				}
			} else if len(firstFrame) > 0 {
				if err := writeAndFlushSSEFrame(w, rc, firstFrame); err != nil {
					return
				}
			}
			if closedAfterBatch {
				return
			}
		case <-timer.C:
			if time.Since(lastAuthVerifiedAt) >= sseAuthMaxSkipInterval || !ch.store.AuthTokensFresh(snapExt, snapAuthSeq) {
				nextExt, nextAuthSeq := ch.store.AuthCacheGen()
				currentUser, authErr := ch.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
				if authErr != nil || currentUser.Status != store.UserStatusActive || currentUser.Role != allowedRole {
					return
				}
				snapExt = nextExt
				snapAuthSeq = nextAuthSeq
				lastAuthVerifiedAt = time.Now()
				if verifyAccess != nil {
					if accessOK, accessErr := verifyAccess(currentUser); accessErr != nil || !accessOK {
						return
					}
				}
			} else if verifyAccess != nil {
				if accessOK, accessErr := verifyAccess(user); accessErr != nil || !accessOK {
					return
				}
			}
			if err := writeAndFlushSSEFrame(w, rc, ssePingFrame); err != nil {
				return
			}
			timer.Reset(jitterKeepalive(keepalive))
		}
	}
}

func (ch *CaseHandler) handleListSchoolCases(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actor := *user

		schoolID := strings.TrimSpace(queryParamFast(req.URL.RawQuery, "school_id"))
		targetSchool := schoolID
		if targetSchool == "" {
			targetSchool = strings.TrimSpace(actor.SchoolID)
		}
		route := respRouteSchoolCases
		if targetSchool != "" {
			route = respRouteSchoolScopedCases
		}
		key := respCacheKey{
			route:   route,
			role:    actor.Role,
			actorID: strings.TrimSpace(actor.SchoolID),
			scopeID: schoolID,
		}
		preExt, preCase, cacheable := ch.store.SchoolCasesCacheTokenFor(targetSchool)
		preVer := respCacheVersion{v0: preExt, v1: preCase}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			cases, err := ch.store.ListSchoolEscalatedCasesForActorView(ctx, actor, schoolID)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &cases); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postCase, postOK := ch.store.SchoolCasesCacheTokenFor(targetSchool)
			return respCacheVersion{v0: postExt, v1: postCase}, postOK, nil
		})
	}
}

func (ch *CaseHandler) handleGetSchoolCase(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		caseID := strings.TrimSpace(req.PathValue("id"))
		preExt, preCaseVer, preOK := ch.store.CaseDetailCacheTokenFor(caseID)
		detail, err := ch.store.GetSchoolEscalatedCaseDetailView(req.Context(), user, caseID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		if preOK {
			postExt, postCaseVer, postOK := ch.store.CaseDetailCacheTokenFor(caseID)
			preVer := respCacheVersion{v0: preExt, v1: preCaseVer}
			postVer := respCacheVersion{v0: postExt, v1: postCaseVer}
			if postOK && postVer == preVer {
				key := respCacheKey{
					route:   respRouteSchoolCaseDetail,
					scopeID: caseID,
				}
				if h.tryServeCachedJSON(w, req, key, preVer) {
					return
				}
				h.writeAndCacheJSON(w, req, key, preVer, postVer, postOK, &detail)
				return
			}
		}
		writeJSONWithETag(w, req, http.StatusOK, &detail)
	}
}

func (ch *CaseHandler) heatmapCacheToken(targetSchool string) (respCacheVersion, bool) {
	if ch.store == nil || targetSchool == "" {
		return respCacheVersion{}, false
	}
	extGen, hVer, sGen, ok := ch.store.HeatmapAndSchoolsCacheToken(targetSchool)
	if !ok {
		return respCacheVersion{}, false
	}
	return respCacheVersion{v0: extGen, v1: hVer, v2: sGen}, true
}

func (ch *CaseHandler) handleSchoolHeatmap(h *Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, ok := userPtrFromRequest(w, req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		actor := *user

		days := store.HeatmapDefaultDays
		rawQuery := req.URL.RawQuery
		if rawDays := strings.TrimSpace(queryParamFast(rawQuery, "days")); rawDays != "" {
			parsed, err := strconv.Atoi(rawDays)
			if err != nil || parsed <= 0 {
				writeError(w, http.StatusBadRequest, "invalid days parameter")
				return
			}
			days = parsed
		}
		cacheDays := min(days, 365)

		schoolID := strings.TrimSpace(queryParamFast(rawQuery, "school_id"))
		targetSchool := schoolID
		if targetSchool == "" {
			targetSchool = strings.TrimSpace(actor.SchoolID)
		}
		key := respCacheKey{
			route:   respRouteSchoolHeatmap,
			role:    actor.Role,
			actorID: strings.TrimSpace(actor.SchoolID),
			scopeID: schoolID,
			limit:   cacheDays,
		}
		preVer, cacheable := ch.heatmapCacheToken(targetSchool)
		h.serveCachedRoute(w, req, key, preVer, cacheable, analyticsCacheTTL, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			heatmap, err := ch.store.GetSchoolHeatmapForSchoolView(ctx, actor, schoolID, days)
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &heatmap); err != nil {
				return respCacheVersion{}, false, err
			}
			postVer, postOK := ch.heatmapCacheToken(targetSchool)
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

	timer := time.NewTimer(alertShutdownGraceTimeout)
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
		<-done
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
