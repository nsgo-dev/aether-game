package toonchar

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/anim3d"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// Joint indices of the 16-bone humanoid skeleton used by optional -avatar GLBs.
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

// RigBundle holds the immutable character skeleton and precomputed inverse bind matrices.
type RigBundle struct {
	Rig         *anim3d.Rig
	InverseBind []math3d.Mat4
	RestWorld   []math3d.Mat4
}

// WeaponStance selects the upper-body holding, carry, and combat posture for the
// character's equipped main-hand weapon across World, Lobby, and Paperdoll views.
type WeaponStance uint8

const (
	WeaponStanceUnarmed  WeaponStance = iota // relaxed unarmed mocap idle & run
	WeaponStanceOneHand                      // knight sword, frost blade, 1h battleaxe
	WeaponStanceTwoHand                      // astral greatsword, paladin warhammer
	WeaponStanceStaff                        // upright arcane/cleric tall staff
	WeaponStanceWand                         // nimble elevated caster wand
	WeaponStanceDagger                       // low-center agile rogue/assassin guard
	WeaponStanceBow                          // side-angled recurve bow archer stance
	WeaponStanceCrossbow                     // leveled forward hand-crossbow aim stance
)

// OffhandStance selects the left-arm carrying posture for shields and spellbooks.
type OffhandStance uint8

const (
	OffhandStanceNone     OffhandStance = iota // use main-hand stance's left-arm pose
	OffhandStanceShield                        // raised front-left shield guard
	OffhandStanceGrimoire                      // elevated front-left palm presenting spellbook/catalyst
)

// WeaponStanceForKind maps a wardrobe weapon model key to its upper-body WeaponStance.
func WeaponStanceForKind(kind string) WeaponStance {
	switch kind {
	case "":
		return WeaponStanceUnarmed
	case "astral", "hammer":
		return WeaponStanceTwoHand
	case "staff":
		return WeaponStanceStaff
	case "wand":
		return WeaponStanceWand
	case "dagger":
		return WeaponStanceDagger
	case "bow":
		return WeaponStanceBow
	case "handbow":
		return WeaponStanceCrossbow
	default:
		return WeaponStanceOneHand
	}
}

// OffhandStanceForKind maps a wardrobe offhand model key to its left-arm OffhandStance.
func OffhandStanceForKind(kind string) OffhandStance {
	switch kind {
	case "":
		return OffhandStanceNone
	case "grimoire", "codex", "book", "orb":
		return OffhandStanceGrimoire
	default:
		return OffhandStanceShield
	}
}

// MountPose selects the character's riding posture while summoned on a mount.
type MountPose uint8

const (
	MountPoseNone      MountPose = iota // on foot
	MountPoseStraddle                   // seated astride a steed, wolf, broom, or phoenix
	MountPoseSwordSurf                  // athletic side-turned standing stance atop a flying greatsword
)

// AnimState describes the per-frame locomotion and combat animation inputs.
type AnimState struct {
	Speed     float32       // smoothed horizontal movement speed in m/s
	BodyScale float32       // Rendered height multiplier for imported strides. Zero means unit scale.
	OnTerrain bool          // Enable terrain sampling only for overworld actors.
	Slope     float32       // Ground rise per metre in the rendered forward direction.
	YawVel    float32       // angular turn velocity in rad/s (drives hair/skirt whip)
	Airborne  bool          // mid-air jump / gliding state
	Swimming  bool          // water surface swimming state
	Flying    bool          // free 3D wing flight state
	Casting   bool          // active combat skill / attack trigger
	Down      bool          // defeated / incapacitated state
	Time      float32       // monotonic elapsed seconds
	Weapon    WeaponStance  // equipped main-hand weapon posture
	Offhand   OffhandStance // equipped offhand shield/grimoire posture
	MountPose MountPose     // active mount riding posture
	// State is the clip state the player's snapshot selects (apps/client/anim_states.go); StateTime is how long it has lasted in seconds, so one-shot clips (combo swings, hit, emotes) play from their start.
	State     CharAnimState
	StateTime float32
	Emote     string // EmoteNames entry while State is CharEmote
}

// Animator evaluates poses layered with anim3d.SpringBones for optional -avatar GLBs.
type Animator struct {
	bundle    *RigBundle
	springs   *anim3d.SpringBones
	walkPhase float32
	runBlend  float32
	castBlend float32
	// The action clip (jump, glide, dash, combo swing, channel, hit, mount or emote) retargeted from the VRM clip library, and how far it is blended in.
	actionClip  *VRMMocapClip
	actionT     float32
	actionBlend float32
	restPose    anim3d.Pose
	poseBuf     anim3d.Pose
	worldBuf    []math3d.Mat4
	skinBuf     []math3d.Mat4
}

// NewAnimeRig constructs the 16-bone humanoid skeleton with hair and cape chains.
func NewAnimeRig() (*RigBundle, error) {
	t := func(x, y, z float32) math3d.Transform {
		tr := math3d.TransformIdentity()
		tr.Pos = math3d.Vec3{X: x, Y: y, Z: z}
		return tr
	}
	bones := []anim3d.BoneDesc{
		{Name: "hips", Parent: -1, Rest: t(0, 0.92, 0)},
		{Name: "spine", Parent: JointHips, Rest: t(0, 0.20, 0)},
		{Name: "chest", Parent: JointSpine, Rest: t(0, 0.25, 0)},
		{Name: "neck", Parent: JointChest, Rest: t(0, 0.15, 0)},
		{Name: "head", Parent: JointNeck, Rest: t(0, 0.14, 0)},

		{Name: "hair_l1", Parent: JointHead, Rest: t(-0.18, 0.05, -0.11)},
		{Name: "hair_l2", Parent: JointHairL1, Rest: t(-0.07, -0.26, -0.05)},
		{Name: "hair_r1", Parent: JointHead, Rest: t(0.18, 0.05, -0.11)},
		{Name: "hair_r2", Parent: JointHairR1, Rest: t(0.07, -0.26, -0.05)},

		{Name: "cape_1", Parent: JointChest, Rest: t(0, 0.04, -0.15)},
		{Name: "cape_2", Parent: JointCape1, Rest: t(0, -0.36, -0.05)},

		{Name: "arm_l", Parent: JointChest, Rest: t(-0.19, 0.08, 0)},
		{Name: "arm_r", Parent: JointChest, Rest: t(0.19, 0.08, 0)},
		{Name: "weapon", Parent: JointArmR, Rest: t(0.035, -0.44, 0.01)},
		{Name: "leg_l", Parent: JointHips, Rest: t(-0.095, -0.04, 0)},
		{Name: "leg_r", Parent: JointHips, Rest: t(0.095, -0.04, 0)},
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

	rest := bundle.Rig.RestPose()
	poseBuf := anim3d.Pose{Joints: make([]math3d.Transform, len(rest.Joints))}
	return &Animator{
		bundle:   bundle,
		springs:  springs,
		restPose: rest,
		poseBuf:  poseBuf,
		worldBuf: make([]math3d.Mat4, JointCount),
		skinBuf:  make([]math3d.Mat4, JointCount),
	}
}

// Evaluate advances the character pose and spring-bone physics for dt.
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

	copy(a.poseBuf.Joints, a.restPose.Joints)
	pose := a.poseBuf

	if st.Down {
		pose.Joints[JointHips].Pos.Y -= 0.56
		pose.Joints[JointHips].Rot = math3d.QuatFromEuler(-1.25, 0, 0.25)
		pose.Joints[JointHead].Rot = math3d.QuatFromEuler(0.45, 0, 0)
	} else {
		breath := float32(math.Sin(float64(st.Time * 2.6)))
		pose.Joints[JointHips].Pos.Y += breath * 0.018
		pose.Joints[JointChest].Rot = math3d.QuatFromEuler(breath*0.03, 0, 0)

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

		if a.castBlend > 0.01 {
			pulse := float32(math.Sin(float64(st.Time * 10.0)))
			castArmR := math3d.QuatFromEuler(-1.35+pulse*0.12, -0.25, -0.30)
			castArmL := math3d.QuatFromEuler(-0.95-pulse*0.08, 0.25, 0.30)
			pose.Joints[JointArmR].Rot = pose.Joints[JointArmR].Rot.Slerp(castArmR, a.castBlend)
			pose.Joints[JointArmL].Rot = pose.Joints[JointArmL].Rot.Slerp(castArmL, a.castBlend)
			pose.Joints[JointHead].Rot = math3d.QuatFromEuler(-0.10*a.castBlend, 0, 0)
		}
	}

	targetAction := float32(0)
	if clip := animeActionClip(st); clip != nil {
		a.actionClip, a.actionT, targetAction = clip, clipTime(clip, st.StateTime), 1
	}
	a.actionBlend += (targetAction - a.actionBlend) * blendRate
	if a.actionBlend > 0.01 && a.actionClip != nil {
		retargetToAnimeRig(a.actionClip.SampleTime(a.actionT), pose, a.actionBlend)
	}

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

// animeActionClip is the VRM clip the 16-bone rig retargets for st: the states its own procedural idle, walk, run, cast and defeat poses do not cover. Nil keeps the procedural pose.
func animeActionClip(st AnimState) *VRMMocapClip {
	if st.Down {
		return nil
	}
	switch st.State {
	case CharJump, CharGlide, CharDash, CharAttack1, CharAttack2, CharAttack3, CharChannel, CharHit, CharMount, CharEmote:
		return DefaultVRMMocap().ClipFor(st.State, st.Emote)
	}
	return nil
}

// mulAffineInto writes a * b into dst for affine 3x4 matrices whose bottom row
// is [0, 0, 0, 1], avoiding 64-byte Mat4 value copies in bone-hierarchy loops.
// dst must not alias a or b.
func mulAffineInto(dst, a, b *math3d.Mat4) {
	a0, a1, a2 := a[0], a[1], a[2]
	a4, a5, a6 := a[4], a[5], a[6]
	a8, a9, a10 := a[8], a[9], a[10]

	b0, b1, b2 := b[0], b[1], b[2]
	dst[0] = a0*b0 + a4*b1 + a8*b2
	dst[1] = a1*b0 + a5*b1 + a9*b2
	dst[2] = a2*b0 + a6*b1 + a10*b2
	dst[3] = 0

	b4, b5, b6 := b[4], b[5], b[6]
	dst[4] = a0*b4 + a4*b5 + a8*b6
	dst[5] = a1*b4 + a5*b5 + a9*b6
	dst[6] = a2*b4 + a6*b5 + a10*b6
	dst[7] = 0

	b8, b9, b10 := b[8], b[9], b[10]
	dst[8] = a0*b8 + a4*b9 + a8*b10
	dst[9] = a1*b8 + a5*b9 + a9*b10
	dst[10] = a2*b8 + a6*b9 + a10*b10
	dst[11] = 0

	b12, b13, b14 := b[12], b[13], b[14]
	dst[12] = a0*b12 + a4*b13 + a8*b14 + a[12]
	dst[13] = a1*b12 + a5*b13 + a9*b14 + a[13]
	dst[14] = a2*b12 + a6*b13 + a10*b14 + a[14]
	dst[15] = 1
}

// mulAffineTranslateInto writes a * Translate(tx, ty, tz) into dst for an affine
// matrix a, preserving the upper-left 3x3 (9 muls + 9 adds vs 36 muls + 27 adds).
// dst must not alias a.
func mulAffineTranslateInto(dst, a *math3d.Mat4, tx, ty, tz float32) {
	a0, a1, a2 := a[0], a[1], a[2]
	a4, a5, a6 := a[4], a[5], a[6]
	a8, a9, a10 := a[8], a[9], a[10]
	dst[0], dst[1], dst[2], dst[3] = a0, a1, a2, 0
	dst[4], dst[5], dst[6], dst[7] = a4, a5, a6, 0
	dst[8], dst[9], dst[10], dst[11] = a8, a9, a10, 0
	dst[12] = a0*tx + a4*ty + a8*tz + a[12]
	dst[13] = a1*tx + a5*ty + a9*tz + a[13]
	dst[14] = a2*tx + a6*ty + a10*tz + a[14]
	dst[15] = 1
}

func isPureTranslationMat4(m *math3d.Mat4) bool {
	return m[0] == 1 && m[1] == 0 && m[2] == 0 && m[3] == 0 &&
		m[4] == 0 && m[5] == 1 && m[6] == 0 && m[7] == 0 &&
		m[8] == 0 && m[9] == 0 && m[10] == 1 && m[11] == 0 &&
		m[15] == 1
}

func transformToMat4Into(m *math3d.Mat4, t *math3d.Transform) {
	x, y, z, w := t.Rot.X, t.Rot.Y, t.Rot.Z, t.Rot.W
	x2, y2, z2 := x+x, y+y, z+z
	xx, xy, xz := x*x2, x*y2, x*z2
	yy, yz, zz := y*y2, y*z2, z*z2
	wx, wy, wz := w*x2, w*y2, w*z2
	sx, sy, sz := t.Scale.X, t.Scale.Y, t.Scale.Z
	if sx == 1 && sy == 1 && sz == 1 {
		m[0] = 1 - (yy + zz)
		m[1] = xy + wz
		m[2] = xz - wy
		m[3] = 0
		m[4] = xy - wz
		m[5] = 1 - (xx + zz)
		m[6] = yz + wx
		m[7] = 0
		m[8] = xz + wy
		m[9] = yz - wx
		m[10] = 1 - (xx + yy)
		m[11] = 0
	} else {
		m[0] = (1 - (yy + zz)) * sx
		m[1] = (xy + wz) * sx
		m[2] = (xz - wy) * sx
		m[3] = 0
		m[4] = (xy - wz) * sy
		m[5] = (1 - (xx + zz)) * sy
		m[6] = (yz + wx) * sy
		m[7] = 0
		m[8] = (xz + wy) * sz
		m[9] = (yz - wx) * sz
		m[10] = (1 - (xx + yy)) * sz
		m[11] = 0
	}
	m[12] = t.Pos.X
	m[13] = t.Pos.Y
	m[14] = t.Pos.Z
	m[15] = 1
}

func computeWorldMatrices(rig *anim3d.Rig, pose anim3d.Pose, dst []math3d.Mat4) {
	var local math3d.Mat4
	for i := range rig.JointCount() {
		jt := &pose.Joints[i]
		parent := rig.Parent(i)
		if parent >= 0 {
			if jt.Rot.X == 0 && jt.Rot.Y == 0 && jt.Rot.Z == 0 && jt.Rot.W == 1 &&
				jt.Scale.X == 1 && jt.Scale.Y == 1 && jt.Scale.Z == 1 {
				mulAffineTranslateInto(&dst[i], &dst[parent], jt.Pos.X, jt.Pos.Y, jt.Pos.Z)
			} else {
				transformToMat4Into(&local, jt)
				mulAffineInto(&dst[i], &dst[parent], &local)
			}
		} else {
			transformToMat4Into(&dst[i], jt)
		}
	}
}

func computeWorldMatricesRoot(rig *anim3d.Rig, pose anim3d.Pose, rootWorld *math3d.Mat4, dst []math3d.Mat4) {
	var local math3d.Mat4
	for i := range rig.JointCount() {
		jt := &pose.Joints[i]
		parent := rig.Parent(i)
		var pMat *math3d.Mat4
		if parent >= 0 {
			pMat = &dst[parent]
		} else {
			pMat = rootWorld
		}
		if jt.Rot.X == 0 && jt.Rot.Y == 0 && jt.Rot.Z == 0 && jt.Rot.W == 1 &&
			jt.Scale.X == 1 && jt.Scale.Y == 1 && jt.Scale.Z == 1 {
			mulAffineTranslateInto(&dst[i], pMat, jt.Pos.X, jt.Pos.Y, jt.Pos.Z)
		} else {
			transformToMat4Into(&local, jt)
			mulAffineInto(&dst[i], pMat, &local)
		}
	}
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
