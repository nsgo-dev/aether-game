package progression

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
)

func TestMountUnlockSelectAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// Starter Mount 1 (风鸣白驹) is unlocked & selected by default; Mount 2 is locked.
	if !prof.IsMountUnlocked(1) || prof.ActiveMountDef().ID != 1 {
		t.Fatalf("expected Mount 1 unlocked & active, got mask=0x%x sel=%d", prof.UnlockedMounts, prof.SelectedMount)
	}
	if prof.IsMountUnlocked(2) {
		t.Fatal("expected Mount 2 locked initially")
	}
	if _, err := prof.SelectMount(2); err == nil {
		t.Fatal("expected selecting locked Mount 2 to fail")
	}

	// Unlock Mount 4 (以太御剑, 580G) fails with insufficient gold, succeeds with enough gold.
	if _, err := prof.UnlockMount(4); err == nil {
		t.Fatal("expected UnlockMount(4) to fail with starter 100G")
	}
	prof.Gold = 700
	m, err := prof.UnlockMount(4)
	if err != nil {
		t.Fatalf("UnlockMount(4): %v", err)
	}
	if m.ID != 4 || prof.Gold != 120 || !prof.IsMountUnlocked(4) || prof.SelectedMount != 4 {
		t.Fatalf("unexpected post-unlock state: gold=%d mask=0x%x sel=%d", prof.Gold, prof.UnlockedMounts, prof.SelectedMount)
	}

	// Snapshot & Restore preserve UnlockedMounts and SelectedMount.
	snap := prof.Snapshot()
	restored, err := NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !restored.IsMountUnlocked(4) || restored.SelectedMount != 4 || restored.ActiveMountDef().Key != "mount_sword" {
		t.Fatalf("restored mount state mismatch: mask=0x%x sel=%d", restored.UnlockedMounts, restored.SelectedMount)
	}
}

// TestCollectiblesNameTheirSources checks the collection sizes (6 mounts, 6 pets, 12 appearances) and that every collectible names at least one in-game source with a player-facing name and a reference, and that every World Boss drop is listed in the matching catalog entry's sources.
func TestCollectiblesNameTheirSources(t *testing.T) {
	check := func(kind, name string, sources []CollectibleSource) {
		t.Helper()
		if len(sources) == 0 {
			t.Errorf("%s %q has no source", kind, name)
		}
		for _, s := range sources {
			if s.Kind < SourceStarter || s.Kind > SourceCapture || s.Name == "" || s.Ref == "" || SourceKindName(s.Kind) == "未知" {
				t.Errorf("%s %q has an unnamed source %+v", kind, name, s)
			}
		}
	}
	if len(MountCatalog) < 6 || len(BattlePetCatalog) < 6 || len(OutfitCatalog) < 12 {
		t.Fatalf("collections too small: %d mounts, %d pets, %d appearances", len(MountCatalog), len(BattlePetCatalog), len(OutfitCatalog))
	}
	for _, m := range MountCatalog {
		check("mount", m.Name, m.Sources)
		if m.Purchasable() != (m.PriceGold > 0) {
			t.Errorf("mount %q: vendor source and gold price disagree", m.Name)
		}
	}
	for _, p := range BattlePetCatalog {
		check("pet", p.Name, p.Sources)
	}
	for i, o := range OutfitCatalog {
		if int(o.Idx) != i {
			t.Errorf("outfit %q at %d has index %d", o.Name, i, o.Idx)
		}
		check("appearance", o.Name, o.Sources)
	}
	hasDrop := func(sources []CollectibleSource, campID string) bool {
		for _, s := range sources {
			if s.Kind == SourceDrop && s.Ref == campID {
				return true
			}
		}
		return false
	}
	for _, wb := range WorldBossCollectibles {
		if wb.MountID != 0 && !hasDrop(MountCatalog[wb.MountID-1].Sources, wb.CampID) {
			t.Errorf("mount %d drops from %s but does not list it", wb.MountID, wb.CampID)
		}
		if wb.PetID != 0 && !hasDrop(BattlePetCatalog[wb.PetID-1].Sources, wb.CampID) {
			t.Errorf("pet %d drops from %s but does not list it", wb.PetID, wb.CampID)
		}
		if wb.OutfitIdx >= 0 && !hasDrop(OutfitCatalog[wb.OutfitIdx].Sources, wb.CampID) {
			t.Errorf("appearance %d drops from %s but does not list it", wb.OutfitIdx, wb.CampID)
		}
	}
}

// TestDropOnlyMountIsNotSoldAndWorldBossGrantsPersist checks that a drop-only mount cannot be bought with any amount of gold, that a World Boss grant unlocks each collectible once, changes no combat stat, and survives a snapshot round trip.
func TestDropOnlyMountIsNotSoldAndWorldBossGrantsPersist(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	prof.Gold = 1_000_000
	if _, err := prof.UnlockMount(6); err == nil {
		t.Fatal("the World Boss mount was sold for gold")
	}
	if prof.Gold != 1_000_000 || prof.IsMountUnlocked(6) {
		t.Fatalf("refused purchase changed state: gold=%d mask=0x%x", prof.Gold, prof.UnlockedMounts)
	}
	if got := prof.GrantWorldBossCollectibles("mob-slime-e1"); len(got) != 0 {
		t.Fatalf("a regular camp granted collectibles: %v", got)
	}

	before := prof.StatBonuses()
	got := prof.GrantWorldBossCollectibles("worldboss-frost")
	if len(got) != 2 || !prof.IsMountUnlocked(6) || prof.UnlockedOutfits&(1<<5) == 0 {
		t.Fatalf("frost World Boss grant = %v, mounts 0x%x outfits 0x%x", got, prof.UnlockedMounts, prof.UnlockedOutfits)
	}
	got = prof.GrantWorldBossCollectibles("worldboss-amber")
	if len(got) != 2 || !prof.IsBattlePetUnlocked(6) || prof.UnlockedOutfits&(1<<6) == 0 {
		t.Fatalf("amber World Boss grant = %v, pets 0x%x outfits 0x%x", got, prof.Pets.UnlockedBattleMask, prof.UnlockedOutfits)
	}
	if again := prof.GrantWorldBossCollectibles("worldboss-frost"); len(again) != 0 {
		t.Fatalf("a second kill granted owned collectibles again: %v", again)
	}
	if after := prof.StatBonuses(); after != before {
		t.Fatalf("collectible grants changed combat stats: %+v -> %+v", before, after)
	}
	if prof.SelectedMount == 6 {
		t.Fatal("a drop must not change the selected mount")
	}

	restored, err := NewProfile(bundle, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(prof.Snapshot()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !restored.IsMountUnlocked(6) || !restored.IsBattlePetUnlocked(6) || restored.UnlockedOutfits&(1<<5|1<<6) != 1<<5|1<<6 {
		t.Fatalf("restored collections lost drops: mounts 0x%x pets 0x%x outfits 0x%x", restored.UnlockedMounts, restored.Pets.UnlockedBattleMask, restored.UnlockedOutfits)
	}
	if _, err := restored.SelectMount(6); err != nil {
		t.Fatalf("SelectMount(6) after the drop: %v", err)
	}
}
