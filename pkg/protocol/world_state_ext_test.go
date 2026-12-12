package protocol_test

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestExploredMaskRoundTripsThroughProfileUpdate(t *testing.T) {
	var mask [protocol.ExploredMaskBytes]byte
	mask[0] = 0b1010_0001
	mask[63] = 0xff
	mask[127] = 0x80
	upd := protocol.ProfileUpdate{Ext: protocol.ExtSet(nil, protocol.ExtTagExplored, protocol.AppendExplored(nil, mask[:]))}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(upd))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	back, ok := protocol.ProfileExplored(got)
	if !ok || back != mask {
		t.Fatalf("explored round trip = %v (ok %v), want %v", back, ok, mask)
	}
	if _, ok := protocol.ProfileExplored(protocol.ProfileUpdate{}); ok {
		t.Fatal("an update without the field must report no explored mask")
	}
	if _, ok := protocol.DecodeExplored(make([]byte, protocol.ExploredMaskBytes-1)); ok {
		t.Fatal("a short explored mask must be rejected")
	}
	if got := protocol.AppendExplored(nil, []byte{1, 2}); len(got) != protocol.ExploredMaskBytes || got[0] != 1 || got[1] != 2 || got[2] != 0 {
		t.Fatalf("a short mask must be zero-padded, got %v", got[:4])
	}
}

func TestWorldClockRoundTripsThroughWelcomeAndSnapshot(t *testing.T) {
	v := protocol.WorldClockView{DayLengthSec: 2880, Phase: 32768, Weather: []uint8{protocol.WeatherCloudy, protocol.WeatherSnow, protocol.WeatherClear, protocol.WeatherStorm}}
	payload := protocol.AppendWorldClock(nil, v)

	w, err := protocol.DecodeWelcome(protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 3, TickRate: 30, Ext: protocol.ExtSet(nil, protocol.ExtTagWorldClock, payload)}))
	if err != nil {
		t.Fatalf("DecodeWelcome: %v", err)
	}
	got, ok := protocol.WorldClockFromExt(w.Ext)
	if !ok || got.DayLengthSec != v.DayLengthSec || got.Phase != v.Phase || !slices.Equal(got.Weather, v.Weather) {
		t.Fatalf("welcome world clock = %+v (ok %v), want %+v", got, ok, v)
	}

	snap, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(protocol.Snapshot{Tick: 9, Zone: protocol.ZoneHub, Ext: protocol.ExtSet(nil, protocol.ExtTagWorldClock, payload)}))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	got, ok = protocol.WorldClockFromExt(snap.Ext)
	if !ok || !slices.Equal(got.Weather, v.Weather) || got.DayFraction() != 0.5 {
		t.Fatalf("snapshot world clock = %+v (ok %v), want %+v at noon", got, ok, v)
	}
	if got.BiomeWeather(1) != protocol.WeatherSnow || got.BiomeWeather(9) != protocol.WeatherClear {
		t.Fatalf("BiomeWeather = %d, %d; want snow and the clear fallback", got.BiomeWeather(1), got.BiomeWeather(9))
	}

	for name, bad := range map[string][]byte{
		"short":           {1, 0, 0},
		"zero day":        {0, 0, 0, 0, 0},
		"count mismatch":  {10, 0, 0, 0, 2, 0},
		"unknown weather": {10, 0, 0, 0, 1, protocol.WeatherKinds},
	} {
		if _, ok := protocol.DecodeWorldClock(bad); ok {
			t.Errorf("%s payload must be rejected", name)
		}
	}
}

func TestQuestObjectivesRoundTripThroughProfileUpdate(t *testing.T) {
	areas := []protocol.QuestObjectiveArea{
		{QuestIndex: 3, Objective: 0, Tracked: true, X: -145.3, Z: 120.5, Radius: 14},
		{QuestIndex: 40, Objective: protocol.QuestObjectiveTurnIn, X: 2.5, Z: -8, Radius: 4},
	}
	upd := protocol.ProfileUpdate{Ext: protocol.ExtSet(nil, protocol.ExtTagQuestObjectives, protocol.AppendQuestObjectives(nil, areas))}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(upd))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	back, ok := protocol.ProfileQuestObjectives(got)
	if !ok || len(back) != len(areas) {
		t.Fatalf("objective areas = %+v (ok %v), want %+v", back, ok, areas)
	}
	for i, a := range areas {
		b := back[i]
		near := func(x, y float32) bool { return x-y < 0.051 && y-x < 0.051 }
		if b.QuestIndex != a.QuestIndex || b.Objective != a.Objective || b.Tracked != a.Tracked || !near(b.X, a.X) || !near(b.Z, a.Z) || !near(b.Radius, a.Radius) {
			t.Fatalf("area %d = %+v, want %+v", i, b, a)
		}
	}
	if _, ok := protocol.DecodeQuestObjectives([]byte{1, 0, 0}); ok {
		t.Fatal("a truncated objective list must be rejected")
	}
	bad := protocol.AppendQuestObjectives(nil, areas[:1])
	bad[4] = 0x80
	if _, ok := protocol.DecodeQuestObjectives(bad); ok {
		t.Fatal("unknown flags must be rejected")
	}
	many := make([]protocol.QuestObjectiveArea, protocol.MaxQuestObjectiveAreas+5)
	if back, ok := protocol.DecodeQuestObjectives(protocol.AppendQuestObjectives(nil, many)); !ok || len(back) != protocol.MaxQuestObjectiveAreas {
		t.Fatalf("an oversized list must be capped at %d, got %d (ok %v)", protocol.MaxQuestObjectiveAreas, len(back), ok)
	}
}

func TestExploredAddRoundTripsAndMerges(t *testing.T) {
	cells := []uint16{0, 9, 1023}
	back, ok := protocol.DecodeExploredAdd(protocol.AppendExploredAdd(nil, append(cells, protocol.ExploredCellCount)))
	if !ok || !slices.Equal(back, cells) {
		t.Fatalf("round trip = %v (ok %v), want %v without the out-of-range cell", back, ok, cells)
	}
	many := make([]uint16, protocol.MaxExploredAdd+3)
	if back, ok := protocol.DecodeExploredAdd(protocol.AppendExploredAdd(nil, many)); !ok || len(back) != protocol.MaxExploredAdd {
		t.Fatalf("an oversized list must be capped at %d, got %d", protocol.MaxExploredAdd, len(back))
	}
	for _, bad := range [][]byte{nil, {1}, {1, 0x00, 0x04}, {2, 0, 0}} {
		if _, ok := protocol.DecodeExploredAdd(bad); ok {
			t.Fatalf("malformed payload %x decoded", bad)
		}
	}

	var prev [protocol.ExploredMaskBytes]byte
	if _, ok := protocol.MergeExplored(prev, false, protocol.ExtSet(nil, protocol.ExtTagExploredAdd, protocol.AppendExploredAdd(nil, cells))); ok {
		t.Fatal("cells added to an unknown mask must not make it known")
	}
	prev[0] = 0b10
	mask, ok := protocol.MergeExplored(prev, true, protocol.ExtSet(nil, protocol.ExtTagExploredAdd, protocol.AppendExploredAdd(nil, cells)))
	if !ok || mask[0] != 0b11 || mask[1] != 0b10 || mask[127] != 0x80 {
		t.Fatalf("merged mask %x..%x", mask[:2], mask[127])
	}
	var full [protocol.ExploredMaskBytes]byte
	full[5] = 1
	mask, ok = protocol.MergeExplored(mask, true, protocol.ExtSet(nil, protocol.ExtTagExplored, protocol.AppendExplored(nil, full[:])))
	if !ok || mask != full {
		t.Fatal("a whole mask must replace the known one")
	}
	if kept, ok := protocol.MergeExplored(mask, true, nil); !ok || kept != mask {
		t.Fatal("an update without exploration fields must keep the known mask")
	}
}
