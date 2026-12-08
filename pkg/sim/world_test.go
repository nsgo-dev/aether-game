package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestWorldCastDamagesBossAndBuildsThreat(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	tank := netplay.PeerID(2)
	dps := netplay.PeerID(3)
	if err := w.AddPlayer(tank, "Vanguard", 0); err != nil {
		t.Fatalf("AddPlayer tank: %v", err)
	}
	if err := w.AddPlayer(dps, "Arcanist", 2); err != nil {
		t.Fatalf("AddPlayer dps: %v", err)
	}

	initialBossHP := w.Snapshot().Boss.HP

	// DPS casts slot 1 (Arcane Bolt, 450ms cast); Tank casts slot 3 (Aegis Ward, instant taunt + shield).
	w.ApplyInput(dps, protocol.Input{Seq: 1, CastSlot: 1})
	w.ApplyInput(tank, protocol.Input{Seq: 1, CastSlot: 3})

	for range 20 {
		w.Step()
	}

	snap := w.Snapshot()
	if snap.Boss.HP >= initialBossHP {
		t.Fatalf("boss HP = %d, want < %d after Arcane Bolt", snap.Boss.HP, initialBossHP)
	}
	if snap.Boss.TargetPeer != uint32(tank) {
		t.Fatalf("boss target = %d, want tank peer %d (taunt threat)", snap.Boss.TargetPeer, tank)
	}
	if snap.Players[0].Flags&protocol.PlayerFlagShielded == 0 {
		t.Fatalf("expected tank to carry PlayerFlagShielded after Aegis Ward")
	}
}

func TestWorldMovingInterruptsCast(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	p := netplay.PeerID(2)
	if err := w.AddPlayer(p, "Arcanist", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	initialBossHP := w.Snapshot().Boss.HP

	w.ApplyInput(p, protocol.Input{Seq: 1, CastSlot: 1})
	w.Step()
	if w.Snapshot().Players[0].CastingSlot != 1 {
		t.Fatalf("expected player to be casting slot 1")
	}

	// Move on next tick to cancel the cast.
	w.ApplyInput(p, protocol.Input{Seq: 2, MoveX: 1})
	for range 20 {
		w.Step()
	}
	if w.Snapshot().Boss.HP != initialBossHP {
		t.Fatalf("boss HP = %d, want unchanged %d after interrupted cast", w.Snapshot().Boss.HP, initialBossHP)
	}
}

func TestBossTelegraphAppears(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	if err := w.AddPlayer(netplay.PeerID(2), "Tank", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	sawTelegraph := false
	for range 260 {
		w.Step()
		if w.Snapshot().Boss.TelegraphRadius > 0 {
			sawTelegraph = true
			break
		}
	}
	if !sawTelegraph {
		t.Fatal("expected boss to begin Solar Nova telegraph within 260 ticks")
	}
}
