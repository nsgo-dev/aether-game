package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
