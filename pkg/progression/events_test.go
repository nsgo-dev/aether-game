package progression_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestEventSystemFestivalWorldEventsSeasonPassAndSnapshotRestore(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	// 1. Festival Day 1 check-in grants 300 Crystals, 150 Gold, 20 Tokens, +100 Season XP.
	crystBefore := p.Economy.Crystals
	goldBefore := p.Gold
	dayDef, err := p.ClaimFestivalCheckIn(now)
	if err != nil {
		t.Fatalf("ClaimFestivalCheckIn Day 1: %v", err)
	}
	if dayDef.Day != 1 || p.Economy.Crystals != crystBefore+300 || p.Gold != goldBefore+150 || p.Events.FestivalTokens != 20 {
		t.Fatalf("unexpected Day 1 rewards: cryst=%d->%d gold=%d->%d tokens=%d", crystBefore, p.Economy.Crystals, goldBefore, p.Gold, p.Events.FestivalTokens)
	}
	if _, err := p.ClaimFestivalCheckIn(now); err == nil {
		t.Fatal("expected duplicate same-day Festival check-in to fail")
	}

	// 2. Claim Festival Quest #0 (点亮星灯) -> +30 Tokens (total 50) & buy Festival Shop #0 (35 Tokens -> +160 Crystals).
	if _, err := p.ClaimFestivalQuest(0); err != nil {
		t.Fatalf("ClaimFestivalQuest(0): %v", err)
	}
	if p.Events.FestivalTokens < 50 || p.Events.SeasonLevel < 2 {
		t.Fatalf("expected >= 50 tokens & Season Lv.2 after check-in + quest #0, got tokens=%d lv=%d xp=%d", p.Events.FestivalTokens, p.Events.SeasonLevel, p.Events.SeasonXP)
	}
	crystPreShop := p.Economy.Crystals
	if _, err := p.BuyFestivalShopItem(0); err != nil {
		t.Fatalf("BuyFestivalShopItem(0): %v", err)
	}
	if p.Economy.Crystals != crystPreShop+160 || p.Events.FestivalTokens != 15 {
		t.Fatalf("unexpected shop exchange: cryst=%d->%d tokens=%d", crystPreShop, p.Economy.Crystals, p.Events.FestivalTokens)
	}

	// 3. Switch festival theme, complete World Event #0, and claim World Event chest + Season Pass + Season Challenge!
	if _, err := p.SwitchFestivalTheme(1); err != nil || p.Events.FestivalID != 1 {
		t.Fatalf("SwitchFestivalTheme(1): id=%d err=%v", p.Events.FestivalID, err)
	}
	p.RecordWorldEventCompletion(0)
	if _, err := p.ClaimWorldEventReward(); err != nil {
		t.Fatalf("ClaimWorldEventReward: %v", err)
	}
	if p.Events.WorldEventsCompleted != 1 || p.Events.SeasonRating < 45 {
		t.Fatalf("expected WorldEventsCompleted==1 & SeasonRating>=45, got %+v", p.Events)
	}
	if _, err := p.ClaimSeasonChallenge(0); err != nil {
		t.Fatalf("ClaimSeasonChallenge(0): %v", err)
	}
	claimedTiers := p.ClaimAllSeasonPassTiers()
	if claimedTiers < 3 {
		t.Fatalf("expected >= 3 Season Pass tiers claimed, got %d (lv=%d)", claimedTiers, p.Events.SeasonLevel)
	}

	// 4. Snapshot -> Restore round-trip preserves full EventState.
	snap := p.Snapshot()
	p2, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile #2: %v", err)
	}
	if err := p2.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Events != p.Events {
		t.Fatalf("EventState round-trip mismatch:\ngot  = %+v\nwant = %+v", p2.Events, p.Events)
	}
}
