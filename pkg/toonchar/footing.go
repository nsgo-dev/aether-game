package toonchar

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/anim3d"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

type footContact struct {
	anchor, release, lastStep math3d.Vec3
	planted                   bool
	supportY, toeLift         float32
	twist, stepLift, yaw      float32
	onEdge                    bool
	runPlant                  bool
	runAnchor                 math3d.Vec3
	runYaw                    float32
}

type footSolver struct {
	contacts                      [2]footContact
	pelvisDrop                    float32
	turn                          standingTurn
	launching                     bool
	runBlend, runPhase, runStride float32
}

// Keep one foot facing its planted direction while the other catches up with the body.
type standingTurn struct {
	ready bool
	yaw   float32
	lag   [2]float32
	swing int
	phase float32
}

func (t *standingTurn) advance(root math3d.Mat4, dt, speed, air float32) {
	if speed > .25 || air > .01 {
		*t = standingTurn{}
		return
	}
	yaw := float32(math.Atan2(float64(root[8]), float64(root[0])))
	if !t.ready {
		*t = standingTurn{ready: true, yaw: yaw, swing: -1}
		return
	}
	delta := float32(math.Remainder(float64(yaw-t.yaw), 2*math.Pi))
	t.yaw = yaw
	for i := range t.lag {
		t.lag[i] = clampRange(t.lag[i]+delta, -.88, .88)
	}
	if t.swing < 0 {
		// Lead with the outside foot, then choose the one furthest behind.
		i := 0
		if math.Abs(float64(t.lag[1])) > math.Abs(float64(t.lag[0])) || t.lag[0] == t.lag[1] && delta < 0 {
			i = 1
		}
		if math.Abs(float64(t.lag[i])) < .13 {
			return
		}
		t.swing = i
	}
	if dt <= 0 {
		return
	}
	// Even a fast pivot needs distinct lift and landing frames.
	increment := min(float32(.5), max(dt*5.5, float32(math.Abs(float64(delta)))*2.5))
	t.phase = min(1, t.phase+increment)
}

func (contact *footContact) place(foot math3d.Vec3, scale, weight, dt, speed, yawSpeed, yaw float32, turn *standingTurn, i int, push bool) {
	wasPlanted := contact.planted
	deltaYaw := float32(math.Remainder(float64(yaw-contact.yaw), 2*math.Pi))
	contact.yaw = yaw
	stepping := turn.ready && turn.swing == i
	remain := float32(1)
	if stepping {
		u := turn.phase
		remain = 1 - u*u*(3-2*u)
	}
	// The incoming gait can move its raw ankle before the lifted foot has landed. Release from the last world target.
	if !turn.ready && contact.planted && contact.stepLift > 0 {
		d := contact.lastStep.Sub(foot)
		d.Y = 0
		if d.LenSq() < .26*.26*scale*scale {
			contact.release = d
		}
	}
	if weight < .72 || (speed > 3 && !push) || (!turn.ready && (contact.stepLift > .001 || math.Abs(float64(yawSpeed)) > 4)) {
		contact.planted = false
	} else if !contact.planted && weight > .93 {
		contact.planted = true
		contact.anchor = foot.Add(contact.release)
	}
	if contact.planted {
		delta := contact.anchor.Sub(foot).Scale(remain)
		delta.Y = 0
		limit := float32(.12)
		if turn.ready && (turn.swing >= 0 || turn.lag[i] != 0) {
			limit = .26
		} else if push {
			limit = .34
		}
		// At the reach boundary let the anchor follow only the excess travel. Release discontinuous jumps and leave launch and standing limits intact.
		if delta.LenSq() <= limit*limit*scale*scale {
			contact.release = delta
		} else if !turn.ready && !push && speed > .25 && (contact.twist != 0 || deltaYaw != 0) && delta.LenSq() < .26*.26*scale*scale {
			contact.release = delta.Norm().Scale(limit * scale)
			contact.anchor = foot.Add(contact.release)
		} else {
			contact.planted = false
		}
	}
	if !contact.planted {
		// Fade the last correction on toe-off and turns instead of snapping back to the recorded ankle.
		contact.release = contact.release.Scale(float32(math.Exp(-26 * float64(dt))))
	}

	if turn.ready && contact.planted {
		contact.twist = -turn.lag[i]
		contact.stepLift = 0
		if stepping {
			u := turn.phase
			contact.twist *= remain
			contact.lastStep = foot.Add(contact.release)
			contact.stepLift = .048 * 16 * u * u * (1 - u) * (1 - u)
			if u >= 1 {
				contact.anchor = foot
			}
		}
	} else if contact.planted && wasPlanted && speed > .25 && contact.stepLift == 0 {
		// Counter the actual root turn, including angle wrap, only for consecutive support frames.
		contact.twist = clampRange(contact.twist-deltaYaw, -.55, .55)
	} else if contact.twist != 0 || contact.stepLift != 0 {
		// Preserve the current shoe height and heading when a stride interrupts a pivot.
		decay := float32(math.Exp(-24 * float64(dt)))
		contact.twist *= decay
		contact.stepLift *= decay
		if contact.stepLift < .0001 {
			contact.stepLift = 0
		}
		if math.Abs(float64(contact.twist)) < .001 {
			contact.twist = 0
		}
	}
}

func solePivot(forwardY float32) float32 {
	if forwardY > 0 {
		return -.065
	}
	return .155
}

// Predict the footprint from the remaining distance to mid-stance (9% of a cycle past strike). Keep it in world space until the shoe clears the floor.
func (contact *footContact) runningOffset(root math3d.Mat4, ankle math3d.Transform, forward, foot math3d.Vec3, yaw, sole, phase, stride, blend, curvature float32) math3d.Vec3 {
	scale := root[5]
	heading := yaw + float32(math.Atan2(float64(forward.X), float64(forward.Z)))
	if !contact.runPlant {
		contact.runPlant = true
		contact.runYaw = heading
		center := ankle.Pos
		center.Z = (.09 - phase) * stride
		// Follow the turn around the hip, including the lateral distance of the inner or outer foot.
		if math.Abs(float64(curvature)) > .001 {
			angle := center.Z * curvature
			contact.runYaw += angle
			sin, cos := math.Sincos(float64(angle))
			radius := 1/curvature - center.X
			center.X += radius * float32(1-cos)
			center.Z = radius * float32(sin)
		}
		contact.runAnchor = root.TransformPoint(center)
	}
	twist := float32(math.Remainder(float64(contact.runYaw-heading), 2*math.Pi))
	contact.twist = clampRange(twist, -.55, .55) * blend
	// The heel and toe share one flat footprint. Rotate around the lower end of the shoe as the ankle rolls forward.
	pivot := solePivot(forward.Y)
	flat := math3d.Vec3{X: forward.X, Z: forward.Z}.Norm()
	roll := flat.Scale(pivot).Sub(ankle.Rot.RotateVec3(math3d.Vec3{Y: -sole, Z: pivot}))
	roll.Y = 0
	offset := root.TransformDir(stanceAxisQ(0, contact.twist, 0).RotateVec3(roll))
	delta := contact.runAnchor.Add(offset).Sub(foot)
	delta.Y = 0
	if d := delta.Len(); d > .26*scale {
		delta = delta.Scale(.26 * scale / d)
	}
	return delta
}

func (a *VRMAnimator) fitFeet(root math3d.Mat4, height func(float32, float32) float32, dt, yawSpeed float32) {
	joints := a.poseBuf.Joints
	var chains [2][]math3d.Transform
	var soles [2]float32
	for i, base := range [2]int{VRMLeftUpperLeg, VRMRightUpperLeg} {
		chains[i] = joints[base : base+3]
		soles[i] = a.bundle.RestWorld[base+2][13]
	}
	a.feet.launching = a.acceleration > .04 && a.moveBlend < .62
	a.feet.runBlend = 0
	if a.speedFilt > 2.5 && a.mocap != nil && a.mocap.clipIdle != nil && a.mocap.clipWalk != nil && a.mocap.clipJog != nil && !a.feet.launching {
		a.feet.runPhase = a.locoPhase
		a.feet.runStride = a.speedFilt / gaitCadence(a.speedFilt)
		a.feet.runBlend = clamp01((a.speedFilt-2.5)/.5) * (1 - a.airBlend)
	}
	a.feet.turn.advance(root, dt, a.speedFilt, a.airBlend)
	a.feet.fit(&joints[VRMHips], chains, soles, root, height, dt, yawSpeed, a.speedFilt, a.airBlend)
}

// fit works in rig space. Only a planted foot has a world-space anchor, so a swinging leg retains the recorded arc.
func (a *footSolver) fit(hips *math3d.Transform, chains [2][]math3d.Transform, soles [2]float32, root math3d.Mat4, height func(float32, float32) float32, dt, yawSpeed, speed, airBlend float32) {
	scale := root[5]
	if scale <= 0 {
		return
	}

	type legPose struct {
		thigh, knee, ankle math3d.Transform
		target             math3d.Vec3
		weight             float32
		rotation           math3d.Quat
	}
	yaw := float32(math.Atan2(float64(root[8]), float64(root[0])))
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
		forward := l.ankle.Rot.RotateVec3(math3d.Vec3{Z: 1})
		up := l.ankle.Rot.RotateVec3(math3d.Vec3{Y: 1})
		clearance := sole*up.Y + max(.065*forward.Y, -.155*forward.Y)
		var run, phase, support float32
		if a.runBlend > 0 {
			// The bundled jog samples the left strike at cycle -.10, with the right half a cycle later. Ease in before touchdown and keep full vertical support through toe-off even when horizontal locking is still blending in.
			phase = float32(math.Remainder(float64(a.runPhase)+.1-.5*float64(i), 1))
			v := clamp01(min((phase+.10)/.095, (.32-phase)/.10))
			support = v * v * (3 - 2*v)
			run = a.runBlend * support
			l.weight = max(l.weight, (1-airBlend)*support)
		}
		if l.weight < .001 {
			*contact = footContact{}
			continue
		}
		foot := root.TransformPoint(l.ankle.Pos)
		// Retain the existing support only while the hip can still pass over it. Never catch the trailing foot mid-stride.
		push := false
		if a.launching && contact.planted {
			hip := root.TransformPoint(l.thigh.Pos)
			dxHip, dzHip := hip.X-contact.anchor.X, hip.Z-contact.anchor.Z
			push = dxHip*dxHip+dzHip*dzHip < .29*.29*scale*scale
		}
		contact.place(foot, scale, l.weight, dt, speed, yawSpeed, yaw, &a.turn, i, push)
		release := contact.release
		if run > .001 {
			delta := contact.runningOffset(root, l.ankle, forward, foot, yaw, sole, phase, a.runStride, a.runBlend, yawSpeed*scale/speed)
			release = release.Lerp(delta, run/l.weight)
		} else {
			contact.runPlant = false
		}
		foot = foot.Add(release)
		dx, dz := release.X, release.Z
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
		slopeX, slopeZ := (left-right)/.134, (toe-heel)/.22
		pitch := -float32(math.Atan(float64(slopeZ)))
		roll := float32(math.Atan(float64(slopeX)))
		// Keep the recorded heel strike and toe roll. The lower end of the rotated sole determines ankle clearance.
		center := (left + right) * .5
		l.target.Y = max(sole, clearance) + center
		if run > 0 {
			l.target.Y = max(l.target.Y, l.ankle.Pos.Y+center)
		}
		twist := stanceAxisQ(0, contact.twist, 0)
		l.rotation = stanceAxisQ(clampRange(pitch, -.54, .54), 0, clampRange(roll, -.39, .39)).Mul(twist).Mul(l.ankle.Rot)
		// A step edge breaks the planar slope assumption. Check the actual tilted heel, ball and toe rather than raising both legs on every incline.
		edge := math.Abs(float64(heel+(toe-heel)*(.065/.22)-center)) > .002
		if !edge && run > 0 && (heel != toe || left != right) {
			// Bank around the planted heel or toe. Rotating around the ankle alone shifts the contact point as the shoe rolls.
			probe := math3d.Vec3{Y: -sole, Z: solePivot(forward.Y)}
			flat := twist.RotateVec3(l.ankle.Rot.RotateVec3(probe))
			shift := flat.Sub(l.rotation.RotateVec3(probe)).Scale(run / l.weight)
			l.target.X += shift.X
			l.target.Z += shift.Z
			rise := shift.X*slopeX + shift.Z*slopeZ
			center += rise
			l.target.Y += rise
			// While IK blends in, part of the recorded swing still follows level ground. Carry the uphill heel over the remaining rise until touchdown.
			if phase < 0 && center > 0 {
				l.target.Y += center * (1 - support) * a.runBlend
			}
			// Project both ends of a banked running shoe onto the sampled plane without additional terrain queries.
			for _, z := range [...]float32{-.065, .155} {
				offset := l.rotation.RotateVec3(math3d.Vec3{Y: -sole, Z: z})
				h := center + offset.X*slopeX + offset.Z*slopeZ
				l.target.Y = max(l.target.Y, h-offset.Y)
			}
		}
		if edge {
			for _, probe := range [...]math3d.Vec3{{Z: -.065}, {}, {Z: .065}, {Z: .155}, {X: .067}, {X: -.067}} {
				probe.Y = -sole
				offset := l.rotation.RotateVec3(probe)
				h := sample(offset.X, offset.Z)
				if h >= -.32 && h <= .32 {
					l.target.Y = max(l.target.Y, h-offset.Y)
				}
			}
		}
		// Keep hard support on ascent but ease off the last tread in world space as the ankle clears its edge.
		if contact.onEdge {
			previous := (contact.supportY - root[13]) / scale
			if excess := previous - l.target.Y; excess > .001 && excess < .32 {
				l.target.Y += excess * float32(math.Exp(-28*float64(dt)))
				edge = true
			}
		}
		contact.onEdge = edge
		contact.supportY = root[13] + l.target.Y*scale
		l.target.Y += contact.stepLift
		// Clear the trailing toe as the planted ankle releases into its recorded arc. The extra lift vanishes at full and zero contact.
		if forward.Y < 0 && !a.turn.ready && !push && speed > .25 && speed <= 3 {
			if contact.planted {
				release := contact.release.Len() / scale
				contact.toeLift = min(.025, .4*release, .4*float32(math.Abs(float64(contact.twist))))
			}
			l.target.Y += contact.toeLift * 4 * l.weight * (1 - l.weight)
		} else {
			contact.toeLift = 0
		}
		reach := l.thigh.Pos.Sub(l.knee.Pos).Len() + l.knee.Pos.Sub(l.ankle.Pos).Len() - .003
		d := l.target.Sub(l.thigh.Pos)
		vertical := float32(math.Sqrt(float64(max(0, reach*reach-d.X*d.X-d.Z*d.Z))))
		drop = max(drop, l.weight*(-d.Y-vertical))
	}
	if a.turn.ready && a.turn.phase >= 1 {
		a.turn.lag[a.turn.swing] = 0
		a.turn.swing = -1
		a.turn.phase = 0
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
		footRot := l.rotation
		for j, rotation := range [3]math3d.Quat{hips.Rot.Inverse().Mul(thighRot), thighRot.Inverse().Mul(shinRot), shinRot.Inverse().Mul(footRot)} {
			joint := &joints[j]
			joint.Rot = joint.Rot.Slerp(rotation.Norm(), l.weight)
		}
	}
}

// StepPhase aligns the bundled motion captures to left contact at zero and right contact at half a cycle.
func (a *VRMAnimator) StepPhase() float32 {
	strike := float32(.75)
	if a.mocap != nil && a.mocap.clipWalk != nil {
		// Ankle descent reaches the ground later in the jog and sprint cycles.
		strike = .72 + .18*clamp01((a.speedFilt-1.65)/2.55)
	}
	phase := a.locoPhase + 1 - strike
	return phase - float32(math.Floor(float64(phase)))
}

// StepPhase aligns the procedural leg swing to the low points of the hip bounce.
func (a *Animator) StepPhase() float32 {
	phase := a.walkPhase/(2*math.Pi) + .25
	return phase - float32(math.Floor(float64(phase)))
}
