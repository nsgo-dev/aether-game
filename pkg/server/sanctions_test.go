package server_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestRoomCreationRateLimitSurvivesReconnect(t *testing.T) {
	locks := server.NewNameLocks()
	_, lb := startTestServer(t, server.Config{MaxRooms: 64, EmptyTimeout: time.Hour, NameLocks: locks})

	tr := lb.Dial()
	for i := range 6 {
		if _, rej := rawJoin(t, tr, lb.LocalID(), fmt.Sprintf("rc-%d", i), "换线者"); rej != nil {
			t.Fatalf("room %d rejected before the burst limit: %+v", i, *rej)
		}
	}
	lb.Disconnect(tr.LocalID())
	waitUntil(t, "name lock release after disconnect", func() bool { return !locks.Held("换线者") })

	// A fresh connection for the same character must not get a fresh room-creation budget.
	_, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "rc-6", "换线者")
	if rej == nil || rej.Code != protocol.JoinRejectRateLimited {
		t.Fatalf("reconnecting must not reset the room-creation limit, got %+v", rej)
	}
	// Other characters keep their own budget.
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "rc-7", "路过的人"); rej != nil {
		t.Fatalf("another character must not share the limit: %+v", *rej)
	}
}

func TestBanKicksOnlinePlayer(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	locks := server.NewNameLocks()
	srv, lb := startTestServer(t, server.Config{Ops: ops, NameLocks: locks})

	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "kick-room", Name: "捣乱者"})
	defer sess.Close()
	waitJoined(t, sess)
	peer := sess.PeerID()

	ops.BanPlayer("捣乱者", "恶意破坏", 60)
	waitUntil(t, "banned peer to be disconnected", func() bool {
		return !slices.Contains(srv.Host.Transport.Peers(), peer)
	})
	waitUntil(t, "banned player removed from the world", func() bool { return !locks.Held("捣乱者") })

	_, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "kick-room", "捣乱者")
	if rej == nil {
		t.Fatal("a banned player must not be able to rejoin")
	}
}

func TestServerHealthyTracksHostLoop(t *testing.T) {
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{TickRate: sim.DefaultTickRate, HostStep: 2 * time.Millisecond})
	if srv.Healthy(time.Now(), time.Second) {
		t.Fatal("a server that is not running must not be healthy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	waitUntil(t, "server to report healthy", func() bool { return srv.Healthy(time.Now(), time.Second) })
	if srv.Healthy(time.Now().Add(time.Hour), time.Second) {
		t.Fatal("a loop that has not drained for longer than maxStall must not be healthy")
	}
	cancel()
	<-done
	if srv.Healthy(time.Now(), time.Second) {
		t.Fatal("a stopped server must not be healthy")
	}
}
