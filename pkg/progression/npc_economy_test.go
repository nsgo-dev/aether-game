package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestMerchantBuyBulkSellBuybackAndJunk(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "MerchantTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 500

	// Buy 5x Health Potion (index 0, 25G each = 125G).
	name, bought, err := p.BuyShopIndexQty(0, 5)
	if err != nil || bought != 5 || name == "" {
		t.Fatalf("BuyShopIndexQty(0,5) = (%q,%d,%v)", name, bought, err)
	}
	if p.Gold != 375 {
		t.Fatalf("expected 375G after buying 5 potions, got %d", p.Gold)
	}

	// Find potion slot and sell it -> Gold increases and Buyback records it.
	potSlot := -1
	for i := range p.Bag.Len() {
		if p.Bag.Slot(i).Item == "health-potion" {
			potSlot = i
			break
		}
	}
	if potSlot < 0 {
		t.Fatal("expected health-potion stack in bag")
	}
	_, soldCnt, earned, err := p.SellBagSlot(potSlot)
	if err != nil || soldCnt < 5 || earned <= 0 {
		t.Fatalf("SellBagSlot failed: cnt=%d earned=%d err=%v", soldCnt, earned, err)
	}
	if len(p.Buyback) != 1 || p.Buyback[0].ItemID != "health-potion" || p.Buyback[0].Count != soldCnt {
		t.Fatalf("expected Buyback[0] to hold sold potions, got %+v", p.Buyback)
	}
	goldAfterSell := p.Gold

	// Buyback index 0 restores exact stack at exact sell price.
	_, bbCnt, bbPrice, err := p.BuybackIndex(0)
	if err != nil || bbCnt != soldCnt || bbPrice != earned {
		t.Fatalf("BuybackIndex(0) = (%d,%d,%v)", bbCnt, bbPrice, err)
	}
	if p.Gold != goldAfterSell-earned || len(p.Buyback) != 0 {
		t.Fatalf("expected gold=%d and empty buyback, got gold=%d buyback=%+v", goldAfterSell-earned, p.Gold, p.Buyback)
	}

	// Add a duplicate inferior starter weapon to bag and run SellJunkGear.
	_, _ = p.Bag.Add("starter-blade", 1)
	soldJunk, junkGold := p.SellJunkGear()
	if soldJunk < 1 || junkGold <= 0 {
		t.Fatalf("expected SellJunkGear to sell duplicate starter-blade, got sold=%d gold=%d", soldJunk, junkGold)
	}
}

func TestTrainerUpgradeAllAndSwitchClass(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Trainee", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 500
	_, _ = p.Bag.Add("aether-shard", 10)

	upgraded := p.UpgradeAllAffordableSkills()
	if upgraded < 3 {
		t.Fatalf("expected UpgradeAllAffordableSkills to train >=3 skills, got %d", upgraded)
	}

	clsName, err := p.SwitchClass(2)
	if err != nil || p.Class != 2 || clsName == "" {
		t.Fatalf("SwitchClass(2) = (%q,%v) class=%d", clsName, err, p.Class)
	}
	if _, err := p.SwitchClass(2); err == nil {
		t.Fatal("expected switching to same class to return error")
	}
}
