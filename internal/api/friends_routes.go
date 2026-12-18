package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"keben/internal/store"
)

type friendMessageSSEPayload struct {
	Type         string              `json:"type"`
	FriendshipID string              `json:"friendship_id"`
	Message      store.FriendMessage `json:"message"`
	CreatedAt    string              `json:"created_at"`
}

type friendReactionSSEPayload struct {
	Type         string                        `json:"type"`
	FriendshipID string                        `json:"friendship_id"`
	MessageID    string                        `json:"message_id"`
	Reactions    []store.FriendMessageReaction `json:"reactions"`
	CreatedAt    string                        `json:"created_at"`
}

type friendMessageRecalledSSEPayload struct {
	Type            string              `json:"type"`
	FriendshipID    string              `json:"friendship_id"`
	MessageID       string              `json:"message_id"`
	Message         store.FriendMessage `json:"message"`
	IsLatestMessage bool                `json:"is_latest_message,omitempty"`
	RecalledAt      string              `json:"recalled_at"`
	CreatedAt       string              `json:"created_at"`
}

type friendTypingSSEPayload struct {
	Type         string `json:"type"`
	FriendshipID string `json:"friendship_id"`
	IsTyping     bool   `json:"is_typing"`
	ExpiresInMS  int    `json:"expires_in_ms,omitempty"`
	CreatedAt    string `json:"created_at"`
}

type friendshipUpdatedSSEPayload struct {
	Type         string             `json:"type"`
	Action       string             `json:"action"`
	FriendshipID string             `json:"friendship_id"`
	Friendship   *store.FriendEntry `json:"friendship,omitempty"`
	CreatedAt    string             `json:"created_at"`
}

func (h *Handler) registerFriendRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/friends/events", h.requireAuth(store.RoleStudent)(h.streamFriendEvents))
	mux.HandleFunc("GET /api/friends/lookup", h.requireAuth(store.RoleStudent)(h.lookupFriend))
	mux.HandleFunc("GET /api/friends", h.requireAuth(store.RoleStudent)(h.listFriends))
	mux.HandleFunc("POST /api/friends/requests", h.requireAuth(store.RoleStudent)(h.sendFriendRequest))
	mux.HandleFunc("POST /api/friends/{id}/accept", h.requireAuth(store.RoleStudent)(h.acceptFriendRequest))
	mux.HandleFunc("DELETE /api/friends/{id}", h.requireAuth(store.RoleStudent)(h.deleteFriendship))
	mux.HandleFunc("GET /api/friends/{id}/messages", h.requireAuth(store.RoleStudent)(h.listFriendMessages))
	mux.HandleFunc("POST /api/friends/{id}/messages", h.requireAuth(store.RoleStudent)(h.sendFriendMessage))
	mux.HandleFunc("DELETE /api/friends/{id}/messages/{messageId}", h.requireAuth(store.RoleStudent)(h.recallFriendMessage))
	mux.HandleFunc("PUT /api/friends/{id}/messages/{messageId}/reaction", h.requireAuth(store.RoleStudent)(h.toggleFriendMessageReaction))
	mux.HandleFunc("POST /api/friends/{id}/typing", h.requireAuth(store.RoleStudent)(h.sendFriendTyping))
}

func (h *Handler) streamFriendEvents(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeSSEConnectUser, key: user.ID}, sseConnectUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	rawToken := bearerToken(req)
	tokenDigest, tokenHash, hasToken := digestAndHashBearerToken(rawToken)
	rawLastEventID := strings.TrimSpace(req.Header.Get("Last-Event-ID"))
	if rawLastEventID == "" {
		rawLastEventID = strings.TrimSpace(queryParamFast(req.URL.RawQuery, "last_event_id"))
	}

	eventsCh, replayedEvents, needsResync, resyncFrame, lastReplayedSeq, unsubscribe, subErr := h.friendsHub.SubscribeSessionFrom(
		user.ID,
		tokenHash,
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
	snapExt, snapAuthSeq := h.store.AuthCacheGen()
	currentUser, authErr := h.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
	if authErr != nil {
		h.writeStoreError(w, authErr)
		return
	}
	if currentUser.ID != user.ID || currentUser.Status != store.UserStatusActive || currentUser.Role != store.RoleStudent {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	lastAuthVerifiedAt := time.Now()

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
			for _, ev := range replayedEvents {
				if len(ev.wireFrame) > 0 {
					batchBuf.Write(ev.wireFrame)
				}
			}
		}
		writeErr := writeAndFlushSSEFrame(w, rc, batchBuf.Bytes())
		releaseSSEBatchBuf(batchBuf)
		if writeErr != nil {
			return
		}
	}

	keepalive := h.friendKeepaliveInterval
	if keepalive <= 0 {
		keepalive = defaultSSEKeepaliveInterval
	}
	timer := time.NewTimer(jitterKeepalive(keepalive))
	defer timer.Stop()

	resolveFriendFrame := func(ev FriendEvent) []byte {
		if ev.Seq > 0 && ev.Seq <= lastReplayedSeq {
			return nil
		}
		return ev.wireFrame
	}

	for {
		select {
		case <-req.Context().Done():
			return
		case <-h.friendsHub.Done():
			return
		case ev, open := <-eventsCh:
			if !open {
				return
			}
			firstFrame := resolveFriendFrame(ev)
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
					nextFrame := resolveFriendFrame(nextEv)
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
			if time.Since(lastAuthVerifiedAt) >= sseAuthMaxSkipInterval || !h.store.AuthTokensFresh(snapExt, snapAuthSeq) {
				nextExt, nextAuthSeq := h.store.AuthCacheGen()
				currentUser, authErr := h.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
				if authErr != nil || currentUser.Status != store.UserStatusActive || currentUser.Role != store.RoleStudent {
					return
				}
				snapExt = nextExt
				snapAuthSeq = nextAuthSeq
				lastAuthVerifiedAt = time.Now()
			}
			if err := writeAndFlushSSEFrame(w, rc, ssePingFrame); err != nil {
				return
			}
			timer.Reset(jitterKeepalive(keepalive))
		}
	}
}

func (h *Handler) lookupFriend(w http.ResponseWriter, req *http.Request) {
	user, ok := userPtrFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendLookupUser, key: user.ID}, friendLookupUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	result, err := h.store.LookupFriendByCode(req.Context(), *user, queryParamFast(req.URL.RawQuery, "code"))
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	var stack [512]byte
	if len(result.FriendCode)+len(result.DisplayName)+len(result.Relation)+len(result.FriendshipID) <= 180 {
		writeJSONBytes(w, http.StatusOK, appendFriendLookupJSONLine(stack[:0], &result))
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendFriendLookupJSONLine(*bp, &result)
	writeJSONBytes(w, http.StatusOK, *bp)
	releaseJSONByteSlice(bp)
}

func (h *Handler) listFriends(w http.ResponseWriter, req *http.Request) {
	user, ok := userPtrFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	actor := *user

	key := respCacheKey{
		route:   respRouteFriendsList,
		role:    actor.Role,
		actorID: actor.ID,
	}
	preExt, preAuth, preFriend, preUserVer, cacheable := h.store.FriendsListCacheToken(actor.ID)
	preVer := respCacheVersion{v0: preExt, v1: preAuth, v2: preFriend, v3: preUserVer}
	h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
		entries, err := h.store.ListFriendsView(ctx, actor)
		if err != nil {
			return respCacheVersion{}, false, err
		}
		resp := friendsListResponse{Friends: entries}
		if err := marshalJSONWithNewline(buf, &resp); err != nil {
			return respCacheVersion{}, false, err
		}
		postExt, postAuth, postFriend, postUserVer, postOK := h.store.FriendsListCacheToken(actor.ID)
		return respCacheVersion{v0: postExt, v1: postAuth, v2: postFriend, v3: postUserVer}, postOK, nil
	})
}

func (h *Handler) sendFriendRequest(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendRequestUser, key: user.ID}, friendActionUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in struct {
		FriendCode string `json:"friend_code"`
	}
	if !decodeJSON(w, req, &in, 4096) {
		return
	}

	mutation, err := h.store.SendFriendRequestWithMeta(req.Context(), user, in.FriendCode)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}

	status := http.StatusCreated
	action := "requested"
	if mutation.AutoAccepted {
		status = http.StatusOK
		action = "accepted"
	}
	if h.friendsHub != nil {
		peerEntry := mutation.PeerEntry
		actorEntry := mutation.Entry
		peerEv := friendshipUpdatedSSEPayload{
			Type:         "friendship_updated",
			Action:       action,
			FriendshipID: mutation.Entry.FriendshipID,
			Friendship:   &peerEntry,
			CreatedAt:    mutation.Entry.UpdatedAt,
		}
		actorEv := friendshipUpdatedSSEPayload{
			Type:         "friendship_updated",
			Action:       action,
			FriendshipID: mutation.Entry.FriendshipID,
			Friendship:   &actorEntry,
			CreatedAt:    mutation.Entry.UpdatedAt,
		}
		h.friendsHub.Publish(mutation.PeerUserID, "friendship_updated", &peerEv)
		h.friendsHub.Publish(user.ID, "friendship_updated", &actorEv)
	}
	writeJSON(w, status, mutation.Entry)
}

func (h *Handler) acceptFriendRequest(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendAcceptUser, key: user.ID}, friendAcceptUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	mutation, err := h.store.AcceptFriendRequestWithMeta(req.Context(), user, req.PathValue("id"))
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if h.friendsHub != nil {
		peerEntry := mutation.PeerEntry
		actorEntry := mutation.Entry
		peerEv := friendshipUpdatedSSEPayload{
			Type:         "friendship_updated",
			Action:       "accepted",
			FriendshipID: mutation.Entry.FriendshipID,
			Friendship:   &peerEntry,
			CreatedAt:    mutation.Entry.UpdatedAt,
		}
		actorEv := friendshipUpdatedSSEPayload{
			Type:         "friendship_updated",
			Action:       "accepted",
			FriendshipID: mutation.Entry.FriendshipID,
			Friendship:   &actorEntry,
			CreatedAt:    mutation.Entry.UpdatedAt,
		}
		h.friendsHub.Publish(mutation.PeerUserID, "friendship_updated", &peerEv)
		h.friendsHub.Publish(user.ID, "friendship_updated", &actorEv)
	}
	writeJSON(w, http.StatusOK, mutation.Entry)
}

func (h *Handler) deleteFriendship(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendDeleteUser, key: user.ID}, friendActionUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	friendshipID := strings.TrimSpace(req.PathValue("id"))
	peerUserID, err := h.store.DeleteFriendshipWithPeer(req.Context(), user, friendshipID)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if h.friendsHub != nil {
		h.friendsHub.InvalidateReplay(peerUserID, user.ID)
		nowStr := store.FormatTime(h.currentTime().UTC())
		payload := friendshipUpdatedSSEPayload{
			Type:         "friendship_updated",
			Action:       "removed",
			FriendshipID: friendshipID,
			CreatedAt:    nowStr,
		}
		h.friendsHub.PublishToUsers([]string{peerUserID, user.ID}, "friendship_updated", &payload)
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: "removed"})
}

func (h *Handler) listFriendMessages(w http.ResponseWriter, req *http.Request) {
	user, ok := userPtrFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	actor := *user

	limit, ok := parseOptionalIntQuery(w, req, "limit", true)
	if !ok {
		return
	}
	limit = store.ClampFriendMessagesLimit(limit)

	rawQuery := req.URL.RawQuery
	afterID := strings.TrimSpace(queryParamFast(rawQuery, "after_id"))
	beforeID := strings.TrimSpace(queryParamFast(rawQuery, "before_id"))
	friendshipID := strings.TrimSpace(req.PathValue("id"))

	if afterID == "" && beforeID == "" {
		_, preExt, preAuth, preFriend, preMsgVer, cacheable, err := h.store.FriendMessagesAuthAndCacheToken(req.Context(), actor, friendshipID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		key := respCacheKey{
			route:   respRouteFriendMessages,
			role:    actor.Role,
			actorID: actor.ID,
			scopeID: friendshipID,
			limit:   limit,
		}
		preVer := respCacheVersion{v0: preExt, v1: preAuth, v2: preFriend, v3: preMsgVer}
		h.serveCachedRoute(w, req, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error) {
			result, err := h.store.ListFriendMessagesPageView(ctx, actor, friendshipID, store.FriendMessagesQuery{
				Limit: limit,
			})
			if err != nil {
				return respCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &result); err != nil {
				return respCacheVersion{}, false, err
			}
			postExt, postAuth, postFriend, postMsgVer, postOK := h.store.FriendMessagesCacheToken(friendshipID)
			return respCacheVersion{v0: postExt, v1: postAuth, v2: postFriend, v3: postMsgVer}, postOK, nil
		})
		return
	}

	result, err := h.store.ListFriendMessagesPageView(req.Context(), actor, friendshipID, store.FriendMessagesQuery{
		Limit:    limit,
		AfterID:  afterID,
		BeforeID: beforeID,
	})
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSONWithETag(w, req, http.StatusOK, &result)
}

func (h *Handler) sendFriendMessage(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var in struct {
		Body             string `json:"body"`
		ReplyToMessageID string `json:"reply_to_message_id"`
	}
	if !decodeJSON(w, req, &in, 16384) {
		return
	}
	if err := store.ValidateFriendMessageBody(in.Body); err != nil {
		h.writeStoreError(w, err)
		return
	}

	friendshipID := strings.TrimSpace(req.PathValue("id"))
	spamScopeKey := rateKey{scope: rateScopeFriendMsgDup, key: user.ID, subKey: friendshipID}
	now := h.currentTime()
	digest, hasText, _, isDuplicate, dupRetryAfter := h.checkChatDuplicateKeyAt(now, spamScopeKey, in.Body, "", "")
	if isDuplicate {
		writeRateLimitedWithReason(w, dupRetryAfter, "duplicate message")
		return
	}
	if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeFriendMsgBurstUser, key: user.ID}, friendMsgUserBurstLimit, friendMsgUserBurstWindow); !allowed {
		writeRateLimitedWithReason(w, retryAfter, "sending too fast")
		return
	}
	if allowed, retryAfter := h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeFriendMsgUser, key: user.ID}, friendMsgUserAttemptsPerMinute, time.Minute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	mutation, err := h.store.SendFriendMessageWithMeta(req.Context(), user, friendshipID, in.Body, in.ReplyToMessageID)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}

	h.recordChatMessageDigestKeyAt(h.currentTime(), spamScopeKey, digest, hasText, "", "", friendMsgDuplicateWindow)
	h.clearTypingCoalesce(user.ID, mutation.Message.FriendshipID)
	if h.friendsHub != nil {
		peerEv := friendMessageSSEPayload{
			Type:         "friend_message",
			FriendshipID: mutation.Message.FriendshipID,
			Message:      mutation.PeerMessage,
			CreatedAt:    mutation.Message.CreatedAt,
		}
		actorEv := friendMessageSSEPayload{
			Type:         "friend_message",
			FriendshipID: mutation.Message.FriendshipID,
			Message:      mutation.Message,
			CreatedAt:    mutation.Message.CreatedAt,
		}
		h.friendsHub.Publish(mutation.PeerUserID, "friend_message", &peerEv)
		h.friendsHub.Publish(user.ID, "friend_message", &actorEv)
	}
	h.dispatchFriendMessagePush(req.Context(), mutation)
	writeJSON(w, http.StatusCreated, mutation.Message)
}

func (h *Handler) recallFriendMessage(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendRecallUser, key: user.ID}, friendRecallUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	mutation, err := h.store.RecallFriendMessageWithMeta(
		req.Context(),
		user,
		req.PathValue("id"),
		req.PathValue("messageId"),
	)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}

	if !mutation.AlreadyRecalled && h.friendsHub != nil {
		h.friendsHub.InvalidateReplay(mutation.PeerUserID, user.ID)
		peerEv := friendMessageRecalledSSEPayload{
			Type:            "friend_message_recalled",
			FriendshipID:    mutation.Message.FriendshipID,
			MessageID:       mutation.Message.ID,
			Message:         mutation.PeerMessage,
			IsLatestMessage: mutation.IsLatestMessage,
			RecalledAt:      mutation.Message.RecalledAt,
			CreatedAt:       mutation.Message.RecalledAt,
		}
		actorEv := friendMessageRecalledSSEPayload{
			Type:            "friend_message_recalled",
			FriendshipID:    mutation.Message.FriendshipID,
			MessageID:       mutation.Message.ID,
			Message:         mutation.Message,
			IsLatestMessage: mutation.IsLatestMessage,
			RecalledAt:      mutation.Message.RecalledAt,
			CreatedAt:       mutation.Message.RecalledAt,
		}
		h.friendsHub.Publish(mutation.PeerUserID, "friend_message_recalled", &peerEv)
		h.friendsHub.Publish(user.ID, "friend_message_recalled", &actorEv)
	}
	writeJSON(w, http.StatusOK, mutation.Message)
}

func (h *Handler) toggleFriendMessageReaction(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendReactUser, key: user.ID}, friendReactUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in struct {
		Emoji string `json:"emoji"`
	}
	if !decodeJSON(w, req, &in, 1024) {
		return
	}

	result, peerUserID, peerReactions, err := h.store.ToggleFriendMessageReaction(
		req.Context(),
		user,
		req.PathValue("id"),
		req.PathValue("messageId"),
		in.Emoji,
	)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}

	if h.friendsHub != nil {
		nowStr := store.FormatTime(h.currentTime().UTC())
		peerEv := friendReactionSSEPayload{
			Type:         "friend_reaction",
			FriendshipID: result.FriendshipID,
			MessageID:    result.MessageID,
			Reactions:    peerReactions,
			CreatedAt:    nowStr,
		}
		actorEv := friendReactionSSEPayload{
			Type:         "friend_reaction",
			FriendshipID: result.FriendshipID,
			MessageID:    result.MessageID,
			Reactions:    result.Reactions,
			CreatedAt:    nowStr,
		}
		h.friendsHub.Publish(peerUserID, "friend_reaction", &peerEv)
		h.friendsHub.Publish(user.ID, "friend_reaction", &actorEv)
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) sendFriendTyping(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendTypingUser, key: user.ID}, friendTypingUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in struct {
		IsTyping bool `json:"is_typing"`
	}
	if !decodeJSON(w, req, &in, 1024) {
		return
	}

	friendshipID := strings.TrimSpace(req.PathValue("id"))
	peerUserID, err := h.store.LookupAcceptedFriendshipPeer(req.Context(), user, friendshipID)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}

	if h.friendsHub != nil {
		if publish, now := h.shouldPublishTyping(user.ID, friendshipID, in.IsTyping); publish {
			expiresMS := 0
			if in.IsTyping {
				expiresMS = friendTypingExpiresInMS
			}
			typingEv := friendTypingSSEPayload{
				Type:         "friend_typing",
				FriendshipID: friendshipID,
				IsTyping:     in.IsTyping,
				ExpiresInMS:  expiresMS,
				CreatedAt:    store.FormatTime(now.UTC()),
			}
			h.friendsHub.PublishEphemeral(peerUserID, "friend_typing", &typingEv)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
