package toonchar

import (
	"math"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/math3d"
)

type footContact struct {
	anchor, release math3d.Vec3
	planted         bool
}

type footSolver struct {
	contacts   [2]footContact
	pelvisDrop float32
}

func (a *VRMAnimator) fitFeet(root math3d.Mat4, height func(float32, float32) float32, dt, yawSpeed float32) {
	joints := a.poseBuf.Joints
	var chains [2][]math3d.Transform
	var soles [2]float32
	for i, base := range [2]int{VRMLeftUpperLeg, VRMRightUpperLeg} {
		chains[i] = joints[base : base+3]
		soles[i] = a.bundle.RestWorld[base+2][13]
	}
	a.feet.fit(&joints[VRMHips], chains, soles, root, height, dt, yawSpeed, a.speedFilt, a.airBlend)
}

// fit works in rig space. Only a planted foot has a world-space anchor, so a swinging leg retains the recorded arc.
func (a *footSolver) fit(hips *math3d.Transform, chains [2][]math3d.Transform, soles [2]float32, root math3d.Mat4, height func(float32, float32) float32, dt, yawSpeed, speed, airBlend float32) {
	scale := root[5]
	if scale <= 0 {
		return
	}

	type legPose struct {
		thigh, knee, ankle  math3d.Transform
		target              math3d.Vec3
		weight, pitch, roll float32
	}
	var legs [2]legPose
	var drop float32
	for i, joints := range chains {
		l := &legs[i]
		l.thigh = hips.Mul(joints[0])
		l.knee = l.thigh.Mul(joints[1])
		l.ankle = l.knee.Mul(joints[2])
		sole := soles[i]
		lift := l.ankle.Pos.Y - sole
		contact := &a.contacts[i]
		// Roll off smoothly from flat support to a free toe. Avoid pulling the knees down during the flight phase of a run.
		w := clamp01((.103 - lift) / .078)
		l.weight = w * w * (3 - 2*w) * (1 - airBlend)
		if l.weight < .001 {
			*contact = footContact{}
			continue
		}
		foot := root.TransformPoint(l.ankle.Pos)
		if l.weight < .72 || speed > 3 || math.Abs(float64(yawSpeed)) > 1.2 {
			contact.planted = false
		} else if !contact.planted && l.weight > .93 {
			contact.planted = true
			contact.anchor = foot.Add(contact.release)
		}
		if contact.planted {
			delta := contact.anchor.Sub(foot)
			delta.Y = 0
			if delta.LenSq() > .12*.12*scale*scale {
				contact.planted = false
			} else {
				contact.release = delta
			}
		}
		if !contact.planted {
			// Fade the last correction on toe-off and turns instead of snapping back to the recorded ankle.
			contact.release = contact.release.Scale(float32(math.Exp(-26 * float64(dt))))
		}
		foot = foot.Add(contact.release)
		dx, dz := contact.release.X, contact.release.Z
		l.target = l.ankle.Pos
		l.target.X += (dx*root[0] + dz*root[2]) / (scale * scale)
		l.target.Z += (dx*root[8] + dz*root[10]) / (scale * scale)
		sample := func(x, z float32) float32 {
			return (height(foot.X+x*root[0]+z*root[8], foot.Z+x*root[2]+z*root[10]) - root[13]) / scale
		}
		heel, toe := sample(0, -.065), sample(0, .155)
		left, right := sample(.067, 0), sample(-.067, 0)
		// A nearby roof or the river below a bridge is not a foothold.
		if max(heel, toe, left, right) > .32 || min(heel, toe, left, right) < -.32 {
			*contact = footContact{}
			l.weight = 0
			continue
		}
		l.pitch = -float32(math.Atan(float64((toe - heel) / .22)))
		l.roll = float32(math.Atan(float64((left - right) / .134)))
		// Keep the recorded heel strike and toe roll. The lower end of the rotated sole determines ankle clearance.
		forward := l.ankle.Rot.RotateVec3(math3d.Vec3{Z: 1})
		up := l.ankle.Rot.RotateVec3(math3d.Vec3{Y: 1})
		clearance := sole*up.Y + max(.065*forward.Y, -.155*forward.Y)
		l.target.Y = max(sole, clearance) + (left+right)*.5
		reach := l.thigh.Pos.Sub(l.knee.Pos).Len() + l.knee.Pos.Sub(l.ankle.Pos).Len() - .003
		d := l.target.Sub(l.thigh.Pos)
		vertical := float32(math.Sqrt(float64(max(0, reach*reach-d.X*d.X-d.Z*d.Z))))
		drop = max(drop, l.weight*(-d.Y-vertical))
	}
	// Lower the shared pelvis enough for the downhill leg, then ease back up when the step ends.
	a.pelvisDrop += (min(.135, drop) - a.pelvisDrop) * float32(1-math.Exp(-24*float64(dt)))
	hips.Pos.Y -= a.pelvisDrop
	for i, joints := range chains {
		l := legs[i]
		if l.weight < .001 {
			continue
		}
		upper, knee, ankle := l.thigh.Pos, l.knee.Pos, l.ankle.Pos
		upper.Y -= a.pelvisDrop
		knee.Y -= a.pelvisDrop
		ankle.Y -= a.pelvisDrop
		pole := knee.Add(math3d.Vec3{Z: .2})
		_, _, swing, flex := anim3d.SolveTwoBoneIK(upper, knee, ankle, l.target, pole)
		thighRot := swing.Mul(l.thigh.Rot)
		shinRot := flex.Mul(swing).Mul(l.knee.Rot)
		footRot := stanceAxisQ(clampRange(l.pitch, -.54, .54), 0, clampRange(l.roll, -.39, .39)).Mul(l.ankle.Rot)
		for j, rotation := range [3]math3d.Quat{hips.Rot.Inverse().Mul(thighRot), thighRot.Inverse().Mul(shinRot), shinRot.Inverse().Mul(footRot)} {
			joint := &joints[j]
			joint.Rot = joint.Rot.Slerp(rotation.Norm(), l.weight)
		}
	}
}
