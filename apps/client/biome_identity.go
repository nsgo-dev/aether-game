package main

import (
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// biomeAtmosphere is how a biome tints the weather it lies under: multipliers on the fog, sky and ambient colors of the weather preset, and on its fog density. The weather system blends it across biome borders (weatherSystem.Step) and composeAtmosphere applies it.
type biomeAtmosphere struct {
	fogTint     [3]float32
	skyTint     [3]float32
	ambientTint [3]float32
	fogDensity  float32
}

// neutralAtmosphere leaves a weather preset untouched; dungeons and the town meadow use it.
var neutralAtmosphere = biomeAtmosphere{
	fogTint:     [3]float32{1, 1, 1},
	skyTint:     [3]float32{1, 1, 1},
	ambientTint: [3]float32{1, 1, 1},
	fogDensity:  1,
}

// biomeAmbient describes a biome's camera-following ambient particles (particleSystem3D.UpdateAtmosphere): drift direction and speed, spawn rate, size, turbulence, and a two-stop color ramp.
type biomeAmbient struct {
	name               string
	dir                math3d.Vec3
	rate               float32
	speedMin, speedMax float32
	sizeMin, sizeMax   float32
	turbulence         float32
	c0, c1             uint32
}

// biomeIdentity is everything that makes one biome look like itself: the ground palette its terrain is painted with (mirrored from the biome splat in pkg/toonchar/env_pipeline.go), its sky and fog tint, the prop models found only there, and its ambient particles.
type biomeIdentity struct {
	id world.BiomeID
	// ground is the dominant terrain albedo; groundAlt is the second ground color (meadow highlights, wet shoreline sand, sunlit snow crust, canyon cliff rock).
	ground    [3]float32
	groundAlt [3]float32
	atmo      biomeAtmosphere
	// props names the world prop models (assets/models/world/<name>.glb) placed only in this biome.
	props   []string
	ambient biomeAmbient
}

// biomeIdentities is indexed by world.BiomeID.
var biomeIdentities = [len(world.Biomes)]biomeIdentity{
	world.BiomeWindrise: {
		id:        world.BiomeWindrise,
		ground:    [3]float32{0.42, 0.66, 0.30},
		groundAlt: [3]float32{0.62, 0.78, 0.36},
		atmo:      neutralAtmosphere,
		props:     []string{"world_windmill", "world_cottage", "world_well"},
		ambient: biomeAmbient{
			name: "蒲公英绒絮",
			dir:  math3d.Vec3{X: 0.55, Y: 0.30, Z: 0.20}, rate: 14,
			speedMin: 0.25, speedMax: 0.70, sizeMin: 0.06, sizeMax: 0.14, turbulence: 0.75,
			c0: 0xfef9c3, c1: 0x6ee7b7,
		},
	},
	world.BiomeDragonfrost: {
		id:        world.BiomeDragonfrost,
		ground:    [3]float32{0.90, 0.95, 1.00},
		groundAlt: [3]float32{0.68, 0.67, 0.65},
		atmo: biomeAtmosphere{
			fogTint:     [3]float32{0.88, 0.96, 1.08},
			skyTint:     [3]float32{0.84, 0.93, 1.06},
			ambientTint: [3]float32{0.90, 0.97, 1.08},
			fogDensity:  1.25,
		},
		props: []string{"world_frost_spire", "world_frost_pine", "world_frost_cairn"},
		ambient: biomeAmbient{
			name: "冰晶微尘",
			dir:  math3d.Vec3{X: 0.20, Y: -0.45, Z: 0.10}, rate: 22,
			speedMin: 0.15, speedMax: 0.45, sizeMin: 0.04, sizeMax: 0.10, turbulence: 0.55,
			c0: 0xffffff, c1: 0x7dd3fc,
		},
	},
	world.BiomeAmberCanyon: {
		id:        world.BiomeAmberCanyon,
		ground:    [3]float32{0.85, 0.56, 0.34},
		groundAlt: [3]float32{0.74, 0.45, 0.28},
		atmo: biomeAtmosphere{
			fogTint:     [3]float32{1.10, 0.90, 0.70},
			skyTint:     [3]float32{1.08, 0.92, 0.76},
			ambientTint: [3]float32{1.08, 0.96, 0.84},
			fogDensity:  1.10,
		},
		props: []string{"world_amber_hoodoo", "world_amber_shrub", "world_amber_obelisk"},
		ambient: biomeAmbient{
			name: "流沙金尘",
			dir:  math3d.Vec3{X: 1.0, Y: 0.05, Z: 0.25}, rate: 26,
			speedMin: 0.9, speedMax: 1.8, sizeMin: 0.03, sizeMax: 0.08, turbulence: 0.40,
			c0: 0xfef08a, c1: 0xf59e0b,
		},
	},
	world.BiomeWetlands: {
		id:        world.BiomeWetlands,
		ground:    [3]float32{0.42, 0.76, 0.62},
		groundAlt: [3]float32{0.82, 0.78, 0.58},
		atmo: biomeAtmosphere{
			fogTint:     [3]float32{0.82, 1.02, 0.96},
			skyTint:     [3]float32{0.86, 1.00, 0.98},
			ambientTint: [3]float32{0.88, 1.03, 0.98},
			fogDensity:  1.35,
		},
		props: []string{"world_wet_reeds", "world_wet_lilypad", "world_wet_stilt_hut"},
		ambient: biomeAmbient{
			name: "湖畔萤火",
			dir:  math3d.Vec3{X: 0.05, Y: 0.40, Z: 0.05}, rate: 12,
			speedMin: 0.08, speedMax: 0.30, sizeMin: 0.08, sizeMax: 0.16, turbulence: 1.05,
			c0: 0xd9f99d, c1: 0x34d399,
		},
	},
}

// biomeIdentityFor returns the identity of biome b, falling back to Windrise for an unknown id.
func biomeIdentityFor(b world.BiomeID) biomeIdentity {
	if int(b) < len(biomeIdentities) {
		return biomeIdentities[b]
	}
	return biomeIdentities[world.BiomeWindrise]
}
