//go:build !js

// Command server runs the standalone authoritative dungeon server over WebSocket and/or UDP with optional Prometheus-compatible health endpoints, the token-protected admin API, and the account HTTP API (registration, login, password change, character roster). It is pure Go and builds with CGO_ENABLED=0 into one static binary.
package main

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func main() {
	wsAddr := flag.String("ws", ":8443", "WebSocket listen address (empty disables WebSocket)")
	udpAddr := flag.String("udp", ":8444", "UDP listen address (empty disables UDP; UDP sessions are always encrypted)")
	authAddr := flag.String("auth-addr", ":"+auth.DefaultHTTPPort, "HTTP listen address for the account API: POST /auth/register, /auth/login, /auth/password, GET/POST /auth/characters, POST /auth/characters/delete and /auth/characters/restore (empty disables)")
	metricsAddr := flag.String("metrics", "127.0.0.1:8081", "HTTP listen address for /healthz, /readyz, /metrics, and /admin/* (empty disables)")
	adminToken := flag.String("admin-token", "", "required bearer/X-Admin-Token for /admin/* endpoints (empty denies all /admin/* requests; required when -metrics is not loopback, then at least 32 bytes). Prefer -admin-token-file or "+envAdminToken+": command-line arguments are visible to every local user")
	adminTokenFile := flag.String("admin-token-file", "", "read -admin-token from this file (surrounding whitespace trimmed)")
	gmUsers := flag.String("gm-users", "", "comma-separated list of authorized GM character names (default: none)")
	authSecret := flag.String("auth-secret", "", "HMAC-SHA256 secret for account sessions and signed MsgJoin tokens; required on non-loopback addresses unless -allow-anonymous, then at least 32 bytes. Prefer -auth-secret-file or "+envAuthSecret+": command-line arguments are visible to every local user")
	authSecretFile := flag.String("auth-secret-file", "", "read -auth-secret from this file (surrounding whitespace trimmed)")
	allowAnonymous := flag.Bool("allow-anonymous", false, "development only: allow joining without accounts on non-loopback addresses when -auth-secret is empty")
	tlsCert := flag.String("tls-cert", "", "PEM certificate for wss:// and https:// on the WebSocket, account and non-loopback metrics listeners (requires -tls-key)")
	tlsKey := flag.String("tls-key", "", "PEM private key matching -tls-cert")
	behindProxy := flag.Bool("behind-proxy", false, "the WebSocket, account and metrics listeners sit behind a TLS-terminating reverse proxy: allow plaintext on non-loopback addresses (without it, or -tls-cert/-tls-key, the server refuses to start)")
	allowedOrigins := flag.String("allowed-origins", "", "comma-separated browser Origins (scheme://host) allowed to open WebSockets and call the account API cross-origin; required for a public authenticated -ws unless -allow-any-origin")
	allowAnyOrigin := flag.Bool("allow-any-origin", false, "development only: accept WebSockets from any web page on a public authenticated -ws without -allowed-origins")
	trustedProxies := flag.String("trusted-proxies", "", "comma-separated CIDRs or IPs of reverse proxies in front of the account API; only their X-Forwarded-For names the client for login throttling")
	bcryptCost := flag.Int("bcrypt-cost", auth.MinProductionBcryptCost, fmt.Sprintf("bcrypt work factor for new password hashes (%d..%d)", auth.MinProductionBcryptCost, bcrypt.MaxCost))
	registerLimit := flag.Int("register-limit", auth.DefaultRegisterLimit, "account registrations allowed per client IP per hour")
	tokenPrefix := flag.String("token-prefix", "", "optional required handshake token prefix")
	roomSize := flag.Int("room-size", 5, "maximum players per tagged (private lobby) room")
	hubSize := flag.Int("hub-size", server.DefaultHubCapacity, "maximum players per open-world hub shard (with -hub)")
	instanceSize := flag.Int("instance-size", sim.MaxInstanceHumans, "maximum players per dungeon/raid instance room (with -hub)")
	maxRooms := flag.Int("max-rooms", 64, "maximum concurrent active rooms (DoS protection)")
	maxInstanceRooms := flag.Int("max-instance-rooms", 0, "maximum concurrent dungeon/raid instance rooms, counted separately from -max-rooms; parties entering while it is reached wait in a queue (0: instances are limited by -max-rooms only)")
	shutdownCountdown := flag.Duration("shutdown-countdown", defaultShutdownCountdown, "on SIGTERM/SIGINT, refuse new logins and broadcast a shutdown countdown to online players for this long before the rooms stop and every save is flushed")
	rate := flag.Int("rate", sim.DefaultTickRate, fmt.Sprintf("fixed authoritative simulation tick rate in Hz (%d..%d)", minTickRate, maxTickRate))
	fillBots := flag.Bool("bots", true, "fill missing Tank/Healer/DPS roles with AI party companions")
	startHub := flag.Bool("hub", true, "quick-join large open-world hub shards and run every dungeon in its own per-party instance room (false: legacy dungeon-only rooms)")
	saveDir := flag.String("save-dir", "./saves", "directory for default SQLite DB (empty uses in-memory store unless -db is set)")
	dbDSN := flag.String("db", "", "database DSN or SQLite path (e.g. ./saves/aether.db, sqlite://..., or postgres://...)")
	backupDir := flag.String("backup-dir", "", "directory for online SQLite backups taken by -backup-interval and POST /admin/backup (empty disables backups)")
	backupInterval := flag.Duration("backup-interval", 0, "take a scheduled backup into -backup-dir this often (0 disables the schedule)")
	backupKeep := flag.Int("backup-keep", 14, "number of newest backups to keep in -backup-dir")
	logLevel := flag.String("log-level", "info", "minimum log level: debug, info, warn or error")
	logJSON := flag.Bool("log-json", false, "write logs as JSON lines instead of text")
	idle := flag.Duration("idle", 2*time.Minute, "stop an empty room's encounter after this duration")
	heartbeat := flag.Duration("heartbeat-timeout", defaultHeartbeatTimeout, "drop a WebSocket or UDP connection that answers no heartbeat ping for this long (3s..30s; the server pings every third of it)")
	afkTimeout := flag.Duration("afk-timeout", sim.DefaultAFKFlagAfter, "flag a player idle this long as AFK: out of the group finders, no World Boss or PvP credit")
	afkKick := flag.Duration("afk-kick-after", 0, "save and disconnect a player idle this long (0: 5 minutes after -afk-timeout)")
	cheatStrikes := flag.Int("cheat-strikes", sim.DefaultEscalationPolicy().Strikes, "anti-cheat strikes within -cheat-window that kick a player")
	cheatWindow := flag.Duration("cheat-window", sim.DefaultEscalationPolicy().Window, "window in which -cheat-strikes anti-cheat strikes escalate to a temporary kick")
	cheatLockout := flag.Duration("cheat-lockout", sim.DefaultEscalationPolicy().Lockout, "how long a character kicked by the anti-cheat escalation may not log in")
	minClient := flag.Int("min-client-version", int(protocol.MinProtocolVersion), fmt.Sprintf("oldest client protocol version accepted (this server speaks v%d; clients without a version field count as v%d)", protocol.ProtocolVersion, protocol.ProtocolVersionLegacy))
	motdFile := flag.String("motd-file", "", "JSON file with the login message and version notes ({\"text\":{\"zh-CN\":…,\"en\":…},\"notes\":{…},\"version\":…}), applied at startup; POST /admin/motd edits it live")
	flag.Parse()

	level, err := parseLogLevel(*logLevel)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aether-server:", err)
		os.Exit(2)
	}
	logHandler, flushLogs := newAsyncLogHandler(newLogger(os.Stderr, level, *logJSON).Handler(), logQueueSize)
	defer flushLogs()
	logger := slog.New(logHandler).With("service", "aether-server")
	if *authSecret, err = resolveSecret("-auth-secret", *authSecret, *authSecretFile, envAuthSecret, os.Getenv, os.ReadFile); err != nil {
		fmt.Fprintln(os.Stderr, "aether-server:", err)
		os.Exit(2)
	}
	if *adminToken, err = resolveSecret("-admin-token", *adminToken, *adminTokenFile, envAdminToken, os.Getenv, os.ReadFile); err != nil {
		fmt.Fprintln(os.Stderr, "aether-server:", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var store progression.Store = progression.NewMemoryStore()
	dsn := strings.TrimSpace(*dbDSN)
	if dsn == "" && strings.TrimSpace(*saveDir) != "" {
		dsn = filepath.Join(*saveDir, "aether.db")
	}
	if dsn != "" {
		sqlStore, err := progression.OpenStore(dsn)
		if err != nil {
			logger.Error("cannot open the character store", "event", "store.open.error", "dsn", safeDSN(dsn), "err", err)
			flushLogs()
			os.Exit(1)
		}
		defer func() { _ = sqlStore.Close() }()
		store = sqlStore
		logger.Info("persisting characters", "event", "store.open", "dialect", sqlStore.Dialect(), "dsn", safeDSN(dsn), "schema", progression.LatestSchemaVersion())
	}
	err = run(ctx, runConfig{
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
		behindProxy:    *behindProxy,
		allowedOrigins: parseCSVNames(*allowedOrigins),
		allowAnyOrigin: *allowAnyOrigin,
		trustedProxies: *trustedProxies,
		bcryptCost:     *bcryptCost,
		registerLimit:  *registerLimit,
		tokenPrefix:    *tokenPrefix,
		backupDir:      *backupDir,
		backupInterval: *backupInterval,
		backupKeep:     *backupKeep,
		serverCfg: server.Config{
			RoomCapacity:     *roomSize,
			HubCapacity:      *hubSize,
			InstanceCapacity: *instanceSize,
			MaxRooms:         *maxRooms,
			MaxInstanceRooms: *maxInstanceRooms,
			TickRate:         *rate,
			FillBots:         *fillBots,
			StartInHub:       *startHub,
			Store:            store,
			IdleTimeout:      *idle,
		},
		shutdownCountdown: *shutdownCountdown,
		heartbeatTimeout:  *heartbeat,
		afkTimeout:        *afkTimeout,
		afkKickAfter:      *afkKick,
		cheatStrikes:      *cheatStrikes,
		cheatWindow:       *cheatWindow,
		cheatLockout:      *cheatLockout,
		minClientVersion:  *minClient,
		motdFile:          *motdFile,
	}, logger)
	if err != nil {
		logger.Error("exit", "event", "server.exit", "err", err)
		flushLogs()
		os.Exit(1)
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
	// behindProxy accepts plaintext non-loopback listeners because a TLS-terminating reverse proxy fronts them.
	behindProxy    bool
	allowedOrigins []string
	// allowAnyOrigin accepts WebSockets from any Origin on a public authenticated -ws (development only).
	allowAnyOrigin bool
	trustedProxies string
	// bcryptCost is the account service's bcrypt work factor; zero uses auth.MinProductionBcryptCost.
	bcryptCost int
	// registerLimit caps registrations per client IP per hour; zero uses auth.DefaultRegisterLimit.
	registerLimit int
	tokenPrefix   string
	// backupDir enables online backups (scheduled and POST /admin/backup); backupInterval > 0 schedules them; backupKeep is how many to keep.
	backupDir      string
	backupInterval time.Duration
	backupKeep     int
	serverCfg      server.Config
	// readyStall is how long a server's Host loop may go without draining its transport before /readyz fails; zero uses defaultReadyStall.
	readyStall time.Duration
	// presenceLogEvery is how often the online registry is compared for player online/offline logs; zero uses presenceLogInterval.
	presenceLogEvery time.Duration
	// now is the clock of the admin API and the account service; nil uses time.Now.
	now func() time.Time
	// shutdownCountdown is how long a stopping server refuses new logins and counts down to online players before its rooms stop; zero stops at once after one notice.
	shutdownCountdown time.Duration
	// shutdownFlushTimeout bounds stopping the rooms and flushing every profile, social and sanction write after the countdown; zero uses defaultShutdownFlushTimeout.
	shutdownFlushTimeout time.Duration
	// heartbeatTimeout is the transports' idle timeout: a connection answering no heartbeat ping for this long is dropped (zero uses defaultHeartbeatTimeout).
	heartbeatTimeout time.Duration
	// afkTimeout and afkKickAfter are the AFK policy (zero uses the sim defaults, see configureOps).
	afkTimeout   time.Duration
	afkKickAfter time.Duration
	// cheatStrikes, cheatWindow and cheatLockout are the anti-cheat escalation policy (zero uses the sim defaults).
	cheatStrikes int
	cheatWindow  time.Duration
	cheatLockout time.Duration
	// minClientVersion is the oldest client protocol version accepted (zero uses protocol.MinProtocolVersion).
	minClientVersion int
	// motdFile is a JSON message of the day applied at startup.
	motdFile string
}

// defaultReadyStall bounds a healthy Host loop's gap between transport drains and every room loop's gap between ticks; both normally run every few milliseconds (a 30 Hz room every 33 ms).
const defaultReadyStall = 2 * time.Second

// defaultShutdownCountdown is the -shutdown-countdown default: long enough for players to finish a pull's last seconds, short of the usual 30 s orchestrator termination grace once the 10 s flush bound is added.
const defaultShutdownCountdown = 10 * time.Second

// defaultShutdownFlushTimeout bounds the stop-and-flush phase of a graceful shutdown; past it run reports an error (exit status 1) instead of exiting cleanly with writes still pending.
const defaultShutdownFlushTimeout = 10 * time.Second

// storePingTimeout bounds the store reachability check behind /readyz.
const storePingTimeout = time.Second

// deletedPurgeInterval is how often soft-deleted characters past their retention are purged.
const deletedPurgeInterval = time.Hour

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

// metricsTLSConfig picks the TLS config of the metrics/admin listener: a non-loopback listener carries the admin bearer token, so it uses tlsCfg whenever a certificate is configured (validateConfig refuses a public plaintext one unless -behind-proxy); a loopback listener stays plain HTTP for local scrapers.
func metricsTLSConfig(addr string, tlsCfg *tls.Config) *tls.Config {
	if isLoopbackAddr(addr) {
		return nil
	}
	return tlsCfg
}

// openOriginsRefusal reports why a server must not start with an authenticated WebSocket listener beyond loopback and no Origin allow-list: any web page a logged-in player visits could open a socket to the server from the player's browser. It returns nil when the configuration is safe or -allow-any-origin opts out.
func openOriginsRefusal(wsAddr string, allowedOrigins []string, allowAnyOrigin bool) error {
	if wsAddr == "" || isLoopbackAddr(wsAddr) || len(allowedOrigins) > 0 || allowAnyOrigin {
		return nil
	}
	return fmt.Errorf("refusing to start: -auth-secret is set but -allowed-origins is empty on non-loopback -ws %s: any website could open WebSockets to this server from a player's browser; list your web client's origin (e.g. -allowed-origins https://play.example.com), or pass -allow-any-origin for local development", wsAddr)
}

// plaintextRefusal reports a non-loopback listener that would carry passwords, session tokens or the admin token in plaintext: without -tls-cert/-tls-key the WebSocket, account API and metrics/admin listeners must stay on loopback unless -behind-proxy declares a TLS-terminating reverse proxy in front of them. UDP is not checked: netplay encrypts every UDP session.
func plaintextRefusal(rc runConfig) error {
	if rc.behindProxy || strings.TrimSpace(rc.tlsCert) != "" || strings.TrimSpace(rc.tlsKey) != "" {
		return nil
	}
	for _, l := range []struct{ flag, addr string }{{"-ws", rc.wsAddr}, {"-auth-addr", rc.authAddr}, {"-metrics", rc.metricsAddr}} {
		if l.addr != "" && !isLoopbackAddr(l.addr) {
			return fmt.Errorf("refusing to start: %s %q is not a loopback address and no -tls-cert/-tls-key is set, so traffic would cross the network in plaintext; terminate TLS here with -tls-cert/-tls-key, or pass -behind-proxy when a TLS-terminating reverse proxy forwards to this listener", l.flag, l.addr)
		}
	}
	return nil
}

// validateConfig refuses every unsafe public configuration before anything listens.
func validateConfig(rc runConfig) error {
	if rc.wsAddr == "" && rc.udpAddr == "" {
		return errors.New("at least one of -ws or -udp must be set")
	}
	if rc.metricsAddr != "" && strings.TrimSpace(rc.adminToken) == "" && !isLoopbackAddr(rc.metricsAddr) {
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
	if err := plaintextRefusal(rc); err != nil {
		return err
	}
	if secret != "" {
		if err := openOriginsRefusal(rc.wsAddr, rc.allowedOrigins, rc.allowAnyOrigin); err != nil {
			return err
		}
	}
	if rc.bcryptCost != 0 && (rc.bcryptCost < auth.MinProductionBcryptCost || rc.bcryptCost > bcrypt.MaxCost) {
		return fmt.Errorf("refusing to start: -bcrypt-cost %d is outside %d..%d", rc.bcryptCost, auth.MinProductionBcryptCost, bcrypt.MaxCost)
	}
	if rc.registerLimit < 0 {
		return errors.New("-register-limit must not be negative")
	}
	if rc.backupInterval < 0 {
		return errors.New("-backup-interval must not be negative")
	}
	if rc.backupInterval > 0 && strings.TrimSpace(rc.backupDir) == "" {
		return errors.New("-backup-interval needs -backup-dir")
	}
	if strings.TrimSpace(rc.backupDir) != "" && rc.backupKeep < 1 {
		return errors.New("-backup-keep must be at least 1")
	}
	if err := weakSecretRefusal(rc); err != nil {
		return err
	}
	return validateOps(rc)
}

// Secrets can come from a flag, a file or an environment variable; the environment variable is used only when neither the flag nor the file is given.
const (
	envAuthSecret = "AETHER_AUTH_SECRET"
	envAdminToken = "AETHER_ADMIN_TOKEN"
	// minPublicSecretLen is the shortest -auth-secret (when a game or account listener is public) and -admin-token (when -metrics is public) the server accepts: 32 bytes, the size of the HMAC-SHA256 key, so neither can be guessed.
	minPublicSecretLen = 32
)

// resolveSecret returns the secret named flagName from its flag value, the file at path (trimmed), or the environment variable env, in that order. Giving both the flag and the file is refused as ambiguous.
func resolveSecret(flagName, value, path, env string, getenv func(string) string, readFile func(string) ([]byte, error)) (string, error) {
	value, path = strings.TrimSpace(value), strings.TrimSpace(path)
	switch {
	case value != "" && path != "":
		return "", fmt.Errorf("%s and %s-file are both set; use one", flagName, flagName)
	case path != "":
		raw, err := readFile(path)
		if err != nil {
			return "", fmt.Errorf("%s-file: %w", flagName, err)
		}
		s := strings.TrimSpace(string(raw))
		if s == "" {
			return "", fmt.Errorf("%s-file %s is empty", flagName, path)
		}
		return s, nil
	case value != "":
		return value, nil
	default:
		return strings.TrimSpace(getenv(env)), nil
	}
}

// weakSecretRefusal refuses a short -auth-secret when a game or account listener is public, and a short -admin-token when -metrics is public: a short secret there can be guessed online.
func weakSecretRefusal(rc runConfig) error {
	if secret := strings.TrimSpace(rc.authSecret); secret != "" && len(secret) < minPublicSecretLen {
		for _, addr := range []string{rc.wsAddr, rc.udpAddr, rc.authAddr} {
			if addr != "" && !isLoopbackAddr(addr) {
				return fmt.Errorf("refusing to start: -auth-secret is %d bytes but %q is public; use at least %d random bytes (for example `openssl rand -base64 48`)", len(secret), addr, minPublicSecretLen)
			}
		}
	}
	if token := strings.TrimSpace(rc.adminToken); token != "" && len(token) < minPublicSecretLen && rc.metricsAddr != "" && !isLoopbackAddr(rc.metricsAddr) {
		return fmt.Errorf("refusing to start: -admin-token is %d bytes but -metrics %q is public; use at least %d random bytes", len(token), rc.metricsAddr, minPublicSecretLen)
	}
	return nil
}

func run(ctx context.Context, rc runConfig, logger *slog.Logger) error {
	if logger == nil {
		logger = discardLogger()
	}
	authFails := &authFailureCounter{}
	logger = slog.New(authFails.wrap(logger.Handler()))
	if err := validateConfig(rc); err != nil {
		return err
	}
	adminToken := strings.TrimSpace(rc.adminToken)
	secret := strings.TrimSpace(rc.authSecret)
	tlsCfg, err := loadTLSConfig(rc.tlsCert, rc.tlsKey)
	if err != nil {
		return err
	}
	proxies, err := auth.ParseTrustedProxies(rc.trustedProxies)
	if err != nil {
		return fmt.Errorf("-trusted-proxies: %w", err)
	}
	bundle, err := data.Load()
	if err != nil {
		return fmt.Errorf("load game data: %w", err)
	}
	if len(rc.gmUsers) > 0 {
		rc.serverCfg.GMNames = append([]string(nil), rc.gmUsers...)
	}
	now := rc.now
	if now == nil {
		now = time.Now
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
	sqlStore, _ := rawStore.(*progression.SQLStore)
	if strings.TrimSpace(rc.backupDir) != "" && (sqlStore == nil || sqlStore.Dialect() != progression.DialectSQLite) {
		return errors.New("-backup-dir needs the SQLite store (-save-dir or a SQLite -db); back up PostgreSQL with pg_dump")
	}
	audit, ok := rawStore.(progression.AuditStore)
	if !ok {
		audit = progression.NewMemoryStore()
		logger.Warn("the character store keeps no audit table; admin audit rows live in memory only", "event", "audit.memory")
	}

	if secret != "" {
		rc.serverCfg.RequireAuth = true
		rc.serverCfg.AuthVerify = loggingJoinVerifier(auth.JoinVerifier(secret, accounts, now), logger)
		rc.serverCfg.AuthPrecheck = loggingJoinPrecheck(auth.JoinTokenPrecheck(secret, now), logger)
		rc.serverCfg.AccountCharacters = auth.AccountCharacters(accounts)
		if rc.behindProxy && tlsCfg == nil {
			logger.Info("plaintext listeners behind a TLS-terminating reverse proxy (-behind-proxy)", "event", "config.behind_proxy")
		}
		if rc.allowAnyOrigin && len(rc.allowedOrigins) == 0 && rc.wsAddr != "" && !isLoopbackAddr(rc.wsAddr) {
			logger.Warn("-allow-any-origin: any website can open WebSockets to this server from a player's browser; development only", "event", "config.any_origin")
		}
	} else {
		logger.Warn("-auth-secret is empty: join authentication is DISABLED and any client can log in as any character name; set -auth-secret on public servers", "event", "config.anonymous")
	}
	// One registry across the WebSocket and UDP servers so a character cannot be online on both transports.
	if rc.serverCfg.NameLocks == nil {
		rc.serverCfg.NameLocks = server.NewNameLocks()
	}
	// One chat hub too, so world chat, party chat and whispers reach players on either transport.
	if rc.serverCfg.Chat == nil {
		rc.serverCfg.Chat = server.NewChatHub()
	}

	// The transports ping every connection (WebSocket ping frames, UDP keepalives) every third of the heartbeat timeout and drop one that stays silent for the whole timeout, so a half-open connection is noticed within it.
	heartbeat := rc.heartbeatTimeout
	if heartbeat <= 0 {
		heartbeat = defaultHeartbeatTimeout
	}
	netAuth := netplay.Auth{IdleTimeout: heartbeat}
	rc.serverCfg.MinClientVersion = uint16(rc.minClientVersion)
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
	// The hub seeds a sample report for the offline demo; a dedicated server's moderation queue starts empty.
	opsHub.ResetReports()
	// Letters (auction proceeds, refunds) for a soft-deleted character go into its deletion record, so a restore brings them back.
	if trash, ok := accounts.(progression.CharacterTrash); ok {
		opsHub.AttachCharacterTrash(trash)
	}
	if sanctions, ok := rawStore.(progression.SanctionStore); ok {
		if err := opsHub.AttachSanctionStore(sanctions); err != nil {
			return fmt.Errorf("load persisted bans: %w", err)
		}
	}
	opsHub.OnSanction(func(target string, kind uint8, reason string) {
		what := "ban"
		if kind == 1 {
			what = "mute"
		}
		if kind == 0 && sim.IsCheatLockout(reason) {
			what = "cheat_kick"
		}
		logger.Info("sanction applied", "event", "sanction."+what, "player", target, "reason", reason)
	})
	if err := configureOps(rc, opsHub, rawStore); err != nil {
		return err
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
		health.AddCollector(authFails.collector())
	}

	matchLog := func(what string) func(uint64) {
		return func(roomID uint64) {
			logger.Info("room "+what, "event", "room."+what, "room", fmt.Sprintf("dungeon-%d", roomID))
		}
	}
	rc.serverCfg.OnMatchStart = chainRoomHook(rc.serverCfg.OnMatchStart, matchLog("started"))
	rc.serverCfg.OnMatchStop = chainRoomHook(rc.serverCfg.OnMatchStop, matchLog("stopped"))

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
		logger.Info("listening", "event", "listen", "transport", "ws", "url", fmt.Sprintf("%s://%s", scheme, ws.Addr()))
		cfg := rc.serverCfg
		cfg.Health = health
		cfg.TransportName = "ws"
		srv := server.New(ws, cfg)
		instrumentServer(srv, "ws", logger)
		servers = append(servers, srv)
		closers = append(closers, ws.Close)
	}

	if rc.udpAddr != "" {
		udp, err := netplay.ListenUDPServer(rc.udpAddr, 1, netAuth)
		if err != nil {
			closeAll()
			return fmt.Errorf("listen udp %s: %w", rc.udpAddr, err)
		}
		logger.Info("listening", "event", "listen", "transport", "udp", "url", fmt.Sprintf("udp://%s", udp.Addr()), "pubkey", hex.EncodeToString(udp.PublicKey().Bytes()))
		cfg := rc.serverCfg
		cfg.Health = health
		cfg.TransportName = "udp"
		srv := server.New(udp, cfg)
		instrumentServer(srv, "udp", logger)
		servers = append(servers, srv)
		closers = append(closers, udp.Close)
	}

	if health != nil {
		// Room, tick, player, snapshot, instance queue, anti-cheat and economy series need the servers, which exist only now.
		health.AddCollector(server.RuntimeCollector(servers...))
		health.AddCollector(server.OpsCollector(opsHub, servers...))
	}

	var svc *auth.Service
	if rc.authAddr != "" || secret != "" {
		svc = &auth.Service{
			Secret:         secret,
			Accounts:       accounts,
			Profiles:       rc.serverCfg.Store,
			BcryptCost:     rc.bcryptCost,
			IsOnline:       rc.serverCfg.NameLocks.Held,
			IsBanned:       opsHub.IsBanned,
			AllowedOrigins: rc.allowedOrigins,
			TrustedProxies: proxies,
			Logger:         logger,
			Now:            rc.now,
			// A deleted character leaves its guild (handing leadership over), friend lists, invites and the leaderboards.
			OnCharacterDeleted: social.ForgetCharacter,
			PauseMail:          opsHub.PauseOfflineMail,
		}
		if rc.registerLimit > 0 {
			svc.RegisterLimiter = auth.NewRateLimiter(rc.registerLimit, auth.DefaultRegisterWindow)
		}
	}
	if rc.authAddr != "" {
		handler := accountMux(svc.Handler(), motdHandler(opsHub, rc.allowedOrigins, rc.serverCfg.MinClientVersion))
		addr, err := serveHTTP(rc.authAddr, tlsCfg, handler, logger, "account API", &closers)
		if err != nil {
			closeAll()
			return err
		}
		scheme := "http"
		if tlsCfg != nil {
			scheme = "https"
		}
		logger.Info("account API listening", "event", "listen", "transport", "account-api", "url", fmt.Sprintf("%s://%s", scheme, addr), "bcrypt_cost", svc.Cost())
	}

	admin := &adminAPI{
		token:      adminToken,
		hub:        opsHub,
		store:      saves,
		saves:      saves,
		accounts:   accounts,
		audit:      audit,
		sql:        sqlStore,
		backupDir:  strings.TrimSpace(rc.backupDir),
		backupKeep: rc.backupKeep,
		bundle:     bundle,
		servers:    func() []*server.Server { return servers },
		names:      rc.serverCfg.NameLocks,
		logger:     logger,
		started:    now(),
		now:        rc.now,
	}
	if secret != "" {
		admin.accountsSvc = svc
	}
	if rc.metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("/", health)
		registerAdminRoutes(mux, admin)
		metricsTLS := metricsTLSConfig(rc.metricsAddr, tlsCfg)
		addr, err := serveHTTP(rc.metricsAddr, metricsTLS, mux, logger, "metrics", &closers)
		if err != nil {
			closeAll()
			return err
		}
		scheme := "http"
		if metricsTLS != nil {
			scheme = "https"
		}
		logger.Info("health, metrics and admin API listening", "event", "listen", "transport", "metrics", "url", fmt.Sprintf("%s://%s", scheme, addr))
	}

	defer closeAll()

	// The rooms run until the shutdown countdown after ctx ends (SIGTERM/SIGINT) has finished, not until ctx itself ends.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stopping := make(chan time.Time, 1)
	go func() {
		select {
		case <-ctx.Done():
			drainServers(runCtx, servers, health, rc.shutdownCountdown, logger)
			stopping <- time.Now()
			cancel()
		case <-runCtx.Done():
		}
	}()

	var bg sync.WaitGroup
	bg.Go(func() { logSaveQueue(runCtx, saves, saveQueueLogInterval, logger) })
	bg.Go(func() { logPresence(runCtx, opsHub, rc.presenceLogEvery, logger) })
	if admin.accountsSvc != nil {
		bg.Go(func() { purgeDeletedCharacters(runCtx, admin.accountsSvc, deletedPurgeInterval, logger) })
	}
	if rc.backupInterval > 0 {
		bg.Go(func() { scheduleBackups(runCtx, admin, rc.backupInterval, logger) })
	}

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
	flushed := make(chan struct{})
	go func() {
		defer close(flushed)
		wg.Wait()
		close(errCh)
		cancel()
		bg.Wait()
		// Write the last guild, Auction House and friend changes the stopped rooms made.
		if err := social.Flush(); err != nil {
			logger.Error("shutdown: social registry writes failed", "event", "shutdown.social", "err", err, "pending", social.Stats().Pending)
		}
		// Bans, mutes and expiry prunes are written by a background writer; wait for it so a sanction issued just before shutdown is not lost.
		if err := opsHub.FlushSanctions(); err != nil {
			logger.Error("shutdown: sanction writes failed", "event", "shutdown.sanctions", "err", err)
		}
		// Every server has stopped and each room's OnStop has queued and flushed its players, so this final flush writes whatever is left (retries, offline mail) before the store closes.
		if err := saves.Close(); err != nil {
			logger.Error("shutdown: some character saves could not be written", "event", "save.error", "err", err, "queue", saves.Stats().String())
		} else {
			logger.Info("shutdown: character saves flushed", "event", "shutdown.saves", "queue", saves.Stats().String())
		}
	}()
	select {
	case <-flushed:
	case <-runCtx.Done():
		// The countdown ended (or a server failed): stopping the rooms and flushing every profile, social and sanction write must finish within the flush bound.
		flushTimeout := rc.shutdownFlushTimeout
		if flushTimeout <= 0 {
			flushTimeout = defaultShutdownFlushTimeout
		}
		timer := time.NewTimer(flushTimeout)
		defer timer.Stop()
		select {
		case <-flushed:
		case <-timer.C:
			logger.Error("shutdown: stopping rooms and flushing saves exceeded the flush bound", "event", "shutdown.timeout", "timeout", flushTimeout.String(), "queue", saves.Stats().String(), "social_pending", social.Stats().Pending)
			return fmt.Errorf("shutdown: rooms and saves not flushed within %s", flushTimeout)
		}
	}
	select {
	case at := <-stopping:
		logger.Info("shutdown complete", "event", "shutdown.done", "flush", time.Since(at).String())
	default:
	}

	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func chainRoomHook(prev, next func(uint64)) func(uint64) {
	if prev == nil {
		return next
	}
	return func(id uint64) {
		prev(id)
		next(id)
	}
}

// saveQueueLogInterval is how often logSaveQueue checks the save queue for new write failures.
const saveQueueLogInterval = 30 * time.Second

// logSaveQueue logs the save queue's state whenever new write failures appeared since the last check, and once more when the failures clear, until ctx ends. It complements the /metrics gauges for deployments that run without -metrics.
func logSaveQueue(ctx context.Context, saves *progression.SaveQueue, every time.Duration, logger *slog.Logger) {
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
			attrs := []any{"event", "save.error", "failing", st.Failing, "pending", st.Pending, "failures", st.Failures}
			if st.LastError != nil {
				attrs = append(attrs, "err", st.LastError.Error())
			}
			logger.Error("character save writes are failing and will be retried", attrs...)
		case wasFailing && st.Failing == 0:
			logger.Info("character save writes recovered", "event", "save.recovered", "queue", st.String())
		}
		lastFailures = st.Failures
		wasFailing = st.Failing > 0
	}
}

// purgeDeletedCharacters drops soft-deleted characters past their retention now and then every interval until ctx ends.
func purgeDeletedCharacters(ctx context.Context, svc *auth.Service, every time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if n, err := svc.PurgeDeletedCharacters(); err != nil {
			logger.Error("purging deleted characters failed", "event", "character.purge.error", "err", err)
		} else if n > 0 {
			logger.Info("purged deleted characters past retention", "event", "character.purge", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// scheduleBackups takes a backup every interval, keeping the newest backupKeep, until ctx ends.
func scheduleBackups(ctx context.Context, admin *adminAPI, every time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		path, err := admin.takeBackup(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Error("scheduled backup failed", "event", "backup.error", "dir", admin.backupDir, "err", err)
			continue
		}
		logger.Info("scheduled backup written", "event", "backup", "file", filepath.Base(path), "keep", admin.backupKeep)
	}
}

// serveHTTP starts an HTTP server for handler on addr (TLS when tlsCfg is set), registers its shutdown in closers and returns the bound address.
func serveHTTP(addr string, tlsCfg *tls.Config, handler http.Handler, logger *slog.Logger, what string, closers *[]func() error) (net.Addr, error) {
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
		WriteTimeout:      5 * time.Minute, // POST /admin/backup writes a whole database snapshot before answering
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.With("listener", what).Handler(), slog.LevelWarn),
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server error", "event", "http.error", "listener", what, "err", err)
		}
	}()
	*closers = append(*closers, func() error {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	})
	return ln.Addr(), nil
}

// ready backs /readyz: the character store must answer a ping within storePingTimeout, every server's Host loop must be running and draining its transport, and no running room's loop may have gone maxStall without starting a tick.
func ready(servers []*server.Server, pinger progression.Pinger, maxStall time.Duration, logger *slog.Logger) bool {
	if pinger != nil {
		ctx, cancel := context.WithTimeout(context.Background(), storePingTimeout)
		err := pinger.Ping(ctx)
		cancel()
		if err != nil {
			logger.Warn("readyz: store unreachable", "event", "readyz.store", "err", err)
			return false
		}
	}
	if len(servers) == 0 {
		return false
	}
	now := time.Now()
	for _, srv := range servers {
		if room, stalled := srv.StalledRoom(now, maxStall); stalled {
			logger.Warn("readyz: room loop stalled", "event", "readyz.room_stall", "room", fmt.Sprintf("dungeon-%d", room), "max_stall", maxStall.String())
			return false
		}
		if !srv.Healthy(now, maxStall) {
			return false
		}
	}
	return true
}
