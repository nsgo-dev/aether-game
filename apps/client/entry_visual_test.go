//go:build !js

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestEntryLayouts(t *testing.T) {
	dir := os.Getenv("AETHER_ENTRY_AUDIT_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, screen := range []struct {
		name string
		w, h core.Points
	}{{"desktop", 1280, 760}, {"compact", 844, 390}, {"phone", 390, 844}} {
		t.Run(screen.name, func(t *testing.T) {
			restoreGlobals(t)
			opts := []nsgotest.Option{nsgotest.Size(screen.w, screen.h)}
			if dir == "" {
				opts = append(opts, nsgotest.NoGPU())
			}
			var state *clientApp
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				var node core.Node
				state, node = newApp(cx, appOptions{name: "星澜", classIdx: 2, touchControls: screen.w < 900, showLobby: true, startInHub: true, startAtLauncher: true, ephemeralSave: true})
				return node
			}, opts...)
			capture := func(name, button string) {
				t.Helper()
				for range 3 {
					app.Advance(time.Second / 30)
				}
				if !app.Exists("id:" + button) {
					t.Fatalf("%s missing %s", name, button)
				}
				b := app.Find("id:" + button).Bounds()
				if b.Size.Width < 1 || b.Size.Height < 1 {
					t.Fatalf("empty %s: %+v", button, b)
				}
				if !boundsWithin(core.Bounds{Size: core.Size{Width: screen.w, Height: screen.h}}, b, 1) {
					t.Errorf("offscreen %s: %+v", button, b)
				}
				if dir != "" {
					if err := os.WriteFile(filepath.Join(dir, screen.name+"_"+name+".png"), app.CapturePNG(), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			check := func(name, button string) {
				t.Helper()
				capture(name, button)
				app.Press("id:" + button)
			}
			capture("title", "launcher-start-btn")
			app.Press("id:launcher-connect-btn")
			check("login", "login-submit-btn")
			check("worlds", "server-enter-btn")
			app.Press("id:lobby-zoom")
			check("portrait", "lobby-zoom")
			check("create", "lobby-save-char")
			check("roster", "lobby-enter-hub")
			if app.Exists("id:screen-loading") && dir != "" {
				if err := os.WriteFile(filepath.Join(dir, screen.name+"_loading.png"), app.CapturePNG(), 0644); err != nil {
					t.Fatal(err)
				}
			}
			waitApp(t, app, "world snapshot", func() bool { return state.hasSnap && app.Exists("id:hud-player-frame") })
			capture("world", "move-hud-capsule")
			app.Press("id:move-open-teleport")
			capture("travel", "teleport-popover")
			if state.touchControlsActive() || !state.anyModalOpen() {
				t.Error("travel must take input focus")
			}
			panel := app.Find("id:teleport-popover").Bounds()
			for i := range world.FastTravelSpots {
				b := app.Find(fmt.Sprintf("id:teleport-ft-%d", i)).Bounds()
				if !boundsWithin(panel, b, 1) || b.Size.Height < 44 {
					t.Errorf("destination %d bounds %v in panel %v", i, b, panel)
				}
			}
			app.Press("id:teleport-close")
			waitApp(t, app, "travel closed", func() bool { return !app.Exists("id:teleport-popover") })
			if app.Exists("id:party-member-0") {
				t.Error("solo player duplicated in party list")
			}
			if screen.w < 900 {
				app.Press("id:compact-tools")
				capture("drawer", "hud-drawer")
				if state.touchControlsActive() {
					t.Error("touch combat controls active over menu")
				}
			}
			before := app.Find("id:dock-bag").Bounds()
			if state.touch != nil && (before.Size.Width < 44 || before.Size.Height < 44) {
				t.Errorf("touch bag button too small: %v", before)
			}
			app.Hover("id:dock-bag")
			app.Settle()
			if after := app.Find("id:dock-bag").Bounds(); before != after {
				t.Errorf("hover moved bag button from %v to %v", before, after)
			}
			app.HoverOut()
			app.Press("id:dock-bag")
			if !state.bagOpen.Get() {
				t.Fatalf("bag press missed at %v, drawer=%t chat=%t modal=%t", before, state.hudDrawer.Get(), state.chatOpen.Get(), state.anyModalOpen())
			}
			waitApp(t, app, screen.name+" bag and scrim in place of the drawer", func() bool {
				return app.Exists("id:bag-modal") && app.Exists("id:window-scrim") && !app.Exists("id:hud-drawer")
			})
			capture("inventory", "bag-close")
			if state.touch != nil && app.Exists("id:item-tooltip") {
				t.Fatal("opening the touch bag must leave the grid unobscured")
			}
			if screen.name == "phone" {
				first := app.Find("id:bag-slot-0").Bounds()
				next := app.Find("id:bag-slot-6").Bounds()
				if next.Origin.Y <= first.Origin.Y || next.Origin.X != first.Origin.X {
					t.Errorf("expected 6-column phone bag, slot 0 %v, slot 6 %v", first, next)
				}
			}
			app.Press("id:bag-close")
			waitApp(t, app, "bag closed", func() bool { return !app.Exists("id:bag-modal") })
		})
	}
}

// Drive the fight to a wipe on the authoritative simulation, then present the same wire snapshot to the desktop and touch clients.
func TestDungeonWipeActions(t *testing.T) {
	dir := os.Getenv("AETHER_WIPE_AUDIT_DIR")
	for _, screen := range []struct {
		name string
		w, h core.Points
	}{{"desktop", 1280, 760}, {"compact", 844, 390}, {"phone", 390, 844}} {
		t.Run(screen.name, func(t *testing.T) {
			restoreGlobals(t)
			opts := []nsgotest.Option{nsgotest.Size(screen.w, screen.h)}
			if dir == "" {
				opts = append(opts, nsgotest.NoGPU())
			}
			var state *clientApp
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				var node core.Node
				state, node = newApp(cx, appOptions{room: "wipe", name: "星澜", classIdx: 2, ephemeralSave: true, touchControls: screen.w < 900})
				return node
			}, opts...)
			waitApp(t, app, "dungeon snapshot", func() bool { return state.hasSnap && state.lastSnap.Zone == protocol.ZoneDungeon })
			self := state.session.PeerID()
			w, err := sim.NewWorld(752, sim.DefaultTickRate)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.AddPlayer(self, "星澜", 2); err != nil {
				t.Fatal(err)
			}
			var snap protocol.Snapshot
			for range 180 * sim.DefaultTickRate {
				w.Step()
				w.FillSnapshot(&snap)
				if snap.EncounterState == protocol.EncounterWipe {
					break
				}
			}
			if snap.EncounterState != protocol.EncounterWipe {
				t.Fatal("the unassisted player did not wipe")
			}
			present := func() {
				t.Helper()
				frame, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
				if err != nil {
					t.Fatal(err)
				}
				app.Post(func() {
					state.lastSnap = frame
					vm := state.buildHUDModel(frame)
					state.hud.Set(&vm)
				})
				app.Settle()
			}
			present()
			if dir != "" {
				if err := os.WriteFile(filepath.Join(dir, screen.name+".png"), app.CapturePNG(), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if app.Exists("id:death-release") || !app.Exists("id:death-respawn-btn") || !app.Exists("id:death-hub-btn") {
				t.Error("wipe must offer a single decision without individual release")
			}
			for _, id := range []string{"death-respawn-btn", "death-hub-btn"} {
				if b := app.Find("id:" + id); b == nil || !boundsWithin(core.Bounds{Size: core.Size{Width: screen.w, Height: screen.h}}, b.Bounds(), 1) {
					t.Errorf("missing or clipped %s", id)
				}
			}
			for _, flags := range []uint8{protocol.CombatFlagAwaitLeader, protocol.CombatFlagReleaseBlocked, 0} {
				if flags != protocol.CombatFlagAwaitLeader {
					snap.EncounterState = protocol.EncounterActive
				}
				for i := range snap.Players {
					if snap.Players[i].PeerID == self {
						snap.Players[i].CombatFlags = flags
					}
				}
				present()
				if !app.Exists("id:death-prompt") || app.Exists("id:death-release") != (flags == 0) || app.Exists("id:death-respawn-btn") || app.Exists("id:death-hub-btn") {
					t.Fatalf("unexpected recovery actions for combat flags %d", flags)
				}
			}
			for range 5 * sim.DefaultTickRate {
				w.Step()
				w.FillSnapshot(&snap)
				if snap.EncounterState == protocol.EncounterActive {
					break
				}
			}
			present()
			if snap.EncounterState != protocol.EncounterActive || app.Exists("id:death-prompt") || app.Exists("id:death-overlay") {
				t.Fatal("death UI persisted after the encounter reset")
			}
		})
	}
}

// Start fresh at each size. A slow GPU readback in one session should never affect another session's room transfer or combat clock.
func TestCaptureDungeonUI(t *testing.T) {
	dir := os.Getenv("AETHER_UI_AUDIT_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, screen := range []struct {
		name string
		w, h core.Points
	}{
		{"08_combat", 1280, 760}, {"compact_combat", 844, 390}, {"phone_combat", 390, 844},
	} {
		t.Run(screen.name, func(t *testing.T) {
			restoreGlobals(t)
			opts := []nsgotest.Option{nsgotest.Size(screen.w, screen.h)}
			if dir == "" {
				opts = append(opts, nsgotest.NoGPU())
			}
			var state *clientApp
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				var node core.Node
				state, node = newApp(cx, appOptions{room: screen.name, name: "星澜", classIdx: 2, fillBots: true, startInHub: true, ephemeralSave: true, touchControls: screen.w < 900})
				return node
			}, opts...)
			waitApp(t, app, "hub", func() bool { return app.Exists("id:hud-enter-dungeon-pill") && app.Exists("id:target-unit-frame") })
			app.Press("id:hud-enter-dungeon-pill")
			waitApp(t, app, "dungeon", func() bool { return app.Exists("id:raid-10man-frames") && app.Exists("id:boss-hp-bar") })
			for range 8 {
				app.Advance(time.Second / 30)
			}
			boss := app.Find("id:boss-hp-bar").Bounds()
			party := app.Find("id:raid-10man-frames").Bounds()
			if boss.Size.Width <= 0 || !boundsWithin(core.Bounds{Size: core.Size{Width: screen.w, Height: screen.h}}, boss, 1) {
				t.Errorf("boss bar outside %gx%g viewport: %+v", screen.w, screen.h, boss)
			}
			if boss.Origin.X < party.Origin.X+party.Size.Width && boss.Origin.Y < party.Origin.Y+party.Size.Height {
				t.Errorf("boss bar %+v overlaps party %+v", boss, party)
			}
			if state.touch != nil {
				for _, button := range state.touch.Controls() {
					f := button.Frame
					if f.Origin.X < party.Origin.X+party.Size.Width && f.Origin.X+f.Size.Width > party.Origin.X && f.Origin.Y < party.Origin.Y+party.Size.Height && f.Origin.Y+f.Size.Height > party.Origin.Y {
						t.Errorf("control %s %+v covers party %+v", button.ID, f, party)
					}
				}
			}
			if dir != "" {
				raw := app.CapturePNG()
				if len(raw) == 0 {
					t.Fatal("no dungeon frame")
				}
				if err := os.WriteFile(filepath.Join(dir, screen.name+".png"), raw, 0644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestCreationDyesMatchWardrobe(t *testing.T) {
	for i, hair := range toonchar.HairPalettes {
		ap := protocol.Appearance{HairColor: uint8(i), EyeColor: uint8(i)}
		for _, preview := range []bool{true, false} {
			w := buildWearSpec(2, ap, 0, nil, preview, 2)
			if w.hairHex != hair.Hex || w.eyeHex != toonchar.EyePalettes[i].Hex {
				t.Errorf("palette %d preview %t: got hair %06x eyes %06x", i, preview, w.hairHex, w.eyeHex)
			}
		}
	}
	if c := dyeLinear(0x0080ff); c[0] != 0 || c[1] < .215 || c[1] > .217 || c[2] != 1 {
		t.Fatalf("sRGB dye in linear space %v", c)
	}
}

func TestSimultaneousHitsStayLegible(t *testing.T) {
	var hits hitLayout
	for i := range 4 {
		if y := hits.place(400, 260, 17); y != float32(260-20*i) {
			t.Errorf("hit %d at y=%g", i, y)
		}
	}
	if y := hits.place(550, 260, 17); y != 260 {
		t.Errorf("unrelated hit moved to %g", y)
	}
}

// A touch event and a narrow window must not replace the desktop action bar.
func TestDesktopInputLayout(t *testing.T) {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		t.Skip("native mobile target")
	}
	restoreGlobals(t)
	dir := os.Getenv("AETHER_ENTRY_AUDIT_DIR")
	opts := []nsgotest.Option{nsgotest.Size(1280, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomMac, Pointer: core.PointerCoarse})}
	if dir == "" {
		opts = append(opts, nsgotest.NoGPU())
	} else if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "desktop-input", name: "星澜", classIdx: 2, startInHub: true, ephemeralSave: true})
		return node
	}, opts...)
	waitApp(t, app, "keyboard action bar", func() bool { return state.hasSnap && app.Exists("id:hud-action-bar") })
	for _, w := range []core.Points{1280, 844, 640, 1280} {
		app.Resize(w, max(420, w*760/1280))
		app.Advance(time.Second / 30)
		// Synthetic touch reports are available in the headless runner.
		if nsgotest.Target() == "" {
			app.Touch("id:aether-root", core.Point{X: w / 2, Y: 210}).Lift()
		}
		app.Advance(time.Second / 30)
		if state.touch != nil || app.Exists("id:touch-controls") || app.Exists("id:touch-shields") || !app.Exists("id:hud-action-bar") {
			t.Fatalf("desktop width %v: expected keyboard bar without virtual controls or press shields", w)
		}
		if dir != "" {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("keyboard_%d.png", int(w))), app.CapturePNG(), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
