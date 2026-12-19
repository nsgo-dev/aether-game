package main

import (
	"context"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A player reports a friend for abusive chat from the friend row's report menu; the server files the report with the friend's chat lines it logged.
func TestReportPlayerFromFriendRowMenu(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	ops.ResetReports()
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{RoomCapacity: 5, TickRate: sim.DefaultTickRate, StartInHub: true, Store: progression.NewMemoryStore(), HostStep: 2 * time.Millisecond, Ops: ops})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{name: "Reporter", room: "report-room", startInHub: true, ephemeralSave: true, transport: lb.Dial(), serverPeer: lb.LocalID()})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	peer := dialTestPeer(t, lb, "report-room", "Troll", 1)
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			_ = peer.Step(protocol.Input{})
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool { return state.hasSnap && state.profileSig.Get() != nil && peer.HasSnapshot() }, "both characters seated")
	_ = peer.SendChat("/friend add Reporter")
	waitFor(func() bool { return len(state.profileSig.Get().FriendRequests) == 1 }, "friend request")
	app.Press("id:dock-social")
	app.Advance(time.Second / 30)
	app.Press("id:friend-sub-1")
	app.Advance(time.Second / 30)
	app.Press("id:friend-req-accept-0")
	app.Press("id:friend-sub-0")
	waitFor(func() bool { return app.Exists("id:friend-0-report") }, "report action on the friend row")

	_ = peer.SendChat("you are terrible")
	waitFor(func() bool { return len(ops.ChatLog("Troll")) == 1 }, "the friend's chat line logged by the server")

	app.Press("id:friend-0-report")
	waitFor(func() bool { return app.Exists("id:friend-0-report-chat") }, "report categories")
	if !app.Exists("id:friend-0-report-cheating") || !app.Exists("id:friend-0-report-name") || app.Exists("id:friend-block-0") {
		t.Fatal("the report menu must list chat, cheating and name and replace the row's other actions")
	}
	app.Press("id:friend-0-report-chat")
	var rep progression.ReportRecord
	waitFor(func() bool {
		list, _, _ := ops.ListReports("", 0, 5)
		if len(list) == 1 {
			rep = list[0]
			return true
		}
		return false
	}, "report filed")
	if rep.Reporter != "Reporter" || rep.Target != "Troll" || rep.Category != "chat" || len(rep.ChatLog) != 1 || rep.ChatLog[0].Text != "you are terrible" {
		t.Fatalf("report = %+v", rep)
	}
	waitFor(func() bool { return !app.Exists("id:friend-0-report-chat") && app.Exists("id:friend-0-report") }, "menu closed after filing")
}
