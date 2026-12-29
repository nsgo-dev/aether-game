package main

import (
	"fmt"
	"image"
	"log"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/particles"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

var skyColor = core.RGB(0x7ac4fa)

// loadOptionalAvatar loads the -avatar .glb when one is set. It returns (nil, nil) without a path, and (nil, err) for a file that cannot be used, so callers fall back to the default character model instead of failing renderer setup.
func loadOptionalAvatar(path string) (*toonchar.CustomAvatar, error) {
	if path == "" {
		return nil, nil
	}
	av, err := toonchar.LoadAnimatedAvatarGLB(path)
	if err != nil {
		return nil, err
	}
	return av, nil
}

const (
	plazaRadius           = world.PlazaRadius
	cameraFOV             = 0.86
	cameraNear            = 0.15
	cameraFar             = 380.0
	cameraDistance        = 11.8
	cameraPitch           = 0.34
	cameraLift            = 1.42
	lobbyCameraDist       = 2.9
	lobbyCameraPitch      = 0.06
	lobbyCloseupDist      = 1.55
	lobbyCloseupThreshold = 2.35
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

const (
	// waterDrawRangePad is how far beyond its shore a lake stays drawn from the camera focus.
	waterDrawRangePad = 168.0
	// waterCullPad widens a lake's culling sphere past its radius so the shoreline never pops at the screen edge.
	waterCullPad = 2.0
)

// appendWaterDraws adds one translucent water disc per lake in bodies (world.WaterBodies, the same lakes the server swims in) that is within range of the camera focus and passes visible.
func appendWaterDraws(draws []toonchar.EnvDraw, bodies []world.WaterBodyDef, focusX, focusZ float32, visible func(x, y, z, radius float32) bool, mesh *render3d.GPUMesh, mat *toonchar.EnvMaterial) []toonchar.EnvDraw {
	for _, wb := range bodies {
		dx, dz := focusX-wb.X, focusZ-wb.Z
		reach := wb.Radius + waterDrawRangePad
		if dx*dx+dz*dz >= reach*reach || !visible(wb.X, wb.Surface, wb.Z, wb.Radius+waterCullPad) {
			continue
		}
		draws = append(draws, toonchar.EnvDraw{
			Mesh:      mesh,
			Material:  mat,
			Transform: math3d.Translate(math3d.Vec3{X: wb.X, Y: wb.Surface, Z: wb.Z}).Mul(math3d.Scale(math3d.Vec3{X: wb.Radius, Y: 1, Z: wb.Radius})),
			Normal:    math3d.Mat4Identity(),
			HasNormal: true,
			Blend:     toonchar.EnvAlpha,
		})
	}
	return draws
}

type staticProp struct {
	x, y, z   float32
	radius    float32
	maxDistSq float32
	motion    districtMotion
	detail    *detailRange
	draw      toonchar.EnvDraw
}

const shadowHalfBox = float32(36.0)

type shadowCaster struct {
	mesh      *render3d.GPUMesh
	transform math3d.Mat4
}

type activeVFX struct {
	ev        protocol.CombatEvent
	startedAt time.Time
	duration  time.Duration
}

type peerAnimState struct {
	animator       *toonchar.Animator
	vrmAnim        *toonchar.VRMAnimator
	palette        *render3d.GPUSkinPalette
	mountAnim      *toonchar.MountAnimator
	mountPalette   *render3d.GPUSkinPalette
	trail          *render3d.Trail
	act            playerAnimTracker
	prevX          float32
	prevY          float32
	prevZ          float32
	facing         float32
	sampleSpeed    float32
	movingFrames   uint8
	gapDT          float32
	gapSpeed       float32
	lastCombined   bool
	lastZone       uint8
	lastSimMoveSec float32
	smoothSpeed    float32
	smoothYawVel   float32
	hasPrev        bool
	paletteDirty   bool
	lodPhase       bool
	lastJoints     []math3d.Mat4
	lastVRMRoot    math3d.Mat4
	lastVRMInput   toonchar.AnimState
	lodAccumDT     time.Duration
	steps          stepClock
	handClear      [2]bool
	lastSplashTick uint64
}

func (r *toonRenderer) supportHeight(x, z float32) float32 {
	h := world.GroundHeight(r.terrain, x, z)
	if roof, ok := world.DistrictRoof(r.terrain, x, z); ok {
		return max(h, roof)
	}
	return h
}

// Hysteresis rejects tiny waterline oscillations and repeated draws of a single pose.
func (a *peerAnimState) handEnteredWater(side int, gap float32) bool {
	if gap > .015 {
		a.handClear[side] = true
	} else if gap < -.015 && a.handClear[side] {
		a.handClear[side] = false
		return true
	}
	return false
}

// Sample speed only on position updates. Integrate the filter every render frame, even when multiple frames share a snapshot.
func (a *peerAnimState) trackMotion(p protocol.PlayerSnapshot, zone uint8, now, dt float32, airborne bool) float32 {
	dx, dz := p.X-a.prevX, p.Z-a.prevZ
	d2 := dx*dx + dz*dz
	reset := !a.hasPrev || a.lastZone != zone || d2 > 9 || math.Abs(float64(p.Y-a.prevY)) > 3
	if reset || p.MoveMode != protocol.MoveModeSwim {
		a.handClear = [2]bool{}
		a.lastSplashTick = 0
	}
	if reset {
		a.steps = stepClock{last: -1}
		a.hasPrev = true
		a.lastZone = zone
		a.prevX, a.prevY, a.prevZ = p.X, p.Y, p.Z
		a.facing, a.lastSimMoveSec = p.Yaw, now
		a.sampleSpeed, a.smoothSpeed, a.smoothYawVel = 0, 0, 0
		a.movingFrames = 0
		a.gapDT = 0
		a.lastCombined = false
		a.vrmAnim = nil
		a.lastJoints = nil
		a.paletteDirty = false
		a.lodAccumDT = 0
		return p.Yaw
	}
	dt = max(dt, .001)
	// Six consecutive updates distinguish a per-frame trajectory from 20 Hz snapshots repeated at common render rates, including 24 Hz.
	const continuousFrames = 6
	const hold = .075
	if d2 > 0.0005*0.0005 {
		distance := float32(math.Sqrt(float64(d2)))
		elapsed := now - a.lastSimMoveSec
		combined := false
		if a.gapDT > 0 {
			// Compare a genuine restart with travel spanning the stationary frames. Never include a long idle interval.
			span := dt + a.gapDT
			errorDistance := math.Abs(float64(distance - a.gapSpeed*span))
			combined = a.gapDT <= hold && errorDistance <= float64(.5*a.gapSpeed*a.gapDT)
			if combined {
				elapsed = span
				// Consecutive combined samples indicate a switch back to sparse snapshots.
				if a.lastCombined {
					a.movingFrames = 0
				}
			} else {
				elapsed = dt
				a.steps.tracking = false
			}
		} else if elapsed > 1.5*dt || elapsed <= 0 {
			a.movingFrames = 0
			if elapsed > hold+dt*.5 || elapsed <= 0 {
				elapsed = max(dt, .05)
			}
		}
		a.movingFrames = min(a.movingFrames+1, continuousFrames)
		a.sampleSpeed = min(12, distance/elapsed)
		if combined {
			// Braking already applied the exponential decay. Restore just the missing input for the held time.
			a.smoothSpeed += a.sampleSpeed * float32(1-math.Exp(-20*float64(a.gapDT)))
		}
		a.lastCombined = combined
		a.gapDT = 0
		a.lastSimMoveSec = now
		a.prevX, a.prevZ = p.X, p.Z
	} else if a.movingFrames == continuousFrames || now-a.lastSimMoveSec > hold {
		if a.movingFrames == continuousFrames {
			if a.sampleSpeed > 0 {
				a.gapSpeed = a.sampleSpeed
			} else {
				a.steps.tracking = false
			}
			if a.gapDT <= hold {
				a.gapDT += dt
			}
		}
		a.sampleSpeed = 0
	}
	a.prevY = p.Y
	response := float32(1 - math.Exp(-20*float64(dt)))
	a.smoothSpeed += (a.sampleSpeed - a.smoothSpeed) * response
	if a.smoothSpeed < .03 {
		a.smoothSpeed = 0
	}
	maxRate := 12.
	if !airborne && p.MountID == 0 && (p.MoveMode == protocol.MoveModeGround || p.MoveMode == protocol.MoveModeWalk) && a.smoothSpeed <= .25 {
		// A pivot needs separate lift and landing frames. Keep each half-step within half the available support-foot twist, even on a long frame.
		maxRate = min(8., .4/float64(dt))
	}
	a.turnTowards(p.Yaw, float64(dt), maxRate)
	return a.facing
}

// Split at the instant the capped turn becomes exponential so a long frame cannot skip the start of deceleration.
func (a *peerAnimState) turnTowards(target float32, dt, maxRate float64) {
	const follow, smooth = 16., 20.
	delta := math.Remainder(float64(target)-float64(a.facing), 2*math.Pi)
	rate := math.Copysign(maxRate, delta)
	velocity := float64(a.smoothYawVel)
	linear := min(dt, max(0, (math.Abs(delta)-maxRate/follow)/maxRate))
	turn := rate * linear
	if linear > 0 {
		velocity = rate + (velocity-rate)*math.Exp(-smooth*linear)
	}
	if remaining := dt - linear; remaining > 0 {
		gap := delta - turn
		decay := math.Exp(-follow * remaining)
		filter := math.Exp(-smooth * remaining)
		turn += gap * (1 - decay)
		// Integrate the bank response against the changing angular speed over the same interval.
		velocity = velocity*filter + follow*gap*smooth*(decay-filter)/(smooth-follow)
	}
	a.facing = float32(math.Remainder(float64(a.facing)+turn, 2*math.Pi))
	a.smoothYawVel = float32(velocity)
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
	studioSky  *gpu.BindGroup
	skyGroups  [weatherCount]*gpu.BindGroup
	shadowMap  *render3d.DirectionalShadowMap
	trailPipe  *render3d.TrailRenderer
	particles  *particleSystem3D
	postStack  *render3d.PostStack3D
	fxaaTarget *render3d.RenderTexture
	fxaaPass   *render3d.FXAAPass
	camera     *render3d.CameraBuffer
	defaults   *render3d.MaterialDefaults

	rigBundle          *toonchar.RigBundle // allocated only when -avatar is set
	loadHero           func() error        // uploads the hero; nil once syncHero has run it
	heroRetryAt        time.Time           // when syncHero retries a failed hero download; zero while none has failed
	vrmRig             *toonchar.RigBundle
	vrmParts           []vrmGPUPart
	vrmLooks           map[vrmLookKey]*vrmLookMats
	vrmWardrobe        *vrmWardrobeGPUMeshes
	vrmWardrobeMats    map[uint64]*vrmWardrobeMatSet
	sceneMode          sceneViewMode
	lobbyViewport      core.Size
	landscape          *landscapeTextures // the downloaded terrain, building and foliage sheets on the GPU (landscape.go)
	activePresetIdx    int
	localEquipped      [protocol.EquipSlots]string
	hasLocalEquipped   bool
	localWeaponEnhance uint8
	localWeaponEnchant uint8
	gatherMask         uint16
	animeRampTex       *render3d.GPUTexture
	avatarClips        *toonchar.AvatarClips
	stepSound          sfx.EventSound
	customAvatarMesh   *render3d.GPUSkinnedMesh
	customAvatarMat    *render3d.GPUToonMaterial
	peerAnims          map[netplay.PeerID]*peerAnimState
	lastDrawAt         time.Time
	startTime          time.Time
	shadowsOff         bool
	vfxOff             bool
	skipDraw           bool
	prevShadOff        bool
	weather            weatherBlend
	hasWeather         bool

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

	discMesh        *render3d.GPUMesh
	studioDial      *render3d.GPUMesh
	matStudioBrass  *toonchar.EnvMaterial
	vDiscMesh       *render3d.GPUMesh
	mountainMesh    *render3d.GPUMesh
	terrainChunks   []terrainChunk
	terrainChunkSet map[*render3d.GPUMesh]struct{}
	terrain         *world3d.Heightmap
	sphereMesh      *render3d.GPUMesh

	field    map[string]*worldPropGPU
	scenery  map[string]*render3d.GPUMesh
	beamMesh *render3d.GPUMesh

	// Sculpted foliage, prop, Kiln GLB, Boss & VFX meshes.
	thinRingMesh *render3d.GPUMesh
	crystalMesh  *render3d.GPUMesh
	trunkMesh    *render3d.GPUMesh
	canopyMesh   *render3d.GPUMesh
	slashMesh    *render3d.GPUMesh

	// Kiln boss models (kilnBossModels), skinned to their boss rigs; nil while the world zone is downloading or when a model failed to load, in which case the boss falls back to the VRM (dungeon) or the field sentinel model (world boss).
	kilnBosses [kilnBossCount]*kilnBossGPU
	// loadKilnBosses uploads the boss models not uploaded yet; setupKilnBosses sets it and syncZoneModels calls it again after a zone download.
	loadKilnBosses func()
	// bossInstances animates the one live boss of each model.
	bossInstances [kilnBossCount]*kilnBossInstance
	// anims turns snapshots into the animation states of players, bosses and monsters.
	anims *animWorld
	// Kiln-sculpted open-world enemy models by world.EnemyTypes id (enemy_models.go); a missing entry falls back to the procedural look of the monster's Kind.
	enemyModels map[string]*enemyModelGPU

	// CC0 textured world architecture, nature & cel-shaded anime slimes.
	propCastle     *worldPropGPU
	propCottage    *worldPropGPU
	propTavern     *worldPropGPU
	propWindmill   *worldPropGPU
	propWell       *worldPropGPU
	propPillar     *worldPropGPU
	propArch       *worldPropGPU
	propTorch      *worldPropGPU
	propChest      *worldPropGPU
	propTreeGreen  *worldPropGPU
	propTreeSakura *worldPropGPU
	propBush       *worldPropGPU
	mountModels    [len(mountVisualSpecs)]*mountSkinnedGPU
	// loadMountModels uploads the mount models not uploaded yet; setupMountModels sets it and syncZoneModels calls it again after a zone download.
	loadMountModels func()
	petModels       *petModelsGPU
	toonSlimeMesh   *render3d.GPUMesh
	matSlimeTide    *toonchar.EnvMaterial
	matSlimeGale    *toonchar.EnvMaterial
	matSlimeStorm   *toonchar.EnvMaterial
	matSlimeEmber   *toonchar.EnvMaterial
	matSlimeFrost   *toonchar.EnvMaterial

	// biomeProps holds each biome's signature props by model name (biomePropSpecs in world_props.go).
	biomeProps map[string]*worldPropGPU

	lastViewProj math3d.Mat4
	hasViewProj  bool

	// Stylized environment & VFX materials (opaque, translucent alpha, additive glow).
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
	matTreeTrunk   *toonchar.EnvMaterial
	matCanopyGreen *toonchar.EnvMaterial
	matStone       *toonchar.EnvMaterial
	matPortalAzure *toonchar.EnvMaterial
	matPortalFrost *toonchar.EnvMaterial
	matPortalGold  *toonchar.EnvMaterial
	matGateFrame   *toonchar.EnvMaterial
	districtGates  [len(world.FastTravelSpots) - world.FirstDistrict]districtGate
	matGlowMote    *toonchar.EnvMaterial
	matLampGlow    *toonchar.EnvMaterial
	matRainStreak  *toonchar.EnvMaterial
	matRainSplash  *toonchar.EnvMaterial
	matSnowflake   *toonchar.EnvMaterial
	matCrystal     *toonchar.EnvMaterial
	matBossP2      *toonchar.EnvMaterial
	matBossCast    *toonchar.EnvMaterial
	matBossGold    *toonchar.EnvMaterial
	matAvoid       *toonchar.EnvMaterial
	matStack       *toonchar.EnvMaterial
	matShield      *toonchar.EnvMaterial
	matShieldChar  *render3d.GPUToonMaterial
	matCurse       *toonchar.EnvMaterial
	matHealFX      *toonchar.EnvMaterial
	matArcaneFX    *toonchar.EnvMaterial
	matGoldFX      *toonchar.EnvMaterial

	// Per-frame scratch for the snapshot's ExtTagTelegraphs ground decals.
	teleScratch  []protocol.Telegraph
	decalScratch []groundDecal

	envDraws               []toonchar.EnvDraw
	charDraws              []toonchar.Draw
	vrmRanges              []vrmDrawRange
	vrmScratch             []toonchar.Draw
	vrmJoints              [render3d.MaxSkinJoints]math3d.Mat4
	shadowCasters          []shadowCaster
	hubStaticProps         []staticProp
	hubFountainProps       []staticProp
	hubTorchAnchors        []math3d.Vec3
	hubSakuraAnchors       []math3d.Vec3
	hubLanternAnchors      []math3d.Vec3
	hubLights              [render3d.MaxPointLights]render3d.PointLight
	hubFrostCrystalAnchors []math3d.Vec3
	dungeonStaticProps     [3][]staticProp
	dungeonCanopyProps     []staticProp
	hubBackdrop            []sceneBackdropNode
	dungeonBackdrop        [3][]sceneBackdropNode
	dungeonSkyColors       [3]core.Color
	waypointY              []float32
	chestY                 []float32
	skyseedY               []float32
	gatherNodeY            []float32
	windCurrentY           []float32
	townNPCY               []float32
	portalY                [3]float32
	ruinsY                 float32
	shadowValid            bool
	lastShadowZone         uint8
	lastShadowWing         uint8
	lastShadowFocusX       float32
	lastShadowFocusZ       float32
	shadowTick             int
	frames                 int

	// dev is the device the renderer was set up on.
	dev *gpu.Device
	// camRig smooths and collides the third-person world camera (camera.go); camHub and camDungeon are the collision spaces it keeps clear of.
	camRig     cameraRig
	camHub     cameraWorld
	camDungeon [3]cameraWorld
	// stats describes the most recent drawn frame (frame_budget_test.go and the settings overlay read it).
	stats frameStats
}

// frameStats records the CPU cost and the GPU draw calls of one frame.
type frameStats struct {
	// build is the CPU time from the start of draw until the draw lists are complete, before any render pass is encoded.
	build time.Duration
	draws drawCallCounts
}

// drawCallCounts is the number of draw calls a frame submits, by pass.
type drawCallCounts struct {
	shadow    int // shadow-map casters (only on frames that re-render the shadow map)
	opaque    int
	character int
	sky       int
	alpha     int
	additive  int
	particles int // instanced particle batches
	trails    int
	post      int // post stack and present passes
}

func (d drawCallCounts) total() int {
	return d.shadow + d.opaque + d.character + d.sky + d.alpha + d.additive + d.particles + d.trails + d.post
}

func (r *toonRenderer) setup(cx *core.Scope, dev *gpu.Device, avatarPath string) error {
	*r = toonRenderer{
		cx:        cx,
		dev:       dev,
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

	colorFmt := dev.SurfaceFormat()
	if colorFmt == gpu.FormatUndefined {
		colorFmt = gpu.FormatRGBA8Unorm
	}
	depthFmt := gpu.FormatDepth32Float
	// Soft contact shadows + 3x3 PCF directional shadows already ground cel-shaded
	// objects; disabling full-screen depth SSAO and using 1-pass half-res Bloom
	// cuts post-processing passes by >50% while preserving the stylized glow.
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
	// Keep shadow casters bounded to nearby major structures/trees/bosses to avoid per-caster WriteBuffer MTLBuffer churn on macOS Metal (https://github.com/nsgo-dev/nsgo/issues/3572).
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

	texSet, err := cachedProceduralTextures()
	if err != nil {
		return fmt.Errorf("procedural textures: %w", err)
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
	var skyGroups [weatherCount]*gpu.BindGroup
	for wk := range weatherCount {
		cm := texSet.skyWeathers[wk]
		if cm == nil {
			cm = texSet.sky
		}
		gpuSkyW, err := render3d.UploadCubemap(cx, dev, cm, render3d.CubemapUpload{Label: fmt.Sprintf("aether.sky.%d", wk), Retained: true})
		if err != nil {
			return fmt.Errorf("upload weather skybox %d: %w", wk, err)
		}
		bg, err := skyPipe.BindCubemap(cx, gpuSkyW)
		if err != nil {
			return fmt.Errorf("bind weather skybox %d: %w", wk, err)
		}
		skyGroups[wk] = bg
	}
	skyGroup := skyGroups[WeatherClear]
	studio, err := studioCubemap()
	if err != nil {
		return err
	}
	studioTexture, err := render3d.UploadCubemap(cx, dev, studio, render3d.CubemapUpload{Label: "aether.studio", Retained: true})
	if err != nil {
		return fmt.Errorf("upload studio sky: %w", err)
	}
	r.studioSky, err = skyPipe.BindCubemap(cx, studioTexture)
	if err != nil {
		return fmt.Errorf("bind studio sky: %w", err)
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

	if r.sphereMesh, err = uploadMesh("aether.sphere", unitSphereMesh(14, 20)); err != nil {
		return err
	}
	if r.discMesh, err = uploadMesh("aether.disc", unitDiscMesh(48)); err != nil {
		return err
	}
	if r.studioDial, err = uploadMesh("aether.studio.dial", studioDialMesh()); err != nil {
		return err
	}
	if r.vDiscMesh, err = uploadMesh("aether.vdisc", verticalDiscMesh(36)); err != nil {
		return err
	}
	if r.thinRingMesh, err = uploadMesh("aether.ring", torusMesh(1.0, 0.032, 32, 8)); err != nil {
		return err
	}
	if r.crystalMesh, err = uploadGLB("aether.crystal", "field/prism.glb"); err != nil {
		return err
	}
	if r.beamMesh, err = uploadGLB("aether.beam", "field/beam.glb"); err != nil {
		return err
	}
	r.scenery = make(map[string]*render3d.GPUMesh, len(fieldScenery))
	for _, name := range fieldScenery {
		mesh, err := uploadGLB("aether.field."+name, "field/"+name+".glb")
		if err != nil {
			return err
		}
		r.scenery[fieldPath+name+".glb"] = mesh
	}
	if r.trunkMesh, err = uploadGLB("aether.trunk", "field/bough.glb"); err != nil {
		return err
	}
	if r.canopyMesh, err = uploadGLB("aether.canopy.glb", "tree_canopy.glb"); err != nil {
		return err
	}

	if r.slashMesh, err = uploadMesh("aether.slash", slashCrescentMesh()); err != nil {
		return err
	}
	if r.mountainMesh, err = uploadGLB("aether.peak", "field/ridge.glb"); err != nil {
		return err
	}

	terrain := world.OverworldTerrain()
	// Slice the 640m x 640m four-biome continent into 8x8 chunks (80m x 80m)
	// for fast distance-culled open-world rendering with uniform world-space UV tiling.
	r.terrainChunks = make([]terrainChunk, 0, 64)
	r.terrainChunkSet = make(map[*render3d.GPUMesh]struct{}, 64)
	const chunkGrid = 8
	chunkCells := (terrain.Cols - 1) / chunkGrid
	for cz := range chunkGrid {
		for cxIdx := range chunkGrid {
			tm := terrain.BuildMesh(cxIdx*chunkCells, cz*chunkCells, chunkCells, chunkCells)
			tiledUVs := make([]math3d.Vec2, len(tm.Positions))
			for i, pos := range tm.Positions {
				tiledUVs[i] = math3d.Vec2{X: world.RoadWeight(pos.X, pos.Z)}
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
	// The dungeon floor mosaics download with the landscape zone; syncLandscape repaints these textures when they arrive.
	floors, floorsPainted := newDungeonFloors()
	texFrost, err := uploadSRGB("tex.frost", floors.frost)
	if err != nil {
		return err
	}
	texAstral, err := uploadSRGB("tex.astral", floors.astral)
	if err != nil {
		return err
	}
	texMasonry, err := uploadSRGB("tex.masonry", texSet.masonry)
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
	texLamp, err := uploadSRGB("tex.lamp", texSet.lampGlow)
	if err != nil {
		return err
	}
	texRainStreak, err := uploadSRGB("tex.rain.streak", texSet.rainStreak)
	if err != nil {
		return err
	}

	// Luminous cool-periwinkle shadow + warm peach terminator ramp (signature Aether look).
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

	makeCharMat := func(label string, base [3]float32, tex *render3d.GPUTexture, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
		m.BaseColorTexture = tex
		m.RampTexture = animeRampTex
		m.SpecularColor = [3]float32{0.16, 0.18, 0.22}
		m.SpecularThreshold = 0.78
		m.RimColor = [3]float32{0.24, 0.42, 0.66}
		m.RimThreshold = 0.76
		m.OutlineColor = [4]float32{0.16, 0.12, 0.20, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return charPipe.NewMaterial(cx, dev, defaults, m, label)
	}

	if r.matShieldChar, err = makeCharMat("shield.char", [3]float32{0.42, 0.80, 0.98}, nil, 0.0020); err != nil {
		return err
	}

	// Optional user-supplied high-poly glTF/VRM .glb character model via -avatar <file.glb>.
	var customRig *toonchar.RigBundle
	// A bad user file (unparseable, or a skin without recognizable humanoid bones) only costs the custom look: log it and keep the default hero instead of failing the whole 3D setup.
	av, avErr := loadOptionalAvatar(avatarPath)
	if avErr != nil {
		log.Printf("aether: -avatar %s: %v (using the default character model)", avatarPath, avErr)
	}
	if av != nil {
		customRig, err = toonchar.NewAnimeRig()
		if err != nil {
			return fmt.Errorf("custom avatar rig: %w", err)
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
	// The landscape sheets download after the login screen appears; until then these textures hold placeholders that syncLandscape repaints.
	r.landscape = newLandscapeTextures()
	r.landscape.frost, r.landscape.astral, r.landscape.floorsPainted = texFrost, texAstral, floorsPainted
	zoneLoader.request(zoneLandscape)
	ground := r.landscape.sheets.ground
	terrainAtlas, err := uploadSRGB("terrain.atlas", ground)
	if err != nil {
		return err
	}
	r.landscape.terrain = terrainAtlas
	if r.matBiomeGround, err = makeEnv("env.biome.ground", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: terrainAtlas, ShadowColor: [3]float32{0.44, 0.62, 0.64}, FogStrength: 1, BiomeSplat: true,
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
	if r.matStudioBrass, err = makeEnv("env.studio.brass", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{.68, .43, .17, .53}, Emissive: 1,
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
		FogStrength: .88, SpecStrength: .16, Lake: true, RimColor: [3]float32{.23, .51, .78}, RimPower: 3,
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
	if r.matStone, err = makeEnv("env.stone", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texMasonry, ShadowColor: [3]float32{0.60, 0.64, 0.76}, FogStrength: 0.95,
	}); err != nil {
		return err
	}
	palette, err := uploadSRGB("tex.gate.palette", gateTexture())
	if err != nil {
		return err
	}
	if r.matGateFrame, err = makeEnv("env.gate.frame", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: palette, ShadowColor: [3]float32{.62, .68, .81}, FogStrength: .9,
	}); err != nil {
		return err
	}
	for i := range r.districtGates {
		gate := &r.districtGates[i]
		id := world.FastTravelSpots[world.FirstDistrict+i].ID
		if gate.frame, err = uploadMesh("aether.gate."+id, districtGateMesh(id)); err != nil {
			return err
		}
		veil, err := uploadSRGB("tex.gate."+id, gateVeil(id))
		if err != nil {
			return err
		}
		if gate.veil, err = makeEnv("env.gate."+id, toonchar.EnvMaterialDesc{
			BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: veil, Emissive: .8, FogStrength: .45,
		}); err != nil {
			return err
		}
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
	if r.matLampGlow, err = makeEnv("env.lamp", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: texLamp, Emissive: 1,
	}); err != nil {
		return err
	}
	if r.matRainStreak, err = makeEnv("env.weather.rain", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.78, 0.90, 1.0, 0.62}, BaseTexture: texRainStreak, Emissive: 0.95, FogStrength: 0.25,
	}); err != nil {
		return err
	}
	if r.matRainSplash, err = makeEnv("env.weather.splash", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.82, 0.93, 1.0, 0.26}, Emissive: 0.85, FogStrength: 0.35,
	}); err != nil {
		return err
	}
	if r.matSnowflake, err = makeEnv("env.weather.snow", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.92, 0.97, 1.0, 0.95}, BaseTexture: texMote, Emissive: 1.0, FogStrength: 0.22,
	}); err != nil {
		return err
	}

	// Boss, Crystal, Elemental, and Luminous Combat VFX materials.
	if r.matCrystal, err = makeEnv("env.crystal", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.34, 0.82, 0.98, 1}, ShadowColor: [3]float32{0.24, 0.52, 0.82}, SpecStrength: 0.45, RimColor: [3]float32{0.58, 0.92, 1.0}, RimPower: 2.4, FogStrength: 0.65,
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
	if r.matBossGold, err = makeEnv("env.boss.gold", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.96, 0.80, 0.42, 0.48}, Emissive: 0.72, FogStrength: 0.35,
	}); err != nil {
		return err
	}
	if err := r.initEnemyModels(enemyModelUploads{mesh: uploadMesh, texture: uploadSRGB, env: makeEnv}); err != nil {
		return err
	}
	// Upload one mesh and one palette per field asset.
	uploadPalette := func(file string) (*render3d.GPUMesh, *render3d.GPUTexture, error) {
		mesh, img, err := paletteModel(file)
		if err != nil {
			return nil, nil, err
		}
		gm, err := uploadMesh(file, mesh)
		if err != nil {
			return nil, nil, err
		}
		tex, err := uploadSRGB(file+".palette", img)
		return gm, tex, err
	}
	r.field = make(map[string]*worldPropGPU, len(fieldProps))
	atlas, err := newLandscapeAtlas(r.landscape.sheets)
	if err != nil {
		return err
	}
	r.landscape.atlas = atlas
	for _, name := range districtProps {
		m, pal, err := paletteModel(fieldFile(name))
		if err != nil {
			return err
		}
		painted, err := atlas.project(name, m, pal)
		if err != nil {
			return err
		}
		for i, c := range painted.LinearColors {
			painted.Normals[i] = craftNormal(painted.Normals[i], c.X)
		}
		gm, err := uploadMesh(name, painted)
		if err != nil {
			return err
		}
		obj := &worldPropGPU{parts: []worldPropPart{{mesh: gm}}}
		r.field[name] = obj
	}
	craftTex, err := uploadSRGB("landscape", atlas.image)
	if err != nil {
		return err
	}
	r.landscape.craft = craftTex
	craftMat, err := makeEnv("architecture", toonchar.EnvMaterialDesc{BaseTexture: craftTex, BaseColor: [4]float32{1.03, 1.03, 1.03, 1}, ShadowColor: [3]float32{.56, .63, .76}, FogStrength: 1, CraftAtlas: true})
	if err != nil {
		return err
	}
	leafTex, err := uploadSRGB("leaves", r.landscape.sheets.leaf)
	if err != nil {
		return err
	}
	r.landscape.leaves = leafTex
	leafMat, err := makeEnv("boughs", toonchar.EnvMaterialDesc{BaseTexture: leafTex, BaseColor: [4]float32{.82, .87, .8, 1}, ShadowColor: [3]float32{.58, .67, .8}, FogStrength: 1, Emissive: .12, AlphaCutoff: .36, WindSway: .067, LeafAtlas: true})
	if err != nil {
		return err
	}
	for _, name := range districtProps {
		obj := r.field[name]
		obj.parts[0].mat = craftMat
		mesh := toonchar.BotanicalMesh(name)
		if len(mesh.Indices) > 0 {
			gm, err := uploadMesh(name+".leaves", mesh)
			if err != nil {
				return err
			}
			obj.parts = append(obj.parts, worldPropPart{mesh: gm, mat: leafMat, isFoliage: true})
		}
	}
	for _, name := range []string{"grassland", "lupine", "oats", "willow", "copse", "petals", "scrub"} {
		gm, err := uploadMesh(name, toonchar.BotanicalMesh(name))
		if err != nil {
			return err
		}
		r.field[name] = &worldPropGPU{parts: []worldPropPart{{mesh: gm, mat: leafMat, isFoliage: true}}}
	}
	for _, name := range fieldProps {
		if r.field[name] != nil {
			continue
		}
		file := fieldFile(name)
		gm, tex, err := uploadPalette(file)
		if err != nil {
			return err
		}
		mat, err := makeEnv(file, toonchar.EnvMaterialDesc{
			BaseTexture: tex, BaseColor: [4]float32{1.16, 1.16, 1.16, 1}, ShadowColor: [3]float32{.64, .69, .81},
			RimColor: [3]float32{.42, .51, .7}, RimPower: 3, SpecStrength: .18, FogStrength: .72,
		})
		if err != nil {
			return err
		}
		r.field[name] = &worldPropGPU{parts: []worldPropPart{{mesh: gm, mat: mat}}}
	}
	for _, name := range []string{"willow", "copse"} {
		r.field[name].parts = append(r.field[name].parts, r.field["flower_cherry"].parts[0])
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
	r.skyGroups = skyGroups
	r.shadowMap = shadowMap
	r.trailPipe = trailPipe
	r.postStack = postStack
	r.fxaaTarget = fxaaTarget
	r.fxaaPass = fxaaPass
	r.camera = cam
	r.defaults = defaults
	r.rigBundle = customRig
	if av != nil {
		r.avatarClips = av.Clips
	}
	r.animeRampTex = animeRampTex
	r.terrain = terrain
	if err := r.setupAeloriaAssets(cx, dev, defaults, envPipe, envRampTex, animeRampTex, uploadSRGB, makeCharMat); err != nil {
		return err
	}
	if err := r.setupWorldProps(cx, dev, envPipe, defaults, envRampTex, cpuMeshes); err != nil {
		return err
	}
	r.setupMountModels(cx, dev, charPipe, defaults, animeRampTex)
	r.setupKilnBosses(cx, dev, charPipe, defaults, animeRampTex)
	r.setupPetModels(cx, envPipe, defaults, envRampTex)
	if err := r.buildStaticProps(); err != nil {
		return err
	}
	particleSys, err := newParticleSystem3D(cx, dev, cam.Layout(), postStack.ColorFormat(), postStack.DepthFormat())
	if err != nil {
		return fmt.Errorf("particle system: %w", err)
	}
	particleSys.setupAmbient(r.portalY, r.hubTorchAnchors, r.hubSakuraAnchors)
	particleSys.setupWorldLandmarks(worldLandmarkAnchors{
		ruinsY:        r.ruinsY,
		lanterns:      r.hubLanternAnchors,
		frostCrystals: r.hubFrostCrystalAnchors,
		windCurrentY:  r.windCurrentY,
		waypointY:     r.waypointY,
		skyseedY:      r.skyseedY,
		chestY:        r.chestY,
		gatherNodeY:   r.gatherNodeY,
	})
	r.particles = particleSys
	// Camera collision bounds come from the unbaked props: baking merges props into region-sized meshes whose bounds would be far too loose.
	r.buildCameraWorlds(cpuMeshes)
	r.hubStaticProps = bakeStaticProps(cx, dev, r.hubStaticProps, cpuMeshes, "aether.hub.batch")
	r.hubFountainProps = bakeStaticProps(cx, dev, r.hubFountainProps, cpuMeshes, "aether.fountain.batch")
	for wing := range r.dungeonStaticProps {
		r.dungeonStaticProps[wing] = bakeStaticProps(cx, dev, r.dungeonStaticProps[wing], cpuMeshes, fmt.Sprintf("aether.dungeon.%d.batch", wing))
	}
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
		region      int
	}
	regionOf := func(x, z float32) int {
		if x*x+z*z < 50*50 {
			return 0
		}
		for i, spot := range world.FastTravelSpots[world.FirstDistrict:] {
			dx, dz := x-spot.X, z-spot.Z
			if dx >= -49 && dx <= 49 && dz >= -54 && dz <= 34 {
				return i + 1
			}
		}
		return 100 + int(x+400)/80 + 16*(int(z+400)/80)
	}
	buckets := make(map[batchKey][]int, 24)
	order := make([]batchKey, 0, 24)
	var unbatched []staticProp
	for i, p := range props {
		if p.draw.Mesh == nil || p.draw.Material == nil {
			continue
		}
		if _, ok := cpuMeshes[p.draw.Mesh]; !ok || p.detail != nil || p.motion != 0 {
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
					if len(cm.LinearColors) != 0 {
						n = craftNormal(n, cm.LinearColors[vi].X)
					}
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

func (r *toonRenderer) buildStaticProps() error {
	// Precompute terrain ground heights for all dynamic gameplay markers.
	r.waypointY = make([]float32, len(world.Waypoints))
	for i, wp := range world.Waypoints {
		r.waypointY[i] = world.GroundHeight(r.terrain, wp.X, wp.Z)
	}
	r.chestY = make([]float32, len(world.Chests))
	for i, ch := range world.Chests {
		r.chestY[i] = world.GroundHeight(r.terrain, ch.X, ch.Z)
	}
	r.skyseedY = make([]float32, len(world.Skyseeds))
	for i, oc := range world.Skyseeds {
		r.skyseedY[i] = world.GroundHeight(r.terrain, oc.X, oc.Z)
	}
	r.gatherNodeY = make([]float32, len(world.GatherNodes))
	for i, gn := range world.GatherNodes {
		r.gatherNodeY[i] = world.GroundHeight(r.terrain, gn.X, gn.Z)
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

	// Load static world props & animated sky/arena backdrops from NSGo v4 scenes/*.scene.yaml.
	return r.loadWorldScenes()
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
	mountPal, err := render3d.NewGPUSkinPalette(r.cx, dev, render3d.SkinPaletteOptions{
		Label:    fmt.Sprintf("aether.mount.skin.%d", peer),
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
	var customAnim *toonchar.Animator
	if r.rigBundle != nil {
		customAnim = toonchar.NewAnimator(r.rigBundle)
	}
	st := &peerAnimState{
		animator:     customAnim,
		palette:      pal,
		lodPhase:     peer%2 != 0,
		mountAnim:    toonchar.NewMountAnimator(),
		mountPalette: mountPal,
		trail:        tr,
	}
	r.peerAnims[peer] = st
	return st, nil
}

func (r *toonRenderer) elementMaterial(elem uint8) *toonchar.EnvMaterial {
	switch elem {
	case protocol.ElementEmber:
		return r.matBossCast
	case protocol.ElementFrost:
		return r.matCrystal
	case protocol.ElementStorm:
		return r.matCurse
	case protocol.ElementGale:
		return r.matHealFX
	default:
		return r.matShield
	}
}

func translateScaleMat4(x, y, z, sx, sy, sz float32) math3d.Mat4 {
	return math3d.Mat4{
		sx, 0, 0, 0,
		0, sy, 0, 0,
		0, 0, sz, 0,
		x, y, z, 1,
	}
}

func trsYMat4(x, y, z, yaw, sx, sy, sz float32) math3d.Mat4 {
	if yaw == 0 {
		return translateScaleMat4(x, y, z, sx, sy, sz)
	}
	s, c := math.Sincos(float64(yaw))
	sf, cf := float32(s), float32(c)
	return math3d.Mat4{
		cf * sx, 0, -sf * sx, 0,
		0, sy, 0, 0,
		sf * sz, 0, cf * sz, 0,
		x, y, z, 1,
	}
}

// appendTelegraphDecal queues the ground decal of one telegraph at ground height y: a translucent disc of the telegraph's radius in its shape's color, a ring that closes in on the edge as the impact nears, and for a donut the safe inner circle.
func (r *toonRenderer) appendTelegraphDecal(d groundDecal, y float32) {
	g := decalGeometryFor(d, y)
	fill, rim := r.matAvoid, r.matBossGold
	switch d.Shape {
	case protocol.TelegraphStack:
		fill = r.matStack
	case protocol.TelegraphTankBuster:
		rim = r.matAvoid
	case protocol.TelegraphShockwave:
		fill, rim = r.matBossP2, r.matBossP2
	case protocol.TelegraphTargeted:
		rim = r.matAvoid
	}
	if g.HasDisc {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.discMesh, Material: fill, Transform: g.Disc, Blend: toonchar.EnvAlpha})
	}
	r.envDraws = append(r.envDraws,
		toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: rim, Transform: g.Edge, Blend: toonchar.EnvAdditive},
		toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: rim, Transform: g.Progress, Blend: toonchar.EnvAdditive},
	)
	if g.HasSafe {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: r.matHealFX, Transform: g.Safe, Blend: toonchar.EnvAdditive})
	}
}

// donutSafeRingMat4 returns the ground-ring transform of a shockwave donut's safe inner circle around the telegraph center. ok is false when the boss is not casting a donut or the snapshot carries no inner radius.
func donutSafeRingMat4(b protocol.BossSnapshot) (math3d.Mat4, bool) {
	if b.TelegraphKind != protocol.TelegraphShockwave || b.TelegraphInnerRadius <= 0 {
		return math3d.Mat4{}, false
	}
	return groundRingMat4(b.TelegraphX, 0.11, b.TelegraphZ, b.TelegraphInnerRadius, 0), true
}

func groundRingMat4(x, y, z, radius, spin float32) math3d.Mat4 {
	if spin == 0 {
		return math3d.Mat4{
			radius, 0, 0, 0,
			0, 0, radius, 0,
			0, -1, 0, 0,
			x, y, z, 1,
		}
	}
	s, c := math.Sincos(float64(spin))
	sr, cr := float32(s)*radius, float32(c)*radius
	return math3d.Mat4{
		cr, 0, sr, 0,
		-sr, 0, cr, 0,
		0, -1, 0, 0,
		x, y, z, 1,
	}
}

func (r *toonRenderer) addSoftShadow(x, y, z, radius float32) {
	r.envDraws = append(r.envDraws, toonchar.EnvDraw{
		Mesh:      r.discMesh,
		Material:  r.matShadowSoft,
		Transform: translateScaleMat4(x, y+0.032, z, radius, 1, radius),
		Normal:    math3d.Mat4Identity(),
		HasNormal: true,
		Blend:     toonchar.EnvAlpha,
	})
}

func (r *toonRenderer) draw(frame *gpu.Frame, snap protocol.Snapshot, localPeer netplay.PeerID, allyTarget netplay.PeerID, camYaw, camPitch, camDist float32, chestMask, waypointMask, skyseedMask uint16, vfx []activeVFX, now time.Time, lobbyPreview bool, shakeAmt float32, bossFlash bool) error {
	r.stepSound = sfx.EventSound{}
	if !r.ready() || r.skipDraw {
		return nil
	}
	w, h := frame.Size()
	if w <= 0 || h <= 0 {
		return nil
	}
	sf, err := r.buildScene(frame.Device(), w, h, snap, localPeer, allyTarget, camYaw, camPitch, camDist, chestMask, waypointMask, skyseedMask, vfx, now, lobbyPreview, shakeAmt, bossFlash)
	if err != nil {
		return err
	}
	return r.encodeScene(frame, sf)
}

// sceneFrame is what buildScene hands to encodeScene: the camera, the lighting and the flags of the finished draw lists (r.envDraws, r.charDraws, r.shadowCasters, the trails and the particles).
type sceneFrame struct {
	movingCaster  bool
	rs            renderSettings
	cam           *scene3d.Camera
	focus         math3d.Vec3
	zone, wing    uint8
	wb            weatherBlend
	atmo          toonchar.EnvSceneAtmosphere
	charLight     render3d.ToonLight
	hasTrails     bool
	showParticles bool
}

// lobbyCameraPose computes the orbit focus, distance and pitch for the
// character-select and character-create studio views across wide and stacked
// viewports.
func lobbyCameraPose(heroPos math3d.Vec3, heroScale, camYaw, camDist float32, vp core.Size) (focus math3d.Vec3, dist, pitch float32) {
	if camDist > 0 && camDist < lobbyCloseupThreshold {
		focus = heroPos.Add(math3d.Vec3{Y: 1.44 * heroScale})
		dist, pitch = camDist, .05
	} else {
		focus = heroPos.Add(math3d.Vec3{Y: .85 * heroScale})
		dist, pitch = lobbyCameraDist, lobbyCameraPitch
	}
	// Shift along camera right so rotating the hero keeps it in the
	// uncovered part of the viewport at either zoom and any pixel scale.
	if vp.Width > 0 && vp.Height > 0 {
		half := float32(math.Tan(cameraFOV / 2))
		if vp.Width < lobbyStackWidth {
			dist *= 2.25
			pitch = .30
			focus.Y -= dist * half * .52
		} else {
			offset := dist * half * float32(lobbySheetWidth/vp.Height)
			sn, cs := math.Sincos(float64(camYaw))
			focus.X += offset * float32(cs)
			focus.Z -= offset * float32(sn)
		}
	}
	return focus, dist, pitch
}

// buildScene does all the CPU work of a frame: it places the camera, culls and fills the draw lists, animates the characters and steps the particles, uploading per-frame buffers to dev without recording any render pass. Its duration is r.stats.build.
func (r *toonRenderer) buildScene(dev *gpu.Device, w, h int, snap protocol.Snapshot, localPeer netplay.PeerID, allyTarget netplay.PeerID, camYaw, camPitch, camDist float32, chestMask, waypointMask, skyseedMask uint16, vfx []activeVFX, now time.Time, lobbyPreview bool, shakeAmt float32, bossFlash bool) (sceneFrame, error) {
	buildStart := time.Now()
	rs := activeRenderSettings()
	if err := r.syncHero(now); err != nil {
		return sceneFrame{}, err
	}
	r.syncLandscape(dev)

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
	case sceneCharSelect, sceneCharCreate:
		focus, camDist, camPitch = lobbyCameraPose(heroPos, heroScale, camYaw, camDist, r.lobbyViewport)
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
	}

	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, cameraFOV, float32(w)/float32(h), cameraNear, min(float32(cameraFar), rs.ViewDistance))
	if mode == sceneWorld && !lobbyPreview {
		// Gameplay camera: zoom limits, terrain and prop collision, tighter in dungeons, critically damped follow (camera.go). The shake only moves the look-at point, so it can never push the eye into geometry.
		cw, space := r.cameraWorldFor(snap.Zone, snap.EncounterIndex)
		eye, look := r.camRig.step(focus, camYaw, camPitch, camDist, cw, space, float32(dt.Seconds()))
		if shakeAmt > 0.001 {
			look.X += float32(math.Sin(float64(elapsedSec*65))) * shakeAmt
			look.Y += float32(math.Cos(float64(elapsedSec*78))) * shakeAmt * 0.7
		}
		cam.Pos = eye
		cam.Rot = math3d.LookRotation(look.Sub(eye), math3d.Vec3Up())
	} else {
		r.camRig.reset()
		orbit := scene3d.NewOrbitController(focus, camDist)
		orbit.SetAngles(camYaw, camPitch)
		orbit.Apply(cam)
	}
	r.lastViewProj = cam.ViewProj()
	r.hasViewProj = true
	frustum := extractFrustum(r.lastViewProj)
	r.camera.WriteCamera(cam)
	// The sky panorama darkens with the time of day (weatherBlend.skyExposure, dayLighting).
	skyU := render3d.NewSkyboxUniform(cam)
	if r.hasWeather && r.weather.skyExposure > 0 {
		skyU.Exposure = r.weather.skyExposure
	}
	r.skyPipe.Write(skyU)

	r.envDraws = r.envDraws[:0]
	r.charDraws = r.charDraws[:0]
	r.vrmRanges = r.vrmRanges[:0]
	r.shadowCasters = r.shadowCasters[:0]
	r.trailPipe.Reset()
	hasTrails := false
	animT := float32(snap.Tick) / float32(sim.DefaultTickRate)
	if r.anims == nil {
		r.anims = newAnimWorld()
	}
	r.anims.observe(&snap, elapsedSec)

	isFrost := snap.Zone == protocol.ZoneDungeon && snap.EncounterIndex == 1
	isAstral := snap.Zone == protocol.ZoneDungeon && snap.EncounterIndex == 2
	plazaMat := r.matPlaza
	if isFrost {
		plazaMat = r.matFrostFloor
	} else if isAstral {
		plazaMat = r.matAstralFloor
	}

	var movingCaster bool

	// Sculpted individual Dragonspine-inspired misty mountain peaks framing the horizon sky around the player.
	if snap.Zone != protocol.ZoneHub {
		peakRing := float32(138.0)

		for i := range 9 {

			ang := float64(i)*(2*math.Pi/9.0) + 0.25
			dist := peakRing + float32(i%3)*22.0
			mx := focus.X*0.35 + float32(math.Cos(ang))*dist
			mz := focus.Z*0.35 + float32(math.Sin(ang))*dist
			if !frustum.intersectsSphere(mx, 18.0, mz, 95.0) {
				continue
			}
			sc := float32(0.88 + float64(i%4)*0.22)

			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.mountainMesh,
				Material:  r.matMountain,
				Transform: math3d.Translate(math3d.Vec3{X: mx, Y: -6.0, Z: mz}).Mul(math3d.RotateY(float32(ang))).Mul(math3d.Scale(math3d.Vec3{X: sc * 1.1, Y: sc * 0.9, Z: sc * 1.1})),
				Blend:     toonchar.EnvOpaque,
			})
		}

	}
	emitStaticProps := func(props []staticProp, matOverride *toonchar.EnvMaterial) {
		for i := range props {
			p := &props[i]
			if !p.visibleDetail(cam.Pos) {
				continue
			}
			dx := p.x - focus.X
			dz := p.z - focus.Z
			xf := p.draw.Transform
			if p.motion != 0 {
				xf = p.motion.pose(xf, elapsedSec)
			}
			shBox := shadowHalfBox + p.radius
			if p.draw.CastsShadow && dx >= -shBox && dx <= shBox && dz >= -shBox && dz <= shBox && len(r.shadowCasters) < 64 {
				r.shadowCasters = append(r.shadowCasters, shadowCaster{mesh: p.draw.Mesh, transform: xf})
				movingCaster = movingCaster || p.motion != 0
			}
			if p.maxDistSq > 0 && dx*dx+dz*dz > p.maxDistSq {
				continue
			}
			if !frustum.intersectsSphere(p.x, p.y, p.z, p.radius) {
				continue
			}
			d := p.draw
			if p.motion != 0 {
				d.Transform = xf
				d.Normal = toonchar.NormalMatrixOf(xf)
			}
			if matOverride != nil {
				d.Material = matOverride
			}
			r.envDraws = append(r.envDraws, d)
		}
	}

	if mode == sceneCharSelect || mode == sceneCharCreate {
		r.drawStudio(camYaw)
	} else {
		r.drawAeloriaSkyWorld(elapsedSec, snap.Zone, snap.EncounterIndex, frustum)
	}

	isCleanVista := mode == sceneVistaLauncher || mode == sceneVistaLogin || mode == sceneVistaServers ||
		mode == sceneVistaLoading || mode == sceneCharSelect || mode == sceneCharCreate || mode == sceneMap

	if snap.Zone == protocol.ZoneHub {
		if mode != sceneCharCreate && mode != sceneCharSelect {
			// Frustum + squared-distance culled 8x8 chunked four-biome continent terrain (640m x 640m).
			const terrainMaxDistSq = float32(230.0 * 230.0)
			for _, ch := range r.terrainChunks {
				dx := ch.cx - focus.X
				dz := ch.cz - focus.Z
				if dx*dx+dz*dz > terrainMaxDistSq || !frustum.intersectsSphere(ch.cx, 30, ch.cz, 84.0) {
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
						Transform: math3d.Translate(math3d.Vec3{Y: 0.022}).Mul(math3d.Scale(math3d.Vec3{X: plazaRadius, Y: 1, Z: plazaRadius})),
						Normal:    math3d.Mat4Identity(),
						HasNormal: true,
						Blend:     toonchar.EnvAlpha,
					})
				}
			}
			r.envDraws = appendWaterDraws(r.envDraws, world.WaterBodies, focus.X, focus.Z, frustum.intersectsSphere, r.discMesh, r.matWater)

		}
		// Precomputed static Hub architecture (skipped during clean Aeloria vista/showcase modes).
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

		// Floating luminous Gale dandelion wind motes + overworld landmarks (skipped in clean vista/showcase modes).
		if !isCleanVista {
			if focus.X*focus.X+focus.Z*focus.Z < 55.0*55.0 {
				for i := range 12 {
					seed := float32(i) * 1.73
					mx := float32(math.Sin(float64(seed*2.1+elapsedSec*0.18))) * 15.5
					mz := float32(math.Cos(float64(seed*1.7+elapsedSec*0.14))) * 15.5
					rawY := elapsedSec*0.42 + seed*3.1
					my := 1.2 + rawY - float32(math.Floor(float64(rawY/5.2)))*5.2
					if !frustum.intersectsSphere(mx, my, mz, 0.5) {
						continue
					}
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  r.matGlowMote,
						Transform: trsYMat4(mx, my, mz, camYaw, 0.24, 0.24, 0.24),
						Normal:    math3d.Mat4Identity(),
						HasNormal: true,
						Blend:     toonchar.EnvAdditive,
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

			// Authoritative Gale Updrafts (culled beyond 75m or outside frustum).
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
					rawP := elapsedSec*1.15 + float32(ring)*0.25 + float32(wi)*0.17
					phase := rawP - float32(math.Floor(float64(rawP)))
					ry := wy + 0.35 + phase*wc.LiftHeight*0.82
					rad := wc.Radius * (0.46 + 0.34*float32(math.Sin(float64(phase)*math.Pi)))
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  r.matHealFX,
						Transform: groundRingMat4(wc.X, ry, wc.Z, rad, elapsedSec*2.6+float32(ring)),
						Normal:    math3d.Mat4Identity(),
						HasNormal: true,
						Blend:     toonchar.EnvAdditive,
					})
				}
				for m := range 2 {
					rawP := elapsedSec*0.9 + float32(m)*0.5 + float32(wi)*0.41
					phase := rawP - float32(math.Floor(float64(rawP)))
					ang := elapsedSec*3.2 + float32(m)*3.14159
					mx := wc.X + float32(math.Cos(float64(ang)))*wc.Radius*0.55
					mz := wc.Z + float32(math.Sin(float64(ang)))*wc.Radius*0.55
					my := wy + 0.6 + phase*wc.LiftHeight*0.85
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  r.matGlowMote,
						Transform: trsYMat4(mx, my, mz, camYaw, 0.28, 0.28, 0.28),
						Normal:    math3d.Mat4Identity(),
						HasNormal: true,
						Blend:     toonchar.EnvAdditive,
					})
				}
			}

			r.appendDistrictPortals(&frustum, focus, elapsedSec)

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

			// Sculpted Teleport Waypoints & Aether Obelisks across all 4 biomes.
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
				orbH := float32(3.15)
				if wp.IsStatue {
					orbH = 4.95
				}
				base, baseXf := waypointModel(wp, wy)
				r.addSoftShadow(wp.X, wy, wp.Z, 1.25)
				r.drawField(base, baseXf)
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

			// 12 Collectible Floating Skyseeds (culled by squared distance & frustum).
			for i, oc := range world.Skyseeds {
				if skyseedMask&(1<<uint(i)) != 0 {
					continue
				}
				dx, dz := oc.X-focus.X, oc.Z-focus.Z
				if dx*dx+dz*dz > 135.0*135.0 {
					continue
				}
				oy := r.skyseedY[i] + oc.Y + 0.25*float32(math.Sin(float64(elapsedSec*3.0+float32(i))))
				if !frustum.intersectsSphere(oc.X, oy, oc.Z, 1.5) {
					continue
				}
				r.drawField("windseed", trsYMat4(oc.X, oy, oc.Z, elapsedSec*2.2, 1, 1, 1))
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matCrystal,
					Transform: trsYMat4(oc.X, oy, oc.Z, elapsedSec*1.4, 0.82, 0.82, 1),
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
				r.addSoftShadow(ch.X, cy, ch.Z, 0.95)
				chestXf := chestPropXf(i, ch.X, cy, ch.Z)
				r.envDraws = appendWorldPropDraws(r.envDraws, r.propChest, chestXf, true)
				if !opened {
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  r.matBossGold,
						Transform: groundRingMat4(ch.X, cy+0.14, ch.Z, 0.92, elapsedSec*1.4),
						Blend:     toonchar.EnvAdditive,
					})
				}
			}

			// Live Overworld World Event 3D Sky Beacon, Ritual Rings & Arcane Core!
			if snap.WorldEvent != nil && snap.WorldEvent.Active {
				we := snap.WorldEvent
				if frustum.intersectsSphere(we.X, 10.0, we.Z, 28.0) {
					wy := world.GroundHeight(r.terrain, we.X, we.Z)
					coreMat := r.matGoldFX
					ringMat := r.matPortalGold
					switch we.EventIdx {
					case 1:
						coreMat = r.matArcaneFX
						ringMat = r.matBossP2
					case 2:
						coreMat = r.matPortalFrost
						ringMat = r.matPortalAzure
					}
					weBob := 0.28 * float32(math.Sin(float64(elapsedSec*2.4)))
					r.envDraws = append(r.envDraws,
						// Towering translucent sky beacon visible across Windrise Plains.
						toonchar.EnvDraw{
							Mesh:      r.beamMesh,
							Material:  coreMat,
							Transform: translateScaleMat4(we.X, wy, we.Z, 0.45, 24.0, 0.45),
							Blend:     toonchar.EnvAdditive,
						},
						// Rotating inner sacred ritual ring & outer perimeter ring.
						toonchar.EnvDraw{
							Mesh:      r.thinRingMesh,
							Material:  ringMat,
							Transform: groundRingMat4(we.X, wy+0.22, we.Z, 3.4, elapsedSec*1.35),
							Blend:     toonchar.EnvAdditive,
						},
						toonchar.EnvDraw{
							Mesh:      r.thinRingMesh,
							Material:  coreMat,
							Transform: groundRingMat4(we.X, wy+0.16, we.Z, we.Radius*0.72, -elapsedSec*0.7),
							Blend:     toonchar.EnvAdditive,
						},
						// Floating arcane starfall crystal core.
						toonchar.EnvDraw{
							Mesh:      r.crystalMesh,
							Material:  coreMat,
							Transform: trsYMat4(we.X, wy+2.35+weBob, we.Z, elapsedSec*1.8, 0.95, 1.65, 0.95),
							Blend:     toonchar.EnvAdditive,
						},
					)
				}
			}

			// 12 Overworld Profession Gathering Resource Nodes (Ore / Herb / Fish / Essence).
			for i, gn := range world.GatherNodes {
				dx, dz := gn.X-focus.X, gn.Z-focus.Z
				if dx*dx+dz*dz > 110.0*110.0 {
					continue
				}
				gy := float32(0)
				if i < len(r.gatherNodeY) {
					gy = r.gatherNodeY[i]
				}
				if !frustum.intersectsSphere(gn.X, gy+0.9, gn.Z, 2.0) {
					continue
				}
				harvested := r.gatherMask&(1<<uint(i)) != 0
				bob := 0.10 * float32(math.Sin(float64(elapsedSec*2.6+float32(i)*0.9)))
				r.addSoftShadow(gn.X, gy, gn.Z, 0.78)
				r.drawGatherNode(gn, gy, i, elapsedSec, bob, harvested)
			}
		} // end !isCleanVista

		// Living Sanctuary Town NPCs (patrolling guards + greeting trainers/merchants; skip when >48m or outside frustum).
		if !lobbyPreview {
			for i, npc := range world.TownNPCs {
				nx, ny, nz, nyaw, nspd := npc.X, r.townNPCY[i], npc.Z, npc.Yaw, float32(0)
				if i < len(snap.NPCs) && int(snap.NPCs[i].NPCIdx) == i {
					ln := snap.NPCs[i]
					nx, ny, nz, nyaw, nspd = ln.X, ln.Y, ln.Z, ln.Yaw, ln.MoveSpeed
				} else {
					for _, ln := range snap.NPCs {
						if int(ln.NPCIdx) == i {
							nx, ny, nz, nyaw, nspd = ln.X, ln.Y, ln.Z, ln.Yaw, ln.MoveSpeed
							break
						}
					}
				}
				dx, dz := nx-focus.X, nz-focus.Z
				if dx*dx+dz*dz > 48.0*48.0 {
					continue
				}
				if !frustum.intersectsSphere(nx, ny+1.1, nz, 2.2) {
					continue
				}
				animSt, err := r.getPeerAnim(dev, netplay.PeerID(900001+i))
				if err != nil {
					continue
				}
				r.addSoftShadow(nx, ny, nz, 0.72)
				if npc.Role == world.NPCRoleTrainer || npc.Role == world.NPCRoleGuard {
					ringMat := r.matGoldFX
					if npc.Role == world.NPCRoleGuard {
						ringMat = r.matPortalAzure
					}
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  ringMat,
						Transform: groundRingMat4(nx, ny+0.08, nz, 0.78, 0),
						Blend:     toonchar.EnvAdditive,
					})
				}
				worldMat := trsYMat4(nx, ny, nz, nyaw, 1, 1, 1)
				npcWear := vrmWearSpec{
					hairHex: npc.HairHex, eyeHex: 0x5fb8f0,
					topHex: npc.TopHex, skirtHex: npc.SkirtHex, shoeHex: 0x243b5c,
					trimHex: 0xf2c14e, cloakHex: npc.CloakHex, gemHex: 0x66e3ff,
					weaponKind: npc.WeaponKind, showCloak: true, showChest: true,
				}
				r.appendVRMCharacterDraws(dev, animSt, worldMat, toonchar.AnimState{
					Speed: nspd,
					Time:  elapsedSec,
				}, dt, npcWear, false, dx*dx+dz*dz > 22.0*22.0)
			}
		}
	} else {
		wing := int(snap.EncounterIndex) % len(r.dungeonStaticProps)
		emitStaticProps(r.dungeonStaticProps[wing], nil)
		r.drawAeloriaSunkenTempleArena(dev, snap, elapsedSec, dt, bossFlash)
	}

	// Ground telegraph decals from the snapshot's ExtTagTelegraphs list (boss casts, explosive orbs, wild monster specials), drawn with the server's shape and radii. Servers that do not send the list fall back to the boss snapshot's single telegraph below.
	r.decalScratch = r.decalScratch[:0]
	if payload, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagTelegraphs); ok {
		if tgs, err := protocol.DecodeTelegraphs(r.teleScratch[:0], payload); err == nil {
			r.teleScratch = tgs
			r.decalScratch = telegraphDecals(r.decalScratch, tgs, snap.Players, snap.Tick, sim.DefaultTickRate)
		}
	}
	if len(r.decalScratch) > 0 {
		for _, d := range r.decalScratch {
			y := float32(0)
			if snap.Zone == protocol.ZoneHub {
				y = world.GroundHeight(r.terrain, d.X, d.Z)
			}
			r.appendTelegraphDecal(d, y)
		}
	} else if snap.Boss.TelegraphRadius > 0 && snap.Boss.TelegraphKind != protocol.TelegraphNone {
		teleMat := r.matAvoid
		ringMat := r.matBossGold
		switch snap.Boss.TelegraphKind {
		case protocol.TelegraphStack:
			teleMat = r.matStack
		case protocol.TelegraphTankBuster:
			teleMat = r.matAvoid
			ringMat = r.matAvoid
		case protocol.TelegraphShockwave:
			teleMat = r.matBossP2
			ringMat = r.matBossP2
		}
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.discMesh,
			Material:  teleMat,
			Transform: translateScaleMat4(snap.Boss.TelegraphX, 0.045, snap.Boss.TelegraphZ, snap.Boss.TelegraphRadius, 1, snap.Boss.TelegraphRadius),
			Blend:     toonchar.EnvAlpha,
		})
		innerR := snap.Boss.TelegraphRadius * (0.18 + 0.82*snap.Boss.TelegraphProgress)
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  ringMat,
			Transform: groundRingMat4(snap.Boss.TelegraphX, 0.10, snap.Boss.TelegraphZ, innerR, 0),
			Blend:     toonchar.EnvAdditive,
		})
		// Shockwave donut inner safe-zone marker, sized by the encounter's own safe radius from the snapshot.
		if safe, ok := donutSafeRingMat4(snap.Boss); ok {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matHealFX,
				Transform: safe,
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Encounter Adds & Open-World Monsters (Kiln-sculpted Slimes, Ruin Stalkers, Void Casters, World Elites).
	var localTargetID uint32 = sim.BossEntityID
	for _, p := range snap.Players {
		if p.PeerID == localPeer && p.TargetID != 0 {
			localTargetID = p.TargetID
			break
		}
	}
	// Active 3D Ground Loot Drops (rotating purse + pulsing ring + vertical loot beam).
	for _, ld := range snap.Drops {
		dx, dz := ld.X-focus.X, ld.Z-focus.Z
		if dx*dx+dz*dz > 65.0*65.0 || !frustum.intersectsSphere(ld.X, ld.Y+1.0, ld.Z, 2.5) {
			continue
		}
		dropMat := r.matGlowMote
		beamH := float32(1.4)
		switch ld.Rarity {
		case 1: // Uncommon
			dropMat = r.matHealFX
			beamH = 1.8
		case 2: // Rare
			dropMat = r.matPortalAzure
			beamH = 2.4
		case 3: // Epic
			dropMat = r.matArcaneFX
			beamH = 3.1
		case 4: // Legendary
			dropMat = r.matGoldFX
			beamH = 4.0
		}
		bob := float32(math.Sin(float64(elapsedSec*3.2+float32(ld.DropID)*0.9))) * 0.10
		spin := elapsedSec*1.9 + float32(ld.DropID)*0.7
		r.addSoftShadow(ld.X, ld.Y, ld.Z, 0.48)
		r.drawField("purse", trsYMat4(ld.X, ld.Y+.42+bob, ld.Z, spin, 1, 1, 1))
		pulse := 0.56 + 0.08*float32(math.Sin(float64(elapsedSec*4.0+float32(ld.DropID))))
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  dropMat,
			Transform: groundRingMat4(ld.X, ld.Y+0.08, ld.Z, pulse, 0),
			Blend:     toonchar.EnvAdditive,
		})
		if ld.Rarity >= 1 {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.beamMesh,
				Material:  dropMat,
				Transform: translateScaleMat4(ld.X, ld.Y+0.05, ld.Z, 0.055, beamH, 0.055),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Monsters and the corpses still playing their death clip, each posed by the clip of its animation state.
	for _, add := range r.anims.drawAdds {
		if snap.Zone == protocol.ZoneHub {
			dx, dz := add.X-focus.X, add.Z-focus.Z
			if dx*dx+dz*dz > 135.0*135.0 || !frustum.intersectsSphere(add.X, add.Y+1.5, add.Z, 3.0) {
				continue
			}
		}
		mob := r.anims.mob(add.EntityID)
		pose := math3d.Mat4Identity()
		if mob != nil {
			pose = mob.pose(elapsedSec).Matrix()
		}
		elemMat := r.elementMaterial(add.Element)
		r.addSoftShadow(add.X, add.Y, add.Z, 0.90)
		kind := add.Kind
		if r.drawEnemyModel(snap.Zone, add, elapsedSec, elemMat, pose) {
			kind = enemyDrawnKind
		}
		switch kind {
		case enemyDrawnKind:
		case 1: // Glossy expressive anime Elemental Slime facing patrol/target yaw; its slime clip hops and squashes it.
			s := float32(1.42)
			slimeMesh := r.toonSlimeMesh
			slimeMat := r.toonSlimeMaterial(add.Element)
			slimeYaw := add.Yaw
			if slimeYaw == 0 {
				slimeYaw = float32(math.Atan2(float64(focus.X-add.X), float64(focus.Z-add.Z)))
			}
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      slimeMesh,
					Material:  slimeMat,
					Transform: trsYMat4(add.X, add.Y, add.Z, slimeYaw, s, s, s).Mul(pose),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  elemMat,
					Transform: groundRingMat4(add.X, add.Y+0.12, add.Z, 1.05, elapsedSec*1.6),
					Blend:     toonchar.EnvAdditive,
				},
			)
		case 2: // Ruin Stalker golem rotated along authoritative AI yaw and posed by its brute clips.
			root := trsYMat4(add.X, add.Y, add.Z, add.Yaw, 1, 1, 1).Mul(pose)
			r.drawField("stalker", root)
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: elemMat, Transform: root.Mul(translateScaleMat4(0, 1.31, .51, .16, .16, 1)), Blend: toonchar.EnvAdditive})
		case 3: // Void Caster; the caster clip lifts it 0.35 m and bobs it.
			body := trsYMat4(add.X, add.Y+0.05, add.Z, add.Yaw, 1, 1, 1).Mul(pose)
			r.drawField("oracle", body)
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: elemMat, Transform: groundRingMat4(add.X, add.Y+1.15, add.Z, .95, elapsedSec*2.2), Blend: toonchar.EnvAdditive})
		case 4: // World Boss or field elite
			// World Bosses use their own skinned Kiln model driven by the boss clips; field elites (and a World Boss whose model failed to load) draw the field sentinel posed by the brute clips.
			bossIdx := worldBossKilnModel(add)
			bossState, bossSec := toonchar.BossAnimIdle, elapsedSec
			if mob != nil {
				bossState, bossSec = mob.bossState, mob.bossSince
			}
			if r.drawKilnBoss(dev, bossIdx, add.X, add.Y, add.Z, add.Yaw, bossState, bossSec, dt, add.AIState == protocol.MobAIEnrage) {
				if add.HP > 0 {
					ringY := add.Y + kilnBossModels[bossIdx].height + 0.35
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.thinRingMesh,
						Material:  r.matBossGold,
						Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: ringY, Z: add.Z}).Mul(math3d.RotateZ(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1.15, Z: 1})),
						Blend:     toonchar.EnvAdditive,
					})
				}
				break
			}
			r.drawField("sentinel", trsYMat4(add.X, add.Y, add.Z, add.Yaw, 1.46, 1.46, 1.46).Mul(pose))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: r.matBossGold, Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 3.25, Z: add.Z}).Mul(math3d.RotateZ(elapsedSec * 1.1)).Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1.15, Z: 1})), Blend: toonchar.EnvAdditive})
		default: // Frost Crystal dungeon add (a star core in the astral wings); the caster clip floats it, and it spins in place.
			model := "frostheart"
			if snap.EncounterIndex == 2 || snap.EncounterIndex == 5 {
				model = "starcore"
			}
			r.drawField(model, math3d.Translate(math3d.Vec3{X: add.X, Y: add.Y + 1.1, Z: add.Z}).Mul(pose).Mul(math3d.RotateY(elapsedSec*1.5)))
		}
		if add.HP <= 0 {
			// A corpse has no telegraph or target ring.
			continue
		}
		// Monster AI Telegraph / Enrage Visual Feedback Rings! A monster whose cast is in the telegraph list already has its exact ground decal; the growing ring only stands in for servers that do not send the list.
		if add.AIState == protocol.MobAICast && !hasDecalFor(r.decalScratch, add.EntityID) {
			castR := float32(1.4 + 2.4*add.CastProgress)
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.discMesh,
					Material:  r.matAvoid,
					Transform: translateScaleMat4(add.X, add.Y+0.06, add.Z, castR, 1, castR),
					Blend:     toonchar.EnvAlpha,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matGoldFX,
					Transform: groundRingMat4(add.X, add.Y+0.14, add.Z, castR, 0),
					Blend:     toonchar.EnvAdditive,
				},
			)
		} else if add.AIState == protocol.MobAIEnrage {
			rageR := float32(1.85 + 0.25*math.Sin(float64(elapsedSec*8.0)))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matAvoid,
				Transform: groundRingMat4(add.X, add.Y+0.18, add.Z, rageR, 0),
				Blend:     toonchar.EnvAdditive,
			})
		}
		if localTargetID == add.EntityID {
			pulse := float32(1.38 + 0.12*math.Sin(float64(elapsedSec*6.0)))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matBossGold,
				Transform: groundRingMat4(add.X, add.Y+0.12, add.Z, pulse, 0),
				Blend:     toonchar.EnvAdditive,
			})
		} else {
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matAvoid,
				Transform: groundRingMat4(add.X, add.Y+0.08, add.Z, 1.12, 0),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}

	// Stylized 3D Battle Pets, Hunter Combat Beasts & Timed Combat Summons.
	r.renderPets3D(dev, snap, focus, frustum, elapsedSec)

	// Skinned 6-part anime party members with SpringBones hair/cape, Face SDF, soft shadows & GPU Trails.
	camBasis, hasBasis := render3d.NewCameraBasis(cam.ViewMatrix(), cam.ProjMatrix())
	for _, p := range snap.Players {
		isLocal := p.PeerID == localPeer
		var peerDistSq float32
		if !isLocal && !lobbyPreview {
			pdx, pdz := p.X-focus.X, p.Z-focus.Z
			peerDistSq = pdx*pdx + pdz*pdz
			if peerDistSq > 110.0*110.0 || !frustum.intersectsSphere(p.X, p.Y+1.2, p.Z, 2.8) {
				continue
			}
		}
		animState, err := r.getPeerAnim(dev, p.PeerID)
		if err != nil {
			return sceneFrame{}, err
		}

		groundY := float32(0)
		if snap.Zone == protocol.ZoneHub {
			groundY = r.supportHeight(p.X, p.Z)
		}
		swimming := p.MoveMode == protocol.MoveModeSwim
		flying := p.MoveMode == protocol.MoveModeFly || p.MoveMode == protocol.MoveModeMountFly
		airborne := !swimming && !flying && (p.Y > groundY+0.20 || p.Flags&protocol.PlayerFlagGliding != 0)
		// p is a snapshot copy. Keep authoritative movement and targeting unchanged.
		p.Yaw = animState.trackMotion(p, snap.Zone, elapsedSec, float32(dt.Seconds()), airborne)
		speed, yawVel := animState.smoothSpeed, animState.smoothYawVel
		bodyScale := toonchar.BodyScaleFactor(p.Appearance.BodyScale)
		worldMat := math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}).
			Mul(math3d.RotateY(p.Yaw)).
			Mul(math3d.Scale(math3d.Vec3{X: bodyScale, Y: bodyScale, Z: bodyScale}))
		mountPose := toonchar.MountPoseNone
		shadowRadius := float32(0.72)
		if p.MountID > 0 {
			if mountMat, riderMat, spec, ok := computeMountTransforms(p.MountID, p.X, p.Y, p.Z, p.Yaw, bodyScale, speed, yawVel, elapsedSec); ok {
				r.appendMountDraws(dev, animState, dt, p.MountID, mountMat, p.X, groundY, p.Z, p.Yaw, camYaw, speed, yawVel, elapsedSec, airborne || flying, spec)
				worldMat = riderMat
				mountPose = spec.pose
				shadowRadius = spec.shadowRadius
				if spec.hoverBaseY > 0 {
					airborne = false
				}
			}
		}
		if !swimming {
			r.addSoftShadow(p.X, groundY, p.Z, shadowRadius)
		}
		if r.particles != nil {
			r.particles.UpdatePeer(p.PeerID, math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}, groundY, p.Yaw, speed, p.Flags, p.MountID, p.Buffs)
			if flying && (snap.Tick%3 == 0) {
				r.particles.SpawnFlightWindMotes(p.X, p.Y, p.Z)
			}
		}
		animInput := toonchar.AnimState{
			Speed:     speed,
			BodyScale: bodyScale,
			YawVel:    yawVel,
			Airborne:  airborne,
			Swimming:  swimming,
			Flying:    p.MoveMode == protocol.MoveModeFly,
			Casting:   p.CastingSlot > 0,
			Down:      p.Flags&protocol.PlayerFlagDown != 0,
			Time:      elapsedSec,
			MountPose: mountPose,
		}
		// The animation state (combo strike, cast or channel, flinch, emote, glide, dash, mount) comes from this player's snapshot, its emote trailer entry and the combat events that hit it.
		emote, hasEmote := protocol.EmoteOf(snap.Ext, uint32(p.PeerID))
		charState, charStateSec := animState.act.observe(&p, emote, hasEmote, r.anims.peerHit(p.PeerID), speed, airborne, elapsedSec)
		animInput = playerAnimState(animInput, charState, charStateSec, emote.Emote)
		if snap.Zone == protocol.ZoneHub && !airborne && !swimming && !flying && mountPose == toonchar.MountPoseNone {
			sn, cs := math.Sincos(float64(p.Yaw))
			dx, dz := .36*float32(sn), .36*float32(cs)
			animInput.OnTerrain = true
			animInput.Slope = clampF32Local((r.supportHeight(p.X+dx, p.Z+dz)-r.supportHeight(p.X-dx, p.Z-dz))/.72, -.65, .65)
		}
		animState.trail.Update(dt)
		if p.Flags&(protocol.PlayerFlagDashing|protocol.PlayerFlagGliding) != 0 || flying || speed > 5.5 || (p.MountID > 0 && speed > 2.2) {
			trailY := p.Y + 1.05
			if p.MountID > 0 {
				trailY = p.Y + 0.90
			}
			animState.trail.AddPoint(math3d.Vec3{X: p.X, Y: trailY, Z: p.Z})
		}
		if hasBasis && animState.trail.PointCount() >= 2 {
			r.trailPipe.AppendTrail(animState.trail, camBasis)
			hasTrails = true
		}

		if r.customAvatarMesh != nil && r.customAvatarMat != nil && p.PeerID == localPeer {
			if swimming && r.particles != nil && snap.Tick%4 == 0 && animState.lastSplashTick != snap.Tick {
				animState.lastSplashTick = snap.Tick
				r.particles.SpawnSwimSplash(p.X, p.Y, p.Z)
			}
			joints, _, _ := animState.animator.Evaluate(animInput, worldMat, dt)
			joints = r.avatarClips.TerrainPalette(joints, animInput, dt, worldMat, r.supportHeight)
			if offset, data := r.avatarClips.MorphUpdate(); len(data) > 0 {
				dev.WriteBuffer(r.customAvatarMesh.VertexBuffer(), offset, data)
			}
			if err := animState.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
				return sceneFrame{}, err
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
			// Character Create showcases the curated class preset, while Character Select
			// renders the selected saved hero's actual equipped weapons, shields, and armor.
			inLobbyPreview := r.sceneMode == sceneCharCreate || (r.sceneMode == sceneCharSelect && !r.hasLocalEquipped)
			wear := buildWearSpec(p.Class, p.Appearance, p.GearVisual, eqPtr, inLobbyPreview, presetIdx)
			joints := r.appendVRMCharacterDraws(
				dev, animState, worldMat,
				animInput,
				dt,
				wear,
				p.Flags&protocol.PlayerFlagShielded != 0,
				!isLocal && peerDistSq > 24.0*24.0,
			)
			if swimming && r.particles != nil && animState.vrmAnim != nil && len(joints) > 0 {
				surface := p.Y + .55
				for side, bone := range []int{toonchar.VRMLeftHand, toonchar.VRMRightHand} {
					hand := animState.vrmAnim.JointWorld(bone)
					if animState.handEnteredWater(side, hand[13]-surface) {
						r.particles.spawnWaterDroplets(hand[12], surface, hand[14], .09, 5)
					}
				}
			}
			if r.particles != nil && r.vrmWardrobe != nil && len(joints) > 0 {
				var enh, ench uint8
				if p.PeerID == localPeer {
					enh = r.localWeaponEnhance
					ench = r.localWeaponEnchant
				}
				wMid, wTip, wRad, hasW := r.vrmWardrobe.weaponWorldPoints(wear.weaponKind, joints)
				oPos, hasO := r.vrmWardrobe.offhandWorldPoint(wear.offhandKind, joints)
				r.particles.UpdatePeerWeaponPose(p.PeerID, wear.weaponKind, wear.offhandKind, enh, ench, wMid, wTip, wRad, hasW, oPos, hasO)
			}
		}

		if isLocal && !lobbyPreview {
			r.localFootstep(animState, p, snap.Zone, airborne, elapsedSec)
		}
		if p.Flags&protocol.PlayerFlagGliding != 0 || p.MoveMode == protocol.MoveModeFly {
			flap := float32(0)
			if p.MoveMode == protocol.MoveModeFly {
				flap = float32(math.Sin(float64(elapsedSec*6.2))) * 0.14
			}
			wingBase := worldMat.Mul(math3d.Translate(math3d.Vec3{Y: 1.34, Z: -0.24})).Mul(math3d.RotateX(flap)).Mul(math3d.Scale(math3d.Vec3{X: 1.18, Y: 1.18, Z: 1.18}))
			r.drawField("glider", wingBase)
			if p.MoveMode == protocol.MoveModeFly {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matPortalAzure,
					Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.15, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 2.4)).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 0.95, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				})
			}
		}
		if swimming {
			t1 := elapsedSec * 0.9
			rip1 := 0.72 + 0.42*(t1-float32(int(t1)))
			t2 := t1 + 0.5
			rip2 := 0.72 + 0.42*(t2-float32(int(t2)))
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matPortalFrost,
					Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.56, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rip1, Y: rip1, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
				toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matGlowMote,
					Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y + 0.57, Z: p.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: rip2, Y: rip2, Z: 1})),
					Blend:     toonchar.EnvAdditive,
				},
			)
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

	// These combat meshes only feed the additive pass, which is disabled with effects off.
	if r.vfxOff {
		vfx = nil
	}
	for _, fx := range vfx {
		u := float32(now.Sub(fx.startedAt).Seconds() / fx.duration.Seconds())
		if u < 0 || u > 1 {
			continue
		}
		switch fx.ev.Kind {
		case protocol.EventCastHit:
			dx := fx.ev.ToX - fx.ev.FromX
			dz := fx.ev.ToZ - fx.ev.FromZ
			distSq := dx*dx + dz*dz
			yaw := float32(math.Atan2(float64(dx), float64(dz)))
			if distSq < 5.5*5.5 {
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
				sc := 0.32 * (1.0 - su*0.65)
				baseY := 1.3 + su*0.95
				disc := trsYMat4(0, 0, 0, camYaw, sc, sc, sc)
				for k := range 6 {
					ang := float64(k)*(math.Pi/3) + float64(fx.ev.ID)
					sx := fx.ev.ToX + float32(math.Cos(ang))*su*1.75
					sz := fx.ev.ToZ + float32(math.Sin(ang))*su*1.75
					disc[12], disc[13], disc[14] = sx, baseY, sz
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      r.vDiscMesh,
						Material:  r.matGlowMote,
						Transform: disc,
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
			// 12-particle radial elemental burst for crisp hit-impact feedback.
			sc := 0.36 * (1.0 - u*0.72)
			baseY := 1.25 + float32(math.Sin(float64(u)*math.Pi))*1.6
			disc := trsYMat4(0, 0, 0, camYaw, sc, sc, sc)
			for k := range 12 {
				ang := float64(k)*(2*math.Pi/12.0) + float64(fx.ev.ID)*0.37
				rad := 0.45 + u*2.85*(0.75+0.25*float32(k%3))
				px := fx.ev.ToX + float32(math.Cos(ang))*rad
				pz := fx.ev.ToZ + float32(math.Sin(ang))*rad
				py := baseY + float32(k%3)*0.22

				pm := partMat
				if k%2 == 1 {
					pm = mat
				}
				disc[12], disc[13], disc[14] = px, py, pz
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.vDiscMesh,
					Material:  pm,
					Transform: disc,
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
			sc := 0.48 * (1.0 - u*0.65)
			baseY := 1.0 + float32(math.Sin(float64(u)*math.Pi))*3.2
			disc := trsYMat4(0, 0, 0, camYaw, sc, sc, sc)
			for k := range 16 {
				ang := float64(k)*(2*math.Pi/16.0) + float64(fx.ev.ID)*0.41
				rad := 0.8 + u*6.2*(0.7+0.3*float32(k%3))
				px := fx.ev.ToX + float32(math.Cos(ang))*rad
				pz := fx.ev.ToZ + float32(math.Sin(ang))*rad
				py := baseY + float32(k%4)*0.35

				pm := r.matBossGold
				if k%3 == 1 {
					pm = r.matArcaneFX
				} else if k%3 == 2 {
					pm = r.matCrystal
				}
				disc[12], disc[13], disc[14] = px, py, pz
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.vDiscMesh,
					Material:  pm,
					Transform: disc,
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

	// Dynamic 3D weather precipitation (rain streaks, ground splashes, swirling snowflakes).
	if !r.vfxOff && r.hasWeather {
		r.appendWeatherParticles(focus, camYaw, elapsedSec, snap.Zone == protocol.ZoneHub)
	}

	// Dynamic weather-driven atmosphere (smoothly interpolated sun, fog, sky, and lightning flash).
	wb := r.weather
	if !r.hasWeather {
		p := weatherPresets[WeatherClear]
		wb = weatherBlend{
			activeSkyKind:    WeatherClear,
			sunDir:           p.sunDir,
			sunColor:         p.sunColor,
			sunIntensity:     p.sunIntensity,
			skyAmbient:       p.skyAmbient,
			groundAmbient:    p.groundAmbient,
			fogColor:         p.fogColor,
			fogSunColor:      p.fogSunColor,
			fogDensity:       p.fogDensity,
			fogStart:         p.fogStart,
			charKeyColor:     p.charKeyColor,
			charKeyIntensity: p.charKeyIntensity,
			charAmbColor:     p.charAmbColor,
			charAmbIntensity: p.charAmbIntensity,
			shadowStrength:   p.shadowStrength,
			skyClearColor:    p.skyClearColor,
		}
	}

	// Step and upload GPU-instanced 3D particles (mounts, locomotion, dash/jump/potion,
	// weapon enchants, buffs, combat bursts, Boss/Telegraph, monsters, world landmarks,
	// biome/weather atmosphere, and Character Select/Create showcase pedestal).
	isPedestalMode := mode == sceneCharSelect || mode == sceneCharCreate
	hideWorldParticles := r.vfxOff || lobbyPreview || isCleanVista
	showParticles := (!hideWorldParticles || (isPedestalMode && !r.vfxOff)) && r.particles != nil
	if r.particles != nil && hasBasis {
		if isPedestalMode {
			r.particles.StepAndUploadPedestalOnly(dev, dt, heroPos, localPeer, camBasis.Right, camBasis.Up, r.vfxOff)
		} else {
			if !hideWorldParticles {
				r.particles.UpdateWorldMasks(waypointMask, skyseedMask, chestMask)
				r.particles.UpdateGatherMask(r.gatherMask)
				r.particles.UpdateBossAndTelegraph(snap.Zone, snap.EncounterIndex, snap.Boss)
				r.particles.UpdateAdds(snap.Adds, focus)
				r.particles.UpdateAtmosphere(snap.Zone, world.BiomeAt(focus.X, focus.Z).ID, wb, focus)
			}
			r.particles.cullFrustum = &frustum
			r.particles.StepAndUpload(dev, dt, snap.Zone, snap.EncounterIndex, focus, camBasis.Right, camBasis.Up, hideWorldParticles)
			r.particles.cullFrustum = nil
		}
	}
	flash := wb.stormFlash * rs.FlashIntensity
	addFlash3 := func(c [3]float32, amt float32) [3]float32 {
		return [3]float32{
			min(float32(1.4), c[0]+amt*0.72),
			min(float32(1.4), c[1]+amt*0.80),
			min(float32(1.5), c[2]+amt*0.95),
		}
	}
	sunDir := wb.sunDir
	atmo := toonchar.EnvSceneAtmosphere{
		Focus:         focus,
		SunDirection:  sunDir,
		SunColor:      addFlash3(wb.sunColor, flash*0.85),
		SunIntensity:  wb.sunIntensity + flash*1.15,
		SkyAmbient:    addFlash3(wb.skyAmbient, flash*0.55),
		GroundAmbient: addFlash3(wb.groundAmbient, flash*0.25),
		FogColor:      addFlash3(wb.fogColor, flash*0.45),
		FogSunColor:   addFlash3(wb.fogSunColor, flash*0.60),
		FogDensity:    wb.fogDensity,
		FogStart:      wb.fogStart,
		Time:          elapsedSec,
	}
	if snap.Zone == protocol.ZoneHub && !isCleanVista && !lobbyPreview {
		atmo.PointLights = r.plazaLights(focus, cam.Pos, frustum, camYaw, wb.nightLight)
	}
	if isFrost {
		atmo.FogColor = [3]float32{
			min(float32(1), atmo.FogColor[0]*0.45+0.42),
			min(float32(1), atmo.FogColor[1]*0.45+0.48),
			min(float32(1), atmo.FogColor[2]*0.45+0.54),
		}
		atmo.SkyAmbient = [3]float32{
			max(atmo.SkyAmbient[0], 0.40),
			max(atmo.SkyAmbient[1], 0.54),
			max(atmo.SkyAmbient[2], 0.76),
		}
	} else if isAstral {
		atmo.FogColor = [3]float32{0.42, 0.44, 0.72}
		atmo.FogSunColor = [3]float32{0.96, 0.82, 0.52}
	}

	ck := addFlash3(wb.charKeyColor, flash*0.55)
	ca := addFlash3(wb.charAmbColor, flash*0.40)
	charLight := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: sunDir,
			Color:     math3d.Vec3{X: ck[0], Y: ck[1], Z: ck[2]},
			Intensity: wb.charKeyIntensity + flash*0.65,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: ca[0], Y: ca[1], Z: ca[2]},
			Intensity: wb.charAmbIntensity,
		},
	}

	if isPedestalMode {
		charLight = portraitLight(camYaw)
	}
	if err := r.batchVRMCharacters(dev); err != nil {
		return sceneFrame{}, err
	}
	// The draw lists are complete: everything after this only encodes them into render passes.
	r.stats = frameStats{build: time.Since(buildStart)}
	return sceneFrame{
		movingCaster:  movingCaster,
		rs:            rs,
		cam:           cam,
		focus:         focus,
		zone:          snap.Zone,
		wing:          snap.EncounterIndex,
		wb:            wb,
		atmo:          atmo,
		charLight:     charLight,
		hasTrails:     hasTrails,
		showParticles: showParticles,
	}, nil
}

// plazaLights returns the visible light volumes, including sources just outside the camera that still illuminate the ground.
func (r *toonRenderer) plazaLights(focus, eye math3d.Vec3, frustum viewFrustum, yaw, night float32) []render3d.PointLight {
	if night <= 0 {
		return nil
	}
	lights := r.hubLights[:0]
	add := func(p, color math3d.Vec3, radius, intensity, housingRadius float32) {
		if len(lights) == cap(lights) || !frustum.intersectsSphere(p.X, p.Y, p.Z, radius) {
			return
		}
		fade := night * (1 - smoothstepF(32*32, 48*48, p.Sub(focus).LenSq()))
		if fade <= 0 {
			return
		}
		lights = append(lights, render3d.PointLight{Position: p, Color: color, Intensity: intensity * fade, Range: radius})
		if housingRadius > 0 && !r.vfxOff && frustum.intersectsSphere(p.X, p.Y, p.Z, 1.2) {
			// Keep the glow in front of the opaque housing along the sightline, so its center stays on the flame.
			center := p.Add(eye.Sub(p).Norm().Scale(housingRadius))
			size := 1.15 * float32(math.Sqrt(float64(fade)))
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh: r.vDiscMesh, Material: r.matLampGlow, Blend: toonchar.EnvAdditive,
				Transform: trsYMat4(center.X, center.Y, center.Z, yaw, size, size, 1),
				Normal:    math3d.Mat4Identity(), HasNormal: true,
			})
		}
	}
	// Cool light inside the fountain picks out the lip and spray between the two warm bowls.
	add(math3d.Vec3{Y: 2.4, Z: -3.8}, math3d.Vec3{X: .10, Y: .76, Z: 1}, 5.6, 6.2, 0)
	for _, p := range r.hubTorchAnchors {
		p.Y -= .25 // The ember emitter sits above the flame center.
		add(p, math3d.Vec3{X: 1, Y: .39, Z: .095}, 6.4, 9, .42)
	}
	for _, p := range r.hubLanternAnchors {
		add(p, math3d.Vec3{X: 1, Y: .56, Z: .19}, 7, 10, .23)
	}
	return lights
}

// Reuse a stationary hub shadow map until a nearby caster moves or the
// daylight changes. Pace small changes at half rate to limit per-caster
// buffer writes on Metal (https://github.com/nsgo-dev/nsgo/issues/3572).
func (r *toonRenderer) needsShadowPass(sf sceneFrame) bool {
	if !r.shadowValid || r.lastShadowZone != sf.zone || (sf.zone == protocol.ZoneDungeon && r.lastShadowWing != sf.wing) || r.prevShadOff != r.shadowsOff {
		return true
	}
	if r.shadowsOff {
		return false
	}
	dx, dz := sf.focus.X-r.lastShadowFocusX, sf.focus.Z-r.lastShadowFocusZ
	movedSq := dx*dx + dz*dz
	if movedSq > 4 {
		return true
	}
	if r.shadowTick%2 != 0 {
		return false
	}
	if sf.zone == protocol.ZoneDungeon || sf.movingCaster || movedSq > 0.12 {
		return true
	}
	// Compare against the last rendered map so small clock steps accumulate.
	// A 0.01 radian change moves a 13 m silhouette about one shadow texel.
	prev := r.shadowMap.Uniforms()
	return prev.LightDirection.Sub(sf.wb.sunDir).LenSq() > 0.01*0.01 ||
		math.Abs(float64(prev.Strength-sf.wb.shadowStrength)) > 0.01
}

func (r *toonRenderer) encodeShadows(dev *gpu.Device, target render3d.ShadowPassTarget, sf sceneFrame) error {
	r.shadowTick++
	if !r.needsShadowPass(sf) {
		return nil
	}
	focus := sf.focus
	shadowCfg := render3d.DefaultDirectionalShadowConfig()
	shadowCfg.Direction = sf.wb.sunDir
	shadowCfg.Target = math3d.Vec3{X: focus.X, Y: 0, Z: focus.Z}
	shadowCfg.OrthoSize = 68.0
	shadowCfg.DepthRange = 130.0
	shadowCfg.Resolution = r.shadowMap.Resolution()
	shadowCfg.DepthBias = 0.0022
	shadowCfg.NormalBias = 0.06
	shadowCfg.PCFKernel = render3d.ShadowFilterPCF3x3
	shadowCfg.Strength = sf.wb.shadowStrength
	if r.shadowsOff {
		shadowCfg.Strength = 0.0
	}
	shadowCfg.TexelSnap = true
	if _, err := r.shadowMap.Update(dev, shadowCfg); err != nil {
		return err
	}
	shadowPass := r.shadowMap.BeginShadowPass(dev, target)
	if shadowPass == nil {
		return fmt.Errorf("begin directional shadow pass")
	}
	if !r.shadowsOff {
		for _, sc := range r.shadowCasters {
			r.shadowMap.DrawCaster(shadowPass, sc.mesh, sc.transform)
		}
		r.stats.draws.shadow = len(r.shadowCasters)
	}
	shadowPass.End()
	r.shadowValid = true
	r.prevShadOff = r.shadowsOff
	r.lastShadowZone = sf.zone
	r.lastShadowWing = sf.wing
	r.lastShadowFocusX = focus.X
	r.lastShadowFocusZ = focus.Z
	return nil
}

// encodeScene records the shadow, scene, post and present passes of the draw lists buildScene filled, submits the frame and fills r.stats.draws.
func (r *toonRenderer) encodeScene(frame *gpu.Frame, sf sceneFrame) error {
	dev := frame.Device()
	w, h := frame.Size()
	rs, cam, wb, atmo, charLight, hasTrails, showParticles := sf.rs, sf.cam, sf.wb, sf.atmo, sf.charLight, sf.hasTrails, sf.showParticles

	// Player graphics settings (ui_config_settings.go): bloom/SSAO stages and the render scale. A scaled scene only renders when the FXAA present pass upsamples it to the window; the direct swapchain path keeps full size.
	_ = r.postStack.SetBloom(rs.Bloom, render3d.BloomConfig{})
	_ = r.postStack.SetSSAO(rs.SSAO, render3d.SSAOConfig{})
	sw, sh := w, h
	if r.fxaaTarget != nil && r.fxaaPass != nil && r.fxaaPass.Valid() {
		sw, sh = scaledRenderSize(w, h, rs.RenderScale)
	}
	if err := r.postStack.Resize(dev, uint32(sw), uint32(sh)); err != nil {
		return err
	}
	if r.fxaaTarget != nil {
		if _, err := r.fxaaTarget.Resize(dev, uint32(sw), uint32(sh)); err != nil {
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

	if err := r.encodeShadows(dev, frame, sf); err != nil {
		return err
	}
	shadowGroup := r.shadowMap.BindGroup()

	r.envPipe.Begin()
	r.charPipe.Begin()

	activeSky := wb.skyClearColor
	if activeSky == 0 {
		activeSky = skyColor
	}
	if sf.zone == protocol.ZoneDungeon {
		wing := int(sf.wing) % len(r.dungeonSkyColors)
		if r.dungeonSkyColors[wing] != 0 {
			activeSky = r.dungeonSkyColors[wing]
		}
	}

	pass := r.postStack.BeginScenePass(frame, activeSky)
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
	// 3. Weather-graded painterly Windrise cloud skybox at far depth 1.0.
	activeSkyGroup := r.skyGroup
	if int(wb.activeSkyKind) < len(r.skyGroups) && r.skyGroups[wb.activeSkyKind] != nil {
		activeSkyGroup = r.skyGroups[wb.activeSkyKind]
	}
	if r.sceneMode == sceneCharCreate || r.sceneMode == sceneCharSelect {
		activeSkyGroup = r.studioSky
	}
	r.skyPipe.Draw(pass, activeSkyGroup)
	// 4. Translucent alpha pass: soft contact shadows, feathered stone plaza, shimmering water, Domain portal veils, translucent telegraphs.
	if err := r.envPipe.Draw(dev, pass, r.camera.BindGroup(), shadowGroup, atmo, toonchar.EnvAlpha, r.envDraws...); err != nil {
		pass.End()
		return err
	}
	if showParticles {
		r.particles.DrawAlpha(pass, r.camera.BindGroup())
	}
	// 5. Additive luminous glow pass: wind motes, delicate astrolabe halos, energy slashes, magic VFX + 3D ribbon trails + GPU particles.
	if !r.vfxOff {
		if err := r.envPipe.Draw(dev, pass, r.camera.BindGroup(), shadowGroup, atmo, toonchar.EnvAdditive, r.envDraws...); err != nil {
			pass.End()
			return err
		}
		if hasTrails {
			r.trailPipe.Draw(pass, r.camera.BindGroup())
		}
		if showParticles {
			r.particles.DrawAdditive(pass, r.camera.BindGroup())
		}
	}
	pass.End()

	useFXAA := r.fxaaTarget != nil && r.fxaaPass != nil && r.fxaaPass.Valid()
	r.stats.draws = sceneDrawCalls(r.envDraws, r.envPipe.AdditiveDrawCalls(), r.charPipe.DrawCalls(), r.stats.draws.shadow, !r.vfxOff, hasTrails, showParticles, r.particles, rs, useFXAA)

	if useFXAA {
		if err := r.postStack.ApplyScene(dev, frame, r.fxaaTarget.Texture()); err != nil {
			return err
		}
		fxPass := frame.BeginRenderPass(gpu.RenderPassDesc{
			Label: "aether.fxaa.present",
			ColorAttachments: []gpu.ColorAttachment{{
				LoadOp:     gpu.LoadClear,
				StoreOp:    gpu.StoreStore,
				ClearColor: activeSky,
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

// countEnvDraws is the number of draws toonchar.EnvRenderer.Draw issues for blend mode: one per entry of that mode with a valid mesh and material.
func countEnvDraws(draws []toonchar.EnvDraw, mode toonchar.EnvBlendMode) int {
	n := 0
	for i := range draws {
		d := &draws[i]
		if d.Blend == mode && d.Mesh != nil && d.Mesh.Valid() && d.Material != nil && d.Material.Valid() {
			n++
		}
	}
	return n
}

// sceneDrawCalls counts the draw calls of one frame from its finished draw lists: the shadow casters drawn this frame, the environment draws per blend pass after instancing (the additive pass only with VFX on), the character surface and outline commands, the skybox, the instanced particle batches, the ribbon trails, and one full-screen draw per post stage (composite, bloom, SSAO, FXAA present). A post stage that issues several internal passes is still counted once, so the figure is a lower bound.
func sceneDrawCalls(env []toonchar.EnvDraw, additive, chars, shadow int, vfx, trails, showParticles bool, ps *particleSystem3D, rs renderSettings, fxaa bool) drawCallCounts {
	d := drawCallCounts{
		shadow:    shadow,
		opaque:    countEnvDraws(env, toonchar.EnvOpaque),
		character: chars,
		sky:       1,
		alpha:     countEnvDraws(env, toonchar.EnvAlpha),
		post:      1,
	}
	if vfx {
		d.additive = additive
		if trails {
			d.trails = 1
		}
	}
	if showParticles && ps != nil {
		if ps.alphaCount > 0 {
			d.particles++
		}
		if vfx && ps.addCount > 0 {
			d.particles++
		}
	}
	if rs.Bloom {
		d.post++
	}
	if rs.SSAO {
		d.post++
	}
	if fxaa {
		d.post++
	}
	return d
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
