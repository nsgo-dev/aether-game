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

var skyColor = core.RGB(0x7ac4fa)

const (
	cameraFOV      = 0.86
	cameraNear     = 0.15
	cameraFar      = 380.0
	cameraDistance = 11.8
	cameraPitch    = 0.34
	cameraLift     = 1.42
)

type terrainChunk struct {
	mesh   *render3d.GPUMesh
	cx, cz float32
}

type viewFrustum struct {
	planes [6][4]float32
}

// extractFrustum extracts the 6 normalized clip-space planes (left, right,
// bottom, top, near, far) from a column-major ZO ViewProj matrix.
func extractFrustum(m math3d.Mat4) viewFrustum {
	var f viewFrustum
	set := func(idx int, a, b, c, d float32) {
		invLen := float32(1.0 / math.Sqrt(float64(a*a+b*b+c*c)))
		f.planes[idx] = [4]float32{a * invLen, b * invLen, c * invLen, d * invLen}
	}
	// Row r of column-major Mat4 is (m[r], m[4+r], m[8+r], m[12+r]).
	set(0, m[3]+m[0], m[7]+m[4], m[11]+m[8], m[15]+m[12])  // Left
	set(1, m[3]-m[0], m[7]-m[4], m[11]-m[8], m[15]-m[12])  // Right
	set(2, m[3]+m[1], m[7]+m[5], m[11]+m[9], m[15]+m[13])  // Bottom
	set(3, m[3]-m[1], m[7]-m[5], m[11]-m[9], m[15]-m[13])  // Top
	set(4, m[2], m[6], m[10], m[14])                       // Near (ZO: z >= 0)
	set(5, m[3]-m[2], m[7]-m[6], m[11]-m[10], m[15]-m[14]) // Far  (z <= w)
	return f
}

func (f *viewFrustum) intersectsSphere(x, y, z, radius float32) bool {
	for i := range 6 {
		p := f.planes[i]
		if p[0]*x+p[1]*y+p[2]*z+p[3] < -radius {
			return false
		}
	}
	return true
}

type staticProp struct {
	x, y, z   float32
	radius    float32
	maxDistSq float32
	draw      toonchar.EnvDraw
}

type shadowCaster struct {
	mesh      *render3d.GPUMesh
	transform math3d.Mat4
}

type activeVFX struct {
	ev        protocol.CombatEvent
	startedAt time.Time
	duration  time.Duration
}

type classGPUAssets struct {
	bodyMesh    *render3d.GPUSkinnedMesh
	skinMesh    *render3d.GPUSkinnedMesh
	accentsMesh *render3d.GPUSkinnedMesh
	hairMesh    *render3d.GPUSkinnedMesh
	faceMesh    *render3d.GPUSkinnedMesh
	weaponMesh  *render3d.GPUSkinnedMesh
	bodyMat     *render3d.GPUToonMaterial
	skinMat     *render3d.GPUToonMaterial
	accentsMat  *render3d.GPUToonMaterial
	hairMat     *render3d.GPUToonMaterial
	faceMat     *render3d.GPUToonMaterial
	weaponMat   *render3d.GPUToonMaterial
}

type peerAnimState struct {
	animator       *toonchar.Animator
	vrmAnim        *toonchar.VRMAnimator
	palette        *render3d.GPUSkinPalette
	trail          *render3d.Trail
	prevX          float32
	prevY          float32
	prevZ          float32
	prevYaw        float32
	lastSimMoveSec float32
	smoothSpeed    float32
	smoothYawVel   float32
	hasPrev        bool
}

type appearanceKey struct {
	classIdx uint8
	gender   uint8
	ap       protocol.Appearance
}

type toonRenderer struct {
	cx         *core.Scope
	envPipe    *toonchar.EnvRenderer
	charPipe   *toonchar.Renderer
	skyPipe    *render3d.SkyboxPipeline
	skyGroup   *gpu.BindGroup
	shadowMap  *render3d.DirectionalShadowMap
	trailPipe  *render3d.TrailRenderer
	postStack  *render3d.PostStack3D
	fxaaTarget *render3d.RenderTexture
	fxaaPass   *render3d.FXAAPass
	camera     *render3d.CameraBuffer
	defaults   *render3d.MaterialDefaults

	rigBundle        *toonchar.RigBundle
	vrmRig           *toonchar.RigBundle
	vrmParts         []vrmGPUPart
	vrmLooks         map[vrmLookKey]*vrmLookMats
	vrmWardrobe      *vrmWardrobeGPUMeshes
	vrmWardrobeMats  map[uint64]*vrmWardrobeMatSet
	sceneMode        sceneViewMode
	activePresetIdx  int
	localEquipped    [protocol.EquipSlots]string
	hasLocalEquipped bool
	animeRampTex     *render3d.GPUTexture
	faceSDFTex       *render3d.GPUTexture
	classAssets      [3][2]classGPUAssets // [classIdx][gender: 0=Female, 1=Male]
	customLooks      map[appearanceKey]classGPUAssets
	customAvatarMesh *render3d.GPUSkinnedMesh
	customAvatarMat  *render3d.GPUToonMaterial
	peerAnims        map[netplay.PeerID]*peerAnimState
	lastDrawAt       time.Time
	startTime        time.Time
	shadowsOff       bool
	vfxOff           bool
	skipDraw         bool
	prevShadOff      bool

	matCastleWhite *toonchar.EnvMaterial
	matCastleBlue  *toonchar.EnvMaterial
	matIslandRock  *toonchar.EnvMaterial
	matIslandGrass *toonchar.EnvMaterial
	matCloudWhite  *toonchar.EnvMaterial
	matOceanBlue   *toonchar.EnvMaterial
	matPedestal    *toonchar.EnvMaterial
	matAltarStone  *toonchar.EnvMaterial
	matAltarFloor  *toonchar.EnvMaterial
	matWaterfall   *toonchar.EnvMaterial

	boxMesh         *render3d.GPUMesh
	discMesh        *render3d.GPUMesh
	vDiscMesh       *render3d.GPUMesh
	hillRingMesh    *render3d.GPUMesh
	mountainMesh    *render3d.GPUMesh
	lanternMesh     *render3d.GPUMesh
	terrainChunks   []terrainChunk
	terrainChunkSet map[*render3d.GPUMesh]struct{}
	terrain         *world3d.Heightmap
	sphereMesh      *render3d.GPUMesh

	// Sculpted architecture, foliage, prop, Kiln GLB, Boss & VFX meshes.
	columnMesh     *render3d.GPUMesh
	archMesh       *render3d.GPUMesh
	thinRingMesh   *render3d.GPUMesh
	crystalMesh    *render3d.GPUMesh
	trunkMesh      *render3d.GPUMesh
	canopyMesh     *render3d.GPUMesh
	cottageMesh    *render3d.GPUMesh
	roofMesh       *render3d.GPUMesh
	windmillMesh   *render3d.GPUMesh
	sailMesh       *render3d.GPUMesh
	fountainMesh   *render3d.GPUMesh
	chestMesh      *render3d.GPUMesh
	gliderMesh     *render3d.GPUMesh
	grassTuftMesh  *render3d.GPUMesh
	coneMesh       *render3d.GPUMesh
	bossArmorMesh  *render3d.GPUMesh
	bossBladeMesh  *render3d.GPUMesh
	bossFrostMesh  *render3d.GPUMesh
	bossAstralMesh *render3d.GPUMesh
	slimeMesh      *render3d.GPUMesh
	slashMesh      *render3d.GPUMesh

	// CC0 textured world architecture, nature & Genshin-style anime slimes.
	propCastle       *worldPropGPU
	propCottage      *worldPropGPU
	propTavern       *worldPropGPU
	propWindmill     *worldPropGPU
	propWell         *worldPropGPU
	propPillar       *worldPropGPU
	propArch         *worldPropGPU
	propTorch        *worldPropGPU
	propChest        *worldPropGPU
	propTreeGreen    *worldPropGPU
	propTreeSakura   *worldPropGPU
	propBush         *worldPropGPU
	genshinSlimeMesh *render3d.GPUMesh
	matSlimeHydro    *toonchar.EnvMaterial
	matSlimeAnemo    *toonchar.EnvMaterial
	matSlimeElectro  *toonchar.EnvMaterial
	matSlimePyro     *toonchar.EnvMaterial
	matSlimeCryo     *toonchar.EnvMaterial

	lastViewProj math3d.Mat4
	hasViewProj  bool

	// Stylized Genshin environment & VFX materials (opaque, translucent alpha, additive glow).
	matMeadow      *toonchar.EnvMaterial
	matBiomeGround *toonchar.EnvMaterial
	matSandstone   *toonchar.EnvMaterial
	matMountain    *toonchar.EnvMaterial
	matPlaza       *toonchar.EnvMaterial
	matFrostFloor  *toonchar.EnvMaterial
	matAstralFloor *toonchar.EnvMaterial
	matWater       *toonchar.EnvMaterial
	matShadowSoft  *toonchar.EnvMaterial
	matGrassTuft   *toonchar.EnvMaterial
	matTimberWall  *toonchar.EnvMaterial
	matRoofTile    *toonchar.EnvMaterial
	matSailCloth   *toonchar.EnvMaterial
	matTreeTrunk   *toonchar.EnvMaterial
	matCanopyGreen *toonchar.EnvMaterial
	matCanopyFrost *toonchar.EnvMaterial
	matCanopyGold  *toonchar.EnvMaterial
	matStone       *toonchar.EnvMaterial
	matPortalAzure *toonchar.EnvMaterial
	matPortalFrost *toonchar.EnvMaterial
	matPortalGold  *toonchar.EnvMaterial
	matGlowMote    *toonchar.EnvMaterial
	matCrystal     *toonchar.EnvMaterial
	matBossP1      *toonchar.EnvMaterial
	matBossP2      *toonchar.EnvMaterial
	matBossCast    *toonchar.EnvMaterial
	matBossExposed *toonchar.EnvMaterial
	matBossGold    *toonchar.EnvMaterial
	matAvoid       *toonchar.EnvMaterial
	matStack       *toonchar.EnvMaterial
	matShield      *toonchar.EnvMaterial
	matShieldChar  *render3d.GPUToonMaterial
	matCurse       *toonchar.EnvMaterial
	matHealFX      *toonchar.EnvMaterial
	matArcaneFX    *toonchar.EnvMaterial
	matGoldFX      *toonchar.EnvMaterial

	envDraws           []toonchar.EnvDraw
	charDraws          []toonchar.Draw
	shadowCasters      []shadowCaster
	hubStaticProps     []staticProp
	hubFountainProps   []staticProp
	dungeonStaticProps []staticProp
	dungeonCanopyProps []staticProp
	waypointY          []float32
	chestY             []float32
	oculiY             []float32
	windCurrentY       []float32
	townNPCY           []float32
	portalY            [3]float32
	ruinsY             float32
	wmY                float32
	shadowValid        bool
	lastShadowZone     uint8
	lastShadowFocusX   float32
	lastShadowFocusZ   float32
	shadowTick         int
	frames             int
}

func (r *toonRenderer) setup(cx *core.Scope, dev *gpu.Device, avatarPath string) error {
	*r = toonRenderer{
		cx:          cx,
		peerAnims:   make(map[netplay.PeerID]*peerAnimState),
		customLooks: make(map[appearanceKey]classGPUAssets),
		startTime:   time.Now(),
	}

	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("camera buffer: %w", err)
	}
	defaults, err := render3d.NewMaterialDefaults(cx, dev, render3d.MaterialDefaultsOptions{Retained: true})
	if err != nil {
		return fmt.Errorf("material defaults: %w", err)
	}

	colorFmt := dev.SurfaceFormat()
	if colorFmt == gpu.FormatUndefined {
		colorFmt = gpu.FormatRGBA8Unorm
	}
	depthFmt := gpu.FormatDepth32Float
	// Soft contact shadows + 3x3 PCF directional shadows already ground cel-shaded
	// objects; disabling full-screen depth SSAO and using 1-pass half-res Bloom
	// cuts post-processing passes by >50% while preserving Genshin glow.
	bloomCfg := render3d.BloomConfig{
		Threshold:  0.84,
		SoftKnee:   0.38,
		Intensity:  0.28,
		Radius:     1.6,
		BlurPasses: 1,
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
		EnableSSAO:   false,
		EnableBloom:  true,
		Bloom:        bloomCfg,
	})
	if err != nil {
		return fmt.Errorf("post3d stack: %w", err)
	}
	fxaaTarget, err := render3d.NewRenderTexture(cx, dev, render3d.RenderTextureDesc{
		Label:       "aether.fxaa.src",
		Width:       256,
		Height:      256,
		ColorFormat: colorFmt,
		Retained:    true,
	})
	if err != nil {
		return fmt.Errorf("fxaa target: %w", err)
	}
	fxaaPass, err := render3d.NewFXAAPass(cx, dev, render3d.FXAAPassDesc{
		Label:        "aether.fxaa",
		TargetFormat: colorFmt,
		Options:      render3d.DefaultFXAAOptions(),
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("fxaa pass: %w", err)
	}

	shadowOpts := render3d.DefaultShadowMapOptions()
	shadowOpts.Label = "aether.shadow"
	shadowOpts.Resolution = 512
	shadowOpts.PCFKernel = render3d.ShadowFilterPCF3x3
	// Keep shadow casters bounded to nearby major structures/trees/bosses to avoid
	// per-caster WriteBuffer MTLBuffer churn on macOS Metal (nsgo-dev/nsgo#3572).
	shadowOpts.MaxCasters = 64
	shadowOpts.Retained = true
	shadowMap, err := render3d.NewDirectionalShadowMap(cx, dev, shadowOpts)
	if err != nil {
		return fmt.Errorf("shadow map: %w", err)
	}

	envPipe, err := toonchar.NewEnvRenderer(cx, dev, toonchar.EnvRendererOptions{
		Label:           "aether.env",
		CameraLayout:    cam.Layout(),
		ShadowLayout:    shadowMap.Layout(),
		ColorFormat:     postStack.ColorFormat(),
		DepthFormat:     postStack.DepthFormat(),
		InitialCapacity: 384,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("env renderer: %w", err)
	}
	charPipe, err := toonchar.NewRenderer(cx, dev, toonchar.RendererOptions{
		Label:           "aether.toonchar",
		CameraLayout:    cam.Layout(),
		ColorFormat:     postStack.ColorFormat(),
		DepthFormat:     postStack.DepthFormat(),
		InitialCapacity: 128,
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

	sunToSky := math3d.Vec3{X: 0.45, Y: 0.68, Z: 0.56}.Norm()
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

	cpuMeshes := make(map[*render3d.GPUMesh]render3d.Mesh, 128)
	uploadMesh := func(label string, m render3d.Mesh) (*render3d.GPUMesh, error) {
		gm, err := render3d.UploadMesh(cx, dev, m, render3d.MeshUpload{Label: label, Retained: true})
		if err == nil && gm != nil {
			cpuMeshes[gm] = m
		}
		return gm, err
	}
	uploadGLB := func(label, file string) (*render3d.GPUMesh, error) {
		m, err := loadEmbeddedGLBMesh(file)
		if err != nil {
			return nil, err
		}
		return uploadMesh(label, m)
	}

	if r.boxMesh, err = uploadMesh("aether.box", unitCubeMesh()); err != nil {
		return err
	}
	if r.sphereMesh, err = uploadMesh("aether.sphere", unitSphereMesh(14, 20)); err != nil {
		return err
	}
	if r.discMesh, err = uploadMesh("aether.disc", unitDiscMesh(48)); err != nil {
		return err
	}
	if r.vDiscMesh, err = uploadMesh("aether.vdisc", verticalDiscMesh(36)); err != nil {
		return err
	}
	if r.columnMesh, err = uploadMesh("aether.column", sculptedColumnMesh()); err != nil {
		return err
	}
	if r.archMesh, err = uploadMesh("aether.arch", sculptedPortalArchMesh()); err != nil {
		return err
	}
	if r.thinRingMesh, err = uploadMesh("aether.ring", torusMesh(1.0, 0.032, 32, 8)); err != nil {
		return err
	}
	if r.crystalMesh, err = uploadMesh("aether.crystal", crystalObeliskMesh()); err != nil {
		return err
	}
	if r.trunkMesh, err = uploadMesh("aether.trunk", sculptedTreeTrunkMesh()); err != nil {
		return err
	}
	if r.canopyMesh, err = uploadGLB("aether.canopy.glb", "tree_canopy.glb"); err != nil {
		return err
	}
	if r.cottageMesh, err = uploadMesh("aether.cottage", cottageBodyMesh()); err != nil {
		return err
	}
	if r.roofMesh, err = uploadMesh("aether.roof", cottageRoofMesh()); err != nil {
		return err
	}
	if r.windmillMesh, err = uploadMesh("aether.windmill", windmillTowerMesh()); err != nil {
		return err
	}
	if r.sailMesh, err = uploadMesh("aether.sails", windmillSailMesh()); err != nil {
		return err
	}
	if r.fountainMesh, err = uploadMesh("aether.fountain", fountainMesh()); err != nil {
		return err
	}
	if r.chestMesh, err = uploadMesh("aether.chest", chestMesh()); err != nil {
		return err
	}
	if r.gliderMesh, err = uploadGLB("aether.glider.glb", "glider.glb"); err != nil {
		return err
	}
	if r.grassTuftMesh, err = uploadMesh("aether.tuft", grassTuftMesh()); err != nil {
		return err
	}
	if r.coneMesh, err = uploadMesh("aether.cone", frustumMesh(0.55, 0.02, 1.0, 12, 1)); err != nil {
		return err
	}
	if r.bossArmorMesh, err = uploadMesh("aether.boss.armor", bossColossusMesh()); err != nil {
		return err
	}
	if r.bossBladeMesh, err = uploadMesh("aether.boss.blade", bossBladeMesh()); err != nil {
		return err
	}
	if r.bossFrostMesh, err = uploadGLB("aether.boss.frost.glb", "boss_frost.glb"); err != nil {
		return err
	}
	if r.bossAstralMesh, err = uploadGLB("aether.boss.astral.glb", "boss_astral.glb"); err != nil {
		return err
	}
	if r.slimeMesh, err = uploadGLB("aether.slime.glb", "slime.glb"); err != nil {
		return err
	}
	if r.slashMesh, err = uploadMesh("aether.slash", slashCrescentMesh()); err != nil {
		return err
	}
	if r.hillRingMesh, err = uploadMesh("aether.hills", rollingHillRingMesh(sim.DefaultArenaRadius-0.3, sim.DefaultArenaRadius+28.0, 56)); err != nil {
		return err
	}
	if r.mountainMesh, err = uploadMesh("aether.peak", mountainPeakMesh()); err != nil {
		return err
	}
	if r.lanternMesh, err = uploadMesh("aether.lantern", lanternPostMesh()); err != nil {
		return err
	}

	terrain := world.OverworldTerrain()
	// Slice the 640m x 640m four-biome continent (128x128 cells) into 8x8 chunks of 16x16 cells (80m x 80m)
	// for fast distance-culled open-world rendering with uniform world-space UV tiling.
	r.terrainChunks = make([]terrainChunk, 0, 64)
	r.terrainChunkSet = make(map[*render3d.GPUMesh]struct{}, 64)
	const chunkGrid = 8
	const chunkCells = 16
	for cz := range chunkGrid {
		for cxIdx := range chunkGrid {
			tm := terrain.BuildMesh(cxIdx*chunkCells, cz*chunkCells, chunkCells, chunkCells)
			tiledUVs := make([]math3d.Vec2, len(tm.Positions))
			for i, pos := range tm.Positions {
				tiledUVs[i] = math3d.Vec2{X: pos.X / 8.5, Y: pos.Z / 8.5}
			}
			gm, err := render3d.UploadMesh(cx, dev, render3d.Mesh{
				Positions: tm.Positions,
				Normals:   tm.Normals,
				UVs:       tiledUVs,
				Indices:   tm.Indices,
			}, render3d.MeshUpload{Label: fmt.Sprintf("aether.chunk.%d.%d", cxIdx, cz), Retained: true})
			if err != nil {
				return err
			}
			centerX := terrain.Origin.X + (float32(cxIdx)+0.5)*float32(chunkCells)*terrain.CellSize
			centerZ := terrain.Origin.Z + (float32(cz)+0.5)*float32(chunkCells)*terrain.CellSize
			r.terrainChunks = append(r.terrainChunks, terrainChunk{mesh: gm, cx: centerX, cz: centerZ})
			r.terrainChunkSet[gm] = struct{}{}
		}
	}

	uploadSRGB := func(label string, img image.Image) (*render3d.GPUTexture, error) {
		return render3d.UploadTexture(cx, dev, img, render3d.TextureUpload{Label: label, SRGB: true, Mipmaps: true, Retained: true})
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
	texPortalAzure, err := uploadSRGB("tex.portal.azure", texSet.portalAzure)
	if err != nil {
		return err
	}
	texPortalFrost, err := uploadSRGB("tex.portal.frost", texSet.portalFrost)
	if err != nil {
		return err
	}
	texPortalGold, err := uploadSRGB("tex.portal.gold", texSet.portalGold)
	if err != nil {
		return err
	}
	texMote, err := uploadSRGB("tex.mote", texSet.glowMote)
	if err != nil {
		return err
	}

	// Luminous cool-periwinkle shadow + warm peach terminator ramp (signature Genshin look).
	animeRampTex, err := render3d.UploadTexture(cx, dev,
		toonchar.AnimeRampImage([3]float32{0.58, 0.60, 0.78}, [3]float32{0.96, 0.84, 0.80}),
		render3d.TextureUpload{Label: "aether.anime.ramp", SRGB: true, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("upload anime ramp: %w", err)
	}
	envRampTex, err := render3d.UploadTexture(cx, dev,
		toonchar.AnimeRampImage([3]float32{0.46, 0.52, 0.68}, [3]float32{0.84, 0.82, 0.80}),
		render3d.TextureUpload{Label: "aether.env.ramp", SRGB: true, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("upload env ramp: %w", err)
	}
	faceSDFTex, err := render3d.UploadTexture(cx, dev,
		toonchar.FaceSDFImage(),
		render3d.TextureUpload{Label: "aether.face.sdf", SRGB: false, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("upload face sdf: %w", err)
	}

	// Build 16-bone sculpted 6-part anime character rigs with razor-thin warm outlines.
	rigBundle, err := toonchar.NewAnimeRig()
	if err != nil {
		return fmt.Errorf("anime rig: %w", err)
	}

	type classLook struct {
		name     string
		hairRGB  [3]uint8
		accent   [3]float32
		weapon   [3]float32
		eyeColor [3]uint8
	}
	looks := [3]classLook{
		{
			name:     "vanguard",
			hairRGB:  [3]uint8{230, 236, 248},
			accent:   [3]float32{0.18, 0.20, 0.30},
			weapon:   [3]float32{0.86, 0.74, 0.36},
			eyeColor: [3]uint8{62, 160, 245},
		},
		{
			name:     "cleric",
			hairRGB:  [3]uint8{246, 214, 142},
			accent:   [3]float32{0.34, 0.28, 0.24},
			weapon:   [3]float32{0.30, 0.84, 0.60},
			eyeColor: [3]uint8{58, 198, 134},
		},
		{
			name:     "arcanist",
			hairRGB:  [3]uint8{124, 90, 196},
			accent:   [3]float32{0.20, 0.16, 0.34},
			weapon:   [3]float32{0.92, 0.66, 0.90},
			eyeColor: [3]uint8{186, 98, 240},
		},
	}

	makeCharMat := func(label string, base [3]float32, tex *render3d.GPUTexture, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
		m.BaseColorTexture = tex
		m.RampTexture = animeRampTex
		m.SpecularColor = [3]float32{0.16, 0.18, 0.22}
		m.SpecularThreshold = 0.78
		m.RimColor = [3]float32{0.24, 0.42, 0.66}
		m.RimThreshold = 0.76
		// Razor-thin Genshin warm-indigo character outline (~1px, NOT chunky black Sharpie!).
		m.OutlineColor = [4]float32{0.16, 0.12, 0.20, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return charPipe.NewMaterial(cx, dev, defaults, m, label)
	}

	for cls := uint8(0); cls < 3; cls++ {
		look := looks[cls]
		outfitTex, err := uploadSRGB(look.name+".outfit.tex", toonchar.AnimeOutfitAlbedoImage(cls))
		if err != nil {
			return err
		}
		hairTex, err := uploadSRGB(look.name+".hair.tex", toonchar.AnimeHairAlbedoImage(look.hairRGB))
		if err != nil {
			return err
		}
		for gender := uint8(0); gender < 2; gender++ {
			gTag := "f"
			if gender == toonchar.GenderMale {
				gTag = "m"
			}
			prefix := fmt.Sprintf("%s.%s", look.name, gTag)
			meshes := toonchar.BuildCharacterMeshesForGender(rigBundle, cls, gender)
			var ca classGPUAssets
			if ca.bodyMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Body, render3d.MeshUpload{Label: prefix + ".body", Retained: true}); err != nil {
				return err
			}
			if ca.skinMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Skin, render3d.MeshUpload{Label: prefix + ".skin", Retained: true}); err != nil {
				return err
			}
			if ca.accentsMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Accents, render3d.MeshUpload{Label: prefix + ".accents", Retained: true}); err != nil {
				return err
			}
			if ca.hairMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Hair, render3d.MeshUpload{Label: prefix + ".hair", Retained: true}); err != nil {
				return err
			}
			if ca.faceMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Face, render3d.MeshUpload{Label: prefix + ".face", Retained: true}); err != nil {
				return err
			}
			if ca.weaponMesh, err = render3d.UploadSkinnedMesh(cx, dev, meshes.Weapon, render3d.MeshUpload{Label: prefix + ".weapon", Retained: true}); err != nil {
				return err
			}
			if ca.bodyMat, err = makeCharMat(prefix+".body.mat", [3]float32{1, 1, 1}, outfitTex, 0.0018); err != nil {
				return err
			}
			skinTone := [3]float32{0.98, 0.85, 0.77}
			if gender == toonchar.GenderMale {
				skinTone = [3]float32{0.95, 0.81, 0.72}
			}
			if ca.skinMat, err = makeCharMat(prefix+".skin.mat", skinTone, nil, 0.0014); err != nil {
				return err
			}
			if ca.accentsMat, err = makeCharMat(prefix+".accents.mat", look.accent, nil, 0.0018); err != nil {
				return err
			}
			if ca.hairMat, err = makeCharMat(prefix+".hair.mat", [3]float32{1, 1, 1}, hairTex, 0.0018); err != nil {
				return err
			}
			if ca.weaponMat, err = makeCharMat(prefix+".weapon.mat", look.weapon, nil, 0.0016); err != nil {
				return err
			}

			faceAlbedo, err := uploadSRGB(prefix+".face.albedo", toonchar.AnimeFaceAlbedoImageForGender(look.eyeColor, gender))
			if err != nil {
				return err
			}
			faceDef := render3d.DefaultToonMaterial()
			faceDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
			faceDef.BaseColorTexture = faceAlbedo
			faceDef.RampTexture = faceSDFTex
			faceDef.ShadowColor = [3]float32{0.78, 0.68, 0.72}
			faceDef.RimColor = [3]float32{0.20, 0.34, 0.48}
			faceDef.RimThreshold = 0.82
			faceDef.OutlineColor = [4]float32{0.20, 0.14, 0.18, 1}
			faceDef.OutlineWidth = 0.0014
			faceDef.OutlineClipSpace = true
			if ca.faceMat, err = charPipe.NewMaterial(cx, dev, defaults, faceDef, prefix+".face.mat"); err != nil {
				return err
			}
			r.classAssets[cls][gender] = ca
		}
	}

	if r.matShieldChar, err = makeCharMat("shield.char", [3]float32{0.42, 0.80, 0.98}, nil, 0.0020); err != nil {
		return err
	}

	// Optional user-supplied high-poly glTF/VRM .glb character model via -avatar <file.glb>.
	if avatarPath != "" {
		av, err := toonchar.LoadCustomAvatarGLB(avatarPath)
		if err != nil {
			return fmt.Errorf("custom avatar: %w", err)
		}
		if r.customAvatarMesh, err = render3d.UploadSkinnedMesh(cx, dev, av.Mesh, render3d.MeshUpload{Label: "custom.avatar", Retained: true}); err != nil {
			return fmt.Errorf("upload custom avatar: %w", err)
		}
		var avTex *render3d.GPUTexture
		if av.Albedo != nil {
			if avTex, err = uploadSRGB("custom.avatar.tex", av.Albedo); err != nil {
				return fmt.Errorf("upload custom avatar texture: %w", err)
			}
		}
		if r.customAvatarMat, err = makeCharMat("custom.avatar.mat", [3]float32{1, 1, 1}, avTex, 0.0016); err != nil {
			return fmt.Errorf("custom avatar material: %w", err)
		}
	}

	makeEnv := func(label string, d toonchar.EnvMaterialDesc) (*toonchar.EnvMaterial, error) {
		if d.RampTexture == nil {
			d.RampTexture = envRampTex
		}
		if d.BaseColor[3] == 0 {
			d.BaseColor[3] = 1
		}
		return envPipe.NewMaterial(cx, dev, defaults, d, label)
	}

	if r.matMeadow, err = makeEnv("env.meadow", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texGrass, ShadowColor: [3]float32{0.44, 0.62, 0.64}, FogStrength: 1.0,
	}); err != nil {
		return err
	}
	if r.matBiomeGround, err = makeEnv("env.biome.ground", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texGrass, ShadowColor: [3]float32{0.44, 0.62, 0.64}, FogStrength: 0.92, BiomeSplat: true,
	}); err != nil {
		return err
	}
	if r.matSandstone, err = makeEnv("env.sandstone", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.88, 0.56, 0.36, 1}, BaseTexture: texMasonry, ShadowColor: [3]float32{0.54, 0.34, 0.30}, FogStrength: 0.92,
	}); err != nil {
		return err
	}
	if r.matMountain, err = makeEnv("env.mountain", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.46, 0.64, 0.78, 1}, ShadowColor: [3]float32{0.34, 0.48, 0.68}, FogStrength: 1.15,
	}); err != nil {
		return err
	}
	if r.matPlaza, err = makeEnv("env.plaza", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texPlaza, ShadowColor: [3]float32{0.62, 0.64, 0.74}, FogStrength: 0.75,
	}); err != nil {
		return err
	}
	if r.matFrostFloor, err = makeEnv("env.frost", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texFrost, ShadowColor: [3]float32{0.52, 0.64, 0.82}, FogStrength: 0.8, SpecStrength: 0.16,
	}); err != nil {
		return err
	}
	if r.matAstralFloor, err = makeEnv("env.astral", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texAstral, ShadowColor: [3]float32{0.42, 0.40, 0.62}, FogStrength: 0.8, SpecStrength: 0.20,
	}); err != nil {
		return err
	}
	if r.matWater, err = makeEnv("env.water", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 0.92}, BaseTexture: texLake, ShadowColor: [3]float32{0.44, 0.68, 0.84},
		FogStrength: 0.85, SpecStrength: 0.42, RimColor: [3]float32{0.45, 0.82, 0.98}, RimPower: 3.0, UVScroll: [2]float32{0.018, 0.012},
	}); err != nil {
		return err
	}
	if r.matShadowSoft, err = makeEnv("env.shadow", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texShadow, Emissive: 1.0, FogStrength: 0.6,
	}); err != nil {
		return err
	}
	if r.matGrassTuft, err = makeEnv("env.tuft", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.96, 1.0, 0.88, 1}, BaseTexture: texGrass, ShadowColor: [3]float32{0.46, 0.66, 0.56}, FogStrength: 0.95, WindSway: 0.14,
	}); err != nil {
		return err
	}
	if r.matTimberWall, err = makeEnv("env.timber", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texTimber, ShadowColor: [3]float32{0.60, 0.60, 0.72}, FogStrength: 0.95,
	}); err != nil {
		return err
	}
	if r.matRoofTile, err = makeEnv("env.roof", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texRoof, ShadowColor: [3]float32{0.58, 0.44, 0.54}, FogStrength: 0.95,
	}); err != nil {
		return err
	}
	if r.matSailCloth, err = makeEnv("env.sail", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.95, 0.91, 0.82, 1}, ShadowColor: [3]float32{0.64, 0.66, 0.78}, FogStrength: 0.95,
	}); err != nil {
		return err
	}
	if r.matTreeTrunk, err = makeEnv("env.trunk", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texBark, ShadowColor: [3]float32{0.46, 0.40, 0.48}, FogStrength: 1.0,
	}); err != nil {
		return err
	}
	if r.matCanopyGreen, err = makeEnv("env.leaf.green", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texLeafGreen, ShadowColor: [3]float32{0.38, 0.60, 0.62},
		RimColor: [3]float32{0.42, 0.68, 0.30}, RimPower: 3.2, FogStrength: 1.0, WindSway: 0.08,
	}); err != nil {
		return err
	}
	if r.matCanopyFrost, err = makeEnv("env.leaf.frost", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texLeafFrost, ShadowColor: [3]float32{0.44, 0.58, 0.78},
		RimColor: [3]float32{0.58, 0.86, 1.0}, RimPower: 3.0, FogStrength: 1.0, WindSway: 0.06,
	}); err != nil {
		return err
	}
	if r.matCanopyGold, err = makeEnv("env.leaf.gold", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texLeafAstral, ShadowColor: [3]float32{0.58, 0.44, 0.38},
		RimColor: [3]float32{0.96, 0.80, 0.36}, RimPower: 3.0, FogStrength: 1.0, WindSway: 0.07,
	}); err != nil {
		return err
	}
	if r.matStone, err = makeEnv("env.stone", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texMasonry, ShadowColor: [3]float32{0.60, 0.64, 0.76}, FogStrength: 0.95,
	}); err != nil {
		return err
	}
	if r.matPortalAzure, err = makeEnv("env.portal.azure", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 0.95}, BaseTexture: texPortalAzure, Emissive: 1.0, FogStrength: 0.5,
	}); err != nil {
		return err
	}
	if r.matPortalFrost, err = makeEnv("env.portal.frost", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 0.95}, BaseTexture: texPortalFrost, Emissive: 1.0, FogStrength: 0.5,
	}); err != nil {
		return err
	}
	if r.matPortalGold, err = makeEnv("env.portal.gold", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 0.95}, BaseTexture: texPortalGold, Emissive: 1.0, FogStrength: 0.5,
	}); err != nil {
		return err
	}
	if r.matGlowMote, err = makeEnv("env.mote", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.85, 0.98, 0.88, 0.78}, BaseTexture: texMote, Emissive: 1.0, FogStrength: 0.3,
	}); err != nil {
		return err
	}

	// Boss, Crystal, Elemental, and Luminous Combat VFX materials.
	if r.matCrystal, err = makeEnv("env.crystal", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.34, 0.82, 0.98, 1}, ShadowColor: [3]float32{0.24, 0.52, 0.82}, SpecStrength: 0.45, RimColor: [3]float32{0.58, 0.92, 1.0}, RimPower: 2.4, FogStrength: 0.65,
	}); err != nil {
		return err
	}
	if r.matBossP1, err = makeEnv("env.boss.p1", toonchar.EnvMaterialDesc{
		// Ancient Khaenri'ah obsidian-and-ivory celestial guardian armor
		BaseColor: [4]float32{0.26, 0.24, 0.34, 1}, ShadowColor: [3]float32{0.16, 0.14, 0.26}, SpecStrength: 0.42, RimColor: [3]float32{0.96, 0.68, 0.32}, RimPower: 2.5, FogStrength: 0.6,
	}); err != nil {
		return err
	}
	if r.matBossP2, err = makeEnv("env.boss.p2", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.36, 0.20, 0.56, 1}, ShadowColor: [3]float32{0.20, 0.12, 0.38}, SpecStrength: 0.48, RimColor: [3]float32{0.86, 0.48, 0.98}, RimPower: 2.2, FogStrength: 0.6,
	}); err != nil {
		return err
	}
	if r.matBossCast, err = makeEnv("env.boss.cast", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.92, 0.42, 0.18, 1}, ShadowColor: [3]float32{0.52, 0.20, 0.18}, Emissive: 0.35, SpecStrength: 0.45, RimColor: [3]float32{1.0, 0.82, 0.42}, RimPower: 2.0, FogStrength: 0.5,
	}); err != nil {
		return err
	}
	if r.matBossExposed, err = makeEnv("env.boss.exposed", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.94, 0.78, 0.34, 1}, ShadowColor: [3]float32{0.62, 0.46, 0.22}, Emissive: 0.25, SpecStrength: 0.4, FogStrength: 0.5,
	}); err != nil {
		return err
	}
	if r.matBossGold, err = makeEnv("env.boss.gold", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.96, 0.80, 0.42, 0.48}, Emissive: 0.72, FogStrength: 0.35,
	}); err != nil {
		return err
	}
	if r.matAvoid, err = makeEnv("env.tele.avoid", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texAvoid, Emissive: 0.92, FogStrength: 0.4,
	}); err != nil {
		return err
	}
	if r.matStack, err = makeEnv("env.tele.stack", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texStack, Emissive: 0.92, FogStrength: 0.4,
	}); err != nil {
		return err
	}
	if r.matShield, err = makeEnv("env.shield", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.34, 0.80, 0.98, 0.48}, Emissive: 0.65, FogStrength: 0.4,
	}); err != nil {
		return err
	}
	if r.matCurse, err = makeEnv("env.curse", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.66, 0.28, 0.92, 0.90}, Emissive: 0.65, FogStrength: 0.4,
	}); err != nil {
		return err
	}
	if r.matHealFX, err = makeEnv("env.fx.heal", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.32, 0.92, 0.62, 0.85}, Emissive: 0.95, FogStrength: 0.3,
	}); err != nil {
		return err
	}
	if r.matArcaneFX, err = makeEnv("env.fx.arcane", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.86, 0.46, 0.96, 0.88}, Emissive: 0.95, FogStrength: 0.3,
	}); err != nil {
		return err
	}
	if r.matGoldFX, err = makeEnv("env.fx.gold", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.96, 0.82, 0.38, 0.90}, ShadowColor: [3]float32{0.66, 0.50, 0.22}, SpecStrength: 0.35, Emissive: 0.45, FogStrength: 0.4,
	}); err != nil {
		return err
	}

	r.envPipe = envPipe
	r.charPipe = charPipe
	r.skyPipe = skyPipe
	r.skyGroup = skyGroup
	r.shadowMap = shadowMap
	r.trailPipe = trailPipe
	r.postStack = postStack
	r.fxaaTarget = fxaaTarget
	r.fxaaPass = fxaaPass
	r.camera = cam
	r.defaults = defaults
	r.rigBundle = rigBundle
	r.animeRampTex = animeRampTex
	r.faceSDFTex = faceSDFTex
	r.terrain = terrain
	if err := r.setupAeloriaAssets(cx, dev, defaults, envPipe, envRampTex, animeRampTex, uploadSRGB, makeCharMat); err != nil {
		return err
	}
	r.setupWorldProps(cx, dev, envPipe, defaults, envRampTex, cpuMeshes)
	r.buildStaticProps()
	r.hubStaticProps = bakeStaticProps(cx, dev, r.hubStaticProps, cpuMeshes, "aether.hub.batch")
	r.hubFountainProps = bakeStaticProps(cx, dev, r.hubFountainProps, cpuMeshes, "aether.fountain.batch")
	r.dungeonStaticProps = bakeStaticProps(cx, dev, r.dungeonStaticProps, cpuMeshes, "aether.dungeon.batch")
	return nil
}

// bakeStaticProps merges static world props that share the same material, blend
// mode, shadow flag, and spatial region into one world-space GPUMesh so Hub and
// Dungeon scenes issue ~15-20 identity-transform draws instead of 250+ per-prop
// dynamic-offset draws (mitigating https://github.com/nsgo-dev/nsgo/issues/3646).
func bakeStaticProps(cx *core.Scope, dev *gpu.Device, props []staticProp, cpuMeshes map[*render3d.GPUMesh]render3d.Mesh, labelPrefix string) []staticProp {
	if len(props) < 2 || len(cpuMeshes) == 0 {
		return props
	}
	type batchKey struct {
		mat         *toonchar.EnvMaterial
		blend       toonchar.EnvBlendMode
		castsShadow bool
		region      uint8
	}
	regionOf := func(x, z float32) uint8 {
		if x*x+z*z < 90.0*90.0 {
			return 0
		}
		var q uint8 = 1
		if x < 0 {
			q |= 2
		}
		if z < 0 {
			q |= 4
		}
		return q
	}
	buckets := make(map[batchKey][]int, 24)
	order := make([]batchKey, 0, 24)
	var unbatched []staticProp
	for i, p := range props {
		if p.draw.Mesh == nil || p.draw.Material == nil {
			continue
		}
		if _, ok := cpuMeshes[p.draw.Mesh]; !ok {
			unbatched = append(unbatched, p)
			continue
		}
		k := batchKey{
			mat:         p.draw.Material,
			blend:       p.draw.Blend,
			castsShadow: p.draw.CastsShadow,
			region:      regionOf(p.x, p.z),
		}
		if _, exists := buckets[k]; !exists {
			order = append(order, k)
		}
		buckets[k] = append(buckets[k], i)
	}

	out := make([]staticProp, 0, len(order)+len(unbatched))
	ident := math3d.Mat4Identity()
	for bi, k := range order {
		idxs := buckets[k]
		if len(idxs) == 1 {
			out = append(out, props[idxs[0]])
			continue
		}
		totalVerts := 0
		totalIdx := 0
		for _, pi := range idxs {
			cm := cpuMeshes[props[pi].draw.Mesh]
			totalVerts += len(cm.Positions)
			totalIdx += len(cm.Indices)
		}
		if totalVerts == 0 || totalIdx == 0 {
			continue
		}
		merged := render3d.Mesh{
			Positions: make([]math3d.Vec3, 0, totalVerts),
			Normals:   make([]math3d.Vec3, 0, totalVerts),
			UVs:       make([]math3d.Vec2, 0, totalVerts),
			Indices:   make([]uint32, 0, totalIdx),
		}
		var minX, minY, minZ float32 = math.MaxFloat32, math.MaxFloat32, math.MaxFloat32
		var maxX, maxY, maxZ float32 = -math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32
		var maxDistSq float32
		unlimitedDist := false
		for _, pi := range idxs {
			p := props[pi]
			if p.maxDistSq <= 0 {
				unlimitedDist = true
			} else if p.maxDistSq > maxDistSq {
				maxDistSq = p.maxDistSq
			}
			cm := cpuMeshes[p.draw.Mesh]
			baseVert := uint32(len(merged.Positions))
			xf := p.draw.Transform
			nrmMat := p.draw.Normal
			if !p.draw.HasNormal {
				nrmMat = toonchar.NormalMatrixOf(xf)
			}
			for vi, pos := range cm.Positions {
				wp := xf.TransformPoint(pos)
				merged.Positions = append(merged.Positions, wp)
				if wp.X < minX {
					minX = wp.X
				}
				if wp.Y < minY {
					minY = wp.Y
				}
				if wp.Z < minZ {
					minZ = wp.Z
				}
				if wp.X > maxX {
					maxX = wp.X
				}
				if wp.Y > maxY {
					maxY = wp.Y
				}
				if wp.Z > maxZ {
					maxZ = wp.Z
				}
				n := math3d.Vec3Up()
				if vi < len(cm.Normals) {
					n = nrmMat.TransformDir(cm.Normals[vi]).Norm()
				}
				merged.Normals = append(merged.Normals, n)
				if vi < len(cm.UVs) {
					merged.UVs = append(merged.UVs, cm.UVs[vi])
				} else {
					merged.UVs = append(merged.UVs, math3d.Vec2{})
				}
			}
			for _, ix := range cm.Indices {
				merged.Indices = append(merged.Indices, baseVert+ix)
			}
		}
		gm, err := render3d.UploadMesh(cx, dev, merged, render3d.MeshUpload{
			Label:    fmt.Sprintf("%s.%d", labelPrefix, bi),
			Retained: true,
		})
		if err != nil {
			for _, pi := range idxs {
				out = append(out, props[pi])
			}
			continue
		}
		cxP := (minX + maxX) * 0.5
		cyP := (minY + maxY) * 0.5
		czP := (minZ + maxZ) * 0.5
		rad := float32(math.Sqrt(float64((maxX-cxP)*(maxX-cxP)+(maxY-cyP)*(maxY-cyP)+(maxZ-czP)*(maxZ-czP)))) + 1.0
		if unlimitedDist || k.region == 0 {
			maxDistSq = 0
		}
		out = append(out, staticProp{
			x: cxP, y: cyP, z: czP,
			radius:    rad,
			maxDistSq: maxDistSq,
			draw: toonchar.EnvDraw{
				Mesh:        gm,
				Material:    k.mat,
				Transform:   ident,
				Normal:      ident,
				HasNormal:   true,
				CastsShadow: k.castsShadow,
				Blend:       k.blend,
			},
		})
	}
	out = append(out, unbatched...)
	return out
}

func makeStaticProp(x, y, z, radius, maxDist float32, mesh *render3d.GPUMesh, mat *toonchar.EnvMaterial, xf math3d.Mat4, blend toonchar.EnvBlendMode, castsShadow bool) staticProp {
	return staticProp{
		x: x, y: y, z: z,
		radius:    radius,
		maxDistSq: maxDist * maxDist,
		draw: toonchar.EnvDraw{
			Mesh:        mesh,
			Material:    mat,
			Transform:   xf,
			Normal:      toonchar.NormalMatrixOf(xf),
			HasNormal:   true,
			CastsShadow: castsShadow,
			Blend:       blend,
		},
	}
}

func (r *toonRenderer) buildStaticProps() {
	arenaR := sim.DefaultArenaRadius
	hub := make([]staticProp, 0, 260)
	addHub := func(p staticProp) { hub = append(hub, p) }
	addSoftShadowProp := func(dst *[]staticProp, x, y, z, radius, maxDist float32) {
		xf := math3d.Translate(math3d.Vec3{X: x, Y: y + 0.032, Z: z}).Mul(math3d.Scale(math3d.Vec3{X: radius, Y: 1, Z: radius}))
		*dst = append(*dst, makeStaticProp(x, y, z, radius+0.5, maxDist, r.discMesh, r.matShadowSoft, xf, toonchar.EnvAlpha, false))
	}

	// Precompute terrain ground heights for all static world markers.
	r.waypointY = make([]float32, len(world.Waypoints))
	for i, wp := range world.Waypoints {
		r.waypointY[i] = world.GroundHeight(r.terrain, wp.X, wp.Z)
	}
	r.chestY = make([]float32, len(world.Chests))
	for i, ch := range world.Chests {
		r.chestY[i] = world.GroundHeight(r.terrain, ch.X, ch.Z)
	}
	r.oculiY = make([]float32, len(world.Oculi))
	for i, oc := range world.Oculi {
		r.oculiY[i] = world.GroundHeight(r.terrain, oc.X, oc.Z)
	}
	r.windCurrentY = make([]float32, len(world.WindCurrents))
	for i, wc := range world.WindCurrents {
		r.windCurrentY[i] = world.GroundHeight(r.terrain, wc.X, wc.Z)
	}
	r.townNPCY = make([]float32, len(world.TownNPCs))
	for i, npc := range world.TownNPCs {
		r.townNPCY[i] = world.GroundHeight(r.terrain, npc.X, npc.Z)
	}
	r.portalY = [3]float32{
		world.GroundHeight(r.terrain, sim.HubPortalX, sim.HubPortalZ),
		world.GroundHeight(r.terrain, sim.FrostPortalX, sim.FrostPortalZ),
		world.GroundHeight(r.terrain, sim.AstralPortalX, sim.AstralPortalZ),
	}
	r.ruinsY = world.GroundHeight(r.terrain, 38.0, 22.0)
	r.wmY = world.GroundHeight(r.terrain, -26.0, -30.0)

	// Group Hub static props by material to maximize EnvRenderer material batching.
	// 1. Stone structures (carved KayKit pillars with knight banners, ruins, windmill, portal doorways, courtyard well & torches).
	const pillarCount = 8
	for i := range pillarCount {
		ang := (float64(i) + 0.5) * (2 * math.Pi / pillarCount)
		px := float32(math.Cos(ang)) * (arenaR - 2.4)
		pz := float32(math.Sin(ang)) * (arenaR - 2.4)
		py := world.GroundHeight(r.terrain, px, pz)
		yaw := float32(math.Atan2(float64(-px), float64(-pz)))
		if r.propPillar.valid() {
			addStaticWorldProp(addHub, r.propPillar, px, py+2.4, pz, 4.5, 160,
				math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.RotateY(yaw)), true)
		} else {
			addHub(makeStaticProp(px, py+2.5, pz, 4.5, 160, r.columnMesh, r.matStone, math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}), toonchar.EnvOpaque, true))
		}
		if r.propTorch.valid() && i%2 == 0 {
			tx := px + float32(math.Sin(float64(yaw)))*1.35
			tz := pz + float32(math.Cos(float64(yaw)))*1.35
			ty := world.GroundHeight(r.terrain, tx, tz)
			addStaticWorldProp(addHub, r.propTorch, tx, ty+1.1, tz, 2.2, 95,
				math3d.Translate(math3d.Vec3{X: tx, Y: ty, Z: tz}).Mul(math3d.RotateY(yaw)), false)
		}
		addSoftShadowProp(&hub, px, py, pz, 1.15, 70)
	}
	roadDirs := [][2]float32{{-0.82, -0.57}, {-0.38, 0.92}, {0.86, 0.50}}
	for _, dir := range roadDirs {
		for step := 1; step <= 8; step++ {
			d := 14.8 + float32(step)*2.4
			rx, rz := dir[0]*d, dir[1]*d
			ry := world.GroundHeight(r.terrain, rx, rz)
			xf := math3d.Translate(math3d.Vec3{X: rx, Y: ry + 0.04, Z: rz}).Mul(math3d.Scale(math3d.Vec3{X: 1.35, Y: 1, Z: 1.35}))
			addHub(makeStaticProp(rx, ry, rz, 1.8, 68, r.discMesh, r.matStone, xf, toonchar.EnvOpaque, false))
		}
	}
	ruinsX, ruinsZ, ruinsY := float32(38.0), float32(22.0), r.ruinsY
	addHub(makeStaticProp(ruinsX, ruinsY, ruinsZ, 7.0, 140, r.discMesh, r.matStone,
		math3d.Translate(math3d.Vec3{X: ruinsX, Y: ruinsY + 0.14, Z: ruinsZ}).Mul(math3d.Scale(math3d.Vec3{X: 6.4, Y: 1, Z: 6.4})),
		toonchar.EnvOpaque, false))
	for ci := range 6 {
		ang := float64(ci) * (2 * math.Pi / 6.0)
		cx, cz := ruinsX+float32(math.Cos(ang))*5.2, ruinsZ+float32(math.Sin(ang))*5.2
		cy := world.GroundHeight(r.terrain, cx, cz)
		hScale := float32(0.88)
		if ci%2 == 1 {
			hScale = 0.62
		}
		yaw := float32(math.Atan2(float64(ruinsX-cx), float64(ruinsZ-cz)))
		xf := math3d.Translate(math3d.Vec3{X: cx, Y: cy, Z: cz}).Mul(math3d.RotateY(yaw)).Mul(math3d.Scale(math3d.Vec3{X: 0.78, Y: hScale, Z: 0.78}))
		if r.propPillar.valid() {
			addStaticWorldProp(addHub, r.propPillar, cx, cy+2.2, cz, 4.0, 140, xf, true)
		} else {
			addHub(makeStaticProp(cx, cy+2.2, cz, 4.0, 140, r.columnMesh, r.matStone, xf, toonchar.EnvOpaque, true))
		}
	}
	wmX, wmZ, wmY := float32(-26.0), float32(-30.0), r.wmY
	wmBase := math3d.Translate(math3d.Vec3{X: wmX, Y: wmY, Z: wmZ}).Mul(math3d.RotateY(0.55))
	if r.propWindmill.valid() {
		addStaticWorldProp(addHub, r.propWindmill, wmX, wmY+6.2, wmZ, 11.0, 185, wmBase, true)
	} else {
		addHub(makeStaticProp(wmX, wmY+6.0, wmZ, 9.0, 180, r.windmillMesh, r.matStone, wmBase, toonchar.EnvOpaque, true))
	}
	portalCoords := [3][2]float32{
		{sim.HubPortalX, sim.HubPortalZ},
		{sim.FrostPortalX, sim.FrostPortalZ},
		{sim.AstralPortalX, sim.AstralPortalZ},
	}
	for i, pc := range portalCoords {
		py := r.portalY[i]
		yaw := float32(math.Atan2(float64(-pc[0]), float64(-pc[1])))
		if r.propArch.valid() {
			addStaticWorldProp(addHub, r.propArch, pc[0], py+2.6, pc[1], 5.4, 165,
				math3d.Translate(math3d.Vec3{X: pc[0], Y: py, Z: pc[1]}).Mul(math3d.RotateY(yaw)).Mul(math3d.Scale(math3d.Vec3{X: 0.76, Y: 0.92, Z: 0.76})), true)
		} else {
			addHub(makeStaticProp(pc[0], py+3.0, pc[1], 5.5, 160, r.archMesh, r.matStone, math3d.Translate(math3d.Vec3{X: pc[0], Y: py, Z: pc[1]}), toonchar.EnvOpaque, true))
		}
	}
	if r.propWell.valid() {
		addStaticWorldProp(addHub, r.propWell, sim.HubForgeNPCX-1.8, 1.2, sim.HubForgeNPCZ, 3.2, 105,
			math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX - 1.8, Y: 0.02, Z: sim.HubForgeNPCZ}).Mul(math3d.RotateY(0.6)).Mul(math3d.Scale(math3d.Vec3{X: 0.72, Y: 0.72, Z: 0.72})), true)
	} else {
		addHub(makeStaticProp(sim.HubForgeNPCX-1.4, 0.8, sim.HubForgeNPCZ, 2.5, 90, r.fountainMesh, r.matStone,
			math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX - 1.4, Y: 0.02, Z: sim.HubForgeNPCZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 0.42, Z: 0.36})),
			toonchar.EnvOpaque, false))
	}

	// 2. Lush Quaternius Ghibli green & sakura trees + flowering plaza-rim bushes
	// (balanced count keeps Sanctuary Plaza lush while staying well within GPU alpha-test budget).
	type treeRec struct {
		x, y, z, sc float32
		sakura      bool
		xf          math3d.Mat4
	}
	var hubTrees []treeRec
	for i := range 14 {
		ang := float64(i)*(2*math.Pi/14.0) + 0.31
		dist := arenaR + 3.8 + float32(i%3)*2.9
		if i >= 8 {
			dist = 30.0 + float32(i%4)*10.5
		}
		tx, tz := float32(math.Cos(ang))*dist, float32(math.Sin(ang))*dist
		if math.Hypot(float64(tx+16), float64(tz-40)) < 13.5 {
			continue
		}
		ty := world.GroundHeight(r.terrain, tx, tz)
		sc := float32(0.88 + 0.28*math.Mod(float64(i)*0.37, 1.0))
		xf := math3d.Translate(math3d.Vec3{X: tx, Y: ty, Z: tz}).Mul(math3d.RotateY(float32(i) * 1.15)).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc}))
		hubTrees = append(hubTrees, treeRec{x: tx, y: ty, z: tz, sc: sc, sakura: i%4 == 1, xf: xf})
	}
	if r.propTreeGreen.valid() {
		for _, tr := range hubTrees {
			prop := r.propTreeGreen
			if tr.sakura && r.propTreeSakura.valid() {
				prop = r.propTreeSakura
			}
			addStaticWorldProp(addHub, prop, tr.x, tr.y+4.2*tr.sc, tr.z, 6.2*tr.sc, 155, tr.xf, true)
		}
	} else {
		for _, tr := range hubTrees {
			addHub(makeStaticProp(tr.x, tr.y+3.0*tr.sc, tr.z, 5.2*tr.sc, 150, r.trunkMesh, r.matTreeTrunk, tr.xf, toonchar.EnvOpaque, true))
		}
		for _, tr := range hubTrees {
			addHub(makeStaticProp(tr.x, tr.y+4.2*tr.sc, tr.z, 5.5*tr.sc, 150, r.canopyMesh, r.matCanopyGreen, tr.xf, toonchar.EnvOpaque, true))
		}
	}
	for _, tr := range hubTrees {
		addSoftShadowProp(&hub, tr.x, tr.y, tr.z, 2.2*tr.sc, 75)
	}
	if r.propBush.valid() {
		for bi := range 10 {
			ang := float64(bi)*(2*math.Pi/10.0) + 0.17
			rad := arenaR + 1.1 + float32(bi%3)*1.25
			bx, bz := float32(math.Cos(ang))*rad, float32(math.Sin(ang))*rad
			by := world.GroundHeight(r.terrain, bx, bz)
			bsc := float32(0.88 + 0.34*math.Mod(float64(bi)*0.43, 1.0))
			xf := math3d.Translate(math3d.Vec3{X: bx, Y: by, Z: bz}).Mul(math3d.RotateY(float32(bi) * 1.4)).Mul(math3d.Scale(math3d.Vec3{X: bsc, Y: bsc, Z: bsc}))
			addStaticWorldProp(addHub, r.propBush, bx, by+0.8*bsc, bz, 2.4*bsc, 88, xf, false)
		}
	}

	// 3. Meadow grass tufts (strictly culled beyond 55m, never cast directional shadows).
	for i := range 56 {
		ang := float64(i) * 2.39996
		rad := 15.6 + float32(math.Sqrt(float64(i)))*5.4
		gx, gz := float32(math.Cos(ang))*rad, float32(math.Sin(ang))*rad
		if math.Hypot(float64(gx+16), float64(gz-40)) < 12.8 {
			continue
		}
		gy := world.GroundHeight(r.terrain, gx, gz)
		gsc := float32(0.85 + 0.50*math.Mod(float64(i)*0.29, 1.0))
		xf := math3d.Translate(math3d.Vec3{X: gx, Y: gy, Z: gz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: gsc, Y: gsc, Z: gsc}))
		addHub(makeStaticProp(gx, gy+0.5, gz, 1.5, 55, r.grassTuftMesh, r.matGrassTuft, xf, toonchar.EnvOpaque, false))
	}

	// 4. Medieval Blue-Roofed Cottages & Taverns (KayKit Medieval Hexagon CC0).
	cottages := [][4]float32{
		{-24.5, -18.5, 0.58, 1.05},
		{24.5, -18.5, -0.58, 1.05},
		{-25.0, 14.5, 1.18, 1.00},
		{25.0, 14.5, -1.18, 1.00},
	}
	cottageXfs := make([]math3d.Mat4, len(cottages))
	cottageYs := make([]float32, len(cottages))
	for i, c := range cottages {
		cy := world.GroundHeight(r.terrain, c[0], c[1])
		cottageYs[i] = cy
		cottageXfs[i] = math3d.Translate(math3d.Vec3{X: c[0], Y: cy, Z: c[1]}).Mul(math3d.RotateY(c[2])).Mul(math3d.Scale(math3d.Vec3{X: c[3], Y: c[3], Z: c[3]}))
	}
	if r.propCottage.valid() {
		for i, c := range cottages {
			bProp := r.propCottage
			if i%2 == 1 && r.propTavern.valid() {
				bProp = r.propTavern
			}
			addStaticWorldProp(addHub, bProp, c[0], cottageYs[i]+3.6, c[1], 8.5, 180, cottageXfs[i], true)
		}
	} else {
		for i, c := range cottages {
			addHub(makeStaticProp(c[0], cottageYs[i]+3.0, c[1], 7.0, 175, r.cottageMesh, r.matTimberWall, cottageXfs[i], toonchar.EnvOpaque, true))
		}
		for i, c := range cottages {
			addHub(makeStaticProp(c[0], cottageYs[i]+4.5, c[1], 7.5, 175, r.roofMesh, r.matRoofTile, cottageXfs[i], toonchar.EnvOpaque, true))
		}
	}
	if !r.propWindmill.valid() {
		addHub(makeStaticProp(wmX, wmY+12.5, wmZ, 6.0, 180, r.coneMesh, r.matRoofTile,
			wmBase.Mul(math3d.Translate(math3d.Vec3{Y: 11.5})).Mul(math3d.Scale(math3d.Vec3{X: 4.6, Y: 3.8, Z: 4.6})),
			toonchar.EnvOpaque, true))
	}

	// 5. Lanterns + Emerald Lake Wooden Pier.
	for i := range 6 {
		ang := float64(i) * (2 * math.Pi / 6.0)
		lx, lz := float32(math.Cos(ang))*14.2, float32(math.Sin(ang))*14.2
		ly := world.GroundHeight(r.terrain, lx, lz)
		rot := float32(math.Atan2(float64(-lx), float64(-lz))) + math.Pi/2
		lBase := math3d.Translate(math3d.Vec3{X: lx, Y: ly, Z: lz}).Mul(math3d.RotateY(rot))
		addHub(makeStaticProp(lx, ly+1.6, lz, 2.5, 90, r.lanternMesh, r.matTreeTrunk, lBase, toonchar.EnvOpaque, false))
		addHub(makeStaticProp(lx, ly+2.84, lz, 1.0, 90, r.sphereMesh, r.matBossGold,
			lBase.Mul(math3d.Translate(math3d.Vec3{X: 0.48, Y: 2.84})).Mul(math3d.Scale(math3d.Vec3{X: 0.16, Y: 0.22, Z: 0.16})),
			toonchar.EnvAdditive, false))
	}
	pierX, pierY := float32(-16.0), float32(0.24)
	addHub(makeStaticProp(pierX, pierY, 31.5, 8.0, 120, r.boxMesh, r.matTreeTrunk,
		math3d.Translate(math3d.Vec3{X: pierX, Y: pierY, Z: 31.5}).Mul(math3d.Scale(math3d.Vec3{X: 2.5, Y: 0.22, Z: 7.4})),
		toonchar.EnvOpaque, false))
	addHub(makeStaticProp(pierX+1.1, pierY+1.6, 34.8, 2.5, 110, r.lanternMesh, r.matTreeTrunk,
		math3d.Translate(math3d.Vec3{X: pierX + 1.1, Y: pierY + 0.05, Z: 34.8}).Mul(math3d.RotateY(math.Pi)),
		toonchar.EnvOpaque, false))
	addHub(makeStaticProp(pierX+0.62, pierY+2.89, 34.8, 1.0, 110, r.sphereMesh, r.matBossGold,
		math3d.Translate(math3d.Vec3{X: pierX + 0.62, Y: pierY + 2.89, Z: 34.8}).Mul(math3d.Scale(math3d.Vec3{X: 0.16, Y: 0.22, Z: 0.16})),
		toonchar.EnvAdditive, false))
	for _, pz := range []float32{28.5, 31.5, 34.6} {
		for _, pxOff := range []float32{-1.15, 1.15} {
			addHub(makeStaticProp(pierX+pxOff, pierY-0.55, pz, 2.0, 100, r.boxMesh, r.matTreeTrunk,
				math3d.Translate(math3d.Vec3{X: pierX + pxOff, Y: pierY - 0.55, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 0.26, Y: 1.55, Z: 0.26})),
				toonchar.EnvOpaque, false))
		}
	}

	// 6. Three Biome Landmarks (Dragonfrost, Amber Canyon, Emerald Wetlands).
	for fi := range 8 {
		ang := float64(fi) * (2 * math.Pi / 8.0)
		fx, fz := -158.0+float32(math.Cos(ang))*18.0, -145.0+float32(math.Sin(ang))*18.0
		fy := world.GroundHeight(r.terrain, fx, fz)
		if fi%2 == 0 {
			xf := math3d.Translate(math3d.Vec3{X: fx, Y: fy + 2.2, Z: fz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: 1.6, Y: 3.8, Z: 1.6}))
			addHub(makeStaticProp(fx, fy+2.2, fz, 5.0, 195, r.crystalMesh, r.matCrystal, xf, toonchar.EnvOpaque, false))
		} else if r.propTreeSakura.valid() {
			xf := math3d.Translate(math3d.Vec3{X: fx, Y: fy, Z: fz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: 1.1, Y: 1.15, Z: 1.1}))
			addStaticWorldProp(addHub, r.propTreeSakura, fx, fy+4.5, fz, 6.8, 195, xf, true)
		} else {
			xf := math3d.Translate(math3d.Vec3{X: fx, Y: fy, Z: fz}).Mul(math3d.Scale(math3d.Vec3{X: 1.25, Y: 1.35, Z: 1.25}))
			addHub(makeStaticProp(fx, fy+3.5, fz, 6.0, 195, r.trunkMesh, r.matTreeTrunk, xf, toonchar.EnvOpaque, true))
			addHub(makeStaticProp(fx, fy+5.0, fz, 6.5, 195, r.canopyMesh, r.matCanopyFrost, xf, toonchar.EnvOpaque, true))
		}
	}
	ay := world.GroundHeight(r.terrain, 175, -115)
	if r.propArch.valid() {
		addStaticWorldProp(addHub, r.propArch, 175, ay+5.0, -102, 10.0, 195,
			math3d.Translate(math3d.Vec3{X: 175, Y: ay, Z: -102}).Mul(math3d.Scale(math3d.Vec3{X: 1.85, Y: 1.9, Z: 1.85})), true)
	} else {
		addHub(makeStaticProp(175, ay+5.0, -102, 10.0, 195, r.archMesh, r.matSandstone,
			math3d.Translate(math3d.Vec3{X: 175, Y: ay, Z: -102}).Mul(math3d.Scale(math3d.Vec3{X: 2.1, Y: 2.2, Z: 2.1})),
			toonchar.EnvOpaque, true))
	}
	for ai := range 8 {
		ang := float64(ai) * (2 * math.Pi / 8.0)
		ax, az := 175.0+float32(math.Cos(ang))*22.0, -115.0+float32(math.Sin(ang))*22.0
		ahy := world.GroundHeight(r.terrain, ax, az)
		if ai%2 == 0 {
			xf := math3d.Translate(math3d.Vec3{X: ax, Y: ahy, Z: az}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: 1.35, Y: 1.7, Z: 1.35}))
			if r.propPillar.valid() {
				addStaticWorldProp(addHub, r.propPillar, ax, ahy+4.0, az, 6.0, 195, xf, true)
			} else {
				addHub(makeStaticProp(ax, ahy+4.0, az, 6.0, 195, r.columnMesh, r.matSandstone, xf, toonchar.EnvOpaque, true))
			}
		} else if r.propTreeGreen.valid() {
			xf := math3d.Translate(math3d.Vec3{X: ax, Y: ahy, Z: az}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.05, Z: 1.05}))
			addStaticWorldProp(addHub, r.propTreeGreen, ax, ahy+4.5, az, 6.5, 195, xf, true)
		} else {
			xf := math3d.Translate(math3d.Vec3{X: ax, Y: ahy, Z: az}).Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1.15, Z: 1.15}))
			addHub(makeStaticProp(ax, ahy+3.5, az, 5.5, 195, r.trunkMesh, r.matTreeTrunk, xf, toonchar.EnvOpaque, true))
			addHub(makeStaticProp(ax, ahy+4.8, az, 6.0, 195, r.canopyMesh, r.matCanopyGold, xf, toonchar.EnvOpaque, true))
		}
	}
	ty := world.GroundHeight(r.terrain, 98, 192)
	addHub(makeStaticProp(98, ty, 192, 13.0, 195, r.discMesh, r.matStone,
		math3d.Translate(math3d.Vec3{X: 98, Y: ty + 0.16, Z: 192}).Mul(math3d.Scale(math3d.Vec3{X: 12.0, Y: 1, Z: 12.0})),
		toonchar.EnvOpaque, false))
	for si := range 8 {
		ang := float64(si) * (2 * math.Pi / 8.0)
		sx, sz := 98.0+float32(math.Cos(ang))*10.5, 192.0+float32(math.Sin(ang))*10.5
		sy := world.GroundHeight(r.terrain, sx, sz)
		xf := math3d.Translate(math3d.Vec3{X: sx, Y: sy, Z: sz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 1.35, Z: 0.95}))
		if r.propPillar.valid() {
			addStaticWorldProp(addHub, r.propPillar, sx, sy+3.2, sz, 5.0, 195, xf, true)
		} else {
			addHub(makeStaticProp(sx, sy+3.2, sz, 5.0, 195, r.columnMesh, r.matStone, xf, toonchar.EnvOpaque, true))
		}
	}
	r.hubStaticProps = hub

	// Hub Fountain + flanking KayKit stone torches (emitted only when !lobbyPreview).
	fX, fZ := float32(0), float32(-3.8)
	fountain := make([]staticProp, 0, 8)
	addFountain := func(p staticProp) { fountain = append(fountain, p) }
	addSoftShadowProp(&fountain, fX, 0, fZ, 3.1, 100)
	fountain = append(fountain,
		makeStaticProp(fX, 1.5, fZ, 4.0, 130, r.fountainMesh, r.matStone, math3d.Translate(math3d.Vec3{X: fX, Y: 0.02, Z: fZ}), toonchar.EnvOpaque, true),
		makeStaticProp(fX, 0.76, fZ, 3.0, 130, r.discMesh, r.matWater, math3d.Translate(math3d.Vec3{X: fX, Y: 0.76, Z: fZ}).Mul(math3d.Scale(math3d.Vec3{X: 2.32, Y: 1, Z: 2.32})), toonchar.EnvAlpha, false),
	)
	if r.propTorch.valid() {
		for _, offX := range []float32{-3.2, 3.2} {
			addStaticWorldProp(addFountain, r.propTorch, fX+offX, 1.1, fZ, 2.2, 110,
				math3d.Translate(math3d.Vec3{X: fX + offX, Y: 0.02, Z: fZ}), false)
		}
	}
	r.hubFountainProps = fountain

	// Dungeon static props (carved pillars + Ghibli trees + soft shadows).
	dung := make([]staticProp, 0, 64)
	addDung := func(p staticProp) { dung = append(dung, p) }
	dungCan := make([]staticProp, 0, 12)
	for i := range pillarCount {
		ang := (float64(i) + 0.5) * (2 * math.Pi / pillarCount)
		px, pz := float32(math.Cos(ang))*(arenaR-2.4), float32(math.Sin(ang))*(arenaR-2.4)
		yaw := float32(math.Atan2(float64(-px), float64(-pz)))
		if r.propPillar.valid() {
			addStaticWorldProp(addDung, r.propPillar, px, 2.4, pz, 4.5, 0,
				math3d.Translate(math3d.Vec3{X: px, Y: 0, Z: pz}).Mul(math3d.RotateY(yaw)), true)
		} else {
			dung = append(dung, makeStaticProp(px, 2.5, pz, 4.5, 0, r.columnMesh, r.matStone, math3d.Translate(math3d.Vec3{X: px, Y: 0, Z: pz}), toonchar.EnvOpaque, true))
		}
		addSoftShadowProp(&dung, px, 0, pz, 1.15, 0)
	}
	for i := range 8 {
		ang := float64(i)*(2*math.Pi/8.0) + 0.31
		dist := arenaR + 3.8 + float32(i%3)*2.8
		tx, tz := float32(math.Cos(ang))*dist, float32(math.Sin(ang))*dist
		sc := float32(0.84 + 0.30*math.Mod(float64(i)*0.37, 1.0))
		xf := math3d.Translate(math3d.Vec3{X: tx, Y: 0, Z: tz}).Mul(math3d.RotateY(float32(i) * 1.15)).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc}))
		if r.propTreeGreen.valid() {
			tProp := r.propTreeGreen
			if i%3 == 1 && r.propTreeSakura.valid() {
				tProp = r.propTreeSakura
			}
			addStaticWorldProp(addDung, tProp, tx, 4.2*sc, tz, 6.2*sc, 0, xf, true)
		} else {
			dung = append(dung, makeStaticProp(tx, 3.0*sc, tz, 5.2*sc, 0, r.trunkMesh, r.matTreeTrunk, xf, toonchar.EnvOpaque, true))
			dungCan = append(dungCan, makeStaticProp(tx, 4.2*sc, tz, 5.5*sc, 0, r.canopyMesh, nil, xf, toonchar.EnvOpaque, true))
		}
		addSoftShadowProp(&dung, tx, 0, tz, 2.2*sc, 0)
	}
	r.dungeonStaticProps = dung
	r.dungeonCanopyProps = dungCan
}

func (r *toonRenderer) resolveCharacterAssets(dev *gpu.Device, classIdx, gender uint8, ap protocol.Appearance) classGPUAssets {
	cls := classIdx % 3
	gen := gender % 2
	ap = ap.Normalize()
	if ap == protocol.DefaultAppearance(cls) {
		return r.classAssets[cls][gen]
	}
	key := appearanceKey{classIdx: cls, gender: gen, ap: ap}
	if cached, ok := r.customLooks[key]; ok {
		return cached
	}
	// Cap cache size to prevent unbounded VRAM growth during long face-sculpting sessions.
	if len(r.customLooks) >= 48 {
		clear(r.customLooks)
	}
	base := r.classAssets[cls][gen]
	out := base

	makeCharMat := func(label string, col [3]float32, tex *render3d.GPUTexture, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{col[0], col[1], col[2], 1}
		m.BaseColorTexture = tex
		m.RampTexture = r.animeRampTex
		m.SpecularColor = [3]float32{0.16, 0.18, 0.22}
		m.SpecularThreshold = 0.78
		m.RimColor = [3]float32{0.24, 0.42, 0.66}
		m.RimThreshold = 0.76
		m.OutlineColor = [4]float32{0.16, 0.12, 0.20, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return r.charPipe.NewMaterial(r.cx, dev, r.defaults, m, label)
	}

	// Custom 3D hairstyle mesh + hair color texture.
	cm := toonchar.BuildCharacterMeshesForAppearance(r.rigBundle, cls, gen, ap)
	if hm, err := render3d.UploadSkinnedMesh(r.cx, dev, cm.Hair, render3d.MeshUpload{Label: "custom.hair", Retained: true}); err == nil {
		out.hairMesh = hm
	}
	if ht, err := render3d.UploadTexture(r.cx, dev, toonchar.AnimeHairAlbedoImage(toonchar.HairPalettes[ap.HairColor].RGB), render3d.TextureUpload{Label: "custom.hair.tex", SRGB: true, Retained: true}); err == nil {
		if hMat, err := makeCharMat("custom.hair.mat", [3]float32{1, 1, 1}, ht, 0.0018); err == nil {
			out.hairMat = hMat
		}
	}

	// Custom skin tone material.
	if sMat, err := makeCharMat("custom.skin.mat", toonchar.SkinPalettes[ap.SkinTone].MatRGB, nil, 0.0014); err == nil {
		out.skinMat = sMat
	}

	// Custom outfit colorway texture.
	if ap.OutfitColor != 0 {
		if ot, err := render3d.UploadTexture(r.cx, dev, toonchar.AnimeOutfitAlbedoImageCustom(cls, ap.OutfitColor), render3d.TextureUpload{Label: "custom.outfit.tex", SRGB: true, Retained: true}); err == nil {
			if bMat, err := makeCharMat("custom.body.mat", [3]float32{1, 1, 1}, ot, 0.0018); err == nil {
				out.bodyMat = bMat
			}
		}
	}

	// Custom 256x256 anime face (SkinTone + EyeColor + EyeStyle + EyeSize).
	if ft, err := render3d.UploadTexture(r.cx, dev, toonchar.AnimeFaceAlbedoImageCustom(gen, ap), render3d.TextureUpload{Label: "custom.face.tex", SRGB: true, Retained: true}); err == nil {
		faceDef := render3d.DefaultToonMaterial()
		faceDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
		faceDef.BaseColorTexture = ft
		faceDef.RampTexture = r.faceSDFTex
		faceDef.ShadowColor = [3]float32{0.78, 0.68, 0.72}
		faceDef.RimColor = [3]float32{0.20, 0.34, 0.48}
		faceDef.RimThreshold = 0.82
		faceDef.OutlineColor = [4]float32{0.20, 0.14, 0.18, 1}
		faceDef.OutlineWidth = 0.0014
		faceDef.OutlineClipSpace = true
		if fMat, err := r.charPipe.NewMaterial(r.cx, dev, r.defaults, faceDef, "custom.face.mat"); err == nil {
			out.faceMat = fMat
		}
	}

	r.customLooks[key] = out
	return out
}

func (r *toonRenderer) ready() bool {
	return r.envPipe != nil && r.envPipe.Valid() && r.charPipe != nil && r.charPipe.Valid()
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
		MinDistance: 0.16,
		Width:       0.38,
		WidthCurve: particles.Curve{
			{T: 0, Value: 1.0},
			{T: 1, Value: 0.04},
		},
		ColorGradient: particles.ColorCurve{
			{T: 0, Color: core.RGBA(0xbae6fd, 0.85)},
			{T: 0.5, Color: core.RGBA(0x38bdf8, 0.45)},
			{T: 1, Color: core.RGBA(0xfde68a, 0.0)},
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

func (r *toonRenderer) elementMaterial(elem uint8) *toonchar.EnvMaterial {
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

func (r *toonRenderer) addSoftShadow(x, y, z, radius float32) {
	r.envDraws = append(r.envDraws, toonchar.EnvDraw{
		Mesh:      r.discMesh,
		Material:  r.matShadowSoft,
		Transform: math3d.Translate(math3d.Vec3{X: x, Y: y + 0.032, Z: z}).Mul(math3d.Scale(math3d.Vec3{X: radius, Y: 1, Z: radius})),
		Normal:    math3d.Mat4Identity(),
		HasNormal: true,
		Blend:     toonchar.EnvAlpha,
	})
}

func (r *toonRenderer) draw(frame *gpu.Frame, snap protocol.Snapshot, localPeer netplay.PeerID, allyTarget netplay.PeerID, camYaw, camPitch, camDist float32, chestMask, waypointMask, oculiMask uint16, vfx []activeVFX, now time.Time, lobbyPreview bool, shakeAmt float32, bossFlash bool) error {
	if !r.ready() || r.skipDraw {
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
	heroPos := math3d.Vec3{}
	heroScale := float32(1.0)
	for _, p := range snap.Players {
		if p.PeerID == localPeer {
			heroPos = math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}
			heroScale = toonchar.BodyScaleFactor(p.Appearance.BodyScale)
			focus = math3d.Vec3{X: p.X, Y: p.Y + cameraLift, Z: p.Z}
			break
		}
	}

	mode := r.sceneMode
	if lobbyPreview && mode == sceneWorld {
		mode = sceneCharSelect
	}
	switch mode {
	case sceneVistaLauncher, sceneVistaLogin, sceneVistaServers, sceneVistaLoading:
		// Sweeping elevated floating-islands vista framing the Sky Citadel castle & waterfall.
		focus = math3d.Vec3{X: -6, Y: 18, Z: -44}
		camDist = 52
		camYaw = 0.08 + 0.04*float32(math.Sin(float64(elapsedSec*0.18)))
		camPitch = 0.06
		if mode == sceneVistaLoading {
			focus = math3d.Vec3{X: -14, Y: 22, Z: -48}
			camDist = 38
			camYaw = 0.14
			camPitch = 0.04
		} else if mode == sceneVistaServers {
			focus = math3d.Vec3{X: -4, Y: 15, Z: -46}
			camDist = 56
			camYaw = -0.10
			camPitch = 0.10
		}
	case sceneCharSelect:
		// Hero standing on glowing rune pedestal slightly left of center.
		focus = math3d.Vec3{X: heroPos.X + 0.68, Y: heroPos.Y + 0.98*heroScale, Z: heroPos.Z}
		camDist = 3.55
		camPitch = 0.08
	case sceneCharCreate:
		// Hero centered between left Faction/Race/Class panel & right Details panel.
		if camDist > 0 && camDist < 2.35 {
			focus = math3d.Vec3{X: heroPos.X, Y: heroPos.Y + 1.44*heroScale, Z: heroPos.Z}
			camPitch = 0.05
		} else {
			focus = math3d.Vec3{X: heroPos.X, Y: heroPos.Y + 0.98*heroScale, Z: heroPos.Z}
			camDist = 3.55
			camPitch = 0.08
		}
	case sceneMap:
		// High aerial overview looking down across the sparkling sea and 7 floating islands.
		focus = math3d.Vec3{X: -4, Y: 10, Z: -48}
		camDist = 92
		camYaw = 0.02
		camPitch = 1.12
	case sceneDialogue:
		// Cinematic medium close-up on Tide Priestess NPC on the left third.
		focus = math3d.Vec3{X: heroPos.X + 0.72, Y: heroPos.Y + 1.24, Z: heroPos.Z}
		camDist = 2.45
		camYaw = 0.18
		camPitch = 0.06
	default:
		if camDist <= 0 {
			camDist = cameraDistance
		}
		if camPitch <= 0 {
			camPitch = cameraPitch
		}
		if shakeAmt > 0.001 {
			focus.X += float32(math.Sin(float64(elapsedSec*65))) * shakeAmt
			focus.Y += float32(math.Cos(float64(elapsedSec*78))) * shakeAmt * 0.7
		}
	}

	orbit := scene3d.NewOrbitController(focus, camDist)
	orbit.SetAngles(camYaw, camPitch)
	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, cameraFOV, float32(w)/float32(h), cameraNear, cameraFar)
	orbit.Apply(cam)
	r.lastViewProj = cam.ViewProj()
	r.hasViewProj = true
	frustum := extractFrustum(r.lastViewProj)
	r.camera.WriteCamera(cam)
	r.skyPipe.WriteCamera(cam)

	r.envDraws = r.envDraws[:0]
	r.charDraws = r.charDraws[:0]
	r.shadowCasters = r.shadowCasters[:0]
	r.trailPipe.Reset()
	hasTrails := false
	animT := float32(snap.Tick) / float32(sim.DefaultTickRate)

	isFrost := snap.Zone == protocol.ZoneDungeon && snap.EncounterIndex == 1
	isAstral := snap.Zone == protocol.ZoneDungeon && snap.EncounterIndex == 2
	plazaMat := r.matPlaza
	if isFrost {
		plazaMat = r.matFrostFloor
	} else if isAstral {
		plazaMat = r.matAstralFloor
	}

	const shadowHalfBox = float32(36.0)
	addShadowCaster := func(x, z float32, mesh *render3d.GPUMesh, xf math3d.Mat4) {
		if len(r.shadowCasters) >= 64 || mesh == nil || !mesh.Valid() {
			return
		}
		dx := x - focus.X
		dz := z - focus.Z
		if dx >= -shadowHalfBox && dx <= shadowHalfBox && dz >= -shadowHalfBox && dz <= shadowHalfBox {
			r.shadowCasters = append(r.shadowCasters, shadowCaster{mesh: mesh, transform: xf})
		}
	}

	// Sculpted individual Dragonspine-inspired misty mountain peaks framing the horizon sky around the player.
	peakRing := float32(138.0)
	if snap.Zone == protocol.ZoneHub {
		peakRing = 250.0
	}
	for i := range 9 {
		ang := float64(i)*(2*math.Pi/9.0) + 0.25
		dist := peakRing + float32(i%3)*22.0
		mx := focus.X*0.35 + float32(math.Cos(ang))*dist
		mz := focus.Z*0.35 + float32(math.Sin(ang))*dist
		if !frustum.intersectsSphere(mx, 18.0, mz, 95.0) {
			continue
		}
		sc := float32(0.88 + float64(i%4)*0.22)
		if snap.Zone == protocol.ZoneHub {
			sc *= 1.45
		}
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.mountainMesh,
			Material:  r.matMountain,
			Transform: math3d.Translate(math3d.Vec3{X: mx, Y: -6.0, Z: mz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: sc * 1.1, Y: sc * 0.9, Z: sc * 1.1})),
			Blend:     toonchar.EnvOpaque,
		})
	}

	emitStaticProps := func(props []staticProp, matOverride *toonchar.EnvMaterial) {
		for i := range props {
			p := &props[i]
			dx := p.x - focus.X
			dz := p.z - focus.Z
			shBox := shadowHalfBox + p.radius
			if p.draw.CastsShadow && dx >= -shBox && dx <= shBox && dz >= -shBox && dz <= shBox && len(r.shadowCasters) < 64 {
				r.shadowCasters = append(r.shadowCasters, shadowCaster{mesh: p.draw.Mesh, transform: p.draw.Transform})
			}
			if p.maxDistSq > 0 && dx*dx+dz*dz > p.maxDistSq {
				continue
			}
			if !frustum.intersectsSphere(p.x, p.y, p.z, p.radius) {
				continue
			}
			d := p.draw
			if matOverride != nil {
				d.Material = matOverride
			}
			r.envDraws = append(r.envDraws, d)
		}
	}

	r.drawAeloriaSkyWorld(elapsedSec, snap.Zone, mode, frustum)

	if snap.Zone == protocol.ZoneHub {
		// Frustum + squared-distance culled 8x8 chunked four-biome continent terrain (640m x 640m).
		const terrainMaxDistSq = float32(230.0 * 230.0)
		for _, ch := range r.terrainChunks {
			dx := ch.cx - focus.X
			dz := ch.cz - focus.Z
			if dx*dx+dz*dz > terrainMaxDistSq || !frustum.intersectsSphere(ch.cx, 0, ch.cz, 64.0) {
				continue
			}
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      ch.mesh,
				Material:  r.matBiomeGround,
				Transform: math3d.Mat4Identity(),
				Normal:    math3d.Mat4Identity(),
				HasNormal: true,
				Blend:     toonchar.EnvOpaque,
			})
		}
		if focus.X*focus.X+focus.Z*focus.Z < 175.0*175.0 {
			if frustum.intersectsSphere(0, 0, 0, 16.0) {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.discMesh,
					Material:  plazaMat,
					Transform: math3d.Translate(math3d.Vec3{Y: 0.022}).Mul(math3d.Scale(math3d.Vec3{X: 14.8, Y: 1, Z: 14.8})),
					Normal:    math3d.Mat4Identity(),
					HasNormal: true,
					Blend:     toonchar.EnvAlpha,
				})
			}
			if frustum.intersectsSphere(-16, -0.32, 40, 14.0) {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.discMesh,
					Material:  r.matWater,
					Transform: math3d.Translate(math3d.Vec3{X: -16, Y: -0.32, Z: 40}).Mul(math3d.Scale(math3d.Vec3{X: 12.6, Y: 1, Z: 12.6})),
					Normal:    math3d.Mat4Identity(),
					HasNormal: true,
					Blend:     toonchar.EnvAlpha,
				})
			}
		}
		if ldx, ldz := focus.X+65, focus.Z-170; ldx*ldx+ldz*ldz < 220.0*220.0 && frustum.intersectsSphere(-65, -0.42, 170, 54.0) {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.discMesh,
				Material:  r.matWater,
				Transform: math3d.Translate(math3d.Vec3{X: -65, Y: -0.42, Z: 170}).Mul(math3d.Scale(math3d.Vec3{X: 52.0, Y: 1, Z: 52.0})),
				Normal:    math3d.Mat4Identity(),
				HasNormal: true,
				Blend:     toonchar.EnvAlpha,
			})
		}

		// Precomputed static Hub architecture (skipped during clean Aeloria vista/showcase modes).
		isCleanVista := mode == sceneVistaLauncher || mode == sceneVistaLogin || mode == sceneVistaServers ||
			mode == sceneVistaLoading || mode == sceneCharSelect || mode == sceneCharCreate || mode == sceneMap
		if !isCleanVista {
			emitStaticProps(r.hubStaticProps, nil)
		}
		if !lobbyPreview && !isCleanVista {
			emitStaticProps(r.hubFountainProps, nil)
			if frustum.intersectsSphere(0, 3.8, -3.8, 1.5) {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matCrystal,
					Transform: math3d.Translate(math3d.Vec3{X: 0, Y: 3.80 + 0.14*float32(math.Sin(float64(elapsedSec*2.6))), Z: -3.8}).Mul(math3d.RotateY(elapsedSec * 0.9)).Mul(math3d.Scale(math3d.Vec3{X: 0.48, Y: 0.68, Z: 0.48})),
					Blend:     toonchar.EnvOpaque,
				})
			}
		}

		// Floating luminous Anemo dandelion wind motes + overworld landmarks (skipped in clean vista/showcase modes).
		if !isCleanVista {
			if focus.X*focus.X+focus.Z*focus.Z < 55.0*55.0 {
				for i := range 12 {
					seed := float32(i) * 1.73
					mx := float32(math.Sin(float64(seed*2.1+elapsedSec*0.18))) * 15.5
					mz := float32(math.Cos(float64(seed*1.7+elapsedSec*0.14))) * 15.5
					my := 1.2 + float32(math.Mod(float64(elapsedSec*0.42+seed*3.1), 5.2))
					if !frustum.intersectsSphere(mx, my, mz, 0.5) {
						continue
					}
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  r.matGlowMote,
						Transform: math3d.Translate(math3d.Vec3{X: mx, Y: my, Z: mz}).Mul(math3d.RotateY(camYaw)).Mul(math3d.Scale(math3d.Vec3{X: 0.24, Y: 0.24, Z: 0.24})),
						Blend:     toonchar.EnvAdditive,
					})
				}
			}

			// Rotating NW Windmill sails (skipped when textured world_windmill.glb already includes its sculpted sails).
			if !r.propWindmill.valid() {
				if dx, dz := -26.0-focus.X, -30.0-focus.Z; dx*dx+dz*dz < 180.0*180.0 && frustum.intersectsSphere(-26.0, r.wmY+9.8, -30.0, 9.5) {
					wmBase := math3d.Translate(math3d.Vec3{X: -26.0, Y: r.wmY, Z: -30.0}).Mul(math3d.RotateY(0.55))
					sailXf := wmBase.Mul(math3d.Translate(math3d.Vec3{Y: 9.8, Z: 2.35})).Mul(math3d.RotateZ(elapsedSec * 0.45))
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.sailMesh,
						Material:  r.matSailCloth,
						Transform: sailXf,
						Blend:     toonchar.EnvOpaque,
					})
				}
			}

			// Eastern Ruins floating golden relic crystal.
			if dx, dz := 38.0-focus.X, 22.0-focus.Z; dx*dx+dz*dz < 140.0*140.0 && frustum.intersectsSphere(38.0, r.ruinsY+2.35, 22.0, 2.0) {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matGoldFX,
					Transform: math3d.Translate(math3d.Vec3{X: 38.0, Y: r.ruinsY + 2.35 + 0.16*float32(math.Sin(float64(elapsedSec*2.1))), Z: 22.0}).Mul(math3d.RotateY(elapsedSec * 0.85)).Mul(math3d.Scale(math3d.Vec3{X: 0.55, Y: 0.88, Z: 0.55})),
					Blend:     toonchar.EnvOpaque,
				})
			}

			// Authoritative Anemo Wind Current Updrafts (culled beyond 75m or outside frustum).
			for wi, wc := range world.WindCurrents {
				dx, dz := wc.X-focus.X, wc.Z-focus.Z
				if dx*dx+dz*dz > 75.0*75.0 {
					continue
				}
				wy := r.windCurrentY[wi]
				if !frustum.intersectsSphere(wc.X, wy+wc.LiftHeight*0.45, wc.Z, wc.LiftHeight*0.6+wc.Radius) {
					continue
				}
				for ring := range 4 {
					phase := float32(math.Mod(float64(elapsedSec*1.15+float32(ring)*0.25+float32(wi)*0.17), 1.0))
					ry := wy + 0.35 + phase*wc.LiftHeight*0.82
					rad := wc.Radius * (0.46 + 0.34*float32(math.Sin(float64(phase)*math.Pi)))
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  r.matHealFX,
						Transform: math3d.Translate(math3d.Vec3{X: wc.X, Y: ry, Z: wc.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec*2.6 + float32(ring))).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 1})),
						Blend:     toonchar.EnvAdditive,
					})
				}
				for m := range 2 {
					phase := float32(math.Mod(float64(elapsedSec*0.9+float32(m)*0.5+float32(wi)*0.41), 1.0))
					ang := elapsedSec*3.2 + float32(m)*3.14159
					mx := wc.X + float32(math.Cos(float64(ang)))*wc.Radius*0.55
					mz := wc.Z + float32(math.Sin(float64(ang)))*wc.Radius*0.55
					my := wy + 0.6 + phase*wc.LiftHeight*0.85
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  r.matGlowMote,
						Transform: math3d.Translate(math3d.Vec3{X: mx, Y: my, Z: mz}).Mul(math3d.RotateY(camYaw)).Mul(math3d.Scale(math3d.Vec3{X: 0.28, Y: 0.28, Z: 0.28})),
						Blend:     toonchar.EnvAdditive,
					})
				}
			}

			// Animated Domain Gateway veils, energy halos, and floating keystones (stone arches are in hubStaticProps).
			portalGates := [3]struct {
				x, z    float32
				veilMat *toonchar.EnvMaterial
				coreMat *toonchar.EnvMaterial
			}{
				{sim.HubPortalX, sim.HubPortalZ, r.matPortalAzure, r.matCrystal},
				{sim.FrostPortalX, sim.FrostPortalZ, r.matPortalFrost, r.matShield},
				{sim.AstralPortalX, sim.AstralPortalZ, r.matPortalGold, r.matGoldFX},
			}
			for i, pg := range portalGates {
				dx, dz := pg.x-focus.X, pg.z-focus.Z
				if dx*dx+dz*dz > 160.0*160.0 {
					continue
				}
				py := r.portalY[i]
				if !frustum.intersectsSphere(pg.x, py+3.0, pg.z, 4.5) {
					continue
				}
				portalYaw := float32(math.Atan2(float64(-pg.x), float64(-pg.z)))
				portalBase := math3d.Translate(math3d.Vec3{X: pg.x, Y: py, Z: pg.z}).Mul(math3d.RotateY(portalYaw))
				r.envDraws = append(r.envDraws,
					toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  pg.veilMat,
						Transform: portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 1.95})).Mul(math3d.RotateZ(elapsedSec * 0.35)).Mul(math3d.Scale(math3d.Vec3{X: 1.24, Y: 1.72, Z: 1})),
						Blend:     toonchar.EnvAlpha,
					},
					toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  pg.coreMat,
						Transform: portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 1.95})).Mul(math3d.RotateZ(-elapsedSec * 0.7)).Mul(math3d.Scale(math3d.Vec3{X: 1.08, Y: 1.48, Z: 1})),
						Blend:     toonchar.EnvAdditive,
					},
					toonchar.EnvDraw{
						Mesh:      r.crystalMesh,
						Material:  pg.coreMat,
						Transform: portalBase.Mul(math3d.Translate(math3d.Vec3{Y: 5.25 + 0.12*float32(math.Sin(float64(elapsedSec*2.4)))})).Mul(math3d.RotateY(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 0.52, Z: 0.36})),
						Blend:     toonchar.EnvOpaque,
					},
				)
			}

			// Animated NPC station crystals.
			if frustum.intersectsSphere(sim.HubForgeNPCX-1.4, 1.4, sim.HubForgeNPCZ, 1.5) {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matBossCast,
					Transform: math3d.Translate(math3d.Vec3{X: sim.HubForgeNPCX - 1.4, Y: 1.38, Z: sim.HubForgeNPCZ}).Mul(math3d.RotateY(elapsedSec * 1.6)).Mul(math3d.Scale(math3d.Vec3{X: 0.38, Y: 0.50, Z: 0.38})),
					Blend:     toonchar.EnvOpaque,
				})
			}
			if frustum.intersectsSphere(sim.HubQuestNPCX+1.35, 1.9, sim.HubQuestNPCZ, 1.5) {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matHealFX,
					Transform: math3d.Translate(math3d.Vec3{X: sim.HubQuestNPCX + 1.35, Y: 1.85 + 0.14*float32(math.Sin(float64(elapsedSec*2.5))), Z: sim.HubQuestNPCZ}).Mul(math3d.RotateY(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.65, Z: 0.42})),
					Blend:     toonchar.EnvOpaque,
				})
			}

			// Sculpted Teleport Waypoints & Statues of The Seven across all 4 biomes.
			for i, wp := range world.Waypoints {
				dx, dz := wp.X-focus.X, wp.Z-focus.Z
				if dx*dx+dz*dz > 175.0*175.0 {
					continue
				}
				wy := r.waypointY[i]
				if !frustum.intersectsSphere(wp.X, wy+2.5, wp.Z, 4.5) {
					continue
				}
				unlocked := waypointMask&(1<<uint(i)) != 0
				orbMat := r.matStone
				if unlocked {
					orbMat = r.matCrystal
				}
				colScaleY := float32(0.55)
				orbH := float32(3.15)
				if wp.IsStatue {
					colScaleY = 0.92
					orbH = 4.95
				}
				colXf := math3d.Translate(math3d.Vec3{X: wp.X, Y: wy, Z: wp.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.56, Y: colScaleY, Z: 0.56}))
				r.addSoftShadow(wp.X, wy, wp.Z, 1.25)
				if r.propPillar.valid() {
					r.envDraws = appendWorldPropDraws(r.envDraws, r.propPillar, colXf, true)
				} else {
					addShadowCaster(wp.X, wp.Z, r.columnMesh, colXf)
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.columnMesh,
						Material:  r.matStone,
						Transform: colXf,
						Blend:     toonchar.EnvOpaque,
					})
				}
				r.envDraws = append(r.envDraws,
					toonchar.EnvDraw{
						Mesh:      r.crystalMesh,
						Material:  orbMat,
						Transform: math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + orbH + 0.16*float32(math.Sin(float64(elapsedSec*2.8+float32(i)))), Z: wp.Z}).Mul(math3d.RotateY(elapsedSec * 1.2)).Mul(math3d.Scale(math3d.Vec3{X: 0.58, Y: 0.92, Z: 0.58})),
						Blend:     toonchar.EnvOpaque,
					},
					toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  orbMat,
						Transform: math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + orbH, Z: wp.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.05, Z: 1.05})),
						Blend:     toonchar.EnvAdditive,
					},
				)
				if wp.IsStatue && unlocked {
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  r.matBossGold,
						Transform: math3d.Translate(math3d.Vec3{X: wp.X, Y: wy + orbH + 0.4, Z: wp.Z}).Mul(math3d.RotateZ(-elapsedSec * 0.8)).Mul(math3d.Scale(math3d.Vec3{X: 1.35, Y: 1.35, Z: 1})),
						Blend:     toonchar.EnvAdditive,
					})
				}
			}

			// 12 Collectible Floating Anemoculi (culled by squared distance & frustum).
			for i, oc := range world.Oculi {
				if oculiMask&(1<<uint(i)) != 0 {
					continue
				}
				dx, dz := oc.X-focus.X, oc.Z-focus.Z
				if dx*dx+dz*dz > 135.0*135.0 {
					continue
				}
				oy := r.oculiY[i] + oc.Y + 0.25*float32(math.Sin(float64(elapsedSec*3.0+float32(i))))
				if !frustum.intersectsSphere(oc.X, oy, oc.Z, 1.5) {
					continue
				}
				r.envDraws = append(r.envDraws,
					toonchar.EnvDraw{
						Mesh:      r.crystalMesh,
						Material:  r.matHealFX,
						Transform: math3d.Translate(math3d.Vec3{X: oc.X, Y: oy, Z: oc.Z}).Mul(math3d.RotateY(elapsedSec * 2.2)).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.56, Z: 0.42})),
						Blend:     toonchar.EnvAdditive,
					},
					toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  r.matCrystal,
						Transform: math3d.Translate(math3d.Vec3{X: oc.X, Y: oy, Z: oc.Z}).Mul(math3d.RotateY(elapsedSec * 1.4)).Mul(math3d.Scale(math3d.Vec3{X: 0.82, Y: 0.82, Z: 1})),
						Blend:     toonchar.EnvAdditive,
					},
				)
			}

			// Sculpted Vaulted Treasure Chests (culled by squared distance & frustum).
			for i, ch := range world.Chests {
				dx, dz := ch.X-focus.X, ch.Z-focus.Z
				if dx*dx+dz*dz > 125.0*125.0 {
					continue
				}
				cy := r.chestY[i]
				if !frustum.intersectsSphere(ch.X, cy+0.8, ch.Z, 2.0) {
					continue
				}
				opened := chestMask&(1<<uint(i)) != 0
				chestMat := r.matGoldFX
				if opened {
					chestMat = r.matTreeTrunk
				}
				r.addSoftShadow(ch.X, cy, ch.Z, 0.95)
				chestXf := math3d.Translate(math3d.Vec3{X: ch.X, Y: cy, Z: ch.Z}).Mul(math3d.RotateY(float32(i) * 0.7))
				if r.propChest.valid() {
					r.envDraws = appendWorldPropDraws(r.envDraws, r.propChest, chestXf, true)
					if !opened {
						r.envDraws = append(r.envDraws, toonchar.EnvDraw{
							Mesh:      r.thinRingMesh,
							Material:  r.matBossGold,
							Transform: math3d.Translate(math3d.Vec3{X: ch.X, Y: cy + 0.14, Z: ch.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 1.4)).Mul(math3d.Scale(math3d.Vec3{X: 0.92, Y: 0.92, Z: 1})),
							Blend:     toonchar.EnvAdditive,
						})
					}
				} else {
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.chestMesh,
						Material:  chestMat,
						Transform: chestXf,
						Blend:     toonchar.EnvOpaque,
					})
				}
			}
		} // end !isCleanVista

		// Living Sanctuary Town NPCs (skip skeletal eval & WriteBuffer when >48m or outside frustum).
		if !lobbyPreview {
			for i, npc := range world.TownNPCs {
				dx, dz := npc.X-focus.X, npc.Z-focus.Z
				if dx*dx+dz*dz > 48.0*48.0 {
					continue
				}
				ny := r.townNPCY[i]
				if !frustum.intersectsSphere(npc.X, ny+1.1, npc.Z, 2.2) {
					continue
				}
				animSt, err := r.getPeerAnim(dev, netplay.PeerID(900001+i))
				if err != nil {
					continue
				}
				r.addSoftShadow(npc.X, ny, npc.Z, 0.72)
				worldMat := math3d.Translate(math3d.Vec3{X: npc.X, Y: ny, Z: npc.Z}).Mul(math3d.RotateY(npc.Yaw))
				npcWear := vrmWearSpec{
					hairHex: 0xc9d8eb, eyeHex: 0x5fb8f0,
					topHex: 0xf0e8d8, skirtHex: 0x286299, shoeHex: 0x243b5c,
					trimHex: 0xf2c14e, cloakHex: 0x286299, gemHex: 0x66e3ff,
					weaponKind: "staff", showCloak: true, showChest: true,
				}
				if i%3 == 1 {
					npcWear.hairHex, npcWear.topHex, npcWear.skirtHex, npcWear.cloakHex = 0xf0c988, 0xb84040, 0x6b3a2e, 0x8f2d2d
				} else if i%3 == 2 {
					npcWear.hairHex, npcWear.topHex, npcWear.skirtHex, npcWear.cloakHex = 0x3b3d54, 0x45357d, 0x2c2059, 0x4d3a8a
				}
				if !r.appendVRMCharacterDraws(dev, animSt, worldMat, toonchar.AnimState{Time: elapsedSec}, dt, npcWear, false) {
					joints, headFwd, headRight := animSt.animator.Evaluate(toonchar.AnimState{Time: elapsedSec}, worldMat, dt)
					if err := animSt.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
						continue
					}
					ca := r.classAssets[npc.ClassIdx%3][npc.Gender%2]
					r.appendCharacterDraws(ca, ca.bodyMat, animSt.palette, headFwd, headRight)
				}
			}
		}
	} else {
		r.drawAeloriaSunkenTempleArena(dev, snap, elapsedSec, dt, bossFlash)
	}

	// Translucent Boss floor mechanic rune telegraph (see stone flagstones right through it!).
	if snap.Boss.TelegraphRadius > 0 && snap.Boss.TelegraphKind != protocol.TelegraphNone {
		teleMat := r.matAvoid
		if snap.Boss.TelegraphKind == protocol.TelegraphStack {
			teleMat = r.matStack
		}
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.discMesh,
			Material:  teleMat,
			Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.045, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: snap.Boss.TelegraphRadius, Y: 1, Z: snap.Boss.TelegraphRadius})),
			Blend:     toonchar.EnvAlpha,
		})
		innerR := snap.Boss.TelegraphRadius * (0.18 + 0.82*snap.Boss.TelegraphProgress)
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  r.matBossGold,
			Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.10, Z: snap.Boss.TelegraphZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: innerR, Y: innerR, Z: 1})),
			Blend:     toonchar.EnvAdditive,
		})
	}

	// Fallback legacy sculpted boss only when VRM rig is unavailable.
	if snap.Zone == protocol.ZoneDungeon && snap.Boss.HP > 0 && r.vrmRig == nil {
		bossMat := r.matBossP1
		accentMat := r.matBossGold
		bossGeo := r.bossArmorMesh
		if isFrost {
			bossMat = r.matCrystal
			accentMat = r.matShield
			bossGeo = r.bossFrostMesh
		} else if isAstral {
			bossMat = r.matBossGold
			accentMat = r.matArcaneFX
			bossGeo = r.bossAstralMesh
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
		if bossFlash {
			bossMat = r.matBossCast
		}
		bob := float32(math.Sin(float64(animT*2.4))) * 0.14
		bossBase := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y + bob, Z: snap.Boss.Z}).Mul(math3d.RotateY(snap.Boss.Yaw))
		addShadowCaster(snap.Boss.X, snap.Boss.Z, bossGeo, bossBase)
		r.addSoftShadow(snap.Boss.X, snap.Boss.Y, snap.Boss.Z, 2.3)
		r.envDraws = append(r.envDraws,
			// Translucent crimson target rune circle beneath Boss
			toonchar.EnvDraw{
				Mesh:      r.discMesh,
				Material:  r.matAvoid,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 0.04, Z: snap.Boss.Z}).Mul(math3d.Scale(math3d.Vec3{X: 2.35, Y: 1, Z: 2.35})),
				Blend:     toonchar.EnvAlpha,
			},
			// Heroic sculpted Boss body
			toonchar.EnvDraw{Mesh: bossGeo, Material: bossMat, Transform: bossBase, Blend: toonchar.EnvOpaque},
			// Colossal glowing runic greatsword gripped firmly in Boss's right gauntlet (swings during cast/attacks)
			toonchar.EnvDraw{
				Mesh:      r.bossBladeMesh,
				Material:  r.matGoldFX,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{X: 1.44, Y: 1.28, Z: 0.16})).Mul(math3d.RotateX(0.32 + 0.45*snap.Boss.CastProgress + 0.14*float32(math.Sin(float64(elapsedSec*2.8))))).Mul(math3d.RotateZ(-0.22)),
				Blend:     toonchar.EnvOpaque,
			},
			// Glowing arcane solar core crystal in chest
			toonchar.EnvDraw{
				Mesh:      r.crystalMesh,
				Material:  r.matBossCast,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 2.25, Z: 0.72})).Mul(math3d.Scale(math3d.Vec3{X: 0.34, Y: 0.44, Z: 0.34})),
				Blend:     toonchar.EnvAdditive,
			},
			// Sleek delicate additive golden astrolabe crown rings hovering high behind head (vertical + horizontal crown so silhouette pops from any angle)
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  accentMat,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 4.10, Z: -0.55})).Mul(math3d.RotateZ(elapsedSec * 0.7)).Mul(math3d.Scale(math3d.Vec3{X: 1.45, Y: 1.45, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			},
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matBossGold,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 4.25})).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(-elapsedSec * 1.15)).Mul(math3d.Scale(math3d.Vec3{X: 1.32, Y: 1.32, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			},
			// Sleek glowing celestial energy wings flanking Boss's back
			toonchar.EnvDraw{
				Mesh:      r.crystalMesh,
				Material:  accentMat,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{X: -1.95, Y: 2.90, Z: -0.75})).Mul(math3d.RotateZ(0.72)).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 1.45, Z: 0.22})),
				Blend:     toonchar.EnvAdditive,
			},
			toonchar.EnvDraw{
				Mesh:      r.crystalMesh,
				Material:  accentMat,
				Transform: bossBase.Mul(math3d.Translate(math3d.Vec3{X: 1.95, Y: 2.90, Z: -0.75})).Mul(math3d.RotateZ(-0.72)).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 1.45, Z: 0.22})),
				Blend:     toonchar.EnvAdditive,
			},
		)
		if snap.Boss.Flags&protocol.BossFlagShielded != 0 {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matCrystal,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 1.65, Z: snap.Boss.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 1.2)).Mul(math3d.Scale(math3d.Vec3{X: 2.75, Y: 2.75, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Encounter Adds & Open-World Monsters (Kiln-sculpted Slimes, Ruin Stalkers, Abyss Mages, World Elites).
	var localTargetID uint32 = sim.BossEntityID
	for _, p := range snap.Players {
		if p.PeerID == localPeer && p.TargetID != 0 {
			localTargetID = p.TargetID
			break
		}
	}
	for _, add := range snap.Adds {
		if snap.Zone == protocol.ZoneHub {
			dx, dz := add.X-focus.X, add.Z-focus.Z
			if dx*dx+dz*dz > 135.0*135.0 || !frustum.intersectsSphere(add.X, add.Y+1.5, add.Z, 3.0) {
				continue
			}
		}
		elemMat := r.elementMaterial(add.Element)
		r.addSoftShadow(add.X, add.Y, add.Z, 0.90)
		switch add.Kind {
		case 1: // Glossy Genshin-style expressive anime Elemental Slime facing the hero!
			bounce := float32(math.Abs(math.Sin(float64(elapsedSec*4.2+float32(add.EntityID))))) * 0.44
			squash := 1.0 + 0.14*float32(math.Cos(float64(elapsedSec*8.4+float32(add.EntityID))))
			s := float32(1.42)
			slimeMesh := r.slimeMesh
			slimeMat := elemMat
			if r.genshinSlimeMesh != nil {
				slimeMesh = r.genshinSlimeMesh
				slimeMat = r.genshinSlimeMaterial(add.Element)
			}
			yawToHero := float32(math.Atan2(float64(focus.X-add.X), float64(focus.Z-add.Z)))
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      slimeMesh,
					Material:  slimeMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + bounce, Z: add.Z}).Mul(math3d.RotateY(yawToHero)).Mul(math3d.Scale(math3d.Vec3{X: s * squash, Y: s / squash, Z: s * squash})),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.12, Z: add.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 1.6)).Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.05, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
			)
		case 2: // Ruin Stalker armored golem
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.bossArmorMesh,
					Material:  r.matStone,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.56, Y: 0.56, Z: 0.56})),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.sphereMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 1.48, Z: add.Z + 0.25}).Mul(math3d.Scale(math3d.Vec3{X: 0.24, Y: 0.24, Z: 0.24})),
					Blend:     toonchar.EnvAdditive,
				},
			)
		case 3: // Abyss Mage
			hover := add.Y + 0.95 + 0.18*float32(math.Sin(float64(elapsedSec*3.4+float32(add.EntityID))))
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.coneMesh,
					Material:  r.matBossP2,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: hover - 0.55, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.25, Y: 1.35, Z: 1.25})),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.coneMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: hover + 0.95, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 0.72, Z: 0.95})),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  elemMat,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: hover + 0.2, Z: add.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 2.2)).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 0.95, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
			)
		case 4: // World Boss Elite Sentinel
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.bossArmorMesh,
					Material:  r.matBossP2,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.85, Y: 0.85, Z: 0.85})),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matBossGold,
					Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 3.25, Z: add.Z}).Mul(math3d.RotateZ(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1.15, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
			)
		default: // Frost Crystal dungeon add
			hover := add.Y + 1.45 + 0.18*float32(math.Sin(float64(elapsedSec*3.4+float32(add.EntityID))))
			cMat := math3d.Translate(math3d.Vec3{X: add.X, Y: hover, Z: add.Z}).Mul(math3d.RotateY(elapsedSec * 1.5))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.crystalMesh,
				Material:  r.matCrystal,
				Transform: cMat.Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 1.32, Z: 1.0})),
				Blend:     toonchar.EnvOpaque,
			})
		}
		if localTargetID == add.EntityID {
			pulse := float32(1.38 + 0.12*math.Sin(float64(elapsedSec*6.0)))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matBossGold,
				Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.12, Z: add.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: pulse, Y: pulse, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		} else {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matAvoid,
				Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 0.08, Z: add.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 1.12, Y: 1.12, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Skinned 6-part anime party members with SpringBones hair/cape, Face SDF, soft shadows & GPU Trails.
	camBasis, hasBasis := render3d.NewCameraBasis(cam.ViewMatrix(), cam.ProjMatrix())
	for _, p := range snap.Players {
		animState, err := r.getPeerAnim(dev, p.PeerID)
		if err != nil {
			return err
		}

		// Smooth 20Hz sim-tick velocity into 60fps render frames without dropping to 0 between ticks!
		dtSec := float32(dt.Seconds())
		if dtSec <= 0 {
			dtSec = 1.0 / 60.0
		}
		if animState.hasPrev {
			dist := float32(math.Hypot(float64(p.X-animState.prevX), float64(p.Z-animState.prevZ)))
			if dist > 0.0005 {
				simDT := elapsedSec - animState.lastSimMoveSec
				if simDT < 0.012 {
					simDT = 0.012
				}
				if simDT > 0.16 {
					simDT = dtSec
				}
				instSpeed := dist / simDT
				if instSpeed > 12.0 {
					instSpeed = 12.0
				}
				animState.smoothSpeed += (instSpeed - animState.smoothSpeed) * min(float32(1), dtSec*14)
				animState.lastSimMoveSec = elapsedSec
				animState.prevX, animState.prevY, animState.prevZ = p.X, p.Y, p.Z
			} else if elapsedSec-animState.lastSimMoveSec > 0.095 {
				// No movement for >95ms (~2 sim ticks): decay smoothly back to idle!
				animState.smoothSpeed += (0 - animState.smoothSpeed) * min(float32(1), dtSec*12)
				if animState.smoothSpeed < 0.04 {
					animState.smoothSpeed = 0
				}
			}
			// Angular turn velocity (wrapped shortest angle) drives hair & skirt whip on turns.
			dYaw := p.Yaw - animState.prevYaw
			for dYaw > math.Pi {
				dYaw -= 2 * math.Pi
			}
			for dYaw < -math.Pi {
				dYaw += 2 * math.Pi
			}
			instYawVel := dYaw / dtSec
			animState.smoothYawVel += (instYawVel - animState.smoothYawVel) * min(float32(1), dtSec*10)
			animState.prevYaw = p.Yaw
		} else {
			animState.prevX, animState.prevY, animState.prevZ = p.X, p.Y, p.Z
			animState.prevYaw = p.Yaw
			animState.lastSimMoveSec = elapsedSec
			animState.hasPrev = true
		}
		speed := animState.smoothSpeed
		yawVel := animState.smoothYawVel

		groundY := float32(0)
		if snap.Zone == protocol.ZoneHub {
			groundY = world.GroundHeight(r.terrain, p.X, p.Z)
		}
		airborne := p.Y > groundY+0.20 || p.Flags&protocol.PlayerFlagGliding != 0
		r.addSoftShadow(p.X, groundY, p.Z, 0.72)

		bodyScale := toonchar.BodyScaleFactor(p.Appearance.BodyScale)
		worldMat := math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}).
			Mul(math3d.RotateY(p.Yaw)).
			Mul(math3d.Scale(math3d.Vec3{X: bodyScale, Y: bodyScale, Z: bodyScale}))
		animInput := toonchar.AnimState{
			Speed:    speed,
			YawVel:   yawVel,
			Airborne: airborne,
			Casting:  p.CastingSlot > 0,
			Down:     p.Flags&protocol.PlayerFlagDown != 0,
			Time:     elapsedSec,
		}
		animState.trail.Update(dt)
		if p.Flags&(protocol.PlayerFlagDashing|protocol.PlayerFlagGliding) != 0 || speed > 5.5 {
			animState.trail.AddPoint(math3d.Vec3{X: p.X, Y: p.Y + 1.05, Z: p.Z})
		}
		if hasBasis && animState.trail.PointCount() >= 2 {
			r.trailPipe.AppendTrail(animState.trail, camBasis)
			hasTrails = true
		}

		if r.customAvatarMesh != nil && r.customAvatarMat != nil && p.PeerID == localPeer {
			joints, _, _ := animState.animator.Evaluate(animInput, worldMat, dt)
			if err := animState.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
				return err
			}
			avMat := r.customAvatarMat
			if p.Flags&protocol.PlayerFlagShielded != 0 {
				avMat = r.matShieldChar
			}
			r.charDraws = append(r.charDraws, toonchar.Draw{
				Mesh:        r.customAvatarMesh,
				Material:    avMat,
				SkinPalette: animState.palette,
			})
		} else {
			presetIdx := -1
			var eqPtr *[protocol.EquipSlots]string
			if p.PeerID == localPeer {
				presetIdx = r.activePresetIdx
				if r.hasLocalEquipped {
					eqPtr = &r.localEquipped
				}
			}
			inLobbyPreview := r.sceneMode == sceneCharSelect || r.sceneMode == sceneCharCreate
			wear := buildWearSpecWithEquipped(p.Class, p.Appearance, p.GearVisual, eqPtr, inLobbyPreview, presetIdx)
			usedVRM := r.appendVRMCharacterDraws(
				dev, animState, worldMat,
				animInput,
				dt,
				wear,
				p.Flags&protocol.PlayerFlagShielded != 0,
			)
			if !usedVRM {
				joints, headFwd, headRight := animState.animator.Evaluate(animInput, worldMat, dt)
				if err := animState.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
					return err
				}
				ca := r.resolveCharacterAssets(dev, p.Class, p.Gender, p.Appearance)
				bodyMat := ca.bodyMat
				if p.Flags&protocol.PlayerFlagShielded != 0 {
					bodyMat = r.matShieldChar
				}
				r.appendCharacterDraws(ca, bodyMat, animState.palette, headFwd, headRight)
			}
		}

		if p.Flags&protocol.PlayerFlagGliding != 0 {
			wingBase := worldMat.Mul(math3d.Translate(math3d.Vec3{Y: 1.52, Z: -0.25}))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.gliderMesh,
				Material:  r.matGoldFX,
				Transform: wingBase,
				Blend:     toonchar.EnvOpaque,
			})
		}
		if allyTarget != 0 && p.PeerID == allyTarget {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.08, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 1.05, Y: 1.05, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		}
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 1.0, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 2.0)).Mul(math3d.Scale(math3d.Vec3{X: 0.92, Y: 0.92, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		}
		if p.Flags&protocol.PlayerFlagCursed != 0 {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.crystalMesh,
				Material:  r.matCurse,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 2.35 + 0.10*float32(math.Sin(float64(animT*8))), Z: p.Z}).Mul(math3d.RotateY(elapsedSec * 3.0)).Mul(math3d.Scale(math3d.Vec3{X: 0.28, Y: 0.34, Z: 0.28})),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Luminous additive 3D Combat VFX.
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
				slashMat := math3d.Translate(math3d.Vec3{X: fx.ev.FromX, Y: 1.15, Z: fx.ev.FromZ}).
					Mul(math3d.RotateY(yaw - 0.8 + u*1.6)).
					Mul(math3d.Scale(math3d.Vec3{X: 1.1 + u*0.4, Y: 1.0, Z: 1.1 + u*0.4}))
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.slashMesh, Material: r.matBossGold, Transform: slashMat, Blend: toonchar.EnvAdditive})
			} else {
				px := fx.ev.FromX + dx*u
				pz := fx.ev.FromZ + dz*u
				py := 1.25 + float32(math.Sin(float64(u)*math.Pi))*0.95
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matArcaneFX,
					Transform: math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.RotateY(u * 8)).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 0.36, Z: 0.36})),
					Blend:     toonchar.EnvAdditive,
				})
			}
			if u > 0.55 {
				su := (u - 0.55) / 0.45
				for k := range 6 {
					ang := float64(k)*(math.Pi/3) + float64(fx.ev.ID)
					sx := fx.ev.ToX + float32(math.Cos(ang))*su*1.75
					sz := fx.ev.ToZ + float32(math.Sin(ang))*su*1.75
					sy := 1.3 + su*0.95
					sc := 0.32 * (1.0 - su*0.65)
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  r.matGlowMote,
						Transform: math3d.Translate(math3d.Vec3{X: sx, Y: sy, Z: sz}).Mul(math3d.RotateY(camYaw)).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc})),
						Blend:     toonchar.EnvAdditive,
					})
				}
			}
		case protocol.EventHeal, protocol.EventDispel:
			rad := 0.75 + 1.15*u
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matHealFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 0.2 + u*2.2, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
			)
		case protocol.EventInterrupt, protocol.EventPhaseChange:
			burst := 0.9 + 2.4*u
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matBossGold,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 2.0, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		case protocol.EventTaunt:
			rad := 1.0 + 3.4*u
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.FromX, Y: 0.22, Z: fx.ev.FromZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		case protocol.EventReaction, protocol.EventCritHit:
			burst := 0.9 + 2.5*u
			mat := r.matBossGold
			partMat := r.matGlowMote
			if fx.ev.Kind == protocol.EventReaction {
				mat = r.matArcaneFX
				partMat = r.matCrystal
			}
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  mat,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.5, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
				toonchar.EnvDraw{
					Mesh:      r.slashMesh,
					Material:  r.matBossGold,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.65, Z: fx.ev.ToZ}).Mul(math3d.RotateY(u * 4.5)).Mul(math3d.Scale(math3d.Vec3{X: burst * 0.7, Y: 1.2, Z: burst * 0.7})),
					Blend:     toonchar.EnvAdditive,
				},
			)
			// 12-particle radial elemental burst for crisp Genshin impact feedback.
			for k := range 12 {
				ang := float64(k)*(2*math.Pi/12.0) + float64(fx.ev.ID)*0.37
				rad := 0.45 + u*2.85*(0.75+0.25*float32(k%3))
				px := fx.ev.ToX + float32(math.Cos(ang))*rad
				pz := fx.ev.ToZ + float32(math.Sin(ang))*rad
				py := 1.25 + float32(math.Sin(float64(u)*math.Pi))*1.6 + float32(k%3)*0.22
				sc := 0.36 * (1.0 - u*0.72)
				pm := partMat
				if k%2 == 1 {
					pm = mat
				}
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.vDiscMesh,
					Material:  pm,
					Transform: math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.RotateY(camYaw)).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc})),
					Blend:     toonchar.EnvAdditive,
				})
			}
		case protocol.EventSkillBurst:
			// Dramatic Elemental AoE / Elemental Burst VFX: triple shockwave rings + radiant sky pillar + 16 radial elemental meteors!
			wave := 1.2 + 7.2*u
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matBossGold,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 0.25 + u*1.1, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: wave, Y: wave, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matArcaneFX,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 0.65 + u*2.8, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: wave * 0.72, Y: wave * 0.72, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
				toonchar.EnvDraw{
					Mesh:      r.crystalMesh,
					Material:  r.matBossGold,
					Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 1.5 + u*3.6, Z: fx.ev.ToZ}).Mul(math3d.RotateY(u * 6.0)).Mul(math3d.Scale(math3d.Vec3{X: 0.75 * (1 - u*0.6), Y: 4.5 * (1 - u*0.4), Z: 0.75 * (1 - u*0.6)})),
					Blend:     toonchar.EnvAdditive,
				},
			)
			for k := range 16 {
				ang := float64(k)*(2*math.Pi/16.0) + float64(fx.ev.ID)*0.41
				rad := 0.8 + u*6.2*(0.7+0.3*float32(k%3))
				px := fx.ev.ToX + float32(math.Cos(ang))*rad
				pz := fx.ev.ToZ + float32(math.Sin(ang))*rad
				py := 1.0 + float32(math.Sin(float64(u)*math.Pi))*3.2 + float32(k%4)*0.35
				sc := 0.48 * (1.0 - u*0.65)
				pm := r.matBossGold
				if k%3 == 1 {
					pm = r.matArcaneFX
				} else if k%3 == 2 {
					pm = r.matCrystal
				}
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.vDiscMesh,
					Material:  pm,
					Transform: math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.RotateY(camYaw)).Mul(math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc})),
					Blend:     toonchar.EnvAdditive,
				})
			}
		case protocol.EventLootDrop:
			rad := 0.6 + 0.6*u
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matBossGold,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 0.35 + u*3.2, Z: fx.ev.ToZ}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Luminous Genshin Mondstadt daytime atmosphere with airy azure aerial perspective mist.
	sunDir := math3d.Vec3{X: -0.45, Y: -0.68, Z: -0.56}.Norm()
	atmo := toonchar.EnvSceneAtmosphere{
		SunDirection:  sunDir,
		SunColor:      [3]float32{1.0, 0.96, 0.88},
		SunIntensity:  1.15,
		SkyAmbient:    [3]float32{0.34, 0.48, 0.70},
		GroundAmbient: [3]float32{0.28, 0.36, 0.24},
		FogColor:      [3]float32{0.66, 0.86, 0.98},
		FogSunColor:   [3]float32{1.00, 0.94, 0.80},
		FogDensity:    0.0072,
		FogStart:      22.0,
		Time:          elapsedSec,
	}
	if isFrost {
		atmo.FogColor = [3]float32{0.76, 0.88, 0.98}
		atmo.SkyAmbient = [3]float32{0.42, 0.56, 0.78}
	} else if isAstral {
		atmo.FogColor = [3]float32{0.42, 0.44, 0.72}
		atmo.FogSunColor = [3]float32{0.96, 0.82, 0.52}
	}

	charLight := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: sunDir,
			Color:     math3d.Vec3{X: 1.0, Y: 0.97, Z: 0.91},
			Intensity: 1.05,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.36, Y: 0.42, Z: 0.56},
			Intensity: 0.95,
		},
	}

	if err := r.postStack.Resize(dev, uint32(w), uint32(h)); err != nil {
		return err
	}
	if r.fxaaTarget != nil {
		if _, err := r.fxaaTarget.Resize(dev, uint32(w), uint32(h)); err != nil {
			return err
		}
	}
	if err := r.postStack.SetCamera(cam); err != nil {
		return err
	}
	if hasTrails {
		if err := r.trailPipe.Upload(); err != nil {
			return err
		}
	}

	// Real-time 512x512 3x3 PCF Directional Shadow Map pass.
	// Skip shadow re-render while stationary in Hub (static casters) and pace moving/dungeon
	// shadow updates to every 2nd frame to minimize per-caster WriteBuffer MTLBuffer churn
	// on macOS Metal (https://github.com/nsgo-dev/nsgo/issues/3572).
	r.shadowTick++
	movedDistSq := (focus.X-r.lastShadowFocusX)*(focus.X-r.lastShadowFocusX) + (focus.Z-r.lastShadowFocusZ)*(focus.Z-r.lastShadowFocusZ)
	needShadowPass := !r.shadowValid || r.lastShadowZone != snap.Zone || r.prevShadOff != r.shadowsOff || (!r.shadowsOff && movedDistSq > 4.0)
	if !needShadowPass && !r.shadowsOff {
		if snap.Zone == protocol.ZoneDungeon {
			needShadowPass = r.shadowTick%2 == 0
		} else if movedDistSq > 0.12 && r.shadowTick%2 == 0 {
			needShadowPass = true
		}
	}
	if needShadowPass {
		shadowCfg := render3d.DefaultDirectionalShadowConfig()
		shadowCfg.Direction = sunDir
		shadowCfg.Target = math3d.Vec3{X: focus.X, Y: 0, Z: focus.Z}
		shadowCfg.OrthoSize = 68.0
		shadowCfg.DepthRange = 130.0
		shadowCfg.Resolution = r.shadowMap.Resolution()
		shadowCfg.DepthBias = 0.0022
		shadowCfg.NormalBias = 0.06
		shadowCfg.PCFKernel = render3d.ShadowFilterPCF3x3
		shadowCfg.Strength = 0.85
		if r.shadowsOff {
			shadowCfg.Strength = 0.0
		}
		shadowCfg.TexelSnap = true
		if _, err := r.shadowMap.Update(dev, shadowCfg); err != nil {
			return err
		}
		shadowPass := r.shadowMap.BeginShadowPass(dev, frame)
		if !r.shadowsOff {
			for _, sc := range r.shadowCasters {
				r.shadowMap.DrawCaster(shadowPass, sc.mesh, sc.transform)
			}
		}
		shadowPass.End()
		r.shadowValid = true
		r.prevShadOff = r.shadowsOff
		r.lastShadowZone = snap.Zone
		r.lastShadowFocusX = focus.X
		r.lastShadowFocusZ = focus.Z
	}
	shadowGroup := r.shadowMap.BindGroup()

	r.envPipe.Begin()
	r.charPipe.Begin()

	pass := r.postStack.BeginScenePass(frame, skyColor)
	// 1. Opaque painterly world, mountains, cottages, trees, bosses, monsters (receiving 3x3 PCF shadows!).
	if err := r.envPipe.Draw(dev, pass, r.camera.BindGroup(), shadowGroup, atmo, toonchar.EnvOpaque, r.envDraws...); err != nil {
		pass.End()
		return err
	}
	// 2. Sculpted 6-part anime heroes & NPCs with razor-thin outlines & Face SDF.
	if err := r.charPipe.Draw(dev, pass, r.camera.BindGroup(), charLight, r.charDraws...); err != nil {
		pass.End()
		return err
	}
	// 3. Makoto Shinkai / Mondstadt hand-painted cloud skybox at far depth 1.0.
	r.skyPipe.Draw(pass, r.skyGroup)
	// 4. Translucent alpha pass: soft contact shadows, feathered stone plaza, shimmering water, Domain portal veils, translucent telegraphs.
	if err := r.envPipe.Draw(dev, pass, r.camera.BindGroup(), shadowGroup, atmo, toonchar.EnvAlpha, r.envDraws...); err != nil {
		pass.End()
		return err
	}
	// 5. Additive luminous glow pass: wind motes, delicate astrolabe halos, energy slashes, magic VFX + 3D ribbon trails.
	if !r.vfxOff {
		if err := r.envPipe.Draw(dev, pass, r.camera.BindGroup(), shadowGroup, atmo, toonchar.EnvAdditive, r.envDraws...); err != nil {
			pass.End()
			return err
		}
		if hasTrails {
			r.trailPipe.Draw(pass, r.camera.BindGroup())
		}
	}
	pass.End()

	if r.fxaaTarget != nil && r.fxaaPass != nil && r.fxaaPass.Valid() {
		if err := r.postStack.ApplyScene(dev, frame, r.fxaaTarget.Texture()); err != nil {
			return err
		}
		fxPass := frame.BeginRenderPass(gpu.RenderPassDesc{
			Label: "aether.fxaa.present",
			ColorAttachments: []gpu.ColorAttachment{{
				LoadOp:     gpu.LoadClear,
				StoreOp:    gpu.StoreStore,
				ClearColor: skyColor,
			}},
		})
		if err := r.fxaaPass.Draw(fxPass, r.fxaaTarget.Texture()); err != nil {
			fxPass.End()
			return err
		}
		fxPass.End()
	} else {
		if err := r.postStack.ApplyScene(dev, frame, nil); err != nil {
			return err
		}
	}
	frame.Submit()
	r.frames++
	return nil
}

func (r *toonRenderer) appendCharacterDraws(ca classGPUAssets, bodyMat *render3d.GPUToonMaterial, pal *render3d.GPUSkinPalette, headFwd, headRight math3d.Vec3) {
	r.charDraws = append(r.charDraws,
		toonchar.Draw{Mesh: ca.bodyMesh, Material: bodyMat, SkinPalette: pal},
		toonchar.Draw{Mesh: ca.skinMesh, Material: ca.skinMat, SkinPalette: pal},
		toonchar.Draw{Mesh: ca.accentsMesh, Material: ca.accentsMat, SkinPalette: pal},
		toonchar.Draw{Mesh: ca.hairMesh, Material: ca.hairMat, SkinPalette: pal},
		toonchar.Draw{Mesh: ca.weaponMesh, Material: ca.weaponMat, SkinPalette: pal},
		toonchar.Draw{
			Mesh:        ca.faceMesh,
			Material:    ca.faceMat,
			SkinPalette: pal,
			FaceSDF:     true,
			FaceSoft:    0.06,
			HeadForward: headFwd,
			HeadRight:   headRight,
		},
	)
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
			hill := float32(math.Sin(ang*3.0)*2.2+math.Cos(ang*5.0+0.6)*1.1) + 3.2
			y := rf * rf * hill
			m.Positions = append(m.Positions, math3d.Vec3{X: x, Y: y, Z: z})
			m.UVs = append(m.UVs, math3d.Vec2{X: sf * 10, Y: rf * 4})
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
