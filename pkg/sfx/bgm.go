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

	// Gentle C Lydian harp arpeggio (16 notes over 4 seconds = 0.25s per note).
	notes := [16]float64{
		261.63, 329.63, 392.00, 493.88,
		523.25, 493.88, 392.00, 329.63,
		293.66, 369.99, 440.00, 587.33,
		523.25, 440.00, 392.00, 329.63,
	}
	const stepSec = durSec / float64(len(notes))

	for i := range n {
		t := float64(i) / sampleRate
		// Warm low pad (C3 + G3) with gentle breathing envelope.
		pad := 0.14*math.Sin(2*math.Pi*130.81*t) + 0.09*math.Sin(2*math.Pi*196.00*t)
		pad *= 0.85 + 0.15*math.Sin(2*math.Pi*t/durSec)

		// Plucked harp voice (current and previous note tail for smooth overlap).
		idx := int(t / stepSec)
		if idx >= len(notes) {
			idx = len(notes) - 1
		}
		var harp float64
		for k := max(0, idx-2); k <= idx; k++ {
			lt := t - float64(k)*stepSec
			if lt < 0 {
				continue
			}
			f := notes[k]
			env := math.Min(1.0, lt/0.012) * math.Exp(-lt*4.6)
			harp += env * (0.20*math.Sin(2*math.Pi*f*lt) + 0.06*math.Sin(4*math.Pi*f*lt))
		}
		out[i] = loopEdgeTaper(i, n) * (pad + harp)
	}
	return out
}

func synthDungeonBGM() []float64 {
	const durSec = 4.0
	n := int(sampleRate * durSec)
	out := make([]float64, n)

	// Driving D minor orchestral ostinato (16 eighth-note pulses).
	arp := [16]float64{
		293.66, 349.23, 440.00, 587.33,
		523.25, 440.00, 349.23, 440.00,
		261.63, 329.63, 392.00, 523.25,
		466.16, 440.00, 392.00, 329.63,
	}
	bass := [4]float64{73.42, 73.42, 65.41, 69.30} // D2, D2, C2, C#2/A1 tension
	const stepSec = durSec / float64(len(arp))

	for i := range n {
		t := float64(i) / sampleRate
		bar := int(t) % len(bass)
		bf := bass[bar]
		beatPhase := math.Mod(t, 0.5)
		bassEnv := math.Min(1.0, beatPhase/0.01) * math.Exp(-beatPhase*4.2)
		low := 0.22 * bassEnv * math.Tanh(1.6*math.Sin(2*math.Pi*bf*t)+0.5*math.Sin(4*math.Pi*bf*t))

		idx := int(t / stepSec)
		if idx >= len(arp) {
			idx = len(arp) - 1
		}
		var lead float64
		for k := max(0, idx-1); k <= idx; k++ {
			lt := t - float64(k)*stepSec
			if lt < 0 {
				continue
			}
			f := arp[k]
			env := math.Min(1.0, lt/0.008) * math.Exp(-lt*7.2)
			lead += env * (0.16*math.Sin(2*math.Pi*f*lt) + 0.07*math.Sin(6*math.Pi*f*lt))
		}
		out[i] = loopEdgeTaper(i, n) * (low + lead)
	}
	return out
}

func loopEdgeTaper(i, total int) float64 {
	const fadeSamples = 256
	if i < fadeSamples {
		return float64(i) / fadeSamples
	}
	if rem := total - 1 - i; rem < fadeSamples {
		return float64(rem) / fadeSamples
	}
	return 1.0
}
