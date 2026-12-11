package progression_test

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestProgressionLootPityQuestsEquipAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}

	p, err := progression.NewProfile(bundle, "Lumine", 2)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// Quests are accepted from their giver and turned in before the next step opens: entering the spire completes enter-spire, and turning it in unlocks slay-sentinel.
	if _, err := p.AcceptQuest(p.QuestIndexByID("enter-spire")); err != nil {
		t.Fatalf("AcceptQuest(enter-spire): %v", err)
	}
	enterRes := p.OnEnterDungeon()
	if !slices.Contains(enterRes.CompletedQuests, "enter-spire") {
		t.Fatalf("expected enter-spire completion, got %v", enterRes.CompletedQuests)
	}
	if _, _, _, _, _, err := p.ClaimQuest(p.QuestIndexByID("enter-spire")); err != nil {
		t.Fatalf("ClaimQuest(enter-spire): %v", err)
	}
	if _, err := p.AcceptQuest(p.QuestIndexByID("slay-sentinel")); err != nil {
		t.Fatalf("AcceptQuest(slay-sentinel): %v", err)
	}

	// Defeating the sentinel data.EpicPityKills times guarantees at least one epic-or-better drop via the epic hard pity, completes slay-sentinel and master-spire, and levels up the character.
	sawEpic := false
	completedMaster := false
	for range data.EpicPityKills {
		res, err := p.OnBossDefeated("aether-sentinel", "boss-sentinel")
		if err != nil {
			t.Fatalf("OnBossDefeated: %v", err)
		}
		if len(res.Drops) == 0 {
			t.Fatal("expected boss drops")
		}
		for _, d := range res.Drops {
			if def, ok := bundle.Items.Item(d.Item); ok && data.ItemRarity(def) >= data.RarityEpic {
				sawEpic = true
			}
		}
		if slices.Contains(res.CompletedQuests, "master-spire") {
			completedMaster = true
		}
		if slices.Contains(res.CompletedQuests, "slay-sentinel") {
			if _, _, _, _, _, err := p.ClaimQuest(p.QuestIndexByID("slay-sentinel")); err != nil {
				t.Fatalf("ClaimQuest(slay-sentinel): %v", err)
			}
			if _, err := p.AcceptQuest(p.QuestIndexByID("master-spire")); err != nil {
				t.Fatalf("AcceptQuest(master-spire): %v", err)
			}
		}
	}
	if !sawEpic {
		t.Fatalf("expected %d-clear hard pity to guarantee an epic drop", data.EpicPityKills)
	}
	if !completedMaster {
		t.Fatalf("expected master-spire quest to complete within %d clears", data.EpicPityKills)
	}
	if p.Level <= 1 {
		t.Fatalf("expected character to level up, level=%d", p.Level)
	}

	// Auto-equip upgrades must equip gear and increase combat StatBonuses.
	before := p.StatBonuses()
	if upgraded := p.AutoEquipUpgrades(); upgraded == 0 {
		t.Fatal("expected AutoEquipUpgrades to equip dropped/rewarded gear")
	}
	after := p.StatBonuses()
	if after.PowerBonus <= before.PowerBonus || after.MaxHealth <= before.MaxHealth {
		t.Fatalf("expected equipped gear to boost power & health: before=%+v after=%+v", before, after)
	}

	// Persist to MemoryStore and verify round-trip restore into a fresh Profile.
	store := progression.NewMemoryStore()
	if err := store.Save(p.Snapshot()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loadedSnap, ok, err := store.Load("Lumine")
	if err != nil || !ok {
		t.Fatalf("Load: ok=%v err=%v", ok, err)
	}

	restored, err := progression.NewProfile(bundle, "Lumine", 2)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(loadedSnap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.Level != p.Level || restored.Clears != p.Clears || restored.StatBonuses() != after {
		t.Fatalf("restored mismatch: got lvl=%d clears=%d bonuses=%+v, want lvl=%d clears=%d bonuses=%+v",
			restored.Level, restored.Clears, restored.StatBonuses(), p.Level, p.Clears, after)
	}
}

func TestShardCraftingRecipes(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Alchemist", 2)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if _, err := p.CraftFirstAvailable(); err == nil {
		t.Fatal("expected CraftFirstAvailable to fail with 0 shards")
	}

	// Grant 10 shards: epic recipes become craftable, 5-star relic (25 shards) is not yet.
	if _, err := p.Bag.Add("aether-shard", 10); err != nil {
		t.Fatalf("Bag.Add shards: %v", err)
	}
	craftable := p.CraftableRecipes()
	if len(craftable) != 2 {
		t.Fatalf("craftable with 10 shards = %d, want 2", len(craftable))
	}
	name, err := p.Craft("craft-celestial-staff")
	if err != nil {
		t.Fatalf("Craft(craft-celestial-staff): %v", err)
	}
	if name != "Celestial Staff" {
		t.Fatalf("crafted item name = %q, want Celestial Staff", name)
	}
	if rem := p.Bag.Count("aether-shard"); rem != 0 {
		t.Fatalf("remaining shards = %d, want 0", rem)
	}
	if got := p.Bag.Count("celestial-staff"); got != 1 {
		t.Fatalf("celestial-staff count = %d, want 1", got)
	}

	// Grant 25 shards: CraftFirstAvailable prefers the 5-star Aether Relic.
	if _, err := p.Bag.Add("aether-shard", 25); err != nil {
		t.Fatalf("Bag.Add 25 shards: %v", err)
	}
	name, err = p.CraftFirstAvailable()
	if err != nil {
		t.Fatalf("CraftFirstAvailable(25 shards): %v", err)
	}
	if name != "Aether Relic" {
		t.Fatalf("crafted relic name = %q, want Aether Relic", name)
	}
	if got := p.Bag.Count("aether-relic-blade"); got != 1 {
		t.Fatalf("aether-relic-blade count = %d, want 1", got)
	}
}

func TestTalentsEnhancementShopChestsAndWaypoints(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Corvin", 2)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// Level 1 starts with no talent point (the first comes at level 3, data/talents.yaml points), 100 Gold, 2 Health Potions, and default Sanctuary Waypoint.
	if p.AvailableTalentPoints() != 0 || p.Gold != 100 || p.Bag.Count("health-potion") != 2 {
		t.Fatalf("unexpected starter state: pts=%d gold=%d hpPot=%d", p.AvailableTalentPoints(), p.Gold, p.Bag.Count("health-potion"))
	}
	if _, err := p.InvestTalent(0); err == nil {
		t.Fatal("a level 1 character has no talent point to spend")
	}
	p.Level = 3
	if p.AvailableTalentPoints() != 1 {
		t.Fatalf("level 3 talent points = %d, want 1", p.AvailableTalentPoints())
	}
	beforeDmg := p.StatBonuses().DamageMultiplier()
	if _, err := p.InvestTalent(0); err != nil {
		t.Fatalf("InvestTalent(0): %v", err)
	}
	if p.StatBonuses().DamageMultiplier() <= beforeDmg {
		t.Fatal("expected talent investment to increase DamageMultiplier")
	}

	// Open overworld chest 0 -> grants gold & shards, cannot be opened twice.
	c, err := p.OpenChest(0)
	if err != nil || c.Gold <= 0 {
		t.Fatalf("OpenChest(0): c=%+v err=%v", c, err)
	}
	if _, err := p.OpenChest(0); err == nil {
		t.Fatal("expected duplicate chest open to fail")
	}
	if p.OpenedChestMask()&1 == 0 {
		t.Fatal("expected chest 0 bit set in OpenedChestMask")
	}

	// Enhance weapon slot +1 using Gold & Shards.
	beforePow := p.StatBonuses().PowerBonus
	lvl, err := p.EnhanceSlot(0)
	if err != nil || lvl != 1 {
		t.Fatalf("EnhanceSlot(0): lvl=%d err=%v", lvl, err)
	}
	if p.StatBonuses().PowerBonus <= beforePow {
		t.Fatal("expected slot enhancement to boost PowerBonus")
	}

	// Buy a Health Potion from shop and consume it.
	if _, err := p.BuyShopIndex(0); err != nil {
		t.Fatalf("BuyShopIndex(0): %v", err)
	}
	if !p.UseConsumable("health-potion") {
		t.Fatal("expected UseConsumable(health-potion) to succeed")
	}

	// Unlock waypoint 1.
	if !p.UnlockWaypoint(1) || p.WaypointMask()&(1<<1) == 0 {
		t.Fatal("expected waypoint 1 unlock to set bit 1")
	}
}

func TestSortBagAndSalvageJunkPreservesUpgrades(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "CleanerHero", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	// Equip a high-tier weapon so weaker/duplicate weapons become junk. Endgame gear needs the level cap.
	p.Level = progression.LevelCap()
	_, _ = p.Bag.Add("astral-greatsword", 1)
	if upgraded := p.AutoEquipUpgrades(); upgraded == 0 {
		t.Fatal("expected astral-greatsword to auto-equip")
	}
	// Fill bag with duplicate low weapons + two genuine upgrades (astral-plate, astral-crown) + new full-slot gear.
	_, _ = p.Bag.Add("zenith-blade", 1)
	_, _ = p.Bag.Add("zenith-blade", 1)
	_, _ = p.Bag.Add("celestial-staff", 1)
	_, _ = p.Bag.Add("astral-plate", 1)
	_, _ = p.Bag.Add("knight-cuirass", 1)
	_, _ = p.Bag.Add("astral-crown", 1)
	_, _ = p.Bag.Add("valkyrie-diadem", 1)

	goldBefore := p.Gold
	n, gold, shards := p.SalvageJunk()
	if n < 5 || gold <= 0 || shards <= 0 {
		t.Fatalf("expected >=5 junk items salvaged, got n=%d gold=%d shards=%d", n, gold, shards)
	}
	if p.Gold != goldBefore+gold {
		t.Fatalf("gold = %d, want %d", p.Gold, goldBefore+gold)
	}
	// Genuine best upgrades per slot must be preserved!
	if p.Bag.Count("astral-plate") != 1 || p.Bag.Count("astral-crown") != 1 {
		t.Fatalf("expected best upgrades preserved: plate=%d crown=%d", p.Bag.Count("astral-plate"), p.Bag.Count("astral-crown"))
	}
	// Inferior duplicates must be gone!
	if p.Bag.Count("zenith-blade") != 0 || p.Bag.Count("knight-cuirass") != 0 || p.Bag.Count("valkyrie-diadem") != 0 {
		t.Fatalf("expected inferior gear salvaged: zenith=%d knight=%d diadem=%d",
			p.Bag.Count("zenith-blade"), p.Bag.Count("knight-cuirass"), p.Bag.Count("valkyrie-diadem"))
	}
	// Consumables and shards must be compacted to the front after SortBag!
	if p.Bag.Count("health-potion") != 2 || p.Bag.Count("mana-potion") != 2 || p.Bag.Count("aether-shard") < shards {
		t.Fatalf("expected potions and salvaged shards preserved")
	}
	// Salvaging a non-gear slot (potions at slot 0) must be rejected cleanly.
	if _, _, _, err := p.SalvageBagSlot(0); err == nil {
		t.Fatal("expected salvaging consumable slot 0 to fail")
	}
}

func TestMigrateSnapshotUpgradesOlderVersionsAndRejectsFuture(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "LegacyHero", 1)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Level = 12
	p.Gold = 4500
	snap := p.Snapshot()

	// v1 snapshot migrates cleanly to SnapshotVersion
	v1 := snap
	v1.Version = 1
	v1.UnlockedMounts = 0
	v1.SelectedMount = 0
	mig, err := progression.MigrateSnapshot(v1)
	if err != nil {
		t.Fatalf("MigrateSnapshot(v1): %v", err)
	}
	if mig.Version != progression.SnapshotVersion || mig.SelectedMount == 0 || mig.UnlockedMounts == 0 {
		t.Fatalf("unexpected migrated v1 snapshot: ver=%d mount=%d mask=0x%x", mig.Version, mig.SelectedMount, mig.UnlockedMounts)
	}
	p2, err := progression.NewProfile(bundle, "LegacyHero", 1)
	if err != nil {
		t.Fatalf("NewProfile p2: %v", err)
	}
	if err := p2.Restore(v1); err != nil {
		t.Fatalf("Restore(v1): %v", err)
	}
	if p2.Level != 12 || p2.Gold != 4500 {
		t.Fatalf("restored v1 lost progress: level=%d gold=%d", p2.Level, p2.Gold)
	}

	// Future / invalid versions must be rejected cleanly
	for _, badVer := range []int{0, progression.SnapshotVersion + 1, 99} {
		bad := snap
		bad.Version = badVer
		if _, err := progression.MigrateSnapshot(bad); err == nil {
			t.Fatalf("expected MigrateSnapshot(v=%d) to fail", badVer)
		}
		if err := p2.Restore(bad); err == nil {
			t.Fatalf("expected Restore(v=%d) to fail", badVer)
		}
	}
}
