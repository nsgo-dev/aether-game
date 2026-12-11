package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func realmAccentColor(realm string) (bg, border, fg core.Color) {
	switch realm {
	case "风鸣群岛":
		return core.RGB(0xe0f2fe), core.RGB(0x0284c7), core.RGB(0x075985)
	case "龙脊雪域":
		return core.RGB(0xecfeff), core.RGB(0x0891b2), core.RGB(0x155e75)
	case "星陨之巅":
		return core.RGB(0xf3e8ff), core.RGB(0x7c3aed), core.RGB(0x5b21b6)
	case "翡翠圣域":
		return core.RGB(0xdcfce7), core.RGB(0x16a34a), core.RGB(0x166534)
	default:
		return aeCreamSelBg, aeGoldBorder, aeGoldDarkText
	}
}

func listingRoleCounts(l progression.CrossRealmListingDef) (tanks, healers, dps int) {
	for _, m := range l.Members {
		switch m.Class % 3 {
		case 0:
			tanks++
		case 1:
			healers++
		default:
			dps++
		}
	}
	return tanks, healers, dps
}

// crossRealmTabView renders Tab 2 of the Matchmaking Hub: Cross-Realm Premade Group
// Finder & Recruitment Board across all 5 connected realms.
func (a *clientApp) crossRealmTabView() core.Node {
	catLabels := [4]string{"全部队伍", "五人地下城", "史诗 M+", "十人团本"}
	catPills := make([]core.Node, len(catLabels))
	for i, lbl := range catLabels {
		idx := i
		label := lbl
		catPills[i] = base.Button{
			TestID:  fmt.Sprintf("xr-cat-%d", idx),
			OnPress: func(core.PressEvent) { a.xrealmCatFilter.Set(idx) },
			StyleFunc: func() core.Style {
				sel := a.xrealmCatFilter.Get() == idx
				bg := aeCreamCard
				bdr := aeCreamBorder
				if sel {
					bg = aeNavy
					bdr = aeNavy
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  bdr,
					CornerRadius: 999,
					Padding:      core.Symmetric(4, 12),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.xrealmCatFilter.Get() == idx {
							col = aeNavyIvory
						}
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	listingCards := make([]core.Node, len(progression.CrossRealmListings))
	for i, l := range progression.CrossRealmListings {
		idx := i
		item := l
		rBg, rBdr, rFg := realmAccentColor(item.Realm)
		tanks, healers, dps := listingRoleCounts(item)
		capSize := 5
		if item.IsRaid {
			capSize = 10
		}
		diffTag := dungeonDifficultyLabel(item.TargetDiff)
		if item.TargetDiff == data.DiffMythicPlus && item.KeyLevel >= progression.MinKeystoneLevel {
			diffTag = fmt.Sprintf("史诗 M+%d", item.KeyLevel)
		}
		diffAccent := core.RGB(data.DifficultyByID(item.TargetDiff).AccentRGB)
		pingCol := core.RGB(0x15803d)
		if item.PingMs >= 32 {
			pingCol = core.RGB(0xb45309)
		}

		listingCards[i] = core.Show{
			When: func() bool {
				f := a.xrealmCatFilter.Get()
				if f == 0 {
					return true
				}
				return int(item.Category)+1 == f
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("xr-listing-%d", idx),
					StyleFunc: func() core.Style {
						joined := false
						if pv := a.activeParty(); pv != nil && pv.Name == item.Title {
							joined = true
						}
						bg := aeCreamCard
						bdr := aeCreamBorder
						bw := core.Points(1)
						if joined {
							bg = core.RGB(0xf0fdf4)
							bdr = core.RGB(0x16a34a)
							bw = 1.5
						}
						return core.Style{
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Background:     bg,
							BorderWidth:    bw,
							BorderColor:    bdr,
							CornerRadius:   12,
							Padding:        core.Symmetric(8, 12),
							Gap:            10,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 3},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.Text{
											Content: item.Title,
											Style:   core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
										},
										core.View{
											Style: core.Style{
												Background:   rBg,
												BorderWidth:  1,
												BorderColor:  rBdr,
												CornerRadius: 999,
												Padding:      core.Symmetric(1, 7),
											},
											Children: []core.Node{
												core.Text{Content: item.Realm, Style: core.Style{Color: rFg, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
										core.View{
											Style: core.Style{
												Background:   aeCreamSelBg,
												BorderWidth:  1,
												BorderColor:  diffAccent,
												CornerRadius: 999,
												Padding:      core.Symmetric(1, 7),
											},
											Children: []core.Node{
												core.Text{Content: diffTag, Style: core.Style{Color: diffAccent, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{
											Content: fmt.Sprintf("%dms", item.PingMs),
											Style:   core.Style{Color: pingCol, FontSize: 10, FontWeight: core.FontWeightBold},
										},
									},
								},
								core.Text{
									Content: item.Desc,
									Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
								},
								core.Text{
									Content: fmt.Sprintf("队长：%s-%s · 目标：%s · 人数 %d/%d（%d坦 %d奶 %d攻）· 分配：%s",
										item.Leader, item.Realm, dungeonWingShortName(item.TargetWing),
										len(item.Members), capSize, tanks, healers, dps, zhPartyLootMode(item.LootMode)),
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
								},
							},
						},
						base.Button{
							TestID: fmt.Sprintf("xr-join-%d", idx),
							OnPress: func(core.PressEvent) {
								a.sendPartyCmd(protocol.PartyActJoinXRealm0 + uint8(idx))
							},
							StyleFunc: func() core.Style {
								joined := false
								if pv := a.activeParty(); pv != nil && pv.Name == item.Title {
									joined = true
								}
								bg := aeNavy
								bdr := aeNavy
								if joined {
									bg = core.RGB(0x15803d)
									bdr = core.RGB(0x166534)
								}
								return core.Style{
									Background:   bg,
									BorderWidth:  1,
									BorderColor:  bdr,
									CornerRadius: 999,
									Padding:      core.Symmetric(6, 13),
								}
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										if pv := a.activeParty(); pv != nil && pv.Name == item.Title {
											return "已在队 ✓"
										}
										return "跨服入队"
									},
									Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				}
			},
		}
	}

	return core.View{
		TestID: "lfg-xrealm-view",
		Style:  core.Style{Gap: 8},
		Children: []core.Node{
			// Top Cross-Realm Squad Control Bar
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     aeCreamAlt,
					BorderWidth:    1.2,
					BorderColor:    aeGoldBorder,
					CornerRadius:   12,
					Padding:        core.Symmetric(7, 12),
					Gap:            8,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 2},
						Children: []core.Node{
							core.Text{
								TestID: "xr-status-text",
								ContentFunc: func() string {
									pv := a.activeParty()
									if pv == nil {
										return fmt.Sprintf("本服：%s · 未组队（选择下方跨服队伍入队，或发布跨服招募）", progression.LocalRealmName)
									}
									capSize := 5
									kind := "5人队"
									if pv.IsRaid {
										capSize = 10
										kind = "10人团"
									}
									xTag := "[本服]"
									if pv.CrossRealm {
										xTag = "[跨服]"
									}
									listTag := ""
									if pv.ListedCrossRealm {
										listTag = " · 跨服招募中"
									}
									return fmt.Sprintf("%s %s · %s %d/%d · %s[%s]%s",
										xTag, pv.Name, kind, len(pv.Members)+1, capSize,
										dungeonWingShortName(pv.TargetWing), dungeonDifficultyLabel(pv.TargetDiff), listTag)
								},
								Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
							},
							core.Text{
								Content: "支持聊天框输入 /invite 玩家名-服务器 直接跨服邀请 · 5 大战区实时互通",
								Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 9.5},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							base.Button{
								TestID:  "xr-toggle-list-btn",
								OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActToggleXList) },
								StyleFunc: func() core.Style {
									listed := false
									if pv := a.activeParty(); pv != nil && pv.ListedCrossRealm {
										listed = true
									}
									bg := aeCreamCard
									bdr := aeGoldBorder
									if listed {
										bg = core.RGB(0x15803d)
										bdr = core.RGB(0x166534)
									}
									return core.Style{
										Background:   bg,
										BorderWidth:  1,
										BorderColor:  bdr,
										CornerRadius: 999,
										Padding:      core.Symmetric(6, 11),
									}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if pv := a.activeParty(); pv != nil && pv.ListedCrossRealm {
												return "取消招募"
											}
											return "发布跨服招募"
										},
										StyleFunc: func() core.Style {
											col := aeNavy
											if pv := a.activeParty(); pv != nil && pv.ListedCrossRealm {
												col = core.RGB(0xffffff)
											}
											return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
										},
									},
								},
							},
							base.Button{
								TestID:  "xr-autofill-btn",
								OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActXRealmFill) },
								Style: core.Style{
									Background:   aeNavy,
									BorderWidth:  1,
									BorderColor:  aeNavy,
									CornerRadius: 999,
									Padding:      core.Symmetric(6, 11),
								},
								Children: []core.Node{
									core.Text{Content: "跨服补员", Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "xr-toggle-raid-btn",
								OnPress: func(core.PressEvent) { a.sendPartyCmd(protocol.PartyActToggleRaid) },
								Style: core.Style{
									Background:   aeCreamPillBg,
									BorderWidth:  1,
									BorderColor:  aeCreamBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(6, 11),
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if pv := a.activeParty(); pv != nil && pv.IsRaid {
												return "转5人队"
											}
											return "转10人团"
										},
										Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
									},
								},
							},
							base.Button{
								TestID: "xr-launch-btn",
								OnPress: func(core.PressEvent) {
									a.victoryDismissed.Set(false)
									a.closeAllModals()
									a.sendPartyCmd(protocol.PartyActLaunch)
								},
								Style: core.Style{
									Background:   aeGold,
									BorderWidth:  1.1,
									BorderColor:  aeGoldBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(6, 12),
								},
								Children: []core.Node{
									core.Text{Content: "立即发车", Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
			// Category Filter Bar + Connected Realms Tag
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: catPills,
					},
					core.Text{
						Content: "互联战区：晨曦之境 · 风鸣群岛 · 龙脊雪域 · 星陨之巅 · 翡翠圣域",
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
					},
				},
			},
			// Scrollable Cross-Realm Premade Group Directory
			core.Scroll{
				TestID: "xr-listing-scroll",
				Style:  core.Style{Height: core.Pt(315)},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Gap: 7},
						Children: listingCards,
					},
				},
			},
		},
	}
}
