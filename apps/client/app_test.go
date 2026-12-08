package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestClientRunsEmbeddedAuthoritativeDungeonWithAITrinity(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:     "test-spire",
			name:     "Lumine",
			classIdx: 2, // Arcanist; server spawns Tank AI + Healer AI
			fillBots: true,
		})
		return node
	}, nsgotest.Size(640, 400), nsgotest.NoGPU())

	const step = time.Second / 30
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if snap, ok := state.session.Snapshot(); ok && snap.Tick >= 2 && len(snap.Players) == 3 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	snap, ok := state.session.Snapshot()
	if !ok || len(snap.Players) != 3 {
		t.Fatalf("expected 3-role trinity party (1 human + 2 AI): ok=%v players=%d", ok, len(snap.Players))
	}
	startHP := snap.Boss.HP

	// Cast slot 2 (Solar Burn, instant) and verify authoritative boss HP drops.
	app.KeyDown("2")
	app.Advance(step)
	app.KeyUp("2")

	damaged := false
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if cur, ok := state.session.Snapshot(); ok && cur.Boss.HP < startHP {
			damaged = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !damaged {
		cur, _ := state.session.Snapshot()
		t.Fatalf("expected boss HP to drop during trinity combat: start=%d cur=%d", startHP, cur.Boss.HP)
	}
}

func TestClientRenders3DToonTrinityScene(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:     "render-spire",
			name:     "Vanguard",
			classIdx: 0,
			fillBots: true,
		})
		return node
	}, nsgotest.Size(96, 60), nsgotest.ManualFrames())

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if snap, ok := state.session.Snapshot(); ok && len(snap.Players) == 3 && state.renderer.frames > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if !state.renderer.ready() || state.renderer.frames == 0 {
		t.Fatalf("toon renderer did not draw: ready=%v frames=%d status=%q",
			state.renderer.ready(), state.renderer.frames, state.gpuStatus.Get())
	}
	if status := state.gpuStatus.Get(); status != "" {
		t.Fatalf("unexpected GPU status error: %s", status)
	}

	img, err := app.GPUReadPixels("id:aether-gpu")
	if err != nil {
		t.Fatalf("GPUReadPixels: %v", err)
	}
	sr, sg, sb, _ := skyColor.Components()
	sky := [3]int{int(sr * 255), int(sg * 255), int(sb * 255)}
	nonSky := 0
	colors := make(map[[3]uint8]struct{})
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			colors[[3]uint8{c.R, c.G, c.B}] = struct{}{}
			dr := absInt(int(c.R) - sky[0])
			dg := absInt(int(c.G) - sky[1])
			db := absInt(int(c.B) - sky[2])
			if dr+dg+db > 24 {
				nonSky++
			}
		}
	}
	if nonSky == 0 || len(colors) < 10 {
		t.Fatalf("rendered toon trinity frame looks empty: nonSky=%d distinctColors=%d", nonSky, len(colors))
	}
}

func TestClientHubToDungeonAndProfileSync(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:       "hub-test",
			name:       "Aether",
			classIdx:   2,
			fillBots:   true,
			startInHub: true,
		})
		return node
	}, nsgotest.Size(640, 400), nsgotest.NoGPU())

	const step = time.Second / 30
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if snap, ok := state.session.Snapshot(); ok && snap.Zone == protocol.ZoneHub && len(snap.Players) == 1 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	snap, ok := state.session.Snapshot()
	if !ok || snap.Zone != protocol.ZoneHub {
		t.Fatalf("expected client to start in ZoneHub, got ok=%v zone=%d", ok, snap.Zone)
	}

	// Press H to travel from Hub into Spire Dungeon, then press B to open the Character/Bag/Quest drawer.
	app.KeyDown("h")
	app.Advance(step)
	app.KeyUp("h")
	app.KeyDown("b")
	app.Advance(step)
	app.KeyUp("b")

	entered := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		cur, ok := state.session.Snapshot()
		prof, hasProf := state.session.Profile()
		if ok && cur.Zone == protocol.ZoneDungeon && len(cur.Players) == 3 && hasProf && len(prof.Bag) > 0 {
			entered = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !entered {
		cur, _ := state.session.Snapshot()
		prof, _ := state.session.Profile()
		t.Fatalf("expected Hub->Dungeon transition with synced quest reward profile: zone=%d players=%d bag=%d",
			cur.Zone, len(cur.Players), len(prof.Bag))
	}
}

func TestClientLobbyClassSelectChatRollAndCraft(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:      "lobby-test",
			name:      "Traveler",
			classIdx:  2,
			fillBots:  true,
			showLobby: true,
		})
		return node
	}, nsgotest.Size(900, 600), nsgotest.NoGPU())

	if !state.inLobby.Get() || state.session != nil {
		t.Fatal("expected app to start in lobby before connecting")
	}
	if app.Find("id:lobby-logo") == nil {
		t.Fatal("expected Aether vector SVG logo to be mounted in lobby")
	}
	if title := app.Find("id:lobby-title"); title == nil || title.Text != "以太之境" {
		t.Fatalf("expected Chinese lobby title 以太之境, got %+v", title)
	}

	// Pick Cleric (class 1) and click Enter Hub.
	app.Press("id:lobby-class-1")
	app.Press("id:lobby-enter-hub")

	const step = time.Second / 30
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if !state.inLobby.Get() && state.session != nil {
			if snap, ok := state.session.Snapshot(); ok && snap.Zone == protocol.ZoneHub && len(snap.Players) == 1 {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	if state.inLobby.Get() || state.session == nil {
		t.Fatal("expected lobby button to connect and dismiss lobby")
	}
	snap, ok := state.session.Snapshot()
	if !ok || snap.Zone != protocol.ZoneHub || snap.Players[0].Class != 1 {
		t.Fatalf("unexpected post-lobby state: ok=%v zone=%d players=%+v", ok, snap.Zone, snap.Players)
	}
	if state.hud.Get().className != "晨曦牧师" {
		t.Fatalf("expected localized Chinese class name 晨曦牧师, got %q", state.hud.Get().className)
	}

	// Open chat with Enter, submit /roll, and verify authoritative roll broadcast in HUD.
	app.KeyDown("enter")
	app.Advance(step)
	app.KeyUp("enter")
	if !state.chatOpen.Get() {
		t.Fatal("expected Enter key to open party chat input")
	}
	app.Type("id:chat-input", "/roll")
	app.Submit("id:chat-input")

	gotRoll := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if strings.Contains(state.hud.Get().chatLine, "掷出了 ") && strings.Contains(state.hud.Get().chatLine, "(1-100)") {
			gotRoll = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !gotRoll {
		t.Fatalf("expected /roll system broadcast in chat HUD, got %q (log=%+v)", state.hud.Get().chatLine, state.session.ChatLog())
	}

	// Press K to trigger shard craft command and verify server responds with profile notice.
	app.KeyDown("k")
	app.Advance(step)
	app.KeyUp("k")

	gotNotice := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(step)
		if prof, ok := state.session.Profile(); ok && strings.Contains(prof.LastNotice, "Aether Shards") {
			gotNotice = true
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !gotNotice {
		prof, _ := state.session.Profile()
		t.Fatalf("expected craft feedback notice after K key, got %q", prof.LastNotice)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
