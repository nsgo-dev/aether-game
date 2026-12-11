package progression_test

import (
	"strings"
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
	for _, m := range raidMembers {
		roles[m.Class%3]++
		// Raid Finder fill is AI companions, never fabricated players from other servers.
		if m.Human || m.Realm != progression.AICompanionRealm {
			t.Fatalf("Raid Finder fill member must be an AI companion: %+v", m)
		}
	}
	if roles != [3]int{2, 2, 6} {
		t.Fatalf("Raid Finder role distribution = %v, want [2 2 6]", roles)
	}

	// 2. ApplyMatchedRaidSquad activates a 10-player AI-filled raid party (not flagged cross-realm) & persists across Snapshot/Restore.
	p.ApplyMatchedRaidSquad(1, data.DiffHeroic, true, raidMembers)
	if !p.Party.Active || !p.Party.IsRaid || p.Party.CrossRealm || p.Party.TargetWing != data.RaidWingStart+1 || p.Party.TargetDiff != data.DiffHeroic {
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
	if !restored.Party.IsRaid || restored.Party.CrossRealm || len(restored.Party.Members) != 9 {
		t.Fatalf("restored raid party mismatch: %+v", restored.Party)
	}

	// 3. Join a board M+ listing -> an AI companion premade (labeled, not cross-realm), TargetDiff=M+. The listing's +7 does not hand the player a keystone: Mythic Ascent only runs keys the player owns.
	if _, err := restored.JoinCrossRealmListing(2); err != nil {
		t.Fatalf("JoinCrossRealmListing(2): %v", err)
	}
	for _, m := range restored.Party.Members {
		if m.Human || m.Realm != progression.AICompanionRealm {
			t.Fatalf("listing member must be labeled AI companion: %+v", m)
		}
	}
	if restored.Party.CrossRealm || restored.Party.Realm != progression.AICompanionRealm || restored.Party.TargetDiff != data.DiffMythicPlus || restored.ActiveKeystoneLevel() != 0 {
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
	// A real online character joins through InviteOnlinePlayer (the server only calls it for an accepted invite); the rest is AI companion fill, labeled as such.
	if err := restored.InviteOnlinePlayer("千夜", 1, 20); err != nil {
		t.Fatalf("InviteOnlinePlayer: %v", err)
	}
	added := restored.CrossRealmAutoFill(99)
	if added != 8 || len(restored.Party.Members) != 9 {
		t.Fatalf("CrossRealmAutoFill added=%d totalMembers=%d, want 8 and 9", added, len(restored.Party.Members))
	}
	for _, m := range restored.Party.Members {
		if m.Human != (m.Name == "千夜") {
			t.Fatalf("only the invited real character may be Human: %+v", m)
		}
		if !m.Human && m.Realm != progression.AICompanionRealm {
			t.Fatalf("AI fill member %q must be labeled %q, got realm %q", m.Name, progression.AICompanionRealm, m.Realm)
		}
	}
}

// The AI practice squads are fixed AI-companion groups: their titles, descriptions and realm must not claim cross-realm players, other realms, voice chat or an all-server board.
func TestCrossRealmListingsMakeNoCrossRealmClaims(t *testing.T) {
	banned := []string{"跨服", "语音", "全服", "冲榜", "风鸣群岛", "龙脊雪域", "星陨之巅", "翡翠圣域"}
	for _, l := range progression.CrossRealmListings {
		if l.Realm != progression.AICompanionRealm {
			t.Errorf("listing %s realm = %q, want %q", l.ID, l.Realm, progression.AICompanionRealm)
		}
		for _, text := range []string{l.Title, l.Desc} {
			for _, word := range banned {
				if strings.Contains(text, word) {
					t.Errorf("listing %s text %q claims %q", l.ID, text, word)
				}
			}
		}
	}
}
