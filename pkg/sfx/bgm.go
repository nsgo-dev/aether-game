package sfx

import (
	"math"
	"sync"
)

var (
	hubBGMOnce     sync.Once
	hubBGMData     []byte
	dungeonBGMOnce sync.Once
	dungeonBGMData []byte
)

// HubBGMBytes returns a seamless 4-second procedural Mondstadt-inspired
// Lydian harp and soft wind-pad WAV loop for the Sanctuary Hub.
func HubBGMBytes() []byte {
	hubBGMOnce.Do(func() {
		hubBGMData = encodeWAV(synthHubBGM())
	})
	return hubBGMData
}

// DungeonBGMBytes returns a seamless 4-second procedural heroic encounter
// arpeggio and pulse bass WAV loop for dungeon combat.
func DungeonBGMBytes() []byte {
	dungeonBGMOnce.Do(func() {
		dungeonBGMData = encodeWAV(synthDungeonBGM())
	})
	return dungeonBGMData
}

func synthHubBGM() []float64 {
	const durSec = 4.0
	n := int(sampleRate * durSec)
	out := make([]float64, n)

	// Pass 1: Warm low pad (C3 + G3) with gentle breathing envelope using recursive
	// quadrature oscillators (zero per-sample math.Sin calls).
	s1, c1 := 0.0, 1.0
	ds1, dc1 := math.Sincos(2 * math.Pi * 130.81 / sampleRate)
	s2, c2 := 0.0, 1.0
	ds2, dc2 := math.Sincos(2 * math.Pi * 196.00 / sampleRate)
	sb, cb := 0.0, 1.0
	dsb, dcb := math.Sincos(2 * math.Pi / (sampleRate * durSec))
	for i := range n {
		out[i] = (0.14*s1 + 0.09*s2) * (0.85 + 0.15*sb)
		s1, c1 = s1*dc1+c1*ds1, c1*dc1-s1*ds1
		s2, c2 = s2*dc2+c2*ds2, c2*dc2-s2*ds2
		sb, cb = sb*dcb+cb*dsb, cb*dcb-sb*dsb
	}

	// Pass 2: Gentle C Lydian harp arpeggio (16 notes over 4 seconds = 0.25s per note),
	// each note overlapping 3 steps (0.75s tail) with 2nd harmonic via 2*s*c identity.
	notes := [16]float64{
		261.63, 329.63, 392.00, 493.88,
		523.25, 493.88, 392.00, 329.63,
		293.66, 369.99, 440.00, 587.33,
		523.25, 440.00, 392.00, 329.63,
	}
	tailSamples := (3 * n) / len(notes)
	attackSamples := int(math.Round(0.012 * sampleRate))
	invAttack := 1.0 / float64(attackSamples)
	decayStep := math.Exp(-4.6 / sampleRate)

	for k, f := range notes {
		start := (k * n) / len(notes)
		end := min(n, start+tailSamples)
		s, c := 0.0, 1.0
		ds, dc := math.Sincos(2 * math.Pi * f / sampleRate)
		env := 1.0
		for i := start; i < end; i++ {
			age := i - start
			e := env
			if age < attackSamples {
				e *= float64(age) * invAttack
			}
			// sin(2x) = 2*sin(x)*cos(x)
			out[i] += e * (0.20*s + 0.12*s*c)
			s, c = s*dc+c*ds, c*dc-s*ds
			env *= decayStep
		}
	}

	applyLoopEdgeTaper(out)
	return out
}

func synthDungeonBGM() []float64 {
	const durSec = 4.0
	n := int(sampleRate * durSec)
	out := make([]float64, n)

	// Pass 1: Pulsing D minor bass ostinato (8 half-second pulses over 4 bars).
	bass := [4]float64{73.42, 73.42, 65.41, 69.30}
	halfSecSamples := sampleRate / 2
	bassAtkSamples := int(math.Round(0.01 * sampleRate))
	invBassAtk := 1.0 / float64(bassAtkSamples)
	bassDecay := math.Exp(-4.2 / sampleRate)

	for bar, bf := range bass {
		barStart := bar * int(sampleRate)
		s, c := math.Sincos(2 * math.Pi * bf * float64(barStart) / sampleRate)
		ds, dc := math.Sincos(2 * math.Pi * bf / sampleRate)
		for half := range 2 {
			pStart := barStart + half*halfSecSamples
			pEnd := min(n, pStart+halfSecSamples)
			env := 1.0
			for i := pStart; i < pEnd; i++ {
				age := i - pStart
				e := env
				if age < bassAtkSamples {
					e *= float64(age) * invBassAtk
				}
				x := 1.6*s + 1.0*s*c
				// Fast Padé tanh approximation accurate to <0.002 on [-2.6, 2.6].
				x2 := x * x
				th := x * (27.0 + x2) / (27.0 + 9.0*x2)
				if th > 1.0 {
					th = 1.0
				} else if th < -1.0 {
					th = -1.0
				}
				out[i] = 0.22 * e * th
				s, c = s*dc+c*ds, c*dc-s*ds
				env *= bassDecay
			}
		}
	}

	// Pass 2: Driving D minor orchestral arpeggio (16 eighth-note pulses, 2-step overlap).
	arp := [16]float64{
		293.66, 349.23, 440.00, 587.33,
		523.25, 440.00, 349.23, 440.00,
		261.63, 329.63, 392.00, 523.25,
		466.16, 440.00, 392.00, 329.63,
	}
	tailSamples := (2 * n) / len(arp)
	leadAtkSamples := int(math.Round(0.008 * sampleRate))
	invLeadAtk := 1.0 / float64(leadAtkSamples)
	leadDecay := math.Exp(-7.2 / sampleRate)

	for k, f := range arp {
		start := (k * n) / len(arp)
		end := min(n, start+tailSamples)
		s, c := 0.0, 1.0
		ds, dc := math.Sincos(2 * math.Pi * f / sampleRate)
		env := 1.0
		for i := start; i < end; i++ {
			age := i - start
			e := env
			if age < leadAtkSamples {
				e *= float64(age) * invLeadAtk
			}
			// sin(3x) = sin(x)*(3 - 4*sin^2(x))
			s3 := s * (3.0 - 4.0*s*s)
			out[i] += e * (0.16*s + 0.07*s3)
			s, c = s*dc+c*ds, c*dc-s*ds
			env *= leadDecay
		}
	}

	applyLoopEdgeTaper(out)
	return out
}

func applyLoopEdgeTaper(out []float64) {
	const fadeSamples = 256
	n := len(out)
	limit := min(fadeSamples, n)
	for i := range limit {
		t := float64(i) / fadeSamples
		out[i] *= t
		out[n-1-i] *= t
	}
}
