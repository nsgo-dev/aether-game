package toonchar

import (
	"testing"
	"time"
)

func TestVRMBrakingEligibility(t *testing.T) {
	const frame = time.Second / 60
	var running VRMAnimator
	for range 60 {
		running.advanceGait(frame, AnimState{Speed: 7.5})
	}
	if running.braking != 0 {
		t.Fatal("steady sprint triggered braking")
	}
	for _, st := range []AnimState{{Airborne: true}, {Swimming: true}, {Flying: true}, {MountPose: MountPoseStraddle}, {Down: true}, {Speed: 4}} {
		a := running
		for range 20 {
			a.advanceGait(frame, st)
		}
		if a.braking != 0 {
			t.Errorf("unexpected stop while transitioning to %+v", st)
		}
	}
	stopping := running
	for range 6 {
		stopping.advanceGait(frame, AnimState{})
	}
	if stopping.braking < .4 {
		t.Fatal("missing stop response")
	}
	for range 60 {
		stopping.advanceGait(frame, AnimState{Speed: 7.5})
	}
	if stopping.braking > .001 {
		t.Fatalf("residual braking after restart: %g", stopping.braking)
	}
}
