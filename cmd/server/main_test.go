//go:build !js

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// TestResolveSecretSources reads a secret from its flag, its file (trimmed) or its environment variable, in that order, and refuses a flag and a file together or an empty file.
func TestResolveSecretSources(t *testing.T) {
	env := func(k string) string {
		if k == envAuthSecret {
			return " from-env "
		}
		return ""
	}
	files := func(p string) ([]byte, error) {
		switch p {
		case "/run/secrets/auth":
			return []byte("from-file\n"), nil
		case "/run/secrets/empty":
			return []byte("\n"), nil
		}
		return nil, errors.New("no such file")
	}
	cases := []struct {
		value, path, want, err string
	}{
		{value: "from-flag", want: "from-flag"},
		{path: "/run/secrets/auth", want: "from-file"},
		{want: "from-env"},
		{value: "from-flag", path: "/run/secrets/auth", err: "both set"},
		{path: "/run/secrets/empty", err: "is empty"},
		{path: "/missing", err: "no such file"},
	}
	for _, tc := range cases {
		got, err := resolveSecret("-auth-secret", tc.value, tc.path, envAuthSecret, env, files)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%+v: want error %q, got %q %v", tc, tc.err, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%+v: got %q %v, want %q", tc, got, err, tc.want)
		}
	}
}

func TestDedicatedServerGracefulStartAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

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
		}, discardLogger())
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

// An account-protected server on a public WebSocket address refuses to start without an Origin allow-list (it only warned before); loopback, configured origins, disabled WebSockets and the explicit -allow-any-origin opt-out are accepted.
func TestOpenOriginsRefusedOnPublicAuthenticatedWebSocket(t *testing.T) {
	cases := []struct {
		name    string
		ws      string
		origins []string
		anyOK   bool
		refused bool
	}{
		{"all interfaces, no origins", ":8443", nil, false, true},
		{"public ip, no origins", "203.0.113.7:8443", nil, false, true},
		{"public with origins", ":8443", []string{"https://play.example.com"}, false, false},
		{"public, explicit any origin", ":8443", nil, true, false},
		{"loopback", "127.0.0.1:8443", nil, false, false},
		{"localhost", "localhost:8443", nil, false, false},
		{"websocket disabled", "", nil, false, false},
	}
	for _, tc := range cases {
		err := openOriginsRefusal(tc.ws, tc.origins, tc.anyOK)
		if (err != nil) != tc.refused {
			t.Errorf("%s: refusal=%v, want %v", tc.name, err, tc.refused)
		}
		if err != nil && !strings.Contains(err.Error(), "-allowed-origins is empty") {
			t.Errorf("%s: refusal must name the missing flag, got %v", tc.name, err)
		}
	}
}

// run itself refuses -auth-secret on a public -ws without -allowed-origins (it used to start with a warning).
func TestRunRefusesOpenOriginsWithAuthSecret(t *testing.T) {
	err := run(context.Background(), runConfig{
		wsAddr:      "0.0.0.0:0",
		authSecret:  "test-secret-0123456789abcdef-0123456789",
		behindProxy: true,
		serverCfg:   server.Config{RoomCapacity: 5, TickRate: sim.DefaultTickRate, HostStep: 2 * time.Millisecond},
	}, discardLogger())
	if err == nil || !strings.Contains(err.Error(), "-allowed-origins is empty") {
		t.Fatalf("expected refusal without -allowed-origins, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(ctx, runConfig{
		wsAddr:         "0.0.0.0:0",
		authSecret:     "test-secret-0123456789abcdef-0123456789",
		behindProxy:    true,
		allowAnyOrigin: true,
		serverCfg:      server.Config{RoomCapacity: 5, TickRate: sim.DefaultTickRate, HostStep: 2 * time.Millisecond},
	}, discardLogger()); err != nil {
		t.Fatalf("-allow-any-origin must start: %v", err)
	}
}

// Every unsafe public configuration is refused before anything listens, each with an error naming the fix.
func TestValidateConfigRefusesUnsafePublicConfigs(t *testing.T) {
	const secret = "a-long-enough-test-secret-of-32-bytes-or-more"
	const token = "an-admin-token-of-at-least-32-bytes-long"
	cases := []struct {
		name string
		rc   runConfig
		want string
	}{
		{"no transports", runConfig{}, "at least one of -ws or -udp"},
		{"no auth secret on a public ws", runConfig{wsAddr: ":8443", behindProxy: true}, "-allow-anonymous"},
		{"no auth secret on a public udp", runConfig{udpAddr: ":8444"}, "-allow-anonymous"},
		{"no auth secret on a public account API", runConfig{wsAddr: "127.0.0.1:8443", authAddr: ":8445", behindProxy: true}, "-allow-anonymous"},
		{"public metrics without admin token", runConfig{wsAddr: "127.0.0.1:8443", metricsAddr: ":8081"}, "without -admin-token"},
		{"public admin listener in plaintext", runConfig{wsAddr: "127.0.0.1:8443", metricsAddr: ":8081", adminToken: "t0ken"}, "-metrics"},
		{"plaintext public ws", runConfig{wsAddr: ":8443", authSecret: secret, allowedOrigins: []string{"https://play.example.com"}}, "plaintext"},
		{"plaintext public account API", runConfig{wsAddr: "127.0.0.1:8443", authAddr: ":8445", authSecret: secret}, "plaintext"},
		{"plaintext public anonymous dev ws", runConfig{wsAddr: ":8443", allowAnonymous: true}, "-behind-proxy"},
		{"empty origins on public authenticated ws", runConfig{wsAddr: ":8443", authSecret: secret, behindProxy: true}, "-allowed-origins is empty"},
		{"gm users without auth", runConfig{wsAddr: "127.0.0.1:8443", gmUsers: []string{"GM"}}, "-gm-users requires -auth-secret"},
		{"weak bcrypt", runConfig{wsAddr: "127.0.0.1:8443", authSecret: secret, bcryptCost: 4}, "-bcrypt-cost"},
		{"backup schedule without dir", runConfig{wsAddr: "127.0.0.1:8443", backupInterval: time.Hour}, "-backup-dir"},
		{"short auth secret on a public listener", runConfig{udpAddr: ":8444", authSecret: "short-secret"}, "-auth-secret is 12 bytes"},
		{"short admin token on public metrics", runConfig{wsAddr: "127.0.0.1:8443", metricsAddr: ":8081", adminToken: "t0ken", behindProxy: true}, "-admin-token is 5 bytes"},
	}
	for _, tc := range cases {
		err := validateConfig(tc.rc)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want refusal mentioning %q, got %v", tc.name, tc.want, err)
		}
	}

	ok := []struct {
		name string
		rc   runConfig
	}{
		{"loopback dev", runConfig{wsAddr: "127.0.0.1:8443", udpAddr: "127.0.0.1:8444", authAddr: "127.0.0.1:8445", metricsAddr: "127.0.0.1:8081"}},
		{"public behind a proxy", runConfig{wsAddr: ":8443", udpAddr: ":8444", authAddr: ":8445", metricsAddr: ":8081", adminToken: token, authSecret: secret, behindProxy: true, allowedOrigins: []string{"https://play.example.com"}}},
		{"public with TLS", runConfig{wsAddr: ":8443", authAddr: ":8445", authSecret: secret, tlsCert: "cert.pem", tlsKey: "key.pem", allowedOrigins: []string{"https://play.example.com"}}},
		{"public udp only", runConfig{udpAddr: ":8444", authSecret: secret}},
	}
	for _, tc := range ok {
		if err := validateConfig(tc.rc); err != nil {
			t.Errorf("%s: unexpected refusal: %v", tc.name, err)
		}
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
	wsAddr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runConfig{
			wsAddr: wsAddr,
			serverCfg: server.Config{
				RoomCapacity: 5,
				TickRate:     sim.DefaultTickRate,
				HostStep:     2 * time.Millisecond,
				Store:        store,
				Ops:          ops,
			},
		}, discardLogger())
	}()
	select {
	case <-store.loaded:
	case <-time.After(3 * time.Second):
		t.Fatal("run never loaded the persisted sanctions")
	}
	// ListSanctions returns before the hub attaches the store; a ban issued in between would be neither persisted nor kept. The listener opens after the attach, so wait for it.
	deadline := time.Now().Add(20 * time.Second)
	for {
		if c, err := net.DialTimeout("tcp", wsAddr, 100*time.Millisecond); err == nil {
			_ = c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run never opened its WebSocket listener")
		}
		time.Sleep(10 * time.Millisecond)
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
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if got := metricsTLSConfig("0.0.0.0:8081", cfg); got != cfg {
		t.Fatal("a non-loopback metrics listener must use the TLS config")
	}
	if got := metricsTLSConfig("127.0.0.1:8081", cfg); got != nil {
		t.Fatal("a loopback metrics listener stays plain HTTP")
	}
	if got := metricsTLSConfig("0.0.0.0:8081", nil); got != nil {
		t.Fatal("without a certificate there is no TLS config")
	}
}

func TestParseLogLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "WARN": slog.LevelWarn, "error": slog.LevelError} {
		got, err := parseLogLevel(in)
		if err != nil || got != want {
			t.Errorf("parseLogLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseLogLevel("loud"); err == nil {
		t.Error("an unknown level must be refused")
	}
}
