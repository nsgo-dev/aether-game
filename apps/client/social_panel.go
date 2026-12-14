package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type guildMember struct {
	name   string
	rank   string
	class  string
	level  int
	online bool
	zone   string
	// rosterIdx is the member's index in SocialView.GuildMembers, used by kick / promote / demote commands.
	rosterIdx int
}

// realGuildMembers returns the other real characters on the player's shared guild roster, as replicated by the server (SocialView.GuildMembers).
func (a *clientApp) realGuildMembers() []guildMember {
	prof := a.profileSig.Get()
	if prof == nil || prof.Social == nil {
		return nil
	}
	self := strings.ToLower(strings.TrimSpace(a.activeHeroName()))
	out := make([]guildMember, 0, len(prof.Social.GuildMembers))
	for i, m := range prof.Social.GuildMembers {
		if strings.ToLower(strings.TrimSpace(m.Name)) == self {
			continue
		}
		out = append(out, guildMember{name: m.Name, rank: zhGuildRank(m.Rank), class: zhClassShort(m.Class), level: int(max(1, m.Level)), online: m.Online, zone: m.Zone, rosterIdx: i})
	}
	return out
}

func zhClassShort(classIdx uint8) string {
	switch classIdx % 3 {
	case 0:
		return "圣盾先锋"
	case 1:
		return "星语祭司"
	default:
		return "奥术游侠"
	}
}

func (a *clientApp) unclaimedMailCount() int {
	n := 0
	for _, m := range a.activeMails() {
		if (m.Crystals > 0 || m.Gold > 0 || m.ItemID != "") && !m.Claimed {
			n++
		}
	}
	return n
}

func (a *clientApp) pendingFriendNotifyCount() int {
	prof := a.profileSig.Get()
	if prof == nil {
		return 0
	}
	n := len(prof.FriendRequests)
	for _, f := range prof.Friends {
		if !f.Blocked && f.GiftPending {
			n++
		}
	}
	return n
}

func (a *clientApp) sendFriendCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: arg})
}

// sendSocialCmd sends a social action addressed by name or value (protocol.ExtTagSocialCmd on a friend command).
func (a *clientApp) sendSocialCmd(c protocol.SocialCmd) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.SocialCommand(protocol.CmdFriendAction, c))
}

// socialExtField returns one social extension field of the latest profile update.
func (a *clientApp) socialExtField(tag uint8) ([]byte, bool) {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil, false
	}
	return protocol.ExtGet(prof.Ext, tag)
}

func (a *clientApp) extFriendPage() (protocol.FriendPage, bool) {
	raw, ok := a.socialExtField(protocol.ExtTagFriendPage)
	if !ok {
		return protocol.FriendPage{}, false
	}
	p, err := protocol.DecodeFriendPage(raw)
	return p, err == nil
}

func (a *clientApp) extBoardPage() (protocol.LeaderboardPage, bool) {
	raw, ok := a.socialExtField(protocol.ExtTagLeaderboardPage)
	if !ok {
		return protocol.LeaderboardPage{}, false
	}
	p, err := protocol.DecodeLeaderboardPage(raw)
	return p, err == nil
}

func (a *clientApp) extGuildDetail() (protocol.GuildDetail, bool) {
	raw, ok := a.socialExtField(protocol.ExtTagGuildDetail)
	if !ok {
		return protocol.GuildDetail{}, false
	}
	g, err := protocol.DecodeGuildDetail(raw)
	return g, err == nil
}

func (a *clientApp) extRoleQueue() (protocol.RoleQueueView, bool) {
	raw, ok := a.socialExtField(protocol.ExtTagRoleQueue)
	if !ok {
		return protocol.RoleQueueView{}, false
	}
	v, err := protocol.DecodeRoleQueue(raw)
	return v, err == nil
}

func (a *clientApp) extPartyDetail() (protocol.PartyDetail, bool) {
	raw, ok := a.socialExtField(protocol.ExtTagPartyDetail)
	if !ok {
		return protocol.PartyDetail{}, false
	}
	p, err := protocol.DecodePartyDetail(raw)
	return p, err == nil
}

func (a *clientApp) extChatState() (protocol.ChatState, bool) {
	raw, ok := a.socialExtField(protocol.ExtTagChatState)
	if !ok {
		return protocol.ChatState{}, false
	}
	c, err := protocol.DecodeChatState(raw)
	return c, err == nil
}

// chatMuteDeadline returns the server time the flood mute announced in ext (ExtTagChatState MutedSec) ends, counted from now (when the profile update arrived), or the zero time when not muted.
func chatMuteDeadline(ext []protocol.ExtField, now time.Time) time.Time {
	raw, ok := protocol.ExtGet(ext, protocol.ExtTagChatState)
	if !ok {
		return time.Time{}
	}
	c, err := protocol.DecodeChatState(raw)
	if err != nil || c.MutedSec == 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(c.MutedSec) * time.Second)
}

// chatInputHint is the line above the chat input: the flood-mute countdown while the server keeps this player muted, otherwise who /r answers (the last whisper partner), or "" for neither.
func (a *clientApp) chatInputHint() string {
	now := time.Unix(a.serverSec.Get(), 0)
	st, ok := a.extChatState()
	if !ok {
		return ""
	}
	if left := a.chatMuteUntil.Sub(now); left > 0 {
		return a.tr("social.chat.muted", int((left+time.Second-1)/time.Second))
	}
	if st.ReplyTo != "" {
		return a.tr("social.chat.reply", st.ReplyTo)
	}
	return ""
}

// pageCount is the number of pages of total rows at per rows a page (at least one).
func pageCount(total, per int) int {
	return max(1, (total+per-1)/per)
}

// socialSmallBtn is the compact cream pill used for row actions in the social panels.
func socialSmallBtn(testID, label string, onPress func()) core.Node {
	return base.Button{
		TestID:  testID,
		OnPress: func(core.PressEvent) { onPress() },
		Style:   core.Style{Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
		},
	}
}

// socialPager is a previous / page label / next row; prev and next are nil at the ends.
func socialPager(testID, label string, prev, next func()) core.Node {
	kids := []core.Node{}
	if prev != nil {
		kids = append(kids, socialSmallBtn(testID+"-prev", "◀", prev))
	}
	kids = append(kids, core.Text{TestID: testID + "-label", Content: label, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}})
	if next != nil {
		kids = append(kids, socialSmallBtn(testID+"-next", "▶", next))
	}
	return core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: kids}
}

// friendPageList is the server-paged friend list (up to progression.MaxFriends friends with live presence from every room).
func (a *clientApp) friendPageList() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		fp, _ := a.extFriendPage()
		onlineOnly := a.friendOnlineOnly.Get()
		rows := make([]core.Node, 0, len(fp.Rows)+1)
		for i, f := range fp.Rows {
			if f.Blocked || onlineOnly && !f.Online {
				continue
			}
			name := f.Name
			status, statusCol := a.tr("social.friend.offline"), aeTextMutedOnCr
			if f.Online {
				status, statusCol = a.tr("social.friend.online", f.Zone), aeGreen700
			}
			rows = append(rows, core.View{
				TestID: fmt.Sprintf("friend-page-row-%d", i),
				Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 11, Padding: core.Symmetric(7, 12), Gap: 10},
				Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9}, Children: []core.Node{
						core.Text{Content: zhName(name), Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
						core.Text{Content: fmt.Sprintf("%s · Lv.%d", zhClassShort(f.Class), max(1, f.Level)), Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
						core.Text{TestID: fmt.Sprintf("friend-page-status-%d", i), Content: status, Style: core.Style{Color: statusCol, FontSize: 11, FontWeight: core.FontWeightBold}},
					}},
					core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: a.friendRowActions(i, name)},
				},
			})
		}
		if len(rows) == 0 {
			rows = append(rows, core.Text{TestID: "friend-page-empty", Content: a.tr("social.friend.empty"), Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}})
		}
		page, pages := int(fp.Page), pageCount(int(fp.Total), protocol.MaxFriendPageRows)
		var prev, next func()
		if page > 0 {
			prev = func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpFriendPage, A: uint32(page - 1), B: uint32(fp.BlockPage)})
			}
		}
		if page+1 < pages {
			next = func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpFriendPage, A: uint32(page + 1), B: uint32(fp.BlockPage)})
			}
		}
		rows = append(rows, socialPager("friend-page", a.tr("social.friend.pages", page+1, pages, fp.Total, progression.MaxFriends), prev, next))
		return core.View{Style: core.Style{Gap: 7}, Children: rows}
	})
}

// reportCategories are the report reasons a player picks from, in menu order.
var reportCategories = []uint8{protocol.ReportCategoryChat, protocol.ReportCategoryCheating, protocol.ReportCategoryName}

// reportActions replaces a player row's actions with the report reasons while that player's report menu is open: picking one files the report (the server captures the player's recent chat as evidence), cancel closes the menu.
func (a *clientApp) reportActions(testID, name string) []core.Node {
	acts := make([]core.Node, 0, len(reportCategories)+1)
	for _, cat := range reportCategories {
		acts = append(acts, socialSmallBtn(fmt.Sprintf("%s-report-%s", testID, protocol.ReportCategoryKey(cat)), a.tr("social.report."+protocol.ReportCategoryKey(cat)), func() {
			a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpReport, A: uint32(cat), Name: name})
			a.reportTarget.Set("")
		}))
	}
	return append(acts, socialSmallBtn(testID+"-report-cancel", a.tr("social.report.cancel"), func() { a.reportTarget.Set("") }))
}

// reportButton opens name's report menu on its row.
func (a *clientApp) reportButton(testID, name string) core.Node {
	return socialSmallBtn(testID+"-report", a.tr("social.report"), func() { a.reportTarget.Set(name) })
}

// friendRowActions are the actions of friend row i of the paged list: gifts (for friends in the legacy gift slots), whisper, party invite, block, report and remove.
func (a *clientApp) friendRowActions(i int, name string) []core.Node {
	if strings.EqualFold(a.reportTarget.Get(), name) {
		return a.reportActions(fmt.Sprintf("friend-%d", i), name)
	}
	var acts []core.Node
	if prof := a.profileSig.Get(); prof != nil {
		for j, f := range prof.Friends {
			if !strings.EqualFold(f.Name, name) {
				continue
			}
			slot := uint8(j)
			label, cmd := "已互赠", uint8(0)
			switch {
			case f.GiftPending:
				label, cmd = "领礼", protocol.FriendActClaimGiftBase+slot
			case !f.GiftedToday:
				label, cmd = "赠礼", protocol.FriendActSendGiftBase+slot
			}
			acts = append(acts, socialSmallBtn(fmt.Sprintf("friend-gift-%d", i), label, func() {
				if cmd != 0 {
					a.sendFriendCmd(cmd)
				}
			}))
			break
		}
	}
	return append(acts,
		socialSmallBtn(fmt.Sprintf("friend-whisper-%d", i), "私聊", func() {
			a.chatDraft.Set("@" + name + " ")
			a.socialOpen.Set(false)
			a.chatOpen.Set(true)
		}),
		socialSmallBtn(fmt.Sprintf("friend-invite-%d", i), "邀队", func() {
			a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyInvite, Name: name})
		}),
		socialSmallBtn(fmt.Sprintf("friend-block-%d", i), a.tr("social.block"), func() {
			a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpBlock, Name: name})
		}),
		a.reportButton(fmt.Sprintf("friend-%d", i), name),
		socialSmallBtn(fmt.Sprintf("friend-del-%d", i), a.tr("social.friend.remove"), func() {
			a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpFriendRemove, Name: name})
		}),
	)
}

// blockPageList is the server-paged block list: blocked players cannot whisper, invite, trade, duel or mail the player.
func (a *clientApp) blockPageList() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		fp, _ := a.extFriendPage()
		rows := []core.Node{core.Text{Content: a.tr("social.block.hint"), Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}}}
		for i, n := range fp.Blocked {
			name := n
			acts := []core.Node{
				socialSmallBtn(fmt.Sprintf("friend-unblock-%d", i), a.tr("social.unblock"), func() {
					a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpUnblock, Name: name})
				}),
				a.reportButton(fmt.Sprintf("block-%d", i), name),
			}
			if strings.EqualFold(a.reportTarget.Get(), name) {
				acts = a.reportActions(fmt.Sprintf("block-%d", i), name)
			}
			rows = append(rows, core.View{
				TestID: fmt.Sprintf("block-page-row-%d", i),
				Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 11, Padding: core.Symmetric(7, 12)},
				Children: []core.Node{
					core.Text{Content: zhName(name), Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
					core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: acts},
				},
			})
		}
		page, pages := int(fp.BlockPage), pageCount(int(fp.BlockedTotal), protocol.MaxBlockPageRows)
		var prev, next func()
		if page > 0 {
			prev = func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpFriendPage, A: uint32(fp.Page), B: uint32(page - 1)})
			}
		}
		if page+1 < pages {
			next = func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpFriendPage, A: uint32(fp.Page), B: uint32(page + 1)})
			}
		}
		rows = append(rows, socialPager("block-page", a.tr("social.block.pages", page+1, pages, fp.BlockedTotal), prev, next))
		return core.View{Style: core.Style{Gap: 7}, Children: rows}
	})
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"social.friend.online":   "在线 · %s",
		"social.friend.offline":  "离线",
		"social.friend.remove":   "删除",
		"social.friend.empty":    "暂无好友，输入昵称发送好友申请（对方同意后成为好友）",
		"social.friend.pages":    "第 %d/%d 页 · 好友 %d/%d",
		"social.block":           "屏蔽",
		"social.unblock":         "解除屏蔽",
		"social.block.hint":      "被屏蔽的玩家无法向你密语、邀请组队或公会、交易、决斗和寄信",
		"social.block.pages":     "第 %d/%d 页 · 已屏蔽 %d 人",
		"social.report":          "举报",
		"social.report.chat":     "违规聊天",
		"social.report.cheating": "疑似作弊",
		"social.report.name":     "不当角色名",
		"social.report.cancel":   "取消",
		"social.chat.yell":       "大喊",
		"social.chat.trade":      "交易",
		"social.chat.raid":       "团队",
		"social.chat.guild":      "公会",
		"social.chat.muted":      "发言过于频繁，%d 秒后解除禁言",
		"social.chat.reply":      "/r 回复 %s",
		"social.board.0":         "等级榜",
		"social.board.1":         "竞技场积分榜",
		"social.board.2":         "成就点数榜",
		"social.board.3":         "秘境层数榜",
		"social.board.4":         "公会等级榜",
		"social.board.time":      "%s 最快通关",
		"social.board.unit.0":    "级",
		"social.board.unit.1":    "积分",
		"social.board.unit.2":    "成就点",
		"social.board.unit.3":    "层",
		"social.board.unit.4":    "级",
		"social.board.own":       "我的排名：第 %d 名（%s）",
		"social.board.none":      "尚未上榜",
		"social.board.pages":     "第 %d/%d 页 · 前 %d 名 · %d 秒前更新",
		"social.board.members":   "%d 名成员",
		"social.board.empty":     "暂无上榜记录",
		"social.rf.title":        "真人匹配 · 选择职责后排队，凑齐 1 坦克 1 治疗 3 输出即开本",
		"social.rf.role.0":       "坦克",
		"social.rf.role.1":       "治疗",
		"social.rf.role.2":       "输出",
		"social.rf.random":       "随机地下城",
		"social.rf.join":         "开始排队",
		"social.rf.leave":        "离开队列",
		"social.rf.queued":       "排队中 %s · 预计等待 %s",
		"social.rf.est.none":     "暂无数据",
		"social.rf.counts":       "同队列：坦克 %d · 治疗 %d · 输出 %d",
		"social.rf.proposal":     "已找到队伍！你的职责：%s · %d/%d 已确认 · 剩余 %d 秒",
		"social.rf.accept":       "确认",
		"social.rf.decline":      "拒绝",
		"social.rf.answered":     "已确认，等待其他队员",
		"social.rf.forming":      "全员确认，正在集合进入副本",
		"social.rf.lockout":      "拒绝匹配后需等待 %d 秒才能重新排队",
		"social.rf.pick":         "请至少选择一个职责",
		"social.party.ready":     "就位确认",
		"social.party.readyleft": "就位确认进行中 · 剩余 %d 秒",
		"social.party.toRaid":    "转为团队（10 人）",
		"social.party.toParty":   "转回小队（5 人）",
		"social.party.leader":    "设为队长",
		"social.party.kick":      "移出",
		"social.party.size":      "%s · %d/%d 人",
		"social.party.raid":      "团队",
		"social.party.party":     "小队",
		"social.party.yes":       "就位",
		"social.party.no":        "未就位",
		"social.party.wait":      "待确认",
		"social.party.offline":   "离线（5 分钟内重连保留位置）",
		"social.guild.bank":      "公会银行 · %d 金币",
		"social.guild.left":      "今日可取：金币 %d · 物品 %d 件",
		"social.guild.dep":       "存入 %d 金币",
		"social.guild.draw":      "取出 %d 金币",
		"social.guild.take":      "取出",
		"social.guild.log":       "银行记录",
		"social.guild.logIn":     "%s 存入 %s",
		"social.guild.logOut":    "%s 取出 %s",
		"social.guild.gold":      "%d 金币",
		"social.guild.level":     "公会等级 Lv.%d · 经验 %d/%d",
		"social.guild.ranks":     "职级权限",
		"social.guild.perm.0":    "邀请",
		"social.guild.perm.1":    "踢人",
		"social.guild.perm.2":    "升降职",
		"social.guild.perm.3":    "取银行",
		"social.guild.perm.4":    "改公告",
		"social.guild.limit":     "每日 %d 金币 / %d 件",
		"social.guild.transfer":  "转让会长",
		"social.guild.disband":   "解散公会",
		"social.guild.leave":     "退出公会",
		"social.guild.empty":     "银行空空如也",
		"social.guild.tab":       "银行与权限",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"social.friend.online":   "Online · %s",
		"social.friend.offline":  "Offline",
		"social.friend.remove":   "Remove",
		"social.friend.empty":    "No friends yet. Send a request by name; they become a friend once they accept.",
		"social.friend.pages":    "Page %d/%d · Friends %d/%d",
		"social.block":           "Block",
		"social.unblock":         "Unblock",
		"social.block.hint":      "Blocked players cannot whisper, invite, trade, duel or mail you",
		"social.block.pages":     "Page %d/%d · %d blocked",
		"social.report":          "Report",
		"social.report.chat":     "Abusive chat",
		"social.report.cheating": "Cheating",
		"social.report.name":     "Offensive name",
		"social.report.cancel":   "Cancel",
		"social.chat.yell":       "Yell",
		"social.chat.trade":      "Trade",
		"social.chat.raid":       "Raid",
		"social.chat.guild":      "Guild",
		"social.chat.muted":      "Too many messages. Muted for %d s",
		"social.chat.reply":      "/r replies to %s",
		"social.board.0":         "Level",
		"social.board.1":         "Arena Rating",
		"social.board.2":         "Achievement Points",
		"social.board.3":         "Keystone Level",
		"social.board.4":         "Guild Level",
		"social.board.time":      "%s Best Time",
		"social.board.unit.0":    "Lv",
		"social.board.unit.1":    "rating",
		"social.board.unit.2":    "pts",
		"social.board.unit.3":    "",
		"social.board.unit.4":    "Lv",
		"social.board.own":       "Your rank: #%d (%s)",
		"social.board.none":      "Not ranked yet",
		"social.board.pages":     "Page %d/%d · top %d · updated %d s ago",
		"social.board.members":   "%d members",
		"social.board.empty":     "No ranked entries yet",
		"social.rf.title":        "Group Finder · pick your roles; a group forms with 1 tank, 1 healer and 3 DPS",
		"social.rf.role.0":       "Tank",
		"social.rf.role.1":       "Healer",
		"social.rf.role.2":       "DPS",
		"social.rf.random":       "Random Dungeon",
		"social.rf.join":         "Join Queue",
		"social.rf.leave":        "Leave Queue",
		"social.rf.queued":       "In queue %s · Est. wait %s",
		"social.rf.est.none":     "no data yet",
		"social.rf.counts":       "Queued: %d tanks · %d healers · %d DPS",
		"social.rf.proposal":     "Group found! Your role: %s · %d/%d accepted · %d s left",
		"social.rf.accept":       "Accept",
		"social.rf.decline":      "Decline",
		"social.rf.answered":     "Accepted. Waiting for the others",
		"social.rf.forming":      "Everyone accepted. Gathering for the dungeon",
		"social.rf.lockout":      "You declined a group. You can queue again in %d s",
		"social.rf.pick":         "Pick at least one role",
		"social.party.ready":     "Ready Check",
		"social.party.readyleft": "Ready check running · %d s left",
		"social.party.toRaid":    "Convert to Raid (10)",
		"social.party.toParty":   "Back to Party (5)",
		"social.party.leader":    "Make Leader",
		"social.party.kick":      "Remove",
		"social.party.size":      "%s · %d/%d",
		"social.party.raid":      "Raid",
		"social.party.party":     "Party",
		"social.party.yes":       "Ready",
		"social.party.no":        "Not ready",
		"social.party.wait":      "Waiting",
		"social.party.offline":   "Offline (slot kept for 5 min)",
		"social.guild.bank":      "Guild Bank · %d gold",
		"social.guild.left":      "Left today: %d gold · %d items",
		"social.guild.dep":       "Deposit %d gold",
		"social.guild.draw":      "Withdraw %d gold",
		"social.guild.take":      "Take",
		"social.guild.log":       "Bank Log",
		"social.guild.logIn":     "%s deposited %s",
		"social.guild.logOut":    "%s withdrew %s",
		"social.guild.gold":      "%d gold",
		"social.guild.level":     "Guild Lv.%d · XP %d/%d",
		"social.guild.ranks":     "Rank Permissions",
		"social.guild.perm.0":    "Invite",
		"social.guild.perm.1":    "Kick",
		"social.guild.perm.2":    "Promote",
		"social.guild.perm.3":    "Bank",
		"social.guild.perm.4":    "MOTD",
		"social.guild.limit":     "%d gold / %d items a day",
		"social.guild.transfer":  "Transfer Leader",
		"social.guild.disband":   "Disband Guild",
		"social.guild.leave":     "Leave Guild",
		"social.guild.empty":     "The bank is empty",
		"social.guild.tab":       "Bank & Ranks",
	})
}

func (a *clientApp) socialModal() core.Node {
	// Helper to read active friends / blocked / requests from server-synced profile.
	activeFriendCounts := func() (friends, online, blocked, reqs int) {
		prof := a.profileSig.Get()
		if prof == nil {
			return 0, 0, 0, 0
		}
		reqs = len(prof.FriendRequests)
		for _, f := range prof.Friends {
			if f.Blocked {
				blocked++
				continue
			}
			friends++
			if f.Online {
				online++
			}
		}
		return
	}

	subPill := func(idx int, testID string, labelFn func() string, highlightFn func() bool) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { a.friendSubTab.Set(idx) },
			StyleFunc: func() core.Style {
				active := a.friendSubTab.Get() == idx
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if active {
					bg = aeNavy
					border = aeNavy
					bw = 0
				} else if highlightFn != nil && highlightFn() {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.4
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(6, 13),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: labelFn,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.friendSubTab.Get() == idx {
							col = aeNavyIvory
						} else if highlightFn != nil && highlightFn() {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	compactActionBtn := func(testID, label string, bg, fg, border core.Color, onPress func()) core.Node {
		bw := core.Points(0)
		if border != 0 {
			bw = 1
		}
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Background:   bg,
				BorderWidth:  bw,
				BorderColor:  border,
				CornerRadius: 999,
				Padding:      core.Symmetric(5, 10),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: fg, FontSize: 11, FontWeight: core.FontWeightBold}},
			},
		}
	}

	// Real persisted friend row slot (0..23)
	friendSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				prof := a.profileSig.Get()
				if prof == nil || idx >= len(prof.Friends) {
					return false
				}
				f := prof.Friends[idx]
				if f.Blocked {
					return false
				}
				if a.friendOnlineOnly.Get() && !f.Online {
					return false
				}
				return true
			},
			Then: func(*core.Scope) core.Node {
				getFriend := func() (protocol.FriendView, bool) {
					prof := a.profileSig.Get()
					if prof == nil || idx >= len(prof.Friends) {
						return protocol.FriendView{}, false
					}
					return prof.Friends[idx], true
				}
				return core.View{
					TestID: fmt.Sprintf("friend-row-%d", idx),
					Style: core.Style{
						Width:          core.Pt(736),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(8, 12),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexGrow: 1},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										col := aeOffline
										if f, ok := getFriend(); ok && f.Online {
											col = aeOnline
										}
										return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string {
										if f, ok := getFriend(); ok {
											return f.Name
										}
										return ""
									},
									Style: core.Style{Width: core.Pt(70), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.View{
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										border := aeCreamBorder
										if f, ok := getFriend(); ok {
											lv, _ := progression.FriendBondLevel(f.Affinity)
											switch lv {
											case 4:
												bg = aeGold
												border = aeGoldBorder
											case 3:
												bg = aeCreamSelBg
												border = aeGoldBorder
											case 2:
												bg = aeSky100
												border = aeSky300
											}
										}
										return core.Style{
											Background:   bg,
											BorderWidth:  1,
											BorderColor:  border,
											CornerRadius: 999,
											Padding:      core.Symmetric(2, 8),
										}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if f, ok := getFriend(); ok {
													lv, title := progression.FriendBondLevel(f.Affinity)
													return fmt.Sprintf("%s Lv.%d · %d", title, lv, f.Affinity)
												}
												return ""
											},
											Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold},
										},
									},
								},
								core.Text{
									ContentFunc: func() string {
										if f, ok := getFriend(); ok {
											return fmt.Sprintf("Lv.%d %s · %s", f.Level, zhClassShort(f.Class), f.Zone)
										}
										return ""
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
							Children: []core.Node{
								base.Button{
									TestID: fmt.Sprintf("friend-gift-%d", idx),
									OnPress: func(core.PressEvent) {
										f, ok := getFriend()
										if !ok {
											return
										}
										if f.GiftPending {
											a.sendFriendCmd(protocol.FriendActClaimGiftBase + uint8(idx))
										} else if !f.GiftedToday {
											a.sendFriendCmd(protocol.FriendActSendGiftBase + uint8(idx))
										}
									},
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										if f, ok := getFriend(); ok {
											if f.GiftPending {
												bg = aeGold
											} else if !f.GiftedToday {
												bg = aeNavy
											}
										}
										return core.Style{
											Background:   bg,
											CornerRadius: 999,
											Padding:      core.Symmetric(5, 10),
										}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if f, ok := getFriend(); ok {
													if f.GiftPending {
														return "领礼"
													}
													if !f.GiftedToday {
														return "赠礼"
													}
												}
												return "已互赠"
											},
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if f, ok := getFriend(); ok {
													if f.GiftPending {
														col = aeGoldBtnText
													} else if !f.GiftedToday {
														col = aeNavyIvory
													}
												}
												return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
								compactActionBtn(fmt.Sprintf("friend-whisper-%d", idx), "私聊", aeCreamBg, aeNavy, aeCreamBorder, func() {
									if f, ok := getFriend(); ok {
										a.chatDraft.Set("@" + f.Name + " ")
										a.socialOpen.Set(false)
										a.chatOpen.Set(true)
									}
								}),
								compactActionBtn(fmt.Sprintf("friend-invite-%d", idx), "邀队", aeCreamBg, aeNavy, aeCreamBorder, func() {
									if f, ok := getFriend(); ok {
										if a.session != nil {
											_ = a.session.SendChat("/party invite " + f.Name)
										}
										a.closeAllModals()
										a.partyTab.Set(0)
										a.partyOpen.Set(true)
									}
								}),
								compactActionBtn(fmt.Sprintf("friend-block-%d", idx), "拉黑", aeCreamBg, aeTextSubOnCr, aeCreamBorder, func() {
									a.sendFriendCmd(protocol.FriendActToggleBlockBase + uint8(idx))
								}),
								compactActionBtn(fmt.Sprintf("friend-del-%d", idx), "删除", aeCreamBg, aeRed700, aeRed300, func() {
									a.sendFriendCmd(protocol.FriendActRemoveBase + uint8(idx))
								}),
							},
						},
					},
				}
			},
		}
	}

	friendNodes := make([]core.Node, progression.MaxFriends)
	for i := range progression.MaxFriends {
		friendNodes[i] = friendSlot(i)
	}

	// Incoming Friend Request slots (0..7)
	reqSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				prof := a.profileSig.Get()
				return prof != nil && idx < len(prof.FriendRequests)
			},
			Then: func(*core.Scope) core.Node {
				getReq := func() (protocol.FriendRequestView, bool) {
					prof := a.profileSig.Get()
					if prof == nil || idx >= len(prof.FriendRequests) {
						return protocol.FriendRequestView{}, false
					}
					return prof.FriendRequests[idx], true
				}
				return core.View{
					TestID: fmt.Sprintf("friend-req-row-%d", idx),
					Style: core.Style{
						Width:          core.Pt(736),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(10, 14),
						Gap:            12,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 3},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if rq, ok := getReq(); ok {
													return rq.Name
												}
												return ""
											},
											Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold},
										},
										core.Text{
											ContentFunc: func() string {
												if rq, ok := getReq(); ok {
													return fmt.Sprintf("Lv.%d %s", rq.Level, zhClassShort(rq.Class))
												}
												return ""
											},
											Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5},
										},
									},
								},
								core.Text{
									ContentFunc: func() string {
										if rq, ok := getReq(); ok {
											return rq.Message
										}
										return ""
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 8},
							Children: []core.Node{
								goldPillBtn(fmt.Sprintf("friend-req-accept-%d", idx), "同 意", func() {
									a.sendFriendCmd(protocol.FriendActAcceptReqBase + uint8(idx))
								}),
								creamLinePillBtn(fmt.Sprintf("friend-req-decline-%d", idx), "拒绝", func() {
									a.sendFriendCmd(protocol.FriendActDeclineReqBase + uint8(idx))
								}),
							},
						},
					},
				}
			},
		}
	}

	reqNodes := make([]core.Node, 0, progression.MaxFriendRequests+1)
	reqNodes = append(reqNodes, core.Show{
		When: func() bool {
			prof := a.profileSig.Get()
			return prof == nil || len(prof.FriendRequests) == 0
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{
					Width:        core.Pt(736),
					Background:   aeCreamCard,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 12,
					Padding:      core.All(24),
					AlignItems:   core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: "暂无待处理的好友申请", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13}},
				},
			}
		},
	})
	for i := range progression.MaxFriendRequests {
		reqNodes = append(reqNodes, reqSlot(i))
	}

	// Blacklist slots (0..23 where Blocked == true)
	blockedSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				prof := a.profileSig.Get()
				return prof != nil && idx < len(prof.Friends) && prof.Friends[idx].Blocked
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("friend-blocked-row-%d", idx),
					Style: core.Style{
						Width:          core.Pt(736),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(9, 14),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										if prof == nil || idx >= len(prof.Friends) {
											return ""
										}
										return prof.Friends[idx].Name
									},
									Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										if prof == nil || idx >= len(prof.Friends) {
											return ""
										}
										f := prof.Friends[idx]
										return fmt.Sprintf("Lv.%d %s · 已屏蔽", f.Level, zhClassShort(f.Class))
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
								},
							},
						},
						navyPillBtn(fmt.Sprintf("friend-unblock-%d", idx), "移出黑名单", func() {
							a.sendFriendCmd(protocol.FriendActToggleBlockBase + uint8(idx))
						}),
					},
				}
			},
		}
	}

	blockedNodes := make([]core.Node, 0, progression.MaxFriends+1)
	blockedNodes = append(blockedNodes, core.Show{
		When: func() bool {
			_, _, b, _ := activeFriendCounts()
			return b == 0
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{
					Width:        core.Pt(736),
					Background:   aeCreamCard,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 12,
					Padding:      core.All(24),
					AlignItems:   core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: "黑名单为空", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13}},
				},
			}
		},
	})
	for i := range progression.MaxFriends {
		blockedNodes = append(blockedNodes, blockedSlot(i))
	}

	guildMemberSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				_ = a.socialVer.Get()
				return idx < len(a.realGuildMembers())
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(8, 12),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										col := aeOffline
										if idx < len(a.realGuildMembers()) && a.realGuildMembers()[idx].online {
											col = aeOnline
										}
										return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string {
										if idx >= len(a.realGuildMembers()) {
											return ""
										}
										return a.realGuildMembers()[idx].name
									},
									Style: core.Style{Width: core.Pt(78), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.View{
									Style: core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if idx >= len(a.realGuildMembers()) {
													return ""
												}
												return a.realGuildMembers()[idx].rank
											},
											Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold},
										},
									},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								if idx >= len(a.realGuildMembers()) {
									return ""
								}
								m := a.realGuildMembers()[idx]
								return fmt.Sprintf("%d 级 %s", m.level, m.class)
							},
							Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
						},
					},
				}
			},
		}
	}

	guildNodes := make([]core.Node, 8)
	for i := range 8 {
		guildNodes[i] = guildMemberSlot(i)
	}

	body := core.View{
		Style: core.Style{FlexGrow: 1, Gap: 10},
		Children: []core.Node{
			// Tab 0: Full Authoritative Friend System (Friends / Requests / Blacklist + Gifts + Bond Bonus)
			core.Show{
				When: func() bool { return a.socialTab.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 9},
						Children: []core.Node{
							// Sub-nav + Bond Blessing + One-click Gift All
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 7, AlignItems: core.AlignCenter},
										Children: []core.Node{
											subPill(0, "friend-sub-0", func() string {
												n, _, _, _ := activeFriendCounts()
												return fmt.Sprintf("好友 (%d)", n)
											}, nil),
											subPill(1, "friend-sub-1", func() string {
												_, _, _, rq := activeFriendCounts()
												return fmt.Sprintf("申请 (%d)", rq)
											}, func() bool {
												_, _, _, rq := activeFriendCounts()
												return rq > 0
											}),
											subPill(2, "friend-sub-2", func() string {
												_, _, b, _ := activeFriendCounts()
												return fmt.Sprintf("黑名单 (%d)", b)
											}, nil),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.View{
												Style: core.Style{
													Background:   aeCreamCard,
													BorderWidth:  1,
													BorderColor:  aeCreamBorder,
													CornerRadius: 999,
													Padding:      core.Symmetric(5, 11),
												},
												Children: []core.Node{
													core.Text{
														TestID: "friend-bond-badge",
														ContentFunc: func() string {
															prof := a.profileSig.Get()
															tot := uint32(0)
															if prof != nil {
																tot = prof.FriendAffinityTotal
															}
															tiers := min(uint32(6), tot/100)
															return fmt.Sprintf("羁绊祝福 +%d生命 +%d攻击", tiers*10, tiers*2)
														},
														Style: core.Style{Color: aeGreen700, FontSize: 11.5, FontWeight: core.FontWeightBold},
													},
												},
											},
											goldPillBtn("friend-gift-all-btn", "一键赠领", func() {
												a.sendFriendCmd(protocol.FriendActGiftAll)
											}),
										},
									},
								},
							},
							// Add Friend + Online Filter bar (visible on Friends list sub-tab)
							core.Show{
								When: func() bool { return a.friendSubTab.Get() == 0 },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter},
										Children: []core.Node{
											base.Input{
												TestID:      "friend-add-input",
												Placeholder: "输入玩家昵称添加好友（如：青羽）",
												Value:       func() string { return a.friendDraft.Get() },
												OnChange:    func(v string) { a.friendDraft.Set(v) },
												Style: core.Style{
													FlexGrow:     1,
													Height:       core.Pt(36),
													Background:   aeCreamCard,
													BorderWidth:  1,
													BorderColor:  aeCreamInputBdr,
													CornerRadius: 999,
													Color:        aeNavy,
													FontSize:     12.5,
													Padding:      core.Symmetric(0, 14),
												},
											},
											navyPillBtn("friend-add-btn", "添加好友", func() {
												nm := strings.TrimSpace(a.friendDraft.Get())
												if nm == "" {
													return
												}
												if a.session != nil {
													_ = a.session.SendChat("/friend add " + nm)
												}
												a.friendDraft.Set("")
											}),
											base.Button{
												TestID: "friend-filter-online",
												OnPress: func(core.PressEvent) {
													a.friendOnlineOnly.Set(!a.friendOnlineOnly.Get())
												},
												StyleFunc: func() core.Style {
													on := a.friendOnlineOnly.Get()
													bg := aeCreamCard
													border := aeCreamBorder
													if on {
														bg = aeCreamSelBg
														border = aeGoldBorder
													}
													return core.Style{
														Background:   bg,
														BorderWidth:  1.2,
														BorderColor:  border,
														CornerRadius: 999,
														Padding:      core.Symmetric(7, 13),
													}
												},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															if a.friendOnlineOnly.Get() {
																return "仅看在线 ✓"
															}
															return "仅看在线"
														},
														Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
													},
												},
											},
										},
									}
								},
							},
							// Sub-tab 0 content: Active Friends List
							core.Show{
								When: func() bool { return a.friendSubTab.Get() == 0 },
								Then: func(*core.Scope) core.Node {
									return core.Scroll{
										Style: core.Style{MaxHeight: core.Pt(298)},
										Children: []core.Node{
											core.Show{
												// A server with the social extension pages all friends with live presence; older servers only fill the legacy list.
												When: func() bool { _, ok := a.extFriendPage(); return ok },
												Then: func(*core.Scope) core.Node { return a.friendPageList() },
												Else: func(*core.Scope) core.Node {
													return core.View{Style: core.Style{Gap: 7}, Children: friendNodes}
												},
											},
										},
									}
								},
							},
							// Sub-tab 1 content: Incoming Friend Requests
							core.Show{
								When: func() bool { return a.friendSubTab.Get() == 1 },
								Then: func(*core.Scope) core.Node {
									return core.Scroll{
										Style: core.Style{MaxHeight: core.Pt(342)},
										Children: []core.Node{
											core.View{Style: core.Style{Gap: 8}, Children: reqNodes},
										},
									}
								},
							},
							// Sub-tab 2 content: Blacklist
							core.Show{
								When: func() bool { return a.friendSubTab.Get() == 2 },
								Then: func(*core.Scope) core.Node {
									return core.Scroll{
										Style: core.Style{MaxHeight: core.Pt(342)},
										Children: []core.Node{
											core.Show{
												When: func() bool { _, ok := a.extFriendPage(); return ok },
												Then: func(*core.Scope) core.Node { return a.blockPageList() },
												Else: func(*core.Scope) core.Node {
													return core.View{Style: core.Style{Gap: 8}, Children: blockedNodes}
												},
											},
										},
									}
								},
							},
						},
					}
				},
			},
			// Tab 1: Guild (synced with authoritative GuildView + direct jump to full Guild Hall)
			core.Show{
				When: func() bool { return a.socialTab.Get() == 1 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, Gap: 14},
						Children: []core.Node{
							core.View{
								Style: core.Style{
									Width:        core.Pt(285),
									Background:   aeCreamCard,
									BorderWidth:  1,
									BorderColor:  aeCreamBorder,
									CornerRadius: 14,
									Padding:      core.All(16),
									Gap:          8,
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if g := a.activeGuild(); g != nil {
												return g.Name
											}
											return "尚未加入公会"
										},
										Style: core.Style{Color: aeNavy, FontSize: 22, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											if g := a.activeGuild(); g != nil {
												return fmt.Sprintf("Lv.%d · 职位 %s · 资金 %d", g.Level, zhGuildRank(g.Rank), g.Funds)
											}
											return "前往公会大厅加入或创建专属公会"
										},
										Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5},
									},
									core.Text{Content: "公告", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 4}}},
									core.Text{
										ContentFunc: func() string {
											if g := a.activeGuild(); g != nil && g.Notice != "" {
												return g.Notice
											}
											return "加入公会后可每日签到、升级全员属性科技、兑换公会商店史诗道具。"
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
									},
									core.Text{
										TestID: "guild-contrib-text",
										ContentFunc: func() string {
											_ = a.socialVer.Get()
											if g := a.activeGuild(); g != nil {
												return fmt.Sprintf("我的公会贡献：%d 点", g.Contrib)
											}
											return fmt.Sprintf("我的公会贡献：%d 点", a.guildContrib)
										},
										Style: core.Style{Color: aeFernGreen, FontSize: 12, FontWeight: core.FontWeightBold},
									},
									navyPillBtn("guild-donate-btn", "公会捐献 · 50 金", func() {
										if a.activeGuild() != nil {
											a.achDonated = true
											a.sendGuildCmd(protocol.GuildActDonateGold)
											a.checkAchievements()
											return
										}
										a.closeAllModals()
										a.guildOpen.Set(true)
									}),
									goldPillBtn("social-open-guild-btn", "打开公会大厅 ("+a.inputHint("guild")+")", func() {
										a.closeAllModals()
										a.guildOpen.Set(true)
									}),
								},
							},
							core.Scroll{
								Style: core.Style{FlexGrow: 1, MaxHeight: core.Pt(355)},
								Children: []core.Node{
									core.View{Style: core.Style{Gap: 7}, Children: guildNodes},
								},
							},
						},
					}
				},
			},
			// Tab 2: Authoritative Server Mailbox
			core.Show{
				When: func() bool { return a.socialTab.Get() == 2 },
				Then: func(*core.Scope) core.Node {
					return a.mailTabView("")
				},
			},
		},
	}

	return a.creamPanelWindow(
		"social", "social-modal", "social-titlebar", "social-close",
		"社交",
		func() string {
			_ = a.socialVer.Get()
			_, online, _, reqs := activeFriendCounts()
			gName := "未加入"
			if g := a.activeGuild(); g != nil {
				gName = g.Name
			}
			return fmt.Sprintf("在线好友 %d · 申请 %d · 公会 %s · 未读邮件 %d", online, reqs, gName, a.unclaimedMailCount())
		},
		[]creamTabSpec{
			{testID: "social-tab-0", label: "好友", active: func() bool { return a.socialTab.Get() == 0 }, onTap: func() { a.socialTab.Set(0) }},
			{testID: "social-tab-1", label: "公会", active: func() bool { return a.socialTab.Get() == 1 }, onTap: func() { a.socialTab.Set(1) }},
			{testID: "social-tab-2", label: "邮件", active: func() bool { return a.socialTab.Get() == 2 }, onTap: func() { a.socialTab.Set(2) }},
		},
		790, 525, core.Point{},
		func() { a.socialOpen.Set(false) },
		body,
	)
}
