package progression

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// recordingStore records every Save in order, can block or fail writes, and tracks how many writes run at once per character.
type recordingStore struct {
	*MemoryStore
	mu       sync.Mutex
	writes   []ProfileSnapshot
	failLeft int
	gate     chan struct{} // when non-nil, each Save waits for a receive-ready value
	active   map[string]int
	maxConc  int
	delay    time.Duration
}

func newRecordingStore() *recordingStore {
	return &recordingStore{MemoryStore: NewMemoryStore(), active: make(map[string]int)}
}

func (r *recordingStore) Save(snap ProfileSnapshot) error {
	key := CanonicalName(snap.Name)
	r.mu.Lock()
	r.active[key]++
	if r.active[key] > r.maxConc {
		r.maxConc = r.active[key]
	}
	gate, delay := r.gate, r.delay
	r.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if delay > 0 {
		time.Sleep(delay)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active[key]--
	if r.failLeft > 0 {
		r.failLeft--
		return errors.New("injected write failure")
	}
	r.writes = append(r.writes, snap)
	return r.MemoryStore.Save(snap)
}

func (r *recordingStore) written() []ProfileSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ProfileSnapshot(nil), r.writes...)
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSaveQueueCoalescesAndKeepsOrderPerCharacter(t *testing.T) {
	st := newRecordingStore()
	st.gate = make(chan struct{})
	q := NewSaveQueue(st)

	q.Enqueue(ProfileSnapshot{Name: "Ayla", Gold: 1})
	// Wait until the writer is blocked inside the first write, then queue two newer snapshots.
	waitUntil(t, "first write in flight", func() bool { return q.Stats().InFlight == 1 })
	q.Enqueue(ProfileSnapshot{Name: "Ayla", Gold: 2})
	q.Enqueue(ProfileSnapshot{Name: "ayla", Gold: 3})
	q.Enqueue(ProfileSnapshot{Name: "Bram", Gold: 9})
	if st := q.Stats(); st.Pending != 2 {
		t.Fatalf("pending = %d, want 2 (one coalesced snapshot per character)", st.Pending)
	}
	close(st.gate)
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	var golds []int
	for _, w := range st.written() {
		if CanonicalName(w.Name) == "ayla" {
			golds = append(golds, w.Gold)
		}
	}
	if fmt.Sprint(golds) != "[1 3]" {
		t.Fatalf("Ayla writes = %v, want [1 3] (2 superseded by 3, never written out of order)", golds)
	}
	snap, ok, err := st.MemoryStore.Load("Ayla")
	if err != nil || !ok || snap.Gold != 3 {
		t.Fatalf("stored Ayla = %+v ok=%v err=%v, want gold 3", snap, ok, err)
	}
}

func TestSaveQueueNeverWritesOneCharacterConcurrently(t *testing.T) {
	st := newRecordingStore()
	st.delay = 200 * time.Microsecond
	q := NewSaveQueue(st)
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				switch i % 3 {
				case 0:
					q.Enqueue(ProfileSnapshot{Name: "Cyra", Gold: g*100 + i})
				case 1:
					if err := q.Save(ProfileSnapshot{Name: "Cyra", Gold: g*100 + i}); err != nil {
						t.Errorf("Save: %v", err)
					}
				default:
					if _, _, err := q.Load("Cyra"); err != nil {
						t.Errorf("Load: %v", err)
					}
				}
			}
		}()
	}
	wg.Wait()
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	st.mu.Lock()
	maxConc := st.maxConc
	st.mu.Unlock()
	if maxConc != 1 {
		t.Fatalf("max concurrent writes for one character = %d, want 1", maxConc)
	}
}

func TestSaveQueueLoadReadsQueuedSnapshotFirst(t *testing.T) {
	st := newRecordingStore()
	st.gate = make(chan struct{})
	q := NewSaveQueue(st)
	q.Enqueue(ProfileSnapshot{Name: "Dune", Gold: 1})
	waitUntil(t, "write in flight", func() bool { return q.Stats().InFlight == 1 })
	q.Enqueue(ProfileSnapshot{Name: "Dune", Gold: 77})
	go func() {
		// Release both writes a little later; Load must wait for them rather than read the store early.
		time.Sleep(20 * time.Millisecond)
		st.gate <- struct{}{}
		st.gate <- struct{}{}
	}()
	snap, ok, err := q.Load("dune")
	if err != nil || !ok || snap.Gold != 77 {
		t.Fatalf("Load = %+v ok=%v err=%v, want the queued gold 77", snap, ok, err)
	}
}

func TestSaveQueueRetriesFailedWritesAndLoadRefusesStaleData(t *testing.T) {
	st := newRecordingStore()
	st.failLeft = 2
	q := NewSaveQueueWithBackoff(st, 50*time.Millisecond, 200*time.Millisecond)
	if err := st.MemoryStore.Save(ProfileSnapshot{Name: "Eir", Gold: 1}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	q.Enqueue(ProfileSnapshot{Name: "Eir", Gold: 50})
	waitUntil(t, "first failure", func() bool { failing, _ := q.Failing("Eir"); return failing })
	// While the write is failing, Load must not hand out the stale stored gold 1. It forces a write itself, which consumes the second injected failure.
	if _, _, err := q.Load("Eir"); err == nil {
		t.Fatal("Load must fail while the character's queued write cannot be written")
	}
	waitUntil(t, "background retry succeeds", func() bool { failing, _ := q.Failing("Eir"); return !failing && !q.Queued("Eir") })
	snap, _, err := q.Load("Eir")
	if err != nil || snap.Gold != 50 {
		t.Fatalf("Load after recovery = %+v err=%v, want gold 50", snap, err)
	}
	stats := q.Stats()
	if stats.Failures != 2 || stats.Saved != 1 || stats.Pending != 0 || stats.Failing != 0 || stats.LastError == nil {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSaveQueueDeleteDropsQueuedSnapshot(t *testing.T) {
	st := newRecordingStore()
	st.gate = make(chan struct{})
	q := NewSaveQueue(st)
	q.Enqueue(ProfileSnapshot{Name: "Fen", Gold: 1})
	waitUntil(t, "write in flight", func() bool { return q.Stats().InFlight == 1 })
	q.Enqueue(ProfileSnapshot{Name: "Fen", Gold: 2})
	go func() {
		time.Sleep(10 * time.Millisecond)
		close(st.gate)
	}()
	if err := q.Delete("Fen"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if _, ok, _ := q.Load("Fen"); ok {
		t.Fatal("a deleted character must not be resurrected by its queued snapshot")
	}
}

// Lookup answers from the queue or the store without writing or waiting for a write in flight, so a simulation tick can check that a character exists while its save is stuck.
func TestSaveQueueLookupNeverWaitsOnWrites(t *testing.T) {
	st := newRecordingStore()
	st.gate = make(chan struct{})
	defer close(st.gate)
	q := NewSaveQueue(st)
	q.Enqueue(ProfileSnapshot{Name: "Fen", Gold: 1})
	waitUntil(t, "write in flight", func() bool { return q.Stats().InFlight == 1 })
	type result struct {
		snap ProfileSnapshot
		ok   bool
	}
	done := make(chan result, 2)
	go func() {
		snap, ok, _ := q.Lookup("Fen") // only the in-flight write: falls through to the store
		done <- result{snap, ok}
		q.Enqueue(ProfileSnapshot{Name: "Fen", Gold: 2})
		snap, ok, _ = q.Lookup("Fen")
		done <- result{snap, ok}
	}()
	for i := range 2 {
		select {
		case r := <-done:
			if i == 1 && (!r.ok || r.snap.Gold != 2) {
				t.Fatalf("Lookup must return the queued snapshot: %+v", r)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Lookup blocked on a write in flight")
		}
	}
}

// A background job that read a character before it was deleted (an offline mail delivery) must not write the save back afterwards; creating the character again with Save lifts the block.
func TestSaveQueueDropsBackgroundSnapshotsAfterDelete(t *testing.T) {
	st := newRecordingStore()
	q := NewSaveQueue(st)
	if err := q.Save(ProfileSnapshot{Name: "Fen", Gold: 1}); err != nil {
		t.Fatal(err)
	}
	if err := q.Delete("Fen"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	q.Enqueue(ProfileSnapshot{Name: "Fen", Gold: 2})
	q.Hold("Writer")
	q.Enqueue(ProfileSnapshot{Name: "Writer", Gold: 9})
	q.Release("Writer", ProfileSnapshot{Name: "Fen", Gold: 3})
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if _, ok, _ := q.Load("Fen"); ok {
		t.Fatal("a snapshot queued after the delete resurrected the character")
	}
	if snap, ok, _ := q.Load("Writer"); !ok || snap.Gold != 9 {
		t.Fatalf("the linked sender must still be written: ok=%v gold=%d", ok, snap.Gold)
	}
	if err := q.Save(ProfileSnapshot{Name: "Fen", Gold: 4}); err != nil {
		t.Fatal(err)
	}
	q.Enqueue(ProfileSnapshot{Name: "Fen", Gold: 5})
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	if snap, ok, _ := q.Load("Fen"); !ok || snap.Gold != 5 {
		t.Fatalf("a re-created character must save normally: ok=%v gold=%d", ok, snap.Gold)
	}
}

func TestSaveQueueCloseFlushesAndThenWritesSynchronously(t *testing.T) {
	st := newRecordingStore()
	st.delay = time.Millisecond
	q := NewSaveQueue(st)
	for i := range 20 {
		q.Enqueue(ProfileSnapshot{Name: fmt.Sprintf("Hero%d", i), Gold: i})
	}
	if err := q.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if n := len(st.written()); n != 20 {
		t.Fatalf("Close wrote %d of 20 queued profiles", n)
	}
	q.Enqueue(ProfileSnapshot{Name: "Late", Gold: 5})
	if snap, ok, _ := st.MemoryStore.Load("Late"); !ok || snap.Gold != 5 {
		t.Fatal("Enqueue after Close must write synchronously")
	}
	if NewSaveQueue(q) != q {
		t.Fatal("wrapping a SaveQueue must return the same queue")
	}
}
