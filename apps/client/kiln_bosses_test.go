package main

import (
	"crypto/sha256"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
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

// Every dungeon, raid and World Boss maps to its own Kiln model: one model per boss, no model shared between two bosses, each a distinct sculpt (its own assets_src source and different geometry, not a tint or rescale of another).
func TestEveryBossHasItsOwnKilnModel(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	owner := map[int]string{}
	claim := func(boss string, idx int) {
		t.Helper()
		if idx < 0 || idx >= kilnBossCount {
			t.Fatalf("%s has no boss model (got %d)", boss, idx)
		}
		if prev, ok := owner[idx]; ok {
			t.Fatalf("%s and %s share the model %s", prev, boss, kilnBossModels[idx].file)
		}
		owner[idx] = boss
	}
	for i, enc := range b.Encounters.Encounters {
		claim("encounter "+enc.ID, dungeonKilnBoss(uint8(i)))
		if encounterBossModels[enc.ID] != dungeonKilnBoss(uint8(i)) {
			t.Fatalf("encounter %s resolves through its id", enc.ID)
		}
	}
	worldBosses := 0
	for _, c := range world.MonsterCamps {
		if !strings.HasPrefix(c.Name, worldBossPrefix) {
			continue
		}
		worldBosses++
		claim("world boss "+c.ID, worldBossKilnModel(protocol.AddSnapshot{Kind: c.Kind, Element: c.Element, Name: c.Name}))
	}
	if worldBosses != len(worldBossModels) || len(owner) != kilnBossCount {
		t.Fatalf("%d world bosses, %d bosses with models, %d models", worldBosses, len(owner), kilnBossCount)
	}
	if dungeonKilnBoss(uint8(len(b.Encounters.Encounters))) != -1 {
		t.Fatal("an encounter index past the table has no model")
	}
	elite := protocol.AddSnapshot{Kind: 4, Element: protocol.ElementFrost, Name: "神庙潮汐精英"}
	if worldBossKilnModel(elite) != -1 {
		t.Fatal("field elites are not World Bosses")
	}

	files := map[string]bool{}
	digests := map[[32]byte]string{}
	for idx, m := range kilnBossModels {
		if files[m.file] {
			t.Fatalf("model file %s is used twice", m.file)
		}
		files[m.file] = true
		// The three field bosses come from the field.py CAD generator; the raid bosses each have a sculpt source.
		if scripts := generatorFor(m.file); scripts != nil {
			if !generatorNamesModel(t, scripts, m.file) {
				t.Fatalf("%s is not written by %v", m.file, scripts)
			}
		} else {
			src := filepath.Join("..", "..", "assets_src", strings.TrimSuffix(m.file, ".glb")+".sculpt.yaml")
			if _, err := os.Stat(src); err != nil {
				t.Fatalf("%s has no Kiln source: %v", m.file, err)
			}
		}
		raw, err := readModelAsset(m.file)
		if err != nil {
			t.Fatal(err)
		}
		d := sha256.Sum256(raw)
		if prev, ok := digests[d]; ok {
			t.Fatalf("%s and %s are the same model", prev, m.file)
		}
		digests[d] = m.file
		if m.height <= 0 {
			t.Fatalf("model %d has no drawn height", idx)
		}
	}

	// Without uploaded models every boss falls back.
	var r toonRenderer
	if r.kilnBoss(kilnBossFrost) != nil || r.kilnBoss(-1) != nil {
		t.Fatal("a missing model must fall back to the default boss rendering")
	}
}

// Every boss model loads, skins each of its rig parts to real geometry, and plays a clip for every boss animation state (idle, attack, cast, phase transition, death) that actually moves the model.
func TestBossModelsSkinAndPlayEveryState(t *testing.T) {
	for idx, spec := range kilnBossModels {
		m, err := loadKilnBossCPU(idx)
		if err != nil {
			t.Fatalf("%s: %v", spec.file, err)
		}
		// Regions with the same role, pivot and swing are one part.
		type partKey struct {
			role  toonchar.BossPartRole
			pivot math3d.Vec3
			swing float32
		}
		distinct := map[partKey]bool{}
		for _, p := range spec.rig.Parts {
			distinct[partKey{p.Role, p.Pivot, p.Swing}] = true
		}
		if got, want := m.rig.JointCount(), len(distinct)+1; got != want || want < 5 {
			t.Fatalf("%s: rig has %d joints, want %d (at least 4 moving parts)", spec.file, got, want)
		}
		// Each part bone fully owns some vertices; the body bone owns the rest.
		owned := make([]float32, m.rig.JointCount())
		for _, p := range m.prims {
			if len(p.mesh.Joints) != len(p.mesh.Positions) || len(p.mesh.Weights) != len(p.mesh.Positions) {
				t.Fatalf("%s: skin streams out of step", spec.file)
			}
			for vi, j := range p.mesh.Joints {
				w := p.mesh.Weights[vi]
				ws := [4]float32{w.X, w.Y, w.Z, w.W}
				if s := ws[0] + ws[1] + ws[2] + ws[3]; math.Abs(float64(s-1)) > 1e-4 {
					t.Fatalf("%s: vertex %d weights sum to %v", spec.file, vi, s)
				}
				for k := range 4 {
					owned[j[k]] = max(owned[j[k]], ws[k])
				}
			}
		}
		for bone, w := range owned {
			if w < 0.99 {
				t.Fatalf("%s: bone %d owns no vertex fully (max weight %.2f)", spec.file, bone, w)
			}
		}
		rest := m.rig.SkinMatrices(m.rig.ClipFor(toonchar.BossAnimIdle), 0)
		var names []string
		for st := range toonchar.BossAnimStateCount {
			clip := m.rig.ClipFor(st)
			if clip == nil || clip.Duration <= 0 || len(clip.Keys) < 2 {
				t.Fatalf("%s: state %s has no clip", spec.file, st)
			}
			if slices.Contains(names, clip.Name) {
				t.Fatalf("%s: state %s reuses clip %s", spec.file, st, clip.Name)
			}
			names = append(names, clip.Name)
			moved := false
			for _, frac := range []float32{0.25, 0.5, 0.75, 1} {
				pose := m.rig.SkinMatrices(clip, clip.Duration*frac)
				for j := range pose {
					if matMaxDiff(pose[j], rest[j]) > 1e-3 {
						moved = true
					}
				}
			}
			if !moved {
				t.Fatalf("%s: clip %s never moves the model", spec.file, clip.Name)
			}
		}
		if spec.rig.FallSideways != (m.rig.ClipFor(toonchar.BossAnimDeath).Name == "boss_death_side") {
			t.Fatalf("%s: death clip %s does not match its rig", spec.file, m.rig.ClipFor(toonchar.BossAnimDeath).Name)
		}
	}
}

// bossTearCap is the most any triangle edge of a boss model may stretch while it plays a clip (skinned length over rest length). A piece that turns rigidly with one bone (the CAD bosses) never stretches; a sculpted joint that bends shows its outer side stretched by up to about half across the blend band, and a cap of 1.6 holds that while a region cut through a limb or a halo split between two bones (3.7 to 13.4 before the rigs were fitted to their meshes) fails at once.
const bossTearCap = 1.6

// Every boss plays every state, death included, without tearing its mesh: no edge longer than 1% of the model's height stretches beyond bossTearCap at any moment of any clip.
func TestBossSkinningDoesNotTear(t *testing.T) {
	for idx, spec := range kilnBossModels {
		m, err := loadKilnBossCPU(idx)
		if err != nil {
			t.Fatalf("%s: %v", spec.file, err)
		}
		minEdge := m.rig.Height() * 0.01
		for st := range toonchar.BossAnimStateCount {
			clip := m.rig.ClipFor(st)
			worst, worstAt := float32(0), float32(0)
			const steps = 48
			for i := range steps + 1 {
				at := clip.Duration * float32(i) / steps
				pose := m.rig.SkinMatrices(clip, at)
				for _, p := range m.prims {
					skinned := make([]math3d.Vec3, len(p.mesh.Positions))
					for vi, pos := range p.mesh.Positions {
						j, w := p.mesh.Joints[vi], p.mesh.Weights[vi]
						ws := [4]float32{w.X, w.Y, w.Z, w.W}
						for k := range 4 {
							if ws[k] > 0 {
								skinned[vi] = skinned[vi].Add(pose[j[k]].TransformPoint(pos).Scale(ws[k]))
							}
						}
					}
					for e := 0; e+2 < len(p.mesh.Indices); e += 3 {
						tri := p.mesh.Indices[e : e+3]
						for k := range 3 {
							a, b := tri[k], tri[(k+1)%3]
							rest := p.mesh.Positions[a].Dist(p.mesh.Positions[b])
							if rest < minEdge {
								continue
							}
							if r := skinned[a].Dist(skinned[b]) / rest; r > worst {
								worst, worstAt = r, at
							}
						}
					}
				}
			}
			if worst > bossTearCap {
				t.Errorf("%s: %s stretches an edge %.2fx at %.2fs (cap %.1f)", spec.file, clip.Name, worst, worstAt, bossTearCap)
			}
		}
	}
}

func matMaxDiff(a, b math3d.Mat4) float32 {
	var d float32
	for i := range a {
		d = max(d, float32(math.Abs(float64(a[i]-b[i]))))
	}
	return d
}

// slime.glb is fitted to the procedural slime's footprint, with UVs in the slime texture layout and no triangle smeared across the U seam.
func TestKilnSlimeMeshFitsAndHasSeamFreeUVs(t *testing.T) {
	src, err := loadEmbeddedGLBMesh("slime.glb")
	if err != nil {
		t.Fatal(err)
	}
	m := prepareKilnSlimeMesh(src, toonSlimeRadius)
	if len(m.UVs) != len(m.Positions) || len(m.Normals) != len(m.Positions) || len(m.Indices) != len(src.Indices) {
		t.Fatalf("mesh streams out of step: pos=%d uv=%d norm=%d idx=%d (src idx %d)", len(m.Positions), len(m.UVs), len(m.Normals), len(m.Indices), len(src.Indices))
	}
	minY, maxR := float32(math.MaxFloat32), float32(0)
	for _, p := range m.Positions {
		minY = min(minY, p.Y)
		maxR = max(maxR, float32(math.Hypot(float64(p.X), float64(p.Z))))
	}
	if math.Abs(float64(minY)) > 1e-4 || math.Abs(float64(maxR-toonSlimeRadius)) > 1e-3 {
		t.Fatalf("slime must rest on y=0 with radius %.2f, got minY=%.4f radius=%.4f", toonSlimeRadius, minY, maxR)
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
			if math.Hypot(float64(p.X), float64(p.Z)) < 0.02*toonSlimeRadius {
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
