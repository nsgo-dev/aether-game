package client_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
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

	welcome := protocol.EncodeWelcome(protocol.Welcome{RoomID: 10, PeerID: 2, TickRate: 30, ArenaRadius: 18})
	if err := srv.Send(2, netplay.ChannelReliableOrdered, welcome); err != nil {
		t.Fatalf("send welcome: %v", err)
	}
	if err := sess.Step(protocol.Input{MoveX: 1, AllyTarget: 3, CastSlot: 2}); err != nil {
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
	if in.Seq != 1 || in.MoveX != 1 || in.AllyTarget != 3 || in.CastSlot != 2 {
		t.Fatalf("unexpected input: %+v", in)
	}

	// Verify snapshot interpolation blends smoothly between consecutive ticks.
	snap1 := protocol.EncodeSnapshot(protocol.Snapshot{
		RoomID: 10,
		Tick:   1,
		Boss:   protocol.BossSnapshot{EntityID: 1, X: 0, Z: 0},
	})
	snap2 := protocol.EncodeSnapshot(protocol.Snapshot{
		RoomID: 10,
		Tick:   2,
		Boss:   protocol.BossSnapshot{EntityID: 1, X: 10, Z: 0},
	})
	_ = srv.Send(2, netplay.ChannelUnreliable, snap1)
	sess.Poll()
	time.Sleep(15 * time.Millisecond)
	_ = srv.Send(2, netplay.ChannelUnreliable, snap2)
	sess.Poll()

	// Entities are drawn client.InterpolationDelay behind the estimated server time: about 85 ms from now the render time is between the two ticks.
	interp, ok := sess.InterpolatedSnapshot(time.Now().Add(85 * time.Millisecond))
	if !ok {
		t.Fatal("expected interpolated snapshot")
	}
	if interp.Boss.X <= 0 || interp.Boss.X > 10 {
		t.Fatalf("unexpected interpolated boss X: %v", interp.Boss.X)
	}
}

func BenchmarkSessionInterpolatedSnapshotInto(b *testing.B) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Room: "bench", Name: "Hero", Class: 0})
	defer sess.Close()

	players1 := make([]protocol.PlayerSnapshot, 8)
	players2 := make([]protocol.PlayerSnapshot, 8)
	for i := range 8 {
		players1[i] = protocol.PlayerSnapshot{PeerID: netplay.PeerID(i + 1), Name: "Hero", X: float32(i), Z: 2}
		players2[i] = protocol.PlayerSnapshot{PeerID: netplay.PeerID(i + 1), Name: "Hero", X: float32(i) + 1.5, Z: 3}
	}
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 1, Tick: 1, Players: players1}))
	sess.Poll()
	_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(protocol.Snapshot{RoomID: 1, Tick: 2, Players: players2}))
	sess.Poll()

	var dst protocol.Snapshot
	now := time.Now().Add(10 * time.Millisecond)
	sess.InterpolatedSnapshotInto(&dst, now)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !sess.InterpolatedSnapshotInto(&dst, now) {
			b.Fatal("expected snapshot")
		}
	}
}

func TestProfileNoticesSurviveCoalescedUpdates(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	server := hub.AddPeer(1)
	s := client.NewSession(hub.AddPeer(2), 1, client.Options{})
	defer s.Close()
	for _, notice := range []string{"gather refused", "gather refused", "teleported", ""} {
		if err := server.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeProfile(protocol.ProfileUpdate{LastNotice: notice})); err != nil {
			t.Fatal(err)
		}
	}
	s.Poll()
	if p, ok := s.Profile(); !ok || p.LastNotice != "" {
		t.Fatal("latest profile must match the last packet")
	}
	got := s.DrainNotices()
	if len(got) != 3 || got[0] != "gather refused" || got[1] != got[0] || got[2] != "teleported" {
		t.Fatalf("notices lost or reordered: %q", got)
	}
	if dup := s.DrainNotices(); len(dup) > 0 {
		t.Fatalf("replayed notices: %q", dup)
	}
}
