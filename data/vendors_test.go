package data

import "testing"

func TestVendorsCoverGeneralSuppliesAndCurrencyGear(t *testing.T) {
	vs, err := LoadVendors()
	if err != nil {
		t.Fatalf("LoadVendors: %v", err)
	}
	b, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	byID := map[string]VendorDef{}
	for _, v := range vs {
		byID[v.ID] = v
	}
	general, supplies, qm := byID["general"], byID["supplies"], byID["quartermaster"]
	if !general.Sells("health-potion") || !general.Sells("mana-potion") {
		t.Error("the general vendor must sell the basic potions")
	}
	for _, mat := range []string{"iron-ore", "sunleaf-herb", "frost-fish", "wild-meat", "gem-ruby"} {
		if !supplies.Sells(mat) {
			t.Errorf("the profession supplies vendor does not sell %s", mat)
		}
	}
	currencyGear := 0
	for _, o := range qm.Offers {
		def, ok := b.Items.Item(o.Item)
		if o.EffectiveCurrency() != VendorCurrencyGold && ok && def.HasTag("gear") {
			currencyGear++
		}
	}
	if currencyGear < 3 {
		t.Errorf("the quartermaster sells %d currency-priced gear pieces, want at least 3", currencyGear)
	}
	if general.NPC == supplies.NPC || supplies.NPC == qm.NPC {
		t.Error("each vendor needs its own NPC")
	}
}

func TestVendorValidationRefusesMismatchedGoldPrice(t *testing.T) {
	b, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	vs := append([]VendorDef(nil), Vendors()...)
	bad := vs[0]
	bad.Offers = append([]VendorOffer(nil), bad.Offers...)
	bad.Offers[0].Price++
	vs[0] = bad
	if err := validateVendors(vs, b.Shop, b.Items); err == nil {
		t.Fatal("a vendor offer that disagrees with the items list price was accepted")
	}
	if err := validateVendors(Vendors()[:2], b.Shop, b.Items); err == nil {
		t.Fatal("fewer than 3 vendors accepted")
	}
}
