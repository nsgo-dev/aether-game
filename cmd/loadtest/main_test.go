//go:build !js

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestMultiRoomConcurrentWebSocketLoadtest(t *testing.T) {
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()

	srv := server.New(ws, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		FillBots:     false,
		Store:        progression.NewMemoryStore(),
		HostStep:     2 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-srvDone
	}()

	rep, err := runLoadtest(ctx, loadConfig{
		wsURL:    fmt.Sprintf("ws://%s", ws.Addr()),
		clients:  9,
		rooms:    3,
		duration: 3000 * time.Millisecond,
		rate:     sim.DefaultTickRate,
	})
	if err != nil {
		t.Fatalf("runLoadtest: %v", err)
	}
	if rep.Errors != 0 {
		t.Fatalf("expected 0 errors, got %d", rep.Errors)
	}
	if rep.ClientsConnected != 9 {
		t.Fatalf("connected = %d, want 9", rep.ClientsConnected)
	}
	if rep.TotalProfiles != 9 {
		t.Fatalf("profiles received = %d, want 9", rep.TotalProfiles)
	}
	if rep.MinClientSnaps < 10 {
		t.Fatalf("min snapshots per client = %d, want >= 10 (total=%d avgMs=%.1f)",
			rep.MinClientSnaps, rep.TotalSnapshots, rep.AvgSnapshotMs)
	}
	if rep.SnapshotBytes <= 0 || rep.BytesPerPeer <= 0 || rep.AvgSnapshotBytes <= 0 {
		t.Fatalf("snapshot size stats = %d bytes, %.0f per peer, %.0f per snapshot; want them measured", rep.SnapshotBytes, rep.BytesPerPeer, rep.AvgSnapshotBytes)
	}
}

// The capacity gate run by CI: 50 bots that each register an account, create a character and join with its join token, run for 20 s against an in-process server and account service, 70% in the open-world hub and 30% fighting in their own dungeon instances. The run must keep the room tick p99 within 20 ms and the snapshot latency p99 within 250 ms with no unexpected disconnect, a healthy save queue and snapshots flowing (mostly delta-compressed) to every bot.
func TestLoadtestCapacity50BotsMixedRooms(t *testing.T) {
	if testing.Short() {
		t.Skip("20 s capacity run skipped in -short mode")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	limits := defaultLimits
	if raceEnabled() {
		// The race detector slows the fan-out tail most (measured 1.2 ms p99 without it, 38 ms with it on the same host), so the -race CI run only catches gross regressions; the 20 ms tick and 250 ms snapshot latency targets are checked by the non-race run documented in docs/loadtest.md.
		limits.maxTickP99 *= raceTickSlowdown
		// The end-to-end snapshot latency also carries the instrumented clients' own scheduling delay, which on a busy host running every package's -race tests at once measured 1 to 2.7 s at p99; it is reported here but only enforced without -race.
		limits.maxSnapshotP99 = 0
	}
	poll := time.Duration(0)
	if raceEnabled() {
		// Under -race, with every package's tests sharing the CI host, polling 50 connections every 5 ms starves the server under test; poll at the input rate instead (snapshot timing then has the input interval's resolution).
		poll = time.Second / sim.DefaultTickRate
	}
	cfg := loadConfig{
		clients:      50,
		duration:     20 * time.Second,
		rate:         sim.DefaultTickRate,
		hub:          true,
		dungeonShare: 0.3,
		limits:       limits,
		// bcrypt.MinCost: account creation happens before the measured window, and the production cost would only slow the -race run down.
		bcryptCost: 4,
		poll:       poll,
	}
	rep, err := runLocal(ctx, cfg)
	if err != nil {
		t.Fatalf("runLocal: %v", err)
	}
	t.Logf("connected=%d authenticated=%d snapshots=%d deltas=%d latency p50/p95/p99/max=%v/%v/%v/%v gaps p50/p95/p99=%v/%v/%v tick p50/p95/p99/max=%v/%v/%v/%v fanout p99=%v rooms=%+v instance bots=%d save peak=%d disconnects=%d",
		rep.ClientsConnected, rep.AuthenticatedBots, rep.TotalSnapshots, rep.DeltaSnapshots, rep.SnapshotLatency.P50, rep.SnapshotLatency.P95, rep.SnapshotLatency.P99, rep.SnapshotLatency.Max, rep.SnapshotGaps.P50, rep.SnapshotGaps.P95, rep.SnapshotGaps.P99, rep.Tick.P50, rep.Tick.P95, rep.Tick.P99, rep.Tick.Max, rep.Fanout.P99, rep.Rooms, rep.InstanceBots, rep.SavePeak, rep.Disconnects)
	for _, b := range rep.Breaches {
		t.Errorf("capacity breach: %s", b)
	}
	if rep.Errors != 0 || rep.ClientsConnected != cfg.clients {
		t.Fatalf("errors=%d connected=%d, want 0 and %d", rep.Errors, rep.ClientsConnected, cfg.clients)
	}
	if rep.AuthenticatedBots != cfg.clients {
		t.Fatalf("%d of %d bots logged in through the account API", rep.AuthenticatedBots, cfg.clients)
	}
	if rep.TickSource != "in-process" || rep.Tick.Count == 0 || rep.SnapshotGaps.Count == 0 || rep.SnapshotLatency.Count == 0 {
		t.Fatalf("window not measured: tick source %q, %d ticks, %d snapshot gaps, %d latency samples", rep.TickSource, rep.Tick.Count, rep.SnapshotGaps.Count, rep.SnapshotLatency.Count)
	}
	// Hub bots walking their circles can also step into the Spire Portal and start a run of their own, so 15 is a floor.
	if rep.Rooms.Instance < 15 || rep.Rooms.Hub < 1 || rep.InstanceBots < 15 || rep.InstanceBots >= cfg.clients {
		t.Fatalf("room mix: %+v with %d bots in instances, want at least the 15 dungeon bots each in an instance next to a populated hub", rep.Rooms, rep.InstanceBots)
	}
	if rep.DeltaSnapshots*2 < rep.TotalSnapshots {
		t.Fatalf("only %d of %d snapshots were delta-compressed", rep.DeltaSnapshots, rep.TotalSnapshots)
	}
	if rep.CombinedAcks == 0 || rep.CombinedAcks <= rep.StandaloneAcks {
		t.Fatalf("expected most snapshot receipts on inputs, got %d combined and %d standalone", rep.CombinedAcks, rep.StandaloneAcks)
	}
	// The crowded hub shard sends at 10 Hz and instances at 30 Hz; a p99 gap of a second means a bot stopped receiving.
	if rep.SnapshotGaps.P99 > time.Second {
		t.Fatalf("snapshot inter-arrival p99 %v, want under 1s", rep.SnapshotGaps.P99)
	}
	// Even a move from the hub into a fresh instance (whose ticks restart at zero) must not look like a long silence.
	if rep.SnapshotGaps.Max > 5*time.Second {
		t.Fatalf("longest snapshot gap %v, want under 5s", rep.SnapshotGaps.Max)
	}
}

// raceTickSlowdown scales the tick p99 limit of the capacity gate when the test binary runs under the race detector.
const raceTickSlowdown = 4

// raceEnabled reports whether the test binary was built with -race.
func raceEnabled() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}

func TestCheckLimitsFlagsEveryBreach(t *testing.T) {
	cfg := loadConfig{clients: 10, hub: true, dungeonShare: 0.3, limits: defaultLimits, srv: &server.Server{}}
	rep := loadReport{TickSource: "in-process", Tick: latencySummary{P99: 25 * time.Millisecond}, SnapshotLatency: latencySummary{Count: 9, P99: 400 * time.Millisecond}, Disconnects: 1, SaveAvailable: true, SaveFailures: 2, SavePeak: 11, InstanceBots: 2}
	got := checkLimits(rep, cfg)
	if len(got) != 7 {
		t.Fatalf("breaches = %q, want tick, snapshot latency, disconnect, save failure, undrained queue, queue peak and missing dungeon bots", got)
	}
	rep = loadReport{TickSource: "in-process", Tick: latencySummary{P99: 5 * time.Millisecond}, SnapshotLatency: latencySummary{Count: 9, P99: 120 * time.Millisecond}, SaveAvailable: true, SaveDrained: true, SavePeak: 4, InstanceBots: 3}
	if got := checkLimits(rep, cfg); len(got) != 0 {
		t.Fatalf("healthy run flagged %q", got)
	}
}

// sendSink is a transport whose Send always succeeds; only Send is used.
type sendSink struct{ netplay.Transport }

func (sendSink) Send(netplay.PeerID, netplay.Channel, []byte) error { return nil }

// The snapshot latency of an input is the time from sending it to the first snapshot whose acknowledgement covers its sequence number: one ack covers every older pending input, inputs sent before the measured window give no sample, a room move forgets what the old room never acknowledged, and only Input packets are tracked.
func TestAckLatencyMeasuresInputToAcknowledgingSnapshot(t *testing.T) {
	t0 := time.Unix(1000, 0)
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	a := &ackLatency{from: ms(10)}
	a.sent(1, ms(0)) // before the window
	a.sent(2, ms(10))
	a.sent(3, ms(40))
	a.sent(3, ms(45)) // a repeated sequence number is ignored
	a.acked(2, ms(60))
	a.acked(2, ms(70)) // an ack already seen adds nothing
	a.acked(3, ms(100))
	got := a.result()
	want := []time.Duration{50 * time.Millisecond, 60 * time.Millisecond}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("samples = %v, want %v", got, want)
	}

	a.sent(4, ms(110))
	a.sent(5, ms(120))
	a.forget()
	a.sent(6, ms(130))
	a.acked(6, ms(150))
	if got := a.result(); len(got) != 3 || got[2] != 20*time.Millisecond {
		t.Fatalf("after a room move samples = %v, want only input 6 (20ms) added", got)
	}

	// Nobody acknowledges: pending inputs stay bounded.
	for i := range 2 * maxPendingInputs {
		a.sent(uint32(100+i), ms(200+i))
	}
	if len(a.pending) != maxPendingInputs {
		t.Fatalf("%d pending inputs, want the cap %d", len(a.pending), maxPendingInputs)
	}

	// Both forms of snapshot receipt count, but only inputs are timed.
	tr := &countingTransport{Transport: sendSink{}, inputs: &ackLatency{}}
	if err := tr.Send(1, netplay.ChannelUnreliable, protocol.EncodeInput(protocol.Input{Seq: 42, SnapshotAck: 20})); err != nil {
		t.Fatal(err)
	}
	if err := tr.Send(1, netplay.ChannelUnreliable, protocol.EncodeSnapshotAck(21)); err != nil {
		t.Fatal(err)
	}
	if tr.combinedAcks.Load() != 1 || tr.standaloneAcks.Load() != 1 {
		t.Fatal("expected one combined and one standalone receipt")
	}
	if err := tr.Send(1, netplay.ChannelReliableOrdered, protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdPickupLoot})); err != nil {
		t.Fatal(err)
	}
	if p := tr.inputs.pending; len(p) != 1 || p[0].seq != 42 {
		t.Fatalf("tracked inputs = %+v, want only seq 42", p)
	}
	s := summarize([]time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond})
	if s.Count != 4 || s.P50 != 20*time.Millisecond || s.P99 != 40*time.Millisecond || s.Max != 40*time.Millisecond {
		t.Fatalf("summarize = %+v", s)
	}
}

// -local starts a server that requires join tokens next to its own account service: anonymous bots are refused, and bots that register, create their characters and join with their tokens are seated and measured.
func TestLocalServerRequiresAccountLogin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	local, err := newLocalServer(ctx, 4, true, 4, progression.NewMemoryStore())
	if err != nil {
		t.Fatalf("newLocalServer: %v", err)
	}
	defer func() {
		if err := local.stop(); err != nil {
			t.Errorf("stop: %v", err)
		}
	}()
	cfg := loadConfig{wsURL: local.wsURL, clients: 4, duration: 1500 * time.Millisecond, rate: sim.DefaultTickRate, hub: true, srv: local.srv}
	rep, err := runLoadtest(ctx, cfg)
	if err != nil || rep.ClientsConnected != 0 || rep.AuthenticatedBots != 0 {
		t.Fatalf("anonymous bots: err=%v connected=%d authenticated=%d, want nobody seated", err, rep.ClientsConnected, rep.AuthenticatedBots)
	}
	cfg.authURL, cfg.accountPrefix, cfg.password = local.authURL, "localbot", "localbot-password"
	cfg.duration = 4 * time.Second
	cfg.limits.saveDrain = defaultLimits.saveDrain
	rep, err = runLoadtest(ctx, cfg)
	if err != nil {
		t.Fatalf("runLoadtest: %v", err)
	}
	if rep.Errors != 0 || rep.ClientsConnected != 4 || rep.AuthenticatedBots != 4 || rep.TotalProfiles != 4 {
		t.Fatalf("authenticated bots: errors=%d connected=%d authenticated=%d profiles=%d, want 0/4/4/4", rep.Errors, rep.ClientsConnected, rep.AuthenticatedBots, rep.TotalProfiles)
	}
	if online, st := local.srv.PlayersOnline(), local.srv.SaveQueue().Stats(); !rep.SaveDrained || online != 0 || st.Pending != 0 || st.InFlight != 0 {
		t.Fatalf("drained=%t with %d players still seated, %d pending and %d in flight", rep.SaveDrained, online, st.Pending, st.InFlight)
	}
	if rep.SnapshotLatency.Count == 0 || rep.SnapshotLatency.P50 <= 0 {
		t.Fatalf("no snapshot latency measured: %+v", rep.SnapshotLatency)
	}
	if _, err := runLocal(ctx, loadConfig{authURL: "http://127.0.0.1:1"}); err == nil {
		t.Fatal("-local with -auth-url must be refused")
	}
}

func TestLocalSQLiteReopensEveryBot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg := loadConfig{clients: 6, hub: true, dungeonShare: 0.5, accountPrefix: "SaveBot", duration: 5 * time.Second, bcryptCost: 4}
	rep, err := runLocalSQLite(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors != 0 || len(rep.Breaches) != 0 || !rep.SaveDrained || rep.SaveDrainTime <= 0 || rep.SQLiteVerified != cfg.clients || rep.SQLiteExpected != cfg.clients {
		t.Fatalf("errors=%d breaches=%v drained=%v in %v verified=%d/%d", rep.Errors, rep.Breaches, rep.SaveDrained, rep.SaveDrainTime, rep.SQLiteVerified, rep.SQLiteExpected)
	}
}

func TestProgressVerificationRejectsMissingOrStaleSaves(t *testing.T) {
	store := progression.NewMemoryStore()
	for _, account := range []string{"owner", "other"} {
		if err := store.CreateAccount(progression.Account{Name: account}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.BindCharacter("owner", "Traveler", time.Now()); err != nil {
		t.Fatal(err)
	}
	want := observedProgress("Traveler", 1, protocol.ProfileUpdate{
		Level: 3, XP: 60, Clears: 1,
		Achievements: &protocol.AchievementSystemView{Stats: protocol.CareerStatsView{PlayTimeSec: 15, TotalKills: 8}},
	})
	if err := want.verify(store, "owner"); err == nil {
		t.Fatal("missing character save passed verification")
	}
	base := progression.ProfileSnapshot{Name: "Traveler", Class: 1, Level: 3, XP: 60, Clears: 1}
	base.Achievements.Stats.PlayTimeSec = 15
	base.Achievements.Stats.TotalKills = 8
	for name, change := range map[string]func(*progression.ProfileSnapshot){
		"class":      func(p *progression.ProfileSnapshot) { p.Class++ },
		"level":      func(p *progression.ProfileSnapshot) { p.Level-- },
		"experience": func(p *progression.ProfileSnapshot) { p.XP-- },
		"clears":     func(p *progression.ProfileSnapshot) { p.Clears-- },
		"time":       func(p *progression.ProfileSnapshot) { p.Achievements.Stats.PlayTimeSec-- },
		"kills":      func(p *progression.ProfileSnapshot) { p.Achievements.Stats.TotalKills-- },
	} {
		p := base
		change(&p)
		if err := store.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := want.verify(store, "owner"); err == nil {
			t.Errorf("stale %s passed verification", name)
		}
	}
	// A level-up between the last profile update and logout can reset the XP counter.
	base.Level++
	base.XP = 0
	if err := store.Save(base); err != nil {
		t.Fatal(err)
	}
	if err := want.verify(store, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := want.verify(store, "other"); err == nil {
		t.Fatal("another account's save passed verification")
	}
	base.Achievements.Stats.PlayTimeSec = 0
	if err := store.Save(base); err != nil {
		t.Fatal(err)
	}
	if err := (botProgress{name: base.Name, class: base.Class}).verify(store, "owner"); err == nil {
		t.Fatal("a creation-only save passed without recorded gameplay")
	}
}

func TestReportDistinguishesRemoteSamplesFromLocalMeasurements(t *testing.T) {
	q := progression.NewSaveQueue(progression.NewMemoryStore())
	q.Hold("Keeper")
	defer func() {
		q.Release("Keeper")
		_ = q.Close()
	}()
	q.Enqueue(progression.ProfileSnapshot{Name: "Keeper", Level: 1})
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		server.RuntimeCollector()(w)
		server.SaveQueueCollector(q)(w)
	}))
	defer endpoint.Close()
	var remote loadReport
	if err := scrapeMetrics(t.Context(), endpoint.URL, &remote); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	printReport(&out, remote, loadConfig{})
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "server room tick") && strings.Contains(line, "max=") {
			t.Errorf("remote tick maximum not exported: %s", line)
		}
	}
	if !strings.Contains(out.String(), "save queue (metrics): pending=1 failures total=0") || strings.Contains(out.String(), "drained=") {
		t.Errorf("remote scrape must only report the sampled gauge and counter: %s", out.String())
	}
	out.Reset()
	local := loadReport{TickSource: "in-process", Tick: latencySummary{Max: 3 * time.Millisecond}, SaveAvailable: true, SavePeak: 5, SaveDrained: true}
	printReport(&out, local, loadConfig{})
	if !strings.Contains(out.String(), "max=3ms") || !strings.Contains(out.String(), "peak pending=5 failures=0 drained=true") {
		t.Errorf("lost local measurements: %s", out.String())
	}
}

func TestMetricValueParsesPrometheusText(t *testing.T) {
	body := "# HELP aether_room_tick_seconds x\naether_room_tick_seconds{quantile=\"0.99\"} 0.0042\naether_room_tick_seconds_count 900\naether_rooms{kind=\"hub\"} 2\n"
	if v, ok := metricValue(body, `aether_room_tick_seconds{quantile="0.99"}`); !ok || v != 0.0042 {
		t.Fatalf("p99 = %v %v", v, ok)
	}
	if v, ok := metricValue(body, "aether_room_tick_seconds_count"); !ok || v != 900 {
		t.Fatalf("count = %v %v", v, ok)
	}
	if _, ok := metricValue(body, `aether_rooms{kind="instance"}`); ok {
		t.Fatal("absent metric reported present")
	}
	if !dungeonBot(3, 0.3) || dungeonBot(0, 0.3) {
		t.Fatal("dungeon bots are not spread evenly")
	}
}

// A hub-mode round against a server that requires join tokens: every bot registers its account, creates its character, joins with the token and quick-joins the open-world hub shard.
func TestHubLoadtestLogsInThroughTheAccountAPI(t *testing.T) {
	const secret = "loadtest-secret"
	store := progression.NewMemoryStore()
	svc := &auth.Service{
		Secret:   secret,
		Accounts: store,
		Profiles: store,
		// bcrypt.MinCost keeps account creation fast under -race.
		BcryptCost: 4,
		Limiter:    auth.NewRateLimiter(1000, time.Minute),
	}
	api := httptest.NewServer(svc.Handler())
	defer api.Close()

	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()
	srv := server.New(ws, server.Config{
		TickRate:          sim.DefaultTickRate,
		Store:             store,
		HostStep:          2 * time.Millisecond,
		StartInHub:        true,
		RequireAuth:       true,
		AuthVerify:        auth.JoinVerifier(secret, store, time.Now),
		AccountCharacters: auth.AccountCharacters(store),
	})
	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-srvDone
	}()

	cfg := loadConfig{
		wsURL:         fmt.Sprintf("ws://%s", ws.Addr()),
		clients:       6,
		duration:      2000 * time.Millisecond,
		rate:          sim.DefaultTickRate,
		hub:           true,
		authURL:       api.URL,
		accountPrefix: "loadbot",
		password:      "loadbot-password",
	}
	rep, err := runLoadtest(ctx, cfg)
	if err != nil {
		t.Fatalf("runLoadtest: %v", err)
	}
	if rep.Errors != 0 || rep.ClientsConnected != cfg.clients || rep.TotalProfiles != int64(cfg.clients) {
		t.Fatalf("hub round: errors=%d connected=%d profiles=%d, want 0/%d/%d", rep.Errors, rep.ClientsConnected, rep.TotalProfiles, cfg.clients, cfg.clients)
	}
	if rep.MinClientSnaps < 5 || rep.BytesPerPeer <= 0 {
		t.Fatalf("hub round: min snapshots %d, %.0f bytes per peer; want snapshots flowing", rep.MinClientSnaps, rep.BytesPerPeer)
	}
	hubs := 0
	for _, info := range srv.Rooms.List() {
		if info.Label["kind"] == "hub" {
			hubs++
		} else {
			t.Fatalf("hub mode created a non-hub room %+v", info)
		}
	}
	if hubs != 1 {
		t.Fatalf("hub mode used %d hub shards, want every bot in one", hubs)
	}

	// A second round reuses the existing accounts and characters (login instead of register).
	cfg.duration = 500 * time.Millisecond
	if rep, err = runLoadtest(ctx, cfg); err != nil || rep.Errors != 0 {
		t.Fatalf("second round with existing accounts: err=%v errors=%d", err, rep.Errors)
	}

	// Without a token the server refuses the bots.
	cfg.authURL = ""
	if rep, err = runLoadtest(ctx, cfg); err != nil || rep.ClientsConnected != 0 {
		t.Fatalf("anonymous round against an auth server: err=%v connected=%d, want nobody seated", err, rep.ClientsConnected)
	}
}

func TestWalkStepCycleAndAxes(t *testing.T) {
	for _, idx := range []int{0, 1, 2, 3} {
		even := idx%2 == 0
		for step := range 120 {
			mx, mz := walkStep(step, idx)
			phase := step % 60
			var wantX, wantZ float32
			switch {
			case phase >= 45 && phase < 50:
				// stopped
			case phase >= 50:
				if even {
					wantX = -0.4
				} else {
					wantZ = -0.4
				}
			default:
				if even {
					wantX = 0.4
				} else {
					wantZ = 0.4
				}
			}
			if mx != wantX || mz != wantZ {
				t.Fatalf("walkStep(step=%d, idx=%d) = (%v, %v), want (%v, %v)", step, idx, mx, mz, wantX, wantZ)
			}
		}
	}
}

func TestHubLoadtestWalkPattern(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg := loadConfig{
		clients:       6,
		duration:      3 * time.Second,
		rate:          sim.DefaultTickRate,
		hub:           true,
		walk:          true,
		dungeonShare:  0,
		accountPrefix: "walkbot",
		bcryptCost:    4,
		limits:        capacityLimits{maxDisconnects: 0, stallAfter: defaultLimits.stallAfter, saveDrain: defaultLimits.saveDrain},
	}
	rep, err := runLocal(ctx, cfg)
	if err != nil {
		t.Fatalf("runLocal(-walk): %v", err)
	}
	if rep.Errors != 0 || rep.ClientsConnected != cfg.clients || rep.Disconnects != 0 || len(rep.Breaches) != 0 {
		t.Fatalf("walk run: errors=%d connected=%d/%d disconnects=%d breaches=%v", rep.Errors, rep.ClientsConnected, cfg.clients, rep.Disconnects, rep.Breaches)
	}
	if rep.MinClientSnaps < 5 || rep.SnapshotLatency.Count == 0 || !rep.SaveDrained {
		t.Fatalf("walk run incomplete: minSnaps=%d latencyCount=%d saveDrained=%v", rep.MinClientSnaps, rep.SnapshotLatency.Count, rep.SaveDrained)
	}
}
