package progression

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Default retry backoff for SaveQueue writes that failed: the first retry waits DefaultSaveRetryBase, each further failure doubles the wait up to DefaultSaveRetryMax.
const (
	DefaultSaveRetryBase = 2 * time.Second
	DefaultSaveRetryMax  = 30 * time.Second
)

// SaveQueue is a write-behind Store that moves profile writes off the simulation goroutines.
//
// Enqueue records the latest snapshot per character (keyed by CanonicalName) and returns immediately; one background writer persists queued snapshots to the wrapped Store in enqueue order. A newer snapshot replaces an unwritten older one for the same character, so a burst of changes costs one write. Writes for one character never run concurrently and are applied in order. A failed write stays queued (unless a newer snapshot superseded it) and is retried with exponential backoff.
//
// Load, Save and Delete keep the Store contract for callers that need durability or read-your-writes: Load first writes any queued snapshot for that character, so a character that just logged out of one room loads its latest progress in the next; Save writes synchronously and returns the result; Delete drops anything queued. Share one SaveQueue across every World and Server backed by the same database.
//
// The writer goroutine only runs while work is queued, so an idle SaveQueue holds no goroutine. Call Close (or Flush) during shutdown to persist everything still queued.
//
// nsgo-dev/game's gameserver.Autosave was considered first, but it is bound to one Match: it cannot flush a single key from inside Match.Update (needed when a player logs out and its name lock is released in the same tick), and it offers no read-your-writes Load for another room or the offline mail courier, so it cannot guarantee a re-login sees the last save (https://github.com/nsgo-dev/nsgo-game/issues/3909).
type SaveQueue struct {
	inner     Store
	retryBase time.Duration
	retryMax  time.Duration

	mu       sync.Mutex
	idle     *sync.Cond // broadcast whenever an in-flight write finishes
	pending  map[string]*queuedSave
	order    []string // keys in enqueue order; may hold stale keys that are skipped
	inflight map[string]bool
	failing  map[string]error // characters whose latest write failed and has not been written since
	running  bool
	wake     chan struct{}
	closed   bool
	seq      uint64
	saved    uint64
	failures uint64
	lastErr  error
}

// queuedSave holds a snapshot encoded as JSON at enqueue time. ProfileSnapshot shares slices and maps with the live Profile (Pets, Achievements, Realm and other sub-states are copied by value), so the writer goroutine must never read the struct the simulation keeps mutating; the bytes are a private deep copy that the writer decodes just before calling the wrapped Store.
type queuedSave struct {
	raw      []byte
	seq      uint64
	retryAt  time.Time
	attempts int
}

// SaveQueueStats is a point-in-time view of a SaveQueue for metrics and ops views.
type SaveQueueStats struct {
	Pending   int    // characters with a snapshot waiting to be written (including ones waiting for a retry)
	InFlight  int    // writes currently running
	Failing   int    // characters whose latest write failed and is waiting for a retry
	Saved     uint64 // successful writes since start
	Failures  uint64 // failed writes since start
	LastError error  // most recent write error, nil if none
}

// NewSaveQueue wraps inner in a SaveQueue with the default retry backoff. Wrapping a SaveQueue returns it unchanged, so every caller ends up sharing one queue per store.
func NewSaveQueue(inner Store) *SaveQueue {
	return NewSaveQueueWithBackoff(inner, DefaultSaveRetryBase, DefaultSaveRetryMax)
}

// NewSaveQueueWithBackoff is NewSaveQueue with a custom retry backoff (base doubles per failure up to max).
func NewSaveQueueWithBackoff(inner Store, base, maxWait time.Duration) *SaveQueue {
	if q, ok := inner.(*SaveQueue); ok {
		return q
	}
	if base <= 0 {
		base = DefaultSaveRetryBase
	}
	if maxWait < base {
		maxWait = base
	}
	q := &SaveQueue{
		inner:     inner,
		retryBase: base,
		retryMax:  maxWait,
		pending:   make(map[string]*queuedSave),
		inflight:  make(map[string]bool),
		failing:   make(map[string]error),
		wake:      make(chan struct{}, 1),
	}
	q.idle = sync.NewCond(&q.mu)
	return q
}

// Inner returns the wrapped Store.
func (q *SaveQueue) Inner() Store { return q.inner }

// Enqueue queues snap to be written in the background and returns once it is encoded; snap is not retained, so the caller may keep mutating the profile it came from. It replaces an unwritten older snapshot of the same character. After Close it writes synchronously instead. A snapshot that cannot be encoded is recorded as a failed write for that character.
func (q *SaveQueue) Enqueue(snap ProfileSnapshot) {
	key := CanonicalName(snap.Name)
	if key == "" {
		return
	}
	raw, err := json.Marshal(&snap)
	q.mu.Lock()
	if err != nil {
		q.recordFailureLocked(key, fmt.Errorf("progression: encode %q: %w", snap.Name, err))
		q.mu.Unlock()
		return
	}
	closed := q.closed
	q.putLocked(key, raw)
	if !closed {
		q.startLocked()
	}
	q.mu.Unlock()
	if closed {
		_ = q.flushKey(key)
	}
}

func (q *SaveQueue) recordFailureLocked(key string, err error) {
	q.failures++
	q.lastErr = err
	q.failing[key] = err
}

// putLocked stores raw as key's pending snapshot, keeping the queue position of an older pending snapshot and the retry deadline of a failing one.
func (q *SaveQueue) putLocked(key string, raw []byte) {
	q.seq++
	next := &queuedSave{raw: raw, seq: q.seq}
	if old, ok := q.pending[key]; ok {
		next.retryAt = old.retryAt
		next.attempts = old.attempts
	} else {
		q.order = append(q.order, key)
	}
	q.pending[key] = next
}

// startLocked makes sure the background writer is running and notices new work.
func (q *SaveQueue) startLocked() {
	if q.running {
		select {
		case q.wake <- struct{}{}:
		default:
		}
		return
	}
	q.running = true
	go q.run()
}

// Save writes snap synchronously (after any write already in flight for the same character) and returns the store's result. A failed write stays queued for retry.
func (q *SaveQueue) Save(snap ProfileSnapshot) error {
	key := CanonicalName(snap.Name)
	if key == "" {
		return errors.New("progression: cannot save profile with empty name")
	}
	raw, err := json.Marshal(&snap)
	if err != nil {
		return fmt.Errorf("progression: encode %q: %w", snap.Name, err)
	}
	q.mu.Lock()
	q.putLocked(key, raw)
	q.mu.Unlock()
	return q.flushKey(key)
}

// Load writes any queued snapshot for name first, so it never returns progress older than the last Enqueue, then loads from the wrapped Store. If that queued write fails, Load fails instead of returning a stale save.
func (q *SaveQueue) Load(name string) (ProfileSnapshot, bool, error) {
	if err := q.flushKey(CanonicalName(name)); err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: unsaved progress for %q could not be written: %w", name, err)
	}
	return q.inner.Load(name)
}

// List writes everything queued (best effort) and lists the wrapped Store.
func (q *SaveQueue) List() ([]ProfileSnapshot, error) {
	_ = q.Flush()
	return q.inner.List()
}

// Delete drops any queued snapshot for name, waits for a write in flight, and deletes it from the wrapped Store.
func (q *SaveQueue) Delete(name string) error {
	key := CanonicalName(name)
	q.mu.Lock()
	delete(q.pending, key)
	delete(q.failing, key)
	for q.inflight[key] {
		q.idle.Wait()
	}
	// A write that failed while we waited re-queues itself; the character is being deleted, so drop it again.
	delete(q.pending, key)
	delete(q.failing, key)
	q.mu.Unlock()
	return q.inner.Delete(name)
}

// Flush writes every queued snapshot now, ignoring retry backoff, and waits for writes already in flight. It returns the joined errors of the writes that failed; those stay queued.
func (q *SaveQueue) Flush() error {
	q.mu.Lock()
	keys := make([]string, 0, len(q.pending)+len(q.inflight))
	seen := make(map[string]bool, len(q.pending)+len(q.inflight))
	for _, key := range q.order {
		if _, ok := q.pending[key]; ok && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	for key := range q.inflight {
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	q.mu.Unlock()
	return q.flushKeys(keys)
}

// FlushNames writes the queued snapshots of the given characters now, ignoring retry backoff, and waits for their writes in flight.
func (q *SaveQueue) FlushNames(names ...string) error {
	keys := make([]string, 0, len(names))
	for _, name := range names {
		if key := CanonicalName(name); key != "" {
			keys = append(keys, key)
		}
	}
	return q.flushKeys(keys)
}

func (q *SaveQueue) flushKeys(keys []string) error {
	var errs []error
	for _, key := range keys {
		if err := q.flushKey(key); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Close flushes everything queued and switches the queue to synchronous writes. It returns the errors of writes that still failed.
func (q *SaveQueue) Close() error {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return q.Flush()
}

// Failing reports whether name's latest write failed and is waiting for a retry, with that error.
func (q *SaveQueue) Failing(name string) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	err, ok := q.failing[CanonicalName(name)]
	return ok, err
}

// Queued reports whether a snapshot of name is waiting to be written or being written.
func (q *SaveQueue) Queued(name string) bool {
	key := CanonicalName(name)
	q.mu.Lock()
	defer q.mu.Unlock()
	_, pending := q.pending[key]
	return pending || q.inflight[key]
}

// Stats returns the current queue depth and write counters.
func (q *SaveQueue) Stats() SaveQueueStats {
	q.mu.Lock()
	defer q.mu.Unlock()
	return SaveQueueStats{
		Pending:   len(q.pending),
		InFlight:  len(q.inflight),
		Failing:   len(q.failing),
		Saved:     q.saved,
		Failures:  q.failures,
		LastError: q.lastErr,
	}
}

// flushKey writes key's queued snapshot on the calling goroutine, after any write in flight for key, until nothing is queued for it. It returns the first write error.
func (q *SaveQueue) flushKey(key string) error {
	if key == "" {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		for q.inflight[key] {
			q.idle.Wait()
		}
		item, ok := q.pending[key]
		if !ok {
			return nil
		}
		delete(q.pending, key)
		if err := q.writeLocked(key, item); err != nil {
			return err
		}
	}
}

// writeLocked writes item for key with q.mu released during the store call and records the outcome. The caller has removed item from pending and holds q.mu.
func (q *SaveQueue) writeLocked(key string, item *queuedSave) error {
	q.inflight[key] = true
	q.mu.Unlock()
	var snap ProfileSnapshot
	err := json.Unmarshal(item.raw, &snap)
	if err == nil {
		err = q.inner.Save(snap)
	}
	q.mu.Lock()
	delete(q.inflight, key)
	if err == nil {
		q.saved++
		delete(q.failing, key)
	} else {
		q.recordFailureLocked(key, err)
		item.attempts++
		retryAt := time.Now().Add(q.backoff(item.attempts))
		if newer, ok := q.pending[key]; ok {
			// A newer snapshot arrived during the write and supersedes this one; it inherits the backoff so an outage is not hammered.
			newer.attempts = item.attempts
			newer.retryAt = retryAt
		} else {
			item.retryAt = retryAt
			q.pending[key] = item
			q.order = append(q.order, key)
		}
	}
	if _, queued := q.pending[key]; queued && !q.closed {
		// A retry or a snapshot that arrived during this write still needs the background writer.
		q.startLocked()
	}
	q.idle.Broadcast()
	return err
}

func (q *SaveQueue) backoff(attempts int) time.Duration {
	d := q.retryBase
	for i := 1; i < attempts && d < q.retryMax; i++ {
		d *= 2
	}
	return min(d, q.retryMax)
}

// nextLocked pops the oldest queued key that is ready to write. With nothing ready it returns the wait until the earliest retry, or a negative wait when nothing is queued at all.
func (q *SaveQueue) nextLocked(now time.Time) (string, *queuedSave, time.Duration) {
	wait := time.Duration(-1)
	seen := make(map[string]struct{}, len(q.pending))
	kept := q.order[:0]
	pickKey := ""
	var pick *queuedSave
	for _, key := range q.order {
		if _, dup := seen[key]; dup {
			continue
		}
		item, ok := q.pending[key]
		if !ok {
			continue // already written or deleted
		}
		seen[key] = struct{}{}
		if pick == nil && !q.inflight[key] && !item.retryAt.After(now) {
			pickKey, pick = key, item
			continue
		}
		kept = append(kept, key)
		if q.inflight[key] {
			// A flushing caller is writing an older snapshot; writeLocked restarts the writer for this newer one when it finishes.
			continue
		}
		if d := item.retryAt.Sub(now); d > 0 && (wait < 0 || d < wait) {
			wait = d
		}
	}
	clear(q.order[len(kept):])
	q.order = kept
	if pick != nil {
		delete(q.pending, pickKey)
		return pickKey, pick, 0
	}
	return "", nil, wait
}

// run is the background writer. It exits when nothing is ready or scheduled for retry, or once the queue is closed.
func (q *SaveQueue) run() {
	q.mu.Lock()
	for {
		key, item, wait := q.nextLocked(time.Now())
		if item != nil {
			_ = q.writeLocked(key, item)
			continue
		}
		if wait < 0 || q.closed {
			q.running = false
			q.mu.Unlock()
			return
		}
		q.mu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-q.wake:
		case <-timer.C:
		}
		timer.Stop()
		q.mu.Lock()
	}
}

// String describes the queue for logs.
func (s SaveQueueStats) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "pending=%d inflight=%d failing=%d saved=%d failures=%d", s.Pending, s.InFlight, s.Failing, s.Saved, s.Failures)
	if s.LastError != nil {
		fmt.Fprintf(&b, " last_error=%q", s.LastError.Error())
	}
	return b.String()
}

var _ Store = (*SaveQueue)(nil)
