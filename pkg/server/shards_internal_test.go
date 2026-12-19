package server

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestObserverSnapshotCadence(t *testing.T) {
	for peer := netplay.PeerID(1); peer <= DefaultHubCapacity; peer++ {
		count := 0
		for tick := uint64(1); tick <= 30; tick++ {
			if !snapshotDue(roomHub, hubAOIMinPlayers, tick, peer) || !snapshotDue(roomInstance, DefaultHubCapacity, tick, peer) || !snapshotDue(roomStandalone, DefaultHubCapacity, tick, peer) {
				t.Fatal("quiet hubs and dungeon rooms must update every tick")
			}
			if snapshotDue(roomHub, DefaultHubCapacity, tick, peer) {
				count++
				if !snapshotDue(roomHub, DefaultHubCapacity-1, tick+hubSnapshotEvery, peer) {
					t.Fatal("a party leaving the hub changed another player's cadence")
				}
			}
		}
		if count != 10 {
			t.Fatalf("peer %d got %d updates in 30 ticks", peer, count)
		}
	}
}

func TestSnapshotReceiptCannotJumpPastRoomTick(t *testing.T) {
	const peer netplay.PeerID = 1
	ss := newSnapshotSender()
	ss.lastTick = 4
	ss.ack(peer, 900)
	ss.ack(peer, 4)
	ss.ack(peer, 3)
	if got := ss.deltas[peer]; got == nil || got.acked != 4 {
		t.Fatal("an old room's receipt or a reordered input displaced the current base")
	}
}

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

func TestEventPickerKeepsFarCombatOutOfTheOpenWorldView(t *testing.T) {
	const observer, other = netplay.PeerID(1), netplay.PeerID(2)
	events := []protocol.CombatEvent{
		{ID: 1, Kind: protocol.EventCastHit, SourcePeer: uint32(other), TargetID: 100, ToX: 300, ToZ: 300},
		{ID: 2, Kind: protocol.EventCastHit, SourcePeer: 3, TargetID: 101, ToX: 10, ToZ: 5},
		{ID: 3, Kind: protocol.EventPlayerHit, SourcePeer: 0, TargetID: uint32(observer), ToX: 0, ToZ: 0},
	}
	var p eventPicker
	got := p.pick(observer, 0, 0, true, events)
	if len(got) != 2 || got[0].ID != 2 || got[1].ID != 3 {
		t.Fatalf("open-world events for the observer = %+v, want the nearby hit and its own event", got)
	}
	// The far player sees its own hit but not the observer's.
	got = p.pick(other, 300, 300, true, events)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("events for the far player = %+v, want only its own", got)
	}
	// Inside an instance (nearOnly false) every event qualifies.
	if got = p.pick(observer, 0, 0, false, events); len(got) != 3 {
		t.Fatalf("instance events = %d, want all 3", len(got))
	}
}

// Buff and debuff starts only feed the combat log: in the open world a bystander does not receive another player's, while the caster and the buffed player still do, and inside an instance everyone does.
func TestEventPickerSendsCombatLogOnlyEventsToInvolvedPlayersInTheOpenWorld(t *testing.T) {
	const caster, buffed, bystander = netplay.PeerID(1), netplay.PeerID(2), netplay.PeerID(3)
	events := []protocol.CombatEvent{
		{ID: 1, Kind: protocol.EventDebuffApplied, SourcePeer: uint32(caster), TargetID: 100, ToX: 2, ToZ: 2, Label: "slow"},
		{ID: 2, Kind: protocol.EventBuffApplied, SourcePeer: uint32(caster), TargetID: uint32(buffed), ToX: 1, ToZ: 1, Label: "shield"},
		{ID: 3, Kind: protocol.EventCastHit, SourcePeer: uint32(caster), TargetID: 100, ToX: 2, ToZ: 2},
	}
	var p eventPicker
	ids := func(evs []protocol.CombatEvent) []uint32 {
		var out []uint32
		for _, e := range evs {
			out = append(out, e.ID)
		}
		return out
	}
	if got := ids(p.pick(caster, 0, 0, true, events)); len(got) != 3 {
		t.Fatalf("caster events = %v, want all 3", got)
	}
	if got := ids(p.pick(buffed, 0, 0, true, events)); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("buffed player events = %v, want its own buff and the nearby hit", got)
	}
	if got := ids(p.pick(bystander, 0, 0, true, events)); len(got) != 1 || got[0] != 3 {
		t.Fatalf("bystander events = %v, want only the nearby hit", got)
	}
	if got := ids(p.pick(bystander, 0, 0, false, events)); len(got) != 3 {
		t.Fatalf("instance bystander events = %v, want all 3", got)
	}
}

// A peer whose ID equals a far-away monster's entity ID must not treat hits on that monster as its own: they neither take priority over nearby events nor pass the open-world distance filter.
func TestEventPickerIgnoresFarMonsterSharingTheObserversID(t *testing.T) {
	const observer = netplay.PeerID(137)
	events := make([]protocol.CombatEvent, 0, protocol.MaxEvents+2)
	for i := range protocol.MaxEvents {
		events = append(events, protocol.CombatEvent{ID: uint32(i + 1), Kind: protocol.EventCastHit, SourcePeer: 5, TargetID: uint32(observer), ToX: 500, ToZ: 500})
	}
	events = append(events, protocol.CombatEvent{ID: 900, Kind: protocol.EventCastHit, SourcePeer: 6, TargetID: 101, ToX: 4, ToZ: 4})
	events = append(events, protocol.CombatEvent{ID: 901, Kind: protocol.EventPlayerHit, TargetID: uint32(observer), ToX: 1, ToZ: 1})
	var p eventPicker
	got := p.pick(observer, 0, 0, true, events)
	if len(got) != 2 || got[0].ID != 900 || got[1].ID != 901 {
		t.Fatalf("events = %+v, want only the nearby fight and the observer's own hit", got)
	}
}

func TestEventPickerKeepsTheObserversOwnEventAmongManyConcurrentOnes(t *testing.T) {
	const observer = netplay.PeerID(7)
	events := make([]protocol.CombatEvent, 0, 21)
	events = append(events, protocol.CombatEvent{ID: 1, Kind: protocol.EventCastHit, SourcePeer: uint32(observer), TargetID: 100, ToX: 2})
	for i := range 20 {
		events = append(events, protocol.CombatEvent{ID: uint32(i + 2), Kind: protocol.EventCastHit, SourcePeer: uint32(20 + i), TargetID: 101, ToX: 3})
	}
	var p eventPicker
	got := p.pick(observer, 0, 0, true, events)
	if len(got) != protocol.MaxEvents {
		t.Fatalf("picked %d events, want the %d cap", len(got), protocol.MaxEvents)
	}
	if got[0].ID != 1 {
		t.Fatalf("first picked event = %+v, want the observer's own (oldest) event kept", got[0])
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].ID >= got[i].ID {
			t.Fatal("picked events must keep their order")
		}
	}
	// The newest of the others fill the remaining slots.
	if last := got[len(got)-1].ID; last != 21 {
		t.Fatalf("last picked event = %d, want the newest (21)", last)
	}
}

func TestAddPickerSendsNearbyMonstersAndEveryWorldElite(t *testing.T) {
	adds := []protocol.AddSnapshot{
		{EntityID: 100, Kind: 1, X: 5},
		{EntityID: 101, Kind: 2, X: 250, Z: 250},
		{EntityID: 102, Kind: worldEliteKind, X: -280, Z: 280},
		{EntityID: 103, Kind: 3, X: 0, Z: 60},
	}
	var p addPicker
	got := p.pick(0, 0, adds)
	if len(got) != 3 || got[0].EntityID != 100 || got[1].EntityID != 102 || got[2].EntityID != 103 {
		t.Fatalf("monsters for an observer at the origin = %+v, want the two nearby ones and the far world elite", got)
	}

	// A crowded view keeps the MaxAdds nearest, world elites first, in snapshot order.
	many := make([]protocol.AddSnapshot, 0, protocol.MaxAdds+11)
	for i := range protocol.MaxAdds + 10 {
		many = append(many, protocol.AddSnapshot{EntityID: uint32(200 + i), Kind: 1, X: float32(i)})
	}
	many = append(many, protocol.AddSnapshot{EntityID: 999, Kind: worldEliteKind, X: 400})
	got = p.pick(0, 0, many)
	if len(got) != protocol.MaxAdds {
		t.Fatalf("kept %d monsters, want the %d cap", len(got), protocol.MaxAdds)
	}
	if got[len(got)-1].EntityID != 999 {
		t.Fatalf("last kept monster = %d, want the world elite kept despite the cap", got[len(got)-1].EntityID)
	}
	if got[len(got)-2].EntityID != uint32(200+protocol.MaxAdds-2) {
		t.Fatalf("farthest kept regular monster = %d, want %d", got[len(got)-2].EntityID, 200+protocol.MaxAdds-2)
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
