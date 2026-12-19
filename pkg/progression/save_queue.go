package progression

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Default retry backoff for SaveQueue writes that failed: the first retry waits DefaultSaveRetryBase, each further failure doubles the wait up to DefaultSaveRetryMax.
const (
	DefaultSaveRetryBase = 2 * time.Second
	DefaultSaveRetryMax  = 30 * time.Second
)

// SaveClock is the time source of a SaveQueue's retry backoff. Tests inject a fake one with SetClock so backoff assertions do not depend on wall-clock sleeps.
type SaveClock interface {
	Now() time.Time
	// After returns a channel that receives once d has elapsed on this clock.
	After(d time.Duration) <-chan time.Time
}

type wallClock struct{}

func (wallClock) Now() time.Time                         { return time.Now() }
func (wallClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// SaveQueue is a write-behind Store that moves profile writes off the simulation goroutines.
//
// Enqueue records the latest snapshot per character (keyed by CanonicalName) and returns immediately; one background writer persists queued snapshots to the wrapped Store in enqueue order. A newer snapshot replaces an unwritten older one for the same character, so a burst of changes costs one write. Writes for one character never run concurrently and are applied in order. A failed write stays queued (unless a newer snapshot superseded it) and is retried with exponential backoff.
//
// EnqueueGroup queues snapshots of several characters that must reach the store together (a trade, a mail settlement): when the wrapped Store implements BatchStore the group is written in one SaveBatch call, and the group stays linked while newer snapshots of its members supersede older ones, so the newest snapshots of all members are written as one unit. Hold and Release let a background job link a snapshot it produces later (an offline mail delivery) to a live character's snapshot queued now.
//
// Load, Save and Delete keep the Store contract for callers that need durability or read-your-writes: Load first writes any queued snapshot for that character, so a character that just logged out of one room loads its latest progress in the next; Save writes synchronously and returns the result; Delete drops anything queued. Share one SaveQueue across every World and Server backed by the same database.
//
// The writer goroutine only runs while work is queued, so an idle SaveQueue holds no goroutine. Call Close (or Flush) during shutdown to persist everything still queued.
//
// nsgo-dev/nsgo-game's gameserver.Autosave was considered first, but it is bound to one Match: it cannot flush a single key from inside Match.Update (needed when a player logs out and its name lock is released in the same tick), and it offers no read-your-writes Load for another room or the offline mail courier, so it cannot guarantee a re-login sees the last save (https://github.com/nsgo-dev/nsgo-game/issues/3909).
type SaveQueue struct {
	inner     Store
	retryBase time.Duration
	retryMax  time.Duration
	clock     SaveClock

	mu       sync.Mutex
	idle     *sync.Cond // broadcast whenever an in-flight write finishes or a hold is released
	pending  map[string]*queuedSave
	order    []string // keys in enqueue order; may hold stale keys that are skipped
	inflight map[string]bool
	failing  map[string]error // characters whose latest write failed and has not been written since
	// holds counts the active Holds per character; holdFrom is the enqueue sequence when the count went from zero to one, so only snapshots queued after the hold began are held back.
	holds    map[string]int
	holdFrom map[string]uint64
	// deleted marks characters removed through Delete: later background snapshots of them (Enqueue, EnqueueGroup, Release links, for example from an offline mail job that read the save before the delete) are dropped, so a deleted save is never written back. A synchronous Save (creating the character again) clears the mark.
	deleted  map[string]bool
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
	// group lists the other characters whose queued snapshots must be written in the same batch as this one.
	group []string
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
		clock:     wallClock{},
		pending:   make(map[string]*queuedSave),
		inflight:  make(map[string]bool),
		failing:   make(map[string]error),
		holds:     make(map[string]int),
		holdFrom:  make(map[string]uint64),
		deleted:   make(map[string]bool),
		wake:      make(chan struct{}, 1),
	}
	q.idle = sync.NewCond(&q.mu)
	return q
}

// SetClock replaces the clock used for retry backoff (tests). nil restores the wall clock. Call it before queueing work.
func (q *SaveQueue) SetClock(c SaveClock) {
	if c == nil {
		c = wallClock{}
	}
	q.mu.Lock()
	q.clock = c
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Inner returns the wrapped Store.
func (q *SaveQueue) Inner() Store { return q.inner }

// batches reports whether the wrapped Store writes groups atomically.
func (q *SaveQueue) batches() bool {
	_, ok := q.inner.(BatchStore)
	return ok
}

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
	q.putLocked(key, raw, nil)
	if !closed {
		q.startLocked()
	}
	q.mu.Unlock()
	if closed {
		_ = q.flushKey(key)
	}
}

// EnqueueGroup queues snapshots of different characters that must be persisted together, such as both sides of a trade. When the wrapped Store implements BatchStore they are written in one SaveBatch call (with any newer snapshots of the same characters queued before the write), so a failure leaves every member unchanged and the whole group is retried. Without BatchStore it behaves like Enqueue for each snapshot.
func (q *SaveQueue) EnqueueGroup(snaps ...ProfileSnapshot) {
	if len(snaps) < 2 || !q.batches() {
		for _, s := range snaps {
			q.Enqueue(s)
		}
		return
	}
	keys, raws, err := encodeGroup(snaps)
	q.mu.Lock()
	if err != nil {
		q.recordFailureLocked(keys[0], err)
		q.mu.Unlock()
		return
	}
	closed := q.closed
	for i, key := range keys {
		q.putLocked(key, raws[i], keys)
	}
	if !closed {
		q.startLocked()
	}
	q.mu.Unlock()
	if closed {
		_ = q.flushKey(keys[0])
	}
}

// encodeGroup encodes snaps, keeping the last snapshot of a character named twice.
func encodeGroup(snaps []ProfileSnapshot) ([]string, [][]byte, error) {
	var keys []string
	var raws [][]byte
	for i := range snaps {
		key := CanonicalName(snaps[i].Name)
		if key == "" {
			continue
		}
		raw, err := json.Marshal(&snaps[i])
		if err != nil {
			return []string{key}, nil, fmt.Errorf("progression: encode %q: %w", snaps[i].Name, err)
		}
		if j := slices.Index(keys, key); j >= 0 {
			raws[j] = raw
			continue
		}
		keys = append(keys, key)
		raws = append(raws, raw)
	}
	if len(keys) == 0 {
		return []string{""}, nil, errors.New("progression: cannot save profiles with empty names")
	}
	return keys, raws, nil
}

// Hold delays writing name's snapshots queued from now on until a matching Release, so a background job can link a snapshot it produces later to them (see Release). Snapshots queued before the hold are still written. Every Hold must be followed by exactly one Release.
func (q *SaveQueue) Hold(name string) {
	key := CanonicalName(name)
	if key == "" {
		return
	}
	q.mu.Lock()
	if q.holds[key] == 0 {
		q.holdFrom[key] = q.seq
	}
	q.holds[key]++
	q.mu.Unlock()
}

// Release ends one Hold of name. The linked snapshots are queued in the same group as name's newest queued snapshot (when the store supports batches), so they reach the store in one SaveBatch with it; with no queued snapshot of name or no BatchStore they are queued on their own.
func (q *SaveQueue) Release(name string, linked ...ProfileSnapshot) {
	key := CanonicalName(name)
	var keys []string
	var raws [][]byte
	var encErr error
	if len(linked) > 0 {
		keys, raws, encErr = encodeGroup(linked)
	}
	q.mu.Lock()
	if q.holds[key] > 0 {
		q.holds[key]--
		if q.holds[key] == 0 {
			delete(q.holds, key)
			delete(q.holdFrom, key)
		}
	}
	if encErr != nil {
		q.recordFailureLocked(keys[0], encErr)
	} else if len(keys) > 0 {
		var group []string
		if _, ok := q.pending[key]; ok && q.batches() {
			group = append([]string{key}, keys...)
			q.pending[key].group = mergeGroup(q.pending[key].group, key, group)
		}
		for i, k := range keys {
			q.putLocked(k, raws[i], group)
		}
	}
	closed := q.closed
	if len(q.pending) > 0 && !closed {
		q.startLocked()
	}
	q.idle.Broadcast()
	q.mu.Unlock()
	if closed && len(keys) > 0 && encErr == nil {
		_ = q.flushKey(keys[0])
	}
}

// heldLocked reports whether item, queued for key, waits for a Release.
func (q *SaveQueue) heldLocked(key string, item *queuedSave) bool {
	return q.holds[key] > 0 && item.seq > q.holdFrom[key]
}

func (q *SaveQueue) recordFailureLocked(key string, err error) {
	q.failures++
	q.lastErr = err
	if key != "" {
		q.failing[key] = err
	}
}

// mergeGroup returns the union of old and add without self.
func mergeGroup(old []string, self string, add []string) []string {
	out := slices.Clone(old)
	for _, k := range add {
		if k != self && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// putLocked stores raw as key's pending snapshot, keeping the queue position of an older pending snapshot, the retry deadline of a failing one and its group links; group (which may include key) is added to those links.
func (q *SaveQueue) putLocked(key string, raw []byte, group []string) {
	if q.deleted[key] {
		return
	}
	q.seq++
	next := &queuedSave{raw: raw, seq: q.seq}
	if old, ok := q.pending[key]; ok {
		next.retryAt = old.retryAt
		next.attempts = old.attempts
		next.group = old.group
	} else {
		q.order = append(q.order, key)
	}
	next.group = mergeGroup(next.group, key, group)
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
	// An explicit synchronous save creates the character (again): it is no longer deleted.
	delete(q.deleted, key)
	q.putLocked(key, raw, nil)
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

// Lookup returns name's snapshot for a read-only existence check without writing or waiting on the queue: the queued snapshot when one waits, otherwise whatever the wrapped Store holds (a write in flight for name may or may not be visible yet). Unlike Load and Peek it never flushes, waits for a write in flight or blocks on a Hold, so a simulation tick may call it; the store read itself still costs one round trip.
func (q *SaveQueue) Lookup(name string) (ProfileSnapshot, bool, error) {
	key := CanonicalName(name)
	q.mu.Lock()
	item, ok := q.pending[key]
	var raw []byte
	if ok {
		raw = item.raw
	}
	q.mu.Unlock()
	if ok {
		var snap ProfileSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return ProfileSnapshot{}, false, fmt.Errorf("progression: decode queued %q: %w", name, err)
		}
		return snap, true, nil
	}
	return q.inner.Load(name)
}

// Peek returns name's newest snapshot without writing anything: the queued snapshot when one waits (after any write in flight for name finished), otherwise the stored one. Background jobs that modify an offline character use it together with Hold/Release, because Load would have to wait for snapshots held by the same job.
func (q *SaveQueue) Peek(name string) (ProfileSnapshot, bool, error) {
	key := CanonicalName(name)
	q.mu.Lock()
	for q.inflight[key] {
		q.idle.Wait()
	}
	item, ok := q.pending[key]
	var raw []byte
	if ok {
		raw = item.raw
	}
	q.mu.Unlock()
	if ok {
		var snap ProfileSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return ProfileSnapshot{}, false, fmt.Errorf("progression: decode queued %q: %w", name, err)
		}
		return snap, true, nil
	}
	return q.inner.Load(name)
}

// List writes everything queued (best effort) and lists the wrapped Store.
func (q *SaveQueue) List() ([]ProfileSnapshot, error) {
	_ = q.Flush()
	return q.inner.List()
}

// Delete drops any queued snapshot for name, waits for a write in flight, and deletes it from the wrapped Store. Background snapshots of name queued later are dropped until a synchronous Save creates the character again.
func (q *SaveQueue) Delete(name string) error {
	key := CanonicalName(name)
	q.mu.Lock()
	q.deleted[key] = true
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

// closureLocked returns key followed by every character linked to it through the group links of queued snapshots, keeping only characters with a queued snapshot or a write in flight.
func (q *SaveQueue) closureLocked(key string) []string {
	out := []string{key}
	for i := 0; i < len(out); i++ {
		item, ok := q.pending[out[i]]
		if !ok {
			continue
		}
		for _, k := range item.group {
			if slices.Contains(out, k) {
				continue
			}
			if _, queued := q.pending[k]; queued || q.inflight[k] {
				out = append(out, k)
			}
		}
	}
	return out
}

// blockedLocked reports whether any of keys has a write in flight or a held snapshot.
func (q *SaveQueue) blockedLocked(keys []string) bool {
	for _, k := range keys {
		if q.inflight[k] {
			return true
		}
		if item, ok := q.pending[k]; ok && q.heldLocked(k, item) {
			return true
		}
	}
	return false
}

// popLocked removes the queued snapshots of keys and returns the keys that had one with their snapshots.
func (q *SaveQueue) popLocked(keys []string) ([]string, []*queuedSave) {
	outKeys := make([]string, 0, len(keys))
	items := make([]*queuedSave, 0, len(keys))
	for _, k := range keys {
		if item, ok := q.pending[k]; ok {
			delete(q.pending, k)
			outKeys = append(outKeys, k)
			items = append(items, item)
		}
	}
	return outKeys, items
}

// flushKey writes key's queued snapshot (with its linked group) on the calling goroutine, after any write in flight for those characters and once no Hold delays them, until nothing is queued for key. It returns the first write error.
func (q *SaveQueue) flushKey(key string) error {
	if key == "" {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		keys := q.closureLocked(key)
		if q.blockedLocked(keys) {
			q.idle.Wait()
			continue
		}
		if _, ok := q.pending[key]; !ok {
			return nil
		}
		keys, items := q.popLocked(keys)
		if err := q.writeLocked(keys, items); err != nil {
			return err
		}
	}
}

// writeLocked writes items for keys (one Save, or one SaveBatch for a group) with q.mu released during the store call and records the outcome. The caller has removed items from pending and holds q.mu.
func (q *SaveQueue) writeLocked(keys []string, items []*queuedSave) error {
	for _, k := range keys {
		q.inflight[k] = true
	}
	q.mu.Unlock()
	snaps := make([]ProfileSnapshot, len(items))
	var err error
	for i, item := range items {
		if err = json.Unmarshal(item.raw, &snaps[i]); err != nil {
			break
		}
	}
	if err == nil {
		if bs, ok := q.inner.(BatchStore); ok && len(snaps) > 1 {
			err = bs.SaveBatch(snaps)
		} else {
			for _, s := range snaps {
				if err = q.inner.Save(s); err != nil {
					break
				}
			}
		}
	}
	q.mu.Lock()
	for _, k := range keys {
		delete(q.inflight, k)
	}
	if err == nil {
		q.saved += uint64(len(keys))
		for _, k := range keys {
			delete(q.failing, k)
		}
	} else {
		retryAt := time.Time{}
		for i, k := range keys {
			item := items[i]
			q.recordFailureLocked(k, err)
			item.attempts++
			if retryAt.IsZero() {
				retryAt = q.clock.Now().Add(q.backoff(item.attempts))
			}
			if newer, ok := q.pending[k]; ok {
				// A newer snapshot arrived during the write and supersedes this one; it inherits the backoff (so an outage is not hammered) and the group links.
				newer.attempts = item.attempts
				newer.retryAt = retryAt
				newer.group = mergeGroup(newer.group, k, item.group)
			} else {
				item.retryAt = retryAt
				q.pending[k] = item
				q.order = append(q.order, k)
			}
		}
	}
	for _, k := range keys {
		if _, queued := q.pending[k]; queued && !q.closed {
			// A retry or a snapshot that arrived during this write still needs the background writer.
			q.startLocked()
			break
		}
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

// nextLocked pops the oldest queued character that is ready to write, with its linked group. With nothing ready it returns the wait until the earliest retry, or a negative wait when nothing is waiting on a timer.
func (q *SaveQueue) nextLocked(now time.Time) ([]string, []*queuedSave, time.Duration) {
	wait := time.Duration(-1)
	seen := make(map[string]struct{}, len(q.pending))
	kept := q.order[:0]
	var pickKeys []string
	for _, key := range q.order {
		if _, dup := seen[key]; dup {
			continue
		}
		item, ok := q.pending[key]
		if !ok {
			continue // already written or deleted
		}
		seen[key] = struct{}{}
		if pickKeys == nil && !item.retryAt.After(now) {
			if group := q.closureLocked(key); !q.blockedLocked(group) {
				pickKeys = group
				continue
			}
		}
		kept = append(kept, key)
		if q.inflight[key] || q.heldLocked(key, item) {
			// A flushing caller is writing an older snapshot, or a Hold delays this one; writeLocked or Release restarts the writer when that ends.
			continue
		}
		if d := item.retryAt.Sub(now); d > 0 && (wait < 0 || d < wait) {
			wait = d
		}
	}
	clear(q.order[len(kept):])
	q.order = kept
	if pickKeys != nil {
		keys, items := q.popLocked(pickKeys)
		return keys, items, 0
	}
	return nil, nil, wait
}

// run is the background writer. It exits when nothing is ready or scheduled for retry, or once the queue is closed.
func (q *SaveQueue) run() {
	q.mu.Lock()
	for {
		keys, items, wait := q.nextLocked(q.clock.Now())
		if len(items) > 0 {
			_ = q.writeLocked(keys, items)
			continue
		}
		if wait < 0 || q.closed {
			q.running = false
			q.mu.Unlock()
			return
		}
		after := q.clock.After(wait)
		q.mu.Unlock()
		select {
		case <-q.wake:
		case <-after:
		}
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
