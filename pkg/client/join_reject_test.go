package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestSessionJoinRejectAndRetryJoin(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Room: "r", Name: "Kazuha"})
	defer sess.Close()

	recvJoin := func() bool {
		t.Helper()
		pkt, ok := srv.Recv()
		if !ok {
			return false
		}
		if _, err := protocol.DecodeJoin(pkt.Payload); err != nil {
			t.Fatalf("expected Join packet, got tag %d: %v", pkt.Payload[0], err)
		}
		return true
	}

	_ = sess.Step(protocol.Input{})
	if !recvJoin() {
		t.Fatal("server did not receive initial Join")
	}
	if _, rejected := sess.JoinRejected(); rejected || sess.HasSnapshot() {
		t.Fatal("fresh session must not report a rejection or snapshot")
	}

	want := protocol.JoinReject{Code: protocol.JoinRejectNameOnline, Reason: "name already online"}
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeJoinReject(want))
	_ = sess.Step(protocol.Input{})
	got, rejected := sess.JoinRejected()
	if !rejected || got != want {
		t.Fatalf("JoinRejected = %+v,%v want %+v,true", got, rejected, want)
	}
	if _, ok := srv.Recv(); ok {
		t.Fatal("rejected session must not resend Join or send Input on its own")
	}

	sess.RetryJoin()
	if _, rejected := sess.JoinRejected(); rejected {
		t.Fatal("RetryJoin must clear the rejection")
	}
	_ = sess.Step(protocol.Input{})
	if !recvJoin() {
		t.Fatal("RetryJoin must resend the Join on the next Step")
	}

	// The server may refuse the seat right after Welcome (world failed to load the character); that still counts before the first snapshot.
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 6, PeerID: 2, TickRate: 30}))
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeJoinReject(protocol.JoinReject{Reason: "load failed"}))
	sess.Poll()
	if _, rejected := sess.JoinRejected(); !rejected || sess.RoomID() != 0 {
		t.Fatalf("post-Welcome reject before any snapshot must be reported and clear the seat: room=%d", sess.RoomID())
	}
	sess.RetryJoin()
	_ = sess.Step(protocol.Input{})
	if !recvJoin() {
		t.Fatal("RetryJoin after a post-Welcome reject must resend the Join")
	}

	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30}))
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 7, Tick: 1}))
	sess.Poll()
	if !sess.HasSnapshot() || sess.RoomID() != 7 {
		t.Fatalf("expected seated session with snapshot: room=%d snap=%v", sess.RoomID(), sess.HasSnapshot())
	}
	// Stray rejects once snapshots flow are ignored and RetryJoin is a no-op once seated.
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeJoinReject(want))
	sess.Poll()
	if _, rejected := sess.JoinRejected(); rejected {
		t.Fatal("reject arriving after the first snapshot must be ignored")
	}
	sess.RetryJoin()
	_ = sess.Step(protocol.Input{})
	pkt, ok := srv.Recv()
	for ok && pkt.Payload[0] == protocol.MsgSnapshotAck {
		// The session acknowledges the snapshot it decoded (delta compression); that is not a resent Join.
		pkt, ok = srv.Recv()
	}
	if !ok || pkt.Payload[0] != protocol.MsgInput {
		t.Fatalf("seated session must keep sending Input after RetryJoin, got ok=%v", ok)
	}
}
