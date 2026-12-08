//go:build !js

package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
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

func TestFileStoreListAndDeletePreservesAppearance(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, err := progression.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}

	p1, err := progression.NewProfile(bundle, "星落剑士", 0)
	if err != nil {
		t.Fatalf("NewProfile p1: %v", err)
	}
	p1.Gender = protocol.GenderMale
	p1.Appearance = protocol.Appearance{HairStyle: 2, HairColor: 4, EyeColor: 1, EyeStyle: 3, EyeSize: 3, SkinTone: 1, OutfitColor: 3, BodyScale: 4}
	if err := store.Save(p1.Snapshot()); err != nil {
		t.Fatalf("Save p1: %v", err)
	}

	p2, err := progression.NewProfile(bundle, "晨星牧师", 1)
	if err != nil {
		t.Fatalf("NewProfile p2: %v", err)
	}
	p2.Gender = protocol.GenderFemale
	p2.Appearance = protocol.Appearance{HairStyle: 3, HairColor: 6, EyeColor: 2, EyeStyle: 1, EyeSize: 4, SkinTone: 0, OutfitColor: 5, BodyScale: 1}
	if err := store.Save(p2.Snapshot()); err != nil {
		t.Fatalf("Save p2: %v", err)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("List len = %d, want 2", len(list))
	}
	foundP1 := false
	for _, snap := range list {
		if snap.Name == "星落剑士" {
			foundP1 = true
			if snap.Gender != protocol.GenderMale || !snap.HasAppearance || snap.Appearance != p1.Appearance {
				t.Fatalf("p1 snapshot mismatch: %+v", snap)
			}
		}
	}
	if !foundP1 {
		t.Fatalf("expected 星落剑士 in store.List(), got %+v", list)
	}

	if err := store.Delete("星落剑士"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	after, err := store.List()
	if err != nil {
		t.Fatalf("List after Delete: %v", err)
	}
	if len(after) != 1 || after[0].Name != "晨星牧师" {
		t.Fatalf("expected only 晨星牧师 after delete, got %+v", after)
	}
}
