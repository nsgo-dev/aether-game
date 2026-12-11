//go:build !js

// Command server runs the standalone authoritative dungeon server over
// WebSocket and/or UDP with optional Prometheus-compatible health endpoints.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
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
	"strconv"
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
	metricsAddr := flag.String("metrics", "127.0.0.1:8081", "HTTP listen address for /healthz, /readyz, /metrics, and /admin/* (empty disables)")
	adminToken := flag.String("admin-token", "", "required bearer/X-Admin-Token for /admin/* live-ops HTTP endpoints (empty denies all /admin/* requests)")
	gmUsers := flag.String("gm-users", "", "comma-separated list of authorized GM character names (default: none)")
	authSecret := flag.String("auth-secret", "", "HMAC-SHA256 secret requiring signed MsgJoin session tokens (recommended for public servers)")
	tokenPrefix := flag.String("token-prefix", "", "optional required handshake token prefix")
	roomSize := flag.Int("room-size", 5, "maximum players per dungeon room")
	maxRooms := flag.Int("max-rooms", 64, "maximum concurrent active rooms (DoS protection)")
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
		gmUsers:     parseCSVNames(*gmUsers),
		authSecret:  *authSecret,
		tokenPrefix: *tokenPrefix,
		serverCfg: server.Config{
			RoomCapacity: *roomSize,
			MaxRooms:     *maxRooms,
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
	gmUsers     []string
	authSecret  string
	tokenPrefix string
	serverCfg   server.Config
}

func parseCSVNames(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// signJoinToken issues an HMAC-SHA256 MsgJoin token bound to name and expiry unix timestamp.
func signJoinToken(secret, name string, expUnix int64) string {
	norm := progression.CanonicalName(name)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%s:%d", norm, expUnix)
	return fmt.Sprintf("%d.%s", expUnix, hex.EncodeToString(mac.Sum(nil)))
}

// verifyJoinToken validates an HMAC-SHA256 MsgJoin token against name and current time.
func verifyJoinToken(secret, name, token string, now time.Time) error {
	if secret == "" {
		return errors.New("auth secret not configured")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return errors.New("malformed auth token")
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return errors.New("invalid token expiry")
	}
	if now.Unix() > expUnix {
		return errors.New("auth token expired")
	}
	expected := signJoinToken(secret, name, expUnix)
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		return errors.New("invalid auth signature")
	}
	return nil
}

func run(ctx context.Context, rc runConfig, logger *log.Logger) error {
	if rc.wsAddr == "" && rc.udpAddr == "" {
		return errors.New("at least one of -ws or -udp must be set")
	}
	adminToken := strings.TrimSpace(rc.adminToken)
	if rc.metricsAddr != "" && adminToken == "" && !isLoopbackAddr(rc.metricsAddr) {
		return fmt.Errorf("refusing to expose -metrics on non-loopback address %q without -admin-token", rc.metricsAddr)
	}
	secret := strings.TrimSpace(rc.authSecret)
	if len(rc.gmUsers) > 0 && secret == "" {
		// Without signed join tokens any client can claim any name, which would make the GM whitelist spoofable.
		return errors.New("refusing to start: -gm-users requires -auth-secret (unauthenticated join names can impersonate GMs)")
	}
	if len(rc.gmUsers) > 0 {
		rc.serverCfg.GMNames = append([]string(nil), rc.gmUsers...)
	}
	if secret != "" {
		rc.serverCfg.RequireAuth = true
		rc.serverCfg.AuthVerify = func(name, token string) error {
			return verifyJoinToken(secret, name, token, time.Now())
		}
	} else {
		logger.Printf("WARNING: -auth-secret is empty: join authentication is DISABLED and any client can log in as any character name; set -auth-secret on public servers")
	}
	// One registry across the WebSocket and UDP servers so a character cannot be online on both transports.
	if rc.serverCfg.NameLocks == nil {
		rc.serverCfg.NameLocks = server.NewNameLocks()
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
		registerAdminRoutes(mux, opsHub, adminToken)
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
	// Trim exactly like the startup check in run(), so a whitespace-padded flag value is neither "set" for the exposure check nor unmatchable here.
	token = strings.TrimSpace(token)
	authorized := func(r *http.Request) bool {
		if token == "" {
			return false
		}
		if got := r.Header.Get("X-Admin-Token"); subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1 {
			return true
		}
		wantBearer := "Bearer " + token
		return subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(wantBearer)) == 1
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
