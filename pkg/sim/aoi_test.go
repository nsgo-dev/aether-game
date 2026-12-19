package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestHubAOISpatialCulling(t *testing.T) {
	aoi := sim.NewHubAOI(10.0, 1) // 3x3 cells = 30m x 30m local window

	// Place 60 players across a 200m line along X (plus a tight cluster near origin).
	players := make([]protocol.PlayerSnapshot, 0, 60)
	// Observer at (0, 0) + 4 nearby friends within 8m.
	for i := range 5 {
		players = append(players, protocol.PlayerSnapshot{
			PeerID: netplay.PeerID(i + 1),
			X:      float32(i) * 2.0,
			Z:      float32(i%2) * 2.0,
		})
	}
	// 55 distant hub players spread from X=40m to X=205m.
	for i := range 55 {
		players = append(players, protocol.PlayerSnapshot{
			PeerID: netplay.PeerID(i + 6),
			X:      40.0 + float32(i)*3.0,
			Z:      float32(i%5) * 8.0,
		})
	}

	aoi.PreparePlayers(players)
	if aoi.AllMutuallyVisible() {
		t.Fatalf("expected AllMutuallyVisible()=false for 200m spread")
	}
	filtered := aoi.FilterPlayers(netplay.PeerID(1), players)

	if len(filtered) != 5 {
		t.Fatalf("visible hub players = %d, want 5 (self + 4 nearby)", len(filtered))
	}
	for _, p := range filtered {
		if p.PeerID > 5 {
			t.Fatalf("distant peer %d leaked into observer AOI", p.PeerID)
		}
	}

	// Tight cluster inside radius must report AllMutuallyVisible()=true and return all peers.
	aoi.PreparePlayers(players[:5])
	if !aoi.AllMutuallyVisible() {
		t.Fatalf("expected AllMutuallyVisible()=true for tight 8m cluster")
	}
	allVis := aoi.FilterPlayersInto(nil, netplay.PeerID(1), players[:5])
	if len(allVis) != 5 {
		t.Fatalf("tight cluster visible = %d, want 5", len(allVis))
	}
}

func TestWorldChatRollAndCraftCommand(t *testing.T) {
	w, err := sim.NewWorld(77, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	peer := netplay.PeerID(10)
	if err := w.AddPlayer(peer, "Aether", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	// Normal chat preserves sender name and trims whitespace.
	out, ok := w.HandleChat(peer, protocol.ChatMessage{Text: "  hello party  "})
	if !ok || out.System || out.Sender != "Aether" || out.Text != "hello party" {
		t.Fatalf("HandleChat normal = (%+v, %v)", out, ok)
	}

	// /roll produces a deterministic system roll message.
	rollOut, ok := w.HandleChat(peer, protocol.ChatMessage{Text: "/roll"})
	if !ok || !rollOut.System || rollOut.Sender != "System" {
		t.Fatalf("HandleChat /roll = (%+v, %v)", rollOut, ok)
	}

	// CmdCraft with 0 shards produces a helpful notice instead of crashing.
	w.DrainProfileUpdates()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdCraft, Arg: 255})
	updates := w.DrainProfileUpdates()
	prof, exists := updates[peer]
	if !exists || prof.LastNotice == "" {
		t.Fatalf("expected insufficient-shards notice after CmdCraft, got %+v", updates)
	}
}

func TestAstralCitadelWingTwoEncounter(t *testing.T) {
	w, err := sim.NewWorld(88, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(true)
	peer := netplay.PeerID(20)
	if err := w.AddPlayer(peer, "Traveler", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 2})
	w.Step()
	snap := w.Snapshot()
	if snap.Zone != protocol.ZoneDungeon || snap.EncounterIndex != 2 {
		t.Fatalf("expected ZoneDungeon Wing 2, got zone=%d wing=%d", snap.Zone, snap.EncounterIndex)
	}
	// The wing opens on its first trash pack with the next boss (the Orbit Magistrate mini-boss) sealed; the Astral Arbiter itself waits at the end of the route.
	if snap.Boss.MaxHP != 1550 {
		t.Fatalf("sealed mini-boss MaxHP = %d, want 1550", snap.Boss.MaxHP)
	}
	stage, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagWingStage)
	if !ok {
		t.Fatal("snapshot lacks the wing stage")
	}
	v, err := protocol.DecodeWingStage(stage)
	if err != nil || v.Stage != 0 || v.Kind != protocol.WingStagePack || v.Bosses != 2 || v.AddsLeft == 0 {
		t.Fatalf("wing stage = %+v, %v; want the first trash pack of a 2-boss route", v, err)
	}
	w.SkipWingToFinalBossForTest()
	if snap := w.Snapshot(); snap.Boss.MaxHP != 2600 {
		t.Fatalf("Astral Arbiter MaxHP = %d, want 2600", snap.Boss.MaxHP)
	}
}
