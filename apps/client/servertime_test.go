package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestResetCountdownsFollowTheServerClockNotTheLocalOne runs a server whose clock is 3 days 5 hours ahead of this machine and checks the raid lockout reset, the PvP season line and the daily node refresh countdown all read the server's clock: the displayed text matches the server time and not the (skewed) local one.
func TestResetCountdownsFollowTheServerClockNotTheLocalOne(t *testing.T) {
	const skew = 77 * time.Hour
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{RoomCapacity: 5, TickRate: sim.DefaultTickRate, StartInHub: true, Store: progression.NewMemoryStore(), HostStep: 2 * time.Millisecond, Now: func() time.Time { return time.Now().Add(skew) }})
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
		state, node = newApp(cx, appOptions{name: "Chrono", room: "clock-room", startInHub: true, ephemeralSave: true, transport: lb.Dial(), serverPeer: lb.LocalID()})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(msg)
	}
	waitFor(func() bool {
		if state.session == nil {
			return false
		}
		off, ok := state.session.ServerOffset()
		return ok && off > skew-time.Minute && off < skew+time.Minute
	}, "the session never learned the server's clock offset")
	if d := state.serverTick().Sub(time.Now().Add(skew)); d < -3*time.Second || d > 3*time.Second {
		t.Fatalf("serverTick is %v off the skewed server clock", d)
	}

	state.lfgOpen.Set(true)
	state.lfgTab.Set(3)
	textOf := func(id string) (string, bool) {
		vs := app.Query("id:" + id)
		if len(vs) != 1 {
			return "", false
		}
		return vs[0].Text, true
	}
	waitFor(func() bool {
		s, ok := textOf("raid-lockout-reset")
		return ok && strings.HasSuffix(s, lockoutResetCountdown(state.serverTick()))
	}, "the raid lockout countdown must follow the server clock")
	if n := app.Find("id:raid-lockout-reset"); strings.HasSuffix(n.Text, lockoutResetCountdown(time.Now())) {
		t.Fatalf("the raid lockout countdown %q still follows the local clock", n.Text)
	}
	state.lfgOpen.Set(false)

	state.realmOpen.Set(true)
	state.realmTab.Set(0)
	waitFor(func() bool {
		s, ok := textOf("realm-pvp-season")
		return ok && s == pvpSeasonLine(state.serverTick())
	}, "the PvP season line must follow the server clock")
	state.realmOpen.Set(false)

	srvNow := state.serverTick()
	if got, want := formatTimeLeft(nextDailyReset(srvNow), srvNow), formatTimeLeft(nextDailyReset(time.Now()), time.Now()); got == want {
		t.Fatalf("a 77 hour skew must move the daily refresh countdown: both read %q", got)
	}
}

// TestNextDailyResetIsTheNextUTCMidnight pins the daily node refresh countdown to the server's UTC day rollover (progression.DailyCycleKey).
func TestNextDailyResetIsTheNextUTCMidnight(t *testing.T) {
	now := time.Date(2027, 3, 4, 22, 15, 0, 0, time.FixedZone("UTC+9", 9*3600))
	if got, want := nextDailyReset(now), time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC).Add(24*time.Hour); !got.Equal(want) {
		t.Fatalf("next reset %v, want %v", got, want)
	}
	if got := formatTimeLeft(nextDailyReset(now), now); got != "10 小时 45 分" {
		t.Fatalf("countdown %q", got)
	}
	if progression.DailyCycleKey(nextDailyReset(now)) == progression.DailyCycleKey(now) {
		t.Fatal("the reset must land on the next UTC day key")
	}
}

// localClockAllowlist lists the panel and HUD lines that may read the local clock: input timing (double-click windows, two-press confirmations), banner durations, dialogue auto-advance and the paperdoll animation frame. None of them shows a reset or expiry time.
var localClockAllowlist = map[string][]string{
	"bag_panel.go":       {"now := time.Now()"},
	"quest_panel.go":     {"a.phaseBannerUntil = time.Now()"},
	"economy_tabs.go":    {"a.mailDeleteArm.press(", "a.mailDeleteArm.armed("},
	"character_panel.go": {"pd.draw(frame,"},
	"dialogue_panel.go":  {"a.dlgAutoLast = time.Now()"},
}

var localClockCall = regexp.MustCompile(`\btime\.(?:Now|Since|Until)\(`)

// TestPanelsAndHUDDoNotReadTheLocalClockForTimers fails when a panel or HUD file reads time.Now / time.Since / time.Until outside the allowlisted frame-delta and input-timing uses, so every reset and expiry display goes through serverNow / serverTick.
func TestPanelsAndHUDDoNotReadTheLocalClockForTimers(t *testing.T) {
	var files []string
	for _, pattern := range []string{"*_panel.go", "*_tabs.go", "hud.go", "buff_hud.go", "death_prompt.go", "tutorial_hud.go", "core_loop_ui.go", "ui_addons.go", "help_locale.go", "gamepad_focus.go", "glyphs.go"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			if !strings.HasSuffix(m, "_test.go") {
				files = append(files, m)
			}
		}
	}
	if len(files) < 25 {
		t.Fatalf("only %d panel/HUD files found", len(files))
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !localClockCall.MatchString(line) {
				continue
			}
			allowed := false
			for _, ok := range localClockAllowlist[f] {
				if strings.Contains(line, ok) {
					allowed = true
					break
				}
			}
			if !allowed {
				t.Errorf("%s:%d reads the local clock; reset and expiry displays must use a.serverNow() or a.serverTick(): %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
