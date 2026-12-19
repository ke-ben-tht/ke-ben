package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type apiFriendLookup struct {
	FriendCode   string `json:"friend_code"`
	DisplayName  string `json:"display_name"`
	Relation     string `json:"relation"`
	FriendshipID string `json:"friendship_id,omitempty"`
}

type apiFriendEntry struct {
	FriendshipID        string `json:"friendship_id"`
	FriendCode          string `json:"friend_code"`
	DisplayName         string `json:"display_name"`
	Status              string `json:"status"`
	Direction           string `json:"direction,omitempty"`
	LastMessageBody     string `json:"last_message_body,omitempty"`
	LastMessageAt       string `json:"last_message_at,omitempty"`
	LastMessageRecalled bool   `json:"last_message_recalled,omitempty"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

type apiFriendList struct {
	Friends []apiFriendEntry `json:"friends"`
}

type apiFriendMessageReaction struct {
	Emoji       string `json:"emoji"`
	Count       int    `json:"count"`
	ReactedByMe bool   `json:"reacted_by_me"`
}

type apiFriendMessageReply struct {
	MessageID  string `json:"message_id"`
	SenderName string `json:"sender_name"`
	Body       string `json:"body"`
	Recalled   bool   `json:"recalled,omitempty"`
}

type apiFriendMessage struct {
	ID           string                     `json:"id"`
	FriendshipID string                     `json:"friendship_id"`
	IsMine       bool                       `json:"is_mine"`
	SenderName   string                     `json:"sender_name"`
	Body         string                     `json:"body"`
	CreatedAt    string                     `json:"created_at"`
	Recalled     bool                       `json:"recalled,omitempty"`
	RecalledAt   string                     `json:"recalled_at,omitempty"`
	Reactions    []apiFriendMessageReaction `json:"reactions,omitempty"`
	ReplyTo      *apiFriendMessageReply     `json:"reply_to,omitempty"`
}

type apiFriendMessagesResult struct {
	Friendship apiFriendEntry     `json:"friendship"`
	Messages   []apiFriendMessage `json:"messages"`
	HasMore    bool               `json:"has_more"`
}

type apiFriendReactionResult struct {
	FriendshipID string                     `json:"friendship_id"`
	MessageID    string                     `json:"message_id"`
	MyReaction   string                     `json:"my_reaction,omitempty"`
	Reactions    []apiFriendMessageReaction `json:"reactions"`
}

type apiFriendSSEEvent struct {
	ID              string                     `json:"-"`
	Type            string                     `json:"type"`
	FriendshipID    string                     `json:"friendship_id,omitempty"`
	Action          string                     `json:"action,omitempty"`
	Message         *apiFriendMessage          `json:"message,omitempty"`
	MessageID       string                     `json:"message_id,omitempty"`
	Reactions       []apiFriendMessageReaction `json:"reactions,omitempty"`
	IsTyping        *bool                      `json:"is_typing,omitempty"`
	ExpiresInMS     int                        `json:"expires_in_ms,omitempty"`
	IsLatestMessage bool                       `json:"is_latest_message,omitempty"`
	RecalledAt      string                     `json:"recalled_at,omitempty"`
	CreatedAt       string                     `json:"created_at,omitempty"`
}

type friendSSEClient struct {
	cancel context.CancelFunc
	resp   *http.Response
	events chan apiFriendSSEEvent
	errCh  chan error
	closed chan struct{}
	once   sync.Once
}

func (e *e2eEnv) openFriendSSE(t *testing.T, token, lastEventID string) *friendSSEClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.BaseURL+"/api/friends/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("new friend SSE request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Accept-Encoding", "gzip")
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open friend SSE stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("friend SSE expected 200, got %d: %s", resp.StatusCode, string(raw))
	}
	if contentEncoding := resp.Header.Get("Content-Encoding"); contentEncoding != "" {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("friend SSE must bypass gzip, got Content-Encoding=%q", contentEncoding)
	}

	streamClient := &friendSSEClient{
		cancel: cancel,
		resp:   resp,
		events: make(chan apiFriendSSEEvent, 64),
		errCh:  make(chan error, 1),
		closed: make(chan struct{}),
	}
	connectedCh := make(chan struct{}, 1)

	go func() {
		defer close(streamClient.closed)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
		var eventID, eventType, dataLine string
		signaledConnect := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if dataLine != "" {
					var event apiFriendSSEEvent
					if err := json.Unmarshal([]byte(dataLine), &event); err == nil {
						if event.Type == "" {
							event.Type = eventType
						}
						event.ID = eventID
						select {
						case streamClient.events <- event:
						case <-ctx.Done():
							return
						}
					}
				}
				eventID = ""
				eventType = ""
				dataLine = ""
				continue
			}
			if strings.HasPrefix(line, ":") {
				if !signaledConnect && strings.Contains(line, "connected") {
					signaledConnect = true
					connectedCh <- struct{}{}
				}
				continue
			}
			if value, ok := strings.CutPrefix(line, "id:"); ok {
				eventID = strings.TrimSpace(value)
			} else if value, ok := strings.CutPrefix(line, "event:"); ok {
				eventType = strings.TrimSpace(value)
			} else if value, ok := strings.CutPrefix(line, "data:"); ok {
				dataLine = strings.TrimSpace(value)
			}
		}
		if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
			streamClient.errCh <- err
		}
	}()

	select {
	case <-connectedCh:
	case err := <-streamClient.errCh:
		streamClient.Close()
		t.Fatalf("friend SSE read error before connected: %v", err)
	case <-time.After(5 * time.Second):
		streamClient.Close()
		t.Fatalf("timed out waiting for friend SSE ': connected'")
	}

	t.Cleanup(streamClient.Close)
	return streamClient
}

func (s *friendSSEClient) Close() {
	s.once.Do(func() {
		s.cancel()
		_ = s.resp.Body.Close()
		select {
		case <-s.closed:
		case <-time.After(2 * time.Second):
		}
	})
}

func (s *friendSSEClient) WaitClosed(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case <-s.closed:
		return
	case <-time.After(timeout):
		t.Fatalf("timed out after %v waiting for friend SSE stream to close", timeout)
	}
}

func (s *friendSSEClient) WaitEvent(t *testing.T, timeout time.Duration, pred func(apiFriendSSEEvent) bool) apiFriendSSEEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-s.events:
			if pred == nil || pred(ev) {
				return ev
			}
		case err := <-s.errCh:
			t.Fatalf("friend SSE stream error: %v", err)
		case <-s.closed:
			for {
				select {
				case ev := <-s.events:
					if pred == nil || pred(ev) {
						return ev
					}
				default:
					t.Fatalf("friend SSE stream closed before receiving matching event")
				}
			}
		case <-deadline:
			t.Fatalf("timed out after %v waiting for friend SSE event", timeout)
		}
	}
}

func (s *friendSSEClient) AssertNoEvent(t *testing.T, wait time.Duration, pred func(apiFriendSSEEvent) bool) {
	t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case ev := <-s.events:
			if pred == nil || pred(ev) {
				t.Fatalf("unexpected friend SSE event received: %+v", ev)
			}
		case <-s.closed:
			for {
				select {
				case ev := <-s.events:
					if pred == nil || pred(ev) {
						t.Fatalf("unexpected friend SSE event received before close: %+v", ev)
					}
				default:
					return
				}
			}
		case <-deadline:
			return
		}
	}
}

func TestFriendsAndDirectChat(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Ban Be", "thpt", "BANBE111", 0, 0)
	counselor := env.CLIAddStaff(t, "c_banbe", "pass1234", school.School.ID, "TVV", true)
	counselorAuth := env.login(t, counselor.User.Username, "pass1234")

	alice := env.registerStudent(t, school.InviteCode.Code, "e2e_alice", "pass1234", "An")
	bob := env.registerStudent(t, school.InviteCode.Code, "e2e_bob", "pass1234", "Binh")
	charlie := env.registerStudent(t, school.InviteCode.Code, "e2e_charlie", "pass1234", "Chi")

	var meAlice apiUser
	status, raw := env.doJSON(t, http.MethodGet, "/api/me", alice.Token, "", nil, &meAlice)
	assertStatus(t, status, http.StatusOK, raw, "GET /api/me alice")
	if !strings.HasPrefix(meAlice.FriendCode, "FR-") || meAlice.FriendCode == meAlice.AnonCode || meAlice.FriendCode == bob.User.FriendCode {
		t.Fatalf("unexpected friend_code on /api/me: alice=%+v bob=%+v", meAlice, bob.User)
	}

	reported := env.createCase(t, alice.Token, createCaseRequest{
		Category:    "other",
		Description: "Verify anonymous case does not expose friend_code",
	})
	_, caseDetailRaw := env.doJSON(t, http.MethodGet, "/api/counselor/cases/"+reported.ID, counselorAuth.Token, "", nil, nil)
	if strings.Contains(string(caseDetailRaw), meAlice.FriendCode) {
		t.Fatalf("counselor case detail leaked student friend_code: %s", string(caseDetailRaw))
	}

	status, raw = env.doJSON(t, http.MethodGet, "/api/friends", counselorAuth.Token, "", nil, nil)
	assertStatus(t, status, http.StatusForbidden, raw, "counselor GET /api/friends")

	var lookup apiFriendLookup
	status, raw = env.doJSON(t, http.MethodGet, "/api/friends/lookup?code=keben://friend/"+strings.ToLower(bob.User.FriendCode), alice.Token, "", nil, &lookup)
	assertStatus(t, status, http.StatusOK, raw, "alice lookup bob")
	if lookup.Relation != "none" || lookup.DisplayName != "Binh" || lookup.FriendCode != bob.User.FriendCode {
		t.Fatalf("unexpected lookup result: %+v", lookup)
	}
	assertNoIdentityLeak(t, raw, "friend lookup", bob.User.ID, bob.User.AnonCode, bob.User.Username)

	var pending apiFriendEntry
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/requests", alice.Token, "", map[string]string{"friend_code": bob.User.FriendCode}, &pending)
	assertStatus(t, status, http.StatusCreated, raw, "alice request bob")
	if pending.Status != "pending" || pending.Direction != "outgoing" {
		t.Fatalf("unexpected pending friendship: %+v", pending)
	}

	var bobFriends apiFriendList
	status, raw = env.doJSON(t, http.MethodGet, "/api/friends", bob.Token, "", nil, &bobFriends)
	assertStatus(t, status, http.StatusOK, raw, "bob list friends")
	if len(bobFriends.Friends) != 1 || bobFriends.Friends[0].Direction != "incoming" {
		t.Fatalf("expected 1 incoming request for bob, got %+v", bobFriends.Friends)
	}

	var accepted apiFriendEntry
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+pending.FriendshipID+"/accept", bob.Token, "", nil, &accepted)
	assertStatus(t, status, http.StatusOK, raw, "bob accept alice")
	if accepted.Status != "accepted" || accepted.Direction != "" {
		t.Fatalf("unexpected accepted friendship: %+v", accepted)
	}

	var aliceMessage apiFriendMessage
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", alice.Token, "", map[string]string{"body": "Chào Bình!"}, &aliceMessage)
	assertStatus(t, status, http.StatusCreated, raw, "alice send message")
	if !aliceMessage.IsMine || aliceMessage.SenderName != "An" {
		t.Fatalf("unexpected alice message: %+v", aliceMessage)
	}

	var bobMessage apiFriendMessage
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, "", map[string]string{"body": "Chào An nha"}, &bobMessage)
	assertStatus(t, status, http.StatusCreated, raw, "bob send message")

	var thread apiFriendMessagesResult
	status, raw = env.doJSON(t, http.MethodGet, "/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, "", nil, &thread)
	assertStatus(t, status, http.StatusOK, raw, "bob read messages")
	if len(thread.Messages) != 2 || thread.Messages[0].Body != "Chào Bình!" || thread.Messages[0].IsMine || !thread.Messages[1].IsMine {
		t.Fatalf("unexpected thread for bob: %+v", thread)
	}

	status, raw = env.doJSON(t, http.MethodGet, "/api/friends/"+accepted.FriendshipID+"/messages", charlie.Token, "", nil, nil)
	assertStatus(t, status, http.StatusNotFound, raw, "charlie read alice-bob messages")

	status, raw = env.doJSON(t, http.MethodDelete, "/api/friends/"+accepted.FriendshipID, bob.Token, "", nil, nil)
	assertStatus(t, status, http.StatusOK, raw, "bob delete friendship")

	status, raw = env.doJSON(t, http.MethodGet, "/api/friends/"+accepted.FriendshipID+"/messages", alice.Token, "", nil, nil)
	assertStatus(t, status, http.StatusNotFound, raw, "alice read deleted friendship messages")
}

func TestFriendsReactionsProfanityTypingAndSSE(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Ban Be SSE", "thpt", "BANBESSE", 0, 0)
	alice := env.registerStudent(t, school.InviteCode.Code, "e2e_sse_alice", "pass1234", "An")
	bob := env.registerStudent(t, school.InviteCode.Code, "e2e_sse_bob", "pass1234", "Binh")

	var pending apiFriendEntry
	status, raw := env.doJSON(t, http.MethodPost, "/api/friends/requests", alice.Token, "", map[string]string{"friend_code": bob.User.FriendCode}, &pending)
	assertStatus(t, status, http.StatusCreated, raw, "alice request bob")

	var accepted apiFriendEntry
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+pending.FriendshipID+"/accept", bob.Token, "", nil, &accepted)
	assertStatus(t, status, http.StatusOK, raw, "bob accept alice")

	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", alice.Token, "", map[string]string{"body": "địt mẹ mày"}, nil)
	assertStatus(t, status, http.StatusUnprocessableEntity, raw, "profanity blocked")
	var profanityErr struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(raw, &profanityErr); err != nil {
		t.Fatalf("unmarshal profanity error %s: %v", string(raw), err)
	}
	if profanityErr.Code != "profanity_blocked" {
		t.Fatalf("expected code=profanity_blocked, got %+v", profanityErr)
	}

	bobStream := env.openFriendSSE(t, bob.Token, "")
	defer bobStream.Close()

	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/typing", alice.Token, "", map[string]bool{"is_typing": true}, nil)
	assertStatus(t, status, http.StatusNoContent, raw, "alice typing true")
	typingEvent := bobStream.WaitEvent(t, 5*time.Second, func(event apiFriendSSEEvent) bool {
		return event.Type == "friend_typing" && event.FriendshipID == accepted.FriendshipID
	})
	if typingEvent.IsTyping == nil || !*typingEvent.IsTyping || typingEvent.ExpiresInMS <= 0 {
		t.Fatalf("unexpected friend_typing SSE event: %+v", typingEvent)
	}

	var firstMessage apiFriendMessage
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", alice.Token, "", map[string]string{"body": "Chào Bình SSE"}, &firstMessage)
	assertStatus(t, status, http.StatusCreated, raw, "alice send clean message")
	messageEvent := bobStream.WaitEvent(t, 5*time.Second, func(event apiFriendSSEEvent) bool {
		return event.Type == "friend_message" && event.Message != nil && event.Message.ID == firstMessage.ID
	})
	if messageEvent.Message.IsMine || messageEvent.Message.Body != "Chào Bình SSE" {
		t.Fatalf("unexpected friend_message SSE event: %+v", messageEvent)
	}

	var reactionResult apiFriendReactionResult
	status, raw = env.doJSON(t, http.MethodPut, "/api/friends/"+accepted.FriendshipID+"/messages/"+firstMessage.ID+"/reaction", bob.Token, "", map[string]string{"emoji": "👍"}, &reactionResult)
	assertStatus(t, status, http.StatusOK, raw, "bob toggle reaction")
	if reactionResult.MyReaction != "👍" || len(reactionResult.Reactions) != 1 || reactionResult.Reactions[0].Count != 1 || !reactionResult.Reactions[0].ReactedByMe {
		t.Fatalf("unexpected reaction result: %+v", reactionResult)
	}

	doConditionalGET := func(path, token, ifNoneMatch string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, env.BaseURL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		resp, err := env.httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, body
	}

	friendsResp, _ := doConditionalGET("/api/friends", bob.Token, "")
	friendsETag := friendsResp.Header.Get("ETag")
	if friendsResp.StatusCode != http.StatusOK || friendsETag == "" {
		t.Fatalf("GET /api/friends status=%d ETag=%q", friendsResp.StatusCode, friendsETag)
	}
	friends304Resp, friends304Body := doConditionalGET("/api/friends", bob.Token, friendsETag)
	if friends304Resp.StatusCode != http.StatusNotModified || len(friends304Body) != 0 {
		t.Fatalf("conditional GET /api/friends status=%d len=%d, want 304/0", friends304Resp.StatusCode, len(friends304Body))
	}

	msgsResp, msgsBody := doConditionalGET("/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, "")
	msgsETag := msgsResp.Header.Get("ETag")
	if msgsResp.StatusCode != http.StatusOK || msgsETag == "" {
		t.Fatalf("GET messages status=%d ETag=%q", msgsResp.StatusCode, msgsETag)
	}
	var readback apiFriendMessagesResult
	if err := json.Unmarshal(msgsBody, &readback); err != nil {
		t.Fatal(err)
	}
	if len(readback.Messages) != 1 || len(readback.Messages[0].Reactions) != 1 || readback.Messages[0].Reactions[0].Emoji != "👍" {
		t.Fatalf("expected reaction on readback, got %+v", readback)
	}
	msgs304Resp, msgs304Body := doConditionalGET("/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, msgsETag)
	if msgs304Resp.StatusCode != http.StatusNotModified || len(msgs304Body) != 0 {
		t.Fatalf("conditional GET messages status=%d len=%d, want 304/0", msgs304Resp.StatusCode, len(msgs304Body))
	}

	var secondMessage apiFriendMessage
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", alice.Token, "", map[string]string{"body": "Tin delta mới"}, &secondMessage)
	assertStatus(t, status, http.StatusCreated, raw, "alice send second message")

	var delta apiFriendMessagesResult
	status, raw = env.doJSON(t, http.MethodGet, "/api/friends/"+accepted.FriendshipID+"/messages?after_id="+firstMessage.ID, bob.Token, "", nil, &delta)
	assertStatus(t, status, http.StatusOK, raw, "bob delta sync after_id")
	if len(delta.Messages) != 1 || delta.Messages[0].ID != secondMessage.ID || delta.HasMore {
		t.Fatalf("unexpected delta sync result: %+v", delta)
	}

	status, raw = env.doJSON(t, http.MethodDelete, "/api/friends/"+accepted.FriendshipID+"/messages/"+secondMessage.ID, bob.Token, "", nil, nil)
	assertStatus(t, status, http.StatusForbidden, raw, "bob recall alice message forbidden")

	var recalledMsg apiFriendMessage
	status, raw = env.doJSON(t, http.MethodDelete, "/api/friends/"+accepted.FriendshipID+"/messages/"+secondMessage.ID, alice.Token, "", nil, &recalledMsg)
	assertStatus(t, status, http.StatusOK, raw, "alice recall msg2")
	if !recalledMsg.Recalled || recalledMsg.Body != "" || recalledMsg.RecalledAt == "" {
		t.Fatalf("unexpected recalled message: %+v", recalledMsg)
	}
	recallEvent := bobStream.WaitEvent(t, 5*time.Second, func(event apiFriendSSEEvent) bool {
		return event.Type == "friend_message_recalled" && event.MessageID == secondMessage.ID
	})
	if !recallEvent.IsLatestMessage || recallEvent.Message == nil || !recallEvent.Message.Recalled || recallEvent.Message.Body != "" {
		t.Fatalf("unexpected friend_message_recalled SSE event: %+v", recallEvent)
	}

	status, raw = env.doJSON(t, http.MethodPut, "/api/friends/"+accepted.FriendshipID+"/messages/"+secondMessage.ID+"/reaction", bob.Token, "", map[string]string{"emoji": "👍"}, nil)
	assertStatus(t, status, http.StatusConflict, raw, "react to recalled message conflict")

	var bobListAfterRecall apiFriendList
	status, raw = env.doJSON(t, http.MethodGet, "/api/friends", bob.Token, "", nil, &bobListAfterRecall)
	assertStatus(t, status, http.StatusOK, raw, "bob list friends after recall")
	if len(bobListAfterRecall.Friends) != 1 || !bobListAfterRecall.Friends[0].LastMessageRecalled || bobListAfterRecall.Friends[0].LastMessageBody != "" {
		t.Fatalf("unexpected friends list after recall: %+v", bobListAfterRecall.Friends)
	}

	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, "", map[string]string{"body": "l🤡ồ🤡n"}, nil)
	assertStatus(t, status, http.StatusUnprocessableEntity, raw, "emoji obfuscated profanity blocked")
	for _, piece := range []string{"l", "ồ"} {
		status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, "", map[string]string{"body": piece}, nil)
		assertStatus(t, status, http.StatusCreated, raw, "split fragment setup")
	}
	status, raw = env.doJSON(t, http.MethodPost, "/api/friends/"+accepted.FriendshipID+"/messages", bob.Token, "", map[string]string{"body": "n"}, nil)
	assertStatus(t, status, http.StatusUnprocessableEntity, raw, "cross-message split profanity blocked")
}

func TestFriendsMessageRepliesAndLastEventIDReplay(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Reply SSE", "thpt", "REPLY111", 0, 0)
	alice := env.registerStudent(t, school.InviteCode.Code, "e2e_reply_alice", "pass1234", "An")
	bob := env.registerStudent(t, school.InviteCode.Code, "e2e_reply_bob", "pass1234", "Binh")
	charlie := env.registerStudent(t, school.InviteCode.Code, "e2e_reply_charlie", "pass1234", "Chi")

	var pendingBob apiFriendEntry
	statusCode, rawBody := env.doJSON(t, http.MethodPost, "/api/friends/requests", alice.Token, "", map[string]string{"friend_code": bob.User.FriendCode}, &pendingBob)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "alice request bob")
	var aliceBob apiFriendEntry
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+pendingBob.FriendshipID+"/accept", bob.Token, "", nil, &aliceBob)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "bob accept alice")

	var pendingCharlie apiFriendEntry
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/requests", alice.Token, "", map[string]string{"friend_code": charlie.User.FriendCode}, &pendingCharlie)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "alice request charlie")
	var aliceCharlie apiFriendEntry
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+pendingCharlie.FriendshipID+"/accept", charlie.Token, "", nil, &aliceCharlie)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "charlie accept alice")

	var charlieMessage apiFriendMessage
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+aliceCharlie.FriendshipID+"/messages", charlie.Token, "", map[string]string{
		"body": "Tin trong phong khac",
	}, &charlieMessage)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "charlie send message in other friendship")

	bobStream := env.openFriendSSE(t, bob.Token, "")
	defer bobStream.Close()

	var parentMessage apiFriendMessage
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+aliceBob.FriendshipID+"/messages", bob.Token, "", map[string]string{
		"body": "Tin goc can tra loi",
	}, &parentMessage)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "bob send parent message")
	_ = bobStream.WaitEvent(t, 5*time.Second, func(event apiFriendSSEEvent) bool {
		return event.Type == "friend_message" && event.Message != nil && event.Message.ID == parentMessage.ID
	})

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+aliceBob.FriendshipID+"/messages", alice.Token, "", map[string]string{
		"body":                "Tra loi cheo phong",
		"reply_to_message_id": charlieMessage.ID,
	}, nil)
	assertStatus(t, statusCode, http.StatusBadRequest, rawBody, "cross-friendship reply rejected")
	if !strings.Contains(string(rawBody), "reply target unavailable") {
		t.Fatalf("expected 'reply target unavailable', got: %s", string(rawBody))
	}

	var replyMessage apiFriendMessage
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+aliceBob.FriendshipID+"/messages", alice.Token, "", map[string]string{
		"body":                "Minh da doc tin goc",
		"reply_to_message_id": parentMessage.ID,
	}, &replyMessage)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "alice reply to bob parent message")
	if replyMessage.ReplyTo == nil ||
		replyMessage.ReplyTo.MessageID != parentMessage.ID ||
		replyMessage.ReplyTo.SenderName != "Binh" ||
		replyMessage.ReplyTo.Body != parentMessage.Body ||
		replyMessage.ReplyTo.Recalled {
		t.Fatalf("unexpected reply_to on POST response: %+v", replyMessage)
	}

	replyEvent := bobStream.WaitEvent(t, 5*time.Second, func(event apiFriendSSEEvent) bool {
		return event.Type == "friend_message" && event.Message != nil && event.Message.ID == replyMessage.ID
	})
	if replyEvent.Message.ReplyTo == nil ||
		replyEvent.Message.ReplyTo.MessageID != parentMessage.ID ||
		replyEvent.Message.ReplyTo.Body != parentMessage.Body ||
		replyEvent.Message.ReplyTo.Recalled {
		t.Fatalf("unexpected reply_to on SSE friend_message: %+v", replyEvent.Message)
	}

	var threadBeforeRecall apiFriendMessagesResult
	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/friends/"+aliceBob.FriendshipID+"/messages", bob.Token, "", nil, &threadBeforeRecall)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "bob list messages with reply")
	var persistedReply *apiFriendMessage
	for idx := range threadBeforeRecall.Messages {
		if threadBeforeRecall.Messages[idx].ID == replyMessage.ID {
			persistedReply = &threadBeforeRecall.Messages[idx]
			break
		}
	}
	if persistedReply == nil || persistedReply.ReplyTo == nil ||
		persistedReply.ReplyTo.MessageID != parentMessage.ID ||
		persistedReply.ReplyTo.Body != parentMessage.Body ||
		persistedReply.ReplyTo.Recalled {
		t.Fatalf("reply_to did not persist in GET messages: %+v", threadBeforeRecall.Messages)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/friends/"+aliceBob.FriendshipID+"/messages/"+parentMessage.ID, bob.Token, "", nil, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "bob recall parent message")
	recallEvent := bobStream.WaitEvent(t, 5*time.Second, func(event apiFriendSSEEvent) bool {
		return event.Type == "friend_message_recalled" && event.MessageID == parentMessage.ID
	})
	if recallEvent.ID == "" {
		t.Fatalf("expected non-empty SSE event id on friend_message_recalled: %+v", recallEvent)
	}

	var threadAfterRecall apiFriendMessagesResult
	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/friends/"+aliceBob.FriendshipID+"/messages", alice.Token, "", nil, &threadAfterRecall)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "alice list messages after parent recall")
	if strings.Contains(string(rawBody), parentMessage.Body) {
		t.Fatalf("recalled parent message body leaked in GET messages: %s", string(rawBody))
	}
	var maskedReply *apiFriendMessage
	for idx := range threadAfterRecall.Messages {
		if threadAfterRecall.Messages[idx].ID == replyMessage.ID {
			maskedReply = &threadAfterRecall.Messages[idx]
			break
		}
	}
	if maskedReply == nil || maskedReply.ReplyTo == nil ||
		maskedReply.ReplyTo.MessageID != parentMessage.ID ||
		!maskedReply.ReplyTo.Recalled ||
		maskedReply.ReplyTo.Body != "" {
		t.Fatalf("expected masked recalled reply_to, got: %+v", maskedReply)
	}

	bobStream.Close()

	var missedFirst apiFriendMessage
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+aliceBob.FriendshipID+"/messages", alice.Token, "", map[string]string{
		"body": "Tin bo lo thu nhat",
	}, &missedFirst)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "alice send missed message 1")

	var missedSecond apiFriendMessage
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/friends/"+aliceBob.FriendshipID+"/messages", alice.Token, "", map[string]string{
		"body": "Tin bo lo thu hai",
	}, &missedSecond)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "alice send missed message 2")

	replayedStream := env.openFriendSSE(t, bob.Token, recallEvent.ID)
	defer replayedStream.Close()

	firstReplayed := replayedStream.WaitEvent(t, 5*time.Second, nil)
	if firstReplayed.Type != "friend_message" || firstReplayed.Message == nil ||
		firstReplayed.Message.ID != missedFirst.ID || firstReplayed.Message.Body != missedFirst.Body {
		t.Fatalf("unexpected first replayed event: %+v", firstReplayed)
	}
	secondReplayed := replayedStream.WaitEvent(t, 5*time.Second, nil)
	if secondReplayed.Type != "friend_message" || secondReplayed.Message == nil ||
		secondReplayed.Message.ID != missedSecond.ID || secondReplayed.Message.Body != missedSecond.Body {
		t.Fatalf("unexpected second replayed event: %+v", secondReplayed)
	}
}
