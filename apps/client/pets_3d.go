package main

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// petModelsGPU lazily caches the Kiln-sculpted, cel-shaded GLB models for Battle Pets (1..6), Hunter Combat Beasts (1..4), and Combat Summons (1..4). The pet models download with the world zone (resources/zones/world/pets/); a model still pending is retried on the next draw instead of being cached as missing.
type petModelsGPU struct {
	cx         *core.Scope
	envPipe    *toonchar.EnvRenderer
	defaults   *render3d.MaterialDefaults
	envRampTex *render3d.GPUTexture
	battle     [7]*worldPropGPU
	battleDone [7]bool
	beast      [5]*worldPropGPU
	beastDone  [5]bool
	summon     [5]*worldPropGPU
	summonDone [5]bool
	// zoneGen is the zone loader generation syncZoneModels last caught up with.
	zoneGen int
}

type petLoadSpec struct {
	file   string     // model path relative to assets/models (readModelAsset)
	tint   [3]float32 // multiplicative RGB tint on BaseColorFactor
	rim    [3]float32
	shadow [3]float32
}

// setupPetModels also attaches the renderer's scope to the zone loader: this scope lives as long as the app's 3D view, so zone downloads it starts survive screen changes.
func (r *toonRenderer) setupPetModels(
	cx *core.Scope,
	envPipe *toonchar.EnvRenderer,
	defaults *render3d.MaterialDefaults,
	envRampTex *render3d.GPUTexture,
) {
	r.petModels = &petModelsGPU{
		cx:         cx,
		envPipe:    envPipe,
		defaults:   defaults,
		envRampTex: envRampTex,
		zoneGen:    zoneLoader.generation(),
	}
	attachZoneReader(cx)
}

// attachZoneReader has the zone loader read under cx. ReadAsset cancels a read when the running owner reruns or is disposed, whichever scope it is called on, so without Run a zone requested by an effect or a button would be lost with it.
func attachZoneReader(cx *core.Scope) {
	zoneLoader.attach(func(uri string, done func(data []byte, err error)) {
		cx.Run(func() { cx.ReadAsset(uri, done) })
	})
}

// syncZoneModels runs every world frame: it makes sure the world zone is downloading (a resumed session can enter the world without the loading screen that requests it) and, after a zone finishes, uploads the enemy and boss models that were still pending at renderer setup.
func (r *toonRenderer) syncZoneModels(dev *gpu.Device) {
	pm := r.petModels
	if pm == nil {
		return
	}
	zoneLoader.request(zoneWorld)
	gen := zoneLoader.generation()
	if gen == pm.zoneGen {
		return
	}
	pm.zoneGen = gen
	uploadMesh := func(label string, m render3d.Mesh) (*render3d.GPUMesh, error) {
		return render3d.UploadMesh(pm.cx, dev, m, render3d.MeshUpload{Label: label, Retained: true})
	}
	makeEnv := func(label string, d toonchar.EnvMaterialDesc) (*toonchar.EnvMaterial, error) {
		if d.RampTexture == nil {
			d.RampTexture = pm.envRampTex
		}
		if d.BaseColor[3] == 0 {
			d.BaseColor[3] = 1
		}
		return pm.envPipe.NewMaterial(pm.cx, dev, pm.defaults, d, label)
	}
	uploadTexture := func(label string, img image.Image) (*render3d.GPUTexture, error) {
		return render3d.UploadTexture(pm.cx, dev, img, render3d.TextureUpload{Label: label, SRGB: true, Mipmaps: true, Retained: true})
	}
	if err := r.loadEnemyModels(enemyModelUploads{mesh: uploadMesh, texture: uploadTexture, env: makeEnv}); err != nil {
		log.Printf("aether: enemy models after zone download: %v", err)
	}
	if r.loadKilnBosses != nil {
		r.loadKilnBosses()
	}
	if r.loadMountModels != nil {
		r.loadMountModels()
	}
}

func (r *toonRenderer) getBattlePetModel(dev *gpu.Device, id uint8) *worldPropGPU {
	pm := r.petModels
	if pm == nil || id < 1 || int(id) >= len(pm.battle) {
		return nil
	}
	if pm.battleDone[id] {
		return pm.battle[id]
	}
	specs := [7]struct {
		tag string
		sp  petLoadSpec
	}{
		{},
		{"bp_fox", petLoadSpec{file: "pets/pet_fox.glb", tint: [3]float32{1.06, 1.02, 1.05}, rim: [3]float32{0.96, 0.78, 1.00}, shadow: [3]float32{0.68, 0.56, 0.72}}},
		{"bp_owl", petLoadSpec{file: "pets/pet_owl.glb", tint: [3]float32{0.84, 1.06, 1.02}, rim: [3]float32{0.58, 0.96, 0.88}, shadow: [3]float32{0.56, 0.68, 0.74}}},
		{"bp_cub", petLoadSpec{file: "pets/pet_cub.glb", tint: [3]float32{0.82, 0.96, 1.18}, rim: [3]float32{0.62, 0.92, 1.00}, shadow: [3]float32{0.55, 0.72, 0.92}}},
		{"bp_dragon", petLoadSpec{file: "pets/pet_dragon.glb", tint: [3]float32{1.10, 1.00, 0.96}, rim: [3]float32{1.00, 0.72, 0.35}, shadow: [3]float32{0.64, 0.52, 0.68}}},
		{"bp_lotus", petLoadSpec{file: "pets/pet_lotus.glb", tint: [3]float32{1.06, 1.12, 1.04}, rim: [3]float32{0.58, 0.98, 0.68}, shadow: [3]float32{0.52, 0.70, 0.64}}},
		{"bp_wisp", petLoadSpec{file: "pets/pet_wisp.glb", tint: [3]float32{0.84, 0.66, 1.24}, rim: [3]float32{0.96, 0.82, 0.42}, shadow: [3]float32{0.42, 0.30, 0.72}}},
	}
	pm.battle[id] = loadPetGLBGPU(pm.cx, dev, pm.envPipe, pm.defaults, pm.envRampTex, specs[id].tag, specs[id].sp)
	pm.battleDone[id] = pm.battle[id] != nil || !modelAssetPending(specs[id].sp.file)
	return pm.battle[id]
}

func (r *toonRenderer) getHunterBeastModel(dev *gpu.Device, id uint8) *worldPropGPU {
	pm := r.petModels
	if pm == nil || id < 1 || int(id) >= len(pm.beast) {
		return nil
	}
	if pm.beastDone[id] {
		return pm.beast[id]
	}
	specs := [5]struct {
		tag string
		sp  petLoadSpec
	}{
		{},
		{"beast_wolf", petLoadSpec{file: "field/frostwolf.glb", tint: [3]float32{1, 1, 1}, rim: [3]float32{0.56, 0.88, 1.00}, shadow: [3]float32{0.50, 0.62, 0.80}}},
		{"beast_bear", petLoadSpec{file: "field/rockbear.glb", tint: [3]float32{1, 1, 1}, rim: [3]float32{0.96, 0.76, 0.34}, shadow: [3]float32{0.44, 0.34, 0.26}}},
		{"beast_falcon", petLoadSpec{file: "field/falcon.glb", tint: [3]float32{1, 1, 1}, rim: [3]float32{0.52, 0.98, 0.82}, shadow: [3]float32{0.44, 0.68, 0.66}}},
		{"beast_panther", petLoadSpec{file: "pets/beast_panther.glb", tint: [3]float32{0.88, 0.72, 1.18}, rim: [3]float32{0.78, 0.56, 1.00}, shadow: [3]float32{0.38, 0.30, 0.62}}},
	}
	pm.beast[id] = loadPetGLBGPU(pm.cx, dev, pm.envPipe, pm.defaults, pm.envRampTex, specs[id].tag, specs[id].sp)
	pm.beastDone[id] = pm.beast[id] != nil || !modelAssetPending(specs[id].sp.file)
	return pm.beast[id]
}

func (r *toonRenderer) getCombatSummonModel(dev *gpu.Device, id uint8) *worldPropGPU {
	pm := r.petModels
	if pm == nil || id < 1 || id > 3 {
		return nil
	}
	if pm.summonDone[id] {
		return pm.summon[id]
	}
	specs := [4]struct {
		tag string
		sp  petLoadSpec
	}{
		{},
		{"sum_elem", petLoadSpec{file: "pets/summon_elemental.glb", tint: [3]float32{0.46, 0.88, 1.32}, rim: [3]float32{0.55, 0.94, 1.00}, shadow: [3]float32{0.34, 0.62, 0.92}}},
		{"sum_turret", petLoadSpec{file: "pets/summon_turret.glb", tint: [3]float32{1.15, 1.12, 1.08}, rim: [3]float32{0.96, 0.78, 0.36}, shadow: [3]float32{0.52, 0.50, 0.64}}},
		{"sum_totem", petLoadSpec{file: "pets/summon_totem.glb", tint: [3]float32{1.05, 1.18, 1.02}, rim: [3]float32{0.45, 0.98, 0.62}, shadow: [3]float32{0.48, 0.68, 0.52}}},
	}
	pm.summon[id] = loadPetGLBGPU(pm.cx, dev, pm.envPipe, pm.defaults, pm.envRampTex, specs[id].tag, specs[id].sp)
	pm.summonDone[id] = pm.summon[id] != nil || !modelAssetPending(specs[id].sp.file)
	return pm.summon[id]
}

func loadPetGLBGPU(
	cx *core.Scope,
	dev *gpu.Device,
	envPipe *toonchar.EnvRenderer,
	defaults *render3d.MaterialDefaults,
	envRampTex *render3d.GPUTexture,
	tag string,
	sp petLoadSpec,
) *worldPropGPU {
	raw, err := readModelAsset(sp.file)
	if err != nil {
		return nil
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil
	}

	imgCache := map[int]*render3d.GPUTexture{}
	getTex := func(matIdx int) *render3d.GPUTexture {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return nil
		}
		m := doc.Materials[matIdx]
		if m.BaseColorTexture == nil {
			return nil
		}
		ti := m.BaseColorTexture.TextureIndex
		if ti < 0 || ti >= len(doc.Textures) {
			return nil
		}
		src := doc.Textures[ti].Source
		if src < 0 || src >= len(doc.Images) {
			return nil
		}
		if cached, ok := imgCache[src]; ok {
			return cached
		}
		dec, err := doc.DecodeImage(src)
		if err != nil || dec == nil {
			return nil
		}
		rgba := toonchar.ImageToRGBAInPlace(dec)
		gtex, err := render3d.UploadTexture(cx, dev, rgba, render3d.TextureUpload{
			Label:    fmt.Sprintf("pet.%s.tex.%d", tag, src),
			SRGB:     true,
			Mipmaps:  true,
			Retained: true,
		})
		if err != nil {
			return nil
		}
		imgCache[src] = gtex
		return gtex
	}

	out := &worldPropGPU{}
	for mi, mesh := range doc.Meshes {
		for pi, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			var rm render3d.Mesh
			rm.Positions = append([]math3d.Vec3(nil), prim.Positions...)
			if len(prim.Normals) == len(prim.Positions) {
				rm.Normals = append([]math3d.Vec3(nil), prim.Normals...)
			} else {
				rm.Normals = make([]math3d.Vec3, len(prim.Positions))
				for i := range rm.Normals {
					rm.Normals[i] = math3d.Vec3Up()
				}
			}
			if len(prim.TexCoords0) == len(prim.Positions) {
				rm.UVs = append([]math3d.Vec2(nil), prim.TexCoords0...)
			} else {
				rm.UVs = make([]math3d.Vec2, len(prim.Positions))
			}
			if len(prim.Indices) > 0 {
				rm.Indices = append([]uint32(nil), prim.Indices...)
			} else {
				rm.Indices = make([]uint32, len(prim.Positions))
				for i := range prim.Positions {
					rm.Indices[i] = uint32(i)
				}
			}
			gm, err := render3d.UploadMesh(cx, dev, rm, render3d.MeshUpload{
				Label:    fmt.Sprintf("pet.%s.m%d.p%d", tag, mi, pi),
				Retained: true,
			})
			if err != nil {
				continue
			}
			baseCol := [4]float32{1, 1, 1, 1}
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				bf := doc.Materials[prim.Material].BaseColorFactor
				if bf.X > 0 || bf.Y > 0 || bf.Z > 0 || bf.W > 0 {
					baseCol = [4]float32{bf.X, bf.Y, bf.Z, bf.W}
				}
			}
			baseCol[0] *= sp.tint[0]
			baseCol[1] *= sp.tint[1]
			baseCol[2] *= sp.tint[2]
			em, err := envPipe.NewMaterial(cx, dev, defaults, toonchar.EnvMaterialDesc{
				BaseColor:   baseCol,
				BaseTexture: getTex(prim.Material),
				RampTexture: envRampTex,
				ShadowColor: sp.shadow,
				RimColor:    sp.rim,
				RimPower:    3.2,
				FogStrength: 0.65,
			}, fmt.Sprintf("pet.%s.mat.%d.%d", tag, mi, pi))
			if err != nil {
				continue
			}
			out.parts = append(out.parts, worldPropPart{mesh: gm, mat: em})
		}
	}
	if len(out.parts) == 0 {
		return nil
	}
	return out
}

// renderPets3D appends artist-modeled textured GLB draws, soft ground shadows,
// subtle elemental aura rings, and lively animations for all live snap.Pets.
func (r *toonRenderer) renderPets3D(dev *gpu.Device, snap protocol.Snapshot, focus math3d.Vec3, frustum viewFrustum, elapsedSec float32) {
	r.syncZoneModels(dev)
	for _, pe := range snap.Pets {
		if snap.Zone == protocol.ZoneHub {
			dx, dz := pe.X-focus.X, pe.Z-focus.Z
			if dx*dx+dz*dz > 125.0*125.0 || !frustum.intersectsSphere(pe.X, pe.Y+1.0, pe.Z, 2.2) {
				continue
			}
		} else if !frustum.intersectsSphere(pe.X, pe.Y+1.0, pe.Z, 2.2) {
			continue
		}
		attacking := (pe.Flags & 1) != 0
		phase := elapsedSec*4.4 + float32(pe.EntityID%17)*0.7

		switch pe.Kind {
		case protocol.PetKindBattlePet:
			r.drawBattlePet3D(dev, pe, elapsedSec, phase)
		case protocol.PetKindHunterBeast:
			r.drawHunterBeast3D(dev, pe, elapsedSec, phase, attacking)
		case protocol.PetKindSummon:
			r.drawCombatSummon3D(dev, pe, elapsedSec, phase, attacking)
		}
	}
}

func (r *toonRenderer) drawBattlePet3D(dev *gpu.Device, pe protocol.PetSnapshot, t, phase float32) {
	prop := r.getBattlePetModel(dev, pe.ModelID)
	if !prop.valid() {
		return
	}

	// Ground companions (Fox #1, Frost Cub #3, Ember Drake #4) hop playfully on the ground;
	// Winged/spirit companions (Owl #2, Emerald Lotus #5, Astral Wisp #6) hover gently.
	var yOff, pitchX, rollZ float32
	scale := float32(1.0)
	var auraMat *toonchar.EnvMaterial
	switch pe.ModelID {
	case 1: // 星光幼狐
		scale = 1.05
		s := float32(math.Sin(float64(phase * 0.85)))
		if s < 0 {
			yOff = -s * 0.08
		} else {
			yOff = s * 0.08
		}
		rollZ = s * 0.06
		auraMat = r.matArcaneFX
	case 2: // 苍风灵枭
		scale = 1.00
		s := float32(math.Sin(float64(phase * 1.1)))
		yOff = 0.55 + s*0.14
		pitchX = s * 0.08
		auraMat = r.matHealFX
	case 3: // 冰晶小熊
		scale = 0.98
		s := float32(math.Sin(float64(phase * 0.75)))
		if s < 0 {
			yOff = -s * 0.05
		} else {
			yOff = s * 0.05
		}
		rollZ = s * 0.05
		auraMat = r.matPortalFrost
	case 4: // 炽焰雏龙
		scale = 1.05
		s := float32(math.Sin(float64(phase * 0.9)))
		if s < 0 {
			yOff = -s * 0.09
		} else {
			yOff = s * 0.09
		}
		pitchX = s * 0.06
		auraMat = r.matGoldFX
	case 5: // 翡翠花灵
		scale = 0.72
		yOff = 0.58 + float32(math.Sin(float64(phase*0.95)))*0.12
		auraMat = r.matHealFX
	default: // 6: 虚空星灵
		scale = 0.98
		yOff = 0.52 + float32(math.Sin(float64(phase*1.0)))*0.14
		rollZ = float32(math.Sin(float64(phase*0.8))) * 0.10
		auraMat = r.matArcaneFX
	}

	groundY := pe.Y
	r.addSoftShadow(pe.X, groundY, pe.Z, 0.44)
	spin := float32(0)
	if pe.ModelID == 5 {
		spin = t * 0.85
	}
	xf := math3d.Translate(math3d.Vec3{X: pe.X, Y: groundY + yOff, Z: pe.Z}).
		Mul(math3d.RotateY(pe.Yaw + spin)).
		Mul(math3d.RotateX(pitchX)).
		Mul(math3d.RotateZ(rollZ)).
		Mul(math3d.Scale(math3d.Vec3{X: scale, Y: scale, Z: scale}))
	r.envDraws = appendWorldPropDraws(r.envDraws, prop, xf, true)

	// Delicate glowing companion halo on the ground.
	if auraMat != nil {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  auraMat,
			Transform: groundRingMat4(pe.X, groundY+0.06, pe.Z, 0.46, t*1.6),
			Blend:     toonchar.EnvAdditive,
		})
	}
}

func (r *toonRenderer) drawHunterBeast3D(dev *gpu.Device, pe protocol.PetSnapshot, t, phase float32, attacking bool) {
	prop := r.getHunterBeastModel(dev, pe.ModelID)
	if !prop.valid() {
		return
	}

	scale := float32(0.74)
	hoverY := float32(0)
	auraMat := r.matPortalFrost
	shadowR := float32(0.82)
	switch pe.ModelID {
	case 1: // 霜牙战狼
		scale = 0.72
		auraMat = r.matPortalFrost
		shadowR = 0.84
	case 2: // 岩甲巨熊 (Massive armored grizzly bear)
		scale = 1.1
		auraMat = r.matGoldFX
		shadowR = 0.98
	case 3: // 风翼猎隼 (Soaring winged falcon)
		scale = 0.48
		hoverY = 1.15 + float32(math.Sin(float64(phase*1.2)))*0.18
		auraMat = r.matHealFX
		shadowR = 0.72
	case 4: // 星陨幽豹 (Prowling spotted shadow panther)
		scale = 0.96
		auraMat = r.matArcaneFX
		shadowR = 0.86
	}

	// Lively combat lunge & stride bob (or dimmed resting posture when fainted).
	fainted := pe.MaxHP > 0 && pe.HP <= 0
	lungeZ := float32(0)
	bobY := float32(math.Abs(math.Sin(float64(phase*1.15)))) * 0.045
	pitchX := float32(math.Sin(float64(phase*1.15))) * 0.04
	rollZ := float32(0)
	if fainted {
		hoverY = 0
		bobY = 0
		pitchX = 0
		rollZ = 1.25
		attacking = false
	} else if attacking {
		lungeZ = 0.42 * float32(math.Abs(math.Sin(float64(t*14.0))))
		pitchX = -0.14
	}
	r.addSoftShadow(pe.X, pe.Y, pe.Z, shadowR)

	xf := math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y + hoverY + bobY, Z: pe.Z}).
		Mul(math3d.RotateY(pe.Yaw)).
		Mul(math3d.Translate(math3d.Vec3{Z: lungeZ})).
		Mul(math3d.RotateX(pitchX)).
		Mul(math3d.RotateZ(rollZ)).
		Mul(math3d.Scale(math3d.Vec3{X: scale, Y: scale, Z: scale}))
	r.envDraws = appendWorldPropDraws(r.envDraws, prop, xf, true)

	r.envDraws = append(r.envDraws, toonchar.EnvDraw{
		Mesh:      r.thinRingMesh,
		Material:  auraMat,
		Transform: groundRingMat4(pe.X, pe.Y+0.06, pe.Z, 0.74, -t*1.4),
		Blend:     toonchar.EnvAdditive,
	})
	if attacking {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.slashMesh,
			Material:  r.matBossGold,
			Transform: math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y + 0.85, Z: pe.Z}).Mul(math3d.RotateY(pe.Yaw)).Mul(math3d.Translate(math3d.Vec3{Z: 1.05})).Mul(math3d.Scale(math3d.Vec3{X: 1.10, Y: 1.10, Z: 1.10})),
			Blend:     toonchar.EnvAdditive,
		})
	}
}

func (r *toonRenderer) drawCombatSummon3D(dev *gpu.Device, pe protocol.PetSnapshot, t, phase float32, firing bool) {
	r.addSoftShadow(pe.X, pe.Y, pe.Z, 0.76)
	pulse := float32(1.0)
	if firing {
		pulse = 1.10
	}

	switch pe.ModelID {
	case 1: // 星穹水元素: sculpted crystal elemental floating over tide rune ring
		prop := r.getCombatSummonModel(dev, 1)
		hover := 0.22 + float32(math.Sin(float64(phase*0.9)))*0.14
		if prop.valid() {
			xf := math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y + hover, Z: pe.Z}).
				Mul(math3d.RotateY(pe.Yaw)).
				Mul(math3d.Scale(math3d.Vec3{X: 0.92 * pulse, Y: 0.92 * pulse, Z: 0.92 * pulse}))
			r.envDraws = appendWorldPropDraws(r.envDraws, prop, xf, true)
		}
		r.envDraws = append(r.envDraws,
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matPortalFrost,
				Transform: groundRingMat4(pe.X, pe.Y+0.08, pe.Z, 0.86, t*2.0),
				Blend:     toonchar.EnvAdditive,
			},
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matPortalAzure,
				Transform: math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y + hover + 1.05, Z: pe.Z}).Mul(math3d.RotateX(0.85)).Mul(math3d.RotateY(t * 2.8)).Mul(math3d.Scale(math3d.Vec3{X: 0.76, Y: 0.76, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			},
		)

	case 2: // 奥术机枪炮台: detailed twin-barrel auto-cannon sentry turret + recoil & muzzle flash
		prop := r.getCombatSummonModel(dev, 2)
		recoil := float32(0)
		if firing {
			recoil = -0.10 * float32(math.Abs(math.Sin(float64(t*22.0))))
		}
		if prop.valid() {
			xf := math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y, Z: pe.Z}).
				Mul(math3d.RotateY(pe.Yaw)).
				Mul(math3d.Translate(math3d.Vec3{Z: recoil})).
				Mul(math3d.Scale(math3d.Vec3{X: 0.86, Y: 0.86, Z: 0.86}))
			r.envDraws = appendWorldPropDraws(r.envDraws, prop, xf, true)
		}
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  r.matGoldFX,
			Transform: groundRingMat4(pe.X, pe.Y+0.08, pe.Z, 0.80, -t*2.2),
			Blend:     toonchar.EnvAdditive,
		})
		if firing {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.sphereMesh,
				Material:  r.matArcaneFX,
				Transform: math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y + 0.92, Z: pe.Z}).Mul(math3d.RotateY(pe.Yaw)).Mul(math3d.Translate(math3d.Vec3{X: 0.14, Z: 1.12})).Mul(math3d.Scale(math3d.Vec3{X: 0.18, Y: 0.18, Z: 0.28})),
				Blend:     toonchar.EnvAdditive,
			})
		}

	case 3: // 圣泉治疗图腾: carved winged shaman totem + pulsing emerald healing wave
		prop := r.getCombatSummonModel(dev, 3)
		ringS := 0.95 + 0.35*float32(math.Abs(math.Sin(float64(t*2.6))))
		if prop.valid() {
			xf := math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y, Z: pe.Z}).
				Mul(math3d.RotateY(pe.Yaw)).
				Mul(math3d.Scale(math3d.Vec3{X: 0.95 * pulse, Y: 0.95 * pulse, Z: 0.95 * pulse}))
			r.envDraws = appendWorldPropDraws(r.envDraws, prop, xf, true)
		}
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  r.matHealFX,
			Transform: groundRingMat4(pe.X, pe.Y+0.09, pe.Z, ringS, t*1.4),
			Blend:     toonchar.EnvAdditive,
		})

	default: // 4: 暗影女武神: celestial armored guardian + spread astral wings + golden halo
		hover := 0.38 + float32(math.Sin(float64(phase*0.85)))*0.14
		vRoot := math3d.Translate(math3d.Vec3{X: pe.X, Y: pe.Y + hover, Z: pe.Z}).Mul(math3d.RotateY(pe.Yaw))
		r.drawField("seraph", vRoot)
		wings := vRoot.Mul(math3d.Translate(math3d.Vec3{Y: .96, Z: -.18})).Mul(math3d.RotateX(.35 + float32(math.Sin(float64(t*5)))*.14))
		r.drawField("pinions", wings)
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  r.matPortalGold,
			Transform: vRoot.Mul(math3d.Translate(math3d.Vec3{Y: 1.62})).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 0.36 * pulse, Y: 0.36 * pulse, Z: 1})),
			Blend:     toonchar.EnvAdditive,
		},
		)
	}
}

// petCardIconSource synthesizes and caches a crisp 64x64 painted RPG portrait
// icon for every Battle Pet, Hunter Combat Beast, and Timed Combat Summon.
func petCardIconSource(kind, id uint8) core.ImageSource {
	key := fmt.Sprintf("peticon:%d:%d", kind, id)
	artSourceMu.RLock()
	if src, ok := artSourceCache[key]; ok {
		artSourceMu.RUnlock()
		return src
	}
	artSourceMu.RUnlock()

	var priRGB, secRGB uint32
	shape := "fox"
	switch kind {
	case protocol.PetKindBattlePet:
		switch id {
		case 1: // 星光幼狐
			priRGB, secRGB, shape = 0xa855f7, 0xfde047, "fox"
		case 2: // 苍风灵枭
			priRGB, secRGB, shape = 0x2dd4bf, 0xe0f2fe, "owl"
		case 3: // 冰晶小熊
			priRGB, secRGB, shape = 0x38bdf8, 0xe0f2fe, "bear"
		case 4: // 炽焰雏龙
			priRGB, secRGB, shape = 0xf97316, 0xfef08a, "dragon"
		case 5: // 翡翠花灵
			priRGB, secRGB, shape = 0x22c55e, 0xfef08a, "flower"
		default: // 虚空星灵
			priRGB, secRGB, shape = 0x818cf8, 0xf59e0b, "star"
		}
	case protocol.PetKindHunterBeast:
		switch id {
		case 1: // 霜牙战狼
			priRGB, secRGB, shape = 0x38bdf8, 0xf8fafc, "wolf"
		case 2: // 岩甲巨熊
			priRGB, secRGB, shape = 0xd97706, 0x94a3b8, "bear"
		case 3: // 风翼猎隼
			priRGB, secRGB, shape = 0x10b981, 0xfde047, "owl"
		default: // 星陨幽豹
			priRGB, secRGB, shape = 0x9333ea, 0x38bdf8, "fox"
		}
	default: // PetKindSummon
		switch id {
		case 1: // 星穹水元素
			priRGB, secRGB, shape = 0x0ea5e9, 0xbae6fd, "crystal"
		case 2: // 奥术机枪炮台
			priRGB, secRGB, shape = 0xf59e0b, 0xa855f7, "turret"
		case 3: // 圣泉治疗图腾
			priRGB, secRGB, shape = 0x22c55e, 0xfde047, "totem"
		default: // 暗影女武神
			priRGB, secRGB, shape = 0x7c3aed, 0xfbbf24, "valkyrie"
		}
	}

	const sz = 64
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	pr, pg, pb := float64((priRGB>>16)&0xff), float64((priRGB>>8)&0xff), float64(priRGB&0xff)
	sr, sg, sb := float64((secRGB>>16)&0xff), float64((secRGB>>8)&0xff), float64(secRGB&0xff)

	for y := range sz {
		for x := range sz {
			nx := (float64(x) + 0.5 - 32.0) / 26.0
			ny := (float64(y) + 0.5 - 32.0) / 26.0
			d := math.Hypot(nx, ny)
			glow := math.Exp(-d * d * 1.45)
			r := 18.0 + pr*0.30*glow
			g := 22.0 + pg*0.30*glow
			b := 36.0 + pb*0.30*glow

			inPri, inSec, inEye := false, false, false
			switch shape {
			case "fox", "wolf":
				head := math.Hypot(nx*1.05, (ny-0.12)*1.15) < 0.62
				earL := ny < -0.15 && ny > -0.88 && math.Abs(nx+0.36-(ny+0.5)*0.22) < (ny+0.92)*0.34
				earR := ny < -0.15 && ny > -0.88 && math.Abs(nx-0.36+(ny+0.5)*0.22) < (ny+0.92)*0.34
				snout := math.Hypot(nx*1.5, (ny-0.36)*1.8) < 0.36
				inPri = head || earL || earR
				inSec = snout || (shape == "fox" && math.Hypot(nx, ny+0.55) < 0.14)
				inEye = (math.Hypot(nx+0.22, ny-0.02) < 0.09) || (math.Hypot(nx-0.22, ny-0.02) < 0.09)
			case "bear":
				head := math.Hypot(nx*0.95, (ny-0.12)*1.05) < 0.68
				earL := math.Hypot(nx+0.48, ny+0.46) < 0.25
				earR := math.Hypot(nx-0.48, ny+0.46) < 0.25
				muzzle := math.Hypot(nx*1.2, (ny-0.30)*1.5) < 0.32
				inPri = head || earL || earR
				inSec = muzzle
				inEye = (math.Hypot(nx+0.22, ny-0.05) < 0.08) || (math.Hypot(nx-0.22, ny-0.05) < 0.08)
			case "owl":
				body := math.Hypot(nx*1.1, (ny-0.08)*0.92) < 0.60
				wingL := math.Hypot((nx+0.58)*1.3, (ny-0.10)*0.85) < 0.42
				wingR := math.Hypot((nx-0.58)*1.3, (ny-0.10)*0.85) < 0.42
				beak := ny > 0.05 && ny < 0.34 && math.Abs(nx) < (0.34-ny)*0.65
				inPri = body || wingL || wingR
				inSec = beak || (math.Abs(ny+0.42) < 0.10 && math.Abs(nx) < 0.48)
				inEye = (math.Hypot(nx+0.20, ny-0.12) < 0.11) || (math.Hypot(nx-0.20, ny-0.12) < 0.11)
			case "dragon":
				head := math.Hypot(nx*1.05, (ny-0.15)*1.15) < 0.56
				hornL := ny < -0.10 && ny > -0.92 && math.Abs(nx+0.34+ny*0.25) < 0.14
				hornR := ny < -0.10 && ny > -0.92 && math.Abs(nx-0.34-ny*0.25) < 0.14
				wing := ny > -0.25 && ny < 0.35 && math.Abs(nx) > 0.42 && math.Abs(nx) < 0.92 && math.Abs(ny+0.05) < (0.95-math.Abs(nx))*0.65
				inPri = head || wing
				inSec = hornL || hornR
				inEye = (math.Hypot(nx+0.20, ny-0.02) < 0.09) || (math.Hypot(nx-0.20, ny-0.02) < 0.09)
			case "flower":
				ang := math.Atan2(ny, nx)
				rad := 0.54 + 0.24*math.Cos(ang*5.0)
				inPri = d < rad
				inSec = d < 0.28
			case "star":
				ang := math.Atan2(ny, nx)
				rad := 0.42 + 0.38*math.Pow(math.Abs(math.Cos(ang*2.0)), 2.5)
				ring := math.Abs(d-0.72) < 0.08
				inPri = d < rad
				inSec = ring || d < 0.20
			case "crystal":
				diamond := math.Abs(nx)*1.35+math.Abs(ny)*0.85 < 0.82
				ring := math.Abs(math.Hypot(nx, (ny-0.42)*2.2)-0.62) < 0.09
				inPri = diamond
				inSec = ring || (math.Abs(nx)*2.2+math.Abs(ny)*1.4 < 0.52)
			case "turret":
				base := ny > 0.18 && ny < 0.78 && math.Abs(nx) < 0.32+(ny-0.18)*0.65
				dome := math.Hypot(nx, ny-0.08) < 0.40
				barrel := math.Abs(ny+0.12) < 0.12 && nx > 0.0 && nx < 0.88
				inPri = base || dome
				inSec = barrel || math.Hypot(nx-0.84, ny+0.12) < 0.14
			case "totem":
				pillar := math.Abs(nx) < 0.24 && ny > -0.58 && ny < 0.78
				cross := math.Abs(ny+0.18) < 0.15 && math.Abs(nx) < 0.66
				orb := math.Hypot(nx, ny+0.68) < 0.20
				inPri = pillar || cross
				inSec = orb || (math.Abs(ny-0.28) < 0.08 && math.Abs(nx) < 0.22)
			case "valkyrie":
				robe := ny > -0.35 && ny < 0.80 && math.Abs(nx) < 0.18+(ny+0.35)*0.24
				head := math.Hypot(nx, ny+0.44) < 0.18
				wing := ny > -0.55 && ny < 0.25 && math.Abs(nx) > 0.22 && math.Abs(nx) < 0.90 && math.Abs(ny+0.18-math.Abs(nx)*0.15) < 0.26
				halo := math.Abs(math.Hypot(nx*1.1, (ny+0.70)*2.5)-0.32) < 0.08
				inPri = robe || wing
				inSec = head || halo
			}

			if inPri {
				shade := 0.86 - ny*0.28 - nx*0.14
				r = pr * shade
				g = pg * shade
				b = pb * shade
			}
			if inSec {
				r = sr * 1.04
				g = sg * 1.04
				b = sb * 1.04
			}
			if inEye {
				r, g, b = 255, 250, 220
			}
			if x <= 1 || x >= sz-2 || y <= 1 || y >= sz-2 {
				r, g, b = 186, 152, 82
			}
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(max(0, min(255, int(r)))),
				G: uint8(max(0, min(255, int(g)))),
				B: uint8(max(0, min(255, int(b)))),
				A: 255,
			})
		}
	}

	src := core.ImageSource{Pixels: img}
	artSourceMu.Lock()
	if existing, ok := artSourceCache[key]; ok {
		artSourceMu.Unlock()
		return existing
	}
	artSourceCache[key] = src
	artSourceMu.Unlock()
	return src
}
