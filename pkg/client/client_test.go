package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestSessionHandshakeAndInputSequence(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)

	sess := client.NewSession(cli, 1, client.Options{
		Room:  "arena-a",
		Name:  "Kazuha",
		Class: 0,
	})
	defer sess.Close()

	// First Step transmits Join.
	if err := sess.Step(protocol.Input{}); err != nil {
		t.Fatalf("first Step: %v", err)
	}
	pkt, ok := srv.Recv()
	if !ok {
		t.Fatal("server did not receive Join packet")
	}
	join, err := protocol.DecodeJoin(pkt.Payload)
	if err != nil {
		t.Fatalf("DecodeJoin: %v", err)
	}
	if join.Room != "arena-a" || join.Name != "Kazuha" {
		t.Fatalf("unexpected join: %+v", join)
	}

	// Server replies Welcome; next Step sends sequenced Input.
	welcome := protocol.EncodeWelcome(protocol.Welcome{RoomID: 10, PeerID: 2, TickRate: 30, ArenaRadius: 18})
	if err := srv.Send(2, netplay.ChannelReliableOrdered, welcome); err != nil {
		t.Fatalf("send welcome: %v", err)
	}
	if err := sess.Step(protocol.Input{MoveX: 1, CastSlot: 2}); err != nil {
		t.Fatalf("second Step: %v", err)
	}
	if sess.RoomID() != 10 || sess.PeerID() != 2 {
		t.Fatalf("session state mismatch: room=%d peer=%d", sess.RoomID(), sess.PeerID())
	}

	inPkt, ok := srv.Recv()
	if !ok {
		t.Fatal("server did not receive Input packet")
	}
	in, err := protocol.DecodeInput(inPkt.Payload)
	if err != nil {
		t.Fatalf("DecodeInput: %v", err)
	}
	if in.Seq != 1 || in.MoveX != 1 || in.CastSlot != 2 {
		t.Fatalf("unexpected input: %+v", in)
	}
}
