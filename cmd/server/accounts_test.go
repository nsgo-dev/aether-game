//go:build !js

package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// freeAddr reserves a loopback port and releases it for the server under test to bind.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// startRun runs the dedicated server with rc until the test ends and waits until addr accepts TCP connections.
func startRun(t *testing.T, rc runConfig, waitAddr string) {
	t.Helper()
	startRunLogged(t, rc, waitAddr, discardLogger())
}

// startRunLogged is startRun with the server writing its logs to logger.
func startRunLogged(t *testing.T, rc runConfig, waitAddr string, logger *slog.Logger) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- run(ctx, rc, logger) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-errCh:
		case <-time.After(5 * time.Second):
			t.Error("server did not stop")
		}
	})
	// Startup loads the data bundle and builds every room; under -race on a loaded build host that can take several seconds.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("server exited early: %v", err)
		default:
		}
		if c, err := net.DialTimeout("tcp", waitAddr, 100*time.Millisecond); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server never listened on %s", waitAddr)
}

func baseServerCfg(store progression.Store) server.Config {
	return server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
		Store:        store,
	}
}

// joinOutcome dials the WebSocket server and reports whether a Join with token is welcomed (nil) or rejected (the reason).
func joinOutcome(t *testing.T, wsAddr, name, token string) error {
	t.Helper()
	tr, err := netplay.DialWebSocket("ws://"+wsAddr, nil)
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	sess := client.NewSession(tr, 1, client.Options{Room: "auth-room", Name: name, AuthToken: token})
	defer sess.Close()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := sess.Step(protocol.Input{}); err != nil {
			t.Fatalf("Step: %v", err)
		}
		if _, ok := sess.Welcome(); ok {
			return nil
		}
		if rej, ok := sess.JoinRejected(); ok {
			return errors.New(rej.Reason)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no join reply for %q", name)
	return nil
}

func TestRunRefusesAnonymousNonLoopbackUnlessAllowed(t *testing.T) {
	for _, rc := range []runConfig{
		{wsAddr: ":0"},
		{wsAddr: "127.0.0.1:0", udpAddr: ":0"},
		{wsAddr: "127.0.0.1:0", authAddr: "0.0.0.0:0"},
	} {
		err := run(context.Background(), rc, discardLogger())
		if err == nil || !strings.Contains(err.Error(), "-allow-anonymous") {
			t.Fatalf("%+v: expected refusal without -auth-secret, got %v", rc, err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Public plaintext listeners now also need -behind-proxy (or TLS), and a public authenticated WebSocket an Origin allow-list.
	if err := run(ctx, runConfig{wsAddr: ":0", allowAnonymous: true, behindProxy: true}, discardLogger()); err != nil {
		t.Fatalf("-allow-anonymous must start the dev server: %v", err)
	}
	if err := run(ctx, runConfig{wsAddr: ":0", authSecret: "s3cret-at-least-thirty-two-bytes-long", behindProxy: true, allowedOrigins: []string{"https://play.example.com"}}, discardLogger()); err != nil {
		t.Fatalf("an authenticated server may listen publicly: %v", err)
	}
}

// TestMakefileRunServerFlagsStart guards the documented quickstart: the flags in the Makefile's run-server target must pass run()'s startup checks.
func TestMakefileRunServerFlagsStart(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	var line string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.Contains(l, "go run ./cmd/server") {
			line = l
			break
		}
	}
	if line == "" {
		t.Fatal("run-server target not found")
	}
	fields := strings.Fields(line)
	rc := runConfig{}
	for i := 0; i < len(fields); i++ {
		switch fields[i] {
		case "-ws":
			rc.wsAddr = fields[i+1]
		case "-udp":
			rc.udpAddr = fields[i+1]
		case "-metrics":
			rc.metricsAddr = fields[i+1]
		case "-auth-addr":
			rc.authAddr = fields[i+1]
		case "-allow-anonymous":
			rc.allowAnonymous = true
		}
	}
	// Bind ephemeral ports instead of the fixed quickstart ports; only the loopback/anonymous decisions matter here.
	port0 := func(addr string) string {
		if addr == "" {
			return ""
		}
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			t.Fatalf("bad address %q in Makefile: %v", addr, err)
		}
		return net.JoinHostPort(host, "0")
	}
	if !isLoopbackAddr(rc.metricsAddr) {
		t.Fatalf("make run-server exposes metrics on %q without -admin-token", rc.metricsAddr)
	}
	rc.wsAddr, rc.udpAddr, rc.metricsAddr, rc.authAddr = port0(rc.wsAddr), port0(rc.udpAddr), port0(rc.metricsAddr), port0(rc.authAddr)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(ctx, rc, discardLogger()); err != nil {
		t.Fatalf("make run-server flags must start: %v", err)
	}
}

func TestAccountChainRegisterLoginCreateAndJoin(t *testing.T) {
	store := progression.NewMemoryStore()
	wsAddr, authAddr, metricsAddr := freeAddr(t), freeAddr(t), freeAddr(t)
	startRun(t, runConfig{
		wsAddr:      wsAddr,
		authAddr:    authAddr,
		metricsAddr: metricsAddr,
		authSecret:  "chain-secret",
		serverCfg:   baseServerCfg(store),
	}, authAddr)

	ctx := context.Background()
	api := auth.NewClient("http://" + authAddr)
	info, err := api.Info(ctx)
	if err != nil || info.Anonymous {
		t.Fatalf("info = %+v, %v; want authenticated server", info, err)
	}
	alice, err := api.Register(ctx, "Alice@Example.com", "correct horse")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if alice.Account != "alice@example.com" || alice.Session == "" || len(alice.Characters) != 0 {
		t.Fatalf("register response = %+v", alice)
	}
	if _, err := api.Login(ctx, "alice@example.com", "wrong password"); err == nil {
		t.Fatal("login with a wrong password must fail")
	}
	alice, err = api.Login(ctx, "ALICE@example.com", "correct horse")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	ch, err := api.CreateCharacter(ctx, alice.Session, auth.CreateCharacterRequest{Name: "星澜客", Class: 1, Gender: 1})
	if err != nil {
		t.Fatalf("create character: %v", err)
	}
	if ch.JoinToken == "" || ch.Profile.Name != "星澜客" || ch.Profile.Class != 1 {
		t.Fatalf("created character = %+v", ch)
	}
	if owner, ok, _ := store.CharacterOwner("星澜客"); !ok || owner != "alice@example.com" {
		t.Fatalf("character must be bound to alice, owner=%q ok=%v", owner, ok)
	}
	roster, err := api.Characters(ctx, alice.Session)
	if err != nil || len(roster) != 1 || roster[0].Profile.Name != "星澜客" {
		t.Fatalf("roster = %+v, %v", roster, err)
	}

	bob, err := api.Register(ctx, "bob", "hunter2hunter2")
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	if _, err := api.CreateCharacter(ctx, bob.Session, auth.CreateCharacterRequest{Name: "星澜客"}); err == nil {
		t.Fatal("a character name owned by another account must not be claimable")
	}
	bobChar, err := api.CreateCharacter(ctx, bob.Session, auth.CreateCharacterRequest{Name: "Bobby"})
	if err != nil {
		t.Fatalf("create bob character: %v", err)
	}

	if err := joinOutcome(t, wsAddr, "星澜客", roster[0].JoinToken); err != nil {
		t.Fatalf("owner's join token must be welcomed: %v", err)
	}
	if err := joinOutcome(t, wsAddr, "星澜客", bobChar.JoinToken); err == nil {
		t.Fatal("bob's token must not open alice's character")
	}
	if err := joinOutcome(t, wsAddr, "星澜客", ""); err == nil {
		t.Fatal("a join without a token must be rejected on an authenticated server")
	}
	// A token whose account no longer owns the character (deleted and re-registered by someone else) must stop working.
	forged := auth.SignJoinToken("chain-secret", "bob", "星澜客", time.Now().Add(time.Hour).Unix())
	if err := joinOutcome(t, wsAddr, "星澜客", forged); err == nil {
		t.Fatal("a validly signed token for a non-owner account must be rejected")
	}

	resp, err := http.Get("http://" + metricsAddr + "/readyz")
	if err != nil {
		t.Fatalf("readyz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readyz = %d while store and room loops are healthy", resp.StatusCode)
	}
}

// TestDeletedCharacterLeavesSocialRegistries wires the account API's deletion hook to the shared SocialHub: a deleted guild leader hands its guild over, and /metrics exports the social writer gauges.
func TestDeletedCharacterLeavesSocialRegistries(t *testing.T) {
	store := progression.NewMemoryStore()
	ops := sim.NewLiveOpsHub()
	cfg := baseServerCfg(store)
	cfg.Ops = ops
	authAddr, metricsAddr := freeAddr(t), freeAddr(t)
	startRun(t, runConfig{
		wsAddr:      freeAddr(t),
		authAddr:    authAddr,
		metricsAddr: metricsAddr,
		authSecret:  "hook-secret",
		serverCfg:   cfg,
	}, authAddr)

	ctx := context.Background()
	api := auth.NewClient("http://" + authAddr)
	acct, err := api.Register(ctx, "chief", "correct horse")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := api.CreateCharacter(ctx, acct.Session, auth.CreateCharacterRequest{Name: "Chief"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	social := ops.Social()
	social.SetOnline(nil, 0, sim.Presence{Name: "Chief", Level: 5}, progression.LeaderboardScores{Level: 5})
	social.SetOnline(nil, 0, sim.Presence{Name: "Heir", Level: 5}, progression.LeaderboardScores{Level: 5})
	if _, err := social.RegisterGuild("Chief", "长风会", "CF", nil); err != nil {
		t.Fatalf("RegisterGuild: %v", err)
	}
	if _, err := social.JoinGuildByName("Heir", "长风会"); err != nil {
		t.Fatalf("join: %v", err)
	}
	social.SetOffline(nil, "Chief")
	social.SetOffline(nil, "Heir")

	if err := api.DeleteCharacter(ctx, acct.Session, "Chief"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	g, rank, ok := social.GuildOf("Heir")
	if !ok || rank != progression.GuildRankLeader || len(g.Members) != 1 {
		t.Fatalf("the deleted leader's guild must pass to the remaining member: ok=%v rank=%d guild=%+v", ok, rank, g)
	}

	resp, err := http.Get("http://" + metricsAddr + "/metrics")
	if err != nil {
		t.Fatalf("metrics: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	for _, metric := range []string{"aether_social_queue_pending", "aether_social_write_failures_total"} {
		if !strings.Contains(string(body), metric) {
			t.Fatalf("/metrics lacks %s:\n%s", metric, body)
		}
	}
}

func TestAccountAPILoginRateLimitedPerIP(t *testing.T) {
	authAddr := freeAddr(t)
	startRun(t, runConfig{
		wsAddr:     freeAddr(t),
		authAddr:   authAddr,
		authSecret: "rl-secret",
		serverCfg:  baseServerCfg(progression.NewMemoryStore()),
	}, authAddr)
	api := auth.NewClient("http://" + authAddr)
	var last error
	for range auth.DefaultLoginLimit + 1 {
		_, last = api.Login(context.Background(), "nobody", "whatever-password")
	}
	var apiErr *auth.APIError
	if !errors.As(last, &apiErr) || apiErr.Status != http.StatusTooManyRequests {
		t.Fatalf("login attempt %d from one IP must be throttled, got %v", auth.DefaultLoginLimit+1, last)
	}
}

// failingPingStore reports an unreachable backend.
type failingPingStore struct{ *progression.MemoryStore }

func (failingPingStore) Ping(context.Context) error { return errors.New("database down") }

func TestReadyzFailsWhenStoreUnreachable(t *testing.T) {
	wsAddr, metricsAddr := freeAddr(t), freeAddr(t)
	startRun(t, runConfig{
		wsAddr:      wsAddr,
		metricsAddr: metricsAddr,
		serverCfg:   baseServerCfg(failingPingStore{progression.NewMemoryStore()}),
	}, metricsAddr)
	resp, err := http.Get("http://" + metricsAddr + "/readyz")
	if err != nil {
		t.Fatalf("readyz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("readyz must fail while the store is unreachable")
	}
	resp, err = http.Get("http://" + metricsAddr + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz (liveness) must stay OK, got %d", resp.StatusCode)
	}
}

func TestReadyzFailsBeforeServersRun(t *testing.T) {
	logger := discardLogger()
	srv := server.New(server.NewLoopbackTransport(netplay.LoopbackConfig{}), baseServerCfg(nil))
	if ready([]*server.Server{srv}, nil, time.Second, logger) {
		t.Fatal("a server whose Host loop is not running must not be ready")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	for !ready([]*server.Server{srv}, nil, time.Second, logger) {
		if time.Now().After(deadline) {
			t.Fatal("running server never became ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if ready([]*server.Server{srv}, nil, time.Second, logger) {
		t.Fatal("a stopped server must not be ready")
	}
}

// writeSelfSignedCert writes a throwaway 127.0.0.1 certificate and key and returns their paths plus a pool trusting it.
func writeSelfSignedCert(t *testing.T) (string, string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "aether-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return certPath, keyPath, pool
}

func TestTLSAndOriginAllowlist(t *testing.T) {
	certPath, keyPath, pool := writeSelfSignedCert(t)
	wsAddr, authAddr := freeAddr(t), freeAddr(t)
	startRun(t, runConfig{
		wsAddr:         wsAddr,
		authAddr:       authAddr,
		authSecret:     "tls-secret",
		tlsCert:        certPath,
		tlsKey:         keyPath,
		allowedOrigins: []string{"https://play.example.com"},
		serverCfg:      baseServerCfg(progression.NewMemoryStore()),
	}, authAddr)

	tlsCfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	api := &auth.Client{BaseURL: "https://" + authAddr, HTTP: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsCfg}}}
	if _, err := api.Register(context.Background(), "tlsuser", "tls-password"); err != nil {
		t.Fatalf("register over https: %v", err)
	}
	upgrade := func(origin string) string {
		conn, err := tls.Dial("tcp", wsAddr, tlsCfg)
		if err != nil {
			t.Fatalf("wss TLS handshake: %v", err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\nOrigin: %s\r\n\r\n", wsAddr, origin)
		status, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil {
			t.Fatalf("read upgrade status: %v", err)
		}
		return status
	}
	if status := upgrade("https://evil.example.net"); !strings.Contains(status, "403") {
		t.Fatalf("an Origin outside -allowed-origins must be refused, got %q", status)
	}
	if status := upgrade("https://play.example.com"); strings.Contains(status, "403") {
		t.Fatalf("an allowed Origin must not be refused, got %q", status)
	}
}
