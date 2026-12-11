package main

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/game/pkg/input"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
)

// Axis names driven by controllers and the on-screen touch stick, read beside the keyboard's move_x / move_z.
const (
	axisLookX      = "look_x"
	axisLookY      = "look_y"
	axisTouchMoveX = "touch_move_x"
	axisTouchMoveY = "touch_move_y"
)

// Camera turn rates for analog look input, in radians per second at full deflection.
const (
	padYawRate   = 2.6
	padPitchRate = 1.3
	minCamPitch  = 0.18
	maxCamPitch  = 1.05
)

// gamepadButtonBindings maps actions to the W3C standard-layout controller buttons that trigger them alongside their keyboard key. The left stick moves (move_x / move_z) and the right stick turns the camera (look_x / look_y).
var gamepadButtonBindings = map[string][]gamepad.Button{
	"skill1":         {gamepad.ButtonWest},
	"skill2":         {gamepad.ButtonLB},
	"skill3":         {gamepad.ButtonRB},
	"skill4":         {gamepad.ButtonLT},
	"skill5":         {gamepad.ButtonRT},
	"skill6":         {gamepad.ButtonRightStick},
	"jump":           {gamepad.ButtonSouth},
	"dash":           {gamepad.ButtonEast},
	"interact":       {gamepad.ButtonNorth},
	"target":         {gamepad.ButtonDPadLeft},
	"pickup_loot":    {gamepad.ButtonDPadRight},
	"use_hp":         {gamepad.ButtonDPadUp},
	"use_mp":         {gamepad.ButtonDPadDown},
	"toggle_autorun": {gamepad.ButtonLeftStick},
	"minimap":        {gamepad.ButtonBack},
	"cancel":         {gamepad.ButtonStart},
}

func appendGamepadInputs(inputs []input.Input, action string) []input.Input {
	for _, b := range gamepadButtonBindings[action] {
		inputs = append(inputs, input.GamepadButton(b))
	}
	return inputs
}

// bindGamepadControls binds the controller sticks; buttons are bound with each action's keys in bindDefaultKeys / bindRebindableKey so a rebind never drops them.
func bindGamepadControls(actions *input.Actions) {
	actions.BindGamepadAxis("move_x", gamepad.AxisLeftX, input.GamepadAxisOptions{})
	actions.BindGamepadAxis("move_z", gamepad.AxisLeftY, input.GamepadAxisOptions{})
	actions.BindGamepadAxis(axisLookX, gamepad.AxisRightX, input.GamepadAxisOptions{})
	actions.BindGamepadAxis(axisLookY, gamepad.AxisRightY, input.GamepadAxisOptions{})
}

// aetherTouchLayout is the on-screen control layer for phones and tablets: a floating move stick on the left, and attack, jump, dash, interact, skills 2-6, potion and target buttons on the right. Both clusters sit at mid-height so they stay clear of the HUD's top row (party, quests, minimap) and bottom row (chat, action bar).
func aetherTouchLayout() input.TouchLayout {
	btn := func(id, action, text, label string, x, y, size float64) input.TouchControlSpec {
		return input.TouchControlSpec{
			ID:     id,
			Kind:   input.TouchKindButton,
			Anchor: input.AnchorRight,
			Offset: input.TouchOffset{X: x, Y: y},
			Size:   input.TouchSize{Width: size, Height: size},
			Action: action,
			Text:   text,
			Label:  label,
		}
	}
	return input.TouchLayout{
		Version:   input.TouchLayoutVersion,
		Reference: input.TouchSize{Width: 844, Height: 390},
		MaxScale:  1.4,
		IdleAfter: 4 * time.Second,
		IdleAlpha: 0.45,
		Controls: []input.TouchControlSpec{
			{
				ID:       "move",
				Kind:     input.TouchKindStick,
				Anchor:   input.AnchorLeft,
				Offset:   input.TouchOffset{X: 20, Y: 30},
				Size:     input.TouchSize{Width: 150, Height: 150},
				AxisX:    axisTouchMoveX,
				AxisY:    axisTouchMoveY,
				Floating: true,
				Label:    "移动摇杆",
			},
			btn("attack", "skill1", "攻", "普攻连招", 20, 50, 80),
			btn("jump", "jump", "跳", "跳跃 / 滑翔", 112, 92, 56),
			btn("dash", "dash", "闪", "冲刺闪避", 20, -40, 56),
			btn("interact", "interact", "互", "互动 / 对话 / 采集", 112, 20, 52),
			btn("skill2", "skill2", "2", "技能槽 2", 20, -108, 48),
			btn("skill3", "skill3", "3", "技能槽 3", 76, -108, 48),
			btn("skill4", "skill4", "4", "技能槽 4", 132, -108, 48),
			btn("skill5", "skill5", "5", "技能槽 5", 188, -108, 48),
			btn("skill6", "skill6", "6", "技能槽 6（元素爆发）", 188, -48, 52),
			btn("potion", "use_hp", "药", "生命药水", 188, 20, 48),
			btn("target", "target", "选", "切换目标", 188, 84, 48),
		},
	}
}

// touchControlsActive reports whether the on-screen controls take touches: only in the world view with no window, map, dialogue or chat over it.
func (a *clientApp) touchControlsActive() bool {
	if a.touch == nil || a.inLobby.Get() || a.chatOpen.Get() || a.worldMapOpen.Get() || a.anyModalOpen() {
		return false
	}
	if st := a.dlgState.Get(); st != nil && st.open {
		return false
	}
	return true
}

// onRootTouch routes touches to the on-screen controls while they are active. Lifts and cancels always pass so a finger that went down before a window opened is released.
func (a *clientApp) onRootTouch(ev core.TouchEvent) {
	if a.touch == nil {
		return
	}
	if ev.Phase == core.TouchEnd || ev.Phase == core.TouchCancel || a.touchControlsActive() {
		a.actions.OnTouch(ev)
	}
}

// pointInTouchControl reports whether p (in the root view's points) lies on an on-screen control.
func (a *clientApp) pointInTouchControl(p core.Point) bool {
	if a.touch == nil || !a.touchControlsActive() {
		return false
	}
	for _, c := range a.touch.Controls() {
		if c.Frame.Contains(p) {
			return true
		}
	}
	return false
}

// onWorldTouch turns a one-finger drag on the open world (not on a control or a HUD element) into camera orbit, as a left-mouse drag does on desktops.
func (a *clientApp) onWorldTouch(ev core.TouchEvent) {
	if a.touch == nil {
		return
	}
	switch ev.Phase {
	case core.TouchStart:
		if a.touchLookID >= 0 {
			return
		}
		for _, t := range ev.Touches {
			if t.Changed && !a.pointInTouchControl(t.Position) {
				a.touchLookID = t.ID
				a.touchLookLast = t.Position
				return
			}
		}
	case core.TouchMove:
		for _, t := range ev.Touches {
			if t.ID != a.touchLookID {
				continue
			}
			dx := float32(t.Position.X - a.touchLookLast.X)
			dy := float32(t.Position.Y - a.touchLookLast.Y)
			a.touchLookLast = t.Position
			a.orbitCamera(dx, dy)
		}
	case core.TouchEnd, core.TouchCancel:
		if ev.Phase == core.TouchCancel {
			a.touchLookID = -1
			return
		}
		for _, t := range ev.Touches {
			if t.Changed && t.ID == a.touchLookID {
				a.touchLookID = -1
			}
		}
	}
}

// orbitCamera applies a drag of (dx, dy) points to the lobby orbit or the world camera, with the same rates as a mouse drag.
func (a *clientApp) orbitCamera(dx, dy float32) {
	if a.inLobby.Get() {
		a.lobbyOrbitYaw -= dx * dragTurnRate * 1.4
		return
	}
	if a.anyModalOpen() {
		return
	}
	a.camYaw -= dx * dragTurnRate
	a.camPitch = clampCamPitch(a.camPitch + dy*dragPitchRate)
}

func clampCamPitch(p float32) float32 {
	return min(max(p, minCamPitch), maxCamPitch)
}

// stepInputDevices advances the touch layer and applies the right-stick camera for one fixed step of dt.
func (a *clientApp) stepInputDevices(dt time.Duration) {
	if a.touch != nil {
		active := a.touchControlsActive()
		if a.touchWasActive && !active {
			a.touch.Reset()
		}
		a.touchWasActive = active
		a.touch.Update(dt)
		var shields []core.Bounds
		if a.touch.Visible() && active {
			a.touchFrame.Set(a.touchFrame.Get() + 1)
			for _, c := range a.touch.Controls() {
				shields = append(shields, c.Frame)
			}
		}
		a.touchShields.Set(shields)
	}
	if a.inLobby.Get() || a.chatOpen.Get() {
		return
	}
	lx := float32(a.actions.Axis(axisLookX))
	ly := float32(a.actions.Axis(axisLookY))
	if lx == 0 && ly == 0 {
		return
	}
	sec := float32(dt.Seconds())
	a.camYaw -= lx * padYawRate * sec
	a.camPitch = clampCamPitch(a.camPitch + ly*padPitchRate*sec)
}

// equalBounds reports whether two shield lists are the same, so the shield layer only re-renders when the controls move, show or hide.
func equalBounds(x, y []core.Bounds) bool {
	return slices.Equal(x, y)
}

// touchShieldLayer places one empty pressable view over each visible touch control. The root view's responder hands the finger to the controls, but presses are delivered separately to the innermost pressable view, so without a shield a tap on a control also presses whatever HUD element lies under it. Shields exist only while the controls are shown and accepting touches, so mouse and keyboard players reach the HUD as before.
func (a *clientApp) touchShieldLayer() core.Node {
	slots := make([]core.Node, len(aetherTouchLayout().Controls))
	for i := range slots {
		frame := func() (core.Bounds, bool) {
			s := a.touchShields.Get()
			if i >= len(s) {
				return core.Bounds{}, false
			}
			return s[i], true
		}
		slots[i] = core.Show{
			When: func() bool { _, ok := frame(); return ok },
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID:  fmt.Sprintf("touch-shield-%d", i),
					OnPress: func(core.PressEvent) {},
					StyleFunc: func() core.Style {
						b, _ := frame()
						return core.Style{
							Position: core.Absolute,
							Left:     core.Pt(b.Origin.X),
							Top:      core.Pt(b.Origin.Y),
							Width:    core.Pt(b.Size.Width),
							Height:   core.Pt(b.Size.Height),
						}
					},
				}
			},
		}
	}
	return core.View{
		TestID:        "touch-shields",
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position: core.Absolute,
			Top:      core.Pt(0),
			Right:    core.Pt(0),
			Bottom:   core.Pt(0),
			Left:     core.Pt(0),
		},
		Children: slots,
	}
}

// analogMove adds the touch stick to the keyboard/controller move axes; the stick's Y is up-positive while move_z is forward-negative.
func (a *clientApp) analogMove(rawX, rawZ float32) (float32, float32) {
	if a.touch == nil {
		return rawX, rawZ
	}
	rawX += float32(a.actions.Axis(axisTouchMoveX))
	rawZ -= float32(a.actions.Axis(axisTouchMoveY))
	clamp := func(v float32) float32 { return float32(math.Max(-1, math.Min(1, float64(v)))) }
	return clamp(rawX), clamp(rawZ)
}

// drawTouchControls draws the on-screen controls into the overlay canvas while they are active.
func (a *clientApp) drawTouchControls(d *core.Drawing) {
	_ = a.touchFrame.Get()
	if !a.touchControlsActive() {
		return
	}
	a.touch.Draw(d)
}
