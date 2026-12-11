package sfx

import (
	"math"
	"testing"
)

func TestBGMTemposLandOnWholeSamples(t *testing.T) {
	for _, bpm := range []int{hubBPM, dungeonBPM} {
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
	for name, out := range map[string][]float32{"hub": synthHubBGM(), "dungeon": synthDungeonBGM()} {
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
