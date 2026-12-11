package auth

import (
	"sync"
	"time"
)

// RateLimiter allows at most Limit attempts per key inside a sliding Window. It is safe for concurrent use.
type RateLimiter struct {
	Limit  int
	Window time.Duration

	mu   sync.Mutex
	hits map[string][]time.Time
}

// NewRateLimiter returns a limiter allowing limit attempts per key per window.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{Limit: limit, Window: window, hits: make(map[string][]time.Time)}
}

// sweepThreshold bounds memory: once this many keys are tracked, every stale key is dropped on the next call.
const sweepThreshold = 4096

// Allow records an attempt for key at now and reports whether it is within the limit. Refused attempts are not recorded, so a client that keeps hammering is let back in once its earlier attempts age out of the window.
func (r *RateLimiter) Allow(key string, now time.Time) bool {
	if r == nil || r.Limit <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hits == nil {
		r.hits = make(map[string][]time.Time)
	}
	if len(r.hits) >= sweepThreshold {
		for k := range r.hits {
			if len(r.prune(k, now)) == 0 {
				delete(r.hits, k)
			}
		}
	}
	kept := r.prune(key, now)
	if len(kept) >= r.Limit {
		return false
	}
	r.hits[key] = append(kept, now)
	return true
}

// Blocked reports whether key already used up its Limit inside the window, without recording an attempt. Pair it with Allow to count only some outcomes (for example failed logins).
func (r *RateLimiter) Blocked(key string, now time.Time) bool {
	if r == nil || r.Limit <= 0 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hits == nil {
		return false
	}
	return len(r.prune(key, now)) >= r.Limit
}

// prune drops key's attempts older than Window and returns the rest; the caller holds mu.
func (r *RateLimiter) prune(key string, now time.Time) []time.Time {
	stamps := r.hits[key]
	kept := stamps[:0]
	for _, at := range stamps {
		if now.Sub(at) < r.Window {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(r.hits, key)
		return nil
	}
	r.hits[key] = kept
	return kept
}
