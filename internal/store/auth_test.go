package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func newAuthTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := New("")
	if err != nil {
		t.Fatalf("New(\"\") error = %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

func TestSchoolCreateAndDefaults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	school, invite, err := st.CreateSchool(ctx, "  THCS Le Loi  ", "THCS", 0, 0, "", 0, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	if !strings.HasPrefix(school.ID, "sch_") {
		t.Fatalf("school.ID = %q, want prefix sch_", school.ID)
	}
	if school.Name != "THCS Le Loi" || school.Level != SchoolLevelTHCS {
		t.Fatalf("unexpected school = %+v", school)
	}
	if school.SLAOrangeMins != 240 || school.SLAYellowMins != 1440 {
		t.Fatalf("unexpected SLA defaults = (%d, %d)", school.SLAOrangeMins, school.SLAYellowMins)
	}
	if len(invite.Code) != 8 || strings.ToUpper(invite.Code) != invite.Code {
		t.Fatalf("invite.Code = %q, want 8 uppercase alphanumeric chars", invite.Code)
	}
	if invite.MaxUses != 100 || invite.UsedCount != 0 || invite.SchoolID != school.ID {
		t.Fatalf("unexpected invite = %+v", invite)
	}

	expiresAt, err := ParseTime(invite.ExpiresAt)
	if err != nil {
		t.Fatalf("ParseTime(invite.ExpiresAt) error = %v", err)
	}
	remaining := time.Until(expiresAt)
	if remaining < 89*24*time.Hour || remaining > 91*24*time.Hour {
		t.Fatalf("invite expiry remaining = %v, want ~90d", remaining)
	}

	customExp := time.Now().UTC().Add(48 * time.Hour)
	school2, invite2, err := st.CreateSchool(ctx, "THPT Nguyen Du", "thpt", 120, 720, "CUSTOM01", 25, customExp)
	if err != nil {
		t.Fatalf("CreateSchool custom error = %v", err)
	}
	if school2.SLAOrangeMins != 120 || school2.SLAYellowMins != 720 || invite2.Code != "CUSTOM01" || invite2.MaxUses != 25 {
		t.Fatalf("unexpected custom school/invite: %+v / %+v", school2, invite2)
	}

	if _, _, err := st.CreateSchool(ctx, "Duplicate", "thcs", 0, 0, "custom01", 10, time.Time{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate invite code err = %v, want ErrConflict", err)
	}
	if _, _, err := st.CreateSchool(ctx, "", "thcs", 0, 0, "", 0, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty name err = %v, want ErrValidation", err)
	}
	if _, _, err := st.CreateSchool(ctx, "Bad Level", "primary", 0, 0, "", 0, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid level err = %v, want ErrValidation", err)
	}

	logs, err := st.ListAuditLogs(ctx, "school", school.ID, 10)
	if err != nil {
		t.Fatalf("ListAuditLogs() error = %v", err)
	}
	if len(logs) != 1 || logs[0].Action != "school_created" || logs[0].ActorRole != RoleAdmin {
		t.Fatalf("unexpected audit logs = %+v", logs)
	}
}

func TestRegisterStudentSuccessAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	school, invite, err := st.CreateSchool(ctx, "THCS Hoa Binh", SchoolLevelTHCS, 0, 0, "HB-2026", 5, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}

	user, token, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: "hb-2026",
		Username:   " @Student.01 ",
		Password:   "pass1234",
		Name:       " Minh Anh ",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}
	if !strings.HasPrefix(user.ID, "usr_") || user.Username != "student.01" || user.Name != "Minh Anh" {
		t.Fatalf("unexpected user = %+v", user)
	}
	if user.Role != RoleStudent || user.SchoolID != school.ID || user.Status != UserStatusActive {
		t.Fatalf("unexpected user role/school/status = %+v", user)
	}
	if !strings.HasPrefix(user.AnonCode, "KB-") || len(user.AnonCode) != 11 {
		t.Fatalf("user.AnonCode = %q, want KB-XXXXXXXX", user.AnonCode)
	}
	if len(token) != 64 {
		t.Fatalf("token length = %d, want 64", len(token))
	}

	authed, err := st.AuthenticateToken(ctx, token)
	if err != nil {
		t.Fatalf("AuthenticateToken() error = %v", err)
	}
	if authed.ID != user.ID {
		t.Fatalf("authed.ID = %q, want %q", authed.ID, user.ID)
	}

	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "student.01",
		Password:   "pass1234",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username err = %v, want ErrConflict", err)
	}

	var usedCount int
	if err := st.DB().QueryRowContext(ctx, "SELECT used_count FROM school_invite_codes WHERE code = ?", invite.Code).Scan(&usedCount); err != nil {
		t.Fatalf("query used_count error = %v", err)
	}
	if usedCount != 1 {
		t.Fatalf("used_count = %d, want 1 (conflict must roll back increment)", usedCount)
	}

	invalidInputs := []RegisterStudentInput{
		{InviteCode: "", Username: "valid_user", Password: "password"},
		{InviteCode: invite.Code, Username: "ab", Password: "password"},
		{InviteCode: invite.Code, Username: strings.Repeat("a", 33), Password: "password"},
		{InviteCode: invite.Code, Username: "bad user!", Password: "password"},
		{InviteCode: invite.Code, Username: "valid_user2", Password: "12345"},
		{InviteCode: invite.Code, Username: "valid_user2", Password: strings.Repeat("p", 73)},
	}
	for idx, bad := range invalidInputs {
		if _, _, err := st.RegisterStudent(ctx, bad); !errors.Is(err, ErrValidation) {
			t.Fatalf("case %d: err = %v, want ErrValidation", idx, err)
		}
	}

	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: "UNKNOWN99",
		Username:   "valid_user2",
		Password:   "password",
	}); !errors.Is(err, ErrInvalidInviteCode) {
		t.Fatalf("unknown invite code err = %v, want ErrInvalidInviteCode", err)
	}

	logs, err := st.ListAuditLogs(ctx, "user", user.ID, 10)
	if err != nil {
		t.Fatalf("ListAuditLogs() error = %v", err)
	}
	if len(logs) != 1 || logs[0].Action != "student_registered" || logs[0].ActorID != user.ID {
		t.Fatalf("unexpected audit logs = %+v", logs)
	}
}

func TestRegisterStudentExpiryAndMaxUsesConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	_, expiredInv, err := st.CreateSchool(ctx, "Expired School", SchoolLevelTHCS, 0, 0, "EXPIRED1", 10, time.Now().UTC().Add(-time.Minute))
	if err != nil {
		t.Fatalf("CreateSchool(expired) error = %v", err)
	}
	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: expiredInv.Code,
		Username:   "student_exp",
		Password:   "password",
	}); !errors.Is(err, ErrInvalidInviteCode) {
		t.Fatalf("expired invite err = %v, want ErrInvalidInviteCode", err)
	}

	_, raceInv, err := st.CreateSchool(ctx, "Race School", SchoolLevelTHPT, 0, 0, "RACEONE1", 1, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool(race) error = %v", err)
	}

	workers := min(10, cap(st.bcryptSem))
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for idx := 0; idx < workers; idx++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			<-start
			_, _, regErr := st.RegisterStudent(ctx, RegisterStudentInput{
				InviteCode: raceInv.Code,
				Username:   "racer_" + string(rune('a'+workerIdx)),
				Password:   "password123",
			})
			errs <- regErr
		}(idx)
	}
	close(start)
	wg.Wait()
	close(errs)

	successCount := 0
	invalidInviteCount := 0
	for regErr := range errs {
		switch {
		case regErr == nil:
			successCount++
		case errors.Is(regErr, ErrInvalidInviteCode):
			invalidInviteCount++
		default:
			t.Fatalf("unexpected race error = %v", regErr)
		}
	}
	if successCount != 1 || invalidInviteCount != workers-1 {
		t.Fatalf("race results: success=%d invalidInvite=%d, want 1 and %d", successCount, invalidInviteCount, workers-1)
	}
}

func TestLogoutRevokesOnlyCurrentSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	_, inv, err := st.CreateSchool(ctx, "Logout School", SchoolLevelTHCS, 0, 0, "LOGOUT1", 10, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	user, token1, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "logout_user",
		Password:   "password123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}

	_, token2, err := st.Login(ctx, user.Username, "password123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	if err := st.Logout(ctx, token1); err != nil {
		t.Fatalf("Logout(token1) error = %v", err)
	}

	if err := st.Logout(ctx, token1); err != nil {
		t.Fatalf("Logout(token1 again) error = %v", err)
	}

	if _, err := st.AuthenticateToken(ctx, token1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("token1 after logout err = %v, want ErrInvalidCredentials", err)
	}
	authed2, err := st.AuthenticateToken(ctx, token2)
	if err != nil || authed2.ID != user.ID {
		t.Fatalf("token2 should remain valid: user=%+v err=%v", authed2, err)
	}
}

func TestPreferencesUpdateAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	_, inv, err := st.CreateSchool(ctx, "Prefs School", SchoolLevelTHCS, 0, 0, "PREFS01", 10, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	user, token, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "prefs_user",
		Password:   "password123",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}

	fortyRunes := strings.Repeat("á", 40)
	updated, err := st.UpdatePreferences(ctx, user.ID, UserPreferences{
		QuickReportLabel: "  " + fortyRunes + "  ",
		AINickname:       "  Bạn Đồng Hành  ",
		SilentVibrate:    true,
	})
	if err != nil {
		t.Fatalf("UpdatePreferences() error = %v", err)
	}
	if updated.Prefs.QuickReportLabel != fortyRunes || updated.Prefs.AINickname != "Bạn Đồng Hành" || !updated.Prefs.SilentVibrate {
		t.Fatalf("unexpected updated prefs = %+v", updated.Prefs)
	}

	authed, err := st.AuthenticateToken(ctx, token)
	if err != nil {
		t.Fatalf("AuthenticateToken() error = %v", err)
	}
	if authed.Prefs != updated.Prefs {
		t.Fatalf("persisted prefs = %+v, want %+v", authed.Prefs, updated.Prefs)
	}

	if _, err := st.UpdatePreferences(ctx, user.ID, UserPreferences{QuickReportLabel: strings.Repeat("á", 41)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("over-length QuickReportLabel err = %v, want ErrValidation", err)
	}
	if _, err := st.UpdatePreferences(ctx, user.ID, UserPreferences{AINickname: strings.Repeat("b", 41)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("over-length AINickname err = %v, want ErrValidation", err)
	}
	if _, err := st.UpdatePreferences(ctx, "usr_missing", UserPreferences{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user err = %v, want ErrNotFound", err)
	}

	logs, err := st.ListAuditLogs(ctx, "user", user.ID, 10)
	if err != nil {
		t.Fatalf("ListAuditLogs() error = %v", err)
	}
	if len(logs) == 0 || logs[0].Action != "preferences_updated" {
		t.Fatalf("unexpected audit log = %+v", logs)
	}
	var loggedPrefs UserPreferences
	if err := json.Unmarshal(logs[0].Detail, &loggedPrefs); err != nil {
		t.Fatalf("unmarshal audit detail error = %v", err)
	}
	if loggedPrefs != updated.Prefs {
		t.Fatalf("logged prefs = %+v, want %+v", loggedPrefs, updated.Prefs)
	}
}

func TestCounselorAndStaffManagement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	sch1, _, err := st.CreateSchool(ctx, "School One", SchoolLevelTHCS, 0, 0, "SCHONE01", 10, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool(1) error = %v", err)
	}
	sch2, _, err := st.CreateSchool(ctx, "School Two", SchoolLevelTHPT, 0, 0, "SCHTWO01", 10, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool(2) error = %v", err)
	}

	if _, err := st.CreateStaffUser(ctx, "badrole", "Bad", "password123", RoleStudent, sch1.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("student via CreateStaffUser err = %v, want ErrValidation", err)
	}
	if _, err := st.CreateStaffUser(ctx, "staff_nosch", "Staff", "password123", RoleSchoolStaff, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("school_staff without school err = %v, want ErrValidation", err)
	}
	if _, err := st.CreateStaffUser(ctx, "staff_badsch", "Staff", "password123", RoleSchoolStaff, "sch_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("school_staff missing school err = %v, want ErrNotFound", err)
	}

	staff, err := st.CreateStaffUser(ctx, "staff.one", "Co Hoa", "password123", RoleSchoolStaff, sch1.ID)
	if err != nil {
		t.Fatalf("CreateStaffUser(school_staff) error = %v", err)
	}
	if staff.Role != RoleSchoolStaff || staff.SchoolID != sch1.ID || staff.AnonCode != "" {
		t.Fatalf("unexpected staff user = %+v", staff)
	}
	if _, err := st.CreateStaffUser(ctx, "staff.one", "Dup", "password123", RoleAdmin, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate staff username err = %v, want ErrConflict", err)
	}

	counselor, err := st.CreateStaffUser(ctx, "counselor.an", "Tu Van An", "password123", RoleCounselor, "")
	if err != nil {
		t.Fatalf("CreateStaffUser(counselor) error = %v", err)
	}

	if _, _, err := st.AssignCounselorSchools(ctx, staff.ID, []string{sch1.ID}); !errors.Is(err, ErrValidation) {
		t.Fatalf("AssignCounselorSchools(staff) err = %v, want ErrValidation", err)
	}

	if _, _, err := st.AssignCounselorSchools(ctx, counselor.Username, []string{sch1.ID, "sch_missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AssignCounselorSchools(missing school) err = %v, want ErrNotFound", err)
	}

	assignedUser, schools, err := st.AssignCounselorSchools(ctx, counselor.Username, []string{sch2.ID, sch1.ID, sch1.ID})
	if err != nil {
		t.Fatalf("AssignCounselorSchools() error = %v", err)
	}
	if assignedUser.ID != counselor.ID || len(schools) != 2 {
		t.Fatalf("unexpected assignment result: user=%+v schools=%v", assignedUser, schools)
	}

	_, schools, err = st.AssignCounselorSchools(ctx, counselor.ID, []string{sch1.ID})
	if err != nil || len(schools) != 2 {
		t.Fatalf("re-assign schools=%v err=%v", schools, err)
	}
}

func TestDisabledAndPasswordResetRevokeSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	counselor, err := st.CreateStaffUser(ctx, "counselor.binh", "Binh", "oldpass123", RoleCounselor, "")
	if err != nil {
		t.Fatalf("CreateStaffUser() error = %v", err)
	}

	_, token1, err := st.Login(ctx, counselor.Username, "oldpass123")
	if err != nil {
		t.Fatalf("Login(1) error = %v", err)
	}

	disabledUser, err := st.SetUserDisabled(ctx, counselor.Username, true)
	if err != nil {
		t.Fatalf("SetUserDisabled(true) error = %v", err)
	}
	if disabledUser.Status != UserStatusDisabled {
		t.Fatalf("status = %q, want disabled", disabledUser.Status)
	}

	if _, err := st.AuthenticateToken(ctx, token1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("token after disable err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := st.Login(ctx, counselor.Username, "oldpass123"); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("login while disabled err = %v, want ErrAccountDisabled", err)
	}

	enabledUser, err := st.SetUserDisabled(ctx, counselor.ID, false)
	if err != nil || enabledUser.Status != UserStatusActive {
		t.Fatalf("SetUserDisabled(false) user=%+v err=%v", enabledUser, err)
	}
	_, token2, err := st.Login(ctx, counselor.Username, "oldpass123")
	if err != nil {
		t.Fatalf("Login after re-enable error = %v", err)
	}

	if _, err := st.ResetUserPassword(ctx, counselor.Username, "short"); !errors.Is(err, ErrValidation) {
		t.Fatalf("short password reset err = %v, want ErrValidation", err)
	}
	if _, err := st.ResetUserPassword(ctx, counselor.Username, "newpass456"); err != nil {
		t.Fatalf("ResetUserPassword() error = %v", err)
	}
	if _, err := st.AuthenticateToken(ctx, token2); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("token2 after password reset err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := st.Login(ctx, counselor.Username, "oldpass123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password login err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := st.Login(ctx, counselor.Username, "newpass456"); err != nil {
		t.Fatalf("new password login error = %v", err)
	}
}

func TestAdminCreateManagedUserAndListing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	sch1, _, err := st.CreateSchool(ctx, "THCS Hoa Hong", SchoolLevelTHCS, 0, 0, "HOA01", 50, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool(sch1) error = %v", err)
	}
	sch2, _, err := st.CreateSchool(ctx, "THPT Binh Minh", SchoolLevelTHPT, 0, 0, "BINH02", 50, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool(sch2) error = %v", err)
	}

	globalAdmin, err := st.CreateStaffUser(ctx, "admin.web", "Global Admin", "adminpass123", RoleAdmin, "")
	if err != nil {
		t.Fatalf("CreateStaffUser(global admin) error = %v", err)
	}
	scopedAdmin, err := st.CreateStaffUser(ctx, "admin.sch1", "School Admin", "adminpass123", RoleAdmin, sch1.ID)
	if err != nil {
		t.Fatalf("CreateStaffUser(scoped admin) error = %v", err)
	}
	nonAdmin := User{ID: "usr_staff", Role: RoleSchoolStaff, SchoolID: sch1.ID, Status: UserStatusActive}

	if _, err := st.ListSchools(ctx, nonAdmin); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ListSchools(nonAdmin) = %v, want ErrForbidden", err)
	}
	if _, err := st.ListManagedUsers(ctx, nonAdmin); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ListManagedUsers(nonAdmin) = %v, want ErrForbidden", err)
	}
	if _, err := st.CreateManagedUser(ctx, nonAdmin, CreateManagedUserInput{
		Username: "staff.a", Password: "secret123", Role: RoleSchoolStaff, SchoolID: sch1.ID,
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CreateManagedUser(nonAdmin) = %v, want ErrForbidden", err)
	}

	if _, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "admin.second", Password: "secret123", Role: RoleAdmin,
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CreateManagedUser(role=admin) = %v, want ErrForbidden", err)
	}
	if _, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "bad.role", Password: "secret123", Role: "superadmin",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("CreateManagedUser(invalid role) = %v, want ErrValidation", err)
	}

	createdStaff, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "staff.hoa", Name: "Cô Hoa", Password: "secret123", Role: RoleSchoolStaff, SchoolID: sch1.ID,
	})
	if err != nil || createdStaff.Role != RoleSchoolStaff || createdStaff.SchoolID != sch1.ID {
		t.Fatalf("CreateManagedUser(staff) = %+v, err = %v", createdStaff, err)
	}

	createdCounselor, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username:  "tvv.mai",
		Name:      "Cô Mai",
		Password:  "secret123",
		Role:      RoleCounselor,
		SchoolIDs: []string{sch2.ID, sch1.ID, sch1.ID},
	})
	if err != nil || len(createdCounselor.SchoolIDs) != 2 {
		t.Fatalf("CreateManagedUser(counselor) = %+v, err = %v", createdCounselor, err)
	}

	createdStudent, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "hs.minh", Name: "Minh", Password: "secret123", Role: RoleStudent, SchoolID: sch2.ID,
	})
	if err != nil || createdStudent.SchoolID != sch2.ID {
		t.Fatalf("CreateManagedUser(student) = %+v, err = %v", createdStudent, err)
	}

	loggedStudent, _, err := st.Login(ctx, "hs.minh", "secret123")
	if err != nil || !strings.HasPrefix(loggedStudent.AnonCode, "KB-") {
		t.Fatalf("student Login() user=%+v err=%v", loggedStudent, err)
	}
	rawStudentJSON, err := json.Marshal(createdStudent)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawStudentJSON), "anon_code") {
		t.Fatalf("AdminManagedUser JSON unexpectedly leaked anon_code: %s", string(rawStudentJSON))
	}

	if _, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "staff.hoa", Password: "secret123", Role: RoleSchoolStaff, SchoolID: sch1.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "staff.missing", Password: "secret123", Role: RoleSchoolStaff, SchoolID: "sch_missing",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing school err = %v, want ErrNotFound", err)
	}

	if _, err := st.CreateManagedUser(ctx, scopedAdmin, CreateManagedUserInput{
		Username: "staff.other", Password: "secret123", Role: RoleSchoolStaff, SchoolID: sch2.ID,
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin cross-school create = %v, want ErrForbidden", err)
	}
	scopedSchools, err := st.ListSchools(ctx, scopedAdmin)
	if err != nil || len(scopedSchools) != 1 || scopedSchools[0].ID != sch1.ID {
		t.Fatalf("ListSchools(scopedAdmin) = %+v, err = %v", scopedSchools, err)
	}
	scopedUsers, err := st.ListManagedUsers(ctx, scopedAdmin)
	if err != nil {
		t.Fatalf("ListManagedUsers(scopedAdmin) error = %v", err)
	}
	for _, u := range scopedUsers {
		if u.Username == "hs.minh" || u.Username == "admin.web" {
			t.Fatalf("scopedAdmin saw out-of-scope user: %+v", u)
		}
	}

	logs, err := st.ListAuditLogs(ctx, "user", createdStaff.ID, 5)
	if err != nil || len(logs) == 0 {
		t.Fatalf("ListAuditLogs() = %+v, err = %v", logs, err)
	}
	if logs[0].ActorID != globalAdmin.ID || logs[0].ActorRole != RoleAdmin || logs[0].Action != "user_created" {
		t.Fatalf("unexpected audit log entry: %+v", logs[0])
	}
}

func TestUserSchoolNameHydratedOnLoginAndTokenAuth(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	sch, _, err := st.CreateSchool(ctx, "THPT Chu Văn An", SchoolLevelTHPT, 0, 0, "CVA01", 10, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	if _, err := st.CreateStaffUser(ctx, "staff.cva", "Cô Mai", "secret123", RoleSchoolStaff, sch.ID); err != nil {
		t.Fatalf("CreateStaffUser(staff) error = %v", err)
	}
	if _, err := st.CreateStaffUser(ctx, "cou.global", "Tư vấn viên", "secret123", RoleCounselor, ""); err != nil {
		t.Fatalf("CreateStaffUser(counselor) error = %v", err)
	}

	loggedStaff, staffToken, err := st.Login(ctx, "staff.cva", "secret123")
	if err != nil {
		t.Fatalf("Login(staff.cva) error = %v", err)
	}
	if loggedStaff.SchoolName != "THPT Chu Văn An" {
		t.Fatalf("Login(staff).SchoolName = %q, want %q", loggedStaff.SchoolName, "THPT Chu Văn An")
	}

	authedStaff, err := st.AuthenticateToken(ctx, staffToken)
	if err != nil {
		t.Fatalf("AuthenticateToken(staff) error = %v", err)
	}
	if authedStaff.SchoolName != "THPT Chu Văn An" {
		t.Fatalf("AuthenticateToken(staff).SchoolName = %q, want %q", authedStaff.SchoolName, "THPT Chu Văn An")
	}

	loggedCounselor, counselorToken, err := st.Login(ctx, "cou.global", "secret123")
	if err != nil {
		t.Fatalf("Login(cou.global) error = %v", err)
	}
	if loggedCounselor.SchoolName != "" {
		t.Fatalf("Login(counselor).SchoolName = %q, want empty", loggedCounselor.SchoolName)
	}

	authedCounselor, err := st.AuthenticateToken(ctx, counselorToken)
	if err != nil {
		t.Fatalf("AuthenticateToken(counselor) error = %v", err)
	}
	if authedCounselor.SchoolName != "" {
		t.Fatalf("AuthenticateToken(counselor).SchoolName = %q, want empty", authedCounselor.SchoolName)
	}
}

func TestCreateStaffUserCounselorWithSchoolAndCreateInviteCode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	sch, _, err := st.CreateSchool(ctx, "THPT Nguyen Trai", SchoolLevelTHPT, 0, 0, "NT2026", 5, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	counselor, err := st.CreateStaffUser(ctx, "coun.sch", "Cô Lan", "secret123", RoleCounselor, sch.ID)
	if err != nil {
		t.Fatalf("CreateStaffUser(counselor, schoolID) error = %v", err)
	}
	if counselor.SchoolID != "" {
		t.Fatalf("expected counselor.SchoolID empty, got %q", counselor.SchoolID)
	}
	assigned, err := st.CounselorSchoolIDs(ctx, counselor.ID)
	if err != nil || len(assigned) != 1 || assigned[0] != sch.ID {
		t.Fatalf("CounselorSchoolIDs() = %v, err=%v; want [%s]", assigned, err, sch.ID)
	}

	if _, err := st.CreateInviteCode(ctx, "", "CODE1", 10, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty schoolID err = %v, want ErrValidation", err)
	}
	if _, err := st.CreateInviteCode(ctx, "sch_missing", "CODE1", 10, time.Time{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing school err = %v, want ErrNotFound", err)
	}
	if _, err := st.CreateInviteCode(ctx, sch.ID, "nt2026", 10, time.Time{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate invite code err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateInviteCode(ctx, sch.ID, "bad code", 10, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("whitespace invite code err = %v, want ErrValidation", err)
	}
	if _, err := st.CreateInviteCode(ctx, sch.ID, strings.Repeat("A", 65), 10, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("overlong invite code err = %v, want ErrValidation", err)
	}

	inv, err := st.CreateInviteCode(ctx, sch.ID, "NT2026-B", 2, time.Now().UTC().Add(24*time.Hour))
	if err != nil {
		t.Fatalf("CreateInviteCode() error = %v", err)
	}
	if inv.Code != "NT2026-B" || inv.SchoolID != sch.ID || inv.MaxUses != 2 {
		t.Fatalf("unexpected invite: %+v", inv)
	}

	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.invite2",
		Password:   "secret123",
	})
	if err != nil || stu.SchoolID != sch.ID {
		t.Fatalf("RegisterStudent with new invite code failed: stu=%+v err=%v", stu, err)
	}
}

func TestWebAdminSchoolsInvitesAndUserLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	globalAdmin, err := st.CreateStaffUser(ctx, "admin.global", "Global Admin", "adminpass123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}

	created1, err := st.CreateManagedSchool(ctx, globalAdmin, CreateSchoolInput{
		Name:          "THPT Chu Văn An",
		Level:         SchoolLevelTHPT,
		SLAOrangeMins: 180,
		SLAYellowMins: 720,
		InviteCode:    "CVA-2026",
		MaxUses:       40,
		ExpiresDays:   30,
	})
	if err != nil {
		t.Fatalf("CreateManagedSchool(1) error = %v", err)
	}
	if created1.School.SLAOrangeMins != 180 || created1.InviteCode.Code != "CVA-2026" || created1.InviteCode.MaxUses != 40 {
		t.Fatalf("unexpected created1: %+v", created1)
	}
	created2, err := st.CreateManagedSchool(ctx, globalAdmin, CreateSchoolInput{
		Name:  "THCS Lê Lợi",
		Level: SchoolLevelTHCS,
	})
	if err != nil {
		t.Fatalf("CreateManagedSchool(2) error = %v", err)
	}
	if created2.School.SLAOrangeMins != defaultSLAOrangeMins || created2.School.SLAYellowMins != defaultSLAYellowMins {
		t.Fatalf("unexpected default SLAs: %+v", created2.School)
	}

	schoolLogs, err := st.ListAuditLogs(ctx, "school", created1.School.ID, 5)
	if err != nil || len(schoolLogs) == 0 || schoolLogs[0].ActorID != globalAdmin.ID || schoolLogs[0].Action != "school_created" {
		t.Fatalf("unexpected school audit logs: %+v, err=%v", schoolLogs, err)
	}

	scopedAdmin, err := st.CreateStaffUser(ctx, "admin.cva", "CVA Admin", "adminpass123", RoleAdmin, created1.School.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateManagedSchool(ctx, scopedAdmin, CreateSchoolInput{Name: "Blocked", Level: SchoolLevelTHCS}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin CreateManagedSchool err = %v, want ErrForbidden", err)
	}

	newName := "THPT Chu Văn An (Cơ sở 1)"
	newOrange := 120
	updatedSchool, err := st.UpdateManagedSchool(ctx, globalAdmin, created1.School.ID, UpdateSchoolInput{
		Name:          &newName,
		SLAOrangeMins: &newOrange,
	})
	if err != nil {
		t.Fatalf("UpdateManagedSchool() error = %v", err)
	}
	if updatedSchool.Name != newName || updatedSchool.SLAOrangeMins != 120 || updatedSchool.SLAYellowMins != 720 {
		t.Fatalf("unexpected updatedSchool: %+v", updatedSchool)
	}
	if _, err := st.UpdateManagedSchool(ctx, scopedAdmin, created1.School.ID, UpdateSchoolInput{Name: &newName}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin UpdateManagedSchool err = %v, want ErrForbidden", err)
	}

	if _, err := st.CreateManagedInviteCode(ctx, scopedAdmin, created2.School.ID, CreateInviteCodeInput{Code: "NOPE01"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin cross-school invite create err = %v, want ErrForbidden", err)
	}
	scopedInvite, err := st.CreateManagedInviteCode(ctx, scopedAdmin, created1.School.ID, CreateInviteCodeInput{
		Code:        "CVA-EXTRA",
		MaxUses:     15,
		ExpiresDays: 14,
	})
	if err != nil || scopedInvite.Code != "CVA-EXTRA" || scopedInvite.MaxUses != 15 {
		t.Fatalf("CreateManagedInviteCode(scopedAdmin) = %+v, err=%v", scopedInvite, err)
	}
	scopedInvites, err := st.ListSchoolInviteCodes(ctx, scopedAdmin, "")
	if err != nil || len(scopedInvites) != 2 {
		t.Fatalf("ListSchoolInviteCodes(scopedAdmin) = %+v, err=%v", scopedInvites, err)
	}
	if _, err := st.ListSchoolInviteCodes(ctx, scopedAdmin, created2.School.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ListSchoolInviteCodes(scopedAdmin cross-school) err = %v, want ErrForbidden", err)
	}
	allInvites, err := st.ListSchoolInviteCodes(ctx, globalAdmin, "")
	if err != nil || len(allInvites) != 3 {
		t.Fatalf("ListSchoolInviteCodes(globalAdmin) = %+v, err=%v", allInvites, err)
	}

	staff1, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "staff.cva", Name: "Thầy An", Password: "password123", Role: RoleSchoolStaff, SchoolID: created1.School.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "tvv.multi", Name: "Cô Bình", Password: "password123", Role: RoleCounselor, SchoolIDs: []string{created1.School.ID, created2.School.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	student, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username: "hs.cva", Name: "Minh", Password: "password123", Role: RoleStudent, SchoolID: created1.School.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.SetManagedUserStatus(ctx, globalAdmin, scopedAdmin.ID, UserStatusDisabled); !errors.Is(err, ErrForbidden) {
		t.Fatalf("SetManagedUserStatus(admin) err = %v, want ErrForbidden", err)
	}
	if _, err := st.ResetManagedUserPassword(ctx, globalAdmin, scopedAdmin.ID, "newpass123"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ResetManagedUserPassword(admin) err = %v, want ErrForbidden", err)
	}

	if _, err := st.SetManagedUserStatus(ctx, scopedAdmin, counselor.ID, UserStatusDisabled); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin disable multi-school counselor err = %v, want ErrForbidden", err)
	}
	if _, err := st.ResetManagedUserPassword(ctx, scopedAdmin, counselor.ID, "newpass123"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin reset multi-school counselor err = %v, want ErrForbidden", err)
	}
	if _, err := st.SetManagedCounselorSchools(ctx, scopedAdmin, counselor.ID, []string{created1.School.ID}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scopedAdmin reassign counselor schools err = %v, want ErrForbidden", err)
	}

	_, staffTok, err := st.Login(ctx, staff1.Username, "password123")
	if err != nil {
		t.Fatal(err)
	}
	disabledStaff, err := st.SetManagedUserStatus(ctx, scopedAdmin, staff1.ID, UserStatusDisabled)
	if err != nil || disabledStaff.Status != UserStatusDisabled {
		t.Fatalf("SetManagedUserStatus(disable) = %+v, err=%v", disabledStaff, err)
	}
	if _, err := st.AuthenticateToken(ctx, staffTok); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("revoked session err = %v, want ErrInvalidCredentials", err)
	}
	enabledStaff, err := st.SetManagedUserStatus(ctx, scopedAdmin, staff1.ID, UserStatusActive)
	if err != nil || enabledStaff.Status != UserStatusActive {
		t.Fatalf("SetManagedUserStatus(active) = %+v, err=%v", enabledStaff, err)
	}

	_, stuTok, err := st.Login(ctx, student.Username, "password123")
	if err != nil {
		t.Fatal(err)
	}
	resetStu, err := st.ResetManagedUserPassword(ctx, scopedAdmin, student.ID, "newstudentpass")
	if err != nil || resetStu.ID != student.ID {
		t.Fatalf("ResetManagedUserPassword(student) = %+v, err=%v", resetStu, err)
	}
	if _, err := st.AuthenticateToken(ctx, stuTok); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("student session after password reset err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := st.Login(ctx, student.Username, "newstudentpass"); err != nil {
		t.Fatalf("student login with new password failed: %v", err)
	}

	if _, err := st.SetManagedCounselorSchools(ctx, globalAdmin, staff1.ID, []string{created1.School.ID}); !errors.Is(err, ErrValidation) {
		t.Fatalf("SetManagedCounselorSchools(non-counselor) err = %v, want ErrValidation", err)
	}
	narrowedCoun, err := st.SetManagedCounselorSchools(ctx, globalAdmin, counselor.ID, []string{created2.School.ID})
	if err != nil || len(narrowedCoun.SchoolIDs) != 1 || narrowedCoun.SchoolIDs[0] != created2.School.ID {
		t.Fatalf("SetManagedCounselorSchools(narrow) = %+v, err=%v", narrowedCoun, err)
	}
	clearedCoun, err := st.SetManagedCounselorSchools(ctx, globalAdmin, counselor.ID, []string{})
	if err != nil || len(clearedCoun.SchoolIDs) != 0 {
		t.Fatalf("SetManagedCounselorSchools(clear) = %+v, err=%v", clearedCoun, err)
	}
}

func TestRegisterStudentSchoolNameNameLimitAndRevokedSessionPrune(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	sch, inv, err := st.CreateSchool(ctx, "THPT Lam Sơn", SchoolLevelTHPT, 0, 0, "LS-2026", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	overlong := strings.Repeat("a", maxDisplayNameRunes+1)
	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.longname",
		Password:   "secret123",
		Name:       overlong,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("RegisterStudent overlong name err = %v, want ErrValidation", err)
	}
	if _, err := st.CreateStaffUser(ctx, "staff.longname", overlong, "secret123", RoleSchoolStaff, sch.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("CreateStaffUser overlong name err = %v, want ErrValidation", err)
	}

	stu, tok, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.lamson",
		Password:   "secret123",
		Name:       "An",
	})
	if err != nil {
		t.Fatalf("RegisterStudent() error = %v", err)
	}
	if stu.SchoolName != "THPT Lam Sơn" {
		t.Fatalf("RegisterStudent().SchoolName = %q, want %q", stu.SchoolName, "THPT Lam Sơn")
	}

	oldRevoked := FormatTime(time.Now().UTC().Add(-2 * time.Hour))
	if err := st.withWriteConn(ctx, cacheDomainAll, func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE token_hash = ?`, oldRevoked, HashToken(tok)); err != nil {
			return err
		}
		st.lastSessionPrune.Store(0)
		_, _, err := st.pruneExpiredSessionsAndPushConn(ctx, time.Now().UTC())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	var remaining int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, HashToken(tok)).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("revoked session past grace period still present: count=%d", remaining)
	}
}

func TestLoginTOCTOURevalidatesPasswordAndStatus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	sch, inv, err := st.CreateSchool(ctx, "THPT TOCTOU", SchoolLevelTHPT, 240, 1440, "TOCTOU1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu1, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.toctou.pw",
		Password:   "initialpass",
		Name:       "PW",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu2, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.toctou.dis",
		Password:   "initialpass",
		Name:       "DIS",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = sch

	st.writeSem <- struct{}{}
	pwDone := make(chan error, 1)
	go func() {
		_, _, loginErr := st.Login(ctx, stu1.Username, "initialpass")
		pwDone <- loginErr
	}()
	time.Sleep(150 * time.Millisecond)
	if _, err := st.db.ExecContext(ctx, `UPDATE users SET pass_hash = 'rotated_hash' WHERE id = ?`, stu1.ID); err != nil {
		<-st.writeSem
		t.Fatal(err)
	}
	<-st.writeSem
	if err := <-pwDone; !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login after concurrent pass_hash change err = %v, want ErrInvalidCredentials", err)
	}

	st.writeSem <- struct{}{}
	disDone := make(chan error, 1)
	go func() {
		_, _, loginErr := st.Login(ctx, stu2.Username, "initialpass")
		disDone <- loginErr
	}()
	time.Sleep(150 * time.Millisecond)
	if _, err := st.db.ExecContext(ctx, `UPDATE users SET status = ? WHERE id = ?`, UserStatusDisabled, stu2.ID); err != nil {
		<-st.writeSem
		t.Fatal(err)
	}
	<-st.writeSem
	if err := <-disDone; !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("Login after concurrent disable err = %v, want ErrAccountDisabled", err)
	}
}

func TestPasscodeLockoutDisplayNamesSLAsAndFiltering(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	admin, err := st.CreateStaffUser(ctx, "admin.hard", "Admin", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.CreateSchool(ctx, "Bad\u202ESchool", SchoolLevelTHPT, 240, 1440, "BADBIDI1", 10, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bidi school name err = %v, want ErrValidation", err)
	}
	if _, _, err := st.CreateSchool(ctx, "BadSLA", SchoolLevelTHPT, 500, 240, "BADSLA1", 10, time.Time{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("slaOrange > slaYellow err = %v, want ErrValidation", err)
	}

	sch, inv, err := st.CreateSchool(ctx, "THPT Hardening", SchoolLevelTHPT, 240, 1440, "HARD001", 300, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.bidi",
		Password:   "secret123",
		Name:       "An\u202E",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bidi user name err = %v, want ErrValidation", err)
	}

	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.passlock",
		Password:   "secret123",
		Name:       "An",
	})
	if err != nil {
		t.Fatal(err)
	}

	beforeLogs, err := st.ListAuditLogs(ctx, "user", stu.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PatchPreferences(ctx, stu.ID, UserPreferencesPatch{}); err != nil {
		t.Fatalf("empty PatchPreferences err = %v", err)
	}
	afterLogs, err := st.ListAuditLogs(ctx, "user", stu.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterLogs) != len(beforeLogs) {
		t.Fatalf("empty PatchPreferences must not emit audit log: before=%d after=%d", len(beforeLogs), len(afterLogs))
	}

	if _, err := st.SetPasscode(ctx, stu.ID, SetPasscodeInput{NewPasscode: "1234"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < passcodeLockoutThreshold-1; i++ {
		ok, err := st.VerifyPasscode(ctx, stu.ID, "0000")
		if err != nil || ok {
			t.Fatalf("wrong passcode attempt %d: ok=%v err=%v", i+1, ok, err)
		}
	}
	assertLockedTier := func(label string, err error, minSecs, maxSecs int) {
		t.Helper()
		if !errors.Is(err, ErrRateLimited) {
			t.Fatalf("%s err = %v, want ErrRateLimited", label, err)
		}
		var lockedErr PasscodeLockedError
		if !errors.As(err, &lockedErr) {
			t.Fatalf("%s err = %T (%v), want PasscodeLockedError", label, err, err)
		}
		if lockedErr.RetryAfterSeconds < minSecs || lockedErr.RetryAfterSeconds > maxSecs {
			t.Fatalf("%s RetryAfterSeconds = %d, want [%d..%d]", label, lockedErr.RetryAfterSeconds, minSecs, maxSecs)
		}
	}

	_, err = st.VerifyPasscode(ctx, stu.ID, "0000")
	assertLockedTier("5th failed passcode", err, 55, 60)

	_, err = st.VerifyPasscode(ctx, stu.ID, "1234")
	assertLockedTier("correct passcode while locked", err, 1, 60)

	_, err = st.SetPasscode(ctx, stu.ID, SetPasscodeInput{CurrentPasscode: "1234", NewPasscode: "5678"})
	assertLockedTier("SetPasscode while locked", err, 1, 60)

	for _, tier := range []struct {
		label   string
		minSecs int
		maxSecs int
	}{
		{label: "6th failed passcode", minSecs: 295, maxSecs: 300},
		{label: "7th failed passcode", minSecs: 895, maxSecs: 900},
		{label: "8th failed passcode", minSecs: 3595, maxSecs: 3600},
	} {
		if _, err := st.db.ExecContext(ctx, `UPDATE users SET passcode_locked_until = ? WHERE id = ?`, FormatTime(time.Now().UTC().Add(-time.Second)), stu.ID); err != nil {
			t.Fatal(err)
		}
		_, err = st.VerifyPasscode(ctx, stu.ID, "0000")
		assertLockedTier(tier.label, err, tier.minSecs, tier.maxSecs)
	}

	if _, err := st.db.ExecContext(ctx, `UPDATE users SET passcode_locked_until = ? WHERE id = ?`, FormatTime(time.Now().UTC().Add(-time.Second)), stu.ID); err != nil {
		t.Fatal(err)
	}
	ok, err := st.VerifyPasscode(ctx, stu.ID, "1234")
	if err != nil || !ok {
		t.Fatalf("correct passcode after lockout expiry: ok=%v err=%v", ok, err)
	}
	var failedAttempts int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT passcode_failed_attempts FROM users WHERE id = ?`, stu.ID).Scan(&failedAttempts); err != nil {
		t.Fatal(err)
	}
	if failedAttempts != 0 {
		t.Fatalf("passcode_failed_attempts = %d after success, want 0", failedAttempts)
	}

	st.localWritingMask.Store(uint32(cacheDomainPasscode))
	if _, ok := st.syncExternalStamp(cacheDomainAuth | cacheDomainPasscode); ok {
		st.localWritingMask.Store(0)
		t.Fatal("syncExternalStamp(cacheDomainAuth|cacheDomainPasscode) should be false while cacheDomainPasscode write is in flight")
	}
	if _, ok := st.syncExternalStamp(cacheDomainAuth); !ok {
		st.localWritingMask.Store(0)
		t.Fatal("cacheDomainPasscode write should not block unrelated cacheDomainAuth cache reads")
	}
	st.localWritingMask.Store(0)

	coun, err := st.CreateCounselorForSchool(ctx, "coun.hard", "Cô Lan", "secret123", sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetManagedCounselorSchools(ctx, admin, coun.ID, nil); !errors.Is(err, ErrValidation) {
		t.Fatalf("SetManagedCounselorSchools(nil) err = %v, want ErrValidation", err)
	}

	nowStr := FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := 0; i < 210; i++ {
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, prefs_json, status, created_at)
				 VALUES (?, ?, ?, 'x', ?, ?, '{}', ?, ?)`,
				fmt.Sprintf("usr_bulk_%03d", i),
				fmt.Sprintf("bulkstu%03d", i),
				"Bulk",
				RoleStudent,
				sch.ID,
				UserStatusActive,
				nowStr,
			); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	listed, err := st.ListManagedUsersFiltered(ctx, admin, "", "")
	if err != nil {
		t.Fatal(err)
	}
	foundCounselor := false
	for _, item := range listed {
		if item.ID == coun.ID {
			foundCounselor = true
			break
		}
	}
	if !foundCounselor {
		t.Fatalf("counselor hidden behind >200 students in ListManagedUsersFiltered")
	}
	onlyCounselors, err := st.ListManagedUsersFiltered(ctx, admin, sch.ID, RoleCounselor)
	if err != nil || len(onlyCounselors) != 1 || onlyCounselors[0].ID != coun.ID {
		t.Fatalf("ListManagedUsersFiltered(counselor) = %+v, err=%v", onlyCounselors, err)
	}
	if _, err := st.ListManagedUsersFiltered(ctx, admin, "", "bogus"); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid role filter err = %v, want ErrValidation", err)
	}
}

func TestConcurrentPasscodeLockoutDisabledUsersAndPruneRollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	admin, err := st.CreateStaffUser(ctx, "admin.passrace", "Admin", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	_, inv, err := st.CreateSchool(ctx, "THPT PassRace", SchoolLevelTHPT, 240, 1440, "PASSRACE1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.passrace",
		Password:   "secret123",
		Name:       "Race",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPasscode(ctx, stu.ID, SetPasscodeInput{NewPasscode: "1234"}); err != nil {
		t.Fatal(err)
	}

	const workers = 10
	type verifyResult struct {
		ok  bool
		err error
	}
	results := make(chan verifyResult, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, verifyErr := st.VerifyPasscode(ctx, stu.ID, "0000")
			results <- verifyResult{ok: ok, err: verifyErr}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	invalidCount := 0
	rateLimitedCount := 0
	for res := range results {
		if res.ok {
			t.Fatal("wrong passcode unexpectedly verified")
		}
		switch {
		case res.err == nil:
			invalidCount++
		case errors.Is(res.err, ErrRateLimited):
			rateLimitedCount++
		default:
			t.Fatalf("unexpected VerifyPasscode error: %v", res.err)
		}
	}
	if invalidCount != passcodeLockoutThreshold-1 || rateLimitedCount != workers-(passcodeLockoutThreshold-1) {
		t.Fatalf("concurrent lockout counts: invalid=%d rateLimited=%d, want %d and %d",
			invalidCount, rateLimitedCount, passcodeLockoutThreshold-1, workers-(passcodeLockoutThreshold-1))
	}
	var dbAttempts int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT passcode_failed_attempts FROM users WHERE id = ?`, stu.ID).Scan(&dbAttempts); err != nil {
		t.Fatal(err)
	}
	if dbAttempts != passcodeLockoutThreshold {
		t.Fatalf("passcode_failed_attempts = %d, want %d", dbAttempts, passcodeLockoutThreshold)
	}

	stuDis, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.disabled.ops",
		Password:   "secret123",
		Name:       "Disabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPasscode(ctx, stuDis.ID, SetPasscodeInput{NewPasscode: "2468"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetManagedUserStatus(ctx, admin, stuDis.ID, UserStatusDisabled); err != nil {
		t.Fatal(err)
	}

	if _, err := st.PatchPreferences(ctx, stuDis.ID, UserPreferencesPatch{}); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("empty PatchPreferences on disabled user err = %v, want ErrAccountDisabled", err)
	}
	label := "SOS"
	if _, err := st.PatchPreferences(ctx, stuDis.ID, UserPreferencesPatch{QuickReportLabel: &label}); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("PatchPreferences on disabled user err = %v, want ErrAccountDisabled", err)
	}
	if _, err := st.SetPasscode(ctx, stuDis.ID, SetPasscodeInput{CurrentPasscode: "2468", NewPasscode: "1357"}); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("SetPasscode on disabled user err = %v, want ErrAccountDisabled", err)
	}
	if _, err := st.VerifyPasscode(ctx, stuDis.ID, "2468"); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("VerifyPasscode(correct) on disabled user err = %v, want ErrAccountDisabled", err)
	}
	if _, err := st.VerifyPasscode(ctx, stuDis.ID, "0000"); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("VerifyPasscode(wrong) on disabled user err = %v, want ErrAccountDisabled", err)
	}

	stuNoPin, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "stu.disabled.nopin",
		Password:   "secret123",
		Name:       "NoPin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetManagedUserStatus(ctx, admin, stuNoPin.ID, UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	if _, err := st.VerifyPasscode(ctx, stuNoPin.ID, "1234"); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("VerifyPasscode on disabled user without passcode err = %v, want ErrAccountDisabled", err)
	}

	st.lastSessionPrune.Store(0)
	rollbackSentinel := errors.New("rollback")
	err = st.withWriteConn(ctx, cacheDomainAll, func(ctx context.Context, _ *sql.Conn) error {
		pruned, _, pruneErr := st.pruneExpiredSessionsAndPushConn(ctx, time.Now().UTC())
		if pruneErr != nil {
			return pruneErr
		}
		if !pruned {
			t.Fatal("expected pruneExpiredSessionsAndPushConn to report pruned=true")
		}
		return rollbackSentinel
	})
	if !errors.Is(err, rollbackSentinel) {
		t.Fatalf("expected rollback sentinel, got %v", err)
	}
	if got := st.lastSessionPrune.Load(); got != 0 {
		t.Fatalf("lastSessionPrune updated to %d on rolled-back tx, want 0", got)
	}
}

func TestConcurrentPasscodeSerializationBlocksBypassAtLockoutBoundary(t *testing.T) {
	ctx := context.Background()
	st := newAuthTestStore(t)
	st.bcryptCostOverride = bcrypt.DefaultCost

	_, invite, err := st.CreateSchool(ctx, "THPT LockBoundary", SchoolLevelTHPT, 240, 1440, "LOCKB01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.lockboundary",
		Password:   "secret123",
		Name:       "Lock Boundary",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPasscode(ctx, student.ID, SetPasscodeInput{NewPasscode: "1234"}); err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < passcodeLockoutThreshold-1; attempt++ {
		valid, verifyErr := st.VerifyPasscode(ctx, student.ID, "0000")
		if verifyErr != nil || valid {
			t.Fatalf("warmup wrong attempt %d = (%v, %v), want (false, nil)", attempt+1, valid, verifyErr)
		}
	}

	fifthWrongErrCh := make(chan error, 1)
	go func() {
		_, verifyErr := st.VerifyPasscode(ctx, student.ID, "0000")
		fifthWrongErrCh <- verifyErr
	}()

	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) && len(st.bcryptSem) == 0 {
		time.Sleep(time.Millisecond)
	}
	if len(st.bcryptSem) == 0 {
		t.Fatal("timed out waiting for 5th wrong passcode attempt to enter bcrypt")
	}

	type verifyOutcome struct {
		valid bool
		err   error
	}
	correctVerifyCh := make(chan verifyOutcome, 1)
	go func() {
		valid, verifyErr := st.VerifyPasscode(ctx, student.ID, "1234")
		correctVerifyCh <- verifyOutcome{valid: valid, err: verifyErr}
	}()

	rotateErrCh := make(chan error, 1)
	go func() {
		_, setErr := st.SetPasscode(ctx, student.ID, SetPasscodeInput{CurrentPasscode: "1234", NewPasscode: "5678"})
		rotateErrCh <- setErr
	}()

	if fifthErr := <-fifthWrongErrCh; !errors.Is(fifthErr, ErrRateLimited) {
		t.Fatalf("5th wrong attempt err = %v, want ErrRateLimited", fifthErr)
	}
	correctOutcome := <-correctVerifyCh
	if correctOutcome.valid || !errors.Is(correctOutcome.err, ErrRateLimited) {
		t.Fatalf("concurrent correct VerifyPasscode bypassed lockout: valid=%v err=%v", correctOutcome.valid, correctOutcome.err)
	}
	if rotateErr := <-rotateErrCh; !errors.Is(rotateErr, ErrRateLimited) {
		t.Fatalf("concurrent SetPasscode bypassed lockout: err=%v", rotateErr)
	}
}

func TestPasskeyRevokedOnPasswordResetAndAccountDisable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	_, invite, err := st.CreateSchool(ctx, "THPT PasskeyRevoke", SchoolLevelTHPT, 240, 1440, "PKREV01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.pkrevoke",
		Password:   "secret123",
		Name:       "PK Revoke",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPasscode(ctx, student.ID, SetPasscodeInput{NewPasscode: "1234"}); err != nil {
		t.Fatal(err)
	}

	seedPasskey := func(credID string) {
		t.Helper()
		rev, revErr := st.PasscodeRevision(ctx, student.ID)
		if revErr != nil {
			t.Fatal(revErr)
		}
		if addErr := st.AddPasskey(ctx, student.ID, "keben.vn", rev, PasskeyRecord{
			ID:   []byte(credID),
			JSON: []byte(`{"id":"` + credID + `"}`),
		}); addErr != nil {
			t.Fatal(addErr)
		}
	}

	seedPasskey("cred-reset")
	if _, err := st.ResetUserPassword(ctx, student.ID, "newsecret456"); err != nil {
		t.Fatal(err)
	}
	records, err := st.Passkeys(ctx, student.ID, "keben.vn")
	if err != nil || len(records) != 0 {
		t.Fatalf("expected passkeys revoked after ResetUserPassword, got len=%d err=%v", len(records), err)
	}

	seedPasskey("cred-disable")
	if _, err := st.SetUserDisabled(ctx, student.ID, true); err != nil {
		t.Fatal(err)
	}
	records, err = st.Passkeys(ctx, student.ID, "keben.vn")
	if err != nil || len(records) != 0 {
		t.Fatalf("expected passkeys revoked after SetUserDisabled, got len=%d err=%v", len(records), err)
	}
}

func TestPasswordValidationRunesAndBytes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	_, invite, err := st.CreateSchool(ctx, "THPT PasswordRules", SchoolLevelTHPT, 240, 1440, "PWRULE1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	for _, invalidPassword := range []string{
		"12345",
		"ábcdf",
		strings.Repeat("p", 73),
		strings.Repeat("á", 37),
	} {
		if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
			InviteCode: invite.Code,
			Username:   "pw_invalid",
			Password:   invalidPassword,
		}); !errors.Is(err, ErrValidation) {
			t.Fatalf("RegisterStudent(%q) err = %v, want ErrValidation", invalidPassword, err)
		}
	}

	for idx, validPassword := range []string{
		"ábcdef",
		strings.Repeat("p", 72),
		strings.Repeat("á", 36),
	} {
		username := fmt.Sprintf("pw_valid_%d", idx)
		if _, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
			InviteCode: invite.Code,
			Username:   username,
			Password:   validPassword,
		}); err != nil {
			t.Fatalf("RegisterStudent(%q) err = %v, want nil", validPassword, err)
		}
	}
}

func TestPasscodeLockRespectsContextCancellation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newAuthTestStore(t)

	_, invite, err := st.CreateSchool(ctx, "THPT PasscodeCancel", SchoolLevelTHPT, 240, 1440, "PKCAN01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.passcodecancel",
		Password:   "secret123",
		Name:       "Passcode Cancel",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPasscode(ctx, student.ID, SetPasscodeInput{NewPasscode: "1234"}); err != nil {
		t.Fatal(err)
	}

	unlockHeld, lockErr := st.lockUserPasscode(ctx, student.ID)
	if lockErr != nil {
		t.Fatalf("initial lockUserPasscode error = %v", lockErr)
	}
	defer unlockHeld()

	canceledCtx, cancelNow := context.WithCancel(ctx)
	cancelNow()
	if _, verifyErr := st.VerifyPasscode(canceledCtx, student.ID, "1234"); !errors.Is(verifyErr, context.Canceled) {
		t.Fatalf("VerifyPasscode with canceled ctx err = %v, want context.Canceled", verifyErr)
	}

	timeoutCtx, cancelTimeout := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancelTimeout()
	startedAt := time.Now()
	if _, setErr := st.SetPasscode(timeoutCtx, student.ID, SetPasscodeInput{CurrentPasscode: "1234", NewPasscode: "5678"}); !errors.Is(setErr, context.DeadlineExceeded) {
		t.Fatalf("SetPasscode with expired ctx err = %v, want context.DeadlineExceeded", setErr)
	}
	if elapsed := time.Since(startedAt); elapsed > time.Second {
		t.Fatalf("SetPasscode blocked for %v after context deadline", elapsed)
	}
}
