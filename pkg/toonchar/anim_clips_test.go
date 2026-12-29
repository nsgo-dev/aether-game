package toonchar_test

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

func loadTestMocap(t *testing.T) *toonchar.VRMMocapLibrary {
	t.Helper()
	raw, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatalf("read vrm_mocap.bin: %v", err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMMocapBytes: %v", err)
	}
	return lib
}

func loadTestVRM(t *testing.T) *toonchar.VRMAvatar {
	t.Helper()
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatalf("read aeloria_hero.glb: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	return vrm
}

func quatAngle(a, b math3d.Quat) float64 {
	d := math.Abs(float64(a.Dot(b)))
	return 2 * math.Acos(math.Min(1, d))
}

// frameDistance is the summed rotation angle between two frames over the 18 humanoid bones, plus the hips offset distance.
func frameDistance(a, b toonchar.VRMMocapFrame) float64 {
	sum := float64(a.HipsDelta.Dist(b.HipsDelta))
	for i := range a.Rots {
		sum += quatAngle(a.Rots[i], b.Rots[i])
	}
	return sum
}

// Every player animation state resolves to a clip, every emote has its own clip, and the clips are well formed.
func TestCharacterAnimationSetHasAClipForEveryState(t *testing.T) {
	lib := loadTestMocap(t)
	seen := map[*toonchar.VRMMocapClip]string{}
	check := func(name string, c *toonchar.VRMMocapClip) {
		t.Helper()
		if c == nil {
			t.Fatalf("%s has no clip", name)
		}
		if len(c.Frames) < 2 || c.Duration <= 0 {
			t.Fatalf("%s clip %q is degenerate: %d frames, %.2fs", name, c.Name, len(c.Frames), c.Duration)
		}
		if other, ok := seen[c]; ok {
			t.Fatalf("%s and %s share clip %q", name, other, c.Name)
		}
		seen[c] = name
		for fi, fr := range c.Frames {
			for b, q := range fr.Rots {
				if l := q.Len(); math.IsNaN(float64(l)) || math.Abs(float64(l)-1) > 1e-3 {
					t.Fatalf("%s frame %d bone %d is not a unit quaternion: %v", name, fi, b, q)
				}
			}
		}
	}
	for s := toonchar.CharAnimState(0); s < toonchar.CharAnimStateCount; s++ {
		if s == toonchar.CharEmote {
			continue
		}
		check(s.String(), lib.ClipFor(s, ""))
	}
	if len(toonchar.EmoteNames) < 10 {
		t.Fatalf("only %d emotes", len(toonchar.EmoteNames))
	}
	for _, name := range toonchar.EmoteNames {
		check("emote "+name, lib.ClipFor(toonchar.CharEmote, name))
	}
	if lib.ClipFor(toonchar.CharEmote, "") != nil || lib.ClipFor(toonchar.CharEmote, "moonwalk") != nil {
		t.Fatal("an unknown emote must not resolve to a clip")
	}

	// The three combo swings are different motions, and every emote moves differently from every other.
	mid := func(c *toonchar.VRMMocapClip) toonchar.VRMMocapFrame { return c.SampleNorm(0.6) }
	combos := []*toonchar.VRMMocapClip{lib.ClipFor(toonchar.CharAttack1, ""), lib.ClipFor(toonchar.CharAttack2, ""), lib.ClipFor(toonchar.CharAttack3, "")}
	for i := range combos {
		for j := i + 1; j < len(combos); j++ {
			if d := frameDistance(mid(combos[i]), mid(combos[j])); d < 0.8 {
				t.Fatalf("combo swings %d and %d are too alike (%.2f rad)", i+1, j+1, d)
			}
		}
	}
	for i, a := range toonchar.EmoteNames {
		for _, b := range toonchar.EmoteNames[i+1:] {
			ca, cb := lib.ClipFor(toonchar.CharEmote, a), lib.ClipFor(toonchar.CharEmote, b)
			if d := frameDistance(ca.SampleNorm(0.9), cb.SampleNorm(0.9)) + frameDistance(ca.SampleNorm(0.4), cb.SampleNorm(0.4)); d < 0.6 {
				t.Fatalf("emotes %s and %s are too alike (%.2f rad)", a, b, d)
			}
		}
	}
}

// The VRM animator plays the clip of each state the snapshot selects: every action state moves the body away from what it would do without it.
func TestVRMAnimatorPlaysStateClips(t *testing.T) {
	vrm := loadTestVRM(t)
	lib := loadTestMocap(t)
	run := func(st toonchar.AnimState, sec float32) []math3d.Mat4 {
		a := toonchar.NewVRMAnimator(vrm.Rig)
		a.SetMocap(lib)
		var out []math3d.Mat4
		frames := int(sec * 60)
		for i := range frames {
			st.Time = float32(i) / 60
			st.StateTime = st.Time
			out = a.Update(time.Second/60, math3d.Mat4Identity(), st)
		}
		return append([]math3d.Mat4(nil), out...)
	}
	poseDiff := func(a, b []math3d.Mat4) float64 {
		var sum float64
		for i := range toonchar.VRMHairUpper {
			sum += matDiff(a[i], b[i])
		}
		return sum
	}
	idle := run(toonchar.AnimState{State: toonchar.CharIdle}, 0.3)
	jump := run(toonchar.AnimState{State: toonchar.CharJump, Airborne: true}, 0.5)
	cases := []struct {
		name string
		st   toonchar.AnimState
		sec  float32
		ref  []math3d.Mat4
	}{
		{"glide vs jump", toonchar.AnimState{State: toonchar.CharGlide, Airborne: true}, 0.5, jump},
		{"dash vs idle", toonchar.AnimState{State: toonchar.CharDash}, 0.25, idle},
		{"attack1 vs idle", toonchar.AnimState{State: toonchar.CharAttack1, Casting: true, Weapon: toonchar.WeaponStanceOneHand}, 0.3, idle},
		{"attack2 vs idle", toonchar.AnimState{State: toonchar.CharAttack2, Casting: true, Weapon: toonchar.WeaponStanceOneHand}, 0.3, idle},
		{"attack3 vs idle", toonchar.AnimState{State: toonchar.CharAttack3, Casting: true, Weapon: toonchar.WeaponStanceOneHand}, 0.42, idle},
		{"channel vs idle", toonchar.AnimState{State: toonchar.CharChannel, Casting: true}, 0.5, idle},
		{"hit vs idle", toonchar.AnimState{State: toonchar.CharHit}, 0.12, idle},
	}
	for _, c := range cases {
		if d := poseDiff(run(c.st, c.sec), c.ref); d < 0.5 {
			t.Errorf("%s: pose barely changes (%.3f)", c.name, d)
		}
	}
	combo := func(s toonchar.CharAnimState, sec float32) []math3d.Mat4 {
		return run(toonchar.AnimState{State: s, Casting: true, Weapon: toonchar.WeaponStanceOneHand}, sec)
	}
	a1, a2, a3 := combo(toonchar.CharAttack1, 0.3), combo(toonchar.CharAttack2, 0.3), combo(toonchar.CharAttack3, 0.3)
	if poseDiff(a1, a2) < 0.5 || poseDiff(a2, a3) < 0.5 || poseDiff(a1, a3) < 0.5 {
		t.Fatal("the three combo swings must pose the hero differently")
	}
	cast := run(toonchar.AnimState{State: toonchar.CharCast, Casting: true}, 0.5)
	channel := run(toonchar.AnimState{State: toonchar.CharChannel, Casting: true}, 0.5)
	if poseDiff(cast, channel) < 0.5 {
		t.Fatal("channelling must look different from casting")
	}
	emotes := make([][]math3d.Mat4, len(toonchar.EmoteNames))
	for i, name := range toonchar.EmoteNames {
		emotes[i] = run(toonchar.AnimState{State: toonchar.CharEmote, Emote: name}, 1.0)
		if d := poseDiff(emotes[i], idle); d < 0.5 {
			t.Errorf("emote %s barely moves the hero (%.3f)", name, d)
		}
	}
	for i := range emotes {
		for j := i + 1; j < len(emotes); j++ {
			if poseDiff(emotes[i], emotes[j]) < 0.2 {
				t.Errorf("emotes %s and %s pose the hero alike", toonchar.EmoteNames[i], toonchar.EmoteNames[j])
			}
		}
	}
}

// The 16-bone -avatar rig retargets the action clips it has no procedural pose for.
func TestAnimeRigRetargetsActionClips(t *testing.T) {
	bundle, err := toonchar.NewAnimeRig()
	if err != nil {
		t.Fatal(err)
	}
	eval := func(st toonchar.AnimState) []math3d.Mat4 {
		a := toonchar.NewAnimator(bundle)
		var out []math3d.Mat4
		for i := range 40 {
			st.Time = float32(i) / 60
			st.StateTime = st.Time
			joints, _, _ := a.Evaluate(st, math3d.Mat4Identity(), time.Second/60)
			out = append(out[:0], joints...)
		}
		return out
	}
	idle := eval(toonchar.AnimState{})
	for _, st := range []toonchar.AnimState{
		{State: toonchar.CharEmote, Emote: "cheer"},
		{State: toonchar.CharAttack3, Casting: true},
		{State: toonchar.CharGlide, Airborne: true},
		{State: toonchar.CharDash},
	} {
		got := eval(st)
		if matDiff(got[toonchar.JointArmL], idle[toonchar.JointArmL])+matDiff(got[toonchar.JointArmR], idle[toonchar.JointArmR])+matDiff(got[toonchar.JointLegL], idle[toonchar.JointLegL]) < 0.3 {
			t.Errorf("state %s does not move the 16-bone rig's limbs", st.State)
		}
	}
}

// testBossBlock is a 2 x 4 x 2 m grid of vertices: enough to tell the parts of a boss rig apart.
func testBossBlock() []math3d.Vec3 {
	var pts []math3d.Vec3
	for x := range 9 {
		for y := range 17 {
			for z := range 9 {
				pts = append(pts, math3d.Vec3{X: -1 + float32(x)*0.25, Y: float32(y) * 0.25, Z: -1 + float32(z)*0.25})
			}
		}
	}
	return pts
}

// A boss rig binds each vertex to the parts whose region holds it, plays a clip for every state, and the clips move the parts.
func TestBossRigSkinsPartsAndPlaysEveryState(t *testing.T) {
	desc := toonchar.BossRigDesc{
		RootPivot: math3d.Vec3{X: 0.5, Z: 0.75},
		Parts: []toonchar.BossPartDesc{
			{Role: toonchar.BossPartHead, Min: math3d.Vec3{X: 0.3, Y: 0.75, Z: 0}, Max: math3d.Vec3{X: 0.7, Y: 1, Z: 1}, Feather: 0.05, Pivot: math3d.Vec3{X: 0.5, Y: 0.75, Z: 0.5}},
			{Role: toonchar.BossPartArmL, Min: math3d.Vec3{X: 0.8, Y: 0.2, Z: 0}, Max: math3d.Vec3{X: 1, Y: 0.7, Z: 1}, Feather: 0.05, Pivot: math3d.Vec3{X: 0.8, Y: 0.7, Z: 0.5}},
			{Role: toonchar.BossPartArmR, Min: math3d.Vec3{X: 0, Y: 0.2, Z: 0}, Max: math3d.Vec3{X: 0.2, Y: 0.7, Z: 1}, Feather: 0.05, Pivot: math3d.Vec3{X: 0.2, Y: 0.7, Z: 0.5}},
		},
	}
	pts := testBossBlock()
	rig, joints, weights := toonchar.NewBossRig(desc, pts, nil)
	if rig.JointCount() != 4 || len(joints) != len(pts) || len(weights) != len(pts) {
		t.Fatalf("rig has %d joints for %d parts; %d joint and %d weight entries for %d vertices", rig.JointCount(), len(desc.Parts), len(joints), len(weights), len(pts))
	}
	weightOf := func(vi int, bone uint16) float32 {
		w := weights[vi]
		ws := [4]float32{w.X, w.Y, w.Z, w.W}
		var sum float32
		for k, j := range joints[vi] {
			if j == bone {
				sum += ws[k]
			}
		}
		return sum
	}
	find := func(p math3d.Vec3) int {
		for i, q := range pts {
			if q.Dist(p) < 1e-4 {
				return i
			}
		}
		t.Fatalf("no vertex at %v", p)
		return -1
	}
	for _, c := range []struct {
		at   math3d.Vec3
		bone uint16
	}{
		{math3d.Vec3{X: 0, Y: 3.75, Z: 0}, 1},   // head
		{math3d.Vec3{X: 1, Y: 2, Z: 0}, 2},      // +X arm
		{math3d.Vec3{X: -1, Y: 2, Z: 0.5}, 3},   // -X arm
		{math3d.Vec3{X: 0, Y: 1.5, Z: 0}, 0},    // body
		{math3d.Vec3{X: 0.25, Y: 0.5, Z: 0}, 0}, // body
	} {
		if w := weightOf(find(c.at), c.bone); w < 0.99 {
			t.Errorf("vertex %v binds %.2f to bone %d, want 1", c.at, w, c.bone)
		}
	}
	for vi, w := range weights {
		if s := w.X + w.Y + w.Z + w.W; math.Abs(float64(s)-1) > 1e-4 {
			t.Fatalf("vertex %d weights sum to %.4f", vi, s)
		}
	}

	idle := rig.ClipFor(toonchar.BossAnimIdle)
	for s := toonchar.BossAnimState(0); s < toonchar.BossAnimStateCount; s++ {
		clip := rig.ClipFor(s)
		if clip == nil || clip.Duration <= 0 || len(clip.Keys) < 2 {
			t.Fatalf("state %s has no clip", s)
		}
		if s == toonchar.BossAnimIdle {
			continue
		}
		mid := clip.Duration * 0.5
		got, ref := rig.SkinMatrices(clip, mid), rig.SkinMatrices(idle, mid)
		var d float64
		for i := range got {
			d += matDiff(got[i], ref[i])
		}
		if d < 0.5 {
			t.Errorf("boss %s clip barely differs from idle (%.3f)", s, d)
		}
	}
	// Death ends collapsed: the head ends far below where it stood.
	death := rig.ClipFor(toonchar.BossAnimDeath)
	headTop := math3d.Vec3{X: 0, Y: 4, Z: 0}
	end := rig.SkinMatrices(death, death.Duration)[1].TransformPoint(headTop)
	if end.Y > 2.5 {
		t.Fatalf("after the death clip the head is still at y=%.2f", end.Y)
	}

	side := desc
	side.FallSideways = true
	sideRig, _, _ := toonchar.NewBossRig(side, pts, nil)
	if sideRig.ClipFor(toonchar.BossAnimDeath) == death {
		t.Fatal("a rig that falls sideways needs its own death clip")
	}

	// The animator cross-fades into a new state instead of snapping.
	anim := toonchar.NewBossAnimator(rig)
	before := append([]math3d.Mat4(nil), anim.Update(toonchar.BossAnimIdle, 1, time.Second/60, math3d.Mat4Identity())...)
	after := anim.Update(toonchar.BossAnimCast, 0.6, time.Second/60, math3d.Mat4Identity())
	target := rig.SkinMatrices(rig.ClipFor(toonchar.BossAnimCast), 0.6)
	if matDiff(after[2], before[2]) >= matDiff(target[2], before[2]) {
		t.Fatal("switching state must blend from the previous pose")
	}
	if anim.Clip() != rig.ClipFor(toonchar.BossAnimCast) {
		t.Fatal("the animator must report the clip it plays")
	}
}

// A RigidPieces rig binds every connected piece wholly to one bone, regions sharing a role and pivot drive one bone, and Blend spreads a sculpted joint's weight along the surface.
func TestBossRigPiecesRegionsAndBlend(t *testing.T) {
	// Two separate quads (two triangles each) side by side along X, and a tall strip of quads up Y.
	quad := func(x0, y0, x1, y1 float32) []math3d.Vec3 {
		return []math3d.Vec3{{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1}}
	}
	var pts []math3d.Vec3
	var idx []uint32
	addQuad := func(q []math3d.Vec3) {
		o := uint32(len(pts))
		pts = append(pts, q...)
		idx = append(idx, o, o+1, o+2, o, o+2, o+3)
	}
	addQuad(quad(0, 0, 1, 1)) // piece A: x 0..1
	addQuad(quad(2, 0, 4, 1)) // piece B: x 2..4
	boneOf := func(joints [][4]uint16, weights []math3d.Vec4, vi int) (uint16, float32) {
		return joints[vi][0], weights[vi].X
	}
	desc := toonchar.BossRigDesc{RigidPieces: true, Parts: []toonchar.BossPartDesc{
		// Holds piece B whole; cuts through piece A, which therefore stays with the body.
		{Role: toonchar.BossPartArmL, Min: math3d.Vec3{X: 0.1}, Max: math3d.Vec3{X: 1, Y: 1, Z: 1}, Pivot: math3d.Vec3{X: 0.5}},
	}}
	_, joints, weights := toonchar.NewBossRig(desc, pts, idx)
	for vi := range pts {
		bone, w := boneOf(joints, weights, vi)
		if inA := vi < 4; (inA && w > 0) || (!inA && (bone != 1 || w < 0.999)) {
			t.Fatalf("vertex %d at %v binds bone %d with weight %.2f; piece A belongs to the body, piece B wholly to the part", vi, pts[vi], bone, w)
		}
	}

	// Two regions with one role and pivot are one bone.
	two := toonchar.BossRigDesc{Parts: []toonchar.BossPartDesc{
		{Role: toonchar.BossPartArmL, Min: math3d.Vec3{}, Max: math3d.Vec3{X: 0.2, Y: 1, Z: 1}, Pivot: math3d.Vec3{X: 0.5}},
		{Role: toonchar.BossPartArmL, Min: math3d.Vec3{X: 0.8}, Max: math3d.Vec3{X: 1, Y: 1, Z: 1}, Pivot: math3d.Vec3{X: 0.5}},
		{Role: toonchar.BossPartHead, Min: math3d.Vec3{X: 0.4}, Max: math3d.Vec3{X: 0.6, Y: 1, Z: 1}, Pivot: math3d.Vec3{X: 0.5}},
	}}
	rig, _, _ := toonchar.NewBossRig(two, pts, idx)
	if rig.JointCount() != 3 {
		t.Fatalf("two regions of one part and a head give %d joints, want 3", rig.JointCount())
	}

	// A strip of 20 unit quads up Y, one surface: the part above y=10 blends into the body over ±2 along the surface.
	pts, idx = nil, nil
	for i := range 21 {
		pts = append(pts, math3d.Vec3{X: 0, Y: float32(i)}, math3d.Vec3{X: 1, Y: float32(i)})
	}
	for i := range 20 {
		o := uint32(2 * i)
		idx = append(idx, o, o+1, o+3, o, o+3, o+2)
	}
	strip := toonchar.BossRigDesc{Blend: 0.1, Parts: []toonchar.BossPartDesc{
		{Role: toonchar.BossPartHead, Min: math3d.Vec3{Y: 0.5}, Max: math3d.Vec3{X: 1, Y: 1, Z: 1}, Pivot: math3d.Vec3{X: 0.5, Y: 0.5}},
	}}
	_, joints, weights = toonchar.NewBossRig(strip, pts, idx)
	prev := float32(-1)
	for i := range 21 {
		_, w := boneOf(joints, weights, 2*i)
		y := float32(i)
		switch {
		case y <= 7.5 && w > 1e-3, y >= 12.5 && w < 0.999:
			t.Fatalf("at y=%v the head weight is %.3f outside the blend band", y, w)
		case w < prev:
			t.Fatalf("the head weight falls from %.3f to %.3f at y=%v", prev, w, y)
		}
		prev = w
	}
	if _, w := boneOf(joints, weights, 2*10); w < 0.3 || w > 0.7 {
		t.Fatalf("at the region's boundary the head weight is %.3f, want about half", w)
	}
}

// Every monster family has a clip for every state, and each family's five clips are different motions.
func TestMonsterClipsCoverEveryFamilyAndState(t *testing.T) {
	poseDist := func(a, b toonchar.MonsterPose) float64 { return matDiff(a.Matrix(), b.Matrix()) }
	for f := toonchar.MonsterFamily(0); f < toonchar.MonsterFamilyCount; f++ {
		var mids [toonchar.MonsterAnimStateCount]toonchar.MonsterPose
		for s := toonchar.MonsterAnimState(0); s < toonchar.MonsterAnimStateCount; s++ {
			c := toonchar.MonsterClipFor(f, s)
			if c == nil || c.Duration <= 0 || len(c.Keys) < 2 {
				t.Fatalf("%s has no %s clip", f, s)
			}
			loop := s == toonchar.MonsterIdle || s == toonchar.MonsterMove
			if c.Loop != loop {
				t.Fatalf("%s %s loop=%v, want %v", f, s, c.Loop, loop)
			}
			if loop && poseDist(c.Sample(0), c.Sample(c.Duration)) > 1e-4 {
				t.Fatalf("%s %s does not loop seamlessly", f, s)
			}
			mids[s] = c.Sample(c.Duration * 0.45)
		}
		for a := range mids {
			for b := a + 1; b < len(mids); b++ {
				if poseDist(mids[a], mids[b]) < 0.05 {
					t.Errorf("%s: %s and %s clips look the same", f, toonchar.MonsterAnimState(a), toonchar.MonsterAnimState(b))
				}
			}
		}
		death := toonchar.MonsterClipFor(f, toonchar.MonsterDeath)
		if poseDist(death.Sample(death.Duration), toonchar.MonsterClipFor(f, toonchar.MonsterIdle).Sample(0)) < 0.5 {
			t.Errorf("%s death must end far from the standing pose", f)
		}
	}
	if toonchar.MonsterClipFor(toonchar.MonsterFamilyCount, toonchar.MonsterIdle) != nil {
		t.Fatal("an unknown family must not resolve to a clip")
	}
}
