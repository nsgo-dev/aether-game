package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) activeProfessions() *protocol.ProfessionView {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil
	}
	return prof.Professions
}

func (a *clientApp) sendProfessionCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: arg})
}

func gatherKindBadge(kind world.GatherKind) (label string, bg, bdr, fg core.Color) {
	switch kind {
	case world.GatherOre:
		return "采矿", core.RGB(0xfef3c7), core.RGB(0xd97706), core.RGB(0x92400e)
	case world.GatherHerb:
		return "采药", core.RGB(0xdcfce7), core.RGB(0x16a34a), core.RGB(0x166534)
	case world.GatherFish:
		return "垂钓", core.RGB(0xe0f2fe), core.RGB(0x0284c7), core.RGB(0x075985)
	default:
		return "灵材", core.RGB(0xf3e8ff), core.RGB(0x7c3aed), core.RGB(0x5b21b6)
	}
}

func (a *clientApp) professionsModal() core.Node {
	rawMatIDs := [6]string{"iron-ore", "sunleaf-herb", "frost-fish", "wild-meat", "arcane-gear", "starlight-essence"}
	matChips := make([]core.Node, len(rawMatIDs))
	for i, id := range rawMatIDs {
		itemID := id
		matChips[i] = core.View{
			Style: core.Style{
				FlexGrow:     1,
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 9,
				Padding:      core.Symmetric(4, 7),
				Gap:          5,
			},
			Children: []core.Node{
				core.Image{
					Source: itemIconSource(itemID),
					Style:  core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 4},
				},
				core.Text{
					ContentFunc: func() string {
						return fmt.Sprintf("%s %d", zhItemByID(a.bundle, itemID), a.bagItemCount(itemID))
					},
					Style: core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
				},
			},
		}
	}

	matStockStrip := core.View{
		TestID:   "prof-mat-strip",
		Style:    core.Style{Direction: core.Row, Gap: 6},
		Children: matChips,
	}

	// Mastery Header Bar for the currently selected profession (0..5)
	masteryHeader := core.View{
		TestID: "prof-mastery-bar",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1.2,
			BorderColor:    aeGoldBorder,
			CornerRadius:   11,
			Padding:        core.Symmetric(7, 12),
			Gap:            10,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, Gap: 3},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
						Children: []core.Node{
							core.Text{
								TestID: "prof-active-title",
								ContentFunc: func() string {
									idx := a.profTab.Get()
									if idx < 0 || idx >= int(data.ProfessionCount) {
										idx = 0
									}
									meta := data.ProfessionCatalog[idx]
									lv := uint16(1)
									xp := uint16(0)
									if pv := a.activeProfessions(); pv != nil {
										lv = max(uint16(1), pv.Levels[idx])
										xp = pv.XPs[idx]
									}
									need := progression.ProfessionXPForNext(lv)
									return fmt.Sprintf("%s · %s Lv.%d / 100（熟练度 %d/%d）",
										meta.Name, progression.ProfessionRankTitle(lv), lv, xp, need)
								},
								Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							idx := a.profTab.Get()
							if idx < 0 || idx >= int(data.ProfessionCount) {
								idx = 0
							}
							meta := data.ProfessionCatalog[idx]
							return fmt.Sprintf("专业被动「%s」：%s", meta.PassiveName, meta.PassiveDesc)
						},
						Style: core.Style{Color: core.RGB(0x15803d), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
				Children: []core.Node{
					core.Show{
						When: func() bool { return a.profTab.Get() == int(data.ProfGathering) },
						Then: func(*core.Scope) core.Node {
							return base.Button{
								TestID:  "prof-refresh-nodes-btn",
								OnPress: func(core.PressEvent) { a.sendProfessionCmd(protocol.ProfActResetGather) },
								Style: core.Style{
									Background:   aeCreamCard,
									BorderWidth:  1,
									BorderColor:  aeGoldBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(5, 11),
								},
								Children: []core.Node{
									core.Text{Content: "巡回刷新资源点", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							}
						},
					},
					base.Button{
						TestID: "prof-train-btn",
						OnPress: func(core.PressEvent) {
							idx := a.profTab.Get()
							if idx >= 0 && idx < int(data.ProfessionCount) {
								a.sendProfessionCmd(protocol.ProfActTrainBase + uint8(idx))
							}
						},
						Style: core.Style{
							Background:   aeGold,
							BorderWidth:  1.1,
							BorderColor:  aeGoldBorder,
							CornerRadius: 999,
							Padding:      core.Symmetric(5, 12),
						},
						Children: []core.Node{
							core.Text{Content: "导师进修 +100熟练 (40金)", Style: core.Style{Color: aeGoldBtnText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}

	// Tab 0: 12 Overworld Resource Gathering Nodes
	gatherRows := make([]core.Node, len(world.GatherNodes))
	for i, gn := range world.GatherNodes {
		idx := i
		node := gn
		kLbl, kBg, kBdr, kFg := gatherKindBadge(node.Kind)
		gatherRows[i] = core.View{
			TestID: fmt.Sprintf("gather-node-%d", idx),
			StyleFunc: func() core.Style {
				harvested := false
				if pv := a.activeProfessions(); pv != nil {
					harvested = pv.GatheredMask&(1<<uint(idx)) != 0
				}
				bg := aeCreamCard
				bdr := aeCreamBorder
				if harvested {
					bg = aeCreamBg
				}
				return core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    bdr,
					CornerRadius:   11,
					Padding:        core.Symmetric(7, 11),
					Gap:            10,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9, FlexGrow: 1},
					Children: []core.Node{
						core.Image{
							Source: itemIconSource(node.ItemID),
							Style:  core.Style{Width: core.Pt(34), Height: core.Pt(34), CornerRadius: 7, BorderWidth: 1.3, BorderColor: kBdr},
						},
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.Text{Content: node.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
										core.View{
											Style: core.Style{Background: kBg, BorderWidth: 1, BorderColor: kBdr, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
											Children: []core.Node{
												core.Text{Content: kLbl, Style: core.Style{Color: kFg, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{
											Content: fmt.Sprintf("%s · 需采集 Lv.%d", node.ZoneName, node.ReqSkill),
											Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10},
										},
									},
								},
								core.Text{
									Content: fmt.Sprintf("产出：%s ×%d~%d · 暴击双倍附赠 %s · +%d 采集熟练度",
										zhItemByID(a.bundle, node.ItemID), node.MinQty, node.MaxQty,
										zhItemByID(a.bundle, node.BonusItem), node.SkillXP),
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 10},
								},
							},
						},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("gather-btn-%d", idx),
					OnPress: func(core.PressEvent) { a.sendProfessionCmd(protocol.ProfActGatherBase + uint8(idx)) },
					StyleFunc: func() core.Style {
						harvested := false
						if pv := a.activeProfessions(); pv != nil {
							harvested = pv.GatheredMask&(1<<uint(idx)) != 0
						}
						bg := aeNavy
						if harvested {
							bg = aeCreamPillBg
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 14)}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if pv := a.activeProfessions(); pv != nil && pv.GatheredMask&(1<<uint(idx)) != 0 {
									return "再生中"
								}
								return "立即采集"
							},
							StyleFunc: func() core.Style {
								col := aeNavyIvory
								if pv := a.activeProfessions(); pv != nil && pv.GatheredMask&(1<<uint(idx)) != 0 {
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

	gatheringTabBody := core.Scroll{
		TestID: "prof-gather-scroll",
		Style:  core.Style{Height: core.Pt(292)},
		Children: []core.Node{
			core.View{Style: core.Style{Gap: 6}, Children: gatherRows},
		},
	}

	// Tabs 1..5: 20 Multi-Profession Recipes (4 per discipline)
	canCraftRecipe := func(rec data.ProfessionRecipeDef, times int) bool {
		if a.totalGold() < rec.GoldCost*times {
			return false
		}
		lv := uint16(1)
		if pv := a.activeProfessions(); pv != nil {
			lv = max(uint16(1), pv.Levels[rec.Profession%data.ProfessionCount])
		}
		if lv < rec.ReqLevel {
			return false
		}
		for _, ing := range rec.Inputs {
			if a.bagItemCount(ing.ItemID) < ing.Count*times {
				return false
			}
		}
		return true
	}

	recipeCards := make([]core.Node, len(data.ProfessionRecipes))
	for i, r := range data.ProfessionRecipes {
		idx := i
		rec := r
		_, rarBdr, _ := zhItemRarity(a.bundle, rec.OutputItem)

		recipeCards[i] = core.Show{
			When: func() bool { return a.profTab.Get() == int(rec.Profession) },
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("prof-recipe-%d", idx),
					Style: core.Style{
						Direction:      core.Row,
						JustifyContent: core.JustifySpaceBetween,
						AlignItems:     core.AlignCenter,
						Background:     aeCreamCard,
						BorderWidth:    1.1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(8, 12),
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, FlexGrow: 1},
							Children: []core.Node{
								core.View{
									Style: core.Style{
										Width:        core.Pt(40),
										Height:       core.Pt(40),
										CornerRadius: 8,
										BorderWidth:  1.6,
										BorderColor:  rarBdr,
										Background:   aeNavyDark,
										Overflow:     core.Hidden,
									},
									Children: []core.Node{
										core.Image{
											Source: itemIconSource(rec.OutputItem),
											Style:  core.Style{Width: core.Pt(38), Height: core.Pt(38)},
										},
									},
								},
								core.View{
									Style: core.Style{FlexGrow: 1, Gap: 2},
									Children: []core.Node{
										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
											Children: []core.Node{
												core.Text{Content: rec.Name, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
												core.View{
													Style: core.Style{Background: aeCreamSelBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
													Children: []core.Node{
														core.Text{Content: fmt.Sprintf("需 Lv.%d · +%d熟练", rec.ReqLevel, rec.SkillXP), Style: core.Style{Color: aeGoldDarkText, FontSize: 9.5, FontWeight: core.FontWeightBold}},
													},
												},
											},
										},
										core.Text{
											Content: rec.Desc,
											Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
										},
										core.Text{
											ContentFunc: func() string {
												var parts []string
												for _, ing := range rec.Inputs {
													have := a.bagItemCount(ing.ItemID)
													parts = append(parts, fmt.Sprintf("%s %d/%d", zhItemByID(a.bundle, ing.ItemID), have, ing.Count))
												}
												return fmt.Sprintf("材料：%s · 费用 %d 金", strings.Join(parts, " + "), rec.GoldCost)
											},
											StyleFunc: func() core.Style {
												col := core.RGB(0x15803d)
												if !canCraftRecipe(rec, 1) {
													col = core.RGB(0xb45309)
												}
												return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightSemibold}
											},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID:  fmt.Sprintf("prof-craft-%d", idx),
									OnPress: func(core.PressEvent) { a.sendProfessionCmd(protocol.ProfActCraftBase + uint8(idx)) },
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										if canCraftRecipe(rec, 1) {
											bg = aeNavy
										}
										return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 13)}
									},
									Children: []core.Node{
										core.Text{
											Content: "制造 ×1",
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if canCraftRecipe(rec, 1) {
													col = aeNavyIvory
												}
												return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
								base.Button{
									TestID:  fmt.Sprintf("prof-craft3-%d", idx),
									OnPress: func(core.PressEvent) { a.sendProfessionCmd(protocol.ProfActCraft3Base + uint8(idx)) },
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										bdr := aeCreamBorder
										if canCraftRecipe(rec, 3) {
											bg = aeGold
											bdr = aeGoldBorder
										}
										return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(6, 11)}
									},
									Children: []core.Node{
										core.Text{
											Content: "×3",
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if canCraftRecipe(rec, 3) {
													col = aeGoldBtnText
												}
												return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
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

	craftingTabBody := core.View{
		TestID:   "prof-craft-list",
		Style:    core.Style{Gap: 7},
		Children: recipeCards,
	}

	body := core.View{
		Style: core.Style{Gap: 8},
		Children: []core.Node{
			masteryHeader,
			matStockStrip,
			core.Show{
				When: func() bool { return a.profTab.Get() == int(data.ProfGathering) },
				Then: func(*core.Scope) core.Node { return gatheringTabBody },
				Else: func(*core.Scope) core.Node { return craftingTabBody },
			},
		},
	}

	tabShortNames := [data.ProfessionCount]string{"采集", "炼金", "锻造", "工程", "烹饪", "附魔"}
	tabs := make([]creamTabSpec, data.ProfessionCount)
	for i := range int(data.ProfessionCount) {
		idx := i
		tabs[i] = creamTabSpec{
			testID: fmt.Sprintf("prof-tab-%d", idx),
			label:  tabShortNames[idx],
			active: func() bool { return a.profTab.Get() == idx },
			onTap:  func() { a.profTab.Set(idx) },
		}
	}

	return a.creamPanelWindow(
		"prof", "prof-modal", "prof-titlebar", "prof-close",
		"专业工坊",
		func() string {
			pv := a.activeProfessions()
			gCnt, cCnt := uint32(0), uint32(0)
			if pv != nil {
				gCnt, cCnt = pv.TotalGathered, pv.TotalCrafted
			}
			return fmt.Sprintf("累计采集 %d 次 · 累计制造 %d 件 · 享大成功双倍产出与属性被动", gCnt, cCnt)
		},
		tabs,
		860, 565, core.Point{},
		func() { a.profOpen.Set(false) },
		body,
	)
}
