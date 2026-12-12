package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func skillElementTag(elem string) (string, core.Color) {
	switch elem {
	case "ember":
		return "火元素", core.RGB(0xfb923c)
	case "frost":
		return "冰元素", core.RGB(0x67e8f9)
	case "storm":
		return "雷元素", core.RGB(0xc084fc)
	case "gale":
		return "风元素", core.RGB(0x34d399)
	default:
		return "物理", core.RGB(0x94a3b8)
	}
}

func skillSlotBadge(idx int, kind data.SkillKind) string {
	switch idx {
	case 0:
		return "1 / 左键 · 三段连击"
	case 4:
		return "5 · 秘法战技 AoE"
	case 5:
		return "6 / T · 奥义爆发"
	default:
		switch kind {
		case data.SkillTaunt:
			return fmt.Sprintf("%d · 战术嘲讽", idx+1)
		case data.SkillInterrupt:
			return fmt.Sprintf("%d · 打断破防", idx+1)
		case data.SkillHealAlly, data.SkillDispel, data.SkillPartyBuff:
			return fmt.Sprintf("%d · 辅助治疗", idx+1)
		case data.SkillSelfBuff:
			return fmt.Sprintf("%d · 防御增益", idx+1)
		default:
			return fmt.Sprintf("%d · 核心战技", idx+1)
		}
	}
}

func (a *clientApp) skillModal() core.Node {
	cls := a.bundle.ClassByIndex(a.activeClassIdx())

	makeCard := func(slotIdx int) core.Node {
		if slotIdx >= len(cls.Skills) {
			return core.View{Style: core.Style{FlexGrow: 1}}
		}
		sk := cls.Skills[slotIdx]
		elemText, elemColor := skillElementTag(sk.Element)
		slotTag := skillSlotBadge(slotIdx, sk.Kind)

		return core.View{
			TestID: fmt.Sprintf("skill-card-%d", slotIdx),
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pct(48),
				Background:   core.RGBA(0x1e293b, 0.86),
				BorderWidth:  1.2,
				BorderColor:  core.RGBA(0x475569, 0.65),
				CornerRadius: 12,
				Padding:      core.All(11),
				Gap:          6,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Image{
									TestID: fmt.Sprintf("skill-icon-%d", slotIdx),
									Source: skillIcon(sk.ID),
									Style:  core.Style{Width: core.Pt(30), Height: core.Pt(30)},
								},
								core.Text{
									Content: zhSkill(sk),
									Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 14, FontWeight: core.FontWeightBold},
								},
								core.Text{
									Content: "[" + elemText + "]",
									Style:   core.Style{Color: elemColor, FontSize: 11, FontWeight: core.FontWeightBold},
								},
							},
						},
						core.Text{
							TestID: fmt.Sprintf("skill-rank-%d", slotIdx),
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								r := uint8(1)
								if prof != nil && prof.SkillRanks[slotIdx] > 0 {
									r = prof.SkillRanks[slotIdx]
								}
								return fmt.Sprintf("Lv.%d / %d", r, progression.MaxSkillRank)
							},
							Style: core.Style{Color: core.RGB(0xfde047), FontSize: 12, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.Text{
					Content: slotTag,
					Style:   core.Style{Color: core.RGB(0x7dd3fc), FontSize: 10, FontWeight: core.FontWeightSemibold},
				},
				core.Text{
					Content: sk.Description,
					Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
				},
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								r := 1
								if prof != nil && prof.SkillRanks[slotIdx] > 0 {
									r = int(prof.SkillRanks[slotIdx])
								}
								bonusPct := (r - 1) * 12
								costStr := fmt.Sprintf("法力 %.0f", sk.ManaCost)
								if sk.EnergyCost > 0 {
									costStr = fmt.Sprintf("充能 %.0f", sk.EnergyCost)
								}
								if sk.AoERadius > 0 {
									return fmt.Sprintf("%s · 范围 %.1fm · 威力 +%d%%", costStr, sk.AoERadius, bonusPct)
								}
								return fmt.Sprintf("%s · 射程 %.1fm · 威力 +%d%%", costStr, sk.Range, bonusPct)
							},
							Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10},
						},
						base.Button{
							TestID: fmt.Sprintf("skill-upgrade-%d", slotIdx),
							OnPress: func(core.PressEvent) {
								if a.session != nil {
									_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUpgradeSkill, Arg: uint8(slotIdx)})
								}
							},
							StyleFunc: func() core.Style {
								prof := a.profileSig.Get()
								r := 1
								if prof != nil && prof.SkillRanks[slotIdx] > 0 {
									r = int(prof.SkillRanks[slotIdx])
								}
								bg := core.RGBA(0x0369a1, 0.90)
								border := core.RGB(0x38bdf8)
								if r >= progression.MaxSkillRank {
									bg = core.RGBA(0x334155, 0.70)
									border = core.RGBA(0x64748b, 0.50)
								}
								return core.Style{
									Background:   bg,
									BorderWidth:  1,
									BorderColor:  border,
									CornerRadius: 7,
									Padding:      core.Symmetric(4, 10),
								}
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										prof := a.profileSig.Get()
										r := 1
										if prof != nil && prof.SkillRanks[slotIdx] > 0 {
											r = int(prof.SkillRanks[slotIdx])
										}
										if r >= progression.MaxSkillRank {
											return "已满级"
										}
										goldCost := 50 + (r-1)*45
										shardCost := 1 + (r - 1)
										return fmt.Sprintf("升级 (%dG + %d碎)", goldCost, shardCost)
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 10, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
			},
		}
	}

	// The frame is 860 wide with a 1.5 border and 16 padding on each side.
	return fitPanelWindow(860-2*(1.5+16), base.FloatingWindow{
		ID:          "skill",
		TestID:      "skill-modal",
		Stack:       a.winStack,
		OnClose:     func() { a.skillOpen.Set(false) },
		DefaultSize: core.Size{Width: 860, Height: 520},
		Style: core.Style{
			Width:        core.Pt(860),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 12},
				Children: []core.Node{
					core.View{
						TestID:        "skill-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
								Children: []core.Node{
									core.Image{
										SourceFunc: func() core.ImageSource {
											return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
										},
										Style: core.Style{
											Width:        core.Pt(42),
											Height:       core.Pt(42),
											CornerRadius: 21,
											BorderWidth:  1.4,
											BorderColor:  core.RGB(0xfcd34d),
											Overflow:     core.Hidden,
										},
									},
									core.View{
										Style: core.Style{Gap: 2},
										Children: []core.Node{
											core.Text{
												Content: fmt.Sprintf("%s · 职业技能书与强化（6 槽连击 + 奥义爆发）", zhClass(cls)),
												Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold},
											},
											core.Text{
												ContentFunc: func() string {
													prof := a.profileSig.Get()
													gold, shards := uint32(0), 0
													if prof != nil {
														gold = prof.Gold
														shards = bagItemCount(prof, "aether-shard")
													}
													return fmt.Sprintf("金币 %d · 以太碎片 %d · 普攻与战技积攒元素充能，满 100 释放 6/T 奥义爆发", gold, shards)
												},
												Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
											},
										},
									},
								},
							},
							base.Button{
								TestID: "skill-close",
								OnPress: func(core.PressEvent) {
									a.skillOpen.Set(false)
								},
								Style: core.Style{Background: core.RGBA(0x334155, 0.90), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: "关闭 (V)", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					// 3x2 Grid of all 6 Active Class Skills.
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{makeCard(0), makeCard(1)},
					},
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{makeCard(2), makeCard(3)},
					},
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{makeCard(4), makeCard(5)},
					},
					// Elemental Reaction Quick Reference Strip.
					core.View{
						Style: core.Style{
							Background:   core.RGBA(0x1e293b, 0.78),
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xf4c45d, 0.35),
							CornerRadius: 10,
							Padding:      core.Symmetric(8, 12),
						},
						Children: []core.Node{
							core.Text{
								Content: "元素反应连携：蒸爆（火+冰）+80% 爆发伤害  ·  闪燃（火+雷）+65% 爆破伤害  ·  脆雷（冰+雷）+45% 伤害并施加破防易伤  ·  风散（风+任意）+50% 连锁反应",
								Style:   core.Style{Color: core.RGB(0xfef3c7), FontSize: 11, FontWeight: core.FontWeightSemibold},
							},
						},
					},
				},
			}
		},
	})
}
