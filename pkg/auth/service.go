package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// MaxCharactersPerAccount matches the eight roster slots of the character-select screen.
const MaxCharactersPerAccount = 8

// Default login throttling: attempts (login, register and password change together) per client IP per window.
const (
	DefaultLoginLimit  = 10
	DefaultLoginWindow = time.Minute
)

// Default per-account lockout: failed logins (and failed password-change attempts) per canonical account name per window, counted across every client IP.
const (
	DefaultAccountFailLimit  = 10
	DefaultAccountFailWindow = 15 * time.Minute
)

// Default registration throttling: new accounts per client IP per window, on top of the shared login limit.
const (
	DefaultRegisterLimit  = 20
	DefaultRegisterWindow = time.Hour
)

// MinProductionBcryptCost is the lowest bcrypt work factor the dedicated server accepts; Service defaults to it (bcrypt.DefaultCost). Tests may lower BcryptCost on their own Service for speed.
const MinProductionBcryptCost = bcrypt.DefaultCost

// maxBodyBytes bounds every JSON request body.
const maxBodyBytes = 4 << 10

// Credentials is the body of POST /auth/register and POST /auth/login.
type Credentials struct {
	Account  string `json:"account"`
	Password string `json:"password"`
}

// Character is one roster entry. Profile carries only what character select renders (name, class, gender, level, appearance, equipment); JoinToken authorizes MsgJoin for this character until JoinTokenExpires (unix seconds).
type Character struct {
	Profile          progression.ProfileSnapshot `json:"profile"`
	JoinToken        string                      `json:"joinToken,omitempty"`
	JoinTokenExpires int64                       `json:"joinTokenExpires,omitempty"`
}

// DeletedCharacterInfo is a soft-deleted character the account can still restore until PurgeAt (unix seconds).
type DeletedCharacterInfo struct {
	Name      string `json:"name"`
	Class     uint8  `json:"class"`
	Level     int    `json:"level"`
	DeletedAt int64  `json:"deletedAt"`
	PurgeAt   int64  `json:"purgeAt"`
}

// LoginResponse answers a successful register, login or password change.
type LoginResponse struct {
	Account        string                 `json:"account"`
	Session        string                 `json:"session"`
	SessionExpires int64                  `json:"sessionExpires"`
	Characters     []Character            `json:"characters"`
	Deleted        []DeletedCharacterInfo `json:"deleted,omitempty"`
}

// RosterResponse answers GET /auth/characters.
type RosterResponse struct {
	Characters []Character            `json:"characters"`
	Deleted    []DeletedCharacterInfo `json:"deleted,omitempty"`
}

// CreateCharacterRequest is the body of POST /auth/characters.
type CreateCharacterRequest struct {
	Name       string              `json:"name"`
	Class      uint8               `json:"class"`
	Gender     uint8               `json:"gender"`
	Appearance protocol.Appearance `json:"appearance"`
}

// DeleteCharacterRequest is the body of POST /auth/characters/delete. Confirm must repeat the character name (compared like character names: trimmed, case-insensitive), so a deletion is never sent by accident.
type DeleteCharacterRequest struct {
	Name    string `json:"name"`
	Confirm string `json:"confirm"`
}

// RestoreCharacterRequest is the body of POST /auth/characters/restore.
type RestoreCharacterRequest struct {
	Name string `json:"name"`
}

// ChangePasswordRequest is the body of POST /auth/password.
type ChangePasswordRequest struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

// InfoResponse answers GET /auth/info. Anonymous servers accept any character name without a token, so clients skip login there.
type InfoResponse struct {
	Anonymous bool `json:"anonymous"`
}

// ErrorResponse is the body of every non-2xx answer; Message is user-facing.
type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"error"`
}

// Restore errors returned by RestoreDeletedCharacter.
var (
	ErrNoDeletedCharacter = errors.New("auth: no restorable deleted character with that name")
	ErrRosterFull         = errors.New("auth: the account's roster is full")
	ErrRestoreUnsupported = errors.New("auth: the account store keeps no deleted characters")
)

// Service serves the account HTTP API. With an empty Secret it runs in anonymous mode: only /auth/info answers, reporting that no login is needed.
type Service struct {
	Secret   string
	Accounts progression.AccountStore
	Profiles progression.Store
	// TokenTTL is the lifetime of issued session and join tokens; zero uses DefaultTokenTTL, and anything above MaxTokenTTL is clamped to it.
	TokenTTL time.Duration
	// BcryptCost is the bcrypt work factor; zero uses MinProductionBcryptCost.
	BcryptCost int
	// Limiter throttles login, register and password-change attempts per client IP; nil uses DefaultLoginLimit per DefaultLoginWindow.
	Limiter *RateLimiter
	// AccountLimiter caps failed logins per account name regardless of client IP, so a botnet cannot guess one account's password at Limiter's rate from every address; nil uses DefaultAccountFailLimit per DefaultAccountFailWindow.
	AccountLimiter *RateLimiter
	// RegisterLimiter caps account registrations per client IP; nil uses DefaultRegisterLimit per DefaultRegisterWindow.
	RegisterLimiter *RateLimiter
	// TrustedProxies lists the reverse proxies (for example the TLS terminator) whose X-Forwarded-For header names the real client. Requests from other peers are keyed by their TCP address and their X-Forwarded-For is ignored.
	TrustedProxies []netip.Prefix
	// IsOnline reports whether a character is currently in the game; online characters cannot be deleted.
	IsOnline func(name string) bool
	// IsBanned reports an active ban on a character name; an account with a banned character (live or deleted) cannot create characters. Nil skips the check.
	IsBanned func(name string) (string, bool)
	// OnCharacterDeleted runs after a character's save was deleted, so the game server can drop it from the shared registries (guild roster, friends, invites, leaderboards). Nil skips it.
	OnCharacterDeleted func(name string)
	// PauseMail stops the game server's background mail deliveries into a character's save (or its deletion record) until the returned resume runs; deletion and restore hold it while they move the save, so a letter written meanwhile is neither lost nor written back over the move. Nil skips it.
	PauseMail func(name string) (resume func())
	// AllowedOrigins lists browser Origins allowed to call the API cross-origin (CORS). Empty sends no CORS headers at all, so only same-origin pages (and non-browser clients) can use the API.
	AllowedOrigins []string
	// Logger receives account events (registrations, logins, failed logins, throttling, password changes, deletions). Passwords and tokens are never logged. Nil discards.
	Logger *slog.Logger
	// Now is the clock; nil uses time.Now.
	Now func() time.Time

	once      sync.Once
	dummyHash []byte
	bundle    *data.Bundle
	bundleErr error
	createMu  sync.Mutex // serializes character creation, deletion and restore so the per-account cap cannot be raced past
	// nameKeysFilled marks the one-time backfill of the name key index (guarded by createMu).
	nameKeysFilled bool
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (s *Service) ttl() time.Duration {
	if s.TokenTTL > 0 {
		return min(s.TokenTTL, MaxTokenTTL)
	}
	return DefaultTokenTTL
}

func (s *Service) cost() int {
	if s.BcryptCost > 0 {
		return s.BcryptCost
	}
	return MinProductionBcryptCost
}

// Cost reports the bcrypt work factor new password hashes use.
func (s *Service) Cost() int { return s.cost() }

func (s *Service) init() {
	s.once.Do(func() {
		if s.Limiter == nil {
			s.Limiter = NewRateLimiter(DefaultLoginLimit, DefaultLoginWindow)
		}
		if s.AccountLimiter == nil {
			s.AccountLimiter = NewRateLimiter(DefaultAccountFailLimit, DefaultAccountFailWindow)
		}
		if s.RegisterLimiter == nil {
			s.RegisterLimiter = NewRateLimiter(DefaultRegisterLimit, DefaultRegisterWindow)
		}
		// Unknown accounts still pay for one bcrypt comparison so response timing does not reveal which account names exist.
		s.dummyHash, _ = bcrypt.GenerateFromPassword([]byte("aether-dummy-password"), s.cost())
		s.bundle, s.bundleErr = data.Load()
	})
}

// Handler returns the account API mux.
func (s *Service) Handler() http.Handler {
	s.init()
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/info", s.handleInfo)
	mux.HandleFunc("/auth/register", s.handleRegister)
	mux.HandleFunc("/auth/login", s.handleLogin)
	mux.HandleFunc("/auth/password", s.handleChangePassword)
	mux.HandleFunc("/auth/characters", s.handleCharacters)
	mux.HandleFunc("/auth/characters/delete", s.handleDeleteCharacter)
	mux.HandleFunc("/auth/characters/restore", s.handleRestoreCharacter)
	return s.cors(mux)
}

func (s *Service) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && s.originAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// originAllowed reports whether a cross-origin browser request from origin may read API responses. With no AllowedOrigins configured no cross-origin page may: the browser then enforces the same-origin policy.
func (s *Service) originAllowed(origin string) bool {
	if len(s.AllowedOrigins) == 0 {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	norm := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, allowed := range s.AllowedOrigins {
		a := strings.TrimRight(strings.ToLower(strings.TrimSpace(allowed)), "/")
		if a == "*" || a == norm {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, ErrorResponse{Code: code, Message: msg})
}

func writeValidation(w http.ResponseWriter, err error) bool {
	var ve *ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusBadRequest, ve.Code, ve.Message)
		return true
	}
	return false
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不受支持")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式错误")
		return false
	}
	return true
}

// clientIP is the rate-limit key of a request: the TCP peer address, unless the peer is one of TrustedProxies. X-Forwarded-For is client-controlled, so only the entries appended by trusted proxies count: the list is walked from the right and the first address that is not a trusted proxy is the client.
func (s *Service) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !s.trustedProxy(peer) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			// A malformed entry cannot be trusted further left; key on the last trusted hop instead.
			break
		}
		hop = hop.Unmap()
		if !s.trustedProxy(hop) {
			return hop.String()
		}
		host = hop.String()
	}
	return host
}

func (s *Service) trustedProxy(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range s.TrustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// ParseTrustedProxies parses a comma-separated list of CIDR prefixes or single IP addresses.
func ParseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "/") {
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("trusted proxy %q: %w", part, err)
			}
			out = append(out, p.Masked())
			continue
		}
		ip, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q: %w", part, err)
		}
		ip = ip.Unmap()
		out = append(out, netip.PrefixFrom(ip, ip.BitLen()))
	}
	return out, nil
}

func (s *Service) enabled(w http.ResponseWriter) bool {
	if s.Secret == "" || s.Accounts == nil {
		writeError(w, http.StatusServiceUnavailable, "accounts_disabled", "该服务器未启用账号系统，无需登录")
		return false
	}
	return true
}

func (s *Service) handleInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不受支持")
		return
	}
	writeJSON(w, http.StatusOK, InfoResponse{Anonymous: s.Secret == ""})
}

func (s *Service) throttle(w http.ResponseWriter, r *http.Request, what string) bool {
	if !s.Limiter.Allow(s.clientIP(r), s.now()) {
		s.log().Warn("auth throttled", "event", "auth.throttled", "what", what, "ip", s.clientIP(r))
		w.Header().Set("Retry-After", fmt.Sprint(int(s.Limiter.Window/time.Second)))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "尝试过于频繁，请稍后再试")
		return false
	}
	return true
}

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.enabled(w) {
		return
	}
	var req Credentials
	if !decodeBody(w, r, &req) {
		return
	}
	if !s.throttle(w, r, "register") {
		return
	}
	ip := s.clientIP(r)
	if !s.RegisterLimiter.Allow(ip, s.now()) {
		s.log().Warn("registration throttled", "event", "auth.register.throttled", "ip", ip)
		w.Header().Set("Retry-After", fmt.Sprint(int(s.RegisterLimiter.Window/time.Second)))
		writeError(w, http.StatusTooManyRequests, "register_limited", "该网络注册账号过于频繁，请稍后再试")
		return
	}
	name, err := NormalizeAccountName(req.Account)
	if err != nil {
		writeValidation(w, err)
		return
	}
	if err := ValidatePassword(req.Password); err != nil {
		writeValidation(w, err)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), s.cost())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "注册失败，请稍后再试")
		return
	}
	err = s.Accounts.CreateAccount(progression.Account{Name: name, PasswordHash: string(hash), CreatedAt: s.now()})
	if errors.Is(err, progression.ErrAccountExists) {
		writeError(w, http.StatusConflict, "account_exists", "该账号已被注册")
		return
	}
	if err != nil {
		s.log().Error("registration failed", "event", "auth.register.error", "account", name, "ip", ip, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "注册失败，请稍后再试")
		return
	}
	s.log().Info("account registered", "event", "auth.register", "account", name, "ip", ip)
	acct, ok, err := s.Accounts.LoadAccount(name)
	if err != nil || !ok {
		writeError(w, http.StatusInternalServerError, "internal", "注册失败，请稍后再试")
		return
	}
	s.writeLogin(w, r, http.StatusCreated, acct)
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.enabled(w) {
		return
	}
	var req Credentials
	if !decodeBody(w, r, &req) {
		return
	}
	if !s.throttle(w, r, "login") {
		return
	}
	ip := s.clientIP(r)
	name := progression.CanonicalAccountName(req.Account)
	if s.AccountLimiter.Blocked(name, s.now()) {
		s.log().Warn("login refused: account locked", "event", "auth.login.locked", "account", name, "ip", ip)
		w.Header().Set("Retry-After", fmt.Sprint(int(s.AccountLimiter.Window/time.Second)))
		writeError(w, http.StatusTooManyRequests, "account_locked", "该账号密码错误次数过多，请稍后再试")
		return
	}
	acct, ok, err := s.Accounts.LoadAccount(name)
	if err != nil {
		s.log().Error("login failed: store error", "event", "auth.login.error", "account", name, "ip", ip, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "登录失败，请稍后再试")
		return
	}
	hash := s.dummyHash
	if ok {
		hash = []byte(acct.PasswordHash)
	}
	pwOK := bcrypt.CompareHashAndPassword(hash, []byte(req.Password)) == nil
	if !ok || !pwOK {
		s.AccountLimiter.Allow(name, s.now())
		reason := "wrong password"
		if !ok {
			reason = "unknown account"
		}
		s.log().Warn("login failed", "event", "auth.login.failed", "account", name, "ip", ip, "reason", reason)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "账号或密码错误")
		return
	}
	s.log().Info("login", "event", "auth.login", "account", acct.Name, "ip", ip)
	s.writeLogin(w, r, http.StatusOK, acct)
}

func (s *Service) writeLogin(w http.ResponseWriter, r *http.Request, status int, acct progression.Account) {
	roster, deleted, err := s.roster(acct)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "读取角色列表失败")
		return
	}
	exp := s.now().Add(s.ttl()).Unix()
	s.log().Info("session issued", "event", "auth.session.issued", "account", acct.Name, "ip", s.clientIP(r), "expires", exp)
	writeJSON(w, status, LoginResponse{
		Account:        acct.Name,
		Session:        SignSessionTokenGen(s.Secret, acct.Name, acct.TokenGen, exp),
		SessionExpires: exp,
		Characters:     roster,
		Deleted:        deleted,
	})
}

// session authenticates the bearer session token and returns its account. A token signed for an older token generation (before a password change) is refused.
func (s *Service) session(w http.ResponseWriter, r *http.Request) (progression.Account, bool) {
	if !s.enabled(w) {
		return progression.Account{}, false
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	tok, found := strings.CutPrefix(raw, "Bearer ")
	if !found {
		writeError(w, http.StatusUnauthorized, "unauthorized", "登录已失效，请重新登录")
		return progression.Account{}, false
	}
	name, gen, err := VerifySessionTokenGen(s.Secret, tok, s.now())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "登录已失效，请重新登录")
		return progression.Account{}, false
	}
	acct, ok, err := s.Accounts.LoadAccount(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "读取账号失败，请稍后再试")
		return progression.Account{}, false
	}
	if !ok || acct.TokenGen != gen {
		s.log().Warn("revoked session refused", "event", "auth.session.revoked", "account", name, "ip", s.clientIP(r))
		writeError(w, http.StatusUnauthorized, "unauthorized", "登录已失效，请重新登录")
		return progression.Account{}, false
	}
	return acct, true
}

// rosterProfile trims a stored snapshot to what character select renders.
func rosterProfile(snap progression.ProfileSnapshot) progression.ProfileSnapshot {
	return progression.ProfileSnapshot{
		Version:    snap.Version,
		Name:       snap.Name,
		Class:      snap.Class,
		Gender:     snap.Gender,
		Appearance: snap.Appearance,
		Level:      snap.Level,
		Equipment:  snap.Equipment,
	}
}

func (s *Service) character(acct progression.Account, snap progression.ProfileSnapshot) Character {
	exp := s.now().Add(s.ttl()).Unix()
	return Character{
		Profile:          rosterProfile(snap),
		JoinToken:        SignJoinTokenGen(s.Secret, acct.Name, snap.Name, acct.TokenGen, exp),
		JoinTokenExpires: exp,
	}
}

// roster lists the account's characters with fresh join tokens, and its restorable soft-deleted characters. A bound name without a save yet (its creation save failed after binding) is listed at level 1 so the player can still enter with it. Deleted characters past their retention are purged on the way.
func (s *Service) roster(acct progression.Account) ([]Character, []DeletedCharacterInfo, error) {
	out := make([]Character, 0, len(acct.Characters))
	for _, name := range acct.Characters {
		snap, found, err := s.Profiles.Load(name)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			snap = progression.ProfileSnapshot{Name: name, Level: 1, Appearance: protocol.DefaultAppearance(0)}
		}
		out = append(out, s.character(acct, snap))
	}
	trash, ok := s.Accounts.(progression.CharacterTrash)
	if !ok {
		return out, nil, nil
	}
	list, err := trash.TrashedCharacters(acct.Name)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	var deleted []DeletedCharacterInfo
	for _, d := range list {
		if !now.Before(d.PurgeAt()) {
			s.purge(trash, d)
			continue
		}
		info := DeletedCharacterInfo{Name: d.Name, DeletedAt: d.DeletedAt.Unix(), PurgeAt: d.PurgeAt().Unix(), Level: 1}
		if d.HasSave {
			info.Class, info.Level = d.Snapshot.Class, max(1, d.Snapshot.Level)
		}
		deleted = append(deleted, info)
	}
	return out, deleted, nil
}

func (s *Service) purge(trash progression.CharacterTrash, d progression.DeletedCharacter) bool {
	if err := trash.RemoveTrashed(d.Name); err != nil {
		s.log().Error("purge of deleted character failed", "event", "auth.character.purge.error", "account", d.Account, "player", d.Name, "err", err)
		return false
	}
	s.log().Info("deleted character purged", "event", "auth.character.purged", "account", d.Account, "player", d.Name, "deleted_at", d.DeletedAt)
	return true
}

// PurgeDeletedCharacters permanently drops every soft-deleted character whose retention ended by now and returns how many it purged. The names stay reserved for their accounts.
func (s *Service) PurgeDeletedCharacters() (int, error) {
	trash, ok := s.Accounts.(progression.CharacterTrash)
	if !ok {
		return 0, nil
	}
	list, err := trash.TrashedBefore(s.now().Add(-progression.CharacterDeletionRetention))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		if s.purge(trash, d) {
			n++
		}
	}
	return n, nil
}

func (s *Service) handleCharacters(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.session(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		roster, deleted, err := s.roster(acct)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "读取角色列表失败")
			return
		}
		writeJSON(w, http.StatusOK, RosterResponse{Characters: roster, Deleted: deleted})
	case http.MethodPost:
		var req CreateCharacterRequest
		if !decodeBody(w, r, &req) {
			return
		}
		s.createCharacter(w, acct, req)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不受支持")
	}
}

// ValidateNewCharacterName checks the name of a character being created: ValidateCharacterName's wire rules plus the server name filter (progression.ValidateCharacterName: 3 to 16 characters from the allowed script set, no reserved or filtered names). It returns the normalized name.
func ValidateNewCharacterName(raw string) (string, error) {
	if _, err := ValidateCharacterName(raw); err != nil {
		return "", err
	}
	name, err := progression.ValidateCharacterName(raw)
	if err != nil {
		var ne *progression.NameError
		if errors.As(err, &ne) {
			return "", &ValidationError{Code: ne.Code, Message: ne.Message}
		}
		return "", &ValidationError{Code: "invalid_name", Message: err.Error()}
	}
	return name, nil
}

// nameKeys returns the store holding the name uniqueness index, if any.
func (s *Service) nameKeys() progression.NameKeyStore {
	if ks, ok := s.Accounts.(progression.NameKeyStore); ok {
		return ks
	}
	if ks, ok := s.Profiles.(progression.NameKeyStore); ok {
		return ks
	}
	return nil
}

// backfillNameKeys indexes the saved characters that predate the name key index, once per process (called with createMu held). A failure is retried on the next creation.
func (s *Service) backfillNameKeys(ks progression.NameKeyStore) {
	if s.nameKeysFilled {
		return
	}
	snaps, err := s.Profiles.List()
	if err != nil {
		s.log().Error("name key backfill failed", "event", "auth.namekeys.error", "err", err)
		return
	}
	for _, snap := range snaps {
		key := progression.NameKey(snap.Name)
		if key == "" {
			continue
		}
		if _, taken, err := ks.NameKeyOwner(key); err != nil || taken {
			continue
		}
		_ = ks.ClaimNameKey(key, snap.Name)
	}
	s.nameKeysFilled = true
}

// lookAlikeTaken reports whether another existing character's name has the same confusable skeleton as name (differs only by case or look-alike characters).
func (s *Service) lookAlikeTaken(ks progression.NameKeyStore, name string) (bool, error) {
	owner, ok, err := ks.NameKeyOwner(progression.NameKey(name))
	if err != nil || !ok || progression.CanonicalName(owner) == progression.CanonicalName(name) {
		return false, err
	}
	// The index can outlive a purged character: only a name some account still owns (or a save still holds) blocks the look-alike.
	if _, owned, err := s.Accounts.CharacterOwner(owner); err != nil || owned {
		return owned, err
	}
	_, saved, err := s.Profiles.Load(owner)
	return saved, err
}

func (s *Service) createCharacter(w http.ResponseWriter, session progression.Account, req CreateCharacterRequest) {
	name, err := ValidateNewCharacterName(req.Name)
	if err != nil {
		writeValidation(w, err)
		return
	}
	if s.bundleErr != nil || s.bundle == nil {
		writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
		return
	}
	if n := len(s.bundle.Classes.Classes); n > 0 && int(req.Class) >= n {
		writeError(w, http.StatusBadRequest, "invalid_class", "职业不存在")
		return
	}

	s.createMu.Lock()
	defer s.createMu.Unlock()

	acct, ok, err := s.Accounts.LoadAccount(session.Name)
	if err != nil || !ok {
		writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
		return
	}
	// Bans are issued per character but apply to the whole account: a banned player cannot start over on a fresh character.
	if reason, banned := s.accountBan(acct.Name); banned {
		writeError(w, http.StatusForbidden, "account_banned", "账号已封禁（"+reason+"），无法创建角色")
		return
	}
	owner, owned, err := s.Accounts.CharacterOwner(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
		return
	}
	// A name this account deleted earlier is held by its tombstone; only this account may take it back, as a fresh character.
	reclaim := owned && owner == tombstoneAccount(acct.Name)
	if owned && owner != acct.Name && !reclaim {
		writeError(w, http.StatusConflict, "name_taken", fmt.Sprintf("角色名「%s」已被占用", name))
		return
	}
	if reclaim {
		owned = false
	}
	existing, hasSave, err := s.Profiles.Load(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
		return
	}
	if reclaim {
		// Any save left behind (an offline mail delivery racing the delete) belongs to the deleted character and is overwritten.
		hasSave = false
	}
	if owned {
		// Re-creating a character the account already owns returns it unchanged instead of overwriting its progress.
		if !hasSave {
			existing = progression.ProfileSnapshot{Name: name, Level: 1, Class: req.Class, Gender: req.Gender % 2, Appearance: req.Appearance.Normalize()}
		}
		writeJSON(w, http.StatusOK, s.character(acct, existing))
		return
	}
	if hasSave {
		// A save nobody owns predates accounts; it cannot be claimed by whoever asks first.
		writeError(w, http.StatusConflict, "name_taken", fmt.Sprintf("角色名「%s」已被占用", name))
		return
	}
	if len(acct.Characters) >= MaxCharactersPerAccount {
		writeError(w, http.StatusConflict, "roster_full", fmt.Sprintf("每个账号最多创建 %d 个角色", MaxCharactersPerAccount))
		return
	}
	ks := s.nameKeys()
	if ks != nil {
		s.backfillNameKeys(ks)
		taken, err := s.lookAlikeTaken(ks, name)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
			return
		}
		if taken {
			writeError(w, http.StatusConflict, "name_taken", fmt.Sprintf("角色名「%s」与已有角色名过于相似", name))
			return
		}
	}
	prof, err := progression.NewProfile(s.bundle, name, req.Class)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
		return
	}
	prof.Name = name
	prof.Class = req.Class
	prof.Gender = req.Gender % 2
	prof.Appearance = req.Appearance.Normalize()
	if reclaim {
		if err := s.Accounts.UnbindCharacter(tombstoneAccount(acct.Name), name); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
			return
		}
	}
	if err := s.Accounts.BindCharacter(acct.Name, name, s.now()); err != nil {
		if reclaim {
			_ = s.Accounts.BindCharacter(tombstoneAccount(acct.Name), name, s.now())
		}
		if errors.Is(err, progression.ErrCharacterTaken) {
			writeError(w, http.StatusConflict, "name_taken", fmt.Sprintf("角色名「%s」已被占用", name))
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "创建角色失败，请稍后再试")
		return
	}
	snap := prof.Snapshot()
	if err := s.Profiles.Save(snap); err != nil {
		_ = s.Accounts.UnbindCharacter(acct.Name, name)
		if reclaim {
			_ = s.Accounts.BindCharacter(tombstoneAccount(acct.Name), name, s.now())
		}
		writeError(w, http.StatusInternalServerError, "internal", "保存角色失败，请稍后再试")
		return
	}
	if ks != nil {
		if err := ks.ClaimNameKey(progression.NameKey(name), name); err != nil {
			s.log().Error("name key claim failed", "event", "auth.namekeys.error", "player", name, "err", err)
		}
	}
	if reclaim {
		// Taking the name back as a fresh character forfeits restoring the deleted one.
		if trash, ok := s.Accounts.(progression.CharacterTrash); ok {
			if d, found, err := trash.TrashedCharacter(name); err == nil && found {
				s.purge(trash, d)
			}
		}
	}
	s.log().Info("character created", "event", "auth.character.created", "account", acct.Name, "player", name)
	writeJSON(w, http.StatusCreated, s.character(acct, snap))
}

// JoinVerifier returns the MsgJoin check for a game server sharing this account store: the token must be valid for the character name, its issuing account must still own the character, and the token must carry the account's current token generation (a password change revokes older join tokens). With a nil store only the token is checked.
func JoinVerifier(secret string, accounts progression.AccountStore, now func() time.Time) func(name, token string) error {
	if now == nil {
		now = time.Now
	}
	return func(name, token string) error {
		account, gen, err := VerifyJoinTokenGen(secret, name, token, now())
		if err != nil {
			return err
		}
		if accounts == nil {
			return nil
		}
		owner, ok, err := accounts.CharacterOwner(name)
		if err != nil {
			return fmt.Errorf("check character owner: %w", err)
		}
		if !ok || owner != account {
			return errors.New("character not owned by token account")
		}
		acct, found, err := accounts.LoadAccount(account)
		if err != nil {
			return fmt.Errorf("check token generation: %w", err)
		}
		if !found || acct.TokenGen != gen {
			return ErrTokenRevoked
		}
		return nil
	}
}

// JoinTokenPrecheck returns the store-free part of JoinVerifier, the join token's signature and expiry check, for server.Config.AuthPrecheck: the game server runs it on its routing loop before reserving the character's name, so a forged token cannot hold another player's name while the full check queries the store.
func JoinTokenPrecheck(secret string, now func() time.Time) func(name, token string) error {
	if now == nil {
		now = time.Now
	}
	return func(name, token string) error {
		_, err := VerifyJoinToken(secret, name, token, now())
		return err
	}
}

func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.session(w, r)
	if !ok {
		return
	}
	var req ChangePasswordRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if !s.throttle(w, r, "password") {
		return
	}
	ip := s.clientIP(r)
	if s.AccountLimiter.Blocked(acct.Name, s.now()) {
		w.Header().Set("Retry-After", fmt.Sprint(int(s.AccountLimiter.Window/time.Second)))
		writeError(w, http.StatusTooManyRequests, "account_locked", "该账号密码错误次数过多，请稍后再试")
		return
	}
	creds, ok := s.Accounts.(progression.CredentialStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "unsupported", "该服务器不支持修改密码")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(acct.PasswordHash), []byte(req.OldPassword)) != nil {
		s.AccountLimiter.Allow(acct.Name, s.now())
		s.log().Warn("password change refused: wrong current password", "event", "auth.password.failed", "account", acct.Name, "ip", ip)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "当前密码错误")
		return
	}
	if err := ValidatePassword(req.NewPassword); err != nil {
		writeValidation(w, err)
		return
	}
	if req.NewPassword == req.OldPassword {
		writeError(w, http.StatusBadRequest, "same_password", "新密码不能与当前密码相同")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), s.cost())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "修改密码失败，请稍后再试")
		return
	}
	gen, err := creds.ChangePasswordHash(acct.Name, string(hash))
	if err != nil {
		s.log().Error("password change failed", "event", "auth.password.error", "account", acct.Name, "ip", ip, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "修改密码失败，请稍后再试")
		return
	}
	acct.PasswordHash = string(hash)
	acct.TokenGen = gen
	s.log().Info("password changed; older sessions revoked", "event", "auth.password.changed", "account", acct.Name, "ip", ip, "generation", gen)
	s.writeLogin(w, r, http.StatusOK, acct)
}

func (s *Service) handleDeleteCharacter(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.session(w, r)
	if !ok {
		return
	}
	account := acct.Name
	var req DeleteCharacterRequest
	if !decodeBody(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if progression.CanonicalName(req.Confirm) == "" || progression.CanonicalName(req.Confirm) != progression.CanonicalName(name) {
		writeError(w, http.StatusBadRequest, "confirm_mismatch", "请输入要删除的角色名以确认删除")
		return
	}
	// Serialized with character creation: the name moves from the account to its tombstone in two steps, and no other account may bind it in between.
	s.createMu.Lock()
	defer s.createMu.Unlock()
	owner, owned, err := s.Accounts.CharacterOwner(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
		return
	}
	if !owned || owner != account {
		writeError(w, http.StatusNotFound, "not_found", "角色不存在")
		return
	}
	if s.IsOnline != nil && s.IsOnline(name) {
		writeError(w, http.StatusConflict, "online", "角色在线中，请先下线再删除")
		return
	}
	tomb := tombstoneAccount(account)
	if err := s.Accounts.CreateAccount(progression.Account{Name: tomb, PasswordHash: "!", CreatedAt: s.now()}); err != nil && !errors.Is(err, progression.ErrAccountExists) {
		writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
		return
	}
	// Unbind first, so a join token issued for the character stops verifying before its save is removed.
	if err := s.Accounts.UnbindCharacter(account, name); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
		return
	}
	// The name stays reserved for this account through its tombstone: guild ranks, friend links, auction proceeds, queued letters and sanctions are keyed by character name, so another account must never inherit them by re-creating the name.
	if err := s.Accounts.BindCharacter(tomb, name, s.now()); err != nil {
		_ = s.Accounts.BindCharacter(account, name, s.now())
		writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
		return
	}
	undo := func() {
		_ = s.Accounts.UnbindCharacter(tomb, name)
		_ = s.Accounts.BindCharacter(account, name, s.now())
	}
	if s.IsOnline != nil && s.IsOnline(name) {
		// A join that won the race with the unbind is still in the game: undo, so the live session keeps an owned save.
		undo()
		writeError(w, http.StatusConflict, "online", "角色在线中，请先下线再删除")
		return
	}
	resume := s.pauseMail(name)
	defer resume()
	// Soft delete: the save moves to the account's deleted characters, restorable for CharacterDeletionRetention.
	trash, soft := s.Accounts.(progression.CharacterTrash)
	if soft {
		snap, hasSave, err := s.Profiles.Load(name)
		if err == nil {
			err = trash.TrashCharacter(progression.DeletedCharacter{Name: name, Account: account, DeletedAt: s.now(), HasSave: hasSave, Snapshot: snap})
		}
		if err != nil {
			undo()
			s.log().Error("character deletion failed", "event", "auth.character.delete.error", "account", account, "player", name, "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
			return
		}
	}
	if err := s.Profiles.Delete(name); err != nil {
		if soft {
			_ = trash.RemoveTrashed(name)
		}
		undo()
		s.log().Error("character deletion failed", "event", "auth.character.delete.error", "account", account, "player", name, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
		return
	}
	if s.OnCharacterDeleted != nil {
		s.OnCharacterDeleted(name)
	}
	s.log().Info("character deleted", "event", "auth.character.deleted", "account", account, "player", name, "restorable", soft)
	resp := map[string]any{"deleted": name}
	if soft {
		resp["purgeAt"] = s.now().Add(progression.CharacterDeletionRetention).Unix()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleRestoreCharacter(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.session(w, r)
	if !ok {
		return
	}
	var req RestoreCharacterRequest
	if !decodeBody(w, r, &req) {
		return
	}
	ch, err := s.restore(strings.TrimSpace(req.Name), acct.Name)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, ch)
	case errors.Is(err, ErrNoDeletedCharacter), errors.Is(err, ErrRestoreUnsupported):
		writeError(w, http.StatusNotFound, "not_found", "没有可恢复的同名角色（删除超过 7 天的角色已被清除）")
	case errors.Is(err, ErrRosterFull):
		writeError(w, http.StatusConflict, "roster_full", fmt.Sprintf("每个账号最多 %d 个角色，请先删除一个角色", MaxCharactersPerAccount))
	default:
		writeError(w, http.StatusInternalServerError, "internal", "恢复角色失败，请稍后再试")
	}
}

// RestoreDeletedCharacter restores a soft-deleted character to the account that deleted it, for operator tooling. It fails with ErrNoDeletedCharacter when there is no restorable record (never deleted, purged, or re-created) and with ErrRosterFull when the account has no free slot.
func (s *Service) RestoreDeletedCharacter(name string) (Character, string, error) {
	s.init()
	trash, ok := s.Accounts.(progression.CharacterTrash)
	if !ok {
		return Character{}, "", ErrRestoreUnsupported
	}
	d, found, err := trash.TrashedCharacter(name)
	if err != nil {
		return Character{}, "", err
	}
	if !found {
		return Character{}, "", ErrNoDeletedCharacter
	}
	ch, err := s.restore(name, d.Account)
	return ch, d.Account, err
}

// pauseMail holds PauseMail for name, returning its resume (a no-op without the hook).
func (s *Service) pauseMail(name string) (resume func()) {
	if s.PauseMail == nil {
		return func() {}
	}
	return s.PauseMail(name)
}

// restore moves a soft-deleted character of account back to its roster: the name is rebound from the tombstone, the save is written back and the deletion record dropped.
func (s *Service) restore(name, account string) (Character, error) {
	trash, ok := s.Accounts.(progression.CharacterTrash)
	if !ok {
		return Character{}, ErrRestoreUnsupported
	}
	s.createMu.Lock()
	defer s.createMu.Unlock()
	resume := s.pauseMail(name)
	defer resume()
	d, found, err := trash.TrashedCharacter(name)
	if err != nil {
		return Character{}, err
	}
	account = progression.CanonicalAccountName(account)
	if !found || d.Account != account {
		return Character{}, ErrNoDeletedCharacter
	}
	if !s.now().Before(d.PurgeAt()) {
		s.purge(trash, d)
		return Character{}, ErrNoDeletedCharacter
	}
	tomb := tombstoneAccount(account)
	if owner, owned, err := s.Accounts.CharacterOwner(name); err != nil {
		return Character{}, err
	} else if !owned || owner != tomb {
		// The name is no longer held for this account's deleted character (re-created or released): nothing to restore into.
		return Character{}, ErrNoDeletedCharacter
	}
	acct, ok, err := s.Accounts.LoadAccount(account)
	if err != nil {
		return Character{}, err
	}
	if !ok {
		return Character{}, ErrNoDeletedCharacter
	}
	if len(acct.Characters) >= MaxCharactersPerAccount {
		return Character{}, ErrRosterFull
	}
	if err := s.Accounts.UnbindCharacter(tomb, name); err != nil {
		return Character{}, err
	}
	if err := s.Accounts.BindCharacter(account, name, s.now()); err != nil {
		_ = s.Accounts.BindCharacter(tomb, name, s.now())
		return Character{}, err
	}
	snap := d.Snapshot
	if d.HasSave {
		if err := s.Profiles.Save(snap); err != nil {
			_ = s.Accounts.UnbindCharacter(account, name)
			_ = s.Accounts.BindCharacter(tomb, name, s.now())
			return Character{}, err
		}
	} else {
		snap = progression.ProfileSnapshot{Name: d.Name, Level: 1, Appearance: protocol.DefaultAppearance(0)}
	}
	if err := trash.RemoveTrashed(name); err != nil {
		s.log().Error("restored character's deletion record not removed", "event", "auth.character.restore.error", "account", account, "player", name, "err", err)
	}
	s.log().Info("character restored", "event", "auth.character.restored", "account", account, "player", d.Name)
	acct.Characters = append(acct.Characters, progression.CanonicalName(name))
	return s.character(acct, snap), nil
}

// AccountCharacters returns a lookup of every character name on the account that owns name, deleted characters (held by the account's tombstone) included, so a game server can apply a ban on any of them to the whole account. A name no account owns maps to nil.
func AccountCharacters(accounts progression.AccountStore) func(name string) []string {
	return func(name string) []string {
		owner, ok, err := accounts.CharacterOwner(name)
		if err != nil || !ok {
			return nil
		}
		account := strings.TrimPrefix(owner, tombstonePrefix)
		var out []string
		for _, a := range []string{account, tombstoneAccount(account)} {
			if acct, found, err := accounts.LoadAccount(a); err == nil && found {
				out = append(out, acct.Characters...)
			}
		}
		return out
	}
}

// accountBan reports the reason of an active ban on any character (live or deleted) of account.
func (s *Service) accountBan(account string) (string, bool) {
	if s.IsBanned == nil {
		return "", false
	}
	for _, a := range []string{account, tombstoneAccount(account)} {
		acct, found, err := s.Accounts.LoadAccount(a)
		if err != nil || !found {
			continue
		}
		for _, c := range acct.Characters {
			if reason, banned := s.IsBanned(c); banned {
				return reason, true
			}
		}
	}
	return "", false
}

// tombstonePrefix starts the internal account that keeps the names of an account's deleted characters reserved. It contains characters NormalizeAccountName rejects, so nobody can register it, and its password hash never verifies, so nobody can log in to it.
const tombstonePrefix = "~deleted:"

func tombstoneAccount(account string) string {
	return tombstonePrefix + progression.CanonicalAccountName(account)
}
