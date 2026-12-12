package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// testClock is an injectable, advanceable clock.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newClockedService(t *testing.T) (*auth.Service, *progression.MemoryStore, *auth.Client, *testClock) {
	t.Helper()
	clock := &testClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost, Now: clock.Now}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return svc, store, auth.NewClient(srv.URL), clock
}

func TestProductionBcryptCostIsAtLeastTen(t *testing.T) {
	if auth.MinProductionBcryptCost < 10 {
		t.Fatalf("MinProductionBcryptCost = %d", auth.MinProductionBcryptCost)
	}
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "s", Accounts: store, Profiles: store}
	if svc.Cost() != auth.MinProductionBcryptCost {
		t.Fatalf("default cost = %d, want %d", svc.Cost(), auth.MinProductionBcryptCost)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	if _, err := auth.NewClient(srv.URL).Register(context.Background(), "costly", "password1"); err != nil {
		t.Fatal(err)
	}
	acct, _, _ := store.LoadAccount("costly")
	if cost, err := bcrypt.Cost([]byte(acct.PasswordHash)); err != nil || cost < 10 {
		t.Fatalf("stored hash cost = %d, %v", cost, err)
	}
	if err := auth.ValidatePassword("short7!"); err == nil {
		t.Fatal("passwords under 8 bytes must be refused")
	}
}

// Token responses must never be cached by browsers or proxies.
func TestTokenResponsesAreNoStore(t *testing.T) {
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "s", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/auth/register", "application/json", strings.NewReader(`{"account":"nocache","password":"password1"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("register = %d, Cache-Control %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
}

// With no allow-list the API sends no CORS headers, so a foreign page cannot read its responses; only listed origins are reflected.
func TestCORSNotReflectedWithoutAllowList(t *testing.T) {
	store := progression.NewMemoryStore()
	for _, tc := range []struct {
		allowed []string
		origin  string
		want    string
	}{
		{nil, "https://evil.example.net", ""},
		{nil, "https://play.example.com", ""},
		{[]string{"https://play.example.com"}, "https://evil.example.net", ""},
		{[]string{"https://play.example.com"}, "https://play.example.com", "https://play.example.com"},
	} {
		svc := &auth.Service{Secret: "s", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost, AllowedOrigins: tc.allowed}
		for _, method := range []string{http.MethodOptions, http.MethodGet} {
			req := httptest.NewRequest(method, "/auth/info", nil)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			svc.Handler().ServeHTTP(rec, req)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.want {
				t.Errorf("allowed=%v origin=%s %s: Access-Control-Allow-Origin = %q, want %q", tc.allowed, tc.origin, method, got, tc.want)
			}
		}
	}
}

func TestPasswordChangeRevokesEveryEarlierToken(t *testing.T) {
	svc, store, api, _ := newClockedService(t)
	ctx := context.Background()
	login, err := api.Register(ctx, "alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Hero"})
	if err != nil {
		t.Fatal(err)
	}
	verify := auth.JoinVerifier(svc.Secret, store, svc.Now)
	if err := verify("Hero", ch.JoinToken); err != nil {
		t.Fatalf("fresh join token: %v", err)
	}

	if _, err := api.ChangePassword(ctx, login.Session, "wrong-password", "password2"); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("a wrong current password must be 401, got %v", err)
	}
	if _, err := api.ChangePassword(ctx, login.Session, "password1", "short"); apiStatus(err) != http.StatusBadRequest {
		t.Fatalf("a too-short new password must be 400, got %v", err)
	}
	if _, err := api.ChangePassword(ctx, "", "password1", "password2"); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("a password change needs a session, got %v", err)
	}
	changed, err := api.ChangePassword(ctx, login.Session, "password1", "password2")
	if err != nil {
		t.Fatalf("change password: %v", err)
	}
	if changed.Session == login.Session || changed.Session == "" {
		t.Fatal("a password change must issue a new session")
	}
	if _, err := api.Characters(ctx, login.Session); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("the session from before the change must be revoked, got %v", err)
	}
	roster, err := api.Characters(ctx, changed.Session)
	if err != nil || len(roster) != 1 {
		t.Fatalf("the new session must work: %+v, %v", roster, err)
	}
	if err := verify("Hero", ch.JoinToken); !errors.Is(err, auth.ErrTokenRevoked) {
		t.Fatalf("a join token from before the change must be revoked, got %v", err)
	}
	if err := verify("Hero", roster[0].JoinToken); err != nil {
		t.Fatalf("a join token issued after the change must verify: %v", err)
	}
	if err := auth.JoinTokenPrecheck(svc.Secret, svc.Now)("Hero", roster[0].JoinToken); err != nil {
		t.Fatalf("the store-free precheck must accept a current-generation join token: %v", err)
	}
	if _, err := api.Login(ctx, "alice", "password1"); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("the old password must stop working, got %v", err)
	}
	if _, err := api.Login(ctx, "alice", "password2"); err != nil {
		t.Fatalf("the new password must work: %v", err)
	}
}

func TestSessionsExpireAndLifetimeIsCapped(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "s", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost, Now: clock.Now, TokenTTL: 90 * 24 * time.Hour}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	api := auth.NewClient(srv.URL)
	ctx := context.Background()
	login, err := api.Register(ctx, "expiring", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if limit := clock.Now().Add(auth.MaxTokenTTL).Unix(); login.SessionExpires > limit {
		t.Fatalf("session lifetime %v exceeds 30 days", time.Unix(login.SessionExpires, 0).Sub(clock.Now()))
	}
	if auth.MaxTokenTTL > 30*24*time.Hour {
		t.Fatalf("MaxTokenTTL = %v", auth.MaxTokenTTL)
	}
	clock.Advance(auth.MaxTokenTTL + time.Minute)
	if _, err := api.Characters(ctx, login.Session); apiStatus(err) != http.StatusUnauthorized {
		t.Fatalf("an expired session must be 401, got %v", err)
	}
	now := time.Unix(1_750_000_000, 0)
	tooLong := now.Add(31 * 24 * time.Hour).Unix()
	if _, err := auth.VerifySessionToken("k", auth.SignSessionToken("k", "a", tooLong), now); err == nil {
		t.Fatal("a session token living longer than MaxTokenTTL must be refused")
	}
	if _, err := auth.VerifyJoinToken("k", "Hero", auth.SignJoinToken("k", "a", "Hero", tooLong), now); err == nil {
		t.Fatal("a join token living longer than MaxTokenTTL must be refused")
	}
}

func postRegister(h http.Handler, remoteAddr, account string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(`{"account":"`+account+`","password":"password1"}`))
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRegistrationThrottledPerIP(t *testing.T) {
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "s", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost, RegisterLimiter: auth.NewRateLimiter(2, time.Hour)}
	h := svc.Handler()
	for i, acct := range []string{"spam1", "spam2"} {
		if rec := postRegister(h, "198.51.100.1:1000", acct); rec.Code != http.StatusCreated {
			t.Fatalf("registration %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	rec := postRegister(h, "198.51.100.1:1000", "spam3")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "register_limited") {
		t.Fatalf("third registration from one IP = %d %s, want 429 register_limited", rec.Code, rec.Body)
	}
	if rec := postRegister(h, "198.51.100.2:1000", "fresh1"); rec.Code != http.StatusCreated {
		t.Fatalf("another IP must not share the bucket: %d", rec.Code)
	}
}

func TestDeleteNeedsTheNameEchoedAsConfirmation(t *testing.T) {
	_, store, api, _ := newClockedService(t)
	ctx := context.Background()
	login, _ := api.Register(ctx, "careful", "password1")
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Keeper"}); err != nil {
		t.Fatal(err)
	}
	for _, confirm := range []string{"", "Keeper2", "  "} {
		if err := api.DeleteCharacterConfirmed(ctx, login.Session, "Keeper", confirm); apiStatus(err) != http.StatusBadRequest {
			t.Fatalf("confirm %q must be refused with 400, got %v", confirm, err)
		}
	}
	if _, ok, _ := store.Load("Keeper"); !ok {
		t.Fatal("a refused deletion must keep the character")
	}
	if err := api.DeleteCharacterConfirmed(ctx, login.Session, "Keeper", " keeper "); err != nil {
		t.Fatalf("a matching confirmation (case and spaces aside) must delete: %v", err)
	}
}

// A deleted character leaves the roster and the store, stays restorable (with its progress) for seven days, and is purged after that.
func TestSoftDeleteRestoreAndPurgeAfterSevenDays(t *testing.T) {
	svc, store, api, clock := newClockedService(t)
	ctx := context.Background()
	login, err := api.Register(ctx, "keeper", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Hero"}); err != nil {
		t.Fatal(err)
	}
	snap, _, _ := store.Load("Hero")
	snap.Level, snap.Gold = 42, 9001
	if err := store.Save(snap); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteCharacter(ctx, login.Session, "Hero"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, _ := store.Load("Hero"); ok {
		t.Fatal("a deleted character's save must leave the live store")
	}
	roster, _ := api.Characters(ctx, login.Session)
	deleted, err := api.DeletedCharacters(ctx, login.Session)
	if err != nil || len(roster) != 0 || len(deleted) != 1 || deleted[0].Name != "Hero" || deleted[0].Level != 42 {
		t.Fatalf("roster=%+v deleted=%+v err=%v", roster, deleted, err)
	}
	if want := clock.Now().Add(7 * 24 * time.Hour).Unix(); deleted[0].PurgeAt != want {
		t.Fatalf("PurgeAt = %d, want %d", deleted[0].PurgeAt, want)
	}

	clock.Advance(6 * 24 * time.Hour)
	// The earlier session has expired by now; the player signs in again.
	if login, err = api.Login(ctx, "keeper", "password1"); err != nil {
		t.Fatal(err)
	}
	restored, err := api.RestoreCharacter(ctx, login.Session, "hero")
	if err != nil {
		t.Fatalf("restore within 7 days: %v", err)
	}
	if restored.Profile.Level != 42 {
		t.Fatalf("restore must bring back the progress, got level %d", restored.Profile.Level)
	}
	if got, ok, _ := store.Load("Hero"); !ok || got.Gold != 9001 {
		t.Fatalf("restored save = %+v ok=%v", got, ok)
	}
	if err := auth.JoinVerifier(svc.Secret, store, svc.Now)("Hero", restored.JoinToken); err != nil {
		t.Fatalf("a restored character must be joinable: %v", err)
	}
	if deleted, _ := api.DeletedCharacters(ctx, login.Session); len(deleted) != 0 {
		t.Fatalf("a restored character leaves the deleted list: %+v", deleted)
	}

	// Another account cannot restore it.
	other, _ := api.Register(ctx, "thief", "password1")
	if err := api.DeleteCharacter(ctx, login.Session, "Hero"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.RestoreCharacter(ctx, other.Session, "Hero"); apiStatus(err) != http.StatusNotFound {
		t.Fatalf("another account must not restore the character, got %v", err)
	}

	clock.Advance(7*24*time.Hour + time.Minute)
	if n, err := svc.PurgeDeletedCharacters(); err != nil || n != 1 {
		t.Fatalf("PurgeDeletedCharacters = %d, %v; want 1", n, err)
	}
	if login, err = api.Login(ctx, "keeper", "password1"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.RestoreCharacter(ctx, login.Session, "Hero"); apiStatus(err) != http.StatusNotFound {
		t.Fatalf("a purged character cannot be restored, got %v", err)
	}
	if _, ok, _ := store.TrashedCharacter("Hero"); ok {
		t.Fatal("the purge must drop the deleted save")
	}
	if owner, ok, _ := store.CharacterOwner("Hero"); !ok || owner == "thief" {
		t.Fatalf("the purged name stays reserved for its account: owner=%q ok=%v", owner, ok)
	}
}

// The roster purges lazily too, and restore respects the roster cap.
func TestDeletedCharactersPurgeLazilyAndRestoreNeedsAFreeSlot(t *testing.T) {
	svc, _, api, clock := newClockedService(t)
	ctx := context.Background()
	login, _ := api.Register(ctx, "full", "password1")
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Gone"}); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteCharacter(ctx, login.Session, "Gone"); err != nil {
		t.Fatal(err)
	}
	for i := range auth.MaxCharactersPerAccount {
		if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Alt" + string(rune('A'+i))}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := api.RestoreCharacter(ctx, login.Session, "Gone"); apiStatus(err) != http.StatusConflict {
		t.Fatalf("restore into a full roster must be 409, got %v", err)
	}
	if _, _, err := svc.RestoreDeletedCharacter("Gone"); !errors.Is(err, auth.ErrRosterFull) {
		t.Fatalf("operator restore into a full roster = %v", err)
	}
	clock.Advance(8 * 24 * time.Hour)
	login, err := api.Login(ctx, "full", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if deleted, err := api.DeletedCharacters(ctx, login.Session); err != nil || len(deleted) != 0 {
		t.Fatalf("an expired deletion must disappear from the roster: %+v, %v", deleted, err)
	}
	if _, _, err := svc.RestoreDeletedCharacter("Gone"); !errors.Is(err, auth.ErrNoDeletedCharacter) {
		t.Fatalf("an expired deletion cannot be restored by operators either, got %v", err)
	}
}
