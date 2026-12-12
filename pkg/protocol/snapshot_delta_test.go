package protocol_test

import (
	"bytes"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestSnapshotAckRoundTrip(t *testing.T) {
	raw := protocol.EncodeSnapshotAck(123456789)
	tick, err := protocol.DecodeSnapshotAck(raw)
	if err != nil || tick != 123456789 {
		t.Fatalf("DecodeSnapshotAck = %d, %v", tick, err)
	}
	for _, bad := range [][]byte{nil, raw[:5], append(raw, 0), {protocol.MsgSnapshot, 0, 0, 0, 0, 0, 0, 0, 0}} {
		if _, err := protocol.DecodeSnapshotAck(bad); err == nil {
			t.Fatalf("DecodeSnapshotAck accepted %v", bad)
		}
	}
}

// A delta reproduces the exact MsgSnapshot encoding whatever changed between base and current (moved players, a different player count, a longer or shorter encoding), and is much smaller than the full encoding when little changed.
func TestSnapshotDeltaRoundTrip(t *testing.T) {
	baseSnap := sampleHubSnapshot()
	base := protocol.EncodeSnapshot(baseSnap)

	moved := sampleHubSnapshot()
	moved.Tick++
	for i := range moved.Players {
		moved.Players[i].X += 0.25
		moved.Players[i].Yaw += 0.1
	}
	grown := sampleHubSnapshot()
	grown.Tick += 2
	grown.Players = append(grown.Players, grown.Players[0])
	grown.Players[len(grown.Players)-1].PeerID = 99
	shrunk := sampleHubSnapshot()
	shrunk.Tick += 3
	shrunk.Adds = shrunk.Adds[:3]

	var enc protocol.DeltaEncoder
	var dec protocol.DeltaDecoder
	for _, cur := range []protocol.Snapshot{moved, grown, shrunk} {
		want := protocol.EncodeSnapshot(cur)
		delta := enc.AppendDelta(nil, baseSnap.Tick, base, want)
		if tick, err := protocol.DeltaBaseTick(delta); err != nil || tick != baseSnap.Tick {
			t.Fatalf("DeltaBaseTick = %d, %v", tick, err)
		}
		got, err := dec.Decode(delta, base)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Fatal("delta did not reproduce the snapshot encoding")
		}
		if _, err := protocol.DecodeSnapshot(got); err != nil {
			t.Fatalf("reconstructed snapshot does not decode: %v", err)
		}
	}
	small := enc.AppendDelta(nil, baseSnap.Tick, base, protocol.EncodeSnapshot(moved))
	if len(small)*4 > len(base) {
		t.Fatalf("delta of a small change is %d bytes for a %d byte snapshot, want under a quarter", len(small), len(base))
	}
}

func TestSnapshotDeltaRejectsCorruptPayloads(t *testing.T) {
	base := protocol.EncodeSnapshot(sampleHubSnapshot())
	var enc protocol.DeltaEncoder
	var dec protocol.DeltaDecoder
	good := enc.AppendDelta(nil, 1, base, base)
	cases := map[string][]byte{
		"short":     good[:5],
		"wrong tag": append([]byte{protocol.MsgSnapshot}, good[1:]...),
		"truncated": good[:len(good)-2],
		"oversized length": func() []byte {
			b := append([]byte(nil), good...)
			b[9], b[10], b[11], b[12] = 0xff, 0xff, 0xff, 0x7f
			return b
		}(),
		"length beyond stream": func() []byte {
			b := append([]byte(nil), good...)
			b[9]++
			return b
		}(),
	}
	for name, payload := range cases {
		if _, err := dec.Decode(payload, base); err == nil {
			t.Fatalf("%s: Decode accepted a corrupt delta", name)
		}
	}
	// The wrong base yields bytes that are not a snapshot.
	wrong := make([]byte, len(base))
	if _, err := dec.Decode(good, wrong); err == nil {
		t.Fatal("Decode accepted a delta against the wrong base")
	}
	if got, err := dec.Decode(good, base); err != nil || !bytes.Equal(got, base) {
		t.Fatalf("decoder unusable after errors: %v", err)
	}
}
