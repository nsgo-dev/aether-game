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

// 18-bone humanoid skeleton indices mapped directly from VRMC_vrm 1.0 humanBones.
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
	VRMJointCount    = 18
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
	Name      string
	Role      VRMPartRole
	Mesh      render3d.SkinnedMesh
	Albedo    *image.RGBA
	NoOutline bool
	FlatFace  bool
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

	// Bind VRoid VRM 1.0 aim/roll/secondary sleeve & hem constraint nodes to their
	// driving limb bones so T-shirt sleeves and shorts follow the arms & legs cleanly.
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
		rgba := downscaleRGBA(dec, 512)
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
			if albedo != nil {
				switch role {
				case VRMPartHair:
					albedo = luminanceLiftRGBA(albedo, 1.35)
				case VRMPartIris:
					albedo = luminanceLiftRGBA(albedo, 1.55)
				case VRMPartTop:
					albedo = luminanceLiftRGBA(albedo, 1.05)
				case VRMPartSkirt:
					albedo = luminanceLiftRGBA(albedo, 1.65)
				case VRMPartShoes:
					albedo = luminanceLiftRGBA(albedo, 1.55)
				}
			}

			parts = append(parts, VRMPart{
				Name:      matName,
				Role:      role,
				Mesh:      sm,
				Albedo:    albedo,
				NoOutline: noOutline,
				FlatFace:  flatFace,
			})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("toonchar: vrm glb contains no drawable parts")
	}
	jointNameToVRM := make(map[string]uint16, len(doc.Nodes))
	for ni, n := range doc.Nodes {
		if n.Name != "" {
			jointNameToVRM[n.Name] = resolvedNodeJoint[ni]
		}
	}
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
		sy := b.Min.Y + y*h/nh
		for x := range nw {
			sx := b.Min.X + x*w/nw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// luminanceLiftRGBA converts RGB channels to bright grayscale preserving alpha
// and texture shading detail so runtime color multipliers tint hair, iris, and
// skirt cleanly to any target hue.
func luminanceLiftRGBA(src *image.RGBA, gain float32) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := src.RGBAAt(b.Min.X+x, b.Min.Y+y)
			if c.A == 0 {
				continue
			}
			lum := (0.299*float32(c.R) + 0.587*float32(c.G) + 0.114*float32(c.B)) * gain
			if lum > 255 {
				lum = 255
			}
			// Keep subtle highlights while avoiding dark muddy base when tinting.
			if lum < 110 {
				lum = 110 + (lum/110)*70
			}
			v := uint8(lum)
			dst.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: c.A})
		}
	}
	return dst
}

// VRMAnimator evaluates relaxed-arm idle, walk/run locomotion, and casting poses
// for the 18-bone VRM humanoid skeleton.
type VRMAnimator struct {
	bundle    *RigBundle
	walkPhase float32
	runBlend  float32
	castBlend float32
	restPose  anim3d.Pose
	poseBuf   anim3d.Pose
	worldBuf  []math3d.Mat4
	skinBuf   []math3d.Mat4
}

// NewVRMAnimator allocates a VRM animator bound to rig.
func NewVRMAnimator(rig *RigBundle) *VRMAnimator {
	rest := rig.Rig.RestPose()
	return &VRMAnimator{
		bundle:   rig,
		restPose: rest,
		poseBuf:  anim3d.Pose{Joints: make([]math3d.Transform, len(rest.Joints))},
		worldBuf: make([]math3d.Mat4, VRMJointCount),
		skinBuf:  make([]math3d.Mat4, VRMJointCount),
	}
}

// Update advances locomotion/cast animation and returns world-space skinning matrices.
func (a *VRMAnimator) Update(dt time.Duration, rootWorld math3d.Mat4, st AnimState) []math3d.Mat4 {
	dtSec := float32(dt.Seconds())
	if dtSec < 0 {
		dtSec = 0
	}
	if dtSec > 0.08 {
		dtSec = 0.08
	}
	targetRun := st.Speed / 4.2
	if targetRun > 1 {
		targetRun = 1
	}
	a.runBlend += (targetRun - a.runBlend) * clamp01(dtSec*10)
	targetCast := float32(0)
	if st.Casting {
		targetCast = 1
	}
	a.castBlend += (targetCast - a.castBlend) * clamp01(dtSec*12)
	a.walkPhase += dtSec * (3.2 + 5.6*a.runBlend)

	copy(a.poseBuf.Joints, a.restPose.Joints)

	t := st.Time
	breath := float32(math.Sin(float64(t * 2.1)))
	stride := float32(math.Sin(float64(a.walkPhase)))
	strideCos := float32(math.Cos(float64(a.walkPhase)))

	// Pelvis bounce and gentle idle sway.
	a.poseBuf.Joints[VRMHips].Pos.Y += 0.015*breath*(1-a.runBlend) + float32(math.Abs(float64(stride)))*0.045*a.runBlend
	if st.Down {
		a.poseBuf.Joints[VRMHips].Pos.Y -= 0.72
		a.poseBuf.Joints[VRMHips].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), -1.42)
	} else {
		a.poseBuf.Joints[VRMHips].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Up(), 0.07*stride*a.runBlend)
	}

	// Spine & chest breathing + forward run lean.
	a.poseBuf.Joints[VRMSpine].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), 0.02*breath+0.12*a.runBlend)
	a.poseBuf.Joints[VRMChest].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Up(), -0.09*stride*a.runBlend)
	a.poseBuf.Joints[VRMHead].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Up(), 0.05*float32(math.Sin(float64(t*0.9)))*(1-a.runBlend))

	// Drop arms from T-pose (~68 deg) to graceful anime stance + swing while running/casting.
	// Note: math3d.Vec3Forward() is (0,0,-1), while VRM 1.0 faces +Z (left arm +X, right arm -X),
	// so +angle around Vec3Forward() drops +X left arm DOWN toward -Y and -angle drops -X right arm DOWN.
	armRelax := float32(1.16)
	lArmZ := armRelax - 0.04*breath
	rArmZ := -armRelax + 0.04*breath
	lArmX := -0.45*stride*a.runBlend - 0.30*a.castBlend
	rArmX := 0.45*stride*a.runBlend - 1.15*a.castBlend
	rArmZ += 0.55 * a.castBlend

	a.poseBuf.Joints[VRMLeftUpperArm].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), lArmX).Mul(
		math3d.QuatFromAxisAngle(math3d.Vec3Forward(), lArmZ))
	a.poseBuf.Joints[VRMRightUpperArm].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), rArmX).Mul(
		math3d.QuatFromAxisAngle(math3d.Vec3Forward(), rArmZ))
	a.poseBuf.Joints[VRMLeftLowerArm].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), 0.14+0.25*a.runBlend)
	a.poseBuf.Joints[VRMRightLowerArm].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), 0.18+0.25*a.runBlend+0.30*a.castBlend)

	// Legs: natural stride + knee bend.
	lThigh := 0.52 * stride * a.runBlend
	rThigh := -0.52 * stride * a.runBlend
	lKnee := max(float32(0), -strideCos*0.65*a.runBlend)
	rKnee := max(float32(0), strideCos*0.65*a.runBlend)
	a.poseBuf.Joints[VRMLeftUpperLeg].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), lThigh)
	a.poseBuf.Joints[VRMRightUpperLeg].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), rThigh)
	a.poseBuf.Joints[VRMLeftLowerLeg].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), lKnee)
	a.poseBuf.Joints[VRMRightLowerLeg].Rot = math3d.QuatFromAxisAngle(math3d.Vec3Right(), rKnee)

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
