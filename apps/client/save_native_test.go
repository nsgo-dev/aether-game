//go:build !js

package main

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func closeStore(t *testing.T, s progression.Store) {
	t.Helper()
	if c, ok := s.(io.Closer); ok {
		_ = c.Close()
	}
}

// blockedDir returns a path whose parent is a regular file, so nothing can be created under it.
func blockedDir(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(file, "saves")
}

func TestLocalStoreWarnsOnMemoryFallback(t *testing.T) {
	store, warning := localProgressionStore(nil, appOptions{saveDir: blockedDir(t)})
	defer closeStore(t, store)
	if _, isMem := store.(*progression.MemoryStore); !isMem {
		t.Fatalf("expected in-memory fallback, got %T", store)
	}
	if !strings.Contains(warning, "内存") {
		t.Fatalf("expected a memory-only warning, got %q", warning)
	}
}

func TestLocalStoreWarnsWhenDSNFallsBackToDefault(t *testing.T) {
	store, warning := localProgressionStore(nil, appOptions{dbDSN: "postgres://unreachable/aether", saveDir: t.TempDir()})
	defer closeStore(t, store)
	if _, isMem := store.(*progression.MemoryStore); isMem {
		t.Fatal("expected the default SQLite store, not memory")
	}
	if !strings.Contains(warning, "默认存档") {
		t.Fatalf("expected a DSN fallback warning, got %q", warning)
	}
}

func TestLocalStoreNoWarningWhenSQLiteOpens(t *testing.T) {
	store, warning := localProgressionStore(nil, appOptions{saveDir: t.TempDir()})
	defer closeStore(t, store)
	if warning != "" {
		t.Fatalf("expected no warning, got %q", warning)
	}
}

func TestLobbyShowsSaveFallbackWarning(t *testing.T) {
	dir := blockedDir(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "save-warn", name: "Traveler", classIdx: 0, showLobby: true, saveDir: dir})
		return node
	}, nsgotest.Size(960, 620), nsgotest.NoGPU())
	if state.saveWarning.Get() == "" {
		t.Fatal("expected a save warning for an unusable save directory")
	}
	if app.Find("id:lobby-save-warning") == nil {
		t.Fatal("expected the lobby to show the save warning banner")
	}
}

// Reject actual profile upserts while leaving reads and other tables operational.
func rejectProfileWrites(t *testing.T, dir string) func() {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("CREATE TRIGGER refuse_save BEFORE INSERT ON characters BEGIN SELECT RAISE(FAIL, 'save unavailable'); END"); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if _, err := db.Exec("DROP TRIGGER refuse_save"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalSaveBackgroundRetry(t *testing.T) {
	restoreGlobals(t)
	dir := t.TempDir()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{name: "星澜", showLobby: true, saveDir: dir})
		state.localSaves = progression.NewSaveQueueWithBackoff(state.localStore, 50*time.Millisecond, 200*time.Millisecond)
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	app.Post(func() { state.lobbyName.Set("星澜") })
	app.Advance(time.Second / 30)
	app.Press("id:lobby-save-char")
	app.Advance(time.Second / 30)
	snap, ok, err := state.localStore.Load("星澜")
	if err != nil || !ok {
		t.Fatalf("load initial character: found=%t err=%v", ok, err)
	}
	restore := rejectProfileWrites(t, dir)
	snap.Gold += 75
	state.localSaves.Enqueue(snap)
	app.Post(func() {
		state.flushLocalSaves()
		state.deleteCurrentSavedCharacter()
	})
	app.Advance(time.Second / 30)
	if !app.Exists("id:lobby-save-warning") {
		t.Fatal("missing warning while a save is pending")
	}
	if old, exists, err := state.localStore.Load("星澜"); err != nil || !exists || old.Gold != snap.Gold-75 {
		t.Fatalf("changed the stored character before recovery: found=%t gold=%d err=%v", exists, old.Gold, err)
	}
	restore()
	waitApp(t, app, "automatic save retry", func() bool { return !app.Exists("id:lobby-save-warning") })
	var roster progression.ProfileSnapshot
	app.Post(func() { roster, _ = state.selectedRosterEntry() })
	app.Advance(time.Second / 30)
	if roster.Name != snap.Name || roster.Gold != snap.Gold {
		t.Fatalf("roster still stale after the automatic retry: name=%q gold=%d", roster.Name, roster.Gold)
	}
}

// Keep the same database across two lifetimes of the client, including a failed save while returning to character selection.
func TestPlayerJourneySaveRecovery(t *testing.T) {
	dir := t.TempDir()
	const step = time.Second / 30
	start := func(t *testing.T) (*clientApp, *nsgotest.App) {
		t.Helper()
		restoreGlobals(t)
		opts := []nsgotest.Option{nsgotest.Size(1280, 760)}
		if os.Getenv("AETHER_SAVE_AUDIT_DIR") == "" {
			opts = append(opts, nsgotest.NoGPU())
		}
		var state *clientApp
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			var node core.Node
			state, node = newApp(cx, appOptions{name: "星澜", classIdx: 2, showLobby: true, startAtLauncher: true, startInHub: true, saveDir: dir})
			return node
		}, opts...)
		app.Advance(step)
		app.Press("id:launcher-start-btn")
		app.Advance(step)
		return state, app
	}
	if !t.Run("earn-and-return", func(t *testing.T) {
		state, app := start(t)
		app.Post(func() { state.lobbyName.Set("星澜") })
		app.Advance(step)
		app.Press("id:lobby-save-char")
		app.Advance(step)
		app.Press("id:lobby-enter-hub")
		waitApp(t, app, "playable town", func() bool { return state.hasSnap && state.hasLastProfile && state.lastProfile.Events != nil })
		restore := rejectProfileWrites(t, dir)
		app.KeyDown("w")
		waitApp(t, app, "movement credit", func() bool {
			raw, _ := protocol.ExtGet(state.lastProfile.Ext, protocol.ExtTagTutorial)
			v, ok := protocol.DecodeTutorial(raw)
			return ok && v.Step == protocol.TutorialStepCamera
		})
		app.KeyUp("w")
		app.Advance(step)
		app.Press("id:hud-event-btn")
		app.Advance(step)
		app.Press("id:event-fest-checkin")
		waitApp(t, app, "festival reward", func() bool {
			v := state.lastProfile.Events
			return v != nil && v.CheckInDays == 1
		})
		app.Press("id:event-close")
		app.Advance(step)
		app.KeyDown("h")
		app.Advance(step)
		app.KeyUp("h")
		waitApp(t, app, "dungeon", func() bool { return state.lastSnap.Zone == protocol.ZoneDungeon })
		app.KeyDown("Escape")
		app.Advance(step)
		app.KeyUp("Escape")
		app.Press("id:settings-tab-4")
		app.Advance(step)
		app.Press("id:settings-return-lobby")
		for range 3 {
			app.Advance(step)
		}
		if out := os.Getenv("AETHER_SAVE_AUDIT_DIR"); out != "" {
			if err := os.WriteFile(filepath.Join(out, "roster.png"), app.CapturePNG(), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if !app.Exists("id:lobby-save-warning") {
			t.Fatal("returned to character selection without a warning despite an unwritten reward")
		}
		app.Press("id:lobby-enter-hub")
		for range 3 {
			app.Advance(step)
		}
		if !app.Exists("id:lobby-select-panel") || state.session != nil {
			t.Fatal("started a new session from stale progress while writes were failing")
		}
		if app.Exists("id:lobby-notice") {
			t.Fatal("stale character creation notice alongside the save failure")
		}
		restore()
		app.Press("id:lobby-enter-hub")
		waitApp(t, app, "recovered reward", func() bool {
			v := state.lastProfile.Events
			return state.hasSnap && state.hasLastProfile && v != nil && v.CheckInDays == 1
		})
		var warned bool
		app.Post(func() { warned = state.localSavePending.Get() || state.saveWarning.Get() != "" })
		app.Advance(step)
		if warned {
			t.Fatal("save warning remained after the write succeeded")
		}
	}) {
		return
	}
	t.Run("restart", func(t *testing.T) {
		state, app := start(t)
		if !app.Exists("id:lobby-select-panel") {
			t.Fatal("missing character after restart")
		}
		app.Press("id:lobby-enter-hub")
		waitApp(t, app, "restored profile", func() bool { return state.hasSnap && state.hasLastProfile && state.lastProfile.Events != nil })
		raw, _ := protocol.ExtGet(state.lastProfile.Ext, protocol.ExtTagTutorial)
		v, ok := protocol.DecodeTutorial(raw)
		if !ok || v.Step != protocol.TutorialStepCamera || state.lastProfile.Events.CheckInDays != 1 {
			t.Fatalf("lost tutorial or reward after restart: step=%d days=%d", v.Step, state.lastProfile.Events.CheckInDays)
		}
	})
}
