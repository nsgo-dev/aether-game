package toonchar

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// CustomAvatar holds an externally loaded glTF/GLB character mesh (and optional
// embedded diffuse texture) normalized to stand at Y=0 (~1.75m tall) so users
// can drop any high-poly VRM/glTF anime hero model into Aether via -avatar.
type CustomAvatar struct {
	Mesh   render3d.SkinnedMesh
	Albedo *image.RGBA
	// Mapping describes how the model's skeleton was bound to the 16-bone rig: "vrm-humanoid", "bone-names", or "rigid" (no skin, everything on the hips).
	Mapping string
	// Clips keeps the source palette when a playable animation was requested and found.
	Clips *AvatarClips
}

// LoadCustomAvatarGLB reads a binary .glb file from disk via NSGo Game's pure-Go
// pkg/gltf loader, normalizes its scale/grounding to humanoid height (1.75m),
// maps its skin joints onto the 16-bone rig (or binds rigidly to JointHips when static),
// and decodes the first embedded base-color image when present.
func LoadCustomAvatarGLB(path string) (*CustomAvatar, error) {
	return loadAvatarFile(path, false)
}

// LoadCustomAvatarBytes decodes a .glb byte slice into a CustomAvatar.
func LoadCustomAvatarBytes(raw []byte) (*CustomAvatar, error) {
	return loadAvatarBytes(raw, false)
}

// LoadAnimatedAvatarGLB keeps the original palette for supported baked actions and falls back to the standard avatar binding otherwise.
func LoadAnimatedAvatarGLB(path string) (*CustomAvatar, error) {
	return loadAvatarFile(path, true)
}

func loadAvatarFile(path string, animated bool) (*CustomAvatar, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("toonchar: read avatar %s: %w", path, err)
	}
	return loadAvatarBytes(raw, animated)
}

func loadAvatarBytes(raw []byte, animated bool) (*CustomAvatar, error) {
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse avatar glb: %w", err)
	}
	if err := doc.ComputeWorldMatrices(); err != nil {
		return nil, fmt.Errorf("toonchar: avatar node transforms: %w", err)
	}

	var out render3d.SkinnedMesh
	var morphs avatarMorphs
	out.JointCount = JointCount
	// Skin influences as glTF node indices (-1 = unused) until the rig mapping is known.
	var nodeInfl [][4]int
	skinned := false

	for _, ni := range doc.DrawableNodes() {
		n := doc.Nodes[ni]
		if n.Mesh < 0 || n.Mesh >= len(doc.Meshes) {
			continue
		}
		var skin *gltf.Skin
		var bindMats []math3d.Mat4
		if n.Skin >= 0 && n.Skin < len(doc.Skins) {
			skin = &doc.Skins[n.Skin]
			// Bind-pose mesh-to-world transform per skin joint: jointWorld * inverseBind.
			bindMats = make([]math3d.Mat4, len(skin.Joints))
			for k, jn := range skin.Joints {
				m := math3d.Mat4Identity()
				if jn >= 0 && jn < len(doc.Nodes) {
					m = doc.Nodes[jn].WorldMatrix
				}
				if k < len(skin.InverseBindMatrices) {
					m = m.Mul(skin.InverseBindMatrices[k])
				}
				bindMats[k] = m
			}
		}
		for _, prim := range doc.Meshes[n.Mesh].Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			base := uint32(len(out.Positions))
			hasSkin := skin != nil && len(prim.Joints0) == len(prim.Positions) && len(prim.Weights0) == len(prim.Positions)
			for i, p := range prim.Positions {
				nrm := math3d.Vec3Up()
				if i < len(prim.Normals) {
					nrm = prim.Normals[i]
				}
				infl := [4]int{-1, -1, -1, -1}
				var w math3d.Vec4
				if hasSkin {
					jw := prim.Weights0[i]
					wk := [4]float32{jw.X, jw.Y, jw.Z, jw.W}
					sum := float32(0)
					var wp, wn math3d.Vec3
					for k := range 4 {
						sj := int(prim.Joints0[i][k])
						if wk[k] <= 0 || sj >= len(skin.Joints) {
							wk[k] = 0
							continue
						}
						infl[k] = skin.Joints[sj]
						wp = wp.Add(bindMats[sj].TransformPoint(p).Scale(wk[k]))
						wn = wn.Add(bindMats[sj].TransformDir(nrm).Scale(wk[k]))
						sum += wk[k]
					}
					if sum > 1e-4 {
						p = wp.Scale(1 / sum)
						nrm = wn.Norm()
						w = math3d.Vec4{X: wk[0] / sum, Y: wk[1] / sum, Z: wk[2] / sum, W: wk[3] / sum}
						skinned = true
					} else {
						infl = [4]int{-1, -1, -1, -1}
						p = n.WorldMatrix.TransformPoint(p)
						nrm = n.WorldMatrix.TransformDir(nrm).Norm()
					}
				} else {
					p = n.WorldMatrix.TransformPoint(p)
					nrm = n.WorldMatrix.TransformDir(nrm).Norm()
				}
				out.Positions = append(out.Positions, p)
				out.Normals = append(out.Normals, nrm)
				if i < len(prim.TexCoords0) {
					out.UVs = append(out.UVs, prim.TexCoords0[i])
				} else {
					out.UVs = append(out.UVs, math3d.Vec2{X: p.X*0.5 + 0.5, Y: p.Y*0.5 + 0.5})
				}
				out.Weights = append(out.Weights, w)
				nodeInfl = append(nodeInfl, infl)
			}
			if animated && len(prim.Targets) > 0 {
				morphs.bind(doc, ni, prim, int(base), bindMats, out.Weights[base:])
			}
			if len(prim.Indices) > 0 {
				for _, idx := range prim.Indices {
					out.Indices = append(out.Indices, base+idx)
				}
			} else {
				for i := range prim.Positions {
					out.Indices = append(out.Indices, base+uint32(i))
				}
			}
		}
	}
	if len(out.Positions) == 0 || len(out.Indices) == 0 {
		return nil, fmt.Errorf("toonchar: avatar glb has no geometry")
	}

	// Normalize to 1.75m tall, grounded at Y=0 and centered on X/Z so the rig's pivots line up with the body.
	lo, hi := out.Positions[0], out.Positions[0]
	for _, p := range out.Positions {
		lo, hi = lo.Min(p), hi.Max(p)
	}
	height := hi.Y - lo.Y
	if height <= 1e-4 {
		return nil, fmt.Errorf("toonchar: avatar glb has degenerate height")
	}
	sc := float32(1.75) / height
	cx, cz := (lo.X+hi.X)*0.5, (lo.Z+hi.Z)*0.5
	for i, p := range out.Positions {
		out.Positions[i] = math3d.Vec3{X: (p.X - cx) * sc, Y: (p.Y - lo.Y) * sc, Z: (p.Z - cz) * sc}
	}

	mapping := "rigid"
	nodeJoint, fromVRM := mapAvatarSkeleton(doc, cx, 0.003*height)
	if skinned {
		mapping = "bone-names"
		if fromVRM {
			mapping = "vrm-humanoid"
		}
	}
	var clips *AvatarClips
	if animated && skinned {
		normalize := math3d.Scale(math3d.Vec3{X: sc, Y: sc, Z: sc}).Mul(math3d.Translate(math3d.Vec3{X: -cx, Y: -lo.Y, Z: -cz}))
		if player, indices := newAvatarClips(doc, nodeJoint, normalize); player != nil {
			clips = player
			nodeJoint = indices
			out.JointCount = len(player.joints)
		}
	}
	out.Joints = make([][4]uint16, len(out.Positions))
	for i, infl := range nodeInfl {
		if infl == [4]int{-1, -1, -1, -1} {
			out.Joints[i] = [4]uint16{JointHips, 0, 0, 0}
			if clips != nil {
				out.Joints[i][0] = nodeJoint[clips.hips]
			}
			out.Weights[i] = math3d.Vec4{X: 1}
			continue
		}
		for k, nodeIdx := range infl {
			if nodeIdx >= 0 && nodeIdx < len(nodeJoint) {
				out.Joints[i][k] = nodeJoint[nodeIdx]
			}
		}
	}

	if clips != nil && len(morphs.nodes) > 0 {
		morphs.init(out, sc)
		clips.morphs = morphs
	}
	var albedo *image.RGBA
	for idx := range doc.Images {
		if decoded, err := doc.DecodeImage(idx); err == nil && decoded != nil {
			albedo = ImageToRGBAInPlace(decoded)
			break
		}
	}
	return &CustomAvatar{Mesh: out, Albedo: albedo, Mapping: mapping, Clips: clips}, nil
}

// avatarBoneKind is the body region a source bone drives.
type avatarBoneKind uint8

const (
	boneUnknown avatarBoneKind = iota
	boneHips
	boneSpine
	boneChest
	boneNeck
	boneHead
	boneArm
	boneLeg
	boneHair
	boneCape
	boneWeapon
)

// vrmHumanBoneKinds maps VRM humanoid bone names (0.x and 1.0 share them) to body regions.
var vrmHumanBoneKinds = map[string]avatarBoneKind{
	"hips": boneHips, "spine": boneSpine, "chest": boneChest, "upperChest": boneChest,
	"neck": boneNeck, "head": boneHead, "jaw": boneHead, "leftEye": boneHead, "rightEye": boneHead,
	"leftShoulder": boneArm, "leftUpperArm": boneArm, "leftLowerArm": boneArm, "leftHand": boneArm,
	"rightShoulder": boneArm, "rightUpperArm": boneArm, "rightLowerArm": boneArm, "rightHand": boneArm,
	"leftUpperLeg": boneLeg, "leftLowerLeg": boneLeg, "leftFoot": boneLeg, "leftToes": boneLeg,
	"rightUpperLeg": boneLeg, "rightLowerLeg": boneLeg, "rightFoot": boneLeg, "rightToes": boneLeg,
}

// vrmHumanoidNodes returns body regions and left/right foot indices from the VRMC_vrm (1.0) or VRM (0.x) extension.
func vrmHumanoidNodes(doc *gltf.Document) (map[int]avatarBoneKind, [2]int) {
	feet := [2]int{-1, -1}
	out := map[int]avatarBoneKind{}
	add := func(name string, node int) {
		if k, ok := vrmHumanBoneKinds[name]; ok && node >= 0 && node < len(doc.Nodes) {
			out[node] = k
			switch name {
			case "leftFoot":
				feet[0] = node
			case "rightFoot":
				feet[1] = node
			}
		}
	}
	if raw, ok := doc.Extensions["VRMC_vrm"]; ok {
		var ext struct {
			Humanoid struct {
				HumanBones map[string]struct {
					Node int `json:"node"`
				} `json:"humanBones"`
			} `json:"humanoid"`
		}
		if json.Unmarshal(raw, &ext) == nil {
			for name, hb := range ext.Humanoid.HumanBones {
				add(name, hb.Node)
			}
		}
	}
	if raw, ok := doc.Extensions["VRM"]; ok && len(out) == 0 {
		var ext struct {
			Humanoid struct {
				HumanBones []struct {
					Bone string `json:"bone"`
					Node int    `json:"node"`
				} `json:"humanBones"`
			} `json:"humanoid"`
		}
		if json.Unmarshal(raw, &ext) == nil {
			for _, hb := range ext.Humanoid.HumanBones {
				add(hb.Bone, hb.Node)
			}
		}
	}
	return out, feet
}

// classifyBoneName infers the body region and the side the name claims (-1 left, +1 right, 0 none) for Mixamo ("mixamorig:LeftForeArm"), VRoid ("J_Bip_L_UpperArm"), 3ds Max Biped ("Bip01 L Thigh"), Rigify ("DEF-upper_arm.L") and generic names.
func classifyBoneName(name string) (avatarBoneKind, int) {
	n := strings.ToLower(name)
	if i := strings.LastIndexByte(n, ':'); i >= 0 {
		n = n[i+1:]
	}
	side := 0
	switch {
	case strings.Contains(n, "left"), strings.Contains(n, "_l_"), strings.Contains(n, " l "),
		strings.HasSuffix(n, ".l"), strings.HasSuffix(n, "_l"), strings.HasSuffix(n, "-l"), strings.HasSuffix(n, " l"),
		strings.HasPrefix(n, "l_"), strings.HasPrefix(n, "l."):
		side = -1
	case strings.Contains(n, "right"), strings.Contains(n, "_r_"), strings.Contains(n, " r "),
		strings.HasSuffix(n, ".r"), strings.HasSuffix(n, "_r"), strings.HasSuffix(n, "-r"), strings.HasSuffix(n, " r"),
		strings.HasPrefix(n, "r_"), strings.HasPrefix(n, "r."):
		side = 1
	}
	has := func(keys ...string) bool {
		for _, k := range keys {
			if strings.Contains(n, k) {
				return true
			}
		}
		return false
	}
	switch {
	case has("armature", "skeleton"):
		return boneUnknown, 0
	case has("hair", "ponytail", "bangs", "twintail"):
		return boneHair, side
	case has("cape", "cloak", "mantle"):
		return boneCape, side
	case has("weapon", "sword"):
		return boneWeapon, side
	case has("pelvis", "hips") || n == "hip":
		return boneHips, 0
	case has("upperchest", "chest", "spine2"):
		return boneChest, 0
	case has("spine"):
		return boneSpine, 0
	case has("neck"):
		return boneNeck, 0
	case has("head", "jaw", "eye"):
		return boneHead, 0
	case has("shoulder", "clavicle", "collar", "arm", "elbow", "wrist", "hand"):
		return boneArm, side
	case has("thigh", "leg", "knee", "calf", "shin", "foot", "toe", "ankle"):
		return boneLeg, side
	}
	return boneUnknown, side
}

// mapAvatarSkeleton maps every glTF node to one of the 16 rig joints and reports whether VRM humanoid data drove the mapping.
//
// Body regions come from VRM humanBones first, then bone-name heuristics. Paired limbs pick their side from the bone's world X relative to the model center: the rig's *L joints sit at -X, so binding by position keeps every vertex on a pivot on its own side whatever facing convention the model uses; the name's side is only a tiebreak for bones on the center line. Nodes with no region inherit their nearest mapped ancestor's joint, and roots fall back to the hips.
func mapAvatarSkeleton(doc *gltf.Document, centerX, sideEps float32) ([]uint16, bool) {
	human, _ := vrmHumanoidNodes(doc)
	joint := make([]int, len(doc.Nodes))
	for i := range joint {
		joint[i] = -1
	}
	sideOf := func(ni, nameSide int) int {
		x := doc.Nodes[ni].WorldMatrix[12] - centerX
		switch {
		case x < -sideEps:
			return -1
		case x > sideEps:
			return 1
		}
		return nameSide
	}
	var resolve func(ni, depth int) int
	resolve = func(ni, depth int) int {
		if ni < 0 || ni >= len(doc.Nodes) || depth > 128 {
			return JointHips
		}
		if joint[ni] >= 0 {
			return joint[ni]
		}
		kind, nameSide := classifyBoneName(doc.Nodes[ni].Name)
		if k, ok := human[ni]; ok {
			kind = k
		}
		parent := doc.Nodes[ni].Parent
		j := -1
		switch kind {
		case boneHips:
			j = JointHips
		case boneSpine:
			j = JointSpine
		case boneChest:
			j = JointChest
		case boneNeck:
			j = JointNeck
		case boneHead:
			j = JointHead
		case boneWeapon:
			j = JointWeapon
		case boneArm, boneLeg:
			if s := sideOf(ni, nameSide); s != 0 {
				switch {
				case kind == boneArm && s < 0:
					j = JointArmL
				case kind == boneArm:
					j = JointArmR
				case s < 0:
					j = JointLegL
				default:
					j = JointLegR
				}
			}
		case boneHair:
			up := resolve(parent, depth+1)
			switch {
			case up == JointHairL1 || up == JointHairL2:
				j = JointHairL2
			case up == JointHairR1 || up == JointHairR2:
				j = JointHairR2
			case sideOf(ni, nameSide) < 0:
				j = JointHairL1
			default:
				j = JointHairR1
			}
		case boneCape:
			if up := resolve(parent, depth+1); up == JointCape1 || up == JointCape2 {
				j = JointCape2
			} else {
				j = JointCape1
			}
		}
		if j < 0 {
			j = resolve(parent, depth+1)
		}
		joint[ni] = j
		return j
	}
	out := make([]uint16, len(doc.Nodes))
	for ni := range doc.Nodes {
		out[ni] = uint16(resolve(ni, 0))
	}
	return out, len(human) > 0
}
