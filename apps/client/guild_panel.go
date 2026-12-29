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

func zhGuildRank(rank uint8) string {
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

func (a *clientApp) activeGuild() *protocol.GuildView {
	prof := a.profileSig.Get()
	if prof == nil || prof.Guild == nil || prof.Guild.Name == "" {
		return nil
	}
	return prof.Guild
}

// guildBankGoldStep is the gold one deposit or withdrawal button moves.
const guildBankGoldStep = 100

// guildPermFlags lists the configurable rank permissions in table order (progression.GuildPerm*).
var guildPermFlags = [...]uint8{progression.GuildPermInvite, progression.GuildPermKick, progression.GuildPermPromote, progression.GuildPermBankWithdraw, progression.GuildPermEditMOTD}

// guildBankTab is the guild bank (gold, items, the player's remaining daily withdrawals and the transaction log) and the rank permission table; the leader toggles permissions, disbands or leaves.
func (a *clientApp) guildBankTab() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		g, _ := a.extGuildDetail()
		leader := g.MyRank == progression.GuildRankLeader
		muted := core.Style{Color: aeTextMutedOnCr, FontSize: 11}
		bold := core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}
		card := func(testID string, kids ...core.Node) core.Node {
			return core.View{TestID: testID, Style: core.Style{Gap: 6, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 12, Padding: core.Symmetric(8, 11)}, Children: kids}
		}

		items := []core.Node{}
		for i, st := range g.Bank {
			if st.ItemID == "" || st.Count == 0 {
				continue
			}
			slot := i
			items = append(items, core.View{
				TestID: fmt.Sprintf("guild-bank-item-%d-%s", slot, st.ItemID),
				Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(3, 9)},
				Children: []core.Node{
					core.Text{Content: fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, st.ItemID), st.Count), Style: core.Style{Color: aeNavy, FontSize: 11}},
					socialSmallBtn(fmt.Sprintf("guild-bank-take-%d", slot), a.tr("social.guild.take"), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpGuildDrawItem, A: uint32(slot)})
					}),
				},
			})
		}
		if len(items) == 0 {
			items = append(items, core.Text{Content: a.tr("social.guild.empty"), Style: muted})
		}
		bank := card("guild-bank",
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8}, Children: []core.Node{
				core.Text{TestID: "guild-bank-gold", Content: a.tr("social.guild.bank", g.BankGold), Style: bold},
				core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: []core.Node{
					socialSmallBtn("guild-bank-dep", a.tr("social.guild.dep", guildBankGoldStep), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpGuildDepGold, A: guildBankGoldStep})
					}),
					socialSmallBtn("guild-bank-draw", a.tr("social.guild.draw", guildBankGoldStep), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpGuildDrawGold, A: guildBankGoldStep})
					}),
				}},
			}},
			core.Text{TestID: "guild-bank-left", Content: a.tr("social.guild.left", g.GoldLeft, g.ItemsLeft), Style: muted},
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: items},
		)

		logRows := []core.Node{core.Text{Content: a.tr("social.guild.log"), Style: bold}}
		for i := len(g.Log) - 1; i >= 0; i-- {
			e := g.Log[i]
			what := a.tr("social.guild.gold", e.Count)
			if e.ItemID != "" {
				what = fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, e.ItemID), e.Count)
			}
			key := "social.guild.logIn"
			if e.Withdraw {
				key = "social.guild.logOut"
			}
			logRows = append(logRows, core.Text{Content: time.Unix(e.At, 0).Format("01-02 15:04") + "  " + a.tr(key, zhName(e.Member), what), Style: muted})
		}

		head := []core.Node{core.Text{Content: a.tr("social.guild.ranks"), Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold, Width: core.Pt(90)}}}
		for i := range guildPermFlags {
			head = append(head, core.Text{Content: a.tr(fmt.Sprintf("social.guild.perm.%d", i)), Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11, Width: core.Pt(58)}})
		}
		rankRows := []core.Node{core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4}, Children: head}}
		for rank := int(progression.GuildRankLeader) - 1; rank >= 0; rank-- {
			r := uint8(rank)
			perm := g.Ranks[r]
			cells := []core.Node{core.Text{Content: zhGuildRank(r), Style: core.Style{Color: aeNavy, FontSize: 11.5, Width: core.Pt(90)}}}
			for i, flag := range guildPermFlags {
				on := perm.Flags&flag != 0
				mark := "—"
				if on {
					mark = "✓"
				}
				f := flag
				if leader {
					cells = append(cells, base.Button{
						TestID: fmt.Sprintf("guild-perm-%d-%d", r, i),
						OnPress: func(core.PressEvent) {
							a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpGuildRankPerm, A: uint32(r) | uint32(perm.Flags^f)<<8 | uint32(perm.ItemsPerDay)<<16, B: perm.GoldPerDay})
						},
						Style:    core.Style{Width: core.Pt(58), Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 8, Padding: core.Symmetric(2, 4), AlignItems: core.AlignCenter},
						Children: []core.Node{core.Text{Content: mark, Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}}},
					})
				} else {
					cells = append(cells, core.Text{Content: mark, Style: core.Style{Color: aeNavy, FontSize: 11, Width: core.Pt(58)}})
				}
			}
			cells = append(cells, core.Text{Content: a.tr("social.guild.limit", perm.GoldPerDay, perm.ItemsPerDay), Style: muted})
			rankRows = append(rankRows, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4}, Children: cells})
		}

		leave := []core.Node{core.Text{Content: a.tr("social.guild.level", g.Level, g.XP, g.NextXP), Style: muted}}
		if leader {
			leave = append(leave, socialSmallBtn("guild-disband", a.tr("social.guild.disband"), func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpGuildDisband})
			}))
		}
		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(430)},
			Children: []core.Node{core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween}, Children: leave},
				bank,
				card("guild-ranks", rankRows...),
				card("guild-bank-log", logRows...),
			}}},
		}
	})
}

func (a *clientApp) sendGuildCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdGuildAction, Arg: arg})
}

func (a *clientApp) guildModal() core.Node {
	// --- State A: Not yet in a guild (server guild browser, pending invites, or found a new guild) ---
	social := func() *protocol.SocialView {
		if prof := a.profileSig.Get(); prof != nil {
			return prof.Social
		}
		return nil
	}
	dirEntry := func(idx int) (protocol.GuildDirectoryView, bool) {
		sv := social()
		if sv == nil || idx >= len(sv.GuildDirectory) {
			return protocol.GuildDirectoryView{}, false
		}
		return sv.GuildDirectory[idx], true
	}
	inviteAt := func(idx int) (string, bool) {
		sv := social()
		if sv == nil || idx >= len(sv.GuildInvites) {
			return "", false
		}
		return sv.GuildInvites[idx], true
	}
	presetCards := make([]core.Node, 0, protocol.MaxGuildInvites+protocol.MaxGuildDirectory+1)
	for i := range protocol.MaxGuildInvites {
		idx := i
		presetCards = append(presetCards, core.Show{
			When: func() bool { _, ok := inviteAt(idx); return ok },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Background: aeCreamSelBg, BorderWidth: 1.4, BorderColor: aeGoldBorder, CornerRadius: 12, Padding: core.Symmetric(9, 14), Gap: 10},
					Children: []core.Node{
						core.Text{ContentFunc: func() string { n, _ := inviteAt(idx); return "公会邀请：「" + n + "」" }, Style: core.Style{FlexGrow: 1, Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
						navyPillBtn(fmt.Sprintf("guild-invite-accept-%d", idx), "接受", func() { a.sendGuildCmd(protocol.GuildActAcceptInviteBase + uint8(idx)) }),
						creamLinePillBtn(fmt.Sprintf("guild-invite-decline-%d", idx), "拒绝", func() { a.sendGuildCmd(protocol.GuildActDeclineInviteBase + uint8(idx)) }),
					},
				}
			},
		})
	}
	presetCards = append(presetCards, core.Show{
		When: func() bool { _, ok := dirEntry(0); return !ok },
		Then: func(*core.Scope) core.Node {
			return core.Text{Content: "本服还没有公会，创建第一个吧", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}}
		},
	})
	for i := range protocol.MaxGuildDirectory {
		idx := i
		presetCards = append(presetCards, core.Show{
			When: func() bool { _, ok := dirEntry(idx); return ok },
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
						Padding:        core.Symmetric(11, 14),
						Gap:            12,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexGrow: 1},
							Children: []core.Node{
								core.View{
									Style: core.Style{Background: aeGold, CornerRadius: 6, Padding: core.Symmetric(2, 7)},
									Children: []core.Node{
										core.Text{ContentFunc: func() string { g, _ := dirEntry(idx); return g.Tag }, Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{ContentFunc: func() string { g, _ := dirEntry(idx); return g.Name }, Style: core.Style{Color: aeNavy, FontSize: 14.5, FontWeight: core.FontWeightBold}},
								core.Text{
									ContentFunc: func() string {
										g, _ := dirEntry(idx)
										mode := "公开招募"
										if !g.Open {
											mode = "仅限邀请"
										}
										return fmt.Sprintf("Lv.%d · %d/%d人 · %s", g.Level, g.Members, progression.GuildMaxMembers, mode)
									},
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 11},
								},
							},
						},
						navyPillBtn(fmt.Sprintf("guild-join-%d", idx), "加入公会", func() {
							a.sendGuildCmd(protocol.GuildActJoinDirBase + uint8(idx))
							a.guildTab.Set(0)
						}),
					},
				}
			},
		})
	}

	noGuildView := core.View{
		Style: core.Style{Direction: core.Row, Gap: 14},
		Children: []core.Node{
			core.View{
				Style: core.Style{Width: core.Pt(420), Gap: 9},
				Children: append([]core.Node{
					core.Text{Content: "本服公会", Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold}},
				}, presetCards...),
			},
			core.View{
				Style: core.Style{
					Width:        core.Pt(310),
					Background:   aeCreamCard,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 14,
					Padding:      core.All(14),
					Gap:          8,
				},
				Children: []core.Node{
					core.Text{Content: "创建我的公会", Style: core.Style{Color: aeNavy, FontSize: 15, FontWeight: core.FontWeightBold}},
					core.Text{
						Content: "创立公会即任会长；全服玩家可在公会列表加入，副会长以上可用 /ginvite <名字> 邀请。",
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
					},
					core.Text{Content: "公会名称（最多 16 字）", Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
					base.Input{
						TestID:      "guild-create-name",
						Placeholder: "例如：星辰旅团",
						Value:       func() string { return a.guildNameDraft.Get() },
						OnChange:    func(v string) { a.guildNameDraft.Set(v) },
						Style: core.Style{
							Height:       core.Pt(38),
							Background:   aeCreamBg,
							BorderWidth:  1,
							BorderColor:  aeCreamInputBdr,
							CornerRadius: 10,
							Color:        aeNavy,
							FontSize:     12.5,
							Padding:      core.Symmetric(0, 12),
						},
					},
					core.Text{Content: "公会徽章简称（2~4 字）", Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
					base.Input{
						TestID:      "guild-create-tag",
						Placeholder: "例如：星辰",
						Value:       func() string { return a.guildTagDraft.Get() },
						OnChange:    func(v string) { a.guildTagDraft.Set(v) },
						Style: core.Style{
							Height:       core.Pt(38),
							Background:   aeCreamBg,
							BorderWidth:  1,
							BorderColor:  aeCreamInputBdr,
							CornerRadius: 10,
							Color:        aeNavy,
							FontSize:     12.5,
							Padding:      core.Symmetric(0, 12),
						},
					},
					core.Text{
						ContentFunc: func() string {
							return fmt.Sprintf("当前持有金币：%d 金（创建需 %d 金）", a.totalGold(), progression.GuildCreateGoldCost)
						},
						Style: core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
					},
					goldPillBtn("guild-create-btn", fmt.Sprintf("创建公会 · %d 金", progression.GuildCreateGoldCost), func() {
						name := strings.TrimSpace(a.guildNameDraft.Get())
						if name == "" {
							name = "星辰旅团"
						}
						tag := strings.TrimSpace(a.guildTagDraft.Get())
						if a.session != nil {
							cmdText := "/guild create " + strings.ReplaceAll(name, " ", "_")
							if tag != "" {
								cmdText += " " + strings.ReplaceAll(tag, " ", "")
							}
							_ = a.session.SendChat(cmdText)
						}
						a.guildNameDraft.Set("")
						a.guildTagDraft.Set("")
						a.guildTab.Set(0)
					}),
				},
			},
		},
	}

	// --- State B: In a Guild (Overview / Roster / Perks / Shop) ---

	// Tab 0: Overview
	overviewTab := core.View{
		Style: core.Style{Direction: core.Row, Gap: 16},
		Children: []core.Node{
			// Left banner & actions
			core.View{
				Style: core.Style{Width: core.Pt(325), Gap: 10},
				Children: []core.Node{
					core.View{
						Style: creamCardStyle(core.All(15), 8),
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									core.View{
										Style: core.Style{Background: aeGold, CornerRadius: 7, Padding: core.Symmetric(3, 9)},
										Children: []core.Node{
											core.Text{
												TestID: "guild-tag-badge",
												ContentFunc: func() string {
													if g := a.activeGuild(); g != nil {
														return g.Tag
													}
													return ""
												},
												Style: core.Style{Color: aeGoldBtnText, FontSize: 12, FontWeight: core.FontWeightBold},
											},
										},
									},
									core.Text{
										TestID: "guild-name-title",
										ContentFunc: func() string {
											if g := a.activeGuild(); g != nil {
												return g.Name
											}
											return ""
										},
										Style: core.Style{Color: aeNavy, FontSize: 20, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									g := a.activeGuild()
									if g == nil {
										return ""
									}
									return fmt.Sprintf("Lv.%d · 职位：%s · 成员 %d/%d", g.Level, zhGuildRank(g.Rank), len(a.realGuildMembers())+1, progression.GuildMaxMembers)
								},
								Style: core.Style{Color: aeTextSubOnCr, FontSize: 12, FontWeight: core.FontWeightSemibold},
							},
							// Guild XP Bar
							core.View{
								Style: core.Style{Gap: 3},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
										Children: []core.Node{
											core.Text{Content: "公会经验", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
											core.Text{
												ContentFunc: func() string {
													g := a.activeGuild()
													if g == nil {
														return ""
													}
													return fmt.Sprintf("%d / %d", g.XP, max(uint32(1), g.NextXP))
												},
												Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
											},
										},
									},
									core.View{
										Style: core.Style{
											Height:       core.Pt(8),
											Background:   aeCreamPillBg,
											CornerRadius: 4,
											Overflow:     core.Hidden,
										},
										Children: []core.Node{
											core.View{
												StyleFunc: func() core.Style {
													pct := float32(0)
													if g := a.activeGuild(); g != nil && g.NextXP > 0 {
														pct = float32(g.XP) * 100 / float32(g.NextXP)
														if pct > 100 {
															pct = 100
														}
													}
													return core.Style{
														Width:        core.Pct(pct),
														Height:       core.Pt(8),
														Background:   aeGold,
														CornerRadius: 4,
													}
												},
											},
										},
									},
								},
							},
							// Metrics row: Funds, Contrib, CheckIns
							core.View{
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									Background:     aeCreamBg,
									BorderWidth:    1,
									BorderColor:    aeCreamBorder,
									CornerRadius:   10,
									Padding:        core.Symmetric(8, 10),
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{AlignItems: core.AlignCenter, Gap: 1},
										Children: []core.Node{
											core.Text{Content: "公会资金", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
											core.Text{
												TestID: "guild-funds-text",
												ContentFunc: func() string {
													if g := a.activeGuild(); g != nil {
														return fmt.Sprintf("%d", g.Funds)
													}
													return "0"
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 14, FontWeight: core.FontWeightBold},
											},
										},
									},
									core.View{
										Style: core.Style{AlignItems: core.AlignCenter, Gap: 1},
										Children: []core.Node{
											core.Text{Content: "我的贡献", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
											core.Text{
												TestID: "guild-modal-contrib",
												ContentFunc: func() string {
													if g := a.activeGuild(); g != nil {
														return fmt.Sprintf("%d", g.Contrib)
													}
													return "0"
												},
												Style: core.Style{Color: aeSuccessText, FontSize: 14, FontWeight: core.FontWeightBold},
											},
										},
									},
									core.View{
										Style: core.Style{AlignItems: core.AlignCenter, Gap: 1},
										Children: []core.Node{
											core.Text{Content: "累计签到", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
											core.Text{
												ContentFunc: func() string {
													if g := a.activeGuild(); g != nil {
														return fmt.Sprintf("%d 次", g.CheckInCount)
													}
													return "0 次"
												},
												Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold},
											},
										},
									},
								},
							},
						},
					},
					// Daily Check-in + Donate Gold + Leave
					base.Button{
						TestID: "guild-checkin-btn",
						OnPress: func(core.PressEvent) {
							a.sendGuildCmd(protocol.GuildActCheckIn)
						},
						StyleFunc: func() core.Style {
							done := false
							if g := a.activeGuild(); g != nil {
								done = g.CheckedInToday
							}
							bg := aeGold
							if done {
								bg = aeCreamPillBg
							}
							return core.Style{
								Background:   bg,
								BorderWidth:  1.2,
								BorderColor:  aeGoldBorder,
								CornerRadius: 999,
								Padding:      core.Symmetric(9, 14),
								AlignItems:   core.AlignCenter,
							}
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if g := a.activeGuild(); g != nil && g.CheckedInToday {
										return "今日已完成签到"
									}
									return "每日签到（+60 贡献 · +50 资金 · +20 金）"
								},
								StyleFunc: func() core.Style {
									col := aeGoldBtnText
									if g := a.activeGuild(); g != nil && g.CheckedInToday {
										col = aeTextSubOnCr
									}
									return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							base.Button{
								TestID: "guild-modal-donate-btn",
								OnPress: func(core.PressEvent) {
									a.achDonated = true
									a.sendGuildCmd(protocol.GuildActDonateGold)
									a.checkAchievements()
								},
								Style: core.Style{
									FlexGrow:     1,
									Background:   aeNavy,
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 14),
									AlignItems:   core.AlignCenter,
								},
								Children: []core.Node{
									core.Text{Content: "捐献 50 金（+100 贡献）", Style: core.Style{Color: aeNavyIvory, FontSize: 12, FontWeight: core.FontWeightBold}},
								},
							},
							creamLinePillBtn("guild-leave-btn", "退出公会", func() {
								a.sendGuildCmd(protocol.GuildActLeave)
							}),
						},
					},
				},
			},
			// Right: Notice + Active Perks summary
			core.View{
				Style: core.Style{Width: core.Pt(403), Gap: 10},
				Children: []core.Node{
					core.View{
						Style: creamCardStyle(core.All(14), 8),
						Children: []core.Node{
							core.Text{Content: "公会公告", Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold}},
							core.Text{
								TestID: "guild-notice-text",
								ContentFunc: func() string {
									if g := a.activeGuild(); g != nil && g.Notice != "" {
										return g.Notice
									}
									return "暂无公会公告"
								},
								Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12.5},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter},
								Children: []core.Node{
									base.Input{
										TestID:      "guild-notice-input",
										Placeholder: "输入新公告内容...",
										Value:       func() string { return a.guildNoticeDraft.Get() },
										OnChange:    func(v string) { a.guildNoticeDraft.Set(v) },
										Style: core.Style{
											FlexGrow:     1,
											Height:       core.Pt(34),
											Background:   aeCreamBg,
											BorderWidth:  1,
											BorderColor:  aeCreamInputBdr,
											CornerRadius: 9,
											Color:        aeNavy,
											FontSize:     12,
											Padding:      core.Symmetric(0, 10),
										},
									},
									navyPillBtn("guild-notice-btn", "发布公告", func() {
										txt := strings.TrimSpace(a.guildNoticeDraft.Get())
										if txt == "" || a.session == nil {
											return
										}
										_ = a.session.SendChat("/guild notice " + txt)
										a.guildNoticeDraft.Set("")
									}),
								},
							},
						},
					},
					core.View{
						Style: creamCardStyle(core.All(14), 8),
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{Content: "已激活的公会科技属性", Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold}},
									creamLinePillBtn("guild-goto-perks", "升级科技 →", func() { a.guildTab.Set(2) }),
								},
							},
							core.Text{
								TestID: "guild-active-buffs",
								ContentFunc: func() string {
									g := a.activeGuild()
									if g == nil {
										return "未加入公会"
									}
									hp := int(g.PerkLevels[0]) * 35
									pwr := int(g.PerkLevels[1]) * 8
									spd := float64(g.PerkLevels[2]) * 0.15
									crit := float64(g.PerkLevels[3]) * 1.5
									return fmt.Sprintf("最大生命 +%d  ·  攻击强度 +%d  ·  移动速度 +%.2f  ·  暴击率 +%.1f%%", hp, pwr, spd, crit)
								},
								Style: core.Style{Color: aeSuccessText, FontSize: 12.5, FontWeight: core.FontWeightBold},
							},
							core.Text{
								Content: "提示：通关任意难度秘境都会自动为公会提供额外资金、经验与个人贡献。",
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 11},
							},
						},
					},
				},
			},
		},
	}

	// Tab 1: Roster (Self + Guildmates)
	rosterRows := make([]core.Node, 0, len(a.realGuildMembers())+1)
	// Row 0: Local player
	rosterRows = append(rosterRows, core.View{
		Style: core.Style{
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween,
			Background:     aeCreamSelBg,
			BorderWidth:    1.4,
			BorderColor:    aeGoldBorder,
			CornerRadius:   11,
			Padding:        core.Symmetric(8, 12),
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: aeOnline}},
					core.Text{
						ContentFunc: func() string { return a.activeHeroName() + "（我）" },
						Style:       core.Style{Width: core.Pt(112), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
					},
					core.View{
						Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if g := a.activeGuild(); g != nil {
										return zhGuildRank(g.Rank)
									}
									return "成员"
								},
								Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							vm := a.hud.Get()
							return fmt.Sprintf("Lv.%d %s", max(uint16(1), vm.level), vm.className)
						},
						Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
					},
				},
			},
			core.Text{
				ContentFunc: func() string {
					if g := a.activeGuild(); g != nil {
						return fmt.Sprintf("贡献 %d", g.Contrib)
					}
					return "贡献 0"
				},
				Style: core.Style{Color: aeSuccessText, FontSize: 12, FontWeight: core.FontWeightBold},
			},
		},
	})
	// Real guildmates replicated by the server; fixed slots so the roster follows profile updates.
	member := func(idx int) (guildMember, bool) {
		ms := a.realGuildMembers()
		if idx >= len(ms) {
			return guildMember{}, false
		}
		return ms[idx], true
	}
	canManage := func() bool {
		g := a.activeGuild()
		return g != nil && g.Rank >= progression.GuildRankOfficer
	}
	for i := range protocol.MaxGuildRoster {
		idx := i
		rosterRows = append(rosterRows, core.Show{
			When: func() bool { _, ok := member(idx); return ok },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(8, 12),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										col := aeOffline
										if m, _ := member(idx); m.online {
											col = aeOnline
										}
										return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}
									},
								},
								core.Text{
									ContentFunc: func() string { m, _ := member(idx); return m.name },
									Style:       core.Style{Width: core.Pt(112), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.View{
									Style: core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string { m, _ := member(idx); return m.rank },
											Style:       core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold},
										},
									},
								},
								core.Text{
									ContentFunc: func() string {
										m, _ := member(idx)
										where := "离线"
										if m.online {
											where = m.zone
										}
										return fmt.Sprintf("Lv.%d %s · %s", m.level, m.class, where)
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								creamLinePillBtn(fmt.Sprintf("guild-whisper-%d", idx), "私聊", func() {
									m, _ := member(idx)
									a.chatDraft.Set("@" + m.name + " ")
									a.guildOpen.Set(false)
									a.chatOpen.Set(true)
								}),
								navyPillBtn(fmt.Sprintf("guild-party-%d", idx), "邀请入队", func() {
									m, _ := member(idx)
									if a.session != nil {
										_ = a.session.SendChat("/invite " + m.name)
									}
								}),
								core.Show{
									When: canManage,
									Then: func(*core.Scope) core.Node {
										return core.View{
											Style: core.Style{Direction: core.Row, Gap: 6},
											Children: []core.Node{
												creamLinePillBtn(fmt.Sprintf("guild-promote-%d", idx), "晋升", func() {
													m, _ := member(idx)
													a.sendGuildCmd(protocol.GuildActPromoteBase + uint8(m.rosterIdx))
												}),
												creamLinePillBtn(fmt.Sprintf("guild-demote-%d", idx), "降职", func() {
													m, _ := member(idx)
													a.sendGuildCmd(protocol.GuildActDemoteBase + uint8(m.rosterIdx))
												}),
												creamLinePillBtn(fmt.Sprintf("guild-kick-%d", idx), "移出", func() {
													m, _ := member(idx)
													a.sendGuildCmd(protocol.GuildActKickBase + uint8(m.rosterIdx))
												}),
												core.Show{
													When: func() bool { g, ok := a.extGuildDetail(); return ok && g.MyRank == progression.GuildRankLeader },
													Then: func(*core.Scope) core.Node {
														return creamLinePillBtn(fmt.Sprintf("guild-transfer-%d", idx), a.tr("social.guild.transfer"), func() {
															m, _ := member(idx)
															a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpGuildLeader, Name: m.name})
														})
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
		})
	}
	rosterTab := core.Scroll{
		Style: core.Style{MaxHeight: core.Pt(380)},
		Children: []core.Node{
			core.View{Style: core.Style{Gap: 7}, Children: rosterRows},
		},
	}

	// Tab 2: Guild Perks (2x2 real stat upgrade cards)
	perkCard := func(idx int) core.Node {
		pk := progression.GuildPerks[idx]
		return core.View{
			Style: core.Style{
				Width:        core.Pt(366),
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 13,
				Padding:      core.All(14),
				Gap:          6,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: pk.Name, Style: core.Style{Color: aeNavy, FontSize: 14.5, FontWeight: core.FontWeightBold}},
						core.View{
							Style: core.Style{Background: aeCreamSelBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
							Children: []core.Node{
								core.Text{
									TestID: fmt.Sprintf("guild-perk-lv-%d", idx),
									ContentFunc: func() string {
										lv := uint8(0)
										if g := a.activeGuild(); g != nil {
											lv = g.PerkLevels[idx]
										}
										return fmt.Sprintf("Lv.%d / %d", lv, progression.GuildMaxPerkLevel)
									},
									Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
				core.Text{Content: pk.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
				core.Text{
					ContentFunc: func() string {
						lv := uint8(0)
						if g := a.activeGuild(); g != nil {
							lv = g.PerkLevels[idx]
						}
						switch idx {
						case 0:
							return fmt.Sprintf("当前生效：最大生命 +%d（%s）", int(lv)*35, pk.BonusLabel)
						case 1:
							return fmt.Sprintf("当前生效：攻击强度 +%d（%s）", int(lv)*8, pk.BonusLabel)
						case 2:
							return fmt.Sprintf("当前生效：移动速度 +%.2f（%s）", float64(lv)*0.15, pk.BonusLabel)
						default:
							return fmt.Sprintf("当前生效：暴击率 +%.1f%%（%s）", float64(lv)*1.5, pk.BonusLabel)
						}
					},
					Style: core.Style{Color: aeSuccessText, FontSize: 11.5, FontWeight: core.FontWeightBold},
				},
				base.Button{
					TestID: fmt.Sprintf("guild-perk-%d", idx),
					OnPress: func(core.PressEvent) {
						a.sendGuildCmd(protocol.GuildActUpgradePerk0 + uint8(idx))
					},
					StyleFunc: func() core.Style {
						lv := uint8(0)
						funds := uint32(0)
						if g := a.activeGuild(); g != nil {
							lv = g.PerkLevels[idx]
							funds = g.Funds
						}
						cost := progression.GuildPerkUpgradeCost(lv)
						can := lv < progression.GuildMaxPerkLevel && funds >= cost
						bg := aeCreamPillBg
						if can {
							bg = aeNavy
						}
						return core.Style{
							Background:   bg,
							CornerRadius: 999,
							Padding:      core.Symmetric(8, 14),
							AlignItems:   core.AlignCenter,
						}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								lv := uint8(0)
								if g := a.activeGuild(); g != nil {
									lv = g.PerkLevels[idx]
								}
								if lv >= progression.GuildMaxPerkLevel {
									return "已满级"
								}
								return fmt.Sprintf("升级科技 · 消耗 %d 资金", progression.GuildPerkUpgradeCost(lv))
							},
							StyleFunc: func() core.Style {
								lv := uint8(0)
								funds := uint32(0)
								if g := a.activeGuild(); g != nil {
									lv = g.PerkLevels[idx]
									funds = g.Funds
								}
								col := aeTextSubOnCr
								if lv < progression.GuildMaxPerkLevel && funds >= progression.GuildPerkUpgradeCost(lv) {
									col = aeNavyIvory
								}
								return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	perksTab := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{Content: "公会科技对角色属性即时生效，并在秘境战斗中生效。", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}},
					core.Text{
						ContentFunc: func() string {
							if g := a.activeGuild(); g != nil {
								return fmt.Sprintf("可用公会资金：%d", g.Funds)
							}
							return "可用公会资金：0"
						},
						Style: core.Style{Color: aeGoldDarkText, FontSize: 13, FontWeight: core.FontWeightBold},
					},
				},
			},
			core.View{Style: core.Style{Direction: core.Row, Gap: 12}, Children: []core.Node{perkCard(0), perkCard(1)}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 12}, Children: []core.Node{perkCard(2), perkCard(3)}},
		},
	}

	// Tab 3: Guild Shop (2 rows x 3 real items with 3D icons & hover tooltips)
	shopCard := func(idx int) core.Node {
		it := progression.GuildShopItems[idx]
		_, borderCol, _ := zhItemRarity(a.bundle, it.ItemID)
		displayName := zhItemByID(a.bundle, it.ItemID)
		if it.Count > 1 {
			displayName = fmt.Sprintf("%s ×%d", displayName, it.Count)
		}
		return core.View{
			Style: core.Style{
				Width:        core.Pt(241),
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.All(11),
				Gap:          7,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
					Children: []core.Node{
						core.View{
							OnMouseEnter: func(ev core.MouseEvent) {
								a.setHoveredItem(itemHoverTarget{kind: hoverPreviewItem, slotIdx: 200 + idx, itemID: it.ItemID, pos: ev.PagePosition})
							},
							OnMouseMove: func(ev core.MouseEvent) {
								a.setHoveredItem(itemHoverTarget{kind: hoverPreviewItem, slotIdx: 200 + idx, itemID: it.ItemID, pos: ev.PagePosition})
							},
							OnMouseLeave: func(core.MouseEvent) {
								a.clearHoveredItem(hoverPreviewItem, 200+idx)
							},
							Style: core.Style{
								Width:          core.Pt(46),
								Height:         core.Pt(46),
								CornerRadius:   8,
								BorderWidth:    1.6,
								BorderColor:    borderCol,
								Background:     aeNavyDark,
								Overflow:       core.Hidden,
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Image{Source: itemIconSource(it.ItemID), Style: core.Style{Width: core.Pt(44), Height: core.Pt(44)}},
							},
						},
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{Content: displayName, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
								core.Text{Content: fmt.Sprintf("需公会 Lv.%d", it.MinGuildLv), Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5}},
							},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("guild-shop-%d", idx),
					OnPress: func(core.PressEvent) {
						a.sendGuildCmd(protocol.GuildActBuyShop0 + uint8(idx))
					},
					StyleFunc: func() core.Style {
						g := a.activeGuild()
						can := g != nil && g.Level >= it.MinGuildLv && g.Contrib >= it.ContribCost
						bg := aeCreamPillBg
						if can {
							bg = aeGold
						}
						return core.Style{
							Background:   bg,
							CornerRadius: 999,
							Padding:      core.Symmetric(7, 10),
							AlignItems:   core.AlignCenter,
						}
					},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("兑换 · %d 贡献", it.ContribCost),
							StyleFunc: func() core.Style {
								g := a.activeGuild()
								col := aeTextSubOnCr
								if g != nil && g.Level >= it.MinGuildLv && g.Contrib >= it.ContribCost {
									col = aeGoldBtnText
								}
								return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	shopTab := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{Content: "使用公会贡献兑换真实装备、饰品与消耗品（悬停图标查看属性）。", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}},
					core.Text{
						ContentFunc: func() string {
							if g := a.activeGuild(); g != nil {
								return fmt.Sprintf("我的可用贡献：%d 点", g.Contrib)
							}
							return "我的可用贡献：0 点"
						},
						Style: core.Style{Color: aeSuccessText, FontSize: 13, FontWeight: core.FontWeightBold},
					},
				},
			},
			core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: []core.Node{shopCard(0), shopCard(1), shopCard(2)}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: []core.Node{shopCard(3), shopCard(4), shopCard(5)}},
		},
	}

	inGuildView := core.View{
		Style: core.Style{FlexGrow: 1, Gap: 10},
		Children: []core.Node{
			core.Show{When: func() bool { return a.guildTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return overviewTab }},
			core.Show{When: func() bool { return a.guildTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return rosterTab }},
			core.Show{When: func() bool { return a.guildTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return perksTab }},
			core.Show{When: func() bool { return a.guildTab.Get() == 3 }, Then: func(*core.Scope) core.Node { return shopTab }},
			core.Show{When: func() bool { return a.guildTab.Get() == 4 }, Then: func(*core.Scope) core.Node { return a.guildBankTab() }},
		},
	}

	body := core.View{
		Style: core.Style{FlexGrow: 1},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.activeGuild() != nil },
				Then: func(*core.Scope) core.Node { return inGuildView },
				Else: func(*core.Scope) core.Node { return noGuildView },
			},
		},
	}

	return a.creamPanelWindow(
		"guild", "guild-modal", "guild-titlebar", "guild-close",
		"公会大厅",
		func() string {
			if g := a.activeGuild(); g != nil {
				return fmt.Sprintf("[%s] %s · Lv.%d · 资金 %d · 贡献 %d", g.Tag, g.Name, g.Level, g.Funds, g.Contrib)
			}
			return "加入圣殿公会或创立属于你的公会，解锁全员属性科技与专属商店"
		},
		[]creamTabSpec{
			{testID: "guild-tab-0", label: "总览", active: func() bool { return a.guildTab.Get() == 0 }, onTap: func() { a.guildTab.Set(0) }},
			{testID: "guild-tab-1", label: "成员", active: func() bool { return a.guildTab.Get() == 1 }, onTap: func() { a.guildTab.Set(1) }},
			{testID: "guild-tab-2", label: "科技", active: func() bool { return a.guildTab.Get() == 2 }, onTap: func() { a.guildTab.Set(2) }},
			{testID: "guild-tab-3", label: "商店", active: func() bool { return a.guildTab.Get() == 3 }, onTap: func() { a.guildTab.Set(3) }},
			{testID: "guild-tab-4", label: tr("social.guild.tab"), active: func() bool { return a.guildTab.Get() == 4 }, onTap: func() { a.guildTab.Set(4) }},
		},
		// 744 points of content (two fixed columns) plus creamPanelChrome.
		805, 520, core.Point{},
		func() { a.guildOpen.Set(false) },
		body,
	)
}
