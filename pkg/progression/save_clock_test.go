package progression

import (
	"sync"
	"testing"
	"time"
)

// fakeSaveClock is a manually advanced SaveClock.
type fakeSaveClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWaiter
}

type fakeWaiter struct {
	at time.Time
	ch chan time.Time
}

func newFakeSaveClock() *fakeSaveClock {
	return &fakeSaveClock{now: time.Unix(1_700_000_000, 0)}
}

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
	c.waiters = append(c.waiters, fakeWaiter{at: c.now.Add(d), ch: ch})
	return ch
}

// Waiters reports how many After channels have not fired yet.
func (c *fakeSaveClock) Waiters() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

// Advance moves the clock forward and fires every After channel that is due.
func (c *fakeSaveClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	kept := c.waiters[:0]
	for _, w := range c.waiters {
		if !w.at.After(c.now) {
			w.ch <- c.now
			continue
		}
		kept = append(kept, w)
	}
	c.waiters = kept
}

func TestSaveQueueBackoffFollowsInjectedClock(t *testing.T) {
	st := newRecordingStore()
	st.failLeft = 3
	q := NewSaveQueueWithBackoff(st, 20*time.Millisecond, 80*time.Millisecond)
	clock := newFakeSaveClock()
	q.SetClock(clock)
	q.Enqueue(ProfileSnapshot{Name: "Gale", Gold: 1})
	waitUntil(t, "first failure", func() bool { return q.Stats().Failures == 1 && clock.Waiters() >= 1 })
	// The retries wait 20, 40 and 80 ms of clock time; one tick short of each never retries.
	for i, wait := range []time.Duration{20 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond} {
		clock.Advance(wait - time.Millisecond)
		if got := q.Stats().Failures; got != uint64(i+1) {
			t.Fatalf("retry %d ran early: failures=%d", i+1, got)
		}
		clock.Advance(time.Millisecond)
		if i < 2 {
			waitUntil(t, "next failure", func() bool { return q.Stats().Failures == uint64(i+2) && clock.Waiters() >= 1 })
		}
	}
	waitUntil(t, "write succeeds", func() bool { return q.Stats().Saved == 1 })
	if q.Stats().Failures != 3 {
		t.Fatalf("failures = %d, want 3", q.Stats().Failures)
	}
}
