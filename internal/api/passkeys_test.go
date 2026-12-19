package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"

	"keben/internal/store"
)

func TestReportPasskeyRegistrationAndUnlock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newAuthRoutesTestEnv(t, nil)
	_, invite, err := env.store.CreateSchool(ctx, "Passkey Test School", store.SchoolLevelTHPT, 240, 1440, "PASSKEY-TEST", 2, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	user, token, err := env.store.RegisterStudent(ctx, store.RegisterStudentInput{
		InviteCode: invite.Code, Username: "passkey-student", Password: "test-password-2026",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.SetPasscode(ctx, user.ID, store.SetPasscodeInput{NewPasscode: "1234"}); err != nil {
		t.Fatal(err)
	}
	const origin = "http://localhost:5173"
	post := func(path, requestOrigin string, body any, want int) []byte {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/me/passkey/"+path, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", requestOrigin)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := env.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		payload, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s: status %d, want %d: %s", path, res.StatusCode, want, payload)
		}
		return payload
	}
	challenge := func(payload []byte) string {
		t.Helper()
		var result struct{ ID string }
		if err := json.Unmarshal(payload, &result); err != nil || result.ID == "" {
			t.Fatalf("expected passkey challenge: %v", err)
		}
		return result.ID
	}
	clientData := func(kind, id string) []byte {
		data, err := json.Marshal(map[string]string{"type": kind, "origin": origin, "challenge": id})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credentialID := []byte("report-passkey-test-credential")
	encodedID := base64.RawURLEncoding.EncodeToString(credentialID)
	encode := base64.RawURLEncoding.EncodeToString
	makeCredential := func(id string, response map[string]string) map[string]any {
		return map[string]any{"id": id, "credential": map[string]any{
			"id": encodedID, "rawId": encodedID, "type": "public-key", "response": response,
		}}
	}
	rpHash := sha256.Sum256([]byte("localhost"))
	post("unlock/options", origin, struct{}{}, http.StatusNotFound)
	post("register/options", "https://unconfigured.example", map[string]string{"passcode": "1234"}, http.StatusForbidden)
	post("register/options", origin, map[string]string{"passcode": "4321"}, http.StatusUnprocessableEntity)

	id := challenge(post("register/options", origin, map[string]string{"passcode": "1234"}, http.StatusOK))
	coseKey, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: key.X.FillBytes(make([]byte, 32)), -3: key.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	attestedData := append(rpHash[:], 0x45, 0, 0, 0, 0)
	attestedData = append(attestedData, make([]byte, 16)...)
	attestedData = binary.BigEndian.AppendUint16(attestedData, uint16(len(credentialID)))
	attestedData = append(attestedData, credentialID...)
	attestedData = append(attestedData, coseKey...)
	attestation, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": attestedData})
	if err != nil {
		t.Fatal(err)
	}
	registration := makeCredential(id, map[string]string{
		"clientDataJSON": encode(clientData("webauthn.create", id)), "attestationObject": encode(attestation),
	})
	post("register/verify", "http://localhost:4173", registration, http.StatusConflict)
	post("register/verify", origin, registration, http.StatusOK)
	post("register/verify", origin, registration, http.StatusConflict)

	assert := func(id string, flags byte, counter byte, want int) {
		t.Helper()
		data := clientData("webauthn.get", id)
		hash := sha256.Sum256(data)
		authData := append(rpHash[:], flags, 0, 0, 0, counter)
		signed := sha256.Sum256(append(bytes.Clone(authData), hash[:]...))
		sig, err := ecdsa.SignASN1(rand.Reader, key, signed[:])
		if err != nil {
			t.Fatal(err)
		}
		post("unlock/verify", origin, makeCredential(id, map[string]string{
			"clientDataJSON": encode(data), "authenticatorData": encode(authData),
			"signature": encode(sig), "userHandle": encode([]byte(user.ID)),
		}), want)
	}
	assert(challenge(post("unlock/options", origin, struct{}{}, http.StatusOK)), 0x01, 1, http.StatusBadRequest)
	id = challenge(post("unlock/options", origin, struct{}{}, http.StatusOK))
	assert(id, 0x05, 1, http.StatusOK)
	assert(id, 0x05, 1, http.StatusConflict)

	post("unlock/options", "HTTP://LOCALHOST:5173", struct{}{}, http.StatusOK)

	deletePasskeys := func(body any, want int) {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodDelete, env.server.URL+"/api/me/passkeys", bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := env.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		payload, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("DELETE /api/me/passkeys status %d, want %d: %s", res.StatusCode, want, payload)
		}
	}

	deletePasskeys(map[string]string{"passcode": "9999"}, http.StatusUnprocessableEntity)
	post("unlock/options", origin, struct{}{}, http.StatusOK)

	deletePasskeys(map[string]string{"passcode": "1234"}, http.StatusOK)
	post("unlock/options", origin, struct{}{}, http.StatusNotFound)

	id = challenge(post("register/options", origin, map[string]string{"passcode": "1234"}, http.StatusOK))
	registration = makeCredential(id, map[string]string{
		"clientDataJSON": encode(clientData("webauthn.create", id)), "attestationObject": encode(attestation),
	})
	post("register/verify", origin, registration, http.StatusOK)
	post("unlock/options", origin, struct{}{}, http.StatusOK)

	rotateBody, err := json.Marshal(map[string]string{"current_passcode": "1234", "new_passcode": "5678"})
	if err != nil {
		t.Fatal(err)
	}
	rotateReq, err := http.NewRequest(http.MethodPut, env.server.URL+"/api/me/passcode", bytes.NewReader(rotateBody))
	if err != nil {
		t.Fatal(err)
	}
	rotateReq.Header.Set("Authorization", "Bearer "+token)
	rotateReq.Header.Set("Content-Type", "application/json")
	rotateRes, err := env.server.Client().Do(rotateReq)
	if err != nil {
		t.Fatal(err)
	}
	rotateRes.Body.Close()
	if rotateRes.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/me/passcode status = %d, want 200", rotateRes.StatusCode)
	}
	post("unlock/options", origin, struct{}{}, http.StatusNotFound)
}

func TestPasskeyOriginNormalizationAndProdLocalhostDisabled(t *testing.T) {
	t.Parallel()
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))

	devSvc := newPasskeyService(discardLog, "", "")
	if devSvc.origins["http://localhost:5173"] == nil || devSvc.origins["http://localhost:4173"] == nil {
		t.Fatal("expected localhost dev origins when both webHost and extraOrigins are empty")
	}

	prodSvc := newPasskeyService(discardLog, "App.KeBen.VN", "")
	if prodSvc.origins["http://localhost:5173"] != nil || prodSvc.origins["http://localhost:4173"] != nil {
		t.Fatal("production passkey service must not allow localhost origins when webHost is configured")
	}
	rp := prodSvc.origins["https://app.keben.vn"]
	if rp == nil || rp.Config.RPID != "app.keben.vn" {
		t.Fatalf("expected normalized lowercase https://app.keben.vn RP, got %+v", rp)
	}

	extraSvc := newPasskeyService(discardLog, "", "HTTPS://Alt.KeBen.VN:8443")
	if extraSvc.origins["http://localhost:5173"] != nil || extraSvc.origins["http://localhost:4173"] != nil {
		t.Fatal("passkey service must not seed localhost when extraOrigins is configured")
	}
	altRP := extraSvc.origins["https://alt.keben.vn:8443"]
	if altRP == nil || altRP.Config.RPID != "alt.keben.vn" {
		t.Fatalf("expected normalized https://alt.keben.vn:8443 RP, got %+v", altRP)
	}
}
