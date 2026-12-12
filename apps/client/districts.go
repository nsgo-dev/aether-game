package main

import (
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func pavingHalfWidth(model string) float32 {
	if model == "tile_walk" {
		return 1.25
	}
	return 2
}

// Each five-metre run follows two heightmap cells. Split only at grade changes so flat streets keep one draw per run.
func pavingTransforms(terrain *world3d.Heightmap, x, z, halfWidth float32) []math3d.Mat4 {
	height := func(at float32) float32 {
		return max(world.GroundHeight(terrain, x-halfWidth, at), world.GroundHeight(terrain, x, at), world.GroundHeight(terrain, x+halfWidth, at))
	}
	a, m, b := height(z-2.5), height(z), height(z+2.5)
	segment := func(center, length, lo, hi float32) math3d.Mat4 {
		dy := lo - hi
		return composeNodeMat(x, (lo+hi)*.5, center, float32(math.Atan2(float64(dy), float64(length))), 0, 0, math3d.Vec3{X: 1, Y: 1, Z: float32(math.Hypot(float64(length), float64(dy))) / 5})
	}
	if math.Abs(float64(m-(a+b)*.5)) < .002 {
		return []math3d.Mat4{segment(z, 5, a, b)}
	}
	return []math3d.Mat4{segment(z-1.25, 2.5, a, m), segment(z+1.25, 2.5, m, b)}
}

type districtMotion uint8

const (
	millSails districtMotion = iota + 1
	mooredPunt
)

// Evaluate from the rest transform so culling, camera switches and frame rate cannot change the phase.
func (motion districtMotion) pose(rest math3d.Mat4, seconds float32) math3d.Mat4 {
	t := float64(seconds)
	phase := float64(rest[12])*.37 + float64(rest[14])*.23
	switch motion {
	case millSails:
		// An integrated gust changes angular velocity without reversing the sails.
		angle := phase + .48*t + .13*math.Sin(.8*t+phase)
		return rest.Mul(math3d.RotateZ(float32(math.Remainder(angle, 2*math.Pi))))
	case mooredPunt:
		swell := t*1.65 + phase
		ripple := t*2.31 - phase
		rest[13] += float32(.034*math.Sin(swell) + .009*math.Sin(ripple))
		return rest.Mul(math3d.RotateX(float32(.015 * math.Cos(swell)))).Mul(math3d.RotateZ(float32(.031 * math.Sin(ripple))))
	}
	return rest
}

func millHub(tower math3d.Mat4) math3d.Mat4 {
	return tower.Mul(math3d.Translate(math3d.Vec3{Y: 6.95, Z: 2.62}))
}

func (r *toonRenderer) appendDistricts(dst *[]staticProp) {
	add := func(p staticProp) { *dst = append(*dst, p) }
	for _, s := range world.FastTravelSpots[world.FirstDistrict:] {
		for _, obj := range streetDetails[s.ID] {
			x, z := s.X+obj.X, s.Z+obj.Z
			y := world.GroundHeight(r.terrain, x, z)
			if obj.Model == "lantern_rope" && s.ID == "canal" && obj.X == 0 {
				y = world.GroundHeight(r.terrain, x+6, z)
			}
			size := obj.Scale
			xf := composeNodeMat(x, y, z, 0, obj.Yaw, 0, math3d.Vec3{X: size, Y: size, Z: size})
			addStaticWorldProp(add, r.field[obj.Model], x, y, z, 6*size, 72, xf, true)
			r.groundContact(add, obj.Model, x, y, z, obj.Yaw, size)
		}
		for _, obj := range world.DistrictLayouts[s.ID] {
			x, z := s.X+obj.X, s.Z+obj.Z
			y := world.GroundHeight(r.terrain, x, z)
			size := obj.Scale
			scale := math3d.Vec3{X: size, Y: size, Z: size}
			if strings.HasSuffix(obj.Model, "_walk") {
				for _, xf := range pavingTransforms(r.terrain, x, z, pavingHalfWidth(obj.Model)) {
					addStaticWorldProp(add, r.field[obj.Model], x, xf[13], xf[14], 6, 96, xf, false)
				}
				continue
			}
			if obj.Model == "moon_bridge" {
				y = world.GroundHeight(r.terrain, x+6, z)
			}
			if obj.Model == "river_punt" {
				y, _, _ = world.WaterSurfaceAt(r.terrain, x, z)
			}
			xf := composeNodeMat(x, y, z, 0, obj.Yaw, 0, scale)
			radius, reach := float32(10)*size, float32(96)
			switch obj.Model {
			case "sun_pyramid", "hill_pagoda", "timber_hall", "azure_dome", "sail_mill", "sun_gate":
				radius, reach = 21*size, 180
			case "stone_light", "lantern", "river_punt":
				radius, reach = 4*size, 62
			}
			if obj.Model == "sail_mill" {
				// The rotor GLB has its origin on the tower bearing in local coordinates.
				hub := millHub(xf)
				addStaticWorldProp(func(p staticProp) { p.motion = millSails; add(p) }, r.field["sail_rotor"], hub[12], hub[13], hub[14], 4.7*size, reach, hub, true)
			}
			emit := add
			if obj.Model == "river_punt" {
				emit = func(p staticProp) { p.motion = mooredPunt; add(p) }
			}
			addStaticWorldProp(emit, r.field[obj.Model], x, y, z, radius, reach, xf, true)
			r.groundContact(add, obj.Model, x, y, z, obj.Yaw, size)
			if obj.Model == "flower_cherry" {
				r.hubSakuraAnchors = append(r.hubSakuraAnchors, math3d.Vec3{X: x, Y: y + 5*size, Z: z})
			}
		}
	}
}

// Small street furnishings are visual only. All walking surfaces and building walls stay in the shared world layout.
var streetDetails = map[string][]world.DistrictProp{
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

// A soft occlusion footprint anchors contact points even outside the directional shadow cascade.
func (r *toonRenderer) groundContact(add func(staticProp), model string, x, y, z, yaw, scale float32) {
	var w, d float32
	switch model {
	case "canal_house", "red_cabin", "white_villa", "azure_dome", "sail_mill", "tea_pavilion":
		w, d = 5, 4.45
	case "timber_hall", "hill_pagoda":
		w, d = 6.3, 6.91
	case "snow_spruce", "flower_cherry", "date_palm", "cypress":
		w, d = 2.89, 2.89
	case "stone_light", "lotus_column", "lantern", "amphorae":
		w, d = 1.51, 1.34
	case "tea_stand", "firewood_sled", "ema_rack", "pergola", "souk":
		w, d = 2.79, 1.55
	default:
		return
	}
	w *= scale
	d *= scale
	sn, cs := math.Sincos(float64(yaw))
	gradient := func(u, v float32) float32 {
		dx, dz := float32(cs)*u+float32(sn)*v, float32(cs)*v-float32(sn)*u
		rise := world.GroundHeight(r.terrain, x+dx, z+dz) - world.GroundHeight(r.terrain, x-dx, z-dz)
		return float32(math.Atan2(float64(rise), 2*math.Hypot(float64(u), float64(v))))
	}
	xf := math3d.Translate(math3d.Vec3{X: x, Y: y + .052, Z: z}).Mul(math3d.RotateY(yaw)).Mul(math3d.RotateZ(gradient(w*.45, 0))).Mul(math3d.RotateX(-gradient(0, d*.45))).Mul(math3d.Scale(math3d.Vec3{X: w, Y: 1, Z: d}))
	add(makeStaticProp(x, y, z, max(w, d), 69, r.discMesh, r.matShadowSoft, xf, toonchar.EnvAlpha, false))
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
		case "tile_walk", "wood_walk", "slate_walk", "shrine_walk", "gold_walk":
			w, h, color = pavingHalfWidth(obj.Model), 2.5, 0xffe6af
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
