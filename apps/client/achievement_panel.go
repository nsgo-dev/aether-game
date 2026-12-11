package main

import (
	"fmt"
	"math/bits"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) activeAchView() *protocol.AchievementSystemView {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil
	}
	return prof.Achievements
}

// achStatus is the replicated state of the whole achievement catalog: the fixed AchievementSystemView covers the first protocol.MaxAchievements entries and the ExtTagAchievements profile field carries the full masks plus the progress of the rest.
type achStatus struct {
	completed, claimed uint64
	progress           [progression.AchievementCount]uint32
}

func (s achStatus) done(idx uint8) bool      { return s.completed&(1<<idx) != 0 }
func (s achStatus) claimedAt(idx uint8) bool { return s.claimed&(1<<idx) != 0 }
func (s achStatus) ready() int               { return bits.OnesCount64(s.completed &^ s.claimed) }

// achStatusOf merges prof's fixed achievement view with its ExtTagAchievements field; a server that does not send the field yields the fixed entries only.
func achStatusOf(prof *protocol.ProfileUpdate) achStatus {
	var s achStatus
	if prof == nil || prof.Achievements == nil {
		return s
	}
	ac := prof.Achievements
	s.completed, s.claimed = uint64(ac.CompletedMask), uint64(ac.ClaimedMask)
	copy(s.progress[:], ac.Progress[:])
	raw, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagAchievements)
	if !ok {
		return s
	}
	ext, err := protocol.DecodeAchievementExt(raw)
	if err != nil {
		return s
	}
	const all = uint64(1)<<progression.AchievementCount - 1
	s.completed, s.claimed = ext.Completed&all, ext.Claimed&all
	for idx, v := range ext.Progress {
		if int(idx) >= protocol.MaxAchievements && int(idx) < progression.AchievementCount {
			s.progress[idx] = v
		}
	}
	return s
}

func (a *clientApp) achStatus() achStatus { return achStatusOf(a.profileSig.Get()) }

func (a *clientApp) activeTitleDef() (progression.TitleDef, bool) {
	ac := a.activeAchView()
	if ac == nil || ac.ActiveTitle == 0 {
		return progression.TitleDef{}, false
	}
	return progression.TitleByID(ac.ActiveTitle)
}

func (a *clientApp) unclaimedAchievementCount() int {
	ac := a.activeAchView()
	if ac == nil {
		return 0
	}
	cnt := a.achStatus().ready()
	for b := range 4 {
		if ac.BiomePct[b] >= 50 && ac.ExploreClaimedMask&(1<<uint(b)) == 0 {
			cnt++
		}
		if ac.BiomePct[b] >= 100 && ac.ExploreClaimedMask&(1<<uint(b+4)) == 0 {
			cnt++
		}
	}
	return cnt
}

func (a *clientApp) sendAchCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAchievementAction, Arg: arg})
}

func formatDurationZh(sec uint32) string {
	if sec < 60 {
		return fmt.Sprintf("%d 秒", sec)
	}
	if sec < 3600 {
		return fmt.Sprintf("%d 分 %d 秒", sec/60, sec%60)
	}
	return fmt.Sprintf("%d 时 %d 分", sec/3600, (sec%3600)/60)
}

func formatBigNum(v uint64) string {
	if v >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(v)/1000000.0)
	}
	if v >= 10000 {
		return fmt.Sprintf("%.1f万", float64(v)/10000.0)
	}
	return fmt.Sprintf("%d", v)
}

func achCategoryColor(cat string) (bg, fg core.Color) {
	switch cat {
	case progression.AchCatCombat:
		return core.RGB(0xfee2e2), core.RGB(0x991b1b)
	case progression.AchCatExplore:
		return core.RGB(0xe0f2fe), core.RGB(0x075985)
	case progression.AchCatProfession:
		return core.RGB(0xfef3c7), core.RGB(0x92400e)
	case progression.AchCatCompanion:
		return core.RGB(0xd1fae5), core.RGB(0x065f46)
	case progression.AchCatCollection:
		return core.RGB(0xf3e8ff), core.RGB(0x6b21a8)
	case progression.AchCatDungeon:
		return core.RGB(0xede9fe), core.RGB(0x5b21b6)
	case progression.AchCatPvP:
		return core.RGB(0xffe4e6), core.RGB(0x9f1239)
	case progression.AchCatSocial:
		return core.RGB(0xfce7f3), core.RGB(0x9d174d)
	default:
		return aeCreamPillBg, aeNavy
	}
}

func (a *clientApp) achievementModal() core.Node {
	achCategories := []string{"全部", progression.AchCatGrowth, progression.AchCatCombat, progression.AchCatExplore, progression.AchCatDungeon, progression.AchCatPvP, progression.AchCatProfession, progression.AchCatSocial, progression.AchCatCompanion, progression.AchCatCollection}

	// ── Tab 0: Achievements Overview & Rewards ─────────────────────────────────
	summaryBanner := core.View{
		TestID: "ach-summary-banner",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1,
			BorderColor:    aeGoldBorder,
			CornerRadius:   12,
			Padding:        core.Symmetric(9, 13),
			Gap:            10,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, Gap: 4},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Background: aeNavy, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											pts := 0
											if ac := a.activeAchView(); ac != nil {
												pts = int(ac.TotalPoints)
											}
											rank, _ := progression.AchievementRank(pts)
											return rank
										},
										Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									ac := a.activeAchView()
									if ac == nil {
										return fmt.Sprintf("成就点数 0 · 已达成 0/%d", progression.AchievementCount)
									}
									done := bits.OnesCount64(a.achStatus().completed)
									_, next := progression.AchievementRank(int(ac.TotalPoints))
									return fmt.Sprintf("成就点数 %d / %d · 已达成 %d/%d", ac.TotalPoints, next, done, progression.AchievementCount)
								},
								Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.View{
						Style: core.Style{Width: core.Pct(100), Height: core.Pt(6), Background: aeCreamCard, CornerRadius: 3, Overflow: core.Hidden},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									pct := float32(0)
									if ac := a.activeAchView(); ac != nil {
										_, next := progression.AchievementRank(int(ac.TotalPoints))
										if next > 0 {
											pct = min(float32(100), float32(ac.TotalPoints)/float32(next)*100)
										}
									}
									return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: aeGoldBorder}
								},
							},
						},
					},
				},
			},
			base.Button{
				TestID:  "ach-claim-all",
				OnPress: func(core.PressEvent) { a.sendAchCmd(protocol.AchActClaimAll) },
				StyleFunc: func() core.Style {
					ready := a.achStatus().ready()
					bg := aeCreamPillBg
					if ready > 0 {
						bg = aeGold
					}
					return core.Style{
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  aeGoldBorder,
						CornerRadius: 999,
						Padding:      core.Symmetric(6, 14),
					}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							ready := a.achStatus().ready()
							if ready > 0 {
								return fmt.Sprintf("一键领取 (%d)", ready)
							}
							return "全部已领"
						},
						StyleFunc: func() core.Style {
							col := aeTextSubOnCr
							if a.achStatus().ready() > 0 {
								col = aeGoldBtnText
							}
							return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
						},
					},
				},
			},
		},
	}

	catPills := make([]core.Node, len(achCategories))
	for i, cat := range achCategories {
		idx := i
		label := cat
		catPills[i] = base.Button{
			TestID:  fmt.Sprintf("ach-cat-%d", idx),
			OnPress: func(core.PressEvent) { a.achCatFilter.Set(idx) },
			StyleFunc: func() core.Style {
				active := a.achCatFilter.Get() == idx
				bg := aeCreamCard
				bdr := aeCreamBorder
				if active {
					bg = aeNavy
					bdr = aeGoldBorder
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  bdr,
					CornerRadius: 999,
					Padding:      core.Symmetric(4, 11),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.achCatFilter.Get() == idx {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	achCards := make([]core.Node, 0, len(progression.AchievementCatalog))
	for i := range progression.AchievementCatalog {
		def := progression.AchievementCatalog[i]
		catBg, catFg := achCategoryColor(def.Category)
		rewardStr := progression.AchievementRewardText(def)
		achCards = append(achCards, core.Show{
			When: func() bool {
				fi := a.achCatFilter.Get()
				if fi <= 0 || fi >= len(achCategories) {
					return true
				}
				return def.Category == achCategories[fi]
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("ach-card-%d", def.Idx),
					StyleFunc: func() core.Style {
						st := a.achStatus()
						done, claimed := st.done(def.Idx), st.claimedAt(def.Idx)
						bdr := aeCreamBorder
						bg := aeCreamCard
						bw := core.Points(1)
						if done && !claimed {
							bdr = aeGoldBorder
							bg = core.RGB(0xfef9e7)
							bw = 1.6
						} else if claimed {
							bdr = core.RGB(0x86efac)
						}
						return core.Style{
							Width:        core.Pt(384),
							Background:   bg,
							BorderWidth:  bw,
							BorderColor:  bdr,
							CornerRadius: 11,
							Padding:      core.Symmetric(8, 10),
							Gap:          5,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, FlexGrow: 1},
									Children: []core.Node{
										core.Text{Content: def.Title, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
										core.View{
											Style: core.Style{Background: catBg, CornerRadius: 999, Padding: core.Symmetric(1, 6)},
											Children: []core.Node{
												core.Text{Content: def.Category, Style: core.Style{Color: catFg, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
									},
								},
								core.Text{
									Content: fmt.Sprintf("+%d 点", def.Points),
									Style:   core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightBold},
								},
							},
						},
						core.Text{Content: def.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
							Children: []core.Node{
								core.View{
									Style: core.Style{FlexGrow: 1, Height: core.Pt(6), Background: aeCreamAlt, CornerRadius: 3, Overflow: core.Hidden},
									Children: []core.Node{
										core.View{
											StyleFunc: func() core.Style {
												cur := a.achStatus().progress[def.Idx]
												pct := float32(0)
												if def.Target > 0 {
													pct = min(float32(100), float32(cur)/float32(def.Target)*100)
												}
												col := core.RGB(0x3b82f6)
												if cur >= def.Target {
													col = core.RGB(0x16a34a)
												}
												return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: col}
											},
										},
									},
								},
								core.Text{
									TestID: fmt.Sprintf("ach-progress-%d", def.Idx),
									ContentFunc: func() string {
										cur := a.achStatus().progress[def.Idx]
										if cur > def.Target {
											cur = def.Target
										}
										return fmt.Sprintf("%d/%d", cur, def.Target)
									},
									Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								core.Text{
									Content: rewardStr,
									Style:   core.Style{Color: aeGoldDarkText, FontSize: 10, FontWeight: core.FontWeightSemibold, FlexShrink: core.Shrink(1), NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
								},
								base.Button{
									TestID:  fmt.Sprintf("ach-claim-%d", def.Idx),
									OnPress: func(core.PressEvent) { a.sendAchCmd(protocol.AchActClaimBase + def.Idx) },
									StyleFunc: func() core.Style {
										st := a.achStatus()
										done, claimed := st.done(def.Idx), st.claimedAt(def.Idx)
										bg := aeCreamAlt
										if done && !claimed {
											bg = aeGold
										} else if claimed {
											bg = core.RGB(0xdcfce7)
										}
										return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(3, 10)}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												st := a.achStatus()
												done, claimed := st.done(def.Idx), st.claimedAt(def.Idx)
												if claimed {
													return "已领取"
												}
												if done {
													return "领取奖励"
												}
												return "进行中"
											},
											StyleFunc: func() core.Style {
												st := a.achStatus()
												done, claimed := st.done(def.Idx), st.claimedAt(def.Idx)
												col := aeTextSubOnCr
												if claimed {
													col = core.RGB(0x166534)
												} else if done {
													col = aeGoldBtnText
												}
												return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
							},
						},
					},
				}
			},
		})
	}

	tabAchievements := core.View{
		Style: core.Style{Gap: 8},
		Children: []core.Node{
			summaryBanner,
			core.View{
				Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6},
				Children: catPills,
			},
			core.Scroll{
				Style: core.Style{Height: core.Pt(355)},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
						Children: achCards,
					},
				},
			},
		},
	}

	// ── Tab 1: Prestige Titles ──────────────────────────────────────────────────
	titleBanner := core.View{
		TestID: "ach-title-banner",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeNavy,
			BorderWidth:    1.4,
			BorderColor:    aeGoldBorder,
			CornerRadius:   12,
			Padding:        core.Symmetric(10, 14),
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 2},
				Children: []core.Node{
					core.Text{
						TestID: "ach-active-title-preview",
						ContentFunc: func() string {
							name := a.activeHeroName()
							if td, ok := a.activeTitleDef(); ok {
								return fmt.Sprintf("「%s」 %s", td.Name, name)
							}
							return fmt.Sprintf("未佩戴称号 · %s", name)
						},
						StyleFunc: func() core.Style {
							col := aeIvory
							if td, ok := a.activeTitleDef(); ok {
								col = core.RGB(td.ColorRGB)
							}
							return core.Style{Color: col, FontSize: 14, FontWeight: core.FontWeightBold}
						},
					},
					core.Text{
						ContentFunc: func() string {
							ac := a.activeAchView()
							unlocked := 0
							if ac != nil {
								unlocked = bits.OnesCount16(ac.UnlockedTitleMask)
							}
							if td, ok := a.activeTitleDef(); ok {
								return fmt.Sprintf("当前称号属性：%s · 已解锁 %d/%d", td.BonusText, unlocked, len(progression.TitleCatalog))
							}
							return fmt.Sprintf("佩戴称号将生效被动属性并展示于头像框与头顶名牌 · 已解锁 %d/%d", unlocked, len(progression.TitleCatalog))
						},
						Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10.5},
					},
				},
			},
			base.Button{
				TestID:  "ach-title-unequip",
				OnPress: func(core.PressEvent) { a.sendAchCmd(protocol.AchActEquipTitleBase) },
				Style: core.Style{
					Background:   core.RGBA(0xffffff, 0.12),
					BorderWidth:  1,
					BorderColor:  core.RGBA(0xffffff, 0.25),
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 12),
				},
				Children: []core.Node{
					core.Text{Content: "卸下称号", Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
				},
			},
		},
	}

	titleCards := make([]core.Node, len(progression.TitleCatalog))
	for i := range progression.TitleCatalog {
		td := progression.TitleCatalog[i]
		titleCards[i] = core.View{
			TestID: fmt.Sprintf("ach-title-card-%d", td.ID),
			StyleFunc: func() core.Style {
				ac := a.activeAchView()
				active := ac != nil && ac.ActiveTitle == td.ID
				unlocked := ac != nil && ac.UnlockedTitleMask&(1<<(td.ID-1)) != 0
				bg := aeCreamCard
				bdr := aeCreamBorder
				bw := core.Points(1)
				if active {
					bg = core.RGB(0xfef9e7)
					bdr = aeGoldBorder
					bw = 1.6
				} else if unlocked {
					bdr = core.RGB(td.ColorRGB)
				}
				return core.Style{
					FlexGrow:       1,
					FlexBasis:      core.Pt(0),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    bdr,
					CornerRadius:   11,
					Padding:        core.Symmetric(8, 11),
					Gap:            8,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 3},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								core.View{
									Style: core.Style{Background: core.RGB(td.ColorRGB), CornerRadius: 6, Padding: core.Symmetric(2, 7)},
									Children: []core.Node{
										core.Text{Content: fmt.Sprintf("「%s」", td.Name), Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: td.SourceLabel, Style: core.Style{Color: aeTextSubOnCr, FontSize: 10}},
							},
						},
						core.Text{Content: "佩戴属性：" + td.BonusText, Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightSemibold}},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("ach-title-equip-%d", td.ID),
					OnPress: func(core.PressEvent) { a.sendAchCmd(protocol.AchActEquipTitleBase + td.ID) },
					StyleFunc: func() core.Style {
						ac := a.activeAchView()
						active := ac != nil && ac.ActiveTitle == td.ID
						unlocked := ac != nil && ac.UnlockedTitleMask&(1<<(td.ID-1)) != 0
						bg := aeCreamAlt
						if active {
							bg = core.RGB(0x16a34a)
						} else if unlocked {
							bg = aeNavy
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 13)}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								ac := a.activeAchView()
								if ac != nil && ac.ActiveTitle == td.ID {
									return "已佩戴"
								}
								if ac != nil && ac.UnlockedTitleMask&(1<<(td.ID-1)) != 0 {
									return "佩戴"
								}
								return "未解锁"
							},
							StyleFunc: func() core.Style {
								ac := a.activeAchView()
								col := aeTextSubOnCr
								if ac != nil && (ac.ActiveTitle == td.ID || ac.UnlockedTitleMask&(1<<(td.ID-1)) != 0) {
									col = core.RGB(0xffffff)
								}
								return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	titleRows := make([]core.Node, 0, 5)
	for row := 0; row < len(titleCards); row += 2 {
		pair := []core.Node{titleCards[row]}
		if row+1 < len(titleCards) {
			pair = append(pair, titleCards[row+1])
		}
		titleRows = append(titleRows, core.View{
			Style:    core.Style{Direction: core.Row, Gap: 8},
			Children: pair,
		})
	}

	tabTitles := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			titleBanner,
			core.Scroll{
				Style: core.Style{Height: core.Pt(385)},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Gap: 8},
						Children: titleRows,
					},
				},
			},
		},
	}

	// ── Tab 2: 4-Biome Continent Exploration ───────────────────────────────────
	exploreBanner := core.View{
		TestID: "ach-explore-banner",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1,
			BorderColor:    aeCreamBorder,
			CornerRadius:   12,
			Padding:        core.Symmetric(9, 13),
		},
		Children: []core.Node{
			core.Text{
				ContentFunc: func() string {
					prof := a.profileSig.Get()
					ac := a.activeAchView()
					if prof == nil || ac == nil {
						return "风起大陆总探索度 0%"
					}
					sumPct := int(ac.BiomePct[0]) + int(ac.BiomePct[1]) + int(ac.BiomePct[2]) + int(ac.BiomePct[3])
					visited := bits.OnesCount8(ac.VisitedBiomeMask & 0x0f)
					wps := bits.OnesCount16(prof.WaypointMask)
					chests := bits.OnesCount16(prof.OpenedChestMask)
					skyseeds := bits.OnesCount16(prof.SkyseedMask)
					return fmt.Sprintf("大陆总探索度 %d%% · 生态区 %d/4 · 锚点 %d/%d · 宝箱 %d/%d · 灵种 %d/%d",
						sumPct/4, visited, wps, len(world.Waypoints), chests, len(world.Chests), skyseeds, len(world.Skyseeds))
				},
				Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
			},
			base.Button{
				TestID: "ach-open-worldmap",
				OnPress: func(core.PressEvent) {
					a.achOpen.Set(false)
					a.worldMapOpen.Set(true)
				},
				Style: core.Style{Background: aeNavy, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
				Children: []core.Node{
					core.Text{Content: "打开大地图 (M)", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
				},
			},
		},
	}

	biomeColors := [4]core.Color{
		core.RGB(0x16a34a), // 风起草原
		core.RGB(0x0284c7), // 龙脊雪原
		core.RGB(0xd97706), // 琥珀峡谷
		core.RGB(0x0d9488), // 翡翠湖泽
	}
	biomeCards := make([]core.Node, 4)
	for b := range 4 {
		bIdx := b
		bDef := world.Biomes[b]
		bCol := biomeColors[b]
		getBD := func() progression.BiomeExplorationBreakdown {
			prof := a.profileSig.Get()
			ac := a.activeAchView()
			if prof == nil || ac == nil {
				return progression.BiomeExplorationBreakdown{BiomeID: bDef.ID}
			}
			var gMask uint16
			if prof.Professions != nil {
				gMask = prof.Professions.GatheredMask
			}
			return progression.BiomeExplorationSummary(bIdx, ac.VisitedBiomeMask, prof.WaypointMask, prof.OpenedChestMask, prof.SkyseedMask, gMask)
		}
		milestoneBtn := func(tier uint8, reqPct uint8, label string, testID string) core.Node {
			bit := uint8(1 << uint(bIdx))
			arg := protocol.AchActClaimExploreBase + uint8(bIdx)
			if tier == 1 {
				bit = uint8(1 << uint(bIdx+4))
				arg = protocol.AchActClaimExploreBase + 4 + uint8(bIdx)
			}
			return base.Button{
				TestID:  testID,
				OnPress: func(core.PressEvent) { a.sendAchCmd(arg) },
				StyleFunc: func() core.Style {
					ac := a.activeAchView()
					claimed := ac != nil && ac.ExploreClaimedMask&bit != 0
					ready := ac != nil && ac.BiomePct[bIdx] >= reqPct && !claimed
					bg := aeCreamAlt
					if ready {
						bg = aeGold
					} else if claimed {
						bg = core.RGB(0xdcfce7)
					}
					return core.Style{FlexGrow: 1, Background: bg, CornerRadius: 8, Padding: core.Symmetric(5, 8), AlignItems: core.AlignCenter}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							ac := a.activeAchView()
							if ac != nil && ac.ExploreClaimedMask&bit != 0 {
								return fmt.Sprintf("%d%% 已领取", reqPct)
							}
							if ac != nil && ac.BiomePct[bIdx] >= reqPct {
								return fmt.Sprintf("领取 %s", label)
							}
							return label
						},
						StyleFunc: func() core.Style {
							ac := a.activeAchView()
							claimed := ac != nil && ac.ExploreClaimedMask&bit != 0
							ready := ac != nil && ac.BiomePct[bIdx] >= reqPct && !claimed
							col := aeTextSubOnCr
							if claimed {
								col = core.RGB(0x166534)
							} else if ready {
								col = aeGoldBtnText
							}
							return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
						},
					},
				},
			}
		}

		biomeCards[b] = core.View{
			TestID: fmt.Sprintf("ach-biome-%d", bIdx),
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pt(0),
				Background:   aeCreamCard,
				BorderWidth:  1.2,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.All(12),
				Gap:          7,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.View{
							Style: core.Style{Gap: 1},
							Children: []core.Node{
								core.Text{Content: bDef.Name, Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold}},
								core.Text{Content: bDef.Subtitle, Style: core.Style{Color: aeTextSubOnCr, FontSize: 10}},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										bg := aeCreamAlt
										if getBD().Visited {
											bg = core.RGB(0xdcfce7)
										}
										return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if getBD().Visited {
													return "已踏足"
												}
												return "未探索"
											},
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if getBD().Visited {
													col = core.RGB(0x166534)
												}
												return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
								core.Text{
									ContentFunc: func() string {
										if ac := a.activeAchView(); ac != nil {
											return fmt.Sprintf("%d%%", ac.BiomePct[bIdx])
										}
										return "0%"
									},
									Style: core.Style{Color: bCol, FontSize: 15, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
				core.View{
					Style: core.Style{Width: core.Pct(100), Height: core.Pt(7), Background: aeCreamAlt, CornerRadius: 4, Overflow: core.Hidden},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								pct := float32(0)
								if ac := a.activeAchView(); ac != nil {
									pct = float32(ac.BiomePct[bIdx])
								}
								return core.Style{Width: core.Pct(pct), Height: core.Pt(7), Background: bCol}
							},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						bd := getBD()
						base := fmt.Sprintf("锚点 %d/%d  ·  宝箱 %d/%d  ·  灵种 %d/%d",
							bd.WaypointsDone, bd.WaypointsTot, bd.ChestsDone, bd.ChestsTot,
							bd.SkyseedsDone, bd.SkyseedsTot)
						if bd.GatherTot > 0 {
							base += fmt.Sprintf("  ·  采集点 %d/%d", bd.GatherDone, bd.GatherTot)
						}
						return base
					},
					Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
				},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 8},
					Children: []core.Node{
						milestoneBtn(0, 50, "50% (+120G/3星辉)", fmt.Sprintf("ach-exp-50-%d", bIdx)),
						milestoneBtn(1, 100, "100% (+260G/8星辉)", fmt.Sprintf("ach-exp-100-%d", bIdx)),
					},
				},
			},
		}
	}

	tabExplore := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			exploreBanner,
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{biomeCards[0], biomeCards[1]},
			},
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{biomeCards[2], biomeCards[3]},
			},
		},
	}

	// ── Tab 3: Persisted Career Statistics ─────────────────────────────────────
	statRow := func(label string, valFn func() string, accent core.Color) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				core.Text{ContentFunc: valFn, Style: core.Style{Color: accent, FontSize: 11.5, FontWeight: core.FontWeightBold}},
			},
		}
	}
	statCard := func(testID, heading string, accent core.Color, rows ...core.Node) core.Node {
		children := make([]core.Node, 0, len(rows)+1)
		children = append(children, core.Text{Content: heading, Style: core.Style{Color: accent, FontSize: 12.5, FontWeight: core.FontWeightBold}})
		children = append(children, rows...)
		return core.View{
			TestID: testID,
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pt(0),
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.Symmetric(11, 13),
				Gap:          6,
			},
			Children: children,
		}
	}

	getStats := func() protocol.CareerStatsView {
		if ac := a.activeAchView(); ac != nil {
			return ac.Stats
		}
		return protocol.CareerStatsView{}
	}

	combatCard := statCard("ach-stats-combat", "战斗生涯", core.RGB(0xb91c1c),
		statRow("累计击杀敌人", func() string { return fmt.Sprintf("%d", getStats().TotalKills) }, aeNavy),
		statRow("副本首领击杀", func() string { return fmt.Sprintf("%d", getStats().BossKills) }, core.RGB(0x7c3aed)),
		statRow("世界精英 / 首领击杀", func() string { return fmt.Sprintf("%d", getStats().WorldBossKills) }, core.RGB(0xd97706)),
		statRow("累计造成伤害", func() string { return formatBigNum(getStats().TotalDamageDealt) }, core.RGB(0xc2410c)),
		statRow("累计有效治疗", func() string { return formatBigNum(getStats().TotalHealingDone) }, core.RGB(0x15803d)),
		statRow("累计暴击 / 元素反应", func() string { st := getStats(); return fmt.Sprintf("%d / %d", st.TotalCrits, st.TotalReactions) }, core.RGB(0x2563eb)),
	)
	exploreCard := statCard("ach-stats-explore", "探索与旅程", core.RGB(0x0284c7),
		statRow("累计行进距离", func() string { return fmt.Sprintf("%d 米", getStats().DistanceMeters) }, aeNavy),
		statRow("滑翔翼累计滑翔", func() string { return formatDurationZh(getStats().GlideSeconds) }, core.RGB(0x0284c7)),
		statRow("已踏足大陆生态区", func() string {
			if ac := a.activeAchView(); ac != nil {
				return fmt.Sprintf("%d / 4", bits.OnesCount8(ac.VisitedBiomeMask&0x0f))
			}
			return "1 / 4"
		}, core.RGB(0x15803d)),
		statRow("传送锚点激活", func() string {
			if prof := a.profileSig.Get(); prof != nil {
				return fmt.Sprintf("%d / %d", bits.OnesCount16(prof.WaypointMask), len(world.Waypoints))
			}
			return "1 / 8"
		}, aeNavy),
		statRow("秘境宝箱开启", func() string {
			if prof := a.profileSig.Get(); prof != nil {
				return fmt.Sprintf("%d / %d", bits.OnesCount16(prof.OpenedChestMask), len(world.Chests))
			}
			return "0 / 16"
		}, core.RGB(0xb45309)),
		statRow("散失灵种收集", func() string {
			if prof := a.profileSig.Get(); prof != nil {
				return fmt.Sprintf("%d / %d", bits.OnesCount16(prof.SkyseedMask), len(world.Skyseeds))
			}
			return "0 / 12"
		}, core.RGB(0x0d9488)),
	)
	lifeCard := statCard("ach-stats-life", "专业与伙伴", core.RGB(0x047857),
		statRow("野外资源累计采集", func() string {
			if prof := a.profileSig.Get(); prof != nil && prof.Professions != nil {
				return fmt.Sprintf("%d 次", prof.Professions.TotalGathered)
			}
			return "0 次"
		}, aeNavy),
		statRow("专业工坊累计制造", func() string {
			if prof := a.profileSig.Get(); prof != nil && prof.Professions != nil {
				return fmt.Sprintf("%d 件", prof.Professions.TotalCrafted)
			}
			return "0 件"
		}, core.RGB(0xd97706)),
		statRow("战斗宠物收集", func() string {
			if pv := a.activePetView(); pv != nil {
				return fmt.Sprintf("%d / 6", bits.OnesCount16(pv.UnlockedBattleMask&0x3f))
			}
			return "1 / 6"
		}, core.RGB(0x7c3aed)),
		statRow("猎人战兽驯服", func() string {
			if pv := a.activePetView(); pv != nil {
				return fmt.Sprintf("%d / 4", bits.OnesCount8(pv.TamedBeastMask&0x0f))
			}
			return "1 / 4"
		}, core.RGB(0x059669)),
		statRow("宠物对战总胜场", func() string {
			if pv := a.activePetView(); pv != nil {
				return fmt.Sprintf("%d 胜", pv.DuelWins)
			}
			return "0 胜"
		}, aeNavy),
		statRow("奇幻坐骑收藏", func() string {
			if prof := a.profileSig.Get(); prof != nil {
				return fmt.Sprintf("%d / %d", bits.OnesCount16(prof.UnlockedMounts), len(progression.MountCatalog))
			}
			return "1 / 5"
		}, core.RGB(0x0284c7)),
	)
	wealthCard := statCard("ach-stats-wealth", "财富与荣耀", core.RGB(0xb45309),
		statRow("累计获得金币", func() string { return fmt.Sprintf("%s G", formatBigNum(getStats().TotalGoldEarned)) }, aeGoldDarkText),
		statRow("星辉祈愿次数", func() string { return fmt.Sprintf("%d 次", getStats().TotalWishes) }, core.RGB(0x7c3aed)),
		statRow("公会捐献 / 邮件领奖", func() string { st := getStats(); return fmt.Sprintf("%d / %d", st.GuildDonates, st.MailsClaimed) }, aeNavy),
		statRow("已完成任务数", func() string {
			prof := a.profileSig.Get()
			done := 0
			if prof != nil {
				for _, q := range prof.Quests {
					if q.State == protocol.QuestStateClaimed {
						done++
					}
				}
			}
			return fmt.Sprintf("%d 项", done)
		}, core.RGB(0x15803d)),
		statRow("总成就点数", func() string {
			if ac := a.activeAchView(); ac != nil {
				return fmt.Sprintf("%d 点", ac.TotalPoints)
			}
			return "0 点"
		}, aeGoldDarkText),
		statRow("本次生涯冒险时长", func() string { return formatDurationZh(getStats().PlayTimeSec) }, aeNavy),
	)

	tabStats := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{combatCard, exploreCard},
			},
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{lifeCard, wealthCard},
			},
		},
	}

	body := core.View{
		Children: []core.Node{
			core.Show{When: func() bool { return a.achTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return tabAchievements }},
			core.Show{When: func() bool { return a.achTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return tabTitles }},
			core.Show{When: func() bool { return a.achTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return tabExplore }},
			core.Show{When: func() bool { return a.achTab.Get() == 3 }, Then: func(*core.Scope) core.Node { return tabStats }},
		},
	}

	tabs := []creamTabSpec{
		{testID: "ach-tab-0", label: "成就总览", active: func() bool { return a.achTab.Get() == 0 }, onTap: func() { a.achTab.Set(0) }},
		{testID: "ach-tab-1", label: "称号管理", active: func() bool { return a.achTab.Get() == 1 }, onTap: func() { a.achTab.Set(1) }},
		{testID: "ach-tab-2", label: "大陆探索", active: func() bool { return a.achTab.Get() == 2 }, onTap: func() { a.achTab.Set(2) }},
		{testID: "ach-tab-3", label: "冒险统计", active: func() bool { return a.achTab.Get() == 3 }, onTap: func() { a.achTab.Set(3) }},
	}

	return a.creamPanelWindow(
		"achievements",
		"ach-modal",
		"ach-titlebar",
		"ach-close",
		"成就与称号殿堂",
		func() string {
			ac := a.activeAchView()
			if ac == nil {
				return "成就 · 称号 · 探索 · 统计 · 按 F5 打开或关闭"
			}
			rank, _ := progression.AchievementRank(int(ac.TotalPoints))
			done := bits.OnesCount64(a.achStatus().completed)
			return fmt.Sprintf("%s · 成就点 %d · 已达成 %d/%d · 按 F5 打开或关闭", rank, ac.TotalPoints, done, progression.AchievementCount)
		},
		tabs,
		core.Points(860),
		core.Points(580),
		core.Point{},
		func() { a.achOpen.Set(false) },
		body,
	)
}
