package main

import (
	"fmt"
	"strings"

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
		{name: "岚雀", class: "奥术师", level: 60, zone: "琥珀高地", online: true},
		{name: "白芷", class: "圣职者", level: 44, zone: "圣殿主城", online: true},
		{name: "铁砧", class: "先锋卫", level: 45, zone: "以太尖塔", online: true},
		{name: "绯音", class: "奥术师", level: 43, zone: "圣殿主城", online: true},
		{name: "月见草", class: "圣职者", level: 50, zone: "苍穹圣殿", online: true},
		{name: "霜刃", class: "先锋卫", level: 47, zone: "寒霜圣殿", online: false},
		{name: "琥珀糖", class: "奥术师", level: 39, zone: "离线 3 天", online: false},
	}
}

func defaultGuildMembers() []guildMember {
	return []guildMember{
		{name: "铁砧", rank: "会长", class: "先锋卫", level: 45, online: true},
		{name: "月见草", rank: "副会长", class: "圣职者", level: 50, online: true},
		{name: "岚雀", rank: "精英", class: "奥术师", level: 60, online: true},
		{name: "白芷", rank: "成员", class: "圣职者", level: 44, online: true},
		{name: "霜刃", rank: "成员", class: "先锋卫", level: 47, online: false},
		{name: "琥珀糖", rank: "新人", class: "奥术师", level: 39, online: false},
	}
}

func defaultMails() []mailEntry {
	return []mailEntry{
		{
			from:     "系统通知",
			date:     "12/09",
			title:    "版本更新维护补偿",
			body:     "冒险者您好，圣殿服务器维护已完成。附件为本次维护补偿星辉结晶，请及时查收并用于星辉祈愿。",
			crystals: 300,
		},
		{
			from:  "拍卖行",
			date:  "12/08",
			title: "售出结算：星辉碎片 ×5",
			body:  "您在拍卖行寄售的材料已成功售出，扣除 5% 手续费后的金币收益已随附件寄送。",
			gold:  240,
		},
		{
			from:  "公会 · 晨星守望",
			date:  "12/09",
			title: "今晚 20:00 开荒以太尖塔英雄难度",
			body:  "请各位成员提前备好生命与法力药水，坦克和治疗提前 10 分钟在主城传送门集合。",
		},
		{
			from:  "岚雀",
			date:  "12/07",
			title: "周末一起刷寒霜圣殿？",
			body:  "队伍刚好缺人，上线私聊我直接拉你进组。",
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
	tabBtn := func(idx int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("social-tab-%d", idx),
			OnPress: func(core.PressEvent) {
				a.socialTab.Set(idx)
			},
			StyleFunc: func() core.Style {
				active := a.socialTab.Get() == idx
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(5, 14),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if a.socialTab.Get() == idx {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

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
						Background:     core.RGB(0x120f20),
						BorderWidth:    1,
						BorderColor:    core.RGB(0x2f2547),
						CornerRadius:   4,
						Padding:        core.Symmetric(7, 10),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexGrow: 1},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										_ = a.socialVer.Get()
										col := core.RGB(0x64748b)
										if idx < len(a.friends) && a.friends[idx].online {
											col = core.RGB(0x22c55e)
										}
										return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.friends) {
											return ""
										}
										f := a.friends[idx]
										return fmt.Sprintf("%s · Lv.%d %s", f.name, f.level, f.class)
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.friends) {
											return ""
										}
										return a.friends[idx].zone
									},
									Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID: fmt.Sprintf("friend-whisper-%d", idx),
									OnPress: func(core.PressEvent) {
										if idx < len(a.friends) {
											a.appendLocalSystemChat("已向 " + a.friends[idx].name + " 发起私聊，按 Enter 发送消息")
											a.chatDraft.Set("@" + a.friends[idx].name + " ")
											a.socialOpen.Set(false)
											a.chatOpen.Set(true)
										}
									},
									Style: core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(4, 9)},
									Children: []core.Node{
										core.Text{Content: "私聊", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10.5, FontWeight: core.FontWeightSemibold}},
									},
								},
								base.Button{
									TestID: fmt.Sprintf("friend-invite-%d", idx),
									OnPress: func(core.PressEvent) {
										if idx < len(a.friends) {
											a.appendLocalSystemChat("已邀请 " + a.friends[idx].name + " 加入队伍")
										}
									},
									Style: core.Style{Background: core.RGB(0x2e2152), BorderWidth: 1, BorderColor: core.RGB(0xd9a74a), CornerRadius: 4, Padding: core.Symmetric(4, 9)},
									Children: []core.Node{
										core.Text{Content: "邀组", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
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
						Background:     core.RGB(0x120f20),
						BorderWidth:    1,
						BorderColor:    core.RGB(0x2f2547),
						CornerRadius:   4,
						Padding:        core.Symmetric(6, 10),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										col := core.RGB(0x64748b)
										if idx < len(a.guildMembers) && a.guildMembers[idx].online {
											col = core.RGB(0x22c55e)
										}
										return core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string {
										if idx >= len(a.guildMembers) {
											return ""
										}
										return a.guildMembers[idx].name
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										if idx >= len(a.guildMembers) {
											return ""
										}
										return "[" + a.guildMembers[idx].rank + "]"
									},
									Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								if idx >= len(a.guildMembers) {
									return ""
								}
								m := a.guildMembers[idx]
								return fmt.Sprintf("Lv.%d %s", m.level, m.class)
							},
							Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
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
					TestID: fmt.Sprintf("mail-row-%d", idx),
					OnPress: func(core.PressEvent) {
						a.selectedMail.Set(idx)
					},
					StyleFunc: func() core.Style {
						_ = a.socialVer.Get()
						sel := a.selectedMail.Get() == idx
						bg := core.RGB(0x120f20)
						border := core.RGB(0x2f2547)
						if sel {
							bg = core.RGB(0x2e2152)
							border = core.RGB(0xfacc15)
						}
						return core.Style{
							Background:   bg,
							BorderWidth:  1,
							BorderColor:  border,
							CornerRadius: 4,
							Padding:      core.Symmetric(8, 10),
							Gap:          2,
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
									Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10},
								},
								core.Text{
									ContentFunc: func() string {
										_ = a.socialVer.Get()
										if idx >= len(a.mails) {
											return ""
										}
										m := a.mails[idx]
										if (m.crystals > 0 || m.gold > 0) && !m.claimed {
											return m.date + " · 有附件"
										}
										return m.date
									},
									Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 10, FontWeight: core.FontWeightSemibold},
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
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11.5, FontWeight: core.FontWeightBold},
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

	return base.FloatingWindow{
		ID:          "social",
		TestID:      "social-modal",
		Stack:       a.winStack,
		OnClose:     func() { a.socialOpen.Set(false) },
		DefaultSize: core.Size{Width: 680, Height: 480},
		Style: core.Style{
			Width:        core.Pt(680),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 11},
				Children: []core.Node{
					core.View{
						TestID:        "social-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{Content: "社交中心", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 16, FontWeight: core.FontWeightBold}},
									core.Text{
										ContentFunc: func() string {
											_ = a.socialVer.Get()
											return fmt.Sprintf("公会：晨星守望 · 未领附件邮件 %d 封", a.unclaimedMailCount())
										},
										Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
									},
								},
							},
							base.Button{
								TestID:  "social-close",
								OnPress: func(core.PressEvent) { a.socialOpen.Set(false) },
								Style:   core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(4, 10)},
								Children: []core.Node{
									core.Text{Content: "关闭 (O)", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							tabBtn(0, "好友"),
							tabBtn(1, "公会"),
							tabBtn(2, "邮件"),
						},
					},
					// Tab 0: Friends
					core.Show{
						When: func() bool { return a.socialTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 8},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 8},
										Children: []core.Node{
											base.Input{
												TestID:      "friend-add-input",
												Placeholder: "输入冒险者角色名添加好友...",
												Value:       func() string { return a.friendDraft.Get() },
												OnChange:    func(v string) { a.friendDraft.Set(v) },
												Style: core.Style{
													FlexGrow:     1,
													Background:   core.RGB(0x120f20),
													BorderWidth:  1,
													BorderColor:  core.RGB(0x4a3975),
													CornerRadius: 4,
													Color:        core.RGB(0xf8fafc),
													FontSize:     12,
													Padding:      core.Symmetric(6, 10),
												},
											},
											base.Button{
												TestID: "friend-add-btn",
												OnPress: func(core.PressEvent) {
													nm := strings.TrimSpace(a.friendDraft.Get())
													if nm == "" || len(a.friends) >= 12 {
														return
													}
													a.friends = append([]friendEntry{{name: nm, class: "旅者", level: 1, zone: "圣殿主城", online: true}}, a.friends...)
													a.friendDraft.Set("")
													a.socialVer.Set(a.socialVer.Get() + 1)
													a.appendLocalSystemChat("已添加好友：" + nm)
												},
												Style: core.Style{Background: core.RGB(0x2e2152), BorderWidth: 1, BorderColor: core.RGB(0xfacc15), CornerRadius: 4, Padding: core.Symmetric(6, 14)},
												Children: []core.Node{
													core.Text{Content: "添加好友", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 11.5, FontWeight: core.FontWeightBold}},
												},
											},
										},
									},
									core.Scroll{
										Style: core.Style{MaxHeight: core.Pt(320)},
										Children: []core.Node{
											core.View{Style: core.Style{Gap: 6}, Children: friendNodes},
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
								Style: core.Style{Direction: core.Row, Gap: 12},
								Children: []core.Node{
									core.View{
										Style: core.Style{
											Width:        core.Pt(250),
											Background:   core.RGB(0x120f20),
											BorderWidth:  1,
											BorderColor:  core.RGB(0x3a3054),
											CornerRadius: 5,
											Padding:      core.All(12),
											Gap:          8,
										},
										Children: []core.Node{
											core.Text{Content: "晨星守望", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 17, FontWeight: core.FontWeightBold}},
											core.Text{Content: "公会等级 12 · 成员 46 / 60 · 晨曦联盟", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10.5}},
											core.Text{Content: "公会公告", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 11.5, FontWeight: core.FontWeightBold}},
											core.Text{Content: "本周目标：以太尖塔 & 寒霜圣殿英雄难度全通。周三、周五 20:00 开荒，请自备药水。", Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11}},
											core.Text{
												TestID: "guild-contrib-text",
												ContentFunc: func() string {
													_ = a.socialVer.Get()
													return fmt.Sprintf("我的公会贡献：%d 点", a.guildContrib)
												},
												Style: core.Style{Color: core.RGB(0x4ade80), FontSize: 11.5, FontWeight: core.FontWeightBold},
											},
											base.Button{
												TestID: "guild-donate-btn",
												OnPress: func(core.PressEvent) {
													if a.totalGold() < 50 {
														a.appendLocalSystemChat("金币不足，公会捐献需要 50 金币")
														return
													}
													a.bonusGold -= 50
													a.guildContrib += 100
													a.achDonated = true
													a.socialVer.Set(a.socialVer.Get() + 1)
													a.appendLocalSystemChat("公会捐献成功：消耗 50 金币，获得 100 公会贡献")
													a.checkAchievements()
												},
												Style: core.Style{Background: core.RGB(0xd97706), BorderWidth: 1, BorderColor: core.RGB(0xfde047), CornerRadius: 4, Padding: core.Symmetric(7, 12), AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{Content: "每日捐献（50 金币）", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold}},
												},
											},
										},
									},
									core.Scroll{
										Style: core.Style{FlexGrow: 1, MaxHeight: core.Pt(340)},
										Children: []core.Node{
											core.View{Style: core.Style{Gap: 6}, Children: guildNodes},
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
								Style: core.Style{Direction: core.Row, Gap: 12},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Width: core.Pt(250), Gap: 6},
										Children: mailRows,
									},
									core.View{
										Style: core.Style{
											FlexGrow:     1,
											Background:   core.RGB(0x120f20),
											BorderWidth:  1,
											BorderColor:  core.RGB(0x3a3054),
											CornerRadius: 5,
											Padding:      core.All(14),
											Gap:          10,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													i := a.selectedMail.Get()
													if i < 0 || i >= len(a.mails) {
														return ""
													}
													return fmt.Sprintf("发件人：%s  ·  %s", a.mails[i].from, a.mails[i].date)
												},
												Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
											},
											core.Text{
												ContentFunc: func() string {
													i := a.selectedMail.Get()
													if i < 0 || i >= len(a.mails) {
														return ""
													}
													return a.mails[i].title
												},
												Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 15, FontWeight: core.FontWeightBold},
											},
											core.Text{
												ContentFunc: func() string {
													i := a.selectedMail.Get()
													if i < 0 || i >= len(a.mails) {
														return ""
													}
													return a.mails[i].body
												},
												Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12},
											},
											core.Show{
												When: func() bool {
													_ = a.socialVer.Get()
													i := a.selectedMail.Get()
													return i >= 0 && i < len(a.mails) && (a.mails[i].crystals > 0 || a.mails[i].gold > 0)
												},
												Then: func(*core.Scope) core.Node {
													return core.View{
														Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Padding: core.Edges{Top: 8}},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	i := a.selectedMail.Get()
																	if i < 0 || i >= len(a.mails) {
																		return ""
																	}
																	m := a.mails[i]
																	if m.crystals > 0 {
																		return fmt.Sprintf("附件：星辉结晶 ×%d", m.crystals)
																	}
																	return fmt.Sprintf("附件：%d 金币", m.gold)
																},
																Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 12, FontWeight: core.FontWeightBold},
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
																		a.appendLocalSystemChat(fmt.Sprintf("已领取邮件附件：%d 金币", a.mails[i].gold))
																	}
																	a.socialVer.Set(a.socialVer.Get() + 1)
																	a.checkAchievements()
																},
																StyleFunc: func() core.Style {
																	_ = a.socialVer.Get()
																	i := a.selectedMail.Get()
																	claimed := i >= 0 && i < len(a.mails) && a.mails[i].claimed
																	bg := core.RGB(0xd97706)
																	if claimed {
																		bg = core.RGB(0x334155)
																	}
																	return core.Style{Background: bg, CornerRadius: 4, Padding: core.Symmetric(6, 14)}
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
																		Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold},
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
		},
	}
}
