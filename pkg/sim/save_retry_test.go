package sim_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// flushIntervalTicks is one save flush interval (5 s of ticks at the default rate).
const flushIntervalTicks = sim.DefaultTickRate * 5

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestFailedSaveIsRetriedWithBackoffWithoutAntiCheatAlerts(t *testing.T) {
	st := &faultInjectStore{saveErr: errors.New("disk full")}
	hub := sim.NewLiveOpsHub()
	w, err := sim.NewWorld(120, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetLiveOpsHub(hub)
	w.SetStartInHub(true)
	queue := progression.NewSaveQueueWithBackoff(st, 20*time.Millisecond, 80*time.Millisecond)
	clock := newFakeSaveClock()
	queue.SetClock(clock)
	w.SetStore(queue)
	peer := netplay.PeerID(30)
	if err := w.AddPlayer(peer, "重试玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.FlushSaves(); err == nil {
		t.Fatal("FlushSaves must report the failed write")
	}
	if w.PendingSaveRetries() != 1 {
		t.Fatalf("PendingSaveRetries = %d after failed save, want 1", w.PendingSaveRetries())
	}
	ups := w.DrainProfileUpdates()
	if up, ok := ups[peer]; !ok || !strings.Contains(protocol.RenderNotice(up.LastNotice), "存档写入失败") {
		t.Fatalf("expected save-failure notice, got %+v", ups[peer].LastNotice)
	}
	if _, _, _, alerts := hub.Snapshot(); len(alerts) != 0 {
		t.Fatalf("store outage must not be pushed into the anti-cheat alert ring, got %v", alerts)
	}

	// The queue retries on its own with exponential backoff (20, 40, 80, 80 ms ... of queue clock time), not on every tick or command.
	// Checked before the World ticks: a tick may start a leaderboard refresh, whose store List flushes the queue regardless of backoff.
	// FlushSaves wakes the background writer as it queues the join save, so one or two attempts may already have failed, depending on whether the writer or the flush got to the save first; the schedule continues from however many there were.
	waitFor(t, "writer idle", func() bool { return queue.Stats().InFlight == 0 })
	failed := int(queue.Stats().Failures)
	if failed < 1 || failed > 2 {
		t.Fatalf("%d failed attempts after FlushSaves, want 1 or 2", failed)
	}
	backoff := func(attempts int) time.Duration {
		d := 20 * time.Millisecond
		for i := 1; i < attempts && d < 80*time.Millisecond; i++ {
			d *= 2
		}
		return min(d, 80*time.Millisecond)
	}
	callsBefore := st.calls()
	for i := range 4 {
		wait := backoff(failed + i)
		waitFor(t, "retry timer armed", func() bool { return clock.armedFor(wait) })
		clock.advance(wait - time.Millisecond)
		if got := st.calls() - callsBefore; got != i {
			t.Fatalf("retry %d ran before its %v backoff: %d Save calls", i+1, wait, got)
		}
		clock.advance(time.Millisecond)
		waitFor(t, "backed-off retry", func() bool { return st.calls()-callsBefore == i+1 })
	}
	for range flushIntervalTicks {
		w.Step()
	}
	if ups := w.DrainProfileUpdates(); strings.Contains(protocol.RenderNotice(ups[peer].LastNotice), "存档写入失败") {
		t.Fatal("save-failure notice must be sent once per outage, not on every retry")
	}

	// Once the store recovers the queue's next retry persists the profile, and the next flush interval clears the flag.
	st.setSaveErr(nil)
	// The leaderboard refresh of the steps above may still be flushing: its write can fail just before the recovery and schedule the next retry after the clock moved, so the clock moves on for every retry armed until one succeeds.
	waitFor(t, "retry after recovery", func() bool {
		if clock.armedFor(80 * time.Millisecond) {
			clock.advance(80 * time.Millisecond)
		}
		failing, _ := queue.Failing("重试玩家")
		return !failing
	})
	for range flushIntervalTicks {
		w.Step()
	}
	if w.PendingSaveRetries() != 0 {
		t.Fatalf("PendingSaveRetries = %d after store recovered, want 0", w.PendingSaveRetries())
	}
	if snap, ok := st.saved(); !ok || snap.Name != "重试玩家" {
		t.Fatalf("profile not persisted after recovery: has=%v name=%q", ok, snap.Name)
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves after recovery: %v", err)
	}
	callsAfterRecovery := st.calls()
	for range flushIntervalTicks * 2 {
		w.Step()
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	if extra := st.calls() - callsAfterRecovery; extra > 2 {
		t.Fatalf("healthy profiles must not be re-saved without changes, got %d extra calls", extra)
	}
}

func TestCommandFloodCoalescesIntoOneWritePerFlushInterval(t *testing.T) {
	st := &faultInjectStore{}
	w, err := sim.NewWorld(122, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetStore(st)
	peer := netplay.PeerID(32)
	if err := w.AddPlayer(peer, "刷屏玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	before := st.calls()

	// 400 commands in one second used to mean 400 synchronous full-profile writes on the room goroutine.
	for range 400 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdSortBag})
	}
	if got := st.calls() - before; got != 0 {
		t.Fatalf("commands must only mark the profile dirty, got %d synchronous writes", got)
	}
	for range flushIntervalTicks {
		w.Step()
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	// One write for the flood; the final FlushSaves may add one more if the last tick itself changed the profile.
	if got := st.calls() - before; got < 1 || got > 2 {
		t.Fatalf("400 commands within one flush interval must coalesce into a single write, got %d", got)
	}
}

func TestValueMovingCommandIsWrittenOnNextTick(t *testing.T) {
	st := &faultInjectStore{}
	w, err := sim.NewWorld(125, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	queue := progression.NewSaveQueue(st)
	w.SetStore(queue)
	peer := netplay.PeerID(33)
	if err := w.AddPlayer(peer, "拍卖玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	before := st.calls()
	// Economy actions (auction, mail, crystals) skip the 5 s flush interval; a burst within one tick still costs one write.
	for range 50 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActRefreshAH})
	}
	if got := st.calls() - before; got != 0 {
		t.Fatalf("commands must not write synchronously, got %d writes", got)
	}
	w.Step()
	// Everything this tick queued is enqueued by the time Step returns, so once the queue is idle the write count is final.
	waitFor(t, "economy save written after one tick", func() bool {
		s := queue.Stats()
		return s.Pending == 0 && s.InFlight == 0 && st.calls()-before >= 1
	})
	if got := st.calls() - before; got != 1 {
		t.Fatalf("a burst of economy commands in one tick must coalesce into 1 write, got %d", got)
	}
}

func TestRemovePlayerQueuesFinalSaveAndFlushWritesIt(t *testing.T) {
	st := &faultInjectStore{}
	w, err := sim.NewWorld(121, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStore(st)
	peer := netplay.PeerID(31)
	if err := w.AddPlayer(peer, "下线玩家", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	before := st.calls()
	w.RemovePlayer(peer)
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves after RemovePlayer: %v", err)
	}
	if got := st.calls() - before; got != 1 {
		t.Fatalf("RemovePlayer Save calls = %d, want 1", got)
	}
	if snap, _ := st.saved(); snap.Name != "下线玩家" {
		t.Fatalf("RemovePlayer persisted %q, want 下线玩家", snap.Name)
	}

	// A failed final save is still counted and stays queued for retry rather than being silently dropped.
	if err := w.AddPlayer(peer, "下线玩家", 1); err != nil {
		t.Fatalf("re-AddPlayer: %v", err)
	}
	st.setSaveErr(errors.New("connection reset"))
	errs := w.SaveErrorCount()
	w.RemovePlayer(peer)
	if err := w.FlushSaves(); err == nil {
		t.Fatal("FlushSaves must report the failed final write")
	}
	if w.SaveErrorCount() <= errs || w.LastSaveError() == nil {
		t.Fatalf("failed RemovePlayer save not recorded: count=%d before=%d", w.SaveErrorCount(), errs)
	}
	if w.PlayerCount() != 0 {
		t.Fatalf("player still seated after RemovePlayer, count=%d", w.PlayerCount())
	}
	st.setSaveErr(nil)
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("departed player's queued save must be retried by FlushSaves: %v", err)
	}
}

func TestAsyncProfileLoadSeatsLoadedSaveAndRejectsCorruptOne(t *testing.T) {
	store := progression.NewMemoryStore()
	w, err := sim.NewWorld(123, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetStore(store)
	if err := w.AddPlayer(1, "异步玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.RemovePlayer(1)
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	snap, ok, err := store.Load("异步玩家")
	if err != nil || !ok {
		t.Fatalf("seed save: ok=%v err=%v", ok, err)
	}
	snap.Gold = 4321
	if err := store.Save(snap); err != nil {
		t.Fatalf("seed save: %v", err)
	}

	// The load function runs on another goroutine; only Begin and AddLoadedPlayer touch the World.
	load := w.BeginProfileLoad("异步玩家", 0)
	done := make(chan *sim.ProfileLoad, 1)
	go func() { done <- load() }()
	l := <-done
	if err := w.AddLoadedPlayer(2, l, protocol.GenderFemale, protocol.DefaultAppearance(0)); err != nil {
		t.Fatalf("AddLoadedPlayer: %v", err)
	}
	if got := w.DrainProfileUpdates()[2].Gold; got != 4321 {
		t.Fatalf("seated profile gold = %d, want the saved 4321", got)
	}

	// A save that Restore rejects is reported through the load and never seated or overwritten.
	bad := &faultInjectStore{hasSnap: true, snap: progression.ProfileSnapshot{Version: progression.SnapshotVersion + 5, Name: "坏档", Level: 50}}
	w2, err := sim.NewWorld(124, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w2.SetStore(bad)
	l2 := w2.BeginProfileLoad("坏档", 0)()
	if l2.Err() == nil {
		t.Fatal("expected the load of an unsupported save to fail")
	}
	if err := w2.AddLoadedPlayer(3, l2, 0, protocol.DefaultAppearance(0)); err == nil {
		t.Fatal("AddLoadedPlayer must refuse a failed load")
	}
	if w2.PlayerCount() != 0 || bad.calls() != 0 {
		t.Fatalf("failed load must not seat or save: players=%d saves=%d", w2.PlayerCount(), bad.calls())
	}
}

// fakeSaveClock is a manually advanced progression.SaveClock, so backoff assertions do not depend on wall-clock sleeps.
type fakeSaveClock struct {
	mu   sync.Mutex
	now  time.Time
	subs []fakeSaveTimer
}

type fakeSaveTimer struct {
	at time.Time
	ch chan time.Time
}

func newFakeSaveClock() *fakeSaveClock { return &fakeSaveClock{now: time.Unix(1_700_000_000, 0)} }

func (c *fakeSaveClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeSaveClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.subs = append(c.subs, fakeSaveTimer{at: c.now.Add(d), ch: ch})
	return ch
}

// armedFor reports whether a timer is due exactly d after the current fake time. Counting timers is not enough: a timer the queue's select abandoned when a wake arrived first stays registered, so a count could pass before the retry timer is armed and the test would then advance the clock past a timer that does not exist yet.
func (c *fakeSaveClock) armedFor(d time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	due := c.now.Add(d)
	for _, s := range c.subs {
		if s.at.Equal(due) {
			return true
		}
	}
	return false
}

func (c *fakeSaveClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	kept := c.subs[:0]
	for _, s := range c.subs {
		if !s.at.After(c.now) {
			s.ch <- c.now
			continue
		}
		kept = append(kept, s)
	}
	c.subs = kept
}
