package main

import (
	"fmt"
	"math/bits"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/quest"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type achievementItem struct {
	id       string
	category string
	title    string
	desc     string
	cur      int
	target   int
	points   int
}

func (a *clientApp) achievementList() []achievementItem {
	prof := a.profileSig.Get()
	lvl := 1
	waypoints := 1
	equipped := 0
	if prof != nil {
		if prof.Level > 0 {
			lvl = int(prof.Level)
		}
		waypoints = bits.OnesCount16(prof.WaypointMask)
		for _, eq := range prof.Equipped {
			if eq != "" {
				equipped++
			}
		}
	}
	gold := a.totalGold()
	claimedMail := 0
	for _, m := range a.mails {
		if m.claimed {
			claimedMail++
		}
	}
	return []achievementItem{
		{id: "lv2", category: "成长", title: "初出茅庐", desc: "角色等级达到 2 级", cur: min(lvl, 2), target: 2, points: 10},
		{id: "kills", category: "战斗", title: "荒野猎手", desc: "累计击败 5 名敌人", cur: min(a.achKills, 5), target: 5, points: 15},
		{id: "boss", category: "副本", title: "深渊终结者", desc: "击败任意一位副本首领", cur: min(a.achBossKills, 1), target: 1, points: 25},
		{id: "glide", category: "探索", title: "风之旅者", desc: "使用风之翼累计滑翔 15 秒", cur: min(int(a.achGlideSec), 15), target: 15, points: 10},
		{id: "wp", category: "探索", title: "群岛巡礼", desc: "激活 3 座传送锚点", cur: min(waypoints, 3), target: 3, points: 15},
		{id: "pulls", category: "收藏", title: "星辉祈愿者", desc: "完成 10 次星辉祈愿", cur: min(a.achPulls, 10), target: 10, points: 10},
		{id: "gear", category: "装备", title: "整装待发", desc: "同时穿戴 3 件及以上装备", cur: min(equipped, 3), target: 3, points: 10},
		{id: "guild", category: "社交", title: "同伴的羁绊", desc: "完成公会捐献或领取邮件附件", cur: min(claimedMail+boolToInt(a.achDonated), 1), target: 1, points: 10},
		{id: "gold", category: "财富", title: "行商巨贾", desc: "累计持有 500 金币", cur: min(gold, 500), target: 500, points: 15},
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (a *clientApp) checkAchievements() {
	if a.achNotified == nil {
		a.achNotified = make(map[string]bool)
	}
	for _, it := range a.achievementList() {
		if it.cur >= it.target && !a.achNotified[it.id] {
			a.achNotified[it.id] = true
			a.phaseBannerText = fmt.Sprintf("成就达成 · %s (+%d 点)", it.title, it.points)
			a.phaseBannerUntil = time.Now().Add(3000 * time.Millisecond)
			a.appendLocalSystemChat(fmt.Sprintf("成就达成：【%s】(+%d 成就点)", it.title, it.points))
		}
	}
	if a.achVer != nil {
		a.achVer.Set(a.achVer.Get() + 1)
	}
}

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

	const questWinW = core.Points(490)
	const questWinH = core.Points(510)

	qTabBtn := func(idx int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("quest-tab-%d", idx),
			OnPress: func(core.PressEvent) {
				a.questTab.Set(idx)
			},
			StyleFunc: func() core.Style {
				active := a.questTab.Get() == idx
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 3,
					Padding:      core.Symmetric(4, 12),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if a.questTab.Get() == idx {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	achRow := func(idx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("ach-row-%d", idx),
			StyleFunc: func() core.Style {
				_ = a.achVer.Get()
				list := a.achievementList()
				border := core.RGB(0x2f2547)
				if idx < len(list) && list[idx].cur >= list[idx].target {
					border = core.RGB(0xd9a74a)
				}
				return core.Style{
					Background:   core.RGB(0x120f20),
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(7, 10),
					Gap:          4,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								_ = a.achVer.Get()
								list := a.achievementList()
								if idx >= len(list) {
									return ""
								}
								return fmt.Sprintf("[%s] %s", list[idx].category, list[idx].title)
							},
							StyleFunc: func() core.Style {
								_ = a.achVer.Get()
								list := a.achievementList()
								col := core.RGB(0xe2e8f0)
								if idx < len(list) && list[idx].cur >= list[idx].target {
									col = core.RGB(0xfef08a)
								}
								return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
							},
						},
						core.Text{
							ContentFunc: func() string {
								_ = a.achVer.Get()
								list := a.achievementList()
								if idx >= len(list) {
									return ""
								}
								it := list[idx]
								if it.cur >= it.target {
									return fmt.Sprintf("已完成 · +%d 点", it.points)
								}
								return fmt.Sprintf("%d / %d · %d 点", it.cur, it.target, it.points)
							},
							StyleFunc: func() core.Style {
								_ = a.achVer.Get()
								list := a.achievementList()
								col := core.RGB(0x94a3b8)
								if idx < len(list) && list[idx].cur >= list[idx].target {
									col = core.RGB(0x4ade80)
								}
								return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						_ = a.achVer.Get()
						list := a.achievementList()
						if idx >= len(list) {
							return ""
						}
						return list[idx].desc
					},
					Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10},
				},
				core.View{
					Style: core.Style{
						Height:       core.Pt(6),
						Background:   core.RGB(0x090812),
						CornerRadius: 3,
						Overflow:     core.Hidden,
					},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								_ = a.achVer.Get()
								list := a.achievementList()
								pct := float32(0)
								col := core.RGB(0x38bdf8)
								if idx < len(list) && list[idx].target > 0 {
									pct = float32(list[idx].cur) / float32(list[idx].target) * 100
									if pct > 100 {
										pct = 100
									}
									if list[idx].cur >= list[idx].target {
										col = core.RGB(0xfacc15)
									}
								}
								return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: col}
							},
						},
					},
				},
			},
		}
	}

	achNodes := make([]core.Node, 9)
	for i := range 9 {
		achNodes[i] = achRow(i)
	}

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
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{
										Content: "任务与成就",
										Style:   core.Style{Color: core.RGB(0xfacc15), FontSize: 14, FontWeight: core.FontWeightBold},
									},
									core.Text{
										TestID: "ach-summary",
										ContentFunc: func() string {
											_ = a.achVer.Get()
											pts, done := 0, 0
											list := a.achievementList()
											for _, it := range list {
												if it.cur >= it.target {
													pts += it.points
													done++
												}
											}
											return fmt.Sprintf("成就点数 %d · %d/%d", pts, done, len(list))
										},
										Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
									},
								},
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
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							qTabBtn(0, "任务日志"),
							qTabBtn(1, "成就系统"),
						},
					},
					core.View{
						Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0x4a3975, 0.55)},
					},
					core.Show{
						When: func() bool { return a.questTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style:    core.Style{Gap: 6},
								Children: rows,
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.Scroll{
								Style: core.Style{MaxHeight: core.Pt(395)},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Gap: 6},
										Children: achNodes,
									},
								},
							}
						},
					},
				},
			}
		},
	}
}
