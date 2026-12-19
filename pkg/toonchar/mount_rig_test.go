package toonchar_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

func TestMountRigSkinningAndAnimationsMoveLimbsWingsAndLantern(t *testing.T) {
	anim := toonchar.NewMountAnimator()
	dt := time.Second / 30

	// 1. Armored Horse (ID 1): legs must swing vigorously when galloping.
	p0 := append([]math3d.Mat4(nil), anim.Update(1, 0, math3d.Mat4Identity(), 9.0, 0, false, 0.0)...)
	p1 := append([]math3d.Mat4(nil), anim.Update(1, dt, math3d.Mat4Identity(), 9.0, 0, false, 0.15)...)
	for range 8 {
		p1 = append([]math3d.Mat4(nil), anim.Update(1, dt, math3d.Mat4Identity(), 9.0, 0, false, 0.35)...)
	}
	if matDiff(p0[toonchar.MountBoneFLUp], p1[toonchar.MountBoneFLUp]) < 0.20 {
		t.Fatalf("expected horse front-left leg to animate during gallop")
	}
	if matDiff(p0[toonchar.MountBoneBLUp], p1[toonchar.MountBoneBLUp]) < 0.20 {
		t.Fatalf("expected horse hind-left leg to animate during gallop")
	}

	// 2. Frostmane Alpha Wolf (ID 2): legs and tail must animate dynamically.
	w0 := append([]math3d.Mat4(nil), anim.Update(2, 0, math3d.Mat4Identity(), 9.5, 0.8, false, 0.0)...)
	var w1 []math3d.Mat4
	for i := range 10 {
		w1 = append([]math3d.Mat4(nil), anim.Update(2, dt, math3d.Mat4Identity(), 9.5, -0.8, false, float32(i)*0.05)...)
	}
	if matDiff(w0[toonchar.MountBoneFLUp], w1[toonchar.MountBoneFLUp]) < 0.20 {
		t.Fatalf("expected wolf front leg to animate during sprint")
	}
	if matDiff(w0[toonchar.MountBoneTail], w1[toonchar.MountBoneTail]) < 0.10 {
		t.Fatalf("expected wolf tail to wag/stream during sprint and turn")
	}

	// 3. Starlight Broom (ID 3): hanging front lantern swings with acceleration & turns.
	b0 := append([]math3d.Mat4(nil), anim.Update(3, 0, math3d.Mat4Identity(), 0, 0, false, 0.0)...)
	b1 := append([]math3d.Mat4(nil), anim.Update(3, 0, math3d.Mat4Identity(), 10.0, 1.2, false, 0.4)...)
	if matDiff(b0[toonchar.BroomBoneLantern], b1[toonchar.BroomBoneLantern]) < 0.15 {
		t.Fatalf("expected broom front lantern to swing dynamically with speed and turn")
	}

	// 4. Astral Phoenix (ID 5): inner & outer wings beat continuously even while hovering at idle!
	ph0 := append([]math3d.Mat4(nil), anim.Update(5, 0, math3d.Mat4Identity(), 0, 0, false, 0.0)...)
	ph1 := append([]math3d.Mat4(nil), anim.Update(5, 0, math3d.Mat4Identity(), 0, 0, false, 0.25)...)
	if matDiff(ph0[toonchar.PhoenixBoneWingLIn], ph1[toonchar.PhoenixBoneWingLIn]) < 0.25 {
		t.Fatalf("expected phoenix inner wing to beat during hover")
	}
	if matDiff(ph0[toonchar.PhoenixBoneWingLOut], ph1[toonchar.PhoenixBoneWingLOut]) < 0.25 {
		t.Fatalf("expected phoenix outer wingtip to flex during hover")
	}

	// 5. Vertex skinning keeps saddle region on Body while binding legs/wings cleanly.
	pts := []math3d.Vec3{
		{X: 0.0, Y: 1.25, Z: -0.15}, // horse saddle -> 100% Body
		{X: 0.15, Y: 0.20, Z: 0.22}, // horse front-left hoof -> FLLow
		{X: 1.20, Y: 0.48, Z: 0.05}, // phoenix outer left wing -> WingLOut
	}
	hj, hw := toonchar.SkinMountVertices(1, pts[:2])
	if hj[0][0] != toonchar.MountBoneBody || hw[0].X < 0.99 {
		t.Fatalf("expected horse saddle vertex to remain bound to Body, got j=%v w=%v", hj[0], hw[0])
	}
	if hj[1][2] != toonchar.MountBoneFLLow || hw[1].Z < 0.90 {
		t.Fatalf("expected horse front-left hoof to bind to FLLow, got j=%v w=%v", hj[1], hw[1])
	}
	pj, pw := toonchar.SkinMountVertices(5, pts[2:3])
	if pj[0][2] != toonchar.PhoenixBoneWingLOut || pw[0].Z < 0.90 {
		t.Fatalf("expected phoenix outer wing vertex to bind to WingLOut, got j=%v w=%v", pj[0], pw[0])
	}
}
