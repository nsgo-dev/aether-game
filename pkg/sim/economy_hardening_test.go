package sim

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// sharedQueues maps each raw store a test hands to several worlds to the one write-behind queue they all use.
var sharedQueues sync.Map // progression.Store -> *progression.SaveQueue

// sharedSaveQueue wraps store in a single SaveQueue per store, as pkg/server does for every room. SetStore on a raw store gives each World its own queue, so a character leaving one World could still have its last save queued when another World's queue loaded it from the store underneath.
func sharedSaveQueue(t *testing.T, store progression.Store) progression.Store {
	t.Helper()
	if store == nil {
		return nil
	}
	if q, ok := store.(*progression.SaveQueue); ok {
		return q
	}
	if q, ok := sharedQueues.Load(store); ok {
		return q.(*progression.SaveQueue)
	}
	q := progression.NewSaveQueue(store)
	sharedQueues.Store(store, q)
	t.Cleanup(func() {
		sharedQueues.Delete(store)
		_ = q.Close()
	})
	return q
}

func newSharedWorld(t *testing.T, roomID uint64, store progression.Store, hub *LiveOpsHub) *World {
	t.Helper()
	w, err := NewWorld(roomID, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStore(sharedSaveQueue(t, store))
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
	if !ok || refund.Gold != 40+progression.MailPostageGold || mailItemCount(refund, "health-potion") == 0 {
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
	if m, _ := buyer.profile.MailAt(0); mailItemCount(m, "mana-potion") == 0 || m.CODGold != 60 {
		t.Fatalf("buyer did not receive the second COD letter: %+v", m)
	}
	buyerGold := buyer.profile.Gold
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActDeleteMailBase})
	if buyer.profile.Gold != buyerGold {
		t.Fatal("refusing COD must not charge the buyer")
	}
	w1.Step()
	ret, ok := seller.profile.MailAt(0)
	if !ok || mailItemCount(ret, "mana-potion") != 2 || ret.CODGold != 0 {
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
		_, _ = prof.Bag.Add("zenith-blade", 1)
	}
	prof.Bank.Clear()
	for range progression.BankSize {
		_, _ = prof.Bank.Add("zenith-blade", 1)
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
		if !ok || !isPrivateTo(out, "星澜") || !strings.Contains(rendered(out.Text), "无效") {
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

// ---- auction house search, concurrency and restart ----

// postAuctionsForSearch lists one unit of each of items, spread over several sellers (each holds at most maxAuctionsPerSeller listings), at buyout 100 + 7*i.
func postAuctionsForSearch(t *testing.T, s *SocialHub, items []string) {
	t.Helper()
	for i, id := range items {
		seller := fmt.Sprintf("卖家%d", i/maxAuctionsPerSeller)
		buyout := uint32(100 + 7*i)
		if _, err := s.PostAuction(seller, id, 1, buyout, progression.AuctionDeposit(buyout)); err != nil {
			t.Fatalf("PostAuction %s: %v", id, err)
		}
	}
}

// TestAuctionSearchFiltersSortsAndPages checks every search filter (name or localized-name ids, slot and category, rarity, item level range) against an independent scan of all listings, every sort order across all pages, and that pagination returns each match exactly once.
func TestAuctionSearchFiltersSortsAndPages(t *testing.T) {
	w := newSharedWorld(t, 1301, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "检索者", 0); err != nil {
		t.Fatal(err)
	}
	viewer := w.players[1].profile
	s := w.social()
	items := []string{
		"zenith-blade", "celestial-staff", "aether-relic-blade", "knight-cuirass", "starweave-robe", "glacier-blade",
		"astral-greatsword", "astral-plate", "windsong-signet", "dawn-emblem", "starter-blade", "starlight-helm",
		"health-potion", "mana-potion", "elixir-fury", "feast-starlight", "aether-shard", "gem-ruby", "gem-topaz",
		"health-potion", "health-potion", "mana-potion", "scroll-haste", "elixir-aegis",
	}
	postAuctionsForSearch(t, s, items)

	type row struct {
		id     uint32
		item   string
		buyout uint32
	}
	all := func() []row {
		var out []row
		for _, a := range s.auctions {
			out = append(out, row{a.ID, a.ItemID, a.Buyout})
		}
		for i, v := range viewer.VendorAuctionStock() {
			out = append(out, row{vendorAuctionIDBase + uint32(i), v.ItemID, v.Buyout})
		}
		return out
	}
	collect := func(q protocol.AuctionQuery) ([]AuctionEntry, int) {
		var got []AuctionEntry
		_, pages, total := s.AuctionSearch(viewer, q, 0, w.describeAuctionItem)
		seen := map[uint32]bool{}
		for page := range pages {
			rows, p2, t2 := s.AuctionSearch(viewer, q, page, w.describeAuctionItem)
			if p2 != pages || t2 != total || len(rows) > protocol.MaxAuctionListings {
				t.Fatalf("page %d: pages %d/%d total %d/%d rows %d", page, p2, pages, t2, total, len(rows))
			}
			for _, r := range rows {
				if seen[r.ID] {
					t.Fatalf("listing %d appears on two pages", r.ID)
				}
				seen[r.ID] = true
			}
			got = append(got, rows...)
		}
		if len(got) != total {
			t.Fatalf("pages returned %d rows, total says %d", len(got), total)
		}
		return got, total
	}
	cases := []struct {
		name string
		q    protocol.AuctionQuery
		want func(item string, info AuctionItemInfo) bool
	}{
		{"all", protocol.DefaultAuctionQuery(), func(string, AuctionItemInfo) bool { return true }},
		{"name", protocol.AuctionQuery{Name: "BLADE", Rarity: protocol.AuctionRarityAny}, func(id string, info AuctionItemInfo) bool {
			return strings.Contains(strings.ToLower(info.Name), "blade") || strings.Contains(id, "blade")
		}},
		{"localized ids", protocol.AuctionQuery{Name: "药水", IDs: []string{"health-potion", "mana-potion"}, Rarity: protocol.AuctionRarityAny}, func(id string, _ AuctionItemInfo) bool {
			return id == "health-potion" || id == "mana-potion"
		}},
		{"slot", protocol.AuctionQuery{Slot: "weapon", Rarity: protocol.AuctionRarityAny}, func(_ string, info AuctionItemInfo) bool { return info.Slot == "weapon" }},
		{"gear", protocol.AuctionQuery{Slot: protocol.AuctionSlotGear, Rarity: protocol.AuctionRarityAny}, func(_ string, info AuctionItemInfo) bool { return info.Slot != "" }},
		{"consumable", protocol.AuctionQuery{Slot: protocol.AuctionSlotConsumable, Rarity: protocol.AuctionRarityAny}, func(_ string, info AuctionItemInfo) bool {
			return info.Category == protocol.AuctionSlotConsumable
		}},
		{"rarity", protocol.AuctionQuery{Rarity: 3}, func(_ string, info AuctionItemInfo) bool { return info.Rarity == 3 }},
		{"level range", protocol.AuctionQuery{MinLevel: 30, MaxLevel: 60, Rarity: protocol.AuctionRarityAny}, func(_ string, info AuctionItemInfo) bool {
			return info.Level >= 30 && info.Level <= 60
		}},
		{"combined", protocol.AuctionQuery{Slot: protocol.AuctionSlotGear, MinLevel: 40, Rarity: protocol.AuctionRarityAny, Sort: protocol.AuctionSortLevelDesc}, func(_ string, info AuctionItemInfo) bool {
			return info.Slot != "" && info.Level >= 40
		}},
	}
	for _, c := range cases {
		want := 0
		for _, r := range all() {
			if c.want(r.item, w.describeAuctionItem(r.item)) {
				want++
			}
		}
		got, total := collect(c.q)
		if total != want {
			t.Fatalf("%s: %d matches, independent scan finds %d", c.name, total, want)
		}
		for _, r := range got {
			if !c.want(r.ItemID, w.describeAuctionItem(r.ItemID)) {
				t.Fatalf("%s: %s does not match the filter", c.name, r.ItemID)
			}
		}
		if c.name != "all" && want == 0 {
			t.Fatalf("%s: the fixture must contain at least one match", c.name)
		}
	}
	// The name text also finds a seller's listings.
	bySeller, total := collect(protocol.AuctionQuery{Name: "卖家1", Rarity: protocol.AuctionRarityAny})
	if total != maxAuctionsPerSeller {
		t.Fatalf("seller search found %d listings, want %d", total, maxAuctionsPerSeller)
	}
	for _, r := range bySeller {
		if r.Seller != "卖家1" {
			t.Fatalf("seller search returned %s's listing", r.Seller)
		}
	}
	if levels, _ := collect(cases[len(cases)-1].q); len(levels) > 1 {
		for i := 1; i < len(levels); i++ {
			if w.describeAuctionItem(levels[i-1].ItemID).Level < w.describeAuctionItem(levels[i].ItemID).Level {
				t.Fatal("level sort must list the highest item level first")
			}
		}
	}

	sorts := map[uint8]func(a, b AuctionEntry) bool{
		protocol.AuctionSortPriceAsc:  func(a, b AuctionEntry) bool { return a.Buyout <= b.Buyout },
		protocol.AuctionSortPriceDesc: func(a, b AuctionEntry) bool { return a.Buyout >= b.Buyout },
		protocol.AuctionSortName: func(a, b AuctionEntry) bool {
			return strings.ToLower(w.describeAuctionItem(a.ItemID).Name) <= strings.ToLower(w.describeAuctionItem(b.ItemID).Name)
		},
		protocol.AuctionSortTimeLeft: func(a, b AuctionEntry) bool { return a.ExpiresAt <= b.ExpiresAt },
		// Player listings newest first, then the vendor stock in catalog order.
		protocol.AuctionSortNewest: func(a, b AuctionEntry) bool {
			return !a.Vendor && !b.Vendor && a.ID > b.ID || a.Vendor && b.Vendor && a.ID < b.ID || !a.Vendor && b.Vendor
		},
	}
	for order, inOrder := range sorts {
		rows, _ := collect(protocol.AuctionQuery{Rarity: protocol.AuctionRarityAny, Sort: order})
		for i := 1; i < len(rows); i++ {
			if !inOrder(rows[i-1], rows[i]) {
				t.Fatalf("sort %d: rows %d (%s %d) and %d (%s %d) out of order", order, i-1, rows[i-1].ItemID, rows[i-1].Buyout, i, rows[i].ItemID, rows[i].Buyout)
			}
		}
	}

	// The command path: a search arrives in the command extension block, the page carries only matches, and the profile update reports the result.
	q := protocol.AuctionQuery{Slot: "weapon", Rarity: protocol.AuctionRarityAny, Sort: protocol.AuctionSortPriceAsc}
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSearchAH, Ext: &[]protocol.ExtField{{Tag: protocol.ExtTagAuctionQuery, Data: protocol.AppendAuctionQuery(nil, q)}}})
	up := w.DrainProfileUpdates()[1]
	if up.Economy == nil || len(up.Economy.Auctions) == 0 {
		t.Fatal("search returned no rows")
	}
	for _, a := range up.Economy.Auctions {
		if w.describeAuctionItem(a.ItemID).Slot != "weapon" {
			t.Fatalf("command search returned %s", a.ItemID)
		}
	}
	raw, ok := protocol.ExtGet(up.Ext, protocol.ExtTagAuctionResult)
	if !ok {
		t.Fatal("profile update lacks the auction result")
	}
	res, err := protocol.DecodeAuctionResult(raw)
	_, _, weapons := s.AuctionSearch(viewer, q, 0, w.describeAuctionItem)
	if err != nil || res.Query.Slot != "weapon" || res.Query.Sort != protocol.AuctionSortPriceAsc || int(res.Total) != weapons || res.Pages < 1 {
		t.Fatalf("auction result = %+v, %v (want %d matches)", res, err, weapons)
	}
	// Buying by row index buys the row the filtered page showed.
	w.players[1].profile.Gold = 100000
	first := up.Economy.Auctions[0]
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBuyoutBase})
	if got := w.players[1].profile.Gold; got != 100000-int(first.Buyout) {
		t.Fatalf("buyout of filtered row 0 (%s at %d) charged %d", first.ItemID, first.Buyout, 100000-got)
	}
	// Previous page wraps to the last page.
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSearchAH})
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPrevAH})
	up = w.DrainProfileUpdates()[1]
	raw, _ = protocol.ExtGet(up.Ext, protocol.ExtTagAuctionResult)
	if res, err := protocol.DecodeAuctionResult(raw); err != nil || int(res.Query.Page) != int(res.Pages)-1 || res.Pages < 2 {
		t.Fatalf("previous page from the first page must wrap to the last, got %+v %v", res, err)
	}
}

// TestAuctionConcurrentBuyoutNeverDoubleSells races 50 buyers (one goroutine each, under -race) on one listing and then on a batch of listings: every listing sells exactly once, each winner pays exactly once, and exactly one item letter and one proceeds letter (buyout minus the 5% cut) are queued per sale.
func TestAuctionConcurrentBuyoutNeverDoubleSells(t *testing.T) {
	s := newSocialHub()
	if err := s.Attach(progression.NewMemoryStore()); err != nil {
		t.Fatal(err)
	}
	const buyers = 50
	itemName := func(id string) string { return id }
	noVendor := func(int) (progression.AuctionRecord, bool) { return progression.AuctionRecord{}, false }
	run := func(ids []uint32) (wins []int, paid []uint32) {
		wins = make([]int, buyers)
		paid = make([]uint32, buyers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for b := range buyers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				gold := uint32(1 << 30)
				charge := func(c uint32) error {
					if c > gold {
						return fmt.Errorf("broke")
					}
					gold -= c
					paid[b] += c
					return nil
				}
				for k := range ids {
					id := ids[(k+b)%len(ids)]
					if _, err := s.BuyoutAuction(fmt.Sprintf("买家%02d", b), id, itemName, noVendor, charge); err == nil {
						wins[b]++
					}
				}
			}()
		}
		close(start)
		wg.Wait()
		return wins, paid
	}
	lettersTo := func(prefix string, item bool) (n int, gold uint32) {
		for _, l := range s.letters {
			if strings.HasPrefix(l.recipient, prefix) && (l.mail.ItemID != "") == item {
				n++
				gold += l.mail.Gold
			}
		}
		return n, gold
	}

	id, err := s.PostAuction("卖家", "gem-ruby", 1, 400, progression.AuctionDeposit(400))
	if err != nil {
		t.Fatal(err)
	}
	wins, paid := run([]uint32{id})
	total, spent := 0, uint32(0)
	for b := range buyers {
		total += wins[b]
		spent += paid[b]
	}
	if total != 1 || spent != 400 {
		t.Fatalf("one listing sold %d times for %d gold, want once for 400", total, spent)
	}
	if n, _ := lettersTo("买家", true); n != 1 {
		t.Fatalf("%d item letters for one sale", n)
	}
	if n, g := lettersTo("卖家", false); n != 1 || g != 400-progression.AuctionCut(400) || progression.AuctionCut(400) < 400*5/100 {
		t.Fatalf("seller proceeds: %d letters, %d gold (cut %d)", n, g, progression.AuctionCut(400))
	}

	s.letters = nil
	var ids []uint32
	for i := range 40 {
		id, err := s.PostAuction(fmt.Sprintf("批量卖家%d", i/maxAuctionsPerSeller), "aether-shard", uint16(1+i%5), uint32(50+i), progression.AuctionDeposit(uint32(50+i)))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	var want uint32
	for i := range 40 {
		want += uint32(50 + i)
	}
	wins, paid = run(ids)
	total, spent = 0, 0
	for b := range buyers {
		total += wins[b]
		spent += paid[b]
	}
	if total != len(ids) || spent != want {
		t.Fatalf("%d listings sold %d times for %d gold, want %d", len(ids), total, spent, want)
	}
	if n, _ := lettersTo("买家", true); n != len(ids) {
		t.Fatalf("%d item letters for %d sales", n, len(ids))
	}
	if len(s.auctions) != 0 {
		t.Fatalf("%d listings left after every one sold", len(s.auctions))
	}
}

// TestAuctionListingAndEscrowSurviveRestart lists a bag stack (escrowed out of the seller's bag with the deposit charged), restarts the Auction House from the store, and checks the listing comes back intact and still returns the item by mail when it expires.
func TestAuctionListingAndEscrowSurviveRestart(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	hub.Social().SetClock(func() time.Time { return now })
	w := newSharedWorld(t, 1302, store, hub)
	if err := hub.Social().Attach(store); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(1, "寄售者", 0); err != nil {
		t.Fatal(err)
	}
	p := w.players[1]
	p.profile.Gold = 1000
	_, _, _ = p.profile.AddItemWithBind("gem-topaz", 3, false)
	slot := bagSlotOf(t, p, "gem-topaz")
	count := p.profile.Bag.Slot(slot).Count
	held := p.profile.Bag.Count("gem-topaz")
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPostBagBase + uint8(slot)})
	if p.profile.Bag.Count("gem-topaz") != held-count {
		t.Fatal("listing must move the stack out of the bag into escrow")
	}
	buyout := p.profile.DefaultAuctionBuyout("gem-topaz", count)
	if p.profile.Gold != 1000-int(progression.AuctionDeposit(buyout)) {
		t.Fatalf("deposit not charged: gold %d", p.profile.Gold)
	}
	if err := hub.Social().Flush(); err != nil {
		t.Fatal(err)
	}

	fresh := newSocialHub()
	fresh.SetClock(func() time.Time { return now })
	if err := fresh.Attach(store); err != nil {
		t.Fatal(err)
	}
	if len(fresh.auctions) != 1 {
		t.Fatalf("restarted Auction House has %d listings, want 1", len(fresh.auctions))
	}
	for _, a := range fresh.auctions {
		if a.ItemID != "gem-topaz" || int(a.Count) != count || a.Buyout != buyout || a.Deposit != progression.AuctionDeposit(buyout) || a.Seller != "寄售者" || a.ExpiresAt != now.Add(auctionDuration).Unix() {
			t.Fatalf("restored listing differs: %+v", a)
		}
	}
	now = now.Add(auctionDuration + time.Minute)
	if n := fresh.ExpireAuctions(func(id string) string { return id }); n != 1 {
		t.Fatalf("expired %d listings, want 1", n)
	}
	if len(fresh.letters) != 1 || fresh.letters[0].recipient != "寄售者" || mailItemCount(fresh.letters[0].mail, "gem-topaz") != count {
		t.Fatalf("an expired listing must return its item by mail, letters = %+v", fresh.letters)
	}
}
