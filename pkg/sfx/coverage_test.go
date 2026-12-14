package sfx

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Every zone key the client can select has its own track: town, the four wilderness biomes, dungeon, boss and PvP/raid, each a valid loop that differs from every other.
func TestEveryZoneKeyHasItsOwnTrack(t *testing.T) {
	keys := AllZoneKeys()
	if len(keys) < 7 {
		t.Fatalf("%d zone keys, want at least 7 (town, 3+ wilderness biomes, dungeon, boss, PvP/raid)", len(keys))
	}
	seen := map[string]ZoneKey{}
	for _, k := range keys {
		if !HasTrack(k) {
			t.Fatalf("zone key %v has no track", k)
		}
		raw := BGMBytes(k)
		if len(raw) <= 44 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
			t.Fatalf("zone key %v: invalid WAV (%d bytes)", k, len(raw))
		}
		if int(binary.LittleEndian.Uint32(raw[40:44])) != len(raw)-44 {
			t.Fatalf("zone key %v: data size mismatch", k)
		}
		if sec := float64(len(raw)-44) / 2 / sampleRate; sec < 20 {
			t.Fatalf("zone key %v: loop only %.1f s long", k, sec)
		}
		sum := string(raw[44:4096])
		if prev, dup := seen[sum]; dup {
			t.Fatalf("zone keys %v and %v play the same track", prev, k)
		}
		seen[sum] = k
		if k.String() == "unknown" {
			t.Fatalf("zone key %d has no name", k)
		}
	}
	for _, k := range []ZoneKey{ZoneKeyPlains, ZoneKeyPeaks, ZoneKeyCanyon, ZoneKeyWetlands, ZoneKeyPvP} {
		if bytes.Equal(BGMBytes(k), HubBGMBytes()) {
			t.Fatalf("%v falls back to the town track", k)
		}
	}
}

func TestZoneThemesLoopOnWholeBarsAndStayInRange(t *testing.T) {
	for key, th := range zoneThemes {
		if rem := sampleRate * 60 % th.bpm; rem != 0 {
			t.Errorf("%v: %d BPM is not a whole number of samples per beat", key, th.bpm)
		}
		out := renderZoneTheme(th, nil)
		if want := samplesPerBeat(th.bpm) * beatsPerBar * zoneThemeBars; len(out) != want {
			t.Errorf("%v: %d samples, want %d", key, len(out), want)
		}
		var sumSq float64
		peak := float32(0)
		for _, v := range out {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				t.Fatalf("%v: non-finite sample", key)
			}
			sumSq += float64(v) * float64(v)
			peak = max(peak, v, -v)
		}
		if peak > bgmPeak+1e-4 {
			t.Errorf("%v: peak %.3f over %.2f", key, peak, bgmPeak)
		}
		if rms := math.Sqrt(sumSq / float64(len(out))); rms < 0.03 {
			t.Errorf("%v: nearly silent (rms %.4f)", key, rms)
		}
	}
}

func TestZoneChangesCrossfadeWithinTwoSeconds(t *testing.T) {
	if BGMCrossfade <= 0 || BGMCrossfade > 2*time.Second {
		t.Fatalf("BGMCrossfade = %v, want (0, 2s]", BGMCrossfade)
	}
}

// Every combat event kind the protocol defines, including the combat-log kinds after EventAchievement, plays an audible cue.
func TestEveryCombatEventKindHasAnAudibleCue(t *testing.T) {
	cues := map[CueKind]bool{}
	for _, c := range AllCues() {
		cues[c] = true
	}
	for kind := uint8(1); kind < protocol.CombatEventKindCount; kind++ {
		s, ok := EventSoundFor(kind)
		if !ok || s.Silent {
			t.Errorf("combat event kind %d has no audible cue", kind)
			continue
		}
		if !cues[s.Cue] {
			t.Errorf("combat event kind %d maps to unlisted cue %d", kind, s.Cue)
		}
	}
}

func TestEveryUIActionHasACue(t *testing.T) {
	cues := map[CueKind]bool{}
	for _, c := range AllCues() {
		cues[c] = true
	}
	actions := AllUIActions()
	if len(actions) < 6 {
		t.Fatalf("%d UI actions, want panel open/close, error, loot, level up and quest complete", len(actions))
	}
	for _, a := range actions {
		s, ok := UISoundFor(a)
		if !ok || s.Silent || !cues[s.Cue] || s.Volume <= 0 || s.Volume > 1 {
			t.Errorf("UI action %d: sound %+v ok=%v", a, s, ok)
		}
	}
	var nilBank *Bank
	nilBank.PlayUI(UIError) // must not panic without audio output
}
