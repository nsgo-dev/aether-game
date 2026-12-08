package main

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/particles"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

var skyColor = core.RGB(0x5da9e9)

const (
	cameraFOV      = 0.88
	cameraNear     = 0.15
	cameraFar      = 190.0
	cameraDistance = 12.2
	cameraPitch    = 0.36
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
	trail    *render3d.Trail
	prevX    float32
	prevY    float32
	prevZ    float32
	hasPrev  bool
}

type toonRenderer struct {
	cx        *core.Scope
	toon      *render3d.ToonRenderer
	charPipe  *toonchar.Renderer
	skyPipe   *render3d.SkyboxPipeline
	skyGroup  *gpu.BindGroup
	trailPipe *render3d.TrailRenderer
	postStack *render3d.PostStack3D
	camera    *render3d.CameraBuffer
	defaults  *render3d.MaterialDefaults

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

	// Sculpted architecture, foliage, prop, Boss & VFX meshes.
	columnMesh     *render3d.GPUMesh
	columnOutline  *render3d.GPUMesh
	archMesh       *render3d.GPUMesh
	archOutline    *render3d.GPUMesh
	torusMesh      *render3d.GPUMesh
	crystalMesh    *render3d.GPUMesh
	crystalOutline *render3d.GPUMesh
	trunkMesh      *render3d.GPUMesh
	trunkOutline   *render3d.GPUMesh
	canopyMesh     *render3d.GPUMesh
	canopyOutline  *render3d.GPUMesh
	cottageMesh    *render3d.GPUMesh
	cottageOutline *render3d.GPUMesh
	roofMesh       *render3d.GPUMesh
	roofOutline    *render3d.GPUMesh
	windmillMesh   *render3d.GPUMesh
	windmillOut    *render3d.GPUMesh
	sailMesh       *render3d.GPUMesh
	fountainMesh   *render3d.GPUMesh
	fountainOut    *render3d.GPUMesh
	chestMesh      *render3d.GPUMesh
	chestOutline   *render3d.GPUMesh
	gliderMesh     *render3d.GPUMesh
	gliderOutline  *render3d.GPUMesh
	grassTuftMesh  *render3d.GPUMesh
	coneMesh       *render3d.GPUMesh
	coneOutline    *render3d.GPUMesh
	bossMesh       *render3d.GPUMesh
	bossOutline    *render3d.GPUMesh
	bossFrostMesh  *render3d.GPUMesh
	bossFrostOut   *render3d.GPUMesh
	bossAstralMesh *render3d.GPUMesh
	bossAstralOut  *render3d.GPUMesh
	slimeMesh      *render3d.GPUMesh
	slimeOutline   *render3d.GPUMesh
	slashMesh      *render3d.GPUMesh

	lastViewProj math3d.Mat4
	hasViewProj  bool

	matFloor       *render3d.GPUToonMaterial
	matFloorInner  *render3d.GPUToonMaterial
	matFrostFloor  *render3d.GPUToonMaterial
	matFrostInner  *render3d.GPUToonMaterial
	matAstralFloor *render3d.GPUToonMaterial
	matAstralInner *render3d.GPUToonMaterial
	matWater       *render3d.GPUToonMaterial
	matShadowDisc  *render3d.GPUToonMaterial
	matGrassTuft   *render3d.GPUToonMaterial
	matTimberWall  *render3d.GPUToonMaterial
	matRoofTile    *render3d.GPUToonMaterial
	matSailCloth   *render3d.GPUToonMaterial
	matTreeTrunk   *render3d.GPUToonMaterial
	matTreeCanopy  *render3d.GPUToonMaterial
	matFrostCanopy *render3d.GPUToonMaterial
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

	// Offscreen PostStack3D providing subtle SSAO crevice grounding and soft anime Bloom.
	colorFmt := dev.SurfaceFormat()
	if colorFmt == gpu.FormatUndefined {
		colorFmt = gpu.FormatRGBA8Unorm
	}
	depthFmt := gpu.FormatDepth32Float
	ssaoCfg := render3d.DefaultSSAOConfig()
	ssaoCfg.Radius = 0.72
	ssaoCfg.Intensity = 0.65
	ssaoCfg.Power = 1.15
	ssaoCfg.HalfRes = true
	bloomCfg := render3d.BloomConfig{
		Threshold:  0.88,
		SoftKnee:   0.32,
		Intensity:  0.22,
		Radius:     1.35,
		BlurPasses: 2,
		HalfRes:    true,
	}
	postStack, err := render3d.NewPostStack3D(cx, dev, render3d.PostStack3DOptions{
		Label:        "aether.post3d",
		Width:        256,
		Height:       256,
		ColorFormat:  colorFmt,
		DepthFormat:  depthFmt,
		OutputFormat: colorFmt,
		Retained:     true,
		EnableSSAO:   true,
		SSAO:         ssaoCfg,
		EnableBloom:  true,
		Bloom:        bloomCfg,
	})
	if err != nil {
		return fmt.Errorf("post3d stack: %w", err)
	}

	toon, err := render3d.NewToonRenderer(cx, dev, render3d.ToonRendererOptions{
		Label:           "aether.toon",
		CameraLayout:    cam.Layout(),
		ColorFormat:     postStack.ColorFormat(),
		DepthFormat:     postStack.DepthFormat(),
		InitialCapacity: 256,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("toon renderer: %w", err)
	}
	charPipe, err := toonchar.NewRenderer(cx, dev, toonchar.RendererOptions{
		Label:           "aether.toonchar",
		CameraLayout:    cam.Layout(),
		ColorFormat:     postStack.ColorFormat(),
		DepthFormat:     postStack.DepthFormat(),
		InitialCapacity: 96,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("toonchar renderer: %w", err)
	}
	trailPipe, err := render3d.NewTrailRenderer(cx, dev, cam.Layout(), defaults, render3d.TrailRendererOptions{
		Label:       "aether.trails",
		ColorFormat: postStack.ColorFormat(),
		DepthFormat: postStack.DepthFormat(),
		BlendMode:   render3d.TrailBlendAdditive,
		Capacity:    1024,
		Retained:    true,
	})
	if err != nil {
		return fmt.Errorf("trail renderer: %w", err)
	}

	// Stylized anime skybox + cached painterly procedural textures.
	sunToSky := math3d.Vec3{X: 0.46, Y: 0.72, Z: 0.52}.Norm()
	texSet, err := cachedProceduralTextures(sunToSky)
	if err != nil {
		return fmt.Errorf("procedural textures: %w", err)
	}
	gpuSky, err := render3d.UploadCubemap(cx, dev, texSet.sky, render3d.CubemapUpload{Label: "aether.sky", Retained: true})
	if err != nil {
		return fmt.Errorf("upload skybox: %w", err)
	}
	skyPipe, err := render3d.NewSkyboxPipeline(cx, dev, render3d.SkyboxPipelineDesc{
		Label:       "aether.sky.pipe",
		ColorFormat: postStack.ColorFormat(),
		DepthFormat: postStack.DepthFormat(),
		Retained:    true,
	})
	if err != nil {
		return fmt.Errorf("skybox pipeline: %w", err)
	}
	skyGroup, err := skyPipe.BindCubemap(cx, gpuSky)
	if err != nil {
		return fmt.Errorf("skybox bind group: %w", err)
	}

	uploadPair := func(label string, m render3d.Mesh) (*render3d.GPUMesh, *render3d.GPUMesh, error) {
		smooth, err := render3d.SmoothOutlineNormals(m)
		if err != nil {
			return nil, nil, fmt.Errorf("smooth %s: %w", label, err)
		}
		mainM, err := render3d.UploadMesh(cx, dev, m, render3d.MeshUpload{Label: label, Retained: true})
		if err != nil {
			return nil, nil, fmt.Errorf("upload %s: %w", label, err)
		}
		outM, err := render3d.UploadMesh(cx, dev, smooth, render3d.MeshUpload{Label: label + ".out", Retained: true})
		if err != nil {
			return nil, nil, fmt.Errorf("upload %s outline: %w", label, err)
		}
		return mainM, outM, nil
	}

	var (
		boxMesh, boxOutline       *render3d.GPUMesh
		sphereMesh, sphereOutline *render3d.GPUMesh
	)
	if boxMesh, boxOutline, err = uploadPair("aether.box", unitCubeMesh()); err != nil {
		return err
	}
	if sphereMesh, sphereOutline, err = uploadPair("aether.sphere", unitSphereMesh(14, 20)); err != nil {
		return err
	}
	if r.columnMesh, r.columnOutline, err = uploadPair("aether.column", sculptedColumnMesh()); err != nil {
		return err
	}
	if r.archMesh, r.archOutline, err = uploadPair("aether.arch", sculptedPortalArchMesh()); err != nil {
		return err
	}
	if r.crystalMesh, r.crystalOutline, err = uploadPair("aether.crystal", crystalObeliskMesh()); err != nil {
		return err
	}
	if r.trunkMesh, r.trunkOutline, err = uploadPair("aether.trunk", sculptedTreeTrunkMesh()); err != nil {
		return err
	}
	uploadGLBPair := func(label, file string) (*render3d.GPUMesh, *render3d.GPUMesh, error) {
		m, err := loadEmbeddedGLBMesh(file)
		if err != nil {
			return nil, nil, err
		}
		return uploadPair(label, m)
	}
	if r.canopyMesh, r.canopyOutline, err = uploadGLBPair("aether.canopy.glb", "tree_canopy.glb"); err != nil {
		return err
	}
	if r.cottageMesh, r.cottageOutline, err = uploadPair("aether.cottage", cottageBodyMesh()); err != nil {
		return err
	}
	if r.roofMesh, r.roofOutline, err = uploadPair("aether.roof", cottageRoofMesh()); err != nil {
		return err
	}
	if r.windmillMesh, r.windmillOut, err = uploadPair("aether.windmill", windmillTowerMesh()); err != nil {
		return err
	}
	if r.fountainMesh, r.fountainOut, err = uploadPair("aether.fountain", fountainMesh()); err != nil {
		return err
	}
	if r.chestMesh, r.chestOutline, err = uploadPair("aether.chest", chestMesh()); err != nil {
		return err
	}
	if r.gliderMesh, r.gliderOutline, err = uploadGLBPair("aether.glider.glb", "glider.glb"); err != nil {
		return err
	}
	if r.coneMesh, r.coneOutline, err = uploadPair("aether.cone", frustumMesh(0.55, 0.02, 1.0, 10, 1)); err != nil {
		return err
	}
	if r.bossMesh, r.bossOutline, err = uploadGLBPair("aether.boss.colossus.glb", "boss_colossus.glb"); err != nil {
		return err
	}
	if r.bossFrostMesh, r.bossFrostOut, err = uploadGLBPair("aether.boss.frost.glb", "boss_frost.glb"); err != nil {
		return err
	}
	if r.bossAstralMesh, r.bossAstralOut, err = uploadGLBPair("aether.boss.astral.glb", "boss_astral.glb"); err != nil {
		return err
	}
	if r.slimeMesh, r.slimeOutline, err = uploadGLBPair("aether.slime.glb", "slime.glb"); err != nil {
		return err
	}

	if r.torusMesh, err = render3d.UploadMesh(cx, dev, torusMesh(1.0, 0.12, 24, 10), render3d.MeshUpload{Label: "aether.torus", Retained: true}); err != nil {
		return err
	}
	if r.sailMesh, err = render3d.UploadMesh(cx, dev, windmillSailMesh(), render3d.MeshUpload{Label: "aether.sails", Retained: true}); err != nil {
		return err
	}
	if r.grassTuftMesh, err = render3d.UploadMesh(cx, dev, grassTuftMesh(), render3d.MeshUpload{Label: "aether.tuft", Retained: true}); err != nil {
		return err
	}
	if r.slashMesh, err = render3d.UploadMesh(cx, dev, slashCrescentMesh(), render3d.MeshUpload{Label: "aether.slash", Retained: true}); err != nil {
		return err
	}

	discMesh, err := render3d.UploadMesh(cx, dev, unitDiscMesh(40), render3d.MeshUpload{Label: "aether.disc", Retained: true})
	if err != nil {
		return fmt.Errorf("upload disc: %w", err)
	}
	hillRingMesh, err := render3d.UploadMesh(cx, dev, rollingHillRingMesh(sim.DefaultArenaRadius-0.3, sim.DefaultArenaRadius+18.0, 48), render3d.MeshUpload{Label: "aether.hills", Retained: true})
	if err != nil {
		return fmt.Errorf("upload hills: %w", err)
	}
	terrain := world.OverworldTerrain()
	tm := terrain.BuildMesh(0, 0, 0, 0)
	// Tile meadow grass UVs across the 160m world so painterly blades stay crisp.
	tiledUVs := make([]math3d.Vec2, len(tm.UVs))
	for i, uv := range tm.UVs {
		tiledUVs[i] = math3d.Vec2{X: uv.X * 16.0, Y: uv.Y * 16.0}
	}
	overworldMesh, err := render3d.UploadMesh(cx, dev, render3d.Mesh{
		Positions: tm.Positions,
		Normals:   tm.Normals,
		UVs:       tiledUVs,
		Indices:   tm.Indices,
	}, render3d.MeshUpload{Label: "aether.overworld", Retained: true})
	if err != nil {
		return fmt.Errorf("upload overworld terrain: %w", err)
	}

	// Upload cached painterly procedural sRGB textures.
	uploadSRGB := func(label string, img image.Image) (*render3d.GPUTexture, error) {
		return render3d.UploadTexture(cx, dev, img, render3d.TextureUpload{Label: label, SRGB: true, Retained: true})
	}
	texGrass, err := uploadSRGB("tex.grass", texSet.grass)
	if err != nil {
		return err
	}
	texPlaza, err := uploadSRGB("tex.plaza", texSet.plaza)
	if err != nil {
		return err
	}
	texFrost, err := uploadSRGB("tex.frost", texSet.frost)
	if err != nil {
		return err
	}
	texAstral, err := uploadSRGB("tex.astral", texSet.astral)
	if err != nil {
		return err
	}
	texMasonry, err := uploadSRGB("tex.masonry", texSet.masonry)
	if err != nil {
		return err
	}
	texTimber, err := uploadSRGB("tex.timber", texSet.timber)
	if err != nil {
		return err
	}
	texRoof, err := uploadSRGB("tex.roof", texSet.roof)
	if err != nil {
		return err
	}
	texBark, err := uploadSRGB("tex.bark", texSet.bark)
	if err != nil {
		return err
	}
	texLeafGreen, err := uploadSRGB("tex.leaf.green", texSet.leafGreen)
	if err != nil {
		return err
	}
	texLeafFrost, err := uploadSRGB("tex.leaf.frost", texSet.leafFrost)
	if err != nil {
		return err
	}
	texLeafAstral, err := uploadSRGB("tex.leaf.astral", texSet.leafAstral)
	if err != nil {
		return err
	}
	texLake, err := uploadSRGB("tex.water", texSet.water)
	if err != nil {
		return err
	}
	texAvoid, err := uploadSRGB("tex.tele.avoid", texSet.avoid)
	if err != nil {
		return err
	}
	texStack, err := uploadSRGB("tex.tele.stack", texSet.stack)
	if err != nil {
		return err
	}
	texShadow, err := uploadSRGB("tex.shadow", texSet.shadow)
	if err != nil {
		return err
	}

	// Shared stylized anime cel ramp and face SDF textures.
	animeRampTex, err := render3d.UploadTexture(cx, dev,
		toonchar.AnimeRampImage([3]float32{0.44, 0.42, 0.62}, [3]float32{0.92, 0.72, 0.68}),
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

	// Build 16-bone sculpted anime rig and textured skinned meshes for all 3 classes.
	rigBundle, err := toonchar.NewAnimeRig()
	if err != nil {
		return fmt.Errorf("anime rig: %w", err)
	}

	type classLook struct {
		name     string
		hairRGB  [3]uint8
		weapon   [3]float32
		eyeColor [3]uint8
	}
	looks := [3]classLook{
		{
			name:     "vanguard",
			hairRGB:  [3]uint8{222, 230, 244},
			weapon:   [3]float32{0.78, 0.62, 0.22},
			eyeColor: [3]uint8{58, 152, 240},
		},
		{
			name:     "cleric",
			hairRGB:  [3]uint8{242, 206, 128},
			weapon:   [3]float32{0.20, 0.76, 0.48},
			eyeColor: [3]uint8{54, 188, 122},
		},
		{
			name:     "arcanist",
			hairRGB:  [3]uint8{116, 82, 184},
			weapon:   [3]float32{0.82, 0.42, 0.74},
			eyeColor: [3]uint8{176, 88, 228},
		},
	}

	makeCharMat := func(label string, base [3]float32, tex *render3d.GPUTexture, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
		m.BaseColorTexture = tex
		m.RampTexture = animeRampTex
		m.SpecularColor = [3]float32{0.18, 0.20, 0.24}
		m.SpecularThreshold = 0.76
		m.RimColor = [3]float32{0.28, 0.46, 0.68}
		m.RimThreshold = 0.74
		m.OutlineColor = [4]float32{0.08, 0.06, 0.14, 1}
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
		outfitTex, err := uploadSRGB(look.name+".outfit.tex", toonchar.AnimeOutfitAlbedoImage(cls))
		if err != nil {
			return err
		}
		hairTex, err := uploadSRGB(look.name+".hair.tex", toonchar.AnimeHairAlbedoImage(look.hairRGB))
		if err != nil {
			return err
		}
		if ca.bodyMat, err = makeCharMat(look.name+".body.mat", [3]float32{1, 1, 1}, outfitTex, 0.0045); err != nil {
			return err
		}
		if ca.hairMat, err = makeCharMat(look.name+".hair.mat", [3]float32{1, 1, 1}, hairTex, 0.0045); err != nil {
			return err
		}
		if ca.weaponMat, err = makeCharMat(look.name+".weapon.mat", look.weapon, nil, 0.0040); err != nil {
			return err
		}

		faceAlbedo, err := uploadSRGB(look.name+".face.albedo", toonchar.AnimeFaceAlbedoImage(look.eyeColor))
		if err != nil {
			return err
		}
		faceDef := render3d.DefaultToonMaterial()
		faceDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
		faceDef.BaseColorTexture = faceAlbedo
		faceDef.RampTexture = faceSDFTex
		faceDef.ShadowColor = [3]float32{0.68, 0.56, 0.62}
		faceDef.RimColor = [3]float32{0.24, 0.36, 0.52}
		faceDef.RimThreshold = 0.80
		faceDef.OutlineColor = [4]float32{0.14, 0.10, 0.14, 1}
		faceDef.OutlineWidth = 0.0032
		faceDef.OutlineClipSpace = true
		if ca.faceMat, err = charPipe.NewMaterial(cx, dev, defaults, faceDef, look.name+".face.mat"); err != nil {
			return err
		}
		r.classAssets[cls] = ca
	}

	// Matte painterly material helper (ZERO specular/rim blowout on floors, walls, terrain).
	makeTexturedMat := func(label string, tex *render3d.GPUTexture, tint, shadow [3]float32, spec, rim float32, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{tint[0], tint[1], tint[2], 1}
		m.BaseColorTexture = tex
		m.ShadowColor = shadow
		m.Bands = 3
		m.BandSmoothness = 0.06
		m.SpecularColor = [3]float32{spec, spec, spec * 1.05}
		m.SpecularThreshold = 0.74
		m.RimColor = [3]float32{rim * 0.7, rim * 0.9, rim}
		m.RimThreshold = 0.74
		m.OutlineColor = [4]float32{0.08, 0.10, 0.16, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return toon.NewMaterial(cx, dev, defaults, m, label)
	}

	r.toon = toon
	r.charPipe = charPipe
	r.skyPipe = skyPipe
	r.skyGroup = skyGroup
	r.trailPipe = trailPipe
	r.postStack = postStack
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

	// Environment & Architecture materials (calibrated linear values -> lush painterly Genshin look).
	if r.matFloor, err = makeTexturedMat("floor.meadow", texGrass, [3]float32{1, 1, 1}, [3]float32{0.34, 0.48, 0.46}, 0, 0, 0); err != nil {
		return err
	}
	if r.matFloorInner, err = makeTexturedMat("floor.plaza", texPlaza, [3]float32{0.94, 0.92, 0.88}, [3]float32{0.44, 0.48, 0.60}, 0, 0, 0); err != nil {
		return err
	}
	if r.matFrostFloor, err = makeTexturedMat("floor.frost", texFrost, [3]float32{0.90, 0.94, 0.98}, [3]float32{0.36, 0.48, 0.68}, 0.08, 0, 0); err != nil {
		return err
	}
	if r.matFrostInner, err = makeTexturedMat("floor.frost.inner", texFrost, [3]float32{0.96, 0.98, 1.0}, [3]float32{0.42, 0.56, 0.76}, 0.10, 0, 0); err != nil {
		return err
	}
	if r.matAstralFloor, err = makeTexturedMat("floor.astral", texAstral, [3]float32{0.92, 0.90, 0.96}, [3]float32{0.32, 0.28, 0.48}, 0.12, 0, 0); err != nil {
		return err
	}
	if r.matAstralInner, err = makeTexturedMat("floor.astral.inner", texAstral, [3]float32{1, 1, 1}, [3]float32{0.40, 0.34, 0.54}, 0.14, 0, 0); err != nil {
		return err
	}
	if r.matWater, err = makeTexturedMat("water.lake", texLake, [3]float32{1, 1, 1}, [3]float32{0.36, 0.54, 0.72}, 0.22, 0.12, 0); err != nil {
		return err
	}
	if r.matShadowDisc, err = makeTexturedMat("shadow.contact", texShadow, [3]float32{0.72, 0.76, 0.82}, [3]float32{0.62, 0.66, 0.74}, 0, 0, 0); err != nil {
		return err
	}
	if r.matGrassTuft, err = makeTexturedMat("grass.tuft", texGrass, [3]float32{0.94, 1.0, 0.86}, [3]float32{0.36, 0.52, 0.40}, 0, 0, 0); err != nil {
		return err
	}
	if r.matTimberWall, err = makeTexturedMat("cottage.timber", texTimber, [3]float32{0.96, 0.94, 0.90}, [3]float32{0.44, 0.44, 0.56}, 0, 0, 0.003); err != nil {
		return err
	}
	if r.matRoofTile, err = makeTexturedMat("cottage.roof", texRoof, [3]float32{0.96, 0.92, 0.88}, [3]float32{0.42, 0.30, 0.38}, 0.06, 0, 0.003); err != nil {
		return err
	}
	if r.matSailCloth, err = makeTexturedMat("windmill.sail", nil, [3]float32{0.78, 0.72, 0.58}, [3]float32{0.46, 0.44, 0.52}, 0, 0, 0.0025); err != nil {
		return err
	}
	if r.matTreeTrunk, err = makeTexturedMat("tree.trunk", texBark, [3]float32{1, 1, 1}, [3]float32{0.34, 0.28, 0.32}, 0, 0, 0.003); err != nil {
		return err
	}
	if r.matTreeCanopy, err = makeTexturedMat("tree.canopy", texLeafGreen, [3]float32{1, 1, 1}, [3]float32{0.32, 0.46, 0.44}, 0, 0.08, 0.0035); err != nil {
		return err
	}
	if r.matFrostCanopy, err = makeTexturedMat("tree.frost", texLeafFrost, [3]float32{1, 1, 1}, [3]float32{0.34, 0.48, 0.68}, 0, 0.10, 0.0035); err != nil {
		return err
	}
	if r.matAstralCanopy, err = makeTexturedMat("tree.astral", texLeafAstral, [3]float32{1, 1, 1}, [3]float32{0.48, 0.34, 0.26}, 0, 0.10, 0.0035); err != nil {
		return err
	}
	if r.matPillar, err = makeTexturedMat("stone.masonry", texMasonry, [3]float32{0.94, 0.92, 0.88}, [3]float32{0.44, 0.48, 0.60}, 0, 0, 0.003); err != nil {
		return err
	}

	// Boss, Crystal, Elemental, and Combat VFX materials (rich saturated linear colors).
	if r.matCrystal, err = makeTexturedMat("add.crystal", nil, [3]float32{0.16, 0.68, 0.92}, [3]float32{0.14, 0.36, 0.68}, 0.28, 0.36, 0.005); err != nil {
		return err
	}
	if r.matBossP1, err = makeTexturedMat("boss.p1", nil, [3]float32{0.58, 0.12, 0.18}, [3]float32{0.26, 0.08, 0.22}, 0.24, 0.30, 0.006); err != nil {
		return err
	}
	if r.matBossP2, err = makeTexturedMat("boss.p2", nil, [3]float32{0.38, 0.12, 0.62}, [3]float32{0.18, 0.08, 0.36}, 0.26, 0.34, 0.006); err != nil {
		return err
	}
	if r.matBossCast, err = makeTexturedMat("boss.cast", nil, [3]float32{0.86, 0.30, 0.08}, [3]float32{0.42, 0.14, 0.12}, 0.26, 0.34, 0.0065); err != nil {
		return err
	}
	if r.matBossExposed, err = makeTexturedMat("boss.exposed", nil, [3]float32{0.86, 0.66, 0.18}, [3]float32{0.52, 0.36, 0.12}, 0.26, 0.32, 0.0065); err != nil {
		return err
	}
	if r.matAvoid, err = makeTexturedMat("telegraph.avoid", texAvoid, [3]float32{1, 1, 1}, [3]float32{0.80, 0.26, 0.26}, 0, 0, 0); err != nil {
		return err
	}
	if r.matStack, err = makeTexturedMat("telegraph.stack", texStack, [3]float32{1, 1, 1}, [3]float32{0.80, 0.64, 0.24}, 0, 0, 0); err != nil {
		return err
	}
	if r.matShield, err = makeTexturedMat("shield", nil, [3]float32{0.18, 0.62, 0.90}, [3]float32{0.14, 0.36, 0.64}, 0.24, 0.34, 0.0045); err != nil {
		return err
	}
	if r.matShieldChar, err = makeCharMat("shield.char", [3]float32{0.32, 0.72, 0.96}, nil, 0.005); err != nil {
		return err
	}
	if r.matCurse, err = makeTexturedMat("curse", nil, [3]float32{0.48, 0.12, 0.74}, [3]float32{0.24, 0.08, 0.42}, 0.22, 0.30, 0.004); err != nil {
		return err
	}
	if r.matHealFX, err = makeTexturedMat("fx.heal", nil, [3]float32{0.16, 0.74, 0.44}, [3]float32{0.14, 0.48, 0.32}, 0.22, 0.28, 0); err != nil {
		return err
	}
	if r.matArcaneFX, err = makeTexturedMat("fx.arcane", nil, [3]float32{0.78, 0.26, 0.72}, [3]float32{0.42, 0.16, 0.48}, 0.26, 0.32, 0); err != nil {
		return err
	}
	if r.matGoldFX, err = makeTexturedMat("fx.gold", nil, [3]float32{0.88, 0.66, 0.16}, [3]float32{0.52, 0.36, 0.12}, 0.28, 0.32, 0.003); err != nil {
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
	tr := render3d.NewTrail(render3d.TrailConfig{
		MaxPoints:   28,
		Lifetime:    380 * time.Millisecond,
		MinDistance: 0.18,
		Width:       0.42,
		WidthCurve: particles.Curve{
			{T: 0, Value: 1.0},
			{T: 1, Value: 0.05},
		},
		ColorGradient: particles.ColorCurve{
			{T: 0, Color: core.RGBA(0x7dd3fc, 0.90)},
			{T: 0.5, Color: core.RGBA(0x38bdf8, 0.55)},
			{T: 1, Color: core.RGBA(0xfcd34d, 0.0)},
		},
	})
	st := &peerAnimState{
		animator: toonchar.NewAnimator(r.rigBundle),
		palette:  pal,
		trail:    tr,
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

func (r *toonRenderer) addShadow(x, y, z, radius float32) {
	// Grounding is handled by PostStack3D's real-time SSAO crevice pass; keep
	// floor decals clean without opaque dark circles.
	_, _, _, _ = x, y, z, radius
}

func (r *toonRenderer) draw(frame *gpu.Frame, snap protocol.Snapshot, localPeer netplay.PeerID, allyTarget netplay.PeerID, camYaw, camPitch, camDist float32, chestMask, waypointMask uint16, vfx []activeVFX, now time.Time, lobbyPreview bool) error {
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

	if lobbyPreview {
		// Heroic close-up turntable framing: hero positioned clearly on the right of the glass Lobby card.
		focus = math3d.Vec3{X: -0.95, Y: 1.15, Z: 0.0}
		camDist = 4.6
		camPitch = 0.16
		camYaw = 0.25
	} else {
		if camDist <= 0 {
			camDist = cameraDistance
		}
		if camPitch <= 0 {
			camPitch = cameraPitch
		}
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
	r.trailPipe.Reset()
	animT := float32(snap.Tick) / float32(sim.DefaultTickRate)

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
				Transform: math3d.Translate(math3d.Vec3{Y: 0.02}).Mul(math3d.Scale(math3d.Vec3{X: 14.5, Y: 1, Z: 14.5})),
			},
			// Shimmering Emerald Lake surface in the southern valley basin.
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matWater,
				Transform: math3d.Translate(math3d.Vec3{X: -16, Y: -0.32, Z: 40}).Mul(math3d.Scale(math3d.Vec3{X: 12.2, Y: 1, Z: 12.2})),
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
				Transform: math3d.Translate(math3d.Vec3{Y: 0.018}).Mul(math3d.Scale(math3d.Vec3{X: arenaR * 0.72, Y: 1, Z: arenaR * 0.72})),
			},
		)
	}

	// Offset columns by +22.5° so NO column EVER blocks the camera-to-player-to-boss/portal sightline!
	const pillarCount = 8
	for i := range pillarCount {
		ang := (float64(i) + 0.5) * (2 * math.Pi / pillarCount)
		px := float32(math.Cos(ang)) * (arenaR - 2.6)
		pz := float32(math.Sin(ang)) * (arenaR - 2.6)
		py := float32(0)
		if snap.Zone == protocol.ZoneHub {
			py = world.GroundHeight(r.terrain, px, pz)
		}
		r.addShadow(px, py, pz, 1.05)
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:        r.columnMesh,
			OutlineMesh: r.columnOutline,
			Material:    r.matPillar,
			Transform:   math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}),
		})
	}

	// Sculpted painterly trees framing the arena and rolling across Windrise Plains.
	treeCount := 10
	if snap.Zone == protocol.ZoneHub {
		treeCount = 26
	}
	for i := range treeCount {
		ang := float64(i)*(2*math.Pi/float64(treeCount)) + 0.31
		dist := arenaR + 3.2 + float32(i%3)*2.4
		if snap.Zone == protocol.ZoneHub && i >= 10 {
			dist = 27.0 + float32(i%5)*9.5
		}
		tx := float32(math.Cos(ang)) * dist
		tz := float32(math.Sin(ang)) * dist
		if snap.Zone == protocol.ZoneHub && math.Hypot(float64(tx+16), float64(tz-40)) < 13.5 {
			continue // keep Emerald Lake open
		}
		ty := float32(0)
		if snap.Zone == protocol.ZoneHub {
			ty = world.GroundHeight(r.terrain, tx, tz)
		}
		sc := float32(0.88 + 0.34*math.Mod(float64(i)*0.37, 1.0))
		rotY := float32(i) * 1.15
		baseXf := math3d.Translate(math3d.Vec3{X: tx, Y: ty, Z: tz}).Mul(math3d.RotateY(rotY)).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc}))
		r.addShadow(tx, ty, tz, 1.9*sc)
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:        r.trunkMesh,
				OutlineMesh: r.trunkOutline,
				Material:    r.matTreeTrunk,
				Transform:   baseXf,
			},
			render3d.ToonDraw{
				Mesh:        r.canopyMesh,
				OutlineMesh: r.canopyOutline,
				Material:    canopyMat,
				Transform:   baseXf,
			},
		)
	}

	// Windrise Plains Sanctuary Town: Mondstadt cottages, rotating Windmill, fountain, meadow grass tufts.
	if snap.Zone == protocol.ZoneHub {
		// Swaying anime meadow grass tufts scattered outside the stone plaza.
		sway := float32(math.Sin(float64(elapsedSec*2.4))) * 0.08
		for i := range 48 {
			ang := float64(i) * 2.39996 // golden angle spiral
			rad := 15.8 + float32(math.Sqrt(float64(i)))*5.2
			gx := float32(math.Cos(ang)) * rad
			gz := float32(math.Sin(ang)) * rad
			if math.Hypot(float64(gx+16), float64(gz-40)) < 12.8 {
				continue
			}
			gy := world.GroundHeight(r.terrain, gx, gz)
			gsc := float32(0.85 + 0.45*math.Mod(float64(i)*0.29, 1.0))
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.grassTuftMesh,
				Material:  r.matGrassTuft,
				Transform: math3d.Translate(math3d.Vec3{X: gx, Y: gy, Z: gz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.RotateZ(sway)).Mul(math3d.Scale(math3d.Vec3{X: gsc, Y: gsc, Z: gsc})),
			})
		}

		// Four Mondstadt half-timbered town cottages encircling Sanctuary Plaza.
		cottages := [][4]float32{
			{-19.5, -15.0, 0.55, 1.0},
			{19.5, -15.0, -0.55, 1.0},
			{-20.5, 11.5, 1.15, 0.95},
			{20.5, 11.5, -1.15, 0.95},
		}
		for _, c := range cottages {
			cy := world.GroundHeight(r.terrain, c[0], c[1])
			xf := math3d.Translate(math3d.Vec3{X: c[0], Y: cy, Z: c[1]}).Mul(math3d.RotateY(c[2])).Mul(math3d.Scale(math3d.Vec3{X: c[3], Y: c[3], Z: c[3]}))
			r.draws = append(r.draws,
				render3d.ToonDraw{Mesh: r.cottageMesh, OutlineMesh: r.cottageOutline, Material: r.matTimberWall, Transform: xf},
				render3d.ToonDraw{Mesh: r.roofMesh, OutlineMesh: r.roofOutline, Material: r.matRoofTile, Transform: xf},
			)
		}

		// Iconic Mondstadt Windmill on the NW ridge overlooking Sanctuary Plaza.
		wmX, wmZ := float32(-26.0), float32(-30.0)
		wmY := world.GroundHeight(r.terrain, wmX, wmZ)
		wmBase := math3d.Translate(math3d.Vec3{X: wmX, Y: wmY, Z: wmZ}).Mul(math3d.RotateY(0.55))
		r.draws = append(r.draws,
			render3d.ToonDraw{Mesh: r.windmillMesh, OutlineMesh: r.windmillOut, Material: r.matPillar, Transform: wmBase},
			render3d.ToonDraw{
				Mesh:        r.coneMesh,
				OutlineMesh: r.coneOutline,
				Material:    r.matRoofTile,
				Transform:   wmBase.Mul(math3d.Translate(math3d.Vec3{Y: 11.5})).Mul(math3d.Scale(math3d.Vec3{X: 4.6, Y: 3.8, Z: 4.6})),
			},
			render3d.ToonDraw{
				Mesh:      r.sailMesh,
				Material:  r.matSailCloth,
				Transform: wmBase.Mul(math3d.Translate(math3d.Vec3{Y: 9.8, Z: 2.35})).Mul(math3d.RotateZ(elapsedSec * 0.45)),
			},
		)

		// Central Sanctuary Plaza Fountain (offset slightly behind player spawn if not in lobby close-up).
		if !lobbyPreview {
			fX, fZ := float32(0), float32(-3.6)
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.fountainMesh,
					OutlineMesh: r.fountainOut,
					Material:    r.matPillar,
					Transform:   math3d.Translate(math3d.Vec3{X: fX, Y: 0.02, Z: fZ}),
				},
				render3d.ToonDraw{
					Mesh:      r.discMesh,
					Material:  r.matWater,
					Transform: math3d.Translate(math3d.Vec3{X: fX, Y: 0.76, Z: fZ}).Mul(math3d.Scale(math3d.Vec3{X: 2.28, Y: 1, Z: 2.28})),
				},
				render3d.ToonDraw{
					Mesh:        r.crystalMesh,
					OutlineMesh: r.crystalOutline,
					Material:    r.matShield,
					Transform:   math3d.Translate(math3d.Vec3{X: fX, Y: 3.75 + 0.14*float32(math.Sin(float64(elapsedSec*2.8))), Z: fZ}).Mul(math3d.RotateY(elapsedSec * 0.9)).Mul(math3d.Scale(math3d.Vec3{X: 0.55, Y: 0.72, Z: 0.55})),
				},
			)
		}

		// Ornate Gothic Carved Stone Dungeon Portal Archways with rotating dual vortex rings.
		pulse := 1.0 + 0.06*float32(math.Sin(float64(elapsedSec*3.8)))
		drawPortal := func(px, pz float32, coreMat, ringMat *render3d.GPUToonMaterial) {
			py := world.GroundHeight(r.terrain, px, pz)
			portalBase := math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz})
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.archMesh,
					OutlineMesh: r.archOutline,
					Material:    r.matPillar,
					Transform:   portalBase,
				},
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  ringMat,
					Transform: portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 2.55})).Mul(math3d.RotateZ(elapsedSec * 0.85)).Mul(math3d.Scale(math3d.Vec3{X: 1.52 * pulse, Y: 1.85 * pulse, Z: 0.6})),
				},
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  coreMat,
					Transform: portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 2.55})).Mul(math3d.RotateZ(-elapsedSec * 1.35)).Mul(math3d.Scale(math3d.Vec3{X: 1.02 * pulse, Y: 1.28 * pulse, Z: 0.5})),
				},
				render3d.ToonDraw{
					Mesh:        r.crystalMesh,
					OutlineMesh: r.crystalOutline,
					Material:    coreMat,
					Transform:   portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 2.55 + 0.16*float32(math.Sin(float64(elapsedSec*3.0)))})).Mul(math3d.RotateY(elapsedSec * 1.6)).Mul(math3d.Scale(math3d.Vec3{X: 0.72, Y: 0.92, Z: 0.72})),
				},
			)
		}
		drawPortal(sim.HubPortalX, sim.HubPortalZ, r.matShield, r.matGoldFX)
		drawPortal(sim.FrostPortalX, sim.FrostPortalZ, r.matCrystal, r.matShield)
		drawPortal(sim.AstralPortalX, sim.AstralPortalZ, r.matGoldFX, r.matArcaneFX)

		// Stylized NPC stations (Forgemaster smithy brazier, Quest Keeper emerald crystal, Merchant stall).
		r.draws = append(r.draws,
			// Forgemaster forge brazier
			render3d.ToonDraw{
				Mesh:        r.fountainMesh,
				OutlineMesh: r.fountainOut,
				Material:    r.matPillar,
				Transform:   math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX - 1.4, Y: 0.02, Z: sim.HubForgeNPCZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 0.42, Z: 0.36})),
			},
			render3d.ToonDraw{
				Mesh:      r.crystalMesh,
				Material:  r.matBossCast,
				Transform: math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX - 1.4, Y: 1.35, Z: sim.HubForgeNPCZ}).Mul(math3d.RotateY(elapsedSec * 1.8)).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.52, Z: 0.42})),
			},
			// Quest Keeper emerald crystal shrine
			render3d.ToonDraw{
				Mesh:        r.crystalMesh,
				OutlineMesh: r.crystalOutline,
				Material:    r.matHealFX,
				Transform:   math3d.Translate(math3d.Vec3{X: sim.HubQuestNPCX + 1.35, Y: 1.85 + 0.14*float32(math.Sin(float64(elapsedSec*2.5))), Z: sim.HubQuestNPCZ}).Mul(math3d.RotateY(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 0.48, Y: 0.72, Z: 0.48})),
			},
		)

		// Sculpted Crystalline Teleport Waypoints with orbiting rune halo.
		for i, wp := range world.Waypoints {
			wy := world.GroundHeight(r.terrain, wp.X, wp.Z)
			unlocked := waypointMask&(1<<uint(i)) != 0
			orbMat := r.matPillar
			if unlocked {
				orbMat = r.matShield
			}
			r.addShadow(wp.X, wy, wp.Z, 1.1)
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.columnMesh,
					OutlineMesh: r.columnOutline,
					Material:    r.matPillar,
					Transform:   math3d.Translate(math3d.Vec3{X: wp.X, Y: wy, Z: wp.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.52, Y: 0.55, Z: 0.52})),
				},
				render3d.ToonDraw{
					Mesh:        r.crystalMesh,
					OutlineMesh: r.crystalOutline,
					Material:    orbMat,
					Transform:   math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + 3.15 + 0.16*float32(math.Sin(float64(elapsedSec*2.8+float32(i)))), Z: wp.Z}).Mul(math3d.RotateY(elapsedSec * 1.2)).Mul(math3d.Scale(math3d.Vec3{X: 0.65, Y: 0.95, Z: 0.65})),
				},
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  orbMat,
					Transform: math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + 3.15, Z: wp.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 0.95, Z: 0.55})),
				},
			)
		}

		// Sculpted Vaulted Treasure Chests across Windrise Plains.
		for i, ch := range world.Chests {
			cy := world.GroundHeight(r.terrain, ch.X, ch.Z)
			opened := chestMask&(1<<uint(i)) != 0
			chestMat := r.matGoldFX
			if opened {
				chestMat = r.matTreeTrunk
			}
			r.addShadow(ch.X, cy, ch.Z, 0.85)
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.chestMesh,
				OutlineMesh: r.chestOutline,
				Material:    chestMat,
				Transform:   math3d.Translate(math3d.Vec3{X: ch.X, Y: cy, Z: ch.Z}).Mul(math3d.RotateY(float32(i) * 0.7)),
			})
		}

		// Render the 4 living Sanctuary Town NPCs with spring-bone physics & contact shadows.
		if !lobbyPreview {
			for i, npc := range world.TownNPCs {
				animSt, err := r.getPeerAnim(dev, netplay.PeerID(900001+i))
				if err != nil {
					continue
				}
				ny := world.GroundHeight(r.terrain, npc.X, npc.Z)
				r.addShadow(npc.X, ny, npc.Z, 0.62)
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
		}
	}

	// Boss floor telegraph: crisp textured crimson Avoid ring or golden Stack rune ring.
	if snap.Boss.TelegraphRadius > 0 && snap.Boss.TelegraphKind != protocol.TelegraphNone {
		teleMat := r.matAvoid
		if snap.Boss.TelegraphKind == protocol.TelegraphStack {
			teleMat = r.matStack
		}
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:      r.discMesh,
			Material:  teleMat,
			Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.04, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: snap.Boss.TelegraphRadius, Y: 1, Z: snap.Boss.TelegraphRadius})),
		})
		innerR := snap.Boss.TelegraphRadius * (0.18 + 0.82*snap.Boss.TelegraphProgress)
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:      r.torusMesh,
			Material:  r.matGoldFX,
			Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.14, Z: snap.Boss.TelegraphZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: innerR, Y: innerR, Z: 0.4})),
		})
	}

	// Sculpted 3D Weekly Dungeon Boss (Aether Colossus / Frost Sovereign / Astral Arbiter).
	if snap.Zone == protocol.ZoneDungeon && snap.Boss.HP > 0 {
		bossMat := r.matBossP1
		accentMat := r.matGoldFX
		if isFrost {
			bossMat = r.matCrystal
			accentMat = r.matShield
		} else if isAstral {
			bossMat = r.matGoldFX
			accentMat = r.matArcaneFX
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
		bossGeo, bossOut := r.bossMesh, r.bossOutline
		if isFrost {
			bossGeo, bossOut = r.bossFrostMesh, r.bossFrostOut
		} else if isAstral {
			bossGeo, bossOut = r.bossAstralMesh, r.bossAstralOut
		}
		bob := float32(math.Sin(float64(animT*2.6))) * 0.16
		bossBase := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y + bob, Z: snap.Boss.Z}).Mul(math3d.RotateY(snap.Boss.Yaw))
		r.addShadow(snap.Boss.X, snap.Boss.Y, snap.Boss.Z, 2.2)
		r.draws = append(r.draws,
			// Crimson target ring beneath Boss
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matAvoid,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 0.03, Z: snap.Boss.Z}).Mul(math3d.Scale(math3d.Vec3{X: 2.45, Y: 1, Z: 2.45})),
			},
			// Kiln SDF-sculpted wing-specific Weekly Boss GLB silhouette
			render3d.ToonDraw{
				Mesh:        bossGeo,
				OutlineMesh: bossOut,
				Material:    bossMat,
				Transform:   bossBase,
			},
			// Majestic rotating celestial astrolabe crown halo behind Boss shoulders
			render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  accentMat,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 3.45, Z: -0.75})).Mul(math3d.RotateZ(elapsedSec * 0.9)).Mul(math3d.Scale(math3d.Vec3{X: 1.55, Y: 1.55, Z: 0.55})),
			},
			render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  r.matGoldFX,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 3.45, Z: -0.90})).Mul(math3d.RotateZ(-elapsedSec * 1.4)).Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.05, Z: 0.45})),
			},
			// Floating crystal wings flanking Boss
			render3d.ToonDraw{
				Mesh:        r.crystalMesh,
				OutlineMesh: r.crystalOutline,
				Material:    accentMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{X: -2.1, Y: 2.75, Z: -0.6})).Mul(math3d.RotateZ(0.65)).Mul(math3d.Scale(math3d.Vec3{X: 0.55, Y: 1.35, Z: 0.35})),
			},
			render3d.ToonDraw{
				Mesh:        r.crystalMesh,
				OutlineMesh: r.crystalOutline,
				Material:    accentMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{X: 2.1, Y: 2.75, Z: -0.6})).Mul(math3d.RotateZ(-0.65)).Mul(math3d.Scale(math3d.Vec3{X: 0.55, Y: 1.35, Z: 0.35})),
			},
		)
		if snap.Boss.Flags&protocol.BossFlagShielded != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  r.matCrystal,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 1.6, Z: snap.Boss.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 1.2)).Mul(math3d.Scale(math3d.Vec3{X: 2.8, Y: 2.8, Z: 0.7})),
			})
		}
	}

	// Sculpted Encounter Adds & Open-World Monsters.
	var localTargetID uint32 = sim.BossEntityID
	for _, p := range snap.Players {
		if p.PeerID == localPeer && p.TargetID != 0 {
			localTargetID = p.TargetID
			break
		}
	}
	for _, add := range snap.Adds {
		elemMat := r.elementMaterial(add.Element)
		r.addShadow(add.X, add.Y, add.Z, 0.85)
		switch add.Kind {
		case 1: // Kiln-sculpted bouncy Genshin Elemental Slime
			bounce := float32(math.Abs(math.Sin(float64(elapsedSec*4.2 + float32(add.EntityID))))) * 0.42
			squash := 1.0 + 0.14*float32(math.Cos(float64(elapsedSec*8.4+float32(add.EntityID))))
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.slimeMesh,
				OutlineMesh: r.slimeOutline,
				Material:    elemMat,
				Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + bounce, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: squash, Y: 1.0 / squash, Z: squash})),
			})
		case 2: // Ruin Stalker armored golem with glowing core
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.bossMesh,
					OutlineMesh: r.bossOutline,
					Material:    r.matPillar,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.56, Y: 0.56, Z: 0.56})),
				},
				render3d.ToonDraw{
					Mesh:      r.sphereMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 1.48, Z: add.Z + 0.25}).Mul(math3d.Scale(math3d.Vec3{X: 0.26, Y: 0.26, Z: 0.26})),
				},
			)
		case 3: // Abyss Mage with conical wizard hat & orbiting elemental shard
			hover := add.Y + 0.95 + 0.18*float32(math.Sin(float64(elapsedSec*3.4+float32(add.EntityID))))
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.coneMesh,
					OutlineMesh: r.coneOutline,
					Material:    r.matBossP2,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: hover - 0.55, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.25, Y: 1.35, Z: 1.25})),
				},
				render3d.ToonDraw{
					Mesh:        r.coneMesh,
					OutlineMesh: r.coneOutline,
					Material:    elemMat,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: hover + 0.95, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 0.72, Z: 0.95})),
				},
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: hover + 0.2, Z: add.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 2.2)).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 0.95, Z: 0.5})),
				},
			)
		case 4: // World Boss Elite Sentinel
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.bossMesh,
					OutlineMesh: r.bossOutline,
					Material:    r.matBossP2,
					Transform:   math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.85, Y: 0.85, Z: 0.85})),
				},
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  r.matGoldFX,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 2.35, Z: add.Z}).Mul(math3d.RotateZ(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 1.35, Y: 1.35, Z: 0.5})),
				},
			)
		default: // Frost Crystal dungeon add
			hover := add.Y + 1.45 + 0.18*float32(math.Sin(float64(elapsedSec*3.4+float32(add.EntityID))))
			cMat := math3d.Translate(math3d.Vec3{X: add.X, Y: hover, Z: add.Z}).Mul(math3d.RotateY(elapsedSec * 1.5))
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.crystalMesh,
				OutlineMesh: r.crystalOutline,
				Material:    r.matCrystal,
				Transform:   cMat.Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.35, Z: 1.05})),
			})
		}
		if localTargetID == add.EntityID {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.10, Z: add.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 1.35, Y: 1.35, Z: 0.45})),
			})
		}
	}

	// Skinned anime party members (human + AI companions) with SpringBones hair/cape, Face SDF, and GPU Trails.
	camBasis, hasBasis := render3d.NewCameraBasis(cam.ViewMatrix(), cam.ProjMatrix())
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
		animState.prevX, animState.prevY, animState.prevZ, animState.hasPrev = p.X, p.Y, p.Z, true

		groundY := float32(0)
		if snap.Zone == protocol.ZoneHub {
			groundY = world.GroundHeight(r.terrain, p.X, p.Z)
		}
		r.addShadow(p.X, groundY, p.Z, 0.65)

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

		// Record additive 3D ribbon trail while dashing, gliding, or running fast.
		animState.trail.Update(dt)
		if p.Flags&(protocol.PlayerFlagDashing|protocol.PlayerFlagGliding) != 0 || speed > 5.5 {
			animState.trail.AddPoint(math3d.Vec3{X: p.X, Y: p.Y + 1.05, Z: p.Z})
		}
		if hasBasis && animState.trail.PointCount() >= 2 {
			r.trailPipe.AppendTrail(animState.trail, camBasis)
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

		// Sculpted feathered Wind Glider Wings deployed while gliding!
		if p.Flags&protocol.PlayerFlagGliding != 0 {
			wingBase := worldMat.Mul(math3d.Translate(math3d.Vec3{Y: 1.52, Z: -0.25}))
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.gliderMesh,
				OutlineMesh: r.gliderOutline,
				Material:    r.matGoldFX,
				Transform:   wingBase,
			})
		}

		if allyTarget != 0 && p.PeerID == allyTarget {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.08, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.05, Z: 0.4})),
			})
		}
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 1.0, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 2.0)).Mul(math3d.Scale(math3d.Vec3{X: 0.92, Y: 0.92, Z: 0.4})),
			})
		}
		if p.Flags&protocol.PlayerFlagCursed != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.crystalMesh,
				OutlineMesh: r.crystalOutline,
				Material:    r.matCurse,
				Transform:   math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 2.35 + 0.10*float32(math.Sin(float64(animT*8))), Z: p.Z}).Mul(math3d.RotateY(elapsedSec * 3.0)).Mul(math3d.Scale(math3d.Vec3{X: 0.30, Y: 0.36, Z: 0.30})),
			})
		}
	}

	// Rich sculpted 3D Combat VFX (crescent weapon slashes, elemental bursts, golden beams, heal rings).
	for _, fx := range vfx {
		u := float32(now.Sub(fx.startedAt).Seconds() / fx.duration.Seconds())
		if u < 0 || u > 1 {
			continue
		}
		switch fx.ev.Kind {
		case protocol.EventCastHit:
			dx := fx.ev.ToX - fx.ev.FromX
			dz := fx.ev.ToZ - fx.ev.FromZ
			dist := float32(math.Hypot(float64(dx), float64(dz)))
			yaw := float32(math.Atan2(float64(dx), float64(dz)))
			if dist < 5.5 {
				// Crisp anime melee crescent slash arc sweeping in front of attacker!
				slashMat := math3d.Translate(math3d.Vec3{X: fx.ev.FromX, Y: 1.15, Z: fx.ev.FromZ}).
					Mul(math3d.RotateY(yaw - 0.8 + u*1.6)).
					Mul(math3d.Scale(math3d.Vec3{X: 1.1 + u*0.4, Y: 1.0, Z: 1.1 + u*0.4}))
				r.draws = append(r.draws, render3d.ToonDraw{Mesh: r.slashMesh, Material: r.matGoldFX, Transform: slashMat})
			} else {
				// Flying arcane star crystal orb + trailing sparkle.
				px := fx.ev.FromX + dx*u
				pz := fx.ev.FromZ + dz*u
				py := 1.25 + float32(math.Sin(float64(u)*math.Pi))*0.95
				r.draws = append(r.draws, render3d.ToonDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matArcaneFX,
					Transform: math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.RotateY(u * 8)).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.42, Z: 0.42})),
				})
			}
			if u > 0.55 {
				su := (u - 0.55) / 0.45
				for k := range 6 {
					ang := float64(k)*(math.Pi/3) + float64(fx.ev.ID)
					sx := fx.ev.ToX + float32(math.Cos(ang))*su*1.75
					sz := fx.ev.ToZ + float32(math.Sin(ang))*su*1.75
					sy := 1.3 + su*0.95
					sc := 0.28 * (1.0 - su*0.65)
					r.draws = append(r.draws, render3d.ToonDraw{
						Mesh:      r.crystalMesh,
						Material:  r.matGoldFX,
						Transform: math3d.Translate(math3d.Vec3{X: sx, Y: sy, Z: sz}).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc})),
					})
				}
			}
		case protocol.EventHeal, protocol.EventDispel:
			rad := 0.75 + 1.15*u
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  r.matHealFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 0.2 + u*2.2, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 0.4})),
				},
				render3d.ToonDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matHealFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.4 + u*1.2, Z: fx.ev.ToZ}).Mul(math3d.RotateY(u * 5)).Mul(math3d.Scale(math3d.Vec3{X: 0.35 * (1 - u*0.4), Y: 0.55, Z: 0.35 * (1 - u*0.4)})),
				},
			)
		case protocol.EventInterrupt, protocol.EventPhaseChange:
			burst := 0.9 + 2.4*u
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  r.matGoldFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 2.0, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst, Z: 0.6})),
				},
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  r.matBossCast,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 2.0, Z: fx.ev.ToZ}).Mul(math3d.RotateY(u * 3)).Mul(math3d.Scale(math3d.Vec3{X: burst * 0.85, Y: burst * 0.85, Z: 0.5})),
				},
			)
		case protocol.EventTaunt:
			rad := 1.0 + 3.4*u
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.torusMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.FromX, Y: 0.22, Z: fx.ev.FromZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 0.5})),
			})
		case protocol.EventReaction, protocol.EventCritHit:
			burst := 0.9 + 2.5*u
			mat := r.matGoldFX
			if fx.ev.Kind == protocol.EventReaction {
				mat = r.matArcaneFX
			}
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  mat,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.5, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst, Z: 0.65})),
				},
				render3d.ToonDraw{
					Mesh:      r.slashMesh,
					Material:  r.matGoldFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.65, Z: fx.ev.ToZ}).Mul(math3d.RotateY(u * 4.5)).Mul(math3d.Scale(math3d.Vec3{X: burst * 0.7, Y: 1.2, Z: burst * 0.7})),
				},
			)
		case protocol.EventLootDrop:
			rad := 0.6 + 0.6*u
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:      r.torusMesh,
					Material:  r.matGoldFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 0.35 + u*3.2, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 0.45})),
				},
				render3d.ToonDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matGoldFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 2.2, Z: fx.ev.ToZ}).Mul(math3d.RotateY(u * 6)).Mul(math3d.Scale(math3d.Vec3{X: 0.45, Y: 1.6, Z: 0.45})),
				},
			)
		}
	}

	// Calibrated sunlit Genshin daytime key light + soft azure sky ambient.
	light := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: math3d.Vec3{X: -0.46, Y: -0.72, Z: -0.52}.Norm(),
			Color:     math3d.Vec3{X: 1.0, Y: 0.96, Z: 0.89},
			Intensity: 1.05,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.28, Y: 0.34, Z: 0.46},
			Intensity: 0.88,
		},
	}

	if err := r.postStack.Resize(dev, uint32(w), uint32(h)); err != nil {
		return err
	}
	if err := r.postStack.SetCamera(cam); err != nil {
		return err
	}
	if err := r.trailPipe.Upload(); err != nil {
		return err
	}

	r.toon.Begin()
	r.charPipe.Begin()

	pass := r.postStack.BeginScenePass(frame, skyColor)
	if err := r.toon.Draw(dev, pass, r.camera.BindGroup(), light, r.draws...); err != nil {
		pass.End()
		return err
	}
	if err := r.charPipe.Draw(dev, pass, r.camera.BindGroup(), light, r.charDraws...); err != nil {
		pass.End()
		return err
	}
	// Draw anime cloud skybox at depth 1.0, then additive 3D trails on top.
	r.skyPipe.Draw(pass, r.skyGroup)
	r.trailPipe.Draw(pass, r.camera.BindGroup())
	pass.End()

	if err := r.postStack.ApplyScene(dev, frame, nil); err != nil {
		return err
	}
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

func rollingHillRingMesh(innerR, outerR float32, segments int) render3d.Mesh {
	var m render3d.Mesh
	const rings = 5
	for r := 0; r <= rings; r++ {
		rf := float32(r) / float32(rings)
		rad := innerR + (outerR-innerR)*rf
		for s := 0; s <= segments; s++ {
			sf := float32(s) / float32(segments)
			ang := float64(sf) * 2 * math.Pi
			x := float32(math.Cos(ang)) * rad
			z := float32(math.Sin(ang)) * rad
			hill := float32(math.Sin(ang*3.0)*1.8+math.Cos(ang*5.0+0.6)*0.9) + 2.4
			y := rf * rf * hill
			m.Positions = append(m.Positions, math3d.Vec3{X: x, Y: y, Z: z})
			m.UVs = append(m.UVs, math3d.Vec2{X: sf * 8, Y: rf * 3})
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
