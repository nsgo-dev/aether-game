package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type auctionListing struct {
	name     string
	category string // 装备 / 材料 / 消耗品
	rarity   string // 普通 / 优秀 / 稀有 / 史诗 / 传说
	ilvl     int
	qty      int
	price    int
	timeLeft string
	iconArt  string
}

func defaultAuctionListings() []auctionListing {
	return []auctionListing{
		{name: "潮汐守护者护手", category: "装备", rarity: "史诗", ilvl: 488, qty: 1, price: 320, timeLeft: "12 小时", iconArt: "gear_hands.jpg"},
		{name: "星落碎片饰品", category: "装备", rarity: "传说", ilvl: 496, qty: 1, price: 680, timeLeft: "2 天", iconArt: "gear_trinket1.jpg"},
		{name: "霜晶暴击指环", category: "装备", rarity: "史诗", ilvl: 484, qty: 1, price: 260, timeLeft: "1 天", iconArt: "gear_ring1.jpg"},
		{name: "风鸣羽披风", category: "装备", rarity: "稀有", ilvl: 470, qty: 1, price: 140, timeLeft: "18 小时", iconArt: "gear_cloak.jpg"},
		{name: "星辉强化碎片", category: "材料", rarity: "稀有", ilvl: 0, qty: 5, price: 75, timeLeft: "6 小时", iconArt: "icon_shard.jpg"},
		{name: "强效生命药水", category: "消耗品", rarity: "优秀", ilvl: 0, qty: 5, price: 40, timeLeft: "1 天", iconArt: "icon_potion_hp.jpg"},
		{name: "强效法力药水", category: "消耗品", rarity: "优秀", ilvl: 0, qty: 5, price: 40, timeLeft: "1 天", iconArt: "icon_potion_mp.jpg"},
		{name: "晨曦审判者巨剑", category: "装备", rarity: "史诗", ilvl: 489, qty: 1, price: 420, timeLeft: "8 小时", iconArt: "icon_weapon.jpg"},
	}
}

func (a *clientApp) filteredAuctions() []int {
	cat := a.auctionCat.Get()
	q := strings.ToLower(strings.TrimSpace(a.auctionQuery.Get()))
	out := make([]int, 0, len(a.auctions))
	for i, it := range a.auctions {
		if cat != "全部" && it.category != cat {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(it.name), q) {
			continue
		}
		out = append(out, i)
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
					Padding:      core.Symmetric(7, 15),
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
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	rowSlot := func(visIdx int) core.Node {
		return core.Show{
			When: func() bool {
				_ = a.auctionVer.Get()
				return visIdx < len(a.filteredAuctions())
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("auction-row-%d", visIdx),
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   12,
						Padding:        core.Symmetric(8, 12),
						Gap:            10,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, FlexGrow: 1},
							Children: []core.Node{
								core.Image{
									SourceFunc: func() core.ImageSource {
										_ = a.auctionVer.Get()
										ids := a.filteredAuctions()
										if visIdx >= len(ids) {
											return core.ImageSource{}
										}
										return artImageSource(a.auctions[ids[visIdx]].iconArt)
									},
									Style: core.Style{Width: core.Pt(36), Height: core.Pt(36), CornerRadius: 8, BorderWidth: 1.5, BorderColor: aeGoldBorder},
								},
								core.View{
									Style: core.Style{Gap: 2},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												_ = a.auctionVer.Get()
												ids := a.filteredAuctions()
												if visIdx >= len(ids) {
													return ""
												}
												it := a.auctions[ids[visIdx]]
												if it.qty > 1 {
													return fmt.Sprintf("%s ×%d", it.name, it.qty)
												}
												return it.name
											},
											StyleFunc: func() core.Style {
												_ = a.auctionVer.Get()
												ids := a.filteredAuctions()
												col := aeNavy
												if visIdx < len(ids) {
													col = creamRarityColor(a.auctions[ids[visIdx]].rarity)
												}
												return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
											},
										},
										core.Text{
											ContentFunc: func() string {
												_ = a.auctionVer.Get()
												ids := a.filteredAuctions()
												if visIdx >= len(ids) {
													return ""
												}
												it := a.auctions[ids[visIdx]]
												if it.ilvl > 0 {
													return fmt.Sprintf("%s · %s · 装等 %d · 剩余 %s", it.rarity, it.category, it.ilvl, it.timeLeft)
												}
												return fmt.Sprintf("%s · %s · 剩余 %s", it.rarity, it.category, it.timeLeft)
											},
											Style: core.Style{Color: aeTextSubOnCr, FontSize: 11},
										},
									},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								_ = a.auctionVer.Get()
								ids := a.filteredAuctions()
								if visIdx >= len(ids) {
									return ""
								}
								return fmt.Sprintf("%d 金", a.auctions[ids[visIdx]].price)
							},
							Style: core.Style{Color: aeGoldDarkText, FontSize: 13, FontWeight: core.FontWeightBold},
						},
						base.Button{
							TestID: fmt.Sprintf("auction-buy-%d", visIdx),
							OnPress: func(core.PressEvent) {
								ids := a.filteredAuctions()
								if visIdx >= len(ids) {
									return
								}
								realIdx := ids[visIdx]
								it := a.auctions[realIdx]
								if a.totalGold() < it.price {
									a.auctionMsg.Set(fmt.Sprintf("金币不足（需 %d 金，当前持有 %d 金）", it.price, a.totalGold()))
									return
								}
								a.bonusGold -= it.price
								a.auctions = append(a.auctions[:realIdx], a.auctions[realIdx+1:]...)
								a.auctionVer.Set(a.auctionVer.Get() + 1)
								a.auctionMsg.Set(fmt.Sprintf("购买成功：%s ×%d，已放入行囊", it.name, it.qty))
								a.appendLocalSystemChat(fmt.Sprintf("拍卖行成交：以 %d 金拍得【%s】×%d", it.price, it.name, it.qty))
								a.checkAchievements()
							},
							StyleFunc: func() core.Style {
								_ = a.auctionVer.Get()
								ids := a.filteredAuctions()
								bg := aeCreamPillBg
								if visIdx < len(ids) && a.totalGold() >= a.auctions[ids[visIdx]].price {
									bg = aeNavy
								}
								return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 15)}
							},
							Children: []core.Node{
								core.Text{
									Content: "一口价",
									StyleFunc: func() core.Style {
										_ = a.auctionVer.Get()
										ids := a.filteredAuctions()
										col := aeTextSubOnCr
										if visIdx < len(ids) && a.totalGold() >= a.auctions[ids[visIdx]].price {
											col = aeNavyIvory
										}
										return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	rows := make([]core.Node, 8)
	for i := range 8 {
		rows[i] = rowSlot(i)
	}

	body := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter},
				Children: []core.Node{
					base.Input{
						TestID:      "auction-search",
						Placeholder: "搜索物品名称",
						Value:       func() string { return a.auctionQuery.Get() },
						OnChange:    func(v string) { a.auctionQuery.Set(v) },
						Style: core.Style{
							FlexGrow:     1,
							Height:       core.Pt(38),
							Background:   aeCreamCard,
							BorderWidth:  1,
							BorderColor:  aeCreamInputBdr,
							CornerRadius: 999,
							Color:        aeNavy,
							FontSize:     12.5,
							Padding:      core.Symmetric(0, 15),
						},
					},
					catBtn("全部"),
					catBtn("装备"),
					catBtn("材料"),
					catBtn("消耗品"),
				},
			},
			core.Show{
				When: func() bool { return a.auctionMsg.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.Text{
						TestID:      "auction-msg",
						ContentFunc: func() string { return a.auctionMsg.Get() },
						Style:       core.Style{Color: core.RGB(0x2f7d4f), FontSize: 12, FontWeight: core.FontWeightBold},
					}
				},
			},
			core.Scroll{
				Style: core.Style{MaxHeight: core.Pt(330)},
				Children: []core.Node{
					core.View{Style: core.Style{Gap: 7}, Children: rows},
				},
			},
		},
	}

	return a.creamPanelWindow(
		"auction", "auction-modal", "auction-titlebar", "auction-close",
		"拍卖行",
		func() string {
			_ = a.auctionVer.Get()
			return fmt.Sprintf("持有 %d 金 · 成交收取 5%% 手续费", a.totalGold())
		},
		nil,
		740, 490, core.Point{},
		func() { a.auctionOpen.Set(false) },
		body,
	)
}
