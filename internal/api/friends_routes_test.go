package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keben/internal/ai"
	"keben/internal/store"
)

func TestFriendRoutesContractAuthzAndRateLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, invite, err := st.CreateSchool(ctx, "THPT Friend API", store.SchoolLevelTHPT, 0, 0, "FRNDAPI1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "cns.frndapi", "Counselor", "secret123", store.RoleCounselor, school.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "staff.frndapi", "Staff", "secret123", store.RoleSchoolStaff, school.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "adm.frndapi", "Admin", "secret123", store.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	_, counselorToken, err := st.Login(ctx, "cns.frndapi", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, staffToken, err := st.Login(ctx, "staff.frndapi", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, "adm.frndapi", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "alice.api",
		Password:   "secret123",
		Name:       "Alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, bobToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "bob.api",
		Password:   "secret123",
		Name:       "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	charlie, charlieToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "charlie.api",
		Password:   "secret123",
		Name:       "Charlie",
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	h := New(st, nil)
	h.now = func() time.Time { return now }
	t.Cleanup(h.Close)
	routes := h.Routes()

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		return res
	}

	if res := doReq(http.MethodGet, "/api/friends", "", nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/friends status = %d, want 401", res.Code)
	}
	for roleName, token := range map[string]string{
		"counselor": counselorToken,
		"staff":     staffToken,
		"admin":     adminToken,
	} {
		for _, tc := range []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodGet, "/api/friends/lookup?code=" + bob.FriendCode, nil},
			{http.MethodGet, "/api/friends", nil},
			{http.MethodPost, "/api/friends/requests", map[string]string{"friend_code": bob.FriendCode}},
			{http.MethodPost, "/api/friends/frd_x/accept", nil},
			{http.MethodDelete, "/api/friends/frd_x", nil},
			{http.MethodGet, "/api/friends/frd_x/messages", nil},
			{http.MethodPost, "/api/friends/frd_x/messages", map[string]string{"body": "hi"}},
			{http.MethodDelete, "/api/friends/frd_x/messages/fmsg_x", nil},
		} {
			res := doReq(tc.method, tc.path, token, tc.body)
			if res.Code != http.StatusForbidden {
				t.Fatalf("%s %s %s status = %d, want 403", roleName, tc.method, tc.path, res.Code)
			}
		}
	}

	lookupRes := doReq(http.MethodGet, "/api/friends/lookup?code=keben://friend/"+strings.ToLower(bob.FriendCode), aliceToken, nil)
	if lookupRes.Code != http.StatusOK {
		t.Fatalf("lookup status = %d, want 200: %s", lookupRes.Code, lookupRes.Body.String())
	}
	if got := lookupRes.Header().Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=()" {
		t.Fatalf("Permissions-Policy = %q, want default policy", got)
	}
	if strings.Contains(lookupRes.Body.String(), bob.AnonCode) || strings.Contains(lookupRes.Body.String(), bob.ID) {
		t.Fatalf("lookup response leaked private identity: %s", lookupRes.Body.String())
	}

	reqRes := doReq(http.MethodPost, "/api/friends/requests", aliceToken, map[string]string{"friend_code": bob.FriendCode})
	if reqRes.Code != http.StatusCreated {
		t.Fatalf("POST /api/friends/requests status = %d, want 201: %s", reqRes.Code, reqRes.Body.String())
	}
	var bobFriendship store.FriendEntry
	if err := json.Unmarshal(reqRes.Body.Bytes(), &bobFriendship); err != nil {
		t.Fatal(err)
	}

	if res := doReq(http.MethodPost, "/api/friends/"+bobFriendship.FriendshipID+"/accept", aliceToken, nil); res.Code != http.StatusForbidden {
		t.Fatalf("self-accept status = %d, want 403", res.Code)
	}
	acceptRes := doReq(http.MethodPost, "/api/friends/"+bobFriendship.FriendshipID+"/accept", bobToken, nil)
	if acceptRes.Code != http.StatusOK {
		t.Fatalf("accept status = %d, want 200: %s", acceptRes.Code, acceptRes.Body.String())
	}

	if res := doReq(http.MethodPost, "/api/friends/requests", aliceToken, map[string]string{"friend_code": charlie.FriendCode}); res.Code != http.StatusCreated {
		t.Fatalf("alice->charlie request status = %d, want 201", res.Code)
	}
	mutualRes := doReq(http.MethodPost, "/api/friends/requests", charlieToken, map[string]string{"friend_code": alice.FriendCode})
	if mutualRes.Code != http.StatusOK {
		t.Fatalf("mutual auto-accept status = %d, want 200: %s", mutualRes.Code, mutualRes.Body.String())
	}

	emptyMsgsRes := doReq(http.MethodGet, "/api/friends/"+bobFriendship.FriendshipID+"/messages", aliceToken, nil)
	if emptyMsgsRes.Code != http.StatusOK {
		t.Fatalf("GET messages status = %d, want 200: %s", emptyMsgsRes.Code, emptyMsgsRes.Body.String())
	}
	if !strings.Contains(emptyMsgsRes.Body.String(), `"messages":[]`) {
		t.Fatalf("expected non-nil empty messages array, got %s", emptyMsgsRes.Body.String())
	}
	if res := doReq(http.MethodGet, "/api/friends/"+bobFriendship.FriendshipID+"/messages?limit=0", aliceToken, nil); res.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit=0 status = %d, want 400", res.Code)
	}
	if res := doReq(http.MethodGet, "/api/friends/"+bobFriendship.FriendshipID+"/messages", charlieToken, nil); res.Code != http.StatusNotFound {
		t.Fatalf("third-party GET messages status = %d, want 404", res.Code)
	}

	msgRes := doReq(http.MethodPost, "/api/friends/"+bobFriendship.FriendshipID+"/messages", aliceToken, map[string]string{"body": "Hello Bob!"})
	if msgRes.Code != http.StatusCreated {
		t.Fatalf("POST message status = %d, want 201: %s", msgRes.Code, msgRes.Body.String())
	}
	dupRes := doReq(http.MethodPost, "/api/friends/"+bobFriendship.FriendshipID+"/messages", aliceToken, map[string]string{"body": "hello bob"})
	if dupRes.Code != http.StatusTooManyRequests {
		t.Fatalf("duplicate message within 3s status = %d, want 429", dupRes.Code)
	}

	for idx := 2; idx <= friendMessageUserBurstLimit; idx++ {
		res := doReq(http.MethodPost, "/api/friends/"+bobFriendship.FriendshipID+"/messages", aliceToken, map[string]string{"body": fmt.Sprintf("Message %d", idx)})
		if res.Code != http.StatusCreated {
			t.Fatalf("burst message %d status = %d, want 201: %s", idx, res.Code, res.Body.String())
		}
	}
	burstBlocked := doReq(http.MethodPost, "/api/friends/"+bobFriendship.FriendshipID+"/messages", aliceToken, map[string]string{"body": "Burst overflow"})
	if burstBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("burst overflow status = %d, want 429", burstBlocked.Code)
	}

	now = now.Add(4 * time.Second)
	for attempt := 0; attempt < friendLookupUserAttemptsPerMinute; attempt++ {
		res := doReq(http.MethodGet, "/api/friends/lookup?code="+alice.FriendCode, bobToken, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("bob lookup attempt %d status = %d, want 200", attempt+1, res.Code)
		}
	}
	lookupLimited := doReq(http.MethodGet, "/api/friends/lookup?code="+alice.FriendCode, bobToken, nil)
	if lookupLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("lookup over %d/min status = %d, want 429", friendLookupUserAttemptsPerMinute, lookupLimited.Code)
	}

	listRes := doReq(http.MethodGet, "/api/friends", aliceToken, nil)
	if listRes.Code != http.StatusOK {
		t.Fatalf("GET /api/friends status = %d, want 200", listRes.Code)
	}
	var listPayload struct {
		Friends []store.FriendEntry `json:"friends"`
	}
	if err := json.Unmarshal(listRes.Body.Bytes(), &listPayload); err != nil {
		t.Fatal(err)
	}
	if len(listPayload.Friends) != 2 {
		t.Fatalf("expected 2 friends, got %d", len(listPayload.Friends))
	}

	delRes := doReq(http.MethodDelete, "/api/friends/"+bobFriendship.FriendshipID, bobToken, nil)
	if delRes.Code != http.StatusOK {
		t.Fatalf("DELETE friendship status = %d, want 200: %s", delRes.Code, delRes.Body.String())
	}
	if res := doReq(http.MethodGet, "/api/friends/"+bobFriendship.FriendshipID+"/messages", aliceToken, nil); res.Code != http.StatusNotFound {
		t.Fatalf("messages after delete status = %d, want 404", res.Code)
	}
}

type parsedFriendSSEFrame struct {
	id    string
	event string
	data  string
}

type testFriendSSEStream struct {
	cancel context.CancelFunc
	resp   *http.Response
	frames chan parsedFriendSSEFrame
	closed chan struct{}
	once   sync.Once
}

func openTestFriendSSE(t *testing.T, baseURL, token, lastEventID string) *testFriendSSEStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/friends/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Accept-Encoding", "gzip")
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("expected gzip bypass for SSE, got Content-Encoding=%q", ce)
	}

	stream := &testFriendSSEStream{
		cancel: cancel,
		resp:   resp,
		frames: make(chan parsedFriendSSEFrame, 128),
		closed: make(chan struct{}),
	}
	connected := make(chan struct{}, 1)
	go func() {
		defer close(stream.closed)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 16*1024), 512*1024)
		var cur parsedFriendSSEFrame
		sawConnected := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if cur.data != "" {
					stream.frames <- cur
				}
				cur = parsedFriendSSEFrame{}
				continue
			}
			if strings.HasPrefix(line, ":") {
				if !sawConnected && strings.Contains(line, "connected") {
					sawConnected = true
					connected <- struct{}{}
				}
				continue
			}
			if v, ok := strings.CutPrefix(line, "id:"); ok {
				cur.id = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, "event:"); ok {
				cur.event = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, "data:"); ok {
				cur.data = strings.TrimSpace(v)
			}
		}
	}()

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		stream.close()
		t.Fatal("timed out waiting for SSE connected frame")
	}
	t.Cleanup(stream.close)
	return stream
}

func (s *testFriendSSEStream) close() {
	s.once.Do(func() {
		s.cancel()
		_ = s.resp.Body.Close()
		select {
		case <-s.closed:
		case <-time.After(2 * time.Second):
		}
	})
}

func (s *testFriendSSEStream) waitFrame(t *testing.T, timeout time.Duration, pred func(parsedFriendSSEFrame) bool) parsedFriendSSEFrame {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case f := <-s.frames:
			if pred == nil || pred(f) {
				return f
			}
		case <-s.closed:
			t.Fatal("SSE stream closed unexpectedly while waiting for frame")
		case <-deadline:
			t.Fatalf("timed out after %v waiting for SSE frame", timeout)
		}
	}
}

func (s *testFriendSSEStream) assertNoFrame(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case f := <-s.frames:
		t.Fatalf("unexpected SSE frame received: %+v", f)
	case <-time.After(wait):
	}
}

func (s *testFriendSSEStream) waitClosed(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case <-s.closed:
	case <-time.After(timeout):
		t.Fatalf("timed out after %v waiting for SSE stream to close", timeout)
	}
}

func TestFriendReactionsProfanityTypingETagAndSSE(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, invite, err := st.CreateSchool(ctx, "THPT Friend SSE", store.SchoolLevelTHPT, 0, 0, "FRNDSSE1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "cns.fsse", "Counselor", "secret123", store.RoleCounselor, school.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "adm.fsse", "Admin", "secret123", store.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	_, counselorToken, err := st.Login(ctx, "cns.fsse", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := st.Login(ctx, "adm.fsse", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "alice.fsse",
		Password:   "secret123",
		Name:       "Alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, bobToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "bob.fsse",
		Password:   "secret123",
		Name:       "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	charlie, charlieToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "charlie.fsse",
		Password:   "secret123",
		Name:       "Charlie",
	})
	if err != nil {
		t.Fatal(err)
	}

	var clockMu sync.Mutex
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	h := New(st, nil)
	h.now = getNow
	h.friendsHub.now = getNow
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	doHTTP := func(method, path, token string, headers map[string]string, body any) (*http.Response, []byte) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequest(method, srv.URL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp, out.Bytes()
	}

	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/friends/events", nil},
		{http.MethodPut, "/api/friends/frd_x/messages/fmsg_x/reaction", map[string]string{"emoji": "👍"}},
		{http.MethodPost, "/api/friends/frd_x/typing", map[string]bool{"is_typing": true}},
	} {
		resp, _ := doHTTP(tc.method, tc.path, counselorToken, nil, tc.body)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("counselor %s %s status = %d, want 403", tc.method, tc.path, resp.StatusCode)
		}
	}

	aliceStream := openTestFriendSSE(t, srv.URL, aliceToken, "")
	bobStream := openTestFriendSSE(t, srv.URL, bobToken, "")

	reqResp, reqBody := doHTTP(http.MethodPost, "/api/friends/requests", aliceToken, nil, map[string]string{"friend_code": bob.FriendCode})
	if reqResp.StatusCode != http.StatusCreated {
		t.Fatalf("send request status = %d: %s", reqResp.StatusCode, string(reqBody))
	}
	var pending store.FriendEntry
	if err := json.Unmarshal(reqBody, &pending); err != nil {
		t.Fatal(err)
	}

	bobReqFrame := bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friendship_updated" })
	var bobReqEvent friendshipUpdatedSSEPayload
	if err := json.Unmarshal([]byte(bobReqFrame.data), &bobReqEvent); err != nil {
		t.Fatal(err)
	}
	if bobReqEvent.Action != "requested" || bobReqEvent.Friendship == nil || bobReqEvent.Friendship.Direction != "incoming" {
		t.Fatalf("unexpected bob requested SSE payload: %+v", bobReqEvent)
	}

	if resp, _ := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/typing", aliceToken, nil, map[string]bool{"is_typing": true}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("pending typing status = %d, want 403", resp.StatusCode)
	}

	acceptResp, acceptBody := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/accept", bobToken, nil, nil)
	if acceptResp.StatusCode != http.StatusOK {
		t.Fatalf("accept status = %d: %s", acceptResp.StatusCode, string(acceptBody))
	}
	aliceAcceptFrame := aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool {
		return f.event == "friendship_updated" && strings.Contains(f.data, `"accepted"`)
	})
	if aliceAcceptFrame.id == "" {
		t.Fatal("expected event id on friendship_updated SSE frame")
	}
	bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool {
		return f.event == "friendship_updated" && strings.Contains(f.data, `"accepted"`)
	})

	for attempt := range 2 {
		profResp, profBody := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/messages", aliceToken, nil, map[string]string{"body": "địt mẹ mày"})
		if profResp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("profanity attempt %d status = %d, want 422: %s", attempt+1, profResp.StatusCode, string(profBody))
		}
		var errPayload codeErrorResponse
		if err := json.Unmarshal(profBody, &errPayload); err != nil {
			t.Fatal(err)
		}
		if errPayload.Code != "profanity_blocked" || errPayload.Error != store.ErrMessageProfanity.Error() {
			t.Fatalf("unexpected profanity payload = %+v", errPayload)
		}
	}

	if resp, _ := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/typing", charlieToken, nil, map[string]bool{"is_typing": true}); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("third-party typing status = %d, want 404", resp.StatusCode)
	}
	if resp, _ := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/typing", aliceToken, nil, map[string]bool{"is_typing": true}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("first typing true status = %d, want 204", resp.StatusCode)
	}
	if resp, _ := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/typing", aliceToken, nil, map[string]bool{"is_typing": true}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("coalesced typing true status = %d, want 204", resp.StatusCode)
	}
	typingFrame := bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_typing" })
	if typingFrame.id != "" {
		t.Fatalf("ephemeral friend_typing must not emit id:, got %q", typingFrame.id)
	}
	var typingPayload friendTypingSSEPayload
	if err := json.Unmarshal([]byte(typingFrame.data), &typingPayload); err != nil {
		t.Fatal(err)
	}
	if !typingPayload.IsTyping || typingPayload.ExpiresInMS != friendTypingExpiresInMS {
		t.Fatalf("unexpected typing payload: %+v", typingPayload)
	}
	bobStream.assertNoFrame(t, 120*time.Millisecond)

	advanceClock(2 * time.Second)
	if resp, _ := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/typing", aliceToken, nil, map[string]bool{"is_typing": false}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("typing false status = %d, want 204", resp.StatusCode)
	}
	stopTypingFrame := bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_typing" })
	if strings.Contains(stopTypingFrame.data, "expires_in_ms") || !strings.Contains(stopTypingFrame.data, `"is_typing":false`) {
		t.Fatalf("unexpected stop typing payload: %s", stopTypingFrame.data)
	}

	msgResp, msgBody := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/messages", aliceToken, nil, map[string]string{"body": "Xin chào Bob!"})
	if msgResp.StatusCode != http.StatusCreated {
		t.Fatalf("clean send after profanity status = %d: %s", msgResp.StatusCode, string(msgBody))
	}
	var msg1 store.FriendMessage
	if err := json.Unmarshal(msgBody, &msg1); err != nil {
		t.Fatal(err)
	}
	bobMsgFrame := bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message" })
	aliceMsgFrame := aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message" })
	var bobMsgEv, aliceMsgEv friendMessageSSEPayload
	if err := json.Unmarshal([]byte(bobMsgFrame.data), &bobMsgEv); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(aliceMsgFrame.data), &aliceMsgEv); err != nil {
		t.Fatal(err)
	}
	if bobMsgEv.Message.IsMine || !aliceMsgEv.Message.IsMine || bobMsgEv.Message.ID != msg1.ID {
		t.Fatalf("unexpected message SSE events: bob=%+v alice=%+v", bobMsgEv, aliceMsgEv)
	}

	if resp, _ := doHTTP(http.MethodPut, "/api/friends/"+pending.FriendshipID+"/messages/"+msg1.ID+"/reaction", bobToken, nil, map[string]string{"emoji": "🔥"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid emoji reaction status = %d, want 400", resp.StatusCode)
	}
	reactResp, reactBody := doHTTP(http.MethodPut, "/api/friends/"+pending.FriendshipID+"/messages/"+msg1.ID+"/reaction", bobToken, nil, map[string]string{"emoji": "\u2764"})
	if reactResp.StatusCode != http.StatusOK {
		t.Fatalf("reaction status = %d: %s", reactResp.StatusCode, string(reactBody))
	}
	var reactRes store.FriendMessageReactionResult
	if err := json.Unmarshal(reactBody, &reactRes); err != nil {
		t.Fatal(err)
	}
	if reactRes.MyReaction != "\u2764\ufe0f" || len(reactRes.Reactions) != 1 || !reactRes.Reactions[0].ReactedByMe {
		t.Fatalf("unexpected reaction result: %+v", reactRes)
	}
	aliceReactFrame := aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_reaction" })
	var aliceReactEv friendReactionSSEPayload
	if err := json.Unmarshal([]byte(aliceReactFrame.data), &aliceReactEv); err != nil {
		t.Fatal(err)
	}
	if aliceReactEv.MessageID != msg1.ID || len(aliceReactEv.Reactions) != 1 || aliceReactEv.Reactions[0].ReactedByMe {
		t.Fatalf("unexpected alice reaction SSE event: %+v", aliceReactEv)
	}
	bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_reaction" })

	friendsResp1, _ := doHTTP(http.MethodGet, "/api/friends", bobToken, nil, nil)
	friendsETag := friendsResp1.Header.Get("ETag")
	if friendsResp1.StatusCode != http.StatusOK || !strings.HasPrefix(friendsETag, `W/"`) {
		t.Fatalf("GET /api/friends status=%d ETag=%q", friendsResp1.StatusCode, friendsETag)
	}
	friends304, friends304Body := doHTTP(http.MethodGet, "/api/friends", bobToken, map[string]string{"If-None-Match": `W/"other-1", ` + friendsETag}, nil)
	if friends304.StatusCode != http.StatusNotModified || len(friends304Body) != 0 {
		t.Fatalf("GET /api/friends conditional status=%d len=%d, want 304/0", friends304.StatusCode, len(friends304Body))
	}

	msgsResp1, _ := doHTTP(http.MethodGet, "/api/friends/"+pending.FriendshipID+"/messages", bobToken, nil, nil)
	msgsETag := msgsResp1.Header.Get("ETag")
	if msgsResp1.StatusCode != http.StatusOK || msgsETag == "" {
		t.Fatalf("GET messages status=%d ETag=%q", msgsResp1.StatusCode, msgsETag)
	}
	msgs304, msgs304Body := doHTTP(http.MethodGet, "/api/friends/"+pending.FriendshipID+"/messages", bobToken, map[string]string{"If-None-Match": msgsETag}, nil)
	if msgs304.StatusCode != http.StatusNotModified || len(msgs304Body) != 0 {
		t.Fatalf("GET messages conditional status=%d len=%d, want 304/0", msgs304.StatusCode, len(msgs304Body))
	}
	if resp, _ := doHTTP(http.MethodGet, "/api/friends/"+pending.FriendshipID+"/messages?after_id=a&before_id=b", bobToken, nil, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("both cursors status = %d, want 400", resp.StatusCode)
	}

	bobStream.close()
	lastSeenID := bobMsgFrame.id
	if resp, _ := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/typing", aliceToken, nil, map[string]bool{"is_typing": true}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("typing while disconnected status = %d", resp.StatusCode)
	}
	msg2Resp, msg2Body := doHTTP(http.MethodPost, "/api/friends/"+pending.FriendshipID+"/messages", aliceToken, nil, map[string]string{"body": "Tin replay mới"})
	if msg2Resp.StatusCode != http.StatusCreated {
		t.Fatalf("send msg2 status = %d: %s", msg2Resp.StatusCode, string(msg2Body))
	}
	var msg2 store.FriendMessage
	if err := json.Unmarshal(msg2Body, &msg2); err != nil {
		t.Fatal(err)
	}

	bobReconnected := openTestFriendSSE(t, srv.URL, bobToken, lastSeenID)
	replayed1 := bobReconnected.waitFrame(t, 3*time.Second, nil)
	replayed2 := bobReconnected.waitFrame(t, 3*time.Second, nil)
	if replayed1.event != "friend_reaction" || replayed2.event != "friend_message" || !strings.Contains(replayed2.data, msg2.ID) {
		t.Fatalf("expected replay [friend_reaction, friend_message] without ephemeral typing, got [%s, %s]", replayed1.event, replayed2.event)
	}
	bobReconnected.close()

	bootMismatchStream := openTestFriendSSE(t, srv.URL, bobToken, "deadbeef00000000-1")
	resyncFrame := bootMismatchStream.waitFrame(t, 3*time.Second, nil)
	if resyncFrame.event != "resync" || !strings.Contains(resyncFrame.data, `"type":"resync"`) {
		t.Fatalf("expected resync on boot mismatch, got %+v", resyncFrame)
	}
	bootMismatchStream.close()

	for i := range maxFriendReplayEventsPerUser + 2 {
		h.friendsHub.Publish(charlie.ID, "friend_message", friendMessageSSEPayload{
			Type:         "friend_message",
			FriendshipID: "frd_overflow",
			Message:      store.FriendMessage{ID: fmt.Sprintf("fmsg_ov_%d", i), FriendshipID: "frd_overflow", Body: "x"},
			CreatedAt:    store.FormatTime(getNow().UTC()),
		})
	}
	overflowStream := openTestFriendSSE(t, srv.URL, charlieToken, h.friendsHub.formatEventID(1))
	overflowResync := overflowStream.waitFrame(t, 3*time.Second, nil)
	if overflowResync.event != "resync" {
		t.Fatalf("expected resync on replay ring overflow, got %+v", overflowResync)
	}
	overflowStream.close()

	deltaResp, deltaBody := doHTTP(http.MethodGet, "/api/friends/"+pending.FriendshipID+"/messages?after_id="+msg1.ID, bobToken, nil, nil)
	if deltaResp.StatusCode != http.StatusOK {
		t.Fatalf("delta sync status = %d: %s", deltaResp.StatusCode, string(deltaBody))
	}
	var delta store.FriendMessagesResult
	if err := json.Unmarshal(deltaBody, &delta); err != nil {
		t.Fatal(err)
	}
	if len(delta.Messages) != 1 || delta.Messages[0].ID != msg2.ID {
		t.Fatalf("unexpected delta messages: %+v", delta.Messages)
	}

	advanceClock(125 * time.Second)
	for i := range friendReactUserAttemptsPerMinute {
		resp, _ := doHTTP(http.MethodPut, "/api/friends/"+pending.FriendshipID+"/messages/"+msg1.ID+"/reaction", bobToken, nil, map[string]string{"emoji": "👍"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("reaction rate limit attempt %d status = %d, want 200", i+1, resp.StatusCode)
		}
	}
	if resp, _ := doHTTP(http.MethodPut, "/api/friends/"+pending.FriendshipID+"/messages/"+msg1.ID+"/reaction", bobToken, nil, map[string]string{"emoji": "👍"}); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("61st reaction status = %d, want 429", resp.StatusCode)
	}

	delResp, _ := doHTTP(http.MethodDelete, "/api/friends/"+pending.FriendshipID, bobToken, nil, nil)
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete friendship status = %d", delResp.StatusCode)
	}
	removedFrame := aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool {
		return f.event == "friendship_updated" && strings.Contains(f.data, `"removed"`)
	})
	if strings.Contains(removedFrame.data, `"friendship":`) {
		t.Fatalf("removed event should omit friendship object: %s", removedFrame.data)
	}

	logoutResp, _ := doHTTP(http.MethodPost, "/api/auth/logout", aliceToken, nil, nil)
	if logoutResp.StatusCode != http.StatusOK {
		t.Fatalf("logout status = %d", logoutResp.StatusCode)
	}
	aliceStream.waitClosed(t, 3*time.Second)

	bobDisableStream := openTestFriendSSE(t, srv.URL, bobToken, "")
	disableResp, _ := doHTTP(http.MethodPatch, "/api/admin/users/"+bob.ID+"/status", adminToken, nil, map[string]string{"status": store.UserStatusDisabled})
	if disableResp.StatusCode != http.StatusOK {
		t.Fatalf("admin disable bob status = %d", disableResp.StatusCode)
	}
	bobDisableStream.waitClosed(t, 3*time.Second)
	_ = alice
}

func TestFriendHubConcurrentPublishSeqOrderAndTrimmedDupCheck(t *testing.T) {
	t.Parallel()
	hub := NewFriendHub()
	defer hub.Close()

	liveCh, _, _, _, _, unsub, err := hub.SubscribeSessionFrom("usr_ord", "tok_ord", "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	const workers = 4
	const perWorker = 8
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range perWorker {
				hub.Publish("usr_ord", "friend_message", friendMessageSSEPayload{
					Type:         "friend_message",
					FriendshipID: "frd_ord",
					Message:      store.FriendMessage{ID: fmt.Sprintf("m_%d_%d", worker, i), FriendshipID: "frd_ord", Body: "hi"},
				})
			}
		}(w)
	}
	wg.Wait()

	var prevSeq uint64
	received := 0
	for received < workers*perWorker {
		select {
		case ev := <-liveCh:
			if ev.Seq <= prevSeq {
				t.Fatalf("out-of-order live friend event seq: got %d after %d", ev.Seq, prevSeq)
			}
			prevSeq = ev.Seq
			received++
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out draining friend events: received=%d", received)
		}
	}

	_, replay, needsResync, _, lastSeq, unsubReplay, err := hub.SubscribeSessionFrom("usr_ord", "tok_rep", hub.formatEventID(1))
	if err != nil {
		t.Fatal(err)
	}
	defer unsubReplay()
	if needsResync || len(replay) != workers*perWorker-1 || lastSeq != prevSeq {
		t.Fatalf("unexpected replay after seq 1: len=%d needsResync=%v lastSeq=%d want=%d", len(replay), needsResync, lastSeq, prevSeq)
	}
	for i := 1; i < len(replay); i++ {
		if replay[i].Seq <= replay[i-1].Seq {
			t.Fatalf("out-of-order replay seq at %d: %d <= %d", i, replay[i].Seq, replay[i-1].Seq)
		}
	}

	ctx := context.Background()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_, invite, err := st.CreateSchool(ctx, "THPT Dup Trim", store.SchoolLevelTHPT, 0, 0, "DUPTRIM1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "dup_a", Password: "password123", Name: "Dup A",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, bobToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "dup_b", Password: "password123", Name: "Dup B",
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.SendFriendRequestWithMeta(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequestWithMeta(ctx, bob, pending.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	_ = bobToken

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	sendMsg := func(rawID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/friends/"+rawID+"/messages", strings.NewReader(`{"body":"same message"}`))
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}
	if rec := sendMsg(pending.Entry.FriendshipID); rec.Code != http.StatusCreated {
		t.Fatalf("first message status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	if rec := sendMsg("%20" + pending.Entry.FriendshipID + "%20"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("padded friendshipID duplicate status = %d, want 429: %s", rec.Code, rec.Body.String())
	}
}

func TestFriendHubResyncAfterShardRingEvictionAndRepublish(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	hub := NewFriendHub()
	hub.now = func() time.Time { return now }
	defer hub.Close()

	targetUserID := "usr_evict_target"
	targetShardIdx := friendReplayShardIndex(targetUserID)

	publishMsg := func(userID, messageID string) uint64 {
		hub.Publish(userID, "friend_message", friendMessageSSEPayload{
			Type:         "friend_message",
			FriendshipID: "frd_evict",
			Message:      store.FriendMessage{ID: messageID, FriendshipID: "frd_evict", Body: "hello"},
			CreatedAt:    store.FormatTime(now.UTC()),
		})
		return hub.nextEventSeq.Load()
	}

	firstSeq := publishMsg(targetUserID, "fmsg_1")
	lastSeenID := hub.formatEventID(firstSeq)

	now = now.Add(time.Second)
	missedSeq := publishMsg(targetUserID, "fmsg_missed")

	shardFillers := make([]string, 0, maxFriendReplayUsersPerShard)
	for candidateIdx := 0; len(shardFillers) < maxFriendReplayUsersPerShard; candidateIdx++ {
		candidateUserID := fmt.Sprintf("usr_shard_filler_%d", candidateIdx)
		if candidateUserID != targetUserID && friendReplayShardIndex(candidateUserID) == targetShardIdx {
			shardFillers = append(shardFillers, candidateUserID)
		}
	}

	now = now.Add(time.Second)
	for idx, fillerUserID := range shardFillers {
		publishMsg(fillerUserID, fmt.Sprintf("fmsg_fill_%d", idx))
	}

	shard := &hub.replayShards[targetShardIdx]
	shard.mu.Lock()
	_, targetStillCached := shard.rings[targetUserID]
	evictedWatermark := shard.evictedRingMaxSeq
	shard.mu.Unlock()
	if targetStillCached {
		t.Fatalf("expected %q replay ring to be evicted from shard %d", targetUserID, targetShardIdx)
	}
	if evictedWatermark < missedSeq {
		t.Fatalf("shard evictedRingMaxSeq = %d, want >= %d", evictedWatermark, missedSeq)
	}

	now = now.Add(time.Second)
	newerSeq := publishMsg(targetUserID, "fmsg_after_eviction")

	_, replay, needsResync, resyncFrame, _, unsubStale, err := hub.SubscribeSessionFrom(targetUserID, "tok_stale", lastSeenID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubStale()
	if !needsResync || len(replay) != 0 || len(resyncFrame) == 0 {
		t.Fatalf("expected resync after ring eviction and republish, got needsResync=%v replay=%d resyncFrame=%d", needsResync, len(replay), len(resyncFrame))
	}

	now = now.Add(time.Second)
	latestSeq := publishMsg(targetUserID, "fmsg_latest")

	_, freshReplay, freshNeedsResync, _, freshLastSeq, unsubFresh, err := hub.SubscribeSessionFrom(targetUserID, "tok_fresh", hub.formatEventID(newerSeq))
	if err != nil {
		t.Fatal(err)
	}
	defer unsubFresh()
	if freshNeedsResync || len(freshReplay) != 1 || freshReplay[0].Seq != latestSeq || freshLastSeq != latestSeq {
		t.Fatalf("expected normal replay after newerSeq %d, got needsResync=%v replay=%+v lastSeq=%d want=%d", newerSeq, freshNeedsResync, freshReplay, freshLastSeq, latestSeq)
	}
}

func TestFriendHubResyncRegressionOffByOneClosedAndBudget(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	hub := NewFriendHub()
	hub.now = func() time.Time { return now }

	for i := range maxFriendReplayEventsPerUser + 1 {
		hub.Publish("usr_exact", "friend_message", friendMessageSSEPayload{
			Type:         "friend_message",
			FriendshipID: "frd_exact",
			Message:      store.FriendMessage{ID: fmt.Sprintf("fmsg_ex_%d", i), FriendshipID: "frd_exact", Body: "ok"},
			CreatedAt:    store.FormatTime(now.UTC()),
		})
	}
	_, exactReplay, exactResync, _, _, unsubExact, err := hub.SubscribeSessionFrom("usr_exact", "tok_ex", hub.formatEventID(1))
	if err != nil {
		t.Fatal(err)
	}
	unsubExact()
	if exactResync || len(exactReplay) != maxFriendReplayEventsPerUser {
		t.Fatalf("lastSeq == evictedMaxSeq must replay without false resync: resync=%v len=%d want=%d", exactResync, len(exactReplay), maxFriendReplayEventsPerUser)
	}

	_, _, needsResync, resyncFrame, resyncSeq, unsubResync, err := hub.SubscribeSessionFrom("usr_exact", "tok_rs", "deadbeef00000000-1")
	if err != nil {
		t.Fatal(err)
	}
	unsubResync()
	if !needsResync || len(resyncFrame) == 0 || resyncSeq == 0 {
		t.Fatalf("needsResync must set lastReplayedSeq=resyncSeq: needsResync=%v resyncSeq=%d", needsResync, resyncSeq)
	}

	hub.Close()
	if _, _, _, _, _, _, closedErr := hub.SubscribeSessionFrom("usr_exact", "tok_cl", ""); closedErr != errHubClosed {
		t.Fatalf("closed FriendHub SubscribeSessionFrom err = %v, want errHubClosed", closedErr)
	}

	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_, invite, err := st.CreateSchool(context.Background(), "THPT SSE Close", store.SchoolLevelTHPT, 0, 0, "SSECLS11", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	_, stuToken, err := st.RegisterStudent(context.Background(), store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.sseclose",
		Password:   "secret123",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := New(st, nil)
	h.Shutdown()
	defer h.Close()
	req := httptest.NewRequest(http.MethodGet, "/api/friends/events", nil)
	req.Header.Set("Authorization", "Bearer "+stuToken)
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("closed FriendHub HTTP SSE status=%d retry=%q, want 503/5", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestFriendMessageRecallHTTPAndSSE(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, invite, err := st.CreateSchool(ctx, "THPT Recall API", store.SchoolLevelTHPT, 0, 0, "RCLLAPI1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "alice.rclapi",
		Password:   "secret123",
		Name:       "Alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, bobToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "bob.rclapi",
		Password:   "secret123",
		Name:       "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	charlie, charlieToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "charlie.rclapi",
		Password:   "secret123",
		Name:       "Charlie",
	})
	if err != nil {
		t.Fatal(err)
	}
	reqEntry, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	ab, err := st.AcceptFriendRequest(ctx, bob, reqEntry.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	doHTTP := func(method, path, token string, body any) (*http.Response, []byte) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequest(method, srv.URL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp, out.Bytes()
	}

	aliceStream := openTestFriendSSE(t, srv.URL, aliceToken, "")
	bobStream := openTestFriendSSE(t, srv.URL, bobToken, "")

	msg1Resp, msg1Body := doHTTP(http.MethodPost, "/api/friends/"+ab.FriendshipID+"/messages", aliceToken, map[string]string{"body": "Tin cần thu hồi"})
	if msg1Resp.StatusCode != http.StatusCreated {
		t.Fatalf("send msg1 status = %d: %s", msg1Resp.StatusCode, string(msg1Body))
	}
	var msg1 store.FriendMessage
	if err := json.Unmarshal(msg1Body, &msg1); err != nil {
		t.Fatal(err)
	}
	aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message" })
	bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message" })

	if resp, _ := doHTTP(http.MethodPut, "/api/friends/"+ab.FriendshipID+"/messages/"+msg1.ID+"/reaction", bobToken, map[string]string{"emoji": "👍"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("bob react status = %d, want 200", resp.StatusCode)
	}
	aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_reaction" })
	bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_reaction" })

	if resp, _ := doHTTP(http.MethodDelete, "/api/friends/"+ab.FriendshipID+"/messages/"+msg1.ID, bobToken, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("peer recall status = %d, want 403", resp.StatusCode)
	}
	if resp, _ := doHTTP(http.MethodDelete, "/api/friends/"+ab.FriendshipID+"/messages/"+msg1.ID, charlieToken, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("outsider recall status = %d, want 404", resp.StatusCode)
	}

	recallResp, recallBody := doHTTP(http.MethodDelete, "/api/friends/"+ab.FriendshipID+"/messages/"+msg1.ID, aliceToken, nil)
	if recallResp.StatusCode != http.StatusOK {
		t.Fatalf("alice recall status = %d, want 200: %s", recallResp.StatusCode, string(recallBody))
	}
	var recalledMsg store.FriendMessage
	if err := json.Unmarshal(recallBody, &recalledMsg); err != nil {
		t.Fatal(err)
	}
	if !recalledMsg.Recalled || recalledMsg.Body != "" || recalledMsg.RecalledAt == "" {
		t.Fatalf("unexpected recalled HTTP response: %+v", recalledMsg)
	}

	bobRecallFrame := bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message_recalled" })
	aliceRecallFrame := aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message_recalled" })
	var bobEv, aliceEv friendMessageRecalledSSEPayload
	if err := json.Unmarshal([]byte(bobRecallFrame.data), &bobEv); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(aliceRecallFrame.data), &aliceEv); err != nil {
		t.Fatal(err)
	}
	if bobEv.MessageID != msg1.ID || !bobEv.IsLatestMessage || bobEv.Message.IsMine || !bobEv.Message.Recalled || bobEv.Message.Body != "" || bobEv.RecalledAt == "" {
		t.Fatalf("unexpected bob recall SSE event: %+v", bobEv)
	}
	if aliceEv.MessageID != msg1.ID || !aliceEv.IsLatestMessage || !aliceEv.Message.IsMine || !aliceEv.Message.Recalled {
		t.Fatalf("unexpected alice recall SSE event: %+v", aliceEv)
	}

	if resp, _ := doHTTP(http.MethodDelete, "/api/friends/"+ab.FriendshipID+"/messages/"+msg1.ID, aliceToken, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent recall status = %d, want 200", resp.StatusCode)
	}
	bobStream.assertNoFrame(t, 120*time.Millisecond)

	if resp, _ := doHTTP(http.MethodPut, "/api/friends/"+ab.FriendshipID+"/messages/"+msg1.ID+"/reaction", bobToken, map[string]string{"emoji": "👍"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("react to recalled status = %d, want 409", resp.StatusCode)
	}

	friendsResp, friendsBody := doHTTP(http.MethodGet, "/api/friends", bobToken, nil)
	if friendsResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/friends status = %d", friendsResp.StatusCode)
	}
	var friendsPayload struct {
		Friends []store.FriendEntry `json:"friends"`
	}
	if err := json.Unmarshal(friendsBody, &friendsPayload); err != nil {
		t.Fatal(err)
	}
	if len(friendsPayload.Friends) != 1 || !friendsPayload.Friends[0].LastMessageRecalled || friendsPayload.Friends[0].LastMessageBody != "" {
		t.Fatalf("unexpected friends list after recall: %+v", friendsPayload.Friends)
	}

	msg2Resp, msg2Body := doHTTP(http.MethodPost, "/api/friends/"+ab.FriendshipID+"/messages", aliceToken, map[string]string{"body": "Tin quá hạn"})
	if msg2Resp.StatusCode != http.StatusCreated {
		t.Fatalf("send msg2 status = %d: %s", msg2Resp.StatusCode, string(msg2Body))
	}
	var msg2 store.FriendMessage
	if err := json.Unmarshal(msg2Body, &msg2); err != nil {
		t.Fatal(err)
	}
	bobMsg2Frame := bobStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool { return f.event == "friend_message" })
	expiredTS := store.FormatTime(time.Now().UTC().Add(-(store.FriendMessageRecallWindow + time.Second)))
	if _, err := st.DB().ExecContext(ctx, `UPDATE friend_messages SET created_at = ? WHERE id = ?`, expiredTS, msg2.ID); err != nil {
		t.Fatal(err)
	}
	if resp, _ := doHTTP(http.MethodDelete, "/api/friends/"+ab.FriendshipID+"/messages/"+msg2.ID, aliceToken, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expired recall status = %d, want 400", resp.StatusCode)
	}

	bobStream.close()
	msg3Resp, msg3Body := doHTTP(http.MethodPost, "/api/friends/"+ab.FriendshipID+"/messages", aliceToken, map[string]string{"body": "Tin replay thu hồi"})
	if msg3Resp.StatusCode != http.StatusCreated {
		t.Fatalf("send msg3 status = %d: %s", msg3Resp.StatusCode, string(msg3Body))
	}
	var msg3 store.FriendMessage
	if err := json.Unmarshal(msg3Body, &msg3); err != nil {
		t.Fatal(err)
	}
	if resp, _ := doHTTP(http.MethodDelete, "/api/friends/"+ab.FriendshipID+"/messages/"+msg3.ID, aliceToken, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("recall msg3 status = %d, want 200", resp.StatusCode)
	}
	bobReplay := openTestFriendSSE(t, srv.URL, bobToken, bobMsg2Frame.id)
	replayedFrame := bobReplay.waitFrame(t, 3*time.Second, nil)
	if replayedFrame.event != "resync" {
		t.Fatalf("expected resync after recall invalidates replay, got event=%q data=%s", replayedFrame.event, replayedFrame.data)
	}
	if strings.Contains(replayedFrame.data, "Tin replay thu hồi") {
		t.Fatalf("recalled plaintext leaked in SSE frame: %s", replayedFrame.data)
	}
	bobReplay.assertNoFrame(t, 120*time.Millisecond)

	messagesPath := "/api/friends/" + ab.FriendshipID + "/messages"
	original, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "Hẹn gặp sau buổi học")
	if err != nil {
		t.Fatal(err)
	}
	replyRequest := map[string]string{"body": "Mình sẽ đến", "reply_to_message_id": original.ID}
	resp, body := doHTTP(http.MethodPost, messagesPath, bobToken, replyRequest)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("send reply status = %d: %s", resp.StatusCode, body)
	}
	var reply store.FriendMessage
	if err := json.Unmarshal(body, &reply); err != nil {
		t.Fatal(err)
	}
	wantQuote := store.FriendMessageReply{MessageID: original.ID, SenderName: "Alice", Body: original.Body}
	if reply.ReplyTo == nil || *reply.ReplyTo != wantQuote {
		t.Fatalf("unexpected reply quote: %+v", reply.ReplyTo)
	}
	frame := aliceStream.waitFrame(t, 3*time.Second, func(f parsedFriendSSEFrame) bool {
		return f.event == "friend_message" && strings.Contains(f.data, reply.ID)
	})
	var event friendMessageSSEPayload
	if err := json.Unmarshal([]byte(frame.data), &event); err != nil {
		t.Fatal(err)
	}
	if event.Message.IsMine || event.Message.ReplyTo == nil || *event.Message.ReplyTo != wantQuote {
		t.Fatalf("unexpected reply on recipient stream: %+v", event.Message)
	}

	assertLatestQuote := func(want store.FriendMessageReply) {
		t.Helper()
		resp, body := doHTTP(http.MethodGet, messagesPath+"?limit=1", aliceToken, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list reply status = %d: %s", resp.StatusCode, body)
		}
		var page store.FriendMessagesResult
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Messages) != 1 || page.Messages[0].ID != reply.ID || page.Messages[0].ReplyTo == nil || *page.Messages[0].ReplyTo != want {
			t.Fatalf("unexpected reply page: %s", body)
		}
	}
	assertLatestQuote(wantQuote)
	if resp, body := doHTTP(http.MethodDelete, messagesPath+"/"+original.ID, aliceToken, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("recall reply target status = %d: %s", resp.StatusCode, body)
	}
	wantQuote.Body = ""
	wantQuote.Recalled = true
	assertLatestQuote(wantQuote)
	if resp, body := doHTTP(http.MethodPost, messagesPath, bobToken, map[string]string{"body": "Đã hiểu", "reply_to_message_id": original.ID}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("reply to recalled target status = %d: %s", resp.StatusCode, body)
	}
	otherRequest, _, err := st.SendFriendRequest(ctx, bob, charlie.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.AcceptFriendRequest(ctx, charlie, otherRequest.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}
	if resp, body := doHTTP(http.MethodPost, "/api/friends/"+other.FriendshipID+"/messages", bobToken, map[string]string{"body": "Đã hiểu", "reply_to_message_id": reply.ID}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("reply across friendships status = %d: %s", resp.StatusCode, body)
	}
}

func BenchmarkHTTPFriendsLookupWarm(b *testing.B) {
	st, err := store.New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Bench Warm", store.SchoolLevelTHPT, 0, 0, "FRNDWRM1", 100, time.Time{})
	if err != nil {
		b.Fatal(err)
	}
	_, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "warm.alice",
		Name:       "Alice",
		Password:   "secret123",
	})
	if err != nil {
		b.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "warm.bob",
		Name:       "Bob",
		Password:   "secret123",
	})
	if err != nil {
		b.Fatal(err)
	}
	h := New(st, nil)
	b.Cleanup(h.Close)
	var tick atomic.Int64
	baseNano := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC).UnixNano()
	h.now = func() time.Time {
		return time.Unix(0, baseNano+tick.Add(1)*int64(2*time.Minute)).UTC()
	}
	routes := h.Routes()
	req := httptest.NewRequest(http.MethodGet, "/api/friends/lookup?code="+bob.FriendCode, nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)

	warmRec := httptest.NewRecorder()
	routes.ServeHTTP(warmRec, req)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm lookup status = %d", warmRec.Code)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkHTTPFriendsLookupParallel(b *testing.B) {
	st, err := store.New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Bench Par", store.SchoolLevelTHPT, 0, 0, "FRNDPAR1", 200, time.Time{})
	if err != nil {
		b.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "par.bob",
		Name:       "Bob",
		Password:   "secret123",
	})
	if err != nil {
		b.Fatal(err)
	}
	tokens := make([]string, 32)
	for i := range tokens {
		_, tok, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
			InviteCode: invite.Code,
			Username:   fmt.Sprintf("par.stu.%d", i),
			Name:       "Student",
			Password:   "secret123",
		})
		if err != nil {
			b.Fatal(err)
		}
		tokens[i] = tok
	}
	h := New(st, nil)
	b.Cleanup(h.Close)
	var tick atomic.Int64
	baseNano := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC).UnixNano()
	h.now = func() time.Time {
		return time.Unix(0, baseNano+tick.Add(1)*int64(2*time.Minute)).UTC()
	}
	routes := h.Routes()
	reqs := make([]*http.Request, len(tokens))
	for i, tok := range tokens {
		r := httptest.NewRequest(http.MethodGet, "/api/friends/lookup?code="+bob.FriendCode, nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		reqs[i] = r
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			b.Fatalf("warm parallel status = %d", rec.Code)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		idx := 0
		for pb.Next() {
			rec := httptest.NewRecorder()
			routes.ServeHTTP(rec, reqs[idx&31])
			if rec.Code != http.StatusOK {
				b.Fatalf("status = %d", rec.Code)
			}
			idx++
		}
	})
}

func BenchmarkHTTPFriendsSSESubscribePublish(b *testing.B) {
	hub := NewFriendHub()
	defer hub.Close()
	payload := friendMessageSSEPayload{
		Type:         "friend_message",
		FriendshipID: "frd_bench",
		Message:      store.FriendMessage{ID: "fmsg_bench", FriendshipID: "frd_bench", Body: "hello classmate"},
		CreatedAt:    "2026-12-08T12:00:00Z",
	}
	var uids [64]string
	for i := range uids {
		uids[i] = fmt.Sprintf("usr_sse_%d", i)
	}

	var drainBatch [maxSSECoalesceFrames]*FriendEvent
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		uid := uids[i&63]
		sub, _, _, _, _, err := hub.SubscribeStream(uid, "tok_bench", "")
		if err != nil {
			b.Fatal(err)
		}
		hub.PublishFriendMessage(uid, &payload)
		<-sub.Ready()
		drained, _ := sub.Drain(drainBatch[:0], maxSSECoalesceFrames)
		if len(drained) != 1 {
			b.Fatalf("drained = %d, want 1", len(drained))
		}
		drainBatch[0] = nil
		sub.Unsubscribe()
	}
}

func TestHTTPFriendsCrossMessageAndEvasionProfanity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, invite, err := st.CreateSchool(ctx, "THPT Evasion API", store.SchoolLevelTHPT, 0, 0, "EVAS01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "evas_a", Password: "password123", Name: "Evas A",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "evas_b", Password: "password123", Name: "Evas B",
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.SendFriendRequestWithMeta(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequestWithMeta(ctx, bob, pending.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	h := New(st, nil)
	h.now = func() time.Time { return now }
	t.Cleanup(h.Close)
	routes := h.Routes()

	postMsg := func(body string) *httptest.ResponseRecorder {
		now = now.Add(2 * time.Second)
		payload, _ := json.Marshal(map[string]string{"body": body})
		req := httptest.NewRequest(http.MethodPost, "/api/friends/"+pending.Entry.FriendshipID+"/messages", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}

	if rec := postMsg("\u2800"); rec.Code != http.StatusBadRequest {
		t.Fatalf("visually blank status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	for _, evade := range []string{"l🤡ồ🤡n", "(f)(u)(c)(k)", "đitj"} {
		rec := postMsg(evade)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("single evasion %q status = %d, want 422: %s", evade, rec.Code, rec.Body.String())
		}
		var errPayload codeErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errPayload); err != nil || errPayload.Code != "profanity_blocked" {
			t.Fatalf("unexpected error payload for %q: %+v err=%v", evade, errPayload, err)
		}
	}

	for _, piece := range []string{"l", "ồ"} {
		if rec := postMsg(piece); rec.Code != http.StatusCreated {
			t.Fatalf("fragment %q status = %d, want 201: %s", piece, rec.Code, rec.Body.String())
		}
	}
	if rec := postMsg("n"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("final split fragment status = %d, want 422: %s", rec.Code, rec.Body.String())
	}

	for _, benign := range []string{"đi", "ck"} {
		if rec := postMsg(benign); rec.Code != http.StatusCreated {
			t.Fatalf("benign %q status = %d, want 201: %s", benign, rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkHTTPListFriendMessagesAfterIDHit(b *testing.B) {
	st, err := store.New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT Bench Delta", store.SchoolLevelTHPT, 0, 0, "FRNDDLT1", 10, time.Time{})
	if err != nil {
		b.Fatal(err)
	}
	alice, aliceToken, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "delta.alice", Name: "Alice", Password: "secret123",
	})
	if err != nil {
		b.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "delta.bob", Name: "Bob", Password: "secret123",
	})
	if err != nil {
		b.Fatal(err)
	}
	pending, err := st.SendFriendRequestWithMeta(ctx, alice, bob.FriendCode)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := st.AcceptFriendRequestWithMeta(ctx, bob, pending.Entry.FriendshipID); err != nil {
		b.Fatal(err)
	}
	msg, err := st.SendFriendMessage(ctx, alice, pending.Entry.FriendshipID, "latest anchor message")
	if err != nil {
		b.Fatal(err)
	}

	h := New(st, nil)
	b.Cleanup(h.Close)
	routes := h.Routes()
	seedReq := httptest.NewRequest(http.MethodGet, "/api/friends/"+pending.Entry.FriendshipID+"/messages?limit=100", nil)
	seedReq.Header.Set("Authorization", "Bearer "+aliceToken)
	seedRec := httptest.NewRecorder()
	routes.ServeHTTP(seedRec, seedReq)
	if seedRec.Code != http.StatusOK {
		b.Fatalf("seed messages status = %d: %s", seedRec.Code, seedRec.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/friends/"+pending.Entry.FriendshipID+"/messages?limit=100&after_id="+msg.ID, nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)

	warmRec := httptest.NewRecorder()
	routes.ServeHTTP(warmRec, req)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm delta status = %d: %s", warmRec.Code, warmRec.Body.String())
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func TestHTTPJSONEncodersMatchStdlibMarshal(t *testing.T) {
	t.Parallel()
	prevScore := 18
	scoreDelta := -6
	payloads := []any{
		&store.FriendMessagesResult{
			Friendship: store.FriendEntry{
				FriendshipID: "fr_1", FriendCode: "FR-01", DisplayName: "Lan <Chi> & \"An\"", Status: "accepted",
				LastMessageBody: "a<b>c&d", LastMessageAt: "2026-12-10T01:00:00Z", CreatedAt: "2026-12-09T01:00:00Z", UpdatedAt: "2026-12-10T01:00:00Z",
			},
			Messages: []store.FriendMessage{
				{
					ID: "m1", FriendshipID: "fr_1", IsMine: true, SenderName: "An", Body: "hi <script>&",
					CreatedAt: "2026-12-10T01:00:00Z",
					Reactions: []store.FriendMessageReaction{{Emoji: "👍", Count: 2, ReactedByMe: true}},
					ReplyTo:   &store.FriendMessageReply{MessageID: "m0", SenderName: "Chi", Body: "q", Recalled: true},
				},
				{
					ID: "m2", FriendshipID: "fr_1", IsMine: false, SenderName: "Chi", Body: "",
					CreatedAt: "2026-12-10T01:01:00Z", Recalled: true, RecalledAt: "2026-12-10T01:02:00Z",
				},
			},
			HasMore: true,
		},
		&store.FriendMessagesResult{Messages: []store.FriendMessage{}},
		&store.FriendMessagesResult{},
		&[]store.FriendEntry{},
		([]store.FriendEntry)(nil),
		store.FriendMessageReactionResult{FriendshipID: "fr_1", MessageID: "m1", Reactions: []store.FriendMessageReaction{}},
		store.FriendMessageReactionResult{FriendshipID: "fr_1", MessageID: "m1", MyReaction: "👍"},
		[]store.Case{
			{
				ID: "cas_1", CaseCode: "KB-1", SchoolID: "sch_1", ReporterAnonCode: "AN-1", IsWitness: true,
				Category: "cyberbullying", ImminentDanger: true, Repeated: true, SleepOrSchoolFear: false,
				Lane: "red", Status: "new", AssignedTo: "cou_1", AssignedToName: "Co Linh", EscalatedToSchool: true,
				Description: "<img & test>", CreatedAt: "2026-12-10T00:00:00Z", UpdatedAt: "2026-12-10T00:00:00Z",
			},
		},
		([]store.Case)(nil),
		store.CaseDetail{
			Case:        store.Case{ID: "cas_1", CaseCode: "KB-1", SchoolID: "sch_1", ReporterAnonCode: "AN-1", Category: "other", Lane: "green", Status: "closed", ClosedAt: "2026-12-10T02:00:00Z", CreatedAt: "2026-12-10T00:00:00Z", UpdatedAt: "2026-12-10T02:00:00Z"},
			Messages:    []store.CaseMessage{{ID: "cm_1", CaseID: "cas_1", SenderRole: "counselor", Body: "ok", CreatedAt: "2026-12-10T01:00:00Z"}},
			Attachments: []store.CaseAttachment{{ID: "att_1", CaseID: "cas_1", SHA256Hash: "abc", MIMEType: "image/png", SensitiveUnder18: true, CreatedAt: "2026-12-10T01:00:00Z"}},
		},
		authResponse{User: store.User{ID: "u1", Role: "student", Status: "active"}, Token: "tok_1"},
		statusResponse{Status: "ok"},
		passcodeValidResponse{Valid: true},
		deletedCaseResponse{Status: "deleted", CaseID: "cas_1", CaseCode: "KB-1"},
		&ai.TurnResponse{
			SessionID:        "sess_1",
			Reply:            "reply <script>&\"test\"",
			Level:            ai.LevelRed,
			Flow:             "crisis",
			Turn:             2,
			MaxTurns:         10,
			TurnLimitReached: true,
			SuggestCounselor: true,
			CreateRedCase:    true,
			Hotline:          "111",
			BlockedBy:        "rule",
		},
		&ai.TurnResponse{
			SessionID: "sess_2",
			Level:     ai.LevelGreen,
			Reply:     "ok",
		},
		&ai.WHO5AnalysisResult{
			AssessmentID:       "who_1",
			Source:             "ai",
			Tone:               "gentle",
			Headline:           "head <1>&2",
			Summary:            "summary <1>&2",
			ChatOpener:         "open",
			SuggestCounselor:   true,
			PreviousTotalScore: &prevScore,
			PreviousCreatedAt:  "2026-12-09T00:00:00Z",
			ScoreDelta:         &scoreDelta,
		},
		&ai.WHO5AnalysisResult{
			AssessmentID: "who_2",
			Source:       "rule",
			Summary:      "ok",
		},
		&codeErrorResponse{Error: "rate limit exceeded", Code: "sending_too_fast"},
		&codeErrorResponse{Error: "bad request"},
		&WebPushPayload{
			Type:      "friend_message",
			Title:     "An",
			Body:      "hi <b>&\"",
			Tag:       "keben-friend-1",
			URL:       "/?tab=friends&thread=fr_1",
			ThreadID:  "fr_1",
			CaseID:    "cas_1",
			Urgent:    true,
			CreatedAt: "2026-12-10T00:00:00Z",
		},
		&WebPushPayload{Type: "ping", Title: "T", Body: "B"},
		&RedAlertPayload{
			CaseCode:  "KB-1",
			SchoolID:  "sch_1",
			Category:  "self_harm",
			Lane:      "red",
			SLADueAt:  "2026-12-10T01:00:00Z",
			CreatedAt: "2026-12-10T00:00:00Z",
		},
		&pushSubscriptionResponse{
			Status:   "subscribed",
			ID:       "sub_1",
			Endpoint: "https://fcm.googleapis.com/fcm/send/abc?a=1&b=2",
		},
	}

	for i, payload := range payloads {
		var fastBuf bytes.Buffer
		if err := marshalJSONWithNewline(&fastBuf, payload); err != nil {
			t.Fatalf("case %d marshalJSONWithNewline err: %v", i, err)
		}
		var stdBuf bytes.Buffer
		if err := jsonv2.MarshalWrite(&stdBuf, payload, jsonWriteOptsV1); err != nil {
			t.Fatalf("case %d std MarshalWrite err: %v", i, err)
		}
		_ = stdBuf.WriteByte('\n')
		if !bytes.Equal(fastBuf.Bytes(), stdBuf.Bytes()) {
			t.Fatalf("case %d mismatch:\nfast: %s\nstd:  %s", i, fastBuf.String(), stdBuf.String())
		}
	}
}
