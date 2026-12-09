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
	{name: "回响海沟 · 普通", kind: "地下城 · 5 人", req: "Lv.1+", estTime: "约 8 分钟", loot: "天穹之刃、圣光护甲", wingIdx: 0, difficulty: 0},
	{name: "潮汐神殿 · 普通", kind: "团队副本 · 10 人", req: "装等 260+", estTime: "约 12 分钟", loot: "潮汐守护者套装、星辉结晶 ×40", wingIdx: 0, difficulty: 1},
	{name: "寒霜圣殿 · 英雄", kind: "团队副本 · 10 人", req: "装等 270+", estTime: "约 15 分钟", loot: "霜晶指环、坐骑「潮汐鳐」", wingIdx: 1, difficulty: 1},
	{name: "苍穹圣殿 · 史诗", kind: "团队副本 · 10 人", req: "装等 280+", estTime: "约 18 分钟", loot: "星落传说饰品、星辉结晶 ×80", wingIdx: 2, difficulty: 2},
	{name: "随机地下城", kind: "快速匹配 · 5 人", req: "全等级", estTime: "约 5 分钟", loot: "额外奖励：星辉结晶 ×40", wingIdx: 0, difficulty: 0},
}

func (a *clientApp) lfgModal() core.Node {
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
					bw = 1.8
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 12,
					Padding:      core.Symmetric(12, 8),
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
						return core.Style{Color: col, FontSize: 12.5, FontWeight: core.FontWeightBold}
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
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    border,
					CornerRadius:   12,
					Padding:        core.Symmetric(11, 14),
					Gap:            10,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: item.name,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.lfgSelected.Get() == idx {
									col = aeGoldDarkText
								}
								return core.Style{Color: col, FontSize: 13.5, FontWeight: core.FontWeightBold}
							},
						},
						core.Text{Content: item.kind + " · " + item.req, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
					},
				},
				core.Text{Content: item.estTime, Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5, FontWeight: core.FontWeightSemibold}},
			},
		}
	}

	body := core.View{
		Style: core.Style{Direction: core.Row, Gap: 16},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, Gap: 8},
				Children: append(actRows, core.Show{
					When: func() bool { return a.lfgQueued.Get() >= 0 },
					Then: func(*core.Scope) core.Node {
						return core.View{
							TestID: "lfg-queue-banner",
							Style: core.Style{
								Direction:      core.Row,
								JustifyContent: core.JustifySpaceBetween,
								AlignItems:     core.AlignCenter,
								Background:     aeNavyDark,
								CornerRadius:   12,
								Padding:        core.Symmetric(10, 14),
								Gap:            10,
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										q := a.lfgQueued.Get()
										if q < 0 || q >= len(lfgActivities) {
											return ""
										}
										return fmt.Sprintf("正在排队：%s · 已等待 %d 秒", lfgActivities[q].name, a.lfgElapsed.Get())
									},
									Style: core.Style{Color: aeNavyIvory, FontSize: 12, FontWeight: core.FontWeightBold},
								},
								creamLinePillBtn("lfg-cancel-btn", "取消排队", func() {
									a.lfgQueued.Set(-1)
									a.lfgElapsed.Set(0)
								}),
							},
						}
					},
				}),
			},
			core.View{
				Style: core.Style{Width: core.Pt(250), Gap: 10},
				Children: []core.Node{
					core.Text{Content: "职责", Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							roleBtn("lfg-role-tank", "坦克", a.lfgRoleTank),
							roleBtn("lfg-role-heal", "治疗", a.lfgRoleHeal),
							roleBtn("lfg-role-dps", "输出", a.lfgRoleDPS),
						},
					},
					core.View{
						Style: creamCardStyle(core.All(14), 6),
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									sel := a.lfgSelected.Get()
									if sel < 0 || sel >= len(lfgActivities) {
										return ""
									}
									return lfgActivities[sel].name
								},
								Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold},
							},
							core.Text{
								ContentFunc: func() string {
									sel := a.lfgSelected.Get()
									if sel < 0 || sel >= len(lfgActivities) {
										return ""
									}
									return lfgActivities[sel].kind + " · " + lfgActivities[sel].req
								},
								Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
							},
							core.Text{
								ContentFunc: func() string {
									sel := a.lfgSelected.Get()
									if sel < 0 || sel >= len(lfgActivities) {
										return ""
									}
									return "主要掉落：" + lfgActivities[sel].loot
								},
								Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightSemibold},
							},
						},
					},
					core.Show{
						When: func() bool { return a.lfgQueued.Get() < 0 },
						Then: func(*core.Scope) core.Node {
							return navyPillBtn("lfg-queue-btn", "开始排队", func() {
								sel := a.lfgSelected.Get()
								if sel < 0 || sel >= len(lfgActivities) {
									sel = 0
								}
								a.lfgQueued.Set(sel)
								a.lfgElapsed.Set(0)
								a.appendLocalSystemChat("已加入匹配队列：" + lfgActivities[sel].name)
							})
						},
					},
				},
			},
		},
	}

	return a.creamPanelWindow(
		"lfg", "lfg-modal", "lfg-titlebar", "lfg-close",
		"组队查找",
		func() string { return "选择你的职责与想参加的活动，系统会为你匹配队伍" },
		nil,
		740, 470, core.Point{},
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
					Width:        core.Pt(410),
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
							if idx < 0 || idx >= len(lfgActivities) {
								return "副本小队已找到：坦克 · 治疗 · 输出就绪"
							}
							return fmt.Sprintf("「%s」的队伍已经找到：坦克 %s · 治疗 白芷 · 输出 ×3", lfgActivities[idx].name, a.activeHeroName())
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
							goldPillBtn("ready-check-accept", "进 入", func() {
								idx := a.lfgReadyIdx.Get()
								a.lfgReadyIdx.Set(-1)
								a.closeAllModals()
								if a.session != nil && idx >= 0 && idx < len(lfgActivities) {
									act := lfgActivities[idx]
									_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: act.difficulty})
									_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: act.wingIdx})
								}
							}),
						},
					},
				},
			},
		},
	}
}
