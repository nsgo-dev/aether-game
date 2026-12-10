package progression

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestRandomDungeonMatchmakerAndRewards(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := NewProfile(bundle, "星澜", 0) // Vanguard (Tank)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// 1. Role assignment prefers class role if selected, else Call-to-Arms.
	cta := CallToArmsMask()
	if got := AssignQueueRole(0, protocol.QueueRoleTank|protocol.QueueRoleDPS, cta); got != 0 {
		t.Fatalf("expected natural Tank role 0, got %d", got)
	}
	if got := AssignQueueRole(2, protocol.QueueRoleHealer|protocol.QueueRoleTank, cta); got != 0 {
		t.Fatalf("expected Tank Call-to-Arms role 0 when DPS not selected, got %d", got)
	}
	if got := AssignQueueRole(1, 0, cta); got != 1 {
		t.Fatalf("expected fallback natural Healer role 1 for empty mask, got %d", got)
	}

	// 2. Random wing rolling never repeats immediately consecutive wings.
	prev := prof.RollRandomWing(101)
	for i := range 12 {
		next := prof.RollRandomWing(uint64(200 + i*17))
		if next > 2 {
			t.Fatalf("rolled invalid wing %d", next)
		}
		if next == prev {
			t.Fatalf("rolled identical consecutive wing %d on iter %d", next, i)
		}
		prev = next
	}

	// 3. BuildMatchedSquad assembles full 5-player trinity (1T / 1H / 3D) with zero duplicates.
	squad := prof.BuildMatchedSquad(0, 42, nil)
	if len(squad) != MaxPartyCompanions {
		t.Fatalf("expected %d matched companions, got %d", MaxPartyCompanions, len(squad))
	}
	var roleCounts [3]int
	roleCounts[0] = 1 // player is Tank
	seen := map[string]bool{prof.Name: true}
	for _, m := range squad {
		if seen[m.Name] {
			t.Fatalf("duplicate matched member %q", m.Name)
		}
		seen[m.Name] = true
		roleCounts[m.Class%3]++
	}
	if roleCounts[0] != 1 || roleCounts[1] != 1 || roleCounts[2] != 3 {
		t.Fatalf("expected 1T/1H/3D trinity, got T=%d H=%d D=%d (%+v)", roleCounts[0], roleCounts[1], roleCounts[2], squad)
	}

	// 4. Existing partial party members are preserved when queuing.
	prof.CreateParty(0, 0)
	if _, err := prof.InvitePartyMember("自定义战友", 2, 11); err != nil {
		t.Fatalf("InvitePartyMember: %v", err)
	}
	partialSquad := prof.BuildMatchedSquad(0, 99, nil)
	foundCustom := false
	for _, m := range partialSquad {
		if m.Name == "自定义战友" {
			foundCustom = true
		}
	}
	if !foundCustom || len(partialSquad) != MaxPartyCompanions {
		t.Fatalf("expected partial party member preserved and filled to 4 companions, got %+v", partialSquad)
	}

	// 5. ApplyMatchedSquad activates party with Trinity Resonance.
	prof.ApplyMatchedSquad(2, 1, true, squad)
	if !prof.InParty() || !prof.HasPartyTrinity() || prof.Party.TargetWing != 2 || prof.Party.TargetDiff != 1 {
		t.Fatalf("ApplyMatchedSquad state mismatch: %+v", prof.Party)
	}

	// 6. First Random Dungeon clear awards daily 1.5x + Call-to-Arms bonus; second uses standard rate.
	g1, x1, s1, _ := prof.GrantRandomDungeonBonus(1, true)
	wantG1, wantX1, wantS1 := RandomDungeonBonus(1, true, true)
	if g1 != wantG1 || x1 != wantX1 || s1 != wantS1 {
		t.Fatalf("first bonus got (%d,%d,%d), want (%d,%d,%d)", g1, x1, s1, wantG1, wantX1, wantS1)
	}
	if prof.RandomDungeonClears != 1 || !prof.DailyRandomClaimed {
		t.Fatalf("expected RandomDungeonClears=1 DailyRandomClaimed=true, got (%d,%v)", prof.RandomDungeonClears, prof.DailyRandomClaimed)
	}

	g2, x2, s2, _ := prof.GrantRandomDungeonBonus(1, false)
	wantG2, wantX2, wantS2 := RandomDungeonBonus(1, false, false)
	if g2 != wantG2 || x2 != wantX2 || s2 != wantS2 || g2 >= g1 {
		t.Fatalf("second bonus got (%d,%d,%d), want (%d,%d,%d)", g2, x2, s2, wantG2, wantX2, wantS2)
	}

	// 7. Snapshot & Restore persist RandomDungeonClears and DailyRandomClaimed.
	snap := prof.Snapshot()
	restored, err := NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.RandomDungeonClears != 2 || !restored.DailyRandomClaimed {
		t.Fatalf("restored random clear stats mismatch: clears=%d daily=%v", restored.RandomDungeonClears, restored.DailyRandomClaimed)
	}
}
