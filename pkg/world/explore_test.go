package world_test

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestExploreGridCoversTheContinent(t *testing.T) {
	if world.ExploreMaskBytes != protocol.ExploredMaskBytes {
		t.Fatalf("world.ExploreMaskBytes = %d, protocol.ExploredMaskBytes = %d", world.ExploreMaskBytes, protocol.ExploredMaskBytes)
	}
	if got := float32(world.ExploreGridSize) * world.ExploreCellMeters; got != 640 {
		t.Fatalf("exploration grid spans %v m, want 640", got)
	}
	for _, c := range []struct{ x, z float32 }{{-319.9, -319.9}, {319.9, 319.9}, {0, 0}, {-world.OverworldHalfExtent, world.OverworldHalfExtent}} {
		cx, cz, ok := world.ExploreCellAt(c.x, c.z)
		if !ok {
			t.Fatalf("(%v, %v) is on the continent but has no cell", c.x, c.z)
		}
		minX, minZ := world.ExploreCellBounds(world.ExploreCellIndex(cx, cz))
		if c.x < minX || c.x >= minX+world.ExploreCellMeters || c.z < minZ || c.z >= minZ+world.ExploreCellMeters {
			t.Fatalf("(%v, %v) lies outside its cell (%d, %d) at (%v, %v)", c.x, c.z, cx, cz, minX, minZ)
		}
	}
	for _, c := range []struct{ x, z float32 }{{-321, 0}, {0, 320}, {float32(math.NaN()), 0}} {
		if _, _, ok := world.ExploreCellAt(c.x, c.z); ok {
			t.Fatalf("(%v, %v) is off the continent but maps to a cell", c.x, c.z)
		}
	}
}

func TestExploreMaskRevealsOnlyTheCellsInRange(t *testing.T) {
	var m world.ExploreMask
	n := m.Reveal(0, 0, world.ExploreRevealRadius)
	if n == 0 || n != m.Count() {
		t.Fatalf("Reveal returned %d new cells, mask counts %d", n, m.Count())
	}
	for idx := range world.ExploreCellCount {
		minX, minZ := world.ExploreCellBounds(idx)
		nx := min(max(0, minX), minX+world.ExploreCellMeters)
		nz := min(max(0, minZ), minZ+world.ExploreCellMeters)
		inRange := nx*nx+nz*nz <= world.ExploreRevealRadius*world.ExploreRevealRadius
		if m.Has(idx) != inRange {
			t.Fatalf("cell %d explored=%v, in range=%v", idx, m.Has(idx), inRange)
		}
	}
	if again := m.Reveal(0, 0, world.ExploreRevealRadius); again != 0 {
		t.Fatalf("revealing the same spot again returned %d new cells", again)
	}
	// A reveal at the continent's edge never writes past the grid.
	edge := m.Reveal(330, 330, world.ExploreRevealRadius)
	if edge == 0 || m.Has(-1) || m.Has(world.ExploreCellCount) {
		t.Fatalf("edge reveal returned %d new cells", edge)
	}
	explored, total := m.BiomeExplored()
	sum := 0
	for b := range world.Biomes {
		if total[b] == 0 {
			t.Fatalf("biome %d has no exploration cells", b)
		}
		sum += total[b]
	}
	if sum != world.ExploreCellCount || explored[world.BiomeWindrise] == 0 {
		t.Fatalf("biome cell totals %v sum to %d (want %d), explored %v", total, sum, world.ExploreCellCount, explored)
	}
}
