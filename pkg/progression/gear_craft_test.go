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

	// Equipping knight-cuirass completes 4/5 Starlight Sanctum (+6% crit, +6% CDR). It is Normal-dungeon gear, so the character first needs its equip level.
	p.Level = 10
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

func setShards(t *testing.T, p *progression.Profile, n int) {
	t.Helper()
	if have := p.Bag.Count("aether-shard"); have > 0 {
		if err := p.Bag.Remove("aether-shard", have); err != nil {
			t.Fatalf("remove shards: %v", err)
		}
	}
	if n > 0 {
		if err := p.AddBagItemStrict("aether-shard", n); err != nil {
			t.Fatalf("add shards: %v", err)
		}
	}
}

// The enhancement curve is the data/enhance.yaml table: deterministic (no failure, no downgrade), rising costs, a flat per-level stat gain, and atomic payment.
func TestEnhanceCurveFollowsTheDataTableAndIsDeterministic(t *testing.T) {
	curve := data.EnhanceCurve()
	if curve.FailureRule != "none" || curve.MaxLevel != progression.MaxEnhanceLevel || len(curve.Costs) != curve.MaxLevel {
		t.Fatalf("curve rule %q max %d costs %d, want none/%d/%d", curve.FailureRule, curve.MaxLevel, len(curve.Costs), progression.MaxEnhanceLevel, progression.MaxEnhanceLevel)
	}
	wantGold := []int{40, 70, 100, 130, 160, 190, 220, 250, 280, 310}
	for lvl := range progression.MaxEnhanceLevel {
		g, s := progression.EnhanceCostForLevel(lvl)
		if g != wantGold[lvl] || s != lvl+2 {
			t.Fatalf("+%d -> +%d costs %d gold/%d shards, want %d/%d", lvl, lvl+1, g, s, wantGold[lvl], lvl+2)
		}
	}

	_, p := newInstanceTestProfile(t)
	// A second, untouched profile isolates the curve's stat gain from quest XP the enhance attempts may grant p.
	_, ref := newInstanceTestProfile(t)
	// An empty slot shows the flat per-level gain alone (an equipped item adds its own stats times EnhanceItemScale on top).
	slot := -1
	for i, name := range progression.EquipmentSlotNames {
		if _, worn := ref.Equip.Equipped(name); !worn {
			slot = i
			break
		}
	}
	if slot < 0 {
		t.Fatal("a fresh character has no empty equipment slot")
	}
	base := ref.StatBonuses()
	totalGold, totalShards := 0, 0
	for lvl := range progression.MaxEnhanceLevel {
		g, s := progression.EnhanceCostForLevel(lvl)
		totalGold += g
		totalShards += s
	}
	p.Gold = totalGold
	setShards(t, p, totalShards)
	for want := 1; want <= progression.MaxEnhanceLevel; want++ {
		got, err := p.EnhanceSlot(slot)
		if err != nil || got != want {
			t.Fatalf("attempt %d: level %d err %v (an affordable attempt must always succeed)", want, got, err)
		}
		ref.Enhance[slot] = want
		b := ref.StatBonuses()
		hp, pow := progression.EnhanceFlatBonus(want)
		if hp != float64(want)*curve.PerLevel.Health || pow != float64(want)*curve.PerLevel.Power {
			t.Fatalf("+%d flat gain %.0f hp / %.0f power", want, hp, pow)
		}
		if math.Abs(b.MaxHealth-base.MaxHealth-hp) > 1e-6 || math.Abs(b.PowerBonus-base.PowerBonus-pow) > 1e-6 {
			t.Fatalf("+%d stat gain %.1f hp / %.1f power, want %.1f / %.1f", want, b.MaxHealth-base.MaxHealth, b.PowerBonus-base.PowerBonus, hp, pow)
		}
		if scale := progression.EnhanceItemScale(want); math.Abs(scale-(1+float64(want)*curve.PerLevel.ItemStatPct)) > 1e-9 {
			t.Fatalf("+%d item scale %.2f", want, scale)
		}
	}
	if p.Gold != 0 || p.Bag.Count("aether-shard") != 0 {
		t.Fatalf("+0 -> +10 left %d gold / %d shards, want exactly the table total spent", p.Gold, p.Bag.Count("aether-shard"))
	}
	if lvl, err := p.EnhanceSlot(slot); err == nil || lvl != progression.MaxEnhanceLevel {
		t.Fatalf("enhancing past +10: level %d err %v", lvl, err)
	}
}

func TestEnhanceRefusesWithoutFullPaymentAndChargesNothing(t *testing.T) {
	_, p := newInstanceTestProfile(t)
	g, s := progression.EnhanceCostForLevel(0)
	for _, c := range []struct {
		name         string
		gold, shards int
	}{
		{"one gold short", g - 1, s},
		{"one shard short", g, s - 1},
	} {
		p.Gold = c.gold
		setShards(t, p, c.shards)
		if lvl, err := p.EnhanceSlot(2); err == nil || lvl != 0 {
			t.Fatalf("%s: enhanced to +%d", c.name, lvl)
		}
		if p.Gold != c.gold || p.Bag.Count("aether-shard") != c.shards || p.Enhance[2] != 0 {
			t.Fatalf("%s: charged to %d gold/%d shards", c.name, p.Gold, p.Bag.Count("aether-shard"))
		}
	}
	if _, err := p.EnhanceSlot(-1); err == nil {
		t.Fatal("negative slot accepted")
	}
	if _, err := p.EnhanceSlot(len(progression.EquipmentSlotNames)); err == nil {
		t.Fatal("slot past the paperdoll accepted")
	}
}
