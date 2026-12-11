//go:build !js

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// localRoomHeadroom is how many rooms beyond one per bot the in-process server may open, so every dungeon bot can have its own instance next to the hub shards.
const localRoomHeadroom = 16

// newLocalServer starts an in-process dedicated server on a loopback WebSocket port, with a memory character store behind a write-behind save queue (as cmd/server runs it) and a room cap sized for clients bots. stop shuts it down, flushes the queue and returns Run's error.
func newLocalServer(ctx context.Context, clients int, hub bool) (srv *server.Server, wsURL string, stop func() error, err error) {
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		return nil, "", nil, fmt.Errorf("listen: %w", err)
	}
	saves := progression.NewSaveQueue(progression.NewMemoryStore())
	srv = server.New(ws, server.Config{
		TickRate:   sim.DefaultTickRate,
		Store:      saves,
		StartInHub: hub,
		MaxRooms:   clients + localRoomHeadroom,
		HostStep:   2 * time.Millisecond,
	})
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- srv.Run(runCtx) }()
	stop = func() error {
		cancel()
		runErr := <-done
		_ = ws.Close()
		if err := saves.Close(); err != nil && runErr == nil {
			runErr = err
		}
		return runErr
	}
	return srv, fmt.Sprintf("ws://%s", ws.Addr()), stop, nil
}

// runLocal runs the load test against a fresh in-process server, so the report carries the exact room tick and fan-out percentiles of the measured window and the save queue's health.
func runLocal(ctx context.Context, cfg loadConfig) (loadReport, error) {
	if cfg.authURL != "" {
		return loadReport{}, fmt.Errorf("-local runs an anonymous server; drop -auth-url")
	}
	srv, wsURL, stop, err := newLocalServer(ctx, cfg.clients, cfg.hub)
	if err != nil {
		return loadReport{}, err
	}
	cfg.wsURL = wsURL
	cfg.srv = srv
	cfg.metricsURL = ""
	rep, err := runLoadtest(ctx, cfg)
	if stopErr := stop(); stopErr != nil && err == nil && ctx.Err() == nil {
		err = fmt.Errorf("server: %w", stopErr)
	}
	return rep, err
}

// scrapeMetrics reads a remote server's /metrics (wired by cmd/server through server.RuntimeCollector and server.SaveQueueCollector) into rep: the room tick and snapshot fan-out quantiles since the server started, the live rooms by kind, and the save queue's pending gauge and failure counter.
func scrapeMetrics(ctx context.Context, url string, rep *loadReport) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	body := string(raw)
	seconds := func(name string) time.Duration {
		v, _ := metricValue(body, name)
		return time.Duration(v * float64(time.Second))
	}
	if n, ok := metricValue(body, "aether_room_tick_seconds_count"); ok {
		rep.TickSource = "metrics"
		rep.Tick = latencySummary{Count: int(n), P50: seconds(`aether_room_tick_seconds{quantile="0.5"}`), P95: seconds(`aether_room_tick_seconds{quantile="0.95"}`), P99: seconds(`aether_room_tick_seconds{quantile="0.99"}`)}
		rep.Fanout = latencySummary{P50: seconds(`aether_snapshot_fanout_seconds{quantile="0.5"}`), P95: seconds(`aether_snapshot_fanout_seconds{quantile="0.95"}`), P99: seconds(`aether_snapshot_fanout_seconds{quantile="0.99"}`)}
	}
	count := func(name string) int {
		v, _ := metricValue(body, name)
		return int(v)
	}
	rep.Rooms = server.RoomCounts{Standalone: count(`aether_rooms{kind="standalone"}`), Hub: count(`aether_rooms{kind="hub"}`), Instance: count(`aether_rooms{kind="instance"}`)}
	if pending, ok := metricValue(body, "aether_save_queue_pending"); ok {
		rep.SaveAvailable = true
		rep.SavePeak = int(pending)
		failures, _ := metricValue(body, "aether_save_write_failures_total")
		rep.SaveFailures = uint64(failures)
	}
	return nil
}
