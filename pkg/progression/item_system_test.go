package progression_test

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestWarehouseStackingSplittingBindingAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	// The tank class: the BoE knight-cuirass below is tank plate, which the server refuses to put on other roles.
	p, err := progression.NewProfile(bundle, "VaultKeeper", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 500
	_, _, _ = p.AddItemWithBind("health-potion", 8, false) // starter 2 + 8 = 10

	// 1. Stack splitting in Bag (10 -> 5 + 5), then SortBag merges back to 10.
	potSlot := -1
	for i := range p.Bag.Len() {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == "health-potion" && st.Count >= 10 {
			potSlot = i
			break
		}
	}
	if potSlot < 0 {
		t.Fatal("health-potion stack not found")
	}
	dstSlot, splitCnt, err := p.SplitBagSlot(potSlot)
	if err != nil || splitCnt != 5 || p.Bag.Slot(potSlot).Count != 5 || p.Bag.Slot(dstSlot).Count != 5 {
		t.Fatalf("SplitBagSlot: dst=%d split=%d err=%v counts=(%d,%d)",
			dstSlot, splitCnt, err, p.Bag.Slot(potSlot).Count, p.Bag.Slot(dstSlot).Count)
	}
	p.SortBag()
	if p.Bag.Count("health-potion") != 10 {
		t.Fatalf("after SortBag health-potion count = %d, want 10", p.Bag.Count("health-potion"))
	}

	// 2. Item Binding rules: BoE (knight-cuirass) starts unbound, binds upon equip->unequip; BoP (aether-relic-blade) binds on pickup.
	if progression.ItemBindKind(bundle, "knight-cuirass") != progression.BindOnEquip {
		t.Fatalf("knight-cuirass bind kind = %d, want BindOnEquip", progression.ItemBindKind(bundle, "knight-cuirass"))
	}
	if progression.ItemBindKind(bundle, "aether-relic-blade") != progression.BindOnPickup {
		t.Fatalf("aether-relic-blade bind kind = %d, want BindOnPickup", progression.ItemBindKind(bundle, "aether-relic-blade"))
	}
	if _, _, err := p.AddItemWithBind("knight-cuirass", 1, false); err != nil {
		t.Fatalf("AddItemWithBind BoE: %v", err)
	}
	boeSlot := -1
	for i := range p.Bag.Len() {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == "knight-cuirass" {
			boeSlot = i
			break
		}
	}
	if boeSlot < 0 || p.BagBound[boeSlot] {
		t.Fatalf("BoE item should start unbound in bag: slot=%d bound=%v", boeSlot, boeSlot >= 0 && p.BagBound[boeSlot])
	}
	// Equipping BoE binds it; unequipping returns it Soulbound! knight-cuirass needs level 10 to equip.
	p.Level = 10
	if _, err := p.EquipBagSlot(boeSlot); err != nil {
		t.Fatalf("EquipBagSlot BoE: %v", err)
	}
	if _, err := p.UnequipSlot(1); err != nil { // slot 1 = armor
		t.Fatalf("UnequipSlot(1): %v", err)
	}
	boundSlot := -1
	for i := range p.Bag.Len() {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == "knight-cuirass" {
			boundSlot = i
			break
		}
	}
	if boundSlot < 0 || !p.BagBound[boundSlot] {
		t.Fatalf("expected unequipped BoE armor to be Soulbound: slot=%d bound=%v", boundSlot, boundSlot >= 0 && p.BagBound[boundSlot])
	}

	// 3. Warehouse deposit preserves Soulbound flag, one-click deposit materials, Gold Vault, and SortBank.
	if _, moved, err := p.DepositBagSlotToBank(boundSlot); err != nil || moved != 1 {
		t.Fatalf("DepositBagSlotToBank: moved=%d err=%v", moved, err)
	}
	bankSlot := -1
	for i := range p.Bank.Len() {
		if st := p.Bank.Slot(i); !st.Empty() && st.Item == "knight-cuirass" {
			bankSlot = i
			break
		}
	}
	if bankSlot < 0 || !p.BankBound[bankSlot] {
		t.Fatalf("expected Soulbound flag preserved in Warehouse: slot=%d bound=%v", bankSlot, bankSlot >= 0 && p.BankBound[bankSlot])
	}
	// Deposit all materials/gems (starter bag has gem-ruby & gem-topaz).
	stacksMoved, itemsMoved := p.DepositAllMaterialsToBank()
	if stacksMoved < 2 || itemsMoved < 2 || p.Bank.Count("gem-ruby") != 1 || p.Bank.Count("gem-topaz") != 1 {
		t.Fatalf("DepositAllMaterialsToBank: stacks=%d items=%d bankRuby=%d bankTopaz=%d",
			stacksMoved, itemsMoved, p.Bank.Count("gem-ruby"), p.Bank.Count("gem-topaz"))
	}
	// Gold Vault deposit & withdraw.
	if dep, err := p.DepositGoldToBank(250); err != nil || dep != 250 || p.Gold != 250 || p.BankGold != 250 {
		t.Fatalf("DepositGoldToBank: dep=%d err=%v gold=%d bankGold=%d", dep, err, p.Gold, p.BankGold)
	}
	if wd, err := p.WithdrawGoldFromBank(100); err != nil || wd != 100 || p.Gold != 350 || p.BankGold != 150 {
		t.Fatalf("WithdrawGoldFromBank: wd=%d err=%v gold=%d bankGold=%d", wd, err, p.Gold, p.BankGold)
	}
	p.SortBank()

	// 4. JSON Snapshot -> Restore preserves Bank, BankBound, BankGold, and BagBound!
	raw, err := json.Marshal(p.Snapshot())
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var snap progression.ProfileSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	restored, err := progression.NewProfile(bundle, "VaultKeeper", 1)
	if err != nil {
		t.Fatalf("NewProfile restore: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.BankGold != 150 || restored.Bank.Count("knight-cuirass") != 1 || restored.Bank.Count("gem-ruby") != 1 {
		t.Fatalf("restored bank state mismatch: gold=%d cuirass=%d ruby=%d",
			restored.BankGold, restored.Bank.Count("knight-cuirass"), restored.Bank.Count("gem-ruby"))
	}
	restoredCuirassBound := false
	for i := range restored.Bank.Len() {
		if st := restored.Bank.Slot(i); !st.Empty() && st.Item == "knight-cuirass" {
			restoredCuirassBound = restored.BankBound[i]
			break
		}
	}
	if !restoredCuirassBound {
		t.Fatal("expected restored Warehouse knight-cuirass to stay Soulbound")
	}

	// 5. Overworld loot tables roll valid items across all 3 mob tiers.
	for _, kind := range []uint8{1, 3, 4} {
		drops := p.RollOverworldDrops(kind)
		if len(drops) == 0 {
			t.Fatalf("RollOverworldDrops(kind=%d) returned empty drops", kind)
		}
	}
}
