package toonchar

import (
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/anim3d"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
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

	// Pre-collect unique referenced image indices and tint requirements across all
	// drawable primitives, then decode + downscale + luminance-lift in parallel.
	drawNodes := doc.DrawableNodes()
	resolveImgSrc := func(matIdx int) int {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return -1
		}
		mat := doc.Materials[matIdx]
		if mat.BaseColorTexture == nil {
			return -1
		}
		ti := mat.BaseColorTexture.TextureIndex
		if ti < 0 || ti >= len(doc.Textures) {
			return -1
		}
		src := doc.Textures[ti].Source
		if src < 0 || src >= len(doc.Images) {
			return -1
		}
		return src
	}

	type imgJob struct {
		src      int
		needHair bool
		needIris bool
	}
	imgJobIdx := make([]int, len(doc.Images))
	for i := range imgJobIdx {
		imgJobIdx[i] = -1
	}
	jobs := make([]imgJob, 0, len(doc.Images))
	for _, ni := range drawNodes {
		n := doc.Nodes[ni]
		if n.Mesh < 0 || n.Mesh >= len(doc.Meshes) {
			continue
		}
		for _, prim := range doc.Meshes[n.Mesh].Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			src := resolveImgSrc(prim.Material)
			if src < 0 {
				continue
			}
			ji := imgJobIdx[src]
			if ji < 0 {
				ji = len(jobs)
				imgJobIdx[src] = ji
				jobs = append(jobs, imgJob{src: src})
			}
			matName := ""
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				matName = doc.Materials[prim.Material].Name
			}
			role, _, _ := classifyVRMMaterial(matName)
			if role == VRMPartHair {
				jobs[ji].needHair = true
			} else if role == VRMPartIris {
				jobs[ji].needIris = true
			}
		}
	}

	type decodedImg struct {
		albedo   *image.RGBA
		tintHair *image.RGBA
		tintIris *image.RGBA
	}
	decoded := make([]decodedImg, len(jobs))
	runImgJob := func(ji int) {
		j := jobs[ji]
		dec, err := doc.DecodeImage(j.src)
		if err != nil || dec == nil {
			return
		}
		rgba := downscaleRGBA(dec, 1024)
		res := decodedImg{albedo: rgba}
		if rgba != nil {
			if j.needHair {
				res.tintHair = luminanceLiftRGBA(rgba, 1.35)
			}
			if j.needIris {
				res.tintIris = luminanceLiftRGBA(rgba, 1.55)
			}
		}
		decoded[ji] = res
	}
	if len(jobs) == 1 {
		runImgJob(0)
	} else if len(jobs) > 1 {
		workers := min(len(jobs), max(1, runtime.GOMAXPROCS(0)))
		var next int
		var mu sync.Mutex
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					mu.Lock()
					ji := next
					next++
					mu.Unlock()
					if ji >= len(jobs) {
						return
					}
					runImgJob(ji)
				}
			}()
		}
		wg.Wait()
	}

	var parts []VRMPart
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

			var albedo, tintAlbedo *image.RGBA
			if src := resolveImgSrc(prim.Material); src >= 0 {
				if ji := imgJobIdx[src]; ji >= 0 {
					albedo = decoded[ji].albedo
					switch role {
					case VRMPartHair:
						tintAlbedo = decoded[ji].tintHair
					case VRMPartIris:
						tintAlbedo = decoded[ji].tintIris
					}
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

// ImageToRGBAInPlace converts a freshly decoded image into a premultiplied
// *image.RGBA with Rect starting at (0, 0), reusing the underlying Pix slice
// for *image.RGBA and *image.NRGBA inputs with zero extra allocations.
// Callers must exclusively own src (e.g. direct output of gltf.Document.DecodeImage).
func ImageToRGBAInPlace(src image.Image) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch img := src.(type) {
	case *image.RGBA:
		if img.Rect.Min.X == 0 && img.Rect.Min.Y == 0 {
			return img
		}
	case *image.NRGBA:
		if img.Rect.Min.X == 0 && img.Rect.Min.Y == 0 {
			pix := img.Pix
			for y := range h {
				row := pix[y*img.Stride : y*img.Stride+w*4]
				for o := 0; o < len(row); o += 4 {
					a := row[o+3]
					if a == 255 {
						continue
					}
					if a == 0 {
						row[o+0] = 0
						row[o+1] = 0
						row[o+2] = 0
						continue
					}
					aa := uint32(a)
					row[o+0] = uint8((uint32(row[o+0])*aa + 127) / 255)
					row[o+1] = uint8((uint32(row[o+1])*aa + 127) / 255)
					row[o+2] = uint8((uint32(row[o+2])*aa + 127) / 255)
				}
			}
			return &image.RGBA{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// downscaleRGBA resizes src to fit within maxDim using premultiplied box-filtered
// area averaging so anime eyelashes, irises, lace hems, and hair strands stay sharp
// with zero nearest-neighbor pixelation or dark alpha fringes.
func downscaleRGBA(src image.Image, maxDim int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		return ImageToRGBAInPlace(src)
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
	switch img := src.(type) {
	case *image.NRGBA:
		if w == nw*2 && h == nh*2 && b.Min.X == img.Rect.Min.X && b.Min.Y == img.Rect.Min.Y {
			srcPix := img.Pix
			dstPix := dst.Pix
			sStride := img.Stride
			dStride := dst.Stride
			for y := range nh {
				r0 := srcPix[(y*2)*sStride : (y*2)*sStride+w*4]
				r1 := srcPix[(y*2+1)*sStride : (y*2+1)*sStride+w*4]
				dRow := dstPix[y*dStride : y*dStride+nw*4]
				for x := range nw {
					so := x * 8
					do := x * 4
					a0, a1, a2, a3 := r0[so+3], r0[so+7], r1[so+3], r1[so+7]
					if a0&a1&a2&a3 == 255 {
						dRow[do+0] = uint8((uint32(r0[so+0]) + uint32(r0[so+4]) + uint32(r1[so+0]) + uint32(r1[so+4])) >> 2)
						dRow[do+1] = uint8((uint32(r0[so+1]) + uint32(r0[so+5]) + uint32(r1[so+1]) + uint32(r1[so+5])) >> 2)
						dRow[do+2] = uint8((uint32(r0[so+2]) + uint32(r0[so+6]) + uint32(r1[so+2]) + uint32(r1[so+6])) >> 2)
						dRow[do+3] = 255
						continue
					}
					w0, w1, w2, w3 := uint32(a0), uint32(a1), uint32(a2), uint32(a3)
					wSum := w0 + w1 + w2 + w3
					dRow[do+3] = uint8(wSum >> 2)
					if wSum > 0 {
						dRow[do+0] = uint8((uint32(r0[so+0])*w0 + uint32(r0[so+4])*w1 + uint32(r1[so+0])*w2 + uint32(r1[so+4])*w3) / wSum)
						dRow[do+1] = uint8((uint32(r0[so+1])*w0 + uint32(r0[so+5])*w1 + uint32(r1[so+1])*w2 + uint32(r1[so+5])*w3) / wSum)
						dRow[do+2] = uint8((uint32(r0[so+2])*w0 + uint32(r0[so+6])*w1 + uint32(r1[so+2])*w2 + uint32(r1[so+6])*w3) / wSum)
					}
				}
			}
			return dst
		}
		for y := range nh {
			y0 := b.Min.Y + y*h/nh
			y1 := b.Min.Y + (y+1)*h/nh
			if y1 <= y0 {
				y1 = y0 + 1
			}
			dstRow := y * dst.Stride
			for x := range nw {
				x0 := b.Min.X + x*w/nw
				x1 := b.Min.X + (x+1)*w/nw
				if x1 <= x0 {
					x1 = x0 + 1
				}
				var rSum, gSum, bSum, aSum, wSum uint64
				var cnt uint64
				for sy := y0; sy < y1; sy++ {
					sOff := (sy-img.Rect.Min.Y)*img.Stride + (x0-img.Rect.Min.X)*4
					for sx := x0; sx < x1; sx++ {
						a8 := uint64(img.Pix[sOff+3])
						aSum += a8
						cnt++
						if a8 > 0 {
							rSum += uint64(img.Pix[sOff+0]) * a8
							gSum += uint64(img.Pix[sOff+1]) * a8
							bSum += uint64(img.Pix[sOff+2]) * a8
							wSum += a8
						}
						sOff += 4
					}
				}
				dOff := dstRow + x*4
				dst.Pix[dOff+3] = uint8(aSum / cnt)
				if wSum > 0 {
					dst.Pix[dOff+0] = uint8(rSum / wSum)
					dst.Pix[dOff+1] = uint8(gSum / wSum)
					dst.Pix[dOff+2] = uint8(bSum / wSum)
				}
			}
		}
		return dst
	case *image.RGBA:
		if w == nw*2 && h == nh*2 && b.Min.X == img.Rect.Min.X && b.Min.Y == img.Rect.Min.Y {
			srcPix := img.Pix
			dstPix := dst.Pix
			sStride := img.Stride
			dStride := dst.Stride
			for y := range nh {
				r0 := srcPix[(y*2)*sStride : (y*2)*sStride+w*4]
				r1 := srcPix[(y*2+1)*sStride : (y*2+1)*sStride+w*4]
				dRow := dstPix[y*dStride : y*dStride+nw*4]
				for x := range nw {
					so := x * 8
					do := x * 4
					a0, a1, a2, a3 := r0[so+3], r0[so+7], r1[so+3], r1[so+7]
					if a0&a1&a2&a3 == 255 {
						dRow[do+0] = uint8((uint32(r0[so+0]) + uint32(r0[so+4]) + uint32(r1[so+0]) + uint32(r1[so+4])) >> 2)
						dRow[do+1] = uint8((uint32(r0[so+1]) + uint32(r0[so+5]) + uint32(r1[so+1]) + uint32(r1[so+5])) >> 2)
						dRow[do+2] = uint8((uint32(r0[so+2]) + uint32(r0[so+6]) + uint32(r1[so+2]) + uint32(r1[so+6])) >> 2)
						dRow[do+3] = 255
						continue
					}
					wSum := uint32(a0) + uint32(a1) + uint32(a2) + uint32(a3)
					dRow[do+3] = uint8(wSum >> 2)
					if wSum > 0 {
						var rSum, gSum, bSum uint32
						if a0 > 0 {
							rSum += uint32(r0[so+0]) * 255
							gSum += uint32(r0[so+1]) * 255
							bSum += uint32(r0[so+2]) * 255
						}
						if a1 > 0 {
							rSum += uint32(r0[so+4]) * 255
							gSum += uint32(r0[so+5]) * 255
							bSum += uint32(r0[so+6]) * 255
						}
						if a2 > 0 {
							rSum += uint32(r1[so+0]) * 255
							gSum += uint32(r1[so+1]) * 255
							bSum += uint32(r1[so+2]) * 255
						}
						if a3 > 0 {
							rSum += uint32(r1[so+4]) * 255
							gSum += uint32(r1[so+5]) * 255
							bSum += uint32(r1[so+6]) * 255
						}
						dRow[do+0] = uint8(min(uint32(255), rSum/wSum))
						dRow[do+1] = uint8(min(uint32(255), gSum/wSum))
						dRow[do+2] = uint8(min(uint32(255), bSum/wSum))
					}
				}
			}
			return dst
		}
		for y := range nh {
			y0 := b.Min.Y + y*h/nh
			y1 := b.Min.Y + (y+1)*h/nh
			if y1 <= y0 {
				y1 = y0 + 1
			}
			dstRow := y * dst.Stride
			for x := range nw {
				x0 := b.Min.X + x*w/nw
				x1 := b.Min.X + (x+1)*w/nw
				if x1 <= x0 {
					x1 = x0 + 1
				}
				var rSum, gSum, bSum, aSum, wSum uint64
				var cnt uint64
				for sy := y0; sy < y1; sy++ {
					sOff := (sy-img.Rect.Min.Y)*img.Stride + (x0-img.Rect.Min.X)*4
					for sx := x0; sx < x1; sx++ {
						a8 := uint64(img.Pix[sOff+3])
						aSum += a8
						cnt++
						if a8 > 0 {
							// RGBA stores alpha-premultiplied channels; sum directly then divide by alpha weight.
							rSum += uint64(img.Pix[sOff+0]) * 255
							gSum += uint64(img.Pix[sOff+1]) * 255
							bSum += uint64(img.Pix[sOff+2]) * 255
							wSum += a8
						}
						sOff += 4
					}
				}
				dOff := dstRow + x*4
				dst.Pix[dOff+3] = uint8(aSum / cnt)
				if wSum > 0 {
					dst.Pix[dOff+0] = uint8(min(uint64(255), rSum/wSum))
					dst.Pix[dOff+1] = uint8(min(uint64(255), gSum/wSum))
					dst.Pix[dOff+2] = uint8(min(uint64(255), bSum/wSum))
				}
			}
		}
		return dst
	}
	for y := range nh {
		y0 := b.Min.Y + y*h/nh
		y1 := b.Min.Y + (y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		dstRow := y * dst.Stride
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
			dOff := dstRow + x*4
			dst.Pix[dOff+3] = uint8(aSum / cnt)
			if wSum > 0 {
				dst.Pix[dOff+0] = uint8(rSum / wSum)
				dst.Pix[dOff+1] = uint8(gSum / wSum)
				dst.Pix[dOff+2] = uint8(bSum / wSum)
			}
		}
	}
	return dst
}

// luminanceLiftRGBA converts RGB channels to high-contrast grayscale preserving
// alpha, deep strand roots, and crisp highlight streaks so runtime color multipliers
// tint hair and irises richly without washing them out to flat gray.
func luminanceLiftRGBA(src *image.RGBA, gain float32) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// Precompute 256-entry gamma/S-curve LUT instead of calling math.Pow per pixel.
	var lut [256]uint8
	for i := range 256 {
		lum01 := float32(i) / 255.0
		lifted := float32(math.Pow(float64(clamp01(lum01*gain)), 0.72))
		lifted = clamp01(0.18 + 0.82*lifted)
		lut[i] = uint8(lifted * 255.0)
	}
	srcPix := src.Pix
	dstPix := dst.Pix
	rowBytes := w * 4
	for y := range h {
		sStart := (b.Min.Y+y-src.Rect.Min.Y)*src.Stride + (b.Min.X-src.Rect.Min.X)*4
		dStart := y * dst.Stride
		sRow := srcPix[sStart : sStart+rowBytes]
		dRow := dstPix[dStart : dStart+rowBytes]
		for o := 0; o < rowBytes; o += 4 {
			a := sRow[o+3]
			if a != 0 {
				lum := (77*uint32(sRow[o+0]) + 150*uint32(sRow[o+1]) + 29*uint32(sRow[o+2])) >> 8
				v := lut[lum]
				dRow[o+0] = v
				dRow[o+1] = v
				dRow[o+2] = v
				dRow[o+3] = a
			}
		}
	}
	return dst
}

// VRMAnimator evaluates studio CC0 motion-capture locomotion & combat animations
// layered with 2nd-order SpringBone secondary physics for long hair and skirt flaps.
type VRMAnimator struct {
	feet          footSolver
	bundle        *RigBundle
	mocap         *VRMMocapLibrary
	idleTime      float32
	locoPhase     float32 // normalized [0, 1) synchronized stride cycle across walk/jog/sprint
	moveBlend     float32 // 0 = idle, 1 = moving
	speedFilt     float32 // smoothed horizontal speed (m/s)
	castBlend     float32
	castTime      float32
	airBlend      float32
	airTime       float32
	swimPhase     float32
	strokeBlend   float32
	wasAirborne   bool
	landingTime   float32
	landingWeight float32
	acceleration  float32
	braking       float32
	slope         float32
	downBlend     float32
	downTime      float32

	// Smoothly blended upper-body weapon & offhand stance offsets (bones VRMSpine..VRMRightHand).
	stanceInit        bool
	stancePre         [12]math3d.Quat
	stancePost        [12]math3d.Quat
	stanceTargetValid bool
	stanceLastWeapon  WeaponStance
	stanceLastOffhand OffhandStance
	stanceLastMove    float32
	stanceLastAim     float32
	stanceTargetPre   [12]math3d.Quat
	stanceTargetPost  [12]math3d.Quat
	mountBlend        float32
	lastMount         MountPose
	swimBlend         float32
	flyBlend          float32

	// Action layers selected by AnimState.State: the dash, hit and emote clips, and the combat clip (cast, channel or combo swing) the cast blend fades out with.
	dashBlend   float32
	dashTime    float32
	hitBlend    float32
	hitTime     float32
	emoteBlend  float32
	emoteTime   float32
	emoteName   string
	emoteClip   *VRMMocapClip
	combatClip  *VRMMocapClip
	combatTime  float32
	combatNoBow bool

	// Secondary damped spring chains for 3-segment hair and 4-flap skirt.
	hairSpring  [3]spring2D
	skirtSpring [4]spring2D

	invBindPureTrans bool
	invBindPos       [VRMJointCount]math3d.Vec3
	jointParents     [VRMJointCount]int8

	restPose anim3d.Pose
	poseBuf  anim3d.Pose
	worldBuf []math3d.Mat4
	skinBuf  []math3d.Mat4
}

// NewVRMAnimator allocates a VRM animator bound to rig using the registered default mocap library.
func NewVRMAnimator(rig *RigBundle) *VRMAnimator {
	rest := rig.Rig.RestPose()
	pure := len(rig.InverseBind) >= VRMJointCount
	var invPos [VRMJointCount]math3d.Vec3
	if pure {
		for i := range VRMJointCount {
			if !isPureTranslationMat4(&rig.InverseBind[i]) {
				pure = false
				break
			}
			invPos[i] = math3d.Vec3{
				X: rig.InverseBind[i][12],
				Y: rig.InverseBind[i][13],
				Z: rig.InverseBind[i][14],
			}
		}
	}
	var parents [VRMJointCount]int8
	for i := range VRMJointCount {
		parents[i] = int8(rig.Rig.Parent(i))
	}
	return &VRMAnimator{
		bundle:           rig,
		mocap:            DefaultVRMMocap(),
		invBindPureTrans: pure,
		invBindPos:       invPos,
		jointParents:     parents,
		restPose:         rest,
		poseBuf:          anim3d.Pose{Joints: make([]math3d.Transform, len(rest.Joints))},
		worldBuf:         make([]math3d.Mat4, VRMJointCount),
		skinBuf:          make([]math3d.Mat4, VRMJointCount),
	}
}

// SetMocap overrides the mocap clip library for this animator instance.
func (a *VRMAnimator) SetMocap(lib *VRMMocapLibrary) {
	a.mocap = lib
}

// Update advances locomotion, combat, and hair/skirt spring physics and returns world-space skinning matrices.
func (a *VRMAnimator) Update(dt time.Duration, rootWorld math3d.Mat4, st AnimState) []math3d.Mat4 {
	return a.UpdateOnGround(dt, rootWorld, st, nil)
}

// Measured ankle sweeps during support in the bundled walk, jog and sprint clips, in metres per cycle.
func gaitCadence(speed float32) float32 {
	jog := clamp01((speed - 1.65) / 2.55)
	sprint := clamp01((speed - 4.2) / 2.35)
	cadence := min(2.32, speed/1.32)
	cadence += (speed/3.72 - cadence) * jog
	cadence += (speed/3.27 - cadence) * sprint
	return min(2.36, cadence)
}

// Integrate only the gait filters and clock at short intervals. A distant character can accumulate two frames, longer than the spring solver's 80 ms limit.
func (a *VRMAnimator) advanceGait(dt time.Duration, st AnimState) {
	if dt <= 0 {
		return
	}
	// Bound catch-up after a stall to less than half a stride at the shortest supported body scale.
	dt = min(dt, 180*time.Millisecond)
	scale := st.BodyScale
	if scale <= 0 {
		scale = 1
	}
	steps := max(1, int(math.Round(dt.Seconds()*120)))
	step := float32(dt.Seconds() / float64(steps))
	response := float32(1 - math.Exp(-18*float64(step)))
	grounded := !st.Airborne && !st.Down && !st.Swimming && !st.Flying && st.MountPose == MountPoseNone
	grounded = grounded && a.airBlend+a.mountBlend+a.swimBlend+a.flyBlend+a.downBlend < .01
	recovery := float32(1 - math.Exp(-9*float64(step)))
	for range steps {
		a.acceleration += (clampRange((st.Speed-a.speedFilt)*.55, -1, 1) - a.acceleration) * response
		// Absorb rapid speed loss near a stop, then release the load more slowly than it builds.
		load := float32(0)
		if grounded {
			load = clamp01((-a.acceleration-.12)/.68) * clamp01((3-st.Speed)/2)
		}
		// Let the blended action take over any remaining compression on takeoff.
		rate := response
		if load < a.braking {
			rate = recovery
		}
		a.braking += (load - a.braking) * rate
		a.speedFilt += (st.Speed - a.speedFilt) * response
		targetMove := clamp01((a.speedFilt - 0.12) / 0.55)
		a.moveBlend += (targetMove - a.moveBlend) * response

		if a.moveBlend > .005 {
			a.locoPhase += step * gaitCadence(a.speedFilt) / scale
		}
	}
	a.locoPhase -= float32(math.Floor(float64(a.locoPhase)))
}

// UpdateOnGround fits the near player's legs to a world-space height sampler. The renderer supplies a translation, yaw and uniform scale in rootWorld.
func (a *VRMAnimator) UpdateOnGround(dt time.Duration, rootWorld math3d.Mat4, st AnimState, height func(x, z float32) float32) []math3d.Mat4 {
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
	response := float32(1 - math.Exp(-18*float64(dtSec)))
	a.slope += (st.Slope - a.slope) * response
	a.advanceGait(dt, st)

	targetCast := float32(0)
	if st.Casting {
		targetCast = 1
		a.castTime += dtSec
	} else {
		a.castTime = 0
	}
	a.castBlend += (targetCast - a.castBlend) * clamp01(dtSec*14)

	targetAir := float32(0)
	if st.Airborne && !st.Down && !st.Swimming && !st.Flying && st.MountPose == MountPoseNone {
		targetAir = 1
		if !a.wasAirborne {
			a.airTime = 0
		}
		a.airTime += dtSec
		a.landingWeight = 0
	} else {
		if a.wasAirborne && !st.Swimming && !st.Flying && !st.Down && st.MountPose == MountPoseNone {
			a.landingWeight = clamp01(a.airTime / .34)
			a.landingTime = 0
		}
		a.landingTime += dtSec
	}
	a.wasAirborne = targetAir > 0
	a.airBlend += (targetAir - a.airBlend) * response

	targetSwim := float32(0)
	if st.Swimming && !st.Down {
		targetSwim = 1
	}
	a.swimBlend += (targetSwim - a.swimBlend) * float32(1-math.Exp(-9*float64(dtSec)))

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

	targetDash := float32(0)
	if st.State == CharDash && !st.Down {
		targetDash = 1
		a.dashTime = st.StateTime
	}
	a.dashBlend += (targetDash - a.dashBlend) * clamp01(dtSec*18)
	targetHit := float32(0)
	if st.State == CharHit && !st.Down {
		targetHit = 1
		a.hitTime = st.StateTime
	}
	a.hitBlend += (targetHit - a.hitBlend) * clamp01(dtSec*20)
	targetEmote := float32(0)
	if st.State == CharEmote && !st.Down && st.Emote != "" {
		targetEmote = 1
		a.emoteTime = st.StateTime
		if st.Emote != a.emoteName || a.emoteClip == nil {
			a.emoteName, a.emoteClip = st.Emote, a.mocap.ClipFor(CharEmote, st.Emote)
		}
	}
	a.emoteBlend += (targetEmote - a.emoteBlend) * clamp01(dtSec*8)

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

	copy(a.poseBuf.Joints, a.restPose.Joints)

	var lThighPitch, rThighPitch float32
	if a.mocap != nil {
		a.mocap.ensureIndex()
	}
	var strideSin, strideCos float32
	var hasStrideSC bool
	if a.mocap != nil && a.mocap.clipIdle != nil {
		idleClip := a.mocap.clipIdle
		walkClip := a.mocap.clipWalk
		jogClip := a.mocap.clipJog
		sprintClip := a.mocap.clipSprint

		needIdle := a.moveBlend < 0.995 || walkClip == nil || (a.mountBlend > 0.005 && a.lastMount != MountPoseNone)
		var idleBase VRMMocapFrame
		var pose VRMMocapFrame
		if needIdle {
			idleBase = idleClip.SampleTime(a.idleTime)
			pose = idleBase
		}
		if a.moveBlend > 0.005 && walkClip != nil {
			// Mid-stance occurs later in the walk cycle than in either running clip.
			locoPose := walkClip.SampleNorm(a.locoPhase + .19)
			if jogClip != nil && a.speedFilt > 1.65 {
				locoPose = blendMocapFrames(locoPose, jogClip.SampleNorm(a.locoPhase+.10), clamp01((a.speedFilt-1.65)/2.55))
			}
			if sprintClip != nil && a.speedFilt > 4.2 {
				locoPose = blendMocapFrames(locoPose, sprintClip.SampleNorm(a.locoPhase+.11), clamp01((a.speedFilt-4.2)/2.35))
			}
			if a.moveBlend >= 0.995 {
				pose = locoPose
			} else {
				pose = blendMocapFrames(pose, locoPose, a.moveBlend)
			}
		}
		if a.airBlend > 0.005 {
			// A glide loops its own clip; a jump plays its clip once from take-off and holds near the apex.
			if st.State == CharGlide && a.mocap.clipGlide != nil {
				pose = blendMocapFrames(pose, a.mocap.clipGlide.SampleTime(a.idleTime), a.airBlend)
			} else if a.mocap.clipJump != nil {
				jumpPose := a.mocap.clipJump.SampleNorm(min(.82, a.airTime*.96))
				// Counterbalance the lifted knee, then bring both arms down as the legs extend.
				if a.mocap.clipTakeoff != nil {
					reach := smoothstep01(.10, .32, a.airTime)
					fall := smoothstep01(.32, .76, a.airTime)
					swing := reach * (1 - .65*fall)
					rotate := func(bone int, y, z float32) {
						jumpPose.Rots[bone] = stanceAxisQ(0, y, z).Mul(jumpPose.Rots[bone]).Norm()
					}
					rotate(VRMLeftUpperArm, -.35*swing, -.55*reach-.19*fall)
					rotate(VRMRightUpperArm, -.25*swing, .18*reach+.44*fall)
					rotate(VRMLeftLowerArm, -.36*swing, 0)
					rotate(VRMRightLowerArm, .19*swing, 0)
				}
				if start := a.mocap.clipTakeoff; start != nil && a.airTime < .36 {
					// Avoid replaying the full anticipatory squat once the server has lifted the root.
					rise := start.SampleNorm(.05 + .95*a.airTime/.36)
					jumpPose = blendMocapFrames(rise, jumpPose, smoothstep01(.21, .36, a.airTime))
				}
				pose = blendMocapFrames(pose, jumpPose, a.airBlend)
			}
		}
		if a.dashBlend > 0.005 && a.mocap.clipDash != nil {
			pose = blendMocapFrames(pose, a.mocap.clipDash.SampleTime(a.dashTime), a.dashBlend)
		}
		if land := a.mocap.clipLand; land != nil && a.landingWeight > 0 && a.landingTime < .46 {
			u := a.landingTime / .46
			weight := a.landingWeight * smoothstep01(0, .25, u) * (1 - smoothstep01(.35, 1, u))
			pose = blendMocapFrames(pose, land.SampleNorm(u), weight*(.54-.18*a.moveBlend))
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
			mountBase := idleBase
			if a.mocap.clipMount != nil {
				mountBase = a.mocap.clipMount.SampleTime(a.idleTime)
			}
			mountFrame := buildMountMocapFrame(mountBase, pose, a.lastMount, st.Weapon, st.Offhand, a.moveBlend, st.YawVel, st.Time)
			pose = blendMocapFrames(pose, mountFrame, a.mountBlend)
		}
		if a.swimBlend > 0.005 {
			var swimFrame VRMMocapFrame
			tread, swim := a.mocap.clipTread, a.mocap.clipSwim
			if tread != nil && swim != nil && tread.Duration > 0 && swim.Duration > 0 {
				// Keep a shared, continuous phase when accelerating from a tread into a stroke.
				prev := a.strokeBlend
				a.strokeBlend += (smoothstep01(.2, 3.8, st.Speed) - prev) * float32(1-math.Exp(-6*float64(dtSec)))
				stroke := smoothstep01(0, 1, a.strokeBlend)
				avg := (stroke + smoothstep01(0, 1, prev)) * .5
				hz := (1-avg)/tread.Duration + avg*clampRange(a.speedFilt/5.2, .78, 1.38)/swim.Duration
				a.swimPhase += dtSec * hz
				a.swimPhase -= float32(math.Floor(float64(a.swimPhase)))
				swimFrame = blendMocapFrames(tread.SampleNorm(a.swimPhase), swim.SampleNorm(a.swimPhase), stroke)
				// The server's swimming root is 0.55 m below the surface. Preserve the recorded bob around that waterline.
				waterline := float32(.55)
				if rootWorld[5] > 0 {
					waterline /= rootWorld[5]
				}
				swimFrame.HipsDelta.Y += waterline - .15 + .10*stroke - a.restPose.Joints[VRMHips].Pos.Y
			} else {
				swimFrame = buildSwimMocapFrame(pose, a.moveBlend, st.Time)
			}
			pose = blendMocapFrames(pose, swimFrame, a.swimBlend)
		} else {
			a.swimPhase, a.strokeBlend = 0, 0
		}
		if a.flyBlend > 0.005 && a.mountBlend < 0.5 {
			flyFrame := buildFlyMocapFrame(pose, a.moveBlend, st.YawVel, st.Time)
			pose = blendMocapFrames(pose, flyFrame, a.flyBlend)
		}
		if st.Casting {
			// Pick the combat clip while the action lasts and keep it while the cast blend fades out, so a finished swing does not snap to another clip.
			a.combatClip, a.combatTime = a.mocap.clipCast, a.castTime
			if (st.Weapon == WeaponStanceOneHand || st.Weapon == WeaponStanceTwoHand || st.Weapon == WeaponStanceDagger) && a.mocap.clipAttack != nil {
				a.combatClip = a.mocap.clipAttack
			}
			a.combatNoBow = st.Weapon != WeaponStanceBow && st.Weapon != WeaponStanceCrossbow
			switch {
			case st.State.IsAttack() && a.mocap.clipCombo[st.State-CharAttack1] != nil:
				a.combatClip = a.mocap.clipCombo[st.State-CharAttack1]
				a.combatTime, a.combatNoBow = clipTime(a.combatClip, st.StateTime), true
			case st.State == CharChannel && a.mocap.clipChannel != nil:
				a.combatClip, a.combatTime, a.combatNoBow = a.mocap.clipChannel, st.StateTime, true
			}
		}
		if a.castBlend > 0.005 && a.combatClip != nil && a.combatNoBow {
			combatPose := a.combatClip.SampleTime(a.combatTime)
			for b := VRMSpine; b <= VRMRightHand; b++ {
				pose.Rots[b] = quatSlerpShortest(pose.Rots[b], combatPose.Rots[b], a.castBlend)
			}
		}
		if a.hitBlend > 0.005 && a.mocap.clipHit != nil {
			hitPose := a.mocap.clipHit.SampleTime(clipTime(a.mocap.clipHit, a.hitTime))
			for b := VRMHips; b <= VRMRightHand; b++ {
				pose.Rots[b] = quatSlerpShortest(pose.Rots[b], hitPose.Rots[b], a.hitBlend)
			}
			pose.HipsDelta = pose.HipsDelta.Add(hitPose.HipsDelta.Scale(a.hitBlend))
		}
		if a.emoteBlend > 0.005 && a.emoteClip != nil {
			pose = blendMocapFrames(pose, a.emoteClip.SampleTime(clipTime(a.emoteClip, a.emoteTime)), a.emoteBlend)
		}
		if a.downBlend > 0.005 && a.mocap.clipDeath != nil {
			deathPose := a.mocap.clipDeath.SampleTime(a.downTime)
			pose = blendMocapFrames(pose, deathPose, a.downBlend)
		}

		a.poseBuf.Joints[VRMHips].Pos = a.poseBuf.Joints[VRMHips].Pos.Add(pose.HipsDelta)
		for b := range 18 {
			a.poseBuf.Joints[b].Rot = pose.Rots[b]
		}
		a.balance(st, height != nil)
		// Estimate signed thigh forward swing (positive when leg swings forward +Z) for skirt collision!
		lDir := pose.Rots[VRMLeftUpperLeg].RotateVec3(math3d.Vec3{Y: -1})
		rDir := pose.Rots[VRMRightUpperLeg].RotateVec3(math3d.Vec3{Y: -1})
		lThighPitch = lDir.Z
		rThighPitch = rDir.Z
	} else {
		// Minimal procedural fallback only if no mocap bundle is loaded (isolated unit tests).
		t := st.Time
		breath := float32(math.Sin(float64(t * 2.1)))
		ss, sc := math.Sincos(float64(a.locoPhase * 2 * math.Pi))
		strideSin, strideCos = float32(ss), float32(sc)
		hasStrideSC = true
		absStride := strideSin
		if absStride < 0 {
			absStride = -absStride
		}
		a.poseBuf.Joints[VRMHips].Pos.Y += 0.012*breath*(1-a.moveBlend) + absStride*0.035*a.moveBlend
		// Precomputed QuatFromAxisAngle(Vec3Forward(), +/-1.16)
		const armSin = 0.5480239391326904 // sin(0.58)
		const armCos = 0.8364626765251160 // cos(0.58)
		a.poseBuf.Joints[VRMLeftUpperArm].Rot = math3d.Quat{Z: armSin, W: armCos}
		a.poseBuf.Joints[VRMRightUpperArm].Rot = math3d.Quat{Z: -armSin, W: armCos}
		lThighPitch = -0.45 * strideSin * a.moveBlend
		rThighPitch = 0.45 * strideSin * a.moveBlend
		lsx, lcx := sincosHalf(-lThighPitch)
		a.poseBuf.Joints[VRMLeftUpperLeg].Rot = math3d.Quat{X: lsx, W: lcx}
		a.poseBuf.Joints[VRMRightUpperLeg].Rot = math3d.Quat{X: -lsx, W: lcx}
	}

	// Secondary SpringBone physics for 3-segment long back hair (18..20).
	// Running pulls hair gracefully backward (+X rotation lifts -Y hair toward -Z);
	// yaw turns & breeze impart gentle lateral sway (Z rotation).
	breeze := float32(math.Sin(float64(st.Time*1.7)))*0.035 + float32(math.Sin(float64(st.Time*3.1)))*0.015
	speedDrag := clampRange(a.speedFilt*0.075, 0, 0.42)
	turnWhip := clampRange(st.YawVel*0.09, -0.35, 0.35)
	var stepBounce float32
	if a.moveBlend > 0.001 {
		if hasStrideSC {
			stepBounce = (2 * strideSin * strideCos) * 0.045 * a.moveBlend
		} else {
			stepBounce = float32(math.Sin(float64(a.locoPhase*4*math.Pi))) * 0.045 * a.moveBlend
		}
	}
	hairWeights := [3]float32{0.35, 0.72, 1.10}
	hairStiff := [3]float32{52, 38, 28}
	hairDamp := [3]float32{9.5, 7.8, 6.2}
	// Evaluate cos(st.Time*1.3 + i*0.7) for i=0,1,2 via angle-addition recurrence (1 Sincos vs 3 Cos).
	hs, hc := math.Sincos(float64(st.Time * 1.3))
	const (
		stepS = 0.6442176872376911 // sin(0.7)
		stepC = 0.7648421872844885 // cos(0.7)
	)
	for i := range 3 {
		tgtX := -(speedDrag + stepBounce + 0.025*float32(hc)) * hairWeights[i]
		tgtZ := (turnWhip + breeze) * hairWeights[i]
		a.hairSpring[i].step(tgtX, tgtZ, hairStiff[i], hairDamp[i], dtSec)
		a.poseBuf.Joints[VRMHairUpper+i].Rot = quatXZ(a.hairSpring[i].x, a.hairSpring[i].z)
		hs, hc = hs*stepC+hc*stepS, hc*stepC-hs*stepS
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

	a.poseBuf.Joints[VRMSkirtFront].Rot = quatXZ(a.skirtSpring[0].x, a.skirtSpring[0].z)
	a.poseBuf.Joints[VRMSkirtBack].Rot = quatXZ(a.skirtSpring[1].x, a.skirtSpring[1].z)
	a.poseBuf.Joints[VRMSkirtLeft].Rot = quatZX(a.skirtSpring[2].z, a.skirtSpring[2].x)
	a.poseBuf.Joints[VRMSkirtRight].Rot = quatZX(a.skirtSpring[3].z, a.skirtSpring[3].x)

	if height != nil && !st.Airborne && !st.Flying && !st.Swimming && !st.Down && st.MountPose == MountPoseNone && a.mountBlend+a.swimBlend+a.flyBlend+a.downBlend < .01 {
		a.fitFeet(rootWorld, height, dtSec, st.YawVel)
	} else {
		a.feet = footSolver{}
	}

	return a.PlacePose(rootWorld)
}

// PlacePose rebuilds world joints and skin matrices for the last evaluated local pose without advancing gait, foot solving or secondary motion. Call Update or UpdateOnGround first.
func (a *VRMAnimator) PlacePose(rootWorld math3d.Mat4) []math3d.Mat4 {
	// Fuse world propagation and skinning using cached parent indices.
	var local math3d.Mat4
	joints := a.poseBuf.Joints
	worldBuf := a.worldBuf
	skinBuf := a.skinBuf
	_ = joints[VRMJointCount-1]
	_ = worldBuf[VRMJointCount-1]
	_ = skinBuf[VRMJointCount-1]
	if a.invBindPureTrans {
		for i := range VRMJointCount {
			jt := &joints[i]
			p := a.jointParents[i]
			var pMat *math3d.Mat4
			if p >= 0 {
				pMat = &worldBuf[p]
			} else {
				pMat = &rootWorld
			}
			if jt.Rot.X == 0 && jt.Rot.Y == 0 && jt.Rot.Z == 0 && jt.Rot.W == 1 &&
				jt.Scale.X == 1 && jt.Scale.Y == 1 && jt.Scale.Z == 1 {
				mulAffineTranslateInto(&worldBuf[i], pMat, jt.Pos.X, jt.Pos.Y, jt.Pos.Z)
			} else {
				transformToMat4Into(&local, jt)
				mulAffineInto(&worldBuf[i], pMat, &local)
			}
			ip := a.invBindPos[i]
			mulAffineTranslateInto(&skinBuf[i], &worldBuf[i], ip.X, ip.Y, ip.Z)
		}
	} else {
		invBind := a.bundle.InverseBind
		for i := range VRMJointCount {
			jt := &joints[i]
			p := a.jointParents[i]
			var pMat *math3d.Mat4
			if p >= 0 {
				pMat = &worldBuf[p]
			} else {
				pMat = &rootWorld
			}
			if jt.Rot.X == 0 && jt.Rot.Y == 0 && jt.Rot.Z == 0 && jt.Rot.W == 1 &&
				jt.Scale.X == 1 && jt.Scale.Y == 1 && jt.Scale.Z == 1 {
				mulAffineTranslateInto(&worldBuf[i], pMat, jt.Pos.X, jt.Pos.Y, jt.Pos.Z)
			} else {
				transformToMat4Into(&local, jt)
				mulAffineInto(&worldBuf[i], pMat, &local)
			}
			mulAffineInto(&skinBuf[i], &worldBuf[i], &invBind[i])
		}
	}
	return skinBuf
}

// sincosHalf returns (sin(a/2), cos(a/2)) with full float32 accuracy (< 2e-7)
// via a 5th-order polynomial on [-0.8, 0.8] and exact math.Sincos outside.
func sincosHalf(a float32) (float32, float32) {
	if a == 0 {
		return 0, 1
	}
	if a > -0.8 && a < 0.8 {
		h := a * 0.5
		h2 := h * h
		s := h * (1.0 - h2*(1.0/6.0-h2*(1.0/120.0)))
		c := 1.0 - h2*(0.5-h2*(1.0/24.0-h2*(1.0/720.0)))
		return s, c
	}
	s, c := math.Sincos(float64(a) * 0.5)
	return float32(s), float32(c)
}

func quatXZ(rx, rz float32) math3d.Quat {
	sx, cx := sincosHalf(rx)
	sz, cz := sincosHalf(rz)
	return math3d.Quat{
		X: sx * cz,
		Y: -sx * sz,
		Z: cx * sz,
		W: cx * cz,
	}
}

func quatZX(rz, rx float32) math3d.Quat {
	sx, cx := sincosHalf(rx)
	sz, cz := sincosHalf(rz)
	return math3d.Quat{
		X: cz * sx,
		Y: sz * sx,
		Z: sz * cx,
		W: cz * cx,
	}
}

// JointWorld returns the last evaluated world matrix for joint idx (e.g. VRMRightHand).
func (a *VRMAnimator) JointWorld(idx int) math3d.Mat4 {
	if idx < 0 || idx >= len(a.worldBuf) {
		return math3d.Mat4Identity()
	}
	return a.worldBuf[idx]
}

// Shift the pelvis while keeping the recorded ankle positions and orientations for the terrain solver.
func (a *VRMAnimator) shiftPelvis(brake, push float32) {
	joints := a.poseBuf.Joints
	hips := joints[VRMHips]
	shift := math3d.Vec3{Y: -.099*brake - .085*push, Z: -.052*brake + .075*push}
	for _, leg := range []int{VRMLeftUpperLeg, VRMRightUpperLeg} {
		thigh := hips.Mul(joints[leg])
		knee := thigh.Mul(joints[leg+1])
		ankle := knee.Mul(joints[leg+2])
		pole := knee.Pos.Add(math3d.Vec3{Z: .17 * (brake + push)})
		_, _, swing, flex := anim3d.SolveTwoBoneIK(thigh.Pos, knee.Pos, ankle.Pos, ankle.Pos.Sub(shift), pole)
		upper := swing.Mul(thigh.Rot)
		lower := flex.Mul(swing).Mul(knee.Rot)
		joints[leg].Rot = hips.Rot.Inverse().Mul(upper).Norm()
		joints[leg+1].Rot = upper.Inverse().Mul(lower).Norm()
		joints[leg+2].Rot = lower.Inverse().Mul(ankle.Rot).Norm()
	}
	joints[VRMHips].Pos = hips.Pos.Add(shift)
}

// Distribute turns along the spine, lower the centre of mass on impact and counter-rotate the ankles as the knees flex.
func (a *VRMAnimator) balance(st AnimState, fitFeet bool) {
	weight := (1 - a.mountBlend) * (1 - a.swimBlend) * (1 - a.flyBlend) * (1 - a.downBlend) * (1 - a.castBlend)
	if weight < .001 {
		return
	}
	ground := weight * (1 - a.airBlend)
	speed := clamp01(a.speedFilt / 6)
	turn := clampRange(st.YawVel/7, -1, 1) * ground
	bank := turn * speed
	impact := float32(0)
	if a.landingTime < .32 && (a.mocap == nil || a.mocap.clipLand == nil) {
		u := a.landingTime / .32
		impact = ground * a.landingWeight * 6.75 * u * (1 - u) * (1 - u)
	}
	// Relaxed breathing remains visible through the idle hold.
	breath := float32(math.Sin(float64(a.idleTime)*2.17)) * (1 - a.moveBlend) * ground
	brake := a.braking * ground
	// Transfer weight forward only while the first stride is blending in.
	push := float32(0)
	if !st.Airborne && !st.Down && !st.Swimming && !st.Flying && st.MountPose == MountPoseNone {
		push = clamp01((a.acceleration-.08)*1.8) * (1 - a.moveBlend) * ground
	}
	lean := .24*push + ground*(.105*a.acceleration+.085*speed+.17*a.slope) + .18*impact + .24*brake
	joints := a.poseBuf.Joints
	rotate := func(i int, x, y, z float32) {
		joints[i].Rot = stanceAxisQ(x, y, z).Mul(joints[i].Rot).Norm()
	}
	phase := float64(a.locoPhase) * 2 * math.Pi
	sway := float32(math.Cos(phase)) * a.moveBlend * ground
	joints[VRMHips].Pos.Y += .006*breath - .081*impact
	joints[VRMHips].Pos.X += .016*sway + .035*bank
	if brake+push > .001 {
		a.shiftPelvis(brake, push)
	}
	rotate(VRMSpine, lean*.59, .13*turn, -.14*bank)
	rotate(VRMChest, lean*.41-.018*breath, .11*turn+.046*sway, -.09*bank)
	rotate(VRMNeck, -.56*lean, .18*turn-.025*sway, .12*bank)
	rotate(VRMHead, -.22*lean+.009*breath, .10*turn, .044*bank)
	slope := a.slope
	if fitFeet {
		slope = 0
	}
	for i, leg := range []int{VRMLeftUpperLeg, VRMRightUpperLeg} {
		side := float32(1 - 2*i)
		rise := max(0, -side*float32(math.Sin(phase))*slope) * a.moveBlend * ground
		bend := .39*impact + .36*rise
		rotate(leg, -bend, 0, 0)
		rotate(leg+1, 2*bend, 0, 0)
		rotate(leg+2, -bend-.55*slope*ground, 0, 0)
	}
	// The source jump is a looped hold. Extend the legs toward the ground after the initial tuck.
	if a.airBlend > .001 {
		t := clamp01((a.airTime-.16)/.47) * a.airBlend * weight
		rotate(VRMLeftUpperLeg, .37*t, 0, 0)
		rotate(VRMLeftLowerLeg, -.38*t, 0, 0)
		rotate(VRMRightUpperLeg, -.14*t, 0, 0)
		rotate(VRMSpine, .12*t, 0, 0)
	}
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
	var targetPre, targetPost *[12]math3d.Quat
	if a.stanceTargetValid &&
		weapon == a.stanceLastWeapon &&
		offhand == a.stanceLastOffhand &&
		moveBlend == a.stanceLastMove &&
		aimBlend == a.stanceLastAim {
		targetPre = &a.stanceTargetPre
		targetPost = &a.stanceTargetPost
	} else {
		ident := math3d.QuatIdentity()
		for i := range 12 {
			a.stanceTargetPre[i] = ident
			a.stanceTargetPost[i] = ident
		}
		setPre := func(bone int, rx, ry, rz float32) {
			a.stanceTargetPre[bone-VRMSpine] = stanceAxisQ(rx, ry, rz)
		}
		setPost := func(bone int, rx, ry, rz float32) {
			a.stanceTargetPost[bone-VRMSpine] = stanceAxisQ(rx, ry, rz)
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
			setPost(VRMRightHand, 0.25, 0.56*idleW, 0.08)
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
			setPost(VRMRightHand, 0.39*idleW, 0.58*idleW, -0.20*idleW)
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
			setPost(VRMRightHand, -0.69, -0.02*idleW-0.22*runW, 0.52)
			setPre(VRMLeftUpperArm, -0.14*idleW, 0, 0.10*idleW)
			setPost(VRMLeftLowerArm, 0, -0.44*idleW, 0)

		case WeaponStanceWand:
			// Nimble arcane wand poise: right forearm elevated gracefully at chest height with
			// outward clearance and a flicked wrist presenting the glowing crystal wand forward.
			setPre(VRMChest, 0, -0.08*idleW, 0)
			setPre(VRMHead, 0, 0.07*idleW, 0)
			setPre(VRMRightUpperArm, -0.36*idleW-0.18*runW, 0.06*idleW, -0.28-0.06*runW)
			setPost(VRMRightLowerArm, -0.08*idleW, 0.92*idleW+0.42*runW, 0)
			setPost(VRMRightHand, -0.64*idleW, -0.56*idleW, -0.10*idleW)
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
			setPost(VRMRightHand, 0.27, 0.56*idleW, -0.16)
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
			setPost(VRMRightHand, -0.76, 0.28*idleW-0.14*draw, -0.10)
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
			setPost(VRMRightHand, -0.60, 0.10*idleW-0.10*aim, -0.08)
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

		a.stanceLastWeapon = weapon
		a.stanceLastOffhand = offhand
		a.stanceLastMove = moveBlend
		a.stanceLastAim = aimBlend
		a.stanceTargetValid = true
		targetPre = &a.stanceTargetPre
		targetPost = &a.stanceTargetPost
	}

	// Smoothly slerp cached stance offsets so live weapon swaps glide naturally, while
	// snapping immediately on first frame (or dt == 0 in unit tests / initial paperdoll open).
	if !a.stanceInit || dtSec <= 0 {
		a.stancePre = *targetPre
		a.stancePost = *targetPost
		a.stanceInit = true
	} else {
		rate := clamp01(dtSec * 12)
		for i := range 12 {
			if a.stancePre[i] != targetPre[i] {
				a.stancePre[i] = quatSlerpShortest(a.stancePre[i], targetPre[i], rate)
			}
			if a.stancePost[i] != targetPost[i] {
				a.stancePost[i] = quatSlerpShortest(a.stancePost[i], targetPost[i], rate)
			}
		}
	}

	if weight <= 0.001 {
		return
	}
	ident := math3d.QuatIdentity()
	for i := range 12 {
		pre := a.stancePre[i]
		post := a.stancePost[i]
		hasPre := pre != ident
		hasPost := post != ident
		if !hasPre && !hasPost {
			continue
		}
		bone := VRMSpine + i
		if weight < 0.999 {
			if hasPre {
				pre = quatSlerpShortest(ident, pre, weight)
			}
			if hasPost {
				post = quatSlerpShortest(ident, post, weight)
			}
		}
		rot := pose.Rots[bone]
		if hasPre {
			rot = pre.Mul(rot)
		}
		if hasPost {
			rot = rot.Mul(post)
		}
		pose.Rots[bone] = rot.Norm()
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
// when stationary and streamlined upward soaring with banking when moving.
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
