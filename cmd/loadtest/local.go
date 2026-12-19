//go:build !js

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// localRoomHeadroom is how many rooms beyond one per bot the in-process server may open, so every dungeon bot can have its own instance next to the hub shards.
const localRoomHeadroom = 16

// localServer is an in-process dedicated server with its account service, wired as cmd/server wires them with -auth-secret.
type localServer struct {
	srv     *server.Server
	wsURL   string
	authURL string
	stop    func() error
}

type localStore interface {
	progression.Store
	progression.AccountStore
}

// newLocalServer starts both services on loopback with one account and character store. The caller owns the store. Stop shuts down the services and flushes the write-behind queue before the caller closes the database.
func newLocalServer(ctx context.Context, clients int, hub bool, bcryptCost int, store localStore) (*localServer, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("auth secret: %w", err)
	}
	secret := hex.EncodeToString(key)
	saves := progression.NewSaveQueue(store)
	limit := max(1000, 4*clients)
	svc := &auth.Service{
		Secret:          secret,
		Accounts:        store,
		Profiles:        saves,
		BcryptCost:      bcryptCost,
		Limiter:         auth.NewRateLimiter(limit, time.Minute),
		AccountLimiter:  auth.NewRateLimiter(limit, time.Minute),
		RegisterLimiter: auth.NewRateLimiter(limit, time.Minute),
	}
	authLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = saves.Close()
		return nil, fmt.Errorf("listen auth: %w", err)
	}
	api := &http.Server{Handler: svc.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = api.Serve(authLn) }()

	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		_ = api.Close()
		_ = saves.Close()
		return nil, fmt.Errorf("listen: %w", err)
	}
	srv := server.New(ws, server.Config{
		TickRate:          sim.DefaultTickRate,
		Store:             saves,
		StartInHub:        hub,
		MaxRooms:          clients + localRoomHeadroom,
		HostStep:          2 * time.Millisecond,
		RequireAuth:       true,
		AuthVerify:        auth.JoinVerifier(secret, store, time.Now),
		AuthPrecheck:      auth.JoinTokenPrecheck(secret, time.Now),
		AccountCharacters: auth.AccountCharacters(store),
	})
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- srv.Run(runCtx) }()
	stop := func() error {
		cancel()
		runErr := <-done
		_ = ws.Close()
		_ = api.Close()
		if err := saves.Close(); err != nil && runErr == nil {
			runErr = err
		}
		return runErr
	}
	return &localServer{srv: srv, wsURL: fmt.Sprintf("ws://%s", ws.Addr()), authURL: "http://" + authLn.Addr().String(), stop: stop}, nil
}

// runLocal runs the load test against a fresh in-process server and account service: every bot registers its account, creates its character and joins with the join token, and the report carries the exact room tick and fan-out percentiles of the measured window and the save queue's health.
func runLocal(ctx context.Context, cfg loadConfig) (loadReport, error) {
	return runLocalWithStore(ctx, cfg, progression.NewMemoryStore())
}

func runLocalWithStore(ctx context.Context, cfg loadConfig, store localStore) (loadReport, error) {
	if cfg.authURL != "" {
		return loadReport{}, fmt.Errorf("-local starts its own account service; drop -auth-url")
	}
	local, err := newLocalServer(ctx, cfg.clients, cfg.hub, cfg.bcryptCost, store)
	if err != nil {
		return loadReport{}, err
	}
	srv, stop := local.srv, local.stop
	cfg.wsURL = local.wsURL
	cfg.authURL = local.authURL
	if cfg.accountPrefix == "" {
		cfg.accountPrefix = "loadbot"
	}
	if cfg.password == "" {
		cfg.password = "loadbot-password"
	}
	cfg.srv = srv
	cfg.metricsURL = ""
	rep, err := runLoadtest(ctx, cfg)
	if stopErr := stop(); stopErr != nil {
		err = errors.Join(err, fmt.Errorf("server: %w", stopErr))
	}
	return rep, errors.Join(err, ctx.Err())
}

// Only track fields that cannot decrease while these bots play. The server can advance further than the last profile received before disconnect.
type botProgress struct {
	name                      string
	class                     uint8
	level                     uint16
	xp, clears, played, kills uint32
}

func observedProgress(name string, class uint8, p protocol.ProfileUpdate) botProgress {
	b := botProgress{name: name, class: class, level: p.Level, xp: p.XP, clears: p.Clears}
	if a := p.Achievements; a != nil {
		b.played, b.kills = a.Stats.PlayTimeSec, a.Stats.TotalKills
	}
	return b
}

func (b botProgress) verify(store localStore, account string) error {
	if b.name == "" {
		return errors.New("missing client profile")
	}
	acct, ok, err := store.LoadAccount(account)
	if err != nil {
		return err
	}
	if !ok || !slices.Contains(acct.Characters, progression.CanonicalName(b.name)) {
		return errors.New("missing character ownership")
	}
	p, ok, err := store.Load(b.name)
	if err != nil {
		return err
	}
	if !ok || p.Name != b.name || p.Class != b.class {
		return errors.New("missing or mismatched character")
	}
	st := p.Achievements.Stats
	if st.PlayTimeSec == 0 {
		return errors.New("no recorded play time, allow at least one second of gameplay per bot")
	}
	if p.Level < int(b.level) || (p.Level == int(b.level) && p.XP < int(b.xp)) || p.Clears < int(b.clears) || st.PlayTimeSec < b.played || st.TotalKills < b.kills {
		return errors.New("saved progress is behind the last client profile")
	}
	return nil
}

// Always create an isolated database. Close every writer before reading through a new connection so a cached or queued profile cannot satisfy this check.
func runLocalSQLite(ctx context.Context, cfg loadConfig) (rep loadReport, err error) {
	dir, err := os.MkdirTemp("", "aether-loadtest-")
	if err != nil {
		return rep, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	path := filepath.Join(dir, "aether.db")
	store, err := progression.OpenSQLiteStore(path)
	if err != nil {
		return rep, err
	}
	if cfg.accountPrefix == "" {
		cfg.accountPrefix = "loadbot"
	}
	cfg.verifiedProgress = make([]botProgress, max(1, cfg.clients))
	rep, err = runLocalWithStore(ctx, cfg, store)
	if err = errors.Join(err, store.Close()); err != nil {
		return rep, err
	}
	reopened, err := progression.OpenSQLiteStore(path)
	if err != nil {
		return rep, err
	}
	rep.SQLiteExpected = len(cfg.verifiedProgress)
	var first error
	for i, b := range cfg.verifiedProgress {
		if checkErr := b.verify(reopened, fmt.Sprintf("%s%d", cfg.accountPrefix, i)); checkErr != nil {
			if first == nil {
				first = fmt.Errorf("bot %d: %w", i, checkErr)
			}
			continue
		}
		rep.SQLiteVerified++
	}
	if first != nil {
		rep.Breaches = append(rep.Breaches, fmt.Sprintf("SQLite reopen failed for %d characters, first failure: %v", rep.SQLiteExpected-rep.SQLiteVerified, first))
	}
	return rep, reopened.Close()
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
