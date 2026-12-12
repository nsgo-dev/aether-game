package progression_test

import (
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func questCategoryCount(b *data.Bundle, cat data.QuestCategory, startable func(id string) bool) int {
	n := 0
	for _, q := range b.Quests.Quests {
		if data.MetaForQuest(q.ID).Category == cat && (startable == nil || startable(q.ID)) {
			n++
		}
	}
	return n
}

func TestQuestSystemAllFiveCategoriesAndLifecycle(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "QuestHero", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// 1. A fresh character starts only the story intro; every other quest waits at its giver.
	if st := p.QuestStateOf("main-01-awakening"); st != protocol.QuestStateActive {
		t.Fatalf("main-01-awakening state = %d, want Active", st)
	}
	if !p.IsQuestTracked("main-01-awakening") {
		t.Fatal("expected the story intro to be tracked")
	}
	for _, id := range []string{"enter-spire", "daily-wild-patrol", "weekly-dungeon-master", "world-windrise-elites"} {
		if st := p.QuestStateOf(id); st != protocol.QuestStateAvailable {
			t.Fatalf("%s state = %d, want Available until accepted from its giver", id, st)
		}
	}
	if n := p.ActiveQuestCount(); n != 1 {
		t.Fatalf("ActiveQuestCount = %d, want 1", n)
	}

	// Story quests can be abandoned and re-accepted.
	mainIdx := p.QuestIndexByID("main-01-awakening")
	if _, err := p.AbandonQuest(mainIdx); err != nil {
		t.Fatalf("AbandonQuest(main-01-awakening): %v", err)
	}
	if st := p.QuestStateOf("main-01-awakening"); st != protocol.QuestStateAvailable {
		t.Fatalf("abandoned main-01-awakening state = %d, want Available", st)
	}
	if _, err := p.AcceptQuest(mainIdx); err != nil {
		t.Fatalf("re-accept main-01-awakening: %v", err)
	}
	// The next story step stays locked until the intro is turned in, not merely completed.
	nextIdx := p.QuestIndexByID("main-02-rim-patrol")
	p.OnTalkNPC("QuestKeeper")
	if st := p.QuestStateOf("main-01-awakening"); st != protocol.QuestStateReadyClaim {
		t.Fatalf("main-01-awakening after talk = %d, want ReadyClaim", st)
	}
	if _, err := p.AcceptQuest(nextIdx); err == nil {
		t.Fatal("main-02-rim-patrol accepted before main-01-awakening was turned in")
	}
	if _, _, _, _, _, err := p.ClaimQuest(mainIdx); err != nil {
		t.Fatalf("ClaimQuest(main-01-awakening): %v", err)
	}
	if _, err := p.AcceptQuest(nextIdx); err != nil {
		t.Fatalf("AcceptQuest(main-02-rim-patrol) after turn-in: %v", err)
	}

	// 2. Side Quest lifecycle: Accept -> Talk NPC + Trainer Service -> ReadyClaim -> Claim rewards.
	sideIdx := p.QuestIndexByID("side-trainer-visit")
	if sideIdx < 0 {
		t.Fatal("missing side-trainer-visit quest")
	}
	if _, err := p.AcceptQuest(sideIdx); err != nil {
		t.Fatalf("AcceptQuest(side-trainer-visit): %v", err)
	}
	p.OnTalkNPC("ClassTrainer")
	if p.QuestStateOf("side-trainer-visit") != protocol.QuestStateActive {
		t.Fatalf("expected side-trainer-visit still Active before trainer service")
	}
	p.OnTrainerService()
	if p.QuestStateOf("side-trainer-visit") != protocol.QuestStateReadyClaim {
		t.Fatalf("expected side-trainer-visit ReadyClaim, got %d", p.QuestStateOf("side-trainer-visit"))
	}
	goldBefore := p.Gold
	_, gGain, xpGain, items, _, err := p.ClaimQuest(sideIdx)
	if err != nil {
		t.Fatalf("ClaimQuest(side-trainer-visit): %v", err)
	}
	if gGain <= 0 || xpGain <= 0 || len(items) == 0 || p.Gold != goldBefore+gGain {
		t.Fatalf("unexpected side quest rewards: gold=%d xp=%d items=%v", gGain, xpGain, items)
	}
	if p.QuestStateOf("side-trainer-visit") != protocol.QuestStateClaimed {
		t.Fatalf("side-trainer-visit after claim = %d, want Claimed", p.QuestStateOf("side-trainer-visit"))
	}

	// Abandon + Track toggle on another Side Quest; abandoning returns it to its giver.
	skyseedIdx := p.QuestIndexByID("side-wind-skyseeds")
	if _, err := p.AcceptQuest(skyseedIdx); err != nil {
		t.Fatalf("AcceptQuest(side-wind-skyseeds): %v", err)
	}
	if _, tracked, err := p.ToggleTrackQuest(skyseedIdx); err != nil {
		t.Fatalf("ToggleTrackQuest: %v", err)
	} else if tracked == !p.IsQuestTracked("side-wind-skyseeds") {
		t.Fatal("tracked state mismatch after toggle")
	}
	if _, err := p.AbandonQuest(skyseedIdx); err != nil {
		t.Fatalf("AbandonQuest(side-wind-skyseeds): %v", err)
	}
	if p.QuestStateOf("side-wind-skyseeds") != protocol.QuestStateAvailable {
		t.Fatalf("expected abandoned side quest to return to Available, got %d", p.QuestStateOf("side-wind-skyseeds"))
	}

	// 3. Daily Commissions: a batch accept filtered to one giver takes only that giver's dailies.
	onlyQuestKeeper := func(m data.QuestMeta) bool { return m.GiverNPC == "QuestKeeper" }
	wantKeeper := 0
	for _, q := range bundle.Quests.Quests {
		if m := data.MetaForQuest(q.ID); m.Category == data.QuestCatDaily && m.GiverNPC == "QuestKeeper" {
			wantKeeper++
		}
	}
	if accepted := p.AcceptAllByCategory(data.QuestCatDaily, onlyQuestKeeper); accepted != wantKeeper {
		t.Fatalf("AcceptAllByCategory(Daily, QuestKeeper) = %d, want %d", accepted, wantKeeper)
	}
	for range 3 {
		p.OnOverworldKillCamp("mob-slime-e1", 1, 20, 30, 1)
	}
	if _, err := p.OpenChest(0); err != nil {
		t.Fatalf("OpenChest(0): %v", err)
	}
	if _, err := p.OnBossDefeated("aether-sentinel", "boss-sentinel"); err != nil {
		t.Fatalf("OnBossDefeated: %v", err)
	}
	// Friends are real characters synced from the server registry; there are no seeded NPC friends.
	p.SyncFriends([]string{"岚雀"}, nil, nil)
	if _, err := p.SendFriendGift(0); err != nil {
		t.Fatalf("SendFriendGift(0): %v", err)
	}
	dailyIDs := []string{"daily-wild-patrol", "daily-treasure-hunt", "daily-dungeon-run", "daily-social-bond"}
	for i, id := range dailyIDs {
		if _, _, _, _, err := p.ClaimDailyCommissionBonus(); err == nil {
			t.Fatalf("daily bonus opened after %d of %d turn-ins", i, progression.DailyBonusRequired)
		}
		if p.QuestStateOf(id) != protocol.QuestStateReadyClaim {
			t.Fatalf("daily %q state = %d, want ReadyClaim", id, p.QuestStateOf(id))
		}
		if _, _, _, _, _, err := p.ClaimQuest(p.QuestIndexByID(id)); err != nil {
			t.Fatalf("ClaimQuest(%s): %v", id, err)
		}
	}
	done, total := p.DailyCompletedCount()
	if done != 4 || total != questCategoryCount(bundle, data.QuestCatDaily, nil) || total < 6 {
		t.Fatalf("DailyCompletedCount = %d/%d, want 4/%d (>= 6 dailies)", done, total, questCategoryCount(bundle, data.QuestCatDaily, nil))
	}
	diamondBefore := p.Bag.Count(progression.DailyBonusGemItem)
	bGold, bXP, bShards, _, err := p.ClaimDailyCommissionBonus()
	if err != nil {
		t.Fatalf("ClaimDailyCommissionBonus: %v", err)
	}
	if bGold != progression.DailyBonusGold || bXP != progression.DailyBonusXP || bShards != progression.DailyBonusShards {
		t.Fatalf("unexpected daily bonus: gold=%d xp=%d shards=%d", bGold, bXP, bShards)
	}
	if p.Bag.Count(progression.DailyBonusGemItem) != diamondBefore+1 {
		t.Fatalf("expected +1 %s from daily milestone chest", progression.DailyBonusGemItem)
	}
	if _, _, _, _, err := p.ClaimDailyCommissionBonus(); err == nil {
		t.Fatal("expected duplicate daily bonus claim to fail")
	}

	// 4. Weekly Challenges: weekly-abyssal-sanctum stays locked behind conquer-astral.
	wantWeekly := questCategoryCount(bundle, data.QuestCatWeekly, nil) - 1
	if accepted := p.AcceptAllByCategory(data.QuestCatWeekly, nil); accepted != wantWeekly {
		t.Fatalf("AcceptAllByCategory(Weekly) = %d, want %d", accepted, wantWeekly)
	}
	for range 3 {
		if _, err := p.OnBossDefeated("glacial-sovereign", "boss-sentinel"); err != nil {
			t.Fatalf("OnBossDefeated weekly: %v", err)
		}
	}
	if p.QuestStateOf("weekly-dungeon-master") != protocol.QuestStateReadyClaim {
		t.Fatalf("weekly-dungeon-master state = %d, want ReadyClaim", p.QuestStateOf("weekly-dungeon-master"))
	}
	if _, _, _, _, _, err := p.ClaimQuest(p.QuestIndexByID("weekly-dungeon-master")); err != nil {
		t.Fatalf("ClaimQuest(weekly-dungeon-master): %v", err)
	}
	if wDone, wTotal := p.WeeklyCompletedCount(); wDone != 1 || wTotal < 3 {
		t.Fatalf("WeeklyCompletedCount = %d/%d, want 1/>=3", wDone, wTotal)
	}

	// 5. World Quests: Accept the QuestKeeper bounties -> Defeat 2 Windrise Elites + Dragonfrost World Boss -> Claim.
	if accepted := p.AcceptAllByCategory(data.QuestCatWorld, onlyQuestKeeper); accepted < 2 {
		t.Fatalf("AcceptAllByCategory(World, QuestKeeper) = %d, want >= 2", accepted)
	}
	p.OnOverworldKillCamp("mob-elite-ruins", 4, 95, 120, 5)
	p.OnOverworldKillCamp("mob-elite-cliff", 4, 95, 120, 5)
	p.OnOverworldKillCamp("worldboss-frost", 4, 260, 320, 12)
	if p.QuestStateOf("world-windrise-elites") != protocol.QuestStateReadyClaim {
		t.Fatalf("world-windrise-elites state = %d, want ReadyClaim", p.QuestStateOf("world-windrise-elites"))
	}
	if p.QuestStateOf("world-dragonfrost-boss") != protocol.QuestStateReadyClaim {
		t.Fatalf("world-dragonfrost-boss state = %d, want ReadyClaim", p.QuestStateOf("world-dragonfrost-boss"))
	}
	if _, _, _, _, _, err := p.ClaimQuest(p.QuestIndexByID("world-windrise-elites")); err != nil {
		t.Fatalf("ClaimQuest(world-windrise-elites): %v", err)
	}

	// 6. Snapshot / Restore persistence preserves quest states, claimed IDs, and the daily bonus flag.
	snap := p.Snapshot()
	restored, err := progression.NewProfile(bundle, "QuestHero", 0)
	if err != nil {
		t.Fatalf("NewProfile restored: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !restored.DailyBonusClaimed {
		t.Fatal("expected restored.DailyBonusClaimed == true")
	}
	if restored.QuestStateOf("side-trainer-visit") != protocol.QuestStateClaimed {
		t.Fatalf("restored side-trainer-visit state = %d, want Claimed", restored.QuestStateOf("side-trainer-visit"))
	}
	if restored.QuestStateOf("world-dragonfrost-boss") != protocol.QuestStateReadyClaim {
		t.Fatalf("restored world-dragonfrost-boss state = %d, want ReadyClaim", restored.QuestStateOf("world-dragonfrost-boss"))
	}
	if restored.QuestStateOf("main-02-rim-patrol") != protocol.QuestStateActive {
		t.Fatalf("restored main-02-rim-patrol state = %d, want Active", restored.QuestStateOf("main-02-rim-patrol"))
	}

	// 7. Refresh follows the server clock: nothing resets within the same day or week, everything resets after the rollover.
	now := time.Now()
	if reset := restored.RefreshDailyQuests(now); reset != 0 {
		t.Fatalf("RefreshDailyQuests(same day) = %d, want 0", reset)
	}
	if restored.QuestStateOf("daily-wild-patrol") != protocol.QuestStateClaimed || !restored.DailyBonusClaimed {
		t.Fatal("same-day refresh must not reset a turned-in daily or the daily bonus")
	}
	if reset := restored.RefreshWeeklyQuests(now); reset != 0 {
		t.Fatalf("RefreshWeeklyQuests(same week) = %d, want 0", reset)
	}
	tomorrow := now.AddDate(0, 0, 1)
	if reset := restored.RefreshDailyQuests(tomorrow); reset != questCategoryCount(bundle, data.QuestCatDaily, nil) {
		t.Fatalf("RefreshDailyQuests(tomorrow) = %d, want %d", reset, questCategoryCount(bundle, data.QuestCatDaily, nil))
	}
	if restored.DailyBonusClaimed {
		t.Fatal("expected the day rollover to clear DailyBonusClaimed")
	}
	if restored.QuestStateOf("daily-wild-patrol") != protocol.QuestStateAvailable {
		t.Fatalf("expected refreshed daily to be Available, got %d", restored.QuestStateOf("daily-wild-patrol"))
	}
	nextWeek := now.AddDate(0, 0, 8)
	if reset := restored.RefreshWeeklyQuests(nextWeek); reset != questCategoryCount(bundle, data.QuestCatWeekly, nil) {
		t.Fatalf("RefreshWeeklyQuests(next week) = %d, want %d", reset, questCategoryCount(bundle, data.QuestCatWeekly, nil))
	}
	if restored.QuestStateOf("weekly-dungeon-master") != protocol.QuestStateAvailable {
		t.Fatalf("expected refreshed weekly to be Available, got %d", restored.QuestStateOf("weekly-dungeon-master"))
	}
	dReset, wReset := restored.EnsureQuestCycles(now.AddDate(0, 0, 22))
	if !dReset || !wReset {
		t.Fatalf("EnsureQuestCycles(+22d) = (%v, %v), want (true, true)", dReset, wReset)
	}
}

func TestQuestLogCapsActiveQuests(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Collector", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	var refused []int
	for i := range bundle.Quests.Quests {
		if p.QuestStateOf(bundle.Quests.Quests[i].ID) != protocol.QuestStateAvailable {
			continue
		}
		_, err := p.AcceptQuest(i)
		if errors.Is(err, progression.ErrQuestLogFull) {
			refused = append(refused, i)
		}
	}
	if n := p.ActiveQuestCount(); n != data.MaxActiveQuests {
		t.Fatalf("ActiveQuestCount = %d after accepting everything, want the cap %d", n, data.MaxActiveQuests)
	}
	if len(refused) == 0 {
		t.Fatal("no accept was refused with ErrQuestLogFull past the cap")
	}
	// Abandoning one quest frees a slot for a refused quest.
	for i, q := range bundle.Quests.Quests {
		if p.QuestStateOf(q.ID) == protocol.QuestStateActive {
			if _, err := p.AbandonQuest(i); err != nil {
				t.Fatalf("AbandonQuest(%s): %v", q.ID, err)
			}
			break
		}
	}
	if _, err := p.AcceptQuest(refused[0]); err != nil {
		t.Fatalf("AcceptQuest after abandoning one: %v", err)
	}
	if n := p.ActiveQuestCount(); n != data.MaxActiveQuests {
		t.Fatalf("ActiveQuestCount = %d, want %d", n, data.MaxActiveQuests)
	}
}

func TestQuestProgressReportsObjectiveCountsOnlyWhileActive(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Tracker", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if got := p.QuestProgress("daily-wild-patrol"); got != nil {
		t.Fatalf("QuestProgress(not accepted) = %v, want nil", got)
	}
	if _, err := p.AcceptQuest(p.QuestIndexByID("daily-wild-patrol")); err != nil {
		t.Fatal(err)
	}
	p.OnOverworldKillCamp("mob-slime-e1", 1, 20, 30, 1)
	got := p.QuestProgress("daily-wild-patrol")
	if len(got) == 0 || got[0] != 1 {
		t.Fatalf("QuestProgress after one kill = %v, want first objective 1", got)
	}
	def := bundle.Quests.Quest("daily-wild-patrol")
	if want := data.QuestSummary(*def, protocol.QuestStateActive, got); p.QuestSummaryText(*def) != want {
		t.Fatalf("QuestSummaryText = %q, want the shared data.QuestSummary %q", p.QuestSummaryText(*def), want)
	}
}
