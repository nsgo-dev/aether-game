package data

import (
	"fmt"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
	"go.yaml.in/yaml/v3"
)

// Vendor currencies.
const (
	VendorCurrencyGold  = "gold"
	VendorCurrencyHonor = "honor"
	VendorCurrencyValor = "valor"
)

// VendorOffer is one item a vendor sells, for Price of Currency per unit.
type VendorOffer struct {
	Item     string `yaml:"item"`
	Price    int    `yaml:"price"`
	Currency string `yaml:"currency,omitempty"`
}

// EffectiveCurrency returns the offer's currency, gold when unset.
func (o VendorOffer) EffectiveCurrency() string {
	if o.Currency == "" {
		return VendorCurrencyGold
	}
	return o.Currency
}

// VendorDef is one Sanctuary Town vendor: the town NPC that runs it, how close a player must stand to trade, and its offers.
type VendorDef struct {
	ID     string        `yaml:"id"`
	NPC    string        `yaml:"npc"`
	Name   string        `yaml:"name"`
	Range  float64       `yaml:"range"`
	Offers []VendorOffer `yaml:"offers"`
}

// Sells reports whether the vendor offers itemID for Gold.
func (v VendorDef) Sells(itemID string) bool {
	return slices.ContainsFunc(v.Offers, func(o VendorOffer) bool {
		return o.Item == itemID && o.EffectiveCurrency() == VendorCurrencyGold
	})
}

type vendorDoc struct {
	Vendors []VendorDef `yaml:"vendors"`
}

var (
	vendorsOnce sync.Once
	vendors     []VendorDef
	vendorsErr  error
)

// MaxVendorOfferCount caps one vendor's offers (protocol.MaxVendorOffers; data cannot import protocol).
const MaxVendorOfferCount = 32

// LoadVendors parses and validates the vendors section of the embedded shop.yaml once.
func LoadVendors() ([]VendorDef, error) {
	vendorsOnce.Do(func() {
		vendors, vendorsErr = parseVendors()
	})
	return vendors, vendorsErr
}

// Vendors returns the embedded vendors and panics if they do not load; data tests guarantee they do.
func Vendors() []VendorDef {
	v, err := LoadVendors()
	if err != nil {
		panic(err)
	}
	return v
}

func parseVendors() ([]VendorDef, error) {
	raw, err := embeddedFS.ReadFile("shop.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read shop.yaml: %w", err)
	}
	var doc vendorDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("data: parse shop.yaml vendors: %w", err)
	}
	var shop ShopCatalog
	if err := yaml.Unmarshal(raw, &shop); err != nil {
		return nil, fmt.Errorf("data: parse shop.yaml: %w", err)
	}
	itemsRaw, err := embeddedFS.ReadFile("items.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read items.yaml: %w", err)
	}
	items, err := inventory.Parse(itemsRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse items.yaml: %w", err)
	}
	if err := validateVendors(doc.Vendors, shop, items); err != nil {
		return nil, fmt.Errorf("data: shop.yaml vendors: %w", err)
	}
	return doc.Vendors, nil
}

func validateVendors(vs []VendorDef, shop ShopCatalog, items *inventory.Catalog) error {
	if len(vs) < 3 {
		return fmt.Errorf("%d vendors, want at least 3", len(vs))
	}
	goldPrice := make(map[string]int, len(shop.Items))
	for _, se := range shop.Items {
		goldPrice[se.Item] = se.Price
	}
	ids, npcs := map[string]bool{}, map[string]bool{}
	for _, v := range vs {
		if v.ID == "" || ids[v.ID] || v.NPC == "" || npcs[v.NPC] || v.Name == "" {
			return fmt.Errorf("vendor %q needs a unique id, its own npc and a name", v.ID)
		}
		ids[v.ID], npcs[v.NPC] = true, true
		if !(v.Range > 0) {
			return fmt.Errorf("vendor %s: range must be > 0", v.ID)
		}
		if len(v.Offers) == 0 || len(v.Offers) > MaxVendorOfferCount {
			return fmt.Errorf("vendor %s: %d offers, want 1..%d", v.ID, len(v.Offers), MaxVendorOfferCount)
		}
		for _, o := range v.Offers {
			if !items.Has(o.Item) || o.Price <= 0 {
				return fmt.Errorf("vendor %s: invalid offer %q price %d", v.ID, o.Item, o.Price)
			}
			switch o.EffectiveCurrency() {
			case VendorCurrencyGold:
				if p, listed := goldPrice[o.Item]; listed && p != o.Price {
					return fmt.Errorf("vendor %s: %s costs %d but the items list says %d", v.ID, o.Item, o.Price, p)
				}
			case VendorCurrencyHonor, VendorCurrencyValor:
			default:
				return fmt.Errorf("vendor %s: unknown currency %q", v.ID, o.Currency)
			}
		}
	}
	// Every Gold item of the items list must be sold by some vendor, or CmdBuyItem could never buy it.
	for _, se := range shop.Items {
		if !slices.ContainsFunc(vs, func(v VendorDef) bool { return v.Sells(se.Item) }) {
			return fmt.Errorf("shop item %s is sold by no vendor", se.Item)
		}
	}
	return nil
}
