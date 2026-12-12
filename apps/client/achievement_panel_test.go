package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestAchStatusMergesTheFixedViewWithTheExtension(t *testing.T) {
	prof := &protocol.ProfileUpdate{Achievements: &protocol.AchievementSystemView{CompletedMask: 1 << 6, ClaimedMask: 0}}
	prof.Achievements.Progress[6] = 3
	if s := achStatusOf(prof); !s.done(6) || s.ready() != 1 || s.progress[6] != 3 {
		t.Fatalf("fixed view only: %+v", s)
	}

	extra := make([]uint32, progression.AchievementCount-protocol.MaxAchievements)
	extra[36-protocol.MaxAchievements] = 4
	completed := uint64(1)<<6 | uint64(1)<<40
	prof.Ext = protocol.ExtSet(nil, protocol.ExtTagAchievements, protocol.AppendAchievementExt(nil, completed, 1<<40, extra, protocol.MaxAchievements))
	s := achStatusOf(prof)
	if !s.done(40) || !s.claimedAt(40) || s.ready() != 1 || s.progress[36] != 4 || s.progress[6] != 3 {
		t.Fatalf("merged status: completed %#x claimed %#x progress36 %d progress6 %d", s.completed, s.claimed, s.progress[36], s.progress[6])
	}

	prof.Ext = protocol.ExtSet(nil, protocol.ExtTagAchievements, []byte{1, 2})
	if s := achStatusOf(prof); s.done(40) || !s.done(6) {
		t.Fatal("a malformed extension must fall back to the fixed view")
	}
}

func TestAchievementOutfitRewardsNameTheWardrobeOutfit(t *testing.T) {
	n := 0
	for _, def := range progression.AchievementCatalog {
		if def.RewardOutfit == 0 {
			continue
		}
		n++
		idx := int(def.RewardOutfit) - 1
		if idx >= len(aeloriaOutfits) || aeloriaOutfits[idx].name != def.RewardOutfitName || int(aeloriaOutfits[idx].id) != idx {
			t.Errorf("%s rewards outfit %d named %q, wardrobe has %+v", def.ID, idx, def.RewardOutfitName, aeloriaOutfits[min(idx, len(aeloriaOutfits)-1)].name)
		}
		if !strings.Contains(progression.AchievementRewardText(def), def.RewardOutfitName) {
			t.Errorf("%s reward text %q omits the outfit", def.ID, progression.AchievementRewardText(def))
		}
	}
	if n == 0 {
		t.Fatal("no achievement rewards an outfit")
	}
}

func TestFestivalCountdownTextReadsTheServerWindow(t *testing.T) {
	now := time.Date(2027, 2, 27, 22, 0, 0, 0, time.UTC)
	end := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	prof := &protocol.ProfileUpdate{}
	if got := festivalCountdownText(prof, now); got != "" {
		t.Fatalf("no window field: %q", got)
	}
	prof.Ext = protocol.ExtSet(nil, protocol.ExtTagEventWindow, protocol.AppendEventWindow(nil, protocol.EventWindow{ServerNow: now.Unix(), Start: end.AddDate(0, -3, 0).Unix(), End: end.Unix(), Festival: 2, Active: true}))
	if got := festivalCountdownText(prof, now); !strings.Contains(got, "03-01") || !strings.Contains(got, "1 天 2 小时") {
		t.Fatalf("open window text %q", got)
	}
	prof.Ext = protocol.ExtSet(nil, protocol.ExtTagEventWindow, protocol.AppendEventWindow(nil, protocol.EventWindow{ServerNow: now.Unix(), Start: now.Add(90 * time.Minute).Unix(), End: end.Unix(), Festival: 1}))
	if got := festivalCountdownText(prof, now); !strings.Contains(got, progression.FestivalCatalog[1].Name) || !strings.Contains(got, "1 小时 30 分") {
		t.Fatalf("next window text %q", got)
	}
	// The countdown keeps ticking on the server clock between profile updates: an hour later on that clock it reads 30 minutes, whatever the stale window stamp says.
	if got := festivalCountdownText(prof, now.Add(time.Hour)); !strings.Contains(got, "0 小时 30 分") {
		t.Fatalf("an hour later on the server clock the text is %q", got)
	}
	defer setCurrentLocale(localeZhCN)
	if !setCurrentLocale(localeEn) {
		t.Fatal("en locale missing")
	}
	if got := festivalCountdownText(prof, now); !strings.Contains(got, "Next:") || !strings.Contains(got, "1h 30m") {
		t.Fatalf("en next window text %q", got)
	}
}
