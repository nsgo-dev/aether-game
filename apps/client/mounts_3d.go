package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

type mountSkinnedPart struct {
	mesh *render3d.GPUSkinnedMesh
	mat  *render3d.GPUToonMaterial
}

type mountSkinnedGPU struct {
	parts []mountSkinnedPart
}

func (m *mountSkinnedGPU) valid() bool {
	return m != nil && len(m.parts) > 0
}

type mountVisualSpec struct {
	fileName     string
	scale        float32
	hoverBaseY   float32
	hoverAmp     float32
	hoverFreq    float32
	gallopBob    float32
	gallopPitch  float32
	seatY        float32
	seatZ        float32
	pose         toonchar.MountPose
	shadowRadius float32
	auraKind     uint8 // 0=none, 1=arcane, 2=sword, 3=phoenix
	brightBoost  float32
}

// mountVisualSpecs indexes per-mount 3D calibration by progression.MountID (1..6).
var mountVisualSpecs = [len(progression.MountCatalog) + 1]mountVisualSpec{
	{},
	{ // 1: Royal Armored Charger (圣殿战驹)
		fileName:     "mount_steed.glb",
		scale:        1.04,
		gallopBob:    0.055,
		gallopPitch:  0.045,
		seatY:        0.47,
		seatZ:        -0.14,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.24,
		brightBoost:  1.08,
	},
	{ // 2: Frostmane Alpha Wolf (极寒霜狼)
		fileName:     "mount_wolf.glb",
		scale:        1.06,
		gallopBob:    0.050,
		gallopPitch:  0.040,
		seatY:        0.32,
		seatZ:        0.10,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.22,
		brightBoost:  1.08,
	},
	{ // 3: Starlight Broom (星辉飞帚)
		fileName:     "mount_broom.glb",
		scale:        1.06,
		hoverBaseY:   0.62,
		hoverAmp:     0.07,
		hoverFreq:    2.4,
		seatY:        -0.34,
		seatZ:        0.06,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 0.96,
		auraKind:     1,
		brightBoost:  1.05,
	},
	{ // 4: Celestial Greatsword (以太御剑)
		fileName:     "mount_sword.glb",
		scale:        1.06,
		hoverBaseY:   0.46,
		hoverAmp:     0.07,
		hoverFreq:    2.2,
		seatY:        0.11,
		seatZ:        0.18,
		pose:         toonchar.MountPoseSwordSurf,
		shadowRadius: 1.05,
		auraKind:     2,
		brightBoost:  1.22,
	},
	{ // 5: Astral Phoenix (天穹星鸾)
		fileName:     "mount_phoenix.glb",
		scale:        1.06,
		hoverBaseY:   0.72,
		hoverAmp:     0.06,
		hoverFreq:    2.1,
		seatY:        -0.27,
		seatZ:        0.30,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.38,
		auraKind:     3,
		brightBoost:  1.12,
	},
	{ // 6: Frostwing Skyray (霜翼天鳐), Kiln sculpt assets_src/mounts/mount_skyray.sculpt.yaml; the saddle hump tops out at 0.43 m
		fileName:     "mount_skyray.glb",
		scale:        1.0,
		hoverBaseY:   0.70,
		hoverAmp:     0.08,
		hoverFreq:    1.7,
		seatY:        -0.08,
		seatZ:        0.0,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.42,
		auraKind:     1,
		brightBoost:  1.15,
	},
}

func mountVisualSpecFor(mountID uint8) (mountVisualSpec, bool) {
	if mountID < 1 || int(mountID) >= len(mountVisualSpecs) {
		return mountVisualSpec{}, false
	}
	spec := mountVisualSpecs[mountID]
	if spec.fileName == "" {
		return mountVisualSpec{}, false
	}
	return spec, true
}

func (r *toonRenderer) setupMountModels(
	cx *core.Scope,
	dev *gpu.Device,
	charPipe *toonchar.Renderer,
	defaults *render3d.MaterialDefaults,
	animeRampTex *render3d.GPUTexture,
) {
	r.loadMountModels = func() {
		for id := uint8(1); id <= uint8(len(progression.MountCatalog)); id++ {
			if r.mountModels[id] != nil {
				continue
			}
			spec, ok := mountVisualSpecFor(id)
			if !ok {
				continue
			}
			r.mountModels[id] = loadMountSkinnedGPU(cx, dev, charPipe, defaults, animeRampTex, id, spec.fileName, spec.brightBoost)
		}
	}
	r.loadMountModels()
}

func loadMountSkinnedGPU(
	cx *core.Scope,
	dev *gpu.Device,
	charPipe *toonchar.Renderer,
	defaults *render3d.MaterialDefaults,
	animeRampTex *render3d.GPUTexture,
	mountID uint8,
	fileName string,
	brightBoost float32,
) *mountSkinnedGPU {
	raw, err := readModelAsset("mounts/" + fileName)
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
			Label:    fmt.Sprintf("mount.%s.tex.%d", fileName, src),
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

	out := &mountSkinnedGPU{}
	for mi, mesh := range doc.Meshes {
		for pi, prim := range mesh.Primitives {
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
				for i := range prim.Positions {
					sm.Indices[i] = uint32(i)
				}
			}
			sm.Joints, sm.Weights = toonchar.SkinMountVertices(mountID, sm.Positions)

			gm, err := render3d.UploadSkinnedMesh(cx, dev, sm, render3d.MeshUpload{
				Label:    fmt.Sprintf("mount.%s.m%d.p%d", fileName, mi, pi),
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
			if brightBoost > 0 {
				baseCol[0] *= brightBoost
				baseCol[1] *= brightBoost
				baseCol[2] *= brightBoost
			}
			tm := render3d.DefaultToonMaterial()
			tm.BaseColorFactor = baseCol
			tm.BaseColorTexture = getTex(prim.Material)
			tm.RampTexture = animeRampTex
			tm.SpecularColor = [3]float32{0.20, 0.22, 0.26}
			tm.SpecularThreshold = 0.78
			tm.RimColor = [3]float32{0.34, 0.54, 0.78}
			tm.RimThreshold = 0.74
			tm.OutlineWidth = 0
			tm.OutlineClipSpace = false

			gmat, err := charPipe.NewMaterial(cx, dev, defaults, tm, fmt.Sprintf("mount.%s.mat.%d.%d", fileName, mi, pi))
			if err != nil {
				continue
			}
			out.parts = append(out.parts, mountSkinnedPart{mesh: gm, mat: gmat})
		}
	}
	if len(out.parts) == 0 {
		return nil
	}
	return out
}

// computeMountTransforms evaluates the animated world transform for a summoned mount
// (gallop bob/pitch for ground mounts, float & turn banking for hover mounts) and the
// rider's aligned root transform so character and saddle stay locked together.
func computeMountTransforms(
	mountID uint8,
	px, py, pz, yaw float32,
	bodyScale float32,
	speed, yawVel, elapsedSec float32,
) (mountMat, riderMat math3d.Mat4, spec mountVisualSpec, ok bool) {
	spec, ok = mountVisualSpecFor(mountID)
	if !ok {
		return math3d.Mat4Identity(), math3d.Mat4Identity(), spec, false
	}

	moveFactor := speed / 7.5
	if moveFactor > 1.25 {
		moveFactor = 1.25
	}
	if moveFactor < 0 {
		moveFactor = 0
	}

	var liftY, pitchX, bankZ float32
	if spec.hoverBaseY > 0 {
		liftY = spec.hoverBaseY + spec.hoverAmp*float32(math.Sin(float64(elapsedSec*spec.hoverFreq)))
		pitchX = 0.055 * moveFactor
		bankZ = -yawVel * 0.16
		if mountID == 4 {
			// Subtle floating sword hover sway even while stationary.
			bankZ += 0.035 * float32(math.Sin(float64(elapsedSec*1.8))) * (1 - moveFactor*0.5)
		}
	} else {
		phase := float64(elapsedSec * 9.5)
		liftY = float32(math.Abs(math.Sin(phase))) * spec.gallopBob * moveFactor
		pitchX = float32(math.Sin(phase)) * spec.gallopPitch * moveFactor
		bankZ = -yawVel * 0.09
	}
	if bankZ > 0.26 {
		bankZ = 0.26
	} else if bankZ < -0.26 {
		bankZ = -0.26
	}

	mountBase := math3d.Translate(math3d.Vec3{X: px, Y: py + liftY, Z: pz}).
		Mul(math3d.RotateY(yaw)).
		Mul(math3d.RotateZ(bankZ)).
		Mul(math3d.RotateX(pitchX))

	mountMat = mountBase.Mul(math3d.Scale(math3d.Vec3{X: spec.scale, Y: spec.scale, Z: spec.scale}))
	riderMat = mountBase.
		Mul(math3d.Translate(math3d.Vec3{Y: spec.seatY * spec.scale, Z: spec.seatZ * spec.scale})).
		Mul(math3d.Scale(math3d.Vec3{X: bodyScale, Y: bodyScale, Z: bodyScale}))
	return mountMat, riderMat, spec, true
}

func (r *toonRenderer) appendMountDraws(
	dev *gpu.Device,
	animState *peerAnimState,
	dt time.Duration,
	mountID uint8,
	mountMat math3d.Mat4,
	px, py, pz, yaw, camYaw, speed, yawVel, elapsedSec float32,
	airborne bool,
	spec mountVisualSpec,
) {
	if mountID < 1 || int(mountID) >= len(r.mountModels) || animState == nil || animState.mountAnim == nil || animState.mountPalette == nil {
		return
	}
	prop := r.mountModels[mountID]
	if !prop.valid() {
		return
	}

	joints := animState.mountAnim.Update(mountID, dt, mountMat, speed, yawVel, airborne, elapsedSec)
	if err := animState.mountPalette.Update(dev, joints); err != nil {
		return
	}
	for _, part := range prop.parts {
		r.charDraws = append(r.charDraws, toonchar.Draw{
			Mesh:        part.mesh,
			Material:    part.mat,
			SkinPalette: animState.mountPalette,
		})
	}
	if r.vfxOff || spec.auraKind == 0 {
		return
	}

	// Delicate feathered starlight dust motes orbiting beneath hovering mounts.
	orbitR := spec.shadowRadius * 0.68
	for k := range 5 {
		ang := float64(elapsedSec*2.0) + float64(k)*(2*math.Pi/5.0)
		mx := px + float32(math.Cos(ang))*orbitR
		mz := pz + float32(math.Sin(ang))*orbitR
		my := py + spec.hoverBaseY + 0.08 + 0.10*float32(math.Sin(ang*1.5+float64(k)))
		sc := float32(0.085 + 0.025*math.Sin(float64(elapsedSec*4.2)+float64(k)))
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:     r.vDiscMesh,
			Material: r.matGlowMote,
			Transform: math3d.Translate(math3d.Vec3{X: mx, Y: my, Z: mz}).
				Mul(math3d.RotateY(camYaw)).
				Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc})),
			Blend: toonchar.EnvAdditive,
		})
	}

	// Celestial Greatsword: orbiting emerald-cyan immortal sword-qi crystal shards around the blade!
	if spec.auraKind == 2 {
		for k := range 4 {
			ang := float64(elapsedSec*3.2) + float64(k)*(math.Pi/2.0)
			lx := float32(math.Cos(ang)) * 0.42
			ly := 0.14 + float32(math.Sin(ang))*0.24
			lz := -0.35 + float32(math.Sin(ang*0.5+float64(k)))*0.55
			mat := r.matCrystal
			if k%2 == 1 {
				mat = r.matHealFX
			}
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:     r.crystalMesh,
				Material: mat,
				Transform: mountMat.
					Mul(math3d.Translate(math3d.Vec3{X: lx, Y: ly, Z: lz})).
					Mul(math3d.RotateX(math.Pi / 2)).
					Mul(math3d.RotateY(elapsedSec * 4.0)).
					Mul(math3d.Scale(math3d.Vec3{X: 0.045, Y: 0.16, Z: 0.045})),
				Blend: toonchar.EnvOpaque,
			})
		}
	}
	_ = yaw
}
