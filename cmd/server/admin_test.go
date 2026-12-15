//go:build !js

package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

const adminTestToken = "secret-token"

// adminFixture wires the admin API to a real SQLite store, save queue, live-ops hub and account service, like run() does.
type adminFixture struct {
	t     *testing.T
	mux   *http.ServeMux
	api   *adminAPI
	hub   *sim.LiveOpsHub
	store *progression.SQLStore
	saves *progression.SaveQueue
	svc   *auth.Service
	acct  *auth.Client
}

func newAdminFixture(t *testing.T) *adminFixture {
	t.Helper()
	dir := t.TempDir()
	store, err := progression.OpenSQLiteStore(filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	saves := progression.NewSaveQueue(store)
	hub := sim.NewLiveOpsHub()
	hub.ResetReports()
	if err := hub.AttachSanctionStore(store); err != nil {
		t.Fatal(err)
	}
	// Sanction changes are written by a background writer; let it finish before the store closes and TempDir is removed, or a late write recreates the SQLite journal files in a directory being deleted.
	t.Cleanup(func() { _ = hub.FlushSanctions() })
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	svc := &auth.Service{Secret: "fixture-secret", Accounts: store, Profiles: saves, BcryptCost: bcrypt.MinCost, IsBanned: hub.IsBanned}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	f := &adminFixture{t: t, mux: http.NewServeMux(), hub: hub, store: store, saves: saves, svc: svc, acct: auth.NewClient(srv.URL)}
	f.api = &adminAPI{
		token: adminTestToken, hub: hub, store: saves, saves: saves, accounts: store, audit: store, accountsSvc: svc,
		sql: store, backupDir: filepath.Join(dir, "backups"), backupKeep: 5, bundle: bundle,
		servers: func() []*server.Server { return nil }, names: server.NewNameLocks(), started: time.Now(),
	}
	registerAdminRoutes(f.mux, f.api)
	return f
}

// call sends an authorized admin request and decodes the JSON answer.
func (f *adminFixture) call(method, path, body string) (int, map[string]any) {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminTestToken)
	req.Header.Set("X-Admin-Actor", "ops-alice")
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		f.t.Fatalf("%s %s: answer is not a JSON object (%d): %s", method, path, rec.Code, rec.Body)
	}
	return rec.Code, out
}

func (f *adminFixture) auditTotal() int {
	f.t.Helper()
	_, total, err := f.store.ListAudit(0, 1)
	if err != nil {
		f.t.Fatal(err)
	}
	return total
}

// character creates an account-owned character with the given level and gold.
func (f *adminFixture) character(account, name string, level, gold int) {
	f.t.Helper()
	login, err := f.acct.Register(context.Background(), account, "password1")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.acct.CreateCharacter(context.Background(), login.Session, auth.CreateCharacterRequest{Name: name}); err != nil {
		f.t.Fatal(err)
	}
	f.setProgress(name, level, gold)
}

func (f *adminFixture) setProgress(name string, level, gold int) {
	f.t.Helper()
	snap, ok, err := f.saves.Load(name)
	if err != nil || !ok {
		f.t.Fatalf("load %s: %v %v", name, ok, err)
	}
	snap.Level, snap.Gold = level, gold
	if err := f.saves.Save(snap); err != nil {
		f.t.Fatal(err)
	}
}

func adminRoutes() []struct{ method, path string } {
	return []struct{ method, path string }{
		{http.MethodGet, "/admin/ops"}, {http.MethodGet, "/admin/players"}, {http.MethodGet, "/admin/character?name=Hero"},
		{http.MethodGet, "/admin/reports"}, {http.MethodGet, "/admin/stats"}, {http.MethodGet, "/admin/audit"},
		{http.MethodGet, "/admin/backups"}, {http.MethodPost, "/admin/announce"}, {http.MethodPost, "/admin/kick"},
		{http.MethodPost, "/admin/ban"}, {http.MethodPost, "/admin/unban"}, {http.MethodPost, "/admin/mute"},
		{http.MethodPost, "/admin/unmute"}, {http.MethodPost, "/admin/mail"}, {http.MethodPost, "/admin/character/undelete"},
		{http.MethodPost, "/admin/character/restore"}, {http.MethodPost, "/admin/backup"},
		{http.MethodPost, "/admin/reports/resolve"}, {http.MethodGet, "/admin/alerts"}, {http.MethodGet, "/admin/motd"}, {http.MethodPost, "/admin/motd"},
	}
}

// Every admin route refuses a missing, wrong or empty-configured token with a JSON 401 and changes nothing.
func TestAdminRoutesDenyWithoutToken(t *testing.T) {
	f := newAdminFixture(t)
	empty := http.NewServeMux()
	registerAdminRoutes(empty, &adminAPI{token: "   ", hub: f.hub, store: f.saves, audit: f.store})
	// Each refused request comes from its own address, so the per-address failure throttle (TestAdminBadTokensAreThrottledPerAddress) does not turn these 401s into 429s.
	remotes := 0
	for _, rt := range adminRoutes() {
		for name, setup := range map[string]func(*http.Request){
			"no token":    func(*http.Request) {},
			"wrong token": func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") },
			"bad header":  func(r *http.Request) { r.Header.Set("X-Admin-Token", adminTestToken+"x") },
		} {
			req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(`{"target":"X","reason":"r"}`))
			remotes++
			req.RemoteAddr = fmt.Sprintf("10.1.%d.%d:4000", remotes/250, remotes%250)
			setup(req)
			rec := httptest.NewRecorder()
			f.mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"error":"unauthorized"`) {
				t.Errorf("%s %s (%s) = %d %s, want JSON 401", rt.method, rt.path, name, rec.Code, rec.Body)
			}
		}
		req := httptest.NewRequest(rt.method, rt.path, nil)
		remotes++
		req.RemoteAddr = fmt.Sprintf("10.1.%d.%d:4000", remotes/250, remotes%250)
		req.Header.Set("X-Admin-Token", "   ")
		rec := httptest.NewRecorder()
		empty.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with an empty configured token = %d, want 401", rt.method, rt.path, rec.Code)
		}
	}
	if f.auditTotal() != 0 {
		t.Fatal("refused requests must not write audit rows")
	}
	if _, banned := f.hub.IsBanned("X"); banned {
		t.Fatal("an unauthorized ban must not apply")
	}
	// Methods are enforced too, with a JSON error.
	req := httptest.NewRequest(http.MethodGet, "/admin/ban", nil)
	req.Header.Set("X-Admin-Token", adminTestToken)
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || !strings.Contains(rec.Body.String(), "method_not_allowed") {
		t.Fatalf("GET /admin/ban = %d %s", rec.Code, rec.Body)
	}
}

// TestAdminBadTokensAreThrottledPerAddress refuses an address that sent too many bad admin tokens with 429 (even with the right token) until the window passes, without affecting other addresses.
func TestAdminBadTokensAreThrottledPerAddress(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	mux := http.NewServeMux()
	registerAdminRoutes(mux, &adminAPI{token: "secret-token", hub: sim.NewLiveOpsHub(), store: progression.NewMemoryStore(), now: func() time.Time { return now }})
	get := func(remote, token string) int {
		req := httptest.NewRequest(http.MethodGet, "/admin/ops", nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Admin-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := range adminAuthFailLimit {
		if code := get("203.0.113.7:5000", fmt.Sprintf("guess-%d", i)); code != http.StatusUnauthorized {
			t.Fatalf("guess %d = %d, want 401", i, code)
		}
	}
	if code := get("203.0.113.7:5001", "guess-x"); code != http.StatusTooManyRequests {
		t.Fatalf("past the limit a bad token = %d, want 429", code)
	}
	if code := get("203.0.113.7:5002", "secret-token"); code != http.StatusTooManyRequests {
		t.Fatalf("a throttled address must not get its token checked, got %d", code)
	}
	if code := get("198.51.100.2:5000", "secret-token"); code != http.StatusOK {
		t.Fatalf("another address must not be throttled, got %d", code)
	}
	now = now.Add(adminAuthFailWindow)
	if code := get("203.0.113.7:5003", "secret-token"); code != http.StatusOK {
		t.Fatalf("after the window the address must be let back in, got %d", code)
	}
}

func TestAdminTokenIsTrimmedConsistently(t *testing.T) {
	hub := sim.NewLiveOpsHub()
	mux := http.NewServeMux()
	registerAdminRoutes(mux, &adminAPI{token: "  secret-token \n", hub: hub, store: progression.NewMemoryStore()})
	req := httptest.NewRequest(http.MethodGet, "/admin/ops", nil)
	req.Header.Set("X-Admin-Token", "secret-token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("trimmed admin token must authorize, got %d", rec.Code)
	}
}

func TestAdminSanctionsWithReasonAndExpiry(t *testing.T) {
	f := newAdminFixture(t)
	in2h := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	code, out := f.call(http.MethodPost, "/admin/ban", `{"target":"Cheater01","reason":"加速外挂","expiresAt":"`+in2h+`"}`)
	if code != http.StatusOK || out["expiresAt"] != in2h {
		t.Fatalf("ban = %d %v", code, out)
	}
	if reason, banned := f.hub.IsBanned("cheater01"); !banned || reason != "加速外挂" {
		t.Fatalf("ban not applied: %q %v", reason, banned)
	}
	for _, sn := range f.hub.Sanctions() {
		if sn.Target == "Cheater01" && (sn.ExpiresAt.Before(time.Now().Add(110*time.Minute)) || sn.ExpiresAt.After(time.Now().Add(2*time.Hour))) {
			t.Fatalf("ban expiry = %v, want about two hours", sn.ExpiresAt)
		}
	}
	for _, bad := range []string{
		`{"target":"X","reason":""}`,
		`{"target":"","reason":"r"}`,
		`{"target":"X","reason":"r","minutes":5,"permanent":true}`,
		`{"target":"X","reason":"r","expiresAt":"2000-01-01T00:00:00Z"}`,
		`{"target":"X","reason":"r","expiresAt":"tomorrow"}`,
		`{"target":"X","reason":"r","minutes":-1}`,
		`{"target":"X","reason":"r","kind":7}`,
		`{"target":"X","reason":"r","unknown":1}`,
		`not json`,
	} {
		if code, out := f.call(http.MethodPost, "/admin/ban", bad); code != http.StatusBadRequest || out["error"] == nil || out["message"] == nil {
			t.Errorf("ban %s = %d %v, want a JSON 400", bad, code, out)
		}
	}
	if code, out := f.call(http.MethodPost, "/admin/ban", `{"target":"Forever","reason":"rmt","permanent":true}`); code != http.StatusOK || out["permanent"] != true {
		t.Fatalf("permanent ban = %d %v", code, out)
	}
	if code, out := f.call(http.MethodPost, "/admin/unban", `{"target":"Cheater01","reason":"appeal accepted"}`); code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unban = %d %v", code, out)
	}
	if _, banned := f.hub.IsBanned("Cheater01"); banned {
		t.Fatal("unban must lift the ban")
	}

	if code, out := f.call(http.MethodPost, "/admin/mute", `{"target":"Loud","reason":"刷屏","minutes":30}`); code != http.StatusOK || out["kind"] != float64(1) {
		t.Fatalf("mute = %d %v", code, out)
	}
	if _, muted := f.hub.IsMuted("Loud"); !muted {
		t.Fatal("mute must apply")
	}
	if code, _ := f.call(http.MethodPost, "/admin/mute", `{"target":"Loud","reason":"x","kind":0}`); code != http.StatusBadRequest {
		t.Fatalf("mute with a kind must be refused, got %d", code)
	}
	if code, out := f.call(http.MethodPost, "/admin/unmute", `{"target":"Loud"}`); code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unmute = %d %v", code, out)
	}
	if _, muted := f.hub.IsMuted("Loud"); muted {
		t.Fatal("unmute must lift the mute")
	}
	// Sanctions are persisted, so they survive a restart.
	if err := f.hub.FlushSanctions(); err != nil {
		t.Fatal(err)
	}
	list, _ := f.store.ListSanctions()
	if len(list) != 1 || list[0].Target != "Forever" {
		t.Fatalf("persisted sanctions = %+v", list)
	}
}

func TestAdminLookupMailReportsStatsAndAnnounce(t *testing.T) {
	f := newAdminFixture(t)
	f.character("heroacct", "Hero", 17, 4321)
	f.hub.Social().SetOnline(nil, 0, sim.Presence{Name: "Hero", Level: 17, Zone: "风起平原", RoomTag: "hub-1"}, progression.LeaderboardScores{})

	code, out := f.call(http.MethodGet, "/admin/character?name=hero", "")
	if code != http.StatusOK || out["level"] != float64(17) || out["gold"] != float64(4321) || out["account"] != "heroacct" || out["online"] != true {
		t.Fatalf("lookup = %d %v", code, out)
	}
	if loc, _ := out["location"].(map[string]any); loc["zone"] != "风起平原" || loc["room"] != "hub-1" {
		t.Fatalf("lookup location = %v", out["location"])
	}
	if eq, _ := out["equipment"].([]any); eq == nil {
		t.Fatalf("lookup must list equipment: %v", out)
	}
	if code, out := f.call(http.MethodGet, "/admin/character?name=Nobody", ""); code != http.StatusNotFound || out["error"] != "not_found" {
		t.Fatalf("unknown lookup = %d %v", code, out)
	}
	if code, _ := f.call(http.MethodGet, "/admin/character", ""); code != http.StatusBadRequest {
		t.Fatalf("lookup without a name must be 400, got %d", code)
	}

	code, out = f.call(http.MethodGet, "/admin/players", "")
	if players, _ := out["players"].([]any); code != http.StatusOK || len(players) != 1 {
		t.Fatalf("players = %d %v", code, out)
	}

	item := f.api.bundle.Items.Items()[0].ID
	code, out = f.call(http.MethodPost, "/admin/mail", `{"to":"Hero","subject":"补偿","body":"维护补偿","gold":500,"itemId":"`+item+`","itemCount":1}`)
	if code != http.StatusOK || out["queued"] != true {
		t.Fatalf("mail = %d %v", code, out)
	}
	letters := f.hub.Social().TakeLetters(10)
	if len(letters) != 1 {
		t.Fatalf("the letter must be queued for delivery, got %d", len(letters))
	}
	for _, bad := range []string{
		`{"to":"Nobody","subject":"s","body":"b"}`,
		`{"to":"Hero","subject":"","body":"b"}`,
		`{"to":"Hero","subject":"s","itemId":"no-such-item"}`,
		`{"to":"Hero","subject":"s","gold":-5}`,
		`{"to":"Hero","subject":"s","gold":99999999999}`,
		`{"to":"Hero","subject":"s","itemCount":3}`,
		`{"to":"Hero","subject":"s"}`,
	} {
		if code, out := f.call(http.MethodPost, "/admin/mail", bad); code < 400 || code >= 500 || out["error"] == nil {
			t.Errorf("mail %s = %d %v, want a JSON 4xx", bad, code, out)
		}
	}

	if _, err := f.hub.SubmitReport("Hero", "Griefer", protocol.ReportCategoryChat, "spam"); err != nil {
		t.Fatal(err)
	}
	if code, out := f.call(http.MethodGet, "/admin/reports", ""); code != http.StatusOK || out["count"] != float64(1) {
		t.Fatalf("reports = %d %v", code, out)
	}
	code, out = f.call(http.MethodGet, "/admin/stats", "")
	if code != http.StatusOK || out["onlinePlayers"] != float64(1) || out["schemaVersion"] != float64(progression.LatestSchemaVersion()) || out["saveQueue"] == nil {
		t.Fatalf("stats = %d %v", code, out)
	}
	if code, out := f.call(http.MethodPost, "/admin/announce", `{"kind":1,"title":"维护","body":"今晚维护"}`); code != http.StatusOK || out["title"] != "维护" {
		t.Fatalf("announce = %d %v", code, out)
	}
	if code, _ := f.call(http.MethodPost, "/admin/announce", `{"kind":9,"body":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("announce with a bad kind must be 400, got %d", code)
	}
	if code, out := f.call(http.MethodPost, "/admin/kick", `{"name":"Hero"}`); code != http.StatusNotFound || out["error"] != "not_online" {
		t.Fatalf("kick without a connected session = %d %v", code, out)
	}
}

func TestAdminUndeleteRestoresASoftDeletedCharacter(t *testing.T) {
	f := newAdminFixture(t)
	ctx := context.Background()
	login, err := f.acct.Register(ctx, "undo", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.acct.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Oops"}); err != nil {
		t.Fatal(err)
	}
	f.setProgress("Oops", 33, 77)
	if err := f.acct.DeleteCharacter(ctx, login.Session, "Oops"); err != nil {
		t.Fatal(err)
	}
	if code, out := f.call(http.MethodPost, "/admin/character/undelete", `{"name":"Oops"}`); code != http.StatusOK || out["account"] != "undo" || out["level"] != float64(33) {
		t.Fatalf("undelete = %d %v", code, out)
	}
	roster, err := f.acct.Characters(ctx, login.Session)
	if err != nil || len(roster) != 1 || roster[0].Profile.Level != 33 {
		t.Fatalf("roster after undelete = %+v, %v", roster, err)
	}
	if code, out := f.call(http.MethodPost, "/admin/character/undelete", `{"name":"Oops"}`); code != http.StatusNotFound || out["error"] != "not_found" {
		t.Fatalf("undelete of a live character = %d %v", code, out)
	}
}

func TestFailedSavePreservesLastBackup(t *testing.T) {
	f := newAdminFixture(t)
	f.api.backupKeep = 1
	f.character("backup-player", "Haven", 10, 80)
	path, err := f.api.takeBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(filepath.Dir(f.api.backupDir), "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER refuse_save BEFORE INSERT ON characters BEGIN SELECT RAISE(FAIL, 'save unavailable'); END"); err != nil {
		t.Fatal(err)
	}
	defer f.saves.Close()
	snap, ok, err := f.saves.Load("Haven")
	if err != nil || !ok {
		t.Fatalf("load Haven: %v %v", ok, err)
	}
	snap.Gold = 125
	f.saves.Enqueue(snap)
	code, _ := f.call(http.MethodPost, "/admin/backup", "")
	list, err := progression.ListBackups(f.api.backupDir)
	if code != http.StatusInternalServerError || err != nil || len(list) != 1 || list[0].Name != filepath.Base(path) {
		t.Fatalf("failed save must preserve %s: status=%d list=%v err=%v", filepath.Base(path), code, list, err)
	}
	if _, err := db.Exec("DROP TRIGGER refuse_save"); err != nil {
		t.Fatal(err)
	}
	next, err := f.api.takeBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := progression.ReadBackupCharacter(context.Background(), next, "Haven")
	if err != nil || !ok || got.Gold != 125 {
		t.Fatalf("backup after retry: found=%v gold=%d err=%v", ok, got.Gold, err)
	}
}

// A rollback restores exactly one character from a backup, leaves every other character alone, refuses while the character is online, and writes an audit row.
func TestAdminCharacterRollbackIsIsolatedAndRefusesOnline(t *testing.T) {
	f := newAdminFixture(t)
	f.character("victimacct", "Victim", 30, 5000)
	f.character("otheracct", "Bystander", 12, 100)

	code, out := f.call(http.MethodPost, "/admin/backup", "")
	if code != http.StatusOK {
		t.Fatalf("backup = %d %v", code, out)
	}
	file, _ := out["file"].(string)
	if code, out := f.call(http.MethodGet, "/admin/backups", ""); code != http.StatusOK || len(out["backups"].([]any)) != 1 {
		t.Fatalf("backups = %d %v", code, out)
	}

	// After the backup the victim gets robbed and the bystander keeps playing.
	f.setProgress("Victim", 30, 3)
	f.setProgress("Bystander", 13, 250)

	f.hub.Social().SetOnline(nil, 0, sim.Presence{Name: "Victim", Level: 30, Zone: "z", RoomTag: "hub-1"}, progression.LeaderboardScores{})
	before := f.auditTotal()
	if code, out := f.call(http.MethodPost, "/admin/character/restore", `{"name":"Victim","backup":"`+file+`"}`); code != http.StatusConflict || out["error"] != "online" {
		t.Fatalf("rollback of an online character = %d %v, want 409 online", code, out)
	}
	if f.auditTotal() != before {
		t.Fatal("a refused rollback must not write an audit row")
	}
	f.hub.Social().SetOffline(nil, "Victim")

	for _, bad := range []string{
		`{"name":"Victim","backup":"../aether.db"}`,
		`{"name":"Victim","backup":"aether-19990101T000000.000000000Z.db"}`,
		`{"name":"Ghost","backup":"` + file + `"}`,
	} {
		if code, out := f.call(http.MethodPost, "/admin/character/restore", bad); code < 400 || code >= 500 || out["error"] == nil {
			t.Errorf("rollback %s = %d %v, want a JSON 4xx", bad, code, out)
		}
	}

	if code, out := f.call(http.MethodPost, "/admin/character/restore", `{"name":"victim","backup":"`+file+`"}`); code != http.StatusOK || out["gold"] != float64(5000) {
		t.Fatalf("rollback = %d %v", code, out)
	}
	victim, _, _ := f.saves.Load("Victim")
	bystander, _, _ := f.saves.Load("Bystander")
	if victim.Gold != 5000 {
		t.Fatalf("victim after rollback = %+v", victim)
	}
	if bystander.Level != 13 || bystander.Gold != 250 {
		t.Fatalf("the rollback must not touch other characters: bystander = level %d gold %d", bystander.Level, bystander.Gold)
	}
	entries, _, _ := f.store.ListAudit(0, 1)
	if len(entries) != 1 || entries[0].Action != "character.restore" || entries[0].Target != "victim" || entries[0].Actor != "ops-alice" {
		t.Fatalf("rollback audit row = %+v", entries)
	}
	// The hold is released: the character can log in again.
	if _, held := f.hub.IsBanned("Victim"); held {
		t.Fatal("the rollback must release its join hold")
	}
}

// Every state-changing admin action writes exactly one audit row naming the actor, target and parameters; the log pages newest first and cannot be deleted through the API.
func TestAdminAuditOneRowPerAction(t *testing.T) {
	f := newAdminFixture(t)
	f.character("mailacct", "Mailee", 5, 10)
	ctx := context.Background()
	login, _ := f.acct.Register(ctx, "deleter", "password1")
	if _, err := f.acct.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Trashed"}); err != nil {
		t.Fatal(err)
	}
	if err := f.acct.DeleteCharacter(ctx, login.Session, "Trashed"); err != nil {
		t.Fatal(err)
	}
	_, backup := f.call(http.MethodPost, "/admin/backup", "")
	if f.auditTotal() != 1 {
		t.Fatalf("the backup must write one audit row, have %d", f.auditTotal())
	}
	file, _ := backup["file"].(string)

	actions := []struct {
		action, method, path, body, target string
	}{
		{"announce", http.MethodPost, "/admin/announce", `{"kind":0,"title":"t","body":"b"}`, ""},
		{"ban", http.MethodPost, "/admin/ban", `{"target":"Bad","reason":"r","minutes":10}`, "Bad"},
		{"unban", http.MethodPost, "/admin/unban", `{"target":"Bad"}`, "Bad"},
		{"mute", http.MethodPost, "/admin/mute", `{"target":"Bad","reason":"r","minutes":10}`, "Bad"},
		{"unmute", http.MethodPost, "/admin/unmute", `{"target":"Bad"}`, "Bad"},
		{"mail", http.MethodPost, "/admin/mail", `{"to":"Mailee","subject":"s","gold":5}`, "Mailee"},
		{"character.undelete", http.MethodPost, "/admin/character/undelete", `{"name":"Trashed"}`, "Trashed"},
		{"character.restore", http.MethodPost, "/admin/character/restore", `{"name":"Mailee","backup":"` + file + `"}`, "Mailee"},
		{"backup", http.MethodPost, "/admin/backup", ``, ""},
	}
	for _, a := range actions {
		before := f.auditTotal()
		code, out := f.call(a.method, a.path, a.body)
		if code != http.StatusOK {
			t.Fatalf("%s = %d %v", a.action, code, out)
		}
		if got := f.auditTotal(); got != before+1 {
			t.Fatalf("%s wrote %d audit rows, want exactly 1", a.action, got-before)
		}
		e, _, _ := f.store.ListAudit(0, 1)
		if e[0].Action != a.action || e[0].Actor != "ops-alice" || e[0].Remote == "" || e[0].CreatedAt.IsZero() || len(e[0].Params) < 2 {
			t.Fatalf("%s audit row = %+v", a.action, e[0])
		}
		if a.target != "" && e[0].Target != a.target {
			t.Fatalf("%s audit target = %q, want %q", a.action, e[0].Target, a.target)
		}
	}
	// Reads never write audit rows.
	before := f.auditTotal()
	for _, path := range []string{"/admin/ops", "/admin/players", "/admin/reports", "/admin/stats", "/admin/audit", "/admin/backups", "/admin/character?name=Mailee"} {
		if code, _ := f.call(http.MethodGet, path, ""); code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, code)
		}
	}
	if f.auditTotal() != before {
		t.Fatal("read-only requests must not write audit rows")
	}

	code, out := f.call(http.MethodGet, "/admin/audit?page=2&size=3", "")
	entries, _ := out["entries"].([]any)
	if code != http.StatusOK || out["total"] != float64(len(actions)+1) || len(entries) != 3 {
		t.Fatalf("audit page 2 = %d %v", code, out)
	}
	first, _ := entries[0].(map[string]any)
	if first["action"] != actions[len(actions)-4].action {
		t.Fatalf("audit pages newest first: page 2 starts with %v, want %s", first["action"], actions[len(actions)-4].action)
	}
	if code, _ := f.call(http.MethodGet, "/admin/audit?page=0", ""); code != http.StatusBadRequest {
		t.Fatalf("page=0 must be 400, got %d", code)
	}
	for _, method := range []string{http.MethodDelete, http.MethodPost, http.MethodPut} {
		if code, _ := f.call(method, "/admin/audit", ""); code != http.StatusMethodNotAllowed {
			t.Fatalf("%s /admin/audit = %d, want 405: the audit log is append-only", method, code)
		}
	}
	if f.auditTotal() != len(actions)+1 {
		t.Fatal("audit rows must survive delete attempts")
	}
}

// The legacy /admin/ban kind field keeps older tooling working.
func TestAdminBanKindOneStillMutes(t *testing.T) {
	f := newAdminFixture(t)
	if code, _ := f.call(http.MethodPost, "/admin/ban", `{"target":"Old","reason":"r","kind":1,"minutes":5}`); code != http.StatusOK {
		t.Fatalf("legacy mute = %d", code)
	}
	if _, muted := f.hub.IsMuted("Old"); !muted {
		t.Fatal("kind 1 on /admin/ban must mute")
	}
	if code, out := f.call(http.MethodPost, "/admin/unban", `{"target":"Old","kind":1}`); code != http.StatusOK || out["removed"] != true {
		t.Fatalf("legacy unmute = %d %v", code, out)
	}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(adminError{Code: "x", Message: "y"})
	if !strings.Contains(buf.String(), `"error":"x"`) {
		t.Fatalf("admin errors must carry an error code: %s", buf.String())
	}
}
