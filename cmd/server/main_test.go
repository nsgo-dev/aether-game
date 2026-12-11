//go:build !js

package main

import (
	"context"
	"crypto/tls"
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

// A public metrics listener carries the admin bearer token, so it must use the configured certificate; loopback scrapers keep plain HTTP.
func TestMetricsListenerUsesTLSWhenPublic(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if got := metricsTLSConfig("0.0.0.0:8081", cfg, logger); got != cfg {
		t.Fatal("a non-loopback metrics listener must use the TLS config")
	}
	if got := metricsTLSConfig("127.0.0.1:8081", cfg, logger); got != nil {
		t.Fatal("a loopback metrics listener stays plain HTTP")
	}
	if got := metricsTLSConfig("0.0.0.0:8081", nil, logger); got != nil {
		t.Fatal("without a certificate there is no TLS config")
	}
}
