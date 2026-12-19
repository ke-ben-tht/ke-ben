package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPushZeroRowWriteTxDoesNotSwallowExternalCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dataDir := t.TempDir()

	storeA, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storeA.Close() })

	storeB, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storeB.Close() })

	_, inv, err := storeA.CreateSchool(ctx, "THPT PushSHM", SchoolLevelTHPT, 240, 1440, "PUSHSHM1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu1, tok1, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_shm_stu1",
		Password:   "secret123",
		Name:       "Push SHM 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu2, tok2, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_shm_stu2",
		Password:   "secret123",
		Name:       "Push SHM 2",
	})
	if err != nil {
		t.Fatal(err)
	}
	stu3, tok3, err := storeA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_shm_stu3",
		Password:   "secret123",
		Name:       "Push SHM 3",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := storeA.AuthenticateToken(ctx, tok1); err != nil {
		t.Fatal(err)
	}
	extBefore := storeA.externalGen.Load()
	if _, err := storeB.SetUserDisabled(ctx, stu1.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := storeA.DeleteWebPushSubscription(ctx, stu1.ID, "https://push.example/missing"); err != nil {
		t.Fatalf("DeleteWebPushSubscription missing error = %v", err)
	}
	if got := storeA.externalGen.Load(); got <= extBefore {
		t.Fatalf("no-op DeleteWebPushSubscription did not bump externalGen: %d -> %d", extBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateToken(tok1) = %v, want ErrInvalidCredentials", err)
	}

	if _, err := storeA.AuthenticateToken(ctx, tok2); err != nil {
		t.Fatal(err)
	}
	extBefore = storeA.externalGen.Load()
	if _, err := storeB.SetUserDisabled(ctx, stu2.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := storeA.DeleteWebPushEndpoint(ctx, "https://push.example/missing-endpoint"); err != nil {
		t.Fatalf("DeleteWebPushEndpoint missing error = %v", err)
	}
	if got := storeA.externalGen.Load(); got <= extBefore {
		t.Fatalf("no-op DeleteWebPushEndpoint did not bump externalGen: %d -> %d", extBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok2); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateToken(tok2) = %v, want ErrInvalidCredentials", err)
	}

	if _, err := storeA.AuthenticateToken(ctx, tok3); err != nil {
		t.Fatal(err)
	}
	extBefore = storeA.externalGen.Load()
	if _, err := storeB.SetUserDisabled(ctx, stu3.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := storeA.withWriteTx(ctx, 0, func(tx *sql.Tx) error {
		_, delErr := tx.ExecContext(ctx, `DELETE FROM web_push_subscriptions WHERE endpoint = ?`, "https://push.example/zero-domain-missing")
		return delErr
	}); err != nil {
		t.Fatalf("0-row withWriteTx(0) error = %v", err)
	}
	if got := storeA.externalGen.Load(); got <= extBefore {
		t.Fatalf("0-domain withWriteTx swallowed external commit: %d -> %d", extBefore, got)
	}
	if _, err := storeA.AuthenticateToken(ctx, tok3); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateToken(tok3) = %v, want ErrInvalidCredentials", err)
	}

	keysB, err := storeB.GetOrCreateVAPIDKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	keysA, err := storeA.GetOrCreateVAPIDKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if keysA != keysB {
		t.Fatalf("GetOrCreateVAPIDKeys mismatch: A=%+v B=%+v", keysA, keysB)
	}
	var out VAPIDKeyPair
	err = storeA.withWriteTx(ctx, 0, func(tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO web_push_vapid_keys (id, public_key, private_key, created_at) VALUES (1, 'p', 'k', ?)`,
			FormatTime(time.Now().UTC()),
		)
		if execErr != nil {
			return execErr
		}
		if scanErr := tx.QueryRowContext(
			ctx,
			`SELECT public_key, private_key FROM web_push_vapid_keys WHERE id = 1`,
		).Scan(&out.PublicKey, &out.PrivateKey); scanErr != nil {
			return scanErr
		}
		affected, affErr := res.RowsAffected()
		if affErr != nil {
			return affErr
		}
		if affected == 0 {
			return errNoOpTx
		}
		return nil
	})
	if err != nil || out != keysB {
		t.Fatalf("VAPID errNoOpTx fallback = (%+v, %v), want (%+v, nil)", out, err, keysB)
	}
}

func TestTimeFloorsBoundedAndDeletedWithCase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var bounded boundedTimeFloorMap
	for i := 0; i < maxTimeFloorEntriesPerKind+50; i++ {
		bounded.set(fmt.Sprintf("k_%d", i), scopedTimeFloor{extGen: 1, microUTC: int64(i + 1)})
	}
	if got := bounded.len(); got > maxTimeFloorEntriesPerKind {
		t.Fatalf("boundedTimeFloorMap len = %d, want <= %d", got, maxTimeFloorEntriesPerKind)
	}

	_, inv, err := st.CreateSchool(ctx, "THPT Floor", SchoolLevelTHPT, 240, 1440, "FLOOR01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "floor_stu",
		Password:   "secret123",
		Name:       "Floor Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := st.CreateCase(ctx, stu, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "Need help",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddCaseMessage(ctx, stu, created.ID, "first msg"); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.timeFloors[floorKindCaseMsg].get(created.ID); !ok {
		t.Fatal("expected floorKindCaseMsg entry after AddCaseMessage")
	}
	if _, err := st.CloseStudentCase(ctx, stu, created.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteStudentCase(ctx, stu, created.ID, created.CaseCode); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.timeFloors[floorKindCaseMsg].get(created.ID); ok {
		t.Fatal("expected floorKindCaseMsg entry to be deleted after DeleteStudentCase")
	}
	if _, ok := st.timeFloors[floorKindCaseAtt].get(created.ID); ok {
		t.Fatal("expected floorKindCaseAtt entry to be deleted after DeleteStudentCase")
	}
}

func TestRevokeUserSessionsPurgesWebPushSubscriptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	admin, err := st.CreateStaffUser(ctx, "adm_push_purge", "Admin Purge", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	_, inv, err := st.CreateSchool(ctx, "THPT PushPurge", SchoolLevelTHPT, 240, 1440, "PURGE01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_purge_stu",
		Password:   "secret123",
		Name:       "Purge Student",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscription(ctx, stu.ID, "https://push.example/dev-1", "p256dh-1", "auth-1", "ua"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ResetManagedUserPassword(ctx, admin, stu.ID, "newsecret123"); err != nil {
		t.Fatal(err)
	}
	subs, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{stu.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 0 {
		t.Fatalf("subscriptions after ResetManagedUserPassword = %d, want 0", len(subs))
	}

	if _, err := st.UpsertWebPushSubscription(ctx, stu.ID, "https://push.example/dev-2", "p256dh-2", "auth-2", "ua"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetManagedUserStatus(ctx, admin, stu.ID, UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := st.readerDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`, stu.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("web_push_subscriptions rows after disable = %d, want 0", count)
	}
}

func TestAdminUsersCacheScopedKeyNoCollision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	globalAdmin, err := st.CreateStaffUser(ctx, "adm_glob_col", "Global", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	sch1, _, err := st.CreateSchool(ctx, "THPT Col 1", SchoolLevelTHPT, 240, 1440, "COL001", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	sch2, _, err := st.CreateSchool(ctx, "THPT Col 2", SchoolLevelTHPT, 240, 1440, "COL002", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	scopedAdmin, err := st.CreateStaffUser(ctx, "adm_scoped_col", "Scoped", "secret123", RoleAdmin, sch1.ID)
	if err != nil {
		t.Fatal(err)
	}
	cns, err := st.CreateManagedUser(ctx, globalAdmin, CreateManagedUserInput{
		Username:  "cns_col_1",
		Name:      "Counselor Col",
		Password:  "secret123",
		Role:      RoleCounselor,
		SchoolIDs: []string{sch1.ID, sch2.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	collidingFilter := sch1.ID + "\x00scoped"
	globalEmpty, err := st.ListManagedUsersFiltered(ctx, globalAdmin, collidingFilter, RoleCounselor)
	if err != nil {
		t.Fatal(err)
	}
	if len(globalEmpty) != 0 {
		t.Fatalf("global admin with sentinel school filter got %d rows, want 0", len(globalEmpty))
	}

	scopedList, err := st.ListManagedUsersFiltered(ctx, scopedAdmin, "", RoleCounselor)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopedList) != 1 || scopedList[0].ID != cns.ID {
		t.Fatalf("scoped admin poisoned by global admin sentinel cache key: %+v", scopedList)
	}

	globalEmptyAgain, err := st.ListManagedUsersFiltered(ctx, globalAdmin, collidingFilter, RoleCounselor)
	if err != nil {
		t.Fatal(err)
	}
	if len(globalEmptyAgain) != 0 {
		t.Fatalf("global admin received scoped admin cached users: %+v", globalEmptyAgain)
	}
}

func TestUpsertWebPushSubscriptionNeverPrunesNewRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT PushPrune", SchoolLevelTHPT, 240, 1440, "PRUNE01", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_prune_stu",
		Password:   "secret123",
		Name:       "Prune Student",
	})
	if err != nil {
		t.Fatal(err)
	}

	futureTime := "2099-01-01T00:00:00.000000Z"
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		for i := 0; i < MaxWebPushSubscriptionsPerUser; i++ {
			id := fmt.Sprintf("wpush_zzzzzzzz_%02d", i)
			endpoint := fmt.Sprintf("https://push.example/future-%02d", i)
			if _, execErr := tx.ExecContext(
				ctx,
				`INSERT INTO web_push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, created_at, updated_at)
				 VALUES (?, ?, ?, 'p256dh', 'auth', 'ua', ?, ?)`,
				id, stu.ID, endpoint, futureTime, futureTime,
			); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	newestEndpoint := "https://push.example/newly-inserted"
	saved, err := st.UpsertWebPushSubscription(ctx, stu.ID, newestEndpoint, "p256dh-new", "auth-new", "ua-new")
	if err != nil {
		t.Fatalf("UpsertWebPushSubscription failed when existing rows have future updated_at: %v", err)
	}
	if saved.Endpoint != newestEndpoint {
		t.Fatalf("saved.Endpoint = %q, want %q", saved.Endpoint, newestEndpoint)
	}

	subs, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{stu.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != MaxWebPushSubscriptionsPerUser {
		t.Fatalf("subscription count = %d, want %d", len(subs), MaxWebPushSubscriptionsPerUser)
	}
	foundNew := false
	for _, sub := range subs {
		if sub.Endpoint == newestEndpoint {
			foundNew = true
			break
		}
	}
	if !foundNew {
		t.Fatalf("newly inserted endpoint %q was pruned", newestEndpoint)
	}
}

func TestWebPushSubscriptionCountCacheAndStaffQuery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dataDir := t.TempDir()

	stA, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stA.Close() })

	stB, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stB.Close() })

	if stA.HasAnyWebPushSubscriptions(ctx) {
		t.Fatal("expected HasAnyWebPushSubscriptions=false on empty store")
	}

	sch, inv, err := stA.CreateSchool(ctx, "THPT PushFast", SchoolLevelTHPT, 240, 1440, "PFAST01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stu, _, err := stA.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "pfast_stu",
		Password:   "secret123",
		Name:       "Push Fast Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stA.UpdatePreferences(ctx, stu.ID, UserPreferences{DiscreetNotifications: true}); err != nil {
		t.Fatal(err)
	}
	c1, err := stA.CreateStaffUser(ctx, "pfast_c1", "Counselor 1", "secret123", RoleCounselor, "")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := stA.CreateStaffUser(ctx, "pfast_c2", "Counselor 2", "secret123", RoleCounselor, "")
	if err != nil {
		t.Fatal(err)
	}
	staff, err := stA.CreateStaffUser(ctx, "pfast_staff", "School Staff", "secret123", RoleSchoolStaff, sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := stA.AssignCounselorSchools(ctx, c1.ID, []string{sch.ID}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := stA.AssignCounselorSchools(ctx, c2.ID, []string{sch.ID}); err != nil {
		t.Fatal(err)
	}

	if stA.HasWebPushSubscriptionForUser(ctx, stu.ID) {
		t.Fatal("expected student push sub false before upsert")
	}
	if _, err := stA.UpsertWebPushSubscription(ctx, stu.ID, "https://push.example/stu-1", "p256-stu", "auth-stu", "ua"); err != nil {
		t.Fatal(err)
	}
	if !stA.HasAnyWebPushSubscriptions(ctx) || !stA.HasWebPushSubscriptionForUser(ctx, stu.ID) {
		t.Fatal("expected push sub true after upsert")
	}
	subs, err := stA.ListWebPushSubscriptionsForUserIDs(ctx, []string{stu.ID})
	if err != nil || len(subs) != 1 || !subs[0].Prefs.DiscreetNotifications {
		t.Fatalf("ListWebPushSubscriptionsForUserIDs = (%+v, %v), want 1 sub with DiscreetNotifications=true", subs, err)
	}

	if err := stA.DeleteWebPushSubscription(ctx, stu.ID, "https://push.example/stu-1"); err != nil {
		t.Fatal(err)
	}
	if stA.HasAnyWebPushSubscriptions(ctx) || stA.HasWebPushSubscriptionForUser(ctx, stu.ID) {
		t.Fatal("expected push sub false after delete")
	}

	if _, err := stA.UpsertWebPushSubscription(ctx, stu.ID, "https://push.example/stu-2", "p256-stu2", "auth-stu2", "ua"); err != nil {
		t.Fatal(err)
	}
	if _, err := stA.SetUserDisabled(ctx, stu.ID, true); err != nil {
		t.Fatal(err)
	}
	if stA.HasAnyWebPushSubscriptions(ctx) || stA.HasWebPushSubscriptionForUser(ctx, stu.ID) {
		t.Fatal("expected push sub false after SetUserDisabled")
	}

	if _, err := stB.UpsertWebPushSubscription(ctx, c1.ID, "https://push.example/c1", "p256-c1", "auth-c1", "ua"); err != nil {
		t.Fatal(err)
	}
	if !stA.HasAnyWebPushSubscriptions(ctx) || !stA.HasWebPushSubscriptionForUser(ctx, c1.ID) {
		t.Fatal("expected storeA to reconcile external storeB push sub insert")
	}

	if err := stA.WithWriteTx(ctx, func(tx *sql.Tx) error {
		nowStr := FormatTime(time.Now().UTC())
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO web_push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, created_at, updated_at)
			 VALUES ('wpush_c2', ?, 'https://push.example/c2', 'p256-c2', 'auth-c2', 'ua', ?, ?),
			        ('wpush_st', ?, 'https://push.example/staff', 'p256-st', 'auth-st', 'ua', ?, ?)`,
			c2.ID, nowStr, nowStr, staff.ID, nowStr, nowStr,
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	if !stA.HasWebPushSubscriptionForUser(ctx, c2.ID) || !stA.HasWebPushSubscriptionForUser(ctx, staff.ID) {
		t.Fatal("expected storeA to reconcile WithWriteTx push sub inserts")
	}

	assignedSubs, err := stA.ListCaseStaffWebPushSubscriptions(ctx, sch.ID, c1.ID, false)
	if err != nil || len(assignedSubs) != 1 || assignedSubs[0].UserID != c1.ID {
		t.Fatalf("assigned fused subs = (%+v, %v), want only c1", assignedSubs, err)
	}
	unassignedSubs, err := stA.ListCaseStaffWebPushSubscriptions(ctx, sch.ID, "", false)
	if err != nil || len(unassignedSubs) != 2 {
		t.Fatalf("unassigned fused subs = (%+v, %v), want 2 counselors", unassignedSubs, err)
	}
	escalatedSubs, err := stA.ListCaseStaffWebPushSubscriptions(ctx, sch.ID, "", true)
	if err != nil || len(escalatedSubs) != 3 {
		t.Fatalf("escalated fused subs = (%+v, %v), want 2 counselors + 1 school_staff", escalatedSubs, err)
	}
}

func TestSensitiveMediaZeroDiskInvariants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT ZeroDisk", SchoolLevelTHPT, 240, 1440, "ZDISK01", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "zdisk_student",
		Password:   "secret123",
		Name:       "Student",
	})
	if err != nil {
		t.Fatal(err)
	}

	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	pngSum := sha256.Sum256(pngBytes)
	pngHash := hex.EncodeToString(pngSum[:])

	assertNoEvidenceDir := func(label, targetCaseID string) {
		t.Helper()
		if _, statErr := os.Stat(filepath.Join(dataDir, "evidence", targetCaseID)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("%s: expected zero evidence directory on disk, stat err = %v", label, statErr)
		}
	}

	lookbackCase, err := st.CreateCase(ctx, student, CreateCaseInput{
		Category:    CategoryCyberbullying,
		Description: "em cần tư vấn",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddCaseMessage(ctx, student, lookbackCase.ID, "bạn ấy chụp lén ảnh nóng của em"); err != nil {
		t.Fatal(err)
	}
	for msgIdx := range caseMsgCrisisLookback + 2 {
		if _, _, err := st.AddCaseMessage(ctx, student, lookbackCase.ID, fmt.Sprintf("tin nhắn bình thường %d", msgIdx)); err != nil {
			t.Fatal(err)
		}
	}
	lookbackPreflight, err := st.PreflightStudentCaseAttachment(ctx, student, lookbackCase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !lookbackPreflight.HasSensitiveMedia {
		t.Fatal("expected preflight HasSensitiveMedia=true after lookback truncation")
	}
	lookbackAtt, lookbackUpd, _, err := st.AddCaseAttachmentWithEscalation(ctx, student, lookbackCase.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  pngBytes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !lookbackAtt.SensitiveUnder18 || lookbackAtt.FilePath != "" || lookbackUpd.Lane != LaneRed {
		t.Fatalf("lookback truncation bypassed zero-disk invariant: att=%+v case=%+v", lookbackAtt, lookbackUpd)
	}
	assertNoEvidenceDir("lookback_truncation", lookbackCase.ID)

	priorAttCase, err := st.CreateCase(ctx, student, CreateCaseInput{
		Category:    CategoryOther,
		Description: "em gửi phản ánh",
	})
	if err != nil {
		t.Fatal(err)
	}
	firstSensAtt, _, err := st.AddCaseAttachment(ctx, student, priorAttCase.ID, AddAttachmentInput{
		MIMEType:         "image/png",
		Content:          pngBytes,
		SensitiveUnder18: true,
	})
	if err != nil || !firstSensAtt.SensitiveUnder18 || firstSensAtt.FilePath != "" {
		t.Fatalf("first sensitive attachment = (%+v, %v)", firstSensAtt, err)
	}
	secondAtt, _, err := st.AddCaseAttachment(ctx, student, priorAttCase.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  pngBytes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !secondAtt.SensitiveUnder18 || secondAtt.FilePath != "" {
		t.Fatalf("prior sensitive_under_18=1 attachment failed to protect subsequent upload: %+v", secondAtt)
	}
	assertNoEvidenceDir("prior_sensitive_attachment", priorAttCase.ID)

	toctouCase, err := st.CreateCase(ctx, student, CreateCaseInput{
		Category:    CategoryOther,
		Description: "em muốn trao đổi thêm",
	})
	if err != nil {
		t.Fatal(err)
	}
	stalePreflight, err := st.PreflightStudentCaseAttachment(ctx, student, toctouCase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stalePreflight.HasSensitiveMedia {
		t.Fatal("expected initial preflight HasSensitiveMedia=false")
	}
	if _, _, err := st.AddCaseMessage(ctx, student, toctouCase.ID, "bạn ấy giữ ảnh nhạy cảm của em"); err != nil {
		t.Fatal(err)
	}
	toctouAtt, toctouUpd, escalated, err := st.AddCaseAttachmentWithPreflight(ctx, student, toctouCase.ID, AddAttachmentInput{
		MIMEType: "image/png",
		Streamed: &StreamedAttachmentContent{
			Size:       int64(len(pngBytes)),
			SHA256Hash: pngHash,
			SniffHead:  pngBytes,
			Inline:     pngBytes,
		},
	}, &stalePreflight)
	if err != nil {
		t.Fatal(err)
	}
	if !toctouAtt.SensitiveUnder18 || toctouAtt.FilePath != "" || !escalated || toctouUpd.Lane != LaneRed {
		t.Fatalf("concurrent message TOCTOU bypassed zero-disk invariant: att=%+v case=%+v esc=%v", toctouAtt, toctouUpd, escalated)
	}
	assertNoEvidenceDir("concurrent_message_toctou", toctouCase.ID)

	rawDescCaseID := "cas_raw_desc_intimate"
	nowStr := FormatTime(time.Now().UTC())
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO cases (id, case_code, school_id, reporter_id, reporter_anon_code, category, lane, status, description, has_sensitive_media, created_at, updated_at)
			 VALUES (?, 'KB-RAWINT', ?, ?, ?, 'other', 'yellow', 'new', 'bạn ấy chụp ảnh nóng của em', 0, ?, ?)`,
			rawDescCaseID, student.SchoolID, student.ID, student.AnonCode, nowStr, nowStr,
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}
	rawDescAtt, _, err := st.AddCaseAttachment(ctx, student, rawDescCaseID, AddAttachmentInput{
		MIMEType: "image/png",
		Content:  pngBytes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rawDescAtt.SensitiveUnder18 || rawDescAtt.FilePath != "" {
		t.Fatalf("direct AddCaseAttachment must enforce description intimate-media check: %+v", rawDescAtt)
	}
	assertNoEvidenceDir("direct_description_check", rawDescCaseID)
}

func TestWebPushSessionCleanupOnLogoutAndExpiry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT PushSess", SchoolLevelTHPT, 240, 1440, "PUSHSES1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	student, token1, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "push_sess_stu",
		Password:   "secret123",
		Name:       "Push Student",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, token2, err := st.Login(ctx, "push_sess_stu", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	expiringHash := HashToken("expired-session-token")
	now := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
			 VALUES (?, ?, ?, NULL, ?)`,
			expiringHash,
			student.ID,
			FormatTime(now.Add(time.Hour)),
			FormatTime(now.Add(-48*time.Hour)),
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, student.ID, "https://push.example/s1", "p256-1", "auth-1", "ua", HashToken(token1)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, student.ID, "https://push.example/s2", "p256-2", "auth-2", "ua", HashToken(token2)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(ctx, student.ID, "https://push.example/expired", "p256-exp", "auth-exp", "ua", expiringHash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(ctx, student.ID, "https://push.example/legacy", "p256-leg", "auth-leg", "ua"); err != nil {
		t.Fatal(err)
	}

	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`UPDATE sessions SET expires_at = ? WHERE token_hash = ?`,
			FormatTime(now.Add(-2*time.Hour)),
			expiringHash,
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	if err := st.Logout(ctx, token1); err != nil {
		t.Fatal(err)
	}
	subsAfterLogout1, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{student.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(subsAfterLogout1) != 2 {
		t.Fatalf("subs after Logout(token1) and expiry = %d, want 2", len(subsAfterLogout1))
	}
	for _, sub := range subsAfterLogout1 {
		if sub.Endpoint == "https://push.example/s1" || sub.Endpoint == "https://push.example/expired" {
			t.Fatalf("unexpected revoked or expired push subscription returned: %q", sub.Endpoint)
		}
	}

	var storedBeforePrune int
	if err := st.readerDB().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`,
		student.ID,
	).Scan(&storedBeforePrune); err != nil {
		t.Fatal(err)
	}
	if storedBeforePrune != 3 {
		t.Fatalf("stored push rows before prune = %d, want 3", storedBeforePrune)
	}

	st.lastSessionPrune.Store(0)
	_, token3, err := st.Login(ctx, "push_sess_stu", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	var storedAfterPrune int
	if err := st.readerDB().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`,
		student.ID,
	).Scan(&storedAfterPrune); err != nil {
		t.Fatal(err)
	}
	if storedAfterPrune != 2 {
		t.Fatalf("stored push rows after prune = %d, want 2", storedAfterPrune)
	}
	subsAfterPrune, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{student.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(subsAfterPrune) != 2 {
		t.Fatalf("subs after expired-session cleanup = %d, want 2", len(subsAfterPrune))
	}
	for _, sub := range subsAfterPrune {
		if sub.Endpoint == "https://push.example/expired" {
			t.Fatal("expected expired-session push subscription cleaned up during session prune")
		}
	}

	if err := st.Logout(ctx, token2); err != nil {
		t.Fatal(err)
	}
	if err := st.Logout(ctx, token3); err != nil {
		t.Fatal(err)
	}
	if !st.HasWebPushSubscriptionForUser(ctx, student.ID) {
		t.Fatal("expected legacy unbound subscription still counted")
	}
	if err := st.DeleteWebPushSubscription(ctx, student.ID, "https://push.example/legacy"); err != nil {
		t.Fatal(err)
	}
	if st.HasWebPushSubscriptionForUser(ctx, student.ID) || st.HasAnyWebPushSubscriptions(ctx) {
		t.Fatal("expected pushSubCounts to reach zero after all subscriptions removed")
	}
}

func TestFriendReactionsEscapedIDsAndAppendJSONStringRFC8259(t *testing.T) {
	t.Parallel()
	samples := []struct {
		raw  string
		want string
	}{
		{raw: "plain-id_123", want: "plain-id_123"},
		{raw: "quote\"slash\\ctrl\b\f\n\r\t\x00\x07\x0b\x1f", want: "quote\"slash\\ctrl\b\f\n\r\t\x00\x07\x0b\x1f"},
		{raw: "Tiếng Việt 🎉 \u2028\u2029", want: "Tiếng Việt 🎉 \u2028\u2029"},
		{raw: "bad\xff\xfeutf8", want: "bad\ufffd\ufffdutf8"},
	}
	for _, sample := range samples {
		encoded := appendJSONString(nil, sample.raw)
		if !json.Valid(encoded) {
			t.Fatalf("appendJSONString(%q) emitted invalid JSON: %s", sample.raw, encoded)
		}
		var decoded string
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("json.Unmarshal(%s) err = %v", encoded, err)
		}
		if decoded != sample.want {
			t.Fatalf("roundtrip(%q) = %q, want %q", sample.raw, decoded, sample.want)
		}
	}

	ctx := context.Background()
	st, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, inv, err := st.CreateSchool(ctx, "THPT ReactEsc", SchoolLevelTHPT, 240, 1440, "REACTES1", 10, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stuA, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "react_esc_a",
		Password:   "secret123",
		Name:       "A",
	})
	if err != nil {
		t.Fatal(err)
	}
	stuB, _, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: inv.Code,
		Username:   "react_esc_b",
		Password:   "secret123",
		Name:       "B",
	})
	if err != nil {
		t.Fatal(err)
	}
	reqFr, _, err := st.SendFriendRequest(ctx, stuA, stuB.FriendCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptFriendRequest(ctx, stuB, reqFr.FriendshipID); err != nil {
		t.Fatal(err)
	}

	escapedMsgID := "fmsg_\"\\\n\x07_0"
	normalMsgID := "fmsg_normal_1"
	base := time.Now().UTC()
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		if _, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO friend_messages (id, friendship_id, sender_id, body, created_at) VALUES
			 (?, ?, ?, 'first', ?),
			 (?, ?, ?, 'second', ?)`,
			escapedMsgID, reqFr.FriendshipID, stuA.ID, FormatTime(base),
			normalMsgID, reqFr.FriendshipID, stuA.ID, FormatTime(base.Add(time.Second)),
		); execErr != nil {
			return execErr
		}
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO friend_message_reactions (message_id, friendship_id, user_id, emoji, created_at) VALUES
			 (?, ?, ?, '❤️', ?),
			 (?, ?, ?, '👍', ?)`,
			escapedMsgID, reqFr.FriendshipID, stuB.ID, FormatTime(base),
			normalMsgID, reqFr.FriendshipID, stuA.ID, FormatTime(base.Add(time.Second)),
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	res, err := st.ListFriendMessages(ctx, stuA, reqFr.FriendshipID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("messages len = %d, want 2", len(res.Messages))
	}
	byID := make(map[string]FriendMessage, len(res.Messages))
	for _, msg := range res.Messages {
		byID[msg.ID] = msg
	}
	if len(byID[escapedMsgID].Reactions) != 1 || byID[escapedMsgID].Reactions[0].Emoji != "❤️" {
		t.Fatalf("escaped ID message lost reactions: %+v", byID[escapedMsgID].Reactions)
	}
	if len(byID[normalMsgID].Reactions) != 1 || byID[normalMsgID].Reactions[0].Emoji != "👍" || !byID[normalMsgID].Reactions[0].ReactedByMe {
		t.Fatalf("subsequent message lost reactions after escaped ID: %+v", byID[normalMsgID].Reactions)
	}
}

func TestListManagedUsersViewNoMutationClone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	admin, err := st.CreateStaffUser(ctx, "view_admin", "Admin", "secret123", RoleAdmin, "")
	if err != nil {
		t.Fatal(err)
	}
	viewFirst, err := st.ListManagedUsersView(ctx, admin)
	if err != nil || len(viewFirst) == 0 {
		t.Fatalf("ListManagedUsersView first = (%+v, %v)", viewFirst, err)
	}
	viewSecond, err := st.ListManagedUsersView(ctx, admin)
	if err != nil || len(viewSecond) == 0 {
		t.Fatalf("ListManagedUsersView second = (%+v, %v)", viewSecond, err)
	}
	if &viewFirst[0] != &viewSecond[0] {
		t.Fatal("expected ListManagedUsersView to return shared cached view without deep cloning")
	}
	cloned, err := st.ListManagedUsers(ctx, admin)
	if err != nil || len(cloned) == 0 {
		t.Fatalf("ListManagedUsers = (%+v, %v)", cloned, err)
	}
	if &cloned[0] == &viewFirst[0] {
		t.Fatal("expected ListManagedUsers to return a cloned slice separate from cache")
	}
}

func TestWebPushSessionBindingRejectsRevokedAndExpired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	school, invite, err := st.CreateSchool(ctx, "THPT PushBound", SchoolLevelTHPT, 240, 1440, "PUSHBND1", 20, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	studentA, studentAActiveToken, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "push_bound_stu_a",
		Password:   "secret123",
		Name:       "Student A",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, studentARevokedToken, err := st.Login(ctx, "push_bound_stu_a", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	studentB, studentBActiveToken, err := st.RegisterStudent(ctx, RegisterStudentInput{
		InviteCode: invite.Code,
		Username:   "push_bound_stu_b",
		Password:   "secret123",
		Name:       "Student B",
	})
	if err != nil {
		t.Fatal(err)
	}

	counselor, err := st.CreateStaffUser(ctx, "push_bound_cns", "Counselor", "secret123", RoleCounselor, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AssignCounselorSchools(ctx, counselor.ID, []string{school.ID}); err != nil {
		t.Fatal(err)
	}
	schoolStaff, err := st.CreateStaffUser(ctx, "push_bound_staff", "School Staff", "secret123", RoleSchoolStaff, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, counselorActiveToken, err := st.Login(ctx, "push_bound_cns", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, counselorStaleToken, err := st.Login(ctx, "push_bound_cns", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, staffExpiredToken, err := st.Login(ctx, "push_bound_staff", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	if err := st.Logout(ctx, studentARevokedToken); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	studentAExpiredHash := HashToken("stu-a-expired-session")
	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
			 VALUES (?, ?, ?, NULL, ?)`,
			studentAExpiredHash,
			studentA.ID,
			FormatTime(now.Add(-time.Minute)),
			FormatTime(now.Add(-24*time.Hour)),
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-revoked-upsert",
		"p256-rev",
		"auth-rev",
		"ua",
		HashToken(studentARevokedToken),
	); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("UpsertWebPushSubscriptionWithSession(revoked) err = %v, want ErrInvalidCredentials", err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-expired-upsert",
		"p256-exp",
		"auth-exp",
		"ua",
		studentAExpiredHash,
	); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("UpsertWebPushSubscriptionWithSession(expired) err = %v, want ErrInvalidCredentials", err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-missing-upsert",
		"p256-miss",
		"auth-miss",
		"ua",
		HashToken("nonexistent-session-token"),
	); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("UpsertWebPushSubscriptionWithSession(missing) err = %v, want ErrInvalidCredentials", err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-wrong-user-upsert",
		"p256-wrong",
		"auth-wrong",
		"ua",
		HashToken(studentBActiveToken),
	); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("UpsertWebPushSubscriptionWithSession(wrong user session) err = %v, want ErrInvalidCredentials", err)
	}

	var insertedRejectedCount int
	if err := st.readerDB().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`,
		studentA.ID,
	).Scan(&insertedRejectedCount); err != nil {
		t.Fatal(err)
	}
	if insertedRejectedCount != 0 {
		t.Fatalf("rejected upserts inserted %d rows, want 0", insertedRejectedCount)
	}

	_, studentAExpiringToken, err := st.Login(ctx, "push_bound_stu_a", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, studentALaterRevokedToken, err := st.Login(ctx, "push_bound_stu_a", "secret123")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-active",
		"p256-a-act",
		"auth-a-act",
		"ua",
		HashToken(studentAActiveToken),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-unbound",
		"p256-a-unb",
		"auth-a-unb",
		"ua",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-expired-later",
		"p256-a-exp",
		"auth-a-exp",
		"ua",
		HashToken(studentAExpiringToken),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentA.ID,
		"https://push.example/stu-a-revoked-later",
		"p256-a-rev",
		"auth-a-rev",
		"ua",
		HashToken(studentALaterRevokedToken),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		studentB.ID,
		"https://push.example/stu-b-active",
		"p256-b-act",
		"auth-b-act",
		"ua",
		HashToken(studentBActiveToken),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		counselor.ID,
		"https://push.example/cns-active",
		"p256-c-act",
		"auth-c-act",
		"ua",
		HashToken(counselorActiveToken),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(
		ctx,
		counselor.ID,
		"https://push.example/cns-unbound",
		"p256-c-unb",
		"auth-c-unb",
		"ua",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		counselor.ID,
		"https://push.example/cns-revoked",
		"p256-c-rev",
		"auth-c-rev",
		"ua",
		HashToken(counselorStaleToken),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscriptionWithSession(
		ctx,
		schoolStaff.ID,
		"https://push.example/staff-expired",
		"p256-s-exp",
		"auth-s-exp",
		"ua",
		HashToken(staffExpiredToken),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWebPushSubscription(
		ctx,
		schoolStaff.ID,
		"https://push.example/staff-unbound",
		"p256-s-unb",
		"auth-s-unb",
		"ua",
	); err != nil {
		t.Fatal(err)
	}

	if err := st.WithWriteTx(ctx, func(tx *sql.Tx) error {
		expiredAt := FormatTime(now.Add(-5 * time.Minute))
		revokedAt := FormatTime(now.Add(-time.Minute))
		if _, execErr := tx.ExecContext(
			ctx,
			`UPDATE sessions SET expires_at = ? WHERE token_hash IN (?, ?)`,
			expiredAt,
			HashToken(studentAExpiringToken),
			HashToken(staffExpiredToken),
		); execErr != nil {
			return execErr
		}
		_, execErr := tx.ExecContext(
			ctx,
			`UPDATE sessions SET revoked_at = ? WHERE token_hash IN (?, ?)`,
			revokedAt,
			HashToken(studentALaterRevokedToken),
			HashToken(counselorStaleToken),
		)
		return execErr
	}); err != nil {
		t.Fatal(err)
	}

	endpointSet := func(subs []WebPushSubscription) map[string]bool {
		out := make(map[string]bool, len(subs))
		for _, sub := range subs {
			out[sub.Endpoint] = true
		}
		return out
	}

	singleSubs, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{studentA.ID})
	if err != nil {
		t.Fatal(err)
	}
	singleEndpoints := endpointSet(singleSubs)
	if len(singleSubs) != 2 || !singleEndpoints["https://push.example/stu-a-active"] || !singleEndpoints["https://push.example/stu-a-unbound"] {
		t.Fatalf("single-user subs = %+v, want only active and unbound studentA subs", singleSubs)
	}

	multiSubs, err := st.ListWebPushSubscriptionsForUserIDs(ctx, []string{studentA.ID, studentB.ID})
	if err != nil {
		t.Fatal(err)
	}
	multiEndpoints := endpointSet(multiSubs)
	if len(multiSubs) != 3 ||
		!multiEndpoints["https://push.example/stu-a-active"] ||
		!multiEndpoints["https://push.example/stu-a-unbound"] ||
		!multiEndpoints["https://push.example/stu-b-active"] {
		t.Fatalf("multi-user subs = %+v, want only active and unbound subs across studentA+studentB", multiSubs)
	}

	assignedStaffSubs, err := st.ListCaseStaffWebPushSubscriptions(ctx, school.ID, counselor.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	assignedEndpoints := endpointSet(assignedStaffSubs)
	if len(assignedStaffSubs) != 2 ||
		!assignedEndpoints["https://push.example/cns-active"] ||
		!assignedEndpoints["https://push.example/cns-unbound"] {
		t.Fatalf("assigned staff subs = %+v, want only active and unbound counselor subs", assignedStaffSubs)
	}

	escalatedStaffSubs, err := st.ListCaseStaffWebPushSubscriptions(ctx, school.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	escalatedEndpoints := endpointSet(escalatedStaffSubs)
	if len(escalatedStaffSubs) != 3 ||
		!escalatedEndpoints["https://push.example/cns-active"] ||
		!escalatedEndpoints["https://push.example/cns-unbound"] ||
		!escalatedEndpoints["https://push.example/staff-unbound"] {
		t.Fatalf("escalated staff subs = %+v, want active+unbound counselor and unbound school staff subs only", escalatedStaffSubs)
	}
}
