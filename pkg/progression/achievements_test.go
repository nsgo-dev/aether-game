package progression_test

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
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

// TestAchievementCatalogBreadthAndCommandSpace pins the catalog shape: at least 40 achievements spanning exploration, combat, dungeons, PvP, professions and social play, at least 10 that grant a title, mount, pet or outfit, every title reachable from exactly one achievement, and every index addressable by the claim and equip command ranges.
func TestAchievementCatalogBreadthAndCommandSpace(t *testing.T) {
	if progression.AchievementCount < 40 {
		t.Fatalf("%d achievements, want >= 40", progression.AchievementCount)
	}
	if progression.AchievementCount > int(protocol.AchActClaimAll) || int(protocol.AchActEquipTitleBase)+len(progression.TitleCatalog) >= int(protocol.AchActClaimExploreBase) {
		t.Fatalf("command space: %d achievements below claim-all %d, titles up to %d below explore base %d", progression.AchievementCount, protocol.AchActClaimAll, int(protocol.AchActEquipTitleBase)+len(progression.TitleCatalog), protocol.AchActClaimExploreBase)
	}
	cats := map[string]int{}
	cosmetic := 0
	ids := map[string]bool{}
	titleSources := map[uint8]string{}
	for i, def := range progression.AchievementCatalog {
		if int(def.Idx) != i || def.ID == "" || ids[def.ID] || def.Target == 0 || def.Title == "" || def.Desc == "" {
			t.Errorf("catalog[%d] = %+v: index, id, target or text invalid", i, def)
		}
		ids[def.ID] = true
		cats[def.Category]++
		if def.GrantsCosmetic() {
			cosmetic++
		}
		if def.UnlockTitleID > 0 {
			td, ok := progression.TitleByID(def.UnlockTitleID)
			if !ok || td.SourceAchID != def.ID || titleSources[def.UnlockTitleID] != "" {
				t.Errorf("achievement %s unlocks title %d whose source is %q", def.ID, def.UnlockTitleID, td.SourceAchID)
			}
			titleSources[def.UnlockTitleID] = def.ID
		}
		if _, ok := progression.MountByID(def.RewardMount); def.RewardMount > 0 && !ok {
			t.Errorf("achievement %s rewards unknown mount %d", def.ID, def.RewardMount)
		}
		if def.RewardPet > len8(progression.BattlePetCatalog[:]) || (def.RewardOutfit > 0) != (def.RewardOutfitName != "") || def.RewardOutfit > 12 {
			t.Errorf("achievement %s has an invalid pet or outfit reward", def.ID)
		}
	}
	for _, c := range []string{progression.AchCatExplore, progression.AchCatCombat, progression.AchCatDungeon, progression.AchCatPvP, progression.AchCatProfession, progression.AchCatSocial} {
		if cats[c] < 3 {
			t.Errorf("category %s has %d achievements, want >= 3", c, cats[c])
		}
	}
	if cosmetic < 10 {
		t.Errorf("%d achievements grant a title, mount, pet or outfit, want >= 10", cosmetic)
	}
	if len(titleSources) != len(progression.TitleCatalog) {
		t.Errorf("%d of %d titles have a source achievement", len(titleSources), len(progression.TitleCatalog))
	}
	for id, want := range map[string]int{"wp-all": len(world.Waypoints), "chest-all": len(world.Chests), "skyseed-all": len(world.Skyseeds)} {
		for _, def := range progression.AchievementCatalog {
			if def.ID == id && int(def.Target) != want {
				t.Errorf("%s target %d, world has %d", id, def.Target, want)
			}
		}
	}
}

func len8[T any](s []T) uint8 { return uint8(len(s)) }

// TestExtendedAchievementsCompleteFromServerStateAndGrantRewards sets each persisted counter the new achievements read to its target, checks that none of them was complete before and all are after, then claims everything and checks the mounts, pet, outfits and titles land on the profile and survive a snapshot round trip with mask bits above 31.
func TestExtendedAchievementsCompleteFromServerStateAndGrantRewards(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "成就家", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.EnsureProfessionsInitialized()
	p.EnsurePetsInitialized()
	p.EnsureRealmInitialized()
	p.EvaluateAchievements()
	const first = 24
	for i := first; i < progression.AchievementCount; i++ {
		if p.Achievements.CompletedMask&(1<<i) != 0 {
			t.Fatalf("achievement %s complete on a fresh character", progression.AchievementCatalog[i].ID)
		}
	}

	p.DungeonClears = map[string]int{"aether-spire:0": 8, "frostspire-sanctum:1": 1, "astral-citadel:2": 1}
	p.RandomDungeonClears = 3
	p.Instance.BestKeyLevel = 2
	p.Instance.RaidClears[0] = 1
	p.Achievements.Stats.BossKills = 25
	p.Realm.ArenaWins = 10
	p.Realm.ArenaRating = 1500
	p.Realm.BGWins = 3
	p.Realm.DuelWins = 5
	for _, name := range []string{"甲", "乙", "丙", "丁", "戊"} {
		p.Friends = append(p.Friends, progression.FriendRecord{Name: name})
	}
	p.Guild.Name = "晨风"
	p.Achievements.Stats.GuildDonates = 5
	p.Achievements.Stats.MailsClaimed = 5
	p.UnlockedWaypoints = map[string]bool{}
	for _, wp := range world.Waypoints {
		p.UnlockedWaypoints[wp.ID] = true
	}
	p.OpenedChests = map[string]bool{}
	for _, c := range world.Chests {
		p.OpenedChests[c.ID] = true
	}
	p.CollectedSkyseeds = map[string]bool{}
	for _, s := range world.Skyseeds {
		p.CollectedSkyseeds[s.ID] = true
	}
	p.Achievements.Stats.TotalKills = 100
	p.Achievements.Stats.TotalCrits = 200
	p.Professions.TotalGathered = 50
	p.Professions.TotalCrafted = 25
	p.Realm.HomeHarvestCount = 10

	p.EvaluateAchievements()
	for i := first; i < progression.AchievementCount; i++ {
		def := progression.AchievementCatalog[i]
		if got := p.AchievementProgress(uint8(i)); got < def.Target {
			t.Errorf("%s progress %d, want >= %d", def.ID, got, def.Target)
		}
		if p.Achievements.CompletedMask&(1<<i) == 0 {
			t.Errorf("%s not complete at its target", def.ID)
		}
	}

	if n, _, _ := p.ClaimAllAchievements(); n < progression.AchievementCount-first {
		t.Fatalf("claimed %d rewards, want >= %d", n, progression.AchievementCount-first)
	}
	for _, def := range progression.AchievementCatalog[first:] {
		if def.RewardMount > 0 && !p.IsMountUnlocked(def.RewardMount) {
			t.Errorf("%s: mount %d not unlocked", def.ID, def.RewardMount)
		}
		if def.RewardPet > 0 && !p.IsBattlePetUnlocked(def.RewardPet) {
			t.Errorf("%s: pet %d not unlocked", def.ID, def.RewardPet)
		}
		if def.RewardOutfit > 0 && p.UnlockedOutfits&(1<<(def.RewardOutfit-1)) == 0 {
			t.Errorf("%s: outfit %d not unlocked", def.ID, def.RewardOutfit)
		}
		if def.UnlockTitleID > 0 && !p.IsTitleUnlocked(def.UnlockTitleID) {
			t.Errorf("%s: title %d not unlocked", def.ID, def.UnlockTitleID)
		}
	}
	if p.Achievements.ClaimedMask>>32 == 0 {
		t.Fatal("no claimed bit above 31")
	}
	p2, err := progression.NewProfile(b, "成就家", 0)
	if err != nil {
		t.Fatalf("NewProfile #2: %v", err)
	}
	if err := p2.Restore(p.Snapshot()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Achievements.CompletedMask != p.Achievements.CompletedMask || p2.Achievements.ClaimedMask != p.Achievements.ClaimedMask {
		t.Fatalf("64-bit masks lost in the snapshot: %#x/%#x vs %#x/%#x", p2.Achievements.CompletedMask, p2.Achievements.ClaimedMask, p.Achievements.CompletedMask, p.Achievements.ClaimedMask)
	}
}

// TestLegacyAchievementMasksDecodeIntoTheWiderFields keeps saves written while the masks were uint32 loading unchanged.
func TestLegacyAchievementMasksDecodeIntoTheWiderFields(t *testing.T) {
	var st progression.AchievementState
	if err := json.Unmarshal([]byte(`{"initialized":true,"completedMask":4294967295,"claimedMask":64}`), &st); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if st.CompletedMask != 0xFFFFFFFF || st.ClaimedMask != 64 {
		t.Fatalf("legacy masks decoded as %#x / %#x", st.CompletedMask, st.ClaimedMask)
	}
}
