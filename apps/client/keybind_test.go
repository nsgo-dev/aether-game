package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestDefaultKeybindsHaveNoConflicts(t *testing.T) {
	for _, preset := range []struct {
		name string
		key  func(keybindSlotDef) string
	}{
		{"default", func(kb keybindSlotDef) string { return kb.defaultKey }},
		{"compact", func(kb keybindSlotDef) string { return kb.compactKey }},
	} {
		owner := map[string]string{}
		for _, fk := range fixedKeybinds {
			for _, k := range fk.keys {
				if prev, dup := owner[k]; dup {
					t.Errorf("%s: key %q bound to both %s and %s", preset.name, k, prev, fk.action)
				}
				owner[k] = fk.action
			}
		}
		seenAction := map[string]bool{}
		for _, kb := range rebindableKeybinds {
			if seenAction[kb.action] {
				t.Errorf("action %s listed twice in rebindableKeybinds", kb.action)
			}
			seenAction[kb.action] = true
			k := preset.key(kb)
			if k == "" {
				t.Errorf("%s: action %s has no key", preset.name, kb.action)
				continue
			}
			if prev, dup := owner[k]; dup {
				t.Errorf("%s: key %q bound to both %s and %s", preset.name, k, prev, kb.action)
			}
			owner[k] = kb.action
		}
	}
}

func TestBoundDefaultActionsShareNoInput(t *testing.T) {
	actions := input.NewActions()
	bindDefaultKeys(actions)
	owner := map[input.Input]string{}
	for _, name := range actions.ActionNames() {
		for _, in := range actions.Bindings(name) {
			if prev, dup := owner[in]; dup {
				t.Errorf("input %+v bound to both %s and %s", in, prev, name)
			}
			owner[in] = name
		}
	}
	// Every action the step loop polls must have a default binding.
	for _, kb := range rebindableKeybinds {
		if len(actions.Bindings(kb.action)) == 0 {
			t.Errorf("action %s has no default binding", kb.action)
		}
	}
}

func TestNormalizeKeybindsResolvesLegacyConflicts(t *testing.T) {
	m := defaultUIKeybinds()
	// A config saved by an older build: compact skill6 on R (now the restart default) and a reserved key.
	m["skill6"] = "r"
	m["guild"] = "space"
	m["party"] = "b"
	normalizeKeybinds(m)
	if m["skill6"] != "r" {
		t.Fatalf("skill6 should keep r (earlier in table), got %q", m["skill6"])
	}
	if m["restart"] != "7" && m["restart"] != "" {
		t.Fatalf("restart should move off r to its compact key, got %q", m["restart"])
	}
	if m["guild"] != "]" {
		t.Fatalf("guild must not keep a reserved key, got %q", m["guild"])
	}
	used := reservedKeys()
	for _, kb := range rebindableKeybinds {
		k := m[kb.action]
		if k == "" {
			continue
		}
		if prev, dup := used[k]; dup {
			t.Fatalf("after normalize key %q is shared by %s and %s", k, prev, kb.action)
		}
		used[k] = kb.action
	}
}

func TestManualMovementOverridesAutoRun(t *testing.T) {
	restoreGlobals(t)
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	server, peer := hub.AddPeer(1), hub.AddPeer(2)
	defer server.Close()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{name: "Walker", room: "controls", transport: peer, serverPeer: 1, startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1100, 720), nsgotest.NoGPU(), nsgotest.ManualFrames())
	const step = time.Second / 30
	app.Advance(step)
	if err := server.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{PeerID: 2, RoomID: 1, TickRate: 30})); err != nil {
		t.Fatal(err)
	}
	check := func(label string, x, z float32) {
		t.Helper()
		app.Advance(step)
		found := false
		for pkt, ok := server.Recv(); ok; pkt, ok = server.Recv() {
			if pkt.Payload[0] != protocol.MsgInput {
				continue
			}
			in, err := protocol.DecodeInput(pkt.Payload)
			if err != nil {
				t.Fatal(err)
			}
			found = true
			if math.Hypot(float64(in.MoveX-x), float64(in.MoveZ-z)) > .001 {
				t.Errorf("%s: sent (%v,%v), want (%v,%v)", label, in.MoveX, in.MoveZ, x, z)
			}
		}
		if !found {
			t.Fatalf("%s: missing movement input", label)
		}
	}
	startRun := func() {
		t.Helper()
		app.KeyDown("`")
		check("start", 0, -1)
		app.KeyUp("`")
		check("keep running", 0, -1)
	}
	check("idle", 0, 0)
	startRun()
	app.KeyDown("a")
	check("manual left", -1, 0)
	app.KeyUp("a")
	check("release", 0, 0)
	check("stay stopped", 0, 0)
	startRun()
	app.KeyDown("`")
	check("toggle off", 0, 0)
	app.KeyUp("`")
	check("release toggle", 0, 0)
	startRun()
	app.KeyDown("m")
	check("open map", 0, 0)
	app.KeyUp("m")
	check("map open", 0, 0)
	app.KeyDown("m")
	check("close map", 0, 0)
	app.KeyUp("m")
	check("after map", 0, 0)
	startRun()
	app.KeyDown("t")
	check("open travel", 0, 0)
	app.KeyUp("t")
	if !state.teleportOpen.Get() || state.autoRun.Get() {
		t.Fatal("travel should stop autorun")
	}
	app.KeyDown("b")
	check("travel blocks bag shortcut", 0, 0)
	app.KeyUp("b")
	if state.bagOpen.Get() || !state.teleportOpen.Get() {
		t.Fatal("bag shortcut escaped travel")
	}
	app.KeyDown("escape")
	check("close travel", 0, 0)
	app.KeyUp("escape")
	check("after travel", 0, 0)
	if state.anyModalOpen() {
		t.Fatal("escape should close travel without opening settings")
	}
	startRun()
	app.KeyDown("enter")
	check("chat", 0, 0)
	if !state.chatOpen.Get() || state.autoRun.Get() {
		t.Fatalf("enter: chat=%v autoRun=%v", state.chatOpen.Get(), state.autoRun.Get())
	}
	app.KeyUp("enter")
	app.KeyDown("escape")
	check("exit chat", 0, 0)
	app.KeyUp("escape")
	check("after chat", 0, 0)
	if state.chatOpen.Get() || state.anyModalOpen() {
		t.Fatalf("escape: chat=%v modal=%v settings=%v", state.chatOpen.Get(), state.anyModalOpen(), state.settingsOpen.Get())
	}
	app.KeyDown("w")
	check("hold forward before chat", 0, -1)
	app.KeyDown("enter")
	check("interrupt held forward", 0, 0)
	app.KeyUp("enter")
	check("keep stopped in chat", 0, 0)
	app.KeyUp("w")
	app.KeyDown("escape")
	check("return to world", 0, 0)
	app.KeyUp("escape")
	check("remain stopped after chat", 0, 0)
	startRun()
	app.SetEnvironment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Lifecycle: core.LifecycleInactive})
	app.Settle()
	app.SetEnvironment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Lifecycle: core.LifecycleActive})
	app.Settle()
	check("focus restored", 0, 0)
	state.camYaw = math.Pi / 4
	app.KeyDown("w")
	app.KeyDown("d")
	check("diagonal after turning", 0, -1)
	app.KeyUp("w")
	app.KeyUp("d")
	check("release diagonal", 0, 0)
}

func TestDefaultKeysFireOnlyOneAction(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "kb-room", name: "Keys", classIdx: 0, ephemeralSave: true})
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
	if _, ok := state.session.Snapshot(); !ok {
		t.Fatal("expected embedded session snapshot")
	}

	press := func(k string) {
		app.KeyDown(k)
		app.Advance(step)
		app.KeyUp(k)
		app.Advance(step)
	}
	// F loots and must not open the guild window.
	press("f")
	if state.guildOpen.Get() {
		t.Fatal("F opened the guild window; it must only pick up loot")
	}
	// R restarts and must not toggle auto-run.
	press("r")
	if state.autoRun.Get() {
		t.Fatal("R toggled auto-run; it must only restart the encounter")
	}
	// X is held for descend and must not open the party window.
	press("x")
	if state.partyOpen.Get() {
		t.Fatal("X opened the party window; it must only descend")
	}
	// T opens the teleport window (it no longer doubles as skill 6).
	press("t")
	if !state.teleportOpen.Get() {
		t.Fatal("T should open the teleport window")
	}
	state.closeAllModals()
	press("]")
	if !state.guildOpen.Get() {
		t.Fatal("] should open the guild window")
	}
	state.closeAllModals()
	press("`")
	if !state.autoRun.Get() {
		t.Fatal("` should toggle auto-run")
	}

	// Rebinding onto a reserved key is refused; rebinding onto another action's key swaps them.
	state.rebindAction("skill1", "space")
	if state.keybindKey("skill1") != "1" {
		t.Fatalf("skill1 must not take reserved Space, got %q", state.keybindKey("skill1"))
	}
	state.rebindAction("guild", "r")
	if got := state.controlLabel("公会", "guild"); got != "公会 R" {
		t.Fatalf("guild tooltip did not follow rebind: %q", got)
	}
	if state.keybindKey("guild") != "r" || state.keybindKey("restart") != "]" {
		t.Fatalf("expected guild/restart swap, got guild=%q restart=%q", state.keybindKey("guild"), state.keybindKey("restart"))
	}
}

// Windows, the web and macOS name a letter key by what the layout types, so a layout without Latin letters must reach the bindings by position, and AZERTY by name.
func TestLetterKeybindsFollowTheKeyboardLayout(t *testing.T) {
	for _, tc := range []struct {
		layout, code string
		names        map[string]string
	}{
		{"US", "KeyB", nil},
		{"Russian", "KeyB", map[string]string{"KeyB": "и"}},
		{"Hebrew", "KeyB", map[string]string{"KeyB": "נ"}},
		{"Dvorak", "KeyN", map[string]string{"KeyN": "b", "KeyB": "x"}},
	} {
		t.Run(tc.layout, func(t *testing.T) {
			restoreGlobals(t)
			var state *clientApp
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				var node core.Node
				state, node = newApp(cx, appOptions{room: "layout-room", name: "Keys", ephemeralSave: true})
				return node
			}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, KeyCodeNames: tc.names}), nsgotest.Size(1280, 800), nsgotest.NoGPU())
			app.Advance(time.Second / 30)
			// Firefox and Safari don't report the layout, so the held key alone must be enough.
			state.nonLatinKeys = false
			state.applyAllKeybinds()
			app.KeyCodeDown(tc.code)
			app.Advance(time.Second / 30)
			app.KeyCodeUp(tc.code)
			if !state.bagOpen.Get() {
				t.Fatalf("the first press of %s did not open the bag", tc.code)
			}
		})
	}
}

func TestRebindSavesTheLatinLetterOfANonLatinLayout(t *testing.T) {
	state, app := startSettingsTestApp(t)
	state.capturingKeyAction.Set("bag")
	app.Advance(time.Second / 30)
	state.onRootKeyDown(core.KeyEvent{Key: "л", Code: "KeyK"})
	if got := state.keybindKey("bag"); got != "k" {
		t.Fatalf("bag bound to %q, want k", got)
	}
}

// Hebrew types punctuation with the Q and W keys, which must press only the binding at their position, even as the first key.
func TestPunctuationOnALetterKeyMatchesOnlyItsPosition(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "hebrew-room", name: "Keys", ephemeralSave: true})
		return node
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, KeyCodeNames: map[string]string{
		"KeyQ": "/", "KeyW": "'", "KeyB": "נ", "KeyF": "כ", "Slash": ".", "Period": "ץ",
	}}), nsgotest.Size(1280, 800), nsgotest.NoGPU())
	app.Advance(time.Second / 30)
	app.KeyCodeDown("KeyQ")
	app.Advance(time.Second / 30)
	if !state.actions.Pressed("use_hp") || state.actions.Pressed("toggle_walk") {
		t.Error("the Q key must hold use_hp alone")
	}
	app.KeyCodeUp("KeyQ")
	app.Advance(time.Second / 30)
	if state.walkMode.Get() {
		t.Fatal("the Q key toggled walking")
	}
	app.KeyCodeDown("Slash")
	app.Advance(time.Second / 30)
	app.KeyCodeUp("Slash")
	if !state.walkMode.Get() {
		t.Fatal("the slash key did not toggle walking")
	}
	state.capturingKeyAction.Set("bag")
	app.Advance(time.Second / 30)
	state.onRootKeyDown(core.KeyEvent{Key: "/", Code: "KeyQ"})
	if got := state.keybindKey("bag"); got != "q" {
		t.Fatalf("bag bound to %q, want q", got)
	}
}
