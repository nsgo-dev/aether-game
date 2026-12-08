//go:build !js

package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestFileStoreAtomicSaveAndReload(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Jean/Knight", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.OnEnterDungeon()
	if _, err := p.OnBossDefeated("aether-sentinel", "boss-sentinel"); err != nil {
		t.Fatalf("OnBossDefeated: %v", err)
	}
	p.AutoEquipUpgrades()

	store, err := progression.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	if err := store.Save(p.Snapshot()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	snap, ok, err := store.Load("Jean/Knight")
	if err != nil || !ok {
		t.Fatalf("Load: ok=%v err=%v", ok, err)
	}

	reloaded, err := progression.NewProfile(bundle, "Jean/Knight", 0)
	if err != nil {
		t.Fatalf("NewProfile reloaded: %v", err)
	}
	if err := reloaded.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if reloaded.Clears != 1 || reloaded.StatBonuses() != p.StatBonuses() {
		t.Fatalf("reloaded mismatch: clears=%d bonuses=%+v", reloaded.Clears, reloaded.StatBonuses())
	}
}
