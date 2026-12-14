package protocol_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestTutorialPayloadRoundTripsThroughProfileUpdate(t *testing.T) {
	for _, v := range []protocol.TutorialView{
		{Step: protocol.TutorialStepMove},
		{Step: protocol.TutorialStepEquip},
		{Step: protocol.TutorialStepCount, Flags: protocol.TutorialFlagDone},
		{Step: protocol.TutorialStepCount, Flags: protocol.TutorialFlagSkipped},
	} {
		upd := protocol.ProfileUpdate{Ext: protocol.ExtSet(nil, protocol.ExtTagTutorial, protocol.AppendTutorial(nil, v))}
		got, err := protocol.DecodeProfile(protocol.EncodeProfile(upd))
		if err != nil {
			t.Fatalf("DecodeProfile: %v", err)
		}
		data, ok := protocol.ExtGet(got.Ext, protocol.ExtTagTutorial)
		if !ok {
			t.Fatal("tutorial field lost on the wire")
		}
		back, ok := protocol.DecodeTutorial(data)
		if !ok || back != v {
			t.Fatalf("tutorial round trip = %+v %v, want %+v", back, ok, v)
		}
		wantActive := v.Flags == 0 && v.Step < protocol.TutorialStepCount
		if back.Active() != wantActive {
			t.Fatalf("Active() = %v for %+v", back.Active(), v)
		}
	}
	if _, ok := protocol.DecodeTutorial([]byte{protocol.TutorialStepCount + 1, 0}); ok {
		t.Fatal("a step past the end must be rejected")
	}
	if _, ok := protocol.DecodeTutorial([]byte{1}); ok {
		t.Fatal("a short payload must be rejected")
	}
}

func TestTelegraphPayloadRoundTripAndLimits(t *testing.T) {
	in := []protocol.Telegraph{
		{EntityID: 100, Shape: protocol.TelegraphAvoid, X: -12.3, Z: 45.6, Radius: 4.2, ImpactTick: 65530, TotalSec: 1.4},
		{EntityID: 1, TargetPeer: 70000, Shape: protocol.TelegraphTankBuster, X: 3, Z: -4, Radius: 2.5, ImpactTick: 12},
		{EntityID: 7, Shape: protocol.TelegraphShockwave, X: 0, Z: 0, Radius: 9, InnerRadius: 3.5, ImpactTick: 300, TotalSec: 2.6},
	}
	payload := protocol.AppendTelegraphs(nil, in)
	got, err := protocol.DecodeTelegraphs(nil, payload)
	if err != nil {
		t.Fatalf("DecodeTelegraphs: %v", err)
	}
	if len(got) != len(in) {
		t.Fatalf("decoded %d telegraphs, want %d", len(got), len(in))
	}
	near := func(a, b float32) bool { return a-b < 0.051 && b-a < 0.051 }
	for i, w := range in {
		g := got[i]
		if g.EntityID != w.EntityID || g.TargetPeer != w.TargetPeer || g.Shape != w.Shape || g.ImpactTick != w.ImpactTick ||
			!near(g.X, w.X) || !near(g.Z, w.Z) || !near(g.Radius, w.Radius) || !near(g.InnerRadius, w.InnerRadius) || !near(g.TotalSec, w.TotalSec) {
			t.Fatalf("telegraph %d = %+v, want %+v", i, g, w)
		}
	}

	// Time to impact is measured against the snapshot tick, across the 16-bit wrap.
	if s := got[0].SecondsToImpact(65500, 30); s != 1 {
		t.Fatalf("SecondsToImpact = %v, want 1", s)
	}
	wrapped := protocol.Telegraph{ImpactTick: protocol.TelegraphImpactTick(1<<16 + 15)}
	if s := wrapped.SecondsToImpact(1<<16-15, 30); s != 1 {
		t.Fatalf("SecondsToImpact across the wrap = %v, want 1", s)
	}
	if s := got[1].SecondsToImpact(12, 30); s != 0 {
		t.Fatalf("a due telegraph must report 0, got %v", s)
	}

	for cut := 1; cut < len(payload); cut++ {
		if _, err := protocol.DecodeTelegraphs(nil, payload[:cut]); err == nil {
			t.Fatalf("a payload truncated to %d bytes must be rejected", cut)
		}
	}
	if _, err := protocol.DecodeTelegraphs(nil, append(slices.Clone(payload), 0)); err == nil {
		t.Fatal("trailing bytes must be rejected")
	}
	bad := slices.Clone(payload)
	bad[3] |= 0x80 // first entry's shape byte
	if _, err := protocol.DecodeTelegraphs(nil, bad); err == nil {
		t.Fatal("unknown flag bits must be rejected")
	}

	many := make([]protocol.Telegraph, protocol.MaxTelegraphs+10)
	for i := range many {
		many[i] = protocol.Telegraph{EntityID: uint32(100 + i), TargetPeer: uint32(1000 + i), Shape: protocol.TelegraphShockwave, Radius: 60, InnerRadius: 4, TotalSec: 3}
	}
	big := protocol.AppendTelegraphs(nil, many)
	if dec, err := protocol.DecodeTelegraphs(nil, big); err != nil || len(dec) != protocol.MaxTelegraphs {
		t.Fatalf("a capped payload decodes to %d entries (err %v), want %d", len(dec), err, protocol.MaxTelegraphs)
	}
	if !protocol.ExtValid(protocol.ExtSet(nil, protocol.ExtTagTelegraphs, big)) {
		t.Fatal("a full telegraph payload must fit one extension block")
	}
	over := protocol.AppendTelegraphs(nil, []protocol.Telegraph{{EntityID: 1 << 20}})
	if dec, err := protocol.DecodeTelegraphs(nil, over); err != nil || len(dec) != 0 {
		t.Fatalf("entity ids past 16 bits must be dropped, got %+v %v", dec, err)
	}
	tooMany := append([]byte{protocol.MaxTelegraphs + 1}, payload[1:]...)
	if _, err := protocol.DecodeTelegraphs(nil, tooMany); !errors.Is(err, protocol.ErrLimitExceed) {
		t.Fatalf("a count past the cap must be ErrLimitExceed, got %v", err)
	}

	snap := protocol.Snapshot{Tick: 40, Ext: protocol.ExtSet(nil, protocol.ExtTagTelegraphs, payload)}
	dec, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if data, ok := protocol.ExtGet(dec.Ext, protocol.ExtTagTelegraphs); !ok || !slices.Equal(data, payload) {
		t.Fatal("telegraphs lost on the wire")
	}
}

func TestTelegraphFilterKeepsOnlyTheObserversView(t *testing.T) {
	tgs := []protocol.Telegraph{
		{EntityID: 100, Shape: protocol.TelegraphAvoid, Radius: 3, ImpactTick: 10},
		{EntityID: 101, Shape: protocol.TelegraphAvoid, Radius: 3, ImpactTick: 11},
		{EntityID: 102, TargetPeer: 7, Shape: protocol.TelegraphTargeted, ImpactTick: 12},
	}
	other := protocol.ExtField{Tag: protocol.ExtTagAddTargets, Data: []byte{0}}
	ext := []protocol.ExtField{other, {Tag: protocol.ExtTagTelegraphs, Data: protocol.AppendTelegraphs(nil, tgs)}}
	orig := slices.Clone(ext[1].Data)

	var f protocol.TelegraphFilter
	view := f.ForObserver(ext, 7, []protocol.AddSnapshot{{EntityID: 100}})
	data, ok := protocol.ExtGet(view, protocol.ExtTagTelegraphs)
	if !ok {
		t.Fatal("the observer's telegraphs were dropped")
	}
	got, err := protocol.DecodeTelegraphs(nil, data)
	if err != nil {
		t.Fatalf("DecodeTelegraphs: %v", err)
	}
	if len(got) != 2 || got[0].EntityID != 100 || got[1].EntityID != 102 {
		t.Fatalf("filtered view = %+v, want the visible monster's and the one aimed at the observer", got)
	}
	if _, ok := protocol.ExtGet(view, protocol.ExtTagAddTargets); !ok {
		t.Fatal("other extension fields must be kept")
	}
	if !slices.Equal(ext[1].Data, orig) {
		t.Fatal("the room snapshot's extension block must not be modified")
	}

	view = f.ForObserver(ext, 9, nil)
	if _, ok := protocol.ExtGet(view, protocol.ExtTagTelegraphs); ok {
		t.Fatal("an observer seeing none of the casters must get no telegraph field")
	}
	if len(f.ForObserver([]protocol.ExtField{other}, 9, nil)) != 1 {
		t.Fatal("a block without telegraphs must pass through")
	}
}

func TestProfessionSkillsPayloadRoundTrip(t *testing.T) {
	in := []protocol.ProfessionSkill{{Level: 1, XP: 0}, {Level: 100, XP: 0, Spec: 2}, {Level: 37, XP: 512, Spec: 1}}
	got, err := protocol.DecodeProfessionSkills(protocol.AppendProfessionSkills(nil, in))
	if err != nil || !slices.Equal(got, in) {
		t.Fatalf("round trip = %+v %v, want %+v", got, err, in)
	}
	if _, err := protocol.DecodeProfessionSkills([]byte{2, 1, 0}); err == nil {
		t.Fatal("a truncated payload must be rejected")
	}
}

func TestProfessionCraftArgsCoverEveryRecipe(t *testing.T) {
	seen := map[uint8]bool{}
	for idx := range 32 + protocol.ProfActCraftHiCount {
		for _, times := range []int{1, 3, 5} {
			arg, ok := protocol.ProfessionCraftArg(idx, times)
			if !ok {
				t.Fatalf("recipe %d x%d has no arg", idx, times)
			}
			if seen[arg] {
				t.Fatalf("arg %d is used twice", arg)
			}
			seen[arg] = true
			if arg == protocol.ProfActTutorialSkip || arg == protocol.ProfActResetGather || (arg >= protocol.ProfActTrainBase && arg < protocol.ProfActTrainBase+8) ||
				(arg >= protocol.ProfActSetSpecBase && arg < protocol.ProfActSetSpecBase+18) || (arg >= protocol.ProfActSetSpecHiBase && arg < protocol.ProfActSetSpecHiBase+6) || arg < 16 {
				t.Fatalf("craft arg %d collides with another profession action", arg)
			}
			gi, gt, ok := protocol.ProfessionCraftFromArg(arg)
			if !ok || gi != idx || gt != times {
				t.Fatalf("ProfessionCraftFromArg(%d) = %d x%d %v, want %d x%d", arg, gi, gt, ok, idx, times)
			}
		}
	}
	if _, ok := protocol.ProfessionCraftArg(32+protocol.ProfActCraftHiCount, 1); ok {
		t.Fatal("a recipe past the addressable range must have no arg")
	}
	if _, ok := protocol.ProfessionCraftArg(0, 2); ok {
		t.Fatal("only x1, x3 and x5 batches exist")
	}
}
