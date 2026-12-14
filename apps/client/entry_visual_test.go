//go:build !js

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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
			check("title", "launcher-start-btn")
			check("login", "login-submit-btn")
			check("worlds", "server-enter-btn")
			check("create", "lobby-save-char")
			check("roster", "lobby-enter-hub")
			check("loading", "loading-enter-now")
			waitApp(t, app, "world snapshot", func() bool { return state.hasSnap && app.Exists("id:hud-player-frame") })
			capture("world", "move-hud-capsule")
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
			app.Press("id:dock-bag")
			waitApp(t, app, screen.name+" bag and scrim in place of the drawer", func() bool {
				return app.Exists("id:bag-modal") && app.Exists("id:window-scrim") && !app.Exists("id:hud-drawer")
			})
			capture("inventory", "bag-close")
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

// Capture combat in a fresh session so slow readback of the other panels
// can't time out the local loopback connection before the transfer.
func TestCaptureDungeonUI(t *testing.T) {
	dir := os.Getenv("AETHER_UI_AUDIT_DIR")
	if dir == "" {
		t.Skip("set AETHER_UI_AUDIT_DIR to capture dungeon UI")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		_, node := newApp(cx, appOptions{room: "combat-audit", name: "星澜", classIdx: 2, fillBots: true, startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760))
	waitApp(t, app, "hub", func() bool { return app.Exists("id:hud-enter-dungeon-pill") && app.Exists("id:target-unit-frame") })
	app.Press("id:hud-enter-dungeon-pill")
	waitApp(t, app, "dungeon", func() bool { return app.Exists("id:raid-10man-frames") && app.Exists("id:boss-hp-bar") })
	for range 8 {
		app.Advance(time.Second / 30)
	}
	raw := app.CapturePNG()
	if len(raw) == 0 {
		t.Fatal("no dungeon frame")
	}
	if err := os.WriteFile(filepath.Join(dir, "08_combat.png"), raw, 0644); err != nil {
		t.Fatal(err)
	}
}
