package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// pendingPartyInviteFrom names the player whose party invite waits for this character's answer (SocialView.PartyInviteFrom), or "".
func (a *clientApp) pendingPartyInviteFrom() string {
	if prof := a.profileSig.Get(); prof != nil && prof.Social != nil {
		return prof.Social.PartyInviteFrom
	}
	return ""
}

func partyInvitePromptText(from string) string {
	return zhName(from) + " 邀请你加入队伍"
}

// respondPartyInvite answers the pending party invite through the server's /accept and /decline chat commands.
func (a *clientApp) respondPartyInvite(accept bool) {
	if a.session == nil {
		return
	}
	cmd := "/decline"
	if accept {
		cmd = "/accept"
	}
	_ = a.session.SendChat(cmd)
}

func zhPartyRole(classIdx uint8) (label string, bg, border, fg core.Color) {
	switch classIdx % 3 {
	case 0:
		return "坦克", core.RGB(0xfef3c7), core.RGB(0xd97706), core.RGB(0x92400e)
	case 1:
		return "治疗", core.RGB(0xdcfce7), core.RGB(0x16a34a), core.RGB(0x166534)
	default:
		return "输出", core.RGB(0xede9fe), core.RGB(0x7c3aed), core.RGB(0x5b21b6)
	}
}

func zhPartyLootMode(mode uint8) string {
	if progression.NormalizePartyLootMode(mode) == progression.PartyLootNeedGreed {
		return "需求优先"
	}
	return "个人拾取"
}

func (a *clientApp) activeParty() *protocol.PartyView {
	prof := a.profileSig.Get()
	if prof == nil || prof.Party == nil || prof.Party.Name == "" {
		return nil
	}
	return prof.Party
}

// hubPartyCompanionRow renders one recruited party companion under the Hub player
// frame so players immediately see their active squad before entering a dungeon.
func (a *clientApp) hubPartyCompanionRow(idx int) core.Node {
	return core.Show{
		When: func() bool {
			pv := a.activeParty()
			return pv != nil && idx < len(pv.Members)
		},
		Then: func(*core.Scope) core.Node {
			return base.Button{
				TestID: fmt.Sprintf("hud-party-comp-%d", idx),
				OnPress: func(core.PressEvent) {
					a.closeAllModals()
					a.partyTab.Set(0)
					a.partyOpen.Set(true)
				},
				Style: core.Style{
					Width:        core.Pt(218),
					Background:   core.RGBA(0x0f172a, 0.82),
					BorderWidth:  1,
					BorderColor:  aeHudGoldBorder,
					CornerRadius: 8,
					Padding:      core.Symmetric(4, 8),
					Gap:          2,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									pv := a.activeParty()
									if pv == nil || idx >= len(pv.Members) {
										return ""
									}
									m := pv.Members[idx]
									roleLbl, _, _, _ := zhPartyRole(m.Class)
									if m.Realm != "" && m.Realm != progression.LocalRealmName {
										return fmt.Sprintf("[%s] %s · %s", roleLbl, m.Name, m.Realm)
									}
									return fmt.Sprintf("[%s] %s", roleLbl, m.Name)
								},
								Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold},
							},
							core.Text{
								ContentFunc: func() string {
									pv := a.activeParty()
									if pv == nil || idx >= len(pv.Members) {
										return ""
									}
									m := pv.Members[idx]
									return fmt.Sprintf("Lv.%d · 就绪", m.Level)
								},
								Style: core.Style{Color: core.RGB(0x4ade80), FontSize: 9.5, FontWeight: core.FontWeightSemibold},
							},
						},
					},
				},
			}
		},
	}
}

// partyDetailCard shows the real party or raid group from the server registry (members in every room, ready check answers, the 5-minute reconnect grace) with the leader's controls: ready check, raid conversion, leader transfer and kick.
func (a *clientApp) partyDetailCard() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		d, _ := a.extPartyDetail()
		self := a.activeHeroName()
		isLeader := strings.EqualFold(d.Leader, self)
		kind := a.tr("social.party.party")
		if d.Raid {
			kind = a.tr("social.party.raid")
		}
		head := a.tr("social.party.size", kind, len(d.Members), d.Cap)
		if d.ReadyLeft > 0 {
			head += " · " + a.tr("social.party.readyleft", d.ReadyLeft)
		}
		var actions []core.Node
		if isLeader {
			actions = append(actions, socialSmallBtn("party-ready-check", a.tr("social.party.ready"), func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyReady})
			}))
			if d.Raid {
				if len(d.Members) <= 5 {
					actions = append(actions, socialSmallBtn("party-to-party", a.tr("social.party.toParty"), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyRaid, A: 0})
					}))
				}
			} else {
				actions = append(actions, socialSmallBtn("party-to-raid", a.tr("social.party.toRaid"), func() {
					a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyRaid, A: 1})
				}))
			}
		} else if d.ReadyLeft > 0 {
			actions = append(actions,
				socialSmallBtn("party-ready-yes", a.tr("social.party.yes"), func() {
					a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyReadyVote, A: 1})
				}),
				socialSmallBtn("party-ready-no", a.tr("social.party.no"), func() {
					a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyReadyVote, A: 0})
				}))
		}
		chips := make([]core.Node, 0, len(d.Members))
		for i, m := range d.Members {
			name := m.Name
			status := ""
			switch m.Ready {
			case protocol.ReadyYes:
				status = a.tr("social.party.yes")
			case protocol.ReadyNo:
				status = a.tr("social.party.no")
			default:
				if d.ReadyLeft > 0 {
					status = a.tr("social.party.wait")
				}
			}
			if !m.Online {
				status = a.tr("social.party.offline")
			}
			label := fmt.Sprintf("%s Lv.%d", zhName(name), max(1, m.Level))
			if i == 0 {
				label = "★ " + label
			}
			kids := []core.Node{core.Text{Content: label, Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}}}
			if status != "" {
				kids = append(kids, core.Text{Content: status, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}})
			}
			if isLeader && i > 0 {
				kids = append(kids,
					socialSmallBtn(fmt.Sprintf("party-leader-%d", i), a.tr("social.party.leader"), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyLeader, Name: name})
					}),
					socialSmallBtn(fmt.Sprintf("party-kick-%d", i), a.tr("social.party.kick"), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpPartyKick, Name: name})
					}))
			}
			chips = append(chips, core.View{
				TestID:   fmt.Sprintf("party-detail-member-%d", i),
				Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
				Children: kids,
			})
		}
		return core.View{
			TestID: "party-detail",
			Style:  core.Style{Gap: 6, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 12, Padding: core.Symmetric(8, 11)},
			Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8}, Children: []core.Node{
					core.Text{TestID: "party-detail-head", Content: head, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
					core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: actions},
				}},
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: chips},
			},
		}
	})
}

func (a *clientApp) sendPartyCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdPartyAction, Arg: arg})
}

func (a *clientApp) partyRoleCoverage() (hasTank, hasHealer, hasDPS bool) {
	pv := a.activeParty()
	if pv == nil {
		return false, false, false
	}
	mark := func(cls uint8) {
		switch cls % 3 {
		case 0:
			hasTank = true
		case 1:
			hasHealer = true
		default:
			hasDPS = true
		}
	}
	mark(a.activeClassIdx())
	for _, m := range pv.Members {
		mark(m.Class)
	}
	return hasTank, hasHealer, hasDPS
}

func (a *clientApp) partyModal() core.Node {
	// --- State A: Not in a Party (Public Recruitment Board + Create Party) ---
	pubCards := make([]core.Node, len(progression.PublicParties))
	for i, pub := range progression.PublicParties {
		idx := i
		p := pub
		pubCards[i] = core.View{
			Style: core.Style{
				Width:          core.Pt(446),
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   12,
				Padding:        core.Symmetric(10, 14),
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 3},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
							Children: []core.Node{
								core.Text{Content: p.Title, Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold}},
								core.View{
									Style: core.Style{Background: aeCreamSelBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(1, 8)},
									Children: []core.Node{
										core.Text{
											Content: fmt.Sprintf("%s · %d/5", dungeonDifficultyLabel(p.TargetDiff), len(p.Members)),
											Style:   core.Style{Color: aeGoldDarkText, FontSize: 10.5, FontWeight: core.FontWeightBold},
										},
									},
								},
							},
						},
						core.Text{Content: p.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
						core.Text{
							Content: fmt.Sprintf("目标：%s · 分配：%s", dungeonWingDisplayName(p.TargetWing), zhPartyLootMode(p.LootMode)),
							Style:   core.Style{Color: aeTextSubOnCr, FontSize: 10.5},
						},
					},
				},
				navyPillBtn(fmt.Sprintf("party-join-%d", idx), "申请加入", func() {
					a.sendPartyCmd(protocol.PartyActJoinPublic0 + uint8(idx))
					a.partyTab.Set(0)
				}),
			},
		}
	}

	noPartyView := core.View{
		Style: core.Style{Direction: core.Row, Gap: 14},
		Children: []core.Node{
			core.View{
				Style: core.Style{Width: core.Pt(448), Gap: 9},
				Children: append([]core.Node{
					core.Text{Content: "公共招募大厅", Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold}},
				}, pubCards...),
			},
			core.View{
				Style: core.Style{
					Width:        core.Pt(282),
					Background:   aeCreamCard,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 14,
					Padding:      core.All(15),
					Gap:          10,
				},
				Children: []core.Node{
					core.Text{Content: "创建冒险小队", Style: core.Style{Color: aeNavy, FontSize: 15.5, FontWeight: core.FontWeightBold}},
					core.Text{
						Content: "自建 5 人冒险小队，可自由招募圣殿伙伴或邀请在线好友并肩作战，实时激活队伍共鸣加成。",
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
					},
					core.View{
						Style: core.Style{
							Background:   aeCreamBg,
							BorderWidth:  1,
							BorderColor:  aeCreamBorder,
							CornerRadius: 10,
							Padding:      core.All(10),
							Gap:          4,
						},
						Children: []core.Node{
							core.Text{Content: "队伍共鸣加成", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
							core.Text{Content: "· 每名队友：+15 最大生命 · +3 攻击", Style: core.Style{Color: core.RGB(0x15803d), FontSize: 11, FontWeight: core.FontWeightSemibold}},
							core.Text{Content: "· 铁三角（坦+奶+输）：额外 +40 生命 +10 攻击 +3% 暴击", Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightSemibold}},
						},
					},
					goldPillBtn("party-quick-trinity-btn", "一键铁三角组队", func() {
						a.sendPartyCmd(protocol.PartyActAutoFill)
						a.partyTab.Set(0)
					}),
					navyPillBtn("party-open-xrealm-btn", "AI 练习小队", func() {
						a.openCrossRealmFinder()
					}),
					creamLinePillBtn("party-random-lfg-btn", "随机副本匹配", func() {
						a.openRandomDungeonFinder()
					}),
					creamLinePillBtn("party-create-btn", "创建空队伍", func() {
						a.sendPartyCmd(protocol.PartyActCreate)
						a.partyTab.Set(0)
					}),
				},
			},
		},
	}

	// --- State B: In a Party (Tab 0: Roster & Launch, Tab 1: Recruit Companions & Friends) ---

	rolePill := func(role uint8, activeFn func() bool) core.Node {
		lbl, bg, border, fg := zhPartyRole(role)
		return core.View{
			StyleFunc: func() core.Style {
				if activeFn() {
					return core.Style{
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  border,
						CornerRadius: 999,
						Padding:      core.Symmetric(2, 9),
					}
				}
				return core.Style{
					Background:   aeCreamBg,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 999,
					Padding:      core.Symmetric(2, 9),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						if activeFn() {
							return lbl + " ✓"
						}
						return lbl + " 缺"
					},
					StyleFunc: func() core.Style {
						col := aeTextSubOnCr
						if activeFn() {
							col = fg
						}
						return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	// Party Roster rows: Row 0 = Local Player (Leader), Rows 1..4 = Recruited Members
	memberRow := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				pv := a.activeParty()
				return pv != nil && idx < len(pv.Members)
			},
			Then: func(*core.Scope) core.Node {
				getMem := func() (protocol.PartyMemberView, bool) {
					pv := a.activeParty()
					if pv == nil || idx >= len(pv.Members) {
						return protocol.PartyMemberView{}, false
					}
					return pv.Members[idx], true
				}
				return core.View{
					TestID: fmt.Sprintf("party-roster-%d", idx),
					Style: core.Style{
						Width:          core.Pt(736),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(7, 12),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9},
							Children: []core.Node{
								core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: core.RGB(0x2f9e5b)}},
								core.Text{
									ContentFunc: func() string {
										if m, ok := getMem(); ok {
											return m.Name
										}
										return ""
									},
									Style: core.Style{Width: core.Pt(92), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.View{
									StyleFunc: func() core.Style {
										cls := uint8(0)
										if m, ok := getMem(); ok {
											cls = m.Class
										}
										_, bg, bdr, _ := zhPartyRole(cls)
										return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(2, 8)}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												cls := uint8(0)
												if m, ok := getMem(); ok {
													cls = m.Class
												}
												lbl, _, _, _ := zhPartyRole(cls)
												return lbl
											},
											StyleFunc: func() core.Style {
												cls := uint8(0)
												if m, ok := getMem(); ok {
													cls = m.Class
												}
												_, _, _, fg := zhPartyRole(cls)
												return core.Style{Color: fg, FontSize: 10.5, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
								core.Text{
									ContentFunc: func() string {
										if m, ok := getMem(); ok {
											return fmt.Sprintf("Lv.%d %s", m.Level, zhClassShort(m.Class))
										}
										return ""
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
								},
								core.View{
									StyleFunc: func() core.Style {
										realm := progression.LocalRealmName
										if m, ok := getMem(); ok && m.Realm != "" {
											realm = m.Realm
										}
										rBg, rBdr, _ := realmAccentColor(realm)
										return core.Style{Background: rBg, BorderWidth: 1, BorderColor: rBdr, CornerRadius: 999, Padding: core.Symmetric(1, 7)}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if m, ok := getMem(); ok && m.Realm != "" {
													return m.Realm
												}
												return progression.LocalRealmName
											},
											StyleFunc: func() core.Style {
												realm := progression.LocalRealmName
												if m, ok := getMem(); ok && m.Realm != "" {
													realm = m.Realm
												}
												_, _, rFg := realmAccentColor(realm)
												return core.Style{Color: rFg, FontSize: 9.5, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										if m, ok := getMem(); ok && m.Ready {
											return "已就绪 ✓"
										}
										return "待确认"
									},
									Style: core.Style{Color: core.RGB(0x15803d), FontSize: 11.5, FontWeight: core.FontWeightBold},
								},
								base.Button{
									TestID: fmt.Sprintf("party-kick-%d", idx),
									OnPress: func(core.PressEvent) {
										a.sendPartyCmd(protocol.PartyActKickBase + uint8(idx))
									},
									Style: core.Style{
										Background:   aeCreamBg,
										BorderWidth:  1,
										BorderColor:  core.RGB(0xfca5a5),
										CornerRadius: 999,
										Padding:      core.Symmetric(4, 10),
									},
									Children: []core.Node{
										core.Text{Content: "移出", Style: core.Style{Color: core.RGB(0xb91c1c), FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				}
			},
		}
	}

	wingChip := func(w uint8, label string) core.Node {
		return base.Button{
			TestID:  fmt.Sprintf("party-wing-%d", w),
			OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActSetWingBase + w) },
			StyleFunc: func() core.Style {
				sel := false
				if pv := a.activeParty(); pv != nil && pv.TargetWing == w {
					sel = true
				}
				bg := aeCreamCard
				bdr := aeCreamBorder
				if sel {
					bg = aeNavy
					bdr = aeNavy
				}
				return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(5, 12)}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if pv := a.activeParty(); pv != nil && pv.TargetWing == w {
							col = aeNavyIvory
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	diffChip := func(d uint8, label string) core.Node {
		return base.Button{
			TestID:  fmt.Sprintf("party-diff-%d", d),
			OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActSetDiffBase + d) },
			StyleFunc: func() core.Style {
				sel := false
				if pv := a.activeParty(); pv != nil && pv.TargetDiff == d {
					sel = true
				}
				bg := aeCreamCard
				bdr := aeCreamBorder
				if sel {
					bg = aeCreamSelBg
					bdr = aeGoldBorder
				}
				return core.Style{Background: bg, BorderWidth: 1.4, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(5, 11)}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if pv := a.activeParty(); pv != nil && pv.TargetDiff == d {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	rosterTab := core.View{
		Style: core.Style{Gap: 9},
		Children: []core.Node{
			// Top Summary Bar: Roles + Synergy Buff + Loot Mode
			core.View{
				Style: core.Style{
					Width:          core.Pt(744),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     aeCreamCard,
					BorderWidth:    1,
					BorderColor:    aeCreamBorder,
					CornerRadius:   12,
					Padding:        core.Symmetric(8, 12),
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							rolePill(0, func() bool { t, _, _ := a.partyRoleCoverage(); return t }),
							rolePill(1, func() bool { _, h, _ := a.partyRoleCoverage(); return h }),
							rolePill(2, func() bool { _, _, d := a.partyRoleCoverage(); return d }),
							core.Text{
								TestID: "party-synergy-text",
								ContentFunc: func() string {
									pv := a.activeParty()
									if pv == nil || len(pv.Members) == 0 {
										return "招募队友激活队伍共鸣"
									}
									n := len(pv.Members)
									hp := n * 15
									pwr := n * 3
									if pv.HasTrinity {
										return fmt.Sprintf("铁三角共鸣 +%d生命 +%d攻击 +3%%暴击", hp+40, pwr+10)
									}
									return fmt.Sprintf("小队共鸣 +%d生命 +%d攻击", hp, pwr)
								},
								Style: core.Style{Color: core.RGB(0x15803d), FontSize: 11.5, FontWeight: core.FontWeightBold, Padding: core.Edges{Left: 4}},
							},
						},
					},
					base.Button{
						TestID:  "party-loot-btn",
						OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActCycleLoot) },
						Style: core.Style{
							Background:   aeCreamBg,
							BorderWidth:  1,
							BorderColor:  aeCreamBorder,
							CornerRadius: 999,
							Padding:      core.Symmetric(4, 11),
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									mode := uint8(1)
									if pv := a.activeParty(); pv != nil {
										mode = pv.LootMode
									}
									return "分配：" + zhPartyLootMode(mode)
								},
								Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
				},
			},
			// Roster Rows (Leader + up to 9 companions in scrollable view for 10-man Raid support)
			core.Scroll{
				TestID: "party-roster-scroll",
				Style:  core.Style{Height: core.Pt(218)},
				Children: []core.Node{
					core.View{
						Style: core.Style{Gap: 5},
						Children: []core.Node{
							// Row 0: Local Player (Leader)
							core.View{
								Style: core.Style{
									Width:          core.Pt(736),
									Direction:      core.Row,
									AlignItems:     core.AlignCenter,
									JustifyContent: core.JustifySpaceBetween,
									Background:     aeCreamSelBg,
									BorderWidth:    1.4,
									BorderColor:    aeGoldBorder,
									CornerRadius:   11,
									Padding:        core.Symmetric(7, 12),
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9},
										Children: []core.Node{
											core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: core.RGB(0x2f9e5b)}},
											core.Text{
												ContentFunc: func() string { return a.activeHeroName() },
												Style:       core.Style{Width: core.Pt(92), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
											},
											core.View{
												Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
												Children: []core.Node{
													core.Text{Content: "队长", Style: core.Style{Color: aeGoldBtnText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
												},
											},
											core.Text{
												ContentFunc: func() string {
													vm := a.hud.Get()
													return fmt.Sprintf("Lv.%d %s", max(uint16(1), vm.level), vm.className)
												},
												Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
											},
											core.View{
												Style: core.Style{Background: aeCreamBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
												Children: []core.Node{
													core.Text{Content: progression.LocalRealmName, Style: core.Style{Color: aeGoldDarkText, FontSize: 9.5, FontWeight: core.FontWeightBold}},
												},
											},
										},
									},
									core.Text{Content: "已就绪 ✓", Style: core.Style{Color: core.RGB(0x15803d), FontSize: 11.5, FontWeight: core.FontWeightBold}},
								},
							},
							memberRow(0),
							memberRow(1),
							memberRow(2),
							memberRow(3),
							memberRow(4),
							memberRow(5),
							memberRow(6),
							memberRow(7),
							memberRow(8),
						},
					},
				},
			},
			// Target Dungeon + Difficulty selector bar
			core.View{
				Style: core.Style{
					Width:          core.Pt(744),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     aeCreamCard,
					BorderWidth:    1,
					BorderColor:    aeCreamBorder,
					CornerRadius:   12,
					Padding:        core.Symmetric(7, 11),
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
						Children: []core.Node{
							core.Text{Content: "目标", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
							wingChip(0, "潮汐神殿"),
							wingChip(1, "寒霜圣殿"),
							wingChip(2, "星陨圣殿"),
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
						Children: []core.Node{
							core.Text{Content: "难度", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
							diffChip(0, "普通"),
							diffChip(1, "英雄"),
							diffChip(2, "史诗"),
							diffChip(3, "M+"),
						},
					},
				},
			},
			// Bottom Action Bar
			core.View{
				Style: core.Style{Width: core.Pt(744), Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							navyPillBtn("party-autofill-btn", "补齐铁三角", func() { a.sendPartyCmd(protocol.PartyActAutoFill) }),
							navyPillBtn("party-xrealm-fill-btn", "AI 补员", func() { a.sendPartyCmd(protocol.PartyActXRealmFill) }),
							creamLinePillBtn("party-roster-xrealm-btn", "练习小队", func() { a.openCrossRealmFinder() }),
							creamLinePillBtn("party-ready-btn", "就位确认", func() { a.sendPartyCmd(protocol.PartyActReadyCheck) }),
							creamLinePillBtn("party-goto-recruit-btn", "招募 →", func() { a.partyTab.Set(1) }),
							creamLinePillBtn("party-leave-btn", "离队", func() { a.sendPartyCmd(protocol.PartyActLeave) }),
						},
					},
					goldPillBtn("party-launch-btn", "全队出发", func() {
						a.closeAllModals()
						a.sendPartyCmd(protocol.PartyActLaunch)
					}),
				},
			},
		},
	}

	// Tab 1: Recruit Sanctuary Companions & Online Friends
	isInPartyByName := func(name string) bool {
		pv := a.activeParty()
		if pv == nil {
			return false
		}
		for _, m := range pv.Members {
			if strings.EqualFold(m.Name, name) {
				return true
			}
		}
		return false
	}

	companionRows := make([]core.Node, len(progression.PartyRecruitPool))
	for i, c := range progression.PartyRecruitPool {
		idx := i
		comp := c
		lbl, bg, bdr, fg := zhPartyRole(comp.Class)
		companionRows[i] = core.View{
			Style: core.Style{
				Width:          core.Pt(372),
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   11,
				Padding:        core.Symmetric(7, 11),
				Gap:            8,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								core.Text{Content: comp.Name, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
								core.View{
									Style: core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
									Children: []core.Node{
										core.Text{Content: lbl, Style: core.Style{Color: fg, FontSize: 10, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: fmt.Sprintf("Lv.%d", comp.Level), Style: core.Style{Color: aeTextSubOnCr, FontSize: 11}},
							},
						},
						core.Text{Content: comp.Specialty, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("party-recruit-%d", idx),
					OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActRecruitBase + uint8(idx)) },
					StyleFunc: func() core.Style {
						joined := isInPartyByName(comp.Name)
						btnBg := aeNavy
						if joined {
							btnBg = aeCreamPillBg
						}
						return core.Style{Background: btnBg, CornerRadius: 999, Padding: core.Symmetric(5, 11)}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if isInPartyByName(comp.Name) {
									return "已在队"
								}
								return "招募"
							},
							StyleFunc: func() core.Style {
								col := aeNavyIvory
								if isInPartyByName(comp.Name) {
									col = aeTextSubOnCr
								}
								return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	friendInviteRow := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				prof := a.profileSig.Get()
				if prof == nil || idx >= len(prof.Friends) {
					return false
				}
				f := prof.Friends[idx]
				return !f.Blocked && f.Online
			},
			Then: func(*core.Scope) core.Node {
				getF := func() (protocol.FriendView, bool) {
					prof := a.profileSig.Get()
					if prof == nil || idx >= len(prof.Friends) {
						return protocol.FriendView{}, false
					}
					return prof.Friends[idx], true
				}
				return core.View{
					Style: core.Style{
						Width:          core.Pt(348),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(7, 11),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
							Children: []core.Node{
								core.View{Style: core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4, Background: core.RGB(0x2f9e5b)}},
								core.Text{
									ContentFunc: func() string {
										if f, ok := getF(); ok {
											return f.Name
										}
										return ""
									},
									Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										if f, ok := getF(); ok {
											return fmt.Sprintf("Lv.%d %s", f.Level, zhClassShort(f.Class))
										}
										return ""
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11},
								},
							},
						},
						base.Button{
							TestID: fmt.Sprintf("party-inv-friend-%d", idx),
							OnPress: func(core.PressEvent) {
								if f, ok := getF(); ok && a.session != nil && !isInPartyByName(f.Name) {
									_ = a.session.SendChat("/party invite " + f.Name)
								}
							},
							StyleFunc: func() core.Style {
								joined := false
								if f, ok := getF(); ok {
									joined = isInPartyByName(f.Name)
								}
								btnBg := aeGold
								if joined {
									btnBg = aeCreamPillBg
								}
								return core.Style{Background: btnBg, CornerRadius: 999, Padding: core.Symmetric(5, 11)}
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										if f, ok := getF(); ok && isInPartyByName(f.Name) {
											return "已在队"
										}
										return "邀请入队"
									},
									StyleFunc: func() core.Style {
										col := aeGoldBtnText
										if f, ok := getF(); ok && isInPartyByName(f.Name) {
											col = aeTextSubOnCr
										}
										return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	friendInvNodes := make([]core.Node, 8)
	for i := range 8 {
		friendInvNodes[i] = friendInviteRow(i)
	}

	recruitTab := core.View{
		Style: core.Style{Direction: core.Row, Gap: 14},
		Children: []core.Node{
			core.View{
				Style: core.Style{Width: core.Pt(378), Gap: 7},
				Children: []core.Node{
					core.Text{Content: "圣殿助战伙伴（点击立即入队）", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
					core.Scroll{
						Style: core.Style{MaxHeight: core.Pt(355)},
						Children: []core.Node{
							core.View{Style: core.Style{Gap: 6}, Children: companionRows},
						},
					},
				},
			},
			core.View{
				Style: core.Style{Width: core.Pt(352), Gap: 7},
				Children: []core.Node{
					core.Text{Content: "在线好友（实时同步好友列表）", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
					core.Scroll{
						Style: core.Style{MaxHeight: core.Pt(355)},
						Children: []core.Node{
							core.View{Style: core.Style{Gap: 6}, Children: friendInvNodes},
						},
					},
				},
			},
		},
	}

	inPartyView := core.View{
		Style: core.Style{FlexGrow: 1, Gap: 8},
		Children: []core.Node{
			core.Show{
				When: func() bool { _, ok := a.extPartyDetail(); return ok && a.partyTab.Get() == 0 },
				Then: func(*core.Scope) core.Node { return a.partyDetailCard() },
			},
			core.Show{When: func() bool { return a.partyTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return rosterTab }},
			core.Show{When: func() bool { return a.partyTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return recruitTab }},
		},
	}

	body := core.View{
		Style: core.Style{FlexGrow: 1},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.activeParty() != nil },
				Then: func(*core.Scope) core.Node { return inPartyView },
				Else: func(*core.Scope) core.Node { return noPartyView },
			},
		},
	}

	return a.creamPanelWindow(
		"party", "party-modal", "party-titlebar", "party-close",
		"组队大厅",
		func() string {
			if pv := a.activeParty(); pv != nil {
				capSize := 5
				if pv.IsRaid {
					capSize = 10
				}
				xTag := ""
				if pv.CrossRealm {
					xTag = "[AI 练习] "
				}
				return fmt.Sprintf("%s%s · %d / %d 人 · 目标：%s（%s）",
					xTag, pv.Name, len(pv.Members)+1, capSize,
					dungeonWingDisplayName(pv.TargetWing), dungeonDifficultyLabel(pv.TargetDiff))
			}
			return "创建 5 人小队 / 10 人团队或加入 AI 练习小队，共享队伍共鸣加成"
		},
		[]creamTabSpec{
			{testID: "party-tab-0", label: "我的队伍", active: func() bool { return a.partyTab.Get() == 0 }, onTap: func() { a.partyTab.Set(0) }},
			{testID: "party-tab-1", label: "招募队友", active: func() bool { return a.partyTab.Get() == 1 }, onTap: func() { a.partyTab.Set(1) }},
		},
		// 744 points of content (the widest rows) plus creamPanelChrome.
		805, 530, core.Point{},
		func() { a.partyOpen.Set(false) },
		body,
	)
}
