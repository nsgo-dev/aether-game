package sim_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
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
	// The Auction House page only holds the clearly labeled NPC vendor stock while no real player has listed anything, and the inbox only the real system letter (the fake NPC player letters are gone).
	if initUp.Economy == nil || len(initUp.Economy.Auctions) == 0 || len(initUp.Economy.Mails) != 1 {
		t.Fatalf("expected vendor stock and 1 starter mail, got %+v", initUp.Economy)
	}
	for _, a := range initUp.Economy.Auctions {
		if !strings.HasPrefix(a.Realm, "NPC 补给") || a.IsMine {
			t.Fatalf("vendor listing must be labeled NPC stock, got %+v", a)
		}
	}

	// 1. ClaimAllMails -> claims the system letter (+300 Crystals).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimAllMail})
	up := w.DrainProfileUpdates()[peer]
	if up.Gold != initUp.Gold || up.Economy.Crystals != initUp.Economy.Crystals+300 {
		t.Fatalf("expected +300C from ClaimAllMails, got gold=%d crystals=%d", up.Gold, up.Economy.Crystals)
	}

	// 3. Currency Exchange offer 0 (50 Valor -> +120 Gold).
	goldBeforeEx := up.Gold
	valorBeforeEx := up.Economy.Valor
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActExchangeBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Gold != goldBeforeEx+120 || up.Economy.Valor != valorBeforeEx-50 {
		t.Fatalf("expected Valor->Gold exchange, got gold=%d valor=%d", up.Gold, up.Economy.Valor)
	}
	// The shared Auction House is covered by social_test.go.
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
	// Give p1 ample Gold for both trades and mail.
	w.GrantForTest(p1, 240, nil)
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimAllMail})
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
	if !ok || !strings.Contains(protocol.RenderNotice(reply.Text), "岚羽") || !strings.Contains(protocol.RenderNotice(reply.Text), "交易请求") || strings.Contains(protocol.RenderNotice(reply.Text), "发起面对面交易") {
		t.Fatalf("expected /trade request confirmation, got ok=%v msg=%+v", ok, reply)
	}
	// Opening a trade with a player is a request: nothing starts until the other player accepts with /trade in turn.
	ups := w.DrainProfileUpdates()
	if ups[p1].Economy.Trade != nil || ups[p2].Economy.Trade != nil {
		t.Fatalf("a trade request must not open a session before the partner accepts")
	}
	if acc, ok := w.HandleChat(p2, protocol.ChatMessage{Text: "/trade 星澜"}); !ok || !strings.Contains(protocol.RenderNotice(acc.Text), "交易开始") {
		t.Fatalf("expected /trade accept to start the trade, got ok=%v msg=%+v", ok, acc)
	}
	ups = w.DrainProfileUpdates()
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
	if !ok || !strings.Contains(protocol.RenderNotice(mailReply.Text), "岚羽") {
		t.Fatalf("expected /mail confirmation, got ok=%v msg=%+v", ok, mailReply)
	}
	ups = w.DrainProfileUpdates()
	if ups[p2].Economy.Mails[0].Gold != 25 || !strings.Contains(ups[p2].Economy.Mails[0].Sender, "星澜") {
		t.Fatalf("expected peer2 to receive 25G mail from 星澜, got %+v", ups[p2].Economy.Mails[0])
	}

	// 4. COD mail to a non-existent character must be refused (no fake NPC gold minting!). The store lookup runs off the tick, so the refusal arrives as a refund letter carrying only the postage and the item.
	if _, ok := w.HandleChat(p1, protocol.ChatMessage{Text: "/mail OfflineFakeNPC 0 0 99999"}); !ok {
		t.Fatal("expected /mail to be handled")
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	w.Step()
	upCheck := w.DrainProfileUpdates()[p1]
	if upCheck.Economy == nil || len(upCheck.Economy.Mails) == 0 {
		t.Fatal("expected the refused COD letter to come back")
	}
	if back := upCheck.Economy.Mails[0]; back.Subject != "邮件投递失败退回" || back.Gold != progression.MailPostageGold || back.CODGold != 0 || back.ItemID == "" {
		t.Fatalf("offline COD mail must be refunded without any NPC payout, got %+v", back)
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
