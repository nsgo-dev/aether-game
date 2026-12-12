package main

import (
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (r *toonRenderer) appendDistricts(dst *[]staticProp) {
	add := func(p staticProp) { *dst = append(*dst, p) }
	for _, s := range world.FastTravelSpots[world.FirstDistrict:] {
		for _, obj := range world.DistrictLayouts[s.ID] {
			x, z := s.X+obj.X, s.Z+obj.Z
			y := world.GroundHeight(r.terrain, x, z)
			size := obj.Scale
			scale := math3d.Vec3{X: size, Y: size, Z: size}
			pitch := float32(0)
			path := strings.HasSuffix(obj.Model, "_walk")
			if path {
				// Each tile spans one grid cell along the road, including the two sloping shrine approaches.
				dy := world.GroundHeight(r.terrain, x, z-2.5) - world.GroundHeight(r.terrain, x, z+2.5)
				pitch = float32(math.Atan2(float64(dy), 5))
				scale.Z = float32(math.Hypot(5, float64(dy)) / 5)
			}
			if obj.Model == "moon_bridge" {
				y = world.GroundHeight(r.terrain, x+6, z)
			}
			if obj.Model == "river_punt" {
				y, _, _ = world.WaterSurfaceAt(r.terrain, x, z)
			}
			xf := composeNodeMat(x, y, z, pitch, obj.Yaw, 0, scale)
			radius, reach := float32(10)*size, float32(96)
			switch obj.Model {
			case "sun_pyramid", "hill_pagoda", "timber_hall", "azure_dome", "sail_mill", "sun_gate":
				radius, reach = 21*size, 180
			case "stone_light", "lantern", "river_punt":
				radius, reach = 4*size, 62
			}
			addStaticWorldProp(add, r.field[obj.Model], x, y, z, radius, reach, xf, !path)
			if obj.Model == "flower_cherry" {
				r.hubSakuraAnchors = append(r.hubSakuraAnchors, math3d.Vec3{X: x, Y: y + 5*size, Z: z})
			}
		}
	}
}

// Map silhouettes use the same local coordinates as the road and building meshes.
func drawDistrictPlan(d *core.Drawing, spot world.FastTravelSpot, scale float32, project func(float32, float32) (float32, float32)) {
	for _, obj := range world.DistrictLayouts[spot.ID] {
		x, z := spot.X+obj.X, spot.Z+obj.Z
		color := uint32(0x916756)
		w, h := float32(2.7)*obj.Scale, float32(2.5)*obj.Scale
		switch obj.Model {
		case "flower_cherry", "date_palm", "cypress", "snow_spruce":
			sx, sy := project(x, z)
			tint := uint32(0x487768)
			if obj.Model == "flower_cherry" {
				tint = 0xf79db8
			}
			d.BeginPath().Arc(sx, sy, max(1, 1.72*scale*obj.Scale), 0, 2*math.Pi, false).ClosePath().SetFillColor(core.RGB(tint)).Fill()
			continue
		case "stone_light", "lantern", "bougainvillea":
			continue
		case "sun_pyramid":
			w, h, color = 10*obj.Scale, 10*obj.Scale, 0xb57732
		case "sun_gate", "vermilion_gate":
			w, h, color = 4, .8, 0xb04429
		case "white_villa", "azure_dome", "sail_mill":
			color = 0x3369bc
		case "lotus_column", "river_punt":
			w, h = 1, 1
		case "moon_bridge":
			w, h, color = 6, 1.45, 0x967563
		case "snow_fence", "sea_wall", "embankment":
			w, h = 2.5*obj.Scale, .3
		case "timber_quay":
			w, h, color = 5, 2, 0xe8ba78
		case "wood_walk", "slate_walk", "gold_walk", "tile_walk":
			w, h, color = 2, 2.5, 0xffe6af
		}
		sn, cs := math.Sincos(float64(obj.Yaw))
		d.BeginPath()
		for i, corner := range [4][2]float32{{-w, -h}, {w, -h}, {w, h}, {-w, h}} {
			u, v := corner[0], corner[1]
			px, py := project(x+u*float32(cs)+v*float32(sn), z+v*float32(cs)-u*float32(sn))
			if i == 0 {
				d.MoveTo(px, py)
			} else {
				d.LineTo(px, py)
			}
		}
		d.ClosePath().SetFillColor(core.RGB(color)).Fill()
	}
}

// Small enamel travel badges stay legible at every map zoom.
func drawDistrictBadge(d *core.Drawing, x, y float32, id string) {
	d.BeginPath().Arc(x, y, 12, 0, 2*math.Pi, false).ClosePath().SetFillColor(core.RGB(0x152947)).Fill()
	d.SetStrokeColor(aeGoldText).SetLineWidth(1.5).Stroke()
	line := func(col uint32, width float32, points ...float32) {
		d.BeginPath().MoveTo(x+points[0], y+points[1])
		for i := 2; i < len(points); i += 2 {
			d.LineTo(x+points[i], y+points[i+1])
		}
		d.SetStrokeColor(core.RGB(col)).SetLineWidth(width).Stroke()
	}
	const ivory = 0xffedbf
	switch id {
	case "canal":
		line(ivory, 2, -7, -3, 0, -6, 7, -3)
		line(ivory, 1.6, -4, 3, -4, -2, 4, -2, 4, 3)
		line(0x64e8e3, 2, -7, 4, -3, 5, 2, 4, 7, 5)
	case "shrine":
		line(0xff8768, 2.4, -5, 7, -4, -5, 4, -5, 5, 7)
		line(0xff8768, 2, -7, -1, 7, -1)
		line(ivory, 2, -8, -6, 0, -5, 8, -6)
	case "fjord":
		line(ivory, 2, -7, 1, 0, -7, 7, 1)
		line(0xf99b81, 2, -5, 0, -5, 5, 5, 5, 5, 0)
		line(ivory, 2, 0, 1, 0, 6)
	case "sun":
		line(0xffc459, 2, -8, 5, 0, -6, 8, 5, -8, 5)
		line(ivory, 1.5, 0, -6, 2, 5)
	case "azure":
		d.BeginPath().Arc(x, y, 5, math.Pi, 2*math.Pi, false).ClosePath().SetFillColor(core.RGB(0x77bfff)).Fill()
		line(ivory, 2, -5, 1, -5, 6, 5, 6, 5, 1)
		line(ivory, 2, -7, 0, 7, 0)
		line(ivory, 1.5, 0, -8, 0, -5)
	}
}

func (a *clientApp) travelToDistrict(i int) {
	if a.session == nil {
		return
	}
	if err := a.session.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + uint8(i)}); err == nil {
		a.worldMapOpen.Set(false)
		a.teleportOpen.Set(false)
	}
}

func (a *clientApp) districtButtons() []core.Node {
	var buttons []core.Node
	for i := world.FirstDistrict; i < len(world.FastTravelSpots); i++ {
		spot := world.FastTravelSpots[i]
		buttons = append(buttons, base.Button{
			TestID:  "worldmap-travel-" + spot.ID,
			OnPress: func(core.PressEvent) { a.travelToDistrict(i) },
			Style:   core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter, Background: core.RGBA(0x253860, .92), BorderWidth: 1, BorderColor: core.RGBA(0xe8c77a, .43), CornerRadius: 10, Padding: core.Symmetric(5, 9)},
			Children: []core.Node{
				core.Canvas{Label: spot.Name, Style: core.Style{Width: core.Pt(27), Height: core.Pt(27)}, Draw: func(d *core.Drawing, size core.Size) {
					drawDistrictBadge(d, float32(size.Width)/2, float32(size.Height)/2, spot.ID)
				}},
				core.Text{Content: spot.Name, Style: core.Style{Color: aeIvory, FontSize: 12, FontWeight: core.FontWeightBold, FlexGrow: 1}},
				core.Text{Content: spot.Subtitle, Style: core.Style{Color: aeGoldText, FontSize: 10.5}},
			},
		})
	}
	return buttons
}

// Cache two-metre water spans once so rotating or zooming the minimap never resamples the height field.
type shorelineSpan struct{ left, right, z float32 }

var districtShorelines = func() map[string][]shorelineSpan {
	result := make(map[string][]shorelineSpan)
	terrain := mapTerrain
	for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
		for _, body := range world.WaterBodies {
			if math.Hypot(float64(body.X-spot.X), float64(body.Z-spot.Z)) > float64(body.Radius)+135 {
				continue
			}
			for z := body.Z - body.Radius; z <= body.Z+body.Radius; z += 2 {
				var start float32
				active := false
				for x := body.X - body.Radius; x <= body.X+body.Radius+2; x += 2 {
					_, _, wet := world.WaterSurfaceAt(terrain, x, z)
					if wet && !active {
						start = x
					}
					if !wet && active {
						result[spot.ID] = append(result[spot.ID], shorelineSpan{start - 1, x - 1, z})
					}
					active = wet
				}
			}
		}
	}
	return result
}()
