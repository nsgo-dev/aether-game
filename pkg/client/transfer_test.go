package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestSessionZoneTransferResetsSnapshotsAndHoldsInput(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Amber"})
	defer sess.Close()
	drain := func() (inputs int) {
		for {
			pkt, ok := srv.Recv()
			if !ok {
				return inputs
			}
			if pkt.Payload[0] == protocol.MsgInput {
				inputs++
			}
		}
	}
	send := func(raw []byte, ch netplay.Channel) {
		if err := srv.Send(2, ch, raw); err != nil {
			t.Fatal(err)
		}
	}

	_ = sess.Step(protocol.Input{})
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30}), netplay.ChannelReliableOrdered)
	send(protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 7, Tick: 5000, Zone: protocol.ZoneHub}), netplay.ChannelUnreliable)
	_ = sess.Step(protocol.Input{})
	if snap, ok := sess.Snapshot(); !ok || snap.Tick != 5000 {
		t.Fatalf("hub snapshot not received: %+v ok=%v", snap, ok)
	}

	// The server moves us into an instance; a hub snapshot still in flight must not count.
	send(protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, RoomID: 9, Wing: 1, Difficulty: 2}), netplay.ChannelReliableOrdered)
	send(protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 7, Tick: 5001, Zone: protocol.ZoneHub}), netplay.ChannelUnreliable)
	drain()
	_ = sess.Step(protocol.Input{})
	zt, moving := sess.Transferring()
	if !moving || zt.RoomID != 9 || zt.Wing != 1 || zt.Difficulty != 2 {
		t.Fatalf("Transferring = %+v,%v", zt, moving)
	}
	if sess.HasSnapshot() {
		t.Fatal("snapshots of the room we left must be dropped")
	}
	if n := drain(); n != 0 {
		t.Fatalf("sent %d inputs while moving between rooms, want none until the new Welcome", n)
	}

	// The instance welcomes us; its tick numbering starts over far below the hub's.
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 9, PeerID: 2, TickRate: 30}), netplay.ChannelReliableOrdered)
	send(protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 7, Tick: 5002, Zone: protocol.ZoneHub}), netplay.ChannelUnreliable)
	send(protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 9, Tick: 3, Zone: protocol.ZoneDungeon}), netplay.ChannelUnreliable)
	_ = sess.Step(protocol.Input{})
	if _, moving := sess.Transferring(); moving {
		t.Fatal("the destination Welcome ends the transfer")
	}
	snap, ok := sess.Snapshot()
	if !ok || snap.RoomID != 9 || snap.Tick != 3 || snap.Zone != protocol.ZoneDungeon {
		t.Fatalf("instance snapshot = %+v ok=%v, want room 9 tick 3", snap, ok)
	}
	if sess.RoomID() != 9 {
		t.Fatalf("RoomID = %d, want 9", sess.RoomID())
	}
	_ = sess.Step(protocol.Input{})
	if drain() == 0 {
		t.Fatal("input should resume once the destination room welcomed us")
	}
}

func TestSessionSendChannelChat(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Amber"})
	defer sess.Close()
	_ = sess.Step(protocol.Input{})
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 1, PeerID: 2}))
	sess.Poll()
	if err := sess.SendChannelChat(protocol.ChatChannelWhisper, "Bennett", "hi"); err != nil {
		t.Fatal(err)
	}
	for {
		pkt, ok := srv.Recv()
		if !ok {
			t.Fatal("chat not sent")
		}
		if pkt.Payload[0] != protocol.MsgChat {
			continue
		}
		msg, err := protocol.DecodeChat(pkt.Payload)
		if err != nil || msg.Channel != protocol.ChatChannelWhisper || msg.Target != "Bennett" || msg.Text != "hi" {
			t.Fatalf("chat = %+v err=%v", msg, err)
		}
		return
	}
}
