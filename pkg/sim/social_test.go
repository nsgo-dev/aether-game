package sim

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
			out = append(out, c.Msg.Text)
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
	hub.Social().SetClock(func() time.Time { return now })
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
	if m, ok := buyer.profile.MailAt(0); !ok || m.ItemID != "health-potion" {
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
	now = now.Add(25 * time.Hour)
	stepSecond(w2)
	if _, still := social.auctions[manaID]; still {
		t.Fatal("expired listing must settle")
	}
	got := false
	for _, m := range buyer.profile.Economy.Mails {
		if m.ItemID == "mana-potion" {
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
	now = now.Add(25 * time.Hour)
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
		if m.ItemID == "elixir-fury" {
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
	now = now.Add(24 * time.Hour)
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
