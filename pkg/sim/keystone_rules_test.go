package sim

import (
	"math"
	"math/bits"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// A fixed future reset keeps the rotation assertions independent of the host clock.
var mplusTestReset = data.NextLockoutReset(time.Date(2099, time.March, 1, 0, 0, 0, 0, time.UTC))

func TestDifficultyTiersScaleBossHealthDamageAndRewards(t *testing.T) {
	var prevHP, prevDmg float64
	prevGold := -1
	for diff := uint8(0); diff < data.DifficultyCount; diff++ {
		w, _ := newEncounterTestWorld(t, 0, diff, 0)
		w.keystoneLevel = progression.MinKeystoneLevel
		hpMax, dmg := w.bossScaledMaxHP(), w.difficultyDamageScale()
		def := data.DifficultyByID(diff)
		if want := math.Round(w.currentEncounter().BossMaxHP * def.HPMult); hpMax != want {
			t.Fatalf("%s boss health %.0f, want %.0f", def.Label, hpMax, want)
		}
		if dmg != def.DamageMult {
			t.Fatalf("%s damage scale %.2f, want %.2f", def.Label, dmg, def.DamageMult)
		}
		if diff > 0 && (hpMax <= prevHP || dmg <= prevDmg) {
			t.Fatalf("%s does not scale above the previous tier: health %.0f<=%.0f or damage %.2f<=%.2f", def.Label, hpMax, prevHP, dmg, prevDmg)
		}
		prevHP, prevDmg = hpMax, dmg

		prof, err := progression.NewProfile(w.bundle, "tier-reward", 0)
		if err != nil {
			t.Fatalf("NewProfile: %v", err)
		}
		enc := w.currentEncounter()
		res, err := prof.OnBossDefeatedWithDifficulty(enc.BossID, enc.LootTable, diff)
		if err != nil {
			t.Fatalf("OnBossDefeatedWithDifficulty: %v", err)
		}
		if res.GoldGained <= prevGold {
			t.Fatalf("%s boss gold %d does not exceed the previous tier's %d", def.Label, res.GoldGained, prevGold)
		}
		prevGold = res.GoldGained
	}
}

func TestKeystoneLevelScalesEnemyHealthAndDamageEveryLevel(t *testing.T) {
	w, _ := newEncounterTestWorld(t, 0, data.DiffMythicPlus, 0)
	base := data.DifficultyByID(data.DiffMythicPlus)
	var prevHP float64
	for key := progression.MinKeystoneLevel; key <= progression.MaxKeystoneLevel; key++ {
		w.keystoneLevel = key
		above := float64(key - progression.MinKeystoneLevel)
		if got, want := w.difficultyHPScale(), base.HPMult*(1+0.08*above); math.Abs(got-want) > 1e-9 {
			t.Fatalf("+%d health scale %.4f, want %.4f", key, got, want)
		}
		if got, want := w.difficultyDamageScale(), base.DamageMult*(1+0.05*above); math.Abs(got-want) > 1e-9 {
			t.Fatalf("+%d damage scale %.4f, want %.4f", key, got, want)
		}
		if hpMax := w.bossScaledMaxHP(); hpMax <= prevHP {
			t.Fatalf("+%d boss health %.0f does not exceed +%d", key, hpMax, key-1)
		}
		prevHP = w.bossScaledMaxHP()
	}
}

func TestKeystoneLevelScalesTheRunReward(t *testing.T) {
	prevGold := -1
	for key := progression.MinKeystoneLevel; key <= progression.MaxKeystoneLevel; key++ {
		gold, shards := progression.KeystoneRewardBonus(key, true)
		if gold <= prevGold {
			t.Fatalf("+%d keystone bonus %d gold does not exceed +%d", key, gold, key-1)
		}
		prevGold = gold
		lateGold, lateShards := progression.KeystoneRewardBonus(key, false)
		if lateGold > gold || lateShards > shards || (key > progression.MinKeystoneLevel && lateGold >= gold) {
			t.Fatalf("+%d over-time bonus %d/%d must pay less than timed %d/%d", key, lateGold, lateShards, gold, shards)
		}
	}
}

func TestMythicPlusAffixesRotateWeeklyAndStackWithKeystoneLevel(t *testing.T) {
	w, _ := newEncounterTestWorld(t, 0, data.DiffMythicPlus, 0)
	seen := map[uint8]bool{}
	for week := range data.AffixCount + 1 {
		at := mplusTestReset.Add(time.Duration(week)*7*24*time.Hour + time.Hour)
		w.SetClock(func() time.Time { return at })
		row := data.AffixRotation[data.AffixWeekIndex(at)%data.AffixCount]
		if got := w.runAffixes(data.DiffMythicPlus, 2); got != row[0] {
			t.Fatalf("week %d +2 affixes %04b, want the week's first affix %04b", week, got, row[0])
		}
		if got := w.runAffixes(data.DiffMythicPlus, data.AffixSecondKeyLevel); got != row[0]|row[1] || bits.OnesCount8(got) != 2 {
			t.Fatalf("week %d +%d affixes %04b, want %04b", week, data.AffixSecondKeyLevel, got, row[0]|row[1])
		}
		all := w.runAffixes(data.DiffMythicPlus, data.AffixThirdKeyLevel)
		if all != row[0]|row[1]|row[2] || bits.OnesCount8(all) != 3 {
			t.Fatalf("week %d +%d affixes %04b, want three", week, data.AffixThirdKeyLevel, all)
		}
		if w.runAffixes(data.DiffMythic, 15) != 0 {
			t.Fatal("affixes must only apply to keystone runs")
		}
		if week < data.AffixCount {
			if seen[row[0]] {
				t.Fatalf("week %d repeats lead affix %04b inside one rotation", week, row[0])
			}
			seen[row[0]] = true
		} else if first := mplusTestReset.Add(time.Hour); w.runAffixes(data.DiffMythicPlus, 2) != data.ActiveAffixesForRun(data.DiffMythicPlus, 2, data.AffixWeekIndex(first)) {
			t.Fatal("the rotation must repeat after AffixCount weeks")
		}
	}

	// The affix week flips exactly at the weekly reset, not at midnight.
	before, after := mplusTestReset.Add(-time.Minute), mplusTestReset
	if data.AffixWeekIndex(after) != data.AffixWeekIndex(before)+1 {
		t.Fatalf("week index %d -> %d across the reset", data.AffixWeekIndex(before), data.AffixWeekIndex(after))
	}
	if mplusTestReset.Weekday() != data.LockoutResetWeekday || mplusTestReset.Hour() != data.LockoutResetHourUTC {
		t.Fatalf("reset at %v, want %v %02d:00 UTC", mplusTestReset, data.LockoutResetWeekday, data.LockoutResetHourUTC)
	}
}

func TestTempestAffixGustsTheGroupEveryFifteenSeconds(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffMythicPlus, 0, 1, 2)
	w.keystoneLevel = data.AffixSecondKeyLevel
	w.affixMask = data.AffixTempest
	gust := uint64(w.secToTicks(data.TempestPulseSec))
	countGusts := func() int {
		n := 0
		for _, te := range w.events {
			if te.ev.Kind == protocol.EventPhaseChange && te.ev.Label == "风暴词缀：狂风席卷全队" {
				n++
			}
		}
		return n
	}

	w.events = w.events[:0]
	w.encounterTicks = gust - 1
	w.stepEncounterPressure(w.sortedPeerIDs())
	if countGusts() != 0 {
		t.Fatal("tempest gusted before its 15 s pulse")
	}
	before := make([]float64, len(ps))
	for i, p := range ps {
		before[i] = hp(p)
	}
	w.encounterTicks = gust
	w.stepEncounterPressure(w.sortedPeerIDs())
	if countGusts() != 1 {
		t.Fatalf("tempest gusts at 15 s: %d, want 1", countGusts())
	}
	hit := 0
	for i, p := range ps {
		if hp(p) < before[i] {
			hit++
		}
	}
	if hit == 0 {
		t.Fatal("the tempest gust damaged nobody")
	}

	w.affixMask = 0
	w.events = w.events[:0]
	w.encounterTicks = 2 * gust
	w.stepEncounterPressure(w.sortedPeerIDs())
	if countGusts() != 0 {
		t.Fatal("tempest gusted in a week without the Tempest affix")
	}
}
