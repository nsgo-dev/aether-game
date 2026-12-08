package main

import (
	"fmt"
	"math/bits"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) activeAppearance() protocol.Appearance {
	if a.hasSnap && a.session != nil {
		localPeer := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == localPeer {
				return p.Appearance.Normalize()
			}
		}
	}
	return a.lobbyAppearance.Get().Normalize()
}

func (a *clientApp) activeHeroName() string {
	if a.hasSnap && a.session != nil {
		localPeer := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == localPeer && p.Name != "" {
				return p.Name
			}
		}
	}
	if n := a.lobbyName.Get(); n != "" {
		return n
	}
	return "旅行者"
}

// characterModal renders a Genshin x WoW full-screen 3D Character Showcase overlay:
// thin left navigation rail, completely open center stage showing the live 360-draggable
// 3D hero, and a sleek translucent right inspector drawer with tabbed stats/gear/talents/skills.
func (a *clientApp) characterModal() core.Node {
	navTab := func(idx int, label string, badgeFn func() string) core.Node {
		return base.Button{
			TestID:   fmt.Sprintf("char-tab-%d", idx),
			Selected: func() bool { return a.charTab.Get() == idx },
			OnPress: func(core.PressEvent) {
				a.charTab.Set(idx)
				if idx == 4 {
					a.charCloseup.Set(true)
				} else {
					a.charCloseup.Set(false)
				}
			},
			StyleFunc: func() core.Style {
				active := a.charTab.Get() == idx
				bg := core.RGBA(0x0f172a, 0.56)
				border := core.RGBA(0x64748b, 0.25)
				if active {
					bg = core.RGBA(0x1e293b, 0.92)
					border = core.RGB(0xfcd34d)
				}
				return core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1.2,
					BorderColor:    border,
					CornerRadius:   9,
					Padding:        core.Symmetric(10, 14),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0xcbd5e1)
						if a.charTab.Get() == idx {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
					},
				},
				core.Show{
					When: func() bool { return badgeFn != nil && badgeFn() != "" },
					Then: func(*core.Scope) core.Node {
						return core.Text{
							ContentFunc: badgeFn,
							Style:       core.Style{Color: core.RGB(0xfbbf24), FontSize: 10, FontWeight: core.FontWeightBold},
						}
					},
				},
			},
		}
	}

	kvRow := func(testID, label string, valFn func() string, alt bool, valColor core.Color) core.Node {
		bg := core.RGBA(0x1e293b, 0.42)
		if !alt {
			bg = core.RGBA(0x0f172a, 0.0)
		}
		return core.View{
			TestID: testID,
			Style: core.Style{
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     bg,
				CornerRadius:   6,
				Padding:        core.Symmetric(7, 10),
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 12, FontWeight: core.FontWeightMedium},
				},
				core.Text{
					ContentFunc: valFn,
					Style:       core.Style{Color: valColor, FontSize: 12, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	equipRow := func(slotIdx int) core.Node {
		slotLabels := [3]string{"武器", "护甲", "饰品"}
		return core.View{
			TestID: fmt.Sprintf("char-equip-%d", slotIdx),
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				_, border, bg := zhItemRarity(a.bundle, prof.Equipped[slotIdx])
				return core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          10,
					Background:   bg,
					BorderWidth:  1.3,
					BorderColor:  border,
					CornerRadius: 10,
					Padding:      core.Symmetric(8, 10),
				}
			},
			Children: []core.Node{
				core.Image{
					SourceFunc: func() core.ImageSource {
						return itemIconSource(a.profileSig.Get().Equipped[slotIdx])
					},
					Style: core.Style{
						Width:        core.Pt(38),
						Height:       core.Pt(38),
						CornerRadius: 8,
						BorderWidth:  1,
						BorderColor:  core.RGBA(0xfcd34d, 0.55),
						Overflow:     core.Hidden,
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								id := prof.Equipped[slotIdx]
								enh := ""
								if prof.Enhance[slotIdx] > 0 {
									enh = fmt.Sprintf(" +%d", prof.Enhance[slotIdx])
								}
								if id == "" {
									return fmt.Sprintf("%s · 未装备", slotLabels[slotIdx])
								}
								return fmt.Sprintf("%s · %s%s", slotLabels[slotIdx], zhItemByID(a.bundle, id), enh)
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							ContentFunc: func() string {
								id := a.profileSig.Get().Equipped[slotIdx]
								if id == "" {
									return "击杀怪物或打开背包装备"
								}
								if s := a.itemStatsLine(id); s != "" {
									return s
								}
								return "基础装备"
							},
							Style: core.Style{Color: core.RGB(0xbae6fd), FontSize: 10, FontWeight: core.FontWeightMedium},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("char-enhance-%d", slotIdx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnhanceSlot, Arg: uint8(slotIdx)})
						}
					},
					Style: core.Style{
						Background:   core.RGBA(0x92400e, 0.90),
						BorderWidth:  1,
						BorderColor:  core.RGB(0xfbbf24),
						CornerRadius: 7,
						Padding:      core.Symmetric(5, 8),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								lvl := a.profileSig.Get().Enhance[slotIdx]
								if int(lvl) >= progression.MaxEnhanceLevel {
									return "满级"
								}
								return fmt.Sprintf("强化 +%d", lvl+1)
							},
							Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	talentRow := func(idx int) core.Node {
		return core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     core.RGBA(0x1e293b, 0.68),
				BorderWidth:    1,
				BorderColor:    core.RGBA(0x475569, 0.5),
				CornerRadius:   9,
				Padding:        core.Symmetric(7, 10),
				Gap:            8,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								cls := a.bundle.ClassByIndex(a.activeClassIdx())
								list := a.bundle.TalentsForClass(cls.ID)
								if idx >= len(list) {
									return ""
								}
								rk := a.profileSig.Get().TalentRanks[idx]
								return fmt.Sprintf("%s  (%d/%d)", list[idx].Name, rk, list[idx].MaxRank)
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								cls := a.bundle.ClassByIndex(a.activeClassIdx())
								list := a.bundle.TalentsForClass(cls.ID)
								if idx >= len(list) {
									return ""
								}
								return list[idx].Description
							},
							Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("char-talent-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdInvestTalent, Arg: uint8(idx)})
						}
					},
					Style: core.Style{
						Background:   core.RGBA(0x6d28d9, 0.90),
						CornerRadius: 7,
						Padding:      core.Symmetric(5, 9),
					},
					Children: []core.Node{
						core.Text{Content: "点亮", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 10, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	skillRow := func(idx int) core.Node {
		return core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     core.RGBA(0x1e293b, 0.68),
				BorderWidth:    1,
				BorderColor:    core.RGBA(0x475569, 0.5),
				CornerRadius:   9,
				Padding:        core.Symmetric(7, 10),
				Gap:            8,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								cls := a.bundle.ClassByIndex(a.activeClassIdx())
								sk := cls.Skills[idx]
								rk := max(uint8(1), a.profileSig.Get().SkillRanks[idx])
								return fmt.Sprintf("[%d] %s  ·  Lv.%d/%d", idx+1, zhSkill(sk), rk, progression.MaxSkillRank)
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								cls := a.bundle.ClassByIndex(a.activeClassIdx())
								return skillSlotBadge(idx, cls.Skills[idx].Kind)
							},
							Style: core.Style{Color: core.RGB(0x93c5fd), FontSize: 10},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("char-skill-up-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUpgradeSkill, Arg: uint8(idx)})
						}
					},
					Style: core.Style{
						Background:   core.RGBA(0x0f766e, 0.90),
						CornerRadius: 7,
						Padding:      core.Symmetric(5, 9),
					},
					Children: []core.Node{
						core.Text{Content: "升级", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	attributesTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 4},
			Children: []core.Node{
				kvRow("char-stat-hp", "生命值上限", func() string {
					vm := a.hud.Get()
					return fmt.Sprintf("%d  (+%d)", vm.selfMaxHP, a.profileSig.Get().BonusHP)
				}, true, core.RGB(0x4ade80)),
				kvRow("char-stat-mp", "法力值上限", func() string {
					return fmt.Sprintf("%d", a.hud.Get().selfMaxMP)
				}, false, core.RGB(0x38bdf8)),
				kvRow("char-stat-power", "攻击战力加成", func() string {
					return fmt.Sprintf("+%d", a.profileSig.Get().BonusPower)
				}, true, core.RGB(0xfb923c)),
				kvRow("char-stat-stamina", "体力上限", func() string {
					return fmt.Sprintf("%.0f", a.hud.Get().selfMaxStam)
				}, false, core.RGB(0xfbbf24)),
				kvRow("char-stat-speed", "移动速度加成", func() string {
					return fmt.Sprintf("+%.1f", a.profileSig.Get().BonusSpeed)
				}, true, core.RGB(0xe2e8f0)),
				kvRow("char-stat-clears", "副本通关次数", func() string {
					return fmt.Sprintf("%d 次", a.profileSig.Get().Clears)
				}, false, core.RGB(0xfde68a)),
				kvRow("char-stat-wealth", "持有金币 / 碎片", func() string {
					prof := a.profileSig.Get()
					return fmt.Sprintf("%d 金币 · %d 碎片", prof.Gold, shardCountInProfile(prof))
				}, true, core.RGB(0xfef08a)),
				core.Text{
					Content: "下级成长：生命+18 · 法力+6 · 攻击+5 · 天赋点+1",
					Style:   core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightMedium},
				},
			},
		}
	}

	equipmentTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 8},
			Children: []core.Node{
				equipRow(0),
				equipRow(1),
				equipRow(2),
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 8},
					Children: []core.Node{
						base.Button{
							TestID: "char-auto-equip",
							OnPress: func(core.PressEvent) {
								if a.session != nil {
									_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
								}
							},
							Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x047857, 0.90), CornerRadius: 8, Padding: core.Symmetric(8, 10), AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{Content: "一键最强换装", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID: "char-open-bag",
							OnPress: func(core.PressEvent) {
								a.closeAllModals()
								a.bagTab.Set(0)
								a.bagOpen.Set(true)
							},
							Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x1d4ed8, 0.90), CornerRadius: 8, Padding: core.Symmetric(8, 10), AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{Content: "打开背包 B", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				},
			},
		}
	}

	talentsTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 6},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						return fmt.Sprintf("可用天赋点：%d", a.hud.Get().talentPoints)
					},
					Style: core.Style{Color: core.RGB(0xfde047), FontSize: 12, FontWeight: core.FontWeightBold},
				},
				talentRow(0),
				talentRow(1),
				talentRow(2),
				talentRow(3),
				talentRow(4),
				talentRow(5),
			},
		}
	}

	skillsTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 6},
			Children: []core.Node{
				skillRow(0),
				skillRow(1),
				skillRow(2),
				skillRow(3),
				skillRow(4),
				skillRow(5),
			},
		}
	}

	profileTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 4},
			Children: []core.Node{
				kvRow("char-info-gender", "角色性别", func() string {
					if a.activeGender()%2 == 1 {
						return "男性"
					}
					return "女性"
				}, true, core.RGB(0xf8fafc)),
				kvRow("char-info-hair", "当前发型", func() string {
					ap := a.activeAppearance()
					names := toonchar.FemaleHairNames
					if a.activeGender()%2 == 1 {
						names = toonchar.MaleHairNames
					}
					return names[int(ap.HairStyle)%len(names)]
				}, false, core.RGB(0xf8fafc)),
				kvRow("char-info-eye", "当前眼型", func() string {
					ap := a.activeAppearance()
					return toonchar.EyeStyleNames[int(ap.EyeStyle)%len(toonchar.EyeStyleNames)]
				}, true, core.RGB(0xf8fafc)),
				kvRow("char-info-height", "身高比例", func() string {
					ap := a.activeAppearance()
					return fmt.Sprintf("%d%%", 92+int(ap.BodyScale)*4)
				}, false, core.RGB(0xf8fafc)),
				kvRow("char-info-wp", "已激活锚点", func() string {
					return fmt.Sprintf("%d / %d", bits.OnesCount16(a.profileSig.Get().WaypointMask), len(world.Waypoints))
				}, true, core.RGB(0x38bdf8)),
				kvRow("char-info-chest", "已开启宝箱", func() string {
					return fmt.Sprintf("%d / %d", bits.OnesCount16(a.profileSig.Get().OpenedChestMask), len(world.Chests))
				}, false, core.RGB(0xfbbf24)),
				kvRow("char-info-oculi", "已收集风神瞳", func() string {
					oc := bits.OnesCount16(a.profileSig.Get().OculiMask)
					return fmt.Sprintf("%d / %d (+%d 体力)", oc, len(world.Oculi), oc*10)
				}, true, core.RGB(0x34d399)),
			},
		}
	}

	return core.View{
		TestID:        "character-modal",
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Padding:        core.All(22),
			PaddingEnv:     core.EnvAll(core.EnvSafeArea),
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			// Top header bar (open center — no modal backdrop)
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Gap:          10,
							Background:   core.RGBA(0x0f172a, 0.72),
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xfcd34d, 0.42),
							CornerRadius: 12,
							Padding:      core.Symmetric(7, 14),
						},
						Children: []core.Node{
							core.Image{
								TestID: "char-modal-portrait",
								SourceFunc: func() core.ImageSource {
									return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
								},
								Style: core.Style{
									Width:        core.Pt(34),
									Height:       core.Pt(34),
									CornerRadius: 17,
									BorderWidth:  1.4,
									BorderColor:  core.RGB(0xfcd34d),
									Overflow:     core.Hidden,
								},
							},
							core.View{
								Style: core.Style{Gap: 1},
								Children: []core.Node{
									core.Text{
										TestID: "char-modal-name",
										ContentFunc: func() string {
											vm := a.hud.Get()
											lvl := max(uint16(1), vm.level)
											return fmt.Sprintf("%s  ·  Lv.%d", a.activeHeroName(), lvl)
										},
										Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 15, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											vm := a.hud.Get()
											cls := a.bundle.ClassByIndex(a.activeClassIdx())
											return fmt.Sprintf("%s · %s", vm.className, zhRole(cls.Role))
										},
										Style: core.Style{Color: core.RGB(0xfcd34d), FontSize: 11, FontWeight: core.FontWeightSemibold},
									},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							base.Button{
								TestID: "char-cam-toggle",
								OnPress: func(core.PressEvent) {
									a.charCloseup.Set(!a.charCloseup.Get())
								},
								Style: core.Style{
									Background:   core.RGBA(0x0f172a, 0.78),
									BorderWidth:  1,
									BorderColor:  core.RGBA(0xfcd34d, 0.48),
									CornerRadius: 9,
									Padding:      core.Symmetric(7, 12),
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if a.charCloseup.Get() {
												return "切回全身"
											}
											return "近景特写"
										},
										Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightSemibold},
									},
								},
							},
							base.Button{
								TestID: "character-close",
								OnPress: func(core.PressEvent) {
									a.charOpen.Set(false)
									a.charCloseup.Set(false)
								},
								Style: core.Style{
									Background:   core.RGBA(0x0f172a, 0.84),
									BorderWidth:  1,
									BorderColor:  core.RGBA(0x94a3b8, 0.55),
									CornerRadius: 9,
									Padding:      core.Symmetric(7, 14),
								},
								Children: []core.Node{
									core.Text{Content: "返回游戏 C", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},

			// Main Row: Left Nav Rail | Open 3D Character Stage | Right Genshin Inspector Drawer
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{FlexGrow: 1, Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					// Left vertical tab rail
					core.View{
						Style: core.Style{Width: core.Pt(126), Gap: 8},
						Children: []core.Node{
							navTab(0, "属性", nil),
							navTab(1, "装备", nil),
							navTab(2, "天赋", func() string {
								if pts := a.hud.Get().talentPoints; pts > 0 {
									return fmt.Sprintf("+%d", pts)
								}
								return ""
							}),
							navTab(3, "技能", nil),
							navTab(4, "资料", nil),
						},
					},

					// Right floating translucent Genshin-style inspector panel
					core.View{
						TestID: "char-inspector",
						Style: core.Style{
							Width:        core.Pt(336),
							Background:   core.RGBA(0x0f172a, 0.80),
							BorderWidth:  1.2,
							BorderColor:  core.RGBA(0xfcd34d, 0.36),
							CornerRadius: 14,
							Padding:      core.All(16),
							Gap:          10,
						},
						Children: []core.Node{
							// Compact Level + XP header inside right inspector
							core.View{
								Style: core.Style{Gap: 5},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													tabs := [5]string{"基础属性", "已穿戴装备", "天赋成长", "职业技能", "角色资料"}
													return tabs[a.charTab.Get()%5]
												},
												Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 14, FontWeight: core.FontWeightBold},
											},
											core.Text{
												TestID: "char-modal-xp",
												ContentFunc: func() string {
													vm := a.hud.Get()
													next := vm.nextXP
													if next == 0 {
														next = 150
													}
													return fmt.Sprintf("Lv.%d · %d/%d XP", max(uint16(1), vm.level), vm.xp, next)
												},
												Style: core.Style{Color: core.RGB(0xd8b4fe), FontSize: 11, FontWeight: core.FontWeightSemibold},
											},
										},
									},
									core.View{
										Style: core.Style{
											Width:        core.Pt(304),
											Height:       core.Pt(6),
											Background:   core.RGBA(0x1e1b4b, 0.92),
											CornerRadius: 3,
											Overflow:     core.Hidden,
										},
										Children: []core.Node{
											core.View{
												StyleFunc: func() core.Style {
													vm := a.hud.Get()
													next := vm.nextXP
													if next == 0 {
														next = 150
													}
													frac := float32(vm.xp) / float32(next)
													if frac < 0 {
														frac = 0
													}
													if frac > 1 {
														frac = 1
													}
													return core.Style{
														Width:      core.Pt(core.Points(304 * frac)),
														Height:     core.Pt(6),
														Background: core.RGB(0xa855f7),
													}
												},
											},
										},
									},
								},
							},
							// Active tab body
							core.Show{When: func() bool { return a.charTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return attributesTab() }},
							core.Show{When: func() bool { return a.charTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return equipmentTab() }},
							core.Show{When: func() bool { return a.charTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return talentsTab() }},
							core.Show{When: func() bool { return a.charTab.Get() == 3 }, Then: func(*core.Scope) core.Node { return skillsTab() }},
							core.Show{When: func() bool { return a.charTab.Get() == 4 }, Then: func(*core.Scope) core.Node { return profileTab() }},
						},
					},
				},
			},

			// Bottom subtle stage hint
			core.View{
				PointerEvents: core.PointerEventsNone,
				Style:         core.Style{AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Background:   core.RGBA(0x0f172a, 0.62),
							CornerRadius: 10,
							Padding:      core.Symmetric(4, 12),
						},
						Children: []core.Node{
							core.Text{
								Content: "拖拽画面 360° 旋转角色  ·  滚轮切换全身 / 特写  ·  按 C 或 ESC 返回",
								Style:   core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightMedium},
							},
						},
					},
				},
			},
		},
	}
}
