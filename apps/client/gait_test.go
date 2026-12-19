package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

func TestMotionAcrossRenderRates(t *testing.T) {
	for _, fps := range []int{20, 60, 120} {
		var a peerAnimState
		p := protocol.PlayerSnapshot{Yaw: 3.10}
		for i := 0; i <= fps; i++ {
			p.X = .375 * float32(i/(fps/20))
			a.trackMotion(p, protocol.ZoneHub, float32(i)/float32(fps), 1/float32(fps), false)
		}
		if math.Abs(float64(a.smoothSpeed-7.5)) > .02 {
			t.Errorf("%d fps: speed=%f", fps, a.smoothSpeed)
		}
		p.Yaw = -3.10
		a.trackMotion(p, protocol.ZoneHub, 1.05, .05, false)
		if a.smoothYawVel <= 0 || a.smoothYawVel > 2 {
			t.Errorf("took long way across angle seam: %f", a.smoothYawVel)
		}
		p.Yaw = 0
		start := a.facing
		a.trackMotion(p, protocol.ZoneHub, 1.1, .05, false)
		if math.Abs(math.Remainder(float64(a.facing-start), 2*math.Pi)) > .61 {
			t.Errorf("instant turn at %d fps", fps)
		}
		for i := range 20 {
			a.trackMotion(p, protocol.ZoneHub, 1.15+.05*float32(i), .05, false)
		}
		if a.smoothSpeed != 0 || math.Abs(float64(a.facing)) > .005 {
			t.Errorf("did not settle: speed=%.2f yaw=%.2f", a.smoothSpeed, a.facing)
		}
		p.X, p.Yaw = 210, 1.3
		if a.trackMotion(p, protocol.ZoneHub, 2.2, .05, false) != p.Yaw || a.smoothSpeed != 0 || a.smoothYawVel != 0 {
			t.Fatal("teleport created a stride")
		}
	}
}

func TestSwimContactAcrossRenderRates(t *testing.T) {
	for _, fps := range []int{20, 30, 60, 120} {
		var a peerAnimState
		hits := [2]int{}
		for frame := 0; frame < fps*3; frame++ {
			for side := range hits {
				phase := float64(frame)*2*math.Pi/float64(fps) + float64(side)*math.Pi
				gap := float32(.08 * math.Sin(phase))
				if a.handEnteredWater(side, gap) {
					hits[side]++
				}
				if a.handEnteredWater(side, gap) {
					t.Fatal("repeated draw emitted another splash")
				}
			}
		}
		if hits != [2]int{3, 2} {
			t.Fatalf("%d fps produced %v splashes", fps, hits)
		}
		a.handEnteredWater(0, .1)
		a.trackMotion(protocol.PlayerSnapshot{X: 200, MoveMode: protocol.MoveModeSwim}, protocol.ZoneHub, 5, .05, false)
		if a.handEnteredWater(0, -.1) {
			t.Fatal("teleport carried over a stroke")
		}
		a.handEnteredWater(1, .1)
		a.trackMotion(protocol.PlayerSnapshot{X: 200}, protocol.ZoneHub, 5.1, .05, false)
		if a.handEnteredWater(1, -.1) {
			t.Fatal("leaving water carried over a stroke")
		}
	}
}

func TestAnimationSupportOnBridge(t *testing.T) {
	r := toonRenderer{terrain: world.OverworldTerrain()}
	for i := range 25 {
		x := -71 + float32(i)*.5
		y, ok := world.DistrictRoof(r.terrain, x, 190)
		if !ok || r.supportHeight(x, 190) != y {
			t.Fatalf("lost deck at %.1f", x)
		}
	}
}

func TestFootstepSurfaces(t *testing.T) {
	r := toonRenderer{terrain: world.OverworldTerrain()}
	for _, tt := range []struct {
		x, z float32
		cue  sfx.CueKind
	}{
		{0, 0, sfx.CueStepStone}, {-65, 210, sfx.CueStepWood}, {-65, 190, sfx.CueStepStone}, {-65, 202, sfx.CueStepWater},
		{-72, 207, sfx.CueStepStone}, {0, -220, sfx.CueStepStone}, {-235, -119, sfx.CueStepWood},
		{220, -37, sfx.CueStepStone}, {-191, 228, sfx.CueStepStone},
		{-145, -145, sfx.CueStepSnow}, {165, -45, sfx.CueStepSand}, {55, 30, sfx.CueStepGrass},
	} {
		if got := r.stepSurface(protocol.ZoneHub, tt.x, tt.z); got != tt.cue {
			t.Errorf("at %g,%g got %d want %d", tt.x, tt.z, got, tt.cue)
		}
	}
	if r.stepSurface(protocol.ZoneDungeon, -65, 202) != sfx.CueStepStone {
		t.Fatal("dungeon inherited overworld water")
	}
}

func TestFootstepClock(t *testing.T) {
	raw, err := embeddedModelsFS.ReadFile("assets/models/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, fps := range []int{20, 60, 120} {
		for _, speed := range []float32{1, 4, 7.5} {
			a := peerAnimState{vrmAnim: toonchar.NewVRMAnimator(avatar.Rig), smoothSpeed: speed, sampleSpeed: speed}
			r := toonRenderer{}
			var count int
			for i := 0; i < fps*6; i++ {
				now := float32(i) / float32(fps)
				a.vrmAnim.UpdateOnGround(time.Second/time.Duration(fps), math3d.Mat4Identity(), toonchar.AnimState{Speed: speed}, nil)
				r.stepSound = sfx.EventSound{}
				r.localFootstep(&a, protocol.PlayerSnapshot{}, protocol.ZoneDungeon, false, now)
				if r.stepSound.Volume > 0 && i >= fps {
					count++
				}
				r.stepSound = sfx.EventSound{}
				r.localFootstep(&a, protocol.PlayerSnapshot{}, protocol.ZoneDungeon, false, now)
				if r.stepSound.Volume > 0 {
					t.Fatal("duplicate strike")
				}
			}
			want := map[float32]int{1: 8, 4: 12, 7.5: 23}[speed]
			if count < want-1 || count > want+1 {
				t.Errorf("%d fps at %g m/s got %d steps, want %d ±1", fps, speed, count, want)
			}
			for _, p := range []protocol.PlayerSnapshot{{MoveMode: protocol.MoveModeJump}, {MoveMode: protocol.MoveModeSwim}, {MoveMode: protocol.MoveModeFly}, {MountID: 1}, {Flags: protocol.PlayerFlagDown}, {Flags: protocol.PlayerFlagDashing}} {
				a.steps.tracking = true
				r.localFootstep(&a, p, protocol.ZoneDungeon, false, 7)
				if a.steps.tracking || r.stepSound.Volume > 0 {
					t.Fatal("non-walking state kept footstep clock")
				}
			}
		}
	}
}

func TestRunningTurnAcrossRenderRates(t *testing.T) {
	// Replay the same 20 Hz snapshots, including an immediate cut back across the angle seam.
	const start = 2.85
	for _, side := range []float32{-1, 1} {
		var reference [20][2]float32
		for _, fps := range []int{120, 60, 40, 20} {
			var a peerAnimState
			p := protocol.PlayerSnapshot{Yaw: start}
			dt := 1 / float32(fps)
			a.trackMotion(p, protocol.ZoneHub, 0, dt, false)
			var maxYaw, maxBank float64
			for tick := -20; tick < len(reference); tick++ {
				if tick == 0 {
					p.Yaw = float32(math.Remainder(start+float64(side)*math.Pi/2, 2*math.Pi))
				}
				if tick == 2 {
					p.Yaw = start - side*1.35
				}
				p.X += .375 * float32(math.Sin(float64(p.Yaw)))
				p.Z += .375 * float32(math.Cos(float64(p.Yaw)))
				for i := range fps / 20 {
					prior := a.facing
					a.trackMotion(p, protocol.ZoneHub, float32(tick+21)/20+float32(i)*dt, dt, false)
					if math.Abs(math.Remainder(float64(a.facing-prior), 2*math.Pi)) > 12*float64(dt)+1e-5 {
						t.Fatalf("%d Hz: exceeded turn rate", fps)
					}
				}
				if tick < 0 {
					continue
				}
				if fps == 120 {
					reference[tick] = [2]float32{a.facing, a.smoothYawVel}
				}
				maxYaw = max(maxYaw, math.Abs(math.Remainder(float64(a.facing-reference[tick][0]), 2*math.Pi)))
				maxBank = max(maxBank, math.Abs(float64(a.smoothYawVel-reference[tick][1])))
				if tick == 0 && side*a.smoothYawVel < 7 || tick == 3 && side*a.smoothYawVel > -7 {
					t.Fatalf("%d Hz: missing turn response at tick %d", fps, tick)
				}
			}
			if maxYaw > 1e-4 || maxBank > .001 {
				t.Errorf("%d Hz side %.0f: deviation from 120 Hz %.3f degrees and %.4f rad/s", fps, side, maxYaw*180/math.Pi, maxBank)
			}
			if math.Abs(math.Remainder(float64(a.facing-p.Yaw), 2*math.Pi)) > .001 || math.Abs(float64(a.smoothYawVel)) > .005 {
				t.Fatalf("%d Hz: residual turn", fps)
			}
		}
	}
}

// Run the actual snapshot filter and Aeloria foot solver through a rapid turn and reversal across the angle seam.
func TestStandingPivot(t *testing.T) {
	raw, err := embeddedModelsFS.ReadFile("assets/models/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := embeddedModelsFS.ReadFile("assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	flat := func(x, z float32) float32 { return 0 }
	for _, hz := range []int{15, 20, 24, 30, 60, 120} {
		for _, angle := range []float32{1.57, 3.12, -3.12} {
			var a peerAnimState
			p := protocol.PlayerSnapshot{Yaw: 3.05}
			dt := time.Second / time.Duration(hz)
			var prev [2]math3d.Vec3
			var slip, peak, high float32
			var lift [2]float32
			for i := -hz; i <= hz; i++ {
				if i == 0 {
					p.Yaw = 3.05 + angle
				}
				if i == hz/5 {
					p.Yaw = 3.05
				}
				now := float32(i+hz) / float32(hz)
				yaw := a.trackMotion(p, protocol.ZoneHub, now, float32(dt.Seconds()), false)
				if a.vrmAnim == nil {
					a.vrmAnim = toonchar.NewVRMAnimator(avatar.Rig)
					a.vrmAnim.SetMocap(lib)
				}
				root := math3d.RotateY(yaw)
				a.vrmAnim.UpdateOnGround(dt, root, toonchar.AnimState{Time: now, YawVel: a.smoothYawVel}, flat)
				var motion [2]float32
				for k, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
					q := a.vrmAnim.JointWorld(j).TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: .065})
					motion[k] = float32(math.Hypot(float64(q.X-prev[k].X), float64(q.Z-prev[k].Z)))
					prev[k] = q
				}
				if i >= 0 {
					d := min(motion[0], motion[1])
					peak = max(peak, d)
					for k := range prev {
						lift[k] = max(lift[k], prev[k].Y)
					}
					high = max(high, min(prev[0].Y, prev[1].Y))
					slip += d
				}
			}
			if slip > .005 || peak > .002 || high > .005 || min(lift[0], lift[1]) < .02 || math.Abs(float64(a.facing-3.05)) > .001 {
				t.Errorf("%d Hz turn %.2f: support drift %g, peak %g, gap %g, lifts %v, final yaw %g", hz, angle, slip, peak, high, lift, a.facing)
			}
		}
	}
}

func TestStandingPivotExclusions(t *testing.T) {
	for _, tc := range []struct {
		p        protocol.PlayerSnapshot
		airborne bool
	}{
		{protocol.PlayerSnapshot{}, true},
		{protocol.PlayerSnapshot{MountID: 1}, false},
		{protocol.PlayerSnapshot{MoveMode: protocol.MoveModeSwim}, false},
		{protocol.PlayerSnapshot{MoveMode: protocol.MoveModeFly}, false},
	} {
		var a peerAnimState
		a.trackMotion(tc.p, protocol.ZoneHub, 0, .05, tc.airborne)
		tc.p.Yaw = 2
		if got := a.trackMotion(tc.p, protocol.ZoneHub, .05, .05, tc.airborne); math.Abs(float64(got-.6)) > 1e-5 {
			t.Errorf("unexpected pivot limit for mode %d, mount %d, airborne %v: %g", tc.p.MoveMode, tc.p.MountID, tc.airborne, got)
		}
	}
}

func TestStrideResponse(t *testing.T) {
	for _, hz := range []int{20, 30, 60, 120} {
		var a peerAnimState
		var p protocol.PlayerSnapshot
		dt := 1 / float32(hz)
		const speed = float32(7.5)
		for i := 0; i <= hz; i++ {
			p.Z = speed * float32(i) / float32(hz)
			a.trackMotion(p, protocol.ZoneHub, float32(i)*dt, dt, false)
		}
		for i := 1; i <= hz/10; i++ {
			a.trackMotion(p, protocol.ZoneHub, 1+float32(i)*dt, dt, false)
			want := speed * float32(math.Exp(-20*float64(i)/float64(hz)))
			if a.sampleSpeed != 0 || math.Abs(float64(a.smoothSpeed-want)) > .002 {
				t.Errorf("%d Hz stop frame %d: sample %.3f, speed %.3f, want %.3f", hz, i, a.sampleSpeed, a.smoothSpeed, want)
				break
			}
		}
		p.Z += speed * dt
		a.trackMotion(p, protocol.ZoneHub, 1.1+dt, dt, false)
		if math.Abs(float64(a.sampleSpeed-speed)) > .002 {
			t.Errorf("%d Hz restart after 100 ms: speed %.3f, want %.3f", hz, a.sampleSpeed, speed)
		}
	}
}

func TestStrideHoldsRepeatedSnapshots(t *testing.T) {
	for _, hz := range []int{24, 30, 40, 60, 120} {
		var a peerAnimState
		var p protocol.PlayerSnapshot
		dt := 1 / float32(hz)
		for i := 0; i <= hz*2; i++ {
			p.Z = .375 * float32(i*20/hz)
			a.trackMotion(p, protocol.ZoneHub, float32(i)*dt, dt, false)
			if i >= hz && a.sampleSpeed == 0 {
				t.Fatalf("%d Hz: lost movement between 20 Hz snapshots on frame %d", hz, i)
			}
		}
		for i := 1; i <= hz/5; i++ {
			a.trackMotion(p, protocol.ZoneHub, 2+float32(i)*dt, dt, false)
		}
		if a.sampleSpeed != 0 || a.smoothSpeed > 1 {
			t.Errorf("%d Hz: held a stopped snapshot too long, speed %.3f", hz, a.smoothSpeed)
		}
	}
}

func TestStrideCoalescedUpdate(t *testing.T) {
	var a peerAnimState
	var p protocol.PlayerSnapshot
	const dt = float32(1.0 / 60)
	for i := 0; i <= 60; i++ {
		p.Z = float32(i) * .125
		a.trackMotion(p, protocol.ZoneHub, float32(i)*dt, dt, false)
	}
	a.trackMotion(p, protocol.ZoneHub, 61*dt, dt, false)
	p.Z += .25
	a.trackMotion(p, protocol.ZoneHub, 62*dt, dt, false)
	if math.Abs(float64(a.sampleSpeed-7.5)) > .002 {
		t.Fatalf("combined frames produced a speed spike of %.3f m/s", a.sampleSpeed)
	}
	p.Z += 100
	a.trackMotion(p, protocol.ZoneHub, 63*dt, dt, false)
	p.Z += .375
	a.trackMotion(p, protocol.ZoneHub, 66*dt, dt, false)
	a.trackMotion(p, protocol.ZoneHub, 67*dt, dt, false)
	if math.Abs(float64(a.sampleSpeed-7.5)) > .002 {
		t.Errorf("fresh snapshots inherited the previous movement cadence, speed %.3f", a.sampleSpeed)
	}
}

func TestStrideGapRecovery(t *testing.T) {
	for _, hz := range []int{20, 30, 60, 120} {
		dt := 1 / float32(hz)
		for _, speed := range []float32{1.65, 4.2, 7.5} {
			var a peerAnimState
			var p protocol.PlayerSnapshot
			for i := 0; i <= hz; i++ {
				p.Z = speed * float32(i) * dt
				a.trackMotion(p, protocol.ZoneHub, float32(i)*dt, dt, false)
			}
			for _, tc := range []struct {
				gap, next float32
				caughtUp  bool
			}{{dt, dt, true}, {dt * 1.5, dt * .5, true}, {dt, dt, false}} {
				b, q := a, p
				b.trackMotion(q, protocol.ZoneHub, 1+tc.gap, tc.gap, false)
				if b.sampleSpeed != 0 || b.smoothSpeed >= a.smoothSpeed {
					t.Fatalf("%d Hz: missed first braking frame", hz)
				}
				distance := speed * tc.next
				want := b.smoothSpeed + (speed-b.smoothSpeed)*float32(1-math.Exp(-20*float64(tc.next)))
				if tc.caughtUp {
					distance += speed * tc.gap
					want = speed
				}
				q.Z += distance
				b.trackMotion(q, protocol.ZoneHub, 1+tc.gap+tc.next, tc.next, false)
				if math.Abs(float64(b.sampleSpeed-speed)) > .002 || math.Abs(float64(b.smoothSpeed-want)) > .002 {
					t.Errorf("%d Hz %+v: sample %.3f filtered %.3f, want %.3f %.3f", hz, tc, b.sampleSpeed, b.smoothSpeed, speed, want)
				}
			}
		}
	}
}

func TestFootstepAcrossStrideGap(t *testing.T) {
	raw, err := embeddedModelsFS.ReadFile("assets/models/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, resume := range []int{0, 1, 2} {
		var a peerAnimState
		var r toonRenderer
		var p protocol.PlayerSnapshot
		const dt = float32(1.0 / 60)
		a.trackMotion(p, protocol.ZoneDungeon, 0, dt, false)
		a.vrmAnim = toonchar.NewVRMAnimator(avatar.Rig)
		crossed := false
		for i := 1; i < 180; i++ {
			now := float32(i) * dt
			a.vrmAnim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Speed: 7.5, Time: now})
			strike := i > 60 && a.steps.phase < .5 && a.vrmAnim.StepPhase() >= .5
			if !strike {
				p.Z += .125
			}
			a.trackMotion(p, protocol.ZoneDungeon, now, dt, false)
			r.stepSound = sfx.EventSound{}
			r.localFootstep(&a, p, protocol.ZoneDungeon, false, now)
			if !strike {
				continue
			}
			if r.stepSound.Volume != 0 {
				t.Fatal("strike while stationary")
			}
			p.Z += .125 * float32(resume)
			a.trackMotion(p, protocol.ZoneDungeon, now+dt, dt, false)
			a.vrmAnim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Speed: a.smoothSpeed, Time: now + dt})
			r.localFootstep(&a, p, protocol.ZoneDungeon, false, now+dt)
			if (r.stepSound.Volume > 0) != (resume == 2) {
				t.Errorf("resumed %d frames of travel: volume %.3f", resume, r.stepSound.Volume)
			}
			r.stepSound = sfx.EventSound{}
			r.localFootstep(&a, p, protocol.ZoneDungeon, false, now+dt)
			if r.stepSound.Volume != 0 {
				t.Fatal("duplicate after gap")
			}
			crossed = true
			break
		}
		if !crossed {
			t.Fatal("no strike after warmup")
		}
	}
}

func TestStrideSwitchToSnapshots(t *testing.T) {
	for _, hz := range []int{40, 60, 120} {
		var a peerAnimState
		var p protocol.PlayerSnapshot
		dt := 1 / float32(hz)
		for i := 0; i <= hz*2; i++ {
			p.Z = 7.5 * float32(i) * dt
			if i > hz {
				p.Z = .375 * float32(i*20/hz)
			}
			a.trackMotion(p, protocol.ZoneHub, float32(i)*dt, dt, false)
			if i > hz && i%(hz/20) == 0 && math.Abs(float64(a.sampleSpeed-7.5)) > .002 {
				t.Errorf("%d Hz: snapshot speed %.3f at frame %d", hz, a.sampleSpeed, i)
				break
			}
			if i > hz+hz/2 && math.Abs(float64(a.smoothSpeed-7.5)) > .01 {
				t.Errorf("%d Hz: filter did not settle, speed %.3f at frame %d", hz, a.smoothSpeed, i)
				break
			}
		}
	}
}

func TestDistantVRMRootMotion(t *testing.T) {
	av, err := cachedVRMAvatarCPU()
	if err != nil {
		t.Fatal(err)
	}
	r := toonRenderer{vrmRig: av.Rig}
	actor := &peerAnimState{}
	const dt = time.Second / 120
	st := toonchar.AnimState{Speed: 4}
	draw := func(root math3d.Mat4, distant bool) []math3d.Mat4 {
		joints := r.updateVRMPose(actor, root, st, dt, distant)
		if len(joints) != toonchar.VRMJointCount {
			t.Fatalf("got %d joints", len(joints))
		}
		return joints
	}
	original := append([]math3d.Mat4(nil), draw(math3d.Mat4Identity(), true)...)
	hand := actor.vrmAnim.JointWorld(toonchar.VRMRightHand)
	actor.paletteDirty = false
	_, rider, _, ok := computeMountTransforms(1, 4, .3, -2, .6, 1.1, 5, .3, .4)
	if !ok {
		t.Fatal("missing mount transform")
	}
	check := func(label string, got, want math3d.Mat4) {
		t.Helper()
		for j, v := range got {
			if math.Abs(float64(v-want[j])) > 1e-5 {
				t.Fatalf("%s element %d = %v, want %v", label, j, v, want[j])
			}
		}
	}
	moved := draw(rider, true)
	for i, m := range moved {
		check("skin", m, rider.Mul(original[i]))
	}
	check("hand", actor.vrmAnim.JointWorld(toonchar.VRMRightHand), rider.Mul(hand))
	if !actor.paletteDirty || actor.lodAccumDT != dt {
		t.Fatalf("moving skipped frame: dirty=%v dt=%v", actor.paletteDirty, actor.lodAccumDT)
	}
	draw(rider, true)
	if actor.lodAccumDT != 0 {
		t.Fatal("accumulated frame time not consumed")
	}
	actor.paletteDirty = false
	draw(rider, true)
	if actor.paletteDirty {
		t.Fatal("stationary skipped frame rewrote palette")
	}
	draw(rider, false)
	if actor.lodAccumDT != 0 || !actor.paletteDirty {
		t.Fatal("near frame did not resume full solve")
	}
}

// Compare in root space so a translated character with frozen limbs cannot pass.
func TestDistantGaitCadence(t *testing.T) {
	av, err := cachedVRMAvatarCPU()
	if err != nil {
		t.Fatal(err)
	}
	for _, hz := range []int{20, 30, 60, 90, 120, 144} {
		dt := time.Second / time.Duration(hz)
		for _, submit := range []bool{true, false} {
			r := toonRenderer{vrmRig: av.Rig, shadowTick: 1}
			actor := &peerAnimState{}
			var prev math3d.Mat4
			held, consecutive := 0, 0
			for i := -hz; i < hz; i++ {
				st := toonchar.AnimState{Speed: 4.2, Time: float32(hz+i) / float32(hz), State: toonchar.CharRun}
				r.updateVRMPose(actor, math3d.Mat4Identity(), st, dt, true)
				foot := actor.vrmAnim.JointWorld(toonchar.VRMLeftFoot)
				if i >= 0 && prev == foot {
					held++
					consecutive++
				} else {
					consecutive = 0
				}
				if consecutive > 1 {
					t.Errorf("%d Hz submit=%t: consecutive stale feet at frame %d", hz, submit, i)
					break
				}
				prev = foot
				if submit {
					r.shadowTick++
				}
			}
			want := 0
			if hz >= 120 {
				want = hz / 2
			}
			if held != want {
				t.Errorf("%d Hz submit=%t: held foot %d frames, want %d", hz, submit, held, want)
			}
		}
	}
}

// A transition can arrive on the held frame or just after it. Both must match a full-rate solve, including the previous state's share of elapsed time.
func TestDistantVRMTransitions(t *testing.T) {
	av, err := cachedVRMAvatarCPU()
	if err != nil {
		t.Fatal(err)
	}
	r := toonRenderer{vrmRig: av.Rig}
	idle := toonchar.AnimState{}
	run := toonchar.AnimState{State: toonchar.CharRun, Speed: 4.2}
	hit := toonchar.AnimState{State: toonchar.CharHit, StateTime: .11}
	for _, tc := range []struct {
		name     string
		from, to toonchar.AnimState
	}{
		{"start", idle, run}, {"stop", run, idle}, {"npc start", idle, toonchar.AnimState{Speed: 1.2}},
		{"dash", run, toonchar.AnimState{State: toonchar.CharDash, Speed: 5}},
		{"repeat hit", hit, toonchar.AnimState{State: toonchar.CharHit}},
		{"mount", idle, toonchar.AnimState{MountPose: toonchar.MountPoseStraddle}},
		{"swim", idle, toonchar.AnimState{Swimming: true}},
		{"emote", toonchar.AnimState{State: toonchar.CharEmote, Emote: "wave"}, toonchar.AnimState{State: toonchar.CharEmote, Emote: "dance"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, hz := range []int{120, 144} {
				for _, pending := range []bool{false, true} {
					dt := time.Second / time.Duration(hz)
					actor := &peerAnimState{}
					reference := toonchar.NewVRMAnimator(av.Rig)
					step := func(st toonchar.AnimState, x float32, compare bool) {
						t.Helper()
						root := math3d.Translate(math3d.Vec3{X: x})
						st.Time = x
						got := r.updateVRMPose(actor, root, st, dt, true)
						want := reference.UpdateOnGround(dt, root, st, nil)
						if !compare {
							return
						}
						if actor.lodAccumDT != 0 {
							t.Fatalf("%d Hz pending=%v: held transition for %v", hz, pending, actor.lodAccumDT)
						}
						for i := range want {
							if got[i] != want[i] {
								t.Fatalf("%d Hz pending=%v: joint %d differs from full-rate solve", hz, pending, i)
							}
						}
					}
					step(tc.from, 0, false)
					if pending {
						step(tc.from, .01, false)
					}
					step(tc.to, .02, true)
					if tc.to.State == toonchar.CharHit {
						step(idle, .03, true)
					} else {
						step(tc.from, .03, true)
					}
				}
			}
		})
	}
}
