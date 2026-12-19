//go:build !js

package server_test

import (
	"context"
	"flag"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// soakDuration overrides the churn phase of TestSoakChurnReturnsToBaseline, for example go test -run Soak -soak 30m ./pkg/server (see docs/architecture/server-runtime.md).
var soakDuration = flag.Duration("soak", 0, "churn duration of TestSoakChurnReturnsToBaseline (default 3m, the CI variant; the 30-minute soak is -soak 30m)")

const (
	soakDefault  = 3 * time.Minute
	soakWarmup   = 15 * time.Second
	soakSlots    = 12
	soakClockX   = 10 // the server clock runs this many times faster than wall time, so instance grace periods and seat holds expire during the soak
	soakHeapTol  = 0.10
	soakSettle   = 30 * time.Second
	soakStepRate = time.Second / sim.DefaultTickRate
)

// soakStats counts what the churning bots did, so the test can prove the soak exercised every path.
type soakStats struct {
	sessions, hubOnly, instanceRuns, returns, droppedInInstance, chats atomic.Int64

	failures     atomic.Int64
	firstFailure atomic.Value
}

func (s *soakStats) fail(format string, args ...any) {
	if s.failures.Add(1) == 1 {
		s.firstFailure.Store(fmt.Sprintf(format, args...))
	}
}

// A long run of players joining, leaving and moving between the hub and their own dungeon instances over real WebSockets must leave nothing behind: once everyone has left and the instance grace periods and seat holds have expired, the heap and goroutine count are back within 10% of a baseline taken after a warm-up churn, and the live rooms are back to the baseline hub.
func TestSoakChurnReturnsToBaseline(t *testing.T) {
	churn := *soakDuration
	if churn <= 0 {
		if testing.Short() {
			t.Skip("soak skipped in -short mode")
		}
		churn = soakDefault
	}

	clock := newTestClock()
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()
	saves := progression.NewSaveQueue(progression.NewMemoryStore())
	defer saves.Close()
	srv := server.New(ws, server.Config{
		TickRate:   sim.DefaultTickRate,
		Store:      saves,
		StartInHub: true,
		HostStep:   2 * time.Millisecond,
		Now:        clock.Now,
		Logf:       t.Logf,
	})
	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-srvDone
	}()
	url := fmt.Sprintf("ws://%s", ws.Addr())

	// A resident player keeps the hub shard alive for the whole run, so the baseline and the end state both hold exactly one populated hub.
	resident := dialSoak(t, url, "Resident", 0)
	residentStop := make(chan struct{})
	residentDone := make(chan struct{})
	go func() {
		defer close(residentDone)
		tick := time.NewTicker(soakStepRate)
		defer tick.Stop()
		for {
			select {
			case <-residentStop:
				return
			case <-tick.C:
				// The per-connection input limit refills from the server clock; moving it with the resident's real-time pace keeps the long-lived resident under the limit instead of starving it once its burst is spent.
				clock.Advance(soakStepRate)
				_ = resident.Step(protocol.Input{})
			}
		}
	}()
	defer func() {
		close(residentStop)
		<-residentDone
		resident.Close()
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !resident.HasSnapshot() {
		if time.Now().After(deadline) {
			t.Fatal("resident player never seated")
		}
		time.Sleep(10 * time.Millisecond)
	}

	var stats soakStats
	// The warm-up plays every slot through all of its characters twice, so the saved characters and per-character server state the churn keeps reusing already exist when the baseline is taken; growth after that is what the soak measures.
	runChurn(url, clock, soakWarmup, 2*soakCharacters, &stats)
	base := settleSoak(t, srv, clock, "baseline")

	runChurn(url, clock, churn, 0, &stats)
	end := settleSoak(t, srv, clock, "after soak")

	t.Logf("soak %v: %d sessions (%d hub-only, %d instance runs, %d returned to the hub, %d dropped inside an instance, %d chats)", churn, stats.sessions.Load(), stats.hubOnly.Load(), stats.instanceRuns.Load(), stats.returns.Load(), stats.droppedInInstance.Load(), stats.chats.Load())
	t.Logf("baseline: heap %.1f MiB, %d goroutines, rooms %+v", float64(base.heap)/(1<<20), base.goroutines, base.rooms)
	t.Logf("after:    heap %.1f MiB, %d goroutines, rooms %+v", float64(end.heap)/(1<<20), end.goroutines, end.rooms)

	if n := stats.failures.Load(); n > 0 {
		t.Fatalf("%d bot sessions failed; first: %v", n, stats.firstFailure.Load())
	}
	if stats.instanceRuns.Load() == 0 || stats.returns.Load() == 0 || stats.droppedInInstance.Load() == 0 || stats.hubOnly.Load() == 0 {
		t.Fatal("the soak did not exercise every join/leave/room-change path")
	}
	if alerts := srv.Ops.CheatAlerts(); len(alerts) != 0 {
		t.Fatalf("legitimate soak play raised %d anti-cheat alerts; first: %+v", len(alerts), alerts[0])
	}
	if srv.RoomPanics() != 0 {
		t.Fatalf("%d room panics during the soak", srv.RoomPanics())
	}
	if end.rooms != base.rooms {
		t.Fatalf("live rooms %+v after the soak, want the baseline %+v", end.rooms, base.rooms)
	}
	if limit := float64(base.heap) * (1 + soakHeapTol); float64(end.heap) > limit {
		t.Fatalf("heap grew from %d to %d bytes (more than %.0f%%)", base.heap, end.heap, soakHeapTol*100)
	}
	if limit := float64(base.goroutines) * (1 + soakHeapTol); float64(end.goroutines) > limit {
		t.Fatalf("goroutines grew from %d to %d (more than %.0f%%)", base.goroutines, end.goroutines, soakHeapTol*100)
	}
	if st := saves.Stats(); st.Failures > 0 || st.Pending > 0 {
		t.Fatalf("save queue after the soak: %+v", st)
	}
}

func dialSoak(t testing.TB, url, name string, class uint8) *client.Session {
	conn, err := netplay.DialWebSocket(url, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", name, err)
	}
	return client.NewSession(conn, 1, client.Options{Name: name, Class: class})
}

// runChurn runs soakSlots bots for d, each repeatedly joining the hub and then either leaving from the hub, chatting, running a dungeon instance and returning, or dropping its connection inside the instance; meanwhile the server clock runs soakClockX times faster than wall time. Each slot keeps going past d until it has played at least minCycles sessions.
func runChurn(url string, clock *testClock, d time.Duration, minCycles int, stats *soakStats) {
	stopAt := time.Now().Add(d)
	var wg sync.WaitGroup
	clockStop := make(chan struct{})
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-clockStop:
				return
			case <-tick.C:
				clock.Advance(soakClockX * 100 * time.Millisecond)
			}
		}
	}()
	for slot := range soakSlots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for cycle := 0; cycle < minCycles || time.Now().Before(stopAt); cycle++ {
				soakSession(url, slot, cycle, stats)
				time.Sleep(time.Duration(50+slot*20) * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	close(clockStop)
}

// soakCharacters is how many characters each bot slot rotates through. A slot finishes a session every couple of seconds, so with fewer characters one of them would open dungeon instances faster than the server's per-character room-creation limit (roomCreateBurst per minute) allows.
const soakCharacters = 7

// soakSession plays one connection of one bot slot; cycle picks its plan and which of the slot's characters it plays.
func soakSession(url string, slot, cycle int, stats *soakStats) {
	name := fmt.Sprintf("Soak%02d-%d", slot, cycle%soakCharacters)
	conn, err := netplay.DialWebSocket(url, nil)
	if err != nil {
		stats.fail("%s dial: %v", name, err)
		return
	}
	sess := client.NewSession(conn, 1, client.Options{Name: name, Class: uint8(slot % 3)})
	defer sess.Close()
	stats.sessions.Add(1)

	step := func(in protocol.Input, until func() bool, limit time.Duration) bool {
		deadline := time.Now().Add(limit)
		for time.Now().Before(deadline) {
			if err := sess.Step(in); err != nil {
				return false
			}
			if until != nil && until() {
				return true
			}
			time.Sleep(soakStepRate)
		}
		return until == nil
	}
	zone := func(z uint8) func() bool {
		return func() bool {
			snap, ok := sess.Snapshot()
			_, moving := sess.Transferring()
			return ok && !moving && snap.Zone == z && snap.RoomID == sess.RoomID()
		}
	}
	walk := protocol.Input{MoveX: 0.4, MoveZ: float32(slot%3) * 0.2}

	// A bot whose character still has an instance seat held from a dropped connection rejoins straight into that instance.
	if !step(protocol.Input{}, func() bool { return zone(protocol.ZoneHub)() || zone(protocol.ZoneDungeon)() }, 15*time.Second) {
		if rej, ok := sess.JoinRejected(); ok {
			stats.fail("%s rejected: %+v", name, rej)
		} else {
			stats.fail("%s never seated", name)
		}
		return
	}
	if zone(protocol.ZoneDungeon)() {
		step(walk, nil, time.Second)
		if err := sess.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub}); err == nil && step(protocol.Input{}, zone(protocol.ZoneHub), 15*time.Second) {
			stats.returns.Add(1)
		} else {
			stats.fail("%s did not return from its held instance: %s", name, soakState(sess))
		}
		return
	}

	switch cycle % 4 {
	case 0:
		step(walk, nil, 2*time.Second)
		stats.hubOnly.Add(1)
	case 1:
		_ = sess.SendChat(fmt.Sprintf("soak %d/%d", slot, cycle))
		step(walk, nil, time.Second)
		stats.chats.Add(1)
		stats.hubOnly.Add(1)
	case 2, 3:
		if err := sess.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil || !step(protocol.Input{}, zone(protocol.ZoneDungeon), 15*time.Second) {
			stats.fail("%s did not reach its instance: %s", name, soakState(sess))
			return
		}
		stats.instanceRuns.Add(1)
		fight := protocol.Input{TargetID: sim.BossEntityID, CastSlot: 1}
		step(fight, nil, 2*time.Second)
		if cycle%4 == 3 {
			// Drop the connection mid-run: the instance stays up for its grace period and the seat is held.
			stats.droppedInInstance.Add(1)
			return
		}
		if err := sess.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub}); err != nil || !step(protocol.Input{}, zone(protocol.ZoneHub), 15*time.Second) {
			stats.fail("%s did not return to the hub: %s", name, soakState(sess))
			return
		}
		stats.returns.Add(1)
		step(walk, nil, 500*time.Millisecond)
	}
}

// soakState describes where a session is, for failure messages.
func soakState(sess *client.Session) string {
	snap, ok := sess.Snapshot()
	tr, moving := sess.Transferring()
	prof, _ := sess.Profile()
	var players []string
	for _, p := range snap.Players {
		players = append(players, fmt.Sprintf("%s#%d", p.Name, p.PeerID))
	}
	return fmt.Sprintf("snapshot=%v zone=%d snapRoom=%d room=%d peer=%d moving=%v(%+v) notice=%q encounter=%d players=%v", ok, snap.Zone, snap.RoomID, sess.RoomID(), sess.PeerID(), moving, tr, prof.LastNotice, snap.EncounterState, players)
}

type soakSample struct {
	heap       uint64
	goroutines int
	rooms      server.RoomCounts
}

// settleSoak waits until every churn bot is gone and, with the server clock pushed past the instance grace period and seat hold, every instance has ended; then it collects garbage and samples the heap, goroutines and live rooms.
func settleSoak(t *testing.T, srv *server.Server, clock *testClock, label string) soakSample {
	t.Helper()
	deadline := time.Now().Add(soakSettle)
	for {
		// Well past the instance grace period, the seat hold and EmptyTimeout.
		clock.Advance(10 * time.Minute)
		rooms := srv.RoomCounts()
		// Ended instance rooms must also be closed (EmptyTimeout runs on the same clock), so nothing of theirs is left in the heap sample.
		if rooms.Instance == 0 && rooms.Hub == 1 && rooms.Standalone == 0 && len(srv.Rooms.List()) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: rooms never settled: %+v; %+v", label, rooms, srv.Rooms.List())
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Let closed connections' goroutines and the save queue wind down before sampling.
	time.Sleep(2 * time.Second)
	var ms runtime.MemStats
	for range 3 {
		runtime.GC()
	}
	debug.FreeOSMemory()
	runtime.ReadMemStats(&ms)
	return soakSample{heap: ms.HeapAlloc, goroutines: runtime.NumGoroutine(), rooms: srv.RoomCounts()}
}
