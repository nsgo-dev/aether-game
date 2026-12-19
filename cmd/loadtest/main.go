//go:build !js

// Command loadtest drives N concurrent headless MMORPG clients against a dedicated server over WebSocket, either spread across tagged dungeon rooms or quick-joined into the open-world hub shards (with -dungeon-share of them moving on into their own dungeon instances), and reports snapshot throughput, size, end-to-end snapshot latency and inter-arrival percentiles, server tick percentiles, unexpected disconnects and save-queue health. It exits non-zero when a capacity threshold is breached. Against a server with -auth-secret, -auth-url logs every bot into its own account (registering it when missing) and joins with that account's character. With -local it starts an in-process server and account service instead of dialing -ws, logs every bot in the same way, and reads tick percentiles and the save queue directly. See docs/loadtest.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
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
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

type loadConfig struct {
	wsURL    string
	clients  int
	rooms    int
	duration time.Duration
	rate     int

	hub bool
	// walk makes bots hold one direction for a stretch, then stop, then reverse, instead of turning every step, so consecutive same-direction inputs and stop overrides reach the server.
	walk bool
	// dungeonShare is the fraction of hub-mode bots that send CmdEnterDungeon once seated and spend the rest of the run fighting in their own dungeon instance.
	dungeonShare float64

	authURL       string
	accountPrefix string
	password      string
	// bcryptCost is the password hashing cost of the account service -local starts; zero uses auth.MinProductionBcryptCost.
	bcryptCost int
	// verifiedProgress collects one final client observation per bot only for local SQLite verification.
	verifiedProgress []botProgress
	// poll is how often each bot drains its connection between inputs (zero uses defaultPoll); it is the timing resolution of the snapshot latency and inter-arrival measures.
	poll time.Duration

	// srv is the in-process server under test (-local); its tick and snapshot fan-out histograms and save queue are read directly.
	srv *server.Server
	// metricsURL is the /metrics endpoint of a remote server; when set, the server-side tick quantiles and save-queue gauges are scraped from it.
	metricsURL string

	limits capacityLimits
}

// capacityLimits are the thresholds whose breach makes the run fail.
type capacityLimits struct {
	maxTickP99     time.Duration // server room tick p99; 0 disables
	maxSnapshotP99 time.Duration // end-to-end snapshot latency p99 (input sent to the first snapshot acknowledging it); 0 disables
	maxDisconnects int64         // unexpected disconnects (send errors or a silent server) of seated bots
	stallAfter     time.Duration // how long a seated bot can wait for world or input progress
	saveDrain      time.Duration // after the bots leave, the save queue must drain within this long (in-process server only)
}

// defaultLimits are the capacity targets recorded in docs/loadtest.md.
// The 250 ms snapshot latency target leaves room for a crowded hub shard's 10 Hz snapshot cadence (up to 100 ms waiting for the next snapshot, plus a tick) on top of the round trip.
var defaultLimits = capacityLimits{maxTickP99: 20 * time.Millisecond, maxSnapshotP99: 250 * time.Millisecond, maxDisconnects: 0, stallAfter: 5 * time.Second, saveDrain: 10 * time.Second}

// defaultPoll is how often a bot drains its connection between the inputs it sends.
const defaultPoll = 5 * time.Millisecond

// pollEvery is how often a bot drains its connection between the inputs it sends every stepDur: poll (defaultPoll when zero), never less often than it sends.
func pollEvery(stepDur, poll time.Duration) time.Duration {
	if poll <= 0 {
		poll = defaultPoll
	}
	return min(stepDur, poll)
}

// latencySummary is a percentile summary of a set of durations.
type latencySummary struct {
	Count         int
	P50, P95, P99 time.Duration
	Max           time.Duration
}

type loadReport struct {
	// AuthenticatedBots is how many bots logged in through the account API (register or login, then a character's join token) before joining.
	AuthenticatedBots int

	ClientsConnected int
	TotalSnapshots   int64
	TotalProfiles    int64
	MinClientSnaps   int64
	AvgSnapshotMs    float64

	SnapshotBytes    int64
	BytesPerPeer     float64
	AvgSnapshotBytes float64
	DeltaSnapshots   int64 // snapshot packets that arrived delta-compressed
	CombinedAcks     int64
	StandaloneAcks   int64
	DialErrors       int64
	StepErrors       int64
	CommandErrors    int64
	Errors           int64

	// SnapshotGaps is the wall time between consecutive new snapshots seen by each bot inside the measured window, timed to the bot's poll interval.
	SnapshotGaps latencySummary
	// SnapshotLatency is the end-to-end snapshot latency inside the measured window: for each Input a bot sent, the wall time until the first snapshot acknowledging it arrived (see ackLatency), timed to the bot's poll interval.
	SnapshotLatency latencySummary
	// Tick and Fanout are the server room tick duration and snapshot fan-out latency over the measured window (whole server lifetime when scraped from a remote /metrics).
	Tick, Fanout latencySummary
	TickSource   string // "in-process", "metrics" or "" when unavailable

	// JoinRejects counts bots the server refused before seating them; FirstReject names the first one and its reason. JoinRetries counts the "login busy, come back later" answers (protocol.JoinRejectRateLimited) the bots retried after a backoff.
	JoinRejects int
	FirstReject string
	JoinRetries int

	Disconnects    int64 // seated bots that saw a send error or a silent server
	InstanceBots   int   // bots seated in a dungeon instance at the end of the window
	Rooms          server.RoomCounts
	SavePeak       int    // local peak during gameplay and logout, or the pending gauge from a single remote scrape
	SaveFailures   uint64 // local failures during the run, or the remote server's cumulative counter
	SaveDrained    bool   // all players left and their writes drained within limits.saveDrain (in-process server only)
	SaveDrainTime  time.Duration
	SaveAvailable  bool
	SQLiteVerified int
	SQLiteExpected int

	Breaches []string
}

func main() {
	wsURL := flag.String("ws", "ws://127.0.0.1:8443", "dedicated server WebSocket URL (ignored with -local)")
	local := flag.Bool("local", false, "start an in-process server (memory store, room cap sized for the bots) and its account service instead of dialing -ws; every bot registers, creates its character and joins with a join token; reports exact tick percentiles and save-queue health")
	localSQLite := flag.Bool("local-sqlite", false, "run -local on a fresh temporary SQLite database and verify each character after reopening it")
	bcryptCost := flag.Int("bcrypt-cost", 0, "with -local, the account service's bcrypt cost (0 uses the production minimum; logins finish before the measured window)")
	clients := flag.Int("clients", 12, "number of concurrent simulated players")
	rooms := flag.Int("rooms", 3, "number of tagged dungeon rooms to distribute clients across (ignored with -hub)")
	hub := flag.Bool("hub", false, "quick-join every client into the open-world hub shards (Room \"\") instead of tagged rooms")
	walk := flag.Bool("walk", false, "bots hold a direction, stop and reverse in a fixed cycle instead of turning every step")
	dungeonShare := flag.Float64("dungeon-share", 0.3, "with -hub, the fraction of bots that leave the hub for their own dungeon instance once seated")
	duration := flag.Duration("duration", 10*time.Second, "load test duration")
	rate := flag.Int("rate", sim.DefaultTickRate, "client input send rate in Hz")
	metricsURL := flag.String("metrics-url", "", "remote server /metrics URL (for example http://127.0.0.1:8081/metrics) to read tick quantiles and save-queue gauges from")
	maxTickP99 := flag.Duration("max-tick-p99", defaultLimits.maxTickP99, "fail when the server room tick p99 exceeds this (0 disables)")
	maxSnapshotP99 := flag.Duration("max-snapshot-p99", defaultLimits.maxSnapshotP99, "fail when the snapshot latency p99 (input sent to the first snapshot acknowledging it) exceeds this (0 disables)")
	maxDisconnects := flag.Int64("max-disconnects", defaultLimits.maxDisconnects, "fail when more seated bots than this disconnect unexpectedly")
	stallAfter := flag.Duration("stall-after", defaultLimits.stallAfter, "count a seated bot as disconnected after this long without fresh world or input progress")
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
		walk:          *walk,
		dungeonShare:  *dungeonShare,
		authURL:       *authURL,
		accountPrefix: *accountPrefix,
		password:      *password,
		bcryptCost:    *bcryptCost,
		metricsURL:    *metricsURL,
		limits:        capacityLimits{maxTickP99: *maxTickP99, maxSnapshotP99: *maxSnapshotP99, maxDisconnects: *maxDisconnects, stallAfter: *stallAfter, saveDrain: defaultLimits.saveDrain},
	}
	var (
		rep loadReport
		err error
	)
	if *localSQLite {
		rep, err = runLocalSQLite(ctx, cfg)
	} else if *local {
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

func printReport(w io.Writer, rep loadReport, cfg loadConfig) {
	fmt.Fprintf(w, "loadtest complete: connected=%d/%d snapshots=%d (min/client=%d, avg-interval=%.1fms) snapshot-bytes=%d (per-peer=%.0f, avg-snapshot=%.0f, deltas=%d) profiles=%d errors=%d\n",
		rep.ClientsConnected, cfg.clients, rep.TotalSnapshots, rep.MinClientSnaps, rep.AvgSnapshotMs, rep.SnapshotBytes, rep.BytesPerPeer, rep.AvgSnapshotBytes, rep.DeltaSnapshots, rep.TotalProfiles, rep.Errors)
	fmt.Fprintf(w, "snapshot latency (input sent to the first snapshot acknowledging it): n=%d p50=%v p95=%v p99=%v max=%v\n", rep.SnapshotLatency.Count, rep.SnapshotLatency.P50, rep.SnapshotLatency.P95, rep.SnapshotLatency.P99, rep.SnapshotLatency.Max)
	fmt.Fprintf(w, "snapshot inter-arrival: n=%d p50=%v p95=%v p99=%v max=%v\n", rep.SnapshotGaps.Count, rep.SnapshotGaps.P50, rep.SnapshotGaps.P95, rep.SnapshotGaps.P99, rep.SnapshotGaps.Max)
	fmt.Fprintf(w, "snapshot receipts: on-input=%d standalone=%d\n", rep.CombinedAcks, rep.StandaloneAcks)
	if rep.Errors != 0 {
		fmt.Fprintf(w, "transport errors: dial=%d step=%d command=%d\n", rep.DialErrors, rep.StepErrors, rep.CommandErrors)
	}
	if rep.JoinRejects > 0 {
		fmt.Fprintf(w, "join rejected: %d bots (first %s)\n", rep.JoinRejects, rep.FirstReject)
	}
	if rep.JoinRetries > 0 {
		fmt.Fprintf(w, "join retries after a busy server: %d\n", rep.JoinRetries)
	}
	if rep.AuthenticatedBots > 0 {
		fmt.Fprintf(w, "bots logged in through the account API with join tokens: %d\n", rep.AuthenticatedBots)
	}
	if rep.TickSource != "" {
		fmt.Fprintf(w, "server room tick (%s): n=%d p50=%v p95=%v p99=%v", rep.TickSource, rep.Tick.Count, rep.Tick.P50, rep.Tick.P95, rep.Tick.P99)
		if rep.TickSource == "in-process" {
			fmt.Fprintf(w, " max=%v", rep.Tick.Max)
		}
		fmt.Fprintf(w, "; snapshot fan-out p99=%v\n", rep.Fanout.P99)
	} else {
		fmt.Fprintf(w, "server room tick: unavailable (use -local or -metrics-url)\n")
	}
	fmt.Fprintf(w, "rooms: hub=%d instance=%d standalone=%d; bots in instances=%d; disconnects=%d\n", rep.Rooms.Hub, rep.Rooms.Instance, rep.Rooms.Standalone, rep.InstanceBots, rep.Disconnects)
	if rep.SaveAvailable && rep.TickSource != "in-process" {
		fmt.Fprintf(w, "save queue (metrics): pending=%d failures total=%d\n", rep.SavePeak, rep.SaveFailures)
	} else if rep.SaveAvailable {
		fmt.Fprintf(w, "save queue: peak pending=%d failures=%d drained=%v\n", rep.SavePeak, rep.SaveFailures, rep.SaveDrained)
		if rep.SaveDrainTime > 0 {
			fmt.Fprintf(w, "logout and save drain: %v\n", rep.SaveDrainTime)
		}
	}
	if rep.SQLiteExpected > 0 {
		fmt.Fprintf(w, "SQLite reopen: verified=%d/%d characters\n", rep.SQLiteVerified, rep.SQLiteExpected)
	}
	fmt.Fprintf(w, "host: %s/%s, %d CPUs, GOMAXPROCS=%d\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.GOMAXPROCS(0))
	for _, b := range rep.Breaches {
		fmt.Fprintf(w, "BREACH: %s\n", b)
	}
}

// countingTransport counts the bytes of every snapshot packet (full or delta-compressed) a session receives, and records when each Input leaves the bot (by sequence number) for the snapshot latency.
type countingTransport struct {
	netplay.Transport
	snapshotBytes  atomic.Int64
	snapshots      atomic.Int64
	deltas         atomic.Int64
	combinedAcks   atomic.Int64
	standaloneAcks atomic.Int64
	inputs         *ackLatency
}

// Send forwards to the wrapped transport and, for an Input it sent, notes the input's sequence number and send time.
func (c *countingTransport) Send(to netplay.PeerID, ch netplay.Channel, payload []byte) error {
	err := c.Transport.Send(to, ch, payload)
	if err != nil || len(payload) == 0 {
		return err
	}
	switch payload[0] {
	case protocol.MsgSnapshotAck:
		c.standaloneAcks.Add(1)
	case protocol.MsgInput:
		if in, derr := protocol.DecodeInput(payload); derr == nil {
			if c.inputs != nil {
				c.inputs.sent(in.Seq, time.Now())
			}
			if in.SnapshotAck != 0 {
				c.combinedAcks.Add(1)
			}
		}
	}
	return nil
}

// maxPendingInputs bounds the inputs ackLatency waits on; in a room larger than protocol.MaxInputAcks a bot may never be acknowledged, and its oldest inputs are dropped instead of piling up.
const maxPendingInputs = 256

// sentInput is one Input a bot sent and has not seen acknowledged yet.
type sentInput struct {
	seq uint32
	at  time.Time
}

// ackLatency measures the end-to-end snapshot latency of one bot: for each Input it sends, the time until the first snapshot whose input acknowledgement (protocol.ExtTagInputAck) covers that input's sequence number arrives. It covers the trip to the server, the wait for the next room tick and snapshot send, and the trip back. Only inputs sent at or after from count.
type ackLatency struct {
	mu      sync.Mutex
	from    time.Time
	pending []sentInput
	samples []time.Duration
}

// sent records that input seq left the bot at at. Sequence numbers only grow, so pending stays sorted.
func (a *ackLatency) sent(seq uint32, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := len(a.pending); n > 0 && seq <= a.pending[n-1].seq {
		return
	}
	if len(a.pending) >= maxPendingInputs {
		a.pending = append(a.pending[:0], a.pending[1:]...)
	}
	a.pending = append(a.pending, sentInput{seq: seq, at: at})
}

// acked records that a snapshot acknowledging every input up to seq arrived at at: each pending input it covers yields one sample.
func (a *ackLatency) acked(seq uint32, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for n < len(a.pending) && a.pending[n].seq <= seq {
		if p := a.pending[n]; !p.at.Before(a.from) {
			a.samples = append(a.samples, at.Sub(p.at))
		}
		n++
	}
	a.pending = append(a.pending[:0], a.pending[n:]...)
}

// forget drops the pending inputs: after a room move the new room acknowledges only inputs it received itself.
func (a *ackLatency) forget() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pending = a.pending[:0]
}

// result returns the samples collected so far.
func (a *ackLatency) result() []time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]time.Duration(nil), a.samples...)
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

// walkStep returns the bot's input for a straight-walk run: 45 steps in one direction, 5 stopped, 10 reversed, repeating, so the server sees consecutive same-direction moves, stop overrides and turns. Even bots walk along X and odd bots along Z so the crowd spread does not funnel into one line.
func walkStep(step, idx int) (float32, float32) {
	var v float32
	switch phase := step % 60; {
	case phase >= 45 && phase < 50:
		return 0, 0
	case phase >= 50:
		v = -0.4
	default:
		v = 0.4
	}
	if idx%2 == 0 {
		return v, 0
	}
	return 0, v
}

// maxJoinRetries is how many times a bot repeats a Join the server answered with "login busy" before counting it as refused.
const maxJoinRetries = 10

// joinRetryDelay is the backoff before a bot's retry-th Join retry: 250 ms doubling up to 4 s, spread over the bots so a refused burst does not come back all at once.
func joinRetryDelay(idx, retry int) time.Duration {
	base := min(250*time.Millisecond<<min(retry, 4), 4*time.Second)
	return base + time.Duration(idx%10)*25*time.Millisecond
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
	if cfg.limits.saveDrain <= 0 {
		cfg.limits.saveDrain = defaultLimits.saveDrain
	}

	var (
		wg             sync.WaitGroup
		connected      atomic.Int64
		totalSnaps     atomic.Int64
		totalProfiles  atomic.Int64
		snapBytes      atomic.Int64
		snapPackets    atomic.Int64
		deltaPackets   atomic.Int64
		combinedAcks   atomic.Int64
		standaloneAcks atomic.Int64
		dialErrors     atomic.Int64
		stepErrors     atomic.Int64
		commandErrors  atomic.Int64
		disconnects    atomic.Int64
		inInstance     atomic.Int64
		clientSnaps    = make([]int64, cfg.clients)
		clientGaps     = make([][]time.Duration, cfg.clients)
		clientLatency  = make([][]time.Duration, cfg.clients)
		joinRejects    atomic.Int64
		joinRetries    atomic.Int64
		rejectOnce     sync.Once
		firstReject    string
	)

	// Bound only local handshakes so a burst of loopback connects cannot exhaust the listener backlog. All bots still play concurrently. Remote runs keep the original connection burst.
	var setupSlots chan struct{}
	if cfg.srv != nil {
		setupSlots = make(chan struct{}, 16)
	}

	// Logins finish before the measured window starts, so bcrypt and API throttling do not eat into the snapshot stats.
	ids := make([]botIdentity, cfg.clients)
	for i := range ids {
		ids[i] = botIdentity{name: fmt.Sprintf("BotPlayer-%d", i), class: uint8(i % 3)}
	}
	authenticated := 0
	if cfg.authURL != "" {
		api := auth.NewClient(cfg.authURL)
		var authErr error
		var errOnce sync.Once
		for i := range ids {
			if setupSlots != nil {
				setupSlots <- struct{}{}
			}
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if setupSlots != nil {
					defer func() { <-setupSlots }()
				}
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
		for _, id := range ids {
			if id.token != "" {
				authenticated++
			}
		}
	}

	stepDur := time.Second / time.Duration(cfg.rate)
	start := time.Now()
	stopAt := start.Add(cfg.duration)
	// The window starts after a warm-up in which the bots connect, load their characters and the dungeon bots move into their instances.
	warmup := min(5*time.Second, cfg.duration/4)
	windowStart := start.Add(warmup)

	rep := loadReport{AuthenticatedBots: authenticated}
	saveCtx, stopSampling := context.WithCancel(ctx)
	samplerDone := make(chan struct{})
	go func() {
		defer close(samplerDone)
		sampleServer(saveCtx, cfg, windowStart, &rep)
	}()

	for i := range cfg.clients {
		if setupSlots != nil {
			setupSlots <- struct{}{}
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()

			ws, err := netplay.DialWebSocket(cfg.wsURL, nil)
			if setupSlots != nil {
				<-setupSlots
			}
			if err != nil {
				dialErrors.Add(1)
				return
			}
			lat := &ackLatency{from: windowStart}
			tr := &countingTransport{Transport: ws, inputs: lat}
			defer func() {
				snapBytes.Add(tr.snapshotBytes.Load())
				snapPackets.Add(tr.snapshots.Load())
				deltaPackets.Add(tr.deltas.Load())
				combinedAcks.Add(tr.combinedAcks.Load())
				standaloneAcks.Add(tr.standaloneAcks.Load())
				clientLatency[idx] = lat.result()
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
			if cfg.verifiedProgress != nil {
				defer func() {
					if p, ok := sess.Profile(); ok {
						cfg.verifiedProgress[idx] = observedProgress(ids[idx].name, ids[idx].class, p)
					}
				}()
			}

			// The bot sends an Input every stepDur and drains the connection every pollEvery in between, so snapshot arrival (inter-arrival gaps and the input-to-acknowledging-snapshot latency) is timed to pollEvery rather than to the input rate.
			ticker := time.NewTicker(pollEvery(stepDur, cfg.poll))
			defer ticker.Stop()

			var (
				lastTick      uint64
				lastRoom      uint64
				lastSnapAt    time.Time
				localSnaps    int64
				countedConn   bool
				countedReject bool
				countedProf   bool
				disconnected  bool
				lastEnter     time.Time
				inDungeon     bool
				gaps          []time.Duration
				seenPackets   int64
				snap          protocol.Snapshot
				haveSnap      bool
				nextSend      = time.Now()
				retryAt       time.Time
				retries       int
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
				if now := time.Now(); now.Before(nextSend) {
					sess.Poll()
				} else {
					nextSend = nextSend.Add(stepDur)
					if nextSend.Before(now) {
						nextSend = now.Add(stepDur)
					}
					stepNum++
					var in protocol.Input
					in.TargetID = sim.BossEntityID
					if cfg.walk {
						in.MoveX, in.MoveZ = walkStep(stepNum, idx)
					} else {
						ang := float64(stepNum)*0.12 + float64(idx)
						in.MoveX = float32(math.Cos(ang)) * 0.4
						in.MoveZ = float32(math.Sin(ang)) * 0.4
					}
					if stepNum%15 == 0 {
						in.CastSlot = uint8((stepNum/15)%4 + 1)
					}
					if err := sess.Step(in); err != nil {
						stepErrors.Add(1)
						if countedConn && !disconnected {
							disconnected = true
							disconnects.Add(1)
						}
						return
					}
				}
				now := time.Now()
				if !countedConn && sess.RoomID() != 0 {
					countedConn = true
					connected.Add(1)
				}
				if !countedConn && !countedReject {
					if rej, ok := sess.JoinRejected(); ok {
						switch {
						case rej.Code == protocol.JoinRejectRateLimited && retries < maxJoinRetries:
							// The server admits a burst of logins a few at a time and asks the rest to come back later; retry after a backoff, as the game client does.
							if retryAt.IsZero() {
								retryAt = now.Add(joinRetryDelay(idx, retries))
								joinRetries.Add(1)
							} else if !now.Before(retryAt) {
								retryAt = time.Time{}
								retries++
								sess.RetryJoin()
							}
						default:
							countedReject = true
							joinRejects.Add(1)
							rejectOnce.Do(func() { firstReject = fmt.Sprintf("%s: code %d %q", ids[idx].name, rej.Code, rej.Reason) })
						}
					}
				}
				if countedConn && !disconnected && sess.WorldStalled(now, cfg.limits.stallAfter, cfg.limits.stallAfter) {
					disconnected = true
					disconnects.Add(1)
				}
				if !countedProf {
					if _, ok := sess.Profile(); ok {
						countedProf = true
						totalProfiles.Add(1)
					}
				}
				// While the server moves the bot between rooms it applies none of its inputs; those inputs are not a snapshot latency.
				if _, moving := sess.Transferring(); moving {
					lat.forget()
				}
				// Decode the newest snapshot only when a snapshot packet arrived since the last look.
				if n := tr.snapshots.Load(); n != seenPackets {
					seenPackets = n
					haveSnap = sess.SnapshotInto(&snap)
					// Ticks restart in every room, so a snapshot from a room the bot just moved into is new even when its tick is lower.
					if haveSnap && (snap.RoomID != lastRoom || snap.Tick > lastTick) {
						if snap.RoomID != lastRoom {
							lat.forget()
						}
						lastTick = snap.Tick
						lastRoom = snap.RoomID
						localSnaps++
						totalSnaps.Add(1)
						if !lastSnapAt.IsZero() && lastSnapAt.After(windowStart) {
							gaps = append(gaps, now.Sub(lastSnapAt))
						}
						lastSnapAt = now
						// A snapshot that does not acknowledge this bot (a room with more players than protocol.MaxInputAcks) leaves its inputs unmeasurable: drop them rather than let a later acknowledgement count the wait as latency.
						acked := false
						if payload, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagInputAck); ok {
							if ack, ok := protocol.InputAckFor(payload, uint32(sess.PeerID())); ok {
								lat.acked(ack.Seq, now)
								acked = true
							}
						}
						if !acked {
							lat.forget()
						}
					}
				}
				ok := haveSnap
				inDungeon = ok && snap.Zone == protocol.ZoneDungeon
				if wantDungeon && countedProf && ok && snap.Zone == protocol.ZoneHub && now.Sub(lastEnter) >= enterRetry {
					if _, moving := sess.Transferring(); !moving {
						lastEnter = now
						if err := sess.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
							commandErrors.Add(1)
						}
					}
				}
			}
		}(i)
	}

	wg.Wait()
	disconnectedAt := time.Now()
	if cfg.srv != nil {
		rep.Rooms = cfg.srv.RoomCounts()
	}
	stopSampling()
	<-samplerDone
	if cfg.srv != nil && rep.SaveAvailable {
		waitDrained(ctx, cfg.srv, &rep, disconnectedAt, cfg.limits.saveDrain)
	}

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

	var allGaps, allLatency []time.Duration
	for _, g := range clientGaps {
		allGaps = append(allGaps, g...)
	}
	for _, l := range clientLatency {
		allLatency = append(allLatency, l...)
	}
	rep.SnapshotLatency = summarize(allLatency)
	rep.JoinRejects = int(joinRejects.Load())
	rep.JoinRetries = int(joinRetries.Load())
	rep.FirstReject = firstReject

	rep.ClientsConnected = int(connected.Load())
	rep.TotalSnapshots = totalSnaps.Load()
	rep.TotalProfiles = totalProfiles.Load()
	rep.MinClientSnaps = minSnaps
	rep.AvgSnapshotMs = avgMs
	rep.SnapshotBytes = snapBytes.Load()
	rep.DeltaSnapshots = deltaPackets.Load()
	rep.CombinedAcks = combinedAcks.Load()
	rep.StandaloneAcks = standaloneAcks.Load()
	rep.DialErrors = dialErrors.Load()
	rep.StepErrors = stepErrors.Load()
	rep.CommandErrors = commandErrors.Load()
	rep.Errors = rep.DialErrors + rep.StepErrors + rep.CommandErrors
	rep.Disconnects = disconnects.Load()
	rep.InstanceBots = int(inInstance.Load())
	rep.SnapshotGaps = summarize(allGaps)
	if rep.ClientsConnected > 0 {
		rep.BytesPerPeer = float64(rep.SnapshotBytes) / float64(rep.ClientsConnected)
	}
	if n := snapPackets.Load(); n > 0 {
		rep.AvgSnapshotBytes = float64(rep.SnapshotBytes) / float64(n)
	}

	if cfg.srv == nil && cfg.metricsURL != "" {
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

// A client closing its socket precedes the room's next tick. The room enqueues the final save before releasing its seat, so read the seat count before sampling the queue.
func waitDrained(ctx context.Context, srv *server.Server, rep *loadReport, start time.Time, limit time.Duration) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		online := srv.PlayersOnline()
		st := srv.SaveQueue().Stats()
		rep.SavePeak = max(rep.SavePeak, st.Pending)
		rep.SaveFailures = st.Failures
		rep.SaveDrainTime = time.Since(start)
		if rep.SaveDrainTime > limit {
			return
		}
		if online == 0 && st.Pending == 0 && st.InFlight == 0 {
			rep.SaveDrained = true
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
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
	if l.maxSnapshotP99 > 0 && rep.SnapshotLatency.Count > 0 && rep.SnapshotLatency.P99 > l.maxSnapshotP99 {
		out = append(out, fmt.Sprintf("snapshot latency p99 %v exceeds %v", rep.SnapshotLatency.P99, l.maxSnapshotP99))
	}
	if rep.Disconnects > l.maxDisconnects {
		out = append(out, fmt.Sprintf("%d seated bots disconnected unexpectedly (limit %d)", rep.Disconnects, l.maxDisconnects))
	}
	if rep.SaveAvailable {
		if rep.SaveFailures > 0 {
			out = append(out, fmt.Sprintf("%d save-queue writes failed", rep.SaveFailures))
		}
		if cfg.srv != nil && !rep.SaveDrained {
			out = append(out, fmt.Sprintf("logout and save queue drain exceeded %v", l.saveDrain))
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
