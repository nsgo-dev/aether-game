package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestMain preloads every zone download from resources/zones, so tests that draw the world or inspect lazy models see them as a player would after the downloads finish; the loader's own behavior is tested on fresh stores in scene_loader_test.go.
func TestMain(m *testing.M) {
	if err := preloadZoneAssetsFromDisk(zoneAssets); err != nil {
		panic(err)
	}
	nsgotest.Main(m)
}

func TestClientRunsEmbeddedAuthoritativeDungeonWithAITrinity(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "test-spire",
			name:          "Lumine",
			classIdx:      2, // Arcanist; server spawns Tank AI + Healer AI
			fillBots:      true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(900, 600), nsgotest.NoGPU())

	const step = time.Second / 30
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if snap, ok := state.session.Snapshot(); ok && snap.Tick >= 2 && len(snap.Players) == 3 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	snap, ok := state.session.Snapshot()
	if !ok || len(snap.Players) != 3 {
		t.Fatalf("expected 3-role trinity party (1 human + 2 AI): ok=%v players=%d", ok, len(snap.Players))
	}
	startHP := snap.Boss.HP

	// Cast slot 2 (Solar Burn, instant) and verify authoritative damage. The dungeon opens on its wing's first trash pack while the boss waits sealed, so the hit lands on the pack (or, past it, the boss).
	app.KeyDown("2")
	app.Advance(step)
	app.KeyUp("2")

	damaged := false
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if cur, ok := state.session.Snapshot(); ok && (cur.Boss.HP < startHP || packDamaged(cur)) {
			damaged = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !damaged {
		cur, _ := state.session.Snapshot()
		t.Fatalf("expected authoritative damage on the trash pack or boss during trinity combat: boss start=%d cur=%d adds=%+v", startHP, cur.Boss.HP, cur.Adds)
	}
}

func TestClientRenders3DToonTrinityScene(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "render-spire",
			name:          "Vanguard",
			classIdx:      0,
			fillBots:      true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(96, 60), nsgotest.ManualFrames())

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if snap, ok := state.session.Snapshot(); ok && len(snap.Players) == 3 && state.renderer.frames > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if !state.renderer.ready() || state.renderer.frames == 0 {
		t.Fatalf("toon renderer did not draw: ready=%v frames=%d status=%q",
			state.renderer.ready(), state.renderer.frames, state.gpuStatus.Get())
	}
	if status := state.gpuStatus.Get(); status != "" {
		t.Fatalf("unexpected GPU status error: %s", status)
	}

	img, err := app.GPUReadPixels("id:aether-gpu")
	if err != nil {
		t.Fatalf("GPUReadPixels: %v", err)
	}
	sr, sg, sb, _ := skyColor.Components()
	sky := [3]int{int(sr * 255), int(sg * 255), int(sb * 255)}
	nonSky := 0
	colors := make(map[[3]uint8]struct{})
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			colors[[3]uint8{c.R, c.G, c.B}] = struct{}{}
			dr := absInt(int(c.R) - sky[0])
			dg := absInt(int(c.G) - sky[1])
			db := absInt(int(c.B) - sky[2])
			if dr+dg+db > 24 {
				nonSky++
			}
		}
	}
	if nonSky == 0 || len(colors) < 10 {
		t.Fatalf("rendered toon trinity frame looks empty: nonSky=%d distinctColors=%d", nonSky, len(colors))
	}
}

func TestClientHubToDungeonAndProfileSync(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "hub-test",
			name:          "Aether",
			classIdx:      2,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	const step = time.Second / 30
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if snap, ok := state.session.Snapshot(); ok && snap.Zone == protocol.ZoneHub && len(snap.Players) == 1 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	snap, ok := state.session.Snapshot()
	if !ok || snap.Zone != protocol.ZoneHub {
		t.Fatalf("expected client to start in ZoneHub, got ok=%v zone=%d", ok, snap.Zone)
	}

	// Press H to travel from Hub into Spire Dungeon, then press B to open the graphical Bag/Equipment modal.
	app.KeyDown("h")
	app.Advance(step)
	app.KeyUp("h")
	app.KeyDown("b")
	app.Advance(step)
	app.KeyUp("b")

	entered := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		cur, ok := state.session.Snapshot()
		prof, hasProf := state.session.Profile()
		if ok && cur.Zone == protocol.ZoneDungeon && len(cur.Players) == 3 && hasProf && len(prof.Bag) > 0 {
			entered = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !entered {
		cur, _ := state.session.Snapshot()
		prof, _ := state.session.Profile()
		t.Fatalf("expected Hub->Dungeon transition with synced quest reward profile: zone=%d players=%d bag=%d",
			cur.Zone, len(cur.Players), len(prof.Bag))
	}

	// Verify combined All-in-One Bag modal, 48-slot grid, Forge tab, and native OnPan dragging!
	if app.Find("id:bag-modal") == nil || app.Find("id:bag-slot-0") == nil || app.Find("id:bag-slot-15") == nil {
		t.Fatal("expected combined bag modal with dense square slots")
	}
	bagStart := state.winStack.Offset("bag")
	if bagStart.X <= 50 {
		t.Fatalf("expected bag modal to default to right-docked offset, got %v", bagStart)
	}
	app.DragAt("id:bag-titlebar", core.Point{X: 80, Y: 10}, core.Point{X: -60, Y: -25})
	app.Advance(step)
	boff := state.winStack.Offset("bag")
	if dx, dy := boff.X-bagStart.X, boff.Y-bagStart.Y; dx < -65 || dx > -55 || dy < -30 || dy > -20 {
		t.Fatalf("expected 1:1 bag window drag delta of (-60,-25), got start=%v end=%v delta=(%.1f,%.1f)", bagStart, boff, dx, dy)
	}
	app.Press("id:bag-slot-0")
	app.Press("id:bag-tab-forge")
	if app.Find("id:forge-recipe-0") == nil || app.Find("id:forge-recipe-4") == nil {
		t.Fatal("expected 5 shard forge recipes in forge tab")
	}
	app.Press("id:bag-close")
	if state.bagOpen.Get() {
		t.Fatal("expected bag-close button to dismiss bag modal")
	}

	// Open Quest Log modal via dock button and confirm all 6 quests mount.
	app.Press("id:dock-quest")
	if app.Find("id:quest-modal") == nil || app.Find("id:quest-row-conquer-astral") == nil {
		t.Fatal("expected quest modal showing all 6 quests including Astral Citadel")
	}
	app.Press("id:quest-close")

	// Toggle interactive Full World Map via M key and verify Waypoint teleport button mounts.
	if app.Find("id:minimap-canvas") == nil {
		t.Fatal("expected real-time radar minimap canvas to mount")
	}
	app.KeyDown("m")
	app.Advance(step)
	app.KeyUp("m")
	if !state.worldMapOpen.Get() || app.Find("id:worldmap-modal") == nil || app.Find("id:worldmap-wp-0") == nil {
		t.Fatal("expected M key to open interactive Full World Map with waypoint buttons")
	}
	app.Press("id:worldmap-close")

	// Open Talent Tree via N key. A level-1 hero has earned no talent point yet (the first comes at talents.yaml points.firstPointLevel), so the server refuses the investment and the synced ranks stay at 0.
	app.KeyDown("n")
	app.Advance(step)
	app.KeyUp("n")
	if !state.talentOpen.Get() || app.Find("id:talent-modal") == nil {
		t.Fatal("expected N key to open class Talent Tree modal")
	}
	if prof, ok := state.session.Profile(); !ok || int(prof.Level) >= data.CoreLoop().Talents.FirstPointLevel || prof.TalentPoints != 0 {
		t.Fatalf("a new hero must start below the first talent point level with no points, got ok=%v level=%d points=%d", ok, prof.Level, prof.TalentPoints)
	}
	app.Press("id:talent-invest-0")
	for range 20 {
		app.Advance(step)
		time.Sleep(2 * time.Millisecond)
	}
	if prof, _ := state.session.Profile(); prof.TalentRanks[0] != 0 || prof.TalentPoints != 0 {
		t.Fatalf("a talent was learned without an earned point: ranks=%v points=%d", prof.TalentRanks, prof.TalentPoints)
	}
	app.Press("id:talent-close")

	// Open Merchant Shop via dock button: vendors trade only in person in Sanctuary Town, so a purchase from inside the dungeon is refused and costs nothing (TestNPCSystemDialogueTrainerShopAndPatrolUI buys next to the merchant).
	app.Press("id:dock-shop")
	if app.Find("id:shop-modal") == nil {
		t.Fatal("expected dock-shop to open Merchant Shop modal")
	}
	app.Press("id:shop-vendor-0")
	app.Press("id:shop-buy-0")
	refused := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if prof, ok := state.session.Profile(); ok && strings.Contains(prof.LastNotice, "附近没有商人") {
			refused = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if prof, _ := state.session.Profile(); !refused || prof.Gold != 100 {
		t.Fatalf("expected the dungeon purchase to be refused with 100G kept, got %dG notice %q", prof.Gold, prof.LastNotice)
	}
	app.Press("id:shop-close")

	// Open Combat DPS/HPS Meter via P key.
	app.KeyDown("p")
	app.Advance(step)
	app.KeyUp("p")
	if app.Find("id:meter-modal") == nil {
		t.Fatal("expected P key to open Combat DPS/HPS Meter modal")
	}
	app.Press("id:meter-close")

	// Trigger Yarn Spinner NPC Dialogue (Forgemaster) and choose "打开碎片锻造台" -> opens Forge tab!
	state.startNPCDialogue("Forgemaster")
	app.Advance(step)
	if app.Find("id:dialogue-modal") == nil {
		t.Fatal("expected Yarn Spinner dialogue modal to mount")
	}
	app.Press("id:dialogue-continue")
	app.Press("id:dialogue-choice-1")
	if !state.bagOpen.Get() || state.bagTab.Get() != 1 {
		t.Fatalf("expected Yarn <<open_forge>> command to open Forge tab: bagOpen=%v tab=%d", state.bagOpen.Get(), state.bagTab.Get())
	}
	app.Press("id:bag-close")

	// Cycle wings with J -> Wing 1 (Frostspire) -> Wing 2 (Astral Citadel).
	app.KeyDown("j")
	app.Advance(step)
	app.KeyUp("j")
	app.KeyDown("j")
	app.Advance(step)
	app.KeyUp("j")
	reachedAstral := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if cur, ok := state.session.Snapshot(); ok && cur.EncounterIndex == 2 && state.hud.Get().bossName == "星穹裁决者" {
			reachedAstral = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !reachedAstral {
		cur, _ := state.session.Snapshot()
		t.Fatalf("expected Wing 2 Astral Citadel (星穹裁决者), got wing=%d boss=%q", cur.EncounterIndex, state.hud.Get().bossName)
	}
}

func TestClientLobbyClassSelectChatRollAndCraft(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "lobby-test",
			name:          "Traveler",
			classIdx:      2,
			fillBots:      true,
			showLobby:     true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(960, 620), nsgotest.NoGPU())

	if !state.inLobby.Get() || state.session != nil {
		t.Fatal("expected app to start in lobby before connecting")
	}
	if app.Find("id:lobby-logo") == nil {
		t.Fatal("expected Aether vector SVG logo to be mounted in lobby")
	}
	if title := app.Find("id:lobby-title"); title == nil || title.Text != "以太之境" {
		t.Fatalf("expected Chinese lobby title 以太之境, got %+v", title)
	}

	// Pick Cleric (class 1) and click Enter Hub.
	app.Press("id:lobby-class-1")
	app.Press("id:lobby-enter-hub")

	const step = time.Second / 30
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if !state.inLobby.Get() && state.session != nil {
			if snap, ok := state.session.Snapshot(); ok && snap.Zone == protocol.ZoneHub && len(snap.Players) == 1 {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	if state.inLobby.Get() || state.session == nil {
		t.Fatal("expected lobby button to connect and dismiss lobby")
	}
	snap, ok := state.session.Snapshot()
	if !ok || snap.Zone != protocol.ZoneHub || snap.Players[0].Class != 1 {
		t.Fatalf("unexpected post-lobby state: ok=%v zone=%d players=%+v", ok, snap.Zone, snap.Players)
	}
	if state.hud.Get().className != "晨曦牧师" {
		t.Fatalf("expected localized Chinese class name 晨曦牧师, got %q", state.hud.Get().className)
	}

	// Open chat with Enter, submit /roll, and verify authoritative roll broadcast in HUD.
	app.KeyDown("enter")
	app.Advance(step)
	app.KeyUp("enter")
	if !state.chatOpen.Get() {
		t.Fatal("expected Enter key to open party chat input")
	}
	app.Type("id:chat-input", "/roll")
	app.Submit("id:chat-input")

	gotRoll := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if strings.Contains(state.hud.Get().chatLine, "掷出 ") && strings.Contains(state.hud.Get().chatLine, "（1-100）") {
			gotRoll = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !gotRoll {
		t.Fatalf("expected /roll system broadcast in chat HUD, got %q (log=%+v)", state.hud.Get().chatLine, state.session.ChatLog())
	}

	// Press the quick-forge key (9; K now only opens the professions panel) to trigger the shard craft command and verify the server responds with a profile notice.
	app.KeyDown("9")
	app.Advance(step)
	app.KeyUp("9")

	gotNotice := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if prof, ok := state.session.Profile(); ok && strings.Contains(protocol.RenderNotice(prof.LastNotice), "以太碎片") {
			gotNotice = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !gotNotice {
		prof, _ := state.session.Profile()
		t.Fatalf("expected craft feedback notice after the quick-forge key, got %q", prof.LastNotice)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestClientRenders3DSanctuaryHubWithPortalsAndNPCs(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "hub-render",
			name:          "旅行者",
			classIdx:      2,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(96, 60), nsgotest.ManualFrames())

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if snap, ok := state.session.Snapshot(); ok && snap.Zone == protocol.ZoneHub && state.renderer.frames > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !state.renderer.ready() || state.renderer.frames == 0 {
		t.Fatalf("hub renderer did not draw: ready=%v frames=%d status=%q",
			state.renderer.ready(), state.renderer.frames, state.gpuStatus.Get())
	}
	if status := state.gpuStatus.Get(); status != "" {
		t.Fatalf("unexpected Hub GPU status error: %s", status)
	}
	img, err := app.GPUReadPixels("id:aether-gpu")
	if err != nil {
		t.Fatalf("GPUReadPixels hub: %v", err)
	}
	colors := make(map[[3]uint8]struct{})
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			colors[[3]uint8{c.R, c.G, c.B}] = struct{}{}
		}
	}
	if len(colors) < 10 {
		t.Fatalf("rendered Sanctuary Hub frame looks empty: distinctColors=%d", len(colors))
	}
}

func TestEmbeddedKilnGLBModelsLoadCleanly(t *testing.T) {
	files := []string{
		"boss_colossus.glb",
		"boss_frost.glb",
		"boss_astral.glb",
		"slime.glb",
		"tree_canopy.glb",
		"glider.glb",
	}
	for _, f := range files {
		m, err := loadEmbeddedGLBMesh(f)
		if err != nil {
			t.Fatalf("loadEmbeddedGLBMesh(%s): %v", f, err)
		}
		if len(m.Positions) < 100 || len(m.Indices) < 300 || len(m.Normals) != len(m.Positions) || len(m.UVs) != len(m.Positions) {
			t.Fatalf("unexpected GLB mesh stats for %s: pos=%d idx=%d norm=%d uv=%d",
				f, len(m.Positions), len(m.Indices), len(m.Normals), len(m.UVs))
		}
	}
}

func TestEmbeddedPetGLBModelsLoadCleanly(t *testing.T) {
	petFiles := []string{
		"pet_fox.glb",
		"pet_owl.glb",
		"pet_cub.glb",
		"pet_dragon.glb",
		"pet_lotus.glb",
		"pet_wisp.glb",
		"beast_panther.glb",
		"summon_elemental.glb",
		"summon_turret.glb",
		"summon_totem.glb",
	}
	for _, f := range petFiles {
		raw, err := readModelAsset("pets/" + f)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", f, err)
		}
		doc, err := gltf.Load(raw, nil)
		if err != nil {
			t.Fatalf("gltf.Load(%s): %v", f, err)
		}
		totalPos := 0
		for _, m := range doc.Meshes {
			for _, prim := range m.Primitives {
				totalPos += len(prim.Positions)
			}
		}
		if totalPos < 300 {
			t.Fatalf("pet GLB %s has unexpectedly few vertices (%d)", f, totalPos)
		}
		for i := range doc.Images {
			img, err := doc.DecodeImage(i)
			if err != nil || img == nil || img.Bounds().Dx() < 64 {
				t.Fatalf("pet GLB %s image[%d] invalid: %v", f, i, err)
			}
		}
	}
}

func TestContactShadowFadesToTransparentEdges(t *testing.T) {
	img := texSoftShadow()
	n := img.Bounds().Dx()
	if n != img.Bounds().Dy() || n == 0 || img.NRGBAAt(n/2, n/2).A == 0 {
		t.Fatal("expected a square shadow with a visible core")
	}
	for y := range n {
		for x := range n / 2 {
			a := img.NRGBAAt(x, y).A
			if a != img.NRGBAAt(n-1-x, y).A || a != img.NRGBAAt(y, x).A {
				t.Fatalf("off-centre shadow at %d,%d", x, y)
			}
			if (x == 0 && a != 0) || a > img.NRGBAAt(x+1, y).A {
				t.Fatalf("shadow does not fade to zero at %d,%d", x, y)
			}
		}
	}
}

func TestEmbeddedArtAssetsAndIconsDecodeCleanly(t *testing.T) {
	artFiles := []string{
		"sky_windrise.jpg",
		"tex_grass.jpg",
		"tex_stone.jpg",
		"tex_timber.jpg",
		"tex_roof.jpg",
		"floor_plaza.jpg", "floor_frost.jpg", "floor_astral.jpg",
		"portrait_vanguard.jpg",
		"portrait_cleric.jpg",
		"portrait_arcanist.jpg",
		"portrait_vanguard_m.jpg",
		"portrait_cleric_m.jpg",
		"portrait_arcanist_m.jpg",
		"dungeon_0.jpg",
		"dungeon_1.jpg",
		"dungeon_2.jpg",
		"dungeon_3.jpg",
		"dungeon_4.jpg",
		"dungeon_5.jpg",
		"dungeon_6.jpg",
		"dungeon_7.jpg",
		"bag_pouch_0.jpg",
		"bag_pouch_1.jpg",
		"bag_pouch_2.jpg",
		"bag_pouch_3.jpg",
	}
	for _, f := range artFiles {
		img, err := decodeEmbeddedArtImage(f)
		if err != nil || img == nil || img.Bounds().Dx() < 64 || img.Bounds().Dy() < 64 {
			t.Fatalf("decodeEmbeddedArtImage(%s) failed: img=%v err=%v", f, img, err)
		}
	}
	for cls := uint8(0); cls < 3; cls++ {
		for gender := uint8(0); gender < 2; gender++ {
			src := classPortraitSourceForGender(cls, gender)
			if src.Pixels == nil || src.Pixels.Bounds().Dx() < 64 {
				t.Fatalf("classPortraitSourceForGender(%d, %d) returned invalid pixels", cls, gender)
			}
		}
	}
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	seenIcons := make(map[string]string, len(bundle.Items.Items()))
	for _, it := range bundle.Items.Items() {
		// Items without painted artwork get a procedural icon (icons_gen_test.go covers those).
		if fn, ok := itemIconFiles[it.ID]; ok {
			if prev, dup := seenIcons[fn]; dup {
				t.Fatalf("duplicate icon %q shared by %q and %q", fn, prev, it.ID)
			}
			seenIcons[fn] = it.ID
		}
		src := itemIconSource(it.ID)
		if src.Pixels == nil || src.Pixels.Bounds().Dx() < 64 || src.Pixels.Bounds().Dy() < 64 {
			t.Fatalf("itemIconSource(%s) returned invalid pixels", it.ID)
		}
	}
	for _, id := range []string{"zenith-blade", "health-potion", "mana-potion", "astral-shard"} {
		src := itemIconSource(id)
		if src.Pixels == nil || src.Pixels.Bounds().Dx() < 64 {
			t.Fatalf("itemIconSource(%s) returned invalid pixels", id)
		}
	}
	for cls := uint8(0); cls < 3; cls++ {
		for slot := range 6 {
			src := skillIconSource(cls, slot)
			if src.Pixels == nil || src.Pixels.Bounds().Dx() < 64 {
				t.Fatalf("skillIconSource(%d, %d) returned invalid pixels", cls, slot)
			}
		}
	}
}

func TestHUDMountsHeroPortraitAndPhaseBanner(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "portrait-hud",
			name:          "旅行者",
			classIdx:      0,
			fillBots:      true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if _, ok := state.session.Snapshot(); ok {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if app.Find("id:hud-hero-portrait") == nil {
		t.Fatalf("expected id:hud-hero-portrait to mount in HUD")
	}
	state.phaseBannerText = "阶段 2 · 苍穹星陨"
	state.phaseBannerUntil = time.Now().Add(2 * time.Second)
	for range 4 {
		app.Advance(time.Second / 30)
		time.Sleep(2 * time.Millisecond)
	}
	if app.Find("id:phase-banner") == nil {
		t.Fatalf("expected id:phase-banner to appear during active Boss phase announcement")
	}
}

func TestWorldMapZoomPinAndSkillBookModal(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "map-skill-ui",
			name:          "旅行者",
			classIdx:      2,
			fillBots:      true,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if _, ok := state.session.Snapshot(); ok {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	// Open the 640m x 640m Interactive Topographic World Map (M).
	app.KeyDown("m")
	app.Advance(time.Second / 30)
	app.KeyUp("m")
	app.Advance(time.Second / 30)
	if app.Find("id:worldmap-relief-img") == nil || app.Find("id:worldmap-progress") == nil {
		t.Fatalf("expected topographic world map relief image and progress panel to mount")
	}
	if len(continentMapSource().Data) < 8000 {
		t.Fatalf("expected rich baked 512x512 topographic continent PNG, got %d bytes", len(continentMapSource().Data))
	}
	for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
		if app.Find("id:worldmap-travel-"+spot.ID) == nil {
			t.Fatalf("missing map destination %s", spot.ID)
		}
	}
	// Test zooming & pin placement.
	app.Press("id:worldmap-zoom-in")
	app.Advance(time.Second / 30)
	if state.mapZoom.Get() <= 1.05 {
		t.Fatalf("expected worldmap-zoom-in to increase zoom > 1.0, got %.2f", state.mapZoom.Get())
	}
	state.handleWorldMapClick(320, 180)
	if !state.mapPinActive.Get() {
		t.Fatalf("expected clicking open terrain on world map to place a custom tracking pin")
	}

	// Open the 6-Slot Skill Book & Upgrade Panel (V).
	app.KeyDown("v")
	app.Advance(time.Second / 30)
	app.KeyUp("v")
	app.Advance(time.Second / 30)
	if app.Find("id:skill-modal") == nil || app.Find("id:skill-card-5") == nil || app.Find("id:skill-btn-6") == nil {
		t.Fatalf("expected 6-slot skill book modal and 6-slot action bar to mount cleanly")
	}
}

func waitApp(t *testing.T, app *nsgotest.App, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		app.Advance(time.Second / 30)
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDistrictMapTravel(t *testing.T) {
	var state *clientApp
	var ui *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ui = cx
		var node core.Node
		state, node = newApp(cx, appOptions{room: "district-travel", name: "旅行者", startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	wait := func(desc string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if ready() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	wait("initial snapshot", func() bool { return state.hasSnap && state.session != nil })
	for i := world.FirstDistrict; i < len(world.FastTravelSpots); i++ {
		spot := world.FastTravelSpots[i]
		app.KeyDown("m")
		app.Advance(time.Second / 30)
		app.KeyUp("m")
		wait("world map", func() bool { return app.Exists("id:worldmap-travel-" + spot.ID) })
		if i%2 == 0 {
			app.Press("id:worldmap-travel-" + spot.ID)
		} else {
			ui.Post(func() {
				sx, sy := state.worldToMapScreen(spot.X, spot.Z, worldMapViewportW, worldMapViewportH)
				state.handleWorldMapClick(sx, sy)
			})
		}
		wait(spot.Name, func() bool {
			if state.worldMapOpen.Get() {
				return false
			}
			for _, pl := range state.lastSnap.Players {
				if pl.PeerID == state.session.PeerID() && math.Hypot(float64(pl.X-spot.X), float64(pl.Z-spot.Z)) < .1 {
					return true
				}
			}
			return false
		})
	}
}

func TestLobbyGenderSelectionSyncsToServer(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "gender-room",
			name:          "伊斯特",
			classIdx:      0,
			gender:        0,
			fillBots:      false,
			showLobby:     true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	app.Advance(time.Second / 30)
	if app.Find("id:lobby-gender-0") == nil || app.Find("id:lobby-gender-1") == nil {
		t.Fatal("expected female and male gender selector buttons in Lobby")
	}
	app.Press("id:lobby-gender-1")
	app.Advance(time.Second / 30)
	if state.lobbyGender.Get() != protocol.GenderMale {
		t.Fatalf("expected lobbyGender == Male (1), got %d", state.lobbyGender.Get())
	}
	app.Press("id:lobby-enter-hub")
	deadline := time.Now().Add(3 * time.Second)
	syncedMale := false
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.session != nil {
			if snap, ok := state.session.Snapshot(); ok && len(snap.Players) > 0 && snap.Players[0].Gender == protocol.GenderMale {
				syncedMale = true
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !syncedMale {
		t.Fatal("expected authoritative server snapshot to reflect chosen Male gender (1)")
	}
}

func TestLobbyFaceCustomizationSyncsToServer(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "face-room",
			name:          "樱花骑士",
			classIdx:      0,
			gender:        0,
			fillBots:      false,
			showLobby:     true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	app.Advance(time.Second / 30)
	app.Press("id:lobby-customize-toggle")
	app.Advance(time.Second / 30)
	if app.Find("id:customize-panel") == nil || !state.lobbyCloseup.Get() {
		t.Fatal("expected customize-panel to open and switch Lobby camera to Face Close-Up")
	}

	// Pick High Ponytail (3), Sakura Pink hair (6), Amber Gold eyes (1), Starlight eye style (3), the 翡翠林语 outfit (catalog 3, unlocked by default), larger eyes (3). Creation offers only default-unlocked outfits, so the locked 星落礼服 (4) is not a swatch.
	if app.Exists("id:cust-outfit-4") {
		t.Fatal("character creation must not offer the locked 星落礼服 outfit")
	}
	app.Press("id:cust-hair-3")
	app.Press("id:cust-haircol-6")
	app.Press("id:cust-eyecol-1")
	app.Press("id:cust-eyestyle-3")
	app.Press("id:cust-outfit-3")
	app.Press("id:cust-eyesize-inc")
	app.Advance(time.Second / 30)

	want := protocol.Appearance{HairStyle: 3, HairColor: 6, EyeColor: 1, EyeStyle: 3, EyeSize: 3, SkinTone: 0, OutfitColor: 3, BodyScale: 2}
	if got := state.lobbyAppearance.Get(); got != want {
		t.Fatalf("lobbyAppearance = %+v, want %+v", got, want)
	}

	app.Press("id:lobby-enter-hub")
	deadline := time.Now().Add(3 * time.Second)
	synced := false
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.session != nil {
			if snap, ok := state.session.Snapshot(); ok && len(snap.Players) > 0 && snap.Players[0].Appearance == want {
				synced = true
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !synced {
		t.Fatal("expected authoritative server snapshot to reflect full customized Appearance")
	}
}

func TestLobbyCreateSaveAndAutoRestoreAcrossRestart(t *testing.T) {
	saveDir := t.TempDir()
	wantAp := protocol.Appearance{
		HairStyle: 2, HairColor: 4, EyeColor: 1, EyeStyle: 3,
		EyeSize: 3, SkinTone: 1, OutfitColor: 3, BodyScale: 3,
	}

	// Session 1: customize character in Lobby and click Save Character.
	var s1 *clientApp
	app1 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		s1, node = newApp(cx, appOptions{
			room:          "persist-room",
			name:          "旅行者",
			classIdx:      2,
			gender:        0,
			fillBots:      false,
			showLobby:     true,
			ephemeralSave: false,
			saveDir:       saveDir,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	app1.Advance(time.Second / 30)
	// Empty saveDir must start in Character Creation screen (not Character Select).
	if app1.Find("id:lobby-create-panel") == nil || len(app1.Query("id:lobby-select-panel")) != 0 {
		t.Fatal("expected empty saveDir to open Character Creation screen only")
	}
	s1.lobbyName.Set("星落剑士")
	app1.Press("id:lobby-class-0")
	app1.Press("id:lobby-gender-1")
	s1.lobbyAppearance.Set(wantAp)
	app1.Press("id:lobby-save-char")
	app1.Advance(time.Second / 30)

	// Saving transitions cleanly into Character Select screen (creation controls hidden).
	if app1.Find("id:lobby-select-panel") == nil || len(app1.Query("id:lobby-create-panel")) != 0 {
		t.Fatal("expected saving character to switch to Character Select screen without creation UI")
	}
	if app1.Find("id:lobby-saved-0") == nil {
		t.Fatal("expected saved character row id:lobby-saved-0 in Character Select screen")
	}
	if len(app1.Query("id:lobby-class-0")) != 0 || len(app1.Query("id:lobby-gender-0")) != 0 {
		t.Fatal("creation controls must NOT be mounted in Character Select screen")
	}
	if _, err := os.Stat(filepath.Join(saveDir, "aether.db")); err != nil {
		t.Fatalf("expected SQLite database aether.db to be created in saveDir: %v", err)
	}

	// Session 2: restart fresh client pointing at the same saveDir -> opens straight into Character Select.
	var s2 *clientApp
	app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		s2, node = newApp(cx, appOptions{
			room:          "persist-room",
			name:          "旅行者",
			classIdx:      2,
			gender:        0,
			fillBots:      false,
			showLobby:     true,
			ephemeralSave: false,
			saveDir:       saveDir,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	app2.Advance(time.Second / 30)
	if app2.Find("id:lobby-select-panel") == nil || len(app2.Query("id:lobby-create-panel")) != 0 {
		t.Fatal("expected restart with saved characters to open Character Select screen only")
	}
	if s2.lobbyName.Get() != "星落剑士" || s2.lobbyClass.Get() != 0 || s2.lobbyGender.Get() != protocol.GenderMale || s2.lobbyAppearance.Get() != wantAp {
		t.Fatalf("auto-restore mismatch after restart: name=%q class=%d gender=%d ap=%+v",
			s2.lobbyName.Get(), s2.lobbyClass.Get(), s2.lobbyGender.Get(), s2.lobbyAppearance.Get())
	}

	// Click "+ 创建新角色" -> switches to Character Creation screen; "返回列表" returns to Character Select.
	app2.Press("id:lobby-new-char")
	app2.Advance(time.Second / 30)
	if app2.Find("id:lobby-create-panel") == nil || len(app2.Query("id:lobby-select-panel")) != 0 {
		t.Fatal("expected + 创建新角色 to switch to Character Creation screen")
	}
	app2.Press("id:lobby-back-select")
	app2.Advance(time.Second / 30)
	if app2.Find("id:lobby-select-panel") == nil || s2.lobbyName.Get() != "星落剑士" {
		t.Fatal("expected 返回列表 to return to Character Select with saved hero selected")
	}

	// Delete the last saved character -> DB is empty and Lobby transitions back to Character Creation. A single press only arms the delete.
	app2.Press("id:lobby-delete-char")
	app2.Advance(time.Second / 30)
	if len(s2.savedChars.Get().items) != 1 {
		t.Fatalf("a single 删除角色 press must not delete, got %d saved chars", len(s2.savedChars.Get().items))
	}
	if got := app2.Find("id:lobby-delete-char-label").Text; got != "再次点击确认删除「星落剑士」" {
		t.Fatalf("armed delete label = %q", got)
	}
	app2.Press("id:lobby-delete-char")
	app2.Advance(time.Second / 30)
	if len(s2.savedChars.Get().items) != 0 {
		t.Fatalf("expected 0 saved chars after delete, got %d", len(s2.savedChars.Get().items))
	}
	if app2.Find("id:lobby-create-panel") == nil {
		t.Fatal("expected deleting last character to switch back to Character Creation screen")
	}
}

func TestHUDDisplaysHPBarsXPBarTargetFrameAndMobPlates(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "hud-bars-room",
			name:          "冒险家",
			classIdx:      2,
			fillBots:      false,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	deadline := time.Now().Add(3 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.hasSnap && state.hud.Get().connected && state.hud.Get().selfMaxHP > 0 && state.hud.Get().targetName != "" {
			ready = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("expected Hub to connect with selfHP and auto-targeted nearby mob, got %+v", state.hud.Get())
	}

	playerFrame := app.Find("id:hud-player-frame")
	hpBar := app.Find("id:hud-hp-bar")
	hpFill := app.Find("id:hud-hp-fill")
	xpBar := app.Find("id:hud-xp-bar")
	xpText := app.Find("id:hud-xp-text")
	lvlBadge := app.Find("id:hud-level-badge")
	targetFrame := app.Find("id:target-unit-frame")
	targetHP := app.Find("id:target-hp-bar")

	if pfB := playerFrame.Bounds(); pfB.Origin.X > 60 || pfB.Origin.Y > 60 {
		t.Fatalf("expected Player Unit Frame docked at top-left, got %+v", pfB)
	}
	if hpBar.Bounds().Size.Width <= 0 || hpFill.Bounds().Size.Width <= 0 {
		t.Fatalf("expected non-zero player HP bar geometry: bar=%+v fill=%+v", hpBar.Bounds(), hpFill.Bounds())
	}
	if xpBar.Bounds().Size.Width <= 0 || !strings.Contains(xpText.Text, "经验") || lvlBadge.Text != "Lv.1" {
		t.Fatalf("expected persistent HUD XP bar & Lv.1 badge: xpBounds=%+v xpText=%q lvl=%q", xpBar.Bounds(), xpText.Text, lvlBadge.Text)
	}
	if targetFrame.Bounds().Size.Width <= 0 || targetHP.Bounds().Size.Width <= 0 {
		t.Fatalf("expected auto-targeted mob HP bar in Hub: frame=%+v hp=%+v", targetFrame.Bounds(), targetHP.Bounds())
	}

	// Verify Square Icon Action Bar + Potion Slots + Tabbed Chat Frame fit cleanly at 1120pt width.
	actionBar := app.Find("id:hud-action-bar")
	chatFrame := app.Find("id:chat-frame")
	if actionBar == nil || chatFrame == nil {
		t.Fatal("expected action bar and tabbed chat frame on HUD")
	}
	if ab := actionBar.Bounds(); ab.Size.Width <= 350 || ab.Origin.X+ab.Size.Width > 1120 {
		t.Fatalf("unexpected action bar bounds: %+v", ab)
	}
	if s1 := app.Find("id:skill-btn-1").Bounds(); s1.Size.Width != 46 || s1.Size.Height != 46 {
		t.Fatalf("expected 46x46 square skill slot, got %+v", s1)
	}
	if cf := chatFrame.Bounds(); cf.Size.Width != 276 || cf.Origin.X > 30 {
		t.Fatalf("expected 276pt bottom-left chat frame, got %+v", cf)
	}
	app.Press("id:chat-tab-2")
	app.Advance(time.Second / 30)
	if state.chatTab.Get() != 2 {
		t.Fatalf("expected clicking chat-tab-2 to switch to combat log tab, got %d", state.chatTab.Get())
	}
	app.Press("id:chat-tab-0")
	app.Advance(time.Second / 30)

	state.hoveredSkill.Set(0)
	app.Advance(time.Second / 30)
	if app.Find("id:skill-tooltip") == nil {
		t.Fatal("expected spell hover tooltip above action bar when hovering skill slot 1")
	}
	state.hoveredSkill.Set(-1)
	app.Advance(time.Second / 30)

	// Verify Bottom-Right Bag Bar & Icon Micro-Menu replace text buttons cleanly.
	microMenu := app.Find("id:hud-micro-menu")
	bagBar := app.Find("id:hud-bag-bar")
	if microMenu == nil || bagBar == nil {
		t.Fatal("expected bottom-right icon micro-menu and painted bag bar")
	}
	if mm := microMenu.Bounds(); mm.Origin.X+mm.Size.Width > 1120 || mm.Size.Width < 190 {
		t.Fatalf("unexpected micro-menu bounds: %+v", mm)
	}
	if db := app.Find("id:dock-bag").Bounds(); db.Size.Width != 36 || db.Size.Height != 36 {
		t.Fatalf("expected 36x36 square painted backpack button, got %+v", db)
	}
	if dc := app.Find("id:dock-char").Bounds(); dc.Size.Width != 36 || dc.Size.Height != 36 {
		t.Fatalf("expected 36x36 square portrait character micro-button, got %+v", dc)
	}
	state.hoveredDock.Set("角色信息 · 快捷键 C")
	app.Advance(time.Second / 30)
	if app.Find("id:dock-tooltip") == nil {
		t.Fatal("expected hover tooltip above micro-menu")
	}
	state.hoveredDock.Set("")
	app.Advance(time.Second / 30)

	plates := buildWorldPlates(state.lastSnap, state.session.PeerID(), state.terrain)
	hasTarget := false
	for _, pl := range plates {
		if pl.passive {
			t.Errorf("idle patrol visible in town: %q", pl.title)
		}
		if pl.targeted && pl.hpFrac > 0 {
			hasTarget = true
		}
	}
	if !hasTarget {
		t.Fatal("missing selected monster plate")
	}

	// Open 3-Column Paperdoll Character Window via C key (live 3D hero viewport + gear + stats + exterior tabs).
	app.KeyDown("c")
	app.Advance(time.Second / 30)
	app.KeyUp("c")
	app.Advance(time.Second / 30)
	if app.Find("id:character-modal") == nil || app.Find("id:char-3d-viewport") == nil || app.Find("id:char-3d-gpu") == nil {
		t.Fatal("expected 3-column Paperdoll Character Window with embedded 3D gpu.View")
	}
	if nameNode := app.Find("id:char-modal-name"); !strings.Contains(nameNode.Text, "冒险家") {
		t.Fatalf("unexpected character window title: %q", nameNode.Text)
	}
	if lvlNode := app.Find("id:char-modal-level"); !strings.Contains(lvlNode.Text, "Lv.1") {
		t.Fatalf("unexpected character window level: %q", lvlNode.Text)
	}
	if app.Find("id:char-equip-0") == nil || app.Find("id:char-equip-1") == nil || app.Find("id:char-equip-2") == nil {
		t.Fatal("expected full 18-slot paperdoll with mainhand, chest, and trinket visible by default")
	}
	// Verify artImageSource caches pre-decoded *image.RGBA pointers so NSGo
	// mounts icons synchronously with zero async JPEG decode or fade-in.
	srcA := artImageSource("gear_helm.jpg")
	srcB := artImageSource("gear_helm.jpg")
	if srcA.Pixels == nil || srcA.Pixels != srcB.Pixels {
		t.Fatal("expected artImageSource to return cached identical *image.RGBA pointer")
	}

	// Rebuild from the same session data without polling the live server. Force the minimap comparison on every pass, even when the throttle interval has not elapsed.
	state.lastMinimapPushAt = time.Time{}
	state.finishStep()
	profPtrBefore := state.profileSig.Get()
	minimapPtrBefore := state.minimap.Get()
	if profPtrBefore == nil || minimapPtrBefore == nil {
		t.Fatal("expected profile and minimap before checking idle updates")
	}
	for range 10 {
		state.lastMinimapPushAt = time.Time{}
		state.finishStep()
		if state.profileSig.Get() != profPtrBefore || state.minimap.Get() != minimapPtrBefore {
			t.Fatal("unchanged profile or minimap was republished during idle ticks")
		}
	}

	// Character Window should open left-docked (classic placement), then track 1:1 on drag.
	startOff := state.winStack.Offset("character")
	if startOff.X >= -50 {
		t.Fatalf("expected Character Window to default to left-docked offset, got startOff=%v", startOff)
	}
	app.DragAt("id:char-titlebar", core.Point{X: 60, Y: 20}, core.Point{X: 75, Y: 15})
	app.Advance(time.Second / 30)
	got := state.winStack.Offset("character")
	dx, dy := got.X-startOff.X, got.Y-startOff.Y
	if dx < 70 || dx > 80 || dy < 10 || dy > 20 {
		t.Fatalf("expected 1:1 titlebar OnPan drag delta of (+75,+15) without jump, got start=%v end=%v delta=(%.1f,%.1f)", startOff, got, dx, dy)
	}

	// Verify clicking any equipped paperdoll slot (e.g. Helm = slot 3) unequips it into Bag,
	// and equipping it from Bag puts it right back onto the Character Window!
	if state.profileSig.Get().Equipped[3] != "starlight-helm" {
		t.Fatalf("expected starter starlight-helm equipped in slot 3, got %q", state.profileSig.Get().Equipped[3])
	}
	// Hovering an equipped card displays the item tooltip right beside the cursor inside the window.
	app.Hover("id:char-equip-3")
	app.Advance(time.Second / 30)
	if !app.Exists("id:item-tooltip") {
		t.Fatalf("expected hovering char-equip-3 to show item-tooltip")
	}
	cardB := app.Find("id:char-equip-3").Bounds()
	tipB := app.Find("id:item-tooltip").Bounds()
	if tipB.Origin.X < cardB.Origin.X || tipB.Origin.X > cardB.Origin.X+cardB.Size.Width+32 ||
		tipB.Origin.Y < cardB.Origin.Y || tipB.Origin.Y > cardB.Origin.Y+cardB.Size.Height+32 {
		t.Fatalf("expected item-tooltip near cursor over char-equip-3: card=%+v tip=%+v", cardB, tipB)
	}
	if got := app.Find("id:item-tooltip-name").Text; !strings.Contains(got, "星辉樱缎发饰") {
		t.Fatalf("expected item-tooltip-name to contain 星辉樱缎发饰, got %q", got)
	}
	if got := app.Find("id:item-tooltip-hint").Text; !strings.Contains(got, "卸下") {
		t.Fatalf("expected item-tooltip-hint to mention unequip, got %q", got)
	}
	// Hovering a right-column card keeps the tooltip strictly inside the game viewport (flips left if needed).
	app.Hover("id:char-equip-10")
	app.Advance(time.Second / 30)
	rightTipB := app.Find("id:item-tooltip").Bounds()
	if rightTipB.Origin.X < 0 || rightTipB.Origin.X+rightTipB.Size.Width > windowWidth {
		t.Fatalf("expected right-column tooltip clamped inside viewport [0,%d], got %+v", int(windowWidth), rightTipB)
	}
	app.HoverOut()
	app.Advance(time.Second / 30)
	if app.Exists("id:item-tooltip") {
		t.Fatalf("expected HoverOut to hide item-tooltip")
	}
	hpBefore := state.profileSig.Get().BonusHP
	app.Press("id:char-equip-3")
	unequipped := false
	helmBagSlot := -1
	for range 60 {
		app.Advance(time.Second / 30)
		prof := state.profileSig.Get()
		if prof.Equipped[3] == "" {
			for _, bi := range prof.Bag {
				if bi.ItemID == "starlight-helm" {
					unequipped = true
					helmBagSlot = int(bi.Slot)
					break
				}
			}
			if unequipped {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !unequipped || helmBagSlot < 0 {
		t.Fatalf("expected pressing char-equip-3 to unequip starlight-helm into Bag, got equipped=%q", state.profileSig.Get().Equipped[3])
	}
	if state.profileSig.Get().BonusHP >= hpBefore {
		t.Fatalf("expected unequipping helm to reduce BonusHP: before=%d after=%d", hpBefore, state.profileSig.Get().BonusHP)
	}

	// Open Bag alongside Character Window: Bag rises to front; select helm in Bag and re-equip it!
	app.KeyDown("b")
	app.Advance(time.Second / 30)
	app.KeyUp("b")
	app.Advance(time.Second / 30)
	if !state.charOpen.Get() || !state.bagOpen.Get() || state.winStack.TopID() != "bag" {
		t.Fatalf("expected Bag open on top of Character Window: char=%v bag=%v top=%q", state.charOpen.Get(), state.bagOpen.Get(), state.winStack.TopID())
	}
	if state.renderer.sceneMode != sceneWorld {
		t.Fatalf("expected C/B floating windows to keep 3D world sceneMode=sceneWorld, got %v", state.renderer.sceneMode)
	}
	if !app.Exists("id:hud-player-frame") {
		t.Fatal("expected HUD player frame to remain visible while C and B floating windows are open")
	}
	if cb := app.Find("id:char-titlebar").Bounds(); cb.Size.Width >= windowWidth {
		t.Fatalf("expected Character Window to be a floating panel, not fullscreen: bounds=%+v", cb)
	}
	if bb := app.Find("id:bag-titlebar").Bounds(); bb.Size.Width >= windowWidth {
		t.Fatalf("expected Bag Window to be a floating panel, not fullscreen: bounds=%+v", bb)
	}
	if bagOff := state.winStack.Offset("bag"); bagOff.X <= 50 {
		t.Fatalf("expected Bag Window to default to right-docked offset, got off=%v", bagOff)
	}
	// Hover helm in Bag to inspect its tooltip, then double-click to re-equip it onto slot 3!
	helmSel := fmt.Sprintf("id:bag-slot-%d", helmBagSlot)
	app.Hover(helmSel)
	app.Advance(time.Second / 30)
	if !app.Exists("id:item-tooltip") {
		t.Fatalf("expected hovering %s in Bag to show item-tooltip", helmSel)
	}
	if got := app.Find("id:item-tooltip-name").Text; !strings.Contains(got, "星辉樱缎发饰") {
		t.Fatalf("expected Bag tooltip name to contain 星辉樱缎发饰, got %q", got)
	}
	if got := app.Find("id:item-tooltip-hint").Text; !strings.Contains(got, "双击穿戴") {
		t.Fatalf("expected Bag gear tooltip hint to mention 双击穿戴, got %q", got)
	}
	app.Press(helmSel)
	app.Press(helmSel)
	reEquipped := false
	for range 60 {
		app.Advance(time.Second / 30)
		if state.profileSig.Get().Equipped[3] == "starlight-helm" {
			reEquipped = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !reEquipped {
		t.Fatalf("expected double-clicking starlight-helm in Bag to restore slot 3, got %q", state.profileSig.Get().Equipped[3])
	}
	// Once the bag slot becomes empty after equipping, the tooltip auto-hides without stale text.
	if app.Exists("id:item-tooltip") {
		t.Fatalf("expected item-tooltip to hide once hovered bag slot becomes empty")
	}
	// Hovering & double-clicking a consumable potion in Bag (slot 0 = health-potion) shows tooltip & sends CmdUseBagSlot.
	app.Hover("id:bag-slot-0")
	app.Advance(time.Second / 30)
	if !app.Exists("id:item-tooltip") || !strings.Contains(app.Find("id:item-tooltip-name").Text, "生命药剂") {
		t.Fatalf("expected hovering bag-slot-0 to show 生命药剂 tooltip")
	}
	if got := app.Find("id:item-tooltip-hint").Text; !strings.Contains(got, "双击使用") {
		t.Fatalf("expected potion tooltip hint to mention 双击使用, got %q", got)
	}
	app.HoverOut()
	chatBeforeUse := state.localChatVer
	app.Press("id:bag-slot-0")
	app.Press("id:bag-slot-0")
	// A later profile in the same poll can have an empty LastNotice. Check the messages delivered to the player.
	waitApp(t, app, "potion feedback in system chat", func() bool {
		lines := state.localSysChat
		added := min(len(lines), int(state.localChatVer-chatBeforeUse))
		for _, line := range lines[len(lines)-added:] {
			if line.text == "生命值已满，无需使用" || line.text == "饮用了生命药剂" {
				return true
			}
		}
		return false
	})
	app.KeyDown("escape")
	app.Advance(time.Second / 30)
	app.KeyUp("escape")
	app.Advance(time.Second / 30)
	if state.bagOpen.Get() || !state.charOpen.Get() {
		t.Fatalf("expected Escape to close only topmost window (Bag) first: char=%v bag=%v", state.charOpen.Get(), state.bagOpen.Get())
	}

	// Drag center 3D model viewport horizontally via OnPan to rotate hero 360 degrees.
	yawBefore := state.charOrbitYaw
	app.DragAt("id:char-3d-viewport", core.Point{X: 160, Y: 180}, core.Point{X: 80, Y: 0})
	app.Advance(time.Second / 30)
	if state.charOrbitYaw == yawBefore {
		t.Fatalf("expected dragging char-3d-viewport to rotate hero yaw, stayed %.3f", state.charOrbitYaw)
	}

	// Test model rotation & zoom controls (< > - + o), Attributes tab (1), and Currency tab (3).
	app.Press("id:char-rot-right")
	app.Press("id:char-zoom-in")
	app.Press("id:char-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:char-stat-hp") == nil {
		t.Fatal("expected Attributes exterior tab to show live combat stats")
	}
	app.Press("id:char-tab-3")
	app.Advance(time.Second / 30)
	if app.Find("id:char-cur-gold") == nil {
		t.Fatal("expected Currency exterior tab to show gold and shards")
	}
	app.Press("id:character-close")
	app.Advance(time.Second / 30)
	if len(app.Query("id:character-modal")) != 0 {
		t.Fatal("expected character-close button to close Character Window")
	}

	// Clicking the bottom-HUD hero portrait also opens Character Window and remounts char-3d-gpu.
	app.Press("id:hud-portrait-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:character-modal") == nil || app.Find("id:char-3d-gpu") == nil {
		t.Fatal("expected clicking hero portrait to reopen Character Window with char-3d-gpu")
	}
}

func TestMovementStopsCleanlyOnReleaseAndChatTransition(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "MovementTester",
			room:          "move-test",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	// Wait until joined and snapshot received.
	for range 60 {
		app.Advance(time.Second / 30)
		if state.hasSnap && state.session != nil && state.session.PeerID() != 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !state.hasSnap {
		t.Fatal("expected initial snapshot before testing movement")
	}

	selfPos := func() (float32, float32) {
		pid := state.session.PeerID()
		for _, p := range state.lastSnap.Players {
			if p.PeerID == pid {
				return p.X, p.Z
			}
		}
		t.Fatal("authoritative snapshot missing the local player")
		return 0, 0
	}

	moveForward := func() {
		t.Helper()
		x0, z0 := selfPos()
		app.KeyDown("w")
		waitApp(t, app, "forward movement", func() bool {
			x, z := selfPos()
			return math.Hypot(float64(x-x0), float64(z-z0)) >= 0.25
		})
	}
	assertStopped := func(reason string) {
		t.Helper()
		// Wait for two authoritative ticks after sending zero input. Wall time alone cannot tell us whether the embedded server has stepped.
		settled := state.lastSnap.Tick + 2
		waitApp(t, app, reason+" stop snapshot", func() bool { return state.lastSnap.Tick >= settled })
		x0, z0 := selfPos()
		until := state.lastSnap.Tick + 4
		waitApp(t, app, reason+" idle snapshots", func() bool {
			x, z := selfPos()
			if math.Hypot(float64(x-x0), float64(z-z0)) > 0.05 {
				t.Fatalf("%s: moved from (%.2f,%.2f) to (%.2f,%.2f) after stopping", reason, x0, z0, x, z)
			}
			return state.lastSnap.Tick >= until
		})
	}

	moveForward()
	app.KeyUp("w")
	app.Advance(time.Second / 30)
	assertStopped("release W")

	moveForward()
	app.KeyDown("enter")
	app.Advance(time.Second / 30)
	app.KeyUp("enter")
	if !state.chatOpen.Get() {
		t.Fatal("expected Enter to open chat")
	}
	assertStopped("chat while holding W")
	app.KeyUp("w")
}

func TestViewFrustumCullingAccuracy(t *testing.T) {
	orbit := scene3d.NewOrbitController(math3d.Vec3{X: 0, Y: 1.4, Z: 0}, 12.0)
	orbit.SetAngles(0, 0.34)
	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, cameraFOV, 16.0/9.0, cameraNear, cameraFar)
	orbit.Apply(cam)
	f := extractFrustum(cam.ViewProj())

	if !f.intersectsSphere(0, 1.4, 0, 1.0) {
		t.Fatal("expected camera focus target to be inside frustum")
	}
	if !f.intersectsSphere(0, 0, -25, 2.0) {
		t.Fatal("expected point ahead of camera to be inside frustum")
	}
	if f.intersectsSphere(0, 0, 45, 2.0) {
		t.Fatal("expected point far behind camera to be culled")
	}
	if f.intersectsSphere(120, 0, 0, 2.0) {
		t.Fatal("expected point far outside right frustum plane to be culled")
	}
	if f.intersectsSphere(0, 0, -450, 2.0) {
		t.Fatal("expected point beyond far plane to be culled")
	}
}

func TestLocalTitleOpensRosterDirectly(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{showLobby: true, startAtLauncher: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())
	app.Press("id:launcher-start-btn")
	if state.entryStage.Get() != entryChars || !app.Exists("id:lobby-overlay") || state.remoteMode() {
		t.Fatal("local start must open the local roster without asking for a server")
	}
}

func TestEntryFlowLauncherLoginServersAndLoading(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:            "entry-flow-room",
			name:            "星澜",
			classIdx:        0,
			fillBots:        false,
			startInHub:      true,
			showLobby:       true,
			startAtLauncher: true,
			ephemeralSave:   true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	if app.Find("id:screen-launcher") == nil {
		t.Fatal("expected Launcher screen on startAtLauncher startup")
	}
	// The launcher shows the real build version and no invented patch notes, news, or install size.
	if got := app.Find("id:launcher-version").Text; got != "v"+clientBuildVersion {
		t.Fatalf("launcher version = %q, want v%s", got, clientBuildVersion)
	}
	for _, txt := range app.Texts() {
		for _, fake := range []string{"v3.2", "3.2「", "42.8 GB", "潮汐回响", "星落之夜", "资源校验", "国际服", "新版本"} {
			if strings.Contains(txt, fake) {
				t.Fatalf("launcher still shows fabricated content %q in %q", fake, txt)
			}
		}
	}
	app.Press("id:launcher-connect-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:screen-login") == nil {
		t.Fatal("expected Login screen after choosing to connect to a server")
	}
	if got := app.Find("id:login-version").Text; got != "v"+clientBuildVersion {
		t.Fatalf("login version = %q, want v%s", got, clientBuildVersion)
	}
	app.Press("id:login-submit-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:screen-servers") == nil {
		t.Fatal("expected Server Select screen after login")
	}
	// The embedded local server is the only realm offline: no fabricated remote servers, latency or load.
	if !app.Exists("id:server-btn-0") || app.Exists("id:server-btn-1") {
		t.Fatal("local mode must list exactly the local realm")
	}
	if status := app.Find("id:server-detail-status"); status == nil {
		t.Fatal("expected the realm status line")
	}
	if got := state.realmStatusLine(); strings.Contains(got, "ms") {
		t.Fatalf("local realm must not show a latency, got %q", got)
	}
	app.Press("id:server-btn-0")
	app.Advance(time.Second / 30)
	app.Press("id:server-enter-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:lobby-overlay") == nil {
		t.Fatal("expected 3D Character Lobby after entering active server")
	}
	// Cached assets must enter automatically on the next update without a second click.
	state.beginWorldLoading(true)
	app.Settle()
	if app.Find("id:screen-loading") == nil {
		t.Fatal("expected Loading transition screen before entering Hub")
	}
	app.Advance(time.Second / 30)
	if state.inLobby.Get() || state.session == nil {
		t.Fatal("cached world required a second confirmation or an artificial delay")
	}
}

func TestMMOSystemsSocialAuctionLFGWishAchievementsSettingsAndRaidHUD(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "mmo-systems-room",
			name:          "星澜",
			classIdx:      2,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.hasSnap && state.hud.Get().connected {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !state.hud.Get().connected {
		t.Fatal("expected Hub session to connect")
	}

	waitForEcon := func(cond func() bool, desc string) {
		t.Helper()
		dl := time.Now().Add(4 * time.Second)
		for time.Now().Before(dl) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	waitForEcon(func() bool { return state.activeEconomy() != nil }, "initial server Economy sync")

	// 1. Social Modal: Claim authoritative Mail crystals (+300) and AH payout gold (+240).
	crystalsBefore := state.crystals.Get()
	app.Press("id:dock-social")
	app.Advance(time.Second / 30)
	if app.Find("id:social-modal") == nil {
		t.Fatal("expected Social modal to open")
	}
	app.Press("id:social-tab-2")
	app.Advance(time.Second / 30)
	// No letter is preselected (there is no index-0 fallback): pick the welcome letter first.
	app.Press("id:mail-row-0")
	app.Advance(time.Second / 30)
	app.Press("id:mail-claim-btn")
	waitForEcon(func() bool { return state.crystals.Get() == crystalsBefore+300 }, "server mail +300 crystals claim")

	// The fake NPC gold letter is gone; GM gold gives the player plenty of gold for the Auction House.
	state.sendOpsCmd(protocol.OpsActGMGold500)
	waitForEcon(func() bool { return state.totalGold() >= 500 }, "GM +500 gold")

	// 2. Auction House: filter Consumables & buyout the labeled NPC vendor stock (server-authoritative!).
	app.Press("id:dock-auction")
	app.Advance(time.Second / 30)
	if app.Find("id:auction-modal") == nil {
		t.Fatal("expected Auction House modal to open")
	}
	app.Press("id:auction-cat-消耗品")
	app.Advance(time.Second / 30)
	goldBeforeAH := state.totalGold()
	app.Press("id:auction-buy-0")
	waitForEcon(func() bool { return state.totalGold() < goldBeforeAH }, "server Auction House buyout spending gold")

	// 3. Shop & Starlight Wish: the server rolls the 10-pull, deducts 1600 crystals, and the client renders exactly the 10 server results.
	app.Press("id:dock-shop")
	app.Advance(time.Second / 30)
	app.Press("id:shop-tab-1")
	app.Advance(time.Second / 30)
	crystalsPreWish := state.crystals.Get()
	app.Press("id:gacha-pull-10")
	app.Advance(time.Second / 30)
	waitForEcon(func() bool { return state.crystals.Get() == crystalsPreWish-1600 && app.Find("id:gacha-card-9") != nil }, "server 10-pull wish result")
	wish := state.activeEconomy().Wish
	if wish == nil || len(wish.Pulls) != 10 || len(state.gacha.last) != 10 || state.gacha.pity5 != int(wish.Pity5) {
		t.Fatalf("expected client gacha display to mirror the server wish view, got view=%+v shown=%+v pity=%d", wish, state.gacha.last, state.gacha.pity5)
	}
	for i, pl := range wish.Pulls {
		if state.gacha.last[i].stars != int(pl.Stars) || !strings.HasPrefix(state.gacha.last[i].name, zhItemByID(state.bundle, pl.ItemID)) {
			t.Fatalf("card %d shows %+v but the server rolled %+v", i, state.gacha.last[i], pl)
		}
	}

	// 4. Quest Log & Achievements tab: verifies achievement progress updates (10 pulls done!).
	app.Press("id:dock-quest")
	app.Advance(time.Second / 30)
	app.Press("id:quest-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:ach-row-5") == nil || state.achPulls < 10 {
		t.Fatalf("expected Achievements tab with pulls=%d", state.achPulls)
	}

	// 5. Settings modal: toggle real-time shadows off and verify renderer flag updates immediately.
	app.Press("id:dock-settings")
	app.Advance(time.Second / 30)
	if app.Find("id:settings-modal") == nil {
		t.Fatal("expected Settings modal to open")
	}
	app.Press("id:settings-toggle-shadows")
	app.Advance(time.Second / 30)
	if !state.renderer.shadowsOff {
		t.Fatal("expected toggling shadows off in Settings to immediately disable renderer shadows")
	}
	app.Press("id:settings-toggle-vfx")
	app.Advance(time.Second / 30)
	if !state.renderer.vfxOff {
		t.Fatal("expected toggling VFX off in Settings to immediately disable renderer additive VFX")
	}
	app.Press("id:settings-close")
	app.Advance(time.Second / 30)

	// 6. LFG Queue -> Ready Check -> Accept enters Dungeon with Raid Boss Timers & Inline Meter.
	app.Press("id:dock-lfg")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-modal") == nil {
		t.Fatal("expected LFG modal to open")
	}
	app.Press("id:lfg-queue-btn")
	qDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(qDeadline) {
		app.Advance(time.Second / 30)
		if q := state.activeQueue(); q != nil && q.State == protocol.QueueStateReady {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	app.Advance(time.Second / 30)
	if app.Find("id:ready-check-modal") == nil {
		t.Fatal("expected LFG Ready Check modal after server matchmaking completes")
	}
	app.Press("id:ready-check-accept")
	dDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(dDeadline) {
		app.Advance(time.Second / 30)
		if state.hud.Get().zone == protocol.ZoneDungeon {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if state.hud.Get().zone != protocol.ZoneDungeon {
		t.Fatal("expected accepting LFG Ready Check to enter Dungeon")
	}
	if app.Find("id:raid-boss-timers") == nil || app.Find("id:raid-inline-meter") == nil {
		t.Fatal("expected Raid Boss Timers and Inline DPS Meter on HUD inside Dungeon")
	}
}

func TestWardrobeDressUpGearVisualsAndShopUnlock(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "WardrobeHero",
			room:          "wardrobe-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	}, "initial snapshot & profile")

	// Starter gear equips Helm, Pauldrons, Cloak, Chest (starter-cuirass), and Mainhand in GearVisual.
	if state.activeGearVisual()&protocol.GearVisHasHelm == 0 ||
		state.activeGearVisual()&protocol.GearVisHasCloak == 0 ||
		state.activeGearVisual()&protocol.GearVisHasChest == 0 ||
		state.activeGearVisual()&protocol.GearVisWeaponMask == protocol.GearWeaponNone {
		t.Fatalf("expected starter gear visual bits set, got 0x%x", state.activeGearVisual())
	}

	// 0. Default mode is Follow Equipped Armor (CosmeticOutfitTransmog == 0):
	// starter-cuirass projects 晨曦圣殿 (royal); unequipping chest immediately changes 3D clothes to 翡翠林语 (verdant)!
	if ap := state.activeAppearance(); ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0 {
		t.Fatalf("expected fresh character to start in follow-gear mode, got flags=0x%x", ap.CosmeticFlags)
	}
	starterWear := buildWearSpec(0, state.activeAppearance(), state.activeGearVisual(), nil, false, -1)
	if starterWear.outfitModel != "royal" {
		t.Fatalf("expected starter-cuirass to resolve to royal outfit, got %+v", starterWear)
	}
	// Preview snapshot used when Bag (B) or Character (C) showcase backdrop is open must carry
	// identical GearVisual & Appearance so C, B, and Open World always wear the exact same outfit!
	prevSnap := state.previewSnapshot(time.Now())
	if len(prevSnap.Players) != 1 || prevSnap.Players[0].GearVisual != state.activeGearVisual() {
		t.Fatalf("previewSnapshot GearVisual mismatch: got %+v want 0x%x", prevSnap.Players, state.activeGearVisual())
	}
	prevWear := buildWearSpec(prevSnap.Players[0].Class, prevSnap.Players[0].Appearance, prevSnap.Players[0].GearVisual, nil, false, -1)
	if prevWear != starterWear {
		t.Fatalf("B/C preview wear %+v != paperdoll wear %+v", prevWear, starterWear)
	}

	// Open Character Window and unequip chest armor (slot 1) -> 3D outfit immediately switches to casual verdant!
	app.Press("id:dock-char")
	app.Advance(time.Second / 30)
	app.Press("id:char-equip-1")
	waitFor(func() bool {
		return state.activeGearVisual()&protocol.GearVisHasChest == 0
	}, "chest unequip clearing GearVisHasChest")
	unequippedWear := buildWearSpec(0, state.activeAppearance(), state.activeGearVisual(), nil, false, -1)
	if unequippedWear.outfitModel != "verdant" {
		t.Fatalf("expected unequipped chest to switch 3D outfit to verdant casual wear, got %+v", unequippedWear)
	}
	// Verify all distinct high-tier chest armors map to distinct 3D models/palettes in follow-gear mode.
	var robeEq [protocol.EquipSlots]string
	robeEq[1] = "starweave-robe"
	robeWear := buildWearSpec(0, state.activeAppearance(), protocol.GearVisualFromEquipped(robeEq, 0), nil, false, -1)
	var frostEq [protocol.EquipSlots]string
	frostEq[1] = "frostweave-mantle"
	frostWear := buildWearSpec(0, state.activeAppearance(), protocol.GearVisualFromEquipped(frostEq, 0), nil, false, -1)
	if robeWear.outfitModel != "starfall" || frostWear.outfitModel != "tide" {
		t.Fatalf("expected armor-driven models starfall/tide, got robe=%s frost=%s", robeWear.outfitModel, frostWear.outfitModel)
	}

	// Attributes -> click 外观幻化 -> Wardrobe tab mounts with Follow-Gear button & 8 outfits!
	app.Press("id:char-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:char-open-wardrobe")
	app.Advance(time.Second / 30)
	if !app.Exists("id:char-wardrobe-panel") || !app.Exists("id:wardrobe-outfit-follow") || !app.Exists("id:wardrobe-outfit-1") {
		t.Fatal("expected Wardrobe panel with follow-gear control and 8 outfits to open via 外观幻化")
	}

	// 1. Switch to Outfit 1 (绯红骑士), Hair 6, Eye 2, Weapon Transmog 3 (Astral Greatsword), Hide Helm.
	app.Press("id:wardrobe-outfit-1")
	app.Press("id:wardrobe-hair-6")
	app.Press("id:wardrobe-eye-2")
	app.Press("id:wardrobe-weapon-3")
	app.Press("id:wardrobe-toggle-helm")
	waitFor(func() bool {
		ap := state.activeAppearance()
		return ap.OutfitColor == 1 && ap.HairColor == 6 && ap.EyeColor == 2 &&
			ap.WeaponSkin == 3 && ap.CosmeticFlags&protocol.CosmeticHideHelm != 0 &&
			ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
	}, "server appearance sync after wardrobe edits")

	// Verify effective 3D wear spec reflects Crimson transmog override (even while chest slot is empty!) + Astral Greatsword + Hidden Helm.
	wear := buildWearSpec(0, state.activeAppearance(), state.activeGearVisual(), nil, false, -1)
	if wear.outfitModel != "royal" || wear.topHex != aeloriaOutfits[1].topHex || wear.weaponKind != "astral" || wear.showHelm {
		t.Fatalf("unexpected wear spec after wardrobe edits: %+v", wear)
	}

	// 1b. Click Follow Equipped Armor -> clears CosmeticOutfitTransmog and immediately reverts to equipped-gear look (verdant since chest is unequipped).
	app.Press("id:wardrobe-outfit-follow")
	waitFor(func() bool {
		return state.activeAppearance().CosmeticFlags&protocol.CosmeticOutfitTransmog == 0
	}, "wardrobe follow-gear clearing CosmeticOutfitTransmog")
	revertedWear := buildWearSpec(0, state.activeAppearance(), state.activeGearVisual(), nil, false, -1)
	if revertedWear.outfitModel != "verdant" {
		t.Fatalf("expected follow-gear revert to verdant (empty chest), got %+v", revertedWear)
	}

	// 2. Unequipping Helm (slot 3) clears GearVisHasHelm in authoritative snapshot.
	app.Press("id:char-equip-3")
	waitFor(func() bool {
		return state.activeGearVisual()&protocol.GearVisHasHelm == 0
	}, "helm unequip clearing GearVisHasHelm")

	// 3. Unlock exclusive Outfit 4 (星落礼服, 600 crystals) from Shop -> 外观时装 tab!
	crystalsBefore := state.crystals.Get()
	app.Press("id:dock-shop")
	app.Advance(time.Second / 30)
	app.Press("id:shop-tab-2")
	app.Advance(time.Second / 30)
	if !app.Exists("id:shop-outfit-buy-4") {
		t.Fatal("expected shop-outfit-buy-4 in Shop 外观时装 tab")
	}
	app.Press("id:shop-outfit-buy-4")
	waitFor(func() bool {
		prof := state.profileSig.Get()
		ap := state.activeAppearance()
		return prof.UnlockedOutfits&(1<<4) != 0 && ap.OutfitColor == 4 && ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0 && state.crystals.Get() != crystalsBefore
	}, "shop unlock and equip of 星落礼服 with the server's crystal balance")
	if got := state.crystals.Get(); got != crystalsBefore-600 {
		t.Fatalf("expected 600 crystals deducted for 星落礼服: before=%d after=%d", crystalsBefore, got)
	}
}

func TestAllVisibleEquipmentSlotsChange3DWearAndAssets(t *testing.T) {
	vrm, err := cachedVRMAvatarCPU()
	if err != nil || vrm == nil {
		t.Fatalf("load VRM avatar: %v", err)
	}
	cpu := cachedVRMWardrobeCPU(vrm)
	if cpu == nil {
		t.Fatal("cachedVRMWardrobeCPU returned nil")
	}

	// Verify all 6 outfits, 10 weapons, and 7 offhands lazy-load cleanly.
	for _, key := range []string{"royal", "tide", "starfall", "verdant", "sakura", "shino"} {
		if _, parts := cpu.outfitParts(key); len(parts) == 0 {
			t.Fatalf("missing 3D outfit model %q", key)
		}
	}
	for _, kind := range []string{"sword", "astral", "frost", "staff", "hammer", "bow", "dagger", "wand", "axe1h", "handbow"} {
		if parts, _ := cpu.weaponParts(kind); len(parts) == 0 {
			t.Fatalf("missing 3D weapon model %q", kind)
		}
	}
	for _, kind := range []string{"round", "badge", "grimoire", "spikes", "square", "codex", "barbarian"} {
		parts, _ := cpu.offhandParts(kind)
		if len(parts) == 0 {
			t.Fatalf("missing 3D offhand model %q", kind)
		}
		for _, p := range parts {
			if len(p.Mesh.Joints) == 0 || p.Mesh.Joints[0][0] != toonchar.VRMLeftHand {
				t.Fatalf("offhand %q not bound to VRMLeftHand: %+v", kind, p.Mesh.Joints[0])
			}
		}
	}

	// Verify hero_accessories.glb populates every visible 3D accessory slot, 5 head variants, and 3 cloak variants.
	slotSeen := map[toonchar.WardrobeSlot]bool{}
	headVariants := map[string]bool{}
	cloakVariants := map[string]bool{}
	for _, p := range cpu.accessories {
		slotSeen[p.Slot] = true
		if p.Slot == toonchar.SlotHelm && p.Variant != "" {
			headVariants[p.Variant] = true
		}
		if p.Slot == toonchar.SlotCloak && p.Variant != "" {
			cloakVariants[p.Variant] = true
		}
	}
	for _, wantVar := range []string{"hairpin", "wings", "headband", "bigbow", "catears"} {
		if !headVariants[wantVar] {
			t.Fatalf("hero_accessories.glb missing SlotHelm variant %q", wantVar)
		}
	}
	for _, wantVar := range []string{"halo", "backwings", "backbow"} {
		if !cloakVariants[wantVar] {
			t.Fatalf("hero_accessories.glb missing SlotCloak variant %q", wantVar)
		}
	}
	for _, wantSlot := range []toonchar.WardrobeSlot{
		toonchar.SlotHelm, toonchar.SlotNeck, toonchar.SlotShoulders,
		toonchar.SlotCloak, toonchar.SlotTabard, toonchar.SlotWrists,
		toonchar.SlotHands, toonchar.SlotWaist, toonchar.SlotLegs, toonchar.SlotFeet,
	} {
		if !slotSeen[wantSlot] {
			t.Fatalf("hero_accessories.glb missing 3D geometry for WardrobeSlot %d", wantSlot)
		}
	}

	// Verify swapping items in each visible slot produces a distinct 3D paletteKey or offhand/visibility toggle.
	ap := protocol.DefaultAppearance(0)
	baseEq := [protocol.EquipSlots]string{1: "starter-cuirass"}
	slotVariants := []struct {
		name string
		slot int
		a, b string
	}{
		{"head", 3, "starlight-helm", "astral-crown"},
		{"neck", 4, "crescent-pendant", "zephyr-amulet"},
		{"shoulder", 5, "lionheart-pauldrons", "frostfang-pauldrons"},
		{"cloak", 6, "windwing-cloak", "seraphim-mantle"},
		{"wrist", 9, "mithril-bracers", "runic-vambraces"},
		{"hands", 10, "dragonscale-gauntlets", "starforged-gauntlets"},
		{"waist", 11, "obsidian-belt", "celestial-girdle"},
		{"legs", 12, "sanctum-greaves", "astral-greaves"},
		{"feet", 13, "silverwing-boots", "windstrider-boots"},
		{"offhand", 17, "astral-aegis-shield", "aether-grimoire"},
	}
	for _, tc := range slotVariants {
		eqA, eqB := baseEq, baseEq
		eqA[tc.slot] = tc.a
		eqB[tc.slot] = tc.b
		wBase := buildWearSpec(0, ap, protocol.GearVisualFromEquipped(baseEq, 0), &baseEq, false, -1)
		wA := buildWearSpec(0, ap, protocol.GearVisualFromEquipped(eqA, 0), &eqA, false, -1)
		wB := buildWearSpec(0, ap, protocol.GearVisualFromEquipped(eqB, 0), &eqB, false, -1)
		if wA == wBase {
			t.Fatalf("slot %s (%s) produced no 3D wear change over unequipped", tc.name, tc.a)
		}
		if wA == wB {
			t.Fatalf("slot %s (%s vs %s) produced identical 3D wear spec", tc.name, tc.a, tc.b)
		}
		if tc.slot != 17 && wA.paletteKey() == wB.paletteKey() {
			t.Fatalf("slot %s (%s vs %s) collided on paletteKey()", tc.name, tc.a, tc.b)
		}
	}
}

func TestCharSelectMatchesEquippedWeaponAndShield(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("load data: %v", err)
	}
	saveDir := t.TempDir()
	store, _ := localProgressionStore(nil, appOptions{saveDir: saveDir})
	if store == nil {
		t.Fatal("localProgressionStore returned nil")
	}
	prof, err := progression.NewProfile(bundle, "盾斧测试", 0)
	if err != nil {
		t.Fatalf("new profile: %v", err)
	}
	// The showcase gear has required levels up to the cap.
	prof.Level = progression.LevelCap()
	for _, itemID := range []string{"windcleaver-axe", "royal-tower-shield", "sakura-kimono", "cat-ear-band", "seraph-wings"} {
		if _, err := prof.Bag.Add(itemID, 1); err != nil {
			t.Fatalf("add %s: %v", itemID, err)
		}
		equipped := false
		for slot := range prof.Bag.Len() {
			if st := prof.Bag.Slot(slot); !st.Empty() && st.Item == itemID {
				if _, err := prof.EquipBagSlot(slot); err != nil {
					t.Fatalf("equip %s: %v", itemID, err)
				}
				equipped = true
				break
			}
		}
		if !equipped {
			t.Fatalf("failed to locate %s in bag after Add", itemID)
		}
	}
	snap := prof.Snapshot()
	if err := store.Save(snap); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	if c, ok := store.(interface{ Close() error }); ok {
		_ = c.Close()
	}

	eq := snap.EquippedIDs()
	if eq[0] != "windcleaver-axe" || eq[17] != "royal-tower-shield" {
		t.Fatalf("EquippedIDs() weapon=%q offhand=%q, want windcleaver-axe & royal-tower-shield", eq[0], eq[17])
	}

	var state *clientApp
	_ = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "lobby-gear-room",
			showLobby:     true,
			ephemeralSave: false,
			saveDir:       saveDir,
		})
		state.entryStage.Set(entryChars)
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	prev := state.previewSnapshot(time.Now())
	if len(prev.Players) != 1 {
		t.Fatalf("expected 1 preview player on character select, got %d", len(prev.Players))
	}
	p := prev.Players[0]
	wantVis := protocol.GearVisualFromEquipped(eq, p.Class)
	if p.GearVisual != wantVis {
		t.Fatalf("char select GearVisual = 0x%x, want 0x%x", p.GearVisual, wantVis)
	}
	if !state.hasLobbyEquipped || state.lobbyEquipped != eq {
		t.Fatalf("lobbyEquipped mismatch: has=%v got=%v want=%v", state.hasLobbyEquipped, state.lobbyEquipped, eq)
	}
	// Character Select with saved character (inLobbyPreview=false) must resolve identical 3D wear as in-game.
	charSelectWear := buildWearSpec(p.Class, p.Appearance, p.GearVisual, &state.lobbyEquipped, false, -1)
	if charSelectWear.weaponKind != "axe1h" || charSelectWear.offhandKind != "square" || charSelectWear.outfitModel != "sakura" || charSelectWear.headStyle != "catears" || charSelectWear.cloakStyle != "backwings" {
		t.Fatalf("char select wear mismatch: weapon=%q offhand=%q outfit=%q head=%q cloak=%q",
			charSelectWear.weaponKind, charSelectWear.offhandKind, charSelectWear.outfitModel, charSelectWear.headStyle, charSelectWear.cloakStyle)
	}
}

func TestDungeonSystemPanelAndVictorySettlement(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "DungeonHero",
			room:          "dungeon-sys-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	}, "initial snapshot & profile")

	// 1. Open Dungeon Panel, select Wing 1 (Frostspire Sanctum) + Mythic Ascent (diff=2), verify real loot preview tiles.
	app.Press("id:dock-lfg")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-modal") == nil {
		t.Fatal("expected Dungeon Challenge modal (lfg-modal) to open")
	}
	app.Press("id:lfg-act-1")
	app.Press("id:lfg-diff-2")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-loot-0") == nil || app.Find("id:lfg-loot-5") == nil {
		t.Fatal("expected real loot preview icon tiles (lfg-loot-0..5) inside Dungeon Challenge panel")
	}

	// 2. Click Instant Enter (AI 助战) -> enters Frostspire Sanctum at Mythic Ascent difficulty.
	app.Press("id:lfg-enter-btn")
	waitFor(func() bool {
		vm := state.hud.Get()
		return vm.zone == protocol.ZoneDungeon && vm.encounterIdx == 1 && vm.difficulty == 2
	}, "entering Frostspire Sanctum (Wing 1) at Mythic Ascent (diff 2)")

	// 3. Simulate a dungeon victory with LastClear payload and verify the Victory Settlement Overlay.
	prof := *state.profileSig.Get()
	prof.WingClears[1][2] = 1
	prof.WingBestSec[1][2] = 38
	prof.LastClear = &protocol.DungeonClearView{
		Wing:       1,
		Difficulty: 2,
		ClearSec:   38,
		GoldGained: 338,
		XPGained:   405,
		NewBest:    true,
		Drops: []protocol.BagItemView{
			{ItemID: "frostweave-mantle", Count: 1},
			{ItemID: "aether-shard", Count: 8},
		},
	}
	app.Post(func() {
		state.profileSig.Set(&prof)
		vm := *state.hud.Get()
		vm.encounterState = protocol.EncounterVictory
		vm.encounterSec = 38
		state.hud.Set(&vm)
	})
	// Commit the injected victory before another live dungeon tick can replace it.
	app.Settle()

	if app.Find("id:victory-overlay") == nil {
		t.Fatal("expected Victory Settlement overlay (victory-overlay) to appear on EncounterVictory")
	}
	if app.Find("id:victory-new-best") == nil {
		t.Fatal("expected New Best badge (victory-new-best) when LastClear.NewBest is true")
	}
	if app.Find("id:victory-drop-0") == nil || app.Find("id:victory-drop-1") == nil {
		t.Fatal("expected real loot drop tiles (victory-drop-0, victory-drop-1) inside Victory Settlement overlay")
	}
	if g, _ := dungeonClearGrade(38); g != "S" {
		t.Fatalf("expected S grade for 38s clear, got %q", g)
	}
	for _, flags := range []uint8{protocol.CombatFlagAwaitLeader, protocol.CombatFlagRetryLocked, 0} {
		app.Post(func() {
			view := *state.hud.Get()
			view.selfCombatFlags = flags
			state.hud.Set(&view)
		})
		app.Settle()
		if app.Exists("id:victory-retry-btn") != (flags == 0) {
			t.Fatalf("unexpected retry visibility for combat flags %d", flags)
		}
		for _, id := range []string{"victory-next-btn", "victory-hub-btn", "victory-requeue-random-btn"} {
			if app.Exists("id:"+id) != (flags != protocol.CombatFlagAwaitLeader) {
				t.Fatalf("unexpected %s visibility for combat flags %d", id, flags)
			}
		}
	}

	// 4. Clicking "下一挑战" from Wing 1 Mythic (diff 2) without an owned keystone skips Mythic Ascent (which only opens the owned keystone's dungeon) and advances to Wing 2 Normal.
	app.Press("id:victory-next-btn")
	waitFor(func() bool {
		cur := state.hud.Get()
		return cur.zone == protocol.ZoneDungeon && cur.encounterIdx == 2 && cur.difficulty == data.DiffNormal
	}, "advancing to Astral Citadel (Wing 2) Normal via victory-next-btn")
}

func TestGuildSystemJoinCheckInDonatePerkShopAndCreate(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "GuildHero",
			room:          "guild-sys-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	}, "initial snapshot & profile")

	// 1. Open Guild modal via dock-guild; starts in the No-Guild lobby with the create form. There are no NPC preset guilds: the server directory is empty until a real character founds one.
	app.Press("id:dock-guild")
	app.Advance(time.Second / 30)
	if app.Find("id:guild-modal") == nil || app.Find("id:guild-create-btn") == nil {
		t.Fatal("expected Guild modal lobby with the create button")
	}
	if app.Exists("id:guild-join-0") {
		t.Fatal("no preset guild may be offered for joining")
	}

	// 2. Found a real shared guild with the starter gold -> the server registers it and syncs GuildView.
	app.Type("id:guild-create-name", "星辰旅团")
	app.Type("id:guild-create-tag", "星辰")
	app.Press("id:guild-create-btn")
	waitFor(func() bool {
		g := state.activeGuild()
		return g != nil && g.Name == "星辰旅团" && g.Tag == "星辰" && g.Rank == progression.GuildRankLeader
	}, "founding guild 星辰旅团")
	// Gold for the donation below.
	state.sendOpsCmd(protocol.OpsActGMGold500)

	// 3. Daily check-in + Donate 50G -> Contrib & Funds increase.
	beforeContrib := state.activeGuild().Contrib
	app.Press("id:guild-checkin-btn")
	waitFor(func() bool {
		g := state.activeGuild()
		return g != nil && g.CheckedInToday && g.Contrib == beforeContrib+60
	}, "guild daily check-in")

	app.Press("id:guild-modal-donate-btn")
	waitFor(func() bool {
		g := state.activeGuild()
		return g != nil && g.Contrib >= beforeContrib+160
	}, "guild 50G donation")

	// 4. Switch to Perks tab and upgrade Perk 0 with the shared guild funds (Lv.0 -> Lv.1, +35 HP).
	app.Press("id:guild-tab-2")
	app.Advance(time.Second / 30)
	hpBeforeUpgrade := state.profileSig.Get().BonusHP
	app.Press("id:guild-perk-0")
	waitFor(func() bool {
		g := state.activeGuild()
		return g != nil && g.PerkLevels[0] == 1 && state.profileSig.Get().BonusHP == hpBeforeUpgrade+35
	}, "upgrading guild perk 0 to Lv.1")

	// 5. Switch to Guild Shop tab and purchase item 2 (aether-shard x5).
	app.Press("id:guild-tab-3")
	app.Advance(time.Second / 30)
	contribBeforeBuy := state.activeGuild().Contrib
	app.Press("id:guild-shop-2")
	waitFor(func() bool {
		g := state.activeGuild()
		return g != nil && g.Contrib == contribBeforeBuy-80
	}, "buying aether-shard x5 from guild shop")
}

func TestFriendSystemRequestsGiftsBondAndAddRemove(t *testing.T) {
	// Friends are real characters on the server: a second session (岚雀) joins the same shared server.
	lb := startSharedTestServer(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "FriendHero",
			room:          "friend-sys-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
			transport:     lb.Dial(),
			serverPeer:    lb.LocalID(),
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	peer := dialTestPeer(t, lb, "friend-sys-room", "岚雀", 1)

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		prof := state.profileSig.Get()
		return state.hasSnap && prof != nil && peer.HasSnapshot()
	}, "both characters seated")
	if p := state.profileSig.Get(); len(p.Friends) != 0 || len(p.FriendRequests) != 0 {
		t.Fatalf("a new character must not have fake NPC friends or requests: %+v / %+v", p.Friends, p.FriendRequests)
	}
	// 岚雀 sends a real friend request.
	_ = peer.SendChat("/friend add FriendHero")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return len(p.FriendRequests) == 1 && p.FriendRequests[0].Name == "岚雀"
	}, "incoming friend request from a real character")

	// 1. Open Social modal -> Friends tab is active by default with sub-tabs & Gift All button.
	app.Press("id:dock-social")
	app.Advance(time.Second / 30)
	if app.Find("id:social-modal") == nil || app.Find("id:friend-sub-1") == nil || app.Find("id:friend-gift-all-btn") == nil {
		t.Fatal("expected Social modal with Friend sub-tabs and Gift All button")
	}

	// 2. Switch to Incoming Requests sub-tab and accept request 0.
	reqsBefore := len(state.profileSig.Get().FriendRequests)
	friendsBefore := len(state.profileSig.Get().Friends)
	app.Press("id:friend-sub-1")
	app.Advance(time.Second / 30)
	app.Press("id:friend-req-accept-0")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return len(p.FriendRequests) == reqsBefore-1 && len(p.Friends) == friendsBefore+1
	}, "accepting incoming friend request 0")

	// 3. 岚雀 sends a gift; One-Click Gift All sends ours and claims theirs -> Gold and Affinity increase authoritatively. (Bond HP tiers need 100+ affinity and are covered in pkg/sim.)
	_ = peer.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActSendGiftBase})
	waitFor(func() bool {
		p := state.profileSig.Get()
		return len(p.Friends) == 1 && p.Friends[0].GiftPending
	}, "pending gift from the real friend")
	affBefore := state.profileSig.Get().FriendAffinityTotal
	goldBefore := state.profileSig.Get().Gold
	app.Press("id:friend-gift-all-btn")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p.FriendAffinityTotal >= affBefore+45 && p.Gold >= goldBefore+40
	}, "one-click friend gift all raising gold and affinity")

	// 4. Switch back to Friends list, block friend 0 -> verify Blacklist sub-tab shows unblock button.
	app.Press("id:friend-sub-0")
	app.Advance(time.Second / 30)
	app.Press("id:friend-block-0")
	waitFor(func() bool {
		return state.profileSig.Get().Friends[0].Blocked
	}, "blocking friend 0")
	app.Press("id:friend-sub-2")
	app.Advance(time.Second / 30)
	if app.Find("id:friend-unblock-0") == nil {
		t.Fatal("expected blocked friend 0 in Blacklist sub-tab with unblock button")
	}
	app.Press("id:friend-unblock-0")
	waitFor(func() bool {
		return !state.profileSig.Get().Friends[0].Blocked
	}, "unblocking friend 0")

	// 5. Remove the friend, then send a new request via the /friend add input & button; 岚雀 accepts it.
	app.Press("id:friend-sub-0")
	app.Advance(time.Second / 30)
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActRemoveBase})
	waitFor(func() bool { return len(state.profileSig.Get().Friends) == 0 }, "removing friend 岚雀")
	app.Type("id:friend-add-input", "岚雀")
	app.Press("id:friend-add-btn")
	accepted := false
	waitFor(func() bool {
		if pp, ok := peer.Profile(); ok && !accepted && len(pp.FriendRequests) == 1 {
			accepted = true
			_ = peer.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActAcceptReqBase})
		}
		for _, f := range state.profileSig.Get().Friends {
			if f.Name == "岚雀" {
				return true
			}
		}
		return false
	}, "re-adding 岚雀 through a real friend request")
}

func TestPartySystemCreateRecruitTrinityReadyAndLaunchDungeon(t *testing.T) {
	// The recruit tab invites real online friends: a second character (岚雀) joins the same shared server and befriends PartyHero.
	lb := startSharedTestServer(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "PartyHero",
			room:          "party-sys-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
			transport:     lb.Dial(),
			serverPeer:    lb.LocalID(),
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	// PartyHero must join before the second character: the first human in a room becomes its leader, and only the leader may launch the party into a dungeon. Dialing the peer right away lets it win the join on a slow runner.
	for deadline := time.Now().Add(6 * time.Second); !state.hasSnap; {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for PartyHero to join the room")
		}
		app.Advance(time.Second / 30)
		time.Sleep(2 * time.Millisecond)
	}
	peer := dialTestPeer(t, lb, "party-sys-room", "岚雀", 1)

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && state.profileSig.Get().Level >= 1 && peer.HasSnapshot()
	}, "initial snapshot & profile")
	_ = peer.SendChat("/friend add PartyHero")
	waitFor(func() bool { return len(state.profileSig.Get().FriendRequests) == 1 }, "friend request from 岚雀")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdFriendAction, Arg: protocol.FriendActAcceptReqBase})
	waitFor(func() bool {
		fs := state.profileSig.Get().Friends
		return len(fs) == 1 && fs[0].Online
	}, "岚雀 listed as an online friend")

	// 1. Open Party modal via top HUD pill button -> starts in Public Recruitment / Create lobby.
	app.Press("id:hud-party-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:party-modal") == nil || app.Find("id:party-join-0") == nil || app.Find("id:party-quick-trinity-btn") == nil {
		t.Fatal("expected Party lobby modal with public recruitment & quick trinity create buttons")
	}

	// 2. Click One-Click Trinity Party -> forms party, recruits Healer + DPS, applies +70 HP Trinity Resonance!
	hpBefore := state.profileSig.Get().BonusHP
	app.Press("id:party-quick-trinity-btn")
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && pv.HasTrinity && len(pv.Members) == 2 && state.profileSig.Get().BonusHP == hpBefore+70
	}, "forming Trinity party with +70 HP resonance")

	// 3. Switch to Recruit tab and invite the online friend (岚雀); the invite reaches the real character, who accepts it.
	app.Press("id:party-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:party-inv-friend-0")
	accepted := false
	waitFor(func() bool {
		if !accepted {
			for _, c := range peer.ChatLog() {
				if strings.Contains(c.Text, "PartyHero 邀请你加入队伍") {
					accepted = true
					_ = peer.SendChat("/accept")
				}
			}
		}
		pv := state.activeParty()
		if pv == nil || len(pv.Members) != 3 {
			return false
		}
		for _, m := range pv.Members {
			if m.Name == "岚雀" {
				return true
			}
		}
		return false
	}, "inviting online friend into party")

	// 4. Switch back to Roster tab, select Frostspire Heroic, trigger Ready Check, and Launch Dungeon!
	app.Press("id:party-tab-0")
	app.Advance(time.Second / 30)
	app.Press("id:party-wing-1")
	app.Press("id:party-diff-1")
	app.Press("id:party-ready-btn")
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && pv.TargetWing == 1 && pv.TargetDiff == 1 && pv.ReadyCheck
	}, "setting Frostspire Heroic target and ready check")

	// The room leader is whichever character joined the room first, which races between the two connections; launching is a room-wide action, so make sure the party's creator leads the room (a no-op when it already does).
	_ = peer.SendChat("/leader PartyHero")
	for range 15 {
		app.Advance(time.Second / 30)
		_ = peer.Step(protocol.Input{})
		time.Sleep(2 * time.Millisecond)
	}

	app.Press("id:party-launch-btn")
	var last string
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("last launch state: %s", last)
		}
	})
	waitFor(func() bool {
		vm := state.hud.Get()
		last = fmt.Sprintf("zone %d encounter %d difficulty %d members %d notice %q", vm.zone, vm.encounterIdx, vm.difficulty, len(vm.partyMembers), state.profileSig.Get().LastNotice)
		return vm.zone == protocol.ZoneDungeon && vm.encounterIdx == 1 && vm.difficulty == 1 && len(vm.partyMembers) == 4
	}, "launching 4-member custom party into Frostspire Heroic dungeon")
}

func TestRandomDungeonMatchmakingUIAndPartySync(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "RandomHero",
			room:          "random-lfg-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get().Level >= 1
	}, "initial snapshot & profile")

	// 1. Click top HUD Random Match button -> opens LFG modal directly in Random mode.
	app.Press("id:hud-random-queue-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-modal") == nil || app.Find("id:lfg-random-bonus-preview") == nil || app.Find("id:lfg-queue-btn") == nil {
		t.Fatal("expected Random Dungeon Finder modal to open with bonus preview and queue CTA")
	}

	// 2. Select Heroic and start Random queue -> close modal -> HUD queue tracker pill appears!
	app.Press("id:lfg-diff-1")
	app.Press("id:lfg-queue-btn")
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateSearching && q.Random && q.Difficulty == 1
	}, "entering server-authoritative Random Heroic queue")

	app.Press("id:lfg-close")
	app.Advance(time.Second / 30)
	if app.Find("id:hud-queue-pill") == nil {
		t.Fatal("expected top-center HUD queue tracker pill while searching")
	}

	// 3. Cancel from HUD queue pill -> returns cleanly to idle Hub bar.
	app.Press("id:hud-queue-cancel")
	waitFor(func() bool {
		return state.activeQueue() == nil
	}, "cancelling queue from HUD tracker pill")
	app.Advance(time.Second / 30)
	if app.Find("id:boss-frame") == nil {
		t.Fatal("expected idle Hub pill (boss-frame) to reappear after cancelling queue")
	}

	// 4. Re-queue Random Normal -> wait for Ready Check -> decline -> re-queue -> accept into Dungeon!
	app.Press("id:hud-random-queue-btn")
	app.Advance(time.Second / 30)
	app.Press("id:lfg-diff-0")
	app.Press("id:lfg-queue-btn")
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateReady
	}, "server Ready Check overlay with 5 matched players")
	app.Advance(time.Second / 30)
	if app.Find("id:ready-check-modal") == nil || app.Find("id:ready-check-target") == nil || app.Find("id:ready-check-timer") == nil {
		t.Fatal("expected Ready Check modal with rolled target and countdown timer")
	}

	app.Press("id:ready-check-decline")
	waitFor(func() bool {
		return state.activeQueue() == nil
	}, "declining Ready Check")
	app.Advance(time.Second / 30)

	app.Press("id:lfg-queue-btn")
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateReady && len(q.Matched) == 4
	}, "second Random Dungeon Ready Check")
	app.Advance(time.Second / 30)
	if app.Find("id:ready-check-modal") == nil {
		t.Fatal("expected second Ready Check modal")
	}

	app.Press("id:ready-check-accept")
	waitFor(func() bool {
		vm := state.hud.Get()
		pv := state.activeParty()
		return vm.zone == protocol.ZoneDungeon && pv != nil && pv.HasTrinity && len(pv.Members) == 4 && len(vm.partyMembers) == 5
	}, "accepting Random Dungeon Ready Check and entering Dungeon with 5-player Trinity squad")
}

func TestBuffSystemElixirsSkillsCancelAndHUD(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "BuffHero",
			room:          "buff-sys-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	hasBuff := func(kind uint8) bool {
		vm := state.hud.Get()
		if vm == nil {
			return false
		}
		for _, bf := range vm.playerBuffs {
			if bf.Kind == kind {
				return true
			}
		}
		return false
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && state.profileSig.Get().Level >= 1
	}, "initial snapshot & profile")
	// A new character has no fake NPC friends, so no Friend Bond aura; the bond between real friends is covered in pkg/sim TestBuffSystem.
	if hasBuff(protocol.BuffFriendBond) {
		t.Fatal("a new character must not start with a Friend Bond buff from seeded NPC friends")
	}

	// 1. Drink a starter elixir & eat the feast via CmdUseBagSlot -> both timed buffs appear on HUD. Elixirs share one buff category, so only one elixir buff is up at a time (the sim tests cover the replacement and the shared cooldown).
	useBagItem := func(id string) {
		t.Helper()
		for _, bi := range state.profileSig.Get().Bag {
			if bi.ItemID == id {
				_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: bi.Slot})
				return
			}
		}
		t.Fatalf("starter item %q not found in bag", id)
	}
	useBagItem("elixir-fury")
	useBagItem("feast-starlight")
	waitFor(func() bool {
		return hasBuff(protocol.BuffElixirFury) && hasBuff(protocol.BuffFeastStarlight)
	}, "elixir and feast buffs synced to HUD")
	app.Advance(time.Second / 30)
	if app.Find("id:hud-player-buffs") == nil || app.Find("id:hud-buff-0") == nil || app.Find("id:hud-buff-1") == nil {
		t.Fatal("expected player buff bar tiles on HUD")
	}

	// 2. Clicking the first timed buff tile (hud-buff-0 = BuffElixirFury) cancels it via CmdCancelBuff!
	app.Press("id:hud-buff-0")
	waitFor(func() bool {
		return !hasBuff(protocol.BuffElixirFury) && hasBuff(protocol.BuffFeastStarlight)
	}, "cancelling BuffElixirFury by clicking HUD buff tile")

	// 3. Join Guild + form Trinity Party -> passive Guild Blessing & Party Trinity auras appear!
	_ = state.session.SendChat("/guild create 星辰旅团 星辰")
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActAutoFill})
	waitFor(func() bool {
		return hasBuff(protocol.BuffGuildBlessing) && hasBuff(protocol.BuffPartyTrinity) && hasBuff(protocol.BuffFeastStarlight)
	}, "passive Guild + Trinity buffs appearing while the timed feast is preserved")

	// 4. Enter Dungeon & cast Aegis Ward (skill-btn-3) -> BuffAegisShield appears on Dungeon HUD!
	state.enterSelectedDungeon(0, 0)
	waitFor(func() bool {
		return state.hud.Get().zone == protocol.ZoneDungeon
	}, "entering Dungeon")
	app.Press("id:skill-btn-3")
	waitFor(func() bool {
		return hasBuff(protocol.BuffAegisShield)
	}, "BuffAegisShield appearing on Dungeon HUD after casting skill 3")
}

func TestMountSystemUnlockSummonSwitchAndHUD(t *testing.T) {
	saveDir := t.TempDir()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, _ := localProgressionStore(nil, appOptions{saveDir: saveDir})
	prof, err := progression.NewProfile(bundle, "MountTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	prof.Gold = 2500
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
			name:       "MountTester",
			room:       "mount-e2e-room",
			classIdx:   0,
			startInHub: true,
			saveDir:    saveDir,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(4 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	hasMountBuff := func(mountID uint8) bool {
		vm := state.hud.Get()
		if vm == nil {
			return false
		}
		for _, bf := range vm.playerBuffs {
			if bf.Kind == protocol.BuffMounted && bf.Stacks == mountID {
				return true
			}
		}
		return false
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && state.profileSig.Get().Gold == 2500
	}, "initial Hub profile with 2500 gold")

	// 1. Click HUD quick-mount button -> summons starter Windborne Steed (ID 1) + shows BuffMounted!
	if app.Find("id:hud-mount-btn") == nil || app.Find("id:hud-mount-panel-btn") == nil {
		t.Fatal("expected HUD quick-mount and mount collection buttons")
	}
	app.Press("id:hud-mount-btn")
	waitFor(func() bool {
		return state.hud.Get().mountedID == 1 && hasMountBuff(1)
	}, "starter steed mount summoned via HUD button")

	// 2. Press Z hotkey -> toggles off (dismounts cleanly)!
	app.KeyDown("z")
	app.Advance(time.Second / 30)
	app.KeyUp("z")
	waitFor(func() bool {
		return state.hud.Get().mountedID == 0 && !hasMountBuff(1)
	}, "dismount via Z hotkey")

	// 3. Open Mount Collection modal, unlock Celestial Greatsword (ID 4, 580g), and summon it!
	app.Press("id:hud-mount-panel-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:mount-modal") == nil {
		t.Fatal("expected mount-modal to open")
	}
	app.Press("id:mount-card-4")
	app.Advance(time.Second / 30)
	if app.Find("id:mount-unlock-btn") == nil {
		t.Fatal("expected unlock button for locked Celestial Greatsword")
	}
	app.Press("id:mount-unlock-btn")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && isMountUnlockedMask(p.UnlockedMounts, 4) && p.Gold == 2500-580
	}, "unlocking Celestial Greatsword (580g)")

	app.Advance(time.Second / 30)
	if app.Find("id:mount-summon-btn") == nil {
		t.Fatal("expected summon button after unlocking mount 4")
	}
	app.Press("id:mount-summon-btn")
	waitFor(func() bool {
		return state.hud.Get().mountedID == 4 && hasMountBuff(4) && !state.mountOpen.Get()
	}, "summoning Celestial Greatsword and closing modal")

	// 4. Entering Dungeon automatically dismounts the player!
	state.enterSelectedDungeon(0, 0)
	waitFor(func() bool {
		return state.hud.Get().zone == protocol.ZoneDungeon && state.hud.Get().mountedID == 0
	}, "auto-dismount on entering Dungeon")
}

func TestNPCSystemDialogueTrainerShopAndPatrolUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "npc-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      false,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		for range 180 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.session != nil && len(state.lastSnap.NPCs) >= 6
	}, "initial hub + 6 living NPCs")

	// 1. Open ClassTrainer dialogue via E -> verify dynamic NPC card & choices -> choose 0 (open_trainer)!
	app.KeyDown("e")
	app.Advance(time.Second / 30)
	app.KeyUp("e")
	app.Advance(time.Second / 30)
	if app.Find("id:dialogue-modal") == nil || app.Find("id:dialogue-npc-card") == nil {
		t.Fatal("expected dialogue-modal and dynamic dialogue-npc-card after pressing E near ClassTrainer")
	}
	if app.Exists("id:dialogue-continue") {
		app.Press("id:dialogue-continue")
		app.Advance(time.Second / 30)
	}
	app.Press("id:dialogue-choice-0")
	waitFor(func() bool {
		return state.trainerOpen.Get() && app.Find("id:trainer-modal") != nil
	}, "Yarn <<open_trainer>> to mount trainer-modal")

	// 2. Switch to Spec & Blessing tab, click Grant Blessing, and switch class Vanguard (0) -> Arcanist (2)!
	app.Press("id:trainer-tab-2")
	app.Advance(time.Second / 30)
	app.Press("id:trainer-grant-blessing")
	waitFor(func() bool {
		return state.hasSnap && len(state.lastSnap.Players) > 0 && state.lastSnap.Players[0].Energy >= 99.5
	}, "Trainer Sanctuary Blessing to refill Energy to 100")

	app.Press("id:trainer-switch-class-2")
	waitFor(func() bool {
		return state.activeClassIdx() == 2
	}, "Trainer class specialization switch to Arcanist (2)")
	app.Press("id:trainer-close")
	app.Advance(time.Second / 30)

	// 3. Open Merchant Shop -> buy potion -> switch to Sell Bag -> sell slot -> verify Buyback & repurchase!
	app.Press("id:dock-shop")
	app.Advance(time.Second / 30)
	if app.Find("id:shop-modal") == nil {
		t.Fatal("expected shop-modal to open")
	}
	// The shop opens on the nearest vendor; health potions are the general goods vendor's.
	app.Press("id:shop-vendor-0")
	app.Advance(time.Second / 30)
	app.Press("id:shop-buy-0")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && p.Gold == 75
	}, "buying 25G health-potion leaving 75G")

	app.Press("id:shop-mode-sell")
	app.Advance(time.Second / 30)
	prof := state.profileSig.Get()
	if prof == nil || len(prof.Bag) == 0 {
		t.Fatal("expected non-empty bag to sell")
	}
	sellID := fmt.Sprintf("id:shop-sell-slot-%d", prof.Bag[0].Slot)
	app.Press(sellID)
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && len(p.Buyback) > 0
	}, "selling bag slot to populate Buyback")

	app.Press("id:shop-mode-buyback")
	app.Advance(time.Second / 30)
	if app.Find("id:shop-buyback-0") == nil {
		t.Fatal("expected shop-buyback-0 button in Buyback tab")
	}
	app.Press("id:shop-buyback-0")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && len(p.Buyback) == 0
	}, "repurchasing item from Buyback")
	app.Press("id:shop-close")
}

func TestQuestSystemAllFiveCategoriesUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "quest-system-ui-room",
			name:          "星谕旅者",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}

	// The fixed ProfileUpdate list carries the first protocol.MaxQuests quests; the session merges the rest from ExtTagQuestProgress.
	waitFor(func() bool {
		p := state.profileSig.Get()
		return state.hasSnap && p != nil && len(p.Quests) == len(data.QuestBook().Quests)
	}, "initial profile sync with the whole quest catalog")

	// 1. Live HUD Quest Tracker shows the story intro, the only quest a new character starts with.
	vm := state.hud.Get()
	if vm.mainQuestTitle == "" || vm.mainQuestTitle == "以太主线" {
		t.Fatalf("expected the live HUD tracker to show the active story intro, got title=%q", vm.mainQuestTitle)
	}

	// 2. Open Quest Log modal -> verify all 6 category filter pills + 20-quest catalog.
	app.Press("id:dock-quest")
	app.Advance(time.Second / 30)
	if app.Find("id:quest-modal") == nil || app.Find("id:quest-row-conquer-astral") == nil {
		t.Fatal("expected quest-modal and quest-row-conquer-astral")
	}
	for i := range 6 {
		if app.Find(fmt.Sprintf("id:quest-cat-%d", i)) == nil {
			t.Fatalf("missing category pill quest-cat-%d", i)
		}
	}

	// 3. Switch to Side Quests (cat 2) -> Accept side-trainer-visit -> Talk to ClassTrainer + Blessing -> Claim!
	app.Press("id:quest-cat-2")
	app.Advance(time.Second / 30)
	if app.Find("id:quest-accept-side-trainer-visit") == nil {
		t.Fatal("expected Accept button for side-trainer-visit")
	}
	app.Press("id:quest-accept-side-trainer-visit")
	waitFor(func() bool {
		qv, ok := findQuestViewByID(state.profileSig.Get(), "side-trainer-visit", "")
		return ok && qv.State == protocol.QuestStateActive
	}, "side-trainer-visit to become Active")

	// Simulate talking to ClassTrainer (TownNPCs[4]) + receiving Trainer Sanctuary Blessing.
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActTalkNPCBase + 4})
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActGrantBlessing})
	waitFor(func() bool {
		qv, ok := findQuestViewByID(state.profileSig.Get(), "side-trainer-visit", "")
		return ok && qv.State == protocol.QuestStateReadyClaim
	}, "side-trainer-visit to reach ReadyClaim")
	if app.Find("id:quest-claim-side-trainer-visit") == nil {
		t.Fatal("expected Claim Reward button for completed side-trainer-visit")
	}
	goldBefore := state.profileSig.Get().Gold
	app.Press("id:quest-claim-side-trainer-visit")
	waitFor(func() bool {
		p := state.profileSig.Get()
		qv, ok := findQuestViewByID(p, "side-trainer-visit", "")
		return ok && qv.State == protocol.QuestStateClaimed && p.Gold > goldBefore
	}, "claiming side-trainer-visit rewards")

	// 4. Daily Commissions (cat 3): the Quest Keeper hands them out, so a batch accept from the spawn point, out of her range, takes nothing and says why; a manual refresh follows the server day and resets nothing mid-day.
	app.Press("id:quest-cat-3")
	app.Advance(time.Second / 30)
	app.Press("id:quest-daily-accept-all")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && strings.Contains(protocol.RenderNotice(p.LastNotice), "附近的任务发布人")
	}, "batch daily accept refused away from the Quest Keeper")
	if _, _, active, _ := questCategoryStats(state.profileSig.Get(), data.QuestCatDaily); active != 0 {
		t.Fatalf("%d dailies accepted out of the giver's range", active)
	}
	app.Press("id:quest-daily-refresh")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && strings.Contains(protocol.RenderNotice(p.LastNotice), "服务器时间")
	}, "daily refresh reporting the server-clock reset")

	// 5. Weekly Challenges (cat 4) and 6. World Quests (cat 5): batch accepts are refused out of range the same way.
	app.Press("id:quest-cat-4")
	app.Advance(time.Second / 30)
	app.Press("id:quest-weekly-accept-all")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && strings.Contains(protocol.RenderNotice(p.LastNotice), "周常挑战")
	}, "batch weekly accept answered")
	app.Press("id:quest-cat-5")
	app.Advance(time.Second / 30)
	app.Press("id:quest-world-accept-all")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && strings.Contains(protocol.RenderNotice(p.LastNotice), "世界悬赏")
	}, "batch world accept answered")
	if _, _, active, _ := questCategoryStats(state.profileSig.Get(), data.QuestCatWorld); active != 0 {
		t.Fatalf("%d world quests accepted out of the giver's range", active)
	}
	app.Press("id:quest-close")
}

func TestInstanceSystemDungeonsRaidDifficultiesAndProgressUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "instance-system-ui-room",
			name:          "团长星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}

	waitFor(func() bool {
		p := state.profileSig.Get()
		return state.hasSnap && p != nil && p.InstanceProgress != nil
	}, "initial hub sync with InstanceProgress")

	// 1. Open Instance Hub -> verify 3 tabs (五人地下城 / 团队副本 / 副本进度) & 4 difficulty pills!
	app.Press("id:dock-lfg")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-modal") == nil || app.Find("id:lfg-tab-0") == nil || app.Find("id:lfg-tab-1") == nil || app.Find("id:lfg-tab-2") == nil {
		t.Fatal("expected 3-tab lfg-modal (五人地下城 / 团队副本 / 副本进度)")
	}
	for d := range 4 {
		if app.Find(fmt.Sprintf("id:lfg-diff-%d", d)) == nil {
			t.Fatalf("missing difficulty pill lfg-diff-%d", d)
		}
	}

	// 2. Select Mythic Ascent (diff 3) -> verify M+ Keystone bar & affix bar. A fresh character owns no keystone, so the server refuses to raise the level instead of letting the client pick any key.
	app.Press("id:lfg-diff-3")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-mplus-bar") == nil || app.Find("id:lfg-key-plus") == nil {
		t.Fatal("expected M+ Keystone bar when Mythic Ascent difficulty is selected")
	}
	for range 3 {
		app.Press("id:lfg-key-plus")
		app.Advance(time.Second / 30)
	}
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && strings.Contains(protocol.RenderNotice(p.LastNotice), "尚未持有秘境钥石")
	}, "server refusing keystone selection without an owned keystone")
	if p := state.profileSig.Get(); p.InstanceProgress == nil || p.InstanceProgress.SelectedKeyLevel != 0 || p.InstanceProgress.OwnedKeyLevel != 0 {
		t.Fatalf("keystone selection without a keystone must not change the key, got %+v", p.InstanceProgress)
	}

	// 3. Switch to 副本进度 tab (lfg-tab-3) -> verify Lockout & Vault cards exist.
	app.Press("id:lfg-tab-3")
	app.Advance(time.Second / 30)
	if app.Find("id:raid-lockout-card") == nil || app.Find("id:dungeon-vault-card") == nil {
		t.Fatal("expected raid-lockout-card and dungeon-vault-card in 副本进度 tab")
	}

	// 4. Switch to 团队查找器 tab (lfg-tab-1) -> verify all 3 Raid Boss cards -> Enter 10-man Raid Boss 1!
	app.Press("id:lfg-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:raid-boss-card-0") == nil || app.Find("id:raid-boss-card-1") == nil || app.Find("id:raid-boss-card-2") == nil {
		t.Fatal("expected all 3 Raid Boss cards in 团队查找器 tab")
	}
	app.Press("id:raid-diff-0")
	app.Advance(time.Second / 30)
	app.Press("id:raid-enter-boss-0")
	// AI companions sit raids out, so a solo player enters the raid alone instead of with nine stand-ins.
	waitFor(func() bool {
		vm := state.hud.Get()
		snap, ok := state.session.Snapshot()
		return vm.zone == protocol.ZoneDungeon && vm.isRaid && vm.raidBossIdx == 0 && ok && len(snap.Players) == 1
	}, "entering 10-player Raid Boss 1 without AI companions")
	if app.Find("id:raid-10man-frames") == nil || app.Find("id:boss-frame") == nil {
		t.Fatal("expected live 10-player raid frames and boss frame in Raid HUD")
	}
}

func TestMatchmakingDungeonRaidFinderAndCrossRealmUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "matchmaking-xrealm-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil
	}, "initial hub sync")

	// 1. Open Matchmaking Hub -> verify all 4 tabs exist.
	app.Press("id:dock-lfg")
	app.Advance(time.Second / 30)
	for i := range 4 {
		if app.Find(fmt.Sprintf("id:lfg-tab-%d", i)) == nil {
			t.Fatalf("missing matchmaking tab lfg-tab-%d", i)
		}
	}

	// 2. Switch to Cross-Realm Party tab (lfg-tab-2) -> filter Raid -> Join Cross-Realm 10-man Raid -> Auto-Fill -> Publish Listing!
	app.Press("id:lfg-tab-2")
	app.Advance(time.Second / 30)
	if app.Find("id:lfg-xrealm-view") == nil || app.Find("id:xr-listing-0") == nil || app.Find("id:xr-listing-3") == nil {
		t.Fatal("expected Cross-Realm premade group board with listings")
	}
	// The listings are AI practice squads: no realm chips, pings, or cross-realm directory claims.
	for _, txt := range app.Texts() {
		for _, banned := range []string{"战区", "实时互通", "-服务器", "跨服招募", "跨服入队"} {
			if strings.Contains(txt, banned) {
				t.Fatalf("practice squad tab still claims a cross-realm feature: %q contains %q", txt, banned)
			}
		}
		if strings.HasSuffix(txt, "ms") && strings.TrimRight(strings.TrimSuffix(txt, "ms"), "0123456789") == "" {
			t.Fatalf("practice squad tab still shows a fabricated ping %q", txt)
		}
		for _, l := range progression.CrossRealmListings {
			if txt == l.Realm {
				t.Fatalf("practice squad tab still shows the fabricated realm chip %q", txt)
			}
		}
	}
	if !strings.Contains(app.Find("id:xr-invite-hint").Text, "/invite 角色名") {
		t.Fatalf("invite hint = %q, want the plain character-name form", app.Find("id:xr-invite-hint").Text)
	}
	app.Press("id:xr-cat-3")
	app.Advance(time.Second / 30)
	if app.Exists("id:xr-listing-0") || !app.Exists("id:xr-listing-3") {
		t.Fatal("expected Raid category filter to hide 5-man listing 0 and keep Raid listing 3")
	}
	app.Press("id:xr-join-3")
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && pv.IsRaid && pv.Realm == progression.AICompanionRealm && !pv.CrossRealm
	}, "joining AI companion 10-player Raid premade squad")

	app.Press("id:xr-autofill-btn")
	waitFor(func() bool {
		pv := state.activeParty()
		return pv != nil && len(pv.Members) == 9
	}, "Cross-Realm Auto-Fill completing 10-player Raid roster")

	// There is no real cross-realm directory, so the practice tab offers no "publish recruitment" button.
	if app.Exists("id:xr-toggle-list-btn") {
		t.Fatal("the AI practice squad tab must not offer a cross-realm recruitment listing")
	}

	// 3. Switch to 团队查找器 tab (lfg-tab-1) -> start Random 10-Player Raid Finder queue!
	app.Press("id:lfg-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:raid-finder-bar") == nil || app.Find("id:lfg-raid-queue-btn") == nil {
		t.Fatal("expected Raid Finder bar and queue button in 团队查找器 tab")
	}
	app.Press("id:lfg-raid-queue-btn")
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateSearching && q.IsRaid && !q.CrossRealm
	}, "entering 10-player Raid Finder queue (no other real players online, so no cross-realm tag)")

	// 4. Wait for 10-player Ready Check -> verify 2-column 10-player Raid grid -> Accept -> Enter 10-man Raid! AI companions sit raids out, so with no other real players online the finder matches no teammates.
	waitFor(func() bool {
		q := state.activeQueue()
		return q != nil && q.State == protocol.QueueStateReady && q.IsRaid && len(q.Matched) == 0
	}, "10-player Cross-Realm Raid Finder Ready Check")
	app.Advance(time.Second / 30)
	if app.Find("id:ready-check-modal") == nil || app.Find("id:ready-check-raid-grid") == nil {
		t.Fatal("expected ready-check-modal with 10-player ready-check-raid-grid")
	}

	app.Press("id:ready-check-accept")
	waitFor(func() bool {
		vm := state.hud.Get()
		snap, ok := state.session.Snapshot()
		return vm.zone == protocol.ZoneDungeon && vm.isRaid && ok && len(snap.Players) == 1
	}, "entering the Raid via Raid Finder Ready Check without AI companions")
}

func TestEconomyCurrenciesAuctionTradeAndMailUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "economy-hub-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool { return state.activeEconomy() != nil }, "initial Economy sync")

	// 1. Open Economy Center -> verify all 4 tabs (拍卖行 / 货币账本 / 玩家交易 / 邮箱收发).
	app.Press("id:dock-auction")
	app.Advance(time.Second / 30)
	for i := range 4 {
		if app.Find(fmt.Sprintf("id:auction-tab-%d", i)) == nil {
			t.Fatalf("missing Economy tab auction-tab-%d", i)
		}
	}

	// 2. Tab 1 (货币账本): exchange Valor -> Gold (+120G).
	app.Press("id:auction-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:econ-currency-view") == nil || app.Find("id:econ-ex-btn-0") == nil {
		t.Fatal("expected currency ledger and exchange buttons")
	}
	goldPre := state.totalGold()
	valorPre := state.activeEconomy().Valor
	app.Press("id:econ-ex-btn-0")
	waitFor(func() bool {
		return state.totalGold() == goldPre+120 && state.activeEconomy().Valor == valorPre-50
	}, "Valor -> Gold currency exchange")

	// 3. Tab 0 (拍卖行): Post unbound Bag item into the shared Auction House (deposit charged) -> cancel it -> the item comes back by Mail.
	app.Press("id:auction-tab-0")
	app.Advance(time.Second / 30)
	app.Press("id:auction-sub-1")
	app.Advance(time.Second / 30)
	if app.Find("id:auction-post-btn-0") == nil {
		t.Fatal("expected unbound bag items in 寄售背包物品 sub-tab")
	}
	goldPrePost := state.totalGold()
	app.Press("id:auction-post-btn-0")
	waitFor(func() bool {
		ah := state.activeAuctions()
		return len(ah) > 0 && ah[0].IsMine && state.totalGold() < goldPrePost
	}, "posting bag item to Auction House with a deposit")
	if app.Exists("id:auction-settle-0") {
		t.Fatal("the fake NPC buyer settle button must be gone")
	}
	app.Press("id:auction-cancel-0")
	waitFor(func() bool {
		ms := state.activeMails()
		return len(ms) > 0 && strings.Contains(ms[0].Subject, "已下架退回") && ms[0].ItemID != ""
	}, "cancelling the listing returns the item by Mail")

	// 4. Tab 2 (玩家交易): Open trade with 铁砧-风鸣群岛 -> offer 50G + bag item -> Lock -> Confirm!
	app.Press("id:auction-tab-2")
	app.Advance(time.Second / 30)
	app.Press("id:trade-partner-0")
	waitFor(func() bool { return state.activeTrade() != nil }, "opening trade with 铁砧-风鸣群岛")
	app.Press("id:trade-gold-50")
	waitFor(func() bool {
		tr := state.activeTrade()
		return tr != nil && tr.MyGold == 50
	}, "adding 50G to trade offer")
	goldBeforeTrade := state.totalGold()
	app.Press("id:trade-lock-btn")
	waitFor(func() bool {
		tr := state.activeTrade()
		return tr != nil && tr.MyLocked && tr.PartnerLocked
	}, "locking both sides of trade")
	app.Press("id:trade-confirm-btn")
	waitFor(func() bool {
		return state.activeTrade() == nil && state.totalGold() == goldBeforeTrade-50
	}, "completing atomic trade")

	// 5. Tab 3 (邮箱收发): Claim All non-COD attachments, including the item returned by the cancelled listing. (There is no seeded gold mail any more, so the check is on the returned item.)
	app.Press("id:auction-tab-3")
	app.Advance(time.Second / 30)
	app.Press("id:econ-mail-claim-all-btn")
	waitFor(func() bool {
		for _, m := range state.activeMails() {
			if m.CODGold == 0 && !m.Claimed && (m.ItemID != "" || m.Gold > 0 || m.Crystals > 0) {
				return false
			}
		}
		return true
	}, "Claim All Mail attachments")
}

func TestProfessionsGatheringAlchemyBlacksmithEngineeringCookingUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "professions-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool { return state.activeProfessions() != nil }, "initial Professions sync")

	// 1. Open Professions Workshop via hud-prof-btn -> verify every profession tab exists. The workshop lists 16 gather nodes and 48 recipes, so give its first layout a few frames before pressing inside it.
	app.Press("id:hud-prof-btn")
	for range 6 {
		app.Advance(time.Second / 30)
	}
	if app.Find("id:prof-modal") == nil {
		t.Fatal("expected prof-modal to open")
	}
	for i := range int(data.ProfessionCount) {
		if app.Find(fmt.Sprintf("id:prof-tab-%d", i)) == nil {
			t.Fatalf("missing profession tab prof-tab-%d", i)
		}
	}

	// 2. Tab 0 (野外采集): the server only harvests nodes within reach, so a remote press on Ore Vein (0) is refused; teleport to the Sanctuary statue next to Herb Patch (1), harvest it, then spend today's single node refresh.
	// A frame can drain several profiles. Only the system chat retains the refusal when a later update replaces LastNotice.
	chatBefore := state.localChatVer
	app.Press("id:gather-btn-0")
	waitFor(func() bool {
		lines := state.localSysChat
		added := min(state.localChatVer-chatBefore, uint64(len(lines)))
		for _, line := range lines[len(lines)-int(added):] {
			if strings.Contains(line.text, world.GatherNodes[0].Name) && strings.Contains(line.text, "太远") {
				return true
			}
		}
		return false
	}, "remote gather on Ore Vein node 0 refused")
	if pv := state.activeProfessions(); pv == nil || pv.GatheredMask&1 != 0 {
		t.Fatal("expected Ore Vein node 0 to remain available after the refusal")
	}
	_ = state.session.SendCommand(protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: 0})
	waitFor(func() bool {
		herb := world.GatherNodes[1]
		for _, pl := range state.lastSnap.Players {
			if pl.PeerID == state.session.PeerID() {
				dx, dz := pl.X-herb.X, pl.Z-herb.Z
				return dx*dx+dz*dz <= 4*4
			}
		}
		return false
	}, "teleporting to the Sanctuary statue")
	herbBefore := state.bagItemCount("sunleaf-herb")
	app.Press("id:gather-btn-1")
	waitFor(func() bool {
		pv := state.activeProfessions()
		return pv != nil && pv.TotalGathered >= 1 && state.bagItemCount("sunleaf-herb") > herbBefore
	}, "harvesting Herb Patch node 1")
	app.Press("id:prof-refresh-nodes-btn")
	waitFor(func() bool {
		pv := state.activeProfessions()
		return pv != nil && pv.GatheredMask == 0 && pv.GatherResetUsed
	}, "refreshing all gather nodes")

	// The starter pouch holds 4 iron ore but the Blacksmithing, Engineering and Artificing crafts below need 6, so walk east from the statue to the Ore Vein (node 0) and harvest it in range.
	app.Press("id:prof-close")
	app.Advance(time.Second / 30)
	ore := world.GatherNodes[0]
	nearOre := func() bool {
		for _, pl := range state.lastSnap.Players {
			if pl.PeerID == state.session.PeerID() {
				dx, dz := pl.X-ore.X, pl.Z-ore.Z
				return dx*dx+dz*dz <= 3*3
			}
		}
		return false
	}
	app.KeyDown("d")
	waitFor(nearOre, "walking east to the Ore Vein")
	app.KeyUp("d")
	app.Press("id:hud-prof-btn")
	app.Advance(time.Second / 30)
	app.Press("id:prof-tab-0")
	app.Advance(time.Second / 30)
	oreBefore := state.bagItemCount("iron-ore")
	app.Press("id:gather-btn-0")
	waitFor(func() bool {
		pv := state.activeProfessions()
		return pv != nil && pv.TotalGathered >= 2 && state.bagItemCount("iron-ore") > oreBefore
	}, "harvesting Ore Vein node 0 in range")

	// 3. Craft across all 5 crafting tabs: Alchemy(0), Blacksmithing(4), Engineering(8), Cooking(12), Artificing(16)!
	craftSteps := []struct {
		tab    int
		recipe int
	}{
		{1, 0},
		{2, 4},
		{3, 8},
		{4, 12},
		{5, 16},
	}
	for idx, cs := range craftSteps {
		app.Press(fmt.Sprintf("id:prof-tab-%d", cs.tab))
		app.Advance(time.Second / 30)
		app.Press(fmt.Sprintf("id:prof-craft-%d", cs.recipe))
		wantTotal := uint32(idx + 1)
		waitFor(func() bool {
			pv := state.activeProfessions()
			return pv != nil && pv.TotalCrafted >= wantTotal
		}, fmt.Sprintf("crafting profession tab %d recipe %d", cs.tab, cs.recipe))
	}

	// 4. Master Training on Blacksmithing (tab 2) -> raises skill level to Lv.2+!
	app.Press("id:prof-tab-2")
	app.Advance(time.Second / 30)
	app.Press("id:prof-train-btn")
	waitFor(func() bool {
		pv := state.activeProfessions()
		return pv != nil && pv.Levels[2] >= 2
	}, "Blacksmithing master training to Lv.2+")

	// 5. Select Specialization Branch 1 on Blacksmithing & verify synced Spec + UI filters + Gather tracking pin!
	app.Press("id:prof-spec-1")
	waitFor(func() bool {
		pv := state.activeProfessions()
		return pv != nil && pv.Specs[2] == 1
	}, "selecting Blacksmithing Spec 1")

	app.Press("id:prof-tab-0")
	app.Advance(time.Second / 30)
	app.Press("id:gather-track-0")
	app.Advance(time.Second / 30)
	if !state.mapPinActive.Get() {
		t.Fatal("expected gather-track-0 to activate world map exploration pin")
	}

	// Verify the profession artwork resolves to the registered item image.
	for _, id := range []string{"flask-arcane", "whetstone-star", "arcane-bomb", "rocket-boots", "cooked-skewers", "feast-royal"} {
		src := itemIconSource(id)
		if src.Pixels == nil || src.Pixels != artImageSource(itemIconFiles[id]).Pixels {
			t.Fatalf("expected dedicated artwork for %q", id)
		}
	}
}

func TestPetSystemBattlePetsHunterBeastsAndSummonsUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "pets-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool { return state.activePetView() != nil }, "initial PetSystemView sync")

	// 1. Open Pet & Summon Center via hud-pet-btn -> verify all 3 tabs mount cleanly.
	app.Press("id:hud-pet-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:pet-modal") == nil {
		t.Fatal("expected pet-modal to open")
	}
	for i := range 3 {
		if app.Find(fmt.Sprintf("id:pet-tab-%d", i)) == nil {
			t.Fatalf("missing pet tab pet-tab-%d", i)
		}
	}

	// 2. Tab 0 (战斗宠物): summon starter 星光幼狐 (#1), feed once, and win a live Pet Duel!
	app.Press("id:pet-bp-summon-1")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.ActiveBattlePet == 1
	}, "summoning starter Battle Pet #1")

	app.Press("id:pet-bp-feed-1")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.BattleXPs[0] >= 40
	}, "feeding starter Battle Pet #1")

	app.Press("id:pet-duel-start-0")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.Duel != nil && pv.Duel.Outcome == 0
	}, "starting wild Pet Battle Duel #0")

	if app.Find("id:pet-duel-arena") == nil || app.Find("id:pet-duel-move-1") == nil {
		t.Fatal("expected live pet-duel-arena & move buttons to render")
	}
	for range 8 {
		pv := state.activePetView()
		if pv != nil && pv.Duel != nil && pv.Duel.Outcome != 0 {
			break
		}
		app.Press("id:pet-duel-move-1")
		app.Advance(time.Second / 30)
		time.Sleep(15 * time.Millisecond)
	}
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.DuelWins >= 1
	}, "winning Battle Pet Duel #0")

	app.Press("id:pet-duel-flee")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.Duel == nil
	}, "clearing completed duel panel")

	// Verify 4th wild duel opponent card & treat button are mounted in Tab 0 before switching tabs.
	if app.Find("id:pet-duel-start-3") == nil || app.Find("id:pet-bp-treat-1") == nil {
		t.Fatal("expected 4th wild duel opponent (pet-duel-start-3) and cooking treat button (pet-bp-treat-1) in Tab 0")
	}

	// 3. Tab 1 (猎人战兽): summon starter 霜牙战狼 (#1), switch stance to 防御, click 释放特技 & 治疗战兽!
	app.Press("id:pet-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:pet-beast-summon-1")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.ActiveBeast == 1
	}, "summoning Hunter Beast #1")

	app.Press("id:pet-stance-1")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.BeastStance == protocol.BeastStanceDefensive
	}, "switching Hunter Beast stance to Defensive")

	app.Press("id:pet-cmd-special")
	app.Press("id:pet-cmd-mend")
	app.Advance(time.Second / 30)

	// 4. Tab 2 (战斗召唤): cast 星穹水元素 (0) & 奥术机枪炮台 (1), verify live cooldowns + 3D snapshot entities + HUD strip!
	app.Press("id:pet-tab-2")
	app.Advance(time.Second / 30)
	app.Press("id:pet-summon-cast-0")
	app.Press("id:pet-summon-cast-1")
	waitFor(func() bool {
		pv := state.activePetView()
		vm := state.hud.Get()
		return pv != nil && pv.SummonCDs[0] > 0 && pv.SummonCDs[1] > 0 && vm.activeSummonCount == 2
	}, "casting 2 active Combat Summons into Snapshot.Pets")

	// Close modal and verify live HUD Hunter Beast & Summon Control Strip is visible!
	app.Press("id:pet-close")
	app.Advance(time.Second / 30)
	if app.Find("id:hud-pet-bar") == nil || app.Find("id:hud-beast-atk") == nil || app.Find("id:hud-sum-2") == nil {
		t.Fatal("expected live hud-pet-bar with quick beast commands and quick summon pills on main HUD")
	}
	// Click quick-summon pill hud-sum-2 (圣泉治疗图腾) directly from main HUD!
	app.Press("id:hud-sum-2")
	waitFor(func() bool {
		pv := state.activePetView()
		return pv != nil && pv.SummonCDs[2] > 0
	}, "casting 圣泉治疗图腾 via HUD quick summon pill hud-sum-2")
}

func TestAchievementTitlesExplorationAndStatsUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "ach-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool { return state.activeAchView() != nil }, "initial AchievementSystemView sync")

	// 1. Open Achievement & Title Hall via hud-ach-btn -> verify all 4 tabs mount cleanly.
	app.Press("id:hud-ach-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:ach-modal") == nil {
		t.Fatal("expected ach-modal to open")
	}
	for i := range 4 {
		if app.Find(fmt.Sprintf("id:ach-tab-%d", i)) == nil {
			t.Fatalf("missing achievement tab ach-tab-%d", i)
		}
	}

	// 2. Tab 0: Claim starter achievement #6 (整装待发) via ach-claim-all & test category filter pill.
	goldBefore := state.profileSig.Get().Gold
	app.Press("id:ach-claim-all")
	waitFor(func() bool {
		ac := state.activeAchView()
		return ac != nil && ac.ClaimedMask&(1<<6) != 0 && state.profileSig.Get().Gold > goldBefore
	}, "claiming starter achievement via ach-claim-all")

	app.Press("id:ach-cat-2") // 战斗 category filter
	app.Advance(time.Second / 30)
	if app.Find("id:ach-card-1") == nil {
		t.Fatal("expected combat achievement card ach-card-1 under 战斗 filter")
	}
	app.Press("id:ach-cat-0") // reset to 全部
	app.Advance(time.Second / 30)

	// 3. Tab 1: Equip unlocked Title #1 (风起旅者) -> verify ActiveTitle == 1 and Title reflected in live snapshot!
	app.Press("id:ach-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:ach-title-equip-1")
	waitFor(func() bool {
		ac := state.activeAchView()
		if ac == nil || ac.ActiveTitle != 1 {
			return false
		}
		for _, pl := range state.lastSnap.Players {
			if pl.PeerID == state.session.PeerID() && pl.TitleID == 1 {
				return true
			}
		}
		return false
	}, "equipping Title #1 and replicating TitleID in snapshot")

	// 4. Tab 2: Continent Exploration -> verify all 4 biome cards & milestone buttons mount.
	app.Press("id:ach-tab-2")
	app.Advance(time.Second / 30)
	for b := range 4 {
		if app.Find(fmt.Sprintf("id:ach-biome-%d", b)) == nil {
			t.Fatalf("missing biome exploration card ach-biome-%d", b)
		}
	}

	// 5. Tab 3: Career Statistics -> verify all 4 stat cards mount cleanly.
	app.Press("id:ach-tab-3")
	app.Advance(time.Second / 30)
	for _, id := range []string{"id:ach-stats-combat", "id:ach-stats-explore", "id:ach-stats-life", "id:ach-stats-wealth"} {
		if app.Find(id) == nil {
			t.Fatalf("missing career statistics card %s", id)
		}
	}

	app.Press("id:ach-close")
	app.Advance(time.Second / 30)
}

func TestEventSystemFestivalWorldEventsAndSeasonPassUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "events-ui-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool { return state.activeEventView() != nil && state.hud.Get().weActive }, "initial EventSystemView and live World Event sync")

	// Live World Event tracker banner is visible on main HUD in Hub.
	if app.Find("id:hud-we-banner") == nil || app.Find("id:hud-event-btn") == nil {
		t.Fatal("expected hud-we-banner and hud-event-btn on main Hub HUD")
	}

	// 1. Open Event Center via hud-event-btn -> verify all 3 tabs mount.
	app.Press("id:hud-event-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:event-modal") == nil {
		t.Fatal("expected event-modal to open")
	}
	for i := range 3 {
		if app.Find(fmt.Sprintf("id:event-tab-%d", i)) == nil {
			t.Fatalf("missing event tab event-tab-%d", i)
		}
	}

	// 2. Tab 0 (节日活动): Day 1 Check-in, Blessing, claim Quest #0, and buy Shop #0!
	app.Press("id:event-fest-checkin")
	app.Press("id:event-fest-bless")
	waitFor(func() bool {
		ev := state.activeEventView()
		return ev != nil && ev.CheckInDays == 1 && ev.FestQuestProg[0] >= 1
	}, "claiming Festival Day 1 check-in and blessing")

	app.Press("id:event-fest-claim-0")
	waitFor(func() bool {
		ev := state.activeEventView()
		return ev != nil && ev.FestQuestClaimedMask&1 != 0 && ev.FestivalTokens >= 50
	}, "claiming Festival quest #0")

	app.Press("id:event-shop-buy-0")
	waitFor(func() bool {
		ev := state.activeEventView()
		return ev != nil && ev.FestivalTokens == 15
	}, "buying Festival shop item #0")

	// 3. Tab 1 (世界事件): verify active banner & all 3 World Event cards mount.
	app.Press("id:event-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:event-we-active-banner") == nil || app.Find("id:event-we-card-2") == nil {
		t.Fatal("expected active World Event banner and 3 event cards in Tab 1")
	}

	// 4. Tab 2 (赛季活动): claim unlocked Season Pass rewards via event-pass-claim-all!
	app.Press("id:event-tab-2")
	app.Advance(time.Second / 30)
	if app.Find("id:event-season-banner") == nil || app.Find("id:event-pass-tier-9") == nil {
		t.Fatal("expected Season banner and 10 Season Pass tiers in Tab 2")
	}
	app.Press("id:event-pass-claim-all")
	waitFor(func() bool {
		ev := state.activeEventView()
		return ev != nil && ev.SeasonPassClaimedMask&0x03 == 0x03
	}, "claiming unlocked Season Pass Lv.1-2 rewards")

	app.Press("id:event-close")
	app.Advance(time.Second / 30)
}

func TestUISystemActionBarMinimapCharacterAddonsAndKeybinds(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "ui-sys-room",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool { return state.hasSnap && state.hasLastProfile }, "initial Hub sync")

	// 1. Minimap upgraded controls: live coords, zoom in/out, rotate toggle, and layer filter popover!
	if app.Find("id:minimap-coords") == nil || app.Find("id:minimap-zoom-in") == nil || app.Find("id:minimap-rotate-btn") == nil {
		t.Fatal("expected upgraded minimap controls (coords, zoom, rotate)")
	}
	app.Press("id:minimap-zoom-in")
	app.Advance(time.Second / 30)
	if state.minimapZoom.Get() <= 1.2 {
		t.Fatalf("expected minimap zoom > 1.2 after zoom-in, got %v", state.minimapZoom.Get())
	}
	app.Press("id:minimap-rotate-btn")
	app.Advance(time.Second / 30)
	if !state.minimapRotate.Get() {
		t.Fatal("expected minimap rotate mode toggled on")
	}
	app.Press("id:minimap-filter-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:minimap-filter-popover") == nil {
		t.Fatal("expected minimap filter popover to open")
	}
	app.Press("id:mm-flt-mobs")
	app.Advance(time.Second / 30)
	if state.minimapFilters.Get()&mmFilterMobs != 0 {
		t.Fatal("expected mm-flt-mobs to toggle mob tracking off")
	}
	app.Press("id:minimap-filter-btn")
	app.Advance(time.Second / 30)

	// 2. Action Bar Page Switcher & Lock toggle!
	if app.Find("id:hud-bar-page") == nil || app.Find("id:hud-bar-lock") == nil {
		t.Fatal("expected Action Bar page switcher & lock buttons")
	}
	app.Press("id:hud-bar-page")
	app.Advance(time.Second / 30)
	if state.actionBarPage.Get() != 1 || app.Find("id:hud-extra-bar") == nil {
		t.Fatal("expected switching Action Bar to page 2 to reveal hud-extra-bar")
	}
	app.Press("id:hud-bar-lock")
	app.Press("id:hud-bar-page") // should stay locked on page 2
	app.Advance(time.Second / 30)
	if state.actionBarPage.Get() != 1 {
		t.Fatal("expected locked Action Bar to block accidental page switch")
	}
	app.Press("id:hud-bar-lock")
	app.Press("id:hud-bar-page")
	app.Advance(time.Second / 30)

	// 3. UI Addon & Keybind Center (hud-addon-btn): toggle ExtraBar, MiniDPS, SysMonitor & test live keybind rebinding!
	app.Press("id:hud-addon-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:addon-modal") == nil {
		t.Fatal("expected addon-modal to open")
	}
	app.Press("id:addon-enable-all")
	app.Advance(time.Second / 30)
	if !state.addonEnabled(AddonExtraBar) || !state.addonEnabled(AddonMiniDPS) || !state.addonEnabled(AddonSysMonitor) {
		t.Fatal("expected addon-enable-all to activate ExtraBar, MiniDPS, and SysMonitor")
	}

	// Tab 1: Customizable Keybinds -> apply Compact preset & rebind skill1 -> verify live conflict swap & reset!
	app.Press("id:addon-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:kb-preset-compact")
	app.Advance(time.Second / 30)
	if state.keybindDisplay("skill5") != "Q" || state.keybindDisplay("skill6") != "R" {
		t.Fatalf("expected compact preset skill5=Q skill6=R, got %s %s", state.keybindDisplay("skill5"), state.keybindDisplay("skill6"))
	}
	app.Press("id:kb-reset-all")
	app.Advance(time.Second / 30)
	if state.keybindDisplay("skill5") != "5" || state.keybindDisplay("use_hp") != "Q" {
		t.Fatalf("expected default keybind reset, got skill5=%s use_hp=%s", state.keybindDisplay("skill5"), state.keybindDisplay("use_hp"))
	}
	state.rebindAction("skill1", "j")
	app.Advance(time.Second / 30)
	if state.keybindDisplay("skill1") != "J" {
		t.Fatalf("expected custom rebind skill1=J, got %s", state.keybindDisplay("skill1"))
	}
	state.applyKeybindPreset(false)

	// Tab 2: Layout config
	app.Press("id:addon-tab-2")
	app.Advance(time.Second / 30)
	if app.Find("id:layout-mm-rot") == nil || app.Find("id:layout-extrabar") == nil {
		t.Fatal("expected Action Bar & Minimap layout controls in addon-tab-2")
	}
	app.Press("id:addon-close")
	app.Advance(time.Second / 30)

	// Verify live HUD plugin widgets are mounted on the main HUD!
	if app.Find("id:hud-extra-bar") == nil || app.Find("id:hud-addon-minidps") == nil || app.Find("id:hud-addon-sysmon") == nil {
		t.Fatal("expected live ExtraBar, MiniDPS, and SysMonitor HUD widgets when enabled")
	}

	// 4. Character Panel upgraded Combat Score & Gear Loadout Preset save/load (Tab 1 = 属性)!
	app.Press("id:dock-char")
	app.Advance(time.Second / 30)
	app.Press("id:char-tab-1")
	app.Advance(time.Second / 30)
	if app.Find("id:char-combat-score") == nil || app.Find("id:char-preset-save-0") == nil {
		t.Fatal("expected upgraded Character Panel combat score and gear loadout preset controls")
	}
	app.Press("id:char-preset-save-0")
	app.Advance(time.Second / 30)
	if !state.gearPresets[0].Saved {
		t.Fatal("expected Gear Preset 1 marked saved after pressing char-preset-save-0")
	}
	app.Press("id:char-preset-load-0")
	app.Advance(time.Second / 30)
}

func TestOpsSystemGMAnnounceReportBanAntiCheatAndMallUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "ops-ui-test",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.liveOpsView() != nil
	}, "initial Hub + Ops sync")

	// 1. Live HUD Announcement Ticker & hud-ops-btn
	if app.Find("id:hud-announcement-bar") == nil || app.Find("id:hud-ops-btn") == nil {
		t.Fatal("expected hud-announcement-bar and hud-ops-btn on live HUD")
	}

	// 2. Open Ops Center -> Tab 0 (Announcements + Gift Code redeem)
	app.Press("id:hud-ops-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:ops-modal") == nil {
		t.Fatal("expected ops-modal to open")
	}
	app.Press("id:ops-gift-0")
	waitFor(func() bool {
		ops := state.liveOpsView()
		return ops != nil && ops.GiftRedeemedMask&1 != 0
	}, "gift code 0 redemption")

	// 3. Tab 1 (Player Reports): select target 2 + reason 1 and submit report
	app.Press("id:ops-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:ops-rep-target-2")
	app.Press("id:ops-rep-reason-1")
	app.Advance(time.Second / 30)
	prevReps := len(state.liveOpsView().Reports)
	app.Press("id:ops-rep-submit")
	waitFor(func() bool {
		ops := state.liveOpsView()
		return ops != nil && len(ops.Reports) > prevReps
	}, "player report submission")

	// 4. Tab 2 (Anti-Cheat & Bans): trigger probe -> clear -> toggle ban on target 1
	app.Press("id:ops-tab-2")
	app.Advance(time.Second / 30)
	app.Press("id:ops-ac-probe")
	waitFor(func() bool {
		ops := state.liveOpsView()
		return ops != nil && ops.AntiCheatScore > 0
	}, "anti-cheat probe risk score increase")
	app.Press("id:ops-ac-clear")
	waitFor(func() bool {
		ops := state.liveOpsView()
		return ops != nil && ops.AntiCheatScore == 0
	}, "anti-cheat risk score reset")
	app.Press("id:ops-ban-toggle-1")
	waitFor(func() bool {
		banned, _, _ := opsFindBanState(state.liveOpsView(), "霜语·暗星")
		return banned
	}, "GM ban toggle on target 1")

	// 5. Tab 3 (GM Console): +500 Crystals + broadcast announcement #2
	app.Press("id:ops-tab-3")
	app.Advance(time.Second / 30)
	crystBefore := state.crystals.Get()
	app.Press("id:ops-gm-crystals")
	waitFor(func() bool { return state.crystals.Get() >= crystBefore+500 }, "GM +500 crystals")
	app.Press("id:ops-gm-ann-2")
	waitFor(func() bool {
		an, ok := state.latestAnnouncement()
		return ok && an.Title == "紧急补偿发放公告"
	}, "GM broadcast announcement #2")

	// 6. Jump to Shop Tab 3 (Featured Mall Packs) and buy Pack 0
	app.Press("id:ops-tab-0")
	app.Advance(time.Second / 30)
	app.Press("id:ops-open-mall")
	app.Advance(time.Second / 30)
	if app.Find("id:shop-modal") == nil || app.Find("id:mall-pack-buy-0") == nil {
		t.Fatal("expected shop-modal Tab 3 Featured Mall Packs")
	}
	app.Press("id:mall-pack-buy-0")
	waitFor(func() bool {
		ops := state.liveOpsView()
		return ops != nil && ops.MallBoughtMask&1 != 0
	}, "Mall Pack 0 purchase")
}

func TestRealmHallPvPFactionsHomesteadLeaderboardCodexUI(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "realm-ui-test",
			name:          "星澜",
			classIdx:      0,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		for range 120 {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor(func() bool {
		return state.hasSnap && state.hasLastProfile && state.liveRealmView() != nil
	}, "initial Hub + Realm sync")

	// 1. Open Realm Hall (F9 / hud-realm-btn) -> Tab 0 (PvP)
	if app.Find("id:hud-realm-btn") == nil {
		t.Fatal("expected hud-realm-btn on HUD")
	}
	app.Press("id:hud-realm-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:realm-modal") == nil {
		t.Fatal("expected realm-modal to open")
	}
	// Battleground joins the real server queue (no instant dice-roll win); leaving clears it.
	app.Press("id:realm-pvp-bg")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && p.Social != nil && p.Social.PvPQueue == 2 && app.Exists("id:realm-pvp-queue-status")
	}, "Battleground queue")
	if rm := state.liveRealmView(); rm.BGWins != 0 {
		t.Fatalf("queueing must not award a battleground win, got %d", rm.BGWins)
	}
	app.Press("id:realm-pvp-leave-queue")
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && p.Social != nil && p.Social.PvPQueue == 0
	}, "leaving the PvP queue")

	// 2. Tab 1 (Factions): Donate + Claim Friendly reward
	app.Press("id:realm-tab-1")
	app.Advance(time.Second / 30)
	app.Press("id:realm-fac-donate-0")
	waitFor(func() bool {
		rm := state.liveRealmView()
		return rm != nil && rm.FactionRep[0] >= 300
	}, "Faction 0 Friendly rep")
	app.Press("id:realm-fac-claim-0-0")
	waitFor(func() bool {
		rm := state.liveRealmView()
		return rm != nil && rm.FactionClaimedMask&1 != 0
	}, "Faction 0 tier 0 claim")

	// 3. Tab 2 (Starlight Homestead): Build Facility 0 + Harvest + Rested Buff
	app.Press("id:realm-tab-2")
	app.Advance(time.Second / 30)
	app.Press("id:realm-home-build-0")
	app.Press("id:realm-home-harvest")
	app.Press("id:realm-home-rest")
	waitFor(func() bool {
		rm := state.liveRealmView()
		return rm != nil && rm.HomeFurniture[0] >= 1 && rm.HomeHarvestCount >= 1
	}, "Homestead build & harvest")

	// 4. Tab 3 (Leaderboards): Switch board + Claim weekly reward
	app.Press("id:realm-tab-3")
	app.Advance(time.Second / 30)
	app.Press("id:realm-lb-1")
	// The boards come from the server's leaderboard cache built from real characters; this character is ranked once it refreshes.
	waitFor(func() bool {
		p := state.profileSig.Get()
		return p != nil && p.Social != nil && p.Social.BoardRanks[1] > 0 && len(p.Social.Leaderboards[1]) > 0 && app.Exists("id:realm-lb-row-0")
	}, "server leaderboard rows")
	app.Press("id:realm-lb-claim")
	waitFor(func() bool {
		rm := state.liveRealmView()
		return rm != nil && rm.WeeklyRankClaimed
	}, "Weekly leaderboard reward claim")

	// 5. Tab 4 (Bestiary Codex): Study entry 0
	app.Press("id:realm-tab-4")
	app.Advance(time.Second / 30)
	app.Press("id:realm-codex-study-0")
	waitFor(func() bool {
		rm := state.liveRealmView()
		return rm != nil && rm.CodexClaimedMask&1 != 0
	}, "Codex entry 0 study")

	// 6. Character Panel Tab 2 (Reputation) shows real Faction Reputation + Jump Button
	app.Press("id:realm-close")
	app.Press("id:dock-char")
	app.Advance(time.Second / 30)
	app.Press("id:char-tab-2")
	app.Advance(time.Second / 30)
	if app.Find("id:char-rep-open-realm") == nil {
		t.Fatal("expected real Faction Reputation panel with char-rep-open-realm in Character Panel Tab 2")
	}
}

func startHubNoticeApp(t *testing.T, room string) (*nsgotest.App, *clientApp, func(func() bool, string)) {
	t.Helper()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          room,
			name:          "星澜",
			classIdx:      2,
			fillBots:      true,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	waitFor(func() bool { return state.hasSnap && state.activeEconomy() != nil }, "initial hub sync with the server Economy view")
	return app, state, waitFor
}

func localSysChatContains(state *clientApp, sub string) bool {
	for _, it := range state.localSysChat {
		if strings.Contains(it.text, sub) {
			return true
		}
	}
	return false
}

func TestServerNoticeShowsInSystemChatAndToast(t *testing.T) {
	app, state, waitFor := startHubNoticeApp(t, "server-notice-room")

	// A buyout of a listing index past the shown page is refused by the server; the refusal must reach the player.
	bad := uint8(len(state.activeEconomy().Auctions))
	if bad >= protocol.MaxAuctionListings {
		t.Fatalf("auction page unexpectedly full (%d rows)", bad)
	}
	state.sendEconomyCmd(protocol.EconActBuyoutBase + bad)
	waitFor(func() bool { return localSysChatContains(state, "无效的拍卖条目") }, "the refused buyout in system chat")
	waitFor(func() bool {
		v := app.Find("id:notice-toast-text")
		return v != nil && strings.Contains(v.Text, "无效的拍卖条目")
	}, "the refused buyout as a HUD toast")
	state.noticeToastUntil = time.Now().Add(-time.Second)
	waitFor(func() bool { return !app.Exists("id:notice-toast") }, "the notice toast timing out")

	// Joining a queue adds no optimistic local success line: only the server's notice reports it.
	chatBefore := len(state.localSysChat)
	state.startDungeonQueue(0, 0)
	if len(state.localSysChat) != chatBefore {
		t.Fatalf("starting a queue must not add a local success line, got %+v", state.localSysChat[chatBefore:])
	}
	waitFor(func() bool { return localSysChatContains(state, "已加入匹配队列") }, "the server's translated queue notice in system chat")
}

func TestZhNoticeTranslatesRemainingServerNotices(t *testing.T) {
	cases := map[string]string{
		"Unlocked mount: 风语狼":                                     "已解锁坐骑：风语狼",
		"Unlocked 风起地":                                            "已解锁传送锚点：风起地",
		"Unlocked and equipped new outfit":                        "已解锁并穿戴新时装",
		"Selected mount: 风语狼":                                     "已选择坐骑：风语狼",
		"Summoned mount: 风语狼 (+60% speed)":                        "已召唤坐骑：风语狼（移速 +60%）",
		"Collected 灵种 (+10 Max Stamina)":                          "已收集 灵种（最大体力 +10）",
		"Queued for Random 10-Player Raid (Cross-Realm) (Heroic)": "已加入匹配队列：随机 10 人团队副本（英雄）",
		"Queued for Dungeon (Mythic Ascent)":                      "已加入匹配队列：地下城（史诗秘境）",
		"Cancelled buff: 狂战合剂":                                    "已取消增益：狂战合剂",
		"Salvaged 3 gear (+30g, +6 shards)":                       "已分解 3 件装备（+30 金币，+6 以太碎片）",
		"Chest: +50G +3 Shards":                                   "开启宝箱：+50 金币，+3 以太碎片",
		"Recruited 2 Trinity companion(s)":                        "已招募 2 名铁三角同伴",
		"Loot mode: Need Before Greed":                            "拾取模式：需求优先",
		"Left dungeon matchmaking queue":                          "已退出地下城匹配队列",
		"Mounts cannot be summoned inside dungeons":               "副本内无法召唤坐骑",
	}
	for raw, want := range cases {
		if got := zhNotice(raw); got != want {
			t.Errorf("zhNotice(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{"Upgraded 圣盾猛击 to Lv.3", "Enhanced slot +4", "Equipped 2 upgrade(s)", "Need more Gold or Aether Shards to upgrade skill", "Ready check complete: all members ready!"} {
		got := zhNotice(raw)
		for _, r := range got {
			if r < 0x80 && (r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') && !strings.Contains(got, "Lv.") {
				t.Errorf("zhNotice(%q) = %q still shows English", raw, got)
				break
			}
		}
	}
}

func TestChatTabsFilterByChannelAndRouteParty(t *testing.T) {
	items := buildChatItems([]protocol.ChatMessage{
		{Sender: "白芷", Text: "附近有人吗", Channel: protocol.ChatChannelSay},
		{Sender: "铁砧", Text: "开怪了", Channel: protocol.ChatChannelParty},
		{Sender: "月见草", Text: "收材料", Channel: protocol.ChatChannelWorld},
		{Text: "白芷 rolls 42 (1-100)", System: true},
	})
	party := chatRowsForTab(chatTabParty, items, []string{"暴击 120"}, 6)
	if len(party) != 1 || party[0].text != "开怪了" {
		t.Fatalf("小队 tab must show only party-channel lines, got %+v", party)
	}
	if got := chatRowText(party[0]); got != "[队伍] 铁砧：开怪了" {
		t.Fatalf("party line = %q, want the channel-tagged sender label alone", got)
	}
	if got := chatRowText(items[0]); got != "白芷：附近有人吗" {
		t.Fatalf("say line = %q, want no channel tag", got)
	}
	if got := chatRowText(items[2]); got != "[世界] 月见草：收材料" {
		t.Fatalf("world line = %q", got)
	}
	if all := chatRowsForTab(chatTabAll, items, []string{"暴击 120"}, 6); len(all) != 5 {
		t.Fatalf("综合 tab = %d rows, want every line plus combat", len(all))
	}
	for _, tab := range []int{chatTabAll, chatTabParty, chatTabCombat} {
		empty := chatRowsForTab(tab, nil, nil, 6)
		if len(empty) != 1 || chatRowText(empty[0]) != chatEmptyHint {
			t.Fatalf("empty tab %d = %+v, want only the input hint", tab, empty)
		}
	}
	if !chatTabSendsParty(chatTabParty, "集合") || chatTabSendsParty(chatTabParty, "/roll") || chatTabSendsParty(chatTabAll, "集合") {
		t.Fatal("only plain text typed in the 小队 tab goes to the party channel")
	}
}

func TestClientBuildVersionMatchesNsgoYAML(t *testing.T) {
	raw, err := os.ReadFile("nsgo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "version:"); ok {
			if got := strings.Trim(strings.TrimSpace(v), `"'`); got != clientBuildVersion {
				t.Fatalf("nsgo.yaml version %q != clientBuildVersion %q", got, clientBuildVersion)
			}
			return
		}
	}
	t.Fatal("nsgo.yaml has no version")
}

func TestHUDPartyInvitePromptAnswersThroughChatCommands(t *testing.T) {
	app, state, waitFor := startHubNoticeApp(t, "party-invite-prompt-room")
	if app.Exists("id:hud-party-invite") {
		t.Fatal("no invite prompt without a pending invite")
	}
	showInvite := func() {
		p := *state.profileSig.Get()
		sv := protocol.SocialView{}
		if p.Social != nil {
			sv = *p.Social
		}
		sv.PartyInviteFrom = "苍羽"
		p.Social = &sv
		state.profileSig.Set(&p)
		app.Advance(time.Second / 30)
	}
	showInvite()
	if v := app.Find("id:hud-party-invite-text"); v == nil || v.Text != "苍羽 邀请你加入队伍" {
		t.Fatalf("expected the party invite prompt, got %+v", v)
	}
	if !app.Exists("id:hud-party-invite-accept") || !app.Exists("id:hud-party-invite-decline") {
		t.Fatal("expected 接受 / 拒绝 buttons on the invite prompt")
	}
	// The synthetic invite is unknown to the server, so its reply to /accept proves the command was sent.
	chatHas := func(sub string) bool {
		for _, m := range state.session.ChatLog() {
			if strings.Contains(m.Text, sub) {
				return true
			}
		}
		return false
	}
	app.Press("id:hud-party-invite-accept")
	waitFor(func() bool { return chatHas("没有待处理的组队邀请") }, "the server answering /accept")
	if !socialViewsEqual(&protocol.SocialView{}, &protocol.SocialView{}) || socialViewsEqual(&protocol.SocialView{}, &protocol.SocialView{PartyInviteFrom: "苍羽"}) {
		t.Fatal("a pending invite alone must change the profile signal")
	}
}

func TestMailSelectionByIDAndComposeRules(t *testing.T) {
	inbox := []protocol.MailView{{ID: 101, Subject: "欢迎"}, {ID: 102, Subject: "拍卖成交", ItemID: "aether-shard", ItemCount: 4}}
	idx, m, ok := mailByID(inbox, 102)
	if !ok || idx != 1 || m.Subject != "拍卖成交" {
		t.Fatalf("mailByID = %d %+v %v", idx, m, ok)
	}
	// A new letter arriving at the top keeps the selection on the same letter, now at a new index.
	inbox = append([]protocol.MailView{{ID: 103, Subject: "新信件"}}, inbox...)
	if idx, m, ok = mailByID(inbox, 102); !ok || idx != 2 || m.ID != 102 {
		t.Fatalf("selection after a new letter = %d %+v %v", idx, m, ok)
	}
	// No fallback to another letter when the selected one is gone or nothing is selected.
	if _, _, ok := mailByID(inbox[:2], 102); ok {
		t.Fatal("a removed letter must not fall back to another one")
	}
	if _, _, ok := mailByID(inbox, 0); ok {
		t.Fatal("no selection must not pick the first letter")
	}
	if mailComposeError("") == "" || mailComposeError("   ") == "" || mailComposeError("星澜") != "" {
		t.Fatal("an empty recipient must block sending")
	}
	// The server refuses deleting a letter whose attachment was not claimed, so the button says so instead of offering a delete.
	if got := mailDeleteLabel(inbox[2], true); mailDeletable(inbox[2]) || got != "请先领取附件" {
		t.Fatalf("delete of a letter with an unclaimed attachment = %q (deletable=%v), want it refused", got, mailDeletable(inbox[2]))
	}
	claimed := inbox[2]
	claimed.Claimed = true
	if !mailDeletable(claimed) || !mailDeletable(inbox[0]) || mailDeleteLabel(claimed, true) != "再次点击确认删除" {
		t.Fatal("claimed letters and letters without attachments can be deleted after the confirm")
	}
	cod := protocol.MailView{ID: 104, CODGold: 50, ItemID: "aether-shard", ItemCount: 4}
	if !mailNeedsCODPayment(cod) || !strings.Contains(mailDeleteLabel(cod, true), "拒收") {
		t.Fatal("a COD letter needs an explicit payment and a refusal confirm")
	}

	var arm confirmArm
	now := time.Now()
	if arm.press("102", now) {
		t.Fatal("the first press only arms")
	}
	if arm.press("101", now.Add(time.Second)) {
		t.Fatal("a press on another letter re-arms instead of confirming")
	}
	if arm.press("101", now.Add(confirmWindow+2*time.Second)) {
		t.Fatal("an expired arm must not confirm")
	}
	if !arm.press("101", now.Add(confirmWindow+3*time.Second)) {
		t.Fatal("a second press within the window confirms")
	}

	app, _, _ := startHubNoticeApp(t, "mail-compose-room")
	app.Press("id:dock-social")
	app.Advance(time.Second / 30)
	app.Press("id:social-tab-2")
	app.Advance(time.Second / 30)
	if v := app.Find("id:mail-to-error"); v == nil || v.Text == "" {
		t.Fatal("an empty recipient shows the inline compose error")
	}
	if app.Exists("id:mail-claim-btn") {
		t.Fatal("no letter is preselected, so no claim button acts on a letter the player did not pick")
	}
}

func TestCreationOutfitSwatchesAreUnlockedCatalogEntries(t *testing.T) {
	choices := creationOutfitChoices()
	want := 0
	for _, def := range aeloriaOutfits {
		if protocol.DefaultUnlockedOutfits&(1<<def.id) != 0 {
			want++
		}
	}
	if len(choices) == 0 || len(choices) != want {
		t.Fatalf("creation offers %d outfits, want the %d default-unlocked ones", len(choices), want)
	}
	for _, def := range choices {
		if protocol.DefaultUnlockedOutfits&(1<<def.id) == 0 {
			t.Fatalf("creation offers locked outfit %d %s", def.id, def.name)
		}
		if int(def.id) >= len(aeloriaOutfits) || aeloriaOutfits[def.id].name != def.name || aeloriaOutfits[def.id].topHex != def.topHex {
			t.Fatalf("swatch %d %s does not map to the same wardrobe catalog entry", def.id, def.name)
		}
	}
}

func TestWardrobeMatchesServerOutfitCatalog(t *testing.T) {
	if len(aeloriaOutfits) != protocol.OutfitCount || len(progression.OutfitCatalog) != protocol.OutfitCount {
		t.Fatalf("client wardrobe has %d outfits, server catalog %d, protocol.OutfitCount %d", len(aeloriaOutfits), len(progression.OutfitCatalog), protocol.OutfitCount)
	}
	for i, def := range aeloriaOutfits {
		srv := progression.OutfitCatalog[i]
		if int(def.id) != i || int(srv.Idx) != i || def.name != srv.Name {
			t.Errorf("outfit %d: client %d %q, server %d %q", i, def.id, def.name, srv.Idx, srv.Name)
		}
		if def.crystalCost != progression.OutfitCrystalCost(uint8(i)) {
			t.Errorf("outfit %d %s: client price %d, server price %d", i, def.name, def.crystalCost, progression.OutfitCrystalCost(uint8(i)))
		}
		if !isKnownOutfitKey(def.modelKey) {
			t.Errorf("outfit %d %s draws unknown model %q", i, def.name, def.modelKey)
		}
		if !slices.Contains(outfitModelKeys, def.modelKey) {
			t.Errorf("outfit %d %s model %q is not downloaded with the lobby zone", i, def.name, def.modelKey)
		}
	}
}

func TestCombatEventNearLocalFiltersDistantHubFights(t *testing.T) {
	const me = 7
	far := protocol.CombatEvent{SourcePeer: 9, TargetID: 900, FromX: 200, FromZ: 0, ToX: 205, ToZ: 0}
	if combatEventNearLocal(far, me, 0, 0, true) {
		t.Fatal("a fight 200 m away must not play sound or numbers")
	}
	near := protocol.CombatEvent{SourcePeer: 9, TargetID: 900, FromX: 30, FromZ: 20, ToX: 200, ToZ: 0}
	if !combatEventNearLocal(near, me, 0, 0, true) {
		t.Fatal("a fight starting within 45 m plays")
	}
	mine := far
	mine.SourcePeer = me
	hitMe := far
	hitMe.TargetID = me
	if !combatEventNearLocal(mine, me, 0, 0, true) || !combatEventNearLocal(hitMe, me, 0, 0, true) {
		t.Fatal("events the local player casts or receives always play")
	}
	if !combatEventNearLocal(far, me, 0, 0, false) {
		t.Fatal("without a known hero position every event plays")
	}
}
