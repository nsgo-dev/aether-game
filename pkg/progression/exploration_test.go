package progression_test

import (
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func exploredAt(p *progression.Profile, x, z float32) bool {
	cx, cz, ok := world.ExploreCellAt(x, z)
	return ok && p.Explored.Has(world.ExploreCellIndex(cx, cz))
}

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

// A v7 save predates exploration: migrating it credits Sanctuary Town and every waypoint the character unlocked, and nothing else.
func TestV7SaveMigrationSeedsExploredFromUnlockedWaypoints(t *testing.T) {
	_, p := newRestoreProfile(t)
	snap := p.Snapshot()
	snap.Version = 7
	snap.Explored = nil
	var unlocked, locked world.WaypointDef
	for _, wp := range world.Waypoints {
		if wp.DefaultUnlocked {
			continue
		}
		if unlocked.ID == "" {
			unlocked = wp
		} else if locked.ID == "" && world.BiomeAt(wp.X, wp.Z).ID != world.BiomeAt(unlocked.X, unlocked.Z).ID {
			locked = wp
		}
	}
	if unlocked.ID == "" || locked.ID == "" {
		t.Fatal("need two non-default waypoints in different biomes")
	}
	snap.UnlockedWaypoints = map[string]bool{unlocked.ID: true}
	mig, err := progression.MigrateSnapshot(snap)
	if err != nil {
		t.Fatalf("MigrateSnapshot: %v", err)
	}
	if mig.Version != progression.SnapshotVersion {
		t.Fatalf("migrated to v%d, want v%d", mig.Version, progression.SnapshotVersion)
	}
	_, restored := newRestoreProfile(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore(v7): %v", err)
	}
	if !exploredAt(restored, 0, 0) || !exploredAt(restored, unlocked.X, unlocked.Z) {
		t.Fatal("the town and the unlocked waypoint must be explored after the v8 migration")
	}
	if exploredAt(restored, locked.X, locked.Z) {
		t.Fatalf("waypoint %s was never unlocked but its cell is explored", locked.ID)
	}
}
