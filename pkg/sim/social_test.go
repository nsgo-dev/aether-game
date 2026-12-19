package sim

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// stepSecond advances w by one simulated second, so its once-per-second social pass runs.
func stepSecond(w *World) {
	for range max(1, w.tickRate) {
		w.Step()
	}
}

func chatsTo(w *World, peer netplay.PeerID) []string {
	var out []string
	for _, c := range w.DrainDirectChats() {
		if c.Peer == peer {
			out = append(out, rendered(c.Msg.Text))
		}
	}
	return out
}

func containsText(lines []string, sub string) bool {
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func TestSharedGuildLifecycleAcrossRooms(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 801, store, hub)
	w2 := newSharedWorld(t, 802, store, hub)
	if err := w1.AddPlayer(1, "Leader", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w2.AddPlayer(2, "Member", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	leader, member := w1.players[1], w2.players[2]
	leader.profile.Gold = progression.GuildCreateGoldCost
	social := hub.Social()

	// No NPC preset guilds: the directory is empty until a real character founds one.
	if dir := social.GuildDirectory(); len(dir) != 0 {
		t.Fatalf("directory must start empty, got %+v", dir)
	}
	w1.HandleChat(1, protocol.ChatMessage{Text: "/guild create 星辰旅团 STAR"})
	if !leader.profile.InGuild() || leader.profile.Guild.Rank != progression.GuildRankLeader || leader.profile.Gold != 0 {
		t.Fatalf("founder state: guild=%+v gold=%d", leader.profile.Guild, leader.profile.Gold)
	}

	// Another room joins through the shared directory and sees the same guild.
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActJoinDirBase})
	if member.profile.Guild.Name != "星辰旅团" || member.profile.Guild.Rank != progression.GuildRankInitiate {
		t.Fatalf("member state: %+v", member.profile.Guild)
	}
	social.Flush()
	if gs, _ := store.ListGuilds(); len(gs) != 1 || len(gs[0].Members) != 2 {
		t.Fatalf("persisted guilds = %+v, want one guild with 2 members", gs)
	}

	// Guild chat reaches the other room.
	w2.HandleChat(2, protocol.ChatMessage{Text: "/g 大家好"})
	w1.Step()
	if lines := chatsTo(w1, 1); !containsText(lines, "大家好") {
		t.Fatalf("guild chat not delivered across rooms: %v", lines)
	}

	// Contribution: the member's check-in feeds the shared guild funds and XP.
	before, _, _ := social.GuildOf("Leader")
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActCheckIn})
	after, _, _ := social.GuildOf("Leader")
	if after.Funds != before.Funds+50 {
		t.Fatalf("check-in must add 50 funds to the shared guild: %d -> %d", before.Funds, after.Funds)
	}

	// Ranks: an initiate cannot kick; the leader promotes then kicks the member.
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActKickBase})
	if g, _, _ := social.GuildOf("Leader"); len(g.Members) != 2 {
		t.Fatal("an initiate must not be able to kick the leader")
	}
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActPromoteBase + 1})
	if _, rank, _ := social.GuildOf("Member"); rank != progression.GuildRankMember {
		t.Fatalf("promoted rank = %d, want %d", rank, progression.GuildRankMember)
	}
	w2.Step()
	if member.profile.Guild.Rank != progression.GuildRankMember {
		t.Fatalf("member mirror must follow the promotion, got rank %d", member.profile.Guild.Rank)
	}
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActKickBase + 1})
	w2.Step()
	if member.profile.InGuild() {
		t.Fatal("kicked member must leave the guild in its own room")
	}

	// Invite flow: Officer+ invites, the target accepts from its invite list.
	w1.HandleChat(1, protocol.ChatMessage{Text: "/guild invite Member"})
	if inv := social.GuildInvites("Member"); len(inv) != 1 {
		t.Fatalf("invites = %v", inv)
	}
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActAcceptInviteBase})
	if !member.profile.InGuild() {
		t.Fatal("accepted invite must join the guild")
	}

	// The leader cannot leave without handing leadership over (this used to hand it over silently); after /guild leader it may leave, and the last member disbands the guild.
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActLeave})
	if _, rank, ok := social.GuildOf("Leader"); !ok || rank != progression.GuildRankLeader {
		t.Fatalf("a leader leaving without a transfer must be refused: ok=%v rank=%d", ok, rank)
	}
	w1.HandleChat(1, protocol.ChatMessage{Text: "/guild leader Member"})
	if _, rank, ok := social.GuildOf("Member"); !ok || rank != progression.GuildRankLeader {
		t.Fatalf("leadership must pass to the named member: ok=%v rank=%d", ok, rank)
	}
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActLeave})
	if _, _, ok := social.GuildOf("Leader"); ok {
		t.Fatal("the former leader must be able to leave after the transfer")
	}
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdGuildAction, Arg: protocol.GuildActLeave})
	if len(social.GuildDirectory()) != 0 {
		t.Fatal("empty guild must be disbanded")
	}
	social.Flush()
	if gs, _ := store.ListGuilds(); len(gs) != 0 {
		t.Fatalf("disbanded guild must be deleted from the store, got %+v", gs)
	}
}

func TestFriendsRequestGiftAndPresenceAcrossRooms(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 811, store, hub)
	w2 := newSharedWorld(t, 812, store, hub)
	w1.SetRoomTag("room-1")
	w2.SetRoomTag("room-2")
	if err := w1.AddPlayer(1, "Alice", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w2.AddPlayer(2, "Bob", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	alice, bob := w1.players[1], w2.players[2]
	if len(alice.profile.Friends) != 0 {
		t.Fatalf("no fake NPC friends, got %+v", alice.profile.Friends)
	}

	// Requests only reach real characters.
	w1.HandleChat(1, protocol.ChatMessage{Text: "/friend add NoSuchHero"})
	if lines := chatsTo(w1, 1); !containsText(lines, "添加好友失败") {
		t.Fatalf("request to an unknown name must fail, got %v", lines)
	}
	w1.HandleChat(1, protocol.ChatMessage{Text: "/friend add bob"})
	w2.Step()
	if len(bob.profile.FriendRequests) != 1 || bob.profile.FriendRequests[0].Name != "Alice" {
		t.Fatalf("Bob's requests = %+v", bob.profile.FriendRequests)
	}
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActAcceptReqBase})
	w1.Step()
	if alice.profile.FriendIndex("Bob") != 0 || bob.profile.FriendIndex("Alice") != 0 {
		t.Fatalf("friendship must show in both rooms: %+v / %+v", alice.profile.Friends, bob.profile.Friends)
	}

	// Presence: Bob is online in room-2.
	if pres := hub.Social().PresenceOf("bob"); !pres.Online || pres.RoomTag != "room-2" || !strings.Contains(pres.Zone, "room-2") {
		t.Fatalf("presence = %+v", pres)
	}

	// Gift: Alice sends, Bob claims once; a second claim fails.
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActSendGiftBase})
	w2.Step()
	gold := bob.profile.Gold
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActClaimGiftBase})
	if bob.profile.Gold <= gold {
		t.Fatalf("claiming a real friend's gift must pay: %d -> %d", gold, bob.profile.Gold)
	}
	gold = bob.profile.Gold
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActClaimGiftBase})
	if bob.profile.Gold != gold {
		t.Fatal("a gift can be claimed only once")
	}
	if err := hub.Social().SendGift("Alice", "Bob"); err == nil {
		t.Fatal("a second gift on the same day must be refused even after it was claimed")
	}

	// Persistence and offline presence.
	hub.Social().Flush()
	if links, _ := store.ListFriendLinks(); len(links) != 1 || !links[0].Accepted {
		t.Fatalf("persisted links = %+v", links)
	}
	w2.RemovePlayer(2)
	if pres := hub.Social().PresenceOf("Bob"); pres.Online {
		t.Fatalf("Bob must be offline after leaving, got %+v", pres)
	}

	// Whisper: only to online characters.
	w1.HandleChat(1, protocol.ChatMessage{Text: "@Bob 在吗"})
	if lines := chatsTo(w1, 1); !containsText(lines, "密语失败") {
		t.Fatalf("whisper to an offline character must fail, got %v", lines)
	}
}

func TestAuctionHouseSharedEscrowBidBuyoutExpiryAndVendorStock(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	// The leaderboard refresh reads the clock on a background goroutine, so the test advances it under clockMu.
	var clockMu sync.Mutex
	hub.Social().SetClock(func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return now })
	advance := func(d time.Duration) { clockMu.Lock(); now = now.Add(d); clockMu.Unlock() }
	w1 := newSharedWorld(t, 821, store, hub)
	w2 := newSharedWorld(t, 822, store, hub)
	if err := w1.AddPlayer(1, "Seller", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w2.AddPlayer(2, "Buyer", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w2.AddPlayer(3, "Bidder", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	seller, buyer, bidder := w1.players[1], w2.players[2], w2.players[3]
	seller.profile.Gold, buyer.profile.Gold, bidder.profile.Gold = 1000, 5000, 5000
	seller.profile.Economy.Mails, buyer.profile.Economy.Mails, bidder.profile.Economy.Mails = nil, nil, nil
	social := hub.Social()

	post := func(itemID string) (uint32, uint32) {
		t.Helper()
		slot := bagSlotOf(t, seller, itemID)
		gold := seller.profile.Gold
		w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPostBagBase + uint8(slot)})
		if !seller.profile.Bag.Slot(slot).Empty() {
			t.Fatalf("posted %s must leave the bag", itemID)
		}
		var id uint32
		for _, a := range social.auctions {
			if a.ItemID == itemID && a.Seller == "Seller" {
				id = a.ID
			}
		}
		if id == 0 {
			t.Fatalf("%s listing not in the shared auction house", itemID)
		}
		deposit := uint32(gold - seller.profile.Gold)
		if deposit != progression.AuctionDeposit(social.auctions[id].Buyout) {
			t.Fatalf("deposit = %d, want %d", deposit, progression.AuctionDeposit(social.auctions[id].Buyout))
		}
		return id, social.auctions[id].Buyout
	}
	rowOf := func(p *playerState, id uint32) uint8 {
		t.Helper()
		w := w2
		if p == seller {
			w = w1
		}
		w.buildAuctionViews(p)
		for i, rid := range p.soc.ahIDs {
			if rid == id {
				return uint8(i)
			}
		}
		t.Fatalf("listing %d not on %s's page", id, p.name)
		return 0
	}

	// 1. Buyout from another room: the buyer pays the buyout, the item and the seller's proceeds (minus the cut) arrive by mail.
	potionID, potionBuyout := post("health-potion")
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBuyoutBase + rowOf(buyer, potionID)})
	if buyer.profile.Gold != 5000-int(potionBuyout) {
		t.Fatalf("buyer gold = %d, want %d", buyer.profile.Gold, 5000-int(potionBuyout))
	}
	if m, ok := buyer.profile.MailAt(0); !ok || mailItemCount(m, "health-potion") == 0 {
		t.Fatalf("buyer did not receive the item: %+v", m)
	}
	w1.Step()
	if m, ok := seller.profile.MailAt(0); !ok || m.Gold != potionBuyout-progression.AuctionCut(potionBuyout) {
		t.Fatalf("seller proceeds = %+v, want %d", m, potionBuyout-progression.AuctionCut(potionBuyout))
	}
	if _, still := social.auctions[potionID]; still {
		t.Fatal("sold listing must be removed")
	}

	// 2. Bids: the outbid player is refunded by mail; expiry sells to the high bidder.
	manaID, _ := post("mana-potion")
	w2.ApplyCommand(3, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBidBase + rowOf(bidder, manaID)})
	firstBid := social.auctions[manaID].Bid
	if bidder.profile.Gold != 5000-int(firstBid) || social.auctions[manaID].HighBidder != "Bidder" {
		t.Fatalf("first bid: gold=%d listing=%+v", bidder.profile.Gold, social.auctions[manaID])
	}
	buyerGold := buyer.profile.Gold
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBidBase + rowOf(buyer, manaID)})
	secondBid := social.auctions[manaID].Bid
	if secondBid <= firstBid || buyer.profile.Gold != buyerGold-int(secondBid) {
		t.Fatalf("outbid: %d -> %d, buyer gold %d -> %d", firstBid, secondBid, buyerGold, buyer.profile.Gold)
	}
	refunded := false
	for _, m := range bidder.profile.Economy.Mails {
		if m.Gold == firstBid {
			refunded = true
		}
	}
	if !refunded {
		t.Fatalf("outbid player must be refunded %d by mail, mails=%+v", firstBid, bidder.profile.Economy.Mails)
	}
	// A listing with bids cannot be cancelled.
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActCancelAHBase + rowOf(seller, manaID)})
	if _, still := social.auctions[manaID]; !still {
		t.Fatal("a listing with bids must not be cancellable")
	}
	advance(25 * time.Hour)
	stepSecond(w2)
	if _, still := social.auctions[manaID]; still {
		t.Fatal("expired listing must settle")
	}
	got := false
	for _, m := range buyer.profile.Economy.Mails {
		if mailItemCount(m, "mana-potion") > 0 {
			got = true
		}
	}
	if !got {
		t.Fatal("expired listing must be delivered to the high bidder")
	}

	// 3. Expiry without bids returns the item to the seller, even when the seller is offline (written into the save).
	elixirID, _ := post("elixir-fury")
	w1.RemovePlayer(1)
	if err := w1.saves.Flush(); err != nil {
		t.Fatalf("flush seller logout save: %v", err)
	}
	advance(25 * time.Hour)
	stepSecond(w2)
	if _, still := social.auctions[elixirID]; still {
		t.Fatal("expired listing without bids must be removed")
	}
	// The offline seller's letter is written by a background courier job.
	drainMail(t, w2)
	snap, ok, err := store.Load("Seller")
	if err != nil || !ok {
		t.Fatalf("load seller: ok=%v err=%v", ok, err)
	}
	returned := false
	for _, m := range snap.Economy.Mails {
		if mailItemCount(m, "elixir-fury") > 0 {
			returned = true
		}
	}
	if !returned {
		t.Fatalf("expired item must be mailed back to the offline seller, mails=%+v", snap.Economy.Mails)
	}

	// 4. NPC vendor stock: clearly labeled, limited daily supply per item, priced above the merchant buy-back.
	views := w2.buildAuctionViews(buyer)
	vendorRow := -1
	for i, v := range views {
		if strings.HasPrefix(v.Realm, "NPC 补给") {
			vendorRow = i
			if v.Seller != vendorAuctionSeller {
				t.Fatalf("vendor row must name the vendor, got %+v", v)
			}
			break
		}
	}
	if vendorRow < 0 {
		t.Fatalf("vendor stock missing: %+v", views)
	}
	vid := buyer.soc.ahIDs[vendorRow]
	for i := range vendorDailyStock + 1 {
		w2.buildAuctionViews(buyer)
		row := -1
		for j, id := range buyer.soc.ahIDs {
			if id == vid {
				row = j
			}
		}
		if i == vendorDailyStock {
			if row >= 0 {
				t.Fatal("sold-out vendor stock must leave the page")
			}
			if _, err := social.BuyoutAuction("Buyer", vid, w2.itemDisplayName, func(int) (progression.AuctionRecord, bool) {
				return buyer.profile.VendorAuctionStock()[vid-vendorAuctionIDBase], true
			}, w2.auctionCharge(buyer)); err == nil {
				t.Fatal("vendor stock past the daily supply must be refused")
			}
			break
		}
		if row < 0 {
			t.Fatalf("vendor stock vanished after %d buys", i)
		}
		w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBuyoutBase + uint8(row)})
	}
	// The next UTC day restocks.
	advance(24 * time.Hour)
	w2.buildAuctionViews(buyer)
	found := false
	for _, id := range buyer.soc.ahIDs {
		if id == vid {
			found = true
		}
	}
	if !found {
		t.Fatal("vendor stock must restock on the next UTC day")
	}

	// 5. Persistence: listings survive in the store.
	if err := w2.AddPlayer(4, "Seller2", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	s2 := w2.players[4]
	s2.profile.Gold = 1000
	slot := bagSlotOf(t, s2, "health-potion")
	w2.ApplyCommand(4, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPostBagBase + uint8(slot)})
	social.Flush()
	if list, _ := store.ListAuctions(); len(list) != 1 || list[0].Seller != "Seller2" {
		t.Fatalf("persisted auctions = %+v", list)
	}
	fresh := newSocialHub()
	if err := fresh.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if len(fresh.auctions) != 1 {
		t.Fatalf("reloaded auction house has %d listings, want 1", len(fresh.auctions))
	}
}

func TestLeaderboardsComputedFromStoredProfiles(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 831, store, hub)
	for i, name := range []string{"Low", "High"} {
		if err := w.AddPlayer(netplay.PeerID(i+1), name, 0); err != nil {
			t.Fatalf("AddPlayer: %v", err)
		}
	}
	w.players[2].profile.Level = 30
	w.players[2].profile.Realm.ArenaRating = 1500
	w.RemovePlayer(1)
	w.RemovePlayer(2)
	if err := w.saves.Flush(); err != nil {
		t.Fatalf("flush saves: %v", err)
	}
	social := hub.Social()
	// Forget the session cache so the boards can only come from the stored profiles.
	social.mu.Lock()
	clear(social.known)
	social.mu.Unlock()
	verBefore := social.Version("High")
	social.RefreshLeaderboardsNow()
	// A refresh must change every character's social version, or online clients never receive the new boards.
	if social.Version("High") == verBefore {
		t.Fatal("leaderboard refresh must bump the social version so worlds resync the boards")
	}
	boards, ranks := social.Leaderboards("High")
	if len(boards[progression.BoardLevel]) != 2 || boards[progression.BoardLevel][0].Name != "High" || boards[progression.BoardLevel][0].Score != 30 {
		t.Fatalf("level board = %+v", boards[progression.BoardLevel])
	}
	if ranks[progression.BoardPvPRating] != 1 || boards[progression.BoardPvPRating][0].Score != 1500 {
		t.Fatalf("rating board = %+v ranks=%v", boards[progression.BoardPvPRating], ranks)
	}
	if _, lowRanks := social.Leaderboards("Low"); lowRanks[progression.BoardLevel] != 2 {
		t.Fatalf("Low rank = %v", lowRanks)
	}
	if _, none := social.Leaderboards("Nobody"); none != [progression.BoardCount]uint16{} {
		t.Fatalf("unknown character must be unranked, got %v", none)
	}
}

func TestPartyInviteOnlyRealOnlineCharacters(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 841, store, hub)
	w2 := newSharedWorld(t, 842, store, hub)
	w1.SetRoomTag("room-1")
	w2.SetRoomTag("room-2")
	if err := w1.AddPlayer(1, "Host", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w2.AddPlayer(2, "Guest", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	host, guest := w1.players[1], w2.players[2]

	w1.HandleChat(1, protocol.ChatMessage{Text: "/invite 岚雀"})
	if lines := chatsTo(w1, 1); !containsText(lines, "邀请入队失败") {
		t.Fatalf("inviting a fake/offline name must fail, got %v", lines)
	}
	if host.profile.InParty() && len(host.profile.Party.Members) > 0 {
		t.Fatalf("no member may be added for a fake invite: %+v", host.profile.Party.Members)
	}
	// Canonical name matching: case does not matter.
	w1.HandleChat(1, protocol.ChatMessage{Text: "/invite GUEST"})
	w2.Step()
	if lines := chatsTo(w2, 2); !containsText(lines, "邀请你加入队伍") {
		t.Fatalf("guest must be told about the invite, got %v", lines)
	}
	w2.HandleChat(2, protocol.ChatMessage{Text: "/accept"})
	w1.Step()
	idx := -1
	for i, m := range host.profile.Party.Members {
		if m.Name == "Guest" {
			idx = i
		}
	}
	if idx < 0 || !host.profile.Party.Members[idx].Human {
		t.Fatalf("accepted guest must join the host's party as a human member: %+v", host.profile.Party.Members)
	}
	if tr, ok := hub.Social().Transfer("Guest"); !ok || tr.Tag != "room-1" {
		t.Fatalf("guest in another room must be sent to the host's room, got %+v ok=%v", tr, ok)
	}
	_ = guest
}

func partyLists(p *playerState, name string) bool {
	for _, m := range p.profile.Party.Members {
		if m.Human && progression.CanonicalName(m.Name) == progression.CanonicalName(name) {
			return true
		}
	}
	return false
}

// TestPartyRegistryIsTwoWayAndShowsPendingInvite covers the hub's authoritative party registry: both profiles list the party after an accept, a player already in a party cannot accept another invite, the invitee's social view names the pending inviter until it answers, and a join the leader's room cannot apply is reported to the joiner.
func TestPartyRegistryIsTwoWayAndShowsPendingInvite(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 843, store, hub)
	w2 := newSharedWorld(t, 844, store, hub)
	w1.SetRoomTag("room-1")
	w2.SetRoomTag("room-2")
	for _, add := range []struct {
		w    *World
		peer netplay.PeerID
		name string
	}{{w1, 1, "Host"}, {w2, 2, "Guest"}, {w1, 3, "Rival"}, {w2, 4, "Shy"}} {
		if err := add.w.AddPlayer(add.peer, add.name, 0); err != nil {
			t.Fatalf("AddPlayer %s: %v", add.name, err)
		}
	}
	stepSecond(w1)
	stepSecond(w2)
	host, guest, shy := w1.players[1], w2.players[2], w2.players[4]

	w1.HandleChat(1, protocol.ChatMessage{Text: "/invite Guest"})
	if got := w2.buildSocialView(guest).PartyInviteFrom; got != "Host" {
		t.Fatalf("invitee's social view must name the pending inviter, got %q", got)
	}
	w2.HandleChat(2, protocol.ChatMessage{Text: "/accept"})
	if got := w2.buildSocialView(guest).PartyInviteFrom; got != "" {
		t.Fatalf("pending invite must clear after /accept, got %q", got)
	}
	w1.Step()
	w2.Step()
	if !partyLists(host, "Guest") || !partyLists(guest, "Host") {
		t.Fatalf("both profiles must list the party: host=%+v guest=%+v", host.profile.Party.Members, guest.profile.Party.Members)
	}

	// Guest is in Host's party: Rival's invite cannot be accepted.
	w1.HandleChat(3, protocol.ChatMessage{Text: "/invite Guest"})
	w2.DrainDirectChats()
	w2.HandleChat(2, protocol.ChatMessage{Text: "/accept"})
	if lines := chatsTo(w2, 2); !containsText(lines, "已在队伍中") {
		t.Fatalf("a second accept must be refused, got %v", lines)
	}
	if partyLists(guest, "Rival") {
		t.Fatal("a refused accept must not add the inviter")
	}

	// /decline clears the pending invite too.
	w1.HandleChat(1, protocol.ChatMessage{Text: "/invite Shy"})
	if got := w2.buildSocialView(shy).PartyInviteFrom; got != "Host" {
		t.Fatalf("Shy's view must name Host, got %q", got)
	}
	w2.HandleChat(4, protocol.ChatMessage{Text: "/decline"})
	if got := w2.buildSocialView(shy).PartyInviteFrom; got != "" {
		t.Fatalf("pending invite must clear after /decline, got %q", got)
	}

	// Leaving updates both sides.
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActLeave})
	w1.Step()
	if partyLists(host, "Guest") {
		t.Fatalf("the leader's profile must drop a member who left: %+v", host.profile.Party.Members)
	}

	// A join the leader's room cannot apply (a full party) is undone and reported to the joiner.
	rival := w1.players[3]
	rival.profile.CreateParty(0, 0)
	for i := range progression.MaxPartyCompanions {
		rival.profile.Party.Members = append(rival.profile.Party.Members, progression.PartyMemberRecord{Name: "AI-" + string(rune('A'+i)), Class: uint8(i % 3), Level: 1})
	}
	w1.HandleChat(3, protocol.ChatMessage{Text: "/invite Shy"})
	w2.HandleChat(4, protocol.ChatMessage{Text: "/accept"})
	w1.Step()
	w2.Step()
	if lines := chatsTo(w2, 4); !containsText(lines, "加入 Rival 的队伍失败") {
		t.Fatalf("the joiner must be told the join failed, got %v", lines)
	}
	if _, ok := hub.Social().Transfer("Shy"); ok {
		t.Fatal("a failed join must cancel the joiner's room transfer")
	}
	if mates := hub.Social().PartyMates("Shy"); len(mates) != 0 {
		t.Fatalf("a failed join must leave the registry, mates=%+v", mates)
	}
	w2.Step()
	if partyLists(shy, "Rival") {
		t.Fatalf("the joiner's profile must drop the party it could not join: %+v", shy.profile.Party.Members)
	}
}

func TestPartyRegistrySurvivesRestartAndDisbands(t *testing.T) {
	store := progression.NewMemoryStore()
	s := newTestSocialHub(t, store)
	online(s, "Lead", "Mate")
	if _, err := s.InviteToParty("Lead", "Mate"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RespondPartyInvite("Mate", 1, 3, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	r := newTestSocialHub(t, store)
	if mates := r.PartyMates("Mate"); len(mates) != 1 || mates[0].Name != "Lead" {
		t.Fatalf("the party must survive a restart, mates=%+v", mates)
	}
	if mates := r.PartyMates("Lead"); len(mates) != 1 || mates[0].Name != "Mate" || mates[0].Level != 3 {
		t.Fatalf("the leader must see the member after a restart, mates=%+v", mates)
	}
	r.LeavePlayerParty("Lead")
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	if mates := r.PartyMates("Mate"); len(mates) != 0 {
		t.Fatalf("a leader leaving disbands the party, mates=%+v", mates)
	}
	if rows, _ := store.ListSocialPending(); len(rows) != 0 {
		t.Fatalf("a disbanded party's row must be deleted, rows=%+v", rows)
	}
}

func TestDuelIsConsentedNonLethalAndFoughtWithRealHits(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 851, store, hub)
	if err := w.AddPlayer(1, "Duelist", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.AddPlayer(2, "Rival", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	a, b := w.players[1], w.players[2]
	// Duels are never fought inside Sanctuary Town; meet on the open road north of it.
	w.teleportPlayer(a, 0, -30, "test")
	w.teleportPlayer(b, 2, -30, "test")

	// A challenge alone starts nothing; hits without a fight do nothing.
	w.HandleChat(1, protocol.ChatMessage{Text: "/duel Rival"})
	if a.soc.fight != nil || b.soc.duelFrom != a.peerID {
		t.Fatal("a duel needs the target's consent")
	}
	if w.pvpTarget(a, 100) != nil {
		t.Fatal("no PvP target before the duel is accepted")
	}
	w.ApplyCommand(2, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActDuelAccept})
	if a.soc.fight == nil || a.soc.fight != b.soc.fight {
		t.Fatal("accepting must start the duel for both")
	}
	if w.pvpTarget(a, 100) != b {
		t.Fatal("the opponent must be the PvP target")
	}
	wins := a.profile.Realm.DuelWins
	for i := 0; i < 500 && a.soc.fight != nil; i++ {
		w.resolvePvPHit(a, b, 80, 1, 1, false, "测试")
	}
	if a.soc.fight != nil || b.soc.fight != nil {
		t.Fatal("the duel must end when a side is knocked down")
	}
	if b.sheet.Value("health") <= 0 {
		t.Fatalf("PvP must be non-lethal, loser health = %v", b.sheet.Value("health"))
	}
	if a.profile.Realm.DuelWins != wins+1 {
		t.Fatalf("duel win must be recorded: %d -> %d", wins, a.profile.Realm.DuelWins)
	}
}

func TestArenaQueueMatchesRealPlayersAcrossRoomsAndMovesElo(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 861, store, hub)
	w2 := newSharedWorld(t, 862, store, hub)
	w1.SetRoomTag("room-1")
	w2.SetRoomTag("room-2")
	if err := w1.AddPlayer(1, "Red", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w2.AddPlayer(2, "Blue", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	social := hub.Social()
	w1.ApplyCommand(1, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaQueue})
	w2.ApplyCommand(2, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaQueue})
	social.StepPvP()
	tr, ok := social.Transfer("Red")
	tb, okb := social.Transfer("Blue")
	if !ok || !okb || tr.Tag == "" || tr.Tag != tb.Tag {
		t.Fatalf("players in different rooms must both be sent to one match room: %+v %+v", tr, tb)
	}

	// Both arrive in the match room (the client follows the transfer with a room switch).
	redRating := w1.players[1].profile.Realm.ArenaRating
	blueRating := w2.players[2].profile.Realm.ArenaRating
	w1.RemovePlayer(1)
	w2.RemovePlayer(2)
	_ = w1.saves.Flush()
	_ = w2.saves.Flush()
	arena := newSharedWorld(t, 863, store, hub)
	arena.SetRoomTag(tr.Tag)
	if err := arena.AddPlayer(3, "Red", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := arena.AddPlayer(4, "Blue", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	stepSecond(arena)
	red, blue := arena.players[3], arena.players[4]
	if red.soc.fight == nil || red.soc.fight.kind != progression.PvPArena {
		t.Fatal("the arena fight must start once both players arrived")
	}
	for i := 0; i < 500 && red.soc.fight != nil; i++ {
		arena.resolvePvPHit(red, blue, 80, 1, 1, false, "测试")
	}
	if red.profile.Realm.ArenaRating <= redRating || blue.profile.Realm.ArenaRating >= blueRating {
		t.Fatalf("Elo must move: red %d->%d blue %d->%d", redRating, red.profile.Realm.ArenaRating, blueRating, blue.profile.Realm.ArenaRating)
	}
	if back, ok := social.Transfer("Red"); !ok || back.Tag != "room-1" {
		t.Fatalf("after the match Red must be sent back to room-1, got %+v ok=%v", back, ok)
	}
}

func TestPracticeMatchUsesLabeledBotsAndNoAutoWin(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 871, store, hub)
	if err := w.AddPlayer(1, "Solo", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	// Practice must start outside the town safe zone.
	w.teleportPlayer(p, 200, 200, "test")
	rating, wins := p.profile.Realm.ArenaRating, p.profile.Realm.ArenaWins
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaPractice})
	if p.soc.fight == nil || len(p.soc.fight.bots) != 1 {
		t.Fatal("practice match must spawn one AI bot")
	}
	bot := w.findAliveWildMob(p.soc.fight.bots[0])
	if bot == nil || !strings.HasPrefix(bot.camp.Name, practiceBotPrefix) || !isPracticeBot(bot) {
		t.Fatalf("practice bot must be labeled as AI: %+v", bot)
	}
	// Nothing is decided without fighting.
	for range 3 {
		stepSecond(w)
	}
	if p.soc.fight == nil {
		t.Fatal("practice match must not resolve on its own")
	}
	// Defeat the bot through its combat sheet: the fight ends as a practice win, without rating or win changes.
	_ = bot.sheet.SetBase("health", 0)
	for range 3 {
		w.Step()
	}
	if p.soc.fight != nil {
		t.Fatal("practice fight must end after the bot falls")
	}
	if p.profile.Realm.ArenaRating != rating || p.profile.Realm.ArenaWins != wins {
		t.Fatalf("practice must not change rating or wins: %d->%d wins %d->%d", rating, p.profile.Realm.ArenaRating, wins, p.profile.Realm.ArenaWins)
	}
	for _, m := range w.wildMobs {
		if isPracticeBot(m) {
			t.Fatal("practice bots must be removed after the fight")
		}
	}
}

func TestLFGGroupsRealPlayersAcrossRooms(t *testing.T) {
	social := newSocialHub()
	wA, wB := &World{}, &World{}
	social.SetOnline(wA, 1, Presence{Name: "Tank", RoomTag: "room-a"}, progression.LeaderboardScores{})
	social.SetOnline(wB, 2, Presence{Name: "Healer", RoomTag: "room-b"}, progression.LeaderboardScores{})
	if leader, err := social.LFGEnqueue(wA, "Tank", 0, 0, 10, false, true, 0, 0); err != nil || leader != "" {
		t.Fatalf("first entry must open a group: leader=%q err=%v", leader, err)
	}
	leader, err := social.LFGEnqueue(wB, "Healer", 1, 1, 10, false, true, 0, 0)
	if err != nil || leader != "Tank" {
		t.Fatalf("compatible entry must join the open group: leader=%q err=%v", leader, err)
	}
	members, _ := social.LFGGroup("Tank")
	if len(members) != 1 || members[0].Name != "Healer" || !members[0].Human {
		t.Fatalf("group members = %+v", members)
	}
	if tr, ok := social.Transfer("Healer"); !ok || tr.Tag != "room-a" {
		t.Fatalf("member in another room must be sent to the leader's room, got %+v", tr)
	}
	// A second healer does not fit a 5-player group's single healer slot.
	social.SetOnline(wB, 3, Presence{Name: "Healer2", RoomTag: "room-b"}, progression.LeaderboardScores{})
	if leader, _ := social.LFGEnqueue(wB, "Healer2", 1, 1, 10, false, true, 0, 0); leader != "" {
		t.Fatalf("role caps must hold, joined %q", leader)
	}
	// A co-queuer in the leader's own room pairs through that room's ready check, not through the hub.
	social.LFGLeave("Healer2")
	social.SetOnline(wA, 4, Presence{Name: "Dps", RoomTag: "room-a"}, progression.LeaderboardScores{})
	if leader, _ := social.LFGEnqueue(wA, "Dps", 2, 2, 10, false, true, 0, 0); leader != "" {
		t.Fatalf("same-room co-queuer must not be absorbed by the hub, joined %q", leader)
	}
	social.LFGLeave("Tank")
	if _, l := social.LFGGroup("Healer"); l != "" {
		t.Fatal("leader leaving must dissolve the group")
	}
}

// ---- friends and presence ----

func TestFriendRequestNeedsAcceptanceAndDeclineDropsIt(t *testing.T) {
	store := progression.NewMemoryStore()
	s := newTestSocialHub(t, store)
	online(s, "Aster", "Bram", "Corin")
	if _, accepted, err := s.RequestFriend("Aster", "Bram", "一起下本"); err != nil || accepted {
		t.Fatalf("request = accepted %v, %v", accepted, err)
	}
	if friends, _, _ := s.FriendState("Aster"); len(friends) != 0 {
		t.Fatalf("a request is not a friendship yet, got %v", friends)
	}
	_, _, reqs := s.FriendState("Bram")
	if len(reqs) != 1 || reqs[0].Name != "Aster" || reqs[0].Message != "一起下本" {
		t.Fatalf("Bram's requests = %+v", reqs)
	}
	if err := s.RespondFriendRequest("Bram", "Aster", true); err != nil {
		t.Fatal(err)
	}
	if a, _, _ := s.FriendState("Aster"); len(a) != 1 || a[0] != "Bram" {
		t.Fatalf("Aster's friends after accept = %v", a)
	}
	if b, _, _ := s.FriendState("Bram"); len(b) != 1 || b[0] != "Aster" {
		t.Fatalf("Bram's friends after accept = %v", b)
	}
	// Decline drops the request without a friendship.
	if _, _, err := s.RequestFriend("Corin", "Aster", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.RespondFriendRequest("Aster", "Corin", false); err != nil {
		t.Fatal(err)
	}
	if a, _, reqs := s.FriendState("Aster"); len(a) != 1 || len(reqs) != 0 {
		t.Fatalf("after decline Aster has friends %v and requests %+v", a, reqs)
	}
	if err := s.RespondFriendRequest("Aster", "Corin", true); err == nil {
		t.Fatal("a declined request cannot be accepted later")
	}
	// The friend list persists.
	s.Flush()
	r := newTestSocialHub(t, store)
	if a, _, _ := r.FriendState("Aster"); len(a) != 1 || a[0] != "Bram" {
		t.Fatalf("friends after restart = %v", a)
	}
}

func TestFriendListHoldsOneHundredFriends(t *testing.T) {
	s := newTestSocialHub(t, nil)
	online(s, "Popular")
	for i := range progression.MaxFriends {
		name := fmt.Sprintf("Fan%03d", i)
		online(s, name)
		if _, _, err := s.RequestFriend(name, "Popular", ""); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if err := s.RespondFriendRequest("Popular", name, true); err != nil {
			t.Fatalf("accept %d: %v", i, err)
		}
	}
	if friends, _, _ := s.FriendState("Popular"); len(friends) != 100 {
		t.Fatalf("friend count = %d, want 100", len(friends))
	}
	online(s, "OneTooMany")
	if _, _, err := s.RequestFriend("Popular", "OneTooMany", ""); err == nil {
		t.Fatal("the 101st friend must be refused")
	}
}

// Friends see each other's online state, zone and level from any room; the client gets the full 100-friend list in pages.
func TestFriendPresenceAcrossRoomsAndPages(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 811, store, hub)
	w2 := newSharedWorld(t, 812, store, hub)
	w1.SetRoomTag("room-1")
	w2.SetRoomTag("room-2")
	if err := w1.AddPlayer(1, "Aster", 0); err != nil {
		t.Fatal(err)
	}
	if err := w2.AddPlayer(2, "Bram", 1); err != nil {
		t.Fatal(err)
	}
	social := hub.Social()
	if _, _, err := social.RequestFriend("Aster", "Bram", ""); err != nil {
		t.Fatal(err)
	}
	if err := social.RespondFriendRequest("Bram", "Aster", true); err != nil {
		t.Fatal(err)
	}
	w2.players[2].profile.Level = 23
	stepSecond(w1)
	stepSecond(w2)
	pres := social.PresenceOf("Bram")
	if !pres.Online || pres.Level != 23 || pres.Zone == "" || pres.Zone == "离线" || pres.RoomTag != "room-2" {
		t.Fatalf("Bram's presence seen from room 1 = %+v", pres)
	}
	page := w1.friendPageView(w1.players[1])
	if page.Total != 1 || len(page.Rows) != 1 || !page.Rows[0].Online || page.Rows[0].Level != 23 || page.Rows[0].Zone != pres.Zone {
		t.Fatalf("friend page = %+v", page)
	}
	w2.RemovePlayer(2)
	stepSecond(w1)
	if pres := social.PresenceOf("Bram"); pres.Online || pres.Zone != "离线" || pres.Level != 23 {
		t.Fatalf("offline presence = %+v, want offline with the last level", pres)
	}
	if page := w1.friendPageView(w1.players[1]); page.Rows[0].Online {
		t.Fatal("the friend page must show the friend offline")
	}

	// 100 friends come in pages of protocol.MaxFriendPageRows.
	prof := w1.players[1].profile
	for i := len(prof.Friends); i < progression.MaxFriends; i++ {
		prof.Friends = append(prof.Friends, progression.FriendRecord{Name: fmt.Sprintf("Pal%03d", i)})
	}
	w1.players[1].soc.friendPage = 3
	page = w1.friendPageView(w1.players[1])
	if page.Page != 3 || page.Total != 100 || len(page.Rows) != protocol.MaxFriendPageRows || page.Rows[0].Name != prof.Friends[75].Name {
		t.Fatalf("last friend page = page %d total %d rows %d first %q", page.Page, page.Total, len(page.Rows), page.Rows[0].Name)
	}
	if raw := protocol.AppendFriendPage(nil, page); len(raw) > protocol.MaxExtBytes/2 {
		t.Fatalf("a friend page takes %d bytes, too much of the shared extension block", len(raw))
	}
}

// ---- blocking ----

func newBlockTestWorld(t *testing.T) (*World, *playerState, *playerState) {
	t.Helper()
	w := newSharedWorld(t, 821, progression.NewMemoryStore(), NewLiveOpsHub())
	w.SetFillBots(false)
	if err := w.AddPlayer(1, "Aster", 0); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(2, "Bram", 1); err != nil {
		t.Fatal(err)
	}
	stepSecond(w)
	_ = w.DrainDirectChats()
	return w, w.players[1], w.players[2]
}

func TestBlockStopsWhispersInvitesTradesDuelsAndMail(t *testing.T) {
	w, amber, bennett := newBlockTestWorld(t)
	social := w.social()
	amber.profile.Gold = 1000
	bennett.profile.Gold = 1000
	if reply, _ := w.handleSocialChat(amber, "/block Bram", "/block bennett"); !strings.Contains(reply, "已屏蔽") {
		t.Fatalf("/block reply = %q", reply)
	}
	if !social.IsBlocked("Aster", "Bram") || !social.Blocked("Bram", "Aster") {
		t.Fatal("the block must be recorded")
	}
	stepSecond(w)
	// Whispers, both ways, both syntaxes.
	for _, c := range []struct {
		from netplay.PeerID
		line string
	}{{2, "/w Aster hi"}, {2, "@Aster hi"}, {1, "/w Bram hi"}} {
		out, _ := w.HandleChat(c.from, protocol.ChatMessage{Text: c.line})
		replies := chatsTo(w, c.from)
		if out.Channel == protocol.ChatChannelWhisper && !out.System {
			t.Fatalf("%q was routed despite the block: %+v", c.line, out)
		}
		if !strings.Contains(out.Text, "屏蔽") && !containsText(replies, "屏蔽") {
			t.Fatalf("%q must be refused with the block reason, got %+v / %v", c.line, out, replies)
		}
		stepSecond(w)
	}
	// Party invites.
	if _, err := social.InviteToParty("Bram", "Aster"); !errors.Is(err, errBlocked) {
		t.Fatalf("party invite = %v, want errBlocked", err)
	}
	// Guild invites.
	bennett.profile.Gold = progression.GuildCreateGoldCost
	if _, err := social.RegisterGuild("Bram", "风起旅团", "FQ", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := social.InviteToGuild("Bram", "Aster"); !errors.Is(err, errBlocked) {
		t.Fatalf("guild invite = %v, want errBlocked", err)
	}
	// Friend requests.
	if _, _, err := social.RequestFriend("Bram", "Aster", ""); !errors.Is(err, errBlocked) {
		t.Fatalf("friend request = %v, want errBlocked", err)
	}
	// Trades, by command and by chat.
	w.ApplyCommand(2, protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActOpenPartnerBase + uint8(len(CrossRealmTraders))})
	if bennett.trade != nil && bennett.trade.active || amber.trade != nil && amber.trade.active {
		t.Fatal("a trade must not open between blocked players")
	}
	if out, _ := w.HandleChat(2, protocol.ChatMessage{Text: "/trade Aster"}); !hasReason(out.Text, protocol.ReasonDomainTrade, protocol.TradeFailBlocked) {
		t.Fatalf("/trade = %+v, want the block refusal", out)
	}
	stepSecond(w)
	// Duels, by chat and by the PvP panel.
	if out, _ := w.HandleChat(2, protocol.ChatMessage{Text: "/duel Aster"}); !strings.Contains(out.Text, "屏蔽") {
		t.Fatalf("/duel = %+v, want the block refusal", out)
	}
	if amber.soc.duelFrom != 0 {
		t.Fatal("no duel challenge may reach a blocker")
	}
	stepSecond(w)
	// Mail.
	if out, _ := w.HandleChat(2, protocol.ChatMessage{Text: "/mail Aster 5"}); !strings.Contains(out.Text, "屏蔽") {
		t.Fatalf("/mail = %+v, want the block refusal", out)
	}
	if bennett.profile.Gold != 1000-progression.GuildCreateGoldCost+progression.GuildCreateGoldCost && bennett.profile.Gold != progression.GuildCreateGoldCost {
		t.Fatalf("a refused letter must not cost postage, gold = %d", bennett.profile.Gold)
	}
	// Unblocking restores whispers.
	stepSecond(w)
	if reply, _ := w.handleSocialChat(amber, "/unblock Bram", "/unblock bennett"); !strings.Contains(reply, "取消屏蔽") {
		t.Fatalf("/unblock reply = %q", reply)
	}
	if out, _ := w.HandleChat(2, protocol.ChatMessage{Text: "/w Aster hello again"}); out.System || out.Target != "Aster" {
		t.Fatalf("whisper after unblock = %+v", out)
	}
}

func TestBlockListPersistsAndSyncsFriendFlags(t *testing.T) {
	store := progression.NewMemoryStore()
	s := newTestSocialHub(t, store)
	online(s, "Aster", "Bram", "Corin")
	if _, _, err := s.RequestFriend("Aster", "Bram", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.RespondFriendRequest("Bram", "Aster", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Block("Aster", "Bram"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Block("Aster", "Corin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Block("Aster", "Aster"); err == nil {
		t.Fatal("blocking yourself must fail")
	}
	s.Flush()
	r := newTestSocialHub(t, store)
	if got := r.BlockList("Aster"); len(got) != 2 {
		t.Fatalf("block list after restart = %v", got)
	}
	if !r.IsBlocked("Aster", "Bram") || r.IsBlocked("Bram", "Aster") {
		t.Fatal("the block direction must survive the restart")
	}
	// A blocked friend stays listed, flagged as blocked.
	prof := &progression.Profile{Friends: []progression.FriendRecord{{Name: "Bram", GiftPending: true}}}
	if !prof.SyncFriendBlocks(func(n string) bool { return r.IsBlocked("Aster", n) }) || !prof.Friends[0].Blocked || prof.Friends[0].GiftPending {
		t.Fatalf("friend flags = %+v", prof.Friends[0])
	}
}

// ---- parties ----

func TestPartyInviteAcceptDeclineKickAndLeaderTransfer(t *testing.T) {
	s := newTestSocialHub(t, nil)
	online(s, "Lead", "Mate", "Shy", "Late")
	if _, err := s.InviteToParty("Lead", "Shy"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RespondPartyInvite("Shy", 0, 10, false); err != nil {
		t.Fatal(err)
	}
	if s.PartyLeaderName("Shy") != "" {
		t.Fatal("a declined invite must not join the party")
	}
	if _, err := s.InviteToParty("Lead", "Mate"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RespondPartyInvite("Mate", 1, 10, true); err != nil {
		t.Fatal(err)
	}
	if s.PartyLeaderName("Mate") != "Lead" || s.PartyLeaderName("Lead") != "Lead" {
		t.Fatal("accepting must join the leader's party")
	}
	if _, err := s.InviteToParty("Mate", "Late"); err == nil {
		t.Fatal("only the leader may invite")
	}
	if err := s.TransferPartyLeader("Mate", "Lead"); err == nil {
		t.Fatal("only the leader may hand leadership over")
	}
	if err := s.TransferPartyLeader("Lead", "Mate"); err != nil {
		t.Fatal(err)
	}
	if s.PartyLeaderName("Lead") != "Mate" || s.PartyLeaderName("Mate") != "Mate" {
		t.Fatalf("leaders after transfer: Lead->%q Mate->%q", s.PartyLeaderName("Lead"), s.PartyLeaderName("Mate"))
	}
	if mates := s.PartyMates("Mate"); len(mates) != 1 || mates[0].Name != "Lead" {
		t.Fatalf("new leader's mates = %+v", mates)
	}
	s.KickFromParty("Lead", "Mate") // the old leader can no longer kick
	if s.PartyLeaderName("Mate") != "Mate" {
		t.Fatal("a non-leader kick must do nothing")
	}
	s.KickFromParty("Mate", "Lead")
	if s.PartyLeaderName("Lead") != "" {
		t.Fatal("the leader's kick must remove the member")
	}
}

func TestPartyAndRaidCaps(t *testing.T) {
	s := newTestSocialHub(t, nil)
	online(s, "Lead")
	join := func(name string) error {
		online(s, name)
		if _, err := s.InviteToParty("Lead", name); err != nil {
			return err
		}
		_, err := s.RespondPartyInvite(name, 2, 10, true)
		return err
	}
	for i := range 4 {
		if err := join(fmt.Sprintf("P%d", i)); err != nil {
			t.Fatalf("member %d: %v", i, err)
		}
	}
	if err := join("Sixth"); err == nil {
		t.Fatal("a 5-player party must refuse a sixth player")
	}
	if err := s.SetPartyRaid("P0", true); err == nil {
		t.Fatal("only the leader may convert to a raid group")
	}
	if err := s.SetPartyRaid("Lead", true); err != nil {
		t.Fatal(err)
	}
	for i := 4; i < 9; i++ {
		if err := join(fmt.Sprintf("P%d", i)); err != nil {
			t.Fatalf("raid member %d: %v", i, err)
		}
	}
	if err := join("Eleventh"); err == nil {
		t.Fatal("a 10-player raid group must refuse an eleventh player")
	}
	if d, ok := s.PartyDetail("P3"); !ok || !d.Raid || d.Cap != 10 || len(d.Members) != 10 || d.Members[0].Name != "Lead" {
		t.Fatalf("raid detail = %+v", d)
	}
	if err := s.SetPartyRaid("Lead", false); err == nil {
		t.Fatal("a 10-player group cannot turn back into a 5-player party")
	}
}

func TestPartyReadyCheckCollectsAnswersAndTimesOut(t *testing.T) {
	s := newTestSocialHub(t, nil)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	online(s, "Lead", "A", "B")
	for _, n := range []string{"A", "B"} {
		if _, err := s.InviteToParty("Lead", n); err != nil {
			t.Fatal(err)
		}
		if _, err := s.RespondPartyInvite(n, 0, 10, true); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.TakeChats("A")
	if _, err := s.StartPartyReadyCheck("A"); err == nil {
		t.Fatal("only the leader may start a ready check")
	}
	waiting, err := s.StartPartyReadyCheck("Lead")
	if err != nil || waiting != 2 {
		t.Fatalf("ready check = %d, %v", waiting, err)
	}
	if !containsMsg(s.TakeChats("A"), "就位确认") {
		t.Fatal("members must be asked to answer")
	}
	for _, m := range s.PartyMates("A") {
		if m.Name == "B" && m.Ready || m.Name == "Lead" && !m.Ready {
			t.Fatalf("the mirror must show the leader ready and unanswered members not ready, got %+v", m)
		}
	}
	if err := s.AnswerPartyReadyCheck("A", true); err != nil {
		t.Fatal(err)
	}
	d, _ := s.PartyDetail("Lead")
	if d.ReadyLeft != 30 || d.Members[0].Ready != protocol.ReadyYes || d.Members[1].Ready != protocol.ReadyYes || d.Members[2].Ready != protocol.ReadyUnknown {
		t.Fatalf("detail during the check = %+v", d)
	}
	now = now.Add(31 * time.Second)
	s.StepParties()
	if d, _ := s.PartyDetail("Lead"); d.ReadyLeft != 0 {
		t.Fatal("the check must end after 30 s")
	}
	if !containsMsg(s.TakeChats("Lead"), "未响应 B") {
		t.Fatal("the result must name the member who never answered")
	}
	// Everyone answering ends the check at once.
	if _, err := s.StartPartyReadyCheck("Lead"); err != nil {
		t.Fatal(err)
	}
	_ = s.AnswerPartyReadyCheck("A", true)
	_ = s.AnswerPartyReadyCheck("B", true)
	if d, _ := s.PartyDetail("Lead"); d.ReadyLeft != 0 {
		t.Fatal("a fully answered check must end")
	}
	if !containsMsg(s.TakeChats("B"), "全员就位") {
		t.Fatal("the all-ready result must be announced")
	}
}

func containsMsg(msgs []protocol.ChatMessage, sub string) bool {
	for _, m := range msgs {
		if strings.Contains(m.Text, sub) {
			return true
		}
	}
	return false
}

func TestReadyCheckAndRollThroughChat(t *testing.T) {
	w, amber, _ := newBlockTestWorld(t)
	social := w.social()
	if _, err := social.InviteToParty("Aster", "Bram"); err != nil {
		t.Fatal(err)
	}
	w.HandleChat(2, protocol.ChatMessage{Text: "/accept"})
	stepSecond(w)
	if out, _ := w.HandleChat(1, protocol.ChatMessage{Text: "/readycheck"}); !strings.Contains(rendered(out.Text), "等待 1 名") {
		t.Fatalf("/readycheck = %+v", out)
	}
	if out, _ := w.HandleChat(2, protocol.ChatMessage{Text: "/ready"}); !isPrivateTo(out, "Bram") {
		t.Fatalf("/ready answer = %+v, want a private confirmation", out)
	}
	if d, _ := social.PartyDetail("Aster"); d.ReadyLeft != 0 {
		t.Fatal("the last answer must end the check")
	}
	out, _ := w.HandleChat(2, protocol.ChatMessage{Text: "/roll 50"})
	if out.Channel != protocol.ChatChannelParty || !strings.Contains(rendered(out.Text), "掷出") || !strings.Contains(rendered(out.Text), "（1-50）") {
		t.Fatalf("/roll = %+v", out)
	}
	_ = amber
}

func TestPartySurvivesRoomTransferAndShortDisconnects(t *testing.T) {
	s := newTestSocialHub(t, nil)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	w1, w2 := &World{}, &World{}
	s.SetOnline(w1, 1, Presence{Name: "Lead"}, progression.LeaderboardScores{})
	s.SetOnline(w1, 2, Presence{Name: "Mate"}, progression.LeaderboardScores{})
	s.SetOnline(w1, 3, Presence{Name: "Third"}, progression.LeaderboardScores{})
	s.SetOnline(w1, 4, Presence{Name: "Fourth"}, progression.LeaderboardScores{})
	for _, n := range []string{"Mate", "Third", "Fourth"} {
		if _, err := s.InviteToParty("Lead", n); err != nil {
			t.Fatal(err)
		}
		if _, err := s.RespondPartyInvite(n, 0, 10, true); err != nil {
			t.Fatal(err)
		}
	}
	// A room transfer registers the new room first; the old room's leave changes nothing.
	s.SetOnline(w2, 2, Presence{Name: "Mate"}, progression.LeaderboardScores{})
	s.SetOffline(w1, "Mate")
	now = now.Add(10 * time.Minute)
	s.StepParties()
	if s.PartyLeaderName("Mate") != "Lead" {
		t.Fatal("a room transfer must keep the member in the party")
	}
	// A reconnect within 5 minutes keeps the slot.
	s.SetOffline(w2, "Mate")
	now = now.Add(4 * time.Minute)
	s.StepParties()
	s.SetOnline(w1, 2, Presence{Name: "Mate"}, progression.LeaderboardScores{})
	now = now.Add(2 * time.Minute)
	s.StepParties()
	if s.PartyLeaderName("Mate") != "Lead" {
		t.Fatal("reconnecting within 5 minutes must keep the party slot")
	}
	// Staying away longer than 5 minutes leaves the party.
	s.SetOffline(w1, "Third")
	now = now.Add(5*time.Minute + time.Second)
	s.StepParties()
	if s.PartyLeaderName("Third") != "" {
		t.Fatal("a member offline for over 5 minutes must leave the party")
	}
	// A leader who stays away hands the party to an online member.
	s.SetOffline(w1, "Lead")
	now = now.Add(6 * time.Minute)
	s.StepParties()
	if l := s.PartyLeaderName("Mate"); l == "" || l == "Lead" || s.PartyLeaderName("Fourth") != l || s.PartyLeaderName("Lead") != "" {
		t.Fatalf("leadership after the leader timed out: Mate->%q Fourth->%q Lead->%q", l, s.PartyLeaderName("Fourth"), s.PartyLeaderName("Lead"))
	}
}

func TestPartyRegistryReloadGivesMembersTheReconnectGrace(t *testing.T) {
	store := progression.NewMemoryStore()
	s := newTestSocialHub(t, store)
	online(s, "Lead", "Mate")
	if _, err := s.InviteToParty("Lead", "Mate"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RespondPartyInvite("Mate", 0, 10, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPartyRaid("Lead", true); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	now := time.Now()
	r := newSocialHub()
	r.SetClock(func() time.Time { return now })
	if err := r.Attach(store); err != nil {
		t.Fatal(err)
	}
	if r.PartyLeaderName("Mate") != "Lead" || !r.PartyIsRaid("Lead") {
		t.Fatal("the party and its raid mode must survive a restart")
	}
	r.SetOnline(nil, 1, Presence{Name: "Lead"}, progression.LeaderboardScores{})
	now = now.Add(5*time.Minute + time.Second)
	r.StepParties()
	if r.PartyLeaderName("Mate") != "" || r.PartyLeaderName("Lead") != "" {
		t.Fatal("a member who never came back after the restart must leave (and the then empty party disband)")
	}
}

// ---- guilds through the hub ----

func guildHub(t *testing.T) *SocialHub {
	t.Helper()
	s := newTestSocialHub(t, progression.NewMemoryStore())
	online(s, "Leader", "Officer", "Elite", "Member", "Initiate", "Recruit")
	if _, err := s.RegisterGuild("Leader", "星辰旅团", "STAR", nil); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Officer", "Elite", "Member", "Initiate"} {
		if _, err := s.JoinGuildByName(n, "星辰旅团"); err != nil {
			t.Fatal(err)
		}
	}
	s.mu.Lock()
	g := s.guilds[progression.CanonicalName("星辰旅团")]
	for i := range g.Members {
		switch g.Members[i].Name {
		case "Officer":
			g.Members[i].Rank = progression.GuildRankOfficer
		case "Elite":
			g.Members[i].Rank = progression.GuildRankElite
		case "Member":
			g.Members[i].Rank = progression.GuildRankMember
		}
	}
	s.mu.Unlock()
	return s
}

func guildIndex(s *SocialHub, name string) int {
	g, _, _ := s.GuildOf("Leader")
	return g.Member(progression.CanonicalName(name))
}

func TestGuildPermissionChecksThroughTheHub(t *testing.T) {
	s := guildHub(t)
	// Invite: Elite and up by default.
	if _, err := s.InviteToGuild("Member", "Recruit"); err == nil {
		t.Fatal("a Member must not invite")
	}
	if _, err := s.InviteToGuild("Elite", "Recruit"); err != nil {
		t.Fatalf("an Elite may invite: %v", err)
	}
	// MOTD: Officer and up.
	if err := s.SetGuildNotice("Elite", "hi"); err == nil {
		t.Fatal("an Elite must not edit the MOTD")
	}
	if err := s.SetGuildNotice("Officer", "周五团本 傻逼勿扰"); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GuildOf("Leader"); g.Notice != "周五团本 **勿扰" {
		t.Fatalf("MOTD = %q, want it set and masked", g.Notice)
	}
	// Promote: Officer and up, only below the actor's rank.
	if _, _, err := s.SetGuildMemberRank("Elite", guildIndex(s, "Initiate"), true); err == nil {
		t.Fatal("an Elite must not promote")
	}
	if _, rank, err := s.SetGuildMemberRank("Officer", guildIndex(s, "Initiate"), true); err != nil || rank != progression.GuildRankMember {
		t.Fatalf("officer promote = %d, %v", rank, err)
	}
	if _, _, err := s.SetGuildMemberRank("Officer", guildIndex(s, "Elite"), true); err == nil {
		t.Fatal("an Officer must not raise someone to its own rank")
	}
	// Kick: Officer and up, only lower ranks.
	if _, err := s.KickGuildMember("Elite", guildIndex(s, "Initiate")); err == nil {
		t.Fatal("an Elite must not kick")
	}
	if _, err := s.KickGuildMember("Officer", guildIndex(s, "Leader")); err == nil {
		t.Fatal("an Officer must not kick the leader")
	}
	if _, err := s.KickGuildMember("Officer", guildIndex(s, "Initiate")); err != nil {
		t.Fatal(err)
	}
	// Configured permissions apply: give Members the invite right, take the Officers' kick right.
	if err := s.SetGuildRankPerm("Officer", progression.GuildRankMember, progression.GuildRankPerm{Flags: progression.GuildPermInvite}); err == nil {
		t.Fatal("only the leader configures ranks")
	}
	if err := s.SetGuildRankPerm("Leader", progression.GuildRankMember, progression.GuildRankPerm{Flags: progression.GuildPermInvite}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGuildRankPerm("Leader", progression.GuildRankOfficer, progression.GuildRankPerm{Flags: progression.GuildPermInvite | progression.GuildPermPromote | progression.GuildPermEditMOTD}); err != nil {
		t.Fatal(err)
	}
	online(s, "Recruit2")
	if _, err := s.InviteToGuild("Member", "Recruit2"); err != nil {
		t.Fatalf("a Member with the invite right may invite: %v", err)
	}
	if _, err := s.KickGuildMember("Officer", guildIndex(s, "Member")); err == nil {
		t.Fatal("an Officer without the kick right must not kick")
	}
}

func TestGuildBankThroughTheHubEnforcesTheDailyLimit(t *testing.T) {
	s := guildHub(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	wallet := map[string]int{"Leader": 5000, "Member": 0}
	pay := func(name string, amount uint32) func() error {
		return func() error {
			if wallet[name] < int(amount) {
				return fmt.Errorf("金币不足")
			}
			wallet[name] -= int(amount)
			return nil
		}
	}
	credit := func(name string, amount uint32) func() error {
		return func() error { wallet[name] += int(amount); return nil }
	}
	if err := s.GuildBankDepositGold("Leader", 2000, pay("Leader", 2000)); err != nil {
		t.Fatal(err)
	}
	if err := s.GuildBankDepositGold("Member", 10, pay("Member", 10)); err == nil {
		t.Fatal("a deposit the member cannot pay must fail")
	}
	if err := s.GuildBankWithdrawGold("Member", 50, credit("Member", 50)); err != nil {
		t.Fatal(err)
	}
	if err := s.GuildBankWithdrawGold("Member", 1, credit("Member", 1)); !errors.Is(err, progression.ErrGuildWithdrawLimit) {
		t.Fatalf("over the limit = %v", err)
	}
	if err := s.GuildBankWithdrawGold("Initiate", 1, credit("Initiate", 1)); !errors.Is(err, progression.ErrGuildPermission) {
		t.Fatalf("initiate = %v", err)
	}
	// A failing credit leaves the bank untouched.
	if err := s.GuildBankWithdrawGold("Leader", 100, func() error { return fmt.Errorf("携带金币已达上限") }); err == nil {
		t.Fatal("a refused credit must fail the withdrawal")
	}
	g, _, _ := s.GuildOf("Leader")
	if g.BankGold != 1950 || wallet["Member"] != 50 || wallet["Leader"] != 3000 {
		t.Fatalf("bank %d, member %d, leader %d", g.BankGold, wallet["Member"], wallet["Leader"])
	}
	now = now.Add(24 * time.Hour)
	if err := s.GuildBankWithdrawGold("Member", 50, credit("Member", 50)); err != nil {
		t.Fatalf("the limit must reset the next day: %v", err)
	}
	if g, _, _ := s.GuildOf("Leader"); len(g.BankLog) != 3 {
		t.Fatalf("bank log = %+v, want 3 entries", g.BankLog)
	}
	// Disband needs an empty bank; transfer, then the old leader may leave.
	if _, err := s.DisbandGuild("Leader"); err == nil {
		t.Fatal("disbanding with gold in the bank must fail")
	}
	if _, err := s.LeaveGuild("Leader"); !errors.Is(err, errLeaderMustTransfer) {
		t.Fatalf("leader leave = %v", err)
	}
	if _, err := s.TransferGuildLeader("Officer", "Member"); err == nil {
		t.Fatal("only the leader may transfer leadership")
	}
	if _, err := s.TransferGuildLeader("Leader", "Officer"); err != nil {
		t.Fatal(err)
	}
	if _, rank, _ := s.GuildOf("Officer"); rank != progression.GuildRankLeader {
		t.Fatal("the named member must lead")
	}
	if _, err := s.LeaveGuild("Leader"); err != nil {
		t.Fatalf("the former leader may leave: %v", err)
	}
}

func TestGuildBankAndRanksPersist(t *testing.T) {
	store := progression.NewMemoryStore()
	s := newTestSocialHub(t, store)
	online(s, "Leader")
	if _, err := s.RegisterGuild("Leader", "Night Watch", "NW", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.GuildBankDepositGold("Leader", 700, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGuildRankPerm("Leader", progression.GuildRankMember, progression.GuildRankPerm{Flags: progression.GuildPermBankWithdraw, GoldPerDay: 77}); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	r := newTestSocialHub(t, store)
	g, rank, ok := r.GuildOf("Leader")
	if !ok || rank != progression.GuildRankLeader || g.BankGold != 700 || len(g.BankLog) != 1 || g.RankPerm(progression.GuildRankMember).GoldPerDay != 77 {
		t.Fatalf("guild after restart = %+v rank %d ok %v", g, rank, ok)
	}
}

func TestGuildNamesAreFilteredAndUnique(t *testing.T) {
	s := newTestSocialHub(t, nil)
	online(s, "A1x", "B2x", "C3x", "D4x")
	if _, err := s.RegisterGuild("A1x", "Night Watch", "NW", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterGuild("B2x", "NIGHT WATCH", "NW2", nil); err == nil {
		t.Fatal("a name differing only by case must be refused")
	}
	if _, err := s.RegisterGuild("B2x", "Nlght Watch", "NW2", nil); err == nil {
		t.Fatal("a name differing only by look-alike characters must be refused")
	}
	if _, err := s.RegisterGuild("C3x", "Fuck Squad", "FS", nil); err == nil {
		t.Fatal("a profane guild name must be refused")
	}
	if _, err := s.RegisterGuild("D4x", "GM Team", "GMT", nil); err == nil {
		t.Fatal("a reserved guild name must be refused")
	}
	charged := false
	if _, err := s.RegisterGuild("B2x", "Dawn Patrol", "DP", func() error { charged = true; return nil }); err != nil || !charged {
		t.Fatalf("a valid guild must be founded for its gold cost: %v charged=%v", err, charged)
	}
}

// ---- leaderboards ----

func TestLeaderboardsOrderTiesPagesAndPersist(t *testing.T) {
	store := progression.NewMemoryStore()
	save := func(name string, level int, rating uint16, mythicSec float32) {
		snap := progression.ProfileSnapshot{Name: name, Level: level}
		snap.Realm.ArenaRating = rating
		if mythicSec > 0 {
			snap.DungeonBestSec = map[string]float32{fmt.Sprintf("spire:%d", data.DiffAscent): mythicSec}
		}
		if err := store.Save(snap); err != nil {
			t.Fatal(err)
		}
	}
	save("Alpha", 30, 1500, 600)
	save("Bravo", 30, 1700, 540)
	save("Charlie", 25, 1700, 0)
	save("Delta", 40, 1400, 720)
	for i := range 120 {
		save(fmt.Sprintf("Filler%03d", i), 5, 1000, 0)
	}
	save("Founder", 1, 0, 0)
	s := newTestSocialHub(t, store)
	s.SetDungeons([]string{"spire", "frost", "astral"}, []string{"Spire", "Frost", "Astral"})
	online(s, "Founder")
	if _, err := s.RegisterGuild("Founder", "Dawn Patrol", "DP", nil); err != nil {
		t.Fatal(err)
	}
	s.RefreshLeaderboardsNow()

	lv := s.LeaderboardPage("Charlie", progression.BoardLevel, 0)
	if lv.Total != 125 || len(lv.Rows) != protocol.MaxBoardPageRows {
		t.Fatalf("level board total %d rows %d", lv.Total, len(lv.Rows))
	}
	if lv.Rows[0].Name != "Delta" || lv.Rows[0].Rank != 1 {
		t.Fatalf("level #1 = %+v", lv.Rows[0])
	}
	// Ties share a rank (competition ranking: 1, 2, 2, 4) and are ordered by name.
	if lv.Rows[1].Name != "Alpha" || lv.Rows[1].Rank != 2 || lv.Rows[2].Name != "Bravo" || lv.Rows[2].Rank != 2 || lv.Rows[3].Name != "Charlie" || lv.Rows[3].Rank != 4 {
		t.Fatalf("tie ranks = %+v", lv.Rows[:4])
	}
	if lv.OwnRank != 4 || lv.OwnScore != 25 {
		t.Fatalf("own rank %d score %d, want 4 and 25", lv.OwnRank, lv.OwnScore)
	}
	// Only the top 100 are ranked; page 3 ends the board.
	last := s.LeaderboardPage("Filler119", progression.BoardLevel, 3)
	if len(last.Rows) != 25 || last.Rows[24].Rank > 100 {
		t.Fatalf("last page = %d rows, last rank %d", len(last.Rows), last.Rows[len(last.Rows)-1].Rank)
	}
	if beyond := s.LeaderboardPage("Filler119", progression.BoardLevel, 4); len(beyond.Rows) != 0 && beyond.Page != 3 {
		t.Fatalf("pages past the top 100 must be empty or clamp, got page %d with %d rows", beyond.Page, len(beyond.Rows))
	}
	pvp := s.LeaderboardPage("Alpha", progression.BoardPvPRating, 0)
	if pvp.Rows[0].Rank != 1 || pvp.Rows[1].Rank != 1 || pvp.Rows[0].Name != "Bravo" || pvp.Rows[1].Name != "Charlie" || pvp.Rows[2].Rank != 3 {
		t.Fatalf("pvp board = %+v", pvp.Rows[:3])
	}
	// Mythic Ascent best time: faster is better, players without a clear are not ranked.
	mt := s.LeaderboardPage("Delta", progression.BoardMythicTime0, 0)
	if mt.Total != 3 || mt.Rows[0].Name != "Bravo" || mt.Rows[0].Score != 540 || mt.Rows[2].Name != "Delta" || mt.OwnRank != 3 || mt.OwnScore != 720 {
		t.Fatalf("mythic time board = %+v", mt)
	}
	// Guild level board.
	gb := s.LeaderboardPage("Founder", progression.BoardGuildLevel, 0)
	if gb.Total != 1 || gb.Rows[0].Name != "Dawn Patrol" || gb.Rows[0].Score != 1 || gb.OwnRank != 1 {
		t.Fatalf("guild board = %+v", gb)
	}

	// The boards persist across a restart: a new hub on the same store ranks the same way.
	s.Flush()
	r := newTestSocialHub(t, store)
	r.SetDungeons([]string{"spire", "frost", "astral"}, []string{"Spire", "Frost", "Astral"})
	r.RefreshLeaderboardsNow()
	again := r.LeaderboardPage("Charlie", progression.BoardLevel, 0)
	if again.OwnRank != lv.OwnRank || again.Rows[0].Name != "Delta" || again.Total != lv.Total {
		t.Fatalf("level board after restart = %+v", again)
	}
	if gb := r.LeaderboardPage("Founder", progression.BoardGuildLevel, 0); gb.OwnRank != 1 {
		t.Fatalf("guild board after restart = %+v", gb)
	}
}

// A live score change shows up on the next refresh, at most leaderboardRefreshInterval (60 s) later.
func TestLeaderboardsRefreshWithinSixtySeconds(t *testing.T) {
	if leaderboardRefreshInterval > 60*time.Second {
		t.Fatalf("refresh interval %v is over 60 s", leaderboardRefreshInterval)
	}
	s := newTestSocialHub(t, progression.NewMemoryStore())
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	s.SetOnline(nil, 1, Presence{Name: "Climber", Level: 10}, progression.LeaderboardScores{Level: 10})
	s.SetOnline(nil, 2, Presence{Name: "Rival", Level: 20}, progression.LeaderboardScores{Level: 20})
	s.RefreshLeaderboardsNow()
	if p := s.LeaderboardPage("Climber", progression.BoardLevel, 0); p.OwnRank != 2 {
		t.Fatalf("initial rank %d", p.OwnRank)
	}
	s.SetOnline(nil, 1, Presence{Name: "Climber", Level: 30}, progression.LeaderboardScores{Level: 30})
	now = now.Add(30 * time.Second)
	s.MaybeRefreshLeaderboards()
	now = now.Add(31 * time.Second)
	s.MaybeRefreshLeaderboards()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if p := s.LeaderboardPage("Climber", progression.BoardLevel, 0); p.OwnRank == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the new level must be ranked within 60 s")
}
