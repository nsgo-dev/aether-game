package data_test

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
)

// TestItemizationLadderCoverageAndBudget enumerates slot x role x tier: every equipment slot has an item usable by each class role in each of the four item-level tiers, the catalog has at least 120 items in at least 4 rarities, and every piece of gear carries stat points within the budget tolerance of its item level, rarity and slot.
func TestItemizationLadderCoverageAndBudget(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	items := b.Items.Items()
	if len(items) < 120 {
		t.Fatalf("%d items, want >= 120", len(items))
	}
	rarities := map[data.Rarity]int{}
	type cell struct {
		slot string
		role string
		tier data.ItemTier
	}
	covered := map[cell][]string{}
	for _, it := range items {
		rarities[data.ItemRarity(it)]++
		if it.Equip == "" {
			continue
		}
		meta, ok := b.ItemMeta(it.ID)
		if !ok {
			t.Errorf("gear %s has no item_meta entry", it.ID)
			continue
		}
		points, err := data.ItemStatPoints(it.Stats)
		if err != nil {
			t.Errorf("%s: %v", it.ID, err)
			continue
		}
		budget := data.ItemStatBudget(meta.ItemLevel, data.ItemRarity(it), it.Equip)
		if budget <= 0 || math.Abs(points-budget) > budget*data.ItemBudgetTolerance {
			t.Errorf("%s (%s, %s, ilvl %d): %.1f stat points, budget %.1f ±%.0f%%", it.ID, it.Equip, data.RarityNames[data.ItemRarity(it)], meta.ItemLevel, points, budget, data.ItemBudgetTolerance*100)
		}
		for _, role := range meta.Roles {
			c := cell{it.Equip, role, meta.Tier()}
			covered[c] = append(covered[c], it.ID)
		}
	}
	if len(rarities) < 4 {
		t.Errorf("items use %d rarities, want >= 4: %v", len(rarities), rarities)
	}
	if len(data.EquipmentSlotKinds) != 18 {
		t.Fatalf("%d equipment slot kinds, want 18", len(data.EquipmentSlotKinds))
	}
	for _, slot := range data.EquipmentSlotKinds {
		for _, role := range data.ItemRoles {
			for tier := data.ItemTierLeveling; tier < data.ItemTierCount; tier++ {
				if len(covered[cell{slot, role, tier}]) == 0 {
					t.Errorf("no %s gear for %s in tier %s", slot, role, data.ItemTierNames[tier])
				}
			}
		}
	}
	// Every class maps to one of the item roles, so the coverage above holds for every class.
	for i, c := range b.Classes.Classes {
		if b.RoleForClass(uint8(i)) != c.Role {
			t.Errorf("RoleForClass(%d) = %q, want %q", i, b.RoleForClass(uint8(i)), c.Role)
		}
		found := false
		for _, r := range data.ItemRoles {
			found = found || r == c.Role
		}
		if !found {
			t.Errorf("class %s has role %q outside the item roles", c.ID, c.Role)
		}
	}
}

func TestItemTierBoundaries(t *testing.T) {
	cases := map[int]data.ItemTier{1: data.ItemTierLeveling, 29: data.ItemTierLeveling, 30: data.ItemTierNormalDungeon, 49: data.ItemTierNormalDungeon, 50: data.ItemTierHeroicMythic, 69: data.ItemTierHeroicMythic, 70: data.ItemTierRaidMPlus, 120: data.ItemTierRaidMPlus}
	for ilvl, want := range cases {
		if got := data.ItemTierFor(ilvl); got != want {
			t.Errorf("ItemTierFor(%d) = %s, want %s", ilvl, data.ItemTierNames[got], data.ItemTierNames[want])
		}
	}
	// The budget grows with item level and rarity.
	if data.ItemStatBudget(60, data.RarityEpic, "head") <= data.ItemStatBudget(40, data.RarityEpic, "head") {
		t.Error("budget does not grow with item level")
	}
	if data.ItemStatBudget(60, data.RarityLegendary, "head") <= data.ItemStatBudget(60, data.RarityRare, "head") {
		t.Error("budget does not grow with rarity")
	}
	if _, err := data.ItemStatPoints(map[string]float64{"luck": 1}); err == nil {
		t.Error("ItemStatPoints accepted an unpriced stat")
	}
}
