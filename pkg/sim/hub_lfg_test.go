package sim

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// Players queueing in the same hub shard are strangers who enter dungeons per party, so they group through the cross-room finder and the found group moves into one instance together.
func TestHubLFGGroupsSameShardPlayersIntoOneInstance(t *testing.T) {
	const tank, healer netplay.PeerID = 1, 2
	w := newSharedWorld(t, 940, progression.NewMemoryStore(), NewLiveOpsHub())
	w.SetFillBots(false)
	w.SetRole(RoleHub)
	if err := w.AddPlayer(tank, "Noelle", 0); err != nil {
		t.Fatalf("AddPlayer tank: %v", err)
	}
	if err := w.AddPlayer(healer, "Barbara", 1); err != nil {
		t.Fatalf("AddPlayer healer: %v", err)
	}
	stepSecond(w)

	w.ApplyCommand(tank, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, data.DiffNormal, protocol.QueueRoleTank)})
	if w.players[tank].queue.state != protocol.QueueStateSearching {
		t.Fatalf("tank must be searching, got state %d", w.players[tank].queue.state)
	}
	w.ApplyCommand(healer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, data.DiffNormal, protocol.QueueRoleHealer)})
	if st := w.players[healer].queue.state; st != protocol.QueueStateIdle {
		t.Fatalf("healer in the same hub must join the tank's open group instead of searching alone, got state %d", st)
	}
	members, _ := w.social().LFGGroup("Noelle")
	if len(members) != 1 || members[0].Name != "Barbara" || !members[0].Human {
		t.Fatalf("tank's group = %+v, want the healer as a real member", members)
	}
	if tr, ok := w.social().Transfer("Barbara"); ok {
		t.Fatalf("a member already in the leader's shard must not be sent anywhere, got %+v", tr)
	}

	var ready bool
	for range 40 {
		stepSecond(w)
		if w.players[tank].queue.state == protocol.QueueStateReady {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("tank's group never reached the ready check")
	}
	if !slices.ContainsFunc(w.players[tank].queue.matched, func(m progression.PartyMemberRecord) bool { return m.Human && m.Name == "Barbara" }) {
		t.Fatalf("matched squad must hold the real healer, got %+v", w.players[tank].queue.matched)
	}
	_ = w.DrainTransfers()

	w.ApplyCommand(tank, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActAccept})
	ts := w.DrainTransfers()
	if len(ts) != 1 || ts[0].Kind != protocol.ZoneTransferToInstance {
		t.Fatalf("accepting must queue one instance transfer, got %+v", ts)
	}
	if !slices.Equal(ts[0].Peers, []netplay.PeerID{tank, healer}) {
		t.Fatalf("instance transfer peers = %v, want the tank and the matched healer", ts[0].Peers)
	}
	if w.Zone() != protocol.ZoneHub {
		t.Fatalf("hub shard must stay in the open world, got zone %d", w.Zone())
	}
}

// Without the finder, two searching strangers in one hub would both pop a ready check for the same rolled wing; the hub must not pair them.
func TestHubDoesNotPairUnrelatedCoQueuers(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	w.players[a].queue = lfgQueueState{state: protocol.QueueStateSearching}
	w.players[b].queue = lfgQueueState{state: protocol.QueueStateSearching}
	w.promoteQueueToReady(w.players[a])
	if w.players[a].queue.state != protocol.QueueStateReady {
		t.Fatal("the promoted player must reach the ready check")
	}
	if w.players[b].queue.state != protocol.QueueStateSearching {
		t.Fatalf("an unrelated co-queuer in a hub must keep searching, got state %d", w.players[b].queue.state)
	}
}
