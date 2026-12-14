package main

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestCompassFollowsCamera(t *testing.T) {
	const x, z = 26, -73
	for _, yaw := range []float64{0, .73, math.Pi / 2, -2.1, math.Pi} {
		ms := minimapSnapshot{zone: protocol.ZoneHub, camYaw: float32(yaw), players: []minimapEntity{{x: x, z: z, isLocal: true}}}
		for _, rotate := range []bool{false, true} {
			pr := newMinimapProjection(156, 156, &ms, false, 1.5, rotate)
			nx, nz := float32(0), float32(-1)
			if rotate {
				nx, nz = -float32(math.Sin(yaw)), -float32(math.Cos(yaw))
			}
			px, py := pr.toMap(x+10*nx, z+10*nz)
			if math.Abs(float64(px-pr.cx)) > .001 || math.Abs(float64(py-pr.cy+10*pr.scale)) > .001 {
				t.Errorf("yaw %.2f, rotation %t: forward marker at (%g,%g)", yaw, rotate, px, py)
			}
		}
	}
}
