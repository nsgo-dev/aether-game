//go:build !js

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// redactedValue replaces the value of every attribute that may carry a credential.
const redactedValue = "[REDACTED]"

// sensitiveKeyParts are matched case-insensitively against attribute keys; any match redacts the value.
var sensitiveKeyParts = []string{"token", "password", "passwd", "secret", "authorization", "session", "cookie", "credential"}

func sensitiveKey(key string) bool {
	k := strings.ToLower(key)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}

// redactAttr is the slog ReplaceAttr hook of every server logger: attributes whose key names a credential are replaced, and string values that carry a bearer credential are too, so a careless log call can never write a password, session token, join token or admin token.
func redactAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Value.Kind() == slog.KindGroup {
		return a
	}
	if sensitiveKey(a.Key) {
		return slog.String(a.Key, redactedValue)
	}
	if a.Value.Kind() == slog.KindString {
		if v := a.Value.String(); strings.Contains(strings.ToLower(v), "bearer ") {
			return slog.String(a.Key, redactedValue)
		}
	}
	return a
}

// safeDSN strips the password from a database URL so it can be logged.
func safeDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.User == nil {
		return dsn
	}
	if _, has := u.User.Password(); has {
		u.User = url.UserPassword(u.User.Username(), "REDACTED")
	}
	return u.String()
}

// parseLogLevel maps the -log-level flag to a slog level.
func parseLogLevel(s string) (slog.Level, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(strings.TrimSpace(s))); err != nil {
		return 0, fmt.Errorf("-log-level %q: want debug, info, warn or error", s)
	}
	return lvl, nil
}

// newLogger builds the server logger: JSON lines with -log-json, logfmt-style text otherwise, both with redactAttr.
func newLogger(w io.Writer, level slog.Level, jsonOut bool) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: redactAttr}
	if jsonOut {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

// logQueueSize is how many log records the server buffers between the goroutines that log (the Host, room and HTTP goroutines) and the one that writes them.
const logQueueSize = 4096

// asyncLogQueue moves log records off the goroutines that produce them: a stalled log sink (a full pipe, a slow terminal or collector) would otherwise block the Host goroutine inside a connection or join log call and stall every room behind it. When the queue is full a record is dropped and counted, and the writer reports the count with its next record.
type asyncLogQueue struct {
	mu      sync.RWMutex
	closed  bool
	ch      chan asyncLogEntry
	dropped atomic.Uint64
	done    chan struct{}
}

type asyncLogEntry struct {
	h slog.Handler
	r slog.Record
}

// asyncLogHandler is the slog.Handler side of an asyncLogQueue: each derived handler (With, WithGroup) keeps its own inner handler and shares the queue.
type asyncLogHandler struct {
	inner slog.Handler
	q     *asyncLogQueue
}

// newAsyncLogHandler wraps inner so logging never blocks on its writer. flush stops the writer after it wrote every queued record; records logged after flush are written synchronously.
func newAsyncLogHandler(inner slog.Handler, size int) (h slog.Handler, flush func()) {
	q := &asyncLogQueue{ch: make(chan asyncLogEntry, max(1, size)), done: make(chan struct{})}
	go q.run()
	var once sync.Once
	return &asyncLogHandler{inner: inner, q: q}, func() {
		once.Do(func() {
			q.mu.Lock()
			q.closed = true
			close(q.ch)
			q.mu.Unlock()
			<-q.done
		})
	}
}

func (q *asyncLogQueue) run() {
	defer close(q.done)
	for e := range q.ch {
		q.reportDropped(e.h)
		_ = e.h.Handle(context.Background(), e.r)
	}
}

// reportDropped writes how many records were dropped since the last report through h.
func (q *asyncLogQueue) reportDropped(h slog.Handler) {
	n := q.dropped.Swap(0)
	if n == 0 {
		return
	}
	r := slog.NewRecord(time.Now(), slog.LevelWarn, "log records dropped: the log writer fell behind", 0)
	r.AddAttrs(slog.String("event", "log.dropped"), slog.Uint64("count", n))
	_ = h.Handle(context.Background(), r)
}

func (h *asyncLogHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h *asyncLogHandler) Handle(ctx context.Context, r slog.Record) error {
	h.q.mu.RLock()
	defer h.q.mu.RUnlock()
	if h.q.closed {
		return h.inner.Handle(ctx, r)
	}
	select {
	case h.q.ch <- asyncLogEntry{h: h.inner, r: r.Clone()}:
	default:
		h.q.dropped.Add(1)
	}
	return nil
}

func (h *asyncLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &asyncLogHandler{inner: h.inner.WithAttrs(attrs), q: h.q}
}

func (h *asyncLogHandler) WithGroup(name string) slog.Handler {
	return &asyncLogHandler{inner: h.inner.WithGroup(name), q: h.q}
}

// discardLogger drops everything.
func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

func peerEventName(k netplay.PeerEventKind) string {
	switch k {
	case netplay.PeerJoined:
		return "connected"
	case netplay.PeerDropped:
		return "dropped"
	case netplay.PeerResumed:
		return "resumed"
	case netplay.PeerLeft:
		return "disconnected"
	}
	return fmt.Sprintf("event-%d", k)
}

// instrumentServer adds connection and recovered-panic logging to srv through the exported gameserver.Host hooks. pkg/server takes no logger of its own, so the dedicated server wraps the Host's OnEvent (keeping the server's own handler) and sets the Runner's OnPanic before Run starts.
func instrumentServer(srv *server.Server, transport string, logger *slog.Logger) {
	prev := srv.Host.OnEvent
	srv.Host.OnEvent = func(ev netplay.PeerEvent) {
		attrs := []any{"event", "conn." + peerEventName(ev.Kind), "transport", transport, "peer", uint64(ev.Peer)}
		if ev.Reason != "" {
			attrs = append(attrs, "reason", ev.Reason)
		}
		logger.Info("connection "+peerEventName(ev.Kind), attrs...)
		if prev != nil {
			prev(ev)
		}
	}
	if srv.Host.Runner != nil {
		srv.Host.Runner.OnPanic = func(p gameserver.Panic) gameserver.PanicAction {
			room := ""
			if p.Match != nil {
				room = p.Match.Name
			}
			logger.Error("recovered panic in room; the room stops, the server keeps running", "event", "room.panic", "transport", transport, "room", room, "tick", p.Tick, "panic", fmt.Sprint(p.Value), "stack", string(p.Stack))
			return gameserver.StopMatch
		}
	}
}

// presenceLogInterval is how often logPresence compares the online registry.
const presenceLogInterval = 2 * time.Second

// logPresence logs every character entering or leaving the game, and every room change, with its player name and room, by comparing the LiveOpsHub's online registry (kept by the rooms) every interval until ctx ends.
func logPresence(ctx context.Context, hub *sim.LiveOpsHub, every time.Duration, logger *slog.Logger) {
	if every <= 0 {
		every = presenceLogInterval
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	seen := map[string]sim.OnlinePlayer{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := map[string]sim.OnlinePlayer{}
		for _, p := range hub.OnlinePlayers() {
			now[p.Name] = p
			prev, was := seen[p.Name]
			switch {
			case !was:
				logger.Info("player online", "event", "player.online", "player", p.Name, "room", p.RoomTag, "zone", p.Zone, "level", p.Level)
			case prev.RoomTag != p.RoomTag:
				logger.Info("player changed room", "event", "player.room", "player", p.Name, "room", p.RoomTag, "from_room", prev.RoomTag, "zone", p.Zone)
			}
		}
		for name, p := range seen {
			if _, still := now[name]; !still {
				logger.Info("player offline", "event", "player.offline", "player", name, "room", p.RoomTag)
			}
		}
		seen = now
	}
}

// loggingJoinVerifier wraps the join-token check so every refused join is logged with the character name (never the token).
func loggingJoinVerifier(verify func(name, token string) error, logger *slog.Logger) func(name, token string) error {
	return func(name, token string) error {
		err := verify(name, token)
		if err != nil {
			logger.Warn("join refused: authentication failed", "event", "auth.join.failed", "player", name, "err", err.Error())
		} else {
			logger.Info("join authenticated", "event", "auth.join", "player", name)
		}
		return err
	}
}

// loggingJoinPrecheck wraps the cheap signature/expiry check that runs before the full join verification, so forged or expired tokens refused there are logged too (with the character name, never the token).
func loggingJoinPrecheck(check func(name, token string) error, logger *slog.Logger) func(name, token string) error {
	return func(name, token string) error {
		err := check(name, token)
		if err != nil {
			logger.Warn("join refused: invalid join token", "event", "auth.join.failed", "player", name, "stage", "precheck", "err", err.Error())
		}
		return err
	}
}
