//go:build !js

// Command server runs the standalone authoritative dungeon server over
// WebSocket and/or UDP with optional Prometheus-compatible health endpoints
// and the account HTTP API (registration, login, character roster).
package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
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

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/gameserver"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func main() {
	wsAddr := flag.String("ws", ":8443", "WebSocket listen address (empty disables WebSocket)")
	udpAddr := flag.String("udp", ":8444", "UDP listen address (empty disables UDP)")
	authAddr := flag.String("auth-addr", ":"+auth.DefaultHTTPPort, "HTTP listen address for the account API: POST /auth/register, /auth/login, GET/POST /auth/characters (empty disables)")
	metricsAddr := flag.String("metrics", "127.0.0.1:8081", "HTTP listen address for /healthz, /readyz, /metrics, and /admin/* (empty disables)")
	adminToken := flag.String("admin-token", "", "required bearer/X-Admin-Token for /admin/* live-ops HTTP endpoints (empty denies all /admin/* requests)")
	gmUsers := flag.String("gm-users", "", "comma-separated list of authorized GM character names (default: none)")
	authSecret := flag.String("auth-secret", "", "HMAC-SHA256 secret for account sessions and signed MsgJoin tokens; required on non-loopback addresses unless -allow-anonymous")
	allowAnonymous := flag.Bool("allow-anonymous", false, "development only: allow joining without accounts on non-loopback addresses when -auth-secret is empty")
	tlsCert := flag.String("tls-cert", "", "PEM certificate for wss:// and https:// on the WebSocket and account listeners (requires -tls-key)")
	tlsKey := flag.String("tls-key", "", "PEM private key matching -tls-cert")
	allowedOrigins := flag.String("allowed-origins", "", "comma-separated browser Origins (scheme://host) allowed to open WebSockets and call the account API; empty allows any")
	trustedProxies := flag.String("trusted-proxies", "", "comma-separated CIDRs or IPs of reverse proxies in front of the account API; only their X-Forwarded-For names the client for login throttling")
	tokenPrefix := flag.String("token-prefix", "", "optional required handshake token prefix")
	roomSize := flag.Int("room-size", 5, "maximum players per tagged (private lobby) room")
	hubSize := flag.Int("hub-size", server.DefaultHubCapacity, "maximum players per open-world hub shard (with -hub)")
	instanceSize := flag.Int("instance-size", sim.MaxInstanceHumans, "maximum players per dungeon/raid instance room (with -hub)")
	maxRooms := flag.Int("max-rooms", 64, "maximum concurrent active rooms (DoS protection)")
	rate := flag.Int("rate", sim.DefaultTickRate, "fixed authoritative simulation tick rate in Hz")
	fillBots := flag.Bool("bots", true, "fill missing Tank/Healer/DPS roles with AI party companions")
	startHub := flag.Bool("hub", true, "quick-join large open-world hub shards and run every dungeon in its own per-party instance room (false: legacy dungeon-only rooms)")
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
		wsAddr:         *wsAddr,
		udpAddr:        *udpAddr,
		authAddr:       *authAddr,
		metricsAddr:    *metricsAddr,
		adminToken:     *adminToken,
		gmUsers:        parseCSVNames(*gmUsers),
		authSecret:     *authSecret,
		allowAnonymous: *allowAnonymous,
		tlsCert:        *tlsCert,
		tlsKey:         *tlsKey,
		allowedOrigins: parseCSVNames(*allowedOrigins),
		trustedProxies: *trustedProxies,
		tokenPrefix:    *tokenPrefix,
		serverCfg: server.Config{
			RoomCapacity:     *roomSize,
			HubCapacity:      *hubSize,
			InstanceCapacity: *instanceSize,
			MaxRooms:         *maxRooms,
			TickRate:         *rate,
			FillBots:         *fillBots,
			StartInHub:       *startHub,
			Store:            store,
			IdleTimeout:      *idle,
		},
	}, logger)
	if err != nil {
		logger.Fatalf("exit: %v", err)
	}
}

type runConfig struct {
	wsAddr         string
	udpAddr        string
	authAddr       string
	metricsAddr    string
	adminToken     string
	gmUsers        []string
	authSecret     string
	allowAnonymous bool
	tlsCert        string
	tlsKey         string
	allowedOrigins []string
	trustedProxies string
	tokenPrefix    string
	serverCfg      server.Config
	// readyStall is how long a server's Host loop may go without draining its transport before /readyz fails; zero uses defaultReadyStall.
	readyStall time.Duration
}

// defaultReadyStall bounds a healthy Host loop's gap between transport drains; the loop normally drains every few milliseconds.
const defaultReadyStall = 5 * time.Second

// storePingTimeout bounds the store reachability check behind /readyz.
const storePingTimeout = time.Second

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

func loadTLSConfig(certFile, keyFile string) (*tls.Config, error) {
	certFile, keyFile = strings.TrimSpace(certFile), strings.TrimSpace(keyFile)
	if certFile == "" && keyFile == "" {
		return nil, nil
	}
	if certFile == "" || keyFile == "" {
		return nil, errors.New("-tls-cert and -tls-key must be set together")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load TLS key pair: %w", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, nil
}

// metricsTLSConfig picks the TLS config of the metrics/admin listener: a non-loopback listener carries the admin bearer token, so it uses tlsCfg whenever a certificate is configured (and logs a warning when none is); a loopback listener stays plain HTTP for local scrapers.
func metricsTLSConfig(addr string, tlsCfg *tls.Config, logger *log.Logger) *tls.Config {
	if isLoopbackAddr(addr) {
		return nil
	}
	if tlsCfg == nil {
		logger.Printf("WARNING: -metrics %s is not loopback and no -tls-cert/-tls-key is set: the admin token crosses the network in plaintext", addr)
	}
	return tlsCfg
}

// warnOpenOrigins logs a warning when an account-protected server exposes WebSockets beyond loopback without an Origin allow-list: any web page a logged-in player visits could then open a socket to the server from the player's browser. It reports whether it warned.
func warnOpenOrigins(wsAddr string, allowedOrigins []string, logger *log.Logger) bool {
	if wsAddr == "" || isLoopbackAddr(wsAddr) || len(allowedOrigins) > 0 {
		return false
	}
	logger.Printf("WARNING: -auth-secret is set but -allowed-origins is empty on non-loopback -ws %s: any website can open WebSockets to this server from a player's browser; list your web client's origin (e.g. -allowed-origins https://play.example.com)", wsAddr)
	return true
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
	if secret == "" && !rc.allowAnonymous {
		for _, addr := range []string{rc.wsAddr, rc.udpAddr, rc.authAddr} {
			if addr != "" && !isLoopbackAddr(addr) {
				return fmt.Errorf("refusing to start: %q is not a loopback address and -auth-secret is empty, so anyone could log in as any character; set -auth-secret, or pass -allow-anonymous for local development", addr)
			}
		}
	}
	tlsCfg, err := loadTLSConfig(rc.tlsCert, rc.tlsKey)
	if err != nil {
		return err
	}
	proxies, err := auth.ParseTrustedProxies(rc.trustedProxies)
	if err != nil {
		return fmt.Errorf("-trusted-proxies: %w", err)
	}
	if len(rc.gmUsers) > 0 {
		rc.serverCfg.GMNames = append([]string(nil), rc.gmUsers...)
	}

	// The account tables live in the same store as the character saves; a store without them (custom tests) gets a private in-memory account registry.
	if rc.serverCfg.Store == nil {
		rc.serverCfg.Store = progression.NewMemoryStore()
	}
	// Character saves from every room on both transports go through one write-behind queue, so commands never wait on the database and a character moving between rooms or transports always loads its latest save. Accounts, sanctions and the readiness ping keep using the underlying store directly.
	rawStore := rc.serverCfg.Store
	if q, ok := rawStore.(*progression.SaveQueue); ok {
		rawStore = q.Inner()
	}
	saves := progression.NewSaveQueue(rc.serverCfg.Store)
	rc.serverCfg.Store = saves
	accounts, ok := rawStore.(progression.AccountStore)
	if !ok {
		accounts = progression.NewMemoryStore()
	}

	if secret != "" {
		rc.serverCfg.RequireAuth = true
		rc.serverCfg.AuthVerify = auth.JoinVerifier(secret, accounts, time.Now)
		rc.serverCfg.AuthPrecheck = auth.JoinTokenPrecheck(secret, time.Now)
		rc.serverCfg.AccountCharacters = auth.AccountCharacters(accounts)
		if tlsCfg == nil && ((rc.wsAddr != "" && !isLoopbackAddr(rc.wsAddr)) || (rc.authAddr != "" && !isLoopbackAddr(rc.authAddr))) {
			logger.Printf("WARNING: no -tls-cert/-tls-key: passwords and session tokens cross the network in plaintext; terminate TLS here or in a reverse proxy")
		}
		warnOpenOrigins(rc.wsAddr, rc.allowedOrigins, logger)
	} else {
		logger.Printf("WARNING: -auth-secret is empty: join authentication is DISABLED and any client can log in as any character name; set -auth-secret on public servers")
	}
	// One registry across the WebSocket and UDP servers so a character cannot be online on both transports.
	if rc.serverCfg.NameLocks == nil {
		rc.serverCfg.NameLocks = server.NewNameLocks()
	}
	// One chat hub too, so world chat, party chat and whispers reach players on either transport.
	if rc.serverCfg.Chat == nil {
		rc.serverCfg.Chat = server.NewChatHub()
	}

	netAuth := netplay.Auth{}
	if rc.tokenPrefix != "" {
		netAuth.Verify = func(_ netplay.PeerID, token []byte) error {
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
	if sanctions, ok := rawStore.(progression.SanctionStore); ok {
		if err := opsHub.AttachSanctionStore(sanctions); err != nil {
			return fmt.Errorf("load persisted bans: %w", err)
		}
	}
	// Load the shared guilds, Auction House and friend registry up front (instead of on the first room's tick) and build the first leaderboards.
	social := opsHub.Social()
	if rc.serverCfg.Store != nil {
		if err := social.Attach(rc.serverCfg.Store); err != nil {
			return fmt.Errorf("load social registries: %w", err)
		}
		social.RefreshLeaderboardsNow()
	}
	closers := []func() error{social.Flush}
	closeAll := func() {
		for _, fn := range closers {
			_ = fn()
		}
	}

	readyStall := rc.readyStall
	if readyStall <= 0 {
		readyStall = defaultReadyStall
	}
	pinger, _ := rawStore.(progression.Pinger)

	var health *gameserver.Health
	if rc.metricsAddr != "" {
		health = gameserver.NewHealth(
			func() bool { return ready(servers, pinger, readyStall, logger) },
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
		health.AddCollector(server.SaveQueueCollector(saves))
		health.AddCollector(server.SocialQueueCollector(social))
	}

	if rc.wsAddr != "" {
		ln, err := net.Listen("tcp", rc.wsAddr)
		if err != nil {
			closeAll()
			return fmt.Errorf("listen websocket %s: %w", rc.wsAddr, err)
		}
		ws, err := netplay.ServeWebSocketWith(ln, 1, netAuth, netplay.WebSocketOptions{TLS: tlsCfg, AllowedOrigins: rc.allowedOrigins})
		if err != nil {
			_ = ln.Close()
			closeAll()
			return fmt.Errorf("serve websocket %s: %w", rc.wsAddr, err)
		}
		scheme := "ws"
		if tlsCfg != nil {
			scheme = "wss"
		}
		logger.Printf("listening on %s://%s", scheme, ws.Addr())
		cfg := rc.serverCfg
		cfg.Health = health
		cfg.TransportName = "ws"
		servers = append(servers, server.New(ws, cfg))
		closers = append(closers, ws.Close)
	}

	if rc.udpAddr != "" {
		udp, err := netplay.ListenUDPServer(rc.udpAddr, 1, netAuth)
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

	if rc.authAddr != "" {
		svc := &auth.Service{
			Secret:         secret,
			Accounts:       accounts,
			Profiles:       rc.serverCfg.Store,
			IsOnline:       rc.serverCfg.NameLocks.Held,
			IsBanned:       opsHub.IsBanned,
			AllowedOrigins: rc.allowedOrigins,
			TrustedProxies: proxies,
			// A deleted character leaves its guild (handing leadership over), friend lists, invites and the leaderboards.
			OnCharacterDeleted: social.ForgetCharacter,
		}
		addr, err := serveHTTP(rc.authAddr, tlsCfg, svc.Handler(), logger, "account API", &closers)
		if err != nil {
			closeAll()
			return err
		}
		scheme := "http"
		if tlsCfg != nil {
			scheme = "https"
		}
		logger.Printf("account API on %s://%s", scheme, addr)
	}

	if rc.metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("/", health)
		registerAdminRoutes(mux, opsHub, adminToken)
		metricsTLS := metricsTLSConfig(rc.metricsAddr, tlsCfg, logger)
		addr, err := serveHTTP(rc.metricsAddr, metricsTLS, mux, logger, "metrics", &closers)
		if err != nil {
			closeAll()
			return err
		}
		scheme := "http"
		if metricsTLS != nil {
			scheme = "https"
		}
		logger.Printf("health, metrics & live-ops admin API on %s://%s", scheme, addr)
	}

	defer closeAll()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		logSaveQueue(runCtx, saves, saveQueueLogInterval, logger)
	}()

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
	cancel()
	<-monitorDone
	// Write the last guild, Auction House and friend changes the stopped rooms made.
	if err := social.Flush(); err != nil {
		logger.Printf("shutdown: %v (%+v)", err, social.Stats())
	}
	// Bans, mutes and expiry prunes are written by a background writer; wait for it so a sanction issued just before shutdown is not lost.
	if err := opsHub.FlushSanctions(); err != nil {
		logger.Printf("shutdown: %v", err)
	}

	// Every server has stopped and each room's OnStop has queued and flushed its players, so this final flush writes whatever is left (retries, offline mail) before the store closes.
	if err := saves.Close(); err != nil {
		logger.Printf("shutdown: some character saves could not be written: %v (%s)", err, saves.Stats())
	} else {
		logger.Printf("shutdown: character saves flushed (%s)", saves.Stats())
	}

	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

// saveQueueLogInterval is how often logSaveQueue checks the save queue for new write failures.
const saveQueueLogInterval = 30 * time.Second

// logSaveQueue logs the save queue's state whenever new write failures appeared since the last check, and once more when the failures clear, until ctx ends. It complements the /metrics gauges for deployments that run without -metrics.
func logSaveQueue(ctx context.Context, saves *progression.SaveQueue, every time.Duration, logger *log.Logger) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	var lastFailures uint64
	wasFailing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		st := saves.Stats()
		switch {
		case st.Failures > lastFailures:
			logger.Printf("WARNING: character save writes are failing and will be retried (%s)", st)
		case wasFailing && st.Failing == 0:
			logger.Printf("character save writes recovered (%s)", st)
		}
		lastFailures = st.Failures
		wasFailing = st.Failing > 0
	}
}

// serveHTTP starts an HTTP server for handler on addr (TLS when tlsCfg is set), registers its shutdown in closers and returns the bound address.
func serveHTTP(addr string, tlsCfg *tls.Config, handler http.Handler, logger *log.Logger, what string, closers *[]func() error) (net.Addr, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s %s: %w", what, addr, err)
	}
	if tlsCfg != nil {
		ln = tls.NewListener(ln, tlsCfg)
	}
	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Printf("%s server error: %v", what, err)
		}
	}()
	*closers = append(*closers, func() error {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	})
	return ln.Addr(), nil
}

// ready backs /readyz: the character store must answer a ping and every server's Host loop must be running and draining its transport.
func ready(servers []*server.Server, pinger progression.Pinger, maxStall time.Duration, logger *log.Logger) bool {
	if pinger != nil {
		ctx, cancel := context.WithTimeout(context.Background(), storePingTimeout)
		err := pinger.Ping(ctx)
		cancel()
		if err != nil {
			logger.Printf("readyz: store unreachable: %v", err)
			return false
		}
	}
	if len(servers) == 0 {
		return false
	}
	now := time.Now()
	for _, srv := range servers {
		if !srv.Healthy(now, maxStall) {
			return false
		}
	}
	return true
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
			Target    string `json:"target"`
			Reason    string `json:"reason"`
			Kind      uint8  `json:"kind"` // 0=ban, 1=mute
			Minutes   uint16 `json:"minutes"`
			Permanent bool   `json:"permanent"` // ignores minutes; never expires
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Target) == "" {
			http.Error(w, "invalid target", http.StatusBadRequest)
			return
		}
		minutes := req.Minutes
		if minutes == 0 {
			// Same defaults as the in-game GM tools: a day-long ban, an hour-long mute.
			minutes = 1440
			if req.Kind == 1 {
				minutes = 60
			}
		}
		d := time.Duration(minutes) * time.Minute
		if req.Permanent {
			d = 0
		}
		var rec any
		var err error
		if req.Kind == 1 {
			rec, err = hub.MutePlayerFor(req.Target, req.Reason, d)
		} else {
			rec, err = hub.BanPlayerFor(req.Target, req.Reason, d)
		}
		if err != nil {
			// The sanction is in force until restart, but the operator must know it was not saved.
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "sanction applied but not persisted: " + err.Error(), "record": rec})
			return
		}
		writeJSON(w, http.StatusOK, rec)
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
