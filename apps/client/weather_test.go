package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// fakeWorldClock stands in for client.Session: the world clock the server last announced, received at local time at, extrapolated the way the session does (client.AdvanceDayFraction).
type fakeWorldClock struct {
	view   protocol.WorldClockView
	at     time.Time
	server time.Time
}

func (f *fakeWorldClock) WorldClock() (protocol.WorldClockView, bool) { return f.view, true }
func (f *fakeWorldClock) DayFraction(now time.Time) (float32, bool) {
	return client.AdvanceDayFraction(f.view, now.Sub(f.at)), true
}
func (f *fakeWorldClock) ServerNow() time.Time { return f.server }

// weatherOn returns a weather system following src on the local clock *local.
func weatherOn(src worldClockSource, local *time.Time) *weatherSystem {
	ws := newWeatherSystem()
	ws.now = func() time.Time { return *local }
	ws.source = func() worldClockSource { return src }
	return ws
}

// The client's weather and time of day come from the server's world clock: each biome shows the weather the server scheduled for it, the hour advances with the announced day length, dungeon wings keep their climate, and a manual preset stays a local choice.
func TestWeatherFollowsTheServerWorldClock(t *testing.T) {
	local := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	src := &fakeWorldClock{
		view: protocol.WorldClockView{DayLengthSec: 1200, Phase: 32768, Weather: []uint8{protocol.WeatherClear, protocol.WeatherSnow, protocol.WeatherCloudy, protocol.WeatherStorm}},
		at:   local,
	}
	ws := weatherOn(src, &local)
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
	if !ws.ServerSynced() || ws.target != WeatherClear || ws.ClockString() != "12:00" {
		t.Fatalf("Windrise at the announced noon: synced=%v target=%d clock=%s", ws.ServerSynced(), ws.target, ws.ClockString())
	}

	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeDragonfrost)
	if ws.target != WeatherSnow {
		t.Fatalf("Dragonfrost shows weather %d, want the server's Snow", ws.target)
	}
	if n := ws.DrainNotice(); n == "" {
		t.Fatal("crossing into a biome with other weather must announce the change")
	}
	firstSnow := ws.current.snowIntensity
	for range 60 {
		ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeDragonfrost)
	}
	if ws.current.snowIntensity <= firstSnow || ws.current.snowIntensity < 0.90 {
		t.Fatalf("snow must blend in smoothly: first=%.3f final=%.3f", firstSnow, ws.current.snowIntensity)
	}
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWetlands)
	if ws.target != WeatherStorm {
		t.Fatalf("Wetlands shows weather %d, want the server's Storm", ws.target)
	}

	// A quarter of the announced 20-minute day later it is 18:00.
	local = local.Add(5 * time.Minute)
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
	if ws.ClockString() != "18:00" {
		t.Fatalf("clock %s five real minutes after noon of a 20-minute day, want 18:00", ws.ClockString())
	}
	// The server changes Windrise's weather: the client follows at once.
	src.view.Weather = []uint8{protocol.WeatherRain, protocol.WeatherSnow, protocol.WeatherCloudy, protocol.WeatherStorm}
	ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
	if ws.target != WeatherRain {
		t.Fatalf("Windrise shows weather %d after the server scheduled rain", ws.target)
	}
	// Dungeon wings keep their own climate; the Aether Spire mirrors Windrise's rain.
	for wing, want := range map[uint8]WeatherKind{0: WeatherRain, 1: WeatherSnow, 2: WeatherClear} {
		if got := regionWeather(src.view, protocol.ZoneDungeon, wing, world.BiomeWindrise); got != want {
			t.Fatalf("dungeon wing %d weather %d, want %d", wing, got, want)
		}
	}

	// A manual preset is local: it stays locked across biomes while the server schedule keeps running.
	ws.SetManual(WeatherStorm)
	seenFlash := false
	for range 300 {
		ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeDragonfrost)
		if ws.target != WeatherStorm {
			t.Fatalf("manual weather changed to %d on a biome switch", ws.target)
		}
		if ws.current.stormFlash > 0.3 {
			seenFlash = true
		}
	}
	if !seenFlash {
		t.Fatal("a storm must flash lightning")
	}
	if ws.current.rainIntensity < 0.95 {
		t.Fatalf("storm rain intensity %.3f, want full", ws.current.rainIntensity)
	}
	ws.SetAuto(true, protocol.ZoneHub, 0, world.BiomeDragonfrost)
	if ws.target != WeatherSnow {
		t.Fatalf("back on auto in Dragonfrost the weather is %d, want the server's Snow", ws.target)
	}
}

// Two clients fed the same server world clock (received at different local moments, in different time zones) render the same hour, weather and lighting.
func TestClientsOnOneWorldClockRenderTheSameSky(t *testing.T) {
	server := time.Date(2026, 12, 12, 14, 3, 0, 0, time.UTC)
	cfg := sim.DayCycle{DayLength: 24 * time.Minute, Seed: 17}
	announce := sim.WorldClockAt(server, cfg)
	localA := time.Date(2026, 12, 12, 23, 0, 0, 0, time.FixedZone("UTC+9", 9*3600))
	localB := time.Date(2026, 12, 12, 6, 30, 0, 0, time.FixedZone("UTC-8", -8*3600))
	a := weatherOn(&fakeWorldClock{view: announce, at: localA, server: server}, &localA)
	b := weatherOn(&fakeWorldClock{view: announce, at: localB.Add(-200 * time.Millisecond), server: server}, &localB)
	for _, biome := range []world.BiomeID{world.BiomeWindrise, world.BiomeDragonfrost, world.BiomeAmberCanyon, world.BiomeWetlands} {
		for range 40 {
			a.Step(0.05, protocol.ZoneHub, 0, biome)
			b.Step(0.05, protocol.ZoneHub, 0, biome)
		}
		if a.target != b.target || a.target != WeatherKind(announce.Weather[biome]) {
			t.Fatalf("biome %d: weather %d / %d, want the server's %d", biome, a.target, b.target, announce.Weather[biome])
		}
		if a.ClockString() != b.ClockString() {
			t.Fatalf("biome %d: clocks %s / %s", biome, a.ClockString(), b.ClockString())
		}
		if d := math.Abs(float64(a.current.sunIntensity - b.current.sunIntensity)); d > 0.01 {
			t.Fatalf("biome %d: sun intensity %.3f / %.3f", biome, a.current.sunIntensity, b.current.sunIntensity)
		}
	}
}

// Before the server announces a clock (an older server, the first frames) the client does not compute the server's schedule itself; it shows a fixed clear noon whatever the local time and biome, and reports that it is not synced.
func TestWeatherShowsClearNoonBeforeTheServerAnnouncesAClock(t *testing.T) {
	for _, at := range []time.Time{time.Date(2026, 12, 12, 9, 41, 7, 0, time.UTC), time.Date(2026, 12, 12, 23, 5, 0, 0, time.UTC)} {
		for _, biome := range []world.BiomeID{world.BiomeWindrise, world.BiomeDragonfrost, world.BiomeAmberCanyon, world.BiomeWetlands} {
			ws := newWeatherSystem()
			ws.now = func() time.Time { return at }
			ws.Step(0.05, protocol.ZoneHub, 0, biome)
			if ws.ServerSynced() {
				t.Fatal("without a session the weather is not server-synced")
			}
			if ws.target != WeatherClear {
				t.Fatalf("biome %d at %s: weather %d, want clear", biome, at, ws.target)
			}
			if d := math.Abs(float64(ws.DayPhase() - 0.5)); d > 1e-4 {
				t.Fatalf("biome %d at %s: day phase %.5f, want noon", biome, at, ws.DayPhase())
			}
		}
	}
}

// The client's weather kinds are the protocol's weather ids, so a scheduled state renders as its own preset.
func TestWeatherKindsMatchTheProtocol(t *testing.T) {
	pairs := map[WeatherKind]uint8{WeatherClear: protocol.WeatherClear, WeatherCloudy: protocol.WeatherCloudy, WeatherRain: protocol.WeatherRain, WeatherStorm: protocol.WeatherStorm, WeatherSnow: protocol.WeatherSnow}
	for k, id := range pairs {
		if uint8(k) != id {
			t.Fatalf("weather kind %d is protocol id %d", k, id)
		}
	}
	if weatherCount != protocol.WeatherKinds {
		t.Fatalf("%d client weather kinds, %d protocol kinds", weatherCount, protocol.WeatherKinds)
	}
}

// The lighting curve: noon is the brightest moment and midnight the darkest, every brightness term rises monotonically from midnight to noon and falls back to the next midnight, the curve is continuous across midnight, and the key light always shines downward.
func TestDayLightingCurve(t *testing.T) {
	const steps = 96
	prev := dayLighting(0)
	noon, midnight := dayLighting(0.5), dayLighting(0)
	if noon.keyScale < 0.99 || noon.skyExposure < 0.99 || noon.daylight < 0.99 {
		t.Fatalf("noon is not full daylight: %+v", noon)
	}
	if midnight.keyScale > 0.3 || midnight.skyExposure > 0.35 || midnight.daylight > 0.01 {
		t.Fatalf("midnight is not dark: %+v", midnight)
	}
	for i := 1; i <= steps; i++ {
		p := float32(i) / steps
		cur := dayLighting(p)
		rising := p <= 0.5
		for _, pair := range [][2]float32{{prev.keyScale, cur.keyScale}, {prev.ambientScale, cur.ambientScale}, {prev.skyExposure, cur.skyExposure}, {prev.daylight, cur.daylight}} {
			if rising && pair[1] < pair[0]-1e-5 || !rising && pair[1] > pair[0]+1e-5 {
				t.Fatalf("phase %.3f: brightness %.4f -> %.4f is not monotonic (rising=%v)", p, pair[0], pair[1], rising)
			}
		}
		prev = cur
	}
	const fine = 2000
	prevDir := dayLighting(0).lightDir
	for i := 1; i <= fine; i++ {
		p := float32(i) / fine
		dir := dayLighting(p).lightDir
		if dir.Y >= -0.25 {
			t.Fatalf("phase %.4f: light direction %+v does not point down", p, dir)
		}
		if d := dir.Sub(prevDir).Len(); d > 0.05 {
			t.Fatalf("phase %.4f: the light direction jumps by %.3f", p, d)
		}
		prevDir = dir
	}
	end := dayLighting(0.99999)
	if math.Abs(float64(end.keyScale-midnight.keyScale)) > 1e-3 || end.lightDir.Sub(midnight.lightDir).Len() > 1e-2 {
		t.Fatal("the lighting curve is discontinuous at midnight")
	}
	// The sun rises in the east (+X) in the morning, so its light travels west.
	if morning := dayLighting(0.3); morning.lightDir.X >= 0 {
		t.Fatalf("morning light %+v does not come from the east", morning.lightDir)
	}
	if evening := dayLighting(0.7); evening.lightDir.X <= 0 {
		t.Fatalf("evening light %+v does not come from the west", evening.lightDir)
	}
	// Dusk is warmer than noon.
	if dusk := dayLighting(0.75); dusk.keyTint[2] >= noon.keyTint[2] || dusk.keyTint[0] < dusk.keyTint[2] {
		t.Fatalf("dusk key tint %v is not warm (noon %v)", dusk.keyTint, noon.keyTint)
	}
}

func TestNightVisibilityAcrossWeatherAndBiomes(t *testing.T) {
	ws := newWeatherSystem()
	luma := func(c [3]float32) float32 { return .2126*c[0] + .7152*c[1] + .0722*c[2] }
	for _, biome := range world.Biomes {
		atmo := biomeIdentities[biome.ID].atmo
		for kind := range weatherPresets {
			ws.snapTo(WeatherKind(kind))
			day := composeAtmosphere(ws.base, atmo, dayLighting(.5))
			night := composeAtmosphere(ws.base, atmo, dayLighting(0))
			// The day-to-night ratio alone misses storm presets that already start dark. Test the absolute fill incident on a shaded road and a vertical facade.
			road := luma(night.skyAmbient)
			wall := (road + luma(night.groundAmbient)) / 2
			if road < .21 || wall < .17 {
				t.Errorf("%s weather %d: night fill on road %.3f, wall %.3f", biome.Key, kind, road, wall)
			}
			if road >= luma(day.skyAmbient) || night.sunIntensity >= day.sunIntensity*.5 {
				t.Errorf("%s weather %d: night lost its contrast with day", biome.Key, kind)
			}
		}
	}
}

// The renderer's blend is the weather preset lit by the time of day: the same weather is darker at night than at noon, sky and sun included.
func TestComposedWeatherDarkensAtNight(t *testing.T) {
	ws := newWeatherSystem()
	base := ws.base
	day := composeAtmosphere(base, neutralAtmosphere, dayLighting(0.5))
	night := composeAtmosphere(base, neutralAtmosphere, dayLighting(0))
	if day.nightLight != 0 || night.nightLight != 1 {
		t.Fatalf("plaza light strength at noon and midnight: %.2f, %.2f", day.nightLight, night.nightLight)
	}
	if night.sunIntensity >= day.sunIntensity*0.5 || night.skyExposure >= day.skyExposure*0.5 {
		t.Fatalf("night sun %.2f exposure %.2f vs day %.2f / %.2f", night.sunIntensity, night.skyExposure, day.sunIntensity, day.skyExposure)
	}
	lum := func(c [3]float32) float32 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] }
	if lum(night.skyAmbient) >= lum(day.skyAmbient) || lum(night.fogColor) >= lum(day.fogColor) {
		t.Fatal("night ambient and fog must be darker than at noon")
	}
	// Night must stay readable: the town and its distant scenery were swallowed by near-black fog when the night ambient and fog fell to about a tenth of noon.
	if lum(night.skyAmbient) < 0.3*lum(day.skyAmbient) || lum(night.groundAmbient) < 0.5*lum(day.groundAmbient) || lum(night.fogColor) < 0.4*lum(day.fogColor) {
		t.Fatalf("night too dark: sky ambient %.3f vs %.3f, ground %.3f vs %.3f, fog %.3f vs %.3f", lum(night.skyAmbient), lum(day.skyAmbient), lum(night.groundAmbient), lum(day.groundAmbient), lum(night.fogColor), lum(day.fogColor))
	}
	if day.sunDir != dayLighting(0.5).lightDir {
		t.Fatal("the sun direction must follow the time of day")
	}
	r := func(c core.Color) uint32 { return uint32(c) >> 24 }
	if r(night.skyClearColor) >= r(day.skyClearColor) {
		t.Fatal("the night sky clear color must be darker")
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
	// The in-game HUD binds the weather to the live session's world clock, which the local server announces.
	for i := 0; i < 30 && !state.weather.ServerSynced(); i++ {
		app.Advance(time.Second / 30)
	}
	if !state.weather.ServerSynced() {
		t.Fatal("the in-game weather must follow the server's world clock")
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
