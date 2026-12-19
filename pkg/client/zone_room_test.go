package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// A server-driven move names the destination's join tag; Room must follow it so a reconnect rejoins that room instead of the room the session first logged in to.
func TestZoneTransferTagUpdatesRoom(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Amber", Room: "lobby-1"})
	defer sess.Close()
	_ = sess.Step(protocol.Input{})
	send := func(raw []byte) {
		if err := srv.Send(2, netplay.ChannelReliableOrdered, raw); err != nil {
			t.Fatal(err)
		}
		sess.Poll()
	}
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 3, PeerID: 2, TickRate: 30}))

	send(protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, RoomID: 9, Tag: "room-9"}))
	if got := sess.Room(); got != "room-9" {
		t.Fatalf("Room after moving into the instance = %q, want room-9", got)
	}
	// A transfer from an older server carries no tag and leaves Room alone.
	send(protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToHub, RoomID: 4}))
	if got := sess.Room(); got != "room-9" {
		t.Fatalf("a tagless transfer changed Room to %q", got)
	}
}

// SendCommand carries Command.Ref, so wave B's stable mail references reach the server.
func TestSendCommandCarriesRef(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Amber"})
	defer sess.Close()
	_ = sess.Step(protocol.Input{})
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 1, PeerID: 2}))
	sess.Poll()
	want := protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPayCODMailBase, Ref: 513}
	if err := sess.SendCommand(want); err != nil {
		t.Fatal(err)
	}
	for {
		pkt, ok := srv.Recv()
		if !ok {
			t.Fatal("command not sent")
		}
		if pkt.Payload[0] != protocol.MsgCommand {
			continue
		}
		got, err := protocol.DecodeCommand(pkt.Payload)
		if err != nil || got != want {
			t.Fatalf("command = %+v err=%v, want %+v", got, err, want)
		}
		return
	}
}
