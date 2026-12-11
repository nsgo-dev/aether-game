package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestSessionAndJoinTokensAreNotInterchangeable(t *testing.T) {
	now := time.Unix(1750000000, 0)
	exp := now.Add(time.Hour).Unix()
	sess := auth.SignSessionToken("k", "Alice", exp)
	acct, err := auth.VerifySessionToken("k", sess, now)
	if err != nil || acct != "alice" {
		t.Fatalf("session verify = %q, %v", acct, err)
	}
	if _, err := auth.VerifySessionToken("other", sess, now); err == nil {
		t.Fatal("session token must not verify under another secret")
	}
	if _, err := auth.VerifySessionToken("k", sess, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired session token must fail")
	}
	join := auth.SignJoinToken("k", "alice", "Hero", exp)
	if _, err := auth.VerifySessionToken("k", join, now); err == nil {
		t.Fatal("a join token must not be accepted as a session token")
	}
	if _, err := auth.VerifyJoinToken("k", "alice", sess, now); err == nil {
		t.Fatal("a session token must not be accepted as a join token")
	}
	got, err := auth.VerifyJoinToken("k", " hero ", join, now)
	if err != nil || got != "alice" {
		t.Fatalf("join verify = %q, %v", got, err)
	}
}

func TestValidation(t *testing.T) {
	if n, err := auth.NormalizeAccountName("  Traveler.Aeloria@Gmail.com "); err != nil || n != "traveler.aeloria@gmail.com" {
		t.Fatalf("email account = %q, %v", n, err)
	}
	for _, bad := range []string{"ab", "has space", "名字", strings.Repeat("a", auth.MaxAccountLen+1)} {
		if _, err := auth.NormalizeAccountName(bad); err == nil {
			t.Fatalf("account %q must be rejected", bad)
		}
	}
	if err := auth.ValidatePassword("short"); err == nil {
		t.Fatal("short password must be rejected")
	}
	if err := auth.ValidatePassword(strings.Repeat("x", auth.MaxPasswordLen+1)); err == nil {
		t.Fatal("password beyond bcrypt's 72 bytes must be rejected, not truncated")
	}
	if _, err := auth.ValidateCharacterName("bad\nname"); err == nil {
		t.Fatal("control characters must be rejected")
	}
	if n, err := auth.ValidateCharacterName("  星澜 "); err != nil || n != "星澜" {
		t.Fatalf("character name = %q, %v", n, err)
	}
}

func TestRateLimiterWindow(t *testing.T) {
	rl := auth.NewRateLimiter(2, time.Minute)
	now := time.Unix(1000, 0)
	if !rl.Allow("ip", now) || !rl.Allow("ip", now) {
		t.Fatal("first two attempts must pass")
	}
	if rl.Allow("ip", now.Add(time.Second)) {
		t.Fatal("third attempt inside the window must be refused")
	}
	if !rl.Allow("other-ip", now) {
		t.Fatal("limits are per key")
	}
	if !rl.Allow("ip", now.Add(61*time.Second)) {
		t.Fatal("attempts must age out of the window")
	}
}

func newTestService(t *testing.T, isOnline ...func(string) bool) (*auth.Service, *progression.MemoryStore, *auth.Client) {
	t.Helper()
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost}
	if len(isOnline) > 0 {
		svc.IsOnline = isOnline[0]
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return svc, store, auth.NewClient(srv.URL)
}

func apiStatus(err error) int {
	var apiErr *auth.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status
	}
	return 0
}

func TestServiceRegisterDuplicateAndPasswordHashing(t *testing.T) {
	_, store, api := newTestService(t)
	ctx := context.Background()
	if _, err := api.Register(ctx, "hero", "password1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := api.Register(ctx, "HERO", "password2"); apiStatus(err) != http.StatusConflict {
		t.Fatalf("duplicate canonical account must conflict, got %v", err)
	}
	acct, ok, _ := store.LoadAccount("hero")
	if !ok || acct.PasswordHash == "password1" || bcrypt.CompareHashAndPassword([]byte(acct.PasswordHash), []byte("password1")) != nil {
		t.Fatalf("stored account must hold a bcrypt hash: %+v", acct)
	}
	if _, err := api.Login(ctx, "nobody", "password1"); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("unknown account must be 401, got %v", err)
	}
}

func TestServiceRefusesLegacySaveAndCapsRoster(t *testing.T) {
	_, store, api := newTestService(t)
	ctx := context.Background()
	// A save written before accounts existed has no owner and must not be claimable.
	if err := store.Save(progression.ProfileSnapshot{Name: "Legacy", Level: 30}); err != nil {
		t.Fatal(err)
	}
	login, err := api.Register(ctx, "collector", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "legacy"}); apiStatus(err) != http.StatusConflict {
		t.Fatalf("an unowned legacy save must not be claimable, got %v", err)
	}
	for i := range auth.MaxCharactersPerAccount {
		if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Alt" + string(rune('A'+i))}); err != nil {
			t.Fatalf("create alt %d: %v", i, err)
		}
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "OneTooMany"}); apiStatus(err) != http.StatusConflict {
		t.Fatalf("roster beyond the cap must be refused, got %v", err)
	}
	// Re-creating an owned character returns it instead of overwriting its progress.
	snap, _, _ := store.Load("AltA")
	snap.Level = 12
	_ = store.Save(snap)
	again, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "alta"})
	if err != nil || again.Profile.Level != 12 {
		t.Fatalf("re-create must keep the existing save: %+v, %v", again.Profile, err)
	}
	if _, err := api.Characters(ctx, "s1.forged.0.00"); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("forged session must be 401, got %v", err)
	}
}

func TestServiceDeleteRefusesOnlineAndRevokesOwnership(t *testing.T) {
	var online atomic.Bool
	svc, store, api := newTestService(t, func(name string) bool { return progression.CanonicalName(name) == "gone" && online.Load() })
	ctx := context.Background()
	login, _ := api.Register(ctx, "deleter", "password1")
	ch, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Gone"})
	if err != nil {
		t.Fatal(err)
	}
	online.Store(true)
	if err := api.DeleteCharacter(ctx, login.Session, "Gone"); apiStatus(err) != http.StatusConflict {
		t.Fatalf("deleting an online character must be refused, got %v", err)
	}
	online.Store(false)
	if err := api.DeleteCharacter(ctx, login.Session, "Gone"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, _ := store.Load("Gone"); ok {
		t.Fatal("delete must remove the save")
	}
	verify := auth.JoinVerifier(svc.Secret, store, nil)
	if err := verify("Gone", ch.JoinToken); err == nil {
		t.Fatal("a join token must stop working once its account no longer owns the character")
	}
	roster, err := api.Characters(ctx, login.Session)
	if err != nil {
		t.Fatal(err)
	}
	if len(roster) != 0 {
		t.Fatalf("a deleted character must leave the roster, got %+v", roster)
	}
	// Guild ranks, friend links, auction proceeds, queued letters and sanctions are keyed by character name, so another account must never inherit them by re-creating the name.
	other, _ := api.Register(ctx, "newowner", "password1")
	if _, err := api.CreateCharacter(ctx, other.Session, auth.CreateCharacterRequest{Name: "Gone"}); apiStatus(err) != http.StatusConflict {
		t.Fatalf("a deleted name must stay reserved for its account, got %v", err)
	}
	if owner, ok, _ := store.CharacterOwner("Gone"); !ok || owner == "newowner" {
		t.Fatalf("the deleted name must not be bound to another account: owner=%q ok=%v", owner, ok)
	}
	// The account that deleted it may take the name back as a fresh character.
	again, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Gone"})
	if err != nil {
		t.Fatalf("the deleting account may re-create the name: %v", err)
	}
	if again.Profile.Level != 1 {
		t.Fatalf("a re-created character starts fresh, got level %d", again.Profile.Level)
	}
	if err := verify("Gone", again.JoinToken); err != nil {
		t.Fatalf("the re-created character must be joinable: %v", err)
	}
}

// A ban on one character covers the account: it cannot create a new character, even after deleting the banned one, and the game server sees every character (deleted ones included) through AccountCharacters.
func TestBannedAccountCannotStartOverOnANewCharacter(t *testing.T) {
	var banned atomic.Bool
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost}
	svc.IsBanned = func(name string) (string, bool) {
		return "恶意破坏", banned.Load() && progression.CanonicalName(name) == "griefer"
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	api := auth.NewClient(srv.URL)
	ctx := context.Background()
	login, _ := api.Register(ctx, "griefer", "password1")
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Griefer"}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Alt"}); err != nil {
		t.Fatal(err)
	}
	banned.Store(true)
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Griefer2"}); apiStatus(err) != http.StatusForbidden {
		t.Fatalf("a banned account must not create characters, got %v", err)
	}
	if err := api.DeleteCharacter(ctx, login.Session, "Griefer"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Griefer3"}); apiStatus(err) != http.StatusForbidden {
		t.Fatalf("deleting the banned character must not lift the account ban, got %v", err)
	}
	chars := auth.AccountCharacters(store)("Alt")
	if !slices.Contains(chars, "griefer") || !slices.Contains(chars, "alt") {
		t.Fatalf("AccountCharacters must list live and deleted characters of the account, got %v", chars)
	}
	other, _ := api.Register(ctx, "innocent", "password1")
	if _, err := api.CreateCharacter(ctx, other.Session, auth.CreateCharacterRequest{Name: "Clean"}); err != nil {
		t.Fatalf("another account is not affected: %v", err)
	}
}

// postLogin sends a login from remoteAddr with an optional X-Forwarded-For header straight to the handler and returns the status code.
func postLogin(h http.Handler, remoteAddr, xff, account, password string) int {
	body := strings.NewReader(`{"account":"` + account + `","password":"` + password + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/auth/login", body)
	req.RemoteAddr = remoteAddr
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// Behind a trusted reverse proxy every request arrives from the proxy's address: the throttle must key on the client named in X-Forwarded-For, so one attacker cannot lock every player out. Peers that are not trusted proxies cannot pick their key through the header.
func TestLoginThrottleKeysOnForwardedClientOnlyBehindTrustedProxy(t *testing.T) {
	store := progression.NewMemoryStore()
	proxies, err := auth.ParseTrustedProxies("127.0.0.1, 10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	svc := &auth.Service{Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost, TrustedProxies: proxies, Limiter: auth.NewRateLimiter(3, time.Minute), AccountLimiter: auth.NewRateLimiter(100, time.Minute)}
	h := svc.Handler()
	for range 3 {
		if code := postLogin(h, "127.0.0.1:5000", "203.0.113.9", "nobody", "wrongpass1"); code != http.StatusUnauthorized {
			t.Fatalf("attacker attempt = %d, want 401", code)
		}
	}
	if code := postLogin(h, "127.0.0.1:5000", "203.0.113.9", "nobody", "wrongpass1"); code != http.StatusTooManyRequests {
		t.Fatalf("attacker over the limit = %d, want 429", code)
	}
	// Another player behind the same proxy (a spoofed left-most entry is ignored: the proxy appends the real address on the right).
	if code := postLogin(h, "127.0.0.1:5000", "203.0.113.9, 198.51.100.7", "nobody", "wrongpass1"); code != http.StatusUnauthorized {
		t.Fatalf("a different client behind the proxy must not share the attacker's bucket, got %d", code)
	}
	// An untrusted peer cannot dodge its own bucket by sending X-Forwarded-For.
	for i := range 3 {
		postLogin(h, "192.0.2.1:4000", "198.51.100."+strconv.Itoa(i+20), "nobody", "wrongpass1")
	}
	if code := postLogin(h, "192.0.2.1:4000", "198.51.100.99", "nobody", "wrongpass1"); code != http.StatusTooManyRequests {
		t.Fatalf("an untrusted peer's X-Forwarded-For must be ignored, got %d", code)
	}
}

// Failed logins are also counted per account across every IP, so a botnet cannot keep guessing one account's password; once locked even the right password waits out the window.
func TestLoginLocksAccountAfterFailuresFromManyIPs(t *testing.T) {
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost, AccountLimiter: auth.NewRateLimiter(3, time.Minute)}
	h := svc.Handler()
	srv := httptest.NewServer(h)
	defer srv.Close()
	if _, err := auth.NewClient(srv.URL).Register(context.Background(), "victim", "password1"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if code := postLogin(h, "198.51.100."+strconv.Itoa(i+1)+":1000", "", "victim", "guess"+strconv.Itoa(i)); code != http.StatusUnauthorized {
			t.Fatalf("guess %d = %d, want 401", i, code)
		}
	}
	if code := postLogin(h, "198.51.100.50:1000", "", "victim", "password1"); code != http.StatusTooManyRequests {
		t.Fatalf("a locked account must refuse logins from any IP, got %d", code)
	}
	if code := postLogin(h, "198.51.100.50:1000", "", "victim2", "password1"); code == http.StatusTooManyRequests {
		t.Fatal("the lock must only cover the guessed account")
	}
}

func TestServiceAnonymousAndCORS(t *testing.T) {
	store := progression.NewMemoryStore()
	svc := &auth.Service{Accounts: store, Profiles: store, AllowedOrigins: []string{"https://play.example.com"}}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	api := auth.NewClient(srv.URL)
	info, err := api.Info(context.Background())
	if err != nil || !info.Anonymous {
		t.Fatalf("empty secret must report anonymous: %+v, %v", info, err)
	}
	if _, err := api.Login(context.Background(), "x", "password1"); apiStatus(err) != http.StatusServiceUnavailable {
		t.Fatalf("login on an anonymous server must be unavailable, got %v", err)
	}
	for origin, want := range map[string]string{"https://play.example.com": "https://play.example.com", "https://evil.example.net": ""} {
		req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/auth/login", nil)
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != want {
			t.Fatalf("origin %s: allow-origin = %q, want %q", origin, got, want)
		}
	}
}

func TestGameAndAccountURLs(t *testing.T) {
	cases := map[string][2]string{
		"127.0.0.1:8443":            {"ws://127.0.0.1:8443", "http://127.0.0.1:8445"},
		"wss://play.example.com/ws": {"wss://play.example.com/ws", "https://play.example.com:8445"},
		"https://h.example:9000":    {"wss://h.example:9000", "https://h.example:8445"},
	}
	for in, want := range cases {
		game, err := auth.NormalizeGameURL(in)
		if err != nil || game != want[0] {
			t.Fatalf("NormalizeGameURL(%q) = %q, %v; want %q", in, game, err, want[0])
		}
		acct, err := auth.AccountURLFromGameURL(game)
		if err != nil || acct != want[1] {
			t.Fatalf("AccountURLFromGameURL(%q) = %q, %v; want %q", game, acct, err, want[1])
		}
	}
	if _, err := auth.NormalizeGameURL("ftp://x"); err == nil {
		t.Fatal("unsupported schemes must be rejected")
	}
}

// A join token for the longest allowed account name must fit the wire: MsgJoin clamps the token to protocol.MaxAuthTokenLen, and a clipped token never verifies.
func TestJoinTokenForLongestAccountSurvivesTheWire(t *testing.T) {
	const secret = "wire-secret"
	account := strings.Repeat("a", auth.MaxAccountLen)
	name := strings.Repeat("n", protocol.MaxNameLen)
	now := time.Unix(1750000000, 0)
	exp := now.Add(auth.DefaultTokenTTL).Unix()
	token := auth.SignJoinToken(secret, account, name, exp)
	if len(token) > protocol.MaxAuthTokenLen {
		t.Fatalf("join token for a %d-byte account is %d bytes, over protocol.MaxAuthTokenLen=%d", len(account), len(token), protocol.MaxAuthTokenLen)
	}

	join, err := protocol.DecodeJoin(protocol.EncodeJoin(protocol.Join{Name: name, AuthToken: token}))
	if err != nil {
		t.Fatalf("DecodeJoin: %v", err)
	}
	if join.AuthToken != token {
		t.Fatalf("the token was clipped on the wire: sent %d bytes, got %d", len(token), len(join.AuthToken))
	}

	store := progression.NewMemoryStore()
	if err := store.CreateAccount(progression.Account{Name: account}); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if err := store.BindCharacter(account, name, now); err != nil {
		t.Fatalf("BindCharacter: %v", err)
	}
	verify := auth.JoinVerifier(secret, store, func() time.Time { return now })
	if err := verify(join.Name, join.AuthToken); err != nil {
		t.Fatalf("JoinVerifier rejected the decoded token: %v", err)
	}
}
