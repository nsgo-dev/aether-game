package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// Every swimmable lake of the shared world model gets a water disc at its own center, surface and radius, so a lake added to world.WaterBodies is never invisible on the client.
func TestEveryWaterBodyIsDrawn(t *testing.T) {
	visible := func(x, y, z, r float32) bool { return true }
	for _, wb := range world.WaterBodies {
		draws := appendWaterDraws(nil, []world.WaterBodyDef{wb}, wb.X, wb.Z, visible, nil, nil)
		if len(draws) != 1 {
			t.Fatalf("%s: %d water draws with the camera on the lake, want 1", wb.ID, len(draws))
		}
		m := draws[0].Transform
		if m[12] != wb.X || m[13] != wb.Surface || m[14] != wb.Z || m[0] != wb.Radius || m[10] != wb.Radius {
			t.Fatalf("%s: disc transform %v does not match the lake (%v,%v,%v r=%v)", wb.ID, m, wb.X, wb.Surface, wb.Z, wb.Radius)
		}
		far := wb.Radius + waterDrawRangePad + 1
		if got := appendWaterDraws(nil, []world.WaterBodyDef{wb}, wb.X+far, wb.Z, visible, nil, nil); len(got) != 0 {
			t.Fatalf("%s: a lake out of range must be skipped", wb.ID)
		}
		hidden := func(x, y, z, r float32) bool { return false }
		if got := appendWaterDraws(nil, []world.WaterBodyDef{wb}, wb.X, wb.Z, hidden, nil, nil); len(got) != 0 {
			t.Fatalf("%s: a lake outside the frustum must be skipped", wb.ID)
		}
	}
	if got := appendWaterDraws(nil, world.WaterBodies, 0, 0, func(x, y, z, r float32) bool { return true }, nil, nil); len(got) == 0 {
		t.Fatal("the lakes near Sanctuary Town must be drawn from the town square")
	}
}

// Each encounter's boss uses the model meant for it; in particular the raid's Abyssal Warden is no longer drawn as the wing 0 VRM siren.
func TestEncounterBossModels(t *testing.T) {
	want := map[uint8]int{
		0: -1,
		1: kilnBossFrost,
		2: kilnBossAstral,
		3: kilnBossAbyssal,
		4: kilnBossFrost,
		5: kilnBossAstral,
		6: -1,
	}
	for idx, model := range want {
		if got := dungeonKilnBoss(idx); got != model {
			t.Fatalf("encounter %d boss model = %d, want %d", idx, got, model)
		}
	}
	if kilnBossModels[kilnBossAbyssal].file != kilnBossModels[kilnBossColossus].file {
		t.Fatal("the abyssal boss must reuse the existing colossus sculpt")
	}
	if kilnBossModels[kilnBossAbyssal].base == kilnBossModels[kilnBossColossus].base {
		t.Fatal("the abyssal boss needs its own tint")
	}
}

// Two clients that have not heard the server's world clock yet, at the same instant in the same biome, show the same clock and weather (the server's default schedule on the shared clock), while a manual override stays local.
func TestWeatherAndClockFollowWallTime(t *testing.T) {
	at := time.Date(2026, 12, 12, 9, 41, 7, 0, time.UTC)
	newAt := func() *weatherSystem {
		ws := newWeatherSystem()
		ws.now = func() time.Time { return at }
		return ws
	}
	for _, biome := range []world.BiomeID{world.BiomeWindrise, world.BiomeDragonfrost, world.BiomeAmberCanyon, world.BiomeWetlands} {
		a, b := newAt(), newAt()
		a.Step(0.05, protocol.ZoneHub, 0, biome)
		b.Step(0.05, protocol.ZoneHub, 0, biome)
		b.Step(0.05, protocol.ZoneHub, 0, biome)
		if a.ClockString() != b.ClockString() || a.target != b.target {
			t.Fatalf("biome %d: clients disagree: %s/%d vs %s/%d", biome, a.ClockString(), a.target, b.ClockString(), b.target)
		}
	}
	// The same instant seen from another time zone is the same world time.
	a, b := newAt(), newWeatherSystem()
	b.now = func() time.Time { return at.In(time.FixedZone("UTC+9", 9*3600)) }
	a.Step(0.05, protocol.ZoneHub, 0, world.BiomeWetlands)
	b.Step(0.05, protocol.ZoneHub, 0, world.BiomeWetlands)
	if a.ClockString() != b.ClockString() || a.target != b.target {
		t.Fatal("the world clock must not depend on the local time zone")
	}
	// The clock follows the server's default day: sim.DefaultDayLength (48 real minutes) per in-game day, so 4 real minutes are 2 in-game hours.
	later := newWeatherSystem()
	later.now = func() time.Time { return at.Add(4 * time.Minute) }
	later.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
	a.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
	d := later.gameClockMin - a.gameClockMin
	if d < 0 {
		d += 24 * 60
	}
	want := float32(4*time.Minute) / float32(sim.DefaultDayLength) * 24 * 60
	if d < want-0.1 || d > want+0.1 {
		t.Fatalf("4 real minutes advanced the world clock by %.2f in-game minutes, want %.2f", d, want)
	}
	// A manual override is local and is not replaced by the shared schedule.
	b.SetManual(WeatherSnow)
	b.Step(0.05, protocol.ZoneHub, 0, world.BiomeWetlands)
	if b.target != WeatherSnow {
		t.Fatalf("manual weather = %d, want Snow", b.target)
	}
	// The scheduled weather changes from one weather period to the next.
	seen := map[WeatherKind]bool{}
	for i := range 24 {
		ws := newWeatherSystem()
		ts := at.Add(time.Duration(i) * sim.DefaultWeatherPeriod)
		ws.now = func() time.Time { return ts }
		ws.Step(0.05, protocol.ZoneHub, 0, world.BiomeWindrise)
		seen[ws.target] = true
	}
	if len(seen) < 3 {
		t.Fatalf("24 Windrise weather periods showed only %d weather kinds", len(seen))
	}
}
