package main

import (
	"embed"
	"fmt"
	"image"
	"image/draw"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

//go:embed assets/models/mounts/*.glb
var embeddedMountsFS embed.FS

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
	auraKind     uint8 // 0=none, 1=arcane, 2=crystal, 3=gold
	brightBoost  float32
}

// mountVisualSpecs indexes per-mount 3D calibration by progression.MountID (1..5).
var mountVisualSpecs = [6]mountVisualSpec{
	{},
	{ // 1: Royal Armored Charger (圣殿战驹)
		fileName:     "mount_steed.glb",
		scale:        1.04,
		gallopBob:    0.075,
		gallopPitch:  0.060,
		seatY:        0.47,
		seatZ:        -0.14,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.24,
		brightBoost:  1.35,
	},
	{ // 2: Frostmane Alpha Wolf (极寒霜狼)
		fileName:     "mount_wolf.glb",
		scale:        1.06,
		gallopBob:    0.065,
		gallopPitch:  0.055,
		seatY:        0.32,
		seatZ:        0.10,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.22,
		brightBoost:  1.45,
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
		brightBoost:  1.0,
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
		brightBoost:  1.15,
	},
	{ // 5: Astral Phoenix (天穹星鸾)
		fileName:     "mount_phoenix.glb",
		scale:        1.06,
		hoverBaseY:   0.72,
		hoverAmp:     0.10,
		hoverFreq:    2.1,
		seatY:        -0.27,
		seatZ:        0.30,
		pose:         toonchar.MountPoseStraddle,
		shadowRadius: 1.38,
		auraKind:     3,
		brightBoost:  1.08,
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
	envPipe *toonchar.EnvRenderer,
	defaults *render3d.MaterialDefaults,
	envRampTex *render3d.GPUTexture,
) {
	for id := uint8(1); id <= uint8(len(progression.MountCatalog)); id++ {
		spec, ok := mountVisualSpecFor(id)
		if !ok {
			continue
		}
		r.mountModels[id] = loadMountPropGPU(cx, dev, envPipe, defaults, envRampTex, spec.fileName, spec.brightBoost)
	}
}

func loadMountPropGPU(
	cx *core.Scope,
	dev *gpu.Device,
	envPipe *toonchar.EnvRenderer,
	defaults *render3d.MaterialDefaults,
	envRampTex *render3d.GPUTexture,
	fileName string,
	brightBoost float32,
) *worldPropGPU {
	raw, err := embeddedMountsFS.ReadFile("assets/models/mounts/" + fileName)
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
		b := dec.Bounds()
		rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), dec, b.Min, draw.Src)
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
				Label:    fmt.Sprintf("mount.%s.m%d.p%d", fileName, mi, pi),
				Retained: true,
			})
			if err != nil {
				continue
			}
			baseCol := [4]float32{1, 1, 1, 1}
			alphaCut := float32(0)
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				mat := doc.Materials[prim.Material]
				bf := mat.BaseColorFactor
				if bf.X > 0 || bf.Y > 0 || bf.Z > 0 || bf.W > 0 {
					baseCol = [4]float32{bf.X, bf.Y, bf.Z, bf.W}
				}
				if mat.AlphaMode == "MASK" || mat.AlphaMode == "BLEND" {
					alphaCut = 0.38
				}
			}
			if brightBoost > 0 {
				baseCol[0] *= brightBoost
				baseCol[1] *= brightBoost
				baseCol[2] *= brightBoost
			}
			em, err := envPipe.NewMaterial(cx, dev, defaults, toonchar.EnvMaterialDesc{
				BaseColor:    baseCol,
				BaseTexture:  getTex(prim.Material),
				RampTexture:  envRampTex,
				ShadowColor:  [3]float32{0.66, 0.70, 0.84},
				RimColor:     [3]float32{0.52, 0.72, 0.94},
				RimPower:     2.8,
				SpecStrength: 0.28,
				FogStrength:  0.60,
				AlphaCutoff:  alphaCut,
			}, fmt.Sprintf("mount.%s.mat.%d.%d", fileName, mi, pi))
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
		pitchX = 0.045 * moveFactor
		bankZ = -yawVel * 0.14
	} else {
		// Rhythmic gallop bounce & pitch on ground steeds/wolves.
		phase := float64(elapsedSec * 9.5)
		liftY = float32(math.Abs(math.Sin(phase))) * spec.gallopBob * moveFactor
		pitchX = float32(math.Sin(phase)) * spec.gallopPitch * moveFactor
		bankZ = -yawVel * 0.08
	}
	if bankZ > 0.24 {
		bankZ = 0.24
	} else if bankZ < -0.24 {
		bankZ = -0.24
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

func (r *toonRenderer) appendMountDraws(mountID uint8, mountMat math3d.Mat4, px, py, pz, camYaw, elapsedSec float32, spec mountVisualSpec) {
	if mountID < 1 || int(mountID) >= len(r.mountModels) {
		return
	}
	prop := r.mountModels[mountID]
	if !prop.valid() {
		return
	}
	for _, part := range prop.parts {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      part.mesh,
			Material:  part.mat,
			Transform: mountMat,
			Blend:     toonchar.EnvOpaque,
		})
		r.shadowCasters = append(r.shadowCasters, shadowCaster{
			mesh:      part.mesh,
			transform: mountMat,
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
}
