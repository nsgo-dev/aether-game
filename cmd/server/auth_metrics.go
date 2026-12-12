//go:build !js

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
)

// authFailureEvents maps the log events of refused credentials to the kind label of aether_auth_failures_total: a join token refused by the game server (signature, expiry or ownership), a wrong account password at login, and a wrong current password on a password change.
var authFailureEvents = map[string]int{
	"auth.join.failed":     0,
	"auth.login.failed":    1,
	"auth.password.failed": 2,
}

var authFailureKinds = [...]string{"join", "login", "password"}

// authFailureCounter counts refused credentials by kind. The account service and the join verifiers already log every refusal with a structured event, so the counter observes the logger instead of threading a callback through pkg/auth.
type authFailureCounter struct {
	counts [len(authFailureKinds)]atomic.Uint64
}

// wrap returns a handler that counts auth failure records and passes every record inner accepts on to inner. Records at Warn and above reach the counter even when inner's level would drop them, so -log-level error does not hide failures from /metrics.
func (c *authFailureCounter) wrap(inner slog.Handler) slog.Handler {
	return &authCountingHandler{inner: inner, c: c}
}

// total returns the refused credentials of every kind.
func (c *authFailureCounter) total() uint64 {
	var n uint64
	for i := range c.counts {
		n += c.counts[i].Load()
	}
	return n
}

// collector exports the counts as aether_auth_failures_total{kind=...} for gameserver.Health.AddCollector. It writes the Prometheus text format by hand because gameserver offers no API for games to publish custom counters on /metrics (https://github.com/nsgo-dev/nsgo-game/issues/3901); switch to that registry once it exists.
func (c *authFailureCounter) collector() func(io.Writer) {
	return func(w io.Writer) {
		fmt.Fprintf(w, "# HELP aether_auth_failures_total Refused credentials: join tokens, account logins and password changes.\n# TYPE aether_auth_failures_total counter\n")
		for i, kind := range authFailureKinds {
			fmt.Fprintf(w, "aether_auth_failures_total{kind=%q} %d\n", kind, c.counts[i].Load())
		}
	}
}

type authCountingHandler struct {
	inner slog.Handler
	c     *authFailureCounter
}

func (h *authCountingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn || h.inner.Enabled(ctx, level)
}

func (h *authCountingHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key != "event" {
				return true
			}
			if i, ok := authFailureEvents[a.Value.String()]; ok {
				h.c.counts[i].Add(1)
			}
			return false
		})
	}
	if !h.inner.Enabled(ctx, r.Level) {
		return nil
	}
	return h.inner.Handle(ctx, r)
}

func (h *authCountingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &authCountingHandler{inner: h.inner.WithAttrs(attrs), c: h.c}
}

func (h *authCountingHandler) WithGroup(name string) slog.Handler {
	return &authCountingHandler{inner: h.inner.WithGroup(name), c: h.c}
}
