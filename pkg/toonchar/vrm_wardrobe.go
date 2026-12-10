package toonchar

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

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
	SlotNeck
	SlotTabard
	SlotWrists
	SlotHands
	SlotWaist
	SlotLegs
	SlotFeet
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
	Name    string
	Slot    WardrobeSlot
	Tint    WardrobeTintRole
	Variant string // Optional style variant (e.g. "hairpin", "wings", "headband" for SlotHelm)
	Mesh    render3d.SkinnedMesh
	Albedo  *image.RGBA // Artist-painted PNG texture (nil for solid CAD trims/gems)
}

// KilnWeaponPart holds one multi-material Kiln / CC0 weapon submesh bound to VRMRightHand.
type KilnWeaponPart struct {
	Name      string
	BaseColor [3]float32
	Mesh      render3d.SkinnedMesh
	Albedo    *image.RGBA // Embedded artist-painted PNG texture (or procedural fallback if untextured)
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
			slot, tint, variant := classifyKilnWardrobePart(partName)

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

			albedo := getMatImage(prim.Material)
			if sanitizeAccessories && albedo == nil {
				albedo = BuildAccessoryAlbedoTexture(partName, slot, tint)
			}
			parts = append(parts, KilnWardrobePart{
				Name:    partName,
				Slot:    slot,
				Tint:    tint,
				Variant: variant,
				Mesh:    sm,
				Albedo:  albedo,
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
	case SlotNeck, SlotTabard:
		return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
	case SlotShoulders:
		// Blend UpperChest with UpperArm so shoulder armor tilts gently with lowered idle arms without detaching.
		if rawPos.X >= 0 {
			return [4]uint16{VRMUpperChest, VRMLeftUpperArm, 0, 0}, math3d.Vec4{X: 0.72, Y: 0.28}
		}
		return [4]uint16{VRMUpperChest, VRMRightUpperArm, 0, 0}, math3d.Vec4{X: 0.72, Y: 0.28}
	case SlotCloak:
		if strings.Contains(l, "halo") || strings.Contains(l, "backwing") {
			return [4]uint16{VRMUpperChest, 0, 0, 0}, math3d.Vec4{X: 1}
		}
		if strings.Contains(l, "backbow") {
			return [4]uint16{VRMSpine, VRMHips, 0, 0}, math3d.Vec4{X: 0.55, Y: 0.45}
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
	case SlotWaist:
		return [4]uint16{VRMSpine, VRMHips, 0, 0}, math3d.Vec4{X: 0.55, Y: 0.45}
	case SlotWrists:
		if rawPos.X >= 0 {
			return [4]uint16{VRMLeftLowerArm, 0, 0, 0}, math3d.Vec4{X: 1}
		}
		return [4]uint16{VRMRightLowerArm, 0, 0, 0}, math3d.Vec4{X: 1}
	case SlotHands:
		if rawPos.X >= 0 {
			return [4]uint16{VRMLeftHand, 0, 0, 0}, math3d.Vec4{X: 1}
		}
		return [4]uint16{VRMRightHand, 0, 0, 0}, math3d.Vec4{X: 1}
	case SlotLegs, SlotFeet:
		if rawPos.X >= 0 {
			return [4]uint16{VRMLeftLowerLeg, 0, 0, 0}, math3d.Vec4{X: 1}
		}
		return [4]uint16{VRMRightLowerLeg, 0, 0, 0}, math3d.Vec4{X: 1}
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

func classifyKilnWardrobePart(name string) (WardrobeSlot, WardrobeTintRole, string) {
	l := strings.ToLower(name)
	switch {
	case strings.Contains(l, "outfit_body"):
		return SlotBase, TintNone, ""
	case strings.Contains(l, "outfit_shoes"):
		return SlotBase, TintShoe, ""
	case strings.Contains(l, "outfit_dress"):
		return SlotBase, TintTop, ""
	case strings.HasPrefix(l, "hairpin_"):
		if strings.Contains(l, "gem") {
			return SlotHelm, TintGem, "hairpin"
		}
		if strings.Contains(l, "trim") {
			return SlotHelm, TintTrim, "hairpin"
		}
		return SlotHelm, TintTop, "hairpin"
	case strings.HasPrefix(l, "headwing_"):
		if strings.Contains(l, "gem") {
			return SlotHelm, TintGem, "wings"
		}
		if strings.Contains(l, "trim") {
			return SlotHelm, TintTrim, "wings"
		}
		return SlotHelm, TintTop, "wings"
	case strings.HasPrefix(l, "headband_"):
		if strings.Contains(l, "gem") {
			return SlotHelm, TintGem, "headband"
		}
		if strings.Contains(l, "trim") {
			return SlotHelm, TintTrim, "headband"
		}
		return SlotHelm, TintTop, "headband"
	case strings.HasPrefix(l, "headbow_"):
		if strings.Contains(l, "gem") {
			return SlotHelm, TintGem, "bigbow"
		}
		if strings.Contains(l, "knot") || strings.Contains(l, "trim") {
			return SlotHelm, TintTrim, "bigbow"
		}
		return SlotHelm, TintTop, "bigbow"
	case strings.HasPrefix(l, "catear_"):
		if strings.Contains(l, "gem") {
			return SlotHelm, TintGem, "catears"
		}
		if strings.Contains(l, "trim") {
			return SlotHelm, TintTrim, "catears"
		}
		return SlotHelm, TintTop, "catears"
	case strings.Contains(l, "circlet") || strings.Contains(l, "laurel"):
		return SlotHelm, TintTrim, "headband"
	case strings.Contains(l, "brow_gem"):
		return SlotHelm, TintGem, "headband"
	case strings.Contains(l, "halo_ring"):
		return SlotCloak, TintTrim, "halo"
	case strings.Contains(l, "halo_star"):
		return SlotCloak, TintGem, "halo"
	case strings.HasPrefix(l, "backwing_"):
		if strings.Contains(l, "gem") {
			return SlotCloak, TintGem, "backwings"
		}
		if strings.Contains(l, "trim") {
			return SlotCloak, TintTrim, "backwings"
		}
		return SlotCloak, TintCloak, "backwings"
	case strings.HasPrefix(l, "backbow_"):
		if strings.Contains(l, "gem") {
			return SlotCloak, TintGem, "backbow"
		}
		if strings.Contains(l, "trim") {
			return SlotCloak, TintTrim, "backbow"
		}
		return SlotCloak, TintCloak, "backbow"
	case strings.Contains(l, "pauldron") && strings.Contains(l, "trim"):
		return SlotShoulders, TintTrim, ""
	case strings.Contains(l, "pauldron") && strings.Contains(l, "gem"):
		return SlotShoulders, TintGem, ""
	case strings.Contains(l, "pauldron"):
		return SlotShoulders, TintTop, ""
	case strings.Contains(l, "neck_gem"):
		return SlotNeck, TintGem, ""
	case strings.Contains(l, "neck_"):
		return SlotNeck, TintTrim, ""
	case strings.Contains(l, "tabard_gem"):
		return SlotTabard, TintGem, ""
	case strings.Contains(l, "tabard_"):
		return SlotTabard, TintTrim, ""
	case strings.Contains(l, "belt_buckle"):
		return SlotWaist, TintTrim, ""
	case strings.Contains(l, "belt_gem"):
		return SlotWaist, TintGem, ""
	case strings.Contains(l, "belt_"):
		return SlotWaist, TintTop, ""
	case strings.Contains(l, "bracer") && strings.Contains(l, "trim"):
		return SlotWrists, TintTrim, ""
	case strings.Contains(l, "bracer") && strings.Contains(l, "gem"):
		return SlotWrists, TintGem, ""
	case strings.Contains(l, "bracer"):
		return SlotWrists, TintTop, ""
	case strings.Contains(l, "gauntlet") && strings.Contains(l, "trim"):
		return SlotHands, TintTrim, ""
	case strings.Contains(l, "gauntlet"):
		return SlotHands, TintTop, ""
	case strings.Contains(l, "greave") && strings.Contains(l, "trim"):
		return SlotLegs, TintTrim, ""
	case strings.Contains(l, "greave"):
		return SlotLegs, TintTop, ""
	case strings.Contains(l, "bootwing"):
		return SlotFeet, TintTrim, ""
	case strings.Contains(l, "cape_drape"):
		return SlotCloak, TintCloak, ""
	case strings.Contains(l, "mantle_trim") || strings.Contains(l, "hem_trim"):
		return SlotCloak, TintTrim, ""
	case strings.Contains(l, "waist_belt"):
		return SlotWaist, TintTrim, ""
	case strings.Contains(l, "brooch") || strings.Contains(l, "clasp"):
		return SlotChest, TintGem, ""
	case strings.Contains(l, "skirt_hem_trim"):
		return SlotBase, TintTrim, ""
	case strings.Contains(l, "skirt"):
		return SlotBase, TintSkirt, ""
	case strings.Contains(l, "boot_rim"):
		return SlotBase, TintTrim, ""
	case strings.Contains(l, "boot"):
		return SlotBase, TintShoe, ""
	case strings.Contains(l, "collar_trim") || strings.Contains(l, "cuff_rim"):
		return SlotBase, TintTrim, ""
	default:
		return SlotBase, TintTop, ""
	}
}

// LoadKilnWeaponGLB decodes a Kiln / CC0 weapon .glb and binds every multi-material
// primitive directly to base's VRMRightHand joint by solving exact rest-pose coordinates
// against Idle_Loop frame 0 so the grip sits cleanly in the palm, blades/axe-heads orient
// edge-forward (never stabbing sideways into the dress), and every weapon clears wide skirts.
func LoadKilnWeaponGLB(raw []byte, base *VRMAvatar, kind string) ([]KilnWeaponPart, error) {
	if base == nil || base.Rig == nil {
		return nil, fmt.Errorf("toonchar: LoadKilnWeaponGLB requires a loaded base VRMAvatar")
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse kiln weapon glb (%s): %w", kind, err)
	}
	_ = doc.ComputeWorldMatrices()

	// Solve exact rest-space transform from Idle_Loop frame 0 VRMRightHand skin matrix.
	// Use the true distal palm grip center (5.5cm past the wrist joint along rest -X)
	// so every weapon handle sits squarely inside the heroine's curled fingers with zero floating!
	idleJoints := NewVRMAnimator(base.Rig).Update(0, math3d.Mat4Identity(), AnimState{})
	idleSkin := idleJoints[VRMRightHand]
	invIdleSkin, ok := idleSkin.Inverse()
	if !ok {
		invIdleSkin = math3d.Mat4Identity()
	}
	restWristPos := base.Rig.RestWorld[VRMRightHand].TransformPoint(math3d.Vec3{})
	restPalmPos := restWristPos.Add(math3d.Vec3{X: -0.055 * base.Scale, Y: -0.008 * base.Scale, Z: 0.014 * base.Scale})
	idlePalmPos := idleSkin.TransformPoint(restPalmPos)

	scale := base.Scale
	if scale <= 0 {
		scale = 1
	}

	// Desired weapon axis (+Y in model space: hilt -> blade tip / staff orb), tight palm nudge in
	// Idle world space (X < 0 is outward right of hero, Z > 0 is forward), and model-Y grip shift.
	// All Kiln CAD weapons are authored at 1:1 anime meter scale with grip centered at (0,0,0) and
	// cutting edge / recurve bow belly on +X (handbow barrel on +Z).
	var worldAxis math3d.Vec3
	var worldOffset math3d.Vec3
	var modelYShift float32
	weapScale := float32(0.96)
	switch kind {
	case "staff":
		// Upright staff held squarely in palm, gently forward-outward to clear wide skirt & pauldron.
		worldAxis = math3d.Vec3{X: 0.04, Y: 0.97, Z: 0.24}.Norm()
		worldOffset = math3d.Vec3{X: -0.028, Y: 0.000, Z: 0.024}
		modelYShift = 0.16
		weapScale = 0.94
	case "wand":
		// Compact magical wand held gracefully upward-forward right inside the palm.
		worldAxis = math3d.Vec3{X: -0.20, Y: 0.88, Z: 0.42}.Norm()
		worldOffset = math3d.Vec3{X: -0.016, Y: 0.000, Z: 0.014}
		modelYShift = 0.02
		weapScale = 0.94
	case "axe1h":
		// Single-handed crescent battleaxe hanging gracefully downward-outward with blade strictly forward.
		worldAxis = math3d.Vec3{X: -0.36, Y: -0.84, Z: 0.41}.Norm()
		worldOffset = math3d.Vec3{X: -0.018, Y: 0.000, Z: 0.016}
		modelYShift = 0.02
		weapScale = 0.96
	case "hammer":
		// Paladin warhammer hanging cleanly downward-outward from the palm.
		worldAxis = math3d.Vec3{X: -0.38, Y: -0.82, Z: 0.43}.Norm()
		worldOffset = math3d.Vec3{X: -0.022, Y: 0.000, Z: 0.018}
		modelYShift = 0.02
		weapScale = 0.94
	case "bow":
		// Vertical silverwing recurve bow: limbs along ±Y, arched belly on +X (forward), bowstring on -X.
		worldAxis = math3d.Vec3{X: -0.18, Y: 0.94, Z: 0.29}.Norm()
		worldOffset = math3d.Vec3{X: -0.040, Y: 0.010, Z: 0.032}
		modelYShift = 0.0
		weapScale = 0.92
	case "handbow":
		// Compact gilded hand crossbow: barrel along model +Z, bow limbs along model ±X.
		weapScale = 0.92
		worldOffset = math3d.Vec3{X: -0.032, Y: 0.012, Z: 0.028}
		worldAxis = math3d.Vec3{X: -0.28, Y: -0.36, Z: 0.89}.Norm()
	case "sword":
		// One-handed knight sword angled gracefully downward-outward from the palm.
		worldAxis = math3d.Vec3{X: -0.36, Y: -0.84, Z: 0.41}.Norm()
		worldOffset = math3d.Vec3{X: -0.016, Y: 0.000, Z: 0.014}
		modelYShift = 0.02
		weapScale = 0.96
	case "dagger":
		worldAxis = math3d.Vec3{X: -0.34, Y: -0.84, Z: 0.42}.Norm()
		worldOffset = math3d.Vec3{X: -0.014, Y: 0.000, Z: 0.012}
		modelYShift = 0.00
		weapScale = 0.94
	case "astral":
		// Starfall greatsword: majestic downward-outward anime knight stance.
		worldAxis = math3d.Vec3{X: -0.38, Y: -0.82, Z: 0.43}.Norm()
		worldOffset = math3d.Vec3{X: -0.020, Y: 0.000, Z: 0.016}
		modelYShift = 0.02
		weapScale = 0.84
	default:
		// Frost runeblade and default longswords.
		worldAxis = math3d.Vec3{X: -0.38, Y: -0.82, Z: 0.43}.Norm()
		worldOffset = math3d.Vec3{X: -0.018, Y: 0.000, Z: 0.016}
		modelYShift = 0.02
		weapScale = 0.96
	}
	scale *= weapScale

	var worldX, worldY, worldZ math3d.Vec3
	if kind == "handbow" {
		// Crossbow barrel points along model +Z, bow arms along model ±X (tilted slightly to clear dress).
		worldZ = worldAxis
		upRef := math3d.Vec3{X: -0.24, Y: 0.97, Z: 0}.Norm()
		worldX = upRef.Cross(worldZ).Norm()
		worldY = worldZ.Cross(worldX).Norm()
	} else {
		// Project world +Z perpendicular to worldY so model +X (axe cutting edge, recurve bow belly,
		// wide crossguard) ALWAYS points strictly FORWARD (+Z) whether worldY points up or down,
		// keeping a strictly right-handed basis (worldZ = worldX × worldY, det = +1).
		worldY = worldAxis
		fwdRef := math3d.Vec3{X: 0, Y: 0, Z: 1}
		if math.Abs(float64(worldY.Dot(fwdRef))) > 0.95 {
			fwdRef = math3d.Vec3{X: 0, Y: 1, Z: 0}
		}
		worldX = fwdRef.Sub(worldY.Scale(fwdRef.Dot(worldY))).Norm()
		worldZ = worldX.Cross(worldY).Norm()
	}

	gripOrigin := idlePalmPos.Add(worldOffset)
	desiredIdle := math3d.Mat4{
		worldX.X * scale, worldX.Y * scale, worldX.Z * scale, 0,
		worldY.X * scale, worldY.Y * scale, worldY.Z * scale, 0,
		worldZ.X * scale, worldZ.Y * scale, worldZ.Z * scale, 0,
		gripOrigin.X, gripOrigin.Y, gripOrigin.Z, 1,
	}
	if modelYShift != 0 {
		desiredIdle = desiredIdle.Mul(math3d.Translate(math3d.Vec3{Y: modelYShift}))
	}
	gripMat := invIdleSkin.Mul(desiredIdle)

	// Decode any embedded artist-painted weapon PNG texture once per image index.
	wImgCache := make(map[int]*image.RGBA)
	getWeapImage := func(matIdx int) *image.RGBA {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return nil
		}
		mat := doc.Materials[matIdx]
		if mat.BaseColorTexture == nil {
			return nil
		}
		ti := mat.BaseColorTexture.TextureIndex
		if ti < 0 || ti >= len(doc.Textures) {
			return nil
		}
		src := doc.Textures[ti].Source
		if src < 0 || src >= len(doc.Images) {
			return nil
		}
		if cached, ok := wImgCache[src]; ok {
			return cached
		}
		dec, err := doc.DecodeImage(src)
		if err != nil || dec == nil {
			return nil
		}
		rgba := downscaleRGBA(dec, 512)
		wImgCache[src] = rgba
		return rgba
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

			albedo := getWeapImage(prim.Material)
			col := [3]float32{1, 1, 1}
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				bf := doc.Materials[prim.Material].BaseColorFactor
				col = [3]float32{linearToSRGB01(bf.X), linearToSRGB01(bf.Y), linearToSRGB01(bf.Z)}
			}
			if albedo == nil {
				albedo = BuildWeaponAlbedoRGBA(mesh.Name)
			}
			out = append(out, KilnWeaponPart{
				Name:      mesh.Name,
				BaseColor: col,
				Mesh:      sm,
				Albedo:    albedo,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("toonchar: kiln weapon glb (%s) contains no drawable parts", kind)
	}
	return out, nil
}

// LoadKilnOffhandGLB decodes a CC0 KayKit shield or spellbook .glb and binds every
// submesh to base's VRMLeftHand joint by solving exact rest-pose coordinates against
// Idle_Loop frame 0 so shields sit cleanly on the outer left forearm/hand and open
// grimoires float gracefully beside the left palm.
func LoadKilnOffhandGLB(raw []byte, base *VRMAvatar, kind string) ([]KilnWeaponPart, error) {
	if base == nil || base.Rig == nil {
		return nil, fmt.Errorf("toonchar: LoadKilnOffhandGLB requires a loaded base VRMAvatar")
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse kiln offhand glb (%s): %w", kind, err)
	}
	_ = doc.ComputeWorldMatrices()

	// Solve exact rest-space transform from Idle_Loop frame 0 VRMLeftHand skin matrix.
	idleJoints := NewVRMAnimator(base.Rig).Update(0, math3d.Mat4Identity(), AnimState{})
	idleSkin := idleJoints[VRMLeftHand]
	invIdleSkin, ok := idleSkin.Inverse()
	if !ok {
		invIdleSkin = math3d.Mat4Identity()
	}
	restHandPos := base.Rig.RestWorld[VRMLeftHand].TransformPoint(math3d.Vec3{})
	idleHandPos := idleSkin.TransformPoint(restHandPos)

	scale := base.Scale
	if scale <= 0 {
		scale = 1
	}

	var offScale float32
	var offset math3d.Vec3
	var rot math3d.Mat4
	switch kind {
	case "grimoire":
		// Open floating catalyst/grimoire hovering cleanly beside & slightly above the left palm.
		offScale = 1.00 * scale
		offset = math3d.Vec3{X: 0.132, Y: 0.125, Z: 0.088}
		rot = math3d.RotateY(0.45).Mul(math3d.RotateX(0.48)).Mul(math3d.RotateZ(-0.16))
	case "codex":
		// Closed gilded spellbook hovering gracefully beside the left palm.
		offScale = 1.02 * scale
		offset = math3d.Vec3{X: 0.125, Y: 0.115, Z: 0.085}
		rot = math3d.RotateY(0.65).Mul(math3d.RotateX(0.32)).Mul(math3d.RotateZ(-0.22))
	case "square":
		// Royal Tower Shield: commanding full-size paladin shield (~46x68cm) clearing wide dresses.
		offScale = 1.54 * scale
		offset = math3d.Vec3{X: 0.128, Y: 0.085, Z: 0.056}
		rot = math3d.RotateY(0.68).Mul(math3d.RotateX(-0.06)).Mul(math3d.RotateZ(0.05))
	case "badge", "spikes":
		// Ornate radiant kite / spiked heater shield (~43x55cm) held crisply on outer left arm.
		offScale = 1.42 * scale
		offset = math3d.Vec3{X: 0.122, Y: 0.065, Z: 0.052}
		rot = math3d.RotateY(0.70).Mul(math3d.RotateX(-0.07)).Mul(math3d.RotateZ(0.05))
	default:
		// Round buckler shield (round, barbarian, ~44cm diameter) held on the outer left arm facing outward-front.
		offScale = 1.38 * scale
		offset = math3d.Vec3{X: 0.116, Y: 0.055, Z: 0.048}
		rot = math3d.RotateY(0.70).Mul(math3d.RotateX(-0.07)).Mul(math3d.RotateZ(0.05))
	}

	desiredIdle := math3d.Translate(idleHandPos.Add(offset)).
		Mul(rot).
		Mul(math3d.Scale(math3d.Vec3{X: offScale, Y: offScale, Z: offScale}))
	gripMat := invIdleSkin.Mul(desiredIdle)

	imgCache := make(map[int]*image.RGBA)
	getOffImage := func(matIdx int) *image.RGBA {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return nil
		}
		mat := doc.Materials[matIdx]
		if mat.BaseColorTexture == nil {
			return nil
		}
		ti := mat.BaseColorTexture.TextureIndex
		if ti < 0 || ti >= len(doc.Textures) {
			return nil
		}
		src := doc.Textures[ti].Source
		if src < 0 || src >= len(doc.Images) {
			return nil
		}
		if cached, ok := imgCache[src]; ok {
			return cached
		}
		dec, err := doc.DecodeImage(src)
		if err != nil || dec == nil {
			return nil
		}
		rgba := downscaleRGBA(dec, 512)
		imgCache[src] = rgba
		return rgba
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
				sm.Joints[i] = [4]uint16{VRMLeftHand, 0, 0, 0}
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
			albedo := getOffImage(prim.Material)
			col := [3]float32{1, 1, 1}
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				bf := doc.Materials[prim.Material].BaseColorFactor
				col = [3]float32{linearToSRGB01(bf.X), linearToSRGB01(bf.Y), linearToSRGB01(bf.Z)}
			}
			if albedo == nil {
				albedo = BuildWeaponAlbedoRGBA(mesh.Name)
			}
			out = append(out, KilnWeaponPart{
				Name:      mesh.Name,
				BaseColor: col,
				Mesh:      sm,
				Albedo:    albedo,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("toonchar: kiln offhand glb (%s) contains no drawable parts", kind)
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

var (
	painterlyTexMu      sync.Mutex
	weaponTexNRGBACache = make(map[string]*image.NRGBA)
	weaponTexRGBACache  = make(map[string]*image.RGBA)
	accTexRGBACache     = make(map[string]*image.RGBA)
)

func classifyWeaponTextureArchetype(partName string) string {
	l := strings.ToLower(partName)
	switch {
	case strings.Contains(l, "page"):
		return "page"
	case strings.Contains(l, "cover"):
		return "cover"
	case strings.Contains(l, "shield"):
		return "shield"
	case strings.Contains(l, "gem") || strings.Contains(l, "orb") || strings.Contains(l, "crystal") || strings.Contains(l, "string") || strings.Contains(l, "star"):
		return "gem"
	case strings.Contains(l, "haft") || strings.Contains(l, "grip") || strings.Contains(l, "shaft") || strings.Contains(l, "riser") || strings.Contains(l, "stock"):
		return "grip"
	case strings.Contains(l, "wing"):
		return "wing"
	case strings.Contains(l, "guard") || strings.Contains(l, "pommel") || strings.Contains(l, "collar") || strings.Contains(l, "band") || strings.Contains(l, "crescent") || strings.Contains(l, "bow") || strings.Contains(l, "frame") || strings.Contains(l, "clasp") || strings.Contains(l, "trim") || strings.Contains(l, "vine") || strings.Contains(l, "cross"):
		return "gold"
	default:
		return "blade"
	}
}

// BuildWeaponAlbedoRGBA returns a cached 512x512 RGBA painterly texture shared by
// weapon and offhand submeshes of the same material archetype so GPU uploads dedupe.
func BuildWeaponAlbedoRGBA(partName string) *image.RGBA {
	arch := classifyWeaponTextureArchetype(partName)
	painterlyTexMu.Lock()
	if cached, ok := weaponTexRGBACache[arch]; ok {
		painterlyTexMu.Unlock()
		return cached
	}
	painterlyTexMu.Unlock()

	nrgba := BuildWeaponAlbedoTexture(partName)
	rgba := image.NewRGBA(nrgba.Bounds())
	draw.Draw(rgba, rgba.Bounds(), nrgba, nrgba.Bounds().Min, draw.Src)

	painterlyTexMu.Lock()
	weaponTexRGBACache[arch] = rgba
	painterlyTexMu.Unlock()
	return rgba
}

// BuildWeaponAlbedoTexture synthesizes a crisp 512x512 Genshin-style painterly
// weapon/offhand surface texture (brushed blade steel with arcane fuller glow,
// engraved gold filigree, enameled shield sunburst, parchment spell-circle pages,
// embossed grimoire leather, diamond-wrapped leather grip, or crystalline caustic
// facets) multiplied cleanly by each submesh's base color tint.
func BuildWeaponAlbedoTexture(partName string) *image.NRGBA {
	arch := classifyWeaponTextureArchetype(partName)
	painterlyTexMu.Lock()
	if cached, ok := weaponTexNRGBACache[arch]; ok {
		painterlyTexMu.Unlock()
		return cached
	}
	painterlyTexMu.Unlock()

	const size = 512
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			var r, g, b float64
			switch arch {
			case "page":
				// Warm illuminated vellum parchment with glowing golden arcane circle & script lines
				nx := (u - 0.5) * 2.0
				ny := (v - 0.5) * 2.0
				rad := math.Hypot(nx, ny)
				ang := math.Atan2(ny, nx)
				fiber := math.Sin(u*110.0+v*23.0)*0.018 + math.Cos(v*85.0-u*17.0)*0.018
				vignette := 1.0 - 0.14*math.Min(1.0, rad*rad)
				base := 0.94*vignette + fiber
				r, g, b = base*1.02, base*0.99, base*0.92
				// Concentric golden magic circle & 8-point star glyphs
				if math.Abs(rad-0.68) < 0.022 || math.Abs(rad-0.46) < 0.016 {
					r, g, b = 1.00, 0.88, 0.52
				} else if rad < 0.68 && rad > 0.46 && math.Cos(ang*12.0) > 0.65 {
					r, g, b = 0.98, 0.86, 0.55
				} else if rad < 0.44 && math.Abs(math.Sin(ang*4.0)) < 0.045 {
					r, g, b = 0.95, 0.82, 0.48
				}
				// Fine horizontal arcane script lines near top/bottom margins
				if (v > 0.14 && v < 0.24) || (v > 0.76 && v < 0.86) {
					line := math.Sin(v*180.0) * math.Sin(u*48.0+math.Floor(v*30.0))
					if line > 0.45 && u > 0.12 && u < 0.88 {
						r *= 0.80
						g *= 0.76
						b *= 0.68
					}
				}
			case "cover":
				// Royal embossed bookbinding leather with gilded border scrollwork & pebble grain
				grain := math.Sin(u*190.0+math.Sin(v*60.0)*2.0)*0.028 + math.Cos(v*170.0+u*40.0)*0.022
				bx := math.Min(u, 1.0-u)
				by := math.Min(v, 1.0-v)
				border := math.Min(bx, by)
				lum := 0.88 + grain
				r, g, b = lum*1.02, lum*0.98, lum*0.96
				if border > 0.07 && border < 0.105 {
					scroll := 0.06 * math.Sin((u+v)*90.0)
					r, g, b = 1.02+scroll, 0.94+scroll, 0.76+scroll
				} else if border < 0.04 {
					r *= 0.84
					g *= 0.82
					b *= 0.82
				}
			case "shield":
				// Brushed enameled shield face with subtle radial sunburst sheen & engraved perimeter flute
				nx := (u - 0.5) * 2.0
				ny := (v - 0.5) * 2.0
				rad := math.Hypot(nx, ny)
				ang := math.Atan2(ny, nx)
				sunburst := 0.045 * math.Cos(ang*16.0) * math.Exp(-rad*1.1)
				dome := 0.15 * (1.0 - math.Min(1.0, rad*rad*0.85))
				brush := math.Sin(rad*140.0)*0.018 + math.Sin(u*95.0-v*75.0)*0.014
				flute := 0.0
				if math.Abs(rad-0.78) < 0.032 {
					flute = 0.12
				} else if math.Abs(rad-0.73) < 0.018 {
					flute = -0.14
				}
				lum := 0.86 + dome + sunburst + brush + flute
				r, g, b = lum*0.99, lum*1.00, lum*1.03
			case "wing":
				// Layered directional feather barbs with pearlescent sheen
				barb := math.Sin(v*160.0+math.Sin(u*14.0)*3.5)*0.055 + math.Cos(u*36.0)*0.03
				quill := 0.0
				if math.Abs(u-0.5) < 0.035 {
					quill = 0.10 * (1.0 - math.Abs(u-0.5)/0.035)
				}
				tipGlow := 0.10 * v
				lum := 0.88 + barb + quill + tipGlow
				r, g, b = lum*1.01, lum*1.00, lum*1.02
			case "gem":
				// Faceted crystal inner glow + caustic star highlight
				dx := math.Abs(u - 0.5)
				dy := math.Abs(v - 0.5)
				facet := math.Sin((u+v)*24.0)*0.09 + math.Cos((u-v)*20.0)*0.09
				star := math.Exp(-math.Min(dx, dy)*26.0) * 0.22 * math.Exp(-(dx+dy)*2.5)
				core := 1.0 - math.Min(1.0, (dx+dy)*1.10)
				lum := 0.78 + 0.30*core + facet + star
				r, g, b = lum*0.96, lum*1.01, lum*1.06
			case "grip":
				// Criss-cross leather wrap bands with warm stitching highlights
				diag1 := math.Abs(math.Mod(u*7.0+v*12.0, 1.0) - 0.5)
				diag2 := math.Abs(math.Mod(u*7.0-v*12.0+12.0, 1.0) - 0.5)
				groove := 0.0
				if diag1 < 0.065 || diag2 < 0.065 {
					groove = -0.22
				} else if diag1 < 0.10 || diag2 < 0.10 {
					groove = 0.06
				}
				grain := math.Sin(v*135.0+u*21.0)*0.028 + math.Cos(u*110.0-v*37.0)*0.018
				lum := 0.90 + groove + grain
				r, g, b = lum*1.02, lum*0.97, lum*0.93
			case "gold":
				// Brushed champagne-gold filigree with engraved floral wave & bevel sheen
				wave := math.Sin(u*math.Pi*16.0)*math.Cos(v*math.Pi*8.0)*0.09 + math.Sin(v*math.Pi*32.0)*0.04
				brush := math.Sin(u*190.0+v*15.0) * 0.018
				bevel := 0.14 * math.Sin(u*math.Pi)
				lum := 0.87 + bevel + wave + brush
				r, g, b = lum*1.04, lum*0.99, lum*0.89
			default:
				// Brushed anime fantasy blade steel: bright beveled edge, dark fuller center, glowing etched runes
				centerDist := math.Abs(u - 0.5)
				edgeSheen := 0.20 * math.Pow(math.Min(1.0, centerDist*2.1), 1.5)
				fuller := 0.0
				if centerDist < 0.085 {
					fuller = -0.18 * (1.0 - centerDist/0.085)
				}
				damascus := math.Sin(v*64.0+math.Sin(u*28.0)*2.4)*0.025 + math.Sin(u*180.0)*0.02
				runeGlow := 0.0
				if centerDist < 0.095 {
					rv := math.Mod(v*10.0, 1.0)
					chev := math.Abs(rv - 0.5 - centerDist*2.4)
					if chev < 0.055 {
						runeGlow = 0.30
					}
				}
				lum := 0.84 + edgeSheen + fuller + damascus
				r = lum*0.97 + runeGlow*0.75
				g = lum*0.99 + runeGlow*0.95
				b = lum*1.03 + runeGlow*1.10
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp01(float32(r)) * 255),
				G: uint8(clamp01(float32(g)) * 255),
				B: uint8(clamp01(float32(b)) * 255),
				A: 255,
			})
		}
	}

	painterlyTexMu.Lock()
	weaponTexNRGBACache[arch] = img
	painterlyTexMu.Unlock()
	return img
}

func classifyAccessoryTextureArchetype(partName string, slot WardrobeSlot, tint WardrobeTintRole) string {
	l := strings.ToLower(partName)
	switch {
	case tint == TintGem:
		return "acc_gem"
	case strings.Contains(l, "wing") || strings.Contains(l, "feather"):
		return "acc_feather"
	case strings.Contains(l, "catear"):
		return "acc_velvet"
	case strings.Contains(l, "bow") || strings.Contains(l, "hairpin") || strings.Contains(l, "headband") || strings.Contains(l, "cape"):
		if tint == TintTrim {
			return "acc_gold"
		}
		return "acc_silk"
	case tint == TintTrim || slot == SlotNeck || slot == SlotTabard:
		return "acc_gold"
	case slot == SlotWaist:
		return "acc_leather"
	default:
		// Pauldrons, bracers, gauntlets, greaves: enameled knight plate with filigree trim
		return "acc_armor"
	}
}

// BuildAccessoryAlbedoTexture returns a cached 512x512 painterly RGBA surface
// texture matched to each accessory's material archetype (feathers, satin ribbon,
// plush velvet cat ears, engraved enamel armor plate, stitched belt leather,
// faceted crystals, or brushed champagne gold filigree).
func BuildAccessoryAlbedoTexture(partName string, slot WardrobeSlot, tint WardrobeTintRole) *image.RGBA {
	arch := classifyAccessoryTextureArchetype(partName, slot, tint)
	painterlyTexMu.Lock()
	if cached, ok := accTexRGBACache[arch]; ok {
		painterlyTexMu.Unlock()
		return cached
	}
	painterlyTexMu.Unlock()

	const size = 512
	rgba := image.NewRGBA(image.Rect(0, 0, size, size))

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			var r, g, b float64
			switch arch {
			case "acc_gem":
				dx := math.Abs(u - 0.5)
				dy := math.Abs(v - 0.5)
				facet := math.Sin((u+v)*26.0)*0.09 + math.Cos((u-v)*22.0)*0.09
				star := math.Exp(-math.Min(dx, dy)*24.0) * 0.24 * math.Exp(-(dx+dy)*2.2)
				core := 1.0 - math.Min(1.0, (dx+dy)*1.12)
				lum := 0.80 + 0.28*core + facet + star
				r, g, b = lum*0.97, lum*1.01, lum*1.06
			case "acc_feather":
				// Soft fine feather barbs & luminous pearl tip gradient
				barb := math.Sin(v*170.0+math.Sin(u*16.0)*3.8)*0.06 + math.Cos(u*44.0+v*18.0)*0.025
				quill := 0.0
				if math.Abs(u-0.5) < 0.04 {
					quill = 0.09 * (1.0 - math.Abs(u-0.5)/0.04)
				}
				lum := 0.89 + barb + quill + 0.08*math.Sin(v*math.Pi)
				r, g, b = lum*1.01, lum*1.00, lum*1.03
			case "acc_velvet":
				// Plush fine velvet/fur grain with soft warm inner shading
				fur := math.Sin(u*150.0+math.Sin(v*90.0)*2.0)*0.03 + math.Cos(v*180.0+u*35.0)*0.025
				sheen := 0.10 * math.Sin(u*math.Pi) * math.Sin(v*math.Pi)
				lum := 0.88 + sheen + fur
				r, g, b = lum*1.02, lum*0.98, lum*1.00
			case "acc_silk":
				// Fine diagonal satin twill weave + delicate scalloped lace edge sheen
				twill := math.Sin((u*180.0 + v*180.0)) * 0.022
				fold := 0.09*math.Sin(u*math.Pi*4.0)*0.5 + 0.08*math.Sin(v*math.Pi)
				lace := 0.0
				if v < 0.12 || v > 0.88 {
					if math.Sin(u*math.Pi*24.0) > 0.25 {
						lace = 0.10
					}
				}
				lum := 0.90 + twill + fold + lace
				r, g, b = lum*1.02, lum*1.00, lum*1.01
			case "acc_leather":
				// Pebbled saddle leather with crisp parallel gold edge stitching
				grain := math.Sin(u*175.0+math.Cos(v*120.0)*2.5)*0.032 + math.Cos(v*160.0)*0.022
				lum := 0.88 + grain
				r, g, b = lum*1.02, lum*0.97, lum*0.93
				if (math.Abs(v-0.14) < 0.022 || math.Abs(v-0.86) < 0.022) && math.Sin(u*math.Pi*36.0) > 0.2 {
					r, g, b = 1.04, 0.96, 0.78
				}
			case "acc_gold":
				// Brushed champagne gold filigree with engraved scroll relief
				wave := math.Sin(u*math.Pi*16.0)*math.Cos(v*math.Pi*8.0)*0.085 + math.Sin(v*math.Pi*28.0)*0.035
				bevel := 0.12 * math.Sin(u*math.Pi)
				brush := math.Sin(u*200.0) * 0.016
				lum := 0.88 + bevel + wave + brush
				r, g, b = lum*1.04, lum*0.99, lum*0.89
			default:
				// Enameled knight armor plate: smooth curved specular gradient + recessed filigree border
				brush := math.Sin(u*150.0+v*24.0)*0.022 + math.Cos(v*95.0)*0.018
				dome := 0.12 * math.Sin(u*math.Pi) * math.Sin(v*math.Pi)
				bx := math.Min(u, 1.0-u)
				by := math.Min(v, 1.0-v)
				border := math.Min(bx, by)
				filigree := 0.0
				if border > 0.06 && border < 0.10 {
					filigree = 0.11 + 0.04*math.Sin((u+v)*80.0)
				} else if border >= 0.10 && border < 0.12 {
					filigree = -0.10
				}
				lum := 0.87 + dome + brush + filigree
				r, g, b = lum*0.99, lum*1.00, lum*1.03
			}
			rgba.SetRGBA(x, y, color.RGBA{
				R: uint8(clamp01(float32(r)) * 255),
				G: uint8(clamp01(float32(g)) * 255),
				B: uint8(clamp01(float32(b)) * 255),
				A: 255,
			})
		}
	}

	painterlyTexMu.Lock()
	accTexRGBACache[arch] = rgba
	painterlyTexMu.Unlock()
	return rgba
}
