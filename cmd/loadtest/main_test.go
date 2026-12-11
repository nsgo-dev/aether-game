//go:build !js

package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestMultiRoomConcurrentWebSocketLoadtest(t *testing.T) {
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()

	srv := server.New(ws, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		FillBots:     false,
		Store:        progression.NewMemoryStore(),
		HostStep:     2 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-srvDone
	}()

	rep, err := runLoadtest(ctx, loadConfig{
		wsURL:    fmt.Sprintf("ws://%s", ws.Addr()),
		clients:  9,
		rooms:    3,
		duration: 3000 * time.Millisecond,
		rate:     sim.DefaultTickRate,
	})
	if err != nil {
		t.Fatalf("runLoadtest: %v", err)
	}
	if rep.Errors != 0 {
		t.Fatalf("expected 0 errors, got %d", rep.Errors)
	}
	if rep.ClientsConnected != 9 {
		t.Fatalf("connected = %d, want 9", rep.ClientsConnected)
	}
	if rep.TotalProfiles != 9 {
		t.Fatalf("profiles received = %d, want 9", rep.TotalProfiles)
	}
	if rep.MinClientSnaps < 10 {
		t.Fatalf("min snapshots per client = %d, want >= 10 (total=%d avgMs=%.1f)",
			rep.MinClientSnaps, rep.TotalSnapshots, rep.AvgSnapshotMs)
	}
	if rep.SnapshotBytes <= 0 || rep.BytesPerPeer <= 0 || rep.AvgSnapshotBytes <= 0 {
		t.Fatalf("snapshot size stats = %d bytes, %.0f per peer, %.0f per snapshot; want them measured", rep.SnapshotBytes, rep.BytesPerPeer, rep.AvgSnapshotBytes)
	}
}

// A hub-mode round against a server that requires join tokens: every bot registers its account, creates its character, joins with the token and quick-joins the open-world hub shard.
func TestHubLoadtestLogsInThroughTheAccountAPI(t *testing.T) {
	const secret = "loadtest-secret"
	store := progression.NewMemoryStore()
	svc := &auth.Service{
		Secret:   secret,
		Accounts: store,
		Profiles: store,
		// bcrypt.MinCost keeps account creation fast under -race.
		BcryptCost: 4,
		Limiter:    auth.NewRateLimiter(1000, time.Minute),
	}
	api := httptest.NewServer(svc.Handler())
	defer api.Close()

	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()
	srv := server.New(ws, server.Config{
		TickRate:          sim.DefaultTickRate,
		Store:             store,
		HostStep:          2 * time.Millisecond,
		StartInHub:        true,
		RequireAuth:       true,
		AuthVerify:        auth.JoinVerifier(secret, store, time.Now),
		AccountCharacters: auth.AccountCharacters(store),
	})
	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-srvDone
	}()

	cfg := loadConfig{
		wsURL:         fmt.Sprintf("ws://%s", ws.Addr()),
		clients:       6,
		duration:      2000 * time.Millisecond,
		rate:          sim.DefaultTickRate,
		hub:           true,
		authURL:       api.URL,
		accountPrefix: "loadbot",
		password:      "loadbot-password",
	}
	rep, err := runLoadtest(ctx, cfg)
	if err != nil {
		t.Fatalf("runLoadtest: %v", err)
	}
	if rep.Errors != 0 || rep.ClientsConnected != cfg.clients || rep.TotalProfiles != int64(cfg.clients) {
		t.Fatalf("hub round: errors=%d connected=%d profiles=%d, want 0/%d/%d", rep.Errors, rep.ClientsConnected, rep.TotalProfiles, cfg.clients, cfg.clients)
	}
	if rep.MinClientSnaps < 5 || rep.BytesPerPeer <= 0 {
		t.Fatalf("hub round: min snapshots %d, %.0f bytes per peer; want snapshots flowing", rep.MinClientSnaps, rep.BytesPerPeer)
	}
	hubs := 0
	for _, info := range srv.Rooms.List() {
		if info.Label["kind"] == "hub" {
			hubs++
		} else {
			t.Fatalf("hub mode created a non-hub room %+v", info)
		}
	}
	if hubs != 1 {
		t.Fatalf("hub mode used %d hub shards, want every bot in one", hubs)
	}

	// A second round reuses the existing accounts and characters (login instead of register).
	cfg.duration = 500 * time.Millisecond
	if rep, err = runLoadtest(ctx, cfg); err != nil || rep.Errors != 0 {
		t.Fatalf("second round with existing accounts: err=%v errors=%d", err, rep.Errors)
	}

	// Without a token the server refuses the bots.
	cfg.authURL = ""
	if rep, err = runLoadtest(ctx, cfg); err != nil || rep.ClientsConnected != 0 {
		t.Fatalf("anonymous round against an auth server: err=%v connected=%d, want nobody seated", err, rep.ClientsConnected)
	}
}
