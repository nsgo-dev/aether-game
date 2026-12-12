//go:build !js

package progression_test

import (
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// reopenedSnapshot saves snap to a SQLite store, closes it, reopens the file and returns what the reopened store loads, so a test sees exactly what survives a server restart.
func reopenedSnapshot(t *testing.T, snap progression.ProfileSnapshot) progression.ProfileSnapshot {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lockouts.db")
	store, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	if err := store.Save(snap); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	back, ok, err := reopened.Load(snap.Name)
	if err != nil || !ok {
		t.Fatalf("Load after reopen: ok=%v err=%v", ok, err)
	}
	return back
}
