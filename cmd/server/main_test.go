//go:build !js

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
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

// An account-protected server on a public WebSocket address must warn when no Origin allow-list is configured; loopback, configured origins, and disabled WebSockets stay quiet.
func TestOpenOriginsWarningOnPublicAuthenticatedWebSocket(t *testing.T) {
	cases := []struct {
		name    string
		ws      string
		origins []string
		want    bool
	}{
		{"all interfaces, no origins", ":8443", nil, true},
		{"public ip, no origins", "203.0.113.7:8443", nil, true},
		{"public with origins", ":8443", []string{"https://play.example.com"}, false},
		{"loopback", "127.0.0.1:8443", nil, false},
		{"localhost", "localhost:8443", nil, false},
		{"websocket disabled", "", nil, false},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		got := warnOpenOrigins(tc.ws, tc.origins, log.New(&buf, "", 0))
		if got != tc.want {
			t.Errorf("%s: warned=%v, want %v", tc.name, got, tc.want)
		}
		if logged := strings.Contains(buf.String(), "WARNING: -auth-secret is set but -allowed-origins is empty"); logged != tc.want {
			t.Errorf("%s: logged=%v (%q), want %v", tc.name, logged, buf.String(), tc.want)
		}
	}
}

// run itself emits the warning when -auth-secret is set on a public -ws without -allowed-origins.
func TestRunWarnsAboutOpenOriginsWithAuthSecret(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var buf syncBuffer
	logger := log.New(&buf, "", 0)
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runConfig{
			wsAddr:     "0.0.0.0:0",
			authSecret: "test-secret-0123456789abcdef",
			serverCfg: server.Config{
				RoomCapacity: 5,
				TickRate:     sim.DefaultTickRate,
				HostStep:     2 * time.Millisecond,
			},
		}, logger)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(buf.String(), "-allowed-origins is empty") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(buf.String(), "-allowed-origins is empty") {
		t.Fatalf("expected open-origins warning, log:\n%s", buf.String())
	}
}

// slowSanctionStore delays every sanction write, standing in for a slow database, and reports when run has loaded the persisted sanctions.
type slowSanctionStore struct {
	*progression.MemoryStore
	loaded chan struct{}
	once   sync.Once
}

func (s *slowSanctionStore) ListSanctions() ([]progression.Sanction, error) {
	defer s.once.Do(func() { close(s.loaded) })
	return s.MemoryStore.ListSanctions()
}

func (s *slowSanctionStore) SaveSanction(sn progression.Sanction) error {
	time.Sleep(300 * time.Millisecond)
	return s.MemoryStore.SaveSanction(sn)
}

// A ban issued right before shutdown must reach the store before run returns, even though sanction writes happen on a background writer.
func TestRunFlushesPendingSanctionsOnShutdown(t *testing.T) {
	store := &slowSanctionStore{MemoryStore: progression.NewMemoryStore(), loaded: make(chan struct{})}
	ops := sim.NewLiveOpsHub()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runConfig{
			wsAddr: "127.0.0.1:0",
			serverCfg: server.Config{
				RoomCapacity: 5,
				TickRate:     sim.DefaultTickRate,
				HostStep:     2 * time.Millisecond,
				Store:        store,
				Ops:          ops,
			},
		}, log.New(io.Discard, "", 0))
	}()
	select {
	case <-store.loaded:
	case <-time.After(3 * time.Second):
		t.Fatal("run never loaded the persisted sanctions")
	}
	ops.BanPlayer("Griefer", "spam", 60)
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server shutdown")
	}
	list, err := store.MemoryStore.ListSanctions()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Target != "Griefer" {
		t.Fatalf("expected the ban to be persisted before run returned, got %+v", list)
	}
}

// syncBuffer is a bytes.Buffer safe for the server goroutine's logger and the test's reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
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
