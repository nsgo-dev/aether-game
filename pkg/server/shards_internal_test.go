package server

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestNearestCapperKeepsObserverAndClosestPlayers(t *testing.T) {
	const n = protocol.MaxPlayers + 8
	players := make([]protocol.PlayerSnapshot, n)
	for i := range players {
		// Player i stands i metres east of the origin; the observer stands at the far end.
		players[i] = protocol.PlayerSnapshot{PeerID: netplay.PeerID(i + 1), X: float32(i)}
	}
	observer := netplay.PeerID(n)
	var c nearestCapper
	got := c.capFor(observer, players)
	if len(got) != protocol.MaxPlayers {
		t.Fatalf("kept %d players, want %d", len(got), protocol.MaxPlayers)
	}
	seen := make(map[netplay.PeerID]bool, len(got))
	for i, p := range got {
		seen[p.PeerID] = true
		if i > 0 && got[i-1].PeerID >= p.PeerID {
			t.Fatal("capping must preserve the snapshot's player order")
		}
	}
	if !seen[observer] {
		t.Fatal("the observer must always see itself")
	}
	// The farthest players from the observer (the lowest IDs) are the ones dropped.
	for id := netplay.PeerID(1); id <= n-protocol.MaxPlayers; id++ {
		if seen[id] {
			t.Fatalf("player %d is among the farthest and should be dropped", id)
		}
	}
	if small := players[:5]; len(c.capFor(1, small)) != 5 {
		t.Fatal("a snapshot within the limit must pass through unchanged")
	}
}

func TestChatHubRoutesByCanonicalNameAndOwner(t *testing.T) {
	h := NewChatHub()
	var got [][]byte
	first := nameOwner{server: 1, peer: 2}
	h.register(progression.CanonicalName("Amber"), first, func(raw []byte) bool { got = append(got, raw); return true })
	if !h.Online("  AMBER ") || !h.deliver("amber", []byte{1}) || len(got) != 1 {
		t.Fatal("delivery must match names canonically")
	}
	if h.deliver("Bennett", []byte{2}) {
		t.Fatal("offline characters are not deliverable")
	}
	// A stale owner cannot unregister a newer login of the same character.
	second := nameOwner{server: 1, peer: 9}
	h.register("amber", second, func([]byte) bool { return true })
	h.unregister("amber", first)
	if !h.Online("Amber") {
		t.Fatal("unregister by a previous owner must keep the current registration")
	}
	h.unregister("amber", second)
	if h.Online("Amber") || h.broadcast([]byte{3}) != 0 {
		t.Fatal("unregister by the owner must remove the character")
	}
}
