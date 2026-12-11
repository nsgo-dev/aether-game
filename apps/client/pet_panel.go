package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) activePetView() *protocol.PetSystemView {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil
	}
	return prof.Pets
}

func (a *clientApp) sendPetCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: arg})
}

func (a *clientApp) availablePetTreatCount() int {
	total := 0
	for _, id := range progression.PetTreatItems {
		total += a.totalMatCount(id)
	}
	return total
}

func formatBattlePetAura(def progression.BattlePetDef, lv uint8) string {
	sc := progression.BattlePetAuraScale(lv)
	var parts []string
	if def.AuraHP > 0 {
		parts = append(parts, fmt.Sprintf("+%d 生命", int(math.Round(def.AuraHP*sc))))
	}
	if def.AuraPower > 0 {
		parts = append(parts, fmt.Sprintf("+%d 攻击", int(math.Round(def.AuraPower*sc))))
	}
	if def.AuraSpeed > 0 {
		parts = append(parts, fmt.Sprintf("+%.2f 移速", def.AuraSpeed))
	}
	if def.AuraCrit > 0 {
		parts = append(parts, fmt.Sprintf("+%.0f%% 暴击", def.AuraCrit*100))
	}
	if def.AuraCDR > 0 {
		parts = append(parts, fmt.Sprintf("-%.0f%% 冷却", def.AuraCDR*100))
	}
	if len(parts) == 0 {
		return ""
	}
	return " · 光环 " + strings.Join(parts, " / ")
}

func beastStanceLabel(st uint8) string {
	switch st {
	case protocol.BeastStanceDefensive:
		return "防御"
	case protocol.BeastStancePassive:
		return "被动"
	default:
		return "协助"
	}
}

func petRarityColor(r string) (bg, bdr, fg core.Color, label string) {
	switch r {
	case "legendary":
		return core.RGB(0xfef3c7), core.RGB(0xd97706), core.RGB(0x92400e), "传说"
	case "epic":
		return core.RGB(0xf3e8ff), core.RGB(0x9333ea), core.RGB(0x6b21a8), "史诗"
	default:
		return core.RGB(0xe0f2fe), core.RGB(0x0284c7), core.RGB(0x075985), "稀有"
	}
}

func (a *clientApp) petModal() core.Node {
	// ── Tab 0: Battle Pets & Turn-Based Pet Battle Arena ────────────────────────
	battlePetBanner := core.View{
		TestID: "pet-battle-banner",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1.2,
			BorderColor:    aeGoldBorder,
			CornerRadius:   10,
			Padding:        core.Symmetric(6, 12),
			Gap:            10,
		},
		Children: []core.Node{
			core.Text{
				TestID: "pet-battle-summary",
				ContentFunc: func() string {
					pv := a.activePetView()
					if pv == nil {
						return "战斗宠物：未初始化"
					}
					unlocked := 0
					for i := range 6 {
						if pv.UnlockedBattleMask&(1<<i) != 0 {
							unlocked++
						}
					}
					activeName := "未出战"
					auraStr := ""
					if pv.ActiveBattlePet >= 1 && int(pv.ActiveBattlePet) <= len(progression.BattlePetCatalog) {
						def := progression.BattlePetCatalog[pv.ActiveBattlePet-1]
						lv := max(uint8(1), pv.BattleLevels[pv.ActiveBattlePet-1])
						activeName = fmt.Sprintf("%s Lv.%d", def.Name, lv)
						auraStr = formatBattlePetAura(def, lv)
					}
					treats := a.availablePetTreatCount()
					return fmt.Sprintf("图鉴 %d/6 · 出战：%s%s · 胜场 %d · 烹饪口粮 %d", unlocked, activeName, auraStr, pv.DuelWins, treats)
				},
				Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
			},
			base.Button{
				TestID:  "pet-bp-dismiss",
				OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActSummonBattleBase) },
				Style: core.Style{
					Background:   aeCreamPillBg,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 999,
					Padding:      core.Symmetric(4, 10),
				},
				Children: []core.Node{
					core.Text{Content: "收回宠物", Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightBold}},
				},
			},
		},
	}

	// Wild Duel Picker (4 wild arena opponents in a compact 4-card strip)
	wildCards := make([]core.Node, len(progression.WildPetDuelCatalog))
	for i, wd := range progression.WildPetDuelCatalog {
		idx := i
		def := wd
		capStr := ""
		if def.CapturePetID > 0 && int(def.CapturePetID) <= len(progression.BattlePetCatalog) {
			capStr = "·收" + progression.BattlePetCatalog[def.CapturePetID-1].Name
		}
		wildCards[i] = core.View{
			Style: core.Style{
				FlexGrow:       1,
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   9,
				Padding:        core.Symmetric(5, 8),
				Gap:            5,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%s Lv.%d", def.Name, def.Level),
							Style:   core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
						core.Text{
							Content: fmt.Sprintf("%s · %dG%s", def.Element, def.RewardGold, capStr),
							Style:   core.Style{Color: aeTextSubOnCr, FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("pet-duel-start-%d", idx),
					OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActDuelStartBase + uint8(idx)) },
					Style: core.Style{
						Background:   aeGold,
						BorderWidth:  1,
						BorderColor:  aeGoldBorder,
						CornerRadius: 999,
						Padding:      core.Symmetric(3.5, 8),
					},
					Children: []core.Node{
						core.Text{Content: "挑战", Style: core.Style{Color: aeGoldBtnText, FontSize: 9.5, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	duelArenaActive := core.View{
		TestID: "pet-duel-arena",
		Style: core.Style{
			Background:   core.RGB(0x1e1b2e),
			BorderWidth:  1.4,
			BorderColor:  aeGoldBorder,
			CornerRadius: 11,
			Padding:      core.Symmetric(8, 12),
			Gap:          6,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 14},
				Children: []core.Node{
					// My Pet side
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 3},
						Children: []core.Node{
							core.Text{
								TestID: "pet-duel-my-hp",
								ContentFunc: func() string {
									pv := a.activePetView()
									if pv == nil || pv.Duel == nil {
										return ""
									}
									name := "星光幼狐"
									if pv.ActiveBattlePet >= 1 && int(pv.ActiveBattlePet) <= len(progression.BattlePetCatalog) {
										name = progression.BattlePetCatalog[pv.ActiveBattlePet-1].Name
									}
									return fmt.Sprintf("我方 · %s  HP %d/%d", name, pv.Duel.MyHP, pv.Duel.MyMaxHP)
								},
								Style: core.Style{Color: core.RGB(0x86efac), FontSize: 11, FontWeight: core.FontWeightBold},
							},
							core.View{
								Style: core.Style{Height: core.Pt(7), Background: core.RGBA(0xffffff, 0.14), CornerRadius: 4},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											pct := float32(100)
											if pv := a.activePetView(); pv != nil && pv.Duel != nil && pv.Duel.MyMaxHP > 0 {
												pct = float32(pv.Duel.MyHP) * 100 / float32(pv.Duel.MyMaxHP)
											}
											return core.Style{Width: core.Pct(pct), Height: core.Pt(7), Background: core.RGB(0x22c55e), CornerRadius: 4}
										},
									},
								},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							if pv := a.activePetView(); pv != nil && pv.Duel != nil {
								return fmt.Sprintf("VS · R%d", pv.Duel.Turn)
							}
							return "VS"
						},
						Style: core.Style{Color: core.RGB(0xfde047), FontSize: 11.5, FontWeight: core.FontWeightBold},
					},
					// Wild Opponent side
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 3},
						Children: []core.Node{
							core.Text{
								TestID: "pet-duel-wild-hp",
								ContentFunc: func() string {
									pv := a.activePetView()
									if pv == nil || pv.Duel == nil {
										return ""
									}
									return fmt.Sprintf("野生 · %s Lv.%d  HP %d/%d", pv.Duel.WildName, pv.Duel.WildLevel, pv.Duel.WildHP, pv.Duel.WildMaxHP)
								},
								Style: core.Style{Color: core.RGB(0xfca5a5), FontSize: 11, FontWeight: core.FontWeightBold},
							},
							core.View{
								Style: core.Style{Height: core.Pt(7), Background: core.RGBA(0xffffff, 0.14), CornerRadius: 4},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											pct := float32(100)
											if pv := a.activePetView(); pv != nil && pv.Duel != nil && pv.Duel.WildMaxHP > 0 {
												pct = float32(pv.Duel.WildHP) * 100 / float32(pv.Duel.WildMaxHP)
											}
											return core.Style{Width: core.Pct(pct), Height: core.Pt(7), Background: core.RGB(0xef4444), CornerRadius: 4}
										},
									},
								},
							},
						},
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					core.Text{
						TestID: "pet-duel-log",
						ContentFunc: func() string {
							if pv := a.activePetView(); pv != nil && pv.Duel != nil {
								return pv.Duel.LastLog
							}
							return ""
						},
						Style: core.Style{FlexGrow: 1, Color: core.RGB(0xfef3c7), FontSize: 10, FontWeight: core.FontWeightSemibold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 5},
						Children: []core.Node{
							base.Button{
								TestID:  "pet-duel-move-0",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActDuelMoveBase + 0) },
								Style:   core.Style{Background: core.RGB(0x2563eb), CornerRadius: 999, Padding: core.Symmetric(4, 9)},
								Children: []core.Node{
									core.Text{Content: "爪击·蓄力", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "pet-duel-move-1",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActDuelMoveBase + 1) },
								Style:   core.Style{Background: core.RGB(0xd97706), CornerRadius: 999, Padding: core.Symmetric(4, 9)},
								Children: []core.Node{
									core.Text{Content: "元素吐息", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "pet-duel-move-2",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActDuelMoveBase + 2) },
								Style:   core.Style{Background: core.RGB(0x16a34a), CornerRadius: 999, Padding: core.Symmetric(4, 9)},
								Children: []core.Node{
									core.Text{Content: "星光治愈", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "pet-duel-flee",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActDuelFlee) },
								Style:   core.Style{Background: core.RGB(0x475569), CornerRadius: 999, Padding: core.Symmetric(4, 8)},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if pv := a.activePetView(); pv != nil && pv.Duel != nil && pv.Duel.Outcome != 0 {
												return "返回"
											}
											return "脱离"
										},
										Style: core.Style{Color: core.RGB(0xf1f5f9), FontSize: 9.5, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	duelSection := core.Show{
		When: func() bool {
			pv := a.activePetView()
			return pv != nil && pv.Duel != nil
		},
		Then: func(*core.Scope) core.Node { return duelArenaActive },
		Else: func(*core.Scope) core.Node {
			return core.View{
				TestID:   "pet-duel-picker",
				Style:    core.Style{Direction: core.Row, Gap: 6},
				Children: wildCards,
			}
		},
	}

	// 6 Battle Pet Cards in 3 rows × 2 columns (with live scaled stats, XP bar & culinary treat!)
	bpRows := make([]core.Node, 3)
	for row := range 3 {
		pair := make([]core.Node, 2)
		for col := range 2 {
			idx := row*2 + col
			def := progression.BattlePetCatalog[idx]
			rBg, rBdr, rFg, rLabel := petRarityColor(def.Rarity)
			pair[col] = core.View{
				TestID: fmt.Sprintf("pet-bp-card-%d", def.ID),
				StyleFunc: func() core.Style {
					bdr := aeCreamBorder
					bg := aeCreamCard
					if pv := a.activePetView(); pv != nil && pv.ActiveBattlePet == def.ID {
						bdr = aeGoldBorder
						bg = aeCreamAlt
					}
					return core.Style{
						FlexGrow:     1,
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   bg,
						BorderWidth:  1.2,
						BorderColor:  bdr,
						CornerRadius: 10,
						Padding:      core.Symmetric(5, 8),
						Gap:          8,
					}
				},
				Children: []core.Node{
					core.Image{
						Source: petCardIconSource(protocol.PetKindBattlePet, def.ID),
						Style:  core.Style{Width: core.Pt(46), Height: core.Pt(46), CornerRadius: 8},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 2},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											lv := uint8(1)
											if pv := a.activePetView(); pv != nil {
												lv = max(uint8(1), pv.BattleLevels[idx])
											}
											return fmt.Sprintf("%s Lv.%d", def.Name, lv)
										},
										Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{Background: rBg, BorderWidth: 1, BorderColor: rBdr, CornerRadius: 999, Padding: core.Symmetric(1, 5)},
										Children: []core.Node{
											core.Text{Content: rLabel + "·" + def.Element, Style: core.Style{Color: rFg, FontSize: 8.5, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											lv, xp := uint8(1), uint8(0)
											if pv := a.activePetView(); pv != nil {
												lv = max(uint8(1), pv.BattleLevels[idx])
												xp = pv.BattleXPs[idx]
											}
											mhp, atk := progression.BattlePetDuelStats(def, lv)
											return fmt.Sprintf("HP %d / 攻 %d · %d%%", mhp, atk, xp)
										},
										Style: core.Style{Color: core.RGB(0x15803d), FontSize: 9.5, FontWeight: core.FontWeightSemibold, NumberOfLines: 1},
									},
									core.View{
										Style: core.Style{Width: core.Pt(52), Height: core.Pt(5), Background: aeCreamPillBg, CornerRadius: 3, Overflow: core.Hidden},
										Children: []core.Node{
											core.View{
												StyleFunc: func() core.Style {
													xp := uint8(0)
													if pv := a.activePetView(); pv != nil {
														xp = pv.BattleXPs[idx]
													}
													return core.Style{Width: core.Pct(float32(min(uint8(100), xp))), Height: core.Pt(5), Background: core.RGB(0x16a34a)}
												},
											},
										},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									lv := uint8(1)
									if pv := a.activePetView(); pv != nil {
										lv = max(uint8(1), pv.BattleLevels[idx])
									}
									return strings.TrimPrefix(formatBattlePetAura(def, lv), " · ")
								},
								Style: core.Style{Color: aeTextSubOnCr, FontSize: 9.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
							core.Text{
								TestID:      fmt.Sprintf("pet-bp-sources-%d", def.ID),
								ContentFunc: func() string { return a.collectibleSourcesText(def.Sources) },
								Style:       core.Style{Color: aeGoldDarkText, FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
						},
					},
					core.Show{
						When: func() bool {
							pv := a.activePetView()
							return pv != nil && (pv.UnlockedBattleMask&(1<<idx)) != 0
						},
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 3, AlignItems: core.AlignEnd},
								Children: []core.Node{
									base.Button{
										TestID:  fmt.Sprintf("pet-bp-summon-%d", def.ID),
										OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActSummonBattleBase + def.ID) },
										StyleFunc: func() core.Style {
											active := false
											if pv := a.activePetView(); pv != nil {
												active = pv.ActiveBattlePet == def.ID
											}
											if active {
												return core.Style{Background: core.RGB(0x16a34a), CornerRadius: 999, Padding: core.Symmetric(3.5, 10)}
											}
											return core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(3.5, 10)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if pv := a.activePetView(); pv != nil && pv.ActiveBattlePet == def.ID {
														return "已出战"
													}
													return "出战"
												},
												StyleFunc: func() core.Style {
													col := aeGoldBtnText
													if pv := a.activePetView(); pv != nil && pv.ActiveBattlePet == def.ID {
														col = core.RGB(0xffffff)
													}
													return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
												},
											},
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 3},
										Children: []core.Node{
											base.Button{
												TestID:  fmt.Sprintf("pet-bp-feed-%d", def.ID),
												OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActFeedBattleBase + def.ID) },
												Style: core.Style{
													Background:   aeCreamPillBg,
													BorderWidth:  1,
													BorderColor:  aeCreamBorder,
													CornerRadius: 999,
													Padding:      core.Symmetric(2.5, 7),
												},
												Children: []core.Node{
													core.Text{Content: fmt.Sprintf("喂%dG", progression.PetFeedGoldCost), Style: core.Style{Color: aeNavy, FontSize: 9, FontWeight: core.FontWeightBold}},
												},
											},
											base.Button{
												TestID:  fmt.Sprintf("pet-bp-treat-%d", def.ID),
												OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActFeedTreatBase + def.ID) },
												StyleFunc: func() core.Style {
													if a.availablePetTreatCount() > 0 {
														return core.Style{Background: core.RGB(0xd97706), CornerRadius: 999, Padding: core.Symmetric(2.5, 7)}
													}
													return core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(2.5, 7)}
												},
												Children: []core.Node{
													core.Text{
														Content: "加餐",
														StyleFunc: func() core.Style {
															col := aeTextSubOnCr
															if a.availablePetTreatCount() > 0 {
																col = core.RGB(0xffffff)
															}
															return core.Style{Color: col, FontSize: 9, FontWeight: core.FontWeightBold}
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
							return base.Button{
								TestID:  fmt.Sprintf("pet-bp-unlock-%d", def.ID),
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActUnlockBattleBase + def.ID) },
								Style: core.Style{
									Background:   core.RGB(0x7c3aed),
									CornerRadius: 999,
									Padding:      core.Symmetric(5, 11),
								},
								Children: []core.Node{
									core.Text{Content: fmt.Sprintf("领养 %dG", def.PriceGold), Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold}},
								},
							}
						},
					},
				},
			}
		}
		bpRows[row] = core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair}
	}

	battlePetTab := core.View{
		TestID:   "pet-tab-body-battle",
		Style:    core.Style{Gap: 5},
		Children: append([]core.Node{battlePetBanner, duelSection}, bpRows...),
	}

	// ── Tab 1: Hunter Combat Beasts (HP Bar + Stances + Tactical Commands + 4 Beasts) ───
	stanceNames := [3]string{"协助", "防御", "被动"}
	stanceBtns := make([]core.Node, 3)
	for i := range 3 {
		st := uint8(i)
		stanceBtns[i] = base.Button{
			TestID:  fmt.Sprintf("pet-stance-%d", st),
			OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastStanceBase + st) },
			StyleFunc: func() core.Style {
				active := false
				if pv := a.activePetView(); pv != nil {
					active = pv.BeastStance == st
				}
				if active {
					return core.Style{Background: core.RGB(0x0284c7), CornerRadius: 999, Padding: core.Symmetric(4, 10)}
				}
				return core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(4, 10)}
			},
			Children: []core.Node{
				core.Text{
					Content: stanceNames[st],
					StyleFunc: func() core.Style {
						col := aeNavy
						if pv := a.activePetView(); pv != nil && pv.BeastStance == st {
							col = core.RGB(0xffffff)
						}
						return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	beastControlDeck := core.View{
		TestID: "pet-beast-deck",
		Style: core.Style{
			Background:   aeCreamAlt,
			BorderWidth:  1.2,
			BorderColor:  aeGoldBorder,
			CornerRadius: 11,
			Padding:      core.Symmetric(8, 12),
			Gap:          6,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 10},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 4},
						Children: []core.Node{
							core.Text{
								TestID: "pet-beast-status",
								ContentFunc: func() string {
									pv := a.activePetView()
									if pv == nil || pv.ActiveBeast == 0 || int(pv.ActiveBeast) > len(progression.HunterBeastCatalog) {
										return "当前战兽：未召唤（从下方兽栏选择一只猎人战兽出战）"
									}
									def := progression.HunterBeastCatalog[pv.ActiveBeast-1]
									pow := int32(0)
									if prof := a.profileSig.Get(); prof != nil {
										pow = prof.BonusPower
									}
									scaledAtk := def.AttackDmg + int32(math.Round(float64(pow)*0.40))
									statusTag := "姿态：" + beastStanceLabel(pv.BeastStance)
									if pv.BeastMaxHP > 0 && pv.BeastHP <= 0 {
										statusTag = "已倒下 · 点击复苏"
									}
									return fmt.Sprintf("出战战兽：%s（%s） · 生命 %d/%d · 实战攻 %d · %s",
										def.Name, def.Family, pv.BeastHP, pv.BeastMaxHP, scaledAtk, statusTag)
								},
								Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
							},
							// Live Hunter Beast HP Bar
							core.View{
								Style: core.Style{Height: core.Pt(6), Background: aeCreamPillBg, BorderWidth: 0.8, BorderColor: aeCreamBorder, CornerRadius: 3, Overflow: core.Hidden},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											pct := float32(0)
											col := core.RGB(0x16a34a)
											if pv := a.activePetView(); pv != nil && pv.ActiveBeast > 0 && pv.BeastMaxHP > 0 {
												pct = float32(pv.BeastHP) * 100 / float32(pv.BeastMaxHP)
												if pct < 35 {
													col = core.RGB(0xdc2626)
												} else if pct < 65 {
													col = core.RGB(0xd97706)
												}
											}
											return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: col}
										},
									},
								},
							},
						},
					},
					core.View{
						Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
						Children: stanceBtns,
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							base.Button{
								TestID:  "pet-cmd-attack",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastCmdAttack) },
								Style:   core.Style{Background: core.RGB(0xdc2626), CornerRadius: 999, Padding: core.Symmetric(5, 12)},
								Children: []core.Node{
									core.Text{Content: "指令：攻击目标", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "pet-cmd-follow",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastCmdFollow) },
								Style:   core.Style{Background: core.RGB(0x0284c7), CornerRadius: 999, Padding: core.Symmetric(5, 12)},
								Children: []core.Node{
									core.Text{Content: "指令：跟随主人", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "pet-cmd-special",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastCmdSpecial) },
								StyleFunc: func() core.Style {
									if pv := a.activePetView(); pv != nil && pv.BeastSpecCD > 0 {
										return core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(5, 12)}
									}
									return core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(5, 12)}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if pv := a.activePetView(); pv != nil && pv.BeastSpecCD > 0 {
												return fmt.Sprintf("特技冷却 %ds", pv.BeastSpecCD)
											}
											return "释放战兽特技"
										},
										StyleFunc: func() core.Style {
											col := aeGoldBtnText
											if pv := a.activePetView(); pv != nil && pv.BeastSpecCD > 0 {
												col = aeTextSubOnCr
											}
											return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
										},
									},
								},
							},
							base.Button{
								TestID:  "pet-cmd-mend",
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastMend) },
								Style:   core.Style{Background: core.RGB(0x16a34a), CornerRadius: 999, Padding: core.Symmetric(5, 12)},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if pv := a.activePetView(); pv != nil && pv.BeastMaxHP > 0 && pv.BeastHP <= 0 {
												return "复苏战兽 (+60%)"
											}
											return "治疗战兽"
										},
										Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
					base.Button{
						TestID:  "pet-beast-dismiss",
						OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActSummonBeastBase) },
						Style:   core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
						Children: []core.Node{
							core.Text{Content: "收回兽栏", Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}

	beastRows := make([]core.Node, 2)
	for row := range 2 {
		pair := make([]core.Node, 2)
		for col := range 2 {
			idx := row*2 + col
			def := progression.HunterBeastCatalog[idx]
			guardLabel := "护主承伤 15%"
			if def.TauntsBoss {
				guardLabel = "嘲讽 · 护主承伤 35%"
			}
			pair[col] = core.View{
				TestID: fmt.Sprintf("pet-beast-card-%d", def.ID),
				StyleFunc: func() core.Style {
					bdr, bg := aeCreamBorder, aeCreamCard
					if pv := a.activePetView(); pv != nil && pv.ActiveBeast == def.ID {
						bdr, bg = aeGoldBorder, aeCreamAlt
					}
					return core.Style{
						FlexGrow:     1,
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   bg,
						BorderWidth:  1.2,
						BorderColor:  bdr,
						CornerRadius: 11,
						Padding:      core.Symmetric(10, 12),
						Gap:          11,
					}
				},
				Children: []core.Node{
					core.Image{
						Source: petCardIconSource(protocol.PetKindHunterBeast, def.ID),
						Style:  core.Style{Width: core.Pt(56), Height: core.Pt(56), CornerRadius: 10},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 3},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
								Children: []core.Node{
									core.Text{Content: def.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
									core.View{
										Style: core.Style{Background: core.RGB(0xdcfce7), BorderWidth: 1, BorderColor: core.RGB(0x16a34a), CornerRadius: 999, Padding: core.Symmetric(1, 6)},
										Children: []core.Node{
											core.Text{Content: def.Family, Style: core.Style{Color: core.RGB(0x166534), FontSize: 9, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									lv, pow := 1, int32(0)
									if prof := a.profileSig.Get(); prof != nil {
										lv = max(1, int(prof.Level))
										pow = prof.BonusPower
									}
									sHP := def.MaxHP + int32((lv-1)*25)
									sAtk := def.AttackDmg + int32(math.Round(float64(pow)*0.40))
									return fmt.Sprintf("生命 %d · 攻击 %d · %s", sHP, sAtk, guardLabel)
								},
								Style: core.Style{Color: core.RGB(0x0369a1), FontSize: 10, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								Content: fmt.Sprintf("特技【%s】：%s", def.SpecialName, def.SpecialDesc),
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 9.8, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
							},
						},
					},
					core.Show{
						When: func() bool {
							pv := a.activePetView()
							return pv != nil && (pv.TamedBeastMask&(1<<idx)) != 0
						},
						Then: func(*core.Scope) core.Node {
							return base.Button{
								TestID:  fmt.Sprintf("pet-beast-summon-%d", def.ID),
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActSummonBeastBase + def.ID) },
								StyleFunc: func() core.Style {
									if pv := a.activePetView(); pv != nil && pv.ActiveBeast == def.ID {
										return core.Style{Background: core.RGB(0x16a34a), CornerRadius: 999, Padding: core.Symmetric(6, 13)}
									}
									return core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(6, 13)}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if pv := a.activePetView(); pv != nil && pv.ActiveBeast == def.ID {
												return "已出战"
											}
											return "召唤"
										},
										StyleFunc: func() core.Style {
											col := aeGoldBtnText
											if pv := a.activePetView(); pv != nil && pv.ActiveBeast == def.ID {
												col = core.RGB(0xffffff)
											}
											return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
										},
									},
								},
							}
						},
						Else: func(*core.Scope) core.Node {
							return base.Button{
								TestID:  fmt.Sprintf("pet-beast-tame-%d", def.ID),
								OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActTameBeastBase + def.ID) },
								Style:   core.Style{Background: core.RGB(0xb45309), CornerRadius: 999, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: fmt.Sprintf("驯服 %dG", def.TameCost), Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							}
						},
					},
				},
			}
		}
		beastRows[row] = core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: pair}
	}

	hunterBeastTab := core.View{
		TestID:   "pet-tab-body-beast",
		Style:    core.Style{Gap: 10},
		Children: append([]core.Node{beastControlDeck}, beastRows...),
	}

	// ── Tab 2: Timed Combat Summons (Elemental / Turret / Healing Totem / Valkyrie) ─
	summonBanner := core.View{
		TestID: "pet-summon-banner",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1.2,
			BorderColor:    aeGoldBorder,
			CornerRadius:   11,
			Padding:        core.Symmetric(8, 12),
			Gap:            10,
		},
		Children: []core.Node{
			core.Text{
				TestID: "pet-summon-summary",
				ContentFunc: func() string {
					vm := a.hud.Get()
					detail := vm.activeSummonSummary
					if detail == "" {
						detail = "当前无在场召唤物（最多同时存在 2 个 · 支持 HUD 快捷栏一键召唤）"
					}
					return fmt.Sprintf("在场战斗召唤物 %d/2：%s", vm.activeSummonCount, detail)
				},
				Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
			},
			base.Button{
				TestID:  "pet-summon-dismiss-all",
				OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActDismissSummons) },
				Style: core.Style{
					Background:   aeCreamPillBg,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 11),
				},
				Children: []core.Node{
					core.Text{Content: "遣散全部", Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightBold}},
				},
			},
		},
	}

	summonSynergyTags := [4]string{"冰霜反应", "雷电·工程协同", "群疗+疗兽", "炽焰暴击"}
	summonRows := make([]core.Node, 2)
	for row := range 2 {
		pair := make([]core.Node, 2)
		for col := range 2 {
			idx := row*2 + col
			def := progression.CombatSummonCatalog[idx]
			badgeBg := core.RGB(0xe0f2fe)
			badgeFg := core.RGB(0x0369a1)
			if def.IsHealer {
				badgeBg = core.RGB(0xdcfce7)
				badgeFg = core.RGB(0x166534)
			}
			pair[col] = core.View{
				TestID: fmt.Sprintf("pet-summon-card-%d", idx),
				Style: core.Style{
					FlexGrow:     1,
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Background:   aeCreamCard,
					BorderWidth:  1.2,
					BorderColor:  aeCreamBorder,
					CornerRadius: 11,
					Padding:      core.Symmetric(11, 12),
					Gap:          11,
				},
				Children: []core.Node{
					core.Image{
						Source: petCardIconSource(protocol.PetKindSummon, def.ModelID),
						Style:  core.Style{Width: core.Pt(56), Height: core.Pt(56), CornerRadius: 10},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 3},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
								Children: []core.Node{
									core.Text{Content: def.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
									core.View{
										Style: core.Style{Background: badgeBg, CornerRadius: 999, Padding: core.Symmetric(1, 6)},
										Children: []core.Node{
											core.Text{Content: summonSynergyTags[idx], Style: core.Style{Color: badgeFg, FontSize: 8.5, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									val := float64(def.PowerValue)
									engTag := ""
									if prof := a.profileSig.Get(); prof != nil {
										val += float64(prof.BonusPower) * 0.35
										if idx == 1 && prof.Professions != nil && prof.Professions.Levels[data.ProfEngineering] >= 5 {
											val *= 1.25
											engTag = " (工程+25%)"
										}
									}
									return fmt.Sprintf("持续 %ds · 冷却 %ds · 实战效能 %d%s", def.DurationSec, def.CooldownSec, int(math.Round(val)), engTag)
								},
								Style: core.Style{Color: core.RGB(0x7c3aed), FontSize: 10, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								Content: def.Desc,
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 9.8, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
							},
						},
					},
					base.Button{
						TestID:  fmt.Sprintf("pet-summon-cast-%d", idx),
						OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActCastSummonBase + uint8(idx)) },
						StyleFunc: func() core.Style {
							cd := uint8(0)
							if pv := a.activePetView(); pv != nil {
								cd = pv.SummonCDs[idx]
							}
							if cd > 0 {
								return core.Style{Background: aeCreamPillBg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(6, 12)}
							}
							return core.Style{Background: core.RGB(0x7c3aed), CornerRadius: 999, Padding: core.Symmetric(6, 13)}
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if pv := a.activePetView(); pv != nil && pv.SummonCDs[idx] > 0 {
										return fmt.Sprintf("冷却 %ds", pv.SummonCDs[idx])
									}
									return "召唤"
								},
								StyleFunc: func() core.Style {
									col := core.RGB(0xffffff)
									if pv := a.activePetView(); pv != nil && pv.SummonCDs[idx] > 0 {
										col = aeTextSubOnCr
									}
									return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
				},
			}
		}
		summonRows[row] = core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: pair}
	}

	summonTab := core.View{
		TestID:   "pet-tab-body-summon",
		Style:    core.Style{Gap: 10},
		Children: append([]core.Node{summonBanner}, summonRows...),
	}

	body := core.View{
		Style: core.Style{Gap: 6},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.petTab.Get() == 0 },
				Then: func(*core.Scope) core.Node { return battlePetTab },
			},
			core.Show{
				When: func() bool { return a.petTab.Get() == 1 },
				Then: func(*core.Scope) core.Node { return hunterBeastTab },
			},
			core.Show{
				When: func() bool { return a.petTab.Get() == 2 },
				Then: func(*core.Scope) core.Node { return summonTab },
			},
		},
	}

	tabs := []creamTabSpec{
		{testID: "pet-tab-0", label: "战斗宠物", active: func() bool { return a.petTab.Get() == 0 }, onTap: func() { a.petTab.Set(0) }},
		{testID: "pet-tab-1", label: "猎人战兽", active: func() bool { return a.petTab.Get() == 1 }, onTap: func() { a.petTab.Set(1) }},
		{testID: "pet-tab-2", label: "战斗召唤", active: func() bool { return a.petTab.Get() == 2 }, onTap: func() { a.petTab.Set(2) }},
	}

	return a.creamPanelWindow(
		"pet", "pet-modal", "pet-titlebar", "pet-close",
		"伙伴与召唤中心",
		func() string {
			pv := a.activePetView()
			wins := uint16(0)
			if pv != nil {
				wins = pv.DuelWins
			}
			return fmt.Sprintf("战斗宠物对战 · 猎人战兽护主协同 · 限时战斗召唤物 · 宠物对战胜场 %d", wins)
		},
		tabs,
		860, 580, core.Point{},
		func() { a.petOpen.Set(false) },
		body,
	)
}
