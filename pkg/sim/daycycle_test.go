package sim

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestDefaultDayCycleIsAtMostAnHour(t *testing.T) {
	c := DayCycle{}.Normalized()
	if c.DayLength <= 0 || c.DayLength > time.Hour {
		t.Fatalf("default day length = %v, want (0, 1h]", c.DayLength)
	}
	if c.WeatherPeriod <= 0 || c.WeatherPeriod >= c.DayLength {
		t.Fatalf("default weather period = %v, want shorter than a day", c.WeatherPeriod)
	}
	if got := (DayCycle{DayLength: time.Second}).Normalized().DayLength; got != MinDayLength {
		t.Fatalf("a 1 s day is clamped to %v, want %v", got, MinDayLength)
	}
}

// The day length is configurable: the same server time is a different hour under a different cycle, and one full cycle later it is the same hour again.
func TestDayPhaseFollowsTheConfiguredLength(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	for _, length := range []time.Duration{20 * time.Minute, DefaultDayLength, time.Hour} {
		start := DayPhaseAt(t0, length)
		half := DayPhaseAt(t0.Add(length/2), length)
		if d := math.Abs(math.Mod(half-start+1, 1) - 0.5); d > 1e-6 {
			t.Fatalf("%v cycle: half a day later the phase moved by %.6f, want 0.5", length, math.Mod(half-start+1, 1))
		}
		if full := DayPhaseAt(t0.Add(length), length); math.Abs(full-start) > 1e-9 {
			t.Fatalf("%v cycle: one full day later the phase is %.6f, want %.6f", length, full, start)
		}
		v := WorldClockAt(t0, DayCycle{DayLength: length})
		if time.Duration(v.DayLengthSec)*time.Second != length {
			t.Fatalf("announced day length %d s, want %v", v.DayLengthSec, length)
		}
	}
}

// Every biome rolls at least two weather states, only from its own table, and the weather holds for a whole period.
func TestBiomeWeatherScheduleHasAtLeastTwoStatesPerBiome(t *testing.T) {
	c := DayCycle{Seed: 7}.Normalized()
	t0 := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC).Truncate(c.WeatherPeriod)
	for _, b := range world.Biomes {
		allowed := BiomeWeatherStates(b.ID)
		if len(allowed) < 2 {
			t.Fatalf("%s can roll %d weather states, want at least 2", b.Key, len(allowed))
		}
		seen := map[uint8]bool{}
		for slot := range 200 {
			at := t0.Add(time.Duration(slot) * c.WeatherPeriod)
			k := BiomeWeatherAt(at, b.ID, c)
			if !slices.Contains(allowed, k) {
				t.Fatalf("%s rolled weather %d outside its table %v", b.Key, k, allowed)
			}
			if late := BiomeWeatherAt(at.Add(c.WeatherPeriod-time.Second), b.ID, c); late != k {
				t.Fatalf("%s weather changed inside one period: %d then %d", b.Key, k, late)
			}
			seen[k] = true
		}
		if len(seen) < 2 {
			t.Fatalf("%s showed only %v over 200 periods", b.Key, seen)
		}
	}
}

// A room announces its world clock in its first snapshot, then only when the clients' extrapolation would drift (a clock jump), when weather changes, or every worldClockAnnounceEverySec, so the steady clock costs no snapshot bandwidth.
func TestWorldClockIsAnnouncedOnChangeAndPeriodically(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	w, err := NewWorld(520, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetRoomClock(func() time.Time { return now })
	w.SetDayCycle(DayCycle{DayLength: 20 * time.Minute, WeatherPeriod: time.Hour, Seed: 5})
	announced := func() bool {
		_, ok := protocol.WorldClockFromExt(w.Snapshot().Ext)
		return ok
	}
	step := func() {
		now = now.Add(time.Second / DefaultTickRate)
		w.Step()
	}
	step()
	if !announced() {
		t.Fatal("the first snapshot must announce the world clock")
	}
	if !announced() {
		t.Fatal("every snapshot of the announcing tick must carry the clock")
	}
	for range 3 * DefaultTickRate {
		step()
		if announced() {
			t.Fatalf("a steady clock was re-announced after %d ticks", w.tick)
		}
	}
	now = now.Add(5 * time.Minute)
	step()
	if !announced() {
		t.Fatal("a server clock jump must be announced at once")
	}
	for range worldClockAnnounceEverySec * DefaultTickRate {
		step()
	}
	if !announced() {
		v := w.WorldClock()
		t.Fatalf("the clock must be restated every %d s (phase %d)", worldClockAnnounceEverySec, v.Phase)
	}
}

// Two shards of the same server (separate Worlds on one clock) announce the same time of day and weather in every snapshot.
func TestShardsOnOneClockAnnounceTheSameWorldClock(t *testing.T) {
	now := time.Date(2026, 12, 12, 14, 3, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cfg := DayCycle{DayLength: 30 * time.Minute, Seed: 99}
	var views [2]protocol.WorldClockView
	for i := range views {
		w, err := NewWorld(uint64(500+i), DefaultTickRate)
		if err != nil {
			t.Fatalf("NewWorld: %v", err)
		}
		w.SetStartInHub(true)
		w.SetRoomClock(clock)
		w.SetDayCycle(cfg)
		w.Step()
		v, ok := protocol.WorldClockFromExt(w.Snapshot().Ext)
		if !ok {
			t.Fatal("the snapshot must carry the world clock")
		}
		views[i] = v
	}
	if views[0].Phase != views[1].Phase || views[0].DayLengthSec != views[1].DayLengthSec || !slices.Equal(views[0].Weather, views[1].Weather) {
		t.Fatalf("shards disagree: %+v vs %+v", views[0], views[1])
	}
	if want := WorldClockAt(now, cfg); want.Phase != views[0].Phase || !slices.Equal(want.Weather, views[0].Weather) {
		t.Fatalf("snapshot clock %+v, want the schedule's %+v", views[0], want)
	}
	if len(views[0].Weather) != len(world.Biomes) {
		t.Fatalf("snapshot lists %d biomes, want %d", len(views[0].Weather), len(world.Biomes))
	}
}
