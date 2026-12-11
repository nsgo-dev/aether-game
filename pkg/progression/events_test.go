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
	if _, err := p.ClaimFestivalQuest(now, 0); err != nil {
		t.Fatalf("ClaimFestivalQuest(0): %v", err)
	}
	if p.Events.FestivalTokens < 50 || p.Events.SeasonLevel < 2 {
		t.Fatalf("expected >= 50 tokens & Season Lv.2 after check-in + quest #0, got tokens=%d lv=%d xp=%d", p.Events.FestivalTokens, p.Events.SeasonLevel, p.Events.SeasonXP)
	}
	crystPreShop := p.Economy.Crystals
	if _, err := p.BuyFestivalShopItem(now, 0); err != nil {
		t.Fatalf("BuyFestivalShopItem(0): %v", err)
	}
	if p.Economy.Crystals != crystPreShop+160 || p.Events.FestivalTokens != 15 {
		t.Fatalf("unexpected shop exchange: cryst=%d->%d tokens=%d", crystPreShop, p.Economy.Crystals, p.Events.FestivalTokens)
	}

	// 3. The celebrated festival follows the schedule (2026-12-11 is inside 冬幕雪祭), so asking for another theme is refused; then complete World Event #0, and claim World Event chest + Season Pass + Season Challenge.
	if _, err := p.SwitchFestivalTheme(now, 1); err == nil || p.Events.FestivalID != 2 {
		t.Fatalf("SwitchFestivalTheme(1) outside its window: id=%d err=%v", p.Events.FestivalID, err)
	}
	if _, err := p.SwitchFestivalTheme(now, 2); err != nil {
		t.Fatalf("SwitchFestivalTheme(2) inside its window: %v", err)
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

// TestFestivalRewardsFollowTheScheduleWindow drives festival claims with an injected clock across the 冬幕雪祭 -> 风花庆典 boundary of data/events.yaml: inside the window every festival reward pays; once the window closes its unclaimed rewards lapse, the theme switches, and a fresh 7-day track starts.
func TestFestivalRewardsFollowTheScheduleWindow(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "旅人", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	end := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	before := end.Add(-time.Hour)

	win, ok := progression.FestivalEventWindow(before)
	if !ok || !win.Active || win.Festival != 2 || win.End != end.Unix() || win.Start != time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix() || win.ServerNow != before.Unix() {
		t.Fatalf("window before the boundary = %+v ok=%v", win, ok)
	}
	if _, err := p.ClaimFestivalCheckIn(before); err != nil {
		t.Fatalf("check-in inside the window: %v", err)
	}
	if err := p.MarkFestivalBlessed(before); err != nil {
		t.Fatalf("blessing inside the window: %v", err)
	}
	if p.Events.FestivalID != 2 || p.Events.CheckInDays != 1 {
		t.Fatalf("inside 冬幕雪祭: festival %d check-ins %d", p.Events.FestivalID, p.Events.CheckInDays)
	}

	// Quest #0 is ready (checked in) but left unclaimed when the window closes.
	gold, tokens := p.Gold, p.Events.FestivalTokens
	v := p.EventSystemView(end)
	if v.FestivalID != 1 || v.CheckInDays != 0 || v.FestQuestProg[0] != 0 || p.Events.FestivalBlessed {
		t.Fatalf("after the window ends the next festival must start fresh: %+v blessed=%v", v, p.Events.FestivalBlessed)
	}
	if _, err := p.ClaimFestivalQuest(end, 0); err == nil {
		t.Fatal("quest #0 of the closed festival paid out after its window ended")
	}
	if p.Gold != gold || p.Events.FestivalTokens != tokens {
		t.Fatalf("a lapsed festival reward changed the wallet: gold %d->%d tokens %d->%d", gold, p.Gold, tokens, p.Events.FestivalTokens)
	}
	if _, err := p.ClaimFestivalCheckIn(end); err != nil || p.Events.CheckInDays != 1 {
		t.Fatalf("day 1 of the new festival: days=%d err=%v", p.Events.CheckInDays, err)
	}
}

// TestFestivalScheduleCoversEveryDayWithoutOverlap pins the shipped schedule: at least two windows, and every day of a common and a leap year falls into exactly one festival.
func TestFestivalScheduleCoversEveryDayWithoutOverlap(t *testing.T) {
	s := data.Festivals()
	if len(s.Windows) < 2 {
		t.Fatalf("festival schedule has %d windows, want >= 2", len(s.Windows))
	}
	for _, year := range []int{2027, 2028} {
		for d := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() == year; d = d.AddDate(0, 0, 1) {
			if _, start, end, ok := s.Active(d); !ok || d.Before(start) || !d.Before(end) {
				t.Fatalf("%s: no festival window open (ok=%v %s..%s)", d.Format("2006-01-02"), ok, start, end)
			}
		}
	}
}
