package main

import (
	"encoding/binary"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/particles"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	maxAdditiveParticles = 6144
	maxAlphaParticles    = 4096
	maxOneShotEmitters   = 96
	maxMonsterAuras      = 16
)

type oneShotEmitter struct {
	em       *particles.Emitter3D
	additive bool
}

type peerParticleRig struct {
	mountID       uint8
	prevMountInit bool
	buffKind      uint8
	prevBuffInit  bool
	prevFlags     uint8
	prevAirborne  bool
	peakAirY      float32
	weaponKind    string
	weaponEnhance uint8
	weaponEnchant uint8
	offhandKind   string
	mountAdd      *particles.Emitter3D
	mountAlpha    *particles.Emitter3D
	locoAlpha     *particles.Emitter3D
	dashAdd       *particles.Emitter3D
	downAlpha     *particles.Emitter3D
	buffAdd       *particles.Emitter3D
	buffAlpha     *particles.Emitter3D
	weaponAdd     *particles.Emitter3D
	weaponAlpha   *particles.Emitter3D
	offhandAdd    *particles.Emitter3D
}

type monsterParticleSlot struct {
	entityID uint32
	kind     uint8
	element  uint8
	lastPos  math3d.Vec3
	seenTick uint64
	em       *particles.Emitter3D
}

type landmarkEmitter struct {
	pos      math3d.Vec3
	maxDist2 float32
	em       *particles.Emitter3D
	additive bool
}

// particleSystem3D drives all GPU-instanced 3D soft-circle particles across the
// world (mounts, locomotion, dashes, jumps, potions, weapon enchants, buffs/debuffs,
// combat skill bursts, boss & telegraph mechanics, monsters, landmarks, biome/weather
// atmosphere, showcase pedestal, and progression celebrations).
type particleSystem3D struct {
	addPipe      *gpu.Pipeline
	alphaPipe    *gpu.Pipeline
	quadBuf      *gpu.Buffer
	addInstBuf   *gpu.Buffer
	alphaInstBuf *gpu.Buffer

	addScratch   []byte
	alphaScratch []byte
	addCount     uint32
	alphaCount   uint32

	peers    map[netplay.PeerID]*peerParticleRig
	oneShots []oneShotEmitter

	// World ambient emitters (initialized lazily when anchors are provided).
	ambientReady     bool
	hubFountainMist  *particles.Emitter3D
	hubFountainSpark *particles.Emitter3D
	hubPortals       [3]*particles.Emitter3D
	hubTorches       []*particles.Emitter3D
	hubSakura        []*particles.Emitter3D
	hubLanterns      []*particles.Emitter3D
	hubFrostCrystals []*particles.Emitter3D
	hubForgeEmbers   *particles.Emitter3D
	hubQuestCrystal  *particles.Emitter3D
	hubRuinsRelic    *particles.Emitter3D
	hubWindCurrents  []landmarkEmitter
	hubWaypoints     []landmarkEmitter
	hubSkyseeds      []landmarkEmitter
	hubChests        []landmarkEmitter
	hubGatherNodes   []landmarkEmitter
	waypointMask     uint16
	skyseedMask      uint16
	chestMask        uint16
	gatherMask       uint16
	masksInit        bool
	gatherMaskInit   bool

	// Dungeon ambient, Boss state & Floor Telegraph emitters.
	dungeonAmbAdd   *particles.Emitter3D
	dungeonAmbAlpha *particles.Emitter3D
	dungeonAmbWing  uint8
	bossWing        uint8
	bossAmbient     *particles.Emitter3D
	bossCast        *particles.Emitter3D
	bossCastInter   bool
	bossShield      *particles.Emitter3D
	bossExposed     *particles.Emitter3D
	bossActive      bool
	telegraphKind   uint8
	telegraphEm     *particles.Emitter3D
	telegraphActive bool

	// Live open-world monster & dungeon add auras + death tracking.
	monsterSlots map[uint32]*monsterParticleSlot
	monsterTick  uint64

	// Camera-following biome & weather atmosphere + Character Select showcase pedestal.
	atmoBiome      uint8
	atmoWeather    WeatherKind
	atmoInit       bool
	atmoAdd        *particles.Emitter3D
	atmoAlpha      *particles.Emitter3D
	prevStormFlash float32
	pedestalAdd    *particles.Emitter3D

	lastZone    uint8
	hasZone     bool
	nextSeed    uint64
	cullFrustum *viewFrustum
}

func newParticleSystem3D(
	cx *core.Scope,
	dev *gpu.Device,
	camLayout *gpu.BindGroupLayout,
	colorFmt, depthFmt gpu.TextureFormat,
) (*particleSystem3D, error) {
	return newParticleSystem3DWithSamples(cx, dev, camLayout, colorFmt, depthFmt, 1)
}

func newParticleSystem3DWithSamples(
	cx *core.Scope,
	dev *gpu.Device,
	camLayout *gpu.BindGroupLayout,
	colorFmt, depthFmt gpu.TextureFormat,
	sampleCount int,
) (*particleSystem3D, error) {
	ps := &particleSystem3D{
		peers:        make(map[netplay.PeerID]*peerParticleRig),
		monsterSlots: make(map[uint32]*monsterParticleSlot),
		addScratch:   make([]byte, 0, maxAdditiveParticles*particles.ParticleInstanceStride),
		alphaScratch: make([]byte, 0, maxAlphaParticles*particles.ParticleInstanceStride),
		nextSeed:     0xAE74E12001,
	}
	if dev == nil || camLayout == nil {
		return ps, nil
	}

	addPipe, err := particles.NewParticlePipeline(cx, dev, particles.ParticlePipelineOptions{
		Label:        "aether.particles.additive",
		CameraLayout: camLayout,
		ColorFormat:  colorFmt,
		DepthFormat:  depthFmt,
		DepthWrite:   false,
		Blend:        particles.BlendAdditive,
		SoftCircle:   true,
		SampleCount:  sampleCount,
		Retained:     true,
	})
	if err != nil {
		return nil, err
	}
	alphaPipe, err := particles.NewParticlePipeline(cx, dev, particles.ParticlePipelineOptions{
		Label:        "aether.particles.alpha",
		CameraLayout: camLayout,
		ColorFormat:  colorFmt,
		DepthFormat:  depthFmt,
		DepthWrite:   false,
		Blend:        particles.BlendAlpha,
		SoftCircle:   true,
		SampleCount:  sampleCount,
		Retained:     true,
	})
	if err != nil {
		return nil, err
	}

	// 2-triangle unit quad: corner in [-0.5, 0.5]^2, UV in [0, 1]^2 (16 bytes * 6 = 96 bytes).
	quadVerts := [6][4]float32{
		{-0.5, -0.5, 0, 1},
		{0.5, -0.5, 1, 1},
		{0.5, 0.5, 1, 0},
		{-0.5, -0.5, 0, 1},
		{0.5, 0.5, 1, 0},
		{-0.5, 0.5, 0, 0},
	}
	quadBytes := make([]byte, 6*particles.ParticleQuadVertexStride)
	for i, v := range quadVerts {
		o := i * particles.ParticleQuadVertexStride
		binary.LittleEndian.PutUint32(quadBytes[o+0:], math.Float32bits(v[0]))
		binary.LittleEndian.PutUint32(quadBytes[o+4:], math.Float32bits(v[1]))
		binary.LittleEndian.PutUint32(quadBytes[o+8:], math.Float32bits(v[2]))
		binary.LittleEndian.PutUint32(quadBytes[o+12:], math.Float32bits(v[3]))
	}
	quadBuf, err := dev.CreateBuffer(cx, gpu.BufferDesc{
		Label:    "aether.particles.quad",
		Size:     uint64(len(quadBytes)),
		Usage:    gpu.UsageVertex | gpu.UsageCopyDst,
		Data:     quadBytes,
		Retained: true,
	})
	if err != nil {
		return nil, err
	}
	addInstBuf, err := dev.CreateBuffer(cx, gpu.BufferDesc{
		Label:    "aether.particles.inst.add",
		Size:     uint64(maxAdditiveParticles * particles.ParticleInstanceStride),
		Usage:    gpu.UsageVertex | gpu.UsageCopyDst,
		Retained: true,
	})
	if err != nil {
		return nil, err
	}
	alphaInstBuf, err := dev.CreateBuffer(cx, gpu.BufferDesc{
		Label:    "aether.particles.inst.alpha",
		Size:     uint64(maxAlphaParticles * particles.ParticleInstanceStride),
		Usage:    gpu.UsageVertex | gpu.UsageCopyDst,
		Retained: true,
	})
	if err != nil {
		return nil, err
	}

	ps.addPipe = addPipe
	ps.alphaPipe = alphaPipe
	ps.quadBuf = quadBuf
	ps.addInstBuf = addInstBuf
	ps.alphaInstBuf = alphaInstBuf
	return ps, nil
}

func (ps *particleSystem3D) allocSeed() uint64 {
	ps.nextSeed += 0x9e3779b97f4a7c15
	return ps.nextSeed
}

func (ps *particleSystem3D) setupAmbient(portalY [3]float32, torches, sakuras []math3d.Vec3) {
	if ps.ambientReady {
		return
	}
	ps.ambientReady = true

	// Central Hub Fountain water spray & mist (anchored to hub_fountain_basin at Z=-3.8).
	ps.hubFountainMist = particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     math3d.Vec3{X: 0, Y: 1.05, Z: -3.8},
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Ring3D(1.55),
		Blend:        particles.BlendAlpha,
		Rate:         14,
		MaxParticles: 48,
		LifetimeMin:  1100 * time.Millisecond,
		LifetimeMax:  1800 * time.Millisecond,
		SpeedMin:     0.55,
		SpeedMax:     1.15,
		Spread:       0.55,
		Drag:         1.1,
		Gravity:      math3d.Vec3{Y: -0.95},
		SizeMin:      0.22,
		SizeMax:      0.42,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.45}, {T: 0.4, Value: 1.0}, {T: 1, Value: 1.35}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xe0f2fe, 0.0)},
			{T: 0.25, Color: core.RGBA(0xe0f2fe, 0.34)},
			{T: 1.0, Color: core.RGBA(0xbae6fd, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.hubFountainSpark = particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     math3d.Vec3{X: 0, Y: 2.55, Z: -3.8},
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Sphere(0.55),
		Blend:        particles.BlendAdditive,
		Rate:         16,
		MaxParticles: 52,
		LifetimeMin:  900 * time.Millisecond,
		LifetimeMax:  1500 * time.Millisecond,
		SpeedMin:     0.9,
		SpeedMax:     1.75,
		Spread:       0.85,
		Gravity:      math3d.Vec3{Y: -2.4},
		SizeMin:      0.07,
		SizeMax:      0.14,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.8}, {T: 1, Value: 0.1}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.85)},
			{T: 0.5, Color: core.RGBA(0x7dd3fc, 0.65)},
			{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
		},
		Seed: ps.allocSeed(),
	})

	// 3 Hub Domain Portals (Azure Tide / Frostspire / Astral Gold).
	portalPos := [3]math3d.Vec3{
		{X: sim.HubPortalX, Y: portalY[0] + 1.85, Z: sim.HubPortalZ},
		{X: sim.FrostPortalX, Y: portalY[1] + 1.85, Z: sim.FrostPortalZ},
		{X: sim.AstralPortalX, Y: portalY[2] + 1.85, Z: sim.AstralPortalZ},
	}
	portalColors := [3][2]uint32{
		{0x7dd3fc, 0x0284c7}, // Tide Azure
		{0xe0f2fe, 0x38bdf8}, // Frostspire Ice
		{0xfef08a, 0xc084fc}, // Astral Gold-Violet
	}
	for i := range 3 {
		c0, c1 := portalColors[i][0], portalColors[i][1]
		ps.hubPortals[i] = particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      portalPos[i],
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(1.25),
			Blend:         particles.BlendAdditive,
			Rate:          15,
			MaxParticles:  48,
			LifetimeMin:   1200 * time.Millisecond,
			LifetimeMax:   2100 * time.Millisecond,
			SpeedMin:      0.35,
			SpeedMax:      0.85,
			Spread:        0.45,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.4}, {T: 1, Value: 0.6}},
			Turbulence:    particles.Turbulence3D{Strength: 0.55, Scale: 0.7, Speed: 0.8, Seed: ps.allocSeed()},
			SizeMin:       0.08,
			SizeMax:       0.17,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.3}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(c0, 0.0)},
				{T: 0.25, Color: core.RGBA(c0, 0.85)},
				{T: 0.75, Color: core.RGBA(c1, 0.55)},
				{T: 1.0, Color: core.RGBA(c1, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
	}

	// Plaza lit torches: flickering warm fire embers rising from torch bowls.
	for i, pos := range torches {
		if i >= 12 {
			break
		}
		ps.hubTorches = append(ps.hubTorches, particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:     pos,
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Sphere(0.18),
			Blend:        particles.BlendAdditive,
			Rate:         14,
			MaxParticles: 32,
			LifetimeMin:  680 * time.Millisecond,
			LifetimeMax:  1300 * time.Millisecond,
			SpeedMin:     0.65,
			SpeedMax:     1.45,
			Spread:       0.42,
			Drag:         0.55,
			Turbulence:   particles.Turbulence3D{Strength: 0.9, Scale: 1.5, Speed: 1.5, Seed: ps.allocSeed()},
			SizeMin:      0.11,
			SizeMax:      0.24,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.15}, {T: 0.5, Value: 0.75}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
				{T: 0.28, Color: core.RGBA(0xfef08a, 0.92)},
				{T: 0.62, Color: core.RGBA(0xf97316, 0.80)},
				{T: 1.0, Color: core.RGBA(0xef4444, 0.0)},
			},
			Seed: ps.allocSeed(),
		}))
	}

	// Sakura trees: soft pink falling cherry-blossom petals drifting in the breeze.
	for i, pos := range sakuras {
		if i >= 8 {
			break
		}
		ps.hubSakura = append(ps.hubSakura, particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:     pos,
			Direction:    math3d.Vec3{X: 0.35, Y: -0.75, Z: 0.2},
			Shape:        particles.Box(3.8, 1.4, 3.8),
			Blend:        particles.BlendAlpha,
			Rate:         6,
			MaxParticles: 30,
			LifetimeMin:  2600 * time.Millisecond,
			LifetimeMax:  4200 * time.Millisecond,
			SpeedMin:     0.45,
			SpeedMax:     0.95,
			Spread:       0.55,
			Drag:         0.5,
			Gravity:      math3d.Vec3{Y: -0.25},
			Turbulence:   particles.Turbulence3D{Strength: 0.95, Scale: 0.45, Speed: 0.65, Seed: ps.allocSeed()},
			SizeMin:      0.08,
			SizeMax:      0.15,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.2, Value: 1.0}, {T: 0.85, Value: 0.9}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfbcfe8, 0.0)},
				{T: 0.15, Color: core.RGBA(0xf9a8d4, 0.82)},
				{T: 0.80, Color: core.RGBA(0xf472b6, 0.68)},
				{T: 1.0, Color: core.RGBA(0xf472b6, 0.0)},
			},
			Seed: ps.allocSeed(),
		}))
	}

	ps.configureDungeonAmbient(0)
}

func (ps *particleSystem3D) configureDungeonAmbient(wing uint8) {
	ps.dungeonAmbWing = wing
	var c0, c1, mistCol uint32
	switch wing % 3 {
	case 1: // Frostspire Sanctum
		c0, c1, mistCol = 0xffffff, 0x7dd3fc, 0xbae6fd
	case 2: // Astral Sanctum
		c0, c1, mistCol = 0xfef08a, 0xc084fc, 0x818cf8
	default: // Tide Spire
		c0, c1, mistCol = 0x7dd3fc, 0x38bdf8, 0x67e8f9
	}
	ps.dungeonAmbAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Box(22, 6, 22),
		Blend:        particles.BlendAdditive,
		Rate:         24,
		MaxParticles: 96,
		LifetimeMin:  2400 * time.Millisecond,
		LifetimeMax:  4200 * time.Millisecond,
		SpeedMin:     0.18,
		SpeedMax:     0.55,
		Spread:       1.0,
		Turbulence:   particles.Turbulence3D{Strength: 0.55, Scale: 0.35, Speed: 0.5, Seed: ps.allocSeed()},
		SizeMin:      0.07,
		SizeMax:      0.16,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.2}, {T: 0.4, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(c0, 0.0)},
			{T: 0.35, Color: core.RGBA(c0, 0.72)},
			{T: 0.80, Color: core.RGBA(c1, 0.48)},
			{T: 1.0, Color: core.RGBA(c1, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.dungeonAmbAlpha = particles.NewEmitter3D(particles.Emitter3DConfig{
		Direction:    math3d.Vec3{Y: 0.3},
		Shape:        particles.Box(20, 2.5, 20),
		Blend:        particles.BlendAlpha,
		Rate:         10,
		MaxParticles: 40,
		LifetimeMin:  2600 * time.Millisecond,
		LifetimeMax:  4000 * time.Millisecond,
		SpeedMin:     0.15,
		SpeedMax:     0.4,
		Spread:       1.2,
		SizeMin:      0.45,
		SizeMax:      0.85,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.5, Value: 1.0}, {T: 1, Value: 1.2}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(mistCol, 0.0)},
			{T: 0.4, Color: core.RGBA(mistCol, 0.14)},
			{T: 1.0, Color: core.RGBA(mistCol, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
}

func (ps *particleSystem3D) ensurePeer(peer netplay.PeerID) *peerParticleRig {
	if rig, ok := ps.peers[peer]; ok {
		return rig
	}
	rig := &peerParticleRig{
		locoAlpha: particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Ring3D(0.28),
			Blend:        particles.BlendAlpha,
			Rate:         0,
			MaxParticles: 48,
			LifetimeMin:  450 * time.Millisecond,
			LifetimeMax:  780 * time.Millisecond,
			SpeedMin:     0.35,
			SpeedMax:     0.95,
			Spread:       0.9,
			Drag:         2.2,
			Gravity:      math3d.Vec3{Y: 0.25},
			SizeMin:      0.16,
			SizeMax:      0.32,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.45}, {T: 0.35, Value: 1.0}, {T: 1, Value: 1.4}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xe6dcc5, 0.38)},
				{T: 0.5, Color: core.RGBA(0xd6c7a8, 0.24)},
				{T: 1.0, Color: core.RGBA(0xd6c7a8, 0.0)},
			},
			Seed: ps.allocSeed(),
		}),
		dashAdd: particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 0.2},
			Shape:         particles.Sphere(0.35),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.085,
			Blend:         particles.BlendAdditive,
			Rate:          0,
			MaxParticles:  42,
			LifetimeMin:   200 * time.Millisecond,
			LifetimeMax:   380 * time.Millisecond,
			SpeedMin:      2.4,
			SpeedMax:      5.2,
			Spread:        0.55,
			Drag:          2.2,
			SizeMin:       0.06,
			SizeMax:       0.14,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.92)},
				{T: 0.45, Color: core.RGBA(0x7dd3fc, 0.78)},
				{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
			},
			Seed: ps.allocSeed(),
		}),
		downAlpha: particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Ring3D(0.55),
			Blend:        particles.BlendAlpha,
			Rate:         0,
			MaxParticles: 32,
			LifetimeMin:  900 * time.Millisecond,
			LifetimeMax:  1600 * time.Millisecond,
			SpeedMin:     0.35,
			SpeedMax:     0.85,
			Spread:       0.45,
			SizeMin:      0.16,
			SizeMax:      0.30,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.4, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xef4444, 0.0)},
				{T: 0.3, Color: core.RGBA(0xb91c1c, 0.52)},
				{T: 1.0, Color: core.RGBA(0x581c87, 0.0)},
			},
			Seed: ps.allocSeed(),
		}),
	}
	ps.peers[peer] = rig
	return rig
}

func (ps *particleSystem3D) configureMountEmitters(rig *peerParticleRig, mountID uint8) {
	rig.mountID = mountID
	rig.mountAdd = nil
	rig.mountAlpha = nil

	switch mountID {
	case 1: // Armored Royal Charger: earthen hoof dust puffs + golden gallop wind streaks
		rig.mountAlpha = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Box(0.52, 0.10, 1.35),
			Blend:        particles.BlendAlpha,
			Rate:         0,
			MaxParticles: 72,
			LifetimeMin:  550 * time.Millisecond,
			LifetimeMax:  950 * time.Millisecond,
			SpeedMin:     0.45,
			SpeedMax:     1.25,
			Spread:       1.05,
			Drag:         2.0,
			Gravity:      math3d.Vec3{Y: 0.35},
			SizeMin:      0.28,
			SizeMax:      0.56,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.45}, {T: 0.35, Value: 1.05}, {T: 1, Value: 1.65}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xd6bf94, 0.56)},
				{T: 0.5, Color: core.RGBA(0xbca072, 0.38)},
				{T: 1.0, Color: core.RGBA(0xa7895c, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		rig.mountAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 0.4},
			Shape:         particles.Ring3D(0.65),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.075,
			Blend:         particles.BlendAdditive,
			Rate:          0,
			MaxParticles:  56,
			LifetimeMin:   380 * time.Millisecond,
			LifetimeMax:   680 * time.Millisecond,
			SpeedMin:      1.5,
			SpeedMax:      3.0,
			Spread:        0.85,
			Drag:          1.5,
			SizeMin:       0.08,
			SizeMax:       0.16,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.1}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef3c7, 0.92)},
				{T: 0.55, Color: core.RGBA(0xf59e0b, 0.65)},
				{T: 1.0, Color: core.RGBA(0xf59e0b, 0.0)},
			},
			Seed: ps.allocSeed(),
		})

	case 2: // Frostmane Alpha Wolf: glacial frost mist + glittering cyan ice crystals
		rig.mountAlpha = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 0.7},
			Shape:        particles.Box(0.55, 0.25, 1.45),
			Blend:        particles.BlendAlpha,
			Rate:         14,
			MaxParticles: 72,
			LifetimeMin:  650 * time.Millisecond,
			LifetimeMax:  1150 * time.Millisecond,
			SpeedMin:     0.25,
			SpeedMax:     0.85,
			Spread:       1.1,
			Drag:         1.5,
			Gravity:      math3d.Vec3{Y: 0.18},
			SizeMin:      0.24,
			SizeMax:      0.48,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.45}, {T: 0.4, Value: 1.0}, {T: 1, Value: 1.45}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xe0f2fe, 0.0)},
				{T: 0.25, Color: core.RGBA(0xbae6fd, 0.36)},
				{T: 1.0, Color: core.RGBA(0x7dd3fc, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		rig.mountAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Box(0.65, 0.45, 1.65),
			Blend:        particles.BlendAdditive,
			Rate:         22,
			MaxParticles: 84,
			LifetimeMin:  550 * time.Millisecond,
			LifetimeMax:  1050 * time.Millisecond,
			SpeedMin:     0.35,
			SpeedMax:     1.15,
			Spread:       0.95,
			Turbulence:   particles.Turbulence3D{Strength: 0.9, Scale: 1.1, Speed: 1.2, Seed: ps.allocSeed()},
			SizeMin:      0.06,
			SizeMax:      0.14,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.3, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.90)},
				{T: 0.45, Color: core.RGBA(0x7dd3fc, 0.72)},
				{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
			},
			Seed: ps.allocSeed(),
		})

	case 3: // Starlight Broom: violet-gold comet stardust streaming behind bristles
		rig.mountAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 0.35},
			Shape:        particles.Sphere(0.32),
			Blend:        particles.BlendAdditive,
			Rate:         32,
			MaxParticles: 110,
			LifetimeMin:  600 * time.Millisecond,
			LifetimeMax:  1150 * time.Millisecond,
			SpeedMin:     0.35,
			SpeedMax:     1.2,
			Spread:       1.1,
			Drag:         1.0,
			Turbulence:   particles.Turbulence3D{Strength: 1.1, Scale: 1.2, Speed: 1.4, Seed: ps.allocSeed()},
			SizeMin:      0.07,
			SizeMax:      0.16,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.85}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef08a, 0.92)},
				{T: 0.45, Color: core.RGBA(0xc084fc, 0.78)},
				{T: 0.80, Color: core.RGBA(0x7c3aed, 0.42)},
				{T: 1.0, Color: core.RGBA(0x7c3aed, 0.0)},
			},
			Seed: ps.allocSeed(),
		})

	case 4: // Celestial Greatsword: emerald-jade & cyan sword-qi energy sparks
		rig.mountAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 0.45},
			Shape:         particles.Box(0.50, 0.14, 1.90),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.055,
			Blend:         particles.BlendAdditive,
			Rate:          36,
			MaxParticles:  120,
			LifetimeMin:   450 * time.Millisecond,
			LifetimeMax:   880 * time.Millisecond,
			SpeedMin:      0.55,
			SpeedMax:      1.65,
			Spread:        0.9,
			Drag:          1.2,
			Turbulence:    particles.Turbulence3D{Strength: 0.85, Scale: 1.3, Speed: 1.5, Seed: ps.allocSeed()},
			SizeMin:       0.06,
			SizeMax:       0.14,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.9}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xd1fae5, 0.95)},
				{T: 0.40, Color: core.RGBA(0x34d399, 0.82)},
				{T: 0.75, Color: core.RGBA(0x38bdf8, 0.50)},
				{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
			},
			Seed: ps.allocSeed(),
		})

	case 5: // Astral Phoenix: blazing solar-gold & scarlet fire embers trailing wings and tail
		rig.mountAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 0.8},
			Shape:        particles.Box(2.2, 0.35, 1.8),
			Blend:        particles.BlendAdditive,
			Rate:         44,
			MaxParticles: 140,
			LifetimeMin:  650 * time.Millisecond,
			LifetimeMax:  1300 * time.Millisecond,
			SpeedMin:     0.45,
			SpeedMax:     1.35,
			Spread:       1.0,
			Drag:         0.9,
			Gravity:      math3d.Vec3{Y: 0.55},
			Turbulence:   particles.Turbulence3D{Strength: 1.25, Scale: 1.0, Speed: 1.6, Seed: ps.allocSeed()},
			SizeMin:      0.07,
			SizeMax:      0.17,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.85}, {T: 0.3, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef08a, 0.95)},
				{T: 0.40, Color: core.RGBA(0xfb923c, 0.85)},
				{T: 0.78, Color: core.RGBA(0xef4444, 0.55)},
				{T: 1.0, Color: core.RGBA(0xdc2626, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
	}
}

func (ps *particleSystem3D) pickPrimaryBuffAura(buffs []protocol.BuffView) uint8 {
	// Prioritize dramatic combat/debuff auras first, then elixirs/shields/heals.
	priority := []uint8{
		protocol.BuffAbyssalCurse,
		protocol.BuffSolarBurn,
		protocol.BuffCelestialBastion,
		protocol.BuffArcaneSurge,
		protocol.BuffTauntResolve,
		protocol.BuffAegisShield,
		protocol.BuffSanctuaryWard,
		protocol.BuffElixirFury,
		protocol.BuffElixirAegis,
		protocol.BuffSanctuaryHoT,
		protocol.BuffFeastStarlight,
		protocol.BuffSanctuaryBlessing,
	}
	for _, want := range priority {
		for _, bf := range buffs {
			if bf.Kind == want {
				return want
			}
		}
	}
	return 0
}

func (ps *particleSystem3D) configureBuffAura(rig *peerParticleRig, kind uint8) {
	rig.buffKind = kind
	rig.buffAdd = nil
	rig.buffAlpha = nil
	if kind == 0 {
		return
	}
	if kind == protocol.BuffAbyssalCurse {
		rig.buffAlpha = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(0.55),
			Blend:         particles.BlendAlpha,
			Rate:          18,
			MaxParticles:  48,
			LifetimeMin:   750 * time.Millisecond,
			LifetimeMax:   1250 * time.Millisecond,
			SpeedMin:      0.65,
			SpeedMax:      1.35,
			Spread:        0.4,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.2}, {T: 1, Value: 1.0}},
			SizeMin:       0.16,
			SizeMax:       0.30,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.4, Value: 1.0}, {T: 1, Value: 0.1}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0x9333ea, 0.0)},
				{T: 0.3, Color: core.RGBA(0x7e22ce, 0.62)},
				{T: 1.0, Color: core.RGBA(0x3b0764, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		return
	}
	var c0, c1 uint32
	switch kind {
	case protocol.BuffSolarBurn, protocol.BuffElixirFury, protocol.BuffCelestialBastion:
		c0, c1 = 0xfef08a, 0xef4444
	case protocol.BuffTauntResolve:
		c0, c1 = 0xfde68a, 0xf97316
	case protocol.BuffArcaneSurge:
		c0, c1 = 0xf5d0fe, 0x9333ea
	case protocol.BuffSanctuaryHoT, protocol.BuffFeastStarlight:
		c0, c1 = 0xd1fae5, 0x22c55e
	case protocol.BuffSanctuaryBlessing, protocol.BuffSanctuaryWard:
		c0, c1 = 0xfef9c3, 0xeab308
	default: // Aegis Shield / Elixir Aegis
		c0, c1 = 0xe0f2fe, 0x38bdf8
	}
	rig.buffAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.55),
		Blend:         particles.BlendAdditive,
		Rate:          16,
		MaxParticles:  48,
		LifetimeMin:   800 * time.Millisecond,
		LifetimeMax:   1350 * time.Millisecond,
		SpeedMin:      0.65,
		SpeedMax:      1.35,
		Spread:        0.35,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.0}, {T: 1, Value: 0.8}},
		SizeMin:       0.06,
		SizeMax:       0.13,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(c0, 0.0)},
			{T: 0.25, Color: core.RGBA(c0, 0.88)},
			{T: 0.75, Color: core.RGBA(c1, 0.58)},
			{T: 1.0, Color: core.RGBA(c1, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
}

func (ps *particleSystem3D) addOneShot(em *particles.Emitter3D, additive bool, burstCount int) {
	if em == nil {
		return
	}
	// Accessibility particle intensity (accessibility.go) scales every one-shot burst; 0 drops them.
	k := activeRenderSettings().ParticleIntensity
	if k <= 0 {
		return
	}
	burstCount = scaledBurstCount(burstCount, k)
	if burstCount > 0 {
		em.Burst(burstCount)
	}
	if len(ps.oneShots) >= maxOneShotEmitters {
		ps.oneShots = ps.oneShots[1:]
	}
	ps.oneShots = append(ps.oneShots, oneShotEmitter{em: em, additive: additive})
}

// SpawnMountBurst triggers a crisp radial magic ring burst on summon or dismount.
func (ps *particleSystem3D) SpawnMountBurst(pos math3d.Vec3, mountID uint8) {
	var c0, c1 uint32
	switch mountID {
	case 2:
		c0, c1 = 0xffffff, 0x38bdf8
	case 3:
		c0, c1 = 0xfef08a, 0xa855f7
	case 4:
		c0, c1 = 0xd1fae5, 0x10b981
	case 5:
		c0, c1 = 0xfef08a, 0xf97316
	default:
		c0, c1 = 0xfef3c7, 0x38bdf8
	}
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     pos.Add(math3d.Vec3{Y: 0.75}),
		Direction:    math3d.Vec3{Y: 0.6},
		Shape:        particles.Ring3D(0.75),
		Blend:        particles.BlendAdditive,
		MaxParticles: 48,
		LifetimeMin:  450 * time.Millisecond,
		LifetimeMax:  850 * time.Millisecond,
		SpeedMin:     1.8,
		SpeedMax:     3.6,
		Spread:       1.4,
		Drag:         2.4,
		Gravity:      math3d.Vec3{Y: 0.6},
		SizeMin:      0.09,
		SizeMax:      0.20,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(c0, 0.95)},
			{T: 0.55, Color: core.RGBA(c1, 0.72)},
			{T: 1.0, Color: core.RGBA(c1, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 38)
}

// SpawnLevelUpPos spawns a triumphant rising golden sparkle pillar at (x, y, z).
func (ps *particleSystem3D) SpawnLevelUpPos(x, y, z float32) {
	ps.SpawnLevelUp(math3d.Vec3{X: x, Y: y, Z: z})
}

// SpawnLevelUp spawns a triumphant rising golden sparkle pillar around the hero.
func (ps *particleSystem3D) SpawnLevelUp(pos math3d.Vec3) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos.Add(math3d.Vec3{Y: 0.25}),
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.95),
		Blend:         particles.BlendAdditive,
		MaxParticles:  72,
		LifetimeMin:   950 * time.Millisecond,
		LifetimeMax:   1650 * time.Millisecond,
		SpeedMin:      2.2,
		SpeedMax:      4.6,
		Spread:        0.38,
		Drag:          1.1,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 3.2}, {T: 1, Value: 0.8}},
		SizeMin:       0.10,
		SizeMax:       0.22,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.7}, {T: 0.3, Value: 1.1}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
			{T: 0.4, Color: core.RGBA(0xfef08a, 0.88)},
			{T: 0.8, Color: core.RGBA(0xf59e0b, 0.55)},
			{T: 1.0, Color: core.RGBA(0xf59e0b, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 64)
}

func combatLabelParticleColors(label string) (uint32, uint32) {
	s := strings.ToLower(label)
	switch {
	case strings.Contains(s, "ember"), strings.Contains(s, "fire"), strings.Contains(s, "solar"), strings.Contains(s, "flame"), strings.Contains(s, "burn"), strings.Contains(s, "steamburst"), strings.Contains(s, "flashfire"):
		return 0xfef08a, 0xef4444
	case strings.Contains(s, "frost"), strings.Contains(s, "ice"), strings.Contains(s, "glacial"), strings.Contains(s, "tide"):
		return 0xffffff, 0x38bdf8
	case strings.Contains(s, "storm"), strings.Contains(s, "brittlecharge"), strings.Contains(s, "arcane"), strings.Contains(s, "void"), strings.Contains(s, "abyss"), strings.Contains(s, "star"), strings.Contains(s, "astral"):
		return 0xf5d0fe, 0xa855f7
	case strings.Contains(s, "wind"), strings.Contains(s, "gale"), strings.Contains(s, "galespread"):
		return 0xd1fae5, 0x34d399
	default:
		return 0xfef3c7, 0xf59e0b
	}
}

// SpawnCombatEvent spawns real physics-simulated 3D impact, reaction, burst, heal,
// and loot particle fountains directly from authoritative server CombatEvents.
func (ps *particleSystem3D) SpawnCombatEvent(ev protocol.CombatEvent) {
	target := math3d.Vec3{X: ev.ToX, Y: 1.25, Z: ev.ToZ}
	c0, c1 := combatLabelParticleColors(ev.Label)
	// Player skills and elemental reactions play their own effect from vfx_table.go; the muzzle flash takes the skill's colors.
	def, _, hasDef := vfxForEvent(ev)
	if hasDef {
		c0, c1 = def.Core, def.Edge
	}

	// Caster muzzle flash for ranged / burst attacks so spells visually launch from the caster too.
	if ev.Kind == protocol.EventCastHit || ev.Kind == protocol.EventCritHit || ev.Kind == protocol.EventSkillBurst {
		dx := ev.ToX - ev.FromX
		dz := ev.ToZ - ev.FromZ
		if dx*dx+dz*dz > 2.25 {
			muzzle := particles.NewEmitter3D(particles.Emitter3DConfig{
				Position:      math3d.Vec3{X: ev.FromX, Y: 1.32, Z: ev.FromZ},
				Direction:     math3d.Vec3{X: dx, Y: 0.35, Z: dz},
				Shape:         particles.Sphere(0.22),
				Billboard:     particles.BillboardStretched,
				StretchFactor: 0.055,
				Blend:         particles.BlendAdditive,
				MaxParticles:  18,
				LifetimeMin:   180 * time.Millisecond,
				LifetimeMax:   340 * time.Millisecond,
				SpeedMin:      2.2,
				SpeedMax:      5.2,
				Spread:        0.65,
				Drag:          2.6,
				SizeMin:       0.07,
				SizeMax:       0.14,
				SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xffffff, 0.92)},
					{T: 0.5, Color: core.RGBA(c0, 0.78)},
					{T: 1.0, Color: core.RGBA(c1, 0.0)},
				},
				Seed: ps.allocSeed(),
			})
			ps.addOneShot(muzzle, true, 14)
		}
	}

	if hasDef {
		crit := ev.Kind == protocol.EventCritHit || ev.Kind == protocol.EventCritHeal
		cfg := vfxEmitterConfig(def, ev, crit, ps.allocSeed())
		ps.addOneShot(particles.NewEmitter3D(cfg), true, cfg.MaxParticles-8)
		return
	}

	switch ev.Kind {
	case protocol.EventCastHit:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      target,
			Direction:     math3d.Vec3{Y: 0.5},
			Shape:         particles.Sphere(0.32),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.055,
			Blend:         particles.BlendAdditive,
			MaxParticles:  36,
			LifetimeMin:   280 * time.Millisecond,
			LifetimeMax:   520 * time.Millisecond,
			SpeedMin:      2.6,
			SpeedMax:      6.2,
			Spread:        math.Pi,
			Drag:          2.8,
			Gravity:       math3d.Vec3{Y: -4.2},
			SizeMin:       0.08,
			SizeMax:       0.16,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(c0, 0.95)},
				{T: 0.5, Color: core.RGBA(c1, 0.78)},
				{T: 1.0, Color: core.RGBA(c1, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 26)

	case protocol.EventCritHit, protocol.EventReaction:
		if ev.Kind == protocol.EventReaction {
			c0, c1 = 0xf5d0fe, 0x38bdf8
		}
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      target,
			Direction:     math3d.Vec3{Y: 0.8},
			Shape:         particles.Sphere(0.45),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.065,
			Blend:         particles.BlendAdditive,
			MaxParticles:  56,
			LifetimeMin:   380 * time.Millisecond,
			LifetimeMax:   740 * time.Millisecond,
			SpeedMin:      3.5,
			SpeedMax:      8.2,
			Spread:        math.Pi,
			Drag:          2.5,
			Gravity:       math3d.Vec3{Y: -3.6},
			SizeMin:       0.15,
			SizeMax:       0.32,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.2}, {T: 1, Value: 0.08}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.98)},
				{T: 0.35, Color: core.RGBA(c0, 0.92)},
				{T: 0.75, Color: core.RGBA(c1, 0.72)},
				{T: 1.0, Color: core.RGBA(c1, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 52)

	case protocol.EventSkillBurst, protocol.EventPhaseChange, protocol.EventInterrupt:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: ev.ToX, Y: 0.85, Z: ev.ToZ},
			Direction:     math3d.Vec3{Y: 0.9},
			Shape:         particles.Ring3D(1.55),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.07,
			Blend:         particles.BlendAdditive,
			MaxParticles:  104,
			LifetimeMin:   650 * time.Millisecond,
			LifetimeMax:   1250 * time.Millisecond,
			SpeedMin:      3.8,
			SpeedMax:      9.4,
			Spread:        1.35,
			Drag:          1.9,
			Gravity:       math3d.Vec3{Y: -2.0},
			SizeMin:       0.16,
			SizeMax:       0.38,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.25}, {T: 1, Value: 0.08}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.98)},
				{T: 0.32, Color: core.RGBA(0xfef08a, 0.95)},
				{T: 0.70, Color: core.RGBA(0xc084fc, 0.76)},
				{T: 1.0, Color: core.RGBA(0x7c3aed, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 96)

	case protocol.EventHeal, protocol.EventDispel, protocol.EventCritHeal:
		count := 34
		c0, c1 := uint32(0xfef9c3), uint32(0x4ade80)
		if ev.Kind == protocol.EventCritHeal {
			count = 52
			c0, c1 = 0xffffff, 0x22c55e
		}
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: ev.ToX, Y: 0.35, Z: ev.ToZ},
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(0.75),
			Blend:         particles.BlendAdditive,
			MaxParticles:  count + 8,
			LifetimeMin:   750 * time.Millisecond,
			LifetimeMax:   1350 * time.Millisecond,
			SpeedMin:      1.4,
			SpeedMax:      2.8,
			Spread:        0.35,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 3.0}, {T: 1, Value: 1.2}},
			SizeMin:       0.08,
			SizeMax:       0.18,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.3, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(c0, 0.95)},
				{T: 0.45, Color: core.RGBA(c1, 0.85)},
				{T: 1.0, Color: core.RGBA(0x10b981, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, count)

	case protocol.EventAbsorb:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: ev.ToX, Y: 1.1, Z: ev.ToZ},
			Direction:     math3d.Vec3{Y: 0.4},
			Shape:         particles.Ring3D(0.85),
			Blend:         particles.BlendAdditive,
			MaxParticles:  28,
			LifetimeMin:   350 * time.Millisecond,
			LifetimeMax:   650 * time.Millisecond,
			SpeedMin:      1.4,
			SpeedMax:      3.2,
			Spread:        1.1,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.8}, {T: 1, Value: 0.8}},
			SizeMin:       0.08,
			SizeMax:       0.16,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.9}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
				{T: 0.45, Color: core.RGBA(0x7dd3fc, 0.85)},
				{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 22)

	case protocol.EventDodge:
		ps.SpawnDashBurst(math3d.Vec3{X: ev.ToX, Y: 0.1, Z: ev.ToZ}, 0)

	case protocol.EventDoTTick:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:     math3d.Vec3{X: ev.ToX, Y: 1.2, Z: ev.ToZ},
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Sphere(0.42),
			Blend:        particles.BlendAdditive,
			MaxParticles: 14,
			LifetimeMin:  350 * time.Millisecond,
			LifetimeMax:  650 * time.Millisecond,
			SpeedMin:     0.8,
			SpeedMax:     1.8,
			Spread:       0.9,
			SizeMin:      0.07,
			SizeMax:      0.14,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.9}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef08a, 0.92)},
				{T: 0.5, Color: core.RGBA(0xf97316, 0.78)},
				{T: 1.0, Color: core.RGBA(0xef4444, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 10)

	case protocol.EventHoTTick:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:     math3d.Vec3{X: ev.ToX, Y: 0.7, Z: ev.ToZ},
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Ring3D(0.55),
			Blend:        particles.BlendAdditive,
			MaxParticles: 14,
			LifetimeMin:  450 * time.Millisecond,
			LifetimeMax:  800 * time.Millisecond,
			SpeedMin:     0.9,
			SpeedMax:     1.8,
			Spread:       0.45,
			SizeMin:      0.06,
			SizeMax:      0.13,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.7}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xd1fae5, 0.92)},
				{T: 1.0, Color: core.RGBA(0x10b981, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 10)

	case protocol.EventTaunt:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:     math3d.Vec3{X: ev.FromX, Y: 0.95, Z: ev.FromZ},
			Direction:    math3d.Vec3{Y: 0.2},
			Shape:        particles.Ring3D(0.95),
			Blend:        particles.BlendAdditive,
			MaxParticles: 40,
			LifetimeMin:  450 * time.Millisecond,
			LifetimeMax:  780 * time.Millisecond,
			SpeedMin:     2.8,
			SpeedMax:     5.5,
			Spread:       1.4,
			Drag:         2.5,
			SizeMin:      0.10,
			SizeMax:      0.20,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.1}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef08a, 0.95)},
				{T: 0.5, Color: core.RGBA(0x38bdf8, 0.78)},
				{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 36)

	case protocol.EventStackResolve:
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: ev.ToX, Y: 0.45, Z: ev.ToZ},
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(2.2),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.065,
			Blend:         particles.BlendAdditive,
			MaxParticles:  80,
			LifetimeMin:   550 * time.Millisecond,
			LifetimeMax:   1050 * time.Millisecond,
			SpeedMin:      2.8,
			SpeedMax:      7.2,
			Spread:        0.85,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 3.4}, {T: 1, Value: 0.8}},
			Drag:          1.8,
			SizeMin:       0.13,
			SizeMax:       0.28,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.1}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.98)},
				{T: 0.35, Color: core.RGBA(0xfef08a, 0.92)},
				{T: 0.72, Color: core.RGBA(0x38bdf8, 0.75)},
				{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 72)

	case protocol.EventLootDrop:
		ps.SpawnLevelUp(math3d.Vec3{X: ev.ToX, Y: 0.15, Z: ev.ToZ})
	}
}

// UpdatePeer synchronizes a player's mount, sprint/glide, and buff emitters with
// live world state and triggers an instant summon/dismount burst on mount toggles.
func (ps *particleSystem3D) UpdatePeer(
	peer netplay.PeerID,
	pos math3d.Vec3,
	groundY float32,
	yaw, speed float32,
	flags uint8,
	mountID uint8,
	buffs []protocol.BuffView,
) {
	rig := ps.ensurePeer(peer)
	if rig.prevMountInit && rig.mountID != mountID {
		burstID := mountID
		if burstID == 0 {
			burstID = rig.mountID
		}
		ps.SpawnMountBurst(pos, burstID)
	}
	if !rig.prevMountInit || rig.mountID != mountID {
		ps.configureMountEmitters(rig, mountID)
		rig.prevMountInit = true
	}

	backX := -float32(math.Sin(float64(yaw)))
	backZ := -float32(math.Cos(float64(yaw)))

	// 1. Mount-specific emitters
	if mountID > 0 {
		if rig.mountAlpha != nil {
			switch mountID {
			case 1: // Steed hoof dust only while moving on ground
				rig.mountAlpha.Position = math3d.Vec3{X: pos.X + backX*0.25, Y: groundY + 0.14, Z: pos.Z + backZ*0.25}
				rig.mountAlpha.Direction = math3d.Vec3{X: backX * 0.7, Y: 0.65, Z: backZ * 0.7}
				if speed > 1.2 && pos.Y <= groundY+0.30 {
					rig.mountAlpha.Rate = 10 + min(float32(34), speed*3.0)
				} else {
					rig.mountAlpha.Rate = 0
				}
			case 2: // Frost wolf glacial mist (idle low mist + dense sprint frost trail)
				rig.mountAlpha.Position = math3d.Vec3{X: pos.X + backX*0.20, Y: groundY + 0.30, Z: pos.Z + backZ*0.20}
				rig.mountAlpha.Direction = math3d.Vec3{X: backX * 0.6, Y: 0.55, Z: backZ * 0.6}
				rig.mountAlpha.Rate = 10 + min(float32(28), speed*2.6)
			}
		}
		if rig.mountAdd != nil {
			switch mountID {
			case 1: // Steed wind-speed streaks at fast gallop
				rig.mountAdd.Position = math3d.Vec3{X: pos.X + backX*0.35, Y: pos.Y + 0.65, Z: pos.Z + backZ*0.35}
				rig.mountAdd.Direction = math3d.Vec3{X: backX, Y: 0.25, Z: backZ}
				if speed > 3.5 {
					rig.mountAdd.Rate = min(float32(28), (speed-3.0)*4.2)
				} else {
					rig.mountAdd.Rate = 0
				}
			case 2: // Frost wolf sparkling ice crystals
				rig.mountAdd.Position = math3d.Vec3{X: pos.X + backX*0.15, Y: pos.Y + 0.58, Z: pos.Z + backZ*0.15}
				rig.mountAdd.Direction = math3d.Vec3{X: backX * 0.4, Y: 0.85, Z: backZ * 0.4}
				rig.mountAdd.Rate = 14 + min(float32(32), speed*2.8)
			case 3: // Starlight broom comet sparkles trailing behind bristles
				rig.mountAdd.Position = math3d.Vec3{X: pos.X + backX*0.85, Y: pos.Y + 0.82, Z: pos.Z + backZ*0.85}
				rig.mountAdd.Direction = math3d.Vec3{X: backX * 0.9, Y: 0.22, Z: backZ * 0.9}
				rig.mountAdd.Rate = 22 + min(float32(42), speed*3.6)
			case 4: // Celestial greatsword sword-qi sparks along blade
				rig.mountAdd.Position = math3d.Vec3{X: pos.X + backX*0.20, Y: pos.Y + 0.52, Z: pos.Z + backZ*0.20}
				rig.mountAdd.Direction = math3d.Vec3{X: backX * 0.85, Y: 0.35, Z: backZ * 0.85}
				rig.mountAdd.Rate = 24 + min(float32(46), speed*3.8)
			case 5: // Astral phoenix blazing embers from wings & tail
				rig.mountAdd.Position = math3d.Vec3{X: pos.X + backX*0.35, Y: pos.Y + 1.05, Z: pos.Z + backZ*0.35}
				rig.mountAdd.Direction = math3d.Vec3{X: backX * 0.7, Y: 0.65, Z: backZ * 0.7}
				rig.mountAdd.Rate = 28 + min(float32(52), speed*4.2)
			}
		}
		rig.locoAlpha.Rate = 0
	} else {
		// 2. On-foot sprint dust or gliding shimmer
		rig.locoAlpha.Position = math3d.Vec3{X: pos.X + backX*0.18, Y: groundY + 0.10, Z: pos.Z + backZ*0.18}
		rig.locoAlpha.Direction = math3d.Vec3{X: backX * 0.6, Y: 0.7, Z: backZ * 0.6}
		if flags&protocol.PlayerFlagGliding != 0 {
			rig.locoAlpha.Position.Y = pos.Y + 0.85
			rig.locoAlpha.Rate = 18
		} else if speed > 3.6 && pos.Y <= groundY+0.25 {
			rig.locoAlpha.Rate = min(float32(22), (speed-3.2)*5.0)
		} else {
			rig.locoAlpha.Rate = 0
		}
	}

	// 3. Dash wind-burst & continuous speed-lines, jump takeoff & landing dust, downed & revive effects.
	isDashing := flags&protocol.PlayerFlagDashing != 0
	wasDashing := rig.prevFlags&protocol.PlayerFlagDashing != 0
	if rig.prevBuffInit && isDashing && !wasDashing {
		ps.SpawnDashBurst(pos, yaw)
	}
	if rig.dashAdd != nil {
		rig.dashAdd.Position = math3d.Vec3{X: pos.X + backX*0.25, Y: pos.Y + 0.85, Z: pos.Z + backZ*0.25}
		rig.dashAdd.Direction = math3d.Vec3{X: backX, Y: 0.15, Z: backZ}
		if isDashing {
			rig.dashAdd.Rate = 48
		} else {
			rig.dashAdd.Rate = 0
		}
	}

	isAirborne := (flags&protocol.PlayerFlagAirborne != 0 || pos.Y > groundY+0.28) && mountID < 3
	if rig.prevBuffInit {
		if isAirborne && !rig.prevAirborne {
			ps.SpawnJumpDust(math3d.Vec3{X: pos.X, Y: groundY, Z: pos.Z})
			rig.peakAirY = pos.Y
		} else if isAirborne {
			if pos.Y > rig.peakAirY {
				rig.peakAirY = pos.Y
			}
		} else if !isAirborne && rig.prevAirborne {
			drop := rig.peakAirY - groundY
			if drop > 0.35 {
				ps.SpawnLandDust(math3d.Vec3{X: pos.X, Y: groundY, Z: pos.Z}, min(float32(2.2), 0.7+drop*0.35))
			}
			rig.peakAirY = groundY
		}
	}
	rig.prevAirborne = isAirborne

	isDown := flags&protocol.PlayerFlagDown != 0
	wasDown := rig.prevFlags&protocol.PlayerFlagDown != 0
	if rig.prevBuffInit && !isDown && wasDown {
		ps.SpawnReviveBurst(pos)
	}
	if rig.downAlpha != nil {
		rig.downAlpha.Position = math3d.Vec3{X: pos.X, Y: pos.Y + 0.25, Z: pos.Z}
		if isDown {
			rig.downAlpha.Rate = 12
		} else {
			rig.downAlpha.Rate = 0
		}
	}
	rig.prevFlags = flags

	// 4. Active Buff / Debuff aura emitter + instant activation chime burst
	wantBuff := ps.pickPrimaryBuffAura(buffs)
	if wantBuff != rig.buffKind {
		if rig.prevBuffInit && wantBuff != 0 {
			ps.SpawnBuffActivateBurst(pos, wantBuff)
		}
		ps.configureBuffAura(rig, wantBuff)
	}
	rig.prevBuffInit = true
	auraPos := math3d.Vec3{X: pos.X, Y: pos.Y + 0.25, Z: pos.Z}
	if mountID > 0 {
		auraPos.Y += 0.55
	}
	if rig.buffAdd != nil {
		rig.buffAdd.Position = auraPos
	}
	if rig.buffAlpha != nil {
		rig.buffAlpha.Position = auraPos
	}
}

// StepAndUpload advances all emitters, packs live billboard instances into the
// additive and alpha scratch buffers, and uploads them to GPU vertex buffers.
func (ps *particleSystem3D) StepAndUpload(
	dev *gpu.Device,
	dt time.Duration,
	zone, wing uint8,
	focus math3d.Vec3,
	camRight, camUp math3d.Vec3,
	vfxOff bool,
) {
	ps.addCount = 0
	ps.alphaCount = 0
	if vfxOff {
		return
	}
	if dt <= 0 {
		dt = time.Second / 60
	}
	if dt > 80*time.Millisecond {
		dt = 80 * time.Millisecond
	}

	// Clear stale particles on zone transition so Hub embers don't float inside Dungeon.
	if ps.hasZone && ps.lastZone != zone {
		ps.oneShots = ps.oneShots[:0]
		clear(ps.monsterSlots)
		for _, rig := range ps.peers {
			for _, em := range []*particles.Emitter3D{rig.mountAdd, rig.mountAlpha, rig.locoAlpha, rig.dashAdd, rig.downAlpha, rig.buffAdd, rig.buffAlpha, rig.weaponAdd, rig.weaponAlpha, rig.offhandAdd} {
				if em != nil {
					em.Clear()
				}
			}
		}
	}
	ps.lastZone = zone
	ps.hasZone = true

	ps.addScratch = ps.addScratch[:0]
	ps.alphaScratch = ps.alphaScratch[:0]

	pack := func(em *particles.Emitter3D, additive bool) {
		if em == nil {
			return
		}
		em.Step(dt)
		if em.Count() == 0 {
			return
		}
		if additive {
			if len(ps.addScratch)/particles.ParticleInstanceStride+em.Count() <= maxAdditiveParticles {
				ps.addScratch = em.AppendInstances(ps.addScratch, camRight, camUp)
			}
		} else {
			if len(ps.alphaScratch)/particles.ParticleInstanceStride+em.Count() <= maxAlphaParticles {
				ps.alphaScratch = em.AppendInstances(ps.alphaScratch, camRight, camUp)
			}
		}
	}

	// 1. Peer mount, locomotion, dash, downed, buff, weapon, and magic offhand emitters
	for _, rig := range ps.peers {
		pack(rig.mountAlpha, false)
		pack(rig.locoAlpha, false)
		pack(rig.downAlpha, false)
		pack(rig.buffAlpha, false)
		pack(rig.weaponAlpha, false)
		pack(rig.mountAdd, true)
		pack(rig.dashAdd, true)
		pack(rig.buffAdd, true)
		pack(rig.weaponAdd, true)
		pack(rig.offhandAdd, true)
	}

	// 2. One-shot combat, summon, heal, potion, teleport, loot, and celebration bursts (auto-pruned)
	kept := ps.oneShots[:0]
	for _, os := range ps.oneShots {
		pack(os.em, os.additive)
		if os.em.Count() > 0 {
			kept = append(kept, os)
		}
	}
	ps.oneShots = kept

	// 3. Live open-world monster & dungeon add auras
	for _, slot := range ps.monsterSlots {
		if slot.em != nil {
			pack(slot.em, true)
		}
	}

	// 4. Camera-following biome & weather atmosphere emitters
	if ps.atmoAdd != nil {
		ps.atmoAdd.Position = math3d.Vec3{X: focus.X, Y: focus.Y + 2.4, Z: focus.Z}
		pack(ps.atmoAdd, true)
	}
	if ps.atmoAlpha != nil {
		ps.atmoAlpha.Position = math3d.Vec3{X: focus.X, Y: focus.Y + 1.8, Z: focus.Z}
		pack(ps.atmoAlpha, false)
	}

	inView := func(pos math3d.Vec3, distSq, radius float32) bool {
		if ps.cullFrustum == nil || distSq <= 20*20 {
			return true
		}
		return ps.cullFrustum.intersectsSphere(pos.X, pos.Y+1.5, pos.Z, radius)
	}

	// 5. Zone-specific world ambient, landmarks, Boss & Telegraph emitters
	if ps.ambientReady {
		if zone == protocol.ZoneHub {
			if fDistSq := focus.X*focus.X + focus.Z*focus.Z; fDistSq < 75*75 && inView(math3d.Vec3{Y: 2.0}, fDistSq, 8.0) {
				pack(ps.hubFountainMist, false)
				pack(ps.hubFountainSpark, true)
			}
			for _, pe := range ps.hubPortals {
				if pe == nil {
					continue
				}
				dx, dz := pe.Position.X-focus.X, pe.Position.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < 85*85 && inView(pe.Position, d2, 6.0) {
					pack(pe, true)
				}
			}
			for _, te := range ps.hubTorches {
				dx, dz := te.Position.X-focus.X, te.Position.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < 65*65 && inView(te.Position, d2, 3.5) {
					pack(te, true)
				}
			}
			for _, se := range ps.hubSakura {
				dx, dz := se.Position.X-focus.X, se.Position.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < 65*65 && inView(se.Position, d2, 6.5) {
					pack(se, false)
				}
			}
			for _, le := range ps.hubLanterns {
				dx, dz := le.Position.X-focus.X, le.Position.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < 55*55 && inView(le.Position, d2, 3.0) {
					pack(le, true)
				}
			}
			for _, ce := range ps.hubFrostCrystals {
				dx, dz := ce.Position.X-focus.X, ce.Position.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < 85*85 && inView(ce.Position, d2, 5.0) {
					pack(ce, true)
				}
			}
			for _, fixed := range [3]*particles.Emitter3D{ps.hubForgeEmbers, ps.hubQuestCrystal, ps.hubRuinsRelic} {
				if fixed == nil {
					continue
				}
				dx, dz := fixed.Position.X-focus.X, fixed.Position.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < 65*65 && inView(fixed.Position, d2, 4.0) {
					pack(fixed, true)
				}
			}
			for _, wc := range ps.hubWindCurrents {
				dx, dz := wc.pos.X-focus.X, wc.pos.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < wc.maxDist2 && inView(wc.pos, d2, 12.0) {
					pack(wc.em, wc.additive)
				}
			}
			for i, wp := range ps.hubWaypoints {
				if ps.waypointMask&(1<<uint(i)) == 0 {
					continue
				}
				dx, dz := wp.pos.X-focus.X, wp.pos.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < wp.maxDist2 && inView(wp.pos, d2, 5.0) {
					pack(wp.em, wp.additive)
				}
			}
			for i, oc := range ps.hubSkyseeds {
				if ps.skyseedMask&(1<<uint(i)) != 0 {
					continue
				}
				dx, dz := oc.pos.X-focus.X, oc.pos.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < oc.maxDist2 && inView(oc.pos, d2, 4.0) {
					pack(oc.em, oc.additive)
				}
			}
			for i, ch := range ps.hubChests {
				if ps.chestMask&(1<<uint(i)) != 0 {
					continue
				}
				dx, dz := ch.pos.X-focus.X, ch.pos.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < ch.maxDist2 && inView(ch.pos, d2, 4.0) {
					pack(ch.em, ch.additive)
				}
			}
			for i, gn := range ps.hubGatherNodes {
				if ps.gatherMask&(1<<uint(i)) != 0 {
					continue
				}
				dx, dz := gn.pos.X-focus.X, gn.pos.Z-focus.Z
				if d2 := dx*dx + dz*dz; d2 < gn.maxDist2 && inView(gn.pos, d2, 4.0) {
					pack(gn.em, gn.additive)
				}
			}
		} else {
			if ps.dungeonAmbWing != wing {
				ps.configureDungeonAmbient(wing)
			}
			if ps.dungeonAmbAdd != nil {
				ps.dungeonAmbAdd.Position = math3d.Vec3{X: focus.X, Y: focus.Y + 2.8, Z: focus.Z}
				pack(ps.dungeonAmbAdd, true)
			}
			if ps.dungeonAmbAlpha != nil {
				ps.dungeonAmbAlpha.Position = math3d.Vec3{X: focus.X, Y: focus.Y + 1.0, Z: focus.Z}
				pack(ps.dungeonAmbAlpha, false)
			}
			if ps.bossActive {
				pack(ps.bossAmbient, true)
				pack(ps.bossCast, true)
				pack(ps.bossShield, true)
				pack(ps.bossExposed, true)
			}
			if ps.telegraphActive {
				pack(ps.telegraphEm, true)
			}
		}
	}

	ps.addCount = uint32(len(ps.addScratch) / particles.ParticleInstanceStride)
	ps.alphaCount = uint32(len(ps.alphaScratch) / particles.ParticleInstanceStride)

	if dev != nil {
		if ps.addCount > 0 && ps.addInstBuf != nil {
			dev.WriteBuffer(ps.addInstBuf, 0, ps.addScratch)
		}
		if ps.alphaCount > 0 && ps.alphaInstBuf != nil {
			dev.WriteBuffer(ps.alphaInstBuf, 0, ps.alphaScratch)
		}
	}
}

func (ps *particleSystem3D) DrawAlpha(pass *gpu.RenderPass, camGroup *gpu.BindGroup) {
	if ps == nil || ps.alphaCount == 0 || ps.alphaPipe == nil || ps.quadBuf == nil || ps.alphaInstBuf == nil {
		return
	}
	pass.SetPipeline(ps.alphaPipe)
	pass.SetBindGroup(render3d.CameraGroup, camGroup)
	pass.SetVertexBuffer(0, ps.quadBuf, 0)
	pass.SetVertexBuffer(1, ps.alphaInstBuf, 0)
	pass.DrawInstanced(6, ps.alphaCount, 0, 0)
}

func (ps *particleSystem3D) DrawAdditive(pass *gpu.RenderPass, camGroup *gpu.BindGroup) {
	if ps == nil || ps.addCount == 0 || ps.addPipe == nil || ps.quadBuf == nil || ps.addInstBuf == nil {
		return
	}
	pass.SetPipeline(ps.addPipe)
	pass.SetBindGroup(render3d.CameraGroup, camGroup)
	pass.SetVertexBuffer(0, ps.quadBuf, 0)
	pass.SetVertexBuffer(1, ps.addInstBuf, 0)
	pass.DrawInstanced(6, ps.addCount, 0, 0)
}
