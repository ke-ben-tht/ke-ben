package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"keben/internal/store"
)

func TestAdminAccountProvisioningAndReadOnlySchoolViews(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	ctx := context.Background()

	seedRouteTestSchool(t, env.store, "sch_1", "THPT Nguyễn Du")
	seedRouteTestSchool(t, env.store, "sch_2", "THCS Lê Quý Đôn")

	stu1, stu1Token := seedRouteTestUserAndToken(t, env.store, "usr_stu1", "stu.one", store.RoleStudent, "sch_1", "KB-ANON01")
	_, staff1Token := seedRouteTestUserAndToken(t, env.store, "usr_staff1", "staff.one", store.RoleSchoolStaff, "sch_1", "")
	coun1, coun1Token := seedRouteTestUserAndToken(t, env.store, "usr_coun1", "coun.one", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_1")
	adminUser, adminToken := seedRouteTestUserAndToken(t, env.store, "usr_admin1", "admin.web", store.RoleAdmin, "", "")
	_, scopedAdminToken := seedRouteTestUserAndToken(t, env.store, "usr_admin2", "admin.sch1", store.RoleAdmin, "sch_1", "")

	doCaseJSONRequest(t, env.mux, "GET", "/api/admin/schools", "", "", http.StatusUnauthorized)
	for _, tok := range []string{stu1Token, staff1Token, coun1Token} {
		doCaseJSONRequest(t, env.mux, "GET", "/api/admin/schools", tok, "", http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "GET", "/api/admin/users", tok, "", http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "POST", "/api/admin/users", tok, `{"username":"x.user","password":"secret123","role":"school_staff","school_id":"sch_1"}`, http.StatusForbidden)
	}

	schoolsRes := doCaseJSONRequest(t, env.mux, "GET", "/api/admin/schools", adminToken, "", http.StatusOK)
	var schools []store.School
	if err := json.Unmarshal(schoolsRes.Body.Bytes(), &schools); err != nil {
		t.Fatalf("unmarshal schools: %v", err)
	}
	if len(schools) != 2 {
		t.Fatalf("expected 2 schools, got %+v", schools)
	}

	doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/users",
		adminToken,
		`{"username":"admin.rogue","password":"secret123","role":"admin"}`,
		http.StatusForbidden,
	)

	staffCreateRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/users",
		adminToken,
		`{"username":"staff.created","name":"Đầu mối mới","password":"secret123","role":"school_staff","school_id":"sch_2"}`,
		http.StatusCreated,
	)
	var createdStaff store.AdminManagedUser
	if err := json.Unmarshal(staffCreateRes.Body.Bytes(), &createdStaff); err != nil {
		t.Fatalf("unmarshal createdStaff: %v", err)
	}
	if createdStaff.Username != "staff.created" || createdStaff.Role != store.RoleSchoolStaff || createdStaff.SchoolID != "sch_2" {
		t.Fatalf("unexpected createdStaff: %+v", createdStaff)
	}

	counCreateRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/users",
		adminToken,
		`{"username":"coun.created","name":"Cô Tư vấn","password":"secret123","role":"counselor","school_ids":["sch_1","sch_2"]}`,
		http.StatusCreated,
	)
	var createdCounselor store.AdminManagedUser
	if err := json.Unmarshal(counCreateRes.Body.Bytes(), &createdCounselor); err != nil {
		t.Fatalf("unmarshal createdCounselor: %v", err)
	}
	if createdCounselor.Role != store.RoleCounselor || len(createdCounselor.SchoolIDs) != 2 {
		t.Fatalf("unexpected createdCounselor: %+v", createdCounselor)
	}

	stuCreateRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/users",
		adminToken,
		`{"username":"stu.created","name":"Học sinh mới","password":"secret123","role":"student","school_id":"sch_1"}`,
		http.StatusCreated,
	)
	if strings.Contains(stuCreateRes.Body.String(), "anon_code") {
		t.Fatalf("POST /api/admin/users must not expose student anon_code: %s", stuCreateRes.Body.String())
	}

	usersRes := doCaseJSONRequest(t, env.mux, "GET", "/api/admin/users", adminToken, "", http.StatusOK)
	if strings.Contains(usersRes.Body.String(), "anon_code") {
		t.Fatalf("GET /api/admin/users must not expose anon_code: %s", usersRes.Body.String())
	}
	var listedUsers []store.AdminManagedUser
	if err := json.Unmarshal(usersRes.Body.Bytes(), &listedUsers); err != nil {
		t.Fatalf("unmarshal listedUsers: %v", err)
	}
	if len(listedUsers) < 7 {
		t.Fatalf("expected all created users in listing, got %d", len(listedUsers))
	}

	loginRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/auth/login",
		"",
		`{"username":"stu.created","password":"secret123"}`,
		http.StatusOK,
	)
	var stuAuth authResponse
	if err := json.Unmarshal(loginRes.Body.Bytes(), &stuAuth); err != nil {
		t.Fatal(err)
	}
	if stuAuth.User.Role != store.RoleStudent || !strings.HasPrefix(stuAuth.User.AnonCode, "KB-") {
		t.Fatalf("unexpected student login response: %+v", stuAuth.User)
	}

	doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/users",
		scopedAdminToken,
		`{"username":"staff.cross","password":"secret123","role":"school_staff","school_id":"sch_2"}`,
		http.StatusForbidden,
	)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases?school_id=sch_2", scopedAdminToken, "", http.StatusForbidden)

	stu2, _ := seedRouteTestUserAndToken(t, env.store, "usr_stu2", "stu.two", store.RoleStudent, "sch_2", "KB-ANON02")
	escalatedSch1, err := env.store.CreateCase(ctx, stu1, store.CreateCaseInput{
		Category:    store.CategoryCyberbullying,
		Description: "Escalated sch1",
	})
	if err != nil {
		t.Fatal(err)
	}
	unescalatedSch1, err := env.store.CreateCase(ctx, stu1, store.CreateCaseInput{
		Category:    store.CategoryIsolation,
		Description: "Private counselor-only case",
	})
	if err != nil {
		t.Fatal(err)
	}
	escalatedSch2, err := env.store.CreateCase(ctx, stu2, store.CreateCaseInput{
		Category:    store.CategoryPhysicalAssault,
		Description: "Escalated sch2",
	})
	if err != nil {
		t.Fatal(err)
	}

	coun2, coun2Token := seedRouteTestUserAndToken(t, env.store, "usr_coun2", "coun.two", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun2.ID, "sch_2")
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+escalatedSch1.ID, coun1Token, `{"escalated_to_school":true}`, http.StatusOK)
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/counselor/cases/"+escalatedSch2.ID, coun2Token, `{"escalated_to_school":true}`, http.StatusOK)

	allEscalatedRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases", adminToken, "", http.StatusOK)
	var allEscalated []store.Case
	if err := json.Unmarshal(allEscalatedRes.Body.Bytes(), &allEscalated); err != nil {
		t.Fatal(err)
	}
	if len(allEscalated) != 2 {
		t.Fatalf("expected 2 escalated cases for global admin, got %+v", allEscalated)
	}

	sch2OnlyRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases?school_id=sch_2", adminToken, "", http.StatusOK)
	var sch2Only []store.Case
	if err := json.Unmarshal(sch2OnlyRes.Body.Bytes(), &sch2Only); err != nil {
		t.Fatal(err)
	}
	if len(sch2Only) != 1 || sch2Only[0].ID != escalatedSch2.ID {
		t.Fatalf("expected only sch_2 escalated case, got %+v", sch2Only)
	}

	doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases/"+unescalatedSch1.ID, adminToken, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases", adminToken, "", http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/events", adminToken, "", http.StatusForbidden)

	detailRes := doCaseJSONRequest(t, env.mux, "GET", "/api/school/cases/"+escalatedSch1.ID, adminToken, "", http.StatusOK)
	var detail store.CaseDetail
	if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Case.ID != escalatedSch1.ID {
		t.Fatalf("unexpected case detail: %+v", detail.Case)
	}
	doCaseJSONRequest(t, env.mux, "POST", "/api/school/cases/"+escalatedSch1.ID+"/messages", adminToken, `{"body":"Admin should stay read-only"}`, http.StatusForbidden)

	logs, err := env.store.ListAuditLogs(ctx, "case", escalatedSch1.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	foundAdminView := false
	for _, entry := range logs {
		if entry.Action == "view_case" && entry.ActorID == adminUser.ID && entry.ActorRole == store.RoleAdmin {
			foundAdminView = true
		}
	}
	if !foundAdminView {
		t.Fatalf("expected view_case audit entry for admin %s, got %+v", adminUser.ID, logs)
	}

	doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap", adminToken, "", http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/mood-summary", adminToken, "", http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap?school_id=sch_missing", adminToken, "", http.StatusNotFound)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap?school_id=sch_1&days=30", adminToken, "", http.StatusOK)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/mood-summary?school_id=sch_1&days=30", adminToken, "", http.StatusOK)
	doCaseJSONRequest(t, env.mux, "GET", "/api/school/heatmap", scopedAdminToken, "", http.StatusOK)
}

func TestAdminSchoolsInvitesAndUserLifecycleRoutes(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")

	seedRouteTestSchool(t, env.store, "sch_1", "THPT Nguyễn Du")
	seedRouteTestSchool(t, env.store, "sch_2", "THCS Lê Quý Đôn")

	stu1, stu1Token := seedRouteTestUserAndToken(t, env.store, "usr_stu1", "stu.one", store.RoleStudent, "sch_1", "KB-ANON01")
	staff1, staff1Token := seedRouteTestUserAndToken(t, env.store, "usr_staff1", "staff.one", store.RoleSchoolStaff, "sch_1", "")
	coun1, coun1Token := seedRouteTestUserAndToken(t, env.store, "usr_coun1", "coun.one", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun1.ID, "sch_1")
	adminUser, adminToken := seedRouteTestUserAndToken(t, env.store, "usr_admin1", "admin.web", store.RoleAdmin, "", "")
	scopedAdmin, scopedAdminToken := seedRouteTestUserAndToken(t, env.store, "usr_admin2", "admin.sch1", store.RoleAdmin, "sch_1", "")

	for _, tok := range []string{stu1Token, staff1Token, coun1Token} {
		doCaseJSONRequest(t, env.mux, "POST", "/api/admin/schools", tok, `{"name":"X","level":"thpt"}`, http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "PATCH", "/api/admin/schools/sch_1", tok, `{"name":"Y"}`, http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "GET", "/api/admin/invites", tok, "", http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "POST", "/api/admin/schools/sch_1/invites", tok, `{}`, http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "PATCH", "/api/admin/users/"+staff1.ID+"/status", tok, `{"status":"disabled"}`, http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "POST", "/api/admin/users/"+staff1.ID+"/reset-password", tok, `{"password":"newpass123"}`, http.StatusForbidden)
		doCaseJSONRequest(t, env.mux, "PUT", "/api/admin/users/"+coun1.ID+"/schools", tok, `{"school_ids":["sch_1"]}`, http.StatusForbidden)
	}

	createSchoolRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/schools",
		adminToken,
		`{"name":"THPT Chu Văn An","level":"thpt","sla_orange_mins":180,"sla_yellow_mins":720,"invite_code":"CVA2026","max_uses":50,"expires_days":60}`,
		http.StatusCreated,
	)
	var createdSchool store.CreateSchoolResult
	if err := json.Unmarshal(createSchoolRes.Body.Bytes(), &createdSchool); err != nil {
		t.Fatalf("unmarshal createSchoolRes: %v", err)
	}
	if createdSchool.School.Name != "THPT Chu Văn An" || createdSchool.School.SLAOrangeMins != 180 || createdSchool.InviteCode.Code != "CVA2026" {
		t.Fatalf("unexpected createdSchool: %+v", createdSchool)
	}

	doCaseJSONRequest(t, env.mux, "POST", "/api/admin/schools", adminToken, `{"name":"Dup","level":"thcs","invite_code":"cva2026"}`, http.StatusConflict)
	doCaseJSONRequest(t, env.mux, "POST", "/api/admin/schools", adminToken, `{"name":"Bad","level":"uni"}`, http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "POST", "/api/admin/schools", scopedAdminToken, `{"name":"No","level":"thpt"}`, http.StatusForbidden)

	updateSchoolRes := doCaseJSONRequest(
		t,
		env.mux,
		"PATCH",
		"/api/admin/schools/"+createdSchool.School.ID,
		adminToken,
		`{"name":"THPT Chu Văn An - HN","sla_orange_mins":150}`,
		http.StatusOK,
	)
	var updatedSchool store.School
	if err := json.Unmarshal(updateSchoolRes.Body.Bytes(), &updatedSchool); err != nil {
		t.Fatal(err)
	}
	if updatedSchool.Name != "THPT Chu Văn An - HN" || updatedSchool.SLAOrangeMins != 150 || updatedSchool.SLAYellowMins != 720 {
		t.Fatalf("unexpected updatedSchool: %+v", updatedSchool)
	}
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/admin/schools/sch_1", scopedAdminToken, `{"name":"Blocked"}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/admin/schools/"+createdSchool.School.ID, adminToken, `{}`, http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "PATCH", "/api/admin/schools/sch_missing", adminToken, `{"name":"Missing"}`, http.StatusNotFound)

	inviteRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/schools/sch_1/invites",
		scopedAdminToken,
		`{"code":"SCH1-NEW","max_uses":20,"expires_days":30}`,
		http.StatusCreated,
	)
	var createdInvite store.InviteCode
	if err := json.Unmarshal(inviteRes.Body.Bytes(), &createdInvite); err != nil {
		t.Fatal(err)
	}
	if createdInvite.Code != "SCH1-NEW" || createdInvite.SchoolID != "sch_1" || createdInvite.MaxUses != 20 {
		t.Fatalf("unexpected createdInvite: %+v", createdInvite)
	}
	doCaseJSONRequest(t, env.mux, "POST", "/api/admin/schools/sch_2/invites", scopedAdminToken, `{"code":"SCH2-NO"}`, http.StatusForbidden)

	scopedInvRes := doCaseJSONRequest(t, env.mux, "GET", "/api/admin/invites", scopedAdminToken, "", http.StatusOK)
	var scopedInvites []store.InviteCode
	if err := json.Unmarshal(scopedInvRes.Body.Bytes(), &scopedInvites); err != nil {
		t.Fatal(err)
	}
	if len(scopedInvites) != 1 || scopedInvites[0].Code != "SCH1-NEW" {
		t.Fatalf("unexpected scopedInvites: %+v", scopedInvites)
	}
	doCaseJSONRequest(t, env.mux, "GET", "/api/admin/invites?school_id=sch_2", scopedAdminToken, "", http.StatusForbidden)

	allInvRes := doCaseJSONRequest(t, env.mux, "GET", "/api/admin/invites", adminToken, "", http.StatusOK)
	var allInvites []store.InviteCode
	if err := json.Unmarshal(allInvRes.Body.Bytes(), &allInvites); err != nil {
		t.Fatal(err)
	}
	if len(allInvites) != 2 {
		t.Fatalf("expected 2 total invites, got %+v", allInvites)
	}

	disableRes := doCaseJSONRequest(
		t,
		env.mux,
		"PATCH",
		"/api/admin/users/"+stu1.ID+"/status",
		scopedAdminToken,
		`{"status":"disabled"}`,
		http.StatusOK,
	)
	if strings.Contains(disableRes.Body.String(), "anon_code") {
		t.Fatalf("PATCH status leaked anon_code: %s", disableRes.Body.String())
	}
	doCaseJSONRequest(t, env.mux, "GET", "/api/me", stu1Token, "", http.StatusUnauthorized)

	doCaseJSONRequest(
		t,
		env.mux,
		"PATCH",
		"/api/admin/users/"+stu1.ID+"/status",
		scopedAdminToken,
		`{"status":"active"}`,
		http.StatusOK,
	)

	doCaseJSONRequest(t, env.mux, "PATCH", "/api/admin/users/"+scopedAdmin.ID+"/status", adminToken, `{"status":"disabled"}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "POST", "/api/admin/users/"+adminUser.ID+"/reset-password", adminToken, `{"password":"newpass123"}`, http.StatusForbidden)

	resetRes := doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/admin/users/"+staff1.ID+"/reset-password",
		adminToken,
		`{"password":"rotatedpass123"}`,
		http.StatusOK,
	)
	if strings.Contains(resetRes.Body.String(), "anon_code") {
		t.Fatalf("POST reset-password leaked anon_code: %s", resetRes.Body.String())
	}
	doCaseJSONRequest(t, env.mux, "GET", "/api/me", staff1Token, "", http.StatusUnauthorized)
	doCaseJSONRequest(
		t,
		env.mux,
		"POST",
		"/api/auth/login",
		"",
		`{"username":"staff.one","password":"rotatedpass123"}`,
		http.StatusOK,
	)

	assignRes := doCaseJSONRequest(
		t,
		env.mux,
		"PUT",
		"/api/admin/users/"+coun1.ID+"/schools",
		adminToken,
		`{"school_ids":["sch_2","`+createdSchool.School.ID+`"]}`,
		http.StatusOK,
	)
	var updatedCoun store.AdminManagedUser
	if err := json.Unmarshal(assignRes.Body.Bytes(), &updatedCoun); err != nil {
		t.Fatal(err)
	}
	if len(updatedCoun.SchoolIDs) != 2 {
		t.Fatalf("expected 2 reassigned schools, got %+v", updatedCoun)
	}
	doCaseJSONRequest(t, env.mux, "PUT", "/api/admin/users/"+coun1.ID+"/schools", scopedAdminToken, `{"school_ids":["sch_1"]}`, http.StatusForbidden)
	doCaseJSONRequest(t, env.mux, "PUT", "/api/admin/users/"+staff1.ID+"/schools", adminToken, `{"school_ids":["sch_1"]}`, http.StatusBadRequest)
	doCaseJSONRequest(t, env.mux, "PUT", "/api/admin/users/"+coun1.ID+"/schools", adminToken, `{"school_ids":["sch_missing"]}`, http.StatusNotFound)
}
