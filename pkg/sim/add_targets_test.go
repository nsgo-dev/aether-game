package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// TestSnapshotPublishesWildMobTarget publishes the player an engaged wild monster is attacking in the snapshot's ExtTagAddTargets field (the client's target-of-target frame), and drops it once the monster leashes home.
func TestSnapshotPublishesWildMobTarget(t *testing.T) {
	w, err := NewWorld(843, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	if err := w.AddPlayer(1, "Tank", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if len(w.wildMobs) == 0 {
		t.Fatal("hub has no wild monsters")
	}
	m := w.wildMobs[0]
	p := w.players[1]
	p.x, p.z = m.x+1.5, m.z
	if m.threat == nil {
		m.threat = make(map[netplay.PeerID]float64)
	}
	m.threat[p.peerID] = 500
	m.aiState = protocol.MobAIChase
	for range 4 {
		w.Step()
	}
	if m.targetPeer != p.peerID {
		t.Fatalf("AI target = %d, want %d (state %d)", m.targetPeer, p.peerID, m.aiState)
	}
	snap := w.Snapshot()
	data, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagAddTargets)
	if !ok {
		t.Fatal("snapshot carries no add targets")
	}
	if peer, ok := protocol.AddTargetOf(data, m.entityID); !ok || peer != uint32(p.peerID) {
		t.Fatalf("published target %d %v, want %d", peer, ok, p.peerID)
	}

	m.aiState = protocol.MobAIEvade
	snap = w.Snapshot()
	if data, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagAddTargets); ok {
		if _, has := protocol.AddTargetOf(data, m.entityID); has {
			t.Fatal("an evading monster must not publish a target")
		}
	}
}
