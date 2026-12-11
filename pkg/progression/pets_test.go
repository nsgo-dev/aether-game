package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestPetSystemUnlockFeedTameAuraAndSnapshotRestore(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 600

	// 1. Starter Pet #1 unlocked; summoning it activates real StatBonuses() aura!
	baseStats := p.StatBonuses()
	if _, err := p.SetActiveBattlePet(1); err != nil {
		t.Fatalf("SetActiveBattlePet(1): %v", err)
	}
	withPetStats := p.StatBonuses()
	if withPetStats.MaxHealth <= baseStats.MaxHealth || withPetStats.PowerBonus <= baseStats.PowerBonus {
		t.Fatalf("expected active Battle Pet aura to boost stats: base=%+v withPet=%+v", baseStats, withPetStats)
	}

	// 2. Feed Pet #1 three times (45 XP x3 = 135 XP) -> reaches Lv.2 and scales aura further!
	for range 3 {
		if _, _, err := p.FeedBattlePet(1); err != nil {
			t.Fatalf("FeedBattlePet(1): %v", err)
		}
	}
	if p.Pets.BattleLevels[0] < 2 {
		t.Fatalf("expected Pet #1 >= Lv.2 after 3 feeds, got Lv.%d", p.Pets.BattleLevels[0])
	}
	if p.StatBonuses().MaxHealth <= withPetStats.MaxHealth {
		t.Fatalf("expected Lv.2 Pet aura > Lv.1 Pet aura")
	}

	// 3. Unlock Battle Pet #2 (苍风灵枭, 120G) & Tame Hunter Beast #2 (岩甲巨熊, 140G).
	if _, err := p.UnlockBattlePet(2); err != nil {
		t.Fatalf("UnlockBattlePet(2): %v", err)
	}
	if !p.IsBattlePetUnlocked(2) || p.Pets.ActiveBattlePet != 2 {
		t.Fatalf("expected Pet #2 unlocked & active")
	}
	if _, err := p.TameHunterBeast(2); err != nil {
		t.Fatalf("TameHunterBeast(2): %v", err)
	}
	if !p.IsHunterBeastTamed(2) || p.Pets.ActiveBeast != 2 {
		t.Fatalf("expected Beast #2 tamed & active")
	}
	p.SetBeastStance(protocol.BeastStanceDefensive)

	// 4. Snapshot -> Restore round-trip preserves full PetState.
	snap := p.Snapshot()
	p2, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile #2: %v", err)
	}
	if err := p2.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Pets != p.Pets {
		t.Fatalf("PetState round-trip mismatch: got=%+v want=%+v", p2.Pets, p.Pets)
	}
}

func TestPetSystemTreatsScaleDuelStatsAndElementAdvantage(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if len(progression.WildPetDuelCatalog) != 4 {
		t.Fatalf("expected 4 wild duel opponents, got %d", len(progression.WildPetDuelCatalog))
	}
	if progression.WildPetDuelCatalog[3].CapturePetID != 4 || progression.WildPetDuelCatalog[3].BonusItemID == "" {
		t.Fatalf("expected 4th wild opponent to capture Pet #4 and grant bonus item, got %+v", progression.WildPetDuelCatalog[3])
	}

	// Verify aura scaling (+8% per level above Lv.1) and duel stat scaling.
	if progression.BattlePetAuraScale(1) != 1.0 || progression.BattlePetAuraScale(6) != 1.4 {
		t.Fatalf("unexpected BattlePetAuraScale: lv1=%v lv6=%v", progression.BattlePetAuraScale(1), progression.BattlePetAuraScale(6))
	}
	hp1, atk1 := progression.BattlePetDuelStats(progression.BattlePetCatalog[0], 1)
	hp5, atk5 := progression.BattlePetDuelStats(progression.BattlePetCatalog[0], 5)
	if hp5 <= hp1 || atk5 <= atk1 {
		t.Fatalf("expected duel stats to scale with level: lv1=(%d,%d) lv5=(%d,%d)", hp1, atk1, hp5, atk5)
	}

	// Verify elemental advantage triangle (1.25x super-effective vs 1.0x neutral).
	if m := progression.PetElementMultiplier("火系", "冰系"); m != 1.25 {
		t.Fatalf("expected Fire > Ice 1.25x, got %v", m)
	}
	if m := progression.PetElementMultiplier("冰系", "风系"); m != 1.25 {
		t.Fatalf("expected Ice > Wind 1.25x, got %v", m)
	}
	if m := progression.PetElementMultiplier("风系", "生命"); m != 1.25 {
		t.Fatalf("expected Wind > Life 1.25x, got %v", m)
	}
	if m := progression.PetElementMultiplier("奥术", "火系"); m != 1.25 {
		t.Fatalf("expected Arcane > Fire 1.25x, got %v", m)
	}
	if m := progression.PetElementMultiplier("风系", "火系"); m != 1.0 {
		t.Fatalf("expected Wind vs Fire neutral 1.0x, got %v", m)
	}

	// Feed Battle Pet #1 using crafted cooked food from Bag, then from Warehouse Reagent Bank!
	goldBefore := p.Gold
	_, _ = p.Bag.Add("cooked-frostfish", 1)
	treatName, lv, leveled, err := p.FeedBattlePetWithCookedFood(1)
	if err != nil {
		t.Fatalf("FeedBattlePetWithCookedFood(Bag): %v", err)
	}
	if treatName == "" || !leveled || lv < 2 || p.Gold != goldBefore {
		t.Fatalf("expected free +100 XP treat level-up from Bag, got treat=%q lv=%d leveled=%v gold=%d->%d", treatName, lv, leveled, goldBefore, p.Gold)
	}
	_, _ = p.Bank.Add("cooked-skewers", 1)
	treatName2, lv2, leveled2, err := p.FeedBattlePetWithCookedFood(1)
	if err != nil {
		t.Fatalf("FeedBattlePetWithCookedFood(Bank): %v", err)
	}
	if treatName2 == "" || !leveled2 || lv2 <= lv || p.Gold != goldBefore {
		t.Fatalf("expected free +100 XP treat level-up from Bank, got treat=%q lv=%d leveled=%v", treatName2, lv2, leveled2)
	}
}
