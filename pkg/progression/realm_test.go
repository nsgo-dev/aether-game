package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestRealmPvPFactionsHomesteadLeaderboardsCodexAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "RealmHero", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 1500

	// 1. PvP: results of fights the simulation played out (Arena Elo, Battleground, Duel) & Honor Quartermaster
	startRating := p.Realm.ArenaRating
	d1, h1, _ := p.RecordPvPResult(progression.PvPArena, true, startRating, "对手")
	_, h2, _ := p.RecordPvPResult(progression.PvPBattleground, true, 1000, "对手")
	_, h3, _ := p.RecordPvPResult(progression.PvPDuel, true, 1000, "对手")
	if h1 <= 0 || h2 <= 0 || h3 <= 0 || p.Economy.Honor < 100 {
		t.Fatalf("expected Honor earned from PvP, got %d (%d/%d/%d)", p.Economy.Honor, h1, h2, h3)
	}
	if d1 != 16 || p.Realm.ArenaRating != startRating+16 || p.Realm.ArenaWins != 1 {
		t.Fatalf("an even-rated arena win must add 16 Elo: delta=%d rating=%d->%d wins=%d", d1, startRating, p.Realm.ArenaRating, p.Realm.ArenaWins)
	}
	ratingBefore := p.Realm.ArenaRating
	if d, _, _ := p.RecordPvPResult(progression.PvPPracticeArena, true, 0, "AI 陪练·剑士"); d != 0 || p.Realm.ArenaRating != ratingBefore || p.Realm.ArenaWins != 1 {
		t.Fatalf("practice fights against AI bots must not touch rating or wins: d=%d rating=%d", d, p.Realm.ArenaRating)
	}
	p.Realm.ArenaRating = progression.ArenaMinRating
	p.RecordPvPResult(progression.PvPArena, false, 2000, "对手")
	if p.Realm.ArenaRating != progression.ArenaMinRating {
		t.Fatalf("arena rating must not drop below the floor, got %d", p.Realm.ArenaRating)
	}
	if _, err := p.BuyHonorReward(0); err != nil {
		t.Fatalf("BuyHonorReward(0): %v", err)
	}
	if _, err := p.BuyHonorReward(0); err == nil {
		t.Fatal("expected duplicate BuyHonorReward(0) to fail")
	}

	// 2. Factions: Commission + Tier 0 (Friendly 300) Reward
	_, rep, err := p.CompleteFactionCommission(0)
	if err != nil || rep < 300 {
		t.Fatalf("CompleteFactionCommission(0): rep=%d err=%v", rep, err)
	}
	if _, err := p.ClaimFactionTierReward(0, 0); err != nil {
		t.Fatalf("ClaimFactionTierReward(0,0): %v", err)
	}
	if _, err := p.ClaimFactionTierReward(0, 0); err == nil {
		t.Fatal("expected duplicate Faction reward claim to fail")
	}

	// 3. Starlight Homestead: Build facilities -> Upgrade estate -> Harvest
	if _, lv, err := p.BuildOrUpgradeFacility(0); err != nil || lv != 1 {
		t.Fatalf("BuildOrUpgradeFacility(0): lv=%d err=%v", lv, err)
	}
	if _, lv, err := p.BuildOrUpgradeFacility(3); err != nil || lv != 1 {
		t.Fatalf("BuildOrUpgradeFacility(3): lv=%d err=%v", lv, err)
	}
	if lv, err := p.UpgradeHomesteadLevel(); err != nil || lv != 2 {
		t.Fatalf("UpgradeHomesteadLevel: lv=%d err=%v", lv, err)
	}
	gold, shards, _ := p.HarvestHomestead()
	if gold <= 0 || shards <= 0 || p.Realm.HomeHarvestCount != 1 {
		t.Fatalf("unexpected harvest result: gold=%d shards=%d count=%d", gold, shards, p.Realm.HomeHarvestCount)
	}

	// 4. Leaderboard scores come from the stored profile; the server ranks them (sim.SocialHub). Weekly claim pays by the real rank.
	scores := p.LeaderboardScores()
	if scores.Score(progression.BoardLevel) != uint32(p.Level) || scores.Score(progression.BoardPvPRating) != uint32(p.Realm.ArenaRating) {
		t.Fatalf("leaderboard scores = %+v, want level %d and rating %d", scores, p.Level, p.Realm.ArenaRating)
	}
	if got := progression.ScoresFromSnapshot(p.Snapshot()); got != scores {
		t.Fatalf("ScoresFromSnapshot = %+v, want %+v", got, scores)
	}
	cryst, _, err := p.ClaimWeeklyLeaderboardReward(1)
	if err != nil || cryst != 360 {
		t.Fatalf("ClaimWeeklyLeaderboardReward(1): cryst=%d err=%v", cryst, err)
	}

	// 5. Bestiary Codex: Kill tracking & Study Crystals
	p.RecordCodexKill(5)
	if p.Realm.CodexKills[5] != 1 || p.Realm.CodexUnlockedMask&(1<<5) == 0 {
		t.Fatalf("expected Codex 5 unlocked & kill=1, got %+v", p.Realm)
	}
	crystBefore := p.Economy.Crystals
	if _, err := p.StudyCodexEntry(5); err != nil {
		t.Fatalf("StudyCodexEntry(5): %v", err)
	}
	if p.Economy.Crystals <= crystBefore {
		t.Fatal("expected StudyCodexEntry to grant Crystals")
	}

	// 6. Persistence round-trip via Snapshot/Restore
	snap := p.Snapshot()
	restored, err := progression.NewProfile(bundle, "RealmHero", 0)
	if err != nil {
		t.Fatalf("NewProfile(restored): %v", err)
	}
	restored.Restore(snap)
	if restored.Realm != p.Realm {
		t.Fatalf("RealmState restore mismatch:\ngot  = %+v\nwant = %+v", restored.Realm, p.Realm)
	}
}
