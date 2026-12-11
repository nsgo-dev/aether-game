//go:build !js

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/gameserver"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
