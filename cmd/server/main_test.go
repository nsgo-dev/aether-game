//go:build !js

package main

import (
	"context"
	"io"
	"log"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

func TestDedicatedServerGracefulStartAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	logger := log.New(io.Discard, "", 0)

	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runConfig{
			wsAddr:      "127.0.0.1:0",
			udpAddr:     "127.0.0.1:0",
			metricsAddr: "127.0.0.1:0",
			serverCfg: server.Config{
				RoomCapacity: 5,
				TickRate:     sim.DefaultTickRate,
				HostStep:     2 * time.Millisecond,
			},
		}, logger)
	}()

	time.Sleep(60 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("server returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for server shutdown")
	}
}
