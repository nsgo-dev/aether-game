package world

import (
	"math"

	"github.com/nsgo-dev/game/pkg/world3d"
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
		put("river_punt", .15, -9, -.23, 1)
		put("river_punt", -1.2, -16, .27, .8)
		for _, s := range []float32{-1, 1} {
			walk("slate_walk", s*7, -2.5, 4)
			put("tea_pavilion", s*8, -19, -s*.43, .94)
			put("canal_house", s*12, -3, -s*1.15, 1)
			put("canal_house", s*12, -10, -s*1.16, 1.06)
			put("canal_house", s*19, -16, -s*.57, 1.24)
			put("canal_house", s*19, -6, -s*.57, .89)
			put("flower_cherry", s*19, 3, .45, .88)
			put("flower_cherry", s*15, -16, 0, .77)
			for i := range 4 {
				put("stone_light", s*4.85, -2-float32(i)*4.5, 0, .72)
			}
		}
	case "shrine":
		walk("slate_walk", 0, 2.5, 5)
		put("hill_pagoda", -6.8, -28, .32, .84)
		put("tea_pavilion", 2, -24, 0, 1.08)
		put("tea_pavilion", 13, -22, -.46, 1.12)
		put("vermilion_gate", 0, -6, 0, 1.14)
		put("vermilion_gate", 0, -17, 0, .83)
		put("vermilion_gate", 10, -14, -.63, .72)
		for _, s := range []float32{-1, 1} {
			for i := range 6 {
				put("stone_light", s*3.54, -2.5-3.5*float32(i), 0, .86)
				put("flower_cherry", s*(8+float32(i%2)*2.2), 2-4.3*float32(i), .7*float32(i), .62+.12*float32(i%3))
				put("cypress", s*(16+float32(i%3)*2.6), -5.6*float32(i), 0, 1.28)
			}
		}
	case "fjord":
		walk("wood_walk", 0, 2.5, 5)
		put("timber_hall", 0, -26, 0, .96)
		for _, s := range []float32{-1, 1} {
			for i := range 3 {
				put("red_cabin", s*(9.8+float32(i)*1.9), -5-9*float32(i), -s*(.72-.21*float32(i)), .94+.06*s)
			}
			for i := range 9 {
				put("snow_spruce", s*(18.4+float32(i%3)*2.2), 5-4.4*float32(i), float32(i), .79+.14*float32(i%4))
			}
			for i := range 4 {
				put("snow_spruce", s*(5.7+float32(i%2)*2.26), 2-9*float32(i), .21, .69+.11*float32(i))
				put("lantern", s*2.72, -5-5*float32(i), 0, .95)
			}
		}
	case "sun":
		walk("gold_walk", 0, 2.5, 7)
		put("sun_gate", 0, -19, 0, 1.12)
		put("sun_pyramid", -14, -33, 0, .94)
		put("sun_pyramid", 14, -32, .26, .79)
		for _, s := range []float32{-1, 1} {
			for i := range 4 {
				put("lotus_column", s*4.65, -2-4.2*float32(i), 0, .93)
				put("date_palm", s*(10+float32(i%2)*3), 1-5*float32(i), float32(i), 1+.23*float32(i%2))
			}
		}
	case "azure":
		walk("tile_walk", -2.5, 2.5, 4)
		put("azure_dome", -4, -24, 0, 1.27)
		put("sail_mill", 1.8, -12, 0, .84)
		put("sail_mill", -19, -29, .16, 1.15)
		for i := range 4 {
			z := -3 - float32(i)*7.9
			put("white_villa", -10, z, .51, .96)
			put("cypress", -6.5, z+3.5, 0, .74)
			put("bougainvillea", -5.36, z, .5*math.Pi, .91)
			if i < 3 {
				put("white_villa", -19, z, .62, 1.12)
			}
		}
		put("azure_dome", -22, 6, .54, 1.03)
		put("cypress", 3.3, -3, 0, .65)
		put("bougainvillea", 1.5, -2, 0, .73)
	}
	return layout
}

// DistrictRoof returns the walkable envelope of a closed building. Open pavilions and the centre of the temple gate remain passable.
func DistrictRoof(hm *world3d.Heightmap, x, z float32) (float32, bool) {
	i := DistrictAt(x, z)
	if i < 0 {
		return 0, false
	}
	spot := FastTravelSpots[i]
	var top float32
	found := false
	for _, b := range DistrictLayouts[spot.ID] {
		dx, dz := (x-spot.X-b.X)/b.Scale, (z-spot.Z-b.Z)/b.Scale
		if dx < -15 || dx > 15 || dz < -15 || dz > 15 {
			continue
		}
		sn, cs := math.Sincos(float64(b.Yaw))
		u := float32(math.Abs(float64(dx)*cs - float64(dz)*sn))
		v := float32(math.Abs(float64(dx)*sn + float64(dz)*cs))
		var h float32
		switch b.Model {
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
