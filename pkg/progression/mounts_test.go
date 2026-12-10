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
