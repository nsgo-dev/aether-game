package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
)

func TestLockoutResetCountdownCountsDownToTheWeeklyReset(t *testing.T) {
	reset := data.NextLockoutReset(time.Date(2099, time.March, 1, 0, 0, 0, 0, time.UTC))
	cases := []struct {
		before time.Duration
		want   string
	}{
		{2*24*time.Hour + 3*time.Hour + 15*time.Minute, "2 天 3 小时 15 分后重置"},
		{5*time.Hour + 30*time.Second, "5 小时 1 分后重置"},
		{time.Minute, "0 小时 1 分后重置"},
	}
	for _, c := range cases {
		if got := lockoutResetCountdown(reset.Add(-c.before)); got != c.want {
			t.Fatalf("%v before reset: %q, want %q", c.before, got, c.want)
		}
	}
	// At the reset the countdown restarts for the next week.
	if got := lockoutResetCountdown(reset); got != "7 天 0 小时 0 分后重置" {
		t.Fatalf("at the reset: %q", got)
	}
}

func TestPvPSeasonLineNamesTheSeasonAndDaysLeft(t *testing.T) {
	start := data.PvPSeasonEnd(4)
	if got, want := pvpSeasonLine(start.Add(time.Hour)), "S5 排位赛季 · 28 天后结算并重置积分 · 1v1 与 2v2 共用赛季积分"; got != want {
		t.Fatalf("season line %q, want %q", got, want)
	}
	if got, want := pvpSeasonLine(data.PvPSeasonEnd(5).Add(-time.Hour)), "S5 排位赛季 · 1 天后结算并重置积分 · 1v1 与 2v2 共用赛季积分"; got != want {
		t.Fatalf("season line %q, want %q", got, want)
	}
}
