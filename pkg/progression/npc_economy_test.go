package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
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

func TestBuybackKeepsTheLastTwelveSalesUntilLogout(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Seller", 1)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	// 14 single sales: the buyback list keeps the newest 12, newest first.
	for i := range 14 {
		slot := -1
		if _, err := p.Bag.Add("iron-ore", 1); err != nil {
			t.Fatalf("Bag.Add: %v", err)
		}
		for s := range p.Bag.Len() {
			if p.Bag.Slot(s).Item == "iron-ore" {
				slot = s
				break
			}
		}
		if _, _, _, err := p.SellBagSlot(slot); err != nil {
			t.Fatalf("sale %d: %v", i, err)
		}
	}
	if len(p.Buyback) != protocol.MaxBuybackItems || protocol.MaxBuybackItems != 12 {
		t.Fatalf("buyback holds %d entries, want 12", len(p.Buyback))
	}
	// Buyback costs exactly the sale price.
	gold, wantPrice := p.Gold, p.Buyback[0].Price
	_, _, price, err := p.BuybackIndex(0)
	if err != nil || price != wantPrice || price <= 0 || p.Gold != gold-price {
		t.Fatalf("buyback price %d err %v gold %d -> %d", price, err, gold, p.Gold)
	}
	// Buyback is not saved: a fresh login from the snapshot starts empty.
	if len(p.Buyback) == 0 {
		t.Fatal("expected remaining buyback entries before logout")
	}
	restored, err := progression.NewProfile(bundle, "Seller", 1)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if err := restored.Restore(p.Snapshot()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(restored.Buyback) != 0 {
		t.Fatalf("buyback survived logout: %+v", restored.Buyback)
	}
	p.ClearBuyback()
	if len(p.Buyback) != 0 {
		t.Fatal("ClearBuyback left entries")
	}
}

func TestVendorOfferPaysTheOfferCurrency(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Buyer", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	honor := data.VendorOffer{Item: "windstrider-boots", Price: 500, Currency: data.VendorCurrencyHonor}
	p.Economy.Honor = 499
	if _, _, err := p.BuyVendorOffer(honor, 1); err == nil {
		t.Fatal("bought an Honor offer without enough Honor")
	}
	p.Economy.Honor = 650
	gold := p.Gold
	name, n, err := p.BuyVendorOffer(honor, 3)
	if err != nil || n != 1 || name == "" {
		t.Fatalf("BuyVendorOffer(honor) = %q %d %v", name, n, err)
	}
	if p.Economy.Honor != 150 || p.Gold != gold {
		t.Fatalf("honor %d gold %d, want 150 honor and untouched gold", p.Economy.Honor, p.Gold)
	}
	ore := data.VendorOffer{Item: "iron-ore", Price: 24}
	p.Gold = 100
	if _, n, err := p.BuyVendorOffer(ore, 4); err != nil || n != 4 || p.Gold != 4 {
		t.Fatalf("gold offer: n=%d err=%v gold=%d", n, err, p.Gold)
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
