package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCaptureVisualAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_CAPTURE_DIR")
	if outDir == "" {
		t.Skip("set AETHER_CAPTURE_DIR to capture 3D visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	only := os.Getenv("AETHER_CAPTURE_ONLY")
	capture := func(name string, opts appOptions, waitZone uint8, isLobby bool) {
		t.Helper()
		if only != "" && only != name {
			return
		}
		var state *clientApp
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			var node core.Node
			state, node = newApp(cx, opts)
			return node
		}, nsgotest.Size(640, 360), nsgotest.ManualFrames())

		deadline := time.Now().Add(60 * time.Second)
		ready := false
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if isLobby {
				if state.renderer.frames >= 1 {
					ready = true
					break
				}
			} else if state.session != nil {
				if snap, ok := state.session.Snapshot(); ok && snap.Zone == waitZone && state.renderer.frames >= 1 {
					ready = true
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !ready {
			t.Fatalf("%s did not reach target zone %d before deadline", name, waitZone)
		}
		if st := state.gpuStatus.Get(); st != "" {
			t.Fatalf("%s GPU error: %s", name, st)
		}
		img, err := app.GPUReadPixels("id:aether-gpu")
		if err != nil {
			t.Fatalf("GPUReadPixels %s: %v", name, err)
		}
		p := filepath.Join(outDir, name+".png")
		f, err := os.Create(p)
		if err != nil {
			t.Fatalf("create %s: %v", p, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", p, err)
		}
	}

	capture("01_lobby_genshin", appOptions{
		room:          "windrise-01",
		name:          "旅行者",
		classIdx:      0,
		gender:        0,
		fillBots:      true,
		showLobby:     true,
		ephemeralSave: true,
	}, protocol.ZoneHub, true)

	capture("05_lobby_male_genshin", appOptions{
		room:          "windrise-01",
		name:          "空",
		classIdx:      0,
		gender:        1,
		fillBots:      true,
		showLobby:     true,
		ephemeralSave: true,
	}, protocol.ZoneHub, true)

	customAp := protocol.Appearance{
		HairStyle:   3, // High Ponytail
		HairColor:   6, // Sakura Pink
		EyeColor:    1, // Amber Gold
		EyeStyle:    3, // Starlight 4-point star pupils
		EyeSize:     3,
		SkinTone:    0,
		OutfitColor: 4, // Crimson Knight
		BodyScale:   2,
	}
	capture("06_face_closeup_custom", appOptions{
		room:          "windrise-01",
		name:          "樱花骑士",
		classIdx:      0,
		gender:        0,
		appearance:    &customAp,
		lobbyCloseup:  true,
		fillBots:      false,
		showLobby:     true,
		ephemeralSave: true,
	}, protocol.ZoneHub, true)

	capture("02_overworld_genshin", appOptions{
		room:          "audit-hub",
		name:          "旅行者",
		classIdx:      2,
		fillBots:      true,
		startInHub:    true,
		ephemeralSave: true,
	}, protocol.ZoneHub, false)

	capture("03_dungeon_boss_genshin", appOptions{
		room:          "audit-spire",
		name:          "星界法师",
		classIdx:      2,
		fillBots:      true,
		startInHub:    false,
		ephemeralSave: true,
	}, protocol.ZoneDungeon, false)

	// Export the baked 512x512 hillshaded topographic four-biome continent map atlas for visual audit.
	if err := os.WriteFile(filepath.Join(outDir, "04_worldmap_continent.png"), continentMapSource().Data, 0o644); err != nil {
		t.Fatalf("write continent map png: %v", err)
	}

	if only == "" || only == "07_paperdoll_3d" {
		var state *clientApp
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			var node core.Node
			state, node = newApp(cx, appOptions{
				room:          "audit-paperdoll",
				name:          "樱花骑士",
				classIdx:      0,
				gender:        0,
				appearance:    &customAp,
				fillBots:      false,
				startInHub:    true,
				showLobby:     false,
				ephemeralSave: true,
			})
			return node
		}, nsgotest.Size(1120, 680), nsgotest.ManualFrames())

		// Open Character Window + drag window offset + rotate 3D hero before reading embedded gpu.View pixels!
		state.charOpen.Set(true)
		state.charOrbitYaw = 0.55
		state.winStack.SetOffset("character", core.Point{X: 60, Y: 15})

		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if state.hasSnap && state.paperdoll != nil && state.paperdoll.frames >= 1 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if st := state.gpuStatus.Get(); st != "" {
			t.Fatalf("paperdoll GPU error: %s", st)
		}
		img, err := app.GPUReadPixels("id:char-3d-gpu")
		if err != nil {
			t.Fatalf("GPUReadPixels paperdoll: %v", err)
		}
		p := filepath.Join(outDir, "07_paperdoll_3d.png")
		f, err := os.Create(p)
		if err != nil {
			t.Fatalf("create %s: %v", p, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", p, err)
		}
	}
}

func TestCaptureFullUIInspection(t *testing.T) {
	outDir := os.Getenv("AETHER_UI_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_UI_AUDIT_DIR to capture full UI screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	savePNG := func(app *nsgotest.App, name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	var state *clientApp
	var rootScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rootScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:            "ui-audit-room",
			name:            "星澜",
			classIdx:        2,
			fillBots:        true,
			startInHub:      true,
			showLobby:       true,
			startAtLauncher: true,
			ephemeralSave:   true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	postUI := func(fn func()) {
		done := make(chan struct{})
		rootScope.Post(func() {
			fn()
			close(done)
		})
		<-done
	}

	waitFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(15 * time.Millisecond)
		}
	}
	waitFrames(15)
	savePNG(app, "01_launcher")

	app.Press("id:launcher-start-btn")
	waitFrames(10)
	savePNG(app, "02_login")

	app.Press("id:login-submit-btn")
	waitFrames(10)
	savePNG(app, "03_servers")

	app.Press("id:server-enter-btn")
	waitFrames(10)
	// With ephemeralSave=true (0 saved chars), we land on 05_create first; capture it,
	// save a character to jump to 04_chars roster view, and capture 04_chars too!
	if app.Exists("id:lobby-create-panel") {
		savePNG(app, "05_create")
		if app.Exists("id:lobby-save-char") {
			app.Press("id:lobby-save-char")
			waitFrames(10)
		}
		savePNG(app, "04_chars")
	} else {
		savePNG(app, "04_chars")
		if app.Exists("id:lobby-new-char") {
			app.Press("id:lobby-new-char")
			waitFrames(10)
			savePNG(app, "05_create")
			if app.Exists("id:lobby-back-select") {
				app.Press("id:lobby-back-select")
				waitFrames(8)
			}
		}
	}

	app.Press("id:lobby-enter-hub")
	waitFrames(4)
	savePNG(app, "06_loading")

	if app.Exists("id:loading-enter-now") {
		app.Press("id:loading-enter-now")
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if app.Exists("id:hud-player-frame") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	waitFrames(15)
	savePNG(app, "07_world")

	// 08 Character & Bag side-by-side in Aeloria Warm Cream theme + VRM 3D Studio
	app.Press("id:dock-char")
	waitFrames(10)
	postUI(func() { state.bagOpen.Set(true) })
	waitFrames(10)
	savePNG(app, "09_character")
	postUI(func() { state.closeAllModals() })
	waitFrames(5)

	// 09 Full-Screen World Map
	app.Press("id:dock-map")
	waitFrames(10)
	savePNG(app, "10_map")
	postUI(func() { state.closeAllModals() })
	waitFrames(5)

	// 10 Cinematic NPC Dialogue (advance once to show warm cream choices + quest card!)
	postUI(func() { state.startNPCDialogue("Forgemaster") })
	waitFrames(6)
	if app.Exists("id:dialogue-continue") {
		app.Press("id:dialogue-continue")
		waitFrames(8)
	}
	savePNG(app, "11_dialogue")
	postUI(func() { state.closeAllModals() })
	waitFrames(5)

	// System Modals (Shop Wish, Social, Auction, LFG, Achievements, Settings)
	app.Press("id:dock-shop")
	waitFrames(6)
	app.Press("id:shop-tab-1")
	waitFrames(6)
	savePNG(app, "12_shop_wish")

	app.Press("id:dock-social")
	waitFrames(6)
	savePNG(app, "13_social")

	app.Press("id:dock-auction")
	waitFrames(6)
	savePNG(app, "14_auction")

	app.Press("id:dock-lfg")
	waitFrames(6)
	savePNG(app, "15_lfg")

	app.Press("id:dock-quest")
	waitFrames(6)
	app.Press("id:quest-tab-1")
	waitFrames(6)
	savePNG(app, "16_achievements")

	app.Press("id:dock-settings")
	waitFrames(6)
	savePNG(app, "17_settings")
	postUI(func() { state.closeAllModals() })
	waitFrames(5)

	// 07 10-Man Raid Combat in Sunken Temple Arena with Giant Tide Siren Boss
	if app.Exists("id:hud-enter-dungeon-pill") {
		app.Press("id:hud-enter-dungeon-pill")
		raidDeadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(raidDeadline) {
			app.Advance(time.Second / 30)
			if app.Exists("id:raid-10man-frames") {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		waitFrames(15)
		savePNG(app, "08_combat")
	}
}
