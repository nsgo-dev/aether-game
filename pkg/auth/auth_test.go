package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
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
	other, _ := api.Register(ctx, "newowner", "password1")
	if _, err := api.CreateCharacter(ctx, other.Session, auth.CreateCharacterRequest{Name: "Gone"}); err != nil {
		t.Fatalf("a deleted name becomes available: %v", err)
	}
	if err := verify("Gone", ch.JoinToken); err == nil {
		t.Fatal("the previous owner's token must not open the new owner's character")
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
