package progression_test

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestRepairSlotChargesGoldAndRestoresDurability(t *testing.T) {
	_, p := coreLoopProfile(t, 0)
	weapon := 0
	if _, err := p.RepairSlot(weapon); !errors.Is(err, progression.ErrNothingToRepair) {
		t.Fatalf("repairing an intact weapon: %v, want ErrNothingToRepair", err)
	}
	if _, err := p.RepairSlot(-1); err == nil {
		t.Fatal("repairing slot -1 must fail")
	}
	p.ApplyDeathDurabilityLoss()
	cost := p.SlotRepairCost(weapon)
	if cost <= 0 {
		t.Fatalf("a worn weapon costs %d to repair", cost)
	}
	p.Gold = cost - 1
	if got, err := p.RepairSlot(weapon); !errors.Is(err, progression.ErrRepairGold) || got != cost || p.Gold != cost-1 {
		t.Fatalf("short of gold: cost %d, err %v, gold %d; want ErrRepairGold and no charge", got, err, p.Gold)
	}
	p.Gold = cost + 5
	if got, err := p.RepairSlot(weapon); err != nil || got != cost {
		t.Fatalf("RepairSlot = %d, %v; want %d", got, err, cost)
	}
	if p.Gold != 5 || p.SlotRepairCost(weapon) != 0 {
		t.Fatalf("after repair gold %d (want 5), remaining cost %d (want 0)", p.Gold, p.SlotRepairCost(weapon))
	}
	if cur, maxDur, _ := p.SlotDurability(weapon); cur != maxDur {
		t.Fatalf("repaired weapon at %d/%d", cur, maxDur)
	}
}

func TestAverageEquippedItemLevelCountsEmptySlotsAsZero(t *testing.T) {
	bundle, p := coreLoopProfile(t, 0)
	total := 0
	for _, slot := range progression.EquipmentSlotNames {
		if id, ok := p.Equip.Equipped(slot); ok && id != "" {
			m, _ := bundle.ItemMeta(id)
			total += m.ItemLevel
		}
	}
	want := float64(total) / float64(len(progression.EquipmentSlotNames))
	if got := p.AverageEquippedItemLevel(); got != want {
		t.Fatalf("AverageEquippedItemLevel = %v, want %v", got, want)
	}
	if want <= 0 {
		t.Fatal("a fresh character starts with equipped gear")
	}
}

func TestRankLaddersAndFriendBonds(t *testing.T) {
	for _, tc := range []struct{ points, next int }{{0, 40}, {40, 100}, {100, 180}, {180, 280}, {300, 280}} {
		if _, next := progression.AchievementRank(tc.points); next != tc.next {
			t.Errorf("AchievementRank(%d) next = %d, want %d", tc.points, next, tc.next)
		}
	}
	seen := map[string]bool{}
	for _, pts := range []int{0, 40, 100, 180, 280} {
		r, _ := progression.AchievementRank(pts)
		seen[r] = true
	}
	if len(seen) != 5 {
		t.Fatalf("achievement ranks are not distinct: %v", seen)
	}
	for _, tc := range []struct{ rating, next int }{{0, 100}, {100, 240}, {240, 400}, {400, 600}, {900, 600}} {
		if _, next := progression.SeasonRank(tc.rating); next != tc.next {
			t.Errorf("SeasonRank(%d) next = %d, want %d", tc.rating, next, tc.next)
		}
	}
	for _, tc := range []struct {
		aff   uint16
		level uint8
	}{{0, 1}, {79, 1}, {80, 2}, {180, 3}, {299, 3}, {300, 4}, {500, 4}} {
		if lv, title := progression.FriendBondLevel(tc.aff); lv != tc.level || title == "" {
			t.Errorf("FriendBondLevel(%d) = %d %q, want level %d", tc.aff, lv, title, tc.level)
		}
	}
}

func TestEnchantsForSlotMatchSlotCategory(t *testing.T) {
	for slot := range protocol.EquipSlots {
		list := progression.EnchantsForSlot(slot)
		for _, e := range list {
			if e.Category != progression.SlotCategory(slot) {
				t.Fatalf("slot %d lists enchant %q of category %d", slot, e.Name, e.Category)
			}
			if !progression.EnchantValidForSlot(e.ID, slot) {
				t.Fatalf("slot %d lists enchant %d that EnchantValidForSlot rejects", slot, e.ID)
			}
		}
		if slot == 0 && len(list) == 0 {
			t.Fatal("the weapon slot has no enchantments")
		}
	}
}

func TestSumSetBonusesNeedsTwoPieces(t *testing.T) {
	var eq [protocol.EquipSlots]string
	if b := progression.SumSetBonuses(eq); b != (progression.StatBonuses{}) {
		t.Fatalf("no gear grants set bonuses: %+v", b)
	}
	set := progression.EquipmentSetCatalog[0]
	eq[0] = set.Pieces[0]
	if b := progression.SumSetBonuses(eq); b != (progression.StatBonuses{}) {
		t.Fatalf("one piece of %s grants a set bonus: %+v", set.ID, b)
	}
	for i, id := range set.Pieces {
		eq[i] = id
	}
	if b := progression.SumSetBonuses(eq); b == (progression.StatBonuses{}) {
		t.Fatalf("the full %s set grants no bonus", set.ID)
	}
}

func TestMailIndexByIDFollowsLettersAndAuctionDefaultBuyout(t *testing.T) {
	_, p := coreLoopProfile(t, 0)
	if p.MailIndexByID(0) != -1 {
		t.Fatal("mail ID 0 must never match")
	}
	for i := range 3 {
		if err := p.PushMail(progression.MailRecord{Sender: "system", Subject: string(rune('A' + i)), Body: "x"}); err != nil {
			t.Fatalf("PushMail: %v", err)
		}
	}
	for i, m := range p.Economy.Mails {
		if m.ID == 0 {
			t.Fatalf("mail %d has no ID", i)
		}
		if got := p.MailIndexByID(m.ID); got != i {
			t.Fatalf("MailIndexByID(%d) = %d, want %d", m.ID, got, i)
		}
	}
	if p.MailIndexByID(60000) != -1 {
		t.Fatal("an unknown mail ID matched a letter")
	}
	id, _ := p.Equip.Equipped("weapon")
	if got, want := p.DefaultAuctionBuyout(id, 2), uint32(p.ItemMarketValue(id, 2)); got != want {
		t.Fatalf("DefaultAuctionBuyout = %d, want the market value %d", got, want)
	}
}
