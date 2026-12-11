package protocol_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// TestAddTargetsPayloadRoundTrip checks the ExtTagAddTargets payload codec, its malformed-input handling and its trip through an encoded Snapshot.
func TestAddTargetsPayloadRoundTrip(t *testing.T) {
	payload := protocol.AppendAddTargets(nil, []protocol.AddTarget{{EntityID: 1, TargetPeer: 10}, {EntityID: 2, TargetPeer: 20}})
	if peer, ok := protocol.AddTargetOf(payload, 2); !ok || peer != 20 {
		t.Fatalf("AddTargetOf(2) = %d %v", peer, ok)
	}
	if _, ok := protocol.AddTargetOf(payload, 3); ok {
		t.Fatal("unknown entity must report no target")
	}
	if _, ok := protocol.AddTargetOf(payload[:len(payload)-1], 1); ok {
		t.Fatal("a truncated payload must report no target")
	}
	if _, ok := protocol.AddTargetOf(nil, 1); ok {
		t.Fatal("an empty payload must report no target")
	}

	many := make([]protocol.AddTarget, 400)
	for i := range many {
		many[i] = protocol.AddTarget{EntityID: uint32(i + 1), TargetPeer: 1}
	}
	big := protocol.AppendAddTargets(nil, many)
	if _, ok := protocol.AddTargetOf(big, 256); !ok {
		t.Fatal("entries up to the cap must survive")
	}
	if _, ok := protocol.AddTargetOf(big, 257); ok {
		t.Fatal("entries past the cap must be dropped")
	}
	if !protocol.ExtValid(protocol.ExtSet(nil, protocol.ExtTagAddTargets, big)) {
		t.Fatal("a capped add-target payload must fit one extension block")
	}

	snap := protocol.Snapshot{Tick: 9, Ext: protocol.ExtSet(nil, protocol.ExtTagAddTargets, payload)}
	got, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	data, ok := protocol.ExtGet(got.Ext, protocol.ExtTagAddTargets)
	if !ok {
		t.Fatal("add targets lost on the wire")
	}
	if peer, ok := protocol.AddTargetOf(data, 1); !ok || peer != 10 {
		t.Fatalf("decoded AddTargetOf(1) = %d %v", peer, ok)
	}
}
