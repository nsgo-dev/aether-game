package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// restoreGlobals puts back the process-wide locale and renderer settings a test changes.
func restoreGlobals(t *testing.T) {
	t.Helper()
	prevLocale := currentLocale()
	prevRender := activeRender.Load()
	t.Cleanup(func() {
		setCurrentLocale(prevLocale)
		activeRender.Store(prevRender)
	})
}

func startSettingsTestApp(t *testing.T) (*clientApp, *nsgotest.App) {
	t.Helper()
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "settings-room", name: "Prefs", classIdx: 0, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 800), nsgotest.NoGPU())
	app.Advance(time.Second / 30)
	return state, app
}

func TestGraphicsPresetsSetEveryGraphicsOption(t *testing.T) {
	if len(graphicsPresets) < 3 {
		t.Fatalf("need at least 3 presets, have %v", graphicsPresets)
	}
	seen := map[gameSettings]string{}
	for _, p := range graphicsPresets {
		var s gameSettings
		if !applyPreset(&s, p) {
			t.Fatalf("preset %q unknown", p)
		}
		if s.Quality != p || s.RenderScale < renderScaleMin || s.RenderScale > renderScaleMax || s.ViewDistance < viewDistanceMin || s.ViewDistance > viewDistanceMax {
			t.Fatalf("preset %q out of range: %+v", p, s)
		}
		if prev, dup := seen[s]; dup {
			t.Fatalf("presets %q and %q are identical", prev, p)
		}
		seen[s] = p
	}
	var low, ultra gameSettings
	applyPreset(&low, "low")
	applyPreset(&ultra, "ultra")
	if low.Shadows || low.Bloom || low.SSAO || low.RenderScale != renderScaleMin {
		t.Fatalf("low preset should turn off shadows/bloom/SSAO at minimum render scale: %+v", low)
	}
	if !ultra.Shadows || !ultra.Bloom || !ultra.SSAO || ultra.RenderScale != renderScaleMax || ultra.ViewDistance != viewDistanceMax {
		t.Fatalf("ultra preset should enable everything at full scale and distance: %+v", ultra)
	}
	if applyPreset(&low, "bogus") {
		t.Fatal("unknown preset accepted")
	}
}

func TestSettingsNormalizedClampsAndRepairs(t *testing.T) {
	s := gameSettings{RenderScale: 5, ViewDistance: 9999, FPSCap: 77, VolMaster: 300, MouseSensitivity: 1, Language: "xx", UIScale: 400, Palette: "neon", ParticlePct: -4, ChatTextSize: 99, CombatTextPct: 1, Quality: "weird"}.normalized()
	if s.RenderScale != renderScaleMin || s.ViewDistance != viewDistanceMax || s.FPSCap != 60 || s.VolMaster != 100 || s.MouseSensitivity != mouseSensMin {
		t.Fatalf("graphics/audio/mouse not clamped: %+v", s)
	}
	if s.Language != defaultLocale || s.UIScale != uiScaleMax || s.Palette != "default" || s.ParticlePct != 0 || s.ChatTextSize != chatTextSizeMax || s.CombatTextPct != combatTextPctMin || s.Quality != "custom" {
		t.Fatalf("enums/accessibility not repaired: %+v", s)
	}
}

// Settings must survive a restart on native builds (config file) and on the web (key-value storage).
func TestSettingsPersistAcrossRestartNativeAndWeb(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	state, _ := startSettingsTestApp(t)
	state.opts.ephemeralSave = false
	state.updateSettings(func(s *gameSettings) {
		applyPreset(s, "low")
		s.SSAO = true
		s.InvertY = true
		s.MouseSensitivity = 175
		s.UIScale = 130
		s.Palette = "tritanopia"
		s.ToggleHeldKeys = true
		s.VolMusic = 20
	})
	want := state.settingsSnapshot()
	if want.Quality != "low" {
		t.Fatalf("quality %q; preset applied through updateSettings without the custom marker", want.Quality)
	}

	// Native: a fresh app loads the file written above.
	var again *clientApp
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		again, node = newApp(cx, appOptions{room: "settings-room-2", name: "Prefs", classIdx: 0, ephemeralSave: true})
		return node
	}, nsgotest.Size(900, 600), nsgotest.NoGPU())
	again.opts.ephemeralSave = false
	again.initUISystems()
	if got := again.settingsSnapshot(); got != want {
		t.Fatalf("native settings did not round-trip:\n got %+v\nwant %+v", got, want)
	}
	if again.setVolMusic.Get() != 20 || !again.renderer.shadowsOff {
		t.Fatal("loaded settings were not applied to the live signals and renderer")
	}

	// Web: the same config JSON through the key-value storage used by the wasm build.
	kv := &fakeKV{items: map[string]string{}}
	data, err := json.Marshal(persistedUIConfig{Settings: &want})
	if err != nil {
		t.Fatal(err)
	}
	storeUIConfigKV(kv, data)
	raw, ok := loadUIConfigKV(kv)
	if !ok {
		t.Fatal("web storage lost the config")
	}
	var cfg persistedUIConfig
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Settings == nil || cfg.Settings.normalized() != want {
		t.Fatalf("web settings did not round-trip: %+v err=%v", cfg.Settings, err)
	}
}

func TestRebindDetectsConflictsAndResetsToDefault(t *testing.T) {
	state, _ := startSettingsTestApp(t)

	res := state.rebindAction("skill1", "shift")
	if res.OK || res.Refused != "dash" || state.keybindKey("skill1") != "1" {
		t.Fatalf("reserved Shift must be refused naming dash, got %+v key=%q", res, state.keybindKey("skill1"))
	}
	if n := state.rebindNotice.GetUntracked(); !strings.Contains(n, "SHIFT") || !strings.Contains(n, tr("keybind.dash")) {
		t.Fatalf("refusal notice %q does not name the key and its owner", n)
	}

	res = state.rebindAction("skill1", "b")
	if !res.OK || res.Swapped != "bag" || state.keybindKey("skill1") != "b" || state.keybindKey("bag") != "1" {
		t.Fatalf("conflicting rebind must swap with bag, got %+v skill1=%q bag=%q", res, state.keybindKey("skill1"), state.keybindKey("bag"))
	}
	if n := state.rebindNotice.GetUntracked(); !strings.Contains(n, tr("keybind.bag")) {
		t.Fatalf("swap notice %q does not name the displaced action", n)
	}

	res = state.rebindAction("skill2", "f12")
	if !res.OK || res.Swapped != "" || state.keybindKey("skill2") != "f12" {
		t.Fatalf("free key rebind failed: %+v", res)
	}

	state.applyKeybindPreset(false)
	for _, kb := range rebindableKeybinds {
		if got := state.keybindKey(kb.action); got != kb.defaultKey {
			t.Fatalf("reset left %s on %q, want %q", kb.action, got, kb.defaultKey)
		}
	}
}

// The settings panel edits the live settings: graphics toggles reach the renderer parameters, steppers clamp, the language switches at runtime and a key rebind captured from the panel is reported in its notice line.
func TestSettingsPanelDrivesLiveSettings(t *testing.T) {
	state, app := startSettingsTestApp(t)
	step := func() { app.Advance(time.Second / 30) }
	state.settingsOpen.Set(true)
	step()
	if app.Find("id:settings-modal") == nil {
		t.Fatal("settings modal did not open")
	}
	if got := app.Find("id:settings-titlebar"); got == nil {
		t.Fatal("settings panel has no title bar")
	}

	app.Press("id:settings-preset-ultra")
	step()
	if s := state.settingsSnapshot(); s.Quality != "ultra" || !s.SSAO || !activeRenderSettings().SSAO {
		t.Fatalf("ultra preset not applied: %+v", s)
	}
	app.Press("id:settings-toggle-bloom")
	step()
	if s := state.settingsSnapshot(); s.Bloom || s.Quality != "custom" || activeRenderSettings().Bloom {
		t.Fatalf("bloom toggle not applied: %+v", s)
	}
	for range 10 {
		app.Press("id:settings-render-scale-dec")
		step()
	}
	if got := activeRenderSettings().RenderScale; got != 0.5 {
		t.Fatalf("render scale should clamp at 50%%, got %v", got)
	}
	app.Press("id:settings-view-distance-dec")
	step()
	if got := state.settingsSnapshot().ViewDistance; got != viewDistanceMax-40 {
		t.Fatalf("view distance = %d", got)
	}

	app.Press("id:settings-tab-1")
	step()
	app.Press("id:settings-vol-master-dec")
	step()
	if state.settingsSnapshot().VolMaster != 70 || state.setVolMaster.Get() != 70 {
		t.Fatal("master volume step not applied")
	}

	app.Press("id:settings-tab-2")
	step()
	app.Press("id:settings-toggle-invert-y")
	step()
	app.Press("id:settings-mouse-sens-inc")
	step()
	yaw, pitch := mouseLookRates(state.settingsSnapshot())
	if pitch >= 0 || yaw <= dragTurnRate {
		t.Fatalf("invert-Y/sensitivity not applied: yaw=%v pitch=%v", yaw, pitch)
	}
	app.Press("id:settings-kb-skill3")
	step()
	if state.capturingKeyAction.Get() != "skill3" {
		t.Fatal("pressing a key chip did not start capture")
	}
	state.onRootKeyDown(core.KeyEvent{Key: "c"})
	step()
	if state.keybindKey("skill3") != "c" || state.keybindKey("character") != "3" {
		t.Fatalf("captured rebind did not swap: skill3=%q character=%q", state.keybindKey("skill3"), state.keybindKey("character"))
	}
	if got := app.Find("id:settings-kb-notice").Text; !strings.Contains(got, tr("keybind.character")) {
		t.Fatalf("notice %q does not report the conflict", got)
	}
	app.Press("id:settings-kb-reset")
	step()
	if state.keybindKey("skill3") != "3" {
		t.Fatal("reset to default did not restore skill3")
	}

	app.Press("id:settings-tab-3")
	step()
	app.Press("id:settings-ui-scale-inc")
	step()
	app.Press("id:settings-palette-deuteranopia")
	step()
	if s := state.settingsSnapshot(); s.UIScale != 110 || s.Palette != "deuteranopia" || activeRenderSettings().Palette != paletteDeuteranopia {
		t.Fatalf("accessibility options not applied: %+v", s)
	}

	app.Press("id:settings-tab-4")
	step()
	app.Press("id:settings-lang-en")
	step()
	if currentLocale() != localeEn || state.locale.Get() != localeEn {
		t.Fatal("language switch did not change the active locale")
	}
	if got := app.Find("id:settings-tab-0"); got == nil {
		t.Fatal("tabs vanished after the language switch")
	}
	app.Press("id:settings-lang-zh-CN")
	step()
	if currentLocale() != localeZhCN {
		t.Fatal("switching back to Chinese failed")
	}
	app.Press("id:settings-close")
	step()
	if state.settingsOpen.Get() {
		t.Fatal("close button did not close settings")
	}
}

// Every accessibility option changes the parameters the renderer, HUD, minimap and input code read.
func TestAccessibilityOptionsChangeRenderParameters(t *testing.T) {
	base := defaultGameSettings()
	bp := resolveA11yParams(base)
	mod := func(fn func(*gameSettings)) a11yParams {
		s := base
		fn(&s)
		return resolveA11yParams(s.normalized())
	}
	if p := mod(func(s *gameSettings) { s.UIScale = 150 }); p.UIScale != 1.5 || bp.UIScale != 1 {
		t.Fatalf("UI scale: %v", p.UIScale)
	}
	if p := mod(func(s *gameSettings) { s.UIScale = 10 }); p.UIScale != 0.8 {
		t.Fatalf("UI scale must clamp to 80%%, got %v", p.UIScale)
	}
	if p := mod(func(s *gameSettings) { s.ChatTextSize = 16 }); p.ChatFontSize != 16 || p.ChatFontSize == bp.ChatFontSize {
		t.Fatalf("chat size: %v", p.ChatFontSize)
	}
	if p := mod(func(s *gameSettings) { s.CombatTextPct = 150 }); p.CombatTextScale != 1.5 {
		t.Fatalf("combat text: %v", p.CombatTextScale)
	}
	if p := mod(func(s *gameSettings) { s.ParticlePct = 25 }); p.ParticleIntensity != 0.25 {
		t.Fatalf("particles: %v", p.ParticleIntensity)
	}
	if p := mod(func(s *gameSettings) { s.ReducedFlashing = true }); p.FlashIntensity >= 1 || p.ParticleIntensity > 0.5 || p.ShakeScale >= 1 {
		t.Fatalf("reduced flashing: %+v", p)
	}
	if p := mod(func(s *gameSettings) { s.CameraShake = false }); p.ShakeScale != 0 || bp.ShakeScale != 1 {
		t.Fatalf("camera shake toggle: %v", p.ShakeScale)
	}
	if p := mod(func(s *gameSettings) { s.ToggleHeldKeys = true }); !p.ToggleHeldKeys || bp.ToggleHeldKeys {
		t.Fatal("hold-vs-toggle not resolved")
	}

	// Palettes: every colorblind palette changes the rarity and telegraph colors, and within a palette every signal keeps its own color.
	for pal := paletteDeuteranopia; pal < paletteCount; pal++ {
		p := mod(func(s *gameSettings) { s.Palette = paletteKeys[pal] })
		if p.Palette != pal || p.rarityColor(rarityEpic) == bp.rarityColor(rarityEpic) {
			t.Fatalf("palette %s did not change rarity colors", paletteKeys[pal])
		}
		dc, _ := bp.telegraphRGB(protocol.TelegraphAvoid)
		pc, _ := p.telegraphRGB(protocol.TelegraphAvoid)
		if dc == pc {
			t.Fatalf("palette %s did not change telegraph colors", paletteKeys[pal])
		}
	}
	for pal := range paletteCount {
		seen := map[uint32]bool{}
		for _, c := range palettes[pal].telegraph {
			if seen[c] {
				t.Fatalf("palette %s repeats telegraph color %06x", paletteKeys[pal], c)
			}
			seen[c] = true
		}
		seen = map[uint32]bool{}
		for _, c := range palettes[pal].rarity {
			if seen[c] {
				t.Fatalf("palette %s repeats rarity color %06x", paletteKeys[pal], c)
			}
			seen[c] = true
		}
	}

	// Non-color cues: each telegraph kind has its own shape and each rarity tier its own star label.
	shapes := map[string]bool{}
	for _, k := range []uint8{protocol.TelegraphAvoid, protocol.TelegraphStack, protocol.TelegraphTankBuster, protocol.TelegraphShockwave} {
		sh := telegraphShape(k)
		if sh == "" || shapes[sh] {
			t.Fatalf("telegraph kind %d has no distinct shape (%q)", k, sh)
		}
		shapes[sh] = true
	}
	stars := map[string]bool{}
	for _, k := range []string{"rarity.uncommon", "rarity.rare", "rarity.epic", "rarity.legendary"} {
		label := tr(k)
		if !strings.Contains(label, "★") || stars[label] {
			t.Fatalf("rarity label %q lacks a distinct star cue", label)
		}
		stars[label] = true
	}
}

func TestRenderSettingsScaleParticlesSizeAndMouse(t *testing.T) {
	if w, h := scaledRenderSize(1920, 1080, 0.5); w != 960 || h != 540 {
		t.Fatalf("50%% of 1920x1080 = %dx%d", w, h)
	}
	if w, h := scaledRenderSize(1920, 1080, 0.1); w != 960 || h != 540 {
		t.Fatalf("render scale must clamp at 50%%, got %dx%d", w, h)
	}
	if w, h := scaledRenderSize(3, 3, 0.5); w < 1 || h < 1 {
		t.Fatal("tiny windows must keep a 1x1 target")
	}
	if scaledBurstCount(40, 0.25) != 10 || scaledBurstCount(3, 0.1) != 1 || scaledBurstCount(0, 0.5) != 0 || scaledBurstCount(12, 1) != 12 {
		t.Fatal("burst scaling wrong")
	}
	s := defaultGameSettings()
	y0, p0 := mouseLookRates(s)
	if y0 != dragTurnRate || p0 != dragPitchRate {
		t.Fatalf("default sensitivity must keep the drag rates, got %v %v", y0, p0)
	}
	s.MouseSensitivity, s.InvertY = 200, true
	if y, p := mouseLookRates(s); y != 2*dragTurnRate || p != -2*dragPitchRate {
		t.Fatalf("sensitivity 200%% inverted = %v %v", y, p)
	}
	rs := resolveRenderSettings(s)
	if rs.ViewDistance != float32(s.ViewDistance) || rs.RenderScale != float32(s.RenderScale)/100 {
		t.Fatalf("render settings %+v", rs)
	}
}

func TestHeldKeyLatchHoldVersusToggle(t *testing.T) {
	var latch bool
	if !heldLatch(true, true, false, &latch) || heldLatch(false, false, false, &latch) {
		t.Fatal("hold mode must follow the key")
	}
	if !heldLatch(true, true, true, &latch) {
		t.Fatal("toggle mode: first press turns on")
	}
	if !heldLatch(false, false, true, &latch) {
		t.Fatal("toggle mode: stays on after release")
	}
	if heldLatch(true, true, true, &latch) {
		t.Fatal("toggle mode: second press turns off")
	}
}
