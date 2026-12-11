package progression_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestQuestSystemAllFiveCategoriesAndLifecycle(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "QuestHero", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// 1. Starter state: Main (enter-spire), Daily (daily-wild-patrol), Weekly (weekly-dungeon-master), World (world-windrise-elites) active.
	if st := p.QuestStateOf("enter-spire"); st != protocol.QuestStateActive {
		t.Fatalf("enter-spire state = %d, want Active", st)
	}
	if st := p.QuestStateOf("daily-wild-patrol"); st != protocol.QuestStateActive {
		t.Fatalf("daily-wild-patrol state = %d, want Active", st)
	}
	if st := p.QuestStateOf("weekly-dungeon-master"); st != protocol.QuestStateActive {
		t.Fatalf("weekly-dungeon-master state = %d, want Active", st)
	}
	if st := p.QuestStateOf("world-windrise-elites"); st != protocol.QuestStateActive {
		t.Fatalf("world-windrise-elites state = %d, want Active", st)
	}
	if !p.IsQuestTracked("enter-spire") || !p.IsQuestTracked("daily-wild-patrol") || !p.IsQuestTracked("world-windrise-elites") {
		t.Fatal("expected starter quests to be tracked by default")
	}

	// Main Story cannot be abandoned.
	mainIdx := p.QuestIndexByID("enter-spire")
	if _, err := p.AbandonQuest(mainIdx); err == nil {
		t.Fatal("expected abandoning Main Story quest to fail")
	}

	// 2. Side Quest lifecycle: Accept -> Talk NPC + Trainer Service -> ReadyClaim -> Claim rewards!
	sideIdx := p.QuestIndexByID("side-trainer-visit")
	if sideIdx < 0 {
		t.Fatal("missing side-trainer-visit quest")
	}
	if p.QuestStateOf("side-trainer-visit") != protocol.QuestStateAvailable {
		t.Fatalf("side-trainer-visit initial state = %d, want Available", p.QuestStateOf("side-trainer-visit"))
	}
	if _, err := p.AcceptQuest(sideIdx); err != nil {
		t.Fatalf("AcceptQuest(side-trainer-visit): %v", err)
	}
	if p.QuestStateOf("side-trainer-visit") != protocol.QuestStateActive {
		t.Fatalf("side-trainer-visit state after accept = %d, want Active", p.QuestStateOf("side-trainer-visit"))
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

	// Abandon + Track toggle on another Side Quest.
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

	// 3. Daily Commissions: Accept all 4 -> Complete all 4 -> Claim all 4 -> Claim 4/4 Milestone Bonus -> Refresh!
	if accepted := p.AcceptAllByCategory(data.QuestCatDaily); accepted != 3 {
		t.Fatalf("AcceptAllByCategory(Daily) = %d, want 3 (since daily-wild-patrol was already active)", accepted)
	}
	// Complete daily-wild-patrol (3 wild mobs)
	for range 3 {
		p.OnOverworldKillCamp("mob-slime-e1", 1, 20, 30, 1)
	}
	// Complete daily-treasure-hunt (1 overworld exploration)
	if _, err := p.OpenChest(0); err != nil {
		t.Fatalf("OpenChest(0): %v", err)
	}
	// Complete daily-dungeon-run (1 dungeon boss)
	if _, err := p.OnBossDefeated("aether-sentinel", "boss-sentinel"); err != nil {
		t.Fatalf("OnBossDefeated: %v", err)
	}
	// Complete daily-social-bond (1 friend gift). Friends are real characters synced from the server registry; there are no seeded NPC friends.
	p.SyncFriends([]string{"岚雀"}, nil, nil)
	if _, err := p.SendFriendGift(0); err != nil {
		t.Fatalf("SendFriendGift(0): %v", err)
	}

	// Daily bonus must fail before all 4 are claimed.
	if _, _, _, _, err := p.ClaimDailyCommissionBonus(); err == nil {
		t.Fatal("expected ClaimDailyCommissionBonus to fail before claiming all 4 dailies")
	}
	dailyIDs := []string{"daily-wild-patrol", "daily-treasure-hunt", "daily-dungeon-run", "daily-social-bond"}
	for _, id := range dailyIDs {
		idx := p.QuestIndexByID(id)
		if p.QuestStateOf(id) != protocol.QuestStateReadyClaim {
			t.Fatalf("daily %q state = %d, want ReadyClaim", id, p.QuestStateOf(id))
		}
		if _, _, _, _, _, err := p.ClaimQuest(idx); err != nil {
			t.Fatalf("ClaimQuest(%s): %v", id, err)
		}
	}
	done, total := p.DailyCompletedCount()
	if done != 4 || total != 4 {
		t.Fatalf("DailyCompletedCount = %d/%d, want 4/4", done, total)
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
	// Duplicate claim must fail.
	if _, _, _, _, err := p.ClaimDailyCommissionBonus(); err == nil {
		t.Fatal("expected duplicate daily bonus claim to fail")
	}

	// 4. Weekly Challenges: Accept remaining, complete weekly-dungeon-master (already 1/3, defeat 2 more bosses), claim!
	if accepted := p.AcceptAllByCategory(data.QuestCatWeekly); accepted != 2 {
		t.Fatalf("AcceptAllByCategory(Weekly) = %d, want 2", accepted)
	}
	for range 2 {
		if _, err := p.OnBossDefeated("glacial-sovereign", "boss-sentinel"); err != nil {
			t.Fatalf("OnBossDefeated weekly: %v", err)
		}
	}
	wkIdx := p.QuestIndexByID("weekly-dungeon-master")
	if p.QuestStateOf("weekly-dungeon-master") != protocol.QuestStateReadyClaim {
		t.Fatalf("weekly-dungeon-master state = %d, want ReadyClaim", p.QuestStateOf("weekly-dungeon-master"))
	}
	if _, _, _, _, _, err := p.ClaimQuest(wkIdx); err != nil {
		t.Fatalf("ClaimQuest(weekly-dungeon-master): %v", err)
	}
	wDone, wTotal := p.WeeklyCompletedCount()
	if wDone != 1 || wTotal != 4 {
		t.Fatalf("WeeklyCompletedCount = %d/%d, want 1/4", wDone, wTotal)
	}

	// 5. World Quests: Accept all -> Defeat 2 Windrise Elites + Dragonfrost World Boss -> Claim!
	if accepted := p.AcceptAllByCategory(data.QuestCatWorld); accepted != 2 {
		t.Fatalf("AcceptAllByCategory(World) = %d, want 2", accepted)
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

	// 6. Snapshot / Restore persistence preserves all 5-tier quest states, claimed IDs, and daily bonus flag!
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

	// 7. Manual Daily & Weekly refresh + date rollover reset cleanly.
	if reset := restored.RefreshDailyQuests(); reset != 4 {
		t.Fatalf("RefreshDailyQuests = %d, want 4", reset)
	}
	if restored.DailyBonusClaimed {
		t.Fatal("expected RefreshDailyQuests to clear DailyBonusClaimed")
	}
	if restored.QuestStateOf("daily-wild-patrol") != protocol.QuestStateAvailable {
		t.Fatalf("expected refreshed daily to be Available, got %d", restored.QuestStateOf("daily-wild-patrol"))
	}
	if reset := restored.RefreshWeeklyQuests(); reset != 4 {
		t.Fatalf("RefreshWeeklyQuests = %d, want 4", reset)
	}
	if restored.QuestStateOf("weekly-dungeon-master") != protocol.QuestStateAvailable {
		t.Fatalf("expected refreshed weekly to be Available, got %d", restored.QuestStateOf("weekly-dungeon-master"))
	}

	// Next-week rollover check.
	nextWeek := time.Now().AddDate(0, 0, 14)
	dReset, wReset := restored.EnsureQuestCycles(nextWeek)
	if !dReset || !wReset {
		t.Fatalf("EnsureQuestCycles(+14d) = (%v, %v), want (true, true)", dReset, wReset)
	}
}
