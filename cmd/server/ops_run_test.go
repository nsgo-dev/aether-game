//go:build !js

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// adminHTTP sends one admin API request to a running server and decodes its JSON answer.
func adminHTTP(t *testing.T, base, token, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s %s: answer is not a JSON object (%d): %s", method, path, resp.StatusCode, raw)
	}
	return resp.StatusCode, out
}

// A backup taken through the admin API while the database is being written restores into a fresh server that serves the backed-up characters, and nothing written after the backup.
func TestRunBackupUnderWriteLoadRestoresIntoAFreshServer(t *testing.T) {
	dir := t.TempDir()
	store, err := progression.OpenSQLiteStore(filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i, name := range []string{"Keeper", "Warden"} {
		if err := store.Save(progression.ProfileSnapshot{Version: progression.SnapshotVersion, Name: name, Level: 40 + i, Gold: 777 * (i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	const token = "ops-backup-token"
	backupDir := filepath.Join(dir, "backups")
	wsAddr, metricsAddr := freeAddr(t), freeAddr(t)
	startRun(t, runConfig{wsAddr: wsAddr, metricsAddr: metricsAddr, adminToken: token, backupDir: backupDir, backupKeep: 3, serverCfg: baseServerCfg(store)}, metricsAddr)
	base := "http://" + metricsAddr

	// Writers keep saving characters while the backup runs.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				name := fmt.Sprintf("Load%d-%d", w, i%25)
				if err := store.Save(progression.ProfileSnapshot{Version: progression.SnapshotVersion, Name: name, Level: 1 + i%60, Gold: i}); err != nil {
					t.Errorf("writer %d: %v", w, err)
					return
				}
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	code, out := adminHTTP(t, base, token, http.MethodPost, "/admin/backup", "")
	close(stop)
	wg.Wait()
	if code != http.StatusOK {
		t.Fatalf("POST /admin/backup = %d %v", code, out)
	}
	file, _ := out["file"].(string)
	if !progression.IsBackupFileName(file) || out["size"].(float64) <= 0 {
		t.Fatalf("backup answer = %v", out)
	}
	code, out = adminHTTP(t, base, token, http.MethodGet, "/admin/backups", "")
	if list, _ := out["backups"].([]any); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("GET /admin/backups = %d %v", code, out)
	}
	// Written after the backup: must not be in it.
	if err := store.Save(progression.ProfileSnapshot{Version: progression.SnapshotVersion, Name: "Latecomer", Level: 9}); err != nil {
		t.Fatal(err)
	}

	// Restore procedure from docs/backup.md: copy the backup file into place as the database and start a server on it.
	restored := filepath.Join(t.TempDir(), "aether.db")
	src, err := os.ReadFile(filepath.Join(backupDir, file))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(restored, src, 0o600); err != nil {
		t.Fatal(err)
	}
	fresh, err := progression.OpenSQLiteStore(restored)
	if err != nil {
		t.Fatalf("open the restored database: %v", err)
	}
	defer fresh.Close()
	ws2, metrics2 := freeAddr(t), freeAddr(t)
	startRun(t, runConfig{wsAddr: ws2, metricsAddr: metrics2, adminToken: token, serverCfg: baseServerCfg(fresh)}, metrics2)
	base2 := "http://" + metrics2
	for i, name := range []string{"Keeper", "Warden"} {
		code, out := adminHTTP(t, base2, token, http.MethodGet, "/admin/character?name="+name, "")
		if code != http.StatusOK || out["level"] != float64(40+i) || out["gold"] != float64(777*(i+1)) {
			t.Fatalf("restored %s = %d %v", name, code, out)
		}
	}
	if code, _ := adminHTTP(t, base2, token, http.MethodGet, "/admin/character?name=Latecomer", ""); code != http.StatusNotFound {
		t.Fatalf("a character saved after the backup must not be restored, got %d", code)
	}
	code, out = adminHTTP(t, base2, token, http.MethodGet, "/admin/stats", "")
	if code != http.StatusOK || out["schemaVersion"] != float64(progression.LatestSchemaVersion()) {
		t.Fatalf("restored server stats = %d %v", code, out)
	}
}

// Server logs are JSON lines carrying account, player and room context, and never a password, session token, join token or admin token.
func TestRunLogsAreStructuredAndRedacted(t *testing.T) {
	var buf syncBuffer
	logger := newLogger(&buf, slog.LevelDebug, true)
	const (
		secret     = "log-secret-key"
		adminToken = "log-admin-token-value"
		password   = "Sup3r-Secret-Pw"
		wrongPw    = "Wr0ng-Secret-Pw"
	)
	wsAddr, authAddr, metricsAddr := freeAddr(t), freeAddr(t), freeAddr(t)
	startRunLogged(t, runConfig{
		wsAddr: wsAddr, authAddr: authAddr, metricsAddr: metricsAddr, adminToken: adminToken, authSecret: secret,
		serverCfg: baseServerCfg(progression.NewMemoryStore()), presenceLogEvery: 10 * time.Millisecond,
	}, authAddr, logger)

	ctx := context.Background()
	api := auth.NewClient("http://" + authAddr)
	reg, err := api.Register(ctx, "logger-acct", password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Login(ctx, "logger-acct", wrongPw); err == nil {
		t.Fatal("a wrong password must fail")
	}
	login, err := api.Login(ctx, "logger-acct", password)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Scribe"})
	if err != nil {
		t.Fatal(err)
	}
	if err := joinOutcome(t, wsAddr, "Scribe", ch.JoinToken+"x"); err == nil {
		t.Fatal("a tampered join token must be refused")
	}
	if code, _ := adminHTTP(t, "http://"+metricsAddr, adminToken+"-wrong", http.MethodGet, "/admin/ops", ""); code != http.StatusUnauthorized {
		t.Fatalf("wrong admin token = %d", code)
	}
	if code, _ := adminHTTP(t, "http://"+metricsAddr, adminToken, http.MethodPost, "/admin/announce", `{"body":"hi"}`); code != http.StatusOK {
		t.Fatalf("announce = %d", code)
	}

	// Stay connected until the presence log reports the character online, then leave.
	tr, err := netplay.DialWebSocket("ws://"+wsAddr, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess := client.NewSession(tr, 1, client.Options{Room: "log-room", Name: "Scribe", AuthToken: ch.JoinToken})
	waitLog := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("no %s log; logs:\n%s", what, buf.String())
			}
			if sess != nil {
				if err := sess.Step(protocol.Input{}); err != nil {
					t.Fatalf("Step: %v", err)
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitLog("player.online", func() bool { return strings.Contains(buf.String(), `"event":"player.online"`) })
	sess.Close()
	sess = nil
	waitLog("player.offline", func() bool { return strings.Contains(buf.String(), `"event":"player.offline"`) })

	logs := buf.String()
	for _, leak := range []string{password, wrongPw, reg.Session, login.Session, ch.JoinToken, secret, adminToken} {
		if leak != "" && strings.Contains(logs, leak) {
			t.Fatalf("logs leak a credential %q:\n%s", leak, logs)
		}
	}
	events := map[string]map[string]any{}
	sc := bufio.NewScanner(strings.NewReader(logs))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var line map[string]any
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("log line is not JSON: %s", sc.Text())
		}
		if line["time"] == nil || line["level"] == nil || line["msg"] == nil {
			t.Fatalf("log line lacks time/level/msg: %s", sc.Text())
		}
		if ev, ok := line["event"].(string); ok {
			if _, seen := events[ev]; !seen {
				events[ev] = line
			}
		}
	}
	want := map[string][]string{
		"auth.register":          {"account", "ip"},
		"auth.login.failed":      {"account", "ip", "reason"},
		"auth.login":             {"account", "ip"},
		"auth.character.created": {"account", "player"},
		"auth.join.failed":       {"player"},
		"auth.join":              {"player"},
		"player.online":          {"player", "room"},
		"player.offline":         {"player", "room"},
		"admin.unauthorized":     {"path", "remote"},
		"admin.announce":         {"actor", "remote"},
	}
	for ev, attrs := range want {
		line, ok := events[ev]
		if !ok {
			t.Errorf("no %s event in the logs", ev)
			continue
		}
		for _, a := range attrs {
			if v, ok := line[a]; !ok || v == "" {
				t.Errorf("%s lacks %q: %v", ev, a, line)
			}
		}
	}
	if events["auth.login.failed"]["account"] != "logger-acct" || events["player.online"]["player"] != "Scribe" {
		t.Fatalf("log context is wrong: %v / %v", events["auth.login.failed"], events["player.online"])
	}
}

func TestRedactAttrHidesCredentials(t *testing.T) {
	for _, a := range []slog.Attr{
		slog.String("password", "p"), slog.String("Session", "s"), slog.String("join_token", "t"), slog.String("AdminToken", "t"),
		slog.String("authorization", "Bearer x"), slog.String("header", "Bearer abc.def"), slog.String("auth_secret", "s"), slog.Int("token_gen", 3),
	} {
		if got := redactAttr(nil, a); got.Value.String() != redactedValue {
			t.Errorf("redactAttr(%s) = %v, want redacted", a.Key, got.Value)
		}
	}
	for _, a := range []slog.Attr{slog.String("account", "alice"), slog.String("player", "Hero"), slog.String("room", "hub-1"), slog.Int("generation", 2)} {
		if got := redactAttr(nil, a); !got.Equal(a) {
			t.Errorf("redactAttr(%s) changed a harmless attribute to %v", a.Key, got.Value)
		}
	}
	if got := safeDSN("postgres://aether:hunter2@db:5432/aether"); strings.Contains(got, "hunter2") {
		t.Fatalf("safeDSN kept the password: %s", got)
	}
}
