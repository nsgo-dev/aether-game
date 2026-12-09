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
			Style: core.Style{
				Direction:    core.Row,
				Background:   core.RGB(0x0d0b16),
				BorderWidth:  1,
				BorderColor:  core.RGB(0x2f2547),
				CornerRadius: 3,
				Overflow:     core.Hidden,
			},
			Children: []core.Node{
				// Subtle 3pt left status accent bar (gold active, emerald done, muted locked)
				core.View{
					StyleFunc: func() core.Style {
						qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
						accent := core.RGB(0x334155)
						if active && qv.Completed {
							accent = core.RGB(0x22c55e)
						} else if active {
							accent = core.RGB(0xfacc15)
						}
						return core.Style{
							Width:      core.Pt(3),
							Background: accent,
						}
					},
				},
				core.View{
					Style: core.Style{
						FlexGrow:   1,
						FlexShrink: core.Shrink(1),
						Padding:    core.Symmetric(8, 10),
						Gap:        3,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{
									Content: zhQuestTitle(q.Title),
									StyleFunc: func() core.Style {
										qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
										col := core.RGB(0x94a3b8)
										if active && qv.Completed {
											col = core.RGB(0x86efac)
										} else if active {
											col = core.RGB(0xfef08a)
										}
										return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
									},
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
									StyleFunc: func() core.Style {
										qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
										col := core.RGB(0x64748b)
										if active && qv.Completed {
											col = core.RGB(0x4ade80)
										} else if active {
											col = core.RGB(0xfacc15)
										}
										return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightSemibold}
									},
								},
							},
						},
						core.Text{
							Content: desc,
							Style:   core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
						},
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 1}},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										qv, active := findQuestViewByTitle(a.profileSig.Get(), q.Title)
										if !active {
											return "完成前置解锁"
										}
										return zhQuestSummary(qv.Summary)
									},
									Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10.5, FontWeight: core.FontWeightMedium},
								},
								core.Text{
									Content: rewardsText,
									Style:   core.Style{Color: core.RGB(0x4ade80), FontSize: 10, FontWeight: core.FontWeightSemibold},
								},
							},
						},
					},
				},
			},
		}
	}

	const questWinW = core.Points(460)
	const questWinH = core.Points(480)

	return base.FloatingWindow{
		ID:            "quest",
		TestID:        "quest-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.questOpen.Set(false) },
		InitialOffset: a.dockRightOffset(questWinW, questWinH, 24, 92),
		DefaultSize:   core.Size{Width: questWinW, Height: questWinH},
		Style: core.Style{
			Width:        core.Pt(questWinW),
			Background:   core.RGBA(0x0b0a12, 0.96),
			BorderWidth:  1.2,
			BorderColor:  core.RGB(0x4a3975),
			CornerRadius: 4,
			Padding:      core.Edges{Top: 9, Bottom: 10, Left: 12, Right: 12},
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					core.View{
						TestID:        "quest-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								PointerEvents: core.PointerEventsNone,
								Content:       "任务日志",
								Style:         core.Style{Color: core.RGB(0xfacc15), FontSize: 14, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "quest-close",
								OnPress: func(core.PressEvent) {
									a.questOpen.Set(false)
								},
								Style: core.Style{
									Width:          core.Pt(22),
									Height:         core.Pt(22),
									Background:     core.RGB(0x8c1d18),
									BorderWidth:    1.2,
									BorderColor:    core.RGB(0xd9a74a),
									CornerRadius:   2,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.Text{
										Content: "×",
										Style:   core.Style{Color: core.RGB(0xfef08a), FontSize: 13, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0x4a3975, 0.55)},
					},
					core.View{
						Style:    core.Style{Gap: 6},
						Children: rows,
					},
				},
			}
		},
	}
}
