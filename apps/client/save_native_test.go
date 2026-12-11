//go:build !js

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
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
