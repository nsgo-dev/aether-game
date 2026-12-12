package main

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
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
