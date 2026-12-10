package progression_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestInstanceProgressRaidLockoutMythicPlusAndWeeklyVaults(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "RaidLeader", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	if p.ActiveKeystoneLevel() != progression.MinKeystoneLevel {
		t.Fatalf("initial keystone level = %d, want %d", p.ActiveKeystoneLevel(), progression.MinKeystoneLevel)
	}
	if p.Instance.LockoutID < 10000 {
		t.Fatalf("expected valid LockoutID >= 10000, got %d", p.Instance.LockoutID)
	}

	// 1. 5-Player Mythic+ clear upgrades Keystone level & populates M+ progress matrix!
	p.SetKeystoneLevel(5)
	newBest, _ := p.RecordInstanceClear(bundle.EncounterByIndex(0), data.DiffMythicPlus, 5, 88.4)
	if !newBest {
		t.Fatal("expected first M+ clear to set new personal best")
	}
	if p.Instance.BestKeyLevel != 5 || p.ActiveKeystoneLevel() != 6 {
		t.Fatalf("expected BestKeyLevel=5 and auto-upgraded SelectedKeyLevel=6, got best=%d sel=%d", p.Instance.BestKeyLevel, p.ActiveKeystoneLevel())
	}
	view := p.BuildInstanceProgressView(bundle.Encounters.Encounters)
	if view.WingClearsMPlus[0] != 1 || view.WingBestMPlus[0] != 88 {
		t.Fatalf("M+ wing 0 view mismatch: clears=%d best=%d", view.WingClearsMPlus[0], view.WingBestMPlus[0])
	}

	// 2. Weekly Dungeon Vault fails at 1/3, succeeds at 3/3!
	if _, _, _, _, err := p.ClaimDungeonWeeklyVault(); err == nil {
		t.Fatal("expected ClaimDungeonWeeklyVault to fail at 1/3 clears")
	}
	p.RecordInstanceClear(bundle.EncounterByIndex(1), data.DiffHeroic, 0, 74)
	p.RecordInstanceClear(bundle.EncounterByIndex(2), data.DiffMythic, 0, 102)
	if p.Instance.WeeklyClears != 3 {
		t.Fatalf("WeeklyClears = %d, want 3", p.Instance.WeeklyClears)
	}
	dg, dx, ds, _, err := p.ClaimDungeonWeeklyVault()
	if err != nil || dg != progression.DungeonVaultGold || dx != progression.DungeonVaultXP || ds != progression.DungeonVaultShards {
		t.Fatalf("ClaimDungeonWeeklyVault failed: g=%d x=%d s=%d err=%v", dg, dx, ds, err)
	}
	if _, _, _, _, err := p.ClaimDungeonWeeklyVault(); err == nil {
		t.Fatal("expected duplicate dungeon vault claim to fail")
	}

	// 3. 10-Player Raid sequential boss lockouts (Boss 0 -> Boss 1 -> Boss 2) & 3/3 Raid Weekly Vault!
	if next := p.NextUndefeatedRaidBoss(data.DiffNormal); next != 0 {
		t.Fatalf("initial NextUndefeatedRaidBoss = %d, want 0", next)
	}
	_, isNew0 := p.RecordInstanceClear(bundle.EncounterByIndex(3), data.DiffNormal, 0, 90)
	if !isNew0 || p.RaidDefeatedCount(data.DiffNormal) != 1 || p.NextUndefeatedRaidBoss(data.DiffNormal) != 1 {
		t.Fatalf("after Boss 0: isNew=%v count=%d next=%d", isNew0, p.RaidDefeatedCount(data.DiffNormal), p.NextUndefeatedRaidBoss(data.DiffNormal))
	}
	_, isNew1 := p.RecordInstanceClear(bundle.EncounterByIndex(4), data.DiffNormal, 0, 110)
	if !isNew1 || p.NextUndefeatedRaidBoss(data.DiffNormal) != 2 {
		t.Fatalf("after Boss 1: isNew=%v next=%d", isNew1, p.NextUndefeatedRaidBoss(data.DiffNormal))
	}
	if _, _, _, _, err := p.ClaimRaidWeeklyChest(); err == nil {
		t.Fatal("expected ClaimRaidWeeklyChest to fail at 2/3 bosses")
	}
	_, isNew2 := p.RecordInstanceClear(bundle.EncounterByIndex(5), data.DiffNormal, 0, 135)
	if !isNew2 || !p.AnyDifficultyRaidFullCleared() || p.RaidDefeatedCount(data.DiffNormal) != 3 {
		t.Fatalf("after Boss 2: isNew=%v full=%v count=%d", isNew2, p.AnyDifficultyRaidFullCleared(), p.RaidDefeatedCount(data.DiffNormal))
	}
	rg, rx, rs, _, err := p.ClaimRaidWeeklyChest()
	if err != nil || rg != progression.RaidVaultGold || rx != progression.RaidVaultXP || rs != progression.RaidVaultShards {
		t.Fatalf("ClaimRaidWeeklyChest failed: g=%d x=%d s=%d err=%v", rg, rx, rs, err)
	}

	// 4. Snapshot / Restore preserves all lockouts, M+ keystones, and vault flags!
	snap := p.Snapshot()
	restored, err := progression.NewProfile(bundle, "RaidLeader", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.Instance != p.Instance {
		t.Fatalf("restored Instance mismatch: got %+v want %+v", restored.Instance, p.Instance)
	}

	// 5. Manual ResetRaidLockout clears boss mask and issues new ID, while keeping RaidChestClaimed=true!
	oldID := restored.Instance.LockoutID
	newID := restored.ResetRaidLockout()
	if newID == oldID || restored.RaidDefeatedCount(data.DiffNormal) != 0 || !restored.Instance.RaidChestClaimed {
		t.Fatalf("ResetRaidLockout mismatch: oldID=%d newID=%d count=%d claimed=%v", oldID, newID, restored.RaidDefeatedCount(data.DiffNormal), restored.Instance.RaidChestClaimed)
	}

	// 6. Weekly cycle rollover resets both lockouts and weekly vault claims cleanly!
	if !restored.EnsureInstanceCycle(time.Now().AddDate(0, 0, 14)) {
		t.Fatal("expected EnsureInstanceCycle(+14d) to reset weekly cycle")
	}
	if restored.Instance.RaidChestClaimed || restored.Instance.DungeonVaultClaimed || restored.Instance.WeeklyClears != 0 {
		t.Fatalf("expected weekly rollover to clear vaults & weekly clears: %+v", restored.Instance)
	}
}
