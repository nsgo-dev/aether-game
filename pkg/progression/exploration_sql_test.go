//go:build !js

package progression_test

import (
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// Explored cells are part of the character's save: they survive a snapshot round trip through the SQL store, and the ProfileUpdate payload carries exactly the saved mask.
func TestExploredCellsPersistThroughTheSQLStore(t *testing.T) {
	bundle, p := newRestoreProfile(t)
	if p.ExploredCells() != 0 {
		t.Fatalf("a new character starts with %d explored cells, want 0", p.ExploredCells())
	}
	frost := world.Biomes[world.BiomeDragonfrost]
	if n := p.RevealExplored(frost.CenterX, frost.CenterZ); n == 0 {
		t.Fatal("revealing the Dragonfrost center explored no cell")
	}
	if n := p.RevealExplored(frost.CenterX, frost.CenterZ); n != 0 {
		t.Fatalf("revealing the same spot twice explored %d new cells, want 0", n)
	}
	want := p.Explored
	if !exploredAt(p, frost.CenterX, frost.CenterZ) || exploredAt(p, 200, 200) {
		t.Fatal("the reveal must cover the visited cell and nothing far away")
	}

	store, err := progression.OpenSQLiteStore(filepath.Join(t.TempDir(), "explore.db"))
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Save(p.Snapshot()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	snap, ok, err := store.Load(p.Name)
	if err != nil || !ok {
		t.Fatalf("Load: ok=%v err=%v", ok, err)
	}
	back, err := progression.NewProfile(bundle, p.Name, p.Class)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if err := back.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if back.Explored != want {
		t.Fatalf("explored cells changed across save and load: %d cells, want %d", back.ExploredCells(), p.ExploredCells())
	}
	mask, ok := protocol.DecodeExplored(back.ExploredPayload())
	if !ok || mask != [protocol.ExploredMaskBytes]byte(want) {
		t.Fatal("the ExtTagExplored payload does not match the saved mask")
	}
}
