//go:build js

package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// reopenedSnapshot round-trips snap through a MemoryStore: the SQLite store is not built for js (store_sql.go), so the browser build checks the snapshot path only.
func reopenedSnapshot(t *testing.T, snap progression.ProfileSnapshot) progression.ProfileSnapshot {
	t.Helper()
	store := progression.NewMemoryStore()
	if err := store.Save(snap); err != nil {
		t.Fatalf("Save: %v", err)
	}
	back, ok, err := store.Load(snap.Name)
	if err != nil || !ok {
		t.Fatalf("Load: ok=%v err=%v", ok, err)
	}
	return back
}
