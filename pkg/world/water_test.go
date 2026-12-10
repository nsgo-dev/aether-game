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
	if len(world.FastTravelSpots) != 4 {
		t.Fatalf("FastTravelSpots len = %d, want 4", len(world.FastTravelSpots))
	}
}
