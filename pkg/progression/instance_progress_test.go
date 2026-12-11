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

	if p.HasKeystone() || p.ActiveKeystoneLevel() != 0 {
		t.Fatalf("a fresh character must own no keystone, got level %d", p.ActiveKeystoneLevel())
	}
	if p.Instance.LockoutID < 10000 {
		t.Fatalf("expected valid LockoutID >= 10000, got %d", p.Instance.LockoutID)
	}

	// 1. A timed 5-Player Mythic+ clear records the best timed level & populates the M+ progress matrix; the keystone itself is settled by CompleteKeystone.
	p.GrantKeystone(5, 0)
	newBest, _ := p.RecordInstanceClear(bundle.EncounterByIndex(0), data.DiffMythicPlus, 5, 88.4)
	if !newBest {
		t.Fatal("expected first M+ clear to set new personal best")
	}
	if p.Instance.BestKeyLevel != 5 || p.ActiveKeystoneLevel() != 5 {
		t.Fatalf("expected BestKeyLevel=5 with the keystone untouched by RecordInstanceClear, got best=%d sel=%d", p.Instance.BestKeyLevel, p.ActiveKeystoneLevel())
	}
	if lvl := p.CompleteKeystone(5, 1, 2); lvl != 6 || p.Instance.KeystoneWing != 2 || p.ActiveKeystoneLevel() != 6 {
		t.Fatalf("timed completion should upgrade the key to +6 for wing 2, got level=%d wing=%d", lvl, p.Instance.KeystoneWing)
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

	// 5. Paid ResetRaidLockout clears boss mask and issues new ID, while keeping RaidChestClaimed=true!
	oldID := restored.Instance.LockoutID
	restored.Gold += progression.RaidLockoutResetCost
	newID, err := restored.ResetRaidLockout()
	if err != nil || newID == oldID || restored.RaidDefeatedCount(data.DiffNormal) != 0 || !restored.Instance.RaidChestClaimed {
		t.Fatalf("ResetRaidLockout mismatch: err=%v oldID=%d newID=%d count=%d claimed=%v", err, oldID, newID, restored.RaidDefeatedCount(data.DiffNormal), restored.Instance.RaidChestClaimed)
	}

	// 6. Weekly cycle rollover resets both lockouts and weekly vault claims cleanly!
	if !restored.EnsureInstanceCycle(time.Now().AddDate(0, 0, 14)) {
		t.Fatal("expected EnsureInstanceCycle(+14d) to reset weekly cycle")
	}
	if restored.Instance.RaidChestClaimed || restored.Instance.DungeonVaultClaimed || restored.Instance.WeeklyClears != 0 {
		t.Fatalf("expected weekly rollover to clear vaults & weekly clears: %+v", restored.Instance)
	}
	if restored.Instance.DungeonLockMask != 0 || restored.Instance.RaidResetsUsed != 0 {
		t.Fatalf("expected weekly rollover to clear Mythic dungeon lockouts and raid reset count: %+v", restored.Instance)
	}
	if lvl, wing, ok := restored.Keystone(); !ok || lvl != 6 || wing != 2 {
		t.Fatalf("weekly rollover must keep the owned keystone, got level=%d wing=%d ok=%v", lvl, wing, ok)
	}
}

func newInstanceTestProfile(t *testing.T) (*data.Bundle, *progression.Profile) {
	t.Helper()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "LockoutTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	return bundle, p
}

func TestBossLootLockedPerDifficultyAndKind(t *testing.T) {
	bundle, p := newInstanceTestProfile(t)
	raid0 := bundle.EncounterByIndex(data.RaidWingStart)
	dungeon1 := bundle.EncounterByIndex(1)

	if p.BossLootLocked(raid0, data.DiffHeroic) {
		t.Fatal("an unkilled raid boss must not be locked")
	}
	p.RecordInstanceClear(raid0, data.DiffHeroic, 0, 90)
	if !p.BossLootLocked(raid0, data.DiffHeroic) {
		t.Fatal("a looted raid boss must be locked on that difficulty")
	}
	if p.BossLootLocked(raid0, data.DiffNormal) {
		t.Fatal("a raid boss lockout is per difficulty")
	}

	for _, d := range []uint8{data.DiffNormal, data.DiffHeroic, data.DiffMythicPlus} {
		p.RecordInstanceClear(dungeon1, d, 0, 60)
		if p.BossLootLocked(dungeon1, d) {
			t.Fatalf("5-player difficulty %d must not use a weekly lockout", d)
		}
	}
	p.RecordInstanceClear(dungeon1, data.DiffMythic, 0, 60)
	if !p.BossLootLocked(dungeon1, data.DiffMythic) || p.BossLootLocked(bundle.EncounterByIndex(0), data.DiffMythic) {
		t.Fatalf("Mythic dungeon lockout must cover exactly the cleared wing, mask=%b", p.Instance.DungeonLockMask)
	}
}

func TestOnLockedBossDefeatedGrantsOnlyToken(t *testing.T) {
	bundle, p := newInstanceTestProfile(t)
	enc := bundle.EncounterByIndex(data.RaidWingStart)
	gold, xp := p.Gold, p.XP
	valor := p.Economy.Valor
	res := p.OnLockedBossDefeated(enc.BossID)
	if res.GoldGained != 0 || p.Gold != gold {
		t.Fatalf("locked kill must not grant gold: res=%d gold %d->%d", res.GoldGained, gold, p.Gold)
	}
	if len(res.Drops) != 1 || res.Drops[0].Item != "aether-shard" || res.Drops[0].Count != progression.LockedBossTokenShards {
		t.Fatalf("locked kill should drop only the shard token, got %+v", res.Drops)
	}
	if res.XPGained == 0 && p.XP != xp {
		t.Fatalf("locked kill granted XP without completing a quest: %d->%d", xp, p.XP)
	}
	if p.Economy.Valor != valor {
		t.Fatal("locked kill must not grant dungeon currencies")
	}
}

func TestResetRaidLockoutIsCappedAndCharged(t *testing.T) {
	bundle, p := newInstanceTestProfile(t)
	if _, err := p.ResetRaidLockout(); err == nil {
		t.Fatal("resetting an empty lockout must fail")
	}
	p.RecordInstanceClear(bundle.EncounterByIndex(data.RaidWingStart), data.DiffNormal, 0, 90)
	p.Gold = progression.RaidLockoutResetCost - 1
	if _, err := p.ResetRaidLockout(); err == nil || p.RaidDefeatedCount(data.DiffNormal) != 1 {
		t.Fatal("reset without enough gold must fail and keep the lockout")
	}
	p.Gold = progression.RaidLockoutResetCost * 3
	if _, err := p.ResetRaidLockout(); err != nil {
		t.Fatalf("first paid reset: %v", err)
	}
	if p.Gold != progression.RaidLockoutResetCost*2 || p.RaidDefeatedCount(data.DiffNormal) != 0 {
		t.Fatalf("paid reset should charge %d gold and clear the mask, gold=%d", progression.RaidLockoutResetCost, p.Gold)
	}
	p.RecordInstanceClear(bundle.EncounterByIndex(data.RaidWingStart), data.DiffNormal, 0, 90)
	if _, err := p.ResetRaidLockout(); err == nil {
		t.Fatalf("reset beyond %d per week must fail", progression.MaxRaidResetsPerWeek)
	}
	if !p.EnsureInstanceCycle(time.Now().AddDate(0, 0, 7)) {
		t.Fatal("expected weekly rollover")
	}
	p.RecordInstanceClear(bundle.EncounterByIndex(data.RaidWingStart), data.DiffNormal, 0, 90)
	if _, err := p.ResetRaidLockout(); err != nil {
		t.Fatalf("reset count must refresh weekly: %v", err)
	}
}

func TestKeystoneOwnershipUpgradeAndDepletion(t *testing.T) {
	_, p := newInstanceTestProfile(t)
	if got := p.SetKeystoneLevel(9); got != 0 || p.ActiveKeystoneLevel() != 0 {
		t.Fatalf("selecting a key without owning one must do nothing, got %d", got)
	}
	p.GrantKeystone(7, 1)
	if got := p.SetKeystoneLevel(12); got != 7 {
		t.Fatalf("selection must be capped at the owned level, got %d", got)
	}
	if got := p.SetKeystoneLevel(4); got != 4 || p.Instance.KeystoneLevel != 7 {
		t.Fatalf("running the key lower keeps the owned level: sel=%d owned=%d", got, p.Instance.KeystoneLevel)
	}

	cases := []struct {
		elapsed, limit float64
		want           uint8
	}{
		{100, 200, 3}, {150, 200, 2}, {199, 200, 1}, {201, 200, 0},
	}
	for _, c := range cases {
		if got := progression.KeystoneUpgradeLevels(c.elapsed, c.limit); got != c.want {
			t.Fatalf("KeystoneUpgradeLevels(%v, %v) = %d, want %d", c.elapsed, c.limit, got, c.want)
		}
	}

	if lvl := p.CompleteKeystone(4, 0, 2); lvl != 3 || p.Instance.KeystoneWing != 2 || p.Instance.BestKeyLevel != 0 {
		t.Fatalf("over-time completion should deplete from the run level without a timed record: level=%d wing=%d best=%d", lvl, p.Instance.KeystoneWing, p.Instance.BestKeyLevel)
	}
	if lvl := p.CompleteKeystone(14, 3, 0); lvl != progression.MaxKeystoneLevel || p.Instance.BestKeyLevel != 14 {
		t.Fatalf("upgrade must cap at +15 and record the timed level: level=%d best=%d", lvl, p.Instance.BestKeyLevel)
	}
	if lvl := p.DepleteKeystone(15); lvl != 14 || p.Instance.KeystoneWing != 0 {
		t.Fatalf("abandoning should deplete one level and keep the wing: level=%d wing=%d", lvl, p.Instance.KeystoneWing)
	}
	p.GrantKeystone(progression.MinKeystoneLevel, 1)
	if lvl := p.DepleteKeystone(progression.MinKeystoneLevel); lvl != progression.MinKeystoneLevel {
		t.Fatalf("a +2 keystone cannot deplete below +2, got %d", lvl)
	}
}

func TestLegacyFreelyChosenKeystoneIsNotOwned(t *testing.T) {
	bundle, p := newInstanceTestProfile(t)
	snap := p.Snapshot()
	snap.Instance.SelectedKeyLevel = 15
	snap.Instance.KeystoneLevel = 0
	restored, err := progression.NewProfile(bundle, "LockoutTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.HasKeystone() || restored.ActiveKeystoneLevel() != 0 {
		t.Fatalf("a save with only a freely chosen SelectedKeyLevel must not grant a keystone, got %d", restored.ActiveKeystoneLevel())
	}
}

func lockEverything(p *progression.Profile) {
	p.Instance.RaidBossMask[0] = 0b111
	p.Instance.DungeonLockMask = 0b11
	p.Instance.RaidChestClaimed = true
	p.Instance.DungeonVaultClaimed = true
	p.Instance.WeeklyClears = 3
	p.Instance.RaidResetsUsed = 1
}

// Lockouts roll over exactly at the configured weekly reset (Wednesday 04:00 UTC), never earlier, never backwards when the clock goes back, and survive a SQLite store reopen.
func TestLockoutsResetAtTheConfiguredHourAndPersistAcrossRestart(t *testing.T) {
	bundle, p := newInstanceTestProfile(t)
	reset := data.NextLockoutReset(time.Date(2099, time.March, 1, 0, 0, 0, 0, time.UTC))
	if reset.Weekday() != data.LockoutResetWeekday || reset.Hour() != data.LockoutResetHourUTC || reset.Minute() != 0 {
		t.Fatalf("reset at %v, want %v %02d:00 UTC", reset, data.LockoutResetWeekday, data.LockoutResetHourUTC)
	}
	if data.LockoutCycleKey(reset.Add(-time.Second)) == data.LockoutCycleKey(reset) {
		t.Fatal("the cycle key must change exactly at the reset")
	}
	if data.LockoutCycleKey(reset) != data.LockoutCycleKey(reset.Add(7*24*time.Hour-time.Second)) {
		t.Fatal("the cycle key must hold for the whole week after a reset")
	}

	p.EnsureInstanceCycle(reset.Add(-48 * time.Hour))
	lockEverything(p)
	firstID := p.Instance.LockoutID
	if p.EnsureInstanceCycle(reset.Add(-time.Minute)) || p.Instance.RaidBossMask[0] == 0 {
		t.Fatal("lockouts reset before the weekly reset hour")
	}
	if !p.EnsureInstanceCycle(reset) {
		t.Fatal("lockouts did not reset at the weekly reset")
	}
	in := p.Instance
	if in.RaidBossMask != [4]uint8{} || in.DungeonLockMask != 0 || in.RaidChestClaimed || in.DungeonVaultClaimed || in.WeeklyClears != 0 || in.RaidResetsUsed != 0 || in.LockoutID == firstID {
		t.Fatalf("weekly reset left state behind: %+v", in)
	}

	// A clock that steps back across the reset must not hand out a second reset when it comes forward again.
	lockEverything(p)
	if p.EnsureInstanceCycle(reset.Add(-time.Hour)) || p.Instance.RaidBossMask[0] == 0 {
		t.Fatal("a backwards clock reset or reopened the lockout")
	}
	if p.EnsureInstanceCycle(reset.Add(time.Hour)) || p.Instance.RaidBossMask[0] == 0 {
		t.Fatal("returning to the current week must not reset the lockout again")
	}

	path := t.TempDir() + "/lockouts.db"
	store, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	if err := store.Save(p.Snapshot()); err != nil {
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
	snap, ok, err := reopened.Load(p.Name)
	if err != nil || !ok {
		t.Fatalf("Load after reopen: ok=%v err=%v", ok, err)
	}
	back, err := progression.NewProfile(bundle, p.Name, 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if err := back.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if back.Instance != p.Instance {
		t.Fatalf("lockouts changed across a store restart:\n got %+v\nwant %+v", back.Instance, p.Instance)
	}
	if back.EnsureInstanceCycle(reset.Add(24*time.Hour)) || !back.EnsureInstanceCycle(reset.Add(7*24*time.Hour)) {
		t.Fatal("the restored lockout must hold for the rest of its week and reset at the next one")
	}
}

func TestKeystoneRewardBonusRisesWithLevelAndHalvesWhenDepleted(t *testing.T) {
	_, p := newInstanceTestProfile(t)
	if g, s := progression.KeystoneRewardBonus(progression.MinKeystoneLevel, true); g != 0 || s != 0 {
		t.Fatalf("+2 bonus %d/%d, want none above the base Mythic+ reward", g, s)
	}
	g, s := progression.KeystoneRewardBonus(12, true)
	if g != 10*progression.KeystoneGoldPerLevel || s != 5 {
		t.Fatalf("+12 timed bonus %d gold/%d shards", g, s)
	}
	if lg, ls := progression.KeystoneRewardBonus(12, false); lg != g/2 || ls != s/2 {
		t.Fatalf("+12 over-time bonus %d/%d, want half of %d/%d", lg, ls, g, s)
	}
	if g15, _ := progression.KeystoneRewardBonus(99, true); g15 != 13*progression.KeystoneGoldPerLevel {
		t.Fatalf("levels past +15 must clamp, got %d gold", g15)
	}
	gold0, shards0 := p.Gold, p.Bag.Count("aether-shard")
	gotG, gotS := p.GrantKeystoneRewardBonus(12, true)
	if gotG != g || gotS != s || p.Gold != gold0+g || p.Bag.Count("aether-shard") != shards0+s {
		t.Fatalf("granted %d/%d, profile %d->%d gold %d->%d shards", gotG, gotS, gold0, p.Gold, shards0, p.Bag.Count("aether-shard"))
	}
}
