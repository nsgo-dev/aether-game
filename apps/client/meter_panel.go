package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) meterModal() core.Node {
	tabBtn := func(idx int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("meter-tab-%d", idx),
			OnPress: func(core.PressEvent) {
				a.meterTab.Set(idx)
			},
			StyleFunc: func() core.Style {
				active := a.meterTab.Get() == idx
				bg := aeSlate800.Faded(0.72)
				border := aeWhite.Faded(0.14)
				if active {
					bg = aeViolet700.Faded(0.85)
					border = aeGold
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 7,
					Padding:      core.Symmetric(5, 11),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeSlate300
						if a.meterTab.Get() == idx {
							col = aeAmber100
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	metricOf := func(m partyMemberVM, tab int) int32 {
		switch tab {
		case 1:
			return m.healing
		case 2:
			return m.threat
		case 3:
			return m.damageTaken
		default:
			return m.damage
		}
	}

	barColor := func(m partyMemberVM, tab int) core.Color {
		switch tab {
		case 1:
			return aeGreen500
		case 2:
			if m.hasAggro {
				return aeRed500
			}
			if m.threatPct >= 85 {
				return aeOrange500
			}
			return aeYellow500
		case 3:
			return aeSky400
		default:
			return aeAmber500
		}
	}

	row := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.hud.Get().partyMembers) },
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{
						Background:   aeSlate800.Faded(0.82),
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
										m := ms[idx]
										if m.hasAggro {
											return m.name + " [仇恨]"
										}
										return m.name
									},
									Style: core.Style{Color: aeSlate50, FontSize: 12, FontWeight: core.FontWeightBold},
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
										switch a.meterTab.Get() {
										case 1: // Healing + HPS + Overheal%
											overPct := 0.0
											if tot := m.healing + m.overhealing; tot > 0 {
												overPct = float64(m.overhealing) / float64(tot) * 100
											}
											return fmt.Sprintf("有效治疗 %d (%.1f/s)  ·  过量 %d (%.0f%%)",
												m.healing, float32(m.healing)/sec, m.overhealing, overPct)
										case 2: // Threat + %
											return fmt.Sprintf("仇恨 %d  ·  占比 %d%%", m.threat, m.threatPct)
										case 3: // Damage Taken + Shield
											return fmt.Sprintf("承受伤害 %d (%.1f/s)  ·  当前护盾 %d",
												m.damageTaken, float32(m.damageTaken)/sec, m.shield)
										default: // Damage + DPS + Crit%
											critPct := 0.0
											if m.totalHits > 0 {
												critPct = float64(m.critHits) / float64(m.totalHits) * 100
											}
											return fmt.Sprintf("伤害 %d (%.1f/s)  ·  暴击 %.0f%% (%d/%d)",
												m.damage, float32(m.damage)/sec, critPct, m.critHits, m.totalHits)
										}
									},
									Style: core.Style{Color: aeBlue300, FontSize: 11, FontWeight: core.FontWeightSemibold},
								},
							},
						},
						core.View{
							Style: core.Style{Height: core.Pt(6), Background: aeSlate900.Faded(0.9), CornerRadius: 3, Overflow: core.Hidden},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										ms := a.hud.Get().partyMembers
										if idx >= len(ms) {
											return core.Style{Height: core.Pt(6)}
										}
										tab := a.meterTab.Get()
										var peak int32 = 1
										for _, x := range ms {
											if v := metricOf(x, tab); v > peak {
												peak = v
											}
										}
										val := metricOf(ms[idx], tab)
										pct := float32(val) / float32(peak) * 100
										return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: barColor(ms[idx], tab)}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	// The frame is 580 wide with a 1.5 border and 16 padding on each side.
	return a.fitPanelWindow(580-2*(1.5+16), base.FloatingWindow{
		ID:            "meter",
		TestID:        "meter-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.meterOpen.Set(false) },
		InitialOffset: a.dockRightOffset(580, 390, 24, 96),
		DefaultSize:   core.Size{Width: 580, Height: 390},
		Style: core.Style{
			Width:        core.Pt(580),
			Background:   aeVoidPlum,
			BorderWidth:  1.5,
			BorderColor:  aeAmethyst,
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
								Content:       "战斗统计面板（伤害 · 治疗 · 仇恨 · 承伤）",
								Style:         core.Style{Color: aeSlate50, FontSize: 15, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "meter-close",
								Ref:    a.pad.entry("meter"),
								OnPress: func(core.PressEvent) {
									a.meterOpen.Set(false)
								},
								Style: core.Style{Background: aeSlate700.Faded(0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{ContentFunc: func() string { return "关闭 (" + a.inputHint("meter") + ")" }, Style: core.Style{Color: aeSlate200, FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							tabBtn(0, "伤害 DPS"),
							tabBtn(1, "治疗 HPS"),
							tabBtn(2, "仇恨 威胁"),
							tabBtn(3, "承伤 护盾"),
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
	})
}
