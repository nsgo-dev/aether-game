//go:build !js

// Command server runs the standalone authoritative dungeon server over
// WebSocket and/or UDP with optional Prometheus-compatible health endpoints.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/gameserver"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func main() {
	wsAddr := flag.String("ws", ":8443", "WebSocket listen address (empty disables WebSocket)")
	udpAddr := flag.String("udp", ":8444", "UDP listen address (empty disables UDP)")
	metricsAddr := flag.String("metrics", ":8081", "HTTP listen address for /healthz, /readyz, and /metrics (empty disables)")
	tokenPrefix := flag.String("token-prefix", "", "optional required handshake token prefix")
	roomSize := flag.Int("room-size", 5, "maximum players per dungeon room")
	rate := flag.Int("rate", sim.DefaultTickRate, "fixed authoritative simulation tick rate in Hz")
	fillBots := flag.Bool("bots", true, "fill missing Tank/Healer/DPS roles with AI party companions")
	startHub := flag.Bool("hub", false, "start dungeon rooms in the safe Sanctuary Hub plaza")
	saveDir := flag.String("save-dir", "./saves", "directory for default SQLite DB and legacy JSON migration (empty uses in-memory store unless -db is set)")
	dbDSN := flag.String("db", "", "database DSN or SQLite path (e.g. ./saves/aether.db, sqlite://..., or postgres://...)")
	idle := flag.Duration("idle", 2*time.Minute, "stop an empty room's encounter after this duration")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := log.New(os.Stderr, "aether-server: ", log.LstdFlags)
	var store progression.Store = progression.NewMemoryStore()
	dsn := strings.TrimSpace(*dbDSN)
	if dsn == "" && strings.TrimSpace(*saveDir) != "" {
		dsn = filepath.Join(*saveDir, "aether.db")
	}
	if dsn != "" {
		sqlStore, err := progression.OpenStore(dsn)
		if err != nil {
			logger.Fatalf("init sql store (%s): %v", dsn, err)
		}
		defer func() { _ = sqlStore.Close() }()
		if *saveDir != "" {
			if n, err := sqlStore.ImportLegacyJSONDir(*saveDir); err == nil && n > 0 {
				logger.Printf("migrated %d legacy JSON character profile(s) from %s into %s", n, *saveDir, sqlStore.Dialect())
			}
		}
		store = sqlStore
		logger.Printf("persisting character profiles via %s (%s)", sqlStore.Dialect(), dsn)
	}
	err := run(ctx, runConfig{
		wsAddr:      *wsAddr,
		udpAddr:     *udpAddr,
		metricsAddr: *metricsAddr,
		tokenPrefix: *tokenPrefix,
		serverCfg: server.Config{
			RoomCapacity: *roomSize,
			TickRate:     *rate,
			FillBots:     *fillBots,
			StartInHub:   *startHub,
			Store:        store,
			IdleTimeout:  *idle,
		},
	}, logger)
	if err != nil {
		logger.Fatalf("exit: %v", err)
	}
}

type runConfig struct {
	wsAddr      string
	udpAddr     string
	metricsAddr string
	tokenPrefix string
	serverCfg   server.Config
}

func run(ctx context.Context, rc runConfig, logger *log.Logger) error {
	if rc.wsAddr == "" && rc.udpAddr == "" {
		return errors.New("at least one of -ws or -udp must be set")
	}

	auth := netplay.Auth{}
	if rc.tokenPrefix != "" {
		auth.Verify = func(_ netplay.PeerID, token []byte) error {
			if !strings.HasPrefix(string(token), rc.tokenPrefix) {
				return errors.New("invalid token prefix")
			}
			return nil
		}
	}

	var servers []*server.Server
	var closers []func() error
	closeAll := func() {
		for _, fn := range closers {
			_ = fn()
		}
	}

	var health *gameserver.Health
	if rc.metricsAddr != "" {
		health = gameserver.NewHealth(
			func() bool { return true },
			func() gameserver.Metrics {
				var total gameserver.Metrics
				for _, srv := range servers {
					m := srv.Metrics()
					total.Peers += m.Peers
					total.Rooms += m.Rooms
					total.BytesIn += m.BytesIn
					total.BytesOut += m.BytesOut
				}
				return total
			},
		)
	}

	if rc.wsAddr != "" {
		ws, err := netplay.ListenWebSocket(rc.wsAddr, 1, auth)
		if err != nil {
			closeAll()
			return fmt.Errorf("listen websocket %s: %w", rc.wsAddr, err)
		}
		logger.Printf("listening on ws://%s", ws.Addr())
		cfg := rc.serverCfg
		cfg.Health = health
		cfg.TransportName = "ws"
		servers = append(servers, server.New(ws, cfg))
		closers = append(closers, ws.Close)
	}

	if rc.udpAddr != "" {
		udp, err := netplay.ListenUDPServer(rc.udpAddr, 1, auth)
		if err != nil {
			closeAll()
			return fmt.Errorf("listen udp %s: %w", rc.udpAddr, err)
		}
		logger.Printf("listening on udp://%s (pubkey=%s)", udp.Addr(), hex.EncodeToString(udp.PublicKey().Bytes()))
		cfg := rc.serverCfg
		cfg.Health = health
		cfg.TransportName = "udp"
		servers = append(servers, server.New(udp, cfg))
		closers = append(closers, udp.Close)
	}

	if rc.metricsAddr != "" {
		ln, err := net.Listen("tcp", rc.metricsAddr)
		if err != nil {
			closeAll()
			return fmt.Errorf("listen metrics %s: %w", rc.metricsAddr, err)
		}
		httpSrv := &http.Server{Handler: health, ReadHeaderTimeout: 5 * time.Second}
		logger.Printf("health & metrics on http://%s/metrics", ln.Addr())
		go func() {
			if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Printf("metrics server error: %v", err)
			}
		}()
		closers = append(closers, func() error {
			shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			return httpSrv.Shutdown(shutCtx)
		})
	}

	defer closeAll()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, len(servers))
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Add(1)
		go func(s *server.Server) {
			defer wg.Done()
			if err := s.Run(runCtx); err != nil {
				errCh <- err
				cancel()
			}
		}(srv)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}
