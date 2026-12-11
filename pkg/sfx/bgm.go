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
	bossBGMOnce    sync.Once
	bossBGMData    []byte
)

// HubBGMBytes returns the Sanctuary Hub theme: a seamless ~91 s, 32-bar, 84 BPM procedural C-major/Lydian piece in four 8-bar sections (harp intro, flute theme, bridge, octave-up reprise).
func HubBGMBytes() []byte {
	hubBGMOnce.Do(func() {
		hubBGMData = encodeWAV(renderHubBGM(bgmYield))
	})
	return hubBGMData
}

// DungeonBGMBytes returns the dungeon combat theme: a seamless ~76 s, 40-bar, 126 BPM procedural D-minor piece in five 8-bar sections (ostinato intro, drive, theme, half-time breakdown, climax).
func DungeonBGMBytes() []byte {
	dungeonBGMOnce.Do(func() {
		dungeonBGMData = encodeWAV(renderDungeonBGM(bgmYield))
	})
	return dungeonBGMData
}

// BossBGMBytes returns the boss-encounter theme: a seamless ~55 s, 32-bar, 140 BPM procedural E-minor/Phrygian piece in four 8-bar sections (war-drum intro, riff, theme, double-time climax).
func BossBGMBytes() []byte {
	bossBGMOnce.Do(func() {
		bossBGMData = encodeWAV(renderBossBGM(bgmYield))
	})
	return bossBGMData
}

// yieldTo calls yield when it is non-nil; renderers call it after every bar and phrase so js/wasm builds can hand the single thread back to the browser between bounded chunks.
func yieldTo(yield func()) {
	if yield != nil {
		yield()
	}
}

const (
	beatsPerBar = 4
	hubBPM      = 84
	hubBars     = 32
	dungeonBPM  = 126
	dungeonBars = 40
	bossBPM     = 140
	bossBars    = 32
	// bgmPeak is the normalized peak level; music sits under the combat SFX and the mixer's music bus scales it further.
	bgmPeak = 0.6
)

// samplesPerBeat returns the beat length in samples. Every tempo divides sampleRate*60 exactly (84 BPM = 15750, 126 BPM = 10500, 140 BPM = 9450), so every bar starts on a whole sample and the loop period is exactly bars*4 beats.
func samplesPerBeat(bpm int) int {
	return sampleRate * 60 / bpm
}

// loopTrack is a mono mix buffer whose writes wrap modulo its length, so note tails that run past the end land at the start and the loop seam stays continuous.
type loopTrack struct {
	out []float32
	spb int
}

func newLoopTrack(bpm, bars int) *loopTrack {
	spb := samplesPerBeat(bpm)
	return &loopTrack{out: make([]float32, spb*beatsPerBar*bars), spb: spb}
}

// at returns the sample index of a beat offset within a bar.
func (t *loopTrack) at(bar int, beat float64) int {
	return bar*beatsPerBar*t.spb + int(math.Round(beat*float64(t.spb)))
}

func (t *loopTrack) beats(b float64) int {
	return int(math.Round(b * float64(t.spb)))
}

func (t *loopTrack) add(i int, v float64) {
	n := len(t.out)
	if i >= n {
		i -= n
	}
	t.out[i] += float32(v)
}

// span clamps a note's start into the loop and its length to at most one loop.
func (t *loopTrack) span(start, length int) (int, int) {
	n := len(t.out)
	start %= n
	if start < 0 {
		start += n
	}
	return start, min(length, n)
}

func edgeEnv(age, length, atk, rel int) float64 {
	e := 1.0
	if age < atk {
		e = float64(age) / float64(atk)
	}
	if r := length - age; r < rel {
		e *= float64(r) / float64(rel)
	}
	return e
}

func mtof(midi int) float64 {
	return 440 * math.Pow(2, float64(midi-69)/12)
}

// pluck renders a decaying harp/arp tone with a 2nd harmonic (recursive quadrature oscillator, no per-sample trig).
func (t *loopTrack) pluck(start, length int, freq, amp, decaySec, h2 float64) {
	start, length = t.span(start, length)
	s, c := 0.0, 1.0
	ds, dc := math.Sincos(2 * math.Pi * freq / sampleRate)
	atk := sampleRate * 6 / 1000
	rel := min(length/4, sampleRate/20)
	decay := math.Exp(-1 / (decaySec * sampleRate))
	env := amp
	for age := range length {
		e := env * edgeEnv(age, length, atk, rel)
		t.add(start+age, e*(s+h2*2*s*c))
		s, c = s*dc+c*ds, c*dc-s*ds
		env *= decay
	}
}

// bass renders a saturated decaying bass tone (Padé tanh drive adds upper harmonics so it carries on small speakers).
func (t *loopTrack) bass(start, length int, freq, amp, decaySec, drive float64) {
	start, length = t.span(start, length)
	s, c := 0.0, 1.0
	ds, dc := math.Sincos(2 * math.Pi * freq / sampleRate)
	atk := sampleRate * 8 / 1000
	rel := min(length/4, sampleRate/25)
	decay := math.Exp(-1 / (decaySec * sampleRate))
	env := amp
	for age := range length {
		x := drive * (s + 0.6*s*c)
		x2 := x * x
		th := max(-1, min(1, x*(27+x2)/(27+9*x2)))
		t.add(start+age, env*edgeEnv(age, length, atk, rel)*th)
		s, c = s*dc+c*ds, c*dc-s*ds
		env *= decay
	}
}

// pad renders a soft chorused sustained tone (two slightly detuned oscillators) with slow attack and release.
func (t *loopTrack) pad(start, length int, freq, amp float64) {
	start, length = t.span(start, length)
	s1, c1 := 0.0, 1.0
	ds1, dc1 := math.Sincos(2 * math.Pi * freq * 0.9975 / sampleRate)
	s2, c2 := 0.0, 1.0
	ds2, dc2 := math.Sincos(2 * math.Pi * freq * 1.0025 / sampleRate)
	atk := length / 3
	rel := length / 3
	for age := range length {
		t.add(start+age, amp*edgeEnv(age, length, atk, rel)*(s1+s2))
		s1, c1 = s1*dc1+c1*ds1, c1*dc1-s1*ds1
		s2, c2 = s2*dc2+c2*ds2, c2*dc2-s2*ds2
	}
}

// lead renders a flute-like melody voice with delayed vibrato (one Sincos per sample; harmonics via identities).
func (t *loopTrack) lead(start, length int, freq, amp, vibDepth float64) {
	start, length = t.span(start, length)
	atk := sampleRate * 3 / 100
	rel := min(length/3, sampleRate*9/100)
	vibDelay := int(0.22 * sampleRate)
	vibRamp := 0.3 * sampleRate
	vs, vc := 0.0, 1.0
	dvs, dvc := math.Sincos(2 * math.Pi * 5.2 / sampleRate)
	phase := 0.0
	for age := range length {
		depth := 0.0
		if age > vibDelay {
			depth = vibDepth * min(1, float64(age-vibDelay)/vibRamp)
		}
		phase += 2 * math.Pi * freq * (1 + depth*vs) / sampleRate
		if phase > 2*math.Pi {
			phase -= 2 * math.Pi
		}
		sp, cp := math.Sincos(phase)
		v := sp + 0.18*2*sp*cp + 0.06*sp*(3-4*sp*sp)
		t.add(start+age, amp*edgeEnv(age, length, atk, rel)*v)
		vs, vc = vs*dvc+vc*dvs, vc*dvc-vs*dvs
	}
}

// noiseRNG is a deterministic xorshift32 so every build renders identical drums.
type noiseRNG uint32

func (r *noiseRNG) next() float64 {
	x := uint32(*r)
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	*r = noiseRNG(x)
	return float64(x)/float64(math.MaxUint32)*2 - 1
}

func seedFor(start int) noiseRNG {
	return noiseRNG(uint32(start)*2654435761 | 1)
}

// kick renders a pitch-swept sine thump.
func (t *loopTrack) kick(start int, amp float64) {
	start, length := t.span(start, int(0.32*sampleRate))
	phase := 0.0
	for age := range length {
		a := float64(age)
		f := 45 + 85*math.Exp(-a/(0.03*sampleRate))
		phase += 2 * math.Pi * f / sampleRate
		e := math.Exp(-a/(0.11*sampleRate)) * edgeEnv(age, length, 24, length/5)
		t.add(start+age, amp*e*math.Sin(phase))
	}
}

// snare renders a high-passed noise burst over a short 185 Hz body.
func (t *loopTrack) snare(start int, amp float64) {
	start, length := t.span(start, int(0.2*sampleRate))
	rng := seedFor(start)
	s, c := 0.0, 1.0
	ds, dc := math.Sincos(2 * math.Pi * 185 / sampleRate)
	prev := 0.0
	for age := range length {
		a := float64(age)
		nz := rng.next()
		hp := nz - prev
		prev = nz
		v := 0.55*hp*math.Exp(-a/(0.05*sampleRate)) + 0.5*s*math.Exp(-a/(0.03*sampleRate))
		t.add(start+age, amp*edgeEnv(age, length, 16, length/5)*v)
		s, c = s*dc+c*ds, c*dc-s*ds
	}
}

// hat renders a short (or, for crashes, long) high-passed noise tick.
func (t *loopTrack) hat(start int, amp, decaySec float64) {
	start, length := t.span(start, int(decaySec*4*sampleRate))
	rng := seedFor(start + 7919)
	prev := 0.0
	for age := range length {
		nz := rng.next()
		hp := nz - prev
		prev = nz
		t.add(start+age, amp*edgeEnv(age, length, 8, length/5)*hp*math.Exp(-float64(age)/(decaySec*sampleRate)))
	}
}

// normalize scales the mix to bgmPeak.
func (t *loopTrack) normalize() []float32 {
	peak := float32(0)
	for _, v := range t.out {
		peak = max(peak, v, -v)
	}
	if peak > 0 {
		g := float32(bgmPeak) / peak
		for i := range t.out {
			t.out[i] *= g
		}
	}
	return t.out
}

// chord is a bass note plus four upper chord tones (MIDI note numbers).
type chord struct {
	bass  int
	tones [4]int
}

// melodyNote is one note of an 8-bar phrase; beat counts from the phrase start.
type melodyNote struct {
	beat, length float64
	midi         int
}

func (t *loopTrack) phrase(bar0 int, notes []melodyNote, transpose int, amp, vibDepth float64) {
	for _, nt := range notes {
		t.lead(t.at(bar0, nt.beat), t.beats(nt.length), mtof(nt.midi+transpose), amp, vibDepth)
	}
}

var (
	hubCmaj7  = chord{48, [4]int{60, 64, 67, 71}}
	hubDoverC = chord{48, [4]int{62, 66, 69, 74}} // Lydian II over C
	hubEm     = chord{52, [4]int{64, 67, 71, 76}}
	hubAm     = chord{45, [4]int{60, 64, 69, 72}}
	hubF      = chord{41, [4]int{60, 65, 69, 72}}
	hubG      = chord{43, [4]int{59, 62, 67, 71}}
	hubGoverB = chord{47, [4]int{62, 67, 71, 74}}
	hubC      = chord{48, [4]int{60, 64, 67, 72}}
	hubDm7    = chord{50, [4]int{60, 62, 65, 69}}
	hubGsus   = chord{43, [4]int{60, 62, 67, 72}}

	hubSections = [4][8]chord{
		{hubCmaj7, hubDoverC, hubEm, hubAm, hubF, hubG, hubCmaj7, hubGoverB}, // A: harp intro
		{hubC, hubAm, hubF, hubG, hubC, hubAm, hubDm7, hubG},                 // B: flute theme
		{hubAm, hubEm, hubF, hubC, hubDm7, hubAm, hubF, hubGsus},             // C: bridge
		{hubC, hubAm, hubF, hubG, hubC, hubAm, hubDm7, hubG},                 // B': reprise, resolves into A
	}

	hubThemeB = []melodyNote{
		{0, 1.5, 76}, {1.5, 0.5, 74}, {2, 1, 72}, {3, 1, 67},
		{4, 1, 69}, {5, 1, 72}, {6, 2, 76},
		{8, 1.5, 77}, {9.5, 0.5, 76}, {10, 1, 74}, {11, 1, 72},
		{12, 3, 74},
		{16, 1, 76}, {17, 1, 79}, {18, 1, 76}, {19, 1, 74},
		{20, 1.5, 72}, {21.5, 0.5, 74}, {22, 2, 76},
		{24, 1, 77}, {25, 1, 76}, {26, 1, 74}, {27, 1, 72},
		{28, 2, 71}, {30, 2, 74},
	}
	hubThemeC = []melodyNote{
		{0, 2, 81}, {2, 1, 79}, {3, 1, 76},
		{4, 2, 79}, {6, 1, 76}, {7, 1, 71},
		{8, 1, 72}, {9, 1, 77}, {10, 2, 81},
		{12, 3, 79}, {15, 1, 76},
		{16, 1.5, 77}, {17.5, 0.5, 76}, {18, 2, 74},
		{20, 1, 76}, {21, 1, 72}, {22, 2, 69},
		{24, 1, 69}, {25, 1, 72}, {26, 1, 77}, {27, 1, 76},
		{28, 4, 74},
	}
)

func synthHubBGM() []float32 { return renderHubBGM(nil) }

func renderHubBGM(yield func()) []float32 {
	t := newLoopTrack(hubBPM, hubBars)
	arpA := [8]int{0, 1, 2, 3, 4, 3, 2, 1}
	arpB := [8]int{0, 2, 4, 5, 6, 5, 4, 2}
	padAmp := [4]float64{0.045, 0.035, 0.05, 0.04}
	harpAmp := [4]float64{0.11, 0.075, 0.085, 0.10}
	for sec, chords := range hubSections {
		for b, ch := range chords {
			bar := sec*8 + b
			// Pad: whole bar plus a one-beat release that overlaps the next chord's attack.
			for _, m := range ch.tones {
				t.pad(t.at(bar, 0), t.beats(5), mtof(m-12), padAmp[sec])
			}
			// Harp: eighth-note arpeggio over two octaves (quarters in the bridge for breathing room).
			ext := [8]int{ch.tones[0], ch.tones[1], ch.tones[2], ch.tones[3], ch.tones[0] + 12, ch.tones[1] + 12, ch.tones[2] + 12, ch.tones[3] + 12}
			pat := arpA
			if b%2 == 1 {
				pat = arpB
			}
			step := 1
			if sec == 2 {
				step = 2
			}
			for k := 0; k < 8; k += step {
				m := ext[pat[k]]
				if sec == 3 {
					m += 12
				}
				t.pluck(t.at(bar, float64(k)*0.5), t.beats(1.5), mtof(m), harpAmp[sec], 0.7, 0.3)
			}
			// Bass: one long note per bar in the intro, half notes afterwards.
			if sec == 0 {
				t.pluck(t.at(bar, 0), t.beats(4), mtof(ch.bass), 0.16, 1.6, 0.45)
			} else {
				t.pluck(t.at(bar, 0), t.beats(2), mtof(ch.bass), 0.15, 1.0, 0.45)
				t.pluck(t.at(bar, 2), t.beats(2), mtof(ch.bass), 0.12, 1.0, 0.45)
			}
			// Light offbeat shaker in the bridge and reprise.
			if sec >= 2 {
				for k := range 4 {
					t.hat(t.at(bar, float64(k)+0.5), 0.018, 0.02)
				}
			}
			yieldTo(yield)
		}
	}
	t.phrase(8, hubThemeB, 0, 0.13, 0.004)
	yieldTo(yield)
	t.phrase(16, hubThemeC, 0, 0.12, 0.004)
	yieldTo(yield)
	t.phrase(24, hubThemeB, 12, 0.08, 0.005)
	yieldTo(yield)
	return t.normalize()
}

var (
	dunDm = chord{38, [4]int{62, 65, 69, 74}}
	dunBb = chord{34, [4]int{62, 65, 70, 74}}
	dunC  = chord{36, [4]int{60, 64, 67, 72}}
	dunA  = chord{33, [4]int{61, 64, 69, 73}} // harmonic-minor dominant
	dunGm = chord{31, [4]int{62, 67, 70, 74}}

	dunSections = [5][8]chord{
		{dunDm, dunDm, dunBb, dunBb, dunC, dunC, dunA, dunA},   // 1: ostinato intro
		{dunDm, dunBb, dunC, dunA, dunDm, dunBb, dunGm, dunA},  // 2: drive
		{dunDm, dunBb, dunC, dunA, dunDm, dunBb, dunGm, dunA},  // 3: theme
		{dunGm, dunGm, dunDm, dunDm, dunBb, dunBb, dunA, dunA}, // 4: half-time breakdown
		{dunDm, dunBb, dunC, dunA, dunDm, dunBb, dunGm, dunA},  // 5: climax, resolves into the intro
	}

	dunTheme = []melodyNote{
		{0, 1, 74}, {1, 1, 77}, {2, 1.5, 81}, {3.5, 0.5, 79},
		{4, 1, 77}, {5, 1, 74}, {6, 2, 70},
		{8, 1, 72}, {9, 1, 76}, {10, 1.5, 79}, {11.5, 0.5, 77},
		{12, 2, 76}, {14, 2, 73},
		{16, 0.5, 74}, {16.5, 0.5, 76}, {17, 1, 77}, {18, 2, 81},
		{20, 1.5, 82}, {21.5, 0.5, 81}, {22, 1, 79}, {23, 1, 77},
		{24, 1, 79}, {25, 1, 77}, {26, 1, 74}, {27, 1, 70},
		{28, 1, 69}, {29, 1, 73}, {30, 2, 76},
	}
	dunBreak = []melodyNote{
		{0, 4, 74}, {4, 4, 70}, {8, 4, 69}, {12, 4, 77},
		{16, 4, 74}, {20, 4, 77}, {24, 4, 76}, {28, 4, 73},
	}
)

func synthDungeonBGM() []float32 { return renderDungeonBGM(nil) }

func renderDungeonBGM(yield func()) []float32 {
	t := newLoopTrack(dungeonBPM, dungeonBars)
	ostinato := [8]int{0, 0, 12, 0, 0, 12, 0, 7}
	arp16 := [16]int{0, 1, 2, 4, 3, 2, 1, 2, 0, 2, 4, 5, 4, 2, 1, 2}
	padAmp := [5]float64{0.035, 0.025, 0.025, 0.05, 0.03}
	arpAmp := [5]float64{0, 0.055, 0.045, 0, 0.065}
	for sec, chords := range dunSections {
		for b, ch := range chords {
			bar := sec*8 + b
			for _, m := range ch.tones {
				t.pad(t.at(bar, 0), t.beats(5), mtof(m-12), padAmp[sec])
			}
			// Bass: driving eighth-note ostinato, sustained half notes in the breakdown.
			if sec == 3 {
				t.bass(t.at(bar, 0), t.beats(2), mtof(ch.bass), 0.14, 0.9, 1.4)
				t.bass(t.at(bar, 2), t.beats(2), mtof(ch.bass), 0.12, 0.9, 1.4)
			} else {
				amp := 0.18
				if sec == 0 {
					amp = 0.16
				}
				for k, off := range ostinato {
					t.bass(t.at(bar, float64(k)*0.5), t.beats(0.5), mtof(ch.bass+off), amp, 0.18, 1.6)
				}
			}
			if arpAmp[sec] > 0 {
				ext := [8]int{ch.tones[0], ch.tones[1], ch.tones[2], ch.tones[3], ch.tones[0] + 12, ch.tones[1] + 12, ch.tones[2] + 12, ch.tones[3] + 12}
				for k, idx := range arp16 {
					t.pluck(t.at(bar, float64(k)*0.25), t.beats(0.5), mtof(ext[idx]), arpAmp[sec], 0.18, 0.5)
				}
			}
			t.dungeonDrums(sec, b, bar)
			yieldTo(yield)
		}
	}
	t.phrase(16, dunTheme, 0, 0.12, 0.005)
	yieldTo(yield)
	t.phrase(24, dunBreak, 0, 0.09, 0.006)
	yieldTo(yield)
	t.phrase(32, dunTheme, 0, 0.07, 0.005)
	yieldTo(yield)
	t.phrase(32, dunTheme, 12, 0.08, 0.005)
	yieldTo(yield)
	return t.normalize()
}

var (
	bossEm = chord{40, [4]int{64, 67, 71, 76}}
	bossF  = chord{41, [4]int{65, 69, 72, 77}} // Phrygian bII
	bossC  = chord{36, [4]int{64, 67, 72, 76}}
	bossD  = chord{38, [4]int{62, 66, 69, 74}}
	bossB  = chord{35, [4]int{63, 66, 71, 75}} // harmonic-minor dominant
	bossAm = chord{45, [4]int{64, 69, 72, 76}}

	bossSections = [4][8]chord{
		{bossEm, bossEm, bossF, bossF, bossEm, bossEm, bossB, bossB}, // 1: war-drum intro
		{bossEm, bossF, bossEm, bossD, bossC, bossD, bossB, bossB},   // 2: riff
		{bossEm, bossC, bossAm, bossB, bossEm, bossC, bossF, bossB},  // 3: theme
		{bossEm, bossF, bossC, bossB, bossEm, bossF, bossAm, bossB},  // 4: double-time climax, resolves into the intro
	}

	bossTheme = []melodyNote{
		{0, 1, 76}, {1, 1, 77}, {2, 2, 79},
		{4, 1, 77}, {5, 1, 76}, {6, 2, 72},
		{8, 1.5, 69}, {9.5, 0.5, 71}, {10, 1, 72}, {11, 1, 76},
		{12, 3, 75}, {15, 1, 71},
		{16, 1, 76}, {17, 1, 79}, {18, 1.5, 83}, {19.5, 0.5, 81},
		{20, 1, 79}, {21, 1, 76}, {22, 2, 72},
		{24, 1, 77}, {25, 1, 76}, {26, 1, 74}, {27, 1, 72},
		{28, 2, 71}, {30, 2, 75},
	}
)

func synthBossBGM() []float32 { return renderBossBGM(nil) }

func renderBossBGM(yield func()) []float32 {
	t := newLoopTrack(bossBPM, bossBars)
	gallop := [8]int{0, 0, 0, 12, 0, 0, 1, 0}
	padAmp := [4]float64{0.04, 0.03, 0.03, 0.03}
	stabAmp := [4]float64{0, 0.06, 0.05, 0.07}
	for sec, chords := range bossSections {
		for b, ch := range chords {
			bar := sec*8 + b
			for _, m := range ch.tones {
				t.pad(t.at(bar, 0), t.beats(5), mtof(m-12), padAmp[sec])
			}
			// Bass: sustained drones in the intro, galloping eighths with a Phrygian half-step afterwards.
			if sec == 0 {
				t.bass(t.at(bar, 0), t.beats(4), mtof(ch.bass), 0.16, 1.4, 1.5)
			} else {
				for k, off := range gallop {
					t.bass(t.at(bar, float64(k)*0.5), t.beats(0.5), mtof(ch.bass+off), 0.18, 0.16, 1.8)
				}
			}
			// Brass-like chord stabs on beats 1 and the "and" of 2.
			if stabAmp[sec] > 0 {
				for _, beat := range []float64{0, 1.5} {
					for _, m := range ch.tones[:3] {
						t.bass(t.at(bar, beat), t.beats(0.6), mtof(m), stabAmp[sec], 0.2, 1.2)
					}
				}
			}
			t.bossDrums(sec, b, bar)
			yieldTo(yield)
		}
	}
	t.phrase(16, bossTheme, 0, 0.12, 0.005)
	yieldTo(yield)
	t.phrase(24, bossTheme, 12, 0.08, 0.005)
	yieldTo(yield)
	t.phrase(24, bossTheme, 0, 0.06, 0.005)
	yieldTo(yield)
	return t.normalize()
}

// bossDrums lays out the kit for bar b of boss section sec.
func (t *loopTrack) bossDrums(sec, b, bar int) {
	switch sec {
	case 0:
		// Taiko-style war drums: low kicks on every beat with a snare pickup.
		for k := range 4 {
			t.kick(t.at(bar, float64(k)), 0.24+0.02*float64(b))
		}
		if b == 7 {
			for k := range 8 {
				t.snare(t.at(bar, 2+float64(k)*0.25), 0.04+0.06*float64(k)/7)
			}
		}
	case 3:
		if b == 0 {
			t.hat(t.at(bar, 0), 0.05, 0.4) // crash
		}
		// Double-time: kicks on every eighth, snare on 2 and 4.
		for k := range 8 {
			t.kick(t.at(bar, float64(k)*0.5), 0.26)
			t.hat(t.at(bar, float64(k)*0.5+0.25), 0.03, 0.01)
		}
		t.snare(t.at(bar, 1), 0.11)
		t.snare(t.at(bar, 3), 0.11)
	default:
		if b == 0 {
			t.hat(t.at(bar, 0), 0.05, 0.4) // crash
		}
		for _, beat := range []float64{0, 0.75, 2, 2.5} {
			t.kick(t.at(bar, beat), 0.3)
		}
		t.snare(t.at(bar, 1), 0.1)
		t.snare(t.at(bar, 3), 0.1)
		for k := range 8 {
			t.hat(t.at(bar, float64(k)*0.5), 0.035, 0.012)
		}
	}
}

// dungeonDrums lays out the kit for bar b of section sec.
func (t *loopTrack) dungeonDrums(sec, b, bar int) {
	roll := func() {
		// Crescendo snare roll over the last two beats, leading into the next section.
		for k := range 8 {
			t.snare(t.at(bar, 2+float64(k)*0.25), 0.03+0.06*float64(k)/7)
		}
	}
	switch sec {
	case 0:
		if b >= 4 {
			for k := range 8 {
				t.hat(t.at(bar, float64(k)*0.5), 0.03, 0.012)
			}
		}
		if b >= 6 {
			t.kick(t.at(bar, 0), 0.3)
		}
		if b == 7 {
			roll()
		}
	case 3:
		t.kick(t.at(bar, 0), 0.3)
		for k := range 4 {
			t.hat(t.at(bar, float64(k)), 0.03, 0.012)
		}
		if b == 7 {
			roll()
		} else {
			t.snare(t.at(bar, 2), 0.1)
		}
	default:
		if b == 0 {
			t.hat(t.at(bar, 0), 0.05, 0.4) // crash
		}
		for _, beat := range []float64{0, 2, 2.5} {
			t.kick(t.at(bar, beat), 0.32)
		}
		t.snare(t.at(bar, 1), 0.1)
		if b == 7 && sec != 4 {
			roll()
		} else {
			t.snare(t.at(bar, 3), 0.1)
		}
		for k := range 8 {
			amp := 0.03
			if k%2 == 1 {
				amp = 0.045
			}
			t.hat(t.at(bar, float64(k)*0.5), amp, 0.012)
		}
	}
}
