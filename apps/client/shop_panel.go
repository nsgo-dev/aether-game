package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type gachaPull struct {
	stars int
	name  string
}

type gachaState struct {
	pity5 int
	pity4 int
	last  []gachaPull
	rng   uint64
}

func (g *gachaState) nextFloat() float64 {
	if g.rng == 0 {
		g.rng = 0x9e3779b97f4a7c15
	}
	// SplitMix64 deterministic PRNG (fast, zero allocations)
	g.rng += 0x9e3779b97f4a7c15
	z := g.rng
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z = z ^ (z >> 31)
	return float64(z>>11) / float64(uint64(1)<<53)
}

var (
	gachaPool5RateUp = []string{"艾瑟琳 · 潮汐之心"}
	gachaPool5Std    = []string{"岚雀 · 疾风游侠", "铁砧 · 岩心壁垒", "星穹裁决之刃"}
	gachaPool4       = []string{"鸣弦 · 织风者", "白芷 · 潮音祭司", "绯音 · 炎爆法师", "晨曦审判者之锤", "潮汐守护者肩甲", "霜晶指环"}
	gachaPool3       = []string{"琥珀铁剑", "学徒法杖", "旅者短弓", "风鸣羽披风", "星尘矿石 ×5", "强效治疗药水 ×3"}
)

func (a *clientApp) doGachaPull(count int) {
	cost := 160 * count
	cur := a.crystals.Get()
	if cur < cost {
		a.gachaMsg.Set(fmt.Sprintf("星辉结晶不足（需 %d，当前 %d）· 可在邮箱领取补偿或通过成就获取", cost, cur))
		return
	}
	a.crystals.Set(cur - cost)
	out := make([]gachaPull, 0, count)
	gotFive := ""
	for range count {
		a.gacha.pity5++
		a.gacha.pity4++
		a.achPulls++
		p5 := 0.006
		if a.gacha.pity5 >= 74 {
			p5 += float64(a.gacha.pity5-73) * 0.06
		}
		r := a.gacha.nextFloat()
		var res gachaPull
		if r < p5 || a.gacha.pity5 >= 90 {
			if a.gacha.nextFloat() < 0.5 {
				res = gachaPull{stars: 5, name: gachaPool5RateUp[0]}
			} else {
				idx := int(a.gacha.nextFloat()*float64(len(gachaPool5Std))) % len(gachaPool5Std)
				res = gachaPull{stars: 5, name: gachaPool5Std[idx]}
			}
			a.gacha.pity5 = 0
			a.gacha.pity4 = 0
			gotFive = res.name
		} else if r < p5+0.051 || a.gacha.pity4 >= 10 {
			idx := int(a.gacha.nextFloat()*float64(len(gachaPool4))) % len(gachaPool4)
			res = gachaPull{stars: 4, name: gachaPool4[idx]}
			a.gacha.pity4 = 0
		} else {
			idx := int(a.gacha.nextFloat()*float64(len(gachaPool3))) % len(gachaPool3)
			res = gachaPull{stars: 3, name: gachaPool3[idx]}
		}
		out = append(out, res)
	}
	a.gacha.last = out
	a.gachaVer.Set(a.gachaVer.Get() + 1)
	if gotFive != "" {
		a.gachaMsg.Set("金光降临！获得 5★【" + gotFive + "】")
		a.appendLocalSystemChat("星辉祈愿出金！获得 5★【" + gotFive + "】")
	} else {
		a.gachaMsg.Set(fmt.Sprintf("已完成 %d 连祈愿 · 距 5★ 保底还有 %d 抽", count, 90-a.gacha.pity5))
	}
	a.checkAchievements()
}

func (a *clientApp) shopModal() core.Node {
	items := a.bundle.Shop.Items
	rows := make([]core.Node, len(items))
	for i, entry := range items {
		idx := i
		se := entry
		rar, border, bg := zhItemRarity(a.bundle, se.Item)
		rows[i] = core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     bg,
				BorderWidth:    1.2,
				BorderColor:    border,
				CornerRadius:   6,
				Padding:        core.Symmetric(9, 12),
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%s  [%s]", zhItemByID(a.bundle, se.Item), rar),
							Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 12.5, FontWeight: core.FontWeightBold},
						},
						core.Text{
							Content: zhItemDesc(a.bundle, se.Item),
							Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10.5},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("shop-buy-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBuyItem, Arg: uint8(idx)})
						}
					},
					StyleFunc: func() core.Style {
						prof := a.profileSig.Get()
						can := prof != nil && int(prof.Gold) >= se.Price
						btnBg := core.RGBA(0x334155, 0.72)
						if can {
							btnBg = core.RGB(0xd97706)
						}
						return core.Style{Background: btnBg, CornerRadius: 4, Padding: core.Symmetric(6, 12)}
					},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%d 金币购买", se.Price),
							Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	tabBtn := func(idx int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("shop-tab-%d", idx),
			OnPress: func(core.PressEvent) {
				a.shopTab.Set(idx)
			},
			StyleFunc: func() core.Style {
				active := a.shopTab.Get() == idx
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(5, 14),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if a.shopTab.Get() == idx {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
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
						bg := core.RGB(0x172554)
						border := core.RGB(0x60a5fa)
						if idx < len(a.gacha.last) {
							switch a.gacha.last[idx].stars {
							case 5:
								bg = core.RGB(0x451a03)
								border = core.RGB(0xfacc15)
							case 4:
								bg = core.RGB(0x2e1065)
								border = core.RGB(0xc084fc)
							}
						}
						return core.Style{
							Width:          core.Pt(118),
							Height:         core.Pt(64),
							Background:     bg,
							BorderWidth:    1.4,
							BorderColor:    border,
							CornerRadius:   5,
							Padding:        core.Symmetric(6, 7),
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
								col := core.RGB(0x93c5fd)
								if idx < len(a.gacha.last) {
									switch a.gacha.last[idx].stars {
									case 5:
										col = core.RGB(0xfde047)
									case 4:
										col = core.RGB(0xd8b4fe)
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
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 10.5, FontWeight: core.FontWeightSemibold, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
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

	return base.FloatingWindow{
		ID:            "shop",
		TestID:        "shop-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.shopOpen.Set(false) },
		InitialOffset: a.dockLeftOffset(650, 490, 24, 68),
		DefaultSize:   core.Size{Width: 650, Height: 490},
		Style: core.Style{
			Width:        core.Pt(650),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 11},
				Children: []core.Node{
					core.View{
						TestID:        "shop-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
								Children: []core.Node{
									core.Text{Content: "行商与星辉祈愿", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 16, FontWeight: core.FontWeightBold}},
									core.Text{
										TestID: "shop-gold",
										ContentFunc: func() string {
											return fmt.Sprintf("金币：%d  ·  星辉结晶：%d", a.totalGold(), a.crystals.Get())
										},
										Style: core.Style{Color: core.RGB(0xfde047), FontSize: 11.5, FontWeight: core.FontWeightBold},
									},
								},
							},
							base.Button{
								TestID: "shop-close",
								OnPress: func(core.PressEvent) {
									a.shopOpen.Set(false)
								},
								Style: core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(4, 10)},
								Children: []core.Node{
									core.Text{Content: "关闭", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							tabBtn(0, "补给商店"),
							tabBtn(1, "星辉祈愿"),
						},
					},
					core.Show{
						When: func() bool { return a.shopTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style:    core.Style{Gap: 8},
								Children: rows,
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 10},
								Children: []core.Node{
									// Featured Wish Banner + Pity Counter
									core.View{
										Style: core.Style{
											Direction:    core.Row,
											Background:   core.RGB(0x121530),
											BorderWidth:  1.2,
											BorderColor:  core.RGB(0xd9a74a),
											CornerRadius: 6,
											Padding:      core.All(12),
											Gap:          14,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{FlexGrow: 1, Gap: 5},
												Children: []core.Node{
													core.Text{Content: "限定祈愿 · 潮汐之歌", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 15, FontWeight: core.FontWeightBold}},
													core.Text{Content: "限定 5★「艾瑟琳 · 潮汐之心」概率 UP · 10 连必出 4★，90 抽必出 5★（74 抽起软保底递增）", Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11}},
													core.View{
														Style: core.Style{Direction: core.Row, Gap: 8, Padding: core.Edges{Top: 4}},
														Children: []core.Node{
															base.Button{
																TestID:  "gacha-pull-1",
																OnPress: func(core.PressEvent) { a.doGachaPull(1) },
																Style:   core.Style{Background: core.RGB(0x1e1a33), BorderWidth: 1, BorderColor: core.RGB(0x6e54b5), CornerRadius: 4, Padding: core.Symmetric(7, 14)},
																Children: []core.Node{
																	core.Text{Content: "祈愿 ×1（160 结晶）", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11.5, FontWeight: core.FontWeightBold}},
																},
															},
															base.Button{
																TestID:  "gacha-pull-10",
																OnPress: func(core.PressEvent) { a.doGachaPull(10) },
																Style:   core.Style{Background: core.RGB(0xd97706), BorderWidth: 1.2, BorderColor: core.RGB(0xfde047), CornerRadius: 4, Padding: core.Symmetric(7, 16)},
																Children: []core.Node{
																	core.Text{Content: "十连祈愿（1600 结晶）", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold}},
																},
															},
														},
													},
												},
											},
											core.View{
												Style: core.Style{
													Width:        core.Pt(176),
													Background:   core.RGB(0x0b0a14),
													BorderWidth:  1,
													BorderColor:  core.RGB(0x3a3054),
													CornerRadius: 5,
													Padding:      core.All(9),
													Gap:          6,
												},
												Children: []core.Node{
													core.Text{Content: "保底进度", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 11.5, FontWeight: core.FontWeightBold}},
													core.Text{
														TestID: "gacha-pity-text",
														ContentFunc: func() string {
															_ = a.gachaVer.Get()
															return fmt.Sprintf("5★ 保底：%d / 90", a.gacha.pity5)
														},
														Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11},
													},
													core.View{
														Style: core.Style{Height: core.Pt(7), Background: core.RGB(0x1e293b), CornerRadius: 3, Overflow: core.Hidden},
														Children: []core.Node{
															core.View{
																StyleFunc: func() core.Style {
																	_ = a.gachaVer.Get()
																	return core.Style{Width: core.Pct(float32(a.gacha.pity5) / 90.0 * 100), Height: core.Pt(7), Background: core.RGB(0xfacc15)}
																},
															},
														},
													},
													core.Text{
														ContentFunc: func() string {
															_ = a.gachaVer.Get()
															return fmt.Sprintf("4★ 保底：%d / 10", a.gacha.pity4)
														},
														Style: core.Style{Color: core.RGB(0xc084fc), FontSize: 10.5},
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
												Style:       core.Style{Color: core.RGB(0xfde047), FontSize: 11.5, FontWeight: core.FontWeightBold},
											}
										},
									},
									core.View{
										Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 7},
										Children: gachaCards,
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
