package sfx_test

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
)

func TestSynthesizedWAVClipsAreValid(t *testing.T) {
	for _, cue := range sfx.AllCues() {
		raw := sfx.ClipBytes(cue)
		if len(raw) <= 44 {
			t.Fatalf("cue %d produced too-short WAV (%d bytes)", cue, len(raw))
		}
		if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" || string(raw[12:16]) != "fmt " || string(raw[36:40]) != "data" {
			t.Fatalf("cue %d has malformed WAV header", cue)
		}
		riffSize := binary.LittleEndian.Uint32(raw[4:8])
		dataSize := binary.LittleEndian.Uint32(raw[40:44])
		if int(riffSize) != len(raw)-8 || int(dataSize) != len(raw)-44 {
			t.Fatalf("cue %d size mismatch: riff=%d data=%d total=%d", cue, riffSize, dataSize, len(raw))
		}
		if fmtTag := binary.LittleEndian.Uint16(raw[20:22]); fmtTag != 1 {
			t.Fatalf("cue %d format=%d, want 1 (PCM)", cue, fmtTag)
		}

		// Verify audible non-zero energy.
		var sumSq float64
		samples := int(dataSize) / 2
		for i := range samples {
			s := int16(binary.LittleEndian.Uint16(raw[44+i*2 : 46+i*2]))
			f := float64(s) / 32768.0
			sumSq += f * f
		}
		rms := math.Sqrt(sumSq / float64(samples))
		if rms < 0.01 {
			t.Fatalf("cue %d is nearly silent (rms=%f)", cue, rms)
		}
	}
}

func TestNilBankIsSafeNoOp(t *testing.T) {
	var b *sfx.Bank
	b.Play(sfx.CueHit, 1, 1)
	b.PlayEvent(protocol.CombatEvent{ID: 1, Kind: protocol.EventLootDrop})
	b.SetZoneBGM(true)
	b.StopBGM()
	b.SetMuted(true)
	if !b.Muted() {
		t.Fatal("expected nil bank to report muted")
	}
}

func TestSynthesizedBGMLoopsAreValid(t *testing.T) {
	for name, raw := range map[string][]byte{
		"hub":     sfx.HubBGMBytes(),
		"dungeon": sfx.DungeonBGMBytes(),
	} {
		if len(raw) <= 44 {
			t.Fatalf("bgm %s too short (%d bytes)", name, len(raw))
		}
		if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
			t.Fatalf("bgm %s invalid RIFF/WAVE header", name)
		}
		dataSize := binary.LittleEndian.Uint32(raw[40:44])
		if int(dataSize) != len(raw)-44 {
			t.Fatalf("bgm %s data size mismatch: %d vs %d", name, dataSize, len(raw)-44)
		}
	}
}
