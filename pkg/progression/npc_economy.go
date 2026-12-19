package progression

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

// BuybackRecord holds one recently sold stack that can be repurchased from the Merchant.
type BuybackRecord struct {
	ItemID string
	Count  int
	Price  int
	Bound  bool
}

// ItemSellPrice returns the merchant sell price (per unit) in Gold for itemID. An item any merchant sells for Gold sells back for at most GoldSellBackPct of its cheapest Gold price, so buying and reselling always loses at least three quarters of the gold.
func ItemSellPrice(bundle *data.Bundle, itemID string) int {
	if bundle == nil || itemID == "" {
		return 0
	}
	price := itemBaseSellPrice(bundle, itemID)
	if buy := cheapestGoldPrice(bundle, itemID); buy > 0 {
		price = min(price, max(1, buy*GoldSellBackPct/100))
	}
	return price
}

// cheapestGoldPrice returns the lowest Gold price any merchant (the shop price list or a vendor offer) asks for itemID, or 0 when nobody sells it for Gold.
func cheapestGoldPrice(bundle *data.Bundle, itemID string) int {
	best := 0
	consider := func(price int) {
		if price > 0 && (best == 0 || price < best) {
			best = price
		}
	}
	for _, entry := range bundle.Shop.Items {
		if entry.Item == itemID {
			consider(entry.Price)
		}
	}
	for _, v := range data.Vendors() {
		for _, o := range v.Offers {
			if o.Item == itemID && o.EffectiveCurrency() == data.VendorCurrencyGold {
				consider(o.Price)
			}
		}
	}
	return best
}

// itemBaseSellPrice is the sell price by item kind and rarity, before the merchant buy-back cap.
func itemBaseSellPrice(bundle *data.Bundle, itemID string) int {
	def, ok := bundle.Items.Item(itemID)
	if !ok {
		return 5
	}
	if def.HasTag("material") {
		return 12
	}
	if def.HasTag("gem") {
		return 30
	}
	if def.HasTag("consumable") {
		return 10
	}
	switch rarityRank(def) {
	case 4:
		return 140
	case 3:
		return 85
	case 2:
		return 48
	case 1:
		return 24
	default:
		return 12
	}
}

// BuyShopIndexQty purchases qty units (1..10) of shop entry idx using Gold.
func (p *Profile) BuyShopIndexQty(idx, qty int) (string, int, error) {
	if qty < 1 {
		qty = 1
	}
	if idx < 0 || idx >= len(p.bundle.Shop.Items) {
		return "", 0, fmt.Errorf("progression: invalid shop index %d", idx)
	}
	entry := p.bundle.Shop.Items[idx]
	def, ok := p.bundle.Items.Item(entry.Item)
	if !ok {
		return "", 0, fmt.Errorf("progression: unknown shop item %q", entry.Item)
	}
	if def.MaxStack <= 1 && qty > 1 {
		qty = 1
	}
	totalCost := entry.Price * qty
	if p.Gold < totalCost {
		return "", 0, fmt.Errorf("progression: not enough gold (need %d)", totalCost)
	}
	added, err := p.addIntoContainer(p.Bag, &p.BagBound, entry.Item, qty, ItemBindKind(p.bundle, entry.Item) == BindOnPickup)
	if err != nil || added == 0 {
		return "", 0, fmt.Errorf("progression: bag full")
	}
	spent := entry.Price * added
	p.Gold -= spent
	p.RecordQuestEvent(quest.Collected{Item: "shop-purchase", Amount: added}.Event())
	name := def.Name
	if name == "" {
		name = entry.Item
	}
	return name, added, nil
}

// vendorCurrency maps a shop.yaml vendor currency to the wallet balance it is paid from.
func vendorCurrency(kind string) (Currency, bool) {
	switch kind {
	case data.VendorCurrencyGold, "":
		return CurrencyGold, true
	case data.VendorCurrencyHonor:
		return CurrencyHonor, true
	case data.VendorCurrencyValor:
		return CurrencyValor, true
	}
	return 0, false
}

// BuyVendorOffer buys qty units (1 for unstackable items) of a vendor offer, paying its price per unit in the offer's currency (Gold, Honor or Valor). Nothing is charged unless the items fit in the bag.
func (p *Profile) BuyVendorOffer(o data.VendorOffer, qty int) (name string, added int, err error) {
	cur, ok := vendorCurrency(o.Currency)
	if !ok || o.Price <= 0 {
		return "", 0, fmt.Errorf("progression: invalid vendor offer %q", o.Item)
	}
	def, ok := p.bundle.Items.Item(o.Item)
	if !ok {
		return "", 0, fmt.Errorf("progression: unknown vendor item %q", o.Item)
	}
	qty = max(1, qty)
	if def.MaxStack <= 1 {
		qty = 1
	}
	bal := p.balance(cur)
	if bal == nil || *bal < o.Price*qty {
		return "", 0, fmt.Errorf("progression: not enough %s (need %d)", CurrencyName(cur), o.Price*qty)
	}
	added, err = p.addIntoContainer(p.Bag, &p.BagBound, o.Item, qty, ItemBindKind(p.bundle, o.Item) == BindOnPickup)
	if err != nil || added == 0 {
		return "", 0, fmt.Errorf("progression: bag full")
	}
	*bal -= o.Price * added
	if cur == CurrencyGold {
		p.RecordQuestEvent(quest.Collected{Item: "shop-purchase", Amount: added}.Event())
	}
	name = def.Name
	if name == "" {
		name = o.Item
	}
	return name, added, nil
}

// ClearBuyback forgets every repurchasable sale. Buyback only lasts until logout: it is not part of the saved profile, and a session that ends clears it explicitly.
func (p *Profile) ClearBuyback() {
	p.Buyback = nil
}

func (p *Profile) pushBuyback(rec BuybackRecord) {
	if rec.ItemID == "" || rec.Count <= 0 {
		return
	}
	out := make([]BuybackRecord, 0, min(len(p.Buyback)+1, protocol.MaxBuybackItems))
	out = append(out, rec)
	for _, existing := range p.Buyback {
		if len(out) >= protocol.MaxBuybackItems {
			break
		}
		out = append(out, existing)
	}
	p.Buyback = out
}

// SellBagSlot sells the entire item stack at bagSlot to the merchant, awarding Gold
// and pushing the entry onto the Buyback buffer for safe repurchase.
func (p *Profile) SellBagSlot(bagSlot int) (name string, count int, gold int, err error) {
	if bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return "", 0, 0, fmt.Errorf("progression: invalid bag slot %d", bagSlot)
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", 0, 0, fmt.Errorf("progression: bag slot %d is empty", bagSlot)
	}
	unitPrice := ItemSellPrice(p.bundle, st.Item)
	if unitPrice <= 0 {
		return "", 0, 0, fmt.Errorf("progression: item %q cannot be sold", st.Item)
	}
	wasBound := p.BagBound[bagSlot]
	if _, err := p.Bag.RemoveAt(bagSlot, st.Count); err != nil {
		return "", 0, 0, err
	}
	if p.Bag.Slot(bagSlot).Empty() {
		p.BagBound[bagSlot] = false
	}
	totalGold := unitPrice * st.Count
	p.creditGold(totalGold)
	p.pushBuyback(BuybackRecord{
		ItemID: st.Item,
		Count:  st.Count,
		Price:  totalGold,
		Bound:  wasBound,
	})
	name = st.Item
	if def, ok := p.bundle.Items.Item(st.Item); ok && def.Name != "" {
		name = def.Name
	}
	return name, st.Count, totalGold, nil
}

// BuybackIndex repurchases a previously sold item stack from Buyback[idx] at its exact sell price.
func (p *Profile) BuybackIndex(idx int) (name string, count int, price int, err error) {
	if idx < 0 || idx >= len(p.Buyback) {
		return "", 0, 0, fmt.Errorf("progression: invalid buyback index %d", idx)
	}
	rec := p.Buyback[idx]
	if p.Gold < rec.Price {
		return "", 0, 0, fmt.Errorf("progression: need %d gold to buyback", rec.Price)
	}
	if p.boundRoom(p.Bag, &p.BagBound, rec.ItemID, rec.Bound) < rec.Count {
		return "", 0, 0, fmt.Errorf("progression: not enough bag space for buyback")
	}
	added, err := p.addIntoContainer(p.Bag, &p.BagBound, rec.ItemID, rec.Count, rec.Bound)
	if err != nil || added < rec.Count {
		return "", 0, 0, fmt.Errorf("progression: buyback placed %d of %d %s: %v", added, rec.Count, rec.ItemID, err)
	}
	p.Gold -= rec.Price
	p.Buyback = append(p.Buyback[:idx], p.Buyback[idx+1:]...)
	name = rec.ItemID
	if def, ok := p.bundle.Items.Item(rec.ItemID); ok && def.Name != "" {
		name = def.Name
	}
	return name, rec.Count, rec.Price, nil
}

// SellJunkGear sells every inferior or duplicate non-equipped gear piece in Bag,
// recording each in Buyback and returning (soldStacks, totalGold).
func (p *Profile) SellJunkGear() (sold int, totalGold int) {
	for i := range p.Bag.Len() {
		st := p.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok || def.Equip == "" {
			continue
		}
		// Never auto-sell legendary gear.
		if rarityRank(def) >= 4 {
			continue
		}
		eqID, hasEq := p.Equip.Equipped(def.Equip)
		if !hasEq {
			continue
		}
		eqDef, okEq := p.bundle.Items.Item(eqID)
		if !okEq {
			continue
		}
		// Sell if strictly inferior or identical duplicate to what is already worn.
		if p.itemScore(def) <= p.itemScore(eqDef) {
			if _, _, g, err := p.SellBagSlot(i); err == nil {
				sold++
				totalGold += g
			}
		}
	}
	return sold, totalGold
}

// UpgradeAllAffordableSkills trains every active class skill that the player currently
// has enough Gold and Aether Shards to rank up, stopping when resources run low.
func (p *Profile) UpgradeAllAffordableSkills() (upgraded int) {
	cls := p.bundle.ClassByIndex(p.Class)
	for {
		progressed := false
		for i := range min(6, len(cls.Skills)) {
			if _, _, err := p.UpgradeSkill(i); err == nil {
				upgraded++
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return upgraded
}

// SwitchClass changes the character's active combat specialization (0=Vanguard, 1=Cleric, 2=Arcanist).
func (p *Profile) SwitchClass(classIdx uint8) (string, error) {
	n := len(p.bundle.Classes.Classes)
	if n == 0 {
		return "", fmt.Errorf("progression: no classes configured")
	}
	next := classIdx % uint8(n)
	if p.Class == next {
		return p.bundle.ClassByIndex(next).Name, fmt.Errorf("progression: already %s", p.bundle.ClassByIndex(next).Name)
	}
	p.Class = next
	return p.bundle.ClassByIndex(next).Name, nil
}
