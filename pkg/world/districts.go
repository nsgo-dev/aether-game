package world

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
)

// Each layout faces north from the arrival point. Keep the approach visible from the default chase camera.
type DistrictProp struct {
	Model            string
	X, Z, Yaw, Scale float32
}

var DistrictLayouts = func() map[string][]DistrictProp {
	layouts := make(map[string][]DistrictProp)
	for _, spot := range FastTravelSpots[FirstDistrict:] {
		layouts[spot.ID] = buildDistrictLayout(spot.ID)
	}
	return layouts
}()

func buildDistrictLayout(id string) []DistrictProp {
	var layout []DistrictProp
	put := func(model string, x, z, yaw, scale float32) {
		layout = append(layout, DistrictProp{model, x, z, yaw, scale})
	}
	walk := func(model string, x, z float32, n int) {
		for i := range n {
			put(model, x, z-5*float32(i), 0, 1)
		}
	}
	switch id {
	case "canal":
		put("timber_quay", 0, 0, 0, 1)
		put("moon_bridge", 0, -20, 0, 1)
		for _, side := range []float32{-1, 1} {
			for j := range 3 {
				put("embankment", side*4.95, -4.5-float32(j)*5, math.Pi/2, 1)
			}
		}
		put("river_punt", 1.2, -8, -.31, .92)
		put("river_punt", -1.4, -16, .2, .83)
		walk("slate_walk", -7, -2.5, 5)
		walk("slate_walk", 7, -2.5, 3)
		put("tea_pavilion", 8.8, -16, -.62, 1.22)
		put("tea_pavilion", -8.2, -23, .26, .86)
		put("hill_pagoda", -17.8, -20, .52, 1.09)
		put("canal_house", -12.8, -2.2, 1.49, 1.24)
		put("canal_house", -12, -10.54, 1.26, 1.09)
		put("canal_house", -19.4, -10, .45, 1)
		put("canal_house", 13, -6.8, -1.31, 1.39)
		put("canal_house", 19, -17, -.87, 1.29)
		put("canal_house", 21, -7, -.39, .92)
		put("canal_house", 17, 3, -1.73, 1.17)
		put("flower_cherry", -10, 4, .45, 1.04)
		put("flower_cherry", 14, -14, .75, .87)
		for _, x := range []float32{-4.92, 4.92} {
			put("stone_light", x*1.4, -1, 0, .77)
			put("stone_light", x, -11, 0, .75)
		}
	case "shrine":
		walk("shrine_walk", 0, 2.5, 5)
		put("hill_pagoda", -6.8, -30, .32, 1.08)
		put("tea_pavilion", 2.3, -30, -.12, 1.28)
		put("tea_pavilion", 17, -17, -.86, .87)
		put("vermilion_gate", 0, -5.5, 0, 1.11)
		put("vermilion_gate", 0, -14, 0, .92)
		put("vermilion_gate", 0, -18, 0, .82)
		put("vermilion_gate", 10.5, -10, -.81, .76)
		for i := range 7 {
			z := -1.7 - 3.31*float32(i)
			put("stone_light", -3.3, z, 0, .83)
			if i != 2 && i != 3 {
				put("stone_light", 3.3, z-.74, 0, .83)
			}
		}
		for i, pt := range [][3]float32{{-7.4, 1, 1.21}, {-8, -9, .93}, {-11, -17, 1.35}, {6, -3, .95}, {9, -15, 1.15}, {5, -23, .82}, {17, -27, 1.28}, {-16, -2, 1.28}} {
			put("flower_cherry", pt[0], pt[1], float32(i)*.79, pt[2])
		}
	case "fjord":
		put("timber_hall", 0, -26, 0, .96)
		put("snow_fence", -10.45, 1.23, .84, .94)
		put("snow_fence", -6.4, -11, -.61, 1)
		put("snow_fence", 11.86, -5.82, -.66, 1.06)
		put("snow_fence", 7, -16, .8, .89)
		put("red_cabin", -10, -6, .84, 1.17)
		put("red_cabin", -19.5, -15, .65, .9)
		put("red_cabin", 10.8, -13, -.66, 1.21)
		put("red_cabin", 14, -25, -.25, .81)
		put("red_cabin", -12, -26, .41, .94)
		put("red_cabin", 16, 1, -1.22, .91)
		for i := range 4 {
			z := -3 - 5*float32(i)
			put("lantern", 3.2+float32(math.Sin(float64(i))), z, 0, 1.11)
			put("lantern", -4, z-2, 0, .89)
		}
		walk("wood_walk", 0, -3.5, 4)
		for i, pt := range [][3]float32{{6, 1, 1.4}, {8, -5, .76}, {-5, -14, .89}, {-7, -18, 1.31}, {6, -20, .8}, {-7, 3, .78}, {-13, 4, 1.11}, {20, -17, 1.33}} {
			put("snow_spruce", pt[0], pt[1], float32(i)*.79, pt[2])
		}
	case "sun":
		put("sun_gate", 0, -17, 0, 1.03)
		put("souk", 10.9, -9, -1.16, 1.18)
		put("souk", 12.3, -2, -1.6, 1.23)
		put("souk", -16, -13, 1.4, 1.17)
		put("sun_pyramid", -13, -35, .07, 1.27)
		put("sun_pyramid", 15, -31, -.27, .91)
		walk("gold_walk", 0, -2.5, 5)
		for i := range 4 {
			put("lotus_column", -5.7, -1-4*float32(i), 0, .92)
			if i > 1 {
				put("lotus_column", 6.4, -4*float32(i), 0, 1.12)
			}
			put("lotus_column", -10.7, -4*float32(i), 0, .72)
		}
		for i, pt := range [][3]float32{{-11, 4, 1.37}, {-15, -6, .97}, {-17, -9, 1.13}, {7, -2, 1.23}, {10, -5, .94}, {15, -13, 1.28}, {18, -7, 1.13}, {-22, -14, 1.44}} {
			put("date_palm", pt[0], pt[1], float32(i)*1.13, pt[2])
		}
	case "azure":
		walk("tile_walk", -1.25, -2.5, 4)
		put("sea_wall", 3.45, -3.4, 1.23, 1)
		put("sea_wall", 2.19, -8.45, 1.42, 1.09)
		put("azure_dome", -4.4, -28, .24, 1.21)
		put("sail_mill", 1.6, -16, -.16, .92)
		put("sail_mill", -20, -29, .16, 1.14)
		put("white_villa", -10.55, -3, .71, 1.21)
		put("white_villa", -11.25, -12, .34, .91)
		put("white_villa", -10.7, -21, .92, 1.29)
		put("white_villa", -19.54, -6, .22, 1.16)
		put("white_villa", -20, -18, .57, .98)
		put("azure_dome", -19, 4, .54, 1.09)
		put("cypress", -10, 3.1, .33, .83)
		put("cypress", -5.4, -9, .75, .65)
		put("cypress", -14, -15, .31, 1.07)
		put("cypress", -2.5, -20, .4, .98)
		put("bougainvillea", -5.45, -4, 1.39, .95)
		put("bougainvillea", 2.4, -4, .99, .81)
		put("bougainvillea", 1.1, -7.7, 1.43, 1)
		put("bougainvillea", -6.2, -12, 1.32, .91)
	}
	return layout
}

// SanctuaryHouses places the outer residential street outside the portal plaza.
var SanctuaryHouses = []DistrictProp{
	{"cottage", -15, -29, .26, 1.13}, {"cottage", -6, -35, .12, .99},
	{"tavern", 10, -32, -.41, 1.19}, {"tavern", 22, -33, -.55, 1.01},
	{"tavern", 35, -7, -1.2, 1.1}, {"cottage", -35, -9, 1.26, 1.16},
}

// DistrictRoof returns the walkable envelope of a closed building. Open pavilions and the centre of the temple gate remain passable.
func DistrictRoof(hm *world3d.Heightmap, x, z float32) (float32, bool) {
	var spot FastTravelSpot
	var props []DistrictProp
	if i := DistrictAt(x, z); i >= 0 {
		spot = FastTravelSpots[i]
		props = DistrictLayouts[spot.ID]
	} else if x >= -41 && x <= 41 && z >= -41 && z <= -1 {
		props = SanctuaryHouses
	} else {
		return 0, false
	}
	var top float32
	found := false
	for _, b := range props {
		dx, dz := (x-spot.X-b.X)/b.Scale, (z-spot.Z-b.Z)/b.Scale
		if dx < -15 || dx > 15 || dz < -15 || dz > 15 {
			continue
		}
		sn, cs := math.Sincos(float64(b.Yaw))
		u := float32(math.Abs(float64(dx)*cs - float64(dz)*sn))
		v := float32(math.Abs(float64(dx)*sn + float64(dz)*cs))
		var h float32
		switch b.Model {
		case "cottage":
			if u <= 2.48 && v <= 2.49 {
				h = 6.25 - max(0, u-.85)
			}
		case "tavern":
			if u <= 2.94 && v <= 3.08 {
				h = 7.11 - max(0, u-1.31)
			}
		case "moon_bridge":
			if u <= 6 && v <= 1.45 {
				top = max(top, GroundHeight(hm, spot.X+b.X+6, spot.Z+b.Z)+b.Scale*2.25*(1-u*u/36))
				found = true
			}
		case "canal_house":
			if u <= 3.1 && v <= 2.56 {
				h = 5.1 - max(.21*u, .43*v)
			}
		case "hill_pagoda":
			if max(u, v) <= 2.71 {
				h = 12 - 2.6*float32(math.Floor(float64(max(u, v))/.91))
			}
		case "timber_hall":
			if u <= 3.7 && v <= 4.15 {
				h = 12.7 - 1.98*max(u, v-.5)
			}
		case "red_cabin":
			if u <= 2.8 && v <= 2.87 {
				h = 7.15 - u
			}
		case "white_villa":
			if u <= 2.75 && v <= 2.45 {
				h = 3.78
				localX := dx*float32(cs) - dz*float32(sn)
				localZ := dx*float32(sn) + dz*float32(cs)
				if localX >= -2.6 && localX <= 1.18 && localZ >= -2.29 && localZ <= 1.11 {
					h = 5.97
				}
			}
		case "azure_dome":
			if u <= 2.75 && v <= 2.45 {
				h = 3.78
				if rr := u*u + v*v; rr <= 4.67 {
					h = 5.39 + 2.53*float32(math.Sqrt(float64(1-rr/4.67)))
				}
			}
		case "sail_mill":
			if u*u+v*v <= 5.42 {
				h = 8.37 - 1.15*float32(math.Hypot(float64(u), float64(v)))
			}
		case "sun_pyramid":
			if max(u, v) <= 10.45 {
				h = max(1.1, 18.13-1.65*max(u, v))
			}
		case "sun_gate":
			if u >= 1.73 && u <= 8.85 && v <= 2.18 {
				h = 9.16
			}
		case "lotus_column":
			if u*u+v*v <= .65 {
				h = 6.41
			}
		}
		if h > 0 {
			roof := GroundHeight(hm, spot.X+b.X, spot.Z+b.Z) + b.Scale*h
			if !found || roof > top {
				top = roof
			}
			found = true
		}
	}
	return top, found
}

// The rotor pivot in the mill tower's local coordinates.
const (
	MillHubHeight  = 6.95
	MillHubForward = 2.62
)

// DistrictPropHeight places bridge spans at bank height and boats on the water.
func DistrictPropHeight(hm *world3d.Heightmap, s FastTravelSpot, p DistrictProp) float32 {
	x, z := s.X+p.X, s.Z+p.Z
	if p.Model == "river_punt" {
		y, _, _ := WaterSurfaceAt(hm, x, z)
		return y
	}
	if p.Model == "moon_bridge" || p.Model == "lantern_rope" && s.ID == "canal" && p.X == 0 {
		x += 6
	}
	return GroundHeight(hm, x, z)
}

type PavingSegment struct{ Y, Z, Pitch, ScaleZ float32 }

func PavingHalfWidth(model string) float32 {
	if model == "tile_walk" {
		return 1.25
	}
	return 2
}

// Each five-metre run follows two heightmap cells. Split only at grade changes so flat streets keep one draw per run.
func PavingSegments(terrain *world3d.Heightmap, x, z, halfWidth float32) []PavingSegment {
	height := func(at float32) float32 {
		return max(GroundHeight(terrain, x-halfWidth, at), GroundHeight(terrain, x, at), GroundHeight(terrain, x+halfWidth, at))
	}
	a, m, b := height(z-2.5), height(z), height(z+2.5)
	segment := func(center, length, lo, hi float32) PavingSegment {
		dy := lo - hi
		return PavingSegment{Y: (lo + hi) * .5, Z: center, Pitch: float32(math.Atan2(float64(dy), float64(length))), ScaleZ: float32(math.Hypot(float64(length), float64(dy))) / 5}
	}
	if math.Abs(float64(m-(a+b)*.5)) < .002 {
		return []PavingSegment{segment(z, 5, a, b)}
	}
	return []PavingSegment{segment(z-1.25, 2.5, a, m), segment(z+1.25, 2.5, m, b)}
}

// Small street furnishings are visual only. All walking surfaces and building walls stay in the shared world layout.
var StreetDetails = map[string][]DistrictProp{
	"canal": {
		{Model: "tea_stand", X: -6.79, Z: 1.97, Yaw: .65, Scale: 1.08},
		{Model: "tea_stand", X: 8.69, Z: -9.44, Yaw: -1.04, Scale: .82},
		{Model: "lantern_rope", X: -5.53, Z: -5.27, Yaw: math.Pi / 2, Scale: .89},
		{Model: "lantern_rope", X: 5.53, Z: -6.34, Yaw: math.Pi / 2, Scale: .93},
		// Keep the cross-canal span clear of the camera orbit on the bridge deck.
		{Model: "lantern_rope", Z: -13.22, Scale: 1.79},
	},
	"shrine": {
		{Model: "ema_rack", X: -4.11, Z: .14, Yaw: .63, Scale: 1.03},
		{Model: "ema_rack", X: 4.06, Z: -8.59, Yaw: -1.01, Scale: .89},
		{Model: "ema_rack", X: -4.85, Z: -17.21, Yaw: .75, Scale: .92},
		{Model: "lantern_rope", X: -3.92, Z: -4.91, Yaw: 1.57, Scale: .99},
		{Model: "lantern_rope", X: 4.08, Z: -3.69, Yaw: 1.57, Scale: .91},
	},
	"fjord": {
		{Model: "firewood_sled", X: -3.49, Z: .74, Yaw: -.36, Scale: 1.09},
		{Model: "firewood_sled", X: 4.58, Z: -9.46, Yaw: 1.15, Scale: .93},
		{Model: "firewood_sled", X: -5.87, Z: -22, Yaw: .36, Scale: .87},
	},
	"sun": {
		{Model: "amphorae", X: -4.36, Z: -1.41, Yaw: .32, Scale: 1.32},
		{Model: "amphorae", X: 3.62, Z: -4.14, Yaw: -.82, Scale: 1.14},
		{Model: "amphorae", X: 5.06, Z: -4.27, Yaw: -.31, Scale: .73},
		{Model: "amphorae", X: -4.59, Z: -13, Yaw: .77, Scale: 1.09},
		{Model: "souk", X: 7.68, Z: 2.18, Yaw: -1.67, Scale: 1.07},
	},
	"azure": {
		{Model: "pergola", X: -3.59, Z: -4.13, Yaw: 1.28, Scale: .9},
		{Model: "amphorae", X: -3.11, Z: -1.88, Yaw: .14, Scale: .92},
		{Model: "amphorae", X: 2.08, Z: -1.77, Yaw: -.41, Scale: .87},
		{Model: "amphorae", X: -3.62, Z: -13.7, Yaw: .57, Scale: 1.19},
	},
}
