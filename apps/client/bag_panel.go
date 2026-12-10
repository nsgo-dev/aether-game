package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	bagCols     = 8
	bagRows     = 6
	bagCellSize = 52
	bagCellGap  = 4
	bagGridW    = bagCols*bagCellSize + (bagCols-1)*bagCellGap // 444
	bagWinWidth = bagGridW + 24                                // 468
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
	if g, ok := progression.GemByItemID(itemID); ok {
		return g.Desc
	}
	add("攻击", def.Stats["power"])
	add("生命", def.Stats["health"])
	add("法力", def.Stats["mana"])
	add("移速", def.Stats["move_speed"])
	if v := def.Stats["crit"]; v != 0 {
		if out != "" {
			out += " · "
		}
		out += fmt.Sprintf("暴击 +%.0f%%", v*100)
	}
	if v := def.Stats["cdr"]; v != 0 {
		if out != "" {
			out += " · "
		}
		out += fmt.Sprintf("冷却 -%.0f%%", v*100)
	}
	if v := def.Stats["reaction"]; v != 0 {
		if out != "" {
			out += " · "
		}
		out += fmt.Sprintf("反应 +%.0f%%", v*100)
	}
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

	bagSlotAt := func(slot int) (protocol.BagItemView, bool) {
		_ = a.profileSig.Get() // subscribe reactively to profile updates
		if slot < 0 || slot >= len(a.bagBySlot) {
			return protocol.BagItemView{}, false
		}
		bi := a.bagBySlot[slot]
		if bi.ItemID == "" || bi.Count == 0 {
			return protocol.BagItemView{}, false
		}
		return bi, true
	}

	activateBagSlot := func(slotIdx int) {
		bi, ok := bagSlotAt(slotIdx)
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

	lastClickSlot := -1
	var lastClickAt time.Time

	bagSlotCell := func(slotIdx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("bag-slot-%d", slotIdx),
			Role:   core.RoleButton,
			OnPress: func(ev core.PressEvent) {
				now := time.Now()
				isDouble := ev.Clicks >= 2 || (lastClickSlot == slotIdx && now.Sub(lastClickAt) <= 450*time.Millisecond)
				a.selectedBagSlot.Set(slotIdx)
				if isDouble {
					lastClickSlot = -1
					lastClickAt = time.Time{}
					activateBagSlot(slotIdx)
				} else {
					lastClickSlot = slotIdx
					lastClickAt = now
				}
			},
			OnContextMenu: func(core.ContextMenuEvent) {
				bi, ok := bagSlotAt(slotIdx)
				if !ok || a.session == nil {
					return
				}
				if def, exists := a.bundle.Items.Item(bi.ItemID); exists && def.Equip != "" {
					_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSalvageBagSlot, Arg: uint8(slotIdx)})
				}
			},
			OnMouseEnter: func(ev core.MouseEvent) {
				a.setHoveredItem(itemHoverTarget{kind: hoverBagSlot, slotIdx: slotIdx, pos: ev.PagePosition})
			},
			OnMouseLeave: func(core.MouseEvent) {
				a.clearHoveredItem(hoverBagSlot, slotIdx)
			},
			StyleFunc: func() core.Style {
				bi, ok := bagSlotAt(slotIdx)
				selected := a.selectedBagSlot.Get() == slotIdx
				border := aeCreamBorder
				bg := aeCreamAlt
				bw := core.Points(1.0)
				if ok {
					bg = aeNavy
					_, border, _ = zhItemRarity(a.bundle, bi.ItemID)
					bw = 1.6
				}
				if selected && ok {
					border = aeGoldBorder
					bw = 2.0
				}
				return core.Style{
					Width:        core.Pt(bagCellSize),
					Height:       core.Pt(bagCellSize),
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 8,
					Overflow:     core.Hidden,
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool {
						_, ok := bagSlotAt(slotIdx)
						return ok
					},
					Then: func(*core.Scope) core.Node {
						return core.Image{
							SourceFunc: func() core.ImageSource {
								bi, ok := bagSlotAt(slotIdx)
								if !ok {
									return core.ImageSource{}
								}
								return itemIconSource(bi.ItemID)
							},
							Style: fill,
						}
					},
				},
				// Stack count badge in bottom-right corner (classic WoW Bagnon look)
				core.Show{
					When: func() bool {
						bi, ok := bagSlotAt(slotIdx)
						return ok && bi.Count > 1
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Right:        core.Pt(1),
								Bottom:       core.Pt(1),
								Background:   core.RGBA(0x05040a, 0.78),
								CornerRadius: 2,
								Padding:      core.Symmetric(1, 4),
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										bi, ok := bagSlotAt(slotIdx)
										if !ok || bi.Count <= 1 {
											return ""
										}
										return fmt.Sprintf("%d", bi.Count)
									},
									Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold},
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

	buildRecipeRows := func() []core.Node {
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
					Background:     aeCreamCard,
					BorderWidth:    1,
					BorderColor:    aeCreamBorder,
					CornerRadius:   10,
					Padding:        core.Symmetric(6, 10),
					Gap:            8,
				},
				Children: []core.Node{
					core.Image{
						Source: itemIconSource(outItemID),
						Style: core.Style{
							Width:        core.Pt(34),
							Height:       core.Pt(34),
							CornerRadius: 6,
							BorderWidth:  1.4,
							BorderColor:  rarBorder,
							Overflow:     core.Hidden,
						},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
						Children: []core.Node{
							core.Text{
								Content: fmt.Sprintf("%s [%s]", zhItemByID(a.bundle, outItemID), rarLabel),
								Style:   core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
							core.Text{
								Content: fmt.Sprintf("%s · %d 星辉结晶", statsLine, costShards),
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 9.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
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
							bg := aeCreamAlt
							if can {
								bg = aeNavy
							}
							return core.Style{
								Background:   bg,
								BorderWidth:  1,
								BorderColor:  aeGoldBorder,
								CornerRadius: 999,
								Padding:      core.Symmetric(5, 11),
							}
						},
						Children: []core.Node{
							core.Text{Content: "锻造", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
						},
					},
				},
			}
		}
		return recipeRows
	}

	pouchSlot := func(artName string, borderHex uint32) core.Node {
		return core.Image{
			Source: artImageSource(artName),
			Style: core.Style{
				Width:        core.Pt(38),
				Height:       core.Pt(38),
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
				Width:        core.Pt(10),
				Height:       core.Pt(10),
				CornerRadius: 5,
				Background:   core.RGB(hex),
				BorderWidth:  0.8,
				BorderColor:  core.RGBA(0x000000, 0.55),
			},
		}
	}

	return base.FloatingWindow{
		ID:            "bag",
		TestID:        "bag-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.bagOpen.Set(false) },
		InitialOffset: a.dockRightOffset(bagWinWidth, 510, 24, 72),
		DefaultSize:   core.Size{Width: bagWinWidth, Height: 510},
		Style: core.Style{
			Width:        core.Pt(bagWinWidth),
			Background:   aeCreamBg,
			BorderWidth:  1.6,
			BorderColor:  aeGoldBorder,
			CornerRadius: 16,
			Padding:      core.Edges{Top: 12, Bottom: 12, Left: 12, Right: 12},
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 9},
				Children: []core.Node{
					// Header bar ("<Hero>的背包", 背包/锻造 tabs, Warm Cream Circular X) — drag anywhere via FloatingWindow OnPan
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
									core.Icon{SVG: lucide.ShoppingBag(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: aeGoldDarkText}},
									core.Text{
										ContentFunc: func() string {
											return a.activeHeroName() + "的背包"
										},
										Style: core.Style{Color: aeNavy, FontSize: 14.5, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											return fmt.Sprintf("%d / 48 格", len(a.profileSig.Get().Bag))
										},
										Style: core.Style{Color: aeTextSubOnCr, FontSize: 11, FontWeight: core.FontWeightSemibold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
								Children: []core.Node{
									core.Show{
										When: func() bool { return a.bagTab.Get() == 0 },
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
												Children: []core.Node{
													base.Button{
														TestID: "bag-sort",
														OnPress: func(core.PressEvent) {
															if a.session != nil {
																_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSortBag})
															}
														},
														Style: core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(4, 8)},
														Children: []core.Node{
															core.Text{Content: "整理", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
														},
													},
													base.Button{
														TestID: "bag-salvage-junk",
														OnPress: func(core.PressEvent) {
															if a.session != nil {
																_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSalvageJunk})
															}
														},
														Style: core.Style{Background: core.RGB(0xfef2f2), BorderWidth: 1, BorderColor: core.RGB(0xfca5a5), CornerRadius: 999, Padding: core.Symmetric(4, 8)},
														Children: []core.Node{
															core.Text{Content: "清垃圾", Style: core.Style{Color: core.RGB(0xb91c1c), FontSize: 10.5, FontWeight: core.FontWeightBold}},
														},
													},
												},
											}
										},
									},
									base.Button{
										TestID: "bag-tab-grid",
										OnPress: func(core.PressEvent) {
											a.bagTab.Set(0)
										},
										StyleFunc: func() core.Style {
											bg := aeCreamAlt
											if a.bagTab.Get() == 0 {
												bg = aeNavy
											}
											return core.Style{Background: bg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 10)}
										},
										Children: []core.Node{
											core.Text{
												Content: "背包",
												StyleFunc: func() core.Style {
													col := aeNavy
													if a.bagTab.Get() == 0 {
														col = aeGoldText
													}
													return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
												},
											},
										},
									},
									base.Button{
										TestID: "bag-tab-forge",
										OnPress: func(core.PressEvent) {
											a.bagTab.Set(1)
										},
										StyleFunc: func() core.Style {
											bg := aeCreamAlt
											if a.bagTab.Get() == 1 {
												bg = aeNavy
											}
											return core.Style{Background: bg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 10)}
										},
										Children: []core.Node{
											core.Text{
												Content: "锻造",
												StyleFunc: func() core.Style {
													col := aeNavy
													if a.bagTab.Get() == 1 {
														col = aeGoldText
													}
													return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
												},
											},
										},
									},
									base.Button{
										TestID: "bag-close",
										OnPress: func(core.PressEvent) {
											a.bagOpen.Set(false)
										},
										Style: core.Style{
											Width:          core.Pt(26),
											Height:         core.Pt(26),
											Background:     aeCreamAlt,
											BorderWidth:    1.2,
											BorderColor:    aeGoldBorder,
											CornerRadius:   13,
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.Icon{SVG: lucide.X(), Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: aeNavy}},
										},
									},
								},
							},
						},
					},

					// Body: 8x6 Aeloria Square Grid (double-click to use/equip) OR Shard Forge
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style:    core.Style{Gap: bagCellGap},
								Children: gridRows,
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.Scroll{
								TestID: "bag-forge-list",
								Style:  core.Style{MaxHeight: core.Pt(332)},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Gap: 6},
										Children: buildRecipeRows(),
									},
								},
							}
						},
					},

					// Toggleable 5-Bag Pouch Row
					core.Show{
						When: func() bool { return a.bagShowPouches.Get() },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Edges{Top: 2}},
								Children: []core.Node{
									pouchSlot("bag_pouch_0.jpg", 0xb8a070),
									pouchSlot("bag_pouch_0.jpg", 0xb8a070),
									pouchSlot("bag_pouch_1.jpg", 0x3b82f6),
									pouchSlot("bag_pouch_2.jpg", 0x7c3aed),
									pouchSlot("bag_pouch_2.jpg", 0x7c3aed),
									pouchSlot("bag_pouch_3.jpg", 0x64748b),
								},
							}
						},
					},

					// Bottom Footer: "隐藏包裹" toggle left | Gold/Silver/Copper + Shards right
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 2}},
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
										Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									core.Text{
										TestID: "bag-shard-count",
										ContentFunc: func() string {
											return fmt.Sprintf("◆ %d", shardCountInProfile(a.profileSig.Get()))
										},
										Style: core.Style{Color: core.RGB(0x6d28d9), FontSize: 12, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("%d", a.profileSig.Get().Gold)
												},
												Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
											},
											coinDot(0xeab308),
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("%d", (a.profileSig.Get().XP/3)%100)
												},
												Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
											},
											coinDot(0x94a3b8),
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("%d", (a.profileSig.Get().XP*7)%100)
												},
												Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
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
