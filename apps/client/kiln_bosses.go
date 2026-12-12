package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// Kiln-sculpted boss model indices into kilnBossModels. Every dungeon, raid and World Boss has its own sculpt (assets_src/boss_*.sculpt.yaml); none is a recolor or rescale of another.
const (
	kilnBossSentinel = iota // Aether Spire: the Aether Sentinel construct
	kilnBossFrost           // Frostspire Sanctum: the Glacial Sovereign
	kilnBossAstral          // Astral Citadel: the Astral Arbiter
	kilnBossWarden          // Abyssal raid: the Abyssal Warden gatekeeper
	kilnBossTwins           // Abyssal raid: the Frostfire Twins
	kilnBossEmperor         // Abyssal raid: the Eclipse Emperor
	kilnBossDrake           // World Boss of the Dragonfrost Peaks: the frost drake guardian
	kilnBossColossus        // World Boss of the Amber Canyon: the amber rock colossus
	kilnBossCount
)

// kilnBossModel names an embedded boss .glb, the toon colors of its material (the base color applies to models without a painted color texture), the height it is drawn at and how its parts move.
type kilnBossModel struct {
	file   string
	base   [4]float32
	shadow [3]float32
	rim    [3]float32
	// tint multiplies a painted color texture (the Kiln palette atlas of the assets_src/field.py bosses); zero means untinted.
	tint [4]float32
	// height is the drawn height in metres; the model is scaled uniformly to it.
	height float32
	rig    toonchar.BossRigDesc
}

// nv is a normalized model coordinate (0 at the model's minimum, 1 at its maximum on each axis).
func nv(x, y, z float32) math3d.Vec3 { return math3d.Vec3{X: x, Y: y, Z: z} }

// bossPart is a BossPartDesc shorthand: role, normalized region lo and hi, feather and pivot.
func bossPart(role toonchar.BossPartRole, lo, hi math3d.Vec3, feather float32, pivot math3d.Vec3) toonchar.BossPartDesc {
	return toonchar.BossPartDesc{Role: role, Min: lo, Max: hi, Feather: feather, Pivot: pivot}
}

// kilnBossModels describes every boss model. Rig regions are normalized to each model's bounds (X right, Y up, Z front) and were fitted to the sculpts: limbs, heads, wings, tails and pedestals move, the rest follows the body.
var kilnBossModels = [kilnBossCount]kilnBossModel{
	kilnBossSentinel: {
		file: "boss_aether_sentinel.glb", base: [4]float32{0.86, 0.84, 0.78, 1}, shadow: [3]float32{0.44, 0.50, 0.58}, rim: [3]float32{0.62, 1.0, 0.90}, height: 7.4,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.5), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.34, 0.66, 0.3), nv(0.66, 1, 1), 0.05, nv(0.5, 0.64, 0.5)),
			bossPart(toonchar.BossPartArmL, nv(0.77, 0.1, 0.42), nv(1, 0.6, 1), 0.05, nv(0.745, 0.6, 0.5)),
			bossPart(toonchar.BossPartArmR, nv(0, 0.1, 0.42), nv(0.23, 0.6, 1), 0.05, nv(0.255, 0.6, 0.5)),
			bossPart(toonchar.BossPartWingL, nv(0.6, 0.55, 0), nv(1, 0.82, 0.4), 0.05, nv(0.62, 0.6, 0.3)),
			bossPart(toonchar.BossPartWingR, nv(0, 0.55, 0), nv(0.4, 0.82, 0.4), 0.05, nv(0.38, 0.6, 0.3)),
			bossPart(toonchar.BossPartSpire, nv(0.3, 0, 0.2), nv(0.7, 0.28, 0.8), 0.05, nv(0.5, 0.33, 0.5)),
		}},
	},
	kilnBossFrost: {
		file: "boss_frost.glb", base: [4]float32{0.23, 0.71, 0.90, 1}, shadow: [3]float32{0.14, 0.40, 0.66}, rim: [3]float32{0.70, 0.95, 1.0}, tint: [4]float32{1.0, 1.19, 1.3, 1}, height: 8.2,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.7), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.35, 0.71, 0), nv(0.65, 1, 1), 0.05, nv(0.5, 0.70, 0.5)),
			bossPart(toonchar.BossPartArmL, nv(0.76, 0.36, 0.35), nv(1, 0.6, 1), 0.05, nv(0.77, 0.62, 0.5)),
			bossPart(toonchar.BossPartArmR, nv(0, 0.36, 0.35), nv(0.24, 0.6, 1), 0.05, nv(0.23, 0.62, 0.5)),
			bossPart(toonchar.BossPartWingL, nv(0.7, 0.64, 0), nv(1, 0.86, 0.5), 0.05, nv(0.72, 0.66, 0.45)),
			bossPart(toonchar.BossPartWingR, nv(0, 0.64, 0), nv(0.3, 0.86, 0.5), 0.05, nv(0.28, 0.66, 0.45)),
			bossPart(toonchar.BossPartBase, nv(0, 0, 0), nv(1, 0.25, 1), 0.06, nv(0.5, 0.3, 0.5)),
		}},
	},
	kilnBossAstral: {
		file: "boss_astral.glb", base: [4]float32{0.90, 0.72, 0.30, 1}, shadow: [3]float32{0.52, 0.36, 0.22}, rim: [3]float32{1.0, 0.92, 0.62}, tint: [4]float32{1.2, 1.08, 1.23, 1}, height: 7.6,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.7), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.41, 0.67, 0.4), nv(0.59, 1, 1), 0.04, nv(0.5, 0.67, 0.55)),
			bossPart(toonchar.BossPartArmL, nv(0.64, 0.42, 0.5), nv(0.85, 0.68, 1), 0.04, nv(0.65, 0.6, 0.55)),
			bossPart(toonchar.BossPartArmR, nv(0.15, 0.42, 0.5), nv(0.36, 0.68, 1), 0.04, nv(0.35, 0.6, 0.55)),
			bossPart(toonchar.BossPartWingL, nv(0.58, 0.3, 0), nv(1, 1, 0.42), 0.05, nv(0.59, 0.62, 0.35)),
			bossPart(toonchar.BossPartWingR, nv(0, 0.3, 0), nv(0.42, 1, 0.42), 0.05, nv(0.41, 0.62, 0.35)),
			bossPart(toonchar.BossPartBase, nv(0.3, 0, 0), nv(0.7, 0.28, 1), 0.06, nv(0.5, 0.3, 0.5)),
		}},
	},
	kilnBossWarden: {
		file: "boss_abyssal_warden.glb", base: [4]float32{0.40, 0.20, 0.62, 1}, shadow: [3]float32{0.20, 0.09, 0.36}, rim: [3]float32{0.78, 0.52, 1.0}, height: 7.8,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.55), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.38, 0.69, 0.45), nv(0.65, 1, 1), 0.05, nv(0.5, 0.72, 0.55)),
			bossPart(toonchar.BossPartArmL, nv(0.78, 0.15, 0), nv(1, 0.68, 1), 0.05, nv(0.8, 0.7, 0.5)),
			bossPart(toonchar.BossPartArmR, nv(0, 0.05, 0), nv(0.22, 0.68, 1), 0.05, nv(0.21, 0.7, 0.5)),
			bossPart(toonchar.BossPartLegL, nv(0.54, 0, 0), nv(0.76, 0.33, 1), 0.04, nv(0.62, 0.37, 0.48)),
			bossPart(toonchar.BossPartLegR, nv(0.26, 0, 0), nv(0.48, 0.33, 1), 0.04, nv(0.39, 0.37, 0.48)),
		}},
	},
	kilnBossTwins: {
		file: "boss_frostfire_twins.glb", base: [4]float32{0.80, 0.62, 0.70, 1}, shadow: [3]float32{0.36, 0.30, 0.48}, rim: [3]float32{1.0, 0.80, 0.70}, height: 7.4,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.5), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.12, 0.66, 0.1), nv(0.45, 0.95, 1), 0.04, nv(0.29, 0.66, 0.5)),
			bossPart(toonchar.BossPartHead, nv(0.5, 0.66, 0.1), nv(0.8, 0.95, 1), 0.04, nv(0.62, 0.66, 0.5)),
			bossPart(toonchar.BossPartArmR, nv(0, 0.45, 0), nv(0.17, 1, 1), 0.04, nv(0.2, 0.61, 0.5)),
			bossPart(toonchar.BossPartArmL, nv(0.76, 0.4, 0), nv(1, 0.7, 1), 0.04, nv(0.75, 0.61, 0.5)),
			bossPart(toonchar.BossPartBase, nv(0, 0, 0), nv(1, 0.16, 1), 0.05, nv(0.5, 0.17, 0.5)),
		}},
	},
	kilnBossEmperor: {
		file: "boss_eclipse_emperor.glb", base: [4]float32{0.30, 0.22, 0.42, 1}, shadow: [3]float32{0.14, 0.10, 0.26}, rim: [3]float32{1.0, 0.82, 0.46}, height: 8.4,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.6), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.36, 0.68, 0.5), nv(0.64, 1, 1), 0.04, nv(0.5, 0.67, 0.58)),
			bossPart(toonchar.BossPartHalo, nv(0.2, 0.66, 0), nv(0.8, 1, 0.40), 0.04, nv(0.5, 0.79, 0.35)),
			bossPart(toonchar.BossPartArmL, nv(0.8, 0.25, 0.4), nv(1, 0.6, 1), 0.04, nv(0.8, 0.6, 0.5)),
			bossPart(toonchar.BossPartArmR, nv(0, 0.1, 0.4), nv(0.2, 0.85, 1), 0.04, nv(0.2, 0.6, 0.5)),
			bossPart(toonchar.BossPartBase, nv(0, 0, 0), nv(1, 0.18, 1), 0.05, nv(0.5, 0.2, 0.5)),
		}},
	},
	kilnBossDrake: {
		file: "boss_frost_drake.glb", base: [4]float32{0.50, 0.71, 0.91, 1}, shadow: [3]float32{0.22, 0.36, 0.60}, rim: [3]float32{0.84, 0.96, 1.0}, height: 4.2,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.8, 0, 0.5), FallSideways: true, Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0, 0.5, 0.72), nv(1, 1, 1), 0.04, nv(0.5, 0.56, 0.71)),
			bossPart(toonchar.BossPartTail, nv(0, 0, 0), nv(1, 0.7, 0.31), 0.04, nv(0.5, 0.42, 0.33)),
			bossPart(toonchar.BossPartWingL, nv(0.68, 0.52, 0.4), nv(1, 0.9, 0.68), 0.04, nv(0.72, 0.6, 0.53)),
			bossPart(toonchar.BossPartWingR, nv(0, 0.52, 0.4), nv(0.32, 0.9, 0.68), 0.04, nv(0.28, 0.6, 0.53)),
			bossPart(toonchar.BossPartLegL, nv(0.62, 0, 0.25), nv(1, 0.3, 0.75), 0.04, nv(0.84, 0.36, 0.5)),
			bossPart(toonchar.BossPartLegR, nv(0, 0, 0.25), nv(0.38, 0.3, 0.75), 0.04, nv(0.16, 0.36, 0.5)),
		}},
	},
	kilnBossColossus: {
		file: "boss_colossus.glb", base: [4]float32{0.82, 0.56, 0.28, 1}, shadow: [3]float32{0.46, 0.28, 0.16}, rim: [3]float32{1.0, 0.85, 0.55}, tint: [4]float32{1.27, 1.0, 0.84, 1}, height: 4.9,
		rig: toonchar.BossRigDesc{RootPivot: nv(0.5, 0, 0.75), Parts: []toonchar.BossPartDesc{
			bossPart(toonchar.BossPartHead, nv(0.3, 0.73, 0), nv(0.7, 1, 1), 0.05, nv(0.5, 0.72, 0.5)),
			bossPart(toonchar.BossPartArmL, nv(0.76, 0.2, 0.3), nv(1, 0.62, 1), 0.05, nv(0.78, 0.64, 0.5)),
			bossPart(toonchar.BossPartArmR, nv(0, 0.2, 0.3), nv(0.24, 0.62, 1), 0.05, nv(0.22, 0.64, 0.5)),
			bossPart(toonchar.BossPartBase, nv(0.2, 0, 0), nv(0.8, 0.28, 1), 0.06, nv(0.5, 0.3, 0.5)),
		}},
	},
}

// encounterBossModels maps every encounter id of data/encounters.yaml to its boss model.
var encounterBossModels = map[string]int{
	"aether-spire":         kilnBossSentinel,
	"frostspire-sanctum":   kilnBossFrost,
	"astral-citadel":       kilnBossAstral,
	"raid-abyssal-warden":  kilnBossWarden,
	"raid-frostfire-twins": kilnBossTwins,
	"raid-eclipse-emperor": kilnBossEmperor,
}

// worldBossModels maps every World Boss camp id of world.MonsterCamps to its boss model.
var worldBossModels = map[string]int{
	"worldboss-frost": kilnBossDrake,
	"worldboss-amber": kilnBossColossus,
}

// worldBossPrefix starts the name of every World Boss camp; snapshots carry the camp name, not its id.
const worldBossPrefix = "【世界首领】"

// worldBossModelByName maps each World Boss camp name to its model.
var worldBossModelByName = sync.OnceValue(func() map[string]int {
	out := make(map[string]int, len(worldBossModels))
	for _, c := range world.MonsterCamps {
		if idx, ok := worldBossModels[c.ID]; ok {
			out[c.Name] = idx
		}
	}
	return out
})

// dungeonKilnBoss returns the model of the boss of encounter encounterIndex (its index in data/encounters.yaml), or -1 for an index outside the table.
func dungeonKilnBoss(encounterIndex uint8) int {
	b, err := iconBundle()
	if err != nil || b == nil || int(encounterIndex) >= len(b.Encounters.Encounters) {
		return -1
	}
	if idx, ok := encounterBossModels[b.Encounters.Encounters[encounterIndex].ID]; ok {
		return idx
	}
	return -1
}

// worldBossKilnModel returns the model of an open-world World Boss (a Kind 4 add named after a World Boss camp), or -1 for ordinary Kind 4 field elites.
func worldBossKilnModel(add protocol.AddSnapshot) int {
	if add.Kind != 4 || !strings.HasPrefix(add.Name, worldBossPrefix) {
		return -1
	}
	if idx, ok := worldBossModelByName()[add.Name]; ok {
		return idx
	}
	return -1
}

// kilnBossPrim is one primitive of a boss model, skinned to its rig.
type kilnBossPrim struct {
	mesh     render3d.SkinnedMesh
	material int
}

// kilnBossCPU is a parsed boss model: its document (for materials and textures), skinned primitives and rig.
type kilnBossCPU struct {
	doc   *gltf.Document
	prims []kilnBossPrim
	rig   *toonchar.BossRig
}

// loadKilnBossCPU parses boss model idx and skins every vertex to the rig of its descriptor.
func loadKilnBossCPU(idx int) (*kilnBossCPU, error) {
	if idx < 0 || idx >= kilnBossCount {
		return nil, fmt.Errorf("boss model %d out of range", idx)
	}
	spec := kilnBossModels[idx]
	raw, err := readModelAsset(spec.file)
	if err != nil {
		return nil, err
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", spec.file, err)
	}
	out := &kilnBossCPU{doc: doc}
	var all []math3d.Vec3
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			var sm render3d.SkinnedMesh
			sm.Positions = append([]math3d.Vec3(nil), prim.Positions...)
			if len(prim.Normals) == len(prim.Positions) {
				sm.Normals = append([]math3d.Vec3(nil), prim.Normals...)
			} else {
				sm.Normals = make([]math3d.Vec3, len(prim.Positions))
				for i := range sm.Normals {
					sm.Normals[i] = math3d.Vec3Up()
				}
			}
			if len(prim.TexCoords0) == len(prim.Positions) {
				sm.UVs = append([]math3d.Vec2(nil), prim.TexCoords0...)
			} else {
				sm.UVs = make([]math3d.Vec2, len(prim.Positions))
			}
			if len(prim.Indices) > 0 {
				sm.Indices = append([]uint32(nil), prim.Indices...)
			} else {
				sm.Indices = make([]uint32, len(prim.Positions))
				for i := range sm.Indices {
					sm.Indices[i] = uint32(i)
				}
			}
			all = append(all, sm.Positions...)
			out.prims = append(out.prims, kilnBossPrim{mesh: sm, material: prim.Material})
		}
	}
	if len(out.prims) == 0 {
		return nil, fmt.Errorf("%s contains no triangle geometry", spec.file)
	}
	rig, joints, weights := toonchar.NewBossRig(spec.rig, all)
	out.rig = rig
	off := 0
	for i := range out.prims {
		n := len(out.prims[i].mesh.Positions)
		out.prims[i].mesh.Joints = joints[off : off+n]
		out.prims[i].mesh.Weights = weights[off : off+n]
		out.prims[i].mesh.JointCount = rig.JointCount()
		off += n
	}
	return out, nil
}

// kilnBossPart is one uploaded primitive with its normal material and the hot material it flashes to while shielded or struck.
type kilnBossPart struct {
	mesh  *render3d.GPUSkinnedMesh
	mat   *render3d.GPUToonMaterial
	flash *render3d.GPUToonMaterial
}

// kilnBossGPU is one uploaded, skinned Kiln boss model.
type kilnBossGPU struct {
	parts []kilnBossPart
	rig   *toonchar.BossRig
	// scale maps the model to kilnBossModel.height.
	scale float32
}

// kilnBossInstance is the animation state of the one live boss drawn with a model: its animator and skin palette.
type kilnBossInstance struct {
	anim    *toonchar.BossAnimator
	palette *render3d.GPUSkinPalette
}

// setupKilnBosses uploads every boss model skinned to its rig. The models download with the world zone, so those still pending here are uploaded by syncZoneModels once it arrives. A model that fails to load is logged and left nil: a dungeon boss then falls back to the VRM character, a World Boss to the procedural colossus mesh.
func (r *toonRenderer) setupKilnBosses(cx *core.Scope, dev *gpu.Device, charPipe *toonchar.Renderer, defaults *render3d.MaterialDefaults, animeRampTex *render3d.GPUTexture) {
	r.loadKilnBosses = func() {
		for idx := range kilnBossCount {
			if r.kilnBosses[idx] != nil {
				continue
			}
			kb, err := uploadKilnBoss(cx, dev, charPipe, defaults, animeRampTex, idx)
			if errors.Is(err, errZoneAssetPending) {
				continue
			}
			if err != nil {
				log.Printf("aether: boss model %s: %v (using the fallback model)", kilnBossModels[idx].file, err)
				continue
			}
			r.kilnBosses[idx] = kb
		}
	}
	r.loadKilnBosses()
}

func uploadKilnBoss(cx *core.Scope, dev *gpu.Device, charPipe *toonchar.Renderer, defaults *render3d.MaterialDefaults, animeRampTex *render3d.GPUTexture, idx int) (*kilnBossGPU, error) {
	spec := kilnBossModels[idx]
	cpu, err := loadKilnBossCPU(idx)
	if err != nil {
		return nil, err
	}
	texCache := map[int]*render3d.GPUTexture{}
	texOf := func(matIdx int) *render3d.GPUTexture {
		if matIdx < 0 || matIdx >= len(cpu.doc.Materials) || cpu.doc.Materials[matIdx].BaseColorTexture == nil {
			return nil
		}
		ti := cpu.doc.Materials[matIdx].BaseColorTexture.TextureIndex
		if ti < 0 || ti >= len(cpu.doc.Textures) {
			return nil
		}
		src := cpu.doc.Textures[ti].Source
		if src < 0 || src >= len(cpu.doc.Images) {
			return nil
		}
		if t, ok := texCache[src]; ok {
			return t
		}
		dec, err := cpu.doc.DecodeImage(src)
		if err != nil || dec == nil {
			return nil
		}
		t, err := render3d.UploadTexture(cx, dev, toonchar.ImageToRGBAInPlace(dec), render3d.TextureUpload{
			Label: fmt.Sprintf("boss.%s.tex.%d", spec.file, src), SRGB: true, Mipmaps: true, Retained: true,
		})
		if err != nil {
			return nil
		}
		texCache[src] = t
		return t
	}
	out := &kilnBossGPU{rig: cpu.rig, scale: spec.height / max(cpu.rig.Height(), 1e-3)}
	for pi, prim := range cpu.prims {
		gm, err := render3d.UploadSkinnedMesh(cx, dev, prim.mesh, render3d.MeshUpload{
			Label: fmt.Sprintf("boss.%s.p%d", spec.file, pi), Retained: true,
		})
		if err != nil {
			return nil, fmt.Errorf("upload primitive %d: %w", pi, err)
		}
		tm := render3d.DefaultToonMaterial()
		tm.BaseColorTexture = texOf(prim.material)
		tm.BaseColorFactor = spec.base
		if tm.BaseColorTexture != nil {
			// The painted texture carries the colors, optionally tinted.
			tm.BaseColorFactor = [4]float32{1, 1, 1, 1}
			if spec.tint != ([4]float32{}) {
				tm.BaseColorFactor = spec.tint
			}
		}
		tm.ShadowColor = spec.shadow
		tm.RampTexture = animeRampTex
		tm.SpecularColor = [3]float32{0.22, 0.24, 0.28}
		tm.SpecularThreshold = 0.8
		tm.RimColor = spec.rim
		tm.RimThreshold = 0.7
		tm.OutlineWidth = 0
		tm.OutlineClipSpace = false
		mat, err := charPipe.NewMaterial(cx, dev, defaults, tm, fmt.Sprintf("boss.%s.mat.%d", spec.file, pi))
		if err != nil {
			return nil, fmt.Errorf("material %d: %w", pi, err)
		}
		hot := tm
		hot.BaseColorFactor = [4]float32{tm.BaseColorFactor[0] * 1.6, tm.BaseColorFactor[1] * 1.05, tm.BaseColorFactor[2] * 0.7, tm.BaseColorFactor[3]}
		hot.ShadowColor = [3]float32{0.62, 0.30, 0.20}
		hot.RimColor = [3]float32{1.0, 0.82, 0.42}
		hot.RimThreshold = 0.45
		flash, err := charPipe.NewMaterial(cx, dev, defaults, hot, fmt.Sprintf("boss.%s.flash.%d", spec.file, pi))
		if err != nil {
			return nil, fmt.Errorf("flash material %d: %w", pi, err)
		}
		out.parts = append(out.parts, kilnBossPart{mesh: gm, mat: mat, flash: flash})
	}
	return out, nil
}

// kilnBoss returns the uploaded model idx, or nil when idx is -1 or the model failed to load.
func (r *toonRenderer) kilnBoss(idx int) *kilnBossGPU {
	if idx < 0 || idx >= kilnBossCount || r.kilnBosses[idx] == nil || len(r.kilnBosses[idx].parts) == 0 {
		return nil
	}
	return r.kilnBosses[idx]
}

// drawKilnBoss poses boss model idx in state, stateSec seconds after the state began, standing at (x, y, z) facing yaw, and queues it; flash draws it in its hot material. It returns false when the model is not loaded.
func (r *toonRenderer) drawKilnBoss(dev *gpu.Device, idx int, x, y, z, yaw float32, state toonchar.BossAnimState, stateSec float32, dt time.Duration, flash bool) bool {
	kb := r.kilnBoss(idx)
	if kb == nil {
		return false
	}
	inst := r.bossInstances[idx]
	if inst == nil || inst.palette == nil || !inst.palette.Valid() {
		pal, err := render3d.NewGPUSkinPalette(r.cx, dev, render3d.SkinPaletteOptions{Label: "aether.boss.skin." + kilnBossModels[idx].file, Retained: true})
		if err != nil {
			return false
		}
		inst = &kilnBossInstance{anim: toonchar.NewBossAnimator(kb.rig), palette: pal}
		r.bossInstances[idx] = inst
	}
	world := trsYMat4(x, y, z, yaw, kb.scale, kb.scale, kb.scale)
	if err := inst.palette.Update(dev, inst.anim.Update(state, stateSec, dt, world)); err != nil {
		return false
	}
	for _, p := range kb.parts {
		mat := p.mat
		if flash {
			mat = p.flash
		}
		r.charDraws = append(r.charDraws, toonchar.Draw{Mesh: p.mesh, Material: mat, SkinPalette: inst.palette})
	}
	return true
}

// prepareKilnSlimeMesh fits the Kiln slime.glb to the procedural slime's footprint (ground at y=0, widest radius slimeRadius) and recomputes its UVs in the layout buildToonSlimeTexture paints: U wraps around the body with U=0.5 facing +Z (the face), V runs from the top apex (0) to the base (1). Triangles that straddle the U seam at the back get duplicated vertices with U shifted by one, so the face is never smeared across them.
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
