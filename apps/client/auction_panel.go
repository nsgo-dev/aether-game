package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) activeEconomy() *protocol.EconomyView {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil
	}
	return prof.Economy
}

func (a *clientApp) activeAuctions() []protocol.AuctionListingView {
	if ec := a.activeEconomy(); ec != nil {
		return ec.Auctions
	}
	return nil
}

func (a *clientApp) activeMails() []protocol.MailView {
	if ec := a.activeEconomy(); ec != nil {
		return ec.Mails
	}
	return nil
}

func (a *clientApp) activeTrade() *protocol.TradeView {
	if ec := a.activeEconomy(); ec != nil {
		return ec.Trade
	}
	return nil
}

func (a *clientApp) sendEconomyCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEconomyAction, Arg: arg})
}

func (a *clientApp) sendTradeCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: arg})
}

func (a *clientApp) itemCategoryLabel(itemID string) string {
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return "材料"
	}
	if def.HasTag("consumable") {
		return "消耗品"
	}
	if def.HasTag("material") || def.HasTag("gem") {
		return "材料"
	}
	return "装备"
}

func (a *clientApp) bagItemCount(itemID string) int {
	prof := a.profileSig.Get()
	if prof == nil {
		return 0
	}
	total := 0
	for _, bi := range prof.Bag {
		if bi.ItemID == itemID {
			total += int(bi.Count)
		}
	}
	return total
}

func (a *clientApp) filteredAuctionIndices() []int {
	list := a.activeAuctions()
	cat := a.auctionCat.Get()
	q := strings.ToLower(strings.TrimSpace(a.auctionQuery.Get()))
	out := make([]int, 0, len(list))
	for i, it := range list {
		itCat := a.itemCategoryLabel(it.ItemID)
		if cat != "全部" && itCat != cat {
			continue
		}
		if q != "" {
			name := strings.ToLower(zhItemByID(a.bundle, it.ItemID))
			if !strings.Contains(name, q) && !strings.Contains(strings.ToLower(it.Seller), q) {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

func (a *clientApp) unboundBagItems() []protocol.BagItemView {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil
	}
	out := make([]protocol.BagItemView, 0, len(prof.Bag))
	for _, bi := range prof.Bag {
		if bi.ItemID == "" || bi.Count == 0 || bi.Flags&protocol.ItemFlagBound != 0 {
			continue
		}
		out = append(out, bi)
	}
	return out
}

func (a *clientApp) auctionModal() core.Node {
	catBtn := func(cat string) core.Node {
		return base.Button{
			TestID: "auction-cat-" + cat,
			OnPress: func(core.PressEvent) {
				a.auctionCat.Set(cat)
				a.auctionMsg.Set("")
			},
			StyleFunc: func() core.Style {
				active := a.auctionCat.Get() == cat
				bg := aeCreamCard
				border := core.RGB(0xcdbf9f)
				bw := core.Points(1)
				if active {
					bg = aeNavy
					bw = 0
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 13),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: cat,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.auctionCat.Get() == cat {
							col = aeNavyIvory
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	subTabBtn := func(idx int, testID, label string) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { a.auctionSubTab.Set(idx) },
			StyleFunc: func() core.Style {
				on := a.auctionSubTab.Get() == idx
				bg := aeCreamCard
				bdr := aeCreamBorder
				if on {
					bg = aeCreamSelBg
					bdr = aeGoldBorder
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.2,
					BorderColor:  bdr,
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 13),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.auctionSubTab.Get() == idx {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	auctionRow := func(visIdx int) core.Node {
		getItem := func() (int, protocol.AuctionListingView, bool) {
			ids := a.filteredAuctionIndices()
			list := a.activeAuctions()
			if visIdx >= len(ids) {
				return -1, protocol.AuctionListingView{}, false
			}
			realIdx := ids[visIdx]
			if realIdx >= len(list) {
				return -1, protocol.AuctionListingView{}, false
			}
			return realIdx, list[realIdx], true
		}

		return core.Show{
			When: func() bool {
				_, _, ok := getItem()
				return ok
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("auction-row-%d", visIdx),
					StyleFunc: func() core.Style {
						bg := aeCreamCard
						bdr := aeCreamBorder
						if _, it, ok := getItem(); ok && it.IsMine {
							bg = core.RGB(0xfefce8)
							bdr = aeGoldBorder
						}
						return core.Style{
							Direction:      core.Row,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifySpaceBetween,
							Background:     bg,
							BorderWidth:    1,
							BorderColor:    bdr,
							CornerRadius:   11,
							Padding:        core.Symmetric(7, 11),
							Gap:            9,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9, FlexGrow: 1},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										bdr := aeGoldBorder
										if _, it, ok := getItem(); ok {
											_, bdr, _ = zhItemRarity(a.bundle, it.ItemID)
										}
										return core.Style{
											Width:        core.Pt(36),
											Height:       core.Pt(36),
											CornerRadius: 8,
											BorderWidth:  1.5,
											BorderColor:  bdr,
											Background:   aeNavyDark,
											Overflow:     core.Hidden,
										}
									},
									Children: []core.Node{
										core.Image{
											SourceFunc: func() core.ImageSource {
												if _, it, ok := getItem(); ok {
													return itemIconSource(it.ItemID)
												}
												return core.ImageSource{}
											},
											Style: core.Style{Width: core.Pt(34), Height: core.Pt(34)},
										},
									},
								},
								core.View{
									Style: core.Style{FlexGrow: 1, Gap: 2},
									Children: []core.Node{
										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
											Children: []core.Node{
												core.Text{
													ContentFunc: func() string {
														_, it, ok := getItem()
														if !ok {
															return ""
														}
														name := zhItemByID(a.bundle, it.ItemID)
														if it.Count > 1 {
															return fmt.Sprintf("%s ×%d", name, it.Count)
														}
														return name
													},
													StyleFunc: func() core.Style {
														col := aeNavy
														if _, it, ok := getItem(); ok {
															rar, _, _ := zhItemRarity(a.bundle, it.ItemID)
															col = creamRarityColor(rar)
														}
														return core.Style{Color: col, FontSize: 12.5, FontWeight: core.FontWeightBold}
													},
												},
												core.View{
													StyleFunc: func() core.Style {
														realm := progression.LocalRealmName
														if _, it, ok := getItem(); ok && it.Realm != "" {
															realm = it.Realm
														}
														rBg, rBdr, _ := realmAccentColor(realm)
														return core.Style{Background: rBg, BorderWidth: 1, BorderColor: rBdr, CornerRadius: 999, Padding: core.Symmetric(1, 6)}
													},
													Children: []core.Node{
														core.Text{
															ContentFunc: func() string {
																if _, it, ok := getItem(); ok {
																	if it.IsMine {
																		return "我的寄售"
																	}
																	return it.Seller + " · " + it.Realm
																}
																return ""
															},
															StyleFunc: func() core.Style {
																realm := progression.LocalRealmName
																if _, it, ok := getItem(); ok && it.Realm != "" {
																	realm = it.Realm
																}
																_, _, rFg := realmAccentColor(realm)
																return core.Style{Color: rFg, FontSize: 9.5, FontWeight: core.FontWeightBold}
															},
														},
													},
												},
											},
										},
										core.Text{
											ContentFunc: func() string {
												_, it, ok := getItem()
												if !ok {
													return ""
												}
												rar, _, _ := zhItemRarity(a.bundle, it.ItemID)
												cat := a.itemCategoryLabel(it.ItemID)
												bidTag := ""
												if it.HighestBidder != "" {
													bidTag = " · 领先：" + it.HighestBidder
												}
												return fmt.Sprintf("%s · %s · 剩余 %dh%s", rar, cat, it.HoursLeft, bidTag)
											},
											Style: core.Style{Color: aeTextSubOnCr, FontSize: 10},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{AlignItems: core.AlignEnd, Gap: 1, Width: core.Pt(92)},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										if _, it, ok := getItem(); ok {
											return fmt.Sprintf("一口 %d 金", it.Buyout)
										}
										return ""
									},
									Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										if _, it, ok := getItem(); ok {
											return fmt.Sprintf("竞价 %d 金", it.Bid)
										}
										return ""
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10},
								},
							},
						},
						core.Show{
							When: func() bool {
								_, it, ok := getItem()
								return ok && it.IsMine
							},
							Then: func(*core.Scope) core.Node {
								return core.View{
									Style: core.Style{Direction: core.Row, Gap: 6},
									Children: []core.Node{
										base.Button{
											TestID: fmt.Sprintf("auction-settle-%d", visIdx),
											OnPress: func(core.PressEvent) {
												if realIdx, _, ok := getItem(); ok {
													a.sendEconomyCmd(protocol.EconActSettleAHBase + uint8(realIdx))
												}
											},
											Style: core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
											Children: []core.Node{
												core.Text{Content: "售予收购商", Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
											},
										},
										base.Button{
											TestID: fmt.Sprintf("auction-cancel-%d", visIdx),
											OnPress: func(core.PressEvent) {
												if realIdx, _, ok := getItem(); ok {
													a.sendEconomyCmd(protocol.EconActCancelAHBase + uint8(realIdx))
												}
											},
											Style: core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(5, 10)},
											Children: []core.Node{
												core.Text{Content: "下架", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
											},
										},
									},
								}
							},
							Else: func(*core.Scope) core.Node {
								return core.View{
									Style: core.Style{Direction: core.Row, Gap: 6},
									Children: []core.Node{
										base.Button{
											TestID: fmt.Sprintf("auction-bid-%d", visIdx),
											OnPress: func(core.PressEvent) {
												if realIdx, _, ok := getItem(); ok {
													a.sendEconomyCmd(protocol.EconActBidBase + uint8(realIdx))
												}
											},
											Style: core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
											Children: []core.Node{
												core.Text{Content: "竞价", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
											},
										},
										base.Button{
											TestID: fmt.Sprintf("auction-buy-%d", visIdx),
											OnPress: func(core.PressEvent) {
												if realIdx, _, ok := getItem(); ok {
													a.sendEconomyCmd(protocol.EconActBuyoutBase + uint8(realIdx))
												}
											},
											StyleFunc: func() core.Style {
												bg := aeCreamPillBg
												if _, it, ok := getItem(); ok && a.totalGold() >= int(it.Buyout) {
													bg = aeNavy
												}
												return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 12)}
											},
											Children: []core.Node{
												core.Text{
													Content: "一口价",
													StyleFunc: func() core.Style {
														col := aeTextSubOnCr
														if _, it, ok := getItem(); ok && a.totalGold() >= int(it.Buyout) {
															col = aeNavyIvory
														}
														return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
													},
												},
											},
										},
									},
								}
							},
						},
					},
				}
			},
		}
	}

	auctionRows := make([]core.Node, protocol.MaxAuctionListings)
	for i := range protocol.MaxAuctionListings {
		auctionRows[i] = auctionRow(i)
	}

	// Sub-tab 1: Post unbound Bag items to Auction House
	postRow := func(visIdx int) core.Node {
		getBag := func() (protocol.BagItemView, bool) {
			items := a.unboundBagItems()
			if visIdx >= len(items) {
				return protocol.BagItemView{}, false
			}
			return items[visIdx], true
		}
		return core.Show{
			When: func() bool {
				_, ok := getBag()
				return ok
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("auction-post-row-%d", visIdx),
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(7, 12),
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9, FlexGrow: 1},
							Children: []core.Node{
								core.Image{
									SourceFunc: func() core.ImageSource {
										if bi, ok := getBag(); ok {
											return itemIconSource(bi.ItemID)
										}
										return core.ImageSource{}
									},
									Style: core.Style{Width: core.Pt(34), Height: core.Pt(34), CornerRadius: 7, BorderWidth: 1.2, BorderColor: aeGoldBorder},
								},
								core.View{
									Style: core.Style{Gap: 2},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if bi, ok := getBag(); ok {
													return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, bi.ItemID), bi.Count)
												}
												return ""
											},
											Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
										},
										core.Text{
											ContentFunc: func() string {
												if bi, ok := getBag(); ok {
													unit := max(6, progression.ItemSellPrice(a.bundle, bi.ItemID))
													buyout := max(20, unit*int(bi.Count)*2)
													deposit := max(2, buyout*progression.AuctionFeePct/100)
													return fmt.Sprintf("参考一口价 %d 金 · 上架押金 %d 金 · 成交扣 5%% 手续费", buyout, deposit)
												}
												return ""
											},
											Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10},
										},
									},
								},
							},
						},
						base.Button{
							TestID: fmt.Sprintf("auction-post-btn-%d", visIdx),
							OnPress: func(core.PressEvent) {
								if bi, ok := getBag(); ok {
									a.sendEconomyCmd(protocol.EconActPostBagBase + bi.Slot)
									a.auctionSubTab.Set(0)
								}
							},
							Style: core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(6, 14)},
							Children: []core.Node{
								core.Text{Content: "上架寄售", Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				}
			},
		}
	}

	postRows := make([]core.Node, 12)
	for i := range 12 {
		postRows[i] = postRow(i)
	}

	ahTabBody := core.View{
		TestID: "auction-tab-body",
		Style:  core.Style{Gap: 8},
		Children: []core.Node{
			// Sub-nav: Browse vs Post Bag Item + Refresh
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
						Children: []core.Node{
							subTabBtn(0, "auction-sub-0", "浏览跨服拍品"),
							subTabBtn(1, "auction-sub-1", "寄售背包物品"),
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Text{
								Content: "拍得物品自动寄至邮箱 · 成交扣 5% 手续费",
								Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
							},
							base.Button{
								TestID:  "auction-refresh-btn",
								OnPress: func(core.PressEvent) { a.sendEconomyCmd(protocol.EconActRefreshAH) },
								Style: core.Style{
									Background:   aeCreamPillBg,
									BorderWidth:  1,
									BorderColor:  aeCreamBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(4, 11),
								},
								Children: []core.Node{
									core.Text{Content: "刷新行情", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
			core.Show{
				When: func() bool { return a.auctionSubTab.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 7, AlignItems: core.AlignCenter},
								Children: []core.Node{
									base.Input{
										TestID:      "auction-search",
										Placeholder: "搜索拍品或卖家",
										Value:       func() string { return a.auctionQuery.Get() },
										OnChange:    func(v string) { a.auctionQuery.Set(v) },
										Style: core.Style{
											FlexGrow:     1,
											Height:       core.Pt(34),
											Background:   aeCreamCard,
											BorderWidth:  1,
											BorderColor:  aeCreamInputBdr,
											CornerRadius: 999,
											Color:        aeNavy,
											FontSize:     12,
											Padding:      core.Symmetric(0, 14),
										},
									},
									catBtn("全部"),
									catBtn("装备"),
									catBtn("材料"),
									catBtn("消耗品"),
								},
							},
							core.Scroll{
								TestID: "auction-browse-scroll",
								Style:  core.Style{Height: core.Pt(310)},
								Children: []core.Node{
									core.View{Style: core.Style{Gap: 6}, Children: auctionRows},
								},
							},
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					return core.View{
						TestID: "auction-post-view",
						Style:  core.Style{Gap: 7},
						Children: []core.Node{
							core.Text{
								Content: "选择行囊中未绑定物品上架跨服拍卖行（按收购商价格挂单，上架后可在浏览页「售予收购商」或「下架」）：",
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 11, FontWeight: core.FontWeightSemibold},
							},
							core.Scroll{
								Style: core.Style{Height: core.Pt(325)},
								Children: []core.Node{
									core.View{Style: core.Style{Gap: 6}, Children: postRows},
								},
							},
						},
					}
				},
			},
		},
	}

	body := core.Show{
		When: func() bool { return a.auctionTab.Get() == 0 },
		Then: func(*core.Scope) core.Node { return ahTabBody },
		Else: func(*core.Scope) core.Node {
			return core.Show{
				When: func() bool { return a.auctionTab.Get() == 1 },
				Then: func(*core.Scope) core.Node { return a.currencyTabView() },
				Else: func(*core.Scope) core.Node {
					return core.Show{
						When: func() bool { return a.auctionTab.Get() == 2 },
						Then: func(*core.Scope) core.Node { return a.tradeTabView() },
						Else: func(*core.Scope) core.Node { return a.mailTabView("econ-") },
					}
				},
			}
		},
	}

	return a.creamPanelWindow(
		"auction", "auction-modal", "auction-titlebar", "auction-close",
		"经济与交易中心",
		func() string {
			ec := a.activeEconomy()
			crystals, valor, honor := a.crystals.Get(), 0, 0
			if ec != nil {
				crystals, valor, honor = int(ec.Crystals), int(ec.Valor), int(ec.Honor)
			}
			return fmt.Sprintf("金币 %d · 星辉结晶 %d · 勇气 %d · 荣誉 %d · 未领邮件 %d",
				a.totalGold(), crystals, valor, honor, a.unclaimedMailCount())
		},
		[]creamTabSpec{
			{testID: "auction-tab-0", label: "拍卖行", active: func() bool { return a.auctionTab.Get() == 0 }, onTap: func() { a.auctionTab.Set(0) }},
			{testID: "auction-tab-1", label: "货币账本", active: func() bool { return a.auctionTab.Get() == 1 }, onTap: func() { a.auctionTab.Set(1) }},
			{testID: "auction-tab-2", label: "玩家交易", active: func() bool { return a.auctionTab.Get() == 2 }, onTap: func() { a.auctionTab.Set(2) }},
			{testID: "auction-tab-3", label: "邮箱收发", active: func() bool { return a.auctionTab.Get() == 3 }, onTap: func() { a.auctionTab.Set(3) }},
		},
		840, 565, core.Point{},
		func() { a.auctionOpen.Set(false) },
		body,
	)
}
