package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestFollowRoomTransferRejoinsOncePerSeq(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Room: "room-1", Name: "Kazuha"})
	defer sess.Close()

	nextJoin := func() (protocol.Join, bool) {
		t.Helper()
		for {
			pkt, ok := srv.Recv()
			if !ok {
				return protocol.Join{}, false
			}
			if pkt.Payload[0] == protocol.MsgJoin {
				j, err := protocol.DecodeJoin(pkt.Payload)
				if err != nil {
					t.Fatalf("DecodeJoin: %v", err)
				}
				return j, true
			}
		}
	}
	_ = sess.Step(protocol.Input{})
	if j, ok := nextJoin(); !ok || j.Room != "room-1" {
		t.Fatalf("initial Join = %+v ok=%v", j, ok)
	}
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 1, PeerID: 2, TickRate: 30}))
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 1, Tick: 1}))
	sess.Poll()

	var seq uint32
	if _, moved := sess.FollowRoomTransfer(&seq); moved {
		t.Fatal("no transfer without a profile")
	}

	transfer := &protocol.RoomTransferView{Seq: 3, Tag: "pvp-1", Reason: "PvP 匹配成功"}
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeProfile(protocol.ProfileUpdate{Level: 1, Social: &protocol.SocialView{Transfer: transfer}}))
	sess.Poll()
	view, moved := sess.FollowRoomTransfer(&seq)
	if !moved || view.Tag != "pvp-1" || seq != 3 || sess.Room() != "pvp-1" {
		t.Fatalf("transfer not followed: view=%+v moved=%v seq=%d room=%q", view, moved, seq, sess.Room())
	}
	if sess.HasSnapshot() || sess.RoomID() != 0 {
		t.Fatal("switching rooms must drop the old room's seat and snapshots")
	}
	_ = sess.Step(protocol.Input{})
	if j, ok := nextJoin(); !ok || j.Room != "pvp-1" || j.Name != "Kazuha" {
		t.Fatalf("switch must re-send Join for the new room, got %+v ok=%v", j, ok)
	}
	// The same transfer (same Seq) is followed only once.
	if _, again := sess.FollowRoomTransfer(&seq); again {
		t.Fatal("a transfer must be followed once per Seq")
	}
}

func TestSwitchRoomDropsOldRoomSnapshotsUntilWelcome(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Kazuha"})
	defer sess.Close()

	_ = sess.Step(protocol.Input{})
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 1, PeerID: 2, TickRate: 30}))
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 1, Tick: 900}))
	sess.Poll()
	if !sess.HasSnapshot() {
		t.Fatal("expected the first room's snapshot")
	}

	sess.SwitchRoom("room-7")
	if zt, moving := sess.Transferring(); !moving || zt.Kind != 0 {
		t.Fatalf("a room switch must report a client-side transfer, got %+v moving=%v", zt, moving)
	}
	// A snapshot the old room sent before the switch arrives late; its tick numbering belongs to the old room.
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 1, Tick: 901}))
	sess.Poll()
	if sess.HasSnapshot() {
		t.Fatal("a late snapshot of the old room must be dropped while switching rooms")
	}

	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30}))
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 7, Tick: 1}))
	sess.Poll()
	if _, moving := sess.Transferring(); moving {
		t.Fatal("the destination room's Welcome must end the switch")
	}
	if !sess.HasSnapshot() || sess.RoomID() != 7 {
		t.Fatalf("expected the new room's snapshot, has=%v room=%d", sess.HasSnapshot(), sess.RoomID())
	}
}
