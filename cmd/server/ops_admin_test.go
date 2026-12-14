//go:build !js

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// Reports are listed with the captured chat lines and resolved through the admin API (audited, an upheld report bans); anti-cheat alerts and kicks are listed and filtered.
func TestAdminReportsResolveAndAlerts(t *testing.T) {
	f := newAdminFixture(t)
	if err := f.hub.AttachReportStore(f.store); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		f.hub.LogChat("Mallory", "world", "", fmt.Sprintf("spam %d", i))
	}
	rep, err := f.hub.SubmitReport("Alice", "Mallory", protocol.ReportCategoryChat, "gold spam")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.SubmitReport("Alice", "Rudolf", protocol.ReportCategoryName, ""); err != nil {
		t.Fatal(err)
	}
	code, out := f.call(http.MethodGet, "/admin/reports?size=1", "")
	list, _ := out["reports"].([]any)
	if code != http.StatusOK || out["total"] != float64(2) || out["open"] != float64(2) || len(list) != 1 {
		t.Fatalf("reports page = %d %v", code, out)
	}
	code, out = f.call(http.MethodGet, "/admin/reports?page=2&size=1", "")
	list, _ = out["reports"].([]any)
	if code != http.StatusOK || len(list) != 1 {
		t.Fatalf("reports page 2 = %d %v", code, out)
	}
	first, _ := list[0].(map[string]any)
	chat, _ := first["chatLog"].([]any)
	if first["target"] != "Mallory" || first["category"] != "chat" || len(chat) != 3 || chat[2].(map[string]any)["text"] != "spam 2" {
		t.Fatalf("listed report = %v", first)
	}

	audit := f.auditTotal()
	for _, bad := range []string{`{"id":0,"action":"uphold"}`, `{"id":1,"action":"ban"}`, `{"id":1,"action":"dismiss","banMinutes":5}`} {
		if code, out := f.call(http.MethodPost, "/admin/reports/resolve", bad); code != http.StatusBadRequest {
			t.Errorf("resolve %s = %d %v", bad, code, out)
		}
	}
	if code, out := f.call(http.MethodPost, "/admin/reports/resolve", `{"id":999,"action":"dismiss"}`); code != http.StatusNotFound {
		t.Fatalf("resolve unknown = %d %v", code, out)
	}
	code, out = f.call(http.MethodPost, "/admin/reports/resolve", fmt.Sprintf(`{"id":%d,"action":"uphold","note":"confirmed","banMinutes":60}`, rep.ID))
	if code != http.StatusOK || out["status"] != progression.ReportUpheld || out["resolvedBy"] != "ops-alice" {
		t.Fatalf("resolve = %d %v", code, out)
	}
	if _, banned := f.hub.IsBanned("Mallory"); !banned {
		t.Fatal("upholding a report must ban its target")
	}
	if code, _ := f.call(http.MethodPost, "/admin/reports/resolve", fmt.Sprintf(`{"id":%d,"action":"dismiss"}`, rep.ID)); code != http.StatusConflict {
		t.Fatalf("second resolution = %d, want 409", code)
	}
	if f.auditTotal() != audit+1 {
		t.Fatalf("audit rows %d -> %d, want one for the resolution", audit, f.auditTotal())
	}
	code, out = f.call(http.MethodGet, "/admin/reports?status=open", "")
	if code != http.StatusOK || out["count"] != float64(1) || out["open"] != float64(1) {
		t.Fatalf("open reports = %d %v", code, out)
	}

	f.hub.SetEscalationPolicy(sim.EscalationPolicy{Strikes: 2, Window: time.Minute, Lockout: time.Minute})
	f.hub.ReportViolation("Cheater", sim.DetectorTeleport, "jumped 80 m")
	f.hub.ReportViolation("Cheater", sim.DetectorSpeed, "ran at 30 m/s")
	code, out = f.call(http.MethodGet, "/admin/alerts", "")
	if code != http.StatusOK || out["count"] != float64(3) || out["kicks"] != float64(1) {
		t.Fatalf("alerts = %d %v", code, out)
	}
	code, out = f.call(http.MethodGet, "/admin/alerts?action=temporary_kick", "")
	alerts, _ := out["alerts"].([]any)
	if code != http.StatusOK || len(alerts) != 1 || alerts[0].(map[string]any)["player"] != "Cheater" || alerts[0].(map[string]any)["lockoutUntil"] == nil {
		t.Fatalf("kick alerts = %d %v", code, out)
	}
	if code, _ := f.call(http.MethodGet, "/admin/alerts?action=nope", ""); code != http.StatusBadRequest {
		t.Fatalf("bad alert filter = %d", code)
	}
	code, out = f.call(http.MethodGet, "/admin/ops", "")
	if code != http.StatusOK || out["cheatKicks"] != float64(1) || out["openReports"] != float64(1) {
		t.Fatalf("ops overview = %d %v", code, out)
	}
}

// The MOTD is read and replaced through the admin API without a restart (audited and persisted), and served to the login screen by GET /auth/motd in the requested locale.
func TestAdminMOTDUpdateAndLoginEndpoint(t *testing.T) {
	f := newAdminFixture(t)
	if err := f.hub.AttachSettingsStore(f.store); err != nil {
		t.Fatal(err)
	}
	login := httptest.NewServer(accountMux(f.svc.Handler(), motdHandler(f.hub, []string{"https://play.example.com"}, 0)))
	t.Cleanup(login.Close)
	getMOTD := func(locale string) motdView {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, login.URL+"/auth/motd?locale="+locale, nil)
		req.Header.Set("Origin", "https://play.example.com")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "https://play.example.com" {
			t.Fatalf("GET /auth/motd = %d (CORS %q)", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
		}
		var v motdView
		if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := getMOTD("en"); v.Text != sim.DefaultMOTD().Text[protocol.LocaleEN] || v.ProtocolVersion != protocol.ProtocolVersion || v.MinClientVersion != protocol.MinProtocolVersion {
		t.Fatalf("default login motd = %+v", v)
	}
	// The account API still answers on the same listener.
	if resp, err := http.Get(login.URL + "/auth/info"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("account API behind the mux: %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}

	for _, bad := range []string{`{"text":{"fr":"x"}}`, `{"text":{}}`, `{"text":{"en":"x"},"updatedBy":"me"}`, `{"text":{"en":"` + strings.Repeat("x", protocol.MaxChatLen+1) + `"}}`} {
		if code, out := f.call(http.MethodPost, "/admin/motd", bad); code != http.StatusBadRequest {
			t.Errorf("POST /admin/motd %s = %d %v", bad[:min(len(bad), 40)], code, out)
		}
	}
	audit := f.auditTotal()
	code, out := f.call(http.MethodPost, "/admin/motd", `{"text":{"zh-CN":"今晚 22 点维护","en":"Maintenance at 22:00"},"notes":{"en":"Frost wing rebalanced"},"version":"3.3.0"}`)
	if code != http.StatusOK || out["updatedBy"] != "ops-alice" {
		t.Fatalf("POST /admin/motd = %d %v", code, out)
	}
	if f.auditTotal() != audit+1 {
		t.Fatal("a MOTD change must be audited")
	}
	code, out = f.call(http.MethodGet, "/admin/motd", "")
	if text, _ := out["text"].(map[string]any); code != http.StatusOK || text["en"] != "Maintenance at 22:00" || out["version"] != "3.3.0" {
		t.Fatalf("GET /admin/motd = %d %v", code, out)
	}
	if v := getMOTD("en"); v.Text != "Maintenance at 22:00" || v.Notes != "Frost wing rebalanced" || v.Version != "3.3.0" {
		t.Fatalf("login motd after update = %+v", v)
	}
	if v := getMOTD("zh-CN"); v.Text != "今晚 22 点维护" || v.Notes != "Frost wing rebalanced" || v.Locale != protocol.LocaleZH {
		t.Fatalf("zh login motd = %+v", v)
	}
	// Persisted: a hub attached to the same store after a restart serves the new message.
	again := sim.NewLiveOpsHub()
	if err := again.AttachSettingsStore(f.store); err != nil {
		t.Fatal(err)
	}
	if again.MOTD().Version != "3.3.0" {
		t.Fatalf("reloaded motd = %+v", again.MOTD())
	}
}

// The ops flags are validated and a -motd-file is applied at startup.
func TestOpsFlagsValidateAndMOTDFile(t *testing.T) {
	for name, rc := range map[string]runConfig{
		"heartbeat too short": {heartbeatTimeout: time.Second},
		"heartbeat too long":  {heartbeatTimeout: time.Minute},
		"kick before flag":    {afkTimeout: 10 * time.Minute, afkKickAfter: 5 * time.Minute},
		"kick before default": {afkKickAfter: time.Minute},
		"negative strikes":    {cheatStrikes: -1},
		"future min version":  {minClientVersion: int(protocol.ProtocolVersion) + 1},
		"tick rate too low":   {serverCfg: server.Config{TickRate: minTickRate - 1}},
		"tick rate too high":  {serverCfg: server.Config{TickRate: maxTickRate + 1}},
	} {
		if err := validateOps(rc); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := validateOps(runConfig{heartbeatTimeout: 10 * time.Second, afkTimeout: 30 * time.Minute, minClientVersion: int(protocol.ProtocolVersion)}); err != nil {
		t.Fatalf("valid ops flags refused: %v", err)
	}
	hub := sim.NewLiveOpsHub()
	if err := configureOps(runConfig{afkTimeout: 10 * time.Minute}, hub, progression.NewMemoryStore()); err != nil {
		t.Fatal(err)
	}
	if p := hub.AFKPolicy(); p.FlagAfter != 10*time.Minute || p.KickAfter != 15*time.Minute {
		t.Fatalf("AFK policy from -afk-timeout = %+v", p)
	}
	path := filepath.Join(t.TempDir(), "motd.json")
	if err := os.WriteFile(path, []byte(`{"text":{"en":"Hello from a file"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := configureOps(runConfig{motdFile: path}, hub, progression.NewMemoryStore()); err != nil {
		t.Fatal(err)
	}
	if text, _ := hub.MOTD().Localized("en"); text != "Hello from a file" {
		t.Fatalf("motd from file = %q", text)
	}
	if err := os.WriteFile(path, []byte(`{"text":{"xx":"bad"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := configureOps(runConfig{motdFile: path}, hub, progression.NewMemoryStore()); err == nil {
		t.Fatal("an invalid -motd-file must stop startup")
	}
}

// blackholeProxy forwards TCP between clients and target until Freeze, after which it keeps every connection open but silently discards all bytes both ways, like a peer whose network vanished without a FIN.
type blackholeProxy struct {
	ln     net.Listener
	frozen atomic.Bool
}

func newBlackholeProxy(t *testing.T, target string) *blackholeProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &blackholeProxy{ln: ln}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			t.Cleanup(func() { _ = c.Close(); _ = up.Close() })
			go p.pipe(up, c)
			go p.pipe(c, up)
		}
	}()
	return p
}

func (p *blackholeProxy) pipe(dst, src net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 && !p.frozen.Load() {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *blackholeProxy) Addr() string { return p.ln.Addr().String() }

// A WebSocket connection whose network silently dies is detected by the heartbeat and its player removed within the heartbeat timeout.
func TestHeartbeatDropsADeadWebSocketWithinTheTimeout(t *testing.T) {
	wsAddr, metricsAddr := freeAddr(t), freeAddr(t)
	const heartbeat = 3 * time.Second
	startRun(t, runConfig{wsAddr: wsAddr, metricsAddr: metricsAddr, heartbeatTimeout: heartbeat, serverCfg: baseServerCfg(progression.NewMemoryStore())}, metricsAddr)
	proxy := newBlackholeProxy(t, wsAddr)
	ghost := dialPlayer(t, proxy.Addr(), "Ghost")
	stepSessions(t, "Ghost seated", 20*time.Second, ghost.HasSnapshot, ghost)
	stepSessions(t, "Ghost counted online", 10*time.Second, func() bool {
		return strings.Contains(scrape(t, metricsAddr), "\naether_players_online 1\n")
	}, ghost)
	// Run past the heartbeat timeout with the link healthy: the heartbeat keeps the connection.
	for end := time.Now().Add(heartbeat + time.Second); time.Now().Before(end); {
		_ = ghost.Step(protocol.Input{})
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(scrape(t, metricsAddr), "\naether_players_online 1\n") {
		t.Fatal("a healthy connection was dropped by the heartbeat")
	}
	proxy.frozen.Store(true)
	frozenAt := time.Now()
	deadline := frozenAt.Add(heartbeat + 3*time.Second)
	for time.Now().Before(deadline) {
		// The client keeps sending into the dead link, as a real one would.
		_ = ghost.Step(protocol.Input{})
		if strings.Contains(scrape(t, metricsAddr), "\naether_players_online 0\n") {
			t.Logf("dead connection dropped %v after the link died (heartbeat %v)", time.Since(frozenAt).Round(10*time.Millisecond), heartbeat)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("dead connection still online %v after the link died (heartbeat %v)", time.Since(frozenAt), heartbeat)
}
