package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/quest"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) formatQuestRewards(q quest.Quest) string {
	var parts []string
	for _, rew := range q.Rewards {
		switch rew.Kind {
		case "xp":
			parts = append(parts, fmt.Sprintf("+%d 经验", rew.Quantity()))
		case "item":
			if rew.Quantity() > 1 {
				parts = append(parts, fmt.Sprintf("%s x%d", zhItemByID(a.bundle, rew.ID), rew.Quantity()))
			} else {
				parts = append(parts, zhItemByID(a.bundle, rew.ID))
			}
		}
	}
	return strings.Join(parts, "  ·  ")
}

func findQuestViewByTitle(prof *protocol.ProfileUpdate, title string) (protocol.QuestView, bool) {
	if prof == nil {
		return protocol.QuestView{}, false
	}
	for _, qv := range prof.Quests {
		if qv.Title == title {
			return qv, true
		}
	}
	return protocol.QuestView{}, false
}

func (a *clientApp) questModal() core.Node {
	allQuests := a.bundle.Quests.Quests
	rows := make([]core.Node, len(allQuests))
	for i, qDef := range allQuests {
		q := qDef
		rewardsText := a.formatQuestRewards(q)
		desc := zhQuestDescs[q.ID]
		if desc == "" {
			desc = q.Description
		}
		rows[i] = core.View{
			TestID: "quest-row-" + q.ID,
			StyleFunc: func() core.Style {
				qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
				border := core.RGBA(0x475569, 0.55)
				bg := core.RGBA(0x1e293b, 0.72)
				if active && qv.Completed {
					border = core.RGB(0x10b981)
					bg = core.RGBA(0x064e3b, 0.42)
				} else if active {
					border = core.RGB(0x38bdf8)
					bg = core.RGBA(0x0c4a6e, 0.40)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.3,
					BorderColor:  border,
					CornerRadius: 10,
					Padding:      core.Symmetric(10, 14),
					Gap:          4,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							Content: zhQuestTitle(q.Title),
							Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							ContentFunc: func() string {
								qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
								if !active {
									return "待解锁"
								}
								if qv.Completed {
									return "已完成"
								}
								return "进行中"
							},
							Style: core.Style{Color: core.RGB(0xfcd34d), FontSize: 11, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.Text{
					Content: desc,
					Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
				},
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
								if !active {
									return "前置任务完成后自动接取"
								}
								return "目标：" + zhQuestSummary(qv.Summary)
							},
							Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 11, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							Content: "奖励：" + rewardsText,
							Style:   core.Style{Color: core.RGB(0x6ee7b7), FontSize: 11, FontWeight: core.FontWeightSemibold},
						},
					},
				},
			},
		}
	}

	return base.FloatingWindow{
		ID:            "quest",
		TestID:        "quest-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.questOpen.Set(false) },
		InitialOffset: a.dockLeftOffset(620, 480, 24, 68),
		DefaultSize:   core.Size{Width: 620, Height: 480},
		Style: core.Style{
			Width:        core.Pt(620),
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
						TestID:        "quest-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
			Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{
					PointerEvents: core.PointerEventsNone,
					Content:       "任务日志 · 主线与挑战",
					Style:         core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold},
				},
							base.Button{
								TestID: "quest-close",
								OnPress: func(core.PressEvent) {
									a.questOpen.Set(false)
								},
								Style: core.Style{
									Background:   core.RGBA(0x334155, 0.85),
									CornerRadius: 8,
									Padding:      core.Symmetric(6, 12),
								},
								Children: []core.Node{
									core.Text{
										Content: "关闭",
										Style:   core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold},
									},
								},
							},
						},
					},
					core.View{
						Style:    core.Style{Gap: 8},
						Children: rows,
					},
				},
			}
		},
	}
}
