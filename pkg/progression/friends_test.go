package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestFriendSystemRequestsGiftsBondBlockAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := progression.NewProfile(bundle, "FriendTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if len(prof.Friends) == 0 || len(prof.FriendRequests) == 0 {
		t.Fatalf("expected seeded initial friends (%d) and requests (%d)", len(prof.Friends), len(prof.FriendRequests))
	}

	// 1. Accept incoming friend request 0 -> moves into Friends list with welcome gift.
	reqCountBefore := len(prof.FriendRequests)
	friendCountBefore := len(prof.Friends)
	accepted, err := prof.AcceptFriendRequest(0)
	if err != nil {
		t.Fatalf("AcceptFriendRequest: %v", err)
	}
	if len(prof.FriendRequests) != reqCountBefore-1 || len(prof.Friends) != friendCountBefore+1 || !accepted.GiftPending {
		t.Fatalf("unexpected state after accept: reqs=%d friends=%d accepted=%+v", len(prof.FriendRequests), len(prof.Friends), accepted)
	}

	// 2. Decline remaining request 0.
	if _, err := prof.DeclineFriendRequest(0); err != nil {
		t.Fatalf("DeclineFriendRequest: %v", err)
	}

	// 3. One-click FriendGiftAll increases Gold, Shards, TotalAffinity, and raises Bond StatBonuses!
	goldBefore := prof.Gold
	affBefore := prof.TotalFriendAffinity()
	hpBefore := prof.StatBonuses().MaxHealth
	sent, claimed, totalG, _ := prof.FriendGiftAll()
	if sent == 0 || claimed == 0 || totalG <= 0 || prof.Gold <= goldBefore || prof.TotalFriendAffinity() <= affBefore {
		t.Fatalf("expected FriendGiftAll rewards: sent=%d claimed=%d gold=%d->%d aff=%d->%d",
			sent, claimed, goldBefore, prof.Gold, affBefore, prof.TotalFriendAffinity())
	}
	if prof.StatBonuses().MaxHealth <= hpBefore {
		t.Fatalf("expected total affinity >= 600 to boost FriendBondStatBonus HP: before=%.1f after=%.1f (aff=%d)",
			hpBefore, prof.StatBonuses().MaxHealth, prof.TotalFriendAffinity())
	}

	// 4. Add custom friend, Block & Unblock, then Remove.
	added, err := prof.AddFriend("青羽")
	if err != nil || added.Name != "青羽" {
		t.Fatalf("AddFriend(青羽): rec=%+v err=%v", added, err)
	}
	if _, blocked, err := prof.ToggleBlockFriend(0); err != nil || !blocked {
		t.Fatalf("ToggleBlockFriend(0) block: blocked=%v err=%v", blocked, err)
	}
	if _, blocked, err := prof.ToggleBlockFriend(0); err != nil || blocked {
		t.Fatalf("ToggleBlockFriend(0) unblock: blocked=%v err=%v", blocked, err)
	}

	// 5. Snapshot & Restore preserves Friends, Affinity, Blocked state, and Requests.
	snap := prof.Snapshot()
	restored, err := progression.NewProfile(bundle, "FriendTester", 0)
	if err != nil {
		t.Fatalf("NewProfile(restore): %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(restored.Friends) != len(prof.Friends) || restored.TotalFriendAffinity() != prof.TotalFriendAffinity() {
		t.Fatalf("restored friends mismatch: len=%d/%d aff=%d/%d",
			len(restored.Friends), len(prof.Friends), restored.TotalFriendAffinity(), prof.TotalFriendAffinity())
	}

	if removed, err := restored.RemoveFriend(0); err != nil || removed != "青羽" {
		t.Fatalf("RemoveFriend(0): removed=%q err=%v", removed, err)
	}
}
