//go:build !js

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// adminHTTPActor is adminHTTP with the operator named in the X-Admin-Actor header.
func adminHTTPActor(t *testing.T, base, token, actorName, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Admin-Actor", actorName)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s: answer is not a JSON object (%d): %v", method, path, resp.StatusCode, err)
	}
	return resp.StatusCode, out
}

// onlineRoom returns the room /admin/players lists name in, and whether it lists name at all.
func onlineRoom(t *testing.T, base, token, name string) (string, bool) {
	t.Helper()
	code, out := adminHTTP(t, base, token, http.MethodGet, "/admin/players", "")
	if code != http.StatusOK {
		t.Fatalf("GET /admin/players = %d %v", code, out)
	}
	list, _ := out["players"].([]any)
	if int(out["count"].(float64)) != len(list) {
		t.Fatalf("GET /admin/players count %v does not match its %d players", out["count"], len(list))
	}
	for _, raw := range list {
		p, _ := raw.(map[string]any)
		if p["name"] == name {
			room, _ := p["room"].(string)
			return room, true
		}
	}
	return "", false
}

// auditRows lists the admin audit log through GET /admin/audit.
func auditRows(t *testing.T, base, token string) []progression.AuditEntry {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+"/admin/audit?page=1&size=50", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /admin/audit: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Total   int                      `json:"total"`
		Entries []progression.AuditEntry `json:"entries"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /admin/audit = %d, %v", resp.StatusCode, err)
	}
	if out.Total != len(out.Entries) {
		t.Fatalf("GET /admin/audit total %d but %d entries on one page", out.Total, len(out.Entries))
	}
	return out.Entries
}

// An operator kicks a player who logged in through the account service and is connected over a real WebSocket: /admin/players lists the player with their room, POST /admin/kick drops the connection with the kick close code, the player leaves /admin/players, and the persisted audit log gains exactly one kick row (actor, target, parameters, timestamp) while the read endpoints and refused requests add none.
func TestRunAdminKickDropsAConnectedPlayerAndAuditsIt(t *testing.T) {
	store, err := progression.OpenSQLiteStore(filepath.Join(t.TempDir(), "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const (
		token  = "kick-admin-token"
		secret = "kick-auth-secret"
		hero   = "Wayfarer"
	)
	wsAddr, authAddr, metricsAddr := freeAddr(t), freeAddr(t), freeAddr(t)
	startRun(t, runConfig{
		wsAddr: wsAddr, authAddr: authAddr, metricsAddr: metricsAddr,
		adminToken: token, authSecret: secret,
		serverCfg: baseServerCfg(store),
	}, authAddr)
	base := "http://" + metricsAddr

	ctx := context.Background()
	api := auth.NewClient("http://" + authAddr)
	login, err := api.Register(ctx, "kick-target", "kick-target-pass1")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ch, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: hero, Class: 1})
	if err != nil {
		t.Fatalf("CreateCharacter: %v", err)
	}
	tr, err := netplay.DialWebSocket("ws://"+wsAddr, nil)
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	sess := client.NewSession(tr, 1, client.Options{Name: hero, Class: 1, AuthToken: ch.JoinToken})
	defer sess.Close()

	// Seated and listed online with a room.
	var room string
	stepSessions(t, "the player listed online by /admin/players", 20*time.Second, func() bool {
		if rej, ok := sess.JoinRejected(); ok {
			t.Fatalf("join rejected: %+v", rej)
		}
		if _, ok := sess.Welcome(); !ok {
			return false
		}
		r, ok := onlineRoom(t, base, token, hero)
		room = r
		return ok
	}, sess)
	if room == "" {
		t.Fatalf("/admin/players lists %s without a room", hero)
	}

	// Read endpoints and refused requests write no audit rows.
	if code, out := adminHTTP(t, base, token, http.MethodGet, "/admin/character?name="+hero, ""); code != http.StatusOK || out["online"] != true {
		t.Fatalf("GET /admin/character = %d %v", code, out)
	}
	for _, path := range []string{"/admin/ops", "/admin/stats", "/admin/reports", "/admin/players"} {
		if code, out := adminHTTP(t, base, token, http.MethodGet, path, ""); code != http.StatusOK {
			t.Fatalf("GET %s = %d %v", path, code, out)
		}
	}
	if code, out := adminHTTP(t, base, "", http.MethodPost, "/admin/kick", `{"name":"`+hero+`"}`); code != http.StatusUnauthorized || out["error"] == nil {
		t.Fatalf("kick without the admin token = %d %v, want a JSON 401", code, out)
	}
	if code, out := adminHTTP(t, base, token+"-wrong", http.MethodPost, "/admin/kick", `{"name":"`+hero+`"}`); code != http.StatusUnauthorized || out["error"] == nil {
		t.Fatalf("kick with a wrong admin token = %d %v, want a JSON 401", code, out)
	}
	if code, out := adminHTTP(t, base, token, http.MethodPost, "/admin/kick", `{"name":""}`); code != http.StatusBadRequest || out["error"] == nil {
		t.Fatalf("kick without a name = %d %v, want a JSON 400", code, out)
	}
	if code, out := adminHTTP(t, base, token, http.MethodPost, "/admin/kick", `{"name":"`+hero+`","extra":1}`); code != http.StatusBadRequest || out["error"] == nil {
		t.Fatalf("kick with an unknown field = %d %v, want a JSON 400", code, out)
	}
	if rows := auditRows(t, base, token); len(rows) != 0 {
		t.Fatalf("read endpoints and refused requests wrote audit rows: %+v", rows)
	}
	if _, ok := onlineRoom(t, base, token, hero); !ok {
		t.Fatal("refused kicks must leave the player online")
	}

	// The kick.
	before := time.Now().Add(-time.Second)
	code, out := adminHTTPActor(t, base, token, "ops-oncall", http.MethodPost, "/admin/kick", `{"name":"`+hero+`","reason":"spamming trade chat"}`)
	if code != http.StatusOK || out["name"] != hero || out["kicked"] != float64(1) {
		t.Fatalf("POST /admin/kick = %d %v", code, out)
	}

	// The connection drops with the kick close code; the server also told the client why. The client only reads while it waits: the server closes the socket right after its close frame, and input it had not read yet makes Windows reset the connection and drop that frame (https://github.com/nsgo-dev/nsgo-game/issues/3939).
	deadline := time.Now().Add(10 * time.Second)
	for tr.State() == netplay.ConnOpen {
		if time.Now().After(deadline) {
			t.Fatal("the kicked player's WebSocket stayed open")
		}
		sess.Poll()
		time.Sleep(5 * time.Millisecond)
	}
	if err := sess.Step(protocol.Input{}); err == nil {
		t.Fatal("the kicked player can still send inputs")
	}
	if err := tr.Err(); !errors.Is(err, netplay.ErrKicked) {
		t.Fatalf("the kicked connection ended with %v, want netplay.ErrKicked", err)
	}
	if rej, ok := sess.JoinRejected(); ok && rej.Code != protocol.JoinRejectKicked {
		t.Fatalf("the kick notice carried reject code %d, want JoinRejectKicked", rej.Code)
	}

	// Gone from the online list.
	gone := time.Now().Add(10 * time.Second)
	for {
		if _, ok := onlineRoom(t, base, token, hero); !ok {
			break
		}
		if time.Now().After(gone) {
			t.Fatal("/admin/players still lists the kicked player")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Exactly one kick row, also in the database itself.
	rows := auditRows(t, base, token)
	if len(rows) != 1 {
		t.Fatalf("one kick wrote %d audit rows, want 1: %+v", len(rows), rows)
	}
	row := rows[0]
	if row.Action != "kick" || row.Target != hero || row.Actor != "ops-oncall" || row.CreatedAt.Before(before) || row.CreatedAt.After(time.Now().Add(time.Second)) || row.ID == 0 {
		t.Fatalf("kick audit row = %+v", row)
	}
	var params map[string]any
	if err := json.Unmarshal(row.Params, &params); err != nil || params["name"] != hero || params["reason"] != "spamming trade chat" || params["sessions"] != float64(1) {
		t.Fatalf("kick audit params = %s (%v)", row.Params, err)
	}
	stored, total, err := store.ListAudit(0, 10)
	if err != nil || total != 1 || len(stored) != 1 || stored[0].Action != "kick" || stored[0].Target != hero {
		t.Fatalf("persisted audit = %+v total %d, %v", stored, total, err)
	}

	// Kicking a player who is no longer online is a JSON 404 and audits nothing; the audit log cannot be deleted through the API.
	if code, out := adminHTTP(t, base, token, http.MethodPost, "/admin/kick", `{"name":"`+hero+`"}`); code != http.StatusNotFound || out["error"] == nil {
		t.Fatalf("kicking an offline player = %d %v, want a JSON 404", code, out)
	}
	if code, out := adminHTTP(t, base, token, http.MethodDelete, "/admin/audit", ""); code != http.StatusMethodNotAllowed || out["error"] == nil {
		t.Fatalf("DELETE /admin/audit = %d %v, want a JSON 405", code, out)
	}
	if rows := auditRows(t, base, token); len(rows) != 1 {
		t.Fatalf("after a refused kick and delete the audit log has %d rows, want 1", len(rows))
	}
}
