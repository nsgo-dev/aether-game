//go:build !js

// Command loadtest drives N concurrent headless MMORPG clients against a live dedicated server over WebSocket, either spread across tagged dungeon rooms or quick-joined into the open-world hub shards, and reports authoritative snapshot throughput, size and latency stats. Against a server with -auth-secret, -auth-url logs every bot into its own account (registering it when missing) and joins with that account's character.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

type loadConfig struct {
	wsURL    string
	clients  int
	rooms    int
	duration time.Duration
	rate     int
	// hub quick-joins every bot (Room "") so a StartInHub server seats them in open-world hub shards instead of tagged rooms.
	hub bool
	// authURL is the account API base URL; empty joins anonymously.
	authURL       string
	accountPrefix string
	password      string
}

type loadReport struct {
	ClientsConnected int
	TotalSnapshots   int64
	TotalProfiles    int64
	MinClientSnaps   int64
	AvgSnapshotMs    float64
	// SnapshotBytes is the total size of every snapshot packet the bots received; BytesPerPeer and AvgSnapshotBytes divide it by connected bots and by received snapshot packets.
	SnapshotBytes    int64
	BytesPerPeer     float64
	AvgSnapshotBytes float64
	Errors           int64
}

func main() {
	wsURL := flag.String("ws", "ws://127.0.0.1:8443", "dedicated server WebSocket URL")
	clients := flag.Int("clients", 12, "number of concurrent simulated players")
	rooms := flag.Int("rooms", 3, "number of tagged dungeon rooms to distribute clients across (ignored with -hub)")
	hub := flag.Bool("hub", false, "quick-join every client into the open-world hub shards (Room \"\") instead of tagged rooms")
	duration := flag.Duration("duration", 10*time.Second, "load test duration")
	rate := flag.Int("rate", sim.DefaultTickRate, "client input send rate in Hz")
	authURL := flag.String("auth-url", "", "account API base URL (for example http://127.0.0.1:8445) of a server with -auth-secret; empty joins anonymously. The API throttles logins per client IP, so raise its limit or expect slow logins for many clients")
	accountPrefix := flag.String("account-prefix", "loadbot", "account and character name prefix with -auth-url; client i uses <prefix><i>")
	password := flag.String("password", "loadbot-password", "password of every load-test account with -auth-url (at least 8 bytes)")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *duration+2*time.Minute)
	defer cancel()

	rep, err := runLoadtest(ctx, loadConfig{
		wsURL:         *wsURL,
		clients:       *clients,
		rooms:         *rooms,
		duration:      *duration,
		rate:          *rate,
		hub:           *hub,
		authURL:       *authURL,
		accountPrefix: *accountPrefix,
		password:      *password,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "loadtest failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("loadtest complete: connected=%d/%d snapshots=%d (min/client=%d, avg-interval=%.1fms) snapshot-bytes=%d (per-peer=%.0f, avg-snapshot=%.0f) profiles=%d errors=%d\n",
		rep.ClientsConnected, *clients, rep.TotalSnapshots, rep.MinClientSnaps, rep.AvgSnapshotMs, rep.SnapshotBytes, rep.BytesPerPeer, rep.AvgSnapshotBytes, rep.TotalProfiles, rep.Errors)
	if rep.Errors > 0 || rep.ClientsConnected < *clients {
		os.Exit(1)
	}
}

// countingTransport counts the bytes of every snapshot packet a session receives.
type countingTransport struct {
	netplay.Transport
	snapshotBytes atomic.Int64
	snapshots     atomic.Int64
}

func (c *countingTransport) Recv() (netplay.Packet, bool) {
	pkt, ok := c.Transport.Recv()
	if ok && len(pkt.Payload) > 0 && pkt.Payload[0] == protocol.MsgSnapshot {
		c.snapshotBytes.Add(int64(len(pkt.Payload)))
		c.snapshots.Add(1)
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

	var (
		wg            sync.WaitGroup
		connected     atomic.Int64
		totalSnaps    atomic.Int64
		totalProfiles atomic.Int64
		snapBytes     atomic.Int64
		snapPackets   atomic.Int64
		errCount      atomic.Int64
		clientSnaps   = make([]int64, cfg.clients)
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
	stopAt := time.Now().Add(cfg.duration)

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
			}()
			roomTag := fmt.Sprintf("load-%d", idx%cfg.rooms)
			if cfg.hub {
				roomTag = ""
			}
			sess := client.NewSession(tr, 1, client.Options{
				Room:      roomTag,
				Name:      ids[idx].name,
				Class:     ids[idx].class,
				AuthToken: ids[idx].token,
			})
			defer sess.Close()

			ticker := time.NewTicker(stepDur)
			defer ticker.Stop()

			var lastTick uint64
			var localSnaps int64
			var countedConn bool
			var countedProf bool
			stepNum := 0

			for time.Now().Before(stopAt) {
				select {
				case <-ctx.Done():
					clientSnaps[idx] = localSnaps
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
					break
				}
				if !countedConn && sess.RoomID() != 0 {
					countedConn = true
					connected.Add(1)
				}
				if !countedProf {
					if _, ok := sess.Profile(); ok {
						countedProf = true
						totalProfiles.Add(1)
					}
				}
				if snap, ok := sess.Snapshot(); ok && snap.Tick > lastTick {
					lastTick = snap.Tick
					localSnaps++
					totalSnaps.Add(1)
				}
			}
			clientSnaps[idx] = localSnaps
		}(i)
	}

	wg.Wait()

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

	rep := loadReport{
		ClientsConnected: int(connected.Load()),
		TotalSnapshots:   totalSnaps.Load(),
		TotalProfiles:    totalProfiles.Load(),
		MinClientSnaps:   minSnaps,
		AvgSnapshotMs:    avgMs,
		SnapshotBytes:    snapBytes.Load(),
		Errors:           errCount.Load(),
	}
	if rep.ClientsConnected > 0 {
		rep.BytesPerPeer = float64(rep.SnapshotBytes) / float64(rep.ClientsConnected)
	}
	if n := snapPackets.Load(); n > 0 {
		rep.AvgSnapshotBytes = float64(rep.SnapshotBytes) / float64(n)
	}
	return rep, nil
}
