package server

import (
	"sync"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// snapRecorder keeps the last full snapshot the server sent each peer.
type snapRecorder struct {
	gameserver.Transport
	tb   testing.TB
	mu   sync.Mutex
	last map[netplay.PeerID]protocol.Snapshot
}

func (r *snapRecorder) Send(to netplay.PeerID, _ netplay.Channel, payload []byte) error {
	if len(payload) == 0 || payload[0] != protocol.MsgSnapshot {
		return nil
	}
	snap, err := protocol.DecodeSnapshot(payload)
	if err != nil {
		r.tb.Fatalf("snapshot does not decode: %v", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last[to] = snap
	return nil
}

// TestEmoteReachesNearbyPlayersThroughAOI plays an emote in a busy hub shard: a player 20 m away receives it in its snapshot, a player far outside the dancer's area of interest does not.
func TestEmoteReachesNearbyPlayersThroughAOI(t *testing.T) {
	w, peers := hubScene(t, 20)
	dancer, near, far := peers[0], peers[1], peers[len(peers)-1]
	w.PlaceArrival(dancer, 0, 0)
	w.PlaceArrival(near, 20, 0)
	w.PlaceArrival(far, 260, 260)
	w.Step()
	// The emote line goes privately to the players within say range (handled=false: nothing for the room broadcast).
	w.HandleChat(dancer, protocol.ChatMessage{Text: "/dance"})
	if w.EmoteOf(dancer) != protocol.EmoteDance {
		t.Fatal("/dance must start the dance")
	}
	w.Step()
	rec := &snapRecorder{tb: t, last: make(map[netplay.PeerID]protocol.Snapshot)}
	s := &Server{Host: &gameserver.Host{Transport: rec}}
	var full protocol.Snapshot
	w.FillSnapshot(&full)
	if _, ok := protocol.EmoteOf(full.Ext, uint32(dancer)); !ok {
		t.Fatal("the room snapshot must carry the emote")
	}
	snaps := newSnapshotSender()
	for i := range hubSnapshotEvery {
		if i > 0 {
			w.Step()
			w.FillSnapshot(&full)
		}
		snaps.send(s, roomHub, &full, peers, w.HubPreview)
	}
	if len(rec.last) != len(peers) {
		t.Fatalf("only %d of %d players received a snapshot in a full cycle", len(rec.last), len(peers))
	}

	if st, ok := protocol.EmoteOf(rec.last[near].Ext, uint32(dancer)); !ok || st.Emote != protocol.EmoteDance {
		t.Fatalf("the player 20 m away must see the dance: %+v ok=%v", st, ok)
	}
	if st, ok := protocol.EmoteOf(rec.last[dancer].Ext, uint32(dancer)); !ok || st.Emote != protocol.EmoteDance {
		t.Fatal("the dancer must see its own emote")
	}
	if _, ok := protocol.EmoteOf(rec.last[far].Ext, uint32(dancer)); ok {
		t.Fatal("a player outside the dancer's area of interest must not receive the emote")
	}
	for _, p := range rec.last[far].Players {
		if p.PeerID == dancer {
			t.Fatal("the far observer must not receive the dancer at all")
		}
	}
}
