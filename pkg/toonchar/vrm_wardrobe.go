package toonchar

import (
	"image"
	"image/color"
	"math"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// VRMOutfitPalette holds the 6-color painterly palette for a Genshin-style
// fantasy outfit rendered on the VRM anime heroine via the unified cel-shader.
type VRMOutfitPalette struct {
	TopRGB   [3]uint8
	SkirtRGB [3]uint8
	CloakRGB [3]uint8
	TrimRGB  [3]uint8
	GemRGB   [3]uint8
	ShoeRGB  [3]uint8
}

// VRMWardrobeMeshes holds the smooth, curved, skinned fantasy anime meshes
// fitted to the 18-bone VRM humanoid rig so every outfit, garment, accessory,
// and weapon renders through the same cel-shading pipeline as the VRM face & hair.
type VRMWardrobeMeshes struct {
	Dress      render3d.SkinnedMesh
	Boots      render3d.SkinnedMesh
	Helm       render3d.SkinnedMesh
	Pauldrons  render3d.SkinnedMesh
	Cloak      render3d.SkinnedMesh
	BeltBrooch render3d.SkinnedMesh
	Weapons    map[string]render3d.SkinnedMesh
}

// vrmMeshBuilder builds smooth multi-joint skinned meshes bound to VRMJointCount.
type vrmMeshBuilder struct {
	m render3d.SkinnedMesh
}

func (b *vrmMeshBuilder) build() render3d.SkinnedMesh {
	b.m.JointCount = VRMJointCount
	return b.m
}

func (b *vrmMeshBuilder) addVert(pos, norm math3d.Vec3, u, v float32, j0, j1 uint16, w0, w1 float32) uint32 {
	idx := uint32(len(b.m.Positions))
	b.m.Positions = append(b.m.Positions, pos)
	b.m.Normals = append(b.m.Normals, norm.Norm())
	b.m.UVs = append(b.m.UVs, math3d.Vec2{X: u, Y: v})
	b.m.Joints = append(b.m.Joints, [4]uint16{j0, j1, 0, 0})
	b.m.Weights = append(b.m.Weights, math3d.Vec4{X: w0, Y: w1})
	return idx
}

func (b *vrmMeshBuilder) addTri(a, bIdx, c uint32) {
	b.m.Indices = append(b.m.Indices, a, bIdx, c)
}

type vrmRing struct {
	cx, y, cz float32
	rx, rz    float32
	v         float32
	pleatAmp  float32
	pleatFreq float32
	j0, j1    uint16
	w0, w1    float32
	// Optional front-dip or back-drop vertical scallop along angle
	frontDip float32
	backDip  float32
}

// addSmoothLoft builds a smooth, optionally pleated and double-sided elliptical loft.
func (b *vrmMeshBuilder) addSmoothLoft(rings []vrmRing, slices int, doubleSided bool, closeTop, closeBottom bool) {
	if len(rings) < 2 || slices < 6 {
		return
	}
	emitShell := func(inset float32, flip bool) {
		base := uint32(len(b.m.Positions))
		stride := uint32(slices + 1)
		for ri, rg := range rings {
			rx := max(rg.rx-inset, 0.004)
			rz := max(rg.rz-inset, 0.004)
			for s := 0; s <= slices; s++ {
				u := float32(s) / float32(slices)
				// ang=0 at +X, pi/2 at +Z (front), pi at -X, 3pi/2 at -Z (back)
				ang := float64(u) * 2 * math.Pi
				ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
				pleat := float32(1.0)
				if rg.pleatAmp > 0 && rg.pleatFreq > 0 {
					pleat = 1.0 + rg.pleatAmp*float32(math.Cos(ang*float64(rg.pleatFreq)))
				}
				yOff := float32(0)
				if rg.frontDip != 0 && sa > 0 {
					yOff -= rg.frontDip * sa * sa
				}
				if rg.backDip != 0 && sa < 0 {
					yOff -= rg.backDip * sa * sa
				}
				pos := math3d.Vec3{
					X: rg.cx + ca*rx*pleat,
					Y: rg.y + yOff,
					Z: rg.cz + sa*rz*pleat,
				}
				slopeY := float32(0)
				if ri > 0 && ri < len(rings)-1 {
					dr := (rings[ri+1].rx - rings[ri-1].rx) * 0.5
					dy := (rings[ri-1].y - rings[ri+1].y) * 0.5
					if math.Abs(float64(dy)) > 1e-4 {
						slopeY = dr / dy
					}
				}
				n := math3d.Vec3{X: ca / max(rx, 0.01), Y: slopeY, Z: sa / max(rz, 0.01)}.Norm()
				if flip {
					n = n.Scale(-1)
				}
				b.addVert(pos, n, u, rg.v, rg.j0, rg.j1, rg.w0, rg.w1)
			}
		}
		for ri := uint32(0); ri < uint32(len(rings)-1); ri++ {
			for s := uint32(0); s < uint32(slices); s++ {
				t0 := base + ri*stride + s
				t1 := t0 + 1
				b0 := t0 + stride
				b1 := b0 + 1
				if flip {
					b.addTri(t0, b0, t1)
					b.addTri(t1, b0, b1)
				} else {
					b.addTri(t0, t1, b0)
					b.addTri(t1, b1, b0)
				}
			}
		}
	}
	emitShell(0, false)
	if doubleSided {
		emitShell(0.004, true)
	}
	addCap := func(rg vrmRing, ny float32, flip bool) {
		cIdx := b.addVert(math3d.Vec3{X: rg.cx, Y: rg.y, Z: rg.cz}, math3d.Vec3{Y: ny}, 0.5, rg.v, rg.j0, rg.j1, rg.w0, rg.w1)
		start := uint32(len(b.m.Positions))
		for s := 0; s <= slices; s++ {
			u := float32(s) / float32(slices)
			ang := float64(u) * 2 * math.Pi
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			b.addVert(math3d.Vec3{X: rg.cx + ca*rg.rx, Y: rg.y, Z: rg.cz + sa*rg.rz}, math3d.Vec3{Y: ny}, u, rg.v, rg.j0, rg.j1, rg.w0, rg.w1)
		}
		for s := uint32(0); s < uint32(slices); s++ {
			if flip {
				b.addTri(cIdx, start+s, start+s+1)
			} else {
				b.addTri(cIdx, start+s+1, start+s)
			}
		}
	}
	if closeTop {
		addCap(rings[0], 1, false)
	}
	if closeBottom {
		addCap(rings[len(rings)-1], -1, true)
	}
}

// addArmTube builds a smooth tapered sleeve or gauntlet along the X axis (T-pose arm).
func (b *vrmMeshBuilder) addArmTube(x0, x1, yC, zC, r0, r1, v0, v1 float32, slices int, j0, j1 uint16, w0, w1 float32, doubleSided bool) {
	rings := 6
	emit := func(inset float32, flip bool) {
		base := uint32(len(b.m.Positions))
		stride := uint32(slices + 1)
		for ri := 0; ri <= rings; ri++ {
			t := float32(ri) / float32(rings)
			x := x0 + (x1-x0)*t
			// Gentle sleeve flare near the wrist end (t > 0.75)
			flare := float32(1.0)
			if t > 0.72 {
				ft := (t - 0.72) / 0.28
				flare = 1.0 + 0.22*ft*ft
			}
			r := max((r0+(r1-r0)*t)*flare-inset, 0.004)
			v := v0 + (v1-v0)*t
			for s := 0; s <= slices; s++ {
				u := float32(s) / float32(slices)
				ang := float64(u) * 2 * math.Pi
				ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
				pos := math3d.Vec3{X: x, Y: yC + ca*r, Z: zC + sa*r}
				n := math3d.Vec3{Y: ca, Z: sa}.Norm()
				if flip {
					n = n.Scale(-1)
				}
				b.addVert(pos, n, u, v, j0, j1, w0, w1)
			}
		}
		dirFlip := (x1 < x0) != flip
		for ri := uint32(0); ri < uint32(rings); ri++ {
			for s := uint32(0); s < uint32(slices); s++ {
				a := base + ri*stride + s
				a1 := a + 1
				c := a + stride
				c1 := c + 1
				if dirFlip {
					b.addTri(a, c, a1)
					b.addTri(a1, c, c1)
				} else {
					b.addTri(a, a1, c)
					b.addTri(a1, c1, c)
				}
			}
		}
	}
	emit(0, false)
	if doubleSided {
		emit(0.003, true)
	}
}

// addCurvedPatch emits a smooth, optionally double-sided parametric grid surface.
func (b *vrmMeshBuilder) addCurvedPatch(
	rows, cols int,
	eval func(u, v float32) (pos, norm math3d.Vec3, texU, texV float32, j0, j1 uint16, w0, w1 float32),
	thickness float32,
) {
	emit := func(off float32, flip bool) {
		base := uint32(len(b.m.Positions))
		stride := uint32(cols + 1)
		for r := 0; r <= rows; r++ {
			v := float32(r) / float32(rows)
			for c := 0; c <= cols; c++ {
				u := float32(c) / float32(cols)
				pos, norm, tu, tv, j0, j1, w0, w1 := eval(u, v)
				n := norm.Norm()
				p := pos.Add(n.Scale(off))
				if flip {
					n = n.Scale(-1)
				}
				b.addVert(p, n, tu, tv, j0, j1, w0, w1)
			}
		}
		for r := uint32(0); r < uint32(rows); r++ {
			for c := uint32(0); c < uint32(cols); c++ {
				a := base + r*stride + c
				a1 := a + 1
				d := a + stride
				d1 := d + 1
				if flip {
					b.addTri(a, d, a1)
					b.addTri(a1, d, d1)
				} else {
					b.addTri(a, a1, d)
					b.addTri(a1, d1, d)
				}
			}
		}
	}
	emit(0, false)
	if thickness > 0 {
		emit(-thickness, true)
	}
}

// addTubePath sweeps a smooth circular/diamond cross-section along a 3D spine curve.
func (b *vrmMeshBuilder) addTubePath(
	pts []math3d.Vec3,
	radiiX, radiiZ []float32,
	vCoords []float32,
	slices int,
	joint uint16,
	closeEnds bool,
) {
	if len(pts) < 2 || slices < 3 {
		return
	}
	base := uint32(len(b.m.Positions))
	stride := uint32(slices + 1)
	var prevRight math3d.Vec3
	for i, p := range pts {
		var tangent math3d.Vec3
		switch {
		case i == 0:
			tangent = pts[1].Sub(pts[0]).Norm()
		case i == len(pts)-1:
			tangent = pts[i].Sub(pts[i-1]).Norm()
		default:
			tangent = pts[i+1].Sub(pts[i-1]).Norm()
		}
		ref := math3d.Vec3{Z: 1}
		if math.Abs(float64(tangent.Dot(ref))) > 0.90 {
			ref = math3d.Vec3{X: 1}
		}
		right := ref.Cross(tangent).Norm()
		if i > 0 && right.Dot(prevRight) < 0 {
			right = right.Scale(-1)
		}
		prevRight = right
		fwd := tangent.Cross(right).Norm()

		rx, rz := radiiX[i], radiiZ[i]
		vv := vCoords[i]
		for s := 0; s <= slices; s++ {
			u := float32(s) / float32(slices)
			ang := float64(u) * 2 * math.Pi
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			radial := right.Scale(ca * rx).Add(fwd.Scale(sa * rz))
			n := right.Scale(ca / max(rx, 0.002)).Add(fwd.Scale(sa / max(rz, 0.002))).Norm()
			b.addVert(p.Add(radial), n, u, vv, joint, 0, 1, 0)
		}
	}
	for i := uint32(0); i < uint32(len(pts)-1); i++ {
		for s := uint32(0); s < uint32(slices); s++ {
			a := base + i*stride + s
			a1 := a + 1
			c := a + stride
			c1 := c + 1
			b.addTri(a, c, a1)
			b.addTri(a1, c, c1)
		}
	}
	if closeEnds {
		// End cap at tip and pommel
		capEnd := func(idx int, flip bool) {
			p := pts[idx]
			var tan math3d.Vec3
			if idx == 0 {
				tan = pts[0].Sub(pts[1]).Norm()
			} else {
				tan = pts[idx].Sub(pts[idx-1]).Norm()
			}
			cIdx := b.addVert(p, tan, 0.5, vCoords[idx], joint, 0, 1, 0)
			ringStart := base + uint32(idx)*stride
			for s := uint32(0); s < uint32(slices); s++ {
				if flip {
					b.addTri(cIdx, ringStart+s+1, ringStart+s)
				} else {
					b.addTri(cIdx, ringStart+s, ringStart+s+1)
				}
			}
		}
		capEnd(0, false)
		capEnd(len(pts)-1, true)
	}
}

// addDiamondGem builds a crisp faceted octahedron star crystal bound to joint.
func (b *vrmMeshBuilder) addDiamondGem(center, half math3d.Vec3, joint uint16, uMid, vMid float32) {
	top := center.Add(math3d.Vec3{Y: half.Y})
	bot := center.Add(math3d.Vec3{Y: -half.Y})
	eq := [4]math3d.Vec3{
		center.Add(math3d.Vec3{X: half.X}),
		center.Add(math3d.Vec3{Z: half.Z}),
		center.Add(math3d.Vec3{X: -half.X}),
		center.Add(math3d.Vec3{Z: -half.Z}),
	}
	emitTri := func(a, bP, c math3d.Vec3) {
		n := bP.Sub(a).Cross(c.Sub(a)).Norm()
		i0 := b.addVert(a, n, uMid, vMid, joint, 0, 1, 0)
		i1 := b.addVert(bP, n, uMid+0.02, vMid+0.02, joint, 0, 1, 0)
		i2 := b.addVert(c, n, uMid-0.02, vMid+0.02, joint, 0, 1, 0)
		b.addTri(i0, i1, i2)
	}
	for i := range 4 {
		nxt := (i + 1) % 4
		emitTri(top, eq[nxt], eq[i])
		emitTri(bot, eq[i], eq[nxt])
	}
}

// BuildVRMWardrobeMeshes constructs all smooth, cel-shaded fantasy RPG garments,
// boots, filigree tiara, petal pauldrons, flowing cape, waist sash ribbons, and
// 7 sculpted anime weapons fitted cleanly to the 18-bone VRM humanoid skeleton.
func BuildVRMWardrobeMeshes(rig *RigBundle) VRMWardrobeMeshes {
	jpos := func(idx int) math3d.Vec3 {
		if rig == nil || idx < 0 || idx >= len(rig.RestWorld) {
			return math3d.Vec3{}
		}
		return rig.RestWorld[idx].TransformPoint(math3d.Vec3{})
	}
	headPos := jpos(VRMHead)
	rHandPos := jpos(VRMRightHand)

	return VRMWardrobeMeshes{
		Dress:      buildVRMDressMesh(),
		Boots:      buildVRMBootsMesh(),
		Helm:       buildVRMTiaraMesh(headPos),
		Pauldrons:  buildVRMPauldronsMesh(),
		Cloak:      buildVRMCloakMesh(),
		BeltBrooch: buildVRMBeltSashMesh(),
		Weapons: map[string]render3d.SkinnedMesh{
			"sword":  buildVRMWeaponMesh(rHandPos, "sword"),
			"astral": buildVRMWeaponMesh(rHandPos, "astral"),
			"frost":  buildVRMWeaponMesh(rHandPos, "frost"),
			"staff":  buildVRMWeaponMesh(rHandPos, "staff"),
			"hammer": buildVRMWeaponMesh(rHandPos, "hammer"),
			"bow":    buildVRMWeaponMesh(rHandPos, "bow"),
			"dagger": buildVRMWeaponMesh(rHandPos, "dagger"),
		},
	}
}

// buildVRMDressMesh builds a sculpted Genshin-style anime fantasy bodice,
// high filigree collar, 12-pleat A-line skirt, split swallowtail coat-tails,
// and detached flared forearm sleeves fitted directly over Body_00_SKIN.
func buildVRMDressMesh() render3d.SkinnedMesh {
	var b vrmMeshBuilder

	// 1. Fitted Fantasy Bodice + High Collar (Y=1.435 down to Y=0.955).
	// Cross-sections trace the measured Body_00_SKIN contours with +0.015m cloth clearance
	// so the dress hugs the anime hourglass waist & chest with zero skin poke-through.
	bodiceRings := []vrmRing{
		// Sculpted stand collar hugging neck base
		{y: 1.448, cz: -0.022, rx: 0.056, rz: 0.058, v: 0.02, j0: VRMUpperChest, j1: VRMNeck, w0: 0.65, w1: 0.35},
		{y: 1.418, cz: -0.018, rx: 0.085, rz: 0.068, v: 0.06, j0: VRMUpperChest, w0: 1.0},
		// Shoulders / collarbone yoke
		{y: 1.385, cz: -0.014, rx: 0.168, rz: 0.078, v: 0.11, j0: VRMUpperChest, w0: 1.0},
		{y: 1.340, cz: -0.008, rx: 0.172, rz: 0.095, v: 0.16, j0: VRMUpperChest, w0: 1.0},
		// Sculpted upper bust & chest
		{y: 1.280, cz: 0.014, rx: 0.158, rz: 0.126, v: 0.22, j0: VRMUpperChest, j1: VRMChest, w0: 0.55, w1: 0.45},
		{y: 1.220, cz: 0.032, rx: 0.148, rz: 0.132, v: 0.28, j0: VRMChest, w0: 1.0},
		// Cinched anime hourglass waist
		{y: 1.160, cz: 0.044, rx: 0.122, rz: 0.104, v: 0.33, j0: VRMChest, j1: VRMSpine, w0: 0.45, w1: 0.55},
		{y: 1.100, cz: 0.038, rx: 0.126, rz: 0.102, v: 0.38, j0: VRMSpine, j1: VRMHips, w0: 0.60, w1: 0.40},
		// Basque hip flare meeting the pleated skirt waistband
		{y: 1.035, cz: 0.016, rx: 0.158, rz: 0.116, v: 0.42, j0: VRMHips, j1: VRMSpine, w0: 0.75, w1: 0.25},
		{y: 0.965, cz: 0.004, rx: 0.184, rz: 0.124, v: 0.45, j0: VRMHips, w0: 1.0},
	}
	b.addSmoothLoft(bodiceRings, 32, false, false, true)

	// 2. Flowing Multi-Pleat Genshin Anime A-Line Skirt (Y=1.01 down to Y=0.58).
	// Double-sided with 12 graceful vertical pleats and gentle scalloped hem.
	skirtRings := []vrmRing{
		{y: 1.010, cz: 0.010, rx: 0.170, rz: 0.120, v: 0.46, pleatAmp: 0.012, pleatFreq: 12, j0: VRMHips, w0: 1.0},
		{y: 0.935, cz: 0.002, rx: 0.198, rz: 0.140, v: 0.52, pleatAmp: 0.025, pleatFreq: 12, j0: VRMHips, w0: 1.0},
		{y: 0.850, cz: -0.002, rx: 0.232, rz: 0.172, v: 0.59, pleatAmp: 0.042, pleatFreq: 12, j0: VRMHips, w0: 1.0},
		{y: 0.755, cz: -0.005, rx: 0.268, rz: 0.206, v: 0.66, pleatAmp: 0.056, pleatFreq: 12, j0: VRMHips, w0: 1.0},
		{y: 0.655, cz: -0.008, rx: 0.302, rz: 0.238, v: 0.72, pleatAmp: 0.068, pleatFreq: 12, j0: VRMHips, w0: 1.0, backDip: 0.035},
		{y: 0.575, cz: -0.010, rx: 0.324, rz: 0.258, v: 0.77, pleatAmp: 0.075, pleatFreq: 12, j0: VRMHips, w0: 1.0, backDip: 0.045},
	}
	b.addSmoothLoft(skirtRings, 40, true, false, false)

	// 3. Graceful Split Swallowtail Back Coat-Tails (draping behind skirt down to knee level Y=0.38).
	for _, side := range [2]float32{-1, 1} {
		b.addCurvedPatch(8, 5, func(u, v float32) (math3d.Vec3, math3d.Vec3, float32, float32, uint16, uint16, float32, float32) {
			// Taper width toward a pointed swallowtail tip at v=1
			taper := float32(1.0) - 0.58*v*v
			angCenter := -math.Pi/2 + float64(side)*0.42*(1.0-0.18*float64(v))
			angSpan := 0.52 * float64(taper)
			ang := angCenter + float64(u-0.5)*angSpan
			rx := 0.205 + 0.145*v
			rz := 0.148 + 0.145*v
			// Pointed swallowtail hem curve
			tipDrop := 0.065 * (1.0 - float32(math.Abs(float64(u-0.5))*2.0)) * v
			y := 0.96 - 0.52*v - tipDrop
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			pos := math3d.Vec3{
				X: ca * rx,
				Y: y,
				Z: -0.008 + sa*rz,
			}
			norm := math3d.Vec3{X: ca, Y: 0.12, Z: sa}.Norm()
			return pos, norm, 0.2 + u*0.6, 0.50 + v*0.27, VRMHips, 0, 1, 0
		}, 0.004)
	}

	// 4. Sculpted Fantasy Cap Sleeves (upper arm) + Flared Detached Forearm Cuffs (Genshin silhouette).
	// Measured arm rest axis: Y=1.380, Z=-0.028, r≈0.035..0.040.
	b.addArmTube(0.145, 0.275, 1.380, -0.025, 0.056, 0.048, 0.79, 0.88, 16, VRMLeftUpperArm, 0, 1, 0, true)
	b.addArmTube(-0.145, -0.275, 1.380, -0.025, 0.056, 0.048, 0.79, 0.88, 16, VRMRightUpperArm, 0, 1, 0, true)
	// Flared fantasy forearm cuffs / bracer sleeves
	b.addArmTube(0.385, 0.545, 1.380, -0.026, 0.042, 0.046, 0.84, 0.99, 16, VRMLeftLowerArm, 0, 1, 0, true)
	b.addArmTube(-0.385, -0.545, 1.380, -0.026, 0.042, 0.046, 0.84, 0.99, 16, VRMRightLowerArm, 0, 1, 0, true)

	return b.build()
}

// buildVRMBootsMesh builds sleek mid-calf Genshin fantasy RPG boots fitted over
// the exact measured VRM lower legs and feet, replacing the modern sneakers.
func buildVRMBootsMesh() render3d.SkinnedMesh {
	var b vrmMeshBuilder
	for _, side := range []struct {
		sign float32
		leg  uint16
		foot uint16
	}{
		{1, VRMLeftLowerLeg, VRMLeftFoot},
		{-1, VRMRightLowerLeg, VRMRightFoot},
	} {
		cx := side.sign * 0.088
		// Boot shaft from flared gilded upper-calf cuff down to ankle & foot instep
		rings := []vrmRing{
			// Flared scalloped top cuff (v=0..0.15 gets golden cuff trim in texture)
			{cx: cx, y: 0.435, cz: -0.048, rx: 0.062, rz: 0.072, v: 0.02, j0: side.leg, w0: 1.0, frontDip: -0.024},
			{cx: cx, y: 0.395, cz: -0.048, rx: 0.056, rz: 0.066, v: 0.14, j0: side.leg, w0: 1.0},
			{cx: cx, y: 0.315, cz: -0.049, rx: 0.051, rz: 0.059, v: 0.34, j0: side.leg, w0: 1.0},
			{cx: cx, y: 0.225, cz: -0.045, rx: 0.042, rz: 0.050, v: 0.56, j0: side.leg, j1: side.foot, w0: 0.75, w1: 0.25},
			{cx: cx, y: 0.145, cz: -0.032, rx: 0.039, rz: 0.052, v: 0.72, j0: side.leg, j1: side.foot, w0: 0.35, w1: 0.65},
			// Sleek boot vamp & pointed toe covering foot & heel cleanly
			{cx: cx, y: 0.082, cz: -0.004, rx: 0.048, rz: 0.106, v: 0.86, j0: side.foot, w0: 1.0},
			{cx: cx, y: 0.032, cz: 0.012, rx: 0.050, rz: 0.130, v: 0.94, j0: side.foot, w0: 1.0},
			{cx: cx, y: 0.002, cz: 0.012, rx: 0.048, rz: 0.128, v: 0.99, j0: side.foot, w0: 1.0},
		}
		b.addSmoothLoft(rings, 20, false, false, true)
	}
	return b.build()
}

// buildVRMTiaraMesh builds a delicate gilded filigree circlet with swept crescent
// laurel arcs and a central faceted star crystal resting cleanly along the brow.
func buildVRMTiaraMesh(headPos math3d.Vec3) render3d.SkinnedMesh {
	var b vrmMeshBuilder
	// Slender curved golden headband hugging the front & sides of the crown
	const segs = 28
	pts := make([]math3d.Vec3, segs+1)
	rx := make([]float32, segs+1)
	rz := make([]float32, segs+1)
	vs := make([]float32, segs+1)
	for i := 0; i <= segs; i++ {
		t := float32(i) / float32(segs)
		// Wrap 210 deg around the front & temples (pi/2 is front +Z)
		ang := math.Pi/2 + (float64(t)-0.5)*math.Pi*1.25
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		// Graceful gentle dip at the center forehead + arch at temples
		centerWeight := float32(math.Cos((float64(t) - 0.5) * math.Pi))
		pts[i] = math3d.Vec3{
			X: headPos.X + ca*0.106,
			Y: headPos.Y + 0.142 + 0.012*centerWeight,
			Z: headPos.Z + sa*0.104 + 0.006,
		}
		thick := float32(0.0055) + 0.0035*centerWeight
		rx[i] = thick
		rz[i] = thick * 0.65
		vs[i] = 0.07
	}
	b.addTubePath(pts, rx, rz, vs, 8, VRMHead, true)

	// Twin delicate swept crescent laurel wings flanking the center brow gem
	for _, side := range [2]float32{-1, 1} {
		wPts := make([]math3d.Vec3, 10)
		wRx := make([]float32, 10)
		wRz := make([]float32, 10)
		wVs := make([]float32, 10)
		for i := range 10 {
			t := float32(i) / 9.0
			ang := math.Pi/2 + float64(side)*(0.12+0.68*float64(t))
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			rad := float32(0.110) + 0.010*float32(math.Sin(float64(t)*math.Pi))
			yLift := float32(0.156) + 0.044*float32(math.Sin(float64(t)*math.Pi*0.78))
			wPts[i] = math3d.Vec3{
				X: headPos.X + ca*rad,
				Y: headPos.Y + yLift,
				Z: headPos.Z + sa*rad + 0.008,
			}
			radT := float32(0.0085) * (1.0 - 0.72*t)
			wRx[i] = radT
			wRz[i] = radT * 0.55
			wVs[i] = 0.07
		}
		b.addTubePath(wPts, wRx, wRz, wVs, 6, VRMHead, true)
	}

	// Faceted central brow starlight crystal + small filigree backing
	brow := math3d.Vec3{X: headPos.X, Y: headPos.Y + 0.168, Z: headPos.Z + 0.114}
	b.addDiamondGem(brow, math3d.Vec3{X: 0.016, Y: 0.028, Z: 0.012}, VRMHead, 0.5, 0.88)
	return b.build()
}

// buildVRMPauldronsMesh builds smooth curved double-layered petal shoulder armor
// shells arching organically over the shoulders (zero blocky cube primitives).
func buildVRMPauldronsMesh() render3d.SkinnedMesh {
	var b vrmMeshBuilder
	for _, side := range [2]float32{-1, 1} {
		// Upper curved petal shell + lower flared overlapping skirt plate
		layers := []struct {
			yOff, rOut, spanZ, drop, v0, v1 float32
		}{
			{yOff: 1.428, rOut: 0.124, spanZ: 0.106, drop: 0.072, v0: 0.06, v1: 0.36},
			{yOff: 1.394, rOut: 0.150, spanZ: 0.116, drop: 0.092, v0: 0.40, v1: 0.72},
		}
		for _, lay := range layers {
			b.addCurvedPatch(7, 10, func(u, v float32) (math3d.Vec3, math3d.Vec3, float32, float32, uint16, uint16, float32, float32) {
				// u wraps front-to-back over the shoulder; v arches from neck edge outward & down over deltoid
				phi := (float64(u) - 0.5) * math.Pi * 0.92
				arch := float32(math.Sin(float64(v) * math.Pi * 0.68))
				flare := v * v
				x := side * (0.112 + lay.rOut*v)
				y := lay.yOff + 0.022*arch - lay.drop*flare - 0.022*float32(1-math.Cos(phi))
				z := -0.016 + float32(math.Sin(phi))*lay.spanZ*(0.58+0.42*v)
				nx := side * (0.35 + 0.65*v)
				ny := 0.85 - 0.55*v
				nz := float32(math.Sin(phi)) * 0.65
				pos := math3d.Vec3{X: x, Y: y, Z: z}
				norm := math3d.Vec3{X: nx, Y: ny, Z: nz}.Norm()
				// Flip U on left side so normals always face outward
				tu := u
				if side < 0 {
					tu = 1 - u
				}
				return pos, norm, tu, lay.v0 + (lay.v1-lay.v0)*v, VRMUpperChest, 0, 1, 0
			}, 0.008)
		}
	}
	return b.build()
}

// buildVRMCloakMesh builds a silky draped fantasy mantle & tapered flowing cloak
// wrapping smoothly around the shoulders and falling in soft cloth folds down the back.
func buildVRMCloakMesh() render3d.SkinnedMesh {
	var b vrmMeshBuilder
	b.addCurvedPatch(12, 16, func(u, v float32) (math3d.Vec3, math3d.Vec3, float32, float32, uint16, uint16, float32, float32) {
		// u in [0..1] sweeps right shoulder -> center back -> left shoulder
		s := (u - 0.5) * 2.0 // [-1..1]
		// Wrap angle narrows slightly from curved shoulder embrace into a wide flowing drape
		halfAng := 1.15 - 0.30*v
		ang := -math.Pi/2 + float64(s*halfAng)
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))

		// Soft organic vertical drape folds (stronger toward the hem)
		fold := 0.018 * v * float32(math.Cos(float64(s)*math.Pi*2.5))
		rx := 0.165 + 0.155*v
		rz := 0.095 + 0.175*v + fold

		// Scalloped V-pointed royal hem (center hangs slightly lower)
		hemPoint := 0.095 * (1.0 - s*s) * v * v
		y := 1.405 - 0.86*v - hemPoint

		// Smooth joint weighting down the spine so cape bends gracefully with torso movement
		var j0, j1 uint16
		var w0, w1 float32
		switch {
		case v < 0.28:
			j0, w0 = VRMUpperChest, 1.0
		case v < 0.58:
			t := (v - 0.28) / 0.30
			j0, j1, w0, w1 = VRMUpperChest, VRMChest, 1-t, t
		default:
			t := clamp01((v - 0.58) / 0.32)
			j0, j1, w0, w1 = VRMChest, VRMHips, 1-t, t
		}

		pos := math3d.Vec3{
			X: ca * rx,
			Y: y,
			Z: -0.025 + sa*rz - 0.045*v*v,
		}
		norm := math3d.Vec3{X: ca * 0.7, Y: 0.15, Z: sa}.Norm()
		return pos, norm, u, v, j0, j1, w0, w1
	}, 0.005)
	return b.build()
}

// buildVRMBeltSashMesh builds a contoured gilded corset waist sash flush with the
// cinched bodice waist plus delicate front diamond brooch and flowing silk sash ribbons.
func buildVRMBeltSashMesh() render3d.SkinnedMesh {
	var b vrmMeshBuilder

	// 1. Contoured waist sash hugging exact bodice waist (Y=1.125 -> 1.065)
	beltRings := []vrmRing{
		{y: 1.128, cz: 0.041, rx: 0.127, rz: 0.108, v: 0.05, j0: VRMSpine, j1: VRMChest, w0: 0.65, w1: 0.35},
		{y: 1.096, cz: 0.036, rx: 0.134, rz: 0.111, v: 0.20, j0: VRMSpine, j1: VRMHips, w0: 0.55, w1: 0.45},
		{y: 1.064, cz: 0.026, rx: 0.148, rz: 0.116, v: 0.35, j0: VRMHips, j1: VRMSpine, w0: 0.70, w1: 0.30},
	}
	b.addSmoothLoft(beltRings, 32, false, false, false)

	// 2. Delicate central chest starlight brooch (flush on upper bodice sternum)
	b.addDiamondGem(math3d.Vec3{X: 0, Y: 1.335, Z: 0.106}, math3d.Vec3{X: 0.022, Y: 0.030, Z: 0.014}, VRMUpperChest, 0.5, 0.88)
	// Waist clasp gem
	b.addDiamondGem(math3d.Vec3{X: 0, Y: 1.096, Z: 0.154}, math3d.Vec3{X: 0.020, Y: 0.026, Z: 0.012}, VRMSpine, 0.5, 0.88)

	// 3. Twin graceful curved silk sash ribbons draping gently from the waist clasp over the skirt
	for _, side := range [2]float32{-1, 1} {
		b.addCurvedPatch(8, 3, func(u, v float32) (math3d.Vec3, math3d.Vec3, float32, float32, uint16, uint16, float32, float32) {
			halfW := (0.017 + 0.008*v) * (1.0 - 0.32*v*v)
			s := (u - 0.5) * 2.0
			cx := side * (0.024 + 0.082*v)
			y := 1.085 - 0.41*v
			// Curve gently outward over the A-line skirt flare
			z := 0.150 + 0.125*v + 0.018*float32(math.Sin(float64(v)*math.Pi))
			pos := math3d.Vec3{
				X: cx + s*halfW,
				Y: y,
				Z: z - 0.006*s*s,
			}
			norm := math3d.Vec3{X: side * 0.25, Y: 0.18, Z: 0.95}.Norm()
			// Map smoothly through silk fabric into a delicate gold-trimmed tip (avoiding mid-ribbon gold bar & gem zone)
			tv := float32(0.45) + v*0.26
			return pos, norm, u, tv, VRMHips, 0, 1, 0
		}, 0.003)
	}
	return b.build()
}

// buildVRMWeaponMesh builds sculpted anime RPG weapons with tapered diamond blades,
// curved crescent guards, lathe shafts, faceted crystals, and smooth recurve bows —
// all bound to VRMRightHand and rendered through the unified charPipe cel-shader.
func buildVRMWeaponMesh(handPos math3d.Vec3, kind string) render3d.SkinnedMesh {
	var b vrmMeshBuilder

	// Helper: convert an intuitive idle-pose world direction into T-pose rest-pose direction
	// (compensating for VRMRightUpperArm's idle +1.16 rad Z rotation).
	toRest := func(idleDir math3d.Vec3) math3d.Vec3 {
		d := idleDir.Norm()
		rot := math3d.RotateZ(-1.16)
		return rot.TransformDir(d).Norm()
	}
	basis := func(axis math3d.Vec3) (right, fwd math3d.Vec3) {
		ref := math3d.Vec3{Z: 1}
		if math.Abs(float64(axis.Dot(ref))) > 0.90 {
			ref = math3d.Vec3{X: 1}
		}
		right = ref.Cross(axis).Norm()
		fwd = axis.Cross(right).Norm()
		return right, fwd
	}
	// addBlade sweeps a tapered 4-facet diamond cross-section blade along axis.
	addBlade := func(origin, axis math3d.Vec3, start, length, baseW, midW, baseT float32, vStart, vEnd float32) {
		rgt, fwd := basis(axis)
		steps := []struct{ t, w, th float32 }{
			{0.00, baseW, baseT},
			{0.18, midW * 1.06, baseT * 0.96},
			{0.58, midW, baseT * 0.85},
			{0.84, midW * 0.68, baseT * 0.65},
			{1.00, 0.003, 0.003},
		}
		pts := make([]math3d.Vec3, len(steps))
		rx := make([]float32, len(steps))
		rz := make([]float32, len(steps))
		vs := make([]float32, len(steps))
		for i, st := range steps {
			pts[i] = origin.Add(axis.Scale(start + length*st.t))
			rx[i] = st.w
			rz[i] = st.th
			vs[i] = vStart + (vEnd-vStart)*st.t
		}
		_ = rgt
		_ = fwd
		b.addTubePath(pts, rx, rz, vs, 4, VRMRightHand, true)
	}
	// addCurvedGuard sweeps a graceful swept crescent crossguard perpendicular to axis.
	addCurvedGuard := func(center, axis math3d.Vec3, span, arch, thick float32) {
		rgt, _ := basis(axis)
		const n = 10
		pts := make([]math3d.Vec3, n+1)
		rx := make([]float32, n+1)
		rz := make([]float32, n+1)
		vs := make([]float32, n+1)
		for i := 0; i <= n; i++ {
			s := float32(i)/float32(n)*2.0 - 1.0 // [-1..1]
			pts[i] = center.Add(rgt.Scale(s * span)).Add(axis.Scale(arch * s * s))
			taper := 1.0 - 0.55*s*s
			rx[i] = thick * taper
			rz[i] = thick * 0.75 * taper
			vs[i] = 0.28
		}
		b.addTubePath(pts, rx, rz, vs, 8, VRMRightHand, true)
	}

	switch kind {
	case "astral":
		// Genshin-style Starlight Claymore held gracefully downward-outward-forward
		axis := toRest(math3d.Vec3{X: -0.34, Y: -0.84, Z: 0.42})
		// Wrapped hilt + pommel crystal
		b.addTubePath(
			[]math3d.Vec3{handPos.Add(axis.Scale(-0.22)), handPos.Add(axis.Scale(0.14))},
			[]float32{0.019, 0.022}, []float32{0.019, 0.022}, []float32{0.05, 0.20}, 8, VRMRightHand, true,
		)
		b.addDiamondGem(handPos.Add(axis.Scale(-0.25)), math3d.Vec3{X: 0.028, Y: 0.028, Z: 0.028}, VRMRightHand, 0.5, 0.90)
		// Swept crescent golden crossguard + inlaid star crystal
		addCurvedGuard(handPos.Add(axis.Scale(0.14)), axis, 0.145, 0.055, 0.022)
		b.addDiamondGem(handPos.Add(axis.Scale(0.16)), math3d.Vec3{X: 0.030, Y: 0.036, Z: 0.026}, VRMRightHand, 0.5, 0.90)
		// Sculpted tapered diamond-section broadsword blade
		addBlade(handPos, axis, 0.16, 0.88, 0.068, 0.082, 0.020, 0.42, 0.85)

	case "frost":
		// Crystalline Frostblade held downward-outward-forward
		axis := toRest(math3d.Vec3{X: -0.34, Y: -0.84, Z: 0.42})
		b.addTubePath(
			[]math3d.Vec3{handPos.Add(axis.Scale(-0.18)), handPos.Add(axis.Scale(0.12))},
			[]float32{0.016, 0.019}, []float32{0.016, 0.019}, []float32{0.05, 0.20}, 8, VRMRightHand, true,
		)
		addCurvedGuard(handPos.Add(axis.Scale(0.12)), axis, 0.120, 0.048, 0.017)
		b.addDiamondGem(handPos.Add(axis.Scale(0.14)), math3d.Vec3{X: 0.024, Y: 0.030, Z: 0.022}, VRMRightHand, 0.5, 0.90)
		addBlade(handPos, axis, 0.13, 0.82, 0.048, 0.056, 0.016, 0.42, 0.85)

	case "dagger":
		// Sleek curved Shadow Leaf-Dagger
		axis := toRest(math3d.Vec3{X: -0.30, Y: -0.86, Z: 0.40})
		b.addTubePath(
			[]math3d.Vec3{handPos.Add(axis.Scale(-0.12)), handPos.Add(axis.Scale(0.08))},
			[]float32{0.014, 0.016}, []float32{0.014, 0.016}, []float32{0.05, 0.20}, 8, VRMRightHand, true,
		)
		addCurvedGuard(handPos.Add(axis.Scale(0.08)), axis, 0.075, 0.032, 0.013)
		addBlade(handPos, axis, 0.09, 0.44, 0.034, 0.040, 0.012, 0.42, 0.85)

	case "staff":
		// Elegant Tide Sovereign Crescent Staff held upright-outward beside shoulder
		axis := toRest(math3d.Vec3{X: -0.22, Y: 0.96, Z: 0.16})
		rgt, _ := basis(axis)
		// Tapered sculpted lathe shaft
		b.addTubePath(
			[]math3d.Vec3{
				handPos.Add(axis.Scale(-0.54)),
				handPos.Add(axis.Scale(0.00)),
				handPos.Add(axis.Scale(0.56)),
				handPos.Add(axis.Scale(0.76)),
			},
			[]float32{0.011, 0.017, 0.019, 0.026},
			[]float32{0.011, 0.017, 0.019, 0.026},
			[]float32{0.08, 0.20, 0.30, 0.36},
			10, VRMRightHand, true,
		)
		// Sweeping golden crescent moon cradle around levitating crystal
		center := handPos.Add(axis.Scale(0.92))
		const arcN = 14
		cPts := make([]math3d.Vec3, arcN+1)
		cRx := make([]float32, arcN+1)
		cRz := make([]float32, arcN+1)
		cVs := make([]float32, arcN+1)
		for i := 0; i <= arcN; i++ {
			t := float32(i) / float32(arcN)
			ang := -math.Pi*0.78 + float64(t)*math.Pi*1.56
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			cPts[i] = center.Add(rgt.Scale(sa * 0.135)).Add(axis.Scale(-ca * 0.145))
			w := float32(0.022) * (0.28 + 0.72*float32(math.Sin(float64(t)*math.Pi)))
			cRx[i] = w
			cRz[i] = w * 0.65
			cVs[i] = 0.28
		}
		b.addTubePath(cPts, cRx, cRz, cVs, 8, VRMRightHand, true)
		// Levitating faceted ocean-starlight crystal core
		b.addDiamondGem(center.Add(axis.Scale(0.015)), math3d.Vec3{X: 0.048, Y: 0.074, Z: 0.048}, VRMRightHand, 0.5, 0.92)

	case "hammer":
		// Sculpted Cathedral Paladin Warhammer (chamfered octagonal flanged head, NOT a plain box!)
		axis := toRest(math3d.Vec3{X: -0.26, Y: 0.92, Z: 0.24})
		rgt, _ := basis(axis)
		// Slender wrapped haft + pommel
		b.addTubePath(
			[]math3d.Vec3{
				handPos.Add(axis.Scale(-0.34)),
				handPos.Add(axis.Scale(0.00)),
				handPos.Add(axis.Scale(0.56)),
				handPos.Add(axis.Scale(0.72)),
			},
			[]float32{0.015, 0.018, 0.022, 0.028},
			[]float32{0.015, 0.018, 0.022, 0.028},
			[]float32{0.05, 0.16, 0.28, 0.34},
			10, VRMRightHand, true,
		)
		// Sculpted double-faced octagonal beveled cathedral hammer head (swept along rgt)
		headCenter := handPos.Add(axis.Scale(0.68))
		b.addTubePath(
			[]math3d.Vec3{
				headCenter.Add(rgt.Scale(-0.155)),
				headCenter.Add(rgt.Scale(-0.120)),
				headCenter.Add(rgt.Scale(-0.045)),
				headCenter.Add(rgt.Scale(0.045)),
				headCenter.Add(rgt.Scale(0.120)),
				headCenter.Add(rgt.Scale(0.155)),
			},
			[]float32{0.064, 0.088, 0.074, 0.074, 0.088, 0.064},
			[]float32{0.058, 0.080, 0.068, 0.068, 0.080, 0.058},
			[]float32{0.76, 0.52, 0.28, 0.28, 0.52, 0.76},
			8, VRMRightHand, true,
		)
		// Crown finial spike + glowing crystal core
		b.addDiamondGem(headCenter.Add(axis.Scale(0.115)), math3d.Vec3{X: 0.032, Y: 0.068, Z: 0.032}, VRMRightHand, 0.5, 0.90)

	case "bow":
		// Graceful Genshin Recurve Starlight Bow with curved limbs & glowing bowstring
		axis := toRest(math3d.Vec3{X: -0.18, Y: 0.96, Z: 0.18})
		_, fwd := basis(axis)
		const n = 16
		pts := make([]math3d.Vec3, n+1)
		rx := make([]float32, n+1)
		rz := make([]float32, n+1)
		vs := make([]float32, n+1)
		for i := 0; i <= n; i++ {
			s := float32(i)/float32(n)*2.0 - 1.0 // [-1..1]
			// Recurve S-curve profile bowing forward along fwd
			curve := 0.22*(1.0-s*s) - 0.055*float32(math.Pow(float64(s), 4))
			pts[i] = handPos.Add(axis.Scale(s * 0.56)).Add(fwd.Scale(curve - 0.16))
			w := float32(0.022) * (1.0 - 0.62*s*s)
			rx[i] = w
			rz[i] = w * 0.65
			vs[i] = 0.30 + 0.45*float32(math.Abs(float64(s)))
		}
		b.addTubePath(pts, rx, rz, vs, 8, VRMRightHand, true)
		// Taut glowing starlight bowstring
		b.addTubePath(
			[]math3d.Vec3{pts[0], pts[n]},
			[]float32{0.004, 0.004}, []float32{0.004, 0.004}, []float32{0.90, 0.90}, 4, VRMRightHand, false,
		)

	default:
		// Dawn Longsword ("sword"): sleek knightly diamond-section blade held downward-outward-forward
		axis := toRest(math3d.Vec3{X: -0.34, Y: -0.84, Z: 0.42})
		b.addTubePath(
			[]math3d.Vec3{handPos.Add(axis.Scale(-0.18)), handPos.Add(axis.Scale(0.11))},
			[]float32{0.015, 0.018}, []float32{0.015, 0.018}, []float32{0.05, 0.20}, 8, VRMRightHand, true,
		)
		b.addDiamondGem(handPos.Add(axis.Scale(-0.20)), math3d.Vec3{X: 0.022, Y: 0.022, Z: 0.022}, VRMRightHand, 0.5, 0.90)
		addCurvedGuard(handPos.Add(axis.Scale(0.11)), axis, 0.115, 0.042, 0.016)
		b.addDiamondGem(handPos.Add(axis.Scale(0.125)), math3d.Vec3{X: 0.022, Y: 0.026, Z: 0.020}, VRMRightHand, 0.5, 0.90)
		addBlade(handPos, axis, 0.12, 0.78, 0.044, 0.050, 0.014, 0.42, 0.85)
	}

	return b.build()
}

// BuildVRMWardrobeTexture paints a 256x256 Genshin-style cel-shaded dress albedo
// with soft silk shading, gilded V-neck filigree, corset diamond lacing, pleated
// skirt shadows, double embroidered gold hem lace, and gold-trimmed sleeve cuffs.
func BuildVRMWardrobeTexture(pal VRMOutfitPalette) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	topC := color.NRGBA{R: pal.TopRGB[0], G: pal.TopRGB[1], B: pal.TopRGB[2], A: 255}
	skirtC := color.NRGBA{R: pal.SkirtRGB[0], G: pal.SkirtRGB[1], B: pal.SkirtRGB[2], A: 255}
	cloakC := color.NRGBA{R: pal.CloakRGB[0], G: pal.CloakRGB[1], B: pal.CloakRGB[2], A: 255}
	trimC := color.NRGBA{R: pal.TrimRGB[0], G: pal.TrimRGB[1], B: pal.TrimRGB[2], A: 255}
	gemC := color.NRGBA{R: pal.GemRGB[0], G: pal.GemRGB[1], B: pal.GemRGB[2], A: 255}

	topLight := brightenNRGBA(topC, 1.12)
	topShade := darkenNRGBA(topC, 0.74)
	skirtLight := brightenNRGBA(skirtC, 1.14)
	skirtShade := darkenNRGBA(skirtC, 0.62)
	trimDeep := darkenNRGBA(trimC, 0.74)

	for y := range size {
		v := float32(y) / float32(size-1)
		for x := range size {
			u := float32(x) / float32(size-1)
			// Front center of loft is u=0.25 (ang=pi/2 -> +Z), back center is u=0.75
			dFront := float32(math.Abs(float64(u - 0.25)))
			if dFront > 0.5 {
				dFront = 1.0 - dFront
			}
			var c color.NRGBA
			switch {
			case v < 0.45:
				// Bodice & high collar
				t := v / 0.45
				c = blendNRGBA(topLight, topShade, t*0.55)
				// Gilded collar top edge & V-neck placket
				if v < 0.045 {
					c = trimC
				} else if v < 0.075 {
					c = blendNRGBA(cloakC, trimDeep, 0.35)
				}
				// Central royal contrast V-placket + corset gold trim lines
				placketW := 0.085 - 0.045*t
				if dFront < placketW {
					c = blendNRGBA(cloakC, topLight, 0.30*(1-t))
					if math.Abs(float64(dFront-placketW)) < 0.012 {
						c = trimC
					}
					// Diamond filigree buttons down center front
					if dFront < 0.012 && (math.Mod(float64(v*18), 1.0) < 0.35) {
						c = blendNRGBA(trimC, gemC, 0.35)
					}
				}
				// Subtle gold piping at waist seam
				if v > 0.415 {
					c = trimC
				}
			case v < 0.78:
				// Pleated anime skirt + split coat-tails
				t := (v - 0.45) / 0.33
				pleatWave := float32(0.5 + 0.5*math.Cos(float64(u)*2*math.Pi*12.0))
				base := blendNRGBA(skirtShade, skirtLight, 0.28+0.72*pleatWave)
				c = blendNRGBA(base, darkenNRGBA(skirtC, 0.72), t*0.32)
				// Ornate double gold embroidery border + scalloped star motif along hem
				if v > 0.735 && v < 0.758 {
					c = trimC
				} else if v >= 0.758 {
					c = blendNRGBA(cloakC, trimDeep, 0.45)
				} else if v > 0.705 && v < 0.718 {
					// Delicate upper gold lace dotted filigree line
					motif := float32(math.Abs(math.Sin(float64(u) * math.Pi * 24.0)))
					if motif > 0.45 {
						c = trimC
					}
				}
			default:
				// Detached sleeves & flared cuffs
				t := (v - 0.78) / 0.22
				c = blendNRGBA(topC, cloakC, t*0.65)
				if v > 0.94 || (v > 0.785 && v < 0.805) {
					c = trimC
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// BuildVRMBootsTexture paints a 128x128 fantasy suede/leather boot texture with
// gilded top cuff rim, subtle vertical shin sheen, and dark reinforced sole.
func BuildVRMBootsTexture(pal VRMOutfitPalette) *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	shoeC := color.NRGBA{R: pal.ShoeRGB[0], G: pal.ShoeRGB[1], B: pal.ShoeRGB[2], A: 255}
	trimC := color.NRGBA{R: pal.TrimRGB[0], G: pal.TrimRGB[1], B: pal.TrimRGB[2], A: 255}
	accentC := color.NRGBA{R: pal.CloakRGB[0], G: pal.CloakRGB[1], B: pal.CloakRGB[2], A: 255}
	shoeHi := brightenNRGBA(shoeC, 1.25)
	shoeLo := darkenNRGBA(shoeC, 0.65)

	for y := range size {
		v := float32(y) / float32(size-1)
		for x := range size {
			u := float32(x) / float32(size-1)
			c := blendNRGBA(shoeHi, shoeLo, v*0.75)
			// Flared cuff accent band + gilded trim border
			if v < 0.055 {
				c = trimC
			} else if v < 0.14 {
				c = blendNRGBA(accentC, shoeC, 0.35)
			} else if v < 0.175 {
				c = trimC
			}
			// Ankle strap buckle
			if v > 0.66 && v < 0.72 {
				c = blendNRGBA(trimC, shoeLo, 0.25)
			}
			// Sole edge
			if v > 0.92 {
				c = darkenNRGBA(shoeC, 0.45)
			}
			// Subtle front shin vertical highlight
			dFront := float32(math.Abs(float64(u - 0.25)))
			if dFront < 0.08 && v > 0.18 && v < 0.88 {
				c = blendNRGBA(c, shoeHi, 0.22*(1-dFront/0.08))
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// BuildVRMGearTexture paints a 128x128 cel-shaded fantasy armor/cloak/tiara texture
// combining rich cloak/armor color, brushed gold filigree borders, and jewel glow.
func BuildVRMGearTexture(pal VRMOutfitPalette, cloakMode bool) *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	baseC := color.NRGBA{R: pal.CloakRGB[0], G: pal.CloakRGB[1], B: pal.CloakRGB[2], A: 255}
	trimC := color.NRGBA{R: pal.TrimRGB[0], G: pal.TrimRGB[1], B: pal.TrimRGB[2], A: 255}
	gemC := color.NRGBA{R: pal.GemRGB[0], G: pal.GemRGB[1], B: pal.GemRGB[2], A: 255}
	baseHi := brightenNRGBA(baseC, 1.18)
	baseLo := darkenNRGBA(baseC, 0.68)
	trimHi := brightenNRGBA(trimC, 1.18)

	for y := range size {
		v := float32(y) / float32(size-1)
		for x := range size {
			u := float32(x) / float32(size-1)
			var c color.NRGBA
			if cloakMode {
				// Flowing royal cloak: silk gradient + vertical fold shading + gilded hem & side borders
				fold := float32(0.5 + 0.5*math.Cos(float64(u-0.5)*math.Pi*5.0))
				c = blendNRGBA(baseLo, baseHi, 0.30+0.70*fold)
				c = blendNRGBA(c, darkenNRGBA(baseC, 0.72), v*0.35)
				if v < 0.06 || v > 0.91 || u < 0.05 || u > 0.95 {
					c = trimC
				} else if v > 0.85 && v < 0.88 {
					if math.Abs(math.Sin(float64(u)*math.Pi*16.0)) > 0.4 {
						c = trimHi
					}
				}
			} else {
				// Metallic filigree / tiara / pauldron / waist sash + crystal gem zone (v > 0.82)
				switch {
				case v > 0.82:
					c = blendNRGBA(gemC, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, 0.35)
				case v < 0.14 || (v > 0.33 && v < 0.42) || (v > 0.66 && v < 0.75):
					c = blendNRGBA(trimC, trimHi, 0.5+0.5*float32(math.Sin(float64(u)*math.Pi)))
				default:
					c = blendNRGBA(baseHi, baseLo, v*0.7)
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// BuildVRMWeaponTexture paints a 128x128 anime metallic & crystal weapon texture
// (leather/wrapped grip at v<0.22, brushed gold guard at 0.22..0.40, gleaming blade
// gradient with fuller sheen at 0.40..0.86, luminous star-crystal at v>0.86).
func BuildVRMWeaponTexture(kind string, pal VRMOutfitPalette) *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	trimC := color.NRGBA{R: pal.TrimRGB[0], G: pal.TrimRGB[1], B: pal.TrimRGB[2], A: 255}
	gemC := color.NRGBA{R: pal.GemRGB[0], G: pal.GemRGB[1], B: pal.GemRGB[2], A: 255}

	var bladeBase, bladeTip, gripC color.NRGBA
	gripC = color.NRGBA{R: 72, G: 50, B: 46, A: 255}
	switch kind {
	case "astral":
		bladeBase = color.NRGBA{R: 92, G: 66, B: 178, A: 255}
		bladeTip = color.NRGBA{R: 186, G: 148, B: 255, A: 255}
		gemC = color.NRGBA{R: 218, G: 180, B: 255, A: 255}
	case "frost":
		bladeBase = color.NRGBA{R: 74, G: 162, B: 224, A: 255}
		bladeTip = color.NRGBA{R: 214, G: 244, B: 255, A: 255}
		gemC = color.NRGBA{R: 168, G: 238, B: 255, A: 255}
	case "dagger":
		bladeBase = color.NRGBA{R: 64, G: 58, B: 96, A: 255}
		bladeTip = color.NRGBA{R: 162, G: 132, B: 228, A: 255}
	case "hammer":
		bladeBase = color.NRGBA{R: 232, G: 226, B: 212, A: 255}
		bladeTip = color.NRGBA{R: 250, G: 246, B: 236, A: 255}
		gripC = color.NRGBA{R: 108, G: 72, B: 48, A: 255}
	case "staff":
		bladeBase = color.NRGBA{R: 218, G: 186, B: 112, A: 255}
		bladeTip = color.NRGBA{R: 248, G: 228, B: 168, A: 255}
		gripC = color.NRGBA{R: 96, G: 76, B: 118, A: 255}
	case "bow":
		bladeBase = color.NRGBA{R: 228, G: 196, B: 122, A: 255}
		bladeTip = color.NRGBA{R: 158, G: 222, B: 252, A: 255}
	default:
		// Dawn steel broadsword
		bladeBase = color.NRGBA{R: 168, G: 188, B: 218, A: 255}
		bladeTip = color.NRGBA{R: 238, G: 245, B: 255, A: 255}
	}

	for y := range size {
		v := float32(y) / float32(size-1)
		for x := range size {
			u := float32(x) / float32(size-1)
			var c color.NRGBA
			switch {
			case v < 0.22:
				// Spiral wrapped grip
				wrap := float32(0.5 + 0.5*math.Sin(float64(v*32+u*6)))
				c = blendNRGBA(darkenNRGBA(gripC, 0.72), brightenNRGBA(gripC, 1.15), wrap)
			case v < 0.40:
				// Brushed gold guard / collar
				sheen := float32(0.5 + 0.5*math.Cos(float64(u)*math.Pi*2))
				c = blendNRGBA(darkenNRGBA(trimC, 0.78), brightenNRGBA(trimC, 1.20), sheen)
			case v < 0.86:
				// Gleaming cel-shaded blade gradient with bright beveled edge highlight
				t := (v - 0.40) / 0.46
				c = blendNRGBA(bladeBase, bladeTip, t)
				edge := float32(math.Abs(math.Sin(float64(u) * math.Pi * 2)))
				c = blendNRGBA(c, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, 0.22*edge)
			default:
				// Luminous faceted gem core
				c = blendNRGBA(gemC, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, 0.40)
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// BuildStudioPedestalMesh builds a low ornate circular sanctuary stone dais at Y=0
// with planar radial UVs on the top face for an inlaid star-compass rune circle.
func BuildStudioPedestalMesh() render3d.SkinnedMesh {
	var b vrmMeshBuilder
	const slices = 40
	// Side beveled plinth rings (UVs mapped to lower gold-bezel margin of texture)
	rings := []vrmRing{
		{y: 0.000, rx: 0.56, rz: 0.56, v: 0.02, j0: VRMHips, w0: 1},
		{y: -0.020, rx: 0.60, rz: 0.60, v: 0.03, j0: VRMHips, w0: 1},
		{y: -0.075, rx: 0.65, rz: 0.65, v: 0.06, j0: VRMHips, w0: 1},
		{y: -0.095, rx: 0.66, rz: 0.66, v: 0.08, j0: VRMHips, w0: 1},
	}
	b.addSmoothLoft(rings, slices, false, false, true)
	// Top planar disc with clean radial UVs in [0.05..0.95]^2 for star-compass inlay
	cIdx := b.addVert(math3d.Vec3{Y: 0.001}, math3d.Vec3{Y: 1}, 0.5, 0.5, VRMHips, 0, 1, 0)
	start := uint32(len(b.m.Positions))
	for s := 0; s <= slices; s++ {
		ang := float64(s) / float64(slices) * 2 * math.Pi
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		b.addVert(math3d.Vec3{X: ca * 0.56, Y: 0.001, Z: sa * 0.56}, math3d.Vec3{Y: 1}, 0.5+ca*0.46, 0.5+sa*0.46, VRMHips, 0, 1, 0)
	}
	for s := uint32(0); s < uint32(slices); s++ {
		b.addTri(cIdx, start+s+1, start+s)
	}
	return b.build()
}

// BuildStudioPedestalTexture paints a 128x128 celestial Aeloria marble & gold
// star-compass podium texture for the Character Window 3D studio stage.
func BuildStudioPedestalTexture() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	stoneCenter := color.NRGBA{R: 52, G: 62, B: 94, A: 255}
	stoneRim := color.NRGBA{R: 36, G: 44, B: 70, A: 255}
	gold := color.NRGBA{R: 224, G: 188, B: 108, A: 255}
	cyanGlow := color.NRGBA{R: 122, G: 196, B: 242, A: 255}

	for y := range size {
		ny := (float64(y)/float64(size-1) - 0.5) * 2.0
		for x := range size {
			nx := (float64(x)/float64(size-1) - 0.5) * 2.0
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			c := blendNRGBA(stoneCenter, stoneRim, clamp01(float32(r)))
			// Outer gold plinth bezel & inner concentric rune rings
			if r > 0.85 {
				c = gold
			} else if math.Abs(r-0.78) < 0.025 || math.Abs(r-0.52) < 0.018 {
				c = blendNRGBA(c, gold, 0.85)
			} else if math.Abs(r-0.65) < 0.016 {
				// Subtle luminous celestial ticks
				if math.Cos(ang*16.0) > 0.25 {
					c = blendNRGBA(c, cyanGlow, 0.70)
				}
			}
			// 8-point celestial compass star rays from center
			if r > 0.08 && r < 0.78 {
				ray := math.Abs(math.Sin(ang * 4.0))
				if ray < 0.06 {
					c = blendNRGBA(c, gold, float32(0.55*(1.0-r*0.5)))
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func brightenNRGBA(c color.NRGBA, k float32) color.NRGBA {
	return color.NRGBA{
		R: uint8(min(255, int(float32(c.R)*k))),
		G: uint8(min(255, int(float32(c.G)*k))),
		B: uint8(min(255, int(float32(c.B)*k))),
		A: c.A,
	}
}

func darkenNRGBA(c color.NRGBA, k float32) color.NRGBA {
	return color.NRGBA{
		R: uint8(max(0, int(float32(c.R)*k))),
		G: uint8(max(0, int(float32(c.G)*k))),
		B: uint8(max(0, int(float32(c.B)*k))),
		A: c.A,
	}
}
