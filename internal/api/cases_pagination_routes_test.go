package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"keben/internal/store"
)

func decodeCaseList(t *testing.T, body []byte) []store.Case {
	t.Helper()
	var out []store.Case
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode case list: %v: %s", err, body)
	}
	return out
}

func TestCounselorCasesAfterIDRoute(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	ctx := context.Background()

	seedRouteTestSchool(t, env.store, "sch_ka", "THPT KA")
	seedRouteTestSchool(t, env.store, "sch_kb", "THPT KB")
	seedRouteTestSchool(t, env.store, "sch_kc", "THPT KC")
	coun, counToken := seedRouteTestUserAndToken(t, env.store, "cns_kr", "cnskr", store.RoleCounselor, "", "")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_ka")
	seedRouteCounselorSchool(t, env.store, coun.ID, "sch_kb")

	var foreignID string
	for i, sid := range []string{"sch_ka", "sch_kb", "sch_kc"} {
		stu, _ := seedRouteTestUserAndToken(t, env.store, fmt.Sprintf("stu_kr%d", i), fmt.Sprintf("stukr%d", i), store.RoleStudent, sid, fmt.Sprintf("KB-KR%d00000", i))
		for _, in := range []store.CreateCaseInput{
			{Category: store.CategoryOther},
			{Category: store.CategoryCyberbullying, Repeated: true},
			{Category: store.CategorySelfHarm},
		} {
			c, err := env.store.CreateCase(ctx, stu, in)
			if err != nil {
				t.Fatalf("seed case: %v", err)
			}
			if sid == "sch_kc" {
				foreignID = c.ID
			}
		}
	}

	all := decodeCaseList(t, doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases?limit=100", counToken, "", http.StatusOK).Body.Bytes())
	if len(all) != 6 {
		t.Fatalf("full list len = %d, want 6", len(all))
	}

	var walked []string
	after := ""
	for page := 0; page < 20; page++ {
		path := "/api/counselor/cases?limit=2"
		if after != "" {
			path += "&after_id=" + url.QueryEscape(after)
		}
		batch := decodeCaseList(t, doCaseJSONRequest(t, env.mux, "GET", path, counToken, "", http.StatusOK).Body.Bytes())
		if len(batch) == 0 {
			break
		}
		for _, c := range batch {
			walked = append(walked, c.ID)
		}
		after = batch[len(batch)-1].ID
	}
	want := make([]string, len(all))
	for i, c := range all {
		want[i] = c.ID
	}
	if strings.Join(walked, ",") != strings.Join(want, ",") {
		t.Fatalf("after_id walk mismatch\n got=%v\nwant=%v", walked, want)
	}

	second := decodeCaseList(t, doCaseJSONRequest(t, env.mux, "GET", "/api/counselor/cases?limit=2&after_id="+url.QueryEscape(all[1].ID), counToken, "", http.StatusOK).Body.Bytes())
	if len(second) != 2 || second[0].ID != all[2].ID {
		t.Fatalf("cached after_id page wrong: %v", second)
	}

	bad := []string{
		"/api/counselor/cases?after_id=" + url.QueryEscape(all[0].ID) + "&offset=1",
		"/api/counselor/cases?after_id=" + strings.Repeat("x", maxCaseCursorIDLen+1),
		"/api/counselor/cases?after_id=" + url.QueryEscape(foreignID),
		"/api/counselor/cases?after_id=case_missing",
	}
	for _, p := range bad {
		doCaseJSONRequest(t, env.mux, "GET", p, counToken, "", http.StatusBadRequest)
	}
}
