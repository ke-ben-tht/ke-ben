package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"keben/internal/api"
	"keben/internal/store"
)

type schoolCreateOutput struct {
	School     store.School     `json:"school"`
	InviteCode store.InviteCode `json:"invite_code"`
}

type userOutput struct {
	User store.User `json:"user"`
}

type counselorAssignOutput struct {
	User      store.User `json:"user"`
	SchoolIDs []string   `json:"school_ids"`
}

func TestAdminAddStaffWithSchool(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	run := func(args ...string) error {
		stdout.Reset()
		stderr.Reset()
		return RunAdmin(args, dataDir, &stdout, &stderr)
	}

	if err := run("add-school", "--name", "THPT Pilot", "--level", "thpt"); err != nil {
		t.Fatal(err)
	}
	var school schoolCreateOutput
	if err := json.Unmarshal(stdout.Bytes(), &school); err != nil {
		t.Fatal(err)
	}

	if err := run("add-staff", "--username", "staff.local", "--password", "testpass1", "--school", school.School.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "--password-stdin") {
		t.Fatalf("expected --password warning on stderr, got %q", stderr.String())
	}
	var staff counselorAssignOutput
	if err := json.Unmarshal(stdout.Bytes(), &staff); err != nil {
		t.Fatal(err)
	}
	if staff.User.Role != store.RoleSchoolStaff || staff.User.SchoolID != school.School.ID {
		t.Fatalf("expected staff scoped to one school, got %+v", staff.User)
	}

	triage := []string{"add-staff", "--username", "staff.triage", "--password", "testpass1", "--triage", "--school"}
	if err := run(append(triage, "missing-school")...); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected missing school error, got %v", err)
	}
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB().ExecContext(t.Context(), `CREATE TRIGGER fail_assignment
		BEFORE INSERT ON counselor_schools BEGIN SELECT RAISE(ABORT, 'assignment failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := run(append(triage, school.School.ID)...); err == nil || !strings.Contains(err.Error(), "assignment failed") {
		t.Fatalf("expected assignment failure, got %v", err)
	}
	if _, err := st.DB().ExecContext(t.Context(), `DROP TRIGGER fail_assignment`); err != nil {
		t.Fatal(err)
	}
	if err := run(append(triage, school.School.ID)...); err != nil {
		t.Fatal(err)
	}
	var counselor counselorAssignOutput
	if err := json.Unmarshal(stdout.Bytes(), &counselor); err != nil {
		t.Fatal(err)
	}
	if counselor.User.Role != store.RoleCounselor || len(counselor.SchoolIDs) != 1 || counselor.SchoolIDs[0] != school.School.ID {
		t.Fatalf("unexpected staff with triage permissions: %+v", counselor)
	}

	schools, err := st.CounselorSchoolIDs(t.Context(), counselor.User.ID)
	if err != nil || len(schools) != 1 || schools[0] != school.School.ID {
		t.Fatalf("stored school assignments = %v, err = %v", schools, err)
	}
}

func TestCLIAdminCommandsAndValidation(t *testing.T) {
	dataDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	err := RunAdmin([]string{
		"school", "create",
		"--name", "THCS Chu Van An",
		"--level", "thcs",
		"--sla-orange", "180",
		"--sla-yellow", "720",
		"--invite-code", "CVA2026",
		"--max-uses", "50",
		"--expires-days", "30",
	}, dataDir, &stdout, &stderr)
	if err != nil {
		t.Fatalf("school create 1 error = %v (stderr=%s)", err, stderr.String())
	}
	var firstSchoolOut schoolCreateOutput
	if err := json.Unmarshal(stdout.Bytes(), &firstSchoolOut); err != nil {
		t.Fatalf("unmarshal school 1 output error = %v", err)
	}
	if firstSchoolOut.School.ID == "" || firstSchoolOut.School.SLAOrangeMins != 180 || firstSchoolOut.InviteCode.Code != "CVA2026" {
		t.Fatalf("unexpected school 1 output = %+v", firstSchoolOut)
	}

	stdout.Reset()
	stderr.Reset()
	err = RunAdmin([]string{
		"school", "create",
		"--name", "THPT Gia Dinh",
		"--level", "thpt",
	}, dataDir, &stdout, &stderr)
	if err != nil {
		t.Fatalf("school create 2 error = %v (stderr=%s)", err, stderr.String())
	}
	var secondSchoolOut schoolCreateOutput
	if err := json.Unmarshal(stdout.Bytes(), &secondSchoolOut); err != nil {
		t.Fatalf("unmarshal school 2 output error = %v", err)
	}
	if secondSchoolOut.School.SLAOrangeMins != 240 || secondSchoolOut.School.SLAYellowMins != 1440 || len(secondSchoolOut.InviteCode.Code) != 8 {
		t.Fatalf("unexpected school 2 defaults = %+v", secondSchoolOut)
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "create",
		"--username", "staff.missing",
		"--password", "secret123",
		"--role", "school_staff",
	}, dataDir, &stdout, &stderr); err == nil {
		t.Fatal("expected error creating school_staff without --school-id")
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "create",
		"--username", "staff.cva",
		"--password", "secret123",
		"--role", "school_staff",
		"--name", "Co Minh",
		"--school-id", firstSchoolOut.School.ID,
	}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("user create staff error = %v (stderr=%s)", err, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "create",
		"--username", "counselor.cli",
		"--password", "secret123",
		"--role", "counselor",
		"--name", "Thay Hung",
	}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("user create counselor error = %v (stderr=%s)", err, stderr.String())
	}
	var counselorOut userOutput
	if err := json.Unmarshal(stdout.Bytes(), &counselorOut); err != nil {
		t.Fatalf("unmarshal counselor output error = %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"counselor", "assign",
		"--user", counselorOut.User.Username,
		"--school", firstSchoolOut.School.ID,
		"--schools", firstSchoolOut.School.ID + "," + secondSchoolOut.School.ID,
	}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("counselor assign error = %v (stderr=%s)", err, stderr.String())
	}
	var assignOut counselorAssignOutput
	if err := json.Unmarshal(stdout.Bytes(), &assignOut); err != nil {
		t.Fatalf("unmarshal assign output error = %v", err)
	}
	if len(assignOut.SchoolIDs) != 2 {
		t.Fatalf("assigned school_ids = %v, want 2 schools", assignOut.SchoolIDs)
	}

	errorCases := [][]string{
		nil,
		{"unknown", "cmd"},
		{"school", "create", "--unknown-flag"},
		{"school", "create", "--name", "Bad", "--level", "thcs", "--expires-days", "0"},
		{"school", "create", "--name", "Bad", "--level", "thcs", "--expires-days", "200000"},
		{"user", "disable"},
		{"user", "reset-password", "--user", "counselor.cli", "--password", "123"},
	}
	for idx, args := range errorCases {
		stdout.Reset()
		stderr.Reset()
		if err := RunAdmin(args, dataDir, &stdout, &stderr); err == nil {
			t.Fatalf("error case %d (%v) expected error, got nil", idx, args)
		}
	}

	if err := RunAdmin([]string{"school", "create", "--name", "NoDir", "--level", "thcs"}, "", &stdout, &stderr); err == nil {
		t.Fatal("expected error when dataDir is empty")
	}
}

func TestCLILiveConcurrentServerWithoutRestart(t *testing.T) {
	dataDir := t.TempDir()

	st, err := store.New(dataDir)
	if err != nil {
		t.Fatalf("store.New(dataDir) error = %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	if _, err := st.CreateStaffUser(ctx, "existing.admin", "Existing", "seedpass123", store.RoleAdmin, ""); err != nil {
		t.Fatalf("CreateStaffUser(seed) error = %v", err)
	}
	_, seedToken, err := st.Login(ctx, "existing.admin", "seedpass123")
	if err != nil {
		t.Fatalf("Login(seed) error = %v", err)
	}

	srv := httptest.NewServer(api.New(st, nil).Routes())
	defer srv.Close()
	client := srv.Client()

	stopTraffic := make(chan struct{})
	trafficErrs := make(chan error, 64)
	var trafficWG sync.WaitGroup

	for worker := 0; worker < 2; worker++ {
		trafficWG.Add(1)
		go func(id int) {
			defer trafficWG.Done()
			for {
				select {
				case <-stopTraffic:
					return
				default:
				}

				healthResp, err := client.Get(srv.URL + "/healthz")
				if err != nil {
					trafficErrs <- err
					return
				}
				healthResp.Body.Close()
				if healthResp.StatusCode != http.StatusOK {
					trafficErrs <- unexpectedStatusError(healthResp.StatusCode)
					return
				}

				meReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
				if err != nil {
					trafficErrs <- err
					return
				}
				meReq.Header.Set("Authorization", "Bearer "+seedToken)
				meResp, err := client.Do(meReq)
				if err != nil {
					trafficErrs <- err
					return
				}
				meResp.Body.Close()
				if meResp.StatusCode != http.StatusOK {
					trafficErrs <- unexpectedStatusError(meResp.StatusCode)
					return
				}
			}
		}(worker)
	}

	var stdout, stderr bytes.Buffer
	if err := RunAdmin([]string{
		"school", "create",
		"--name", "THPT Concurrent",
		"--level", "thpt",
		"--invite-code", "LIVECON1",
	}, dataDir, &stdout, &stderr); err != nil {
		close(stopTraffic)
		trafficWG.Wait()
		t.Fatalf("RunAdmin(school create) error = %v (stderr=%s)", err, stderr.String())
	}
	var schoolOut schoolCreateOutput
	if err := json.Unmarshal(stdout.Bytes(), &schoolOut); err != nil {
		close(stopTraffic)
		trafficWG.Wait()
		t.Fatalf("unmarshal school error = %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "create",
		"--username", "counselor.live",
		"--password", "livepass123",
		"--role", "counselor",
		"--name", "Live Counselor",
	}, dataDir, &stdout, &stderr); err != nil {
		close(stopTraffic)
		trafficWG.Wait()
		t.Fatalf("RunAdmin(user create) error = %v (stderr=%s)", err, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"counselor", "assign",
		"--user", "counselor.live",
		"--school", schoolOut.School.ID,
	}, dataDir, &stdout, &stderr); err != nil {
		close(stopTraffic)
		trafficWG.Wait()
		t.Fatalf("RunAdmin(counselor assign) error = %v (stderr=%s)", err, stderr.String())
	}

	close(stopTraffic)
	trafficWG.Wait()
	close(trafficErrs)
	for trafficErr := range trafficErrs {
		t.Fatalf("concurrent HTTP request failed during RunAdmin: %v", trafficErr)
	}

	token := loginViaHTTP(t, client, srv.URL, "counselor.live", "livepass123", http.StatusOK)

	meReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
	if err != nil {
		t.Fatalf("NewRequest(/api/me) error = %v", err)
	}
	meReq.Header.Set("Authorization", "Bearer "+token)
	meResp, err := client.Do(meReq)
	if err != nil {
		t.Fatalf("GET /api/me error = %v", err)
	}
	defer meResp.Body.Close()
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/me status = %d, want 200", meResp.StatusCode)
	}
	var meUser store.User
	if err := json.NewDecoder(meResp.Body).Decode(&meUser); err != nil {
		t.Fatalf("decode /api/me user error = %v", err)
	}
	if meUser.Username != "counselor.live" || meUser.Role != store.RoleCounselor {
		t.Fatalf("unexpected /api/me user = %+v", meUser)
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "reset-password",
		"--user", "counselor.live",
		"--password", "newlivepass456",
	}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("RunAdmin(reset-password) error = %v", err)
	}

	oldSessionReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
	oldSessionReq.Header.Set("Authorization", "Bearer "+token)
	oldSessionResp, err := client.Do(oldSessionReq)
	if err != nil {
		t.Fatalf("GET /api/me old session error = %v", err)
	}
	oldSessionResp.Body.Close()
	if oldSessionResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old session after password reset status = %d, want 401", oldSessionResp.StatusCode)
	}

	_ = loginViaHTTP(t, client, srv.URL, "counselor.live", "livepass123", http.StatusUnauthorized)
	_ = loginViaHTTP(t, client, srv.URL, "counselor.live", "newlivepass456", http.StatusOK)

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "disable",
		"--user", "counselor.live",
	}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("RunAdmin(disable) error = %v", err)
	}
	_ = loginViaHTTP(t, client, srv.URL, "counselor.live", "newlivepass456", http.StatusForbidden)

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{
		"user", "enable",
		"--user", "counselor.live",
	}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("RunAdmin(enable) error = %v", err)
	}
	_ = loginViaHTTP(t, client, srv.URL, "counselor.live", "newlivepass456", http.StatusOK)
}

func TestCLISchoolUserInviteAndCounselorAssignment(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	run := func(dst any, args ...string) {
		t.Helper()
		stdout.Reset()
		stderr.Reset()
		if err := RunAdmin(args, dataDir, &stdout, &stderr); err != nil {
			t.Fatalf("RunAdmin(%v) error = %v (stderr=%s)", args, err, stderr.String())
		}
		if dst != nil {
			if err := json.Unmarshal(stdout.Bytes(), dst); err != nil {
				t.Fatalf("json.Unmarshal(%v) error = %v\nout=%s", args, err, stdout.String())
			}
		}
	}

	var alphaSchool, betaSchool schoolCreateOutput
	run(&alphaSchool, "school", "create", "--name", "THCS Alpha", "--level", "thcs", "--invite-code", "ALPHA1")
	run(&betaSchool, "school", "create", "--name", "THPT Beta", "--level", "thpt", "--invite-code", "BETA01")

	var schoolsOut struct {
		Schools []store.School `json:"schools"`
	}
	run(&schoolsOut, "school", "list")
	if len(schoolsOut.Schools) != 2 {
		t.Fatalf("school list len = %d, want 2: %+v", len(schoolsOut.Schools), schoolsOut.Schools)
	}

	var counselorOut userOutput
	run(&counselorOut, "user", "create", "--username", "coun.auto", "--password", "secret123", "--role", "counselor", "--school-id", alphaSchool.School.ID)
	run(nil, "user", "create", "--username", "staff.beta", "--password", "secret123", "--role", "school_staff", "--school-id", betaSchool.School.ID)

	st, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	assigned, err := st.CounselorSchoolIDs(context.Background(), counselorOut.User.ID)
	if err != nil || len(assigned) != 1 || assigned[0] != alphaSchool.School.ID {
		t.Fatalf("expected counselor_schools=[%s] from user create --school-id, got %v (err=%v)", alphaSchool.School.ID, assigned, err)
	}

	var counselorList struct {
		Users []store.AdminManagedUser `json:"users"`
	}
	run(&counselorList, "user", "list", "--school-id", alphaSchool.School.ID, "--role", "counselor")
	if len(counselorList.Users) != 1 || counselorList.Users[0].Username != "coun.auto" {
		t.Fatalf("user list filtered = %+v", counselorList.Users)
	}

	for i := range 205 {
		if _, err := st.DB().ExecContext(
			context.Background(),
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, prefs_json, status, created_at)
			 VALUES (?, ?, '', 'x', ?, ?, ?, '{}', ?, '2099-01-01T00:00:00Z')`,
			fmt.Sprintf("usr_bulk_%03d", i),
			fmt.Sprintf("bulk.stu.%03d", i),
			store.RoleStudent,
			alphaSchool.School.ID,
			fmt.Sprintf("KB-BULK%03d", i),
			store.UserStatusActive,
		); err != nil {
			t.Fatalf("insert bulk student %d error = %v", i, err)
		}
	}
	var counselorListAfterBulk struct {
		Users []store.AdminManagedUser `json:"users"`
	}
	run(&counselorListAfterBulk, "user", "list", "--school-id", alphaSchool.School.ID, "--role", "counselor")
	if len(counselorListAfterBulk.Users) != 1 || counselorListAfterBulk.Users[0].Username != "coun.auto" {
		t.Fatalf("user list --role counselor truncated with >200 students: %+v", counselorListAfterBulk.Users)
	}

	run(nil, "counselor", "assign", "--user", "coun.auto", "--schools", alphaSchool.School.ID+","+betaSchool.School.ID)
	var listMultiSchool struct {
		Users []store.AdminManagedUser `json:"users"`
	}
	run(&listMultiSchool, "user", "list", "--school-id", alphaSchool.School.ID, "--role", "counselor")
	if len(listMultiSchool.Users) != 1 || len(listMultiSchool.Users[0].SchoolIDs) != 2 {
		t.Fatalf("user list --school-id must keep all assigned school_ids for global CLI admin, got %+v", listMultiSchool.Users)
	}

	var inviteOut struct {
		InviteCode store.InviteCode `json:"invite_code"`
	}
	run(&inviteOut, "invite", "create", "--school-id", betaSchool.School.ID, "--code", "BETA02", "--max-uses", "15", "--expires-days", "30")
	if inviteOut.InviteCode.Code != "BETA02" || inviteOut.InviteCode.SchoolID != betaSchool.School.ID || inviteOut.InviteCode.MaxUses != 15 {
		t.Fatalf("unexpected invite create output: %+v", inviteOut)
	}
	student, _, err := st.RegisterStudent(context.Background(), store.RegisterStudentInput{
		InviteCode: "BETA02",
		Username:   "stu.beta02",
		Password:   "secret123",
	})
	if err != nil || student.SchoolID != betaSchool.School.ID {
		t.Fatalf("RegisterStudent with CLI-created invite failed: student=%+v err=%v", student, err)
	}

	if err := RunAdmin([]string{"user", "list", "--role", "invalid"}, dataDir, &stdout, &stderr); err == nil {
		t.Fatal("expected error for invalid --role filter")
	}
	if err := RunAdmin([]string{"invite", "create"}, dataDir, &stdout, &stderr); err == nil {
		t.Fatal("expected error for missing --school-id in invite create")
	}
}

func TestAdminGroupHelpValidationAndPasswordStdin(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer

	for _, group := range []string{"school", "user", "counselor", "invite"} {
		stdout.Reset()
		stderr.Reset()
		if err := RunAdmin([]string{group, "--help"}, "", &stdout, &stderr); err != nil {
			t.Fatalf("admin %s --help err = %v", group, err)
		}
		if !strings.Contains(stdout.String(), "Usage:") {
			t.Fatalf("admin %s --help missing Usage output: %q", group, stdout.String())
		}
	}

	if err := RunAdmin([]string{"school", "create", "--name", "Bad", "--level", "thpt", "--max-uses", "0"}, dataDir, &stdout, &stderr); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("--max-uses 0 err = %v, want ErrValidation", err)
	}
	if err := RunAdmin([]string{"school", "create", "--name", "Bad", "--level", "thpt", "--sla-orange", "0"}, dataDir, &stdout, &stderr); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("--sla-orange 0 err = %v, want ErrValidation", err)
	}
	if err := RunAdmin([]string{"school", "create", "--name", "Bad", "--level", "thpt", "--sla-orange", "400", "--sla-yellow", "240"}, dataDir, &stdout, &stderr); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("--sla-orange > --sla-yellow err = %v, want ErrValidation", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdmin([]string{"school", "create", "--name", "THPT Stdin", "--level", "thpt", "--invite-code", "STDIN01"}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("school create err = %v", err)
	}
	var schoolOut schoolCreateOutput
	if err := json.Unmarshal(stdout.Bytes(), &schoolOut); err != nil {
		t.Fatal(err)
	}

	if err := RunAdmin([]string{"invite", "create", "--school-id", schoolOut.School.ID, "--max-uses", "0"}, dataDir, &stdout, &stderr); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("invite create --max-uses 0 err = %v, want ErrValidation", err)
	}

	if err := RunAdminWithInput(
		[]string{"add-staff", "--username", "staff.both", "--school", schoolOut.School.ID, "--password", "abc123", "--password-stdin"},
		dataDir,
		strings.NewReader("stdinpass123\n"),
		&stdout,
		&stderr,
	); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("both --password and --password-stdin err = %v, want ErrValidation", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdminWithInput(
		[]string{"add-staff", "--username", "staff.stdin", "--school", schoolOut.School.ID, "--name", "Cô Stdin", "--password-stdin"},
		dataDir,
		strings.NewReader("stdinpass123\r\n"),
		&stdout,
		&stderr,
	); err != nil {
		t.Fatalf("add-staff --password-stdin err = %v", err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr with --password-stdin, got %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunAdminWithInput(
		[]string{"reset-password", "--user", "staff.stdin", "--password-stdin"},
		dataDir,
		strings.NewReader("rotatedstdin99\n"),
		&stdout,
		&stderr,
	); err != nil {
		t.Fatalf("reset-password --password-stdin err = %v", err)
	}

	st, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := st.Login(context.Background(), "staff.stdin", "rotatedstdin99"); err != nil {
		t.Fatalf("login with stdin-rotated password failed: %v", err)
	}
}

func TestAdminFailFastValidationSkipsStoreOpen(t *testing.T) {
	emptyDir := t.TempDir()
	blockedPath := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blockedPath, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cases := [][]string{
		{"school", "create", "--level", "thcs"},
		{"school", "create", "--name", "THPT Missing Level"},
		{"school", "create", "--name", "THPT Bad Level", "--level", "primary"},
		{"add-staff", "--school", "sch_1", "--password", "secret123"},
		{"add-staff", "--username", "staff1", "--password", "secret123"},
		{"add-staff", "--username", "staff1", "--school", "sch_1"},
		{"add-staff", "--username", "staff1", "--school", "sch_1", "--password", "short"},
		{"user", "create", "--password", "secret123", "--role", "admin"},
		{"user", "create", "--username", "adm1", "--password", "secret123"},
		{"user", "create", "--username", "adm1", "--password", "secret123", "--role", "student"},
		{"user", "create", "--username", "stf1", "--password", "secret123", "--role", "school_staff"},
		{"counselor", "assign", "--user", "coun1"},
		{"reset-password", "--user", "usr1"},
		{"reset-password", "--user", "usr1", "--password", "123"},
	}

	for idx, args := range cases {
		var stdout, stderr bytes.Buffer
		if err := RunAdmin(args, blockedPath, &stdout, &stderr); !errors.Is(err, store.ErrValidation) {
			t.Fatalf("case %d (%v) on blockedPath err = %v, want store.ErrValidation", idx, args, err)
		}
		if err := RunAdmin(args, emptyDir, &stdout, &stderr); !errors.Is(err, store.ErrValidation) {
			t.Fatalf("case %d (%v) on emptyDir err = %v, want store.ErrValidation", idx, args, err)
		}
	}

	entries, err := os.ReadDir(emptyDir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no SQLite files created during fail-fast validation, found %d entries", len(entries))
	}
}

func TestAdminSubcommandHelpAndPasswordStdinEdgeCases(t *testing.T) {
	for _, args := range [][]string{
		{"school", "create", "--help"},
		{"user", "create", "--help"},
		{"reset-password", "--help"},
	} {
		var stdout, stderr bytes.Buffer
		if err := RunAdmin(args, "", &stdout, &stderr); err != nil {
			t.Fatalf("RunAdmin(%v) error = %v, want nil", args, err)
		}
		if !strings.Contains(stdout.String(), "Usage of") {
			t.Fatalf("RunAdmin(%v) stdout = %q, want usage text", args, stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("RunAdmin(%v) stderr = %q, want empty", args, stderr.String())
		}
	}

	blockedPath := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blockedPath, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	badStdinPasswords := []struct {
		name  string
		input string
	}{
		{name: "multiline LF", input: "secret123\nextra\n"},
		{name: "embedded CR", input: "secret123\rextra\n"},
		{name: "embedded NUL", input: "secret\x00123\n"},
		{name: "trailing blank line", input: "secret123\n\n"},
		{name: "too short", input: "12345\n"},
		{name: "exceeds 72 bytes", input: strings.Repeat("a", 73) + "\n"},
	}
	for _, tc := range badStdinPasswords {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := RunAdminWithInput(
				[]string{"reset-password", "--user", "staff.stdin", "--password-stdin"},
				blockedPath,
				strings.NewReader(tc.input),
				&stdout,
				&stderr,
			)
			if !errors.Is(err, store.ErrValidation) {
				t.Fatalf("RunAdminWithInput(%s) err = %v, want store.ErrValidation", tc.name, err)
			}
		})
	}
}

func TestAdminCLIPreservesActiveAttachmentStageFiles(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatalf("store.New() error = %v", err)
	}
	defer st.Close()

	stagePath := filepath.Join(dataDir, ".att-stage-live-upload")
	payload := []byte("in-flight-upload-bytes")
	if err := os.WriteFile(stagePath, payload, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := RunAdmin([]string{"school", "list"}, dataDir, &stdout, &stderr); err != nil {
		t.Fatalf("RunAdmin(school list) error = %v, stderr = %s", err, stderr.String())
	}

	got, err := os.ReadFile(stagePath)
	if err != nil {
		t.Fatalf("expected active .att-stage-* file preserved after CLI run, err = %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("stage file contents = %q, want %q", got, payload)
	}
}

func loginViaHTTP(t *testing.T, client *http.Client, baseURL, username, password string, wantStatus int) string {
	t.Helper()

	body, err := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	resp, err := client.Post(baseURL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/auth/login error = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("POST /api/auth/login(%s) status = %d, want %d", username, resp.StatusCode, wantStatus)
	}
	if wantStatus != http.StatusOK {
		return ""
	}
	var out struct {
		User  store.User `json:"user"`
		Token string     `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode login response error = %v", err)
	}
	if strings.TrimSpace(out.Token) == "" {
		t.Fatal("expected non-empty token on 200 login")
	}
	return out.Token
}

type statusError int

func unexpectedStatusError(code int) error {
	return statusError(code)
}

func (e statusError) Error() string {
	return http.StatusText(int(e))
}
