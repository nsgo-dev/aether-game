package sim_test

import (
	"fmt"
	"math"
	"runtime/debug"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// raceEnabled reports whether the test binary was built with -race, which slows the simulation several times over; time ceilings are scaled by raceSlowdown then, while allocation ceilings stay exact.
var raceEnabled = func() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}()

const raceSlowdown = 10

// ceiling is a performance budget a benchmark must stay inside.
type ceiling struct {
	name   string
	perOp  time.Duration // at most this long per operation (scaled by raceSlowdown under -race)
	allocs int64         // at most this many allocations per operation
	bench  func(b *testing.B)
}

// checkCeiling runs c's benchmark and fails when it is slower or allocates more than its ceiling. The time ceilings are set well above the reference numbers in docs/architecture/server-runtime.md so ordinary CI variance passes and real regressions (an accidental O(n²), a per-tick allocation storm) fail.
func checkCeiling(t *testing.T, c ceiling) {
	t.Helper()
	if testing.Short() {
		t.Skip("benchmark ceilings run without -short")
	}
	limit := c.perOp
	if raceEnabled {
		limit *= raceSlowdown
	}
	// The best of three runs filters out a noisy neighbour on a shared CI machine.
	var best testing.BenchmarkResult
	for i := range 3 {
		r := testing.Benchmark(c.bench)
		if r.N == 0 {
			t.Fatalf("%s: benchmark did not run", c.name)
		}
		if i == 0 || r.NsPerOp() < best.NsPerOp() {
			best = r
		}
	}
	perOp := time.Duration(best.NsPerOp())
	t.Logf("%s: %v/op (ceiling %v), %d allocs/op (ceiling %d), %d B/op, race=%v", c.name, perOp, limit, best.AllocsPerOp(), c.allocs, best.AllocedBytesPerOp(), raceEnabled)
	if perOp > limit {
		t.Errorf("%s: %v per op exceeds the %v ceiling", c.name, perOp, limit)
	}
	if best.AllocsPerOp() > c.allocs {
		t.Errorf("%s: %d allocations per op exceed the ceiling of %d", c.name, best.AllocsPerOp(), c.allocs)
	}
}

// newBenchHub seats players humans in one hub shard: a crowd in town and the rest in groups out in the open world, like the bandwidth scene in pkg/server.
func newBenchHub(tb testing.TB, players int) (*sim.World, []netplay.PeerID) {
	tb.Helper()
	w, err := sim.NewWorld(501, sim.DefaultTickRate)
	if err != nil {
		tb.Fatal(err)
	}
	w.SetFillBots(false)
	w.SetStore(progression.NewMemoryStore())
	w.SetRole(sim.RoleHub)
	town := players * 2 / 5
	var peers []netplay.PeerID
	for i := range players {
		peer := netplay.PeerID(100 + i)
		if err := w.AddPlayer(peer, fmt.Sprintf("冒险者%02d", i), uint8(i%3)); err != nil {
			tb.Fatal(err)
		}
		var x, z float64
		if i < town {
			a := float64(i) * 2.39996
			r := 25 * math.Sqrt(float64(i)/float64(town))
			x, z = r*math.Cos(a), r*math.Sin(a)
		} else {
			g := (i - town) / 4
			ga := float64(g) * 2.39996
			gr := 80 + float64(g%5)*42
			x, z = gr*math.Cos(ga)+float64(i%4)*3, gr*math.Sin(ga)+float64(i%3)*3
		}
		w.PlaceArrival(peer, float32(x), float32(z))
		peers = append(peers, peer)
	}
	_ = w.DrainProfileUpdates()
	return w, peers
}

// driveBench applies one tick of input: everyone walks, the open-world groups cast at monsters.
func driveBench(w *sim.World, peers []netplay.PeerID, tick int) {
	for i, p := range peers {
		a := float64(tick)*0.05 + float64(i)
		in := protocol.Input{MoveX: float32(math.Cos(a)) * 0.5, MoveZ: float32(math.Sin(a)) * 0.5}
		if i >= len(peers)*2/5 && (tick+i)%20 == 0 {
			in.CastSlot = uint8((tick/20+i)%4 + 1)
		}
		w.ApplyInput(p, in)
	}
}

// BenchmarkWorldStepHub50 is one tick of a full 50-player hub shard with everyone moving and the open-world groups fighting.
func BenchmarkWorldStepHub50(b *testing.B) {
	w, peers := newBenchHub(b, 50)
	for tick := range 60 {
		driveBench(w, peers, tick)
		w.Step()
		_ = w.DrainProfileUpdates()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		driveBench(w, peers, 60+i)
		w.Step()
		if i%30 == 0 {
			b.StopTimer()
			_ = w.DrainProfileUpdates()
			b.StartTimer()
		}
	}
}

// newBenchDungeon is a trinity party fighting a dungeon boss: one human leader and the AI companions that fill the tank, healer and damage roles.
func newBenchDungeon(tb testing.TB) (*sim.World, netplay.PeerID) {
	tb.Helper()
	w, err := sim.NewWorld(502, sim.DefaultTickRate)
	if err != nil {
		tb.Fatal(err)
	}
	w.SetStore(progression.NewMemoryStore())
	w.SetFillBots(true)
	const peer = netplay.PeerID(7)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		tb.Fatal(err)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	w.Step()
	if w.Zone() != protocol.ZoneDungeon {
		tb.Fatal("bench party did not enter the dungeon")
	}
	// The scene measures the boss fight, so it skips the wing's trash packs and mini-boss.
	w.SkipWingToFinalBossForTest()
	_ = w.DrainProfileUpdates()
	return w, peer
}

// BenchmarkWorldStepDungeonParty is one tick of a trinity-party boss fight with abilities, adds and AI companions.
func BenchmarkWorldStepDungeonParty(b *testing.B) {
	w, peer := newBenchDungeon(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		in := protocol.Input{MoveX: 0.2, TargetID: sim.BossEntityID}
		if i%10 == 0 {
			in.CastSlot = uint8(i/10%4 + 1)
		}
		w.ApplyInput(peer, in)
		w.Step()
		if i%30 == 0 {
			b.StopTimer()
			_ = w.DrainProfileUpdates()
			if w.Snapshot().EncounterState != protocol.EncounterActive {
				// Keep fighting: a won or wiped encounter would make later ticks idle.
				w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagRestart})
			}
			b.StartTimer()
		}
	}
}

// BenchmarkHubAOIQuery50 prepares the AOI grid for a 50-player shard and filters the visible players of every observer, as one snapshot fan-out does.
func BenchmarkHubAOIQuery50(b *testing.B) {
	w, _ := newBenchHub(b, 50)
	var snap protocol.Snapshot
	w.FillSnapshot(&snap)
	aoi := sim.NewHubAOI(32, 2)
	var scratch []protocol.PlayerSnapshot
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		aoi.PreparePlayers(snap.Players)
		for i := range snap.Players {
			scratch = aoi.FilterPlayersInto(scratch[:0], snap.Players[i].PeerID, snap.Players)
		}
	}
}

// The ceilings sit roughly 15x above the reference numbers recorded in docs/architecture/server-runtime.md (blackmac, Ryzen 9 3900X) so slower CI runners pass while an order-of-magnitude regression fails; the hub tick ceiling also never exceeds the 3 ms per-tick budget of a 50-player shard.
func TestBenchmarkCeilingHubTick50(t *testing.T) {
	checkCeiling(t, ceiling{name: "50-player hub tick", perOp: time.Millisecond, allocs: 64, bench: BenchmarkWorldStepHub50})
}

func TestBenchmarkCeilingDungeonTick(t *testing.T) {
	checkCeiling(t, ceiling{name: "trinity-party dungeon tick", perOp: 100 * time.Microsecond, allocs: 64, bench: BenchmarkWorldStepDungeonParty})
}

func TestBenchmarkCeilingAOIQuery50(t *testing.T) {
	checkCeiling(t, ceiling{name: "AOI query, 50 observers", perOp: 100 * time.Microsecond, allocs: 0, bench: BenchmarkHubAOIQuery50})
}

// TestBenchScenesDoRealWork guards the benchmarks themselves: the dungeon scene must be a live boss fight that takes damage and the hub scene must keep all 50 players seated, otherwise the ceilings would measure an idle world.
func TestBenchScenesDoRealWork(t *testing.T) {
	w, peer := newBenchDungeon(t)
	start := w.Snapshot()
	if start.EncounterState != protocol.EncounterActive || start.Boss.HP <= 0 {
		t.Fatalf("dungeon bench scene is not an active boss fight: state=%d boss hp=%d", start.EncounterState, start.Boss.HP)
	}
	if len(start.Players) < 3 {
		t.Fatalf("dungeon bench scene has %d party members, want a full trinity of at least 3", len(start.Players))
	}
	for i := range 600 {
		in := protocol.Input{MoveX: 0.2, TargetID: sim.BossEntityID}
		if i%10 == 0 {
			in.CastSlot = uint8(i/10%4 + 1)
		}
		w.ApplyInput(peer, in)
		w.Step()
	}
	end := w.Snapshot()
	if end.EncounterState == protocol.EncounterActive && end.Boss.HP >= start.Boss.HP {
		t.Fatalf("boss took no damage in 20 s of the dungeon bench scene: hp %d -> %d", start.Boss.HP, end.Boss.HP)
	}

	hub, peers := newBenchHub(t, 50)
	for tick := range 90 {
		driveBench(hub, peers, tick)
		hub.Step()
	}
	if got := len(hub.Snapshot().Players); got != 50 {
		t.Fatalf("hub bench scene has %d players, want 50", got)
	}
}
