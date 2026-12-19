package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestDistrictPortalWalkIn(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Walker"})
	p := w.players[1]
	for _, gate := range world.DistrictPortals {
		dx, dz := float32(math.Sin(float64(gate.Yaw))), float32(math.Cos(float64(gate.Yaw)))
		p.x, p.z = gate.X+dx*3, gate.Z+dz*3
		p.y = world.GroundHeight(w.terrain, p.x, p.z)
		dest := world.FastTravelSpots[gate.Destination]
		for range 2 * DefaultTickRate {
			w.ApplyInput(p.peerID, protocol.Input{MoveX: -dx, MoveZ: -dz, Flags: protocol.InputFlagWalk})
			w.Step()
			if p.x == dest.X && p.z == dest.Z {
				break
			}
		}
		if p.x != dest.X || p.z != dest.Z {
			t.Fatalf("walking through %+v did not reach %s, stopped at %v,%v", gate, dest.Name, p.x, p.z)
		}
	}
}

func TestDistrictPortalStopsPairedMovement(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Walker"})
	p := w.players[1]
	gate := world.DistrictPortals[0]
	dest := world.FastTravelSpots[gate.Destination]
	p.x, p.z = gate.X, gate.Z
	p.y = world.GroundHeight(w.terrain, p.x, p.z)
	w.ApplyInput(1, protocol.Input{Seq: 1, MoveZ: -1})
	w.ApplyInput(1, protocol.Input{Seq: 2, MoveZ: -1})
	for range 2 {
		w.Step()
		if p.x != dest.X || p.z != dest.Z || p.ackSeq != 2 || p.hasInput {
			t.Fatalf("portal arrival (%v,%v) ack=%d pending=%v, want (%v,%v) and both inputs consumed", p.x, p.z, p.ackSeq, p.hasInput, dest.X, dest.Z)
		}
	}
}

func TestDistrictPortalRoundTrips(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Leader", 2: "Walker"})
	p, other := w.players[2], w.players[1]
	other.x, other.z = 0, 4.5
	gates := world.DistrictPortals
	if len(gates) != 2*(len(world.FastTravelSpots)-world.FirstDistrict) {
		t.Fatal("missing portal pair")
	}
	for i, g := range gates {
		spot := world.FastTravelSpots[g.District]
		dest := world.FastTravelSpots[g.Destination]
		if (i%2 == 0 && g.Destination != world.FirstDistrict+i/2) || (i%2 == 1 && (g.Destination != 0 || g.District != gates[i-1].District)) {
			t.Fatalf("mispaired gate %d: %+v", i, g)
		}
		if insideHubPortal(g.X, g.Z, 1) {
			t.Fatalf("%s overlaps dungeon", spot.Name)
		}
		if _, _, wet := world.WaterSurfaceAt(w.terrain, g.X, g.Z); wet {
			t.Fatalf("%s underwater", spot.Name)
		}
		if _, blocked := world.DistrictRoof(w.terrain, g.X, g.Z); blocked {
			t.Fatalf("%s inside building", spot.Name)
		}
		p.x, p.z = g.X, g.Z
		p.y = world.GroundHeight(w.terrain, p.x, p.z)
		w.Step()
		if p.x != dest.X || p.z != dest.Z || p.swimming {
			t.Fatalf("%s: arrived at %v,%v instead of %s", spot.Name, p.x, p.z, dest.Name)
		}
		w.Step()
		if p.x != dest.X || p.z != dest.Z || other.x != 0 || other.z != 4.5 || w.zone != protocol.ZoneHub || len(w.DrainTransfers()) != 0 {
			t.Fatalf("gate %d bounced, moved party or changed instance", i)
		}
	}
}

func TestDistrictPortalDoesNotCatchFlyoversOrPassersBy(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Walker"})
	p := w.players[1]
	g := world.DistrictPortals[0]
	p.x, p.z = g.X, g.Z
	p.y = world.GroundHeight(w.terrain, p.x, p.z) + 5
	w.Step()
	if p.x != g.X || p.z != g.Z {
		t.Fatal("passed above gate but teleported")
	}
	p.x = g.X + 1.5
	p.y = world.GroundHeight(w.terrain, p.x, p.z)
	w.Step()
	if p.x != g.X+1.5 || p.z != g.Z {
		t.Fatal("passing beside gate triggered travel")
	}
}
