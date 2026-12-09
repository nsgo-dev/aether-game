package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type partyMemberVM struct {
	peer     netplay.PeerID
	name     string
	hp       int32
	maxHP    int32
	threat   int32
	damage   int32
	healing  int32
	selected bool
	shielded bool
	cursed   bool
	down     bool
}

func bagItemCount(prof *protocol.ProfileUpdate, itemID string) int {
	if prof == nil {
		return 0
	}
	n := 0
	for _, bi := range prof.Bag {
		if bi.ItemID == itemID {
			n += int(bi.Count)
		}
	}
	return n
}

func fillPercent(cur, maxVal int32) float32 {
	if maxVal <= 0 || cur <= 0 {
		return 0
	}
	p := float32(cur) / float32(maxVal) * 100
	if p > 100 {
		return 100
	}
	return p
}

func (a *clientApp) hudOverlay() core.Node {
	panel := core.Style{
		Background:   core.RGBA(0x0f172a, 0.80),
		BorderWidth:  1,
		BorderColor:  core.RGBA(0x475569, 0.42),
		CornerRadius: 10,
		Padding:      core.Symmetric(8, 12),
		Gap:          4,
	}
	textStyle := func(size core.Points, color core.Color) core.Style {
		return core.Style{Color: color, FontSize: size, FontWeight: core.FontWeightSemibold}
	}

	partyRow := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.hud.Get().partyMembers) },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID: fmt.Sprintf("party-member-%d", idx),
					OnPress: func(core.PressEvent) {
						members := a.hud.Get().partyMembers
						if idx < len(members) {
							a.allyTarget = members[idx].peer
						}
					},
					StyleFunc: func() core.Style {
						members := a.hud.Get().partyMembers
						border := core.RGBA(0x334155, 0.65)
						if idx < len(members) && members[idx].selected {
							border = core.RGB(0x4ade80)
						}
						return core.Style{
							Width:        core.Pt(218),
							Background:   core.RGBA(0x0f172a, 0.82),
							BorderWidth:  1.2,
							BorderColor:  border,
							CornerRadius: 8,
							Padding:      core.Symmetric(5, 8),
							Gap:          3,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										members := a.hud.Get().partyMembers
										if idx >= len(members) {
											return ""
										}
										m := members[idx]
										badges := ""
										if m.shielded {
											badges += " [盾]"
										}
										if m.cursed {
											badges += " [咒]"
										}
										if m.down {
											badges += " [倒]"
										}
										return fmt.Sprintf("F%d %s%s", idx+1, m.name, badges)
									},
									Style: textStyle(11, core.RGB(0xf1f5f9)),
								},
								core.Text{
									ContentFunc: func() string {
										members := a.hud.Get().partyMembers
										if idx >= len(members) {
											return ""
										}
										m := members[idx]
										return fmt.Sprintf("%d/%d · 仇%d", m.hp, m.maxHP, m.threat)
									},
									Style: textStyle(10, core.RGB(0x94a3b8)),
								},
							},
						},
						core.View{
							Style: core.Style{
								Width:        core.Pt(200),
								Height:       core.Pt(7),
								Background:   core.RGBA(0x1e293b, 0.95),
								CornerRadius: 4,
								Overflow:     core.Hidden,
							},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										members := a.hud.Get().partyMembers
										if idx >= len(members) {
											return core.Style{Height: core.Pt(7)}
										}
										m := members[idx]
										pct := fillPercent(m.hp, m.maxHP)
										col := core.RGB(0x22c55e)
										if pct < 35 {
											col = core.RGB(0xef4444)
										} else if pct < 65 {
											col = core.RGB(0xf59e0b)
										}
										return core.Style{
											Width:      core.Pt(core.Points(200 * pct / 100)),
											Height:     core.Pt(7),
											Background: col,
										}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	skillSlot := func(idx int) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("skill-btn-%d", idx+1),
			OnPress: func(core.PressEvent) {
				a.pendingCastSlot = uint8(idx + 1)
			},
			StyleFunc: func() core.Style {
				vm := a.hud.Get()
				bg := core.RGBA(0x1e293b, 0.90)
				border := core.RGBA(0x64748b, 0.65)
				if idx == 4 {
					border = core.RGBA(0x34d399, 0.72)
				}
				if idx == 5 {
					if vm.selfEnergy >= 99.5 {
						bg = core.RGBA(0x92400e, 0.94)
						border = core.RGB(0xfde047)
					} else {
						bg = core.RGBA(0x0f172a, 0.84)
						border = core.RGBA(0xf59e0b, 0.45)
					}
				}
				if vm.cooldowns[idx] > 0.05 {
					bg = core.RGBA(0x0f172a, 0.84)
					border = core.RGBA(0x475569, 0.45)
				} else if vm.castSlot == uint8(idx+1) {
					bg = core.RGBA(0x1d4ed8, 0.92)
					border = core.RGB(0xfde047)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.2,
					BorderColor:  border,
					CornerRadius: 8,
					Padding:      core.Symmetric(5, 5),
					MinWidth:     core.Pt(62),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					TestID: fmt.Sprintf("skill-%d", idx+1),
					ContentFunc: func() string {
						vm := a.hud.Get()
						label := vm.skillLabels[idx]
						if cd := vm.cooldowns[idx]; cd > 0.05 {
							return fmt.Sprintf("%s (%.1fs)", label, cd)
						}
						if idx == 0 && vm.comboStep > 0 {
							return fmt.Sprintf("%s [%d/3]", label, vm.comboStep)
						}
						if idx == 5 {
							if vm.selfEnergy >= 99.5 {
								return label + " [满]"
							}
							return fmt.Sprintf("%s %.0f%%", label, vm.selfEnergy)
						}
						return label
					},
					Style: textStyle(11, core.RGB(0xf8fafc)),
				},
			},
		}
	}

	dockBtn := func(testID, label string, active func() bool, onPress func()) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				onPress()
			},
			StyleFunc: func() core.Style {
				bg := core.RGBA(0x0f172a, 0.84)
				border := core.RGBA(0x475569, 0.6)
				if active != nil && active() {
					bg = core.RGBA(0x2563eb, 0.92)
					border = core.RGB(0x93c5fd)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.1,
					BorderColor:  border,
					CornerRadius: 7,
					Padding:      core.Symmetric(5, 6),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   textStyle(11, core.RGB(0xf1f5f9)),
				},
			},
		}
	}

	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Padding:        core.All(14),
			PaddingEnv:     core.EnvAll(core.EnvSafeArea),
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			// Top row: Party frames + Quest tracker (left) | Boss HP/Cast bar (center) | Radar Minimap + Feed (right)
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignStart, Gap: 12},
				Children: []core.Node{
					// Top-Left: Classic WoW Player Unit Frame (Avatar + HP/MP/Stamina), Party members & Quest Tracker
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignStart, Gap: 6},
						Children: []core.Node{
							core.View{
								TestID:        "hud-player-frame",
								PointerEvents: core.PointerEventsBoxNone,
								Style: core.Style{
									Width:        core.Pt(272),
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Background:   core.RGBA(0x0b0e1a, 0.90),
									BorderWidth:  1.2,
									BorderColor:  core.RGBA(0xfcd34d, 0.52),
									CornerRadius: 10,
									Padding:      core.Symmetric(7, 9),
									Gap:          9,
								},
								Children: []core.Node{
									base.Button{
										TestID: "hud-portrait-btn",
										OnPress: func(core.PressEvent) {
											open := !a.charOpen.Get()
											a.closeAllModals()
											a.charOpen.Set(open)
										},
										Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
										Children: []core.Node{
											core.Image{
												TestID: "hud-hero-portrait",
												SourceFunc: func() core.ImageSource {
													return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
												},
												Style: core.Style{
													Width:        core.Pt(46),
													Height:       core.Pt(46),
													CornerRadius: 23,
													BorderWidth:  1.5,
													BorderColor:  core.RGB(0xfcd34d),
													Overflow:     core.Hidden,
												},
											},
											core.View{
												Style: core.Style{
													Background:   core.RGBA(0x78350f, 0.96),
													BorderWidth:  1,
													BorderColor:  core.RGB(0xfde047),
													CornerRadius: 6,
													Padding:      core.Symmetric(1, 5),
												},
												Children: []core.Node{
													core.Text{
														TestID: "hud-level-badge",
														ContentFunc: func() string {
															vm := a.hud.Get()
															lvl := vm.level
															if lvl < 1 {
																lvl = 1
															}
															return fmt.Sprintf("Lv.%d", lvl)
														},
														Style: textStyle(9.5, core.RGB(0xfef08a)),
													},
												},
											},
										},
									},
									core.View{
										Style: core.Style{Width: core.Pt(196), Gap: 4},
										Children: []core.Node{
											core.Text{
												TestID: "player-vitals",
												ContentFunc: func() string {
													vm := a.hud.Get()
													status := fmt.Sprintf("%s · %s", a.activeHeroName(), vm.className)
													if vm.gliding {
														status += " [风之翼]"
													}
													if vm.shielded {
														status += " [护盾]"
													}
													if vm.cursed {
														status += " [诅咒]"
													}
													return status
												},
												Style: core.Style{
													Color:         core.RGB(0xf8fafc),
													FontSize:      11.5,
													FontWeight:    core.FontWeightBold,
													NumberOfLines: 1,
													TextOverflow:  core.EllipsizeTail,
												},
											},
											// Prominent WoW Player HP bar with overlaid HP/MaxHP readout
											core.View{
												TestID: "hud-hp-bar",
												Style: core.Style{
													Width:          core.Pt(196),
													Height:         core.Pt(16),
													Background:     core.RGBA(0x111827, 0.96),
													BorderWidth:    1,
													BorderColor:    core.RGBA(0x4ade80, 0.45),
													CornerRadius:   4,
													Overflow:       core.Hidden,
													JustifyContent: core.JustifyCenter,
													AlignItems:     core.AlignCenter,
												},
												Children: []core.Node{
													core.View{
														TestID: "hud-hp-fill",
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															pct := fillPercent(vm.selfHP, vm.selfMaxHP)
															col := core.RGB(0x16a34a)
															if pct < 35 {
																col = core.RGB(0xdc2626)
															} else if pct < 65 {
																col = core.RGB(0xd97706)
															}
															return core.Style{
																Position:   core.Absolute,
																Top:        core.Pt(0),
																Left:       core.Pt(0),
																Width:      core.Pt(core.Points(196 * pct / 100)),
																Height:     core.Pt(16),
																Background: col,
															}
														},
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															return fmt.Sprintf("%d / %d", vm.selfHP, vm.selfMaxHP)
														},
														Style: textStyle(10, core.RGB(0xffffff)),
													},
												},
											},
											// Mana bar with overlaid MP/MaxMP readout
											core.View{
												TestID: "hud-mp-bar",
												Style: core.Style{
													Width:          core.Pt(196),
													Height:         core.Pt(12),
													Background:     core.RGBA(0x111827, 0.95),
													BorderWidth:    1,
													BorderColor:    core.RGBA(0x38bdf8, 0.35),
													CornerRadius:   4,
													Overflow:       core.Hidden,
													JustifyContent: core.JustifyCenter,
													AlignItems:     core.AlignCenter,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															return core.Style{
																Position:   core.Absolute,
																Top:        core.Pt(0),
																Left:       core.Pt(0),
																Width:      core.Pt(core.Points(196 * fillPercent(vm.selfMana, vm.selfMaxMP) / 100)),
																Height:     core.Pt(12),
																Background: core.RGB(0x0284c7),
															}
														},
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															return fmt.Sprintf("%d / %d", vm.selfMana, vm.selfMaxMP)
														},
														Style: textStyle(8.5, core.RGB(0xe0f2fe)),
													},
												},
											},
											// Stamina bar (Sprint / Dodge-Dash / Wind-Gliding)
											core.View{
												Style: core.Style{
													Width:        core.Pt(196),
													Height:       core.Pt(4),
													Background:   core.RGBA(0x1e293b, 0.95),
													CornerRadius: 2,
													Overflow:     core.Hidden,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															pct := float32(100)
															if vm.selfMaxStam > 0 {
																pct = vm.selfStamina / vm.selfMaxStam * 100
																if pct < 0 {
																	pct = 0
																}
																if pct > 100 {
																	pct = 100
																}
															}
															return core.Style{
																Width:      core.Pt(core.Points(196 * pct / 100)),
																Height:     core.Pt(4),
																Background: core.RGB(0xfbbf24),
															}
														},
													},
												},
											},
										},
									},
								},
							},
							partyRow(0),
							partyRow(1),
							partyRow(2),
							partyRow(3),
							partyRow(4),
						},
					},
					// Top-Center: Boss Bar / Hub Banner
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.hud.Get().zone == protocol.ZoneHub || !a.hud.Get().connected },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: panel,
										Children: []core.Node{
											core.Text{
												TestID: "boss-frame",
												ContentFunc: func() string {
													vm := a.hud.Get()
													if !vm.connected {
														return "正在连接圣殿主城..."
													}
													if vm.compassLine != "" {
														return vm.compassLine
													}
													return "风起大陆 · 圣殿主城  ·  Space 跳跃/滑翔  ·  M 大地图  ·  V 技能书"
												},
												Style: textStyle(12, core.RGB(0xfde68a)),
											},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{
											Width:        core.Pt(350),
											Background:   core.RGBA(0x0f172a, 0.86),
											BorderWidth:  1.2,
											BorderColor:  core.RGBA(0xef4444, 0.55),
											CornerRadius: 11,
											Padding:      core.Symmetric(8, 12),
											Gap:          5,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														TestID: "boss-frame",
														ContentFunc: func() string {
															vm := a.hud.Get()
															line := fmt.Sprintf("%s [%s] P%d%s", vm.bossName, zhDifficultyByID(vm.difficulty), vm.bossPhase, zhElementBadge(vm.bossElement))
															if vm.bossShielded {
																line += "  [护盾减伤]"
															}
															if vm.bossExposed {
																line += "  [破防易伤]"
															}
															return line
														},
														Style: textStyle(13, core.RGB(0xfca5a5)),
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															if vm.bossTargetName != "" {
																return fmt.Sprintf("仇恨:%s · %d/%d", vm.bossTargetName, vm.bossHP, vm.bossMaxHP)
															}
															return fmt.Sprintf("%d / %d", vm.bossHP, vm.bossMaxHP)
														},
														Style: textStyle(11, core.RGB(0xfecaca)),
													},
												},
											},
											// Boss HP Fill Bar
											core.View{
												TestID: "boss-hp-bar",
												Style: core.Style{
													Width:        core.Pt(326),
													Height:       core.Pt(12),
													Background:   core.RGBA(0x1e293b, 0.96),
													BorderWidth:  1,
													BorderColor:  core.RGBA(0xfca5a5, 0.45),
													CornerRadius: 6,
													Overflow:     core.Hidden,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															col := core.RGB(0xef4444)
															if vm.bossShielded {
																col = core.RGB(0x8b5cf6)
															}
															return core.Style{
																Width:      core.Pt(core.Points(326 * fillPercent(vm.bossHP, vm.bossMaxHP) / 100)),
																Height:     core.Pt(12),
																Background: col,
															}
														},
													},
												},
											},
											// Boss Cast Bar (when casting)
											core.Show{
												When: func() bool { return a.hud.Get().bossCast != "" },
												Then: func(*core.Scope) core.Node {
													return core.View{
														Style: core.Style{Gap: 3},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	tag := ""
																	if vm.bossInterruptible {
																		tag = " · 可打断！"
																	}
																	return fmt.Sprintf("%s %.0f%%%s", vm.bossCast, vm.bossProg*100, tag)
																},
																Style: textStyle(11, core.RGB(0xfde047)),
															},
															core.View{
																Style: core.Style{
																	Height:       core.Pt(6),
																	Background:   core.RGBA(0x1e293b, 0.95),
																	CornerRadius: 3,
																	Overflow:     core.Hidden,
																},
																Children: []core.Node{
																	core.View{
																		StyleFunc: func() core.Style {
																			vm := a.hud.Get()
																			col := core.RGB(0xf97316)
																			if vm.bossInterruptible {
																				col = core.RGB(0xfacc15)
																			}
																			return core.Style{
																				Width:      core.Pct(vm.bossProg * 100),
																				Height:     core.Pt(6),
																				Background: col,
																			}
																		},
																	},
																},
															},
														},
													}
												},
											},
											core.Show{
												When: func() bool { return a.hud.Get().addsLine != "" },
												Then: func(*core.Scope) core.Node {
													return core.Text{
														ContentFunc: func() string { return a.hud.Get().addsLine },
														Style:       textStyle(11, core.RGB(0xd8b4fe)),
													}
												},
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().targetName != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "target-unit-frame",
										Style: core.Style{
											Width:        core.Pt(320),
											Background:   core.RGBA(0x0f172a, 0.88),
											BorderWidth:  1.2,
											BorderColor:  core.RGBA(0xf87171, 0.72),
											CornerRadius: 10,
											Padding:      core.Symmetric(7, 11),
											Gap:          5,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															lvlTag := ""
															if vm.targetLevel > 0 {
																lvlTag = fmt.Sprintf("Lv.%d ", vm.targetLevel)
															}
															return fmt.Sprintf("目标：%s%s%s (%.0fm)", lvlTag, vm.targetName, zhElementBadge(vm.targetElement), vm.targetDist)
														},
														Style: textStyle(12, core.RGB(0xfde68a)),
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															return fmt.Sprintf("%d / %d", vm.targetHP, vm.targetMaxHP)
														},
														Style: textStyle(11, core.RGB(0xfecaca)),
													},
												},
											},
											core.View{
												TestID: "target-hp-bar",
												Style: core.Style{
													Width:        core.Pt(298),
													Height:       core.Pt(11),
													Background:   core.RGBA(0x1e293b, 0.96),
													BorderWidth:  1,
													BorderColor:  core.RGBA(0xfca5a5, 0.38),
													CornerRadius: 5,
													Overflow:     core.Hidden,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															return core.Style{
																Width:      core.Pt(core.Points(298 * fillPercent(vm.targetHP, vm.targetMaxHP) / 100)),
																Height:     core.Pt(11),
																Background: core.RGB(0xef4444),
															}
														},
													},
												},
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().phaseBanner != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "phase-banner",
										Style: core.Style{
											Background:   core.RGBA(0x0f172a, 0.88),
											BorderWidth:  1.4,
											BorderColor:  core.RGB(0xfbbf24),
											CornerRadius: 10,
											Padding:      core.Symmetric(6, 16),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return a.hud.Get().phaseBanner },
												Style:       textStyle(13, core.RGB(0xfde68a)),
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().bannerLine != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: panel,
										Children: []core.Node{
											core.Text{
												TestID:      "encounter-banner",
												ContentFunc: func() string { return a.hud.Get().bannerLine },
												Style:       textStyle(13, core.RGB(0xfde047)),
											},
										},
									}
								},
							},
						},
					},
					// Top-Right: Circular Radar Minimap + WoW Right-Side Objective Tracker + Combat Feed
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignEnd, MaxWidth: core.Pt(244), Gap: 8},
						Children: []core.Node{
							a.minimapWidget(),
							core.Show{
								When: func() bool { return a.hud.Get().questLine != "" },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "quest-tracker-btn",
										OnPress: func(core.PressEvent) {
											a.bagOpen.Set(false)
											a.questOpen.Set(!a.questOpen.Get())
										},
										Style: core.Style{
											Width:        core.Pt(226),
											Background:   core.RGBA(0x090812, 0.62),
											BorderWidth:  1,
											BorderColor:  core.RGBA(0x3c305e, 0.55),
											CornerRadius: 4,
											Padding:      core.Edges{Top: 6, Bottom: 7, Left: 9, Right: 9},
											Gap:          5,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{
													Direction:      core.Row,
													JustifyContent: core.JustifySpaceBetween,
													AlignItems:     core.AlignCenter,
												},
												Children: []core.Node{
													core.Text{
														Content: "任务追踪",
														Style:   core.Style{Color: core.RGB(0xfacc15), FontSize: 11, FontWeight: core.FontWeightBold},
													},
													core.Text{
														Content: "L",
														Style:   core.Style{Color: core.RGB(0x94a3b8), FontSize: 9.5, FontWeight: core.FontWeightSemibold},
													},
												},
											},
											core.View{
												Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0xfacc15, 0.24)},
											},
											core.Text{
												TestID:      "quest-tracker",
												ContentFunc: func() string { return a.hud.Get().questLine },
												Style:       core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10.5, FontWeight: core.FontWeightMedium},
											},
										},
									}
								},
							},
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style: core.Style{
									MaxWidth:     core.Pt(210),
									Background:   core.RGBA(0x090812, 0.52),
									CornerRadius: 4,
									Padding:      core.Symmetric(3, 7),
								},
								Children: []core.Node{
									core.Text{
										TestID: "net-status",
										ContentFunc: func() string {
											vm := a.hud.Get()
											if gpuErr := a.gpuStatus.Get(); gpuErr != "" {
												return gpuErr
											}
											return fmt.Sprintf("房间 %d · %s · %.0f秒", vm.roomID, vm.mode, vm.encounterSec)
										},
										Style: textStyle(9.5, core.RGB(0x94a3b8)),
									},
								},
							},
							core.Text{
								TestID:      "combat-feed",
								ContentFunc: func() string { return a.hud.Get().feedLine },
								Style:       textStyle(10.5, core.RGB(0xfef08a)),
							},
						},
					},
				},
			},
			// Bottom row: Party Chat (left) | Player Vitals & 1-6 Skills (center) | Clickable MMO Dock (right)
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignEnd, Gap: 8},
				Children: []core.Node{
					// Bottom-Left: Party Chat Feed + Input
					core.View{
						Style: core.Style{Width: core.Pt(168), AlignItems: core.AlignStart, Gap: 6},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         panel,
								Children: []core.Node{
									core.Text{
										TestID: "chat-feed",
										ContentFunc: func() string {
											if line := a.hud.Get().chatLine; line != "" {
												return line
											}
											return "小队聊天 · 按 Enter 输入或 /roll"
										},
										Style: textStyle(11, core.RGB(0xdbeafe)),
									},
								},
							},
							core.Show{
								When: func() bool { return a.chatOpen.Get() },
								Then: func(*core.Scope) core.Node {
									return base.Input{
										TestID:      "chat-input",
										AutoFocus:   true,
										MaxLength:   protocol.MaxChatLen,
										Placeholder: "输入聊天内容或 /roll",
										Value:       func() string { return a.chatDraft.Get() },
										Style: core.Style{
											Width:        core.Pt(200),
											Background:   core.RGBA(0x0f172a, 0.94),
											BorderWidth:  1.2,
											BorderColor:  core.RGB(0x38bdf8),
											Color:        core.RGB(0xf8fafc),
											CornerRadius: 8,
											Padding:      core.Symmetric(6, 10),
											FontSize:     12,
										},
										OnChange: func(v string) { a.chatDraft.Set(v) },
										OnSubmit: func(text string) {
											a.submitChat(text)
										},
									}
								},
							},
						},
					},
					// Bottom-Center: Nearby NPC prompt + Player HP/MP/Cast Bars + 4 Clickable Skill Slots
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.hud.Get().npcPrompt != "" },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "npc-interact-prompt",
										OnPress: func(core.PressEvent) {
											a.interactNearbyNPC()
										},
										Style: core.Style{
											Background:   core.RGBA(0x0f172a, 0.90),
											BorderWidth:  1.4,
											BorderColor:  core.RGB(0xfbbf24),
											CornerRadius: 10,
											Padding:      core.Symmetric(6, 14),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return a.hud.Get().npcPrompt },
												Style:       textStyle(12, core.RGB(0xfef08a)),
											},
										},
									}
								},
							},
							// Compact WoW Cast Bar (visible only while casting a skill)
							core.Show{
								When: func() bool { return a.hud.Get().castSlot > 0 },
								Then: func(*core.Scope) core.Node {
									return core.View{
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Width:          core.Pt(260),
											Height:         core.Pt(18),
											Background:     core.RGBA(0x0b0e1a, 0.90),
											BorderWidth:    1,
											BorderColor:    core.RGBA(0xfbbf24, 0.65),
											CornerRadius:   5,
											Overflow:       core.Hidden,
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.View{
												StyleFunc: func() core.Style {
													prog := a.hud.Get().castProg
													if prog < 0 {
														prog = 0
													}
													if prog > 1 {
														prog = 1
													}
													return core.Style{
														Position:   core.Absolute,
														Top:        core.Pt(0),
														Left:       core.Pt(0),
														Width:      core.Pt(core.Points(260 * prog)),
														Height:     core.Pt(18),
														Background: core.RGB(0xd97706),
													}
												},
											},
											core.Text{
												ContentFunc: func() string {
													vm := a.hud.Get()
													if vm.castSlot > 0 && int(vm.castSlot) <= len(vm.skillLabels) {
														return fmt.Sprintf("吟唱 %s %.0f%%", vm.skillLabels[vm.castSlot-1], vm.castProg*100)
													}
													return ""
												},
												Style: textStyle(10.5, core.RGB(0xfef08a)),
											},
										},
									}
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 4},
								Children: []core.Node{
									skillSlot(0),
									skillSlot(1),
									skillSlot(2),
									skillSlot(3),
									skillSlot(4),
									skillSlot(5),
									base.Button{
										TestID: "potion-hp-btn",
										OnPress: func(core.PressEvent) {
											a.pendingUseHP = true
										},
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Gap:          3,
											Background:   core.RGBA(0x7f1d1d, 0.88),
											BorderWidth:  1,
											BorderColor:  core.RGB(0xf87171),
											CornerRadius: 8,
											Padding:      core.Symmetric(5, 5),
										},
										Children: []core.Node{
											core.Image{
												Source: artImageSource("icon_potion_hp.jpg"),
												Style:  core.Style{Width: core.Pt(15), Height: core.Pt(15), CornerRadius: 4, Overflow: core.Hidden},
											},
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("Q %d", bagItemCount(a.profileSig.Get(), "health-potion"))
												},
												Style: textStyle(10, core.RGB(0xfecaca)),
											},
										},
									},
									base.Button{
										TestID: "potion-mp-btn",
										OnPress: func(core.PressEvent) {
											a.pendingUseMP = true
										},
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Gap:          3,
											Background:   core.RGBA(0x1e3a8a, 0.88),
											BorderWidth:  1,
											BorderColor:  core.RGB(0x60a5fa),
											CornerRadius: 8,
											Padding:      core.Symmetric(5, 5),
										},
										Children: []core.Node{
											core.Image{
												Source: artImageSource("icon_potion_mp.jpg"),
												Style:  core.Style{Width: core.Pt(15), Height: core.Pt(15), CornerRadius: 4, Overflow: core.Hidden},
											},
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("7 %d", bagItemCount(a.profileSig.Get(), "mana-potion"))
												},
												Style: textStyle(10, core.RGB(0xbfdbfe)),
											},
										},
									},
								},
							},
							// Persistent Bottom Experience Bar (WoW x Genshin style)
							core.View{
								TestID:        "hud-xp-bar",
								PointerEvents: core.PointerEventsNone,
								Style: core.Style{
									Width:        core.Pt(540),
									Background:   core.RGBA(0x0f172a, 0.88),
									BorderWidth:  1.1,
									BorderColor:  core.RGBA(0xc084fc, 0.52),
									CornerRadius: 8,
									Padding:      core.Symmetric(5, 10),
									Gap:          4,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.Text{
												TestID: "hud-xp-text",
												ContentFunc: func() string {
													vm := a.hud.Get()
													lvl := vm.level
													if lvl < 1 {
														lvl = 1
													}
													next := vm.nextXP
													if next == 0 {
														next = 150
													}
													pct := float32(vm.xp) / float32(next) * 100
													if pct > 100 {
														pct = 100
													}
													return fmt.Sprintf("Lv.%d  ·  经验 %d / %d (%.0f%%)", lvl, vm.xp, next, pct)
												},
												Style: textStyle(11, core.RGB(0xe9d5ff)),
											},
											core.Text{
												ContentFunc: func() string {
													vm := a.hud.Get()
													if vm.talentPoints > 0 {
														return fmt.Sprintf("可分配天赋点 +%d (按 N)", vm.talentPoints)
													}
													return "击杀野外/副本怪物获取经验"
												},
												Style: textStyle(10, core.RGB(0xfde047)),
											},
										},
									},
									core.View{
										Style: core.Style{
											Width:        core.Pt(520),
											Height:       core.Pt(9),
											Background:   core.RGBA(0x1e1b4b, 0.96),
											BorderWidth:  1,
											BorderColor:  core.RGBA(0xa855f7, 0.45),
											CornerRadius: 5,
											Overflow:     core.Hidden,
										},
										Children: []core.Node{
											core.View{
												TestID: "hud-xp-fill",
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
														Width:      core.Pt(core.Points(520 * frac)),
														Height:     core.Pt(9),
														Background: core.RGB(0xa855f7),
													}
												},
											},
										},
									},
								},
							},
						},
					},
					// Bottom-Right: Clickable MMO System Dock
					core.View{
						Style: core.Style{AlignItems: core.AlignEnd, Gap: 5},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 4},
								Children: []core.Node{
									dockBtn("dock-char", "角色 C", func() bool { return a.charOpen.Get() }, func() {
										a.charOpen.Set(!a.charOpen.Get())
									}),
									dockBtn("dock-bag", "背包 B", func() bool { return a.bagOpen.Get() && a.bagTab.Get() == 0 }, func() {
										open := !(a.bagOpen.Get() && a.bagTab.Get() == 0)
										a.bagTab.Set(0)
										a.bagOpen.Set(open)
									}),
									dockBtn("dock-skills", "技能 V", func() bool { return a.skillOpen.Get() }, func() {
										open := !a.skillOpen.Get()
										a.closeAllModals()
										a.skillOpen.Set(open)
									}),
									dockBtn("dock-talent", "天赋 N", func() bool { return a.talentOpen.Get() }, func() {
										open := !a.talentOpen.Get()
										a.closeAllModals()
										a.talentOpen.Set(open)
									}),
									dockBtn("dock-quest", "任务 L", func() bool { return a.questOpen.Get() }, func() {
										open := !a.questOpen.Get()
										a.closeAllModals()
										a.questOpen.Set(open)
									}),
									dockBtn("dock-map", "地图 M", func() bool { return a.worldMapOpen.Get() }, func() {
										open := !a.worldMapOpen.Get()
										a.closeAllModals()
										a.worldMapOpen.Set(open)
									}),
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 4},
								Children: []core.Node{
									dockBtn("dock-shop", "商店", func() bool { return a.shopOpen.Get() }, func() {
										open := !a.shopOpen.Get()
										a.closeAllModals()
										a.shopOpen.Set(open)
									}),
									dockBtn("dock-meter", "统计 P", func() bool { return a.meterOpen.Get() }, func() {
										open := !a.meterOpen.Get()
										a.closeAllModals()
										a.meterOpen.Set(open)
									}),
									dockBtn("dock-zone", "主城 H", nil, func() {
										a.toggleHubDungeon()
									}),
									dockBtn("dock-wing", "切翼 J", nil, func() {
										a.cycleNextWing()
									}),
									dockBtn("dock-mute", "静音", func() bool { return a.mutedSig.Get() }, func() {
										next := !a.mutedSig.Get()
										a.mutedSig.Set(next)
										a.sfx.SetMuted(next)
									}),
									dockBtn("dock-lobby", "选角", nil, func() {
										a.closeAllModals()
										a.chatOpen.Set(false)
										a.disconnect()
										a.refreshSavedCharacters()
										a.lobbyCustomizeOpen.Set(false)
										a.lobbyCloseup.Set(false)
										a.lobbyCreating.Set(len(a.savedChars.Get().items) == 0)
										a.inLobby.Set(true)
									}),
								},
							},
						},
					},
				},
			},
		},
	}
}
