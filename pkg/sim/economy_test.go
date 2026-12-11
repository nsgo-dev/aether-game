package sim_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestEconomyAuctionMailAndCurrencyExchangeSim(t *testing.T) {
	w, err := sim.NewWorld(301, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	initUp := w.DrainProfileUpdates()[peer]
	if initUp.Economy == nil || len(initUp.Economy.Auctions) != 8 || len(initUp.Economy.Mails) != 5 {
		t.Fatalf("expected 8 auctions and 5 starter mails, got %+v", initUp.Economy)
	}

	// 1. ClaimAllMails -> claims Mail 0 (+300 Crystals) and Mail 1 (+240 Gold), skips COD Mail 4!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimAllMail})
	up := w.DrainProfileUpdates()[peer]
	if up.Gold != initUp.Gold+240 || up.Economy.Crystals != initUp.Economy.Crystals+300 {
		t.Fatalf("expected +240G +300C from ClaimAllMails, got gold=%d crystals=%d", up.Gold, up.Economy.Crystals)
	}

	// 2. Claim COD Mail (index 4: pay 50G -> receive aether-shard x4).
	goldBeforeCOD := up.Gold
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase + 4})
	up = w.DrainProfileUpdates()[peer]
	if up.Gold != goldBeforeCOD-50 {
		t.Fatalf("expected COD claim to deduct 50G: before=%d after=%d", goldBeforeCOD, up.Gold)
	}

	// 3. Currency Exchange offer 0 (50 Valor -> +120 Gold).
	goldBeforeEx := up.Gold
	valorBeforeEx := up.Economy.Valor
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActExchangeBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Gold != goldBeforeEx+120 || up.Economy.Valor != valorBeforeEx-50 {
		t.Fatalf("expected Valor->Gold exchange, got gold=%d valor=%d", up.Gold, up.Economy.Valor)
	}

	// 4. Buyout Auction listing 5 (health-potion x5, priced above the vendor buy-back value) -> delivers real item to Mail[0].
	goldBeforeAH := up.Gold
	potionBuyout := int(up.Economy.Auctions[5].Buyout)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBuyoutBase + 5})
	up = w.DrainProfileUpdates()[peer]
	if up.Gold != goldBeforeAH-potionBuyout || len(up.Economy.Mails) == 0 || up.Economy.Mails[0].ItemID != "health-potion" {
		t.Fatalf("expected buyout health-potion delivered to Mail[0], got gold=%d mail0=%+v", up.Gold, up.Economy.Mails[0])
	}

	// 5. Post unbound bag slot 0 to Auction House -> Settle sale -> net Gold delivered to Mail[0]!
	postSlot := up.Bag[0].Slot
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPostBagBase + postSlot})
	up = w.DrainProfileUpdates()[peer]
	if len(up.Economy.Auctions) == 0 || !up.Economy.Auctions[0].IsMine {
		t.Fatalf("expected player-owned listing at Auctions[0], got %+v", up.Economy.Auctions[0])
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSettleAHBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Economy.Mails[0].Gold == 0 {
		t.Fatalf("expected AH sale gold payout in Mail[0], got %+v", up.Economy.Mails[0])
	}
}

func TestDirectTradeCrossRealmAndTwoHumanPeersSim(t *testing.T) {
	w, err := sim.NewWorld(302, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	p1 := netplay.PeerID(1)
	p2 := netplay.PeerID(2)
	if err := w.AddPlayer(p1, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer p1: %v", err)
	}
	if err := w.AddPlayer(p2, "岚羽", 2); err != nil {
		t.Fatalf("AddPlayer p2: %v", err)
	}
	// Claim starter AH payout mail (+240G) so p1 has ample Gold for both trades and mail.
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase + 1})
	up1 := w.DrainProfileUpdates()[p1]

	// 1. Cross-Realm Sanctuary Trader trade (index 0 = 铁砧-风鸣群岛): offer 50G -> Lock -> Confirm -> gains aether-shard!
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActOpenPartnerBase + 0})
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddGold50})
	up1 = w.DrainProfileUpdates()[p1]
	if up1.Economy.Trade == nil || up1.Economy.Trade.MyGold != 50 || len(up1.Economy.Trade.PartnerItems) == 0 {
		t.Fatalf("expected active Cross-Realm trade with counter-offer, got %+v", up1.Economy.Trade)
	}
	goldBefore := up1.Gold
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActLock})
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActConfirm})
	up1 = w.DrainProfileUpdates()[p1]
	if up1.Economy.Trade != nil || up1.Gold != goldBefore-50 {
		t.Fatalf("expected Cross-Realm trade completed & 50G deducted, got trade=%+v gold=%d", up1.Economy.Trade, up1.Gold)
	}

	// 2. Live 2-Human Peer-to-Peer Trade via /trade 岚羽!
	reply, ok := w.HandleChat(p1, protocol.ChatMessage{Text: "/trade 岚羽"})
	if !ok || !strings.Contains(reply.Text, "岚羽") {
		t.Fatalf("expected /trade confirmation, got ok=%v msg=%+v", ok, reply)
	}
	ups := w.DrainProfileUpdates()
	if ups[p1].Economy.Trade == nil || ups[p2].Economy.Trade == nil {
		t.Fatalf("expected both peers to see active trade session")
	}
	p1GoldPre, p2GoldPre := ups[p1].Gold, ups[p2].Gold
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddGold50})
	w.ApplyCommand(p2, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddBagSlotBase + ups[p2].Bag[0].Slot})
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActLock})
	w.ApplyCommand(p2, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActLock})
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActConfirm})
	ups = w.DrainProfileUpdates()
	if ups[p1].Gold != p1GoldPre-50 || ups[p2].Gold != p2GoldPre+50 {
		t.Fatalf("expected atomic 50G peer transfer: p1 %d->%d, p2 %d->%d", p1GoldPre, ups[p1].Gold, p2GoldPre, ups[p2].Gold)
	}

	// 3. Live Peer-to-Peer Mail via /mail 岚羽 25!
	mailReply, ok := w.HandleChat(p1, protocol.ChatMessage{Text: "/mail 岚羽 25"})
	if !ok || !strings.Contains(mailReply.Text, "岚羽") {
		t.Fatalf("expected /mail confirmation, got ok=%v msg=%+v", ok, mailReply)
	}
	ups = w.DrainProfileUpdates()
	if ups[p2].Economy.Mails[0].Gold != 25 || !strings.Contains(ups[p2].Economy.Mails[0].Sender, "星澜") {
		t.Fatalf("expected peer2 to receive 25G mail from 星澜, got %+v", ups[p2].Economy.Mails[0])
	}

	// 4. COD mail to offline/non-existent NPC must be rejected (no fake NPC gold minting!).
	mailsBefore := len(ups[p1].Economy.Mails)
	codReply, ok := w.HandleChat(p1, protocol.ChatMessage{Text: "/mail OfflineFakeNPC 0 0 99999"})
	if !ok || !strings.Contains(codReply.Text, "失败") {
		t.Fatalf("expected offline COD mail rejected, got ok=%v msg=%+v", ok, codReply)
	}
	if upCheck := w.DrainProfileUpdates()[p1]; upCheck.Economy != nil && len(upCheck.Economy.Mails) > mailsBefore {
		t.Fatal("offline COD mail must not create fake NPC payout mail")
	}

	// 5. Loot drop ownership check + no double-gold when bag/bank are full.
	w.SpawnLootDrop(0, 0, "starter-blade", 1, 77, p1)
	p2GoldPreLoot := ups[p2].Gold
	w.ApplyCommand(p2, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if up2 := w.DrainProfileUpdates()[p2]; up2.Gold != p2GoldPreLoot {
		t.Fatalf("peer2 must not steal peer1 owned loot drop: gold %d -> %d", p2GoldPreLoot, up2.Gold)
	}
	_ = progression.MailPostageGold
}
