package main

import (
	"fmt"
	"strconv"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/dialogue"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

type dialogueViewState struct {
	open    bool
	speaker string
	text    string
	choices []dialogue.Choice
}

func (a *clientApp) startNPCDialogue(node string) {
	if a.bundle == nil || a.bundle.NPCDialogue == nil || !a.bundle.NPCDialogue.HasNode(node) {
		return
	}
	a.closeAllModals()
	a.dlgRunner = dialogue.NewRunner(a.bundle.NPCDialogue, dialogue.Options{
		OnCommand: func(ev dialogue.Event) {
			a.handleYarnCommand(ev)
		},
	})
	step, err := a.dlgRunner.Start(node)
	if err != nil {
		return
	}
	a.applyDialogueStep(step)
}

func (a *clientApp) applyDialogueStep(step dialogue.Step) {
	switch step.Kind {
	case dialogue.StepLine:
		a.dlgState.Set(&dialogueViewState{
			open:    true,
			speaker: step.Line.Speaker,
			text:    step.Line.Text,
		})
	case dialogue.StepChoices:
		cur := a.dlgState.Get()
		speaker := ""
		text := ""
		if cur != nil {
			speaker = cur.speaker
			text = cur.text
		}
		a.dlgState.Set(&dialogueViewState{
			open:    true,
			speaker: speaker,
			text:    text,
			choices: step.Choices,
		})
	default:
		a.dlgState.Set(&dialogueViewState{open: false})
	}
}

func (a *clientApp) handleYarnCommand(ev dialogue.Event) {
	switch ev.Command {
	case "open_bag":
		a.bagTab.Set(0)
		a.bagOpen.Set(true)
	case "open_forge":
		a.bagTab.Set(1)
		a.bagOpen.Set(true)
	case "open_quests":
		a.questOpen.Set(true)
	case "open_map":
		a.worldMapOpen.Set(true)
	case "open_shop":
		a.shopOpen.Set(true)
	case "open_talents":
		a.talentOpen.Set(true)
	case "enter_dungeon":
		if a.session != nil && len(ev.Args) >= 2 {
			wing, _ := strconv.Atoi(ev.Args[0])
			diff, _ := strconv.Atoi(ev.Args[1])
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: uint8(diff)})
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: uint8(wing)})
		}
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
					dotBg = core.RGB(0xffffff)
					dotText = "?"
				} else if idx >= 2 {
					dotBg = core.RGB(0xd8cbb0)
					dotText = "→"
				}
				return base.Button{
					TestID: fmt.Sprintf("dialogue-choice-%d", idx),
					OnPress: func(core.PressEvent) {
						if a.dlgRunner == nil {
							return
						}
						step, err := a.dlgRunner.Choose(idx)
						if err == nil {
							a.applyDialogueStep(step)
						}
					},
					Style: core.Style{
						Width:        core.Pt(380),
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   core.RGBA(0xefe8da, 0.96),
						BorderWidth:  1,
						BorderColor:  aeCreamFrame,
						CornerRadius: 999,
						Padding:      core.Edges{Top: 8, Bottom: 8, Left: 10, Right: 20},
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

	// Full-screen cinematic Genshin-style NPC dialogue matching 11_dialogue.png.
	return core.View{
		TestID: "dialogue-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			// Top Row: Left Exit/Autoplay Pills | Right Optional Cream Quest Card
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
							core.View{
								Style: core.Style{
									Height:         core.Pt(40),
									Background:     aeHudDark,
									BorderWidth:    1,
									BorderColor:    aeHudGoldBorder,
									CornerRadius:   999,
									Padding:        core.Symmetric(0, 16),
									JustifyContent: core.JustifyCenter,
								},
								Children: []core.Node{
									core.Text{Content: "自动播放", Style: core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					// Right Cream Quest Card (always visible in cinematic dialogue matching 11_dialogue.png)
					core.View{
						Style: core.Style{
							Width:        core.Pt(330),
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
											creamPillBadge("主线 · 第三章", aeGold, aeGoldBtnText),
											core.Text{Content: "可接取", Style: core.Style{Color: aeGoldDarkText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
										},
									},
									core.Text{Content: "潮汐回响", Style: core.Style{Color: aeNavy, FontSize: 20, FontWeight: core.FontWeightBold}},
									core.Text{Content: "随潮汐祭司洛温潜入沉没神殿，在艾瑟琳完全苏醒之前封印深渊之门。", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}},
									core.Text{Content: "· 将回响水晶交给洛温（5/5）\n· 在潮汐神殿击败潮汐女妖艾瑟琳", Style: core.Style{Color: aeNavy, FontSize: 11.5}},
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
							return core.View{
								Style: core.Style{AlignItems: core.AlignEnd, Padding: core.Edges{Right: 48}, Gap: 9},
								Children: []core.Node{choiceBtn(0), choiceBtn(1), choiceBtn(2), choiceBtn(3)},
							}
						},
					},
					core.View{
						Style: core.Style{
							Background:     core.RGBA(0x0b1230, 0.84),
							BorderWidth:    1,
							BorderColor:    core.RGBA(0xf3d48a, 0.22),
							Padding:        core.Edges{Top: 22, Bottom: 26, Left: 64, Right: 64},
							AlignItems:     core.AlignCenter,
							Gap:            10,
						},
						Children: []core.Node{
							core.Text{
								TestID: "dialogue-speaker",
								ContentFunc: func() string {
									if st := a.dlgState.Get(); st != nil && st.speaker != "" {
										return st.speaker
									}
									return "潮汐祭司 · 洛温"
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
											step, err := a.dlgRunner.Continue()
											if err != nil {
												a.dlgState.Set(&dialogueViewState{open: false})
												return
											}
											a.applyDialogueStep(step)
										},
										Style: core.Style{
											Background:   core.RGBA(0xf2c14e, 0.16),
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
