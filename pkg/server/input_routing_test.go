package server

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func seatedSender(t testing.TB, guard *gameserver.Guard) (*Server, *gameserver.Room, netplay.PeerID, func([]byte)) {
	t.Helper()
	lb := NewLoopbackTransport(netplay.LoopbackConfig{})
	t.Cleanup(func() { _ = lb.Close() })
	tr := lb.Dial()
	peer := tr.LocalID()
	s := New(lb, Config{Guard: guard})
	room, err := s.Rooms.Create(2, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rooms.Join(room.ID(), peer); err != nil {
		t.Fatal(err)
	}
	if err := room.Start(); err != nil {
		t.Fatal(err)
	}
	s.markSeated(peer, room.ID())
	return s, room, peer, func(raw []byte) {
		t.Helper()
		if err := tr.Send(lb.LocalID(), netplay.ChannelUnreliable, raw); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSeatedInputOrderAndAccounting(t *testing.T) {
	s, room, peer, send := seatedSender(t, nil)
	move := protocol.EncodeInput(protocol.Input{Seq: 1, MoveX: 1})
	stop := protocol.EncodeInput(protocol.Input{Seq: 2})
	ack := protocol.EncodeSnapshotAck(8)
	command := protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdEnterDungeon})
	send(move)
	send([]byte{protocol.MsgInput})
	send(ack)
	send(command)
	send(stop)
	// The host must see the command before the stop can reach the room.
	if pkt, ok := s.Host.Transport.Recv(); !ok || !bytes.Equal(pkt.Payload, command) {
		t.Fatalf("expected command at the host boundary, got %+v", pkt)
	}
	for _, want := range [][]byte{move, ack} {
		if pkt, ok := room.Recv(peer); !ok || !bytes.Equal(pkt.Payload, want) {
			t.Fatalf("packet out of order or lost: %+v", pkt)
		}
	}
	if _, ok := room.Recv(peer); ok {
		t.Fatal("unexpected extra packet before command")
	}
	if _, ok := s.Host.Transport.Recv(); ok {
		t.Fatal("stop routed twice")
	}
	if pkt, ok := room.Recv(peer); !ok || !bytes.Equal(pkt.Payload, stop) {
		t.Fatal("missing stop after command")
	}
	if got := s.Host.Guard.Stats(peer).Packets; got != 4 {
		t.Fatalf("guard saw %d packets, want 4 including malformed input", got)
	}
	if got := s.bytesIn.Load(); got != uint64(len(move)+1+len(ack)+len(stop)) {
		t.Fatalf("input accounting: %d bytes", got)
	}
}

func TestSeatedInputDuringRoomChange(t *testing.T) {
	s, old, peer, send := seatedSender(t, nil)
	next, err := s.Rooms.Create(2, false)
	if err != nil {
		t.Fatal(err)
	}
	s.Rooms.Leave(old.ID(), peer)
	if _, err := s.Rooms.Join(next.ID(), peer); err != nil {
		t.Fatal(err)
	}
	raw := protocol.EncodeInput(protocol.Input{Seq: 7})
	send(raw)
	if pkt, ok := s.Host.Transport.Recv(); !ok || !bytes.Equal(pkt.Payload, raw) || s.Host.Guard.Stats(peer).Packets != 0 {
		t.Fatal("stale seat must fall back to normal host routing before accounting")
	}
	s.markSeated(peer, next.ID())
	send(raw)
	if _, ok := s.Host.Transport.Recv(); ok {
		t.Fatal("new seat not used")
	}
	if _, ok := next.Recv(peer); !ok {
		t.Fatal("input did not reach the new room")
	}
}

func TestSeatedInputGuard(t *testing.T) {
	for _, policy := range []gameserver.LimitPolicy{gameserver.LimitThrottle, gameserver.LimitDisconnect} {
		guard := &gameserver.Guard{Limits: gameserver.Limits{MaxMessageSize: 2}, Policy: policy}
		s, room, peer, send := seatedSender(t, guard)
		send(protocol.EncodeInput(protocol.Input{Seq: 1}))
		if _, ok := s.Host.Transport.Recv(); ok {
			t.Fatal("rejected packet returned to host")
		}
		if _, ok := room.Recv(peer); ok || s.bytesIn.Load() != 0 || guard.Totals().Dropped != 1 {
			t.Fatal("rejected packet reached routing or guard accounting changed")
		}
		keep := policy == gameserver.LimitThrottle
		if slices.Contains(s.Host.Transport.Peers(), peer) != keep || roomHasMember(room, peer) != keep {
			t.Fatalf("incorrect membership for policy %v", policy)
		}
	}
}

func BenchmarkSeatedPacket(b *testing.B) {
	for _, rooms := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("%d-rooms", rooms), func(b *testing.B) {
			s, room, peer, _ := seatedSender(b, &gameserver.Guard{})
			for i := 1; i < rooms; i++ {
				other, err := s.Rooms.Create(1, false)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := s.Rooms.Join(other.ID(), peer+netplay.PeerID(i)); err != nil {
					b.Fatal(err)
				}
			}
			pkt := netplay.Packet{From: peer, Channel: netplay.ChannelUnreliable, Payload: protocol.EncodeSnapshotAck(3)}
			b.ReportAllocs()
			for b.Loop() {
				if !s.routeSeatedInput(pkt) {
					b.Fatal("unexpected fallback")
				}
				if _, ok := room.Recv(peer); !ok {
					b.Fatal("missing receipt")
				}
			}
		})
	}
}
