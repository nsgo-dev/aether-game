//go:build !js

// Command loadtest drives N concurrent headless MMORPG clients against a live
// dedicated server over WebSocket, distributing players across dungeon rooms
// and reporting authoritative snapshot throughput and latency stats.
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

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
}

type loadReport struct {
	ClientsConnected int
	TotalSnapshots   int64
	TotalProfiles    int64
	MinClientSnaps   int64
	AvgSnapshotMs    float64
	Errors           int64
}

func main() {
	wsURL := flag.String("ws", "ws://127.0.0.1:8443", "dedicated server WebSocket URL")
	clients := flag.Int("clients", 12, "number of concurrent simulated players")
	rooms := flag.Int("rooms", 3, "number of dungeon rooms to distribute clients across")
	duration := flag.Duration("duration", 10*time.Second, "load test duration")
	rate := flag.Int("rate", sim.DefaultTickRate, "client input send rate in Hz")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *duration+10*time.Second)
	defer cancel()

	rep, err := runLoadtest(ctx, loadConfig{
		wsURL:    *wsURL,
		clients:  *clients,
		rooms:    *rooms,
		duration: *duration,
		rate:     *rate,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "loadtest failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("loadtest complete: connected=%d/%d snapshots=%d (min/client=%d, avg-interval=%.1fms) profiles=%d errors=%d\n",
		rep.ClientsConnected, *clients, rep.TotalSnapshots, rep.MinClientSnaps, rep.AvgSnapshotMs, rep.TotalProfiles, rep.Errors)
	if rep.Errors > 0 || rep.ClientsConnected < *clients {
		os.Exit(1)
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
		errCount      atomic.Int64
		clientSnaps   = make([]int64, cfg.clients)
	)

	stepDur := time.Second / time.Duration(cfg.rate)
	stopAt := time.Now().Add(cfg.duration)

	for i := range cfg.clients {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()

			tr, err := netplay.DialWebSocket(cfg.wsURL, nil)
			if err != nil {
				errCount.Add(1)
				return
			}
			roomTag := fmt.Sprintf("load-%d", idx%cfg.rooms)
			sess := client.NewSession(tr, 1, client.Options{
				Room:  roomTag,
				Name:  fmt.Sprintf("BotPlayer-%d", idx),
				Class: uint8(idx % 3),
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

	return loadReport{
		ClientsConnected: int(connected.Load()),
		TotalSnapshots:   totalSnaps.Load(),
		TotalProfiles:    totalProfiles.Load(),
		MinClientSnaps:   minSnaps,
		AvgSnapshotMs:    avgMs,
		Errors:           errCount.Load(),
	}, nil
}
