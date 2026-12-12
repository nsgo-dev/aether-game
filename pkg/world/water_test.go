package world_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestWaterBodiesAndFastTravelSpots(t *testing.T) {
	hm := world.OverworldTerrain()
	// Emerald Pond center (-16, 40) must be swimmable with depth >= 0.50m.
	surf, depth, inWater := world.WaterSurfaceAt(hm, -16, 40)
	if !inWater || depth < 0.50 || surf > 0 {
		t.Fatalf("expected swimmable Emerald Pond at (-16,40): inWater=%v surf=%.2f depth=%.2f", inWater, surf, depth)
	}
	// Dry Sanctuary Plaza (0, 0) must NOT be in water.
	if _, _, wet := world.WaterSurfaceAt(hm, 0, 0); wet {
		t.Fatal("Sanctuary Plaza (0,0) should not be in water")
	}
	if len(world.FastTravelSpots) != 9 {
		t.Fatalf("FastTravelSpots len = %d, want 9", len(world.FastTravelSpots))
	}
}

func TestDistrictLandingsAndWater(t *testing.T) {
	hm := world.OverworldTerrain()
	ids := []string{"ft-sanctuary", "ft-emerald-lake", "ft-dragonfrost", "ft-amber-canyon", "canal", "shrine", "fjord", "sun", "azure"}
	for i, id := range ids {
		spot := world.FastTravelSpots[i]
		if spot.ID != id {
			t.Fatalf("travel argument %d resolves to %s, want %s", i, spot.ID, id)
		}
		if i < 4 {
			continue
		}
		if world.DistrictAt(spot.X, spot.Z) != i {
			t.Fatalf("missing district %q at landing", id)
		}
		for x := -2; x <= 2; x++ {
			for z := -2; z <= 2; z++ {
				px, pz := spot.X+float32(x), spot.Z+float32(z)
				if _, hit := world.DistrictRoof(hm, px, pz); hit {
					t.Errorf("blocked landing at %s: %.1f,%.1f", id, px, pz)
				}
				if _, _, wet := world.WaterSurfaceAt(hm, px, pz); wet {
					t.Errorf("wet landing at %s", id)
				}
			}
		}
	}
	for _, pt := range [][2]float32{{-65, 200}, {-165, 215}} {
		if _, depth, wet := world.WaterSurfaceAt(hm, pt[0], pt[1]); !wet || depth < 1 {
			t.Errorf("not swimmable at %v, depth %f", pt, depth)
		}
	}
}

func TestDistrictAccess(t *testing.T) {
	hm := world.OverworldTerrain()
	for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
		if len(world.DistrictLayouts[spot.ID]) == 0 {
			t.Errorf("empty %s", spot.ID)
		}
		for _, obj := range world.DistrictLayouts[spot.ID] {
			x, z := spot.X+obj.X, spot.Z+obj.Z
			_, _, wet := world.WaterSurfaceAt(hm, x, z)
			if wet != (obj.Model == "river_punt") {
				t.Errorf("unexpected water state for %s at %.1f,%.1f", obj.Model, x, z)
			}
		}
	}
	for _, chest := range world.Chests {
		if _, hit := world.DistrictRoof(hm, chest.X, chest.Z); hit {
			t.Errorf("blocked chest %s", chest.ID)
		}
	}
	for _, wp := range world.Waypoints {
		if _, hit := world.DistrictRoof(hm, wp.X, wp.Z); hit {
			t.Errorf("blocked waypoint %s", wp.ID)
		}
	}
	for _, obj := range world.DistrictLayouts["sun"] {
		if obj.Model == "sun_gate" {
			if _, hit := world.DistrictRoof(hm, 220+obj.X, -35+obj.Z); hit {
				t.Error("temple gate is closed")
			}
		}
	}
}
