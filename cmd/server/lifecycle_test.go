//go:build !js

package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// dialPlayer connects a WebSocket client that quick-joins the open world as name.
func dialPlayer(t *testing.T, wsAddr, name string) *client.Session {
	t.Helper()
	tr, err := netplay.DialWebSocket("ws://"+wsAddr, nil)
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	sess := client.NewSession(tr, 1, client.Options{Name: name, Class: 2})
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

// stepSessions steps every session until cond holds or the deadline passes.
func stepSessions(t *testing.T, what string, timeout time.Duration, cond func() bool, sessions ...*client.Session) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, s := range sessions {
			_ = s.Step(protocol.Input{})
		}
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func scrape(t *testing.T, metricsAddr string) string {
	t.Helper()
	resp, err := http.Get("http://" + metricsAddr + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics = %d", resp.StatusCode)
	}
	return string(body)
}

// /metrics exports every operational series: players online, rooms by role, the tick duration histogram, snapshot bytes sent, the save queue depth and failures, the social queue depth, auth failures, anti-cheat flags and gold in circulation.
func TestMetricsScrapeExportsEveryOpsSeries(t *testing.T) {
	wsAddr, metricsAddr := freeAddr(t), freeAddr(t)
	startRun(t, runConfig{wsAddr: wsAddr, metricsAddr: metricsAddr, serverCfg: baseServerCfg(progression.NewMemoryStore())}, metricsAddr)
	amber := dialPlayer(t, wsAddr, "Amber")
	stepSessions(t, "Amber seated", 20*time.Second, amber.HasSnapshot, amber)

	var body string
	stepSessions(t, "a scrape counting Amber online with ticks and snapshots", 10*time.Second, func() bool {
		body = scrape(t, metricsAddr)
		return strings.Contains(body, "\naether_players_online 1\n") && !strings.Contains(body, "\naether_snapshot_bytes_sent_total 0\n") && !strings.Contains(body, "\naether_room_tick_duration_seconds_count 0\n") && !strings.Contains(body, "\naether_gold_holders 0\n")
	}, amber)
	for _, name := range []string{
		"aether_players_online ",
		`aether_rooms{kind="hub"} `,
		`aether_rooms{kind="instance"} `,
		"# TYPE aether_room_tick_duration_seconds histogram",
		`aether_room_tick_duration_seconds_bucket{le="0.033"} `,
		`aether_room_tick_duration_seconds_bucket{le="+Inf"} `,
		"aether_room_tick_duration_seconds_count ",
		"aether_snapshot_bytes_sent_total ",
		"aether_save_queue_pending ",
		"aether_save_write_failures_total ",
		"aether_social_queue_pending ",
		`aether_auth_failures_total{kind="join"} `,
		`aether_auth_failures_total{kind="login"} `,
		"aether_anticheat_flags_total ",
		"aether_gold_in_circulation ",
		"aether_instance_queue_waiting ",
	} {
		if !strings.Contains(body, name) {
			t.Errorf("/metrics is missing %q", name)
		}
	}
}

// Every refused credential is counted by kind even when the log level would drop the record.
func TestAuthFailureCounterCountsRefusedCredentials(t *testing.T) {
	c := &authFailureCounter{}
	var out bytes.Buffer
	logger := slog.New(c.wrap(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelError}))).With("service", "test")
	logger.Warn("login failed", "event", "auth.login.failed", "account", "a")
	logger.Warn("join refused", "event", "auth.join.failed", "player", "b")
	logger.Warn("password change refused", "event", "auth.password.failed")
	logger.Info("login", "event", "auth.login")
	logger.Warn("unrelated", "event", "save.error")
	if c.total() != 3 {
		t.Fatalf("auth failures = %d, want 3", c.total())
	}
	if out.Len() != 0 {
		t.Fatalf("records below the configured level must still be dropped, got %q", out.String())
	}
	var metrics bytes.Buffer
	c.collector()(&metrics)
	for _, want := range []string{`aether_auth_failures_total{kind="join"} 1`, `aether_auth_failures_total{kind="login"} 1`, `aether_auth_failures_total{kind="password"} 1`} {
		if !strings.Contains(metrics.String(), want) {
			t.Fatalf("collector output %q is missing %q", metrics.String(), want)
		}
	}
}

// SIGTERM (ctx ending) drains the server: /readyz turns 503, new logins are refused, online players get a countdown notice, and once the countdown ends every dirty profile is flushed within the 10 s bound and run returns nil (exit status 0).
func TestGracefulShutdownCountsDownRefusesJoinsAndFlushesDirtyProfiles(t *testing.T) {
	store := progression.NewMemoryStore()
	wsAddr, metricsAddr := freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const countdown = 2 * time.Second
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, runConfig{wsAddr: wsAddr, metricsAddr: metricsAddr, shutdownCountdown: countdown, serverCfg: baseServerCfg(store)}, discardLogger())
	}()
	stepSessions(t, "server listening", 20*time.Second, func() bool {
		resp, err := http.Get("http://" + metricsAddr + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	})

	keeper := dialPlayer(t, wsAddr, "Keeper")
	stepSessions(t, "Keeper seated", 20*time.Second, keeper.HasSnapshot, keeper)
	// A change that only marks the profile dirty; the autosave interval has not necessarily passed when the shutdown starts.
	if err := keeper.SendCommand(protocol.Command{Kind: protocol.CmdSetHairColor, Arg: 5}); err != nil {
		t.Fatal(err)
	}
	stepSessions(t, "hair color applied", 10*time.Second, func() bool {
		prof, ok := keeper.Profile()
		return ok && protocol.RenderNotice(prof.LastNotice) == "已更换发色"
	}, keeper)

	cancel() // what SIGTERM does through signal.NotifyContext
	stopAt := time.Now()
	stepSessions(t, "countdown notice", countdown, func() bool {
		return hasChatText(keeper, "秒后停机维护")
	}, keeper)
	resp, err := http.Get("http://" + metricsAddr + "/readyz")
	if err != nil {
		t.Fatalf("readyz: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("readyz = %d while draining, want 503", resp.StatusCode)
	}
	late := dialPlayer(t, wsAddr, "Latecomer")
	stepSessions(t, "late login refused", countdown, func() bool {
		_, rejected := late.JoinRejected()
		return rejected
	}, keeper, late)
	if rej, _ := late.JoinRejected(); rej.Reason != server.DrainJoinReason {
		t.Fatalf("late login reject = %+v, want the drain reason", rej)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run = %v, want a clean exit", err)
		}
	case <-time.After(countdown + defaultShutdownFlushTimeout + 5*time.Second):
		t.Fatal("run did not return within the countdown plus the flush bound")
	}
	if took := time.Since(stopAt); took < countdown {
		t.Fatalf("rooms stopped %v after SIGTERM, before the %v countdown ended", took, countdown)
	}
	snap, ok, err := store.Load("Keeper")
	if err != nil || !ok {
		t.Fatalf("Keeper's save: ok=%v err=%v", ok, err)
	}
	if snap.Appearance.HairColor != 5 {
		t.Fatalf("saved hair color = %d, want the dirty change (5) flushed at shutdown", snap.Appearance.HairColor)
	}
}

func hasChatText(s *client.Session, part string) bool {
	for _, m := range s.ChatLog() {
		if m.System && strings.Contains(m.Text, part) {
			return true
		}
	}
	return false
}
