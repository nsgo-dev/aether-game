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
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const lfgSelectRandom = -1

type dungeonWingMeta struct {
	wingIdx   uint8
	title     string
	shortName string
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
		shortName: "潮汐神殿",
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
		shortName: "寒霜圣殿",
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
		shortName: "星陨圣殿",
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

var dungeonDiffMetas = [4]dungeonDiffMeta{
	{diff: 0, label: "普通", tag: "1.0×", hpMult: 1.0, rewMult: 1.0, accent: core.RGB(0x15803d)},
	{diff: 1, label: "英雄", tag: "1.5×", hpMult: 1.5, rewMult: 1.55, accent: core.RGB(0x1d4ed8)},
	{diff: 2, label: "史诗", tag: "2.2×", hpMult: 2.2, rewMult: 2.25, accent: core.RGB(0x7e22ce)},
	{diff: 3, label: "史诗 M+", tag: "2.8×+", hpMult: 2.8, rewMult: 3.10, accent: core.RGB(0xb45309)},
}

func formatClearTime(sec uint16) string {
	if sec == 0 {
		return "--:--"
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func formatQueueTimer(sec uint16) string {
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
	if wing >= data.RaidWingStart && int(wing-data.RaidWingStart) < len(data.RaidBosses) {
		bm := data.RaidBosses[wing-data.RaidWingStart]
		return fmt.Sprintf("%s · %s (%d/3)", data.RaidName, bm.Name, bm.BossIdx+1)
	}
	return dungeonWingMetas[0].title
}

func dungeonWingShortName(wing uint8) string {
	if int(wing) < len(dungeonWingMetas) {
		return dungeonWingMetas[wing].shortName
	}
	if wing >= data.RaidWingStart && int(wing-data.RaidWingStart) < len(data.RaidBosses) {
		return data.RaidBosses[wing-data.RaidWingStart].Name
	}
	return dungeonWingMetas[0].shortName
}

func (a *clientApp) dungeonEncounterForWing(wing int) data.EncounterDef {
	if wing < 0 || wing >= len(a.bundle.Encounters.Encounters) {
		wing = 0
	}
	return a.bundle.EncounterByIndex(uint8(wing))
}

func (a *clientApp) activeQueue() *protocol.DungeonQueueView {
	prof := a.profileSig.Get()
	if prof == nil || prof.Queue == nil || prof.Queue.State == protocol.QueueStateIdle {
		return nil
	}
	return prof.Queue
}

func (a *clientApp) lfgRoleMask() uint8 {
	var mask uint8
	if a.lfgRoleTank.Get() {
		mask |= protocol.QueueRoleTank
	}
	if a.lfgRoleHeal.Get() {
		mask |= protocol.QueueRoleHealer
	}
	if a.lfgRoleDPS.Get() {
		mask |= protocol.QueueRoleDPS
	}
	if mask == 0 {
		mask = 1 << (a.activeClassIdx() % 3)
	}
	return mask
}

// roleFinderStrip is the real-player group finder: it queues the selected roles for the selected dungeon and difficulty across every hub shard, shows the server's estimated wait, and answers the 30 s ready check of a found group.
func (a *clientApp) roleFinderStrip() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		v, _ := a.extRoleQueue()
		roleNames := func(mask uint8) string {
			var parts []string
			for r := range 3 {
				if mask&(1<<r) != 0 {
					parts = append(parts, a.tr(fmt.Sprintf("social.rf.role.%d", r)))
				}
			}
			return strings.Join(parts, "/")
		}
		dungeon := func(wing uint8, random bool) string {
			if random || wing == protocol.QueueWingRandom {
				return a.tr("social.rf.random")
			}
			return dungeonWingShortName(wing)
		}
		var line string
		var actions []core.Node
		switch v.State {
		case protocol.RoleQueueQueued:
			est := a.tr("social.rf.est.none")
			if v.EstWaitSec != protocol.RoleQueueWaitUnknown {
				est = formatQueueTimer(v.EstWaitSec)
			}
			line = fmt.Sprintf("%s · %s · %s · %s", dungeon(v.Wing, v.Random), dungeonDifficultyLabel(v.Difficulty), roleNames(v.Roles), a.tr("social.rf.queued", formatQueueTimer(v.WaitedSec), est))
			line += " · " + a.tr("social.rf.counts", v.Queued[0], v.Queued[1], v.Queued[2])
			actions = append(actions, socialSmallBtn("rf-leave", a.tr("social.rf.leave"), func() {
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpRoleQueueLeave})
			}))
		case protocol.RoleQueueProposal:
			line = fmt.Sprintf("%s · %s · %s", dungeon(v.Wing, v.Random), dungeonDifficultyLabel(v.Difficulty), a.tr("social.rf.proposal", a.tr(fmt.Sprintf("social.rf.role.%d", min(v.AssignedRole, 2))), v.ProposalAccept, v.ProposalSize, v.ProposalLeft))
			if v.MyAnswer == 0 {
				actions = append(actions,
					goldPillBtn("rf-accept", a.tr("social.rf.accept"), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpRoleQueueAnswer, A: 1})
					}),
					socialSmallBtn("rf-decline", a.tr("social.rf.decline"), func() {
						a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpRoleQueueAnswer, A: 0})
					}))
			} else {
				line += " · " + a.tr("social.rf.answered")
			}
		case protocol.RoleQueueForming:
			line = fmt.Sprintf("%s · %s · %s", dungeon(v.Wing, v.Random), dungeonDifficultyLabel(v.Difficulty), a.tr("social.rf.forming"))
		default:
			line = a.tr("social.rf.title")
			if v.LockoutSec > 0 {
				line = a.tr("social.rf.lockout", v.LockoutSec)
			}
			actions = append(actions, navyPillBtn("rf-join", a.tr("social.rf.join"), func() {
				var roles uint8
				if a.lfgRoleTank.Get() {
					roles |= protocol.QueueRoleTank
				}
				if a.lfgRoleHeal.Get() {
					roles |= protocol.QueueRoleHealer
				}
				if a.lfgRoleDPS.Get() {
					roles |= protocol.QueueRoleDPS
				}
				if roles == 0 {
					a.appendLocalSystemChat(a.tr("social.rf.pick"))
					return
				}
				wing := protocol.QueueWingRandom
				if sel := a.lfgSelected.Get(); sel >= 0 {
					wing = uint8(sel)
				}
				a.sendSocialCmd(protocol.SocialCmd{Op: protocol.SocialOpRoleQueueJoin, A: protocol.PackRoleQueueJoin(wing, a.lfgDifficulty.Get(), roles)})
			}))
		}
		return core.View{
			TestID: "rf-strip",
			Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 12, Padding: core.Symmetric(7, 12), Gap: 10},
			Children: []core.Node{
				core.Text{TestID: "rf-status", Content: line, Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold, FlexShrink: core.Shrink(1)}},
				core.View{Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter}, Children: actions},
			},
		}
	})
}

func (a *clientApp) sendQueueAction(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdQueueAction, Arg: arg})
}

func (a *clientApp) startDungeonQueue(sel int, diff uint8) {
	mask := a.lfgRoleMask()
	wing := protocol.QueueWingRandom
	if sel >= 0 && sel < len(dungeonWingMetas) {
		wing = uint8(sel)
	}
	// The server's queue notice confirms (or refuses) the join; no local success line.
	a.sendQueueAction(protocol.PackQueueJoin(wing, diff, mask))
}

func (a *clientApp) startRaidQueue(sel int, diff uint8) {
	mask := a.lfgRoleMask()
	boss := protocol.QueueRaidRandom
	if sel >= 0 && sel < len(data.RaidBosses) {
		boss = uint8(sel)
	}
	// The server's queue notice confirms (or refuses) the join; no local success line.
	a.sendQueueAction(protocol.PackRaidQueueJoin(boss, diff, mask))
}

func (a *clientApp) openRandomDungeonFinder() {
	a.closeAllModals()
	a.lfgTab.Set(0)
	a.lfgSelected.Set(lfgSelectRandom)
	a.lfgOpen.Set(true)
}

func (a *clientApp) openCrossRealmFinder() {
	a.closeAllModals()
	a.lfgTab.Set(2)
	a.lfgOpen.Set(true)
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

	ctaMask := progression.CallToArmsMask()

	roleBtn := func(testID, label string, roleBit uint8, sig *core.Signal[bool]) core.Node {
		isCTA := ctaMask&roleBit != 0
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				next := !sig.Get()
				// Keep at least one role active.
				if !next {
					otherCount := 0
					if a.lfgRoleTank.Get() && roleBit != protocol.QueueRoleTank {
						otherCount++
					}
					if a.lfgRoleHeal.Get() && roleBit != protocol.QueueRoleHealer {
						otherCount++
					}
					if a.lfgRoleDPS.Get() && roleBit != protocol.QueueRoleDPS {
						otherCount++
					}
					if otherCount == 0 {
						return
					}
				}
				sig.Set(next)
			},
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
					FlexGrow:       1,
					Direction:      core.Row,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    border,
					CornerRadius:   10,
					Padding:        core.Symmetric(7, 8),
					Gap:            5,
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
				core.Show{
					When: func() bool { return isCTA && a.lfgSelected.Get() == lfgSelectRandom },
					Then: func(*core.Scope) core.Node {
						return core.View{
							Style: core.Style{
								Background:   core.RGB(0xfef3c7),
								BorderWidth:  1,
								BorderColor:  core.RGB(0xd97706),
								CornerRadius: 999,
								Padding:      core.Symmetric(1, 5),
							},
							Children: []core.Node{
								core.Text{Content: "+补给", Style: core.Style{Color: core.RGB(0x92400e), FontSize: 9.5, FontWeight: core.FontWeightBold}},
							},
						}
					},
				},
			},
		}
	}

	makeDiffBtns := func(prefix string) []core.Node {
		btns := make([]core.Node, len(dungeonDiffMetas))
		for i, dm := range dungeonDiffMetas {
			d := dm
			btns[i] = base.Button{
				TestID:  fmt.Sprintf("%s-%d", prefix, d.diff),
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
						Padding:      core.Symmetric(5, 8),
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
							return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
						},
					},
					core.Text{
						Content: "首领 " + d.tag,
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 9.5},
					},
				},
			}
		}
		return btns
	}
	diffBtns := makeDiffBtns("lfg-diff")
	raidDiffBtns := makeDiffBtns("raid-diff")

	// Featured Random Dungeon card at top of left column.
	randomCard := base.Button{
		TestID:  "lfg-act-random",
		OnPress: func(core.PressEvent) { a.lfgSelected.Set(lfgSelectRandom) },
		StyleFunc: func() core.Style {
			sel := a.lfgSelected.Get() == lfgSelectRandom
			bg := core.RGB(0xfdf7e7)
			border := core.RGB(0xd97706)
			bw := core.Points(1.2)
			if sel {
				bg = aeCreamSelBg
				border = core.RGB(0x7c3aed)
				bw = 2.0
			}
			return core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   bg,
				BorderWidth:  bw,
				BorderColor:  border,
				CornerRadius: 12,
				Padding:      core.Symmetric(9, 11),
				Gap:          10,
			}
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:          core.Pt(44),
					Height:         core.Pt(44),
					CornerRadius:   9,
					BorderWidth:    1.4,
					BorderColor:    aeGold,
					Background:     core.RGB(0x2e1065),
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.Icon{SVG: lucide.Dices(), Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: aeGoldText}},
				},
			},
			core.View{
				Style: core.Style{FlexGrow: 1, Gap: 2},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Text{
								Content: "随机秘境",
								StyleFunc: func() core.Style {
									col := core.RGB(0x5b21b6)
									if a.lfgSelected.Get() == lfgSelectRandom {
										col = aeGoldDarkText
									}
									return core.Style{Color: col, FontSize: 13.5, FontWeight: core.FontWeightBold}
								},
							},
							core.View{
								StyleFunc: func() core.Style {
									prof := a.profileSig.Get()
									claimed := prof != nil && prof.DailyRandomClaimed
									bg := core.RGB(0x7c3aed)
									if claimed {
										bg = core.RGB(0x15803d)
									}
									return core.Style{
										Background:   bg,
										CornerRadius: 999,
										Padding:      core.Symmetric(1, 6),
									}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											if prof != nil && prof.DailyRandomClaimed {
												return "额外奖励"
											}
											return "首胜 1.5×"
										},
										Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9.5, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
					core.Text{
						Content: "随机 3 处秘境 · 智能 5 人铁三角匹配",
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
					},
					core.Text{
						ContentFunc: func() string {
							prof := a.profileSig.Get()
							rc := uint16(0)
							if prof != nil {
								rc = prof.RandomClears
							}
							return fmt.Sprintf("随机通关 %d 次 · 坦/奶享紧缺补给", rc)
						},
						Style: core.Style{Color: core.RGB(0x7c3aed), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
					},
				},
			},
		},
	}

	wingRows := make([]core.Node, 0, len(dungeonWingMetas)+1)
	wingRows = append(wingRows, randomCard)
	for i, wm := range dungeonWingMetas {
		idx := i
		meta := wm
		wingRows = append(wingRows, base.Button{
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
					Padding:      core.Symmetric(8, 11),
					Gap:          10,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:        core.Pt(44),
						Height:       core.Pt(44),
						CornerRadius: 9,
						BorderWidth:  1.4,
						BorderColor:  meta.accent,
						Overflow:     core.Hidden,
						Background:   aeNavyDark,
					},
					Children: []core.Node{
						core.Image{
							Source: artImageSource(meta.art),
							Style:  core.Style{Width: core.Pt(44), Height: core.Pt(44)},
						},
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 1},
					Children: []core.Node{
						core.Text{
							Content: meta.title,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.lfgSelected.Get() == idx {
									col = aeGoldDarkText
								}
								return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
							},
						},
						core.Text{
							Content: meta.bossTitle + " · " + meta.req,
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
						},
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								diff := int(a.lfgDifficulty.Get())
								if diff < 0 || diff >= len(dungeonDiffMetas) {
									diff = 0
								}
								clears, best := wingClearStats(prof, idx, diff)
								if clears == 0 {
									return fmt.Sprintf("%s：尚未通关", dungeonDifficultyLabel(uint8(diff)))
								}
								return fmt.Sprintf("%s：已通关 %d 次 · 最快 %s", dungeonDifficultyLabel(uint8(diff)), clears, formatClearTime(best))
							},
							Style: core.Style{Color: meta.accent, FontSize: 10, FontWeight: core.FontWeightSemibold},
						},
					},
				},
			},
		})
	}

	queueRoleChip := func(label string, filledFn func(*protocol.DungeonQueueView) (uint8, uint8)) core.Node {
		return core.View{
			StyleFunc: func() core.Style {
				q := a.activeQueue()
				cur, maxV := uint8(0), uint8(1)
				if q != nil {
					cur, maxV = filledFn(q)
				}
				bg := core.RGBA(0x1e293b, 0.9)
				border := core.RGBA(0x64748b, 0.6)
				if cur >= maxV {
					bg = core.RGBA(0x14532d, 0.92)
					border = core.RGB(0x4ade80)
				}
				return core.Style{
					FlexGrow:       1,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    border,
					CornerRadius:   999,
					Padding:        core.Symmetric(3, 6),
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						q := a.activeQueue()
						if q == nil {
							return label
						}
						cur, maxV := filledFn(q)
						return fmt.Sprintf("%s %d/%d", label, cur, maxV)
					},
					Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightBold},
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
					return false
				}
				return slot < len(wingLoot[sel])
			},
			Then: func(*core.Scope) core.Node {
				getID := func() string {
					sel := a.lfgSelected.Get()
					if sel < 0 || sel >= len(wingLoot) || slot >= len(wingLoot[sel]) {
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
		Style: core.Style{Width: core.Pt(318), Gap: 7},
		Children: append(wingRows,
			core.Show{
				When: func() bool { return a.activeQueue() != nil },
				Then: func(*core.Scope) core.Node {
					return core.View{
						TestID: "lfg-queue-banner",
						Style: core.Style{
							Background:   aeNavyDark,
							BorderWidth:  1.2,
							BorderColor:  aeGoldBorder,
							CornerRadius: 11,
							Padding:      core.Symmetric(8, 10),
							Gap:          6,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											q := a.activeQueue()
											if q == nil {
												return ""
											}
											name := "随机秘境"
											if q.IsRaid {
												name = "跨服随机团本"
												if !q.Random {
													name = "跨服团本·" + dungeonWingShortName(data.RaidWingStart+q.Wing)
												}
											} else if !q.Random {
												name = dungeonWingShortName(q.Wing)
											}
											return fmt.Sprintf("匹配中：%s[%s] · %s", name, dungeonDifficultyLabel(q.Difficulty), formatQueueTimer(q.ElapsedSec))
										},
										Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold},
									},
									creamLinePillBtn("lfg-cancel-btn", "取消", func() {
										a.sendQueueAction(protocol.QueueActCancel)
									}),
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 5},
								Children: []core.Node{
									queueRoleChip("坦克", func(q *protocol.DungeonQueueView) (uint8, uint8) {
										if q.IsRaid {
											return q.TanksFound, 2
										}
										return q.TanksFound, 1
									}),
									queueRoleChip("治疗", func(q *protocol.DungeonQueueView) (uint8, uint8) {
										if q.IsRaid {
											return q.HealersFound, 2
										}
										return q.HealersFound, 1
									}),
									queueRoleChip("输出", func(q *protocol.DungeonQueueView) (uint8, uint8) {
										if q.IsRaid {
											return q.DPSFound, 6
										}
										return q.DPSFound, 3
									}),
								},
							},
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					return core.View{
						Style: creamCardStyle(core.Symmetric(8, 11), 2),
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
								Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
							},
							core.Text{
								Content: "排队期间可关闭窗口在主城自由活动，顶部将实时显示匹配进度。",
								Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10},
							},
						},
					}
				},
			},
		),
	}

	// Pool mini-badges for Random Dungeon view.
	poolChips := make([]core.Node, len(dungeonWingMetas))
	for i, wm := range dungeonWingMetas {
		m := wm
		poolChips[i] = core.View{
			Style: core.Style{
				FlexGrow:     1,
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   aeCreamBg,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 9,
				Padding:      core.Symmetric(5, 7),
				Gap:          6,
			},
			Children: []core.Node{
				core.Image{
					Source: artImageSource(m.art),
					Style:  core.Style{Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 5},
				},
				core.Text{Content: m.shortName, Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
			},
		}
	}

	// Random Dungeon detail pane (shown when lfgSelected == lfgSelectRandom).
	randomDetailPane := core.View{
		Style: core.Style{Gap: 9},
		Children: []core.Node{
			core.View{
				Style: creamCardStyle(core.All(12), 7),
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: "随机秘境 · 5 人铁三角智能匹配", Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold}},
							core.Text{
								ContentFunc: func() string {
									prof := a.profileSig.Get()
									if prof != nil && prof.DailyRandomClaimed {
										return "今日首胜已领"
									}
									return "今日首胜 1.5×"
								},
								StyleFunc: func() core.Style {
									prof := a.profileSig.Get()
									col := core.RGB(0x7c3aed)
									if prof != nil && prof.DailyRandomClaimed {
										col = core.RGB(0x15803d)
									}
									return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
					core.Text{
						Content: "从以下 3 座秘境随机抽取目标（避免连续重复），自动凑齐 1 坦 + 1 奶 + 3 输出阵容：",
						Style:   core.Style{Color: aeTextSubOnCr, FontSize: 11},
					},
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 7},
						Children: poolChips,
					},
				},
			},
			core.View{
				Style: creamCardStyle(core.All(12), 6),
				Children: []core.Node{
					core.Text{Content: "随机秘境通关额外奖励", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
					core.Text{
						TestID: "lfg-random-bonus-preview",
						ContentFunc: func() string {
							prof := a.profileSig.Get()
							dailyFirst := prof == nil || !prof.DailyRandomClaimed
							diff := a.lfgDifficulty.Get()
							assigned := progression.AssignQueueRole(a.activeClassIdx(), a.lfgRoleMask(), ctaMask)
							cta := ctaMask&(1<<assigned) != 0
							g, xp, sh := progression.RandomDungeonBonus(diff, dailyFirst, cta)
							tag := ""
							if dailyFirst {
								tag += "（含每日首胜 1.5×"
								if cta {
									tag += " + 紧缺职责补给）"
								} else {
									tag += "）"
								}
							} else if cta {
								tag += "（含紧缺职责补给）"
							}
							return fmt.Sprintf("金币 +%d · 经验 +%d · 星辉结晶 ×%d%s", g, xp, sh, tag)
						},
						Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
					},
					core.Text{
						ContentFunc: func() string {
							if pv := a.activeParty(); pv != nil {
								return fmt.Sprintf("队伍联动：当前小队 %d/5 人，匹配将保留现有队友并补齐 5 人铁三角。", len(pv.Members)+1)
							}
							return "优先匹配在线好友与圣殿冒险者，成队进本即激活 5 人铁三角共鸣加成。"
						},
						Style: core.Style{Color: core.RGB(0x15803d), FontSize: 11, FontWeight: core.FontWeightSemibold},
					},
				},
			},
		},
	}

	// Specific wing detail pane (shown when lfgSelected >= 0).
	specificDetailPane := core.View{
		Style: core.Style{Gap: 9},
		Children: []core.Node{
			core.View{
				Style: creamCardStyle(core.All(11), 5),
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
								Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold},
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
						Style: core.Style{Color: aeTextSubOnCr, FontSize: 11},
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
						Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightSemibold},
					},
				},
			},
			core.View{
				Style: creamCardStyle(core.Symmetric(9, 11), 6),
				Children: []core.Node{
					core.Text{
						Content: "首领掉落预览（悬停查看属性）",
						Style:   core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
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
		},
	}

	rightCol := core.View{
		Style: core.Style{FlexGrow: 1, Gap: 9},
		Children: []core.Node{
			// 4-tier difficulty selector + Mythic Ascent Keystone & Affix bar
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 6},
				Children: diffBtns,
			},
			a.mythicPlusKeyBar(),
			core.Show{
				When: func() bool { return a.lfgSelected.Get() == lfgSelectRandom },
				Then: func(*core.Scope) core.Node { return randomDetailPane },
				Else: func(*core.Scope) core.Node { return specificDetailPane },
			},
			// Compact role selector
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
				Children: []core.Node{
					core.Text{Content: "职责", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
					roleBtn("lfg-role-tank", "坦克", protocol.QueueRoleTank, a.lfgRoleTank),
					roleBtn("lfg-role-heal", "治疗", protocol.QueueRoleHealer, a.lfgRoleHeal),
					roleBtn("lfg-role-dps", "输出", protocol.QueueRoleDPS, a.lfgRoleDPS),
				},
			},
			// Primary actions: Random Matchmaking OR Direct Challenge + Specific Matchmaking
			core.Show{
				When: func() bool { return a.lfgSelected.Get() == lfgSelectRandom },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.activeQueue() == nil },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "lfg-queue-btn",
										OnPress: func(core.PressEvent) {
											a.startDungeonQueue(lfgSelectRandom, a.lfgDifficulty.Get())
										},
										Style: core.Style{
											FlexGrow:       1,
											Background:     aeGold,
											BorderWidth:    1.4,
											BorderColor:    aeGoldDarkText,
											CornerRadius:   999,
											Padding:        core.Symmetric(10, 16),
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.Text{Content: "开始随机副本匹配", Style: core.Style{Color: aeGoldBtnText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "lfg-cancel-main-btn",
										OnPress: func(core.PressEvent) {
											a.sendQueueAction(protocol.QueueActCancel)
										},
										Style: core.Style{
											FlexGrow:       1,
											Background:     aeNavyDark,
											BorderWidth:    1.2,
											BorderColor:    aeGoldBorder,
											CornerRadius:   999,
											Padding:        core.Symmetric(10, 16),
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													q := a.activeQueue()
													if q == nil {
														return "取消匹配"
													}
													return fmt.Sprintf("正在匹配（%s）· 点击取消队列", formatQueueTimer(q.ElapsedSec))
												},
												Style: core.Style{Color: aeNavyIvory, FontSize: 13, FontWeight: core.FontWeightBold},
											},
										},
									}
								},
							},
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{
							base.Button{
								TestID: "lfg-enter-btn",
								OnPress: func(core.PressEvent) {
									sel := a.lfgSelected.Get()
									if sel < 0 || sel >= len(dungeonWingMetas) {
										sel = 0
									}
									a.enterSelectedDungeon(uint8(sel), a.lfgDifficulty.Get())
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
								When: func() bool { return a.activeQueue() == nil },
								Then: func(*core.Scope) core.Node {
									return navyPillBtn("lfg-queue-btn", "指定副本匹配", func() {
										a.startDungeonQueue(a.lfgSelected.Get(), a.lfgDifficulty.Get())
									})
								},
							},
						},
					}
				},
			},
		},
	}

	dungeonTabBody := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			a.roleFinderStrip(),
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 15},
				Children: []core.Node{
					leftCol,
					rightCol,
				},
			},
		},
	}

	body := core.Show{
		When: func() bool { return a.lfgTab.Get() == 0 },
		Then: func(*core.Scope) core.Node { return dungeonTabBody },
		Else: func(*core.Scope) core.Node {
			return core.Show{
				When: func() bool { return a.lfgTab.Get() == 1 },
				Then: func(*core.Scope) core.Node { return a.raidTabView(raidDiffBtns) },
				Else: func(*core.Scope) core.Node {
					return core.Show{
						When: func() bool { return a.lfgTab.Get() == 2 },
						Then: func(*core.Scope) core.Node { return a.crossRealmTabView() },
						Else: func(*core.Scope) core.Node { return a.instanceProgressTabView() },
					}
				},
			}
		},
	}

	return a.creamPanelWindow(
		"lfg", "lfg-modal", "lfg-titlebar", "lfg-close",
		"副本匹配 · 地下城 / 团队查找器与 AI 练习小队",
		func() string {
			switch a.lfgTab.Get() {
			case 1:
				return "「星穹深渊圣殿」10 人团队查找器（2 坦 / 2 奶 / 6 攻）· 随机团本奖励与三首领开荒"
			case 2:
				return "AI 练习小队 · 由 AI 同伴组成的预组队，随时加入练习"
			case 3:
				return "查看五人地下城 4 难度速通纪录、M+ 最高钥石层数与团队副本每周进度锁"
			default:
				if a.lfgSelected.Get() == lfgSelectRandom {
					return "地下城查找器 · 5 人铁三角匹配 · 支持普通/英雄/史诗/M+ 词缀挑战"
				}
				return "选择五人地下城与难度（普通 / 英雄 / 史诗 / M+），立即满编挑战或加入匹配队列"
			}
		},
		[]creamTabSpec{
			{testID: "lfg-tab-0", label: "地下城查找器", active: func() bool { return a.lfgTab.Get() == 0 }, onTap: func() { a.lfgTab.Set(0) }},
			{testID: "lfg-tab-1", label: "团队查找器", active: func() bool { return a.lfgTab.Get() == 1 }, onTap: func() { a.lfgTab.Set(1) }},
			{testID: "lfg-tab-2", label: "AI 练习小队", active: func() bool { return a.lfgTab.Get() == 2 }, onTap: func() { a.lfgTab.Set(2) }},
			{testID: "lfg-tab-3", label: "副本进度", active: func() bool { return a.lfgTab.Get() == 3 }, onTap: func() { a.lfgTab.Set(3) }},
		},
		820, 565, core.Point{},
		func() { a.lfgOpen.Set(false) },
		body,
	)
}

func (a *clientApp) readyCheckOverlay() core.Node {
	memberRow := func(idx int, compact bool) core.Node {
		pad := core.Symmetric(6, 10)
		nameFS := core.Points(12)
		if compact {
			pad = core.Symmetric(4, 8)
			nameFS = 11
		}
		return core.View{
			Style: core.Style{
				Width:          core.Pct(100),
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     core.RGBA(0x162040, 0.85),
				BorderWidth:    1,
				BorderColor:    core.RGBA(0x64748b, 0.35),
				CornerRadius:   9,
				Padding:        pad,
				Gap:            6,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								role := a.activeClassIdx() % 3
								if q := a.activeQueue(); q != nil {
									if idx == 0 {
										role = q.AssignedRole % 3
									} else if idx-1 < len(q.Matched) {
										role = q.Matched[idx-1].Class % 3
									}
								}
								_, bg, border, _ := zhPartyRole(role)
								return core.Style{
									Background:   bg,
									BorderWidth:  1,
									BorderColor:  border,
									CornerRadius: 999,
									Padding:      core.Symmetric(1, 6),
								}
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										role := a.activeClassIdx() % 3
										if q := a.activeQueue(); q != nil {
											if idx == 0 {
												role = q.AssignedRole % 3
											} else if idx-1 < len(q.Matched) {
												role = q.Matched[idx-1].Class % 3
											}
										}
										lbl, _, _, _ := zhPartyRole(role)
										return lbl
									},
									StyleFunc: func() core.Style {
										role := a.activeClassIdx() % 3
										if q := a.activeQueue(); q != nil {
											if idx == 0 {
												role = q.AssignedRole % 3
											} else if idx-1 < len(q.Matched) {
												role = q.Matched[idx-1].Class % 3
											}
										}
										_, _, _, fg := zhPartyRole(role)
										return core.Style{Color: fg, FontSize: 9.5, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								if idx == 0 {
									return a.activeHeroName() + "（你）"
								}
								if q := a.activeQueue(); q != nil && idx-1 < len(q.Matched) {
									m := q.Matched[idx-1]
									return fmt.Sprintf("%s Lv.%d", m.Name, m.Level)
								}
								return ""
							},
							Style: core.Style{Color: aeIvory, FontSize: nameFS, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							ContentFunc: func() string {
								if idx == 0 {
									return "· " + progression.LocalRealmName
								}
								if q := a.activeQueue(); q != nil && idx-1 < len(q.Matched) && q.Matched[idx-1].Realm != "" {
									return "· " + q.Matched[idx-1].Realm
								}
								return ""
							},
							Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 9.5, FontWeight: core.FontWeightSemibold},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						if idx == 0 {
							return "待确认"
						}
						return "已就绪"
					},
					StyleFunc: func() core.Style {
						if idx == 0 {
							return core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}
						}
						return core.Style{Color: core.RGB(0x4ade80), FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	squadRows5 := make([]core.Node, 5)
	for i := range 5 {
		squadRows5[i] = memberRow(i, false)
	}
	raidCol1 := make([]core.Node, 5)
	raidCol2 := make([]core.Node, 5)
	for i := range 5 {
		raidCol1[i] = memberRow(i, true)
		raidCol2[i] = memberRow(i+5, true)
	}

	return core.View{
		TestID: "ready-check-modal",
		Style: core.Style{
			Position:       core.Absolute,
			ZIndex:         50000,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x080c1e, 0.52),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			core.View{
				StyleFunc: func() core.Style {
					w := core.Points(486)
					if q := a.activeQueue(); q != nil && q.IsRaid {
						w = 640
					}
					return core.Style{
						Width:        core.Pt(w),
						Background:   core.RGBA(0x0e152c, 0.96),
						BorderWidth:  1.6,
						BorderColor:  core.RGBA(0xf3d48a, 0.78),
						CornerRadius: 18,
						Padding:      core.All(20),
						AlignItems:   core.AlignCenter,
						Gap:          11,
					}
				},
				Children: []core.Node{
					// Header + Cross-Realm badge + countdown pill
					core.View{
						Style: core.Style{Width: core.Pct(100), Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											q := a.activeQueue()
											if q != nil && q.IsRaid {
												if q.Random {
													return "随机 10 人团本 · 已就绪"
												}
												return "10 人团队查找器 · 已就绪"
											}
											if q != nil && q.Random {
												return "随机秘境 · 队伍已就绪"
											}
											return "秘境小队已就绪"
										},
										Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 19, FontWeight: core.FontWeightBold},
									},
									core.Show{
										When: func() bool {
											q := a.activeQueue()
											return q != nil && q.CrossRealm
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{
													Background:   core.RGB(0x0369a1),
													BorderWidth:  1,
													BorderColor:  core.RGB(0x38bdf8),
													CornerRadius: 999,
													Padding:      core.Symmetric(2, 8),
												},
												Children: []core.Node{
													core.Text{Content: "跨服互联", Style: core.Style{Color: core.RGB(0xe0f2fe), FontSize: 10, FontWeight: core.FontWeightBold}},
												},
											}
										},
									},
								},
							},
							core.View{
								Style: core.Style{
									Background:   core.RGB(0x7c3aed),
									CornerRadius: 999,
									Padding:      core.Symmetric(3, 10),
								},
								Children: []core.Node{
									core.Text{
										TestID: "ready-check-timer",
										ContentFunc: func() string {
											if q := a.activeQueue(); q != nil {
												return fmt.Sprintf("剩余 %ds", q.ReadyLeftSec)
											}
											return ""
										},
										Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
					// Rolled target banner
					core.View{
						Style: core.Style{
							Width:        core.Pct(100),
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Background:   core.RGBA(0x162040, 0.92),
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xf3d48a, 0.4),
							CornerRadius: 12,
							Padding:      core.Symmetric(9, 11),
							Gap:          11,
						},
						Children: []core.Node{
							core.Image{
								SourceFunc: func() core.ImageSource {
									if q := a.activeQueue(); q != nil && q.IsRaid {
										return artImageSource("dungeon_3.jpg")
									}
									idx := 0
									if q := a.activeQueue(); q != nil && int(q.Wing) < len(dungeonWingMetas) {
										idx = int(q.Wing)
									}
									return artImageSource(dungeonWingMetas[idx].art)
								},
								Style: core.Style{Width: core.Pt(46), Height: core.Pt(46), CornerRadius: 8},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 2},
								Children: []core.Node{
									core.Text{
										TestID: "ready-check-target",
										ContentFunc: func() string {
											q := a.activeQueue()
											if q == nil {
												return ""
											}
											if q.IsRaid {
												return fmt.Sprintf("%s · %s难度（10 人）", dungeonWingDisplayName(data.RaidWingStart+(q.Wing%data.RaidBossCount)), dungeonDifficultyLabel(q.Difficulty))
											}
											return fmt.Sprintf("%s · %s难度", dungeonWingDisplayName(q.Wing), dungeonDifficultyLabel(q.Difficulty))
										},
										Style: core.Style{Color: aeIvory, FontSize: 14, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											q := a.activeQueue()
											if q == nil {
												return ""
											}
											if q.Random && q.BonusGold > 0 {
												return fmt.Sprintf("随机额外奖励：金币 +%d · 经验 +%d · 星辉结晶 ×%d", q.BonusGold, q.BonusXP, q.BonusShards)
											}
											if q.IsRaid {
												return "10 人团队（2 坦 / 2 奶 / 6 攻）已集结，进入即开荒团队副本"
											}
											return "5 人铁三角阵容已集结，进入即激活团队共鸣"
										},
										Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightSemibold},
									},
								},
							},
						},
					},
					// Matched Roster: 2-column 10-player grid for Raid Finder, 1-column 5-player list for Dungeon Finder
					core.Show{
						When: func() bool {
							q := a.activeQueue()
							return q != nil && q.IsRaid
						},
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "ready-check-raid-grid",
								Style:  core.Style{Width: core.Pct(100), Direction: core.Row, Gap: 10},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, Gap: 4},
										Children: append([]core.Node{
											core.Text{Content: "第一小队（1-5）", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
										}, raidCol1...),
									},
									core.View{
										Style: core.Style{FlexGrow: 1, Gap: 4},
										Children: append([]core.Node{
											core.Text{Content: "第二小队（6-10）", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
										}, raidCol2...),
									},
								},
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.View{
								Style:    core.Style{Width: core.Pct(100), Gap: 5},
								Children: squadRows5,
							}
						},
					},
					// Decline / Accept buttons
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 12, Padding: core.Edges{Top: 2}},
						Children: []core.Node{
							base.Button{
								TestID: "ready-check-decline",
								OnPress: func(core.PressEvent) {
									a.sendQueueAction(protocol.QueueActDecline)
								},
								Style: core.Style{
									BorderWidth:  1,
									BorderColor:  aeGoldText,
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 22),
								},
								Children: []core.Node{
									core.Text{Content: "离开队列", Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID: "ready-check-accept",
								OnPress: func(core.PressEvent) {
									a.victoryDismissed.Set(false)
									a.closeAllModals()
									a.sendQueueAction(protocol.QueueActAccept)
								},
								Style: core.Style{
									Background:   aeGold,
									BorderWidth:  1.2,
									BorderColor:  aeGoldBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 26),
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if q := a.activeQueue(); q != nil && q.IsRaid {
												return "进入 10 人团本"
											}
											return "进入秘境"
										},
										Style: core.Style{Color: aeGoldBtnText, FontSize: 13, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}
