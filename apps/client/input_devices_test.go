package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/input"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTouchLayoutIsValidAndDrivesBoundActions(t *testing.T) {
	layout := aetherTouchLayout()
	if err := input.ValidateTouchLayout(layout); err != nil {
		t.Fatalf("touch layout invalid: %v", err)
	}
	known := map[string]bool{}
	for _, fk := range fixedKeybinds {
		known[fk.action] = true
	}
	for _, kb := range rebindableKeybinds {
		known[kb.action] = true
	}
	need := map[string]bool{"skill1": true, "skill2": true, "skill3": true, "skill4": true, "skill5": true, "skill6": true, "jump": true, "dash": true, "interact": true}
	for _, c := range layout.Controls {
		if c.Kind != input.TouchKindButton {
			continue
		}
		if !known[c.Action] {
			t.Fatalf("touch button %s drives unknown action %q", c.ID, c.Action)
		}
		delete(need, c.Action)
	}
	if len(need) != 0 {
		t.Fatalf("touch layout lacks buttons for %v", need)
	}
}

func TestGamepadMapsMoveCameraAndAbilities(t *testing.T) {
	need := []string{"skill1", "skill2", "skill3", "skill4", "skill5", "skill6", "jump", "dash", "interact"}
	for _, a := range need {
		if len(gamepadButtonBindings[a]) == 0 {
			t.Fatalf("no controller button for %s", a)
		}
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "pad-room", name: "Pad", classIdx: 0, ephemeralSave: true})
		return node
	}, nsgotest.Size(900, 600), nsgotest.NoGPU())
	const step = time.Second / 30
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if _, ok := state.session.Snapshot(); ok {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	app.ConnectGamepad(0, "Xbox Wireless Controller")
	app.SetGamepadAxis(0, gamepad.AxisLeftY, -1)
	app.Advance(step)
	if z := state.actions.Axis("move_z"); z > -0.9 {
		t.Fatalf("left stick up should move forward (move_z -1), got %v", z)
	}
	app.SetGamepadAxis(0, gamepad.AxisLeftY, 0)

	yaw := state.camYaw
	app.SetGamepadAxis(0, gamepad.AxisRightX, 1)
	for range 6 {
		app.Advance(step)
	}
	app.SetGamepadAxis(0, gamepad.AxisRightX, 0)
	if state.camYaw >= yaw {
		t.Fatalf("right stick right should turn the camera like a rightward drag: yaw %v -> %v", yaw, state.camYaw)
	}

	app.SetGamepadButton(0, gamepad.ButtonLB, 1)
	app.Advance(step)
	if !state.actions.Pressed("skill2") {
		t.Fatal("LB should press skill 2")
	}
	app.SetGamepadButton(0, gamepad.ButtonLB, 0)
	app.SetGamepadButton(0, gamepad.ButtonSouth, 1)
	app.Advance(step)
	if !state.actions.Pressed("jump") {
		t.Fatal("A should press jump")
	}
	app.SetGamepadButton(0, gamepad.ButtonSouth, 0)

	// Rebinding a key keeps the controller button on the action.
	state.rebindAction("skill2", "j")
	app.SetGamepadButton(0, gamepad.ButtonLB, 1)
	app.Advance(step)
	if !state.actions.Pressed("skill2") {
		t.Fatal("LB must still press skill 2 after rebinding its key")
	}
}

func TestTouchControlsMoveAttackAndOrbit(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "touch-room", name: "Touch", classIdx: 0, ephemeralSave: true, touchControls: true})
		return node
	}, nsgotest.Size(900, 600), nsgotest.NoGPU())
	const step = time.Second / 30
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if _, ok := state.session.Snapshot(); ok {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if state.touch == nil {
		t.Fatal("expected touch controls")
	}
	frames := map[string]core.Bounds{}
	for _, c := range state.touch.Controls() {
		frames[c.ID] = c.Frame
	}
	center := func(b core.Bounds) core.Point {
		return core.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}
	}

	// Push the move stick up: the character walks forward.
	stick := center(frames["move"])
	f := app.Touch("id:aether-root", stick)
	f.Move(core.Point{X: stick.X, Y: stick.Y - 60})
	app.Advance(step)
	_, rawZ := state.analogMove(0, 0)
	if rawZ > -0.5 {
		t.Fatalf("stick up should move forward, got rawZ=%v", rawZ)
	}
	f.Lift()
	app.Advance(step)
	if _, rawZ := state.analogMove(0, 0); rawZ != 0 {
		t.Fatalf("stick should recenter after lift, got rawZ=%v", rawZ)
	}

	// Hold the attack button: skill 1 is pressed.
	atk := app.Touch("id:aether-root", center(frames["attack"]))
	app.Advance(step)
	if !state.actions.Pressed("skill1") {
		t.Fatal("attack button should press skill 1")
	}
	atk.Lift()
	app.Advance(step)
	// The raid meter sits under the attack button at this size; the tap must not press it through the control.
	if state.anyModalOpen() {
		t.Fatalf("tapping the attack button also pressed the HUD beneath it (meter open=%v)", state.meterOpen.Get())
	}

	// A one-finger drag on open world (not on a control) orbits the camera.
	yaw := state.camYaw
	worldPt := core.Point{X: 450, Y: 300}
	for _, b := range frames {
		if b.Contains(worldPt) {
			t.Fatalf("test point %v lies on a control", worldPt)
		}
	}
	drag := app.Touch("id:aether-root", worldPt)
	drag.Move(core.Point{X: worldPt.X + 80, Y: worldPt.Y})
	drag.Lift()
	if state.camYaw >= yaw {
		t.Fatalf("dragging right on the world should turn the camera: yaw %v -> %v", yaw, state.camYaw)
	}

	// With a window open the controls stop taking touches.
	state.bagOpen.Set(true)
	app.Advance(step)
	blocked := app.Touch("id:aether-root", center(frames["attack"]))
	app.Advance(step)
	if state.actions.Pressed("skill1") {
		t.Fatal("touch controls must not fire while a window is open")
	}
	blocked.Lift()
}
