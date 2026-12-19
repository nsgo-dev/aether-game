package toonchar

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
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
		// Normalization doubles the source clip's four metres of travel.
		got = clips.Palette(fallback, AnimState{Speed: 8}, time.Second/60)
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
	doc.Animations = append(doc.Animations, gltf.Animation{Name: "idle", Duration: 1, Channels: []gltf.AnimationChannel{track(0, 0, 1, 0, 0, 1, 0, 0, 1, 0)}})
	clips, _ = newAvatarClips(doc, []uint16{0, 0, 0, 0}, norm)
	clips.Palette(fallback, AnimState{}, 0)
	for _, st := range []AnimState{{Airborne: true}, {}, {Airborne: true}} {
		got = clips.Palette(fallback, st, 75*time.Millisecond)
		if !got[0].ApproxEqual(math3d.Mat4Identity(), 1e-5) {
			t.Fatalf("jump transition moved the root: %v", got[0])
		}
	}
	doc.Skins[0].Joints = make([]int, render3d.MaxSkinJoints+1)
	if p, _ := newAvatarClips(doc, []uint16{0, 0}, norm); p != nil {
		t.Fatal("oversized palette accepted")
	}
}

func TestAvatarMorphUpdate(t *testing.T) {
	prim := gltf.Primitive{Positions: make([]math3d.Vec3, 3), Joints0: make([][4]uint16, 3), Targets: []gltf.MorphTarget{{Positions: []math3d.Vec3{{}, {X: 1}, {}}, Normals: []math3d.Vec3{{}, {X: 1}, {}}}}}
	doc := &gltf.Document{Nodes: []gltf.Node{{Name: "Hips", Mesh: 0, Weights: []float32{.25}, WorldMatrix: math3d.Mat4Identity()}}, Meshes: []gltf.Mesh{{Primitives: []gltf.Primitive{prim}}}, Skins: []gltf.Skin{{Joints: []int{0}}}}
	doc.Animations = []gltf.Animation{{Name: "idle", Duration: 1, Channels: []gltf.AnimationChannel{
		{TargetNode: 0, Path: gltf.PathTranslation, Times: []float32{0, 1}, Values: []float32{0, 0, 0, 0, 0, 0}, Stride: 3, Interpolation: gltf.InterpolationLinear},
		{TargetNode: 0, Path: gltf.PathWeights, Times: []float32{0, 1}, Values: []float32{0, 1}, Stride: 1, Interpolation: gltf.InterpolationLinear},
	}}}
	p, _ := newAvatarClips(doc, []uint16{0}, math3d.Mat4Identity())
	if p == nil {
		t.Fatal("missing clip")
	}
	mesh := render3d.SkinnedMesh{Positions: prim.Positions, Normals: []math3d.Vec3{{}, {Y: 1}, {}}, UVs: make([]math3d.Vec2, 3), Weights: []math3d.Vec4{{X: 1}, {X: 1}, {X: 1}}, Joints: prim.Joints0, JointCount: 1}
	bind := math3d.Translate(math3d.Vec3{X: 10}).Mul(math3d.Scale(math3d.Vec3{X: 2, Y: 2, Z: 2}))
	p.morphs.bind(doc, 0, prim, 0, []math3d.Mat4{bind}, mesh.Weights)
	p.morphs.init(mesh, 3)
	sample := func(state AnimState, dt time.Duration, want float32) {
		t.Helper()
		p.Palette([]math3d.Mat4{math3d.Mat4Identity()}, state, dt)
		offset, data := p.MorphUpdate()
		if offset != render3d.SkinnedVertexStride || len(data) != render3d.SkinnedVertexStride {
			t.Fatalf("offset %d, size %d", offset, len(data))
		}
		if got := math.Float32frombits(binary.LittleEndian.Uint32(data[render3d.SkinnedPositionOffset:])); math.Abs(float64(got-want)) > 1e-5 {
			t.Fatalf("packed x %g, want %g", got, want)
		}
		if _, again := p.MorphUpdate(); len(again) > 0 {
			t.Fatal("stale upload")
		}
	}
	sample(AnimState{}, 500*time.Millisecond, 3)
	sample(AnimState{Down: true}, 75*time.Millisecond, 2.25)
	sample(AnimState{Down: true}, 75*time.Millisecond, 1.5)
	p.Palette([]math3d.Mat4{math3d.Mat4Identity()}, AnimState{Down: true}, time.Second)
	if _, data := p.MorphUpdate(); len(data) > 0 || doc.Nodes[0].Weights[0] != .25 || mesh.Positions[1].X != 0 {
		t.Fatal("changed rest shape or uploaded an unchanged frame")
	}
}

func TestAvatarStrideClock(t *testing.T) {
	hips := gltf.Node{Name: "Hips", Rotation: math3d.QuatIdentity(), Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}, WorldMatrix: math3d.Mat4Identity()}
	motion := func(name string, duration, distance float32) gltf.Animation {
		return gltf.Animation{Name: name, Duration: duration, Channels: []gltf.AnimationChannel{{TargetNode: 0, Path: gltf.PathTranslation, Times: []float32{0, duration}, Values: []float32{0, 0, 0, distance, 0, 0}, Stride: 3, Interpolation: gltf.InterpolationLinear}}}
	}
	doc := &gltf.Document{Nodes: []gltf.Node{hips}, Skins: []gltf.Skin{{Joints: []int{0}}}, Animations: []gltf.Animation{motion("walk", 1, 1), motion("run", .5, 1.5), motion("idle", 1, .001), motion("swim", 1, 2)}}
	p, _ := newAvatarClips(doc, []uint16{0}, math3d.Scale(math3d.Vec3{X: 2, Y: 2, Z: 2}))
	fallback := []math3d.Mat4{math3d.Mat4Identity()}
	check := func(st AnimState, dt time.Duration, name string, phase float32) {
		t.Helper()
		got := p.Palette(fallback, st, dt)
		if p.active != p.clips[name] || math.Abs(float64(p.elapsed/p.active.Duration-phase)) > 1e-5 {
			t.Fatalf("got %v at %g seconds, want %s phase %g", p.active, p.elapsed, name, phase)
		}
		if math.Abs(float64(got[0][12])) > 1e-5 {
			t.Fatal("root motion applied twice")
		}
	}
	check(AnimState{Speed: 1.08, BodyScale: 1.08}, 500*time.Millisecond, "walk", .25)
	check(AnimState{Speed: 6}, 125*time.Millisecond, "run", .5)
	check(AnimState{Speed: 3.95}, 0, "run", .5)
	check(AnimState{Speed: 2}, 250*time.Millisecond, "walk", .75)
	check(AnimState{Speed: 2}, 250*time.Millisecond, "walk", 0)
	check(AnimState{Swimming: true, Speed: 6}, 250*time.Millisecond, "swim", .25)
	check(AnimState{}, 500*time.Millisecond, "idle", .5)
	for _, fps := range []int{20, 60, 120} {
		p, _ = newAvatarClips(doc, []uint16{0}, math3d.Mat4Identity())
		for i := 1; i <= fps; i++ {
			check(AnimState{Speed: .75}, time.Second/time.Duration(fps), "walk", .75*float32(i)/float32(fps))
		}
	}
	doc.Animations[0] = motion("walk", 1, .001)
	p, _ = newAvatarClips(doc, []uint16{0}, math3d.Mat4Identity())
	check(AnimState{Speed: 2}, 250*time.Millisecond, "walk", .25)
}

func TestAvatarInPlaceClock(t *testing.T) {
	for _, scenario := range []string{"walk", "vrm", "opposite", "stamp", "together", "ambiguous", "seam", "missing"} {
		t.Run(scenario, func(t *testing.T) {
			node := gltf.Node{Name: "Hips", Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}, Rotation: math3d.QuatIdentity(), WorldMatrix: math3d.Mat4Identity()}
			doc := &gltf.Document{Nodes: []gltf.Node{node, node, node}, Skins: []gltf.Skin{{Joints: []int{0, 1, 2}}}}
			doc.Nodes[1].Name = "foot_l"
			doc.Nodes[2].Name = "mixamorig:RightFoot"
			switch scenario {
			case "vrm":
				doc.Nodes[1].Name, doc.Nodes[2].Name = "a", "b"
				doc.Extensions = map[string]json.RawMessage{"VRMC_vrm": json.RawMessage(`{"humanoid":{"humanBones":{"leftFoot":{"node":1},"rightFoot":{"node":2}}}}`)}
			case "ambiguous":
				doc.Nodes = append(doc.Nodes, doc.Nodes[1])
				doc.Skins[0].Joints = append(doc.Skins[0].Joints, 3)
			case "missing":
				doc.Nodes[1].Name = "LeftToe"
			}
			clip := gltf.Animation{Name: "walk", Duration: 1}
			for i := 0; i < 2; i++ {
				ch := gltf.AnimationChannel{TargetNode: i + 1, Path: gltf.PathTranslation, Times: []float32{0, .25, .5, .75, 1}, Stride: 3, Interpolation: gltf.InterpolationLinear}
				for k := 0; k <= 4; k++ {
					phase := k % 4
					if i == 1 && scenario != "together" {
						phase = (phase + 2) % 4
					}
					z := [4]float32{.25, 0, -.25, 0}[phase]
					if scenario == "opposite" && i == 1 {
						z = -z
					}
					if scenario == "stamp" {
						z = 0
					}
					if scenario == "seam" && k == 4 {
						z += .1
					}
					y := float32(0)
					if phase == 3 {
						y = .1
					}
					ch.Values = append(ch.Values, 0, y, z)
				}
				clip.Channels = append(clip.Channels, ch)
			}
			doc.Animations = []gltf.Animation{clip}
			p, _ := newAvatarClips(doc, make([]uint16, len(doc.Nodes)), math3d.Scale(math3d.Vec3{X: 2, Y: 2, Z: 2}))
			got := p.Palette([]math3d.Mat4{math3d.Mat4Identity()}, AnimState{Speed: 1.1, BodyScale: 1.1}, 500*time.Millisecond)
			want := .5
			if scenario == "walk" || scenario == "vrm" {
				want = .25
			}
			if math.Abs(float64(p.elapsed)-want) > 1e-5 || got[0][14] != 0 || p.travel.Len() != 0 {
				t.Fatalf("elapsed %v, want %v, root %v travel %v", p.elapsed, want, got[0], p.travel)
			}
		})
	}
}

func TestAvatarTerrainPalette(t *testing.T) {
	doc := &gltf.Document{Skins: []gltf.Skin{{Joints: []int{0, 5, 2, 3, 4, 1, 6, 7, 8}}}}
	add := func(name string, x, y, z float32, children ...int) {
		doc.Nodes = append(doc.Nodes, gltf.Node{Name: name, Children: children, Translation: math3d.Vec3{X: x, Y: y, Z: z}, Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}, Rotation: math3d.QuatIdentity()})
	}
	add("pelvis", 0, 1, 0, 1, 5)
	for i, s := range []string{"_l", "_r"} {
		add("thigh"+s, float32(2*i-1)*.12, -.06, 0, 2+i*4)
		add("shin"+s, 0, -.43, .035, 3+i*4)
		add("foot"+s, 0, -.43, -.035, 4+i*4)
		add("toe"+s, 0, -.04, .12)
	}
	doc.Nodes[3].Rotation = stanceAxisQ(0, .7, 0)
	if err := doc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	doc.Animations = []gltf.Animation{{Name: "idle", Duration: 1, Channels: []gltf.AnimationChannel{{TargetNode: 0, Path: gltf.PathTranslation, Times: []float32{0, 1}, Values: []float32{0, 1, 0, 0, 1, 0}, Stride: 3, Interpolation: gltf.InterpolationLinear}}}}
	makePlayer := func() *AvatarClips {
		p, _ := newAvatarClips(doc, make([]uint16, len(doc.Nodes)), math3d.Mat4Identity())
		return p
	}
	const scale float32 = 1.17
	root := math3d.Translate(math3d.Vec3{X: 20, Y: 3, Z: 40}).Mul(math3d.RotateY(1.2)).Mul(math3d.Scale(math3d.Vec3{X: scale, Y: scale, Z: scale}))
	height := func(x, z float32) float32 { return 3 + .29*(x-20) - .17*(z-40) }
	base := []math3d.Mat4{math3d.Mat4Identity()}
	walk := doc.Animations[0]
	walk.Name = "walk"
	doc.Animations = append(doc.Animations, walk)
	walker := makePlayer()
	palette := walker.TerrainPalette(base, AnimState{Speed: 1, OnTerrain: true}, time.Second/60, root, height)
	want := root.Mul(palette[3]).Mul(doc.Nodes[3].WorldMatrix).TransformPoint(math3d.Vec3{})
	if foot, ok := walker.FootstepPosition(); !ok || foot.Sub(want).Len() > .0001 {
		t.Fatalf("footstep at %v, want %v", foot, want)
	}
	walker.TerrainPalette(base, AnimState{Speed: 1, OnTerrain: true}, time.Second/60, root, height)
	if _, ok := walker.FootstepPosition(); ok {
		t.Fatal("stale ankle location")
	}
	for _, fps := range []int{30, 60, 120} {
		p := makePlayer()
		var out []math3d.Mat4
		for range fps {
			out = p.TerrainPalette(base, AnimState{OnTerrain: true}, time.Second/time.Duration(fps), root, height)
		}
		for i, ankle := range []int{3, 7} {
			point := func(index int) math3d.Vec3 {
				return root.Mul(out[index]).Mul(doc.Nodes[index].WorldMatrix).TransformPoint(math3d.Vec3{})
			}
			foot := point(ankle)
			if diff := foot.Y - height(foot.X, foot.Z) - .08*scale; math.Abs(float64(diff)) > .002 {
				t.Fatalf("ankle %d at %d fps missed by %.5f", i, fps, diff)
			}
			if math.Abs(float64(point(ankle+1).Sub(foot).Len()/scale)-math.Hypot(.12, .04)) > 1e-5 {
				t.Fatal("detached toe")
			}
			if math.Abs(float64(point(ankle-1).Sub(foot).Len()/scale)-math.Hypot(.43, .035)) > 1e-5 {
				t.Fatal("stretched lower leg")
			}
			if math.Abs(float64(p.palette[ankle][13])) > 1e-5 {
				t.Fatal("modified source pose")
			}
		}
		for _, st := range []AnimState{{}, {OnTerrain: true, Airborne: true}, {OnTerrain: true, Swimming: true}, {OnTerrain: true, Flying: true}, {OnTerrain: true, Down: true}, {OnTerrain: true, MountPose: MountPoseStraddle}} {
			p.TerrainPalette(base, st, 0, root, func(x, z float32) float32 { t.Fatal("sampled excluded pose"); return 0 })
			if p.terrain.solver != (footSolver{}) {
				t.Fatal("retained planted contact")
			}
		}
	}
	// Cross a step in rig space with a yawed, scaled root and shuffled skin indices.
	for _, fps := range []int{30, 60, 120} {
		p := makePlayer()
		inv, ok := root.Inverse()
		if !ok {
			t.Fatal("singular test root")
		}
		step := func(x, z float32) float32 {
			if inv.TransformPoint(math3d.Vec3{X: x, Z: z}).Z > .045 {
				return 3 + .09*scale
			}
			return 3
		}
		var out []math3d.Mat4
		for range fps {
			out = p.TerrainPalette(base, AnimState{OnTerrain: true}, time.Second/time.Duration(fps), root, step)
		}
		for _, index := range []int{3, 7} {
			ankle := doc.Nodes[index].WorldMatrix.TransformPoint(math3d.Vec3{})
			sole := root.Mul(out[index]).TransformPoint(ankle.Add(math3d.Vec3{Y: -.08, Z: .065}))
			if gap := sole.Y - step(sole.X, sole.Z); gap < -.002 || gap > .002 {
				t.Fatalf("%d Hz foot %d ball clearance %.5f", fps, index, gap)
			}
		}
		flat := func(float32, float32) float32 { return 3 }
		before := out[3][13]
		out = p.TerrainPalette(base, AnimState{OnTerrain: true}, time.Second/time.Duration(fps), root, flat)
		if out[3][13] <= .001 || out[3][13] >= before {
			t.Fatalf("abrupt support release: %g to %g", before, out[3][13])
		}
		for range fps {
			out = p.TerrainPalette(base, AnimState{OnTerrain: true}, time.Second/time.Duration(fps), root, flat)
		}
		if math.Abs(float64(out[3][13])) > .002 {
			t.Fatal("retained support on flat ground")
		}
	}
	doc.Nodes[3].Parent = 0
	if makePlayer().terrain != nil {
		t.Fatal("accepted broken chain")
	}
}

func TestAvatarFootstepClock(t *testing.T) {
	doc := &gltf.Document{
		Nodes: []gltf.Node{{Name: "Hips", Rotation: math3d.QuatIdentity(), Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}}},
		Skins: []gltf.Skin{{Joints: []int{0}}},
		Animations: []gltf.Animation{{Name: "walk", Duration: 1, Extras: json.RawMessage(`{"events":[{"time":0,"name":"footstep","payload":"right"},{"time":0.25,"name":"footstep","payload":"left"},{"time":0.5,"name":"other"}]}`),
			Channels: []gltf.AnimationChannel{{TargetNode: 0, Path: gltf.PathTranslation, Times: []float32{0, 1}, Values: []float32{0, 1, 0, 0, 1, 1}, Stride: 3, Interpolation: gltf.InterpolationLinear}}}},
	}
	if err := doc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	p, _ := newAvatarClips(doc, []uint16{0}, math3d.Mat4Identity())
	for i, want := range []string{"right", "left", "", "", "", "", "", "", "right", "left"} {
		p.Palette([]math3d.Mat4{math3d.Mat4Identity()}, AnimState{Speed: 2}, time.Second/16)
		if got, ok := p.Footstep(); !ok || got != want {
			t.Fatalf("frame %d strike %q, want %q", i, got, want)
		}
	}
	p.Palette([]math3d.Mat4{math3d.Mat4Identity()}, AnimState{}, time.Second/16)
	if got, ok := p.Footstep(); ok || got != "" {
		t.Fatal("idle repeated the last footstep")
	}
}

func TestAvatarClipPivotDuringInterrupt(t *testing.T) {
	unit := math3d.Vec3{X: 1, Y: 1, Z: 1}
	doc := &gltf.Document{Nodes: []gltf.Node{
		{Name: "Hips", Rotation: math3d.QuatIdentity(), Scale: unit, Children: []int{1}},
		{Name: "Pivot", Translation: math3d.Vec3{X: 1}, Rotation: math3d.QuatIdentity(), Scale: unit, Children: []int{2}},
		{Name: "Hand", Translation: math3d.Vec3{X: 1}, Rotation: math3d.QuatIdentity(), Scale: unit},
	}, Skins: []gltf.Skin{{Joints: []int{2, 0, 1}}}}
	if err := doc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"idle", "run", "cast"} {
		q := math3d.QuatFromAxisAngle(math3d.Vec3{Z: 1}, []float32{0, 2, -1}[i])
		doc.Animations = append(doc.Animations, gltf.Animation{Name: name, Duration: 1, Channels: []gltf.AnimationChannel{
			{TargetNode: 1, Path: gltf.PathRotation, Times: []float32{0, 1}, Values: []float32{q.X, q.Y, q.Z, q.W, q.X, q.Y, q.Z, q.W}, Stride: 4, Interpolation: gltf.InterpolationLinear},
		}})
	}
	normalize := math3d.Translate(math3d.Vec3{X: 2, Y: 1}).Mul(math3d.Scale(math3d.Vec3{X: 2, Y: 2, Z: 2}))
	p, _ := newAvatarClips(doc, make([]uint16, 3), normalize)
	fallback := []math3d.Mat4{math3d.Mat4Identity()}
	p.Palette(fallback, AnimState{}, 0)
	check := func(st AnimState, dt time.Duration, angle float64) {
		t.Helper()
		m := p.Palette(fallback, st, dt)
		center := math3d.Vec3{X: 4, Y: 1}
		if got := m[2].TransformPoint(center); !got.ApproxEqual(center, 1e-4) {
			t.Fatalf("pivot drifted to %v from %v", got, center)
		}
		want := center.Add(math3d.Vec3{X: 2 * float32(math.Cos(angle)), Y: 2 * float32(math.Sin(angle))})
		if got := m[0].TransformPoint(math3d.Vec3{X: 6, Y: 1}); !got.ApproxEqual(want, 1e-4) {
			t.Fatalf("hand at %v, want %v", got, want)
		}
	}
	check(AnimState{Speed: 6}, 75*time.Millisecond, 1)
	check(AnimState{Casting: true}, 0, 1)
	check(AnimState{Casting: true}, 75*time.Millisecond, 0)
	check(AnimState{Casting: true}, 75*time.Millisecond, -1)
	// An interrupted procedural transition must continue from the displayed palette.
	for _, st := range []AnimState{{Down: true}, {Speed: 6}, {Casting: true}} {
		last := p.palette[0]
		if next := p.Palette(fallback, st, 0)[0]; !next.ApproxEqual(last, 1e-4) {
			t.Fatalf("interrupted fallback snapped from %v to %v", last, next)
		}
		p.Palette(fallback, st, 50*time.Millisecond)
	}
}
