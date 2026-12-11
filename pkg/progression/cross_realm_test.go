package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestRaidFinderAndCrossRealmPartyGrouping(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// 1. 10-player Raid Finder squad assembly produces exact 2T / 2H / 6D cross-realm roster!
	raidMembers := p.BuildMatchedRaidSquad(0, 42, nil)
	if len(raidMembers) != progression.MaxRaidCompanions {
		t.Fatalf("BuildMatchedRaidSquad len = %d, want 9", len(raidMembers))
	}
	var roles [3]int
	roles[0] = 1 // player is Tank
	crossRealmCount := 0
	for _, m := range raidMembers {
		roles[m.Class%3]++
		if m.Realm != "" && m.Realm != progression.LocalRealmName {
			crossRealmCount++
		}
	}
	if roles != [3]int{2, 2, 6} {
		t.Fatalf("Raid Finder role distribution = %v, want [2 2 6]", roles)
	}
	if crossRealmCount == 0 {
		t.Fatal("expected Raid Finder teammates to include cross-realm players")
	}

	// 2. ApplyMatchedRaidSquad activates 10-player Cross-Realm Raid Party & persists across Snapshot/Restore!
	p.ApplyMatchedRaidSquad(1, data.DiffHeroic, true, raidMembers)
	if !p.Party.Active || !p.Party.IsRaid || !p.Party.CrossRealm || p.Party.TargetWing != data.RaidWingStart+1 || p.Party.TargetDiff != data.DiffHeroic {
		t.Fatalf("unexpected raid party state: %+v", p.Party)
	}
	snap := p.Snapshot()
	restored, err := progression.NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !restored.Party.IsRaid || !restored.Party.CrossRealm || len(restored.Party.Members) != 9 {
		t.Fatalf("restored cross-realm raid party mismatch: %+v", restored.Party)
	}

	// 3. Join a Cross-Realm M+ Listing -> sets CrossRealm=true, Realm, TargetDiff=M+. The listing's +7 does not hand the player a keystone: Mythic+ only runs keys the player owns.
	listing, err := restored.JoinCrossRealmListing(2)
	if err != nil {
		t.Fatalf("JoinCrossRealmListing(2): %v", err)
	}
	if !restored.Party.CrossRealm || restored.Party.Realm != listing.Realm || restored.Party.TargetDiff != data.DiffMythicPlus || restored.ActiveKeystoneLevel() != 0 {
		t.Fatalf("unexpected cross-realm M+ join state: party=%+v key=%d", restored.Party, restored.ActiveKeystoneLevel())
	}

	// 4. Leave, create own squad, toggle Raid size, publish Cross-Realm Listing, invite "千夜-龙脊雪域", and CrossRealmAutoFill to 10/10!
	_ = restored.LeaveParty()
	restored.CreateParty(0, data.DiffHeroic)
	if !restored.TogglePartyRaidMode() || !restored.Party.IsRaid || restored.Party.TargetWing != data.RaidWingStart {
		t.Fatalf("TogglePartyRaidMode failed: %+v", restored.Party)
	}
	if !restored.ToggleCrossRealmListing() || !restored.Party.ListedCrossRealm || !restored.Party.CrossRealm {
		t.Fatalf("ToggleCrossRealmListing failed: %+v", restored.Party)
	}
	name, realm, err := restored.InviteCrossRealmPlayer("千夜-龙脊雪域")
	if err != nil || name != "千夜" || realm != "龙脊雪域" {
		t.Fatalf("InviteCrossRealmPlayer failed: name=%q realm=%q err=%v", name, realm, err)
	}
	added := restored.CrossRealmAutoFill(99)
	if added != 8 || len(restored.Party.Members) != 9 {
		t.Fatalf("CrossRealmAutoFill added=%d totalMembers=%d, want 8 and 9", added, len(restored.Party.Members))
	}
}
