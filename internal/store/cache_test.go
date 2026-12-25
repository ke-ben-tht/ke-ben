package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPutStaffCaseDetailPreservesLiveCounselorEntries(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	const extGen uint64 = 1
	const caseEpoch uint64 = 1
	const liveAuthGen uint64 = 7

	baseDetail := CaseDetail{
		Case: Case{ID: "case_base", CaseCode: "KB-000001", SchoolID: "sch_1"},
	}

	for i := 0; i < maxCaseDetailEntries; i++ {
		caseID := fmt.Sprintf("case_cns_%d", i)
		detail := baseDetail
		detail.Case.ID = caseID
		rc.putStaffCaseDetail(
			staffCaseDetailCacheKey{isCounselor: true, caseID: caseID},
			cachedStaffCaseDetailEntry{
				extGen:    extGen,
				caseEpoch: caseEpoch,
				caseVer:   0,
				authGen:   liveAuthGen,
				detail:    detail,
			},
			liveAuthGen,
			nil,
		)
	}

	hotID := "case_cns_0"
	if _, ok := rc.getStaffCaseDetailView(staffCaseDetailCacheKey{isCounselor: true, caseID: hotID}, extGen, caseEpoch, 0, liveAuthGen); !ok {
		t.Fatalf("expected hot counselor case detail %s to be cached", hotID)
	}

	staffDetail := baseDetail
	staffDetail.Case.ID = "case_staff_zero"
	rc.putStaffCaseDetail(
		staffCaseDetailCacheKey{isCounselor: false, caseID: staffDetail.Case.ID},
		cachedStaffCaseDetailEntry{
			extGen:    extGen,
			caseEpoch: caseEpoch,
			caseVer:   0,
			authGen:   0,
			detail:    staffDetail,
		},
		0,
		nil,
	)

	if _, ok := rc.getStaffCaseDetailView(staffCaseDetailCacheKey{isCounselor: true, caseID: hotID}, extGen, caseEpoch, 0, liveAuthGen); !ok {
		t.Fatal("school_staff put with authGen=0 wiped live hot counselor case detail")
	}
	if got := rc.staffCaseDetailCount.Load(); got < maxCaseDetailEntries/2 {
		t.Fatalf("school_staff put wiped live counselor entries: count=%d want>=%d", got, maxCaseDetailEntries/2)
	}

	rc2 := newStoreReadCache()
	staleCount := 64
	for i := 0; i < maxCaseDetailEntries; i++ {
		caseID := fmt.Sprintf("case_mix_%d", i)
		detail := baseDetail
		detail.Case.ID = caseID
		entryAuthGen := liveAuthGen
		if i < staleCount {
			entryAuthGen = liveAuthGen - 1
		}
		rc2.putStaffCaseDetail(
			staffCaseDetailCacheKey{isCounselor: true, caseID: caseID},
			cachedStaffCaseDetailEntry{
				extGen:    extGen,
				caseEpoch: caseEpoch,
				caseVer:   0,
				authGen:   entryAuthGen,
				detail:    detail,
			},
			entryAuthGen,
			nil,
		)
	}

	staffDetail2 := baseDetail
	staffDetail2.Case.ID = "case_staff_live_auth"
	rc2.putStaffCaseDetail(
		staffCaseDetailCacheKey{isCounselor: false, caseID: staffDetail2.Case.ID},
		cachedStaffCaseDetailEntry{
			extGen:    extGen,
			caseEpoch: caseEpoch,
			caseVer:   0,
			authGen:   0,
			detail:    staffDetail2,
		},
		liveAuthGen,
		nil,
	)

	liveSurvived := 0
	for i := staleCount; i < maxCaseDetailEntries; i++ {
		caseID := fmt.Sprintf("case_mix_%d", i)
		if _, ok := rc2.getStaffCaseDetailView(staffCaseDetailCacheKey{isCounselor: true, caseID: caseID}, extGen, caseEpoch, 0, liveAuthGen); ok {
			liveSurvived++
		}
	}
	if liveSurvived != maxCaseDetailEntries-staleCount {
		t.Fatalf("expected all %d live counselor entries to survive stale purge, got %d", maxCaseDetailEntries-staleCount, liveSurvived)
	}
}

func TestByteBoundedSameKeyRefreshSkipsEvictionAtCapacity(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	const extGen uint64 = 1
	const authGen uint64 = 1
	const epoch uint64 = 1
	sampleCases := []Case{{ID: "c1", CaseCode: "KB-1", SchoolID: "sch_1"}}

	for i := 0; i < maxCounselorCasesEntries; i++ {
		key := counselorCasesCacheKey{counselorID: fmt.Sprintf("cns_%d", i), limit: 50}
		rc.putCounselorCases(key, cachedCounselorCasesEntry{
			extGen:    extGen,
			authGen:   authGen,
			assignVer: 1,
			caseEpoch: epoch,
			cases:     sampleCases,
		}, nil)
	}
	if got := rc.counselorCasesCount.Load(); got != maxCounselorCasesEntries {
		t.Fatalf("counselorCasesCount = %d, want %d", got, maxCounselorCasesEntries)
	}

	refreshKey := counselorCasesCacheKey{counselorID: "cns_0", limit: 50}
	rc.putCounselorCases(refreshKey, cachedCounselorCasesEntry{
		extGen:    extGen,
		authGen:   authGen,
		assignVer: 1,
		caseEpoch: epoch,
		cases:     sampleCases,
	}, nil)

	if got := rc.counselorCasesCount.Load(); got != maxCounselorCasesEntries {
		t.Fatalf("same-key refresh evicted entries: count=%d want=%d", got, maxCounselorCasesEntries)
	}
	for i := 0; i < maxCounselorCasesEntries; i++ {
		key := counselorCasesCacheKey{counselorID: fmt.Sprintf("cns_%d", i), limit: 50}
		if _, ok := rc.getCounselorCasesView(key, extGen, authGen, 1, epoch); !ok {
			t.Fatalf("expected counselorCases key %d to survive same-key refresh", i)
		}
	}

	friendEntries := []FriendEntry{{FriendshipID: "f1", FriendCode: "FR-1", DisplayName: "A", Status: FriendshipStatusAccepted}}
	for i := 0; i < maxFriendsListEntries; i++ {
		uid := fmt.Sprintf("stu_%d", i)
		rc.putFriendsList(uid, extGen, authGen, 1, rc.getUserFriendVer(uid), friendEntries, nil)
	}
	rc.putFriendsList("stu_0", extGen, authGen, 1, rc.getUserFriendVer("stu_0"), friendEntries, nil)
	if got := rc.friendsListCount.Load(); got != maxFriendsListEntries {
		t.Fatalf("friendsList same-key refresh evicted entries: count=%d want=%d", got, maxFriendsListEntries)
	}

	for i := 0; i < maxStudentCasesEntries; i++ {
		rc.putStudentCases(fmt.Sprintf("stu_%d", i), extGen, epoch, 0, sampleCases, nil)
	}
	rc.putStudentCases("stu_0", extGen, epoch, 0, sampleCases, nil)
	if got := rc.studentCasesCount.Load(); got != maxStudentCasesEntries {
		t.Fatalf("studentCases same-key refresh evicted entries: count=%d want=%d", got, maxStudentCasesEntries)
	}

	for i := 0; i < maxSchoolEscalatedEntries; i++ {
		rc.putSchoolEscalatedCases(fmt.Sprintf("sch_%d", i), extGen, epoch, 0, 0, sampleCases, nil)
	}
	rc.putSchoolEscalatedCases("sch_0", extGen, epoch, 0, 0, sampleCases, nil)
	if got := rc.schoolEscalatedCount.Load(); got != maxSchoolEscalatedEntries {
		t.Fatalf("schoolEscalated same-key refresh evicted entries: count=%d want=%d", got, maxSchoolEscalatedEntries)
	}

	sampleDetail := CaseDetail{Case: sampleCases[0]}
	for i := 0; i < maxCaseDetailEntries; i++ {
		key := studentCaseDetailCacheKey{studentID: "stu", caseID: fmt.Sprintf("case_%d", i)}
		rc.putStudentCaseDetail(key, cachedStudentCaseDetailEntry{
			extGen:    extGen,
			caseEpoch: epoch,
			caseVer:   0,
			detail:    sampleDetail,
		}, nil)
	}
	rc.putStudentCaseDetail(studentCaseDetailCacheKey{studentID: "stu", caseID: "case_0"}, cachedStudentCaseDetailEntry{
		extGen:    extGen,
		caseEpoch: epoch,
		caseVer:   0,
		detail:    sampleDetail,
	}, nil)
	if got := rc.caseDetailCount.Load(); got != maxCaseDetailEntries {
		t.Fatalf("studentCaseDetail same-key refresh evicted entries: count=%d want=%d", got, maxCaseDetailEntries)
	}

	sampleCheckins := []MoodCheckin{{ID: "m1", UserID: "u1", MoodLevel: 4}}
	for i := 0; i < maxMoodCheckinsEntries; i++ {
		rc.putMoodCheckins(userLimitCacheKey{userID: fmt.Sprintf("u_%d", i), limit: 50}, extGen, epoch, 0, sampleCheckins, nil)
	}
	rc.putMoodCheckins(userLimitCacheKey{userID: "u_0", limit: 50}, extGen, epoch, 0, sampleCheckins, nil)
	if got := rc.moodCheckinsCount.Load(); got != maxMoodCheckinsEntries {
		t.Fatalf("moodCheckins same-key refresh evicted entries: count=%d want=%d", got, maxMoodCheckinsEntries)
	}

	sampleWHO5 := []WHO5Assessment{{ID: "w1", UserID: "u1", TotalScore: 15}}
	for i := 0; i < maxWHO5Entries; i++ {
		rc.putWHO5Assessments(userLimitCacheKey{userID: fmt.Sprintf("u_%d", i), limit: 50}, extGen, epoch, 0, sampleWHO5, nil)
	}
	rc.putWHO5Assessments(userLimitCacheKey{userID: "u_0", limit: 50}, extGen, epoch, 0, sampleWHO5, nil)
	if got := rc.who5Count.Load(); got != maxWHO5Entries {
		t.Fatalf("who5 same-key refresh evicted entries: count=%d want=%d", got, maxWHO5Entries)
	}
}

func TestClockSecondChanceProtectsHotEntries(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	const extGen uint64 = 1
	const authGen uint64 = 1
	const epoch uint64 = 1
	sampleCases := []Case{{ID: "c1", SchoolID: "sch_1"}}

	hotCount := 32
	for i := 0; i < maxCounselorCasesEntries; i++ {
		key := counselorCasesCacheKey{counselorID: fmt.Sprintf("cns_%d", i), limit: 50}
		rc.putCounselorCases(key, cachedCounselorCasesEntry{
			extGen:    extGen,
			authGen:   authGen,
			assignVer: 1,
			caseEpoch: epoch,
			cases:     sampleCases,
		}, nil)
	}
	for i := 0; i < hotCount; i++ {
		key := counselorCasesCacheKey{counselorID: fmt.Sprintf("cns_%d", i), limit: 50}
		if _, ok := rc.getCounselorCasesView(key, extGen, authGen, 1, epoch); !ok {
			t.Fatalf("expected hit for hot key %d", i)
		}
	}

	rc.putCounselorCases(counselorCasesCacheKey{counselorID: "cns_overflow", limit: 50}, cachedCounselorCasesEntry{
		extGen:    extGen,
		authGen:   authGen,
		assignVer: 1,
		caseEpoch: epoch,
		cases:     sampleCases,
	}, nil)

	for i := 0; i < hotCount; i++ {
		key := counselorCasesCacheKey{counselorID: fmt.Sprintf("cns_%d", i), limit: 50}
		if _, ok := rc.getCounselorCasesView(key, extGen, authGen, 1, epoch); !ok {
			t.Fatalf("CLOCK evicted hot counselorCases entry %d while cold entries existed", i)
		}
	}

	now := time.Now().UTC()
	var digests [maxAuthCachePerShard + 1][sha256.Size]byte
	for i := range digests {
		var d [sha256.Size]byte
		d[0] = 0
		d[1] = byte(i >> 8)
		d[2] = byte(i)
		digests[i] = d
	}
	for i := 0; i < maxAuthCachePerShard; i++ {
		rc.putAuth(digests[i], cachedAuthEntry{
			extGen:    extGen,
			authGen:   authGen,
			user:      User{ID: fmt.Sprintf("usr_%d", i), Status: UserStatusActive},
			expiresAt: now.Add(time.Hour),
		}, now, nil)
	}
	for i := 0; i < 16; i++ {
		if _, ok := rc.getAuth(digests[i], extGen, authGen); !ok {
			t.Fatalf("expected auth hit for hot token %d", i)
		}
	}
	rc.putAuth(digests[maxAuthCachePerShard], cachedAuthEntry{
		extGen:    extGen,
		authGen:   authGen,
		user:      User{ID: "usr_overflow", Status: UserStatusActive},
		expiresAt: now.Add(time.Hour),
	}, now, nil)
	for i := 0; i < 16; i++ {
		if _, ok := rc.getAuth(digests[i], extGen, authGen); !ok {
			t.Fatalf("CLOCK evicted hot auth entry %d while cold entries existed", i)
		}
	}

	msgRes := FriendMessagesResult{
		Friendship: FriendEntry{FriendshipID: "frd_hot", Status: FriendshipStatusAccepted},
		Messages:   []FriendMessage{{ID: "m1", FriendshipID: "frd_hot", Body: "hi"}},
	}
	var shardKeys []friendMessagesCacheKey
	for candidate := 0; len(shardKeys) <= maxFriendMessagesPerShard; candidate++ {
		fid := fmt.Sprintf("frd_s_%d", candidate)
		if stringShardIndex(fid, friendCacheShardCount-1) == 0 {
			shardKeys = append(shardKeys, friendMessagesCacheKey{actorID: "stu_1", friendshipID: fid, limit: 50})
		}
	}
	for i := 0; i < maxFriendMessagesPerShard; i++ {
		k := shardKeys[i]
		rc.putFriendMessages(k, extGen, authGen, 1, rc.getFriendshipMsgVer(k.friendshipID), msgRes, nil)
	}
	for i := 0; i < 4; i++ {
		if _, _, ok := rc.getFriendMessagesViewAndVer(shardKeys[i], extGen, authGen, 1); !ok {
			t.Fatalf("expected hit for hot friendMessages key %d", i)
		}
	}
	overflowKey := shardKeys[maxFriendMessagesPerShard]
	rc.putFriendMessages(overflowKey, extGen, authGen, 1, rc.getFriendshipMsgVer(overflowKey.friendshipID), msgRes, nil)
	for i := 0; i < 4; i++ {
		if _, _, ok := rc.getFriendMessagesViewAndVer(shardKeys[i], extGen, authGen, 1); !ok {
			t.Fatalf("CLOCK evicted hot friendMessages entry %d while cold entries existed", i)
		}
	}
}

func TestStalePruningAndSyncMapMetadataCaches(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	const extGen uint64 = 1
	const epoch uint64 = 1

	for i := 0; i < maxHeatmapCacheEntries; i++ {
		sid := fmt.Sprintf("hm_sch_%d", i)
		rc.putHeatmap(schoolDaysCacheKey{schoolID: sid, days: 30}, cachedHeatmapEntry{
			extGen:           extGen,
			heatmapEpoch:     epoch,
			schoolHeatmapVer: rc.schoolHeatmapVer.get(sid),
			cachedCutoff:     "2026-01-01T00:00:00.000000Z",
			heatmap:          SchoolHeatmap{SchoolID: sid, Days: 30},
		}, nil)
	}
	for i := 0; i < 32; i++ {
		rc.schoolHeatmapVer.bump(fmt.Sprintf("hm_sch_%d", i))
	}
	rc.putHeatmap(schoolDaysCacheKey{schoolID: "hm_sch_new", days: 30}, cachedHeatmapEntry{
		extGen:           extGen,
		heatmapEpoch:     epoch,
		schoolHeatmapVer: rc.schoolHeatmapVer.get("hm_sch_new"),
		cachedCutoff:     "2026-01-01T00:00:00.000000Z",
		heatmap:          SchoolHeatmap{SchoolID: "hm_sch_new", Days: 30},
	}, nil)
	liveHeatmapsChecked := 0
	for i := 32; i < maxHeatmapCacheEntries; i++ {
		sid := fmt.Sprintf("hm_sch_%d", i)
		if rc.schoolHeatmapVer.get(sid) != 0 {
			continue
		}
		liveHeatmapsChecked++
		if _, ok := rc.getHeatmapView(schoolDaysCacheKey{schoolID: sid, days: 30}, extGen, epoch, 0, "2026-01-02T00:00:00.000000Z"); !ok {
			t.Fatalf("putHeatmap evicted live entry %s instead of purging stale entries first", sid)
		}
	}
	if liveHeatmapsChecked <= maxHeatmapCacheEntries/2 {
		t.Fatalf("liveHeatmapsChecked = %d, expected > %d", liveHeatmapsChecked, maxHeatmapCacheEntries/2)
	}

	for i := 0; i < maxMoodCacheEntries; i++ {
		sid := fmt.Sprintf("ms_sch_%d", i)
		rc.putMoodSummary(schoolDaysCacheKey{schoolID: sid, days: 14}, cachedMoodSummaryEntry{
			extGen:        extGen,
			moodEpoch:     epoch,
			schoolMoodVer: rc.schoolMoodVer.get(sid),
			cachedCutoff:  "2026-01-01T00:00:00.000000Z",
			summary:       SchoolMoodSummary{SchoolID: sid, Days: 14},
		}, nil)
	}
	for i := 0; i < 32; i++ {
		rc.schoolMoodVer.bump(fmt.Sprintf("ms_sch_%d", i))
	}
	rc.putMoodSummary(schoolDaysCacheKey{schoolID: "ms_sch_new", days: 14}, cachedMoodSummaryEntry{
		extGen:        extGen,
		moodEpoch:     epoch,
		schoolMoodVer: rc.schoolMoodVer.get("ms_sch_new"),
		cachedCutoff:  "2026-01-01T00:00:00.000000Z",
		summary:       SchoolMoodSummary{SchoolID: "ms_sch_new", Days: 14},
	}, nil)
	liveMoodSummariesChecked := 0
	for i := 32; i < maxMoodCacheEntries; i++ {
		sid := fmt.Sprintf("ms_sch_%d", i)
		if rc.schoolMoodVer.get(sid) != 0 {
			continue
		}
		liveMoodSummariesChecked++
		if _, ok := rc.getMoodSummaryView(schoolDaysCacheKey{schoolID: sid, days: 14}, extGen, epoch, 0, "2026-01-02T00:00:00.000000Z"); !ok {
			t.Fatalf("putMoodSummary evicted live entry %s instead of purging stale entries first", sid)
		}
	}
	if liveMoodSummariesChecked <= maxMoodCacheEntries/2 {
		t.Fatalf("liveMoodSummariesChecked = %d, expected > %d", liveMoodSummariesChecked, maxMoodCacheEntries/2)
	}

	var pairKeys []friendPairKey
	for candidate := 0; len(pairKeys) <= maxFriendPairPerShard; candidate++ {
		pk := friendPairKey{lowID: fmt.Sprintf("lo_%d", candidate), highID: fmt.Sprintf("hi_%d", candidate)}
		if friendPairShardIndex(pk.lowID, pk.highID, friendPairCacheShardCount-1) == 0 {
			pairKeys = append(pairKeys, pk)
		}
	}
	for i := 0; i < maxFriendPairPerShard; i++ {
		pk := pairKeys[i]
		rc.putFriendPair(pk, cachedFriendPairEntry{
			extGen:    extGen,
			friendGen: 1,
			lowVer:    rc.getUserFriendVer(pk.lowID),
			highVer:   rc.getUserFriendVer(pk.highID),
			exists:    true,
		}, nil)
	}
	for i := 0; i < 16; i++ {
		rc.bumpUserFriendVersions(pairKeys[i].lowID)
	}
	newPair := pairKeys[maxFriendPairPerShard]
	rc.putFriendPair(newPair, cachedFriendPairEntry{
		extGen:    extGen,
		friendGen: 1,
		lowVer:    rc.getUserFriendVer(newPair.lowID),
		highVer:   rc.getUserFriendVer(newPair.highID),
		exists:    true,
	}, nil)
	liveFriendPairsChecked := 0
	for i := 16; i < maxFriendPairPerShard; i++ {
		pk := pairKeys[i]
		if rc.getUserFriendVer(pk.lowID) != 0 || rc.getUserFriendVer(pk.highID) != 0 {
			continue
		}
		liveFriendPairsChecked++
		if _, ok := rc.getFriendPair(pk, extGen, 1, 0, 0); !ok {
			t.Fatalf("putFriendPair evicted live pair %+v instead of purging stale pairs first", pk)
		}
	}
	if liveFriendPairsChecked <= maxFriendPairPerShard/2 {
		t.Fatalf("liveFriendPairsChecked = %d, expected > %d", liveFriendPairsChecked, maxFriendPairPerShard/2)
	}

	for i := 0; i < maxSchoolExistsEntries+10; i++ {
		rc.putSchoolExists(fmt.Sprintf("sch_%d", i), cachedBoolEntry{extGen: 1, domGen: 1, value: true}, nil)
		rc.putSchoolSLA(fmt.Sprintf("sch_%d", i), 1, 1, 120, 720, nil)
	}
	if got := rc.schoolExistsCount.Load(); got < maxSchoolExistsEntries/2 || got > maxSchoolExistsEntries {
		t.Fatalf("schoolExists sync.Map count = %d, expected bounded partial eviction without full wipe", got)
	}
	if got := rc.schoolSLACount.Load(); got < maxSchoolSLAEntries/2 || got > maxSchoolSLAEntries {
		t.Fatalf("schoolSLA sync.Map count = %d, expected bounded partial eviction without full wipe", got)
	}

	for i := 0; i < maxCounselorAssignEntries+10; i++ {
		rc.putCounselorAssigned(counselorSchoolKey{
			counselorID: fmt.Sprintf("cns_%d", i),
			schoolID:    "sch_1",
		}, cachedCounselorAssignedEntry{extGen: 1, assignEpoch: 0, assignScoped: 0, value: true}, nil)
	}
	if got := rc.counselorAssignedCount.Load(); got < maxCounselorAssignEntries/2 || got > maxCounselorAssignEntries {
		t.Fatalf("counselorAssigned sync.Map count = %d, expected bounded partial eviction without full wipe", got)
	}

	// Verify stale entries with older assignEpoch or bumped assignScoped are evicted independently without evicting live entries that share a version stripe.
	staleEpochKey := counselorSchoolKey{counselorID: "cns_stale_epoch", schoolID: "sch_1"}
	staleScopedKey := counselorSchoolKey{counselorID: "cns_stale_scoped", schoolID: "sch_1"}
	rc.counselorAssignedMap.Clear()
	rc.counselorAssignedCount.Store(0)
	rc.putCounselorAssigned(staleEpochKey, cachedCounselorAssignedEntry{
		extGen:       1,
		assignEpoch:  4,
		assignScoped: rc.counselorAssign.get(staleEpochKey.counselorID),
		value:        true,
	}, nil)
	rc.putCounselorAssigned(staleScopedKey, cachedCounselorAssignedEntry{
		extGen:       1,
		assignEpoch:  5,
		assignScoped: rc.counselorAssign.get(staleScopedKey.counselorID),
		value:        true,
	}, nil)
	rc.counselorAssign.bump(staleScopedKey.counselorID)
	for i := 0; i < maxCounselorAssignEntries-2; i++ {
		liveID := fmt.Sprintf("cns_live_%d", i)
		rc.putCounselorAssigned(counselorSchoolKey{
			counselorID: liveID,
			schoolID:    "sch_1",
		}, cachedCounselorAssignedEntry{
			extGen:       1,
			assignEpoch:  5,
			assignScoped: rc.counselorAssign.get(liveID),
			value:        true,
		}, nil)
	}
	triggerID := "cns_trigger_evict"
	rc.putCounselorAssigned(counselorSchoolKey{
		counselorID: triggerID,
		schoolID:    "sch_1",
	}, cachedCounselorAssignedEntry{
		extGen:       1,
		assignEpoch:  5,
		assignScoped: rc.counselorAssign.get(triggerID),
		value:        true,
	}, nil)
	if _, ok := rc.counselorAssignedMap.Load(staleEpochKey); ok {
		t.Fatal("expected stale counselorAssigned entry with older assignEpoch to be evicted")
	}
	if _, ok := rc.counselorAssignedMap.Load(staleScopedKey); ok {
		t.Fatal("expected stale counselorAssigned entry with older assignScoped to be evicted")
	}
	if got := rc.counselorAssignedCount.Load(); got != maxCounselorAssignEntries-1 {
		t.Fatalf("counselorAssigned count = %d, want %d after evicting only the 2 stale entries", got, maxCounselorAssignEntries-1)
	}
}

func TestSummarySingleflightDeduplicationCancelIsolationAndSlidingWindow(t *testing.T) {
	t.Parallel()
	var group summarySingleflight[SchoolHeatmap]
	key := summaryFlightKey{schoolID: "sch_sf", days: 30, extGen: 1, epoch: 1, scopedVer: 1}

	var execCount atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var leaderCtxErr atomic.Value

	fn := func(flightCtx context.Context) (SchoolHeatmap, string, error) {
		if execCount.Add(1) == 1 {
			close(started)
		}
		<-release
		if err := flightCtx.Err(); err != nil {
			leaderCtxErr.Store(err)
		}
		return SchoolHeatmap{
			SchoolID:          "sch_sf",
			Days:              30,
			SufficientSample:  true,
			DistinctReporters: 12,
			TotalCases:        20,
			ByLocation:        []HeatmapBucket{{Key: "hallway", Count: 5}},
		}, "2026-01-10T00:00:00.000000Z", nil
	}

	leaderCancelCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()

	waiterCancelCtx, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()

	var wg sync.WaitGroup
	leaderErrCh := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, err := group.do(leaderCancelCtx, key, "2026-01-05T00:00:00.000000Z", fn)
		leaderErrCh <- err
	}()

	<-started

	const activeWaiters = 6
	var waitersReady sync.WaitGroup
	waitersReady.Add(1 + activeWaiters)

	waiterCancelErrCh := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		waitersReady.Done()
		_, _, err := group.do(waiterCancelCtx, key, "2026-01-06T00:00:00.000000Z", fn)
		waiterCancelErrCh <- err
	}()

	type waiterOutcome struct {
		res    SchoolHeatmap
		reused bool
		err    error
	}
	activeResults := make([]waiterOutcome, activeWaiters)
	for i := 0; i < activeWaiters; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			cutoff := "2026-01-07T00:00:00.000000Z"
			if idx == activeWaiters-2 {
				cutoff = "2026-01-04T00:00:00.000000Z"
			} else if idx == activeWaiters-1 {
				cutoff = "2026-01-11T00:00:00.000000Z"
			}
			waitersReady.Done()
			res, reused, err := group.do(context.Background(), key, cutoff, fn)
			activeResults[idx] = waiterOutcome{res: res, reused: reused, err: err}
		}()
	}

	waitersReady.Wait()
	time.Sleep(20 * time.Millisecond)

	cancelWaiter()
	select {
	case err := <-waiterCancelErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled waiter blocked waiting for leader")
	}

	cancelLeader()
	select {
	case err := <-leaderErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled leader initiator err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled leader initiator blocked waiting for detached execution")
	}

	close(release)
	wg.Wait()

	if got := execCount.Load(); got != 1 {
		t.Fatalf("singleflight execCount = %d, want 1", got)
	}
	if storedErr := leaderCtxErr.Load(); storedErr != nil {
		t.Fatalf("detached leader context cancelled unexpectedly: %v", storedErr)
	}

	for i := 0; i < activeWaiters-2; i++ {
		out := activeResults[i]
		if out.err != nil || !out.reused || out.res.TotalCases != 20 {
			t.Fatalf("compatible waiter %d got (%+v, reused=%v, err=%v)", i, out.res, out.reused, out.err)
		}
	}
	earlierWaiter := activeResults[activeWaiters-2]
	if earlierWaiter.err != nil || earlierWaiter.reused {
		t.Fatalf("earlier cutoff waiter must not reuse leader result: reused=%v err=%v", earlierWaiter.reused, earlierWaiter.err)
	}
	laterWaiter := activeResults[activeWaiters-1]
	if laterWaiter.err != nil || laterWaiter.reused {
		t.Fatalf("post-earliest cutoff waiter must not reuse leader result: reused=%v err=%v", laterWaiter.reused, laterWaiter.err)
	}

	emptyKey := summaryFlightKey{schoolID: "sch_empty", days: 14, extGen: 1, epoch: 1, scopedVer: 1}
	emptyRes, reused, err := group.do(context.Background(), emptyKey, "2026-01-12T00:00:00.000000Z", func(context.Context) (SchoolHeatmap, string, error) {
		return SchoolHeatmap{SchoolID: "sch_empty", Days: 14}, "", nil
	})
	if err != nil || !reused || emptyRes.SchoolID != "sch_empty" {
		t.Fatalf("empty earliestCreatedAt flight got (%+v, reused=%v, err=%v)", emptyRes, reused, err)
	}
}

func TestCaseByIDByteBoundedCacheAndUserPrefsCleanup(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	const extGen uint64 = 1
	const caseEpoch uint64 = 1
	const authGen uint64 = 1

	largeDesc := strings.Repeat("a", 32<<10)
	for i := range 256 {
		cid := fmt.Sprintf("cas_big_%03d", i)
		rc.putCaseByID(cid, extGen, caseEpoch, rc.caseDetailVer.get(cid), authGen, Case{
			ID:          cid,
			SchoolID:    "sch_1",
			Description: largeDesc,
		}, nil)
	}
	var totalBytes int
	for idx := range rc.caseByIDShards {
		shard := &rc.caseByIDShards[idx]
		shard.mu.RLock()
		shardBytes := shard.totalBytes
		shardCount := len(shard.entries)
		shard.mu.RUnlock()
		if shardBytes < 0 || shardBytes > maxCaseByIDBytesPerShard {
			t.Fatalf("caseByIDShards[%d] totalBytes = %d, want [0, %d]", idx, shardBytes, maxCaseByIDBytesPerShard)
		}
		if shardCount > maxCaseByIDPerShard {
			t.Fatalf("caseByIDShards[%d] count = %d, exceeds cap %d", idx, shardCount, maxCaseByIDPerShard)
		}
		totalBytes += shardBytes
	}
	if totalBytes > maxCaseByIDBytesPerShard*caseByIDShardCount {
		t.Fatalf("total caseByID bytes = %d, exceeds cap %d", totalBytes, maxCaseByIDBytesPerShard*caseByIDShardCount)
	}

	oversized := Case{
		ID:          "cas_oversized",
		SchoolID:    "sch_1",
		Description: strings.Repeat("b", maxCaseByIDEntryBytes+4096),
	}
	rc.putCaseByID(oversized.ID, extGen, caseEpoch, 0, authGen, oversized, nil)
	if _, ok := rc.getCaseByID(oversized.ID, extGen, caseEpoch, 0, authGen); ok {
		t.Fatal("oversized case entry exceeded maxCaseByIDEntryBytes but was cached")
	}

	rc2 := newStoreReadCache()
	sameShardIDs := make([]string, 0, 5)
	for n := 0; len(sameShardIDs) < 5; n++ {
		cid := fmt.Sprintf("cas_stale_%04d", n)
		if stringShardIndex(cid, caseByIDShardMask) == 0 {
			sameShardIDs = append(sameShardIDs, cid)
		}
	}
	shardDesc := strings.Repeat("c", 40<<10)
	for i := range 3 {
		cid := sameShardIDs[i]
		rc2.putCaseByID(cid, extGen, caseEpoch, rc2.caseDetailVer.get(cid), authGen, Case{
			ID:          cid,
			SchoolID:    "sch_1",
			Description: shardDesc,
		}, nil)
	}
	rc2.caseDetailVer.bump(sameShardIDs[0])
	rc2.caseDetailVer.bump(sameShardIDs[1])
	hotID := sameShardIDs[2]
	if _, ok := rc2.getCaseByID(hotID, extGen, caseEpoch, rc2.caseDetailVer.get(hotID), authGen); !ok {
		t.Fatalf("expected %s cached before stale-first eviction", hotID)
	}
	triggerID := sameShardIDs[3]
	rc2.putCaseByID(triggerID, extGen, caseEpoch, rc2.caseDetailVer.get(triggerID), authGen, Case{
		ID:          triggerID,
		SchoolID:    "sch_1",
		Description: shardDesc,
	}, nil)
	if _, ok := rc2.getCaseByID(hotID, extGen, caseEpoch, rc2.caseDetailVer.get(hotID), authGen); !ok {
		t.Fatalf("live hot case %s evicted instead of purging stale caseDetailVer entries first", hotID)
	}

	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.parseCachedUserPreferences(`{"theme":"calm","locale":"vi"}`)
	if got := st.readCache.userPrefsCount.Load(); got == 0 {
		t.Fatal("expected store-scoped userPrefsCache to cache parsed preferences")
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if got := st.readCache.userPrefsCount.Load(); got != 0 {
		t.Fatalf("userPrefsCount after Close() = %d, want 0", got)
	}
}

func TestAuditLogsCacheByteBound(t *testing.T) {
	t.Parallel()
	rc := newStoreReadCache()
	payload := []byte(strings.Repeat("x", 128<<10))
	for i := range 64 {
		key := auditLogsCacheKey{targetType: "case", targetID: fmt.Sprintf("cas_%03d", i), limit: 50}
		logs := []AuditLog{{ID: int64(i + 1), TargetType: "case", TargetID: key.targetID, Detail: payload}}
		rc.auditLogsCache.putOwnedSized(key, 1, 1, 0, 0, logs, estimateAuditLogsBytes(logs), nil)
	}
	gotBytes := rc.auditLogsCache.bytes.Load()
	if gotBytes <= 0 || gotBytes > maxAuditLogsBytes {
		t.Fatalf("auditLogsCache.bytes = %d, want (0, %d]", gotBytes, maxAuditLogsBytes)
	}
}
