package main

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// Keep the key to camera left when inspecting the back of an outfit.
// Daylight, weather and the party's combat flashes don't belong in a fitting room.
func portraitLight(yaw float32) render3d.ToonLight {
	s, c := math.Sincos(float64(yaw))
	return render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: math3d.Vec3{X: float32(.56*c - .63*s), Y: -.54, Z: float32(-.56*s - .63*c)}.Norm(),
			Color:     math3d.Vec3{X: 1, Y: .91, Z: .83},
			Intensity: .94,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: .54, Y: .65, Z: .91},
			Intensity: .48,
		},
	}
}

// The dial sits behind the model, so sleeves and hair can cross its rim.
// Bake all the brass strokes into one mesh, including the twelve hour marks.
func studioDialMesh() render3d.Mesh {
	var m render3d.Mesh
	polar := func(a, r float64) math3d.Vec3 {
		s, c := math.Sincos(a)
		return math3d.Vec3{X: float32(c * r), Y: float32(s * r)}
	}
	quad := func(a, b, c, d math3d.Vec3) {
		i := uint32(len(m.Positions))
		for _, p := range [4]math3d.Vec3{a, b, c, d} {
			m.Positions = append(m.Positions, p)
			m.Normals = append(m.Normals, math3d.Vec3{Z: 1})
			m.UVs = append(m.UVs, math3d.Vec2{X: .5 + .4*p.X, Y: .5 - .4*p.Y})
		}
		m.Indices = append(m.Indices, i, i+1, i+2, i, i+2, i+3)
	}
	arc := func(a, b, inner, outer float64) {
		quad(polar(a, inner), polar(a, outer), polar(b, outer), polar(b, inner))
	}
	const step = 2 * math.Pi / 192
	for i := range 192 {
		a := float64(i) * step
		arc(a, a+step, .992, 1)
		arc(a, a+step, .936, .939)
		if i%16 >= 2 && i%16 < 14 {
			arc(a, a+step, 1.108, 1.111)
		}
		if i%16 == 0 {
			length := .084
			if i%48 == 0 {
				length = .152
			}
			quad(polar(a, 1.05-length), polar(a-.024, 1.05), polar(a, 1.05+length), polar(a+.024, 1.05))
		} else if i%2 == 0 {
			end := 1.033
			if i%4 == 0 {
				end = 1.069
			}
			arc(a-.003, a+.003, 1.013, end)
		}
	}
	return m
}

func (r *toonRenderer) drawStudio(yaw float32) {
	// Compensate for parallax from the off-centre camera on wide screens.
	var x float32
	if vp := r.lobbyViewport; vp.Width >= lobbyStackWidth && vp.Height > 0 {
		x = -1.05 * float32(math.Tan(cameraFOV/2)) * float32(lobbySheetWidth/vp.Height)
	}
	dial := math3d.RotateY(yaw).Mul(math3d.Translate(math3d.Vec3{X: x, Y: 1.19, Z: -1.05}))
	r.envDraws = append(r.envDraws,
		toonchar.EnvDraw{Mesh: r.discMesh, Material: r.matAstralFloor, Transform: translateScaleMat4(0, .002, 0, 1.38, 1, 1.38), Blend: toonchar.EnvOpaque},
		toonchar.EnvDraw{Mesh: r.studioDial, Material: r.matStudioBrass, Transform: dial, Blend: toonchar.EnvAlpha},
	)
}

// Swatches are sRGB, but the shader multiplies texture samples in linear space.
func dyeLinear(hex uint32) [3]float32 {
	rgb := hexToRGB3(hex)
	for i, c := range rgb {
		if c <= .04045 {
			rgb[i] = c / 12.92
		} else {
			rgb[i] = float32(math.Pow((float64(c)+.055)/1.055, 2.4))
		}
	}
	return rgb
}

// Both character views use the same materials for the original mesh and
// dyed parts. Keep a soft glint on hair and let the painted eyes carry their highlights.
func portraitMaterial(role toonchar.VRMPartRole, flatFace bool, tex, ramp *render3d.GPUTexture, tint [3]float32, outline float32) render3d.ToonMaterial {
	m := render3d.DefaultToonMaterial()
	m.BaseColorFactor = [4]float32{tint[0], tint[1], tint[2], 1}
	m.BaseColorTexture = tex
	m.RampTexture = ramp
	m.ShadowColor = [3]float32{.7, .65, .8}
	m.RimColor = [3]float32{.10, .13, .18}
	m.RimThreshold = .81
	m.RimSmoothness = .14
	m.SpecularColor = [3]float32{}
	if flatFace {
		m.ShadowColor = [3]float32{.8, .46, .46}
		m.RimColor = [3]float32{}
	}
	if role == toonchar.VRMPartHair {
		outline = 0
		m.RimColor = [3]float32{.18, .21, .34}
		m.RimThreshold = .69
		m.SpecularColor = [3]float32{.072, .067, .098}
		m.SpecularPower = 18
		m.SpecularThreshold = .48
		m.SpecularSmoothness = .35
	}
	m.OutlineWidth = outline
	m.OutlineColor = [4]float32{.12, .09, .18, 1}
	m.OutlineClipSpace = outline > 0
	return m
}
