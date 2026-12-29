package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/input"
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
	// The new character's tutorial card ends the top-center HUD stack, whose height depends on the zone; drag from open world under it.
	if app.Exists("id:tutorial-card") {
		if b := app.Find("id:tutorial-card").Bounds(); worldPt.Y < b.Origin.Y+b.Size.Height+24 {
			worldPt.Y = b.Origin.Y + b.Size.Height + 24
		}
	}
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

// touchRequiredActions are what a phone player must reach without a keyboard: attack, the six skills, jump, dash, interact, both potions, target, the game menu and chat. Moving is the stick and the camera is a drag on the open world.
var touchRequiredActions = []string{"skill1", "skill2", "skill3", "skill4", "skill5", "skill6", "jump", "dash", "interact", "use_hp", "use_mp", "target", "cancel", "chat"}

func TestTouchLayoutsCoverEveryActionInBothOrientations(t *testing.T) {
	land, port := aetherTouchLayout(), aetherTouchLayoutPortrait()
	for name, l := range map[string]input.TouchLayout{"landscape": land, "portrait": port} {
		if err := input.ValidateTouchLayout(l); err != nil {
			t.Fatalf("%s layout invalid: %v", name, err)
		}
		have := map[string]bool{}
		sticks := 0
		for _, c := range l.Controls {
			if c.Kind == input.TouchKindStick {
				sticks++
				continue
			}
			have[c.Action] = true
		}
		if sticks != 1 {
			t.Fatalf("%s layout has %d move sticks, want 1", name, sticks)
		}
		for _, act := range touchRequiredActions {
			if !have[act] {
				t.Fatalf("%s layout has no button for %s", name, act)
			}
		}
	}
	// The shield layer allocates one slot per control of the landscape layout, so both layouts must list the same controls in the same order.
	if len(land.Controls) != len(port.Controls) {
		t.Fatalf("landscape has %d controls, portrait %d", len(land.Controls), len(port.Controls))
	}
	for i := range land.Controls {
		if land.Controls[i].ID != port.Controls[i].ID || land.Controls[i].Action != port.Controls[i].Action {
			t.Fatalf("control %d differs: landscape %s/%s, portrait %s/%s", i, land.Controls[i].ID, land.Controls[i].Action, port.Controls[i].ID, port.Controls[i].Action)
		}
	}
}

// startTouchApp seats a touch-controls character in a world of the given size and waits for its first snapshot.
func startTouchApp(t *testing.T, w, h core.Points, room string) (*nsgotest.App, *clientApp) {
	t.Helper()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: room, name: "Thumb", classIdx: 0, ephemeralSave: true, touchControls: true})
		return node
	}, nsgotest.Size(w, h), nsgotest.NoGPU())
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if _, ok := state.session.Snapshot(); ok {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	app.Advance(time.Second / 30)
	if state.touch == nil {
		t.Fatal("expected touch controls")
	}
	return app, state
}

func TestTouchControlsFitPhoneScreensAt44pt(t *testing.T) {
	for _, tc := range []struct {
		name      string
		w, h      core.Points
		reference input.TouchSize
	}{
		{"portrait 360x640", 360, 640, input.TouchSize{Width: 360, Height: 640}},
		{"landscape 844x390", 844, 390, input.TouchSize{Width: 844, Height: 390}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, state := startTouchApp(t, tc.w, tc.h, "touch-fit-room")
			if got := state.touch.Layout().Reference; got != tc.reference {
				t.Fatalf("layout reference = %+v, want %+v for this orientation", got, tc.reference)
			}
			screen := core.Bounds{Size: core.Size{Width: tc.w, Height: tc.h}}
			controls := state.touch.Controls()
			for i, c := range controls {
				f := c.Frame
				if f.Size.Width < input.MinTouchTarget || f.Size.Height < input.MinTouchTarget {
					t.Errorf("%s is %vx%v pt, below the %v pt touch target", c.ID, f.Size.Width, f.Size.Height, input.MinTouchTarget)
				}
				if f.Origin.X < screen.Origin.X || f.Origin.Y < screen.Origin.Y || f.Origin.X+f.Size.Width > screen.Size.Width || f.Origin.Y+f.Size.Height > screen.Size.Height {
					t.Errorf("%s frame %+v leaves the %vx%v screen", c.ID, f, tc.w, tc.h)
				}
				for _, o := range controls[i+1:] {
					g := o.Frame
					if f.Origin.X < g.Origin.X+g.Size.Width && g.Origin.X < f.Origin.X+f.Size.Width && f.Origin.Y < g.Origin.Y+g.Size.Height && g.Origin.Y < f.Origin.Y+f.Size.Height {
						t.Errorf("%s %+v overlaps %s %+v", c.ID, f, o.ID, g)
					}
				}
			}
		})
	}
}

func TestTouchBagPreviewOnlyWhileHeld(t *testing.T) {
	app, state := startTouchApp(t, 390, 844, "touch-bag-preview")
	state.bagOpen.Set(true)
	waitApp(t, app, "bag contents", func() bool {
		profile := state.profileSig.Get()
		return profile != nil && len(profile.Bag) > 0 && app.Exists("id:bag-slot-0")
	})
	app.Hover("id:bag-slot-0")
	if app.Exists("id:item-tooltip") {
		t.Fatal("synthetic mouse enter covered the bag")
	}
	finger := app.Touch("id:bag-slot-0", core.Point{X: 20, Y: 20})
	finger.Hold(600 * time.Millisecond)
	if !app.Exists("id:item-tooltip") {
		t.Fatal("long press must show item details")
	}
	finger.Lift()
	if app.Exists("id:item-tooltip") {
		t.Fatal("item details must close on release")
	}
}

func TestTouchMenuAndChatButtonsOpenThem(t *testing.T) {
	app, state := startTouchApp(t, 844, 390, "touch-menu-room")
	if state.pressPrompt("interact", "交谈") != "交谈" || state.controlLabel("飞行", "toggle_fly") != "飞行" || app.Exists("id:compact-chat") {
		t.Fatal("touch HUD must not show keyboard instructions or duplicate chat")
	}
	frames := map[string]core.Bounds{}
	for _, c := range state.touch.Controls() {
		frames[c.ID] = c.Frame
	}
	tap := func(id string) {
		t.Helper()
		b, ok := frames[id]
		if !ok {
			t.Fatalf("no %s control", id)
		}
		f := app.Touch("id:aether-root", core.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2})
		app.Advance(time.Second / 30)
		f.Lift()
		app.Advance(time.Second / 30)
	}
	tap("menu")
	if !state.settingsOpen.Get() {
		t.Fatal("the menu button should open the game menu")
	}
	state.settingsOpen.Set(false)
	app.Advance(time.Second / 30)
	tap("chat")
	if !state.chatOpen.Get() {
		t.Fatal("the chat button should open chat")
	}
}

func TestTouchLayoutFollowsOrientation(t *testing.T) {
	app, state := startTouchApp(t, 844, 390, "touch-rotate-room")
	checkIcons := func() {
		t.Helper()
		for _, id := range []string{"jump", "dash", "attack", "skill2", "skill3", "skill4", "skill5", "skill6", "mana", "potion", "menu", "chat", "interact", "target"} {
			if b := state.touch.Button(id); b == nil || b.Icon == nil {
				t.Errorf("missing touch art on %s", id)
			}
		}
	}
	checkIcons()
	if got := state.touch.Layout().Reference.Width; got != 844 {
		t.Fatalf("landscape screen uses reference width %v", got)
	}
	app.Resize(360, 640)
	app.Advance(time.Second / 30)
	app.Advance(time.Second / 30)
	if got := state.touch.Layout().Reference.Width; got != 360 {
		t.Fatalf("after turning to portrait the layout reference width is %v, want 360", got)
	}
	checkIcons()
	for _, c := range state.touch.Controls() {
		if c.Frame.Origin.X+c.Frame.Size.Width > 360 || c.Frame.Origin.Y+c.Frame.Size.Height > 640 {
			t.Fatalf("%s frame %+v is off the rotated 360x640 screen", c.ID, c.Frame)
		}
	}
}

func TestPlatformTouchControls(t *testing.T) {
	for _, tc := range []struct {
		os      string
		pointer core.Pointer
		want    bool
	}{
		{"darwin", core.PointerFine, false},
		{"darwin", core.PointerCoarse, false},
		{"windows", core.PointerCoarse, false},
		{"linux", core.PointerFine, false},
		{"ios", core.PointerCoarse, true},
		{"android", core.PointerCoarse, true},
		{"js", core.PointerCoarse, true},
		{"js", core.PointerFine, false},
		{"js", core.PointerNone, false},
	} {
		if got := platformTouchControls(tc.os, tc.pointer); got != tc.want {
			t.Errorf("%s pointer %v got %t want %t", tc.os, tc.pointer, got, tc.want)
		}
	}
}

func TestAFingerTapsAHUDButtonWhileAnotherHoldsTheStick(t *testing.T) {
	app, state := startTouchApp(t, 844, 390, "stick-and-tap-room")
	var stick core.Bounds
	for _, c := range state.touch.Controls() {
		if c.ID == "move" {
			stick = c.Frame
		}
	}
	at := core.Point{X: stick.Origin.X + stick.Size.Width/2, Y: stick.Origin.Y + stick.Size.Height/2}
	thumb := app.Touch("id:aether-root", at)
	thumb.Move(core.Point{X: at.X, Y: at.Y - 40})
	app.Advance(time.Second / 30)
	if !state.touch.Stick("move").Active() {
		t.Fatal("the finger does not hold the stick")
	}
	b := app.Find("id:compact-map").Bounds()
	app.Touch("id:compact-map", core.Point{X: b.Size.Width / 2, Y: b.Size.Height / 2}).Lift()
	app.Advance(time.Second / 30)
	if !state.worldMapOpen.Get() {
		t.Fatal("a tap on the map button did nothing while the stick was held")
	}
	thumb.Lift()
}
