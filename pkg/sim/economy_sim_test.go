package sim

import (
	"sort"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// goldLedger tallies gold per GoldFlows id, checked against the profile's real balance after every step.
type goldLedger struct {
	t     *testing.T
	p     *progression.Profile
	flows map[string]int
}

// track runs step and books the change of p.Gold it caused under flow id (positive for faucets, negative for sinks).
func (l *goldLedger) track(id string, step func()) {
	l.t.Helper()
	flow, ok := progression.GoldFlowByID(id)
	if !ok {
		l.t.Fatalf("flow %q is not in progression.GoldFlows", id)
	}
	before := l.p.Gold
	step()
	delta := l.p.Gold - before
	if (flow.Kind == progression.GoldFaucet && delta < 0) || (flow.Kind == progression.GoldSink && delta > 0) {
		l.t.Fatalf("flow %s moved gold the wrong way: %+d", id, delta)
	}
	l.flows[id] += delta
}

func (l *goldLedger) total(kind progression.GoldFlowKind) int {
	sum := 0
	for id, v := range l.flows {
		if f, _ := progression.GoldFlowByID(id); f.Kind == kind {
			sum += v
		}
	}
	return sum
}

// TestTenHourMaxLevelGoldBalance plays ten hours of a Lv.30 character's open-world routine through the real reward and cost functions and checks the net gold per hour stays inside progression's documented band, with the recurring sinks taking back at least GoldSinkShareMin percent of the income.
//
// The routine per hour: 50 kills rotating over the Lv.24+ camps (camp gold, loot rolls and the ground gold of the first drop), one World Boss, then town: sell the loot that is not worth listing, list up to two pieces of rare gear on the Auction House (deposit, and the house cut when they sell), restock 10 health and 10 mana potions, send two letters, run a faction supply commission, enhance and rank up skills while gold and shards allow. Halfway through, the character resets its raid lockout (MaxRaidResetsPerWeek allows one). Auction House sale proceeds come from other players, so they are a transfer: the ledger counts only the deposit and the cut.
func TestTenHourMaxLevelGoldBalance(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, err := progression.NewProfile(b, "金币模型", 0)
	if err != nil {
		t.Fatal(err)
	}
	p.Level = 30
	p.Gold = 0
	l := &goldLedger{t: t, p: p, flows: map[string]int{}}

	var camps, bosses []world.MonsterCampDef
	for _, c := range world.MonsterCamps {
		switch {
		case len(c.ID) > 10 && c.ID[:10] == "worldboss-":
			bosses = append(bosses, c)
		case c.Level >= 24:
			camps = append(camps, c)
		}
	}
	if len(camps) < 4 || len(bosses) == 0 {
		t.Fatalf("expected Lv.24+ camps and World Bosses, got %d and %d", len(camps), len(bosses))
	}
	shopIdx := func(item string) int {
		for i, e := range b.Shop.Items {
			if e.Item == item {
				return i
			}
		}
		t.Fatalf("%s is not sold", item)
		return -1
	}
	kill := func(c world.MonsterCampDef) {
		l.track("camp-kill", func() { p.OnOverworldKillCamp(c.ID, c.Kind, c.Gold, c.XP, c.Shards) })
		drops := p.RollOverworldDrops(c.Kind)
		for i, d := range drops {
			_, _, _ = p.AddItemWithBind(d.Item, max(1, d.Count), progression.ItemBindKind(b, d.Item) == progression.BindOnPickup)
			if i == 0 {
				l.track("loot-gold", func() { p.CreditGold(max(5, c.Gold/2)) })
			}
		}
	}

	const hours = 10
	listed := 0
	for h := range hours {
		for k := range 50 {
			kill(camps[(h*50+k)%len(camps)])
		}
		kill(bosses[h%len(bosses)])

		// Town: list rare gear, sell the rest of the loot.
		posted := 0
		for i := range progression.BagSize {
			st := p.Bag.Slot(i)
			if st.Empty() || st.Item == "aether-shard" || p.BagBound[i] {
				continue
			}
			def, _ := b.Items.Item(st.Item)
			if def.HasTag("consumable") {
				continue
			}
			if def.Equip != "" && progression.ItemRarityTier(b, st.Item) >= 2 && posted < 2 {
				buyout := p.DefaultAuctionBuyout(st.Item, st.Count)
				var deposit uint32
				l.track("auction-deposit", func() {
					_, _, deposit, err = p.EscrowBagItemForAuction(i, buyout)
				})
				if err == nil && deposit > 0 {
					posted++
					listed++
					// The listing sells to another player: the buyer's gold is a transfer, the house cut leaves the economy.
					l.flows["auction-cut"] -= int(progression.AuctionCut(buyout))
				}
				continue
			}
			l.track("vendor-sell", func() { _, _, _, _ = p.SellBagSlot(i) })
		}
		l.track("vendor-goods", func() {
			for _, item := range []string{"health-potion", "mana-potion"} {
				if _, _, err := p.BuyShopIndexQty(shopIdx(item), 10); err != nil {
					t.Fatalf("hour %d: buying %s: %v", h, item, err)
				}
			}
		})
		for range 2 {
			l.track("mail-postage", func() {
				if _, err := p.SendMail("同伴", 0, -1, 0); err != nil {
					t.Fatalf("hour %d: postage: %v", h, err)
				}
			})
		}
		l.track("faction-commission", func() { _, _, _ = p.CompleteFactionCommission(h % len(progression.FactionCatalog)) })
		if h == 4 {
			p.Instance.RaidBossMask = [4]uint8{1}
			l.track("raid-reset", func() {
				if _, err := p.ResetRaidLockout(); err != nil {
					t.Fatalf("hour %d: raid reset: %v", h, err)
				}
			})
		}
		l.track("enhancement", func() {
			for slot := range progression.EquipmentSlotNames {
				_, _ = p.EnhanceSlot(slot)
			}
		})
		l.track("skill-rank", func() { p.UpgradeAllAffordableSkills() })
	}

	faucets, sinks := l.total(progression.GoldFaucet), -l.total(progression.GoldSink)
	net := (faucets - sinks) / hours
	ids := make([]string, 0, len(l.flows))
	for id := range l.flows {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t.Logf("%-20s %+8d gold over %d h", id, l.flows[id], hours)
	}
	t.Logf("gross %d, sinks %d (%d%%), net %d gold/h, %d listings", faucets, sinks, sinks*100/max(1, faucets), net, listed)

	if net < progression.GoldNetPerHourMin || net > progression.GoldNetPerHourMax {
		t.Fatalf("net income %d gold/h is outside the documented band [%d, %d]", net, progression.GoldNetPerHourMin, progression.GoldNetPerHourMax)
	}
	if sinks*100 < faucets*progression.GoldSinkShareMin {
		t.Fatalf("sinks take back %d of %d gold (%d%%), want at least %d%%", sinks, faucets, sinks*100/max(1, faucets), progression.GoldSinkShareMin)
	}
	recurring := 0
	for id, v := range l.flows {
		if f, _ := progression.GoldFlowByID(id); f.Kind == progression.GoldSink && f.Recurring && v < 0 {
			recurring++
		}
	}
	if recurring < 5 {
		t.Fatalf("only %d recurring sinks drained gold in ten hours, want at least 5", recurring)
	}
	// The house cut is paid out of the buyer's gold, so everything else the ledger booked must add up to the character's balance.
	booked := 0
	for id, v := range l.flows {
		if id != "auction-cut" {
			booked += v
		}
	}
	if p.Gold != booked {
		t.Fatalf("balance %d disagrees with the ledger %d", p.Gold, booked)
	}
}

// TestGoldFlowTableAndMerchantBuyBack checks the faucet and sink table (unique ids, at least six sinks, recurring sinks for steady play) and that no merchant buys an item back for more than GoldSellBackPct of the cheapest Gold price anyone sells it for.
func TestGoldFlowTableAndMerchantBuyBack(t *testing.T) {
	seen := map[string]bool{}
	sinks, recurring := 0, 0
	for _, f := range progression.GoldFlows {
		if f.ID == "" || f.Source == "" || seen[f.ID] {
			t.Fatalf("bad or duplicate flow %+v", f)
		}
		seen[f.ID] = true
		if f.Kind == progression.GoldSink {
			sinks++
			if f.Recurring {
				recurring++
			}
		}
	}
	if sinks < 6 || recurring < 5 {
		t.Fatalf("the economy needs at least 6 sinks (5 recurring), has %d (%d)", sinks, recurring)
	}

	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	check := func(where, item string, price int) {
		if price <= 0 {
			return
		}
		if sell := progression.ItemSellPrice(b, item); sell*100 > price*progression.GoldSellBackPct {
			t.Fatalf("%s: %s sells for %d but buys back for %d (over %d%%)", where, item, price, sell, progression.GoldSellBackPct)
		}
	}
	for _, e := range b.Shop.Items {
		check("shop", e.Item, e.Price)
	}
	for _, v := range data.Vendors() {
		for _, o := range v.Offers {
			if o.EffectiveCurrency() == data.VendorCurrencyGold {
				check(v.ID, o.Item, o.Price)
			}
		}
	}
}
