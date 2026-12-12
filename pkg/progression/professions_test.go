package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/world"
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

func TestProfessionsRecipesCatalogSpecsReagentBankAndBatch5(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}

	// 1. Validate every profession recipe has valid items, every crafting discipline has at least 6 recipes and gathering professions have none.
	var counts [data.ProfessionCount]int
	for i, rec := range data.ProfessionRecipes {
		if _, ok := b.Items.Item(rec.OutputItem); !ok {
			t.Fatalf("recipe #%d (%s) unknown OutputItem %q", i, rec.ID, rec.OutputItem)
		}
		for _, ing := range rec.Inputs {
			if _, ok := b.Items.Item(ing.ItemID); !ok {
				t.Fatalf("recipe #%d (%s) unknown Input %q", i, rec.ID, ing.ItemID)
			}
		}
		counts[rec.Profession]++
	}
	for prof := range uint8(data.ProfessionCount) {
		if data.IsGatheringProfession(prof) {
			if counts[prof] != 0 {
				t.Fatalf("gathering profession %d must not own recipes, got %d", prof, counts[prof])
			}
			continue
		}
		if counts[prof] < 6 {
			t.Fatalf("expected at least 6 recipes for crafting profession %d, got %d", prof, counts[prof])
		}
	}

	p, err := progression.NewProfile(b, "匠魂", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 5000
	for i := range data.ProfessionCount {
		p.Professions.Levels[i] = 15
	}

	// 2. Reagent Bank Crafting: move all materials to Bank and craft directly from Warehouse!
	_, _ = p.Bag.Add("sunleaf-herb", 20)
	_, _ = p.DepositAllMaterialsToBank()
	if p.Bag.Count("sunleaf-herb") != 0 || p.Bank.Count("sunleaf-herb") < 20 {
		t.Fatalf("expected sunleaf-herb moved to bank: bag=%d bank=%d", p.Bag.Count("sunleaf-herb"), p.Bank.Count("sunleaf-herb"))
	}
	craftRes, err := p.CraftProfessionRecipe(0, 5, 777) // Batch x5 Health Potion
	if err != nil {
		t.Fatalf("CraftProfessionRecipe x5 from Reagent Bank: %v", err)
	}
	if !craftRes.UsedBankMats || craftRes.OutputQty < 15 {
		t.Fatalf("expected UsedBankMats=true and OutputQty>=15, got %+v", craftRes)
	}

	// 3. Specializations boost passives, discounts, and gathering perks.
	baseStats := p.ProfessionStatBonuses()
	if name, err := p.SelectProfessionSpec(data.ProfBlacksmithing, 1); err != nil || name == "" {
		t.Fatalf("SelectProfessionSpec(BS, 1): name=%q err=%v", name, err)
	}
	bsSpec1Stats := p.ProfessionStatBonuses()
	if bsSpec1Stats.PowerBonus <= baseStats.PowerBonus {
		t.Fatalf("expected BS Spec 1 to boost PowerBonus: before=%.2f after=%.2f", baseStats.PowerBonus, bsSpec1Stats.PowerBonus)
	}
	if _, err := p.SelectProfessionSpec(data.ProfAlchemy, 2); err != nil {
		t.Fatalf("SelectProfessionSpec(Alchemy, 2): %v", err)
	}
	recFlask := data.ProfessionRecipes[20]
	if eff := p.EffectiveRecipeGoldCost(recFlask); eff >= recFlask.GoldCost {
		t.Fatalf("expected Alchemy Spec 2 gold discount: base=%d eff=%d", recFlask.GoldCost, eff)
	}

	// 4. Gathering Spec 2 guarantees bonus rare drop & +50% Gold.
	if _, err := p.SelectProfessionSpec(data.ProfGathering, 2); err != nil {
		t.Fatalf("SelectProfessionSpec(Gathering, 2): %v", err)
	}
	gRes, err := p.GatherNode(0, 12345)
	if err != nil {
		t.Fatalf("GatherNode with Spec 2: %v", err)
	}
	if gRes.BonusQty < 1 {
		t.Fatalf("expected Gathering Spec 2 guaranteed bonus drop, got %+v", gRes)
	}

	// 5. Snapshot -> Restore round-trip preserves Specs.
	snap := p.Snapshot()
	p2, _ := progression.NewProfile(b, "匠魂", 0)
	if err := p2.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Professions.Specs != p.Professions.Specs {
		t.Fatalf("Specs round-trip mismatch: got=%+v want=%+v", p2.Professions.Specs, p.Professions.Specs)
	}
}

// rarityTier is the item-level tier of an item: the client's item level adds a fixed step per rarity tag (see apps/client itemLevelForID), so common, rare, epic and legendary are tiers 0..3.
func rarityTier(tags []string) int {
	tier := 0
	for _, tag := range tags {
		switch tag {
		case "rare":
			tier = max(tier, 1)
		case "epic":
			tier = max(tier, 2)
		case "legendary":
			tier = max(tier, 3)
		}
	}
	return tier
}

// TestProfessionCatalogDepth checks the profession catalog: at least 3 gathering and 3 crafting professions, at least 40 recipes whose skill requirements reach the top of the 1..100 skill range, every recipe consuming a material that a gather node yields, consumables among the outputs, and crafted gear at most one item-level tier away from the best gear of the dungeon loot table it is tuned against.
func TestProfessionCatalogDepth(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	gathering, crafting := 0, 0
	for prof := range data.ProfessionCount {
		if data.IsGatheringProfession(prof) {
			gathering++
		} else {
			crafting++
		}
	}
	if gathering < 3 || crafting < 3 {
		t.Fatalf("%d gathering and %d crafting professions, want at least 3 of each", gathering, crafting)
	}
	if len(data.ProfessionRecipes) < 40 {
		t.Fatalf("%d profession recipes, want at least 40", len(data.ProfessionRecipes))
	}

	gathered := map[string]bool{}
	for _, n := range world.GatherNodes {
		gathered[n.ItemID] = true
		if n.BonusItem != "" {
			gathered[n.BonusItem] = true
		}
	}
	bestDungeonTier := map[string]int{}
	for _, tbl := range b.LootDoc.Tables {
		for _, e := range tbl.Entries {
			if def, ok := b.Items.Item(e.Item); ok && def.Equip != "" {
				bestDungeonTier[tbl.Name] = max(bestDungeonTier[tbl.Name], rarityTier(def.Tags))
			}
		}
	}
	maxReq, consumables, gear := uint16(0), 0, 0
	for i, rec := range data.ProfessionRecipes {
		maxReq = max(maxReq, rec.ReqLevel)
		usesGathered := false
		for _, ing := range rec.Inputs {
			usesGathered = usesGathered || gathered[ing.ItemID]
		}
		if !usesGathered {
			t.Errorf("recipe #%d %s uses no gathered material", i, rec.ID)
		}
		out, ok := b.Items.Item(rec.OutputItem)
		if !ok {
			t.Fatalf("recipe #%d %s outputs unknown item %q", i, rec.ID, rec.OutputItem)
		}
		if out.HasTag("consumable") {
			consumables++
		}
		if out.Equip == "" {
			continue
		}
		gear++
		dungeonTier, ok := bestDungeonTier[rec.DungeonTable]
		if !ok {
			t.Errorf("gear recipe #%d %s names no dungeon loot table with gear (DungeonTable %q)", i, rec.ID, rec.DungeonTable)
			continue
		}
		if d := rarityTier(out.Tags) - dungeonTier; d > 1 || d < -1 {
			t.Errorf("gear recipe #%d %s makes tier %d gear, the %s dungeon drops tier %d", i, rec.ID, rarityTier(out.Tags), rec.DungeonTable, dungeonTier)
		}
	}
	if maxReq < 90 || maxReq > progression.MaxProfessionLevel {
		t.Errorf("highest recipe requirement is skill %d, want 90..%d", maxReq, progression.MaxProfessionLevel)
	}
	if consumables < 10 || gear < 6 {
		t.Errorf("%d consumable and %d gear recipes, want at least 10 and 6", consumables, gear)
	}
}

// TestProfessionSkillGatesSkillUpsAndPersistence checks that gather nodes and recipes refuse characters below their skill requirement, that a gray action (40+ skill above the requirement) still yields but teaches nothing, that skill caps at 100, and that the Herbalism and Fishing skills survive a snapshot round trip.
func TestProfessionSkillGatesSkillUpsAndPersistence(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "匠魂", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 100_000
	gated, gray := -1, -1
	for i, n := range world.GatherNodes {
		if n.ReqSkill >= 40 && gated < 0 {
			gated = i
		}
		if n.ReqSkill == 1 && n.Skill == world.GatherSkillHerbalism && gray < 0 {
			gray = i
		}
	}
	if gated < 0 || gray < 0 {
		t.Fatal("gather node table lacks a high-skill node or a skill-1 herb node")
	}
	if _, err := p.GatherNode(gated, 1); err == nil {
		t.Fatalf("node %s gathered at skill 1, needs %d", world.GatherNodes[gated].ID, world.GatherNodes[gated].ReqSkill)
	}

	// Herbalism at 60 is 59 above the skill-1 herb node: the harvest yields but never teaches.
	p.Professions.Levels[data.ProfHerbalism] = 60
	xpBefore := p.Professions.XPs[data.ProfHerbalism]
	res, err := p.GatherNode(gray, 7)
	if err != nil {
		t.Fatalf("gray gather: %v", err)
	}
	if res.Quantity <= 0 || res.SkillUpChance != 0 || res.SkillUp || res.SkillXP != 0 || p.Professions.XPs[data.ProfHerbalism] != xpBefore {
		t.Fatalf("gray gather should yield without skill-up: %+v", res)
	}
	if res.Profession != data.ProfHerbalism {
		t.Fatalf("herb node harvested with profession %d, want Herbalism", res.Profession)
	}

	// A recipe above the current skill is refused and consumes nothing.
	top := -1
	for i, rec := range data.ProfessionRecipes {
		if rec.ReqLevel >= 90 {
			top = i
			break
		}
	}
	if top < 0 {
		t.Fatal("no recipe needs skill 90+")
	}
	rec := data.ProfessionRecipes[top]
	for _, ing := range rec.Inputs {
		_, _ = p.Bag.Add(ing.ItemID, ing.Count)
	}
	goldBefore := p.Gold
	if _, err := p.CraftProfessionRecipe(top, 1, 3); err == nil {
		t.Fatalf("recipe %s crafted at skill %d, needs %d", rec.ID, p.Professions.Levels[rec.Profession], rec.ReqLevel)
	}
	if p.Gold != goldBefore || p.Bag.Count(rec.Inputs[0].ItemID) < rec.Inputs[0].Count {
		t.Fatal("a refused craft consumed gold or materials")
	}
	p.Professions.Levels[rec.Profession] = rec.ReqLevel
	out, err := p.CraftProfessionRecipe(top, 1, 3)
	if err != nil {
		t.Fatalf("recipe %s at its required skill: %v", rec.ID, err)
	}
	if out.OutputQty < rec.OutputCount || out.SkillUpChance != 100 {
		t.Fatalf("craft at the requirement should yield and always teach: %+v", out)
	}

	// Training caps every profession at skill 100.
	for range 2000 {
		p.Gold = 1000
		if _, _, err := p.TrainProfession(data.ProfFishing); err != nil {
			break
		}
	}
	if got := p.Professions.Levels[data.ProfFishing]; got != progression.MaxProfessionLevel {
		t.Fatalf("Fishing capped at %d, want %d", got, progression.MaxProfessionLevel)
	}

	restored, err := progression.NewProfile(b, "匠魂", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(p.Snapshot()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.Professions.Levels != p.Professions.Levels || restored.Professions.XPs != p.Professions.XPs {
		t.Fatalf("profession skills lost in the round trip: %+v vs %+v", restored.Professions.Levels, p.Professions.Levels)
	}
	skills := restored.ProfessionSkills()
	if len(skills) != int(data.ProfessionCount) || skills[data.ProfHerbalism].Level != 60 || skills[data.ProfFishing].Level != progression.MaxProfessionLevel {
		t.Fatalf("ProfessionSkills = %+v", skills)
	}
}

// TestTutorialAndLastZonePersistAcrossRelog checks that tutorial progress and the last zone survive a snapshot round trip, that steps only advance in order, and that a skipped or finished tutorial never becomes active again.
func TestTutorialAndLastZonePersistAcrossRelog(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "新兵", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if !p.Tutorial.Active() || p.Tutorial.Step != 0 {
		t.Fatalf("a new character starts the tutorial at step 0, got %+v", p.Tutorial)
	}
	if p.CompleteTutorialStep(2) {
		t.Fatal("a later step completed out of order")
	}
	if !p.CompleteTutorialStep(0) || !p.CompleteTutorialStep(1) {
		t.Fatal("steps 0 and 1 did not complete in order")
	}
	if !p.SetLastZone("dragonfrost") || p.SetLastZone("dragonfrost") || p.SetLastZone("") {
		t.Fatal("SetLastZone should report only real changes")
	}

	relog := func(src *progression.Profile) *progression.Profile {
		t.Helper()
		dst, err := progression.NewProfile(b, "新兵", 0)
		if err != nil {
			t.Fatalf("NewProfile: %v", err)
		}
		if err := dst.Restore(src.Snapshot()); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		return dst
	}
	r := relog(p)
	if r.Tutorial != p.Tutorial || r.Tutorial.Step != 2 || r.LastZone != "dragonfrost" {
		t.Fatalf("relog lost state: tutorial %+v last zone %q", r.Tutorial, r.LastZone)
	}
	for step := uint8(2); step < 7; step++ {
		if !r.CompleteTutorialStep(step) {
			t.Fatalf("step %d did not complete", step)
		}
	}
	if !r.Tutorial.Done || r.Tutorial.Active() || r.SkipTutorial() == nil {
		t.Fatalf("finished tutorial state %+v", r.Tutorial)
	}
	if rr := relog(r); rr.Tutorial.Active() || !rr.Tutorial.Done {
		t.Fatalf("a finished tutorial came back after relog: %+v", rr.Tutorial)
	}

	s, err := progression.NewProfile(b, "跳过", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if err := s.SkipTutorial(); err != nil {
		t.Fatalf("SkipTutorial: %v", err)
	}
	if s.CompleteTutorialStep(0) {
		t.Fatal("a skipped tutorial advanced")
	}
	if rs := relog(s); rs.Tutorial.Active() || !rs.Tutorial.Skipped {
		t.Fatalf("a skipped tutorial came back after relog: %+v", rs.Tutorial)
	}
}
