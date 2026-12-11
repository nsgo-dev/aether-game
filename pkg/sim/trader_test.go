package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func traderCmd(w *World, arg uint8) {
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: arg})
}

// TestCrossRealmTraderRoundTripsNeverMintGold proves that buying a trader's specialty stock with gold and trading it straight back, at every trader and for small and large gold offers, never ends with more gold than the player started with.
func TestCrossRealmTraderRoundTripsNeverMintGold(t *testing.T) {
	for idx := range CrossRealmTraders {
		for _, goldCmd := range []uint8{protocol.TradeActAddGold50, protocol.TradeActAddGold200} {
			w := newSharedWorld(t, 900+uint64(idx), progression.NewMemoryStore(), NewLiveOpsHub())
			if err := w.AddPlayer(1, "商旅", 0); err != nil {
				t.Fatalf("AddPlayer: %v", err)
			}
			p := w.players[1]
			p.profile.Gold = 1000
			start := p.profile.Gold
			tr := CrossRealmTraders[idx]

			traderCmd(w, protocol.TradeActOpenPartnerBase+uint8(idx))
			traderCmd(w, goldCmd)
			var bought []protocol.TradeItemView
			if p.trade != nil {
				bought = append(bought, p.trade.partnerItems...)
			}
			traderCmd(w, protocol.TradeActLock)
			traderCmd(w, protocol.TradeActConfirm)
			if len(bought) == 0 {
				// The offer did not cover one unit: nothing may change hands.
				if p.profile.Gold != start {
					t.Fatalf("trader %s: gold changed %d -> %d with no counter-offer", tr.Name, start, p.profile.Gold)
				}
				continue
			}
			// Trade every purchased unit back to the same trader.
			traderCmd(w, protocol.TradeActOpenPartnerBase+uint8(idx))
			for _, it := range bought {
				traderCmd(w, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, p, it.ItemID)))
			}
			traderCmd(w, protocol.TradeActLock)
			traderCmd(w, protocol.TradeActConfirm)
			if p.profile.Gold > start {
				t.Fatalf("trader %s: gold -> %v -> gold round trip minted gold: %d -> %d", tr.Name, bought, start, p.profile.Gold)
			}
		}
	}
}

// TestCrossRealmTraderPaysAtMostBuyBack checks that items traded to a trader are valued at the merchant buy-back price, so stock bought from the AH vendor listings cannot be resold at a profit.
func TestCrossRealmTraderPaysAtMostBuyBack(t *testing.T) {
	for idx := range CrossRealmTraders {
		w := newSharedWorld(t, 950+uint64(idx), progression.NewMemoryStore(), NewLiveOpsHub())
		if err := w.AddPlayer(1, "商旅", 0); err != nil {
			t.Fatalf("AddPlayer: %v", err)
		}
		p := w.players[1]
		w.GrantForTest(1, 0, map[string]int{"health-potion": 5})
		traderCmd(w, protocol.TradeActOpenPartnerBase+uint8(idx))
		traderCmd(w, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, p, "health-potion")))
		if p.trade == nil {
			t.Fatal("trade session closed")
		}
		value := int(p.trade.partnerGold)
		for _, it := range p.trade.partnerItems {
			value += p.profile.ItemMarketValue(it.ItemID, int(it.Count)) / 2
		}
		limit := 0
		for _, it := range p.trade.myItems {
			limit += progression.ItemSellPrice(w.bundle, it.ItemID) * int(it.Count)
		}
		if limit == 0 || value > limit {
			t.Fatalf("trader %s values the offered potions at %d, above the %d buy-back", CrossRealmTraders[idx].Name, value, limit)
		}
	}
}
