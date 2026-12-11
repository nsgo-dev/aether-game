package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// Friends are real characters mirrored from the server friend registry (sim.SocialHub) through SyncFriends; a fresh character starts with no fake NPC friends or requests.
func TestFriendSystemSyncGiftsBondBlockAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := progression.NewProfile(bundle, "FriendTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if len(prof.Friends) != 0 || len(prof.FriendRequests) != 0 {
		t.Fatalf("a new character must not have seeded NPC friends (%d) or requests (%d)", len(prof.Friends), len(prof.FriendRequests))
	}

	// 1. Registry sync: two friends (one with a gift pending) and one incoming request.
	reqs := []progression.FriendRequestRecord{{Name: "青羽"}}
	if !prof.SyncFriends([]string{"岚雀", "白芷"}, map[string]bool{progression.CanonicalName("白芷"): true}, reqs) {
		t.Fatal("first sync must report a change")
	}
	if len(prof.Friends) != 2 || prof.Friends[0].GiftPending || !prof.Friends[1].GiftPending || len(prof.FriendRequests) != 1 {
		t.Fatalf("unexpected synced state: friends=%+v reqs=%+v", prof.Friends, prof.FriendRequests)
	}
	if prof.SyncFriends([]string{"岚雀", "白芷"}, map[string]bool{progression.CanonicalName("白芷"): true}, reqs) {
		t.Fatal("identical sync must report no change")
	}

	// 2. Gifts: sending raises affinity; claiming works only for the pending gift.
	affBefore := prof.TotalFriendAffinity()
	if _, err := prof.SendFriendGift(0); err != nil {
		t.Fatalf("SendFriendGift: %v", err)
	}
	if _, err := prof.SendFriendGift(0); err == nil {
		t.Fatal("a friend can only be gifted once per day")
	}
	if _, _, _, _, err := prof.ClaimFriendGift(0); err == nil {
		t.Fatal("claim without a pending gift must fail")
	}
	if !prof.CanClaimFriendGift(1) {
		t.Fatal("pending gift from friend 1 must be claimable")
	}
	goldBefore := prof.Gold
	if _, gold, _, _, err := prof.ClaimFriendGift(1); err != nil || gold <= 0 || prof.Gold <= goldBefore {
		t.Fatalf("ClaimFriendGift(1): gold=%d err=%v", gold, err)
	}
	if prof.TotalFriendAffinity() <= affBefore {
		t.Fatalf("gifts must raise affinity: %d -> %d", affBefore, prof.TotalFriendAffinity())
	}

	// 3. Affinity survives a re-sync of the same friends; a removed friend disappears.
	aff := prof.Friends[0].Affinity
	prof.SyncFriends([]string{"白芷", "岚雀"}, nil, nil)
	if i := prof.FriendIndex("岚雀"); i != 1 || prof.Friends[i].Affinity != aff {
		t.Fatalf("re-sync must keep affinity: idx=%d friends=%+v", i, prof.Friends)
	}

	// 4. Block & Unblock: a blocked friend's gift is never pending.
	if _, blocked, err := prof.ToggleBlockFriend(0); err != nil || !blocked || !prof.IsBlocking("白芷") {
		t.Fatalf("ToggleBlockFriend(0) block: blocked=%v err=%v", blocked, err)
	}
	prof.SyncFriends([]string{"白芷", "岚雀"}, map[string]bool{progression.CanonicalName("白芷"): true}, nil)
	if prof.Friends[0].GiftPending {
		t.Fatal("blocked friend must not have a pending gift")
	}
	if _, blocked, err := prof.ToggleBlockFriend(0); err != nil || blocked {
		t.Fatalf("ToggleBlockFriend(0) unblock: blocked=%v err=%v", blocked, err)
	}

	// 5. Snapshot & Restore preserves Friends and Affinity.
	snap := prof.Snapshot()
	restored, err := progression.NewProfile(bundle, "FriendTester", 0)
	if err != nil {
		t.Fatalf("NewProfile(restore): %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(restored.Friends) != len(prof.Friends) || restored.TotalFriendAffinity() != prof.TotalFriendAffinity() {
		t.Fatalf("restored friends mismatch: len=%d/%d aff=%d/%d", len(restored.Friends), len(prof.Friends), restored.TotalFriendAffinity(), prof.TotalFriendAffinity())
	}
	prof.SyncFriends(nil, nil, nil)
	if len(prof.Friends) != 0 {
		t.Fatalf("removing every friend in the registry must clear the list, got %+v", prof.Friends)
	}
}
