package sim

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// testClock is a settable clock for LiveOpsHub.SetClock.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// opsTestWorld is a hub room with one human and a fresh LiveOpsHub on a test clock.
func opsTestWorld(t *testing.T, name string) (*World, *playerState, *LiveOpsHub, *testClock) {
	t.Helper()
	w, err := NewWorld(5151, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(false)
	hub := NewLiveOpsHub()
	clk := newTestClock()
	hub.SetClock(clk.Now)
	w.SetLiveOpsHub(hub)
	if err := w.AddPlayer(1, name, 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	return w, w.players[1], hub, clk
}

func alertsBy(hub *LiveOpsHub, detector, action string) []CheatAlert {
	var out []CheatAlert
	for _, a := range hub.CheatAlerts() {
		if a.Detector == detector && a.Action == action {
			out = append(out, a)
		}
	}
	return out
}

// Strikes reach the policy's limit inside the window: the character is locked out (a ban the server turns into a kick), an alert is listed, and old strikes outside the window do not count.
func TestEscalationKicksAfterRepeatedStrikesInsideTheWindow(t *testing.T) {
	hub := NewLiveOpsHub()
	clk := newTestClock()
	hub.SetClock(clk.Now)
	hub.SetEscalationPolicy(EscalationPolicy{Strikes: 3, Window: time.Minute, Lockout: 10 * time.Minute})
	var kicked []string
	hub.OnSanction(func(target string, kind uint8, reason string) {
		if kind == 0 && IsCheatLockout(reason) {
			kicked = append(kicked, target)
		}
	})

	// Two strikes, then the window passes: they expire.
	hub.ReportViolation("Speedy", DetectorSpeed, "a")
	hub.ReportViolation("Speedy", DetectorSpeed, "b")
	clk.Advance(61 * time.Second)
	if hub.ReportViolation("Speedy", DetectorSpeed, "c") {
		t.Fatal("strikes older than the window must not count")
	}
	if _, banned := hub.IsBanned("Speedy"); banned {
		t.Fatal("banned below the strike limit")
	}
	hub.ReportViolation("Speedy", DetectorTeleport, "d")
	if !hub.ReportViolation("Speedy", DetectorCommandFlood, "e") {
		t.Fatal("the third strike inside the window must escalate")
	}
	reason, banned := hub.IsBanned("speedy")
	if !banned || !IsCheatLockout(reason) {
		t.Fatalf("escalation must lock the character out, got %q %v", reason, banned)
	}
	if len(kicked) != 1 || kicked[0] != "Speedy" {
		t.Fatalf("sanction listeners (the server's kick) saw %v", kicked)
	}
	kicks := alertsBy(hub, DetectorCommandFlood, CheatActionKick)
	if len(kicks) != 1 || kicks[0].Strikes != 3 || !kicks[0].LockoutUntil.Equal(clk.Now().Add(10*time.Minute)) {
		t.Fatalf("kick alert = %+v", kicks)
	}
	if hub.CheatKicks() != 1 || len(alertsBy(hub, DetectorSpeed, CheatActionStrike)) != 3 {
		t.Fatalf("kicks %d, alerts %+v", hub.CheatKicks(), hub.CheatAlerts())
	}
	// The lockout is temporary.
	clk.Advance(10*time.Minute + time.Second)
	if _, banned := hub.IsBanned("Speedy"); banned {
		t.Fatal("the escalation lockout must expire")
	}
	// Strikes reset after a kick.
	if hub.ReportViolation("Speedy", DetectorSpeed, "f") {
		t.Fatal("a fresh strike after the kick escalated again")
	}
}

// The overspeed detector reports a speed strike; a step far past the legal one reports a teleport; each detector reports at most one strike per second however often it fires.
func TestSpeedAndTeleportDetectorsReportStrikes(t *testing.T) {
	w, p, hub, _ := opsTestWorld(t, "Runner")
	dt := float32(1.0 / float64(w.tickRate))
	limit := w.maxHorizontalSpeed(p) * dt

	move := func(factor float32) {
		p.x, p.z = 50+limit*factor, 50
		if !w.enforceSpeedLimit(p, 50, 50, dt) {
			t.Fatalf("a %.1fx step was not clamped", factor)
		}
	}
	move(1.5)
	move(1.5) // same tick: throttled
	if n := len(alertsBy(hub, DetectorSpeed, CheatActionStrike)); n != 1 {
		t.Fatalf("speed strikes = %d, want 1 (one per detector per second)", n)
	}
	if p.ac.flags&protocol.AntiCheatFlagTeleport != 0 {
		t.Fatal("a 1.5x step is overspeed, not a teleport")
	}
	move(40)
	if n := len(alertsBy(hub, DetectorTeleport, CheatActionStrike)); n != 1 {
		t.Fatalf("teleport strikes = %d, want 1", n)
	}
	if p.ac.flags&protocol.AntiCheatFlagTeleport == 0 || p.ac.flags&protocol.AntiCheatFlagSpeed == 0 {
		t.Fatalf("teleport flags = %08b", p.ac.flags)
	}
	stepSeconds(w, 1)
	move(1.5)
	if n := len(alertsBy(hub, DetectorSpeed, CheatActionStrike)); n != 2 {
		t.Fatalf("speed strikes a second later = %d, want 2", n)
	}
}

// Invalid input vectors injected every second escalate to a temporary kick under the policy.
func TestInvalidInputDetectorEscalatesToTemporaryKick(t *testing.T) {
	w, _, hub, _ := opsTestWorld(t, "Injector")
	hub.SetEscalationPolicy(EscalationPolicy{Strikes: 3, Window: time.Minute, Lockout: 5 * time.Minute})
	for sec := range 3 {
		w.ApplyInput(1, protocol.Input{MoveX: float32(math.NaN()), MoveZ: 0})
		if sec < 2 {
			stepSeconds(w, 1)
		}
	}
	if n := len(alertsBy(hub, DetectorInvalidInput, CheatActionStrike)); n != 3 {
		t.Fatalf("invalid-input strikes = %d, want 3", n)
	}
	if len(alertsBy(hub, DetectorInvalidInput, CheatActionKick)) != 1 {
		t.Fatalf("no escalation alert: %+v", hub.CheatAlerts())
	}
	if reason, banned := hub.IsBanned("Injector"); !banned || !IsCheatLockout(reason) {
		t.Fatalf("not locked out: %q", reason)
	}
}

// A flood of identical commands trips the in-room flood detector, which reports a command-flood strike.
func TestCommandFloodDetectorReportsStrike(t *testing.T) {
	w, p, hub, _ := opsTestWorld(t, "Spammer")
	for range 65 {
		w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdFriendAction, Arg: 254})
	}
	if p.ac.flags&protocol.AntiCheatFlagFlood == 0 {
		t.Fatal("flood not flagged")
	}
	if n := len(alertsBy(hub, DetectorCommandFlood, CheatActionStrike)); n != 1 {
		t.Fatalf("command-flood strikes = %d, want 1", n)
	}
}

// An idle player is flagged AFK and leaves every group finder, gets back to normal on input, and once idle past KickAfter is saved and returned for disconnection.
func TestAFKFlagRemovesFromFindersThenKickSaves(t *testing.T) {
	w, p, hub, _ := opsTestWorld(t, "Sleeper")
	store := progression.NewMemoryStore()
	w.SetStore(store)
	hub.SetAFKPolicy(AFKPolicy{FlagAfter: 2 * time.Second, KickAfter: 4 * time.Second})
	soc := w.social()
	if _, err := soc.LFGEnqueue(w, p.name, 0, 0, 20, false, false, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := soc.RoleQueueJoin(p.name, 0, 20, protocol.QueueRoleDPS, 0, 0); err != nil {
		t.Fatal(err)
	}
	inLFG := func() bool {
		soc.mu.Lock()
		defer soc.mu.Unlock()
		for _, e := range soc.lfg {
			if e.name == p.name {
				return true
			}
		}
		return false
	}
	if !inLFG() {
		t.Fatal("setup: not queued")
	}
	run := func(sec int) []netplay.PeerID {
		var kicked []netplay.PeerID
		for range sec * w.tickRate {
			w.Step()
			kicked = append(kicked, w.StepAFK()...)
		}
		return kicked
	}
	if k := run(1); len(k) != 0 || w.IsAFK(1) {
		t.Fatal("flagged before FlagAfter")
	}
	if k := run(2); len(k) != 0 || !w.IsAFK(1) {
		t.Fatalf("not flagged after FlagAfter (kicked %v)", k)
	}
	if inLFG() {
		t.Fatal("AFK player still in the dungeon finder")
	}
	if _, queued := soc.RoleQueueStatus(p.name); queued {
		t.Fatal("AFK player still in the role queue")
	}
	// Input clears the flag.
	w.ApplyInput(1, protocol.Input{MoveX: 1})
	run(1)
	if w.IsAFK(1) {
		t.Fatal("input did not clear the AFK flag")
	}
	// Idle again past KickAfter: saved, then returned for disconnection.
	w.ApplyInput(1, protocol.Input{})
	p.profile.Gold = 4321
	var kicked []netplay.PeerID
	for range 6 * w.tickRate {
		w.Step()
		if k := w.StepAFK(); len(k) > 0 {
			kicked = k
			break
		}
	}
	if len(kicked) != 1 || kicked[0] != 1 {
		t.Fatalf("kick list = %v", kicked)
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatal(err)
	}
	snap, ok, err := store.Load("Sleeper")
	if err != nil || !ok || snap.Gold != 4321 {
		t.Fatalf("AFK kick did not save first: ok=%v err=%v gold=%d", ok, err, snap.Gold)
	}
}

// AFK players earn no World Boss credit even with enough contribution.
func TestAFKPlayersGetNoWorldBossCredit(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 2)
	boss := wildMobByCamp(t, w, "worldboss-frost")
	need := worldBossCreditThreshold(boss)
	for _, p := range ps {
		boss.contrib[p.peerID] = need * 2
	}
	ps[1].ac.afk = true
	got := w.worldBossRecipients(boss)
	if len(got) != 1 || got[0] != ps[0] {
		t.Fatalf("recipients = %v, want only the active player", got)
	}
}

// An AFK member of a winning PvP team gets no honor; an active winner does.
func TestAFKPlayersGetNoPvPCredit(t *testing.T) {
	w, err := NewWorld(722, DefaultTickRate)
	if err != nil {
		t.Fatal(err)
	}
	w.SetStartInHub(true)
	for i, n := range []string{"Idle", "Active", "FoeA", "FoeB"} {
		if err := w.AddPlayer(netplay.PeerID(i+1), n, uint8(i%3)); err != nil {
			t.Fatal(err)
		}
	}
	idle, active := w.players[1], w.players[2]
	idle.ac.afk = true
	h0, h1 := idle.profile.Economy.Honor, active.profile.Economy.Honor
	f := w.startPvPFight(progression.PvPBattleground, 0, [2][]*playerState{{idle, active}, {w.players[3], w.players[4]}})
	w.finishPvPFight(f, 0)
	if idle.profile.Economy.Honor != h0 {
		t.Fatalf("AFK winner earned honor %d -> %d", h0, idle.profile.Economy.Honor)
	}
	if active.profile.Economy.Honor <= h1 {
		t.Fatalf("active winner earned no honor (%d -> %d)", h1, active.profile.Economy.Honor)
	}
}

// memReportStore is an in-memory ReportStore and SettingsStore.
type memReportStore struct {
	mu       sync.Mutex
	reports  map[uint32]progression.ReportRecord
	settings map[string][]byte
}

func newMemReportStore() *memReportStore {
	return &memReportStore{reports: map[uint32]progression.ReportRecord{}, settings: map[string][]byte{}}
}

func (m *memReportStore) SaveReport(r progression.ReportRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reports[r.ID] = r
	return nil
}

func (m *memReportStore) ListReports(status string, offset, limit int) ([]progression.ReportRecord, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []progression.ReportRecord
	for id := uint32(len(m.reports) + 1000); id > 0; id-- {
		if r, ok := m.reports[id]; ok && (status == "" || r.Status == status) {
			all = append(all, r)
		}
	}
	if offset >= len(all) {
		return nil, len(all), nil
	}
	return all[offset:min(len(all), offset+limit)], len(all), nil
}

func (m *memReportStore) LoadReport(id uint32) (progression.ReportRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.reports[id]
	return r, ok, nil
}

func (m *memReportStore) LoadSetting(name string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.settings[name]
	return v, ok, nil
}

func (m *memReportStore) SaveSetting(name string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[name] = append([]byte(nil), value...)
	return nil
}

// A report captures the target's last 20 logged chat lines (oldest first), is persisted, survives a hub restart, and reporters are limited to 5 reports per hour, also across the restart.
func TestReportCapturesChatPersistsAndIsRateLimited(t *testing.T) {
	hub := NewLiveOpsHub()
	clk := newTestClock()
	hub.SetClock(clk.Now)
	store := newMemReportStore()
	if err := hub.AttachReportStore(store); err != nil {
		t.Fatal(err)
	}
	if hub.OpenReports() != 0 {
		t.Fatal("attaching an empty store must replace the offline sample report")
	}
	for i := range 25 {
		hub.LogChat("Mallory", "world", "", fmt.Sprintf("line %d", i))
		clk.Advance(time.Second)
	}
	hub.LogChat("Bystander", "world", "", "unrelated")

	if _, err := hub.SubmitReport("Alice", "alice", protocol.ReportCategoryChat, ""); !errors.Is(err, ErrReportSelf) {
		t.Fatalf("self report: %v", err)
	}
	if _, err := hub.SubmitReport("Alice", "Mallory", 9, ""); !errors.Is(err, ErrReportCategory) {
		t.Fatalf("bad category: %v", err)
	}
	rec, err := hub.SubmitReport("Alice", "Mallory", protocol.ReportCategoryChat, "  gold seller  ")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.ChatLog) != ChatLogLines || rec.ChatLog[0].Text != "line 5" || rec.ChatLog[19].Text != "line 24" || rec.Note != "gold seller" || rec.Category != "chat" {
		t.Fatalf("captured report = %+v", rec)
	}
	// Later chat does not change the captured evidence.
	hub.LogChat("Mallory", "world", "", "after the report")
	for i := range 4 {
		if _, err := hub.SubmitReport("Alice", fmt.Sprintf("Other%d", i), protocol.ReportCategoryName, ""); err != nil {
			t.Fatalf("report %d: %v", i+2, err)
		}
	}
	if _, err := hub.SubmitReport("Alice", "Mallory", protocol.ReportCategoryCheating, ""); !errors.Is(err, ErrReportRateLimited) {
		t.Fatalf("sixth report in an hour: %v", err)
	}
	if _, err := hub.SubmitReport("Bob", "Mallory", protocol.ReportCategoryCheating, ""); err != nil {
		t.Fatalf("the limit is per reporter: %v", err)
	}
	list, total, err := hub.ListReports("", 0, 10)
	if err != nil || total != 6 || len(list) != 6 {
		t.Fatalf("ListReports = %d/%d %v", len(list), total, err)
	}
	stored := list[len(list)-1]
	if stored.ID != rec.ID || len(stored.ChatLog) != ChatLogLines || stored.ChatLog[19].Text != "line 24" {
		t.Fatalf("persisted report = %+v", stored)
	}

	// Restart: a new hub on the same store sees the reports and keeps Alice's hourly budget spent.
	hub2 := NewLiveOpsHub()
	hub2.SetClock(clk.Now)
	if err := hub2.AttachReportStore(store); err != nil {
		t.Fatal(err)
	}
	if hub2.OpenReports() != 6 {
		t.Fatalf("reloaded open reports = %d", hub2.OpenReports())
	}
	if _, err := hub2.SubmitReport("Alice", "Mallory", protocol.ReportCategoryChat, ""); !errors.Is(err, ErrReportRateLimited) {
		t.Fatalf("rate limit after restart: %v", err)
	}
	clk.Advance(time.Hour)
	next, err := hub2.SubmitReport("Alice", "Mallory", protocol.ReportCategoryChat, "")
	if err != nil {
		t.Fatalf("an hour later: %v", err)
	}
	if next.ID != 7 {
		t.Fatalf("report IDs must continue after a restart, got %d", next.ID)
	}

	// Resolving: upheld bans the target, a second resolution is refused.
	got, err := hub2.ResolveReport(rec.ID, true, "gm-ann", "confirmed", time.Hour)
	if err != nil || got.Status != progression.ReportUpheld || got.ResolvedBy != "gm-ann" {
		t.Fatalf("resolve = %+v %v", got, err)
	}
	if _, banned := hub2.IsBanned("Mallory"); !banned {
		t.Fatal("upheld report must ban the target")
	}
	if _, err := hub2.ResolveReport(rec.ID, false, "gm", "", 0); !errors.Is(err, ErrReportResolved) {
		t.Fatalf("second resolution: %v", err)
	}
	if err := hub2.FlushSanctions(); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	persisted := store.reports[rec.ID]
	store.mu.Unlock()
	if persisted.Status != progression.ReportUpheld || persisted.Resolution != "confirmed" {
		t.Fatalf("resolution not persisted: %+v", persisted)
	}
}

// brokenSanctionStore loads no sanctions and fails every sanction write.
type brokenSanctionStore struct{ progression.MemoryStore }

func (*brokenSanctionStore) SaveSanction(progression.Sanction) error { return errors.New("disk full") }

// TestReportListFilterAndResolveBeyondMemory filters reports by status before paging, resolves a stored report older than the in-memory queue, and surfaces a failed ban write of an upheld report.
func TestReportListFilterAndResolveBeyondMemory(t *testing.T) {
	store := newMemReportStore()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	const n = MaxReportsInMemory + 5
	for id := uint32(1); id <= n; id++ {
		status := progression.ReportOpen
		if id > n-3 {
			status = progression.ReportUpheld
		}
		_ = store.SaveReport(progression.ReportRecord{ID: id, CreatedAt: at, Reporter: fmt.Sprintf("R%d", id), Target: "Mallory", Category: "chat", Status: status, ChatLog: []progression.ReportChatLine{}})
	}
	hub := NewLiveOpsHub()
	if err := hub.AttachReportStore(store); err != nil {
		t.Fatal(err)
	}
	open, total, err := hub.ListReports(progression.ReportOpen, 0, 2)
	if err != nil || total != n-3 || len(open) != 2 || open[0].ID != n-3 || open[1].ID != n-4 {
		t.Fatalf("open page = %d %+v %v; the newest upheld reports must not empty it", total, open, err)
	}
	// Report 1 is past the newest MaxReportsInMemory but still in the store.
	got, err := hub.ResolveReport(1, false, "gm", "old", 0)
	if err != nil || got.Status != progression.ReportDismissed || got.Resolution != "old" {
		t.Fatalf("resolving a stored report = %+v %v", got, err)
	}
	if err := hub.FlushSanctions(); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := store.LoadReport(1); r.Status != progression.ReportDismissed {
		t.Fatalf("stored report 1 = %+v", r)
	}
	if _, err := hub.ResolveReport(1, true, "gm", "", 0); !errors.Is(err, ErrReportResolved) {
		t.Fatalf("resolving it again: %v", err)
	}
	if _, err := hub.ResolveReport(n+50, true, "gm", "", 0); !errors.Is(err, ErrReportNotFound) {
		t.Fatalf("an unknown report: %v", err)
	}
	// A ban that cannot be saved is reported, not hidden.
	if err := hub.AttachSanctionStore(&brokenSanctionStore{}); err != nil {
		t.Fatal(err)
	}
	got, err = hub.ResolveReport(2, true, "gm", "", time.Hour)
	if !errors.Is(err, ErrReportBanNotSaved) || got.Status != progression.ReportUpheld {
		t.Fatalf("upheld with a failing sanction store = %+v %v", got, err)
	}
	if _, banned := hub.IsBanned("Mallory"); !banned {
		t.Fatal("the ban still applies in memory while its write is retried")
	}
}

// Players file reports through the social command (the context menu) and the /report chat command; guild chat is captured as evidence.
func TestPlayersReportThroughCommandAndChat(t *testing.T) {
	w, _, hub, _ := opsTestWorld(t, "Reporter")
	if err := w.AddPlayer(2, "Offender", 1); err != nil {
		t.Fatal(err)
	}
	hub.ResetReports() // drop the offline sample report
	hub.LogChat("Offender", "world", "", "rude words")
	w.ApplyCommand(1, protocol.SocialCommand(protocol.CmdFriendAction, protocol.SocialCmd{Op: protocol.SocialOpReport, A: uint32(protocol.ReportCategoryChat), Name: "Offender", Text: "insults"}))
	list, _, err := hub.ListReports("", 0, 5)
	if err != nil || len(list) != 1 {
		t.Fatalf("reports = %+v %v", list, err)
	}
	r := list[0]
	if r.Reporter != "Reporter" || r.Target != "Offender" || r.Category != "chat" || r.Note != "insults" || len(r.ChatLog) != 1 || r.ChatLog[0].Text != "rude words" {
		t.Fatalf("report = %+v", r)
	}
	out, _ := w.HandleChat(1, protocol.ChatMessage{Text: "/report Offender name offensive name"})
	if !strings.Contains(out.Text, "Offender") {
		t.Fatalf("/report reply = %+v", out)
	}
	list, _, _ = hub.ListReports("", 0, 5)
	if len(list) != 2 || list[0].Category != "name" || list[0].Note != "offensive name" {
		t.Fatalf("after /report: %+v", list)
	}
}

// The MOTD validates its locales, falls back between them, persists through the settings store and is reloaded by a new hub.
func TestMOTDValidatesLocalizesAndPersists(t *testing.T) {
	if _, err := ParseMOTD([]byte(`{"text":{"fr":"salut"}}`)); err == nil {
		t.Fatal("unknown locale accepted")
	}
	if _, err := ParseMOTD([]byte(`{"text":{}}`)); err == nil {
		t.Fatal("empty message accepted")
	}
	if _, err := ParseMOTD([]byte(`{"text":{"en":"x"},"extra":1}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	m, err := ParseMOTD([]byte(`{"text":{"zh-CN":"维护公告","en":"Maintenance tonight"},"notes":{"en":"New dungeon"},"version":"3.2.0"}`))
	if err != nil {
		t.Fatal(err)
	}
	zh := m.ChatLines("zh-CN")
	if len(zh) != 2 || zh[0].Text != "维护公告" || zh[1].Text != "版本说明 3.2.0：New dungeon" || !zh[0].System {
		t.Fatalf("zh lines = %+v", zh)
	}
	en := m.ChatLines("en-US")
	if len(en) != 2 || en[0].Text != "Maintenance tonight" || en[1].Text != "Release notes 3.2.0：New dungeon" {
		t.Fatalf("en lines = %+v", en)
	}

	store := newMemReportStore()
	hub := NewLiveOpsHub()
	if err := hub.AttachSettingsStore(store); err != nil {
		t.Fatal(err)
	}
	if got, _ := hub.MOTD().Localized("en"); got != DefaultMOTD().Text[protocol.LocaleEN] {
		t.Fatalf("default motd = %q", got)
	}
	if _, err := hub.SetMOTD(m, "ops"); err != nil {
		t.Fatal(err)
	}
	hub2 := NewLiveOpsHub()
	if err := hub2.AttachSettingsStore(store); err != nil {
		t.Fatal(err)
	}
	got := hub2.MOTD()
	if got.Text[protocol.LocaleEN] != "Maintenance tonight" || got.Version != "3.2.0" || got.UpdatedBy != "ops" || got.UpdatedAt.IsZero() {
		t.Fatalf("reloaded motd = %+v", got)
	}
}
