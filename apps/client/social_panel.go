package main

import (
	"fmt"
	"strings"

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
		{name: "岚雀", class: "游侠", level: 60, zone: "琥珀高地", online: true},
		{name: "白芷", class: "祭司", level: 44, zone: "晨曦港", online: true},
		{name: "铁砧", class: "战士", level: 45, zone: "潮汐神殿", online: true},
		{name: "绯音", class: "法师", level: 43, zone: "晨曦港", online: true},
		{name: "月见草", class: "祭司", level: 50, zone: "天穹城", online: true},
		{name: "霜刃", class: "潜行者", level: 47, zone: "银叶林", online: false},
		{name: "琥珀糖", class: "法师", level: 39, zone: "离线 3 天", online: false},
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
			title: "周末一起刷回响海沟？",
			body:  "我缺一个队友，你来的话掉落的护手归你~",
		},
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

func (a *clientApp) socialModal() core.Node {
	friendSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				_ = a.socialVer.Get()
				return idx < len(a.friends)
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
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, FlexGrow: 1},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										_ = a.socialVer.Get()
										col := core.RGB(0x9aa0b2)
										if idx < len(a.friends) && a.friends[idx].online {
											col = core.RGB(0x2f9e5b)
										}
										return core.Style{Width: core.Pt(9), Height: core.Pt(9), CornerRadius: 5, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.friends) {
											return ""
										}
										return a.friends[idx].name
									},
									Style: core.Style{Width: core.Pt(78), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.friends) {
											return ""
										}
										f := a.friends[idx]
										return fmt.Sprintf("%d 级 %s", f.level, f.class)
									},
									Style: core.Style{Width: core.Pt(96), Color: aeTextMutedOnCr, FontSize: 12},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.friends) {
											return ""
										}
										return a.friends[idx].zone
									},
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 12},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								creamLinePillBtn(fmt.Sprintf("friend-whisper-%d", idx), "私聊", func() {
									if idx < len(a.friends) {
										a.appendLocalSystemChat("已向 " + a.friends[idx].name + " 发起私聊")
										a.chatDraft.Set("@" + a.friends[idx].name + " ")
										a.socialOpen.Set(false)
										a.chatOpen.Set(true)
									}
								}),
								navyPillBtn(fmt.Sprintf("friend-invite-%d", idx), "邀请组队", func() {
									if idx < len(a.friends) {
										a.appendLocalSystemChat("已邀请 " + a.friends[idx].name + " 加入队伍")
									}
								}),
							},
						},
					},
				}
			},
		}
	}

	friendNodes := make([]core.Node, 12)
	for i := range 12 {
		friendNodes[i] = friendSlot(i)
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
			// Tab 0: Friends
			core.Show{
				When: func() bool { return a.socialTab.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 10},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter},
								Children: []core.Node{
									base.Input{
										TestID:      "friend-add-input",
										Placeholder: "输入角色名添加好友",
										Value:       func() string { return a.friendDraft.Get() },
										OnChange:    func(v string) { a.friendDraft.Set(v) },
										Style: core.Style{
											FlexGrow:     1,
											Height:       core.Pt(40),
											Background:   aeCreamCard,
											BorderWidth:  1,
											BorderColor:  aeCreamInputBdr,
											CornerRadius: 999,
											Color:        aeNavy,
											FontSize:     12.5,
											Padding:      core.Symmetric(0, 16),
										},
									},
									navyPillBtn("friend-add-btn", "添加好友", func() {
										nm := strings.TrimSpace(a.friendDraft.Get())
										if nm == "" || len(a.friends) >= 12 {
											return
										}
										a.friends = append([]friendEntry{{name: nm, class: "旅者", level: 1, zone: "晨曦港", online: true}}, a.friends...)
										a.friendDraft.Set("")
										a.socialVer.Set(a.socialVer.Get() + 1)
										a.appendLocalSystemChat("已添加好友：" + nm)
									}),
								},
							},
							core.Scroll{
								Style: core.Style{MaxHeight: core.Pt(330)},
								Children: []core.Node{
									core.View{Style: core.Style{Gap: 7}, Children: friendNodes},
								},
							},
						},
					}
				},
			},
			// Tab 1: Guild
			core.Show{
				When: func() bool { return a.socialTab.Get() == 1 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, Gap: 14},
						Children: []core.Node{
							core.View{
								Style: core.Style{
									Width:        core.Pt(270),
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
								Style: core.Style{FlexGrow: 1, MaxHeight: core.Pt(340)},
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
								Style:    core.Style{Width: core.Pt(250), Gap: 7},
								Children: mailRows,
							},
							core.View{
								Style: core.Style{
									FlexGrow:     1,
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
			online := 0
			for _, f := range a.friends {
				if f.online {
					online++
				}
			}
			gName := "未加入"
			if g := a.activeGuild(); g != nil {
				gName = g.Name
			}
			return fmt.Sprintf("在线好友 %d · 公会 %s · 未读附件邮件 %d", online, gName, a.unclaimedMailCount())
		},
		[]creamTabSpec{
			{testID: "social-tab-0", label: "好友", active: func() bool { return a.socialTab.Get() == 0 }, onTap: func() { a.socialTab.Set(0) }},
			{testID: "social-tab-1", label: "公会", active: func() bool { return a.socialTab.Get() == 1 }, onTap: func() { a.socialTab.Set(1) }},
			{testID: "social-tab-2", label: "邮件", active: func() bool { return a.socialTab.Get() == 2 }, onTap: func() { a.socialTab.Set(2) }},
		},
		740, 490, core.Point{},
		func() { a.socialOpen.Set(false) },
		body,
	)
}
