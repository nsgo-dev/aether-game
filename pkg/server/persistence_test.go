package server_test

import (
	"bytes"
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

// slowLoadStore blocks Load of one character until release is closed and counts Loads per character.
type slowLoadStore struct {
	*progression.MemoryStore
	slow    string
	release chan struct{}
	mu      sync.Mutex
	loads   map[string]int
}

func (s *slowLoadStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	s.loads[key]++
	s.mu.Unlock()
	if key == s.slow {
		<-s.release
	}
	return s.MemoryStore.Load(name)
}

func (s *slowLoadStore) loadCount(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loads[progression.CanonicalName(name)]
}

func TestSlowSaveLoadDoesNotBlockOtherJoinsAndLoadsOnce(t *testing.T) {
	st := &slowLoadStore{MemoryStore: progression.NewMemoryStore(), slow: "slowpoke", release: make(chan struct{}), loads: make(map[string]int)}
	_, lb := startTestServer(t, server.Config{Store: st})
	released := false
	defer func() {
		if !released {
			close(st.release)
		}
	}()

	slow := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "slow-room", Name: "Slowpoke"})
	defer slow.Close()
	waitUntil(t, "slow load started", func() bool {
		_ = slow.Step(protocol.Input{})
		return st.loadCount("Slowpoke") == 1
	})

	// The routing loop and other rooms keep running while that load is stuck in the store.
	fast := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "fast-room", Name: "Swift"})
	defer fast.Close()
	waitJoined(t, fast)
	_ = slow.Step(protocol.Input{})
	if slow.RoomID() != 0 {
		t.Fatal("the slow player must not be welcomed before its save has loaded")
	}

	close(st.release)
	released = true
	waitJoined(t, slow)
	if n := st.loadCount("Slowpoke"); n != 1 {
		t.Fatalf("a join must read the save exactly once, got %d loads", n)
	}
	if n := st.loadCount("Swift"); n != 1 {
		t.Fatalf("a join must read the save exactly once, got %d loads", n)
	}
}

func TestServerStopFlushesQueuedSaves(t *testing.T) {
	store := progression.NewMemoryStore()
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
		Store:        store,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()

	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "flush-room", Name: "Keeper"})
	waitJoined(t, sess)

	// Stop while the player is still connected: the room's OnStop removes the player and flushes the queued save before Run returns.
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	_ = sess.Close()
	if _, ok, err := store.Load("Keeper"); err != nil || !ok {
		t.Fatalf("profile must be saved when the server stops: ok=%v err=%v", ok, err)
	}
	if st := srv.SaveQueue().Stats(); st.Pending != 0 || st.InFlight != 0 {
		t.Fatalf("save queue not drained on stop: %s", st)
	}
}

func TestSaveQueueCollectorExportsDepthAndFailures(t *testing.T) {
	q := progression.NewSaveQueue(progression.NewMemoryStore())
	q.Enqueue(progression.ProfileSnapshot{Name: "Metric"})
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	var buf bytes.Buffer
	server.SaveQueueCollector(q)(&buf)
	out := buf.String()
	for _, want := range []string{
		"aether_save_queue_pending 0",
		"aether_save_queue_inflight 0",
		"aether_save_queue_failing 0",
		"aether_save_writes_total 1",
		"aether_save_write_failures_total 0",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("collector output missing %q:\n%s", want, out)
		}
	}
}
