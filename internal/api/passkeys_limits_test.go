package api

import (
	"strconv"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

func TestPasskeyCeremonyPerUserCap(t *testing.T) {
	t.Parallel()
	svc := &passkeyService{pending: map[string]*passkeyExpiryNode{}}
	expires := time.Now().Add(time.Minute)
	ceremony := func(userID string, n int) passkeyCeremony {
		return passkeyCeremony{userID: userID, session: webauthn.SessionData{Challenge: userID + strconv.Itoa(n), Expires: expires}}
	}
	for i := range maxPasskeyCeremoniesPerUser {
		if !svc.save(ceremony("a", i)) {
			t.Fatalf("save %d rejected under the per-user cap", i)
		}
	}
	if svc.save(ceremony("a", maxPasskeyCeremoniesPerUser)) {
		t.Fatal("per-user cap not enforced")
	}
	if !svc.save(ceremony("b", 0)) {
		t.Fatal("one user's cap blocked another user")
	}
	if _, ok := svc.take("a0", "a", "", "", false); !ok {
		t.Fatal("take failed")
	}
	if !svc.save(ceremony("a", maxPasskeyCeremoniesPerUser)) {
		t.Fatal("take did not free a per-user slot")
	}
}

func TestPasskeyServiceExpiryHeapChurnAndClearUser(t *testing.T) {
	t.Parallel()
	assertInvariants := func(svc *passkeyService) {
		t.Helper()
		if len(svc.expiryHeap) != len(svc.pending) {
			t.Fatalf("expiryHeap len=%d != pending len=%d", len(svc.expiryHeap), len(svc.pending))
		}
		for i, node := range svc.expiryHeap {
			if node.heapIndex != i {
				t.Fatalf("expiryHeap[%d].heapIndex = %d", i, node.heapIndex)
			}
			if svc.pending[node.id] != node {
				t.Fatalf("pending[%q] mismatch", node.id)
			}
			if i > 0 && node.expires.Before(svc.expiryHeap[(i-1)/2].expires) {
				t.Fatalf("expiryHeap min-heap violation at %d", i)
			}
		}
		totalPerUser := 0
		for userID, challenges := range svc.userChallenges {
			if len(challenges) == 0 {
				t.Fatalf("user %q has empty challenge slice", userID)
			}
			totalPerUser += len(challenges)
		}
		if totalPerUser != len(svc.pending) {
			t.Fatalf("userChallenges sum=%d != pending len=%d", totalPerUser, len(svc.pending))
		}
	}

	svc := &passkeyService{pending: map[string]*passkeyExpiryNode{}}
	now := time.Now()

	if !svc.save(passkeyCeremony{
		userID:  "anchor",
		session: webauthn.SessionData{Challenge: "anchor-0", Expires: now.Add(10 * time.Minute)},
	}) {
		t.Fatal("failed to save anchor ceremony")
	}

	for i := range 10000 {
		id := "churn-" + strconv.Itoa(i)
		if !svc.save(passkeyCeremony{
			userID:  "churn",
			session: webauthn.SessionData{Challenge: id, Expires: now.Add(5 * time.Minute)},
		}) {
			t.Fatalf("churn save %d rejected", i)
		}
		if _, ok := svc.take(id, "churn", "", "", false); !ok {
			t.Fatalf("churn take %d failed", i)
		}
	}
	if len(svc.pending) != 1 || len(svc.expiryHeap) != 1 {
		t.Fatalf("expected 1 active ceremony after churn, got pending=%d heap=%d", len(svc.pending), len(svc.expiryHeap))
	}
	if cap(svc.expiryHeap) > 32 {
		t.Fatalf("expiryHeap capacity grew unbounded under churn: cap=%d", cap(svc.expiryHeap))
	}
	assertInvariants(svc)

	if !svc.save(passkeyCeremony{
		userID:  "ooo",
		session: webauthn.SessionData{Challenge: "late", Expires: now.Add(5 * time.Minute)},
	}) {
		t.Fatal("failed to save late ceremony")
	}
	if !svc.save(passkeyCeremony{
		userID:  "ooo",
		session: webauthn.SessionData{Challenge: "expired-early", Expires: now.Add(-2 * time.Second)},
	}) {
		t.Fatal("failed to save expired-early ceremony")
	}
	if !svc.save(passkeyCeremony{
		userID:  "ooo",
		session: webauthn.SessionData{Challenge: "expired-earliest", Expires: now.Add(-5 * time.Second)},
	}) {
		t.Fatal("failed to save expired-earliest ceremony")
	}
	if !svc.save(passkeyCeremony{
		userID:  "ooo",
		session: webauthn.SessionData{Challenge: "fresh", Expires: now.Add(2 * time.Minute)},
	}) {
		t.Fatal("failed to save fresh ceremony")
	}
	if _, exists := svc.pending["expired-early"]; exists {
		t.Fatal("out-of-order expired-early ceremony was not evicted")
	}
	if _, exists := svc.pending["expired-earliest"]; exists {
		t.Fatal("out-of-order expired-earliest ceremony was not evicted")
	}
	if _, exists := svc.pending["late"]; !exists {
		t.Fatal("unexpired late ceremony should remain")
	}
	assertInvariants(svc)

	for i := range maxPasskeyCeremoniesPerUser {
		if !svc.save(passkeyCeremony{
			userID:  "victim",
			session: webauthn.SessionData{Challenge: "victim-" + strconv.Itoa(i), Expires: now.Add(time.Minute)},
		}) {
			t.Fatalf("victim save %d failed", i)
		}
	}
	for i := range 4 {
		if !svc.save(passkeyCeremony{
			userID:  "keeper",
			session: webauthn.SessionData{Challenge: "keeper-" + strconv.Itoa(i), Expires: now.Add(time.Minute)},
		}) {
			t.Fatalf("keeper save %d failed", i)
		}
	}
	svc.clearUser("victim")
	if len(svc.userChallenges["victim"]) != 0 {
		t.Fatalf("victim not cleared: challenges=%d", len(svc.userChallenges["victim"]))
	}
	for i := range maxPasskeyCeremoniesPerUser {
		if _, exists := svc.pending["victim-"+strconv.Itoa(i)]; exists {
			t.Fatalf("victim-%d still in pending after clearUser", i)
		}
	}
	if len(svc.userChallenges["keeper"]) != 4 {
		t.Fatalf("keeper count = %d, want 4", len(svc.userChallenges["keeper"]))
	}
	assertInvariants(svc)
	for i := range 4 {
		if _, ok := svc.take("keeper-"+strconv.Itoa(i), "keeper", "", "", false); !ok {
			t.Fatalf("keeper-%d take failed after clearing another user", i)
		}
	}
	assertInvariants(svc)
}
