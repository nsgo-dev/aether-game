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
