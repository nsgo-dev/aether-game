//go:build !js

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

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
		duration: 1200 * time.Millisecond,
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
}
