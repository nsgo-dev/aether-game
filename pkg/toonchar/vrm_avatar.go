package toonchar

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// 25-bone humanoid + secondary-motion skeleton indices mapped from VRMC_vrm 1.0
// humanBones plus 3-link hair spring chain and 4-flap skirt spring bones.
const (
	VRMHips          = 0
	VRMSpine         = 1
	VRMChest         = 2
	VRMUpperChest    = 3
	VRMNeck          = 4
	VRMHead          = 5
	VRMLeftUpperArm  = 6
	VRMLeftLowerArm  = 7
	VRMLeftHand      = 8
	VRMRightUpperArm = 9
	VRMRightLowerArm = 10
	VRMRightHand     = 11
	VRMLeftUpperLeg  = 12
	VRMLeftLowerLeg  = 13
	VRMLeftFoot      = 14
	VRMRightUpperLeg = 15
	VRMRightLowerLeg = 16
	VRMRightFoot     = 17
	VRMHairUpper     = 18
	VRMHairMid       = 19
	VRMHairLower     = 20
	VRMSkirtFront    = 21
	VRMSkirtBack     = 22
	VRMSkirtLeft     = 23
	VRMSkirtRight    = 24
	VRMJointCount    = 25
)

// VRMPartRole identifies which material group a VRM primitive belongs to for
// dynamic hair, eye, skirt/accent, and skin tinting.
type VRMPartRole uint8

const (
	VRMPartOther VRMPartRole = iota
	VRMPartSkin
	VRMPartFaceSkin
	VRMPartFaceDecal
	VRMPartIris
	VRMPartHair
	VRMPartTop
	VRMPartSkirt
	VRMPartShoes
)

// VRMPart holds one textured skinned submesh from a VRM/glTF anime character.
type VRMPart struct {
	Name       string
	Role       VRMPartRole
	Mesh       render3d.SkinnedMesh
	Albedo     *image.RGBA // Original full-color studio artist texture
	TintAlbedo *image.RGBA // Optional grayscale-lifted texture for custom hair/eye dye
	NoOutline  bool
	FlatFace   bool
}

// VRMAvatar holds a complete multi-material VRM anime character normalized to
// 1.75m tall grounded at Y=0 with its 18-bone humanoid rig.
type VRMAvatar struct {
	Rig            *RigBundle
	Parts          []VRMPart
	MinY           float32
	Scale          float32
	JointNameToVRM map[string]uint16
}

type vrmExtJSON struct {
	Humanoid struct {
		HumanBones map[string]struct {
			Node int `json:"node"`
		} `json:"humanBones"`
	} `json:"humanoid"`
}

type vrmBoneSpec struct {
	idx    int
	name   string
	parent int
	defPos math3d.Vec3
}

var vrmBoneSpecs = []vrmBoneSpec{
	{VRMHips, "hips", -1, math3d.Vec3{X: 0, Y: 0.91, Z: 0}},
	{VRMSpine, "spine", VRMHips, math3d.Vec3{X: 0, Y: 0.96, Z: 0}},
	{VRMChest, "chest", VRMSpine, math3d.Vec3{X: 0, Y: 1.07, Z: 0}},
	{VRMUpperChest, "upperChest", VRMChest, math3d.Vec3{X: 0, Y: 1.18, Z: 0}},
	{VRMNeck, "neck", VRMUpperChest, math3d.Vec3{X: 0, Y: 1.32, Z: 0}},
	{VRMHead, "head", VRMNeck, math3d.Vec3{X: 0, Y: 1.40, Z: 0}},
	{VRMLeftUpperArm, "leftUpperArm", VRMUpperChest, math3d.Vec3{X: 0.11, Y: 1.29, Z: 0}},
	{VRMLeftLowerArm, "leftLowerArm", VRMLeftUpperArm, math3d.Vec3{X: 0.33, Y: 1.29, Z: 0}},
	{VRMLeftHand, "leftHand", VRMLeftLowerArm, math3d.Vec3{X: 0.54, Y: 1.29, Z: 0}},
	{VRMRightUpperArm, "rightUpperArm", VRMUpperChest, math3d.Vec3{X: -0.11, Y: 1.29, Z: 0}},
	{VRMRightLowerArm, "rightLowerArm", VRMRightUpperArm, math3d.Vec3{X: -0.33, Y: 1.29, Z: 0}},
	{VRMRightHand, "rightHand", VRMRightLowerArm, math3d.Vec3{X: -0.54, Y: 1.29, Z: 0}},
	{VRMLeftUpperLeg, "leftUpperLeg", VRMHips, math3d.Vec3{X: 0.08, Y: 0.87, Z: 0}},
	{VRMLeftLowerLeg, "leftLowerLeg", VRMLeftUpperLeg, math3d.Vec3{X: 0.08, Y: 0.52, Z: 0}},
	{VRMLeftFoot, "leftFoot", VRMLeftLowerLeg, math3d.Vec3{X: 0.08, Y: 0.10, Z: 0}},
	{VRMRightUpperLeg, "rightUpperLeg", VRMHips, math3d.Vec3{X: -0.08, Y: 0.87, Z: 0}},
	{VRMRightLowerLeg, "rightLowerLeg", VRMRightUpperLeg, math3d.Vec3{X: -0.08, Y: 0.52, Z: 0}},
	{VRMRightFoot, "rightFoot", VRMRightLowerLeg, math3d.Vec3{X: -0.08, Y: 0.10, Z: 0}},
	// Secondary spring-bone hair chain behind the head (driven by velocity, turns & wind).
	{VRMHairUpper, "hairUpper", VRMHead, math3d.Vec3{X: 0, Y: 1.44, Z: -0.09}},
	{VRMHairMid, "hairMid", VRMHairUpper, math3d.Vec3{X: 0, Y: 1.24, Z: -0.11}},
	{VRMHairLower, "hairLower", VRMHairMid, math3d.Vec3{X: 0, Y: 1.04, Z: -0.12}},
	// Secondary spring-bone skirt flaps around the hips (driven by thigh collision & inertia).
	{VRMSkirtFront, "skirtFront", VRMHips, math3d.Vec3{X: 0, Y: 0.88, Z: 0.08}},
	{VRMSkirtBack, "skirtBack", VRMHips, math3d.Vec3{X: 0, Y: 0.88, Z: -0.08}},
	{VRMSkirtLeft, "skirtLeft", VRMHips, math3d.Vec3{X: 0.09, Y: 0.88, Z: 0}},
	{VRMSkirtRight, "skirtRight", VRMHips, math3d.Vec3{X: -0.09, Y: 0.88, Z: 0}},
}

// LoadVRMAvatarBytes decodes a binary VRM 1.0 / glTF 2.0 character model into
// multi-material skinned submeshes mapped cleanly to an 18-bone humanoid rig.
func LoadVRMAvatarBytes(raw []byte) (*VRMAvatar, error) {
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse vrm glb: %w", err)
	}
	_ = doc.ComputeWorldMatrices()

	// Determine bounding height across all mesh vertices.
	minY := float32(1e9)
	maxY := float32(-1e9)
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			for _, p := range prim.Positions {
				if p.Y < minY {
					minY = p.Y
				}
				if p.Y > maxY {
					maxY = p.Y
				}
			}
		}
	}
	height := maxY - minY
	if height <= 1e-4 {
		return nil, fmt.Errorf("toonchar: vrm glb has degenerate height")
	}
	scale := float32(1.75) / height

	// Build parent map for glTF nodes.
	nodeParent := make([]int, len(doc.Nodes))
	for i := range nodeParent {
		nodeParent[i] = -1
	}
	for pi, n := range doc.Nodes {
		for _, ci := range n.Children {
			if ci >= 0 && ci < len(nodeParent) {
				nodeParent[ci] = pi
			}
		}
	}

	// Map VRMC_vrm humanoid bone names to glTF node indices.
	nodeToVRM := make([]int, len(doc.Nodes))
	for i := range nodeToVRM {
		nodeToVRM[i] = -1
	}
	boneNode := make([]int, VRMJointCount)
	for i := range boneNode {
		boneNode[i] = -1
	}
	if extRaw, ok := doc.Extensions["VRMC_vrm"]; ok && len(extRaw) > 0 {
		var ext vrmExtJSON
		if err := json.Unmarshal(extRaw, &ext); err == nil {
			for _, spec := range vrmBoneSpecs {
				if hb, found := ext.Humanoid.HumanBones[spec.name]; found && hb.Node >= 0 && hb.Node < len(doc.Nodes) {
					boneNode[spec.idx] = hb.Node
					nodeToVRM[hb.Node] = spec.idx
				}
			}
		}
	}

	// Bind VRoid VRM 1.0 aim/roll/secondary sleeve, leg, hair, and skirt nodes so
	// sleeves track arms, long hair trails smoothly via spring physics, and skirts flare cleanly.
	for ni, n := range doc.Nodes {
		if nodeToVRM[ni] >= 0 {
			continue
		}
		name := n.Name
		switch {
		case strings.Contains(name, "_L_TopsUpperArm") || strings.Contains(name, "Roll_L_UpperArm"):
			nodeToVRM[ni] = VRMLeftUpperArm
		case strings.Contains(name, "_R_TopsUpperArm") || strings.Contains(name, "Roll_R_UpperArm"):
			nodeToVRM[ni] = VRMRightUpperArm
		case strings.Contains(name, "_L_UpperLeg"):
			nodeToVRM[ni] = VRMLeftUpperLeg
		case strings.Contains(name, "_R_UpperLeg"):
			nodeToVRM[ni] = VRMRightUpperLeg
		case strings.Contains(name, "J_Sec_Hair1_"):
			nodeToVRM[ni] = VRMHairUpper
		case strings.Contains(name, "J_Sec_Hair2_"):
			nodeToVRM[ni] = VRMHairMid
		case strings.Contains(name, "J_Sec_Hair3_") || strings.Contains(name, "J_Sec_Hair4_") || strings.Contains(name, "J_Sec_Hair5_"):
			nodeToVRM[ni] = VRMHairLower
		case strings.Contains(name, "SkirtFront"):
			nodeToVRM[ni] = VRMSkirtFront
		case strings.Contains(name, "SkirtBack"):
			nodeToVRM[ni] = VRMSkirtBack
		case strings.Contains(name, "_L_SkirtSide"):
			nodeToVRM[ni] = VRMSkirtLeft
		case strings.Contains(name, "_R_SkirtSide"):
			nodeToVRM[ni] = VRMSkirtRight
		}
	}

	// Resolve every glTF node to its nearest humanoid ancestor bone.
	resolvedNodeJoint := make([]uint16, len(doc.Nodes))
	for ni := range doc.Nodes {
		cur := ni
		mapped := VRMHips
		for hops := 0; cur >= 0 && hops < 64; hops++ {
			if j := nodeToVRM[cur]; j >= 0 {
				mapped = j
				break
			}
			cur = nodeParent[cur]
		}
		resolvedNodeJoint[ni] = uint16(mapped)
	}

	// Compute scaled rest world positions for the 18 humanoid bones.
	worldPos := make([]math3d.Vec3, VRMJointCount)
	for _, spec := range vrmBoneSpecs {
		ni := boneNode[spec.idx]
		if ni >= 0 && ni < len(doc.Nodes) {
			wm := doc.Nodes[ni].WorldMatrix
			worldPos[spec.idx] = math3d.Vec3{
				X: wm[12] * scale,
				Y: (wm[13] - minY) * scale,
				Z: wm[14] * scale,
			}
		} else {
			worldPos[spec.idx] = math3d.Vec3{
				X: spec.defPos.X * scale,
				Y: (spec.defPos.Y - minY) * scale,
				Z: spec.defPos.Z * scale,
			}
		}
	}

	// Build anim3d.Rig with exact local offsets between parent and child rest positions.
	descs := make([]anim3d.BoneDesc, VRMJointCount)
	for _, spec := range vrmBoneSpecs {
		tr := math3d.TransformIdentity()
		if spec.parent < 0 {
			tr.Pos = worldPos[spec.idx]
		} else {
			tr.Pos = worldPos[spec.idx].Sub(worldPos[spec.parent])
		}
		descs[spec.idx] = anim3d.BoneDesc{
			Name:   spec.name,
			Parent: spec.parent,
			Rest:   tr,
		}
	}
	rig, err := anim3d.NewRigFromBones(descs)
	if err != nil {
		return nil, fmt.Errorf("toonchar: build vrm rig: %w", err)
	}
	restPose := rig.RestPose()
	restWorld := make([]math3d.Mat4, VRMJointCount)
	computeWorldMatrices(rig, restPose, restWorld)
	invBind := make([]math3d.Mat4, VRMJointCount)
	for i := range VRMJointCount {
		inv, ok := restWorld[i].Inverse()
		if !ok {
			inv = math3d.Mat4Identity()
		}
		invBind[i] = inv
	}

	// Decode images lazily (cached per image index, downscaled to max 512px for fast GPU upload).
	imgCache := make(map[int]*image.RGBA)
	getImage := func(matIdx int) *image.RGBA {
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
		rgba := downscaleRGBA(dec, 1024)
		imgCache[src] = rgba
		return rgba
	}

	var parts []VRMPart
	drawNodes := doc.DrawableNodes()
	for _, ni := range drawNodes {
		n := doc.Nodes[ni]
		if n.Mesh < 0 || n.Mesh >= len(doc.Meshes) {
			continue
		}
		var skinJoints []int
		if n.Skin >= 0 && n.Skin < len(doc.Skins) {
			skinJoints = doc.Skins[n.Skin].Joints
		}
		mesh := doc.Meshes[n.Mesh]
		for _, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			matName := ""
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				matName = doc.Materials[prim.Material].Name
			}
			role, noOutline, flatFace := classifyVRMMaterial(matName)

			var sm render3d.SkinnedMesh
			sm.JointCount = VRMJointCount
			sm.Positions = make([]math3d.Vec3, len(prim.Positions))
			sm.Normals = make([]math3d.Vec3, len(prim.Positions))
			sm.UVs = make([]math3d.Vec2, len(prim.Positions))
			sm.Joints = make([][4]uint16, len(prim.Positions))
			sm.Weights = make([]math3d.Vec4, len(prim.Positions))

			for i, p := range prim.Positions {
				sm.Positions[i] = math3d.Vec3{
					X: p.X * scale,
					Y: (p.Y - minY) * scale,
					Z: p.Z * scale,
				}
				if i < len(prim.Normals) {
					sm.Normals[i] = prim.Normals[i]
				} else {
					sm.Normals[i] = math3d.Vec3Up()
				}
				if i < len(prim.TexCoords0) {
					sm.UVs[i] = prim.TexCoords0[i]
				}
				if i < len(prim.Joints0) && i < len(prim.Weights0) && len(skinJoints) > 0 {
					rawJ := prim.Joints0[i]
					rawW := prim.Weights0[i]
					var mj [4]uint16
					for k := range 4 {
						sj := int(rawJ[k])
						if sj >= 0 && sj < len(skinJoints) {
							gNode := skinJoints[sj]
							if gNode >= 0 && gNode < len(resolvedNodeJoint) {
								mj[k] = resolvedNodeJoint[gNode]
							}
						}
					}
					sumW := rawW.X + rawW.Y + rawW.Z + rawW.W
					if sumW > 1e-4 {
						invW := 1 / sumW
						sm.Weights[i] = math3d.Vec4{X: rawW.X * invW, Y: rawW.Y * invW, Z: rawW.Z * invW, W: rawW.W * invW}
						sm.Joints[i] = mj
					} else {
						sm.Joints[i] = [4]uint16{VRMHips, 0, 0, 0}
						sm.Weights[i] = math3d.Vec4{X: 1}
					}
				} else {
					sm.Joints[i] = [4]uint16{VRMHips, 0, 0, 0}
					sm.Weights[i] = math3d.Vec4{X: 1}
				}
			}
			if len(prim.Indices) > 0 {
				sm.Indices = append([]uint32(nil), prim.Indices...)
			} else {
				sm.Indices = make([]uint32, len(prim.Positions))
				for i := range prim.Positions {
					sm.Indices[i] = uint32(i)
				}
			}

			albedo := getImage(prim.Material)
			var tintAlbedo *image.RGBA
			if albedo != nil {
				switch role {
				case VRMPartHair:
					tintAlbedo = luminanceLiftRGBA(albedo, 1.35)
				case VRMPartIris:
					tintAlbedo = luminanceLiftRGBA(albedo, 1.55)
				}
			}

			parts = append(parts, VRMPart{
				Name:       matName,
				Role:       role,
				Mesh:       sm,
				Albedo:     albedo,
				TintAlbedo: tintAlbedo,
				NoOutline:  noOutline,
				FlatFace:   flatFace,
			})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("toonchar: vrm glb contains no drawable parts")
	}
	jointNameToVRM := make(map[string]uint16, len(doc.Nodes)+8)
	for ni, n := range doc.Nodes {
		if n.Name != "" {
			jointNameToVRM[n.Name] = resolvedNodeJoint[ni]
		}
	}
	// Register canonical secondary skirt & hair bone names used by packed CC0 outfits.
	jointNameToVRM["J_Sec_HairUpper"] = VRMHairUpper
	jointNameToVRM["J_Sec_HairMid"] = VRMHairMid
	jointNameToVRM["J_Sec_HairLower"] = VRMHairLower
	jointNameToVRM["J_Sec_SkirtFront"] = VRMSkirtFront
	jointNameToVRM["J_Sec_SkirtBack"] = VRMSkirtBack
	jointNameToVRM["J_Sec_SkirtLeft"] = VRMSkirtLeft
	jointNameToVRM["J_Sec_SkirtRight"] = VRMSkirtRight
	return &VRMAvatar{
		Rig:            &RigBundle{Rig: rig, InverseBind: invBind, RestWorld: restWorld},
		Parts:          parts,
		MinY:           minY,
		Scale:          scale,
		JointNameToVRM: jointNameToVRM,
	}, nil
}

func classifyVRMMaterial(name string) (role VRMPartRole, noOutline, flatFace bool) {
	u := strings.ToUpper(name)
	switch {
	case strings.Contains(u, "EYEL") || strings.Contains(u, "BROW") || strings.Contains(u, "MOUTH") || strings.Contains(u, "HIGHLIGHT") || strings.Contains(u, "EYEWHITE"):
		return VRMPartFaceDecal, true, true
	case strings.Contains(u, "IRIS"):
		return VRMPartIris, true, true
	case strings.Contains(u, "FACE") && strings.Contains(u, "SKIN"):
		return VRMPartFaceSkin, false, true
	case strings.Contains(u, "HAIR"):
		return VRMPartHair, false, false
	case strings.Contains(u, "BOTTOM"):
		return VRMPartSkirt, false, false
	case strings.Contains(u, "TOP"):
		return VRMPartTop, false, false
	case strings.Contains(u, "SHOE"):
		return VRMPartShoes, false, false
	case strings.Contains(u, "SKIN"):
		return VRMPartSkin, false, false
	default:
		return VRMPartOther, false, false
	}
}

// downscaleRGBA resizes src to fit within maxDim using premultiplied box-filtered
// area averaging so anime eyelashes, irises, lace hems, and hair strands stay sharp
// with zero nearest-neighbor pixelation or dark alpha fringes.
func downscaleRGBA(src image.Image, maxDim int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		return dst
	}
	nw, nh := w, h
	if w >= h {
		nw = maxDim
		nh = max(1, h*maxDim/w)
	} else {
		nh = maxDim
		nw = max(1, w*maxDim/h)
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0 := b.Min.Y + y*h/nh
		y1 := b.Min.Y + (y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := range nw {
			x0 := b.Min.X + x*w/nw
			x1 := b.Min.X + (x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var rSum, gSum, bSum, aSum, wSum uint64
			var cnt uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					a8 := uint64(ca >> 8)
					aSum += a8
					cnt++
					if a8 > 0 {
						rSum += uint64(cr>>8) * a8
						gSum += uint64(cg>>8) * a8
						bSum += uint64(cb>>8) * a8
						wSum += a8
					}
				}
			}
			aOut := uint8(aSum / cnt)
			var rOut, gOut, bOut uint8
			if wSum > 0 {
				rOut = uint8(rSum / wSum)
				gOut = uint8(gSum / wSum)
				bOut = uint8(bSum / wSum)
			}
			dst.SetRGBA(x, y, color.RGBA{R: rOut, G: gOut, B: bOut, A: aOut})
		}
	}
	return dst
}

// luminanceLiftRGBA converts RGB channels to high-contrast grayscale preserving
// alpha, deep strand roots, and crisp highlight streaks so runtime color multipliers
// tint hair and irises richly without washing them out to flat gray.
func luminanceLiftRGBA(src *image.RGBA, gain float32) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := src.RGBAAt(b.Min.X+x, b.Min.Y+y)
			if c.A == 0 {
				continue
			}
			lum01 := (0.299*float32(c.R) + 0.587*float32(c.G) + 0.114*float32(c.B)) / 255.0
			// Preserve rich dark root shading while lifting midtones smoothly via gamma curve
			// so colored hair keeps deep strand contrast instead of a flat gray floor.
			lifted := float32(math.Pow(float64(clamp01(lum01*gain)), 0.72))
			// Subtle S-curve boost for anime hair strand sheen contrast
			lifted = clamp01(0.18 + 0.82*lifted)
			v := uint8(lifted * 255.0)
			dst.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: c.A})
		}
	}
	return dst
}

// VRMAnimator evaluates studio CC0 motion-capture locomotion & combat animations
// layered with 2nd-order SpringBone secondary physics for long hair and skirt flaps.
type VRMAnimator struct {
	bundle    *RigBundle
	mocap     *VRMMocapLibrary
	idleTime  float32
	locoPhase float32 // normalized [0, 1) synchronized stride cycle across walk/jog/sprint
	moveBlend float32 // 0 = idle, 1 = moving
	speedFilt float32 // smoothed horizontal speed (m/s)
	castBlend float32
	castTime  float32
	airBlend  float32
	downBlend float32
	downTime  float32

	// Smoothly blended upper-body weapon & offhand stance offsets (bones VRMSpine..VRMRightHand).
	stanceInit  bool
	stancePre   [12]math3d.Quat
	stancePost  [12]math3d.Quat
	mountBlend  float32
	lastMount   MountPose
	swimBlend   float32
	flyBlend    float32

	// Secondary damped spring chains for 3-segment hair and 4-flap skirt.
	hairSpring  [3]spring2D
	skirtSpring [4]spring2D

	restPose anim3d.Pose
	poseBuf  anim3d.Pose
	worldBuf []math3d.Mat4
	skinBuf  []math3d.Mat4
}

// NewVRMAnimator allocates a VRM animator bound to rig using the registered default mocap library.
func NewVRMAnimator(rig *RigBundle) *VRMAnimator {
	rest := rig.Rig.RestPose()
	return &VRMAnimator{
		bundle:   rig,
		mocap:    DefaultVRMMocap(),
		restPose: rest,
		poseBuf:  anim3d.Pose{Joints: make([]math3d.Transform, len(rest.Joints))},
		worldBuf: make([]math3d.Mat4, VRMJointCount),
		skinBuf:  make([]math3d.Mat4, VRMJointCount),
	}
}

// SetMocap overrides the mocap clip library for this animator instance.
func (a *VRMAnimator) SetMocap(lib *VRMMocapLibrary) {
	a.mocap = lib
}

// Update advances locomotion, combat, and hair/skirt spring physics and returns world-space skinning matrices.
func (a *VRMAnimator) Update(dt time.Duration, rootWorld math3d.Mat4, st AnimState) []math3d.Mat4 {
	dtSec := float32(dt.Seconds())
	if dtSec < 0 {
		dtSec = 0
	}
	if dtSec > 0.08 {
		dtSec = 0.08
	}
	if a.mocap == nil {
		a.mocap = DefaultVRMMocap()
	}

	// Smooth speed and state blends so transitions never pop or twitch.
	a.speedFilt += (st.Speed - a.speedFilt) * clamp01(dtSec*12)
	targetMove := clamp01((a.speedFilt - 0.12) / 0.55)
	a.moveBlend += (targetMove - a.moveBlend) * clamp01(dtSec*10)

	targetCast := float32(0)
	if st.Casting {
		targetCast = 1
		a.castTime += dtSec
	} else {
		a.castTime = 0
	}
	a.castBlend += (targetCast - a.castBlend) * clamp01(dtSec*14)

	targetAir := float32(0)
	if st.Airborne {
		targetAir = 1
	}
	a.airBlend += (targetAir - a.airBlend) * clamp01(dtSec*12)

	targetSwim := float32(0)
	if st.Swimming && !st.Down {
		targetSwim = 1
	}
	a.swimBlend += (targetSwim - a.swimBlend) * clamp01(dtSec*10)

	targetFly := float32(0)
	if st.Flying && !st.Down {
		targetFly = 1
	}
	a.flyBlend += (targetFly - a.flyBlend) * clamp01(dtSec*10)

	targetDown := float32(0)
	if st.Down {
		targetDown = 1
		a.downTime += dtSec
	} else {
		a.downTime = 0
	}
	a.downBlend += (targetDown - a.downBlend) * clamp01(dtSec*8)

	targetMount := float32(0)
	if st.MountPose != MountPoseNone && !st.Down {
		targetMount = 1
		a.lastMount = st.MountPose
	}
	if dtSec <= 0 {
		a.mountBlend = targetMount
	} else {
		a.mountBlend += (targetMount - a.mountBlend) * clamp01(dtSec*14)
	}
	if a.mountBlend < 0.002 && targetMount == 0 {
		a.mountBlend = 0
		a.lastMount = MountPoseNone
	}

	a.idleTime += dtSec

	// Compute synchronized stride frequency matching real travel speed (eliminates foot skating!).
	if a.moveBlend > 0.01 {
		cycleDur := float32(1.30) // Walk_Loop natural duration at ~1.8 m/s
		if a.speedFilt > 1.8 {
			tJog := clamp01((a.speedFilt - 1.8) / 2.6)
			cycleDur = 1.30*(1-tJog) + 0.88*tJog
		}
		if a.speedFilt > 4.4 {
			tSpr := clamp01((a.speedFilt - 4.4) / 2.4)
			cycleDur = 0.88*(1-tSpr) + 0.64*tSpr
		}
		speedScale := clampRange(a.speedFilt/1.8, 0.55, 1.85)
		if a.speedFilt > 1.8 {
			speedScale = clampRange(a.speedFilt/3.8, 0.72, 1.45)
		}
		a.locoPhase += (dtSec / cycleDur) * (0.65 + 0.35*speedScale)
		a.locoPhase -= float32(math.Floor(float64(a.locoPhase)))
	}

	copy(a.poseBuf.Joints, a.restPose.Joints)

	var lThighPitch, rThighPitch float32
	if a.mocap != nil && a.mocap.Clips["idle"] != nil {
		idleClip := a.mocap.Clips["idle"]
		walkClip := a.mocap.Clips["walk"]
		jogClip := a.mocap.Clips["jog"]
		sprintClip := a.mocap.Clips["sprint"]

		pose := idleClip.SampleTime(a.idleTime)
		if a.moveBlend > 0.005 && walkClip != nil {
			// Continuous 3-tier mocap blendspace: Walk (0..2.4 m/s) -> Jog (2.4..5.0 m/s) -> Sprint (5.0+ m/s)
			var locoPose VRMMocapFrame
			switch {
			case a.speedFilt <= 2.4 || jogClip == nil:
				locoPose = walkClip.SampleNorm(a.locoPhase)
			case a.speedFilt <= 5.0 || sprintClip == nil:
				wJog := clamp01((a.speedFilt - 2.4) / 2.6)
				locoPose = blendMocapFrames(walkClip.SampleNorm(a.locoPhase), jogClip.SampleNorm(a.locoPhase), wJog)
			default:
				wSpr := clamp01((a.speedFilt - 5.0) / 2.2)
				locoPose = blendMocapFrames(jogClip.SampleNorm(a.locoPhase), sprintClip.SampleNorm(a.locoPhase), wSpr)
			}
			pose = blendMocapFrames(pose, locoPose, a.moveBlend)
		}
		if a.airBlend > 0.005 && a.mocap.Clips["jump"] != nil {
			jumpPose := a.mocap.Clips["jump"].SampleTime(a.idleTime)
			pose = blendMocapFrames(pose, jumpPose, a.airBlend)
		}
		// Layer weapon & offhand upper-body stance before combat overrides so idle and
		// running carry distinct silhouettes per weapon without disturbing footwork.
		stanceMask := (1 - a.downBlend) * (1 - a.airBlend*0.65)
		if a.mountBlend > 0.005 && a.lastMount == MountPoseStraddle {
			// Dampen weapon swing slightly while straddling a mount so reins & saddle stay clean.
			stanceMask *= 1 - a.mountBlend*0.35
		}
		if st.Weapon == WeaponStanceBow || st.Weapon == WeaponStanceCrossbow {
			a.applyWeaponStance(&pose, st.Weapon, st.Offhand, a.moveBlend, a.castBlend, stanceMask, dtSec)
		} else {
			a.applyWeaponStance(&pose, st.Weapon, st.Offhand, a.moveBlend, 0, stanceMask*(1-a.castBlend*0.85), dtSec)
		}
		if a.mountBlend > 0.005 && a.lastMount != MountPoseNone {
			idleBase := idleClip.SampleTime(a.idleTime)
			mountFrame := buildMountMocapFrame(idleBase, pose, a.lastMount, st.Weapon, st.Offhand, a.moveBlend, st.YawVel, st.Time)
			pose = blendMocapFrames(pose, mountFrame, a.mountBlend)
		}
		if a.swimBlend > 0.005 {
			swimFrame := buildSwimMocapFrame(pose, a.moveBlend, st.Time)
			pose = blendMocapFrames(pose, swimFrame, a.swimBlend)
		}
		if a.flyBlend > 0.005 && a.mountBlend < 0.5 {
			flyFrame := buildFlyMocapFrame(pose, a.moveBlend, st.YawVel, st.Time)
			pose = blendMocapFrames(pose, flyFrame, a.flyBlend)
		}
		if a.castBlend > 0.005 {
			combatClip := a.mocap.Clips["cast"]
			if (st.Weapon == WeaponStanceOneHand || st.Weapon == WeaponStanceTwoHand || st.Weapon == WeaponStanceDagger) && a.mocap.Clips["attack"] != nil {
				combatClip = a.mocap.Clips["attack"]
			}
			if combatClip != nil && st.Weapon != WeaponStanceBow && st.Weapon != WeaponStanceCrossbow {
				combatPose := combatClip.SampleTime(a.castTime)
				for b := VRMSpine; b <= VRMRightHand; b++ {
					pose.Rots[b] = quatSlerpShortest(pose.Rots[b], combatPose.Rots[b], a.castBlend)
				}
			}
		}
		if a.downBlend > 0.005 && a.mocap.Clips["death"] != nil {
			deathPose := a.mocap.Clips["death"].SampleTime(a.downTime)
			pose = blendMocapFrames(pose, deathPose, a.downBlend)
		}

		a.poseBuf.Joints[VRMHips].Pos = a.poseBuf.Joints[VRMHips].Pos.Add(pose.HipsDelta)
		for b := range 18 {
			a.poseBuf.Joints[b].Rot = pose.Rots[b]
		}
		// Estimate signed thigh forward swing (positive when leg swings forward +Z) for skirt collision!
		lDir := pose.Rots[VRMLeftUpperLeg].RotateVec3(math3d.Vec3{Y: -1})
		rDir := pose.Rots[VRMRightUpperLeg].RotateVec3(math3d.Vec3{Y: -1})
		lThighPitch = lDir.Z
		rThighPitch = rDir.Z
	} else {
		// Minimal procedural fallback only if no mocap bundle is loaded (isolated unit tests).
		t := st.Time
		breath := float32(math.Sin(float64(t * 2.1)))
		stride := float32(math.Sin(float64(a.locoPhase * 2 * math.Pi)))
		a.poseBuf.Joints[VRMHips].Pos.Y += 0.012*breath*(1-a.moveBlend) + float32(math.Abs(float64(stride)))*0.035*a.moveBlend
		a.poseBuf.Joints[VRMLeftUpperArm].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Forward(), 1.16)
		a.poseBuf.Joints[VRMRightUpperArm].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Forward(), -1.16)
		lThighPitch = -0.45 * stride * a.moveBlend
		rThighPitch = 0.45 * stride * a.moveBlend
		a.poseBuf.Joints[VRMLeftUpperLeg].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), -lThighPitch)
		a.poseBuf.Joints[VRMRightUpperLeg].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), -rThighPitch)
	}

	// Secondary SpringBone physics for 3-segment long back hair (18..20).
	// Running pulls hair gracefully backward (+X rotation lifts -Y hair toward -Z);
	// yaw turns & breeze impart gentle lateral sway (Z rotation).
	breeze := float32(math.Sin(float64(st.Time*1.7)))*0.035 + float32(math.Sin(float64(st.Time*3.1)))*0.015
	speedDrag := clampRange(a.speedFilt*0.075, 0, 0.42)
	turnWhip := clampRange(st.YawVel*0.09, -0.35, 0.35)
	stepBounce := float32(math.Sin(float64(a.locoPhase*4*math.Pi))) * 0.045 * a.moveBlend
	hairWeights := [3]float32{0.35, 0.72, 1.10}
	hairStiff := [3]float32{52, 38, 28}
	hairDamp := [3]float32{9.5, 7.8, 6.2}
	for i := range 3 {
		tgtX := -(speedDrag + stepBounce + 0.025*float32(math.Cos(float64(st.Time*1.3+float32(i)*0.7)))) * hairWeights[i]
		tgtZ := (turnWhip + breeze) * hairWeights[i]
		a.hairSpring[i].step(tgtX, tgtZ, hairStiff[i], hairDamp[i], dtSec)
		a.poseBuf.Joints[VRMHairUpper+i].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), a.hairSpring[i].x).Mul(
			math3d.QuatFromAxisAngle(math3d.Vec3Forward(), a.hairSpring[i].z))
	}

	// Secondary SpringBone physics for 4-flap skirt (21..24):
	// Front flap lifts forward when either leg swings forward; back flap trails & lifts on backswing;
	// side flaps flare subtly outward with running speed & turn inertia — zero thigh poke-through!
	fwdLeg := max(float32(0), max(lThighPitch, rThighPitch))
	backLeg := max(float32(0), max(-lThighPitch, -rThighPitch))
	skirtFlare := clampRange(a.speedFilt*0.032, 0, 0.18)
	mountStraddle := float32(0)
	if a.lastMount == MountPoseStraddle {
		mountStraddle = a.mountBlend
	}
	// Front (+Z): negative X rotation swings -Y hem outward toward +Z
	a.skirtSpring[0].step(-(fwdLeg*0.58 + skirtFlare*0.45 + mountStraddle*0.24 + 0.02*breeze), turnWhip*0.35, 65, 11, dtSec)
	// Back (-Z): positive X rotation swings -Y hem outward toward -Z
	a.skirtSpring[1].step(backLeg*0.52+skirtFlare*0.95+mountStraddle*0.32+0.03*breeze, turnWhip*0.45, 58, 10, dtSec)
	// Left (+X): positive Z rotation swings -Y hem outward toward +X
	a.skirtSpring[2].step(-speedDrag*0.25, skirtFlare*0.65+mountStraddle*0.42+turnWhip*0.40+breeze*0.5, 60, 10.5, dtSec)
	// Right (-X): negative Z rotation swings -Y hem outward toward -X
	a.skirtSpring[3].step(-speedDrag*0.25, -(skirtFlare*0.65+mountStraddle*0.42)+turnWhip*0.40+breeze*0.5, 60, 10.5, dtSec)

	a.poseBuf.Joints[VRMSkirtFront].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), a.skirtSpring[0].x).Mul(
		math3d.QuatFromAxisAngle(math3d.Vec3Forward(), a.skirtSpring[0].z))
	a.poseBuf.Joints[VRMSkirtBack].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), a.skirtSpring[1].x).Mul(
		math3d.QuatFromAxisAngle(math3d.Vec3Forward(), a.skirtSpring[1].z))
	a.poseBuf.Joints[VRMSkirtLeft].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Forward(), a.skirtSpring[2].z).Mul(
		math3d.QuatFromAxisAngle(math3d.Vec3Right(), a.skirtSpring[2].x))
	a.poseBuf.Joints[VRMSkirtRight].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Forward(), a.skirtSpring[3].z).Mul(
		math3d.QuatFromAxisAngle(math3d.Vec3Right(), a.skirtSpring[3].x))

	computeWorldMatrices(a.bundle.Rig, a.poseBuf, a.worldBuf)
	for i := range VRMJointCount {
		a.worldBuf[i] = rootWorld.Mul(a.worldBuf[i])
		a.skinBuf[i] = a.worldBuf[i].Mul(a.bundle.InverseBind[i])
	}
	return a.skinBuf
}

// JointWorld returns the last evaluated world matrix for joint idx (e.g. VRMRightHand).
func (a *VRMAnimator) JointWorld(idx int) math3d.Mat4 {
	if idx < 0 || idx >= len(a.worldBuf) {
		return math3d.Mat4Identity()
	}
	return a.worldBuf[idx]
}

// stanceAxisQ composes a quaternion from explicit character/bone-space X, Y, Z rotations (radians).
func stanceAxisQ(rx, ry, rz float32) math3d.Quat {
	q := math3d.QuatIdentity()
	if ry != 0 {
		q = q.Mul(math3d.QuatFromAxisAngle(math3d.Vec3{Y: 1}, ry))
	}
	if rx != 0 {
		q = q.Mul(math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, rx))
	}
	if rz != 0 {
		q = q.Mul(math3d.QuatFromAxisAngle(math3d.Vec3{Z: 1}, rz))
	}
	return q.Norm()
}

// applyWeaponStance smoothly blends upper-body weapon & offhand stance offsets onto
// bones VRMSpine..VRMRightHand (indices 1..11) so each weapon class has a distinct
// silhouette in idle, running, and ranged aiming without disturbing mocap footwork.
func (a *VRMAnimator) applyWeaponStance(
	pose *VRMMocapFrame,
	weapon WeaponStance,
	offhand OffhandStance,
	moveBlend float32,
	aimBlend float32,
	weight float32,
	dtSec float32,
) {
	var targetPre [12]math3d.Quat
	var targetPost [12]math3d.Quat
	for i := range 12 {
		targetPre[i] = math3d.QuatIdentity()
		targetPost[i] = math3d.QuatIdentity()
	}
	setPre := func(bone int, rx, ry, rz float32) {
		targetPre[bone-VRMSpine] = stanceAxisQ(rx, ry, rz)
	}
	setPost := func(bone int, rx, ry, rz float32) {
		targetPost[bone-VRMSpine] = stanceAxisQ(rx, ry, rz)
	}

	// Dampen torso twist slightly when running so the hero looks forward down the path.
	idleW := 1 - moveBlend*0.65
	runW := moveBlend

	switch weapon {
	case WeaponStanceUnarmed:
		// Keep pure unarmed mocap idle & run.

	case WeaponStanceOneHand:
		// Crisp knight sword / battleaxe guard: angled torso, right arm bent forward-outward
		// presenting the blade clearly ahead of the skirt; sweeps back-outward while running.
		setPre(VRMChest, 0.03*idleW, 0.14*idleW, 0)
		setPre(VRMHead, -0.02*idleW, -0.12*idleW, 0)
		setPre(VRMRightUpperArm, -0.18*idleW+0.26*runW, 0.10*idleW, -0.18-0.10*runW)
		setPost(VRMRightLowerArm, 0.08*idleW, 0.56*idleW+0.20*runW, 0)
		setPost(VRMRightHand, -0.06, -0.14*idleW, 0.08)
		setPre(VRMLeftUpperArm, -0.10*idleW, 0, 0.10*idleW)
		setPost(VRMLeftLowerArm, 0, -0.26*idleW, 0)

	case WeaponStanceTwoHand:
		// Heroic anime heavy greatsword / warhammer stance: strong angled torso, right arm
		// held wide and outward-low with commanding grip so the massive blade/hammer sweeps
		// clearly outside the skirt & fully visible; trails further back while running.
		setPre(VRMSpine, 0.04*idleW, 0.10*idleW, 0)
		setPre(VRMChest, 0.03*idleW, 0.22*idleW, -0.04*idleW)
		setPre(VRMHead, -0.04*idleW, -0.26*idleW, 0.03*idleW)
		setPre(VRMRightUpperArm, 0.16*idleW+0.36*runW, -0.10*idleW, -0.34-0.12*runW)
		setPost(VRMRightLowerArm, -0.10*idleW, 0.28*idleW+0.14*runW, 0)
		setPost(VRMRightHand, 0.06*idleW, -0.18*idleW, -0.20*idleW)
		setPre(VRMLeftUpperArm, -0.34*idleW, 0, 0.26*idleW)
		setPost(VRMLeftLowerArm, 0, -0.58*idleW, 0)

	case WeaponStanceStaff:
		// Poised spellcaster / cleric upright staff stance: right arm extended forward-outward
		// with counter-rolled wrist so the tall staff stands straight vertical (slightly outward)
		// cleanly clear of hair, shoulder, and dress.
		setPre(VRMChest, -0.02*idleW, -0.10*idleW, 0)
		setPre(VRMHead, 0.02*idleW, 0.08*idleW, 0)
		setPre(VRMRightUpperArm, -0.32*idleW-0.16*runW, 0.04*idleW, -0.32-0.06*runW)
		setPost(VRMRightLowerArm, 0, 0.72*idleW+0.44*runW, 0)
		setPost(VRMRightHand, 0, -0.44*idleW-0.22*runW, 0.52)
		setPre(VRMLeftUpperArm, -0.14*idleW, 0, 0.10*idleW)
		setPost(VRMLeftLowerArm, 0, -0.44*idleW, 0)

	case WeaponStanceWand:
		// Nimble arcane wand poise: right forearm elevated gracefully at chest height with
		// outward clearance and a flicked wrist presenting the glowing crystal wand forward.
		setPre(VRMChest, 0, -0.08*idleW, 0)
		setPre(VRMHead, 0, 0.07*idleW, 0)
		setPre(VRMRightUpperArm, -0.36*idleW-0.18*runW, 0.06*idleW, -0.28-0.06*runW)
		setPost(VRMRightLowerArm, -0.08*idleW, 0.92*idleW+0.42*runW, 0)
		setPost(VRMRightHand, 0.08*idleW, -0.24*idleW, -0.10*idleW)
		setPre(VRMLeftUpperArm, -0.18*idleW, 0, 0.14*idleW)
		setPost(VRMLeftLowerArm, 0, -0.52*idleW, 0)

	case WeaponStanceDagger:
		// Agile low-center rogue/assassin guard: sharply twisted torso, right arm held back
		// and outward clear of the skirt hem, left arm raised forward in a defensive counter-guard.
		setPre(VRMSpine, 0.07*idleW, 0.12*idleW, 0)
		setPre(VRMChest, 0.05*idleW, 0.22*idleW, 0)
		setPre(VRMHead, -0.09*idleW, -0.28*idleW, 0)
		setPre(VRMRightUpperArm, 0.14*idleW+0.28*runW, 0, -0.34-0.10*runW)
		setPost(VRMRightLowerArm, 0.06*idleW, 0.52*idleW+0.30*runW, 0)
		setPost(VRMRightHand, -0.08, -0.16*idleW, -0.16)
		setPre(VRMLeftUpperArm, -0.46*idleW, 0, 0.26*idleW)
		setPost(VRMLeftLowerArm, 0, -0.92*idleW, 0)

	case WeaponStanceBow:
		// Side-angled recurve bow archer stance: torso turned sideways with head forward,
		// right arm extending the tall bow cleanly outside the shoulder/hair, left hand poised at chest.
		draw := aimBlend
		setPre(VRMSpine, 0.02*idleW, 0.12*idleW+0.14*draw, 0)
		setPre(VRMChest, 0.02*idleW, 0.22*idleW+0.18*draw, 0)
		setPre(VRMHead, -0.02*idleW, -0.30*idleW-0.28*draw, 0)
		setPre(VRMRightUpperArm, -0.52*idleW-0.24*runW-0.52*draw, 0.12*idleW, -0.38-0.18*draw)
		setPost(VRMRightLowerArm, 0, 0.22*idleW+0.24*runW-0.18*draw, 0)
		setPost(VRMRightHand, 0, -0.24*idleW-0.14*draw, -0.10)
		setPre(VRMLeftUpperArm, -0.44*idleW-0.36*draw, 0, 0.24*idleW+0.24*draw)
		setPost(VRMLeftLowerArm, 0, -1.10*idleW-0.42*draw, 0)

	case WeaponStanceCrossbow:
		// Leveled ranger hand-crossbow aim stance: right arm raised at mid-chest/hip level
		// pointing the gilded crossbow straight ahead clear of the face and shoulder.
		aim := aimBlend
		setPre(VRMChest, 0.02*idleW, 0.18*idleW+0.10*aim, 0)
		setPre(VRMHead, -0.02*idleW, -0.15*idleW-0.08*aim, 0)
		setPre(VRMRightUpperArm, -0.32*idleW-0.20*runW-0.42*aim, 0.06*idleW, -0.26-0.08*aim)
		setPost(VRMRightLowerArm, 0, 0.48*idleW+0.28*runW-0.14*aim, 0)
		setPost(VRMRightHand, 0, -0.10*idleW-0.10*aim, -0.08)
		setPre(VRMLeftUpperArm, -0.22*idleW-0.18*aim, 0, 0.16*idleW)
		setPost(VRMLeftLowerArm, 0, -0.52*idleW-0.22*aim, 0)
	}

	// Offhand stance overrides only the left arm so shields and grimoires compose cleanly
	// with any main-hand weapon (sword+shield, axe+tower shield, staff+grimoire, etc.).
	switch offhand {
	case OffhandStanceShield:
		setPre(VRMLeftUpperArm, -0.34*idleW-0.16*runW, -0.08*idleW, 0.22+0.06*runW)
		setPost(VRMLeftLowerArm, 0.10*idleW, -0.78*idleW-0.36*runW, 0)
		setPost(VRMLeftHand, -0.10*idleW, 0.16*idleW, -0.08*idleW)
	case OffhandStanceGrimoire:
		setPre(VRMLeftUpperArm, -0.32*idleW-0.14*runW, -0.06*idleW, 0.24+0.04*runW)
		setPost(VRMLeftLowerArm, -0.16*idleW, -0.94*idleW-0.36*runW, 0)
		setPost(VRMLeftHand, 0.14*idleW, 0.24*idleW, -0.10*idleW)
	}

	// Smoothly slerp cached stance offsets so live weapon swaps glide naturally, while
	// snapping immediately on first frame (or dt == 0 in unit tests / initial paperdoll open).
	if !a.stanceInit || dtSec <= 0 {
		a.stancePre = targetPre
		a.stancePost = targetPost
		a.stanceInit = true
	} else {
		rate := clamp01(dtSec * 12)
		for i := range 12 {
			a.stancePre[i] = quatSlerpShortest(a.stancePre[i], targetPre[i], rate)
			a.stancePost[i] = quatSlerpShortest(a.stancePost[i], targetPost[i], rate)
		}
	}

	if weight <= 0.001 {
		return
	}
	ident := math3d.QuatIdentity()
	for i := range 12 {
		bone := VRMSpine + i
		pre := a.stancePre[i]
		post := a.stancePost[i]
		if weight < 0.999 {
			pre = quatSlerpShortest(ident, pre, weight)
			post = quatSlerpShortest(ident, post, weight)
		}
		pose.Rots[bone] = pre.Mul(pose.Rots[bone]).Mul(post).Norm()
	}
}

// buildMountMocapFrame constructs the rider's full-body VRM pose for straddling a
// quadruped/flying mount or surfing atop a celestial greatsword, using idleBase for
// natural upper-body breathing and preserving equipped weapon carry on the right arm.
func buildMountMocapFrame(
	idleBase VRMMocapFrame,
	stancedPose VRMMocapFrame,
	mode MountPose,
	weapon WeaponStance,
	offhand OffhandStance,
	moveBlend float32,
	yawVel float32,
	elapsed float32,
) VRMMocapFrame {
	out := idleBase
	out.HipsDelta = math3d.Vec3{}

	// Carry equipped weapon posture gracefully on the right arm while mounted.
	if weapon != WeaponStanceUnarmed {
		out.Rots[VRMRightUpperArm] = stancedPose.Rots[VRMRightUpperArm]
		out.Rots[VRMRightLowerArm] = stancedPose.Rots[VRMRightLowerArm]
		out.Rots[VRMRightHand] = stancedPose.Rots[VRMRightHand]
	}
	if offhand != OffhandStanceNone {
		out.Rots[VRMLeftUpperArm] = stancedPose.Rots[VRMLeftUpperArm]
		out.Rots[VRMLeftLowerArm] = stancedPose.Rots[VRMLeftLowerArm]
		out.Rots[VRMLeftHand] = stancedPose.Rots[VRMLeftHand]
	}

	bank := clampRange(-yawVel*0.09, -0.18, 0.18)
	switch mode {
	case MountPoseStraddle:
		// Seated straddle pose: pelvis upright on the saddle, thighs pitched forward and
		// splayed cleanly outside the mount's torso, knees bent down into riding stirrups.
		gallopBob := float32(math.Sin(float64(elapsed*9.5))) * 0.04 * moveBlend
		out.Rots[VRMHips] = stanceAxisQ(0.03+0.04*moveBlend+gallopBob, 0, bank*0.55)
		out.Rots[VRMSpine] = stanceAxisQ(0.05+0.10*moveBlend, 0, bank*0.35).Mul(out.Rots[VRMSpine]).Norm()
		out.Rots[VRMChest] = stanceAxisQ(0.04+0.08*moveBlend, 0, bank*0.25).Mul(out.Rots[VRMChest]).Norm()
		out.Rots[VRMHead] = stanceAxisQ(-0.08-0.14*moveBlend, 0, -bank*0.40).Mul(out.Rots[VRMHead]).Norm()

		// Legs straddle the mount cleanly: -X pitches thigh forward (+Z), +/-Z splays outward.
		out.Rots[VRMLeftUpperLeg] = stanceAxisQ(-0.96, 0.10, 0.36)
		out.Rots[VRMLeftLowerLeg] = stanceAxisQ(1.12, 0, -0.08)
		out.Rots[VRMLeftFoot] = stanceAxisQ(-0.18, 0, 0)

		out.Rots[VRMRightUpperLeg] = stanceAxisQ(-0.96, -0.10, -0.36)
		out.Rots[VRMRightLowerLeg] = stanceAxisQ(1.12, 0, 0.08)
		out.Rots[VRMRightFoot] = stanceAxisQ(-0.18, 0, 0)

		// Left hand reaches slightly forward to hold reins/neck when no offhand is equipped.
		if offhand == OffhandStanceNone {
			out.Rots[VRMLeftUpperArm] = stanceAxisQ(-0.42-0.12*moveBlend, -0.10, 0.14).Mul(idleBase.Rots[VRMLeftUpperArm]).Norm()
			out.Rots[VRMLeftLowerArm] = stanceAxisQ(0, -0.52, 0).Mul(idleBase.Rots[VRMLeftLowerArm]).Norm()
		}
		if weapon == WeaponStanceUnarmed {
			out.Rots[VRMRightUpperArm] = stanceAxisQ(-0.40-0.12*moveBlend, 0.10, -0.14).Mul(idleBase.Rots[VRMRightUpperArm]).Norm()
			out.Rots[VRMRightLowerArm] = stanceAxisQ(0, 0.50, 0).Mul(idleBase.Rots[VRMRightLowerArm]).Norm()
		}

	case MountPoseSwordSurf:
		// Heroic Xianxia sword-surfing stance: hips turned ~36° sideways along the broad
		// greatsword deck, athletic bent-knee balance, torso & gaze facing forward downflight.
		sway := float32(math.Sin(float64(elapsed*2.6))) * 0.025
		out.HipsDelta = math3d.Vec3{Y: -0.055}
		out.Rots[VRMHips] = stanceAxisQ(0.05+0.06*moveBlend, -0.58, bank+sway)
		out.Rots[VRMSpine] = stanceAxisQ(0.03+0.08*moveBlend, 0.22, -bank*0.30).Mul(out.Rots[VRMSpine]).Norm()
		out.Rots[VRMChest] = stanceAxisQ(0.02+0.05*moveBlend, 0.18, -bank*0.20).Mul(out.Rots[VRMChest]).Norm()
		out.Rots[VRMHead] = stanceAxisQ(-0.06-0.10*moveBlend, 0.30, -bank*0.35).Mul(out.Rots[VRMHead]).Norm()

		// Wide athletic surf stance along the sword's flat deck.
		out.Rots[VRMLeftUpperLeg] = stanceAxisQ(-0.24, 0.12, 0.22)
		out.Rots[VRMLeftLowerLeg] = stanceAxisQ(0.34, 0, -0.06)
		out.Rots[VRMLeftFoot] = stanceAxisQ(-0.10, 0, 0)

		out.Rots[VRMRightUpperLeg] = stanceAxisQ(0.16, -0.12, -0.22)
		out.Rots[VRMRightLowerLeg] = stanceAxisQ(0.32, 0, 0.06)
		out.Rots[VRMRightFoot] = stanceAxisQ(-0.28, 0, 0)

		// Swept left arm for aerodynamic surfing balance when no offhand is held.
		if offhand == OffhandStanceNone {
			out.Rots[VRMLeftUpperArm] = stanceAxisQ(0.12, 0, 0.42+0.12*moveBlend).Mul(idleBase.Rots[VRMLeftUpperArm]).Norm()
			out.Rots[VRMLeftLowerArm] = stanceAxisQ(0, -0.35, 0).Mul(idleBase.Rots[VRMLeftLowerArm]).Norm()
		}
		if weapon == WeaponStanceUnarmed {
			out.Rots[VRMRightUpperArm] = stanceAxisQ(-0.36, 0.10, -0.28).Mul(idleBase.Rots[VRMRightUpperArm]).Norm()
			out.Rots[VRMRightLowerArm] = stanceAxisQ(0, 0.78, 0).Mul(idleBase.Rots[VRMRightLowerArm]).Norm()
		}
	}
	return out
}

// buildSwimMocapFrame poses the VRM hero for treading water (idle) or horizontal
// breaststroke swimming (moving) with rhythmic arm sweeps and flutter kicks.
func buildSwimMocapFrame(base VRMMocapFrame, moveBlend, elapsed float32) VRMMocapFrame {
	out := base
	stroke := elapsed * (2.6 + 2.4*moveBlend)
	sinS := float32(math.Sin(float64(stroke)))
	cosS := float32(math.Cos(float64(stroke)))
	kick := float32(math.Sin(float64(stroke * 1.6)))
	bob := float32(math.Sin(float64(elapsed*2.4))) * 0.04

	// Pitch forward into horizontal swim posture while moving; vertical treading when idle.
	pitch := 0.28 + 0.68*moveBlend
	out.HipsDelta = math3d.Vec3{Y: -0.06 + bob}
	out.Rots[VRMHips] = stanceAxisQ(pitch, 0, sinS*0.08*moveBlend)
	out.Rots[VRMSpine] = stanceAxisQ(0.08*moveBlend, 0, -sinS*0.05*moveBlend)
	out.Rots[VRMChest] = stanceAxisQ(-0.10*moveBlend, 0, 0)
	// Lift head cleanly above water surface.
	out.Rots[VRMHead] = stanceAxisQ(-(0.24 + 0.56*moveBlend), 0, 0)

	// Rhythmic breaststroke / treading arm sweep at water-surface chest level.
	armFwd := 0.42 + 0.30*sinS
	armOut := 1.05 + 0.35*cosS
	out.Rots[VRMLeftUpperArm] = stanceAxisQ(armFwd, 0.25*sinS, armOut)
	out.Rots[VRMLeftLowerArm] = stanceAxisQ(-0.35-0.20*cosS, -0.45, 0.15)
	out.Rots[VRMRightUpperArm] = stanceAxisQ(armFwd, -0.25*sinS, -armOut)
	out.Rots[VRMRightLowerArm] = stanceAxisQ(-0.35-0.20*cosS, 0.45, -0.15)

	// Alternating flutter-kick legs.
	kickAmp := 0.24 + 0.26*moveBlend
	out.Rots[VRMLeftUpperLeg] = stanceAxisQ(0.18+kickAmp*kick, 0, 0.08)
	out.Rots[VRMLeftLowerLeg] = stanceAxisQ(0.32-0.18*kick, 0, 0)
	out.Rots[VRMRightUpperLeg] = stanceAxisQ(0.18-kickAmp*kick, 0, -0.08)
	out.Rots[VRMRightLowerLeg] = stanceAxisQ(0.32+0.18*kick, 0, 0)
	return out
}

// buildFlyMocapFrame poses the VRM hero for free 3D wing flight: graceful hovering
// when stationary and streamlined skyward soaring with banking when moving.
func buildFlyMocapFrame(base VRMMocapFrame, moveBlend, yawVel, elapsed float32) VRMMocapFrame {
	out := base
	hover := float32(math.Sin(float64(elapsed*2.5))) * 0.055
	bank := clampRange(-yawVel*0.18, -0.35, 0.35)
	pitch := 0.10 + 0.42*moveBlend

	out.HipsDelta = math3d.Vec3{Y: 0.08 + hover}
	out.Rots[VRMHips] = stanceAxisQ(pitch, 0, bank)
	out.Rots[VRMSpine] = stanceAxisQ(0.06*moveBlend, 0, -bank*0.25)
	out.Rots[VRMChest] = stanceAxisQ(-0.08*moveBlend, 0, 0)
	out.Rots[VRMHead] = stanceAxisQ(-pitch*0.75, 0, -bank*0.30)

	// Swept-back aerodynamic arms balancing flight.
	sweep := 0.35 + 0.45*moveBlend
	out.Rots[VRMLeftUpperArm] = stanceAxisQ(sweep, 0, 0.68-0.15*moveBlend)
	out.Rots[VRMLeftLowerArm] = stanceAxisQ(0, -0.28, 0.15)
	out.Rots[VRMRightUpperArm] = stanceAxisQ(sweep, 0, -(0.68 - 0.15*moveBlend))
	out.Rots[VRMRightLowerArm] = stanceAxisQ(0, 0.28, -0.15)

	// Gracefully arched trailing legs (one slightly tucked in anime flight silhouette).
	out.Rots[VRMLeftUpperLeg] = stanceAxisQ(0.24+0.18*moveBlend, 0, 0.07)
	out.Rots[VRMLeftLowerLeg] = stanceAxisQ(0.42+0.10*moveBlend, 0, 0)
	out.Rots[VRMRightUpperLeg] = stanceAxisQ(0.10+0.20*moveBlend, 0, -0.07)
	out.Rots[VRMRightLowerLeg] = stanceAxisQ(0.22+0.12*moveBlend, 0, 0)
	return out
}
