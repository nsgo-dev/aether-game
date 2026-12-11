package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) activeEventView() *protocol.EventSystemView {
	prof := a.profileSig.Get()
	if prof == nil {
		return nil
	}
	return prof.Events
}

func (a *clientApp) sendEventCmd(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEventAction, Arg: arg})
}

// festivalCountdownText renders the server's festival window (ExtTagEventWindow) as the time left in the open festival or until the next one; it is empty when the server sent no window.
func festivalCountdownText(prof *protocol.ProfileUpdate) string {
	if prof == nil {
		return ""
	}
	raw, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagEventWindow)
	if !ok {
		return ""
	}
	win, err := protocol.DecodeEventWindow(raw)
	if err != nil {
		return ""
	}
	span := func(sec int64) string {
		sec = max(sec, 0)
		if sec >= 86400 {
			return tr("festival.days", sec/86400, sec%86400/3600)
		}
		return tr("festival.hours", sec/3600, sec%3600/60)
	}
	date := func(unix int64) string { return time.Unix(unix, 0).UTC().Format("01-02") }
	if win.Active {
		return tr("festival.ends", date(win.End), span(win.End-win.ServerNow))
	}
	name := ""
	if int(win.Festival) < len(progression.FestivalCatalog) {
		name = progression.FestivalCatalog[win.Festival].Name
	}
	return tr("festival.next", name, date(win.Start), span(win.Start-win.ServerNow))
}

func (a *clientApp) readyEventRewardCount() int {
	ev := a.activeEventView()
	if ev == nil {
		return 0
	}
	cnt := 0
	if !ev.CheckInClaimedToday && ev.CheckInDays < 7 {
		cnt++
	}
	if ev.WorldEventRewardReady {
		cnt++
	}
	for i, q := range progression.FestivalQuestCatalog {
		if ev.FestQuestClaimedMask&(1<<uint(i)) == 0 && ev.FestQuestProg[i] >= q.Target {
			cnt++
		}
	}
	for i, t := range progression.SeasonPassCatalog {
		if ev.SeasonLevel >= t.Level && ev.SeasonPassClaimedMask&(1<<uint(i)) == 0 {
			cnt++
		}
	}
	for i, c := range progression.SeasonChallengeCatalog {
		if ev.SeasonChallengeClaimedMask&(1<<uint(i)) == 0 && ev.SeasonChallengeProg[i] >= c.Target {
			cnt++
		}
	}
	return cnt
}

func (a *clientApp) eventModal() core.Node {
	// ── Tab 0: Festival Celebration, 7-Day Check-In, Blessing, Quests & Token Shop ──
	festivalBanner := core.View{
		TestID: "event-fest-banner",
		StyleFunc: func() core.Style {
			fID := uint8(0)
			if ev := a.activeEventView(); ev != nil && int(ev.FestivalID) < len(progression.FestivalCatalog) {
				fID = ev.FestivalID
			}
			col := core.RGB(progression.FestivalCatalog[fID].ColorRGB)
			return core.Style{
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     aeNavy,
				BorderWidth:    1.4,
				BorderColor:    col,
				CornerRadius:   12,
				Padding:        core.Symmetric(9, 14),
				Gap:            10,
			}
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, Gap: 3},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									fID := uint8(0)
									if ev := a.activeEventView(); ev != nil && int(ev.FestivalID) < len(progression.FestivalCatalog) {
										fID = ev.FestivalID
									}
									return "限时庆典 · " + progression.FestivalCatalog[fID].Name
								},
								Style: core.Style{Color: aeGoldText, FontSize: 13.5, FontWeight: core.FontWeightBold},
							},
							core.View{
								Style: core.Style{Background: core.RGBA(0xffffff, 0.14), CornerRadius: 999, Padding: core.Symmetric(2, 8)},
								Children: []core.Node{
									core.Text{
										TestID: "event-fest-tokens",
										ContentFunc: func() string {
											ev := a.activeEventView()
											fID := uint8(0)
											tok := uint32(0)
											if ev != nil {
												if int(ev.FestivalID) < len(progression.FestivalCatalog) {
													fID = ev.FestivalID
												}
												tok = ev.FestivalTokens
											}
											return fmt.Sprintf("%s %d", progression.FestivalCatalog[fID].Token, tok)
										},
										Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10.5, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							fID := uint8(0)
							if ev := a.activeEventView(); ev != nil && int(ev.FestivalID) < len(progression.FestivalCatalog) {
								fID = ev.FestivalID
							}
							return progression.FestivalCatalog[fID].Subtitle
						},
						Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10.5},
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
				Children: []core.Node{
					base.Button{
						TestID:  "event-fest-checkin",
						OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActFestCheckIn) },
						StyleFunc: func() core.Style {
							ev := a.activeEventView()
							bg := aeGold
							if ev != nil && (ev.CheckInClaimedToday || ev.CheckInDays >= 7) {
								bg = core.RGBA(0x22c55e, 0.28)
							}
							return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 11)}
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									ev := a.activeEventView()
									if ev == nil {
										return "第 1 日签到"
									}
									if ev.CheckInDays >= 7 {
										return "7日全勤"
									}
									if ev.CheckInClaimedToday {
										return fmt.Sprintf("已签到 %d/7", ev.CheckInDays)
									}
									return fmt.Sprintf("签到 Day %d", ev.CheckInDays+1)
								},
								StyleFunc: func() core.Style {
									ev := a.activeEventView()
									col := aeGoldBtnText
									if ev != nil && (ev.CheckInClaimedToday || ev.CheckInDays >= 7) {
										col = core.RGB(0x86efac)
									}
									return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
					base.Button{
						TestID:  "event-fest-bless",
						OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActFestBless) },
						Style:   core.Style{Background: core.RGB(0x7c3aed), CornerRadius: 999, Padding: core.Symmetric(5, 11)},
						Children: []core.Node{
							core.Text{Content: "领取节日赐福", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}

	// Festival schedule (from data/events.yaml, highlighted by the server's window) + 7-day check-in strip
	schedule := data.Festivals().Windows
	themeBtns := make([]core.Node, 0, len(schedule)+1)
	themeBtns = append(themeBtns, core.Text{
		TestID:      "event-fest-window",
		ContentFunc: func() string { return festivalCountdownText(a.profileSig.Get()) },
		Style:       core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
	})
	for _, win := range schedule {
		fDef := progression.FestivalCatalog[win.Festival]
		themeBtns = append(themeBtns, core.View{
			TestID: "event-theme-" + win.ID,
			StyleFunc: func() core.Style {
				active := false
				if ev := a.activeEventView(); ev != nil && ev.FestivalID == fDef.ID {
					active = true
				}
				bg := aeCreamCard
				bdr := aeCreamBorder
				if active {
					bg = core.RGB(fDef.ColorRGB)
					bdr = aeGoldBorder
				}
				return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(3, 10)}
			},
			Children: []core.Node{
				core.Text{
					Content: fDef.Name + " " + tr("festival.range", win.Start, win.End),
					StyleFunc: func() core.Style {
						col := aeNavy
						if ev := a.activeEventView(); ev != nil && ev.FestivalID == fDef.ID {
							col = core.RGB(0xffffff)
						}
						return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
					},
				},
			},
		})
	}

	checkInRow := make([]core.Node, 7)
	for i := range 7 {
		d := progression.FestivalCheckInRewards[i]
		dayIdx := uint8(i)
		checkInRow[i] = core.View{
			StyleFunc: func() core.Style {
				ev := a.activeEventView()
				claimed := ev != nil && ev.CheckInDays > dayIdx
				next := ev != nil && !ev.CheckInClaimedToday && ev.CheckInDays == dayIdx
				bg := aeCreamCard
				bdr := aeCreamBorder
				if claimed {
					bg = core.RGB(0xdcfce7)
					bdr = core.RGB(0x4ade80)
				} else if next {
					bg = core.RGB(0xfef9c7)
					bdr = aeGoldBorder
				}
				return core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pt(0),
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  bdr,
					CornerRadius: 8,
					Padding:      core.Symmetric(4, 5),
					AlignItems:   core.AlignCenter,
					Gap:          1,
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						ev := a.activeEventView()
						if ev != nil && ev.CheckInDays > dayIdx {
							return fmt.Sprintf("D%d 已领", d.Day)
						}
						return fmt.Sprintf("Day %d", d.Day)
					},
					Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold},
				},
				core.Text{
					Content: fmt.Sprintf("+%d徽章", d.Tokens),
					Style:   core.Style{Color: aeGoldDarkText, FontSize: 9, FontWeight: core.FontWeightSemibold},
				},
			},
		}
	}

	festQuestCards := make([]core.Node, len(progression.FestivalQuestCatalog))
	for i := range progression.FestivalQuestCatalog {
		q := progression.FestivalQuestCatalog[i]
		festQuestCards[i] = core.View{
			TestID: fmt.Sprintf("event-fest-quest-%d", q.Idx),
			StyleFunc: func() core.Style {
				ev := a.activeEventView()
				claimed := ev != nil && ev.FestQuestClaimedMask&(1<<q.Idx) != 0
				ready := ev != nil && !claimed && ev.FestQuestProg[q.Idx] >= q.Target
				bg := aeCreamCard
				bdr := aeCreamBorder
				if ready {
					bg = core.RGB(0xfef9e7)
					bdr = aeGoldBorder
				} else if claimed {
					bdr = core.RGB(0x86efac)
				}
				return core.Style{
					FlexGrow:       1,
					FlexBasis:      core.Pt(0),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    bdr,
					CornerRadius:   10,
					Padding:        core.Symmetric(7, 10),
					Gap:            8,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								cur := uint16(0)
								if ev := a.activeEventView(); ev != nil {
									cur = min(ev.FestQuestProg[q.Idx], q.Target)
								}
								return fmt.Sprintf("%s (%d/%d)", q.Title, cur, q.Target)
							},
							Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
						core.Text{Content: q.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 9.5}},
						core.Text{Content: fmt.Sprintf("+%d徽章 · +%d赛季经验 · +%dG", q.Tokens, q.SeasonXP, q.RewardGold), Style: core.Style{Color: aeGoldDarkText, FontSize: 9.5, FontWeight: core.FontWeightSemibold}},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("event-fest-claim-%d", q.Idx),
					OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActFestQuestClaimBase + q.Idx) },
					StyleFunc: func() core.Style {
						ev := a.activeEventView()
						claimed := ev != nil && ev.FestQuestClaimedMask&(1<<q.Idx) != 0
						ready := ev != nil && !claimed && ev.FestQuestProg[q.Idx] >= q.Target
						bg := aeCreamAlt
						if ready {
							bg = aeGold
						} else if claimed {
							bg = core.RGB(0xdcfce7)
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 10)}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								ev := a.activeEventView()
								if ev != nil && ev.FestQuestClaimedMask&(1<<q.Idx) != 0 {
									return "已领"
								}
								if ev != nil && ev.FestQuestProg[q.Idx] >= q.Target {
									return "领取"
								}
								return "进行中"
							},
							StyleFunc: func() core.Style {
								ev := a.activeEventView()
								col := aeTextSubOnCr
								if ev != nil && ev.FestQuestClaimedMask&(1<<q.Idx) != 0 {
									col = core.RGB(0x166534)
								} else if ev != nil && ev.FestQuestProg[q.Idx] >= q.Target {
									col = aeGoldBtnText
								}
								return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	festShopCards := make([]core.Node, len(progression.FestivalShopCatalog))
	for i := range progression.FestivalShopCatalog {
		item := progression.FestivalShopCatalog[i]
		festShopCards[i] = core.View{
			TestID: fmt.Sprintf("event-shop-card-%d", item.Idx),
			Style: core.Style{
				FlexGrow:       1,
				FlexBasis:      core.Pt(0),
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   10,
				Padding:        core.Symmetric(7, 10),
				Gap:            8,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{Content: item.Name, Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
						core.Text{Content: item.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 9.5}},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("event-shop-buy-%d", item.Idx),
					OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActFestShopBase + item.Idx) },
					StyleFunc: func() core.Style {
						ev := a.activeEventView()
						bg := aeCreamAlt
						if ev != nil && int(ev.FestivalTokens) >= item.CostToken {
							bg = aeNavy
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 10)}
					},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("%d 徽章", item.CostToken),
							StyleFunc: func() core.Style {
								ev := a.activeEventView()
								col := aeTextSubOnCr
								if ev != nil && int(ev.FestivalTokens) >= item.CostToken {
									col = aeGoldText
								}
								return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	tabFestival := core.View{
		Style: core.Style{Gap: 7},
		Children: []core.Node{
			festivalBanner,
			core.View{
				Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 5},
				Children: themeBtns,
			},
			core.Text{Content: "7 日庆典签到（Day 1 即领 300 星辉结晶）", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: checkInRow},
			core.Text{Content: "节日限定任务", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{festQuestCards[0], festQuestCards[1]}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{festQuestCards[2], festQuestCards[3]}},
			core.Text{Content: "节日徽章兑换商店", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{festShopCards[0], festShopCards[1]}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{festShopCards[2], festShopCards[3]}},
		},
	}

	// ── Tab 1: Live Dynamic Overworld World Events ──────────────────────────────
	activeWEBanner := core.View{
		TestID: "event-we-active-banner",
		Style: core.Style{
			Background:   aeNavy,
			BorderWidth:  1.4,
			BorderColor:  aeGoldBorder,
			CornerRadius: 12,
			Padding:      core.Symmetric(11, 14),
			Gap:          7,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{Gap: 2},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									vm := a.hud.Get()
									if !vm.weActive {
										return "当前正在侦测下一场大世界动态事件..."
									}
									def := progression.WorldEventCatalog[vm.weIdx]
									status := fmt.Sprintf("进行中 · 剩余 %ds", vm.weTimeLeft)
									if vm.weCompleted {
										status = "已完成 · 可领宝箱"
									}
									return fmt.Sprintf("实时世界事件：【%s】（%s · %s）", def.Name, def.Location, status)
								},
								Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold},
							},
							core.Text{
								ContentFunc: func() string {
									vm := a.hud.Get()
									if !vm.weActive {
										return "可在下方点击任意世界事件立即开启并前往支援"
									}
									return progression.WorldEventCatalog[vm.weIdx].Desc
								},
								Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10.5},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							vm := a.hud.Get()
							if !vm.weActive {
								return "--"
							}
							return fmt.Sprintf("%d / %d", vm.weProgress, vm.weGoal)
						},
						Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 16, FontWeight: core.FontWeightBold},
					},
				},
			},
			core.View{
				Style: core.Style{Width: core.Pct(100), Height: core.Pt(7), Background: core.RGBA(0xffffff, 0.14), CornerRadius: 4, Overflow: core.Hidden},
				Children: []core.Node{
					core.View{
						StyleFunc: func() core.Style {
							vm := a.hud.Get()
							pct := float32(0)
							if vm.weActive && vm.weGoal > 0 {
								pct = min(float32(100), float32(vm.weProgress)/float32(vm.weGoal)*100)
							}
							return core.Style{Width: core.Pct(pct), Height: core.Pt(7), Background: aeGold}
						},
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							ev := a.activeEventView()
							done := uint16(0)
							if ev != nil {
								done = ev.WorldEventsCompleted
							}
							return fmt.Sprintf("累计完成世界事件：%d 次 · 进入光柱范围按 E 或击退魔物即可推进进度", done)
						},
						Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 7},
						Children: []core.Node{
							base.Button{
								TestID: "event-we-teleport",
								OnPress: func(core.PressEvent) {
									a.sendEventCmd(protocol.EventActWETeleport)
									a.eventOpen.Set(false)
								},
								Style: core.Style{Background: core.RGB(0x2563eb), CornerRadius: 999, Padding: core.Symmetric(5, 12)},
								Children: []core.Node{
									core.Text{Content: "传送前往现场", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "event-we-contribute",
								OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActWEContribute) },
								Style:   core.Style{Background: core.RGB(0x16a34a), CornerRadius: 999, Padding: core.Symmetric(5, 12)},
								Children: []core.Node{
									core.Text{Content: "共鸣净化 (+1)", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID:  "event-we-claim",
								OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActWEClaimReward) },
								StyleFunc: func() core.Style {
									ev := a.activeEventView()
									bg := core.RGBA(0xffffff, 0.14)
									if ev != nil && ev.WorldEventRewardReady {
										bg = aeGold
									}
									return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 12)}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if ev := a.activeEventView(); ev != nil && ev.WorldEventRewardReady {
												return "开启事件宝箱!"
											}
											return "待完成领奖"
										},
										StyleFunc: func() core.Style {
											col := core.RGB(0xcbd5e1)
											if ev := a.activeEventView(); ev != nil && ev.WorldEventRewardReady {
												col = aeGoldBtnText
											}
											return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	weCards := make([]core.Node, len(progression.WorldEventCatalog))
	for i := range progression.WorldEventCatalog {
		def := progression.WorldEventCatalog[i]
		col := core.RGB(def.ColorRGB)
		weCards[i] = core.View{
			TestID: fmt.Sprintf("event-we-card-%d", def.Idx),
			StyleFunc: func() core.Style {
				vm := a.hud.Get()
				isLive := vm.weActive && vm.weIdx == def.Idx
				bg := aeCreamCard
				bdr := aeCreamBorder
				bw := core.Points(1)
				if isLive {
					bg = core.RGB(0xfef9e7)
					bdr = col
					bw = 1.6
				}
				return core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pt(0),
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  bdr,
					CornerRadius: 12,
					Padding:      core.All(12),
					Gap:          6,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: def.Name, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
						core.View{
							Style: core.Style{Background: col, CornerRadius: 999, Padding: core.Symmetric(2, 7)},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										vm := a.hud.Get()
										if vm.weActive && vm.weIdx == def.Idx {
											return "正在发生"
										}
										return def.Location
									},
									Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9.5, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
				core.Text{Content: def.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
				core.Text{
					Content: fmt.Sprintf("目标进度 %d · 限时 %ds · 坐标 (%.0f, %.0f)", def.Goal, def.DurationSec, def.X, def.Z),
					Style:   core.Style{Color: aeTextSubOnCr, FontSize: 10},
				},
				core.Text{
					Content: fmt.Sprintf("奖励：+%dG · +%d星辉 · +%d徽章 · +%d赛季经验", def.RewardGold, def.RewardShards, def.RewardTokens, def.SeasonXP),
					Style:   core.Style{Color: aeGoldDarkText, FontSize: 10, FontWeight: core.FontWeightBold},
				},
				base.Button{
					TestID:  fmt.Sprintf("event-we-trigger-%d", def.Idx),
					OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActWETriggerBase + def.Idx) },
					Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(5, 12), AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: "开启 / 聚焦该事件", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	tabWorldEvents := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			activeWEBanner,
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 10},
				Children: weCards,
			},
		},
	}

	// ── Tab 2: S1 Season Campaign, Season Pass (Lv.1-10) & Season Challenges ────
	seasonBanner := core.View{
		TestID: "event-season-banner",
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeNavy,
			BorderWidth:    1.4,
			BorderColor:    aeGoldBorder,
			CornerRadius:   12,
			Padding:        core.Symmetric(9, 14),
			Gap:            12,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, Gap: 4},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Text{Content: progression.SeasonName, Style: core.Style{Color: aeGoldText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
							core.View{
								Style: core.Style{Background: core.RGB(0x7c3aed), CornerRadius: 999, Padding: core.Symmetric(2, 8)},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											rat := 0
											if ev := a.activeEventView(); ev != nil {
												rat = int(ev.SeasonRating)
											}
											rank, _ := progression.SeasonRank(rat)
											return fmt.Sprintf("%s · %d 分", rank, rat)
										},
										Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									lv, xp := uint8(1), uint16(0)
									if ev := a.activeEventView(); ev != nil {
										lv = max(uint8(1), ev.SeasonLevel)
										xp = ev.SeasonXP
									}
									return fmt.Sprintf("通行证 Lv.%d/%d (%d/%d XP)", lv, progression.SeasonMaxLevel, xp, progression.SeasonXPPerLevel)
								},
								Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.View{
						Style: core.Style{Width: core.Pct(100), Height: core.Pt(6), Background: core.RGBA(0xffffff, 0.16), CornerRadius: 3, Overflow: core.Hidden},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									pct := float32(0)
									if ev := a.activeEventView(); ev != nil {
										if ev.SeasonLevel >= progression.SeasonMaxLevel {
											pct = 100
										} else {
											pct = min(float32(100), float32(ev.SeasonXP)/float32(progression.SeasonXPPerLevel)*100)
										}
									}
									return core.Style{Width: core.Pct(pct), Height: core.Pt(6), Background: aeGold}
								},
							},
						},
					},
				},
			},
			base.Button{
				TestID:  "event-pass-claim-all",
				OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActSeasonPassClaimAll) },
				StyleFunc: func() core.Style {
					ev := a.activeEventView()
					ready := false
					if ev != nil {
						for i, t := range progression.SeasonPassCatalog {
							if ev.SeasonLevel >= t.Level && ev.SeasonPassClaimedMask&(1<<uint(i)) == 0 {
								ready = true
								break
							}
						}
					}
					bg := core.RGBA(0xffffff, 0.14)
					if ready {
						bg = aeGold
					}
					return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(6, 13)}
				},
				Children: []core.Node{
					core.Text{
						Content: "一键领取通行证",
						StyleFunc: func() core.Style {
							ev := a.activeEventView()
							col := core.RGB(0xcbd5e1)
							if ev != nil {
								for i, t := range progression.SeasonPassCatalog {
									if ev.SeasonLevel >= t.Level && ev.SeasonPassClaimedMask&(1<<uint(i)) == 0 {
										col = aeGoldBtnText
										break
									}
								}
							}
							return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
						},
					},
				},
			},
		},
	}

	passRows := make([]core.Node, 0, 2)
	for row := 0; row < progression.SeasonMaxLevel; row += 5 {
		rowNodes := make([]core.Node, 0, 5)
		for colIdx := range 5 {
			tIdx := uint8(row + colIdx)
			tier := progression.SeasonPassCatalog[tIdx]
			rowNodes = append(rowNodes, core.View{
				TestID: fmt.Sprintf("event-pass-tier-%d", tIdx),
				StyleFunc: func() core.Style {
					ev := a.activeEventView()
					unlocked := ev != nil && ev.SeasonLevel >= tier.Level
					claimed := ev != nil && ev.SeasonPassClaimedMask&(1<<tIdx) != 0
					bg := aeCreamCard
					bdr := aeCreamBorder
					if unlocked && !claimed {
						bg = core.RGB(0xfef9e7)
						bdr = aeGoldBorder
					} else if claimed {
						bg = core.RGB(0xdcfce7)
						bdr = core.RGB(0x4ade80)
					}
					return core.Style{
						FlexGrow:     1,
						FlexBasis:    core.Pt(0),
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  bdr,
						CornerRadius: 10,
						Padding:      core.Symmetric(6, 7),
						Gap:          4,
					}
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: fmt.Sprintf("Lv.%d", tier.Level), Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
							base.Button{
								TestID:  fmt.Sprintf("event-pass-claim-%d", tIdx),
								OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActSeasonPassClaimBase + tIdx) },
								StyleFunc: func() core.Style {
									ev := a.activeEventView()
									unlocked := ev != nil && ev.SeasonLevel >= tier.Level
									claimed := ev != nil && ev.SeasonPassClaimedMask&(1<<tIdx) != 0
									bg := aeCreamAlt
									if unlocked && !claimed {
										bg = aeGold
									} else if claimed {
										bg = core.RGB(0x16a34a)
									}
									return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											ev := a.activeEventView()
											if ev != nil && ev.SeasonPassClaimedMask&(1<<tIdx) != 0 {
												return "已领"
											}
											if ev != nil && ev.SeasonLevel >= tier.Level {
												return "领取"
											}
											return "未解锁"
										},
										StyleFunc: func() core.Style {
											ev := a.activeEventView()
											col := aeTextSubOnCr
											if ev != nil && ev.SeasonPassClaimedMask&(1<<tIdx) != 0 {
												col = core.RGB(0xffffff)
											} else if ev != nil && ev.SeasonLevel >= tier.Level {
												col = aeGoldBtnText
											}
											return core.Style{Color: col, FontSize: 9, FontWeight: core.FontWeightBold}
										},
									},
								},
							},
						},
					},
					core.Text{Content: tier.Label, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 9.5, NumberOfLines: 2}},
				},
			})
		}
		passRows = append(passRows, core.View{Style: core.Style{Direction: core.Row, Gap: 7}, Children: rowNodes})
	}

	chalCards := make([]core.Node, len(progression.SeasonChallengeCatalog))
	for i := range progression.SeasonChallengeCatalog {
		ch := progression.SeasonChallengeCatalog[i]
		chalCards[i] = core.View{
			TestID: fmt.Sprintf("event-schal-%d", ch.Idx),
			StyleFunc: func() core.Style {
				ev := a.activeEventView()
				claimed := ev != nil && ev.SeasonChallengeClaimedMask&(1<<ch.Idx) != 0
				ready := ev != nil && !claimed && ev.SeasonChallengeProg[ch.Idx] >= ch.Target
				bg := aeCreamCard
				bdr := aeCreamBorder
				if ready {
					bg = core.RGB(0xfef9e7)
					bdr = aeGoldBorder
				} else if claimed {
					bdr = core.RGB(0x86efac)
				}
				return core.Style{
					FlexGrow:       1,
					FlexBasis:      core.Pt(0),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    bdr,
					CornerRadius:   10,
					Padding:        core.Symmetric(7, 10),
					Gap:            8,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								cur := uint16(0)
								if ev := a.activeEventView(); ev != nil {
									cur = min(ev.SeasonChallengeProg[ch.Idx], ch.Target)
								}
								return fmt.Sprintf("%s (%d/%d)", ch.Title, cur, ch.Target)
							},
							Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
						core.Text{Content: ch.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 9.5}},
						core.Text{Content: fmt.Sprintf("+%d赛季经验 · +%d积分 · +%dG", ch.SeasonXP, ch.SeasonRating, ch.RewardGold), Style: core.Style{Color: aeGoldDarkText, FontSize: 9.5, FontWeight: core.FontWeightSemibold}},
					},
				},
				base.Button{
					TestID:  fmt.Sprintf("event-schal-claim-%d", ch.Idx),
					OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActSeasonChallengeClaim0 + ch.Idx) },
					StyleFunc: func() core.Style {
						ev := a.activeEventView()
						claimed := ev != nil && ev.SeasonChallengeClaimedMask&(1<<ch.Idx) != 0
						ready := ev != nil && !claimed && ev.SeasonChallengeProg[ch.Idx] >= ch.Target
						bg := aeCreamAlt
						if ready {
							bg = aeGold
						} else if claimed {
							bg = core.RGB(0xdcfce7)
						}
						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 10)}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								ev := a.activeEventView()
								if ev != nil && ev.SeasonChallengeClaimedMask&(1<<ch.Idx) != 0 {
									return "已领"
								}
								if ev != nil && ev.SeasonChallengeProg[ch.Idx] >= ch.Target {
									return "领取"
								}
								return "进行中"
							},
							StyleFunc: func() core.Style {
								ev := a.activeEventView()
								col := aeTextSubOnCr
								if ev != nil && ev.SeasonChallengeClaimedMask&(1<<ch.Idx) != 0 {
									col = core.RGB(0x166534)
								} else if ev != nil && ev.SeasonChallengeProg[ch.Idx] >= ch.Target {
									col = aeGoldBtnText
								}
								return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	tabSeason := core.View{
		Style: core.Style{Gap: 8},
		Children: []core.Node{
			seasonBanner,
			core.Text{Content: "赛季通行证奖励（Lv.1 – Lv.10）", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
			passRows[0],
			passRows[1],
			core.Text{Content: "赛季挑战目标", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{chalCards[0], chalCards[1]}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{chalCards[2], chalCards[3]}},
		},
	}

	body := core.View{
		Children: []core.Node{
			core.Show{When: func() bool { return a.eventTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return tabFestival }},
			core.Show{When: func() bool { return a.eventTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return tabWorldEvents }},
			core.Show{When: func() bool { return a.eventTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return tabSeason }},
		},
	}

	tabs := []creamTabSpec{
		{testID: "event-tab-0", label: "节日活动", active: func() bool { return a.eventTab.Get() == 0 }, onTap: func() { a.eventTab.Set(0) }},
		{testID: "event-tab-1", label: "世界事件", active: func() bool { return a.eventTab.Get() == 1 }, onTap: func() { a.eventTab.Set(1) }},
		{testID: "event-tab-2", label: "赛季活动", active: func() bool { return a.eventTab.Get() == 2 }, onTap: func() { a.eventTab.Set(2) }},
	}

	return a.creamPanelWindow(
		"events",
		"event-modal",
		"event-titlebar",
		"event-close",
		"活动与赛季中心",
		func() string {
			ev := a.activeEventView()
			if ev == nil {
				return "节日庆典 · 世界事件 · 赛季通行证 · 按 F6 打开或关闭"
			}
			fDef := progression.FestivalCatalog[min(int(ev.FestivalID), len(progression.FestivalCatalog)-1)]
			return fmt.Sprintf("%s · %s Lv.%d · 徽章 %d · 按 F6 打开或关闭", fDef.Name, progression.SeasonName, max(uint8(1), ev.SeasonLevel), ev.FestivalTokens)
		},
		tabs,
		core.Points(860),
		core.Points(580),
		core.Point{},
		func() { a.eventOpen.Set(false) },
		body,
	)
}
