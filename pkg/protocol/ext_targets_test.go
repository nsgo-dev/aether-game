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

// TestAddTargetFilterKeepsOnlyTheObserversMonsters checks that a per-observer snapshot keeps the attack targets of the monsters in its view, drops the rest (and the field when none remain), keeps other fields and leaves the room's ext untouched.
func TestAddTargetFilterKeepsOnlyTheObserversMonsters(t *testing.T) {
	other := protocol.ExtField{Tag: protocol.ExtTagTelegraphs, Data: []byte{9}}
	full := []protocol.ExtField{
		{Tag: protocol.ExtTagAddTargets, Data: protocol.AppendAddTargets(nil, []protocol.AddTarget{{EntityID: 100, TargetPeer: 1}, {EntityID: 101, TargetPeer: 2}, {EntityID: 102, TargetPeer: 3}})},
		other,
	}
	fullLen := len(full[0].Data)
	var f protocol.AddTargetFilter
	got := f.ForObserver(full, []protocol.AddSnapshot{{EntityID: 102}, {EntityID: 100}})
	data, ok := protocol.ExtGet(got, protocol.ExtTagAddTargets)
	if !ok || len(data) != 2+8*2 {
		t.Fatalf("filtered payload = %v, want the 2 monsters in view", data)
	}
	if peer, ok := protocol.AddTargetOf(data, 102); !ok || peer != 3 {
		t.Fatalf("AddTargetOf(102) = %d %v", peer, ok)
	}
	if _, ok := protocol.AddTargetOf(data, 101); ok {
		t.Fatal("a monster outside the view kept its target entry")
	}
	if _, ok := protocol.ExtGet(got, protocol.ExtTagTelegraphs); !ok {
		t.Fatal("the other extension field was dropped")
	}
	if len(full[0].Data) != fullLen {
		t.Fatal("the room's ext was modified")
	}
	got = f.ForObserver(full, []protocol.AddSnapshot{{EntityID: 555}})
	if _, ok := protocol.ExtGet(got, protocol.ExtTagAddTargets); ok || len(got) != 1 {
		t.Fatalf("with no monster in view the field must be dropped, got %+v", got)
	}
	if got = f.ForObserver([]protocol.ExtField{{Tag: protocol.ExtTagAddTargets, Data: []byte{5}}}, nil); len(got) != 1 || len(got[0].Data) != 1 {
		t.Fatal("a malformed field must pass through unchanged")
	}
}
