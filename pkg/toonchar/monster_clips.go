package toonchar

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// MonsterFamily groups monster models that move alike. Every family has a clip for every MonsterAnimState.
type MonsterFamily uint8

const (
	MonsterSlime  MonsterFamily = iota // gelatinous hoppers that squash and stretch
	MonsterCaster                      // robed casters that float above the ground
	MonsterBrute                       // upright sentinels, golems and wardens that stomp
	MonsterBeast                       // low four- or six-legged beasts and drakes that pounce
	MonsterFamilyCount
)

// String names the family for logs and test failures.
func (f MonsterFamily) String() string {
	switch f {
	case MonsterSlime:
		return "slime"
	case MonsterCaster:
		return "caster"
	case MonsterBrute:
		return "brute"
	case MonsterBeast:
		return "beast"
	}
	return "unknown"
}

// MonsterAnimState is the clip a monster plays, derived by the client from its authoritative snapshot (apps/client/anim_states.go).
type MonsterAnimState uint8

const (
	MonsterIdle   MonsterAnimState = iota // standing or patrolling in place
	MonsterMove                           // travelling (its position changes between snapshots)
	MonsterAttack                         // striking or casting (AI cast wind-up, or a blow it landed)
	MonsterHit                            // flinching from damage (its health dropped)
	MonsterDeath                          // dying (it left the snapshot after taking damage)
	MonsterAnimStateCount
)

// String names the state for logs and test failures.
func (s MonsterAnimState) String() string {
	switch s {
	case MonsterIdle:
		return "idle"
	case MonsterMove:
		return "move"
	case MonsterAttack:
		return "attack"
	case MonsterHit:
		return "hit"
	case MonsterDeath:
		return "death"
	}
	return "unknown"
}

// MonsterPose is a whole-model transform about the base of a monster model: an offset in metres, Euler angles (pitch about X, yaw about Y, roll about Z, radians) and a per-axis scale factor.
type MonsterPose struct {
	Offset           math3d.Vec3
	Pitch, Yaw, Roll float32
	Scale            math3d.Vec3
}

// Matrix is the pose as a model matrix applied before the monster's placement: T(offset) · Ry(yaw) · Rx(pitch) · Rz(roll) · S(scale).
func (p MonsterPose) Matrix() math3d.Mat4 {
	return math3d.Translate(p.Offset).
		Mul(math3d.RotateY(p.Yaw)).
		Mul(math3d.RotateX(p.Pitch)).
		Mul(math3d.RotateZ(p.Roll)).
		Mul(math3d.Scale(p.Scale))
}

// MonsterKey is one keyframe of a monster clip at T seconds.
type MonsterKey struct {
	T    float32
	Pose MonsterPose
}

// MonsterClip is a keyframed whole-body monster animation, eased between keys. A looping clip's last key matches its first.
type MonsterClip struct {
	Name     string
	Duration float32
	Loop     bool
	Keys     []MonsterKey
}

// Sample evaluates the clip tSec seconds after it started, wrapping a looping clip and holding a one-shot clip's last key.
func (c *MonsterClip) Sample(tSec float32) MonsterPose {
	if c == nil || len(c.Keys) == 0 {
		return MonsterPose{Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}}
	}
	if c.Loop && c.Duration > 0 {
		tSec -= c.Duration * float32(math.Floor(float64(tSec/c.Duration)))
	}
	keys := c.Keys
	if tSec <= keys[0].T {
		return keys[0].Pose
	}
	for i := 1; i < len(keys); i++ {
		if tSec <= keys[i].T {
			a, b := keys[i-1], keys[i]
			f := smoothstep01(0, 1, (tSec-a.T)/max(b.T-a.T, 1e-5))
			return MonsterPose{
				Offset: a.Pose.Offset.Lerp(b.Pose.Offset, f),
				Pitch:  a.Pose.Pitch + (b.Pose.Pitch-a.Pose.Pitch)*f,
				Yaw:    a.Pose.Yaw + (b.Pose.Yaw-a.Pose.Yaw)*f,
				Roll:   a.Pose.Roll + (b.Pose.Roll-a.Pose.Roll)*f,
				Scale:  a.Pose.Scale.Lerp(b.Pose.Scale, f),
			}
		}
	}
	return keys[len(keys)-1].Pose
}

// MonsterClipFor returns the clip family plays in state; every family has every state.
func MonsterClipFor(family MonsterFamily, state MonsterAnimState) *MonsterClip {
	if family >= MonsterFamilyCount || state >= MonsterAnimStateCount {
		return nil
	}
	return monsterClips[family][state]
}

// mk is one authored monster key: offset (x, y, z metres), pitch, yaw, roll and scale (sx, sy, sz).
func mk(t, x, y, z, pitch, yaw, roll, sx, sy, sz float32) MonsterKey {
	return MonsterKey{T: t, Pose: MonsterPose{Offset: math3d.Vec3{X: x, Y: y, Z: z}, Pitch: pitch, Yaw: yaw, Roll: roll, Scale: math3d.Vec3{X: sx, Y: sy, Z: sz}}}
}

func monsterClip(name string, loop bool, keys ...MonsterKey) *MonsterClip {
	return &MonsterClip{Name: name, Loop: loop, Duration: keys[len(keys)-1].T, Keys: keys}
}

var monsterClips = [MonsterFamilyCount][MonsterAnimStateCount]*MonsterClip{
	MonsterSlime: {
		MonsterIdle: monsterClip("slime_idle", true,
			mk(0, 0, 0, 0, 0, 0, 0, 1.06, 0.94, 1.06), mk(0.6, 0, 0.05, 0, 0, 0, 0, 0.97, 1.04, 0.97), mk(1.2, 0, 0, 0, 0, 0, 0, 1.06, 0.94, 1.06)),
		MonsterMove: monsterClip("slime_move", true,
			mk(0, 0, 0, 0, 0, 0, 0, 1.15, 0.85, 1.15), mk(0.15, 0, 0.22, 0, -0.08, 0, 0, 0.92, 1.12, 0.92), mk(0.3, 0, 0.36, 0, 0, 0, 0, 0.95, 1.08, 0.95), mk(0.45, 0, 0.2, 0, 0.08, 0, 0, 0.95, 1.06, 0.95), mk(0.6, 0, 0, 0, 0, 0, 0, 1.15, 0.85, 1.15)),
		MonsterAttack: monsterClip("slime_attack", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.25, 0, 0, -0.1, 0, 0, 0, 1.2, 0.75, 1.2), mk(0.42, 0, 0.4, 0.8, -0.2, 0, 0, 0.85, 1.25, 0.85), mk(0.55, 0, 0.1, 0.6, 0.1, 0, 0, 1.1, 0.9, 1.1), mk(0.7, 0, 0, 0, 0, 0, 0, 1, 1, 1)),
		MonsterHit: monsterClip("slime_hit", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.12, 0, 0, -0.2, -0.15, 0, 0, 1.25, 0.7, 1.25), mk(0.35, 0, 0, 0, 0, 0, 0, 1, 1, 1)),
		MonsterDeath: monsterClip("slime_death", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.25, 0, 0.15, 0, 0, 0, 0, 0.9, 1.2, 0.9), mk(0.6, 0, 0, 0, 0, 0, 0, 1.4, 0.35, 1.4), mk(1.0, 0, -0.05, 0, 0, 0, 0, 1.6, 0.08, 1.6)),
	},
	MonsterCaster: {
		MonsterIdle: monsterClip("caster_idle", true,
			mk(0, 0, 0.35, 0, 0, 0, 0.05, 1, 1, 1), mk(1.0, 0, 0.5, 0, 0, 0, -0.05, 1, 1, 1), mk(2.0, 0, 0.35, 0, 0, 0, 0.05, 1, 1, 1)),
		MonsterMove: monsterClip("caster_move", true,
			mk(0, 0, 0.3, 0, 0.25, 0, 0, 1, 1, 1), mk(0.5, 0, 0.38, 0, 0.28, 0, 0, 1, 1, 1), mk(1.0, 0, 0.3, 0, 0.25, 0, 0, 1, 1, 1)),
		MonsterAttack: monsterClip("caster_attack", false,
			mk(0, 0, 0.35, 0, 0, 0, 0, 1, 1, 1), mk(0.45, 0, 0.6, 0, -0.3, 0, 0, 1.05, 1.05, 1.05), mk(0.6, 0, 0.45, 0.3, 0.35, 0, 0, 0.95, 1.05, 0.95), mk(0.9, 0, 0.35, 0, 0, 0, 0, 1, 1, 1)),
		MonsterHit: monsterClip("caster_hit", false,
			mk(0, 0, 0.35, 0, 0, 0, 0, 1, 1, 1), mk(0.12, 0, 0.35, -0.25, -0.35, 0, 0.2, 1, 1, 1), mk(0.35, 0, 0.35, 0, 0, 0, 0, 1, 1, 1)),
		MonsterDeath: monsterClip("caster_death", false,
			mk(0, 0, 0.35, 0, 0, 0, 0, 1, 1, 1), mk(0.5, 0, 0.55, 0, 0.2, math.Pi, 0, 0.9, 0.9, 0.9), mk(1.0, 0, 0.1, 0, 0.5, 2*math.Pi, 0, 0.6, 0.6, 0.6), mk(1.4, 0, -0.2, 0, 0.5, 2.5*math.Pi, 0, 0.3, 0.3, 0.3)),
	},
	MonsterBrute: {
		MonsterIdle: monsterClip("brute_idle", true,
			mk(0, 0, 0, 0, 0, 0, 0.02, 1, 1, 1), mk(1.2, 0, 0, 0, 0.02, 0, -0.02, 1.01, 1.025, 1.01), mk(2.4, 0, 0, 0, 0, 0, 0.02, 1, 1, 1)),
		MonsterMove: monsterClip("brute_move", true,
			mk(0, 0, 0, 0, 0.08, 0, 0.06, 1, 1, 1), mk(0.2, 0, 0.08, 0, 0.08, 0, 0, 1, 1, 1), mk(0.4, 0, 0, 0, 0.08, 0, -0.06, 1, 1, 1), mk(0.6, 0, 0.08, 0, 0.08, 0, 0, 1, 1, 1), mk(0.8, 0, 0, 0, 0.08, 0, 0.06, 1, 1, 1)),
		MonsterAttack: monsterClip("brute_attack", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.4, 0, 0.05, -0.1, -0.2, 0.15, 0, 1, 1.03, 1), mk(0.55, 0, -0.05, 0.35, 0.35, -0.1, 0, 1.03, 0.97, 1.03), mk(0.9, 0, 0, 0, 0, 0, 0, 1, 1, 1)),
		MonsterHit: monsterClip("brute_hit", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.12, 0, 0, -0.15, -0.2, 0, 0.08, 1, 1, 1), mk(0.35, 0, 0, 0, 0, 0, 0, 1, 1, 1)),
		MonsterDeath: monsterClip("brute_death", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.3, 0, 0, 0, 0.15, 0, 0.1, 1, 1, 1), mk(1.0, 0, -0.05, -0.2, -1.2, 0, 0.15, 1, 1, 1), mk(1.5, 0, -0.1, -0.3, -1.45, 0, 0.15, 1, 1, 1)),
	},
	MonsterBeast: {
		MonsterIdle: monsterClip("beast_idle", true,
			mk(0, 0, 0, 0, 0.03, 0, 0, 1, 1, 1), mk(0.9, 0, 0, 0, -0.03, 0.06, 0, 1, 1, 1.02), mk(1.8, 0, 0, 0, 0.03, 0, 0, 1, 1, 1)),
		MonsterMove: monsterClip("beast_move", true,
			mk(0, 0, 0, 0, 0.12, 0, 0, 1, 1, 1), mk(0.25, 0, 0.12, 0, -0.12, 0, 0, 1, 1, 1), mk(0.5, 0, 0, 0, 0.12, 0, 0, 1, 1, 1)),
		MonsterAttack: monsterClip("beast_attack", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.25, 0, -0.08, -0.1, 0.1, 0, 0, 1.05, 0.92, 1.05), mk(0.45, 0, 0.35, 0.7, -0.2, 0, 0, 0.95, 1.05, 1.1), mk(0.7, 0, 0, 0, 0, 0, 0, 1, 1, 1)),
		MonsterHit: monsterClip("beast_hit", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.1, 0, 0, -0.15, 0, 0.25, 0, 1, 1, 1), mk(0.3, 0, 0, 0, 0, 0, 0, 1, 1, 1)),
		MonsterDeath: monsterClip("beast_death", false,
			mk(0, 0, 0, 0, 0, 0, 0, 1, 1, 1), mk(0.3, 0, 0.1, 0, -0.15, 0, 0.2, 1, 1, 1), mk(0.8, 0, 0, 0, 0, 0, 1.3, 1, 1, 1), mk(1.2, 0, -0.05, 0, 0, 0, 1.5, 1, 1, 1)),
	},
}
