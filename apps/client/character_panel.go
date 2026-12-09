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

func (a *clientApp) itemLevelScore(prof *protocol.ProfileUpdate) int {
	if prof == nil {
		return 10
	}
	score := int(max(uint16(1), prof.Level)) * 10
	for i, id := range prof.Equipped {
		if id == "" {
			continue
		}
		if def, ok := a.bundle.Items.Item(id); ok {
			switch {
			case def.HasTag("legendary"):
				score += 45
			case def.HasTag("epic"):
				score += 30
			case def.HasTag("rare"):
				score += 18
			default:
				score += 10
			}
		}
		score += int(prof.Enhance[i]) * 4
	}
	return score
}

// characterModal renders a classic World of Warcraft docked Character Info Window
// on the left side of the screen without hiding the HUD or blocking movement:
// Paperdoll equipment slots around the anime hero portrait + right-hand WoW stat
// breakdown + bottom Character / Currency / Exploration tabs.
func (a *clientApp) characterModal() core.Node {
	statLine := func(testID, label string, valFn func() string, valCol core.Color) core.Node {
		return core.View{
			TestID: testID,
			Style: core.Style{
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Padding:        core.Symmetric(3, 6),
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11, FontWeight: core.FontWeightMedium},
				},
				core.Text{
					ContentFunc: valFn,
					Style:       core.Style{Color: valCol, FontSize: 11, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	sectionHeader := func(title string) core.Node {
		return core.View{
			Style: core.Style{
				Background:   core.RGBA(0x1e293b, 0.92),
				BorderWidth:  0.8,
				BorderColor:  core.RGBA(0xf59e0b, 0.35),
				CornerRadius: 5,
				Padding:      core.Symmetric(3, 8),
			},
			Children: []core.Node{
				core.Text{
					Content: title,
					Style:   core.Style{Color: core.RGB(0xfde68a), FontSize: 10, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	// Classic WoW paperdoll gear slot card (compact icon + rarity border + +N enhance button).
	gearSlot := func(slotIdx int, slotName string) core.Node {
		return core.View{
			TestID: fmt.Sprintf("char-equip-%d", slotIdx),
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				_, border, bg := zhItemRarity(a.bundle, prof.Equipped[slotIdx])
				return core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          8,
					Background:   bg,
					BorderWidth:  1.4,
					BorderColor:  border,
					CornerRadius: 8,
					Padding:      core.Symmetric(6, 8),
				}
			},
			Children: []core.Node{
				core.Image{
					SourceFunc: func() core.ImageSource {
						return itemIconSource(a.profileSig.Get().Equipped[slotIdx])
					},
					Style: core.Style{
						Width:        core.Pt(34),
						Height:       core.Pt(34),
						CornerRadius: 6,
						BorderWidth:  1.2,
						BorderColor:  core.RGBA(0xfcd34d, 0.65),
						Overflow:     core.Hidden,
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 1},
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
									return fmt.Sprintf("[%s] 未装备", slotName)
								}
								return fmt.Sprintf("%s%s", zhItemByID(a.bundle, id), enh)
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								id := a.profileSig.Get().Equipped[slotIdx]
								if id == "" {
									return slotName + "槽位"
								}
								if s := a.itemStatsLine(id); s != "" {
									return s
								}
								return slotName
							},
							Style: core.Style{Color: core.RGB(0x93c5fd), FontSize: 10},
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
						Background:   core.RGBA(0x78350f, 0.90),
						BorderWidth:  1,
						BorderColor:  core.RGB(0xf59e0b),
						CornerRadius: 6,
						Padding:      core.Symmetric(4, 7),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								lvl := a.profileSig.Get().Enhance[slotIdx]
								if int(lvl) >= progression.MaxEnhanceLevel {
									return "满"
								}
								return fmt.Sprintf("+%d", lvl+1)
							},
							Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	bottomTab := func(idx int, label string) core.Node {
		return base.Button{
			TestID:   fmt.Sprintf("char-tab-%d", idx),
			Selected: func() bool { return a.charTab.Get() == idx },
			OnPress:  func(core.PressEvent) { a.charTab.Set(idx) },
			StyleFunc: func() core.Style {
				active := a.charTab.Get() == idx
				bg := core.RGBA(0x1e293b, 0.85)
				border := core.RGBA(0x475569, 0.55)
				if active {
					bg = core.RGBA(0x78350f, 0.92)
					border = core.RGB(0xfcd34d)
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 7,
					Padding:      core.Symmetric(6, 8),
					AlignItems:   core.AlignCenter,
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
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	// Tab 0: Classic WoW Character Paperdoll (Left) + Grouped Stats Pane (Right)
	characterTab := func() core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, Gap: 12, AlignItems: core.AlignStart},
			Children: []core.Node{
				// Left column: Anime Hero Paperdoll + 3 Equipped Gear Slots
				core.View{
					Style: core.Style{Width: core.Pt(254), Gap: 8},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Direction:    core.Row,
								AlignItems:   core.AlignCenter,
								Gap:          10,
								Background:   core.RGBA(0x1e293b, 0.80),
								BorderWidth:  1.1,
								BorderColor:  core.RGBA(0xfcd34d, 0.45),
								CornerRadius: 10,
								Padding:      core.All(10),
							},
							Children: []core.Node{
								core.Image{
									TestID: "char-modal-portrait",
									SourceFunc: func() core.ImageSource {
										return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
									},
									Style: core.Style{
										Width:        core.Pt(62),
										Height:       core.Pt(62),
										CornerRadius: 10,
										BorderWidth:  1.5,
										BorderColor:  core.RGB(0xfcd34d),
										Overflow:     core.Hidden,
									},
								},
								core.View{
									Style: core.Style{FlexGrow: 1, Gap: 3},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												vm := a.hud.Get()
												cls := a.bundle.ClassByIndex(a.activeClassIdx())
												gTag := "女"
												if a.activeGender()%2 == 1 {
													gTag = "男"
												}
												return fmt.Sprintf("%s · %s（%s）", vm.className, zhRole(cls.Role), gTag)
											},
											Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 11, FontWeight: core.FontWeightBold},
										},
										core.Text{
											TestID: "char-modal-xp",
											ContentFunc: func() string {
												vm := a.hud.Get()
												next := vm.nextXP
												if next == 0 {
													next = 150
												}
												return fmt.Sprintf("Lv.%d · 经验 %d/%d", max(uint16(1), vm.level), vm.xp, next)
											},
											Style: core.Style{Color: core.RGB(0xd8b4fe), FontSize: 10, FontWeight: core.FontWeightSemibold},
										},
										core.Text{
											ContentFunc: func() string {
												ap := a.activeAppearance()
												names := toonchar.FemaleHairNames
												if a.activeGender()%2 == 1 {
													names = toonchar.MaleHairNames
												}
												return fmt.Sprintf("%s · %s", names[int(ap.HairStyle)%len(names)], toonchar.EyeStyleNames[int(ap.EyeStyle)%len(toonchar.EyeStyleNames)])
											},
											Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10},
										},
									},
								},
							},
						},
						gearSlot(0, "武器"),
						gearSlot(1, "护甲"),
						gearSlot(2, "饰品"),
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID: "char-auto-equip",
									OnPress: func(core.PressEvent) {
										if a.session != nil {
											_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
										}
									},
									Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x047857, 0.90), CornerRadius: 7, Padding: core.Symmetric(6, 8), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "一键换装", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID: "char-open-bag",
									OnPress: func(core.PressEvent) {
										a.closeAllModals()
										a.bagTab.Set(0)
										a.bagOpen.Set(true)
									},
									Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x1d4ed8, 0.90), CornerRadius: 7, Padding: core.Symmetric(6, 8), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "打开背包 B", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				},

				// Right column: Classic WoW Character Stat Sheet
				core.View{
					Style: core.Style{
						Width:        core.Pt(194),
						Background:   core.RGBA(0x0b1222, 0.85),
						BorderWidth:  1,
						BorderColor:  core.RGBA(0x475569, 0.55),
						CornerRadius: 10,
						Padding:      core.All(8),
						Gap:          4,
					},
					Children: []core.Node{
						sectionHeader("装等与成长"),
						statLine("char-stat-ilvl", "装备等级", func() string {
							return fmt.Sprintf("%d", a.itemLevelScore(a.profileSig.Get()))
						}, core.RGB(0xfde047)),
						statLine("char-stat-clears", "副本通关", func() string {
							return fmt.Sprintf("%d 次", a.profileSig.Get().Clears)
						}, core.RGB(0xf8fafc)),

						sectionHeader("基础属性"),
						statLine("char-stat-hp", "生命上限", func() string {
							return fmt.Sprintf("%d", a.hud.Get().selfMaxHP)
						}, core.RGB(0x4ade80)),
						statLine("char-stat-mp", "法力上限", func() string {
							return fmt.Sprintf("%d", a.hud.Get().selfMaxMP)
						}, core.RGB(0x38bdf8)),
						statLine("char-stat-stamina", "体力上限", func() string {
							return fmt.Sprintf("%.0f", a.hud.Get().selfMaxStam)
						}, core.RGB(0xfbbf24)),

						sectionHeader("战斗强化"),
						statLine("char-stat-power", "攻击强度", func() string {
							return fmt.Sprintf("+%d", a.profileSig.Get().BonusPower)
						}, core.RGB(0xfb923c)),
						statLine("char-stat-bonushp", "装备生命", func() string {
							return fmt.Sprintf("+%d", a.profileSig.Get().BonusHP)
						}, core.RGB(0x86efac)),
						statLine("char-stat-speed", "移动速度", func() string {
							return fmt.Sprintf("+%.1f", a.profileSig.Get().BonusSpeed)
						}, core.RGB(0xe2e8f0)),
						statLine("char-stat-talents", "可用天赋", func() string {
							return fmt.Sprintf("%d 点", a.hud.Get().talentPoints)
						}, core.RGB(0xc084fc)),
					},
				},
			},
		}
	}

	// Tab 1: WoW Currency & Quick Progression Panel
	currencyTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 8},
			Children: []core.Node{
				sectionHeader("角色货币与补给"),
				core.View{
					Style: core.Style{Background: core.RGBA(0x0b1222, 0.85), CornerRadius: 9, Padding: core.All(10), Gap: 4},
					Children: []core.Node{
						statLine("char-cur-gold", "金币（商店与强化）", func() string {
							return fmt.Sprintf("%d G", a.profileSig.Get().Gold)
						}, core.RGB(0xfde047)),
						statLine("char-cur-shards", "以太碎片（锻造装备）", func() string {
							return fmt.Sprintf("%d 枚", shardCountInProfile(a.profileSig.Get()))
						}, core.RGB(0xc084fc)),
						statLine("char-cur-hppot", "生命药水（Q 键）", func() string {
							return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "health-potion"))
						}, core.RGB(0xf87171)),
						statLine("char-cur-mppot", "法力药水（7 键）", func() string {
							return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "mana-potion"))
						}, core.RGB(0x60a5fa)),
					},
				},
				sectionHeader("职业成长入口"),
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 8},
					Children: []core.Node{
						base.Button{
							TestID: "char-jump-talent",
							OnPress: func(core.PressEvent) {
								a.closeAllModals()
								a.talentOpen.Set(true)
							},
							Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x6d28d9, 0.90), CornerRadius: 8, Padding: core.Symmetric(8, 10), AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{Content: "天赋树 N", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID: "char-jump-skills",
							OnPress: func(core.PressEvent) {
								a.closeAllModals()
								a.skillOpen.Set(true)
							},
							Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x0f766e, 0.90), CornerRadius: 8, Padding: core.Symmetric(8, 10), AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{Content: "技能书 V", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID: "char-jump-forge",
							OnPress: func(core.PressEvent) {
								a.closeAllModals()
								a.bagTab.Set(1)
								a.bagOpen.Set(true)
							},
							Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x92400e, 0.90), CornerRadius: 8, Padding: core.Symmetric(8, 10), AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{Content: "碎片锻造", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				},
			},
		}
	}

	// Tab 2: WoW Reputation / Continent Exploration Progress
	explorationTab := func() core.Node {
		progressRow := func(label string, curFn func() int, total int, col core.Color) core.Node {
			return core.View{
				Style: core.Style{Gap: 4},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.Text{Content: label, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold}},
							core.Text{
								ContentFunc: func() string { return fmt.Sprintf("%d / %d", curFn(), total) },
								Style:       core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.View{
						Style: core.Style{Width: core.Pt(436), Height: core.Pt(8), Background: core.RGBA(0x1e293b, 0.95), CornerRadius: 4, Overflow: core.Hidden},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									frac := float32(0)
									if total > 0 {
										frac = float32(curFn()) / float32(total)
									}
									if frac > 1 {
										frac = 1
									}
									return core.Style{Width: core.Pt(core.Points(436 * frac)), Height: core.Pt(8), Background: col}
								},
							},
						},
					},
				},
			}
		}
		return core.View{
			Style: core.Style{Gap: 10},
			Children: []core.Node{
				sectionHeader("风起大陆探索进度"),
				core.View{
					Style: core.Style{Background: core.RGBA(0x0b1222, 0.85), CornerRadius: 9, Padding: core.All(12), Gap: 10},
					Children: []core.Node{
						progressRow("传送锚点与神像", func() int { return bits.OnesCount16(a.profileSig.Get().WaypointMask) }, len(world.Waypoints), core.RGB(0x38bdf8)),
						progressRow("大世界宝箱", func() int { return bits.OnesCount16(a.profileSig.Get().OpenedChestMask) }, len(world.Chests), core.RGB(0xfbbf24)),
						progressRow("风神瞳（每枚 +10 体力上限）", func() int { return bits.OnesCount16(a.profileSig.Get().OculiMask) }, len(world.Oculi), core.RGB(0x34d399)),
					},
				},
				core.Text{
					Content: "按 M 打开世界大地图传送至已激活锚点，或查看各区域首领与营地。",
					Style:   core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
				},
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
			Padding:        core.All(18),
			PaddingEnv:     core.EnvAll(core.EnvSafeArea),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignStart,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(488),
					Background:   core.RGBA(0x0f172a, 0.93),
					BorderWidth:  1.5,
					BorderColor:  core.RGBA(0xf59e0b, 0.65),
					CornerRadius: 12,
					Padding:      core.All(14),
					Gap:          10,
				},
				Children: []core.Node{
					// Classic WoW Window Title Bar
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								TestID: "char-modal-name",
								ContentFunc: func() string {
									vm := a.hud.Get()
									return fmt.Sprintf("%s  ·  Lv.%d %s", a.activeHeroName(), max(uint16(1), vm.level), vm.className)
								},
								Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 15, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID:  "character-close",
								OnPress: func(core.PressEvent) { a.charOpen.Set(false) },
								Style:   core.Style{Background: core.RGBA(0x7f1d1d, 0.88), BorderWidth: 1, BorderColor: core.RGB(0xf87171), CornerRadius: 6, Padding: core.Symmetric(3, 9)},
								Children: []core.Node{
									core.Text{Content: "×", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},

					// Tab Body
					core.Show{When: func() bool { return a.charTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return characterTab() }},
					core.Show{When: func() bool { return a.charTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return currencyTab() }},
					core.Show{When: func() bool { return a.charTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return explorationTab() }},

					// Classic WoW Bottom Window Tabs
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							bottomTab(0, "角色"),
							bottomTab(1, "货币"),
							bottomTab(2, "探索声望"),
						},
					},
				},
			},
		},
	}
}
