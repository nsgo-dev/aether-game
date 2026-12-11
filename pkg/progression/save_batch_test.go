package progression

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// failSecondBatchStore is a MemoryStore whose SaveBatch fails while failNext > 0, after validating the first row, standing in for a database error on the second row of a transaction.
type failSecondBatchStore struct {
	*MemoryStore
	mu       sync.Mutex
	failNext int
	batches  [][]string
	singles  []string
}

func (s *failSecondBatchStore) SaveBatch(snaps []ProfileSnapshot) error {
	s.mu.Lock()
	names := make([]string, len(snaps))
	for i, snap := range snaps {
		names[i] = snap.Name
	}
	s.batches = append(s.batches, names)
	fail := s.failNext > 0
	if fail {
		s.failNext--
	}
	s.mu.Unlock()
	if fail {
		// The bad row is the second one: MemoryStore.SaveBatch must reject the whole batch.
		bad := append([]ProfileSnapshot{snaps[0], {Name: " "}}, snaps[1:]...)
		return s.MemoryStore.SaveBatch(bad)
	}
	return s.MemoryStore.SaveBatch(snaps)
}

func (s *failSecondBatchStore) Save(snap ProfileSnapshot) error {
	s.mu.Lock()
	s.singles = append(s.singles, snap.Name)
	s.mu.Unlock()
	return s.MemoryStore.Save(snap)
}

func (s *failSecondBatchStore) batchCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.batches)
}

func goldOf(t *testing.T, st Store, name string) int {
	t.Helper()
	snap, ok, err := st.Load(name)
	if err != nil || !ok {
		t.Fatalf("Load %s: ok=%v err=%v", name, ok, err)
	}
	return snap.Gold
}

func TestMemoryStoreSaveBatchIsAllOrNothing(t *testing.T) {
	st := NewMemoryStore()
	_ = st.Save(ProfileSnapshot{Name: "Ayla", Gold: 10})
	_ = st.Save(ProfileSnapshot{Name: "Bram", Gold: 10})
	err := st.SaveBatch([]ProfileSnapshot{{Name: "Ayla", Gold: 0}, {Name: ""}, {Name: "Bram", Gold: 20}})
	if err == nil {
		t.Fatal("a batch with an invalid second row must fail")
	}
	if goldOf(t, st, "Ayla") != 10 || goldOf(t, st, "Bram") != 10 {
		t.Fatal("a failed batch must leave every snapshot unchanged")
	}
	if err := st.SaveBatch([]ProfileSnapshot{{Name: "Ayla", Gold: 0}, {Name: "Bram", Gold: 20}}); err != nil {
		t.Fatalf("SaveBatch: %v", err)
	}
	if goldOf(t, st, "Ayla") != 0 || goldOf(t, st, "Bram") != 20 {
		t.Fatal("a successful batch must store every snapshot")
	}
}

func TestSaveQueueEnqueueGroupWritesAtomicallyAndRetriesAsUnit(t *testing.T) {
	st := &failSecondBatchStore{MemoryStore: NewMemoryStore(), failNext: 1}
	_ = st.MemoryStore.Save(ProfileSnapshot{Name: "Ayla", Gold: 100})
	_ = st.MemoryStore.Save(ProfileSnapshot{Name: "Bram", Gold: 0})
	q := NewSaveQueue(st)
	clock := newFakeSaveClock()
	q.SetClock(clock)

	q.EnqueueGroup(ProfileSnapshot{Name: "Ayla", Gold: 40}, ProfileSnapshot{Name: "Bram", Gold: 60})
	waitUntil(t, "group write failed", func() bool { failing, _ := q.Failing("Bram"); return failing })
	if goldOf(t, st.MemoryStore, "Ayla") != 100 || goldOf(t, st.MemoryStore, "Bram") != 0 {
		t.Fatal("a failed group write must change neither character")
	}
	// A newer snapshot of one member supersedes its queued one but stays linked to the group.
	q.Enqueue(ProfileSnapshot{Name: "Ayla", Gold: 45})
	clock.Advance(DefaultSaveRetryBase)
	waitUntil(t, "group retried", func() bool { return !q.Queued("Ayla") && !q.Queued("Bram") })
	if goldOf(t, st.MemoryStore, "Ayla") != 45 || goldOf(t, st.MemoryStore, "Bram") != 60 {
		t.Fatalf("retried group must write the newest snapshots, got Ayla=%d Bram=%d", goldOf(t, st.MemoryStore, "Ayla"), goldOf(t, st.MemoryStore, "Bram"))
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.singles) != 0 {
		t.Fatalf("group members must never be written alone, got single writes %v", st.singles)
	}
	for _, b := range st.batches {
		if len(b) != 2 {
			t.Fatalf("every write must carry both members, got %v", st.batches)
		}
	}
}

func TestSaveQueueEnqueueGroupFallsBackWithoutBatchStore(t *testing.T) {
	st := newRecordingStore()
	q := NewSaveQueue(plainStore{st})
	q.EnqueueGroup(ProfileSnapshot{Name: "Ayla", Gold: 1}, ProfileSnapshot{Name: "Bram", Gold: 2})
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if len(st.written()) != 2 {
		t.Fatalf("without BatchStore each snapshot is written on its own, got %d writes", len(st.written()))
	}
}

// plainStore hides every method but the Store interface (no BatchStore).
type plainStore struct{ s Store }

func (p plainStore) Load(name string) (ProfileSnapshot, bool, error) { return p.s.Load(name) }
func (p plainStore) Save(snap ProfileSnapshot) error                 { return p.s.Save(snap) }
func (p plainStore) List() ([]ProfileSnapshot, error)                { return p.s.List() }
func (p plainStore) Delete(name string) error                        { return p.s.Delete(name) }

func TestSaveQueueHoldDelaysUntilReleaseLinksSnapshot(t *testing.T) {
	st := &failSecondBatchStore{MemoryStore: NewMemoryStore()}
	q := NewSaveQueue(st)
	q.Hold("Sender")
	q.Enqueue(ProfileSnapshot{Name: "Sender", Gold: 5})
	time.Sleep(5 * time.Millisecond)
	if _, ok, _ := st.MemoryStore.Load("Sender"); ok {
		t.Fatal("a snapshot queued during a hold must wait for the release")
	}
	// Peek never waits for the hold.
	if snap, ok, err := q.Peek("Sender"); err != nil || !ok || snap.Gold != 5 {
		t.Fatalf("Peek = %+v ok=%v err=%v", snap, ok, err)
	}
	q.Release("Sender", ProfileSnapshot{Name: "Recipient", Gold: 95})
	if err := q.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if goldOf(t, st.MemoryStore, "Sender") != 5 || goldOf(t, st.MemoryStore, "Recipient") != 95 {
		t.Fatal("both snapshots must be stored after the release")
	}
	if st.batchCount() != 1 {
		t.Fatalf("the released snapshot must be written in one batch with the held one, batches=%v singles=%v", st.batches, st.singles)
	}
}

func TestSaveQueueFlushWaitsForHoldRelease(t *testing.T) {
	st := NewMemoryStore()
	q := NewSaveQueue(st)
	q.Hold("Sender")
	q.Enqueue(ProfileSnapshot{Name: "Sender", Gold: 5})
	done := make(chan error, 1)
	go func() { done <- q.FlushNames("Sender") }()
	select {
	case <-done:
		t.Fatal("FlushNames must wait for the hold to be released")
	case <-time.After(10 * time.Millisecond):
	}
	q.Release("Sender")
	if err := <-done; err != nil {
		t.Fatalf("FlushNames: %v", err)
	}
	if goldOf(t, st, "Sender") != 5 {
		t.Fatal("held snapshot not written after release")
	}
	if err := errors.Join(); err != nil {
		t.Fatal(err)
	}
}
