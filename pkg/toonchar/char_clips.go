package toonchar

import (
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/anim3d"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// CharAnimState is the clip a player character plays. The client derives it from the player's authoritative snapshot (apps/client/anim_states.go) and passes it in AnimState.State.
type CharAnimState uint8

const (
	CharIdle    CharAnimState = iota // standing still
	CharWalk                         // moving at walking pace
	CharRun                          // running or sprinting
	CharJump                         // airborne after a jump
	CharGlide                        // wind-gliding (PlayerFlagGliding)
	CharDash                         // dodge-dash (PlayerFlagDashing)
	CharAttack1                      // first swing of the normal-attack combo (ComboStep 1)
	CharAttack2                      // second swing (ComboStep 2)
	CharAttack3                      // combo finisher (ComboStep 3)
	CharCast                         // casting a spell with a cast time
	CharChannel                      // channelling a heal, party ward or burst with a cast time
	CharHit                          // flinching from a blow just taken
	CharDeath                        // defeated (PlayerFlagDown)
	CharMount                        // riding a mount
	CharEmote                        // playing an emote; AnimState.Emote names which
	CharAnimStateCount
)

var charAnimStateNames = [CharAnimStateCount]string{
	CharIdle: "idle", CharWalk: "walk", CharRun: "run", CharJump: "jump", CharGlide: "glide", CharDash: "dash",
	CharAttack1: "attack1", CharAttack2: "attack2", CharAttack3: "attack3", CharCast: "cast", CharChannel: "channel",
	CharHit: "hit", CharDeath: "death", CharMount: "mount", CharEmote: "emote",
}

// String names the state for logs and test failures.
func (s CharAnimState) String() string {
	if s < CharAnimStateCount {
		return charAnimStateNames[s]
	}
	return "unknown"
}

// IsAttack reports whether s is one of the three normal-attack combo swings.
func (s CharAnimState) IsAttack() bool { return s >= CharAttack1 && s <= CharAttack3 }

// charStateClipName is the clip each state plays: the motion-capture clips of vrm_mocap.bin (idle, walk, jog, jump, cast, death) and the procedural clips of this file. CharEmote resolves through EmoteNames instead.
var charStateClipName = [CharAnimStateCount]string{
	CharIdle: "idle", CharWalk: "walk", CharRun: "jog", CharJump: "jump", CharGlide: "glide", CharDash: "dash",
	CharAttack1: "attack_combo1", CharAttack2: "attack_combo2", CharAttack3: "attack_combo3",
	CharCast: "cast", CharChannel: "channel", CharHit: "hit", CharDeath: "death", CharMount: "mount",
}

// EmoteNames lists the emote clips in the order of the protocol's emote IDs (protocol.EmoteWave is EmoteNames[0]). Each is "emote_"+name in the clip library.
var EmoteNames = []string{"wave", "bow", "dance", "cheer", "laugh", "sit", "point", "clap", "salute", "cry", "thank", "kneel"}

// ClipFor returns the clip state plays, with emote naming the emote clip (an EmoteNames entry) for CharEmote. Motion-capture clips come from l; the procedural clips are built in. It returns nil for an unknown emote, or for a motion-capture state when l is nil.
func (l *VRMMocapLibrary) ClipFor(state CharAnimState, emote string) *VRMMocapClip {
	name := ""
	if state == CharEmote {
		if emote == "" {
			return nil
		}
		name = "emote_" + emote
	} else if state < CharAnimStateCount {
		name = charStateClipName[state]
	}
	if name == "" {
		return nil
	}
	if l != nil {
		if c := l.Clips[name]; c != nil {
			return c
		}
	}
	return proceduralCharClips()[name]
}

// ---- Procedural clip authoring ----

// The procedural clips pose the 18 VRM humanoid bones the motion-capture clips use. VRM 1.0 bones are world-aligned at rest (T-pose, facing +Z, the character's left on +X), so each bone's rotation is authored as stanceAxisQ(rx, ry, rz): rz first, then rx, then ry. Arms hang down at rz -1.25 (left) and +1.25 (right); rx < 0 swings a hanging limb forward; ry < 0 bends the left forearm forward and ry > 0 the right; rx > 0 bends a knee and leans the spine forward.

// neutralEuler is the relaxed standing pose every clip key starts from.
var neutralEuler = map[int][3]float32{
	VRMLeftUpperArm:  {0, 0, -1.25},
	VRMLeftLowerArm:  {0, -0.3, 0},
	VRMRightUpperArm: {0, 0, 1.25},
	VRMRightLowerArm: {0, 0.3, 0},
}

// vk is one authored key at normalized time t: a hips offset in metres and bone Euler angles replacing the neutral pose.
type vk struct {
	t    float32
	hips [3]float32
	b    map[int][3]float32
}

// e is shorthand for a bone's Euler triple.
func e(x, y, z float32) [3]float32 { return [3]float32{x, y, z} }

func (k vk) frame() VRMMocapFrame {
	var fr VRMMocapFrame
	fr.HipsDelta = math3d.Vec3{X: k.hips[0], Y: k.hips[1], Z: k.hips[2]}
	for b := range 18 {
		ang, ok := k.b[b]
		if !ok {
			ang, ok = neutralEuler[b]
		}
		if ok {
			fr.Rots[b] = stanceAxisQ(ang[0], ang[1], ang[2])
		} else {
			fr.Rots[b] = math3d.QuatIdentity()
		}
	}
	return fr
}

// procFPS is the rate procedural clips are baked at, matching the motion-capture clips.
const procFPS = 30

// bakeClip samples keys (eased between neighbours) into a clip of duration seconds. A looping clip's last key should equal its first.
func bakeClip(name string, duration float32, loop bool, keys ...vk) *VRMMocapClip {
	frames := make([]VRMMocapFrame, 0, int(duration*procFPS)+1)
	keyFrames := make([]VRMMocapFrame, len(keys))
	for i, k := range keys {
		keyFrames[i] = k.frame()
	}
	n := max(int(duration*procFPS+0.5), 1)
	for i := 0; i <= n; i++ {
		u := float32(i) / float32(n)
		j := 1
		for j < len(keys)-1 && u > keys[j].t {
			j++
		}
		a, b := keys[j-1], keys[j]
		f := clamp01((u - a.t) / max(b.t-a.t, 1e-5))
		frames = append(frames, blendMocapFrames(keyFrames[j-1], keyFrames[j], smoothstep01(0, 1, f)))
	}
	return &VRMMocapClip{Name: name, Duration: duration, FPS: procFPS, Loop: loop, Frames: frames}
}

var proceduralCharClips = sync.OnceValue(func() map[string]*VRMMocapClip {
	clips := []*VRMMocapClip{
		bakeClip("glide", 1.6, true,
			vk{0, [3]float32{0, 0.05, 0}, map[int][3]float32{VRMHips: e(0.55, 0, 0.06), VRMSpine: e(-0.15, 0, 0), VRMHead: e(-0.35, 0, 0), VRMLeftUpperArm: e(-0.3, 0, 0.9), VRMLeftLowerArm: e(0, -0.4, 0), VRMRightUpperArm: e(-0.3, 0, -0.9), VRMRightLowerArm: e(0, 0.4, 0), VRMLeftUpperLeg: e(0.25, 0, 0.05), VRMLeftLowerLeg: e(0.45, 0, 0), VRMRightUpperLeg: e(0.1, 0, -0.05), VRMRightLowerLeg: e(0.3, 0, 0)}},
			vk{0.5, [3]float32{0, 0.08, 0}, map[int][3]float32{VRMHips: e(0.6, 0, -0.06), VRMSpine: e(-0.12, 0, 0), VRMHead: e(-0.32, 0, 0), VRMLeftUpperArm: e(-0.35, 0, 0.95), VRMLeftLowerArm: e(0, -0.35, 0), VRMRightUpperArm: e(-0.35, 0, -0.95), VRMRightLowerArm: e(0, 0.35, 0), VRMLeftUpperLeg: e(0.1, 0, 0.05), VRMLeftLowerLeg: e(0.3, 0, 0), VRMRightUpperLeg: e(0.25, 0, -0.05), VRMRightLowerLeg: e(0.45, 0, 0)}},
			vk{1, [3]float32{0, 0.05, 0}, map[int][3]float32{VRMHips: e(0.55, 0, 0.06), VRMSpine: e(-0.15, 0, 0), VRMHead: e(-0.35, 0, 0), VRMLeftUpperArm: e(-0.3, 0, 0.9), VRMLeftLowerArm: e(0, -0.4, 0), VRMRightUpperArm: e(-0.3, 0, -0.9), VRMRightLowerArm: e(0, 0.4, 0), VRMLeftUpperLeg: e(0.25, 0, 0.05), VRMLeftLowerLeg: e(0.45, 0, 0), VRMRightUpperLeg: e(0.1, 0, -0.05), VRMRightLowerLeg: e(0.3, 0, 0)}},
		),
		bakeClip("dash", 0.5, true,
			vk{0, [3]float32{0, -0.08, 0}, map[int][3]float32{VRMHips: e(0.45, 0.05, 0), VRMSpine: e(0.15, 0, 0), VRMHead: e(-0.25, 0, 0), VRMLeftUpperArm: e(0.7, 0, -1.0), VRMLeftLowerArm: e(0, -0.2, 0), VRMRightUpperArm: e(0.7, 0, 1.0), VRMRightLowerArm: e(0, 0.2, 0), VRMLeftUpperLeg: e(-1.1, 0, 0), VRMLeftLowerLeg: e(1.3, 0, 0), VRMRightUpperLeg: e(0.5, 0, 0), VRMRightLowerLeg: e(0.6, 0, 0)}},
			vk{0.5, [3]float32{0, -0.1, 0}, map[int][3]float32{VRMHips: e(0.5, -0.05, 0), VRMSpine: e(0.18, 0, 0), VRMHead: e(-0.28, 0, 0), VRMLeftUpperArm: e(0.85, 0, -0.95), VRMLeftLowerArm: e(0, -0.25, 0), VRMRightUpperArm: e(0.85, 0, 0.95), VRMRightLowerArm: e(0, 0.25, 0), VRMLeftUpperLeg: e(-1.2, 0, 0), VRMLeftLowerLeg: e(1.4, 0, 0), VRMRightUpperLeg: e(0.6, 0, 0), VRMRightLowerLeg: e(0.7, 0, 0)}},
			vk{1, [3]float32{0, -0.08, 0}, map[int][3]float32{VRMHips: e(0.45, 0.05, 0), VRMSpine: e(0.15, 0, 0), VRMHead: e(-0.25, 0, 0), VRMLeftUpperArm: e(0.7, 0, -1.0), VRMLeftLowerArm: e(0, -0.2, 0), VRMRightUpperArm: e(0.7, 0, 1.0), VRMRightLowerArm: e(0, 0.2, 0), VRMLeftUpperLeg: e(-1.1, 0, 0), VRMLeftLowerLeg: e(1.3, 0, 0), VRMRightUpperLeg: e(0.5, 0, 0), VRMRightLowerLeg: e(0.6, 0, 0)}},
		),
		// Combo swing 1: a flat right-to-left slash with a lunge onto the left foot.
		bakeClip("attack_combo1", 0.5, false,
			vk{0, [3]float32{}, map[int][3]float32{VRMRightUpperArm: e(-0.4, 0, 0.9), VRMRightLowerArm: e(0, 0.6, 0)}},
			vk{0.3, [3]float32{0, -0.03, 0}, map[int][3]float32{VRMHips: e(0, -0.5, 0), VRMSpine: e(0, -0.3, 0), VRMRightUpperArm: e(0, -0.5, 0.1), VRMRightLowerArm: e(0, 0.5, 0), VRMLeftUpperArm: e(-0.5, 0, -1.0), VRMLeftLowerArm: e(0, -0.8, 0)}},
			vk{0.55, [3]float32{0, -0.06, 0.08}, map[int][3]float32{VRMHips: e(0.1, 0.55, 0), VRMSpine: e(0.1, 0.35, 0), VRMRightUpperArm: e(0, 1.5, 0.2), VRMRightLowerArm: e(0, 0.1, 0), VRMLeftUpperArm: e(0.3, 0, -1.1), VRMLeftUpperLeg: e(-0.5, 0, 0), VRMLeftLowerLeg: e(0.6, 0, 0), VRMRightUpperLeg: e(0.25, 0, 0)}},
			vk{1, [3]float32{0, -0.02, 0.04}, map[int][3]float32{VRMHips: e(0, 0.2, 0), VRMSpine: e(0, 0.1, 0), VRMRightUpperArm: e(-0.3, 0.6, 0.8), VRMRightLowerArm: e(0, 0.5, 0), VRMLeftUpperLeg: e(-0.2, 0, 0), VRMLeftLowerLeg: e(0.25, 0, 0)}},
		),
		// Combo swing 2: a crouched backhand that rises from low left to high right.
		bakeClip("attack_combo2", 0.5, false,
			vk{0, [3]float32{}, map[int][3]float32{VRMHips: e(0, 0.4, 0), VRMRightUpperArm: e(0, 1.3, 0.4), VRMRightLowerArm: e(0, 0.3, 0)}},
			vk{0.3, [3]float32{0, -0.1, 0}, map[int][3]float32{VRMHips: e(0, 0.6, 0), VRMSpine: e(0.2, 0, 0), VRMRightUpperArm: e(0.3, 1.2, 0.9), VRMRightLowerArm: e(0, 0.9, 0), VRMLeftUpperArm: e(0.2, 0, -1.2), VRMLeftUpperLeg: e(-0.3, 0, 0), VRMLeftLowerLeg: e(0.6, 0, 0), VRMRightUpperLeg: e(0.2, 0, 0), VRMRightLowerLeg: e(0.5, 0, 0)}},
			vk{0.6, [3]float32{0, 0.02, 0}, map[int][3]float32{VRMHips: e(0, -0.6, 0), VRMSpine: e(-0.1, -0.3, 0), VRMHead: e(-0.1, -0.2, 0), VRMRightUpperArm: e(0, -0.6, -0.6), VRMRightLowerArm: e(0, 0.1, 0), VRMLeftUpperArm: e(0.2, 0, -0.8), VRMRightUpperLeg: e(-0.35, 0, 0), VRMRightLowerLeg: e(0.4, 0, 0)}},
			vk{1, [3]float32{}, map[int][3]float32{VRMHips: e(0, -0.2, 0), VRMRightUpperArm: e(-0.3, 0.2, 0.6), VRMRightLowerArm: e(0, 0.4, 0)}},
		),
		// Combo finisher: a leap with both arms overhead and a two-handed slam into a deep lunge.
		bakeClip("attack_combo3", 0.7, false,
			vk{0, [3]float32{}, nil},
			vk{0.35, [3]float32{0, 0.25, 0}, map[int][3]float32{VRMHips: e(-0.25, 0, 0), VRMSpine: e(-0.2, 0, 0), VRMHead: e(-0.2, 0, 0), VRMLeftUpperArm: e(-0.2, 0, 1.4), VRMLeftLowerArm: e(0, -0.6, 0), VRMRightUpperArm: e(-0.2, 0, -1.4), VRMRightLowerArm: e(0, 0.6, 0), VRMLeftUpperLeg: e(-0.9, 0, 0), VRMLeftLowerLeg: e(1.4, 0, 0), VRMRightUpperLeg: e(-0.6, 0, 0), VRMRightLowerLeg: e(1.2, 0, 0)}},
			vk{0.6, [3]float32{0, -0.25, 0.1}, map[int][3]float32{VRMHips: e(0.45, 0, 0), VRMSpine: e(0.35, 0, 0), VRMHead: e(0.2, 0, 0), VRMLeftUpperArm: e(-0.9, 0, -1.25), VRMLeftLowerArm: e(0, -0.1, 0), VRMRightUpperArm: e(-0.9, 0, 1.25), VRMRightLowerArm: e(0, 0.1, 0), VRMLeftUpperLeg: e(-1.0, 0, 0), VRMLeftLowerLeg: e(1.4, 0, 0), VRMRightUpperLeg: e(0.6, 0, 0), VRMRightLowerLeg: e(0.9, 0, 0)}},
			vk{1, [3]float32{0, -0.1, 0.05}, map[int][3]float32{VRMHips: e(0.2, 0, 0), VRMSpine: e(0.1, 0, 0), VRMLeftUpperArm: e(-0.5, 0, -1.25), VRMRightUpperArm: e(-0.5, 0, 1.25), VRMLeftUpperLeg: e(-0.5, 0, 0), VRMLeftLowerLeg: e(0.8, 0, 0), VRMRightUpperLeg: e(0.3, 0, 0), VRMRightLowerLeg: e(0.5, 0, 0)}},
		),
		// Channel: both hands held out in front, pulsing as the spell flows.
		bakeClip("channel", 1.2, true,
			vk{0, [3]float32{}, map[int][3]float32{VRMSpine: e(-0.08, 0, 0), VRMHead: e(-0.15, 0, 0), VRMLeftUpperArm: e(-1.4, -0.3, -1.25), VRMLeftLowerArm: e(0, -0.5, 0), VRMRightUpperArm: e(-1.4, 0.3, 1.25), VRMRightLowerArm: e(0, 0.5, 0)}},
			vk{0.5, [3]float32{0, 0.02, 0}, map[int][3]float32{VRMSpine: e(-0.12, 0, 0), VRMHead: e(-0.2, 0, 0), VRMLeftUpperArm: e(-1.55, -0.38, -1.25), VRMLeftLowerArm: e(0, -0.35, 0), VRMRightUpperArm: e(-1.55, 0.38, 1.25), VRMRightLowerArm: e(0, 0.35, 0)}},
			vk{1, [3]float32{}, map[int][3]float32{VRMSpine: e(-0.08, 0, 0), VRMHead: e(-0.15, 0, 0), VRMLeftUpperArm: e(-1.4, -0.3, -1.25), VRMLeftLowerArm: e(0, -0.5, 0), VRMRightUpperArm: e(-1.4, 0.3, 1.25), VRMRightLowerArm: e(0, 0.5, 0)}},
		),
		// Hit: the body snaps back, the arms jerk up to guard and it recovers.
		bakeClip("hit", 0.4, false,
			vk{0, [3]float32{}, nil},
			vk{0.25, [3]float32{0, -0.04, -0.08}, map[int][3]float32{VRMHips: e(-0.25, 0, 0), VRMSpine: e(-0.25, 0, 0), VRMHead: e(-0.35, 0, 0.15), VRMLeftUpperArm: e(-0.6, 0, -0.7), VRMLeftLowerArm: e(0, -1.0, 0), VRMRightUpperArm: e(-0.6, 0, 0.7), VRMRightLowerArm: e(0, 1.0, 0), VRMLeftUpperLeg: e(0.15, 0, 0), VRMRightUpperLeg: e(-0.2, 0, 0), VRMRightLowerLeg: e(0.3, 0, 0)}},
			vk{1, [3]float32{}, nil},
		),
		// Mount: the rider's seated rhythm; buildMountMocapFrame places the legs on the saddle or sword.
		bakeClip("mount", 1.0, true,
			vk{0, [3]float32{}, map[int][3]float32{VRMSpine: e(0.04, 0, 0), VRMHead: e(-0.04, 0, 0), VRMLeftUpperArm: e(0, 0, -1.2), VRMLeftLowerArm: e(0, -0.5, 0), VRMRightUpperArm: e(0, 0, 1.2), VRMRightLowerArm: e(0, 0.5, 0), VRMLeftUpperLeg: e(-0.96, 0.1, 0.36), VRMLeftLowerLeg: e(1.12, 0, -0.08), VRMRightUpperLeg: e(-0.96, -0.1, -0.36), VRMRightLowerLeg: e(1.12, 0, 0.08)}},
			vk{0.5, [3]float32{0, -0.02, 0}, map[int][3]float32{VRMSpine: e(0.1, 0, 0), VRMChest: e(0.04, 0, 0), VRMHead: e(0.02, 0, 0), VRMLeftUpperArm: e(0.05, 0, -1.15), VRMLeftLowerArm: e(0, -0.6, 0), VRMRightUpperArm: e(0.05, 0, 1.15), VRMRightLowerArm: e(0, 0.6, 0), VRMLeftUpperLeg: e(-0.96, 0.1, 0.36), VRMLeftLowerLeg: e(1.12, 0, -0.08), VRMRightUpperLeg: e(-0.96, -0.1, -0.36), VRMRightLowerLeg: e(1.12, 0, 0.08)}},
			vk{1, [3]float32{}, map[int][3]float32{VRMSpine: e(0.04, 0, 0), VRMHead: e(-0.04, 0, 0), VRMLeftUpperArm: e(0, 0, -1.2), VRMLeftLowerArm: e(0, -0.5, 0), VRMRightUpperArm: e(0, 0, 1.2), VRMRightLowerArm: e(0, 0.5, 0), VRMLeftUpperLeg: e(-0.96, 0.1, 0.36), VRMLeftLowerLeg: e(1.12, 0, -0.08), VRMRightUpperLeg: e(-0.96, -0.1, -0.36), VRMRightLowerLeg: e(1.12, 0, 0.08)}},
		),
	}
	clips = append(clips, emoteClips()...)
	out := make(map[string]*VRMMocapClip, len(clips))
	for _, c := range clips {
		out[c.Name] = c
	}
	return out
})

// emoteClips authors one clip per EmoteNames entry. Looping emotes repeat while the emote lasts; the others play once and hold their last pose.
func emoteClips() []*VRMMocapClip {
	wave := func(z float32) map[int][3]float32 {
		return map[int][3]float32{VRMHead: e(0, 0.1, 0.08), VRMRightUpperArm: e(-0.2, 0, -1.1), VRMRightLowerArm: e(0, 0.3, z)}
	}
	cheer := func(arm, hop float32) vk {
		return vk{0, [3]float32{0, hop, 0}, map[int][3]float32{VRMHead: e(-0.3*hop/0.08, 0, 0), VRMLeftUpperArm: e(-0.15, 0, arm), VRMLeftLowerArm: e(0, -0.2, 0), VRMRightUpperArm: e(-0.15, 0, -arm), VRMRightLowerArm: e(0, 0.2, 0), VRMLeftUpperLeg: e(-0.2*hop/0.08, 0, 0), VRMLeftLowerLeg: e(0.4*hop/0.08, 0, 0), VRMRightUpperLeg: e(-0.2*hop/0.08, 0, 0), VRMRightLowerLeg: e(0.4*hop/0.08, 0, 0)}}
	}
	at := func(k vk, t float32) vk { k.t = t; return k }
	laugh := func(shake float32) map[int][3]float32 {
		return map[int][3]float32{VRMSpine: e(-0.15, 0, 0), VRMChest: e(shake, 0, 0), VRMHead: e(-0.35, 0, 0), VRMLeftUpperArm: e(-0.3, 0, -1.2), VRMLeftLowerArm: e(0, -0.9, 0), VRMRightUpperArm: e(-0.6, 0, 1.1), VRMRightLowerArm: e(0, 1.4, 0)}
	}
	clap := func(in, bend float32) map[int][3]float32 {
		return map[int][3]float32{VRMHead: e(-0.05, 0, 0), VRMLeftUpperArm: e(-1.2, -in, -1.25), VRMLeftLowerArm: e(0, -bend, 0), VRMRightUpperArm: e(-1.2, in, 1.25), VRMRightLowerArm: e(0, bend, 0)}
	}
	cry := func(chest, yaw float32) map[int][3]float32 {
		return map[int][3]float32{VRMSpine: e(0.2, 0, 0), VRMChest: e(chest, 0, 0), VRMHead: e(0.35, yaw, 0), VRMLeftUpperArm: e(-1.2, -0.4, -1.25), VRMLeftLowerArm: e(0, -2.0, 0), VRMRightUpperArm: e(-1.2, 0.4, 1.25), VRMRightLowerArm: e(0, 2.0, 0)}
	}
	dance := func(side float32, bounce float32) map[int][3]float32 {
		return map[int][3]float32{VRMHips: e(0, 0.35*side, 0.1*side), VRMSpine: e(0, -0.15*side, -0.08*side), VRMHead: e(0, -0.2*side, 0.1*side), VRMLeftUpperArm: e(-0.2, 0, 0.6*side-0.3*(1-side)/2), VRMLeftLowerArm: e(0, -0.8, 0), VRMRightUpperArm: e(-0.2, 0, 0.6*side+0.3*(1+side)/2), VRMRightLowerArm: e(0, 0.8, 0), VRMLeftUpperLeg: e(-0.4*bounce*max(side, 0), 0, 0), VRMLeftLowerLeg: e(0.7*bounce*max(side, 0), 0, 0), VRMRightUpperLeg: e(-0.4*bounce*max(-side, 0), 0, 0), VRMRightLowerLeg: e(0.7*bounce*max(-side, 0), 0, 0)}
	}
	praying := map[int][3]float32{VRMLeftUpperArm: e(-1.0, -0.5, -1.25), VRMLeftLowerArm: e(0, -1.6, 0), VRMRightUpperArm: e(-1.0, 0.5, 1.25), VRMRightLowerArm: e(0, 1.6, 0)}
	withBow := func(base map[int][3]float32, spine, head float32) map[int][3]float32 {
		out := make(map[int][3]float32, len(base)+2)
		for k, v := range base {
			out[k] = v
		}
		out[VRMSpine] = e(spine, 0, 0)
		out[VRMHead] = e(head, 0, 0)
		return out
	}
	bowDown := map[int][3]float32{VRMHips: e(0.15, 0, 0), VRMSpine: e(0.45, 0, 0), VRMChest: e(0.2, 0, 0), VRMHead: e(0.25, 0, 0), VRMLeftUpperArm: e(0.15, 0, -1.3), VRMRightUpperArm: e(0.15, 0, 1.3)}
	return []*VRMMocapClip{
		bakeClip("emote_wave", 1.2, true,
			vk{0, [3]float32{}, wave(0.4)}, vk{0.25, [3]float32{}, wave(-0.4)}, vk{0.5, [3]float32{}, wave(0.4)}, vk{0.75, [3]float32{}, wave(-0.4)}, vk{1, [3]float32{}, wave(0.4)}),
		bakeClip("emote_bow", 2.2, false,
			vk{0, [3]float32{}, nil}, vk{0.3, [3]float32{}, bowDown}, vk{0.7, [3]float32{}, bowDown}, vk{1, [3]float32{}, nil}),
		bakeClip("emote_dance", 1.6, true,
			vk{0, [3]float32{}, dance(1, 0)}, vk{0.25, [3]float32{0, -0.06, 0}, dance(1, 1)}, vk{0.5, [3]float32{}, dance(-1, 0)}, vk{0.75, [3]float32{0, -0.06, 0}, dance(-1, 1)}, vk{1, [3]float32{}, dance(1, 0)}),
		bakeClip("emote_cheer", 1.0, true,
			at(cheer(1.0, 0), 0), at(cheer(1.3, 0.08), 0.5), at(cheer(1.0, 0), 1)),
		bakeClip("emote_laugh", 0.8, true,
			vk{0, [3]float32{}, laugh(0.06)}, vk{0.25, [3]float32{0, -0.015, 0}, laugh(-0.06)}, vk{0.5, [3]float32{}, laugh(0.06)}, vk{0.75, [3]float32{0, -0.015, 0}, laugh(-0.06)}, vk{1, [3]float32{}, laugh(0.06)}),
		bakeClip("emote_sit", 1.2, false,
			vk{0, [3]float32{}, nil},
			vk{0.5, [3]float32{0, -0.35, 0}, map[int][3]float32{VRMSpine: e(0.25, 0, 0), VRMLeftUpperLeg: e(-1.2, 0, 0.05), VRMLeftLowerLeg: e(1.3, 0, 0), VRMRightUpperLeg: e(-1.2, 0, -0.05), VRMRightLowerLeg: e(1.3, 0, 0), VRMLeftUpperArm: e(0.2, 0, -1.2), VRMRightUpperArm: e(0.2, 0, 1.2)}},
			vk{1, [3]float32{0, -0.7, 0}, map[int][3]float32{VRMSpine: e(0.12, 0, 0), VRMHead: e(0.05, 0, 0), VRMLeftUpperLeg: e(-1.45, 0, 0.1), VRMLeftLowerLeg: e(0.25, 0, 0), VRMRightUpperLeg: e(-1.45, 0, -0.1), VRMRightLowerLeg: e(0.25, 0, 0), VRMLeftUpperArm: e(0.5, 0, -1.15), VRMLeftLowerArm: e(0, -0.1, 0), VRMRightUpperArm: e(0.5, 0, 1.15), VRMRightLowerArm: e(0, 0.1, 0)}}),
		bakeClip("emote_point", 0.6, false,
			vk{0, [3]float32{}, nil},
			vk{1, [3]float32{}, map[int][3]float32{VRMSpine: e(0, -0.15, 0), VRMHead: e(-0.05, -0.1, 0), VRMRightUpperArm: e(-1.55, 0.25, 1.25), VRMRightLowerArm: e(0, 0.05, 0), VRMLeftUpperArm: e(0.1, 0, -1.25)}}),
		bakeClip("emote_clap", 0.5, true,
			vk{0, [3]float32{}, clap(0.15, 1.0)}, vk{0.5, [3]float32{}, clap(0.45, 1.2)}, vk{1, [3]float32{}, clap(0.15, 1.0)}),
		bakeClip("emote_salute", 0.6, false,
			vk{0, [3]float32{}, nil},
			vk{1, [3]float32{}, map[int][3]float32{VRMSpine: e(-0.05, 0, 0), VRMHead: e(-0.05, 0, 0), VRMRightUpperArm: e(0, 0.5, 0.15), VRMRightLowerArm: e(0, 2.2, 0), VRMLeftUpperArm: e(0, 0, -1.3), VRMLeftLowerArm: e(0, 0, 0)}}),
		bakeClip("emote_cry", 1.4, true,
			vk{0, [3]float32{}, cry(0.1, 0.08)}, vk{0.5, [3]float32{0, -0.02, 0}, cry(0.2, -0.08)}, vk{1, [3]float32{}, cry(0.1, 0.08)}),
		bakeClip("emote_thank", 1.6, false,
			vk{0, [3]float32{}, nil}, vk{0.3, [3]float32{}, praying}, vk{0.6, [3]float32{}, withBow(praying, 0.35, 0.25)}, vk{1, [3]float32{}, withBow(praying, 0.1, 0.05)}),
		bakeClip("emote_kneel", 1.2, false,
			vk{0, [3]float32{}, nil},
			vk{1, [3]float32{0, -0.42, 0}, map[int][3]float32{VRMSpine: e(0.15, 0, 0), VRMHead: e(0.25, 0, 0), VRMLeftUpperLeg: e(-1.4, 0, 0), VRMLeftLowerLeg: e(1.45, 0, 0), VRMRightUpperLeg: e(0.1, 0, 0), VRMRightLowerLeg: e(1.55, 0, 0), VRMLeftUpperArm: e(-0.9, 0, -1.0), VRMLeftLowerArm: e(0, -0.9, 0), VRMRightUpperArm: e(-0.3, 0, 1.2), VRMRightLowerArm: e(0, 0.8, 0)}}),
	}
}

// ---- Retargeting onto the 16-bone -avatar rig ----

// neutralArmL and neutralArmR are the VRM upper-arm rotations of the neutral pose; the 16-bone rig's arms rest hanging down, so a VRM arm rotation carries over as its offset from these.
var (
	neutralArmL = stanceAxisQ(0, 0, -1.25)
	neutralArmR = stanceAxisQ(0, 0, 1.25)
)

// retargetToAnimeRig blends a VRM clip frame onto the 16-bone rig's pose by weight w. Both rigs face +Z with world-aligned rest bones; the 16-bone rig's *L limbs sit on -X, where the VRM right limbs are, so sides map by position.
func retargetToAnimeRig(fr VRMMocapFrame, pose anim3d.Pose, w float32) {
	if w <= 0 {
		return
	}
	set := func(j int, q math3d.Quat) {
		pose.Joints[j].Rot = quatSlerpShortest(pose.Joints[j].Rot, q.Norm(), w)
	}
	set(JointHips, fr.Rots[VRMHips])
	set(JointSpine, fr.Rots[VRMSpine])
	set(JointChest, fr.Rots[VRMChest].Mul(fr.Rots[VRMUpperChest]))
	set(JointNeck, fr.Rots[VRMNeck])
	set(JointHead, fr.Rots[VRMHead])
	set(JointArmL, fr.Rots[VRMRightUpperArm].Mul(neutralArmR.Inverse()))
	set(JointArmR, fr.Rots[VRMLeftUpperArm].Mul(neutralArmL.Inverse()))
	set(JointLegL, fr.Rots[VRMRightUpperLeg])
	set(JointLegR, fr.Rots[VRMLeftUpperLeg])
	pose.Joints[JointHips].Pos = pose.Joints[JointHips].Pos.Add(fr.HipsDelta.Scale(w))
}

// clipTime maps the seconds a state has lasted onto a clip: looping clips wrap, one-shot clips hold their last frame.
func clipTime(c *VRMMocapClip, stateSec float32) float32 {
	if c == nil || c.Loop || stateSec < c.Duration {
		return stateSec
	}
	return c.Duration
}
