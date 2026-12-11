package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestWeatherAutoAdjustmentSmoothBlendingAndLightning(t *testing.T) {
	ws := newWeatherSystem()
	// The world clock and the auto weather follow wall time; each Step below covers 50 ms of a fake clock that starts at the Unix epoch (14:32 in game).
	clock := time.Unix(0, 0)
	ws.now = func() time.Time {
		clock = clock.Add(50 * time.Millisecond)
		return clock
	}
	ws.gameClockMin = gameClockMinAt(clock)
	if !ws.auto || ws.target != WeatherClear || ws.ClockString() != "14:32" {
		t.Fatalf("unexpected initial weather state: auto=%v target=%d clock=%s", ws.auto, ws.target, ws.ClockString())
	}

	// 1. Entering Dragonfrost biome automatically adjusts to Snow.
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeDragonfrost)
	if ws.target != WeatherSnow {
		t.Fatalf("expected Dragonfrost biome to auto-adjust to Snow, got %d", ws.target)
	}
	if n := ws.DrainNotice(); n == "" {
		t.Fatal("expected auto weather change notice on biome switch")
	}
	// Smooth interpolation ramps snowIntensity upward gradually rather than snapping.
	firstSnow := ws.current.snowIntensity
	for range 60 {
		ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeDragonfrost)
	}
	if ws.current.snowIntensity <= firstSnow || ws.current.snowIntensity < 0.90 {
		t.Fatalf("expected smooth snow blend toward 1.0, got first=%.3f final=%.3f", firstSnow, ws.current.snowIntensity)
	}

	// 2. Entering Wetlands biome automatically shifts to Rain or Storm.
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWetlands)
	if ws.target != WeatherRain && ws.target != WeatherStorm {
		t.Fatalf("expected Wetlands biome to auto-adjust to Rain/Storm, got %d", ws.target)
	}

	// 3. Auto time cycling in Windrise Hub shifts weather after cycle interval and advances clock.
	ws.SetAuto(true, protocol.ZoneHub, 0, world.BiomeWindrise)
	startWeather := ws.target
	startClock := ws.ClockString()
	changed := false
	for range 2000 { // 100s simulated
		ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
		if ws.target != startWeather {
			changed = true
			break
		}
	}
	if !changed {
		t.Fatal("expected automatic weather cycle to change weather over time in Windrise Hub")
	}
	if ws.ClockString() == startClock {
		t.Fatalf("expected world clock to advance from %s", startClock)
	}

	// 4. Manual Storm triggers natural lightning flash envelope and stays locked across biome changes.
	ws.SetManual(WeatherStorm)
	seenFlash := false
	for range 300 {
		ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeDragonfrost)
		if ws.target != WeatherStorm {
			t.Fatalf("manual weather should not auto-change on biome switch, got %d", ws.target)
		}
		if ws.current.stormFlash > 0.3 {
			seenFlash = true
		}
	}
	if !seenFlash {
		t.Fatal("expected WeatherStorm to emit lightning flash pulse")
	}
	if ws.current.rainIntensity < 0.95 {
		t.Fatalf("expected full rain intensity in Storm, got %.3f", ws.current.rainIntensity)
	}
}

func TestWeatherHUDPopoverAndSettingsControls(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "WeatherHero",
			room:          "weather-ui-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.hasSnap && state.profileSig.Get().Level >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if app.Find("id:hud-weather-btn") == nil {
		t.Fatal("expected minimap weather pill (hud-weather-btn) on HUD")
	}
	if !state.weatherAutoSig.Get() {
		t.Fatal("expected auto weather enabled by default")
	}

	// Open weather popover and select Rain manually.
	app.Press("id:hud-weather-btn")
	app.Advance(time.Second / 30)
	if app.Find("id:weather-popover") == nil || app.Find("id:weather-auto-btn") == nil {
		t.Fatal("expected weather popover with auto toggle")
	}
	app.Press("id:weather-opt-2")
	app.Advance(time.Second / 30)
	if state.weatherAutoSig.Get() || state.weatherKindSig.Get() != WeatherRain {
		t.Fatalf("expected manual Rain, got auto=%v kind=%d", state.weatherAutoSig.Get(), state.weatherKindSig.Get())
	}

	// Re-enable Auto mode from popover.
	app.Press("id:weather-auto-btn")
	app.Advance(time.Second / 30)
	if !state.weatherAutoSig.Get() {
		t.Fatal("expected Auto weather re-enabled via weather-auto-btn")
	}

	// Open Settings -> Graphics and switch to Snow then back to Auto.
	app.Press("id:dock-settings")
	app.Advance(time.Second / 30)
	if app.Find("id:settings-weather-auto") == nil || app.Find("id:settings-weather-4") == nil {
		t.Fatal("expected weather controls inside Settings -> Graphics")
	}
	app.Press("id:settings-weather-4")
	app.Advance(time.Second / 30)
	if state.weatherAutoSig.Get() || state.weatherKindSig.Get() != WeatherSnow {
		t.Fatalf("expected manual Snow from Settings, got auto=%v kind=%d", state.weatherAutoSig.Get(), state.weatherKindSig.Get())
	}
	app.Press("id:settings-weather-auto")
	app.Advance(time.Second / 30)
	if !state.weatherAutoSig.Get() {
		t.Fatal("expected Auto weather re-enabled from Settings")
	}
}
