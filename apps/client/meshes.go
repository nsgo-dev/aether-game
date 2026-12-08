package main

import (
	"math"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

type meshBuilder struct {
	m render3d.Mesh
}

func (b *meshBuilder) appendTransformed(src render3d.Mesh, xf math3d.Mat4) {
	base := uint32(len(b.m.Positions))
	for i := range src.Positions {
		p := xf.TransformPoint(src.Positions[i])
		n := xf.TransformDir(src.Normals[i]).Norm()
		b.m.Positions = append(b.m.Positions, p)
		b.m.Normals = append(b.m.Normals, n)
		if i < len(src.UVs) {
			b.m.UVs = append(b.m.UVs, src.UVs[i])
		} else {
			b.m.UVs = append(b.m.UVs, math3d.Vec2{})
		}
	}
	for _, idx := range src.Indices {
		b.m.Indices = append(b.m.Indices, base+idx)
	}
}

func (b *meshBuilder) addFrustum(y0, y1, r0, r1 float32, slices int, uvScaleY float32) {
	b.appendTransformed(frustumMesh(r0, r1, y1-y0, slices, uvScaleY), math3d.Translate(math3d.Vec3{Y: y0}))
}

func (b *meshBuilder) addBox(center, size math3d.Vec3) {
	b.appendTransformed(unitCubeMesh(), math3d.Translate(center).Mul(math3d.Scale(size)))
}

func (b *meshBuilder) addSphere(center, scale math3d.Vec3, stacks, slices int) {
	b.appendTransformed(unitSphereMesh(stacks, slices), math3d.Translate(center).Mul(math3d.Scale(scale)))
}

// frustumMesh builds a closed tapered cylinder/cone along Y from 0 to h.
func frustumMesh(r0, r1, h float32, slices int, uvScaleY float32) render3d.Mesh {
	var m render3d.Mesh
	if slices < 3 {
		slices = 3
	}
	if uvScaleY <= 0 {
		uvScaleY = 1
	}
	slope := (r0 - r1) / max(h, 0.001)
	base := uint32(len(m.Positions))
	for i := 0; i <= slices; i++ {
		u := float32(i) / float32(slices)
		ang := float64(u) * 2 * math.Pi
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		n := math3d.Vec3{X: ca, Y: slope, Z: sa}.Norm()

		m.Positions = append(m.Positions, math3d.Vec3{X: ca * r1, Y: h, Z: sa * r1})
		m.Normals = append(m.Normals, n)
		m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: 0})

		m.Positions = append(m.Positions, math3d.Vec3{X: ca * r0, Y: 0, Z: sa * r0})
		m.Normals = append(m.Normals, n)
		m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: uvScaleY})
	}
	for i := uint32(0); i < uint32(slices); i++ {
		t0 := base + i*2
		b0 := t0 + 1
		t1 := t0 + 2
		b1 := t0 + 3
		m.Indices = append(m.Indices, t0, t1, b0, t1, b1, b0)
	}
	addCap := func(y, rad float32, ny float32, flip bool) {
		if rad < 1e-4 {
			return
		}
		cIdx := uint32(len(m.Positions))
		m.Positions = append(m.Positions, math3d.Vec3{Y: y})
		m.Normals = append(m.Normals, math3d.Vec3{Y: ny})
		m.UVs = append(m.UVs, math3d.Vec2{X: 0.5, Y: 0.5})
		ring := uint32(len(m.Positions))
		for i := 0; i <= slices; i++ {
			u := float32(i) / float32(slices)
			ang := float64(u) * 2 * math.Pi
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			m.Positions = append(m.Positions, math3d.Vec3{X: ca * rad, Y: y, Z: sa * rad})
			m.Normals = append(m.Normals, math3d.Vec3{Y: ny})
			m.UVs = append(m.UVs, math3d.Vec2{X: 0.5 + ca*0.45, Y: 0.5 + sa*0.45})
		}
		for i := uint32(0); i < uint32(slices); i++ {
			if flip {
				m.Indices = append(m.Indices, cIdx, ring+i, ring+i+1)
			} else {
				m.Indices = append(m.Indices, cIdx, ring+i+1, ring+i)
			}
		}
	}
	addCap(h, r1, 1, false)
	addCap(0, r0, -1, true)
	return m
}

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

// sculptedColumnMesh builds a classical Mondstadt stone pillar with pedestal,
// tapered fluted shaft, neck molding, and square capital.
func sculptedColumnMesh() render3d.Mesh {
	var b meshBuilder
	// Stepped pedestal plinth
	b.addBox(math3d.Vec3{Y: 0.22}, math3d.Vec3{X: 1.38, Y: 0.44, Z: 1.38})
	b.addFrustum(0.44, 0.72, 0.62, 0.48, 12, 0.4)
	// Tapered fluted shaft
	b.addFrustum(0.72, 3.65, 0.46, 0.39, 12, 2.2)
	// Decorative capital
	b.addFrustum(3.65, 4.02, 0.40, 0.62, 12, 0.4)
	b.addBox(math3d.Vec3{Y: 4.18}, math3d.Vec3{X: 1.32, Y: 0.32, Z: 1.32})
	return b.m
}

// sculptedPortalArchMesh builds an ornate carved stone dungeon archway with
// twin pedestal columns and a curved Gothic stone arch spanning across the top.
func sculptedPortalArchMesh() render3d.Mesh {
	var b meshBuilder
	for _, sx := range [2]float32{-2.15, 2.15} {
		b.addBox(math3d.Vec3{X: sx, Y: 0.28}, math3d.Vec3{X: 1.25, Y: 0.56, Z: 1.25})
		b.addFrustum(0.56, 3.45, 0.44, 0.38, 10, 1.8)
		b.appendTransformed(frustumMesh(0.44, 0.38, 2.89, 10, 1.8), math3d.Translate(math3d.Vec3{X: sx, Y: 0.56}))
		b.addBox(math3d.Vec3{X: sx, Y: 3.60}, math3d.Vec3{X: 1.10, Y: 0.30, Z: 1.10})
	}
	// Clear duplicate center shaft added above; rebuild cleanly without center shaft.
	b = meshBuilder{}
	for _, sx := range [2]float32{-2.15, 2.15} {
		b.addBox(math3d.Vec3{X: sx, Y: 0.28}, math3d.Vec3{X: 1.22, Y: 0.56, Z: 1.22})
		b.appendTransformed(frustumMesh(0.42, 0.37, 2.90, 10, 1.8), math3d.Translate(math3d.Vec3{X: sx, Y: 0.56}))
		b.addBox(math3d.Vec3{X: sx, Y: 3.60}, math3d.Vec3{X: 1.08, Y: 0.30, Z: 1.08})
	}
	// Curved stone arch voussoirs spanning from x=-2.15 to x=+2.15.
	const archSegs = 9
	for i := range archSegs {
		t := (float64(i) + 0.5) / float64(archSegs)
		ang := math.Pi * (1.0 - t) // Pi -> 0
		ax := float32(math.Cos(ang)) * 2.15
		ay := 3.55 + float32(math.Sin(ang))*1.85
		rotZ := float32(ang - math.Pi/2)
		segLen := float32(0.88)
		if i == archSegs/2 {
			// Prominent carved keystone at the apex
			b.appendTransformed(unitCubeMesh(),
				math3d.Translate(math3d.Vec3{X: ax, Y: ay + 0.14}).Mul(math3d.Scale(math3d.Vec3{X: 0.72, Y: 0.96, Z: 0.96})))
		} else {
			b.appendTransformed(unitCubeMesh(),
				math3d.Translate(math3d.Vec3{X: ax, Y: ay}).Mul(math3d.RotateZ(rotZ)).Mul(math3d.Scale(math3d.Vec3{X: segLen, Y: 0.68, Z: 0.84})))
		}
	}
	return b.m
}

// crystalObeliskMesh builds a faceted hexagonal crystal prism (for Waypoints,
// Frost Crystals, and arcane shrines).
func crystalObeliskMesh() render3d.Mesh {
	var b meshBuilder
	b.appendTransformed(frustumMesh(0.01, 0.42, 0.55, 6, 1), math3d.Translate(math3d.Vec3{Y: -0.95}))
	b.appendTransformed(frustumMesh(0.42, 0.36, 0.90, 6, 1), math3d.Translate(math3d.Vec3{Y: -0.40}))
	b.appendTransformed(frustumMesh(0.36, 0.01, 0.65, 6, 1), math3d.Translate(math3d.Vec3{Y: 0.50}))
	return b.m
}

// sculptedTreeTrunkMesh builds a tapered organic tree trunk with flared roots and forked boughs.
func sculptedTreeTrunkMesh() render3d.Mesh {
	var b meshBuilder
	// Flared root base + gently tapering trunk
	b.addFrustum(0.0, 0.65, 0.58, 0.36, 8, 0.6)
	b.addFrustum(0.60, 3.15, 0.37, 0.22, 8, 1.8)
	// Two angled upper branches
	b.appendTransformed(frustumMesh(0.20, 0.10, 1.55, 7, 1.0),
		math3d.Translate(math3d.Vec3{Y: 2.45}).Mul(math3d.RotateZ(0.46)).Mul(math3d.RotateY(0.4)))
	b.appendTransformed(frustumMesh(0.18, 0.09, 1.40, 7, 1.0),
		math3d.Translate(math3d.Vec3{Y: 2.60}).Mul(math3d.RotateZ(-0.42)).Mul(math3d.RotateY(-0.6)))
	return b.m
}

// sculptedTreeCanopyMesh builds a layered painterly multi-cluster Genshin tree crown.
func sculptedTreeCanopyMesh() render3d.Mesh {
	var b meshBuilder
	clusters := []struct {
		pos   math3d.Vec3
		scale math3d.Vec3
	}{
		{math3d.Vec3{X: 0.0, Y: 4.35, Z: 0.0}, math3d.Vec3{X: 2.05, Y: 1.55, Z: 2.05}},
		{math3d.Vec3{X: -1.25, Y: 3.70, Z: 0.55}, math3d.Vec3{X: 1.45, Y: 1.15, Z: 1.45}},
		{math3d.Vec3{X: 1.20, Y: 3.80, Z: -0.45}, math3d.Vec3{X: 1.50, Y: 1.20, Z: 1.45}},
		{math3d.Vec3{X: 0.35, Y: 3.65, Z: 1.20}, math3d.Vec3{X: 1.35, Y: 1.10, Z: 1.35}},
		{math3d.Vec3{X: -0.45, Y: 3.75, Z: -1.15}, math3d.Vec3{X: 1.38, Y: 1.12, Z: 1.38}},
		{math3d.Vec3{X: 0.15, Y: 5.20, Z: -0.10}, math3d.Vec3{X: 1.25, Y: 0.95, Z: 1.25}},
	}
	for _, c := range clusters {
		b.addSphere(c.pos, c.scale, 10, 14)
	}
	return b.m
}

// cottageBodyMesh builds a Mondstadt half-timbered medieval house body with a
// deep stone foundation skirt so hillside cottages stay solidly grounded on slopes.
func cottageBodyMesh() render3d.Mesh {
	var b meshBuilder
	// Deep buried stone foundation skirt preventing slope float on steep hills
	b.addBox(math3d.Vec3{Y: -1.35}, math3d.Vec3{X: 5.75, Y: 2.85, Z: 4.75})
	// Ground stone-and-timber story
	b.addBox(math3d.Vec3{Y: 2.2}, math3d.Vec3{X: 5.6, Y: 4.4, Z: 4.6})
	// Slightly cantilevered upper Tudor story
	b.addBox(math3d.Vec3{Y: 4.55}, math3d.Vec3{X: 6.0, Y: 0.45, Z: 5.0})
	// Side chimney shaft
	b.addBox(math3d.Vec3{X: 2.4, Y: 5.2, Z: -1.2}, math3d.Vec3{X: 0.85, Y: 4.6, Z: 0.85})
	return b.m
}

// cottageRoofMesh builds a steep pitched medieval terracotta roof with generous eaves.
func cottageRoofMesh() render3d.Mesh {
	var m render3d.Mesh
	// Triangular prism roof spanning X in [-3.4, 3.4], Z in [-2.95, 2.95], ridge at Y = 7.45, eaves at Y = 4.65.
	const (
		halfX  = float32(3.45)
		halfZ  = float32(3.00)
		eaveY  = float32(4.62)
		ridgeY = float32(7.55)
	)
	addQuad := func(p0, p1, p2, p3 math3d.Vec3, uvW, uvH float32) {
		n := p1.Sub(p0).Cross(p2.Sub(p0)).Norm()
		base := uint32(len(m.Positions))
		m.Positions = append(m.Positions, p0, p1, p2, p3)
		m.Normals = append(m.Normals, n, n, n, n)
		m.UVs = append(m.UVs,
			math3d.Vec2{X: 0, Y: uvH},
			math3d.Vec2{X: uvW, Y: uvH},
			math3d.Vec2{X: uvW, Y: 0},
			math3d.Vec2{X: 0, Y: 0},
		)
		m.Indices = append(m.Indices, base, base+1, base+2, base, base+2, base+3)
	}
	addTri := func(p0, p1, p2 math3d.Vec3) {
		n := p1.Sub(p0).Cross(p2.Sub(p0)).Norm()
		base := uint32(len(m.Positions))
		m.Positions = append(m.Positions, p0, p1, p2)
		m.Normals = append(m.Normals, n, n, n)
		m.UVs = append(m.UVs, math3d.Vec2{X: 0, Y: 1}, math3d.Vec2{X: 1, Y: 1}, math3d.Vec2{X: 0.5, Y: 0})
		m.Indices = append(m.Indices, base, base+1, base+2)
	}
	// Front (+Z) slope
	addQuad(
		math3d.Vec3{X: -halfX, Y: eaveY, Z: halfZ},
		math3d.Vec3{X: halfX, Y: eaveY, Z: halfZ},
		math3d.Vec3{X: halfX, Y: ridgeY, Z: 0},
		math3d.Vec3{X: -halfX, Y: ridgeY, Z: 0},
		2.0, 1.5,
	)
	// Back (-Z) slope
	addQuad(
		math3d.Vec3{X: halfX, Y: eaveY, Z: -halfZ},
		math3d.Vec3{X: -halfX, Y: eaveY, Z: -halfZ},
		math3d.Vec3{X: -halfX, Y: ridgeY, Z: 0},
		math3d.Vec3{X: halfX, Y: ridgeY, Z: 0},
		2.0, 1.5,
	)
	// Left (-X) gable
	addTri(
		math3d.Vec3{X: -halfX, Y: eaveY, Z: -halfZ},
		math3d.Vec3{X: -halfX, Y: eaveY, Z: halfZ},
		math3d.Vec3{X: -halfX, Y: ridgeY, Z: 0},
	)
	// Right (+X) gable
	addTri(
		math3d.Vec3{X: halfX, Y: eaveY, Z: halfZ},
		math3d.Vec3{X: halfX, Y: eaveY, Z: -halfZ},
		math3d.Vec3{X: halfX, Y: ridgeY, Z: 0},
	)
	return m
}

// windmillTowerMesh builds the iconic Mondstadt stone windmill tower base.
func windmillTowerMesh() render3d.Mesh {
	var b meshBuilder
	b.addFrustum(0, 1.4, 3.2, 2.75, 10, 0.7)
	b.addFrustum(1.4, 11.2, 2.65, 1.85, 10, 3.6)
	b.addFrustum(11.0, 11.7, 2.15, 2.15, 10, 0.3)
	return b.m
}

// windmillSailMesh builds a 4-blade Mondstadt windmill sail rotor centered at origin in XY plane.
func windmillSailMesh() render3d.Mesh {
	var b meshBuilder
	b.addSphere(math3d.Vec3{}, math3d.Vec3{X: 0.55, Y: 0.55, Z: 0.65}, 8, 10)
	for i := range 4 {
		rot := math3d.RotateZ(float32(i) * (math.Pi / 2))
		// Wooden spar
		b.appendTransformed(unitCubeMesh(), rot.Mul(math3d.Translate(math3d.Vec3{Y: 3.1})).Mul(math3d.Scale(math3d.Vec3{X: 0.22, Y: 6.0, Z: 0.14})))
		// Canvas lattice sail
		b.appendTransformed(unitCubeMesh(), rot.Mul(math3d.Translate(math3d.Vec3{X: 0.55, Y: 3.6})).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: 4.5, Z: 0.06})))
	}
	return b.m
}

// fountainMesh builds an octagonal tiered Mondstadt Sanctuary Fountain.
func fountainMesh() render3d.Mesh {
	var b meshBuilder
	b.addFrustum(0.0, 0.42, 2.65, 2.55, 8, 0.3)
	b.addFrustum(0.42, 0.72, 2.35, 2.35, 8, 0.2)
	b.addFrustum(0.35, 1.85, 0.75, 0.52, 8, 0.9)
	b.addFrustum(1.85, 2.18, 1.35, 1.48, 8, 0.3)
	b.addFrustum(2.15, 3.25, 0.34, 0.14, 8, 0.8)
	return b.m
}

// chestMesh builds a vaulted fantasy treasure chest with arched barrel lid.
func chestMesh() render3d.Mesh {
	var b meshBuilder
	b.addBox(math3d.Vec3{Y: 0.26}, math3d.Vec3{X: 1.05, Y: 0.52, Z: 0.72})
	// Arched barrel lid along X axis
	b.appendTransformed(frustumMesh(0.36, 0.36, 1.08, 10, 1),
		math3d.Translate(math3d.Vec3{X: -0.54, Y: 0.52}).Mul(math3d.RotateZ(-math.Pi/2)))
	return b.m
}

// gliderWingMesh builds a swept feathered delta wind-glider wing pair.
func gliderWingMesh() render3d.Mesh {
	var b meshBuilder
	for _, side := range [2]float32{-1, 1} {
		// Primary upper swept pinion
		b.appendTransformed(unitCubeMesh(),
			math3d.Translate(math3d.Vec3{X: side * 0.88, Y: 0.12, Z: -0.10}).
				Mul(math3d.RotateZ(-side * 0.18)).
				Mul(math3d.RotateY(side * 0.28)).
				Mul(math3d.Scale(math3d.Vec3{X: 1.65, Y: 0.06, Z: 0.56})))
		// Secondary trailing feather vane
		b.appendTransformed(unitCubeMesh(),
			math3d.Translate(math3d.Vec3{X: side * 1.15, Y: 0.02, Z: -0.34}).
				Mul(math3d.RotateZ(-side * 0.10)).
				Mul(math3d.RotateY(side * 0.42)).
				Mul(math3d.Scale(math3d.Vec3{X: 1.30, Y: 0.05, Z: 0.38})))
		// Wingtip accent plume
		b.appendTransformed(frustumMesh(0.16, 0.02, 0.85, 6, 1),
			math3d.Translate(math3d.Vec3{X: side * 1.58, Y: 0.22, Z: -0.28}).
				Mul(math3d.RotateZ(-side * 1.32)).
				Mul(math3d.RotateY(side * 0.35)))
	}
	return b.m
}

// grassTuftMesh builds a stylized 3-blade crossed anime grass tuft for open-world meadows.
func grassTuftMesh() render3d.Mesh {
	var b meshBuilder
	for i := range 3 {
		ang := float32(i) * (math.Pi / 3)
		b.appendTransformed(frustumMesh(0.12, 0.01, 0.55, 4, 1),
			math3d.RotateY(ang).Mul(math3d.RotateZ(0.22)).Mul(math3d.Translate(math3d.Vec3{X: 0.08})))
	}
	return b.m
}

// bossColossusMesh builds a towering sculpted fantasy Boss silhouette (flared
// armored skirt, tapered torso, armored breastplate, winged pauldrons, helm).
func bossColossusMesh() render3d.Mesh {
	var b meshBuilder
	// Flared battle tassets / armored lower robe
	b.addFrustum(0.25, 1.55, 1.25, 0.72, 10, 1.0)
	// Tapered waist & heroic sculpted chest cuirass
	b.addFrustum(1.50, 2.75, 0.74, 1.18, 10, 1.0)
	// Swept shoulder pauldrons
	b.addSphere(math3d.Vec3{X: -1.28, Y: 2.68, Z: 0}, math3d.Vec3{X: 0.62, Y: 0.48, Z: 0.68}, 8, 10)
	b.addSphere(math3d.Vec3{X: 1.28, Y: 2.68, Z: 0}, math3d.Vec3{X: 0.62, Y: 0.48, Z: 0.68}, 8, 10)
	// Armored arms & gauntlets
	b.appendTransformed(frustumMesh(0.28, 0.34, 1.35, 8, 1), math3d.Translate(math3d.Vec3{X: -1.42, Y: 1.32}).Mul(math3d.RotateZ(-0.14)))
	b.appendTransformed(frustumMesh(0.28, 0.34, 1.35, 8, 1), math3d.Translate(math3d.Vec3{X: 1.42, Y: 1.32}).Mul(math3d.RotateZ(0.14)))
	// Sculpted horned/crowned Sovereign helm
	b.addFrustum(2.72, 3.05, 0.48, 0.38, 10, 0.4)
	b.addSphere(math3d.Vec3{Y: 3.38}, math3d.Vec3{X: 0.56, Y: 0.64, Z: 0.58}, 10, 12)
	b.appendTransformed(frustumMesh(0.16, 0.02, 0.78, 6, 1), math3d.Translate(math3d.Vec3{X: -0.34, Y: 3.72}).Mul(math3d.RotateZ(0.32)))
	b.appendTransformed(frustumMesh(0.16, 0.02, 0.78, 6, 1), math3d.Translate(math3d.Vec3{X: 0.34, Y: 3.72}).Mul(math3d.RotateZ(-0.32)))
	return b.m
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
// for ethereal translucent Genshin Domain portal curtains and glowing halo flares.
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

// distantMountainRingMesh builds a sweeping Dragonspine-inspired mountain range
// ringing the far horizon so aerial perspective fog creates vast open-world depth.
func distantMountainRingMesh(innerR, outerR float32, segments int) render3d.Mesh {
	var m render3d.Mesh
	const rings = 3
	for r := 0; r <= rings; r++ {
		rf := float32(r) / float32(rings)
		rad := innerR + (outerR-innerR)*rf
		for s := 0; s <= segments; s++ {
			sf := float32(s) / float32(segments)
			ang := float64(sf) * 2 * math.Pi
			x := float32(math.Cos(ang)) * rad
			z := float32(math.Sin(ang)) * rad
			ridge := float32(math.Abs(math.Sin(ang*4.0+0.4))*11.5 + math.Abs(math.Cos(ang*7.0-0.8))*6.5 + 4.5)
			y := float32(-3.0)
			if r == 1 {
				y = ridge * 0.58
			} else if r == 2 {
				y = ridge
			} else if r == 3 {
				y = ridge * 0.35
			}
			m.Positions = append(m.Positions, math3d.Vec3{X: x, Y: y, Z: z})
			m.UVs = append(m.UVs, math3d.Vec2{X: sf * 12, Y: rf})
		}
	}
	stride := uint32(segments + 1)
	for r := uint32(0); r < uint32(rings); r++ {
		for s := uint32(0); s < uint32(segments); s++ {
			a := r*stride + s
			b := a + stride
			c := b + 1
			d := a + 1
			m.Indices = append(m.Indices, a, d, c, a, c, b)
		}
	}
	_ = m.GenerateNormals(true, 0)
	return m
}

// mountainPeakMesh builds a sculpted individual alpine mountain peak with
// faceted ridges so distant horizon ranges look poetic against the cloud sky
// instead of a stretched continuous grey wall.
func mountainPeakMesh() render3d.Mesh {
	var b meshBuilder
	// Main summit + two flanking shoulder ridges
	b.addFrustum(0, 26.0, 24.0, 1.2, 7, 1)
	b.appendTransformed(frustumMesh(16.0, 0.8, 17.5, 6, 1), math3d.Translate(math3d.Vec3{X: -14.0, Z: 4.0}))
	b.appendTransformed(frustumMesh(15.0, 0.8, 15.0, 6, 1), math3d.Translate(math3d.Vec3{X: 13.0, Z: -3.0}))
	return b.m
}

// lanternPostMesh builds a charming Mondstadt Sanctuary Plaza lamp post.
func lanternPostMesh() render3d.Mesh {
	var b meshBuilder
	b.addFrustum(0.0, 0.35, 0.24, 0.18, 8, 0.4)
	b.addFrustum(0.35, 3.15, 0.08, 0.06, 8, 2.0)
	b.addBox(math3d.Vec3{X: 0.26, Y: 3.05}, math3d.Vec3{X: 0.56, Y: 0.08, Z: 0.08})
	return b.m
}

// bossBladeMesh builds a colossal sculpted runic greatsword held by the Boss.
func bossBladeMesh() render3d.Mesh {
	var b meshBuilder
	b.addFrustum(0.0, 0.55, 0.08, 0.09, 8, 1)
	b.addBox(math3d.Vec3{Y: 0.58}, math3d.Vec3{X: 0.72, Y: 0.14, Z: 0.18})
	b.appendTransformed(frustumMesh(0.24, 0.16, 2.35, 4, 1), math3d.Translate(math3d.Vec3{Y: 0.65}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 1.0, Z: 0.32})))
	b.appendTransformed(frustumMesh(0.16, 0.01, 0.75, 4, 1), math3d.Translate(math3d.Vec3{Y: 3.00}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 1.0, Z: 0.32})))
	return b.m
}
