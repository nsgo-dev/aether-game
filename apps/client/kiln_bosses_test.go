package main

import (
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Every dungeon boss's offhand key must name an embedded offhand model, or the offhand silently disappears.
func TestBossOffhandKindsHaveModels(t *testing.T) {
	for wing := range 3 {
		kind := bossOffhandKind(wing)
		if _, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/offhand_" + kind + ".glb"); err != nil {
			t.Fatalf("wing %d boss offhand %q has no model: %v", wing, kind, err)
		}
	}
}

// The Kiln boss models are wired to the bosses they were sculpted for, and every one of them loads.
func TestKilnBossModelSelection(t *testing.T) {
	for _, kb := range kilnBossModels {
		if _, err := loadEmbeddedGLBMesh(kb.file); err != nil {
			t.Fatalf("%s: %v", kb.file, err)
		}
	}
	if dungeonKilnBoss(1) != kilnBossFrost || dungeonKilnBoss(2) != kilnBossAstral || dungeonKilnBoss(0) != -1 {
		t.Fatalf("dungeon boss models = %d %d %d", dungeonKilnBoss(0), dungeonKilnBoss(1), dungeonKilnBoss(2))
	}
	frost := protocol.AddSnapshot{Kind: 4, Element: protocol.ElementCryo, Name: "【世界首领】龙脊霜龙守卫"}
	amber := protocol.AddSnapshot{Kind: 4, Element: protocol.ElementPyro, Name: "【世界首领】琥珀古岩巨像"}
	elite := protocol.AddSnapshot{Kind: 4, Element: protocol.ElementCryo, Name: "神庙潮汐精英"}
	if worldBossKilnModel(frost) != kilnBossFrost || worldBossKilnModel(amber) != kilnBossColossus || worldBossKilnModel(elite) != -1 {
		t.Fatalf("world boss models: frost=%d amber=%d elite=%d", worldBossKilnModel(frost), worldBossKilnModel(amber), worldBossKilnModel(elite))
	}
	// Without uploaded models every boss falls back.
	var r toonRenderer
	if r.kilnBoss(kilnBossFrost) != nil || r.kilnBoss(-1) != nil {
		t.Fatal("a missing model must fall back to the default boss rendering")
	}
}

// slime.glb is fitted to the procedural slime's footprint, with UVs in the slime texture layout and no triangle smeared across the U seam.
func TestKilnSlimeMeshFitsAndHasSeamFreeUVs(t *testing.T) {
	src, err := loadEmbeddedGLBMesh("slime.glb")
	if err != nil {
		t.Fatal(err)
	}
	m := prepareKilnSlimeMesh(src, genshinSlimeRadius)
	if len(m.UVs) != len(m.Positions) || len(m.Normals) != len(m.Positions) || len(m.Indices) != len(src.Indices) {
		t.Fatalf("mesh streams out of step: pos=%d uv=%d norm=%d idx=%d (src idx %d)", len(m.Positions), len(m.UVs), len(m.Normals), len(m.Indices), len(src.Indices))
	}
	minY, maxR := float32(math.MaxFloat32), float32(0)
	for _, p := range m.Positions {
		minY = min(minY, p.Y)
		maxR = max(maxR, float32(math.Hypot(float64(p.X), float64(p.Z))))
	}
	if math.Abs(float64(minY)) > 1e-4 || math.Abs(float64(maxR-genshinSlimeRadius)) > 1e-3 {
		t.Fatalf("slime must rest on y=0 with radius %.2f, got minY=%.4f radius=%.4f", genshinSlimeRadius, minY, maxR)
	}
	for i := 0; i+2 < len(m.Indices); i += 3 {
		lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
		pole := false
		var wrapped [3]float64
		for k, idx := range m.Indices[i : i+3] {
			uv := m.UVs[idx]
			if uv.Y < -1e-4 || uv.Y > 1+1e-4 {
				t.Fatalf("V out of range: %v", uv)
			}
			p := m.Positions[idx]
			if math.Hypot(float64(p.X), float64(p.Z)) < 0.02*genshinSlimeRadius {
				pole = true // U is undefined on the vertical axis
			}
			lo, hi = min(lo, uv.X), max(hi, uv.X)
			wrapped[k] = math.Mod(float64(uv.X), 1)
		}
		if pole {
			continue
		}
		// The narrowest span the three corners can have around the U circle is one minus the widest gap between them.
		slices.Sort(wrapped[:])
		gap := max(wrapped[1]-wrapped[0], wrapped[2]-wrapped[1], 1-(wrapped[2]-wrapped[0]))
		if float64(hi-lo) > 1-gap+1e-4 {
			t.Fatalf("triangle %d spans %.3f..%.3f across the U seam; its narrowest wrap is %.3f", i/3, lo, hi, 1-gap)
		}
	}
}
