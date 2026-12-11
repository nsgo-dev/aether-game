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

	bankSlotAt := func(slot int) (protocol.BagItemView, bool) {
		_ = a.profileSig.Get()
		if slot < 0 || slot >= len(a.bankBySlot) {
			return protocol.BagItemView{}, false
		}
		bi := a.bankBySlot[slot]
		if bi.ItemID == "" || bi.Count == 0 {
			return protocol.BagItemView{}, false
		}
		return bi, true
	}

	itemMatchesBagFilter := func(itemID string, filter int) bool {
		if filter == 0 {
			return true
		}
		def, ok := a.bundle.Items.Item(itemID)
		if !ok {
			return false
		}
		switch filter {
		case 1: // 装备
			return def.Equip != ""
		case 2: // 消耗品
			return def.HasTag("consumable")
		case 3: // 材料/宝石
			return def.HasTag("material") || def.HasTag("gem")
		default:
			return true
		}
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
		case def.HasTag("consumable"), def.HasTag("gem"):
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(slotIdx)})
		case bi.ItemID == "aether-shard":
			a.bagTab.Set(1)
		}
	}

	lastClickSlot := -1
	var lastClickAt time.Time
	lastBankClick := -1
	var lastBankAt time.Time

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
				op := core.Alpha(1.0)
				if ok {
					bg = aeNavy
					_, border, _ = zhItemRarity(a.bundle, bi.ItemID)
					bw = 1.6
					if !itemMatchesBagFilter(bi.ItemID, a.bagFilter.Get()) {
						op = core.Alpha(0.22)
					}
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
					Opacity:      op,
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
				// Top-left Soulbound badge
				core.Show{
					When: func() bool {
						bi, ok := bagSlotAt(slotIdx)
						return ok && bi.Flags&protocol.ItemFlagBound != 0
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Left:         core.Pt(2),
								Top:          core.Pt(2),
								Background:   core.RGBA(0x0b0e1a, 0.82),
								BorderWidth:  0.8,
								BorderColor:  core.RGB(0xfbbf24),
								CornerRadius: 3,
								Padding:      core.Symmetric(0, 3),
							},
							Children: []core.Node{
								core.Text{Content: "绑", Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 8, FontWeight: core.FontWeightBold}},
							},
						}
					},
				},
				// Stack count badge in bottom-right corner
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

	bankSlotCell := func(slotIdx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("bank-slot-%d", slotIdx),
			Role:   core.RoleButton,
			OnPress: func(ev core.PressEvent) {
				now := time.Now()
				isDouble := ev.Clicks >= 2 || (lastBankClick == slotIdx && now.Sub(lastBankAt) <= 450*time.Millisecond)
				a.selectedBankSlot.Set(slotIdx)
				if isDouble {
					lastBankClick = -1
					lastBankAt = time.Time{}
					if _, ok := bankSlotAt(slotIdx); ok && a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdWithdrawBankSlot, Arg: uint8(slotIdx)})
					}
				} else {
					lastBankClick = slotIdx
					lastBankAt = now
				}
			},
			OnMouseEnter: func(ev core.MouseEvent) {
				a.setHoveredItem(itemHoverTarget{kind: hoverBankSlot, slotIdx: slotIdx, pos: ev.PagePosition})
			},
			OnMouseLeave: func(core.MouseEvent) {
				a.clearHoveredItem(hoverBankSlot, slotIdx)
			},
			StyleFunc: func() core.Style {
				bi, ok := bankSlotAt(slotIdx)
				selected := a.selectedBankSlot.Get() == slotIdx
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
						_, ok := bankSlotAt(slotIdx)
						return ok
					},
					Then: func(*core.Scope) core.Node {
						return core.Image{
							SourceFunc: func() core.ImageSource {
								bi, ok := bankSlotAt(slotIdx)
								if !ok {
									return core.ImageSource{}
								}
								return itemIconSource(bi.ItemID)
							},
							Style: fill,
						}
					},
				},
				core.Show{
					When: func() bool {
						bi, ok := bankSlotAt(slotIdx)
						return ok && bi.Flags&protocol.ItemFlagBound != 0
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Left:         core.Pt(2),
								Top:          core.Pt(2),
								Background:   core.RGBA(0x0b0e1a, 0.82),
								BorderWidth:  0.8,
								BorderColor:  core.RGB(0xfbbf24),
								CornerRadius: 3,
								Padding:      core.Symmetric(0, 3),
							},
							Children: []core.Node{
								core.Text{Content: "绑", Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 8, FontWeight: core.FontWeightBold}},
							},
						}
					},
				},
				core.Show{
					When: func() bool {
						bi, ok := bankSlotAt(slotIdx)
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
										bi, ok := bankSlotAt(slotIdx)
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
	bankRows := make([]core.Node, bagRows)
	for r := range bagRows {
		cells := make([]core.Node, bagCols)
		bcells := make([]core.Node, bagCols)
		for c := range bagCols {
			cells[c] = bagSlotCell(r*bagCols + c)
			bcells[c] = bankSlotCell(r*bagCols + c)
		}
		gridRows[r] = core.View{
			Style:    core.Style{Direction: core.Row, Gap: bagCellGap},
			Children: cells,
		}
		bankRows[r] = core.View{
			Style:    core.Style{Direction: core.Row, Gap: bagCellGap},
			Children: bcells,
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
		InitialOffset: a.dockRightOffset(bagWinWidth, 558, 24, 62),
		DefaultSize:   core.Size{Width: bagWinWidth, Height: 558},
		Style: core.Style{
			Width:        core.Pt(bagWinWidth),
			Background:   aeCreamBg,
			BorderWidth:  1.6,
			BorderColor:  aeGoldBorder,
			CornerRadius: 16,
			Padding:      core.Edges{Top: 11, Bottom: 11, Left: 12, Right: 12},
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			filterPill := func(idx int, label string) core.Node {
				return base.Button{
					TestID:  fmt.Sprintf("bag-filter-%d", idx),
					OnPress: func(core.PressEvent) { a.bagFilter.Set(idx) },
					StyleFunc: func() core.Style {
						active := a.bagFilter.Get() == idx
						bg := aeCreamAlt
						border := aeCreamBorder
						if active {
							bg = aeNavy
							border = aeGoldBorder
						}
						return core.Style{Background: bg, BorderWidth: 1, BorderColor: border, CornerRadius: 999, Padding: core.Symmetric(3, 8)}
					},
					Children: []core.Node{
						core.Text{
							Content: label,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.bagFilter.Get() == idx {
									col = aeGoldText
								}
								return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
							},
						},
					},
				}
			}
			headerTab := func(tabID int, testID, label string) core.Node {
				return base.Button{
					TestID:  testID,
					OnPress: func(core.PressEvent) { a.bagTab.Set(tabID) },
					StyleFunc: func() core.Style {
						bg := aeCreamAlt
						if a.bagTab.Get() == tabID {
							bg = aeNavy
						}
						return core.Style{Background: bg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 9)}
					},
					Children: []core.Node{
						core.Text{
							Content: label,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.bagTab.Get() == tabID {
									col = aeGoldText
								}
								return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
							},
						},
					},
				}
			}
			miniActBtn := func(testID, label string, primary, danger bool, onPress func()) core.Node {
				bg := aeCreamAlt
				border := aeGoldBorder
				fg := aeNavy
				if primary {
					bg = aeNavy
					fg = aeGoldText
				} else if danger {
					bg = core.RGB(0xfef2f2)
					border = core.RGB(0xfca5a5)
					fg = core.RGB(0xb91c1c)
				}
				return base.Button{
					TestID:  testID,
					OnPress: func(core.PressEvent) { onPress() },
					Style:   core.Style{Background: bg, BorderWidth: 1, BorderColor: border, CornerRadius: 999, Padding: core.Symmetric(3, 8)},
					Children: []core.Node{
						core.Text{Content: label, Style: core.Style{Color: fg, FontSize: 10, FontWeight: core.FontWeightBold}},
					},
				}
			}

			return core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					// Header bar ("<Hero>的背包/仓库", 背包/仓库/锻造 tabs, Close X)
					core.View{
						TestID:        "bag-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
								Children: []core.Node{
									core.Icon{SVG: lucide.ShoppingBag(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: aeGoldDarkText}},
									core.Text{
										ContentFunc: func() string {
											switch a.bagTab.Get() {
											case 2:
												return a.activeHeroName() + "的仓库"
											case 1:
												return "星辉锻造台"
											default:
												return a.activeHeroName() + "的背包"
											}
										},
										Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											if a.bagTab.Get() == 2 {
												return fmt.Sprintf("%d/48", len(a.profileSig.Get().Bank))
											}
											return fmt.Sprintf("%d/48", len(a.profileSig.Get().Bag))
										},
										Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
								Children: []core.Node{
									headerTab(0, "bag-tab-grid", "背包"),
									headerTab(2, "bag-tab-bank", "仓库"),
									headerTab(1, "bag-tab-forge", "锻造"),
									base.Button{
										TestID: "bag-open-prof-btn",
										OnPress: func(core.PressEvent) {
											a.closeAllModals()
											a.profOpen.Set(true)
										},
										Style: core.Style{
											Background:   aeGold,
											BorderWidth:  1,
											BorderColor:  aeGoldBorder,
											CornerRadius: 999,
											Padding:      core.Symmetric(3, 9),
										},
										Children: []core.Node{
											core.Text{Content: "专业 K", Style: core.Style{Color: aeGoldBtnText, FontSize: 10, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "bag-close",
										OnPress: func(core.PressEvent) {
											a.bagOpen.Set(false)
										},
										Style: core.Style{
											Width:          core.Pt(25),
											Height:         core.Pt(25),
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

					// Sub-Toolbar: Bag Category Filters + Utilities OR Warehouse Gold Vault + Utilities
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 4},
										Children: []core.Node{
											filterPill(0, "全部"),
											filterPill(1, "装备"),
											filterPill(2, "消耗品"),
											filterPill(3, "材料"),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 4},
										Children: []core.Node{
											miniActBtn("bag-sort", "整理", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSortBag})
												}
											}),
											miniActBtn("bag-deposit-mats", "存材料", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositMaterials})
												}
											}),
											miniActBtn("bag-salvage-junk", "清垃圾", false, true, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSalvageJunk})
												}
											}),
										},
									},
								},
							}
						},
					},
					core.Show{
						When: func() bool { return a.bagTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bank-toolbar",
								Style:  core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
										Children: []core.Node{
											core.Text{
												TestID: "bank-gold-text",
												ContentFunc: func() string {
													return fmt.Sprintf("金库 %d G", a.profileSig.Get().BankGold)
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 10.5, FontWeight: core.FontWeightBold},
											},
											miniActBtn("bank-deposit-gold", "存100G", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositGold100})
												}
											}),
											miniActBtn("bank-withdraw-gold", "取100G", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActWithdrawGold100})
												}
											}),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 4},
										Children: []core.Node{
											miniActBtn("bank-deposit-mats", "一键存材料", true, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositMaterials})
												}
											}),
											miniActBtn("bank-sort", "整理", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActSort})
												}
											}),
										},
									},
								},
							}
						},
					},

					// Body: Bag 8x6 Grid (tab 0) | Warehouse 8x6 Grid (tab 2) | Shard Forge (tab 1)
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style:    core.Style{Gap: bagCellGap},
								Children: gridRows,
							}
						},
					},
					core.Show{
						When: func() bool { return a.bagTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID:   "bank-grid",
								Style:    core.Style{Gap: bagCellGap},
								Children: bankRows,
							}
						},
					},
					core.Show{
						When: func() bool { return a.bagTab.Get() == 1 },
						Then: func(*core.Scope) core.Node {
							return core.Scroll{
								TestID: "bag-forge-list",
								Style:  core.Style{MaxHeight: core.Pt(380)},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Gap: 6},
										Children: buildRecipeRows(),
									},
								},
							}
						},
					},

					// Selected Bag Slot Action Strip (Use/Equip, Split Stack, Deposit to Bank, Salvage, Discard)
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bag-selected-bar",
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
									Background:     aeCreamAlt,
									BorderWidth:    1,
									BorderColor:    aeCreamBorder,
									CornerRadius:   9,
									Padding:        core.Symmetric(5, 8),
									Gap:            6,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													bi, ok := bagSlotAt(a.selectedBagSlot.Get())
													if !ok {
														return "点击格子选中物品进行操作"
													}
													if bi.Count > 1 {
														return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, bi.ItemID), bi.Count)
													}
													return zhItemByID(a.bundle, bi.ItemID)
												},
												Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
											core.Text{
												ContentFunc: func() string {
													bi, ok := bagSlotAt(a.selectedBagSlot.Get())
													if !ok {
														return "双击快捷使用/穿戴 · 可拆分堆叠或存入仓库"
													}
													sb, bk := progression.UnpackItemFlags(bi.Flags)
													if bk == progression.BindNone {
														bk = progression.ItemBindKind(a.bundle, bi.ItemID)
													}
													lbl := progression.ItemBindLabel(bk, sb)
													if def, ok := a.bundle.Items.Item(bi.ItemID); ok && def.MaxStack > 1 {
														return fmt.Sprintf("%s · 堆叠 %d/%d", lbl, bi.Count, def.MaxStack)
													}
													return lbl
												},
												Style: core.Style{Color: aeTextSubOnCr, FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
										},
									},
									core.Show{
										When: func() bool {
											_, ok := bagSlotAt(a.selectedBagSlot.Get())
											return ok
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
												Children: []core.Node{
													miniActBtn("bag-act-use", "使用", true, false, func() {
														activateBagSlot(a.selectedBagSlot.Get())
													}),
													core.Show{
														When: func() bool {
															bi, ok := bagSlotAt(a.selectedBagSlot.Get())
															return ok && bi.Count >= 2
														},
														Then: func(*core.Scope) core.Node {
															return miniActBtn("bag-act-split", "拆分", false, false, func() {
																if a.session != nil {
																	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSplitBagSlot, Arg: uint8(a.selectedBagSlot.Get())})
																}
															})
														},
													},
													miniActBtn("bag-act-deposit", "存仓", false, false, func() {
														if a.session != nil {
															_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdDepositBagSlot, Arg: uint8(a.selectedBagSlot.Get())})
														}
													}),
													core.Show{
														When: func() bool {
															bi, ok := bagSlotAt(a.selectedBagSlot.Get())
															if !ok {
																return false
															}
															def, exists := a.bundle.Items.Item(bi.ItemID)
															return exists && def.Equip != ""
														},
														Then: func(*core.Scope) core.Node {
															return miniActBtn("bag-act-salvage", "分解", false, true, func() {
																if a.session != nil {
																	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSalvageBagSlot, Arg: uint8(a.selectedBagSlot.Get())})
																}
															})
														},
													},
												},
											}
										},
									},
								},
							}
						},
					},

					// Selected Warehouse Slot Action Strip (Withdraw, Split Stack)
					core.Show{
						When: func() bool { return a.bagTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bank-selected-bar",
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
									Background:     aeCreamAlt,
									BorderWidth:    1,
									BorderColor:    aeCreamBorder,
									CornerRadius:   9,
									Padding:        core.Symmetric(5, 8),
									Gap:            6,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													bi, ok := bankSlotAt(a.selectedBankSlot.Get())
													if !ok {
														return "仓库空位 · 双击物品可取出至背包"
													}
													if bi.Count > 1 {
														return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, bi.ItemID), bi.Count)
													}
													return zhItemByID(a.bundle, bi.ItemID)
												},
												Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
											core.Text{
												ContentFunc: func() string {
													bi, ok := bankSlotAt(a.selectedBankSlot.Get())
													if !ok {
														return "背包满时新掉落的战利品将自动转存仓库"
													}
													sb, bk := progression.UnpackItemFlags(bi.Flags)
													if bk == progression.BindNone {
														bk = progression.ItemBindKind(a.bundle, bi.ItemID)
													}
													return progression.ItemBindLabel(bk, sb)
												},
												Style: core.Style{Color: aeTextSubOnCr, FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
										},
									},
									core.Show{
										When: func() bool {
											_, ok := bankSlotAt(a.selectedBankSlot.Get())
											return ok
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
												Children: []core.Node{
													miniActBtn("bank-act-withdraw", "取出", true, false, func() {
														if a.session != nil {
															_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdWithdrawBankSlot, Arg: uint8(a.selectedBankSlot.Get())})
														}
													}),
													core.Show{
														When: func() bool {
															bi, ok := bankSlotAt(a.selectedBankSlot.Get())
															return ok && bi.Count >= 2
														},
														Then: func(*core.Scope) core.Node {
															return miniActBtn("bank-act-split", "拆分", false, false, func() {
																if a.session != nil {
																	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSplitBankSlot, Arg: uint8(a.selectedBankSlot.Get())})
																}
															})
														},
													},
												},
											}
										},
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
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9},
								Children: []core.Node{
									core.Text{
										TestID: "bag-shard-count",
										ContentFunc: func() string {
											return fmt.Sprintf("碎片 %d", shardCountInProfile(a.profileSig.Get()))
										},
										Style: core.Style{Color: core.RGB(0x0f766e), FontSize: 11, FontWeight: core.FontWeightBold},
									},
									core.Text{
										TestID: "bag-valor-count",
										ContentFunc: func() string {
											if ec := a.activeEconomy(); ec != nil {
												return fmt.Sprintf("勇气 %d · 荣誉 %d", ec.Valor, ec.Honor)
											}
											return ""
										},
										Style: core.Style{Color: core.RGB(0x1d4ed8), FontSize: 11, FontWeight: core.FontWeightBold},
									},
									core.Text{
										TestID: "bag-crystal-count",
										ContentFunc: func() string {
											if ec := a.activeEconomy(); ec != nil {
												return fmt.Sprintf("结晶 %d", ec.Crystals)
											}
											return fmt.Sprintf("结晶 %d", a.crystals.Get())
										},
										Style: core.Style{Color: core.RGB(0x6d28d9), FontSize: 11, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("%d", a.totalGold())
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
											},
											coinDot(0xeab308),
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
