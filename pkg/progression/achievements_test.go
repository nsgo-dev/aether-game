package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestAchievementSystemClaimTitleExplorationAndSnapshotRestore(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// 1. Starter character equips starter gear -> Ach #6 (整装待发) auto-completes & unlocks Title #1 (风起旅者).
	if p.Achievements.CompletedMask&(1<<6) == 0 {
		t.Fatalf("expected starter Ach #6 (整装待发) completed, mask=0x%x", p.Achievements.CompletedMask)
	}
	if !p.IsTitleUnlocked(1) {
		t.Fatal("expected starter Title #1 (风起旅者) unlocked via Ach #6")
	}
	goldBefore := p.Gold
	def, err := p.ClaimAchievement(6)
	if err != nil {
		t.Fatalf("ClaimAchievement(6): %v", err)
	}
	if p.Gold != goldBefore+def.RewardGold {
		t.Fatalf("expected Gold +%d, got %d->%d", def.RewardGold, goldBefore, p.Gold)
	}
	if _, err := p.ClaimAchievement(6); err == nil {
		t.Fatal("expected duplicate ClaimAchievement(6) to fail")
	}

	// 2. Equipping Title #1 applies live passive StatBonuses (+15 MaxHealth); locked Title #3 rejected.
	baseHP := p.StatBonuses().MaxHealth
	if _, err := p.EquipTitle(3); err == nil {
		t.Fatal("expected equipping locked Title #3 to fail")
	}
	if _, err := p.EquipTitle(1); err != nil {
		t.Fatalf("EquipTitle(1): %v", err)
	}
	if got := p.StatBonuses().MaxHealth; got != baseHP+15 {
		t.Fatalf("expected Title #1 to add +15 MaxHealth: base=%v got=%v", baseHP, got)
	}

	// 3. Complete all Windrise collectibles -> 100% biome exploration & claim 50%/100% milestones!
	for i, wp := range world.Waypoints {
		if wp.Region == world.BiomeWindrise {
			p.UnlockWaypoint(i)
		}
	}
	for i, ch := range world.Chests {
		if world.BiomeAt(ch.X, ch.Z).ID == world.BiomeWindrise {
			_, _ = p.OpenChest(i)
		}
	}
	for i, oc := range world.Skyseeds {
		if world.BiomeAt(oc.X, oc.Z).ID == world.BiomeWindrise {
			p.CollectSkyseed(i)
		}
	}
	for i, gn := range world.GatherNodes {
		if world.BiomeAt(gn.X, gn.Z).ID == world.BiomeWindrise {
			_, _ = p.GatherNode(i, uint64(i+1))
		}
	}
	bd := p.BiomeExploration(int(world.BiomeWindrise))
	if bd.Percent != 100 {
		t.Fatalf("expected Windrise exploration == 100%%, got %d%% (%+v)", bd.Percent, bd)
	}
	if _, g50, s50, err := p.ClaimBiomeExplorationMilestone(int(world.BiomeWindrise), 0); err != nil || g50 != 120 || s50 != 3 {
		t.Fatalf("ClaimBiomeExplorationMilestone(50%%): g=%d s=%d err=%v", g50, s50, err)
	}
	if _, g100, s100, err := p.ClaimBiomeExplorationMilestone(int(world.BiomeWindrise), 1); err != nil || g100 != 260 || s100 != 8 {
		t.Fatalf("ClaimBiomeExplorationMilestone(100%%): g=%d s=%d err=%v", g100, s100, err)
	}
	if _, _, _, err := p.ClaimBiomeExplorationMilestone(int(world.BiomeWindrise), 1); err == nil {
		t.Fatal("expected duplicate 100% milestone claim to fail")
	}

	// 4. ClaimAllAchievements claims newly reached exploration/gold achievements in one call!
	cnt, totG, totS := p.ClaimAllAchievements()
	if cnt < 3 || totG <= 0 || totS <= 0 {
		t.Fatalf("expected ClaimAllAchievements >= 3 rewards, got cnt=%d gold=%d shards=%d", cnt, totG, totS)
	}

	// 5. Snapshot -> Restore preserves full AchievementState & CareerStats.
	snap := p.Snapshot()
	p2, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile #2: %v", err)
	}
	if err := p2.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Achievements != p.Achievements {
		t.Fatalf("AchievementState round-trip mismatch:\ngot  = %+v\nwant = %+v", p2.Achievements, p.Achievements)
	}
}
