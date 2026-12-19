package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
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

	capture("01_lobby_cel", appOptions{
		room:          "windrise-01",
		name:          "旅行者",
		classIdx:      0,
		gender:        0,
		fillBots:      true,
		showLobby:     true,
		ephemeralSave: true,
	}, protocol.ZoneHub, true)

	capture("05_lobby_male_cel", appOptions{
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

	capture("02_overworld_cel", appOptions{
		room:          "audit-hub",
		name:          "旅行者",
		classIdx:      2,
		fillBots:      true,
		startInHub:    true,
		ephemeralSave: true,
	}, protocol.ZoneHub, false)

	capture("03_dungeon_boss_cel", appOptions{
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

	app.Press("id:launcher-connect-btn")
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
	if app.Exists("id:screen-loading") {
		savePNG(app, "06_loading")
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

	// Character, inventory, and both windows open together.
	app.Press("id:dock-char")
	waitFrames(10)
	savePNG(app, "character")
	postUI(func() { state.bagOpen.Set(true) })
	waitFrames(4)
	savePNG(app, "09_character")
	postUI(func() { state.charOpen.Set(false) })
	waitFrames(3)
	savePNG(app, "bag")
	postUI(func() { state.closeAllModals() })
	waitFrames(5)

	// Full-screen world map
	app.Press("id:dock-map")
	waitFrames(10)
	savePNG(app, "10_map")
	postUI(func() { state.closeAllModals() })
	waitFrames(5)

	// Advance the NPC dialogue to the service choices.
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

}

func TestCaptureWardrobeGPUAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_WARDROBE_GPU_DIR")
	if outDir == "" {
		t.Skip("set AETHER_WARDROBE_GPU_DIR to capture 3D wardrobe GPU before/after PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	saveGPU := func(app *nsgotest.App, sel, name string) {
		t.Helper()
		img, err := app.GPUReadPixels(sel)
		if err != nil {
			t.Fatalf("GPUReadPixels %s (%s): %v", name, sel, err)
		}
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "wardrobe-gpu-audit",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(760, 540), nsgotest.ManualFrames())

	// Skip main world software rasterization while inspecting char-3d-gpu so each
	// dress-up snapshot renders in ~2 seconds even on the CPU WGSL interpreter.
	state.renderer.shadowsOff = true
	state.renderer.vfxOff = true
	state.renderer.skipDraw = true

	waitSim := func(cond func() bool) {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			state.step()
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}

	// Wait for initial hub snapshot & profile WITHOUT rasterizing wasted software GPU frames!
	waitSim(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	})

	// 1. Open Character Window & Wardrobe tab -> 晨曦圣殿 (Victoria Rubin royal gown + winged paladin warhammer).
	state.charOpen.Set(true)
	state.charTab.Set(4)
	state.charOrbitYaw = 0.22
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "01_paperdoll_default")

	// 2. Switch to 翡翠林语 (Vivi forest ranger dress + tall laced boots) + 风行长弓 + 暖金发色.
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 3})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetWeaponSkin, Arg: 5})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetHairColor, Arg: 0})
	waitSim(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 3 && ap.WeaponSkin == 5 && ap.HairColor == 0
	})
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "02_paperdoll_verdant_ranger")

	// 3. Switch to 潮汐礼装 · 星澜 (Vita luminous astral tunic) + 潮汐法杖 + 3/4 front-side angle!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 2})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetWeaponSkin, Arg: 2})
	state.charOrbitYaw = -0.35
	waitSim(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 2 && ap.WeaponSkin == 2
	})
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "03_paperdoll_tide_astral")

	// 4. Unlock & equip exclusive 星落礼服 (Darkness Shibu gothic gown) + 星穹大剑 + 樱花粉发色!
	state.equipOrUnlockOutfit(4)
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetWeaponSkin, Arg: 3})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetHairColor, Arg: 6})
	state.charOrbitYaw = 0.18
	waitSim(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 4 && ap.WeaponSkin == 3 && ap.HairColor == 6
	})
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "04_paperdoll_starfall_outfit")

	// 4b. Unlock & equip 星径游侠 (original wayfinder ranger outfit) + 银翼连弩, front then back.
	state.equipOrUnlockOutfit(12)
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetWeaponSkin, Arg: 5})
	state.charOrbitYaw = 0.22
	waitSim(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 12 && ap.WeaponSkin == 5
	})
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "04b_paperdoll_wayfinder")
	state.charOrbitYaw = 2.75
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "04c_paperdoll_wayfinder_back")

	// 5. Back view of 晨曦圣殿 showcasing floating celestial halo ring with zero hair clipping!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetHairColor, Arg: 0})
	state.charOrbitYaw = 2.75
	waitSim(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 0 && ap.HairColor == 0
	})
	app.Advance(time.Second / 30)
	saveGPU(app, "id:char-3d-gpu", "05_paperdoll_back_halo")

	// 6. Close Character Window and capture the live 3D Sanctuary Open World (FXAA + Mipmaps) showing hero & NPCs!
	state.charOpen.Set(false)
	state.renderer.skipDraw = false
	app.Advance(time.Second / 30)
	saveGPU(app, "id:aether-gpu", "06_world_sanctuary_hero")

	// 7. Simulate active running forward for ~0.5s and orbit camera to 3/4 side closeup to visually verify
	// real CC0 mocap stride (knee bend, ankle push-off, arm swing, hair trail & skirt spring flare)!
	state.renderer.skipDraw = true
	app.KeyDown("w")
	for range 16 {
		state.step()
		time.Sleep(18 * time.Millisecond)
	}
	state.renderer.skipDraw = false
	state.camYaw = 1.15
	state.camDist = 3.0
	// Advance 4 render frames while running so smoothSpeed + mocap stride + hair/skirt springs settle naturally
	for range 4 {
		state.step()
		app.Advance(time.Second / 30)
		time.Sleep(16 * time.Millisecond)
	}
	app.KeyUp("w")
	saveGPU(app, "id:aether-gpu", "07_world_running_stride")
}

func TestCaptureWardrobeAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_WARDROBE_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_WARDROBE_AUDIT_DIR to capture 3D wardrobe before/after PNGs")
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
			room:          "wardrobe-visual",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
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
			time.Sleep(18 * time.Millisecond)
		}
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if app.Exists("id:hud-player-frame") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	waitFrames(12)

	// 1. Open Character Window -> Wardrobe tab (default 晨曦圣殿 outfit + crown/pauldrons/cloak/weapon).
	app.Press("id:dock-char")
	waitFrames(10)
	app.Press("id:char-tab-4")
	waitFrames(12)
	savePNG(app, "01_wardrobe_default")

	// 2. Dress up in 绯红骑士 + 星穹大剑 + 绯红/樱花发色 -> instant 3D paperdoll & world update!
	app.Press("id:wardrobe-outfit-1")
	app.Press("id:wardrobe-weapon-3")
	app.Press("id:wardrobe-hair-6")
	waitFrames(14)
	savePNG(app, "02_wardrobe_crimson_astral")

	// 3. Open Shop -> 外观时装 tab -> unlock & equip exclusive 星落礼服!
	app.Press("id:dock-shop")
	waitFrames(8)
	app.Press("id:shop-tab-2")
	waitFrames(10)
	savePNG(app, "03_shop_costumes")
	app.Press("id:shop-outfit-buy-4")
	waitFrames(10)

	// 4. Close modals and show the hero in the 3D Open World wearing 星落礼服 + 星穹大剑 + 星冠披风!
	postUI(func() { state.closeAllModals() })
	waitFrames(14)
	savePNG(app, "04_world_starfall_outfit")
}

// TestCaptureGearDressUpGPUAudit verifies real armor-driven 3D dress-up in Follow-Gear
// mode (starter-cuirass -> unequip chest -> transmog override -> follow-gear revert)
// and captures real GPU screenshots of both the 3D paperdoll and Wardrobe UI.
func TestCaptureGearDressUpGPUAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_GEAR_DRESSUP_GPU_DIR")
	if outDir == "" {
		t.Skip("set AETHER_GEAR_DRESSUP_GPU_DIR to capture gear-driven armor dress-up PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "GearAuditHero",
			room:          "gear-audit-gpu",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(800, 560), nsgotest.ManualFrames())
	state.renderer.shadowsOff = true
	state.renderer.vfxOff = true
	state.renderer.skipDraw = true

	waitSim := func(cond func() bool) {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			state.step()
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatal("timed out waiting for simulation state")
	}
	saveGPU := func(selector, name string) {
		t.Helper()
		img, err := app.GPUReadPixels(selector)
		if err != nil {
			t.Fatalf("GPUReadPixels %s (%s): %v", selector, name, err)
		}
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}

	waitSim(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	})

	// 1. Starter chest armor (starter-cuirass) in Follow-Gear mode + verify Wardrobe UI Follow-Gear button!
	state.charOpen.Set(true)
	state.charTab.Set(4)
	state.charOrbitYaw = 0.18
	app.Advance(time.Second / 30)
	if !app.Exists("id:wardrobe-outfit-follow") {
		t.Fatal("expected wardrobe-outfit-follow button in Wardrobe panel")
	}
	saveGPU("id:char-3d-gpu", "01_gear_starter_cuirass")

	// 2. Unequip chest armor (slot 1) -> 3D character immediately switches to casual 翡翠林语 tunic!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 1})
	waitSim(func() bool {
		return state.activeGearVisual()&protocol.GearVisHasChest == 0
	})
	app.Advance(time.Second / 30)
	saveGPU("id:char-3d-gpu", "02_gear_unequipped_chest")

	// 3. Apply explicit Wardrobe Transmog (Outfit 4 星落礼服) over empty chest -> overrides gear!
	state.equipOrUnlockOutfit(4)
	waitSim(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 4 && ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
	})
	app.Advance(time.Second / 30)
	saveGPU("id:char-3d-gpu", "03_transmog_override_starfall")

	// 4. Click Follow-Gear again -> reverts immediately to empty-chest casual tunic!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetOutfit, Arg: protocol.OutfitFollowGear})
	waitSim(func() bool {
		return state.activeAppearance().CosmeticFlags&protocol.CosmeticOutfitTransmog == 0
	})
	app.Advance(time.Second / 30)
	saveGPU("id:char-3d-gpu", "04_reverted_follow_gear")
}

func TestCaptureDungeonSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_DUNGEON_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_DUNGEON_AUDIT_DIR to capture Dungeon System UI + GPU audit screenshots")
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
			room:          "dungeon-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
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

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if app.Exists("id:hud-player-frame") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	waitFrames(8)

	// Populate realistic clear records on the UI thread.
	postUI(func() {
		prof := *state.profileSig.Get()
		prof.Clears = 5
		prof.WingClears[0][0] = 3
		prof.WingBestSec[0][0] = 41
		prof.WingClears[1][1] = 2
		prof.WingBestSec[1][1] = 68
		state.profileSig.Set(&prof)
	})
	waitFrames(4)

	// 1. Open Dungeon Challenge Panel (副本秘境) -> select Frostspire Heroic.
	app.Press("id:dock-lfg")
	waitFrames(6)
	app.Press("id:lfg-act-1")
	app.Press("id:lfg-diff-1")
	waitFrames(6)
	savePNG(app, "01_dungeon_panel")
	t.Log("captured 01_dungeon_panel.png")

	// 2. Click Instant Challenge -> capture live Frostspire Dungeon Combat HUD + 3D Boss.
	app.Press("id:lfg-enter-btn")
	waitFrames(18)
	savePNG(app, "02_dungeon_combat_frost")
	t.Log("captured 02_dungeon_combat_frost.png")

	// 3. Freeze embedded server ticks and trigger Victory Settlement Overlay with S rating,
	// New Best badge, and real dropped items so we visually verify the exact overlay layout.
	postUI(func() {
		if state.cancelLocal != nil {
			state.cancelLocal()
			state.cancelLocal = nil
		}
		state.session = nil
		profWin := *state.profileSig.Get()
		profWin.Clears = 6
		profWin.WingClears[1][1] = 3
		profWin.WingBestSec[1][1] = 39
		profWin.LastClear = &protocol.DungeonClearView{
			Wing:       1,
			Difficulty: 1,
			ClearSec:   39,
			GoldGained: 225,
			XPGained:   270,
			NewBest:    true,
			Drops: []protocol.BagItemView{
				{ItemID: "frostweave-mantle", Count: 1},
				{ItemID: "glacier-blade", Count: 1},
				{ItemID: "sakura-kimono", Count: 1},
				{ItemID: "aether-shard", Count: 6},
			},
		}
		state.profileSig.Set(&profWin)
		state.lastSnap.EncounterState = protocol.EncounterVictory
		state.lastSnap.EncounterSec = 39
		state.lastSnap.Boss.HP = 0
		vmWin := *state.hud.Get()
		vmWin.encounterState = protocol.EncounterVictory
		vmWin.encounterSec = 39
		vmWin.bossHP = 0
		state.hud.Set(&vmWin)
	})
	waitFrames(6)
	savePNG(app, "03_dungeon_victory")
	t.Log("captured 03_dungeon_victory.png")

	// 4. Dismiss Victory Overlay & open Character Panel to inspect updated dungeon medallions.
	app.Press("id:victory-close-btn")
	waitFrames(4)
	app.Press("id:dock-char")
	waitFrames(8)
	savePNG(app, "04_char_medallions")
	t.Log("captured 04_char_medallions.png")
}

func TestCaptureGuildSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_GUILD_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_GUILD_AUDIT_DIR to capture Guild System UI + GPU audit screenshots")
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

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		_, node := newApp(cx, appOptions{
			room:          "guild-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(15 * time.Millisecond)
		}
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if app.Exists("id:hud-player-frame") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	waitFrames(4)

	// 1. Open Guild modal (No Guild state -> Lobby with the server guild directory & Create Guild card).
	app.Press("id:dock-guild")
	waitFrames(3)
	savePNG(app, "01_guild_lobby")
	t.Log("captured 01_guild_lobby.png")

	// 2. Found a real shared guild (星辰旅团) + Daily Check-In -> capture Overview tab & HUD <星辰> tag.
	app.Type("id:guild-create-name", "星辰旅团")
	app.Type("id:guild-create-tag", "星辰")
	app.Press("id:guild-create-btn")
	waitFrames(8)
	app.Press("id:guild-checkin-btn")
	waitFrames(3)
	savePNG(app, "02_guild_overview")
	t.Log("captured 02_guild_overview.png")

	// 3. Switch to Tech / Perks tab + upgrade Perk 0 -> capture 2x2 Perks view.
	app.Press("id:guild-tab-2")
	waitFrames(3)
	app.Press("id:guild-perk-0")
	waitFrames(3)
	savePNG(app, "03_guild_perks")
	t.Log("captured 03_guild_perks.png")

	// 4. Switch to Guild Shop tab -> capture 6 real 3D item cards.
	app.Press("id:guild-tab-3")
	waitFrames(3)
	savePNG(app, "04_guild_shop")
	t.Log("captured 04_guild_shop.png")
}

func TestCaptureFriendSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_FRIEND_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_FRIEND_AUDIT_DIR to capture Friend System UI + GPU audit screenshots")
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

	// Friends are real characters: a second local session (岚雀) joins the same shared server and sends the request and gift the audit captures, so the rows exist without seeded data.
	lb := startSharedTestServer(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "friend-audit-room",
			name:          "星澜",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
			transport:     lb.Dial(),
			serverPeer:    lb.LocalID(),
		})
		return node
	}, nsgotest.Size(1280, 760))
	peer := dialTestPeer(t, lb, "friend-audit-room", "岚雀", 1)

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	// settle renders a few frames after a state change so the capture shows the updated layout.
	settle := func() {
		for range 3 {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			time.Sleep(15 * time.Millisecond)
		}
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && peer.HasSnapshot() && app.Exists("id:hud-player-frame")
	}, "both characters seated")

	// 1. 岚雀 sends a real friend request; open Social -> Incoming Requests once it has arrived.
	_ = peer.SendChat("/friend add 星澜")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return len(p.FriendRequests) == 1 && p.FriendRequests[0].Name == "岚雀"
	}, "incoming friend request from 岚雀")
	app.Press("id:dock-social")
	settle()
	app.Press("id:friend-sub-1")
	waitFor(func() bool { return app.Exists("id:friend-req-accept-0") }, "request row rendered")
	settle()
	savePNG(app, "01_friends_requests")
	t.Log("captured 01_friends_requests.png")

	// 2. Accept the request, wait for 岚雀's gift to arrive, then One-click Gift All and show the Friends list with the raised bond.
	app.Press("id:friend-req-accept-0")
	waitFor(func() bool {
		fs := state.profileSig.Get().Friends
		return len(fs) == 1 && fs[0].Name == "岚雀" && fs[0].Online
	}, "岚雀 listed as an online friend")
	_ = peer.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActSendGiftBase})
	waitFor(func() bool {
		fs := state.profileSig.Get().Friends
		return len(fs) == 1 && fs[0].GiftPending
	}, "pending gift from 岚雀")
	affBefore := state.profileSig.Get().FriendAffinityTotal
	app.Press("id:friend-gift-all-btn")
	waitFor(func() bool { return state.profileSig.Get().FriendAffinityTotal > affBefore }, "gift all raising affinity")
	app.Press("id:friend-sub-0")
	waitFor(func() bool { return app.Exists("id:friend-block-0") }, "friend row rendered")
	settle()
	savePNG(app, "02_friends_after_gift")
	t.Log("captured 02_friends_after_gift.png")

	// 3. Block friend 0 -> Blacklist tab showing the unblock control.
	app.Press("id:friend-block-0")
	waitFor(func() bool {
		fs := state.profileSig.Get().Friends
		return len(fs) == 1 && fs[0].Blocked
	}, "blocking 岚雀")
	app.Press("id:friend-sub-2")
	waitFor(func() bool { return app.Exists("id:friend-unblock-0") }, "blacklist row rendered")
	settle()
	savePNG(app, "03_friends_blacklist")
	t.Log("captured 03_friends_blacklist.png")
}

func TestCapturePartySystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_PARTY_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_PARTY_AUDIT_DIR to capture Party System UI + GPU audit screenshots")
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

	// The recruit tab lists real online friends: a second local session (岚雀) joins the same shared server, befriends 星澜, and accepts the party invite before the rows are pressed.
	lb := startSharedTestServer(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "party-audit-room",
			name:          "星澜",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
			transport:     lb.Dial(),
			serverPeer:    lb.LocalID(),
		})
		return node
	}, nsgotest.Size(1280, 760))
	// 星澜 must join before the second character: the first human in a room becomes its leader, and only the leader may launch the party into a dungeon. Dialing the peer right away lets it win the join on a slow runner.
	for deadline := time.Now().Add(8 * time.Second); !state.hasSnap; {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for 星澜 to join the room")
		}
		app.Advance(time.Second / 30)
		time.Sleep(2 * time.Millisecond)
	}
	peer := dialTestPeer(t, lb, "party-audit-room", "岚雀", 1)

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	settle := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			time.Sleep(15 * time.Millisecond)
		}
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && peer.HasSnapshot() && app.Exists("id:hud-player-frame")
	}, "both characters seated")
	_ = peer.SendChat("/friend add 星澜")
	waitFor(func() bool { return len(state.profileSig.Get().FriendRequests) == 1 }, "friend request from 岚雀")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActAcceptReqBase})
	waitFor(func() bool {
		fs := state.profileSig.Get().Friends
		return len(fs) == 1 && fs[0].Online
	}, "岚雀 listed as an online friend")

	// 1. Open Party Lobby (Public Recruitment Board + Create Party card).
	app.Press("id:hud-party-btn")
	waitFor(func() bool { return app.Exists("id:party-quick-trinity-btn") }, "party lobby rendered")
	settle(3)
	savePNG(app, "01_party_lobby")
	t.Log("captured 01_party_lobby.png")

	// 2. One-Click Trinity Party, then invite the online friend from the Recruit tab once its row exists; 岚雀 accepts the invite.
	app.Press("id:party-quick-trinity-btn")
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && pv.HasTrinity
	}, "forming the trinity party")
	app.Press("id:party-tab-1")
	waitFor(func() bool { return app.Exists("id:party-inv-friend-0") }, "online friend row in the Recruit tab")
	app.Press("id:party-inv-friend-0")
	accepted := false
	waitFor(func() bool {
		if !accepted {
			for _, c := range peer.ChatLog() {
				if strings.Contains(c.Text, "星澜 邀请你加入队伍") {
					accepted = true
					_ = peer.SendChat("/accept")
				}
			}
		}
		pv := state.activeParty()
		if pv == nil {
			return false
		}
		for _, m := range pv.Members {
			if m.Name == "岚雀" {
				return true
			}
		}
		return false
	}, "岚雀 joining the party through a real invite")
	settle(3)
	savePNG(app, "02_party_recruit")
	t.Log("captured 02_party_recruit.png")

	// 3. Roster tab: select Frostspire Heroic + Ready Check -> capture Roster + HUD.
	app.Press("id:party-tab-0")
	settle(2)
	app.Press("id:party-wing-1")
	app.Press("id:party-diff-1")
	app.Press("id:party-ready-btn")
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && pv.TargetWing == 1 && pv.TargetDiff == 1 && pv.ReadyCheck
	}, "Frostspire Heroic target and ready check")
	settle(3)
	savePNG(app, "03_party_roster")
	t.Log("captured 03_party_roster.png")

	// 4. Launch the party into Frostspire Heroic -> capture live dungeon combat with the real party.
	app.Press("id:party-launch-btn")
	waitFor(func() bool {
		vm := state.hud.Get()
		return vm != nil && vm.zone == protocol.ZoneDungeon && vm.encounterIdx == 1 && vm.difficulty == 1
	}, "party entering Frostspire Heroic")
	settle(8)
	savePNG(app, "04_party_dungeon_launch")
	t.Log("captured 04_party_dungeon_launch.png")
}

func TestCaptureWeaponStancesAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_STANCE_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_STANCE_AUDIT_DIR to capture per-weapon 3D stance screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	saveDir := t.TempDir()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, _ := localProgressionStore(nil, appOptions{saveDir: saveDir})
	prof, err := progression.NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	testItems := []string{
		"zenith-blade",
		"astral-greatsword",
		"celestial-staff",
		"starlight-wand",
		"windcleaver-axe",
		"silverwing-crossbow",
		"gleam-handbow",
		"royal-tower-shield",
		"aether-grimoire",
	}
	for _, id := range testItems {
		if _, err := prof.Bag.Add(id, 1); err != nil {
			t.Fatalf("Bag.Add %s: %v", id, err)
		}
	}
	if err := store.Save(prof.Snapshot()); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	if closer, ok := store.(interface{ Close() error }); ok {
		_ = closer.Close()
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:       "stance-audit-room",
			name:       "星澜",
			classIdx:   0,
			fillBots:   false,
			startInHub: true,
			saveDir:    saveDir,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(18 * time.Millisecond)
		}
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if app.Exists("id:hud-player-frame") && state.profileSig.Get() != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	waitFrames(4)

	// Open Character Window (C) to showcase crisp close-up 3D Paperdoll poses.
	app.Press("id:dock-char")
	waitFrames(6)

	equipByID := func(itemID string) {
		p := state.profileSig.Get()
		if p == nil {
			return
		}
		for _, bi := range p.Bag {
			if bi.ItemID == itemID {
				_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: bi.Slot})
				return
			}
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	// 1. Starter Dagger (agile rogue stance)
	waitFrames(10)
	savePNG("01_stance_dagger")

	// 2. Unarmed (relaxed natural stance)
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 0})
	waitFrames(12)
	savePNG("02_stance_unarmed")

	// 3. One-Hand Sword + Tower Shield (knight guard)
	equipByID("zenith-blade")
	waitFrames(4)
	equipByID("royal-tower-shield")
	waitFrames(12)
	savePNG("03_stance_sword_shield")

	// 4. Two-Hand Astral Greatsword (heavy heroic stance, no offhand)
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 17})
	waitFrames(4)
	equipByID("astral-greatsword")
	waitFrames(12)
	savePNG("04_stance_greatsword")

	// 5. Tall Staff + Open Grimoire (upright mage stance)
	equipByID("celestial-staff")
	waitFrames(4)
	equipByID("aether-grimoire")
	waitFrames(12)
	savePNG("05_stance_staff_grimoire")

	// 6. Silverwing Recurve Bow (archer side stance, no offhand)
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 17})
	waitFrames(4)
	equipByID("silverwing-crossbow")
	waitFrames(12)
	savePNG("06_stance_bow")

	// 7. Gleam Hand Crossbow (leveled ranger aim stance)
	equipByID("gleam-handbow")
	waitFrames(12)
	savePNG("07_stance_crossbow")

	// 8. Windcleaver Battleaxe + Tower Shield
	equipByID("windcleaver-axe")
	waitFrames(4)
	equipByID("royal-tower-shield")
	waitFrames(12)
	savePNG("08_stance_axe_shield")
}

func TestCaptureRandomDungeonAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_RANDOM_LFG_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_RANDOM_LFG_AUDIT_DIR to capture Random Dungeon Matchmaking screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "random-lfg-audit",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	savePNG := func(name string) {
		t.Helper()
		for range 4 {
			app.Advance(time.Second / 30)
			time.Sleep(10 * time.Millisecond)
		}
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	}, "initial Hub snapshot")

	// 1. Open Random Dungeon Finder modal from Hub top pill -> capture Random Mode UI.
	app.Press("id:hud-random-queue-btn")
	app.Advance(time.Second / 30)
	app.Press("id:lfg-diff-1")
	app.Advance(time.Second / 30)
	savePNG("01_lfg_random_modal")

	// 2. Start Random Heroic queue -> close modal -> wait for live timer + slot fill -> capture HUD Queue Tracker Pill.
	app.Press("id:lfg-queue-btn")
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateSearching && q.ElapsedSec >= 1 && q.DPSFound >= 1
	}, "active searching queue with live timer and progressive slot fill")
	app.Press("id:lfg-close")
	app.Advance(time.Second / 30)
	savePNG("02_hud_queue_searching")

	// 3. Wait for server Ready Check overlay -> capture 5-player matched squad & rolled wing!
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateReady
	}, "server Ready Check overlay")
	app.Advance(time.Second / 30)
	if app.Find("id:ready-check-modal") == nil {
		t.Fatal("expected ready-check-modal visible")
	}
	savePNG("03_ready_check_overlay")

	// 4. Accept Ready Check -> capture inside rolled Random Dungeon with 5-player matched squad!
	app.Press("id:ready-check-accept")
	waitFor(func() bool {
		vm := state.hud.Get()
		return vm.zone == protocol.ZoneDungeon && len(vm.partyMembers) == 5
	}, "entering rolled Random Dungeon with 5-player matched squad")
	savePNG("04_dungeon_matched_party")
}

// Capture the same plaza with fixed light and no lightning flashes, independent of the live shard clock.
func TestCapturePlazaLighting(t *testing.T) {
	dir := os.Getenv("AETHER_LIGHTING_AUDIT_DIR")
	if dir == "" {
		t.Skip("set AETHER_LIGHTING_AUDIT_DIR to capture the plaza lighting")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{name: "星澜", room: "plaza-light", classIdx: 2, startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760))
	// The first native frame prepares GPU resources before the loopback server can deliver a snapshot.
	for range 5 {
		app.Advance(time.Second / 30)
	}
	waitApp(t, app, "town", func() bool {
		return state.hasSnap && state.lastSnap.Zone == protocol.ZoneHub && state.renderer.frames > 0
	})
	now := time.Now()
	clock := &fakeWorldClock{view: protocol.WorldClockView{DayLengthSec: 2880}, at: now, server: now}
	ws := weatherOn(clock, &now)
	state.weather = ws
	zone, wing, biome := state.currentWeatherContext()
	t.Logf("plaza light anchors: %d torches and %d lamps", len(state.renderer.hubTorchAnchors), len(state.renderer.hubLanternAnchors))
	for _, scene := range []struct {
		name  string
		phase uint16
		kind  WeatherKind
	}{
		{"noon", 32768, WeatherClear},
		{"dusk", 49152, WeatherClear},
		{"night", 0, WeatherClear},
		{"rain", 0, WeatherRain},
		{"storm", 0, WeatherStorm},
		{"lamps", 0, WeatherClear},
	} {
		if scene.name == "lamps" {
			state.camDist, state.camPitch, state.camYaw = 6.5, .20, 2.55
		}
		clock.view.Phase = scene.phase
		ws.SetManual(scene.kind)
		ws.snapTo(scene.kind)
		ws.flashTimer = 60
		for range 24 {
			ws.Step(.25, zone, wing, biome)
		}
		for range 5 {
			app.Advance(time.Second / 30)
		}
		if ws.dayPhase != clock.view.DayFraction() || state.renderer.weather.stormFlash != 0 {
			t.Fatalf("unstable lighting for %s", scene.name)
		}
		if err := os.WriteFile(filepath.Join(dir, scene.name+".png"), app.CapturePNG(), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCaptureWeatherVisualAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_WEATHER_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_WEATHER_AUDIT_DIR to capture 3D weather screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "weather-visual-audit",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.hasSnap && state.profileSig.Get().Level >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	settle := func(frames int) {
		for range frames {
			app.Advance(time.Second / 30)
			time.Sleep(10 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	// 1. Clear sunny Hub + open Weather Popover showing Auto ON + 5 weather buttons.
	app.Press("id:hud-weather-btn")
	settle(10)
	savePNG("01_weather_clear_popover")

	// 2. Rain (slate sky, misty fog, slanted 3D raindrops + plaza splashes).
	app.Press("id:weather-opt-2")
	app.Press("id:hud-weather-btn") // close popover for unobstructed 3D view
	settle(45)
	savePNG("02_weather_rain")

	// 3. Thunderstorm (deep storm sky, heavy wind-whipped rain, moody lighting).
	app.Press("id:hud-weather-btn")
	app.Advance(time.Second / 30)
	app.Press("id:weather-opt-3")
	app.Press("id:hud-weather-btn")
	settle(45)
	savePNG("03_weather_storm")

	// 4. Snow (crisp ice-blue sky, swirling 3D snowflakes, cool wintry light).
	app.Press("id:hud-weather-btn")
	app.Advance(time.Second / 30)
	app.Press("id:weather-opt-4")
	app.Press("id:hud-weather-btn")
	settle(45)
	savePNG("04_weather_snow")
}

func TestCaptureBuffSystemVisualAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_BUFF_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_BUFF_AUDIT_DIR to capture Buff/Debuff HUD screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "buff-visual-audit",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	savePNG := func(name string) {
		t.Helper()
		for range 5 {
			app.Advance(time.Second / 30)
			time.Sleep(10 * time.Millisecond)
		}
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	}, "initial Hub profile")

	// Activate all 3 battle elixirs/feast + Guild + Trinity Party so Hub HUD shows a full rich Buff bar!
	useBagItem := func(id string) {
		for _, bi := range state.profileSig.Get().Bag {
			if bi.ItemID == id {
				_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: bi.Slot})
				return
			}
		}
	}
	useBagItem("elixir-fury")
	useBagItem("elixir-aegis")
	useBagItem("feast-starlight")
	_ = state.session.SendChat("/guild create 星辰旅团 星辰")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActAutoFill})

	waitFor(func() bool {
		vm := state.hud.Get()
		return vm != nil && len(vm.playerBuffs) >= 6
	}, "6 active buffs (3 timed + 3 passive) on Hub HUD")
	savePNG("01_hub_buff_bar")

	// Enter Frostspire Heroic Dungeon via server command, cast Aegis Ward (slot 3) & wait for combat buffs + Boss status bar!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: 1})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 1})
	waitFor(func() bool {
		return state.hud.Get().zone == protocol.ZoneDungeon
	}, "entering Frostspire Heroic dungeon")
	app.Press("id:skill-btn-3")
	waitFor(func() bool {
		vm := state.hud.Get()
		if vm == nil {
			return false
		}
		for _, bf := range vm.playerBuffs {
			if bf.Kind == protocol.BuffAegisShield {
				return true
			}
		}
		return false
	}, "Aegis Shield buff active in Dungeon")
	savePNG("02_dungeon_buffs")
}

func TestCaptureMountVisualAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_MOUNT_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_MOUNT_AUDIT_DIR to capture 3D mount visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	saveDir := t.TempDir()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, _ := localProgressionStore(nil, appOptions{saveDir: saveDir})
	prof, err := progression.NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	prof.Gold = 3500
	if err := store.Save(prof.Snapshot()); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	if closer, ok := store.(interface{ Close() error }); ok {
		_ = closer.Close()
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:       "mount-audit-room",
			name:       "星澜",
			classIdx:   0,
			fillBots:   false,
			startInHub: true,
			saveDir:    saveDir,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s (hasSnap=%v prof=%+v)", msg, state.hasSnap, state.profileSig.Get())
	}
	savePNG := func(name string) {
		t.Helper()
		for range 8 {
			app.Advance(time.Second / 30)
			time.Sleep(12 * time.Millisecond)
		}
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && state.profileSig.Get().Gold == 3500
	}, "initial Hub profile")

	// Turn hero to yaw=1.05 (~60°), then reset camYaw=0 (sim keeps p.yaw when in.Yaw==0)
	// so the camera captures a crisp 3/4 front-side profile of every mount and rider!
	state.camDist = 4.6
	state.camPitch = 0.16
	state.camYaw = 1.05
	for range 3 {
		app.Advance(time.Second / 30)
		time.Sleep(12 * time.Millisecond)
	}
	state.camYaw = 0.0

	// Unlock mounts 2..5 so all 5 mounts are ready to inspect.
	for id := uint8(2); id <= 5; id++ {
		state.unlockMountCmd(id)
	}
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && isMountUnlockedMask(p.UnlockedMounts, 5)
	}, "unlocking all 5 mounts")

	// 1. Mount Collection Modal UI
	app.Press("id:hud-mount-panel-btn")
	app.Advance(time.Second / 30)
	app.Press("id:mount-card-4")
	savePNG("01_mount_modal")
	app.Press("id:mount-close")
	app.Advance(time.Second / 30)

	// 2..6. Inspect all 5 mounts IN MOTION (gallop / sprint / wing-flap / sword-qi) in Hub plaza
	cases := []struct {
		id    uint8
		name  string
		speed float32
	}{
		{1, "02_mount_steed_gallop", 9.5},
		{2, "03_mount_wolf_sprint", 10.0},
		{3, "04_mount_broom_fly", 9.5},
		{4, "05_mount_sword_fly", 10.5},
		{5, "06_mount_phoenix_flap", 11.0},
	}
	for _, tc := range cases {
		state.summonMountCmd(tc.id)
		waitFor(func() bool {
			return state.hud.Get().mountedID == tc.id
		}, "summoning "+tc.name)
		// Drive realistic mid-gallop / mid-wingbeat locomotion speed so skeletal limb & wing animation is visibly verified.
		peerID := state.session.PeerID()
		for range 8 {
			if pa, ok := state.renderer.peerAnims[peerID]; ok {
				pa.smoothSpeed = tc.speed
				pa.lastSimMoveSec = float32(time.Since(state.renderer.startTime).Seconds()) + 2.0
			}
			app.Advance(time.Second / 30)
			time.Sleep(12 * time.Millisecond)
		}
		savePNG(tc.name)
	}
}

func TestCaptureParticleVisualAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_PARTICLE_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_PARTICLE_AUDIT_DIR to capture 3D particle system visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	saveDir := t.TempDir()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, _ := localProgressionStore(nil, appOptions{saveDir: saveDir})
	prof, err := progression.NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	prof.Gold = 5000
	_, _ = prof.Bag.Add("astral-greatsword", 1)
	_, _ = prof.Bag.Add("celestial-staff", 1)
	_, _ = prof.Bag.Add("aether-grimoire", 1)
	if err := store.Save(prof.Snapshot()); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	if closer, ok := store.(interface{ Close() error }); ok {
		_ = closer.Close()
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:       "particle-audit-room",
			name:       "星澜",
			classIdx:   0,
			fillBots:   true,
			startInHub: true,
			saveDir:    saveDir,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(14 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && state.renderer.particles != nil
	}, "initial Hub + particle system")

	// Unlock all mounts so we can inspect mount trails + summon bursts.
	for id := uint8(2); id <= 5; id++ {
		state.unlockMountCmd(id)
	}
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && isMountUnlockedMask(p.UnlockedMounts, 5)
	}, "unlocking mounts")

	// 1. Frame Hub fountain, lit torches, Blacksmith Forge embers, Quest Crystal, Plaza Lanterns,
	// Windrise dandelion motes, live elemental Slimes, and a Celebration/Level-Up burst.
	state.camDist = 8.2
	state.camPitch = 0.24
	state.camYaw = 0.35
	stepFrames(16)
	heroX, heroY, heroZ := float32(0), float32(0), float32(0)
	for _, pl := range state.lastSnap.Players {
		if pl.PeerID == state.session.PeerID() {
			heroX, heroY, heroZ = pl.X, pl.Y, pl.Z
			break
		}
	}
	state.renderer.particles.SpawnCelebrationBurst(heroX, heroY, heroZ)
	stepFrames(5)
	savePNG("01_hub_landmarks_lanterns_forge")

	// 2. Hero Dash wind-burst + HP/MP Potion spirals + live skeletal weapon particles.
	state.camDist = 4.2
	state.camPitch = 0.14
	state.camYaw = 0.35
	state.renderer.localWeaponEnhance = 5
	state.renderer.particles.SpawnDashBurst(math3d.Vec3{X: heroX, Y: heroY, Z: heroZ}, 0.8)
	state.renderer.particles.SpawnPotionBurst(heroX, heroY, heroZ, false)
	state.renderer.particles.SpawnPotionBurst(heroX+0.4, heroY, heroZ, true)
	stepFrames(6)
	savePNG("02_hero_dash_potion_enchant")

	// 3. Snowy weather flurries + Frostmane Alpha Wolf glacial mist & ice crystal trail.
	state.weather.SetManual(WeatherSnow)
	state.weather.snapTo(WeatherSnow)
	state.camDist = 5.4
	state.camPitch = 0.18
	state.camYaw = 1.05
	stepFrames(3)
	state.camYaw = 0.0
	state.summonMountCmd(2)
	waitFor(func() bool {
		return state.hud.Get().mountedID == 2
	}, "summoning Frostmane Wolf")
	peerID := state.session.PeerID()
	for range 14 {
		if pa, ok := state.renderer.peerAnims[peerID]; ok {
			pa.smoothSpeed = 10.2
			pa.lastSimMoveSec = float32(time.Since(state.renderer.startTime).Seconds()) + 2.0
		}
		app.Advance(time.Second / 30)
		time.Sleep(14 * time.Millisecond)
	}
	savePNG("03_mounts_wolf_snow_flurry")
	state.weather.SetManual(WeatherClear)
	state.weather.snapTo(WeatherClear)

	// 4. Open Character Panel (C) to verify live 3D weapon & magic offhand particles in the Paperdoll viewport!
	equipByID := func(itemID string) {
		p := state.profileSig.Get()
		if p == nil {
			return
		}
		for _, bi := range p.Bag {
			if bi.ItemID == itemID {
				_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: bi.Slot})
				return
			}
		}
	}
	app.Press("id:dock-char")
	equipByID("astral-greatsword")
	stepFrames(16)
	savePNG("04_paperdoll_weapon_astral")
	equipByID("celestial-staff")
	stepFrames(4)
	equipByID("aether-grimoire")
	stepFrames(16)
	savePNG("04b_paperdoll_staff_grimoire")
	app.Press("id:dock-char")
	stepFrames(3)

	// 5. Enter Dungeon Wing 0: Boss ambient/casting aura + Floor Telegraph warning embers +
	// SkillBurst + StackResolve + Crit + Heal + Monster death shatter!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	waitFor(func() bool {
		return state.hasSnap && state.lastSnap.Zone == protocol.ZoneDungeon
	}, "entering dungeon")
	state.camDist = 8.8
	state.camPitch = 0.32
	state.camYaw = 0.25
	stepFrames(10)
	bossX, bossZ := float32(0), float32(-6)
	if state.lastSnap.Boss.MaxHP > 0 {
		bossX, bossZ = state.lastSnap.Boss.X, state.lastSnap.Boss.Z
	}
	hx, hy, hz, _ := state.localHeroPos()
	state.renderer.particles.UpdateBossAndTelegraph(protocol.ZoneDungeon, 0, protocol.BossSnapshot{
		HP: 500, MaxHP: 1000, X: bossX, Z: bossZ,
		CastName:      "Abyssal Maelstrom",
		Flags:         protocol.BossFlagInterruptible | protocol.BossFlagShielded,
		TelegraphKind: protocol.TelegraphAvoid, TelegraphX: hx, TelegraphZ: hz - 1.5, TelegraphRadius: 3.4, TelegraphProgress: 0.8,
	})
	state.renderer.particles.SpawnCombatEvent(protocol.CombatEvent{
		Kind: protocol.EventSkillBurst, FromX: hx, FromZ: hz, ToX: bossX, ToZ: bossZ, Label: "Astral Nova",
	})
	state.renderer.particles.SpawnCombatEvent(protocol.CombatEvent{
		Kind: protocol.EventStackResolve, ToX: hx + 1.8, ToZ: hz - 1.0, Label: "Tidal Stack",
	})
	state.renderer.particles.SpawnMonsterDeathBurst(math3d.Vec3{X: hx - 2.0, Y: 1.0, Z: hz - 1.5}, protocol.ElementEmber)
	state.renderer.particles.SpawnCombatEvent(protocol.CombatEvent{
		Kind: protocol.EventHeal, ToX: hx, ToZ: hz, Label: "Sanctuary",
	})
	stepFrames(4)
	savePNG("05_dungeon_boss_telegraph_combat")

	// 6. Boss Victory Celebration Fireworks!
	state.renderer.particles.SpawnVictoryFireworks(bossX, bossZ, hx, hy, hz)
	stepFrames(5)
	savePNG("06_dungeon_victory_fireworks")
}

func TestCaptureCombatSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_COMBAT_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_COMBAT_AUDIT_DIR to capture live combat system visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "combat-audit-room",
			name:          "星澜",
			classIdx:      0, // Vanguard Tank
			fillBots:      true,
			startInHub:    false, // Start directly in Dungeon combat!
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(14 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.lastSnap.Zone == protocol.ZoneDungeon && state.lastSnap.Boss.MaxHP > 0
	}, "initial Dungeon combat state")

	// Cast Taunt Roar (slot 2 -> BuffTauntFixate + 100% aggro) + Aegis Ward (slot 3 -> Absorb Shield bar) + Gale Shatter (slot 5 -> Sunder Armor + CD).
	app.Press("id:skill-btn-2")
	stepFrames(4)
	app.Press("id:skill-btn-3")
	stepFrames(4)
	app.Press("id:skill-btn-5")
	stepFrames(18)
	savePNG("01_combat_hud_shield_threat_debuffs")

	// Open Combat Meter (P) by clicking the Dungeon mini meter card -> DPS / Crit% tab.
	app.Press("id:raid-inline-meter")
	stepFrames(6)
	savePNG("02_combat_meter_dps_crit")

	// Switch Combat Meter to Threat tab showing real threat values & %!
	app.Press("id:meter-tab-2")
	stepFrames(4)
	savePNG("03_combat_meter_threat")
}

func TestCaptureEquipmentSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_EQUIP_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_EQUIP_AUDIT_DIR to capture live equipment system visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "equip-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(14 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil
	}, "initial hub profile sync")

	// Claim daily friend gifts once via real authoritative command so we have Gold + Aether Shards for Enhance + Enchant.
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActGiftAll})
	stepFrames(6)

	// Open Character Window -> Forge tab (5).
	app.Press("id:dock-char")
	stepFrames(4)
	app.Press("id:char-tab-5")
	stepFrames(4)

	// Enhance Main Hand weapon (+1) & Enchant with 星穹裂隙 (ID 3) on Sub-tab 0 (强化附魔).
	app.Press("id:forge-enhance-btn")
	stepFrames(4)
	app.Press("id:forge-enchant-3")
	stepFrames(8)
	savePNG("01_equip_forge_enhance_enchant")

	// Switch to Sub-tab 1 (宝石镶嵌), socket 赤炎红宝石 (ID 1) on Weapon, and Topaz (ID 4) on Head (slot 3)!
	app.Press("id:forge-subtab-1")
	stepFrames(4)
	app.Press("id:forge-gem-1")
	stepFrames(6)
	app.Press("id:char-equip-3")
	stepFrames(4)
	app.Press("id:forge-gem-4")
	stepFrames(8)
	savePNG("02_equip_forge_gems_and_set_tooltip")

	// Switch to Sub-tab 2 (套装) showing all 5 Equipment Sets & active 2pc/4pc thresholds!
	app.Press("id:forge-subtab-2")
	stepFrames(8)
	savePNG("03_equip_forge_sets_catalog")

	// Switch to Attributes tab (1) showing authoritative Crit%, CDR%, Reaction%, Active Sets!
	app.Press("id:char-tab-1")
	stepFrames(8)
	savePNG("04_equip_attributes_and_badges")
}

func TestCaptureItemSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_ITEM_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_ITEM_AUDIT_DIR to capture live item system visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "item-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(14 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil
	}, "initial hub profile sync")

	// Unequip starter Head (slot 3) so a Soulbound gear item enters Bag with the top-left 绑 badge!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 3})
	stepFrames(6)

	// Open Bag (B), split stack at bag-slot-0 (health-potion x2 -> x1 + x1), and select the Soulbound gear slot!
	app.Press("id:dock-bag")
	stepFrames(4)
	app.Press("id:bag-slot-0")
	stepFrames(4)
	app.Press("id:bag-act-split")
	stepFrames(6)

	// Find the unequipped Soulbound helm slot and select it to display its bind status & action pills.
	helmSlot := -1
	for i, bi := range state.bagBySlot {
		if bi.ItemID == "starlight-helm" {
			helmSlot = i
			break
		}
	}
	if helmSlot >= 0 {
		app.Press(fmt.Sprintf("id:bag-slot-%d", helmSlot))
		stepFrames(6)
	}
	savePNG("01_item_bag_split_bind_filters")

	// One-click deposit materials/gems to Warehouse, switch to Warehouse tab (2), deposit 100G into Gold Vault, and select bank-slot-0!
	app.Press("id:bag-deposit-mats")
	stepFrames(6)
	app.Press("id:bag-tab-bank")
	stepFrames(4)
	app.Press("id:bank-deposit-gold")
	stepFrames(6)
	app.Press("id:bank-slot-0")
	stepFrames(8)
	savePNG("02_item_warehouse_vault_and_gems")

	// Switch back to Bag, filter to Consumables (bag-filter-2), and use scroll-haste so BuffScrollHaste pops up live!
	app.Press("id:bag-tab-grid")
	stepFrames(4)
	app.Press("id:bag-filter-2")
	stepFrames(4)
	hasteSlot := -1
	for i, bi := range state.bagBySlot {
		if bi.ItemID == "scroll-haste" {
			hasteSlot = i
			break
		}
	}
	if hasteSlot >= 0 {
		app.Press(fmt.Sprintf("id:bag-slot-%d", hasteSlot))
		stepFrames(4)
		app.Press("id:bag-act-use")
		stepFrames(8)
	}
	savePNG("03_item_consumables_filter_and_haste_buff")

	// Clear filter, deposit the soulbound helm to Warehouse, switch to Bank to verify 绑 badge persisted in Bank!
	app.Press("id:bag-filter-0")
	stepFrames(4)
	if helmSlot >= 0 {
		app.Press(fmt.Sprintf("id:bag-slot-%d", helmSlot))
		stepFrames(4)
		app.Press("id:bag-act-deposit")
		stepFrames(6)
	}
	app.Press("id:bag-tab-bank")
	stepFrames(4)
	app.Press("id:bank-sort")
	stepFrames(8)
	savePNG("04_item_warehouse_sorted_with_bound_gear")
}

func TestCaptureMovementSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_MOVE_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_MOVE_AUDIT_DIR to capture live movement system visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "move-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(14 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil
	}, "initial hub sync")

	// 1. Show the quick travel menu with both the original hubs and the scenic districts.
	app.Press("id:move-toggle-walk")
	stepFrames(4)
	app.Press("id:move-open-teleport")
	stepFrames(6)
	savePNG("01_move_hud_and_teleport_popover")

	// 2. Fast-Travel straight to Emerald Pond (翡翠湖泳滩) -> live Swimming pose, water ripples & splash particles!
	app.Press("id:teleport-ft-1")
	stepFrames(14)
	savePNG("02_move_swimming_emerald_lake")

	// 3. Toggle Free 3D Wing Flight (飞行 G) -> soaring above lake with luminous wings & wind motes!
	app.Press("id:move-toggle-fly")
	stepFrames(12)
	savePNG("03_move_free_flight_wings")

	// 4. Teleport back to Sanctuary Plaza + Summon Mount (圣殿战驹) -> mounted locomotion capsule!
	app.Press("id:move-open-teleport")
	stepFrames(4)
	app.Press("id:teleport-ft-0")
	stepFrames(10)
	app.Press("id:hud-mount-btn")
	stepFrames(12)
	savePNG("04_move_teleport_sanctuary_and_mount")
}

func TestCaptureNPCSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_NPC_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_NPC_AUDIT_DIR to capture live NPC system visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "npc-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		for range n {
			app.Advance(time.Second / 30)
			time.Sleep(14 * time.Millisecond)
		}
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && len(state.lastSnap.NPCs) >= 6
	}, "initial hub + 6 living NPCs sync")

	// 1. Let Sanctuary Patrol Guard start patrolling & capture living plaza with ClassTrainer + Guard!
	stepFrames(12)
	savePNG("01_npc_hub_trainer_and_patrol_guard")

	// 2. Talk to ClassTrainer via E / Yarn dialogue -> advance line to display dynamic NPC card + choices!
	app.KeyDown("e")
	stepFrames(1)
	app.KeyUp("e")
	stepFrames(2)
	if app.Exists("id:dialogue-continue") {
		app.Press("id:dialogue-continue")
		stepFrames(2)
	}
	savePNG("02_npc_trainer_dialogue")

	// 3. Choose option 0 (<<open_trainer>>) -> capture warm-cream Trainer Panel (Skill Training + Spec/Blessing)!
	app.Press("id:dialogue-choice-0")
	stepFrames(2)
	savePNG("03_npc_trainer_skills_panel")
	app.Press("id:trainer-tab-2")
	stepFrames(2)
	app.Press("id:trainer-grant-blessing")
	stepFrames(3)
	savePNG("04_npc_trainer_spec_and_blessing")
}

// TestCaptureNPCShopAndMonsterAIAudit captures the Merchant Shop (Buy/Sell/Buyback)
// and Overworld Monster AI (Patrol/Aggro/Cast Telegraph) in a separate Metal session
// to stay below the frame fence issue tracked in https://github.com/nsgo-dev/nsgo/issues/3773.
func TestCaptureNPCShopAndMonsterAIAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_NPC_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_NPC_AUDIT_DIR to capture live NPC Shop & Monster AI visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var (
		state   *clientApp
		uiScope *core.Scope
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		uiScope = cx
		state, node = newApp(cx, appOptions{
			room:          "npc-shop-ai-audit",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil
	}, "initial hub sync")
	stepFrames(6)

	// 1. Open Merchant Shop -> buy potion, sell a bag item, and capture Buy & Buyback views!
	postUI(func() {
		state.shopTab.Set(0)
		state.shopSubMode.Set(0)
		state.shopOpen.Set(true)
	})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdBuyItem, Arg: 0})
	stepFrames(12)
	savePNG("05_npc_shop_buy_catalog")

	var firstSlot uint8
	var hasSlot bool
	postUI(func() {
		if prof := state.profileSig.Get(); prof != nil && len(prof.Bag) > 0 {
			firstSlot = prof.Bag[0].Slot
			hasSlot = true
		}
	})
	if hasSlot {
		_ = state.session.SendCommand(protocol.Command{
			Kind: protocol.CmdShopAction,
			Arg:  protocol.ShopActSellSlotBase + firstSlot,
		})
		stepFrames(12)
	}
	postUI(func() { state.shopSubMode.Set(2) })
	stepFrames(8)
	savePNG("06_npc_shop_buyback")
	postUI(func() { state.shopOpen.Set(false) })
	stepFrames(6)

	// 2. Run East out of Sanctuary Town to engage wild monsters and capture Monster AI!
	app.KeyDown("d")
	for range 90 {
		app.Advance(time.Second / 30)
		time.Sleep(12 * time.Millisecond)
		if state.hasSnap && len(state.lastSnap.Players) > 0 && state.lastSnap.Players[0].X >= 18.5 {
			break
		}
	}
	app.KeyUp("d")
	for range 45 {
		app.Advance(time.Second / 30)
		time.Sleep(12 * time.Millisecond)
		casting := false
		for _, ad := range state.lastSnap.Adds {
			if ad.AIState == protocol.MobAICast {
				casting = true
				break
			}
		}
		if casting {
			break
		}
	}
	savePNG("07_npc_wild_monster_ai_combat")
}

// TestCaptureQuestSystemAudit captures real macOS Metal screenshots of the
// complete 5-tier Quest System (Live HUD Tracker, Side Quests with ReadyClaim,
// Daily Commissions with Milestone Chest, and World Quests with Fast-Travel).
func TestCaptureQuestSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_QUEST_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_QUEST_AUDIT_DIR to capture live Quest System visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	var (
		state   *clientApp
		uiScope *core.Scope
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		uiScope = cx
		state, node = newApp(cx, appOptions{
			room:          "quest-system-audit",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		p := state.profileSig.Get()
		return state.hasSnap && state.hasLastProfile && state.session != nil && p != nil && len(p.Quests) == 24
	}, "initial hub + 24 quests sync")

	// Accept and complete side-trainer-visit (Talk ClassTrainer + Trainer Blessing) so
	// both the live HUD Tracker and the Side Quest tab showcase live ReadyClaim state!
	sideIdx := -1
	for i, q := range state.bundle.Quests.Quests {
		if q.ID == "side-trainer-visit" {
			sideIdx = i
			break
		}
	}
	if sideIdx >= 0 {
		_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptBase + uint8(sideIdx)})
		_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActTalkNPCBase + 4})
		_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActGrantBlessing})
	}
	waitFor(func() bool {
		qv, ok := findQuestViewByID(state.profileSig.Get(), "side-trainer-visit", "")
		return ok && qv.State == protocol.QuestStateReadyClaim
	}, "side-trainer-visit ReadyClaim sync")
	stepFrames(6)

	// 1. Live HUD Quest Tracker showing Main Story + ReadyClaim Side + Active Daily!
	savePNG("01_quest_hud_live_tracker")

	// Accept all Daily & World quests before opening the scrolled modal so all
	// active Track/Abandon/Fast-Travel controls are live on screen!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllDaily})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllWorld})
	waitFor(func() bool {
		_, _, dAct, _ := questCategoryStats(state.profileSig.Get(), data.QuestCatDaily)
		_, _, wAct, _ := questCategoryStats(state.profileSig.Get(), data.QuestCatWorld)
		return dAct == 4 && wAct == 3
	}, "accepting all Daily & World quests")

	// 2. Quest Log — Side Quests tab (cat 2) with ReadyClaim golden card & Accept buttons.
	postUI(func() {
		state.questTab.Set(0)
		state.questCatFilter.Set(2)
		state.questOpen.Set(true)
	})
	stepFrames(8)
	savePNG("02_quest_log_side_ready_claim")

	// 3. Quest Log — Daily Commissions tab (cat 3) with all 4 accepted & milestone chest bar.
	postUI(func() { state.questCatFilter.Set(3) })
	stepFrames(8)
	savePNG("03_quest_log_daily_commissions")

	// 4. Quest Log — World Quests tab (cat 5) with all 3 accepted & Fast-Travel buttons.
	postUI(func() { state.questCatFilter.Set(5) })
	stepFrames(8)
	savePNG("04_quest_log_world_bounties")
}

// TestCaptureInstanceSystemAudit captures real macOS Metal screenshots of the
// complete Instance System: 5-Player Dungeons with 4 Difficulties & M+ Keystones/Affixes,
// 10-Player Raid ("星穹深渊圣殿") 3-Boss Hub, Weekly Lockout/Progress Matrix,
// and live 10-Player Raid 3D Combat with Boss Mechanics & 2-Group Raid Frames.
func TestCaptureInstanceSystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_INSTANCE_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_INSTANCE_AUDIT_DIR to capture live Instance System visual audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	saveDir := t.TempDir()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, _ := localProgressionStore(nil, appOptions{saveDir: saveDir})
	prof, err := progression.NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	// Seed realistic mid-week clears so Progress Matrix & Raid Lockout cards display rich live data.
	prof.GrantKeystone(10, 1)
	prof.SetKeystoneLevel(9)
	prof.RecordInstanceClear(bundle.EncounterByIndex(0), data.DiffNormal, 0, 46)
	prof.RecordInstanceClear(bundle.EncounterByIndex(0), data.DiffAscent, 9, 98)
	prof.RecordInstanceClear(bundle.EncounterByIndex(1), data.DiffHeroic, 0, 62)
	prof.RecordInstanceClear(bundle.EncounterByIndex(3), data.DiffNormal, 0, 84) // Raid Boss 1/3 defeated!
	if err := store.Save(prof.Snapshot()); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	if closer, ok := store.(interface{ Close() error }); ok {
		_ = closer.Close()
	}

	var (
		state   *clientApp
		uiScope *core.Scope
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		uiScope = cx
		state, node = newApp(cx, appOptions{
			room:       "instance-system-audit",
			name:       "星澜",
			classIdx:   0,
			fillBots:   true,
			startInHub: true,
			saveDir:    saveDir,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		p := state.profileSig.Get()
		return state.hasSnap && state.hasLastProfile && state.session != nil && p != nil && p.InstanceProgress != nil
	}, "initial hub + InstanceProgress sync")

	// 1. Instance Hub Tab 0 (五人地下城): Wing 1 selected at Mythic Ascent (+9 with all 3 affixes!).
	postUI(func() {
		state.lfgTab.Set(0)
		state.lfgSelected.Set(1)
		state.lfgDifficulty.Set(data.DiffAscent)
		state.lfgKeyLevel.Set(9)
		state.lfgOpen.Set(true)
	})
	stepFrames(8)
	savePNG("01_instance_hub_5p_mplus")

	// 2. Instance Hub Tab 1 (团队副本): 10-player Raid "星穹深渊圣殿" with Boss 1/3 defeated & mechanic tags.
	postUI(func() {
		state.lfgDifficulty.Set(data.DiffNormal)
		state.lfgTab.Set(1)
	})
	stepFrames(8)
	savePNG("02_instance_hub_10p_raid")

	// 3. Instance Hub Tab 3 (副本进度): Weekly Raid Lockout, Dungeon Vault, and 4-difficulty Matrix.
	postUI(func() { state.lfgTab.Set(3) })
	stepFrames(8)
	savePNG("03_instance_hub_progress_lockout")

	// 4. Enter 10-Player Raid Boss 2 ("霜焰双子") live in 3D Metal and capture 10-man Raid combat + Boss bar!
	postUI(func() { state.lfgOpen.Set(false) })
	_ = state.session.SendCommand(protocol.Command{
		Kind: protocol.CmdInstanceAction,
		Arg:  protocol.InstanceActEnterRaidBase + 1*4 + data.DiffHeroic,
	})
	waitFor(func() bool {
		vm := state.hud.Get()
		return vm.zone == protocol.ZoneDungeon && vm.isRaid && vm.raidBossIdx == 1 && len(vm.partyMembers) == 10
	}, "entering 10-player Raid Boss 2")
	// Step combat until Boss starts a real mechanic cast (Tank Buster / Void Bolt / Nova).
	for range 120 {
		app.Advance(time.Second / 30)
		time.Sleep(12 * time.Millisecond)
		if state.hud.Get().bossCast != "" {
			break
		}
	}
	state.camDist = 11.5
	state.camPitch = 0.34
	stepFrames(5)
	savePNG("04_live_10man_raid_combat")
}

// TestCaptureMatchmakingAudit captures 4 real macOS Metal screenshots of the
// Matchmaking System (Dungeon Finder, 10-Player Cross-Realm Raid Finder,
// 10-Player Ready Check, and Cross-Realm Premade Group Board + Party Roster).
//
// Run with:
//
//	AETHER_MATCHMAKING_AUDIT_DIR=/tmp/matchmaking_audit nsgo test -target macos -timeout 60s -v -run TestCaptureMatchmakingAudit ./apps/client
func TestCaptureMatchmakingAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_MATCHMAKING_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_MATCHMAKING_AUDIT_DIR to capture matchmaking visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "matchmaking-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && state.profileSig.Get() != nil
	}, "initial hub sync")

	// 1. Open Matchmaking Hub Tab 1 (团队查找器) & start 10-player Cross-Realm Raid Finder queue!
	postUI(func() {
		state.lfgTab.Set(1)
		state.lfgDifficulty.Set(data.DiffHeroic)
		state.lfgOpen.Set(true)
	})
	stepFrames(6)
	_ = state.session.SendCommand(protocol.Command{
		Kind: protocol.CmdQueueAction,
		Arg:  protocol.PackRaidQueueJoin(protocol.QueueRaidRandom, data.DiffHeroic, protocol.QueueRoleTank),
	})
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateSearching && q.IsRaid
	}, "10-player Raid Finder searching state")
	stepFrames(3)
	savePNG("01_raid_finder_searching")

	// 2. Wait for 10-player Cross-Realm Ready Check modal (2-column 10-man roster with realm tags)!
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateReady && q.IsRaid && len(q.Matched) == 9
	}, "10-player Raid Finder Ready Check")
	stepFrames(8)
	savePNG("02_raid_finder_ready_check_10man")

	// Decline Ready Check to inspect Cross-Realm Premade Board cleanly.
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActDecline})
	waitFor(func() bool { return state.activeQueue() == nil }, "queue cleared after decline")

	// 3. Switch to Tab 2 (跨服组队) showing all 6 Cross-Realm premade listings + Host controls!
	postUI(func() {
		state.xrealmCatFilter.Set(0)
		state.lfgTab.Set(2)
		state.lfgOpen.Set(true)
	})
	stepFrames(8)
	savePNG("03_cross_realm_premade_board")

	// 4. Join Cross-Realm 10-man Raid listing -> Cross-Realm Auto-Fill -> Publish Recruitment -> open Party modal!
	// Close lfg-modal first so waitFor's app.Advance pumps networking without core.Scroll mounted.
	postUI(func() { state.lfgOpen.Set(false) })
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActJoinXRealm0 + 4})
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && pv.IsRaid && pv.Realm == progression.AICompanionRealm
	}, "joining AI companion Heroic Raid premade squad")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActXRealmFill})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActToggleXList})
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && len(pv.Members) == 9 && pv.ListedCrossRealm
	}, "Cross-Realm 10-man squad filled & listed")
	postUI(func() {
		state.partyTab.Set(0)
		state.partyOpen.Set(true)
	})
	stepFrames(8)
	savePNG("04_cross_realm_party_active_hud")
}

// TestCaptureEconomyAudit captures 4 real macOS Metal screenshots of the
// Economy System (Auction House with live Bid/Buyout, Multi-Currency Ledger &
// Exchange, Two-Sided Player/Cross-Realm Trading, and Authoritative Mailbox
// with COD & Compose).
//
// Run with:
//
//	AETHER_ECONOMY_AUDIT_DIR=/tmp/economy_audit nsgo test -target macos -timeout 60s -v -run TestCaptureEconomyAudit ./apps/client
func TestCaptureEconomyAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_ECONOMY_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_ECONOMY_AUDIT_DIR to capture economy visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "economy-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && state.activeEconomy() != nil
	}, "initial hub + Economy sync")

	// Claim Mail 1 (+240G) & Deposit 100G to Bank vault before opening modals (no core.Scroll mounted yet).
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase + 1})
	waitFor(func() bool { return state.totalGold() >= 300 }, "claiming starter AH payout mail")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositGold100})
	// Place a real competitive bid on listing 3 (windwing-cloak) so "领先：星澜" displays in AH!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActBidBase + 3})
	waitFor(func() bool {
		ah := state.activeAuctions()
		return len(ah) > 3 && ah[3].HighestBidder == "星澜"
	}, "placing AH bid")

	// 1. Tab 0 (拍卖行): Real item icons, Cross-Realm sellers, live Bid & Buyout!
	postUI(func() {
		state.auctionTab.Set(0)
		state.auctionSubTab.Set(0)
		state.auctionCat.Set("全部")
		state.auctionOpen.Set(true)
	})
	stepFrames(8)
	savePNG("01_auction_house_browse_and_bid")

	// 2. Tab 1 (货币账本): 6 Currency Cards (Gold/BankGold/Crystals/Valor/Honor/Shards) + 5 Exchange offers!
	postUI(func() { state.auctionTab.Set(1) })
	stepFrames(8)
	savePNG("02_currency_ledger_and_exchange")

	// 3. Setup a live Two-Sided Cross-Realm Trade (close modal briefly for fast waitFor), then open Tab 2!
	postUI(func() { state.auctionOpen.Set(false) })
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActOpenPartnerBase + 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddGold50})
	if items := state.unboundBagItems(); len(items) > 0 {
		_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddBagSlotBase + items[0].Slot})
	}
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActLock})
	waitFor(func() bool {
		tr := state.activeTrade()
		return tr != nil && tr.MyLocked && tr.PartnerLocked
	}, "two-sided trade locked")
	postUI(func() {
		state.auctionTab.Set(2)
		state.auctionOpen.Set(true)
	})
	stepFrames(8)
	savePNG("03_player_trade_two_sided")

	// 4. Tab 3 (邮箱收发): Select the first unpaid COD letter (铁砧-风鸣群岛, 50G COD -> aether-shard x4) by its stable mail ID & capture!
	postUI(func() {
		if ec := state.activeEconomy(); ec != nil {
			for _, m := range ec.Mails {
				if mailNeedsCODPayment(m) {
					state.selectedMail.Set(int(m.ID))
					break
				}
			}
		}
		state.auctionTab.Set(3)
	})
	stepFrames(8)
	savePNG("04_mail_inbox_cod_and_compose")
}

// TestCaptureProfessionsAudit captures 4 real macOS Metal screenshots of the
// 6-Profession Workshop (Gathering 12 nodes, Blacksmithing, Engineering, Cooking).
//
// Run with:
//
//	AETHER_PROFESSIONS_AUDIT_DIR=/tmp/professions_audit nsgo test -target macos -timeout 60s -v -run TestCaptureProfessionsAudit ./apps/client
func TestCaptureProfessionsAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_PROFESSIONS_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_PROFESSIONS_AUDIT_DIR to capture professions visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "professions-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && state.activeProfessions() != nil
	}, "initial hub + Professions sync")

	// Teleport to the Sanctuary statue beside the Herb node (gathering is range-checked on the server), harvest it & train Blacksmithing to Lv.2 before opening modal.
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 1})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActTrainBase + data.ProfBlacksmithing})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraftBase + 12}) // Cook Seared Silverfish
	waitFor(func() bool {
		pv := state.activeProfessions()
		return pv != nil && pv.TotalGathered >= 1 && pv.Levels[data.ProfBlacksmithing] >= 2 && pv.TotalCrafted >= 1
	}, "pre-audit gather + train + craft")

	// 1. Tab 0 (野外采集): 12 Overworld Resource Nodes + 6 Custom Raw Material Icons Strip!
	postUI(func() {
		state.profTab.Set(0)
		state.profOpen.Set(true)
	})
	stepFrames(8)
	savePNG("01_professions_gathering_nodes")

	// 2. Tab 2 (锻造): Lv.2 Blacksmithing Mastery + 4 Weapon/Armor/Shard Recipes!
	postUI(func() { state.profTab.Set(int(data.ProfBlacksmithing)) })
	stepFrames(8)
	savePNG("02_professions_blacksmithing")

	// 3. Tab 3 (工程): Engineering Passive + 4 Scroll/Homestone/Trinket Recipes!
	postUI(func() { state.profTab.Set(int(data.ProfEngineering)) })
	stepFrames(8)
	savePNG("03_professions_engineering")

	// 4. Tab 4 (烹饪): Cooking Mastery + Custom Painted Silverfish/Roast/Starlight Feast Recipes!
	postUI(func() { state.profTab.Set(int(data.ProfCooking)) })
	stepFrames(8)
	savePNG("04_professions_cooking")
}

// TestCapturePetsAudit captures 4 real macOS Metal screenshots of the Pet & Summon
// System (3D live Battle Pet + Hunter Beast + 2 Combat Summons with plates & HUD bar,
// plus all 3 tabs of the Pet & Summon Center including a live Turn-Based Pet Duel).
//
// Run with:
//
//	AETHER_PET_AUDIT_DIR=/tmp/pets_audit nsgo test -target macos -timeout 60s -v -run TestCapturePetsAudit ./apps/client
func TestCapturePetsAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_PET_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_PET_AUDIT_DIR to capture pets visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "pets-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && state.activePetView() != nil
	}, "initial hub + PetSystemView sync")

	// Put Hunter Beast on Passive stance for the showcase photo so Frostfang Wolf poses cleanly beside the hero!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastStanceBase + protocol.BeastStancePassive})
	// Summon Battle Pet (#1 星光幼狐), Hunter Beast (#1 霜牙战狼), and 2 Combat Summons (星穹水元素 + 奥术机枪炮台)!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActSummonBattleBase + 1})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActSummonBeastBase + 1})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 1})
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.ActiveBattlePet == 1 && pv.ActiveBeast == 1 && state.hud.Get().activeSummonCount == 2
	}, "active Battle Pet + Hunter Beast + 2 Combat Summons")
	// Advance frames so overhead pet/beast/summon world nameplates project and paint cleanly.
	stepFrames(12)

	// 1. Live 3D World view: Hero + Anime Fox + Alpha Wolf + Crystal Elemental + Auto-Cannon Turret!
	savePNG("01_live_3d_pets_beast_and_summons")

	// 1b. Swap to Healing Totem + Shadow Valkyrie to verify those 3D models live too!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 2})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 3})
	waitFor(func() bool {
		summary := state.hud.Get().activeSummonSummary
		return strings.Contains(summary, "圣泉治疗图腾") && strings.Contains(summary, "暗影女武神")
	}, "swapping Combat Summons to Healing Totem + Shadow Valkyrie")
	for range 3 {
		app.Advance(time.Second / 30)
	}
	stepFrames(10)
	savePNG("01b_live_3d_totem_and_valkyrie")

	// Start a live Turn-Based Pet Duel vs 冰原雪兔 (#1) and execute Turn 1 before opening Tab 0!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelStartBase + 1})
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.Duel != nil
	}, "starting wild Pet Battle Duel vs 冰原雪兔")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelMoveBase + 1})
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.Duel != nil && pv.Duel.Turn >= 2
	}, "executing Pet Battle Turn 1")

	// 2. Tab 0 (战斗宠物): Live Turn-Based Duel Arena + All 6 Battle Pets with Painted Icons!
	postUI(func() {
		state.petTab.Set(0)
		state.petOpen.Set(true)
	})
	stepFrames(8)
	savePNG("02_pet_center_battle_pets_and_duel")

	// 3. Tab 1 (猎人战兽): Stance Toggles + Tactical Commands + All 4 Hunter Beasts!
	postUI(func() { state.petTab.Set(1) })
	stepFrames(8)
	savePNG("03_pet_center_hunter_beasts")

	// 4. Tab 2 (战斗召唤): Active 2/2 Summons Banner + Cooldowns + All 4 Combat Summons!
	postUI(func() { state.petTab.Set(2) })
	stepFrames(8)
	savePNG("04_pet_center_combat_summons")
}

func TestCaptureAchievementsAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_ACH_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_ACH_AUDIT_DIR to capture Achievement, Title, Exploration & Stats visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "ach-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && state.activeAchView() != nil
	}, "initial hub + AchievementSystemView sync")

	// Trigger real gameplay progression: 10-pull Wish, gather 4 Windrise nodes, craft 2 items, open 2 chests, equip Title #1!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSpendCrystals1600})
	for i := uint8(0); i < 4; i++ {
		_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + i})
	}
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraftBase + 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraftBase + 12})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdOpenChest, Arg: 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdOpenChest, Arg: 1})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdAchievementAction, Arg: protocol.AchActClaimBase + 6})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdAchievementAction, Arg: protocol.AchActEquipTitleBase + 1})

	waitFor(func() bool {
		ac := state.activeAchView()
		if ac == nil || ac.ActiveTitle != 1 || ac.Stats.TotalWishes < 10 {
			return false
		}
		for _, pl := range state.lastSnap.Players {
			if pl.PeerID == state.session.PeerID() && pl.TitleID == 1 {
				return true
			}
		}
		return false
	}, "equipping Title #1 and completing starter wishes/chests")
	for range 4 {
		app.Advance(time.Second / 30)
	}
	stepFrames(10)

	// 1. Live 3D World: Equipped Title overhead badge + HUD portrait title + HUD 成就 F5 pill!
	savePNG("01_live_3d_title_and_hud")

	// 2. Tab 0 (成就总览): Rank progress bar, category filter pills, ready/claimed/in-progress cards!
	postUI(func() {
		state.achTab.Set(0)
		state.achOpen.Set(true)
	})
	stepFrames(8)
	savePNG("02_ach_tab0_overview")

	// 3. Tab 1 (称号管理): Active Title banner + all 10 prestige Titles!
	postUI(func() { state.achTab.Set(1) })
	stepFrames(8)
	savePNG("03_ach_tab1_titles")

	// 4. Tab 2 (大陆探索): Real 4-Biome Continent Exploration & 50%/100% Milestone Claims!
	postUI(func() { state.achTab.Set(2) })
	stepFrames(8)
	savePNG("04_ach_tab2_exploration")

	// 5. Tab 3 (冒险统计): Persisted 2x2 Career Statistics Dashboard!
	postUI(func() { state.achTab.Set(3) })
	stepFrames(8)
	savePNG("05_ach_tab3_career_stats")
}

func TestCaptureEventsAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_EVENT_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_EVENT_AUDIT_DIR to capture Festival, World Event & Season Pass visual audit PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "events-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && state.activeEventView() != nil && state.hud.Get().weActive
	}, "initial Hub + EventSystemView + live World Event sync")

	// Trigger real Festival Day 1 check-in, Festival Blessing buff, Quest #0 claim, and teleport right to World Event #0 beacon!
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestCheckIn})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestBless})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestQuestClaimBase + 0})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActWETeleport})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActWEContribute})
	waitFor(func() bool {
		ev := state.activeEventView()
		vm := state.hud.Get()
		return ev != nil && ev.CheckInDays == 1 && vm.weProgress >= 1 && vm.weDist <= 10
	}, "teleporting to World Event #0 beacon & contributing")
	for range 4 {
		app.Advance(time.Second / 30)
	}
	stepFrames(10)

	// 1. Live 3D World Event Sky Beacon + Ritual Rings + Festival Blessing Buff + Minimap Marker + Right HUD Tracker!
	savePNG("01_live_3d_world_event_beacon_and_hud")

	// 2. Tab 0 (节日活动): Starfall Night banner, 7-day check-in, 4 Festival Quests & 4 Token Shop Cards!
	postUI(func() {
		state.eventTab.Set(0)
		state.eventOpen.Set(true)
	})
	stepFrames(8)
	savePNG("02_event_tab0_festival")

	// 3. Tab 1 (世界事件): Live Active World Event Tracker + All 3 Dynamic Overworld Events!
	postUI(func() { state.eventTab.Set(1) })
	stepFrames(8)
	savePNG("03_event_tab1_world_events")

	// 4. Tab 2 (赛季活动): S1 Season Rank Banner + 10-Tier Season Pass Grid + 4 Season Challenges!
	postUI(func() { state.eventTab.Set(2) })
	stepFrames(8)
	savePNG("04_event_tab2_season_pass")
}

func TestCaptureUISystemAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_UI_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_UI_AUDIT_DIR to capture UI System (Action Bar, Minimap, Character Panel, Addons, Keybinds) PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "ui-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil
	}, "initial Hub sync")

	// Enable ExtraBar, MiniDPS, and SysMonitor addons + switch Minimap to zoomed rotated mode for showcase!
	postUI(func() {
		state.setAddonEnabled(AddonExtraBar, true)
		state.setAddonEnabled(AddonMiniDPS, true)
		state.setAddonEnabled(AddonSysMonitor, true)
		state.minimapRotate.Set(true)
		state.saveGearPreset(0)
	})
	for range 4 {
		app.Advance(time.Second / 30)
	}
	stepFrames(10)

	// 1. Live HUD: ExtraBar 6-slot Secondary Bar + Page/Lock Dock + MiniDPS + SysMonitor + Upgraded Minimap Controls!
	savePNG("01_live_hud_addons_extrabar_minimap")

	// 2. UI Addon & Keybind Center Tab 0 (UI 插件管理)
	postUI(func() {
		state.addonTab.Set(0)
		state.addonOpen.Set(true)
	})
	stepFrames(8)
	savePNG("02_addon_manager_tab0_plugins")

	// 3. UI Addon & Keybind Center Tab 1 (交互式自定义快捷键)
	postUI(func() { state.addonTab.Set(1) })
	stepFrames(8)
	savePNG("03_addon_manager_tab1_keybinds")

	// 4. Upgraded Character Panel (Tab 1 = 属性: Combat Score + Gear Loadout Presets)
	postUI(func() {
		state.addonOpen.Set(false)
		state.charTab.Set(1)
		state.charOpen.Set(true)
	})
	stepFrames(10)
	savePNG("04_character_panel_loadouts")
}

func TestCaptureOpsAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_OPS_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_OPS_AUDIT_DIR to capture Live-Ops System (GM, Anti-Cheat, Reports, Bans, Mall, Announcements) PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "ops-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.liveOpsView() != nil
	}, "initial Hub + Ops sync")

	// Seed rich live state: GM +500 crystals, redeem gift code 0, trigger 1 anti-cheat probe, ban target 1, submit 1 report.
	postUI(func() {
		state.sendOpsCmd(protocol.OpsActGMCrystals500)
		state.sendOpsCmd(protocol.OpsActRedeemGiftBase + 0)
		state.sendOpsCmd(protocol.OpsActReportBase + 2*4 + 1)
		state.sendOpsCmd(protocol.OpsActGMSimulateCheat)
		state.sendOpsCmd(protocol.OpsActGMBanToggleBase + 1)
		state.sendOpsCmd(protocol.OpsActMallBuyPackBase + 0)
	})
	waitFor(func() bool {
		ops := state.liveOpsView()
		return ops != nil && ops.MallBoughtMask&1 != 0 && ops.AntiCheatScore > 0
	}, "seeded live-ops state")
	stepFrames(10)

	// 1. Live HUD with top-center Announcement Ticker & bottom "运营 F8" button
	savePNG("01_live_hud_announcement_ticker")

	// 2. Ops Center Tab 0: Announcements + Gift Codes
	postUI(func() {
		state.opsTab.Set(0)
		state.opsOpen.Set(true)
	})
	stepFrames(8)
	savePNG("02_ops_tab0_announce_gifts")

	// 3. Ops Center Tab 1: Player Reporting Form + Report Queue
	postUI(func() { state.opsTab.Set(1) })
	stepFrames(8)
	savePNG("03_ops_tab1_reports")

	// 4. Ops Center Tab 2: Anti-Cheat Security Shield + Ban/Mute Moderation
	postUI(func() { state.opsTab.Set(2) })
	stepFrames(8)
	savePNG("04_ops_tab2_anticheat_bans")

	// 5. Ops Center Tab 3: GM Console + Quick Broadcast + Report Review
	postUI(func() { state.opsTab.Set(3) })
	stepFrames(8)
	savePNG("05_ops_tab3_gm_console")

	// 6. Featured Crystal Mall Packs (Shop Tab 3)
	postUI(func() {
		state.opsOpen.Set(false)
		state.shopTab.Set(3)
		state.shopOpen.Set(true)
	})
	stepFrames(8)
	savePNG("06_shop_tab3_mall_packs")
}

func TestCaptureRealmAudit(t *testing.T) {
	outDir := os.Getenv("AETHER_REALM_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set AETHER_REALM_AUDIT_DIR to capture Realm Hall (PvP, Factions, Homestead, Leaderboards, Codex) PNGs")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var state *clientApp
	var uiScope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		uiScope = cx
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "realm-audit-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760))
	postUI := func(fn func()) {
		done := make(chan struct{})
		uiScope.Post(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 160 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	stepFrames := func(n int) {
		time.Sleep(time.Duration(n) * 45 * time.Millisecond)
	}
	savePNG := func(name string) {
		t.Helper()
		raw := app.CapturePNG()
		if len(raw) == 0 {
			t.Fatalf("CapturePNG %s returned empty bytes", name)
		}
		if err := os.WriteFile(filepath.Join(outDir, name+".png"), raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		t.Logf("captured %s.png", name)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.liveRealmView() != nil
	}, "initial Hub + Realm sync")

	// Seed active gameplay progression across all 5 systems for crisp showcase screenshots!
	postUI(func() {
		state.sendOpsCmd(protocol.OpsActGMGold500)
		// PvP results only come from real fights; queue for the 2v2 battleground so the PvP tab shows the live queue status.
		state.sendRealmCmd(protocol.RealmActBattleground)
		state.sendRealmCmd(protocol.RealmActFactionDonateBase + 0)
		state.sendRealmCmd(protocol.RealmActFactionDonateBase + 1)
		state.sendRealmCmd(protocol.RealmActFactionClaimBase + 0)
		state.sendRealmCmd(protocol.RealmActHomeBuildBase + 0)
		state.sendRealmCmd(protocol.RealmActHomeBuildBase + 3)
		state.sendRealmCmd(protocol.RealmActHomeHarvest)
		state.sendRealmCmd(protocol.RealmActHomeRestBuff)
		state.sendRealmCmd(protocol.RealmActCodexStudyBase + 0)
	})
	waitFor(func() bool {
		rm := state.liveRealmView()
		return rm != nil && rm.HomeFurniture[3] >= 1 && rm.CodexClaimedMask&1 != 0
	}, "seeded Realm Hall state")
	stepFrames(10)

	// 1. Tab 0: PvP Arena, Battleground, Duel & Honor Quartermaster
	postUI(func() {
		state.realmTab.Set(0)
		state.realmOpen.Set(true)
	})
	stepFrames(8)
	savePNG("01_realm_tab0_pvp")

	// 2. Tab 1: 4 Continent Factions & Reputation Rewards
	postUI(func() { state.realmTab.Set(1) })
	stepFrames(8)
	savePNG("02_realm_tab1_factions")

	// 3. Tab 2: Starlight Homestead (Estate, Facilities, Harvest & Rested Buff)
	postUI(func() { state.realmTab.Set(2) })
	stepFrames(8)
	savePNG("03_realm_tab2_homestead")

	// 4. Tab 3: Server Leaderboards (4 live boards + Weekly Claim)
	postUI(func() {
		state.realmLBTab.Set(1)
		state.realmTab.Set(3)
	})
	stepFrames(8)
	savePNG("04_realm_tab3_leaderboards")

	// 5. Tab 4: Bestiary Codex & World Encyclopedia
	postUI(func() { state.realmTab.Set(4) })
	stepFrames(8)
	savePNG("05_realm_tab4_codex")

	// 6. Character Panel Tab 2 (Live Faction Reputation Bars) + Live HUD Homestead Rested Buff
	postUI(func() {
		state.realmOpen.Set(false)
		state.charTab.Set(2)
		state.charOpen.Set(true)
	})
	stepFrames(10)
	savePNG("06_char_tab2_reputation_and_hud_buff")
}
