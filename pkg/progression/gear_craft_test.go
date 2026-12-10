package progression_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestEquipmentSetsBonusesAndThresholds(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "SetHero", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// Starter gear wears 3/5 Starlight Sanctum, 3/4 Windwing Strider, 4/4 Celestial Reliquary.
	var eq [protocol.EquipSlots]string
	for i, s := range progression.EquipmentSlotNames {
		if id, ok := p.Equip.Equipped(s); ok {
			eq[i] = id
		}
	}
	active := progression.ActiveEquipmentSets(eq)
	if len(active) != 3 {
		t.Fatalf("starter active sets = %d, want 3", len(active))
	}
	baseBonuses := p.StatBonuses()

	// Equipping knight-cuirass completes 4/5 Starlight Sanctum (+6% crit, +6% CDR).
	if _, err := p.Bag.Add("knight-cuirass", 1); err != nil {
		t.Fatalf("Bag.Add knight-cuirass: %v", err)
	}
	for slot := range p.Bag.Len() {
		if st := p.Bag.Slot(slot); !st.Empty() && st.Item == "knight-cuirass" {
			if _, err := p.EquipBagSlot(slot); err != nil {
				t.Fatalf("EquipBagSlot knight-cuirass: %v", err)
			}
			break
		}
	}
	after4pc := p.StatBonuses()
	if after4pc.CritChance < baseBonuses.CritChance+0.059 {
		t.Fatalf("expected 4pc Starlight Sanctum crit +6%%: before=%.3f after=%.3f", baseBonuses.CritChance, after4pc.CritChance)
	}
	if after4pc.CooldownPct < baseBonuses.CooldownPct+0.059 {
		t.Fatalf("expected 4pc Starlight Sanctum CDR +6%%: before=%.3f after=%.3f", baseBonuses.CooldownPct, after4pc.CooldownPct)
	}

	// Verify SetForItem lookup across all 5 sets.
	for _, setID := range []string{"starlight-helm", "windwing-cloak", "crescent-pendant", "glacier-blade", "astral-greatsword"} {
		if _, ok := progression.SetForItem(setID); !ok {
			t.Fatalf("SetForItem(%q) = false, want true", setID)
		}
	}
}

func TestEnhanceMilestonesEnchantAndGemSocketing(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "ForgeMaster", 2)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 5000
	_, _ = p.Bag.Add("aether-shard", 100)

	// 1. Enhancement milestones at +3, +6, +9.
	beforeEnh := p.StatBonuses()
	for range 3 {
		if _, err := p.EnhanceSlot(0); err != nil {
			t.Fatalf("EnhanceSlot(0): %v", err)
		}
	}
	after3 := p.StatBonuses()
	if math.Abs((after3.CritChance-beforeEnh.CritChance)-0.01) > 1e-6 {
		t.Fatalf("+3 milestone crit delta = %.4f, want 0.01", after3.CritChance-beforeEnh.CritChance)
	}
	for range 6 {
		if _, err := p.EnhanceSlot(0); err != nil {
			t.Fatalf("EnhanceSlot(0) to +9: %v", err)
		}
	}
	after9 := p.StatBonuses()
	if math.Abs((after9.CritChance-beforeEnh.CritChance)-0.03) > 1e-6 {
		t.Fatalf("+9 milestone crit delta = %.4f, want 0.03", after9.CritChance-beforeEnh.CritChance)
	}
	if math.Abs((after9.CooldownPct-beforeEnh.CooldownPct)-0.03) > 1e-6 {
		t.Fatalf("+9 milestone CDR delta = %.4f, want 0.03", after9.CooldownPct-beforeEnh.CooldownPct)
	}
	if math.Abs((after9.DamagePct-beforeEnh.DamagePct)-0.03) > 1e-6 {
		t.Fatalf("+9 milestone damage delta = %.4f, want 0.03", after9.DamagePct-beforeEnh.DamagePct)
	}

	// 2. Slot-typed Enchantments: weapon enchant rejected on armor slot, accepted on weapon slot.
	if _, err := p.EnchantSlot(1, 3); err == nil {
		t.Fatal("expected weapon enchant 3 on chest armor slot 1 to fail")
	}
	if _, err := p.EnchantSlot(0, 5); err == nil {
		t.Fatal("expected armor enchant 5 on weapon slot 0 to fail")
	}
	beforeEnch := p.StatBonuses()
	ed, err := p.EnchantSlot(0, 3) // 星穹裂隙: Power+22, Damage+4%
	if err != nil {
		t.Fatalf("EnchantSlot(0, 3): %v", err)
	}
	if ed.ID != 3 || p.Enchants[0] != 3 {
		t.Fatalf("unexpected enchant state: ed=%+v slot0=%d", ed, p.Enchants[0])
	}
	afterEnch := p.StatBonuses()
	if math.Abs((afterEnch.PowerBonus-beforeEnch.PowerBonus)-22) > 1e-6 {
		t.Fatalf("enchant power delta = %.1f, want 22", afterEnch.PowerBonus-beforeEnch.PowerBonus)
	}
	if _, err := p.EnchantSlot(1, 5); err != nil { // Armor: 泰坦护佑
		t.Fatalf("EnchantSlot(1, 5): %v", err)
	}
	if _, err := p.EnchantSlot(14, 8); err != nil { // Accessory: 鹰眼精准
		t.Fatalf("EnchantSlot(14, 8): %v", err)
	}

	// 3. Gem Socketing: starter bag already has gem-ruby x1 & gem-topaz x1.
	if p.Bag.Count("gem-ruby") != 1 || p.Bag.Count("gem-topaz") != 1 {
		t.Fatalf("expected starter gems in bag: ruby=%d topaz=%d", p.Bag.Count("gem-ruby"), p.Bag.Count("gem-topaz"))
	}
	goldBefore := p.Gold
	g1, usedBag, err := p.SocketGem(0, 1) // Ruby from bag -> free!
	if err != nil || !usedBag || g1.ID != 1 || p.Gold != goldBefore || p.Bag.Count("gem-ruby") != 0 {
		t.Fatalf("SocketGem from bag: g=%+v usedBag=%v err=%v gold=%d->%d bagRuby=%d",
			g1, usedBag, err, goldBefore, p.Gold, p.Bag.Count("gem-ruby"))
	}
	// Swapping to Diamond (not in bag) crafts directly and returns Ruby to bag!
	g6, usedBag2, err := p.SocketGem(0, 6)
	if err != nil || usedBag2 || g6.ID != 6 || p.Gems[0] != 6 || p.Bag.Count("gem-ruby") != 1 {
		t.Fatalf("SocketGem swap: g=%+v usedBag=%v err=%v slot0=%d returnedRuby=%d",
			g6, usedBag2, err, p.Gems[0], p.Bag.Count("gem-ruby"))
	}
	// Unsocket returns Diamond to bag and clears slot 0.
	removed, err := p.UnsocketGem(0)
	if err != nil || removed.ID != 6 || p.Gems[0] != 0 || p.Bag.Count("gem-diamond") != 1 {
		t.Fatalf("UnsocketGem: removed=%+v err=%v slot0=%d bagDiamond=%d",
			removed, err, p.Gems[0], p.Bag.Count("gem-diamond"))
	}
	// Re-socket diamond from bag so we persist non-zero gem + enchant + enhance!
	if _, usedBag3, err := p.SocketGem(0, 6); err != nil || !usedBag3 {
		t.Fatalf("re-socket diamond: usedBag=%v err=%v", usedBag3, err)
	}

	// 4. JSON Snapshot -> Restore round-trip preserves Enhance, Enchants, and Gems!
	raw, err := json.Marshal(p.Snapshot())
	if err != nil {
		t.Fatalf("json.Marshal snapshot: %v", err)
	}
	var snap progression.ProfileSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("json.Unmarshal snapshot: %v", err)
	}
	restored, err := progression.NewProfile(bundle, "ForgeMaster", 2)
	if err != nil {
		t.Fatalf("NewProfile restore: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.Enhance[0] != 9 || restored.Enchants[0] != 3 || restored.Enchants[1] != 5 || restored.Enchants[14] != 8 || restored.Gems[0] != 6 {
		t.Fatalf("restored craft state mismatch: enh=%v ench=%v gems=%v", restored.Enhance, restored.Enchants, restored.Gems)
	}
}
