package sfx

import "sync"

// zoneTheme describes one 16-bar wilderness or PvP loop: two 8-bar sections over a chord progression, an instrument texture and a lead melody that enters in the second section.
type zoneTheme struct {
	bpm      int
	sections [2][8]chord
	melody   []melodyNote
	// arp selects the accompaniment: 0 flowing eighth-note harp, 1 sparse bell quarters, 2 driving bass gallop, 3 rippling sixteenth-note water arpeggio.
	arp int
	// drums selects the kit: 0 none, 1 soft shaker, 2 hand drums, 3 snare march.
	drums   int
	padAmp  float64
	leadAmp float64
	lift    int // semitones the second-section melody is transposed by
}

const zoneThemeBars = 16

// Every tempo divides sampleRate*60 exactly: 98 BPM = 13500, 70 BPM = 18900, 105 BPM = 12600, 75 BPM = 17640, 150 BPM = 8820 samples per beat.
var zoneThemes = map[ZoneKey]zoneTheme{
	// Windrise Plains: pastoral G major, flowing harp and a light shaker.
	ZoneKeyPlains: {
		bpm: 98,
		sections: [2][8]chord{
			{{43, [4]int{59, 62, 67, 71}}, {48, [4]int{60, 64, 67, 72}}, {40, [4]int{59, 64, 67, 71}}, {50, [4]int{62, 66, 69, 74}}, {43, [4]int{59, 62, 67, 71}}, {48, [4]int{60, 64, 67, 72}}, {45, [4]int{60, 64, 69, 72}}, {50, [4]int{62, 66, 69, 72}}},
			{{48, [4]int{60, 64, 67, 72}}, {50, [4]int{62, 66, 69, 74}}, {47, [4]int{59, 62, 66, 71}}, {40, [4]int{59, 64, 67, 71}}, {48, [4]int{60, 64, 67, 72}}, {43, [4]int{59, 62, 67, 71}}, {45, [4]int{60, 64, 69, 72}}, {50, [4]int{62, 66, 69, 74}}},
		},
		melody: []melodyNote{
			{0, 1, 74}, {1, 1, 76}, {2, 2, 79}, {4, 1.5, 78}, {5.5, 0.5, 76}, {6, 2, 74},
			{8, 1, 72}, {9, 1, 74}, {10, 1, 76}, {11, 1, 79}, {12, 3, 78}, {15, 1, 74},
			{16, 1.5, 76}, {17.5, 0.5, 74}, {18, 2, 71}, {20, 1, 72}, {21, 1, 74}, {22, 2, 76},
			{24, 1, 79}, {25, 1, 78}, {26, 1, 76}, {27, 1, 72}, {28, 4, 74},
		},
		arp: 0, drums: 1, padAmp: 0.04, leadAmp: 0.12,
	},
	// Dragonfrost Peaks: slow A Dorian, long cold pads and sparse bells, no drums.
	ZoneKeyPeaks: {
		bpm: 70,
		sections: [2][8]chord{
			{{45, [4]int{57, 60, 64, 69}}, {45, [4]int{57, 60, 64, 69}}, {50, [4]int{57, 62, 66, 69}}, {50, [4]int{57, 62, 66, 69}}, {43, [4]int{59, 62, 67, 71}}, {48, [4]int{60, 64, 67, 72}}, {40, [4]int{59, 64, 67, 71}}, {40, [4]int{56, 59, 64, 68}}},
			{{41, [4]int{57, 60, 65, 69}}, {43, [4]int{59, 62, 67, 71}}, {45, [4]int{57, 60, 64, 69}}, {50, [4]int{57, 62, 66, 69}}, {41, [4]int{57, 60, 65, 69}}, {48, [4]int{60, 64, 67, 72}}, {40, [4]int{56, 59, 64, 68}}, {45, [4]int{57, 60, 64, 69}}},
		},
		melody: []melodyNote{
			{0, 3, 76}, {3, 1, 74}, {4, 4, 72}, {8, 2, 69}, {10, 2, 71}, {12, 4, 74},
			{16, 3, 79}, {19, 1, 78}, {20, 4, 76}, {24, 2, 74}, {26, 2, 71}, {28, 4, 69},
		},
		arp: 1, drums: 0, padAmp: 0.06, leadAmp: 0.1,
	},
	// Amber Canyon: D Phrygian dominant over a bass ostinato and hand drums.
	ZoneKeyCanyon: {
		bpm: 105,
		sections: [2][8]chord{
			{{38, [4]int{62, 66, 69, 74}}, {38, [4]int{62, 66, 69, 74}}, {39, [4]int{63, 67, 70, 75}}, {38, [4]int{62, 66, 69, 74}}, {43, [4]int{62, 67, 70, 74}}, {39, [4]int{63, 67, 70, 75}}, {36, [4]int{60, 63, 67, 72}}, {38, [4]int{62, 66, 69, 74}}},
			{{43, [4]int{62, 67, 70, 74}}, {41, [4]int{60, 65, 69, 72}}, {39, [4]int{63, 67, 70, 75}}, {38, [4]int{62, 66, 69, 74}}, {43, [4]int{62, 67, 70, 74}}, {36, [4]int{60, 63, 67, 72}}, {39, [4]int{63, 67, 70, 75}}, {38, [4]int{62, 66, 69, 74}}},
		},
		melody: []melodyNote{
			{0, 1, 74}, {1, 0.5, 75}, {1.5, 0.5, 74}, {2, 2, 78}, {4, 1, 79}, {5, 1, 78}, {6, 2, 75},
			{8, 1, 74}, {9, 1, 72}, {10, 2, 70}, {12, 1.5, 72}, {13.5, 0.5, 70}, {14, 2, 69},
			{16, 1, 74}, {17, 1, 78}, {18, 1, 81}, {19, 1, 79}, {20, 2, 78}, {22, 2, 75},
			{24, 1, 74}, {25, 1, 75}, {26, 1, 74}, {27, 1, 72}, {28, 4, 74},
		},
		arp: 2, drums: 2, padAmp: 0.035, leadAmp: 0.11,
	},
	// Emerald Wetlands: F Lydian with a rippling water arpeggio and a soft shaker.
	ZoneKeyWetlands: {
		bpm: 75,
		sections: [2][8]chord{
			{{41, [4]int{60, 65, 69, 72}}, {43, [4]int{59, 62, 67, 71}}, {41, [4]int{60, 65, 69, 72}}, {43, [4]int{59, 62, 67, 71}}, {45, [4]int{60, 64, 69, 72}}, {38, [4]int{60, 62, 65, 69}}, {46, [4]int{62, 65, 70, 74}}, {48, [4]int{60, 64, 67, 72}}},
			{{38, [4]int{60, 62, 65, 69}}, {46, [4]int{62, 65, 70, 74}}, {41, [4]int{60, 65, 69, 72}}, {43, [4]int{59, 62, 67, 71}}, {45, [4]int{60, 64, 69, 72}}, {46, [4]int{62, 65, 70, 74}}, {43, [4]int{59, 62, 67, 71}}, {48, [4]int{60, 64, 67, 72}}},
		},
		melody: []melodyNote{
			{0, 2, 77}, {2, 1, 79}, {3, 1, 81}, {4, 4, 83}, {8, 2, 81}, {10, 2, 77}, {12, 4, 79},
			{16, 1, 77}, {17, 1, 76}, {18, 2, 74}, {20, 2, 72}, {22, 2, 74}, {24, 2, 77}, {26, 2, 79}, {28, 4, 77},
		},
		arp: 3, drums: 1, padAmp: 0.05, leadAmp: 0.1,
	},
	// PvP and raids: fast C minor march with snare rolls and a galloping bass.
	ZoneKeyPvP: {
		bpm: 150,
		sections: [2][8]chord{
			{{36, [4]int{60, 63, 67, 72}}, {36, [4]int{60, 63, 67, 72}}, {44, [4]int{60, 63, 68, 72}}, {43, [4]int{59, 62, 67, 71}}, {36, [4]int{60, 63, 67, 72}}, {46, [4]int{62, 65, 70, 74}}, {44, [4]int{60, 63, 68, 72}}, {43, [4]int{59, 62, 67, 71}}},
			{{41, [4]int{60, 65, 68, 72}}, {44, [4]int{60, 63, 68, 72}}, {39, [4]int{63, 67, 70, 75}}, {46, [4]int{62, 65, 70, 74}}, {41, [4]int{60, 65, 68, 72}}, {44, [4]int{60, 63, 68, 72}}, {43, [4]int{59, 62, 67, 71}}, {43, [4]int{59, 62, 67, 71}}},
		},
		melody: []melodyNote{
			{0, 1, 72}, {1, 0.5, 72}, {1.5, 0.5, 74}, {2, 2, 75}, {4, 1, 79}, {5, 1, 77}, {6, 2, 75},
			{8, 1, 74}, {9, 1, 75}, {10, 2, 77}, {12, 3, 74}, {15, 1, 71},
			{16, 1, 72}, {17, 1, 75}, {18, 2, 79}, {20, 1, 80}, {21, 1, 79}, {22, 2, 77},
			{24, 1, 75}, {25, 1, 74}, {26, 1, 72}, {27, 1, 71}, {28, 4, 72},
		},
		arp: 2, drums: 3, padAmp: 0.03, leadAmp: 0.12, lift: 12,
	},
}

var (
	zoneThemeMu   sync.Mutex
	zoneThemeOnce = map[ZoneKey]*sync.Once{}
	zoneThemeData = map[ZoneKey][]byte{}
)

// zoneThemeBytes returns the encoded WAV loop of a zoneThemes key, synthesizing it once.
func zoneThemeBytes(key ZoneKey) []byte {
	zoneThemeMu.Lock()
	once := zoneThemeOnce[key]
	if once == nil {
		once = &sync.Once{}
		zoneThemeOnce[key] = once
	}
	zoneThemeMu.Unlock()
	once.Do(func() {
		th, ok := zoneThemes[key]
		if !ok {
			return
		}
		raw := encodeWAV(renderZoneTheme(th, bgmYield))
		zoneThemeMu.Lock()
		zoneThemeData[key] = raw
		zoneThemeMu.Unlock()
	})
	zoneThemeMu.Lock()
	defer zoneThemeMu.Unlock()
	return zoneThemeData[key]
}

func renderZoneTheme(th zoneTheme, yield func()) []float32 {
	t := newLoopTrack(th.bpm, zoneThemeBars)
	for sec, chords := range th.sections {
		for b, ch := range chords {
			bar := sec*8 + b
			for _, m := range ch.tones {
				t.pad(t.at(bar, 0), t.beats(5), mtof(m-12), th.padAmp)
			}
			ext := [8]int{ch.tones[0], ch.tones[1], ch.tones[2], ch.tones[3], ch.tones[0] + 12, ch.tones[1] + 12, ch.tones[2] + 12, ch.tones[3] + 12}
			switch th.arp {
			case 0:
				pat := [8]int{0, 1, 2, 3, 4, 3, 2, 1}
				for k := range 8 {
					t.pluck(t.at(bar, float64(k)*0.5), t.beats(1.5), mtof(ext[pat[k]]), 0.09, 0.7, 0.3)
				}
				t.pluck(t.at(bar, 0), t.beats(2), mtof(ch.bass), 0.15, 1.0, 0.45)
				t.pluck(t.at(bar, 2), t.beats(2), mtof(ch.bass+7), 0.11, 1.0, 0.45)
			case 1:
				for k, idx := range [4]int{4, 6, 5, 7} {
					t.pluck(t.at(bar, float64(k)), t.beats(3), mtof(ext[idx]+12), 0.06, 1.8, 0.6)
				}
				t.pluck(t.at(bar, 0), t.beats(4), mtof(ch.bass), 0.14, 2.0, 0.3)
			case 2:
				gallop := [8]int{0, 0, 12, 0, 0, 12, 7, 0}
				for k, off := range gallop {
					t.bass(t.at(bar, float64(k)*0.5), t.beats(0.5), mtof(ch.bass+off), 0.16, 0.18, 1.6)
				}
			case 3:
				pat := [16]int{0, 2, 4, 6, 7, 6, 4, 2, 1, 3, 5, 7, 6, 5, 3, 1}
				for k := range 16 {
					t.pluck(t.at(bar, float64(k)*0.25), t.beats(1), mtof(ext[pat[k]]), 0.055, 0.5, 0.2)
				}
				t.pluck(t.at(bar, 0), t.beats(4), mtof(ch.bass), 0.14, 1.6, 0.4)
			}
			t.zoneDrums(th.drums, b, bar)
			yieldTo(yield)
		}
	}
	t.phrase(0, th.melody, 0, th.leadAmp*0.6, 0.004)
	yieldTo(yield)
	t.phrase(8, th.melody, th.lift, th.leadAmp, 0.005)
	yieldTo(yield)
	return t.normalize()
}

// zoneDrums lays out the kit for bar b (0..7 within its section).
func (t *loopTrack) zoneDrums(kit, b, bar int) {
	switch kit {
	case 1:
		for k := range 4 {
			t.hat(t.at(bar, float64(k)+0.5), 0.02, 0.02)
		}
	case 2:
		for _, beat := range []float64{0, 1.5, 2, 3.5} {
			t.kick(t.at(bar, beat), 0.18)
		}
		for _, beat := range []float64{1, 2.75, 3} {
			t.hat(t.at(bar, beat), 0.04, 0.05)
		}
	case 3:
		if b == 0 {
			t.hat(t.at(bar, 0), 0.05, 0.4)
		}
		t.kick(t.at(bar, 0), 0.3)
		t.kick(t.at(bar, 2), 0.3)
		for k := range 8 {
			t.snare(t.at(bar, float64(k)*0.5), 0.04+0.03*float64(k%2))
		}
		if b == 7 {
			for k := range 8 {
				t.snare(t.at(bar, 2+float64(k)*0.25), 0.04+0.06*float64(k)/7)
			}
		}
	}
}
