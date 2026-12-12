package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/dialogue"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

type dialogueViewState struct {
	open    bool
	node    string
	speaker string
	text    string
	choices []dialogue.Choice
	// questsFor is the Yarn node of the NPC whose quest list (<<open_npc_quests>>) is shown above the choices, or "".
	questsFor string
}

// maxDialogueChoices is how many choice buttons the dialogue overlay renders; the largest NPC menu in npc.yarn (QuestKeeper_Menu) has 10 options.
const maxDialogueChoices = 10

// maxNPCQuestRows caps the rows of the NPC quest list.
const maxNPCQuestRows = 8

// dialogueScript returns the NPC dialogue in the active UI language: npc_en.yarn for English, npc.yarn otherwise. Both share one node graph.
func (a *clientApp) dialogueScript() *dialogue.Script {
	if currentLocale() == localeEn {
		return data.NPCDialogueEN()
	}
	if a.bundle == nil {
		return nil
	}
	return a.bundle.NPCDialogue
}

// yarnServerCommands returns the server commands a dialogue command sends. The client grants nothing from dialogue: accepting quests, blessings and dungeon entry are server commands the server validates (range, prerequisites, lockouts); every other command only opens a panel.
func yarnServerCommands(ev dialogue.Event) []protocol.Command {
	switch ev.Command {
	case "accept_daily_quests":
		return []protocol.Command{{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllDaily}}
	case "accept_world_quests":
		return []protocol.Command{{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllWorld}}
	case "npc_bless":
		return []protocol.Command{{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActGrantBlessing}}
	case "enter_dungeon":
		if len(ev.Args) < 2 {
			return nil
		}
		wing, errW := strconv.Atoi(ev.Args[0])
		diff, errD := strconv.Atoi(ev.Args[1])
		if errW != nil || errD != nil || wing < 0 || wing > 255 || diff < 0 || diff > 255 {
			return nil
		}
		return []protocol.Command{
			{Kind: protocol.CmdSetDifficulty, Arg: uint8(diff)},
			{Kind: protocol.CmdEnterDungeon, Arg: uint8(wing)},
		}
	}
	return nil
}

// npcQuestOffer is one row of an NPC's quest list.
type npcQuestOffer struct {
	Index   int    // catalog index, addressed with questActionCommand
	ID      string // quest ID
	Title   string // quest title as in quests.yaml
	Summary string // objective summary from the server
	State   uint8  // protocol.QuestState*
	TurnIn  bool   // the NPC takes this quest in (State is QuestStateReadyClaim)
	Locked  bool   // offered by this NPC but a prerequisite is not turned in yet
}

// Command returns the server command of the row's button: turn in for a finished quest, accept for an offered one; ok is false for rows without an action.
func (o npcQuestOffer) Command() (protocol.Command, bool) {
	switch {
	case o.TurnIn:
		return questActionCommand(protocol.QuestActClaimBase, o.Index), true
	case o.State == protocol.QuestStateAvailable && !o.Locked:
		return questActionCommand(protocol.QuestActAcceptBase, o.Index), true
	}
	return protocol.Command{}, false
}

// npcQuestOffers lists the quests NPC node deals with, from the profile's quest views: quests it hands out (available, locked behind a prerequisite or in progress) and finished quests it takes in. Repeatable quests already done for this cycle and quests that were turned in are left out.
func npcQuestOffers(quests []protocol.QuestView, node string) []npcQuestOffer {
	book := data.QuestBook()
	state := make(map[string]uint8, len(quests))
	view := make(map[string]protocol.QuestView, len(quests))
	for _, q := range quests {
		state[q.ID] = q.State
		view[q.ID] = q
	}
	var out []npcQuestOffer
	for i, def := range book.Quests {
		q, ok := view[def.ID]
		if !ok {
			continue
		}
		meta := data.MetaForQuest(def.ID)
		o := npcQuestOffer{Index: i, ID: def.ID, Title: def.Title, Summary: q.Summary, State: q.State}
		switch {
		case q.State == protocol.QuestStateReadyClaim && meta.TurnInNPC == node:
			o.TurnIn = true
		case meta.GiverNPC != node:
			continue
		case q.State == protocol.QuestStateAvailable:
			for _, req := range def.Requires {
				if state[req] != protocol.QuestStateClaimed {
					o.Locked = true
				}
			}
		case q.State != protocol.QuestStateActive:
			continue
		}
		out = append(out, o)
	}
	return out
}

func (a *clientApp) startNPCDialogue(node string) {
	script := a.dialogueScript()
	if script == nil || !script.HasNode(node) {
		return
	}
	a.closeAllModals()
	a.dlgAutoLast = time.Now()
	a.dlgRunner = dialogue.NewRunner(script, dialogue.Options{
		OnCommand: func(ev dialogue.Event) {
			a.handleYarnCommand(ev)
		},
	})
	step, err := a.dlgRunner.Start(node)
	if err != nil {
		return
	}
	if a.session != nil {
		for i, npc := range world.TownNPCs {
			if npc.YarnNode == node {
				_ = a.session.SendCommand(protocol.Command{
					Kind: protocol.CmdQuestAction,
					Arg:  protocol.QuestActTalkNPCBase + uint8(i),
				})
				break
			}
		}
	}
	a.applyDialogueStep(node, step)
}

func (a *clientApp) applyDialogueStep(node string, step dialogue.Step) {
	cur := a.dlgState.Get()
	if node == "" && cur != nil {
		node = cur.node
	}
	// An open NPC quest list stays open while the conversation continues; choosing another option closes it (choiceBtn).
	questsFor := ""
	if cur != nil {
		questsFor = cur.questsFor
	}
	a.dlgAutoLast = time.Now()
	switch step.Kind {
	case dialogue.StepLine:
		spk := strings.TrimSpace(step.Line.Speaker)
		txt := strings.TrimSpace(step.Line.Text)
		if spk == "" {
			if before, after, ok := strings.Cut(txt, ": "); ok && len([]rune(before)) <= 20 {
				spk = strings.TrimSpace(before)
				txt = strings.TrimSpace(after)
			} else if npc, ok := world.FindNPCByYarnNode(node); ok {
				spk = npc.Name
			}
		}
		a.dlgState.Set(&dialogueViewState{
			open:      true,
			node:      node,
			speaker:   spk,
			text:      txt,
			questsFor: questsFor,
		})
	case dialogue.StepChoices:
		speaker := ""
		text := ""
		if cur != nil {
			speaker = cur.speaker
			text = cur.text
		}
		a.dlgState.Set(&dialogueViewState{
			open:      true,
			node:      node,
			speaker:   speaker,
			text:      text,
			choices:   step.Choices,
			questsFor: questsFor,
		})
	default:
		a.dlgState.Set(&dialogueViewState{open: false})
	}
}

func (a *clientApp) advanceDialogueAutoPlay(now time.Time) {
	if !a.dlgAutoPlay.Get() || a.dlgRunner == nil {
		return
	}
	st := a.dlgState.Get()
	if st == nil || !st.open || len(st.choices) > 0 {
		return
	}
	if now.Sub(a.dlgAutoLast) < 2200*time.Millisecond {
		return
	}
	step, err := a.dlgRunner.Continue()
	if err != nil {
		a.dlgState.Set(&dialogueViewState{open: false})
		return
	}
	a.applyDialogueStep(st.node, step)
}

func (a *clientApp) handleYarnCommand(ev dialogue.Event) {
	if a.session != nil {
		for _, cmd := range yarnServerCommands(ev) {
			_ = a.session.SendCommand(cmd)
		}
	}
	switch ev.Command {
	case "open_npc_quests":
		if st := a.dlgState.Get(); st != nil {
			next := *st
			next.questsFor = st.node
			a.dlgState.Set(&next)
		}
	case "open_bag":
		a.bagTab.Set(0)
		a.bagOpen.Set(true)
	case "open_forge":
		a.bagTab.Set(1)
		a.bagOpen.Set(true)
	case "open_warehouse":
		a.bagTab.Set(2)
		a.bagOpen.Set(true)
	case "open_professions":
		a.closeAllModals()
		a.profOpen.Set(true)
	case "open_pets":
		a.closeAllModals()
		a.petOpen.Set(true)
	case "open_achievements":
		a.closeAllModals()
		a.achOpen.Set(true)
	case "open_events":
		a.closeAllModals()
		a.eventOpen.Set(true)
	case "open_quests":
		a.questTab.Set(0)
		a.questOpen.Set(true)
	case "accept_daily_quests":
		a.questTab.Set(0)
		a.questCatFilter.Set(3)
		a.questOpen.Set(true)
	case "accept_world_quests":
		a.questTab.Set(0)
		a.questCatFilter.Set(5)
		a.questOpen.Set(true)
	case "open_map":
		a.worldMapOpen.Set(true)
	case "open_shop":
		a.shopTab.Set(0)
		a.shopSubMode.Set(0)
		a.shopOpen.Set(true)
	case "open_shop_sell":
		a.shopTab.Set(0)
		a.shopSubMode.Set(1)
		a.shopOpen.Set(true)
	case "open_talents":
		a.talentOpen.Set(true)
	case "open_trainer":
		a.trainerTab.Set(0)
		a.trainerOpen.Set(true)
	}
}

func (a *clientApp) dialogueNPCCardInfo(node string) (pill, status, title, desc, bullets string) {
	prof := a.profileSig.Get()
	npc, ok := world.FindNPCByYarnNode(node)
	if !ok {
		return "NPC 对话", "晨曦港", "圣殿旅者", "与风起大陆的守护者们交流，获取补给、任务与训练指导。", "· " + a.pressPrompt("interact", "可与附近 NPC 交互")
	}
	switch npc.Role {
	case world.NPCRoleTrainer:
		cls := a.bundle.ClassByIndex(a.activeClassIdx())
		pts := 0
		if prof != nil {
			pts = int(prof.TalentPoints)
		}
		return "职业训练师", "可进修", npc.Name, npc.Title,
			fmt.Sprintf("· 当前专精：%s · 可用天赋点：%d\n· 支持 6 槽技能进修、付费重置天赋与专精切换", zhClass(cls), pts)
	case world.NPCRoleMerchant:
		gold, bb := uint32(0), 0
		if prof != nil {
			gold = prof.Gold
			bb = len(prof.Buyback)
		}
		return "行商补给", "营业中", npc.Name, npc.Title,
			fmt.Sprintf("· 当前金币：%d G · 可回购记录：%d 件\n· 支持批量购药、出售背包与一键清包", gold, bb)
	case world.NPCRoleGuard:
		return "巡逻卫队", "执勤中", npc.Name, npc.Title,
			"· 沿晨曦港广场外环持续巡防\n· 野外魔物追至圣殿结界将自动脱战回营"
	case world.NPCRoleForge:
		shards := 0
		if prof != nil {
			shards = bagItemCount(prof, "aether-shard")
		}
		return "圣殿锻炉", "可强化", npc.Name, npc.Title,
			fmt.Sprintf("· 持有以太碎片：%d 枚\n· 强化至 +3/+6/+9 激活里程碑加成", shards)
	case world.NPCRoleOutpost:
		offerable, ready := 0, 0
		if prof != nil {
			for _, o := range npcQuestOffers(prof.Quests, node) {
				if o.TurnIn {
					ready++
				} else if _, ok := o.Command(); ok {
					offerable++
				}
			}
		}
		return "前哨委托", fmt.Sprintf("%d 可接 · %d 可交付", offerable, ready), npc.Name, npc.Title,
			"· 区域主线与支线由前哨守望者发布与验收\n· 站在守望者身旁才能接取或交付任务"
	case world.NPCRoleDungeon:
		return "秘境接引", "可挑战", npc.Name, npc.Title,
			"· 以太尖塔 · 寒霜圣殿 · 星陨圣殿\n· 英雄与史诗难度掉落更高阶圣遗装"
	default:
		done, ready, total := 0, 0, 0
		if prof != nil {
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
		statusTxt := fmt.Sprintf("%d/%d 完成", done, max(1, total))
		if ready > 0 {
			statusTxt = fmt.Sprintf("%d 项可领奖", ready)
		}
		return "全阶任务官", statusTxt, npc.Name, npc.Title,
			"· 涵盖主线 / 支线 / 日常 / 周常 / 世界五大体系\n· 每日完成 4 项日常委托可额外领取全勤宝箱"
	}
}

func (a *clientApp) dialogueOverlay() core.Node {
	choiceBtn := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				st := a.dlgState.Get()
				return st != nil && idx < len(st.choices)
			},
			Then: func(*core.Scope) core.Node {
				dotBg := aeGold
				dotText := "!"
				if idx == 0 {
					dotBg = aeWhite
					dotText = "★"
				} else if idx >= 2 {
					dotBg = aeDotIdle
					dotText = "→"
				}
				var entry *core.Ref
				if idx == 0 {
					entry = a.pad.entry("dialogue")
				}
				return base.Button{
					TestID: fmt.Sprintf("dialogue-choice-%d", idx),
					Ref:    entry,
					OnPress: func(core.PressEvent) {
						if a.dlgRunner == nil {
							return
						}
						st := a.dlgState.Get()
						node := ""
						if st != nil {
							node = st.node
							if st.questsFor != "" {
								next := *st
								next.questsFor = ""
								a.dlgState.Set(&next)
							}
						}
						step, err := a.dlgRunner.Choose(idx)
						if err == nil {
							a.applyDialogueStep(node, step)
						}
					},
					Style: core.Style{
						Width:        core.Pt(400),
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   aeCreamGlass,
						BorderWidth:  1,
						BorderColor:  aeCreamFrame,
						CornerRadius: 999,
						Padding:      core.Edges{Top: 5, Bottom: 5, Left: 10, Right: 20},
						Gap:          12,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Width:          core.Pt(30),
								Height:         core.Pt(30),
								CornerRadius:   15,
								Background:     dotBg,
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Text{Content: dotText, Style: core.Style{Color: aeGoldBtnText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
							},
						},
						core.Text{
							ContentFunc: func() string {
								st := a.dlgState.Get()
								if st == nil || idx >= len(st.choices) {
									return ""
								}
								return st.choices[idx].Text
							},
							Style: core.Style{FlexGrow: 1, Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightSemibold},
						},
					},
				}
			},
		}
	}

	// Full-screen cinematic anime-style NPC dialogue with dynamic NPC service card.
	return core.View{
		TestID: "dialogue-modal",
		Ref:    a.pad.scope("dialogue"),
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			// Top Row: Left Exit/Autoplay Pills | Right Dynamic NPC Context Card
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignStart,
					Padding:        core.Edges{Top: 42, Left: 40, Right: 40},
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{
							base.Button{
								TestID:  "dialogue-close",
								Ref:     a.pad.entry("dialogue" + padFallbackEntry),
								OnPress: func(core.PressEvent) { a.dlgState.Set(&dialogueViewState{open: false}) },
								Style: core.Style{
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Gap:          6,
									Height:       core.Pt(40),
									Background:   aeHudDark,
									BorderWidth:  1,
									BorderColor:  aeHudGoldStrong,
									CornerRadius: 999,
									Padding:      core.Symmetric(0, 16),
								},
								Children: []core.Node{
									core.Icon{SVG: lucide.ChevronLeft(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: aeGoldText}},
									core.Text{Content: "结束对话", Style: core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID: "dialogue-autoplay",
								OnPress: func(core.PressEvent) {
									a.dlgAutoPlay.Set(!a.dlgAutoPlay.Get())
									a.dlgAutoLast = time.Now()
								},
								StyleFunc: func() core.Style {
									bg := aeHudDark
									border := aeHudGoldBorder
									if a.dlgAutoPlay.Get() {
										bg = aeChoiceSel
										border = aeGold
									}
									return core.Style{
										Height:         core.Pt(40),
										Background:     bg,
										BorderWidth:    1,
										BorderColor:    border,
										CornerRadius:   999,
										Padding:        core.Symmetric(0, 16),
										JustifyContent: core.JustifyCenter,
									}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if a.dlgAutoPlay.Get() {
												return "自动播放 · 开"
											}
											return "自动播放"
										},
										Style: core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightSemibold},
									},
								},
							},
						},
					},
					// Right Dynamic Cream NPC Profile & Service Card
					core.View{
						TestID: "dialogue-npc-card",
						Style: core.Style{
							Width:        core.Pt(340),
							Background:   aeCreamBg,
							BorderWidth:  1.2,
							BorderColor:  aeGoldBorder,
							CornerRadius: 18,
							Padding:      core.All(7),
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{BorderWidth: 1, BorderColor: aeCreamFrame, CornerRadius: 12, Padding: core.All(14), Gap: 7},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.View{
												Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(3, 10)},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															node := ""
															if st := a.dlgState.Get(); st != nil {
																node = st.node
															}
															pill, _, _, _, _ := a.dialogueNPCCardInfo(node)
															return pill
														},
														Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold},
													},
												},
											},
											core.Text{
												ContentFunc: func() string {
													node := ""
													if st := a.dlgState.Get(); st != nil {
														node = st.node
													}
													_, status, _, _, _ := a.dialogueNPCCardInfo(node)
													return status
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightBold},
											},
										},
									},
									core.Text{
										ContentFunc: func() string {
											node := ""
											if st := a.dlgState.Get(); st != nil {
												node = st.node
											}
											_, _, title, _, _ := a.dialogueNPCCardInfo(node)
											return title
										},
										Style: core.Style{Color: aeNavy, FontSize: 19, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											node := ""
											if st := a.dlgState.Get(); st != nil {
												node = st.node
											}
											_, _, _, desc, _ := a.dialogueNPCCardInfo(node)
											return desc
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
									},
									core.Text{
										ContentFunc: func() string {
											node := ""
											if st := a.dlgState.Get(); st != nil {
												node = st.node
											}
											_, _, _, _, bullets := a.dialogueNPCCardInfo(node)
											return bullets
										},
										Style: core.Style{Color: aeNavy, FontSize: 11.5},
									},
								},
							},
						},
					},
				},
			},
			// Lower Cinematic Zone: Right-Aligned Cream Pill Choices + Bottom Vignette Speaker & Centered Dialogue Line
			core.View{
				Style: core.Style{Gap: 16},
				Children: []core.Node{
					core.Show{
						When: func() bool {
							st := a.dlgState.Get()
							return st != nil && len(st.choices) > 0
						},
						Then: func(*core.Scope) core.Node {
							btns := make([]core.Node, maxDialogueChoices)
							for i := range btns {
								btns[i] = choiceBtn(i)
							}
							return core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyEnd, AlignItems: core.AlignEnd, Padding: core.Edges{Right: 48}, Gap: 16},
								Children: []core.Node{
									a.npcQuestListPanel(),
									core.View{Style: core.Style{AlignItems: core.AlignEnd, Gap: 7}, Children: btns},
								},
							}
						},
					},
					core.View{
						Style: core.Style{
							Background:  aeDialogBg,
							BorderWidth: 1,
							BorderColor: aeHudGoldFaint,
							Padding:     core.Edges{Top: 22, Bottom: 26, Left: 64, Right: 64},
							AlignItems:  core.AlignCenter,
							Gap:         10,
						},
						Children: []core.Node{
							core.Text{
								TestID: "dialogue-speaker",
								ContentFunc: func() string {
									if st := a.dlgState.Get(); st != nil && st.speaker != "" {
										return st.speaker
									}
									return "晨曦港向导"
								},
								Style: core.Style{Color: aeGoldText, FontSize: 20, FontWeight: core.FontWeightBold},
							},
							core.Text{
								TestID: "dialogue-text",
								ContentFunc: func() string {
									if st := a.dlgState.Get(); st != nil {
										return st.text
									}
									return ""
								},
								Style: core.Style{MaxWidth: core.Pt(820), Color: aeIvory, FontSize: 16.5, FontWeight: core.FontWeightMedium, TextAlign: core.TextAlignCenter},
							},
							core.Show{
								When: func() bool {
									st := a.dlgState.Get()
									return st == nil || len(st.choices) == 0
								},
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "dialogue-continue",
										OnPress: func(core.PressEvent) {
											if a.dlgRunner == nil {
												a.dlgState.Set(&dialogueViewState{open: false})
												return
											}
											st := a.dlgState.Get()
											node := ""
											if st != nil {
												node = st.node
											}
											step, err := a.dlgRunner.Continue()
											if err != nil {
												a.dlgState.Set(&dialogueViewState{open: false})
												return
											}
											a.applyDialogueStep(node, step)
										},
										Style: core.Style{
											Background:   aeGoldWash,
											BorderWidth:  1,
											BorderColor:  aeHudGoldStrong,
											CornerRadius: 999,
											Padding:      core.Symmetric(5, 18),
										},
										Children: []core.Node{
											core.Text{Content: "继续  ∨", Style: core.Style{Color: aeGoldText, FontSize: 12.5, FontWeight: core.FontWeightBold}},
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
}

// npcOffers returns the quest list of the NPC whose list is open in the dialogue, or nil.
func (a *clientApp) npcOffers() []npcQuestOffer {
	st := a.dlgState.Get()
	prof := a.profileSig.Get()
	if st == nil || st.questsFor == "" || prof == nil {
		return nil
	}
	return npcQuestOffers(prof.Quests, st.questsFor)
}

// npcQuestListPanel renders the quest list opened by <<open_npc_quests>>: each row accepts or turns in through a server command, which the server checks against the NPC's interaction radius.
func (a *clientApp) npcQuestListPanel() core.Node {
	row := func(i int) core.Node {
		return core.Show{
			When: func() bool { return i < len(a.npcOffers()) && i < maxNPCQuestRows },
			Then: func(*core.Scope) core.Node {
				offer := func() npcQuestOffer {
					if offers := a.npcOffers(); i < len(offers) {
						return offers[i]
					}
					return npcQuestOffer{}
				}
				return core.View{
					TestID: fmt.Sprintf("npc-quest-row-%d", i),
					Style: core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Gap:          10,
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 10,
						Padding:      core.Symmetric(7, 10),
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										_ = a.locale.Get()
										return zhQuestTitle(offer().Title)
									},
									Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
								},
								core.Text{
									ContentFunc: func() string {
										o := offer()
										meta := data.MetaForQuest(o.ID)
										switch {
										case o.Locked:
											return a.tr("npcquest.locked")
										case o.State == protocol.QuestStateAvailable && meta.TurnInNPC != meta.GiverNPC:
											return a.tr("npcquest.turninat", questNPCName(meta.TurnInNPC))
										}
										return zhQuestSummary(o.Summary)
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
								},
							},
						},
						core.Show{
							When: func() bool { _, ok := offer().Command(); return ok },
							Then: func(*core.Scope) core.Node {
								return base.Button{
									TestID: fmt.Sprintf("npc-quest-action-%d", i),
									OnPress: func(core.PressEvent) {
										if cmd, ok := offer().Command(); ok && a.session != nil {
											_ = a.session.SendCommand(cmd)
										}
									},
									Style: core.Style{Background: aeGold, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if offer().TurnIn {
													return a.tr("npcquest.turnin")
												}
												return a.tr("npcquest.accept")
											},
											Style: core.Style{Color: aeGoldBtnText, FontSize: 12, FontWeight: core.FontWeightBold},
										},
									},
								}
							},
							Else: func(*core.Scope) core.Node {
								return core.Text{
									ContentFunc: func() string { return a.tr("npcquest.active") },
									Style:       core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightBold},
								}
							},
						},
					},
				}
			},
		}
	}
	rows := make([]core.Node, maxNPCQuestRows)
	for i := range rows {
		rows[i] = row(i)
	}
	return core.Show{
		When: func() bool {
			st := a.dlgState.Get()
			return st != nil && st.questsFor != ""
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: "npc-quest-panel",
				Style: core.Style{
					Width:        core.Pt(400),
					Background:   aeCreamBg,
					BorderWidth:  1.2,
					BorderColor:  aeGoldBorder,
					CornerRadius: 16,
					Padding:      core.All(12),
					Gap:          7,
				},
				Children: append([]core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string { return a.tr("npcquest.title") },
								Style:       core.Style{Color: aeNavy, FontSize: 15, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "npc-quest-close",
								OnPress: func(core.PressEvent) {
									if st := a.dlgState.Get(); st != nil {
										next := *st
										next.questsFor = ""
										a.dlgState.Set(&next)
									}
								},
								Style: core.Style{Padding: core.Symmetric(2, 8)},
								Children: []core.Node{
									core.Text{ContentFunc: func() string { return a.tr("npcquest.close") }, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.Show{
						When: func() bool { return len(a.npcOffers()) == 0 },
						Then: func(*core.Scope) core.Node {
							return core.Text{
								ContentFunc: func() string { return a.tr("npcquest.empty") },
								Style:       core.Style{Color: aeTextMutedOnCr, FontSize: 12},
							}
						},
					},
				}, rows...),
			}
		},
	}
}
