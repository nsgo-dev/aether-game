package sim

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func newSharedWorld(t *testing.T, roomID uint64, store progression.Store, hub *LiveOpsHub) *World {
	t.Helper()
	w, err := NewWorld(roomID, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStore(store)
	w.SetLiveOpsHub(hub)
	w.SetStartInHub(true)
	return w
}

func bagSlotOf(t *testing.T, p *playerState, itemID string) int {
	t.Helper()
	for i := range progression.BagSize {
		if st := p.profile.Bag.Slot(i); !st.Empty() && st.Item == itemID && !p.profile.BagBound[i] {
			return i
		}
	}
	t.Fatalf("%s has no unbound %s in bag", p.name, itemID)
	return -1
}

func TestMailDeliversToOfflineRecipientAndRefundsUnknown(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 701, store, hub)

	// Create the recipient's save, then log them out.
	if err := w.AddPlayer(2, "岚羽", 1); err != nil {
		t.Fatalf("AddPlayer recipient: %v", err)
	}
	w.RemovePlayer(2)

	if err := w.AddPlayer(1, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer sender: %v", err)
	}
	sender := w.players[1]
	sender.profile.Gold = 500

	if _, ok := w.HandleChat(1, protocol.ChatMessage{Text: "/mail 岚羽 25"}); !ok {
		t.Fatal("expected /mail to be handled")
	}
	if sender.profile.Gold != 500-25-progression.MailPostageGold {
		t.Fatalf("sender gold = %d", sender.profile.Gold)
	}
	drainMail(t, w)
	snap, ok, err := store.Load("岚羽")
	if err != nil || !ok {
		t.Fatalf("load recipient: ok=%v err=%v", ok, err)
	}
	if len(snap.Economy.Mails) == 0 || snap.Economy.Mails[0].Gold != 25 || snap.Economy.Mails[0].SenderName != "星澜" {
		t.Fatalf("offline recipient did not receive the letter: %+v", snap.Economy.Mails)
	}

	// An unknown recipient is only known once the background delivery read the store: the postage, gold and item come back by letter.
	goldBefore := sender.profile.Gold
	potionSlot := bagSlotOf(t, sender, "health-potion")
	potions := sender.profile.Bag.Count("health-potion")
	w.HandleChat(1, protocol.ChatMessage{Text: fmt.Sprintf("/mail NoSuchHero 40 %d", potionSlot)})
	drainMail(t, w)
	w.Step()
	refund, ok := sender.profile.MailAt(0)
	if !ok || refund.Gold != 40+progression.MailPostageGold || refund.ItemID != "health-potion" {
		t.Fatalf("mail to unknown recipient must be refunded by letter, got %+v", refund)
	}
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase, Ref: refund.ID})
	if sender.profile.Gold != goldBefore || sender.profile.Bag.Count("health-potion") != potions {
		t.Fatalf("mail to unknown recipient must refund: gold %d->%d potions %d->%d", goldBefore, sender.profile.Gold, potions, sender.profile.Bag.Count("health-potion"))
	}
}

// drainMail waits for the offline mail deliveries started so far and writes every queued snapshot.
func drainMail(t *testing.T, w *World) {
	t.Helper()
	w.courier().waitJobs()
	if w.saves != nil {
		if err := w.saves.Flush(); err != nil {
			t.Fatalf("flush saves: %v", err)
		}
	}
}

func TestCODAcrossRoomsPaysSellerAndRefusalReturnsItem(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	// Rooms on one database share one save queue (as server.New and cmd/server arrange), so the seller's queued logout save is written before room 2's offline COD delivery loads it.
	shared := progression.NewSaveQueue(store)
	w1 := newSharedWorld(t, 711, shared, hub)
	w2 := newSharedWorld(t, 712, shared, hub)
	if err := w1.AddPlayer(1, "Seller", 0); err != nil {
		t.Fatalf("AddPlayer seller: %v", err)
	}
	if err := w2.AddPlayer(2, "Buyer", 1); err != nil {
		t.Fatalf("AddPlayer buyer: %v", err)
	}
	seller, buyer := w1.players[1], w2.players[2]
	seller.profile.Gold = 100
	buyer.profile.Gold = 300

	// Seller (room 1) sends a COD letter to Buyer (room 2): queued, handed over on room 2's next Step.
	w1.HandleChat(1, protocol.ChatMessage{Text: fmt.Sprintf("/mail Buyer 0 %d 120", bagSlotOf(t, seller, "health-potion"))})
	if seller.profile.Bag.Count("health-potion") != 0 {
		t.Fatal("COD item must leave the seller's bag")
	}
	w2.Step()
	m, ok := buyer.profile.MailAt(0)
	if !ok || m.CODGold != 120 || m.SenderName != "Seller" {
		t.Fatalf("buyer did not receive the COD letter: %+v", m)
	}
	potions := buyer.profile.Bag.Count("health-potion")
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPayCODMailBase})
	if buyer.profile.Gold != 180 || buyer.profile.Bag.Count("health-potion") != potions+2 {
		t.Fatalf("COD claim: gold=%d potions=%d", buyer.profile.Gold, buyer.profile.Bag.Count("health-potion"))
	}
	w1.Step()
	pay, ok := seller.profile.MailAt(0)
	if !ok || pay.Gold != 120 {
		t.Fatalf("seller was not paid the COD proceeds: %+v", pay)
	}
	sellerGold := seller.profile.Gold
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase})
	if seller.profile.Gold != sellerGold+120 {
		t.Fatalf("seller gold after claiming proceeds = %d", seller.profile.Gold)
	}

	// A refused (deleted) COD letter returns the item to the seller.
	w1.HandleChat(1, protocol.ChatMessage{Text: fmt.Sprintf("/mail Buyer 0 %d 60", bagSlotOf(t, seller, "mana-potion"))})
	w2.Step()
	if m, _ := buyer.profile.MailAt(0); m.ItemID != "mana-potion" || m.CODGold != 60 {
		t.Fatalf("buyer did not receive the second COD letter: %+v", m)
	}
	buyerGold := buyer.profile.Gold
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActDeleteMailBase})
	if buyer.profile.Gold != buyerGold {
		t.Fatal("refusing COD must not charge the buyer")
	}
	w1.Step()
	ret, ok := seller.profile.MailAt(0)
	if !ok || ret.ItemID != "mana-potion" || ret.ItemCount != 2 || ret.CODGold != 0 {
		t.Fatalf("refused COD item was not returned to the seller: %+v", ret)
	}

	// After the seller logs out, COD proceeds are written into the offline save.
	w1.HandleChat(1, protocol.ChatMessage{Text: fmt.Sprintf("/mail Buyer 0 %d 30", bagSlotOf(t, seller, "elixir-fury"))})
	w1.RemovePlayer(1)
	w2.Step()
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPayCODMailBase})
	drainMail(t, w2)
	snap, ok, err := store.Load("Seller")
	if err != nil || !ok || len(snap.Economy.Mails) == 0 || snap.Economy.Mails[0].Gold != 30 {
		t.Fatalf("offline seller was not paid: ok=%v err=%v mails=%+v", ok, err, snap.Economy.Mails)
	}
}

func TestBattlegroundDailyCapGrantsNoReputation(t *testing.T) {
	w, err := NewWorld(721, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	if err := w.AddPlayer(1, "BGFarmer", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.AddPlayer(2, "BGFoe", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p, foe := w.players[1], w.players[2]
	// Battleground results come from fights the simulation played out; win the daily rewarded number of them.
	winBG := func() {
		f := w.startPvPFight(progression.PvPBattleground, 0, [2][]*playerState{{p}, {foe}})
		w.finishPvPFight(f, 0)
	}
	for range progression.MaxDailyBGRewards {
		winBG()
	}
	rep0, rep2, honor := p.profile.Realm.FactionRep[0], p.profile.Realm.FactionRep[2], p.profile.Economy.Honor
	winBG()
	if p.profile.Realm.FactionRep[0] != rep0 || p.profile.Realm.FactionRep[2] != rep2 || p.profile.Economy.Honor != honor {
		t.Fatalf("capped battleground still granted rewards: rep0 %d->%d rep2 %d->%d honor %d->%d", rep0, p.profile.Realm.FactionRep[0], rep2, p.profile.Realm.FactionRep[2], honor, p.profile.Economy.Honor)
	}
}

func TestLootPartialPickupLeavesRemainderOnGround(t *testing.T) {
	w, err := NewWorld(731, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	if err := w.AddPlayer(1, "Looter", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	prof := p.profile
	prof.Bag.Clear()
	prof.BagBound = [progression.BagSize]bool{}
	_, _ = prof.Bag.Add("aether-shard", 995)
	for range progression.BagSize - 1 {
		_, _ = prof.Bag.Add("skyward-blade", 1)
	}
	prof.Bank.Clear()
	for range progression.BankSize {
		_, _ = prof.Bank.Add("skyward-blade", 1)
	}
	gold := prof.Gold

	w.SpawnLootDrop(p.x, p.z, "aether-shard", 10, 30, 1)
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if prof.Bag.Count("aether-shard") != 999 || prof.Gold != gold+30 {
		t.Fatalf("expected 4 shards and 30 gold picked up: shards=%d gold=%d", prof.Bag.Count("aether-shard"), prof.Gold)
	}
	snap := w.Snapshot()
	if len(snap.Drops) != 1 || snap.Drops[0].Count != 6 || snap.Drops[0].Gold != 0 {
		t.Fatalf("expected the 6 unpicked shards (no gold) left on the ground, got %+v", snap.Drops)
	}
}

func TestLootOwnerLockAllowsPartyAndReleasesAfterTimeout(t *testing.T) {
	w, err := NewWorld(741, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	for i, name := range []string{"Killer", "Ally", "Stranger"} {
		if err := w.AddPlayer(netplay.PeerID(i+1), name, uint8(i)); err != nil {
			t.Fatalf("AddPlayer %s: %v", name, err)
		}
	}
	killer, ally, stranger := w.players[1], w.players[2], w.players[3]

	w.SpawnLootDrop(ally.x, ally.z, "gem-ruby", 1, 0, killer.peerID)
	w.ApplyCommand(ally.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if len(w.lootDrops) != 1 {
		t.Fatal("a non-party player must not loot the killer's drop during the owner lock")
	}
	// A real party lists each other as human members on both rosters.
	killer.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{{Name: "Ally", Human: true}}}
	ally.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{{Name: "Killer", Human: true}}}
	rubies := ally.profile.Bag.Count("gem-ruby") + ally.profile.Bank.Count("gem-ruby")
	w.ApplyCommand(ally.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if len(w.lootDrops) != 0 || ally.profile.Bag.Count("gem-ruby")+ally.profile.Bank.Count("gem-ruby") != rubies+1 {
		t.Fatal("the killer's party member must be able to loot the drop")
	}

	w.SpawnLootDrop(stranger.x, stranger.z, "gem-topaz", 1, 0, killer.peerID)
	w.ApplyCommand(stranger.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if len(w.lootDrops) != 1 {
		t.Fatal("a stranger must not loot during the owner lock")
	}
	w.tick += uint64(lootOwnerLockSec * DefaultTickRate)
	w.ApplyCommand(stranger.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if len(w.lootDrops) != 0 {
		t.Fatal("the drop must be released to everyone after the owner lock lapses")
	}
}

// /mail amounts are parsed as uint32 gold: a number past that range (or past int) is refused privately before any balance moves, instead of wrapping into a huge or negative int.
func TestMailChatRejectsOversizedGoldAndCOD(t *testing.T) {
	w := newSharedWorld(t, 721, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer sender: %v", err)
	}
	if err := w.AddPlayer(2, "岚羽", 1); err != nil {
		t.Fatalf("AddPlayer recipient: %v", err)
	}
	sender, recipient := w.players[1], w.players[2]
	sender.profile.Gold = 500
	potions := sender.profile.Bag.Count("health-potion")
	slot := bagSlotOf(t, sender, "health-potion")
	letters := len(recipient.profile.Economy.Mails)
	for _, line := range []string{
		"/mail 岚羽 9223372036854775807",
		"/mail 岚羽 4294967296",
		"/mail 岚羽 -5",
		fmt.Sprintf("/mail 岚羽 0 %d 9223372036854775807", slot),
		fmt.Sprintf("/mail 岚羽 0 %d 4294967296", slot),
		fmt.Sprintf("/mail 岚羽 0 %d -1", slot),
	} {
		stepSecond(w)
		out, ok := w.HandleChat(1, protocol.ChatMessage{Text: line})
		if !ok || !isPrivateTo(out, "星澜") || !strings.Contains(out.Text, "无效") {
			t.Fatalf("%q = %+v ok=%v, want a private invalid-amount reply", line, out, ok)
		}
		if sender.profile.Gold != 500 || sender.profile.Bag.Count("health-potion") != potions {
			t.Fatalf("%q moved the sender's balance: gold %d potions %d", line, sender.profile.Gold, sender.profile.Bag.Count("health-potion"))
		}
		if n := len(recipient.profile.Economy.Mails); n != letters {
			t.Fatalf("%q changed the recipient's mailbox from %d to %d letters", line, letters, n)
		}
	}
}
