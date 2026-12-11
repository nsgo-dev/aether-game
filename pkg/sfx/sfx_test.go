package sfx_test

import (
	"bytes"
	"encoding/binary"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"path/filepath"
	"strconv"
	"strings"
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

// protocolEventKinds parses pkg/protocol and returns every `EventXxx uint8 = N` constant of the combat event block, so a newly added event kind fails the coverage test until it is mapped or explicitly silenced.
func protocolEventKinds(t *testing.T) map[string]uint8 {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, filepath.Join("..", "protocol"), func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("parse pkg/protocol: %v", err)
	}
	kinds := map[string]uint8{}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, decl := range f.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST || !declaresName(gd, "EventCastHit") {
					// Only the combat event block; EventAct* and other Event-prefixed constants are unrelated enums.
					continue
				}
				for _, spec := range gd.Specs {
					vs := spec.(*ast.ValueSpec)
					typ, ok := vs.Type.(*ast.Ident)
					if !ok || typ.Name != "uint8" || len(vs.Values) != len(vs.Names) {
						continue
					}
					for i, name := range vs.Names {
						if !strings.HasPrefix(name.Name, "Event") {
							continue
						}
						lit, ok := vs.Values[i].(*ast.BasicLit)
						if !ok || lit.Kind != token.INT {
							continue
						}
						v, err := strconv.ParseUint(lit.Value, 0, 8)
						if err != nil {
							t.Fatalf("%s: %v", name.Name, err)
						}
						kinds[name.Name] = uint8(v)
					}
				}
			}
		}
	}
	return kinds
}

func declaresName(gd *ast.GenDecl, want string) bool {
	for _, spec := range gd.Specs {
		if vs, ok := spec.(*ast.ValueSpec); ok {
			for _, n := range vs.Names {
				if n.Name == want {
					return true
				}
			}
		}
	}
	return false
}

func TestEveryProtocolEventKindHasSound(t *testing.T) {
	kinds := protocolEventKinds(t)
	if len(kinds) < 19 || kinds["EventAchievement"] != protocol.EventAchievement || kinds["EventCastHit"] != protocol.EventCastHit {
		t.Fatalf("protocol event parse looks wrong: %v", kinds)
	}
	cues := map[sfx.CueKind]bool{}
	for _, c := range sfx.AllCues() {
		cues[c] = true
	}
	for name, kind := range kinds {
		s, ok := sfx.EventSoundFor(kind)
		if !ok {
			t.Errorf("%s (%d) has no sound mapping; map it or add an explicit Silent entry", name, kind)
			continue
		}
		if s.Silent {
			continue
		}
		if !cues[s.Cue] {
			t.Errorf("%s maps to unknown cue %d", name, s.Cue)
		}
		if s.Volume <= 0 || s.Volume > 1 || s.Rate <= 0 {
			t.Errorf("%s: volume %.2f / rate %.2f out of range", name, s.Volume, s.Rate)
		}
	}
	// The previously silent kinds now have dedicated cues.
	for kind, want := range map[uint8]sfx.CueKind{
		protocol.EventPlayerHit:   sfx.CuePlayerHurt,
		protocol.EventDodge:       sfx.CueDodge,
		protocol.EventCastFail:    sfx.CueCastFail,
		protocol.EventAchievement: sfx.CueAchievement,
		protocol.EventHoTTick:     sfx.CueHoTTick,
		protocol.EventDoTTick:     sfx.CueDoTTick,
		protocol.EventAbsorb:      sfx.CueAbsorb,
		protocol.EventCritHeal:    sfx.CueHeal,
	} {
		if s, _ := sfx.EventSoundFor(kind); s.Cue != want || s.Silent {
			t.Errorf("event %d plays cue %d (silent=%v), want %d", kind, s.Cue, s.Silent, want)
		}
	}
	// Periodic ticks fire constantly in group fights; keep them well under direct hits.
	hit, _ := sfx.EventSoundFor(protocol.EventCastHit)
	for _, kind := range []uint8{protocol.EventHoTTick, protocol.EventDoTTick} {
		if s, _ := sfx.EventSoundFor(kind); s.Volume >= hit.Volume/2 {
			t.Errorf("tick event %d volume %.2f, want under half of a cast hit (%.2f)", kind, s.Volume, hit.Volume)
		}
	}
}

func TestBGMBytesSelectsTrackPerZoneKey(t *testing.T) {
	hub, dungeon, boss := sfx.BGMBytes(sfx.ZoneKeyHub), sfx.BGMBytes(sfx.ZoneKeyDungeon), sfx.BGMBytes(sfx.ZoneKeyBoss)
	if !bytes.Equal(hub, sfx.HubBGMBytes()) || !bytes.Equal(dungeon, sfx.DungeonBGMBytes()) || !bytes.Equal(boss, sfx.BossBGMBytes()) {
		t.Fatal("BGMBytes does not return the matching track")
	}
	if bytes.Equal(boss, dungeon) || bytes.Equal(boss, hub) {
		t.Fatal("boss track must differ from hub and dungeon tracks")
	}
	if !bytes.Equal(sfx.BGMBytes(sfx.ZoneKey(200)), hub) {
		t.Fatal("unknown zone key should fall back to the hub track")
	}
}

func TestBankZoneKeyTracksSelection(t *testing.T) {
	// NewBank(nil) has no mixer, so this exercises the selection state without audio output.
	b := sfx.NewBank(nil)
	b.SetZoneBGM(true)
	if b.ZoneKey() != sfx.ZoneKeyDungeon {
		t.Fatalf("SetZoneBGM(true) selected %d, want dungeon", b.ZoneKey())
	}
	b.SetZoneKey(sfx.ZoneKeyBoss)
	if b.ZoneKey() != sfx.ZoneKeyBoss {
		t.Fatalf("SetZoneKey(boss) selected %d", b.ZoneKey())
	}
	b.SetZoneBGM(false)
	if b.ZoneKey() != sfx.ZoneKeyHub {
		t.Fatalf("SetZoneBGM(false) selected %d, want hub", b.ZoneKey())
	}
	b.SetZoneKey(sfx.ZoneKey(99))
	if b.ZoneKey() != sfx.ZoneKeyHub {
		t.Fatalf("out-of-range key selected %d, want hub fallback", b.ZoneKey())
	}
	var nilBank *sfx.Bank
	nilBank.SetZoneKey(sfx.ZoneKeyBoss)
	if nilBank.ZoneKey() != sfx.ZoneKeyHub {
		t.Fatal("nil bank should report the hub key")
	}
}

func TestSynthesizedBGMLoopsAreValid(t *testing.T) {
	for name, raw := range map[string][]byte{
		"hub":     sfx.HubBGMBytes(),
		"dungeon": sfx.DungeonBGMBytes(),
		"boss":    sfx.BossBGMBytes(),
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
