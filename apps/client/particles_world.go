package main

import (
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/particles"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// worldLandmarkAnchors carries precomputed scene & heightmap coordinates for
// every open-world landmark emitter so Hub particle placement stays exact.
type worldLandmarkAnchors struct {
	ruinsY        float32
	lanterns      []math3d.Vec3
	frostCrystals []math3d.Vec3
	windCurrentY  []float32
	waypointY     []float32
	skyseedY      []float32
	chestY        []float32
	gatherNodeY   []float32
}

// setupWorldLandmarks populates all open-world interactive & landmark emitters
// (Blacksmith Forge, Quest Sanctuary Crystal, Eastern Ruins Relic, Plaza
// Lanterns, Frostpeak Crystals, Gale Updrafts, Waypoints/Obelisks,
// Collectible Skyseeds, Treasure Chests, and the Character Select pedestal).
func (ps *particleSystem3D) setupWorldLandmarks(a worldLandmarkAnchors) {
	// Blacksmith Forge anvil furnace sparks.
	ps.hubForgeEmbers = particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     math3d.Vec3{X: sim.HubForgeNPCX - 1.4, Y: 1.55, Z: sim.HubForgeNPCZ},
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Sphere(0.32),
		Blend:        particles.BlendAdditive,
		Rate:         14,
		MaxParticles: 36,
		LifetimeMin:  650 * time.Millisecond,
		LifetimeMax:  1300 * time.Millisecond,
		SpeedMin:     0.85,
		SpeedMax:     1.95,
		Spread:       0.65,
		Drag:         0.7,
		Turbulence:   particles.Turbulence3D{Strength: 1.1, Scale: 1.5, Speed: 1.6, Seed: ps.allocSeed()},
		SizeMin:      0.07,
		SizeMax:      0.16,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
			{T: 0.35, Color: core.RGBA(0xfef08a, 0.88)},
			{T: 0.72, Color: core.RGBA(0xf97316, 0.75)},
			{T: 1.0, Color: core.RGBA(0xef4444, 0.0)},
		},
		Seed: ps.allocSeed(),
	})

	// Quest / Sanctuary Crystal emerald-gold aura.
	ps.hubQuestCrystal = particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{X: sim.HubQuestNPCX + 1.35, Y: 1.85, Z: sim.HubQuestNPCZ},
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.55),
		Blend:         particles.BlendAdditive,
		Rate:          10,
		MaxParticles:  28,
		LifetimeMin:   1100 * time.Millisecond,
		LifetimeMax:   1900 * time.Millisecond,
		SpeedMin:      0.30,
		SpeedMax:      0.75,
		Spread:        0.35,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.6}, {T: 1, Value: 0.6}},
		SizeMin:       0.07,
		SizeMax:       0.14,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xfef9c3, 0.0)},
			{T: 0.30, Color: core.RGBA(0x4ade80, 0.85)},
			{T: 1.0, Color: core.RGBA(0x10b981, 0.0)},
		},
		Seed: ps.allocSeed(),
	})

	// Eastern Ruins floating golden relic dust.
	ps.hubRuinsRelic = particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{X: 38.0, Y: a.ruinsY + 2.35, Z: 22.0},
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.85),
		Blend:         particles.BlendAdditive,
		Rate:          12,
		MaxParticles:  32,
		LifetimeMin:   1200 * time.Millisecond,
		LifetimeMax:   2200 * time.Millisecond,
		SpeedMin:      0.35,
		SpeedMax:      0.90,
		Spread:        0.40,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.5}, {T: 1, Value: 0.5}},
		SizeMin:       0.08,
		SizeMax:       0.16,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.4, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xfef08a, 0.0)},
			{T: 0.3, Color: core.RGBA(0xfde047, 0.88)},
			{T: 1.0, Color: core.RGBA(0xf59e0b, 0.0)},
		},
		Seed: ps.allocSeed(),
	})

	// Plaza street lanterns & pier lantern: warm firefly motes orbiting each lamp orb.
	for i, pos := range a.lanterns {
		if i >= 12 {
			break
		}
		ps.hubLanterns = append(ps.hubLanterns, particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      pos,
			Direction:     math3d.Vec3{Y: 0.6},
			Shape:         particles.Sphere(0.32),
			Blend:         particles.BlendAdditive,
			Rate:          4,
			MaxParticles:  12,
			LifetimeMin:   1200 * time.Millisecond,
			LifetimeMax:   2200 * time.Millisecond,
			SpeedMin:      0.12,
			SpeedMax:      0.38,
			Spread:        1.2,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.4}, {T: 1, Value: 0.8}},
			Turbulence:    particles.Turbulence3D{Strength: 0.45, Scale: 1.2, Speed: 0.9, Seed: ps.allocSeed()},
			SizeMin:       0.06,
			SizeMax:       0.13,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.3}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef9c3, 0.0)},
				{T: 0.3, Color: core.RGBA(0xfde047, 0.82)},
				{T: 1.0, Color: core.RGBA(0xf59e0b, 0.0)},
			},
			Seed: ps.allocSeed(),
		}))
	}

	// Frostpeak giant ice crystals: crisp cyan glacial shimmer.
	for i, pos := range a.frostCrystals {
		if i >= 8 {
			break
		}
		ps.hubFrostCrystals = append(ps.hubFrostCrystals, particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:     pos,
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Ring3D(1.4),
			Blend:        particles.BlendAdditive,
			Rate:         8,
			MaxParticles: 24,
			LifetimeMin:  1400 * time.Millisecond,
			LifetimeMax:  2400 * time.Millisecond,
			SpeedMin:     0.25,
			SpeedMax:     0.75,
			Spread:       0.55,
			SizeMin:      0.09,
			SizeMax:      0.18,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.3}, {T: 0.4, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
				{T: 0.3, Color: core.RGBA(0x7dd3fc, 0.80)},
				{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
			},
			Seed: ps.allocSeed(),
		}))
	}

	// Gale Updrafts: soaring emerald-mint stretched airflow ribbons!
	ps.hubWindCurrents = make([]landmarkEmitter, 0, len(world.WindCurrents))
	for i, wc := range world.WindCurrents {
		wy := float32(0)
		if i < len(a.windCurrentY) {
			wy = a.windCurrentY[i]
		}
		liftSpeed := max(float32(3.8), wc.LiftHeight*0.42)
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: wc.X, Y: wy + 0.35, Z: wc.Z},
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(wc.Radius * 0.62),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.095,
			Blend:         particles.BlendAdditive,
			Rate:          22,
			MaxParticles:  56,
			LifetimeMin:   1100 * time.Millisecond,
			LifetimeMax:   1900 * time.Millisecond,
			SpeedMin:      liftSpeed * 0.75,
			SpeedMax:      liftSpeed * 1.25,
			Spread:        0.16,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.6}, {T: 1, Value: 1.4}},
			SizeMin:       0.08,
			SizeMax:       0.17,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.25, Value: 1.0}, {T: 0.85, Value: 0.85}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xd1fae5, 0.0)},
				{T: 0.2, Color: core.RGBA(0x6ee7b7, 0.88)},
				{T: 0.75, Color: core.RGBA(0xe0f2fe, 0.68)},
				{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.hubWindCurrents = append(ps.hubWindCurrents, landmarkEmitter{
			pos: math3d.Vec3{X: wc.X, Y: wy, Z: wc.Z}, maxDist2: 75 * 75, em: em, additive: true,
		})
	}

	// Teleport Waypoints & Aether Obelisks.
	ps.hubWaypoints = make([]landmarkEmitter, 0, len(world.Waypoints))
	for i, wp := range world.Waypoints {
		wy := float32(0)
		if i < len(a.waypointY) {
			wy = a.waypointY[i]
		}
		c0, c1 := uint32(0x7dd3fc), uint32(0x0284c7)
		orbH := float32(2.6)
		rate := float32(10)
		if wp.IsStatue {
			c0, c1 = 0xfef08a, 0x38bdf8
			orbH = 4.2
			rate = 16
		}
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: wp.X, Y: wy + orbH, Z: wp.Z},
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(0.95),
			Blend:         particles.BlendAdditive,
			Rate:          rate,
			MaxParticles:  36,
			LifetimeMin:   1200 * time.Millisecond,
			LifetimeMax:   2100 * time.Millisecond,
			SpeedMin:      0.45,
			SpeedMax:      1.15,
			Spread:        0.35,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.8}, {T: 1, Value: 0.6}},
			SizeMin:       0.08,
			SizeMax:       0.16,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
				{T: 0.25, Color: core.RGBA(c0, 0.88)},
				{T: 0.78, Color: core.RGBA(c1, 0.58)},
				{T: 1.0, Color: core.RGBA(c1, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.hubWaypoints = append(ps.hubWaypoints, landmarkEmitter{
			pos: math3d.Vec3{X: wp.X, Y: wy + orbH, Z: wp.Z}, maxDist2: 90 * 90, em: em, additive: true,
		})
	}

	// 12 Collectible Floating Skyseeds.
	ps.hubSkyseeds = make([]landmarkEmitter, 0, len(world.Skyseeds))
	for i, oc := range world.Skyseeds {
		oy := oc.Y
		if i < len(a.skyseedY) {
			oy += a.skyseedY[i]
		}
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: oc.X, Y: oy, Z: oc.Z},
			Direction:     math3d.Vec3{Y: 0.6},
			Shape:         particles.Ring3D(0.65),
			Blend:         particles.BlendAdditive,
			Rate:          10,
			MaxParticles:  28,
			LifetimeMin:   900 * time.Millisecond,
			LifetimeMax:   1600 * time.Millisecond,
			SpeedMin:      0.30,
			SpeedMax:      0.85,
			Spread:        0.95,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.6}, {T: 1, Value: 1.2}},
			SizeMin:       0.07,
			SizeMax:       0.15,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.90)},
				{T: 0.45, Color: core.RGBA(0x6ee7b7, 0.82)},
				{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.hubSkyseeds = append(ps.hubSkyseeds, landmarkEmitter{
			pos: math3d.Vec3{X: oc.X, Y: oy, Z: oc.Z}, maxDist2: 65 * 65, em: em, additive: true,
		})
	}

	// Overworld Treasure Chests: beckoning golden sparkles on unopened chests.
	ps.hubChests = make([]landmarkEmitter, 0, len(world.Chests))
	for i, ch := range world.Chests {
		cy := float32(0)
		if i < len(a.chestY) {
			cy = a.chestY[i]
		}
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: ch.X, Y: cy + 0.55, Z: ch.Z},
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(0.70),
			Blend:         particles.BlendAdditive,
			Rate:          9,
			MaxParticles:  24,
			LifetimeMin:   950 * time.Millisecond,
			LifetimeMax:   1700 * time.Millisecond,
			SpeedMin:      0.40,
			SpeedMax:      1.05,
			Spread:        0.45,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.6}, {T: 1, Value: 0.5}},
			SizeMin:       0.07,
			SizeMax:       0.15,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
				{T: 0.25, Color: core.RGBA(0xfef08a, 0.92)},
				{T: 0.75, Color: core.RGBA(0xf59e0b, 0.62)},
				{T: 1.0, Color: core.RGBA(0xf59e0b, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.hubChests = append(ps.hubChests, landmarkEmitter{
			pos: math3d.Vec3{X: ch.X, Y: cy + 0.55, Z: ch.Z}, maxDist2: 60 * 60, em: em, additive: true,
		})
	}

	// Overworld Profession Gathering Nodes: color-coded ambient resource sparkles.
	ps.hubGatherNodes = make([]landmarkEmitter, 0, len(world.GatherNodes))
	for i, gn := range world.GatherNodes {
		gy := float32(0)
		if i < len(a.gatherNodeY) {
			gy = a.gatherNodeY[i]
		}
		var midCol, endCol uint32
		switch gn.Kind {
		case world.GatherOre:
			midCol, endCol = 0xfbbf24, 0x38bdf8
		case world.GatherHerb:
			midCol, endCol = 0x4ade80, 0xfde047
		case world.GatherFish:
			midCol, endCol = 0x38bdf8, 0xe0f2fe
		default:
			midCol, endCol = 0xc084fc, 0x38bdf8
		}
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: gn.X, Y: gy + 0.55, Z: gn.Z},
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(0.55),
			Blend:         particles.BlendAdditive,
			Rate:          7,
			MaxParticles:  20,
			LifetimeMin:   850 * time.Millisecond,
			LifetimeMax:   1500 * time.Millisecond,
			SpeedMin:      0.30,
			SpeedMax:      0.85,
			Spread:        0.55,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.4}, {T: 1, Value: 0.4}},
			SizeMin:       0.06,
			SizeMax:       0.12,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
				{T: 0.28, Color: core.RGBA(midCol, 0.88)},
				{T: 0.78, Color: core.RGBA(endCol, 0.58)},
				{T: 1.0, Color: core.RGBA(endCol, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.hubGatherNodes = append(ps.hubGatherNodes, landmarkEmitter{
			pos: math3d.Vec3{X: gn.X, Y: gy + 0.55, Z: gn.Z}, maxDist2: 52 * 52, em: em, additive: true,
		})
	}

	// Character Select / Create glowing rune pedestal emitter.
	ps.pedestalAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{Y: 0.14},
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(1.32),
		Blend:         particles.BlendAdditive,
		Rate:          18,
		MaxParticles:  54,
		LifetimeMin:   1400 * time.Millisecond,
		LifetimeMax:   2500 * time.Millisecond,
		SpeedMin:      0.32,
		SpeedMax:      0.85,
		Spread:        0.22,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.1}, {T: 1, Value: 0.4}},
		SizeMin:       0.06,
		SizeMax:       0.14,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.3}, {T: 0.3, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
			{T: 0.25, Color: core.RGBA(0xfef08a, 0.82)},
			{T: 0.70, Color: core.RGBA(0xc084fc, 0.62)},
			{T: 1.0, Color: core.RGBA(0x7c3aed, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
}

// UpdateWorldMasks syncs live discovery masks and automatically spawns
// celebratory bursts whenever a Waypoint is unlocked, a Skyseed is
// collected, or a Treasure Chest is opened.
func (ps *particleSystem3D) UpdateWorldMasks(waypointMask, skyseedMask, chestMask uint16) {
	if ps.masksInit {
		if diff := waypointMask &^ ps.waypointMask; diff != 0 {
			for i, wp := range ps.hubWaypoints {
				if diff&(1<<uint(i)) != 0 {
					ps.SpawnTeleportWarp(wp.pos)
				}
			}
		}
		if diff := skyseedMask &^ ps.skyseedMask; diff != 0 {
			for i, oc := range ps.hubSkyseeds {
				if diff&(1<<uint(i)) != 0 {
					ps.SpawnSkyseedCollectBurst(oc.pos)
				}
			}
		}
		if diff := chestMask &^ ps.chestMask; diff != 0 {
			for i, ch := range ps.hubChests {
				if diff&(1<<uint(i)) != 0 {
					ps.SpawnChestOpenBurst(ch.pos)
				}
			}
		}
	}
	ps.waypointMask = waypointMask
	ps.skyseedMask = skyseedMask
	ps.chestMask = chestMask
	ps.masksInit = true
}

// UpdateGatherMask syncs live harvested GatherNode mask and spawns harvest
// sparkle bursts whenever a resource node is harvested.
func (ps *particleSystem3D) UpdateGatherMask(gatherMask uint16) {
	if ps.gatherMaskInit {
		if diff := gatherMask &^ ps.gatherMask; diff != 0 {
			for i, gn := range ps.hubGatherNodes {
				if diff&(1<<uint(i)) != 0 {
					ps.SpawnChestOpenBurst(gn.pos)
				}
			}
		}
	}
	ps.gatherMask = gatherMask
	ps.gatherMaskInit = true
}

// UpdatePeerWeaponPose synchronizes signature 3D weapon & magic offhand
// particles directly to the character's animated skeletal hand bone coordinates
// across all 10 weapon models (sword, dagger, frost, astral, staff, wand,
// hammer, axe1h, bow, handbow) and arcane offhands (grimoire, codex, badge).
func (ps *particleSystem3D) UpdatePeerWeaponPose(
	peer netplay.PeerID,
	weaponKind, offhandKind string,
	enhanceLevel, enchantID uint8,
	mid, tip math3d.Vec3,
	radius float32,
	hasWeapon bool,
	offPos math3d.Vec3,
	hasOffhand bool,
) {
	rig := ps.ensurePeer(peer)
	if !hasWeapon {
		weaponKind = ""
	}
	if !hasOffhand {
		offhandKind = ""
	}

	if rig.weaponKind != weaponKind || rig.weaponEnhance != enhanceLevel || rig.weaponEnchant != enchantID {
		rig.weaponKind = weaponKind
		rig.weaponEnhance = enhanceLevel
		rig.weaponEnchant = enchantID
		rig.weaponAdd = nil
		rig.weaponAlpha = nil

		if weaponKind != "" {
			c0, c1 := uint32(0xfef08a), uint32(0x38bdf8)
			rate := float32(16)
			orbit := float32(0)
			stretched := false
			addFrostMist := false
			sizeMin, sizeMax := float32(0.055), float32(0.115)

			switch weaponKind {
			case "sword": // Zenith / Dawn Blade: sky-gold & azure sword-aura sparks
				c0, c1 = 0xfef08a, 0x38bdf8
				rate = 16
			case "dagger": // Gale / Starter Dagger: crisp emerald-mint wind sparks & silver glint
				c0, c1 = 0xd1fae5, 0x10b981
				rate = 15
				sizeMin, sizeMax = 0.045, 0.095
			case "frost": // Frostblade: glacial ice crystals + cold vapor mist
				c0, c1 = 0xffffff, 0x38bdf8
				rate = 22
				addFrostMist = true
			case "astral": // Astral Greatsword: blazing violet-gold starlight & stretched sparks
				c0, c1 = 0xfef08a, 0xa855f7
				rate = 24
				stretched = true
				sizeMin, sizeMax = 0.065, 0.135
			case "staff": // Celestial Staff: orbiting arcane amethyst & cyan motes around crown
				c0, c1 = 0xf5d0fe, 0x38bdf8
				rate = 20
				orbit = 3.2
			case "wand": // Starlight Wand: twinkling rose-gold fairy stardust at wand tip
				c0, c1 = 0xfef08a, 0xf472b6
				rate = 18
				orbit = 2.4
				sizeMin, sizeMax = 0.045, 0.095
			case "hammer": // Paladin Warhammer: solar-gold holy light sparks
				c0, c1 = 0xffffff, 0xf59e0b
				rate = 20
				sizeMin, sizeMax = 0.06, 0.125
			case "axe1h": // Windcleaver Battleaxe: fierce gale-emerald & amber sparks
				c0, c1 = 0xfef08a, 0x34d399
				rate = 18
				stretched = true
			case "bow": // Silverwing Recurve Bow: silver-cyan wind energy along bow limbs
				c0, c1 = 0xffffff, 0x7dd3fc
				rate = 16
				orbit = 1.6
			case "handbow": // Gleam Hand-Crossbow: crisp golden-cyan arcane bolt sparks
				c0, c1 = 0xfef08a, 0x38bdf8
				rate = 16
				sizeMin, sizeMax = 0.045, 0.095
			}
			if enhanceLevel > 0 {
				rate += float32(min(uint8(6), enhanceLevel)) * 2.5
			}
			// Weapon enchantment overrides blade aura tint and intensifies particles.
			switch enchantID {
			case 1: // 炽阳铭文 (Solar Inscription)
				c0, c1 = 0xfef08a, 0xef4444
				rate += 8
				stretched = true
			case 2: // 极寒附魔 (Frostbrand)
				c0, c1 = 0xffffff, 0x38bdf8
				rate += 8
				addFrostMist = true
			case 3: // 星穹裂隙 (Astral Rift)
				c0, c1 = 0xfef08a, 0xa855f7
				rate += 10
				stretched = true
				if orbit < 1.8 {
					orbit = 1.8
				}
			case 4: // 圣辉祝福 (Radiant Blessing)
				c0, c1 = 0xd1fae5, 0x10b981
				rate += 8
				if orbit < 2.2 {
					orbit = 2.2
				}
			}
			bb := particles.BillboardSpherical
			stretch := float32(0)
			if stretched {
				bb = particles.BillboardStretched
				stretch = 0.055
			}
			rig.weaponAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
				Direction:     math3d.Vec3{Y: 1},
				Shape:         particles.Sphere(max(float32(0.08), radius)),
				Billboard:     bb,
				StretchFactor: stretch,
				Blend:         particles.BlendAdditive,
				Rate:          rate,
				MaxParticles:  48,
				LifetimeMin:   420 * time.Millisecond,
				LifetimeMax:   860 * time.Millisecond,
				SpeedMin:      0.22,
				SpeedMax:      0.78,
				Spread:        0.95,
				Drag:          1.2,
				OrbitVelocity: particles.FloatCurve{{T: 0, Value: orbit}, {T: 1, Value: orbit * 0.4}},
				SizeMin:       sizeMin,
				SizeMax:       sizeMax,
				SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.45}, {T: 0.3, Value: 1.05}, {T: 1, Value: 0.0}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
					{T: 0.22, Color: core.RGBA(c0, 0.92)},
					{T: 0.72, Color: core.RGBA(c1, 0.72)},
					{T: 1.0, Color: core.RGBA(c1, 0.0)},
				},
				Seed: ps.allocSeed(),
			})

			if addFrostMist {
				rig.weaponAlpha = particles.NewEmitter3D(particles.Emitter3DConfig{
					Direction:    math3d.Vec3{Y: -0.35},
					Shape:        particles.Sphere(max(float32(0.10), radius)),
					Blend:        particles.BlendAlpha,
					Rate:         12,
					MaxParticles: 28,
					LifetimeMin:  550 * time.Millisecond,
					LifetimeMax:  1050 * time.Millisecond,
					SpeedMin:     0.12,
					SpeedMax:     0.42,
					Spread:       1.1,
					Drag:         1.4,
					SizeMin:      0.12,
					SizeMax:      0.24,
					SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.45}, {T: 0.4, Value: 1.0}, {T: 1, Value: 1.4}},
					ColorCurve: particles.ColorCurve{
						{T: 0.0, Color: core.RGBA(0xe0f2fe, 0.0)},
						{T: 0.3, Color: core.RGBA(0xbae6fd, 0.36)},
						{T: 1.0, Color: core.RGBA(0x7dd3fc, 0.0)},
					},
					Seed: ps.allocSeed(),
				})
			}
		}
	}

	if rig.weaponAdd != nil {
		anchorPos := mid
		emitR := max(float32(0.07), radius)
		// Staff crystal crown, wand tip, and handbow muzzle concentrate particles right at the tip.
		if weaponKind == "staff" || weaponKind == "wand" || weaponKind == "handbow" {
			anchorPos = tip
			emitR = max(float32(0.06), radius*0.45)
		}
		bladeDir := tip.Sub(mid)
		if bladeDir.LenSq() > 1e-4 {
			bladeDir = bladeDir.Norm()
		} else {
			bladeDir = math3d.Vec3{Y: 1}
		}
		rig.weaponAdd.Position = anchorPos
		rig.weaponAdd.Shape = particles.Sphere(emitR)
		rig.weaponAdd.Direction = bladeDir.Add(math3d.Vec3{Y: 0.65}).Norm()
		if rig.weaponAlpha != nil {
			rig.weaponAlpha.Position = mid
			rig.weaponAlpha.Shape = particles.Sphere(emitR)
		}
	}

	// Magic offhand (Grimoire, Codex, Arcane Badge): floating rune motes on the left hand.
	if rig.offhandKind != offhandKind {
		rig.offhandKind = offhandKind
		rig.offhandAdd = nil
		switch offhandKind {
		case "grimoire", "codex":
			rig.offhandAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
				Direction:     math3d.Vec3{Y: 1},
				Shape:         particles.Sphere(0.14),
				Blend:         particles.BlendAdditive,
				Rate:          11,
				MaxParticles:  28,
				LifetimeMin:   650 * time.Millisecond,
				LifetimeMax:   1200 * time.Millisecond,
				SpeedMin:      0.20,
				SpeedMax:      0.58,
				Spread:        0.75,
				OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.2}, {T: 1, Value: 0.8}},
				SizeMin:       0.045,
				SizeMax:       0.095,
				SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
					{T: 0.25, Color: core.RGBA(0xfef08a, 0.88)},
					{T: 0.72, Color: core.RGBA(0xc084fc, 0.72)},
					{T: 1.0, Color: core.RGBA(0x7c3aed, 0.0)},
				},
				Seed: ps.allocSeed(),
			})
		case "badge":
			rig.offhandAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
				Direction:    math3d.Vec3{Y: 1},
				Shape:        particles.Sphere(0.12),
				Blend:        particles.BlendAdditive,
				Rate:         8,
				MaxParticles: 20,
				LifetimeMin:  600 * time.Millisecond,
				LifetimeMax:  1100 * time.Millisecond,
				SpeedMin:     0.18,
				SpeedMax:     0.50,
				Spread:       0.8,
				SizeMin:      0.045,
				SizeMax:      0.09,
				SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
					{T: 0.25, Color: core.RGBA(0x7dd3fc, 0.85)},
					{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
				},
				Seed: ps.allocSeed(),
			})
		}
	}
	if rig.offhandAdd != nil {
		rig.offhandAdd.Position = offPos
	}
}

// UpdateBossAndTelegraph drives all Dungeon Boss state auras (per-wing
// elemental ambience, spell-cast charge vortex, crystalline shield orbit,
// exposed/broken vulnerability sparks) and floor telegraph warning embers.
func (ps *particleSystem3D) UpdateBossAndTelegraph(zone, wing uint8, boss protocol.BossSnapshot) {
	if zone != protocol.ZoneDungeon || boss.HP <= 0 {
		ps.bossActive = false
		ps.telegraphActive = false
		return
	}
	ps.bossActive = true
	w := wing % 3
	if ps.bossAmbient == nil || ps.bossWing != w {
		ps.bossWing = w
		var c0, c1 uint32
		switch w {
		case 1: // Glacial Monarch
			c0, c1 = 0xffffff, 0x38bdf8
		case 2: // Astral Arbiter
			c0, c1 = 0xfef08a, 0xa855f7
		default: // Tide Siren
			c0, c1 = 0x7dd3fc, 0x06b6d4
		}
		ps.bossAmbient = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(2.6),
			Blend:         particles.BlendAdditive,
			Rate:          22,
			MaxParticles:  72,
			LifetimeMin:   1200 * time.Millisecond,
			LifetimeMax:   2200 * time.Millisecond,
			SpeedMin:      0.65,
			SpeedMax:      1.65,
			Spread:        0.45,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 1.5}, {T: 1, Value: 0.5}},
			SizeMin:       0.08,
			SizeMax:       0.17,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.35}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
				{T: 0.25, Color: core.RGBA(c0, 0.85)},
				{T: 0.78, Color: core.RGBA(c1, 0.55)},
				{T: 1.0, Color: core.RGBA(c1, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
	}
	ps.bossAmbient.Position = math3d.Vec3{X: boss.X, Y: boss.Y + 0.5, Z: boss.Z}

	// Boss spell-cast charging vortex.
	isCasting := boss.CastName != ""
	interruptible := boss.Flags&protocol.BossFlagInterruptible != 0
	if ps.bossCast == nil || ps.bossCastInter != interruptible {
		ps.bossCastInter = interruptible
		c0, c1 := uint32(0xf5d0fe), uint32(0x9333ea)
		if interruptible {
			c0, c1 = 0xfef08a, 0xef4444
		}
		ps.bossCast = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 1},
			Shape:         particles.Ring3D(2.1),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.065,
			Blend:         particles.BlendAdditive,
			Rate:          0,
			MaxParticles:  64,
			LifetimeMin:   550 * time.Millisecond,
			LifetimeMax:   1050 * time.Millisecond,
			SpeedMin:      1.8,
			SpeedMax:      4.2,
			Spread:        0.55,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 3.6}, {T: 1, Value: 1.4}},
			SizeMin:       0.12,
			SizeMax:       0.26,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.7}, {T: 0.4, Value: 1.1}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
				{T: 0.4, Color: core.RGBA(c0, 0.90)},
				{T: 1.0, Color: core.RGBA(c1, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
	}
	ps.bossCast.Position = math3d.Vec3{X: boss.X, Y: boss.Y + 1.8, Z: boss.Z}
	if isCasting {
		ps.bossCast.Rate = 36
	} else {
		ps.bossCast.Rate = 0
	}

	// Boss crystalline barrier shield sparks.
	if ps.bossShield == nil {
		ps.bossShield = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:     math3d.Vec3{Y: 0.5},
			Shape:         particles.Ring3D(2.4),
			Blend:         particles.BlendAdditive,
			Rate:          0,
			MaxParticles:  48,
			LifetimeMin:   700 * time.Millisecond,
			LifetimeMax:   1300 * time.Millisecond,
			SpeedMin:      0.6,
			SpeedMax:      1.5,
			Spread:        0.5,
			OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.8}, {T: 1, Value: 1.6}},
			SizeMin:       0.10,
			SizeMax:       0.22,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.4, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.92)},
				{T: 0.5, Color: core.RGBA(0x38bdf8, 0.80)},
				{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
	}
	ps.bossShield.Position = math3d.Vec3{X: boss.X, Y: boss.Y + 2.2, Z: boss.Z}
	if boss.Flags&protocol.BossFlagShielded != 0 {
		ps.bossShield.Rate = 26
	} else {
		ps.bossShield.Rate = 0
	}

	// Boss exposed/broken vulnerability sparks.
	if ps.bossExposed == nil {
		ps.bossExposed = particles.NewEmitter3D(particles.Emitter3DConfig{
			Direction:    math3d.Vec3{Y: 1},
			Shape:        particles.Sphere(1.8),
			Blend:        particles.BlendAdditive,
			Rate:         0,
			MaxParticles: 48,
			LifetimeMin:  500 * time.Millisecond,
			LifetimeMax:  950 * time.Millisecond,
			SpeedMin:     1.2,
			SpeedMax:     3.2,
			Spread:       1.4,
			Gravity:      math3d.Vec3{Y: -3.2},
			SizeMin:      0.10,
			SizeMax:      0.20,
			SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xfef08a, 0.95)},
				{T: 0.5, Color: core.RGBA(0xef4444, 0.80)},
				{T: 1.0, Color: core.RGBA(0x991b1b, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
	}
	ps.bossExposed.Position = math3d.Vec3{X: boss.X, Y: boss.Y + 2.4, Z: boss.Z}
	if boss.Flags&protocol.BossFlagExposed != 0 {
		ps.bossExposed.Rate = 24
	} else {
		ps.bossExposed.Rate = 0
	}

	// Floor Mechanic Telegraph perimeter embers (Avoid red vs Stack gold-cyan).
	if boss.TelegraphRadius > 0 && boss.TelegraphKind != protocol.TelegraphNone {
		ps.telegraphActive = true
		if ps.telegraphEm == nil || ps.telegraphKind != boss.TelegraphKind {
			ps.telegraphKind = boss.TelegraphKind
			c0, c1 := uint32(0xfef08a), uint32(0xef4444)
			orbit := float32(0.8)
			if boss.TelegraphKind == protocol.TelegraphStack {
				c0, c1 = 0xfef08a, 0x38bdf8
				orbit = 2.6
			}
			ps.telegraphEm = particles.NewEmitter3D(particles.Emitter3DConfig{
				Direction:     math3d.Vec3{Y: 1},
				Shape:         particles.Ring3D(boss.TelegraphRadius),
				Blend:         particles.BlendAdditive,
				Rate:          30,
				MaxParticles:  96,
				LifetimeMin:   500 * time.Millisecond,
				LifetimeMax:   950 * time.Millisecond,
				SpeedMin:      1.2,
				SpeedMax:      3.0,
				Spread:        0.35,
				OrbitVelocity: particles.FloatCurve{{T: 0, Value: orbit}, {T: 1, Value: orbit * 0.4}},
				SizeMin:       0.12,
				SizeMax:       0.26,
				SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.75}, {T: 0.35, Value: 1.1}, {T: 1, Value: 0.0}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xffffff, 0.92)},
					{T: 0.35, Color: core.RGBA(c0, 0.88)},
					{T: 0.75, Color: core.RGBA(c1, 0.65)},
					{T: 1.0, Color: core.RGBA(c1, 0.0)},
				},
				Seed: ps.allocSeed(),
			})
		}
		ps.telegraphEm.Position = math3d.Vec3{X: boss.TelegraphX, Y: 0.16, Z: boss.TelegraphZ}
		ps.telegraphEm.Shape = particles.Ring3D(max(float32(0.8), boss.TelegraphRadius))
		ps.telegraphEm.Rate = 24 + boss.TelegraphProgress*38
	} else {
		ps.telegraphActive = false
	}
}

func elementHexPair(elem uint8) (uint32, uint32) {
	switch elem {
	case protocol.ElementEmber:
		return 0xfef08a, 0xef4444
	case protocol.ElementFrost:
		return 0xffffff, 0x38bdf8
	case protocol.ElementStorm:
		return 0xf5d0fe, 0xa855f7
	case protocol.ElementGale:
		return 0xd1fae5, 0x34d399
	default: // Tide / Neutral
		return 0xe0f2fe, 0x06b6d4
	}
}

// UpdateAdds syncs elemental ambient auras on nearby open-world monsters &
// dungeon adds (Slimes, Ruin Stalkers, Void Casters, World Elites, Crystals)
// and spawns an elemental shatter burst whenever a tracked monster is slain.
func (ps *particleSystem3D) UpdateAdds(adds []protocol.AddSnapshot, focus math3d.Vec3) {
	ps.monsterTick++
	tick := ps.monsterTick
	const maxDist2 = float32(55 * 55)

	for _, add := range adds {
		if add.HP <= 0 {
			continue
		}
		dx, dz := add.X-focus.X, add.Z-focus.Z
		if dx*dx+dz*dz > maxDist2 {
			continue
		}
		slot, ok := ps.monsterSlots[add.EntityID]
		if !ok {
			if len(ps.monsterSlots) >= maxMonsterAuras {
				continue
			}
			c0, c1 := elementHexPair(add.Element)
			shape := particles.Sphere(0.45)
			rate := float32(7)
			orbit := float32(0.6)
			if add.Kind == 3 { // Void Caster orbiting barrier runes
				shape = particles.Ring3D(0.95)
				rate = 12
				orbit = 2.6
			} else if add.Kind == 4 { // World Boss Elite Sentinel
				shape = particles.Ring3D(1.35)
				rate = 15
				orbit = 1.8
				c0, c1 = 0xfef08a, 0x9333ea
			} else if add.Kind == 2 { // Ruin Stalker core sparks
				shape = particles.Sphere(0.28)
				rate = 9
			}
			slot = &monsterParticleSlot{
				entityID: add.EntityID,
				kind:     add.Kind,
				element:  add.Element,
				em: particles.NewEmitter3D(particles.Emitter3DConfig{
					Direction:     math3d.Vec3{Y: 1},
					Shape:         shape,
					Blend:         particles.BlendAdditive,
					Rate:          rate,
					MaxParticles:  24,
					LifetimeMin:   700 * time.Millisecond,
					LifetimeMax:   1300 * time.Millisecond,
					SpeedMin:      0.30,
					SpeedMax:      0.95,
					Spread:        0.75,
					OrbitVelocity: particles.FloatCurve{{T: 0, Value: orbit}, {T: 1, Value: orbit * 0.4}},
					SizeMin:       0.06,
					SizeMax:       0.14,
					SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
					ColorCurve: particles.ColorCurve{
						{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
						{T: 0.25, Color: core.RGBA(c0, 0.85)},
						{T: 1.0, Color: core.RGBA(c1, 0.0)},
					},
					Seed: ps.allocSeed(),
				}),
			}
			ps.monsterSlots[add.EntityID] = slot
		}
		yOff := float32(0.75)
		if add.Kind == 2 {
			yOff = 1.48
		} else if add.Kind == 3 || add.Kind == 4 {
			yOff = 1.15
		}
		slot.lastPos = math3d.Vec3{X: add.X, Y: add.Y + yOff, Z: add.Z}
		slot.em.Position = slot.lastPos
		slot.seenTick = tick
	}

	for id, slot := range ps.monsterSlots {
		if slot.seenTick != tick {
			dx, dz := slot.lastPos.X-focus.X, slot.lastPos.Z-focus.Z
			if dx*dx+dz*dz < 45*45 {
				ps.SpawnMonsterDeathBurst(slot.lastPos, slot.element)
			}
			delete(ps.monsterSlots, id)
		}
	}
}

// UpdateAtmosphere drives camera-following biome pollen/fireflies, snowy
// flurries, storm mist, and electric lightning flash bursts.
func (ps *particleSystem3D) UpdateAtmosphere(zone uint8, biome world.BiomeID, wb weatherBlend, focus math3d.Vec3) {
	if zone != protocol.ZoneHub {
		ps.atmoAdd = nil
		ps.atmoAlpha = nil
		ps.atmoInit = false
		ps.prevStormFlash = 0
		return
	}
	wk := wb.activeSkyKind
	if !ps.atmoInit || ps.atmoBiome != uint8(biome) || ps.atmoWeather != wk {
		ps.atmoInit = true
		ps.atmoBiome = uint8(biome)
		ps.atmoWeather = wk
		ps.atmoAdd = nil
		ps.atmoAlpha = nil

		switch wk {
		case WeatherSnow:
			ps.atmoAdd = particles.NewEmitter3D(particles.Emitter3DConfig{
				Direction:    math3d.Vec3{X: 0.25, Y: -1, Z: 0.15},
				Shape:        particles.Box(24, 9, 24),
				Blend:        particles.BlendAdditive,
				Rate:         34,
				MaxParticles: 140,
				LifetimeMin:  2400 * time.Millisecond,
				LifetimeMax:  4200 * time.Millisecond,
				SpeedMin:     0.65,
				SpeedMax:     1.45,
				Spread:       0.45,
				Turbulence:   particles.Turbulence3D{Strength: 0.9, Scale: 0.4, Speed: 0.7, Seed: ps.allocSeed()},
				SizeMin:      0.08,
				SizeMax:      0.16,
				SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.3}, {T: 0.2, Value: 1.0}, {T: 0.85, Value: 0.9}, {T: 1, Value: 0.0}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xffffff, 0.0)},
					{T: 0.2, Color: core.RGBA(0xe0f2fe, 0.85)},
					{T: 1.0, Color: core.RGBA(0xbae6fd, 0.0)},
				},
				Seed: ps.allocSeed(),
			})
		case WeatherRain, WeatherStorm:
			rate := float32(18)
			if wk == WeatherStorm {
				rate = 30
			}
			ps.atmoAlpha = particles.NewEmitter3D(particles.Emitter3DConfig{
				Direction:    math3d.Vec3{X: 0.4, Y: -0.3, Z: 0.2},
				Shape:        particles.Box(22, 6, 22),
				Blend:        particles.BlendAlpha,
				Rate:         rate,
				MaxParticles: 96,
				LifetimeMin:  1400 * time.Millisecond,
				LifetimeMax:  2600 * time.Millisecond,
				SpeedMin:     0.55,
				SpeedMax:     1.35,
				Spread:       0.6,
				SizeMin:      0.38,
				SizeMax:      0.72,
				SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.4}, {T: 0.4, Value: 1.0}, {T: 1, Value: 1.3}},
				ColorCurve: particles.ColorCurve{
					{T: 0.0, Color: core.RGBA(0xcbd5e1, 0.0)},
					{T: 0.3, Color: core.RGBA(0x94a3b8, 0.22)},
					{T: 1.0, Color: core.RGBA(0x64748b, 0.0)},
				},
				Seed: ps.allocSeed(),
			})
			// The biome's own ambient particles keep drifting through the rain, thinned out.
			ps.atmoAdd = ps.newBiomeAmbientEmitter(biomeIdentityFor(biome).ambient, 0.5)
		default: // Clear / Cloudy: the biome's own ambient particles (biomeIdentities): dandelion fluff, ice dust, blowing sand, lake fireflies
			ps.atmoAdd = ps.newBiomeAmbientEmitter(biomeIdentityFor(biome).ambient, 1)
		}
	}

	// Lightning flash electric spark burst during storms.
	if wb.stormFlash > 0.55 && ps.prevStormFlash <= 0.55 {
		em := particles.NewEmitter3D(particles.Emitter3DConfig{
			Position:      math3d.Vec3{X: focus.X, Y: focus.Y + 4.5, Z: focus.Z},
			Direction:     math3d.Vec3{Y: -1},
			Shape:         particles.Box(14, 4, 14),
			Billboard:     particles.BillboardStretched,
			StretchFactor: 0.08,
			Blend:         particles.BlendAdditive,
			MaxParticles:  40,
			LifetimeMin:   220 * time.Millisecond,
			LifetimeMax:   480 * time.Millisecond,
			SpeedMin:      4.5,
			SpeedMax:      9.5,
			Spread:        0.9,
			SizeMin:       0.08,
			SizeMax:       0.18,
			SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.0}},
			ColorCurve: particles.ColorCurve{
				{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
				{T: 0.45, Color: core.RGBA(0x7dd3fc, 0.80)},
				{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
			},
			Seed: ps.allocSeed(),
		})
		ps.addOneShot(em, true, 32)
	}
	ps.prevStormFlash = wb.stormFlash
}

// biomeAmbientConfig is the emitter of a biome's camera-following ambient particles; density scales the spawn rate (rain thins them out).
func biomeAmbientConfig(am biomeAmbient, density float32, turbSeed, seed uint64) particles.Emitter3DConfig {
	rate := max(am.rate*density, 1)
	return particles.Emitter3DConfig{
		Direction:    am.dir,
		Shape:        particles.Box(22, 6, 22),
		Blend:        particles.BlendAdditive,
		Rate:         rate,
		MaxParticles: int(rate*4) + 8,
		LifetimeMin:  2400 * time.Millisecond,
		LifetimeMax:  4200 * time.Millisecond,
		SpeedMin:     am.speedMin,
		SpeedMax:     am.speedMax,
		Spread:       0.95,
		Turbulence:   particles.Turbulence3D{Strength: am.turbulence, Scale: 0.35, Speed: 0.5, Seed: turbSeed},
		SizeMin:      am.sizeMin,
		SizeMax:      am.sizeMax,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.2}, {T: 0.3, Value: 1.0}, {T: 0.8, Value: 0.8}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(am.c0, 0.0)},
			{T: 0.25, Color: core.RGBA(am.c0, 0.78)},
			{T: 0.78, Color: core.RGBA(am.c1, 0.55)},
			{T: 1.0, Color: core.RGBA(am.c1, 0.0)},
		},
		Seed: seed,
	}
}

func (ps *particleSystem3D) newBiomeAmbientEmitter(am biomeAmbient, density float32) *particles.Emitter3D {
	turb := ps.allocSeed()
	return particles.NewEmitter3D(biomeAmbientConfig(am, density, turb, ps.allocSeed()))
}

// StepAndUploadPedestalOnly steps and uploads ONLY the Character Select / Create
// rune pedestal sparkles plus the hero's equipped weapon & offhand particles.
func (ps *particleSystem3D) StepAndUploadPedestalOnly(
	dev *gpu.Device,
	dt time.Duration,
	pedestalPos math3d.Vec3,
	localPeer netplay.PeerID,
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
	ps.addScratch = ps.addScratch[:0]
	ps.alphaScratch = ps.alphaScratch[:0]
	if ps.pedestalAdd != nil {
		ps.pedestalAdd.Position = math3d.Vec3{X: pedestalPos.X, Y: pedestalPos.Y + 0.14, Z: pedestalPos.Z}
		ps.pedestalAdd.Step(dt)
		if ps.pedestalAdd.Count() > 0 {
			ps.addScratch = ps.pedestalAdd.AppendInstances(ps.addScratch, camRight, camUp)
		}
	}
	if rig, ok := ps.peers[localPeer]; ok {
		for _, em := range []*particles.Emitter3D{rig.weaponAdd, rig.offhandAdd} {
			if em == nil {
				continue
			}
			em.Step(dt)
			if em.Count() > 0 {
				ps.addScratch = em.AppendInstances(ps.addScratch, camRight, camUp)
			}
		}
		if rig.weaponAlpha != nil {
			rig.weaponAlpha.Step(dt)
			if rig.weaponAlpha.Count() > 0 {
				ps.alphaScratch = rig.weaponAlpha.AppendInstances(ps.alphaScratch, camRight, camUp)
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

// --- Action, Exploration & Progression One-Shot Bursts ---

// SpawnDashBurst fires a crisp directional wind ring + cyan speed sparks on dash.
func (ps *particleSystem3D) SpawnDashBurst(pos math3d.Vec3, yaw float32) {
	backX := -float32(math.Sin(float64(yaw)))
	backZ := -float32(math.Cos(float64(yaw)))
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos.Add(math3d.Vec3{Y: 0.75}),
		Direction:     math3d.Vec3{X: backX, Y: 0.25, Z: backZ},
		Shape:         particles.Ring3D(0.45),
		Billboard:     particles.BillboardStretched,
		StretchFactor: 0.08,
		Blend:         particles.BlendAdditive,
		MaxParticles:  36,
		LifetimeMin:   220 * time.Millisecond,
		LifetimeMax:   440 * time.Millisecond,
		SpeedMin:      3.2,
		SpeedMax:      6.8,
		Spread:        0.85,
		Drag:          2.4,
		SizeMin:       0.08,
		SizeMax:       0.18,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.05}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
			{T: 0.45, Color: core.RGBA(0x7dd3fc, 0.82)},
			{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 28)
}

// SpawnJumpDust emits a soft ring of takeoff dust under the hero's boots.
func (ps *particleSystem3D) SpawnJumpDust(pos math3d.Vec3) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     pos.Add(math3d.Vec3{Y: 0.12}),
		Direction:    math3d.Vec3{Y: 0.45},
		Shape:        particles.Ring3D(0.32),
		Blend:        particles.BlendAlpha,
		MaxParticles: 16,
		LifetimeMin:  320 * time.Millisecond,
		LifetimeMax:  580 * time.Millisecond,
		SpeedMin:     0.8,
		SpeedMax:     1.8,
		Spread:       1.2,
		Drag:         2.6,
		SizeMin:      0.16,
		SizeMax:      0.32,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.4, Value: 1.0}, {T: 1, Value: 1.4}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xe2d5b8, 0.48)},
			{T: 1.0, Color: core.RGBA(0xcab286, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, false, 12)
}

// SpawnLandDust emits an impact dust ring scaled by fall height on touchdown.
func (ps *particleSystem3D) SpawnLandDust(pos math3d.Vec3, intensity float32) {
	count := int(14 * intensity)
	if count < 10 {
		count = 10
	}
	if count > 32 {
		count = 32
	}
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     pos.Add(math3d.Vec3{Y: 0.10}),
		Direction:    math3d.Vec3{Y: 0.3},
		Shape:        particles.Ring3D(0.45),
		Blend:        particles.BlendAlpha,
		MaxParticles: count + 4,
		LifetimeMin:  380 * time.Millisecond,
		LifetimeMax:  720 * time.Millisecond,
		SpeedMin:     1.1 * intensity,
		SpeedMax:     2.4 * intensity,
		Spread:       1.35,
		Drag:         2.5,
		SizeMin:      0.20,
		SizeMax:      0.42,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.35, Value: 1.1}, {T: 1, Value: 1.6}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xd6bf94, 0.56)},
			{T: 1.0, Color: core.RGBA(0xa7895c, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, false, count)
}

// SpawnPotionBurst triggers rose-crimson healing sparks (HP) or sapphire-cyan
// mana crystals (MP) spiraling up around the hero.
func (ps *particleSystem3D) SpawnPotionBurst(x, y, z float32, isMP bool) {
	c0, c1 := uint32(0xfecdd3), uint32(0xf43f5e) // Crimson HP potion
	if isMP {
		c0, c1 = 0xe0f2fe, 0x3b82f6 // Sapphire MP potion
	}
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{X: x, Y: y + 0.30, Z: z},
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.70),
		Blend:         particles.BlendAdditive,
		MaxParticles:  42,
		LifetimeMin:   650 * time.Millisecond,
		LifetimeMax:   1200 * time.Millisecond,
		SpeedMin:      1.3,
		SpeedMax:      2.7,
		Spread:        0.35,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 3.2}, {T: 1, Value: 1.0}},
		SizeMin:       0.09,
		SizeMax:       0.20,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.5}, {T: 0.3, Value: 1.1}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
			{T: 0.35, Color: core.RGBA(c0, 0.92)},
			{T: 0.78, Color: core.RGBA(c1, 0.75)},
			{T: 1.0, Color: core.RGBA(c1, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 36)
}

// SpawnReviveBurst spawns a radiant golden-emerald resurrection pillar.
func (ps *particleSystem3D) SpawnReviveBurst(pos math3d.Vec3) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos.Add(math3d.Vec3{Y: 0.2}),
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.95),
		Blend:         particles.BlendAdditive,
		MaxParticles:  56,
		LifetimeMin:   850 * time.Millisecond,
		LifetimeMax:   1450 * time.Millisecond,
		SpeedMin:      2.0,
		SpeedMax:      4.2,
		Spread:        0.35,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.8}, {T: 1, Value: 0.8}},
		SizeMin:       0.10,
		SizeMax:       0.22,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.6}, {T: 0.3, Value: 1.1}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
			{T: 0.4, Color: core.RGBA(0x4ade80, 0.88)},
			{T: 0.8, Color: core.RGBA(0xfef08a, 0.60)},
			{T: 1.0, Color: core.RGBA(0xf59e0b, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 48)
}

// SpawnBuffActivateBurst emits a crisp ring chime whenever a new buff activates.
func (ps *particleSystem3D) SpawnBuffActivateBurst(pos math3d.Vec3, kind uint8) {
	c0, c1 := uint32(0xe0f2fe), uint32(0x38bdf8)
	switch kind {
	case protocol.BuffAbyssalCurse:
		c0, c1 = 0xd8b4fe, 0x7e22ce
	case protocol.BuffSolarBurn, protocol.BuffElixirFury, protocol.BuffCelestialBastion, protocol.BuffTauntResolve:
		c0, c1 = 0xfef08a, 0xf97316
	case protocol.BuffArcaneSurge:
		c0, c1 = 0xf5d0fe, 0x9333ea
	case protocol.BuffSanctuaryHoT, protocol.BuffFeastStarlight:
		c0, c1 = 0xd1fae5, 0x22c55e
	case protocol.BuffSanctuaryBlessing, protocol.BuffSanctuaryWard:
		c0, c1 = 0xfef9c3, 0xeab308
	}
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos.Add(math3d.Vec3{Y: 0.45}),
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.75),
		Blend:         particles.BlendAdditive,
		MaxParticles:  28,
		LifetimeMin:   420 * time.Millisecond,
		LifetimeMax:   780 * time.Millisecond,
		SpeedMin:      1.4,
		SpeedMax:      3.0,
		Spread:        0.45,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 3.0}, {T: 1, Value: 0.8}},
		SizeMin:       0.08,
		SizeMax:       0.16,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.8}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.94)},
			{T: 0.45, Color: core.RGBA(c0, 0.85)},
			{T: 1.0, Color: core.RGBA(c1, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 24)
}

// SpawnTeleportWarpPos spawns a shimmering celestial cyan-gold warp spiral at (x, y, z).
func (ps *particleSystem3D) SpawnTeleportWarpPos(x, y, z float32) {
	ps.SpawnTeleportWarp(math3d.Vec3{X: x, Y: y, Z: z})
}

// SpawnTeleportWarp spawns a shimmering celestial cyan-gold warp spiral.
func (ps *particleSystem3D) SpawnTeleportWarp(pos math3d.Vec3) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos.Add(math3d.Vec3{Y: 0.25}),
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(1.05),
		Billboard:     particles.BillboardStretched,
		StretchFactor: 0.065,
		Blend:         particles.BlendAdditive,
		MaxParticles:  64,
		LifetimeMin:   700 * time.Millisecond,
		LifetimeMax:   1300 * time.Millisecond,
		SpeedMin:      2.2,
		SpeedMax:      5.2,
		Spread:        0.35,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 4.0}, {T: 1, Value: 1.2}},
		SizeMin:       0.09,
		SizeMax:       0.20,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.7}, {T: 0.3, Value: 1.1}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
			{T: 0.4, Color: core.RGBA(0x7dd3fc, 0.90)},
			{T: 0.8, Color: core.RGBA(0xfef08a, 0.65)},
			{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 56)
}

// SpawnEnhanceBurst fires fiery golden blacksmith anvil sparks around the hero.
func (ps *particleSystem3D) SpawnEnhanceBurst(x, y, z float32) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{X: x, Y: y + 1.0, Z: z},
		Direction:     math3d.Vec3{Y: 0.8},
		Shape:         particles.Sphere(0.45),
		Billboard:     particles.BillboardStretched,
		StretchFactor: 0.065,
		Blend:         particles.BlendAdditive,
		MaxParticles:  56,
		LifetimeMin:   500 * time.Millisecond,
		LifetimeMax:   1000 * time.Millisecond,
		SpeedMin:      2.4,
		SpeedMax:      6.2,
		Spread:        1.35,
		Gravity:       math3d.Vec3{Y: -4.2},
		SizeMin:       0.09,
		SizeMax:       0.20,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.1}, {T: 1, Value: 0.05}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.98)},
			{T: 0.35, Color: core.RGBA(0xfef08a, 0.92)},
			{T: 0.72, Color: core.RGBA(0xf97316, 0.75)},
			{T: 1.0, Color: core.RGBA(0xef4444, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 48)
}

// SpawnCelebrationBurst fires a starlight gold-violet fountain for achievements
// and quest completions.
func (ps *particleSystem3D) SpawnCelebrationBurst(x, y, z float32) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{X: x, Y: y + 0.65, Z: z},
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Ring3D(0.85),
		Blend:         particles.BlendAdditive,
		MaxParticles:  64,
		LifetimeMin:   850 * time.Millisecond,
		LifetimeMax:   1550 * time.Millisecond,
		SpeedMin:      2.0,
		SpeedMax:      4.8,
		Spread:        0.85,
		Gravity:       math3d.Vec3{Y: -1.8},
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.2}, {T: 1, Value: 0.6}},
		SizeMin:       0.10,
		SizeMax:       0.22,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.8}, {T: 0.3, Value: 1.15}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
			{T: 0.35, Color: core.RGBA(0xfef08a, 0.90)},
			{T: 0.75, Color: core.RGBA(0xc084fc, 0.68)},
			{T: 1.0, Color: core.RGBA(0x7c3aed, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 56)
}

// SpawnChestOpenBurst fires a joyous golden treasure fountain from an opened chest.
func (ps *particleSystem3D) SpawnChestOpenBurst(pos math3d.Vec3) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     pos.Add(math3d.Vec3{Y: 0.25}),
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Sphere(0.35),
		Blend:        particles.BlendAdditive,
		MaxParticles: 60,
		LifetimeMin:  750 * time.Millisecond,
		LifetimeMax:  1450 * time.Millisecond,
		SpeedMin:     2.4,
		SpeedMax:     5.5,
		Spread:       0.95,
		Gravity:      math3d.Vec3{Y: -4.2},
		SizeMin:      0.10,
		SizeMax:      0.22,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.0}, {T: 0.5, Value: 1.1}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.98)},
			{T: 0.35, Color: core.RGBA(0xfef08a, 0.94)},
			{T: 0.78, Color: core.RGBA(0xf59e0b, 0.72)},
			{T: 1.0, Color: core.RGBA(0xd97706, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 54)
}

// SpawnSkyseedCollectBurst fires a luminous emerald-cyan resonance burst on Skyseed pickup.
func (ps *particleSystem3D) SpawnSkyseedCollectBurst(pos math3d.Vec3) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos,
		Direction:     math3d.Vec3{Y: 1},
		Shape:         particles.Sphere(0.45),
		Blend:         particles.BlendAdditive,
		MaxParticles:  48,
		LifetimeMin:   650 * time.Millisecond,
		LifetimeMax:   1250 * time.Millisecond,
		SpeedMin:      1.8,
		SpeedMax:      4.4,
		Spread:        math.Pi,
		OrbitVelocity: particles.FloatCurve{{T: 0, Value: 2.8}, {T: 1, Value: 0.6}},
		SizeMin:       0.09,
		SizeMax:       0.20,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
			{T: 0.40, Color: core.RGBA(0x6ee7b7, 0.90)},
			{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 42)
}

// SpawnMonsterDeathBurst fires an elemental shatter burst when a monster is slain.
func (ps *particleSystem3D) SpawnMonsterDeathBurst(pos math3d.Vec3, element uint8) {
	c0, c1 := elementHexPair(element)
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      pos,
		Direction:     math3d.Vec3{Y: 0.8},
		Shape:         particles.Sphere(0.55),
		Billboard:     particles.BillboardStretched,
		StretchFactor: 0.06,
		Blend:         particles.BlendAdditive,
		MaxParticles:  48,
		LifetimeMin:   420 * time.Millisecond,
		LifetimeMax:   880 * time.Millisecond,
		SpeedMin:      2.4,
		SpeedMax:      6.4,
		Spread:        math.Pi,
		Drag:          2.2,
		Gravity:       math3d.Vec3{Y: -3.2},
		SizeMin:       0.10,
		SizeMax:       0.22,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 1.1}, {T: 1, Value: 0.05}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.96)},
			{T: 0.35, Color: core.RGBA(c0, 0.90)},
			{T: 1.0, Color: core.RGBA(c1, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 40)
}

// SpawnVictoryFireworks fires triumphant golden-starlight celebration showers on Boss defeat.
func (ps *particleSystem3D) SpawnVictoryFireworks(bossX, bossZ, heroX, heroY, heroZ float32) {
	ps.SpawnCelebrationBurst(bossX, 2.0, bossZ)
	ps.SpawnLevelUpPos(heroX, heroY, heroZ)
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     math3d.Vec3{X: bossX, Y: 3.4, Z: bossZ},
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Ring3D(2.8),
		Blend:        particles.BlendAdditive,
		MaxParticles: 96,
		LifetimeMin:  1000 * time.Millisecond,
		LifetimeMax:  1950 * time.Millisecond,
		SpeedMin:     2.6,
		SpeedMax:     6.8,
		Spread:       1.4,
		Gravity:      math3d.Vec3{Y: -2.4},
		SizeMin:      0.13,
		SizeMax:      0.28,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.9}, {T: 0.35, Value: 1.2}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.98)},
			{T: 0.30, Color: core.RGBA(0xfef08a, 0.94)},
			{T: 0.68, Color: core.RGBA(0x38bdf8, 0.78)},
			{T: 1.0, Color: core.RGBA(0xc084fc, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 88)
}

// SpawnSwimSplash emits crisp turquoise water droplets around a swimming character.
func (ps *particleSystem3D) SpawnSwimSplash(x, y, z float32) {
	ps.spawnWaterDroplets(x, y+.52, z, .55, 8)
}

func (ps *particleSystem3D) spawnWaterDroplets(x, y, z, radius float32, count int) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:     math3d.Vec3{X: x, Y: y, Z: z},
		Direction:    math3d.Vec3{Y: 1},
		Shape:        particles.Ring3D(radius),
		Blend:        particles.BlendAdditive,
		MaxParticles: 16,
		LifetimeMin:  360 * time.Millisecond,
		LifetimeMax:  680 * time.Millisecond,
		SpeedMin:     0.8,
		SpeedMax:     2.2,
		Spread:       1.1,
		Gravity:      math3d.Vec3{Y: -4.6},
		SizeMin:      0.07,
		SizeMax:      0.16,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 0.7}, {T: 0.35, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.90)},
			{T: 0.45, Color: core.RGBA(0x67e8f9, 0.78)},
			{T: 1.0, Color: core.RGBA(0x0284c7, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, count)
}

// SpawnFlightWindMotes emits golden-cyan celestial wind streaks behind a flying character.
func (ps *particleSystem3D) SpawnFlightWindMotes(x, y, z float32) {
	em := particles.NewEmitter3D(particles.Emitter3DConfig{
		Position:      math3d.Vec3{X: x, Y: y + 1.15, Z: z},
		Direction:     math3d.Vec3{Y: -0.25},
		Shape:         particles.Ring3D(0.95),
		Billboard:     particles.BillboardStretched,
		StretchFactor: 0.08,
		Blend:         particles.BlendAdditive,
		MaxParticles:  18,
		LifetimeMin:   380 * time.Millisecond,
		LifetimeMax:   740 * time.Millisecond,
		SpeedMin:      1.0,
		SpeedMax:      2.8,
		Spread:        0.9,
		Drag:          1.2,
		SizeMin:       0.06,
		SizeMax:       0.14,
		SizeCurve:     particles.FloatCurve{{T: 0, Value: 0.6}, {T: 0.3, Value: 1.0}, {T: 1, Value: 0.0}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.92)},
			{T: 0.40, Color: core.RGBA(0xfef08a, 0.85)},
			{T: 1.0, Color: core.RGBA(0x38bdf8, 0.0)},
		},
		Seed: ps.allocSeed(),
	})
	ps.addOneShot(em, true, 10)
}
