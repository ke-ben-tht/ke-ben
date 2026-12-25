package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestFriendCodeUniquenessAndLegacyBackfill(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	st, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q) error = %v", dir, err)
	}

	school, invite, err := st.CreateSchool(ctx, "THPT Friends", SchoolLevelTHPT, 0, 0, "FRND-SCH", 20, time.Time{})
	if err != nil {
		t.Fatalf("CreateSchool() error = %v", err)
	}
	admin, err := st.CreateStaffUser(ctx, "adm.frnd", "Admin", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatalf("CreateStaffUser(admin) error = %v", err)
	}
	counselor, err := st.CreateStaffUser(ctx, "cns.frnd", "Counselor", "secret123", RoleCounselor, school.ID)
	if err != nil {
		t.Fatalf("CreateStaffUser(counselor) error = %v", err)
	}
	if !strings.HasPrefix(admin.FriendCode, friendCodePrefix) || !strings.HasPrefix(counselor.FriendCode, friendCodePrefix) {
		t.Fatalf("expected FR- friend_code for staff users, got admin=%q counselor=%q", admin.FriendCode, counselor.FriendCode)
	}

	stu1, token1, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.frnd1",
		Password:   "secret123",
		Name:       "Minh Anh",
	})
	if err != nil {
		t.Fatalf("RegisterStudent(1) error = %v", err)
	}
	stu2, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "stu.frnd2",
		Password:   "secret123",
		Name:       "Gia Huy",
	})
	if err != nil {
		t.Fatalf("RegisterStudent(2) error = %v", err)
	}
	managedStu, err := st.CreateManagedUser(ctx, admin, CreateManagedUserInput{
		Username: "stu.frnd3",
		Name:     "Khanh Linh",
		Password: "secret123",
		Role:     RoleStudent,
		SchoolID: school.ID,
	})
	if err != nil {
		t.Fatalf("CreateManagedUser() error = %v", err)
	}

	for _, u := range []User{stu1, stu2} {
		if !strings.HasPrefix(u.FriendCode, friendCodePrefix) {
			t.Fatalf("student %s friend_code = %q, want %s prefix", u.Username, u.FriendCode, friendCodePrefix)
		}
		if u.FriendCode == u.AnonCode {
			t.Fatalf("student %s friend_code %q collided with anon_code", u.Username, u.FriendCode)
		}
	}
	if stu1.FriendCode == stu2.FriendCode {
		t.Fatalf("expected distinct friend codes, both got %q", stu1.FriendCode)
	}

	authed, err := st.AuthenticateToken(ctx, token1)
	if err != nil {
		t.Fatalf("AuthenticateToken() error = %v", err)
	}
	if authed.FriendCode != stu1.FriendCode {
		t.Fatalf("AuthenticateToken friend_code = %q, want %q", authed.FriendCode, stu1.FriendCode)
	}
	loggedIn, _, err := st.Login(ctx, "stu.frnd3", "secret123")
	if err != nil {
		t.Fatalf("Login(managedStu) error = %v", err)
	}
	if loggedIn.ID != managedStu.ID || !strings.HasPrefix(loggedIn.FriendCode, friendCodePrefix) || loggedIn.FriendCode == loggedIn.AnonCode {
		t.Fatalf("unexpected managed student login user = %+v", loggedIn)
	}

	reported, err := st.CreateCase(ctx, stu1, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "Verify case uses anon_code only",
	})
	if err != nil {
		t.Fatalf("CreateCase() error = %v", err)
	}
	if reported.ReporterAnonCode != stu1.AnonCode || reported.ReporterAnonCode == stu1.FriendCode {
		t.Fatalf("case reporter_anon_code = %q, want anon_code %q (not friend_code %q)", reported.ReporterAnonCode, stu1.AnonCode, stu1.FriendCode)
	}

	if _, err := st.DB().ExecContext(ctx, `UPDATE users SET friend_code = NULL WHERE id = ?`, stu1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE users SET friend_code = '' WHERE id = ?`, stu2.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := New(dir)
	if err != nil {
		t.Fatalf("reopen New(%q) error = %v", dir, err)
	}
	defer func() { _ = reopened.Close() }()

	backfilled1, _, err := reopened.Login(ctx, "stu.frnd1", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	backfilled2, _, err := reopened.Login(ctx, "stu.frnd2", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(backfilled1.FriendCode, friendCodePrefix) || backfilled1.FriendCode == backfilled1.AnonCode {
		t.Fatalf("invalid backfilled friend_code for stu1: %+v", backfilled1)
	}
	if !strings.HasPrefix(backfilled2.FriendCode, friendCodePrefix) || backfilled2.FriendCode == backfilled2.AnonCode {
		t.Fatalf("invalid backfilled friend_code for stu2: %+v", backfilled2)
	}
	if backfilled1.FriendCode == backfilled2.FriendCode {
		t.Fatalf("backfilled friend codes collided: %q", backfilled1.FriendCode)
	}
}

func TestFriendLifecycleLookupMessagesAndCascade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, invite, err := st.CreateSchool(ctx, "THCS Friends", SchoolLevelTHCS, 0, 0, "FRND-LC", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "cns.frndlc", "Counselor", "secret123", RoleCounselor, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "alice.frnd",
		Password:   "secret123",
		Name:       "Alice Nguyen",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "bob.frnd",
		Password:   "secret123",
		Name:       "",
	})
	if err != nil {
		t.Fatal(err)
	}
	charlie, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "charlie.frnd",
		Password:   "secret123",
		Name:       "Charlie Tran",
	})
	if err != nil {
		t.Fatal(err)
	}
	disabledStudent, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "disabled.frnd",
		Password:   "secret123",
		Name:       "Disabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetUserDisabled(ctx, disabledStudent.ID, true); err != nil {
		t.Fatal(err)
	}

	if _, err := st.LookupFriendByCode(ctx, counselor, alice.FriendCode); !errors.Is(err, ErrForbidden) {
		t.Fatalf("counselor lookup err = %v, want ErrForbidden", err)
	}
	if _, err := st.LookupFriendByCode(ctx, alice, "  keben://friend/  "); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty uri lookup err = %v, want ErrValidation", err)
	}
	if _, err := st.LookupFriendByCode(ctx, alice, strings.Repeat("A", 33)); !errors.Is(err, ErrValidation) {
		t.Fatalf("oversized code lookup err = %v, want ErrValidation", err)
	}
	if _, err := st.LookupFriendByCode(ctx, alice, counselor.FriendCode); !errors.Is(err, ErrNotFound) {
		t.Fatalf("staff friend_code lookup err = %v, want ErrNotFound", err)
	}
	if _, err := st.LookupFriendByCode(ctx, alice, disabledStudent.FriendCode); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled student lookup err = %v, want ErrNotFound", err)
	}

	selfRes, err := st.LookupFriendByCode(ctx, alice, "  KEBEN://FRIEND/ "+strings.ToLower(alice.FriendCode)+"/ ")
	if err != nil {
		t.Fatalf("self lookup error = %v", err)
	}
	if selfRes.Relation != FriendRelationSelf || selfRes.FriendCode != alice.FriendCode || selfRes.DisplayName != "Alice Nguyen" {
		t.Fatalf("unexpected self lookup = %+v", selfRes)
	}

	bobRes, err := st.LookupFriendByCode(ctx, alice, "keben://friend/"+strings.ToLower(bob.FriendCode))
	if err != nil {
		t.Fatalf("bob lookup error = %v", err)
	}
	if bobRes.Relation != FriendRelationNone || bobRes.DisplayName != "bob.frnd" || bobRes.FriendshipID != "" {
		t.Fatalf("unexpected bob lookup = %+v", bobRes)
	}
	bobResJSON, err := json.Marshal(bobRes)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{bob.AnonCode, bob.ID, bob.SchoolID, "anon_code", "school_id"} {
		if strings.Contains(string(bobResJSON), secret) {
			t.Fatalf("lookup JSON leaked %q: %s", secret, string(bobResJSON))
		}
	}

	if _, _, err := st.SendFriendRequest(ctx, alice, alice.FriendCode); !errors.Is(err, ErrValidation) {
		t.Fatalf("self friend request err = %v, want ErrValidation", err)
	}

	reqEntry, autoAccepted, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatalf("SendFriendRequest(alice->bob) error = %v", err)
	}
	if autoAccepted || reqEntry.Status != FriendshipStatusPending || reqEntry.Direction != "outgoing" {
		t.Fatalf("unexpected pending entry = %+v autoAccepted=%v", reqEntry, autoAccepted)
	}
	if _, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate outgoing request err = %v, want ErrConflict", err)
	}

	if _, err := st.AcceptFriendRequest(ctx, alice, reqEntry.FriendshipID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("requester self-accept err = %v, want ErrForbidden", err)
	}
	if _, err := st.AcceptFriendRequest(ctx, charlie, reqEntry.FriendshipID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("third-party accept err = %v, want ErrNotFound", err)
	}
	if _, err := st.ListFriendMessages(ctx, alice, reqEntry.FriendshipID, 50); !errors.Is(err, ErrForbidden) {
		t.Fatalf("list messages on pending friendship err = %v, want ErrForbidden", err)
	}
	if _, err := st.SendFriendMessage(ctx, bob, reqEntry.FriendshipID, "hi"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("send message on pending friendship err = %v, want ErrForbidden", err)
	}

	bobLookupAlice, err := st.LookupFriendByCode(ctx, bob, alice.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if bobLookupAlice.Relation != FriendRelationIncomingPending || bobLookupAlice.FriendshipID != reqEntry.FriendshipID {
		t.Fatalf("expected incoming_pending, got %+v", bobLookupAlice)
	}

	acceptedEntry, err := st.AcceptFriendRequest(ctx, bob, reqEntry.FriendshipID)
	if err != nil {
		t.Fatalf("AcceptFriendRequest(bob) error = %v", err)
	}
	if acceptedEntry.Status != FriendshipStatusAccepted || acceptedEntry.Direction != "" {
		t.Fatalf("unexpected accepted entry = %+v", acceptedEntry)
	}
	if _, err := st.AcceptFriendRequest(ctx, bob, reqEntry.FriendshipID); !errors.Is(err, ErrConflict) {
		t.Fatalf("re-accept err = %v, want ErrConflict", err)
	}

	if _, _, err := st.SendFriendRequest(ctx, alice, charlie.FriendCode); err != nil {
		t.Fatalf("SendFriendRequest(alice->charlie) error = %v", err)
	}
	autoEntry, autoAccepted, err := st.SendFriendRequest(ctx, charlie, alice.FriendCode)
	if err != nil {
		t.Fatalf("mutual SendFriendRequest(charlie->alice) error = %v", err)
	}
	if !autoAccepted || autoEntry.Status != FriendshipStatusAccepted || autoEntry.Direction != "" {
		t.Fatalf("expected mutual auto-accept, got entry=%+v autoAccepted=%v", autoEntry, autoAccepted)
	}
	if _, _, err := st.SendFriendRequest(ctx, alice, charlie.FriendCode); !errors.Is(err, ErrConflict) {
		t.Fatalf("request existing friend err = %v, want ErrConflict", err)
	}

	if _, err := st.SendFriendMessage(ctx, alice, reqEntry.FriendshipID, "   "); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty message err = %v, want ErrValidation", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, reqEntry.FriendshipID, strings.Repeat("x", maxFriendMessageRunes+1)); !errors.Is(err, ErrValidation) {
		t.Fatalf("oversized message err = %v, want ErrValidation", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, reqEntry.FriendshipID, "bad\x00msg"); !errors.Is(err, ErrValidation) {
		t.Fatalf("control char message err = %v, want ErrValidation", err)
	}
	if _, err := st.ListFriendMessages(ctx, charlie, reqEntry.FriendshipID, 50); !errors.Is(err, ErrNotFound) {
		t.Fatalf("third-party list messages err = %v, want ErrNotFound", err)
	}
	if _, err := st.SendFriendMessage(ctx, charlie, reqEntry.FriendshipID, "intruder"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("third-party send message err = %v, want ErrNotFound", err)
	}

	msg1, err := st.SendFriendMessage(ctx, alice, reqEntry.FriendshipID, "Chào Bob\nHôm nay ổn không?")
	if err != nil {
		t.Fatalf("SendFriendMessage(1) error = %v", err)
	}
	msg1JSON, err := json.Marshal(msg1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(msg1JSON), alice.ID) {
		t.Fatalf("message JSON leaked sender_id: %s", string(msg1JSON))
	}

	time.Sleep(2 * time.Millisecond)
	msg2, err := st.SendFriendMessage(ctx, bob, reqEntry.FriendshipID, "Mình ổn nè!")
	if err != nil {
		t.Fatalf("SendFriendMessage(2) error = %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	msg3, err := st.SendFriendMessage(ctx, alice, reqEntry.FriendshipID, "Tốt quá")
	if err != nil {
		t.Fatalf("SendFriendMessage(3) error = %v", err)
	}

	thread, err := st.ListFriendMessages(ctx, bob, reqEntry.FriendshipID, 2)
	if err != nil {
		t.Fatalf("ListFriendMessages(limit=2) error = %v", err)
	}
	if len(thread.Messages) != 2 || thread.Messages[0].ID != msg2.ID || thread.Messages[1].ID != msg3.ID {
		t.Fatalf("expected latest 2 messages in ASC order, got %+v", thread.Messages)
	}
	if !thread.Messages[0].IsMine || thread.Messages[0].SenderName != "bob.frnd" || thread.Messages[1].IsMine || thread.Messages[1].SenderName != "Alice Nguyen" {
		t.Fatalf("unexpected message ownership/names: %+v", thread.Messages)
	}

	aliceList, err := st.ListFriends(ctx, alice)
	if err != nil {
		t.Fatalf("ListFriends(alice) error = %v", err)
	}
	if len(aliceList) != 2 {
		t.Fatalf("expected 2 friends for alice, got %d", len(aliceList))
	}
	if aliceList[0].FriendshipID != reqEntry.FriendshipID || aliceList[0].LastMessageBody != msg3.Body || aliceList[0].LastMessageAt != msg3.CreatedAt {
		t.Fatalf("expected active chat first with last message metadata, got %+v", aliceList)
	}

	if err := st.DeleteFriendship(ctx, charlie, reqEntry.FriendshipID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("third-party delete err = %v, want ErrNotFound", err)
	}
	if err := st.DeleteFriendship(ctx, alice, reqEntry.FriendshipID); err != nil {
		t.Fatalf("DeleteFriendship(alice) error = %v", err)
	}
	var remainingMessages int
	if err := st.DB().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM friend_messages WHERE friendship_id = ?`,
		reqEntry.FriendshipID,
	).Scan(&remainingMessages); err != nil {
		t.Fatal(err)
	}
	if remainingMessages != 0 {
		t.Fatalf("expected cascade delete of friend_messages, found %d remaining", remainingMessages)
	}

	if _, err := st.SendFriendMessage(ctx, alice, autoEntry.FriendshipID, fmt.Sprintf("Ping %d", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetUserDisabled(ctx, charlie.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, autoEntry.FriendshipID, "After disable"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("send message to disabled peer err = %v, want ErrNotFound", err)
	}
	aliceAfterDisable, err := st.ListFriends(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	if len(aliceAfterDisable) != 0 {
		t.Fatalf("expected disabled peer hidden from ListFriends, got %+v", aliceAfterDisable)
	}
}

func TestFriendsQuotaExcludesDisabledAndIncomingAndCapsAccepted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, invite, err := st.CreateSchool(ctx, "THCS Quota", SchoolLevelTHCS, 0, 0, "QUO11111", 500, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	target, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "quota.target",
		Password:   "secret123",
		Name:       "Target",
	})
	if err != nil {
		t.Fatal(err)
	}
	extraPeer, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "quota.extra",
		Password:   "secret123",
		Name:       "Extra",
	})
	if err != nil {
		t.Fatal(err)
	}

	nowStr := FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := range maxFriendshipsPerUser {
			peerID := fmt.Sprintf("usr_in_%03d", i)
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
				 VALUES (?, ?, '', 'x', ?, ?, ?, ?, '{}', ?, ?)`,
				peerID,
				fmt.Sprintf("in.stu.%03d", i),
				RoleStudent,
				target.SchoolID,
				fmt.Sprintf("KB-IN%04d", i),
				fmt.Sprintf("FR-IN%04d", i),
				UserStatusActive,
				nowStr,
			); execErr != nil {
				return execErr
			}
			lowID, highID := canonicalUserPair(target.ID, peerID)
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO friendships (id, user_low_id, user_high_id, requester_id, status, created_at, updated_at, accepted_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, NULL)`,
				fmt.Sprintf("frd_in_%03d", i),
				lowID,
				highID,
				peerID,
				FriendshipStatusPending,
				nowStr,
				nowStr,
			); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.SendFriendRequest(ctx, extraPeer, target.FriendCode); !errors.Is(err, ErrValidation) {
		t.Fatalf("201st incoming pending request err = %v, want ErrValidation", err)
	}
	if _, _, err := st.SendFriendRequest(ctx, target, extraPeer.FriendCode); err != nil {
		t.Fatalf("unsolicited incoming requests must not block target outgoing request: %v", err)
	}

	if _, err := st.DB().ExecContext(
		ctx,
		`UPDATE friendships SET status = ?, accepted_at = ? WHERE id LIKE 'frd_in_%'`,
		FriendshipStatusAccepted,
		nowStr,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequest(ctx, extraPeer, func() string {
		entries, listErr := st.ListFriends(ctx, extraPeer)
		if listErr != nil || len(entries) != 1 {
			t.Fatalf("expected 1 pending entry for extraPeer, got %+v err=%v", entries, listErr)
		}
		return entries[0].FriendshipID
	}()); !errors.Is(err, ErrValidation) {
		t.Fatalf("accept exceeding peer 200 accepted limit err = %v, want ErrValidation", err)
	}

	if _, err := st.SetUserDisabled(ctx, "usr_in_000", true); err != nil {
		t.Fatal(err)
	}
	entries, err := st.ListFriends(ctx, extraPeer)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected pending entry for extraPeer: %+v err=%v", entries, err)
	}
	if _, err := st.AcceptFriendRequest(ctx, extraPeer, entries[0].FriendshipID); err != nil {
		t.Fatalf("disabling one peer must free accepted quota slot: %v", err)
	}
}

func TestSendFriendMessageMonotonicTimestamp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THCS Mono", SchoolLevelTHCS, 240, 1440, "MONO001", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "alice.mono", Password: "password123", Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "bob.mono", Password: "password123", Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	req, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequest(ctx, bob, req.FriendshipID); err != nil {
		t.Fatal(err)
	}
	futureTS := FormatTime(time.Now().UTC().Add(10 * time.Second))
	if _, err := st.DB().ExecContext(ctx, `UPDATE friendships SET last_message_at = ? WHERE id = ?`, futureTS, req.FriendshipID); err != nil {
		t.Fatal(err)
	}
	m1, err := st.SendFriendMessage(ctx, alice, req.FriendshipID, "first")
	if err != nil {
		t.Fatal(err)
	}
	m2, err := st.SendFriendMessage(ctx, bob, req.FriendshipID, "second")
	if err != nil {
		t.Fatal(err)
	}
	if m1.CreatedAt <= futureTS || m2.CreatedAt <= m1.CreatedAt {
		t.Fatalf("expected strictly monotonic friend message timestamps past %q: m1=%q m2=%q", futureTS, m1.CreatedAt, m2.CreatedAt)
	}
}

func TestFriendReactionsPaginationProfanityAndCacheIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT ChatPlus", SchoolLevelTHPT, 240, 1440, "CHATPLS1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "alice.cp", Password: "password123", Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "bob.cp", Password: "password123", Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	charlie, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "charlie.cp", Password: "password123", Name: "Charlie"})
	if err != nil {
		t.Fatal(err)
	}
	dave, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "dave.cp", Password: "password123", Name: "Dave"})
	if err != nil {
		t.Fatal(err)
	}

	pendingAB, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupAcceptedFriendshipPeer(ctx, alice, pendingAB.FriendshipID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("pending LookupAcceptedFriendshipPeer err = %v, want ErrForbidden", err)
	}
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, alice, pendingAB.FriendshipID, "fmsg_none", "👍"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("pending reaction err = %v, want ErrForbidden", err)
	}
	ab, err := st.AcceptFriendRequest(ctx, bob, pendingAB.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}

	cdReq, _, err := st.SendFriendRequest(ctx, charlie, dave.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	cd, err := st.AcceptFriendRequest(ctx, dave, cdReq.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "địt mẹ mày"); !errors.Is(err, ErrMessageProfanity) {
		t.Fatalf("profanity send err = %v, want ErrMessageProfanity", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "fuck you"); !errors.Is(err, ErrMessageProfanity) {
		t.Fatalf("english profanity send err = %v, want ErrMessageProfanity", err)
	}
	initialPage, err := st.ListFriendMessages(ctx, alice, ab.FriendshipID, 20)
	if err != nil || len(initialPage.Messages) != 0 {
		t.Fatalf("expected zero messages after profanity blocks, got %+v err=%v", initialPage, err)
	}

	if _, err := st.ListFriends(ctx, charlie); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ListFriends(ctx, alice); err != nil {
		t.Fatal(err)
	}
	charlieVerBefore := st.readCache.getUserFriendVer(charlie.ID)
	aliceVerBefore := st.readCache.getUserFriendVer(alice.ID)
	bobVerBefore := st.readCache.getUserFriendVer(bob.ID)

	msgs := make([]FriendMessage, 5)
	for i := range msgs {
		msg, sendErr := st.SendFriendMessage(ctx, alice, ab.FriendshipID, fmt.Sprintf("Tin nhan %d", i+1))
		if sendErr != nil {
			t.Fatalf("send msg %d: %v", i+1, sendErr)
		}
		msgs[i] = msg
	}
	if got := st.readCache.getUserFriendVer(charlie.ID); got != charlieVerBefore {
		t.Fatalf("charlie userFriendVer changed from %d to %d after alice->bob message", charlieVerBefore, got)
	}
	if st.readCache.getUserFriendVer(alice.ID) <= aliceVerBefore || st.readCache.getUserFriendVer(bob.ID) <= bobVerBefore {
		t.Fatalf("expected alice and bob userFriendVer to advance after message")
	}

	cdMsg, err := st.SendFriendMessage(ctx, charlie, cd.FriendshipID, "Hi Dave")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, alice, ab.FriendshipID, msgs[1].ID, "🔥"); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid emoji err = %v, want ErrValidation", err)
	}
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, alice, ab.FriendshipID, cdMsg.ID, "👍"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-friendship message reaction err = %v, want ErrNotFound", err)
	}
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, charlie, ab.FriendshipID, msgs[1].ID, "👍"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("third-party reaction err = %v, want ErrNotFound", err)
	}

	r1, peerID, peerReacts, err := st.ToggleFriendMessageReaction(ctx, alice, ab.FriendshipID, msgs[1].ID, "\u2764")
	if err != nil {
		t.Fatalf("alice react heart: %v", err)
	}
	if peerID != bob.ID || r1.MyReaction != "\u2764\ufe0f" || len(r1.Reactions) != 1 || r1.Reactions[0].Emoji != "\u2764\ufe0f" || r1.Reactions[0].Count != 1 || !r1.Reactions[0].ReactedByMe {
		t.Fatalf("unexpected r1 = %+v peer=%q", r1, peerID)
	}
	if len(peerReacts) != 1 || peerReacts[0].ReactedByMe {
		t.Fatalf("unexpected peerReacts = %+v", peerReacts)
	}

	r2, _, _, err := st.ToggleFriendMessageReaction(ctx, bob, ab.FriendshipID, msgs[1].ID, "👍")
	if err != nil {
		t.Fatalf("bob react thumbs up: %v", err)
	}
	if len(r2.Reactions) != 2 || r2.Reactions[0].Emoji != "👍" || r2.Reactions[1].Emoji != "\u2764\ufe0f" {
		t.Fatalf("expected deterministic palette sort [👍, ❤️], got %+v", r2.Reactions)
	}

	r3, _, _, err := st.ToggleFriendMessageReaction(ctx, bob, ab.FriendshipID, msgs[1].ID, "\u2764\ufe0f")
	if err != nil {
		t.Fatalf("bob switch reaction to heart: %v", err)
	}
	if len(r3.Reactions) != 1 || r3.Reactions[0].Emoji != "\u2764\ufe0f" || r3.Reactions[0].Count != 2 || !r3.Reactions[0].ReactedByMe {
		t.Fatalf("expected merged count=2 heart reaction, got %+v", r3.Reactions)
	}

	r4, _, _, err := st.ToggleFriendMessageReaction(ctx, alice, ab.FriendshipID, msgs[1].ID, "\u2764\ufe0f")
	if err != nil {
		t.Fatalf("alice toggle off heart: %v", err)
	}
	if r4.MyReaction != "" || len(r4.Reactions) != 1 || r4.Reactions[0].Count != 1 || r4.Reactions[0].ReactedByMe {
		t.Fatalf("expected alice toggle off leaving bob heart, got %+v", r4)
	}

	r5, _, peerAfterClear, err := st.ToggleFriendMessageReaction(ctx, bob, ab.FriendshipID, msgs[1].ID, "")
	if err != nil {
		t.Fatalf("bob clear reaction: %v", err)
	}
	if r5.Reactions == nil || len(r5.Reactions) != 0 || peerAfterClear == nil || len(peerAfterClear) != 0 {
		t.Fatalf("expected non-nil empty reactions slice after clear, got r5=%#v peer=%#v", r5.Reactions, peerAfterClear)
	}

	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, alice, ab.FriendshipID, msgs[1].ID, "😂"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, bob, ab.FriendshipID, msgs[3].ID, "🙏"); err != nil {
		t.Fatal(err)
	}

	if _, err := st.ListFriendMessagesPage(ctx, alice, ab.FriendshipID, FriendMessagesQuery{
		Limit:    10,
		AfterID:  msgs[0].ID,
		BeforeID: msgs[4].ID,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("both after_id and before_id err = %v, want ErrValidation", err)
	}

	latest2, err := st.ListFriendMessagesPage(ctx, alice, ab.FriendshipID, FriendMessagesQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !latest2.HasMore || len(latest2.Messages) != 2 || latest2.Messages[0].ID != msgs[3].ID || latest2.Messages[1].ID != msgs[4].ID {
		t.Fatalf("unexpected latest2 = %+v", latest2)
	}
	if len(latest2.Messages[0].Reactions) != 1 || latest2.Messages[0].Reactions[0].Emoji != "🙏" || latest2.Messages[0].Reactions[0].ReactedByMe {
		t.Fatalf("expected m4 reaction attached for alice (reacted_by_me=false), got %+v", latest2.Messages[0].Reactions)
	}
	if latest2.Messages[1].Reactions != nil {
		t.Fatalf("expected nil Reactions on unreacted m5 for omitempty, got %#v", latest2.Messages[1].Reactions)
	}

	beforePage, err := st.ListFriendMessagesPage(ctx, alice, ab.FriendshipID, FriendMessagesQuery{Limit: 2, BeforeID: msgs[3].ID})
	if err != nil {
		t.Fatal(err)
	}
	if !beforePage.HasMore || len(beforePage.Messages) != 2 || beforePage.Messages[0].ID != msgs[1].ID || beforePage.Messages[1].ID != msgs[2].ID {
		t.Fatalf("unexpected beforePage = %+v", beforePage)
	}
	if len(beforePage.Messages[0].Reactions) != 1 || beforePage.Messages[0].Reactions[0].Emoji != "😂" || !beforePage.Messages[0].Reactions[0].ReactedByMe {
		t.Fatalf("expected m2 reaction attached for alice, got %+v", beforePage.Messages[0].Reactions)
	}

	oldestPage, err := st.ListFriendMessagesPage(ctx, alice, ab.FriendshipID, FriendMessagesQuery{Limit: 2, BeforeID: msgs[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if oldestPage.HasMore || len(oldestPage.Messages) != 1 || oldestPage.Messages[0].ID != msgs[0].ID {
		t.Fatalf("unexpected oldestPage = %+v", oldestPage)
	}

	afterPage, err := st.ListFriendMessagesPage(ctx, bob, ab.FriendshipID, FriendMessagesQuery{Limit: 2, AfterID: msgs[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if !afterPage.HasMore || len(afterPage.Messages) != 2 || afterPage.Messages[0].ID != msgs[2].ID || afterPage.Messages[1].ID != msgs[3].ID {
		t.Fatalf("unexpected afterPage = %+v", afterPage)
	}
	if len(afterPage.Messages[1].Reactions) != 1 || !afterPage.Messages[1].Reactions[0].ReactedByMe {
		t.Fatalf("expected m4 reaction reacted_by_me=true for bob, got %+v", afterPage.Messages[1].Reactions)
	}

	afterEnd, err := st.ListFriendMessagesPage(ctx, bob, ab.FriendshipID, FriendMessagesQuery{Limit: 10, AfterID: msgs[4].ID})
	if err != nil {
		t.Fatal(err)
	}
	if afterEnd.HasMore || len(afterEnd.Messages) != 0 {
		t.Fatalf("expected empty afterEnd, got %+v", afterEnd)
	}

	fallbackPage, err := st.ListFriendMessagesPage(ctx, bob, ab.FriendshipID, FriendMessagesQuery{Limit: 2, AfterID: "fmsg_missing_anchor"})
	if err != nil {
		t.Fatal(err)
	}
	if !fallbackPage.HasMore || len(fallbackPage.Messages) != 2 || fallbackPage.Messages[0].ID != msgs[3].ID || fallbackPage.Messages[1].ID != msgs[4].ID {
		t.Fatalf("expected missing after_id fallback to latest 2, got %+v", fallbackPage)
	}

	for _, tc := range []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{
			name:  "after_id_cursor",
			query: `EXPLAIN QUERY PLAN SELECT id, friendship_id, sender_id, body, created_at FROM friend_messages WHERE friendship_id = ? AND (created_at, id) > (?, ?) ORDER BY created_at ASC, id ASC LIMIT ?`,
			args:  []any{ab.FriendshipID, msgs[1].CreatedAt, msgs[1].ID, 10},
			want:  "idx_friend_messages_friendship_created",
		},
		{
			name:  "before_id_cursor",
			query: `EXPLAIN QUERY PLAN SELECT id, friendship_id, sender_id, body, created_at FROM friend_messages WHERE friendship_id = ? AND (created_at, id) < (?, ?) ORDER BY created_at DESC, id DESC LIMIT ?`,
			args:  []any{ab.FriendshipID, msgs[3].CreatedAt, msgs[3].ID, 10},
			want:  "idx_friend_messages_friendship_created",
		},
		{
			name:  "reactions_batch_covering",
			query: `EXPLAIN QUERY PLAN SELECT r.message_id, r.user_id, r.emoji FROM json_each(?) j CROSS JOIN friend_message_reactions r ON r.friendship_id = ? AND r.message_id = j.value`,
			args:  []any{`["` + msgs[1].ID + `"]`, ab.FriendshipID},
			want:  "USING COVERING INDEX idx_friend_message_reactions_friendship_msg",
		},
		{
			name:  "count_active_accepted_covering",
			query: `EXPLAIN QUERY PLAN SELECT ((SELECT COUNT(*) FROM friendships f JOIN users u ON u.id = f.user_high_id WHERE f.user_low_id = ? AND f.status = ? AND u.status = ? AND u.role = ?) + (SELECT COUNT(*) FROM friendships f JOIN users u ON u.id = f.user_low_id WHERE f.user_high_id = ? AND f.status = ? AND u.status = ? AND u.role = ?))`,
			args:  []any{alice.ID, FriendshipStatusAccepted, UserStatusActive, RoleStudent, alice.ID, FriendshipStatusAccepted, UserStatusActive, RoleStudent},
			want:  "USING COVERING INDEX idx_friendships_low_status_req_high",
		},
		{
			name:  "count_friend_pair_limits_high_covering",
			query: `EXPLAIN QUERY PLAN SELECT COUNT(*) FROM friendships f JOIN users u ON u.id = f.user_low_id WHERE f.user_high_id = ? AND f.status = ? AND f.requester_id != ? AND u.status = ? AND u.role = ?`,
			args:  []any{bob.ID, FriendshipStatusPending, bob.ID, UserStatusActive, RoleStudent},
			want:  "USING COVERING INDEX idx_friendships_high_status_req_low",
		},
		{
			name:  "lookup_friend_by_code_with_pair",
			query: `EXPLAIN QUERY PLAN SELECT u.id, u.username, u.name, u.friend_code, f.id, f.requester_id, f.status FROM users u LEFT JOIN friendships f ON f.user_low_id = CASE WHEN ? < u.id THEN ? ELSE u.id END AND f.user_high_id = CASE WHEN ? < u.id THEN u.id ELSE ? END WHERE u.friend_code IS NOT NULL AND u.friend_code = ? AND u.status = ? AND u.role = ?`,
			args:  []any{alice.ID, alice.ID, alice.ID, alice.ID, bob.FriendCode, UserStatusActive, RoleStudent},
			want:  "idx_users_friend_code",
		},
	} {
		rows, planErr := st.readerDB().QueryContext(ctx, tc.query, tc.args...)
		if planErr != nil {
			t.Fatalf("%s explain: %v", tc.name, planErr)
		}
		var details []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if scanErr := rows.Scan(&id, &parent, &notused, &detail); scanErr != nil {
				t.Fatal(scanErr)
			}
			details = append(details, detail)
		}
		_ = rows.Close()
		plan := strings.Join(details, " | ")
		t.Logf("%s plan: %s", tc.name, plan)
		if !strings.Contains(plan, tc.want) || strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("%s query plan = %q, want %q without TEMP B-TREE", tc.name, plan, tc.want)
		}
		if tc.name == "reactions_batch_covering" {
			jsonIdx := strings.Index(plan, "SCAN j VIRTUAL TABLE")
			reactIdx := strings.Index(plan, "SEARCH r USING COVERING INDEX idx_friend_message_reactions_friendship_msg")
			if jsonIdx < 0 || reactIdx < 0 || jsonIdx > reactIdx {
				t.Fatalf("reactions_batch_covering join order inverted: %q", plan)
			}
		}
	}

	peerFromMiss, err := st.LookupAcceptedFriendshipPeer(ctx, alice, ab.FriendshipID)
	if err != nil || peerFromMiss != bob.ID {
		t.Fatalf("LookupAcceptedFriendshipPeer miss = (%q, %v), want (%q, nil)", peerFromMiss, err, bob.ID)
	}
	peerFromHit, err := st.LookupAcceptedFriendshipPeer(ctx, bob, ab.FriendshipID)
	if err != nil || peerFromHit != alice.ID {
		t.Fatalf("LookupAcceptedFriendshipPeer hit = (%q, %v), want (%q, nil)", peerFromHit, err, alice.ID)
	}
	if _, err := st.LookupAcceptedFriendshipPeer(ctx, charlie, ab.FriendshipID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-member cached LookupAcceptedFriendshipPeer err = %v, want ErrNotFound", err)
	}

	if err := st.DeleteFriendship(ctx, alice, ab.FriendshipID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupAcceptedFriendshipPeer(ctx, alice, ab.FriendshipID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted friendship LookupAcceptedFriendshipPeer err = %v, want ErrNotFound", err)
	}
	var remainingReactions int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM friend_message_reactions WHERE friendship_id = ?`, ab.FriendshipID).Scan(&remainingReactions); err != nil {
		t.Fatal(err)
	}
	if remainingReactions != 0 {
		t.Fatalf("expected cascade delete of reactions, found %d", remainingReactions)
	}

	if _, err := st.LookupAcceptedFriendshipPeer(ctx, charlie, cd.FriendshipID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetUserDisabled(ctx, dave.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupAcceptedFriendshipPeer(ctx, charlie, cd.FriendshipID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled peer LookupAcceptedFriendshipPeer err = %v, want ErrNotFound", err)
	}

	if _, err := st.LookupFriendByCode(ctx, charlie, dave.FriendCode); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled LookupFriendByCode err = %v, want ErrNotFound", err)
	}

	if _, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode); err != nil {
		t.Fatalf("warm LookupFriendByCode error = %v", err)
	}
	if _, err := st.ListFriends(ctx, alice); err != nil {
		t.Fatal(err)
	}
	fastLookup, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode)
	if err != nil || fastLookup.Relation != FriendRelationNone || fastLookup.FriendCode != bob.FriendCode {
		t.Fatalf("warm cached LookupFriendByCode = %+v err=%v, want none", fastLookup, err)
	}

	freshStu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "fresh.cp",
		Password:   "password123",
		Name:       "Fresh",
	})
	if err != nil {
		t.Fatal(err)
	}
	freshLookup, err := st.LookupFriendByCode(ctx, alice, freshStu.FriendCode)
	if err != nil || freshLookup.FriendCode != freshStu.FriendCode || freshLookup.Relation != FriendRelationNone {
		t.Fatalf("newly registered LookupFriendByCode = %+v err=%v", freshLookup, err)
	}

	ab2Req, _, err := st.SendFriendRequest(ctx, alice, freshStu.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	ab2, err := st.AcceptFriendRequest(ctx, freshStu, ab2Req.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}
	mFirst, err := st.SendFriendMessage(ctx, alice, ab2.FriendshipID, "First cached message")
	if err != nil {
		t.Fatal(err)
	}
	warmDefault, err := st.ListFriendMessages(ctx, freshStu, ab2.FriendshipID, defaultFriendMessagesLimit)
	if err != nil || len(warmDefault.Messages) != 1 || warmDefault.Messages[0].ID != mFirst.ID {
		t.Fatalf("warm default friend messages = %+v err=%v", warmDefault, err)
	}
	shortHit, err := st.ListFriendMessagesPage(ctx, freshStu, ab2.FriendshipID, FriendMessagesQuery{
		Limit:   50,
		AfterID: mFirst.ID,
	})
	if err != nil || shortHit.HasMore || len(shortHit.Messages) != 0 || shortHit.Friendship.LastMessageBody != "First cached message" {
		t.Fatalf("after_id short-circuit = %+v err=%v", shortHit, err)
	}
	mSecond, err := st.SendFriendMessage(ctx, alice, ab2.FriendshipID, "Second message")
	if err != nil {
		t.Fatal(err)
	}
	afterSend, err := st.ListFriendMessagesPage(ctx, freshStu, ab2.FriendshipID, FriendMessagesQuery{
		Limit:   50,
		AfterID: mFirst.ID,
	})
	if err != nil || len(afterSend.Messages) != 1 || afterSend.Messages[0].ID != mSecond.ID {
		t.Fatalf("after_id after new message = %+v err=%v", afterSend, err)
	}
}

func TestFriendPairCacheColdFriendsListInvalidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT PairCache", SchoolLevelTHPT, 240, 1440, "PAIRC001", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "pair_alice",
		Password:   "secret123",
		Name:       "Alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "pair_bob",
		Password:   "secret123",
		Name:       "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode)
	if err != nil || res.Relation != FriendRelationNone || res.FriendshipID != "" {
		t.Fatalf("cold lookup = %+v err=%v, want relation=none", res, err)
	}
	lowID, highID := canonicalUserPair(alice.ID, bob.ID)
	snapExt, ok := st.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
	if !ok {
		t.Fatal("expected cacheable stamp")
	}
	pairEntry, pairHit := st.readCache.getFriendPair(
		friendPairKey{lowID: lowID, highID: highID},
		snapExt,
		st.friendGen.Load(),
		st.readCache.getUserFriendVer(lowID),
		st.readCache.getUserFriendVer(highID),
	)
	if !pairHit || pairEntry.exists {
		t.Fatalf("expected cached negative friend pair entry, got hit=%v entry=%+v", pairHit, pairEntry)
	}

	res2, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode)
	if err != nil || res2.Relation != FriendRelationNone {
		t.Fatalf("warm pair lookup = %+v err=%v, want relation=none", res2, err)
	}

	req, err := st.SendFriendRequestWithMeta(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	outRes, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode)
	if err != nil || outRes.Relation != FriendRelationOutgoingPending || outRes.FriendshipID != req.Entry.FriendshipID {
		t.Fatalf("after send alice lookup = %+v err=%v, want outgoing_pending", outRes, err)
	}
	inRes, err := st.LookupFriendByCode(ctx, bob, alice.FriendCode)
	if err != nil || inRes.Relation != FriendRelationIncomingPending || inRes.FriendshipID != req.Entry.FriendshipID {
		t.Fatalf("after send bob lookup = %+v err=%v, want incoming_pending", inRes, err)
	}

	if _, err := st.AcceptFriendRequestWithMeta(ctx, bob, req.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	accRes, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode)
	if err != nil || accRes.Relation != FriendRelationFriends || accRes.FriendshipID != req.Entry.FriendshipID {
		t.Fatalf("after accept lookup = %+v err=%v, want friends", accRes, err)
	}

	if err := st.DeleteFriendship(ctx, alice, req.Entry.FriendshipID); err != nil {
		t.Fatal(err)
	}
	delRes, err := st.LookupFriendByCode(ctx, bob, alice.FriendCode)
	if err != nil || delRes.Relation != FriendRelationNone || delRes.FriendshipID != "" {
		t.Fatalf("after delete lookup = %+v err=%v, want none", delRes, err)
	}

	if _, err := st.SetUserDisabled(ctx, bob.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupFriendByCode(ctx, alice, bob.FriendCode); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after disable lookup err = %v, want ErrNotFound", err)
	}
}

func TestFriendMessageRecallWindowPreviewReactionsAndCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, inv, err := st.CreateSchool(ctx, "THPT Recall", SchoolLevelTHPT, 240, 1440, "RECALL01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	counselor, err := st.CreateStaffUser(ctx, "cns.recall", "Counselor", "secret123", RoleCounselor, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "alice.recall",
		Password:   "secret123",
		Name:       "Alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "bob.recall",
		Password:   "secret123",
		Name:       "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	charlie, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "charlie.recall",
		Password:   "secret123",
		Name:       "Charlie",
	})
	if err != nil {
		t.Fatal(err)
	}

	pending, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecallFriendMessageWithMeta(ctx, alice, pending.FriendshipID, "fmsg_none"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("pending friendship recall err = %v, want ErrForbidden", err)
	}
	ab, err := st.AcceptFriendRequest(ctx, bob, pending.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}

	msg1, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "Tin đầu tiên")
	if err != nil {
		t.Fatal(err)
	}
	msg2, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, "Tin của Bob")
	if err != nil {
		t.Fatal(err)
	}
	msg3, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "Tin mới nhất cần thu hồi")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, alice, ab.FriendshipID, msg3.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, bob, ab.FriendshipID, msg3.ID, "\u2764\ufe0f"); err != nil {
		t.Fatal(err)
	}

	if _, err := st.ListFriends(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ListFriends(ctx, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ListFriendMessages(ctx, bob, ab.FriendshipID, defaultFriendMessagesLimit); err != nil {
		t.Fatal(err)
	}

	if _, err := st.RecallFriendMessageWithMeta(ctx, counselor, ab.FriendshipID, msg3.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("counselor recall err = %v, want ErrForbidden", err)
	}
	if _, err := st.RecallFriendMessageWithMeta(ctx, charlie, ab.FriendshipID, msg3.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider recall err = %v, want ErrNotFound", err)
	}
	if _, err := st.RecallFriendMessageWithMeta(ctx, bob, ab.FriendshipID, msg3.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("peer recall err = %v, want ErrForbidden", err)
	}
	if _, err := st.RecallFriendMessageWithMeta(ctx, alice, ab.FriendshipID, "fmsg_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing message recall err = %v, want ErrNotFound", err)
	}

	mut, err := st.RecallFriendMessageWithMeta(ctx, alice, ab.FriendshipID, msg3.ID)
	if err != nil {
		t.Fatalf("RecallFriendMessageWithMeta(msg3) error = %v", err)
	}
	if !mut.IsLatestMessage || mut.AlreadyRecalled || mut.PeerUserID != bob.ID {
		t.Fatalf("unexpected recall meta: %+v", mut)
	}
	if !mut.Message.Recalled || mut.Message.Body != "" || mut.Message.RecalledAt == "" || len(mut.Message.Reactions) != 0 {
		t.Fatalf("unexpected recalled message: %+v", mut.Message)
	}
	if mut.PeerMessage.IsMine || !mut.PeerMessage.Recalled || mut.PeerMessage.Body != "" {
		t.Fatalf("unexpected peer recalled message: %+v", mut.PeerMessage)
	}

	var storedBody, storedRecalledAt string
	if err := st.DB().QueryRowContext(ctx, `SELECT body, recalled_at FROM friend_messages WHERE id = ?`, msg3.ID).Scan(&storedBody, &storedRecalledAt); err != nil {
		t.Fatal(err)
	}
	if storedBody != "" || storedRecalledAt != mut.Message.RecalledAt {
		t.Fatalf("db row after recall = (body=%q, recalled_at=%q), want ('', %q)", storedBody, storedRecalledAt, mut.Message.RecalledAt)
	}
	var remainingReactions int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM friend_message_reactions WHERE message_id = ?`, msg3.ID).Scan(&remainingReactions); err != nil {
		t.Fatal(err)
	}
	if remainingReactions != 0 {
		t.Fatalf("expected 0 reactions after recall, got %d", remainingReactions)
	}

	bobPage, err := st.ListFriendMessages(ctx, bob, ab.FriendshipID, defaultFriendMessagesLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !bobPage.Friendship.LastMessageRecalled || bobPage.Friendship.LastMessageBody != "" || bobPage.Friendship.LastMessageAt != msg3.CreatedAt {
		t.Fatalf("unexpected page friendship preview after recall: %+v", bobPage.Friendship)
	}
	gotMsg3 := bobPage.Messages[len(bobPage.Messages)-1]
	if gotMsg3.ID != msg3.ID || !gotMsg3.Recalled || gotMsg3.Body != "" || gotMsg3.RecalledAt != mut.Message.RecalledAt || len(gotMsg3.Reactions) != 0 {
		t.Fatalf("unexpected listed recalled message: %+v", gotMsg3)
	}

	for _, actor := range []User{alice, bob} {
		list, listErr := st.ListFriends(ctx, actor)
		if listErr != nil {
			t.Fatal(listErr)
		}
		if len(list) != 1 || !list[0].LastMessageRecalled || list[0].LastMessageBody != "" || list[0].LastMessageAt != msg3.CreatedAt {
			t.Fatalf("ListFriends(%s) after latest recall = %+v", actor.Username, list)
		}
	}

	if _, _, _, err := st.ToggleFriendMessageReaction(ctx, bob, ab.FriendshipID, msg3.ID, "👍"); !errors.Is(err, ErrConflict) {
		t.Fatalf("react to recalled message err = %v, want ErrConflict", err)
	}

	mutRepeat, err := st.RecallFriendMessageWithMeta(ctx, alice, ab.FriendshipID, msg3.ID)
	if err != nil {
		t.Fatalf("idempotent recall error = %v", err)
	}
	if !mutRepeat.AlreadyRecalled || mutRepeat.Message.RecalledAt != mut.Message.RecalledAt {
		t.Fatalf("unexpected repeat recall meta: %+v", mutRepeat)
	}

	msg4, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, "Tin tiếp theo")
	if err != nil {
		t.Fatal(err)
	}
	aliceAfterNew, err := st.ListFriends(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	if len(aliceAfterNew) != 1 || aliceAfterNew[0].LastMessageRecalled || aliceAfterNew[0].LastMessageBody != msg4.Body {
		t.Fatalf("expected new message to clear last_message_recalled, got %+v", aliceAfterNew)
	}

	olderMut, err := st.RecallFriendMessageWithMeta(ctx, alice, ab.FriendshipID, msg1.ID)
	if err != nil {
		t.Fatalf("recall older msg1 error = %v", err)
	}
	if olderMut.IsLatestMessage {
		t.Fatalf("older msg1 recall must not set IsLatestMessage: %+v", olderMut)
	}
	bobAfterOlder, err := st.ListFriends(ctx, bob)
	if err != nil {
		t.Fatal(err)
	}
	if len(bobAfterOlder) != 1 || bobAfterOlder[0].LastMessageRecalled || bobAfterOlder[0].LastMessageBody != msg4.Body {
		t.Fatalf("recalling older message must preserve latest preview, got %+v", bobAfterOlder)
	}

	expiredCreatedAt := FormatTime(time.Now().UTC().Add(-(FriendMessageRecallWindow + time.Second)))
	if _, err := st.DB().ExecContext(ctx, `UPDATE friend_messages SET created_at = ? WHERE id = ?`, expiredCreatedAt, msg2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecallFriendMessageWithMeta(ctx, bob, ab.FriendshipID, msg2.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("expired recall window err = %v, want ErrValidation", err)
	}
}

func TestSendFriendMessageCrossMessageProfanityAndRecallIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT CrossMsg", SchoolLevelTHPT, 0, 0, "CMSG01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "alice.cm", Password: "password123", Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "bob.cm", Password: "password123", Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	charlie, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "charlie.cm", Password: "password123", Name: "Charlie"})
	if err != nil {
		t.Fatal(err)
	}

	abReq, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	ab, err := st.AcceptFriendRequest(ctx, bob, abReq.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}
	acReq, _, err := st.SendFriendRequest(ctx, alice, charlie.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	ac, err := st.AcceptFriendRequest(ctx, charlie, acReq.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "\u200B\u2800"); !errors.Is(err, ErrValidation) {
		t.Fatalf("visually blank body err = %v, want ErrValidation", err)
	}

	for _, part := range []string{"c", "á", "i", "l"} {
		if _, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, part); err != nil {
			t.Fatalf("send fragment %q: %v", part, err)
		}
	}
	if _, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, "sao thế"); err != nil {
		t.Fatalf("peer interleave failed: %v", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "ồ"); err != nil {
		t.Fatalf("send fragment ồ: %v", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, ab.FriendshipID, "n"); !errors.Is(err, ErrMessageProfanity) {
		t.Fatalf("expected split c-a-i-l-o-n to fail with ErrMessageProfanity, got %v", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, ac.FriendshipID, "n"); err != nil {
		t.Fatalf("other friendship must stay isolated, got %v", err)
	}

	firstFrag, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, "đ")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, "ị"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecallFriendMessageWithMeta(ctx, bob, ab.FriendshipID, firstFrag.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, "t"); err != nil {
		t.Fatalf("expected t after recalled đ to succeed, got %v", err)
	}

	if _, err := st.SendFriendMessage(ctx, charlie, ac.FriendshipID, "bạn là"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendFriendMessage(ctx, charlie, ac.FriendshipID, "con"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendFriendMessage(ctx, charlie, ac.FriendshipID, "chó"); !errors.Is(err, ErrMessageProfanity) {
		t.Fatalf("expected split phrase to fail with ErrMessageProfanity, got %v", err)
	}

	for _, benign := range []string{"Quê mình ở miền Bắc", "kỳ này thi cuối kỳ khó quá", "tôi đi", "ck", "a", "b", "c", "a", "c"} {
		if _, err := st.SendFriendMessage(ctx, bob, ab.FriendshipID, benign); err != nil {
			t.Fatalf("unexpected error for benign sequence %q: %v", benign, err)
		}
	}
}

func TestSendFriendMessageCrossMessageProfanityPeerFlood(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT PeerFlood", SchoolLevelTHPT, 0, 0, "PFLD01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "alice.pf", Password: "password123", Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := st.RegisterStudent(ctx, RegisterStudentInput{InviteCode: inv.Code, Username: "bob.pf", Password: "password123", Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	req, _, err := st.SendFriendRequest(ctx, alice, bob.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	friendship, err := st.AcceptFriendRequest(ctx, bob, req.FriendshipID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.SendFriendMessage(ctx, alice, friendship.FriendshipID, "c"); err != nil {
		t.Fatalf("send first fragment: %v", err)
	}
	if _, err := st.SendFriendMessage(ctx, alice, friendship.FriendshipID, "b"); err != nil {
		t.Fatalf("send second fragment: %v", err)
	}

	baseTime := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for messageIndex := range 70 {
			createdAt := FormatTime(baseTime.Add(time.Duration(messageIndex+1) * time.Millisecond))
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO friend_messages (id, friendship_id, sender_id, body, created_at)
				 VALUES (?, ?, ?, ?, ?)`,
				fmt.Sprintf("fmsg_flood_%03d", messageIndex),
				friendship.FriendshipID,
				bob.ID,
				"ừ nhé",
				createdAt,
			); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.SendFriendMessage(ctx, alice, friendship.FriendshipID, "m"); !errors.Is(err, ErrMessageProfanity) {
		t.Fatalf("expected split c-b-m after 70 peer messages to fail with ErrMessageProfanity, got %v", err)
	}
}

func TestFriendsListBytesAndScopedVersionOverflow(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	entries := []FriendEntry{
		{FriendshipID: "f1", FriendCode: "F1", DisplayName: "Alice", Status: FriendshipStatusAccepted},
		{FriendshipID: "f2", FriendCode: "F2", DisplayName: "Bob", Status: FriendshipStatusAccepted},
	}
	for i := 0; i < 16; i++ {
		uid := fmt.Sprintf("stu_%d", i)
		ver := rc.getUserFriendVer(uid)
		rc.putFriendsList(uid, 1, 1, 1, ver, entries, nil)
	}
	initialBytes := rc.friendsListBytes.Load()
	if initialBytes <= 0 {
		t.Fatalf("expected positive friendsListBytes, got %d", initialBytes)
	}
	for i := 0; i < 16; i++ {
		rc.bumpUserFriendVersions(fmt.Sprintf("stu_%d", i))
	}
	for i := 0; i < 16; i++ {
		uid := fmt.Sprintf("stu_%d", i)
		if _, _, ok := rc.getFriendsListAndVer(uid, 1, 1, 1); ok {
			t.Fatalf("expected %s cache miss immediately after version bump", uid)
		}
	}
	rc.putFriendsList("stu_new", 2, 1, 1, rc.getUserFriendVer("stu_new"), entries, nil)
	if rc.friendsListCount.Load() != 1 || rc.friendsListBytes.Load() >= initialBytes {
		t.Fatalf("expected stale friends list reclaimed, got count=%d bytes=%d initial=%d", rc.friendsListCount.Load(), rc.friendsListBytes.Load(), initialBytes)
	}

	var svm scopedVersionMap
	for i := 0; i < 8; i++ {
		svm.bump(fmt.Sprintf("hot_%d", i))
	}
	hot0Before := svm.get("hot_0")
	for i := 0; i < 64; i++ {
		svm.bump(fmt.Sprintf("cold_%d", i))
	}
	if svm.get("hot_0") != hot0Before || svm.get("cold_0") == 0 {
		t.Fatalf("expected hot key isolated and cold striped tracked, hot0=%d cold0=%d", svm.get("hot_0"), svm.get("cold_0"))
	}
}

func TestFriendshipMsgVersionNoGlobalFlushPast4096(t *testing.T) {
	t.Parallel()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	friendGenBefore := st.friendGen.Load()
	extGen := st.externalGen.Load()
	authGen := st.authGen.Load()

	hotKey := friendMessagesCacheKey{
		actorID:      "stu_hot_actor",
		friendshipID: "frd_hot_pinned",
		limit:        50,
	}
	hotVerBefore := st.readCache.getFriendshipMsgVer(hotKey.friendshipID)
	st.readCache.putFriendMessages(hotKey, extGen, authGen, friendGenBefore, hotVerBefore, FriendMessagesResult{
		Friendship: FriendEntry{FriendshipID: hotKey.friendshipID, Status: FriendshipStatusAccepted},
		Messages:   []FriendMessage{{ID: "msg_1", FriendshipID: hotKey.friendshipID, Body: "hello"}},
	}, nil)

	if _, _, ok := st.readCache.getFriendMessagesAndVer(hotKey, extGen, authGen, friendGenBefore); !ok {
		t.Fatal("expected initial cache hit for hot friendship messages")
	}

	const totalBumps = 6000
	for i := 0; i < totalBumps; i++ {
		st.readCache.bumpFriendshipMsgVersion(fmt.Sprintf("frd_cold_%d", i))
	}

	if got := st.friendGen.Load(); got != friendGenBefore {
		t.Fatalf("bumpFriendshipMsgVersion caused global friendGen flush: got=%d want=%d", got, friendGenBefore)
	}
	if st.readCache.getFriendshipMsgVer("frd_cold_0") == 0 || st.readCache.getFriendshipMsgVer("frd_cold_5999") == 0 {
		t.Fatal("expected bumped cold friendship versions to be non-zero")
	}

	staleKey := friendMessagesCacheKey{
		actorID:      "stu_stale_actor",
		friendshipID: "frd_stale_check",
		limit:        50,
	}
	staleVer := st.readCache.getFriendshipMsgVer(staleKey.friendshipID)
	st.readCache.bumpFriendshipMsgVersion(staleKey.friendshipID)
	st.readCache.putFriendMessages(staleKey, extGen, authGen, friendGenBefore, staleVer, FriendMessagesResult{
		Friendship: FriendEntry{FriendshipID: staleKey.friendshipID, Status: FriendshipStatusAccepted},
		Messages:   []FriendMessage{{ID: "msg_old", FriendshipID: staleKey.friendshipID, Body: "stale"}},
	}, nil)
	if _, _, ok := st.readCache.getFriendMessagesAndVer(staleKey, extGen, authGen, friendGenBefore); ok {
		t.Fatal("putFriendMessages cached stale msgVer after concurrent bumpFriendshipMsgVersion")
	}
}
