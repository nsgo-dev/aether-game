package auth

import (
	"encoding/json"
	"errors"
	"fmt"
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

// Default login throttling: attempts (login and register together) per client IP per window.
const (
	DefaultLoginLimit  = 10
	DefaultLoginWindow = time.Minute
)

// Default per-account lockout: failed logins per canonical account name per window, counted across every client IP.
const (
	DefaultAccountFailLimit  = 10
	DefaultAccountFailWindow = 15 * time.Minute
)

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

// LoginResponse answers a successful register or login.
type LoginResponse struct {
	Account        string      `json:"account"`
	Session        string      `json:"session"`
	SessionExpires int64       `json:"sessionExpires"`
	Characters     []Character `json:"characters"`
}

// RosterResponse answers GET /auth/characters.
type RosterResponse struct {
	Characters []Character `json:"characters"`
}

// CreateCharacterRequest is the body of POST /auth/characters.
type CreateCharacterRequest struct {
	Name       string              `json:"name"`
	Class      uint8               `json:"class"`
	Gender     uint8               `json:"gender"`
	Appearance protocol.Appearance `json:"appearance"`
}

// DeleteCharacterRequest is the body of POST /auth/characters/delete.
type DeleteCharacterRequest struct {
	Name string `json:"name"`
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

// Service serves the account HTTP API. With an empty Secret it runs in anonymous mode: only /auth/info answers, reporting that no login is needed.
type Service struct {
	Secret   string
	Accounts progression.AccountStore
	Profiles progression.Store
	// TokenTTL is the lifetime of issued session and join tokens; zero uses DefaultTokenTTL.
	TokenTTL time.Duration
	// BcryptCost is the bcrypt work factor; zero uses bcrypt.DefaultCost.
	BcryptCost int
	// Limiter throttles login and register attempts per client IP; nil uses DefaultLoginLimit per DefaultLoginWindow.
	Limiter *RateLimiter
	// AccountLimiter caps failed logins per account name regardless of client IP, so a botnet cannot guess one account's password at Limiter's rate from every address; nil uses DefaultAccountFailLimit per DefaultAccountFailWindow.
	AccountLimiter *RateLimiter
	// TrustedProxies lists the reverse proxies (for example the TLS terminator) whose X-Forwarded-For header names the real client. Requests from other peers are keyed by their TCP address and their X-Forwarded-For is ignored.
	TrustedProxies []netip.Prefix
	// IsOnline reports whether a character is currently in the game; online characters cannot be deleted.
	IsOnline func(name string) bool
	// IsBanned reports an active ban on a character name; an account with a banned character (live or deleted) cannot create characters. Nil skips the check.
	IsBanned func(name string) (string, bool)
	// OnCharacterDeleted runs after a character's save was deleted, so the game server can drop it from the shared registries (guild roster, friends, invites, leaderboards). Nil skips it.
	OnCharacterDeleted func(name string)
	// AllowedOrigins lists browser Origins allowed to call the API (CORS); empty allows any Origin, which is safe because the API uses bearer tokens rather than cookies.
	AllowedOrigins []string
	// Now is the clock; nil uses time.Now.
	Now func() time.Time

	once      sync.Once
	dummyHash []byte
	bundle    *data.Bundle
	bundleErr error
	createMu  sync.Mutex // serializes character creation so the per-account cap cannot be raced past
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) ttl() time.Duration {
	if s.TokenTTL > 0 {
		return s.TokenTTL
	}
	return DefaultTokenTTL
}

func (s *Service) cost() int {
	if s.BcryptCost > 0 {
		return s.BcryptCost
	}
	return bcrypt.DefaultCost
}

func (s *Service) init() {
	s.once.Do(func() {
		if s.Limiter == nil {
			s.Limiter = NewRateLimiter(DefaultLoginLimit, DefaultLoginWindow)
		}
		if s.AccountLimiter == nil {
			s.AccountLimiter = NewRateLimiter(DefaultAccountFailLimit, DefaultAccountFailWindow)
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
	mux.HandleFunc("/auth/characters", s.handleCharacters)
	mux.HandleFunc("/auth/characters/delete", s.handleDeleteCharacter)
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

func (s *Service) originAllowed(origin string) bool {
	if len(s.AllowedOrigins) == 0 {
		return true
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

func (s *Service) throttle(w http.ResponseWriter, r *http.Request) bool {
	if !s.Limiter.Allow(s.clientIP(r), s.now()) {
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
	if !s.throttle(w, r) {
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
		writeError(w, http.StatusInternalServerError, "internal", "注册失败，请稍后再试")
		return
	}
	s.writeLogin(w, http.StatusCreated, name)
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.enabled(w) {
		return
	}
	var req Credentials
	if !decodeBody(w, r, &req) {
		return
	}
	if !s.throttle(w, r) {
		return
	}
	name := progression.CanonicalAccountName(req.Account)
	if s.AccountLimiter.Blocked(name, s.now()) {
		w.Header().Set("Retry-After", fmt.Sprint(int(s.AccountLimiter.Window/time.Second)))
		writeError(w, http.StatusTooManyRequests, "account_locked", "该账号密码错误次数过多，请稍后再试")
		return
	}
	acct, ok, err := s.Accounts.LoadAccount(name)
	if err != nil {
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
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "账号或密码错误")
		return
	}
	s.writeLogin(w, http.StatusOK, acct.Name)
}

func (s *Service) writeLogin(w http.ResponseWriter, status int, account string) {
	roster, err := s.roster(account)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "读取角色列表失败")
		return
	}
	exp := s.now().Add(s.ttl()).Unix()
	writeJSON(w, status, LoginResponse{
		Account:        account,
		Session:        SignSessionToken(s.Secret, account, exp),
		SessionExpires: exp,
		Characters:     roster,
	})
}

// session authenticates the bearer session token and returns its account.
func (s *Service) session(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !s.enabled(w) {
		return "", false
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	tok, found := strings.CutPrefix(raw, "Bearer ")
	if !found {
		writeError(w, http.StatusUnauthorized, "unauthorized", "登录已失效，请重新登录")
		return "", false
	}
	acct, err := VerifySessionToken(s.Secret, tok, s.now())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "登录已失效，请重新登录")
		return "", false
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

func (s *Service) character(account string, snap progression.ProfileSnapshot) Character {
	exp := s.now().Add(s.ttl()).Unix()
	return Character{
		Profile:          rosterProfile(snap),
		JoinToken:        SignJoinToken(s.Secret, account, snap.Name, exp),
		JoinTokenExpires: exp,
	}
}

// roster lists the account's characters with fresh join tokens. A bound name without a save yet (its creation save failed after binding) is listed at level 1 so the player can still enter with it.
func (s *Service) roster(account string) ([]Character, error) {
	acct, ok, err := s.Accounts.LoadAccount(account)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, progression.ErrAccountNotFound
	}
	out := make([]Character, 0, len(acct.Characters))
	for _, name := range acct.Characters {
		snap, found, err := s.Profiles.Load(name)
		if err != nil {
			return nil, err
		}
		if !found {
			snap = progression.ProfileSnapshot{Name: name, Level: 1, Appearance: protocol.DefaultAppearance(0)}
		}
		out = append(out, s.character(acct.Name, snap))
	}
	return out, nil
}

func (s *Service) handleCharacters(w http.ResponseWriter, r *http.Request) {
	account, ok := s.session(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		roster, err := s.roster(account)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "读取角色列表失败")
			return
		}
		writeJSON(w, http.StatusOK, RosterResponse{Characters: roster})
	case http.MethodPost:
		var req CreateCharacterRequest
		if !decodeBody(w, r, &req) {
			return
		}
		s.createCharacter(w, account, req)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不受支持")
	}
}

func (s *Service) createCharacter(w http.ResponseWriter, account string, req CreateCharacterRequest) {
	name, err := ValidateCharacterName(req.Name)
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

	acct, ok, err := s.Accounts.LoadAccount(account)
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
		writeJSON(w, http.StatusOK, s.character(acct.Name, existing))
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
	writeJSON(w, http.StatusCreated, s.character(acct.Name, snap))
}

// JoinVerifier returns the MsgJoin check for a game server sharing this account store: the token must be valid for the character name and its issuing account must still own the character. With a nil store only the token is checked.
func JoinVerifier(secret string, accounts progression.AccountStore, now func() time.Time) func(name, token string) error {
	if now == nil {
		now = time.Now
	}
	return func(name, token string) error {
		account, err := VerifyJoinToken(secret, name, token, now())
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

func (s *Service) handleDeleteCharacter(w http.ResponseWriter, r *http.Request) {
	account, ok := s.session(w, r)
	if !ok {
		return
	}
	var req DeleteCharacterRequest
	if !decodeBody(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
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
	if s.IsOnline != nil && s.IsOnline(name) {
		// A join that won the race with the unbind is still in the game: undo, so the live session keeps an owned save.
		_ = s.Accounts.UnbindCharacter(tomb, name)
		_ = s.Accounts.BindCharacter(account, name, s.now())
		writeError(w, http.StatusConflict, "online", "角色在线中，请先下线再删除")
		return
	}
	if err := s.Profiles.Delete(name); err != nil {
		_ = s.Accounts.UnbindCharacter(tomb, name)
		_ = s.Accounts.BindCharacter(account, name, s.now())
		writeError(w, http.StatusInternalServerError, "internal", "删除角色失败，请稍后再试")
		return
	}
	if s.OnCharacterDeleted != nil {
		s.OnCharacterDeleted(name)
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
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
