package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// torusMesh builds a 3D ring lying in the XY plane (facing +Z), ideal for
// glowing dungeon portals, Boss astrolabe halos, and arcane spell rings.
func torusMesh(majorR, minorR float32, segs, sides int) render3d.Mesh {
	var m render3d.Mesh
	for i := 0; i <= segs; i++ {
		u := float32(i) / float32(segs)
		theta := float64(u) * 2 * math.Pi
		ct, st := float32(math.Cos(theta)), float32(math.Sin(theta))
		for j := 0; j <= sides; j++ {
			v := float32(j) / float32(sides)
			phi := float64(v) * 2 * math.Pi
			cp, sp := float32(math.Cos(phi)), float32(math.Sin(phi))
			r := majorR + minorR*cp
			pos := math3d.Vec3{X: r * ct, Y: r * st, Z: minorR * sp}
			n := math3d.Vec3{X: cp * ct, Y: cp * st, Z: sp}.Norm()
			m.Positions = append(m.Positions, pos)
			m.Normals = append(m.Normals, n)
			m.UVs = append(m.UVs, math3d.Vec2{X: u * 3, Y: v})
		}
	}
	stride := uint32(sides + 1)
	for i := uint32(0); i < uint32(segs); i++ {
		for j := uint32(0); j < uint32(sides); j++ {
			a := i*stride + j
			b := a + stride
			c := b + 1
			d := a + 1
			m.Indices = append(m.Indices, a, b, c, a, c, d)
		}
	}
	return m
}

// slashCrescentMesh builds a swept 3D anime weapon slash crescent arc in the XZ plane.
func slashCrescentMesh() render3d.Mesh {
	var m render3d.Mesh
	const segs = 14
	for i := 0; i <= segs; i++ {
		u := float32(i) / float32(segs)
		ang := -math.Pi*0.65 + float64(u)*math.Pi*1.3
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		taper := float32(math.Sin(float64(u) * math.Pi))
		outerR := float32(1.45)
		innerR := outerR - 0.52*taper

		m.Positions = append(m.Positions,
			math3d.Vec3{X: ca * innerR, Y: 0, Z: sa * innerR},
			math3d.Vec3{X: ca * outerR, Y: 0.08 * taper, Z: sa * outerR},
		)
		m.Normals = append(m.Normals, math3d.Vec3Up(), math3d.Vec3Up())
		m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: 0}, math3d.Vec2{X: u, Y: 1})
	}
	for i := uint32(0); i < uint32(segs); i++ {
		a := i * 2
		b := a + 1
		c := a + 2
		d := a + 3
		m.Indices = append(m.Indices, a, c, b, b, c, d)
	}
	return m
}

// verticalDiscMesh builds a double-sided upright circular disc in the XY plane
// for ethereal translucent dungeon portal curtains and glowing halo flares.
func verticalDiscMesh(segments int) render3d.Mesh {
	n := math3d.Vec3{Z: 1}
	m := render3d.Mesh{
		Positions: []math3d.Vec3{{}},
		Normals:   []math3d.Vec3{n},
		UVs:       []math3d.Vec2{{X: 0.5, Y: 0.5}},
	}
	for i := 0; i <= segments; i++ {
		ang := float64(i) * (2 * math.Pi / float64(segments))
		x := float32(math.Cos(ang))
		y := float32(math.Sin(ang))
		m.Positions = append(m.Positions, math3d.Vec3{X: x, Y: y})
		m.Normals = append(m.Normals, n)
		m.UVs = append(m.UVs, math3d.Vec2{X: 0.5 + x*0.5, Y: 0.5 - y*0.5})
	}
	for i := uint32(1); i <= uint32(segments); i++ {
		m.Indices = append(m.Indices, 0, i, i+1)
	}
	return m
}
