package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type friendEntry struct {
	name   string
	class  string
	level  int
	zone   string
	online bool
}

type guildMember struct {
	name   string
	rank   string
	class  string
	level  int
	online bool
}

type mailEntry struct {
	from     string
	date     string
	title    string
	body     string
	crystals int
	gold     int
	claimed  bool
}

func defaultFriends() []friendEntry {
	return []friendEntry{
		{name: "岚雀", class: "奥术游侠", level: 12, zone: "风鸣群岛", online: true},
		{name: "白芷", class: "星语祭司", level: 10, zone: "晨曦港", online: true},
		{name: "铁砧", class: "圣盾先锋", level: 11, zone: "潮汐神殿", online: true},
		{name: "绯音", class: "奥术游侠", level: 9, zone: "寒霜圣殿", online: true},
		{name: "月见草", class: "星语祭司", level: 14, zone: "星陨圣殿", online: true},
		{name: "霜刃", class: "圣盾先锋", level: 8, zone: "离线 2 小时", online: false},
	}
}

func defaultGuildMembers() []guildMember {
	return []guildMember{
		{name: "铁砧", rank: "会长", class: "战士", level: 45, online: true},
		{name: "月见草", rank: "副会长", class: "祭司", level: 50, online: true},
		{name: "岚雀", rank: "精英", class: "游侠", level: 60, online: true},
		{name: "白芷", rank: "成员", class: "祭司", level: 44, online: true},
		{name: "霜刃", rank: "成员", class: "潜行者", level: 47, online: false},
		{name: "琥珀糖", rank: "新人", class: "法师", level: 39, online: false},
	}
}

func defaultMails() []mailEntry {
	return []mailEntry{
		{
			from:     "系统",
			date:     "12/09",
			title:    "3.2 版本更新维护补偿",
			body:     "旅者您好，3.2 版本维护已完成，感谢您的耐心等待。附件为维护补偿，请及时领取。",
			crystals: 300,
		},
		{
			from:  "拍卖行",
			date:  "12/08",
			title: "出售成功：琥珀铁矿 ×20",
			body:  "你的拍品已售出，扣除 5% 手续费后所得金币见附件。",
			gold:  240,
		},
		{
			from:  "公会 · 晨星守望",
			date:  "12/09",
			title: "今晚 20:00 开荒潮汐神殿",
			body:  "集合石在天穹城，记得带水抗药和修理费。坦克请提前 10 分钟到。",
		},
		{
			from:  "岚雀",
			date:  "12/07",
			title: "周末一起刷潮汐神殿？",
			body:  "我缺一个队友，你来的话掉落的护手归你~",
		},
	}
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
	for _, m := range a.mails {
		if (m.crystals > 0 || m.gold > 0) && !m.claimed {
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
										col := core.RGB(0x9aa0b2)
										if f, ok := getFriend(); ok && f.Online {
											col = core.RGB(0x2f9e5b)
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
												bg = core.RGB(0xe0f2fe)
												border = core.RGB(0x7dd3fc)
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
								compactActionBtn(fmt.Sprintf("friend-del-%d", idx), "删除", aeCreamBg, core.RGB(0xb91c1c), core.RGB(0xfca5a5), func() {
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
				return idx < len(a.guildMembers)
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
										col := core.RGB(0x9aa0b2)
										if idx < len(a.guildMembers) && a.guildMembers[idx].online {
											col = core.RGB(0x2f9e5b)
										}
										return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string {
										if idx >= len(a.guildMembers) {
											return ""
										}
										return a.guildMembers[idx].name
									},
									Style: core.Style{Width: core.Pt(78), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.View{
									Style: core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if idx >= len(a.guildMembers) {
													return ""
												}
												return a.guildMembers[idx].rank
											},
											Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold},
										},
									},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								if idx >= len(a.guildMembers) {
									return ""
								}
								m := a.guildMembers[idx]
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

	mailRow := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.mails) },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID:  fmt.Sprintf("mail-row-%d", idx),
					OnPress: func(core.PressEvent) { a.selectedMail.Set(idx) },
					StyleFunc: func() core.Style {
						_ = a.socialVer.Get()
						sel := a.selectedMail.Get() == idx
						bg := aeCreamCard
						border := aeCreamBorder
						bw := core.Points(1)
						if sel {
							bg = aeCreamSelBg
							border = aeGoldBorder
							bw = 1.8
						}
						return core.Style{
							Background:   bg,
							BorderWidth:  bw,
							BorderColor:  border,
							CornerRadius: 12,
							Padding:      core.Symmetric(10, 12),
							Gap:          3,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										if idx >= len(a.mails) {
											return ""
										}
										return a.mails[idx].from
									},
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 11},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.mails) {
											return ""
										}
										m := a.mails[idx]
										if (m.crystals > 0 || m.gold > 0) && !m.claimed {
											return m.date + " · 附件"
										}
										return m.date
									},
									Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightBold},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								if idx >= len(a.mails) {
									return ""
								}
								return a.mails[idx].title
							},
							Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
						},
					},
				}
			},
		}
	}

	mailRows := make([]core.Node, 4)
	for i := range 4 {
		mailRows[i] = mailRow(i)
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
														Style: core.Style{Color: core.RGB(0x15803d), FontSize: 11.5, FontWeight: core.FontWeightBold},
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
											core.View{Style: core.Style{Gap: 7}, Children: friendNodes},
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
											core.View{Style: core.Style{Gap: 8}, Children: blockedNodes},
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
										Style: core.Style{Color: core.RGB(0x2f7d4f), FontSize: 12, FontWeight: core.FontWeightBold},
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
									goldPillBtn("social-open-guild-btn", "打开公会大厅 (F)", func() {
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
			// Tab 2: Mail
			core.Show{
				When: func() bool { return a.socialTab.Get() == 2 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, Gap: 14},
						Children: []core.Node{
							core.View{
								Style:    core.Style{Width: core.Pt(255), Gap: 7},
								Children: mailRows,
							},
							core.View{
								Style: core.Style{
									Width:        core.Pt(475),
									Background:   aeCreamCard,
									BorderWidth:  1,
									BorderColor:  aeCreamBorder,
									CornerRadius: 14,
									Padding:      core.All(18),
									Gap:          10,
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											i := a.selectedMail.Get()
											if i < 0 || i >= len(a.mails) {
												return ""
											}
											return fmt.Sprintf("来自 %s · %s", a.mails[i].from, a.mails[i].date)
										},
										Style: core.Style{Color: aeTextSubOnCr, FontSize: 12},
									},
									core.Text{
										ContentFunc: func() string {
											i := a.selectedMail.Get()
											if i < 0 || i >= len(a.mails) {
												return ""
											}
											return a.mails[i].title
										},
										Style: core.Style{Color: aeNavy, FontSize: 19, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											i := a.selectedMail.Get()
											if i < 0 || i >= len(a.mails) {
												return ""
											}
											return a.mails[i].body
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13},
									},
									core.Show{
										When: func() bool {
											_ = a.socialVer.Get()
											i := a.selectedMail.Get()
											return i >= 0 && i < len(a.mails) && (a.mails[i].crystals > 0 || a.mails[i].gold > 0)
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Padding: core.Edges{Top: 10}},
												Children: []core.Node{
													core.View{
														Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	i := a.selectedMail.Get()
																	if i < 0 || i >= len(a.mails) {
																		return ""
																	}
																	m := a.mails[i]
																	if m.crystals > 0 {
																		return fmt.Sprintf("星辉结晶 ×%d", m.crystals)
																	}
																	return fmt.Sprintf("%d 金", m.gold)
																},
																Style: core.Style{Color: aeGoldBtnText, FontSize: 12, FontWeight: core.FontWeightBold},
															},
														},
													},
													base.Button{
														TestID: "mail-claim-btn",
														OnPress: func(core.PressEvent) {
															i := a.selectedMail.Get()
															if i < 0 || i >= len(a.mails) || a.mails[i].claimed {
																return
															}
															a.mails[i].claimed = true
															if a.mails[i].crystals > 0 {
																a.crystals.Set(a.crystals.Get() + a.mails[i].crystals)
																a.appendLocalSystemChat(fmt.Sprintf("已领取邮件附件：星辉结晶 ×%d", a.mails[i].crystals))
															}
															if a.mails[i].gold > 0 {
																a.bonusGold += a.mails[i].gold
																a.appendLocalSystemChat(fmt.Sprintf("已领取邮件附件：%d 金", a.mails[i].gold))
															}
															a.socialVer.Set(a.socialVer.Get() + 1)
															a.checkAchievements()
														},
														StyleFunc: func() core.Style {
															_ = a.socialVer.Get()
															i := a.selectedMail.Get()
															if i >= 0 && i < len(a.mails) && a.mails[i].claimed {
																return core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(7, 16)}
															}
															return core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(7, 18)}
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	_ = a.socialVer.Get()
																	i := a.selectedMail.Get()
																	if i >= 0 && i < len(a.mails) && a.mails[i].claimed {
																		return "已领取"
																	}
																	return "领取附件"
																},
																StyleFunc: func() core.Style {
																	_ = a.socialVer.Get()
																	i := a.selectedMail.Get()
																	col := aeNavyIvory
																	if i >= 0 && i < len(a.mails) && a.mails[i].claimed {
																		col = core.RGB(0x2f7d4f)
																	}
																	return core.Style{Color: col, FontSize: 12.5, FontWeight: core.FontWeightBold}
																},
															},
														},
													},
												},
											}
										},
									},
								},
							},
						},
					}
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
