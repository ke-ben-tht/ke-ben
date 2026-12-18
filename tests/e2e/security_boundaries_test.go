package keben_e2e

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestT2_PasscodeSetupRotationAndBruteForceLockout(t *testing.T) {
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Passcode E2E", "thpt", "PASSCD11", 0, 0)
	primaryStudent := env.registerStudent(t, school.InviteCode.Code, "pc_primary", "pass1234", "Primary")
	lockedStudent := env.registerStudent(t, school.InviteCode.Code, "pc_locked", "pass1234", "Locked")

	var meBefore apiUser
	statusCode, rawBody := env.doJSON(t, http.MethodGet, "/api/me", primaryStudent.Token, "", nil, &meBefore)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "GET /api/me before passcode")
	if meBefore.HasPasscode {
		t.Fatalf("expected has_passcode=false before setup, got %+v", meBefore)
	}

	var updatedUser apiUser
	statusCode, rawBody = env.doJSON(t, http.MethodPut, "/api/me/passcode", primaryStudent.Token, "", map[string]string{
		"new_passcode": "1234",
	}, &updatedUser)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "initial PUT /api/me/passcode")
	if !updatedUser.HasPasscode {
		t.Fatalf("expected has_passcode=true on PUT response, got %+v", updatedUser)
	}

	var meAfter apiUser
	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/me", primaryStudent.Token, "", nil, &meAfter)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "GET /api/me after passcode")
	if !meAfter.HasPasscode {
		t.Fatalf("expected has_passcode=true on GET /api/me, got %+v", meAfter)
	}

	var verifyResult struct {
		Valid bool `json:"valid"`
	}
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/me/passcode/verify", primaryStudent.Token, "", map[string]string{
		"passcode": "1234",
	}, &verifyResult)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "verify initial passcode")
	if !verifyResult.Valid {
		t.Fatalf("expected valid=true for initial passcode")
	}

	statusCode, rawBody = env.doJSON(t, http.MethodPut, "/api/me/passcode", primaryStudent.Token, "", map[string]string{
		"current_passcode": "9999",
		"new_passcode":     "5678",
	}, nil)
	assertStatus(t, statusCode, http.StatusBadRequest, rawBody, "rotate passcode with wrong current_passcode")
	if !strings.Contains(string(rawBody), "invalid current passcode") {
		t.Fatalf("expected 'invalid current passcode', got %s", string(rawBody))
	}

	var rotatedUser apiUser
	statusCode, rawBody = env.doJSON(t, http.MethodPut, "/api/me/passcode", primaryStudent.Token, "", map[string]string{
		"current_passcode": "1234",
		"new_passcode":     "5678",
	}, &rotatedUser)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "valid passcode rotation")
	if !rotatedUser.HasPasscode {
		t.Fatalf("expected has_passcode=true after rotation, got %+v", rotatedUser)
	}

	verifyResult.Valid = true
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/me/passcode/verify", primaryStudent.Token, "", map[string]string{
		"passcode": "1234",
	}, &verifyResult)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "verify old passcode after rotation")
	if verifyResult.Valid {
		t.Fatalf("expected old passcode to fail verification after rotation")
	}

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/me/passcode/verify", primaryStudent.Token, "", map[string]string{
		"passcode": "5678",
	}, &verifyResult)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "verify rotated passcode")
	if !verifyResult.Valid {
		t.Fatalf("expected rotated passcode to succeed verification")
	}

	statusCode, rawBody = env.doJSON(t, http.MethodPut, "/api/me/passcode", lockedStudent.Token, "", map[string]string{
		"new_passcode": "2468",
	}, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "setup passcode for lockout student")

	for attempt := 1; attempt <= 4; attempt++ {
		verifyResult.Valid = true
		statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/me/passcode/verify", lockedStudent.Token, "", map[string]string{
			"passcode": "0000",
		}, &verifyResult)
		assertStatus(t, statusCode, http.StatusOK, rawBody, fmt.Sprintf("failed passcode attempt %d", attempt))
		if verifyResult.Valid {
			t.Fatalf("expected valid=false on wrong passcode attempt %d", attempt)
		}
	}

	assertPasscodeLocked := func(label string, status int, headers http.Header, body []byte) {
		t.Helper()
		assertStatus(t, status, http.StatusTooManyRequests, body, label)
		retryAfterRaw := strings.TrimSpace(headers.Get("Retry-After"))
		retryAfterSecs, parseErr := strconv.Atoi(retryAfterRaw)
		if parseErr != nil || retryAfterSecs <= 0 {
			t.Fatalf("%s: expected positive Retry-After header, got %q", label, retryAfterRaw)
		}
		if !strings.Contains(string(body), "passcode temporarily locked") {
			t.Fatalf("%s: expected 'passcode temporarily locked', got %s", label, string(body))
		}
	}

	statusCode, respHeaders, rawBody := env.doJSONWithHeaders(t, http.MethodPost, "/api/me/passcode/verify", lockedStudent.Token, nil, map[string]string{
		"passcode": "0000",
	}, nil)
	assertPasscodeLocked("5th wrong passcode triggers lockout", statusCode, respHeaders, rawBody)

	statusCode, respHeaders, rawBody = env.doJSONWithHeaders(t, http.MethodPost, "/api/me/passcode/verify", lockedStudent.Token, nil, map[string]string{
		"passcode": "2468",
	}, nil)
	assertPasscodeLocked("correct passcode blocked during lockout", statusCode, respHeaders, rawBody)

	statusCode, respHeaders, rawBody = env.doJSONWithHeaders(t, http.MethodPut, "/api/me/passcode", lockedStudent.Token, nil, map[string]string{
		"current_passcode": "2468",
		"new_passcode":     "1357",
	}, nil)
	assertPasscodeLocked("rotation blocked during lockout", statusCode, respHeaders, rawBody)
}

func TestT2_PasskeysOriginValidationAndPasscodeBoundaries(t *testing.T) {
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Passkey E2E", "thpt", "PKEY1111", 0, 0)
	student := env.registerStudent(t, school.InviteCode.Code, "pk_student", "pass1234", "Passkey Student")

	statusCode, rawBody := env.doJSON(t, http.MethodPut, "/api/me/passcode", student.Token, "", map[string]string{
		"new_passcode": "1357",
	}, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "setup passcode for passkey test")

	statusCode, _, rawBody = env.doJSONWithHeaders(t, http.MethodPost, "/api/me/passkey/register/options", student.Token, nil, map[string]string{
		"passcode": "1357",
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "passkey register options missing Origin")

	statusCode, _, rawBody = env.doJSONWithHeaders(t, http.MethodPost, "/api/me/passkey/register/options", student.Token, map[string]string{
		"Origin": "https://evil.example",
	}, map[string]string{
		"passcode": "1357",
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "passkey register options untrusted Origin")

	trustedOriginHeaders := map[string]string{"Origin": "http://localhost:5173"}

	statusCode, _, rawBody = env.doJSONWithHeaders(t, http.MethodPost, "/api/me/passkey/register/options", student.Token, trustedOriginHeaders, map[string]string{
		"passcode": "9999",
	}, nil)
	assertStatus(t, statusCode, http.StatusUnprocessableEntity, rawBody, "passkey register options wrong passcode")
	var unprocessableErr struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rawBody, &unprocessableErr); err != nil {
		t.Fatalf("unmarshal 422 response %s: %v", string(rawBody), err)
	}
	if unprocessableErr.Code == "profanity_blocked" || strings.Contains(string(rawBody), "profanity_blocked") {
		t.Fatalf("passkey wrong-passcode 422 must not return profanity_blocked: %s", string(rawBody))
	}
	if unprocessableErr.Error == "" {
		t.Fatalf("expected non-empty error message on 422: %s", string(rawBody))
	}

	var registerOptions struct {
		ID      string          `json:"id"`
		Options json.RawMessage `json:"options"`
	}
	statusCode, _, rawBody = env.doJSONWithHeaders(t, http.MethodPost, "/api/me/passkey/register/options", student.Token, trustedOriginHeaders, map[string]string{
		"passcode": "1357",
	}, &registerOptions)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "passkey register options trusted origin valid passcode")
	if registerOptions.ID == "" || len(registerOptions.Options) == 0 {
		t.Fatalf("expected challenge id and options payload, got %s", string(rawBody))
	}

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/me/passkeys", student.Token, "", map[string]string{
		"passcode": "9999",
	}, nil)
	assertStatus(t, statusCode, http.StatusUnprocessableEntity, rawBody, "DELETE /api/me/passkeys wrong passcode")
	if strings.Contains(string(rawBody), "profanity_blocked") {
		t.Fatalf("DELETE /api/me/passkeys wrong-passcode 422 must not return profanity_blocked: %s", string(rawBody))
	}

	var deleteResult struct {
		Status string `json:"status"`
	}
	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/me/passkeys", student.Token, "", map[string]string{
		"passcode": "1357",
	}, &deleteResult)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "DELETE /api/me/passkeys valid passcode")
	if deleteResult.Status != "deleted" {
		t.Fatalf("expected status=deleted, got %+v", deleteResult)
	}
}

func TestT2_WebPushSSRFAllowlistAndUserIsolation(t *testing.T) {
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Push E2E", "thpt", "PUSH1111", 0, 0)
	studentA := env.registerStudent(t, school.InviteCode.Code, "push_stu_a", "pass1234", "Push A")
	studentB := env.registerStudent(t, school.InviteCode.Code, "push_stu_b", "pass1234", "Push B")

	var vapidResp struct {
		PublicKey string `json:"public_key"`
	}
	statusCode, rawBody := env.doJSON(t, http.MethodGet, "/api/push/vapid-public-key", studentA.Token, "", nil, &vapidResp)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "GET /api/push/vapid-public-key")
	decodedVAPID, err := base64.RawURLEncoding.DecodeString(vapidResp.PublicKey)
	if err != nil || len(decodedVAPID) != 65 || decodedVAPID[0] != 0x04 {
		t.Fatalf("expected valid 65-byte uncompressed P-256 VAPID public key, got %q (len=%d err=%v)", vapidResp.PublicKey, len(decodedVAPID), err)
	}

	clientPrivKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate P-256 subscription key: %v", err)
	}
	authSecret := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, authSecret); err != nil {
		t.Fatalf("generate push auth secret: %v", err)
	}
	p256dhEncoded := base64.RawURLEncoding.EncodeToString(clientPrivKey.PublicKey().Bytes())
	authEncoded := base64.RawURLEncoding.EncodeToString(authSecret)

	buildSubscriptionBody := func(endpoint string) map[string]any {
		return map[string]any{
			"endpoint": endpoint,
			"keys": map[string]string{
				"p256dh": p256dhEncoded,
				"auth":   authEncoded,
			},
		}
	}

	rejectedEndpoints := []struct {
		label    string
		endpoint string
	}{
		{"non-HTTPS scheme", "http://fcm.googleapis.com/fcm/send/insecure"},
		{"IPv4 loopback", "https://127.0.0.1/push"},
		{"IPv4 private network", "https://10.0.0.5/push"},
		{"IPv6 site-local", "https://[fec0::1]/push"},
		{"non-allowlisted public host", "https://evil.example/push"},
		{"non-443 port on allowlisted host", "https://fcm.googleapis.com:8443/fcm/send/x"},
	}
	for _, testCase := range rejectedEndpoints {
		statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/push/subscriptions", studentA.Token, "", buildSubscriptionBody(testCase.endpoint), nil)
		assertStatus(t, statusCode, http.StatusBadRequest, rawBody, "reject push endpoint: "+testCase.label)
	}

	const allowedEndpoint = "https://fcm.googleapis.com/fcm/send/e2e-test-sub"
	type pushSubResponse struct {
		Status   string `json:"status"`
		ID       string `json:"id"`
		Endpoint string `json:"endpoint"`
	}

	var createdSub pushSubResponse
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/push/subscriptions", studentA.Token, "", buildSubscriptionBody(allowedEndpoint), &createdSub)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "subscribe allowlisted push endpoint")
	if createdSub.Status != "subscribed" || createdSub.ID == "" || createdSub.Endpoint != allowedEndpoint {
		t.Fatalf("unexpected subscribe response: %+v", createdSub)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/push/subscriptions", studentB.Token, "", map[string]string{
		"endpoint": allowedEndpoint,
	}, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "student B delete student A endpoint no-op")

	var preservedSub pushSubResponse
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/push/subscriptions", studentA.Token, "", buildSubscriptionBody(allowedEndpoint), &preservedSub)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "student A re-upsert verifies subscription survived student B delete")
	if preservedSub.ID != createdSub.ID {
		t.Fatalf("student B delete altered student A subscription: initial id=%q after=%q", createdSub.ID, preservedSub.ID)
	}

	var deletedSub struct {
		Status string `json:"status"`
	}
	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/push/subscriptions", studentA.Token, "", map[string]string{
		"endpoint": allowedEndpoint,
	}, &deletedSub)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "student A delete own push subscription")
	if deletedSub.Status != "deleted" {
		t.Fatalf("expected status=deleted, got %+v", deletedSub)
	}

	var recreatedSub pushSubResponse
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/push/subscriptions", studentA.Token, "", buildSubscriptionBody(allowedEndpoint), &recreatedSub)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "student A re-create after own delete")
	if recreatedSub.ID == "" || recreatedSub.ID == createdSub.ID {
		t.Fatalf("expected new subscription id after owner delete, got initial=%q recreated=%q", createdSub.ID, recreatedSub.ID)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/push/subscriptions", studentA.Token, "", map[string]string{
		"endpoint": allowedEndpoint,
	}, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "student A final cleanup delete")
}

func TestT2_StudentClosedCaseDeletionEvidenceCleanupAndSSE(t *testing.T) {
	env := newTestEnv(t)
	school := env.CLIAddSchool(t, "THPT Delete Case E2E", "thpt", "DELCS111", 0, 0)
	ownerStudent := env.registerStudent(t, school.InviteCode.Code, "del_owner", "pass1234", "Owner")
	otherStudent := env.registerStudent(t, school.InviteCode.Code, "del_other", "pass1234", "Other")

	createdCase := env.createCase(t, ownerStudent.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Ho so kiem thu xoa va don bang chung",
	})

	pngPayload := append(
		[]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52},
		[]byte("closed-case-deletion-evidence-bytes")...,
	)
	var attachment apiCaseAttachment
	statusCode, rawBody := env.doMultipart(t, "/api/cases/"+createdCase.ID+"/attachments", ownerStudent.Token, map[string]string{
		"metadata_note": "Anh chup minh chung",
	}, []multipartFilePart{
		{FieldName: "file", FileName: "proof.png", ContentType: "image/png", Data: pngPayload},
	}, &attachment)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "upload attachment before deletion")
	if attachment.FilePath == "" {
		t.Fatalf("expected stored file_path on uploaded attachment: %+v", attachment)
	}

	evidencePath := filepath.Join(env.DataDir, "evidence", createdCase.ID, attachment.ID)
	if _, statErr := os.Stat(evidencePath); statErr != nil {
		t.Fatalf("expected evidence file on disk at %s before deletion: %v", evidencePath, statErr)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/cases/"+createdCase.ID, ownerStudent.Token, "", map[string]string{
		"confirm_case_code": createdCase.CaseCode,
	}, nil)
	assertStatus(t, statusCode, http.StatusBadRequest, rawBody, "reject deleting open case")

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/cases/"+createdCase.ID+"/close", ownerStudent.Token, "", map[string]string{
		"note": "Moi viec da on",
	}, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "student close case before deletion")

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/cases/"+createdCase.ID, ownerStudent.Token, "", map[string]string{
		"confirm_case_code": "KB-WRONG",
	}, nil)
	assertStatus(t, statusCode, http.StatusBadRequest, rawBody, "reject deleting closed case with wrong confirm_case_code")

	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/cases/"+createdCase.ID, otherStudent.Token, "", map[string]string{
		"confirm_case_code": createdCase.CaseCode,
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "reject deleting closed case by non-owner student")

	studentStream := env.openCaseSSE(t, "/api/cases/events", ownerStudent.Token)
	defer studentStream.Close()

	var deletedResp struct {
		Status   string `json:"status"`
		CaseID   string `json:"case_id"`
		CaseCode string `json:"case_code"`
	}
	statusCode, rawBody = env.doJSON(t, http.MethodDelete, "/api/cases/"+createdCase.ID, ownerStudent.Token, "", map[string]string{
		"confirm_case_code": createdCase.CaseCode,
	}, &deletedResp)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "delete closed case via JSON body")
	if deletedResp.Status != "deleted" || deletedResp.CaseID != createdCase.ID || deletedResp.CaseCode != createdCase.CaseCode {
		t.Fatalf("unexpected delete response: %+v", deletedResp)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/cases/"+createdCase.ID, ownerStudent.Token, "", nil, nil)
	assertStatus(t, statusCode, http.StatusNotFound, rawBody, "GET deleted case returns 404")

	if _, statErr := os.Stat(evidencePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected evidence file %s to be removed on case deletion, stat err=%v", evidencePath, statErr)
	}

	deletedEvent := studentStream.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_deleted" && event.CaseID == createdCase.ID
	})
	if deletedEvent.CaseCode != createdCase.CaseCode {
		t.Fatalf("unexpected case_deleted SSE payload: %+v", deletedEvent)
	}
}

func TestT2_StudentAndSchoolStaffCaseSSEIsolation(t *testing.T) {
	env := newTestEnv(t)
	schoolA := env.CLIAddSchool(t, "THPT SSE School A", "thpt", "SSEAAA11", 0, 0)
	schoolB := env.CLIAddSchool(t, "THPT SSE School B", "thpt", "SSEBBB11", 0, 0)

	counselorA := env.CLIAddStaff(t, "sse_coun_a", "pass1234", schoolA.School.ID, "Counselor A", true)
	counselorB := env.CLIAddStaff(t, "sse_coun_b", "pass1234", schoolB.School.ID, "Counselor B", true)
	staffA := env.CLIAddStaff(t, "sse_staff_a", "pass1234", schoolA.School.ID, "Staff A", false)

	counselorAAuth := env.login(t, counselorA.User.Username, "pass1234")
	counselorBAuth := env.login(t, counselorB.User.Username, "pass1234")
	staffAAuth := env.login(t, staffA.User.Username, "pass1234")

	studentA := env.registerStudent(t, schoolA.InviteCode.Code, "sse_stu_a", "pass1234", "Student A")
	studentB := env.registerStudent(t, schoolA.InviteCode.Code, "sse_stu_b", "pass1234", "Student B")
	studentSchoolB := env.registerStudent(t, schoolB.InviteCode.Code, "sse_stu_other_sch", "pass1234", "Student Other School")

	studentStreamA := env.openCaseSSE(t, "/api/cases/events", studentA.Token)
	defer studentStreamA.Close()
	staffStreamA := env.openCaseSSE(t, "/api/school/events", staffAAuth.Token)
	defer staffStreamA.Close()

	caseB := env.createCase(t, studentB.Token, createCaseRequest{
		Category:    "isolation",
		Description: "Vu viec cua hoc sinh B cung truong A",
	})
	statusCode, rawBody := env.doJSON(t, http.MethodPost, "/api/cases/"+caseB.ID+"/messages", studentB.Token, "", map[string]string{
		"body": "Tin nhan rieng cua hoc sinh B",
	}, nil)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "student B case message")

	studentStreamA.AssertNoEvent(t, 300*time.Millisecond, func(event apiCaseEvent) bool {
		return event.CaseID == caseB.ID
	})
	staffStreamA.AssertNoEvent(t, 200*time.Millisecond, func(event apiCaseEvent) bool {
		return event.CaseID == caseB.ID
	})

	caseA := env.createCase(t, studentA.Token, createCaseRequest{
		Category:    "cyberbullying",
		Description: "Vu viec cua hoc sinh A",
	})
	_ = studentStreamA.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_updated" && event.CaseID == caseA.ID
	})

	_ = env.patchCounselorCase(t, counselorAAuth.Token, caseA.ID, counselorCasePatchRequest{
		Status: strPtr("accepted"),
	})
	_ = studentStreamA.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_updated" && event.CaseID == caseA.ID
	})

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/counselor/cases/"+caseA.ID+"/messages", counselorAAuth.Token, "", map[string]string{
		"body": "Co dang ho tro em",
	}, nil)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "counselor message on case A")
	_ = studentStreamA.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_message" && event.CaseID == caseA.ID && event.SenderRole == "counselor"
	})

	caseSchoolB := env.createCase(t, studentSchoolB.Token, createCaseRequest{
		Category:    "physical_assault",
		Description: "Vu viec truong B can chuyen truong",
	})
	_ = env.patchCounselorCase(t, counselorBAuth.Token, caseSchoolB.ID, counselorCasePatchRequest{
		EscalatedToSchool: boolPtr(true),
	})
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/counselor/cases/"+caseSchoolB.ID+"/messages", counselorBAuth.Token, "", map[string]string{
		"body": "Cap nhat truong B",
	}, nil)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "counselor B message on escalated case")

	staffStreamA.AssertNoEvent(t, 300*time.Millisecond, func(event apiCaseEvent) bool {
		return event.CaseID == caseSchoolB.ID
	})
	studentStreamA.AssertNoEvent(t, 150*time.Millisecond, func(event apiCaseEvent) bool {
		return event.CaseID == caseSchoolB.ID
	})

	_ = env.patchCounselorCase(t, counselorAAuth.Token, caseA.ID, counselorCasePatchRequest{
		EscalatedToSchool: boolPtr(true),
	})
	escalatedEvent := staffStreamA.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_updated" && event.CaseID == caseA.ID
	})
	if escalatedEvent.SchoolID != schoolA.School.ID {
		t.Fatalf("unexpected school_id on school SSE event: %+v", escalatedEvent)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/cases/"+caseA.ID+"/messages", studentA.Token, "", map[string]string{
		"body": "Em gui them thong tin sau khi chuyen truong",
	}, nil)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "student A message on escalated case")
	_ = staffStreamA.WaitEvent(t, 5*time.Second, func(event apiCaseEvent) bool {
		return event.Type == "case_message" && event.CaseID == caseA.ID && event.SenderRole == "student"
	})
}

func TestT2_AdminHTTPMutationsSchoolScopingAndSessionRevocation(t *testing.T) {
	env := newTestEnv(t)
	schoolA := env.CLIAddSchool(t, "THPT Admin Scope A", "thpt", "ADMAAA11", 0, 0)
	schoolB := env.CLIAddSchool(t, "THPT Admin Scope B", "thpt", "ADMBBB11", 0, 0)

	scopedAdminA := env.CLIUserCreate(t, "adm_scoped_a", "pass1234", "Scoped Admin A", "admin", schoolA.School.ID)
	staffA := env.CLIAddStaff(t, "adm_staff_a", "pass1234", schoolA.School.ID, "Staff A", false)
	staffB := env.CLIAddStaff(t, "adm_staff_b", "pass1234", schoolB.School.ID, "Staff B", false)
	counselorB := env.CLIAddStaff(t, "adm_coun_b", "pass1234", schoolB.School.ID, "Counselor B", true)

	scopedAdminAAuth := env.login(t, scopedAdminA.User.Username, "pass1234")
	staffASession := env.login(t, staffA.User.Username, "pass1234")
	staffBSession := env.login(t, staffB.User.Username, "pass1234")

	studentA := env.registerStudent(t, schoolA.InviteCode.Code, "adm_stu_a", "pass1234", "Student A")
	studentB := env.registerStudent(t, schoolB.InviteCode.Code, "adm_stu_b", "pass1234", "Student B")

	statusCode, rawBody := env.doJSON(t, http.MethodPost, "/api/admin/users", scopedAdminAAuth.Token, "", map[string]any{
		"username":  "cross_school_staff",
		"name":      "Cross Staff",
		"password":  "pass1234",
		"role":      "school_staff",
		"school_id": schoolB.School.ID,
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin create user in other school")

	statusCode, rawBody = env.doJSON(t, http.MethodPatch, "/api/admin/users/"+staffB.User.ID+"/status", scopedAdminAAuth.Token, "", map[string]string{
		"status": "disabled",
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin disable staff in other school")

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/admin/users/"+staffB.User.ID+"/reset-password", scopedAdminAAuth.Token, "", map[string]string{
		"password": "newpass999",
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin reset password in other school")

	statusCode, rawBody = env.doJSON(t, http.MethodPatch, "/api/admin/users/"+studentB.User.ID+"/status", scopedAdminAAuth.Token, "", map[string]string{
		"status": "disabled",
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin disable student in other school")

	statusCode, rawBody = env.doJSON(t, http.MethodPut, "/api/admin/users/"+counselorB.User.ID+"/schools", scopedAdminAAuth.Token, "", map[string]any{
		"school_ids": []string{schoolA.School.ID},
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin reassign counselor schools")

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/admin/schools/"+schoolB.School.ID+"/invites", scopedAdminAAuth.Token, "", map[string]any{
		"code":         "CROSS999",
		"max_uses":     5,
		"expires_days": 7,
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin create invite in other school")

	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/admin/invites?school_id="+schoolB.School.ID, scopedAdminAAuth.Token, "", nil, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "scoped admin list invites for other school")

	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/me", staffBSession.Token, "", nil, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "other school staff session unaffected")

	var ownInvite apiInviteCode
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/admin/schools/"+schoolA.School.ID+"/invites", scopedAdminAAuth.Token, "", map[string]any{
		"code":         "OWNINV22",
		"max_uses":     5,
		"expires_days": 7,
	}, &ownInvite)
	assertStatus(t, statusCode, http.StatusCreated, rawBody, "scoped admin create invite in own school")
	if ownInvite.SchoolID != schoolA.School.ID || ownInvite.Code != "OWNINV22" {
		t.Fatalf("unexpected own school invite: %+v", ownInvite)
	}

	var disabledStudent adminManagedUser
	statusCode, rawBody = env.doJSON(t, http.MethodPatch, "/api/admin/users/"+studentA.User.ID+"/status", scopedAdminAAuth.Token, "", map[string]string{
		"status": "disabled",
	}, &disabledStudent)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "scoped admin disable own school student")
	if disabledStudent.Status != "disabled" {
		t.Fatalf("expected status=disabled, got %+v", disabledStudent)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/me", studentA.Token, "", nil, nil)
	if statusCode != http.StatusUnauthorized && statusCode != http.StatusForbidden {
		t.Fatalf("expected 401 or 403 for disabled student active session, got %d: %s", statusCode, string(rawBody))
	}
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/auth/login", "", "", map[string]string{
		"username": "adm_stu_a",
		"password": "pass1234",
	}, nil)
	assertStatus(t, statusCode, http.StatusForbidden, rawBody, "disabled student login rejected")

	var reenabledStudent adminManagedUser
	statusCode, rawBody = env.doJSON(t, http.MethodPatch, "/api/admin/users/"+studentA.User.ID+"/status", scopedAdminAAuth.Token, "", map[string]string{
		"status": "active",
	}, &reenabledStudent)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "scoped admin re-enable student")
	if reenabledStudent.Status != "active" {
		t.Fatalf("expected status=active, got %+v", reenabledStudent)
	}

	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/me", studentA.Token, "", nil, nil)
	assertStatus(t, statusCode, http.StatusUnauthorized, rawBody, "revoked token stays invalid after re-enable")
	_ = env.login(t, "adm_stu_a", "pass1234")

	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/admin/users/"+staffA.User.ID+"/reset-password", scopedAdminAAuth.Token, "", map[string]string{
		"password": "resetpass99",
	}, nil)
	assertStatus(t, statusCode, http.StatusOK, rawBody, "scoped admin reset own school staff password")

	statusCode, rawBody = env.doJSON(t, http.MethodGet, "/api/me", staffASession.Token, "", nil, nil)
	if statusCode != http.StatusUnauthorized && statusCode != http.StatusForbidden {
		t.Fatalf("expected 401 or 403 for active session after password reset, got %d: %s", statusCode, string(rawBody))
	}
	statusCode, rawBody = env.doJSON(t, http.MethodPost, "/api/auth/login", "", "", map[string]string{
		"username": staffA.User.Username,
		"password": "pass1234",
	}, nil)
	assertStatus(t, statusCode, http.StatusUnauthorized, rawBody, "old password rejected after HTTP reset")
	_ = env.login(t, staffA.User.Username, "resetpass99")
}
