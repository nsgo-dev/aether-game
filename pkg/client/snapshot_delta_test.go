package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestLocalSnapshotBacklogDoesNotDisconnect(t *testing.T) {
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	defer lb.Close()
	peer := lb.Dial()
	sess := client.NewSession(peer, lb.LocalID(), client.Options{Name: "Traveler"})
	defer sess.Close()
	// Ten seconds of snapshots queued while the renderer was stalled.
	for tick := uint64(1); tick <= 300; tick++ {
		raw := protocol.EncodeSnapshot(protocol.Snapshot{Tick: tick, RoomID: 7, Zone: protocol.ZoneHub})
		if err := lb.Send(peer.LocalID(), netplay.ChannelUnreliable, raw); err != nil {
			t.Fatal(err)
		}
	}
	sess.Poll()
	guard := server.DefaultGuard()
	var count int
	var last uint64
	for pkt, ok := lb.Recv(); ok; pkt, ok = lb.Recv() {
		if _, err := guard.Check(pkt.From, pkt); err != nil {
			t.Fatalf("snapshot backlog disconnected the local player at packet %d: %v", count+1, err)
		}
		tick, err := protocol.DecodeSnapshotAck(pkt.Payload)
		if err != nil {
			t.Fatal(err)
		}
		count++
		last = tick
	}
	if count != 1 || last != 300 {
		t.Fatalf("got %d acknowledgements ending at %d, want only tick 300", count, last)
	}
}

// The session acknowledges the newest decoded snapshot, skips deltas whose base it does not hold, and forgets its bases when the server moves it to another room.
func TestSessionAcksSnapshotsAndDecodesDeltas(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Amber"})
	defer sess.Close()
	acks := func() (out []uint64) {
		for {
			pkt, ok := srv.Recv()
			if !ok {
				return out
			}
			if pkt.Payload[0] == protocol.MsgSnapshotAck {
				tick, err := protocol.DecodeSnapshotAck(pkt.Payload)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, tick)
			}
		}
	}
	send := func(raw []byte) {
		if err := srv.Send(2, netplay.ChannelUnreliable, raw); err != nil {
			t.Fatal(err)
		}
	}
	snapAt := func(tick uint64, x float32) protocol.Snapshot {
		return protocol.Snapshot{RoomID: 7, Tick: tick, Zone: protocol.ZoneHub, Players: []protocol.PlayerSnapshot{{PeerID: 2, Name: "Amber", X: x, HP: 500, MaxHP: 800}}}
	}

	_ = sess.Step(protocol.Input{})
	if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30})); err != nil {
		t.Fatal(err)
	}
	base := protocol.EncodeSnapshot(snapAt(10, 1))
	send(base)
	_ = sess.Step(protocol.Input{})
	if got := acks(); len(got) != 1 || got[0] != 10 {
		t.Fatalf("acks after a full snapshot = %v, want [10]", got)
	}

	var enc protocol.DeltaEncoder
	send(enc.AppendDelta(nil, 10, base, protocol.EncodeSnapshot(snapAt(13, 2.5))))
	_ = sess.Step(protocol.Input{})
	snap, ok := sess.Snapshot()
	if !ok || snap.Tick != 13 || len(snap.Players) != 1 || snap.Players[0].X != 2.5 {
		t.Fatalf("delta snapshot = %+v, want tick 13 with the moved player", snap)
	}
	if got := acks(); len(got) != 1 || got[0] != 13 {
		t.Fatalf("acks after a delta = %v, want [13]", got)
	}

	// A delta against a base the session never received is skipped and not acknowledged.
	send(enc.AppendDelta(nil, 11, base, protocol.EncodeSnapshot(snapAt(16, 4))))
	_ = sess.Step(protocol.Input{})
	if snap, _ := sess.Snapshot(); snap.Tick != 13 {
		t.Fatalf("an undecodable delta replaced the snapshot: tick %d", snap.Tick)
	}
	if got := acks(); len(got) != 0 {
		t.Fatalf("acknowledged an undecodable delta: %v", got)
	}

	// After a room move the old room's bases are gone: a delta naming one is skipped.
	send(protocol.EncodeSnapshot(snapAt(19, 3)))
	if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, RoomID: 9})); err != nil {
		t.Fatal(err)
	}
	_ = sess.Step(protocol.Input{})
	if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 9, PeerID: 2, TickRate: 30})); err != nil {
		t.Fatal(err)
	}
	_ = sess.Step(protocol.Input{})
	if got := acks(); len(got) != 0 {
		t.Fatalf("acknowledged previous room after transfer: %v", got)
	}
	inst := snapAt(20, 0)
	inst.RoomID = 9
	send(enc.AppendDelta(nil, 10, base, protocol.EncodeSnapshot(inst)))
	_ = sess.Step(protocol.Input{})
	if sess.HasSnapshot() {
		t.Fatal("a delta against the previous room's snapshot must not decode")
	}
}
