package main

import (
	"fmt"
	"math/bits"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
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

func questCategoryColors(cat data.QuestCategory) (bg, fg core.Color) {
	switch cat {
	case data.QuestCatMain:
		return aeGold, aeGoldBtnText
	case data.QuestCatSide:
		return core.RGB(0x2f855a), core.RGB(0xf0fdf4)
	case data.QuestCatDaily:
		return core.RGB(0x0ea5e9), core.RGB(0xf0f9ff)
	case data.QuestCatWeekly:
		return core.RGB(0x7c3aed), core.RGB(0xf5f3ff)
	case data.QuestCatWorld:
		return core.RGB(0xd97706), core.RGB(0xfffbeb)
	default:
		return aeCreamPillBg, aeNavy
	}
}

func (a *clientApp) achievementList() []achievementItem {
	prof := a.profileSig.Get()
	if prof != nil && prof.Achievements != nil {
		ac := prof.Achievements
		out := make([]achievementItem, 9)
		for i := range 9 {
			def := progression.AchievementCatalog[i]
			cur := int(ac.Progress[i])
			// Merge in-session wish counter until Economy command round-trips.
			if i == 5 && a.achPulls > cur {
				cur = a.achPulls
			}
			if cur > int(def.Target) {
				cur = int(def.Target)
			}
			out[i] = achievementItem{
				id:       def.ID,
				category: def.Category,
				title:    def.Title,
				desc:     def.Desc,
				cur:      cur,
				target:   int(def.Target),
				points:   int(def.Points),
			}
		}
		return out
	}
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
	for _, m := range a.activeMails() {
		if m.Claimed {
			claimedMail++
		}
	}
	return []achievementItem{
		{id: "lv2", category: "成长", title: "初出茅庐", desc: "角色等级达到 2 级", cur: min(lvl, 2), target: 2, points: 10},
		{id: "kills", category: "战斗", title: "荒野猎手", desc: "累计击败 5 名敌人", cur: min(a.achKills, 5), target: 5, points: 15},
		{id: "boss", category: "副本", title: "深渊终结者", desc: "击败任意一位副本首领", cur: min(a.achBossKills, 1), target: 1, points: 25},
		{id: "glide", category: "探索", title: "风之旅者", desc: "使用滑翔翼累计滑翔 15 秒", cur: min(int(a.achGlideSec), 15), target: 15, points: 10},
		{id: "wp", category: "探索", title: "群岛巡礼", desc: "激活 3 座传送锚点", cur: min(waypoints, 3), target: 3, points: 15},
		{id: "pulls", category: "收藏", title: "祈愿者", desc: "完成 10 次星辉祈愿", cur: min(a.achPulls, 10), target: 10, points: 10},
		{id: "gear", category: "装备", title: "整装待发", desc: "同时穿戴 3 件及以上装备", cur: min(equipped, 3), target: 3, points: 10},
		{id: "guild", category: "社交", title: "同伴的力量", desc: "完成公会捐献或领取邮件附件", cur: min(claimedMail+boolToInt(a.achDonated), 1), target: 1, points: 10},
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
			if a.renderer.particles != nil && !a.renderer.vfxOff {
				if hx, hy, hz, ok := a.localHeroPos(); ok {
					a.renderer.particles.SpawnCelebrationBurst(hx, hy, hz)
				}
			}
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
		case "gold":
			parts = append(parts, fmt.Sprintf("+%d 金币", rew.Quantity()))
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
	return strings.Join(parts, " · ")
}

func findQuestViewByID(prof *protocol.ProfileUpdate, id, title string) (protocol.QuestView, bool) {
	if prof == nil {
		return protocol.QuestView{}, false
	}
	for _, qv := range prof.Quests {
		if (id != "" && qv.ID == id) || (qv.ID == "" && qv.Title == title) {
			return qv, true
		}
	}
	return protocol.QuestView{}, false
}

func questCategoryStats(prof *protocol.ProfileUpdate, cat data.QuestCategory) (done, ready, active, total int) {
	if prof == nil {
		return 0, 0, 0, 0
	}
	for _, qv := range prof.Quests {
		if data.QuestCategory(qv.Category) != cat {
			continue
		}
		total++
		switch qv.State {
		case protocol.QuestStateClaimed:
			done++
		case protocol.QuestStateReadyClaim:
			ready++
		case protocol.QuestStateActive:
			active++
		}
	}
	return done, ready, active, total
}

func (a *clientApp) sendQuestAction(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{
		Kind: protocol.CmdQuestAction,
		Arg:  arg,
	})
}

// questActionCommand addresses catalog quest idx with a per-quest sub-action (QuestActAcceptBase, QuestActAbandonBase, QuestActClaimBase or QuestActTrackBase) through Command.Ref, which reaches every quest of the catalog, not only the first protocol.MaxQuests.
func questActionCommand(base uint8, idx int) protocol.Command {
	return protocol.Command{Kind: protocol.CmdQuestAction, Arg: base, Ref: protocol.QuestRef(idx)}
}

// sendQuestRef sends questActionCommand(base, idx). The server validates the action, including the distance to the quest's giver or turn-in NPC.
func (a *clientApp) sendQuestRef(base uint8, idx int) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(questActionCommand(base, idx))
}

// questGiverLine is the quest card's region, level and turn-in NPC line.
func questGiverLine(meta data.QuestMeta) string {
	line := tr("questlog.region", meta.Region, meta.RecommendedLv)
	if name := questNPCName(meta.TurnInNPC); name != "" {
		line += tr("questlog.turnin", name)
	}
	return line
}

// questNPCName returns the display name of the NPC behind a Yarn node, or "" when there is none.
func questNPCName(node string) string {
	if npc, ok := world.FindNPCByYarnNode(node); ok {
		return npc.Name
	}
	return ""
}

func (a *clientApp) questModal() core.Node {
	allQuests := a.bundle.Quests.Quests
	rows := make([]core.Node, len(allQuests))
	for i, qDef := range allQuests {
		idx := i
		q := qDef
		meta := data.MetaForQuest(q.ID)
		catBg, catFg := questCategoryColors(meta.Category)
		catLabel := data.QuestCategoryName(meta.Category)
		rewardsText := a.formatQuestRewards(q)
		desc, ok := lookupLocale("questdesc", q.ID)
		if !ok || desc == "" {
			desc = q.Description
		}
		isMain := meta.Category == data.QuestCatMain
		hasFastTravel := meta.FastTravelIdx >= 0

		actionBtn := func(testID, label string, bg, fg, border core.Color, onPress func()) core.Node {
			return base.Button{
				TestID: testID,
				OnPress: func(core.PressEvent) {
					onPress()
				},
				Style: core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(3, 10),
				},
				Children: []core.Node{
					core.Text{
						Content: label,
						Style:   core.Style{Color: fg, FontSize: 10.5, FontWeight: core.FontWeightBold},
					},
				},
			}
		}

		rows[i] = core.Show{
			When: func() bool {
				f := a.questCatFilter.Get()
				return f == 0 || f == int(meta.Category)+1
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: "quest-row-" + q.ID,
					StyleFunc: func() core.Style {
						qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
						bg := aeCreamCard
						border := aeCreamBorder
						bw := core.Points(1.1)
						if found {
							switch qv.State {
							case protocol.QuestStateReadyClaim:
								bg = core.RGB(0xfef9e7)
								border = aeGold
								bw = 1.8
							case protocol.QuestStateActive:
								bg = aeCreamSelBg
								border = aeGoldBorder
								bw = 1.3
							}
						}
						return core.Style{
							Background:   bg,
							BorderWidth:  bw,
							BorderColor:  border,
							CornerRadius: 12,
							Padding:      core.Symmetric(9, 13),
							Gap:          5,
						}
					},
					Children: []core.Node{
						// Header row: Category badge + Title + Region/Lv + Status pill
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7, FlexGrow: 1},
									Children: []core.Node{
										core.View{
											Style: core.Style{Background: catBg, CornerRadius: 999, Padding: core.Symmetric(2, 7)},
											Children: []core.Node{
												core.Text{Content: catLabel, Style: core.Style{Color: catFg, FontSize: 10, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{
											Content: zhQuestTitle(q.Title),
											StyleFunc: func() core.Style {
												qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
												col := aeNavy
												if found && qv.State == protocol.QuestStateClaimed {
													col = core.RGB(0x2f7d4f)
												} else if found && (qv.State == protocol.QuestStateActive || qv.State == protocol.QuestStateReadyClaim) {
													col = aeGoldDarkText
												}
												return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail}
											},
										},
										core.Text{
											Content: questGiverLine(meta),
											Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, NumberOfLines: 1},
										},
									},
								},
								core.Text{
									ContentFunc: func() string {
										qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
										if !found {
											return "待解锁"
										}
										switch qv.State {
										case protocol.QuestStateReadyClaim:
											return "可领奖!"
										case protocol.QuestStateClaimed:
											return "已完成 ✓"
										case protocol.QuestStateActive:
											if qv.Tracked {
												return "进行中 · 追踪"
											}
											return "进行中"
										default:
											if isMain && len(q.Requires) > 0 {
												return "前置待解锁"
											}
											return "可接取"
										}
									},
									StyleFunc: func() core.Style {
										qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
										col := aeTextSubOnCr
										if found {
											switch qv.State {
											case protocol.QuestStateReadyClaim:
												col = core.RGB(0xb45309)
											case protocol.QuestStateClaimed:
												col = core.RGB(0x2f7d4f)
											case protocol.QuestStateActive:
												col = aeGoldDarkText
											case protocol.QuestStateAvailable:
												col = core.RGB(0x0369a1)
											}
										}
										return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
						// Description
						core.Text{
							Content: desc,
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
						},
						// Progress + Rewards + Action buttons row
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								core.View{
									Style: core.Style{FlexGrow: 1, Gap: 2},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
												if !found {
													return "完成前置解锁"
												}
												return zhQuestSummary(qv.Summary)
											},
											Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
										},
										core.Text{
											Content: "奖励：" + rewardsText,
											Style:   core.Style{Color: core.RGB(0x2f7d4f), FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
										},
									},
								},
								// Action buttons cluster
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										// ReadyClaim -> Claim Rewards
										core.Show{
											When: func() bool {
												qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
												return found && qv.State == protocol.QuestStateReadyClaim
											},
											Then: func(*core.Scope) core.Node {
												return actionBtn(
													"quest-claim-"+q.ID, "领取奖励",
													aeGold, aeGoldBtnText, aeGoldBorder,
													func() { a.sendQuestRef(protocol.QuestActClaimBase, idx) },
												)
											},
										},
										// Available (non-main or startable) -> Accept
										core.Show{
											When: func() bool {
												qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
												return found && qv.State == protocol.QuestStateAvailable
											},
											Then: func(*core.Scope) core.Node {
												return actionBtn(
													"quest-accept-"+q.ID, "接取",
													core.RGB(0x0284c7), core.RGB(0xffffff), core.RGB(0x0369a1),
													func() { a.sendQuestRef(protocol.QuestActAcceptBase, idx) },
												)
											},
										},
										// Active -> Track toggle + Fast Travel (if applicable) + Abandon (non-main)
										core.Show{
											When: func() bool {
												qv, found := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
												return found && qv.State == protocol.QuestStateActive
											},
											Then: func(*core.Scope) core.Node {
												var btns []core.Node
												btns = append(btns, base.Button{
													TestID: "quest-track-" + q.ID,
													OnPress: func(core.PressEvent) {
														a.sendQuestRef(protocol.QuestActTrackBase, idx)
													},
													StyleFunc: func() core.Style {
														qv, _ := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
														bg := aeCreamPillBg
														bd := aeCreamBorder
														if qv.Tracked {
															bg = aeCreamSelBg
															bd = aeGoldBorder
														}
														return core.Style{
															Background:   bg,
															BorderWidth:  1,
															BorderColor:  bd,
															CornerRadius: 999,
															Padding:      core.Symmetric(3, 9),
														}
													},
													Children: []core.Node{
														core.Text{
															ContentFunc: func() string {
																qv, _ := findQuestViewByID(a.profileSig.Get(), q.ID, q.Title)
																if qv.Tracked {
																	return "已追踪"
																}
																return "追踪"
															},
															Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold},
														},
													},
												})
												if hasFastTravel && meta.Category == data.QuestCatWorld {
													spot := meta.FastTravelIdx
													btns = append(btns, actionBtn(
														"quest-go-"+q.ID, "前往区域",
														core.RGB(0xd97706), core.RGB(0xffffff), core.RGB(0xb45309),
														func() {
															if a.session != nil {
																_ = a.session.SendCommand(protocol.Command{
																	Kind: protocol.CmdMovementAction,
																	Arg:  protocol.MoveActFastTravelBase + uint8(spot),
																})
															}
															a.questOpen.Set(false)
														},
													))
												}
												btns = append(btns, actionBtn(
													"quest-abandon-"+q.ID, "放弃",
													core.RGB(0xfee2e2), core.RGB(0x991b1b), core.RGB(0xfca5a5),
													func() { a.sendQuestRef(protocol.QuestActAbandonBase, idx) },
												))
												return core.View{
													Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
													Children: btns,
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

	// Category Filter Pill Bar: 0=全部, 1=主线, 2=支线, 3=日常, 4=周常, 5=世界
	catFilters := []struct {
		idx   int
		label string
		cat   data.QuestCategory
	}{
		{0, "全部", 255},
		{1, "主线", data.QuestCatMain},
		{2, "支线", data.QuestCatSide},
		{3, "日常", data.QuestCatDaily},
		{4, "周常", data.QuestCatWeekly},
		{5, "世界", data.QuestCatWorld},
	}
	catPills := make([]core.Node, len(catFilters))
	for i, cf := range catFilters {
		filterIdx := cf.idx
		baseLabel := cf.label
		catVal := cf.cat
		catPills[i] = base.Button{
			TestID: fmt.Sprintf("quest-cat-%d", filterIdx),
			OnPress: func(core.PressEvent) {
				a.questCatFilter.Set(filterIdx)
			},
			StyleFunc: func() core.Style {
				active := a.questCatFilter.Get() == filterIdx
				bg := aeCreamCard
				bd := aeCreamBorder
				if active {
					bg = aeGold
					bd = aeGoldBorder
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.1,
					BorderColor:  bd,
					CornerRadius: 999,
					Padding:      core.Symmetric(4, 12),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						prof := a.profileSig.Get()
						if filterIdx == 0 {
							ready := 0
							if prof != nil {
								for _, q := range prof.Quests {
									if q.State == protocol.QuestStateReadyClaim {
										ready++
									}
								}
							}
							if ready > 0 {
								return fmt.Sprintf("%s (%d · %d可领)", baseLabel, len(allQuests), ready)
							}
							return fmt.Sprintf("%s (%d)", baseLabel, len(allQuests))
						}
						done, ready, _, total := questCategoryStats(prof, catVal)
						if ready > 0 {
							return fmt.Sprintf("%s %d/%d · %d可领", baseLabel, done, total, ready)
						}
						return fmt.Sprintf("%s %d/%d", baseLabel, done, total)
					},
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.questCatFilter.Get() == filterIdx {
							col = aeGoldBtnText
						}
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	barBtn := func(testID, label string, bg, fg, bd core.Color, onPress func()) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				onPress()
			},
			Style: core.Style{
				Background:   bg,
				BorderWidth:  1,
				BorderColor:  bd,
				CornerRadius: 999,
				Padding:      core.Symmetric(4, 11),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: fg, FontSize: 11, FontWeight: core.FontWeightBold}},
			},
		}
	}

	// Contextual action bar for Daily / Weekly / World / Overview
	contextBar := core.View{
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1,
			BorderColor:    aeCreamBorder,
			CornerRadius:   10,
			Padding:        core.Symmetric(7, 12),
			Gap:            8,
		},
		Children: []core.Node{
			core.Text{
				TestID: "quest-context-summary",
				ContentFunc: func() string {
					prof := a.profileSig.Get()
					f := a.questCatFilter.Get()
					switch f {
					case 1:
						d, _, _, tot := questCategoryStats(prof, data.QuestCatMain)
						return fmt.Sprintf("主线剧情推进：%d/%d 章 · 自动串联接取与领奖", d, tot)
					case 2:
						d, r, _, tot := questCategoryStats(prof, data.QuestCatSide)
						return fmt.Sprintf("城镇与大陆支线：%d/%d 完成（%d 项可领奖）", d, tot, r)
					case 3:
						d, _, _, tot := questCategoryStats(prof, data.QuestCatDaily)
						bonus := "完成 4/4 解锁全勤宝箱（300G + 6碎片 + 星辰钻）"
						if prof != nil && prof.DailyBonusClaimed {
							bonus = "今日全勤宝箱已领取 ✓"
						}
						return fmt.Sprintf("今日日常委托：%d/%d · %s", d, tot, bonus)
					case 4:
						d, _, _, tot := questCategoryStats(prof, data.QuestCatWeekly)
						return fmt.Sprintf("本周高额周常挑战：%d/%d 完成 · 奖励史诗装备与强化宝石", d, tot)
					case 5:
						d, _, _, tot := questCategoryStats(prof, data.QuestCatWorld)
						return fmt.Sprintf("风起大陆世界悬赏：%d/%d 完成 · 支持一键传送前往讨伐区域", d, tot)
					default:
						dm, _, _, tm := questCategoryStats(prof, data.QuestCatMain)
						dd, _, _, td := questCategoryStats(prof, data.QuestCatDaily)
						dw, _, _, tw := questCategoryStats(prof, data.QuestCatWeekly)
						dwo, _, _, two := questCategoryStats(prof, data.QuestCatWorld)
						return fmt.Sprintf("主线 %d/%d · 日常 %d/%d · 周常 %d/%d · 世界 %d/%d", dm, tm, dd, td, dw, tw, dwo, two)
					}
				},
				Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold, FlexGrow: 1},
			},
			// Daily quick buttons
			core.Show{
				When: func() bool { return a.questCatFilter.Get() == 3 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							barBtn("quest-daily-accept-all", "一键接取日常", core.RGB(0x0284c7), core.RGB(0xffffff), core.RGB(0x0369a1), func() {
								a.sendQuestAction(protocol.QuestActAcceptAllDaily)
							}),
							base.Button{
								TestID: "quest-daily-bonus",
								OnPress: func(core.PressEvent) {
									a.sendQuestAction(protocol.QuestActClaimDailyBonus)
								},
								StyleFunc: func() core.Style {
									prof := a.profileSig.Get()
									d, _, _, tot := questCategoryStats(prof, data.QuestCatDaily)
									claimed := prof != nil && prof.DailyBonusClaimed
									bg := aeCreamCard
									bd := aeCreamBorder
									if claimed {
										bg = core.RGB(0xdcfce7)
										bd = core.RGB(0x86efac)
									} else if tot > 0 && d >= tot {
										bg = aeGold
										bd = aeGoldBorder
									}
									return core.Style{
										Background:   bg,
										BorderWidth:  1,
										BorderColor:  bd,
										CornerRadius: 999,
										Padding:      core.Symmetric(4, 10),
									}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											if prof != nil && prof.DailyBonusClaimed {
												return "全勤已领 ✓"
											}
											return "领取全勤宝箱"
										},
										StyleFunc: func() core.Style {
											prof := a.profileSig.Get()
											col := aeTextSubOnCr
											if prof != nil && prof.DailyBonusClaimed {
												col = core.RGB(0x166534)
											} else {
												d, _, _, tot := questCategoryStats(prof, data.QuestCatDaily)
												if tot > 0 && d >= tot {
													col = aeGoldBtnText
												}
											}
											return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
										},
									},
								},
							},
							barBtn("quest-daily-refresh", "刷新日常", aeCreamPillBg, aeNavy, aeCreamBorder, func() {
								a.sendQuestAction(protocol.QuestActRefreshDaily)
							}),
						},
					}
				},
			},
			// Weekly quick buttons
			core.Show{
				When: func() bool { return a.questCatFilter.Get() == 4 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							barBtn("quest-weekly-accept-all", "一键接取周常", core.RGB(0x7c3aed), core.RGB(0xffffff), core.RGB(0x6d28d9), func() {
								a.sendQuestAction(protocol.QuestActAcceptAllWeekly)
							}),
							barBtn("quest-weekly-refresh", "刷新周常", aeCreamPillBg, aeNavy, aeCreamBorder, func() {
								a.sendQuestAction(protocol.QuestActRefreshWeekly)
							}),
						},
					}
				},
			},
			// World quick buttons
			core.Show{
				When: func() bool { return a.questCatFilter.Get() == 5 },
				Then: func(*core.Scope) core.Node {
					return barBtn("quest-world-accept-all", "一键接取世界", core.RGB(0xd97706), core.RGB(0xffffff), core.RGB(0xb45309), func() {
						a.sendQuestAction(protocol.QuestActAcceptAllWorld)
					})
				},
			},
			// All-quests quick button
			core.Show{
				When: func() bool { return a.questCatFilter.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return barBtn("quest-all-accept-daily", "一键接取日常", core.RGB(0x0284c7), core.RGB(0xffffff), core.RGB(0x0369a1), func() {
						a.sendQuestAction(protocol.QuestActAcceptAllDaily)
					})
				},
			},
		},
	}

	achCard := func(idx int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("ach-row-%d", idx),
			StyleFunc: func() core.Style {
				_ = a.achVer.Get()
				list := a.achievementList()
				border := aeCreamBorder
				bw := core.Points(1)
				if idx < len(list) && list[idx].cur >= list[idx].target {
					border = aeGoldBorder
					bw = 1.6
				}
				return core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pct(30),
					Background:   aeCreamCard,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 12,
					Padding:      core.All(11),
					Gap:          5,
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
								return list[idx].title
							},
							Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.View{
							Style: core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										_ = a.achVer.Get()
										list := a.achievementList()
										if idx >= len(list) {
											return ""
										}
										return list[idx].category
									},
									Style: core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightSemibold},
								},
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
					Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11},
				},
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Height: core.Pt(7), Background: aeCreamAlt, CornerRadius: 4, Overflow: core.Hidden},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										_ = a.achVer.Get()
										list := a.achievementList()
										pct := float32(0)
										col := core.RGB(0x7fb8e8)
										if idx < len(list) && list[idx].target > 0 {
											pct = float32(list[idx].cur) / float32(list[idx].target) * 100
											if pct > 100 {
												pct = 100
											}
											if list[idx].cur >= list[idx].target {
												col = aeGoldBorder
											}
										}
										return core.Style{Width: core.Pct(pct), Height: core.Pt(7), Background: col}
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
								return fmt.Sprintf("%d/%d", list[idx].cur, list[idx].target)
							},
							Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5},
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
						it := list[idx]
						if it.cur >= it.target {
							return fmt.Sprintf("已完成 · %d 点", it.points)
						}
						return fmt.Sprintf("%d 点", it.points)
					},
					StyleFunc: func() core.Style {
						_ = a.achVer.Get()
						list := a.achievementList()
						col := core.RGB(0x9aa0b2)
						if idx < len(list) && list[idx].cur >= list[idx].target {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	achNodes := make([]core.Node, 9)
	for i := range 9 {
		achNodes[i] = achCard(i)
	}

	const questWinW = core.Points(780)
	const questWinH = core.Points(540)

	body := core.Show{
		When: func() bool { return a.questTab.Get() == 0 },
		Then: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 6},
						Children: catPills,
					},
					contextBar,
					core.Scroll{
						Style:    core.Style{Height: core.Pt(335)},
						Children: []core.Node{core.View{Style: core.Style{Gap: 7}, Children: rows}},
					},
				},
			}
		},
		Else: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Background:     aeCreamAlt,
							BorderWidth:    1,
							BorderColor:    aeCreamBorder,
							CornerRadius:   10,
							Padding:        core.Symmetric(6, 12),
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if ac := a.activeAchView(); ac != nil {
										return fmt.Sprintf("成就总分 %d 点 · 已解锁 %d/%d 项成就 · 称号 / 探索 / 统计", ac.TotalPoints, bits.OnesCount64(a.achStatus().completed), progression.AchievementCount)
									}
									return "点击右侧按钮进入完整成就与称号殿堂"
								},
								Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "quest-open-ach-hall",
								OnPress: func(core.PressEvent) {
									a.questOpen.Set(false)
									a.achOpen.Set(true)
								},
								Style: core.Style{Background: aeNavy, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
								Children: []core.Node{
									core.Text{Content: "打开成就殿堂 (F5)", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
					core.Scroll{
						Style: core.Style{Height: core.Pt(372)},
						Children: []core.Node{
							core.View{
								Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 9},
								Children: achNodes,
							},
						},
					},
				},
			}
		},
	}

	return a.creamPanelWindow(
		"quest", "quest-modal", "quest-titlebar", "quest-close",
		"任务日志",
		func() string {
			prof := a.profileSig.Get()
			done, ready, total := 0, 0, len(allQuests)
			if prof != nil && len(prof.Quests) > 0 {
				total = len(prof.Quests)
				for _, q := range prof.Quests {
					switch q.State {
					case protocol.QuestStateClaimed:
						done++
					case protocol.QuestStateReadyClaim:
						ready++
					}
				}
			}
			if ready > 0 {
				return fmt.Sprintf("已完成 %d/%d · %d 项奖励待领取 · 按 L 打开或关闭", done, total, ready)
			}
			return fmt.Sprintf("主线/支线/日常/周常/世界 · 已完成 %d/%d · 按 L 打开或关闭", done, total)
		},
		[]creamTabSpec{
			{testID: "quest-tab-0", label: "任务", active: func() bool { return a.questTab.Get() == 0 }, onTap: func() { a.questTab.Set(0) }},
			{testID: "quest-tab-1", label: "成就", active: func() bool { return a.questTab.Get() == 1 }, onTap: func() { a.questTab.Set(1) }},
		},
		questWinW, questWinH, core.Point{},
		func() { a.questOpen.Set(false) },
		body,
	)
}
