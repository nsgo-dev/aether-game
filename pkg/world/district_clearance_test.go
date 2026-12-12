package world_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
)

// districtNear reports the travel district within margin metres of (x, z), or -1.
func districtNear(x, z, margin float32) int {
	for _, o := range [...][2]float32{{0, 0}, {-margin, 0}, {margin, 0}, {0, -margin}, {0, margin}, {-margin, -margin}, {margin, margin}, {-margin, margin}, {margin, -margin}} {
		if i := world.DistrictAt(x+o[0], z+o[1]); i >= 0 {
			return i
		}
	}
	return -1
}

// Open-world content keeps out of the walled travel districts and off the solid Sanctuary houses: monster camps stay clear of a district by more than a patrol step, and every interactable point stands on open ground a player can reach.
func TestWorldContentClearsTheDistricts(t *testing.T) {
	hm := world.OverworldTerrain()
	open := func(kind, id string, x, z, margin float32) {
		t.Helper()
		if i := districtNear(x, z, margin); i >= 0 {
			t.Errorf("%s %s at (%.1f, %.1f) lies within %.0f m of district %s", kind, id, x, z, margin, world.FastTravelSpots[i].ID)
		}
		if _, hit := world.DistrictRoof(hm, x, z); hit {
			t.Errorf("%s %s at (%.1f, %.1f) stands inside a building", kind, id, x, z)
		}
	}
	for _, c := range world.MonsterCamps {
		open("camp", c.ID, c.X, c.Z, 8)
	}
	for _, g := range world.GatherNodes {
		open("gathering node", g.ID, g.X, g.Z, 3)
	}
	for _, s := range world.Skyseeds {
		open("skyseed", s.ID, s.X, s.Z, 3)
	}
	for _, w := range world.WindCurrents {
		open("wind current", w.ID, w.X, w.Z, w.Radius)
	}
	for _, n := range world.TownNPCs {
		open("NPC", n.ID, n.X, n.Z, 2)
		for _, p := range n.Patrol {
			open("NPC patrol point", n.ID, p.X, p.Z, 1)
		}
	}
}
