package auth_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
)

func TestErrorMessages(t *testing.T) {
	if got := (&auth.APIError{Status: 503}).Error(); !strings.Contains(got, "503") {
		t.Fatalf("APIError without a message = %q, want the HTTP status", got)
	}
	if got := (&auth.APIError{Status: 400, Message: "账号已存在"}).Error(); got != "账号已存在" {
		t.Fatalf("APIError message = %q", got)
	}
	_, err := auth.NormalizeAccountName("a")
	var ve *auth.ValidationError
	if !errors.As(err, &ve) || ve.Error() != ve.Message || ve.Message == "" {
		t.Fatalf("a 1-letter account name: %v, want a ValidationError with its message", err)
	}
}

func TestRateLimiterDisabledAndBlocked(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var nilLimiter *auth.RateLimiter
	if !nilLimiter.Allow("k", now) || nilLimiter.Blocked("k", now) {
		t.Fatal("a nil limiter must allow everything")
	}
	off := auth.NewRateLimiter(0, time.Minute)
	for range 10 {
		if !off.Allow("k", now) {
			t.Fatal("a zero limit disables limiting")
		}
	}
	// A zero-value limiter (no map yet) is usable.
	zero := &auth.RateLimiter{Limit: 1, Window: time.Minute}
	if zero.Blocked("k", now) {
		t.Fatal("an unused key is not blocked")
	}
	if !zero.Allow("k", now) || zero.Allow("k", now) || !zero.Blocked("k", now) {
		t.Fatal("the second attempt inside the window must be refused and the key blocked")
	}
	if zero.Blocked("k", now.Add(time.Minute)) || !zero.Allow("k", now.Add(time.Minute)) {
		t.Fatal("the key must be let back in once its attempt ages out")
	}
}

func TestRateLimiterSweepsStaleKeys(t *testing.T) {
	rl := auth.NewRateLimiter(1, time.Second)
	now := time.Unix(1_700_000_000, 0)
	for i := range 4096 {
		rl.Allow(fmt.Sprintf("ip-%d", i), now)
	}
	// Past the window every tracked key is stale: the next call sweeps them, and an old key starts fresh.
	later := now.Add(2 * time.Second)
	if !rl.Allow("ip-new", later) || !rl.Allow("ip-1", later) {
		t.Fatal("stale keys must not keep blocking after the sweep")
	}
	if rl.Allow("ip-1", later) {
		t.Fatal("the swept limiter must still enforce the limit")
	}
}
