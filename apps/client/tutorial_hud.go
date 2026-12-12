package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Tutorial card strings. Step titles and hints are indexed by protocol.TutorialStep*; hints take the current key label for the action they name, so rebinding a key updates the hint.
func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"tutorial.header":       "新手引导 %d/%d",
		"tutorial.skip":         "跳过引导",
		"tutorial.skip-confirm": "确认跳过？",
		"tutorial.step.0":       "移动",
		"tutorial.step.1":       "转动视角",
		"tutorial.step.2":       "普通攻击",
		"tutorial.step.3":       "释放技能",
		"tutorial.step.4":       "拾取战利品",
		"tutorial.step.5":       "穿戴装备",
		"tutorial.step.6":       "接取任务",
		"tutorial.hint.0":       "用 %s %s %s %s 走动几步",
		"tutorial.hint.1":       "按住鼠标左键左右拖动，转动视角",
		"tutorial.hint.1.pad":   "推动右摇杆，转动视角",
		"tutorial.hint.2":       "靠近野怪，按 %s 发动普通攻击",
		"tutorial.hint.3":       "按 %s 至 %s 释放一个职业技能",
		"tutorial.hint.4":       "走到发光的战利品旁，按 %s 拾取",
		"tutorial.hint.5":       "按 %s 打开背包，穿上一件装备",
		"tutorial.hint.6":       "回到圣殿城镇，按 %s 与 NPC 对话并接取一个任务",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"tutorial.header":       "Tutorial %d/%d",
		"tutorial.skip":         "Skip tutorial",
		"tutorial.skip-confirm": "Skip for good?",
		"tutorial.step.0":       "Move",
		"tutorial.step.1":       "Turn the camera",
		"tutorial.step.2":       "Basic attack",
		"tutorial.step.3":       "Use a skill",
		"tutorial.step.4":       "Pick up loot",
		"tutorial.step.5":       "Equip an item",
		"tutorial.step.6":       "Accept a quest",
		"tutorial.hint.0":       "Walk a few steps with %s %s %s %s",
		"tutorial.hint.1":       "Hold the left mouse button and drag sideways to turn the camera",
		"tutorial.hint.1.pad":   "Push the right stick to turn the camera",
		"tutorial.hint.2":       "Walk up to a monster and press %s to attack",
		"tutorial.hint.3":       "Press %s to %s to cast a class skill",
		"tutorial.hint.4":       "Walk to the glowing loot and press %s to pick it up",
		"tutorial.hint.5":       "Press %s to open your bag and equip an item",
		"tutorial.hint.6":       "Back in the Sanctuary town, press %s to talk to an NPC and accept a quest",
	})
}

// tutorialState returns the server's tutorial state from the latest ProfileUpdate (protocol.ExtTagTutorial); ok is false before the server has sent one.
func (a *clientApp) tutorialState() (protocol.TutorialView, bool) {
	prof := a.profileSig.Get()
	if prof == nil {
		return protocol.TutorialView{}, false
	}
	payload, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagTutorial)
	if !ok {
		return protocol.TutorialView{}, false
	}
	return protocol.DecodeTutorial(payload)
}

// tutorialHint returns the localized hint for step with the player's current key labels.
func (a *clientApp) tutorialHint(step uint8) string {
	key := fmt.Sprintf("tutorial.hint.%d", step)
	switch step {
	case protocol.TutorialStepMove:
		return a.tr(key, a.inputHint("forward"), a.inputHint("left"), a.inputHint("backward"), a.inputHint("right"))
	case protocol.TutorialStepCamera:
		if a.gamepadActive() {
			return a.tr("tutorial.hint.1.pad")
		}
		return a.tr(key)
	case protocol.TutorialStepBasicAttack:
		return a.tr(key, a.inputHint("skill1"))
	case protocol.TutorialStepSkill:
		return a.tr(key, a.inputHint("skill2"), a.inputHint("skill6"))
	case protocol.TutorialStepLoot:
		return a.tr(key, a.inputHint("pickup_loot"))
	case protocol.TutorialStepEquip:
		return a.tr(key, a.inputHint("bag"))
	case protocol.TutorialStepQuestFromNPC:
		return a.tr(key, a.inputHint("interact"))
	default:
		return a.tr(key)
	}
}

// tutorialHUD is the onboarding card over the upper middle of the world view. It shows the step the server says is current and disappears for good once the server reports the tutorial finished or skipped. Skipping asks for a second press because the server never brings the tutorial back.
func (a *clientApp) tutorialHUD() core.Node {
	return core.Show{
		// The card steps aside while a window is open so it never sits on top of the window's controls.
		When: func() bool {
			if a.anyModalOpen() {
				return false
			}
			tv, ok := a.tutorialState()
			return ok && tv.Active()
		},
		Then: func(cx *core.Scope) core.Node {
			confirmSkip := core.NewSignal(cx, false)
			step := func() uint8 {
				tv, _ := a.tutorialState()
				return min(tv.Step, protocol.TutorialStepCount-1)
			}
			dots := make([]core.Node, protocol.TutorialStepCount)
			for i := range dots {
				idx := uint8(i)
				dots[i] = core.View{
					StyleFunc: func() core.Style {
						col := aeIvory.Faded(0.22)
						switch cur := step(); {
						case idx < cur:
							col = aeGoldText
						case idx == cur:
							col = aeSky300
						}
						return core.Style{FlexGrow: 1, Height: core.Pt(4), CornerRadius: 2, Background: col}
					},
				}
			}
			card := core.View{
				TestID: "tutorial-card",
				Style: core.Style{
					Width:        core.Pt(226),
					Background:   aeHudDarkLite,
					BorderWidth:  1,
					BorderColor:  aeSky300.Faded(0.55),
					CornerRadius: 14,
					Padding:      core.Symmetric(9, 12),
					Gap:          5,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									return a.tr("tutorial.header", int(step())+1, int(protocol.TutorialStepCount))
								},
								Style: core.Style{Color: aeSky300, FontSize: 10, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "tutorial-skip-btn",
								OnPress: func(core.PressEvent) {
									if !confirmSkip.Get() {
										confirmSkip.Set(true)
										return
									}
									confirmSkip.Set(false)
									a.sendProfessionCmd(protocol.ProfActTutorialSkip)
								},
								Style: core.Style{CornerRadius: 999, BorderWidth: 1, BorderColor: aeHudGoldBorder, Padding: core.Symmetric(1, 8)},
								Children: []core.Node{
									core.Text{
										TestID: "tutorial-skip-label",
										ContentFunc: func() string {
											if confirmSkip.Get() {
												return a.tr("tutorial.skip-confirm")
											}
											return a.tr("tutorial.skip")
										},
										Style: core.Style{Color: aeMuted, FontSize: 9.5, FontWeight: core.FontWeightSemibold},
									},
								},
							},
						},
					},
					core.Text{
						TestID:      "tutorial-step",
						ContentFunc: func() string { return a.tr(fmt.Sprintf("tutorial.step.%d", step())) },
						Style:       core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightBold},
					},
					core.Text{
						TestID:      "tutorial-hint",
						ContentFunc: func() string { return a.tutorialHint(step()) },
						Style:       core.Style{Color: aeIvory, FontSize: 10.5, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
					},
					core.View{
						Style:    core.Style{Direction: core.Row, Gap: 3},
						Children: dots,
					},
				},
			}
			// Centered over the upper part of the world view, clear of the unit frames and the action bar; only the card itself takes input.
			return core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Position: core.Absolute, Top: core.Pct(24), Left: core.Pt(0), Right: core.Pt(0), AlignItems: core.AlignCenter},
				Children:      []core.Node{card},
			}
		},
	}
}
