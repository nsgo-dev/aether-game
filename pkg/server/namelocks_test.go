package server_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func startLockServer(t *testing.T, cfg server.Config) *server.LoopbackTransport {
	t.Helper()
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	if cfg.RoomCapacity == 0 {
		cfg.RoomCapacity = 5
	}
	cfg.TickRate = sim.DefaultTickRate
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
	return lb
}

func waitJoined(t *testing.T, sess *client.Session) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = sess.Step(protocol.Input{})
		if sess.RoomID() != 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("session failed to join a room")
}

func waitSystemChat(t *testing.T, sess *client.Session, substr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = sess.Step(protocol.Input{})
		for _, msg := range sess.ChatLog() {
			if msg.System && strings.Contains(msg.Text, substr) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for system notice containing %q", substr)
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestNameLocksSharedAcrossServers(t *testing.T) {
	locks := server.NewNameLocks()
	ws := startLockServer(t, server.Config{NameLocks: locks})
	udp := startLockServer(t, server.Config{NameLocks: locks})

	// Both loopbacks hand out the same PeerIDs, so this also proves lock ownership is scoped per server.
	a := client.NewSession(ws.Dial(), ws.LocalID(), client.Options{Room: "r", Name: "Alice"})
	defer a.Close()
	waitJoined(t, a)
	if !locks.Held("  ALICE ") {
		t.Fatal("expected canonical lock for Alice")
	}

	b := client.NewSession(udp.Dial(), udp.LocalID(), client.Options{Room: "r", Name: "alice"})
	defer b.Close()
	waitSystemChat(t, b, "重复登录")
	if b.RoomID() != 0 {
		t.Fatal("same canonical name must not log in on a second server sharing NameLocks")
	}
}

func TestSeatedPeerCannotChangeNameViaJoin(t *testing.T) {
	locks := server.NewNameLocks()
	lb := startLockServer(t, server.Config{NameLocks: locks})

	tr := lb.Dial()
	sess := client.NewSession(tr, lb.LocalID(), client.Options{Room: "rename", Name: "甲"})
	defer sess.Close()
	waitJoined(t, sess)

	rename := protocol.EncodeJoin(protocol.Join{Room: "rename", Name: "乙"})
	if err := tr.Send(lb.LocalID(), netplay.ChannelReliableOrdered, rename); err != nil {
		t.Fatalf("send rename join: %v", err)
	}
	waitSystemChat(t, sess, "切换角色请重新连接")
	if !locks.Held("甲") {
		t.Fatal("original name lock must stay held while the peer remains seated")
	}
	if locks.Held("乙") {
		t.Fatal("rejected rename must not lock the new name")
	}

	dup := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "rename", Name: "甲"})
	defer dup.Close()
	waitSystemChat(t, dup, "重复登录")

	other := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "rename", Name: "乙"})
	defer other.Close()
	waitJoined(t, other)
}

// lockObservingStore records, for every Save, whether the character's name lock was still held at that moment.
// lockObservingStore records the order of Save and Load calls that reach the underlying store, and whether the character's name lock was held at the time.
type lockObservingStore struct {
	*progression.MemoryStore
	locks *server.NameLocks
	mu    sync.Mutex
	ops   []string // "save" or "load"
	saves []bool
}

func (s *lockObservingStore) Save(snap progression.ProfileSnapshot) error {
	held := s.locks.Held(snap.Name)
	s.mu.Lock()
	s.saves = append(s.saves, held)
	s.ops = append(s.ops, "save")
	s.mu.Unlock()
	return s.MemoryStore.Save(snap)
}

func (s *lockObservingStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	s.mu.Lock()
	s.ops = append(s.ops, "load")
	s.mu.Unlock()
	return s.MemoryStore.Load(name)
}

func (s *lockObservingStore) snapshot() []bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]bool(nil), s.saves...)
}

func (s *lockObservingStore) opLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ops...)
}

// The final save is queued, not written, when the world removes the player, so the name lock is released without waiting on the store. The save queue writes a character's queued snapshot before any Load of it, so a fast reconnect still loads the final save.
func TestDisconnectFinalSaveIsWrittenBeforeReconnectLoads(t *testing.T) {
	locks := server.NewNameLocks()
	st := &lockObservingStore{MemoryStore: progression.NewMemoryStore(), locks: locks}
	lb := startLockServer(t, server.Config{NameLocks: locks, Store: st})

	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "persist", Name: "Bob"})
	waitJoined(t, sess)

	w, _ := sess.Welcome()
	before := len(st.opLog())
	_ = sess.Close()
	lb.Disconnect(w.PeerID)
	waitUntil(t, "name lock release", func() bool { return !locks.Held("Bob") })

	again := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "persist", Name: "bob"})
	defer again.Close()
	waitJoined(t, again)

	ops := st.opLog()[before:]
	firstLoad := -1
	for i, op := range ops {
		if op == "load" {
			firstLoad = i
			break
		}
	}
	if firstLoad < 0 {
		t.Fatalf("reconnect did not load the save: ops=%v", ops)
	}
	saved := false
	for _, op := range ops[:firstLoad] {
		saved = saved || op == "save"
	}
	if !saved {
		t.Fatalf("the final save must reach the store before the reconnect loads it, ops=%v", ops)
	}
}

func TestFailedRoomSwitchDoesNotLeakNameLock(t *testing.T) {
	locks := server.NewNameLocks()
	lb := startLockServer(t, server.Config{NameLocks: locks, MaxRooms: 1})

	// A second player keeps room "a" live, so a switch to a new room "b" would exceed MaxRooms=1.
	keeper := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "a", Name: "丁"})
	defer keeper.Close()
	waitJoined(t, keeper)

	tr := lb.Dial()
	sess := client.NewSession(tr, lb.LocalID(), client.Options{Room: "a", Name: "丙"})
	waitJoined(t, sess)
	// Capture the peer ID now: before its first snapshot the session clears Welcome when a reject arrives.
	w, _ := sess.Welcome()

	// The room cap is checked before leaving "a", so the rejected switch keeps the peer seated and its name lock held.
	sw := protocol.EncodeJoin(protocol.Join{Room: "b", Name: "丙"})
	if err := tr.Send(lb.LocalID(), netplay.ChannelReliableOrdered, sw); err != nil {
		t.Fatalf("send switch join: %v", err)
	}
	waitSystemChat(t, sess, "limit")
	if !locks.Held("丙") {
		t.Fatal("a rejected room switch must keep the still-seated peer's name lock")
	}

	// Once the peer disconnects and its world removes it, the lock must not leak.
	_ = sess.Close()
	lb.Disconnect(w.PeerID)
	waitUntil(t, "lock release after the world removed the player", func() bool { return !locks.Held("丙") })

	again := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "a", Name: "丙"})
	defer again.Close()
	waitJoined(t, again)
}
