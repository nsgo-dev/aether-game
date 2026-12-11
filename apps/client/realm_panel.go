package main

import (
	"fmt"
	"math/bits"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) sendRealmCmd(arg uint8) {
	if a.session != nil {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdRealmAction, Arg: arg})
	}
}

func (a *clientApp) liveRealmView() *protocol.RealmSystemView {
	prof := a.profileSig.Get()
	if prof == nil || prof.Realm == nil {
		return nil
	}
	return prof.Realm
}

// realmModal renders the unified Endgame & World Systems Hall (F9):
// PvP Arena/Battleground/Duel/Honor, Faction Reputations, Starlight Homestead,
// Server Leaderboards, and Monster Bestiary Codex.
func (a *clientApp) realmModal() core.Node {
	// ── Tab 0: PvP (1v1 Arena, 10v10 Battleground, Open-World Duel & Honor Quartermaster) ──
	buildPvPTab := func() core.Node {
		rm := a.liveRealmView()
		prof := a.profileSig.Get()
		rating, wins, losses, bgWins, duelWins := uint16(1200), uint16(0), uint16(0), uint16(0), uint16(0)
		var streak, rankIdx, honorMask uint8
		lastSummary := "参与 1v1 竞技场、10v10 风暴谷战场或野外切磋赢取荣誉点数与军阶！"
		honor := 0
		if prof != nil && prof.Economy != nil {
			honor = int(prof.Economy.Honor)
		}
		if rm != nil {
			rating = rm.ArenaRating
			wins = rm.ArenaWins
			losses = rm.ArenaLosses
			streak = rm.ArenaStreak
			bgWins = rm.BGWins
			duelWins = rm.DuelWins
			rankIdx = rm.PvPRank
			honorMask = rm.HonorBoughtMask
			if rm.LastPvPSummary != "" {
				lastSummary = rm.LastPvPSummary
			}
		}
		rankName := progression.PvPRankNames[min(int(rankIdx), len(progression.PvPRankNames)-1)]

		banner := core.View{
			Style: core.Style{
				Background:   aeCreamAlt,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.Symmetric(9, 12),
				Gap:          6,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								core.View{
									Style: core.Style{Background: core.RGB(0xb91c1c), CornerRadius: 999, Padding: core.Symmetric(2, 10)},
									Children: []core.Node{
										core.Text{TestID: "realm-pvp-rank", Content: "军阶 · " + rankName, Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{
									TestID:  "realm-pvp-stats",
									Content: fmt.Sprintf("竞技场 %d 分 (%d胜/%d负 · %d连胜) · 战场 %d 胜 · 切磋 %d 胜 · 荣誉 %d", rating, wins, losses, streak, bgWins, duelWins, honor),
									Style:   core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID:  "realm-pvp-bg",
									OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActBattleground) },
									Style:   core.Style{Background: core.RGB(0x7c3aed), CornerRadius: 999, Padding: core.Symmetric(5, 11)},
									Children: []core.Node{
										core.Text{Content: "10v10 风暴谷战场", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID:  "realm-pvp-duel-0",
									OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActDuelBase + 0) },
									Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
									Children: []core.Node{
										core.Text{Content: "野外切磋决斗", Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				},
				core.Text{Content: lastSummary, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
			},
		}

		// 2x2 Ranked Arena Opponents
		arenaRows := make([]core.Node, 0, 2)
		for r := 0; r < len(progression.ArenaOpponentCatalog); r += 2 {
			pair := make([]core.Node, 0, 2)
			for j := r; j < r+2 && j < len(progression.ArenaOpponentCatalog); j++ {
				idx := j
				opp := progression.ArenaOpponentCatalog[j]
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:       1,
						FlexBasis:      core.Pt(0),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(7, 11),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.View{
											Style: core.Style{Background: core.RGB(opp.ColorRGB), CornerRadius: 999, Padding: core.Symmetric(1, 7)},
											Children: []core.Node{
												core.Text{Content: opp.Title, Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{Content: opp.Name, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{
									Content: fmt.Sprintf("%s · 对手积分 %d · 胜场 +%d 荣誉", opp.ClassLabel, opp.Rating, opp.HonorWin),
									Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
								},
							},
						},
						base.Button{
							TestID:  fmt.Sprintf("realm-arena-%d", idx),
							OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActArenaMatchBase + uint8(idx)) },
							Style:   core.Style{Background: core.RGB(0xdc2626), CornerRadius: 999, Padding: core.Symmetric(5, 11)},
							Children: []core.Node{
								core.Text{Content: "1v1 排位", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				})
			}
			arenaRows = append(arenaRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		// 2x2 Honor Quartermaster Shop
		shopRows := make([]core.Node, 0, 2)
		for r := 0; r < len(progression.HonorShopCatalog); r += 2 {
			pair := make([]core.Node, 0, 2)
			for j := r; j < r+2 && j < len(progression.HonorShopCatalog); j++ {
				idx := j
				it := progression.HonorShopCatalog[j]
				bought := honorMask&(1<<uint(idx)) != 0
				bg := aeGold
				col := aeGoldBtnText
				lbl := fmt.Sprintf("%d 荣誉兑换", it.HonorCost)
				if bought {
					bg = aeCreamPillBg
					col = aeTextMutedOnCr
					lbl = "已兑换"
				} else if honor < it.HonorCost {
					bg = aeCreamAlt
					col = aeTextMutedOnCr
				}
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:       1,
						FlexBasis:      core.Pt(0),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(7, 11),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{Content: it.Name, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
								core.Text{Content: it.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
							},
						},
						base.Button{
							TestID:  fmt.Sprintf("realm-honor-buy-%d", idx),
							OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActHonorBuyBase + uint8(idx)) },
							Style:   core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 10)},
							Children: []core.Node{
								core.Text{Content: lbl, Style: core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				})
			}
			shopRows = append(shopRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		children := []core.Node{
			banner,
			core.Text{Content: "1v1 竞技场排位演武（胜场提升积分、军阶与荣誉点）", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
		}
		children = append(children, arenaRows...)
		children = append(children, core.Text{Content: "PvP 荣誉军需官（消耗荣誉点数兑换军阶奖励）", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}})
		children = append(children, shopRows...)

		return core.Scroll{
			Style:    core.Style{MaxHeight: core.Pt(430)},
			Children: []core.Node{core.View{Style: core.Style{Gap: 8}, Children: children}},
		}
	}

	// ── Tab 1: Faction Reputation & Quartermaster Rewards ──
	buildFactionsTab := func() core.Node {
		rm := a.liveRealmView()
		var reps [4]uint16
		var claimedMask uint16
		if rm != nil {
			reps = rm.FactionRep
			claimedMask = rm.FactionClaimedMask
		}

		facRows := make([]core.Node, 0, 2)
		for r := 0; r < len(progression.FactionCatalog); r += 2 {
			pair := make([]core.Node, 0, 2)
			for j := r; j < r+2 && j < len(progression.FactionCatalog); j++ {
				fIdx := j
				fac := progression.FactionCatalog[j]
				rep := reps[fIdx]
				standing := progression.FactionStandingLabel(rep)
				col := core.RGB(fac.ColorRGB)
				pct := float32(rep) * 100 / 3000.0
				if pct > 100 {
					pct = 100
				}

				tierBtns := make([]core.Node, 3)
				for t := range 3 {
					tierIdx := t
					rew := fac.Rewards[t]
					bit := uint16(1 << uint(fIdx*3+tierIdx))
					claimed := claimedMask&bit != 0
					ready := rep >= rew.ReqRep && !claimed
					tBg := aeCreamAlt
					tCol := aeTextMutedOnCr
					tLbl := fmt.Sprintf("%s %d", rew.TierLabel, rew.ReqRep)
					if claimed {
						tBg = aeCreamPillBg
						tCol = aeTextMutedOnCr
						tLbl = rew.TierLabel + " ✓"
					} else if ready {
						tBg = aeGold
						tCol = aeGoldBtnText
						tLbl = "领" + rew.TierLabel
					}
					tierBtns[t] = base.Button{
						TestID:  fmt.Sprintf("realm-fac-claim-%d-%d", fIdx, tierIdx),
						OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActFactionClaimBase + uint8(fIdx*3+tierIdx)) },
						Style:   core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), AlignItems: core.AlignCenter, Background: tBg, CornerRadius: 8, Padding: core.Symmetric(4, 6)},
						Children: []core.Node{
							core.Text{Content: tLbl, Style: core.Style{Color: tCol, FontSize: 10.5, FontWeight: core.FontWeightBold}},
						},
					}
				}

				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:     1,
						FlexBasis:    core.Pt(0),
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 12,
						Padding:      core.Symmetric(9, 11),
						Gap:          6,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.Text{Content: fac.Name, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
										core.View{
											Style: core.Style{Background: col, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
											Children: []core.Node{
												core.Text{Content: fac.Region, Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
									},
								},
								core.Text{Content: fmt.Sprintf("%s · %d/3000", standing, rep), Style: core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}},
							},
						},
						core.Text{Content: fac.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
						core.View{
							Style: core.Style{Height: core.Pt(7), Background: aeCreamAlt, CornerRadius: 4, Overflow: core.Hidden},
							Children: []core.Node{
								core.View{Style: core.Style{Width: core.Pct(pct), Height: core.Pt(7), Background: col}},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
							Children: []core.Node{
								core.Text{Content: "崇拜礼：" + fac.Rewards[2].Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10}},
								base.Button{
									TestID:  fmt.Sprintf("realm-fac-donate-%d", fIdx),
									OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActFactionDonateBase + uint8(fIdx)) },
									Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
									Children: []core.Node{
										core.Text{Content: "委派 +250 (30G)", Style: core.Style{Color: aeNavyIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
						core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: tierBtns},
					},
				})
			}
			facRows = append(facRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(430)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: append(
						[]core.Node{
							core.Text{Content: "风鸣群岛四大阵营声望（击杀各生态区魔物、通关秘境或完成委派均可提升声望，角色面板同步展示）", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
						},
						facRows...,
					),
				},
			},
		}
	}

	// ── Tab 2: Starlight Homestead (Player Housing / Estate Facilities / Harvest / Rested Buff) ──
	buildHomesteadTab := func() core.Node {
		rm := a.liveRealmView()
		homeLv, prosp, harvestCnt := uint8(1), uint16(150), uint16(0)
		var furn [6]uint8
		if rm != nil {
			homeLv = max(uint8(1), rm.HomeLevel)
			prosp = rm.HomeProsperity
			furn = rm.HomeFurniture
			harvestCnt = rm.HomeHarvestCount
		}
		nextProsp := uint16(homeLv) * 350
		upgCost := int(homeLv) * 120
		upgLabel := fmt.Sprintf("晋升 Lv.%d (%dG)", homeLv+1, upgCost)
		upgBg := aeGold
		upgCol := aeGoldBtnText
		if homeLv >= 5 {
			upgLabel = "庄园已满级"
			upgBg = aeCreamPillBg
			upgCol = aeTextMutedOnCr
		} else if prosp < nextProsp {
			upgBg = aeCreamAlt
			upgCol = aeTextMutedOnCr
		}

		estateCard := core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     aeCreamAlt,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   12,
				Padding:        core.Symmetric(9, 12),
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							TestID:  "realm-home-summary",
							Content: fmt.Sprintf("星穹庄园 Lv.%d / 5 · 繁荣度 %d · 累计收获 %d 次", homeLv, prosp, harvestCnt),
							Style:   core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							Content: fmt.Sprintf("当前持有金币 %d G · 晋升下级需繁荣度 %d · 聊天快捷指令：/home", a.totalGold(), nextProsp),
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
						},
					},
				},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 6},
					Children: []core.Node{
						base.Button{
							TestID:  "realm-home-rest",
							OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActHomeRestBuff) },
							Style:   core.Style{Background: core.RGB(0x0f766e), CornerRadius: 999, Padding: core.Symmetric(5, 11)},
							Children: []core.Node{
								core.Text{Content: "激活休憩赐福", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID:  "realm-home-harvest",
							OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActHomeHarvest) },
							Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
							Children: []core.Node{
								core.Text{Content: "一键收获产出", Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID:  "realm-home-upgrade",
							OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActHomeUpgrade) },
							Style:   core.Style{Background: upgBg, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
							Children: []core.Node{
								core.Text{Content: upgLabel, Style: core.Style{Color: upgCol, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				},
			},
		}

		// 2x3 Homestead Facilities
		facRows := make([]core.Node, 0, 3)
		for r := 0; r < len(progression.HomesteadFacilityCatalog); r += 2 {
			pair := make([]core.Node, 0, 2)
			for j := r; j < r+2 && j < len(progression.HomesteadFacilityCatalog); j++ {
				idx := j
				fd := progression.HomesteadFacilityCatalog[j]
				lv := furn[idx]
				cost := fd.BaseGold * int(lv+1)
				btnBg := aeNavy
				btnCol := aeNavyIvory
				btnLbl := fmt.Sprintf("建造 %dG", cost)
				if lv >= 3 {
					btnBg = aeCreamPillBg
					btnCol = aeTextMutedOnCr
					btnLbl = "已满级"
				} else if lv > 0 {
					btnBg = aeGold
					btnCol = aeGoldBtnText
					btnLbl = fmt.Sprintf("升至 Lv.%d (%dG)", lv+1, cost)
				}
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:     1,
						FlexBasis:    core.Pt(0),
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 11,
						Padding:      core.Symmetric(8, 11),
						Gap:          4,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.View{
											Style: core.Style{Background: core.RGB(fd.ColorRGB), CornerRadius: 999, Padding: core.Symmetric(1, 7)},
											Children: []core.Node{
												core.Text{Content: fd.Tag, Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{Content: fd.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: fmt.Sprintf("Lv.%d / 3", lv), Style: core.Style{Color: core.RGB(fd.ColorRGB), FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						core.Text{Content: fd.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
							Children: []core.Node{
								core.Text{Content: fmt.Sprintf("%s · +%d 繁荣", fd.YieldLabel, fd.Prosperity), Style: core.Style{Color: core.RGB(0x0f766e), FontSize: 10, FontWeight: core.FontWeightBold}},
								base.Button{
									TestID:  fmt.Sprintf("realm-home-build-%d", idx),
									OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActHomeBuildBase + uint8(idx)) },
									Style:   core.Style{Background: btnBg, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
									Children: []core.Node{
										core.Text{Content: btnLbl, Style: core.Style{Color: btnCol, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				})
			}
			facRows = append(facRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		return core.Scroll{
			Style:    core.Style{MaxHeight: core.Pt(430)},
			Children: []core.Node{core.View{Style: core.Style{Gap: 8}, Children: append([]core.Node{estateCard}, facRows...)}},
		}
	}

	// ── Tab 3: Server Leaderboards (4 live rankings + Weekly Claim) ──
	buildLeaderboardsTab := func() core.Node {
		rm := a.liveRealmView()
		prof := a.profileSig.Get()
		boardIdx := a.realmLBTab.Get()
		boardNames := [4]string{"综合战力榜", "竞技场积分榜", "成就点数榜", "庄园繁荣榜"}
		unitNames := [4]string{"战力", "积分", "成就点", "繁荣度"}

		selfScore := uint32(120)
		claimed := false
		if rm != nil {
			claimed = rm.WeeklyRankClaimed
			switch boardIdx {
			case 0:
				selfScore = rm.PowerScore
			case 1:
				selfScore = uint32(rm.ArenaRating)
			case 2:
				if prof != nil && prof.Achievements != nil {
					selfScore = uint32(prof.Achievements.TotalPoints)
				}
			case 3:
				selfScore = uint32(rm.HomeProsperity)
			}
		}
		guildName := ""
		if prof != nil && prof.Guild != nil {
			guildName = prof.Guild.Name
		}
		entries, selfRank := progression.ComputeLeaderboard(boardIdx, a.opts.name, guildName, selfScore)

		boardPills := make([]core.Node, 4)
		for i := range 4 {
			idx := i
			active := boardIdx == idx
			bg := aeCreamAlt
			col := aeNavy
			if active {
				bg = aeNavy
				col = aeNavyIvory
			}
			boardPills[i] = base.Button{
				TestID:  fmt.Sprintf("realm-lb-%d", idx),
				OnPress: func(core.PressEvent) { a.realmLBTab.Set(idx) },
				Style:   core.Style{Background: bg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(5, 12)},
				Children: []core.Node{
					core.Text{Content: boardNames[idx], Style: core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}},
				},
			}
		}

		claimBg := aeGold
		claimCol := aeGoldBtnText
		claimLbl := "领取周榜结算奖"
		if claimed {
			claimBg = aeCreamPillBg
			claimCol = aeTextMutedOnCr
			claimLbl = "本周已领取 ✓"
		}

		topBar := core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     aeCreamAlt,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   12,
				Padding:        core.Symmetric(8, 11),
				Gap:            8,
			},
			Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: boardPills},
				base.Button{
					TestID:  "realm-lb-claim",
					OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActLeaderboardClaim) },
					Style:   core.Style{Background: claimBg, CornerRadius: 999, Padding: core.Symmetric(5, 12)},
					Children: []core.Node{
						core.Text{Content: claimLbl, Style: core.Style{Color: claimCol, FontSize: 11, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}

		rowNodes := make([]core.Node, 0, len(entries))
		for _, e := range entries {
			rankBg := aeCreamAlt
			rankCol := aeNavy
			switch e.Rank {
			case 1:
				rankBg = core.RGB(0xd97706)
				rankCol = aeIvory
			case 2:
				rankBg = core.RGB(0x64748b)
				rankCol = aeIvory
			case 3:
				rankBg = core.RGB(0xb45309)
				rankCol = aeIvory
			}
			cardBg := aeCreamCard
			cardBdr := aeCreamBorder
			cardBW := core.Points(1)
			if e.IsSelf {
				cardBg = core.RGB(0xfef9e7)
				cardBdr = aeGold
				cardBW = 1.6
			}
			nameText := e.Name
			if e.IsSelf {
				nameText += "（我）"
			}
			rowNodes = append(rowNodes, core.View{
				Style: core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     cardBg,
					BorderWidth:    cardBW,
					BorderColor:    cardBdr,
					CornerRadius:   11,
					Padding:        core.Symmetric(8, 12),
					Gap:            10,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
						Children: []core.Node{
							core.View{
								Style: core.Style{Width: core.Pt(32), AlignItems: core.AlignCenter, Background: rankBg, CornerRadius: 999, Padding: core.Symmetric(3, 6)},
								Children: []core.Node{
									core.Text{Content: fmt.Sprintf("#%d", e.Rank), Style: core.Style{Color: rankCol, FontSize: 11, FontWeight: core.FontWeightBold}},
								},
							},
							core.Text{Content: nameText, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
							core.Text{Content: e.Guild, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
						},
					},
					core.Text{
						Content: fmt.Sprintf("%d %s", e.Score, unitNames[boardIdx]),
						Style:   core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
					},
				},
			})
		}

		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(430)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: append(
						[]core.Node{
							topBar,
							core.Text{
								TestID:  "realm-lb-self",
								Content: fmt.Sprintf("当前【%s】实时排名：第 %d 名（%d %s） · Top1 周奖 360 结晶 / Top3 240 结晶 / 上榜 160 结晶", boardNames[boardIdx], selfRank, selfScore, unitNames[boardIdx]),
								Style:   core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
							},
						},
						rowNodes...,
					),
				},
			},
		}
	}

	// ── Tab 4: Bestiary Codex & World Encyclopedia ──
	buildCodexTab := func() core.Node {
		rm := a.liveRealmView()
		var unlockMask, claimMask uint16
		var kills [8]uint16
		if rm != nil {
			unlockMask = rm.CodexUnlockedMask
			claimMask = rm.CodexClaimedMask
			kills = rm.CodexKills
		}

		headerStrip := core.View{
			Style: core.Style{
				Background:   aeCreamAlt,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 11,
				Padding:      core.Symmetric(8, 11),
				Gap:          3,
			},
			Children: []core.Node{
				core.Text{
					TestID:  "realm-codex-progress",
					Content: fmt.Sprintf("风鸣大陆博物图鉴：已收录 %d / 8 · 已研习领奖 %d / 8 · 击败魔物/首领自动记录击杀数", bits.OnesCount16(unlockMask&0xff), bits.OnesCount16(claimMask&0xff)),
					Style:   core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
				},
				core.Text{
					Content: "冒险百科速查：C角色 · B背包锻造 · K专业工坊 · F4宠物召唤 · F5成就称号 · F6节日赛季 · F7插件键位 · F8运营安全 · F9荣耀殿堂",
					Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
				},
			},
		}

		rows := make([]core.Node, 0, 4)
		for r := 0; r < len(progression.CodexCatalog); r += 2 {
			pair := make([]core.Node, 0, 2)
			for j := r; j < r+2 && j < len(progression.CodexCatalog); j++ {
				idx := j
				ce := progression.CodexCatalog[j]
				bit := uint16(1 << uint(idx))
				unlocked := unlockMask&bit != 0
				claimed := claimMask&bit != 0
				catCol := core.RGB(0x0f766e)
				if ce.Category == "秘境首领" || ce.Category == "世界首领" {
					catCol = core.RGB(0xb91c1c)
				} else if ce.Category == "野外精英" {
					catCol = core.RGB(0xd97706)
				}
				btnBg := aeGold
				btnCol := aeGoldBtnText
				btnLbl := fmt.Sprintf("研习 +%d ✦", ce.RewardCry)
				if claimed {
					btnBg = aeCreamPillBg
					btnCol = aeTextMutedOnCr
					btnLbl = "已研习 ✓"
				} else if !unlocked {
					btnBg = aeNavy
					btnCol = aeNavyIvory
					btnLbl = fmt.Sprintf("收录 +%d ✦", ce.RewardCry)
				}
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:     1,
						FlexBasis:    core.Pt(0),
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 11,
						Padding:      core.Symmetric(7, 10),
						Gap:          3,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.View{
											Style: core.Style{Background: catCol, CornerRadius: 999, Padding: core.Symmetric(1, 6)},
											Children: []core.Node{
												core.Text{Content: ce.Category, Style: core.Style{Color: aeIvory, FontSize: 9, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{Content: ce.Name, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: fmt.Sprintf("击杀 %d", kills[idx]), Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
							},
						},
						core.Text{Content: fmt.Sprintf("%s · 元素：%s · 弱点：%s", ce.Zone, ce.Element, ce.Weakness), Style: core.Style{Color: core.RGB(0x0284c7), FontSize: 10}},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
							Children: []core.Node{
								core.Text{Content: "掉落：" + ce.Drops, Style: core.Style{FlexGrow: 1, Color: aeTextMutedOnCr, FontSize: 10}},
								base.Button{
									TestID:  fmt.Sprintf("realm-codex-study-%d", idx),
									OnPress: func(core.PressEvent) { a.sendRealmCmd(protocol.RealmActCodexStudyBase + uint8(idx)) },
									Style:   core.Style{Background: btnBg, CornerRadius: 999, Padding: core.Symmetric(3, 9)},
									Children: []core.Node{
										core.Text{Content: btnLbl, Style: core.Style{Color: btnCol, FontSize: 10, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				})
			}
			rows = append(rows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		return core.Scroll{
			Style:    core.Style{MaxHeight: core.Pt(430)},
			Children: []core.Node{core.View{Style: core.Style{Gap: 8}, Children: append([]core.Node{headerStrip}, rows...)}},
		}
	}

	body := core.Dynamic(func(*core.Scope) core.Node {
		_ = a.profileSig.Get()
		_ = a.crystals.Get()
		switch a.realmTab.Get() {
		case 1:
			return buildFactionsTab()
		case 2:
			return buildHomesteadTab()
		case 3:
			return buildLeaderboardsTab()
		case 4:
			return buildCodexTab()
		default:
			return buildPvPTab()
		}
	})

	return a.creamPanelWindow(
		"realm", "realm-modal", "realm-titlebar", "realm-close",
		"荣耀殿堂",
		func() string {
			rm := a.liveRealmView()
			if rm == nil {
				return "PvP 竞技 · 阵营声望 · 星穹庄园 · 全服排行 · 博物图鉴 · 按 F9 开关"
			}
			rk := progression.PvPRankNames[min(int(rm.PvPRank), len(progression.PvPRankNames)-1)]
			return fmt.Sprintf("PvP %s (%d分) · 庄园 Lv.%d (繁荣 %d) · 战力榜 #%d · 图鉴 %d/8 · 按 F9 开关", rk, rm.ArenaRating, max(uint8(1), rm.HomeLevel), rm.HomeProsperity, max(uint8(1), rm.SelfRanks[0]), bits.OnesCount16(rm.CodexUnlockedMask&0xff))
		},
		[]creamTabSpec{
			{testID: "realm-tab-0", label: "PvP 竞技", active: func() bool { return a.realmTab.Get() == 0 }, onTap: func() { a.realmTab.Set(0) }},
			{testID: "realm-tab-1", label: "阵营声望", active: func() bool { return a.realmTab.Get() == 1 }, onTap: func() { a.realmTab.Set(1) }},
			{testID: "realm-tab-2", label: "星穹庄园", active: func() bool { return a.realmTab.Get() == 2 }, onTap: func() { a.realmTab.Set(2) }},
			{testID: "realm-tab-3", label: "全服排行", active: func() bool { return a.realmTab.Get() == 3 }, onTap: func() { a.realmTab.Set(3) }},
			{testID: "realm-tab-4", label: "博物图鉴", active: func() bool { return a.realmTab.Get() == 4 }, onTap: func() { a.realmTab.Set(4) }},
		},
		920, 590, core.Point{},
		func() { a.realmOpen.Set(false) },
		body,
	)
}
