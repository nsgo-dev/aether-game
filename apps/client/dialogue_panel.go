package main

import (
	"fmt"
	"strconv"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/dialogue"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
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
						Background:   core.RGBA(0x1e3a8a, 0.90),
						BorderWidth:  1.2,
						BorderColor:  core.RGB(0x60a5fa),
						CornerRadius: 9,
						Padding:      core.Symmetric(8, 14),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								st := a.dlgState.Get()
								if st == nil || idx >= len(st.choices) {
									return ""
								}
								return st.choices[idx].Text
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightSemibold},
						},
					},
				}
			},
		}
	}

	return base.FloatingWindow{
		ID:            "dialogue",
		TestID:        "dialogue-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.dlgState.Set(&dialogueViewState{open: false}) },
		InitialOffset: a.dockBottomCenterOffset(260, 108),
		DefaultSize:   core.Size{Width: 680, Height: 260},
		Style: core.Style{
			Width:        core.Pt(680),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0xd9a74a),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 12},
				Children: []core.Node{
					core.View{
						TestID:        "dialogue-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
			Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{
					TestID:        "dialogue-speaker",
					PointerEvents: core.PointerEventsNone,
					ContentFunc: func() string {
						if st := a.dlgState.Get(); st != nil {
							return st.speaker
						}
						return ""
					},
					Style: core.Style{Color: core.RGB(0xfcd34d), FontSize: 14, FontWeight: core.FontWeightBold},
				},
				base.Button{
					TestID: "dialogue-close",
					OnPress: func(core.PressEvent) {
						a.dlgState.Set(&dialogueViewState{open: false})
					},
					Style: core.Style{Background: core.RGB(0x8c1d18), BorderWidth: 1.2, BorderColor: core.RGB(0xd9a74a), CornerRadius: 3, Padding: core.Symmetric(2, 7)},
					Children: []core.Node{
						core.Text{Content: "×", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold}},
					},
				},
			},
		},
					core.Text{
						TestID: "dialogue-text",
						ContentFunc: func() string {
							if st := a.dlgState.Get(); st != nil {
								return st.text
							}
							return ""
						},
						Style: core.Style{Color: core.RGB(0xf1f5f9), FontSize: 13},
					},
					core.Show{
						When: func() bool {
							st := a.dlgState.Get()
							return st != nil && len(st.choices) > 0
						},
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 8},
								Children: []core.Node{
									choiceBtn(0),
									choiceBtn(1),
									choiceBtn(2),
									choiceBtn(3),
								},
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyEnd},
								Children: []core.Node{
									base.Button{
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
										Style: core.Style{Background: core.RGB(0x2563eb), CornerRadius: 8, Padding: core.Symmetric(7, 16)},
										Children: []core.Node{
											core.Text{Content: "继续", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightBold}},
										},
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
