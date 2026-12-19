package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"keben/internal/safety"
	"keben/internal/store"
)

type caseRoutesTestEnv struct {
	store       *store.Store
	dataDir     string
	handler     *Handler
	caseHandler *CaseHandler
	mux         *http.ServeMux
}

func setupCaseRouteTestEnv(t *testing.T, webhookURL string) *caseRoutesTestEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(st, log)
	ch := newCaseHandler(st, log, webhookURL)
	mux := http.NewServeMux()
	mux.Handle("/", h.Routes())
	ch.registerRoutes(mux, h)

	t.Cleanup(ch.closeAlerts)

	return &caseRoutesTestEnv{
		store:       st,
		dataDir:     dir,
		handler:     h,
		caseHandler: ch,
		mux:         mux,
	}
}

func seedRouteTestSchool(t *testing.T, st *store.Store, id, name string) {
	t.Helper()
	ctx := context.Background()
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO schools (id, name, level, sla_orange_mins, sla_yellow_mins, created_at)
			 VALUES (?, ?, 'thpt', 240, 1440, ?)`,
			id, name, store.FormatTime(time.Now().UTC()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed school %s: %v", id, err)
	}
}

func seedRouteTestUserAndToken(t *testing.T, st *store.Store, id, username, role, schoolID, anonCode string) (store.User, string) {
	t.Helper()
	ctx := context.Background()
	password := "pass-123456"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	var nullableSchool sql.NullString
	if schoolID != "" {
		nullableSchool = sql.NullString{String: schoolID, Valid: true}
	}
	var nullableAnon sql.NullString
	if anonCode != "" {
		nullableAnon = sql.NullString{String: anonCode, Valid: true}
	}

	err = st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, prefs_json, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, '{}', 'active', ?)`,
			id, username, username, string(hash), role, nullableSchool, nullableAnon, store.FormatTime(time.Now().UTC()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed user %s: %v", id, err)
	}

	user, token, err := st.Login(ctx, username, password)
	if err != nil {
		t.Fatalf("login %s: %v", username, err)
	}
	return user, token
}

func seedRouteCounselorSchool(t *testing.T, st *store.Store, counselorID, schoolID string) {
	t.Helper()
	ctx := context.Background()
	err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO counselor_schools (user_id, school_id, created_at) VALUES (?, ?, ?)`,
			counselorID, schoolID, store.FormatTime(time.Now().UTC()),
		)
		return err
	})
	if err != nil {
		t.Fatalf("seed counselor_school: %v", err)
	}
}

func doCaseJSONRequest(t *testing.T, handler http.Handler, method, path, token, body string, wantStatus int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != wantStatus {
		t.Fatalf("%s %s returned status %d, want %d: %s", method, path, res.Code, wantStatus, res.Body.String())
	}
	return res
}

func assertNoSensitiveIDKeys(t *testing.T, rawJSON string) {
	t.Helper()
	if strings.Contains(rawJSON, `"reporter_id"`) {
		t.Fatalf("JSON unexpectedly leaked reporter_id: %s", rawJSON)
	}
	if strings.Contains(rawJSON, `"sender_id"`) {
		t.Fatalf("JSON unexpectedly leaked sender_id: %s", rawJSON)
	}
}

func TestCaseRoutesCrossRoleRBACAndRedaction(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	seedRouteTestSchool(t, env.store, "sch_2", "THPT 2")

	_, stu1Token := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-R1111111")
	_, stu2Token := seedRouteTestUserAndToken(t, env.store, "stu_2", "stu2", store.RoleStudent, "sch_1", "KB-R2222222")
	_, stu3Token := seedRouteTestUserAndToken(t, env.store, "stu_3", "stu3", store.RoleStudent, "sch_2", "KB-R3333333")
	coun1, coun1Token := seedRouteTestUserAndToken(t, env.store, "coun_1", "coun1", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_1")
	_, staff1Token := seedRouteTestUserAndToken(t, env.store, "stf_1", "staff1", store.RoleSchoolStaff, "sch_1", "")

	doCaseJSONRequest(t, env.mux, "GET", "/api/cases", "", "", http.StatusUnauthorized)

	res1 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stu1Token, `{"category":"cyberbullying","description":"online threats"}`, http.StatusCreated)
	var case1 store.Case
	if err := json.Unmarshal(res1.Body.Bytes(), &case1); err != nil {
		t.Fatal(err)
	}
	res2 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stu1Token, `{"category":"other","description":"unescalated note"}`, http.StatusCreated)
	var case2 store.Case
	if err := json.Unmarshal(res2.Body.Bytes(), &case2); err != nil {
		t.Fatal(err)
	}
	res3 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stu3Token, `{"category":"physical_assault","description":"hallway fight"}`, http.StatusCreated)
	var case3 store.Case
	if err := json.Unmarshal(res3.Body.Bytes(), &case3); err != nil {
		t.Fatal(err)
	}

	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases", stu1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases/"+case1.ID, stu1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/events", stu1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases", stu1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap", stu1Token, "", http.StatusForbidden)

	doCaseJSONRequest(t, env.mux, "GET", "/api/cases/"+case1.ID, stu2Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+case1.ID+"/messages", stu2Token, `{"body":"peek"}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+case1.ID+"/attachments", stu2Token, `{"sha256_hash":"`+strings.Repeat("a", 64)+`"}`, http.StatusForbidden)

	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases?school_id=sch_2", coun1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases/"+case3.ID, coun1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+case3.ID, coun1Token, `{"status":"accepted"}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "POST", "/api/counselor/cases/"+case3.ID+"/messages", coun1Token, `{"body":"hi"}`, http.StatusForbidden)

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases", staff1Token, `{"category":"other"}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases", staff1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases/"+case1.ID, staff1Token, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "POST", "/api/school/cases/"+case1.ID+"/messages", staff1Token, `{"body":"hi"}`, http.StatusForbidden)

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+case1.ID+"/messages", stu1Token, `{"body":"Please check this"}`, http.StatusCreated)
	patchRes := doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+case1.ID, coun1Token, `{"escalated_to_school":true}`, http.StatusOK)
	assertNoSensitiveIDKeys(t, patchRes.Body.String())

	counListRes := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases?school_id=sch_1&lane=yellow&status=new", coun1Token, "", http.StatusOK)
	assertNoSensitiveIDKeys(t, counListRes.Body.String())
	var filteredCounselorCases []store.Case
	if err := json.Unmarshal(counListRes.Body.Bytes(), &filteredCounselorCases); err != nil {
		t.Fatal(err)
	}
	if len(filteredCounselorCases) != 1 || filteredCounselorCases[0].ID != case1.ID {
		t.Fatalf("expected only yellow case1 in filtered counselor queue, got %+v", filteredCounselorCases)
	}

	counDetailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases/"+case1.ID, coun1Token, "", http.StatusOK)
	assertNoSensitiveIDKeys(t, counDetailRes.Body.String())

	counMsgRes := doCaseJSONRequest(t, env.mux, "POST", "/api/counselor/cases/"+case1.ID+"/messages", coun1Token, `{"body":"Counselor reply"}`, http.StatusCreated)
	assertNoSensitiveIDKeys(t, counMsgRes.Body.String())

	staffListRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases", staff1Token, "", http.StatusOK)
	assertNoSensitiveIDKeys(t, staffListRes.Body.String())
	var schoolCases []store.Case
	if err := json.Unmarshal(staffListRes.Body.Bytes(), &schoolCases); err != nil {
		t.Fatal(err)
	}
	if len(schoolCases) != 1 || schoolCases[0].ID != case1.ID || schoolCases[0].ID == case2.ID {
		t.Fatalf("expected only escalated case1 for school staff, got %+v", schoolCases)
	}

	staffDetailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases/"+case1.ID, staff1Token, "", http.StatusOK)
	assertNoSensitiveIDKeys(t, staffDetailRes.Body.String())

	staffMsgRes := doCaseJSONRequest(t, env.mux, "POST", "/api/school/cases/"+case1.ID+"/messages", staff1Token, `{"body":"School reviewing"}`, http.StatusCreated)
	assertNoSensitiveIDKeys(t, staffMsgRes.Body.String())
}

func TestWitnessAndCaseCreateHTTP(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-WIT88888")

	res := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{
		"is_witness": true,
		"category": "other",
		"description": "Witnessed verbal harassment",
		"incident_location": "Courtyard",
		"occurred_at": "2026-12-03T09:00:00Z"
	}`, http.StatusCreated)
	var created store.Case
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !created.IsWitness || created.Lane != store.LaneYellow {
		t.Fatalf("expected witness yellow case, got is_witness=%v lane=%s", created.IsWitness, created.Lane)
	}

	listRes := doCaseJSONRequest(t, env.mux, "GET", "/api/cases", stuToken, "", http.StatusOK)
	var list []store.Case
	if err := json.Unmarshal(listRes.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("unexpected student case list: %v, err=%v", list, err)
	}

	detailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/cases/"+created.ID, stuToken, "", http.StatusOK)
	var detail store.CaseDetail
	if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil || detail.Case.ID != created.ID {
		t.Fatalf("unexpected student case detail: %+v, err=%v", detail, err)
	}

	for attempt := 0; attempt < 4; attempt++ {
		doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"other"}`, http.StatusCreated)
	}
	rateLimitedRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"other"}`, http.StatusTooManyRequests)
	if rateLimitedRes.Header().Get("Retry-After") != "600" {
		t.Fatalf("expected Retry-After=600 on POST /api/cases 429, got %q", rateLimitedRes.Header().Get("Retry-After"))
	}
}

func TestAttachmentRoutesMultipartJSONAndUnder18RedAlert(t *testing.T) {
	t.Parallel()
	alertsCh := make(chan RedAlertPayload, 4)
	webhookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer req.Body.Close()
		var payload RedAlertPayload
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		alertsCh <- payload
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(webhookServer.Close)

	env := setupCaseRouteTestEnv(t, webhookServer.URL)
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-ATT99999")

	caseRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"cyberbullying"}`, http.StatusCreated)
	var createdCase store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}
	if createdCase.Lane != store.LaneYellow {
		t.Fatalf("expected yellow case, got %s", createdCase.Lane)
	}

	hashOnly := strings.Repeat("b", 64)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+createdCase.ID+"/attachments", stuToken, fmt.Sprintf(`{"sha256_hash":%q,"metadata_note":"hash only"}`, hashOnly), http.StatusCreated)

	sendMultipart := func(fileBytes []byte, sensitive string, wantStatus int) *httptest.ResponseRecorder {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if sensitive != "" {
			_ = writer.WriteField("sensitive_under_18", sensitive)
		}
		_ = writer.WriteField("metadata_note", "multipart evidence")
		part, err := writer.CreateFormFile("file", "evidence.bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(fileBytes); err != nil {
			t.Fatal(err)
		}
		_ = writer.Close()

		req := httptest.NewRequest("POST", "/api/cases/"+createdCase.ID+"/attachments", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+stuToken)
		res := httptest.NewRecorder()
		env.mux.ServeHTTP(res, req)
		if res.Code != wantStatus {
			t.Fatalf("multipart attachment returned %d, want %d: %s", res.Code, wantStatus, res.Body.String())
		}
		return res
	}

	safeBytes := []byte("ordinary evidence file")
	safeRes := sendMultipart(safeBytes, "false", http.StatusCreated)
	var safeAtt store.CaseAttachment
	if err := json.Unmarshal(safeRes.Body.Bytes(), &safeAtt); err != nil {
		t.Fatal(err)
	}
	if safeAtt.FilePath == "" {
		t.Fatalf("expected file_path for normal multipart attachment")
	}

	oversized := make([]byte, store.MaxAttachmentBytes+1)
	sendMultipart(oversized, "false", http.StatusRequestEntityTooLarge)

	sensBytes := []byte("sensitive under-18 payload")
	sensSum := sha256.Sum256(sensBytes)
	sensRes := sendMultipart(sensBytes, "true", http.StatusCreated)
	var sensAtt store.CaseAttachment
	if err := json.Unmarshal(sensRes.Body.Bytes(), &sensAtt); err != nil {
		t.Fatal(err)
	}
	if sensAtt.FilePath != "" || sensAtt.SHA256Hash != hex.EncodeToString(sensSum[:]) {
		t.Fatalf("expected empty file_path and valid sha256 on sensitive attachment, got %+v", sensAtt)
	}

	entries, err := os.ReadDir(filepath.Join(env.dataDir, "evidence", createdCase.ID))
	if err != nil {
		t.Fatalf("read evidence dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != safeAtt.ID {
		t.Fatalf("sensitive attachment wrote unexpected file to disk: %v", entries)
	}

	detailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/cases/"+createdCase.ID, stuToken, "", http.StatusOK)
	var detail store.CaseDetail
	if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Case.Lane != store.LaneRed {
		t.Fatalf("expected case lane escalated to red, got %s", detail.Case.Lane)
	}

	select {
	case alert := <-alertsCh:
		if alert.CaseCode != createdCase.CaseCode || alert.Lane != store.LaneRed || alert.SchoolID != "sch_1" {
			t.Fatalf("unexpected red alert payload: %+v", alert)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for red alert webhook after sensitive under-18 escalation")
	}
}

func TestCounselorRoutesStateMachineAndAuditHTTP(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")

	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-SM111111")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_1", "coun1", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_1")

	res := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"physical_assault"}`, http.StatusCreated)
	var c store.Case
	if err := json.Unmarshal(res.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}

	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases/"+c.ID, counToken, "", http.StatusOK)

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+c.ID, counToken, `{"status":"pending_verification"}`, http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+c.ID, counToken, `{"status":"closed"}`, http.StatusBadRequest)

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+c.ID, counToken, `{"status":"accepted"}`, http.StatusOK)
	closedRes := doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+c.ID, counToken, `{"status":"closed","resolution_note":"Resolved with counselor support"}`, http.StatusOK)
	var closedCase store.Case
	if err := json.Unmarshal(closedRes.Body.Bytes(), &closedCase); err != nil {
		t.Fatal(err)
	}
	if closedCase.Status != store.CaseStatusClosed {
		t.Fatalf("expected closed status, got %s", closedCase.Status)
	}

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+c.ID, counToken, `{"status":"in_progress"}`, http.StatusBadRequest)

	logs, err := env.store.ListAuditLogs(context.Background(), "case", c.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, entry := range logs {
		seen[entry.Action] = true
	}
	for _, action := range []string{"case_created", "view_case", "case_updated"} {
		if !seen[action] {
			t.Fatalf("missing audit log action %q: %+v", action, logs)
		}
	}
}

func TestSchoolCaseAndHeatmapHTTP(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	_, staffToken := seedRouteTestUserAndToken(t, env.store, "stf_1", "staff1", store.RoleSchoolStaff, "sch_1", "")

	doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap?days=abc", staffToken, "", http.StatusBadRequest)

	for index := 0; index < 9; index++ {
		_, token := seedRouteTestUserAndToken(
			t, env.store,
			fmt.Sprintf("stu_hm_%d", index),
			fmt.Sprintf("stuhm%d", index),
			store.RoleStudent,
			"sch_1",
			fmt.Sprintf("KB-HMHTTP%02d", index),
		)
		doCaseJSONRequest(t, env.mux, "POST", "/api/cases", token, `{
			"category":"cyberbullying",
			"incident_location":"Courtyard",
			"occurred_at":"2026-12-03T13:30:00Z"
		}`, http.StatusCreated)
	}

	belowRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap?days=30", staffToken, "", http.StatusOK)
	var belowHeatmap store.SchoolHeatmap
	if err := json.Unmarshal(belowRes.Body.Bytes(), &belowHeatmap); err != nil {
		t.Fatal(err)
	}
	if belowHeatmap.SufficientSample || len(belowHeatmap.ByCategory) != 0 {
		t.Fatalf("expected insufficient sample below 10 reporters, got %+v", belowHeatmap)
	}

	_, token10 := seedRouteTestUserAndToken(t, env.store, "stu_hm_9", "stuhm9", store.RoleStudent, "sch_1", "KB-HMHTTP09")
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases", token10, `{
		"category":"cyberbullying",
		"incident_location":"Courtyard",
		"occurred_at":"2026-12-03T13:30:00Z"
	}`, http.StatusCreated)

	aboveRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap?days=30", staffToken, "", http.StatusOK)
	var aboveHeatmap store.SchoolHeatmap
	if err := json.Unmarshal(aboveRes.Body.Bytes(), &aboveHeatmap); err != nil {
		t.Fatal(err)
	}
	if !aboveHeatmap.SufficientSample || aboveHeatmap.DistinctReporters != 10 || len(aboveHeatmap.ByLocation) != 1 || aboveHeatmap.ByLocation[0].Key != "Courtyard" {
		t.Fatalf("unexpected sufficient heatmap: %+v", aboveHeatmap)
	}
}

func TestSSERedAlertAndLiveStream(t *testing.T) {
	t.Parallel()
	alertsCh := make(chan RedAlertPayload, 2)
	webhookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer req.Body.Close()
		var payload RedAlertPayload
		_ = json.NewDecoder(req.Body).Decode(&payload)
		alertsCh <- payload
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(webhookServer.Close)

	env := setupCaseRouteTestEnv(t, webhookServer.URL)
	env.caseHandler.keepaliveInterval = 25 * time.Millisecond

	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	seedRouteTestSchool(t, env.store, "sch_2", "THPT 2")

	_, stu1Token := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-SSE11111")
	coun1, coun1Token := seedRouteTestUserAndToken(t, env.store, "coun_1", "coun1", store.RoleCounselor, "", "")
	coun2, coun2Token := seedRouteTestUserAndToken(t, env.store, "coun_2", "coun2", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_1")
	seedRouteCounselorSchool(t, env.store, coun2.ID, "sch_2")

	apiServer := httptest.NewServer(env.mux)
	t.Cleanup(apiServer.Close)

	type sseFrame struct {
		event string
		data  string
	}

	connectSSE := func(token string) (<-chan sseFrame, <-chan bool, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiServer.URL+"/api/counselor/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("SSE returned %d", resp.StatusCode)
		}
		if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("unexpected SSE Content-Type: %q", resp.Header.Get("Content-Type"))
		}

		frames := make(chan sseFrame, 8)
		pings := make(chan bool, 8)
		go func() {
			defer resp.Body.Close()
			scanner := bufio.NewScanner(resp.Body)
			var currentEvent string
			for scanner.Scan() {
				line := scanner.Text()
				switch {
				case line == ": ping":
					select {
					case pings <- true:
					default:
					}
				case strings.HasPrefix(line, "event: "):
					currentEvent = strings.TrimPrefix(line, "event: ")
				case strings.HasPrefix(line, "data: "):
					frames <- sseFrame{event: currentEvent, data: strings.TrimPrefix(line, "data: ")}
					currentEvent = ""
				}
			}
		}()
		return frames, pings, cancel
	}

	frames1, pings1, cancel1 := connectSSE(coun1Token)
	defer cancel1()
	frames2, _, cancel2 := connectSSE(coun2Token)
	defer cancel2()

	select {
	case <-pings1:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE : ping keepalive")
	}

	createReq, err := http.NewRequest(
		http.MethodPost,
		apiServer.URL+"/api/cases",
		strings.NewReader(`{"category":"self_harm","imminent_danger":true,"description":"help"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Authorization", "Bearer "+stu1Token)
	createReq.Header.Set("Content-Type", "application/json")
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var createdCase store.Case
	_ = json.NewDecoder(createResp.Body).Decode(&createdCase)
	_ = createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/cases returned %d", createResp.StatusCode)
	}

	select {
	case frame := <-frames1:
		if frame.event != "red_case_created" {
			t.Fatalf("expected red_case_created event, got %+v", frame)
		}
		assertNoSensitiveIDKeys(t, frame.data)
		var ev CaseEvent
		if err := json.Unmarshal([]byte(frame.data), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.CaseID != createdCase.ID || ev.SchoolID != "sch_1" || ev.Lane != store.LaneRed {
			t.Fatalf("unexpected SSE event payload: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for red_case_created on counselor 1 SSE stream")
	}

	msgReq, err := http.NewRequest(
		http.MethodPost,
		apiServer.URL+"/api/cases/"+createdCase.ID+"/messages",
		strings.NewReader(`{"body":"I am near the office"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	msgReq.Header.Set("Authorization", "Bearer "+stu1Token)
	msgReq.Header.Set("Content-Type", "application/json")
	msgResp, err := http.DefaultClient.Do(msgReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = msgResp.Body.Close()
	if msgResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST message returned %d", msgResp.StatusCode)
	}

	select {
	case frame := <-frames1:
		if frame.event != "case_message" {
			t.Fatalf("expected case_message event, got %+v", frame)
		}
		var ev CaseEvent
		if err := json.Unmarshal([]byte(frame.data), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.SenderRole != store.RoleStudent || ev.CaseID != createdCase.ID {
			t.Fatalf("unexpected case_message SSE payload: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for case_message on counselor 1 SSE stream")
	}

	select {
	case unexpected := <-frames2:
		t.Fatalf("counselor 2 received event for unassigned school: %+v", unexpected)
	case <-time.After(100 * time.Millisecond):
	}

	select {
	case alert := <-alertsCh:
		if alert.CaseCode != createdCase.CaseCode || alert.Lane != store.LaneRed {
			t.Fatalf("unexpected webhook alert: %+v", alert)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for red alert webhook")
	}
}

func TestRedAlertDispatcher(t *testing.T) {
	t.Parallel()
	noop := NewRedAlertDispatcher("", nil)
	if err := noop.Dispatch(context.Background(), store.Case{CaseCode: "KB-NOOP11", Lane: store.LaneRed}); err != nil {
		t.Fatalf("empty webhookURL should be a no-op, got err=%v", err)
	}

	failingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(failingServer.Close)

	dispatcher := NewRedAlertDispatcher(failingServer.URL, nil)
	dispatcher.SetHTTPClient(&http.Client{Timeout: time.Second})
	err := dispatcher.Dispatch(context.Background(), store.Case{
		CaseCode:  "KB-ERR111",
		SchoolID:  "sch_1",
		Category:  store.CategorySelfHarm,
		Lane:      store.LaneRed,
		SLADueAt:  "2026-12-03T08:40:00.000000Z",
		CreatedAt: "2026-12-03T08:25:00.000000Z",
	})
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("expected non-2xx webhook error, got %v", err)
	}
}

func TestAttachmentPreflightErrors(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")

	_, stu1Token := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-PRE11111")
	_, stu2Token := seedRouteTestUserAndToken(t, env.store, "stu_2", "stu2", store.RoleStudent, "sch_1", "KB-PRE22222")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_1", "coun1", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_1")

	caseRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stu1Token, `{"category":"cyberbullying"}`, http.StatusCreated)
	var createdCase store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}

	validAttachment := fmt.Sprintf(`{"sha256_hash":%q,"metadata_note":"note"}`, strings.Repeat("c", 64))

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/case_missing_id/attachments", stu1Token, validAttachment, http.StatusNotFound)

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+createdCase.ID+"/attachments", stu2Token, validAttachment, http.StatusForbidden)

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+createdCase.ID, counToken, `{"status":"closed","resolution_note":"Closed"}`, http.StatusOK)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+createdCase.ID+"/attachments", stu1Token, validAttachment, http.StatusBadRequest)
}

func TestCaseHubCloseAndPostCloseSubscribe(t *testing.T) {
	t.Parallel()
	hub := NewCaseHub()
	hub.Close()
	hub.Close()

	select {
	case <-hub.Done():
	default:
		t.Fatal("expected CaseHub.Done() to be closed after Close()")
	}

	eventsCh, unsubscribe := hub.Subscribe([]string{"sch_1"})
	defer unsubscribe()

	if _, open := <-eventsCh; open {
		t.Fatal("expected Subscribe on closed CaseHub to return an already-closed channel")
	}
	hub.Publish("sch_1", CaseEvent{Type: "red_case_created", CaseID: "case_1", SchoolID: "sch_1"})
}

func TestCounselorSSEShutdownCompletesImmediately(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedRouteTestSchool(t, st, "sch_1", "THPT 1")
	coun, counToken := seedRouteTestUserAndToken(t, st, "coun_1", "coun1", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, st, coun.ID, "sch_1")

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(st, log)
	t.Cleanup(handler.Close)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}

	srv := &http.Server{
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	srv.RegisterOnShutdown(handler.Shutdown)

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/api/counselor/events", nil)
	if err != nil {
		t.Fatalf("http.NewRequest() error = %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+counToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/counselor/events error = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	connectedLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read SSE handshake error = %v", err)
	}
	if strings.TrimSpace(connectedLine) != ": connected" {
		t.Fatalf("unexpected SSE handshake line = %q", connectedLine)
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	start := time.Now()
	shutErr := srv.Shutdown(shutCtx)
	elapsed := time.Since(start)
	if shutErr != nil {
		t.Fatalf("srv.Shutdown() error = %v (elapsed=%v)", shutErr, elapsed)
	}
	if elapsed >= time.Second {
		t.Fatalf("srv.Shutdown() took %v, want < 1s", elapsed)
	}

	eofDone := make(chan error, 1)
	go func() {
		_, readErr := io.Copy(io.Discard, reader)
		eofDone <- readErr
	}()
	select {
	case readErr := <-eofDone:
		if readErr != nil {
			t.Fatalf("SSE stream read error after shutdown = %v", readErr)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE client stream to close after shutdown")
	}

	if serveErr := <-serveErrCh; !errors.Is(serveErr, http.ErrServerClosed) {
		t.Fatalf("srv.Serve() error = %v, want http.ErrServerClosed", serveErr)
	}
}

func TestListCounselorSchoolsRoute(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_b", "THPT Beta")
	seedRouteTestSchool(t, env.store, "sch_a2", "THPT Alpha")
	seedRouteTestSchool(t, env.store, "sch_a1", "THPT Alpha")
	seedRouteTestSchool(t, env.store, "sch_other", "THPT Gamma")

	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_a1", "KB-SCH11111")
	_, staffToken := seedRouteTestUserAndToken(t, env.store, "stf_1", "staff1", store.RoleSchoolStaff, "sch_a1", "")
	coun1, coun1Token := seedRouteTestUserAndToken(t, env.store, "coun_1", "coun1", store.RoleCounselor, "", "")
	coun2, coun2Token := seedRouteTestUserAndToken(t, env.store, "coun_2", "coun2", store.RoleCounselor, "", "")

	if _, err := env.store.ListCounselorSchools(context.Background(), ""); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty counselorID, got %v", err)
	}
	if _, err := env.store.ListCounselorSchools(context.Background(), "   "); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("expected ErrValidation for whitespace counselorID, got %v", err)
	}

	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/schools", "", "", http.StatusUnauthorized)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/schools", stuToken, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/schools", staffToken, "", http.StatusForbidden)

	emptyRes := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/schools", coun1Token, "", http.StatusOK)
	if trimmed := strings.TrimSpace(emptyRes.Body.String()); trimmed != "[]" {
		t.Fatalf("expected empty JSON array [], got %s", trimmed)
	}

	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_b")
	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_a2")
	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_a1")
	seedRouteCounselorSchool(t, env.store, coun2.ID, "sch_other")

	res1 := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/schools", coun1Token, "", http.StatusOK)
	var got1 []store.School
	if err := json.Unmarshal(res1.Body.Bytes(), &got1); err != nil {
		t.Fatalf("unmarshal counselor 1 schools: %v", err)
	}
	if len(got1) != 3 {
		t.Fatalf("expected 3 assigned schools for counselor 1, got %d: %+v", len(got1), got1)
	}
	wantOrder := []struct {
		id   string
		name string
	}{
		{id: "sch_a1", name: "THPT Alpha"},
		{id: "sch_a2", name: "THPT Alpha"},
		{id: "sch_b", name: "THPT Beta"},
	}
	for i, want := range wantOrder {
		if got1[i].ID != want.id || got1[i].Name != want.name {
			t.Fatalf("school[%d] = (%s, %s), want (%s, %s)", i, got1[i].ID, got1[i].Name, want.id, want.name)
		}
		if got1[i].Level != store.SchoolLevelTHPT || got1[i].SLAOrangeMins != 240 || got1[i].SLAYellowMins != 1440 || got1[i].CreatedAt == "" {
			t.Fatalf("unexpected school metadata at index %d: %+v", i, got1[i])
		}
	}

	res2 := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/schools", coun2Token, "", http.StatusOK)
	var got2 []store.School
	if err := json.Unmarshal(res2.Body.Bytes(), &got2); err != nil {
		t.Fatalf("unmarshal counselor 2 schools: %v", err)
	}
	if len(got2) != 1 || got2[0].ID != "sch_other" {
		t.Fatalf("expected only sch_other for counselor 2, got %+v", got2)
	}
}

func TestCounselorPatchRedEscalationWebhookAndSSE(t *testing.T) {
	t.Parallel()
	alertsCh := make(chan RedAlertPayload, 4)
	webhookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer req.Body.Close()
		var payload RedAlertPayload
		_ = json.NewDecoder(req.Body).Decode(&payload)
		alertsCh <- payload
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(webhookServer.Close)

	env := setupCaseRouteTestEnv(t, webhookServer.URL)
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-PATCH11")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_1", "coun1", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_1")

	res := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"cyberbullying"}`, http.StatusCreated)
	var created store.Case
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	apiSrv := httptest.NewServer(env.mux)
	t.Cleanup(apiSrv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/api/counselor/events", nil)
	sseReq.Header.Set("Authorization", "Bearer "+counToken)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()

	frames := make(chan struct{ event, data string }, 8)
	connected := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		var ev string
		signaled := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == ": connected" && !signaled {
				signaled = true
				close(connected)
			} else if strings.HasPrefix(line, "event: ") {
				ev = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				frames <- struct{ event, data string }{event: ev, data: strings.TrimPrefix(line, "data: ")}
				ev = ""
			}
		}
	}()
	<-connected

	patchReq, _ := http.NewRequest(
		http.MethodPatch,
		apiSrv.URL+"/api/counselor/cases/"+created.ID,
		strings.NewReader(`{"status":"new","lane":"red","lane_reason":"Escalated during triage"}`),
	)
	patchReq.Header.Set("Authorization", "Bearer "+counToken)
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH upgrade to red status = %d, want 200", patchResp.StatusCode)
	}

	select {
	case alert := <-alertsCh:
		if alert.CaseCode != created.CaseCode || alert.Lane != store.LaneRed {
			t.Fatalf("unexpected red alert webhook payload: %+v", alert)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for red alert webhook on counselor lane upgrade")
	}

	select {
	case frame := <-frames:
		if frame.event != "red_case_escalated" {
			t.Fatalf("expected red_case_escalated SSE event, got %+v", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for red_case_escalated SSE event")
	}

	patchReq2, _ := http.NewRequest(
		http.MethodPatch,
		apiSrv.URL+"/api/counselor/cases/"+created.ID,
		strings.NewReader(`{"status":"accepted"}`),
	)
	patchReq2.Header.Set("Authorization", "Bearer "+counToken)
	patchReq2.Header.Set("Content-Type", "application/json")
	patchResp2, err := http.DefaultClient.Do(patchReq2)
	if err != nil {
		t.Fatal(err)
	}
	_ = patchResp2.Body.Close()
	if patchResp2.StatusCode != http.StatusOK {
		t.Fatalf("PATCH status=accepted status = %d, want 200", patchResp2.StatusCode)
	}

	select {
	case frame := <-frames:
		if frame.event != "case_updated" {
			t.Fatalf("expected case_updated SSE event, got %+v", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for case_updated SSE event")
	}
}

func TestRedAlertDispatcherRetriesAndShutdown(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) < 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	d := NewRedAlertDispatcher(srv.URL, nil)
	d.SetRetryDelays([]time.Duration{5 * time.Millisecond, 10 * time.Millisecond})
	if err := d.Dispatch(context.Background(), store.Case{CaseCode: "KB-RET1", Lane: store.LaneRed}); err != nil {
		t.Fatalf("Dispatch() retry error = %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}

	var badAttempts atomic.Int32
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		badAttempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(badSrv.Close)

	dBad := NewRedAlertDispatcher(badSrv.URL, nil)
	dBad.SetRetryDelays([]time.Duration{5 * time.Millisecond, 10 * time.Millisecond})
	if err := dBad.Dispatch(context.Background(), store.Case{CaseCode: "KB-RET400", Lane: store.LaneRed}); err == nil {
		t.Fatal("expected error for 400 webhook")
	}
	if badAttempts.Load() != 1 {
		t.Fatalf("400 should not retry: attempts = %d, want 1", badAttempts.Load())
	}

	st, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hungReleased := make(chan struct{})
	hungSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-hungReleased:
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(func() {
		close(hungReleased)
		hungSrv.Close()
	})

	h := NewWithConfig(st, nil, Config{RedAlertWebhookURL: hungSrv.URL})
	h.cases.alertShutdownGrace = 50 * time.Millisecond
	h.cases.alertShutdownHard = 200 * time.Millisecond
	h.cases.dispatchRedAlert(store.Case{CaseCode: "KB-SHUT1", Lane: store.LaneRed})

	start := time.Now()
	h.Close()
	if elapsed := time.Since(start); elapsed > h.cases.alertShutdownGrace+500*time.Millisecond {
		t.Fatalf("Handler.Close() took %v, expected bounded grace shutdown", elapsed)
	}
}

func TestAttachmentRateLimitAndCaseMessageRateLimit(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_1", "THPT 1")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_1", "stu1", store.RoleStudent, "sch_1", "KB-RL11111")
	_, stu2Token := seedRouteTestUserAndToken(t, env.store, "stu_2", "stu2", store.RoleStudent, "sch_1", "KB-RL22222")

	caseRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"cyberbullying"}`, http.StatusCreated)
	var c store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	caseRes2 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stu2Token, `{"category":"cyberbullying"}`, http.StatusCreated)
	var c2 store.Case
	if err := json.Unmarshal(caseRes2.Body.Bytes(), &c2); err != nil {
		t.Fatal(err)
	}

	validAtt := fmt.Sprintf(`{"sha256_hash":%q,"sensitive_under_18":true}`, strings.Repeat("a", 64))
	for i := range attachmentUserAttemptsPerMinute {
		res := doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/attachments", stuToken, validAtt, http.StatusCreated)
		var att store.CaseAttachment
		if err := json.Unmarshal(res.Body.Bytes(), &att); err != nil {
			t.Fatal(err)
		}
		if !att.SensitiveUnder18 {
			t.Fatalf("attempt %d: expected sensitive_under_18=true", i)
		}
	}
	rec429 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/attachments", stuToken, validAtt, http.StatusTooManyRequests)
	if rec429.Header().Get("Retry-After") != "60" {
		t.Fatalf("expected Retry-After=60 on attachment 429, got %q", rec429.Header().Get("Retry-After"))
	}
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c2.ID+"/attachments", stu2Token, validAtt, http.StatusCreated)

	var multiBuf bytes.Buffer
	mw := multipart.NewWriter(&multiBuf)
	for i := range maxMultipartParts + 2 {
		_ = mw.WriteField(fmt.Sprintf("extra_%d", i), "x")
	}
	_ = mw.Close()
	reqMulti := httptest.NewRequest(http.MethodPost, "/api/cases/"+c2.ID+"/attachments", &multiBuf)
	reqMulti.Header.Set("Content-Type", mw.FormDataContentType())
	reqMulti.Header.Set("Authorization", "Bearer "+stu2Token)
	recMulti := httptest.NewRecorder()
	env.mux.ServeHTTP(recMulti, reqMulti)
	if recMulti.Code != http.StatusBadRequest {
		t.Fatalf("excessive multipart parts status = %d, want 400: %s", recMulti.Code, recMulti.Body.String())
	}

	now := time.Now()
	env.handler.now = func() time.Time { return now }

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/messages", stuToken, `{"body":"ping 0"}`, http.StatusCreated)
	dupMsg429 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/messages", stuToken, `{"body":"  PING  0 "}`, http.StatusTooManyRequests)
	if !strings.Contains(dupMsg429.Body.String(), "duplicate message") {
		t.Fatalf("expected duplicate message 429, got %s", dupMsg429.Body.String())
	}
	for i := 1; i < caseMessageStudentBurstLimit; i++ {
		doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/messages", stuToken, fmt.Sprintf(`{"body":"ping %d"}`, i), http.StatusCreated)
	}
	burstMsg429 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/messages", stuToken, `{"body":"ping burst"}`, http.StatusTooManyRequests)
	if burstMsg429.Header().Get("Retry-After") != "6" || !strings.Contains(burstMsg429.Body.String(), "sending too fast") {
		t.Fatalf("expected burst 429 with Retry-After=6, got Retry-After=%q body=%s", burstMsg429.Header().Get("Retry-After"), burstMsg429.Body.String())
	}

	now = now.Add(caseMessageBurstWindow)
	for i := caseMessageStudentBurstLimit; i < caseMessageStudentAttemptsPerMinute; i++ {
		now = now.Add(2 * time.Second)
		doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/messages", stuToken, fmt.Sprintf(`{"body":"ping %d"}`, i), http.StatusCreated)
	}
	now = now.Add(2 * time.Second)
	msg429 := doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c.ID+"/messages", stuToken, `{"body":"ping overflow"}`, http.StatusTooManyRequests)
	if msg429.Header().Get("Retry-After") != "20" {
		t.Fatalf("expected Retry-After=20 on message 429, got %q", msg429.Header().Get("Retry-After"))
	}
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+c2.ID+"/messages", stu2Token, `{"body":"ping"}`, http.StatusCreated)
}

func TestAssignedToNameScopedToCounselorEndpointsOnly(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	ctx := context.Background()
	seedRouteTestSchool(t, env.store, "sch_name", "THPT Tên TVV")

	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_n1", "stun1", store.RoleStudent, "sch_name", "KB-NM11111")
	_, staffToken := seedRouteTestUserAndToken(t, env.store, "stf_n1", "stfn1", store.RoleSchoolStaff, "sch_name", "")

	c1, err := env.store.CreateCounselorForSchool(ctx, "coun.named", "  Cô Minh  ", "pass-123456", "sch_name")
	if err != nil {
		t.Fatalf("CreateCounselorForSchool(c1) error = %v", err)
	}
	_, c1Token, err := env.store.Login(ctx, c1.Username, "pass-123456")
	if err != nil {
		t.Fatalf("Login(c1) error = %v", err)
	}

	c2, err := env.store.CreateCounselorForSchool(ctx, "coun.fallback", "   ", "pass-123456", "sch_name")
	if err != nil {
		t.Fatalf("CreateCounselorForSchool(c2) error = %v", err)
	}

	createdRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuToken, `{"category":"cyberbullying"}`, http.StatusCreated)
	var created store.Case
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	patchBody := fmt.Sprintf(`{"assigned_to":%q,"escalated_to_school":true}`, c1.ID)
	patchRes := doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+created.ID, c1Token, patchBody, http.StatusOK)
	var patched store.Case
	if err := json.Unmarshal(patchRes.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.AssignedToName != "Cô Minh" {
		t.Fatalf("PATCH assigned_to_name = %q, want %q", patched.AssignedToName, "Cô Minh")
	}

	cListRes := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases", c1Token, "", http.StatusOK)
	var cList []store.Case
	if err := json.Unmarshal(cListRes.Body.Bytes(), &cList); err != nil || len(cList) != 1 {
		t.Fatalf("unexpected counselor list: %v, err=%v", cList, err)
	}
	if cList[0].AssignedToName != "Cô Minh" {
		t.Fatalf("counselor list assigned_to_name = %q, want %q", cList[0].AssignedToName, "Cô Minh")
	}

	cDetailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases/"+created.ID, c1Token, "", http.StatusOK)
	var cDetail store.CaseDetail
	if err := json.Unmarshal(cDetailRes.Body.Bytes(), &cDetail); err != nil {
		t.Fatal(err)
	}
	if cDetail.Case.AssignedToName != "Cô Minh" {
		t.Fatalf("counselor detail assigned_to_name = %q, want %q", cDetail.Case.AssignedToName, "Cô Minh")
	}

	for _, tc := range []struct {
		name  string
		path  string
		token string
	}{
		{name: "student list", path: "/api/cases", token: stuToken},
		{name: "student detail", path: "/api/cases/" + created.ID, token: stuToken},
		{name: "school list", path: "/api/school/cases", token: staffToken},
		{name: "school detail", path: "/api/school/cases/" + created.ID, token: staffToken},
	} {
		rec := doCaseJSONRequest(t, env.mux, "GET", tc.path, tc.token, "", http.StatusOK)
		raw := rec.Body.String()
		if strings.Contains(raw, "assigned_to_name") || strings.Contains(raw, "Cô Minh") {
			t.Fatalf("%s leaked assigned_to_name in JSON: %s", tc.name, raw)
		}
	}

	patchBody2 := fmt.Sprintf(`{"assigned_to":%q}`, c2.ID)
	patchRes2 := doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+created.ID, c1Token, patchBody2, http.StatusOK)
	var patched2 store.Case
	if err := json.Unmarshal(patchRes2.Body.Bytes(), &patched2); err != nil {
		t.Fatal(err)
	}
	if patched2.AssignedToName != "coun.fallback" {
		t.Fatalf("PATCH fallback assigned_to_name = %q, want %q", patched2.AssignedToName, "coun.fallback")
	}

	patchUnassign := doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+created.ID, c1Token, `{"assigned_to":""}`, http.StatusOK)
	if strings.Contains(patchUnassign.Body.String(), "assigned_to_name") {
		t.Fatalf("unassigned case unexpectedly included assigned_to_name: %s", patchUnassign.Body.String())
	}
}

func TestStudentCloseCaseRoute(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_close", "THPT Đóng Hồ Sơ")
	_, ownerToken := seedRouteTestUserAndToken(t, env.store, "stu_owner", "stu.owner", store.RoleStudent, "sch_close", "HS-OWN1")
	_, otherToken := seedRouteTestUserAndToken(t, env.store, "stu_other", "stu.other", store.RoleStudent, "sch_close", "HS-OTH1")

	createdRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases",
		ownerToken,
		`{"category":"cyberbullying","description":"Bị trêu trong nhóm lớp"}`,
		http.StatusCreated,
	)
	var created store.Case
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/close", otherToken, `{}`, http.StatusForbidden)

	eventsCh, unsubscribe := env.caseHandler.hub.Subscribe([]string{"sch_close"})
	defer unsubscribe()

	closedRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases/"+created.ID+"/close",
		ownerToken,
		`{"note":"Mọi việc đã ổn, em cảm ơn."}`,
		http.StatusOK,
	)
	var closed store.Case
	if err := json.Unmarshal(closedRes.Body.Bytes(), &closed); err != nil {
		t.Fatal(err)
	}
	if closed.Status != store.CaseStatusClosed {
		t.Fatalf("status = %q, want %q", closed.Status, store.CaseStatusClosed)
	}
	if closed.ResolutionNote != "Mọi việc đã ổn, em cảm ơn." {
		t.Fatalf("resolution_note = %q", closed.ResolutionNote)
	}
	if closed.ClosedAt == "" {
		t.Fatal("expected closed_at to be set")
	}

	select {
	case ev := <-eventsCh:
		if ev.Type != "case_updated" || ev.CaseID != created.ID {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected SSE case_updated event when student closes case")
	}

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/close", ownerToken, `{}`, http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/messages", ownerToken, `{"body":"Nhắn thêm"}`, http.StatusBadRequest)
}

func TestStudentDeleteClosedCaseRoute(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_del", "THPT Xóa Hồ Sơ")
	_, ownerToken := seedRouteTestUserAndToken(t, env.store, "stu_del_owner", "stu.del.owner", store.RoleStudent, "sch_del", "HS-DEL1")
	_, otherToken := seedRouteTestUserAndToken(t, env.store, "stu_del_other", "stu.del.other", store.RoleStudent, "sch_del", "HS-DEL2")
	_, counselorToken := seedRouteTestUserAndToken(t, env.store, "cns_del", "cns.del", store.RoleCounselor, "", "")

	createdRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases",
		ownerToken,
		`{"category":"cyberbullying","description":"Hồ sơ sẽ đóng và xóa"}`,
		http.StatusCreated,
	)
	var created store.Case
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/messages", ownerToken, `{"body":"Tin nhắn thử"}`, http.StatusCreated)

	openDeleteRes := doCaseJSONRequest(
		t,
		env.mux,
		"DELETE",
		"/api/cases/"+created.ID,
		ownerToken,
		fmt.Sprintf(`{"confirm_case_code":%q}`, created.CaseCode),
		http.StatusBadRequest,
	)
	if !strings.Contains(openDeleteRes.Body.String(), "only closed cases can be deleted") {
		t.Fatalf("unexpected open delete response: %s", openDeleteRes.Body.String())
	}

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/close", ownerToken, `{"note":"Ổn rồi"}`, http.StatusOK)

	doCaseJSONRequest(
		t,
		env.mux,
		"DELETE",
		"/api/cases/"+created.ID,
		otherToken,
		fmt.Sprintf(`{"confirm_case_code":%q}`, created.CaseCode),
		http.StatusForbidden,
	)
	doCaseJSONRequest(
		t,
		env.mux,
		"DELETE",
		"/api/cases/"+created.ID,
		counselorToken,
		fmt.Sprintf(`{"confirm_case_code":%q}`, created.CaseCode),
		http.StatusForbidden,
	)
	wrongCodeRes := doCaseJSONRequest(
		t,
		env.mux,
		"DELETE",
		"/api/cases/"+created.ID,
		ownerToken,
		`{"confirm_case_code":"KB-WRONG"}`,
		http.StatusBadRequest,
	)
	if !strings.Contains(wrongCodeRes.Body.String(), "confirm_case_code") {
		t.Fatalf("unexpected wrong confirm_case_code response: %s", wrongCodeRes.Body.String())
	}

	eventsCh, unsubscribe := env.caseHandler.hub.Subscribe([]string{"sch_del"})
	defer unsubscribe()

	deletedRes := doCaseJSONRequest(
		t,
		env.mux,
		"DELETE",
		"/api/cases/"+created.ID,
		ownerToken,
		fmt.Sprintf(`{"confirm_case_code":%q}`, " "+strings.ToLower(created.CaseCode)+" "),
		http.StatusOK,
	)
	var deletedPayload struct {
		Status   string `json:"status"`
		CaseID   string `json:"case_id"`
		CaseCode string `json:"case_code"`
	}
	if err := json.Unmarshal(deletedRes.Body.Bytes(), &deletedPayload); err != nil {
		t.Fatal(err)
	}
	if deletedPayload.Status != "deleted" || deletedPayload.CaseID != created.ID || deletedPayload.CaseCode != created.CaseCode {
		t.Fatalf("unexpected delete response payload: %+v", deletedPayload)
	}

	select {
	case ev := <-eventsCh:
		if ev.Type != "case_deleted" || ev.CaseID != created.ID {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected SSE case_deleted event when student deletes closed case")
	}

	doCaseJSONRequest(t, env.mux, "GET", "/api/cases/"+created.ID, ownerToken, "", http.StatusNotFound)
	doCaseJSONRequest(
		t,
		env.mux,
		"DELETE",
		"/api/cases/"+created.ID,
		ownerToken,
		fmt.Sprintf(`{"confirm_case_code":%q}`, created.CaseCode),
		http.StatusNotFound,
	)
}

func TestFollowUpCrisisCaseMessageAutoEscalatesRedAndBypassesSpam(t *testing.T) {
	t.Parallel()
	var webhookCalls atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		webhookCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer webhookSrv.Close()

	env := setupCaseRouteTestEnv(t, webhookSrv.URL)
	seedRouteTestSchool(t, env.store, "sch_esc", "THPT Leo Thang")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_esc", "stuesc", store.RoleStudent, "sch_esc", "KB-ESC0001")

	createdRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases",
		stuToken,
		`{"category":"other","save_only":true,"description":"Em bị trêu ở lớp"}`,
		http.StatusCreated,
	)
	var created store.Case
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Lane != store.LaneGreen {
		t.Fatalf("initial lane = %q, want %q", created.Lane, store.LaneGreen)
	}

	for i := range caseMessageStudentBurstLimit {
		doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/messages", stuToken, fmt.Sprintf(`{"body":"Cập nhật %d"}`, i), http.StatusCreated)
	}
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/messages", stuToken, `{"body":"Tin bị chặn burst"}`, http.StatusTooManyRequests)

	eventsCh, unsubscribe := env.caseHandler.hub.Subscribe([]string{"sch_esc"})
	defer unsubscribe()

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/messages", stuToken, `{"body":"Cứu em với, em đang bị đánh"}`, http.StatusCreated)

	detailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/cases/"+created.ID, stuToken, "", http.StatusOK)
	var detail store.CaseDetail
	if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Case.Lane != store.LaneRed {
		t.Fatalf("expected follow-up crisis message to escalate case to red, got %q", detail.Case.Lane)
	}

	sawRedEscalation := false
	for range 2 {
		select {
		case ev := <-eventsCh:
			if ev.Type == "red_case_escalated" && ev.CaseID == created.ID && ev.Lane == store.LaneRed {
				sawRedEscalation = true
			}
		case <-time.After(time.Second):
		}
	}
	if !sawRedEscalation {
		t.Fatal("expected SSE red_case_escalated event")
	}

	env.caseHandler.alertWG.Wait()
	if webhookCalls.Load() < 1 {
		t.Fatalf("expected red alert webhook to be dispatched, calls = %d", webhookCalls.Load())
	}
}

func TestCaseHubReplayPriorityEvictionAndSpamNormalization(t *testing.T) {
	t.Parallel()
	hub := NewCaseHub()
	now := time.Now().UTC()
	hub.now = func() time.Time { return now }

	hub.Publish("sch_1", CaseEvent{Type: "case_updated", CaseID: "c1", SchoolID: "sch_1", Lane: store.LaneYellow})
	hub.Publish("sch_2", CaseEvent{Type: "red_case_created", CaseID: "c2", SchoolID: "sch_2", Lane: store.LaneRed})
	hub.Publish("sch_1", CaseEvent{Type: "red_case_created", CaseID: "c3", SchoolID: "sch_1", Lane: store.LaneRed})

	ch, replayed, unsub := hub.SubscribeFrom([]string{"sch_1"}, 1)
	defer unsub()
	if len(replayed) != 1 || replayed[0].CaseID != "c3" || replayed[0].ID != 3 {
		t.Fatalf("unexpected replay after id=1 for sch_1: %+v", replayed)
	}

	for i := range sseChannelBuffer {
		hub.Publish("sch_1", CaseEvent{
			Type:     "case_updated",
			CaseID:   fmt.Sprintf("fill_%d", i),
			SchoolID: "sch_1",
			Lane:     store.LaneGreen,
		})
	}
	hub.Publish("sch_1", CaseEvent{
		Type:     "red_case_created",
		CaseID:   "urgent_red",
		SchoolID: "sch_1",
		Lane:     store.LaneRed,
	})

	var lastDeliveredID uint64
	drained := 0
	for ev := range ch {
		lastDeliveredID = ev.ID
		drained++
	}
	if drained != sseChannelBuffer {
		t.Fatalf("expected slow subscriber channel to close cleanly after %d buffered events, got %d", sseChannelBuffer, drained)
	}

	_, reconnectReplay, reconnectUnsub := hub.SubscribeFrom([]string{"sch_1"}, lastDeliveredID)
	defer reconnectUnsub()
	if len(reconnectReplay) != 1 || reconnectReplay[0].CaseID != "urgent_red" {
		t.Fatalf("expected reconnect replay after overflow to deliver urgent_red without loss, got %+v", reconnectReplay)
	}

	d1, ok1 := hashChatSpamText("ping 0")
	d2, ok2 := hashChatSpamText("  PING 0!!! ")
	d3, ok3 := hashChatSpamText("pi\u200Bng 0...")
	d4, ok4 := hashChatSpamText("ping 1")
	if !ok1 || !ok2 || !ok3 || !ok4 || d1 != d2 || d1 != d3 || d1 == d4 {
		t.Fatal("punctuation and zero-width padding must normalize to the same spam digest")
	}

	longA := strings.Repeat("abc ", 200)
	longB := "  " + strings.Repeat("ABC   ", 200) + "!!!"
	ld1, lok1 := hashChatSpamText(longA)
	ld2, lok2 := hashChatSpamText(longB)
	if !lok1 || !lok2 || ld1 != ld2 {
		t.Fatal("long messages exceeding stack buffer must normalize identically")
	}

	var pubWG sync.WaitGroup
	orderedCh, _, unsubOrdered, err := hub.SubscribeSessionFrom("usr_ord", "tok_ord", []string{"sch_conc"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubOrdered()

	for p := range 4 {
		pubWG.Add(1)
		go func(worker int) {
			defer pubWG.Done()
			for i := range 8 {
				hub.Publish("sch_conc", CaseEvent{
					Type:     "case_updated",
					CaseID:   fmt.Sprintf("c_%d_%d", worker, i),
					SchoolID: "sch_conc",
					Lane:     store.LaneYellow,
				})
			}
		}(p)
	}
	for s := range 4 {
		pubWG.Add(1)
		go func(idx int) {
			defer pubWG.Done()
			uid := fmt.Sprintf("usr_churn_%d", idx)
			_, _, unsub, subErr := hub.SubscribeSessionFrom(uid, "tok_"+uid, []string{"sch_conc"}, 0)
			if subErr != nil {
				return
			}
			hub.DisconnectUser(uid)
			unsub()
		}(s)
	}
	pubWG.Wait()

	var prevID uint64
	for range 32 {
		ev := <-orderedCh
		if ev.ID <= prevID {
			t.Fatalf("expected strictly increasing event IDs, got %d after %d", ev.ID, prevID)
		}
		prevID = ev.ID
	}
}

func TestETagConditionalRequestsPaginationAndLargeStreamingAttachment(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	routes := env.handler.Routes()
	ctx := context.Background()

	seedRouteTestSchool(t, env.store, "sch_etag", "THPT ETag")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_etag", "stu_etag", store.RoleStudent, "sch_etag", "KB-ETAG1111")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_etag", "coun_etag", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_etag")
	_, staffToken := seedRouteTestUserAndToken(t, env.store, "stf_etag", "staff_etag", store.RoleSchoolStaff, "sch_etag", "")

	res1 := doCaseJSONRequest(t, routes, "POST", "/api/cases", stuToken, `{"category":"cyberbullying","description":"case one"}`, http.StatusCreated)
	var case1 store.Case
	if err := json.Unmarshal(res1.Body.Bytes(), &case1); err != nil {
		t.Fatal(err)
	}
	res2 := doCaseJSONRequest(t, routes, "POST", "/api/cases", stuToken, `{"category":"other","description":"case two"}`, http.StatusCreated)
	var case2 store.Case
	if err := json.Unmarshal(res2.Body.Bytes(), &case2); err != nil {
		t.Fatal(err)
	}
	doCaseJSONRequest(t, routes, "PATCH", "/api/counselor/cases/"+case1.ID, counToken, `{"escalated_to_school":true}`, http.StatusOK)
	doCaseJSONRequest(t, routes, "POST", "/api/checkins", stuToken, `{"mood_level":4,"note":"steady"}`, http.StatusCreated)
	doCaseJSONRequest(t, routes, "POST", "/api/assessments/who5", stuToken, `{"q1":3,"q2":3,"q3":3,"q4":3,"q5":3}`, http.StatusCreated)

	assertETag304 := func(path, token string) {
		t.Helper()
		first := doCaseJSONRequest(t, routes, "GET", path, token, "", http.StatusOK)
		etag := first.Header().Get("ETag")
		if !strings.HasPrefix(etag, `W/"`) {
			t.Fatalf("GET %s ETag = %q, want weak ETag", path, etag)
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-None-Match", etag)
		second := httptest.NewRecorder()
		routes.ServeHTTP(second, req)
		if second.Code != http.StatusNotModified {
			t.Fatalf("conditional GET %s status = %d, want 304", path, second.Code)
		}
		if second.Body.Len() != 0 {
			t.Fatalf("conditional GET %s body len = %d, want 0", path, second.Body.Len())
		}
		if second.Header().Get("ETag") != etag {
			t.Fatalf("conditional GET %s ETag = %q, want %q", path, second.Header().Get("ETag"), etag)
		}
	}

	countViewCaseLogs := func(caseID, actorID string) int {
		t.Helper()
		logs, err := env.store.ListAuditLogs(ctx, "case", caseID, 100)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, entry := range logs {
			if entry.Action == "view_case" && entry.ActorID == actorID {
				count++
			}
		}
		return count
	}

	assertETag304("/api/me", stuToken)
	assertETag304("/api/cases", stuToken)
	assertETag304("/api/cases/"+case1.ID, stuToken)
	assertETag304("/api/counselor/schools", counToken)
	assertETag304("/api/counselor/cases", counToken)

	counViewsBefore := countViewCaseLogs(case1.ID, coun.ID)
	assertETag304("/api/counselor/cases/"+case1.ID, counToken)
	if got := countViewCaseLogs(case1.ID, coun.ID); got != counViewsBefore+2 {
		t.Fatalf("counselor view_case audit logs after 200+304 = %d, want %d", got, counViewsBefore+2)
	}

	assertETag304("/api/school/cases", staffToken)
	staffViewsBefore := countViewCaseLogs(case1.ID, "stf_etag")
	assertETag304("/api/school/cases/"+case1.ID, staffToken)
	if got := countViewCaseLogs(case1.ID, "stf_etag"); got != staffViewsBefore+2 {
		t.Fatalf("school view_case audit logs after 200+304 = %d, want %d", got, staffViewsBefore+2)
	}

	assertETag304("/api/school/heatmap", staffToken)
	assertETag304("/api/school/mood-summary", staffToken)
	assertETag304("/api/checkins", stuToken)
	assertETag304("/api/assessments/who5", stuToken)

	var page0 []store.Case
	page0Res := doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?limit=1&offset=0", counToken, "", http.StatusOK)
	if err := json.Unmarshal(page0Res.Body.Bytes(), &page0); err != nil {
		t.Fatal(err)
	}
	var page1 []store.Case
	page1Res := doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?limit=1&offset=1", counToken, "", http.StatusOK)
	if err := json.Unmarshal(page1Res.Body.Bytes(), &page1); err != nil {
		t.Fatal(err)
	}
	var page2 []store.Case
	page2Res := doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?limit=1&offset=2", counToken, "", http.StatusOK)
	if err := json.Unmarshal(page2Res.Body.Bytes(), &page2); err != nil {
		t.Fatal(err)
	}
	if len(page0) != 1 || len(page1) != 1 || len(page2) != 0 || page0[0].ID == page1[0].ID {
		t.Fatalf("unexpected counselor pagination results: p0=%+v p1=%+v p2=%+v", page0, page1, page2)
	}
	doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?limit=0", counToken, "", http.StatusBadRequest)
	doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?offset=-1", counToken, "", http.StatusBadRequest)
	doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?offset=10000", counToken, "", http.StatusOK)
	doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?offset=10001", counToken, "", http.StatusBadRequest)
	doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?offset=999999999", counToken, "", http.StatusBadRequest)
	doCaseJSONRequest(t, routes, "GET", "/api/counselor/cases?limit=abc", counToken, "", http.StatusBadRequest)

	assertNoStagingTempFiles := func() {
		t.Helper()
		entries, err := os.ReadDir(env.dataDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".att-stage-") {
				t.Fatalf("unexpected leftover staging temp file: %s", entry.Name())
			}
		}
	}

	largePayload := bytes.Repeat([]byte("evidence line 0123456789abcdef\n"), 4500)
	largeSum := sha256.Sum256(largePayload)
	largeWantHash := hex.EncodeToString(largeSum[:])

	var mpBuf bytes.Buffer
	mpWriter := multipart.NewWriter(&mpBuf)
	filePart, err := mpWriter.CreateFormFile("file", "large_evidence.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filePart.Write(largePayload); err != nil {
		t.Fatal(err)
	}
	if err := mpWriter.Close(); err != nil {
		t.Fatal(err)
	}

	uploadReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+case1.ID+"/attachments", &mpBuf)
	uploadReq.Header.Set("Authorization", "Bearer "+stuToken)
	uploadReq.Header.Set("Content-Type", mpWriter.FormDataContentType())
	uploadRes := httptest.NewRecorder()
	routes.ServeHTTP(uploadRes, uploadReq)
	if uploadRes.Code != http.StatusCreated {
		t.Fatalf("large attachment upload status = %d, want 201: %s", uploadRes.Code, uploadRes.Body.String())
	}
	var uploadedAtt store.CaseAttachment
	if err := json.Unmarshal(uploadRes.Body.Bytes(), &uploadedAtt); err != nil {
		t.Fatal(err)
	}
	if uploadedAtt.SHA256Hash != largeWantHash {
		t.Fatalf("large attachment sha256 = %q, want %q", uploadedAtt.SHA256Hash, largeWantHash)
	}
	if uploadedAtt.FilePath == "" {
		t.Fatal("expected non-empty file_path for non-sensitive streamed attachment")
	}
	storedBytes, err := os.ReadFile(filepath.Join(env.dataDir, "evidence", case1.ID, uploadedAtt.ID))
	if err != nil {
		t.Fatalf("read stored streamed attachment: %v", err)
	}
	if !bytes.Equal(storedBytes, largePayload) {
		t.Fatalf("stored streamed attachment bytes mismatch: len=%d want=%d", len(storedBytes), len(largePayload))
	}
	assertNoStagingTempFiles()

	sensitivePayload := bytes.Repeat([]byte("sensitive stream bytes 9876543210\n"), 3200)
	sensSum := sha256.Sum256(sensitivePayload)
	sensWantHash := hex.EncodeToString(sensSum[:])

	var sensBuf bytes.Buffer
	sensWriter := multipart.NewWriter(&sensBuf)
	sensFilePart, err := sensWriter.CreateFormFile("file", "late_flag_sensitive.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sensFilePart.Write(sensitivePayload); err != nil {
		t.Fatal(err)
	}
	if err := sensWriter.WriteField("sensitive_under_18", "true"); err != nil {
		t.Fatal(err)
	}
	if err := sensWriter.Close(); err != nil {
		t.Fatal(err)
	}

	sensReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+case2.ID+"/attachments", &sensBuf)
	sensReq.Header.Set("Authorization", "Bearer "+stuToken)
	sensReq.Header.Set("Content-Type", sensWriter.FormDataContentType())
	sensRes := httptest.NewRecorder()
	routes.ServeHTTP(sensRes, sensReq)
	if sensRes.Code != http.StatusCreated {
		t.Fatalf("large late-flag sensitive upload status = %d, want 201: %s", sensRes.Code, sensRes.Body.String())
	}
	var sensAtt store.CaseAttachment
	if err := json.Unmarshal(sensRes.Body.Bytes(), &sensAtt); err != nil {
		t.Fatal(err)
	}
	if sensAtt.SHA256Hash != sensWantHash {
		t.Fatalf("sensitive attachment sha256 = %q, want %q", sensAtt.SHA256Hash, sensWantHash)
	}
	if sensAtt.FilePath != "" || !sensAtt.SensitiveUnder18 {
		t.Fatalf("sensitive attachment must never store file_path: %+v", sensAtt)
	}
	if _, err := os.Stat(filepath.Join(env.dataDir, "evidence", case2.ID)); !os.IsNotExist(err) {
		t.Fatalf("evidence directory for sensitive-only case should not exist, err=%v", err)
	}
	assertNoStagingTempFiles()
}

func TestMultipartSensitiveAuditAndMultiSchoolSSEReconnect(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	schA := "sch_ms_a"
	schB := "sch_ms_b_0"
	for i := 0; caseReplayShardIndex(schB) == caseReplayShardIndex(schA); i++ {
		schB = fmt.Sprintf("sch_ms_b_%d", i)
	}
	seedRouteTestSchool(t, env.store, schA, "THPT Multi A")
	seedRouteTestSchool(t, env.store, schB, "THPT Multi B")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_ms", "stums", store.RoleStudent, schA, "KB-MS11111")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_ms", "counms", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, schA)
	seedRouteCounselorSchool(t, env.store, coun.ID, schB)

	routes := env.mux
	t.Cleanup(env.caseHandler.hub.Close)
	t.Cleanup(env.handler.Close)
	caseRes := doCaseJSONRequest(t, routes, "POST", "/api/cases", stuToken, `{"category":"cyberbullying","description":"test"}`, http.StatusCreated)
	var createdCase store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}

	var dupBuf bytes.Buffer
	dupWriter := multipart.NewWriter(&dupBuf)
	if err := dupWriter.WriteField("sensitive_under_18", "true"); err != nil {
		t.Fatal(err)
	}
	dupFile, err := dupWriter.CreateFormFile("file", "spoof.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dupFile.Write([]byte("not a valid image payload")); err != nil {
		t.Fatal(err)
	}
	if err := dupWriter.WriteField("sensitive_under_18", "false"); err != nil {
		t.Fatal(err)
	}
	if err := dupWriter.Close(); err != nil {
		t.Fatal(err)
	}
	dupReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &dupBuf)
	dupReq.Header.Set("Authorization", "Bearer "+stuToken)
	dupReq.Header.Set("Content-Type", dupWriter.FormDataContentType())
	dupRec := httptest.NewRecorder()
	routes.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate sensitive_under_18 status = %d, want 400: %s", dupRec.Code, dupRec.Body.String())
	}

	largeIntimate := bytes.Repeat([]byte("intimate-bytes-never-touch-disk\n"), 3000)
	var noteBuf bytes.Buffer
	noteWriter := multipart.NewWriter(&noteBuf)
	if err := noteWriter.WriteField("metadata_note", "ảnh nóng bị quay lén"); err != nil {
		t.Fatal(err)
	}
	noteFile, err := noteWriter.CreateFormFile("file", "intimate.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noteFile.Write(largeIntimate); err != nil {
		t.Fatal(err)
	}
	if err := noteWriter.Close(); err != nil {
		t.Fatal(err)
	}
	noteReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &noteBuf)
	noteReq.Header.Set("Content-Type", noteWriter.FormDataContentType())
	noteRec := httptest.NewRecorder()
	parsedIn, ok := parseMultipartAttachment(noteRec, noteReq, filepath.Join(env.dataDir, "nonexistent-dir-must-not-stage"), false)
	if !ok {
		t.Fatalf("metadata_note intimate media should skip disk staging instead of failing: status=%d body=%s", noteRec.Code, noteRec.Body.String())
	}
	if parsedIn.Streamed == nil || parsedIn.Streamed.TempPath != "" || len(parsedIn.Streamed.Inline) != 0 {
		t.Fatalf("metadata_note intimate media must not stage to disk or inline: %+v", parsedIn.Streamed)
	}

	srv := httptest.NewServer(routes)
	t.Cleanup(srv.Close)

	hub := env.caseHandler.hub
	hub.Publish(schA, CaseEvent{Type: "case_updated", CaseID: "c1", SchoolID: schA, Lane: store.LaneYellow})
	c1EventID := fmt.Sprintf("%d", hub.nextEventID.Load())
	hub.Publish(schA, CaseEvent{Type: "case_updated", CaseID: "c2", SchoolID: schA, Lane: store.LaneYellow})

	shardB := &hub.replayShards[caseReplayShardIndex(schB)]
	shardB.mu.Lock()
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()

	respCh := make(chan *http.Response, 1)
	errCh := make(chan error, 1)
	go func() {
		req, reqErr := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/counselor/events", nil)
		if reqErr != nil {
			errCh <- reqErr
			return
		}
		req.Header.Set("Authorization", "Bearer "+counToken)
		req.Header.Set("Last-Event-ID", c1EventID)
		resp, doErr := srv.Client().Do(req)
		if doErr != nil {
			errCh <- doErr
			return
		}
		respCh <- resp
	}()

	waitSubDeadline := time.Now().Add(2 * time.Second)
	for {
		hub.mu.RLock()
		subCount := len(hub.bySchool[schA])
		hub.mu.RUnlock()
		if subCount > 0 {
			break
		}
		if time.Now().After(waitSubDeadline) {
			shardB.mu.Unlock()
			t.Fatal("timed out waiting for counselor SSE subscriber registration")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)

	hub.Publish(schA, CaseEvent{Type: "case_updated", CaseID: "c3_inflight", SchoolID: schA, Lane: store.LaneRed})
	pubBDone := make(chan struct{})
	go func() {
		defer close(pubBDone)
		hub.Publish(schB, CaseEvent{Type: "case_updated", CaseID: "c4_schoolB", SchoolID: schB, Lane: store.LaneYellow})
	}()
	time.Sleep(10 * time.Millisecond)
	shardB.mu.Unlock()
	<-pubBDone

	var sseResp *http.Response
	select {
	case sseResp = <-respCh:
	case reqErr := <-errCh:
		t.Fatalf("multi-school SSE request failed: %v", reqErr)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for multi-school SSE response")
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("multi-school SSE status = %d, want 200", sseResp.StatusCode)
	}

	seenCases := make(map[string]int)
	deliveredOrder := make([]string, 0, 3)
	reader := bufio.NewReader(sseResp.Body)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for len(seenCases) < 3 {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				return
			}
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			var ev CaseEvent
			if json.Unmarshal([]byte(data), &ev) == nil && ev.CaseID != "" {
				seenCases[ev.CaseID]++
				deliveredOrder = append(deliveredOrder, ev.CaseID)
			}
		}
	}()

	select {
	case <-readDone:
	case <-time.After(3 * time.Second):
		sseCancel()
		<-readDone
		t.Fatalf("multi-school SSE missed in-flight event; got %+v", seenCases)
	}
	sseCancel()
	for _, wantCase := range []string{"c2", "c3_inflight", "c4_schoolB"} {
		if seenCases[wantCase] != 1 {
			t.Fatalf("case %q delivered %d times, want 1 (all=%+v)", wantCase, seenCases[wantCase], seenCases)
		}
	}
	if !slices.Equal(deliveredOrder, []string{"c2", "c3_inflight", "c4_schoolB"}) {
		t.Fatalf("multi-school SSE delivery order = %v, want [c2 c3_inflight c4_schoolB]", deliveredOrder)
	}
}

func TestCaseResilienceLimitsRedCrisisExemptionAndCaseHubResync(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	env.handler.caseMessageIPLimit = 4
	seedRouteTestSchool(t, env.store, "sch_res", "THPT Resilience")

	_, stuFloodToken := seedRouteTestUserAndToken(t, env.store, "stu_flood", "stuflood", store.RoleStudent, "sch_res", "KB-FL11111")
	_, stuCrisisToken := seedRouteTestUserAndToken(t, env.store, "stu_crisis", "stucrisis", store.RoleStudent, "sch_res", "KB-CR11111")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_res", "counres", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_res")

	floodCaseRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuFloodToken, `{"category":"other","description":"normal"}`, http.StatusCreated)
	var floodCase store.Case
	if err := json.Unmarshal(floodCaseRes.Body.Bytes(), &floodCase); err != nil {
		t.Fatal(err)
	}
	crisisCaseRes := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuCrisisToken, `{"category":"other","description":"need help"}`, http.StatusCreated)
	var crisisCase store.Case
	if err := json.Unmarshal(crisisCaseRes.Body.Bytes(), &crisisCase); err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt < caseCreateUserAttemptsPerMinute; attempt++ {
		req := httptest.NewRequest(http.MethodPost, "/api/cases", strings.NewReader(`{"category":"other"}`))
		req.Header.Set("Authorization", "Bearer "+stuFloodToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("case create attempt %d status = %d", attempt+1, rec.Code)
		}
	}
	ramLimited := doCaseJSONRequest(t, env.mux, "POST", "/api/cases", stuFloodToken, `{"category":"other"}`, http.StatusTooManyRequests)
	if ramLimited.Header().Get("Retry-After") == "600" {
		t.Fatalf("expected RAM ceiling 429 before DB 600s limit, got Retry-After=%q", ramLimited.Header().Get("Retry-After"))
	}

	sharedSchoolIP := "203.0.113.55:40000"
	for i := 0; i < 4; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+floodCase.ID+"/messages", strings.NewReader(fmt.Sprintf(`{"body":"normal msg %d"}`, i)))
		req.RemoteAddr = sharedSchoolIP
		req.Header.Set("Authorization", "Bearer "+stuFloodToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("normal msg %d status = %d, want 201", i, rec.Code)
		}
	}

	blockedNormalReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+crisisCase.ID+"/messages", strings.NewReader(`{"body":"another normal message"}`))
	blockedNormalReq.RemoteAddr = sharedSchoolIP
	blockedNormalReq.Header.Set("Authorization", "Bearer "+stuCrisisToken)
	blockedNormalReq.Header.Set("Content-Type", "application/json")
	blockedNormalRec := httptest.NewRecorder()
	env.mux.ServeHTTP(blockedNormalRec, blockedNormalReq)
	if blockedNormalRec.Code != http.StatusTooManyRequests {
		t.Fatalf("normal msg over shared IP limit status = %d, want 429", blockedNormalRec.Code)
	}

	redCrisisReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+crisisCase.ID+"/messages", strings.NewReader(`{"body":"em muốn tự tử ngay bây giờ"}`))
	redCrisisReq.RemoteAddr = sharedSchoolIP
	redCrisisReq.Header.Set("Authorization", "Bearer "+stuCrisisToken)
	redCrisisReq.Header.Set("Content-Type", "application/json")
	redCrisisRec := httptest.NewRecorder()
	env.mux.ServeHTTP(redCrisisRec, redCrisisReq)
	if redCrisisRec.Code != http.StatusCreated {
		t.Fatalf("red crisis case message must bypass IP limit: status = %d body = %s", redCrisisRec.Code, redCrisisRec.Body.String())
	}

	var dupNoteBuf bytes.Buffer
	dupNoteWriter := multipart.NewWriter(&dupNoteBuf)
	_ = dupNoteWriter.WriteField("metadata_note", "first")
	_ = dupNoteWriter.WriteField("metadata_note", "second")
	_ = dupNoteWriter.Close()
	dupNoteReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+crisisCase.ID+"/attachments", &dupNoteBuf)
	dupNoteReq.Header.Set("Authorization", "Bearer "+stuCrisisToken)
	dupNoteReq.Header.Set("Content-Type", dupNoteWriter.FormDataContentType())
	dupNoteRec := httptest.NewRecorder()
	env.mux.ServeHTTP(dupNoteRec, dupNoteReq)
	if dupNoteRec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate metadata_note status = %d, want 400", dupNoteRec.Code)
	}

	for range maxConcurrentUploads {
		env.caseHandler.uploadSem <- struct{}{}
	}
	var busyBuf bytes.Buffer
	busyWriter := multipart.NewWriter(&busyBuf)
	_ = busyWriter.WriteField("metadata_note", "busy")
	_ = busyWriter.Close()
	busyReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+crisisCase.ID+"/attachments", &busyBuf)
	busyReq.Header.Set("Authorization", "Bearer "+stuCrisisToken)
	busyReq.Header.Set("Content-Type", busyWriter.FormDataContentType())
	busyRec := httptest.NewRecorder()
	env.mux.ServeHTTP(busyRec, busyReq)
	for range maxConcurrentUploads {
		<-env.caseHandler.uploadSem
	}
	if busyRec.Code != http.StatusServiceUnavailable || busyRec.Header().Get("Retry-After") != "5" {
		t.Fatalf("saturated upload semaphore status=%d retry=%q, want 503/5", busyRec.Code, busyRec.Header().Get("Retry-After"))
	}

	hub := env.caseHandler.hub
	for i := range maxReplayEventsPerSchool + 3 {
		hub.Publish("sch_res", CaseEvent{
			Type:     "case_updated",
			CaseID:   fmt.Sprintf("cas_res_%d", i),
			SchoolID: "sch_res",
			Lane:     store.LaneYellow,
		})
	}
	_, _, bootResync, bootFrame, bootBarrier, unsubBoot, err := hub.SubscribeSessionFromRaw(coun.ID, "tok_boot", []string{"sch_res"}, "deadbeef00000000-1")
	if err != nil {
		t.Fatal(err)
	}
	unsubBoot()
	if !bootResync || len(bootFrame) == 0 || bootBarrier == 0 || !strings.Contains(string(bootFrame), "event: resync") {
		t.Fatalf("expected resync on CaseHub boot mismatch: resync=%v barrier=%d frame=%q", bootResync, bootBarrier, string(bootFrame))
	}

	_, _, ovResync, ovFrame, ovBarrier, unsubOv, err := hub.SubscribeSessionFromRaw(coun.ID, "tok_ov", []string{"sch_res"}, hub.formatEventID(1))
	if err != nil {
		t.Fatal(err)
	}
	unsubOv()
	if !ovResync || len(ovFrame) == 0 || ovBarrier == 0 {
		t.Fatalf("expected resync on CaseHub ring overflow: resync=%v barrier=%d", ovResync, ovBarrier)
	}

	hub.Close()
	closedReq := httptest.NewRequest(http.MethodGet, "/api/counselor/events", nil)
	closedReq.Header.Set("Authorization", "Bearer "+counToken)
	closedRec := httptest.NewRecorder()
	env.mux.ServeHTTP(closedRec, closedReq)
	if closedRec.Code != http.StatusServiceUnavailable || closedRec.Header().Get("Retry-After") != "5" {
		t.Fatalf("closed CaseHub SSE status=%d retry=%q, want 503/5", closedRec.Code, closedRec.Header().Get("Retry-After"))
	}
}

type fixedChunkReader struct {
	data      []byte
	chunkSize int
}

func (r *fixedChunkReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	limit := min(len(p), r.chunkSize, len(r.data))
	n := copy(p[:limit], r.data[:limit])
	r.data = r.data[n:]
	return n, nil
}

func TestAttachmentEarlySniffPDFOffsetAndBootNonceFallback(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	schID := "sch_early_sniff"
	seedRouteTestSchool(t, env.store, schID, "THPT Early Sniff")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "usr_sniff_stu", "sniff_stu", store.RoleStudent, schID, "HS-SNIFF")

	caseRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, `{"category":"cyberbullying","description":"pdf upload test"}`, http.StatusCreated)
	var createdCase store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}

	pdfBytes := make([]byte, 8192)
	for i := 0; i < 600; i++ {
		pdfBytes[i] = byte((i*31)%251 + 1)
	}
	pdfBytes[0] = 0x00
	pdfBytes[1] = 0xff
	pdfBytes[2] = 0x00
	copy(pdfBytes[600:], "%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n")
	wantSum := sha256.Sum256(pdfBytes)
	wantHash := hex.EncodeToString(wantSum[:])

	for _, chunked := range []bool{false, true} {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("file", "offset.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(pdfBytes); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}

		rawMultipart := body.Bytes()
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/cases/"+createdCase.ID+"/attachments",
			&fixedChunkReader{data: rawMultipart, chunkSize: 512},
		)
		if chunked {
			req.ContentLength = -1
		} else {
			req.ContentLength = int64(len(rawMultipart))
		}
		req.Header.Set("Authorization", "Bearer "+stuToken)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("chunked=%v pdf at offset 600 status=%d, want 201: %s", chunked, rec.Code, rec.Body.String())
		}
		var att store.CaseAttachment
		if err := json.Unmarshal(rec.Body.Bytes(), &att); err != nil {
			t.Fatal(err)
		}
		if att.FilePath == "" {
			t.Fatalf("chunked=%v expected non-empty file_path for offset PDF, got %+v", chunked, att)
		}
		if att.MIMEType != "application/pdf" {
			t.Fatalf("chunked=%v mime_type=%q, want application/pdf", chunked, att.MIMEType)
		}
		if att.SHA256Hash != wantHash {
			t.Fatalf("chunked=%v sha256=%q, want %q", chunked, att.SHA256Hash, wantHash)
		}
		stored, err := os.ReadFile(filepath.Join(env.dataDir, att.FilePath))
		if err != nil {
			t.Fatalf("chunked=%v read stored file: %v", chunked, err)
		}
		if !bytes.Equal(stored, pdfBytes) {
			t.Fatalf("chunked=%v stored PDF bytes mismatch: got %d want %d", chunked, len(stored), len(pdfBytes))
		}
	}

	invalidBin := make([]byte, 8192)
	for i := range invalidBin {
		invalidBin[i] = byte((i * 17) & 0xff)
	}
	invalidBin[0] = 0x00
	invalidBin[1] = 0xfe
	var badBody bytes.Buffer
	badMW := multipart.NewWriter(&badBody)
	badPart, err := badMW.CreateFormFile("file", "bad.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := badPart.Write(invalidBin); err != nil {
		t.Fatal(err)
	}
	if err := badMW.Close(); err != nil {
		t.Fatal(err)
	}
	badReq := httptest.NewRequest(
		http.MethodPost,
		"/api/cases/"+createdCase.ID+"/attachments",
		&fixedChunkReader{data: badBody.Bytes(), chunkSize: 512},
	)
	badReq.ContentLength = -1
	badReq.Header.Set("Authorization", "Bearer "+stuToken)
	badReq.Header.Set("Content-Type", badMW.FormDataContentType())
	badRec := httptest.NewRecorder()
	env.mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("chunked invalid binary status=%d, want 400: %s", badRec.Code, badRec.Body.String())
	}

	hub := NewCaseHub()
	defer hub.Close()
	ev := CaseEvent{
		ID:        42,
		Type:      "case_updated",
		CaseID:    createdCase.ID,
		CaseCode:  createdCase.CaseCode,
		SchoolID:  schID,
		Lane:      store.LaneYellow,
		CreatedAt: "2026-12-09T00:00:00Z",
	}
	frame, err := ev.encodeSSEFrame(hub.bootNonce)
	if err != nil {
		t.Fatalf("encodeSSEFrame: %v", err)
	}
	wantPrefix := "id: " + hub.formatEventID(42) + "\nevent: case_updated\n"
	if !strings.HasPrefix(string(frame), wantPrefix) {
		t.Fatalf("encodeSSEFrame = %q, want prefix %q", string(frame), wantPrefix)
	}
}

func TestMultipartLateSensitiveCrossTurnAndTrimmedCaseID(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	t.Cleanup(env.caseHandler.hub.Close)
	t.Cleanup(env.handler.Close)

	schID := "sch_sens_order"
	seedRouteTestSchool(t, env.store, schID, "THPT Sensitive Order")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_sens_order", "stusensorder", store.RoleStudent, schID, "HS-SENS1")
	_, stuToken2 := seedRouteTestUserAndToken(t, env.store, "stu_sens_order_2", "stusensorder2", store.RoleStudent, schID, "HS-SENS2")

	htmlPayload := append([]byte("<!DOCTYPE html><html><body>"), bytes.Repeat([]byte("<p>evidence</p>"), 400)...)
	htmlPayload = append(htmlPayload, []byte("</body></html>")...)
	binPayload := make([]byte, 8192)
	for i := range binPayload {
		binPayload[i] = byte((i*29 + 7) & 0xff)
	}
	binPayload[0] = 0x1a
	binPayload[1] = 0x45
	binPayload[2] = 0xdf
	binPayload[3] = 0xa3
	largeBinPayload := bytes.Repeat(binPayload, 10)

	createCase := func(token, description string) store.Case {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"category":    store.CategoryCyberbullying,
			"description": description,
		})
		res := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", token, string(body), http.StatusCreated)
		var c store.Case
		if err := json.Unmarshal(res.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}

	uploadFileFirst := func(token, caseID, filename, partContentType string, payload []byte, fields map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		var part io.Writer
		var err error
		if partContentType != "" {
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
			hdr.Set("Content-Type", partContentType)
			part, err = mw.CreatePart(hdr)
		} else {
			part, err = mw.CreateFormFile("file", filename)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(payload); err != nil {
			t.Fatal(err)
		}
		for k, v := range fields {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+caseID+"/attachments", &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		return rec
	}

	assertSensitiveMetadataOnlyAndRed := func(name, token, caseID string, payload []byte, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: status = %d, want 201: %s", name, rec.Code, rec.Body.String())
		}
		var att store.CaseAttachment
		if err := json.Unmarshal(rec.Body.Bytes(), &att); err != nil {
			t.Fatalf("%s: decode attachment: %v", name, err)
		}
		wantSum := sha256.Sum256(payload)
		wantHash := hex.EncodeToString(wantSum[:])
		if att.SHA256Hash != wantHash {
			t.Fatalf("%s: sha256 = %q, want %q", name, att.SHA256Hash, wantHash)
		}
		if att.FilePath != "" || !att.SensitiveUnder18 {
			t.Fatalf("%s: expected metadata-only sensitive attachment, got %+v", name, att)
		}
		if _, err := os.Stat(filepath.Join(env.dataDir, "evidence", caseID)); !os.IsNotExist(err) {
			t.Fatalf("%s: evidence directory must not exist, err=%v", name, err)
		}
		detailRes := doCaseJSONRequest(t, env.mux, http.MethodGet, "/api/cases/"+caseID, token, "", http.StatusOK)
		var detail store.CaseDetail
		if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
			t.Fatalf("%s: decode case detail: %v", name, err)
		}
		if detail.Case.Lane != store.LaneRed {
			t.Fatalf("%s: case lane = %q, want %q", name, detail.Case.Lane, store.LaneRed)
		}
	}

	cFlag := createCase(stuToken, "hỗ trợ báo cáo")
	recFlag := uploadFileFirst(stuToken, cFlag.ID, "clip.html", "text/html", htmlPayload, map[string]string{
		"sensitive_under_18": "true",
	})
	assertSensitiveMetadataOnlyAndRed("file_before_sensitive_under_18", stuToken, cFlag.ID, htmlPayload, recFlag)

	cNote := createCase(stuToken, "hỗ trợ báo cáo")
	recNote := uploadFileFirst(stuToken, cNote.ID, "clip.mkv", "", binPayload, map[string]string{
		"metadata_note": "ảnh nóng bị quay lén",
	})
	assertSensitiveMetadataOnlyAndRed("file_before_sensitive_note", stuToken, cNote.ID, binPayload, recNote)

	extortionNote := "nó ép em chuyển tiền"
	if assess := safety.AnalyzeCaseMessageText(extortionNote); assess.Risk == safety.CaseRiskRed || assess.LatentFlags&safety.FlagExtortionThreat == 0 {
		t.Fatalf("expected latent FlagExtortionThreat for %q, got %+v", extortionNote, assess)
	}

	cDescCross := createCase(stuToken, "bạn chụp lén ảnh nóng")
	var directBuf bytes.Buffer
	directMW := multipart.NewWriter(&directBuf)
	directPart, err := directMW.CreateFormFile("file", "intimate_large.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := directPart.Write(largeBinPayload); err != nil {
		t.Fatal(err)
	}
	if err := directMW.WriteField("metadata_note", extortionNote); err != nil {
		t.Fatal(err)
	}
	if err := directMW.Close(); err != nil {
		t.Fatal(err)
	}
	directReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+cDescCross.ID+"/attachments", &directBuf)
	directReq.Header.Set("Content-Type", directMW.FormDataContentType())
	directRec := httptest.NewRecorder()
	caseLatent := safety.AnalyzeCaseContextDetailed(cDescCross.Description, cDescCross.IncidentLocation, cDescCross.OccurredAt).LatentFlags
	parsedCross, parsedOK := parseMultipartAttachmentResolved(
		directRec,
		directReq,
		filepath.Join(env.dataDir, "nonexistent-dir-must-not-stage"),
		false,
		false,
		caseLatent,
	)
	if !parsedOK || parsedCross.Streamed == nil || parsedCross.Streamed.TempPath != "" || len(parsedCross.Streamed.Inline) != 0 {
		t.Fatalf("case with latent FlagIntimateMedia must never stage >64KB file to disk: ok=%v status=%d streamed=%+v", parsedOK, directRec.Code, parsedCross.Streamed)
	}

	recDescCross := uploadFileFirst(stuToken, cDescCross.ID, "clip.mkv", "", largeBinPayload, map[string]string{
		"metadata_note": extortionNote,
	})
	assertSensitiveMetadataOnlyAndRed("cross_turn_desc_intimate_note_extortion", stuToken, cDescCross.ID, largeBinPayload, recDescCross)

	cDescImminent := createCase(stuToken, "em đang ở nhà vệ sinh")
	recDescImminent := uploadFileFirst(stuToken, cDescImminent.ID, "clip.html", "text/html", htmlPayload, map[string]string{
		"metadata_note": "bạn ấy chặn đánh em",
	})
	assertSensitiveMetadataOnlyAndRed("cross_turn_desc_imminent_note_violence", stuToken, cDescImminent.ID, htmlPayload, recDescImminent)

	cMsgCross := createCase(stuToken2, "em cần hỗ trợ")
	doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases/"+cMsgCross.ID+"/messages", stuToken2, `{"body":"bạn chụp lén ảnh nóng"}`, http.StatusCreated)
	recMsgCross := uploadFileFirst(stuToken2, cMsgCross.ID, "clip.html", "text/html", htmlPayload, map[string]string{
		"metadata_note": extortionNote,
	})
	assertSensitiveMetadataOnlyAndRed("cross_turn_prior_msg_intimate_note_extortion", stuToken2, cMsgCross.ID, htmlPayload, recMsgCross)

	cBenign := createCase(stuToken2, "trao đổi bình thường")
	recBenign := uploadFileFirst(stuToken2, cBenign.ID, "bad.bin", "", binPayload, map[string]string{
		"metadata_note": "tài liệu bình thường",
	})
	if recBenign.Code != http.StatusBadRequest {
		t.Fatalf("non-sensitive disallowed MIME with benign note status = %d, want 400: %s", recBenign.Code, recBenign.Body.String())
	}
	recHarmlessLatent := uploadFileFirst(stuToken2, cBenign.ID, "bad.bin", "", binPayload, map[string]string{
		"metadata_note": "bạn ấy cứ dọa em",
	})
	if recHarmlessLatent.Code != http.StatusBadRequest {
		t.Fatalf("non-sensitive disallowed MIME with unpaired latent note status = %d, want 400: %s", recHarmlessLatent.Code, recHarmlessLatent.Body.String())
	}

	entries, err := os.ReadDir(env.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".att-stage-") {
			t.Fatalf("found leftover staging file %s", entry.Name())
		}
	}

	cDup := createCase(stuToken2, "kiểm tra trùng tin nhắn")
	dupMsgBody := `{"body":"tin nhắn trùng lặp kiểm tra"}`
	doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases/"+cDup.ID+"/messages", stuToken2, dupMsgBody, http.StatusCreated)
	for _, rawPath := range []string{
		"/api/cases/%20" + cDup.ID + "/messages",
		"/api/cases/" + cDup.ID + "%20/messages",
	} {
		rec := doCaseJSONRequest(t, env.mux, http.MethodPost, rawPath, stuToken2, dupMsgBody, http.StatusTooManyRequests)
		if !strings.Contains(rec.Body.String(), "duplicate message") {
			t.Fatalf("path %q body = %q, want duplicate message", rawPath, rec.Body.String())
		}
	}
}

func TestCaseHubConcurrentMultiSchoolOrderingAndReconnect(t *testing.T) {
	t.Parallel()
	hub := NewCaseHub()
	defer hub.Close()

	schools := make([]string, 0, 4)
	usedShards := make(map[uint32]bool, 4)
	for i := 0; len(schools) < 4; i++ {
		candidate := fmt.Sprintf("sch_ord_%d", i)
		shardIdx := caseReplayShardIndex(candidate)
		if !usedShards[shardIdx] {
			usedShards[shardIdx] = true
			schools = append(schools, candidate)
		}
	}

	const perSchoolPerRound = 7
	const rounds = 2
	totalEvents := len(schools) * perSchoolPerRound * rounds

	startRound := func(round int) <-chan struct{} {
		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(len(schools))
		for sIdx, sid := range schools {
			go func(schoolIdx int, schoolID string) {
				defer wg.Done()
				for i := 0; i < perSchoolPerRound; i++ {
					hub.Publish(schoolID, CaseEvent{
						Type:     "red_case_escalated",
						CaseID:   fmt.Sprintf("r%d_s%d_e%d", round, schoolIdx, i),
						SchoolID: schoolID,
						Lane:     store.LaneRed,
					})
				}
			}(sIdx, sid)
		}
		go func() {
			wg.Wait()
			close(done)
		}()
		return done
	}

	seen := make(map[string]int, totalEvents)
	var lastSeenID uint64
	connect := func(cursor uint64) (<-chan *CaseEvent, map[string]uint64, func()) {
		t.Helper()
		rawCursor := ""
		if cursor > 0 {
			rawCursor = hub.formatEventID(cursor)
		}
		ch, replay, needsResync, _, _, unsub, err := hub.SubscribeSessionFromRaw("coun_ord", "tok_ord", schools, rawCursor)
		if err != nil {
			t.Fatalf("SubscribeSessionFromRaw(%q): %v", rawCursor, err)
		}
		if needsResync {
			unsub()
			t.Fatalf("unexpected resync for cursor %q", rawCursor)
		}
		replayedBySchool := make(map[string]uint64, len(schools))
		for _, ev := range replay {
			if ev.ID <= lastSeenID {
				unsub()
				t.Fatalf("out-of-order replay event ID=%d after lastSeenID=%d (case=%s)", ev.ID, lastSeenID, ev.CaseID)
			}
			lastSeenID = ev.ID
			if ev.ID > replayedBySchool[ev.SchoolID] {
				replayedBySchool[ev.SchoolID] = ev.ID
			}
			seen[ev.CaseID]++
		}
		return ch, replayedBySchool, unsub
	}

	readUntil := func(ch <-chan *CaseEvent, replayedBySchool map[string]uint64, targetCount int) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for len(seen) < targetCount {
			select {
			case ev, open := <-ch:
				if !open {
					t.Fatalf("event channel closed early at %d/%d events", len(seen), targetCount)
				}
				if ev.ID <= replayedBySchool[ev.SchoolID] {
					continue
				}
				if ev.ID <= lastSeenID {
					t.Fatalf("out-of-order live event ID=%d after lastSeenID=%d (case=%s)", ev.ID, lastSeenID, ev.CaseID)
				}
				lastSeenID = ev.ID
				seen[ev.CaseID]++
			case <-deadline:
				t.Fatalf("timed out waiting for %d events, got %d", targetCount, len(seen))
			}
		}
	}

	ch1, rep1, unsub1 := connect(0)
	round1Done := startRound(0)
	readUntil(ch1, rep1, 10)
	unsub1()
	time.Sleep(2 * time.Millisecond)

	ch2, rep2, unsub2 := connect(lastSeenID)
	round2Done := startRound(1)
	readUntil(ch2, rep2, 30)
	unsub2()
	time.Sleep(2 * time.Millisecond)

	ch3, rep3, unsub3 := connect(lastSeenID)
	readUntil(ch3, rep3, totalEvents)
	unsub3()

	<-round1Done
	<-round2Done

	if len(seen) != totalEvents {
		t.Fatalf("received %d unique events, want %d", len(seen), totalEvents)
	}
	for caseID, count := range seen {
		if count != 1 {
			t.Fatalf("case %q delivered %d times, want 1", caseID, count)
		}
	}
}

func TestStudentReopenClosedCaseRoute(t *testing.T) {
	t.Parallel()
	var webhookMu sync.Mutex
	var webhookHits []string
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		webhookMu.Lock()
		webhookHits = append(webhookHits, string(body))
		webhookMu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer webhookSrv.Close()

	env := setupCaseRouteTestEnv(t, webhookSrv.URL)
	seedRouteTestSchool(t, env.store, "sch_reopen_api", "THPT Mở Lại")
	_, ownerToken := seedRouteTestUserAndToken(t, env.store, "stu_reopen_owner", "stu.reopen.owner", store.RoleStudent, "sch_reopen_api", "HS-RO1")
	_, otherToken := seedRouteTestUserAndToken(t, env.store, "stu_reopen_other", "stu.reopen.other", store.RoleStudent, "sch_reopen_api", "HS-RO2")
	_, counselorToken := seedRouteTestUserAndToken(t, env.store, "cns_reopen_api", "cns.reopen.api", store.RoleCounselor, "", "")

	createdRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases",
		ownerToken,
		`{"category":"isolation","save_only":true,"description":"Em bị cô lập trong lớp"}`,
		http.StatusCreated,
	)
	var created store.Case
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	openReopenRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases/"+created.ID+"/reopen",
		ownerToken,
		`{}`,
		http.StatusBadRequest,
	)
	if !strings.Contains(openReopenRes.Body.String(), "only closed cases can be reopened") {
		t.Fatalf("unexpected open reopen response: %s", openReopenRes.Body.String())
	}

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/close", ownerToken, `{"note":"Đã giải quyết"}`, http.StatusOK)

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/reopen", otherToken, `{}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/reopen", counselorToken, `{}`, http.StatusForbidden)

	eventsCh, unsubscribe := env.caseHandler.hub.Subscribe([]string{"sch_reopen_api"})
	defer unsubscribe()

	reopenRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases/"+created.ID+"/reopen",
		ownerToken,
		`{}`,
		http.StatusOK,
	)
	var detail store.CaseDetail
	if err := json.Unmarshal(reopenRes.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Case.Status != store.CaseStatusNew || !detail.Case.Repeated || detail.Case.Lane != store.LaneYellow {
		t.Fatalf("unexpected reopened case: %+v", detail.Case)
	}
	if detail.Case.ClosedAt != "" || detail.Case.ResolutionNote != "" {
		t.Fatalf("expected closed_at and resolution_note cleared: %+v", detail.Case)
	}
	if len(detail.Messages) != 1 || detail.Messages[0].Body != "Chuyện vẫn tiếp diễn." {
		t.Fatalf("unexpected reopen messages: %+v", detail.Messages)
	}

	gotUpdate := false
	gotMsg := false
	for i := 0; i < 2; i++ {
		select {
		case ev := <-eventsCh:
			if ev.CaseID != created.ID {
				t.Fatalf("unexpected event case: %+v", ev)
			}
			switch ev.Type {
			case "case_updated":
				gotUpdate = true
			case "case_message":
				gotMsg = true
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for SSE events on reopen (update=%v msg=%v)", gotUpdate, gotMsg)
		}
	}
	if !gotUpdate || !gotMsg {
		t.Fatalf("missing SSE events: update=%v msg=%v", gotUpdate, gotMsg)
	}

	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/messages", ownerToken, `{"body":"Em nhắn tiếp sau khi mở lại"}`, http.StatusCreated)
	doCaseJSONRequest(t, env.mux, "POST", "/api/cases/"+created.ID+"/close", ownerToken, `{"note":"Đóng lại"}`, http.StatusOK)

	redReopenRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases/"+created.ID+"/reopen",
		ownerToken,
		`{"note":"Nhóm bạn kéo đến trước cổng trường","imminent_danger":true}`,
		http.StatusOK,
	)
	var redDetail store.CaseDetail
	if err := json.Unmarshal(redReopenRes.Body.Bytes(), &redDetail); err != nil {
		t.Fatal(err)
	}
	if redDetail.Case.Lane != store.LaneRed || !redDetail.Case.ImminentDanger {
		t.Fatalf("expected red lane on imminent_danger reopen: %+v", redDetail.Case)
	}

	gotRedEsc := false
	gotRedMsg := false
	for i := 0; i < 4; i++ {
		select {
		case ev := <-eventsCh:
			if ev.CaseID != created.ID {
				continue
			}
			if ev.Type == "red_case_escalated" {
				gotRedEsc = true
			} else if ev.Type == "case_message" && ev.Lane == store.LaneRed {
				gotRedMsg = true
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for red reopen SSE events (red=%v msg=%v)", gotRedEsc, gotRedMsg)
		}
		if gotRedEsc && gotRedMsg {
			break
		}
	}
	if !gotRedEsc || !gotRedMsg {
		t.Fatalf("missing red SSE events: red=%v msg=%v", gotRedEsc, gotRedMsg)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		webhookMu.Lock()
		hits := len(webhookHits)
		webhookMu.Unlock()
		if hits > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("expected red alert webhook on imminent_danger reopen")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestCaseSSEPublishesNonRedCreateAttachmentAndDeescalation(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	seedRouteTestSchool(t, env.store, "sch_sse_ux", "THPT SSE UX")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_sse_ux", "stusseux", store.RoleStudent, "sch_sse_ux", "KB-SSE01")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "coun_sse_ux", "counsseux", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_sse_ux")

	counselorCh, unsubCounselor := env.caseHandler.hub.Subscribe([]string{"sch_sse_ux"})
	defer unsubCounselor()
	schoolCh, unsubSchool := env.caseHandler.schoolHub.Subscribe([]string{"sch_sse_ux"})
	defer unsubSchool()

	createRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases",
		stuToken,
		`{"category":"cyberbullying","description":"Bị nhắn tin đe dọa liên tục","repeated":true}`,
		http.StatusCreated,
	)
	var created store.Case
	if err := json.Unmarshal(createRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Lane == store.LaneRed {
		t.Fatalf("expected non-red case, got lane=%q", created.Lane)
	}

	select {
	case ev := <-counselorCh:
		if ev.Type != "case_updated" || ev.CaseID != created.ID {
			t.Fatalf("unexpected create SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for counselor SSE event on non-RED case creation")
	}

	doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/cases/"+created.ID+"/attachments",
		stuToken,
		`{"sha256_hash":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","metadata_note":"Ảnh chụp màn hình tin nhắn"}`,
		http.StatusCreated,
	)
	select {
	case ev := <-counselorCh:
		if ev.Type != "case_updated" || ev.CaseID != created.ID {
			t.Fatalf("unexpected attachment SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for counselor SSE event on non-escalating attachment upload")
	}

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+created.ID, counToken, `{"escalated_to_school":true}`, http.StatusOK)
	select {
	case ev := <-schoolCh:
		if ev.CaseID != created.ID {
			t.Fatalf("unexpected school escalate SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for school SSE event on escalation")
	}

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+created.ID, counToken, `{"escalated_to_school":false}`, http.StatusOK)
	select {
	case ev := <-schoolCh:
		if ev.Type != "case_updated" || ev.CaseID != created.ID {
			t.Fatalf("unexpected school de-escalate SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for school SSE event on de-escalation")
	}
}

func TestSensitiveAttachmentZeroDiskInvariantFileFirstAndCrossTurn(t *testing.T) {
	env := setupCaseRouteTestEnv(t, "")
	ctx := context.Background()

	const schoolID = "sch_zerodisk"
	seedRouteTestSchool(t, env.store, schoolID, "THPT ZeroDisk")
	student, studentToken := seedRouteTestUserAndToken(t, env.store, "stu_zerodisk", "stu.zerodisk", store.RoleStudent, schoolID, "KB-ZERODSK1")

	largeValidPNG := make([]byte, 96*1024)
	copy(largeValidPNG, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52})
	if !isAllowedEarlyAttachmentMIME(largeValidPNG[:attachmentSniffBytes]) {
		t.Fatal("expected test PNG payload to pass early MIME sniffing")
	}

	nonexistentStageDir := filepath.Join(env.dataDir, "nonexistent-stage-dir-must-not-be-touched")
	buildFileFirstMultipart := func(fields map[string]string) (*http.Request, string) {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		filePart, err := writer.CreateFormFile("file", "photo.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := filePart.Write(largeValidPNG); err != nil {
			t.Fatal(err)
		}
		for fieldKey, fieldVal := range fields {
			if err := writer.WriteField(fieldKey, fieldVal); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/cases/c_test/attachments", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		return req, writer.FormDataContentType()
	}

	reqSensitiveAfterFile, _ := buildFileFirstMultipart(map[string]string{
		"sensitive_under_18": "true",
		"metadata_note":      "bình thường",
	})
	recSensitiveAfterFile := httptest.NewRecorder()
	parsedSensitive, ok := parseMultipartAttachmentResolved(recSensitiveAfterFile, reqSensitiveAfterFile, nonexistentStageDir, false, false, 0)
	if !ok {
		t.Fatalf("file-before-sensitive_under_18 attempted disk staging or failed: status=%d body=%s", recSensitiveAfterFile.Code, recSensitiveAfterFile.Body.String())
	}
	if !parsedSensitive.SensitiveUnder18 || parsedSensitive.Streamed == nil || parsedSensitive.Streamed.TempPath != "" || len(parsedSensitive.Streamed.Inline) != 0 {
		t.Fatalf("expected metadata-only zero-disk result for file-before-sensitive_under_18, got %+v", parsedSensitive)
	}

	reqNoteAfterFile, _ := buildFileFirstMultipart(map[string]string{
		"metadata_note": "ảnh nóng bị quay lén",
	})
	recNoteAfterFile := httptest.NewRecorder()
	parsedNote, ok := parseMultipartAttachmentResolved(recNoteAfterFile, reqNoteAfterFile, nonexistentStageDir, false, false, 0)
	if !ok {
		t.Fatalf("file-before-sensitive-note attempted disk staging or failed: status=%d body=%s", recNoteAfterFile.Code, recNoteAfterFile.Body.String())
	}
	if parsedNote.Streamed == nil || parsedNote.Streamed.TempPath != "" || len(parsedNote.Streamed.Inline) != 0 {
		t.Fatalf("expected zero-disk result for file-before-sensitive-note, got %+v", parsedNote.Streamed)
	}

	crossCase, err := env.store.CreateCase(ctx, student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "em cần hỗ trợ gấp",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.store.AddCaseMessage(ctx, student, crossCase.ID, "em đang ở nhà vệ sinh"); err != nil {
		t.Fatal(err)
	}
	preflight, err := env.store.PreflightStudentCaseAttachment(ctx, student, crossCase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if preflight.RecentMsgLatent == 0 {
		t.Fatal("expected PreflightStudentCaseAttachment to populate RecentMsgLatent from prior student message")
	}
	combinedLatent := safety.AnalyzeCaseContextDetailed(
		preflight.Case.Description,
		preflight.Case.IncidentLocation,
		preflight.Case.OccurredAt,
	).LatentFlags | preflight.RecentMsgLatent

	reqCrossTurn, _ := buildFileFirstMultipart(map[string]string{
		"metadata_note": "bạn ấy chặn đánh em",
	})
	recCrossTurn := httptest.NewRecorder()
	parsedCrossTurn, ok := parseMultipartAttachmentResolved(recCrossTurn, reqCrossTurn, nonexistentStageDir, false, false, combinedLatent)
	if !ok {
		t.Fatalf("cross-turn prior-message sensitivity attempted disk staging or failed: status=%d body=%s", recCrossTurn.Code, recCrossTurn.Body.String())
	}
	if parsedCrossTurn.Streamed == nil || parsedCrossTurn.Streamed.TempPath != "" || len(parsedCrossTurn.Streamed.Inline) != 0 {
		t.Fatalf("cross-turn sensitive upload must not stage to disk or retain inline bytes: %+v", parsedCrossTurn.Streamed)
	}

	intimateCase, err := env.store.CreateCase(ctx, student, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "em muốn trình bày thêm",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.store.AddCaseMessage(ctx, student, intimateCase.ID, "bạn chụp lén ảnh nóng của em"); err != nil {
		t.Fatal(err)
	}
	httpReq, _ := buildFileFirstMultipart(map[string]string{
		"metadata_note": "bằng chứng kèm theo",
	})
	httpReq.URL.Path = "/api/cases/" + intimateCase.ID + "/attachments"
	httpReq.Header.Set("Authorization", "Bearer "+studentToken)
	httpRec := httptest.NewRecorder()
	env.mux.ServeHTTP(httpRec, httpReq)
	if httpRec.Code != http.StatusCreated {
		t.Fatalf("cross-turn intimate attachment upload status=%d body=%s", httpRec.Code, httpRec.Body.String())
	}
	var savedAttachment store.CaseAttachment
	if err := json.Unmarshal(httpRec.Body.Bytes(), &savedAttachment); err != nil {
		t.Fatal(err)
	}
	if savedAttachment.FilePath != "" || !savedAttachment.SensitiveUnder18 {
		t.Fatalf("cross-turn intimate media attachment must not be stored on disk: %+v", savedAttachment)
	}
	if _, statErr := os.Stat(filepath.Join(env.dataDir, "evidence", intimateCase.ID)); !os.IsNotExist(statErr) {
		t.Fatalf("expected no evidence dir for sensitive attachment, stat err=%v", statErr)
	}

	for range maxConcurrentBufferedUploads {
		multipartMemoryBufferSem <- struct{}{}
	}
	defer func() {
		for range maxConcurrentBufferedUploads {
			<-multipartMemoryBufferSem
		}
	}()
	reqBusy, _ := buildFileFirstMultipart(map[string]string{
		"metadata_note": "tài liệu",
	})
	recBusy := httptest.NewRecorder()
	if _, busyOK := parseMultipartAttachmentResolved(recBusy, reqBusy, env.dataDir, false, false, 0); busyOK {
		t.Fatal("expected 503 when memory buffer semaphore is saturated")
	}
	if recBusy.Code != http.StatusServiceUnavailable || recBusy.Header().Get("Retry-After") == "" {
		t.Fatalf("saturated buffer status=%d retry-after=%q, want 503 with Retry-After", recBusy.Code, recBusy.Header().Get("Retry-After"))
	}

	dirEntries, err := os.ReadDir(env.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range dirEntries {
		if strings.HasPrefix(entry.Name(), ".att-stage-") {
			t.Fatalf("unexpected staging file created on disk: %s", entry.Name())
		}
	}
}
