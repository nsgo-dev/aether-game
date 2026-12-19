package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestLocalTransportClosedStopsStaleWorld(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "local-disconnect", name: "Traveler", startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	waitApp(t, app, "local snapshot", func() bool { return state.hasSnap })
	if err := state.session.Close(); err != nil {
		t.Fatal(err)
	}
	app.Advance(time.Second / 15)
	if state.session != nil || !state.inLobby.Get() || state.entryStage.Get() != entryChars || state.lobbyError.Get() == "" {
		t.Fatal("closed local session left a playable stale world")
	}
}

// The redial schedule is 1, 2, 4, 8, 16 s and then every 30 s, and it keeps going for well over two minutes (the full server seat hold).
func TestReconnectScheduleBacksOffToThirtySecondsForFiveMinutes(t *testing.T) {
	sched := reconnectSchedule()
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second}
	if len(sched) < len(want) {
		t.Fatalf("schedule too short: %v", sched)
	}
	var total time.Duration
	for i, d := range sched {
		if i < len(want) && d != want[i] {
			t.Fatalf("delay %d = %v, want %v", i, d, want[i])
		}
		if d > reconnectMaxDelay {
			t.Fatalf("delay %d = %v exceeds the 30 s cap", i, d)
		}
		total += d
	}
	if total < 2*time.Minute || total > reconnectWindow {
		t.Fatalf("schedule covers %v, want between 2 min and %v", total, reconnectWindow)
	}
}

// A dropped connection shows the full-screen overlay with the attempt and countdown, keeps retrying past two minutes, and only gives up once the five-minute window is over.
func TestReconnectOverlayRetriesThroughTheWindowThenGivesUp(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "reconnect-ui-room", name: "Drop", classIdx: 0, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 800), nsgotest.NoGPU())
	app.Advance(time.Second / 30)

	state.reconnect.url = "ws://127.0.0.1:1/unreachable"
	t0 := time.Now()
	state.beginReconnect(t0)
	app.Settle()
	if app.Find("id:reconnect-overlay") == nil {
		t.Fatal("no full-screen reconnect overlay after the drop")
	}
	if got := app.Find("id:reconnect-detail").Text; got != "1 秒后进行第 1 次重连" {
		t.Fatalf("detail = %q", got)
	}
	if got := app.Find("id:reconnect-lost").Text; !strings.Contains(got, "5:00") {
		t.Fatalf("lost line = %q, want the remaining 5:00 hold", got)
	}

	// Failed attempts back off; two and a half minutes in the client is still retrying.
	now := t0
	for i, d := range reconnectSchedule() {
		now = now.Add(d)
		if now.Sub(t0) > 150*time.Second {
			break
		}
		state.reconnect.attempts = i + 1
		state.scheduleReconnect(now)
		if !state.reconnect.active || state.inLobby.Get() {
			t.Fatalf("gave up after %v", now.Sub(t0))
		}
	}
	if now.Sub(t0) < 2*time.Minute {
		t.Fatalf("only simulated %v", now.Sub(t0))
	}
	// Read the overlay model directly: a frame would re-tick the countdown against the wall clock rather than the simulated time.
	if got := state.reconnectView.GetUntracked(); !got.Active || !strings.Contains(got.Detail, "30 秒后") {
		t.Fatalf("late overlay = %+v, want the 30 s capped delay", got)
	}

	state.scheduleReconnect(t0.Add(reconnectWindow))
	app.Settle()
	if state.reconnect.active || !state.inLobby.Get() || !strings.Contains(state.lobbyError.Get(), "5 分钟") {
		t.Fatalf("after the window: active=%v inLobby=%v err=%q", state.reconnect.active, state.inLobby.Get(), state.lobbyError.Get())
	}
	if app.Exists("id:reconnect-overlay") {
		t.Fatal("overlay still shown after giving up")
	}
}

func TestReconnectStatusTextIsLocalized(t *testing.T) {
	restoreGlobals(t)
	now := time.Now()
	r := reconnectState{lostAt: now.Add(-75 * time.Second), nextAt: now.Add(4 * time.Second), attempts: 3}
	if got := r.reconnectStatusText(now); got != "4 秒后进行第 4 次重连" {
		t.Fatalf("zh wait = %q", got)
	}
	if got := r.reconnectLostText(now); got != "已断开 1:15 · 角色、队伍与进度将在服务器保留 3:45" {
		t.Fatalf("zh lost = %q", got)
	}
	setCurrentLocale(localeEn)
	if got := r.reconnectStatusText(now); got != "Reconnect attempt 4 in 4 s" {
		t.Fatalf("en wait = %q", got)
	}
	r.phase = reconnectPhaseDial
	if got := r.reconnectStatusText(now); got != "Reconnect attempt 3..." {
		t.Fatalf("en dial = %q", got)
	}
}

func TestReconnectBackoffIsExponentialAndCapped(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	for attempts, w := range want {
		if got := reconnectBackoff(attempts); got != w {
			t.Fatalf("reconnectBackoff(%d) = %v, want %v", attempts, got, w)
		}
	}
	if got := reconnectBackoff(-1); got != time.Second {
		t.Fatalf("reconnectBackoff(-1) = %v, want 1s", got)
	}
}

type closeTrackingTransport struct {
	netplay.Transport
	closed chan struct{}
}

func (c *closeTrackingTransport) Close() error {
	close(c.closed)
	return nil
}

func TestReconnectAbandonedDialClosesLateConnection(t *testing.T) {
	ch := make(chan dialResult, 1)
	r := reconnectState{url: "ws://example.invalid", active: true, attempts: 3, dial: ch}
	r.reset()
	if r.dial != nil || r.active || r.attempts != 0 || r.url != "" {
		t.Fatalf("reset must clear all reconnect state, got %+v", r)
	}
	late := &closeTrackingTransport{closed: make(chan struct{})}
	ch <- dialResult{tr: late}
	select {
	case <-late.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("a connection completing after the dial was abandoned must be closed")
	}
}

func TestReconnectFinishClearsAttemptsOnlyWhenCalled(t *testing.T) {
	r := reconnectState{url: "ws://example.invalid", active: true, attempts: 5, retryAt: time.Now()}
	r.finish()
	if r.active || r.attempts != 0 || !r.retryAt.IsZero() || r.url == "" {
		t.Fatalf("finish must end recovery but keep the redial target, got %+v", r)
	}
}
