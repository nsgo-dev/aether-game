package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
)

func TestMotionAcrossRenderRates(t *testing.T) {
	for _, fps := range []int{20, 60, 120} {
		var a peerAnimState
		p := protocol.PlayerSnapshot{Yaw: 3.10}
		for i := 0; i <= fps; i++ {
			p.X = .375 * float32(i/(fps/20))
			a.trackMotion(p, protocol.ZoneHub, float32(i)/float32(fps), 1/float32(fps))
		}
		if math.Abs(float64(a.smoothSpeed-7.5)) > .02 {
			t.Errorf("%d fps: speed=%f", fps, a.smoothSpeed)
		}
		p.Yaw = -3.10
		a.trackMotion(p, protocol.ZoneHub, 1.05, .05)
		if a.smoothYawVel <= 0 || a.smoothYawVel > 2 {
			t.Errorf("took long way across angle seam: %f", a.smoothYawVel)
		}
		p.Yaw = 0
		start := a.facing
		a.trackMotion(p, protocol.ZoneHub, 1.1, .05)
		if math.Abs(math.Remainder(float64(a.facing-start), 2*math.Pi)) > .61 {
			t.Errorf("instant turn at %d fps", fps)
		}
		for i := range 20 {
			a.trackMotion(p, protocol.ZoneHub, 1.15+.05*float32(i), .05)
		}
		if a.smoothSpeed != 0 || math.Abs(float64(a.facing)) > .005 {
			t.Errorf("did not settle: speed=%.2f yaw=%.2f", a.smoothSpeed, a.facing)
		}
		p.X, p.Yaw = 210, 1.3
		if a.trackMotion(p, protocol.ZoneHub, 2.2, .05) != p.Yaw || a.smoothSpeed != 0 || a.smoothYawVel != 0 {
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
		a.trackMotion(protocol.PlayerSnapshot{X: 200, MoveMode: protocol.MoveModeSwim}, protocol.ZoneHub, 5, .05)
		if a.handEnteredWater(0, -.1) {
			t.Fatal("teleport carried over a stroke")
		}
		a.handEnteredWater(1, .1)
		a.trackMotion(protocol.PlayerSnapshot{X: 200}, protocol.ZoneHub, 5.1, .05)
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
			a.trackMotion(p, protocol.ZoneHub, 0, dt)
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
					a.trackMotion(p, protocol.ZoneHub, float32(tick+21)/20+float32(i)*dt, dt)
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
