package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) meterModal() core.Node {
	row := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.hud.Get().partyMembers) },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Background:   core.RGBA(0x1e293b, 0.82),
						CornerRadius: 9,
						Padding:      core.Symmetric(8, 12),
						Gap:          4,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										ms := a.hud.Get().partyMembers
										if idx >= len(ms) {
											return ""
										}
										return ms[idx].name
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold},
								},
								core.Text{
									ContentFunc: func() string {
										vm := a.hud.Get()
										if idx >= len(vm.partyMembers) {
											return ""
										}
										m := vm.partyMembers[idx]
										sec := vm.encounterSec
										if sec < 1 {
											sec = 1
										}
										return fmt.Sprintf("伤害 %d (%.1f/s)  ·  治疗 %d (%.1f/s)  ·  仇恨 %d",
											m.damage, float32(m.damage)/sec, m.healing, float32(m.healing)/sec, m.threat)
									},
									Style: core.Style{Color: core.RGB(0x93c5fd), FontSize: 11, FontWeight: core.FontWeightSemibold},
								},
							},
						},
						core.View{
							Style: core.Style{Height: core.Pt(6), Background: core.RGBA(0x0f172a, 0.9), CornerRadius: 3, Overflow: core.Hidden},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										ms := a.hud.Get().partyMembers
										if idx >= len(ms) {
											return core.Style{Height: core.Pt(6)}
										}
										var peak int32 = 1
										for _, x := range ms {
											if x.damage > peak {
												peak = x.damage
											}
										}
										pct := float32(ms[idx].damage) / float32(peak) * 100
										return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: core.RGB(0xf59e0b)}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	return base.FloatingWindow{
		ID:            "meter",
		TestID:        "meter-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.meterOpen.Set(false) },
		InitialOffset: a.dockRightOffset(560, 360, 24, 96),
		DefaultSize:   core.Size{Width: 560, Height: 360},
		Style: core.Style{
			Width:        core.Pt(560),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 10},
				Children: []core.Node{
					core.View{
						TestID:        "meter-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
			Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{
					PointerEvents: core.PointerEventsNone,
					Content:       "战斗伤害与治疗统计（DPS / HPS）",
					Style:         core.Style{Color: core.RGB(0xf8fafc), FontSize: 15, FontWeight: core.FontWeightBold},
				},
							base.Button{
								TestID: "meter-close",
								OnPress: func(core.PressEvent) {
									a.meterOpen.Set(false)
								},
								Style: core.Style{Background: core.RGBA(0x334155, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: "关闭 (P)", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					row(0),
					row(1),
					row(2),
					row(3),
					row(4),
				},
			}
		},
	}
}
