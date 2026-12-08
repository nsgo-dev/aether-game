package toonchar

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// Joint indices of the 16-bone stylized anime character skeleton.
const (
	JointHips   = 0
	JointSpine  = 1
	JointChest  = 2
	JointNeck   = 3
	JointHead   = 4
	JointHairL1 = 5
	JointHairL2 = 6
	JointHairR1 = 7
	JointHairR2 = 8
	JointCape1  = 9
	JointCape2  = 10
	JointArmL   = 11
	JointArmR   = 12
	JointWeapon = 13
	JointLegL   = 14
	JointLegR   = 15
	JointCount  = 16
)

// RigBundle holds the immutable anime skeleton and precomputed inverse bind matrices.
type RigBundle struct {
	Rig         *anim3d.Rig
	InverseBind []math3d.Mat4
	RestWorld   []math3d.Mat4
}

// CharacterMeshes holds the four skinned submeshes for one playable class.
type CharacterMeshes struct {
	Body   render3d.SkinnedMesh
	Hair   render3d.SkinnedMesh
	Face   render3d.SkinnedMesh
	Weapon render3d.SkinnedMesh
}

// AnimState describes the per-frame locomotion and combat animation inputs.
type AnimState struct {
	Speed   float32 // horizontal movement speed in m/s
	Casting bool
	Down    bool
	Time    float32 // monotonic elapsed seconds
}

// Animator evaluates procedural character poses layered with anim3d.SpringBones
// secondary physics for hair twin-tails and cape cloth.
type Animator struct {
	bundle    *RigBundle
	springs   *anim3d.SpringBones
	walkPhase float32
	runBlend  float32
	castBlend float32
	worldBuf  []math3d.Mat4
	skinBuf   []math3d.Mat4
}

// NewAnimeRig constructs the 16-bone humanoid skeleton with hair and cape chains.
func NewAnimeRig() (*RigBundle, error) {
	t := func(x, y, z float32) math3d.Transform {
		tr := math3d.TransformIdentity()
		tr.Pos = math3d.Vec3{X: x, Y: y, Z: z}
		return tr
	}
	bones := []anim3d.BoneDesc{
		{Name: "hips", Parent: -1, Rest: t(0, 0.86, 0)},
		{Name: "spine", Parent: JointHips, Rest: t(0, 0.22, 0)},
		{Name: "chest", Parent: JointSpine, Rest: t(0, 0.26, 0)},
		{Name: "neck", Parent: JointChest, Rest: t(0, 0.16, 0)},
		{Name: "head", Parent: JointNeck, Rest: t(0, 0.16, 0)},

		// Secondary-motion twin-tail hair chains attached behind the head.
		{Name: "hair_l1", Parent: JointHead, Rest: t(-0.24, 0.06, -0.14)},
		{Name: "hair_l2", Parent: JointHairL1, Rest: t(-0.08, -0.28, -0.06)},
		{Name: "hair_r1", Parent: JointHead, Rest: t(0.24, 0.06, -0.14)},
		{Name: "hair_r2", Parent: JointHairR1, Rest: t(0.08, -0.28, -0.06)},

		// Secondary-motion cape chain attached to the upper back.
		{Name: "cape_1", Parent: JointChest, Rest: t(0, 0.04, -0.20)},
		{Name: "cape_2", Parent: JointCape1, Rest: t(0, -0.36, -0.06)},

		// Limbs and right-hand weapon mount.
		{Name: "arm_l", Parent: JointChest, Rest: t(-0.26, 0.08, 0)},
		{Name: "arm_r", Parent: JointChest, Rest: t(0.26, 0.08, 0)},
		{Name: "weapon", Parent: JointArmR, Rest: t(0.11, -0.42, 0.14)},
		{Name: "leg_l", Parent: JointHips, Rest: t(-0.12, -0.06, 0)},
		{Name: "leg_r", Parent: JointHips, Rest: t(0.12, -0.06, 0)},
	}

	rig, err := anim3d.NewRigFromBones(bones)
	if err != nil {
		return nil, fmt.Errorf("toonchar: build anime rig: %w", err)
	}

	restPose := rig.RestPose()
	restWorld := make([]math3d.Mat4, JointCount)
	invBind := make([]math3d.Mat4, JointCount)
	computeWorldMatrices(rig, restPose, restWorld)
	for i := range JointCount {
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
	}, nil
}

// NewAnimator creates a per-character animation & spring-bone solver.
func NewAnimator(bundle *RigBundle) *Animator {
	gravity := math3d.Vec3{Y: -9.8}
	springs := anim3d.NewSpringBones(bundle.Rig,
		anim3d.SpringChain{
			Name:      "hair_left",
			Root:      "hair_l1",
			Tip:       "hair_l2",
			Stiffness: 0.45,
			Drag:      0.38,
			Gravity:   gravity,
			Radius:    0.08,
		},
		anim3d.SpringChain{
			Name:      "hair_right",
			Root:      "hair_r1",
			Tip:       "hair_r2",
			Stiffness: 0.45,
			Drag:      0.38,
			Gravity:   gravity,
			Radius:    0.08,
		},
		anim3d.SpringChain{
			Name:      "cape",
			Root:      "cape_1",
			Tip:       "cape_2",
			Stiffness: 0.35,
			Drag:      0.32,
			Gravity:   gravity,
			Radius:    0.10,
		},
	)
	springs.AddCollider(anim3d.SphereCollider{
		Bone:   "chest",
		Offset: math3d.Vec3{Y: -0.04, Z: 0.02},
		Radius: 0.24,
	})
	springs.SetWind(math3d.Vec3{X: 0.7, Y: 0.1, Z: -1.1})

	return &Animator{
		bundle:   bundle,
		springs:  springs,
		worldBuf: make([]math3d.Mat4, JointCount),
		skinBuf:  make([]math3d.Mat4, JointCount),
	}
}

// Evaluate advances the character pose and spring-bone physics for dt, returning
// the local-space skinning matrices (ready for GPUSkinPalette.UpdateWithTransform)
// and the world-space head forward/right vectors for anime face SDF shading.
func (a *Animator) Evaluate(st AnimState, worldMat math3d.Mat4, dt time.Duration) (joints []math3d.Mat4, headForward, headRight math3d.Vec3) {
	dtSec := float32(dt.Seconds())
	if dtSec <= 0 || dtSec > 0.1 {
		dtSec = 1.0 / 60.0
	}

	targetRun := float32(0)
	if st.Speed > 0.35 && !st.Down {
		targetRun = min(1.0, st.Speed/7.0)
	}
	targetCast := float32(0)
	if st.Casting && !st.Down {
		targetCast = 1.0
	}
	blendRate := min(1.0, dtSec*10.0)
	a.runBlend += (targetRun - a.runBlend) * blendRate
	a.castBlend += (targetCast - a.castBlend) * blendRate
	if a.runBlend > 0.02 {
		a.walkPhase += dtSec * (7.5 + 3.5*a.runBlend)
	}

	pose := a.bundle.Rig.RestPose()

	if st.Down {
		pose.Joints[JointHips].Pos.Y -= 0.56
		pose.Joints[JointHips].Rot = math3d.QuatFromEuler(-1.25, 0, 0.25)
		pose.Joints[JointHead].Rot = math3d.QuatFromEuler(0.45, 0, 0)
	} else {
		// Gentle breathing idle motion.
		breath := float32(math.Sin(float64(st.Time * 2.6)))
		pose.Joints[JointHips].Pos.Y += breath * 0.018
		pose.Joints[JointChest].Rot = math3d.QuatFromEuler(breath*0.03, 0, 0)

		// Locomotion swing for legs, arms, hips bounce, and forward lean.
		if a.runBlend > 0.01 {
			swing := float32(math.Sin(float64(a.walkPhase))) * a.runBlend
			bounce := float32(math.Abs(math.Cos(float64(a.walkPhase)))) * 0.06 * a.runBlend
			pose.Joints[JointHips].Pos.Y += bounce
			pose.Joints[JointSpine].Rot = math3d.QuatFromEuler(0.18*a.runBlend, -swing*0.08, 0)
			pose.Joints[JointLegL].Rot = math3d.QuatFromEuler(swing*0.72, 0, 0)
			pose.Joints[JointLegR].Rot = math3d.QuatFromEuler(-swing*0.72, 0, 0)
			pose.Joints[JointArmL].Rot = math3d.QuatFromEuler(-swing*0.58, 0, 0.14)
			pose.Joints[JointArmR].Rot = math3d.QuatFromEuler(swing*0.58, 0, -0.14)
		} else {
			pose.Joints[JointArmL].Rot = math3d.QuatFromEuler(0.06, 0, 0.18+breath*0.03)
			pose.Joints[JointArmR].Rot = math3d.QuatFromEuler(-0.08, 0, -0.18-breath*0.03)
		}

		// Spell casting upper-body flourish: raise casting arm and tilt head upward.
		if a.castBlend > 0.01 {
			pulse := float32(math.Sin(float64(st.Time * 10.0)))
			castArmR := math3d.QuatFromEuler(-1.35+pulse*0.12, -0.25, -0.30)
			castArmL := math3d.QuatFromEuler(-0.95-pulse*0.08, 0.25, 0.30)
			pose.Joints[JointArmR].Rot = pose.Joints[JointArmR].Rot.Slerp(castArmR, a.castBlend)
			pose.Joints[JointArmL].Rot = pose.Joints[JointArmL].Rot.Slerp(castArmL, a.castBlend)
			pose.Joints[JointHead].Rot = math3d.QuatFromEuler(-0.10*a.castBlend, 0, 0)
		}
	}

	// Solve secondary hair twin-tails and cape cloth physics in world space.
	a.springs.SetWind(math3d.Vec3{
		X: 0.7 + 0.45*float32(math.Sin(float64(st.Time*1.7))),
		Y: 0.05,
		Z: -1.1 + 0.35*float32(math.Cos(float64(st.Time*1.3))),
	})
	pose = a.springs.Apply(pose, worldMat, dtSec)

	computeWorldMatrices(a.bundle.Rig, pose, a.worldBuf)
	for i := range JointCount {
		a.skinBuf[i] = a.worldBuf[i].Mul(a.bundle.InverseBind[i])
	}

	headWorld := worldMat.Mul(a.worldBuf[JointHead])
	headForward = headWorld.TransformDir(math3d.Vec3{Z: 1}).Norm()
	headRight = headWorld.TransformDir(math3d.Vec3{X: 1}).Norm()
	return a.skinBuf, headForward, headRight
}

func computeWorldMatrices(rig *anim3d.Rig, pose anim3d.Pose, dst []math3d.Mat4) {
	for i := range rig.JointCount() {
		local := pose.Joints[i].ToMat4()
		parent := rig.Parent(i)
		if parent >= 0 {
			dst[i] = dst[parent].Mul(local)
		} else {
			dst[i] = local
		}
	}
}

// BuildCharacterMeshes builds the four skinned submeshes (body+cape, anime hair
// with twin-tails, anime face for SDF shading, and role weapon) bound to the
// 16-bone skeleton rest pose.
func BuildCharacterMeshes(bundle *RigBundle, classIdx uint8) CharacterMeshes {
	var body, hair, weapon skinnedBuilder

	// Helper returning bind-pose joint position.
	jpos := func(idx int) math3d.Vec3 {
		return bundle.RestWorld[idx].TransformPoint(math3d.Vec3{})
	}

	hips := jpos(JointHips)
	chest := jpos(JointChest)
	head := jpos(JointHead)
	armL := jpos(JointArmL)
	armR := jpos(JointArmR)
	legL := jpos(JointLegL)
	legR := jpos(JointLegR)
	cape1 := jpos(JointCape1)
	cape2 := jpos(JointCape2)
	hairL1 := jpos(JointHairL1)
	hairL2 := jpos(JointHairL2)
	hairR1 := jpos(JointHairR1)
	hairR2 := jpos(JointHairR2)
	weap := jpos(JointWeapon)

	// --- Body: sculpted anime proportions (tapered torso, flared pleated skirt, rounded limbs, flowing cape) ---
	// Slender neck & upper torso.
	body.addTaperedCylinder(hips.Add(math3d.Vec3{Y: -0.02}), hips.Add(math3d.Vec3{Y: 0.24}), 0.16, 0.135, 1.0, 0.76, 12, JointSpine)
	body.addTaperedCylinder(chest.Add(math3d.Vec3{Y: -0.14}), chest.Add(math3d.Vec3{Y: 0.13}), 0.145, 0.195, 1.0, 0.74, 12, JointChest)
	body.addTaperedCylinder(chest.Add(math3d.Vec3{Y: 0.11}), chest.Add(math3d.Vec3{Y: 0.24}), 0.085, 0.068, 1.0, 1.0, 10, JointNeck)
	// Rounded shoulder pauldrons / puffed sleeves.
	body.addSphere(armL.Add(math3d.Vec3{X: 0.01, Y: -0.01}), math3d.Vec3{X: 0.095, Y: 0.09, Z: 0.095}, 8, 10, JointArmL)
	body.addSphere(armR.Add(math3d.Vec3{X: -0.01, Y: -0.01}), math3d.Vec3{X: 0.095, Y: 0.09, Z: 0.095}, 8, 10, JointArmR)
	// Flared anime coat / pleated skirt around hips.
	body.addTaperedCylinder(hips.Add(math3d.Vec3{Y: -0.26}), hips.Add(math3d.Vec3{Y: 0.02}), 0.30, 0.165, 1.0, 0.84, 14, JointHips)
	// Tapered sleeves / arms with subtle cuff flare.
	body.addTaperedCylinder(armL.Add(math3d.Vec3{X: -0.04, Y: -0.44}), armL.Add(math3d.Vec3{X: -0.01, Y: -0.02}), 0.056, 0.072, 1.0, 1.0, 10, JointArmL)
	body.addTaperedCylinder(armR.Add(math3d.Vec3{X: 0.04, Y: -0.44}), armR.Add(math3d.Vec3{X: 0.01, Y: -0.02}), 0.056, 0.072, 1.0, 1.0, 10, JointArmR)
	// Slender anime legs & cuffed riding boots.
	body.addTaperedCylinder(legL.Add(math3d.Vec3{Y: -0.76}), legL.Add(math3d.Vec3{Y: -0.02}), 0.064, 0.086, 1.0, 1.05, 10, JointLegL)
	body.addTaperedCylinder(legR.Add(math3d.Vec3{Y: -0.76}), legR.Add(math3d.Vec3{Y: -0.02}), 0.064, 0.086, 1.0, 1.05, 10, JointLegR)
	body.addSphere(legL.Add(math3d.Vec3{Y: -0.75, Z: 0.04}), math3d.Vec3{X: 0.072, Y: 0.055, Z: 0.11}, 6, 8, JointLegL)
	body.addSphere(legR.Add(math3d.Vec3{Y: -0.75, Z: 0.04}), math3d.Vec3{X: 0.072, Y: 0.055, Z: 0.11}, 6, 8, JointLegR)
	// Flowing tapered two-segment cape driven by SpringBones (cape_1 -> cape_2).
	body.addTaperedCylinder(cape1.Add(math3d.Vec3{Y: -0.34, Z: -0.05}), cape1.Add(math3d.Vec3{Y: 0.02, Z: 0.0}), 0.25, 0.18, 1.0, 0.22, 10, JointCape1)
	body.addTaperedCylinder(cape2.Add(math3d.Vec3{Y: -0.36, Z: -0.05}), cape2.Add(math3d.Vec3{Y: 0.02, Z: 0.0}), 0.30, 0.24, 1.0, 0.18, 10, JointCape2)

	// --- Hair: sculpted anime hair dome, tapering layered bangs, and flowing twin-tails ---
	hair.addSphere(head.Add(math3d.Vec3{Y: 0.06, Z: -0.03}), math3d.Vec3{X: 0.245, Y: 0.23, Z: 0.245}, 12, 16, JointHead)
	// Back hair bob skirt framing the neck.
	hair.addTaperedCylinder(head.Add(math3d.Vec3{Y: -0.18, Z: -0.10}), head.Add(math3d.Vec3{Y: 0.08, Z: -0.06}), 0.22, 0.23, 1.0, 0.68, 12, JointHead)
	// Sculpted tapered side bangs framing the anime face.
	hair.addTaperedCylinder(head.Add(math3d.Vec3{X: -0.18, Y: -0.16, Z: 0.11}), head.Add(math3d.Vec3{X: -0.15, Y: 0.14, Z: 0.13}), 0.028, 0.068, 1.0, 0.8, 8, JointHead)
	hair.addTaperedCylinder(head.Add(math3d.Vec3{X: 0.18, Y: -0.16, Z: 0.11}), head.Add(math3d.Vec3{X: 0.15, Y: 0.14, Z: 0.13}), 0.028, 0.068, 1.0, 0.8, 8, JointHead)
	// Crown fringe locks.
	hair.addTaperedCylinder(head.Add(math3d.Vec3{X: -0.06, Y: 0.04, Z: 0.21}), head.Add(math3d.Vec3{X: -0.03, Y: 0.22, Z: 0.13}), 0.024, 0.065, 1.2, 0.7, 8, JointHead)
	hair.addTaperedCylinder(head.Add(math3d.Vec3{X: 0.06, Y: 0.04, Z: 0.21}), head.Add(math3d.Vec3{X: 0.03, Y: 0.22, Z: 0.13}), 0.024, 0.065, 1.2, 0.7, 8, JointHead)
	// Flowing tapered twin-tail hair locks driven by hair_l1..2 and hair_r1..2 spring bones.
	hair.addTaperedCylinder(hairL1.Add(math3d.Vec3{X: -0.06, Y: -0.28, Z: -0.04}), hairL1.Add(math3d.Vec3{X: 0.0, Y: 0.04, Z: 0.0}), 0.072, 0.060, 1.0, 0.85, 8, JointHairL1)
	hair.addTaperedCylinder(hairL2.Add(math3d.Vec3{X: -0.06, Y: -0.34, Z: -0.04}), hairL2.Add(math3d.Vec3{X: 0.0, Y: 0.02, Z: 0.0}), 0.020, 0.068, 1.0, 0.85, 8, JointHairL2)
	hair.addTaperedCylinder(hairR1.Add(math3d.Vec3{X: 0.06, Y: -0.28, Z: -0.04}), hairR1.Add(math3d.Vec3{X: 0.0, Y: 0.04, Z: 0.0}), 0.072, 0.060, 1.0, 0.85, 8, JointHairR1)
	hair.addTaperedCylinder(hairR2.Add(math3d.Vec3{X: 0.06, Y: -0.34, Z: -0.04}), hairR2.Add(math3d.Vec3{X: 0.0, Y: 0.02, Z: 0.0}), 0.020, 0.068, 1.0, 0.85, 8, JointHairR2)

	// --- Face: dedicated head sphere with clean frontal UV projection for eyes & face SDF ---
	face := buildAnimeFaceMesh(head, 0.22, JointHead)

	// --- Weapon: sculpted class-distinct fantasy armaments ---
	switch classIdx % 3 {
	case 0: // Vanguard: beveled Favonius claymore in right hand + sculpted kite shield on left arm
		// Grip & pommel
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: -0.28, Z: 0.20}), weap.Add(math3d.Vec3{Y: -0.08, Z: 0.20}), 0.026, 0.028, 1, 1, 8, JointWeapon)
		weapon.addSphere(weap.Add(math3d.Vec3{Y: -0.30, Z: 0.20}), math3d.Vec3{X: 0.045, Y: 0.045, Z: 0.045}, 6, 8, JointWeapon)
		// Sculpted wing crossguard
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{X: -0.18, Y: -0.07, Z: 0.20}), weap.Add(math3d.Vec3{X: 0.18, Y: -0.07, Z: 0.20}), 0.032, 0.032, 1, 1, 8, JointWeapon)
		// Tapered diamond-section greatsword blade
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: -0.06, Z: 0.20}), weap.Add(math3d.Vec3{Y: 0.72, Z: 0.20}), 0.068, 0.044, 1.0, 0.35, 6, JointWeapon)
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: 0.72, Z: 0.20}), weap.Add(math3d.Vec3{Y: 0.94, Z: 0.20}), 0.044, 0.004, 1.0, 0.35, 6, JointWeapon)
		// Heraldic tapered kite shield on left forearm
		weapon.addTaperedCylinder(armL.Add(math3d.Vec3{X: -0.15, Y: -0.52, Z: 0.10}), armL.Add(math3d.Vec3{X: -0.15, Y: -0.04, Z: 0.10}), 0.06, 0.24, 0.28, 1.0, 8, JointArmL)
	case 1: // Cleric: ornate sanctuary crescent staff with floating emerald crystal
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: -0.42, Z: 0.16}), weap.Add(math3d.Vec3{Y: 0.88, Z: 0.16}), 0.026, 0.034, 1, 1, 8, JointWeapon)
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: 0.84, Z: 0.16}), weap.Add(math3d.Vec3{Y: 0.96, Z: 0.16}), 0.038, 0.088, 1, 1, 8, JointWeapon)
		// Diamond-faceted glowing staff orb
		weapon.addSphere(weap.Add(math3d.Vec3{Y: 1.12, Z: 0.16}), math3d.Vec3{X: 0.12, Y: 0.16, Z: 0.12}, 8, 10, JointWeapon)
	default: // Arcanist: celestial spire catalyst with floating astral orb & twin rings
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: -0.34, Z: 0.16}), weap.Add(math3d.Vec3{Y: 0.72, Z: 0.16}), 0.024, 0.032, 1, 1, 8, JointWeapon)
		weapon.addSphere(weap.Add(math3d.Vec3{Y: 0.94, Z: 0.16}), math3d.Vec3{X: 0.13, Y: 0.13, Z: 0.13}, 8, 12, JointWeapon)
		weapon.addTaperedCylinder(weap.Add(math3d.Vec3{Y: 0.90, Z: 0.16}), weap.Add(math3d.Vec3{Y: 0.98, Z: 0.16}), 0.21, 0.21, 1, 1, 12, JointWeapon)
	}

	return CharacterMeshes{
		Body:   body.build(),
		Hair:   hair.build(),
		Face:   face,
		Weapon: weapon.build(),
	}
}

// buildAnimeFaceMesh builds a smooth stylized head mesh whose frontal hemisphere
// maps cleanly to [0,1]x[0,1] UVs so AnimeFaceAlbedoImage and FaceSDFImage align
// directly with the front of the character's head (+Z).
func buildAnimeFaceMesh(center math3d.Vec3, radius float32, joint uint16) render3d.SkinnedMesh {
	const stacks, slices = 14, 20
	var m render3d.SkinnedMesh
	m.JointCount = JointCount

	for iy := 0; iy <= stacks; iy++ {
		vFrac := float32(iy) / float32(stacks)
		theta := float64(vFrac) * math.Pi
		sinT, cosT := math.Sin(theta), math.Cos(theta)
		for ix := 0; ix <= slices; ix++ {
			uFrac := float32(ix) / float32(slices)
			phi := float64(uFrac) * 2 * math.Pi
			sinP, cosP := math.Sin(phi), math.Cos(phi)
			n := math3d.Vec3{
				X: float32(sinT * sinP),
				Y: float32(cosT),
				Z: float32(sinT * cosP),
			}
			// Slightly narrow the lower chin for an anime head silhouette.
			chinTaper := float32(1.0)
			if n.Y < 0 {
				chinTaper = 1.0 + n.Y*0.16
			}
			pos := center.Add(math3d.Vec3{
				X: n.X * radius * chinTaper,
				Y: n.Y * radius * 1.05,
				Z: n.Z * radius * 0.96,
			})
			// Project frontal hemisphere (+Z) onto [0,1]x[0,1]; clamp back of head to skin edge.
			var u, v float32
			if n.Z >= 0 {
				u = clamp01(0.5 + n.X*0.58)
				v = clamp01(0.5 - n.Y*0.58)
			} else {
				u, v = 0.04, 0.04
			}
			m.Positions = append(m.Positions, pos)
			m.Normals = append(m.Normals, n.Norm())
			m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: v})
			m.Joints = append(m.Joints, [4]uint16{joint, 0, 0, 0})
			m.Weights = append(m.Weights, math3d.Vec4{X: 1})
		}
	}
	stride := uint32(slices + 1)
	for iy := uint32(0); iy < uint32(stacks); iy++ {
		for ix := uint32(0); ix < uint32(slices); ix++ {
			a := iy*stride + ix
			b := a + stride
			c := b + 1
			d := a + 1
			m.Indices = append(m.Indices, a, b, c, a, c, d)
		}
	}
	return m
}

type skinnedBuilder struct {
	m render3d.SkinnedMesh
}

func (b *skinnedBuilder) addBox(center, half math3d.Vec3, joint uint16) {
	faces := []struct{ n, u, v math3d.Vec3 }{
		{n: math3d.Vec3{X: 1}, u: math3d.Vec3{Z: -1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{X: -1}, u: math3d.Vec3{Z: 1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{Y: 1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Z: -1}},
		{n: math3d.Vec3{Y: -1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Z: 1}},
		{n: math3d.Vec3{Z: 1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{Z: -1}, u: math3d.Vec3{X: -1}, v: math3d.Vec3{Y: 1}},
	}
	for _, f := range faces {
		base := uint32(len(b.m.Positions))
		for _, c := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			off := f.n.Add(f.u.Scale(c[0])).Add(f.v.Scale(c[1]))
			pos := math3d.Vec3{
				X: center.X + off.X*half.X,
				Y: center.Y + off.Y*half.Y,
				Z: center.Z + off.Z*half.Z,
			}
			// Slightly blend face normal toward radial corner normal for seamless skinned outlines.
			n := f.n.Scale(0.75).Add(off.Norm().Scale(0.25)).Norm()
			b.m.Positions = append(b.m.Positions, pos)
			b.m.Normals = append(b.m.Normals, n)
			b.m.UVs = append(b.m.UVs, math3d.Vec2{X: (c[0] + 1) * 0.5, Y: (1 - c[1]) * 0.5})
			b.m.Joints = append(b.m.Joints, [4]uint16{joint, 0, 0, 0})
			b.m.Weights = append(b.m.Weights, math3d.Vec4{X: 1})
		}
		b.m.Indices = append(b.m.Indices, base, base+1, base+2, base, base+2, base+3)
	}
}

func (b *skinnedBuilder) addSphere(center, radius math3d.Vec3, stacks, slices int, joint uint16) {
	base := uint32(len(b.m.Positions))
	for iy := 0; iy <= stacks; iy++ {
		v := float32(iy) / float32(stacks)
		theta := float64(v) * math.Pi
		sinT, cosT := math.Sin(theta), math.Cos(theta)
		for ix := 0; ix <= slices; ix++ {
			u := float32(ix) / float32(slices)
			phi := float64(u) * 2 * math.Pi
			sinP, cosP := math.Sin(phi), math.Cos(phi)
			n := math3d.Vec3{
				X: float32(sinT * cosP),
				Y: float32(cosT),
				Z: float32(sinT * sinP),
			}
			pos := math3d.Vec3{
				X: center.X + n.X*radius.X,
				Y: center.Y + n.Y*radius.Y,
				Z: center.Z + n.Z*radius.Z,
			}
			b.m.Positions = append(b.m.Positions, pos)
			b.m.Normals = append(b.m.Normals, n.Norm())
			b.m.UVs = append(b.m.UVs, math3d.Vec2{X: u, Y: v})
			b.m.Joints = append(b.m.Joints, [4]uint16{joint, 0, 0, 0})
			b.m.Weights = append(b.m.Weights, math3d.Vec4{X: 1})
		}
	}
	stride := uint32(slices + 1)
	for iy := uint32(0); iy < uint32(stacks); iy++ {
		for ix := uint32(0); ix < uint32(slices); ix++ {
			a := base + iy*stride + ix
			bIdx := a + stride
			c := bIdx + 1
			d := a + 1
			b.m.Indices = append(b.m.Indices, a, c, bIdx, a, d, c)
		}
	}
}

func (b *skinnedBuilder) addTaperedCylinder(p0, p1 math3d.Vec3, r0, r1, scaleX, scaleZ float32, slices int, joint uint16) {
	axis := p1.Sub(p0)
	length := axis.Len()
	if length < 1e-5 || slices < 3 {
		return
	}
	up := axis.Scale(1 / length)
	ref := math3d.Vec3{Z: 1}
	if math.Abs(float64(up.Dot(ref))) > 0.92 {
		ref = math3d.Vec3{X: 1}
	}
	right := ref.Cross(up).Norm()
	fwd := up.Cross(right).Norm()

	// Side surface (2 rings: top v=0 -> bottom v=1).
	base := uint32(len(b.m.Positions))
	for i := 0; i <= slices; i++ {
		u := float32(i) / float32(slices)
		ang := float64(u) * 2 * math.Pi
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		radial := right.Scale(ca * scaleX).Add(fwd.Scale(sa * scaleZ))
		n := radial.Norm()

		// Top vertex (p1, v=0)
		b.m.Positions = append(b.m.Positions, p1.Add(radial.Scale(r1)))
		b.m.Normals = append(b.m.Normals, n)
		b.m.UVs = append(b.m.UVs, math3d.Vec2{X: u, Y: 0})
		b.m.Joints = append(b.m.Joints, [4]uint16{joint, 0, 0, 0})
		b.m.Weights = append(b.m.Weights, math3d.Vec4{X: 1})

		// Bottom vertex (p0, v=1)
		b.m.Positions = append(b.m.Positions, p0.Add(radial.Scale(r0)))
		b.m.Normals = append(b.m.Normals, n)
		b.m.UVs = append(b.m.UVs, math3d.Vec2{X: u, Y: 1})
		b.m.Joints = append(b.m.Joints, [4]uint16{joint, 0, 0, 0})
		b.m.Weights = append(b.m.Weights, math3d.Vec4{X: 1})
	}
	for i := uint32(0); i < uint32(slices); i++ {
		t0 := base + i*2
		b0 := t0 + 1
		t1 := t0 + 2
		b1 := t0 + 3
		b.m.Indices = append(b.m.Indices, t0, b0, t1, t1, b0, b1)
	}

	// Top & bottom caps so inverted-hull outlines close cleanly.
	addCap := func(center math3d.Vec3, rad float32, capNormal math3d.Vec3, flip bool) {
		if rad < 1e-4 {
			return
		}
		cIdx := uint32(len(b.m.Positions))
		b.m.Positions = append(b.m.Positions, center)
		b.m.Normals = append(b.m.Normals, capNormal)
		b.m.UVs = append(b.m.UVs, math3d.Vec2{X: 0.5, Y: 0.5})
		b.m.Joints = append(b.m.Joints, [4]uint16{joint, 0, 0, 0})
		b.m.Weights = append(b.m.Weights, math3d.Vec4{X: 1})
		ringStart := uint32(len(b.m.Positions))
		for i := 0; i <= slices; i++ {
			u := float32(i) / float32(slices)
			ang := float64(u) * 2 * math.Pi
			ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
			radial := right.Scale(ca * scaleX).Add(fwd.Scale(sa * scaleZ))
			b.m.Positions = append(b.m.Positions, center.Add(radial.Scale(rad)))
			b.m.Normals = append(b.m.Normals, capNormal.Scale(0.7).Add(radial.Norm().Scale(0.3)).Norm())
			b.m.UVs = append(b.m.UVs, math3d.Vec2{X: 0.5 + ca*0.4, Y: 0.5 + sa*0.4})
			b.m.Joints = append(b.m.Joints, [4]uint16{joint, 0, 0, 0})
			b.m.Weights = append(b.m.Weights, math3d.Vec4{X: 1})
		}
		for i := uint32(0); i < uint32(slices); i++ {
			if flip {
				b.m.Indices = append(b.m.Indices, cIdx, ringStart+i+1, ringStart+i)
			} else {
				b.m.Indices = append(b.m.Indices, cIdx, ringStart+i, ringStart+i+1)
			}
		}
	}
	addCap(p1, r1, up, false)
	addCap(p0, r0, up.Scale(-1), true)
}

func (b *skinnedBuilder) build() render3d.SkinnedMesh {
	b.m.JointCount = JointCount
	return b.m
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
