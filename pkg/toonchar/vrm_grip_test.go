package toonchar_test

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// Check the actual mesh around the handle, independently of the socket constants. A straight hand next to the prop fails the wrap check.
func TestVRMWardrobeGrip(t *testing.T) {
	base := loadTestVRM(t)
	lib := loadTestMocap(t)
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile("../../apps/client/" + path + ".glb")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	hands := map[string]render3d.SkinnedMesh{}
	for _, part := range base.Parts {
		if part.Role == toonchar.VRMPartSkin {
			if posed, ok := base.RightGripMesh(part.Mesh); ok {
				hands["embedded"] = posed
			}
		}
	}
	if _, ok := hands["embedded"]; !ok {
		t.Fatal("missing grip while wardrobe downloads")
	}
	for _, name := range []string{"royal", "tide", "starfall", "verdant", "sakura", "shino"} {
		parts, err := toonchar.LoadKilnOutfitGLB(read("resources/zones/lobby/wardrobe/outfit_"+name), base)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			if p.Name != "outfit_body" {
				continue
			}
			original := slices.Clone(p.Mesh.Positions)
			posed, ok := base.RightGripMesh(p.Mesh)
			if !ok || !slices.Equal(original, p.Mesh.Positions) {
				t.Fatalf("%s: missing grip or mutated empty hand", name)
			}
			if err := posed.Validate(); err != nil {
				t.Fatal(err)
			}
			// Split finger influences must curl together, without stretched spikes.
			for i, j := range posed.Indices {
				k := posed.Indices[i/3*3+(i+1)%3]
				if posed.Positions[j].Dist(posed.Positions[k]) > original[j].Dist(original[k])+.012 {
					t.Fatalf("%s: stretched edge %d-%d", name, j, k)
				}
			}
			hands[name] = posed
		}
		if _, ok := hands[name]; !ok {
			t.Fatalf("%s: missing body", name)
		}
	}
	for _, kind := range []string{"sword", "astral", "frost", "staff", "hammer", "bow", "dagger", "axe1h", "wand", "handbow"} {
		parts, err := toonchar.LoadKilnWeaponGLB(read("assets/models/wardrobe/weapon_"+kind), base, kind)
		if err != nil {
			t.Fatal(err)
		}
		var handle render3d.SkinnedMesh
		for _, part := range parts {
			switch part.Name {
			case "grip", "haft", "shaft", "riser_grip":
				handle = part.Mesh
			}
		}
		if len(handle.Positions) == 0 {
			t.Fatalf("%s: missing handle", kind)
		}
		anim := toonchar.NewVRMAnimator(base.Rig)
		anim.SetMocap(lib)
		for _, st := range []toonchar.AnimState{{}, {State: toonchar.CharRun, Speed: 6}, {State: toonchar.CharCast, Casting: true}} {
			st.Weapon = toonchar.WeaponStanceForKind(kind)
			var pose []math3d.Mat4
			for frame := range 12 {
				st.Time = float32(frame) / 30
				pose = anim.Update(time.Second/30, math3d.RotateY(st.Time), st)
			}
			checkGripPose(t, kind, st.State, anim, pose, handle, hands)
		}
	}
}

func checkGripPose(t *testing.T, kind string, state toonchar.CharAnimState, anim *toonchar.VRMAnimator, pose []math3d.Mat4, handle render3d.SkinnedMesh, hands map[string]render3d.SkinnedMesh) {
	t.Helper()
	// Measure in the animated wrist frame, including real vertex weights.
	inv, ok := anim.JointWorld(toonchar.VRMRightHand).Inverse()
	if !ok {
		t.Fatal("singular hand pose")
	}
	local := func(mesh render3d.SkinnedMesh, i int) math3d.Vec3 {
		var v math3d.Vec3
		w := mesh.Weights[i]
		for k, weight := range [4]float32{w.X, w.Y, w.Z, w.W} {
			if weight > 0 {
				v = v.Add(pose[mesh.Joints[i][k]].TransformPoint(mesh.Positions[i]).Scale(weight))
			}
		}
		return inv.TransformPoint(v)
	}
	// Each handle is symmetric about its long axis in wrist space.
	lo := local(handle, 0)
	hi := lo
	for i := range handle.Positions {
		v := local(handle, i)
		lo = math3d.Vec3{X: min(lo.X, v.X), Y: min(lo.Y, v.Y), Z: min(lo.Z, v.Z)}
		hi = math3d.Vec3{X: max(hi.X, v.X), Y: max(hi.Y, v.Y), Z: max(hi.Z, v.Z)}
	}
	if lo.Z > -.04 || hi.Z < .04 || hi.X-lo.X > .04 || hi.Y-lo.Y > .04 {
		t.Fatalf("%s %s: handle does not cross palm: %v..%v", kind, state, lo, hi)
	}
	center := lo.Add(hi).Scale(.5)
	for name, mesh := range hands {
		// Sample all four quadrants within 19 mm of the axis, over the central 6 cm of the grip.
		var wrapped [4]bool
		for i, j := range mesh.Joints {
			if !slices.Contains(j[:], uint16(toonchar.VRMRightHand)) {
				continue
			}
			p := local(mesh, i)
			dx, dy := p.X-center.X, p.Y-center.Y
			if p.Z < -.03 || p.Z > .03 || dx*dx+dy*dy > .019*.019 {
				continue
			}
			quadrant := 0
			if dx < 0 {
				quadrant++
			}
			if dy < 0 {
				quadrant += 2
			}
			wrapped[quadrant] = true
		}
		if slices.Contains(wrapped[:], false) {
			t.Fatalf("%s %s %s: fingers do not surround handle %v", kind, name, state, wrapped)
		}
	}
}
