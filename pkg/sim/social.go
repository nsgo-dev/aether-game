package sim

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// DirectChat is a chat line for one peer only (whispers, guild chat, private command replies), drained by the server with DrainDirectChats.
type DirectChat struct {
	Peer netplay.PeerID
	Msg  protocol.ChatMessage
}

// worldSocial is a World's share of the MMO layer.
type worldSocial struct {
	roomTag        string
	chats          []DirectChat
	fights         []*pvpFight
	nextPracticeID int
}

// playerSocial is one player's sync state with the SocialHub.
type playerSocial struct {
	ver      uint64
	synced   bool
	ahPage   int
	ahPages  int
	ahIDs    []uint32
	duelFrom netplay.PeerID
	fight    *pvpFight
	// partyMirror lists the canonical names of the registry party mates last mirrored into the profile, so a mate who left is removed on the next sync.
	partyMirror []string
}

// SetRoomTag records the server room tag of w, so other rooms can send players here (party invites, LFG groups) and presence can show it.
func (w *World) SetRoomTag(tag string) { w.soc.roomTag = tag }

// RoomTag returns the server room tag of w.
func (w *World) RoomTag() string { return w.soc.roomTag }

// DrainDirectChats returns and clears the chat lines addressed to single peers.
func (w *World) DrainDirectChats() []DirectChat {
	out := w.soc.chats
	w.soc.chats = nil
	return out
}

func (w *World) pushDirectChat(peer netplay.PeerID, msg protocol.ChatMessage) {
	if len(w.soc.chats) >= 256 {
		w.soc.chats = w.soc.chats[1:]
	}
	w.soc.chats = append(w.soc.chats, DirectChat{Peer: peer, Msg: msg})
}

// humans returns the seated human players in PeerID order.
func (w *World) humans() []*playerState {
	w.sortedPeerIDs()
	return w.humanPlayers
}

func (w *World) humanByName(name string) *playerState {
	key := progression.CanonicalName(name)
	for _, p := range w.humans() {
		if progression.CanonicalName(p.name) == key {
			return p
		}
	}
	return nil
}

func (w *World) presenceZone() string {
	room := w.soc.roomTag
	if room == "" {
		room = fmt.Sprintf("#%d", w.roomID)
	}
	if w.zone == protocol.ZoneHub {
		return "主城·" + room
	}
	return "副本·" + room
}

func (w *World) socialPresence(p *playerState) Presence {
	return Presence{Name: p.name, Class: p.classIdx, Level: uint16(max(1, p.profile.Level)), Zone: w.presenceZone(), RoomTag: w.soc.roomTag}
}

// onSocialLogin registers p online, migrates private social data saved by older builds into the shared registries, and syncs p's guild and friends.
func (w *World) onSocialLogin(p *playerState) {
	if p.isBot || p.profile == nil {
		return
	}
	hub := w.social()
	hub.SetOnline(w, p.peerID, w.socialPresence(p), p.profile.LeaderboardScores())
	p.profile.EnsureEconomyInitialized()
	mine, refunds := p.profile.TakeLegacyAuctions()
	for _, m := range refunds {
		if err := p.profile.PushMail(m); err != nil {
			// A full mail queue must not swallow the refund: it waits in the persisted Auction House letter queue instead.
			hub.QueueLetter(p.name, m)
		}
	}
	for _, a := range mine {
		if !hub.adoptLegacyAuction(p.name, a) {
			p.profile.AddBagItemOrMail(a.ItemID, int(a.Count), "拍卖行", "寄售退回："+w.itemDisplayName(a.ItemID))
		}
	}
	if _, _, ok := hub.GuildOf(p.name); !ok {
		if g, legacy := p.profile.LegacyGuild(); legacy {
			hub.adoptLegacyGuild(g)
		}
	}
	hub.clearTransfer(p.name, w.soc.roomTag)
	w.syncSocial(p, true)
	if len(mine) > 0 || len(refunds) > 0 {
		w.persistProfileSoon(p)
	}
}

// onSocialLeave takes p out of the shared registries' online state when it leaves this room.
func (w *World) onSocialLeave(p *playerState) {
	if p.profile == nil {
		return
	}
	w.abandonPvPFight(p)
	w.flushGuildContribution(p)
	w.social().SetOffline(w, p.name)
}

// syncSocial mirrors p's guild, friends, accepted party invites and LFG group from the hub when they changed.
func (w *World) syncSocial(p *playerState, force bool) {
	hub := w.social()
	v := hub.Version(p.name)
	if !force && p.soc.synced && v == p.soc.ver {
		return
	}
	p.soc.ver, p.soc.synced = v, true
	prof := p.profile
	statsChanged := false
	before := prof.Guild
	if g, rank, ok := hub.GuildOf(p.name); ok {
		prof.ApplyGuildRecord(&g, rank)
	} else {
		prof.ApplyGuildRecord(nil, 0)
	}
	if prof.Guild != before {
		statsChanged = true
	}
	friends, pending, reqs := hub.FriendState(p.name)
	if prof.SyncFriends(friends, pending, reqs) {
		statsChanged = true
	}
	joined := false
	for _, j := range hub.TakePartyJoins(p.name) {
		if err := prof.InviteOnlinePlayer(j.name, j.class, j.level); err != nil {
			// The joiner already left its room for ours: tell it why it is not in the party and cancel the move.
			hub.PartyJoinFailed(p.name, j.name, err.Error())
			continue
		}
		joined = true
		w.pushDirectChat(p.peerID, protocol.ChatMessage{Sender: "组队", Text: j.name + " 加入了你的队伍", System: true})
	}
	// Mirror the authoritative party registry into the profile, so every member's save lists the same party.
	mates := hub.PartyMates(p.name)
	if prof.SyncPartyRegistry(mates, p.soc.partyMirror) {
		joined = true
	}
	p.soc.partyMirror = p.soc.partyMirror[:0]
	for _, m := range mates {
		p.soc.partyMirror = append(p.soc.partyMirror, progression.CanonicalName(m.Name))
	}
	if joined {
		w.syncBots()
	}
	if p.queue.state == protocol.QueueStateSearching {
		w.rebuildLFGMatched(p, nil)
	}
	if statsChanged || joined {
		w.applyProfileStats(p, false)
		w.persistProfile(p)
	}
	w.markProfileNotice(p.peerID, "")
}

// flushGuildContribution hands the guild XP and funds p earned to its shared guild.
func (w *World) flushGuildContribution(p *playerState) {
	xp, funds := p.profile.TakeGuildContribution()
	if xp == 0 && funds == 0 {
		return
	}
	if w.social().ContributeGuild(p.name, xp, funds) {
		if g, _, ok := w.social().GuildOf(p.name); ok {
			w.markProfileDirty(p.peerID, fmt.Sprintf("公会「%s」升至 Lv.%d！", g.Name, g.Level))
		}
	}
}

// stepSocial runs the per-tick share of the MMO layer for this World.
func (w *World) stepSocial() {
	hub := w.social()
	for _, p := range w.humans() {
		if p.profile == nil {
			continue
		}
		w.syncSocial(p, false)
		for _, msg := range hub.TakeChats(p.name) {
			w.pushDirectChat(p.peerID, msg)
		}
		w.flushGuildContribution(p)
	}
	w.stepPvPFights()
	rate := uint64(max(1, w.tickRate))
	if w.tick%rate != 0 {
		return
	}
	for _, p := range w.humans() {
		if p.profile == nil {
			continue
		}
		hub.SetOnline(w, p.peerID, w.socialPresence(p), p.profile.LeaderboardScores())
		if t, ok := hub.Transfer(p.name); ok && t.Tag == w.soc.roomTag {
			hub.clearTransfer(p.name, w.soc.roomTag)
		}
		if q, _, _ := hub.PvPQueueStatus(p.name); (q != 0 || p.soc.fight != nil) && w.tick%(rate*5) == 0 {
			w.markProfileNotice(p.peerID, "")
		}
	}
	hub.MaybeRefreshLeaderboards()
	hub.ExpireAuctions(w.itemDisplayName)
	w.pumpAuctionLetters()
	for _, name := range hub.StepPvP() {
		if p := w.humanByName(name); p != nil {
			w.markProfileDirty(p.peerID, "PvP 队列暂未凑齐真实玩家，可在 PvP 面板开始「AI 陪练赛」（真实战斗，不计积分）")
		}
	}
	w.startReadyPvPMatches()
}

// pumpAuctionLetters delivers queued Auction House letters through the mail courier (live, other room, or offline save).
func (w *World) pumpAuctionLetters() {
	hub := w.social()
	ops, saves := w.ensureOpsHub(), w.saves
	for _, l := range hub.TakeLetters(32) {
		recipient := progression.StripLocalRealm(l.recipient)
		live := w.humanByName(recipient) != nil
		// settle runs on this goroutine for live and cross-room deliveries, and on the courier goroutine for offline ones; it touches only the thread-safe hubs and the save queue.
		settle := func(err error) {
			switch {
			case err == nil:
				var flush func() error
				if saves != nil {
					// The writer's flush (run before the letter row is deleted) makes the delivery durable: the recipient's snapshot is queued by now, live (below) or offline (by the courier job).
					flush = func() error { return saves.FlushNames(recipient) }
				}
				hub.letterDelivered(l, flush)
			case errors.Is(err, errMailRecipientNotFound):
				// The recipient no longer exists (for example a deleted character): nobody can ever receive the letter.
				hub.letterDelivered(l, nil)
				ops.RecordAntiCheatAlert(fmt.Sprintf("[拍卖行] 无法投递给 %s 的邮件（%s）：%v", l.recipient, l.mail.Subject, err))
			default:
				// A full mailbox or a store error: keep the letter queued and retry, because its value already left the buyer or the listing.
				if hub.requeueLetter(l) {
					ops.RecordAntiCheatAlert(fmt.Sprintf("[拍卖行] 给 %s 的邮件（%s）多次投递失败（%v），邮件仍在队列中", l.recipient, l.mail.Subject, err))
				}
			}
		}
		deferred, err := w.routeMail(l.recipient, l.mail, mailDelivery{onOffline: settle})
		if err == nil && live {
			// A recipient live in this room got the letter in memory only: queue its snapshot now.
			if p := w.humanByName(recipient); p != nil {
				w.persistProfileNow(p)
			}
		}
		if !deferred {
			settle(err)
		}
	}
}

// ---- LFG ----

// rebuildLFGMatched refreshes a searching leader's matched squad from the real players in its open group (keeping only those for which keep reports true, when keep is set); AI companions fill the rest.
func (w *World) rebuildLFGMatched(p *playerState, keep func(progression.PartyMemberRecord) bool) {
	members, leader := w.social().LFGGroup(p.name)
	if leader != "" {
		return
	}
	humans := members[:0:0]
	for _, m := range members {
		if keep == nil || keep(m) {
			humans = append(humans, m)
		}
	}
	q := &p.queue
	entropy := w.tick ^ (uint64(p.peerID) * 0x9e3779b97f4a7c15)
	if q.isRaid {
		q.matched = p.profile.BuildMatchedRaidSquad(q.assignedRole, entropy, humans)
	} else {
		q.matched = p.profile.BuildMatchedSquad(q.assignedRole, entropy, humans)
	}
	q.matched = dropFinderCompanions(q.isRaid, q.diff, q.matched)
	q.baseMembers = min(len(humans), len(q.matched))
	q.crossRealm = len(humans) > 0
	q.tanksFound, q.healersFound, q.dpsFound = countQueueRoles(q.isRaid, q.assignedRole, q.matched[:q.baseMembers])
}

// lfgHumansMissing reports whether a real player matched into p's group has not arrived in this room yet.
func (w *World) lfgHumansMissing(p *playerState) bool {
	for _, m := range p.queue.matched {
		if m.Human && w.humanByName(m.Name) == nil {
			return true
		}
	}
	return false
}

// dropAbsentLFGHumans replaces matched real players who never arrived with AI companions.
func (w *World) dropAbsentLFGHumans(p *playerState) {
	if !w.lfgHumansMissing(p) {
		return
	}
	w.rebuildLFGMatched(p, func(m progression.PartyMemberRecord) bool { return w.humanByName(m.Name) != nil })
}

// ---- guild ----

func (w *World) handleGuildAction(p *playerState, arg uint8) {
	if p.profile == nil || p.isBot {
		return
	}
	hub := w.social()
	var notice string
	var err error
	switch {
	case arg < protocol.GuildActJoinDirBase+protocol.MaxGuildDirectory:
		dir := hub.GuildDirectory()
		idx := int(arg - protocol.GuildActJoinDirBase)
		if idx >= len(dir) {
			err = errGuildNotFound
			break
		}
		var g progression.GuildRecord
		if g, err = hub.JoinGuildByName(p.name, dir[idx].Name); err == nil {
			notice = fmt.Sprintf("已加入公会「%s」[%s]", g.Name, g.Tag)
		}
	case arg == protocol.GuildActCheckIn:
		if err = p.profile.GuildCheckIn(); err == nil {
			notice = "公会签到：+60 贡献 +20 金币，公会 +60 经验 +50 资金"
		}
	case arg == protocol.GuildActDonateGold:
		if err = p.profile.GuildDonateGold(); err == nil {
			notice = fmt.Sprintf("捐献 %d 金币：+100 贡献，公会 +90 经验 +90 资金", progression.GuildDonateGoldCost)
		}
	case arg == protocol.GuildActLeave:
		var name string
		if name, err = hub.LeaveGuild(p.name); err == nil {
			notice = "已退出公会「" + name + "」"
		}
	case arg >= protocol.GuildActUpgradePerk0 && arg < protocol.GuildActUpgradePerk0+4:
		var name string
		var lv uint8
		if name, lv, err = hub.UpgradeGuildPerk(p.name, int(arg-protocol.GuildActUpgradePerk0)); err == nil {
			notice = fmt.Sprintf("公会科技「%s」升至 Lv.%d", name, lv)
		}
	case arg >= protocol.GuildActBuyShop0 && arg < protocol.GuildActBuyShop0+uint8(len(progression.GuildShopItems)):
		var name string
		var qty int
		if name, qty, err = p.profile.GuildBuyShopItem(int(arg - protocol.GuildActBuyShop0)); err == nil {
			notice = fmt.Sprintf("公会商店：%s ×%d", name, qty)
		}
	case arg >= protocol.GuildActAcceptInviteBase && arg < protocol.GuildActAcceptInviteBase+protocol.MaxGuildInvites:
		var g progression.GuildRecord
		if g, err = hub.RespondGuildInvite(p.name, int(arg-protocol.GuildActAcceptInviteBase), true); err == nil {
			notice = "已加入公会「" + g.Name + "」"
		}
	case arg >= protocol.GuildActDeclineInviteBase && arg < protocol.GuildActDeclineInviteBase+protocol.MaxGuildInvites:
		var g progression.GuildRecord
		if g, err = hub.RespondGuildInvite(p.name, int(arg-protocol.GuildActDeclineInviteBase), false); err == nil {
			notice = "已拒绝公会「" + g.Name + "」的邀请"
		}
	case arg >= protocol.GuildActKickBase && arg < protocol.GuildActKickBase+protocol.MaxGuildRoster:
		var name string
		if name, err = hub.KickGuildMember(p.name, int(arg-protocol.GuildActKickBase)); err == nil {
			notice = "已将 " + name + " 移出公会"
		}
	case arg >= protocol.GuildActPromoteBase && arg < protocol.GuildActPromoteBase+protocol.MaxGuildRoster:
		var name string
		var rank uint8
		if name, rank, err = hub.SetGuildMemberRank(p.name, int(arg-protocol.GuildActPromoteBase), true); err == nil {
			notice = fmt.Sprintf("已将 %s 晋升为 %s", name, guildRankLabel(rank))
		}
	case arg >= protocol.GuildActDemoteBase && arg < protocol.GuildActDemoteBase+protocol.MaxGuildRoster:
		var name string
		var rank uint8
		if name, rank, err = hub.SetGuildMemberRank(p.name, int(arg-protocol.GuildActDemoteBase), false); err == nil {
			notice = fmt.Sprintf("已将 %s 降为 %s", name, guildRankLabel(rank))
		}
	default:
		return
	}
	if err != nil {
		w.markProfileDirty(p.peerID, "公会操作失败："+err.Error())
		return
	}
	w.flushGuildContribution(p)
	w.syncSocial(p, true)
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

func guildRankLabel(rank uint8) string {
	switch rank {
	case progression.GuildRankLeader:
		return "会长"
	case progression.GuildRankOfficer:
		return "副会长"
	case progression.GuildRankElite:
		return "精英"
	case progression.GuildRankMember:
		return "成员"
	default:
		return "见习"
	}
}

// ---- friends ----

func (w *World) handleFriendAction(p *playerState, arg uint8) {
	if p.profile == nil || p.isBot {
		return
	}
	hub := w.social()
	prof := p.profile
	friendAt := func(idx int) (progression.FriendRecord, bool) {
		if idx < 0 || idx >= len(prof.Friends) {
			return progression.FriendRecord{}, false
		}
		return prof.Friends[idx], true
	}
	var notice string
	var err error
	switch {
	case arg < progression.MaxFriends:
		notice, err = w.sendFriendGift(p, int(arg))
	case arg >= protocol.FriendActClaimGiftBase && arg < protocol.FriendActClaimGiftBase+progression.MaxFriends:
		notice, err = w.claimFriendGift(p, int(arg-protocol.FriendActClaimGiftBase))
	case arg >= protocol.FriendActRemoveBase && arg < protocol.FriendActRemoveBase+progression.MaxFriends:
		f, ok := friendAt(int(arg - protocol.FriendActRemoveBase))
		if !ok {
			return
		}
		if err = hub.RemoveFriend(p.name, f.Name); err == nil {
			notice = "已删除好友 " + f.Name
		}
	case arg >= protocol.FriendActToggleBlockBase && arg < protocol.FriendActToggleBlockBase+progression.MaxFriends:
		var name string
		var blocked bool
		if name, blocked, err = prof.ToggleBlockFriend(int(arg - protocol.FriendActToggleBlockBase)); err == nil {
			notice = "已取消屏蔽 " + name
			if blocked {
				notice = "已屏蔽 " + name
			}
		}
	case arg >= protocol.FriendActAcceptReqBase && arg < protocol.FriendActAcceptReqBase+progression.MaxFriendRequests,
		arg >= protocol.FriendActDeclineReqBase && arg < protocol.FriendActDeclineReqBase+progression.MaxFriendRequests:
		accept := arg < protocol.FriendActDeclineReqBase
		idx := int(arg - protocol.FriendActAcceptReqBase)
		if !accept {
			idx = int(arg - protocol.FriendActDeclineReqBase)
		}
		if idx >= len(prof.FriendRequests) {
			return
		}
		name := prof.FriendRequests[idx].Name
		if err = hub.RespondFriendRequest(p.name, name, accept); err == nil {
			notice = "已拒绝 " + name + " 的好友申请"
			if accept {
				notice = "已添加好友 " + name
			}
		}
	case arg == protocol.FriendActGiftAll:
		sent, claimed := 0, 0
		for i := range prof.Friends {
			if _, e := w.sendFriendGift(p, i); e == nil {
				sent++
			}
		}
		w.syncSocial(p, true)
		for i := range prof.Friends {
			if _, e := w.claimFriendGift(p, i); e == nil {
				claimed++
			}
		}
		if sent == 0 && claimed == 0 {
			err = fmt.Errorf("今日好友礼物已全部互赠")
			break
		}
		notice = fmt.Sprintf("好友互赠：赠出 %d 份，领取 %d 份", sent, claimed)
	default:
		return
	}
	if err != nil {
		w.markProfileDirty(p.peerID, err.Error())
		return
	}
	w.syncSocial(p, true)
	w.applyProfileStats(p, false)
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

// sendFriendGift sends today's gift to real friend idx: the registry records it for the friend to claim, then p earns the sender reward (within the daily cap).
func (w *World) sendFriendGift(p *playerState, idx int) (string, error) {
	prof := p.profile
	if idx < 0 || idx >= len(prof.Friends) {
		return "", fmt.Errorf("无效的好友编号")
	}
	f := prof.Friends[idx]
	if f.Blocked || f.GiftedToday {
		return "", fmt.Errorf("今天已向 %s 赠礼", f.Name)
	}
	if prof.FriendGiftsSentToday >= progression.MaxDailyFriendGifts {
		return "", fmt.Errorf("今日好友赠礼已达上限（%d/%d）", prof.FriendGiftsSentToday, progression.MaxDailyFriendGifts)
	}
	if err := w.social().SendGift(p.name, f.Name); err != nil {
		return "", err
	}
	name, err := prof.SendFriendGift(idx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已向 %s 赠礼（+25 羁绊 +15 金币 +1 以太碎片）", name), nil
}

// claimFriendGift claims the gift real friend idx sent today.
func (w *World) claimFriendGift(p *playerState, idx int) (string, error) {
	prof := p.profile
	if !prof.CanClaimFriendGift(idx) {
		return "", fmt.Errorf("没有可领取的好友礼物")
	}
	name := prof.Friends[idx].Name
	if err := w.social().ClaimGift(p.name, name); err != nil {
		return "", err
	}
	_, gold, _, _, err := prof.ClaimFriendGift(idx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("领取了 %s 的礼物（+%d 金币 +20 羁绊）", name, gold), nil
}

// ---- auction house ----

func (w *World) auctionCharge(p *playerState) func(uint32) error {
	return func(cost uint32) error {
		// The bought item (or a later bid refund) arrives by mail, so refuse before any gold moves when the buyer's mail queue is already full.
		if !p.profile.CanQueueMail(1) {
			return fmt.Errorf("邮箱已满，请先领取邮件后再购买")
		}
		if p.profile.Gold < int(cost) {
			return fmt.Errorf("金币不足（需要 %d 金，当前持有 %d 金）", cost, p.profile.Gold)
		}
		p.profile.Gold -= int(cost)
		return nil
	}
}

func (w *World) auctionIDAt(p *playerState, idx int) (uint32, bool) {
	if idx < 0 || idx >= len(p.soc.ahIDs) {
		return 0, false
	}
	return p.soc.ahIDs[idx], true
}

// handleAuctionAction runs one shared Auction House action. Listing indices refer to the page the player was last sent.
func (w *World) handleAuctionAction(p *playerState, arg uint8) {
	hub := w.social()
	var notice string
	var err error
	switch {
	case arg < protocol.EconActBuyoutBase+protocol.MaxAuctionListings:
		id, ok := w.auctionIDAt(p, int(arg-protocol.EconActBuyoutBase))
		if !ok {
			err = fmt.Errorf("无效拍品编号")
			break
		}
		vendor := func(i int) (progression.AuctionRecord, bool) {
			stock := p.profile.VendorAuctionStock()
			if i < 0 || i >= len(stock) {
				return progression.AuctionRecord{}, false
			}
			return stock[i], true
		}
		var price uint32
		if price, err = hub.BuyoutAuction(p.name, id, w.itemDisplayName, vendor, w.auctionCharge(p)); err == nil {
			notice = fmt.Sprintf("一口价成交（-%d 金），物品已寄至邮箱", price)
		}
	case arg >= protocol.EconActBidBase && arg < protocol.EconActBidBase+protocol.MaxAuctionListings:
		id, ok := w.auctionIDAt(p, int(arg-protocol.EconActBidBase))
		if !ok {
			err = fmt.Errorf("无效拍品编号")
			break
		}
		var bid uint32
		var won bool
		if bid, won, err = hub.BidAuction(p.name, id, w.itemDisplayName, w.auctionCharge(p)); err == nil {
			notice = fmt.Sprintf("出价领先：当前竞价 %d 金（被超过时全额退回邮箱）", bid)
			if won {
				notice = fmt.Sprintf("出价达到一口价 %d 金，物品已寄至邮箱", bid)
			}
		}
	case arg >= protocol.EconActCancelAHBase && arg < protocol.EconActCancelAHBase+protocol.MaxAuctionListings:
		id, ok := w.auctionIDAt(p, int(arg-protocol.EconActCancelAHBase))
		if !ok {
			err = fmt.Errorf("无效拍品编号")
			break
		}
		if err = hub.CancelAuction(p.name, id, w.itemDisplayName); err == nil {
			notice = "已下架，原物品已退回邮箱（押金不退）"
		}
	case arg >= protocol.EconActSettleAHBase && arg < protocol.EconActSettleAHBase+protocol.MaxAuctionListings:
		notice = "寄售由真实玩家买下或到期结算：有人出价则到期成交，无人出价则物品退回邮箱"
	case arg >= protocol.EconActPostBagBase && arg < protocol.EconActPostBagBase+progression.BagSize:
		slot := int(arg - protocol.EconActPostBagBase)
		st := p.profile.Bag.Slot(slot)
		if st.Empty() {
			err = fmt.Errorf("该背包格为空")
			break
		}
		buyout := p.profile.DefaultAuctionBuyout(st.Item, st.Count)
		itemID, qty, deposit, e := p.profile.EscrowBagItemForAuction(slot, buyout)
		if e != nil {
			err = e
			break
		}
		if _, e := hub.PostAuction(p.name, itemID, qty, buyout, deposit); e != nil {
			p.profile.ReturnAuctionEscrow(itemID, qty, deposit)
			err = e
			break
		}
		notice = fmt.Sprintf("已上架全服拍卖行：%s ×%d（一口价 %d 金，押金 %d 金不退）", w.itemDisplayName(itemID), qty, buyout, deposit)
	case arg == protocol.EconActRefreshAH:
		p.soc.ahPage++
		notice = "拍卖行翻页"
	default:
		return
	}
	if err != nil {
		w.markProfileDirty(p.peerID, err.Error())
		return
	}
	w.pumpAuctionLetters()
	w.persistProfileSoon(p)
	w.markProfileDirty(p.peerID, notice)
}

// buildAuctionViews renders p's current shared Auction House page and remembers the listing IDs behind each row for index-based commands.
func (w *World) buildAuctionViews(p *playerState) []protocol.AuctionListingView {
	rows, pages := w.social().AuctionPage(p.profile, p.soc.ahPage)
	p.soc.ahPages = pages
	p.soc.ahPage = ((p.soc.ahPage % pages) + pages) % pages
	p.soc.ahIDs = p.soc.ahIDs[:0]
	key := progression.CanonicalName(p.name)
	out := make([]protocol.AuctionListingView, 0, len(rows))
	for _, r := range rows {
		p.soc.ahIDs = append(p.soc.ahIDs, r.ID)
		realm := progression.LocalRealmName
		if r.Vendor {
			realm = fmt.Sprintf("%s·今日余 %d", vendorAuctionRealm, r.Stock)
		}
		out = append(out, protocol.AuctionListingView{
			ID:            uint16(r.ID),
			ItemID:        r.ItemID,
			Count:         r.Count,
			Seller:        r.Seller,
			Realm:         realm,
			Bid:           r.Bid,
			Buyout:        r.Buyout,
			HighestBidder: r.HighBidder,
			HoursLeft:     r.HoursLeft,
			IsMine:        !r.Vendor && progression.CanonicalName(r.Seller) == key,
		})
	}
	return out
}

// ---- view ----

func (w *World) buildSocialView(p *playerState) *protocol.SocialView {
	if p == nil || p.profile == nil {
		return nil
	}
	hub := w.social()
	sv := &protocol.SocialView{}
	if g, _, ok := hub.GuildOf(p.name); ok {
		for i, m := range g.Members {
			if i >= protocol.MaxGuildRoster {
				break
			}
			pres := hub.PresenceOf(m.Name)
			sv.GuildMembers = append(sv.GuildMembers, protocol.GuildMemberView{Name: m.Name, Class: pres.Class, Level: pres.Level, Rank: m.Rank, Online: pres.Online, Zone: pres.Zone})
		}
	}
	for _, g := range hub.GuildDirectory() {
		sv.GuildDirectory = append(sv.GuildDirectory, protocol.GuildDirectoryView{Name: g.Name, Tag: g.Tag, Level: g.Level, Members: uint8(min(len(g.Members), 255)), Open: g.Open})
	}
	sv.GuildInvites = hub.GuildInvites(p.name)
	boards, ranks := hub.Leaderboards(p.name)
	for b := range protocol.LeaderboardCount {
		for _, r := range boards[b] {
			sv.Leaderboards[b] = append(sv.Leaderboards[b], protocol.LeaderboardRowView{Name: r.Name, Class: r.Class, Score: r.Score})
		}
		sv.BoardRanks[b] = ranks[b]
	}
	for _, c := range w.duelCandidates(p) {
		sv.DuelCandidates = append(sv.DuelCandidates, c.name)
	}
	if from := w.players[p.soc.duelFrom]; from != nil {
		sv.DuelFrom = from.name
	}
	q, waited, practice := hub.PvPQueueStatus(p.name)
	sv.PvPQueue = q
	sv.PvPQueueSec = uint16(min(waited.Seconds(), 65535))
	sv.PvPPractice = practice
	sv.PvPMatch = w.pvpMatchStatus(p)
	if sv.PvPMatch == "" && hub.InPvPMatch(p.name) {
		sv.PvPMatch = "已匹配到真实对手，正在集合"
	}
	members, leader := hub.LFGGroup(p.name)
	if leader != "" {
		sv.LFGHumans = append(sv.LFGHumans, leader)
	}
	for _, m := range members {
		if progression.CanonicalName(m.Name) != progression.CanonicalName(p.name) {
			sv.LFGHumans = append(sv.LFGHumans, m.Name)
		}
	}
	sv.PartyInviteFrom = hub.PartyInviteFrom(p.name)
	sv.AuctionPage = uint8(min(p.soc.ahPage, 255))
	sv.AuctionPages = uint8(min(max(1, p.soc.ahPages), 255))
	if t, ok := hub.Transfer(p.name); ok && t.Tag != w.soc.roomTag {
		sv.Transfer = &protocol.RoomTransferView{Seq: t.Seq, Tag: t.Tag, Reason: t.Reason}
	}
	return sv
}

// ---- chat ----

// handleSocialChat handles the social slash commands and whispers. reply (when not empty) goes to the sender only, never to the room.
func (w *World) handleSocialChat(p *playerState, text, lower string) (reply string, handled bool) {
	hub := w.social()
	argAfter := func(prefix string) string { return strings.TrimSpace(text[len(prefix):]) }
	switch {
	case strings.HasPrefix(lower, "/g "), strings.HasPrefix(lower, "/gc "):
		body := strings.TrimSpace(text[strings.IndexByte(text, ' ')+1:])
		if body == "" {
			return "用法：/g <公会频道消息>", true
		}
		if _, err := hub.GuildChat(p.name, body); err != nil {
			return "公会频道：" + err.Error(), true
		}
		return "", true
	case strings.HasPrefix(lower, "/guild create "):
		args := strings.Fields(argAfter("/guild create "))
		if len(args) == 0 {
			return "用法：/guild create <公会名> [标签]", true
		}
		tag := ""
		if len(args) > 1 {
			tag = args[1]
		}
		g, err := hub.RegisterGuild(p.name, args[0], tag, p.profile.ChargeGuildFounding)
		if err != nil {
			return "创建公会失败：" + err.Error(), true
		}
		w.syncSocial(p, true)
		w.persistProfileSoon(p)
		return fmt.Sprintf("已创建公会「%s」[%s]（-%d 金币），其他玩家可在公会面板加入", g.Name, g.Tag, progression.GuildCreateGoldCost), true
	case strings.HasPrefix(lower, "/guild notice "):
		if err := hub.SetGuildNotice(p.name, argAfter("/guild notice ")); err != nil {
			return "修改公告失败：" + err.Error(), true
		}
		return "公会公告已更新", true
	case strings.HasPrefix(lower, "/guild invite "), strings.HasPrefix(lower, "/ginvite "):
		prefix := "/ginvite "
		if strings.HasPrefix(lower, "/guild invite ") {
			prefix = "/guild invite "
		}
		name, err := hub.InviteToGuild(p.name, argAfter(prefix))
		if err != nil {
			return "公会邀请失败：" + err.Error(), true
		}
		return "已邀请 " + name + " 加入公会", true
	case strings.HasPrefix(lower, "/friend add "):
		args := strings.SplitN(argAfter("/friend add "), " ", 2)
		msg := ""
		if len(args) > 1 {
			msg = args[1]
		}
		name, accepted, err := hub.RequestFriend(p.name, args[0], msg)
		if err != nil {
			return "添加好友失败：" + err.Error(), true
		}
		if accepted {
			return "已与 " + name + " 成为好友", true
		}
		return "已向 " + name + " 发送好友申请", true
	case strings.HasPrefix(lower, "/friend remove "):
		name := argAfter("/friend remove ")
		if err := hub.RemoveFriend(p.name, name); err != nil {
			return "删除好友失败：" + err.Error(), true
		}
		return "已删除好友 " + name, true
	case strings.HasPrefix(lower, "/invite "), strings.HasPrefix(lower, "/party invite "):
		target := strings.TrimSpace(text[strings.LastIndex(lower, "invite ")+len("invite "):])
		name, err := hub.InviteToParty(p.name, target)
		if err != nil {
			return "邀请入队失败：" + err.Error(), true
		}
		return "已向在线玩家 " + name + " 发出组队邀请", true
	case lower == "/accept" || lower == "/decline":
		accept := lower == "/accept"
		inviter, err := hub.RespondPartyInvite(p.name, p.classIdx, uint16(max(1, p.profile.Level)), accept)
		if err != nil {
			return err.Error(), true
		}
		if !accept {
			return "已拒绝 " + inviter + " 的组队邀请", true
		}
		pres := hub.PresenceOf(inviter)
		// The inviter is a registry mate now; recording it lets the next sync drop it again if the leader's room cannot apply the join.
		p.soc.partyMirror = append(p.soc.partyMirror, progression.CanonicalName(pres.Name))
		if err := p.profile.InviteOnlinePlayer(pres.Name, pres.Class, pres.Level); err == nil {
			w.syncBots()
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "已加入 "+inviter+" 的队伍")
		}
		return "已加入 " + inviter + " 的队伍", true
	case strings.HasPrefix(text, "@"):
		sp := strings.IndexByte(text, ' ')
		if sp <= 1 {
			return "", false
		}
		target, body := strings.TrimSpace(text[1:sp]), strings.TrimSpace(text[sp+1:])
		if target == "" || body == "" {
			return "", false
		}
		name, err := hub.Whisper(p.name, target, body)
		if err != nil {
			return "密语失败：「" + target + "」" + err.Error(), true
		}
		if p.profile.BoostFriendAffinityByName(name, 5) {
			w.applyProfileStats(p, false)
			w.persistProfile(p)
		}
		return "你对 " + name + " 说：" + body, true
	}
	return "", false
}
