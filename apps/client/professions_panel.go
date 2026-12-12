package main

import (
	"fmt"
	"math"
	"strings"
	"time"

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

// professionSkill returns the level, XP and specialization of profession idx. ProfessionView only has room for professions 0..5, so the server also sends every profession in protocol.ExtTagProfessions; that list is preferred, and the fixed view is the fallback for servers that predate it.
func (a *clientApp) professionSkill(idx int) (lv, xp uint16, spec uint8) {
	lv = 1
	prof := a.profileSig.Get()
	if prof == nil || idx < 0 || idx >= int(data.ProfessionCount) {
		return lv, 0, 0
	}
	if payload, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagProfessions); ok {
		if skills, err := protocol.DecodeProfessionSkills(payload); err == nil && idx < len(skills) {
			s := skills[idx]
			return max(1, s.Level), s.XP, s.Spec
		}
	}
	if pv := prof.Professions; pv != nil && idx < len(pv.Levels) {
		return max(1, pv.Levels[idx]), pv.XPs[idx], pv.Specs[idx]
	}
	return lv, 0, 0
}

// professionSpecArg is the CmdProfessionAction argument that selects spec (0 clears it) for profession idx; professions 6 and 7 use the high range because 140 + 6*3 would run into the batch-craft range.
func professionSpecArg(idx int, spec uint8) uint8 {
	if idx >= 6 {
		return protocol.ProfActSetSpecHiBase + uint8(idx-6)*3 + spec
	}
	return protocol.ProfActSetSpecBase + uint8(idx)*3 + spec
}

// professionTabOrder lists the workshop tabs: the three gathering professions first, then the five crafts.
var professionTabOrder = [data.ProfessionCount]uint8{data.ProfMining, data.ProfHerbalism, data.ProfFishing, data.ProfAlchemy, data.ProfBlacksmithing, data.ProfEngineering, data.ProfCooking, data.ProfArtificing}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"prof.tab.0":      "采矿",
		"prof.tab.1":      "炼金",
		"prof.tab.2":      "锻造",
		"prof.tab.3":      "工程",
		"prof.tab.4":      "烹饪",
		"prof.tab.5":      "魔导",
		"prof.tab.6":      "采药",
		"prof.tab.7":      "渔猎",
		"prof.node-req":   "%s · 需%s Lv.%d（当前 Lv.%d）%s",
		"prof.node-dist":  " · 距 %dm",
		"prof.node-yield": "产出：%s ×%d~%d · 暴击附赠 %s · 熟练度 +%d（提升几率 %d%%）· %d 秒再生",
		"prof.gather-sum": "可采集 %d/%d · 靠近按 %s 也可直接采集",
		"prof.subtitle":   "累计采集 %d 次 · 累计制造 %d 件 · %d 项专业配方",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"prof.tab.0":      "Mining",
		"prof.tab.1":      "Alchemy",
		"prof.tab.2":      "Smithing",
		"prof.tab.3":      "Engineering",
		"prof.tab.4":      "Cooking",
		"prof.tab.5":      "Artificing",
		"prof.tab.6":      "Herbalism",
		"prof.tab.7":      "Fishing",
		"prof.node-req":   "%s · needs %s %d (yours %d)%s",
		"prof.node-dist":  " · %dm away",
		"prof.node-yield": "Yields %s ×%d-%d · crit bonus %s · +%d skill XP (%d%% skill-up chance) · respawns in %d s",
		"prof.gather-sum": "%d/%d nodes ready · press %s next to a node to gather",
		"prof.subtitle":   "%d gathered · %d crafted · %d profession recipes",
	})
}

// gatherResetUsed reports whether the server says today's (UTC) gathering node refresh is already spent.
// nextDailyReset is the next UTC midnight after now, when the server rolls progression.DailyCycleKey and the daily node refresh comes back.
func nextDailyReset(now time.Time) time.Time {
	day := now.UTC().Truncate(24 * time.Hour)
	return day.Add(24 * time.Hour)
}

func (a *clientApp) gatherResetUsed() bool {
	pv := a.activeProfessions()
	return pv != nil && pv.GatherResetUsed
}

func (a *clientApp) sendProfessionCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: arg})
}

// sendProfessionCraft asks the server to craft recipe idx times (1, 3 or 5); recipes 32 and up use the high craft ranges (protocol.ProfessionCraftArg).
func (a *clientApp) sendProfessionCraft(idx, times int) {
	if arg, ok := protocol.ProfessionCraftArg(idx, times); ok {
		a.sendProfessionCmd(arg)
	}
}

// totalMatCount returns Bag + Warehouse combined stock so the Professions UI
// matches server-authoritative Reagent Bank crafting.
func (a *clientApp) totalMatCount(itemID string) int {
	prof := a.profileSig.Get()
	if prof == nil {
		return 0
	}
	n := 0
	for _, bi := range prof.Bag {
		if bi.ItemID == itemID {
			n += int(bi.Count)
		}
	}
	for _, bi := range prof.Bank {
		if bi.ItemID == itemID {
			n += int(bi.Count)
		}
	}
	return n
}

func (a *clientApp) effectiveRecipeGold(rec data.ProfessionRecipeDef) int {
	cost := rec.GoldCost
	if cost <= 0 {
		return 0
	}
	pv := a.activeProfessions()
	if pv == nil {
		return cost
	}
	profIdx := rec.Profession % data.ProfessionCount
	spec := pv.Specs[profIdx]
	switch {
	case profIdx == data.ProfAlchemy && spec == 2:
		return max(1, (cost*70+50)/100)
	case profIdx == data.ProfBlacksmithing && spec == 2:
		return max(1, (cost*75+50)/100)
	case profIdx == data.ProfCooking && spec == 2:
		return max(1, (cost*70+50)/100)
	default:
		return cost
	}
}

func (a *clientApp) professionPassiveSummaryText() string {
	pv := a.activeProfessions()
	if pv == nil {
		return "专业属性被动：提升制造熟练度可永久增强生命、法力、攻击、暴击、移速与元素反应"
	}
	lvlBonus := func(idx uint8) float64 {
		if pv.Levels[idx] <= 1 {
			return 0
		}
		return float64(pv.Levels[idx] - 1)
	}
	alch := lvlBonus(data.ProfAlchemy)
	bs := lvlBonus(data.ProfBlacksmithing)
	eng := lvlBonus(data.ProfEngineering)
	cook := lvlBonus(data.ProfCooking)
	art := lvlBonus(data.ProfArtificing)

	alchM := 1.0
	if pv.Specs[data.ProfAlchemy] == 1 {
		alchM = 1.25
	}
	bsPowM, bsHP := 1.0, 0.0
	if pv.Specs[data.ProfBlacksmithing] == 1 {
		bsPowM = 1.25
	} else if pv.Specs[data.ProfBlacksmithing] == 2 {
		bsHP = bs * 3.0
	}
	engCrit, engCDM := 0.0, 1.0
	if pv.Specs[data.ProfEngineering] == 1 {
		engCrit = 1.0
	} else if pv.Specs[data.ProfEngineering] == 2 {
		engCDM = 2.0
	}
	cookM := 1.0
	if pv.Specs[data.ProfCooking] == 2 {
		cookM = 1.25
	}
	artReactM, artPowM := 1.0, 1.0
	if pv.Specs[data.ProfArtificing] == 1 {
		artReactM = 1.25
	} else if pv.Specs[data.ProfArtificing] == 2 {
		artPowM = 1.30
	}

	hp := int(math.Round(alch*4.0*alchM + cook*5.0*cookM + bsHP))
	mp := int(math.Round(alch * 2.0 * alchM))
	pow := bs*1.5*bsPowM + art*1.0*artPowM
	crit := eng*0.2 + engCrit
	cdr := eng * 0.1 * engCDM
	react := art * 1.0 * artReactM
	return fmt.Sprintf("专业总被动：生命 +%d · 法力 +%d · 攻击 +%.1f · 暴击 +%.1f%% · 冷却 -%.1f%% · 反应 +%.0f%%",
		hp, mp, pow, crit, cdr, react)
}

func gatherKindBadge(kind world.GatherKind) (label string, bg, bdr, fg core.Color) {
	switch kind {
	case world.GatherOre:
		return "采矿", aeAmber100, aeAmber600, aeAmber800
	case world.GatherHerb:
		return "采药", aeGreen100, aeGreen600, aeGreen800
	case world.GatherFish:
		return "垂钓", aeSky100, aeSky600, aeSky800
	default:
		return "灵材", aePurple100, aeViolet600, aeViolet800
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
				// Keeps the painted icon's natural size out of the scroll content width.
				Overflow: core.Hidden,
			},
			Children: []core.Node{
				core.Image{
					Source: itemIconSource(itemID),
					Style:  core.Style{Width: core.Pt(19), Height: core.Pt(19), CornerRadius: 4},
				},
				core.Text{
					ContentFunc: func() string {
						return fmt.Sprintf("%s %d", zhItemByID(a.bundle, itemID), a.totalMatCount(itemID))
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

	specPill := func(specID uint8) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("prof-spec-%d", specID),
			OnPress: func(core.PressEvent) {
				idx := a.profTab.Get()
				if idx < 0 || idx >= int(data.ProfessionCount) {
					return
				}
				next := specID
				if _, _, cur := a.professionSkill(idx); cur == specID {
					next = 0 // clicking active spec toggles off
				}
				a.sendProfessionCmd(professionSpecArg(idx, next))
			},
			StyleFunc: func() core.Style {
				_, _, cur := a.professionSkill(a.profTab.Get())
				active := cur == specID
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
					Padding:      core.Symmetric(2, 9),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						idx := a.profTab.Get()
						if idx < 0 || idx >= int(data.ProfessionCount) {
							idx = 0
						}
						sp := data.ProfessionCatalog[idx].Specs[specID-1]
						if _, _, cur := a.professionSkill(idx); cur == specID {
							return "✓ " + sp.Name
						}
						return sp.Name
					},
					StyleFunc: func() core.Style {
						col := aeNavy
						if _, _, cur := a.professionSkill(a.profTab.Get()); cur == specID {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	// Mastery Header Bar for the currently selected profession (0..5)
	masteryHeader := core.View{
		TestID: "prof-mastery-bar",
		Style: core.Style{
			Background:   aeCreamAlt,
			BorderWidth:  1.2,
			BorderColor:  aeGoldBorder,
			CornerRadius: 11,
			Padding:      core.Symmetric(7, 12),
			Gap:          5,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 10},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 4},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									core.Text{
										TestID: "prof-active-title",
										ContentFunc: func() string {
											idx := a.profTab.Get()
											if idx < 0 || idx >= int(data.ProfessionCount) {
												idx = 0
											}
											meta := data.ProfessionCatalog[idx]
											lv, xp, _ := a.professionSkill(idx)
											need := progression.ProfessionXPForNext(lv)
											return fmt.Sprintf("%s · %s Lv.%d / 100（熟练度 %d/%d）",
												meta.Name, progression.ProfessionRankTitle(lv), lv, xp, need)
										},
										Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
									},
									// Compact XP Progress Bar
									core.View{
										Style: core.Style{
											Width:        core.Pt(110),
											Height:       core.Pt(7),
											Background:   aeCreamPillBg,
											BorderWidth:  0.8,
											BorderColor:  aeCreamBorder,
											CornerRadius: 4,
											Overflow:     core.Hidden,
										},
										Children: []core.Node{
											core.View{
												StyleFunc: func() core.Style {
													idx := a.profTab.Get()
													if idx < 0 || idx >= int(data.ProfessionCount) {
														idx = 0
													}
													lv, xp, _ := a.professionSkill(idx)
													need := max(uint16(1), progression.ProfessionXPForNext(lv))
													pct := min(1.0, float64(xp)/float64(need))
													if lv >= progression.MaxProfessionLevel {
														pct = 1.0
													}
													return core.Style{
														Width:      core.Pt(core.Points(110.0 * pct)),
														Height:     core.Pt(7),
														Background: core.RGB(data.ProfessionCatalog[idx].AccentRGB),
													}
												},
											},
										},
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
									if _, _, spec := a.professionSkill(idx); spec >= 1 && spec <= 2 {
										sp := meta.Specs[spec-1]
										return fmt.Sprintf("被动「%s」：%s ｜ 专精「%s」：%s", meta.PassiveName, meta.PassiveDesc, sp.Name, sp.Desc)
									}
									return fmt.Sprintf("专业被动「%s」：%s", meta.PassiveName, meta.PassiveDesc)
								},
								Style: core.Style{Color: aeGreen700, FontSize: 10, FontWeight: core.FontWeightSemibold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Show{
								When: func() bool { return data.IsGatheringProfession(uint8(a.profTab.Get())) },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "prof-refresh-nodes-btn",
										OnPress: func(core.PressEvent) {
											if a.gatherResetUsed() {
												return
											}
											a.sendProfessionCmd(protocol.ProfActResetGather)
										},
										StyleFunc: func() core.Style {
											bg := aeCreamCard
											if a.gatherResetUsed() {
												bg = aeCreamPillBg
											}
											return core.Style{
												Background:   bg,
												BorderWidth:  1,
												BorderColor:  aeGoldBorder,
												CornerRadius: 999,
												Padding:      core.Symmetric(5, 11),
											}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if a.gatherResetUsed() {
														now := a.serverTick()
														return "今日已刷新 · " + formatTimeLeft(nextDailyReset(now), now) + "后重置"
													}
													return "巡回刷新资源点（今日 1 次）"
												},
												Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold},
											},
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
			},
			// Specialization selector row
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Text{Content: "专业专精方向：", Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightBold}},
							specPill(1),
							specPill(2),
						},
					},
					core.Text{
						Content: "已联动背包 + 仓库原料 · 制造自动扣取",
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 9.5, FontWeight: core.FontWeightSemibold},
					},
				},
			},
		},
	}

	// Sub-toolbar for Tab 0 (Gathering category filters)
	gatherFilterBtn := func(val int, label string) core.Node {
		return base.Button{
			TestID:  fmt.Sprintf("prof-gfilter-%d", val+1),
			OnPress: func(core.PressEvent) { a.profGatherFilter.Set(val) },
			StyleFunc: func() core.Style {
				active := a.profGatherFilter.Get() == val
				bg := aeCreamCard
				bdr := aeCreamBorder
				if active {
					bg = aeNavy
					bdr = aeGoldBorder
				}
				return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(2, 10)}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.profGatherFilter.Get() == val {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	gatherToolbar := core.View{
		Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
				Children: []core.Node{
					gatherFilterBtn(-1, "全部资源点"),
					gatherFilterBtn(int(world.GatherOre), "采矿"),
					gatherFilterBtn(int(world.GatherHerb), "采药"),
					gatherFilterBtn(int(world.GatherFish), "垂钓"),
					gatherFilterBtn(int(world.GatherEssence), "灵材/狩猎"),
				},
			},
			core.Text{
				ContentFunc: func() string {
					ready := len(world.GatherNodes)
					if pv := a.activeProfessions(); pv != nil {
						ready = len(world.GatherNodes) - popcount16(pv.GatheredMask&((1<<uint(len(world.GatherNodes)))-1))
					}
					return a.tr("prof.gather-sum", ready, len(world.GatherNodes), a.inputHint("interact"))
				},
				Style: core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
			},
		},
	}

	// Gathering tabs: every overworld resource node (filterable, with distance, skill requirement and map pin tracking).
	gatherRows := make([]core.Node, len(world.GatherNodes))
	for i, gn := range world.GatherNodes {
		idx := i
		node := gn
		nodeProf := progression.GatherProfession(node.Skill)
		kLbl, kBg, kBdr, kFg := gatherKindBadge(node.Kind)
		gatherRows[i] = core.Show{
			When: func() bool {
				f := a.profGatherFilter.Get()
				return f < 0 || f == int(node.Kind)
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("gather-node-%d", idx),
					StyleFunc: func() core.Style {
						harvested := false
						if pv := a.activeProfessions(); pv != nil {
							harvested = pv.GatheredMask&(1<<uint(idx)) != 0
						}
						bg := aeCreamCard
						if harvested {
							bg = aeCreamBg
						}
						return core.Style{
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Background:     bg,
							BorderWidth:    1,
							BorderColor:    aeCreamBorder,
							CornerRadius:   11,
							Padding:        core.Symmetric(6, 11),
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
													ContentFunc: func() string {
														distTxt := ""
														if hx, _, hz, ok := a.localHeroPos(); ok {
															d := int(math.Round(math.Hypot(float64(hx-node.X), float64(hz-node.Z))))
															distTxt = a.tr("prof.node-dist", d)
														}
														lv, _, _ := a.professionSkill(int(nodeProf))
														return a.tr("prof.node-req", node.ZoneName, a.tr(fmt.Sprintf("prof.tab.%d", nodeProf)), node.ReqSkill, lv, distTxt)
													},
													StyleFunc: func() core.Style {
														col := aeTextMutedOnCr
														if lv, _, _ := a.professionSkill(int(nodeProf)); lv < node.ReqSkill {
															col = aeAmber700
														}
														return core.Style{Color: col, FontSize: 10}
													},
												},
											},
										},
										core.Text{
											ContentFunc: func() string {
												lv, _, _ := a.professionSkill(int(nodeProf))
												return a.tr("prof.node-yield",
													zhItemByID(a.bundle, node.ItemID), node.MinQty, node.MaxQty,
													zhItemByID(a.bundle, node.BonusItem), node.SkillXP,
													data.SkillUpChancePct(lv, node.ReqSkill), node.RespawnSec)
											},
											Style: core.Style{Color: aeTextSubOnCr, FontSize: 10},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID: fmt.Sprintf("gather-track-%d", idx),
									OnPress: func(core.PressEvent) {
										a.mapPinX.Set(node.X)
										a.mapPinZ.Set(node.Z)
										a.mapPinActive.Set(true)
										a.appendLocalSystemChat(fmt.Sprintf("已在地图标点追踪采集点「%s」(%.0f, %.0f)", node.Name, node.X, node.Z))
									},
									Style: core.Style{
										Background:   aeCreamAlt,
										BorderWidth:  1,
										BorderColor:  aeGoldBorder,
										CornerRadius: 999,
										Padding:      core.Symmetric(5, 10),
									},
									Children: []core.Node{
										core.Text{Content: "追踪", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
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
										return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 13)}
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
						},
					},
				}
			},
		}
	}

	gatheringTabBody := core.View{
		Style: core.Style{Gap: 6},
		Children: []core.Node{
			gatherToolbar,
			core.Scroll{
				TestID: "prof-gather-scroll",
				Style:  core.Style{Height: core.Pt(288)},
				Children: []core.Node{
					core.View{Style: core.Style{Gap: 6}, Children: gatherRows},
				},
			},
		},
	}

	// Crafting tabs: the recipes of the selected crafting profession (Reagent Bank enabled).
	canCraftRecipe := func(rec data.ProfessionRecipeDef, times int) bool {
		if a.totalGold() < a.effectiveRecipeGold(rec)*times {
			return false
		}
		if lv, _, _ := a.professionSkill(int(rec.Profession)); lv < rec.ReqLevel {
			return false
		}
		for _, ing := range rec.Inputs {
			if a.totalMatCount(ing.ItemID) < ing.Count*times {
				return false
			}
		}
		return true
	}

	craftToolbar := core.View{
		Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
		Children: []core.Node{
			core.Text{
				TestID:      "prof-passive-summary",
				ContentFunc: func() string { return a.professionPassiveSummaryText() },
				Style:       core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
			},
			base.Button{
				TestID:  "prof-craftable-only",
				OnPress: func(core.PressEvent) { a.profCraftOnly.Set(!a.profCraftOnly.Get()) },
				StyleFunc: func() core.Style {
					on := a.profCraftOnly.Get()
					bg := aeCreamCard
					bdr := aeCreamBorder
					if on {
						bg = aeNavy
						bdr = aeGoldBorder
					}
					return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(2, 10)}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							if a.profCraftOnly.Get() {
								return "✓ 仅显示可制造"
							}
							return "仅显示可制造"
						},
						StyleFunc: func() core.Style {
							col := aeNavy
							if a.profCraftOnly.Get() {
								col = aeGoldText
							}
							return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
						},
					},
				},
			},
		},
	}

	recipeCards := make([]core.Node, len(data.ProfessionRecipes))
	for i, r := range data.ProfessionRecipes {
		idx := i
		rec := r
		_, rarBdr, _ := zhItemRarity(a.bundle, rec.OutputItem)

		recipeCards[i] = core.Show{
			When: func() bool {
				if a.profTab.Get() != int(rec.Profession) {
					return false
				}
				if a.profCraftOnly.Get() && !canCraftRecipe(rec, 1) {
					return false
				}
				return true
			},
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
						Padding:        core.Symmetric(7, 11),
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
												core.Text{Content: rec.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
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
											Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
										},
										core.Text{
											ContentFunc: func() string {
												var parts []string
												for _, ing := range rec.Inputs {
													have := a.totalMatCount(ing.ItemID)
													parts = append(parts, fmt.Sprintf("%s %d/%d", zhItemByID(a.bundle, ing.ItemID), have, ing.Count))
												}
												effGold := a.effectiveRecipeGold(rec)
												goldTxt := fmt.Sprintf("%d 金", effGold)
												if effGold < rec.GoldCost {
													goldTxt = fmt.Sprintf("%d 金(专精折)", effGold)
												}
												return fmt.Sprintf("材料：%s · 费用 %s", strings.Join(parts, " + "), goldTxt)
											},
											StyleFunc: func() core.Style {
												col := aeGreen700
												if !canCraftRecipe(rec, 1) {
													col = aeAmber700
												}
												return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightSemibold}
											},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
							Children: []core.Node{
								base.Button{
									TestID:  fmt.Sprintf("prof-craft-%d", idx),
									OnPress: func(core.PressEvent) { a.sendProfessionCraft(idx, 1) },
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										if canCraftRecipe(rec, 1) {
											bg = aeNavy
										}
										return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 11)}
									},
									Children: []core.Node{
										core.Text{
											Content: "制造 ×1",
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if canCraftRecipe(rec, 1) {
													col = aeNavyIvory
												}
												return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
								base.Button{
									TestID:  fmt.Sprintf("prof-craft3-%d", idx),
									OnPress: func(core.PressEvent) { a.sendProfessionCraft(idx, 3) },
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										bdr := aeCreamBorder
										if canCraftRecipe(rec, 3) {
											bg = aeGold
											bdr = aeGoldBorder
										}
										return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(5, 9)}
									},
									Children: []core.Node{
										core.Text{
											Content: "×3",
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if canCraftRecipe(rec, 3) {
													col = aeGoldBtnText
												}
												return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
											},
										},
									},
								},
								base.Button{
									TestID:  fmt.Sprintf("prof-craft5-%d", idx),
									OnPress: func(core.PressEvent) { a.sendProfessionCraft(idx, 5) },
									StyleFunc: func() core.Style {
										bg := aeCreamPillBg
										bdr := aeCreamBorder
										if canCraftRecipe(rec, 5) {
											bg = aeTeal700
											bdr = aeTeal500
										}
										return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(5, 9)}
									},
									Children: []core.Node{
										core.Text{
											Content: "×5",
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if canCraftRecipe(rec, 5) {
													col = aeTeal50
												}
												return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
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
		Style: core.Style{Gap: 6},
		Children: []core.Node{
			craftToolbar,
			core.Scroll{
				TestID: "prof-craft-scroll",
				Style:  core.Style{Height: core.Pt(288)},
				Children: []core.Node{
					core.View{
						TestID:   "prof-craft-list",
						Style:    core.Style{Gap: 6},
						Children: recipeCards,
					},
				},
			},
		},
	}

	body := core.View{
		Style: core.Style{Gap: 7},
		Children: []core.Node{
			masteryHeader,
			matStockStrip,
			core.Show{
				When: func() bool { return data.IsGatheringProfession(uint8(a.profTab.Get())) },
				Then: func(*core.Scope) core.Node { return gatheringTabBody },
				Else: func(*core.Scope) core.Node { return craftingTabBody },
			},
		},
	}

	// Tab test IDs keep the profession index (prof-tab-6 is Herbalism) while the strip shows the gathering professions first.
	tabs := make([]creamTabSpec, len(professionTabOrder))
	for i, prof := range professionTabOrder {
		idx := int(prof)
		tabs[i] = creamTabSpec{
			testID: fmt.Sprintf("prof-tab-%d", idx),
			label:  tr(fmt.Sprintf("prof.tab.%d", idx)),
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
			return a.tr("prof.subtitle", gCnt, cCnt, len(data.ProfessionRecipes))
		},
		tabs,
		860, 588, core.Point{},
		func() { a.profOpen.Set(false) },
		body,
	)
}
