package main

import (
	"image"
	"image/color"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

type districtGate struct {
	frame *render3d.GPUMesh
	veil  *toonchar.EnvMaterial
}

// The same enamel colors identify a route from either side and on the compass.
func districtGateColor(id string) uint32 {
	switch id {
	case "canal":
		return 0x66ebd8
	case "shrine":
		return 0xffa7bd
	case "fjord":
		return 0x9ef5b6
	case "sun":
		return 0xffcc62
	default:
		return 0x8fcaff
	}
}

// Each frame is one opaque mesh with flat normals and one palette lookup per face.
var gatePalette = [...]color.RGBA{
	{28, 43, 69, 255}, {247, 177, 61, 255}, {253, 237, 199, 255},
	{24, 127, 133, 255}, {208, 49, 29, 255}, {66, 86, 120, 255},
	{80, 241, 204, 255}, {203, 127, 52, 255}, {28, 96, 190, 255},
}

func gateTexture() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, len(gatePalette), 1))
	for i, c := range gatePalette {
		img.SetRGBA(i, 0, c)
	}
	return img
}

// Keep the silhouette stationary while the ink, petals, aurora, sand or tide turns inside it.
func gateVeil(id string) image.Image {
	const size = 160
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := districtGateColor(id)
	tint := [3]float64{float64(c>>16) / 255, float64(c>>8&255) / 255, float64(c&255) / 255}
	for y := range size {
		for x := range size {
			u, v := (float64(x)+.5)*2/size-1, (float64(y)+.5)*2/size-1
			r := math.Hypot(u, v)
			if r >= 1 {
				continue
			}
			a := math.Atan2(v, u)
			var pattern float64
			switch id {
			case "canal":
				pattern = math.Cos(25*r + 3*math.Sin(2*a+6*r) + 2*a)
			case "shrine":
				pattern = math.Cos(14 * (r - .43 - .19*math.Cos(5*a)))
			case "fjord":
				pattern = math.Sin(16*v + 4*math.Cos(4*u) + 1.3*math.Sin(9*u))
			case "sun":
				pattern = math.Cos(24*a - 8*r)
			case "azure":
				pattern = math.Cos(4*a + 18*r)
			}
			glow := smoothstep64(.52, 1, pattern) * smoothstep64(.06, .38, r)
			rim := 1 - smoothstep64(.008, .075, math.Abs(r-.85))
			col := mixRGB([3]float64{.05, .09, .22}, tint, .34+.35*r+.38*glow)
			col = mixRGB(col, [3]float64{1, .96, .74}, rim+.7*smoothstep64(.98, 1, pattern)*glow)
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], (.56+.22*glow+.31*rim)*(1-smoothstep64(.89, 1, r))))
		}
	}
	return img
}

func districtGateMesh(id string) render3d.Mesh {
	const (
		ink = iota
		gold
		ivory
		jade
		red
		slate
		ice
		ochre
		blue
	)
	var m render3d.Mesh
	quad := func(col int, a, b, c, d math3d.Vec3) {
		i := uint32(len(m.Positions))
		n := b.Sub(a).Cross(c.Sub(a)).Norm()
		uv := math3d.Vec2{X: (float32(col) + .5) / float32(len(gatePalette)), Y: .5}
		m.Positions = append(m.Positions, a, b, c, d)
		m.Normals = append(m.Normals, n, n, n, n)
		m.UVs = append(m.UVs, uv, uv, uv, uv)
		m.Indices = append(m.Indices, i, i+1, i+2, i, i+2, i+3)
	}
	// Sweep a rectangular section between two points, tapering the ends independently.
	beam := func(col int, x, y, u, v, w1, w2, depth float32) {
		dir := math3d.Vec3{X: y - v, Y: u - x}.Norm()
		a, b := math3d.Vec3{X: x, Y: y}, math3d.Vec3{X: u, Y: v}
		r, s := dir.Scale(w1*.5), dir.Scale(w2*.5)
		corners := [4]math3d.Vec3{a.Sub(r), b.Sub(s), b.Add(s), a.Add(r)}
		z := math3d.Vec3{Z: depth * .5}
		for i, p := range corners {
			q := corners[(i+1)%4]
			quad(col, p.Sub(z), q.Sub(z), q.Add(z), p.Add(z))
		}
		quad(col, corners[0].Add(z), corners[1].Add(z), corners[2].Add(z), corners[3].Add(z))
		quad(col, corners[3].Sub(z), corners[2].Sub(z), corners[1].Sub(z), corners[0].Sub(z))
	}
	bar := func(col int, x, y, width, height, depth float32) {
		beam(col, x-width*.5, y, x+width*.5, y, height, height, depth)
	}
	arch := func(col int, y, r, w, d float32, segments int) {
		x0, y0 := r, y
		for i := 1; i <= segments; i++ {
			angle := float64(i) * math.Pi / 16
			x1, y1 := r*float32(math.Cos(angle)), y+r*float32(math.Sin(angle))
			beam(col, x0, y0, x1, y1, w, w, d)
			x0, y0 = x1, y1
		}
	}
	bar(slate, 0, -.28, 3.5, .72, 1.24)
	bar(gold, 0, .085, 3.22, .04, 1.06)
	for _, side := range []float32{-1, 1} {
		x := side * 1.34
		bar(ink, x, .21, .69, .31, .76)
		bar(gold, x, .4, .58, .09, .66)
		switch id {
		case "canal":
			bar(red, x, 1.86, .32, 2.9, .4)
			bar(jade, x, 3.05, .64, .32, .69)
			bar(gold, x, 2.84, .44, .10, .49)
			// Swept tile eaves, hanging lanterns and tassels.
			beam(jade, 0, 3.99, side*1.42, 3.55, .54, .29, 1.1)
			beam(jade, side*1.37, 3.55, side*2.08, 3.82, .32, .08, 1.12)
			beam(gold, side*1.39, 3.39, side*2.08, 3.77, .055, .055, 1.14)
			bar(ink, side*1.76, 3.33, .045, .5, .05)
			beam(red, side*1.76, 2.82, side*1.76, 3.19, .26, .34, .32)
			bar(gold, side*1.76, 2.84, .27, .06, .34)
			bar(red, side*1.76, 2.69, .06, .24, .07)
		case "shrine":
			beam(red, x, .43, side*1.19, 3.8, .34, .28, .36)
			bar(ink, x, .62, .38, .39, .39)
			beam(ink, side*1.36, 3.86, side*2.06, 4.05, .26, .13, .69)
			beam(red, side*1.36, 3.66, side*1.96, 3.86, .21, .09, .48)
		case "fjord":
			beam(slate, x, .45, side*1.48, 2.86, .53, .68, .65)
			beam(slate, side*1.48, 2.84, side*1.29, 3.74, .68, .12, .65)
			beam(ink, side*1.44, 2.86, 0, 3.95, .54, .33, .55)
			beam(ice, side*1.5, 3, 0, 4.11, .07, .07, .59)
			for _, y := range []float32{1, 1.81, 2.62} {
				for _, k := range []float32{-1, 1} {
					beam(ice, side*1.41, y-.24, side*1.41+k*.15, y, .05, .05, .68)
					beam(ice, side*1.41, y+.24, side*1.41+k*.15, y, .05, .05, .68)
				}
			}
		case "sun":
			beam(ochre, side*1.58, .23, side*1.49, 3.52, .95, .62, .8)
			bar(gold, side*1.49, 3.49, .85, .22, .92)
			bar(blue, side*1.49, 3.28, .67, .14, .84)
			bar(gold, side*1.53, 1.78, .19, 2.65, .83)
			bar(blue, side*1.53, 1.78, .08, 2.49, .86)
			for i := range 3 {
				bar(gold, side*(.88-float32(i)*.09), 3.58-float32(i)*.14, 1-float32(i)*.2, .1, .72)
			}
		case "azure":
			bar(ivory, x, 1.32, .45, 1.79, .5)
			bar(blue, x, 2.14, .66, .19, .64)
			bar(gold, x, 2.01, .55, .07, .57)
			bar(blue, x, .55, .51, .15, .56)
		}
	}
	switch id {
	case "canal":
		bar(red, 0, 3.24, 3.26, .29, .55)
		bar(gold, 0, 3.4, 3.01, .09, .86)
		bar(ink, 0, 3.27, 1.06, .39, .89)
		bar(gold, 0, 4.25, .86, .1, .4)
	case "shrine":
		bar(red, 0, 3.02, 3.38, .19, .34)
		bar(red, 0, 3.67, 2.84, .26, .48)
		bar(ink, 0, 3.87, 2.84, .24, .68)
		bar(gold, 0, 3.35, .47, .65, .52)
		bar(ink, 0, 3.35, .36, .56, .54)
	case "fjord":
		beam(ice, 0, 3.44, 0, 3.91, .03, .47, .7)
		beam(ice, 0, 3.91, 0, 4.33, .47, .03, .7)
	case "sun":
		bar(ink, 0, 3.39, 2.49, .53, .6)
		arch(gold, 3.65, .36, .16, .78, 32)
		arch(red, 3.65, .15, .3, .8, 32)
	case "azure":
		arch(ivory, 2.18, 1.34, .46, .54, 16)
		arch(blue, 2.18, 1.57, .16, .6, 16)
		arch(gold, 2.18, 1.13, .06, .58, 16)
		bar(ivory, 0, 3.57, .39, .66, .69)
		bar(blue, 0, 3.59, .2, .34, .72)
	}
	return m
}

func (r *toonRenderer) appendDistrictPortals(f *viewFrustum, focus math3d.Vec3, t float32) {
	for _, g := range world.DistrictPortals {
		dx, dz := g.X-focus.X, g.Z-focus.Z
		if dx*dx+dz*dz > 120*120 {
			continue
		}
		y := world.GroundHeight(r.terrain, g.X, g.Z)
		gate := r.districtGates[g.District-world.FirstDistrict]
		base := math3d.Translate(math3d.Vec3{X: g.X, Y: y, Z: g.Z}).Mul(math3d.RotateY(g.Yaw))
		if dx*dx+dz*dz < shadowHalfBox*shadowHalfBox && len(r.shadowCasters) < 64 {
			r.shadowCasters = append(r.shadowCasters, shadowCaster{mesh: gate.frame, transform: base})
		}
		if !f.intersectsSphere(g.X, y+2, g.Z, 3.3) {
			continue
		}
		veil := base.Mul(math3d.Translate(math3d.Vec3{Y: 1.56})).Mul(math3d.Scale(math3d.Vec3{X: 1.17, Y: 1.52, Z: 1})).Mul(math3d.RotateZ(t*.38 + float32(g.District)))
		r.envDraws = append(r.envDraws,
			toonchar.EnvDraw{Mesh: gate.frame, Material: r.matGateFrame, Transform: base, Blend: toonchar.EnvOpaque},
			toonchar.EnvDraw{Mesh: r.vDiscMesh, Material: gate.veil, Transform: veil, Blend: toonchar.EnvAlpha},
		)
	}
}
