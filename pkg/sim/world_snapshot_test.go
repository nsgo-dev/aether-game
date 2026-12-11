package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestSnapshotCarriesMoreEventCandidatesThanOneViewHolds(t *testing.T) {
	w, err := NewWorld(905, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	// Many players fighting at once in a hub: one view still gets at most protocol.MaxEvents, but the server needs every live event to pick each observer's own.
	for i := range 3 * protocol.MaxEvents {
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventCastHit, SourcePeer: uint32(i + 1)})
	}
	if got := len(w.Snapshot().Events); got != 3*protocol.MaxEvents {
		t.Fatalf("snapshot carries %d events, want all %d live candidates", got, 3*protocol.MaxEvents)
	}
	for range maxEventCandidates {
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventCastHit})
	}
	evs := w.Snapshot().Events
	if len(evs) != maxEventCandidates || evs[len(evs)-1].ID != w.nextEventID {
		t.Fatalf("snapshot carries %d events ending at %d, want the newest %d ending at %d", len(evs), evs[len(evs)-1].ID, maxEventCandidates, w.nextEventID)
	}
}

func TestShockwaveSnapshotCarriesTheEncounterInnerRadius(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 1, data.DiffNormal, 0, 2)
	m := forceBossCast(t, w, "permafrost-surge", ps[0])
	// Every World parses its own data bundle, so retuning this donut cannot leak into other tests; a radius other than the old hard-coded 4.2 proves the snapshot follows the encounter.
	m.InnerRadius = 6.5
	boss := w.Snapshot().Boss
	if boss.TelegraphKind != protocol.TelegraphShockwave {
		t.Fatalf("telegraph kind = %d, want shockwave", boss.TelegraphKind)
	}
	if boss.TelegraphRadius != float32(m.Radius) || boss.TelegraphInnerRadius != 6.5 {
		t.Fatalf("telegraph radii = %v/%v, want outer %v and the encounter's inner 6.5", boss.TelegraphRadius, boss.TelegraphInnerRadius, m.Radius)
	}

	forceBossCast(t, w, "solar-nova", ps[0])
	if boss := w.Snapshot().Boss; boss.TelegraphRadius == 0 || boss.TelegraphInnerRadius != 0 {
		t.Fatalf("a filled nova telegraph = %v/%v, want an outer radius and no inner radius", boss.TelegraphRadius, boss.TelegraphInnerRadius)
	}
}
