package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func setupBenchWorld(b *testing.B, hub bool) *sim.World {
	b.Helper()
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		b.Fatal(err)
	}
	w.SetStartInHub(hub)
	w.SetFillBots(true)
	if err := w.AddPlayer(netplay.PeerID(1), "星澜", 0); err != nil {
		b.Fatal(err)
	}
	// Activate a couple of buffs so buff collection runs realistically.
	w.ApplyCommand(netplay.PeerID(1), protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActHomeRestBuff})
	w.ApplyCommand(netplay.PeerID(1), protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestBless})
	_ = w.DrainProfileUpdates()
	return w
}

func BenchmarkWorldStepHub(b *testing.B) {
	w := setupBenchWorld(b, true)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		w.Step()
	}
}

func BenchmarkWorldStepDungeon(b *testing.B) {
	w := setupBenchWorld(b, false)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		w.Step()
	}
}

func BenchmarkWorldSnapshotHub(b *testing.B) {
	w := setupBenchWorld(b, true)
	w.Step()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = w.Snapshot()
	}
}

func BenchmarkWorldFillSnapshotHub(b *testing.B) {
	w := setupBenchWorld(b, true)
	w.Step()
	var snap protocol.Snapshot
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		w.FillSnapshot(&snap)
	}
}

func BenchmarkWorldSnapshotDungeon(b *testing.B) {
	w := setupBenchWorld(b, false)
	w.Step()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = w.Snapshot()
	}
}

func BenchmarkHubAOIFilter24Players(b *testing.B) {
	aoi := sim.NewHubAOI(32.0, 2)
	players := make([]protocol.PlayerSnapshot, 24)
	for i := range players {
		players[i] = protocol.PlayerSnapshot{
			PeerID: netplay.PeerID(i + 1),
			X:      float32(i%6)*18 - 45,
			Z:      float32(i/6)*18 - 30,
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		aoi.PreparePlayers(players)
		for i := range players {
			_ = aoi.FilterPlayers(players[i].PeerID, players)
		}
	}
}

func BenchmarkHubAOIFilterInto24Players(b *testing.B) {
	aoi := sim.NewHubAOI(32.0, 2)
	players := make([]protocol.PlayerSnapshot, 24)
	for i := range players {
		players[i] = protocol.PlayerSnapshot{
			PeerID: netplay.PeerID(i + 1),
			X:      float32(i%6)*18 - 45,
			Z:      float32(i/6)*18 - 30,
		}
	}
	var scratch []protocol.PlayerSnapshot
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		aoi.PreparePlayers(players)
		for i := range players {
			scratch = aoi.FilterPlayersInto(scratch[:0], players[i].PeerID, players)
		}
	}
}
