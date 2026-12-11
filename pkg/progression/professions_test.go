package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestProfessionsGatheringCraftingTrainingAndStatPassives(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 500

	// 1. Harvest Dawnport Ore Vein (node 0) -> grants iron-ore, Gold, and Gathering XP; duplicate gather blocked until refresh.
	oreBefore := p.Bag.Count("iron-ore")
	res, err := p.GatherNode(0, 42)
	if err != nil {
		t.Fatalf("GatherNode(0): %v", err)
	}
	if res.Quantity < 3 || p.Bag.Count("iron-ore") != oreBefore+res.Quantity || p.Professions.TotalGathered != 1 {
		t.Fatalf("unexpected gather yield: %+v bagOre=%d", res, p.Bag.Count("iron-ore"))
	}
	if _, err := p.GatherNode(0, 43); err == nil {
		t.Fatal("expected duplicate gather on harvested node to be rejected")
	}
	p.RefreshGatherNodes()
	if _, err := p.GatherNode(0, 44); err != nil {
		t.Fatalf("expected gather to succeed after RefreshGatherNodes: %v", err)
	}

	// 2. Craft across all 5 crafting disciplines (Alchemy, Blacksmithing, Engineering, Cooking, Artificing)!
	alchPotBefore := p.Bag.Count("health-potion")
	if _, err := p.CraftProfessionRecipe(0, 1, 101); err != nil { // Alchemy: health-potion x3
		t.Fatalf("Craft Alchemy: %v", err)
	}
	if p.Bag.Count("health-potion") < alchPotBefore+3 {
		t.Fatalf("expected >= +3 health-potion from Alchemy, got %d -> %d", alchPotBefore, p.Bag.Count("health-potion"))
	}

	shardBefore := p.Bag.Count("aether-shard")
	if _, err := p.CraftProfessionRecipe(4, 1, 102); err != nil { // Blacksmithing: aether-shard x4
		t.Fatalf("Craft Blacksmithing: %v", err)
	}
	if p.Bag.Count("aether-shard") < shardBefore+4 {
		t.Fatalf("expected >= +4 aether-shard from Blacksmithing")
	}

	hasteBefore := p.Bag.Count("scroll-haste")
	if _, err := p.CraftProfessionRecipe(8, 1, 103); err != nil { // Engineering: scroll-haste x2
		t.Fatalf("Craft Engineering: %v", err)
	}
	if p.Bag.Count("scroll-haste") < hasteBefore+2 {
		t.Fatalf("expected >= +2 scroll-haste from Engineering")
	}

	fishDishBefore := p.Bag.Count("cooked-frostfish")
	if _, err := p.CraftProfessionRecipe(12, 1, 104); err != nil { // Cooking: cooked-frostfish x3
		t.Fatalf("Craft Cooking: %v", err)
	}
	if p.Bag.Count("cooked-frostfish") < fishDishBefore+3 {
		t.Fatalf("expected >= +3 cooked-frostfish from Cooking")
	}

	rubyBefore := p.Bag.Count("gem-ruby")
	if _, err := p.CraftProfessionRecipe(16, 1, 105); err != nil { // Artificing: gem-ruby x1
		t.Fatalf("Craft Artificing: %v", err)
	}
	if p.Bag.Count("gem-ruby") < rubyBefore+1 {
		t.Fatalf("expected >= +1 gem-ruby from Artificing")
	}

	// 3. Train Blacksmithing & Cooking -> verify level-up increases real StatBonuses()!
	baseStats := p.StatBonuses()
	newLv, leveled, err := p.TrainProfession(data.ProfBlacksmithing)
	if err != nil || !leveled || newLv < 2 {
		t.Fatalf("TrainProfession(Blacksmithing): lv=%d leveled=%v err=%v", newLv, leveled, err)
	}
	_, _, err = p.TrainProfession(data.ProfCooking)
	if err != nil {
		t.Fatalf("TrainProfession(Cooking): %v", err)
	}
	afterStats := p.StatBonuses()
	if afterStats.PowerBonus <= baseStats.PowerBonus || afterStats.MaxHealth <= baseStats.MaxHealth {
		t.Fatalf("expected Blacksmithing & Cooking passives to raise Power & MaxHP: before=%+v after=%+v", baseStats, afterStats)
	}

	// 4. Snapshot -> Restore round-trip preserves full ProfessionState.
	snap := p.Snapshot()
	p2, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile #2: %v", err)
	}
	if err := p2.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Professions != p.Professions {
		t.Fatalf("ProfessionState round-trip mismatch: got=%+v want=%+v", p2.Professions, p.Professions)
	}
}
