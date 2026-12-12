package server_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// Two clients in the same hub shard see the same server-chosen time of day and per-biome weather, from the Welcome on and in every snapshot, and both follow the configured day length when the server clock moves.
func TestClientsInOneShardShareServerDayAndWeather(t *testing.T) {
	clock := newTestClock()
	cfg := sim.DayCycle{DayLength: 20 * time.Minute, WeatherPeriod: 2 * time.Minute, Seed: 31}
	_, lb := startTestServer(t, server.Config{Now: clock.Now, DayCycle: cfg})
	a := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Lumen"})
	b := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Umbra"})
	defer a.Close()
	defer b.Close()
	stepUntil(t, "both seated", func() bool { return a.HasSnapshot() && b.HasSnapshot() }, a, b)
	if a.RoomID() != b.RoomID() {
		t.Fatalf("clients landed in rooms %d and %d, want one shard", a.RoomID(), b.RoomID())
	}
	if w, ok := a.Welcome(); !ok {
		t.Fatal("no Welcome")
	} else if _, ok := protocol.WorldClockFromExt(w.Ext); !ok {
		t.Fatal("the Welcome must announce the world clock")
	}

	check := func(label string) protocol.WorldClockView {
		t.Helper()
		want := sim.WorldClockAt(clock.Now(), cfg)
		var va, vb protocol.WorldClockView
		stepUntil(t, label, func() bool {
			var okA, okB bool
			va, okA = a.WorldClock()
			vb, okB = b.WorldClock()
			return okA && okB && va.Phase == want.Phase && vb.Phase == want.Phase
		}, a, b)
		if va.DayLengthSec != 1200 || vb.DayLengthSec != 1200 {
			t.Fatalf("%s: day length %d / %d s, want the configured 1200", label, va.DayLengthSec, vb.DayLengthSec)
		}
		if !slices.Equal(va.Weather, vb.Weather) || !slices.Equal(va.Weather, want.Weather) {
			t.Fatalf("%s: weather %v / %v, want the server schedule %v", label, va.Weather, vb.Weather, want.Weather)
		}
		return va
	}
	first := check("world clock at the start")
	clock.Advance(10 * time.Minute)
	later := check("world clock half a day later")
	if d := (int(later.Phase) - int(first.Phase) + 65536) % 65536; d < 32760 || d > 32776 {
		t.Fatalf("half a configured day moved the phase by %d/65536, want 32768", d)
	}
}
