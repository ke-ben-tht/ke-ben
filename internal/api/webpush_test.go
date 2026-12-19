package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/hkdf"

	"keben/internal/store"
)

func decryptWebPushRFC8291ForTest(t *testing.T, uaPriv *ecdh.PrivateKey, authSecret, wire []byte) []byte {
	t.Helper()
	if len(wire) < 86 {
		t.Fatalf("wire length = %d, want >= 86", len(wire))
	}
	salt := wire[:16]
	rs := binary.BigEndian.Uint32(wire[16:20])
	if rs != webPushRecordSize {
		t.Fatalf("record size = %d, want %d", rs, webPushRecordSize)
	}
	idLen := int(wire[20])
	if idLen != 65 || len(wire) < 21+idLen+17 {
		t.Fatalf("invalid header idlen=%d len=%d", idLen, len(wire))
	}
	asPubRaw := wire[21 : 21+idLen]
	ciphertext := wire[21+idLen:]

	asPub, err := ecdh.P256().NewPublicKey(asPubRaw)
	if err != nil {
		t.Fatalf("parse server ephemeral pub: %v", err)
	}
	shared, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatalf("ecdh: %v", err)
	}

	uaPubRaw := uaPriv.PublicKey().Bytes()
	keyInfo := make([]byte, 0, len(webPushAuthInfoPrefix)+len(uaPubRaw)+len(asPubRaw))
	keyInfo = append(keyInfo, webPushAuthInfoPrefix...)
	keyInfo = append(keyInfo, uaPubRaw...)
	keyInfo = append(keyInfo, asPubRaw...)

	ikm := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, authSecret, keyInfo), ikm); err != nil {
		t.Fatal(err)
	}
	cek := make([]byte, 16)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt, webPushCEKInfo), cek); err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt, webPushNonceInfo), nonce); err != nil {
		t.Fatal(err)
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	padded, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("gcm.Open: %v", err)
	}
	if len(padded) == 0 || padded[len(padded)-1] != 0x02 {
		t.Fatalf("missing 0x02 delimiter in decrypted payload: %x", padded)
	}
	return padded[:len(padded)-1]
}

func TestWebPushEncryptionAndVAPIDSignature(t *testing.T) {
	t.Parallel()
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatal(err)
	}
	plaintext := []byte(`{"title":"Minh Anh","body":"Chào cậu nha"}`)
	wire, err := encryptWebPushPayload(
		base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(authSecret),
		plaintext,
	)
	if err != nil {
		t.Fatalf("encryptWebPushPayload: %v", err)
	}
	decrypted := decryptWebPushRFC8291ForTest(t, uaPriv, authSecret, wire)
	if !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("decrypted mismatch: got %q, want %q", decrypted, plaintext)
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubRaw := make([]byte, 65)
	pubRaw[0] = 0x04
	priv.X.FillBytes(pubRaw[1:33])
	priv.Y.FillBytes(pubRaw[33:65])
	privRaw := make([]byte, 32)
	priv.D.FillBytes(privRaw)

	keys, err := parseVAPIDKeyPair(
		base64.RawURLEncoding.EncodeToString(pubRaw),
		base64.RawURLEncoding.EncodeToString(privRaw),
		"",
	)
	if err != nil {
		t.Fatalf("parseVAPIDKeyPair: %v", err)
	}
	header, err := signVAPIDAuthHeader("https://fcm.googleapis.com/fcm/send/abc", keys, time.Unix(1700000000, 0).UTC())
	if err != nil {
		t.Fatalf("signVAPIDAuthHeader: %v", err)
	}
	if !strings.HasPrefix(header, "vapid t=") || !strings.Contains(header, ", k="+keys.publicKeyB64) {
		t.Fatalf("unexpected vapid header: %q", header)
	}
	tPart := strings.TrimPrefix(strings.Split(header, ", k=")[0], "vapid t=")
	segments := strings.Split(tPart, ".")
	if len(segments) != 3 {
		t.Fatalf("invalid JWT parts: %d", len(segments))
	}
	sigBytes, err := decodeBase64Flexible(segments[2])
	if err != nil || len(sigBytes) != 64 {
		t.Fatalf("invalid ES256 sig length: len=%d err=%v", len(sigBytes), err)
	}
	digest := sha256.Sum256([]byte(segments[0] + "." + segments[1]))
	r := new(big.Int).SetBytes(sigBytes[:32])
	s := new(big.Int).SetBytes(sigBytes[32:])
	if !ecdsa.Verify(&priv.PublicKey, digest[:], r, s) {
		t.Fatal("VAPID ES256 signature failed verification")
	}
}

func TestValidatePushEndpointSecurity(t *testing.T) {
	rejected := []string{
		"",
		"http://fcm.googleapis.com/fcm/send/abc",
		"https://127.0.0.1/push",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.5/push",
		"https://user:pass@fcm.googleapis.com/fcm/send/abc",
		"https://fcm.googleapis.com/fcm/send/abc#frag",
		"https://localhost/push",
		"https://example.com/push",
		"https://evil-fcm.googleapis.com/fcm/send/abc",
		"https://fcm.googleapis.com.evil.com/fcm/send/abc",
		"https://fcm.googleapis.com:8443/fcm/send/abc",
		"https://8.8.8.8/push",
		"https://push.apple.com/abc",
	}
	for _, raw := range rejected {
		if _, err := validatePushEndpoint(raw, false); err == nil {
			t.Fatalf("expected endpoint %q to be rejected", raw)
		}
	}
	allowed := []string{
		"https://fcm.googleapis.com/fcm/send/test123",
		"https://fcm.googleapis.com:443/fcm/send/test123",
		"https://android.googleapis.com/gcm/send/test123",
		"https://updates.push.services.mozilla.com/wpush/v2/test123",
		"https://web.push.apple.com/test123",
		"https://api.sandbox.push.apple.com/test123",
		"https://wns2-bl2p.notify.windows.com/w/?token=abc",
		"https://eu.push.opera.com/test123",
		"https://ap.push.samsungosp.com/test123",
	}
	for _, raw := range allowed {
		if got, err := validatePushEndpoint(raw, false); err != nil || got == "" {
			t.Fatalf("expected allowed provider endpoint %q to pass, got err=%v", raw, err)
		}
	}

	t.Setenv("WEBPUSH_ALLOWED_HOSTS", "push.school.vn,*.push.edu.vn,*.com")
	if _, err := validatePushEndpoint("https://push.school.vn/send", false); err != nil {
		t.Fatalf("expected WEBPUSH_ALLOWED_HOSTS exact host to pass, got %v", err)
	}
	if _, err := validatePushEndpoint("https://region.push.edu.vn/send", false); err != nil {
		t.Fatalf("expected WEBPUSH_ALLOWED_HOSTS wildcard host to pass, got %v", err)
	}
	if _, err := validatePushEndpoint("https://anything.com/send", false); err == nil {
		t.Fatal("expected single-label TLD wildcard *.com to be ignored")
	}

	parsedUpper, err := url.Parse("HTTPS://FCM.GOOGLEAPIS.COM/fcm/send/abc")
	if err != nil {
		t.Fatal(err)
	}
	origin, err := pushEndpointOrigin(parsedUpper)
	if err != nil || origin != "https://fcm.googleapis.com" {
		t.Fatalf("pushEndpointOrigin(uppercase) = (%q, %v), want https://fcm.googleapis.com", origin, err)
	}
	siteLocalAddr := netip.MustParseAddr("fec0::1")
	if !isBlockedWebhookAddr(siteLocalAddr) || !isBlockedPushAddr(siteLocalAddr, false) {
		t.Fatal("expected deprecated IPv6 site-local fec0::1 to be blocked")
	}
}

func TestPushDeliveryDiscreetPrivacyAndExpiredCleanup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, invite, err := st.CreateSchool(ctx, "THPT Push Test", store.SchoolLevelTHPT, 0, 0, "PUSHTST1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stuA, tokenA, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student_a",
		Password:   "Pass123!",
		Name:       "Minh Anh",
	})
	if err != nil {
		t.Fatal(err)
	}
	stuB, tokenB, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student_b",
		Password:   "Pass123!",
		Name:       "Lan Chi",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "counselor_push", "Cô Hoa", "Pass123!", store.RoleCounselor, school.ID); err != nil {
		t.Fatal(err)
	}
	_, tokenCounselor, err := st.Login(ctx, "counselor_push", "Pass123!")
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(h.Close)
	h.webPush.setHTTPClientForTest(http.DefaultClient, true)

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = io.ReadFull(rand.Reader, authSecret)

	type capturedPush struct {
		path    string
		payload WebPushPayload
	}
	var mu sync.Mutex
	var captured []capturedPush
	var returnGone bool

	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gone := returnGone
		mu.Unlock()
		if gone {
			w.WriteHeader(http.StatusGone)
			return
		}
		plain := decryptWebPushRFC8291ForTest(t, uaPriv, authSecret, body)
		var p WebPushPayload
		if err := json.Unmarshal(plain, &p); err != nil {
			t.Fatalf("unmarshal decrypted push payload: %v", err)
		}
		mu.Lock()
		captured = append(captured, capturedPush{path: r.URL.Path, payload: p})
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer pushSrv.Close()

	apiSrv := httptest.NewServer(h.Routes())
	defer apiSrv.Close()

	reqKey, _ := http.NewRequest(http.MethodGet, apiSrv.URL+"/api/push/vapid-public-key", nil)
	reqKey.Header.Set("Authorization", "Bearer "+tokenB)
	respKey, err := http.DefaultClient.Do(reqKey)
	if err != nil || respKey.StatusCode != http.StatusOK {
		t.Fatalf("GET vapid key failed: err=%v status=%v", err, respKey)
	}
	respKey.Body.Close()

	subPayload, _ := json.Marshal(map[string]any{
		"endpoint": pushSrv.URL + "/sub/b",
		"keys": map[string]string{
			"p256dh": base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
			"auth":   base64.RawURLEncoding.EncodeToString(authSecret),
		},
	})
	reqSub, _ := http.NewRequest(http.MethodPost, apiSrv.URL+"/api/push/subscriptions", bytes.NewReader(subPayload))
	reqSub.Header.Set("Authorization", "Bearer "+tokenB)
	reqSub.Header.Set("Content-Type", "application/json")
	respSub, err := http.DefaultClient.Do(reqSub)
	if err != nil || respSub.StatusCode != http.StatusOK {
		t.Fatalf("POST subscription failed: err=%v status=%v", err, respSub)
	}
	respSub.Body.Close()

	reqFriend, _, err := st.SendFriendRequest(ctx, stuA, stuB.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequest(ctx, stuB, reqFriend.FriendshipID); err != nil {
		t.Fatal(err)
	}

	msgBody, _ := json.Marshal(map[string]string{"body": "Cậu ăn cơm chưa?"})
	sendReq, _ := http.NewRequest(http.MethodPost, apiSrv.URL+"/api/friends/"+reqFriend.FriendshipID+"/messages", bytes.NewReader(msgBody))
	sendReq.Header.Set("Authorization", "Bearer "+tokenA)
	sendReq.Header.Set("Content-Type", "application/json")
	sendResp, err := http.DefaultClient.Do(sendReq)
	if err != nil || sendResp.StatusCode != http.StatusCreated {
		t.Fatalf("sendFriendMessage failed: err=%v status=%v", err, sendResp)
	}
	sendResp.Body.Close()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(captured)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(captured) != 1 {
		mu.Unlock()
		t.Fatalf("captured push count = %d, want 1", len(captured))
	}
	first := captured[0].payload
	captured = nil
	mu.Unlock()
	if first.Title != "Minh Anh" || !strings.Contains(first.Body, "Cậu ăn cơm chưa?") {
		t.Fatalf("expected Messenger-style friend push, got %+v", first)
	}

	discreet := true
	if _, err := st.PatchPreferences(ctx, stuB.ID, store.UserPreferencesPatch{DiscreetNotifications: &discreet}); err != nil {
		t.Fatal(err)
	}
	msgBody2, _ := json.Marshal(map[string]string{"body": "Nội dung bí mật tuyệt đối"})
	sendReq2, _ := http.NewRequest(http.MethodPost, apiSrv.URL+"/api/friends/"+reqFriend.FriendshipID+"/messages", bytes.NewReader(msgBody2))
	sendReq2.Header.Set("Authorization", "Bearer "+tokenA)
	sendReq2.Header.Set("Content-Type", "application/json")
	sendResp2, err := http.DefaultClient.Do(sendReq2)
	if err != nil || sendResp2.StatusCode != http.StatusCreated {
		t.Fatalf("sendFriendMessage 2 failed: err=%v status=%v", err, sendResp2)
	}
	sendResp2.Body.Close()

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(captured)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(captured) != 1 {
		mu.Unlock()
		t.Fatalf("captured discreet push count = %d, want 1", len(captured))
	}
	second := captured[0].payload
	captured = nil
	mu.Unlock()
	if strings.Contains(second.Title+second.Body, "Minh Anh") || strings.Contains(second.Title+second.Body, "bí mật") {
		t.Fatalf("discreet mode leaked sender/content: %+v", second)
	}

	c, err := st.CreateCase(ctx, stuB, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Học sinh B cần hỗ trợ",
	})
	if err != nil {
		t.Fatal(err)
	}
	replyBody, _ := json.Marshal(map[string]string{"body": "Cô nhận thông tin rồi em nhé"})
	replyReq, _ := http.NewRequest(http.MethodPost, apiSrv.URL+"/api/counselor/cases/"+c.ID+"/messages", bytes.NewReader(replyBody))
	replyReq.Header.Set("Authorization", "Bearer "+tokenCounselor)
	replyReq.Header.Set("Content-Type", "application/json")
	replyResp, err := http.DefaultClient.Do(replyReq)
	if err != nil || replyResp.StatusCode != http.StatusCreated {
		t.Fatalf("counselor reply failed: err=%v status=%v", err, replyResp)
	}
	replyResp.Body.Close()

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(captured)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(captured) != 1 {
		mu.Unlock()
		t.Fatalf("captured case reply push count = %d, want 1", len(captured))
	}
	casePush := captured[0].payload
	returnGone = true
	mu.Unlock()
	if strings.Contains(casePush.Title+casePush.Body, c.CaseCode) || strings.Contains(strings.ToLower(casePush.Title+casePush.Body), "hồ sơ") {
		t.Fatalf("case reply push must remain discreet for student, got %+v", casePush)
	}

	msgBody3, _ := json.Marshal(map[string]string{"body": "Tin nhắn kích hoạt xoá subscription 410"})
	sendReq3, _ := http.NewRequest(http.MethodPost, apiSrv.URL+"/api/friends/"+reqFriend.FriendshipID+"/messages", bytes.NewReader(msgBody3))
	sendReq3.Header.Set("Authorization", "Bearer "+tokenA)
	sendReq3.Header.Set("Content-Type", "application/json")
	sendResp3, err := http.DefaultClient.Do(sendReq3)
	if err != nil || sendResp3.StatusCode != http.StatusCreated {
		t.Fatalf("sendFriendMessage 3 failed: err=%v", err)
	}
	sendResp3.Body.Close()

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		subs, listErr := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{stuB.ID})
		if listErr == nil && len(subs) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	subs, _ := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{stuB.ID})
	t.Fatalf("expected 410 Gone endpoint to be pruned from store, got %d remaining", len(subs))
}

func TestStudentAndSchoolStaffCaseSSEIsolation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, invite, err := st.CreateSchool(ctx, "THPT SSE Case", store.SchoolLevelTHPT, 0, 0, "SSETST1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stuA, tokenA, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu_sse_a",
		Password:   "Pass123!",
		Name:       "Bạn A",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, tokenB, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu_sse_b",
		Password:   "Pass123!",
		Name:       "Bạn B",
	})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "counselor_sse", "Counselor SSE", "Pass123!", store.RoleCounselor, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = counselor
	_, tokenCounselor, err := st.Login(ctx, "counselor_sse", "Pass123!")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateStaffUser(ctx, "staff_sse", "Staff SSE", "Pass123!", store.RoleSchoolStaff, school.ID); err != nil {
		t.Fatal(err)
	}
	_, tokenStaff, err := st.Login(ctx, "staff_sse", "Pass123!")
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.cases.keepaliveInterval = 500 * time.Millisecond
	t.Cleanup(h.Close)

	srv := httptest.NewServer(h.Routes())
	defer srv.Close()

	openSSE := func(path, token string) (chan string, func()) {
		reqCtx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, reqErr := http.DefaultClient.Do(req)
		if reqErr != nil || resp.StatusCode != http.StatusOK {
			cancel()
			t.Fatalf("open SSE %s failed: err=%v status=%v", path, reqErr, resp)
		}
		ch := make(chan string, 16)
		go func() {
			defer resp.Body.Close()
			scanner := bufio.NewScanner(resp.Body)
			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, "data: ") {
					ch <- strings.TrimPrefix(line, "data: ")
				}
			}
		}()
		return ch, cancel
	}

	evA, cancelA := openSSE("/api/cases/events", tokenA)
	defer cancelA()
	evB, cancelB := openSSE("/api/cases/events", tokenB)
	defer cancelB()
	evStaff, cancelStaff := openSSE("/api/school/events", tokenStaff)
	defer cancelStaff()

	nonEscCase, err := st.CreateCase(ctx, stuA, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Trường hợp riêng chưa chuyển trường",
	})
	if err != nil {
		t.Fatal(err)
	}

	replyBody, _ := json.Marshal(map[string]string{"body": "Phản hồi của cô cho A"})
	replyReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/counselor/cases/"+nonEscCase.ID+"/messages", bytes.NewReader(replyBody))
	replyReq.Header.Set("Authorization", "Bearer "+tokenCounselor)
	replyReq.Header.Set("Content-Type", "application/json")
	replyResp, err := http.DefaultClient.Do(replyReq)
	if err != nil || replyResp.StatusCode != http.StatusCreated {
		t.Fatalf("counselor reply failed: err=%v", err)
	}
	replyResp.Body.Close()

	select {
	case raw := <-evA:
		if strings.Contains(raw, counselor.ID) {
			t.Fatalf("student SSE leaked counselor ID: %s", raw)
		}
		var ev CaseEvent
		if err := json.Unmarshal([]byte(raw), &ev); err != nil || ev.CaseID != nonEscCase.ID || ev.Type != "case_message" {
			t.Fatalf("unexpected student SSE payload: %s", raw)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for student A case_message SSE")
	}

	select {
	case raw := <-evB:
		t.Fatalf("student B received event for student A case: %s", raw)
	case raw := <-evStaff:
		t.Fatalf("school_staff received non-escalated case event: %s", raw)
	case <-time.After(150 * time.Millisecond):
	}

	patchBody, _ := json.Marshal(map[string]any{"escalated_to_school": true})
	patchReq, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/counselor/cases/"+nonEscCase.ID, bytes.NewReader(patchBody))
	patchReq.Header.Set("Authorization", "Bearer "+tokenCounselor)
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatal(err)
	}
	patchResp.Body.Close()

	stuReplyBody, _ := json.Marshal(map[string]string{"body": "Em cảm ơn cô và thầy"})
	stuReplyReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/cases/"+nonEscCase.ID+"/messages", bytes.NewReader(stuReplyBody))
	stuReplyReq.Header.Set("Authorization", "Bearer "+tokenA)
	stuReplyReq.Header.Set("Content-Type", "application/json")
	stuReplyResp, err := http.DefaultClient.Do(stuReplyReq)
	if err != nil || stuReplyResp.StatusCode != http.StatusCreated {
		t.Fatalf("student reply failed: err=%v", err)
	}
	stuReplyResp.Body.Close()

	select {
	case raw := <-evStaff:
		if strings.Contains(raw, stuA.ID) {
			t.Fatalf("school_staff SSE leaked student ID: %s", raw)
		}
		var ev CaseEvent
		if err := json.Unmarshal([]byte(raw), &ev); err != nil || ev.CaseID != nonEscCase.ID {
			t.Fatalf("unexpected school_staff SSE payload: %s", raw)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for school_staff escalated case event")
	}
}

func TestWebPushVAPIDCacheReuseAndExpiry(t *testing.T) {
	t.Parallel()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubRaw := make([]byte, 65)
	pubRaw[0] = 0x04
	priv.X.FillBytes(pubRaw[1:33])
	priv.Y.FillBytes(pubRaw[33:65])
	privRaw := make([]byte, 32)
	priv.D.FillBytes(privRaw)

	keys, err := parseVAPIDKeyPair(
		base64.RawURLEncoding.EncodeToString(pubRaw),
		base64.RawURLEncoding.EncodeToString(privRaw),
		defaultVAPIDSubject,
	)
	if err != nil {
		t.Fatal(err)
	}

	d := newWebPushDispatcher(nil, nil)
	baseNow := time.Unix(1700000000, 0).UTC()

	first, err := d.getVAPIDAuthHeader("https://fcm.googleapis.com", keys, baseNow)
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.getVAPIDAuthHeader("https://fcm.googleapis.com", keys, baseNow.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("expected cached VAPID header reuse within TTL, got different headers")
	}

	otherOrigin, err := d.getVAPIDAuthHeader("https://web.push.apple.com", keys, baseNow.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if otherOrigin == first {
		t.Fatalf("expected distinct VAPID header for different push origin")
	}

	refreshed, err := d.getVAPIDAuthHeader("https://fcm.googleapis.com", keys, baseNow.Add(vapidTokenCacheTTL+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if refreshed == first {
		t.Fatalf("expected VAPID cache entry to refresh after TTL")
	}
}

func TestWebPushBoundedConcurrentFanoutAndAsyncStaffLookup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, _, err := st.CreateSchool(ctx, "THPT Push Fanout", store.SchoolLevelTHPT, 0, 0, "FANOUT1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "fanout_counselor", "Cô Lan", "Pass123!", store.RoleCounselor, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	staff1, err := st.CreateStaffUser(ctx, "fanout_staff_1", "Thầy An", "Pass123!", store.RoleSchoolStaff, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	staff2, err := st.CreateStaffUser(ctx, "fanout_staff_2", "Cô Bình", "Pass123!", store.RoleSchoolStaff, school.ID)
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(h.Close)
	h.webPush.setHTTPClientForTest(http.DefaultClient, true)

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatal(err)
	}
	p256B64 := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	authB64 := base64.RawURLEncoding.EncodeToString(authSecret)

	var mu sync.Mutex
	seenPaths := make(map[string]struct{}, 6)
	authHeaders := make(map[string]struct{}, 2)

	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub/0" || r.URL.Path == "/sub/1" {
			time.Sleep(180 * time.Millisecond)
		}
		body, _ := io.ReadAll(r.Body)
		plain := decryptWebPushRFC8291ForTest(t, uaPriv, authSecret, body)
		var p WebPushPayload
		if err := json.Unmarshal(plain, &p); err != nil {
			t.Fatalf("unmarshal payload: %v", err)
		}
		if p.Type != "red_case_created" {
			t.Fatalf("unexpected payload type %q", p.Type)
		}
		mu.Lock()
		seenPaths[r.URL.Path] = struct{}{}
		authHeaders[r.Header.Get("Authorization")] = struct{}{}
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer pushSrv.Close()

	recipients := []string{counselor.ID, staff1.ID, staff2.ID}
	for i := range 6 {
		uid := recipients[i%len(recipients)]
		if _, err := st.UpsertWebPushSubscription(
			ctx,
			uid,
			pushSrv.URL+"/sub/"+string(rune('0'+i)),
			p256B64,
			authB64,
			"test-agent",
		); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now()
	h.cases.dispatchRedCasePush(ctx, h, store.Case{
		ID:                "case_fanout_red",
		CaseCode:          "KB-999",
		SchoolID:          school.ID,
		Lane:              store.LaneRed,
		EscalatedToSchool: true,
		UpdatedAt:         store.FormatTime(start),
	}, false)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := len(seenPaths)
		mu.Unlock()
		if got == 6 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	elapsed := time.Since(start)
	mu.Lock()
	defer mu.Unlock()
	if len(seenPaths) != 6 {
		t.Fatalf("expected 6 push deliveries, got %d", len(seenPaths))
	}
	if len(authHeaders) != 1 {
		t.Fatalf("expected cached single VAPID Authorization header across shared origin, got %d unique", len(authHeaders))
	}
	if elapsed > 340*time.Millisecond {
		t.Fatalf("expected concurrent fan-out to avoid sequential delay (~180ms total), took %v", elapsed)
	}
}

func TestWebPushPriorityIsolationAndEndpointBackoff(t *testing.T) {
	t.Parallel()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	school, invite, err := st.CreateSchool(ctx, "THPT Priority Push", store.SchoolLevelTHPT, 0, 0, "PRIO0001", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, _, err := st.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "prio_student",
		Password:   "Pass1234!",
		Name:       "An",
	})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "prio_counselor", "Cô Minh", "Pass1234!", store.RoleCounselor, school.ID)
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(h.Close)
	h.webPush.setHTTPClientForTest(http.DefaultClient, true)
	h.webPush.backoffBase = 80 * time.Millisecond

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatal(err)
	}
	p256B64 := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	authB64 := base64.RawURLEncoding.EncodeToString(authSecret)

	releaseTarpit := make(chan struct{})
	var tarpitStarted atomic.Int32
	tarpitSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tarpitStarted.Add(1)
		select {
		case <-releaseTarpit:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer func() {
		close(releaseTarpit)
		tarpitSrv.Close()
	}()

	var failMode atomic.Bool
	var fastHits atomic.Int32
	redDelivered := make(chan struct{}, 4)
	fastSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		fastHits.Add(1)
		if failMode.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusCreated)
		select {
		case redDelivered <- struct{}{}:
		default:
		}
	}))
	defer fastSrv.Close()

	if _, err := st.UpsertWebPushSubscription(ctx, student.ID, tarpitSrv.URL+"/friend", p256B64, authB64, "tarpit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(ctx, counselor.ID, fastSrv.URL+"/red", p256B64, authB64, "counselor"); err != nil {
		t.Fatal(err)
	}

	for i := range 16 {
		h.dispatchFriendMessagePush(ctx, store.FriendMessageMutation{
			PeerUserID: student.ID,
			Message: store.FriendMessage{
				FriendshipID: "fr_tarpit",
				CreatedAt:    store.FormatTime(time.Now().UTC()),
			},
			PeerMessage: store.FriendMessage{
				SenderName: "Tarpit",
				Body:       "flood " + string(rune('a'+i%26)),
			},
		})
	}

	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) && tarpitStarted.Load() < webPushWorkerCount {
		time.Sleep(10 * time.Millisecond)
	}
	if tarpitStarted.Load() < webPushWorkerCount {
		t.Fatalf("expected all %d normal workers busy on tarpit, got %d", webPushWorkerCount, tarpitStarted.Load())
	}

	h.cases.dispatchRedCasePush(ctx, h, store.Case{
		ID:        "case_red_prio",
		CaseCode:  "KB-RED1",
		SchoolID:  school.ID,
		Lane:      store.LaneRed,
		UpdatedAt: store.FormatTime(time.Now().UTC()),
	}, false)

	select {
	case <-redDelivered:
	case <-time.After(1 * time.Second):
		t.Fatal("RED-alert push was starved by saturated friend-message workers")
	}

	failMode.Store(true)
	hitsBefore := fastHits.Load()
	h.cases.dispatchRedCasePush(ctx, h, store.Case{
		ID:        "case_red_fail1",
		CaseCode:  "KB-RED2",
		SchoolID:  school.ID,
		Lane:      store.LaneRed,
		UpdatedAt: store.FormatTime(time.Now().UTC()),
	}, false)

	backoffDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(backoffDeadline) && fastHits.Load() < hitsBefore+1 {
		time.Sleep(10 * time.Millisecond)
	}
	if fastHits.Load() != hitsBefore+1 {
		t.Fatalf("expected initial failing attempt to hit server once, got delta=%d", fastHits.Load()-hitsBefore)
	}

	h.cases.dispatchRedCasePush(ctx, h, store.Case{
		ID:        "case_red_backedoff",
		CaseCode:  "KB-RED3",
		SchoolID:  school.ID,
		Lane:      store.LaneRed,
		UpdatedAt: store.FormatTime(time.Now().UTC()),
	}, false)
	time.Sleep(40 * time.Millisecond)
	if fastHits.Load() != hitsBefore+1 {
		t.Fatalf("expected backed-off endpoint to be skipped, got hits=%d want %d", fastHits.Load(), hitsBefore+1)
	}

	time.Sleep(80 * time.Millisecond)
	failMode.Store(false)
	h.cases.dispatchRedCasePush(ctx, h, store.Case{
		ID:        "case_red_recovered",
		CaseCode:  "KB-RED4",
		SchoolID:  school.ID,
		Lane:      store.LaneRed,
		UpdatedAt: store.FormatTime(time.Now().UTC()),
	}, false)

	select {
	case <-redDelivered:
	case <-time.After(1 * time.Second):
		t.Fatal("expected endpoint to recover after backoff window elapsed")
	}
}

func TestWebPushEndpointBackoffMinHeapEvictionAndFailureReset(t *testing.T) {
	t.Parallel()
	d := newWebPushDispatcher(nil, nil)
	t.Cleanup(d.Close)
	base := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

	assertHeapInvariants := func() {
		t.Helper()
		d.backoffMu.Lock()
		defer d.backoffMu.Unlock()
		if len(d.endpointBackoff) != len(d.endpointBackoffHeap) {
			t.Fatalf("map len=%d != heap len=%d", len(d.endpointBackoff), len(d.endpointBackoffHeap))
		}
		if len(d.endpointBackoff) > maxWebPushBackoffEntries {
			t.Fatalf("map len=%d exceeds cap %d", len(d.endpointBackoff), maxWebPushBackoffEntries)
		}
		for i, state := range d.endpointBackoffHeap {
			if state.heapIndex != i {
				t.Fatalf("heap[%d].heapIndex = %d", i, state.heapIndex)
			}
			if d.endpointBackoff[state.endpoint] != state {
				t.Fatalf("map[%q] pointer mismatch", state.endpoint)
			}
			if i > 0 && state.nextTryAt.Before(d.endpointBackoffHeap[(i-1)/2].nextTryAt) {
				t.Fatalf("min-heap order violation at %d", i)
			}
		}
	}

	ep := "https://fcm.googleapis.com/fcm/send/exp"
	d.recordEndpointFailure(ep, base, 0)
	d.recordEndpointFailure(ep, base.Add(6*time.Second), 0)
	d.recordEndpointFailure(ep, base.Add(17*time.Second), 0)
	d.backoffMu.Lock()
	state := d.endpointBackoff[ep]
	if state == nil || state.failures != 3 || !state.nextTryAt.Equal(base.Add(37*time.Second)) {
		d.backoffMu.Unlock()
		t.Fatalf("unexpected escalated backoff state: %+v", state)
	}
	d.backoffMu.Unlock()
	assertHeapInvariants()

	resetAt := base.Add(37*time.Second + webPushBackoffMax)
	d.recordEndpointFailure(ep, resetAt, 0)
	d.backoffMu.Lock()
	state = d.endpointBackoff[ep]
	if state == nil || state.failures != 1 || !state.nextTryAt.Equal(resetAt.Add(webPushBackoffBase)) {
		d.backoffMu.Unlock()
		t.Fatalf("expected failure count reset after webPushBackoffMax, got %+v", state)
	}
	d.backoffMu.Unlock()
	d.clearEndpointBackoff(ep)
	assertHeapInvariants()

	d.recordEndpointFailure("ep-soonest", base, 10*time.Second)
	for i := 1; i < maxWebPushBackoffEntries; i++ {
		d.recordEndpointFailure("ep-"+strconv.Itoa(i), base, 5*time.Minute)
	}
	assertHeapInvariants()

	d.recordEndpointFailure("ep-overflow", base.Add(time.Second), 5*time.Minute)
	assertHeapInvariants()
	d.backoffMu.Lock()
	countAfterOverflow := len(d.endpointBackoff)
	_, soonestExists := d.endpointBackoff["ep-soonest"]
	d.backoffMu.Unlock()
	if countAfterOverflow != maxWebPushBackoffEntries {
		t.Fatalf("count after single overflow = %d, want %d", countAfterOverflow, maxWebPushBackoffEntries)
	}
	if soonestExists {
		t.Fatal("expected soonest-expiring heap root ep-soonest to be evicted")
	}
	if !d.isEndpointBackedOff("ep-1", base.Add(2*time.Second)) || !d.isEndpointBackedOff("ep-"+strconv.Itoa(maxWebPushBackoffEntries-1), base.Add(2*time.Second)) {
		t.Fatal("expected active backed-off endpoints to survive single overflow without full table clear")
	}
	if !d.isEndpointBackedOff("ep-overflow", base.Add(2*time.Second)) {
		t.Fatal("expected newly recorded overflow endpoint to be backed off")
	}

	d.recordEndpointFailure("ep-1", base.Add(2*time.Minute), 0)
	d.recordEndpointFailure("ep-2", base.Add(2*time.Minute), 0)
	d.recordEndpointFailure("ep-after-expiry", base.Add(2*time.Minute+15*time.Second), 5*time.Minute)
	assertHeapInvariants()
	d.backoffMu.Lock()
	countAfterExpiry := len(d.endpointBackoff)
	_, ep1Exists := d.endpointBackoff["ep-1"]
	_, ep2Exists := d.endpointBackoff["ep-2"]
	d.backoffMu.Unlock()
	if ep1Exists || ep2Exists {
		t.Fatalf("expected expired ep-1 and ep-2 to be lazily popped at cap, got ep1=%v ep2=%v", ep1Exists, ep2Exists)
	}
	if countAfterExpiry != maxWebPushBackoffEntries-1 {
		t.Fatalf("count after popping 2 expired + adding 1 = %d, want %d", countAfterExpiry, maxWebPushBackoffEntries-1)
	}
	if !d.isEndpointBackedOff("ep-3", base.Add(2*time.Minute+16*time.Second)) || !d.isEndpointBackedOff("ep-after-expiry", base.Add(2*time.Minute+16*time.Second)) {
		t.Fatal("expected active entries to remain backed off after lazy expiry pop")
	}
}
