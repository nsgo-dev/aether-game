package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestMountSummonSpeedBoostAutoDismountAndDungeonBlock(t *testing.T) {
	w, err := sim.NewWorld(301, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Measure baseline on-foot distance moved in 15 ticks.
	startX := w.Snapshot().Players[0].X
	for tick := range 15 {
		w.ApplyInput(peer, protocol.Input{Seq: uint32(tick + 1), MoveX: 1})
		w.Step()
	}
	footDist := w.Snapshot().Players[0].X - startX

	// 2. Toggle mount in Hub -> mounts Windrunner Steed (ID 1, +60% speed) & emits BuffMounted.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActToggle})
	snap := w.Snapshot()
	if snap.Players[0].MountID != 1 {
		t.Fatalf("expected MountID=1 after MountActToggle, got %d", snap.Players[0].MountID)
	}
	if bf, ok := findBuff(snap.Players[0].Buffs, protocol.BuffMounted); !ok || bf.Stacks != 1 {
		t.Fatalf("expected BuffMounted(Stacks=1) in snapshot, got %+v", snap.Players[0].Buffs)
	}

	// 3. Measure mounted distance moved in 15 ticks -> every mount is at least 1.6x walking speed (progression.MinMountSpeedPct).
	mountStartX := w.Snapshot().Players[0].X
	for tick := range 15 {
		w.ApplyInput(peer, protocol.Input{Seq: uint32(tick + 20), MoveX: 1})
		w.Step()
	}
	mountDist := w.Snapshot().Players[0].X - mountStartX
	if mountDist < footDist*1.55 {
		t.Fatalf("expected mounted travel (%.2f) to be ~1.6x on-foot (%.2f)", mountDist, footDist)
	}

	// 4. Casting a skill auto-dismounts cleanly.
	w.ApplyInput(peer, protocol.Input{Seq: 50, CastSlot: 3})
	w.Step()
	if w.Snapshot().Players[0].MountID != 0 {
		t.Fatalf("expected skill cast to auto-dismount, got MountID=%d", w.Snapshot().Players[0].MountID)
	}

	// 5. Re-mount, then clicking BuffMounted (CmdCancelBuff) dismounts cleanly.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActToggle})
	if w.Snapshot().Players[0].MountID != 1 {
		t.Fatal("expected re-mount to succeed")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdCancelBuff, Arg: protocol.BuffMounted})
	if w.Snapshot().Players[0].MountID != 0 {
		t.Fatal("expected CmdCancelBuff(BuffMounted) to dismount")
	}

	// 6. Entering Dungeon auto-dismounts and prevents summoning mounts inside Dungeon.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActToggle})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if w.Snapshot().Players[0].MountID != 0 {
		t.Fatal("expected entering Dungeon to auto-dismount")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActToggle})
	if w.Snapshot().Players[0].MountID != 0 {
		t.Fatal("expected mounting inside Dungeon to be rejected")
	}
}
