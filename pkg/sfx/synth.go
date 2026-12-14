// Package sfx synthesizes procedural pure-Go WAV combat sound effects and plays
// them through NSGo Game's pkg/sound Mixer with zero external audio assets.
package sfx

import (
	"encoding/binary"
	"math"
)

const sampleRate = 22050

// CueKind identifies one procedural sound effect.
type CueKind uint8

const (
	CueHit CueKind = iota
	CueHeal
	CueInterrupt
	CueDispel
	CueTaunt
	CuePhase
	CueLoot
	CuePlayerHurt
	CueDodge
	CueCastFail
	CueAchievement
	CueHoTTick
	CueDoTTick
	CueAbsorb
	// CueDeath is the low falling toll played when a player dies.
	CueDeath
	// CueKill is the short bright confirmation when an enemy dies.
	CueKill
	// CueBuff is the soft rising shimmer of a buff landing on a player.
	CueBuff
	// CueDebuff is the dull falling buzz of a debuff landing on an enemy.
	CueDebuff
	// CuePanelOpen is the paper-flip tick of opening a UI panel.
	CuePanelOpen
	// CuePanelClose is the lower tick of closing a UI panel.
	CuePanelClose
	// CueError is the two-tone buzz of a refused request or error notice.
	CueError
	// CueLevelUp is the ascending fanfare of a level gain.
	CueLevelUp
	// CueQuestComplete is the warm chord of a finished quest.
	CueQuestComplete
	CueStepGrass
	CueStepStone
	CueStepWood
	CueStepSnow
	CueStepSand
	CueStepWater
	cueCount
)

// AllCues returns every procedural CueKind defined by this package.
func AllCues() []CueKind {
	return []CueKind{
		CueHit,
		CueHeal,
		CueInterrupt,
		CueDispel,
		CueTaunt,
		CuePhase,
		CueLoot,
		CuePlayerHurt,
		CueDodge,
		CueCastFail,
		CueAchievement,
		CueHoTTick,
		CueDoTTick,
		CueAbsorb,
		CueDeath,
		CueKill,
		CueBuff,
		CueDebuff,
		CuePanelOpen,
		CuePanelClose,
		CueError,
		CueLevelUp,
		CueQuestComplete,
		CueStepGrass, CueStepStone, CueStepWood, CueStepSnow, CueStepSand, CueStepWater,
	}
}

// ClipBytes synthesizes a self-contained 16-bit mono PCM WAV file for cue.
func ClipBytes(cue CueKind) []byte {
	return encodeWAV(cueSamples(cue))
}

// cueSamples renders cue and applies a short edge fade so every clip starts and ends on silence (no click when a voice starts, stops, or retriggers).
func cueSamples(cue CueKind) []float64 {
	var s []float64
	switch cue {
	case CueHeal:
		s = synthHeal()
	case CueInterrupt:
		s = synthInterrupt()
	case CueDispel:
		s = synthDispel()
	case CueTaunt:
		s = synthTaunt()
	case CuePhase:
		s = synthPhase()
	case CueLoot:
		s = synthLoot()
	case CuePlayerHurt:
		s = synthPlayerHurt()
	case CueDodge:
		s = synthDodge()
	case CueCastFail:
		s = synthCastFail()
	case CueAchievement:
		s = synthAchievement()
	case CueHoTTick:
		s = synthHoTTick()
	case CueDoTTick:
		s = synthDoTTick()
	case CueStepGrass, CueStepStone, CueStepWood, CueStepSnow, CueStepSand, CueStepWater:
		s = synthFootstep(cue)
	case CueAbsorb:
		s = synthAbsorb()
	case CueDeath:
		s = synthDeath()
	case CueKill:
		s = synthKill()
	case CueBuff:
		s = synthBuff()
	case CueDebuff:
		s = synthDebuff()
	case CuePanelOpen:
		s = synthPanelTick(1320, 0.7)
	case CuePanelClose:
		s = synthPanelTick(880, 0.6)
	case CueError:
		s = synthError()
	case CueLevelUp:
		s = synthLevelUp()
	case CueQuestComplete:
		s = synthQuestComplete()
	default:
		s = synthHit()
	}
	fadeEdges(s, sampleRate/1000, sampleRate*6/1000)
	return s
}

// fadeEdges applies linear fades of in and out samples to the start and end of s, forcing the first and last sample to exactly zero.
func fadeEdges(s []float64, in, out int) {
	n := len(s)
	for i := 0; i < in && i < n; i++ {
		s[i] *= float64(i) / float64(in)
	}
	for i := 0; i < out && i < n; i++ {
		s[n-1-i] *= float64(i) / float64(out)
	}
}

// A low heel impact precedes the sole scuff. Hard surfaces ring briefly, loose surfaces yield under the toe.
func synthFootstep(cue CueKind) []float64 {
	out := make([]float64, sampleRate*175/1000)
	var seed uint32 = 0x71a4bc25
	var low, mid float64
	for i := range out {
		t := float64(i) / sampleRate
		seed = seed*1664525 + 1013904223
		n := float64(int32(seed)) / (1 << 31)
		low += .09 * (n - low)
		mid += .46 * (n - mid)
		hit := math.Exp(-48 * t)
		toe := max(0, t-.024)
		scuff := toe * 68 * math.Exp(-33*toe)
		tau := 2 * math.Pi * t
		s := .31 * hit * math.Sin(tau*(104+53*hit))
		switch cue {
		case CueStepStone:
			s += math.Exp(-95*t)*(.33*(n-mid)+.15*math.Sin(tau*1260)) + .10*mid*scuff
		case CueStepWood:
			s += hit*(.27*math.Sin(tau*223)+.13*math.Sin(tau*489)+.17*mid) + .08*low*scuff
		case CueStepGrass:
			s += .39*low*hit + .31*(mid-low)*scuff*(.7+.3*math.Sin(tau*71))
		case CueStepSnow:
			s += .46*low*scuff + .29*(mid-low)*scuff*(.5+.5*math.Sin(tau*(77+460*t)))
		case CueStepSand:
			s += .28*mid*hit + .16*(n-mid)*scuff
		case CueStepWater:
			s += .32*mid*scuff + .15*math.Sin(tau*(365+1650*t))*scuff + .09*math.Sin(tau*(810+2100*t))*hit
		}
		out[i] = s
	}
	return out
}

func synthHit() []float64 {
	n := sampleRate * 110 / 1000
	out := make([]float64, n)
	var noise uint32 = 0x12345678
	for i := range n {
		t := float64(i) / sampleRate
		env := math.Exp(-t * 36.0)
		// Falling punch sine + short filtered transient noise.
		freq := 240.0*math.Exp(-t*18.0) + 65.0
		body := math.Sin(2 * math.Pi * freq * t)
		noise = noise*1664525 + 1013904223
		nz := (float64(int32(noise)) / float64(1<<31)) * math.Exp(-t*70.0)
		out[i] = 0.55 * (body*env + 0.35*nz)
	}
	return out
}

func synthHeal() []float64 {
	n := sampleRate * 230 / 1000
	out := make([]float64, n)
	notes := [3]float64{523.25, 659.25, 783.99} // C5, E5, G5
	for i := range n {
		t := float64(i) / sampleRate
		atk := math.Min(1.0, t/0.025)
		dec := math.Exp(-t * 9.5)
		var v float64
		for idx, f := range notes {
			delay := float64(idx) * 0.035
			if t < delay {
				continue
			}
			lt := t - delay
			v += math.Sin(2*math.Pi*f*lt) * math.Exp(-lt*11.0)
		}
		out[i] = 0.28 * atk * dec * v
	}
	return out
}

func synthInterrupt() []float64 {
	n := sampleRate * 190 / 1000
	out := make([]float64, n)
	partials := [4]float64{620.0, 1285.0, 1940.0, 2710.0}
	for i := range n {
		t := float64(i) / sampleRate
		var v float64
		for idx, f := range partials {
			decay := 14.0 + float64(idx)*7.0
			v += math.Sin(2*math.Pi*f*t) * math.Exp(-t*decay) / float64(idx+1)
		}
		out[i] = 0.52 * v
	}
	return out
}

func synthDispel() []float64 {
	n := sampleRate * 170 / 1000
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / sampleRate
		freq := 1180.0 - 420.0*(t/0.17)
		env := math.Min(1.0, t/0.01) * math.Exp(-t*14.0)
		v := math.Sin(2*math.Pi*freq*t) + 0.4*math.Sin(4*math.Pi*freq*t)
		out[i] = 0.38 * env * v
	}
	return out
}

func synthTaunt() []float64 {
	n := sampleRate * 220 / 1000
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / sampleRate
		env := math.Min(1.0, t/0.018) * math.Exp(-t*8.5)
		// Warm brassy low fifth (D3 + A3 with soft saturation).
		v := math.Sin(2*math.Pi*146.83*t) + 0.65*math.Sin(2*math.Pi*220.0*t) + 0.35*math.Sin(2*math.Pi*293.66*t)
		out[i] = 0.36 * env * math.Tanh(v)
	}
	return out
}

func synthPhase() []float64 {
	n := sampleRate * 320 / 1000
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / sampleRate
		env := math.Min(1.0, t/0.02) * math.Exp(-t*5.5)
		boom := math.Sin(2*math.Pi*(110.0-45.0*t)*t) * math.Exp(-t*9.0)
		sweep := math.Sin(2*math.Pi*(220.0+420.0*t)*t) * 0.45
		out[i] = 0.45 * env * (boom + sweep)
	}
	return out
}

func synthLoot() []float64 {
	n := sampleRate * 360 / 1000
	out := make([]float64, n)
	arp := [4]float64{523.25, 659.25, 783.99, 1046.50} // C5 E5 G5 C6
	for i := range n {
		t := float64(i) / sampleRate
		var v float64
		for idx, f := range arp {
			start := float64(idx) * 0.065
			if t < start {
				continue
			}
			lt := t - start
			atk := math.Min(1.0, lt/0.008)
			v += atk * math.Exp(-lt*8.5) * (math.Sin(2*math.Pi*f*lt) + 0.25*math.Sin(4*math.Pi*f*lt))
		}
		out[i] = 0.32 * v
	}
	return out
}

// synthPlayerHurt is a dull low thud with a short muffled noise grunt, deliberately darker than the outgoing CueHit so taking damage reads differently from dealing it.
func synthPlayerHurt() []float64 {
	n := sampleRate * 180 / 1000
	out := make([]float64, n)
	var noise uint32 = 0x2468ace1
	lp := 0.0
	for i := range n {
		t := float64(i) / sampleRate
		env := math.Min(1.0, t/0.004) * math.Exp(-t*17.0)
		freq := 150.0*math.Exp(-t*10.0) + 48.0
		body := math.Sin(2 * math.Pi * freq * t)
		noise = noise*1664525 + 1013904223
		nz := float64(int32(noise)) / float64(1<<31)
		lp += 0.08 * (nz - lp) // one-pole low-pass keeps the noise muffled
		out[i] = 0.6 * env * (body + 1.4*lp)
	}
	return out
}

// synthDodge is an airy band-limited noise whoosh that swells and fades with a rising filter sweep.
func synthDodge() []float64 {
	n := sampleRate * 200 / 1000
	out := make([]float64, n)
	var noise uint32 = 0x13579bdf
	lp, prev := 0.0, 0.0
	for i := range n {
		t := float64(i) / sampleRate
		x := t / 0.2
		env := math.Sin(math.Pi * x) // smooth swell, zero at both ends
		cut := 0.04 + 0.30*x         // filter opens as the dash travels
		noise = noise*1664525 + 1013904223
		nz := float64(int32(noise)) / float64(1<<31)
		lp += cut * (nz - lp)
		hp := lp - prev
		prev = lp
		out[i] = 0.45 * env * (0.6*lp + 1.6*hp)
	}
	return out
}

// synthCastFail is a short descending square-ish buzz (two pulses) signalling an ability could not be used.
func synthCastFail() []float64 {
	n := sampleRate * 170 / 1000
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / sampleRate
		gate := 1.0
		if t > 0.07 && t < 0.09 {
			gate = 0
		}
		env := math.Min(1.0, t/0.005) * math.Exp(-t*9.0) * gate
		freq := 220.0 - 60.0*(t/0.17)
		v := math.Tanh(3.0 * math.Sin(2*math.Pi*freq*t))
		out[i] = 0.22 * env * v
	}
	return out
}

// synthAchievement is a bright rising major fanfare (G4 C5 E5 then a sustained C6 chord) for achievements and milestones.
func synthAchievement() []float64 {
	n := sampleRate * 720 / 1000
	out := make([]float64, n)
	steps := [3]float64{392.00, 523.25, 659.25}
	final := [3]float64{523.25, 659.25, 1046.50}
	for i := range n {
		t := float64(i) / sampleRate
		var v float64
		for idx, f := range steps {
			start := float64(idx) * 0.09
			if t < start {
				continue
			}
			lt := t - start
			atk := math.Min(1.0, lt/0.006)
			v += atk * math.Exp(-lt*10.0) * (math.Sin(2*math.Pi*f*lt) + 0.3*math.Sin(4*math.Pi*f*lt))
		}
		if t >= 0.27 {
			lt := t - 0.27
			atk := math.Min(1.0, lt/0.012)
			tail := math.Min(1.0, float64(n-i)/(0.05*sampleRate))
			for _, f := range final {
				v += 0.7 * atk * tail * math.Exp(-lt*3.2) * (math.Sin(2*math.Pi*f*lt) + 0.2*math.Sin(6*math.Pi*f*lt))
			}
		}
		out[i] = 0.15 * v
	}
	return out
}

// synthHoTTick is a tiny soft high chime for periodic heal-over-time ticks; it is played at low volume.
func synthHoTTick() []float64 {
	n := sampleRate * 120 / 1000
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / sampleRate
		env := math.Min(1.0, t/0.01) * math.Exp(-t*26.0)
		v := math.Sin(2*math.Pi*1318.5*t) + 0.4*math.Sin(2*math.Pi*1975.5*t)
		out[i] = 0.3 * env * v
	}
	return out
}

// synthDoTTick is a short soft low sizzle for periodic damage-over-time ticks; it is played at low volume.
func synthDoTTick() []float64 {
	n := sampleRate * 110 / 1000
	out := make([]float64, n)
	var noise uint32 = 0x0badf00d
	prev := 0.0
	for i := range n {
		t := float64(i) / sampleRate
		env := math.Min(1.0, t/0.006) * math.Exp(-t*30.0)
		noise = noise*1664525 + 1013904223
		nz := float64(int32(noise)) / float64(1<<31)
		hp := nz - prev
		prev = nz
		body := math.Sin(2 * math.Pi * (180.0 - 300.0*t) * t)
		out[i] = 0.32 * env * (body + 0.35*hp)
	}
	return out
}

// synthAbsorb is a glassy shield "ting" (inharmonic bell partials) for damage soaked by an absorb shield.
func synthAbsorb() []float64 {
	n := sampleRate * 240 / 1000
	out := make([]float64, n)
	partials := [3]float64{880.0, 2376.0, 3520.0}
	for i := range n {
		t := float64(i) / sampleRate
		atk := math.Min(1.0, t/0.003)
		var v float64
		for idx, f := range partials {
			v += math.Sin(2*math.Pi*f*t) * math.Exp(-t*(12.0+float64(idx)*10.0)) / float64(idx+1)
		}
		out[i] = 0.34 * atk * v
	}
	return out
}

func encodeWAV[T float32 | float64](samples []T) []byte {
	const (
		channels      = 1
		bitsPerSample = 16
		blockAlign    = channels * bitsPerSample / 8
		byteRate      = sampleRate * blockAlign
	)
	dataSize := len(samples) * blockAlign
	buf := make([]byte, 44+dataSize)

	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")

	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	binary.LittleEndian.PutUint16(buf[32:34], blockAlign)
	binary.LittleEndian.PutUint16(buf[34:36], bitsPerSample)

	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))

	off := 44
	for _, v := range samples {
		s := float64(v)
		if math.IsNaN(s) || math.IsInf(s, 0) {
			s = 0
		}
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		pcm := int16(math.Round(s * 32767.0))
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(pcm))
		off += 2
	}
	return buf
}
