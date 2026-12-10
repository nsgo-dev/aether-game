package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type dungeonWingMeta struct {
	wingIdx   uint8
	title     string
	subtitle  string
	bossTitle string
	req       string
	art       string
	accent    core.Color
	mechanics string
}

var dungeonWingMetas = [3]dungeonWingMeta{
	{
		wingIdx:   0,
		title:     "潮汐神殿 · 以太尖塔",
		subtitle:  "沉没神殿 · 5 人秘境",
		bossTitle: "潮汐女妖 · 艾瑟琳",
		req:       "推荐 Lv.1+",
		art:       "dungeon_0.jpg",
		accent:    core.RGB(0x0284c7),
		mechanics: "P1 奥术洪流需打断 · 躲避虚空裂隙 · P2 分摊圣殿星阵",
	},
	{
		wingIdx:   1,
		title:     "寒霜圣殿",
		subtitle:  "永冻冰晶 · 5 人秘境",
		bossTitle: "极寒主宰 · 冰霜女王",
		req:       "推荐 Lv.3+",
		art:       "dungeon_1.jpg",
		accent:    core.RGB(0x0891b2),
		mechanics: "优先转火冰霜晶柱 · 驱散霜蚀诅咒 · P2 极寒冰环爆发",
	},
	{
		wingIdx:   2,
		title:     "星陨圣殿",
		subtitle:  "天穹星阵 · 5 人秘境",
		bossTitle: "星穹裁决者",
		req:       "推荐 Lv.5+",
		art:       "dungeon_3.jpg",
		accent:    core.RGB(0x7c3aed),
		mechanics: "击破星陨法球 · 打断星穹审判 · 高频分摊与大范围躲避",
	},
}

type dungeonDiffMeta struct {
	diff    uint8
	label   string
	tag     string
	hpMult  float64
	rewMult float64
	accent  core.Color
}

var dungeonDiffMetas = [3]dungeonDiffMeta{
	{diff: 0, label: "普通", tag: "1.0×", hpMult: 1.0, rewMult: 1.0, accent: core.RGB(0x15803d)},
	{diff: 1, label: "英雄", tag: "1.55×", hpMult: 1.55, rewMult: 1.5, accent: core.RGB(0x1d4ed8)},
	{diff: 2, label: "史诗 M+", tag: "2.2×", hpMult: 2.2, rewMult: 2.25, accent: core.RGB(0x7e22ce)},
}

func formatClearTime(sec uint16) string {
	if sec == 0 {
		return "--:--"
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func minNonZeroU16(vals ...uint16) uint16 {
	var best uint16
	for _, v := range vals {
		if v > 0 && (best == 0 || v < best) {
			best = v
		}
	}
	return best
}

func dungeonDifficultyLabel(diff uint8) string {
	if int(diff) < len(dungeonDiffMetas) {
		return dungeonDiffMetas[diff].label
	}
	return dungeonDiffMetas[0].label
}

func dungeonWingDisplayName(wing uint8) string {
	if int(wing) < len(dungeonWingMetas) {
		return dungeonWingMetas[wing].title
	}
	return dungeonWingMetas[0].title
}

func (a *clientApp) dungeonEncounterForWing(wing int) data.EncounterDef {
	if wing < 0 || wing >= len(a.bundle.Encounters.Encounters) {
		wing = 0
	}
	return a.bundle.EncounterByIndex(uint8(wing))
}

func (a *clientApp) lfgModal() core.Node {
	// Precompute real droppable item preview lists for all 3 wings from data/loot.yaml.
	var wingLoot [3][]string
	for w := range 3 {
		enc := a.dungeonEncounterForWing(w)
		items := a.bundle.LootPreviewItems(enc.LootTable)
		if len(items) > 8 {
			items = items[:8]
		}
		wingLoot[w] = items
	}

	roleBtn := func(testID, label string, sig *core.Signal[bool]) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { sig.Set(!sig.Get()) },
			StyleFunc: func() core.Style {
				on := sig.Get()
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if on {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.6
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 10,
					Padding:      core.Symmetric(7, 8),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if sig.Get() {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	diffBtns := make([]core.Node, len(dungeonDiffMetas))
	for i, dm := range dungeonDiffMetas {
		d := dm
		diffBtns[i] = base.Button{
			TestID:  fmt.Sprintf("lfg-diff-%d", d.diff),
			OnPress: func(core.PressEvent) { a.lfgDifficulty.Set(d.diff) },
			StyleFunc: func() core.Style {
				sel := a.lfgDifficulty.Get() == d.diff
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if sel {
					bg = aeCreamSelBg
					border = d.accent
					bw = 1.8
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 10,
					Padding:      core.Symmetric(7, 10),
					AlignItems:   core.AlignCenter,
					Gap:          1,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: d.label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.lfgDifficulty.Get() == d.diff {
							col = d.accent
						}
						return core.Style{Color: col, FontSize: 12.5, FontWeight: core.FontWeightBold}
					},
				},
				core.Text{
					Content: "首领 " + d.tag,
					Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10},
				},
			},
		}
	}

	wingRows := make([]core.Node, len(dungeonWingMetas))
	for i, wm := range dungeonWingMetas {
		idx := i
		meta := wm
		wingRows[i] = base.Button{
			TestID:  fmt.Sprintf("lfg-act-%d", idx),
			OnPress: func(core.PressEvent) { a.lfgSelected.Set(idx) },
			StyleFunc: func() core.Style {
				sel := a.lfgSelected.Get() == idx
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if sel {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.8
				}
				return core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 12,
					Padding:      core.Symmetric(10, 12),
					Gap:          11,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:        core.Pt(50),
						Height:       core.Pt(50),
						CornerRadius: 9,
						BorderWidth:  1.4,
						BorderColor:  meta.accent,
						Overflow:     core.Hidden,
						Background:   aeNavyDark,
					},
					Children: []core.Node{
						core.Image{
							Source: artImageSource(meta.art),
							Style:  core.Style{Width: core.Pt(50), Height: core.Pt(50)},
						},
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: meta.title,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.lfgSelected.Get() == idx {
									col = aeGoldDarkText
								}
								return core.Style{Color: col, FontSize: 13.5, FontWeight: core.FontWeightBold}
							},
						},
						core.Text{
							Content: meta.bossTitle + " · " + meta.req,
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
						},
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								diff := int(a.lfgDifficulty.Get())
								if diff < 0 || diff >= 3 {
									diff = 0
								}
								clears := uint16(0)
								best := uint16(0)
								if prof != nil {
									clears = prof.WingClears[idx][diff]
									best = prof.WingBestSec[idx][diff]
								}
								if clears == 0 {
									return fmt.Sprintf("%s：尚未通关", dungeonDifficultyLabel(uint8(diff)))
								}
								return fmt.Sprintf("%s：已通关 %d 次 · 最快 %s", dungeonDifficultyLabel(uint8(diff)), clears, formatClearTime(best))
							},
							Style: core.Style{Color: meta.accent, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
						},
					},
				},
			},
		}
	}

	// Build 8 reusable loot preview icon tiles driven by the active wing's real loot table.
	lootTile := func(slot int) core.Node {
		return core.Show{
			When: func() bool {
				sel := a.lfgSelected.Get()
				if sel < 0 || sel >= len(wingLoot) {
					sel = 0
				}
				return slot < len(wingLoot[sel])
			},
			Then: func(*core.Scope) core.Node {
				getID := func() string {
					sel := a.lfgSelected.Get()
					if sel < 0 || sel >= len(wingLoot) {
						sel = 0
					}
					if slot >= len(wingLoot[sel]) {
						return ""
					}
					return wingLoot[sel][slot]
				}
				return core.View{
					TestID: fmt.Sprintf("lfg-loot-%d", slot),
					OnMouseEnter: func(ev core.MouseEvent) {
						if id := getID(); id != "" {
							a.setHoveredItem(itemHoverTarget{kind: hoverPreviewItem, slotIdx: slot, itemID: id, pos: ev.PagePosition})
						}
					},
					OnMouseMove: func(ev core.MouseEvent) {
						if id := getID(); id != "" {
							a.setHoveredItem(itemHoverTarget{kind: hoverPreviewItem, slotIdx: slot, itemID: id, pos: ev.PagePosition})
						}
					},
					OnMouseLeave: func(core.MouseEvent) {
						a.clearHoveredItem(hoverPreviewItem, slot)
					},
					StyleFunc: func() core.Style {
						id := getID()
						_, border, _ := zhItemRarity(a.bundle, id)
						return core.Style{
							Width:          core.Pt(46),
							Height:         core.Pt(46),
							CornerRadius:   8,
							BorderWidth:    1.6,
							BorderColor:    border,
							Background:     aeNavyDark,
							Overflow:       core.Hidden,
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						}
					},
					Children: []core.Node{
						core.Image{
							SourceFunc: func() core.ImageSource {
								return itemIconSource(getID())
							},
							Style: core.Style{Width: core.Pt(44), Height: core.Pt(44)},
						},
					},
				}
			},
		}
	}

	lootRowTop := make([]core.Node, 4)
	lootRowBot := make([]core.Node, 4)
	for i := range 4 {
		lootRowTop[i] = lootTile(i)
		lootRowBot[i] = lootTile(i + 4)
	}

	leftCol := core.View{
		Style: core.Style{Width: core.Pt(318), Gap: 8},
		Children: append(wingRows,
			core.View{
				Style: creamCardStyle(core.Symmetric(9, 12), 4),
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							prof := a.profileSig.Get()
							total := uint32(0)
							if prof != nil {
								total = prof.Clears
							}
							return fmt.Sprintf("秘境总通关：%d 次 · 通关必得装备与星辉结晶", total)
						},
						Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
					},
					core.Text{
						Content: "也可直接前往主城北部三座传送门按 E 快速开启对应秘境。",
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
					},
				},
			},
			core.Show{
				When: func() bool { return a.lfgQueued.Get() >= 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						TestID: "lfg-queue-banner",
						Style: core.Style{
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Background:     aeNavyDark,
							CornerRadius:   11,
							Padding:        core.Symmetric(8, 12),
							Gap:            8,
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									q := a.lfgQueued.Get()
									if q < 0 || q >= len(dungeonWingMetas) {
										return ""
									}
									return fmt.Sprintf("匹配中：%s（%s）· %ds", dungeonWingMetas[q].title, dungeonDifficultyLabel(a.lfgQueuedDiff), a.lfgElapsed.Get())
								},
								Style: core.Style{Color: aeNavyIvory, FontSize: 11.5, FontWeight: core.FontWeightBold},
							},
							creamLinePillBtn("lfg-cancel-btn", "取消", func() {
								a.lfgQueued.Set(-1)
								a.lfgElapsed.Set(0)
							}),
						},
					}
				},
			},
		),
	}

	rightCol := core.View{
		Style: core.Style{FlexGrow: 1, Gap: 10},
		Children: []core.Node{
			// 3-tier difficulty selector
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 8},
				Children: diffBtns,
			},
			// Encounter details + boss stats + mechanics
			core.View{
				Style: creamCardStyle(core.All(12), 5),
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									sel := a.lfgSelected.Get()
									if sel < 0 || sel >= len(dungeonWingMetas) {
										sel = 0
									}
									return dungeonWingMetas[sel].title
								},
								Style: core.Style{Color: aeNavy, FontSize: 14.5, FontWeight: core.FontWeightBold},
							},
							core.Text{
								ContentFunc: func() string {
									sel := a.lfgSelected.Get()
									enc := a.dungeonEncounterForWing(sel)
									diff := int(a.lfgDifficulty.Get())
									if diff < 0 || diff >= len(dungeonDiffMetas) {
										diff = 0
									}
									hp := int(math.Round(enc.BossMaxHP * dungeonDiffMetas[diff].hpMult))
									return fmt.Sprintf("首领生命 %d", hp)
								},
								Style: core.Style{Color: core.RGB(0xb91c1c), FontSize: 11.5, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							sel := a.lfgSelected.Get()
							if sel < 0 || sel >= len(dungeonWingMetas) {
								sel = 0
							}
							return "机制：" + dungeonWingMetas[sel].mechanics
						},
						Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5},
					},
					core.Text{
						ContentFunc: func() string {
							diff := int(a.lfgDifficulty.Get())
							if diff < 0 || diff >= len(dungeonDiffMetas) {
								diff = 0
							}
							mult := dungeonDiffMetas[diff].rewMult
							xp := int(math.Round(180 * mult))
							gold := int(math.Round(150 * mult))
							shards := 4 + diff*2
							return fmt.Sprintf("预计收益：经验 +%d · 金币 +%d · 星辉结晶 ×%d", xp, gold, shards)
						},
						Style: core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
					},
				},
			},
			// Real loot preview icons from data/loot.yaml
			core.View{
				Style: creamCardStyle(core.Symmetric(10, 12), 7),
				Children: []core.Node{
					core.Text{
						Content: "首领掉落预览（悬停查看属性）",
						Style:   core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
					},
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 8},
						Children: lootRowTop,
					},
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 8},
						Children: lootRowBot,
					},
				},
			},
			// Compact role selector
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					core.Text{Content: "职责", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
					roleBtn("lfg-role-tank", "坦克", a.lfgRoleTank),
					roleBtn("lfg-role-heal", "治疗", a.lfgRoleHeal),
					roleBtn("lfg-role-dps", "输出", a.lfgRoleDPS),
				},
			},
			// Direct Challenge + LFG Matchmaking actions
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{
					base.Button{
						TestID: "lfg-enter-btn",
						OnPress: func(core.PressEvent) {
							sel := a.lfgSelected.Get()
							if sel < 0 || sel >= len(dungeonWingMetas) {
								sel = 0
							}
							diff := a.lfgDifficulty.Get()
							a.appendLocalSystemChat(fmt.Sprintf("已进入秘境：%s（%s）", dungeonWingMetas[sel].title, dungeonDifficultyLabel(diff)))
							a.enterSelectedDungeon(uint8(sel), diff)
						},
						Style: core.Style{
							FlexGrow:       1,
							Background:     aeGold,
							BorderWidth:    1.4,
							BorderColor:    aeGoldDarkText,
							CornerRadius:   999,
							Padding:        core.Symmetric(10, 14),
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{Content: "立即挑战（AI 助战）", Style: core.Style{Color: aeGoldBtnText, FontSize: 13, FontWeight: core.FontWeightBold}},
						},
					},
					core.Show{
						When: func() bool { return a.lfgQueued.Get() < 0 },
						Then: func(*core.Scope) core.Node {
							return navyPillBtn("lfg-queue-btn", "组队匹配", func() {
								sel := a.lfgSelected.Get()
								if sel < 0 || sel >= len(dungeonWingMetas) {
									sel = 0
								}
								a.lfgQueuedDiff = a.lfgDifficulty.Get()
								a.lfgQueued.Set(sel)
								a.lfgElapsed.Set(0)
								a.appendLocalSystemChat(fmt.Sprintf("已加入匹配队列：%s（%s）", dungeonWingMetas[sel].title, dungeonDifficultyLabel(a.lfgQueuedDiff)))
							})
						},
					},
				},
			},
		},
	}

	body := core.View{
		Style: core.Style{Direction: core.Row, Gap: 16},
		Children: []core.Node{
			leftCol,
			rightCol,
		},
	}

	return a.creamPanelWindow(
		"lfg", "lfg-modal", "lfg-titlebar", "lfg-close",
		"副本秘境",
		func() string { return "选择秘境与难度，携 AI 圣殿小队立即出征或组队匹配" },
		nil,
		790, 515, core.Point{},
		func() { a.lfgOpen.Set(false) },
		body,
	)
}

func (a *clientApp) readyCheckOverlay() core.Node {
	return core.View{
		TestID: "ready-check-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x080c1e, 0.45),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(420),
					Background:   core.RGBA(0x0e152c, 0.94),
					BorderWidth:  1.2,
					BorderColor:  core.RGBA(0xf3d48a, 0.65),
					CornerRadius: 18,
					Padding:      core.All(24),
					AlignItems:   core.AlignCenter,
					Gap:          14,
				},
				Children: []core.Node{
					core.Text{Content: "队伍已就绪", Style: core.Style{Color: aeIvory, FontSize: 22, FontWeight: core.FontWeightBold}},
					core.Text{
						ContentFunc: func() string {
							idx := a.lfgReadyIdx.Get()
							if idx < 0 || idx >= len(dungeonWingMetas) {
								return "秘境小队已集结：坦克 · 治疗 · 输出就绪"
							}
							return fmt.Sprintf("「%s · %s」小队已就绪：%s · 治疗 白芷 · 圣殿助战", dungeonWingMetas[idx].title, dungeonDifficultyLabel(a.lfgQueuedDiff), a.activeHeroName())
						},
						Style: core.Style{Color: aeSoft, FontSize: 13},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 12},
						Children: []core.Node{
							base.Button{
								TestID:  "ready-check-decline",
								OnPress: func(core.PressEvent) { a.lfgReadyIdx.Set(-1) },
								Style:   core.Style{BorderWidth: 1, BorderColor: aeGoldText, CornerRadius: 999, Padding: core.Symmetric(9, 22)},
								Children: []core.Node{
									core.Text{Content: "离开队列", Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
							goldPillBtn("ready-check-accept", "进入秘境", func() {
								idx := a.lfgReadyIdx.Get()
								if idx < 0 || idx >= len(dungeonWingMetas) {
									idx = 0
								}
								a.enterSelectedDungeon(uint8(idx), a.lfgQueuedDiff)
							}),
						},
					},
				},
			},
		},
	}
}
