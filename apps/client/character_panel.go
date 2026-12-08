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

func (a *clientApp) characterModal() core.Node {
	statCard := func(testID, label string, valFn func() string, subFn func() string, accent core.Color) core.Node {
		return core.View{
			TestID: testID,
			Style: core.Style{
				FlexGrow:     1,
				Background:   core.RGBA(0x1e293b, 0.86),
				BorderWidth:  1,
				BorderColor:  core.RGBA(0x475569, 0.55),
				CornerRadius: 10,
				Padding:      core.Symmetric(8, 10),
				Gap:          2,
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightSemibold},
				},
				core.Text{
					ContentFunc: valFn,
					Style:       core.Style{Color: accent, FontSize: 15, FontWeight: core.FontWeightBold},
				},
				core.Text{
					ContentFunc: subFn,
					Style:       core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10, FontWeight: core.FontWeightMedium},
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
					BorderWidth:  1.4,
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
						Width:        core.Pt(36),
						Height:       core.Pt(36),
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
									return "打开背包或击杀首领获取装备"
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
									return "已满级"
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

	return core.View{
		TestID: "character-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x020617, 0.56),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(700),
					Background:   core.RGBA(0x0f172a, 0.95),
					BorderWidth:  1.4,
					BorderColor:  core.RGBA(0xfcd34d, 0.55),
					CornerRadius: 16,
					Padding:      core.All(20),
					Gap:          14,
				},
				Children: []core.Node{
					// Header: Portrait + Name + Class/Gender + Level + Currency + Close
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
								Children: []core.Node{
									core.Image{
										TestID: "char-modal-portrait",
										SourceFunc: func() core.ImageSource {
											return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
										},
										Style: core.Style{
											Width:        core.Pt(56),
											Height:       core.Pt(56),
											CornerRadius: 28,
											BorderWidth:  1.8,
											BorderColor:  core.RGB(0xfcd34d),
											Overflow:     core.Hidden,
										},
									},
									core.View{
										Style: core.Style{Gap: 3},
										Children: []core.Node{
											core.Text{
												TestID: "char-modal-name",
												ContentFunc: func() string {
													vm := a.hud.Get()
													lvl := max(uint16(1), vm.level)
													gTag := "女"
													if a.activeGender()%2 == 1 {
														gTag = "男"
													}
													return fmt.Sprintf("%s  ·  Lv.%d  ·  %s（%s）", a.activeHeroName(), lvl, vm.className, gTag)
												},
												Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 17, FontWeight: core.FontWeightBold},
											},
											core.Text{
												ContentFunc: func() string {
													prof := a.profileSig.Get()
													cls := a.bundle.ClassByIndex(a.activeClassIdx())
													return fmt.Sprintf("定位：%s  ·  副本通关 %d 次  ·  %d 金币  ·  %d 以太碎片",
														zhRole(cls.Role), prof.Clears, prof.Gold, shardCountInProfile(prof))
												},
												Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 11, FontWeight: core.FontWeightSemibold},
											},
										},
									},
								},
							},
							base.Button{
								TestID:  "character-close",
								OnPress: func(core.PressEvent) { a.charOpen.Set(false) },
								Style:   core.Style{Background: core.RGBA(0x334155, 0.90), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: "关闭 C", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},

					// Experience & Level Growth Card
					core.View{
						Style: core.Style{
							Background:   core.RGBA(0x1e1b4b, 0.72),
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xc084fc, 0.48),
							CornerRadius: 10,
							Padding:      core.Symmetric(10, 12),
							Gap:          6,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{
										TestID: "char-modal-xp",
										ContentFunc: func() string {
											vm := a.hud.Get()
											lvl := max(uint16(1), vm.level)
											next := vm.nextXP
											if next == 0 {
												next = 150
											}
											pct := float32(vm.xp) / float32(next) * 100
											if pct > 100 {
												pct = 100
											}
											return fmt.Sprintf("当前等级 Lv.%d  ·  经验 %d / %d (%.0f%%)", lvl, vm.xp, next, pct)
										},
										Style: core.Style{Color: core.RGB(0xe9d5ff), FontSize: 12, FontWeight: core.FontWeightBold},
									},
									core.Text{
										Content: "下级成长：生命+18 · 法力+6 · 攻击+5 · 天赋点+1",
										Style:   core.Style{Color: core.RGB(0xc4b5fd), FontSize: 10, FontWeight: core.FontWeightSemibold},
									},
								},
							},
							core.View{
								Style: core.Style{
									Width:        core.Pt(636),
									Height:       core.Pt(10),
									Background:   core.RGBA(0x0f172a, 0.95),
									CornerRadius: 5,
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
												Width:      core.Pt(core.Points(636 * frac)),
												Height:     core.Pt(10),
												Background: core.RGB(0xa855f7),
											}
										},
									},
								},
							},
						},
					},

					// Body Split: Left (Combat Attributes + Exploration + Appearance) | Right (Equipped Gear + Quick Actions)
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 14, AlignItems: core.AlignStart},
						Children: []core.Node{
							// Left Column: Combat Stats & World Progress
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 9},
								Children: []core.Node{
									core.Text{
										Content: "战斗属性",
										Style:   core.Style{Color: core.RGB(0xfde68a), FontSize: 12, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 8},
										Children: []core.Node{
											statCard(
												"char-stat-hp", "生命值",
												func() string {
													vm := a.hud.Get()
													return fmt.Sprintf("%d / %d", vm.selfHP, vm.selfMaxHP)
												},
												func() string {
													return fmt.Sprintf("等级与装备加成 +%d", a.profileSig.Get().BonusHP)
												},
												core.RGB(0x4ade80),
											),
											statCard(
												"char-stat-mp", "法力值",
												func() string {
													vm := a.hud.Get()
													return fmt.Sprintf("%d / %d", vm.selfMana, vm.selfMaxMP)
												},
												func() string {
													return fmt.Sprintf("爆发能量 %.0f%%", a.hud.Get().selfEnergy)
												},
												core.RGB(0x38bdf8),
											),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 8},
										Children: []core.Node{
											statCard(
												"char-stat-power", "攻击战力加成",
												func() string {
													return fmt.Sprintf("+%d", a.profileSig.Get().BonusPower)
												},
												func() string {
													return fmt.Sprintf("移动速度加成 +%.1f", a.profileSig.Get().BonusSpeed)
												},
												core.RGB(0xfb923c),
											),
											statCard(
												"char-stat-stamina", "体力上限",
												func() string {
													vm := a.hud.Get()
													return fmt.Sprintf("%.0f / %.0f", vm.selfStamina, vm.selfMaxStam)
												},
												func() string {
													oc := bits.OnesCount16(a.profileSig.Get().OculiMask)
													return fmt.Sprintf("风神瞳 %d/%d（+%d 体力）", oc, len(world.Oculi), oc*10)
												},
												core.RGB(0xfbbf24),
											),
										},
									},
									core.View{
										Style: core.Style{
											Background:   core.RGBA(0x1e293b, 0.78),
											CornerRadius: 10,
											Padding:      core.Symmetric(8, 10),
											Gap:          4,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													prof := a.profileSig.Get()
													wps := bits.OnesCount16(prof.WaypointMask)
													chests := bits.OnesCount16(prof.OpenedChestMask)
													oc := bits.OnesCount16(prof.OculiMask)
													return fmt.Sprintf("大世界探索：传送锚点 %d/%d  ·  宝箱 %d/%d  ·  风神瞳 %d/%d",
														wps, len(world.Waypoints), chests, len(world.Chests), oc, len(world.Oculi))
												},
												Style: core.Style{Color: core.RGB(0xbae6fd), FontSize: 11, FontWeight: core.FontWeightSemibold},
											},
											core.Text{
												ContentFunc: func() string {
													ap := a.activeAppearance()
													hairNames := toonchar.FemaleHairNames
													if a.activeGender()%2 == 1 {
														hairNames = toonchar.MaleHairNames
													}
													hName := hairNames[int(ap.HairStyle)%len(hairNames)]
													eName := toonchar.EyeStyleNames[int(ap.EyeStyle)%len(toonchar.EyeStyleNames)]
													pct := 92 + int(ap.BodyScale)*4
													return fmt.Sprintf("角色外观：发型 %s  ·  眼型 %s  ·  身高 %d%%", hName, eName, pct)
												},
												Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10, FontWeight: core.FontWeightMedium},
											},
										},
									},
								},
							},

							// Right Column: Equipped Gear + Quick Jump Actions
							core.View{
								Style: core.Style{Width: core.Pt(304), Gap: 8},
								Children: []core.Node{
									core.Text{
										Content: "当前装备",
										Style:   core.Style{Color: core.RGB(0xfde68a), FontSize: 12, FontWeight: core.FontWeightBold},
									},
									equipRow(0),
									equipRow(1),
									equipRow(2),
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 6},
										Children: []core.Node{
											base.Button{
												TestID: "char-open-bag",
												OnPress: func(core.PressEvent) {
													a.closeAllModals()
													a.bagTab.Set(0)
													a.bagOpen.Set(true)
												},
												Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x1d4ed8, 0.90), CornerRadius: 8, Padding: core.Symmetric(7, 8), AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{Content: "背包/换装 B", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightSemibold}},
												},
											},
											base.Button{
												TestID: "char-open-talent",
												OnPress: func(core.PressEvent) {
													a.closeAllModals()
													a.talentOpen.Set(true)
												},
												Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x7e22ce, 0.90), CornerRadius: 8, Padding: core.Symmetric(7, 8), AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															if pts := a.hud.Get().talentPoints; pts > 0 {
																return fmt.Sprintf("天赋 +%d (N)", pts)
															}
															return "天赋树 N"
														},
														Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightSemibold},
													},
												},
											},
											base.Button{
												TestID: "char-open-skills",
												OnPress: func(core.PressEvent) {
													a.closeAllModals()
													a.skillOpen.Set(true)
												},
												Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x0f766e, 0.90), CornerRadius: 8, Padding: core.Symmetric(7, 8), AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{Content: "技能书 V", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightSemibold}},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}
