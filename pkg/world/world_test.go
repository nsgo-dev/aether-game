package world_test

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestFourBiomeContinentTerrainAndLandmarks(t *testing.T) {
	hm := world.OverworldTerrain()
	if hm == nil {
		t.Fatalf("OverworldTerrain returned nil")
	}

	// Sanctuary Town plaza at (0, 0) must stay flat around Y=0.
	if h := world.GroundHeight(hm, 0, 0); math.Abs(float64(h)) > 0.05 {
		t.Fatalf("Sanctuary plaza height = %.3f, want ~0", h)
	}

	// Each biome center must map to its expected BiomeID and normalized weights.
	for _, b := range world.Biomes {
		got := world.BiomeAt(b.CenterX, b.CenterZ)
		if got.ID != b.ID {
			t.Fatalf("BiomeAt(%.1f, %.1f) = %v, want %v", b.CenterX, b.CenterZ, got.ID, b.ID)
		}
		w := world.BiomeWeights(b.CenterX, b.CenterZ)
		sum := w[0] + w[1] + w[2] + w[3]
		if math.Abs(float64(sum-1.0)) > 0.01 {
			t.Fatalf("BiomeWeights sum = %.4f, want 1.0", sum)
		}
	}

	// Dragonfrost Peaks must rise significantly above Sanctuary Town.
	if fh := world.GroundHeight(hm, -175, -175); fh < 10.0 {
		t.Fatalf("Dragonfrost peak height = %.2f, expected elevated alpine peak >= 10m", fh)
	}

	// Verify continent exploration capacities fit cleanly within uint16 bitmasks.
	if len(world.Waypoints) != 8 || len(world.Chests) != 16 || len(world.Oculi) != 12 || len(world.WindCurrents) != 6 {
		t.Fatalf("unexpected landmark counts: wp=%d chests=%d oculi=%d winds=%d",
			len(world.Waypoints), len(world.Chests), len(world.Oculi), len(world.WindCurrents))
	}
	if len(world.MonsterCamps) < 20 {
		t.Fatalf("expected >= 20 monster camps across 4 biomes, got %d", len(world.MonsterCamps))
	}
}
