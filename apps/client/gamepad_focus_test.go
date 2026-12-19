package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startPadTestApp is startOpenWorldTestApp on a desktop with controllers, where buttons take the keyboard focus the d-pad moves (headless tests default to a phone, whose views other than text fields never take it).
func startPadTestApp(t *testing.T, room string) (*clientApp, *nsgotest.App) {
	t.Helper()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: room, name: "星澜", classIdx: 0, startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU(), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Gamepads: true}))
	deadline := time.Now().Add(6 * time.Second)
	for !state.hasSnap {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the first snapshot")
		}
		app.Advance(time.Second / 30)
		time.Sleep(12 * time.Millisecond)
	}
	return state, app
}

// Every action is reachable from a controller: by its own button, by a left-stick direction, or through the command menu, and no two actions share a button.
func TestGamepadReachesEveryAction(t *testing.T) {
	menu := map[string]bool{}
	for _, a := range padMenuActions() {
		menu[a] = true
	}
	check := func(action string) {
		_, stick := padStickHints[action]
		ways := 0
		if len(gamepadButtonBindings[action]) > 0 {
			ways++
		}
		if stick {
			ways++
		}
		if menu[action] {
			ways++
		}
		if ways != 1 {
			t.Errorf("%s is reachable %d ways from a controller, want exactly 1", action, ways)
		}
	}
	for _, fk := range fixedKeybinds {
		check(fk.action)
	}
	for _, kb := range rebindableKeybinds {
		check(kb.action)
	}
	for _, want := range []string{"cancel", "help", "bag", "chat", "skills"} {
		if !menu[want] {
			t.Errorf("%s must be in the controller command menu", want)
		}
	}
	if bs := gamepadButtonBindings["minimap"]; len(bs) != 1 || bs[0] != gamepad.ButtonBack {
		t.Errorf("the world map must be on View/Back, got %v", bs)
	}

	owner := map[gamepad.Button]string{}
	for action, bs := range gamepadButtonBindings {
		for _, b := range bs {
			if b == gamepad.ButtonStart {
				t.Errorf("%s takes Start, which opens the command menu", action)
			}
			if prev, dup := owner[b]; dup {
				t.Errorf("button %v drives both %s and %s", b, prev, action)
			}
			owner[b] = action
		}
	}

	nav := padNavBindings()
	for action, b := range map[string]gamepad.Button{"ui_up": gamepad.ButtonDPadUp, "ui_down": gamepad.ButtonDPadDown, "ui_left": gamepad.ButtonDPadLeft, "ui_right": gamepad.ButtonDPadRight, "ui_accept": gamepad.ButtonSouth, "ui_back": gamepad.ButtonEast, "ui_prev_tab": gamepad.ButtonLB, "ui_next_tab": gamepad.ButtonRB} {
		if got := nav[action]; len(got) != 1 || got[0] != input.GamepadButton(b) {
			t.Errorf("panel navigation %s = %v, want %v", action, got, b)
		}
	}
}

// Glyphs follow the brand of the active pad, and the keyboard takes the hints back on its next key.
func TestControllerGlyphsReplaceKeyboardHints(t *testing.T) {
	for kind, want := range map[input.DeviceKind]string{input.DeviceGamepadXbox: "X", input.DeviceGamepadPlayStation: "□", input.DeviceGamepadNintendo: "Y"} {
		if got := padActionHint(kind, "skill1"); got != want {
			t.Errorf("%v skill1 glyph = %q, want %q", kind, got, want)
		}
	}
	if got := padActionHint(input.DeviceGamepadXbox, "forward"); got != "LS↑" {
		t.Errorf("forward glyph = %q", got)
	}

	state, app := startPadTestApp(t, "pad-glyph-room")
	step := func() { app.Advance(time.Second / 30) }
	if got := state.inputHint("skill1"); got != state.keybindDisplay("skill1") {
		t.Fatalf("before any pad input the hint is the key, got %q", got)
	}
	if got := state.pressPrompt("interact", "交谈"); got != "按 "+state.keybindDisplay("interact")+" 交谈" {
		t.Fatalf("keyboard prompt = %q", got)
	}

	app.ConnectGamepad(0, "DualSense Wireless Controller")
	app.SetGamepadButton(0, gamepad.ButtonDPadLeft, 1)
	step()
	app.SetGamepadButton(0, gamepad.ButtonDPadLeft, 0)
	step()
	if !state.gamepadActive() {
		t.Fatal("a pad button must make the controller the active device")
	}
	if got := state.inputHint("skill1"); got != "□" {
		t.Fatalf("PlayStation skill1 hint = %q, want □", got)
	}
	if got := state.pressPrompt("interact", "交谈"); got != "按 △ 交谈" {
		t.Fatalf("PlayStation prompt = %q", got)
	}
	if got := state.inputHint("bag"); got != "Options ▸" {
		t.Fatalf("bag hint on a pad = %q, want the command menu", got)
	}

	app.KeyDown("f12")
	step()
	app.KeyUp("f12")
	step()
	if state.gamepadActive() {
		t.Fatal("a key press must give the hints back to the keyboard")
	}
	if got := state.inputHint("skill1"); got != state.keybindDisplay("skill1") {
		t.Fatalf("after a key press the hint = %q, want the key", got)
	}
}

// focusedView is the view holding the keyboard focus, or nil.
func focusedView(app *nsgotest.App) *nsgotest.View {
	var find func(v *nsgotest.View) *nsgotest.View
	find = func(v *nsgotest.View) *nsgotest.View {
		if v.Focused {
			return v
		}
		for _, c := range v.Children {
			if f := find(c); f != nil {
				return f
			}
		}
		return nil
	}
	for _, root := range app.Query("id:aether-root") {
		if f := find(root); f != nil {
			return f
		}
	}
	return nil
}

// focusedTestID is the test ID of the focused view, or "" when nothing is focused.
func focusedTestID(app *nsgotest.App) string {
	if v := focusedView(app); v != nil {
		return v.Props.TestID
	}
	return ""
}

// The command menu and a panel are driven with the d-pad: focus enters the panel, stays inside it at its edges, the ring follows it, A presses, LB / RB switch tabs and B closes.
func TestGamepadNavigatesPanelsWithAFocusRing(t *testing.T) {
	state, app := startPadTestApp(t, "pad-nav-room")
	step := func() { app.Advance(time.Second / 30) }
	tap := func(b gamepad.Button) {
		app.SetGamepadButton(0, b, 1)
		step()
		app.SetGamepadButton(0, b, 0)
		step()
	}
	settle := func() {
		for range 6 {
			step()
		}
	}
	app.ConnectGamepad(0, "Xbox Wireless Controller")

	tap(gamepad.ButtonStart)
	settle()
	if !state.pad.menuOpen.Get() {
		t.Fatal("Start must open the command menu")
	}
	if id := focusedTestID(app); !strings.HasPrefix(id, "pad-menu-") {
		t.Fatalf("the focus must enter the command menu, it is on %q", id)
	}
	if !app.Exists("id:pad-focus-ring") {
		t.Fatal("a focus ring must mark the focused control while the pad drives the menu")
	}
	ring := app.Find("id:pad-focus-ring").WindowFrame()
	if focused := focusedView(app); focused != nil {
		f := focused.WindowFrame()
		if ring.Origin.X > f.Origin.X || ring.Origin.Y > f.Origin.Y || ring.Origin.X+ring.Size.Width < f.Origin.X+f.Size.Width || ring.Origin.Y+ring.Size.Height < f.Origin.Y+f.Size.Height {
			t.Fatalf("the ring %+v must surround the focused control %+v", ring, f)
		}
	}

	seen := map[string]bool{}
	for _, b := range []gamepad.Button{gamepad.ButtonDPadDown, gamepad.ButtonDPadDown, gamepad.ButtonDPadRight, gamepad.ButtonDPadDown, gamepad.ButtonDPadRight} {
		tap(b)
		step()
		id := focusedTestID(app)
		if !strings.HasPrefix(id, "pad-menu-") {
			t.Fatalf("d-pad %v moved the focus out of the menu to %q", b, id)
		}
		seen[id] = true
	}
	if len(seen) < 3 {
		t.Fatalf("the d-pad must walk the menu's entries, visited %v", seen)
	}
	// Pushing past the top edge keeps the focus inside the menu.
	for range 12 {
		tap(gamepad.ButtonDPadUp)
	}
	step()
	if id := focusedTestID(app); !strings.HasPrefix(id, "pad-menu-") {
		t.Fatalf("the menu's top edge let the focus out to %q", id)
	}
	if !state.pad.menuOpen.Get() || state.actions.Pressed("use_hp") {
		t.Fatal("d-pad up in a panel must navigate, not drink a potion or close the menu")
	}

	app.Focus("id:pad-menu-help")
	step()
	tap(gamepad.ButtonSouth)
	settle()
	if state.pad.menuOpen.Get() || !state.help.open.Get() {
		t.Fatalf("A on the help entry must open help (menu %v, help %v)", state.pad.menuOpen.Get(), state.help.open.Get())
	}
	if state.actions.Pressed("jump") {
		t.Fatal("A in a panel must not jump")
	}
	if id := focusedTestID(app); !strings.HasPrefix(id, "help-") {
		t.Fatalf("the focus must move into the help panel, it is on %q", id)
	}

	tap(gamepad.ButtonRB)
	if got := state.help.tab.Get(); got != 1 {
		t.Fatalf("RB must switch to the next tab, tab = %d", got)
	}
	tap(gamepad.ButtonLB)
	tap(gamepad.ButtonLB)
	if got := state.help.tab.Get(); got != len(helpGuides) {
		t.Fatalf("LB must wrap to the last tab, tab = %d", got)
	}

	tap(gamepad.ButtonEast)
	settle()
	if state.help.open.Get() || state.settingsOpen.Get() {
		t.Fatalf("B must close the panel (help %v, settings %v)", state.help.open.Get(), state.settingsOpen.Get())
	}
	if app.Exists("id:pad-focus-ring") {
		t.Fatal("the focus ring must go with the panel")
	}

	state.toggleTravel()
	settle()
	tap(gamepad.ButtonDPadRight)
	settle()
	if id := focusedTestID(app); !strings.HasPrefix(id, "teleport-ft-") {
		t.Fatalf("expected a focused travel destination, got %q", id)
	}
	tap(gamepad.ButtonEast)
	settle()
	if state.anyModalOpen() {
		t.Fatal("B should return from travel to the world")
	}

	// Back in the world the pad plays again.
	app.SetGamepadButton(0, gamepad.ButtonSouth, 1)
	step()
	if !state.actions.Pressed("jump") {
		t.Fatal("with no panel open A must jump again")
	}
	app.SetGamepadButton(0, gamepad.ButtonSouth, 0)
	step()
}

// Panels opened with the keyboard are navigable with the pad too: the bag's focus is caught inside it, and the left stick navigates rather than walks.
func TestGamepadFocusEntersFloatingPanels(t *testing.T) {
	state, app := startPadTestApp(t, "pad-panel-room")
	step := func() { app.Advance(time.Second / 30) }
	app.ConnectGamepad(0, "Xbox Wireless Controller")
	for _, p := range []struct {
		name   string
		open   func()
		prefix []string
	}{
		{"bag", func() { state.bagOpen.Set(true) }, []string{"bag-"}},
		{"quest", func() { state.questOpen.Set(true) }, []string{"quest-"}},
		{"settings", func() { state.settingsOpen.Set(true) }, []string{"settings-"}},
	} {
		state.closeAllModals()
		step()
		p.open()
		app.SetGamepadButton(0, gamepad.ButtonDPadDown, 1)
		step()
		app.SetGamepadButton(0, gamepad.ButtonDPadDown, 0)
		for range 8 {
			step()
		}
		id := focusedTestID(app)
		ok := false
		for _, pre := range p.prefix {
			ok = ok || strings.HasPrefix(id, pre)
		}
		if !ok {
			t.Errorf("%s: the controller focus is on %q, outside the panel", p.name, id)
		}
		app.SetGamepadAxis(0, gamepad.AxisLeftY, -1)
		step()
		if z := state.actions.Axis("move_z"); z != 0 {
			t.Errorf("%s: the left stick must navigate the panel, not walk (move_z %v)", p.name, z)
		}
		app.SetGamepadAxis(0, gamepad.AxisLeftY, 0)
		step()
	}
}
