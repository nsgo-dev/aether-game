package toonchar

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

func TestAvatarClipsKeepOriginalJoints(t *testing.T) {
	node := func(name string) gltf.Node {
		return gltf.Node{Name: name, Rotation: math3d.QuatIdentity(), Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}}
	}
	doc := &gltf.Document{Nodes: []gltf.Node{node("Hips"), node("Skirt1_0")}, Skins: []gltf.Skin{{Joints: []int{0, 1}}}}
	doc.Nodes[0].Children = []int{1}
	doc.Nodes[0].Translation.Y = 1
	doc.Nodes[1].Translation.X = .3
	if err := doc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	track := func(target int, v ...float32) gltf.AnimationChannel {
		return gltf.AnimationChannel{TargetNode: target, Path: gltf.PathTranslation, Times: []float32{0, .5, 1}, Values: v, Stride: 3, Interpolation: gltf.InterpolationLinear}
	}
	doc.Animations = []gltf.Animation{{Name: "run", Duration: 1, Channels: []gltf.AnimationChannel{
		track(0, 0, 1, 0, 0, 1.1, 2, 0, 1, 4),
		track(1, .3, 0, 0, .4, 0, 0, .3, 0, 0),
	}}}
	norm := math3d.Scale(math3d.Vec3{X: 2, Y: 2, Z: 2}).Mul(math3d.Translate(math3d.Vec3{X: -1, Y: -.5}))
	clips, indices := newAvatarClips(doc, []uint16{JointHips, JointHips}, norm)
	if clips == nil || indices[1] != 1 {
		t.Fatal("lost original skirt joint")
	}
	fallback := make([]math3d.Mat4, JointCount)
	for i := range fallback {
		fallback[i] = math3d.Mat4Identity()
	}
	var got []math3d.Mat4
	for range 30 {
		got = clips.Palette(fallback, AnimState{Speed: 6}, time.Second/60)
	}
	if len(got) != 2 || math.Abs(float64(got[0][14])) > 1e-5 || math.Abs(float64(got[0][13]-.2)) > 1e-5 || math.Abs(float64(got[1][12]-.2)) > 1e-5 {
		t.Fatalf("expected local bob and independent skirt without forward travel: %v", got)
	}
	got = clips.Palette(fallback, AnimState{Down: true}, time.Second/60)
	if got[1][12] <= 0 || got[1][12] >= .2 {
		t.Fatalf("missing crossfade: %v", got[1])
	}
	for range 20 {
		got = clips.Palette(fallback, AnimState{Down: true}, time.Second/60)
	}
	if got[1] != fallback[JointHips] {
		t.Fatal("missing clip did not return to procedural animation")
	}
	// A translated intermediate node and the server's jump height must not move the actor twice.
	doc.Nodes[0].Name = "Bone.010"
	doc.Extensions = map[string]json.RawMessage{"VRMC_vrm": json.RawMessage(`{"humanoid":{"humanBones":{"hips":{"node":0}}}}`)}
	doc.Nodes = append(doc.Nodes, node("Root"), node("Motion"))
	doc.Nodes[2].Children = []int{3}
	doc.Nodes[3].Children = []int{0}
	if err := doc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	doc.Animations = []gltf.Animation{{Name: "Jump", Duration: 1, Channels: []gltf.AnimationChannel{
		track(3, 0, 0, 0, 2, 0, 0, 4, 0, 0),
		track(0, 0, 1, 0, 0, 1.5, 0, 0, 1, 0),
		track(1, .3, 0, 0, .3, .2, 0, .3, 0, 0),
	}}}
	clips, _ = newAvatarClips(doc, []uint16{0, 0, 0, 0}, norm)
	got = clips.Palette(fallback, AnimState{Airborne: true}, time.Second/2)
	if math.Abs(float64(got[0][12])) > 1e-5 || math.Abs(float64(got[0][13])) > 1e-5 || math.Abs(float64(got[1][13]-.4)) > 1e-5 {
		t.Fatalf("duplicate jump displacement: %v", got)
	}
	doc.Skins[0].Joints = make([]int, render3d.MaxSkinJoints+1)
	if p, _ := newAvatarClips(doc, []uint16{0, 0}, norm); p != nil {
		t.Fatal("oversized palette accepted")
	}
}
