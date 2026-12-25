package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func seedDiskBenchStore(b *testing.B) (*Store, User, User, User, string, string) {
	b.Helper()
	st, err := New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)
	token := "bench-auth-token-0123456789abcdef0123456789abcdef0123456789abcdef"
	longDesc := strings.Repeat("Học sinh chia sẻ sự việc chi tiết cần được theo dõi cẩn thận. ", 12)

	var firstCaseID string
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, sla_orange_mins, sla_yellow_mins, created_at) VALUES ('sch_db', 'THPT DB Bench', 'thpt', 240, 1440, ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, status, created_at) VALUES ('staff_db', 'staff_db', 'Staff DB', 'h', 'school_staff', 'sch_db', 'active', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, status, created_at) VALUES ('cns_db', 'cns_db', 'Counselor DB', 'h', 'counselor', 'active', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO counselor_schools (user_id, school_id, created_at) VALUES ('cns_db', 'sch_db', ?)`, nowStr); err != nil {
			return err
		}

		for i := range 50 {
			uid := fmt.Sprintf("stu_db_%02d", i)
			anon := fmt.Sprintf("KB-DB%06d", i)
			if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, prefs_json, status, created_at) VALUES (?, ?, ?, 'h', 'student', 'sch_db', ?, '{"ai_nickname":"Mây"}', 'active', ?)`, uid, uid, uid, anon, nowStr); err != nil {
				return err
			}
			for j := range 20 {
				cid := fmt.Sprintf("cas_db_%02d_%02d", i, j)
				if firstCaseID == "" {
					firstCaseID = cid
				}
				status := CaseStatusClosed
				resNote := "Đã xử lý ổn thỏa"
				if j < 4 {
					status = CaseStatusNew
					resNote = ""
				}
				lane := LaneYellow
				if j == 0 {
					lane = LaneOrange
				}
				created := FormatTime(now.Add(-time.Duration(i*20+j) * time.Minute))
				slaDue := FormatTime(now.Add(time.Duration(j+1) * time.Hour))
				if _, err := tx.ExecContext(
					ctx,
					`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, description, incident_location, occurred_at, sla_due_at, resolution_note, flagged_unreliable, created_at, updated_at)
					 VALUES (?, ?, 'sch_db', ?, ?, 'cyberbullying', ?, ?, ?, 'Cổng trường', ?, ?, ?, 0, ?, ?)`,
					cid, fmt.Sprintf("KB-D%02d%03d", i, j), uid, anon, lane, status, longDesc, created, slaDue, resNote, created, created,
				); err != nil {
					return err
				}
			}
			for d := range 10 {
				chkTime := FormatTime(now.Add(-time.Duration(d) * 24 * time.Hour))
				if _, err := tx.ExecContext(
					ctx,
					`INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
					 VALUES (?, ?, 'sch_db', ?, 'ở trường', '', ?)`,
					fmt.Sprintf("chk_db_%02d_%02d", i, d), uid, (i+d)%5+1, chkTime,
				); err != nil {
					return err
				}
			}
		}

		for m := range 10 {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO case_messages (id, case_id, sender_id, sender_role, body, created_at)
				 VALUES (?, ?, 'stu_db_00', 'student', 'Tin nhắn trao đổi mẫu trong vụ việc', ?)`,
				fmt.Sprintf("msg_db_%02d", m), firstCaseID, FormatTime(now.Add(time.Duration(m)*time.Minute)),
			); err != nil {
				return err
			}
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
			 VALUES (?, 'stu_db_00', ?, NULL, ?)`,
			HashToken(token), FormatTime(now.Add(24*time.Hour)), nowStr,
		); err != nil {
			return err
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	student := User{ID: "stu_db_00", Username: "stu_db_00", Role: RoleStudent, SchoolID: "sch_db", AnonCode: "KB-DB000000", Status: UserStatusActive}
	counselor := User{ID: "cns_db", Username: "cns_db", Role: RoleCounselor, Status: UserStatusActive}
	staff := User{ID: "staff_db", Username: "staff_db", Role: RoleSchoolStaff, SchoolID: "sch_db", Status: UserStatusActive}
	return st, student, counselor, staff, token, firstCaseID
}

func BenchmarkDBAuthenticateToken(b *testing.B) {
	st, _, _, _, token, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		if _, err := st.AuthenticateToken(ctx, token); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDBAuthenticateTokenParallel(b *testing.B) {
	st, _, _, _, token, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := st.AuthenticateToken(ctx, token); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkDBListCounselorCasesStatusFiltered(b *testing.B) {
	st, _, counselor, _, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	filter := CounselorCaseFilter{SchoolID: "sch_db", Status: CaseStatusNew, Limit: 50}
	b.ResetTimer()
	for b.Loop() {
		cases, err := st.ListCounselorCases(ctx, counselor, filter)
		if err != nil || len(cases) != 50 {
			b.Fatalf("unexpected cases: len=%d err=%v", len(cases), err)
		}
	}
}

func BenchmarkDBListCounselorCasesStatusFilteredView(b *testing.B) {
	st, _, counselor, _, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	filter := CounselorCaseFilter{SchoolID: "sch_db", Status: CaseStatusNew, Limit: 50}
	b.ResetTimer()
	for b.Loop() {
		cases, err := st.ListCounselorCasesView(ctx, counselor, filter)
		if err != nil || len(cases) != 50 {
			b.Fatalf("unexpected cases: len=%d err=%v", len(cases), err)
		}
	}
}

func BenchmarkDBGetStudentCaseDetail(b *testing.B) {
	st, student, _, _, _, caseID := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		detail, err := st.GetStudentCaseDetail(ctx, student.ID, caseID)
		if err != nil || len(detail.Messages) != 10 {
			b.Fatalf("unexpected detail: msgs=%d err=%v", len(detail.Messages), err)
		}
	}
}

func BenchmarkDBCreateMoodCheckin(b *testing.B) {
	st, student, _, _, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		if _, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: 4, ContextTag: "ở lớp"}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDBAddCaseMessage(b *testing.B) {
	st, student, _, _, _, caseID := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := st.AddCaseMessage(ctx, student, caseID, "Cập nhật thêm thông tin mới"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDBSchoolMoodSummary(b *testing.B) {
	st, _, _, staff, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		summary, err := st.GetSchoolMoodSummary(ctx, staff, "sch_db", 14)
		if err != nil || !summary.SufficientSample {
			b.Fatalf("unexpected mood summary: %+v err=%v", summary, err)
		}
	}
}

func BenchmarkDBHeatmapDiskWAL(b *testing.B) {
	st, _, _, staff, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		hm, err := st.GetSchoolHeatmap(ctx, staff, 30)
		if err != nil || !hm.SufficientSample || hm.TotalCases != 1000 {
			b.Fatalf("unexpected heatmap: %+v err=%v", hm, err)
		}
	}
}

func BenchmarkDBConcurrentReadWriteWAL(b *testing.B) {
	st, student, counselor, _, token, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	filter := CounselorCaseFilter{SchoolID: "sch_db", Status: CaseStatusNew, Limit: 20}
	var opCounter atomic.Uint64

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			n := opCounter.Add(1)
			switch n % 10 {
			case 0:
				if _, err := st.CreateMoodCheckin(ctx, student, MoodCheckinInput{MoodLevel: 4}); err != nil {
					b.Fatal(err)
				}
			case 1, 2:
				if _, err := st.ListCounselorCases(ctx, counselor, filter); err != nil {
					b.Fatal(err)
				}
			default:
				if _, err := st.AuthenticateToken(ctx, token); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

func BenchmarkDBMultiSchoolCounselorCases(b *testing.B) {
	st, err := New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)
	longDesc := strings.Repeat("Mô tả chi tiết vụ việc học đường cần theo dõi xử lý. ", 12)
	schoolIDs := []string{"sch_m1", "sch_m2", "sch_m3"}

	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, status, created_at) VALUES ('cns_multi', 'cns_multi', 'Counselor Multi', 'h', 'counselor', 'active', ?)`, nowStr); err != nil {
			return err
		}
		for sIdx, sid := range schoolIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, sla_orange_mins, sla_yellow_mins, created_at) VALUES (?, ?, 'thpt', 240, 1440, ?)`, sid, "THPT Multi "+sid, nowStr); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO counselor_schools (user_id, school_id, created_at) VALUES ('cns_multi', ?, ?)`, sid, nowStr); err != nil {
				return err
			}
			uid := fmt.Sprintf("stu_m_%d", sIdx)
			anon := fmt.Sprintf("KB-M%07d", sIdx)
			if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, status, created_at) VALUES (?, ?, ?, 'h', 'student', ?, ?, 'active', ?)`, uid, uid, uid, sid, anon, nowStr); err != nil {
				return err
			}
			for j := range 400 {
				lane := LaneYellow
				if j%20 == 0 {
					lane = LaneOrange
				}
				if j%80 == 0 {
					lane = LaneRed
				}
				status := CaseStatusNew
				resNote := ""
				if j >= 100 {
					status = CaseStatusClosed
					resNote = "Đã giải quyết"
				}
				created := FormatTime(now.Add(-time.Duration(j*3+sIdx) * time.Minute))
				slaDue := FormatTime(now.Add(time.Duration(j*5+sIdx) * time.Minute))
				if _, err := tx.ExecContext(
					ctx,
					`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, description, incident_location, occurred_at, sla_due_at, resolution_note, flagged_unreliable, created_at, updated_at)
					 VALUES (?, ?, ?, ?, ?, 'cyberbullying', ?, ?, ?, 'Sân trường', ?, ?, ?, 0, ?, ?)`,
					fmt.Sprintf("cas_m_%d_%03d", sIdx, j),
					fmt.Sprintf("KB-M%d%04d", sIdx, j),
					sid, uid, anon, lane, status, longDesc, created, slaDue, resNote, created, created,
				); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	counselor := User{ID: "cns_multi", Username: "cns_multi", Role: RoleCounselor, Status: UserStatusActive}
	filter := CounselorCaseFilter{Status: CaseStatusNew, Limit: 50}
	b.ResetTimer()
	for b.Loop() {
		cases, err := st.ListCounselorCases(ctx, counselor, filter)
		if err != nil || len(cases) != 50 {
			b.Fatalf("unexpected multi-school cases: len=%d err=%v", len(cases), err)
		}
	}
}

func BenchmarkDBListFriends(b *testing.B) {
	st, err := New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_fr', 'THPT Friends', 'thpt', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, status, created_at) VALUES ('stu_fr_00', 'stu_fr_00', 'Student Main', 'h', 'student', 'sch_fr', 'KB-FR000000', 'FR-00000000', 'active', ?)`, nowStr); err != nil {
			return err
		}
		for i := 1; i <= 30; i++ {
			uid := fmt.Sprintf("stu_fr_%02d", i)
			frdID := fmt.Sprintf("frd_b_%02d", i)
			msgTime := FormatTime(now.Add(-time.Duration(i) * time.Minute))
			msgBody := fmt.Sprintf("Chào bạn số %d nhé", i)
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, status, created_at)
				 VALUES (?, ?, ?, 'h', 'student', 'sch_fr', ?, ?, 'active', ?)`,
				uid, uid, fmt.Sprintf("Bạn %02d", i), fmt.Sprintf("KB-FR%06d", i), fmt.Sprintf("FR-%08d", i), nowStr,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO friendships (id, user_low_id, user_high_id, requester_id, status, created_at, updated_at, accepted_at, last_message_body, last_message_at)
				 VALUES (?, 'stu_fr_00', ?, 'stu_fr_00', 'accepted', ?, ?, ?, ?, ?)`,
				frdID, uid, nowStr, msgTime, nowStr, msgBody, msgTime,
			); err != nil {
				return err
			}
			for m := range 5 {
				if _, err := tx.ExecContext(
					ctx,
					`INSERT INTO friend_messages (id, friendship_id, sender_id, body, created_at)
					 VALUES (?, ?, ?, ?, ?)`,
					fmt.Sprintf("fmsg_b_%02d_%02d", i, m), frdID, uid, msgBody, msgTime,
				); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	actor := User{ID: "stu_fr_00", Username: "stu_fr_00", Role: RoleStudent, SchoolID: "sch_fr", Status: UserStatusActive}
	b.ResetTimer()
	for b.Loop() {
		entries, err := st.ListFriends(ctx, actor)
		if err != nil || len(entries) != 30 {
			b.Fatalf("unexpected friends list: len=%d err=%v", len(entries), err)
		}
	}
}

func BenchmarkDBAuthenticateTokenMemory(b *testing.B) {
	st, err := New("")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)
	token := "bench-mem-token-0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_m', 'THPT Mem', 'thpt', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, prefs_json, status, created_at) VALUES ('stu_m', 'stu_m', 'Mem', 'h', 'student', 'sch_m', 'KB-MEM00001', '{"ai_nickname":"Mây"}', 'active', ?)`, nowStr); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at) VALUES (?, 'stu_m', ?, NULL, ?)`, HashToken(token), FormatTime(now.Add(24*time.Hour)), nowStr)
		return err
	}); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for b.Loop() {
		if _, err := st.AuthenticateToken(ctx, token); err != nil {
			b.Fatal(err)
		}
	}
}

func seedFriendsBenchStore(b *testing.B) (*Store, User, User, string, string) {
	b.Helper()
	st, err := New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := FormatTime(now)
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_fb', 'THPT Friends Bench', 'thpt', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, status, created_at) VALUES ('stu_fb_00', 'stu_fb_00', 'Student Main', 'h', 'student', 'sch_fb', 'KB-FB000000', 'FR-FB000000', 'active', ?)`, nowStr); err != nil {
			return err
		}
		for i := 1; i <= 30; i++ {
			uid := fmt.Sprintf("stu_fb_%02d", i)
			frdID := fmt.Sprintf("frd_fb_%02d", i)
			msgTime := FormatTime(now.Add(-time.Duration(i) * time.Minute))
			msgBody := fmt.Sprintf("Tin nhắn mẫu %d", i)
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, status, created_at)
				 VALUES (?, ?, ?, 'h', 'student', 'sch_fb', ?, ?, 'active', ?)`,
				uid, uid, fmt.Sprintf("Bạn %02d", i), fmt.Sprintf("KB-FB%06d", i), fmt.Sprintf("FR-FB%06d", i), nowStr,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO friendships (id, user_low_id, user_high_id, requester_id, status, created_at, updated_at, accepted_at, last_message_body, last_message_at)
				 VALUES (?, 'stu_fb_00', ?, 'stu_fb_00', 'accepted', ?, ?, ?, ?, ?)`,
				frdID, uid, nowStr, msgTime, nowStr, msgBody, msgTime,
			); err != nil {
				return err
			}
			for m := range 10 {
				if _, err := tx.ExecContext(
					ctx,
					`INSERT INTO friend_messages (id, friendship_id, sender_id, body, created_at)
					 VALUES (?, ?, ?, ?, ?)`,
					fmt.Sprintf("fmsg_fb_%02d_%02d", i, m), frdID, uid, msgBody, FormatTime(now.Add(-time.Duration(i*10-m)*time.Second)),
				); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	actor := User{ID: "stu_fb_00", Username: "stu_fb_00", Name: "Student Main", Role: RoleStudent, SchoolID: "sch_fb", FriendCode: "FR-FB000000", Status: UserStatusActive}
	peer := User{ID: "stu_fb_01", Username: "stu_fb_01", Name: "Bạn 01", Role: RoleStudent, SchoolID: "sch_fb", FriendCode: "FR-FB000001", Status: UserStatusActive}
	return st, actor, peer, "frd_fb_01", "fmsg_fb_01_09"
}

func BenchmarkDBLookupFriendByCodeWarm(b *testing.B) {
	st, actor, peer, _, _ := seedFriendsBenchStore(b)
	ctx := context.Background()
	if _, err := st.ListFriends(ctx, actor); err != nil {
		b.Fatal(err)
	}
	if _, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		res, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode)
		if err != nil || res.Relation != FriendRelationFriends {
			b.Fatalf("unexpected lookup: %+v err=%v", res, err)
		}
	}
}

func BenchmarkDBLookupFriendByCodeParallel(b *testing.B) {
	st, actor, peer, _, _ := seedFriendsBenchStore(b)
	ctx := context.Background()
	if _, err := st.ListFriends(ctx, actor); err != nil {
		b.Fatal(err)
	}
	if _, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			res, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode)
			if err != nil || res.Relation != FriendRelationFriends {
				b.Fatalf("unexpected lookup: %+v err=%v", res, err)
			}
		}
	})
}

func BenchmarkDBLookupFriendByCodeColdFriendsList(b *testing.B) {
	st, actor, peer, _, _ := seedFriendsBenchStore(b)
	ctx := context.Background()
	if _, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		res, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode)
		if err != nil || res.Relation != FriendRelationFriends {
			b.Fatalf("unexpected lookup: %+v err=%v", res, err)
		}
	}
}

func BenchmarkDBLookupFriendByCodeColdFriendsListParallel(b *testing.B) {
	st, actor, peer, _, _ := seedFriendsBenchStore(b)
	ctx := context.Background()
	if _, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			res, err := st.LookupFriendByCode(ctx, actor, peer.FriendCode)
			if err != nil || res.Relation != FriendRelationFriends {
				b.Fatalf("unexpected lookup: %+v err=%v", res, err)
			}
		}
	})
}

func BenchmarkDBSendFriendRequestWithMeta(b *testing.B) {
	st, err := New(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	nowStr := FormatTime(time.Now().UTC())
	const targetCount = 2000
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schools (id, name, level, created_at) VALUES ('sch_req', 'THPT Req', 'thpt', ?)`, nowStr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, status, created_at) VALUES ('stu_req_actor', 'stu_req_actor', 'Actor', 'h', 'student', 'sch_req', 'KB-REQACTOR', 'FR-REQACTOR', 'active', ?)`, nowStr); err != nil {
			return err
		}
		for i := range targetCount {
			uid := fmt.Sprintf("stu_req_%04d", i)
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, status, created_at)
				 VALUES (?, ?, ?, 'h', 'student', 'sch_req', ?, ?, 'active', ?)`,
				uid, uid, uid, fmt.Sprintf("KB-RQ%06d", i), fmt.Sprintf("FR-RQ%06d", i), nowStr,
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	actor := User{ID: "stu_req_actor", Username: "stu_req_actor", Name: "Actor", Role: RoleStudent, SchoolID: "sch_req", FriendCode: "FR-REQACTOR", Status: UserStatusActive}
	targetCodes := make([]string, targetCount)
	for i := range targetCount {
		targetCodes[i] = fmt.Sprintf("FR-RQ%06d", i)
	}
	idx := 0
	b.ResetTimer()
	for b.Loop() {
		code := targetCodes[idx%targetCount]
		idx++
		mut, err := st.SendFriendRequestWithMeta(ctx, actor, code)
		if err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if err := st.DeleteFriendship(ctx, actor, mut.Entry.FriendshipID); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}

func BenchmarkDBListFriendMessagesAfterIDHit(b *testing.B) {
	st, actor, _, friendshipID, latestMsgID := seedFriendsBenchStore(b)
	ctx := context.Background()
	if _, err := st.ListFriendMessages(ctx, actor, friendshipID, defaultFriendMessagesLimit); err != nil {
		b.Fatal(err)
	}
	query := FriendMessagesQuery{Limit: 50, AfterID: latestMsgID}
	b.ResetTimer()
	for b.Loop() {
		res, err := st.ListFriendMessagesPage(ctx, actor, friendshipID, query)
		if err != nil || res.HasMore || len(res.Messages) != 0 {
			b.Fatalf("unexpected after_id result: %+v err=%v", res, err)
		}
	}
}

func BenchmarkDBListStudentCases(b *testing.B) {
	st, student, _, _, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		cases, err := st.ListStudentCases(ctx, student.ID)
		if err != nil || len(cases) != 20 {
			b.Fatalf("unexpected student cases: len=%d err=%v", len(cases), err)
		}
	}
}

func BenchmarkDBListAuditLogsByType(b *testing.B) {
	st, _, counselor, _, _, firstCaseID := seedDiskBenchStore(b)
	ctx := context.Background()
	nowStr := FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := range 200 {
			targetType := "case"
			if i%2 == 1 {
				targetType = "user"
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
				 VALUES (?, 'counselor', 'view_case', ?, ?, '{}', ?)`,
				counselor.ID, targetType, firstCaseID, nowStr,
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		logs, err := st.ListAuditLogs(ctx, "case", "", 50)
		if err != nil || len(logs) != 50 {
			b.Fatalf("unexpected audit logs: len=%d err=%v", len(logs), err)
		}
	}
}

func BenchmarkDBListAuditLogsByTypeView(b *testing.B) {
	st, _, counselor, _, _, firstCaseID := seedDiskBenchStore(b)
	ctx := context.Background()
	nowStr := FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := range 200 {
			targetType := "case"
			if i%2 == 1 {
				targetType = "user"
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
				 VALUES (?, 'counselor', 'view_case', ?, ?, '{}', ?)`,
				counselor.ID, targetType, firstCaseID, nowStr,
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		logs, err := st.ListAuditLogsView(ctx, "case", "", 50)
		if err != nil || len(logs) != 50 {
			b.Fatalf("unexpected audit logs: len=%d err=%v", len(logs), err)
		}
	}
}

func BenchmarkDBListManagedUsersFilteredViewWarm(b *testing.B) {
	st, _, _, _, _, _ := seedDiskBenchStore(b)
	ctx := context.Background()
	admin := User{ID: "staff_db", Username: "staff_db", Role: RoleAdmin, Status: UserStatusActive}
	if _, err := st.ListManagedUsersFilteredView(ctx, admin, "", "student"); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		users, err := st.ListManagedUsersFilteredView(ctx, admin, "", "student")
		if err != nil || len(users) != 50 {
			b.Fatalf("unexpected managed users: len=%d err=%v", len(users), err)
		}
	}
}

func BenchmarkDBGetCounselorCaseDetailViewWarm(b *testing.B) {
	st, _, counselor, _, _, firstCaseID := seedDiskBenchStore(b)
	ctx := context.Background()
	if _, err := st.GetCounselorCaseDetailView(ctx, counselor, firstCaseID); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		detail, err := st.GetCounselorCaseDetailView(ctx, counselor, firstCaseID)
		if err != nil || len(detail.Messages) != 10 {
			b.Fatalf("unexpected case detail: msgs=%d err=%v", len(detail.Messages), err)
		}
	}
}

func BenchmarkDBSendFriendMessageShort(b *testing.B) {
	st, actor, peer, friendshipID, _ := seedFriendsBenchStore(b)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := range 60 {
			senderID := peer.ID
			body := "ừ nhé"
			if i%3 == 0 {
				senderID = actor.ID
				body = "chào bạn"
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO friend_messages (id, friendship_id, sender_id, body, created_at)
				 VALUES (?, ?, ?, ?, ?)`,
				fmt.Sprintf("fmsg_hist_%03d", i), friendshipID, senderID, body, FormatTime(now.Add(-time.Duration(60-i)*time.Second)),
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := st.SendFriendMessageWithMeta(ctx, actor, friendshipID, "hôm nay", ""); err != nil {
			b.Fatal(err)
		}
	}
}
