package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keben/internal/ai"
	"keben/internal/store"
)

func TestMeAndLoginIncludeNotificationPreferences(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT Prefs", store.SchoolLevelTHPT, 240, 1440, "PREFS01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "prefs_stu",
		Password:   "secret123",
		Name:       "Prefs Student",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	mux := h.Routes()

	prefReq := httptest.NewRequest(http.MethodPatch, "/api/me/preferences", strings.NewReader(`{"quick_report_label":"Help","ai_nickname":"Ban","silent_vibrate":true,"notification_sound_off":true,"discreet_notifications":true}`))
	prefReq.Header.Set("Authorization", "Bearer "+token)
	prefReq.Header.Set("Content-Type", "application/json")
	prefRec := httptest.NewRecorder()
	mux.ServeHTTP(prefRec, prefReq)
	if prefRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/me/preferences status = %d body=%s", prefRec.Code, prefRec.Body.String())
	}

	meReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+token)
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/me status = %d body=%s", meRec.Code, meRec.Body.String())
	}
	var meUser store.User
	if err := json.Unmarshal(meRec.Body.Bytes(), &meUser); err != nil {
		t.Fatalf("decode /api/me error = %v body=%s", err, meRec.Body.String())
	}
	if !meUser.Prefs.NotificationSoundOff || !meUser.Prefs.DiscreetNotifications || !meUser.Prefs.SilentVibrate {
		t.Fatalf("/api/me prefs = %+v, want all notification booleans true", meUser.Prefs)
	}

	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"prefs_stu","password":"secret123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	mux.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/login status = %d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var loginRes authResponse
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginRes); err != nil {
		t.Fatalf("decode /api/auth/login error = %v body=%s", err, loginRec.Body.String())
	}
	if !loginRes.User.Prefs.NotificationSoundOff || !loginRes.User.Prefs.DiscreetNotifications || !loginRes.User.Prefs.SilentVibrate {
		t.Fatalf("/api/auth/login prefs = %+v, want all notification booleans true", loginRes.User.Prefs)
	}

	for _, prefs := range []store.UserPreferences{
		{NotificationSoundOff: true},
		{DiscreetNotifications: true},
		{SilentVibrate: true, DiscreetNotifications: true},
		{QuickReportLabel: "SOS", NotificationSoundOff: true, DiscreetNotifications: true},
	} {
		payload := authResponse{
			User:  store.User{ID: "u1", Role: store.RoleStudent, Status: store.UserStatusActive, Prefs: prefs},
			Token: "tok",
		}
		var fastBuf bytes.Buffer
		if err := marshalJSONWithNewline(&fastBuf, payload); err != nil {
			t.Fatal(err)
		}
		var stdBuf bytes.Buffer
		if err := jsonv2.MarshalWrite(&stdBuf, payload, jsonWriteOptsV1); err != nil {
			t.Fatal(err)
		}
		_ = stdBuf.WriteByte('\n')
		if !bytes.Equal(fastBuf.Bytes(), stdBuf.Bytes()) {
			t.Fatalf("fast JSON mismatch for %+v:\nfast: %s\nstd:  %s", prefs, fastBuf.String(), stdBuf.String())
		}
	}
}

func TestFriendSSEReplayInvalidatedOnRecallAndUnfriend(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT SSEPurge", store.SchoolLevelTHPT, 240, 1440, "SSEP01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "sse_purge_alice",
		Password:   "secret123",
		Name:       "Alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, bobToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "sse_purge_bob",
		Password:   "secret123",
		Name:       "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	mux := h.Routes()

	reqEntry, err := st.SendFriendRequestWithMeta(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequestWithMeta(ctx, bob, reqEntry.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	friendshipID := reqEntry.Entry.FriendshipID

	liveCh, _, _, _, _, unsubLive, err := h.friendsHub.SubscribeSessionFrom(bob.ID, "tok_live_bob", "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubLive()

	sendMsg := func(body string) store.FriendMessage {
		req := httptest.NewRequest(http.MethodPost, "/api/friends/"+friendshipID+"/messages", strings.NewReader(`{"body":`+jsonQuote(body)+`}`))
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("send message status = %d body=%s", rec.Code, rec.Body.String())
		}
		var msg store.FriendMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &msg); err != nil {
			t.Fatal(err)
		}
		return msg
	}

	_ = sendMsg("before-secret")
	ev1 := <-liveCh
	secretMsg := sendMsg("TOP_SECRET_RECALL_TEXT")
	_ = <-liveCh

	recallReq := httptest.NewRequest(http.MethodDelete, "/api/friends/"+friendshipID+"/messages/"+secretMsg.ID, nil)
	recallReq.Header.Set("Authorization", "Bearer "+aliceToken)
	recallRec := httptest.NewRecorder()
	mux.ServeHTTP(recallRec, recallReq)
	if recallRec.Code != http.StatusOK {
		t.Fatalf("recall status = %d body=%s", recallRec.Code, recallRec.Body.String())
	}

	liveRecallEv := <-liveCh
	if liveRecallEv.Type != "friend_message_recalled" {
		t.Fatalf("live event type = %q, want friend_message_recalled", liveRecallEv.Type)
	}

	_, replay, needsResync, resyncFrame, _, unsubReconnect, err := h.friendsHub.SubscribeSessionFrom(bob.ID, "tok_reconn_1", ev1.ID)
	if err != nil {
		t.Fatal(err)
	}
	unsubReconnect()
	if !needsResync || len(replay) != 0 {
		t.Fatalf("reconnect after recall: needsResync=%v replay=%d, want true and 0", needsResync, len(replay))
	}
	if strings.Contains(string(resyncFrame), "TOP_SECRET_RECALL_TEXT") {
		t.Fatalf("resync frame leaked recalled plaintext: %s", string(resyncFrame))
	}

	_ = sendMsg("TOP_SECRET_UNFRIEND_TEXT")
	evBeforeUnfriend := liveRecallEv.ID
	_ = <-liveCh

	delReq := httptest.NewRequest(http.MethodDelete, "/api/friends/"+friendshipID, nil)
	delReq.Header.Set("Authorization", "Bearer "+bobToken)
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete friendship status = %d body=%s", delRec.Code, delRec.Body.String())
	}

	liveRemovedEv := <-liveCh
	if liveRemovedEv.Type != "friendship_updated" {
		t.Fatalf("live event type after unfriend = %q, want friendship_updated", liveRemovedEv.Type)
	}

	_, replay2, needsResync2, resyncFrame2, _, unsubReconnect2, err := h.friendsHub.SubscribeSessionFrom(bob.ID, "tok_reconn_2", evBeforeUnfriend)
	if err != nil {
		t.Fatal(err)
	}
	unsubReconnect2()
	if !needsResync2 || len(replay2) != 0 {
		t.Fatalf("reconnect after unfriend: needsResync=%v replay=%d, want true and 0", needsResync2, len(replay2))
	}
	if strings.Contains(string(resyncFrame2), "TOP_SECRET_UNFRIEND_TEXT") {
		t.Fatalf("resync frame leaked unfriended plaintext: %s", string(resyncFrame2))
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestCaseReopenImminentDangerRateLimited(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_reopen_rl", "THPT Reopen RL")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_reopen_rl", "stu.reopen.rl", store.RoleStudent, "sch_reopen_rl", "HS-RL1")

	createdRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, `{"category":"cyberbullying","description":"test"}`, http.StatusCreated)
	var created store.Case
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < caseReopenRedUserAttemptsPerMinute; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+created.ID+"/reopen", strings.NewReader(`{"imminent_danger":true}`))
		req.Header.Set("Authorization", "Bearer "+stuToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("attempt %d unexpectedly rate limited", i+1)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/cases/"+created.ID+"/reopen", strings.NewReader(`{"imminent_danger":true}`))
	req.Header.Set("Authorization", "Bearer "+stuToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt %d status = %d, want 429", caseReopenRedUserAttemptsPerMinute+1, rec.Code)
	}
}

func TestMeDoesNotPoisonResponseCacheAcrossAuthChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT MeRace", store.SchoolLevelTHPT, 240, 1440, "MERACE1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, token, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "me_race_stu",
		Password:   "secret123",
		Name:       "Me Race",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	mux := h.Routes()

	staleUser := stu
	staleUser.Prefs.AINickname = "StaleName"

	if _, err := st.UpdatePreferences(ctx, stu.ID, store.UserPreferences{AINickname: "FreshName"}); err != nil {
		t.Fatal(err)
	}

	staleRec := httptest.NewRecorder()
	rw := &recoveryResponseWriter{
		w:             staleRec,
		hasAuthedUser: true,
		authedUser:    staleUser,
	}
	staleReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	h.me(rw, staleReq)
	if staleRec.Code != http.StatusOK {
		t.Fatalf("direct h.me status = %d", staleRec.Code)
	}

	freshReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	freshReq.Header.Set("Authorization", "Bearer "+token)
	freshRec := httptest.NewRecorder()
	mux.ServeHTTP(freshRec, freshReq)
	if freshRec.Code != http.StatusOK {
		t.Fatalf("GET /api/me status = %d body=%s", freshRec.Code, freshRec.Body.String())
	}
	var got store.User
	if err := json.Unmarshal(freshRec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Prefs.AINickname != "FreshName" {
		t.Fatalf("GET /api/me returned stale ai_nickname = %q, want FreshName", got.Prefs.AINickname)
	}
}

func TestPushAndWebhookSSRFBlockNonGlobalRanges(t *testing.T) {
	t.Parallel()
	blocked := []string{
		"100.64.0.1",
		"0.1.2.3",
		"64:ff9b::169.254.169.254",
		"64:ff9b:1::1",
		"198.18.0.1",
		"240.0.0.1",
		"192.0.0.1",
		"192.0.2.1",
		"198.51.100.1",
		"203.0.113.1",
		"100::1",
		"2001:db8::1",
		"::ffff:0:169.254.169.254",
		"::169.254.169.254",
	}
	for _, raw := range blocked {
		addr := netip.MustParseAddr(raw)
		if !isBlockedPushAddr(addr, false) {
			t.Errorf("isBlockedPushAddr(%s, false) = false, want true", raw)
		}
		if !isBlockedWebhookAddr(addr) {
			t.Errorf("isBlockedWebhookAddr(%s) = false, want true", raw)
		}
		endpoint := "https://" + raw + "/push"
		if strings.Contains(raw, ":") {
			endpoint = "https://[" + raw + "]/push"
		}
		if _, err := validatePushEndpoint(endpoint, false); err == nil {
			t.Errorf("validatePushEndpoint(%q, false) succeeded, want error", endpoint)
		}
	}

	for _, pub := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		addr := netip.MustParseAddr(pub)
		if isBlockedPushAddr(addr, false) {
			t.Errorf("isBlockedPushAddr(%s, false) = true, want false", pub)
		}
		if isBlockedWebhookAddr(addr) {
			t.Errorf("isBlockedWebhookAddr(%s) = true, want false", pub)
		}
	}

	if !isBlockedPushAddr(netip.MustParseAddr("127.0.0.1"), false) || !isBlockedPushAddr(netip.MustParseAddr("::1"), false) {
		t.Fatal("expected loopback to be blocked for push when allowLoopback=false")
	}
	if isBlockedPushAddr(netip.MustParseAddr("127.0.0.1"), true) || isBlockedPushAddr(netip.MustParseAddr("::1"), true) {
		t.Fatal("expected loopback to be allowed for push when allowLoopback=true")
	}
	if isBlockedWebhookAddr(netip.MustParseAddr("127.0.0.1")) || isBlockedWebhookAddr(netip.MustParseAddr("::1")) {
		t.Fatal("expected loopback to remain allowed for operator webhooks")
	}
}

func TestFriendHubSubscribeDisconnectTokenShardNoLeak(t *testing.T) {
	t.Parallel()
	hub := NewFriendHub()
	defer hub.Close()

	const userID = "usr_race_leak"
	const tokenHash = "tok_race_leak"

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 400; i++ {
			_, _, _, _, _, unsub, err := hub.SubscribeSessionFrom(userID, tokenHash, "")
			if err == nil {
				unsub()
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 400; i++ {
			hub.DisconnectUser(userID)
		}
	}()
	wg.Wait()

	hub.DisconnectUser(userID)
	hub.DisconnectToken(tokenHash)

	if got := hub.activeCount.Load(); got != 0 {
		t.Fatalf("activeCount = %d, want 0", got)
	}
	for i := range hub.tokenShards {
		hub.tokenShards[i].mu.RLock()
		n := len(hub.tokenShards[i].slots)
		hub.tokenShards[i].mu.RUnlock()
		if n != 0 {
			t.Fatalf("tokenShards[%d] leaked %d slots", i, n)
		}
	}
	for i := range hub.userShards {
		hub.userShards[i].mu.RLock()
		n := len(hub.userShards[i].slots)
		hub.userShards[i].mu.RUnlock()
		if n != 0 {
			t.Fatalf("userShards[%d] leaked %d slots", i, n)
		}
	}
}

func TestResponseCacheReplacesStaleFriendMessagesAfterReset(t *testing.T) {
	t.Parallel()
	cache := newHTTPResponseCache()
	key := responseCacheKey{
		route:   cachedRouteFriendMessages,
		role:    store.RoleStudent,
		actorID: "stu_1",
		scopeID: "fr_1",
		limit:   50,
	}
	shardIdx := responseCacheShardIndex(key)

	staleVer := responseCacheVersion{v0: 1, v1: 1, v2: 5, v3: 42}
	cache.put(shardIdx, key, &cachedHTTPResponse{
		version:    staleVer,
		rawJSON:    []byte(`{"old":true}`),
		totalBytes: 256,
	})

	freshVer := responseCacheVersion{v0: 1, v1: 1, v2: 6, v3: 1}
	cache.put(shardIdx, key, &cachedHTTPResponse{
		version:    freshVer,
		rawJSON:    []byte(`{"fresh":true}`),
		totalBytes: 256,
	})

	got, ok := cache.get(shardIdx, key, freshVer, 0)
	if !ok || string(got.rawJSON) != `{"fresh":true}` {
		t.Fatalf("cache.get(freshVer) = (%v, %v), want fresh entry", ok, got)
	}

	olderSameGen := responseCacheVersion{v0: 1, v1: 1, v2: 6, v3: 0}
	cache.put(shardIdx, key, &cachedHTTPResponse{
		version:    olderSameGen,
		rawJSON:    []byte(`{"older":true}`),
		totalBytes: 256,
	})
	gotAfterOlder, ok := cache.get(shardIdx, key, freshVer, 0)
	if !ok || string(gotAfterOlder.rawJSON) != `{"fresh":true}` {
		t.Fatalf("older same-gen put overwrote fresh entry: ok=%v", ok)
	}
}

func TestStreamCaseEventsVerifyAccessErrorAndScopeMismatch(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_ev_err", "THPT EvErr")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_ev_err", "coun.ev.err", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_ev_err")

	errReq := httptest.NewRequest(http.MethodGet, "/api/counselor/events", nil)
	errReq.Header.Set("Authorization", "Bearer "+counToken)
	errReq = errReq.WithContext(context.WithValue(errReq.Context(), userContextKey, coun))
	errRec := httptest.NewRecorder()
	env.caseHandler.streamCaseEvents(
		errRec,
		errReq,
		env.handler,
		env.caseHandler.hub,
		store.RoleCounselor,
		[]string{"sch_ev_err"},
		func(store.User) (bool, error) {
			return false, errors.New("transient sqlite busy")
		},
		"counselor school assignments changed",
	)
	if errRec.Code != http.StatusInternalServerError || errRec.Body.Len() == 0 {
		t.Fatalf("verifyAccess error response = %d body=%q, want 500 with error body", errRec.Code, errRec.Body.String())
	}

	mismatchReq := httptest.NewRequest(http.MethodGet, "/api/counselor/events", nil)
	mismatchReq.Header.Set("Authorization", "Bearer "+counToken)
	mismatchReq = mismatchReq.WithContext(context.WithValue(mismatchReq.Context(), userContextKey, coun))
	mismatchRec := httptest.NewRecorder()
	env.caseHandler.streamCaseEvents(
		mismatchRec,
		mismatchReq,
		env.handler,
		env.caseHandler.hub,
		store.RoleCounselor,
		[]string{"sch_ev_err"},
		func(store.User) (bool, error) {
			return false, nil
		},
		"counselor school assignments changed",
	)
	if mismatchRec.Code != http.StatusForbidden || !strings.Contains(mismatchRec.Body.String(), "counselor school assignments changed") {
		t.Fatalf("scope mismatch response = %d body=%q, want 403 with scope mismatch message", mismatchRec.Code, mismatchRec.Body.String())
	}

	beforeCaseSeq := env.caseHandler.hub.nextEventID.Load()
	noTokenCaseReq := httptest.NewRequest(http.MethodGet, "/api/counselor/events?last_event_id=bad", nil)
	noTokenCaseReq = noTokenCaseReq.WithContext(context.WithValue(noTokenCaseReq.Context(), userContextKey, coun))
	noTokenCaseRec := httptest.NewRecorder()
	env.caseHandler.streamCaseEvents(
		noTokenCaseRec,
		noTokenCaseReq,
		env.handler,
		env.caseHandler.hub,
		store.RoleCounselor,
		[]string{"sch_ev_err"},
		nil,
		"",
	)
	if noTokenCaseRec.Code != http.StatusUnauthorized || env.caseHandler.hub.nextEventID.Load() != beforeCaseSeq {
		t.Fatalf("missing token case SSE: status=%d seq=%d want 401 and %d", noTokenCaseRec.Code, env.caseHandler.hub.nextEventID.Load(), beforeCaseSeq)
	}

	beforeFriendSeq := env.handler.friendsHub.nextEventSeq.Load()
	noTokenFriendReq := httptest.NewRequest(http.MethodGet, "/api/friends/events?last_event_id=bad", nil)
	noTokenFriendReq = noTokenFriendReq.WithContext(context.WithValue(noTokenFriendReq.Context(), userContextKey, coun))
	noTokenFriendRec := httptest.NewRecorder()
	env.handler.streamFriendEvents(noTokenFriendRec, noTokenFriendReq)
	if noTokenFriendRec.Code != http.StatusUnauthorized || env.handler.friendsHub.nextEventSeq.Load() != beforeFriendSeq {
		t.Fatalf("missing token friend SSE: status=%d seq=%d want 401 and %d", noTokenFriendRec.Code, env.handler.friendsHub.nextEventSeq.Load(), beforeFriendSeq)
	}
}

func TestStreamCaseEventsSkipsRedundantCounselorVerifyAccessOnKeepalive(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	env.caseHandler.keepaliveInterval = 20 * time.Millisecond
	seedRouteTestSchool(t, env.store, "sch_ev_keep", "THPT EvKeep")
	seedRouteTestSchool(t, env.store, "sch_ev_keep_2", "THPT EvKeep 2")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_ev_keep", "coun.ev.keep", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_ev_keep")

	var verifyCalls atomic.Int32
	var allowAccess atomic.Bool
	allowAccess.Store(true)
	streamClosed := make(chan struct{})
	server := httptest.NewServer(env.handler.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := context.WithValue(req.Context(), userContextKey, coun)
		env.caseHandler.streamCaseEvents(
			w,
			req.WithContext(ctx),
			env.handler,
			env.caseHandler.hub,
			store.RoleCounselor,
			[]string{"sch_ev_keep"},
			func(store.User) (bool, error) {
				verifyCalls.Add(1)
				return allowAccess.Load(), nil
			},
			"counselor school assignments changed",
		)
		close(streamClosed)
	})))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/counselor/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+counToken)
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	scanner := bufio.NewScanner(resp.Body)
	pings := 0
	for scanner.Scan() {
		if scanner.Text() == ": ping" {
			pings++
			if pings == 3 {
				break
			}
		}
	}
	if pings != 3 {
		t.Fatalf("expected 3 keepalive pings, got %d (err=%v)", pings, scanner.Err())
	}
	if got := verifyCalls.Load(); got != 1 {
		t.Fatalf("verifyAccess calls across 3 unchanged keepalives = %d, want 1", got)
	}

	allowAccess.Store(false)
	if _, _, err := env.store.AssignCounselorSchools(context.Background(), coun.ID, []string{"sch_ev_keep_2"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-streamClosed:
	case <-ctx.Done():
		t.Fatal("timed out waiting for counselor SSE stream to close after assignment change")
	}
	if got := verifyCalls.Load(); got < 2 {
		t.Fatalf("verifyAccess calls after assignment change = %d, want >= 2", got)
	}
}

func TestJSONEncodersParityWithJSONv2(t *testing.T) {
	t.Parallel()
	negZero := math.Copysign(0, -1)
	payloads := []struct {
		name string
		val  any
	}{
		{
			name: "friendsListResponse_populated",
			val: friendsListResponse{Friends: []store.FriendEntry{
				{
					FriendshipID:        "fr_1",
					FriendCode:          "FR-1234",
					DisplayName:         "An <script>&\"test\"\u2028\u2029",
					Status:              store.FriendshipStatusAccepted,
					Direction:           "outgoing",
					LastMessageBody:     "Hello\nWorld\t!",
					LastMessageAt:       "2026-01-01T00:00:00.000000Z",
					LastMessageRecalled: true,
					CreatedAt:           "2026-01-01T00:00:00.000000Z",
					UpdatedAt:           "2026-01-01T00:00:00.000000Z",
				},
			}},
		},
		{name: "friendsListResponse_nil", val: &friendsListResponse{}},
		{
			name: "user_all_fields",
			val: &store.User{
				ID:          "usr_1",
				Username:    "student_1",
				Name:        "Minh <3 & Co",
				Role:        store.RoleStudent,
				SchoolID:    "sch_1",
				SchoolName:  "THPT A",
				AnonCode:    "KB-12345678",
				FriendCode:  "FR-87654321",
				Prefs:       store.UserPreferences{QuickReportLabel: "Nhanh", AINickname: "Mây", SilentVibrate: true, NotificationSoundOff: true, DiscreetNotifications: true},
				HasPasscode: true,
				Status:      store.UserStatusActive,
				CreatedAt:   "2026-01-01T00:00:00.000000Z",
			},
		},
		{
			name: "user_minimal",
			val:  store.User{ID: "usr_2", Role: store.RoleAdmin, Status: store.UserStatusActive},
		},
		{
			name: "checkinsListResponse",
			val: checkinsListResponse{Checkins: []store.MoodCheckin{
				{ID: "chk_1", UserID: "u1", SchoolID: "s1", MoodLevel: 4, ContextTag: "ở lớp", Note: "ổn <ok>", CreatedAt: "2026-01-01T00:00:00.000000Z"},
				{ID: "chk_2", UserID: "u1", MoodLevel: 2, CreatedAt: "2026-01-02T00:00:00.000000Z"},
			}},
		},
		{name: "checkinsListResponse_nil", val: &checkinsListResponse{}},
		{
			name: "assessmentsListResponse",
			val: assessmentsListResponse{Assessments: []store.WHO5Assessment{
				{ID: "who_1", UserID: "u1", Q1: 3, Q2: 4, Q3: 2, Q4: 5, Q5: 1, TotalScore: 15, CreatedAt: "2026-01-01T00:00:00.000000Z"},
			}},
		},
		{name: "assessmentsListResponse_nil", val: &assessmentsListResponse{}},
		{
			name: "moodCheckinResult",
			val: store.MoodCheckinResult{
				Checkin:        store.MoodCheckin{ID: "chk_3", UserID: "u1", MoodLevel: 1, Note: "mệt", CreatedAt: "2026-01-01T00:00:00.000000Z"},
				SuggestSupport: true,
			},
		},
		{
			name: "who5Result",
			val: &store.WHO5Result{
				Assessment:       store.WHO5Assessment{ID: "who_2", UserID: "u1", Q1: 1, Q2: 1, Q3: 1, Q4: 1, Q5: 1, TotalScore: 5, CreatedAt: "2026-01-01T00:00:00.000000Z"},
				SuggestCounselor: true,
				GuidanceNote:     "Hãy chia sẻ với cố vấn <tư vấn>.",
			},
		},
		{
			name: "schoolHeatmap",
			val: &store.SchoolHeatmap{
				SchoolID:          "sch_1",
				Days:              30,
				MinReporters:      5,
				SufficientSample:  true,
				DistinctReporters: 12,
				TotalCases:        20,
				ByLocation:        []store.HeatmapBucket{{Key: "Cổng trường", Count: 5}},
				ByTimeBucket:      []store.HeatmapBucket{},
				ByCategory:        nil,
			},
		},
		{
			name: "schoolMoodSummary_normal",
			val: &store.SchoolMoodSummary{
				SchoolID:         "sch_1",
				Days:             14,
				MinStudents:      10,
				SufficientSample: true,
				UniqueStudents:   15,
				Daily: []store.DailyMoodStat{
					{Date: "2026-01-01", AvgMood: 3.75, CheckinCount: 12},
					{Date: "2026-01-02", AvgMood: 0, CheckinCount: 0},
					{Date: "2026-01-03", AvgMood: 4.333333333333333, CheckinCount: 9},
				},
			},
		},
		{
			name: "schoolMoodSummary_edge_floats",
			val: store.SchoolMoodSummary{
				SchoolID:         "sch_2",
				Days:             7,
				MinStudents:      10,
				SufficientSample: false,
				UniqueStudents:   0,
				Daily: []store.DailyMoodStat{
					{Date: "2026-01-01", AvgMood: negZero, CheckinCount: 1},
					{Date: "2026-01-02", AvgMood: 1e-8, CheckinCount: 1},
				},
			},
		},
		{
			name: "schools_slice",
			val: []store.School{
				{ID: "sch_1", Name: "THPT 1 & 2", Level: store.SchoolLevelTHPT, SLAOrangeMins: 240, SLAYellowMins: 1440, CreatedAt: "2026-01-01T00:00:00.000000Z"},
			},
		},
		{
			name: "adminManagedUsers_slice",
			val: []store.AdminManagedUser{
				{ID: "u1", Username: "c1", Name: "C1", Role: store.RoleCounselor, SchoolIDs: []string{"s1", "s2"}, Status: store.UserStatusActive, CreatedAt: "2026-01-01T00:00:00.000000Z"},
				{ID: "u2", Username: "s1", Role: store.RoleStudent, SchoolID: "s1", SchoolIDs: []string{}, Status: store.UserStatusDisabled},
				{ID: "u3", Username: "a1", Role: store.RoleAdmin, SchoolIDs: nil, Status: store.UserStatusActive},
			},
		},
		{
			name: "inviteCodes_slice",
			val: []store.InviteCode{
				{Code: "INV-01", SchoolID: "sch_1", MaxUses: 50, UsedCount: 12, ExpiresAt: "2027-01-01T00:00:00.000000Z", CreatedAt: "2026-01-01T00:00:00.000000Z"},
			},
		},
	}

	for _, tc := range payloads {
		var fastBuf bytes.Buffer
		if err := marshalJSONWithNewline(&fastBuf, tc.val); err != nil {
			t.Fatalf("%s: fast marshal err = %v", tc.name, err)
		}
		var stdBuf bytes.Buffer
		if err := jsonv2.MarshalWrite(&stdBuf, tc.val, jsonWriteOptsV1); err != nil {
			t.Fatalf("%s: std marshal err = %v", tc.name, err)
		}
		_ = stdBuf.WriteByte('\n')
		if !bytes.Equal(fastBuf.Bytes(), stdBuf.Bytes()) {
			t.Fatalf("%s mismatch:\nfast=%s\nstd =%s", tc.name, fastBuf.String(), stdBuf.String())
		}
	}
}

func TestStaffCaseDetailResponseCachePreservesViewCaseAudit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_scache", "THPT StaffCache")
	stu, _ := seedRouteTestUserAndToken(t, env.store, "stu_scache", "stu.scache", store.RoleStudent, "sch_scache", "KB-SCACHE1")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_scache", "coun.scache", store.RoleCounselor, "", "")
	staff, staffToken := seedRouteTestUserAndToken(t, env.store, "staff_scache", "staff.scache", store.RoleSchoolStaff, "sch_scache", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_scache")

	created, err := env.store.CreateCase(ctx, stu, store.CreateCaseInput{
		Category:       store.CategoryPhysicalAssault,
		ImminentDanger: true,
		Description:    "Sự việc khẩn cần theo dõi",
	})
	if err != nil {
		t.Fatal(err)
	}
	escalatedTrue := true
	if _, err := env.store.UpdateCounselorCase(ctx, coun, created.ID, store.CounselorCasePatch{
		EscalatedToSchool: &escalatedTrue,
	}); err != nil {
		t.Fatal(err)
	}

	var etag string
	for i := range 3 {
		req := httptest.NewRequest(http.MethodGet, "/api/counselor/cases/"+created.ID, nil)
		req.Header.Set("Authorization", "Bearer "+counToken)
		if i == 1 {
			req.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		wantCode := http.StatusOK
		if i == 1 {
			wantCode = http.StatusNotModified
		}
		if rec.Code != wantCode {
			t.Fatalf("counselor GET #%d status = %d, want %d body=%s", i, rec.Code, wantCode, rec.Body.String())
		}
		if i == 0 {
			etag = rec.Header().Get("Etag")
			if etag == "" {
				t.Fatal("expected ETag on counselor case detail")
			}
		}
	}

	var counAuditCount int
	if err := env.store.DB().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM audit_logs WHERE actor_id = ? AND action = 'view_case' AND target_id = ?`,
		coun.ID,
		created.ID,
	).Scan(&counAuditCount); err != nil {
		t.Fatal(err)
	}
	if counAuditCount != 3 {
		t.Fatalf("counselor view_case audit count = %d, want 3", counAuditCount)
	}

	var schoolETag string
	for i := range 2 {
		req := httptest.NewRequest(http.MethodGet, "/api/school/cases/"+created.ID, nil)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		if i == 1 {
			req.Header.Set("If-None-Match", schoolETag)
		}
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		wantCode := http.StatusOK
		if i == 1 {
			wantCode = http.StatusNotModified
		}
		if rec.Code != wantCode {
			t.Fatalf("school GET #%d status = %d, want %d", i, rec.Code, wantCode)
		}
		if i == 0 {
			schoolETag = rec.Header().Get("Etag")
		}
	}

	var staffAuditCount int
	if err := env.store.DB().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM audit_logs WHERE actor_id = ? AND action = 'view_case' AND target_id = ?`,
		staff.ID,
		created.ID,
	).Scan(&staffAuditCount); err != nil {
		t.Fatal(err)
	}
	if staffAuditCount != 2 {
		t.Fatalf("school staff view_case audit count = %d, want 2", staffAuditCount)
	}

	if _, _, err := env.store.AddCaseMessage(ctx, stu, created.ID, "Tin nhắn mới sau khi cache"); err != nil {
		t.Fatal(err)
	}
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/counselor/cases/"+created.ID, nil)
	reqAfter.Header.Set("Authorization", "Bearer "+counToken)
	reqAfter.Header.Set("If-None-Match", etag)
	recAfter := httptest.NewRecorder()
	env.mux.ServeHTTP(recAfter, reqAfter)
	if recAfter.Code != http.StatusOK || !strings.Contains(recAfter.Body.String(), "Tin nhắn mới sau khi cache") {
		t.Fatalf("post-mutation GET = %d body=%s, want 200 with fresh message", recAfter.Code, recAfter.Body.String())
	}
}

func TestCaseHubPublishRawConcurrentOrder(t *testing.T) {
	t.Parallel()
	hub := NewCaseHub()
	ch, unsubscribe := hub.Subscribe([]string{"sch_raw_1", "sch_raw_2"})
	defer unsubscribe()

	const publishers = 4
	const waves = 4
	const perPublisherPerWave = sseChannelBuffer / publishers

	var lastID uint64
	received := 0
	for wave := range waves {
		var wg sync.WaitGroup
		wg.Add(publishers)
		for publisherIndex := range publishers {
			go func() {
				defer wg.Done()
				scope := "sch_raw_1"
				if publisherIndex%2 == 1 {
					scope = "sch_raw_2"
				}
				for seq := range perPublisherPerWave {
					raw := []byte(fmt.Sprintf(`{"type":"case_updated","wave":%d,"pub":%d,"seq":%d}`, wave, publisherIndex, seq))
					hub.PublishRaw(scope, "case_updated", raw)
				}
			}()
		}

		for range publishers * perPublisherPerWave {
			ev, ok := <-ch
			if !ok {
				t.Fatalf("subscriber channel closed unexpectedly after %d events", received)
			}
			if ev.ID <= lastID {
				t.Fatalf("out-of-order PublishRaw event ID: got %d after %d", ev.ID, lastID)
			}
			if !strings.Contains(string(ev.wireFrame), "event: case_updated\n") {
				t.Fatalf("unexpected wire frame: %q", string(ev.wireFrame))
			}
			lastID = ev.ID
			received++
		}
		wg.Wait()
	}
}

func TestWebPushEmptySubscriptionsSkipWorkerStartup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_zpush", "THPT ZeroPush")
	stu, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_zpush", "stu.zpush", store.RoleStudent, "sch_zpush", "KB-ZPUSH01")
	coun, _ := seedRouteTestUserAndToken(t, env.store, "coun_zpush", "coun.zpush", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_zpush")

	reqCreate := httptest.NewRequest(http.MethodPost, "/api/cases", strings.NewReader(`{"category":"physical_assault","imminent_danger":true,"description":"Khẩn cấp"}`))
	reqCreate.Header.Set("Authorization", "Bearer "+stuToken)
	reqCreate.Header.Set("Content-Type", "application/json")
	recCreate := httptest.NewRecorder()
	env.mux.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create red case status = %d body=%s", recCreate.Code, recCreate.Body.String())
	}
	var created store.Case
	if err := json.Unmarshal(recCreate.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.store.AddCaseMessage(ctx, stu, created.ID, "em đang cần giúp"); err != nil {
		t.Fatal(err)
	}
	env.caseHandler.dispatchCaseMessagePush(ctx, env.handler, created, store.CaseMessage{
		ID:         "m_zpush",
		CaseID:     created.ID,
		SenderRole: store.RoleCounselor,
		CreatedAt:  store.FormatTime(time.Now().UTC()),
	})

	env.handler.webPush.queueMu.Lock()
	started := env.handler.webPush.normalWorkersStarted || env.handler.webPush.priorityWorkersStarted
	env.handler.webPush.queueMu.Unlock()
	if started {
		t.Fatal("expected WebPush workers NOT to start when zero push subscriptions exist")
	}
}

func TestFriendHubSkipsInFlightRingEviction(t *testing.T) {
	t.Parallel()
	hub := NewFriendHub()
	t.Cleanup(hub.Close)

	const targetUserID = "usr_inflight_evict"
	now := time.Now().UTC()
	shard := &hub.replayShards[friendReplayShardIndex(targetUserID)]

	shard.mu.Lock()
	ring := &userFriendEventRing{
		userID:       targetUserID,
		lastActivity: now.Add(-time.Hour),
		nextTicket:   1,
	}
	ring.deliverTicket.Store(1)
	shard.rings[targetUserID] = ring
	shard.touchLRULocked(ring)

	shard.evictLocked(now, "", true)
	if shard.rings[targetUserID] != ring {
		shard.mu.Unlock()
		t.Fatal("evictLocked evicted ring while delivery ticket was in flight")
	}
	shard.mu.Unlock()

	_, _, _, _, _, unsub, err := hub.SubscribeSessionFrom(targetUserID, "tok_inflight", hub.formatEventID(1))
	if err != nil {
		t.Fatal(err)
	}
	unsub()

	shard.mu.Lock()
	if shard.rings[targetUserID] != ring {
		shard.mu.Unlock()
		t.Fatal("SubscribeSessionFrom deleted ring while delivery ticket was in flight")
	}

	ring.deliverTicket.Store(2)
	shard.evictLocked(now, "", true)
	if shard.rings[targetUserID] != nil {
		shard.mu.Unlock()
		t.Fatal("evictLocked failed to evict idle ring after in-flight delivery completed")
	}
	shard.mu.Unlock()
}

func countResponseCacheEntriesByRoute(cache *httpResponseCache, route cachedRoute) int {
	total := 0
	for shardIndex := range cache.shards {
		shard := &cache.shards[shardIndex]
		shard.mu.Lock()
		for entryKey := range shard.entries {
			if entryKey.route == route {
				total++
			}
		}
		shard.mu.Unlock()
	}
	return total
}

func TestResponseCacheClampsLimitsAndTrimsAdminFilters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, invite, err := st.CreateSchool(ctx, "THPT CacheClamp", store.SchoolLevelTHPT, 240, 1440, "CLAMP01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	studentA, tokenA, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "clamp_stu_a",
		Password:   "secret123",
		Name:       "Student A",
	})
	if err != nil {
		t.Fatal(err)
	}
	studentB, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "clamp_stu_b",
		Password:   "secret123",
		Name:       "Student B",
	})
	if err != nil {
		t.Fatal(err)
	}
	friendEntry, _, err := st.SendFriendRequest(ctx, studentA, studentB.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequest(ctx, studentB, friendEntry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateCounselorForSchool(ctx, "clamp_cns", "Counselor", "secret123", school.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, counselorToken, err := st.Login(ctx, counselor.Username, "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, adminToken := seedRouteTestUserAndToken(t, st, "usr_clamp_admin", "clamp_admin", store.RoleAdmin, "", "")

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	doAuthGet := func(path, token string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200 body=%s", path, rec.Code, rec.Body.String())
		}
	}

	for _, path := range []string{
		"/api/checkins",
		"/api/checkins?limit=50",
		"/api/checkins?limit=200",
		"/api/checkins?limit=999999",
		"/api/checkins?limit=1234567",
	} {
		doAuthGet(path, tokenA)
	}
	if count := countResponseCacheEntriesByRoute(h.responseCache, cachedRouteUserCheckins); count != 2 {
		t.Fatalf("cachedRouteUserCheckins cache entries = %d, want 2", count)
	}

	for _, path := range []string{
		"/api/assessments/who5",
		"/api/assessments/who5?limit=50",
		"/api/assessments/who5?limit=200",
		"/api/assessments/who5?limit=999999",
	} {
		doAuthGet(path, tokenA)
	}
	if count := countResponseCacheEntriesByRoute(h.responseCache, cachedRouteUserWHO5); count != 2 {
		t.Fatalf("cachedRouteUserWHO5 cache entries = %d, want 2", count)
	}

	friendMsgBase := "/api/friends/" + friendEntry.FriendshipID + "/messages"
	for _, path := range []string{
		friendMsgBase,
		friendMsgBase + "?limit=100",
		friendMsgBase + "?limit=200",
		friendMsgBase + "?limit=999999",
		friendMsgBase + "?limit=555555",
	} {
		doAuthGet(path, tokenA)
	}
	if count := countResponseCacheEntriesByRoute(h.responseCache, cachedRouteFriendMessages); count != 2 {
		t.Fatalf("cachedRouteFriendMessages cache entries = %d, want 2", count)
	}

	for _, path := range []string{
		"/api/counselor/cases",
		"/api/counselor/cases?limit=200",
		"/api/counselor/cases?limit=500",
		"/api/counselor/cases?limit=999999",
		"/api/counselor/cases?limit=888888",
	} {
		doAuthGet(path, counselorToken)
	}
	if count := countResponseCacheEntriesByRoute(h.responseCache, cachedRouteCounselorCases); count != 2 {
		t.Fatalf("cachedRouteCounselorCases cache entries = %d, want 2", count)
	}

	doAuthGet("/api/admin/invites?school_id="+school.ID, adminToken)
	doAuthGet("/api/admin/invites?school_id=%20"+school.ID+"%20", adminToken)
	if count := countResponseCacheEntriesByRoute(h.responseCache, cachedRouteAdminInvites); count != 1 {
		t.Fatalf("cachedRouteAdminInvites cache entries = %d, want 1", count)
	}

	doAuthGet("/api/admin/users?school_id="+school.ID+"&role=student", adminToken)
	doAuthGet("/api/admin/users?school_id=%20"+school.ID+"%20&role=%20STUDENT%20", adminToken)
	if count := countResponseCacheEntriesByRoute(h.responseCache, cachedRouteAdminUsers); count != 1 {
		t.Fatalf("cachedRouteAdminUsers cache entries = %d, want 1", count)
	}
}

func TestSafetyCeilingPrecheckShortCircuitsAndPreservesRedExemptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, invite, err := st.CreateSchool(ctx, "THPT CeilingPre", store.SchoolLevelTHPT, 240, 1440, "CEILP01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, studentToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "ceil_pre_stu",
		Password:   "secret123",
		Name:       "Ceiling Student",
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	h := NewWithConfig(st, nil, Config{
		AIProxy: ai.NewProxy(&routeMockGemini{}),
	})
	h.now = func() time.Time { return now }
	t.Cleanup(h.Close)
	routes := h.Routes()

	postJSON := func(path, body, remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.RemoteAddr = remoteAddr
		req.Header.Set("Authorization", "Bearer "+studentToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}

	invalidTurnBeforeCeiling := postJSON("/api/ai/turn", `{"message":"chào bạn","turn_id":"bad id!"}`, "198.51.100.31:1000")
	if invalidTurnBeforeCeiling.Code != http.StatusBadRequest {
		t.Fatalf("non-throttled invalid turn_id status = %d, want 400", invalidTurnBeforeCeiling.Code)
	}

	aiCeilingLimit := max(aiTurnUserAttemptsPerMinute, aiTurnRedUserAttemptsPerMinute)
	for range aiCeilingLimit {
		h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeAITurnCeilingUser, key: student.ID}, aiCeilingLimit, time.Minute)
	}
	throttledAIInvalidTurn := postJSON("/api/ai/turn", `{"message":"chào bạn","turn_id":"bad id!"}`, "198.51.100.31:1000")
	if throttledAIInvalidTurn.Code != http.StatusTooManyRequests || throttledAIInvalidTurn.Header().Get("Retry-After") == "" {
		t.Fatalf("ceiling-saturated ai turn status=%d retry=%q, want 429 with Retry-After", throttledAIInvalidTurn.Code, throttledAIInvalidTurn.Header().Get("Retry-After"))
	}
	throttledAIRed := postJSON("/api/ai/turn", `{"message":"Em muốn tự tử"}`, "198.51.100.31:1000")
	if throttledAIRed.Code != http.StatusTooManyRequests || throttledAIRed.Header().Get("Retry-After") == "" {
		t.Fatalf("ceiling-saturated red ai turn status=%d retry=%q, want 429 with Retry-After", throttledAIRed.Code, throttledAIRed.Header().Get("Retry-After"))
	}

	createdCaseRes := postJSON("/api/cases", `{"category":"other","description":"need support"}`, "198.51.100.32:1000")
	if createdCaseRes.Code != http.StatusCreated {
		t.Fatalf("create case status = %d, want 201 body=%s", createdCaseRes.Code, createdCaseRes.Body.String())
	}
	var createdCase store.Case
	if err := json.Unmarshal(createdCaseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}

	msgCeilingLimit := max(caseMessageStudentAttemptsPerMinute, caseMessageCrisisUserAttemptsPerMinute)
	for range msgCeilingLimit {
		h.rateShards.allowWindowWithRetryAt(now, rateKey{scope: rateScopeCaseMessageCeilingUser, key: student.ID}, msgCeilingLimit, time.Minute)
	}
	throttledMsg := postJSON("/api/cases/"+createdCase.ID+"/messages", `{"body":"Em muốn tự tử"}`, "198.51.100.32:1000")
	if throttledMsg.Code != http.StatusTooManyRequests || throttledMsg.Header().Get("Retry-After") == "" {
		t.Fatalf("ceiling-saturated case message status=%d retry=%q, want 429 with Retry-After", throttledMsg.Code, throttledMsg.Header().Get("Retry-After"))
	}

	for attempt := 0; attempt < attachmentUserAttemptsPerMinute; attempt++ {
		res := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"vẫn hơi lo"}`, "198.51.100.33:1000")
		if res.Code == http.StatusTooManyRequests {
			t.Fatalf("normal reopen attempt %d unexpectedly rate limited", attempt+1)
		}
	}

	normalReopenBlocked := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"vẫn hơi lo"}`, "198.51.100.33:1000")
	if normalReopenBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("normal reopen over normal limit status = %d, want 429", normalReopenBlocked.Code)
	}

	closeRes := postJSON("/api/cases/"+createdCase.ID+"/close", `{"note":"ok"}`, "198.51.100.33:1000")
	if closeRes.Code != http.StatusOK {
		t.Fatalf("close case status = %d, want 200 body=%s", closeRes.Code, closeRes.Body.String())
	}

	redReopenBypass := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"Em đang bị đánh, cứu em với"}`, "198.51.100.33:1000")
	if redReopenBypass.Code != http.StatusOK {
		t.Fatalf("red reopen must bypass normal reopen limit, got status=%d body=%s", redReopenBypass.Code, redReopenBypass.Body.String())
	}

	reopenCeilingLimit := max(attachmentUserAttemptsPerMinute, caseReopenRedUserAttemptsPerMinute)
	for attempt := 0; attempt < reopenCeilingLimit; attempt++ {
		res := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"vẫn hơi lo"}`, "198.51.100.33:1000")
		if res.Code != http.StatusTooManyRequests {
			t.Fatalf("normal reopen retry %d status = %d, want 429", attempt+1, res.Code)
		}
	}

	redAfterRejectedRetries := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"Em muốn tự tử"}`, "198.51.100.33:1000")
	if redAfterRejectedRetries.Code == http.StatusTooManyRequests {
		t.Fatalf("rejected normal reopens must not burn crisis headroom, got 429 body=%s", redAfterRejectedRetries.Body.String())
	}

	for attempt := attachmentUserAttemptsPerMinute + 2; attempt < reopenCeilingLimit; attempt++ {
		res := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"Em muốn tự tử"}`, "198.51.100.33:1000")
		if res.Code == http.StatusTooManyRequests {
			t.Fatalf("accepted red reopen %d unexpectedly hit ceiling", attempt+1)
		}
	}

	redReopenAtCeiling := postJSON("/api/cases/"+createdCase.ID+"/reopen", `{"note":"Em muốn tự tử"}`, "198.51.100.33:1000")
	if redReopenAtCeiling.Code != http.StatusTooManyRequests || redReopenAtCeiling.Header().Get("Retry-After") == "" {
		t.Fatalf("ceiling-saturated reopen status=%d retry=%q, want 429 with Retry-After", redReopenAtCeiling.Code, redReopenAtCeiling.Header().Get("Retry-After"))
	}
}

func TestMultipartLatentNoteZeroDiskSpillWebPushSessionAndStudentHub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT R3Reg", store.SchoolLevelTHPT, 240, 1440, "R3REG01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, token1, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "r3_reg_stu",
		Password:   "secret123",
		Name:       "Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, token2, err := st.Login(ctx, "r3_reg_stu", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	h.webPush.setHTTPClientForTest(newSSRFSafePushClient(true), true)
	routes := h.Routes()

	largePNG := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte("A"), multipartInlineLimit+8192)...)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("sensitive_under_18", "false"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("metadata_note", "nó ép em chuyển tiền"); err != nil {
		t.Fatal(err)
	}
	filePart, err := writer.CreateFormFile("file", "latent.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filePart.Write(largePNG); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	latentReq := httptest.NewRequest(http.MethodPost, "/api/cases/cas_latent/attachments", &body)
	latentReq.Header.Set("Content-Type", writer.FormDataContentType())
	latentRec := httptest.NewRecorder()
	nonexistentStageDir := filepath.Join(dataDir, "must-not-spill-latent-dir")
	parsedLatent, parsedOK := parseMultipartAttachmentResolved(latentRec, latentReq, nonexistentStageDir, false, false, 0)
	if !parsedOK {
		t.Fatalf("latent-flagged >64KB upload spilled or failed: status=%d body=%s", latentRec.Code, latentRec.Body.String())
	}
	if parsedLatent.Streamed == nil || parsedLatent.Streamed.TempPath != "" || len(parsedLatent.Streamed.Inline) != len(largePNG) {
		t.Fatalf("expected latent-flagged upload buffered in memory without disk spill, got streamed=%+v", parsedLatent.Streamed)
	}

	uaKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatal(err)
	}
	p256B64 := base64.RawURLEncoding.EncodeToString(uaKey.PublicKey().Bytes())
	authB64 := base64.RawURLEncoding.EncodeToString(authSecret)

	subscribePush := func(bearer, endpoint string) {
		t.Helper()
		payload := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, endpoint, p256B64, authB64)
		req := httptest.NewRequest(http.MethodPost, "/api/push/subscriptions", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("subscribe push status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	subscribePush(token1, "https://127.0.0.1:9443/sub-session-1")
	subscribePush(token2, "https://127.0.0.1:9443/sub-session-2")

	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+token1)
	logoutRec := httptest.NewRecorder()
	routes.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout status=%d body=%s", logoutRec.Code, logoutRec.Body.String())
	}
	remainingSubs, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{student.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(remainingSubs) != 1 || remainingSubs[0].Endpoint != "https://127.0.0.1:9443/sub-session-2" {
		t.Fatalf("expected only session-2 push sub after session-1 logout, got %+v", remainingSubs)
	}

	racedPayload := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, "https://127.0.0.1:9443/sub-raced-revoked", p256B64, authB64)
	racedReq := httptest.NewRequest(http.MethodPost, "/api/push/subscriptions", strings.NewReader(racedPayload))
	racedReq.Header.Set("Authorization", "Bearer "+token1)
	racedReq.Header.Set("Content-Type", "application/json")
	racedReq = racedReq.WithContext(context.WithValue(racedReq.Context(), userContextKey, &student))
	racedRec := httptest.NewRecorder()
	h.upsertPushSubscription(racedRec, racedReq)
	if racedRec.Code != http.StatusUnauthorized {
		t.Fatalf("post-auth logout race upsert status=%d body=%s, want 401", racedRec.Code, racedRec.Body.String())
	}
	var pushRowCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`, student.ID).Scan(&pushRowCount); err != nil {
		t.Fatal(err)
	}
	if pushRowCount != 1 {
		t.Fatalf("post-auth logout race inserted row: count=%d, want 1", pushRowCount)
	}

	if h.cases.studentHub.maxTotal != maxFriendSSEConnectionsTotal ||
		h.cases.studentHub.maxReplayPerShard != maxFriendReplayUsersPerShard ||
		!h.cases.studentHub.singleScopePerSubscriber {
		t.Fatalf("studentHub options mismatch: maxTotal=%d maxReplay=%d singleScope=%v",
			h.cases.studentHub.maxTotal, h.cases.studentHub.maxReplayPerShard, h.cases.studentHub.singleScopePerSubscriber)
	}
	if !h.cases.schoolHub.singleScopePerSubscriber || h.cases.hub.singleScopePerSubscriber {
		t.Fatalf("hub singleScope mismatch: schoolHub=%v counselorHub=%v",
			h.cases.schoolHub.singleScopePerSubscriber, h.cases.hub.singleScopePerSubscriber)
	}

	singleHub := newCaseHubWithOptions(64, 2, true)
	t.Cleanup(singleHub.Close)
	scopeA := "stu_order_a"
	subCh, unsub := singleHub.Subscribe([]string{scopeA})
	defer unsub()

	singleHub.deliveryMu.Lock()
	const burstEvents = 16
	var pubWG sync.WaitGroup
	pubWG.Add(burstEvents)
	for seq := range burstEvents {
		go func(idx int) {
			defer pubWG.Done()
			singleHub.Publish(scopeA, CaseEvent{
				Type:   "case_updated",
				CaseID: fmt.Sprintf("cas_%d", idx),
			})
		}(seq)
	}
	pubWG.Wait()
	singleHub.deliveryMu.Unlock()

	var prevEventID uint64
	for idx := range burstEvents {
		select {
		case ev := <-subCh:
			if ev.ID <= prevEventID {
				t.Fatalf("studentHub delivered out-of-order event ID %d after %d", ev.ID, prevEventID)
			}
			prevEventID = ev.ID
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for event %d/%d", idx+1, burstEvents)
		}
	}

	shardIdx := caseReplayShardIndex(scopeA)
	sameShardScopes := make([]string, 0, 3)
	for candidate := 0; len(sameShardScopes) < 3; candidate++ {
		cand := fmt.Sprintf("stu_evict_%d", candidate)
		if cand != scopeA && caseReplayShardIndex(cand) == shardIdx {
			sameShardScopes = append(sameShardScopes, cand)
		}
	}
	shard := &singleHub.replayShards[shardIdx]
	shard.mu.Lock()
	protectedRing := shard.history[scopeA]
	if protectedRing == nil {
		shard.mu.Unlock()
		t.Fatal("expected existing ring for scopeA")
	}
	protectedRing.nextTicket++
	heldTicket := protectedRing.nextTicket
	shard.mu.Unlock()

	for _, otherScope := range sameShardScopes {
		singleHub.Publish(otherScope, CaseEvent{Type: "case_updated", CaseID: otherScope})
	}
	shard.mu.Lock()
	stillPresent := shard.history[scopeA] == protectedRing
	protectedRing.deliverTicket.Store(heldTicket + 1)
	shard.mu.Unlock()
	if !stillPresent {
		t.Fatal("in-flight ring was evicted from single-scope CaseHub shard")
	}
}
