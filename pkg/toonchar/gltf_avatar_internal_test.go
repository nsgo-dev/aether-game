package toonchar

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

func TestClassifyBoneNameAcrossNamingConventions(t *testing.T) {
	cases := []struct {
		name string
		kind avatarBoneKind
		side int
	}{
		{"mixamorig:Hips", boneHips, 0},
		{"mixamorig:Spine1", boneSpine, 0},
		{"mixamorig:Spine2", boneChest, 0},
		{"mixamorig:LeftForeArm", boneArm, -1},
		{"mixamorig:RightUpLeg", boneLeg, 1},
		{"J_Bip_C_UpperChest", boneChest, 0},
		{"J_Bip_L_UpperArm", boneArm, -1},
		{"J_Bip_R_Foot", boneLeg, 1},
		{"J_Sec_Hair1_03", boneHair, 0},
		{"Bip01 Pelvis", boneHips, 0},
		{"Bip01 L Clavicle", boneArm, -1},
		{"Bip01 R Thigh", boneLeg, 1},
		{"DEF-upper_arm.L", boneArm, -1},
		{"DEF-shin.R", boneLeg, 1},
		{"Armature", boneUnknown, 0},
		{"Skirt_Front", boneUnknown, 0},
	}
	for _, tc := range cases {
		kind, side := classifyBoneName(tc.name)
		if kind != tc.kind || side != tc.side {
			t.Errorf("%q: got (kind %d, side %d), want (kind %d, side %d)", tc.name, kind, side, tc.kind, tc.side)
		}
	}
}

// skeletonDoc builds a node hierarchy with world translations so mapAvatarSkeleton can be tested without encoding a GLB.
func skeletonDoc(nodes []struct {
	name   string
	parent int
	x      float32
}) *gltf.Document {
	doc := &gltf.Document{Nodes: make([]gltf.Node, len(nodes))}
	for i, n := range nodes {
		doc.Nodes[i] = gltf.Node{Name: n.name, Parent: n.parent, Mesh: -1, Skin: -1, WorldMatrix: math3d.Translate(math3d.Vec3{X: n.x})}
	}
	return doc
}

func TestMapAvatarSkeletonByNamesUsesWorldSideAndAncestors(t *testing.T) {
	doc := skeletonDoc([]struct {
		name   string
		parent int
		x      float32
	}{
		{"Armature", -1, 0},                  // 0
		{"mixamorig:Hips", 0, 0},             // 1
		{"mixamorig:Spine", 1, 0},            // 2
		{"mixamorig:Spine2", 2, 0},           // 3
		{"mixamorig:Neck", 3, 0},             // 4
		{"mixamorig:Head", 4, 0},             // 5
		{"mixamorig:LeftArm", 3, 0.2},        // 6: named left but at +X, where the rig's R arm pivots
		{"mixamorig:LeftHand", 6, 0.6},       // 7
		{"mixamorig:LeftHandIndex1", 7, 0.7}, // 8
		{"mixamorig:RightUpLeg", 1, -0.1},    // 9
		{"Hair_01", 5, 0.05},                 // 10
		{"Hair_02", 10, 0.06},                // 11
		{"Skirt_F", 1, 0},                    // 12: no region, inherits the hips
		{"Cape_Root", 3, 0},                  // 13
		{"cape_end", 13, 0},                  // 14
		{"Bip01 L UpperArm", 3, 0},           // 15: on the center line, the name decides
		{"Ribbon", 15, 0},                    // 16: inherits the arm
	})
	want := []uint16{
		JointHips, JointHips, JointSpine, JointChest, JointNeck, JointHead,
		JointArmR, JointArmR, JointArmR, JointLegL,
		JointHairR1, JointHairR2, JointHips, JointCape1, JointCape2, JointArmL, JointArmL,
	}
	got, fromVRM := mapAvatarSkeleton(doc, 0, 0.005)
	if fromVRM {
		t.Error("no VRM extension, but the mapping claims VRM humanoid data")
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("node %d %q: joint %d, want %d", i, doc.Nodes[i].Name, got[i], w)
		}
	}
}

func TestMapAvatarSkeletonPrefersVRMHumanBones(t *testing.T) {
	doc := skeletonDoc([]struct {
		name   string
		parent int
		x      float32
	}{
		{"Root", -1, 0},
		{"Bone", 0, 0},
		{"Bone.001", 1, -0.25},
		{"Bone.002", 1, 0.25},
		{"Bone.003", 1, 0},
	})
	ext, _ := json.Marshal(map[string]any{"humanoid": map[string]any{"humanBones": []map[string]any{
		{"bone": "hips", "node": 1},
		{"bone": "leftUpperArm", "node": 2},
		{"bone": "rightUpperLeg", "node": 3},
		{"bone": "head", "node": 4},
	}}})
	doc.Extensions = map[string]json.RawMessage{"VRM": ext}
	got, fromVRM := mapAvatarSkeleton(doc, 0, 0.005)
	if !fromVRM {
		t.Fatal("VRM 0.x humanBones were ignored")
	}
	want := []uint16{JointHips, JointHips, JointArmL, JointLegR, JointHead}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("node %d: joint %d, want %d", i, got[i], w)
		}
	}
}
