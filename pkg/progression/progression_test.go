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

	// Entering the spire completes the starter reach quest and unlocks slay-sentinel.
	enterRes := p.OnEnterDungeon()
	if !slices.Contains(enterRes.CompletedQuests, "enter-spire") {
		t.Fatalf("expected enter-spire completion, got %v", enterRes.CompletedQuests)
	}

	// Defeating the sentinel 4 times guarantees at least one 5-star legendary drop via hard pity,
	// completes slay-sentinel and master-spire, and levels up the character.
	sawLegendary := false
	completedMaster := false
	for range 4 {
		res, err := p.OnBossDefeated("aether-sentinel", "boss-sentinel")
		if err != nil {
			t.Fatalf("OnBossDefeated: %v", err)
		}
		if len(res.Drops) == 0 {
			t.Fatal("expected boss drops")
		}
		for _, d := range res.Drops {
			if def, ok := bundle.Items.Item(d.Item); ok && def.HasTag("legendary") {
				sawLegendary = true
			}
		}
		if slices.Contains(res.CompletedQuests, "master-spire") {
			completedMaster = true
		}
	}
	if !sawLegendary {
		t.Fatal("expected 4-clear hard pity to guarantee a legendary drop")
	}
	if !completedMaster {
		t.Fatal("expected master-spire quest to complete within 4 clears")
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
