package server_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func startTestServer(t *testing.T, cfg server.Config) (*server.Server, *server.LoopbackTransport) {
	t.Helper()
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	if cfg.TickRate == 0 {
		cfg.TickRate = sim.DefaultTickRate
	}
	if cfg.RoomCapacity == 0 {
		cfg.RoomCapacity = 5
	}
	cfg.HostStep = 2 * time.Millisecond
	cfg.StartInHub = true
	srv := server.New(lb, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return srv, lb
}

// rawJoin sends a Join for room on tr and waits for either a Welcome or a JoinReject.
func rawJoin(t *testing.T, tr netplay.Transport, serverPeer netplay.PeerID, room, name string) (protocol.Welcome, *protocol.JoinReject) {
	t.Helper()
	if err := tr.Send(serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeJoin(protocol.Join{Room: room, Name: name})); err != nil {
		t.Fatalf("send join: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pkt, ok := tr.Recv()
		if !ok {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if len(pkt.Payload) == 0 {
			continue
		}
		switch pkt.Payload[0] {
		case protocol.MsgWelcome:
			w, err := protocol.DecodeWelcome(pkt.Payload)
			if err != nil {
				t.Fatalf("DecodeWelcome: %v", err)
			}
			return w, nil
		case protocol.MsgJoinReject:
			rej, err := protocol.DecodeJoinReject(pkt.Payload)
			if err != nil {
				t.Fatalf("DecodeJoinReject: %v", err)
			}
			return protocol.Welcome{}, &rej
		}
	}
	t.Fatalf("timed out waiting for join reply to room %q", room)
	return protocol.Welcome{}, nil
}

func roomByTag(srv *server.Server, tag string) (gameserver.RoomInfo, bool) {
	for _, info := range srv.Rooms.List() {
		if info.Label["tag"] == tag && info.State != gameserver.RoomEnded {
			return info, true
		}
	}
	return gameserver.RoomInfo{}, false
}

func TestServerMaxRoomsCountsOnlyLiveRoomsWithHardTotalCap(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{MaxRooms: 1, EmptyTimeout: time.Hour})

	join := func(room, name string) netplay.PeerID {
		tr := lb.Dial()
		if _, rej := rawJoin(t, tr, lb.LocalID(), room, name); rej != nil {
			t.Fatalf("join %s rejected: %+v", room, *rej)
		}
		return tr.LocalID()
	}
	leave := func(peer netplay.PeerID, room string) {
		lb.Disconnect(peer)
		waitUntil(t, "room "+room+" to empty", func() bool {
			info, ok := roomByTag(srv, room)
			return ok && info.Members == 0
		})
	}

	// An empty room lingering for EmptyTimeout is not live, so a new room is still allowed.
	leave(join("live-a", "甲"), "live-a")
	leave(join("live-b", "乙"), "live-b")

	// Two lingering empty rooms hit the hard total cap of 2×MaxRooms.
	_, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "live-c", "丙")
	if rej == nil {
		t.Fatal("expected rejection once total rooms reach 2×MaxRooms")
	}
	if rej.Code != protocol.JoinRejectServerFull || !strings.Contains(rej.Reason, "limit") {
		t.Fatalf("reject = %+v, want ServerFull with limit reason", *rej)
	}
}

func TestServerRoomCapCheckedBeforeLeavingCurrentRoom(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{MaxRooms: 2, EmptyTimeout: time.Hour})

	mover := lb.Dial()
	moverWelcome, rej := rawJoin(t, mover, lb.LocalID(), "home", "旅人")
	if rej != nil {
		t.Fatalf("join home rejected: %+v", *rej)
	}
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "home", "同伴"); rej != nil {
		t.Fatalf("companion join rejected: %+v", *rej)
	}
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "other", "路人"); rej != nil {
		t.Fatalf("other join rejected: %+v", *rej)
	}

	// Switching to a third room would exceed MaxRooms=2 live rooms; the mover must stay seated in "home".
	_, rej = rawJoin(t, mover, lb.LocalID(), "third", "旅人")
	if rej == nil || rej.Code != protocol.JoinRejectServerFull {
		t.Fatalf("expected ServerFull reject, got %+v", rej)
	}
	home, ok := roomByTag(srv, "home")
	if !ok || home.ID != moverWelcome.RoomID || home.Members != 2 {
		t.Fatalf("mover must remain seated in its room after a rejected switch: %+v ok=%v", home, ok)
	}
	if _, exists := roomByTag(srv, "third"); exists {
		t.Fatal("rejected switch must not create the target room")
	}
}

func TestServerPerPeerRoomCreationRateLimit(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{MaxRooms: 64, EmptyTimeout: time.Hour})

	tr := lb.Dial()
	for i := range 6 {
		if _, rej := rawJoin(t, tr, lb.LocalID(), fmt.Sprintf("rl-%d", i), "刷房者"); rej != nil {
			t.Fatalf("room %d rejected before the burst limit: %+v", i, *rej)
		}
	}
	_, rej := rawJoin(t, tr, lb.LocalID(), "rl-6", "刷房者")
	if rej == nil || rej.Code != protocol.JoinRejectRateLimited {
		t.Fatalf("7th room creation within a minute must be rate limited, got %+v", rej)
	}
	if info, ok := roomByTag(srv, "rl-5"); !ok || info.Members != 1 {
		t.Fatalf("rate-limited peer must stay in its last room: %+v ok=%v", info, ok)
	}
	// Joining an existing room is not a creation and stays allowed.
	if _, rej := rawJoin(t, tr, lb.LocalID(), "rl-0", "刷房者"); rej != nil {
		t.Fatalf("joining an existing room must not be rate limited: %+v", *rej)
	}
}

func TestServerNameOnlineRejectCarriesCode(t *testing.T) {
	_, lb := startTestServer(t, server.Config{})
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "dup", "双开"); rej != nil {
		t.Fatalf("first login rejected: %+v", *rej)
	}
	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "dup", Name: "双开"})
	defer sess.Close()
	waitUntil(t, "name-online reject", func() bool {
		_ = sess.Step(protocol.Input{})
		rej, ok := sess.JoinRejected()
		return ok && rej.Code == protocol.JoinRejectNameOnline
	})
	if sess.RoomID() != 0 {
		t.Fatal("duplicate login must not receive a Welcome")
	}
	legacy := false
	waitUntil(t, "legacy chat reject line", func() bool {
		sess.Poll()
		for _, msg := range sess.ChatLog() {
			legacy = legacy || (msg.System && strings.Contains(msg.Text, "已在线"))
		}
		return legacy
	})
}

type corruptBagStore struct{ saves int }

func (c *corruptBagStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	return progression.ProfileSnapshot{
		Version: progression.SnapshotVersion,
		Name:    name,
		Level:   5,
		// Unknown item IDs are dropped by the migration-aware restore, so use structural corruption (a slot listed twice) that Restore still rejects.
		Bag: inventory.ContainerState{Slots: []inventory.SlotState{{Slot: 0, Item: "health-potion", Count: 1}, {Slot: 0, Item: "health-potion", Count: 1}}},
	}, true, nil
}
func (c *corruptBagStore) Save(progression.ProfileSnapshot) error {
	c.saves++
	return nil
}
func (c *corruptBagStore) List() ([]progression.ProfileSnapshot, error) { return nil, nil }
func (c *corruptBagStore) Delete(string) error                          { return nil }

func TestServerRejectsRestoreFailureBeforeWelcome(t *testing.T) {
	st := &corruptBagStore{}
	srv, lb := startTestServer(t, server.Config{Store: st})
	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "corrupt", Name: "坏档"})
	defer sess.Close()
	waitUntil(t, "restore-failure reject", func() bool {
		_ = sess.Step(protocol.Input{})
		if sess.RoomID() != 0 {
			t.Fatal("a profile that fails Restore must be rejected before Welcome")
		}
		_, ok := sess.JoinRejected()
		return ok
	})
	// The save is loaded by the room's world after the peer joins the room (off the routing loop), so the room exists; the rejected peer must have been removed from it again.
	waitUntil(t, "rejected peer leaves the room", func() bool {
		info, exists := roomByTag(srv, "corrupt")
		return !exists || info.Members == 0
	})
	if st.saves != 0 {
		t.Fatalf("Store.Save must not be called for a rejected corrupt profile, got %d", st.saves)
	}
}
