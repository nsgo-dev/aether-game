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

func TestGroundHeightMatchesHeightAt(t *testing.T) {
	hm := world.OverworldTerrain()
	coords := [][2]float32{
		{0, 0}, {12.5, -8.3}, {-36, -24}, {38, 22}, {-175, -175}, {202, -142},
		{-320, -320}, {320, 320}, {-320, 320}, {320, -320}, // exact edges
		{-321, 0}, {0, 321}, {999, -999}, // out of bounds
	}
	for _, pt := range coords {
		got := world.GroundHeight(hm, pt[0], pt[1])
		want, ok := hm.HeightAt(pt[0], pt[1])
		if !ok {
			want = 0
		}
		if math.Abs(float64(got-want)) > 1e-5 {
			t.Fatalf("GroundHeight(%.1f, %.1f) = %g, HeightAt = %g", pt[0], pt[1], got, want)
		}
	}
}

func BenchmarkOverworldTerrain(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = world.OverworldTerrain()
	}
}

func BenchmarkGroundHeight(b *testing.B) {
	hm := world.OverworldTerrain()
	b.ReportAllocs()
	b.ResetTimer()
	var sink float32
	for i := range b.N {
		x := float32((i%120)-60) * 2.3
		z := float32(((i/120)%120)-60) * 2.3
		sink += world.GroundHeight(hm, x, z)
	}
	_ = sink
}

func BenchmarkBiomeAtTown(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = world.BiomeAt(12.5, -8.3)
	}
}

func TestRoadWeight(t *testing.T) {
	for _, c := range []struct{ x, z, w float32 }{{0, 0, 1}, {-19, -17, 1}, {-39, -21, 1}, {16, -14, 1}, {-190, 230, 1}, {0, 45, 0}, {-39, -19, 0.7596154}} {
		got := world.RoadWeight(c.x, c.z)
		if d := got - c.w; d > 1e-5 || d < -1e-5 {
			t.Errorf("road (%v,%v) = %v, want %v", c.x, c.z, got, c.w)
		}
	}
}
