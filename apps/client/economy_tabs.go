package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// currencyTabView renders Tab 1 of the Economy Center: Multi-Currency Ledger
// (Gold, BankGold, Crystals, Valor, Honor, Aether Shards) and Currency Exchange.
func (a *clientApp) currencyTabView() core.Node {
	currencyCard := func(testID, title, sub string, accent core.Color, valueFn func() string, extra core.Node) core.Node {
		children := []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{Content: title, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
					core.Text{
						TestID:      testID,
						ContentFunc: valueFn,
						Style:       core.Style{Color: accent, FontSize: 15, FontWeight: core.FontWeightBold},
					},
				},
			},
			core.Text{Content: sub, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10}},
		}
		if extra != nil {
			children = append(children, extra)
		}
		return core.View{
			Style: core.Style{
				FlexGrow:     1,
				Background:   aeCreamCard,
				BorderWidth:  1.2,
				BorderColor:  aeCreamBorder,
				CornerRadius: 11,
				Padding:      core.Symmetric(8, 11),
				Gap:          3,
			},
			Children: children,
		}
	}

	vaultQuickBtns := core.View{
		Style: core.Style{Direction: core.Row, Gap: 6, Padding: core.Edges{Top: 2}},
		Children: []core.Node{
			base.Button{
				TestID: "econ-deposit-100",
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositGold100})
					}
				},
				Style: core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
				Children: []core.Node{
					core.Text{Content: "存 100 金", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}},
				},
			},
			base.Button{
				TestID: "econ-withdraw-100",
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActWithdrawGold100})
					}
				},
				Style: core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
				Children: []core.Node{
					core.Text{Content: "取 100 金", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}},
				},
			},
		},
	}

	exRows := make([]core.Node, len(progression.CurrencyExchangeCatalog))
	for i, ex := range progression.CurrencyExchangeCatalog {
		idx := i
		offer := ex
		exRows[i] = core.View{
			TestID: fmt.Sprintf("econ-ex-%d", idx),
			Style: core.Style{
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   10,
				Padding:        core.Symmetric(6, 12),
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 1},
					Children: []core.Node{
						core.Text{Content: offer.Title, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
						core.Text{Content: offer.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10}},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("econ-ex-btn-%d", idx),
					OnPress: func(core.PressEvent) { a.sendEconomyCmd(protocol.EconActExchangeBase + uint8(idx)) },
					Style: core.Style{
						Background:   aeNavy,
						CornerRadius: 999,
						Padding:      core.Symmetric(5, 13),
					},
					Children: []core.Node{
						core.Text{Content: "立即兑换", Style: core.Style{Color: aeNavyIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	return core.View{
		TestID: "econ-currency-view",
		Style:  core.Style{Gap: 8},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					currencyCard("cur-gold-val", "随身金币", "交易 / 拍卖行 / 商店通用", aeGoldDarkText, func() string {
						return fmt.Sprintf("%d 金", a.totalGold())
					}, vaultQuickBtns),
					currencyCard("cur-bankgold-val", "仓库金库", "跨城安全金库存储", core.RGB(0x92400e), func() string {
						if prof := a.profileSig.Get(); prof != nil {
							return fmt.Sprintf("%d 金", prof.BankGold)
						}
						return "0 金"
					}, nil),
					currencyCard("cur-crystals-val", "星辉结晶", "祈愿 / 外观 / 货币兑换", core.RGB(0x7c3aed), func() string {
						if ec := a.activeEconomy(); ec != nil {
							return fmt.Sprintf("%d 枚", ec.Crystals)
						}
						return fmt.Sprintf("%d 枚", a.crystals.Get())
					}, nil),
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					currencyCard("cur-valor-val", "勇气点数", "五人地下城 / M+ / 团本通关获取", core.RGB(0x1d4ed8), func() string {
						if ec := a.activeEconomy(); ec != nil {
							return fmt.Sprintf("%d 点", ec.Valor)
						}
						return "0 点"
					}, nil),
					currencyCard("cur-honor-val", "荣誉徽章", "世界精英 / 团本首领击败获取", core.RGB(0xb91c1c), func() string {
						if ec := a.activeEconomy(); ec != nil {
							return fmt.Sprintf("%d 枚", ec.Honor)
						}
						return "0 枚"
					}, nil),
					currencyCard("cur-shards-val", "以太碎片", "装备强化 / 锻造升级核心材料", core.RGB(0x0f766e), func() string {
						return fmt.Sprintf("%d 个", a.bagItemCount("aether-shard"))
					}, nil),
				},
			},
			core.Text{Content: "货币兑换所（即时到账）", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
			core.View{
				Style:    core.Style{Gap: 5},
				Children: exRows,
			},
		},
	}
}

// tradeTabView renders Tab 2 of the Economy Center: Direct Two-Sided Player &
// Cross-Realm Trader Trading with Bag item placement, Gold stepper, and Lock/Confirm.
func (a *clientApp) tradeTabView() core.Node {
	partnerBtns := make([]core.Node, 0, len(sim.CrossRealmTraders)+1)
	for i, tr := range sim.CrossRealmTraders {
		idx := i
		trader := tr
		partnerBtns = append(partnerBtns, base.Button{
			TestID:  fmt.Sprintf("trade-partner-%d", idx),
			OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActOpenPartnerBase + uint8(idx)) },
			StyleFunc: func() core.Style {
				sel := false
				if trv := a.activeTrade(); trv != nil && trv.PartnerName == trader.Name {
					sel = true
				}
				bg := aeCreamCard
				bdr := aeCreamBorder
				if sel {
					bg = aeNavy
					bdr = aeNavy
				}
				return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(5, 11)}
			},
			Children: []core.Node{
				core.Text{
					Content: fmt.Sprintf("%s·%s", trader.Name, trader.Realm),
					StyleFunc: func() core.Style {
						col := aeNavy
						if trv := a.activeTrade(); trv != nil && trv.PartnerName == trader.Name {
							col = aeNavyIvory
						}
						return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		})
	}
	partnerBtns = append(partnerBtns, base.Button{
		TestID:  "trade-partner-peer",
		OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActOpenPartnerBase + 4) },
		Style:   core.Style{Background: aeCreamSelBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
		Children: []core.Node{
			core.Text{Content: "同房间玩家", Style: core.Style{Color: aeGoldDarkText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
		},
	})

	myOfferRow := func(slot int) core.Node {
		return core.Show{
			When: func() bool {
				tr := a.activeTrade()
				return tr != nil && slot < len(tr.MyItems)
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("trade-my-item-%d", slot),
					Style: core.Style{
						Direction:      core.Row,
						JustifyContent: core.JustifySpaceBetween,
						AlignItems:     core.AlignCenter,
						Background:     aeCreamBg,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   9,
						Padding:        core.Symmetric(4, 9),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
							Children: []core.Node{
								core.Image{
									SourceFunc: func() core.ImageSource {
										if tr := a.activeTrade(); tr != nil && slot < len(tr.MyItems) {
											return itemIconSource(tr.MyItems[slot].ItemID)
										}
										return core.ImageSource{}
									},
									Style: core.Style{Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 5},
								},
								core.Text{
									ContentFunc: func() string {
										if tr := a.activeTrade(); tr != nil && slot < len(tr.MyItems) {
											it := tr.MyItems[slot]
											return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, it.ItemID), it.Count)
										}
										return ""
									},
									Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
								},
							},
						},
						base.Button{
							TestID:  fmt.Sprintf("trade-remove-item-%d", slot),
							OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActRemoveOfferBase + uint8(slot)) },
							Style:   core.Style{Background: aeCreamCard, BorderWidth: 1, BorderColor: core.RGB(0xfca5a5), CornerRadius: 999, Padding: core.Symmetric(2, 8)},
							Children: []core.Node{
								core.Text{Content: "移出", Style: core.Style{Color: core.RGB(0xb91c1c), FontSize: 9.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				}
			},
		}
	}

	partnerOfferRow := func(slot int) core.Node {
		return core.Show{
			When: func() bool {
				tr := a.activeTrade()
				return tr != nil && slot < len(tr.PartnerItems)
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("trade-partner-item-%d", slot),
					Style: core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   aeCreamBg,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 9,
						Padding:      core.Symmetric(4, 9),
						Gap:          7,
					},
					Children: []core.Node{
						core.Image{
							SourceFunc: func() core.ImageSource {
								if tr := a.activeTrade(); tr != nil && slot < len(tr.PartnerItems) {
									return itemIconSource(tr.PartnerItems[slot].ItemID)
								}
								return core.ImageSource{}
							},
							Style: core.Style{Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 5},
						},
						core.Text{
							ContentFunc: func() string {
								if tr := a.activeTrade(); tr != nil && slot < len(tr.PartnerItems) {
									it := tr.PartnerItems[slot]
									return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, it.ItemID), it.Count)
								}
								return ""
							},
							Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
						},
					},
				}
			},
		}
	}

	myItemNodes := make([]core.Node, protocol.MaxTradeItems)
	partnerItemNodes := make([]core.Node, protocol.MaxTradeItems)
	for i := range protocol.MaxTradeItems {
		myItemNodes[i] = myOfferRow(i)
		partnerItemNodes[i] = partnerOfferRow(i)
	}

	bagPickBtns := make([]core.Node, 6)
	for i := range 6 {
		idx := i
		bagPickBtns[i] = core.Show{
			When: func() bool { return idx < len(a.unboundBagItems()) },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID: fmt.Sprintf("trade-pick-bag-%d", idx),
					OnPress: func(core.PressEvent) {
						items := a.unboundBagItems()
						if idx < len(items) {
							a.sendTradeCmd(protocol.TradeActAddBagSlotBase + items[idx].Slot)
						}
					},
					Style: core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 9,
						Padding:      core.Symmetric(4, 8),
						Gap:          5,
					},
					Children: []core.Node{
						core.Image{
							SourceFunc: func() core.ImageSource {
								items := a.unboundBagItems()
								if idx < len(items) {
									return itemIconSource(items[idx].ItemID)
								}
								return core.ImageSource{}
							},
							Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 4},
						},
						core.Text{
							ContentFunc: func() string {
								items := a.unboundBagItems()
								if idx < len(items) {
									return fmt.Sprintf("%s×%d", zhItemByID(a.bundle, items[idx].ItemID), items[idx].Count)
								}
								return ""
							},
							Style: core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightSemibold},
						},
					},
				}
			},
		}
	}

	return core.View{
		TestID: "econ-trade-view",
		Style:  core.Style{Gap: 8},
		Children: []core.Node{
			// Partner selector bar
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     aeCreamAlt,
					BorderWidth:    1,
					BorderColor:    aeCreamBorder,
					CornerRadius:   11,
					Padding:        core.Symmetric(7, 11),
					Gap:            8,
				},
				Children: []core.Node{
					core.Text{Content: "选择交易对象", Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
					core.View{
						Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: partnerBtns,
					},
				},
			},
			// Active two-sided trade table vs empty prompt
			core.Show{
				When: func() bool { return a.activeTrade() != nil },
				Then: func(*core.Scope) core.Node {
					return core.View{
						TestID: "trade-active-table",
						Style:  core.Style{Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 10},
								Children: []core.Node{
									// Left: My Offer
									core.View{
										StyleFunc: func() core.Style {
											bdr := aeCreamBorder
											bg := aeCreamCard
											if tr := a.activeTrade(); tr != nil && tr.MyLocked {
												bdr = core.RGB(0x16a34a)
												bg = core.RGB(0xf0fdf4)
											}
											return core.Style{
												FlexGrow:     1,
												Height:       core.Pt(208),
												Background:   bg,
												BorderWidth:  1.4,
												BorderColor:  bdr,
												CornerRadius: 12,
												Padding:      core.All(10),
												Gap:          6,
											}
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string { return fmt.Sprintf("我方筹码 · %s", a.activeHeroName()) },
														Style:       core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
													},
													core.Text{
														ContentFunc: func() string {
															if tr := a.activeTrade(); tr != nil && tr.MyLocked {
																return "已锁定 ✓"
															}
															return "编辑中"
														},
														StyleFunc: func() core.Style {
															col := aeTextMutedOnCr
															if tr := a.activeTrade(); tr != nil && tr.MyLocked {
																col = core.RGB(0x15803d)
															}
															return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
														},
													},
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														TestID: "trade-my-gold",
														ContentFunc: func() string {
															if tr := a.activeTrade(); tr != nil {
																return fmt.Sprintf("交易金币：%d 金", tr.MyGold)
															}
															return "交易金币：0 金"
														},
														Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
													},
													core.View{
														Style: core.Style{Direction: core.Row, Gap: 5},
														Children: []core.Node{
															base.Button{
																TestID:  "trade-gold-50",
																OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActAddGold50) },
																Style:   core.Style{Background: aeCreamSelBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
																Children: []core.Node{
																	core.Text{Content: "+50金", Style: core.Style{Color: aeGoldDarkText, FontSize: 10, FontWeight: core.FontWeightBold}},
																},
															},
															base.Button{
																TestID:  "trade-gold-200",
																OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActAddGold200) },
																Style:   core.Style{Background: aeCreamSelBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
																Children: []core.Node{
																	core.Text{Content: "+200金", Style: core.Style{Color: aeGoldDarkText, FontSize: 10, FontWeight: core.FontWeightBold}},
																},
															},
															base.Button{
																TestID:  "trade-gold-clear",
																OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActClearGold) },
																Style:   core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
																Children: []core.Node{
																	core.Text{Content: "清零", Style: core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightBold}},
																},
															},
														},
													},
												},
											},
											core.View{
												Style:    core.Style{Gap: 4},
												Children: myItemNodes,
											},
										},
									},
									// Right: Partner Offer
									core.View{
										StyleFunc: func() core.Style {
											bdr := aeCreamBorder
											bg := aeCreamCard
											if tr := a.activeTrade(); tr != nil && tr.PartnerLocked {
												bdr = core.RGB(0x16a34a)
												bg = core.RGB(0xf0fdf4)
											}
											return core.Style{
												FlexGrow:     1,
												Height:       core.Pt(208),
												Background:   bg,
												BorderWidth:  1.4,
												BorderColor:  bdr,
												CornerRadius: 12,
												Padding:      core.All(10),
												Gap:          6,
											}
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															if tr := a.activeTrade(); tr != nil {
																return fmt.Sprintf("对方筹码 · %s-%s", tr.PartnerName, tr.PartnerRealm)
															}
															return "对方筹码"
														},
														Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
													},
													core.Text{
														ContentFunc: func() string {
															if tr := a.activeTrade(); tr != nil && tr.PartnerLocked {
																return "对方已锁定 ✓"
															}
															return "等待锁定"
														},
														StyleFunc: func() core.Style {
															col := aeTextMutedOnCr
															if tr := a.activeTrade(); tr != nil && tr.PartnerLocked {
																col = core.RGB(0x15803d)
															}
															return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
														},
													},
												},
											},
											core.Text{
												TestID: "trade-partner-gold",
												ContentFunc: func() string {
													if tr := a.activeTrade(); tr != nil {
														return fmt.Sprintf("对方出价金币：%d 金", tr.PartnerGold)
													}
													return "对方出价金币：0 金"
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
											},
											core.View{
												Style:    core.Style{Gap: 4},
												Children: partnerItemNodes,
											},
										},
									},
								},
							},
							// Unbound bag item quick-picker strip
							core.View{
								Style: core.Style{
									Background:   aeCreamAlt,
									BorderWidth:  1,
									BorderColor:  aeCreamBorder,
									CornerRadius: 10,
									Padding:      core.Symmetric(6, 10),
									Gap:          5,
								},
								Children: []core.Node{
									core.Text{Content: "点击行囊未绑定物品放入交易栏（最多 4 件）：", Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									core.View{
										Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6},
										Children: bagPickBtns,
									},
								},
							},
							// Lock / Confirm / Cancel action bar
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{
										Content: "安全机制：任何筹码变动将自动解除双方锁定，双方锁齐后方可确认原子交换",
										Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 8},
										Children: []core.Node{
											base.Button{
												TestID:  "trade-cancel-btn",
												OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActCancel) },
												Style:   core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(6, 13)},
												Children: []core.Node{
													core.Text{Content: "取消交易", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
												},
											},
											base.Button{
												TestID:  "trade-lock-btn",
												OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActLock) },
												Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(6, 14)},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															if tr := a.activeTrade(); tr != nil && tr.MyLocked {
																return "解除锁定"
															}
															return "锁定筹码"
														},
														Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold},
													},
												},
											},
											base.Button{
												TestID:  "trade-confirm-btn",
												OnPress: func(core.PressEvent) { a.sendTradeCmd(protocol.TradeActConfirm) },
												StyleFunc: func() core.Style {
													ready := false
													if tr := a.activeTrade(); tr != nil && tr.MyLocked && tr.PartnerLocked {
														ready = true
													}
													bg := aeCreamPillBg
													bdr := aeCreamBorder
													if ready {
														bg = aeGold
														bdr = aeGoldBorder
													}
													return core.Style{Background: bg, BorderWidth: 1.1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(6, 16)}
												},
												Children: []core.Node{
													core.Text{
														Content: "确认交易",
														StyleFunc: func() core.Style {
															col := aeTextSubOnCr
															if tr := a.activeTrade(); tr != nil && tr.MyLocked && tr.PartnerLocked {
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
							},
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{
							Background:     aeCreamCard,
							BorderWidth:    1,
							BorderColor:    aeCreamBorder,
							CornerRadius:   12,
							Padding:        core.All(28),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							Gap:            8,
						},
						Children: []core.Node{
							core.Text{Content: "尚未开启交易会话", Style: core.Style{Color: aeNavy, FontSize: 15, FontWeight: core.FontWeightBold}},
							core.Text{Content: "点击上方跨服行商或同房间玩家发起面对面交易，支持放入未绑定道具与金币，双重锁定防欺诈。", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
							core.Text{Content: "也可在聊天框输入 /trade 玩家名 直接发起交易", Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightSemibold}},
						},
					}
				},
			},
		},
	}
}

// mailByID finds the inbox letter with stable ID id and its current list index. There is no fallback to another letter.
func mailByID(ms []protocol.MailView, id int) (int, protocol.MailView, bool) {
	if id <= 0 {
		return -1, protocol.MailView{}, false
	}
	for i, m := range ms {
		if int(m.ID) == id {
			return i, m, true
		}
	}
	return -1, protocol.MailView{}, false
}

// mailNeedsCODPayment reports whether taking m's attachment means paying its Cash-on-Delivery price first.
func mailNeedsCODPayment(m protocol.MailView) bool {
	return m.CODGold > 0 && !m.Claimed
}

func mailHasUnclaimedAttachment(m protocol.MailView) bool {
	return !m.Claimed && (m.Gold > 0 || m.Crystals > 0 || (m.ItemID != "" && m.ItemCount > 0))
}

// mailComposeError is the inline compose error for recipient to, or "" when the letter can be sent.
func mailComposeError(to string) string {
	if strings.TrimSpace(to) == "" {
		return "请填写收件人角色名"
	}
	return ""
}

// mailDeletable mirrors the server rule in progression.Profile.DeleteMail: a letter with unclaimed attachments cannot be deleted, except an unpaid COD letter, whose deletion refuses the delivery.
func mailDeletable(m protocol.MailView) bool {
	return mailNeedsCODPayment(m) || !mailHasUnclaimedAttachment(m)
}

// mailDeleteLabel is the delete button label for letter m (ok when one is selected); armed means the first press of the two-step confirm happened.
func mailDeleteLabel(m protocol.MailView, armed bool) string {
	if !mailDeletable(m) {
		return "请先领取附件"
	}
	if !armed {
		if mailNeedsCODPayment(m) {
			return "拒收 / 退回信件"
		}
		return "删除信件"
	}
	if mailNeedsCODPayment(m) {
		return "再次点击确认拒收（物品退回寄件人）"
	}
	return "再次点击确认删除"
}

// mailCommand is the /mail chat command sending gold and the whole stacks in bag slots (0-based, at most protocol.MaxMailAttachments) to recipient to.
func mailCommand(to string, gold int, slots []int) string {
	if len(slots) == 0 {
		return fmt.Sprintf("/mail %s %d", to, gold)
	}
	parts := make([]string, 0, len(slots))
	for _, s := range slots[:min(len(slots), protocol.MaxMailAttachments)] {
		parts = append(parts, fmt.Sprint(s))
	}
	return fmt.Sprintf("/mail %s %d %s", to, gold, strings.Join(parts, ","))
}

// sendComposedMail sends the compose bar's letter (gold plus the chosen bag stacks) to the typed recipient; an empty recipient sends nothing.
func (a *clientApp) sendComposedMail() {
	to := strings.TrimSpace(a.mailToDraft.Get())
	if mailComposeError(to) != "" || a.session == nil {
		return
	}
	_ = a.session.SendChat(mailCommand(to, a.mailGoldDraft.Get(), a.validMailAttachSlots()))
	a.mailAttachSlots.Set(nil)
}

// mailAttachable lists the bag stacks that can be mailed: every non-empty slot that is not soulbound, in slot order.
func (a *clientApp) mailAttachable() []protocol.BagItemView {
	var out []protocol.BagItemView
	for _, bi := range a.bagBySlot {
		if bi.ItemID != "" && bi.Count > 0 && bi.Flags&1 == 0 {
			out = append(out, bi)
		}
	}
	return out
}

// validMailAttachSlots is the chosen attachment slots that still hold a mailable stack.
func (a *clientApp) validMailAttachSlots() []int {
	var out []int
	for _, s := range a.mailAttachSlots.Get() {
		if s >= 0 && s < len(a.bagBySlot) {
			if bi := a.bagBySlot[s]; bi.ItemID != "" && bi.Count > 0 && bi.Flags&1 == 0 {
				out = append(out, s)
			}
		}
	}
	return out
}

// toggleMailAttachment adds bag slot s to the letter's attachments or removes it; at most protocol.MaxMailAttachments stacks can be chosen.
func (a *clientApp) toggleMailAttachment(s int) {
	cur := a.validMailAttachSlots()
	if i := slices.Index(cur, s); i >= 0 {
		a.mailAttachSlots.Set(slices.Delete(cur, i, i+1))
		return
	}
	if len(cur) >= protocol.MaxMailAttachments {
		return
	}
	a.mailAttachSlots.Set(append(cur, s))
}

// mailDetailFor returns the ExtTagMailDetail entry of letter id from the latest profile update (the zero detail when the server sent none).
func (a *clientApp) mailDetailFor(id uint16) protocol.MailDetail {
	prof := a.profileSig.Get()
	if prof == nil {
		return protocol.MailDetail{}
	}
	raw, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagMailDetail)
	if !ok {
		return protocol.MailDetail{}
	}
	details, err := protocol.DecodeMailDetails(raw)
	if err != nil {
		return protocol.MailDetail{}
	}
	for _, d := range details {
		if d.ID == id {
			return d
		}
	}
	return protocol.MailDetail{}
}

// mailExpiryLine words when letter d expires on the server clock now and what happens then: player mail goes back to its sender, system and returned mail is deleted.
func mailExpiryLine(d protocol.MailDetail, now time.Time) string {
	if d.ExpiresAt == 0 {
		return ""
	}
	deadline := time.Unix(int64(d.ExpiresAt), 0)
	if !deadline.After(now) {
		return "已过期"
	}
	left := formatTimeLeft(deadline, now)
	if d.Flags&protocol.MailFlagPlayer != 0 {
		return "未领取将在 " + left + " 后退回寄件人"
	}
	return "将在 " + left + " 后过期删除"
}

// mailAttachmentIcons renders up to protocol.MaxMailAttachments item icons for the stacks items returns.
func mailAttachmentIcons(items func() []protocol.MailItemView) []core.Node {
	out := make([]core.Node, protocol.MaxMailAttachments)
	for i := range out {
		out[i] = core.Show{
			When: func() bool { return i < len(items()) },
			Then: func(*core.Scope) core.Node {
				return core.Image{
					SourceFunc: func() core.ImageSource {
						if its := items(); i < len(its) {
							return itemIconSource(its[i].ItemID)
						}
						return core.ImageSource{}
					},
					Style: core.Style{Width: core.Pt(28), Height: core.Pt(28), CornerRadius: 6, BorderWidth: 1, BorderColor: aeGoldBorder},
				}
			},
		}
	}
	return out
}

// mailAttachPicker lets the sender choose up to protocol.MaxMailAttachments whole bag stacks for the letter: every mailable (not soulbound) stack is a toggle chip.
func (a *clientApp) mailAttachPicker(idPrefix string) core.Node {
	chip := func(slot int) core.Node {
		mailable := func() bool {
			bi := a.bagBySlot[slot]
			_ = a.profileSig.Get()
			return bi.ItemID != "" && bi.Count > 0 && bi.Flags&1 == 0
		}
		chosen := func() bool { return slices.Contains(a.validMailAttachSlots(), slot) }
		return core.Show{
			When: mailable,
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID:  fmt.Sprintf("%smail-attach-%d", idPrefix, slot),
					OnPress: func(core.PressEvent) { a.toggleMailAttachment(slot) },
					StyleFunc: func() core.Style {
						bg, bdr := aeCreamCard, aeCreamBorder
						if chosen() {
							bg, bdr = aeCreamSelBg, aeGoldBorder
						}
						return core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3, Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 8, Padding: core.Symmetric(2, 5)}
					},
					Children: []core.Node{
						core.Image{
							SourceFunc: func() core.ImageSource { _ = a.profileSig.Get(); return itemIconSource(a.bagBySlot[slot].ItemID) },
							Style:      core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 4},
						},
						core.Text{
							ContentFunc: func() string { _ = a.profileSig.Get(); return fmt.Sprintf("×%d", a.bagBySlot[slot].Count) },
							Style:       core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold},
						},
					},
				}
			},
		}
	}
	chips := make([]core.Node, len(a.bagBySlot))
	for i := range chips {
		chips[i] = chip(i)
	}
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignStart, Gap: 8, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 11, Padding: core.Symmetric(6, 10)},
		Children: []core.Node{
			core.Text{
				TestID: idPrefix + "mail-attach-count",
				ContentFunc: func() string {
					return fmt.Sprintf("附件 %d/%d", len(a.validMailAttachSlots()), protocol.MaxMailAttachments)
				},
				Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 4}},
			},
			core.Scroll{
				Style: core.Style{FlexGrow: 1, MaxHeight: core.Pt(64)},
				Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: chips},
				},
			},
		},
	}
}

// sendEconomyRefCmd sends an economy action that addresses its target by the stable server reference ref (Command.Ref) as well as the list index in arg.
func (a *clientApp) sendEconomyRefCmd(arg uint8, ref uint16) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEconomyAction, Arg: arg, Ref: ref})
}

// mailTabView renders the authoritative Mailbox (Inbox + COD + Claim All + Compose/Send),
// reused in both Economy Center Tab 3 (idPrefix="econ-") and Social Modal Tab 2 (idPrefix="").
func (a *clientApp) mailTabView(idPrefix string) core.Node {
	mailRow := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.activeMails()) },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID: fmt.Sprintf("%smail-row-%d", idPrefix, idx),
					OnPress: func(core.PressEvent) {
						if ms := a.activeMails(); idx < len(ms) {
							a.selectedMail.Set(int(ms[idx].ID))
						}
					},
					StyleFunc: func() core.Style {
						ms := a.activeMails()
						sel := idx < len(ms) && int(ms[idx].ID) == a.selectedMail.Get()
						bg := aeCreamCard
						border := aeCreamBorder
						bw := core.Points(1)
						if sel {
							bg = aeCreamSelBg
							border = aeGoldBorder
							bw = 1.6
						}
						return core.Style{
							Background:   bg,
							BorderWidth:  bw,
							BorderColor:  border,
							CornerRadius: 11,
							Padding:      core.Symmetric(7, 10),
							Gap:          2,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										ms := a.activeMails()
										if idx >= len(ms) {
											return ""
										}
										return ms[idx].Sender
									},
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
								},
								core.Text{
									ContentFunc: func() string {
										ms := a.activeMails()
										if idx >= len(ms) {
											return ""
										}
										m := ms[idx]
										if !m.Claimed && m.CODGold > 0 {
											return fmt.Sprintf("付费 %d金", m.CODGold)
										}
										if !m.Claimed && (m.Gold > 0 || m.Crystals > 0 || m.ItemID != "") {
											return m.Date + " · 附件"
										}
										if m.Claimed {
											return m.Date + " · 已领"
										}
										return m.Date
									},
									StyleFunc: func() core.Style {
										ms := a.activeMails()
										col := aeTextMutedOnCr
										if idx < len(ms) {
											m := ms[idx]
											if !m.Claimed && m.CODGold > 0 {
												col = core.RGB(0xb45309)
											} else if !m.Claimed && (m.Gold > 0 || m.Crystals > 0 || m.ItemID != "") {
												col = aeGoldDarkText
											}
										}
										return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								ms := a.activeMails()
								if idx >= len(ms) {
									return ""
								}
								return ms[idx].Subject
							},
							Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
					},
				}
			},
		}
	}

	mailRows := make([]core.Node, protocol.MaxMailItems)
	for i := range protocol.MaxMailItems {
		mailRows[i] = mailRow(i)
	}

	// The detail pane, claim, and delete act only on the letter the player selected, found by its stable ID, so a letter arriving or leaving above it cannot redirect them.
	selectedMailView := func() (int, protocol.MailView, bool) {
		return mailByID(a.activeMails(), a.selectedMail.Get())
	}
	// Every item stack of the selected letter: the first from MailView, the rest from its ExtTagMailDetail entry.
	selectedAttachments := func() []protocol.MailItemView {
		_, m, ok := selectedMailView()
		if !ok {
			return nil
		}
		return protocol.MailAttachments(m, a.mailDetailFor(m.ID))
	}

	goldChip := func(amt int) core.Node {
		return base.Button{
			TestID:  fmt.Sprintf("%smail-gold-%d", idPrefix, amt),
			OnPress: func(core.PressEvent) { a.mailGoldDraft.Set(amt) },
			StyleFunc: func() core.Style {
				sel := a.mailGoldDraft.Get() == amt
				bg := aeCreamCard
				bdr := aeCreamBorder
				if sel {
					bg = aeCreamSelBg
					bdr = aeGoldBorder
				}
				return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(3, 8)}
			},
			Children: []core.Node{
				core.Text{
					Content: fmt.Sprintf("%d金", amt),
					Style:   core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	return core.View{
		TestID: idPrefix + "mail-view",
		Style:  core.Style{Gap: 8},
		Children: []core.Node{
			// Top Quick Compose & Claim All Bar
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     aeCreamAlt,
					BorderWidth:    1,
					BorderColor:    aeCreamBorder,
					CornerRadius:   11,
					Padding:        core.Symmetric(6, 10),
					Gap:            8,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Text{Content: "寄信", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
							base.Input{
								TestID:      idPrefix + "mail-to-input",
								Placeholder: "收件人角色名",
								Value:       func() string { return a.mailToDraft.Get() },
								OnChange:    func(v string) { a.mailToDraft.Set(v) },
								Style: core.Style{
									Width:        core.Pt(145),
									Height:       core.Pt(28),
									Background:   aeCreamCard,
									BorderWidth:  1,
									BorderColor:  aeCreamInputBdr,
									CornerRadius: 999,
									Color:        aeNavy,
									FontSize:     11,
									Padding:      core.Symmetric(0, 10),
								},
							},
							goldChip(20),
							goldChip(50),
							goldChip(100),
							base.Button{
								TestID:   idPrefix + "mail-send-btn",
								Disabled: func() bool { return mailComposeError(a.mailToDraft.Get()) != "" },
								OnPress: func(core.PressEvent) {
									a.sendComposedMail()
								},
								StyleFunc: func() core.Style {
									bg := aeNavy
									if mailComposeError(a.mailToDraft.Get()) != "" {
										bg = aeCreamPillBg
									}
									return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 11)}
								},
								Children: []core.Node{
									core.Text{Content: "寄出(5金邮资)", Style: core.Style{Color: aeNavyIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
							core.Show{
								When: func() bool { return mailComposeError(a.mailToDraft.Get()) != "" },
								Then: func(*core.Scope) core.Node {
									return core.Text{
										TestID:      idPrefix + "mail-to-error",
										ContentFunc: func() string { return mailComposeError(a.mailToDraft.Get()) },
										Style:       core.Style{Color: core.RGB(0xb91c1c), FontSize: 10, FontWeight: core.FontWeightSemibold},
									}
								},
							},
						},
					},
					base.Button{
						TestID:  idPrefix + "mail-claim-all-btn",
						OnPress: func(core.PressEvent) { a.sendEconomyCmd(protocol.EconActClaimAllMail) },
						Style:   core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(5, 12)},
						Children: []core.Node{
							core.Text{Content: "全部领取附件", Style: core.Style{Color: aeGoldBtnText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
			a.mailAttachPicker(idPrefix),
			// Split Inbox List + Letter Detail
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 12},
				Children: []core.Node{
					core.Scroll{
						Style: core.Style{Width: core.Pt(262), Height: core.Pt(330)},
						Children: []core.Node{
							core.View{Style: core.Style{Gap: 6}, Children: mailRows},
						},
					},
					core.View{
						Style: core.Style{
							FlexGrow:     1,
							Background:   aeCreamCard,
							BorderWidth:  1,
							BorderColor:  aeCreamBorder,
							CornerRadius: 13,
							Padding:      core.All(16),
							Gap:          9,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if _, m, ok := selectedMailView(); ok {
												return fmt.Sprintf("来自 %s · %s", m.Sender, m.Date)
											}
											if len(a.activeMails()) > 0 {
												return "选择左侧信件查看"
											}
											return "邮箱为空"
										},
										Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5},
									},
									core.Show{
										When: func() bool {
											_, m, ok := selectedMailView()
											return ok && m.CODGold > 0 && !m.Claimed
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Background: core.RGB(0xfef3c7), BorderWidth: 1, BorderColor: core.RGB(0xd97706), CornerRadius: 999, Padding: core.Symmetric(2, 9)},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															if _, m, ok := selectedMailView(); ok {
																return fmt.Sprintf("货到付款 · 需付 %d 金", m.CODGold)
															}
															return ""
														},
														Style: core.Style{Color: core.RGB(0x92400e), FontSize: 10.5, FontWeight: core.FontWeightBold},
													},
												},
											}
										},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									if _, m, ok := selectedMailView(); ok {
										return m.Subject
									}
									return "暂无选中的信件"
								},
								Style: core.Style{Color: aeNavy, FontSize: 17, FontWeight: core.FontWeightBold},
							},
							core.Text{
								ContentFunc: func() string {
									if _, m, ok := selectedMailView(); ok {
										return m.Body
									}
									return "拍卖行成交收益、一口价拍品与玩家信件将自动送达此处。"
								},
								Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12.5},
							},
							core.Text{
								TestID: idPrefix + "mail-expiry",
								ContentFunc: func() string {
									_, m, ok := selectedMailView()
									if !ok {
										return ""
									}
									return mailExpiryLine(a.mailDetailFor(m.ID), time.Unix(a.serverSec.Get(), 0))
								},
								Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5},
							},
							// Attachment preview & Claim / Delete buttons
							core.Show{
								When: func() bool {
									_, m, ok := selectedMailView()
									return ok && (m.Gold > 0 || m.Crystals > 0 || m.ItemID != "")
								},
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{
											Direction:      core.Row,
											JustifyContent: core.JustifySpaceBetween,
											AlignItems:     core.AlignCenter,
											Background:     aeCreamBg,
											BorderWidth:    1,
											BorderColor:    aeGoldBorder,
											CornerRadius:   11,
											Padding:        core.Symmetric(8, 12),
											Gap:            10,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
												Children: []core.Node{
													core.View{
														Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
														Children: mailAttachmentIcons(selectedAttachments),
													},
													core.Text{
														TestID: idPrefix + "mail-attachments",
														ContentFunc: func() string {
															_, m, ok := selectedMailView()
															if !ok {
																return ""
															}
															var parts []string
															if m.Gold > 0 {
																parts = append(parts, fmt.Sprintf("%d 金", m.Gold))
															}
															if m.Crystals > 0 {
																parts = append(parts, fmt.Sprintf("星辉结晶 ×%d", m.Crystals))
															}
															for _, it := range selectedAttachments() {
																parts = append(parts, fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, it.ItemID), it.Count))
															}
															return strings.Join(parts, " · ")
														},
														Style: core.Style{Color: aeGoldDarkText, FontSize: 12.5, FontWeight: core.FontWeightBold},
													},
												},
											},
											core.Show{
												When: func() bool {
													_, m, ok := selectedMailView()
													return ok && mailNeedsCODPayment(m)
												},
												// A COD letter is never taken by the plain claim button: paying is its own explicit action.
												Then: func(*core.Scope) core.Node {
													return base.Button{
														TestID: idPrefix + "mail-pay-cod-btn",
														OnPress: func(core.PressEvent) {
															if idx, m, ok := selectedMailView(); ok && mailNeedsCODPayment(m) {
																a.sendEconomyRefCmd(protocol.EconActPayCODMailBase+uint8(idx), m.ID)
															}
														},
														Style: core.Style{Background: core.RGB(0xb45309), CornerRadius: 999, Padding: core.Symmetric(6, 15)},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	if _, m, ok := selectedMailView(); ok {
																		return fmt.Sprintf("支付 %d 金取件", m.CODGold)
																	}
																	return ""
																},
																Style: core.Style{Color: aeNavyIvory, FontSize: 11.5, FontWeight: core.FontWeightBold},
															},
														},
													}
												},
												Else: func(*core.Scope) core.Node {
													return base.Button{
														TestID: idPrefix + "mail-claim-btn",
														OnPress: func(core.PressEvent) {
															if idx, m, ok := selectedMailView(); ok && !m.Claimed && !mailNeedsCODPayment(m) {
																a.sendEconomyRefCmd(protocol.EconActClaimMailBase+uint8(idx), m.ID)
															}
														},
														StyleFunc: func() core.Style {
															bg := aeNavy
															if _, m, ok := selectedMailView(); ok && m.Claimed {
																bg = aeCreamPillBg
															}
															return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 15)}
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	if _, m, ok := selectedMailView(); ok && m.Claimed {
																		return "已领取 ✓"
																	}
																	return "领取附件"
																},
																StyleFunc: func() core.Style {
																	col := aeNavyIvory
																	if _, m, ok := selectedMailView(); ok && m.Claimed {
																		col = core.RGB(0x2f7d4f)
																	}
																	return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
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
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyEnd, Padding: core.Edges{Top: 4}},
								Children: []core.Node{
									base.Button{
										TestID:   idPrefix + "mail-delete-btn",
										Disabled: func() bool { _, m, ok := selectedMailView(); return !ok || !mailDeletable(m) },
										OnPress: func(core.PressEvent) {
											idx, m, ok := selectedMailView()
											if !ok || !mailDeletable(m) {
												return
											}
											// Two presses within the confirm window: a stray click must not delete a letter or refuse a COD delivery.
											if a.mailDeleteArm.press(fmt.Sprint(m.ID), time.Now()) {
												a.sendEconomyRefCmd(protocol.EconActDeleteMailBase+uint8(idx), m.ID)
											}
											a.mailDeleteArmVer.Set(a.mailDeleteArmVer.Get() + 1)
										},
										Style: core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: core.RGB(0xfca5a5), CornerRadius: 999, Padding: core.Symmetric(4, 12)},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													_ = a.mailDeleteArmVer.Get()
													_, m, ok := selectedMailView()
													return mailDeleteLabel(m, ok && a.mailDeleteArm.armed(fmt.Sprint(m.ID), time.Now()))
												},
												Style: core.Style{Color: core.RGB(0xb91c1c), FontSize: 10.5, FontWeight: core.FontWeightBold},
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
