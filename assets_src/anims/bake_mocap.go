//go:build ignore

// bake_mocap retargets CC0 studio humanoid motion-capture clips from Quaternius's
// Universal Animation Library (AnimationLibrary_Godot_Standard.gltf/.bin) onto
// Aether's 18-bone VRM 1.0 T-pose humanoid rig using exact world-space quaternion
// deltas relative to A_TPose, writing a compact binary clip bundle (vrm_mocap.bin).
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

type gltfFile struct {
	Nodes       []gNode       `json:"nodes"`
	Accessors   []gAccessor   `json:"accessors"`
	BufferViews []gBufferView `json:"bufferViews"`
	Animations  []gAnim       `json:"animations"`
}

type gNode struct {
	Name        string    `json:"name"`
	Children    []int     `json:"children"`
	Translation []float64 `json:"translation"`
	Rotation    []float64 `json:"rotation"`
}

type gAccessor struct {
	BufferView    int    `json:"bufferView"`
	ByteOffset    int    `json:"byteOffset"`
	ComponentType int    `json:"componentType"`
	Count         int    `json:"count"`
	Type          string `json:"type"`
}

type gBufferView struct {
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
	ByteStride int `json:"byteStride"`
}

type gAnim struct {
	Name     string     `json:"name"`
	Channels []gChannel `json:"channels"`
	Samplers []gSampler `json:"samplers"`
}

type gChannel struct {
	Sampler int `json:"sampler"`
	Target  struct {
		Node int    `json:"node"`
		Path string `json:"path"`
	} `json:"target"`
}

type gSampler struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

type vec3 [3]float64
type quat [4]float64 // x, y, z, w

func qIdent() quat { return quat{0, 0, 0, 1} }

func qNorm(q quat) quat {
	l := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	if l < 1e-12 {
		return qIdent()
	}
	return quat{q[0] / l, q[1] / l, q[2] / l, q[3] / l}
}

func qConj(q quat) quat { return quat{-q[0], -q[1], -q[2], q[3]} }

func qMul(a, b quat) quat {
	return quat{
		a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1],
		a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3],
		a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2],
	}
}

func qSlerp(a, b quat, t float64) quat {
	dot := a[0]*b[0] + a[1]*b[1] + a[2]*b[2] + a[3]*b[3]
	if dot < 0 {
		dot = -dot
		b = quat{-b[0], -b[1], -b[2], -b[3]}
	}
	if dot > 0.9995 {
		return qNorm(quat{
			a[0] + t*(b[0]-a[0]),
			a[1] + t*(b[1]-a[1]),
			a[2] + t*(b[2]-a[2]),
			a[3] + t*(b[3]-a[3]),
		})
	}
	theta := math.Acos(dot)
	sinT := math.Sin(theta)
	w0 := math.Sin((1-t)*theta) / sinT
	w1 := math.Sin(t*theta) / sinT
	return qNorm(quat{
		w0*a[0] + w1*b[0],
		w0*a[1] + w1*b[1],
		w0*a[2] + w1*b[2],
		w0*a[3] + w1*b[3],
	})
}

func qRot(q quat, v vec3) vec3 {
	tx := 2 * (q[1]*v[2] - q[2]*v[1])
	ty := 2 * (q[2]*v[0] - q[0]*v[2])
	tz := 2 * (q[0]*v[1] - q[1]*v[0])
	return vec3{
		v[0] + q[3]*tx + q[1]*tz - q[2]*ty,
		v[1] + q[3]*ty + q[2]*tx - q[0]*tz,
		v[2] + q[3]*tz + q[0]*ty - q[1]*tx,
	}
}

// 18 canonical VRM bone mapping from Rigify DEF-* skeleton + parent indices in VRM 18-bone rig.
type vrmMap struct {
	srcBone string
	parent  int
}

var vrmBoneMap = [18]vrmMap{
	{"DEF-hips", -1},       // 0 VRMHips
	{"DEF-spine.001", 0},   // 1 VRMSpine
	{"DEF-spine.002", 1},   // 2 VRMChest
	{"DEF-spine.003", 2},   // 3 VRMUpperChest
	{"DEF-neck", 3},        // 4 VRMNeck
	{"DEF-head", 4},        // 5 VRMHead
	{"DEF-upper_arm.L", 3}, // 6 VRMLeftUpperArm
	{"DEF-forearm.L", 6},   // 7 VRMLeftLowerArm
	{"DEF-hand.L", 7},      // 8 VRMLeftHand
	{"DEF-upper_arm.R", 3}, // 9 VRMRightUpperArm
	{"DEF-forearm.R", 9},   // 10 VRMRightLowerArm
	{"DEF-hand.R", 10},     // 11 VRMRightHand
	{"DEF-thigh.L", 0},     // 12 VRMLeftUpperLeg
	{"DEF-shin.L", 12},     // 13 VRMLeftLowerLeg
	{"DEF-foot.L", 13},     // 14 VRMLeftFoot
	{"DEF-thigh.R", 0},     // 15 VRMRightUpperLeg
	{"DEF-shin.R", 15},     // 16 VRMRightLowerLeg
	{"DEF-foot.R", 16},     // 17 VRMRightFoot
}

type clipSpec struct {
	outName string
	srcName string
	loop    bool
}

var wantClips = []clipSpec{
	{"idle", "Idle_Loop", true},
	{"walk", "Walk_Loop", true},
	{"jog", "Jog_Fwd_Loop", true},
	{"sprint", "Sprint_Loop", true},
	{"jump", "Jump_Loop", true},
	{"cast", "Spell_Simple_Shoot", false},
	{"attack", "Sword_Attack", false},
	{"death", "Death01", false},
	{"takeoff", "Jump_Start", false},
	{"land", "Jump_Land", false},
	{"tread", "Swim_Idle_Loop", true},
	{"swim", "Swim_Fwd_Loop", true},
}

// Layer the character's poses over the retargeted take without moving the root or changing foot contacts. Angles are local radians. Periodic curves join at the loop seam, while one-shot envelopes have zero slope at both ends.
func stylePose(clip string, phase float64, pose *[18]quat) {
	turn := func(bone, axis int, angle float64) {
		q := quat{0, 0, 0, math.Cos(angle / 2)}
		q[axis] = math.Sin(angle / 2)
		pose[bone] = qNorm(qMul(pose[bone], q))
	}
	t := phase * 2 * math.Pi
	breath := .5 - .5*math.Cos(t)
	switch clip {
	case "idle":
		turn(2, 0, -.045*breath)
		turn(5, 1, .105*math.Sin(t))
		turn(5, 2, .049*math.Sin(t-.5))
		turn(6, 2, .055+.025*breath)
		turn(9, 2, -.055-.025*breath)
	case "walk", "jog", "sprint":
		lean, swing := .022, .056
		if clip == "jog" {
			lean, swing = .058, .085
		}
		if clip == "sprint" {
			lean, swing = .102, .118
		}
		turn(1, 0, lean)
		turn(3, 1, swing*math.Sin(t))
		turn(5, 0, -lean*.8)
		turn(5, 1, -swing*.7*math.Sin(t))
		turn(7, 0, -swing*(1+.42*math.Sin(t-.37)))
		turn(10, 0, -swing*(1-.42*math.Sin(t-.37)))
	case "jump":
		turn(6, 2, .14+.06*breath)
		turn(9, 2, -.14-.06*breath)
		turn(3, 0, -.057*breath)
	case "cast":
		turn(2, 0, -.106*math.Sin(t)*breath)
		turn(6, 2, .26*breath)
		turn(8, 1, -.37*breath)
		turn(5, 0, -.085*breath)
	case "attack":
		turn(3, 1, .136*math.Sin(t)*breath)
		turn(5, 1, -.092*math.Sin(t)*breath)
	case "death":
		turn(5, 2, .134*breath)
		turn(2, 0, .058*breath)
	}
}

func main() {
	inGLTF := flag.String("in", "", "path to ual.gltf (with ual.bin alongside)")
	outBin := flag.String("out", "", "output binary mocap bundle path")
	fps := flag.Float64("fps", 30.0, "sample rate in fps")
	flag.Parse()
	if *inGLTF == "" || *outBin == "" {
		fmt.Fprintln(os.Stderr, "usage: bake_mocap -in ual.gltf -out vrm_mocap.bin")
		os.Exit(1)
	}

	rawJSON, err := os.ReadFile(*inGLTF)
	if err != nil {
		panic(err)
	}
	var doc gltfFile
	if err := json.Unmarshal(rawJSON, &doc); err != nil {
		panic(err)
	}
	rawBin, err := os.ReadFile(filepath.Join(filepath.Dir(*inGLTF), "ual.bin"))
	if err != nil {
		panic(err)
	}

	parent := make([]int, len(doc.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	nameToIdx := map[string]int{}
	for pi, n := range doc.Nodes {
		nameToIdx[n.Name] = pi
		for _, ci := range n.Children {
			parent[ci] = pi
		}
	}

	readFloats := func(accIdx int) ([]float64, int) {
		acc := doc.Accessors[accIdx]
		bv := doc.BufferViews[acc.BufferView]
		k := map[string]int{"SCALAR": 1, "VEC3": 3, "VEC4": 4}[acc.Type]
		stride := bv.ByteStride
		if stride == 0 {
			stride = k * 4
		}
		off := bv.ByteOffset + acc.ByteOffset
		out := make([]float64, acc.Count*k)
		for i := 0; i < acc.Count; i++ {
			o := off + i*stride
			for j := 0; j < k; j++ {
				out[i*k+j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(rawBin[o+j*4:])))
			}
		}
		return out, k
	}

	// Pre-decode animations
	type decodedChannel struct {
		node int
		path string
		ts   []float64
		vs   []float64
		k    int
	}
	type decodedAnim struct {
		name     string
		duration float64
		channels []decodedChannel
	}
	anims := map[string]*decodedAnim{}
	for _, a := range doc.Animations {
		da := &decodedAnim{name: a.Name}
		for _, ch := range a.Channels {
			smp := a.Samplers[ch.Sampler]
			ts, _ := readFloats(smp.Input)
			vs, k := readFloats(smp.Output)
			if len(ts) > 0 && ts[len(ts)-1] > da.duration {
				da.duration = ts[len(ts)-1]
			}
			da.channels = append(da.channels, decodedChannel{
				node: ch.Target.Node,
				path: ch.Target.Path,
				ts:   ts,
				vs:   vs,
				k:    k,
			})
		}
		anims[a.Name] = da
	}

	evalAnim := func(da *decodedAnim, tSec float64) ([]vec3, []quat) {
		T := make([]vec3, len(doc.Nodes))
		R := make([]quat, len(doc.Nodes))
		for i, n := range doc.Nodes {
			if len(n.Translation) == 3 {
				T[i] = vec3{n.Translation[0], n.Translation[1], n.Translation[2]}
			}
			if len(n.Rotation) == 4 {
				R[i] = qNorm(quat{n.Rotation[0], n.Rotation[1], n.Rotation[2], n.Rotation[3]})
			} else {
				R[i] = qIdent()
			}
		}
		if da != nil {
			for _, ch := range da.channels {
				if len(ch.ts) == 0 {
					continue
				}
				// Find bracket [i0, i1]
				i0, i1 := 0, 0
				frac := 0.0
				if tSec <= ch.ts[0] {
					i0, i1 = 0, 0
				} else if tSec >= ch.ts[len(ch.ts)-1] {
					i0, i1 = len(ch.ts)-1, len(ch.ts)-1
				} else {
					for j := 0; j < len(ch.ts)-1; j++ {
						if tSec >= ch.ts[j] && tSec <= ch.ts[j+1] {
							i0, i1 = j, j+1
							dt := ch.ts[j+1] - ch.ts[j]
							if dt > 1e-8 {
								frac = (tSec - ch.ts[j]) / dt
							}
							break
						}
					}
				}
				if ch.path == "translation" && ch.k == 3 {
					a := vec3{ch.vs[i0*3], ch.vs[i0*3+1], ch.vs[i0*3+2]}
					b := vec3{ch.vs[i1*3], ch.vs[i1*3+1], ch.vs[i1*3+2]}
					T[ch.node] = vec3{
						a[0] + frac*(b[0]-a[0]),
						a[1] + frac*(b[1]-a[1]),
						a[2] + frac*(b[2]-a[2]),
					}
				} else if ch.path == "rotation" && ch.k == 4 {
					a := qNorm(quat{ch.vs[i0*4], ch.vs[i0*4+1], ch.vs[i0*4+2], ch.vs[i0*4+3]})
					b := qNorm(quat{ch.vs[i1*4], ch.vs[i1*4+1], ch.vs[i1*4+2], ch.vs[i1*4+3]})
					R[ch.node] = qSlerp(a, b, frac)
				}
			}
		}
		wPos := make([]vec3, len(doc.Nodes))
		wRot := make([]quat, len(doc.Nodes))
		done := make([]bool, len(doc.Nodes))
		var calc func(int)
		calc = func(i int) {
			if done[i] {
				return
			}
			p := parent[i]
			if p < 0 {
				wPos[i] = T[i]
				wRot[i] = R[i]
			} else {
				calc(p)
				rp := qRot(wRot[p], T[i])
				wPos[i] = vec3{wPos[p][0] + rp[0], wPos[p][1] + rp[1], wPos[p][2] + rp[2]}
				wRot[i] = qNorm(qMul(wRot[p], R[i]))
			}
			done[i] = true
		}
		for i := range doc.Nodes {
			calc(i)
		}
		return wPos, wRot
	}

	// Reference T-pose world rotations & hip height from A_TPose
	refAnim, ok := anims["A_TPose"]
	if !ok {
		panic("A_TPose animation missing")
	}
	refPos, refRot := evalAnim(refAnim, 0)
	hipsIdx := nameToIdx["DEF-hips"]
	refHipsPos := refPos[hipsIdx]
	hipsScale := 0.908 / math.Max(refHipsPos[1], 0.1) // Scale UAL hips delta to aeloria_hero.glb hip height

	// Binary format "VMOC" v1:
	// Header: magic[4]="VMOC", version uint32=1, clipCount uint32
	// Per clip:
	//   nameLen uint16, nameBytes, duration float32, fps float32, loop uint8, frameCount uint32
	//   Per frame:
	//     hipsDelta [3]float32 (x sway, y bounce, z=0)
	//     rotations [18][4]float32 (local quaternions x,y,z,w for VRMHips..VRMRightFoot)
	var out bytes.Buffer
	out.WriteString("VMOC")
	_ = binary.Write(&out, binary.LittleEndian, uint32(1))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(wantClips)))

	for _, spec := range wantClips {
		da, ok := anims[spec.srcName]
		if !ok {
			panic("missing clip: " + spec.srcName)
		}
		dur := da.duration
		frames := int(math.Round(dur**fps)) + 1
		if frames < 2 {
			frames = 2
		}
		_ = binary.Write(&out, binary.LittleEndian, uint16(len(spec.outName)))
		out.WriteString(spec.outName)
		_ = binary.Write(&out, binary.LittleEndian, float32(dur))
		_ = binary.Write(&out, binary.LittleEndian, float32(*fps))
		loopB := uint8(0)
		if spec.loop {
			loopB = 1
		}
		out.WriteByte(loopB)
		_ = binary.Write(&out, binary.LittleEndian, uint32(frames))

		for fi := 0; fi < frames; fi++ {
			t := float64(fi) / float64(frames-1) * dur
			wPos, wRot := evalAnim(da, t)

			// Compute world-space delta quaternion for each of the 18 VRM bones:
			// deltaWorld[b] = wRot[src(b)] * inv(refRot[src(b)])
			var deltaWorld [18]quat
			for b, bm := range vrmBoneMap {
				ni := nameToIdx[bm.srcBone]
				deltaWorld[b] = qNorm(qMul(wRot[ni], qConj(refRot[ni])))
			}
			// Convert to VRM local bone rotations (since VRM rest world rotations are Identity):
			// localRot[b] = inv(deltaWorld[parent(b)]) * deltaWorld[b]
			var localRot [18]quat
			for b, bm := range vrmBoneMap {
				if bm.parent < 0 {
					localRot[b] = deltaWorld[b]
				} else {
					localRot[b] = qNorm(qMul(qConj(deltaWorld[bm.parent]), deltaWorld[b]))
				}
			}

			stylePose(spec.outName, float64(fi)/float64(frames-1), &localRot)
			hp := wPos[hipsIdx]
			hDelta := [3]float32{
				float32((hp[0] - refHipsPos[0]) * hipsScale),
				float32((hp[1] - refHipsPos[1]) * hipsScale),
				0, // in-place locomotion (strip forward root motion Z)
			}
			// For death clip keep slight Z drop so defeat looks natural
			if spec.outName == "death" {
				hDelta[2] = float32((hp[2] - refHipsPos[2]) * hipsScale * 0.4)
			}
			_ = binary.Write(&out, binary.LittleEndian, hDelta)
			for b := 0; b < 18; b++ {
				q := [4]float32{float32(localRot[b][0]), float32(localRot[b][1]), float32(localRot[b][2]), float32(localRot[b][3])}
				_ = binary.Write(&out, binary.LittleEndian, q)
			}
		}
		fmt.Printf("baked %-8s (%-20s): dur=%.2fs frames=%d\n", spec.outName, spec.srcName, dur, frames)
	}

	if err := os.MkdirAll(filepath.Dir(*outBin), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(*outBin, out.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d KB)\n", *outBin, out.Len()/1024)
}
