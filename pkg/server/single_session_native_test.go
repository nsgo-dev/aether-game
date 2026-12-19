//go:build !js

package server_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func seedGold(t *testing.T, store progression.Store, name string, class uint8, gold int) {
	t.Helper()
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	prof, err := progression.NewProfile(bundle, name, class)
	if err != nil {
		t.Fatal(err)
	}
	prof.Gold = gold
	if err := store.Save(prof.Snapshot()); err != nil {
		t.Fatal(err)
	}
}

func storedGoldOf(t *testing.T, store progression.Store, name string) int {
	t.Helper()
	snap, ok, err := store.Load(name)
	if err != nil || !ok {
		t.Fatalf("load %s: ok=%v err=%v", name, ok, err)
	}
	return snap.Gold
}

// One character can never be played by two sessions, whatever transport and Server they come through. The policy is reject-new (docs/architecture/server-runtime.md): while a session holds the character, a second login is refused with JoinRejectNameOnline and the first session plays on untouched. When the first session ends, its trade in flight is cancelled on both sides, its character saved, and of two logins racing for it exactly one wins; gold is neither lost nor duplicated.
func TestOneSessionPerCharacterAcrossTransports(t *testing.T) {
	store := progression.NewMemoryStore()
	seedGold(t, store, "Amber", 2, 1000)
	seedGold(t, store, "Bennett", 1, 100)
	saves := progression.NewSaveQueue(store)
	locks := server.NewNameLocks()
	chat := server.NewChatHub()
	ops := sim.NewLiveOpsHub()

	// Server 1: in-process loopback. Server 2: WebSocket. Both share the character store, the name locks and the live-ops/social hub, as cmd/server wires them.
	_, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour, Store: saves, NameLocks: locks, Chat: chat, Ops: ops})
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()
	wsSrv := server.New(ws, server.Config{TickRate: sim.DefaultTickRate, HostStep: 2 * time.Millisecond, StartInHub: true, EmptyTimeout: time.Hour, Store: saves, NameLocks: locks, Chat: chat, Ops: ops})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- wsSrv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	wsURL := fmt.Sprintf("ws://%s", ws.Addr())
	dialWS := func() *client.Session {
		tr, err := netplay.DialWebSocket(wsURL, nil)
		if err != nil {
			t.Fatalf("DialWebSocket: %v", err)
		}
		return client.NewSession(tr, 1, client.Options{Name: "Amber", Class: 2})
	}

	amberTr := lb.Dial()
	amber := client.NewSession(amberTr, lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	defer amber.Close()
	defer bennett.Close()
	stepUntil(t, "both seated", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, amber, bennett)
	room := amber.RoomID()

	// Amber and Bennett open a direct trade; Amber puts 200 gold on the table and locks it.
	// Whichever open the world handles first is the request and the other accepts it.
	open := protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActOpenPartnerBase + uint8(len(sim.CrossRealmTraders))}
	_ = amber.SendCommand(open)
	_ = bennett.SendCommand(open)
	stepUntil(t, "trade open", func() bool {
		prof, ok := bennett.Profile()
		return ok && prof.Economy != nil && prof.Economy.Trade != nil
	}, amber, bennett)
	_ = amber.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddGold200})
	_ = amber.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActLock})
	stepUntil(t, "trade open with Amber's 200 gold", func() bool {
		prof, ok := bennett.Profile()
		return ok && prof.Economy != nil && prof.Economy.Trade != nil && prof.Economy.Trade.PartnerGold == 200
	}, amber, bennett)

	// Two more logins for Amber race in, one over WebSocket to the other Server and one over loopback: both are refused, and the first session keeps playing.
	contenders := []*client.Session{dialWS(), client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})}
	for _, c := range contenders {
		defer c.Close()
	}
	stepUntil(t, "contenders answered", func() bool {
		for _, c := range contenders {
			if _, ok := c.JoinRejected(); !ok && !c.HasSnapshot() {
				return false
			}
		}
		return true
	}, append([]*client.Session{amber, bennett}, contenders...)...)
	for i, c := range contenders {
		rej, rejected := c.JoinRejected()
		if c.HasSnapshot() || !rejected || rej.Code != protocol.JoinRejectNameOnline {
			t.Fatalf("contender %d: seated=%v reject=%+v, want refused as already online", i, c.HasSnapshot(), rej)
		}
	}
	if amber.RoomID() != room {
		t.Fatalf("the first session moved to room %d", amber.RoomID())
	}
	snap, _ := amber.Snapshot()
	tick := snap.Tick
	stepUntil(t, "first session still live", func() bool {
		snap, ok := amber.Snapshot()
		return ok && snap.RoomID == room && snap.Tick > tick+5
	}, amber, bennett)

	// The first session ends: the trade it had in flight is cancelled for Bennett, and nothing changed hands.
	lb.Disconnect(amberTr.LocalID())
	stepUntil(t, "trade cancelled for Bennett", func() bool {
		prof, ok := bennett.Profile()
		return ok && (prof.Economy == nil || prof.Economy.Trade == nil)
	}, bennett)

	// Two new logins race for the character again: exactly one wins once the old session is saved, the other stays refused.
	racers := []*client.Session{dialWS(), client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})}
	for _, r := range racers {
		defer r.Close()
	}
	winner := -1
	var lastRetry time.Time
	stepUntil(t, "one racer seated", func() bool {
		for i, r := range racers {
			if r.HasSnapshot() {
				winner = i
				return true
			}
		}
		if time.Since(lastRetry) > 150*time.Millisecond {
			lastRetry = time.Now()
			for _, r := range racers {
				if rej, ok := r.JoinRejected(); ok && rej.Code == protocol.JoinRejectNameOnline {
					r.RetryJoin()
				}
			}
		}
		return false
	}, append(racers, bennett)...)
	loser := racers[1-winner]
	for range 50 {
		_ = loser.Step(protocol.Input{})
		_ = racers[winner].Step(protocol.Input{})
		_ = bennett.Step(protocol.Input{})
		time.Sleep(4 * time.Millisecond)
		if loser.HasSnapshot() {
			t.Fatal("two sessions are playing Amber at once")
		}
	}
	if rej, ok := loser.JoinRejected(); !ok || rej.Code != protocol.JoinRejectNameOnline {
		t.Fatalf("losing racer: rejected=%v %+v, want refused as already online", ok, rej)
	}
	stepUntil(t, "winner's profile", func() bool {
		prof, ok := racers[winner].Profile()
		return ok && prof.Gold == 1000
	}, racers[winner], bennett)
	if err := saves.Flush(); err != nil {
		t.Fatal(err)
	}
	if a, b := storedGoldOf(t, store, "Amber"), storedGoldOf(t, store, "Bennett"); a != 1000 || b != 100 {
		t.Fatalf("stored gold Amber=%d Bennett=%d, want 1000 and 100 (nothing duplicated or lost)", a, b)
	}
}
