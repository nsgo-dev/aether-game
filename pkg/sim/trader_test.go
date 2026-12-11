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

// ---- secure two-player trade ----

// tradeGoods are six distinct tradable stacks each side of a full trade window offers.
var tradeGoods = []string{"health-potion", "mana-potion", "elixir-fury", "elixir-aegis", "scroll-haste", "potion-purify"}

// heldItems counts itemID everywhere a character holds it: bag, warehouse and unclaimed mail attachments (visible and queued).
func heldItems(p *playerState, itemID string) int {
	n := p.profile.Bag.Count(itemID)
	if p.profile.Bank != nil {
		n += p.profile.Bank.Count(itemID)
	}
	for _, m := range append(append([]progression.MailRecord(nil), p.profile.Economy.Mails...), p.profile.Economy.MailOverflow...) {
		if !m.Claimed && m.ItemID == itemID {
			n += int(m.ItemCount)
		}
	}
	return n
}

// openTradePair seats two traders side by side in the hub and opens a live trade between them (request, then accept).
func openTradePair(t *testing.T, roomID uint64) (*World, *playerState, *playerState) {
	t.Helper()
	w := newSharedWorld(t, roomID, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "甲商", 0); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(2, "乙商", 1); err != nil {
		t.Fatal(err)
	}
	a, b := w.players[1], w.players[2]
	// Inside the Sanctuary Town safe zone, away from every monster camp.
	w.TeleportPlayerForTest(1, 2, 2)
	w.TeleportPlayerForTest(2, 4, 2)
	a.profile.Gold, b.profile.Gold = 5000, 3000
	for _, id := range tradeGoods {
		_, _, _ = a.profile.AddItemWithBind(id, 5, false)
		_, _, _ = b.profile.AddItemWithBind(id, 3, false)
	}
	peer := protocol.TradeActOpenPartnerBase + uint8(len(CrossRealmTraders))
	w.handleTradeAction(a, peer)
	w.handleTradeAction(b, peer)
	if a.trade == nil || !a.trade.active || b.trade == nil || !b.trade.active {
		t.Fatalf("trade did not open: a=%+v b=%+v", a.trade, b.trade)
	}
	return w, a, b
}

func offerAll(t *testing.T, w *World, p *playerState) {
	t.Helper()
	for _, id := range tradeGoods {
		w.handleTradeAction(p, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, p, id)))
	}
	if len(p.trade.myItems) != protocol.MaxTradeItems {
		t.Fatalf("%s offers %d items, want %d", p.name, len(p.trade.myItems), protocol.MaxTradeItems)
	}
}

// TestPeerTradeSwapsSixItemsAndGoldConservingEverything fills both trade windows (6 items + gold each), checks the 7th item is refused, and verifies that the swap moves every item and every gold piece exactly once.
func TestPeerTradeSwapsSixItemsAndGoldConservingEverything(t *testing.T) {
	w, a, b := openTradePair(t, 1201)
	_, _, _ = a.profile.AddItemWithBind("feast-starlight", 2, false)
	offerAll(t, w, a)
	offerAll(t, w, b)
	w.handleTradeAction(a, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, a, "feast-starlight")))
	if len(a.trade.myItems) != protocol.MaxTradeItems {
		t.Fatalf("a 7th item must be refused, offer has %d", len(a.trade.myItems))
	}
	w.handleTradeAction(a, protocol.TradeActAddGold200)
	w.handleTradeAction(b, protocol.TradeActAddGold50)
	if b.trade.partnerGold != 200 || len(b.trade.partnerItems) != protocol.MaxTradeItems {
		t.Fatalf("partner view must mirror a's offer, got gold=%d items=%d", b.trade.partnerGold, len(b.trade.partnerItems))
	}

	goldBefore := a.profile.Gold + b.profile.Gold
	before := map[string][2]int{}
	offered := map[string][2]int{}
	for _, id := range tradeGoods {
		before[id] = [2]int{heldItems(a, id), heldItems(b, id)}
	}
	for _, it := range a.trade.myItems {
		o := offered[it.ItemID]
		o[0] += int(it.Count)
		offered[it.ItemID] = o
	}
	for _, it := range b.trade.myItems {
		o := offered[it.ItemID]
		o[1] += int(it.Count)
		offered[it.ItemID] = o
	}
	w.handleTradeAction(a, protocol.TradeActLock)
	w.handleTradeAction(b, protocol.TradeActLock)
	w.handleTradeAction(a, protocol.TradeActConfirm)
	if a.trade != nil || b.trade != nil {
		t.Fatalf("trade must close after the swap: a=%+v b=%+v", a.trade, b.trade)
	}
	if a.profile.Gold != 5000-200+50 || b.profile.Gold != 3000-50+200 || a.profile.Gold+b.profile.Gold != goldBefore {
		t.Fatalf("gold not conserved: a=%d b=%d", a.profile.Gold, b.profile.Gold)
	}
	for _, id := range tradeGoods {
		ba, bb := before[id][0], before[id][1]
		oa, ob := offered[id][0], offered[id][1]
		if got := heldItems(a, id) + heldItems(b, id); got != ba+bb {
			t.Fatalf("%s not conserved: %d+%d -> %d", id, ba, bb, got)
		}
		if heldItems(b, id) != bb-ob+oa || heldItems(a, id) != ba-oa+ob {
			t.Fatalf("%s swap wrong: a %d->%d, b %d->%d", id, ba, heldItems(a, id), bb, heldItems(b, id))
		}
	}
}

// TestPeerTradeOfferChangeClearsBothConfirmations checks that adding or removing an item or changing the gold on either side unlocks both sides, so a confirm needs a fresh lock from both.
func TestPeerTradeOfferChangeClearsBothConfirmations(t *testing.T) {
	changes := map[string]func(w *World, a, b *playerState){
		"add item": func(w *World, a, b *playerState) {
			w.handleTradeAction(b, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, b, "mana-potion")))
		},
		"remove item": func(w *World, a, b *playerState) { w.handleTradeAction(a, protocol.TradeActRemoveOfferBase) },
		"add gold":    func(w *World, a, b *playerState) { w.handleTradeAction(a, protocol.TradeActAddGold50) },
		"clear gold":  func(w *World, a, b *playerState) { w.handleTradeAction(b, protocol.TradeActClearGold) },
	}
	for name, change := range changes {
		w, a, b := openTradePair(t, 1202)
		w.handleTradeAction(a, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, a, "health-potion")))
		w.handleTradeAction(b, protocol.TradeActAddGold200)
		w.handleTradeAction(a, protocol.TradeActLock)
		w.handleTradeAction(b, protocol.TradeActLock)
		if !a.trade.myLocked || !a.trade.partnerLocked || !b.trade.myLocked || !b.trade.partnerLocked {
			t.Fatalf("%s: both sides must be locked before the change", name)
		}
		change(w, a, b)
		if a.trade.myLocked || a.trade.partnerLocked || b.trade.myLocked || b.trade.partnerLocked {
			t.Fatalf("%s must clear both confirmations: a=%+v b=%+v", name, a.trade, b.trade)
		}
		goldA, goldB := a.profile.Gold, b.profile.Gold
		w.handleTradeAction(a, protocol.TradeActConfirm)
		if a.trade == nil || a.profile.Gold != goldA || b.profile.Gold != goldB {
			t.Fatalf("%s: a confirm without fresh locks must not trade", name)
		}
	}
}

// TestPeerTradeCancelPaths covers every automatic cancel: the partner moving beyond 10 m, entering combat, dying or disconnecting. Each cancel closes both windows and moves nothing.
func TestPeerTradeCancelPaths(t *testing.T) {
	paths := map[string]func(w *World, a, b *playerState){
		"distance":   func(w *World, a, b *playerState) { w.TeleportPlayerForTest(2, 2, 2+tradeMaxDistance+1) },
		"combat":     func(w *World, a, b *playerState) { b.combatTicks = 90 },
		"death":      func(w *World, a, b *playerState) { _ = b.sheet.SetBase("health", 0) },
		"disconnect": func(w *World, a, b *playerState) { w.RemovePlayer(2) },
	}
	for name, cut := range paths {
		w, a, b := openTradePair(t, 1203)
		w.handleTradeAction(a, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, a, "health-potion")))
		w.handleTradeAction(a, protocol.TradeActAddGold200)
		w.handleTradeAction(b, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, b, "elixir-fury")))
		w.handleTradeAction(a, protocol.TradeActLock)
		w.handleTradeAction(b, protocol.TradeActLock)
		goldA, goldB := a.profile.Gold, b.profile.Gold
		potA, furyB := heldItems(a, "health-potion"), heldItems(b, "elixir-fury")
		cut(w, a, b)
		w.Step()
		if a.trade != nil {
			t.Fatalf("%s: a's trade must be cancelled, got %+v", name, a.trade)
		}
		if name != "disconnect" && b.trade != nil {
			t.Fatalf("%s: b's trade must be cancelled, got %+v", name, b.trade)
		}
		w.handleTradeAction(a, protocol.TradeActConfirm)
		if a.profile.Gold != goldA || b.profile.Gold != goldB || heldItems(a, "health-potion") != potA || heldItems(b, "elixir-fury") != furyB {
			t.Fatalf("%s: a cancelled trade moved value: gold %d/%d items %d/%d", name, a.profile.Gold, b.profile.Gold, heldItems(a, "health-potion"), heldItems(b, "elixir-fury"))
		}
	}
	// A trade cannot even be requested across the distance limit or mid-combat.
	w, a, b := openTradePair(t, 1204)
	w.handleTradeAction(a, protocol.TradeActCancel)
	w.TeleportPlayerForTest(2, 2, 14)
	if notice, ok := w.openPeerTrade(a, b); ok || a.trade != nil {
		t.Fatalf("a trade request beyond %v m must be refused, got %q", tradeMaxDistance, notice)
	}
	w.TeleportPlayerForTest(2, 3, 2)
	a.combatTicks = 30
	if notice, ok := w.openPeerTrade(a, b); ok || a.trade != nil {
		t.Fatalf("a trade request in combat must be refused, got %q", notice)
	}
}

// TestPeerTradeRefusesSoulboundAndBlockedPlayers checks that soulbound items never enter a trade window and that a block in either direction refuses opening a trade.
func TestPeerTradeRefusesSoulboundAndBlockedPlayers(t *testing.T) {
	w, a, _ := openTradePair(t, 1205)
	_, _, _ = a.profile.AddItemWithBind("feast-starlight", 1, true)
	slot := -1
	for i := range progression.BagSize {
		if st := a.profile.Bag.Slot(i); !st.Empty() && st.Item == "feast-starlight" && a.profile.BagBound[i] {
			slot = i
		}
	}
	if slot < 0 {
		t.Fatal("no soulbound stack to offer")
	}
	w.handleTradeAction(a, protocol.TradeActAddBagSlotBase+uint8(slot))
	if len(a.trade.myItems) != 0 {
		t.Fatalf("a soulbound item must be refused, offer=%+v", a.trade.myItems)
	}

	for _, blocker := range []int{0, 1} {
		w := newSharedWorld(t, 1206, progression.NewMemoryStore(), NewLiveOpsHub())
		_ = w.AddPlayer(1, "甲商", 0)
		_ = w.AddPlayer(2, "乙商", 1)
		a, b := w.players[1], w.players[2]
		names := [2]string{a.name, b.name}
		if _, err := w.social().Block(names[blocker], names[1-blocker]); err != nil {
			t.Fatalf("Block: %v", err)
		}
		w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActOpenPartnerBase + uint8(len(CrossRealmTraders))})
		if a.trade != nil || b.trade != nil {
			t.Fatalf("blocked players (blocker %s) must not open a trade", names[blocker])
		}
		if _, ok := w.openPeerTrade(b, a); ok || b.trade != nil {
			t.Fatalf("the trade layer itself must refuse blocked players (blocker %s)", names[blocker])
		}
	}
}

// TestPeerTradeRefusedWhenItemsCannotBeDelivered checks that a swap whose incoming items fit neither the receiver's bag nor its full mail queue is refused before anything moves.
func TestPeerTradeRefusedWhenItemsCannotBeDelivered(t *testing.T) {
	w, a, b := openTradePair(t, 1207)
	// gem-topaz is an item b then holds no stack of, so it needs a free bag slot.
	const gift = "gem-topaz"
	for i := range progression.BagSize {
		if st := b.profile.Bag.Slot(i); !st.Empty() && st.Item == gift {
			_, _ = b.profile.Bag.RemoveAt(i, st.Count)
		}
	}
	// b's bag: every slot taken by single unstackable gear, and the mail queue full.
	for i := range progression.BagSize {
		if b.profile.Bag.Slot(i).Empty() {
			_, _, _ = b.profile.AddItemWithBind("starter-blade", 1, false)
		}
	}
	for {
		if err := b.profile.PushMail(progression.MailRecord{Subject: "filler", ItemID: "aether-shard", ItemCount: 1}); err != nil {
			break
		}
	}
	if b.profile.CanQueueMail(1) {
		t.Fatal("b's mail queue must be full")
	}
	_, _, _ = a.profile.AddItemWithBind(gift, 1, false)
	w.handleTradeAction(a, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, a, gift)))
	w.handleTradeAction(a, protocol.TradeActAddBagSlotBase+uint8(bagSlotOf(t, a, "health-potion")))
	w.handleTradeAction(b, protocol.TradeActAddGold50)
	w.handleTradeAction(a, protocol.TradeActLock)
	w.handleTradeAction(b, protocol.TradeActLock)
	goldA, goldB := a.profile.Gold, b.profile.Gold
	giftA, giftB := heldItems(a, gift), heldItems(b, gift)
	if err := w.executeAtomicTrade(a); err == nil {
		t.Fatal("a swap b cannot receive must be refused")
	}
	if a.profile.Gold != goldA || b.profile.Gold != goldB || heldItems(a, gift) != giftA || heldItems(b, gift) != giftB {
		t.Fatal("a refused swap must move nothing")
	}
}
