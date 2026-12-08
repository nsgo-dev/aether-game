package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) itemStatsLine(itemID string) string {
	if itemID == "" || a.bundle == nil || a.bundle.Items == nil {
		return ""
	}
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return ""
	}
	var parts []string
	if v := def.Stats["power"]; v > 0 {
		parts = append(parts, fmt.Sprintf("+%.0f 战力", v))
	}
	if v := def.Stats["health"]; v > 0 {
		parts = append(parts, fmt.Sprintf("+%.0f 生命", v))
	}
	if v := def.Stats["mana"]; v > 0 {
		parts = append(parts, fmt.Sprintf("+%.0f 法力", v))
	}
	if v := def.Stats["move_speed"]; v > 0 {
		parts = append(parts, fmt.Sprintf("+%.1f 移速", v))
	}
	return strings.Join(parts, " · ")
}

func bagItemAt(prof *protocol.ProfileUpdate, slot int) (protocol.BagItemView, bool) {
	if prof == nil {
		return protocol.BagItemView{}, false
	}
	for _, bi := range prof.Bag {
		if int(bi.Slot) == slot {
			return bi, true
		}
	}
	return protocol.BagItemView{}, false
}

func shardCountInProfile(prof *protocol.ProfileUpdate) int {
	if prof == nil {
		return 0
	}
	total := 0
	for _, bi := range prof.Bag {
		if bi.ItemID == "aether-shard" {
			total += int(bi.Count)
		}
	}
	return total
}

func (a *clientApp) bagModal() core.Node {
	equipCard := func(slotIdx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("equip-slot-%d", slotIdx),
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				_, border, bg := zhItemRarity(a.bundle, prof.Equipped[slotIdx])
				return core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          10,
					Background:   bg,
					BorderWidth:  1.5,
					BorderColor:  border,
					CornerRadius: 10,
					Padding:      core.Symmetric(8, 10),
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:          core.Pt(34),
						Height:         core.Pt(34),
						Background:     core.RGBA(0x0f172a, 0.72),
						CornerRadius:   8,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
					},
					Children: []core.Node{
						core.Text{
							Content: zhEquipSlotNames[slotIdx],
							Style:   core.Style{Color: core.RGB(0xfcd34d), FontSize: 11, FontWeight: core.FontWeightBold},
						},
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
									return zhEquipSlotNames[slotIdx] + enh + " · 未装备"
								}
								return zhItemByID(a.bundle, id) + enh
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								id := prof.Equipped[slotIdx]
								if id == "" {
									return "点击右侧背包装备穿戴"
								}
								rar, _, _ := zhItemRarity(a.bundle, id)
								stats := a.itemStatsLine(id)
								if stats != "" {
									return rar + "  ·  " + stats
								}
								return rar
							},
							Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightMedium},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("equip-enhance-%d", slotIdx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnhanceSlot, Arg: uint8(slotIdx)})
						}
					},
					Style: core.Style{
						Background:   core.RGBA(0xb45309, 0.88),
						CornerRadius: 6,
						Padding:      core.Symmetric(5, 8),
					},
					Children: []core.Node{
						core.Text{
							Content: "强化",
							Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	bagSlotButton := func(slotIdx int) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("bag-slot-%d", slotIdx),
			OnPress: func(core.PressEvent) {
				a.selectedBagSlot.Set(slotIdx)
			},
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				bi, ok := bagItemAt(prof, slotIdx)
				id := ""
				if ok {
					id = bi.ItemID
				}
				_, border, bg := zhItemRarity(a.bundle, id)
				bw := float32(1.2)
				if a.selectedBagSlot.Get() == slotIdx {
					border = core.RGB(0xfef08a)
					bw = 2.2
				}
				return core.Style{
					Width:          core.Pt(96),
					Height:         core.Pt(64),
					Background:     bg,
					BorderWidth:    core.Points(bw),
					BorderColor:    border,
					CornerRadius:   9,
					Padding:        core.All(6),
					JustifyContent: core.JustifySpaceBetween,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
								if !ok {
									return ""
								}
								return zhSlotGlyph(a.bundle, bi.ItemID)
							},
							Style: core.Style{Color: core.RGB(0xfcd34d), FontSize: 10, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
								if !ok || bi.Count <= 1 {
									return ""
								}
								return fmt.Sprintf("x%d", bi.Count)
							},
							Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
						if !ok {
							return ""
						}
						return zhItemByID(a.bundle, bi.ItemID)
					},
					Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightSemibold},
				},
			},
		}
	}

	bagGridRows := make([]core.Node, 4)
	for r := range 4 {
		cols := make([]core.Node, 4)
		for c := range 4 {
			idx := r*4 + c
			if idx < progression.BagSize {
				cols[c] = bagSlotButton(idx)
			}
		}
		bagGridRows[r] = core.View{
			Style:    core.Style{Direction: core.Row, Gap: 8},
			Children: cols,
		}
	}

	recipes := a.bundle.Recipes.Recipes()
	recipeRows := make([]core.Node, len(recipes))
	for i, rec := range recipes {
		idx := i
		rDef := rec
		outID := ""
		if len(rDef.Outputs) > 0 {
			outID = rDef.Outputs[0].Item
		}
		needShards := 0
		if len(rDef.Inputs) > 0 {
			needShards = rDef.Inputs[0].Quantity()
		}
		rar, border, bg := zhItemRarity(a.bundle, outID)
		recipeRows[i] = core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     bg,
				BorderWidth:    1.2,
				BorderColor:    border,
				CornerRadius:   10,
				Padding:        core.Symmetric(8, 12),
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%s  [%s]", zhItemByID(a.bundle, outID), rar),
							Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							Content: fmt.Sprintf("%s  ·  消耗 %d 以太碎片", a.itemStatsLine(outID), needShards),
							Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11, FontWeight: core.FontWeightMedium},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("forge-recipe-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdCraft, Arg: uint8(idx)})
						}
					},
					StyleFunc: func() core.Style {
						canAfford := shardCountInProfile(a.profileSig.Get()) >= needShards
						btnBg := core.RGBA(0x334155, 0.78)
						if canAfford {
							btnBg = core.RGB(0xd97706)
						}
						return core.Style{
							Background:   btnBg,
							CornerRadius: 8,
							Padding:      core.Symmetric(7, 14),
						}
					},
					Children: []core.Node{
						core.Text{
							Content: "锻造",
							Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	tabButton := func(tabIdx int, label, testID string) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				a.bagTab.Set(tabIdx)
			},
			StyleFunc: func() core.Style {
				bg := core.RGBA(0x1e293b, 0.85)
				if a.bagTab.Get() == tabIdx {
					bg = core.RGB(0x2563eb)
				}
				return core.Style{
					Background:   bg,
					CornerRadius: 8,
					Padding:      core.Symmetric(6, 12),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightSemibold},
				},
			},
		}
	}

	return core.View{
		TestID: "bag-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x020617, 0.56),
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Padding:        core.All(24),
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(736),
					Background:   core.RGBA(0x0f172a, 0.96),
					BorderWidth:  1.5,
					BorderColor:  core.RGBA(0x64748b, 0.55),
					CornerRadius: 16,
					Padding:      core.All(18),
					Gap:          14,
				},
				Children: []core.Node{
					// Header row
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{
										Content: "角色 · 装备与背包",
										Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{
											Background:   core.RGBA(0x065f46, 0.72),
											CornerRadius: 8,
											Padding:      core.Symmetric(3, 8),
										},
										Children: []core.Node{
											core.Text{
												TestID: "bag-shard-count",
												ContentFunc: func() string {
													prof := a.profileSig.Get()
													return fmt.Sprintf("金币：%d  ·  碎片：%d", prof.Gold, shardCountInProfile(prof))
												},
												Style: core.Style{Color: core.RGB(0x6ee7b7), FontSize: 11, FontWeight: core.FontWeightBold},
											},
										},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									tabButton(0, "背包格子", "bag-tab-grid"),
									tabButton(1, "碎片锻造", "bag-tab-forge"),
									base.Button{
										TestID: "bag-auto-equip",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
											}
										},
										Style: core.Style{
											Background:   core.RGB(0x0f766e),
											CornerRadius: 8,
											Padding:      core.Symmetric(6, 12),
										},
										Children: []core.Node{
											core.Text{
												Content: "一键换装 (G)",
												Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightSemibold},
											},
										},
									},
									base.Button{
										TestID: "bag-close",
										OnPress: func(core.PressEvent) {
											a.bagOpen.Set(false)
										},
										Style: core.Style{
											Background:   core.RGBA(0x334155, 0.85),
											CornerRadius: 8,
											Padding:      core.Symmetric(6, 10),
										},
										Children: []core.Node{
											core.Text{
												Content: "关闭",
												Style:   core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold},
											},
										},
									},
								},
							},
						},
					},
					// Body split: Character + 3 Equipment Slots (left) | Bag Grid or Forge (right)
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 16, AlignItems: core.AlignStart},
						Children: []core.Node{
							// Left column: Character stats + 3 equipment slots
							core.View{
								Style: core.Style{Width: core.Pt(258), Gap: 10},
								Children: []core.Node{
									core.View{
										Style: core.Style{
											Background:   core.RGBA(0x1e293b, 0.82),
											CornerRadius: 10,
											Padding:      core.All(12),
											Gap:          6,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													vm := a.hud.Get()
													prof := a.profileSig.Get()
													return fmt.Sprintf("%s  ·  Lv.%d  ·  通关 %d", vm.className, max(uint16(1), prof.Level), prof.Clears)
												},
												Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold},
											},
											// XP bar
											core.View{
												Style: core.Style{
													Height:       core.Pt(6),
													Background:   core.RGBA(0x0f172a, 0.9),
													CornerRadius: 3,
													Overflow:     core.Hidden,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															prof := a.profileSig.Get()
															pct := float32(0)
															if prof.NextXP > 0 {
																pct = float32(prof.XP) / float32(prof.NextXP) * 100
																if pct > 100 {
																	pct = 100
																}
															}
															return core.Style{
																Width:      core.Pct(pct),
																Height:     core.Pt(6),
																Background: core.RGB(0x38bdf8),
															}
														},
													},
												},
											},
											core.Text{
												ContentFunc: func() string {
													prof := a.profileSig.Get()
													return fmt.Sprintf("经验 %d/%d  ·  +%d 生命  +%d 战力  +%.1f 移速",
														prof.XP, prof.NextXP, prof.BonusHP, prof.BonusPower, prof.BonusSpeed)
												},
												Style: core.Style{Color: core.RGB(0x93c5fd), FontSize: 10, FontWeight: core.FontWeightMedium},
											},
										},
									},
									equipCard(0),
									equipCard(1),
									equipCard(2),
								},
							},
							// Right column: Tab 0 (4x4 Bag + Inspector) or Tab 1 (Shard Forge)
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 10},
								Children: []core.Node{
									core.Show{
										When: func() bool { return a.bagTab.Get() == 0 },
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Gap: 10},
												Children: append(bagGridRows,
													// Item Inspector card
													core.View{
														TestID: "bag-inspector",
														Style: core.Style{
															Background:   core.RGBA(0x1e293b, 0.85),
															CornerRadius: 10,
															Padding:      core.All(12),
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          12,
														},
														Children: []core.Node{
															core.View{
																Style: core.Style{FlexGrow: 1, Gap: 3},
																Children: []core.Node{
																	core.Text{
																		TestID: "bag-inspector-title",
																		ContentFunc: func() string {
																			bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
																			if !ok {
																				return "选择背包格子查看详情"
																			}
																			rar, _, _ := zhItemRarity(a.bundle, bi.ItemID)
																			return fmt.Sprintf("%s  [%s]  x%d", zhItemByID(a.bundle, bi.ItemID), rar, bi.Count)
																		},
																		Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold},
																	},
																	core.Text{
																		ContentFunc: func() string {
																			bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
																			if !ok {
																				return "击败副本首领获取装备与以太碎片"
																			}
																			stats := a.itemStatsLine(bi.ItemID)
																			desc := zhItemDesc(a.bundle, bi.ItemID)
																			if stats != "" {
																				return stats + "  ·  " + desc
																			}
																			return desc
																		},
																		Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
																	},
																},
															},
															base.Button{
																TestID: "bag-equip-selected",
																OnPress: func(core.PressEvent) {
																	slot := a.selectedBagSlot.Get()
																	bi, ok := bagItemAt(a.profileSig.Get(), slot)
																	if !ok || a.session == nil {
																		return
																	}
																	if def, exists := a.bundle.Items.Item(bi.ItemID); exists && def.Equip != "" {
																		_ = a.session.SendCommand(protocol.Command{
																			Kind: protocol.CmdEquipBagSlot,
																			Arg:  uint8(slot),
																		})
																	}
																},
																StyleFunc: func() core.Style {
																	bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
																	canEquip := false
																	if ok {
																		if def, exists := a.bundle.Items.Item(bi.ItemID); exists && def.Equip != "" {
																			canEquip = true
																		}
																	}
																	bg := core.RGBA(0x334155, 0.72)
																	if canEquip {
																		bg = core.RGB(0x2563eb)
																	}
																	return core.Style{
																		Background:   bg,
																		CornerRadius: 8,
																		Padding:      core.Symmetric(8, 14),
																	}
																},
																Children: []core.Node{
																	core.Text{
																		Content: "穿戴装备",
																		Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightSemibold},
																	},
																},
															},
														},
													},
												),
											}
										},
										Else: func(*core.Scope) core.Node {
											return core.View{
												TestID:   "bag-forge-list",
												Style:    core.Style{Gap: 8},
												Children: recipeRows,
											}
										},
									},
								},
							},
						},
					},
					// Footer status notice
					core.Text{
						TestID: "bag-notice",
						ContentFunc: func() string {
							if n := a.profileSig.Get().LastNotice; n != "" {
								return zhNotice(n)
							}
							return "快捷键：B 背包 · G 一键换装 · K 快捷锻造"
						},
						Style: core.Style{Color: core.RGB(0xfde047), FontSize: 11, FontWeight: core.FontWeightSemibold},
					},
				},
			},
		},
	}
}
