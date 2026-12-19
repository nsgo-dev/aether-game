package toonchar

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/anim3d"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// MountJointCount is the fixed skeletal bone budget shared across all 5 animated mounts.
const MountJointCount = 12

// Quadruped mount bone indices (Mount 1: Armored Charger, Mount 2: Frostmane Alpha Wolf).
const (
	MountBoneBody  = 0
	MountBoneNeck  = 1
	MountBoneHead  = 2
	MountBoneFLUp  = 3
	MountBoneFLLow = 4
	MountBoneFRUp  = 5
	MountBoneFRLow = 6
	MountBoneBLUp  = 7
	MountBoneBLLow = 8
	MountBoneBRUp  = 9
	MountBoneBRLow = 10
	MountBoneTail  = 11
)

// Avian phoenix mount bone indices (Mount 5: Astral Phoenix).
const (
	PhoenixBoneBody     = 0
	PhoenixBoneNeck     = 1
	PhoenixBoneHead     = 2
	PhoenixBoneWingLIn  = 3
	PhoenixBoneWingLOut = 4
	PhoenixBoneWingRIn  = 5
	PhoenixBoneWingROut = 6
	PhoenixBoneTailMid  = 7
	PhoenixBoneTailTip  = 8
)

// Broom mount bone indices (Mount 3: Starlight Broom).
const (
	BroomBoneBody     = 0
	BroomBoneLantern  = 1
	BroomBoneBristles = 2
)

// NewMountRig builds the hierarchical rest-pose skeleton and inverse bind matrices for mountID (1..5).
func NewMountRig(mountID uint8) *RigBundle {
	var pos [MountJointCount]math3d.Vec3
	var parent [MountJointCount]int
	for i := range parent {
		parent[i] = MountBoneBody
	}
	parent[MountBoneBody] = -1

	switch mountID {
	case 1: // Armored Royal Charger: bounds X[-0.29,0.29] Y[0,1.82] Z[-1.03,1.03]
		pos[MountBoneBody] = math3d.Vec3{X: 0, Y: 1.06, Z: -0.18}
		pos[MountBoneNeck] = math3d.Vec3{X: 0, Y: 1.16, Z: 0.34}
		pos[MountBoneHead] = math3d.Vec3{X: 0, Y: 1.54, Z: 0.68}
		pos[MountBoneFLUp] = math3d.Vec3{X: 0.15, Y: 0.90, Z: 0.24}
		pos[MountBoneFLLow] = math3d.Vec3{X: 0.15, Y: 0.48, Z: 0.21}
		pos[MountBoneFRUp] = math3d.Vec3{X: -0.15, Y: 0.90, Z: 0.24}
		pos[MountBoneFRLow] = math3d.Vec3{X: -0.15, Y: 0.48, Z: 0.21}
		pos[MountBoneBLUp] = math3d.Vec3{X: 0.17, Y: 0.92, Z: -0.66}
		pos[MountBoneBLLow] = math3d.Vec3{X: 0.17, Y: 0.46, Z: -0.74}
		pos[MountBoneBRUp] = math3d.Vec3{X: -0.17, Y: 0.92, Z: -0.66}
		pos[MountBoneBRLow] = math3d.Vec3{X: -0.17, Y: 0.46, Z: -0.74}
		pos[MountBoneTail] = math3d.Vec3{X: 0, Y: 1.08, Z: -0.94}
		parent[MountBoneHead] = MountBoneNeck
		parent[MountBoneFLLow] = MountBoneFLUp
		parent[MountBoneFRLow] = MountBoneFRUp
		parent[MountBoneBLLow] = MountBoneBLUp
		parent[MountBoneBRLow] = MountBoneBRUp

	case 2: // Frostmane Alpha Wolf: bounds X[-0.28,0.28] Y[0,1.24] Z[-1.64,1.64]
		pos[MountBoneBody] = math3d.Vec3{X: 0, Y: 0.78, Z: 0.08}
		pos[MountBoneNeck] = math3d.Vec3{X: 0, Y: 0.82, Z: 0.78}
		pos[MountBoneHead] = math3d.Vec3{X: 0, Y: 0.72, Z: 1.18}
		pos[MountBoneFLUp] = math3d.Vec3{X: 0.18, Y: 0.72, Z: 0.62}
		pos[MountBoneFLLow] = math3d.Vec3{X: 0.18, Y: 0.36, Z: 0.74}
		pos[MountBoneFRUp] = math3d.Vec3{X: -0.18, Y: 0.72, Z: 0.62}
		pos[MountBoneFRLow] = math3d.Vec3{X: -0.18, Y: 0.36, Z: 0.74}
		pos[MountBoneBLUp] = math3d.Vec3{X: 0.18, Y: 0.70, Z: -0.36}
		pos[MountBoneBLLow] = math3d.Vec3{X: 0.18, Y: 0.36, Z: -0.46}
		pos[MountBoneBRUp] = math3d.Vec3{X: -0.18, Y: 0.70, Z: -0.36}
		pos[MountBoneBRLow] = math3d.Vec3{X: -0.18, Y: 0.36, Z: -0.46}
		pos[MountBoneTail] = math3d.Vec3{X: 0, Y: 0.76, Z: -0.78}
		parent[MountBoneHead] = MountBoneNeck
		parent[MountBoneFLLow] = MountBoneFLUp
		parent[MountBoneFRLow] = MountBoneFRUp
		parent[MountBoneBLLow] = MountBoneBLUp
		parent[MountBoneBRLow] = MountBoneBRUp

	case 3: // Starlight Broom: bounds X[-0.26,0.26] Y[0,0.55] Z[-1.20,1.20]
		pos[BroomBoneBody] = math3d.Vec3{X: 0, Y: 0.30, Z: 0}
		pos[BroomBoneLantern] = math3d.Vec3{X: 0, Y: 0.38, Z: 0.92}
		pos[BroomBoneBristles] = math3d.Vec3{X: 0, Y: 0.28, Z: -0.46}

	case 5: // Astral Phoenix: bounds X[-1.59,1.59] Y[0,1.04] Z[-1.50,1.50]
		pos[PhoenixBoneBody] = math3d.Vec3{X: 0, Y: 0.45, Z: 0.18}
		pos[PhoenixBoneNeck] = math3d.Vec3{X: 0, Y: 0.56, Z: 0.74}
		pos[PhoenixBoneHead] = math3d.Vec3{X: 0, Y: 0.78, Z: 1.04}
		pos[PhoenixBoneWingLIn] = math3d.Vec3{X: 0.20, Y: 0.46, Z: 0.20}
		pos[PhoenixBoneWingLOut] = math3d.Vec3{X: 0.84, Y: 0.48, Z: 0.04}
		pos[PhoenixBoneWingRIn] = math3d.Vec3{X: -0.20, Y: 0.46, Z: 0.20}
		pos[PhoenixBoneWingROut] = math3d.Vec3{X: -0.84, Y: 0.48, Z: 0.04}
		pos[PhoenixBoneTailMid] = math3d.Vec3{X: 0, Y: 0.44, Z: -0.40}
		pos[PhoenixBoneTailTip] = math3d.Vec3{X: 0, Y: 0.44, Z: -0.94}
		parent[PhoenixBoneHead] = PhoenixBoneNeck
		parent[PhoenixBoneWingLOut] = PhoenixBoneWingLIn
		parent[PhoenixBoneWingROut] = PhoenixBoneWingRIn
		parent[PhoenixBoneTailTip] = PhoenixBoneTailMid

	default: // Flying Greatsword (rigid blade animated via world transform + orbiting rune rings)
		pos[MountBoneBody] = math3d.Vec3{X: 0, Y: 0.06, Z: 0}
	}

	bones := make([]anim3d.BoneDesc, MountJointCount)
	for i := range MountJointCount {
		local := pos[i]
		if parent[i] >= 0 {
			local = pos[i].Sub(pos[parent[i]])
		}
		tr := math3d.TransformIdentity()
		tr.Pos = local
		bones[i] = anim3d.BoneDesc{
			Name:   mountBoneName(i),
			Parent: parent[i],
			Rest:   tr,
		}
	}
	rig, err := anim3d.NewRigFromBones(bones)
	if err != nil {
		panic(err)
	}
	restPose := rig.RestPose()
	restWorld := make([]math3d.Mat4, MountJointCount)
	invBind := make([]math3d.Mat4, MountJointCount)
	computeWorldMatrices(rig, restPose, restWorld)
	for i := range MountJointCount {
		inv, ok := restWorld[i].Inverse()
		if !ok {
			inv = math3d.Mat4Identity()
		}
		invBind[i] = inv
	}
	return &RigBundle{
		Rig:         rig,
		InverseBind: invBind,
		RestWorld:   restWorld,
	}
}

func mountBoneName(i int) string {
	names := [MountJointCount]string{
		"body", "neck", "head",
		"limb_fl_up", "limb_fl_low", "limb_fr_up", "limb_fr_low",
		"limb_bl_up", "limb_bl_low", "limb_br_up", "limb_br_low",
		"tail",
	}
	return names[i]
}

func smoothstep01(edge0, edge1, x float32) float32 {
	if edge0 == edge1 {
		if x >= edge1 {
			return 1
		}
		return 0
	}
	t := (x - edge0) / (edge1 - edge0)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return t * t * (3 - 2*t)
}

// SkinMountVertices computes smooth anatomical 4-bone skinning weights for a normalized
// mount mesh (+Z forward, +Y up, minY=0) so legs, necks, wings, tails, and hanging lanterns
// deform cleanly at real joints without tearing or distorting saddles/stirrups.
func SkinMountVertices(mountID uint8, positions []math3d.Vec3) ([][4]uint16, []math3d.Vec4) {
	joints := make([][4]uint16, len(positions))
	weights := make([]math3d.Vec4, len(positions))

	for i, p := range positions {
		var j [4]uint16
		var w [4]float32
		j[0] = MountBoneBody
		w[0] = 1

		switch mountID {
		case 1: // Armored Royal Charger
			// Keep saddle & hanging stirrups (Z in [-0.42, +0.04]) 100% locked to Body!
			if p.Z > 0.30 && p.Y > 0.88 {
				neckW := smoothstep01(0.30, 0.50, p.Z) * smoothstep01(0.88, 1.06, p.Y)
				headW := smoothstep01(0.62, 0.80, p.Z) * smoothstep01(1.36, 1.54, p.Y)
				wNeck := neckW * (1 - headW)
				wHead := neckW * headW
				wBody := max(float32(0), 1-wNeck-wHead)
				j = [4]uint16{MountBoneBody, MountBoneNeck, MountBoneHead, 0}
				w = [4]float32{wBody, wNeck, wHead, 0}
			} else if p.Z > 0.04 && p.Y < 0.96 {
				legW := smoothstep01(0.96, 0.72, p.Y) * smoothstep01(0.04, 0.14, p.Z)
				lowW := smoothstep01(0.56, 0.40, p.Y)
				upBone, lowBone := uint16(MountBoneFLUp), uint16(MountBoneFLLow)
				if p.X < 0 {
					upBone, lowBone = MountBoneFRUp, MountBoneFRLow
				}
				wUp := legW * (1 - lowW)
				wLow := legW * lowW
				wBody := max(float32(0), 1-wUp-wLow)
				j = [4]uint16{MountBoneBody, upBone, lowBone, 0}
				w = [4]float32{wBody, wUp, wLow, 0}
			} else if p.Z < -0.44 && p.Y < 0.98 {
				legW := smoothstep01(0.98, 0.72, p.Y) * smoothstep01(-0.44, -0.56, p.Z)
				lowW := smoothstep01(0.54, 0.38, p.Y)
				upBone, lowBone := uint16(MountBoneBLUp), uint16(MountBoneBLLow)
				if p.X < 0 {
					upBone, lowBone = MountBoneBRUp, MountBoneBRLow
				}
				wUp := legW * (1 - lowW)
				wLow := legW * lowW
				wBody := max(float32(0), 1-wUp-wLow)
				j = [4]uint16{MountBoneBody, upBone, lowBone, 0}
				w = [4]float32{wBody, wUp, wLow, 0}
			}

		case 2: // Frostmane Alpha Wolf
			if p.Z < -0.76 {
				tw := smoothstep01(-0.76, -0.96, p.Z)
				j = [4]uint16{MountBoneBody, MountBoneTail, 0, 0}
				w = [4]float32{1 - tw, tw, 0, 0}
			} else if p.Z > 0.78 && p.Y > 0.48 {
				neckW := smoothstep01(0.78, 1.00, p.Z) * smoothstep01(0.48, 0.64, p.Y)
				headW := smoothstep01(1.12, 1.32, p.Z)
				wNeck := neckW * (1 - headW)
				wHead := neckW * headW
				wBody := max(float32(0), 1-wNeck-wHead)
				j = [4]uint16{MountBoneBody, MountBoneNeck, MountBoneHead, 0}
				w = [4]float32{wBody, wNeck, wHead, 0}
			} else if p.Z > 0.28 && p.Z < 1.15 && p.Y < 0.76 {
				legW := smoothstep01(0.76, 0.56, p.Y) * smoothstep01(0.28, 0.44, p.Z)
				lowW := smoothstep01(0.44, 0.28, p.Y)
				upBone, lowBone := uint16(MountBoneFLUp), uint16(MountBoneFLLow)
				if p.X < 0 {
					upBone, lowBone = MountBoneFRUp, MountBoneFRLow
				}
				wUp := legW * (1 - lowW)
				wLow := legW * lowW
				wBody := max(float32(0), 1-wUp-wLow)
				j = [4]uint16{MountBoneBody, upBone, lowBone, 0}
				w = [4]float32{wBody, wUp, wLow, 0}
			} else if p.Z < -0.10 && p.Z >= -0.82 && p.Y < 0.74 {
				legW := smoothstep01(0.74, 0.52, p.Y) * smoothstep01(-0.10, -0.24, p.Z)
				lowW := smoothstep01(0.42, 0.26, p.Y)
				upBone, lowBone := uint16(MountBoneBLUp), uint16(MountBoneBLLow)
				if p.X < 0 {
					upBone, lowBone = MountBoneBRUp, MountBoneBRLow
				}
				wUp := legW * (1 - lowW)
				wLow := legW * lowW
				wBody := max(float32(0), 1-wUp-wLow)
				j = [4]uint16{MountBoneBody, upBone, lowBone, 0}
				w = [4]float32{wBody, wUp, wLow, 0}
			}

		case 3: // Starlight Broom
			if p.Z > 0.84 && p.Y < 0.36 {
				lw := smoothstep01(0.84, 0.94, p.Z) * smoothstep01(0.36, 0.26, p.Y)
				j = [4]uint16{BroomBoneBody, BroomBoneLantern, 0, 0}
				w = [4]float32{1 - lw, lw, 0, 0}
			} else if p.Z < -0.44 {
				bw := smoothstep01(-0.44, -0.72, p.Z)
				j = [4]uint16{BroomBoneBody, BroomBoneBristles, 0, 0}
				w = [4]float32{1 - bw, bw, 0, 0}
			}

		case 5: // Astral Phoenix
			absX := p.X
			if absX < 0 {
				absX = -absX
			}
			if absX > 0.18 && p.Z > -0.75 {
				wingW := smoothstep01(0.18, 0.38, absX)
				outW := smoothstep01(0.72, 1.05, absX)
				inBone, outBone := uint16(PhoenixBoneWingLIn), uint16(PhoenixBoneWingLOut)
				if p.X < 0 {
					inBone, outBone = PhoenixBoneWingRIn, PhoenixBoneWingROut
				}
				wIn := wingW * (1 - outW)
				wOut := wingW * outW
				wBody := max(float32(0), 1-wIn-wOut)
				j = [4]uint16{PhoenixBoneBody, inBone, outBone, 0}
				w = [4]float32{wBody, wIn, wOut, 0}
			} else if p.Z < -0.34 {
				midW := smoothstep01(-0.34, -0.58, p.Z)
				tipW := smoothstep01(-0.84, -1.16, p.Z)
				wMid := midW * (1 - tipW)
				wTip := midW * tipW
				wBody := max(float32(0), 1-wMid-wTip)
				j = [4]uint16{PhoenixBoneBody, PhoenixBoneTailMid, PhoenixBoneTailTip, 0}
				w = [4]float32{wBody, wMid, wTip, 0}
			} else if p.Z > 0.68 {
				neckW := smoothstep01(0.68, 0.88, p.Z)
				headW := smoothstep01(0.96, 1.14, p.Z)
				wNeck := neckW * (1 - headW)
				wHead := neckW * headW
				wBody := max(float32(0), 1-wNeck-wHead)
				j = [4]uint16{PhoenixBoneBody, PhoenixBoneNeck, PhoenixBoneHead, 0}
				w = [4]float32{wBody, wNeck, wHead, 0}
			}
		}

		sum := w[0] + w[1] + w[2] + w[3]
		if sum <= 1e-6 {
			j = [4]uint16{MountBoneBody, 0, 0, 0}
			w = [4]float32{1, 0, 0, 0}
		} else {
			inv := 1 / sum
			w[0] *= inv
			w[1] *= inv
			w[2] *= inv
			w[3] *= inv
		}
		joints[i] = j
		weights[i] = math3d.Vec4{X: w[0], Y: w[1], Z: w[2], W: w[3]}
	}
	return joints, weights
}

// MountAnimator evaluates per-frame skeletal gallop, wing-flap, tail-wave, and pendulum
// animations for any summoned mount, returning world-space skinning matrices.
type MountAnimator struct {
	rigs      [6]*RigBundle
	poses     [6]anim3d.Pose
	worldBuf  [MountJointCount]math3d.Mat4
	skinBuf   [MountJointCount]math3d.Mat4
	stridePh  float32
	wingPh    float32
	moveBlend float32
	airBlend  float32
}

// NewMountAnimator allocates a reusable per-peer mount skeletal animator.
func NewMountAnimator() *MountAnimator {
	a := &MountAnimator{}
	for id := uint8(1); id <= 5; id++ {
		a.rigs[id] = NewMountRig(id)
		a.poses[id] = a.rigs[id].Rig.RestPose()
	}
	return a
}

// Update advances skeletal mount animation and writes world-space skinning matrices for mountID (1..5).
func (a *MountAnimator) Update(
	mountID uint8,
	dt time.Duration,
	mountWorld math3d.Mat4,
	speed float32,
	yawVel float32,
	airborne bool,
	elapsedSec float32,
) []math3d.Mat4 {
	if mountID < 1 || mountID > 5 {
		mountID = 1
	}
	dtSec := float32(dt.Seconds())
	if dtSec < 0 {
		dtSec = 0
	}
	if dtSec > 0.08 {
		dtSec = 0.08
	}

	targetMove := clamp01((speed - 0.15) / 1.4)
	targetAir := float32(0)
	if airborne {
		targetAir = 1
	}
	if dtSec <= 0 {
		a.moveBlend = targetMove
		a.airBlend = targetAir
	} else {
		a.moveBlend += (targetMove - a.moveBlend) * clamp01(dtSec*10)
		a.airBlend += (targetAir - a.airBlend) * clamp01(dtSec*12)
	}

	// Synchronize quadruped gallop frequency cleanly with real travel speed.
	strideHz := float32(1.45) + clampRange(speed*0.18, 0, 1.55)
	a.stridePh += dtSec * strideHz * 2 * math.Pi
	wingHz := float32(0.95) + a.moveBlend*0.72
	a.wingPh += dtSec * wingHz * 2 * math.Pi

	rig := a.rigs[mountID]
	rest := rig.Rig.RestPose()
	pose := a.poses[mountID]
	copy(pose.Joints, rest.Joints)

	turnSwing := clampRange(yawVel*0.18, -0.35, 0.35)

	switch mountID {
	case 1, 2: // Quadruped Warhorse & Frostmane Alpha Wolf
		ph := a.stridePh
		if dtSec == 0 {
			ph = elapsedSec * 12.0
		}
		mb := a.moveBlend
		ab := a.airBlend
		groundMove := mb * (1 - ab*0.85)

		// Idle breathing & head alertness + gallop spine rock
		breath := float32(math.Sin(float64(elapsedSec * 2.2)))
		idleLook := float32(math.Sin(float64(elapsedSec*0.85))) * 0.12 * (1 - mb)
		gallopWave := float32(math.Sin(float64(ph)))

		pose.Joints[MountBoneBody].Pos.Y += 0.012*breath*(1-mb) + 0.035*float32(math.Abs(float64(gallopWave)))*groundMove
		pose.Joints[MountBoneBody].Rot = stanceAxisQ(0.055*gallopWave*groundMove-0.16*ab, 0, 0)

		neckPitch := 0.05*breath*(1-mb) + 0.14*float32(math.Sin(float64(ph-0.65)))*groundMove
		if mountID == 2 {
			// Wolf lowers neck slightly into predatory sprint posture
			neckPitch += 0.12 * groundMove
		}
		pose.Joints[MountBoneNeck].Rot = stanceAxisQ(neckPitch, idleLook*0.5-turnSwing*0.45, 0)
		pose.Joints[MountBoneHead].Rot = stanceAxisQ(-neckPitch*0.65+0.04*float32(math.Cos(float64(elapsedSec*1.9))), idleLook-turnSwing*0.55, 0)

		// Asymmetric 4-beat gallop phase offsets: FL leads, FR follows +0.26 cycle, hind pair lags ~0.48 cycle.
		frontLeg := func(phaseOff float32, upIdx, lowIdx int) {
			p := float64(ph + phaseOff)
			s := float32(math.Sin(p))
			c := float32(math.Cos(p))
			// Upper thigh swings forward (-X) and pushes back (+X)
			upRx := -0.62*s*groundMove - 0.72*ab
			// Knee tucks sharply (+X) during forward swing recovery (c > 0), extends straight before landing
			tuck := max(float32(0), c+0.15)
			lowRx := 0.96*tuck*groundMove + 1.08*ab
			// Subtle idle hoof shift on front-right occasionally
			if upIdx == MountBoneFRUp && mb < 0.05 {
				paw := max(float32(0), float32(math.Sin(float64(elapsedSec*1.1))-0.82)*5.0)
				upRx -= 0.18 * paw
				lowRx += 0.28 * paw
			}
			pose.Joints[upIdx].Rot = stanceAxisQ(upRx, 0, 0)
			pose.Joints[lowIdx].Rot = stanceAxisQ(lowRx, 0, 0)
		}
		hindLeg := func(phaseOff float32, upIdx, lowIdx int) {
			p := float64(ph + phaseOff)
			s := float32(math.Sin(p))
			c := float32(math.Cos(p))
			upRx := -0.56*s*groundMove + 0.52*ab
			tuck := max(float32(0), c+0.10)
			lowRx := 0.72*tuck*groundMove - 0.22*ab
			pose.Joints[upIdx].Rot = stanceAxisQ(upRx, 0, 0)
			pose.Joints[lowIdx].Rot = stanceAxisQ(lowRx, 0, 0)
		}

		frontLeg(0.0, MountBoneFLUp, MountBoneFLLow)
		frontLeg(1.55, MountBoneFRUp, MountBoneFRLow)
		hindLeg(3.15, MountBoneBLUp, MountBoneBLLow)
		hindLeg(4.45, MountBoneBRUp, MountBoneBRLow)

		// Dynamic wolf/horse tail wag at idle + rhythmic stream when running
		tailWag := float32(math.Sin(float64(elapsedSec*3.2)))*0.18*(1-mb*0.5) + turnSwing*0.85
		tailPitch := 0.16*groundMove + 0.12*float32(math.Sin(float64(ph-1.0)))*groundMove
		pose.Joints[MountBoneTail].Rot = stanceAxisQ(tailPitch, tailWag, 0)

	case 3: // Starlight Broom: dynamic front hanging lantern pendulum + quivering broom bristles
		swayX := 0.08*float32(math.Sin(float64(elapsedSec*2.6))) + 0.42*a.moveBlend
		swayZ := 0.10*float32(math.Cos(float64(elapsedSec*1.9))) + turnSwing*1.15
		pose.Joints[BroomBoneLantern].Rot = stanceAxisQ(swayX, 0, swayZ)

		bristlePitch := 0.06*float32(math.Sin(float64(elapsedSec*6.5)))*(0.35+0.65*a.moveBlend) - 0.08*a.moveBlend
		bristleYaw := 0.05*float32(math.Cos(float64(elapsedSec*4.8)))*(0.3+0.7*a.moveBlend) + turnSwing*0.65
		pose.Joints[BroomBoneBristles].Rot = stanceAxisQ(bristlePitch, bristleYaw, 0)

	case 5: // Astral Phoenix: majestic 2-stage wing beats + flowing ribbon tail waves
		wp := a.wingPh
		if dtSec == 0 {
			wp = elapsedSec * 6.2
		}
		mb := a.moveBlend
		// Inner wing beats strongly up (+) and down (-); outer wingtip trails by 0.85 rad for feathered whip!
		flapAmp := float32(0.46) + 0.18*mb
		inFlap := float32(math.Sin(float64(wp))) * flapAmp
		outFlap := float32(math.Sin(float64(wp-0.88))) * (flapAmp * 0.78)
		wingSweepY := -0.14*mb + 0.08*float32(math.Cos(float64(wp)))

		// Aerodynamic body lift peaks on downstroke (opposite to wing height)
		pose.Joints[PhoenixBoneBody].Pos.Y += -0.055 * float32(math.Sin(float64(wp)))
		pose.Joints[PhoenixBoneBody].Rot = stanceAxisQ(0.06*float32(math.Cos(float64(wp)))+0.08*mb, 0, 0)

		// Regal head stays level and poised
		pose.Joints[PhoenixBoneNeck].Rot = stanceAxisQ(-0.04*float32(math.Cos(float64(wp))), -turnSwing*0.45, 0)
		pose.Joints[PhoenixBoneHead].Rot = stanceAxisQ(0.03*float32(math.Sin(float64(wp))), -turnSwing*0.35, 0)

		// Left wing (+X): +Z lifts up, -Z beats down; Right wing (-X): mirrored
		pose.Joints[PhoenixBoneWingLIn].Rot = stanceAxisQ(0.08*float32(math.Cos(float64(wp))), wingSweepY, inFlap)
		pose.Joints[PhoenixBoneWingLOut].Rot = stanceAxisQ(0, -0.08*mb, outFlap)

		pose.Joints[PhoenixBoneWingRIn].Rot = stanceAxisQ(0.08*float32(math.Cos(float64(wp))), -wingSweepY, -inFlap)
		pose.Joints[PhoenixBoneWingROut].Rot = stanceAxisQ(0, 0.08*mb, -outFlap)

		// Flowing peacock-phoenix tail ribbons wave with travelling phase lag
		tail1 := 0.16*float32(math.Sin(float64(wp-1.1))) + 0.05
		tail2 := 0.24 * float32(math.Sin(float64(wp-2.1)))
		pose.Joints[PhoenixBoneTailMid].Rot = stanceAxisQ(tail1, turnSwing*0.75, 0)
		pose.Joints[PhoenixBoneTailTip].Rot = stanceAxisQ(tail2, turnSwing*0.95, 0)
	}

	computeWorldMatrices(rig.Rig, pose, a.worldBuf[:])
	for i := range MountJointCount {
		a.worldBuf[i] = mountWorld.Mul(a.worldBuf[i])
		a.skinBuf[i] = a.worldBuf[i].Mul(rig.InverseBind[i])
	}
	return a.skinBuf[:]
}
