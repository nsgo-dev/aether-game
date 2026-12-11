package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type gachaPull struct {
	stars int
	name  string
}

// gachaState mirrors the server's authoritative Starlight Wish view (protocol.WishView); the client never rolls.
type gachaState struct {
	pity5   int
	pity4   int
	last    []gachaPull
	seenSeq uint32
	synced  bool
	pending bool
}

// gachaPercent formats a probability as a percentage with no trailing zeros (0.006 -> "0.6%").
func gachaPercent(p float64) string {
	return strconv.FormatFloat(math.Round(p*100_000)/1000, 'f', -1, 64) + "%"
}

// gachaRateText renders the exact Starlight Wish rates from data/gacha.yaml, the rules the server rolls with, including the long-run rates once pity is counted.
func gachaRateText(r data.GachaRules) string {
	eff5, eff4 := r.EffectiveRates()
	return fmt.Sprintf("5★ 基础概率 %s，4★ %s；第 %d 次起 5★ 概率每次 +%s，第 %d 次必出 5★。综合概率 5★ %.2f%% · 4★ %.2f%%。奖励由服务器抽取并直接放入背包（满时转入邮箱）。", gachaPercent(r.Base5), gachaPercent(r.Base4), r.SoftPity5Start, gachaPercent(r.SoftPity5Step), r.HardPity5, eff5*100, eff4*100)
}

// gachaPityRuleText summarizes the pity thresholds from data/gacha.yaml.
func gachaPityRuleText(r data.GachaRules) string {
	return fmt.Sprintf("每 %d 次必出 4 星及以上 · 第 %d 次起 5 星概率逐次提升", r.HardPity4, r.SoftPity5Start)
}

// gachaPityRemainingText counts the pulls left until the guaranteed 5-star.
func gachaPityRemainingText(r data.GachaRules, pity5 int) string {
	return fmt.Sprintf("距离 5 星保底还有 %d 次", max(r.HardPity5-pity5, 0))
}

// doGachaPull asks the server to roll a 1- or 10-pull wish. The results, pity and crystal balance are shown when the server's profile update arrives (applyWishView).
func (a *clientApp) doGachaPull(count int) {
	cost := data.Gacha().CostPerPull * count
	if a.crystals.Get() < cost {
		a.gachaMsg.Set(fmt.Sprintf("星辉结晶不足，需要 %d 枚", cost))
		return
	}
	if a.session == nil {
		a.gachaMsg.Set("未连接服务器，无法祈愿")
		return
	}
	if count >= 10 {
		a.sendEconomyCmd(protocol.EconActSpendCrystals1600)
	} else {
		a.sendEconomyCmd(protocol.EconActSpendCrystals160)
	}
	a.gacha.pending = true
	a.gachaMsg.Set("祈愿中…")
}

// applyWishView adopts the server's pity counters and, when Seq advanced, the server-rolled results of the latest pull. notice is the update's LastNotice, shown when a pending pull was refused.
func (a *clientApp) applyWishView(wv *protocol.WishView, notice string) {
	if wv == nil {
		return
	}
	changed := a.gacha.pity5 != int(wv.Pity5) || a.gacha.pity4 != int(wv.Pity4)
	a.gacha.pity5 = int(wv.Pity5)
	a.gacha.pity4 = int(wv.Pity4)
	if !a.gacha.synced {
		// First view of this session: adopt the counter without replaying an old result as new.
		a.gacha.synced = true
		a.gacha.seenSeq = wv.Seq
		if changed {
			a.gachaVer.Set(a.gachaVer.Get() + 1)
		}
		return
	}
	if wv.Seq == a.gacha.seenSeq {
		if a.gacha.pending && notice != "" {
			a.gacha.pending = false
			a.gachaMsg.Set(notice)
		}
		if changed {
			a.gachaVer.Set(a.gachaVer.Get() + 1)
		}
		return
	}
	a.gacha.seenSeq = wv.Seq
	a.gacha.pending = false
	if len(wv.Pulls) == 0 {
		a.gachaVer.Set(a.gachaVer.Get() + 1)
		return
	}
	out := make([]gachaPull, 0, len(wv.Pulls))
	best := gachaPull{}
	for _, pl := range wv.Pulls {
		name := zhItemByID(a.bundle, pl.ItemID)
		if pl.Qty > 1 {
			name = fmt.Sprintf("%s ×%d", name, pl.Qty)
		}
		gp := gachaPull{stars: int(pl.Stars), name: name}
		if gp.stars > best.stars {
			best = gp
		}
		out = append(out, gp)
	}
	a.gacha.last = out
	a.achPulls += len(out)
	a.gachaVer.Set(a.gachaVer.Get() + 1)
	if best.stars >= 5 {
		a.gachaMsg.Set("金光降临！获得 5★【" + best.name + "】")
		a.appendLocalSystemChat("星辉祈愿出金！获得 5★【" + best.name + "】")
	} else {
		a.gachaMsg.Set(gachaPityRemainingText(data.Gacha(), a.gacha.pity5))
	}
	a.checkAchievements()
}

// wishPoolBadges lists the 5★ and 4★ rewards of the server's wish pool.
func (a *clientApp) wishPoolBadges() []core.Node {
	var out []core.Node
	for _, id := range progression.WishPoolItemIDs(5) {
		out = append(out, creamPillBadge("5★ "+zhItemByID(a.bundle, id), aeGold, aeGoldBtnText))
	}
	for _, id := range progression.WishPoolItemIDs(4) {
		out = append(out, creamPillBadge("4★ "+zhItemByID(a.bundle, id), core.RGB(0x8e74c8), core.RGB(0xffffff)))
	}
	return out
}

func (a *clientApp) shopItemMatchesCategory(itemID string, cat int) bool {
	if cat == 0 || a.bundle == nil {
		return true
	}
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return cat == 0
	}
	switch cat {
	case 1: // 消耗品
		return def.HasTag("consumable")
	case 2: // 装备
		return def.Equip != ""
	case 3: // 宝石
		return def.HasTag("gem")
	default:
		return true
	}
}

func (a *clientApp) shopModal() core.Node {
	items := a.bundle.Shop.Items
	rows := make([]core.Node, len(items))
	for i, entry := range items {
		idx := i
		se := entry
		rar, _, _ := zhItemRarity(a.bundle, se.Item)
		stackable := false
		if def, ok := a.bundle.Items.Item(se.Item); ok && def.MaxStack > 1 {
			stackable = true
		}
		buyButtons := []core.Node{
			base.Button{
				TestID: fmt.Sprintf("shop-buy-%d", idx),
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBuyItem, Arg: uint8(idx)})
					}
				},
				StyleFunc: func() core.Style {
					prof := a.profileSig.Get()
					bg := aeCreamPillBg
					if prof != nil && int(prof.Gold) >= se.Price {
						bg = aeGold
					}
					return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 14)}
				},
				Children: []core.Node{
					core.Text{
						Content: fmt.Sprintf("%d G", se.Price),
						Style:   core.Style{Color: aeGoldBtnText, FontSize: 12, FontWeight: core.FontWeightBold},
					},
				},
			},
		}
		if stackable && idx < 32 {
			buyButtons = append(buyButtons, base.Button{
				TestID: fmt.Sprintf("shop-buy5-%d", idx),
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActBuy5Base + uint8(idx)})
					}
				},
				StyleFunc: func() core.Style {
					prof := a.profileSig.Get()
					bg := aeCreamPillBg
					if prof != nil && int(prof.Gold) >= se.Price*5 {
						bg = aeNavy
					}
					return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 10)}
				},
				Children: []core.Node{
					core.Text{
						Content: "×5",
						StyleFunc: func() core.Style {
							prof := a.profileSig.Get()
							col := aeTextMutedOnCr
							if prof != nil && int(prof.Gold) >= se.Price*5 {
								col = aeNavyIvory
							}
							return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
						},
					},
				},
			})
		}
		rows[i] = core.Show{
			When: func() bool { return a.shopItemMatchesCategory(se.Item, a.shopCategory.Get()) },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(8, 13),
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{
									Content: fmt.Sprintf("%s  [%s]", zhItemByID(a.bundle, se.Item), rar),
									Style:   core.Style{Color: creamRarityColor(rar), FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.Text{
									Content: zhItemDesc(a.bundle, se.Item),
									Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
								},
							},
						},
						core.View{
							Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: buyButtons,
						},
					},
				}
			},
		}
	}

	subModePill := func(mode int, testID, label string) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { a.shopSubMode.Set(mode) },
			StyleFunc: func() core.Style {
				bg := aeCreamAlt
				border := aeCreamBorder
				if a.shopSubMode.Get() == mode {
					bg = aeNavy
					border = aeGoldBorder
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 13),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.shopSubMode.Get() == mode {
							col = aeNavyIvory
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	catPill := func(cat int, testID, label string) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { a.shopCategory.Set(cat) },
			StyleFunc: func() core.Style {
				bg := aeCreamCard
				border := aeCreamBorder
				if a.shopCategory.Get() == cat {
					bg = aeGold
					border = aeGoldDarkText
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(4, 10),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	sellSlotRow := func(slotIdx int) core.Node {
		return core.Show{
			When: func() bool {
				prof := a.profileSig.Get()
				if prof == nil {
					return false
				}
				for _, b := range prof.Bag {
					if int(b.Slot) == slotIdx {
						return true
					}
				}
				return false
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(7, 13),
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										if prof == nil {
											return ""
										}
										for _, b := range prof.Bag {
											if int(b.Slot) == slotIdx {
												return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, b.ItemID), b.Count)
											}
										}
										return ""
									},
									Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										if prof == nil {
											return ""
										}
										for _, b := range prof.Bag {
											if int(b.Slot) == slotIdx {
												unit := progression.ItemSellPrice(a.bundle, b.ItemID)
												return fmt.Sprintf("单价 %d G · 整组收购 %d G", unit, unit*int(b.Count))
											}
										}
										return ""
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11},
								},
							},
						},
						base.Button{
							TestID: fmt.Sprintf("shop-sell-slot-%d", slotIdx),
							OnPress: func(core.PressEvent) {
								if a.session != nil {
									_ = a.session.SendCommand(protocol.Command{
										Kind: protocol.CmdShopAction,
										Arg:  protocol.ShopActSellSlotBase + uint8(slotIdx),
									})
								}
							},
							Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(6, 14)},
							Children: []core.Node{
								core.Text{Content: "出售", Style: core.Style{Color: aeGoldBtnText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				}
			},
		}
	}
	sellRows := make([]core.Node, progression.BagSize)
	for i := range progression.BagSize {
		sellRows[i] = sellSlotRow(i)
	}

	buybackRow := func(bbIdx int) core.Node {
		return core.Show{
			When: func() bool {
				prof := a.profileSig.Get()
				return prof != nil && bbIdx < len(prof.Buyback)
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeGoldBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(8, 13),
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										if prof == nil || bbIdx >= len(prof.Buyback) {
											return ""
										}
										bb := prof.Buyback[bbIdx]
										return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, bb.ItemID), bb.Count)
									},
									Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										if prof == nil || bbIdx >= len(prof.Buyback) {
											return ""
										}
										return fmt.Sprintf("原价回购 · %d 金币", prof.Buyback[bbIdx].Price)
									},
									Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightSemibold},
								},
							},
						},
						base.Button{
							TestID: fmt.Sprintf("shop-buyback-%d", bbIdx),
							OnPress: func(core.PressEvent) {
								if a.session != nil {
									_ = a.session.SendCommand(protocol.Command{
										Kind: protocol.CmdShopAction,
										Arg:  protocol.ShopActBuybackBase + uint8(bbIdx),
									})
								}
							},
							Style: core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(6, 14)},
							Children: []core.Node{
								core.Text{Content: "原价回购", Style: core.Style{Color: aeNavyIvory, FontSize: 11.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				}
			},
		}
	}
	buybackRows := make([]core.Node, protocol.MaxBuybackItems)
	for i := range protocol.MaxBuybackItems {
		buybackRows[i] = buybackRow(i)
	}

	gachaResultSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				_ = a.gachaVer.Get()
				return idx < len(a.gacha.last)
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("gacha-card-%d", idx),
					StyleFunc: func() core.Style {
						_ = a.gachaVer.Get()
						bg := core.RGB(0x2a3150)
						border := core.RGB(0x7fb8e8)
						if idx < len(a.gacha.last) {
							switch a.gacha.last[idx].stars {
							case 5:
								bg = core.RGB(0x523914)
								border = aeGold
							case 4:
								bg = core.RGB(0x3a2a5c)
								border = core.RGB(0xb48cf2)
							}
						}
						return core.Style{
							Width:          core.Pt(126),
							Height:         core.Pt(62),
							Background:     bg,
							BorderWidth:    1.8,
							BorderColor:    border,
							CornerRadius:   10,
							Padding:        core.Symmetric(6, 8),
							JustifyContent: core.JustifySpaceBetween,
						}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								_ = a.gachaVer.Get()
								if idx >= len(a.gacha.last) {
									return ""
								}
								return strings.Repeat("★", a.gacha.last[idx].stars)
							},
							StyleFunc: func() core.Style {
								_ = a.gachaVer.Get()
								col := core.RGB(0x9be6f2)
								if idx < len(a.gacha.last) {
									switch a.gacha.last[idx].stars {
									case 5:
										col = aeGold
									case 4:
										col = aeViolet
									}
								}
								return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
							},
						},
						core.Text{
							ContentFunc: func() string {
								_ = a.gachaVer.Get()
								if idx >= len(a.gacha.last) {
									return ""
								}
								return a.gacha.last[idx].name
							},
							Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
						},
					},
				}
			},
		}
	}

	gachaCards := make([]core.Node, 10)
	for i := range 10 {
		gachaCards[i] = gachaResultSlot(i)
	}

	body := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.shopTab.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 9},
						Children: []core.Node{
							// Sub-mode Switch (Buy / Sell Bag / Buyback) + Quick Sell Junk
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 6},
										Children: []core.Node{
											subModePill(0, "shop-mode-buy", "购买补给"),
											subModePill(1, "shop-mode-sell", "出售背包"),
											subModePill(2, "shop-mode-buyback", "误售回购"),
										},
									},
									core.Show{
										When: func() bool { return a.shopSubMode.Get() == 1 },
										Then: func(*core.Scope) core.Node {
											return base.Button{
												TestID: "shop-sell-junk",
												OnPress: func(core.PressEvent) {
													if a.session != nil {
														_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActSellJunk})
													}
												},
												Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(5, 13)},
												Children: []core.Node{
													core.Text{Content: "一键出售闲置装备", Style: core.Style{Color: aeGoldBtnText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
												},
											}
										},
									},
								},
							},
							// Category filter pills in Buy mode
							core.Show{
								When: func() bool { return a.shopSubMode.Get() == 0 },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{Gap: 8},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, Gap: 6},
												Children: []core.Node{
													catPill(0, "shop-cat-0", "全部"),
													catPill(1, "shop-cat-1", "消耗品"),
													catPill(2, "shop-cat-2", "装备"),
													catPill(3, "shop-cat-3", "宝石"),
												},
											},
											core.Scroll{
												Style: core.Style{Height: core.Pt(315)},
												Children: []core.Node{
													core.View{Style: core.Style{Gap: 7}, Children: rows},
												},
											},
										},
									}
								},
							},
							// Sell Bag list
							core.Show{
								When: func() bool { return a.shopSubMode.Get() == 1 },
								Then: func(*core.Scope) core.Node {
									return core.Scroll{
										Style: core.Style{Height: core.Pt(348)},
										Children: []core.Node{
											core.View{Style: core.Style{Gap: 7}, Children: sellRows},
										},
									}
								},
							},
							// Buyback list
							core.Show{
								When: func() bool { return a.shopSubMode.Get() == 2 },
								Then: func(*core.Scope) core.Node {
									return core.Show{
										When: func() bool {
											prof := a.profileSig.Get()
											return prof != nil && len(prof.Buyback) > 0
										},
										Then: func(*core.Scope) core.Node {
											return core.Scroll{
												Style: core.Style{Height: core.Pt(348)},
												Children: []core.Node{
													core.View{Style: core.Style{Gap: 7}, Children: buybackRows},
												},
											}
										},
										Else: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{
													Height:         core.Pt(180),
													Background:     aeCreamAlt,
													BorderWidth:    1,
													BorderColor:    aeCreamBorder,
													CornerRadius:   12,
													JustifyContent: core.JustifyCenter,
													AlignItems:     core.AlignCenter,
													Gap:            4,
												},
												Children: []core.Node{
													core.Text{Content: "暂无近期出售记录", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13.5, FontWeight: core.FontWeightSemibold}},
													core.Text{Content: "在「出售背包」卖出的物品会在此保留最近 8 笔，支持原价回购", Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5}},
												},
											}
										},
									}
								},
							},
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					if a.shopTab.Get() != 1 {
						return core.View{}
					}
					return core.View{
						Style: core.Style{Gap: 12},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 14, AlignItems: core.AlignStretch},
								Children: []core.Node{
									// Ocean-blue featured Wish Banner with Siren Character Keyart (from mockup renderShop)
									core.View{
										Style: core.Style{
											FlexGrow:       1,
											Direction:      core.Row,
											JustifyContent: core.JustifySpaceBetween,
											AlignItems:     core.AlignCenter,
											Background:     core.RGB(0x1f5a86),
											BorderWidth:    1,
											BorderColor:    aeGoldBorder,
											CornerRadius:   14,
											Padding:        core.All(16),
											Gap:            10,
											Overflow:       core.Hidden,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 6},
												Children: []core.Node{
													core.Text{Content: "常驻祈愿", Style: core.Style{Color: core.RGB(0xbff2f8), FontSize: 11.5, FontWeight: core.FontWeightBold}},
													core.Text{Content: "星辉祈愿", Style: core.Style{Color: aeIvory, FontSize: 28, FontWeight: core.FontWeightBold}},
													core.Text{TestID: "gacha-rates", Content: gachaRateText(data.Gacha()), Style: core.Style{Color: aeIvory, FontSize: 12}},
													core.View{
														TestID:   "gacha-pool",
														Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6, Padding: core.Edges{Top: 4}},
														Children: a.wishPoolBadges(),
													},
												},
											},
											core.Image{
												Source: artImageSource("portrait_cleric.jpg"),
												Style: core.Style{
													Width:        core.Pt(118),
													Height:       core.Pt(156),
													CornerRadius: 10,
													BorderWidth:  1.2,
													BorderColor:  aeGoldText,
													Overflow:     core.Hidden,
												},
											},
										},
									},
									// Right Pity Card + Pull Buttons
									core.View{
										Style: core.Style{Width: core.Pt(240), JustifyContent: core.JustifySpaceBetween, Gap: 10},
										Children: []core.Node{
											core.View{
												Style: creamCardStyle(core.All(13), 7),
												Children: []core.Node{
													core.Text{Content: "保底进度", Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
													core.Text{
														TestID: "gacha-pity-text",
														ContentFunc: func() string {
															_ = a.gachaVer.Get()
															return gachaPityRemainingText(data.Gacha(), a.gacha.pity5)
														},
														Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
													},
													core.View{
														Style: core.Style{Height: core.Pt(7), Background: aeCreamAlt, CornerRadius: 4, Overflow: core.Hidden},
														Children: []core.Node{
															core.View{
																StyleFunc: func() core.Style {
																	_ = a.gachaVer.Get()
																	return core.Style{Width: core.Pct(min(float32(a.gacha.pity5)/float32(data.Gacha().HardPity5), 1) * 100), Height: core.Pt(7), Background: aeGold}
																},
															},
														},
													},
													core.Text{TestID: "gacha-pity-rules", Content: gachaPityRuleText(data.Gacha()), Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5}},
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, Gap: 8},
												Children: []core.Node{
													base.Button{
														TestID:  "gacha-pull-1",
														OnPress: func(core.PressEvent) { a.doGachaPull(1) },
														Style: core.Style{
															FlexGrow:     1,
															Background:   aeCreamCard,
															BorderWidth:  1,
															BorderColor:  core.RGB(0xcdbf9f),
															CornerRadius: 999,
															Padding:      core.Symmetric(8, 10),
															AlignItems:   core.AlignCenter,
														},
														Children: []core.Node{
															core.Text{Content: fmt.Sprintf("×1 · %d", data.Gacha().CostPerPull), Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
														},
													},
													base.Button{
														TestID:  "gacha-pull-10",
														OnPress: func(core.PressEvent) { a.doGachaPull(10) },
														Style: core.Style{
															FlexGrow:     1,
															Background:   aeNavy,
															BorderWidth:  1,
															BorderColor:  core.RGBA(0xf2c14e, 0.45),
															CornerRadius: 999,
															Padding:      core.Symmetric(8, 10),
															AlignItems:   core.AlignCenter,
														},
														Children: []core.Node{
															core.Text{Content: "祈愿 ×10", Style: core.Style{Color: aeNavyIvory, FontSize: 12.5, FontWeight: core.FontWeightBold}},
														},
													},
												},
											},
										},
									},
								},
							},
							core.Show{
								When: func() bool { return a.gachaMsg.Get() != "" },
								Then: func(*core.Scope) core.Node {
									return core.Text{
										TestID:      "gacha-msg",
										ContentFunc: func() string { return a.gachaMsg.Get() },
										Style:       core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
									}
								},
							},
							core.Show{
								When: func() bool {
									_ = a.gachaVer.Get()
									return len(a.gacha.last) == 0
								},
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{
											Height:         core.Pt(148),
											Background:     aeCreamAlt,
											BorderWidth:    1,
											BorderColor:    aeCreamBorder,
											CornerRadius:   12,
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
											Gap:            4,
										},
										Children: []core.Node{
											core.Text{Content: "祈愿结果会显示在这里", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13.5, FontWeight: core.FontWeightSemibold}},
											core.Text{Content: fmt.Sprintf("点击上方「×1 · %d」或「祈愿 ×10」体验星辉祈愿", data.Gacha().CostPerPull), Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5}},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return core.View{
										Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
										Children: gachaCards,
									}
								},
							},
						},
					}
				},
			},
			core.Show{
				When: func() bool { return a.shopTab.Get() == 2 },
				Then: func(*core.Scope) core.Node {
					outfitRows := make([]core.Node, 0, len(aeloriaOutfits))
					for i, o := range aeloriaOutfits {
						idx := uint8(i)
						def := o
						outfitRows = append(outfitRows, core.View{
							Style: core.Style{
								Direction:      core.Row,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifySpaceBetween,
								Background:     aeCreamCard,
								BorderWidth:    1,
								BorderColor:    aeCreamBorder,
								CornerRadius:   12,
								Padding:        core.Symmetric(10, 14),
								Gap:            12,
							},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, Gap: 3},
									Children: []core.Node{
										core.View{Style: core.Style{Width: core.Pt(12), Height: core.Pt(34), CornerRadius: 4, Background: core.RGB(def.topHex), BorderWidth: 0.6, BorderColor: aeCreamBorder}},
										core.View{Style: core.Style{Width: core.Pt(12), Height: core.Pt(34), CornerRadius: 4, Background: core.RGB(def.skirtHex)}},
										core.View{Style: core.Style{Width: core.Pt(12), Height: core.Pt(34), CornerRadius: 4, Background: core.RGB(def.cloakHex)}},
									},
								},
								core.View{
									Style: core.Style{FlexGrow: 1, Gap: 2},
									Children: []core.Node{
										core.Text{
											Content: fmt.Sprintf("%s  [%s]", def.name, def.tag),
											Style:   core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold},
										},
										core.Text{
											Content: def.desc,
											Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
										},
									},
								},
								base.Button{
									TestID: fmt.Sprintf("shop-outfit-buy-%d", idx),
									OnPress: func(core.PressEvent) {
										a.equipOrUnlockOutfit(idx)
									},
									StyleFunc: func() core.Style {
										ap := a.lobbyAppearance.Get().Normalize()
										transmog := ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
										unlocked := a.unlockedOutfitsMask()&(1<<idx) != 0
										bg := aeGold
										if transmog && ap.OutfitColor == idx {
											bg = aeCreamPillBg
										} else if unlocked {
											bg = aeNavy
										}
										return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(7, 16)}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												ap := a.lobbyAppearance.Get().Normalize()
												transmog := ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
												if transmog && ap.OutfitColor == idx {
													return "已幻化"
												}
												if a.unlockedOutfitsMask()&(1<<idx) != 0 {
													return "立即幻化"
												}
												return fmt.Sprintf("✦ %d 解锁", def.crystalCost)
											},
											StyleFunc: func() core.Style {
												ap := a.lobbyAppearance.Get().Normalize()
												transmog := ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
												unlocked := a.unlockedOutfitsMask()&(1<<idx) != 0
												col := aeGoldBtnText
												if transmog && ap.OutfitColor == idx {
													col = aeTextMutedOnCr
												} else if unlocked {
													col = aeNavyIvory
												}
												return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
							},
						})
					}
					return core.Scroll{
						Style: core.Style{MaxHeight: core.Pt(360)},
						Children: []core.Node{
							core.View{Style: core.Style{Gap: 8}, Children: outfitRows},
						},
					}
				},
			},
			// Tab 3: Featured Crystal Mall Bundles & Gift Code Redemption
			core.Show{
				When: func() bool { return a.shopTab.Get() == 3 },
				Then: func(*core.Scope) core.Node {
					return core.Dynamic(func(*core.Scope) core.Node {
						_ = a.profileSig.Get()
						crystals := a.crystals.Get()
						ops := a.liveOpsView()
						var boughtMask uint16
						var giftMask uint8
						if ops != nil {
							boughtMask = ops.MallBoughtMask
							giftMask = ops.GiftRedeemedMask
						}
						packRows := make([]core.Node, 0, 3)
						for rowIdx := 0; rowIdx < len(progression.MallPackCatalog); rowIdx += 2 {
							pair := make([]core.Node, 0, 2)
							for j := rowIdx; j < rowIdx+2 && j < len(progression.MallPackCatalog); j++ {
								idx := j
								pk := progression.MallPackCatalog[j]
								bought := boughtMask&(1<<uint(idx)) != 0
								btnBg := aeGold
								btnCol := aeGoldBtnText
								btnLabel := fmt.Sprintf("✦ %d 购买", pk.CrystalCost)
								if bought {
									btnBg = aeCreamPillBg
									btnCol = aeTextMutedOnCr
									btnLabel = "已限购"
								} else if crystals < pk.CrystalCost {
									btnBg = aeCreamAlt
									btnCol = aeTextMutedOnCr
								}
								pair = append(pair, core.View{
									Style: core.Style{
										FlexGrow:     1,
										FlexBasis:    core.Pt(0),
										Background:   aeCreamCard,
										BorderWidth:  1,
										BorderColor:  aeCreamBorder,
										CornerRadius: 12,
										Padding:      core.Symmetric(8, 11),
										Gap:          5,
									},
									Children: []core.Node{
										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
											Children: []core.Node{
												core.Text{Content: pk.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
												core.View{
													Style: core.Style{Background: core.RGB(pk.ColorRGB), CornerRadius: 999, Padding: core.Symmetric(1, 7)},
													Children: []core.Node{
														core.Text{Content: pk.Tag, Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold}},
													},
												},
											},
										},
										core.Text{Content: pk.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
											Children: []core.Node{
												core.Text{Content: "每角色限购 1 次", Style: core.Style{Color: core.RGB(0x0f766e), FontSize: 10, FontWeight: core.FontWeightBold}},
												base.Button{
													TestID:  fmt.Sprintf("mall-pack-buy-%d", idx),
													OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActMallBuyPackBase + uint8(idx)) },
													Style:   core.Style{Background: btnBg, CornerRadius: 999, Padding: core.Symmetric(4, 11)},
													Children: []core.Node{
														core.Text{Content: btnLabel, Style: core.Style{Color: btnCol, FontSize: 11, FontWeight: core.FontWeightBold}},
													},
												},
											},
										},
									},
								})
							}
							packRows = append(packRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
						}

						giftPills := make([]core.Node, 0, len(progression.GiftCodeCatalog)+1)
						for i, gc := range progression.GiftCodeCatalog {
							idx := i
							redeemed := giftMask&(1<<uint(idx)) != 0
							bg := aeNavy
							col := aeNavyIvory
							lbl := gc.Code
							if redeemed {
								bg = aeCreamPillBg
								col = aeTextMutedOnCr
								lbl = gc.Code + " ✓"
							}
							giftPills = append(giftPills, base.Button{
								TestID:  fmt.Sprintf("mall-gift-%d", idx),
								OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActRedeemGiftBase + uint8(idx)) },
								Style:   core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
								Children: []core.Node{
									core.Text{Content: lbl, Style: core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							})
						}
						giftPills = append(giftPills, base.Button{
							TestID: "mall-open-ops",
							OnPress: func(core.PressEvent) {
								a.closeAllModals()
								a.opsOpen.Set(true)
							},
							Style: core.Style{Background: core.RGB(0x0f766e), CornerRadius: 999, Padding: core.Symmetric(4, 10)},
							Children: []core.Node{
								core.Text{Content: "运营公告 (F8)", Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
							},
						})

						return core.Scroll{
							Style: core.Style{MaxHeight: core.Pt(360)},
							Children: []core.Node{
								core.View{
									Style: core.Style{Gap: 8},
									Children: append(
										packRows,
										core.View{
											Style: core.Style{
												Background:   aeCreamAlt,
												BorderWidth:  1,
												BorderColor:  aeCreamBorder,
												CornerRadius: 11,
												Padding:      core.Symmetric(7, 10),
												Gap:          5,
											},
											Children: []core.Node{
												core.Text{Content: "官方福利礼包码（点击一键兑换）", Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
												core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: giftPills},
											},
										},
									),
								},
							},
						}
					})
				},
			},
		},
	}

	return a.creamPanelWindow(
		"shop", "shop-modal", "shop-titlebar", "shop-close",
		"商城与祈愿",
		func() string {
			return fmt.Sprintf("星辉结晶 %d · 金币 %d · 每次祈愿消耗 160 枚", a.crystals.Get(), a.totalGold())
		},
		[]creamTabSpec{
			{testID: "shop-tab-0", label: "商店", active: func() bool { return a.shopTab.Get() == 0 }, onTap: func() { a.shopTab.Set(0) }},
			{testID: "shop-tab-1", label: "祈愿", active: func() bool { return a.shopTab.Get() == 1 }, onTap: func() { a.shopTab.Set(1) }},
			{testID: "shop-tab-2", label: "外观时装", active: func() bool { return a.shopTab.Get() == 2 }, onTap: func() { a.shopTab.Set(2) }},
			{testID: "shop-tab-3", label: "特惠礼包", active: func() bool { return a.shopTab.Get() == 3 }, onTap: func() { a.shopTab.Set(3) }},
		},
		740, 500, core.Point{},
		func() { a.shopOpen.Set(false) },
		body,
	)
}
