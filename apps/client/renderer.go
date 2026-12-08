package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

var skyColor = core.RGB(0x88c5f7)

const (
	cameraFOV      = 0.92
	cameraNear     = 0.1
	cameraFar      = 160.0
	cameraDistance = 13.0
	cameraPitch    = 0.44
	cameraLift     = 1.45
)

type activeVFX struct {
	ev        protocol.CombatEvent
	startedAt time.Time
	duration  time.Duration
}

type classGPUAssets struct {
	bodyMesh   *render3d.GPUSkinnedMesh
	hairMesh   *render3d.GPUSkinnedMesh
	faceMesh   *render3d.GPUSkinnedMesh
	weaponMesh *render3d.GPUSkinnedMesh
	bodyMat    *render3d.GPUToonMaterial
	hairMat    *render3d.GPUToonMaterial
	faceMat    *render3d.GPUToonMaterial
	weaponMat  *render3d.GPUToonMaterial
}

type peerAnimState struct {
	animator *toonchar.Animator
	palette  *render3d.GPUSkinPalette
	prevX    float32
	prevZ    float32
	hasPrev  bool
}

type toonRenderer struct {
	cx       *core.Scope
	toon     *render3d.ToonRenderer
	charPipe *toonchar.Renderer
	skyPipe  *render3d.SkyboxPipeline
	skyGroup *gpu.BindGroup
	camera   *render3d.CameraBuffer
	defaults *render3d.MaterialDefaults

	rigBundle   *toonchar.RigBundle
	classAssets [3]classGPUAssets
	peerAnims   map[netplay.PeerID]*peerAnimState
	lastDrawAt  time.Time
	startTime   time.Time

	boxMesh       *render3d.GPUMesh
	boxOutline    *render3d.GPUMesh
	discMesh      *render3d.GPUMesh
	hillRingMesh  *render3d.GPUMesh
	overworldMesh *render3d.GPUMesh
	terrain       *world3d.Heightmap
	sphereMesh    *render3d.GPUMesh
	sphereOutline *render3d.GPUMesh

	lastViewProj math3d.Mat4
	hasViewProj  bool

	matFloor       *render3d.GPUToonMaterial
	matFloorInner  *render3d.GPUToonMaterial
	matFrostFloor   *render3d.GPUToonMaterial
	matFrostInner   *render3d.GPUToonMaterial
	matAstralFloor  *render3d.GPUToonMaterial
	matAstralInner  *render3d.GPUToonMaterial
	matTreeTrunk    *render3d.GPUToonMaterial
	matTreeCanopy   *render3d.GPUToonMaterial
	matFrostCanopy  *render3d.GPUToonMaterial
	matAstralCanopy *render3d.GPUToonMaterial
	matCrystal     *render3d.GPUToonMaterial
	matPillar      *render3d.GPUToonMaterial
	matBossP1      *render3d.GPUToonMaterial
	matBossP2      *render3d.GPUToonMaterial
	matBossCast    *render3d.GPUToonMaterial
	matBossExposed *render3d.GPUToonMaterial
	matAvoid       *render3d.GPUToonMaterial
	matStack       *render3d.GPUToonMaterial
	matShield      *render3d.GPUToonMaterial
	matShieldChar  *render3d.GPUToonMaterial
	matCurse       *render3d.GPUToonMaterial
	matHealFX      *render3d.GPUToonMaterial
	matArcaneFX    *render3d.GPUToonMaterial
	matGoldFX      *render3d.GPUToonMaterial

	draws     []render3d.ToonDraw
	charDraws []toonchar.Draw
	frames    int
}

func (r *toonRenderer) setup(cx *core.Scope, dev *gpu.Device) error {
	*r = toonRenderer{
		cx:        cx,
		peerAnims: make(map[netplay.PeerID]*peerAnimState),
		startTime: time.Now(),
	}

	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("camera buffer: %w", err)
	}
	defaults, err := render3d.NewMaterialDefaults(cx, dev, render3d.MaterialDefaultsOptions{Retained: true})
	if err != nil {
		return fmt.Errorf("material defaults: %w", err)
	}
	toon, err := render3d.NewToonRenderer(cx, dev, render3d.ToonRendererOptions{
		Label:           "aether.toon",
		CameraLayout:    cam.Layout(),
		DepthFormat:     gpu.FormatDepth24Plus,
		InitialCapacity: 128,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("toon renderer: %w", err)
	}
	charPipe, err := toonchar.NewRenderer(cx, dev, toonchar.RendererOptions{
		Label:           "aether.toonchar",
		CameraLayout:    cam.Layout(),
		DepthFormat:     gpu.FormatDepth24Plus,
		InitialCapacity: 64,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("toonchar renderer: %w", err)
	}

	// Stylized anime gradient skybox (vibrant azure zenith -> crisp sky horizon -> misty meadow ground).
	skyCM, err := render3d.GradientSkyCubemap(
		[3]float32{0.20, 0.52, 0.92},
		[3]float32{0.78, 0.93, 1.00},
		[3]float32{0.58, 0.76, 0.68},
		32,
	)
	if err != nil {
		return fmt.Errorf("gradient skybox: %w", err)
	}
	gpuSky, err := render3d.UploadCubemap(cx, dev, skyCM, render3d.CubemapUpload{Label: "aether.sky", Retained: true})
	if err != nil {
		return fmt.Errorf("upload skybox: %w", err)
	}
	skyPipe, err := render3d.NewSkyboxPipeline(cx, dev, render3d.SkyboxPipelineDesc{
		Label:       "aether.sky.pipe",
		DepthFormat: gpu.FormatDepth24Plus,
		Retained:    true,
	})
	if err != nil {
		return fmt.Errorf("skybox pipeline: %w", err)
	}
	skyGroup, err := skyPipe.BindCubemap(cx, gpuSky)
	if err != nil {
		return fmt.Errorf("skybox bind group: %w", err)
	}

	// Upload shared static environment & VFX meshes.
	rawBox := unitCubeMesh()
	smoothBox, err := render3d.SmoothOutlineNormals(rawBox)
	if err != nil {
		return fmt.Errorf("smooth cube normals: %w", err)
	}
	boxMesh, err := render3d.UploadMesh(cx, dev, rawBox, render3d.MeshUpload{Label: "aether.box", Retained: true})
	if err != nil {
		return fmt.Errorf("upload box: %w", err)
	}
	boxOutline, err := render3d.UploadMesh(cx, dev, smoothBox, render3d.MeshUpload{Label: "aether.box.outline", Retained: true})
	if err != nil {
		return fmt.Errorf("upload box outline: %w", err)
	}

	rawSphere := unitSphereMesh(14, 20)
	smoothSphere, err := render3d.SmoothOutlineNormals(rawSphere)
	if err != nil {
		return fmt.Errorf("smooth sphere normals: %w", err)
	}
	sphereMesh, err := render3d.UploadMesh(cx, dev, rawSphere, render3d.MeshUpload{Label: "aether.sphere", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sphere: %w", err)
	}
	sphereOutline, err := render3d.UploadMesh(cx, dev, smoothSphere, render3d.MeshUpload{Label: "aether.sphere.outline", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sphere outline: %w", err)
	}

	discMesh, err := render3d.UploadMesh(cx, dev, unitDiscMesh(36), render3d.MeshUpload{Label: "aether.disc", Retained: true})
	if err != nil {
		return fmt.Errorf("upload disc: %w", err)
	}
	hillRingMesh, err := render3d.UploadMesh(cx, dev, rollingHillRingMesh(sim.DefaultArenaRadius-0.3, sim.DefaultArenaRadius+16.0, 40), render3d.MeshUpload{Label: "aether.hills", Retained: true})
	if err != nil {
		return fmt.Errorf("upload hills: %w", err)
	}
	terrain := world.OverworldTerrain()
	tm := terrain.BuildMesh(0, 0, 0, 0)
	overworldMesh, err := render3d.UploadMesh(cx, dev, render3d.Mesh{
		Positions: tm.Positions,
		Normals:   tm.Normals,
		UVs:       tm.UVs,
		Indices:   tm.Indices,
	}, render3d.MeshUpload{Label: "aether.overworld", Retained: true})
	if err != nil {
		return fmt.Errorf("upload overworld terrain: %w", err)
	}

	// Shared stylized anime cel ramp and face SDF textures.
	animeRampTex, err := render3d.UploadTexture(cx, dev,
		toonchar.AnimeRampImage([3]float32{0.46, 0.44, 0.62}, [3]float32{0.94, 0.76, 0.72}),
		render3d.TextureUpload{Label: "aether.anime.ramp", SRGB: true, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("upload anime ramp: %w", err)
	}
	faceSDFTex, err := render3d.UploadTexture(cx, dev,
		toonchar.FaceSDFImage(),
		render3d.TextureUpload{Label: "aether.face.sdf", SRGB: false, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("upload face sdf: %w", err)
	}

	// Build 16-bone anime rig and skinned meshes for all 3 classes.
	rigBundle, err := toonchar.NewAnimeRig()
	if err != nil {
		return fmt.Errorf("anime rig: %w", err)
	}

	type classLook struct {
		name     string
		outfit   [3]float32
		hair     [3]float32
		weapon   [3]float32
		eyeColor [3]uint8
	}
	looks := [3]classLook{
		{
			name:     "vanguard",
			outfit:   [3]float32{0.26, 0.62, 0.94},
			hair:     [3]float32{0.84, 0.88, 0.95},
			weapon:   [3]float32{0.96, 0.82, 0.36},
			eyeColor: [3]uint8{62, 162, 245},
		},
		{
			name:     "cleric",
			outfit:   [3]float32{0.92, 0.96, 0.92},
			hair:     [3]float32{0.96, 0.84, 0.52},
			weapon:   [3]float32{0.34, 0.92, 0.62},
			eyeColor: [3]uint8{58, 196, 128},
		},
		{
			name:     "arcanist",
			outfit:   [3]float32{0.86, 0.40, 0.72},
			hair:     [3]float32{0.44, 0.32, 0.72},
			weapon:   [3]float32{0.95, 0.56, 0.88},
			eyeColor: [3]uint8{182, 92, 232},
		},
	}

	makeCharMat := func(label string, base [3]float32, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
		m.RampTexture = animeRampTex
		m.SpecularColor = [3]float32{0.38, 0.40, 0.46}
		m.SpecularThreshold = 0.68
		m.RimColor = [3]float32{0.62, 0.84, 1.0}
		m.RimThreshold = 0.68
		m.OutlineColor = [4]float32{0.10, 0.08, 0.16, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return charPipe.NewMaterial(cx, dev, defaults, m, label)
	}

	for cls := uint8(0); cls < 3; cls++ {
		look := looks[cls]
		meshes := toonchar.BuildCharacterMeshes(rigBundle, cls)
		var ca classGPUAssets
		if ca.bodyMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Body, render3d.MeshUpload{Label: look.name + ".body", Retained: true}); err != nil {
			return err
		}
		if ca.hairMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Hair, render3d.MeshUpload{Label: look.name + ".hair", Retained: true}); err != nil {
			return err
		}
		if ca.faceMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Face, render3d.MeshUpload{Label: look.name + ".face", Retained: true}); err != nil {
			return err
		}
		if ca.weaponMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Weapon, render3d.MeshUpload{Label: look.name + ".weapon", Retained: true}); err != nil {
			return err
		}
		if ca.bodyMat, err = makeCharMat(look.name+".body.mat", look.outfit, 0.0055); err != nil {
			return err
		}
		if ca.hairMat, err = makeCharMat(look.name+".hair.mat", look.hair, 0.0055); err != nil {
			return err
		}
		if ca.weaponMat, err = makeCharMat(look.name+".weapon.mat", look.weapon, 0.005); err != nil {
			return err
		}

		faceAlbedo, err := render3d.UploadTexture(cx, dev,
			toonchar.AnimeFaceAlbedoImage(look.eyeColor),
			render3d.TextureUpload{Label: look.name + ".face.albedo", SRGB: true, Retained: true},
		)
		if err != nil {
			return err
		}
		faceDef := render3d.DefaultToonMaterial()
		faceDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
		faceDef.BaseColorTexture = faceAlbedo
		faceDef.RampTexture = faceSDFTex
		faceDef.ShadowColor = [3]float32{0.76, 0.62, 0.66}
		faceDef.RimColor = [3]float32{0.55, 0.72, 0.90}
		faceDef.RimThreshold = 0.76
		faceDef.OutlineColor = [4]float32{0.18, 0.12, 0.16, 1}
		faceDef.OutlineWidth = 0.004
		faceDef.OutlineClipSpace = true
		if ca.faceMat, err = charPipe.NewMaterial(cx, dev, defaults, faceDef, look.name+".face.mat"); err != nil {
			return err
		}
		r.classAssets[cls] = ca
	}

	makeStaticMat := func(label string, base [3]float32, shadow [3]float32, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
		m.ShadowColor = shadow
		m.Bands = 3
		m.BandSmoothness = 0.04
		m.SpecularColor = [3]float32{0.35, 0.36, 0.42}
		m.SpecularThreshold = 0.65
		m.RimColor = [3]float32{0.58, 0.80, 0.98}
		m.RimThreshold = 0.70
		m.OutlineColor = [4]float32{0.08, 0.09, 0.16, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return toon.NewMaterial(cx, dev, defaults, m, label)
	}

	r.toon = toon
	r.charPipe = charPipe
	r.skyPipe = skyPipe
	r.skyGroup = skyGroup
	r.camera = cam
	r.defaults = defaults
	r.rigBundle = rigBundle
	r.boxMesh = boxMesh
	r.boxOutline = boxOutline
	r.sphereMesh = sphereMesh
	r.sphereOutline = sphereOutline
	r.discMesh = discMesh
	r.hillRingMesh = hillRingMesh
	r.overworldMesh = overworldMesh
	r.terrain = terrain

	if r.matFloor, err = makeStaticMat("floor", [3]float32{0.56, 0.81, 0.54}, [3]float32{0.36, 0.56, 0.46}, 0); err != nil {
		return err
	}
	if r.matFloorInner, err = makeStaticMat("floor.inner", [3]float32{0.85, 0.87, 0.82}, [3]float32{0.58, 0.62, 0.70}, 0); err != nil {
		return err
	}
	if r.matFrostFloor, err = makeStaticMat("floor.frost", [3]float32{0.78, 0.90, 0.98}, [3]float32{0.48, 0.64, 0.84}, 0); err != nil {
		return err
	}
	if r.matFrostInner, err = makeStaticMat("floor.frost.inner", [3]float32{0.88, 0.94, 1.00}, [3]float32{0.56, 0.70, 0.88}, 0); err != nil {
		return err
	}
	if r.matTreeTrunk, err = makeStaticMat("tree.trunk", [3]float32{0.52, 0.36, 0.24}, [3]float32{0.30, 0.20, 0.18}, 0.004); err != nil {
		return err
	}
	if r.matTreeCanopy, err = makeStaticMat("tree.canopy", [3]float32{0.38, 0.78, 0.46}, [3]float32{0.20, 0.50, 0.44}, 0.005); err != nil {
		return err
	}
	if r.matFrostCanopy, err = makeStaticMat("tree.frost.canopy", [3]float32{0.66, 0.88, 0.98}, [3]float32{0.38, 0.58, 0.78}, 0.005); err != nil {
		return err
	}
	if r.matCrystal, err = makeStaticMat("add.crystal", [3]float32{0.48, 0.90, 1.00}, [3]float32{0.22, 0.52, 0.82}, 0.008); err != nil {
		return err
	}
	if r.matPillar, err = makeStaticMat("pillar", [3]float32{0.90, 0.89, 0.84}, [3]float32{0.56, 0.60, 0.72}, 0.004); err != nil {
		return err
	}
	if r.matBossP1, err = makeStaticMat("boss.p1", [3]float32{0.78, 0.24, 0.30}, [3]float32{0.35, 0.14, 0.28}, 0.008); err != nil {
		return err
	}
	if r.matBossP2, err = makeStaticMat("boss.p2", [3]float32{0.58, 0.20, 0.78}, [3]float32{0.26, 0.10, 0.42}, 0.009); err != nil {
		return err
	}
	if r.matBossCast, err = makeStaticMat("boss.cast", [3]float32{0.96, 0.48, 0.18}, [3]float32{0.52, 0.20, 0.16}, 0.010); err != nil {
		return err
	}
	if r.matBossExposed, err = makeStaticMat("boss.exposed", [3]float32{0.98, 0.86, 0.42}, [3]float32{0.68, 0.52, 0.22}, 0.010); err != nil {
		return err
	}
	if r.matAvoid, err = makeStaticMat("telegraph.avoid", [3]float32{0.94, 0.22, 0.22}, [3]float32{0.78, 0.14, 0.16}, 0); err != nil {
		return err
	}
	if r.matStack, err = makeStaticMat("telegraph.stack", [3]float32{0.96, 0.82, 0.24}, [3]float32{0.76, 0.60, 0.16}, 0); err != nil {
		return err
	}
	if r.matShield, err = makeStaticMat("shield", [3]float32{0.42, 0.86, 1.0}, [3]float32{0.24, 0.52, 0.78}, 0.006); err != nil {
		return err
	}
	if r.matShieldChar, err = makeCharMat("shield.char", [3]float32{0.48, 0.88, 1.0}, 0.006); err != nil {
		return err
	}
	if r.matCurse, err = makeStaticMat("curse", [3]float32{0.68, 0.22, 0.92}, [3]float32{0.34, 0.10, 0.52}, 0.005); err != nil {
		return err
	}
	if r.matHealFX, err = makeStaticMat("fx.heal", [3]float32{0.34, 0.94, 0.62}, [3]float32{0.20, 0.64, 0.42}, 0); err != nil {
		return err
	}
	if r.matArcaneFX, err = makeStaticMat("fx.arcane", [3]float32{0.94, 0.46, 0.86}, [3]float32{0.58, 0.24, 0.62}, 0); err != nil {
		return err
	}
	if r.matGoldFX, err = makeStaticMat("fx.gold", [3]float32{0.98, 0.84, 0.34}, [3]float32{0.66, 0.50, 0.16}, 0); err != nil {
		return err
	}
	if r.matAstralFloor, err = makeStaticMat("astral.floor", [3]float32{0.82, 0.76, 0.64}, [3]float32{0.46, 0.40, 0.54}, 0); err != nil {
		return err
	}
	if r.matAstralInner, err = makeStaticMat("astral.inner", [3]float32{0.94, 0.86, 0.68}, [3]float32{0.60, 0.52, 0.44}, 0); err != nil {
		return err
	}
	if r.matAstralCanopy, err = makeStaticMat("astral.canopy", [3]float32{0.96, 0.78, 0.38}, [3]float32{0.62, 0.42, 0.24}, 0.005); err != nil {
		return err
	}
	return nil
}

func (r *toonRenderer) ready() bool {
	return r.toon != nil && r.toon.Valid() && r.charPipe != nil && r.charPipe.Valid()
}

func (r *toonRenderer) getPeerAnim(dev *gpu.Device, peer netplay.PeerID) (*peerAnimState, error) {
	if st, ok := r.peerAnims[peer]; ok && st.palette != nil && st.palette.Valid() {
		return st, nil
	}
	pal, err := render3d.NewGPUSkinPalette(r.cx, dev, render3d.SkinPaletteOptions{
		Label:    fmt.Sprintf("aether.skin.%d", peer),
		Retained: true,
	})
	if err != nil {
		return nil, err
	}
	st := &peerAnimState{
		animator: toonchar.NewAnimator(r.rigBundle),
		palette:  pal,
	}
	r.peerAnims[peer] = st
	return st, nil
}

func (r *toonRenderer) elementMaterial(elem uint8) *render3d.GPUToonMaterial {
	switch elem {
	case protocol.ElementPyro:
		return r.matBossCast
	case protocol.ElementCryo:
		return r.matCrystal
	case protocol.ElementElectro:
		return r.matCurse
	case protocol.ElementAnemo:
		return r.matHealFX
	default:
		return r.matShield
	}
}

func (r *toonRenderer) draw(frame *gpu.Frame, snap protocol.Snapshot, localPeer netplay.PeerID, allyTarget netplay.PeerID, camYaw, camPitch, camDist float32, chestMask, waypointMask uint16, vfx []activeVFX, now time.Time) error {
	if !r.ready() {
		return nil
	}
	dev := frame.Device()
	w, h := frame.Size()
	if w <= 0 || h <= 0 {
		return nil
	}

	dt := time.Second / 60
	if !r.lastDrawAt.IsZero() {
		if d := now.Sub(r.lastDrawAt); d > 0 && d < 100*time.Millisecond {
			dt = d
		}
	}
	r.lastDrawAt = now
	elapsedSec := float32(now.Sub(r.startTime).Seconds())

	focus := math3d.Vec3{Y: cameraLift}
	for _, p := range snap.Players {
		if p.PeerID == localPeer {
			focus = math3d.Vec3{X: p.X, Y: p.Y + cameraLift, Z: p.Z}
			break
		}
	}

	if camDist <= 0 {
		camDist = cameraDistance
	}
	if camPitch <= 0 {
		camPitch = cameraPitch
	}
	orbit := scene3d.NewOrbitController(focus, camDist)
	orbit.SetAngles(camYaw, camPitch)
	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, cameraFOV, float32(w)/float32(h), cameraNear, cameraFar)
	orbit.Apply(cam)
	r.lastViewProj = cam.ViewProj()
	r.hasViewProj = true
	r.camera.WriteCamera(cam)
	r.skyPipe.WriteCamera(cam)

	r.draws = r.draws[:0]
	r.charDraws = r.charDraws[:0]
	animT := float32(snap.Tick) / float32(sim.DefaultTickRate)

	// Stylized Mondstadt / Frostspire / Astral Citadel arena palettes.
	isFrost := snap.Zone == protocol.ZoneDungeon && snap.EncounterIndex == 1
	isAstral := snap.Zone == protocol.ZoneDungeon && snap.EncounterIndex == 2
	floorMat := r.matFloor
	innerMat := r.matFloorInner
	canopyMat := r.matTreeCanopy
	if isFrost {
		floorMat = r.matFrostFloor
		innerMat = r.matFrostInner
		canopyMat = r.matFrostCanopy
	} else if isAstral {
		floorMat = r.matAstralFloor
		innerMat = r.matAstralInner
		canopyMat = r.matAstralCanopy
	}

	arenaR := sim.DefaultArenaRadius
	if snap.Zone == protocol.ZoneHub {
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.overworldMesh,
				Material:  floorMat,
				Transform: math3d.Mat4Identity(),
			},
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  innerMat,
				Transform: math3d.Translate(math3d.Vec3{Y: 0.025}).Mul(math3d.Scale(math3d.Vec3{X: 13.5, Y: 1, Z: 13.5})),
			},
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: -16, Y: -0.35, Z: 40}).Mul(math3d.Scale(math3d.Vec3{X: 11.5, Y: 1, Z: 11.5})),
			},
		)
	} else {
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.hillRingMesh,
				Material:  floorMat,
				Transform: math3d.Mat4Identity(),
			},
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  floorMat,
				Transform: math3d.Scale(math3d.Vec3{X: arenaR, Y: 1, Z: arenaR}),
			},
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  innerMat,
				Transform: math3d.Translate(math3d.Vec3{Y: 0.015}).Mul(math3d.Scale(math3d.Vec3{X: arenaR * 0.62, Y: 1, Z: arenaR * 0.62})),
			},
		)
	}
	const pillarCount = 8
	for i := range pillarCount {
		ang := float64(i) * (2 * math.Pi / pillarCount)
		px := float32(math.Cos(ang)) * (arenaR - 3.6)
		pz := float32(math.Sin(ang)) * (arenaR - 3.6)
		py := float32(0)
		if snap.Zone == protocol.ZoneHub {
			py = world.GroundHeight(r.terrain, px, pz)
		}
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:        r.boxMesh,
			OutlineMesh: r.boxOutline,
			Material:    r.matPillar,
			Transform:   math3d.Translate(math3d.Vec3{X: px, Y: py + 1.9, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 3.8, Z: 1.0})),
		})
	}
	treeCount := 6
	if snap.Zone == protocol.ZoneHub {
		treeCount = 16
	}
	for i := range treeCount {
		ang := float64(i)*(2*math.Pi/float64(treeCount)) + 0.42
		dist := arenaR + 3.8
		if snap.Zone == protocol.ZoneHub && i >= 6 {
			dist = 30.0 + float32((i%4)*11)
		}
		tx := float32(math.Cos(ang)) * dist
		tz := float32(math.Sin(ang)) * dist
		ty := float32(0)
		if snap.Zone == protocol.ZoneHub {
			ty = world.GroundHeight(r.terrain, tx, tz)
		}
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    r.matTreeTrunk,
				Transform:   math3d.Translate(math3d.Vec3{X: tx, Y: ty + 1.8, Z: tz}).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: 3.6, Z: 0.75})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    canopyMat,
				Transform:   math3d.Translate(math3d.Vec3{X: tx, Y: ty + 4.5, Z: tz}).Mul(math3d.Scale(math3d.Vec3{X: 2.3, Y: 1.9, Z: 2.3})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    canopyMat,
				Transform:   math3d.Translate(math3d.Vec3{X: tx + 1.1, Y: ty + 3.9, Z: tz - 0.7}).Mul(math3d.Scale(math3d.Vec3{X: 1.5, Y: 1.3, Z: 1.5})),
			},
		)
	}

	// Boss floor telegraph: red Avoid circle (Solar Nova) or gold Stack circle (Aether Convergence).
	if snap.Boss.TelegraphRadius > 0 && snap.Boss.TelegraphKind != protocol.TelegraphNone {
		teleMat := r.matAvoid
		if snap.Boss.TelegraphKind == protocol.TelegraphStack {
			teleMat = r.matStack
		}
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  teleMat,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.04, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: snap.Boss.TelegraphRadius, Y: 1, Z: snap.Boss.TelegraphRadius})),
			},
		)
		innerR := snap.Boss.TelegraphRadius * (0.15 + 0.85*snap.Boss.TelegraphProgress)
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.06, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: innerR, Y: 1, Z: innerR})),
			},
		)
	}

	// Sanctuary Hub: render both northern wing portals (Aether Spire center, Frostspire Sanctum east).
	if snap.Zone == protocol.ZoneHub {
		pulse := 1.0 + 0.08*float32(math.Sin(float64(elapsedSec*4.2)))
		drawPortal := func(px, pz float32, coreMat, archMat *render3d.GPUToonMaterial) {
			portalBase := math3d.Translate(math3d.Vec3{X: px, Z: pz})
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:      r.discMesh,
					Material:  coreMat,
					Transform: portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 0.04})).Mul(math3d.Scale(math3d.Vec3{X: sim.HubPortalRadius * pulse, Y: 1, Z: sim.HubPortalRadius * pulse})),
				},
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matPillar,
					Transform:   portalBase.Mul(math3d.Translate(math3d.Vec3{X: -2.0, Y: 2.3})).Mul(math3d.Scale(math3d.Vec3{X: 0.8, Y: 4.6, Z: 0.8})),
				},
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matPillar,
					Transform:   portalBase.Mul(math3d.Translate(math3d.Vec3{X: 2.0, Y: 2.3})).Mul(math3d.Scale(math3d.Vec3{X: 0.8, Y: 4.6, Z: 0.8})),
				},
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    archMat,
					Transform:   portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 4.8})).Mul(math3d.Scale(math3d.Vec3{X: 5.0, Y: 0.6, Z: 0.95})),
				},
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    coreMat,
					Transform:   portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 2.4 + 0.18*float32(math.Sin(float64(elapsedSec*3.0)))})).Mul(math3d.RotateY(elapsedSec * 1.4)).Mul(math3d.Scale(math3d.Vec3{X: 1.1 * pulse, Y: 1.6 * pulse, Z: 0.45})),
				},
			)
		}
		drawPortal(sim.HubPortalX, sim.HubPortalZ, r.matShield, r.matGoldFX)
		drawPortal(sim.FrostPortalX, sim.FrostPortalZ, r.matCrystal, r.matShield)
		drawPortal(sim.AstralPortalX, sim.AstralPortalZ, r.matGoldFX, r.matArcaneFX)

		// Sanctuary Hub landmarks & stylized NPC stands (Forgemaster west, Quest Keeper east).
		r.draws = append(r.draws,
			// Forgemaster anvil pedestal
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX, Y: 0.03, Z: sim.HubForgeNPCZ}).Mul(math3d.Scale(math3d.Vec3{X: 1.6, Y: 1, Z: 1.6})),
			},
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    r.matBossCast,
				Transform:   math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX - 1.1, Y: 0.55, Z: sim.HubForgeNPCZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.85, Y: 1.1, Z: 0.65})),
			},
			// Quest Keeper emerald obelisk
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: sim.HubQuestNPCX, Y: 0.03, Z: sim.HubQuestNPCZ}).Mul(math3d.Scale(math3d.Vec3{X: 1.6, Y: 1, Z: 1.6})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    r.matHealFX,
				Transform:   math3d.Translate(math3d.Vec3{X: sim.HubQuestNPCX + 1.1, Y: 1.8 + 0.15*float32(math.Sin(float64(elapsedSec*2.5))), Z: sim.HubQuestNPCZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.45, Y: 0.65, Z: 0.45})),
			},
		)

		// Render the 3 Overworld Teleport Waypoints (azure when unlocked, slate when locked).
		for i, wp := range world.Waypoints {
			wy := world.GroundHeight(r.terrain, wp.X, wp.Z)
			unlocked := waypointMask&(1<<uint(i)) != 0
			orbMat := r.matPillar
			if unlocked {
				orbMat = r.matShield
			}
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matPillar,
					Transform:   math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + 1.3, Z: wp.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.55, Y: 2.6, Z: 0.55})),
				},
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    orbMat,
					Transform:   math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + 3.0 + 0.16*float32(math.Sin(float64(elapsedSec*3.0+float32(i)))), Z: wp.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.65, Z: 0.42})),
				},
			)
		}

		// Render the 6 Overworld Treasure Chests (radiant gold when unopened, dim wood when looted).
		for i, ch := range world.Chests {
			cy := world.GroundHeight(r.terrain, ch.X, ch.Z)
			opened := chestMask&(1<<uint(i)) != 0
			chestMat := r.matGoldFX
			if opened {
				chestMat = r.matTreeTrunk
			}
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    chestMat,
					Transform:   math3d.Translate(math3d.Vec3{X: ch.X, Y: cy + 0.42, Z: ch.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 0.72, Z: 0.75})),
				},
			)
		}

		// Render all 4 living Sanctuary Town NPCs with spring-bone physics.
		for i, npc := range world.TownNPCs {
			animSt, err := r.getPeerAnim(dev, netplay.PeerID(900001+i))
			if err != nil {
				continue
			}
			ny := world.GroundHeight(r.terrain, npc.X, npc.Z)
			worldMat := math3d.Translate(math3d.Vec3{X: npc.X, Y: ny, Z: npc.Z}).Mul(math3d.RotateY(npc.Yaw))
			joints, headFwd, headRight := animSt.animator.Evaluate(toonchar.AnimState{
				Time: elapsedSec,
			}, worldMat, dt)
			if err := animSt.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
				continue
			}
			ca := r.classAssets[npc.ClassIdx%3]
			r.charDraws = append(r.charDraws,
				toonchar.Draw{Mesh: ca.bodyMesh, Material: ca.bodyMat, SkinPalette: animSt.palette},
				toonchar.Draw{Mesh: ca.hairMesh, Material: ca.hairMat, SkinPalette: animSt.palette},
				toonchar.Draw{Mesh: ca.weaponMesh, Material: ca.weaponMat, SkinPalette: animSt.palette},
				toonchar.Draw{
					Mesh:        ca.faceMesh,
					Material:    ca.faceMat,
					SkinPalette: animSt.palette,
					FaceSDF:     true,
					FaceSoft:    0.06,
					HeadForward: headFwd,
					HeadRight:   headRight,
				},
			)
		}
	} else if snap.Boss.HP > 0 {
		bossMat := r.matBossP1
		if isFrost {
			bossMat = r.matCrystal
		} else if isAstral {
			bossMat = r.matGoldFX
		}
		if snap.Boss.Phase >= 2 {
			bossMat = r.matBossP2
		}
		if snap.Boss.CastName != "" {
			bossMat = r.matBossCast
		}
		if snap.Boss.Flags&protocol.BossFlagExposed != 0 {
			bossMat = r.matBossExposed
		}
		bob := float32(math.Sin(float64(animT*2.8))) * 0.14
		bossBase := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y, Z: snap.Boss.Z}).Mul(math3d.RotateY(snap.Boss.Yaw))
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matAvoid,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 0.03, Z: snap.Boss.Z}).Mul(math3d.Scale(math3d.Vec3{X: 2.3, Y: 1, Z: 2.3})),
			},
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    bossMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 1.65 + bob})).Mul(math3d.Scale(math3d.Vec3{X: 2.1, Y: 2.6, Z: 1.5})),
			},
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    r.matGoldFX,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{X: -1.4, Y: 2.55 + bob})).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: 0.75, Z: 0.9})),
			},
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    r.matGoldFX,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{X: 1.4, Y: 2.55 + bob})).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: 0.75, Z: 0.9})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    bossMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 3.55 + bob*1.5})).Mul(math3d.Scale(math3d.Vec3{X: 0.85, Y: 0.85, Z: 0.85})),
			},
		)
		// Shield ring around Boss while Frost Crystals remain active.
		if snap.Boss.Flags&protocol.BossFlagShielded != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matCrystal,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 0.05, Z: snap.Boss.Z}).Mul(math3d.Scale(math3d.Vec3{X: 3.0, Y: 1, Z: 3.0})),
			})
		}
	}

	// Encounter adds (e.g. Frostspire Frost Crystals targetable via Tab).
	var localTargetID uint32 = sim.BossEntityID
	for _, p := range snap.Players {
		if p.PeerID == localPeer && p.TargetID != 0 {
			localTargetID = p.TargetID
			break
		}
	}
	for _, add := range snap.Adds {
		elemMat := r.elementMaterial(add.Element)
		switch add.Kind {
		case 1:
			bounce := float32(math.Abs(math.Sin(float64(elapsedSec*4.2 + float32(add.EntityID))))) * 0.45
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    elemMat,
				Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.55 + bounce, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.78, Y: 0.62, Z: 0.78})),
			})
		case 2:
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matBossP1,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 1.15, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 1.6, Z: 0.8})),
				},
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    elemMat,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 2.25, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.45, Y: 0.45, Z: 0.45})),
				},
			)
		case 3:
			hover := add.Y + 1.25 + 0.18*float32(math.Sin(float64(elapsedSec*3.6+float32(add.EntityID))))
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    r.matBossP2,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: hover, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.72, Y: 0.95, Z: 0.72})),
				},
				render3d.ToonDraw{
					Mesh:      r.discMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.06, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.25, Y: 1, Z: 1.25})),
				},
			)
		case 4:
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matBossP2,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 1.55, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.6, Y: 2.3, Z: 1.2})),
				},
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    r.matGoldFX,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 3.05, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.65, Y: 0.65, Z: 0.65})),
				},
			)
		default:
			hover := add.Y + 1.4 + 0.18*float32(math.Sin(float64(elapsedSec*3.4+float32(add.EntityID))))
			cMat := math3d.Translate(math3d.Vec3{X: add.X, Y: hover, Z: add.Z}).Mul(math3d.RotateY(elapsedSec * 1.5)).Mul(math3d.RotateZ(0.35))
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matCrystal,
					Transform:   cMat.Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 1.9, Z: 0.95})),
				},
			)
		}
		if localTargetID == add.EntityID {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.05, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.55, Y: 1, Z: 1.55})),
			})
		}
	}

	// Skinned anime party members (human + AI companions) with SpringBones hair/cape and Face SDF shading.
	for _, p := range snap.Players {
		animState, err := r.getPeerAnim(dev, p.PeerID)
		if err != nil {
			return err
		}

		speed := float32(0)
		if animState.hasPrev && dt.Seconds() > 0 {
			dist := float32(math.Hypot(float64(p.X-animState.prevX), float64(p.Z-animState.prevZ)))
			speed = dist / float32(dt.Seconds())
		}
		animState.prevX, animState.prevZ, animState.hasPrev = p.X, p.Z, true

		worldMat := math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}).Mul(math3d.RotateY(p.Yaw))
		joints, headFwd, headRight := animState.animator.Evaluate(toonchar.AnimState{
			Speed:   speed,
			Casting: p.CastingSlot > 0,
			Down:    p.Flags&protocol.PlayerFlagDown != 0,
			Time:    elapsedSec,
		}, worldMat, dt)
		if err := animState.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
			return err
		}

		ca := r.classAssets[int(p.Class)%len(r.classAssets)]
		bodyMat := ca.bodyMat
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			bodyMat = r.matShieldChar
		}

		r.charDraws = append(r.charDraws,
			toonchar.Draw{Mesh: ca.bodyMesh, Material: bodyMat, SkinPalette: animState.palette},
			toonchar.Draw{Mesh: ca.hairMesh, Material: ca.hairMat, SkinPalette: animState.palette},
			toonchar.Draw{Mesh: ca.weaponMesh, Material: ca.weaponMat, SkinPalette: animState.palette},
			toonchar.Draw{
				Mesh:        ca.faceMesh,
				Material:    ca.faceMat,
				SkinPalette: animState.palette,
				FaceSDF:     true,
				FaceSoft:    0.06,
				HeadForward: headFwd,
				HeadRight:   headRight,
			},
		)

		if p.Flags&protocol.PlayerFlagGliding != 0 {
			wingBase := worldMat.Mul(math3d.Translate(math3d.Vec3{Y: 1.55, Z: -0.35}))
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matGoldFX,
					Transform:   wingBase.Mul(math3d.Translate(math3d.Vec3{X: -0.95, Y: 0.12})).Mul(math3d.RotateZ(0.22)).Mul(math3d.RotateY(-0.22)).Mul(math3d.Scale(math3d.Vec3{X: 1.65, Y: 0.08, Z: 0.65})),
				},
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matGoldFX,
					Transform:   wingBase.Mul(math3d.Translate(math3d.Vec3{X: 0.95, Y: 0.12})).Mul(math3d.RotateZ(-0.22)).Mul(math3d.RotateY(0.22)).Mul(math3d.Scale(math3d.Vec3{X: 1.65, Y: 0.08, Z: 0.65})),
				},
			)
		}

		// Ground target/shield/curse indicators rendered via static ToonRenderer.
		if allyTarget != 0 && p.PeerID == allyTarget {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.035, Z: p.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1, Z: 1.15})),
			})
		}
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.03, Z: p.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 1, Z: 1.0})),
			})
		}
		if p.Flags&protocol.PlayerFlagCursed != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    r.matCurse,
				Transform:   math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 2.35 + 0.10*float32(math.Sin(float64(animT*8))), Z: p.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.24, Y: 0.24, Z: 0.24})),
			})
		}
	}

	// Short-lived 3D combat VFX (projectiles, heal pillars, interrupt bursts, taunt rings).
	for _, fx := range vfx {
		u := float32(now.Sub(fx.startedAt).Seconds() / fx.duration.Seconds())
		if u < 0 || u > 1 {
			continue
		}
		switch fx.ev.Kind {
		case protocol.EventCastHit:
			px := fx.ev.FromX + (fx.ev.ToX-fx.ev.FromX)*u
			pz := fx.ev.FromZ + (fx.ev.ToZ-fx.ev.FromZ)*u
			py := 1.2 + float32(math.Sin(float64(u)*math.Pi))*0.9
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.sphereMesh,
				Material:  r.matArcaneFX,
				Transform: math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 0.34, Y: 0.34, Z: 0.34})),
			})
			// Impact spark burst on the final third of the cast flight.
			if u > 0.65 {
				su := (u - 0.65) / 0.35
				for k := range 4 {
					ang := float64(k)*(math.Pi*0.5) + float64(fx.ev.ID)
					sx := fx.ev.ToX + float32(math.Cos(ang))*su*1.6
					sz := fx.ev.ToZ + float32(math.Sin(ang))*su*1.6
					sy := 1.4 + su*0.8
					sc := 0.22 * (1.0 - su*0.6)
					r.draws = append(r.draws, render3d.ToonDraw{
						Mesh:      r.sphereMesh,
						Material:  r.matGoldFX,
						Transform: math3d.Translate(math3d.Vec3{X: sx, Y: sy, Z: sz}).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc})),
					})
				}
			}
		case protocol.EventHeal, protocol.EventDispel:
			scaleR := 0.8 + 0.7*u
			height := 2.8 * (1.0 - 0.5*u)
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.boxMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: height * 0.5, Z: fx.ev.ToZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.35 * scaleR, Y: height, Z: 0.35 * scaleR})),
			})
		case protocol.EventInterrupt, protocol.EventPhaseChange:
			burst := 0.6 + 1.8*u
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.sphereMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 2.6, Z: fx.ev.ToZ}).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst, Z: burst})),
			})
		case protocol.EventTaunt:
			rad := 1.0 + 3.2*u
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.FromX, Y: 0.08, Z: fx.ev.FromZ}).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: 1, Z: rad})),
			})
		case protocol.EventReaction, protocol.EventCritHit:
			burst := 0.8 + 2.2*u
			mat := r.matGoldFX
			if fx.ev.Kind == protocol.EventReaction {
				mat = r.matArcaneFX
			}
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.sphereMesh,
				Material:  mat,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.8, Z: fx.ev.ToZ}).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst * 0.65, Z: burst})),
			})
		case protocol.EventLootDrop:
			height := 4.0 * (1.0 - 0.35*u)
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.boxMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: height * 0.5, Z: fx.ev.ToZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.55, Y: height, Z: 0.55})),
			})
		}
	}

	light := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: math3d.Vec3{X: -0.45, Y: -0.82, Z: -0.35}.Norm(),
			Color:     math3d.Vec3{X: 1.0, Y: 0.97, Z: 0.92},
			Intensity: 1.05,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.26, Y: 0.32, Z: 0.45},
			Intensity: 1.0,
		},
	}

	r.toon.Begin()
	r.charPipe.Begin()

	pass := frame.BeginRenderPass(gpu.RenderPassDesc{Label: "aether.toon.pass"})
	pass.ClearColor(skyColor)
	pass.ClearDepth(1)

	if err := r.toon.Draw(dev, pass, r.camera.BindGroup(), light, r.draws...); err != nil {
		pass.End()
		return err
	}
	if err := r.charPipe.Draw(dev, pass, r.camera.BindGroup(), light, r.charDraws...); err != nil {
		pass.End()
		return err
	}
	// Draw anime gradient skybox last at depth 1.0 using CompareLessEqual.
	r.skyPipe.Draw(pass, r.skyGroup)

	pass.End()
	frame.Submit()
	r.frames++
	return nil
}

func unitCubeMesh() render3d.Mesh {
	var m render3d.Mesh
	faces := []struct{ n, u, v math3d.Vec3 }{
		{n: math3d.Vec3{X: 1}, u: math3d.Vec3{Z: -1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{X: -1}, u: math3d.Vec3{Z: 1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{Y: 1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Z: -1}},
		{n: math3d.Vec3{Y: -1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Z: 1}},
		{n: math3d.Vec3{Z: 1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{Z: -1}, u: math3d.Vec3{X: -1}, v: math3d.Vec3{Y: 1}},
	}
	for _, f := range faces {
		base := uint32(len(m.Positions))
		for _, c := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			p := f.n.Add(f.u.Scale(c[0])).Add(f.v.Scale(c[1])).Scale(0.5)
			m.Positions = append(m.Positions, p)
			m.Normals = append(m.Normals, f.n)
			m.UVs = append(m.UVs, math3d.Vec2{X: (c[0] + 1) / 2, Y: (1 - c[1]) / 2})
		}
		m.Indices = append(m.Indices, base, base+1, base+2, base, base+2, base+3)
	}
	return m
}

func unitSphereMesh(stacks, slices int) render3d.Mesh {
	var m render3d.Mesh
	for iy := 0; iy <= stacks; iy++ {
		v := float32(iy) / float32(stacks)
		theta := float64(v) * math.Pi
		sinT, cosT := math.Sin(theta), math.Cos(theta)
		for ix := 0; ix <= slices; ix++ {
			u := float32(ix) / float32(slices)
			phi := float64(u) * 2 * math.Pi
			sinP, cosP := math.Sin(phi), math.Cos(phi)
			n := math3d.Vec3{
				X: float32(sinT * cosP),
				Y: float32(cosT),
				Z: float32(sinT * sinP),
			}
			m.Positions = append(m.Positions, n)
			m.Normals = append(m.Normals, n)
			m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: v})
		}
	}
	stride := uint32(slices + 1)
	for iy := uint32(0); iy < uint32(stacks); iy++ {
		for ix := uint32(0); ix < uint32(slices); ix++ {
			a := iy*stride + ix
			b := a + stride
			c := b + 1
			d := a + 1
			m.Indices = append(m.Indices, a, c, b, a, d, c)
		}
	}
	return m
}

func unitDiscMesh(segments int) render3d.Mesh {
	up := math3d.Vec3Up()
	m := render3d.Mesh{
		Positions: []math3d.Vec3{{}},
		Normals:   []math3d.Vec3{up},
		UVs:       []math3d.Vec2{{X: 0.5, Y: 0.5}},
	}
	for i := 0; i <= segments; i++ {
		ang := float64(i) * (2 * math.Pi / float64(segments))
		x := float32(math.Cos(ang))
		z := float32(math.Sin(ang))
		m.Positions = append(m.Positions, math3d.Vec3{X: x, Z: z})
		m.Normals = append(m.Normals, up)
		m.UVs = append(m.UVs, math3d.Vec2{X: 0.5 + x*0.5, Y: 0.5 + z*0.5})
	}
	for i := uint32(1); i <= uint32(segments); i++ {
		m.Indices = append(m.Indices, 0, i+1, i)
	}
	return m
}

// rollingHillRingMesh builds a stylized gently undulating hillside ring framing
// the flat sanctuary plaza so the horizon feels like an open meadow/snow valley.
func rollingHillRingMesh(innerR, outerR float32, segments int) render3d.Mesh {
	var m render3d.Mesh
	const rings = 4
	for r := 0; r <= rings; r++ {
		rf := float32(r) / float32(rings)
		rad := innerR + (outerR-innerR)*rf
		for s := 0; s <= segments; s++ {
			sf := float32(s) / float32(segments)
			ang := float64(sf) * 2 * math.Pi
			x := float32(math.Cos(ang)) * rad
			z := float32(math.Sin(ang)) * rad
			// Smooth hills rising gently beyond the arena rim.
			hill := float32(math.Sin(ang*3.0)*1.3+math.Cos(ang*5.0+0.6)*0.7) + 1.8
			y := rf * rf * hill
			m.Positions = append(m.Positions, math3d.Vec3{X: x, Y: y, Z: z})
			m.UVs = append(m.UVs, math3d.Vec2{X: sf * 4, Y: rf})
		}
	}
	stride := uint32(segments + 1)
	for r := uint32(0); r < uint32(rings); r++ {
		for s := uint32(0); s < uint32(segments); s++ {
			a := r*stride + s
			b := a + stride
			c := b + 1
			d := a + 1
			m.Indices = append(m.Indices, a, d, c, a, c, b)
		}
	}
	_ = m.GenerateNormals(true, 0)
	return m
}
