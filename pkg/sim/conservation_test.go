package sim

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// ---- item and gold conservation under concurrent load ----

const (
	consWorlds          = 4 // rooms, each driven by its own goroutine like pkg/server
	consPlayersPerWorld = 2
	consPlayers         = consWorlds * consPlayersPerWorld
	consRounds          = 10
	consOpsPerRound     = 200 // operations per world and round; turns that wait for a login after a disconnect do not count
	consMaxTurnsPerOp   = 50  // a room that needs more turns than this per operation has a login that never completes
	consRestartAfter    = 5   // rounds before the server restart
	consRefundSubject   = "邮件投递失败退回"
)

// consRig runs consPlayers characters over consWorlds rooms sharing one LiveOpsHub (Auction House, guilds, mail courier) and one store, and books every gold flow the economy defines as a faucet or sink.
type consRig struct {
	t       *testing.T
	store   *progression.MemoryStore
	saves   *progression.SaveQueue
	ops     *LiveOpsHub
	worlds  [consWorlds]*World
	names   [consPlayers]string
	online  [consPlayers]bool // owned by the player's world goroutine
	loading [consPlayers]bool // a background profile load is in flight; owned by the player's world goroutine
	loads   [consWorlds]chan consLoaded

	// Gold that left or entered the economy through a modeled sink or faucet.
	deposits, cuts, vendorGold atomic.Int64
	// Letters sent (each pays MailPostageGold) and failed-delivery refunds claimed (each returns it).
	sends, refundsClaimed atomic.Int64
	ops64                 atomic.Int64

	mu         sync.Mutex
	vendorItem map[string]int // items vendors created (bought) or destroyed (sold)
}

func consWorldOf(i int) int         { return i / consPlayersPerWorld }
func consPeer(i int) netplay.PeerID { return netplay.PeerID(i + 1) }

func (r *consRig) boot(first bool) {
	r.t.Helper()
	r.saves = progression.NewSaveQueue(r.store)
	r.ops = NewLiveOpsHub()
	if err := r.ops.Social().Attach(r.store); err != nil {
		r.t.Fatalf("attach social hub: %v", err)
	}
	for k := range consWorlds {
		r.worlds[k] = newSharedWorld(r.t, uint64(9400+k), r.saves, r.ops)
		r.loads[k] = make(chan consLoaded, consPlayers)
	}
	for i := range consPlayers {
		r.connect(i)
	}
	if !first {
		return
	}
	for i := range consPlayers {
		w := r.worlds[consWorldOf(i)]
		p := w.players[consPeer(i)]
		p.profile.Gold = 5000
		for _, g := range []struct {
			id string
			n  int
		}{{"gem-topaz", 6}, {"gem-ruby", 4}, {"health-potion", 10}, {"mana-potion", 6}, {"zenith-blade", 1}, {"knight-cuirass", 1}} {
			if _, _, err := p.profile.AddItemWithBind(g.id, g.n, false); err != nil {
				r.t.Fatalf("seed %s: %v", g.id, err)
			}
		}
		if i%consPlayersPerWorld == 0 && i < consPlayers/2 {
			// Two guild leaders, in different rooms, run the guild banks.
			w.handleSocialCmd(p, protocol.SocialCmd{Op: protocol.SocialOpGuildCreate, Name: fmt.Sprintf("守恒公会%d", i), Text: fmt.Sprintf("CS%d", i)})
			if _, _, ok := r.ops.Social().GuildOf(p.name); !ok {
				r.t.Fatalf("%s could not found a guild", p.name)
			}
		}
		w.persistProfileNow(p)
	}
}

// connect logs player i into its room in Sanctuary Town, next to its room mate.
func (r *consRig) connect(i int) {
	w := r.worlds[consWorldOf(i)]
	if err := w.AddPlayer(consPeer(i), r.names[i], uint8(i%3)); err != nil {
		r.t.Errorf("AddPlayer %s: %v", r.names[i], err)
		return
	}
	w.TeleportPlayerForTest(consPeer(i), float32(2+2*(i%consPlayersPerWorld)), 2)
	r.online[i] = true
}

type consLoaded struct {
	i    int
	load *ProfileLoad
}

// beginConnect logs player i back in the way pkg/server does mid-session: the save is read on a background goroutine (it may wait for a letter another room has yet to hand over) and the room seats the player once it arrives, so the room never stops ticking. It runs on the room's goroutine.
func (r *consRig) beginConnect(i int) {
	k := consWorldOf(i)
	load := r.worlds[k].BeginProfileLoad(r.names[i], uint8(i%3))
	r.loading[i] = true
	ch := r.loads[k]
	go func() { ch <- consLoaded{i: i, load: load()} }()
}

// seatLoaded seats every player of room k whose background load finished. It runs on the room's goroutine.
func (r *consRig) seatLoaded(k int) {
	for {
		select {
		case ld := <-r.loads[k]:
			w := r.worlds[k]
			r.loading[ld.i] = false
			if err := w.AddLoadedPlayer(consPeer(ld.i), ld.load, protocol.GenderFemale, protocol.DefaultAppearance(uint8(ld.i%3))); err != nil {
				r.t.Errorf("seat %s: %v", r.names[ld.i], err)
				continue
			}
			w.TeleportPlayerForTest(consPeer(ld.i), float32(2+2*(ld.i%consPlayersPerWorld)), 2)
			r.online[ld.i] = true
		default:
			return
		}
	}
}

// shutdown stops the server the way pkg/server does: every player leaves, each room flushes its saves, then the social hub flushes.
func (r *consRig) shutdown() {
	r.t.Helper()
	for i := range consPlayers {
		if r.online[i] {
			r.worlds[consWorldOf(i)].RemovePlayer(consPeer(i))
			r.online[i] = false
		}
	}
	for _, w := range r.worlds {
		if err := w.FlushSaves(); err != nil {
			r.t.Fatalf("flush saves: %v", err)
		}
	}
	if err := r.ops.Social().Flush(); err != nil {
		r.t.Fatalf("flush social hub: %v", err)
	}
	if err := r.saves.Flush(); err != nil {
		r.t.Fatalf("flush save queue: %v", err)
	}
}

// quiesce brings every character online and lets every room deliver what is in flight, so all value sits in profiles, the hub and the courier queue.
func (r *consRig) quiesce() {
	r.t.Helper()
	settle := func() {
		for range 4 {
			r.ops.mail.waitJobs()
			for _, w := range r.worlds {
				w.Step()
			}
		}
	}
	// Letters between rooms are handed over first: a login waits for a held sender snapshot until its letter is delivered.
	settle()
	for i := range consPlayers {
		if !r.online[i] && !r.loading[i] {
			r.beginConnect(i)
		}
	}
	for range 100_000 {
		all := true
		for i := range consPlayers {
			all = all && r.online[i]
		}
		if all {
			break
		}
		for k, w := range r.worlds {
			r.seatLoaded(k)
			w.Step()
		}
		r.ops.mail.waitJobs()
		runtime.Gosched()
	}
	for i := range consPlayers {
		if !r.online[i] {
			r.t.Fatalf("%s never finished logging in", r.names[i])
		}
	}
	settle()
	for _, w := range r.worlds {
		if err := w.FlushSaves(); err != nil {
			r.t.Fatalf("flush saves: %v", err)
		}
	}
}

// consTotals is every gold coin and item the rig's characters own, wherever it is held.
type consTotals struct {
	gold    int64
	items   map[string]int
	refunds int64 // unclaimed failed-delivery refund letters (each holds the postage it returns)
}

func (c *consTotals) mail(m progression.MailRecord) {
	if m.Claimed {
		return
	}
	c.gold += int64(m.Gold)
	for _, it := range m.Attachments() {
		c.items[it.ItemID] += int(it.Count)
	}
	if m.Subject == consRefundSubject && m.Gold >= progression.MailPostageGold {
		c.refunds++
	}
}

// measure counts gold and items in every live profile (bag, warehouse, wallet, vault, mailbox and mail queue), the Auction House (listings, held bids, letters), the guild banks and the cross-room mail queue. Equipment is left out: nothing in the rig equips or unequips.
func (r *consRig) measure() consTotals {
	r.t.Helper()
	c := consTotals{items: map[string]int{}}
	for i := range consPlayers {
		p := r.worlds[consWorldOf(i)].players[consPeer(i)]
		if p == nil || p.profile == nil {
			r.t.Fatalf("%s must be online to be measured", r.names[i])
		}
		prof := p.profile
		if lost := prof.TakeLostGrants(); len(lost) > 0 {
			r.t.Fatalf("%s lost grants: %v", r.names[i], lost)
		}
		c.gold += int64(prof.Gold) + int64(prof.BankGold)
		for s := range prof.Bag.Len() {
			if st := prof.Bag.Slot(s); !st.Empty() {
				c.items[st.Item] += st.Count
			}
		}
		if prof.Bank != nil {
			for s := range prof.Bank.Len() {
				if st := prof.Bank.Slot(s); !st.Empty() {
					c.items[st.Item] += st.Count
				}
			}
		}
		for _, m := range prof.Economy.Mails {
			c.mail(m)
		}
		for _, m := range prof.Economy.MailOverflow {
			c.mail(m)
		}
	}
	s := r.ops.Social()
	s.mu.Lock()
	for _, a := range s.auctions {
		c.items[a.ItemID] += int(a.Count)
		if a.HighBidder != "" {
			c.gold += int64(a.Bid)
		}
	}
	for _, l := range s.letters {
		c.mail(l.mail)
	}
	for _, g := range s.guilds {
		c.gold += int64(g.BankGold)
		for _, b := range g.Bank {
			c.items[b.ItemID] += int(b.Count)
		}
	}
	s.mu.Unlock()
	cr := r.ops.mail
	cr.mu.Lock()
	for _, letters := range cr.pending {
		for _, l := range letters {
			c.mail(l.mail)
		}
	}
	if len(cr.offline) > 0 {
		r.t.Errorf("%d offline deliveries still running after quiesce", len(cr.offline))
	}
	cr.mu.Unlock()
	return c
}

// expectedGold is the starting gold moved by every booked sink and faucet: vendor purchases and sales, Auction House deposits and cuts, and the postage of every letter except those refunded.
func (r *consRig) expectedGold(base int64, now consTotals) int64 {
	refunds := r.refundsClaimed.Load() + now.refunds
	return base + r.vendorGold.Load() - r.deposits.Load() - r.cuts.Load() - progression.MailPostageGold*(r.sends.Load()-refunds)
}

func (r *consRig) check(stage string, base consTotals) {
	r.t.Helper()
	now := r.measure()
	if want := r.expectedGold(base.gold, now); now.gold != want {
		r.t.Fatalf("%s: %d gold in the economy, the booked flows allow %d (vendor %+d, deposits %d, cuts %d, letters %d, refunds %d+%d)", stage, now.gold, want, r.vendorGold.Load(), r.deposits.Load(), r.cuts.Load(), r.sends.Load(), r.refundsClaimed.Load(), now.refunds)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := slices.Sorted(maps.Keys(now.items))
	for id := range base.items {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		if want := base.items[id] + r.vendorItem[id]; now.items[id] != want {
			r.t.Fatalf("%s: %d × %s exist, want %d (start %d, vendors %+d)", stage, now.items[id], id, want, base.items[id], r.vendorItem[id])
		}
	}
}

// unboundSlots lists p's non-empty bag slots that can be traded, listed, mailed or sold.
func unboundSlots(p *playerState) []int {
	var out []int
	for i := range progression.BagSize {
		if st := p.profile.Bag.Slot(i); !st.Empty() && !p.profile.BagBound[i] && st.Item != "aether-shard" {
			out = append(out, i)
		}
	}
	return out
}

// worker drives one room for one round: consOpsPerRound random operations by its characters, each followed by a tick. Like a live server it keeps ticking until every room finished its operations, because a login can wait for a letter another room has yet to hand over (SaveQueue.Hold).
func (r *consRig) worker(k int, rng *rand.Rand, finished *atomic.Int32) {
	w := r.worlds[k]
	defer func() {
		finished.Add(1)
		for finished.Load() < consWorlds {
			r.seatLoaded(k)
			w.Step()
			runtime.Gosched()
		}
	}()
	first := k * consPlayersPerWorld
	// Count operations, not loop turns: a turn spent on a character whose save is still loading in the background does no operation, and how many such turns happen depends on how fast the machine runs the loads. A fixed turn count let a slow CI runner fall below the 5000-operation floor.
	done := 0
	for turn := 0; done < consOpsPerRound; turn++ {
		if turn >= consOpsPerRound*consMaxTurnsPerOp {
			r.t.Errorf("room %d did only %d of %d operations in %d turns: logins are not completing", k, done, consOpsPerRound, turn)
			return
		}
		r.seatLoaded(k)
		i := first + rng.IntN(consPlayersPerWorld)
		mate := first + (i-first+1)%consPlayersPerWorld
		if !r.online[i] {
			if !r.loading[i] {
				r.beginConnect(i)
			}
			w.Step()
			// Give the background profile load and other rooms delivering mail a turn before spending more of the login budget.
			runtime.Gosched()
			continue
		}
		p := w.players[consPeer(i)]
		done++
		r.ops64.Add(1)
		switch op := rng.IntN(100); {
		case op < 14:
			r.opTrade(w, p, mate, rng)
		case op < 26:
			r.opListAuction(w, p, rng)
		case op < 36:
			r.opBuyAuction(w, p, rng)
		case op < 41:
			r.opCancelAuction(w, p, rng)
		case op < 55:
			r.opSendMail(w, p, i, rng)
		case op < 70:
			r.opClaimMail(w, p)
		case op < 78:
			r.opVendorBuy(w, p, rng)
		case op < 86:
			r.opVendorSell(w, p, rng)
		case op < 95:
			r.opGuildBank(w, p, rng)
		default:
			w.RemovePlayer(consPeer(i))
			r.online[i] = false
		}
		w.Step()
	}
}

func (r *consRig) opTrade(w *World, p *playerState, mate int, rng *rand.Rand) {
	if !r.online[mate] {
		return
	}
	other := w.players[consPeer(mate)]
	w.openPeerTrade(p, other)
	w.openPeerTrade(other, p)
	if p.trade == nil || !p.trade.active {
		return
	}
	for _, side := range []*playerState{p, other} {
		slots := unboundSlots(side)
		for range rng.IntN(3) {
			if len(slots) == 0 {
				break
			}
			w.handleTradeAction(side, protocol.TradeActAddBagSlotBase+uint8(slots[rng.IntN(len(slots))]))
		}
		if rng.IntN(2) == 0 {
			w.handleTradeAction(side, protocol.TradeActAddGold50)
		}
	}
	if rng.IntN(5) == 0 {
		w.handleTradeAction(p, protocol.TradeActCancel)
		return
	}
	w.handleTradeAction(p, protocol.TradeActLock)
	w.handleTradeAction(other, protocol.TradeActLock)
	w.handleTradeAction(p, protocol.TradeActConfirm)
	w.handleTradeAction(other, protocol.TradeActConfirm)
	if p.trade != nil {
		w.handleTradeAction(p, protocol.TradeActCancel)
	}
}

func (r *consRig) opListAuction(w *World, p *playerState, rng *rand.Rand) {
	slots := unboundSlots(p)
	if len(slots) == 0 {
		return
	}
	before := p.profile.Gold
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPostBagBase + uint8(slots[rng.IntN(len(slots))])})
	if d := before - p.profile.Gold; d < 0 {
		r.t.Errorf("listing paid the seller %d gold", -d)
	} else {
		r.deposits.Add(int64(d))
	}
}

// listingIDs returns the ids of player listings that seller does (mine) or does not post.
func (r *consRig) listingIDs(name string, mine bool) []uint32 {
	s := r.ops.Social()
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []uint32
	for id, a := range s.auctions {
		if (progression.CanonicalName(a.Seller) == key) == mine {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (r *consRig) opBuyAuction(w *World, p *playerState, rng *rand.Rand) {
	ids := r.listingIDs(p.name, false)
	if len(ids) == 0 {
		return
	}
	noVendor := func(int) (progression.AuctionRecord, bool) { return progression.AuctionRecord{}, false }
	before := p.profile.Gold
	price, err := w.social().BuyoutAuction(p.name, ids[rng.IntN(len(ids))], w.itemDisplayName, noVendor, w.auctionCharge(p))
	if err != nil {
		if p.profile.Gold != before {
			r.t.Errorf("a refused buyout moved %d gold", p.profile.Gold-before)
		}
		return
	}
	if before-p.profile.Gold != int(price) {
		r.t.Errorf("buyout charged %d for a %d listing", before-p.profile.Gold, price)
	}
	r.cuts.Add(int64(progression.AuctionCut(price)))
	w.pumpAuctionLetters()
	w.persistProfileSoon(p)
}

func (r *consRig) opCancelAuction(w *World, p *playerState, rng *rand.Rand) {
	ids := r.listingIDs(p.name, true)
	if len(ids) == 0 {
		return
	}
	if err := w.social().CancelAuction(p.name, ids[rng.IntN(len(ids))], w.itemDisplayName); err == nil {
		w.pumpAuctionLetters()
		w.persistProfileSoon(p)
	}
}

func (r *consRig) opSendMail(w *World, p *playerState, i int, rng *rand.Rand) {
	to := (i + 1 + rng.IntN(consPlayers-1)) % consPlayers
	gold := rng.IntN(60)
	text := fmt.Sprintf("/mail %s %d", r.names[to], gold)
	if slots := unboundSlots(p); len(slots) > 0 && rng.IntN(2) == 0 {
		text += fmt.Sprintf(" %d", slots[rng.IntN(len(slots))])
	}
	before := p.profile.Gold
	w.HandleChat(p.peerID, protocol.ChatMessage{Text: text})
	switch d := before - p.profile.Gold; d {
	case 0:
	case gold + progression.MailPostageGold:
		r.sends.Add(1)
	default:
		r.t.Errorf("%q moved %d gold", text, d)
	}
}

func (r *consRig) opClaimMail(w *World, p *playerState) {
	m, ok := p.profile.MailAt(0)
	if !ok || m.Claimed || m.CODGold > 0 {
		return
	}
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase, Ref: m.ID})
	if after, ok := p.profile.MailAt(0); ok && after.ID == m.ID && !after.Claimed {
		return
	}
	if m.Subject == consRefundSubject && m.Gold >= progression.MailPostageGold {
		r.refundsClaimed.Add(1)
	}
}

func (r *consRig) opVendorBuy(w *World, p *playerState, rng *rand.Rand) {
	idx := rng.IntN(2) // health-potion, mana-potion
	item := w.bundle.Shop.Items[idx].Item
	before, held := p.profile.Gold, p.profile.Bag.Count(item)
	if _, _, err := p.profile.BuyShopIndexQty(idx, 1+rng.IntN(3)); err != nil {
		return
	}
	r.vendorGold.Add(int64(p.profile.Gold - before))
	r.mu.Lock()
	r.vendorItem[item] += p.profile.Bag.Count(item) - held
	r.mu.Unlock()
	w.persistProfileSoon(p)
}

func (r *consRig) opVendorSell(w *World, p *playerState, rng *rand.Rand) {
	slots := unboundSlots(p)
	if len(slots) == 0 {
		return
	}
	slot := slots[rng.IntN(len(slots))]
	item := p.profile.Bag.Slot(slot).Item
	before := p.profile.Gold
	_, count, gold, err := p.profile.SellBagSlot(slot)
	if err != nil {
		return
	}
	if p.profile.Gold-before != gold {
		r.t.Errorf("selling %s paid %d, reported %d", item, p.profile.Gold-before, gold)
	}
	r.vendorGold.Add(int64(gold))
	r.mu.Lock()
	r.vendorItem[item] -= count
	r.mu.Unlock()
	w.persistProfileSoon(p)
}

func (r *consRig) opGuildBank(w *World, p *playerState, rng *rand.Rand) {
	if _, _, ok := w.social().GuildOf(p.name); !ok {
		return
	}
	var c protocol.SocialCmd
	switch rng.IntN(4) {
	case 0:
		c = protocol.SocialCmd{Op: protocol.SocialOpGuildDepGold, A: uint32(10 + rng.IntN(90))}
	case 1:
		c = protocol.SocialCmd{Op: protocol.SocialOpGuildDrawGold, A: uint32(10 + rng.IntN(90))}
	case 2:
		slots := unboundSlots(p)
		if len(slots) == 0 {
			return
		}
		c = protocol.SocialCmd{Op: protocol.SocialOpGuildDepItem, A: uint32(slots[rng.IntN(len(slots))])}
	default:
		c = protocol.SocialCmd{Op: protocol.SocialOpGuildDrawItem, A: 0}
	}
	w.handleSocialCmd(p, c)
}

// TestEconomyConservesGoldAndItemsUnderConcurrentLoad runs eight characters in four rooms, each room on its own goroutine like the server, through more than 5000 random trades, Auction House listings, buyouts and cancellations, letters with gold and items, mail claims, vendor purchases and sales, guild bank deposits and withdrawals, and random disconnects, with a full server restart on the same store halfway. After every round all gold and every item is counted wherever it is held: gold changes only by the booked vendor, Auction House and postage flows, and every item exists exactly as often as it started plus what vendors created or destroyed.
func TestEconomyConservesGoldAndItemsUnderConcurrentLoad(t *testing.T) {
	r := &consRig{t: t, store: progression.NewMemoryStore(), vendorItem: map[string]int{}}
	for i := range consPlayers {
		r.names[i] = fmt.Sprintf("守恒者%d", i+1)
	}
	r.boot(true)
	r.quiesce()
	base := r.measure()
	if base.gold == 0 || len(base.items) == 0 {
		t.Fatal("the rig must start with gold and items")
	}

	for round := range consRounds {
		if round == consRestartAfter {
			r.shutdown()
			r.boot(false)
			r.quiesce()
			r.check(fmt.Sprintf("after the restart (round %d)", round), base)
		}
		var wg sync.WaitGroup
		var finished atomic.Int32
		for k := range consWorlds {
			rng := rand.New(rand.NewPCG(uint64(round), uint64(k)))
			wg.Go(func() { r.worker(k, rng, &finished) })
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
		r.quiesce()
		r.check(fmt.Sprintf("round %d", round), base)
	}
	if n := r.ops64.Load(); n < 5000 {
		t.Fatalf("only %d operations ran, want at least 5000", n)
	}
	t.Logf("%d operations: %d letters (%d refunded), deposits %d, cuts %d, vendor %+d gold", r.ops64.Load(), r.sends.Load(), r.refundsClaimed.Load(), r.deposits.Load(), r.cuts.Load(), r.vendorGold.Load())
}

// TestLoginIsNotBlockedByALetterWaitingForIt is the deadlock the conservation run found: 甲 mails 乙 in another room, which links their saves in one group; 甲 logs out and starts logging back in, and while the load is in flight 乙 mails 甲. 乙's save is now held until 甲's room seats 甲 and links the letter, so a login that flushed 甲's queued save first (waiting on every hold in its group) would wait forever.
func TestLoginIsNotBlockedByALetterWaitingForIt(t *testing.T) {
	store := progression.NewMemoryStore()
	saves := progression.NewSaveQueue(store)
	ops := NewLiveOpsHub()
	w1 := newSharedWorld(t, 9501, saves, ops)
	w2 := newSharedWorld(t, 9502, saves, ops)
	const a, b = netplay.PeerID(1), netplay.PeerID(2)
	if err := w1.AddPlayer(a, "登录甲", 0); err != nil {
		t.Fatal(err)
	}
	if err := w2.AddPlayer(b, "登录乙", 1); err != nil {
		t.Fatal(err)
	}
	w1.players[a].profile.Gold = 500
	w2.players[b].profile.Gold = 500
	w1.HandleChat(a, protocol.ChatMessage{Text: "/mail 登录乙 20"})
	for range 3 {
		w1.Step()
		w2.Step()
	}
	if m, ok := w2.players[b].profile.MailAt(0); !ok || m.Gold != 20 {
		t.Fatalf("乙 did not receive 甲's letter: %+v %v", m, ok)
	}
	w1.RemovePlayer(a)
	load := w1.BeginProfileLoad("登录甲", 0)
	before := w2.players[b].profile.Gold
	w2.HandleChat(b, protocol.ChatMessage{Text: "/mail 登录甲 30"})
	if paid := before - w2.players[b].profile.Gold; paid != 30+progression.MailPostageGold {
		t.Fatalf("乙 paid %d for the letter", paid)
	}
	done := make(chan *ProfileLoad, 1)
	go func() { done <- load() }()
	var l *ProfileLoad
	select {
	case l = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("甲's login is still waiting for 乙's held save, which waits for 甲 to be seated")
	}
	if err := w1.AddLoadedPlayer(a, l, protocol.GenderFemale, protocol.DefaultAppearance(0)); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		w1.Step()
		w2.Step()
	}
	found := false
	for i := range progression.MaxMailOverflow {
		if m, ok := w1.players[a].profile.MailAt(i); ok && m.Gold == 30 {
			found = true
		}
	}
	if !found {
		t.Fatal("乙's letter never reached 甲 after the login")
	}
	if err := saves.Flush(); err != nil {
		t.Fatalf("flush after the letter was linked: %v", err)
	}
}
