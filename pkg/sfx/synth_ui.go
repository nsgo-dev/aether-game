package sfx

import "math"

// tone adds one decaying sine partial with a short attack to out, starting at startSec.
func tone(out []float64, startSec, freq, amp, decay, h2 float64) {
	start := int(startSec * sampleRate)
	for i := start; i < len(out); i++ {
		lt := float64(i-start) / sampleRate
		atk := math.Min(1.0, lt/0.006)
		out[i] += amp * atk * math.Exp(-lt*decay) * (math.Sin(2*math.Pi*freq*lt) + h2*math.Sin(4*math.Pi*freq*lt))
	}
}

// synthDeath is a low falling minor toll (A3 F3 D3) with a long tail, so a player death reads as a heavy moment rather than another hit.
func synthDeath() []float64 {
	out := make([]float64, sampleRate*900/1000)
	for idx, f := range [3]float64{220.00, 174.61, 146.83} {
		tone(out, float64(idx)*0.16, f, 0.22, 3.4, 0.35)
	}
	return out
}

// synthKill is a short bright two-note confirmation (E6 then B6) for an enemy kill.
func synthKill() []float64 {
	out := make([]float64, sampleRate*240/1000)
	tone(out, 0, 1318.51, 0.18, 16, 0.2)
	tone(out, 0.06, 1975.53, 0.16, 18, 0.15)
	return out
}

// synthBuff is a soft rising shimmer: a sine glide from 660 Hz to 1320 Hz with a gentle tremolo.
func synthBuff() []float64 {
	n := sampleRate * 320 / 1000
	out := make([]float64, n)
	phase := 0.0
	for i := range n {
		t := float64(i) / sampleRate
		freq := 660 * math.Pow(2, t/0.32)
		phase += 2 * math.Pi * freq / sampleRate
		env := math.Min(1.0, t/0.03) * math.Exp(-t*5.5)
		out[i] = 0.2 * env * (0.8 + 0.2*math.Sin(2*math.Pi*18*t)) * math.Sin(phase)
	}
	return out
}

// synthDebuff is a dull falling buzz: a clipped glide from 330 Hz down to 165 Hz.
func synthDebuff() []float64 {
	n := sampleRate * 300 / 1000
	out := make([]float64, n)
	phase := 0.0
	for i := range n {
		t := float64(i) / sampleRate
		freq := 330 * math.Pow(0.5, t/0.3)
		phase += 2 * math.Pi * freq / sampleRate
		env := math.Min(1.0, t/0.01) * math.Exp(-t*7)
		out[i] = 0.16 * env * math.Tanh(2.4*math.Sin(phase))
	}
	return out
}

// synthPanelTick is a short paper-flip tick: a damped sine at freq over a burst of filtered noise; drive scales the noise share.
func synthPanelTick(freq, drive float64) []float64 {
	n := sampleRate * 70 / 1000
	out := make([]float64, n)
	var noise uint32 = 0x9e3779b9
	lp := 0.0
	for i := range n {
		t := float64(i) / sampleRate
		noise = noise*1664525 + 1013904223
		nz := float64(int32(noise)) / float64(1<<31)
		lp += 0.35 * (nz - lp)
		out[i] = 0.2 * math.Exp(-t*60) * (math.Sin(2*math.Pi*freq*t) + drive*lp)
	}
	return out
}

// synthError is a two-tone descending square-ish buzz (B4 then F4, a tritone apart) for refused requests and error notices.
func synthError() []float64 {
	n := sampleRate * 260 / 1000
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / sampleRate
		freq := 493.88
		lt := t
		if t >= 0.12 {
			freq = 349.23
			lt = t - 0.12
		}
		env := math.Min(1.0, lt/0.004) * math.Exp(-lt*14)
		out[i] = 0.14 * env * math.Tanh(3*math.Sin(2*math.Pi*freq*t))
	}
	return out
}

// synthLevelUp is an ascending major arpeggio (C5 E5 G5 C6 E6) that lands on a sustained shimmering C major chord.
func synthLevelUp() []float64 {
	out := make([]float64, sampleRate*1100/1000)
	for idx, f := range [5]float64{523.25, 659.25, 783.99, 1046.50, 1318.51} {
		tone(out, float64(idx)*0.075, f, 0.12, 9, 0.25)
	}
	for _, f := range [3]float64{523.25, 659.25, 783.99} {
		tone(out, 0.4, f, 0.1, 2.6, 0.2)
		tone(out, 0.4, f*2.003, 0.03, 3.2, 0)
	}
	return out
}

// synthQuestComplete is a warm IV-I cadence (F major then C major chord) for a finished quest.
func synthQuestComplete() []float64 {
	out := make([]float64, sampleRate*800/1000)
	for _, f := range [3]float64{349.23, 440.00, 523.25} {
		tone(out, 0, f, 0.1, 6, 0.3)
	}
	for _, f := range [4]float64{261.63, 392.00, 523.25, 659.25} {
		tone(out, 0.22, f, 0.1, 3.4, 0.3)
	}
	return out
}
