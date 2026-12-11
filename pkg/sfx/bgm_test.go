package sfx

import (
	"bytes"
	"math"
	"testing"
)

func TestBGMTemposLandOnWholeSamples(t *testing.T) {
	for _, bpm := range []int{hubBPM, dungeonBPM, bossBPM} {
		if rem := sampleRate * 60 % bpm; rem != 0 {
			t.Errorf("%d BPM: beat is not a whole number of samples (remainder %d)", bpm, rem)
		}
	}
}

func TestBGMLengthsAreWholeBars(t *testing.T) {
	cases := []struct {
		name           string
		out            []float32
		bpm, bars      int
		minSec, maxSec float64
	}{
		{"hub", synthHubBGM(), hubBPM, hubBars, 85, 100},
		{"dungeon", synthDungeonBGM(), dungeonBPM, dungeonBars, 70, 85},
		{"boss", synthBossBGM(), bossBPM, bossBars, 50, 60},
	}
	for _, tc := range cases {
		if want := samplesPerBeat(tc.bpm) * beatsPerBar * tc.bars; len(tc.out) != want {
			t.Errorf("%s: %d samples, want exactly %d (%d bars)", tc.name, len(tc.out), want, tc.bars)
		}
		if sec := float64(len(tc.out)) / sampleRate; sec < tc.minSec || sec > tc.maxSec {
			t.Errorf("%s: %.1f s, want %.0f..%.0f s", tc.name, sec, tc.minSec, tc.maxSec)
		}
	}
}

func TestBGMLoopSeamIsContinuous(t *testing.T) {
	for name, out := range map[string][]float32{"hub": synthHubBGM(), "dungeon": synthDungeonBGM(), "boss": synthBossBGM()} {
		n := len(out)
		var sumSq float64
		peak := float32(0)
		for _, v := range out {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				t.Fatalf("%s: non-finite sample", name)
			}
			sumSq += float64(v) * float64(v)
			peak = max(peak, v, -v)
		}
		if peak > bgmPeak+1e-4 {
			t.Errorf("%s: peak %.3f exceeds %.2f", name, peak, bgmPeak)
		}
		rms := math.Sqrt(sumSq / float64(n))
		if rms < 0.03 {
			t.Fatalf("%s: nearly silent (rms %.4f)", name, rms)
		}

		// The jump from the last sample back to the first must look like any ordinary step in the music: at least 1% of steps are larger.
		seam := math.Abs(float64(out[0] - out[n-1]))
		larger := 0
		for i := 1; i < n; i++ {
			if math.Abs(float64(out[i]-out[i-1])) > seam {
				larger++
			}
		}
		if frac := float64(larger) / float64(n-1); frac < 0.01 {
			t.Errorf("%s: loop seam step %.4f is larger than %.2f%% of all steps", name, seam, 100*(1-frac))
		}

		// No fade-to-silence dip at the seam: the 0.2 s around the loop point carries a normal share of energy.
		const w = 2205
		var seamSq float64
		for i := range w {
			seamSq += float64(out[i])*float64(out[i]) + float64(out[n-1-i])*float64(out[n-1-i])
		}
		if seamRMS := math.Sqrt(seamSq / (2 * w)); seamRMS < 0.25*rms {
			t.Errorf("%s: seam rms %.4f dips below 25%% of track rms %.4f", name, seamRMS, rms)
		}
	}
}

func TestLoopTrackWrapsNoteTails(t *testing.T) {
	tr := &loopTrack{out: make([]float32, 1000), spb: 100}
	tr.pluck(900, 300, 440, 0.5, 1, 0)
	var head float64
	for _, v := range tr.out[:200] {
		head += math.Abs(float64(v))
	}
	if head == 0 {
		t.Fatal("note started 100 samples before the loop end left no tail at the loop start")
	}
	for _, v := range tr.out[200:900] {
		if v != 0 {
			t.Fatal("note wrote outside its wrapped span")
		}
	}
}

func TestChunkedBGMRenderIsByteIdenticalToOneShot(t *testing.T) {
	cases := []struct {
		name   string
		render func(func()) []float32
		bars   int
	}{
		{"hub", renderHubBGM, hubBars},
		{"dungeon", renderDungeonBGM, dungeonBars},
		{"boss", renderBossBGM, bossBars},
	}
	for _, tc := range cases {
		oneShot := encodeWAV(tc.render(nil))
		yields := 0
		chunked := encodeWAV(tc.render(func() { yields++ }))
		if !bytes.Equal(oneShot, chunked) {
			t.Errorf("%s: chunked render differs from one-shot render", tc.name)
		}
		// One yield per bar plus one per melody phrase keeps every chunk bounded to roughly a bar of synthesis work.
		if yields < tc.bars {
			t.Errorf("%s: %d yields, want at least one per bar (%d)", tc.name, yields, tc.bars)
		}
	}
}

func TestCueClipsAreFiniteAndStartAndEndOnSilence(t *testing.T) {
	for _, cue := range AllCues() {
		s := cueSamples(cue)
		if len(s) == 0 {
			t.Fatalf("cue %d rendered no samples", cue)
		}
		for i, v := range s {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("cue %d: non-finite sample at %d", cue, i)
			}
		}
		if s[0] != 0 || s[len(s)-1] != 0 {
			t.Errorf("cue %d: first/last sample %.4f/%.4f, want 0 so voices start and stop without a click", cue, s[0], s[len(s)-1])
		}
	}
}

func TestEveryCueKindIsListedAndDistinct(t *testing.T) {
	cues := AllCues()
	if len(cues) != int(cueCount) {
		t.Fatalf("AllCues lists %d cues, want %d", len(cues), cueCount)
	}
	seen := map[string]CueKind{}
	for _, cue := range cues {
		key := string(ClipBytes(cue))
		if prev, dup := seen[key]; dup {
			t.Errorf("cue %d renders the same clip as cue %d", cue, prev)
		}
		seen[key] = cue
	}
}
