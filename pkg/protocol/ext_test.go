package protocol_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func sampleExt() []protocol.ExtField {
	return []protocol.ExtField{
		{Tag: protocol.ExtRangeWave1, Data: []byte{1, 2, 3}},
		{Tag: protocol.ExtRangeEconomy + 4, Data: []byte("wallet")},
		{Tag: 0xEE, Data: nil}, // unknown to everyone: must survive decoding untouched
	}
}

// extEqual compares two blocks field by field, treating nil and empty Data as equal.
func extEqual(a, b []protocol.ExtField) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Tag != b[i].Tag || !bytes.Equal(a[i].Data, b[i].Data) {
			return false
		}
	}
	return true
}

func TestExtRoundTripEveryMessage(t *testing.T) {
	ext := sampleExt()

	for _, token := range []string{"", "signed-token"} {
		join := protocol.Join{Room: "spire-01", Name: "Velo", Class: 1, AuthToken: token, Ext: ext}
		got, err := protocol.DecodeJoin(protocol.EncodeJoin(join))
		if err != nil || got.AuthToken != token || !extEqual(got.Ext, ext) {
			t.Fatalf("Join token=%q round trip = %+v, %v", token, got, err)
		}
	}

	welcome := protocol.Welcome{RoomID: 9, PeerID: netplay.PeerID(3), TickRate: 30, ArenaRadius: 18, Ext: ext}
	if got, err := protocol.DecodeWelcome(protocol.EncodeWelcome(welcome)); err != nil || got.RoomID != 9 || !extEqual(got.Ext, ext) {
		t.Fatalf("Welcome round trip = %+v, %v", got, err)
	}

	cmd := protocol.Command{Kind: protocol.CmdEconomyAction, Arg: 7, Ext: &ext}
	if got, err := protocol.DecodeCommand(protocol.EncodeCommand(cmd)); err != nil || got.Kind != cmd.Kind || got.Arg != 7 || got.Ref != 0 || got.Ext == nil || !extEqual(*got.Ext, ext) {
		t.Fatalf("Command round trip = %+v, %v", got, err)
	}
	if got, err := protocol.DecodeCommand(protocol.EncodeCommand(protocol.Command{Kind: 1, Ref: 5})); err != nil || got.Ext != nil {
		t.Fatalf("Command without a block decoded Ext = %v, %v; want nil", got.Ext, err)
	}

	snap := sampleHubSnapshot()
	snap.Ext = ext
	got, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
	if err != nil || !extEqual(got.Ext, ext) || got.Boss.TelegraphInnerRadius != 0 || len(got.Players) != len(snap.Players) {
		t.Fatalf("Snapshot round trip: ext=%+v inner=%v err=%v", got.Ext, got.Boss.TelegraphInnerRadius, err)
	}

	prof := protocol.ProfileUpdate{Level: 12, Gold: 345, Ext: ext}
	gotProf, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil || gotProf.Level != 12 || gotProf.Gold != 345 || !extEqual(gotProf.Ext, ext) {
		t.Fatalf("Profile round trip = level %d gold %d ext %+v, %v", gotProf.Level, gotProf.Gold, gotProf.Ext, err)
	}
}

// Without extensions every message keeps its legacy bytes, and adding a block only appends after them, so decoders that predate the block read the same values and stop before it.
func TestExtOmittedWhenEmptyAndAppendedAfterLegacyBytes(t *testing.T) {
	ext := sampleExt()

	if n := len(protocol.EncodeCommand(protocol.Command{Kind: 1, Arg: 2})); n != 3 {
		t.Fatalf("Command without Ref or Ext = %d bytes, want the 3-byte legacy layout", n)
	}
	legacyCmd := protocol.EncodeCommand(protocol.Command{Kind: 1, Arg: 2, Ref: 0x1234})
	extCmd := protocol.EncodeCommand(protocol.Command{Kind: 1, Arg: 2, Ref: 0x1234, Ext: &ext})
	if !bytes.HasPrefix(extCmd, legacyCmd) || len(extCmd) == len(legacyCmd) {
		t.Fatal("Command ext block must follow the Ref trailer")
	}

	w := protocol.Welcome{RoomID: 1, PeerID: 2, TickRate: 30, ArenaRadius: 5}
	legacyW := protocol.EncodeWelcome(w)
	if len(legacyW) != 19 {
		t.Fatalf("Welcome without Ext = %d bytes, want 19", len(legacyW))
	}
	w.Ext = ext
	if !bytes.HasPrefix(protocol.EncodeWelcome(w), legacyW) {
		t.Fatal("Welcome ext block must follow the fixed layout")
	}

	join := protocol.Join{Room: "r", Name: "n"}
	legacyJ := protocol.EncodeJoin(join)
	join.Ext = ext
	if withExt := protocol.EncodeJoin(join); !bytes.HasPrefix(withExt, legacyJ) {
		t.Fatal("Join ext block must follow the legacy fields")
	}

	snap := sampleHubSnapshot()
	legacyS := protocol.EncodeSnapshot(snap)
	got, err := protocol.DecodeSnapshot(legacyS)
	if err != nil || got.Ext != nil {
		t.Fatalf("legacy snapshot decoded Ext = %+v, %v; want nil", got.Ext, err)
	}
	snap.Ext = ext
	if !bytes.HasPrefix(protocol.EncodeSnapshot(snap), legacyS) {
		t.Fatal("Snapshot ext block must follow the legacy trailers")
	}

	prof := protocol.ProfileUpdate{Level: 3}
	legacyP := protocol.EncodeProfile(prof)
	prof.Ext = ext
	if !bytes.HasPrefix(protocol.EncodeProfile(prof), legacyP) {
		t.Fatal("Profile ext block must follow the SocialView trailer")
	}
	if gotP, err := protocol.DecodeProfile(legacyP); err != nil || gotP.Ext != nil {
		t.Fatalf("legacy profile decoded Ext = %+v, %v; want nil", gotP.Ext, err)
	}
}

func TestExtRejectsTruncatedBlocks(t *testing.T) {
	legacy := protocol.EncodeWelcome(protocol.Welcome{TickRate: 30})
	full := protocol.EncodeWelcome(protocol.Welcome{TickRate: 30, Ext: sampleExt()})
	for cut := len(legacy) + 1; cut < len(full); cut++ {
		if _, err := protocol.DecodeWelcome(full[:cut]); !errors.Is(err, protocol.ErrTruncated) {
			t.Fatalf("Welcome cut at %d/%d: err = %v, want ErrTruncated", cut, len(full), err)
		}
	}
	ext := sampleExt()
	cmd := protocol.EncodeCommand(protocol.Command{Kind: 1, Ext: &ext})
	for cut := 6; cut < len(cmd); cut++ {
		if _, err := protocol.DecodeCommand(cmd[:cut]); !errors.Is(err, protocol.ErrTruncated) {
			t.Fatalf("Command cut at %d/%d: err = %v, want ErrTruncated", cut, len(cmd), err)
		}
	}
	snap := sampleHubSnapshot()
	snap.Ext = sampleExt()
	raw := protocol.EncodeSnapshot(snap)
	if _, err := protocol.DecodeSnapshot(raw[:len(raw)-1]); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("Snapshot missing its last ext byte: err = %v, want ErrTruncated", err)
	}
}

func TestExtRejectsOversizeBlocks(t *testing.T) {
	base := protocol.EncodeWelcome(protocol.Welcome{TickRate: 30})

	tooMany := append(bytes.Clone(base), protocol.MaxExtFields+1)
	for range protocol.MaxExtFields + 1 {
		tooMany = append(tooMany, 1, 0, 0)
	}
	if _, err := protocol.DecodeWelcome(tooMany); !errors.Is(err, protocol.ErrLimitExceed) {
		t.Fatalf("%d fields: err = %v, want ErrLimitExceed", protocol.MaxExtFields+1, err)
	}

	big := append(bytes.Clone(base), 1, 1, 0x00, 0x10) // one field announcing 4096 data bytes: 4100-byte block
	big = append(big, make([]byte, 4096)...)
	if _, err := protocol.DecodeWelcome(big); !errors.Is(err, protocol.ErrLimitExceed) {
		t.Fatalf("4100-byte block: err = %v, want ErrLimitExceed", err)
	}

	// Encoders never emit an invalid block: fields past the caps are dropped and ExtValid reports it.
	var many []protocol.ExtField
	for i := range protocol.MaxExtFields + 5 {
		many = append(many, protocol.ExtField{Tag: uint8(i + 1), Data: []byte{byte(i)}})
	}
	if protocol.ExtValid(many) {
		t.Fatal("ExtValid accepted more than MaxExtFields fields")
	}
	got, err := protocol.DecodeWelcome(protocol.EncodeWelcome(protocol.Welcome{Ext: many}))
	if err != nil || len(got.Ext) != protocol.MaxExtFields {
		t.Fatalf("encoded %d fields: decoded %d, %v; want %d", len(many), len(got.Ext), err, protocol.MaxExtFields)
	}
	huge := []protocol.ExtField{{Tag: 1, Data: make([]byte, protocol.MaxExtBytes)}, {Tag: 2, Data: []byte{9}}}
	if protocol.ExtValid(huge) {
		t.Fatal("ExtValid accepted a block larger than MaxExtBytes")
	}
	got, err = protocol.DecodeWelcome(protocol.EncodeWelcome(protocol.Welcome{Ext: huge}))
	if err != nil || len(got.Ext) != 1 || got.Ext[0].Tag != 2 {
		t.Fatalf("oversize field must be dropped and the rest kept: %+v, %v", got.Ext, err)
	}
	if !protocol.ExtValid(sampleExt()) {
		t.Fatal("ExtValid rejected a small block")
	}
}

func TestExtGetSetAndUnknownTags(t *testing.T) {
	var ext []protocol.ExtField
	ext = protocol.ExtSet(ext, 0x05, []byte{1})
	ext = protocol.ExtSet(ext, 0x71, []byte{2})
	ext = protocol.ExtSet(ext, 0x05, []byte{3})
	if len(ext) != 2 {
		t.Fatalf("ExtSet must replace an existing tag, got %d fields", len(ext))
	}
	if d, ok := protocol.ExtGet(ext, 0x05); !ok || !bytes.Equal(d, []byte{3}) {
		t.Fatalf("ExtGet(0x05) = %v, %v", d, ok)
	}
	if _, ok := protocol.ExtGet(ext, 0x42); ok {
		t.Fatal("ExtGet found a tag that was never set")
	}

	// A message carrying only tags this build does not know still decodes, and the fields are kept for anyone who does.
	future := []protocol.ExtField{{Tag: 0xF0, Data: []byte("future")}}
	cmd, err := protocol.DecodeCommand(protocol.EncodeCommand(protocol.Command{Kind: 4, Ext: &future}))
	if err != nil || cmd.Kind != 4 || cmd.Ext == nil {
		t.Fatalf("unknown tag must not break decoding: %+v, %v", cmd, err)
	}
	if d, ok := protocol.ExtGet(*cmd.Ext, 0xF0); !ok || string(d) != "future" {
		t.Fatalf("unknown tag not preserved: %+v", cmd.Ext)
	}
}

func TestExtSnapshotReuseIsAllocationFreeAndClonesDeep(t *testing.T) {
	snap := sampleHubSnapshot()
	snap.Ext = sampleExt()
	raw := protocol.EncodeSnapshot(snap)
	var dst protocol.Snapshot
	if err := protocol.DecodeSnapshotInto(raw, &dst); err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(50, func() {
		if err := protocol.DecodeSnapshotInto(raw, &dst); err != nil {
			t.Fatal(err)
		}
		if _, ok := protocol.ExtGet(dst.Ext, protocol.ExtRangeWave1); !ok {
			t.Fatal("ext field lost on reuse")
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state DecodeSnapshotInto + ExtGet allocated %.1f times per run, want 0", allocs)
	}

	// The decoded fields must not alias the packet buffer, which the transport reuses.
	raw2 := bytes.Clone(raw)
	if err := protocol.DecodeSnapshotInto(raw2, &dst); err != nil {
		t.Fatal(err)
	}
	clear(raw2)
	if d, _ := protocol.ExtGet(dst.Ext, protocol.ExtRangeWave1); !bytes.Equal(d, []byte{1, 2, 3}) {
		t.Fatalf("ext data aliases the packet buffer: %v", d)
	}

	var clone protocol.Snapshot
	protocol.CloneSnapshotInto(&clone, &dst)
	dst.Ext[0].Data[0] = 99
	if !extEqual(clone.Ext, sampleExt()) {
		t.Fatalf("CloneSnapshotInto shares ext data with its source: %+v", clone.Ext)
	}
	// A later snapshot without a block clears the previous one.
	if err := protocol.DecodeSnapshotInto(protocol.EncodeSnapshot(sampleHubSnapshot()), &dst); err != nil || len(dst.Ext) != 0 {
		t.Fatalf("reused snapshot kept a stale ext block: %+v, %v", dst.Ext, err)
	}
}
