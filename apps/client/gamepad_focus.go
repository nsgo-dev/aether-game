package main

import (
	"slices"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
)

// Controller panel navigation. While a panel, prompt or the lobby has the screen, the padNavContext input context takes the d-pad, the face buttons and the bumpers from the world bindings: the d-pad and left stick move the keyboard focus spatially inside the topmost panel (clamped at its edges), A activates the focused control, B closes the panel (or backs out of the lobby screen), LB / RB switch the panel's tabs, Start opens the command menu from anywhere and View the world map. A themed ring follows the focused control while a controller is the active device.

const (
	// padNavContext is the input context pushed while a panel has the controller.
	padNavContext = "pad-nav"
	// padStickThreshold is the left-stick deflection that counts as a d-pad direction in panels.
	padStickThreshold = 0.6
	// padRepeatDelay and padRepeatEvery are, in steps, how long a held direction waits before repeating and how often it repeats after that.
	padRepeatDelay = 12
	padRepeatEvery = 4
	// padFocusHops bounds the Tab-order walk that brings the focus into a newly opened panel.
	padFocusHops = 600
	// padFallbackEntry suffixes a scope key to name the control the focus starts on when the scope's entry is not shown.
	padFallbackEntry = "#fallback"
	// Axis names the left stick drives while a panel has the controller.
	axisNavX = "ui_nav_x"
	axisNavY = "ui_nav_y"
)

// padRing is the focus highlight frame, in root coordinates, and whether it shows.
type padRing struct {
	at core.Bounds
	on bool
}

// padUI is the controller state of the client: the last-used device (for glyphs), the command menu, the focus scopes panels register and the d-pad repeat state.
type padUI struct {
	cx *core.Scope
	// devices misses keyboard use while no view holds focus (normal world play): https://github.com/nsgo-dev/nsgo-game/issues/3934
	devices     *input.DeviceTracker
	lastPadKind *core.Signal[input.DeviceKind]
	menuOpen    *core.Signal[bool]
	ring        *core.Signal[padRing]
	// refs are the focus scopes by panel ID (a window's base.FloatingWindow ID or an overlay name), entries the control each one's focus starts on, and tabs the cream panels' tab strips by window ID.
	refs    map[string]*core.Ref
	entries map[string]*core.Ref
	tabs    map[string][]creamTabSpec

	ctxOn      bool
	scopeKey   string
	lastInside *core.Ref
	focusTries int
	heldDir    core.FocusDirection
	holdSteps  int
	heldMenu   map[string]bool
}

func newPadUI(cx *core.Scope) *padUI {
	p := &padUI{
		cx:          cx,
		devices:     input.NewDeviceTracker(cx, input.DeviceKeyboard),
		lastPadKind: core.NewSignal(cx, input.DeviceUnknown),
		menuOpen:    core.NewSignal(cx, false),
		ring:        core.NewSignalFunc(cx, padRing{}, func(x, y padRing) bool { return x == y }),
		refs:        map[string]*core.Ref{},
		entries:     map[string]*core.Ref{},
		tabs:        map[string][]creamTabSpec{},
		heldMenu:    map[string]bool{},
	}
	// The tracker only hears keys that reach the root view; a key pressed while no view holds the focus (the usual case in world play) still hands the hints back to the keyboard through the window's held keys.
	cx.Effect(func() {
		if len(core.KeysDown(cx)) > 0 {
			cx.Untrack(func() { p.devices.SetDevice(input.DeviceKeyboard) })
		}
	})
	return p
}

// scope returns the focus scope Ref registered under key, creating it on first use.
func (p *padUI) scope(key string) *core.Ref {
	if r, ok := p.refs[key]; ok {
		return r
	}
	r := new(core.Ref)
	p.refs[key] = r
	return r
}

// entry returns the Ref of the control the focus of scope key starts on, creating it on first use; the panel puts it on that control.
func (p *padUI) entry(key string) *core.Ref {
	if r, ok := p.entries[key]; ok {
		return r
	}
	r := new(core.Ref)
	p.entries[key] = r
	return r
}

// scopeView wraps node, an absolutely positioned full-screen overlay, in a pass-through view carrying focus scope key, for overlays whose source cannot carry the Refs itself. Its entry is an empty focus anchor at the centre, from which the d-pad reaches the overlay's nearest control in each direction.
func (p *padUI) scopeView(key string, node core.Node) core.Node {
	return core.View{
		Ref:           p.scope(key),
		PointerEvents: core.PointerEventsBoxNone,
		Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0)},
		Children: []core.Node{
			node,
			core.View{
				Ref:           p.entry(key),
				Focusable:     func() bool { return true },
				PointerEvents: core.PointerEventsNone,
				Style:         core.Style{Position: core.Absolute, Left: core.Pct(50), Top: core.Pct(50), Width: core.Pt(1), Height: core.Pt(1)},
			},
		},
	}
}

func padButtons(bs ...gamepad.Button) []input.Input {
	out := make([]input.Input, len(bs))
	for i, b := range bs {
		out[i] = input.GamepadButton(b)
	}
	return out
}

// padNavBindings are the controller bindings of padNavContext. The face buttons, triggers and stick clicks the world uses for skills are swallowed so browsing a window never casts.
func padNavBindings() map[string][]input.Input {
	return map[string][]input.Input{
		"ui_up":       padButtons(gamepad.ButtonDPadUp),
		"ui_down":     padButtons(gamepad.ButtonDPadDown),
		"ui_left":     padButtons(gamepad.ButtonDPadLeft),
		"ui_right":    padButtons(gamepad.ButtonDPadRight),
		"ui_accept":   padButtons(gamepad.ButtonSouth),
		"ui_back":     padButtons(gamepad.ButtonEast),
		"ui_prev_tab": padButtons(gamepad.ButtonLB),
		"ui_next_tab": padButtons(gamepad.ButtonRB),
		"ui_swallow":  padButtons(gamepad.ButtonWest, gamepad.ButtonNorth, gamepad.ButtonLT, gamepad.ButtonRT, gamepad.ButtonLeftStick, gamepad.ButtonRightStick),
	}
}

// padMenuActions are the actions a controller reaches through the command menu (Start): every fixed or rebindable action without its own button or stick direction.
func padMenuActions() []string {
	var out []string
	add := func(action string) {
		if len(gamepadButtonBindings[action]) > 0 {
			return
		}
		if _, ok := padStickHints[action]; ok {
			return
		}
		out = append(out, action)
	}
	for _, fk := range fixedKeybinds {
		add(fk.action)
	}
	for _, kb := range rebindableKeybinds {
		add(kb.action)
	}
	return out
}

// padHoldActions are held actions; the command menu toggles them on and off instead of tapping them.
var padHoldActions = map[string]bool{"descend": true}

// notePadActivity switches the active device to the controller when any button is down or a stick is pushed.
func (a *clientApp) notePadActivity() {
	for _, pad := range a.actions.Gamepads() {
		active := false
		for _, v := range pad.Buttons {
			if v >= 0.5 {
				active = true
				break
			}
		}
		for _, v := range pad.Axes {
			if v >= 0.5 || v <= -0.5 {
				active = true
				break
			}
		}
		if active {
			a.pad.devices.OnGamepadActivity(pad.Name)
			a.pad.lastPadKind.Set(a.pad.devices.LastDeviceUntracked())
			return
		}
	}
}

// padNavScope is the surface that has the controller: the lobby (the whole screen), else the topmost open panel or prompt with its focus scope; ok is false in plain world play.
func (a *clientApp) padNavScope() (scope *core.Ref, key string, ok bool) {
	p := a.pad
	if a.inLobby.Get() {
		return nil, "lobby", true
	}
	if a.inspectSig.Get() != nil {
		return p.scope("inspect"), "inspect", true
	}
	if st := a.dlgState.Get(); st != nil && st.open {
		return p.scope("dialogue"), "dialogue", true
	}
	if q := a.activeQueue(); q != nil && q.State == protocol.QueueStateReady {
		return p.scope("ready-check"), "ready-check", true
	}
	if id := a.winStack.TopID(); id != "" {
		if r, found := p.refs[id]; found {
			return r, id, true
		}
	}
	if a.teleportOpen.Get() {
		return p.scope("teleport"), "teleport", true
	}
	if a.worldMapOpen.Get() {
		return p.scope("worldmap"), "worldmap", true
	}
	if a.localDead() {
		return p.scope("death"), "death", true
	}
	if a.lootRollPanelVisible() {
		return p.scope("loot-roll"), "loot-roll", true
	}
	return nil, "", false
}

// setPadNavContext pushes or pops padNavContext, moving the left stick between walking and panel navigation.
func (a *clientApp) setPadNavContext(on bool) {
	p := a.pad
	if on == p.ctxOn {
		return
	}
	p.ctxOn = on
	if on {
		a.actions.PushContext(input.InputContext{Name: padNavContext, Priority: 100, Bindings: padNavBindings()})
		for _, ax := range []string{"move_x", "move_z", axisLookX, axisLookY} {
			a.actions.UnbindGamepadAxis(ax)
		}
		a.actions.BindGamepadAxis(axisNavX, gamepad.AxisLeftX, input.GamepadAxisOptions{})
		a.actions.BindGamepadAxis(axisNavY, gamepad.AxisLeftY, input.GamepadAxisOptions{})
		return
	}
	a.actions.PopContext(padNavContext)
	a.actions.UnbindGamepadAxis(axisNavX)
	a.actions.UnbindGamepadAxis(axisNavY)
	bindGamepadSticks(a.actions)
	p.heldDir, p.holdSteps = core.FocusDirNone, 0
}

// padHeldDirection is the direction the d-pad or left stick holds in panel navigation.
func (a *clientApp) padHeldDirection() core.FocusDirection {
	switch {
	case a.actions.Pressed("ui_up"):
		return core.FocusDirUp
	case a.actions.Pressed("ui_down"):
		return core.FocusDirDown
	case a.actions.Pressed("ui_left"):
		return core.FocusDirLeft
	case a.actions.Pressed("ui_right"):
		return core.FocusDirRight
	}
	x, y := a.actions.Axis(axisNavX), a.actions.Axis(axisNavY)
	ax, ay := x, y
	if ax < 0 {
		ax = -ax
	}
	if ay < 0 {
		ay = -ay
	}
	switch {
	case ax < padStickThreshold && ay < padStickThreshold:
		return core.FocusDirNone
	case ay >= ax && y < 0:
		return core.FocusDirUp
	case ay >= ax:
		return core.FocusDirDown
	case x < 0:
		return core.FocusDirLeft
	default:
		return core.FocusDirRight
	}
}

// stepGamepadNav runs the controller's menu and panel navigation for one step, after actions.Step.
func (a *clientApp) stepGamepadNav() {
	p := a.pad
	a.notePadActivity()
	if !a.inLobby.Get() && a.actions.JustPressed(padMenuAction) && !a.chatOpen.Get() {
		a.togglePadMenu()
	}
	scope, key, ok := a.padNavScope()
	on := ok && !a.chatOpen.Get()
	a.setPadNavContext(on)
	if !on {
		p.scopeKey, p.lastInside = "", nil
		p.ring.Set(padRing{})
		return
	}
	if key != p.scopeKey {
		p.scopeKey, p.lastInside, p.focusTries = key, nil, 0
	}
	padDriven := a.pad.devices.LastDeviceUntracked().IsGamepad()
	if padDriven {
		a.keepPadFocusIn(scope)
	}

	dir := a.padHeldDirection()
	move := false
	if dir != p.heldDir {
		p.heldDir, p.holdSteps = dir, 0
		move = dir != core.FocusDirNone
	} else if dir != core.FocusDirNone {
		p.holdSteps++
		move = p.holdSteps >= padRepeatDelay && (p.holdSteps-padRepeatDelay)%padRepeatEvery == 0
	}
	if move {
		a.padMoveFocus(scope, dir)
	}
	if a.actions.JustPressed("ui_accept") && (scope == nil || scope.HoldsFocus()) {
		// ActivateFocused presses the control the way the keyboard does, which the device tracker would take for a key press: keep the controller as the active device.
		kind := p.devices.LastDeviceUntracked()
		core.ActivateFocused(p.cx)
		p.devices.SetDevice(kind)
	}
	if a.actions.JustPressed("ui_back") {
		if a.inLobby.Get() {
			core.TriggerBack(p.cx)
		} else {
			a.handleCancel(false)
		}
	}
	if a.actions.JustPressed("ui_prev_tab") {
		a.cyclePanelTab(key, -1)
	}
	if a.actions.JustPressed("ui_next_tab") {
		a.cyclePanelTab(key, 1)
	}
	a.updatePadRing(scope, padDriven)
}

// keepPadFocusIn keeps the keyboard focus inside scope while the controller drives the panel. Focus moves land on the next commit, so this runs once a step: a focus that left the panel (a move past its edge, a closed sub-view) goes back to the last control it held there, a fresh panel's focus goes to its entry control, and a panel without a usable entry is reached by walking the Tab order one stop a step.
func (a *clientApp) keepPadFocusIn(scope *core.Ref) {
	p := a.pad
	if scope == nil {
		return
	}
	if scope.HoldsFocus() {
		p.lastInside, p.focusTries = core.FocusedRef(p.cx), 0
		return
	}
	if _, mounted := scope.Bounds(); !mounted {
		return
	}
	p.focusTries++
	if p.lastInside != nil {
		if _, mounted := p.lastInside.Bounds(); mounted && p.focusTries <= 2 {
			p.lastInside.Focus()
			return
		}
		p.lastInside = nil
		p.focusTries = 1
	}
	if p.focusTries <= 2 {
		// The entry, else the fallback entry (padFallbackEntry) for a panel whose entry control can be absent.
		for _, k := range []string{p.scopeKey, p.scopeKey + padFallbackEntry} {
			if e := p.entries[k]; e != nil {
				if _, mounted := e.Bounds(); mounted {
					e.Focus()
					return
				}
			}
		}
	}
	// NSGo's core.MoveFocus only confines the walk to a KindModal, and the game's floating panels are not modal (the world stays live under them), so without an entry the walk goes through the HUD's stops until it lands in the panel. Upstream gap: core/focus.go MoveFocus / focusStops cannot scope focus navigation to a non-modal subtree (https://github.com/nsgo-dev/nsgo/issues/4240).
	if p.focusTries <= padFocusHops {
		core.MoveFocus(p.cx, core.FocusDirNext, true)
	}
}

// padMoveFocus moves the focus one stop in dir inside scope (the whole screen when nil). At the panel's edge it stays put: a move that would leave the panel is undone.
func (a *clientApp) padMoveFocus(scope *core.Ref, dir core.FocusDirection) {
	p := a.pad
	if scope != nil && !scope.HoldsFocus() {
		a.keepPadFocusIn(scope)
		return
	}
	prev := core.FocusedRef(p.cx)
	if !core.MoveFocus(p.cx, dir, scope == nil) {
		return
	}
	if scope != nil && !scope.HoldsFocus() && prev != nil {
		prev.Focus()
		return
	}
	if r := core.FocusedRef(p.cx); r != nil {
		r.Reveal(core.RevealOptions{})
	}
}

// cyclePanelTab switches window key's tab strip by step (wrapping), as LB / RB do.
func (a *clientApp) cyclePanelTab(key string, step int) {
	tabs := a.pad.tabs[key]
	if len(tabs) < 2 {
		return
	}
	cur := slices.IndexFunc(tabs, func(t creamTabSpec) bool { return t.active() })
	if cur < 0 {
		cur = 0
	}
	next := ((cur+step)%len(tabs) + len(tabs)) % len(tabs)
	tabs[next].onTap()
	a.pad.lastInside = nil
}

// updatePadRing places the focus highlight on the focused control while a controller drives a panel.
func (a *clientApp) updatePadRing(scope *core.Ref, padDriven bool) {
	p := a.pad
	if !padDriven || (scope != nil && !scope.HoldsFocus()) {
		p.ring.Set(padRing{})
		return
	}
	r := core.FocusedRef(p.cx)
	if r == nil {
		p.ring.Set(padRing{})
		return
	}
	b, ok := r.Bounds()
	if !ok || b.Size.Width <= 0 || b.Size.Height <= 0 {
		p.ring.Set(padRing{})
		return
	}
	p.ring.Set(padRing{at: b, on: true})
}

// togglePadMenu opens the command menu over a clean screen, or closes it.
func (a *clientApp) togglePadMenu() {
	if a.pad.menuOpen.Get() {
		a.pad.menuOpen.Set(false)
		return
	}
	a.closeAllModals()
	a.pad.menuOpen.Set(true)
}

// runPadMenuAction closes the command menu and fires action as its key would on the next step; a held action (padHoldActions) toggles between held and released.
func (a *clientApp) runPadMenuAction(action string) {
	a.pad.menuOpen.Set(false)
	if padHoldActions[action] {
		if a.pad.heldMenu[action] {
			delete(a.pad.heldMenu, action)
			a.actions.Release(action)
		} else {
			a.pad.heldMenu[action] = true
			a.actions.Press(action)
		}
		return
	}
	a.actions.Trigger(action)
}

// padFocusRingOverlay draws the focus highlight: a gold frame with a soft glow around the focused control, ignored by the pointer.
func (a *clientApp) padFocusRingOverlay() core.Node {
	return core.Show{
		When: func() bool { return a.pad.ring.Get().on },
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID:        "pad-focus-ring",
				PointerEvents: core.PointerEventsNone,
				StyleFunc: func() core.Style {
					b := a.pad.ring.Get().at
					const out = 3
					return core.Style{
						Position:     core.Absolute,
						ZIndex:       90000,
						Left:         core.Pt(b.Origin.X - out),
						Top:          core.Pt(b.Origin.Y - out),
						Width:        core.Pt(b.Size.Width + 2*out),
						Height:       core.Pt(b.Size.Height + 2*out),
						BorderWidth:  2.5,
						BorderColor:  aeFocusRing,
						Background:   aeFocusGlow,
						CornerRadius: 9,
					}
				},
			}
		},
	}
}

// padMenuModal is the controller command menu (Start): every action without its own button, grouped like the key bindings, one press each.
func (a *clientApp) padMenuModal() core.Node {
	entry := func(action string) core.Node {
		return base.Button{
			TestID:  "pad-menu-" + action,
			OnPress: func(core.PressEvent) { a.runPadMenuAction(action) },
			StyleFunc: func() core.Style {
				bg := aeCreamCard
				if a.pad.heldMenu[action] {
					bg = aeCreamSelBg
				}
				return core.Style{FlexGrow: 1, FlexBasis: core.Pct(30), Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Background: bg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 10, Padding: core.Symmetric(7, 12), Gap: 8}
			},
			Children: []core.Node{
				core.Text{ContentFunc: func() string { return a.tr("keybind." + action) }, Style: core.Style{FlexShrink: core.Shrink(1), Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightSemibold}},
				core.Text{
					ContentFunc: func() string {
						if padHoldActions[action] && a.pad.heldMenu[action] {
							return a.tr("padmenu.held")
						}
						return a.keybindDisplay(action)
					},
					Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5},
				},
			},
		}
	}
	nodes := make([]core.Node, 0, 24)
	for _, action := range padMenuActions() {
		nodes = append(nodes, entry(action))
	}
	return a.creamPanelWindowFunc(
		"pad-menu", "pad-menu-modal", "pad-menu-titlebar", "pad-menu-close",
		func() string { return a.tr("padmenu.title") },
		func() string {
			kind := a.padKindForDisplay()
			return a.tr("padmenu.subtitle", padGlyph(kind, gamepad.ButtonSouth), padGlyph(kind, gamepad.ButtonEast), padGlyph(kind, gamepad.ButtonLB), padGlyph(kind, gamepad.ButtonRB))
		},
		nil,
		720, 520, core.Point{},
		func() { a.pad.menuOpen.Set(false) },
		core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: nodes},
	)
}
