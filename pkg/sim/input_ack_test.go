package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func snapshotAck(t *testing.T, w *World, peer netplay.PeerID) (protocol.InputAck, bool) {
	t.Helper()
	var snap protocol.Snapshot
	w.FillSnapshot(&snap)
	payload, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagInputAck)
	if !ok {
		return protocol.InputAck{}, false
	}
	return protocol.InputAckFor(payload, uint32(peer))
}

func TestMovementBurstSpansAtMostTwoTicks(t *testing.T) {
	const peer = netplay.PeerID(1)
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
	p := w.players[peer]
	z := p.z
	for seq := uint32(1); seq <= 8; seq++ {
		w.ApplyInput(peer, protocol.Input{Seq: seq, MoveZ: -1, SnapshotAck: uint64(seq)})
	}
	for tick, want := range []uint32{7, 8, 8} {
		w.Step()
		ack, ok := snapshotAck(t, w, peer)
		if !ok || ack.Seq != want {
			t.Fatalf("tick %d: ack = %+v, want sequence %d", tick, ack, want)
		}
		wantZ := z - float32(min(2, tick+1))*ack.Speed/float32(w.tickRate)
		if diff := p.z - wantZ; diff > 0.001 || diff < -0.001 {
			t.Fatalf("tick %d: z = %v, want %v", tick, p.z, wantZ)
		}
	}
}

func TestMovementBurstInterrupted(t *testing.T) {
	const peer = netplay.PeerID(1)
	for _, tc := range []struct {
		name string
		next protocol.Input
	}{
		{"turn", protocol.Input{Seq: 3, MoveX: 1}},
		{"reverse", protocol.Input{Seq: 3, MoveZ: 1}},
		{"change speed", protocol.Input{Seq: 3, MoveZ: -0.5}},
		{"cast", protocol.Input{Seq: 3, MoveZ: -1, CastSlot: 1}},
		{"press", protocol.Input{Seq: 3, MoveZ: -1, Flags: protocol.InputFlagUseHP}},
		{"gap", protocol.Input{Seq: 4, MoveZ: -1}},
		{"duplicate", protocol.Input{Seq: 2, MoveZ: -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
			p := w.players[peer]
			w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
			w.ApplyInput(peer, protocol.Input{Seq: 2, MoveZ: -1})
			w.Step()
			x, z := p.x, p.z
			w.ApplyInput(peer, tc.next)
			w.Step()
			if p.ackSeq != tc.next.Seq || p.hasInput {
				t.Fatalf("new command delayed: ack %d, pending %v", p.ackSeq, p.hasInput)
			}
			if (tc.next.MoveZ == 0 && p.z != z) || (tc.next.MoveZ > 0 && p.z <= z) || (tc.next.MoveX != 0) != (p.x > x) {
				t.Fatalf("unexpected movement: (%v,%v) -> (%v,%v)", x, z, p.x, p.z)
			}
			x, z = p.x, p.z
			w.Step()
			if p.x != x || p.z != z {
				t.Fatal("movement continued without another input")
			}
		})
	}
}

// TestMovementStopAppliesPendingMove checks a stop that arrives while the last move is still waiting to be applied: the move runs on the stop's tick and the stop is acknowledged in the same tick, so the step the client predicted is kept and no movement follows.
func TestMovementStopAppliesPendingMove(t *testing.T) {
	const peer = netplay.PeerID(1)
	// pair applies seq 1 and 2 with only the first tick stepped, leaving the second step owed.
	setupPair := func(t *testing.T) (w *World, p *playerState, step float32) {
		t.Helper()
		w = newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
		p = w.players[peer]
		z0 := p.z
		w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
		w.ApplyInput(peer, protocol.Input{Seq: 2, MoveZ: -1})
		w.Step()
		return w, p, z0 - p.z
	}
	t.Run("after a paired burst", func(t *testing.T) {
		w, p, step := setupPair(t)
		z := p.z
		w.ApplyInput(peer, protocol.Input{Seq: 3})
		w.Step()
		if p.ackSeq != 3 || p.hasInput {
			t.Fatalf("stop was delayed: ack %d, pending %v", p.ackSeq, p.hasInput)
		}
		if diff := (p.z - (z - step)); diff > 0.001 || diff < -0.001 {
			t.Fatalf("stop tick moved to z=%v, want one owed step to %v", p.z, z-step)
		}
		z = p.z
		w.Step()
		if p.z != z {
			t.Fatal("movement continued after the stop")
		}
	})
	t.Run("same tick with a pair still owed", func(t *testing.T) {
		w, p, step := setupPair(t)
		z := p.z
		w.ApplyInput(peer, protocol.Input{Seq: 3, MoveZ: -1})
		w.ApplyInput(peer, protocol.Input{Seq: 4})
		// Two steps are still owed when the stop arrives: the first runs now, the second on the stop's tick.
		w.Step()
		if p.ackSeq != 2 || !p.hasInput {
			t.Fatalf("first owed step: ack %d, pending %v", p.ackSeq, p.hasInput)
		}
		if diff := (p.z - (z - step)); diff > 0.001 || diff < -0.001 {
			t.Fatalf("first owed step moved to z=%v, want %v", p.z, z-step)
		}
		z = p.z
		w.Step()
		if p.ackSeq != 4 || p.hasInput {
			t.Fatalf("stop was delayed: ack %d, pending %v", p.ackSeq, p.hasInput)
		}
		if diff := (p.z - (z - step)); diff > 0.001 || diff < -0.001 {
			t.Fatalf("second owed step moved to z=%v, want %v", p.z, z-step)
		}
		z = p.z
		w.Step()
		if p.z != z {
			t.Fatal("movement continued after the stop")
		}
	})
	t.Run("stop before the reordered move", func(t *testing.T) {
		const one = netplay.PeerID(1)
		w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{one: "Walker"})
		p := w.players[one]
		w.ApplyInput(one, protocol.Input{Seq: 1, MoveZ: -1})
		w.Step()
		z := p.z
		w.ApplyInput(one, protocol.Input{Seq: 3})
		w.ApplyInput(one, protocol.Input{Seq: 2, MoveZ: -1})
		w.Step()
		if p.ackSeq != 2 || p.hasInput || p.z >= z {
			t.Fatalf("older move lost to a reordered stop: ack %d z %v -> %v", p.ackSeq, z, p.z)
		}
		after := p.z
		w.Step()
		if p.z != after {
			t.Fatal("movement continued without another input")
		}
	})
}

// TestReorderedMovesAndRepeats checks that an identical consecutive move arriving after the newer one still runs both steps over two ticks, and that the client's repeated packet for a queued sequence is ignored instead of consuming another tick.
func TestReorderedMovesAndRepeats(t *testing.T) {
	const peer = netplay.PeerID(1)
	t.Run("reordered identical moves", func(t *testing.T) {
		w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
		p := w.players[peer]
		z0 := p.z
		w.ApplyInput(peer, protocol.Input{Seq: 2, MoveZ: -1})
		w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
		w.Step()
		step := z0 - p.z
		if p.ackSeq != 1 || step <= 0 {
			t.Fatalf("first tick ack %d moved %v, want ack 1 and one step", p.ackSeq, step)
		}
		w.Step()
		if p.ackSeq != 2 {
			t.Fatalf("second tick ack %d, want 2", p.ackSeq)
		}
		if diff := (p.z - (z0 - 2*step)); diff > 0.001 || diff < -0.001 {
			t.Fatalf("two reordered moves moved to z=%v, want two steps to %v", p.z, z0-2*step)
		}
	})
	t.Run("repeated pending input", func(t *testing.T) {
		w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
		p := w.players[peer]
		z0 := p.z
		w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
		w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
		w.Step()
		step := z0 - p.z
		if p.ackSeq != 1 || step <= 0 || p.hasInput {
			t.Fatalf("repeated pending input: ack %d, moved %v, pending %v", p.ackSeq, step, p.hasInput)
		}
		w.Step()
		if p.z != z0-step {
			t.Fatal("repeated input moved a second time")
		}
	})
}

func TestMovementBurstInterruptedByRootOrLatePress(t *testing.T) {
	const peer = netplay.PeerID(1)
	for _, root := range []bool{false, true} {
		w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
		p := w.players[peer]
		z := p.z
		w.ApplyInput(peer, protocol.Input{Seq: 2, MoveZ: -1})
		w.ApplyInput(peer, protocol.Input{Seq: 3, MoveZ: -1})
		if root {
			if !w.applyEnemyEffect("attacker", "cc-root", p.sheet, p, false) {
				t.Fatal("root was not applied")
			}
		} else {
			w.ApplyInput(peer, protocol.Input{Seq: 1, Flags: protocol.InputFlagUseHP})
		}
		w.Step()
		if p.hasInput || p.ackSeq != 3 || (root && p.z != z) || (!root && !p.prevUseHP) {
			t.Fatalf("root=%v: ack %d, pending %v, z change %v, press %v", root, p.ackSeq, p.hasInput, p.z-z, p.prevUseHP)
		}
	}
}

func TestMovementBurstCannotCrossTeleport(t *testing.T) {
	const peer = netplay.PeerID(1)
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
	p := w.players[peer]
	w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
	w.ApplyInput(peer, protocol.Input{Seq: 2, MoveZ: -1})
	w.teleportPlayer(p, p.x+1, p.z, "Arrival")
	x, z := p.x, p.z
	for range 2 {
		w.Step()
		if p.x != x || p.z != z || p.ackSeq != 2 {
			t.Fatalf("pre-teleport input carried to arrival: (%v,%v) -> (%v,%v), ack %d", x, z, p.x, p.z, p.ackSeq)
		}
	}
}

func TestDelayedMovementCannotUndoStop(t *testing.T) {
	const peer = netplay.PeerID(1)
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{peer: "Walker"})
	p := w.players[peer]
	w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: -1})
	w.Step()
	w.ApplyInput(peer, protocol.Input{Seq: 3})
	w.Step()
	x, z := p.x, p.z
	for _, seq := range []uint32{2, 3} {
		w.ApplyInput(peer, protocol.Input{Seq: seq, MoveZ: -1})
		w.Step()
		if p.x != x || p.z != z || p.ackSeq != 3 {
			t.Fatalf("delayed input %d undid stop: position (%v,%v) -> (%v,%v), ack %d", seq, x, z, p.x, p.z, p.ackSeq)
		}
	}
}

func TestSettlementConsumesInputsBeforeRetry(t *testing.T) {
	for _, state := range []uint8{protocol.EncounterWipe, protocol.EncounterVictory} {
		w, ps := newEncounterTestWorld(t, 0, 0, 2)
		p := ps[0]
		w.encounterState = state
		w.ApplyInput(p.peerID, protocol.Input{Seq: 10, MoveX: 1, CastSlot: 1})
		w.Step()
		if ack, ok := snapshotAck(t, w, p.peerID); !ok || ack.Seq != 10 || ack.Speed != 0 {
			t.Errorf("state %d did not consume the ignored input: ack=%+v ok=%v", state, ack, ok)
		}
		w.ApplyInput(p.peerID, protocol.Input{Seq: 11, MoveX: -1, CastSlot: 2, Flags: protocol.InputFlagRestart})
		w.Step()
		x, z := p.x, p.z
		if ack, ok := snapshotAck(t, w, p.peerID); !ok || ack.Seq != 11 || ack.Speed != 0 || p.hasInput {
			t.Errorf("state %d carried a pending action through restart: ack=%+v pending=%v", state, ack, p.hasInput)
		}
		w.Step()
		if w.encounterState != protocol.EncounterActive || p.x != x || p.z != z || p.gcdTicks != 0 {
			t.Errorf("state %d replayed movement or a cast after retry", state)
		}
	}
}

func TestHubRestartDoesNotResetPlayers(t *testing.T) {
	w, p := hubTestWorld(t, 0, 45, 30)
	x, z := p.x, p.z
	kill(p)
	w.ApplyInput(p.peerID, protocol.Input{Seq: 1, Flags: protocol.InputFlagRestart})
	w.Step()
	if !p.isDead() || p.x != x || p.z != z {
		t.Fatal("a dungeon restart moved or revived a fallen player in the open world")
	}
}

// TestSnapshotAcknowledgesAppliedInputs checks the input acknowledgement the client reconciles its prediction against: the newest applied sequence and the move speed, nothing before the first input, zero speed while rooted, and an out-of-order older input never moving the acknowledgement backwards.
func TestSnapshotAcknowledgesAppliedInputs(t *testing.T) {
	w, err := NewWorld(77, DefaultTickRate)
	if err != nil {
		t.Fatal(err)
	}
	w.SetRole(RoleHub)
	const peer = netplay.PeerID(4)
	if err := w.AddPlayer(peer, "Pathfinder", 0); err != nil {
		t.Fatal(err)
	}
	w.Step()
	if _, ok := snapshotAck(t, w, peer); ok {
		t.Fatal("a player that sent no input must not be acknowledged")
	}

	p := w.players[peer]
	x0, z0 := p.x, p.z
	w.ApplyInput(peer, protocol.Input{Seq: 1, MoveZ: 1})
	w.Step()
	ack, ok := snapshotAck(t, w, peer)
	if !ok || ack.Seq != 1 {
		t.Fatalf("ack after input 1 = %+v, %v", ack, ok)
	}
	moved := (p.z - z0) * float32(w.tickRate)
	if diff := ack.Speed - moved; diff > 0.02 || diff < -0.02 || p.x != x0 {
		t.Fatalf("acknowledged speed %.3f m/s, but the input moved the player at %.3f m/s", ack.Speed, moved)
	}

	// Input 3 arrives before the delayed input 2: 2 must not replace it.
	w.ApplyInput(peer, protocol.Input{Seq: 3, MoveX: 1})
	w.ApplyInput(peer, protocol.Input{Seq: 2, MoveZ: -1, Flags: protocol.InputFlagUseHP})
	if p.pendingInput.Seq != 3 || p.pendingInput.MoveX != 1 || p.pendingInput.Flags&protocol.InputFlagUseHP == 0 {
		t.Fatalf("pending input after a reordered older one = %+v; want seq 3's movement with seq 2's presses", p.pendingInput)
	}
	w.Step()
	if ack, _ := snapshotAck(t, w, peer); ack.Seq != 3 {
		t.Fatalf("ack = %d, want 3", ack.Seq)
	}
	// A tick without new input keeps the last acknowledgement.
	w.Step()
	if ack, _ := snapshotAck(t, w, peer); ack.Seq != 3 {
		t.Fatalf("ack after an idle tick = %d, want 3", ack.Seq)
	}

	// Rooted: the server reports that inputs do not move the player.
	if !w.applyEnemyEffect("attacker", "cc-root", p.sheet, p, false) {
		t.Fatal("root was not applied")
	}
	w.ApplyInput(peer, protocol.Input{Seq: 4, MoveX: 1})
	w.Step()
	if ack, _ := snapshotAck(t, w, peer); ack.Seq != 4 || ack.Speed != 0 {
		t.Fatalf("ack while rooted = %+v, want seq 4 at speed 0", ack)
	}
}
