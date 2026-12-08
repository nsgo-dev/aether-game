package world_test

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestOverworldTerrainTownFlatAndWindcliffElevated(t *testing.T) {
	hm := world.OverworldTerrain()
	if hm == nil {
		t.Fatal("OverworldTerrain returned nil")
	}

	// Sanctuary Town plaza center must be flat at Y=0.
	if y := world.GroundHeight(hm, 0, 0); math.Abs(float64(y)) > 0.01 {
		t.Fatalf("town center height = %f, want 0", y)
	}
	if y := world.GroundHeight(hm, 6.5, -8.2); math.Abs(float64(y)) > 0.05 {
		t.Fatalf("portal terrace height = %f, want ~0", y)
	}

	// Windcliff waypoint (-36, -24) must be elevated for wind-gliding launches.
	cliffY := world.GroundHeight(hm, -36, -24)
	if cliffY < 5.0 {
		t.Fatalf("windcliff height = %f, want >= 5.0", cliffY)
	}

	// BuildMesh must produce valid indexed triangles.
	mesh := hm.BuildMesh(0, 0, 0, 0)
	if len(mesh.Positions) == 0 || len(mesh.Indices) == 0 {
		t.Fatalf("empty terrain mesh: verts=%d indices=%d", len(mesh.Positions), len(mesh.Indices))
	}
}
