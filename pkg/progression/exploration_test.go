package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func exploredAt(p *progression.Profile, x, z float32) bool {
	cx, cz, ok := world.ExploreCellAt(x, z)
	return ok && p.Explored.Has(world.ExploreCellIndex(cx, cz))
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
