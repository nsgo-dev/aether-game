//go:build !js

// Command server runs the standalone authoritative dungeon server over
// WebSocket and/or UDP with optional Prometheus-compatible health endpoints.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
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
	metricsAddr := flag.String("metrics", ":8081", "HTTP listen address for /healthz, /readyz, /metrics, and /admin/* (empty disables)")
	adminToken := flag.String("admin-token", "", "optional bearer/X-Admin-Token required for /admin/* live-ops HTTP endpoints")
	tokenPrefix := flag.String("token-prefix", "", "optional required handshake token prefix")
	roomSize := flag.Int("room-size", 5, "maximum players per dungeon room")
	rate := flag.Int("rate", sim.DefaultTickRate, "fixed authoritative simulation tick rate in Hz")
	fillBots := flag.Bool("bots", true, "fill missing Tank/Healer/DPS roles with AI party companions")
	startHub := flag.Bool("hub", false, "start dungeon rooms in the safe Sanctuary Hub plaza")
	saveDir := flag.String("save-dir", "./saves", "directory for default SQLite DB (empty uses in-memory store unless -db is set)")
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
		store = sqlStore
		logger.Printf("persisting character profiles via %s (%s)", sqlStore.Dialect(), dsn)
	}
	err := run(ctx, runConfig{
		wsAddr:      *wsAddr,
		udpAddr:     *udpAddr,
		metricsAddr: *metricsAddr,
		adminToken:  *adminToken,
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
	adminToken  string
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
	opsHub := rc.serverCfg.Ops
	if opsHub == nil {
		opsHub = sim.NewLiveOpsHub()
		rc.serverCfg.Ops = opsHub
	}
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
		mux := http.NewServeMux()
		mux.Handle("/", health)
		registerAdminRoutes(mux, opsHub, rc.adminToken)
		httpSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		logger.Printf("health, metrics & live-ops admin API on http://%s", ln.Addr())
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

func registerAdminRoutes(mux *http.ServeMux, hub *sim.LiveOpsHub, token string) {
	authorized := func(r *http.Request) bool {
		if token == "" {
			return true
		}
		if r.Header.Get("X-Admin-Token") == token {
			return true
		}
		return r.Header.Get("Authorization") == "Bearer "+token
	}
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/admin/ops", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		anns, reps, bans, alerts := hub.Snapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"announcements": anns,
			"reports":       reps,
			"bans":          bans,
			"alerts":        alerts,
		})
	})
	mux.HandleFunc("/admin/announce", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Kind  uint8  `json:"kind"`
			Title string `json:"title"`
			Body  string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		an := hub.PostAnnouncement(req.Kind, req.Title, req.Body)
		writeJSON(w, http.StatusOK, an)
	})
	mux.HandleFunc("/admin/ban", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Target  string `json:"target"`
			Reason  string `json:"reason"`
			Kind    uint8  `json:"kind"` // 0=ban, 1=mute
			Minutes uint16 `json:"minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Target) == "" {
			http.Error(w, "invalid target", http.StatusBadRequest)
			return
		}
		if req.Kind == 1 {
			writeJSON(w, http.StatusOK, hub.MutePlayer(req.Target, req.Reason, req.Minutes))
			return
		}
		writeJSON(w, http.StatusOK, hub.BanPlayer(req.Target, req.Reason, req.Minutes))
	})
	mux.HandleFunc("/admin/unban", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Target string `json:"target"`
			Kind   uint8  `json:"kind"` // 0=unban, 1=unmute
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Target) == "" {
			http.Error(w, "invalid target", http.StatusBadRequest)
			return
		}
		removed := false
		if req.Kind == 1 {
			removed = hub.UnmutePlayer(req.Target)
		} else {
			removed = hub.UnbanPlayer(req.Target)
		}
		writeJSON(w, http.StatusOK, map[string]any{"target": req.Target, "removed": removed})
	})
}
