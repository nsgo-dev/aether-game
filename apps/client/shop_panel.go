package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) shopModal() core.Node {
	items := a.bundle.Shop.Items
	rows := make([]core.Node, len(items))
	for i, entry := range items {
		idx := i
		se := entry
		rar, border, bg := zhItemRarity(a.bundle, se.Item)
		rows[i] = core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     bg,
				BorderWidth:    1.2,
				BorderColor:    border,
				CornerRadius:   10,
				Padding:        core.Symmetric(10, 14),
				Gap:            12,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%s  [%s]", zhItemByID(a.bundle, se.Item), rar),
							Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							Content: zhItemDesc(a.bundle, se.Item),
							Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("shop-buy-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBuyItem, Arg: uint8(idx)})
						}
					},
					StyleFunc: func() core.Style {
						prof := a.profileSig.Get()
						can := prof != nil && int(prof.Gold) >= se.Price
						btnBg := core.RGBA(0x334155, 0.72)
						if can {
							btnBg = core.RGB(0xd97706)
						}
						return core.Style{Background: btnBg, CornerRadius: 8, Padding: core.Symmetric(7, 14)}
					},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%d 金币购买", se.Price),
							Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	return base.FloatingWindow{
		ID:            "shop",
		TestID:        "shop-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.shopOpen.Set(false) },
		InitialOffset: a.dockLeftOffset(580, 420, 24, 68),
		DefaultSize:   core.Size{Width: 580, Height: 420},
		Style: core.Style{
			Width:        core.Pt(580),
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
						TestID:        "shop-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
			Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.View{
					PointerEvents: core.PointerEventsNone,
					Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{Content: "行商凯瑟琳 · 补给商店", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold}},
									core.Text{
										TestID: "shop-gold",
										ContentFunc: func() string {
											g := uint32(0)
											if prof := a.profileSig.Get(); prof != nil {
												g = prof.Gold
											}
											return fmt.Sprintf("持有金币：%d", g)
										},
										Style: core.Style{Color: core.RGB(0xfde047), FontSize: 12, FontWeight: core.FontWeightBold},
									},
								},
							},
							base.Button{
								TestID: "shop-close",
								OnPress: func(core.PressEvent) {
									a.shopOpen.Set(false)
								},
								Style: core.Style{Background: core.RGBA(0x334155, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: "关闭", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{Style: core.Style{Gap: 8}, Children: rows},
				},
			}
		},
	}
}
