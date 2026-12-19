package toonchar

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// VRMMocapFrame holds one retargeted 18-bone humanoid pose frame in VRM 1.0 local bone space.
type VRMMocapFrame struct {
	HipsDelta math3d.Vec3
	Rots      [18]math3d.Quat
}

// VRMMocapClip holds one studio-authored humanoid motion-capture clip sampled at FPS.
type VRMMocapClip struct {
	Name     string
	Duration float32
	FPS      float32
	Loop     bool
	Frames   []VRMMocapFrame
}

// VRMMocapLibrary stores named retargeted VRM humanoid clips (idle, walk, jog, sprint, jump, cast, attack, death); transition and swimming clips are optional, and ClipFor adds the procedural clips of char_clips.go for the other animation states.
type VRMMocapLibrary struct {
	Clips       map[string]*VRMMocapClip
	clipIdle    *VRMMocapClip
	clipWalk    *VRMMocapClip
	clipJog     *VRMMocapClip
	clipSprint  *VRMMocapClip
	clipJump    *VRMMocapClip
	clipTakeoff *VRMMocapClip
	clipLand    *VRMMocapClip
	clipTread   *VRMMocapClip
	clipSwim    *VRMMocapClip
	clipCast    *VRMMocapClip
	clipAttack  *VRMMocapClip
	clipDeath   *VRMMocapClip
	// The procedural clips of char_clips.go (unless the bundle carries clips of the same names).
	clipGlide   *VRMMocapClip
	clipDash    *VRMMocapClip
	clipCombo   [3]*VRMMocapClip
	clipChannel *VRMMocapClip
	clipHit     *VRMMocapClip
	clipMount   *VRMMocapClip
	indexed     bool
}

func (l *VRMMocapLibrary) ensureIndex() {
	if l == nil || l.indexed {
		return
	}
	l.clipIdle = l.Clips["idle"]
	l.clipWalk = l.Clips["walk"]
	l.clipJog = l.Clips["jog"]
	l.clipSprint = l.Clips["sprint"]
	l.clipJump = l.Clips["jump"]
	l.clipTakeoff = l.Clips["takeoff"]
	l.clipLand = l.Clips["land"]
	l.clipTread = l.Clips["tread"]
	l.clipSwim = l.Clips["swim"]
	l.clipCast = l.Clips["cast"]
	l.clipAttack = l.Clips["attack"]
	l.clipDeath = l.Clips["death"]
	l.clipGlide = l.ClipFor(CharGlide, "")
	l.clipDash = l.ClipFor(CharDash, "")
	for i := range l.clipCombo {
		l.clipCombo[i] = l.ClipFor(CharAttack1+CharAnimState(i), "")
	}
	l.clipChannel = l.ClipFor(CharChannel, "")
	l.clipHit = l.ClipFor(CharHit, "")
	l.clipMount = l.ClipFor(CharMount, "")
	l.indexed = true
}

var (
	defaultMocapMu  sync.RWMutex
	defaultMocapLib *VRMMocapLibrary
)

// SetDefaultVRMMocap registers the embedded mocap library used automatically by VRMAnimator.
func SetDefaultVRMMocap(lib *VRMMocapLibrary) {
	defaultMocapMu.Lock()
	defaultMocapLib = lib
	defaultMocapMu.Unlock()
}

// DefaultVRMMocap returns the currently registered default mocap library (or nil).
func DefaultVRMMocap() *VRMMocapLibrary {
	defaultMocapMu.RLock()
	lib := defaultMocapLib
	defaultMocapMu.RUnlock()
	return lib
}

// LoadVRMMocapBytes decodes a compact binary "VMOC" v1 clip bundle baked by assets_src/anims/bake_mocap.go.
func LoadVRMMocapBytes(raw []byte) (*VRMMocapLibrary, error) {
	if len(raw) < 12 || string(raw[0:4]) != "VMOC" {
		return nil, fmt.Errorf("toonchar: invalid VMOC header")
	}
	ver := binary.LittleEndian.Uint32(raw[4:8])
	if ver != 1 {
		return nil, fmt.Errorf("toonchar: unsupported VMOC version %d", ver)
	}
	clipCount := int(binary.LittleEndian.Uint32(raw[8:12]))
	off := 12
	lib := &VRMMocapLibrary{Clips: make(map[string]*VRMMocapClip, clipCount)}

	readF32 := func() (float32, error) {
		if off+4 > len(raw) {
			return 0, fmt.Errorf("toonchar: truncated VMOC float32")
		}
		v := math.Float32frombits(binary.LittleEndian.Uint32(raw[off : off+4]))
		off += 4
		return v, nil
	}

	for range clipCount {
		if off+2 > len(raw) {
			return nil, fmt.Errorf("toonchar: truncated VMOC clip name len")
		}
		nLen := int(binary.LittleEndian.Uint16(raw[off : off+2]))
		off += 2
		if off+nLen+13 > len(raw) {
			return nil, fmt.Errorf("toonchar: truncated VMOC clip header")
		}
		name := string(raw[off : off+nLen])
		off += nLen
		dur, err := readF32()
		if err != nil {
			return nil, err
		}
		fps, err := readF32()
		if err != nil {
			return nil, err
		}
		loop := raw[off] != 0
		off++
		frameCount := int(binary.LittleEndian.Uint32(raw[off : off+4]))
		off += 4
		frames := make([]VRMMocapFrame, frameCount)
		for fi := range frameCount {
			hx, err := readF32()
			if err != nil {
				return nil, err
			}
			hy, err := readF32()
			if err != nil {
				return nil, err
			}
			hz, err := readF32()
			if err != nil {
				return nil, err
			}
			fr := VRMMocapFrame{HipsDelta: math3d.Vec3{X: hx, Y: hy, Z: hz}}
			for b := range 18 {
				qx, err := readF32()
				if err != nil {
					return nil, err
				}
				qy, err := readF32()
				if err != nil {
					return nil, err
				}
				qz, err := readF32()
				if err != nil {
					return nil, err
				}
				qw, err := readF32()
				if err != nil {
					return nil, err
				}
				fr.Rots[b] = math3d.Quat{X: qx, Y: qy, Z: qz, W: qw}.Norm()
			}
			frames[fi] = fr
		}
		lib.Clips[name] = &VRMMocapClip{
			Name:     name,
			Duration: dur,
			FPS:      fps,
			Loop:     loop,
			Frames:   frames,
		}
	}
	if len(lib.Clips) == 0 {
		return nil, fmt.Errorf("toonchar: VMOC bundle contains no clips")
	}
	lib.ensureIndex()
	return lib, nil
}

// SampleNorm evaluates a clip at normalized phase u in [0, 1] (wrapping if Loop).
func (c *VRMMocapClip) SampleNorm(u float32) VRMMocapFrame {
	if c == nil || len(c.Frames) == 0 {
		var out VRMMocapFrame
		for b := range 18 {
			out.Rots[b] = math3d.QuatIdentity()
		}
		return out
	}
	if len(c.Frames) == 1 {
		return c.Frames[0]
	}
	if c.Loop {
		u = u - float32(math.Floor(float64(u)))
	} else {
		u = clamp01(u)
	}
	fIdx := u * float32(len(c.Frames)-1)
	i0 := int(fIdx)
	if i0 >= len(c.Frames)-1 {
		return c.Frames[len(c.Frames)-1]
	}
	i1 := i0 + 1
	frac := fIdx - float32(i0)
	return blendMocapFrames(c.Frames[i0], c.Frames[i1], frac)
}

// SampleTime evaluates a clip at time tSec (wrapping if Loop).
func (c *VRMMocapClip) SampleTime(tSec float32) VRMMocapFrame {
	if c == nil || c.Duration <= 1e-5 {
		return c.SampleNorm(0)
	}
	return c.SampleNorm(tSec / c.Duration)
}

func blendMocapFrames(a, b VRMMocapFrame, t float32) VRMMocapFrame {
	t = clamp01(t)
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	var out VRMMocapFrame
	out.HipsDelta = a.HipsDelta.Lerp(b.HipsDelta, t)
	for i := range 18 {
		out.Rots[i] = quatSlerpShortest(a.Rots[i], b.Rots[i], t)
	}
	return out
}

func quatSlerpShortest(a, b math3d.Quat, t float32) math3d.Quat {
	dot := a.X*b.X + a.Y*b.Y + a.Z*b.Z + a.W*b.W
	if dot < 0 {
		dot = -dot
		b = math3d.Quat{X: -b.X, Y: -b.Y, Z: -b.Z, W: -b.W}
	}
	// Fast NLerp for small angles (covers 95%+ of adjacent 30fps mocap keyframes
	// with < 0.001 rad error and zero trig calls).
	if dot > 0.96 {
		x := a.X + t*(b.X-a.X)
		y := a.Y + t*(b.Y-a.Y)
		z := a.Z + t*(b.Z-a.Z)
		w := a.W + t*(b.W-a.W)
		invLen := float32(1.0 / math.Sqrt(float64(x*x+y*y+z*z+w*w)))
		return math3d.Quat{X: x * invLen, Y: y * invLen, Z: z * invLen, W: w * invLen}
	}
	if dot > 1 {
		dot = 1
	}
	theta := float32(math.Acos(float64(dot)))
	invSinT := float32(1.0 / math.Sqrt(float64(1.0-dot*dot)))
	w0 := float32(math.Sin(float64((1-t)*theta))) * invSinT
	w1 := float32(math.Sin(float64(t*theta))) * invSinT
	return math3d.Quat{
		X: w0*a.X + w1*b.X,
		Y: w0*a.Y + w1*b.Y,
		Z: w0*a.Z + w1*b.Z,
		W: w0*a.W + w1*b.W,
	}
}

// spring2D tracks a simple critically-damped 2-axis angular spring (pitch X, roll/sway Z).
type spring2D struct {
	x, vx float32
	z, vz float32
}

func (s *spring2D) step(targetX, targetZ, stiffness, damping, dt float32) {
	ax := (targetX-s.x)*stiffness - s.vx*damping
	az := (targetZ-s.z)*stiffness - s.vz*damping
	s.vx += ax * dt
	s.vz += az * dt
	s.x += s.vx * dt
	s.z += s.vz * dt
	// Clamp angular excursions to realistic cloth/hair limits so nothing ever folds inside out.
	s.x = clampRange(s.x, -0.78, 0.78)
	s.z = clampRange(s.z, -0.65, 0.65)
}

func clampRange(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
