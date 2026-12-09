package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type lfgActivity struct {
	name       string
	kind       string
	req        string
	estTime    string
	loot       string
	wingIdx    uint8
	difficulty uint8
}

var lfgActivities = []lfgActivity{
	{name: "以太尖塔 · 普通", kind: "团队副本 · 3-5 人", req: "Lv.1+", estTime: "约 8 分钟", loot: "天穹之刃、圣光护甲", wingIdx: 0, difficulty: 0},
	{name: "以太尖塔 · 英雄", kind: "团队副本 · 5 人", req: "装等 260+", estTime: "约 12 分钟", loot: "英雄级以太套装、星辉结晶 ×40", wingIdx: 0, difficulty: 1},
	{name: "寒霜圣殿 · 英雄", kind: "团队副本 · 5 人", req: "装等 270+", estTime: "约 15 分钟", loot: "霜晶指环、寒霜主宰徽记", wingIdx: 1, difficulty: 1},
	{name: "苍穹圣殿 · 史诗", kind: "团队副本 · 5 人", req: "装等 280+", estTime: "约 18 分钟", loot: "星落传说饰品、星辉结晶 ×80", wingIdx: 2, difficulty: 2},
	{name: "随机地下城", kind: "快速匹配 · 3 人", req: "全等级", estTime: "约 5 分钟", loot: "额外奖励：星辉结晶 ×40 + 100 金", wingIdx: 0, difficulty: 0},
}

func (a *clientApp) lfgModal() core.Node {
	roleBtn := func(testID, label string, sig *core.Signal[bool]) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				sig.Set(!sig.Get())
			},
			StyleFunc: func() core.Style {
				on := sig.Get()
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if on {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1.2,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(8, 10),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if sig.Get() {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	actRows := make([]core.Node, len(lfgActivities))
	for i, act := range lfgActivities {
		idx := i
		item := act
		actRows[i] = base.Button{
			TestID: fmt.Sprintf("lfg-act-%d", idx),
			OnPress: func(core.PressEvent) {
				a.lfgSelected.Set(idx)
			},
			StyleFunc: func() core.Style {
				sel := a.lfgSelected.Get() == idx
				bg := core.RGB(0x120f20)
				border := core.RGB(0x2f2547)
				if sel {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    border,
					CornerRadius:   4,
					Padding:        core.Symmetric(9, 12),
					Gap:            8,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 2},
					Children: []core.Node{
						core.Text{Content: item.name, Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12.5, FontWeight: core.FontWeightBold}},
						core.Text{Content: item.kind + " · " + item.req, Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10.5}},
					},
				},
				core.Text{Content: item.estTime, Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 11, FontWeight: core.FontWeightSemibold}},
			},
		}
	}

	return base.FloatingWindow{
		ID:          "lfg",
		TestID:      "lfg-modal",
		Stack:       a.winStack,
		OnClose:     func() { a.lfgOpen.Set(false) },
		DefaultSize: core.Size{Width: 680, Height: 450},
		Style: core.Style{
			Width:        core.Pt(680),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 11},
				Children: []core.Node{
					core.View{
						TestID:        "lfg-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{Content: "地下城与团队查找器", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 16, FontWeight: core.FontWeightBold}},
									core.Text{Content: "选择职责后自动匹配三位一体小队", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11}},
								},
							},
							base.Button{
								TestID:  "lfg-close",
								OnPress: func(core.PressEvent) { a.lfgOpen.Set(false) },
								Style:   core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(4, 10)},
								Children: []core.Node{
									core.Text{Content: "关闭 (I)", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 12},
						Children: []core.Node{
							core.View{
								Style:    core.Style{FlexGrow: 1, Gap: 6},
								Children: actRows,
							},
							core.View{
								Style: core.Style{
									Width:        core.Pt(240),
									Background:   core.RGB(0x120f20),
									BorderWidth:  1,
									BorderColor:  core.RGB(0x3a3054),
									CornerRadius: 5,
									Padding:      core.All(12),
									Gap:          10,
								},
								Children: []core.Node{
									core.Text{Content: "选择职责", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold}},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 6},
										Children: []core.Node{
											roleBtn("lfg-role-tank", "坦克", a.lfgRoleTank),
											roleBtn("lfg-role-heal", "治疗", a.lfgRoleHeal),
											roleBtn("lfg-role-dps", "输出", a.lfgRoleDPS),
										},
									},
									core.Text{
										ContentFunc: func() string {
											sel := a.lfgSelected.Get()
											if sel < 0 || sel >= len(lfgActivities) {
												return ""
											}
											return lfgActivities[sel].name
										},
										Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13.5, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											sel := a.lfgSelected.Get()
											if sel < 0 || sel >= len(lfgActivities) {
												return ""
											}
											return "主要掉落：" + lfgActivities[sel].loot
										},
										Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 11},
									},
									core.Show{
										When: func() bool { return a.lfgQueued.Get() >= 0 },
										Then: func(*core.Scope) core.Node {
											return core.View{
												TestID: "lfg-queue-banner",
												Style: core.Style{
													Background:   core.RGB(0x1e1b4b),
													BorderWidth:  1,
													BorderColor:  core.RGB(0x818cf8),
													CornerRadius: 4,
													Padding:      core.All(8),
													Gap:          6,
												},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															q := a.lfgQueued.Get()
															if q < 0 || q >= len(lfgActivities) {
																return ""
															}
															return fmt.Sprintf("排队中：%s（已等 %d 秒）", lfgActivities[q].name, a.lfgElapsed.Get())
														},
														Style: core.Style{Color: core.RGB(0xe0e7ff), FontSize: 11, FontWeight: core.FontWeightBold},
													},
													base.Button{
														TestID: "lfg-cancel-btn",
														OnPress: func(core.PressEvent) {
															a.lfgQueued.Set(-1)
															a.lfgElapsed.Set(0)
														},
														Style: core.Style{Background: core.RGB(0x7f1d1d), CornerRadius: 4, Padding: core.Symmetric(5, 10), AlignItems: core.AlignCenter},
														Children: []core.Node{
															core.Text{Content: "取消排队", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
														},
													},
												},
											}
										},
										Else: func(*core.Scope) core.Node {
											return base.Button{
												TestID: "lfg-queue-btn",
												OnPress: func(core.PressEvent) {
													sel := a.lfgSelected.Get()
													if sel < 0 || sel >= len(lfgActivities) {
														sel = 0
													}
													a.lfgQueued.Set(sel)
													a.lfgElapsed.Set(0)
													a.appendLocalSystemChat("已加入匹配队列：" + lfgActivities[sel].name)
												},
												Style: core.Style{Background: core.RGB(0xd97706), BorderWidth: 1, BorderColor: core.RGB(0xfde047), CornerRadius: 4, Padding: core.Symmetric(9, 14), AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{Content: "开始匹配队列", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 12.5, FontWeight: core.FontWeightBold}},
												},
											}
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

func (a *clientApp) readyCheckOverlay() core.Node {
	return core.View{
		TestID: "ready-check-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x05040a, 0.52),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(380),
					Background:   core.RGB(0x0b0a14),
					BorderWidth:  1.6,
					BorderColor:  core.RGB(0xfacc15),
					CornerRadius: 6,
					Padding:      core.All(18),
					AlignItems:   core.AlignCenter,
					Gap:          12,
				},
				Children: []core.Node{
					core.Text{Content: "队伍已就绪", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 18, FontWeight: core.FontWeightBold}},
					core.Text{
						ContentFunc: func() string {
							idx := a.lfgReadyIdx.Get()
							if idx < 0 || idx >= len(lfgActivities) {
								return "副本小队已匹配完成，是否立即传送进入？"
							}
							return fmt.Sprintf("「%s」小队已集结（坦克 · 治疗 · 输出就绪）", lfgActivities[idx].name)
						},
						Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{
							base.Button{
								TestID: "ready-check-decline",
								OnPress: func(core.PressEvent) {
									a.lfgReadyIdx.Set(-1)
								},
								Style: core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(8, 18)},
								Children: []core.Node{
									core.Text{Content: "离开队列", Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
							base.Button{
								TestID: "ready-check-accept",
								OnPress: func(core.PressEvent) {
									idx := a.lfgReadyIdx.Get()
									a.lfgReadyIdx.Set(-1)
									a.closeAllModals()
									if a.session != nil && idx >= 0 && idx < len(lfgActivities) {
										act := lfgActivities[idx]
										_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: act.difficulty})
										_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: act.wingIdx})
									}
								},
								Style: core.Style{Background: core.RGB(0xd97706), BorderWidth: 1.2, BorderColor: core.RGB(0xfde047), CornerRadius: 4, Padding: core.Symmetric(8, 22)},
								Children: []core.Node{
									core.Text{Content: "进入副本", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 12.5, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
		},
	}
}
