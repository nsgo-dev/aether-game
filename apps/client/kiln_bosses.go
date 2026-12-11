package main

import (
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// Kiln-sculpted boss model indices into kilnBossModels.
const (
	kilnBossFrost = iota
	kilnBossColossus
	kilnBossAstral
	// kilnBossAbyssal is the colossus sculpt in a violet abyssal material for the Abyssal Warden raid boss.
	kilnBossAbyssal
	kilnBossCount
)

// kilnBossModel names an embedded boss .glb and the toon colors of its material (the sculpt colors of assets_src/boss_*.sculpt.yaml).
type kilnBossModel struct {
	file   string
	base   [4]float32
	shadow [3]float32
	rim    [3]float32
}

var kilnBossModels = [kilnBossCount]kilnBossModel{
	kilnBossFrost:    {file: "boss_frost.glb", base: [4]float32{0.23, 0.71, 0.90, 1}, shadow: [3]float32{0.14, 0.40, 0.66}, rim: [3]float32{0.70, 0.95, 1.0}},
	kilnBossColossus: {file: "boss_colossus.glb", base: [4]float32{0.62, 0.16, 0.23, 1}, shadow: [3]float32{0.34, 0.10, 0.18}, rim: [3]float32{1.0, 0.62, 0.42}},
	kilnBossAstral:   {file: "boss_astral.glb", base: [4]float32{0.90, 0.72, 0.30, 1}, shadow: [3]float32{0.52, 0.36, 0.22}, rim: [3]float32{1.0, 0.92, 0.62}},
	kilnBossAbyssal:  {file: "boss_colossus.glb", base: [4]float32{0.40, 0.20, 0.62, 1}, shadow: [3]float32{0.20, 0.09, 0.36}, rim: [3]float32{0.78, 0.52, 1.0}},
}

// encounterKilnBosses maps each encounter index of data/encounters.yaml to its boss model; -1 keeps the VRM character. Raid encounters reuse the dungeon sculpts in their own materials.
var encounterKilnBosses = [...]int{
	0: -1,              // Aether Spire: the humanoid Tide Siren
	1: kilnBossFrost,   // Frostspire Sanctum: Glacial Monarch
	2: kilnBossAstral,  // Astral Citadel: Astral Arbiter
	3: kilnBossAbyssal, // Abyssal Sanctum - Warden
	4: kilnBossFrost,   // Abyssal Sanctum - Frostfire Twins
	5: kilnBossAstral,  // Abyssal Sanctum - Eclipse Emperor
}

// kilnBossGPU is one uploaded Kiln boss model and its material.
type kilnBossGPU struct {
	mesh *render3d.GPUMesh
	mat  *toonchar.EnvMaterial
}

// dungeonKilnBoss returns the Kiln model an encounter's boss uses, or -1 for a boss without a sculpted model (the humanoid Tide Siren of encounter 0, and any encounter missing from encounterKilnBosses, keeps the VRM character).
func dungeonKilnBoss(encounterIndex uint8) int {
	if int(encounterIndex) >= len(encounterKilnBosses) {
		return -1
	}
	return encounterKilnBosses[encounterIndex]
}

// worldBossKilnModel returns the Kiln model of an open-world World Boss (a Kind 4 add named 【世界首领】…), or -1 for ordinary Kind 4 elites: the cryo dragon guardian of the Dragonfrost Peaks uses the frost model, the Amber Canyon colossus the colossus model.
func worldBossKilnModel(add protocol.AddSnapshot) int {
	if add.Kind != 4 || !strings.HasPrefix(add.Name, "【世界首领】") {
		return -1
	}
	if add.Element == protocol.ElementCryo {
		return kilnBossFrost
	}
	return kilnBossColossus
}

// kilnBoss returns the uploaded model idx, or nil when idx is -1 or the model failed to load.
func (r *toonRenderer) kilnBoss(idx int) *kilnBossGPU {
	if idx < 0 || idx >= kilnBossCount || r.kilnBosses[idx].mesh == nil || r.kilnBosses[idx].mat == nil {
		return nil
	}
	return &r.kilnBosses[idx]
}

// prepareKilnSlimeMesh fits the Kiln slime.glb to the procedural slime's footprint (ground at y=0, widest radius slimeRadius) and recomputes its UVs in the layout buildGenshinSlimeTexture paints: U wraps around the body with U=0.5 facing +Z (the face), V runs from the top apex (0) to the base (1). Triangles that straddle the U seam at the back get duplicated vertices with U shifted by one, so the face is never smeared across them.
func prepareKilnSlimeMesh(src render3d.Mesh, slimeRadius float32) render3d.Mesh {
	if len(src.Positions) == 0 {
		return src
	}
	minY, maxY := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	var maxR float32
	for _, p := range src.Positions {
		minY = min(minY, p.Y)
		maxY = max(maxY, p.Y)
		maxR = max(maxR, float32(math.Hypot(float64(p.X), float64(p.Z))))
	}
	scale := float32(1)
	if maxR > 0 {
		scale = slimeRadius / maxR
	}
	height := max(maxY-minY, 1e-4)
	out := render3d.Mesh{
		Positions: make([]math3d.Vec3, 0, len(src.Positions)),
		Normals:   make([]math3d.Vec3, 0, len(src.Positions)),
		UVs:       make([]math3d.Vec2, 0, len(src.Positions)),
	}
	for i, p := range src.Positions {
		out.Positions = append(out.Positions, math3d.Vec3{X: p.X * scale, Y: (p.Y - minY) * scale, Z: p.Z * scale})
		n := math3d.Vec3Up()
		if i < len(src.Normals) {
			n = src.Normals[i]
		}
		out.Normals = append(out.Normals, n)
		u := float32(math.Atan2(float64(p.X), float64(p.Z))/(2*math.Pi)) + 0.5
		v := (maxY - p.Y) / height
		out.UVs = append(out.UVs, math3d.Vec2{X: u, Y: v})
	}
	// Re-index, splitting seam-straddling triangles.
	seamCopy := make(map[uint32]uint32)
	shifted := func(idx uint32) uint32 {
		if c, ok := seamCopy[idx]; ok {
			return c
		}
		c := uint32(len(out.Positions))
		out.Positions = append(out.Positions, out.Positions[idx])
		out.Normals = append(out.Normals, out.Normals[idx])
		uv := out.UVs[idx]
		uv.X += 1
		out.UVs = append(out.UVs, uv)
		seamCopy[idx] = c
		return c
	}
	out.Indices = make([]uint32, 0, len(src.Indices))
	for t := 0; t+2 < len(src.Indices); t += 3 {
		tri := [3]uint32{src.Indices[t], src.Indices[t+1], src.Indices[t+2]}
		// Pick the wrap that gives the narrowest U span: shift every corner whose U is below a cut (no cut, or each corner's own U) by one.
		bestCut, bestSpan := float32(-1), float32(2)
		for _, cut := range [4]float32{-1, out.UVs[tri[0]].X, out.UVs[tri[1]].X, out.UVs[tri[2]].X} {
			lo, hi := float32(3), float32(-1)
			for _, idx := range tri {
				u := out.UVs[idx].X
				if u < cut {
					u++
				}
				lo, hi = min(lo, u), max(hi, u)
			}
			if hi-lo < bestSpan-1e-6 {
				bestCut, bestSpan = cut, hi-lo
			}
		}
		for k, idx := range tri {
			if out.UVs[idx].X < bestCut {
				tri[k] = shifted(idx)
			}
		}
		out.Indices = append(out.Indices, tri[0], tri[1], tri[2])
	}
	return out
}
