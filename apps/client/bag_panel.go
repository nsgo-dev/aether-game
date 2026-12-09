package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	bagCols      = 8
	bagRows      = 6
	bagCellSize  = 40
	bagCellGap   = 3
	bagGridW     = bagCols*bagCellSize + (bagCols-1)*bagCellGap // 341
	bagWinWidth  = bagGridW + 20                                // 361
)

func bagItemAt(prof *protocol.ProfileUpdate, slot int) (protocol.BagItemView, bool) {
	if prof == nil {
		return protocol.BagItemView{}, false
	}
	for _, b := range prof.Bag {
		if int(b.Slot) == slot && b.ItemID != "" && b.Count > 0 {
			return b, true
		}
	}
	return protocol.BagItemView{}, false
}

func shardCountInProfile(prof *protocol.ProfileUpdate) int {
	if prof == nil {
		return 0
	}
	total := 0
	for _, b := range prof.Bag {
		if b.ItemID == "aether-shard" {
			total += int(b.Count)
		}
	}
	return total
}

func (a *clientApp) itemStatsLine(itemID string) string {
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return ""
	}
	var out string
	add := func(label string, v float64) {
		if v == 0 {
			return
		}
		if out != "" {
			out += " · "
		}
		if v == float64(int(v)) {
			out += fmt.Sprintf("%s +%d", label, int(v))
		} else {
			out += fmt.Sprintf("%s +%.1f", label, v)
		}
	}
	add("攻击", def.Stats["power"])
	add("生命", def.Stats["health"])
	add("法力", def.Stats["mana"])
	add("移速", def.Stats["move_speed"])
	return out
}

// bagModal renders a classic World of Warcraft Bagnon-style All-in-One Bag:
// draggable header ("<Hero>的背包" + red/gold X), dense 8x6 square icon grid with
// rarity borders & bottom-right stack counts, slim selected-item tooltip/equip strip,
// toggleable bottom bag pouch bar, and WoW Gold/Silver/Copper currency footer.
func (a *clientApp) bagModal() core.Node {
	fill := core.Style{
		Position: core.Absolute,
		Top:      core.Pt(0),
		Right:    core.Pt(0),
		Bottom:   core.Pt(0),
		Left:     core.Pt(0),
	}

	activateBagSlot := func(slotIdx int) {
		bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
		if !ok || a.session == nil {
			return
		}
		def, exists := a.bundle.Items.Item(bi.ItemID)
		if !exists {
			return
		}
		switch {
		case def.Equip != "":
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: uint8(slotIdx)})
		case def.HasTag("consumable"):
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(slotIdx)})
		case bi.ItemID == "aether-shard":
			a.bagTab.Set(1)
		}
	}

	bagSlotCell := func(slotIdx int) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("bag-slot-%d", slotIdx),
			OnPress: func(core.PressEvent) {
				prev := a.selectedBagSlot.Get()
				a.selectedBagSlot.Set(slotIdx)
				// Clicking an already-selected item uses a consumable, equips gear, or opens Forge for shards.
				if prev == slotIdx {
					activateBagSlot(slotIdx)
				}
			},
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				bi, ok := bagItemAt(prof, slotIdx)
				selected := a.selectedBagSlot.Get() == slotIdx
				border := core.RGBA(0x3a354d, 0.78)
				bg := core.RGBA(0x0c0b14, 0.88)
				bw := core.Points(1.0)
				if ok {
					_, border, _ = zhItemRarity(a.bundle, bi.ItemID)
					bw = 1.5
				}
				if selected && ok {
					border = core.RGB(0xfde047)
					bw = 1.8
				}
				return core.Style{
					Width:        core.Pt(bagCellSize),
					Height:       core.Pt(bagCellSize),
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 2,
					Overflow:     core.Hidden,
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool {
						_, ok := bagItemAt(a.profileSig.Get(), slotIdx)
						return ok
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							Style: fill,
							Children: []core.Node{
								core.Image{
									SourceFunc: func() core.ImageSource {
										bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
										if !ok {
											return core.ImageSource{}
										}
										return itemIconSource(bi.ItemID)
									},
									Style: fill,
								},
								// Stack count badge in bottom-right corner (classic WoW Bagnon look)
								core.Show{
									When: func() bool {
										bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
										return ok && bi.Count > 1
									},
									Then: func(*core.Scope) core.Node {
										return core.View{
											Style: core.Style{
												Position:     core.Absolute,
												Right:        core.Pt(1),
												Bottom:       core.Pt(1),
												Background:   core.RGBA(0x05040a, 0.78),
												CornerRadius: 2,
												Padding:      core.Symmetric(0, 3),
											},
											Children: []core.Node{
												core.Text{
													ContentFunc: func() string {
														bi, ok := bagItemAt(a.profileSig.Get(), slotIdx)
														if !ok || bi.Count <= 1 {
															return ""
														}
														return fmt.Sprintf("%d", bi.Count)
													},
													Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold},
												},
											},
										}
									},
								},
							},
						}
					},
				},
			},
		}
	}

	gridRows := make([]core.Node, bagRows)
	for r := range bagRows {
		cells := make([]core.Node, bagCols)
		for c := range bagCols {
			cells[c] = bagSlotCell(r*bagCols + c)
		}
		gridRows[r] = core.View{
			Style:    core.Style{Direction: core.Row, Gap: bagCellGap},
			Children: cells,
		}
	}

	recipes := a.bundle.Recipes.Recipes()
	recipeRows := make([]core.Node, len(recipes))
	for i, recDef := range recipes {
		recIdx := i
		rec := recDef
		var outItemID string
		if len(rec.Outputs) > 0 {
			outItemID = rec.Outputs[0].Item
		}
		var costShards int
		if len(rec.Inputs) > 0 {
			costShards = rec.Inputs[0].Quantity()
		}
		rarLabel, rarBorder, _ := zhItemRarity(a.bundle, outItemID)
		statsLine := a.itemStatsLine(outItemID)

		recipeRows[i] = core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     core.RGB(0x110e1d),
				BorderWidth:    1,
				BorderColor:    rarBorder,
				CornerRadius:   3,
				Padding:        core.Symmetric(6, 8),
				Gap:            8,
			},
			Children: []core.Node{
				core.Image{
					Source: itemIconSource(outItemID),
					Style: core.Style{
						Width:        core.Pt(34),
						Height:       core.Pt(34),
						CornerRadius: 2,
						BorderWidth:  1.2,
						BorderColor:  rarBorder,
						Overflow:     core.Hidden,
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%s [%s]", zhItemByID(a.bundle, outItemID), rarLabel),
							Style:   core.Style{Color: rarBorder, FontSize: 11, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
						core.Text{
							Content: fmt.Sprintf("%s · %d 碎片", statsLine, costShards),
							Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 9.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("forge-recipe-%d", recIdx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{
								Kind: protocol.CmdCraft,
								Arg:  uint8(recIdx),
							})
						}
					},
					StyleFunc: func() core.Style {
						can := shardCountInProfile(a.profileSig.Get()) >= costShards
						bg := core.RGB(0x272338)
						if can {
							bg = core.RGB(0xb45309)
						}
						return core.Style{
							Background:   bg,
							BorderWidth:  1,
							BorderColor:  core.RGB(0xd9a74a),
							CornerRadius: 3,
							Padding:      core.Symmetric(5, 9),
						}
					},
					Children: []core.Node{
						core.Text{Content: "锻造", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10.5, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	pouchSlot := func(artName string, borderHex uint32) core.Node {
		return core.Image{
			Source: artImageSource(artName),
			Style: core.Style{
				Width:        core.Pt(32),
				Height:       core.Pt(32),
				CornerRadius: 2,
				BorderWidth:  1.2,
				BorderColor:  core.RGB(borderHex),
				Overflow:     core.Hidden,
			},
		}
	}

	coinDot := func(hex uint32) core.Node {
		return core.View{
			Style: core.Style{
				Width:        core.Pt(9),
				Height:       core.Pt(9),
				CornerRadius: 5,
				Background:   core.RGB(hex),
				BorderWidth:  0.8,
				BorderColor:  core.RGBA(0x000000, 0.55),
			},
		}
	}

	return base.FloatingWindow{
		ID:          "bag",
		TestID:      "bag-modal",
		Stack:       a.winStack,
		OnClose:     func() { a.bagOpen.Set(false) },
		DefaultSize: core.Size{Width: bagWinWidth, Height: 430},
		Style: core.Style{
			Width:        core.Pt(bagWinWidth),
			Background:   core.RGBA(0x0b0a12, 0.96),
			BorderWidth:  1.4,
			BorderColor:  core.RGB(0x524578),
			CornerRadius: 4,
			Padding:      core.Edges{Top: 7, Bottom: 8, Left: 10, Right: 10},
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 6},
				Children: []core.Node{
					// Header bar ("<Hero>的背包", Forge toggle, Classic WoW Red/Gold X) — drag anywhere via FloatingWindow OnPan
					core.View{
						TestID:        "bag-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
			Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.View{
					PointerEvents: core.PointerEventsNone,
					Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Width:          core.Pt(18),
								Height:         core.Pt(18),
								Background:     core.RGB(0x1f1a2e),
								BorderWidth:    1,
								BorderColor:    core.RGB(0x8c734b),
								CornerRadius:   2,
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Text{Content: "↓", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						core.Text{
							ContentFunc: func() string {
								return a.activeHeroName() + "的背包"
							},
							Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 13, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
					Children: []core.Node{
						base.Button{
							TestID: "bag-tab-grid",
							OnPress: func(core.PressEvent) {
								a.bagTab.Set(0)
							},
							StyleFunc: func() core.Style {
								bg := core.RGB(0x1a1729)
								border := core.RGB(0x473d66)
								if a.bagTab.Get() == 0 {
									bg = core.RGB(0x312659)
									border = core.RGB(0x9f7aea)
								}
								return core.Style{Background: bg, BorderWidth: 1, BorderColor: border, CornerRadius: 2, Padding: core.Symmetric(2, 6)}
							},
							Children: []core.Node{
								core.Text{Content: "背包", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID: "bag-tab-forge",
							OnPress: func(core.PressEvent) {
								a.bagTab.Set(1)
							},
							StyleFunc: func() core.Style {
								bg := core.RGB(0x1a1729)
								border := core.RGB(0x473d66)
								if a.bagTab.Get() == 1 {
									bg = core.RGB(0x78350f)
									border = core.RGB(0xfbbf24)
								}
								return core.Style{Background: bg, BorderWidth: 1, BorderColor: border, CornerRadius: 2, Padding: core.Symmetric(2, 6)}
							},
							Children: []core.Node{
								core.Text{Content: "锻造", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID: "bag-close",
							OnPress: func(core.PressEvent) {
								a.bagOpen.Set(false)
							},
							Style: core.Style{
								Width:          core.Pt(20),
								Height:         core.Pt(20),
								Background:     core.RGB(0x8c1d18),
								BorderWidth:    1.2,
								BorderColor:    core.RGB(0xd9a74a),
								CornerRadius:   2,
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Text{Content: "×", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold}},
							},
						},
					},
				},
			},
		},

		// Body: 8x6 Classic WoW Square Grid OR Compact Shard Forge
		core.Show{
			When: func() bool { return a.bagTab.Get() == 0 },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{Gap: 6},
					Children: []core.Node{
						core.View{
							Style:    core.Style{Gap: bagCellGap},
							Children: gridRows,
						},
						// Slim selected-item tooltip & equip/auto-equip strip
						core.View{
							Style: core.Style{
								Direction:      core.Row,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifySpaceBetween,
								Background:     core.RGB(0x12101d),
								BorderWidth:    1,
								BorderColor:    core.RGB(0x3a3254),
								CornerRadius:   2,
								Padding:        core.Symmetric(5, 7),
								Gap:            6,
							},
							Children: []core.Node{
								core.View{
									Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
									Children: []core.Node{
										core.Text{
											TestID: "bag-selected-title",
											ContentFunc: func() string {
												bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
												if !ok {
													return "点击物品查看属性 · G 一键换装"
												}
												return fmt.Sprintf("%s  x%d", zhItemByID(a.bundle, bi.ItemID), bi.Count)
											},
											StyleFunc: func() core.Style {
												bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
												col := core.RGB(0x94a3b8)
												if ok {
													_, col, _ = zhItemRarity(a.bundle, bi.ItemID)
												}
												return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail}
											},
										},
										core.Text{
											ContentFunc: func() string {
												bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
												if !ok {
													if n := a.profileSig.Get().LastNotice; n != "" {
														return zhNotice(n)
													}
													return "击败怪物与副本首领收集装备与药水"
												}
												if s := a.itemStatsLine(bi.ItemID); s != "" {
													return s
												}
												return zhItemDesc(a.bundle, bi.ItemID)
											},
											Style: core.Style{Color: core.RGB(0x4ade80), FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
										},
									},
								},
								base.Button{
									TestID: "bag-equip-selected",
									OnPress: func(core.PressEvent) {
										activateBagSlot(a.selectedBagSlot.Get())
									},
									StyleFunc: func() core.Style {
										bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
										bg := core.RGB(0x232033)
										if ok {
											if def, exists := a.bundle.Items.Item(bi.ItemID); exists {
												switch {
												case def.Equip != "":
													bg = core.RGB(0x2563eb)
												case def.HasTag("consumable"):
													bg = core.RGB(0x059669)
												case bi.ItemID == "aether-shard":
													bg = core.RGB(0xb45309)
												}
											}
										}
										return core.Style{Background: bg, BorderWidth: 1, BorderColor: core.RGB(0x4c4270), CornerRadius: 2, Padding: core.Symmetric(4, 8)}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												bi, ok := bagItemAt(a.profileSig.Get(), a.selectedBagSlot.Get())
												if ok {
													if def, exists := a.bundle.Items.Item(bi.ItemID); exists {
														switch {
														case def.Equip != "":
															return "穿戴"
														case def.HasTag("consumable"):
															return "使用"
														case bi.ItemID == "aether-shard":
															return "锻造"
														}
													}
												}
												return "使用"
											},
											Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold},
										},
									},
								},
								base.Button{
									TestID: "bag-auto-equip",
									OnPress: func(core.PressEvent) {
										if a.session != nil {
											_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
										}
									},
									Style: core.Style{Background: core.RGB(0x1f2b3a), BorderWidth: 1, BorderColor: core.RGB(0x38bdf8), CornerRadius: 2, Padding: core.Symmetric(4, 7)},
									Children: []core.Node{
										core.Text{Content: "换装", Style: core.Style{Color: core.RGB(0xbae6fd), FontSize: 10, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
						core.Show{
							When: func() bool { return a.profileSig.Get().LastNotice != "" },
							Then: func(*core.Scope) core.Node {
								return core.Text{
									TestID: "bag-notice",
									ContentFunc: func() string {
										return zhNotice(a.profileSig.Get().LastNotice)
									},
									Style: core.Style{Color: core.RGB(0xfde047), FontSize: 9.5, FontWeight: core.FontWeightSemibold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
								}
							},
						},
					},
				}
			},
			Else: func(*core.Scope) core.Node {
				return core.View{
					TestID:   "bag-forge-list",
					Style:    core.Style{Gap: 5},
					Children: recipeRows,
				}
			},
		},

		// Toggleable 5-Bag Pouch Row (classic WoW Bagnon bottom bag bar)
		core.Show{
			When: func() bool { return a.bagShowPouches.Get() },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, Padding: core.Edges{Top: 2}},
					Children: []core.Node{
						pouchSlot("bag_pouch_0.jpg", 0x9ca3af),
						pouchSlot("bag_pouch_0.jpg", 0x9ca3af),
						pouchSlot("bag_pouch_1.jpg", 0x3b82f6),
						pouchSlot("bag_pouch_2.jpg", 0xa855f7),
						pouchSlot("bag_pouch_2.jpg", 0xa855f7),
						pouchSlot("bag_pouch_3.jpg", 0x64748b),
					},
				}
			},
		},

		// Bottom Footer: "隐藏包裹" toggle left | WoW Gold/Silver/Copper + Shards right
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 1}},
			Children: []core.Node{
				base.Button{
					TestID: "bag-toggle-pouches",
					OnPress: func(core.PressEvent) {
						a.bagShowPouches.Set(!a.bagShowPouches.Get())
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if a.bagShowPouches.Get() {
									return "隐藏包裹"
								}
								return "显示包裹"
							},
							Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 11, FontWeight: core.FontWeightSemibold},
						},
					},
				},
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						core.Text{
							TestID: "bag-shard-count",
							ContentFunc: func() string {
								return fmt.Sprintf("◆%d", shardCountInProfile(a.profileSig.Get()))
							},
							Style: core.Style{Color: core.RGB(0xc084fc), FontSize: 11, FontWeight: core.FontWeightBold},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										return fmt.Sprintf("%d", a.profileSig.Get().Gold)
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightBold},
								},
								coinDot(0xfacc15),
								core.Text{
									ContentFunc: func() string {
										return fmt.Sprintf("%d", (a.profileSig.Get().XP/3)%100)
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightBold},
								},
								coinDot(0xcbd5e1),
								core.Text{
									ContentFunc: func() string {
										return fmt.Sprintf("%d", (a.profileSig.Get().XP*7)%100)
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11, FontWeight: core.FontWeightBold},
								},
								coinDot(0xd97706),
							},
						},
					},
				},
			},
		},
				},
			}
		},
	}
}
