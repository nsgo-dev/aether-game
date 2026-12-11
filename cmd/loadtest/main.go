//go:build !js

// Command loadtest drives N concurrent headless MMORPG clients against a dedicated server over WebSocket, either spread across tagged dungeon rooms or quick-joined into the open-world hub shards (with -dungeon-share of them moving on into their own dungeon instances), and reports snapshot throughput, size, inter-arrival percentiles, server tick percentiles, unexpected disconnects and save-queue health. It exits non-zero when a capacity threshold is breached. Against a server with -auth-secret, -auth-url logs every bot into its own account (registering it when missing) and joins with that account's character. With -local it starts an in-process server instead of dialing -ws, so tick percentiles and the save queue are read directly. See docs/loadtest.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

type loadConfig struct {
	wsURL    string
	clients  int
	rooms    int
	duration time.Duration
	rate     int

	hub bool
	// dungeonShare is the fraction of hub-mode bots that send CmdEnterDungeon once seated and spend the rest of the run fighting in their own dungeon instance.
	dungeonShare float64

	authURL       string
	accountPrefix string
	password      string

	// srv is the in-process server under test (-local); its tick and snapshot fan-out histograms and save queue are read directly.
	srv *server.Server
	// metricsURL is the /metrics endpoint of a remote server; when set, the server-side tick quantiles and save-queue gauges are scraped from it.
	metricsURL string

	limits capacityLimits
}

// capacityLimits are the thresholds whose breach makes the run fail.
type capacityLimits struct {
	maxTickP99     time.Duration // server room tick p99; 0 disables
	maxDisconnects int64         // unexpected disconnects (send errors or a silent server) of seated bots
	stallAfter     time.Duration // a seated bot that hears nothing from the server for this long counts as disconnected
	saveDrain      time.Duration // after the bots leave, the save queue must drain within this long (in-process server only)
}

// defaultLimits are the capacity targets recorded in docs/loadtest.md.
var defaultLimits = capacityLimits{maxTickP99: 20 * time.Millisecond, maxDisconnects: 0, stallAfter: 5 * time.Second, saveDrain: 10 * time.Second}

// latencySummary is a percentile summary of a set of durations.
type latencySummary struct {
	Count         int
	P50, P95, P99 time.Duration
	Max           time.Duration
}

type loadReport struct {
	ClientsConnected int
	TotalSnapshots   int64
	TotalProfiles    int64
	MinClientSnaps   int64
	AvgSnapshotMs    float64

	SnapshotBytes    int64
	BytesPerPeer     float64
	AvgSnapshotBytes float64
	DeltaSnapshots   int64 // snapshot packets that arrived delta-compressed
	Errors           int64

	// SnapshotGaps is the wall time between consecutive new snapshots seen by each bot inside the measured window, sampled at the bot's input rate.
	SnapshotGaps latencySummary
	// Tick and Fanout are the server room tick duration and snapshot fan-out latency over the measured window (whole server lifetime when scraped from a remote /metrics).
	Tick, Fanout latencySummary
	TickSource   string // "in-process", "metrics" or "" when unavailable

	Disconnects   int64 // seated bots that saw a send error or a silent server
	InstanceBots  int   // bots seated in a dungeon instance at the end of the window
	Rooms         server.RoomCounts
	SavePeak      int    // most characters waiting in the save queue at any one-second sample
	SaveFailures  uint64 // failed save-queue writes during the run
	SaveDrained   bool   // the save queue was empty within limits.saveDrain after the bots left (in-process server only)
	SaveAvailable bool

	Breaches []string
}

func main() {
	wsURL := flag.String("ws", "ws://127.0.0.1:8443", "dedicated server WebSocket URL (ignored with -local)")
	local := flag.Bool("local", false, "start an in-process server (memory store, room cap sized for the bots) instead of dialing -ws; reports exact tick percentiles and save-queue health")
	clients := flag.Int("clients", 12, "number of concurrent simulated players")
	rooms := flag.Int("rooms", 3, "number of tagged dungeon rooms to distribute clients across (ignored with -hub)")
	hub := flag.Bool("hub", false, "quick-join every client into the open-world hub shards (Room \"\") instead of tagged rooms")
	dungeonShare := flag.Float64("dungeon-share", 0.3, "with -hub, the fraction of bots that leave the hub for their own dungeon instance once seated")
	duration := flag.Duration("duration", 10*time.Second, "load test duration")
	rate := flag.Int("rate", sim.DefaultTickRate, "client input send rate in Hz")
	metricsURL := flag.String("metrics-url", "", "remote server /metrics URL (for example http://127.0.0.1:8081/metrics) to read tick quantiles and save-queue gauges from")
	maxTickP99 := flag.Duration("max-tick-p99", defaultLimits.maxTickP99, "fail when the server room tick p99 exceeds this (0 disables)")
	maxDisconnects := flag.Int64("max-disconnects", defaultLimits.maxDisconnects, "fail when more seated bots than this disconnect unexpectedly")
	stallAfter := flag.Duration("stall-after", defaultLimits.stallAfter, "a seated bot that hears nothing from the server for this long counts as disconnected")
	authURL := flag.String("auth-url", "", "account API base URL (for example http://127.0.0.1:8445) of a server with -auth-secret; empty joins anonymously. The API throttles logins per client IP, so raise its limit or expect slow logins for many clients")
	accountPrefix := flag.String("account-prefix", "loadbot", "account and character name prefix with -auth-url; client i uses <prefix><i>")
	password := flag.String("password", "loadbot-password", "password of every load-test account with -auth-url (at least 8 bytes)")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *duration+2*time.Minute)
	defer cancel()

	cfg := loadConfig{
		wsURL:         *wsURL,
		clients:       *clients,
		rooms:         *rooms,
		duration:      *duration,
		rate:          *rate,
		hub:           *hub,
		dungeonShare:  *dungeonShare,
		authURL:       *authURL,
		accountPrefix: *accountPrefix,
		password:      *password,
		metricsURL:    *metricsURL,
		limits:        capacityLimits{maxTickP99: *maxTickP99, maxDisconnects: *maxDisconnects, stallAfter: *stallAfter, saveDrain: defaultLimits.saveDrain},
	}
	var (
		rep loadReport
		err error
	)
	if *local {
		rep, err = runLocal(ctx, cfg)
	} else {
		rep, err = runLoadtest(ctx, cfg)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "loadtest failed: %v\n", err)
		os.Exit(1)
	}
	printReport(os.Stdout, rep, cfg)
	if rep.Errors > 0 || rep.ClientsConnected < *clients || len(rep.Breaches) > 0 {
		os.Exit(1)
	}
}

func printReport(w *os.File, rep loadReport, cfg loadConfig) {
	fmt.Fprintf(w, "loadtest complete: connected=%d/%d snapshots=%d (min/client=%d, avg-interval=%.1fms) snapshot-bytes=%d (per-peer=%.0f, avg-snapshot=%.0f, deltas=%d) profiles=%d errors=%d\n",
		rep.ClientsConnected, cfg.clients, rep.TotalSnapshots, rep.MinClientSnaps, rep.AvgSnapshotMs, rep.SnapshotBytes, rep.BytesPerPeer, rep.AvgSnapshotBytes, rep.DeltaSnapshots, rep.TotalProfiles, rep.Errors)
	fmt.Fprintf(w, "snapshot inter-arrival: n=%d p50=%v p95=%v p99=%v max=%v\n", rep.SnapshotGaps.Count, rep.SnapshotGaps.P50, rep.SnapshotGaps.P95, rep.SnapshotGaps.P99, rep.SnapshotGaps.Max)
	if rep.TickSource != "" {
		fmt.Fprintf(w, "server room tick (%s): n=%d p50=%v p95=%v p99=%v max=%v; snapshot fan-out p99=%v\n", rep.TickSource, rep.Tick.Count, rep.Tick.P50, rep.Tick.P95, rep.Tick.P99, rep.Tick.Max, rep.Fanout.P99)
	} else {
		fmt.Fprintf(w, "server room tick: unavailable (use -local or -metrics-url)\n")
	}
	fmt.Fprintf(w, "rooms: hub=%d instance=%d standalone=%d; bots in instances=%d; disconnects=%d\n", rep.Rooms.Hub, rep.Rooms.Instance, rep.Rooms.Standalone, rep.InstanceBots, rep.Disconnects)
	if rep.SaveAvailable {
		fmt.Fprintf(w, "save queue: peak pending=%d failures=%d drained=%v\n", rep.SavePeak, rep.SaveFailures, rep.SaveDrained)
	}
	fmt.Fprintf(w, "host: %s/%s, %d CPUs, GOMAXPROCS=%d\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.GOMAXPROCS(0))
	for _, b := range rep.Breaches {
		fmt.Fprintf(w, "BREACH: %s\n", b)
	}
}

// countingTransport counts the bytes of every snapshot packet (full or delta-compressed) a session receives.
type countingTransport struct {
	netplay.Transport
	snapshotBytes atomic.Int64
	snapshots     atomic.Int64
	deltas        atomic.Int64
}

func (c *countingTransport) Recv() (netplay.Packet, bool) {
	pkt, ok := c.Transport.Recv()
	if ok && len(pkt.Payload) > 0 {
		switch pkt.Payload[0] {
		case protocol.MsgSnapshot:
			c.snapshotBytes.Add(int64(len(pkt.Payload)))
			c.snapshots.Add(1)
		case protocol.MsgSnapshotDelta:
			c.snapshotBytes.Add(int64(len(pkt.Payload)))
			c.snapshots.Add(1)
			c.deltas.Add(1)
		}
	}
	return pkt, ok
}

// botIdentity is the character and join token one bot joins with.
type botIdentity struct {
	name  string
	class uint8
	token string
}

// authRetryDelay is the pause before retrying an account API call the server throttled.
const authRetryDelay = 2 * time.Second

// loginBot registers the bot's account when it does not exist yet (or logs it in), creates its character when the roster is empty, and returns that character with a fresh join token.
func loginBot(ctx context.Context, api *auth.Client, account, password, charName string, class uint8) (botIdentity, error) {
	var login auth.LoginResponse
	err := retryThrottled(ctx, func() error {
		var err error
		login, err = api.Register(ctx, account, password)
		var apiErr *auth.APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
			login, err = api.Login(ctx, account, password)
		}
		return err
	})
	if err != nil {
		return botIdentity{}, fmt.Errorf("account %s: %w", account, err)
	}
	for _, ch := range login.Characters {
		if ch.JoinToken != "" {
			return botIdentity{name: ch.Profile.Name, class: ch.Profile.Class, token: ch.JoinToken}, nil
		}
	}
	ch, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: charName, Class: class})
	if err != nil {
		return botIdentity{}, fmt.Errorf("account %s: create character %s: %w", account, charName, err)
	}
	return botIdentity{name: ch.Profile.Name, class: ch.Profile.Class, token: ch.JoinToken}, nil
}

// retryThrottled runs call until it succeeds, fails with anything but HTTP 429, or ctx ends.
func retryThrottled(ctx context.Context, call func() error) error {
	for {
		err := call()
		var apiErr *auth.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusTooManyRequests {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(authRetryDelay):
		}
	}
}

// dungeonBot reports whether bot idx of a hub-mode run is one of the dungeonShare fraction that moves on into an instance, spreading them evenly over the bot indexes.
func dungeonBot(idx int, share float64) bool {
	if share <= 0 {
		return false
	}
	return math.Floor(float64(idx+1)*share) > math.Floor(float64(idx)*share)
}

// enterRetry is how often a dungeon bot repeats CmdEnterDungeon while it is still in the hub (the first request can be refused while its arrival is settling).
const enterRetry = 3 * time.Second

func runLoadtest(ctx context.Context, cfg loadConfig) (loadReport, error) {
	if cfg.clients <= 0 {
		cfg.clients = 1
	}
	if cfg.rooms <= 0 {
		cfg.rooms = 1
	}
	if cfg.rate <= 0 {
		cfg.rate = sim.DefaultTickRate
	}
	if cfg.duration <= 0 {
		cfg.duration = time.Second
	}
	if cfg.limits.stallAfter <= 0 {
		cfg.limits.stallAfter = defaultLimits.stallAfter
	}

	var (
		wg            sync.WaitGroup
		connected     atomic.Int64
		totalSnaps    atomic.Int64
		totalProfiles atomic.Int64
		snapBytes     atomic.Int64
		snapPackets   atomic.Int64
		deltaPackets  atomic.Int64
		errCount      atomic.Int64
		disconnects   atomic.Int64
		inInstance    atomic.Int64
		clientSnaps   = make([]int64, cfg.clients)
		clientGaps    = make([][]time.Duration, cfg.clients)
	)

	// Logins finish before the measured window starts, so bcrypt and API throttling do not eat into the snapshot stats.
	ids := make([]botIdentity, cfg.clients)
	for i := range ids {
		ids[i] = botIdentity{name: fmt.Sprintf("BotPlayer-%d", i), class: uint8(i % 3)}
	}
	if cfg.authURL != "" {
		api := auth.NewClient(cfg.authURL)
		var authErr error
		var errOnce sync.Once
		for i := range ids {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				id, err := loginBot(ctx, api, fmt.Sprintf("%s%d", cfg.accountPrefix, idx), cfg.password, fmt.Sprintf("%s%d", cfg.accountPrefix, idx), uint8(idx%3))
				if err != nil {
					errOnce.Do(func() { authErr = err })
					return
				}
				ids[idx] = id
			}(i)
		}
		wg.Wait()
		if authErr != nil {
			return loadReport{}, authErr
		}
	}

	stepDur := time.Second / time.Duration(cfg.rate)
	start := time.Now()
	stopAt := start.Add(cfg.duration)
	// The window starts after a warm-up in which the bots connect, load their characters and the dungeon bots move into their instances.
	warmup := min(5*time.Second, cfg.duration/4)
	windowStart := start.Add(warmup)

	rep := loadReport{}
	saveCtx, stopSampling := context.WithCancel(ctx)
	samplerDone := make(chan struct{})
	go func() {
		defer close(samplerDone)
		sampleServer(saveCtx, cfg, windowStart, &rep)
	}()

	for i := range cfg.clients {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()

			ws, err := netplay.DialWebSocket(cfg.wsURL, nil)
			if err != nil {
				errCount.Add(1)
				return
			}
			tr := &countingTransport{Transport: ws}
			defer func() {
				snapBytes.Add(tr.snapshotBytes.Load())
				snapPackets.Add(tr.snapshots.Load())
				deltaPackets.Add(tr.deltas.Load())
			}()
			roomTag := fmt.Sprintf("load-%d", idx%cfg.rooms)
			if cfg.hub {
				roomTag = ""
			}
			wantDungeon := cfg.hub && dungeonBot(idx, cfg.dungeonShare)
			sess := client.NewSession(tr, 1, client.Options{
				Room:      roomTag,
				Name:      ids[idx].name,
				Class:     ids[idx].class,
				AuthToken: ids[idx].token,
			})
			defer sess.Close()

			ticker := time.NewTicker(stepDur)
			defer ticker.Stop()

			var (
				lastTick     uint64
				lastRoom     uint64
				lastSnapAt   time.Time
				localSnaps   int64
				countedConn  bool
				countedProf  bool
				disconnected bool
				lastEnter    time.Time
				inDungeon    bool
				gaps         []time.Duration
			)
			stepNum := 0
			defer func() {
				clientSnaps[idx] = localSnaps
				clientGaps[idx] = gaps
				if inDungeon {
					inInstance.Add(1)
				}
			}()

			for time.Now().Before(stopAt) {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
				stepNum++
				ang := float64(stepNum)*0.12 + float64(idx)
				in := protocol.Input{
					MoveX:    float32(math.Cos(ang)) * 0.4,
					MoveZ:    float32(math.Sin(ang)) * 0.4,
					TargetID: sim.BossEntityID,
				}
				if stepNum%15 == 0 {
					in.CastSlot = uint8((stepNum/15)%4 + 1)
				}
				if err := sess.Step(in); err != nil {
					errCount.Add(1)
					if countedConn && !disconnected {
						disconnected = true
						disconnects.Add(1)
					}
					return
				}
				now := time.Now()
				if !countedConn && sess.RoomID() != 0 {
					countedConn = true
					connected.Add(1)
				}
				if countedConn && !disconnected && now.Sub(sess.LastRecvTime()) > cfg.limits.stallAfter {
					disconnected = true
					disconnects.Add(1)
				}
				if !countedProf {
					if _, ok := sess.Profile(); ok {
						countedProf = true
						totalProfiles.Add(1)
					}
				}
				snap, ok := sess.Snapshot()
				// Ticks restart in every room, so a snapshot from a room the bot just moved into is new even when its tick is lower.
				if ok && (snap.RoomID != lastRoom || snap.Tick > lastTick) {
					lastTick = snap.Tick
					lastRoom = snap.RoomID
					localSnaps++
					totalSnaps.Add(1)
					if !lastSnapAt.IsZero() && lastSnapAt.After(windowStart) {
						gaps = append(gaps, now.Sub(lastSnapAt))
					}
					lastSnapAt = now
				}
				inDungeon = ok && snap.Zone == protocol.ZoneDungeon
				if wantDungeon && countedProf && ok && snap.Zone == protocol.ZoneHub && now.Sub(lastEnter) >= enterRetry {
					if _, moving := sess.Transferring(); !moving {
						lastEnter = now
						if err := sess.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
							errCount.Add(1)
						}
					}
				}
			}
		}(i)
	}

	wg.Wait()
	if cfg.srv != nil {
		rep.Rooms = cfg.srv.RoomCounts()
	}
	stopSampling()
	<-samplerDone

	minSnaps := int64(math.MaxInt64)
	for _, n := range clientSnaps {
		if n < minSnaps {
			minSnaps = n
		}
	}
	if len(clientSnaps) == 0 {
		minSnaps = 0
	}

	avgMs := 0.0
	if snaps := totalSnaps.Load(); snaps > 0 && connected.Load() > 0 {
		avgPerClient := float64(snaps) / float64(connected.Load())
		if avgPerClient > 0 {
			avgMs = float64(cfg.duration.Milliseconds()) / avgPerClient
		}
	}

	var allGaps []time.Duration
	for _, g := range clientGaps {
		allGaps = append(allGaps, g...)
	}

	rep.ClientsConnected = int(connected.Load())
	rep.TotalSnapshots = totalSnaps.Load()
	rep.TotalProfiles = totalProfiles.Load()
	rep.MinClientSnaps = minSnaps
	rep.AvgSnapshotMs = avgMs
	rep.SnapshotBytes = snapBytes.Load()
	rep.DeltaSnapshots = deltaPackets.Load()
	rep.Errors = errCount.Load()
	rep.Disconnects = disconnects.Load()
	rep.InstanceBots = int(inInstance.Load())
	rep.SnapshotGaps = summarize(allGaps)
	if rep.ClientsConnected > 0 {
		rep.BytesPerPeer = float64(rep.SnapshotBytes) / float64(rep.ClientsConnected)
	}
	if n := snapPackets.Load(); n > 0 {
		rep.AvgSnapshotBytes = float64(rep.SnapshotBytes) / float64(n)
	}

	if cfg.srv != nil {
		if q := cfg.srv.SaveQueue(); q != nil {
			rep.SaveDrained = waitDrained(ctx, q.Stats, cfg.limits.saveDrain)
			rep.SaveFailures = q.Stats().Failures
		}
	} else if cfg.metricsURL != "" {
		if err := scrapeMetrics(ctx, cfg.metricsURL, &rep); err != nil {
			rep.Breaches = append(rep.Breaches, fmt.Sprintf("scraping %s: %v", cfg.metricsURL, err))
		}
	}
	rep.Breaches = append(rep.Breaches, checkLimits(rep, cfg)...)
	return rep, nil
}

// sampleServer resets the in-process server's latency histograms when the measured window opens, samples its save queue every second, and records the window's tick and fan-out percentiles when ctx ends.
func sampleServer(ctx context.Context, cfg loadConfig, windowStart time.Time, rep *loadReport) {
	if cfg.srv == nil {
		return
	}
	q := cfg.srv.SaveQueue()
	rep.SaveAvailable = q != nil
	reset := false
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if !reset && !time.Now().Before(windowStart) {
			cfg.srv.ResetLatencyStats()
			reset = true
		}
		if q != nil {
			if st := q.Stats(); st.Pending > rep.SavePeak {
				rep.SavePeak = st.Pending
			}
		}
		select {
		case <-ctx.Done():
			rep.Tick = fromServer(cfg.srv.TickStats())
			rep.Fanout = fromServer(cfg.srv.SnapshotStats())
			rep.TickSource = "in-process"
			return
		case <-tick.C:
		}
	}
}

func fromServer(st server.LatencyStats) latencySummary {
	return latencySummary{Count: int(st.Count), P50: st.P50, P95: st.P95, P99: st.P99, Max: st.Max}
}

// waitDrained polls the save queue until nothing is pending or in flight, for at most limit.
func waitDrained(ctx context.Context, stats func() progression.SaveQueueStats, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		st := stats()
		if st.Pending == 0 && st.InFlight == 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// summarize returns the percentiles of ds (sorted in place).
func summarize(ds []time.Duration) latencySummary {
	if len(ds) == 0 {
		return latencySummary{}
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	at := func(q float64) time.Duration {
		i := int(math.Ceil(q*float64(len(ds)))) - 1
		return ds[max(0, min(i, len(ds)-1))]
	}
	return latencySummary{Count: len(ds), P50: at(0.50), P95: at(0.95), P99: at(0.99), Max: ds[len(ds)-1]}
}

// checkLimits lists every capacity threshold rep breaches.
func checkLimits(rep loadReport, cfg loadConfig) []string {
	var out []string
	l := cfg.limits
	if l.maxTickP99 > 0 && rep.TickSource != "" && rep.Tick.P99 > l.maxTickP99 {
		out = append(out, fmt.Sprintf("room tick p99 %v exceeds %v", rep.Tick.P99, l.maxTickP99))
	}
	if rep.Disconnects > l.maxDisconnects {
		out = append(out, fmt.Sprintf("%d seated bots disconnected unexpectedly (limit %d)", rep.Disconnects, l.maxDisconnects))
	}
	if rep.SaveAvailable {
		if rep.SaveFailures > 0 {
			out = append(out, fmt.Sprintf("%d save-queue writes failed", rep.SaveFailures))
		}
		if cfg.srv != nil && !rep.SaveDrained {
			out = append(out, fmt.Sprintf("save queue still had pending writes %v after the bots left", l.saveDrain))
		}
		// The queue holds at most one entry per character, so more pending characters than bots on a server with nobody else means writes are being lost or duplicated.
		if cfg.srv != nil && rep.SavePeak > cfg.clients {
			out = append(out, fmt.Sprintf("save queue peaked at %d pending characters with only %d bots", rep.SavePeak, cfg.clients))
		}
	}
	if cfg.hub && cfg.dungeonShare > 0 {
		want := 0
		for i := range cfg.clients {
			if dungeonBot(i, cfg.dungeonShare) {
				want++
			}
		}
		if rep.InstanceBots < want {
			out = append(out, fmt.Sprintf("only %d of %d dungeon bots ended the run inside an instance", rep.InstanceBots, want))
		}
	}
	return out
}

// metricValue finds the sample of a Prometheus text-format metric line that starts with name (including any label set), returning false when absent.
func metricValue(body, name string) (float64, bool) {
	for line := range strings.SplitSeq(body, "\n") {
		rest, ok := strings.CutPrefix(line, name+" ")
		if !ok {
			continue
		}
		var v float64
		if _, err := fmt.Sscan(strings.TrimSpace(rest), &v); err == nil {
			return v, true
		}
	}
	return 0, false
}
