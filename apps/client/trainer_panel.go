package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) trainerModal() core.Node {
	makeSkillCard := func(slotIdx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("trainer-skill-%d", slotIdx),
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pct(48),
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.All(10),
				Gap:          5,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								curCls := a.bundle.ClassByIndex(a.activeClassIdx())
								if slotIdx >= len(curCls.Skills) {
									return ""
								}
								elemTag, _ := skillElementTag(curCls.Skills[slotIdx].Element)
								return fmt.Sprintf("%s  [%s]", zhSkill(curCls.Skills[slotIdx]), elemTag)
							},
							Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							TestID: fmt.Sprintf("trainer-skill-rank-%d", slotIdx),
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								r := uint8(1)
								if prof != nil && prof.SkillRanks[slotIdx] > 0 {
									r = prof.SkillRanks[slotIdx]
								}
								return fmt.Sprintf("Lv.%d/%d", r, progression.MaxSkillRank)
							},
							Style: core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						curCls := a.bundle.ClassByIndex(a.activeClassIdx())
						if slotIdx >= len(curCls.Skills) {
							return ""
						}
						return curCls.Skills[slotIdx].Description
					},
					Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
				},
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 2}},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								r := 1
								if prof != nil && prof.SkillRanks[slotIdx] > 0 {
									r = int(prof.SkillRanks[slotIdx])
								}
								return fmt.Sprintf("当前威力 +%d%%", (r-1)*12)
							},
							Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
						},
						base.Button{
							TestID: fmt.Sprintf("trainer-upgrade-%d", slotIdx),
							OnPress: func(core.PressEvent) {
								if a.session != nil {
									_ = a.session.SendCommand(protocol.Command{
										Kind: protocol.CmdTrainerAction,
										Arg:  protocol.TrainerActUpgradeSkillBase + uint8(slotIdx),
									})
								}
							},
							StyleFunc: func() core.Style {
								prof := a.profileSig.Get()
								r := 1
								if prof != nil && prof.SkillRanks[slotIdx] > 0 {
									r = int(prof.SkillRanks[slotIdx])
								}
								bg := aeGold
								if r >= progression.MaxSkillRank {
									bg = aeCreamPillBg
								}
								return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 11)}
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										r := 1
										if prof != nil && prof.SkillRanks[slotIdx] > 0 {
											r = int(prof.SkillRanks[slotIdx])
										}
										if r >= progression.MaxSkillRank {
											return "已满级"
										}
										return fmt.Sprintf("进修 (%dG + %d碎)", 50+(r-1)*45, 1+(r-1))
									},
									Style: core.Style{Color: aeGoldBtnText, FontSize: 10.5, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
			},
		}
	}

	makeTalentCard := func(tIdx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("trainer-talent-%d", tIdx),
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pct(48),
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.All(10),
				Gap:          5,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								curCls := a.bundle.ClassByIndex(a.activeClassIdx())
								ts := a.bundle.TalentsForClass(curCls.ID)
								if tIdx >= len(ts) {
									return ""
								}
								return ts[tIdx].Name
							},
							Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								curCls := a.bundle.ClassByIndex(a.activeClassIdx())
								ts := a.bundle.TalentsForClass(curCls.ID)
								maxR := 3
								if tIdx < len(ts) && ts[tIdx].MaxRank > 0 {
									maxR = ts[tIdx].MaxRank
								}
								prof := a.profileSig.Get()
								r := uint8(0)
								if prof != nil {
									r = prof.TalentRanks[tIdx]
								}
								return fmt.Sprintf("%d / %d", r, maxR)
							},
							Style: core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						curCls := a.bundle.ClassByIndex(a.activeClassIdx())
						ts := a.bundle.TalentsForClass(curCls.ID)
						if tIdx >= len(ts) {
							return ""
						}
						return ts[tIdx].Description
					},
					Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
				},
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyEnd},
					Children: []core.Node{
						base.Button{
							TestID: fmt.Sprintf("trainer-learn-talent-%d", tIdx),
							OnPress: func(core.PressEvent) {
								if a.session != nil {
									_ = a.session.SendCommand(protocol.Command{
										Kind: protocol.CmdTrainerAction,
										Arg:  protocol.TrainerActLearnTalentBase + uint8(tIdx),
									})
								}
							},
							StyleFunc: func() core.Style {
								prof := a.profileSig.Get()
								bg := aeCreamPillBg
								if prof != nil && prof.TalentPoints > 0 {
									bg = aeGold
								}
								return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 12)}
							},
							Children: []core.Node{
								core.Text{Content: "导师指导 +1", Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				},
			},
		}
	}

	makeClassCard := func(classIdx uint8, title, roleBadge, desc string) core.Node {
		return core.View{
			TestID: fmt.Sprintf("trainer-class-%d", classIdx),
			StyleFunc: func() core.Style {
				active := a.activeClassIdx() == classIdx
				border := aeCreamBorder
				bg := aeCreamCard
				if active {
					border = aeGold
					bg = core.RGB(0xfef7e4)
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1.4,
					BorderColor:  border,
					CornerRadius: 13,
					Padding:      core.All(12),
					Gap:          7,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: title, Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold}},
						creamPillBadge(roleBadge, aeNavy, aeNavyIvory),
					},
				},
				core.Text{Content: desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
				base.Button{
					TestID: fmt.Sprintf("trainer-switch-class-%d", classIdx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{
								Kind: protocol.CmdTrainerAction,
								Arg:  protocol.TrainerActSwitchClassBase + classIdx,
							})
						}
					},
					StyleFunc: func() core.Style {
						bg := aeGold
						if a.activeClassIdx() == classIdx {
							bg = aeCreamPillBg
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 12), AlignItems: core.AlignCenter}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if a.activeClassIdx() == classIdx {
									return "当前专精"
								}
								return "切换此专精"
							},
							Style: core.Style{Color: aeGoldBtnText, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	body := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			// Tab 0: Skill Training
			core.Show{
				When: func() bool { return a.trainerTab.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 9},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											gold, shards := uint32(0), 0
											if prof != nil {
												gold = prof.Gold
												shards = bagItemCount(prof, "aether-shard")
											}
											return fmt.Sprintf("职业导师·艾尔莎 · 持有 %d 金币 · %d 以太碎片", gold, shards)
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12, FontWeight: core.FontWeightSemibold},
									},
									base.Button{
										TestID: "trainer-upgrade-all",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{
													Kind: protocol.CmdTrainerAction,
													Arg:  protocol.TrainerActUpgradeAll,
												})
											}
										},
										Style: core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(6, 14)},
										Children: []core.Node{
											core.Text{Content: "一键全部进修", Style: core.Style{Color: aeNavyIvory, FontSize: 11.5, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
							core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{makeSkillCard(0), makeSkillCard(1)}},
							core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{makeSkillCard(2), makeSkillCard(3)}},
							core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{makeSkillCard(4), makeSkillCard(5)}},
						},
					}
				},
			},
			// Tab 1: Talent Coaching
			core.Show{
				When: func() bool { return a.trainerTab.Get() == 1 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 9},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{
										TestID: "trainer-talent-points",
										ContentFunc: func() string {
											return talentPointsSummary(a.profileSig.Get())
										},
										Style: core.Style{Color: aeGoldDarkText, FontSize: 12.5, FontWeight: core.FontWeightBold},
									},
									base.Button{
										TestID: "trainer-reset-talents",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{
													Kind: protocol.CmdTrainerAction,
													Arg:  protocol.TrainerActResetTalents,
												})
											}
										},
										Style: core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(5, 13)},
										Children: []core.Node{
											core.Text{
												TestID:      "trainer-reset-label",
												ContentFunc: func() string { return talentRespecLabel(a.profileSig.Get()) },
												Style:       core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
											},
										},
									},
								},
							},
							core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{makeTalentCard(0), makeTalentCard(1)}},
							core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{makeTalentCard(2), makeTalentCard(3)}},
							core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{makeTalentCard(4), makeTalentCard(5)}},
						},
					}
				},
			},
			// Tab 2: Class Specialization Switch & Sanctuary Combat Blessing
			core.Show{
				When: func() bool { return a.trainerTab.Get() == 2 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 12},
						Children: []core.Node{
							core.Text{
								Content: "在晨曦港圣殿中，可随时向职业导师切换战斗专精，保留等级、装备与收藏进度。",
								Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 12},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 10},
								Children: []core.Node{
									makeClassCard(0, "圣盾先锋", "坦克", "高额护盾、群体嘲讽与破招打断，稳控野外精英与秘境首领仇恨。"),
									makeClassCard(1, "星辉牧师", "治疗", "圣光单体治疗、群体庇护与减益驱散，保障小队续航与安全。"),
									makeClassCard(2, "奥术学者", "输出", "火/雷/冰奥义爆发与高暴击连携，快速触发闪燃与蒸爆反应。"),
								},
							},
							core.View{
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
									Background:     core.RGB(0x1e3a5f),
									BorderWidth:    1.2,
									BorderColor:    aeGold,
									CornerRadius:   13,
									Padding:        core.Symmetric(14, 16),
									Gap:            12,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, Gap: 3},
										Children: []core.Node{
											core.Text{Content: "圣殿战备赐福", Style: core.Style{Color: aeGoldText, FontSize: 15, FontWeight: core.FontWeightBold}},
											core.Text{Content: "瞬间回满生命、法力、体力与 100% 奥义爆发充能，并获得移速与减伤祝福。", Style: core.Style{Color: aeIvory, FontSize: 11.5}},
										},
									},
									base.Button{
										TestID: "trainer-grant-blessing",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{
													Kind: protocol.CmdTrainerAction,
													Arg:  protocol.TrainerActGrantBlessing,
												})
											}
										},
										Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(8, 18)},
										Children: []core.Node{
											core.Text{Content: "接受赐福", Style: core.Style{Color: aeGoldBtnText, FontSize: 12.5, FontWeight: core.FontWeightBold}},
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
		"trainer", "trainer-modal", "trainer-titlebar", "trainer-close",
		"职业训练师 · 艾尔莎",
		func() string {
			curCls := a.bundle.ClassByIndex(a.activeClassIdx())
			return fmt.Sprintf("当前专精：%s · 技能进修 / 天赋指导 / 专精转职与战备赐福", zhClass(curCls))
		},
		[]creamTabSpec{
			{testID: "trainer-tab-0", label: "技能进修", active: func() bool { return a.trainerTab.Get() == 0 }, onTap: func() { a.trainerTab.Set(0) }},
			{testID: "trainer-tab-1", label: "天赋指导", active: func() bool { return a.trainerTab.Get() == 1 }, onTap: func() { a.trainerTab.Set(1) }},
			{testID: "trainer-tab-2", label: "转职与赐福", active: func() bool { return a.trainerTab.Get() == 2 }, onTap: func() { a.trainerTab.Set(2) }},
		},
		760, 500, core.Point{},
		func() { a.trainerOpen.Set(false) },
		body,
	)
}
