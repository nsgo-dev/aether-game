package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) talentModal() core.Node {
	talentCard := func(idx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("talent-card-%d", idx),
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				rank := uint8(0)
				if prof != nil && idx < len(prof.TalentRanks) {
					rank = prof.TalentRanks[idx]
				}
				border := core.RGBA(0x475569, 0.55)
				bg := core.RGBA(0x1e293b, 0.80)
				if rank > 0 {
					border = core.RGB(0xf59e0b)
					bg = core.RGBA(0x78350f, 0.34)
				}
				return core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     bg,
					BorderWidth:    1.3,
					BorderColor:    border,
					CornerRadius:   10,
					Padding:        core.Symmetric(10, 12),
					Gap:            10,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 3},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								cls := a.bundle.ClassByIndex(a.activeClassIdx())
								list := a.bundle.TalentsForClass(cls.ID)
								if idx >= len(list) {
									return ""
								}
								prof := a.profileSig.Get()
								rk := uint8(0)
								if prof != nil {
									rk = prof.TalentRanks[idx]
								}
								return fmt.Sprintf("%s  (%d / %d)", list[idx].Name, rk, list[idx].MaxRank)
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								cls := a.bundle.ClassByIndex(a.activeClassIdx())
								list := a.bundle.TalentsForClass(cls.ID)
								if idx >= len(list) {
									return ""
								}
								return list[idx].Description
							},
							Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("talent-invest-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdInvestTalent, Arg: uint8(idx)})
						}
					},
					StyleFunc: func() core.Style {
						prof := a.profileSig.Get()
						can := prof != nil && prof.TalentPoints > 0 && prof.TalentRanks[idx] < 3
						bg := core.RGBA(0x334155, 0.72)
						if can {
							bg = core.RGB(0x2563eb)
						}
						return core.Style{Background: bg, CornerRadius: 8, Padding: core.Symmetric(7, 12)}
					},
					Children: []core.Node{
						core.Text{Content: "+1 研习", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	return core.View{
		TestID: "talent-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x020617, 0.60),
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Padding:        core.All(24),
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(740),
					Background:   core.RGBA(0x0f172a, 0.96),
					BorderWidth:  1.5,
					BorderColor:  core.RGBA(0x64748b, 0.55),
					CornerRadius: 16,
					Padding:      core.All(18),
					Gap:          14,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											return zhClass(a.bundle.ClassByIndex(a.activeClassIdx())) + " · 天赋专精树"
										},
										Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{Background: core.RGBA(0x78350f, 0.72), CornerRadius: 8, Padding: core.Symmetric(3, 9)},
										Children: []core.Node{
											core.Text{
												TestID: "talent-points",
												ContentFunc: func() string {
													pts := uint8(0)
													if prof := a.profileSig.Get(); prof != nil {
														pts = prof.TalentPoints
													}
													return fmt.Sprintf("可用天赋点：%d", pts)
												},
												Style: core.Style{Color: core.RGB(0xfde047), FontSize: 11, FontWeight: core.FontWeightBold},
											},
										},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 8},
								Children: []core.Node{
									base.Button{
										TestID: "talent-reset",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdInvestTalent, Arg: 255})
											}
										},
										Style: core.Style{Background: core.RGBA(0x7f1d1d, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
										Children: []core.Node{
											core.Text{Content: "重置天赋", Style: core.Style{Color: core.RGB(0xfecaca), FontSize: 12, FontWeight: core.FontWeightSemibold}},
										},
									},
									base.Button{
										TestID: "talent-close",
										OnPress: func(core.PressEvent) {
											a.talentOpen.Set(false)
										},
										Style: core.Style{Background: core.RGBA(0x334155, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
										Children: []core.Node{
											core.Text{Content: "关闭 (N)", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
										},
									},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 14},
						Children: []core.Node{
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 8},
								Children: []core.Node{
									core.Text{Content: "专精一 · 核心强化", Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 12, FontWeight: core.FontWeightBold}},
									talentCard(0),
									talentCard(1),
									talentCard(2),
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 8},
								Children: []core.Node{
									core.Text{Content: "专精二 · 爆发与元素", Style: core.Style{Color: core.RGB(0xfbbf24), FontSize: 12, FontWeight: core.FontWeightBold}},
									talentCard(3),
									talentCard(4),
									talentCard(5),
								},
							},
						},
					},
				},
			},
		},
	}
}
