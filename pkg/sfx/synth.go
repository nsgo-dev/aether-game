// Package sfx synthesizes procedural pure-Go WAV combat sound effects and plays
// them through NSGo Game's pkg/sound Mixer with zero external audio assets.
package sfx

import (
	"encoding/binary"
	"math"
)

const sampleRate = 22050

// CueKind identifies one procedural combat or progression sound effect.
type CueKind uint8

const (
	CueHit CueKind = iota
	CueHeal
	CueInterrupt
	CueDispel
	CueTaunt
	CuePhase
	CueLoot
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
	}
}

// ClipBytes synthesizes a self-contained 16-bit mono PCM WAV file for cue.
func ClipBytes(cue CueKind) []byte {
	switch cue {
	case CueHit:
		return encodeWAV(synthHit())
	case CueHeal:
		return encodeWAV(synthHeal())
	case CueInterrupt:
		return encodeWAV(synthInterrupt())
	case CueDispel:
		return encodeWAV(synthDispel())
	case CueTaunt:
		return encodeWAV(synthTaunt())
	case CuePhase:
		return encodeWAV(synthPhase())
	case CueLoot:
		return encodeWAV(synthLoot())
	default:
		return encodeWAV(synthHit())
	}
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
