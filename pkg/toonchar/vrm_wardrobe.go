package toonchar

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// WardrobeSlot groups a Kiln-exported garment submesh by visibility toggle.
type WardrobeSlot uint8

const (
	SlotBase WardrobeSlot = iota
	SlotChest
	SlotCloak
	SlotShoulders
	SlotHelm
)

// WardrobeTintRole selects which color from an outfit palette tints a submesh.
type WardrobeTintRole uint8

const (
	TintNone WardrobeTintRole = iota // Untinted natural skin/stockings (always 1,1,1)
	TintTop
	TintSkirt
	TintShoe
	TintCloak
	TintTrim
	TintGem
)

// KilnWardrobePart holds one Kiln-assembled skinned garment or accessory submesh
// fitted onto a VRMAvatar's 18-bone humanoid skeleton.
type KilnWardrobePart struct {
	Name   string
	Slot   WardrobeSlot
	Tint   WardrobeTintRole
	Mesh   render3d.SkinnedMesh
	Albedo *image.RGBA // Artist-painted PNG texture (nil for solid CAD trims/gems)
}

// KilnWeaponPart holds one multi-material Kiln CAD weapon submesh bound to VRMRightHand.
type KilnWeaponPart struct {
	Name      string
	BaseColor [3]float32
	Mesh      render3d.SkinnedMesh
}

// LoadKilnOutfitGLB decodes a Kiln-assembled artist-modeled VRoid fantasy outfit .glb
// (outfit_royal, outfit_tide, outfit_starfall, outfit_verdant), preserving its native
// 18-bone VRoid humanoid skinning weights and high-detail PNG textures with zero
// synthetic weight overrides.
func LoadKilnOutfitGLB(raw []byte, base *VRMAvatar) ([]KilnWardrobePart, error) {
	return loadKilnSkinnedParts(raw, base, false)
}

// LoadKilnWardrobeGLB decodes a standalone skinned accessory .glb exported by
// `kiln assemble -exclude hero` (tiara, floating celestial halo crest), remapping
// its transferred glTF skeleton joints onto base's 18-bone humanoid rig.
func LoadKilnWardrobeGLB(raw []byte, base *VRMAvatar) ([]KilnWardrobePart, error) {
	return loadKilnSkinnedParts(raw, base, true)
}

func loadKilnSkinnedParts(raw []byte, base *VRMAvatar, sanitizeAccessories bool) ([]KilnWardrobePart, error) {
	if base == nil || base.Rig == nil {
		return nil, fmt.Errorf("toonchar: loadKilnSkinnedParts requires a loaded base VRMAvatar")
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse kiln wardrobe glb: %w", err)
	}

	// Map this GLB's skin joint indices -> base's 18-bone VRM joint indices by joint node name.
	var skinJointToVRM []uint16
	if len(doc.Skins) > 0 {
		sk := doc.Skins[0]
		skinJointToVRM = make([]uint16, len(sk.Joints))
		for ji, nodeIdx := range sk.Joints {
			mapped := uint16(VRMHips)
			if nodeIdx >= 0 && nodeIdx < len(doc.Nodes) {
				if vrmJ, ok := base.JointNameToVRM[doc.Nodes[nodeIdx].Name]; ok {
					mapped = vrmJ
				}
			}
			skinJointToVRM[ji] = mapped
		}
	}

	// Decode embedded PNG albedo textures once per image index.
	imgCache := make(map[int]*image.RGBA)
	getMatImage := func(matIdx int) *image.RGBA {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return nil
		}
		mat := doc.Materials[matIdx]
		if mat.BaseColorTexture == nil {
			return nil
		}
		texIdx := mat.BaseColorTexture.TextureIndex
		if texIdx < 0 || texIdx >= len(doc.Textures) {
			return nil
		}
		imgIdx := doc.Textures[texIdx].Source
		if imgIdx < 0 || imgIdx >= len(doc.Images) {
			return nil
		}
		if cached, ok := imgCache[imgIdx]; ok {
			return cached
		}
		dec, err := doc.DecodeImage(imgIdx)
		if err != nil || dec == nil {
			return nil
		}
		b := dec.Bounds()
		rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), dec, b.Min, draw.Src)
		imgCache[imgIdx] = rgba
		return rgba
	}

	minY := base.MinY
	scale := base.Scale
	if scale <= 0 {
		scale = 1
	}

	var parts []KilnWardrobePart
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			partName := mesh.Name
			if prim.Material >= 0 && prim.Material < len(doc.Materials) && doc.Materials[prim.Material].Name != "" {
				if !sanitizeAccessories {
					partName = doc.Materials[prim.Material].Name
				}
			}
			slot, tint := classifyKilnWardrobePart(partName)

			var sm render3d.SkinnedMesh
			sm.JointCount = VRMJointCount
			sm.Positions = make([]math3d.Vec3, len(prim.Positions))
			sm.Normals = make([]math3d.Vec3, len(prim.Positions))
			sm.UVs = make([]math3d.Vec2, len(prim.Positions))
			sm.Joints = make([][4]uint16, len(prim.Positions))
			sm.Weights = make([]math3d.Vec4, len(prim.Positions))

			for i, p := range prim.Positions {
				normP := math3d.Vec3{
					X: p.X * scale,
					Y: (p.Y - minY) * scale,
					Z: p.Z * scale,
				}
				sm.Positions[i] = normP
				if i < len(prim.Normals) && prim.Normals[i].LenSq() > 1e-8 {
					sm.Normals[i] = prim.Normals[i].Norm()
				} else {
					sm.Normals[i] = math3d.Vec3Up()
				}
				if i < len(prim.TexCoords0) {
					sm.UVs[i] = prim.TexCoords0[i]
				}
				var mj [4]uint16
				var mw math3d.Vec4
				if i < len(prim.Joints0) && i < len(prim.Weights0) && len(skinJointToVRM) > 0 {
					rj := prim.Joints0[i]
					rw := prim.Weights0[i]
					for k := range 4 {
						if int(rj[k]) < len(skinJointToVRM) {
							mj[k] = skinJointToVRM[rj[k]]
						}
					}
					sumW := rw.X + rw.Y + rw.Z + rw.W
					if sumW > 1e-4 {
						invW := 1 / sumW
						mw = math3d.Vec4{X: rw.X * invW, Y: rw.Y * invW, Z: rw.Z * invW, W: rw.W * invW}
					} else {
						mj = [4]uint16{VRMHips, 0, 0, 0}
						mw = math3d.Vec4{X: 1}
					}
				} else {
					mj = [4]uint16{VRMHips, 0, 0, 0}
					mw = math3d.Vec4{X: 1}
				}
				if sanitizeAccessories {
					mj, mw = sanitizeWardrobeVertexWeights(partName, slot, p, mj, mw)
				}
				sm.Joints[i] = mj
				sm.Weights[i] = mw
			}
			if len(prim.Indices) > 0 {
				sm.Indices = append([]uint32(nil), prim.Indices...)
			} else {
				sm.Indices = make([]uint32, len(prim.Positions))
				for i := range prim.Positions {
					sm.Indices[i] = uint32(i)
				}
			}

			parts = append(parts, KilnWardrobePart{
				Name:   partName,
				Slot:   slot,
				Tint:   tint,
				Mesh:   sm,
				Albedo: getMatImage(prim.Material),
			})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("toonchar: kiln wardrobe glb contains no drawable parts")
	}
	return parts, nil
}

func isArmJoint(j uint16) bool {
	return j == VRMLeftUpperArm || j == VRMLeftLowerArm || j == VRMLeftHand ||
		j == VRMRightUpperArm || j == VRMRightLowerArm || j == VRMRightHand
}

func sanitizeWardrobeVertexWeights(name string, slot WardrobeSlot, rawPos math3d.Vec3, mj [4]uint16, mw math3d.Vec4) ([4]uint16, math3d.Vec4) {
	l := strings.ToLower(name)
	switch slot {
	case SlotHelm:
		return [4]uint16{VRMHead, 0, 0, 0}, math3d.Vec4{X: 1}
	case SlotShoulders:
		return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
	case SlotCloak:
		if strings.Contains(l, "halo") {
			return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
		}
		// Smooth spine-down cape weighting (never snagged by T-pose arm joints)
		switch {
		case rawPos.Y >= 1.14:
			return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
		case rawPos.Y >= 0.96:
			t := clamp01((1.14 - rawPos.Y) / 0.18)
			return [4]uint16{VRMUpperChest, VRMChest, 0, 0}, math3d.Vec4{X: 1 - t, Y: t}
		default:
			t := clamp01((0.96 - rawPos.Y) / 0.25)
			return [4]uint16{VRMChest, VRMHips, 0, 0}, math3d.Vec4{X: 1 - t, Y: t}
		}
	case SlotChest:
		if strings.Contains(l, "brooch") {
			return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
		}
		return [4]uint16{VRMSpine, VRMHips, 0, 0}, math3d.Vec4{X: 0.6, Y: 0.4}
	}
	if strings.Contains(l, "skirt") {
		return [4]uint16{VRMHips, 0, 0, 0}, math3d.Vec4{X: 1}
	}
	if strings.Contains(l, "collar") {
		return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
	}
	// On garment_bodice, keep arm-transferred weights strictly on the sleeves/cuffs (|X| >= 0.155)
	// and clamp torso vertices (|X| < 0.155) to spine/chest/upperChest so the culled VRoid chest gap
	// never leaks UpperArm rotations onto the front bodice.
	if strings.Contains(l, "bodice") {
		ax := float32(math.Abs(float64(rawPos.X)))
		if ax < 0.155 {
			torsoJoint := uint16(VRMUpperChest)
			if rawPos.Y < 1.12 {
				torsoJoint = VRMChest
			}
			if rawPos.Y < 1.00 {
				torsoJoint = VRMSpine
			}
			if rawPos.Y < 0.94 {
				torsoJoint = VRMHips
			}
			for k := range 4 {
				if isArmJoint(mj[k]) {
					mj[k] = torsoJoint
				}
			}
		}
	}
	return mj, mw
}

func classifyKilnWardrobePart(name string) (WardrobeSlot, WardrobeTintRole) {
	l := strings.ToLower(name)
	switch {
	case strings.Contains(l, "outfit_body"):
		return SlotBase, TintNone
	case strings.Contains(l, "outfit_shoes"):
		return SlotBase, TintShoe
	case strings.Contains(l, "outfit_dress"):
		return SlotBase, TintTop
	case strings.Contains(l, "circlet") || strings.Contains(l, "laurel"):
		return SlotHelm, TintTrim
	case strings.Contains(l, "brow_gem"):
		return SlotHelm, TintGem
	case strings.Contains(l, "halo_ring"):
		return SlotCloak, TintTrim
	case strings.Contains(l, "halo_star"):
		return SlotCloak, TintGem
	case strings.Contains(l, "pauldron_trim"):
		return SlotShoulders, TintTrim
	case strings.Contains(l, "pauldron"):
		return SlotShoulders, TintCloak
	case strings.Contains(l, "cape_drape"):
		return SlotCloak, TintCloak
	case strings.Contains(l, "mantle_trim") || strings.Contains(l, "hem_trim"):
		return SlotCloak, TintTrim
	case strings.Contains(l, "waist_belt"):
		return SlotChest, TintTrim
	case strings.Contains(l, "brooch") || strings.Contains(l, "clasp"):
		return SlotChest, TintGem
	case strings.Contains(l, "skirt_hem_trim"):
		return SlotBase, TintTrim
	case strings.Contains(l, "skirt"):
		return SlotBase, TintSkirt
	case strings.Contains(l, "boot_rim"):
		return SlotBase, TintTrim
	case strings.Contains(l, "boot"):
		return SlotBase, TintShoe
	case strings.Contains(l, "collar_trim") || strings.Contains(l, "cuff_rim"):
		return SlotBase, TintTrim
	default:
		return SlotBase, TintTop
	}
}

// LoadKilnWeaponGLB decodes a Kiln CAD weapon .glb and binds every multi-material
// primitive directly to base's VRMRightHand joint in a natural RPG stance
// (swords/daggers angled gracefully downward-outward; staves/hammers/bows upright-outward).
func LoadKilnWeaponGLB(raw []byte, base *VRMAvatar, kind string) ([]KilnWeaponPart, error) {
	if base == nil || base.Rig == nil {
		return nil, fmt.Errorf("toonchar: LoadKilnWeaponGLB requires a loaded base VRMAvatar")
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse kiln weapon glb (%s): %w", kind, err)
	}
	_ = doc.ComputeWorldMatrices()

	handPos := base.Rig.RestWorld[VRMRightHand].TransformPoint(math3d.Vec3{})
	scale := base.Scale
	if scale <= 0 {
		scale = 1
	}

	// Build a clean orthonormal grip frame in VRM rest space that lands in a natural
	// RPG hero stance after VRMRightUpperArm drops by +1.16 rad around +Z in idle.
	var idleAxis math3d.Vec3
	switch kind {
	case "staff":
		idleAxis = math3d.Vec3{X: -0.18, Y: 0.96, Z: 0.20}.Norm()
	case "hammer":
		idleAxis = math3d.Vec3{X: -0.24, Y: 0.93, Z: 0.26}.Norm()
	case "bow":
		idleAxis = math3d.Vec3{X: -0.16, Y: 0.96, Z: 0.22}.Norm()
	default:
		// Swords, claymores, frostblades, daggers: heroic Genshin downward-outward grip
		idleAxis = math3d.Vec3{X: -0.34, Y: -0.84, Z: 0.42}.Norm()
	}
	unDrop := math3d.RotateZ(-1.16)
	restY := unDrop.TransformDir(idleAxis).Norm()
	ref := math3d.Vec3{Z: 1}
	if math.Abs(float64(restY.Dot(ref))) > 0.90 {
		ref = math3d.Vec3{X: 1}
	}
	restX := ref.Cross(restY).Norm()
	restZ := restX.Cross(restY).Norm()
	gripMat := math3d.Mat4{
		restX.X * scale, restX.Y * scale, restX.Z * scale, 0,
		restY.X * scale, restY.Y * scale, restY.Z * scale, 0,
		restZ.X * scale, restZ.Y * scale, restZ.Z * scale, 0,
		handPos.X, handPos.Y, handPos.Z, 1,
	}

	var out []KilnWeaponPart
	for ni := range doc.Nodes {
		gn := &doc.Nodes[ni]
		if gn.Mesh < 0 || gn.Mesh >= len(doc.Meshes) {
			continue
		}
		mesh := &doc.Meshes[gn.Mesh]
		xform := gripMat.Mul(gn.WorldMatrix)
		for _, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			var sm render3d.SkinnedMesh
			sm.JointCount = VRMJointCount
			sm.Positions = make([]math3d.Vec3, len(prim.Positions))
			sm.Normals = make([]math3d.Vec3, len(prim.Positions))
			sm.UVs = make([]math3d.Vec2, len(prim.Positions))
			sm.Joints = make([][4]uint16, len(prim.Positions))
			sm.Weights = make([]math3d.Vec4, len(prim.Positions))
			for i, p := range prim.Positions {
				sm.Positions[i] = xform.TransformPoint(p)
				if i < len(prim.Normals) && prim.Normals[i].LenSq() > 1e-8 {
					sm.Normals[i] = xform.TransformDir(prim.Normals[i]).Norm()
				} else {
					sm.Normals[i] = math3d.Vec3Up()
				}
				if i < len(prim.TexCoords0) {
					sm.UVs[i] = prim.TexCoords0[i]
				}
				sm.Joints[i] = [4]uint16{VRMRightHand, 0, 0, 0}
				sm.Weights[i] = math3d.Vec4{X: 1}
			}
			if len(prim.Indices) > 0 {
				sm.Indices = append([]uint32(nil), prim.Indices...)
			} else {
				sm.Indices = make([]uint32, len(prim.Positions))
				for i := range prim.Positions {
					sm.Indices[i] = uint32(i)
				}
			}

			col := [3]float32{0.88, 0.88, 0.92}
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				bf := doc.Materials[prim.Material].BaseColorFactor
				// Convert glTF linear factor to crisp sRGB-equivalent display tint for toon shader
				col = [3]float32{linearToSRGB01(bf.X), linearToSRGB01(bf.Y), linearToSRGB01(bf.Z)}
			}
			out = append(out, KilnWeaponPart{
				Name:      mesh.Name,
				BaseColor: col,
				Mesh:      sm,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("toonchar: kiln weapon glb (%s) contains no drawable parts", kind)
	}
	return out, nil
}

func linearToSRGB01(c float32) float32 {
	if c <= 0 {
		return 0
	}
	if c >= 1 {
		return 1
	}
	return float32(math.Pow(float64(c), 1.0/2.2))
}

// BuildStudioPedestalMesh builds a subtle low circular warm-marble sanctuary dais
// grounded at Y=0 so the Character Window 3D hero stands naturally on a light plinth.
func BuildStudioPedestalMesh() render3d.SkinnedMesh {
	var m render3d.SkinnedMesh
	m.JointCount = VRMJointCount
	const slices = 40
	addV := func(p, n math3d.Vec3, u, v float32) uint32 {
		id := uint32(len(m.Positions))
		m.Positions = append(m.Positions, p)
		m.Normals = append(m.Normals, n.Norm())
		m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: v})
		m.Joints = append(m.Joints, [4]uint16{VRMHips, 0, 0, 0})
		m.Weights = append(m.Weights, math3d.Vec4{X: 1})
		return id
	}
	// Top planar disc with radial UVs
	cIdx := addV(math3d.Vec3{Y: 0.000}, math3d.Vec3{Y: 1}, 0.5, 0.5)
	topStart := uint32(len(m.Positions))
	for s := 0; s <= slices; s++ {
		ang := float64(s) / float64(slices) * 2 * math.Pi
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		addV(math3d.Vec3{X: ca * 0.48, Y: 0.000, Z: sa * 0.48}, math3d.Vec3{Y: 1}, 0.5+ca*0.46, 0.5+sa*0.46)
	}
	for s := uint32(0); s < uint32(slices); s++ {
		m.Indices = append(m.Indices, cIdx, topStart+s+1, topStart+s)
	}
	// Slim beveled plinth rim
	rimStart := uint32(len(m.Positions))
	for s := 0; s <= slices; s++ {
		ang := float64(s) / float64(slices) * 2 * math.Pi
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		n := math3d.Vec3{X: ca, Y: 0.25, Z: sa}.Norm()
		addV(math3d.Vec3{X: ca * 0.48, Y: 0.000, Z: sa * 0.48}, n, 0.96, 0.5)
		addV(math3d.Vec3{X: ca * 0.52, Y: -0.045, Z: sa * 0.52}, n, 0.98, 0.5)
	}
	for s := uint32(0); s < uint32(slices); s++ {
		a := rimStart + s*2
		m.Indices = append(m.Indices, a, a+2, a+1, a+2, a+3, a+1)
	}
	return m
}

// BuildStudioPedestalTexture paints a soft warm-ivory sanctuary marble dais texture
// with subtle champagne-gold star-compass inlay that harmonizes with the cream Character Window.
func BuildStudioPedestalTexture() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	marbleCenter := color.NRGBA{R: 244, G: 239, B: 229, A: 255}
	marbleRim := color.NRGBA{R: 226, G: 218, B: 204, A: 255}
	gold := color.NRGBA{R: 208, G: 184, B: 126, A: 255}
	skyInlay := color.NRGBA{R: 158, G: 186, B: 218, A: 255}

	for y := range size {
		ny := (float64(y)/float64(size-1) - 0.5) * 2.0
		for x := range size {
			nx := (float64(x)/float64(size-1) - 0.5) * 2.0
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			c := blendNRGBA(marbleCenter, marbleRim, clamp01(float32(r)))
			if r > 0.88 {
				c = gold
			} else if math.Abs(r-0.80) < 0.020 || math.Abs(r-0.54) < 0.014 {
				c = blendNRGBA(c, gold, 0.72)
			} else if math.Abs(r-0.67) < 0.014 && math.Cos(ang*16.0) > 0.35 {
				c = blendNRGBA(c, skyInlay, 0.55)
			}
			if r > 0.10 && r < 0.80 && math.Abs(math.Sin(ang*4.0)) < 0.045 {
				c = blendNRGBA(c, gold, float32(0.35*(1.0-r*0.45)))
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}
