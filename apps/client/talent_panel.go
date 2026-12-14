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
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if rank > 0 {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.8
				}
				return core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    border,
					CornerRadius:   12,
					Padding:        core.Symmetric(10, 14),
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
							StyleFunc: func() core.Style {
								prof := a.profileSig.Get()
								col := aeNavy
								if prof != nil && idx < len(prof.TalentRanks) && prof.TalentRanks[idx] > 0 {
									col = aeGoldDarkText
								}
								return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
							},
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
							Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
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
						bg := aeCreamPillBg
						if prof != nil && prof.TalentPoints > 0 && prof.TalentRanks[idx] < 3 {
							bg = aeGold
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 13)}
					},
					Children: []core.Node{
						core.Text{Content: "+1 研习", Style: core.Style{Color: aeGoldBtnText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	body := core.View{
		Style: core.Style{Gap: 12},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 14},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 8},
						Children: []core.Node{
							core.Text{Content: "专精一 · 核心强化", Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
							talentCard(0),
							talentCard(1),
							talentCard(2),
						},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 8},
						Children: []core.Node{
							core.Text{Content: "专精二 · 爆发与元素", Style: core.Style{Color: aeGoldDarkText, FontSize: 13, FontWeight: core.FontWeightBold}},
							talentCard(3),
							talentCard(4),
							talentCard(5),
						},
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{
						TestID: "talent-points",
						ContentFunc: func() string {
							return talentPointsSummary(a.profileSig.Get())
						},
						Style: core.Style{Color: aeTextSubOnCr, FontSize: 12, FontWeight: core.FontWeightSemibold},
					},
					base.Button{
						TestID: "talent-reset",
						OnPress: func(core.PressEvent) {
							if a.session != nil {
								_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdInvestTalent, Arg: 255})
							}
						},
						Style: core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(5, 13)},
						Children: []core.Node{
							core.Text{
								TestID:      "talent-reset-label",
								ContentFunc: func() string { return talentRespecLabel(a.profileSig.Get()) },
								Style:       core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
							},
						},
					},
				},
			},
		},
	}

	return a.creamPanelWindow(
		"talent", "talent-modal", "talent-titlebar", "talent-close",
		"天赋",
		func() string {
			return zhClass(a.bundle.ClassByIndex(a.activeClassIdx())) + " · 专精与元素天赋树"
		},
		nil,
		740, 440, core.Point{},
		func() { a.talentOpen.Set(false) },
		body,
	)
}
