package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func seedKeysetCases(t *testing.T) (*Store, User, string) {
	t.Helper()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	schools := []string{"sch_ks1", "sch_ks2", "sch_ks3"}
	for i, sid := range schools {
		seedCaseTestSchool(t, st, sid, fmt.Sprintf("THPT KS%d", i+1), 180, 1440)
	}
	counselor := seedCaseTestUser(t, st, "cns_ks", "cnsks", RoleCounselor, "", "")
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, []string{"sch_ks1", "sch_ks2"}); err != nil {
		t.Fatal(err)
	}

	inputs := []CreateCaseInput{
		{Category: CategoryOther},
		{Category: CategoryCyberbullying, Repeated: true},
		{Category: CategorySelfHarm},
	}
	var foreignCaseID string
	for si, sid := range schools {
		students := 3
		if sid == "sch_ks3" {
			students = 1
		}
		for u := 0; u < students; u++ {
			stu := seedCaseTestUser(t, st,
				fmt.Sprintf("stu_ks%d_%d", si, u),
				fmt.Sprintf("stuks%d%d", si, u),
				RoleStudent, sid,
				fmt.Sprintf("KB-KS%d%d0000", si, u))
			for _, in := range inputs {
				c, err := st.CreateCase(ctx, stu, in)
				if err != nil {
					t.Fatalf("seed case %s/%d: %v", sid, u, err)
				}
				if sid == "sch_ks3" {
					foreignCaseID = c.ID
				}
			}
		}
	}
	return st, counselor, foreignCaseID
}

func caseIDs(cs []Case) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}

func TestListCounselorCasesKeysetMatchesFullList(t *testing.T) {
	t.Parallel()
	st, counselor, _ := seedKeysetCases(t)
	ctx := context.Background()

	all, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{Limit: 100})
	if err != nil || len(all) == 0 {
		t.Fatalf("full list: len=%d err=%v", len(all), err)
	}

	filters := []CounselorCaseFilter{
		{},
		{SchoolID: "sch_ks1"},
		{Lane: all[0].Lane},
		{Status: all[0].Status},
		{Lane: all[len(all)-1].Lane, Status: all[len(all)-1].Status},
		{SchoolID: "sch_ks2", Lane: all[0].Lane, Status: all[0].Status},
	}
	for _, base := range filters {
		name := fmt.Sprintf("school=%q lane=%q status=%q", base.SchoolID, base.Lane, base.Status)
		t.Run(name, func(t *testing.T) {
			full := base
			full.Limit = 100
			want, err := st.ListCounselorCases(ctx, counselor, full)
			if err != nil {
				t.Fatal(err)
			}

			var got []Case
			after := ""
			for page := 0; page < 100; page++ {
				f := base
				f.Limit = 2
				f.AfterID = after
				batch, err := st.ListCounselorCases(ctx, counselor, f)
				if err != nil {
					t.Fatalf("page %d after=%q: %v", page, after, err)
				}
				if len(batch) == 0 {
					break
				}
				got = append(got, batch...)
				after = batch[len(batch)-1].ID
			}

			g, w := caseIDs(got), caseIDs(want)
			if fmt.Sprint(g) != fmt.Sprint(w) {
				t.Fatalf("keyset walk mismatch\n got=%v\nwant=%v", g, w)
			}
		})
	}
}

func TestListCounselorCasesKeysetRejectsBadCursor(t *testing.T) {
	t.Parallel()
	st, counselor, foreignCaseID := seedKeysetCases(t)
	ctx := context.Background()

	first, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{Limit: 1})
	if err != nil || len(first) != 1 {
		t.Fatalf("first page: len=%d err=%v", len(first), err)
	}

	cases := []struct {
		name   string
		filter CounselorCaseFilter
	}{
		{"unassigned school anchor", CounselorCaseFilter{AfterID: foreignCaseID}},
		{"unknown anchor", CounselorCaseFilter{AfterID: "case_does_not_exist"}},
		{"anchor with offset", CounselorCaseFilter{AfterID: first[0].ID, Offset: 1}},
		{"oversized anchor", CounselorCaseFilter{AfterID: string(make([]byte, maxCaseCursorIDLen+1))}},
		{"anchor outside school filter", CounselorCaseFilter{SchoolID: otherAssignedSchool(first[0]), AfterID: first[0].ID}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.filter.Limit = 10
			if _, err := st.ListCounselorCases(ctx, counselor, tc.filter); !errors.Is(err, ErrValidation) {
				t.Fatalf("err = %v, want ErrValidation", err)
			}
		})
	}
}

func otherAssignedSchool(c Case) string {
	if c.SchoolID == "sch_ks1" {
		return "sch_ks2"
	}
	return "sch_ks1"
}

func TestCaseKeysetQueryPlans(t *testing.T) {
	t.Parallel()
	st, _, _ := seedKeysetCases(t)
	fullAnchor := []any{0, 1, 0, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", int64(1)}
	statusAnchor := []any{1, 0, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", int64(1)}
	laneAnchor := []any{0, 0, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", int64(1)}
	laneStatusAnchor := []any{0, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", int64(1)}
	queries := []struct {
		name          string
		query         string
		args          []any
		wantIndexOnly bool
		minSeekCols   int
	}{
		{"single", caseKeysetSingleQuery, append(append([]any{"sch_ks1"}, fullAnchor...), 10), true, 6},
		{"status", caseKeysetSingleStatusQuery, append(append([]any{"sch_ks1", "new"}, statusAnchor...), 10), true, 6},
		{"lane", caseKeysetSingleLaneQuery, append(append([]any{"sch_ks1", 1}, laneAnchor...), 10), true, 6},
		{"lane+status", caseKeysetSingleLaneStatusQuery, append(append([]any{"sch_ks1", "new", 1}, laneStatusAnchor...), 10), true, 6},
		{"hydrated_single", counselorCasesSingleKeysetQuery, append(append([]any{"sch_ks1"}, fullAnchor...), 10), false, 6},
		{"hydrated_status", counselorCasesSingleStatusKeysetQuery, append(append([]any{"sch_ks1", "new"}, statusAnchor...), 10), false, 6},
		{"hydrated_lane", counselorCasesSingleLaneKeysetQuery, append(append([]any{"sch_ks1", 1}, laneAnchor...), 10), false, 6},
		{"hydrated_lane+status", counselorCasesSingleLaneStatusKeysetQuery, append(append([]any{"sch_ks1", "new", 1}, laneStatusAnchor...), 10), false, 6},
	}
	for _, q := range queries {
		plan := explainPlan(t, st.readerDB(), q.query, q.args...)
		t.Logf("%s: %s", q.name, plan)
		if strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("%s: keyset query must not sort with TEMP B-TREE, got plan: %s", q.name, plan)
		}
		if !strings.Contains(plan, ">") {
			t.Fatalf("%s: keyset query must compile index range seek, got plan: %s", q.name, plan)
		}
		rows, err := st.readerDB().QueryContext(context.Background(), "EXPLAIN "+q.query, q.args...)
		if err != nil {
			t.Fatalf("%s EXPLAIN: %v", q.name, err)
		}
		maxSeekCols := 0
		readsTableCursor0 := false
		for rows.Next() {
			var addr, p1, p2, p3 int
			var opcode string
			var p4, p5, comment sql.NullString
			if scanErr := rows.Scan(&addr, &opcode, &p1, &p2, &p3, &p4, &p5, &comment); scanErr != nil {
				_ = rows.Close()
				t.Fatal(scanErr)
			}
			if opcode == "SeekGE" || opcode == "SeekGT" {
				if n, parseErr := strconv.Atoi(p4.String); parseErr == nil && n > maxSeekCols {
					maxSeekCols = n
				}
			}
			if opcode == "Column" && p1 == 0 {
				readsTableCursor0 = true
			}
		}
		_ = rows.Close()
		if maxSeekCols < q.minSeekCols {
			t.Fatalf("%s: expected SeekGE/SeekGT width >= %d, got %d (plan=%s)", q.name, q.minSeekCols, maxSeekCols, plan)
		}
		if q.wantIndexOnly && readsTableCursor0 {
			t.Fatalf("%s: expected zero table cursor 0 Column reads (index-only execution)", q.name)
		}
	}

	assertIndexOnlyRowID := func(t *testing.T, name, query string, args []any, wantIndex string, forbidTempBTree bool) {
		t.Helper()
		plan := explainPlan(t, st.readerDB(), query, args...)
		t.Logf("%s: %s", name, plan)
		if forbidTempBTree && strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("%s: query must not use TEMP B-TREE, got: %s", name, plan)
		}
		if !strings.Contains(plan, "INDEX "+wantIndex) {
			t.Fatalf("%s: expected INDEX %s, got: %s", name, wantIndex, plan)
		}
		rows, err := st.readerDB().QueryContext(context.Background(), "EXPLAIN "+query, args...)
		if err != nil {
			t.Fatalf("%s EXPLAIN: %v", name, err)
		}
		readsTableCursor0 := false
		for rows.Next() {
			var addr, p1, p2, p3 int
			var opcode string
			var p4, p5, comment sql.NullString
			if scanErr := rows.Scan(&addr, &opcode, &p1, &p2, &p3, &p4, &p5, &comment); scanErr != nil {
				_ = rows.Close()
				t.Fatal(scanErr)
			}
			if opcode == "Column" && p1 == 0 {
				readsTableCursor0 = true
			}
		}
		_ = rows.Close()
		if readsTableCursor0 {
			t.Fatalf("%s: expected zero table cursor 0 Column reads (index-only execution)", name)
		}
	}

	singleOffsetQueries := []struct {
		name      string
		query     string
		args      []any
		wantIndex string
	}{
		{"single_offset", counselorCaseRowIDsSingleOffsetQuery, []any{"sch_ks1", 10, 5}, "idx_cases_school_active_triage"},
		{"single_status_offset", counselorCaseRowIDsSingleStatusOffsetQuery, []any{"sch_ks1", "new", 10, 5}, "idx_cases_school_status_triage"},
		{"single_lane_offset", counselorCaseRowIDsSingleLaneOffsetQuery, []any{"sch_ks1", 1, 10, 5}, "idx_cases_school_lane_active_triage"},
		{"single_lane_status_offset", counselorCaseRowIDsSingleLaneStatusOffsetQuery, []any{"sch_ks1", "new", 1, 10, 5}, "idx_cases_school_status_triage"},
	}
	for _, q := range singleOffsetQueries {
		assertIndexOnlyRowID(t, q.name, q.query, q.args, q.wantIndex, true)
	}

	hydratedOffsetQueries := []struct {
		name      string
		query     string
		args      []any
		wantIndex string
	}{
		{"hydrated_single_offset", counselorCasesSingleOffsetQuery, []any{"sch_ks1", 10, 5}, "idx_cases_school_active_triage"},
		{"hydrated_single_status_offset", counselorCasesSingleStatusOffsetQuery, []any{"sch_ks1", "new", 10, 5}, "idx_cases_school_status_triage"},
		{"hydrated_single_lane_offset", counselorCasesSingleLaneOffsetQuery, []any{"sch_ks1", 1, 10, 5}, "idx_cases_school_lane_active_triage"},
		{"hydrated_single_lane_status_offset", counselorCasesSingleLaneStatusOffsetQuery, []any{"sch_ks1", "new", 1, 10, 5}, "idx_cases_school_status_triage"},
	}
	for _, q := range hydratedOffsetQueries {
		plan := explainPlan(t, st.readerDB(), q.query, q.args...)
		if !strings.Contains(plan, "MATERIALIZE page") || !strings.Contains(plan, q.wantIndex) {
			t.Fatalf("%s: expected MATERIALIZE page using %s, got: %s", q.name, q.wantIndex, plan)
		}
		if strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("%s: must not use TEMP B-TREE, got: %s", q.name, plan)
		}
	}

	streamingKeyQueries := []struct {
		name      string
		query     string
		args      []any
		wantIndex string
	}{
		{"stream_initial", caseKeysSelectColumns + ` WHERE school_id = ?` + caseTriageOrder + ` LIMIT ?`, []any{"sch_ks1", 32}, "idx_cases_school_active_triage"},
		{"stream_status_initial", caseKeysStatusSelectColumns + ` WHERE school_id = ? AND status = ?` + caseStatusFilteredTriageOrder + ` LIMIT ?`, []any{"sch_ks1", "new", 32}, "idx_cases_school_status_triage"},
		{"stream_lane_initial", caseKeysSelectColumns + ` WHERE school_id = ? AND lane_rank = ?` + caseLaneFilteredTriageOrder + ` LIMIT ?`, []any{"sch_ks1", 1, 32}, "idx_cases_school_lane_active_triage"},
		{"stream_lane_status_initial", caseKeysStatusSelectColumns + ` WHERE school_id = ? AND status = ? AND lane_rank = ?` + caseLaneStatusFilteredTriageOrder + ` LIMIT ?`, []any{"sch_ks1", "new", 1, 32}, "idx_cases_school_status_triage"},
		{"stream_keyset", caseKeysetSingleQuery, append(append([]any{"sch_ks1"}, fullAnchor...), 32), "idx_cases_school_active_triage"},
		{"stream_status_keyset", caseKeysetSingleStatusQuery, append(append([]any{"sch_ks1", "new"}, statusAnchor...), 32), "idx_cases_school_status_triage"},
		{"stream_lane_keyset", caseKeysetSingleLaneQuery, append(append([]any{"sch_ks1", 1}, laneAnchor...), 32), "idx_cases_school_lane_active_triage"},
		{"stream_lane_status_keyset", caseKeysetSingleLaneStatusQuery, append(append([]any{"sch_ks1", "new", 1}, laneStatusAnchor...), 32), "idx_cases_school_status_triage"},
	}
	for _, q := range streamingKeyQueries {
		assertIndexOnlyRowID(t, q.name, q.query, q.args, q.wantIndex, true)
	}

	hydratePlan := explainPlan(t, st.readerDB(), `SELECT j.key, `+counselorCaseSelectColumns[len("SELECT"):]+`
		 FROM json_each(?) j
		 CROSS JOIN cases c ON c.rowid = j.value
		 LEFT JOIN users u ON u.id = c.assigned_to`, `[1,2]`)
	if strings.Contains(hydratePlan, "TEMP B-TREE") {
		t.Fatalf("counselorCasesByRowIDJSON must not sort with TEMP B-TREE, got: %s", hydratePlan)
	}
}

func TestResolveCaseKeysetSeekModeLaneFilterShortCircuits(t *testing.T) {
	t.Parallel()
	openRedAnchor := caseKeysetAnchor{
		schoolID:   "sch_ks1",
		rowid:      10,
		closedRank: 0,
		laneRank:   lanePriorityRank(LaneRed),
		noSLARank:  0,
		slaDueAt:   "2026-01-01T00:00:00.000000Z",
		createdAt:  "2026-01-01T00:00:00.000000Z",
	}
	closedRedAnchor := openRedAnchor
	closedRedAnchor.closedRank = 1

	openOrangeAnchor := openRedAnchor
	openOrangeAnchor.laneRank = lanePriorityRank(LaneOrange)
	closedOrangeAnchor := openOrangeAnchor
	closedOrangeAnchor.closedRank = 1

	mode, effAnchor := resolveCaseKeysetSeekMode(LaneOrange, "", openRedAnchor)
	if mode != caseKeysetSeekFromStart || effAnchor != (caseKeysetAnchor{}) {
		t.Fatalf("open red anchor + orange lane: got mode=%d anchor=%+v, want caseKeysetSeekFromStart", mode, effAnchor)
	}

	mode, effAnchor = resolveCaseKeysetSeekMode(LaneOrange, "", closedRedAnchor)
	if mode != caseKeysetSeekAfter || effAnchor.closedRank != 1 || effAnchor.laneRank != lanePriorityRank(LaneOrange) || effAnchor.noSLARank != -1 || effAnchor.rowid != -1 {
		t.Fatalf("closed red anchor + orange lane: got mode=%d anchor=%+v", mode, effAnchor)
	}

	mode, effAnchor = resolveCaseKeysetSeekMode(LaneRed, "", closedOrangeAnchor)
	if mode != caseKeysetSeekEmpty || effAnchor != (caseKeysetAnchor{}) {
		t.Fatalf("closed orange anchor + red lane: got mode=%d anchor=%+v, want caseKeysetSeekEmpty", mode, effAnchor)
	}

	mode, effAnchor = resolveCaseKeysetSeekMode(LaneRed, "", openOrangeAnchor)
	if mode != caseKeysetSeekAfter || effAnchor.closedRank != 0 || effAnchor.laneRank != lanePriorityRank(LaneRed) || effAnchor.noSLARank != 2 {
		t.Fatalf("open orange anchor + red lane: got mode=%d anchor=%+v", mode, effAnchor)
	}

	mode, effAnchor = resolveCaseKeysetSeekMode(LaneOrange, "", openOrangeAnchor)
	if mode != caseKeysetSeekAfter || effAnchor != openOrangeAnchor {
		t.Fatalf("same lane anchor: got mode=%d anchor=%+v, want unchanged anchor", mode, effAnchor)
	}

	st, counselor, _ := seedKeysetCases(t)
	ctx := context.Background()

	initialCases, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	closedStatus := CaseStatusClosed
	resolutionNote := "Resolved for keyset lane short-circuit verification"
	closedBySchoolLane := make(map[string]bool)
	for _, item := range initialCases {
		key := item.SchoolID + "|" + item.Lane
		if closedBySchoolLane[key] {
			continue
		}
		closedBySchoolLane[key] = true
		if _, err := st.UpdateCounselorCase(ctx, counselor, item.ID, CounselorCasePatch{
			Status:         &closedStatus,
			ResolutionNote: &resolutionNote,
		}); err != nil {
			t.Fatalf("close %s: %v", item.ID, err)
		}
	}

	for _, schoolFilter := range []string{"sch_ks1", ""} {
		allCases, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{SchoolID: schoolFilter, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for anchorIdx, anchorCase := range allCases {
			for _, laneFilter := range []string{LaneRed, LaneOrange, LaneYellow} {
				var wantIDs []string
				for _, candidate := range allCases[anchorIdx+1:] {
					if candidate.Lane == laneFilter {
						wantIDs = append(wantIDs, candidate.ID)
					}
				}
				gotCases, err := st.ListCounselorCases(ctx, counselor, CounselorCaseFilter{
					SchoolID: schoolFilter,
					Lane:     laneFilter,
					AfterID:  anchorCase.ID,
					Limit:    100,
				})
				if err != nil {
					t.Fatalf("school=%q lane=%q after=%q: %v", schoolFilter, laneFilter, anchorCase.ID, err)
				}
				gotIDs := caseIDs(gotCases)
				if fmt.Sprint(gotIDs) != fmt.Sprint(wantIDs) {
					t.Fatalf("school=%q lane=%q after=%q (lane=%q status=%q): got=%v want=%v",
						schoolFilter, laneFilter, anchorCase.ID, anchorCase.Lane, anchorCase.Status, gotIDs, wantIDs)
				}
			}
		}
	}
}

func TestListCounselorCasesLargeMultiSchoolParity(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	const schoolCount = 40
	schoolIDs := make([]string, schoolCount)
	for i := range schoolCount {
		sid := fmt.Sprintf("sch_lg_%02d", i)
		schoolIDs[i] = sid
		seedCaseTestSchool(t, st, sid, fmt.Sprintf("THPT LG%02d", i), 180, 1440)
	}
	counselor := seedCaseTestUser(t, st, "cns_lg", "cnslg", RoleCounselor, "", "")
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, schoolIDs); err != nil {
		t.Fatal(err)
	}

	inputs := []CreateCaseInput{
		{Category: CategorySelfHarm},
		{Category: CategoryCyberbullying, Repeated: true},
		{Category: CategoryOther},
	}
	for i, sid := range schoolIDs {
		stu := seedCaseTestUser(t, st, fmt.Sprintf("stu_lg_%02d", i), fmt.Sprintf("stulg%02d", i), RoleStudent, sid, fmt.Sprintf("KB-LG%04d", i))
		for k := range 2 {
			in := inputs[(i+k)%len(inputs)]
			in.Description = fmt.Sprintf("case %d %d", i, k)
			created, cErr := st.CreateCase(ctx, stu, in)
			if cErr != nil {
				t.Fatalf("create case %d/%d: %v", i, k, cErr)
			}
			if (i+k)%5 == 0 {
				closedStatus := CaseStatusClosed
				note := "closed for large multi-school parity"
				if _, uErr := st.UpdateCounselorCase(ctx, counselor, created.ID, CounselorCasePatch{
					Status:         &closedStatus,
					ResolutionNote: &note,
				}); uErr != nil {
					t.Fatalf("close case %s: %v", created.ID, uErr)
				}
			}
		}
	}

	filters := []CounselorCaseFilter{
		{},
		{Lane: LaneRed},
		{Status: CaseStatusNew},
		{Lane: LaneOrange, Status: CaseStatusClosed},
	}
	for _, base := range filters {
		fullFilter := base
		fullFilter.Limit = 100
		wantAll, err := st.ListCounselorCases(ctx, counselor, fullFilter)
		if err != nil {
			t.Fatalf("full filter %+v: %v", base, err)
		}
		wantIDs := caseIDs(wantAll)

		for _, off := range []int{0, 5, 19} {
			offFilter := base
			offFilter.Limit = 7
			offFilter.Offset = off
			gotPage, err := st.ListCounselorCases(ctx, counselor, offFilter)
			if err != nil {
				t.Fatalf("offset=%d filter %+v: %v", off, base, err)
			}
			var wantSlice []string
			if off < len(wantIDs) {
				end := min(off+7, len(wantIDs))
				wantSlice = wantIDs[off:end]
			}
			if fmt.Sprint(caseIDs(gotPage)) != fmt.Sprint(wantSlice) {
				t.Fatalf("offset=%d filter %+v: got=%v want=%v", off, base, caseIDs(gotPage), wantSlice)
			}
		}

		var keysetIDs []string
		afterID := ""
		for {
			pageFilter := base
			pageFilter.Limit = 7
			pageFilter.AfterID = afterID
			page, err := st.ListCounselorCases(ctx, counselor, pageFilter)
			if err != nil {
				t.Fatalf("keyset after=%q filter %+v: %v", afterID, base, err)
			}
			if len(page) == 0 {
				break
			}
			for _, item := range page {
				keysetIDs = append(keysetIDs, item.ID)
			}
			afterID = page[len(page)-1].ID
			if len(keysetIDs) > len(wantIDs) {
				t.Fatalf("keyset pagination looped for filter %+v", base)
			}
		}
		if fmt.Sprint(keysetIDs) != fmt.Sprint(wantIDs) {
			t.Fatalf("keyset filter %+v: got=%v want=%v", base, keysetIDs, wantIDs)
		}
	}
}
