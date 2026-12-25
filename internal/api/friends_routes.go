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
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	userID := user.ID
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeSSEConnectUser, key: userID}, sseConnectUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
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

	sub, replayedEvents, needsResync, resyncFrame, lastReplayedSeq, subErr := h.friendsHub.SubscribeStream(
		userID,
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
	defer sub.Unsubscribe()
	snapExt, snapAuthSeq := h.store.AuthCacheGen()
	currentUser, authErr := h.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
	if authErr != nil {
		h.writeStoreError(w, authErr)
		return
	}
	if currentUser.ID != userID || currentUser.Status != store.UserStatusActive || currentUser.Role != store.RoleStudent {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	var tokenExpiresAtNano int64
	if cachedUser, expNano, cachedOK := h.store.AuthenticateTokenDigestCachedWithExpiry(tokenDigest); cachedOK && cachedUser.ID == userID {
		tokenExpiresAtNano = expNano
	}
	lastAuthVerifiedAt := time.Now()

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
			for _, ev := range replayedEvents {
				if len(ev.wireFrame) > 0 {
					batchBuf.Write(ev.wireFrame)
				}
			}
		}
		writeErr := fw.writeAndFlush(batchBuf.Bytes())
		releaseSSEBatchBuf(batchBuf)
		if writeErr != nil {
			return
		}
	}

	keepalive := h.friendKeepaliveInterval
	if keepalive <= 0 {
		keepalive = defaultSSEKeepaliveInterval
	}
	var wheelSlot uint32
	var wheelTickCh <-chan struct{}
	var timer *time.Timer
	var timerCh <-chan time.Time
	useWheel := false
	if keepalive == defaultSSEKeepaliveInterval && h.sseHeartbeat != nil {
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

	resolveFriendFrame := func(ev *FriendEvent) []byte {
		if ev == nil || (ev.Seq > 0 && ev.Seq <= lastReplayedSeq) {
			return nil
		}
		return ev.wireFrame
	}

	verifyFriendStreamAuth := func(forceAuth bool) bool {
		if h.store == nil {
			return true
		}
		if !forceAuth && h.store.AuthTokensFresh(snapExt, snapAuthSeq) {
			if tokenExpiresAtNano > 0 && time.Now().UnixNano() < tokenExpiresAtNano {
				return true
			}
			if cachedUser, expNano, cachedOK := h.store.AuthenticateTokenDigestCachedWithExpiry(tokenDigest); cachedOK {
				tokenExpiresAtNano = expNano
				return cachedUser.ID == userID &&
					cachedUser.Status == store.UserStatusActive &&
					cachedUser.Role == store.RoleStudent
			}
		}
		nextExt, nextAuthSeq := h.store.AuthCacheGen()
		reauthedUser, reauthErr := h.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
		if reauthErr != nil ||
			reauthedUser.ID != userID ||
			reauthedUser.Status != store.UserStatusActive ||
			reauthedUser.Role != store.RoleStudent {
			return false
		}
		snapExt = nextExt
		snapAuthSeq = nextAuthSeq
		tokenExpiresAtNano = 0
		if cachedUser, expNano, cachedOK := h.store.AuthenticateTokenDigestCachedWithExpiry(tokenDigest); cachedOK && cachedUser.ID == userID {
			tokenExpiresAtNano = expNano
		}
		lastAuthVerifiedAt = time.Now()
		return true
	}

	var drainBatch [maxSSECoalesceFrames]*FriendEvent
	for {
		select {
		case <-req.Context().Done():
			return
		case <-h.friendsHub.Done():
			return
		case <-sub.Ready():
			drainedEvents, stillOpen := sub.Drain(drainBatch[:0], maxSSECoalesceFrames)
			if len(drainedEvents) == 0 {
				if !stillOpen {
					return
				}
				continue
			}
			if !verifyFriendStreamAuth(false) {
				return
			}
			var firstFrame []byte
			var batchBuf *bytes.Buffer
			for _, ev := range drainedEvents {
				frame := resolveFriendFrame(ev)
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
			if !verifyFriendStreamAuth(time.Since(lastAuthVerifiedAt) >= sseAuthMaxSkipInterval) {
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
			if !verifyFriendStreamAuth(time.Since(lastAuthVerifiedAt) >= sseAuthMaxSkipInterval) {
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

func (h *Handler) lookupFriend(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeFriendLookupUser, key: user.ID}, friendLookupUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	result, err := h.store.LookupFriendByCode(req.Context(), *user, queryParam(req.URL.RawQuery, "code"))
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = appendFriendLookupJSONLine(*bufPtr, &result)
	writeJSONBytes(w, http.StatusOK, *bufPtr)
	releaseJSONByteSlice(bufPtr)
}

func (h *Handler) listFriends(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	key := responseCacheKey{
		route:   cachedRouteFriendsList,
		role:    user.Role,
		actorID: user.ID,
	}
	preExt, preAuth, preFriend, preUserVer, cacheable := h.store.FriendsListCacheToken(user.ID)
	preVer := responseCacheVersion{v0: preExt, v1: preAuth, v2: preFriend, v3: preUserVer}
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
	h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
		entries, err := h.store.ListFriendsView(ctx, actor)
		if err != nil {
			return responseCacheVersion{}, false, err
		}
		resp := friendsListResponse{Friends: entries}
		if err := marshalJSONWithNewline(buf, &resp); err != nil {
			return responseCacheVersion{}, false, err
		}
		postExt, postAuth, postFriend, postUserVer, postOK := h.store.FriendsListCacheToken(actor.ID)
		return responseCacheVersion{v0: postExt, v1: postAuth, v2: postFriend, v3: postUserVer}, postOK, nil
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
		h.friendsHub.PublishFriendshipUpdated(mutation.PeerUserID, &peerEv)
		h.friendsHub.PublishFriendshipUpdated(user.ID, &actorEv)
	}
	writeJSON(w, status, &mutation.Entry)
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
		h.friendsHub.PublishFriendshipUpdated(mutation.PeerUserID, &peerEv)
		h.friendsHub.PublishFriendshipUpdated(user.ID, &actorEv)
	}
	writeJSON(w, http.StatusOK, &mutation.Entry)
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
		h.friendsHub.PublishFriendshipUpdatedToUsers([]string{peerUserID, user.ID}, &payload)
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: "removed"})
}

func (h *Handler) listFriendMessages(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var rawLimit, rawAfterID, rawBeforeID string
	var seenLimit, seenAfter, seenBefore bool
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
		case "limit":
			if !seenLimit {
				rawLimit = v
				seenLimit = true
			}
		case "after_id":
			if !seenAfter {
				rawAfterID = v
				seenAfter = true
			}
		case "before_id":
			if !seenBefore {
				rawBeforeID = v
				seenBefore = true
			}
		}
	}

	limit, ok := parseOptionalIntValue(w, rawLimit, "limit", true)
	if !ok {
		return
	}
	limit = store.ClampFriendMessagesLimit(limit)

	afterID := strings.TrimSpace(rawAfterID)
	beforeID := strings.TrimSpace(rawBeforeID)
	friendshipID := strings.TrimSpace(req.PathValue("id"))

	if (afterID == "" || beforeID == "") && len(afterID) <= maxCaseCursorIDLen && len(beforeID) <= maxCaseCursorIDLen {
		_, preExt, preAuth, preFriend, preMsgVer, cacheable, err := h.store.FriendMessagesAuthAndCacheToken(req.Context(), *user, friendshipID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		key := responseCacheKey{
			route:         cachedRouteFriendMessages,
			role:          user.Role,
			actorID:       user.ID,
			scopeID:       friendshipID,
			primaryFilter: beforeID,
			afterID:       afterID,
			limit:         limit,
		}
		preVer := responseCacheVersion{v0: preExt, v1: preAuth, v2: preFriend, v3: preMsgVer}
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
		query := store.FriendMessagesQuery{
			Limit:    limit,
			AfterID:  afterID,
			BeforeID: beforeID,
		}
		h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
			result, err := h.store.ListFriendMessagesPageView(ctx, actor, friendshipID, query)
			if err != nil {
				return responseCacheVersion{}, false, err
			}
			if err := marshalJSONWithNewline(buf, &result); err != nil {
				return responseCacheVersion{}, false, err
			}
			postExt, postAuth, postFriend, postMsgVer, postOK := h.store.FriendMessagesCacheToken(friendshipID)
			return responseCacheVersion{v0: postExt, v1: postAuth, v2: postFriend, v3: postMsgVer}, postOK, nil
		})
		return
	}

	result, err := h.store.ListFriendMessagesPageView(req.Context(), *user, friendshipID, store.FriendMessagesQuery{
		Limit:    limit,
		AfterID:  afterID,
		BeforeID: beforeID,
	})
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	h.writeFriendMessagesResultWithETag(w, req, &result)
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
	spamScopeKey := rateKey{scope: rateScopeFriendMessageDuplicate, key: user.ID, subKey: friendshipID}
	now := h.currentTime()
	dupLease, _, isDuplicate, dupRetryAfter := h.reserveChatDuplicateKeyAt(now, spamScopeKey, in.Body, "", "", friendMessageDuplicateWindow)
	if isDuplicate {
		writeRateLimitedWithReason(w, dupRetryAfter, "duplicate message")
		return
	}
	dupReserved := dupLease.inFlightToken != 0
	dupCommitted := false
	defer func() {
		if dupReserved && !dupCommitted {
			h.releaseChatDuplicateKeyAt(h.currentTime(), dupLease)
		}
	}()
	friendMsgSpecs := [2]rateWindowSpec{
		{scope: rateScopeFriendMessageBurstUser, limit: friendMessageUserBurstLimit, window: friendMessageUserBurstWindow},
		{scope: rateScopeFriendMessageUser, limit: friendMessageUserAttemptsPerMinute, window: time.Minute},
	}
	if allowed, retryAfter, rejectedIdx := h.socialRateShards.allowWindowsAtomicAt(now, user.ID, friendMsgSpecs[:]); !allowed {
		if rejectedIdx == 0 {
			writeRateLimitedWithReason(w, retryAfter, "sending too fast")
		} else {
			writeRateLimited(w, retryAfter)
		}
		return
	}

	mutation, err := h.store.SendFriendMessageWithMeta(req.Context(), user, friendshipID, in.Body, in.ReplyToMessageID)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}

	if dupReserved {
		h.commitChatDuplicateKeyAt(h.currentTime(), dupLease, "", "", friendMessageDuplicateWindow)
		dupCommitted = true
	}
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
		h.friendsHub.PublishFriendMessage(mutation.PeerUserID, &peerEv)
		h.friendsHub.PublishFriendMessage(user.ID, &actorEv)
	}
	h.dispatchFriendMessagePush(req.Context(), mutation)
	bufPtr := borrowJSONByteSlice()
	*bufPtr = append(appendFriendMessageJSON(*bufPtr, &mutation.Message), '\n')
	writeJSONBytes(w, http.StatusCreated, *bufPtr)
	releaseJSONByteSlice(bufPtr)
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
		h.friendsHub.PublishFriendMessageRecalled(mutation.PeerUserID, &peerEv)
		h.friendsHub.PublishFriendMessageRecalled(user.ID, &actorEv)
	}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = append(appendFriendMessageJSON(*bufPtr, &mutation.Message), '\n')
	writeJSONBytes(w, http.StatusOK, *bufPtr)
	releaseJSONByteSlice(bufPtr)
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
		h.friendsHub.PublishFriendReaction(peerUserID, &peerEv)
		h.friendsHub.PublishFriendReaction(user.ID, &actorEv)
	}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = append(appendFriendReactionResultJSON(*bufPtr, &result), '\n')
	writeJSONBytes(w, http.StatusOK, *bufPtr)
	releaseJSONByteSlice(bufPtr)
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
			h.friendsHub.PublishFriendTypingEphemeral(peerUserID, &typingEv)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
