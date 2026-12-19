package progression

import (
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

const (
	// DailyBonusRequired is how many Daily Commissions must be turned in during one server day before the daily milestone chest opens.
	DailyBonusRequired = 4
	// DailyBonusGold is the Gold reward of the daily milestone chest.
	DailyBonusGold = 300
	// DailyBonusXP is the XP reward of the daily milestone chest.
	DailyBonusXP = 250
	// DailyBonusShards is the Aether Shard reward of the daily milestone chest.
	DailyBonusShards = 6
	// DailyBonusGemItem is the bonus gem item granted by the daily milestone chest.
	DailyBonusGemItem = "gem-diamond"
)

// ErrQuestLogFull is returned by AcceptQuest when the quest log already holds data.MaxActiveQuests quests in progress or waiting to be turned in.
var ErrQuestLogFull = fmt.Errorf("progression: quest log is full (%d quests)", data.MaxActiveQuests)

// DailyCycleKey returns the UTC calendar day key (YYYY-MM-DD) for daily quest resets.
func DailyCycleKey(t time.Time) string {
	return t.UTC().Format("2006-01-02")
}

// WeeklyCycleKey returns the UTC ISO-week key (YYYY-Www) for weekly quest resets.
func WeeklyCycleKey(t time.Time) string {
	year, week := t.UTC().ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

func (p *Profile) initQuestTracking(now time.Time) {
	if p.TrackedQuests == nil {
		p.TrackedQuests = make(map[string]bool)
	}
	if p.ClaimedQuests == nil {
		p.ClaimedQuests = make(map[string]bool)
	}
	if p.ReadyQuests == nil {
		p.ReadyQuests = make(map[string]bool)
	}
	if p.DailyDoneIDs == nil {
		p.DailyDoneIDs = make(map[string]bool)
	}
	if p.WeeklyDoneIDs == nil {
		p.WeeklyDoneIDs = make(map[string]bool)
	}
	if p.WorldDoneIDs == nil {
		p.WorldDoneIDs = make(map[string]bool)
	}
	if p.DailyCycle == "" {
		p.DailyCycle = DailyCycleKey(now)
	}
	if p.WeeklyCycle == "" {
		p.WeeklyCycle = WeeklyCycleKey(now)
	}

	// Every quest except the autoStart story intro is accepted from its giver NPC, so a fresh character only tracks the intro.
	for _, q := range p.questDefs() {
		if q.AutoStart && p.Quests.State(q.ID) == quest.Active {
			p.TrackedQuests[q.ID] = true
		}
	}
}

func (p *Profile) questDefs() []quest.Quest {
	if p.bundle == nil || p.bundle.Quests == nil {
		return nil
	}
	return p.bundle.Quests.Quests
}

// ActiveQuestCount returns how many quests occupy the quest log: quests in progress plus completed quests waiting to be turned in. AcceptQuest refuses a new quest once it reaches data.MaxActiveQuests.
func (p *Profile) ActiveQuestCount() int {
	n := 0
	for _, q := range p.questDefs() {
		st := p.QuestStateOf(q.ID)
		if st == protocol.QuestStateActive || st == protocol.QuestStateReadyClaim {
			n++
		}
	}
	return n
}

// QuestProgress returns the progress of each objective of questID in definition order while the quest is in progress, or nil otherwise.
func (p *Profile) QuestProgress(questID string) []int {
	if p.Quests == nil || p.Quests.State(questID) != quest.Active {
		return nil
	}
	objs := p.Quests.Objectives(questID)
	out := make([]int, len(objs))
	for i, o := range objs {
		out[i] = o.Progress
	}
	return out
}

// QuestPrereqsTurnedIn reports whether every prerequisite of def has been turned in (claimed), not merely completed: a story step opens only after the previous step was handed in to its NPC.
func (p *Profile) QuestPrereqsTurnedIn(def quest.Quest) bool {
	for _, req := range def.Requires {
		if p.QuestStateOf(req) != protocol.QuestStateClaimed {
			return false
		}
	}
	return true
}

// EnsureQuestCycles checks whether the UTC day or ISO week rolled over since the
// last save and resets Daily/World or Weekly quest cycles accordingly.
func (p *Profile) EnsureQuestCycles(now time.Time) (dailyReset, weeklyReset bool) {
	day := DailyCycleKey(now)
	week := WeeklyCycleKey(now)
	if p.DailyCycle == "" {
		p.DailyCycle = day
	} else if p.DailyCycle != day {
		p.DailyCycle = day
		p.DailyBonusClaimed = false
		p.DailyRandomClaimed = false
		p.Guild.CheckedInToday = p.GuildCheckInDate == day
		if p.FriendGiftDate != day {
			p.FriendGiftDate = day
			p.FriendGiftsSentToday = 0
			p.FriendGiftsClaimedToday = 0
			for i := range p.Friends {
				p.Friends[i].GiftedToday = false
			}
		}
		p.resetCategoryCycle(data.QuestCatDaily)
		p.resetCategoryCycle(data.QuestCatWorld)
		dailyReset = true
	}
	if p.WeeklyCycle == "" {
		p.WeeklyCycle = week
	} else if p.WeeklyCycle != week {
		p.WeeklyCycle = week
		p.resetCategoryCycle(data.QuestCatWeekly)
		weeklyReset = true
	}
	return dailyReset, weeklyReset
}

func (p *Profile) resetCategoryCycle(cat data.QuestCategory) int {
	if p.bundle == nil || p.bundle.Quests == nil {
		return 0
	}
	count := 0
	for _, q := range p.bundle.Quests.Quests {
		if data.MetaForQuest(q.ID).Category != cat {
			continue
		}
		if p.Quests.State(q.ID) == quest.Active {
			_ = p.Quests.Abandon(q.ID)
		}
		delete(p.ReadyQuests, q.ID)
		delete(p.ClaimedQuests, q.ID)
		switch cat {
		case data.QuestCatDaily:
			delete(p.DailyDoneIDs, q.ID)
		case data.QuestCatWeekly:
			delete(p.WeeklyDoneIDs, q.ID)
		case data.QuestCatWorld:
			delete(p.WorldDoneIDs, q.ID)
		}
		count++
	}
	return count
}

// QuestStateOf returns the authoritative protocol.QuestState* value for questID.
func (p *Profile) QuestStateOf(questID string) uint8 {
	if p.ReadyQuests[questID] {
		return protocol.QuestStateReadyClaim
	}
	st := p.Quests.State(questID)
	if st == quest.Active {
		return protocol.QuestStateActive
	}
	meta := data.MetaForQuest(questID)
	switch meta.Category {
	case data.QuestCatMain:
		if st == quest.Completed || p.ClaimedQuests[questID] {
			return protocol.QuestStateClaimed
		}
	case data.QuestCatSide:
		if p.ClaimedQuests[questID] || st == quest.Completed {
			return protocol.QuestStateClaimed
		}
	case data.QuestCatDaily:
		if p.DailyDoneIDs[questID] {
			return protocol.QuestStateClaimed
		}
	case data.QuestCatWeekly:
		if p.WeeklyDoneIDs[questID] {
			return protocol.QuestStateClaimed
		}
	case data.QuestCatWorld:
		if p.WorldDoneIDs[questID] {
			return protocol.QuestStateClaimed
		}
	}
	return protocol.QuestStateAvailable
}

// IsQuestTracked reports whether questID is pinned to the live HUD tracker.
func (p *Profile) IsQuestTracked(questID string) bool {
	return p.TrackedQuests[questID]
}

// QuestIndexByID returns the catalog index (0..N-1) of questID, or -1 if unknown.
func (p *Profile) QuestIndexByID(questID string) int {
	if p.bundle == nil || p.bundle.Quests == nil {
		return -1
	}
	for i, q := range p.bundle.Quests.Quests {
		if q.ID == questID {
			return i
		}
	}
	return -1
}

// AcceptQuest starts an available quest by catalog index.
func (p *Profile) AcceptQuest(idx int) (string, error) {
	if p.bundle == nil || p.bundle.Quests == nil {
		return "", fmt.Errorf("progression: quest book unavailable")
	}
	quests := p.bundle.Quests.Quests
	if idx < 0 || idx >= len(quests) {
		return "", fmt.Errorf("progression: invalid quest index %d", idx)
	}
	def := quests[idx]
	st := p.QuestStateOf(def.ID)
	if st == protocol.QuestStateActive {
		return def.Title, fmt.Errorf("progression: quest %q already active", def.ID)
	}
	if st == protocol.QuestStateReadyClaim {
		return def.Title, fmt.Errorf("progression: quest %q ready to claim", def.ID)
	}
	if st == protocol.QuestStateClaimed {
		return def.Title, fmt.Errorf("progression: quest %q already completed in this cycle", def.ID)
	}
	if !p.QuestPrereqsTurnedIn(def) || !p.Quests.CanStart(def.ID) {
		return def.Title, fmt.Errorf("progression: prerequisites not met for %q", def.ID)
	}
	if p.ActiveQuestCount() >= data.MaxActiveQuests {
		return def.Title, ErrQuestLogFull
	}
	if err := p.Quests.Start(def.ID); err != nil {
		return def.Title, err
	}
	delete(p.ReadyQuests, def.ID)
	meta := data.MetaForQuest(def.ID)
	if meta.AutoTrack || p.countActiveTrackedNonMain() < 2 {
		p.TrackedQuests[def.ID] = true
	}
	return def.Title, nil
}

func (p *Profile) countActiveTrackedNonMain() int {
	n := 0
	for id, tracked := range p.TrackedQuests {
		if !tracked {
			continue
		}
		if data.MetaForQuest(id).Category == data.QuestCatMain {
			continue
		}
		st := p.QuestStateOf(id)
		if st == protocol.QuestStateActive || st == protocol.QuestStateReadyClaim {
			n++
		}
	}
	return n
}

// AbandonQuest drops an in-progress quest by catalog index and its progress; the quest returns to its giver, who offers it again. Story quests can be abandoned too, since every story step has a giver to re-accept it from.
func (p *Profile) AbandonQuest(idx int) (string, error) {
	if p.bundle == nil || p.bundle.Quests == nil {
		return "", fmt.Errorf("progression: quest book unavailable")
	}
	quests := p.bundle.Quests.Quests
	if idx < 0 || idx >= len(quests) {
		return "", fmt.Errorf("progression: invalid quest index %d", idx)
	}
	def := quests[idx]
	if p.Quests.State(def.ID) != quest.Active {
		return def.Title, fmt.Errorf("progression: quest %q is not active", def.ID)
	}
	if err := p.Quests.Abandon(def.ID); err != nil {
		return def.Title, err
	}
	delete(p.TrackedQuests, def.ID)
	delete(p.ReadyQuests, def.ID)
	return def.Title, nil
}

// ClaimQuest grants the Gold, XP, and Item rewards for a completed quest in QuestStateReadyClaim.
func (p *Profile) ClaimQuest(idx int) (title string, gold int, xp int, items []string, leveledUp bool, err error) {
	if p.bundle == nil || p.bundle.Quests == nil {
		return "", 0, 0, nil, false, fmt.Errorf("progression: quest book unavailable")
	}
	quests := p.bundle.Quests.Quests
	if idx < 0 || idx >= len(quests) {
		return "", 0, 0, nil, false, fmt.Errorf("progression: invalid quest index %d", idx)
	}
	def := quests[idx]
	if p.QuestStateOf(def.ID) != protocol.QuestStateReadyClaim {
		return def.Title, 0, 0, nil, false, fmt.Errorf("progression: quest %q is not ready to claim", def.ID)
	}
	// Item rewards go to the bag, then the warehouse, then the mail queue; when none of them can take every item the claim is refused and the quest stays ready to claim.
	var rewardItems []ItemQty
	for _, rew := range def.Rewards {
		if rew.Kind == "item" && rew.ID != "" && rew.Quantity() > 0 {
			rewardItems = append(rewardItems, ItemQty{ItemID: rew.ID, Qty: rew.Quantity()})
		}
	}
	if !p.CanDeliverItems(rewardItems, 0) {
		return def.Title, 0, 0, nil, false, ErrNoRoomForDelivery
	}
	delete(p.ReadyQuests, def.ID)
	p.ClaimedQuests[def.ID] = true

	meta := data.MetaForQuest(def.ID)
	switch meta.Category {
	case data.QuestCatDaily:
		p.DailyDoneIDs[def.ID] = true
	case data.QuestCatWeekly:
		p.WeeklyDoneIDs[def.ID] = true
	case data.QuestCatWorld:
		p.WorldDoneIDs[def.ID] = true
	}

	for _, rew := range def.Rewards {
		qty := rew.Quantity()
		switch rew.Kind {
		case "gold":
			gold += qty
			p.creditGold(qty)
		case "xp":
			xp += qty
		case "item":
			if rew.ID != "" && qty > 0 {
				p.grantItem(rew.ID, qty, "任务奖励", "任务奖励补发")
				itemName := rew.ID
				if itemDef, ok := p.bundle.Items.Item(rew.ID); ok && itemDef.Name != "" {
					itemName = itemDef.Name
				}
				items = append(items, fmt.Sprintf("%s x%d", itemName, qty))
			}
		}
	}
	if meta.Category == data.QuestCatWeekly {
		if id, ok := p.grantWeeklyQuestEndgamePiece(); ok {
			items = append(items, p.itemDisplayName(id)+" x1")
		}
	}
	leveledUp = p.AddXP(xp)
	delete(p.TrackedQuests, def.ID)
	p.Quests.StartReady()
	return def.Title, gold, xp, items, leveledUp, nil
}

// ToggleTrackQuest pins or unpins a quest on the live HUD tracker.
func (p *Profile) ToggleTrackQuest(idx int) (string, bool, error) {
	if p.bundle == nil || p.bundle.Quests == nil {
		return "", false, fmt.Errorf("progression: quest book unavailable")
	}
	quests := p.bundle.Quests.Quests
	if idx < 0 || idx >= len(quests) {
		return "", false, fmt.Errorf("progression: invalid quest index %d", idx)
	}
	def := quests[idx]
	next := !p.TrackedQuests[def.ID]
	if next {
		p.TrackedQuests[def.ID] = true
	} else {
		delete(p.TrackedQuests, def.ID)
	}
	return def.Title, next, nil
}

// AcceptAllByCategory accepts every available quest in cat whose metadata passes allow (the server passes a giver-in-range check; nil allows every quest). For World Quests, if all World Quests were already claimed today, it resets the world bounty rotation so players can replay continental bosses on demand.
func (p *Profile) AcceptAllByCategory(cat data.QuestCategory, allow func(data.QuestMeta) bool) int {
	if p.bundle == nil || p.bundle.Quests == nil {
		return 0
	}
	accepted := 0
	quests := p.bundle.Quests.Quests
	for i, q := range quests {
		meta := data.MetaForQuest(q.ID)
		if meta.Category != cat || (allow != nil && !allow(meta)) {
			continue
		}
		if p.QuestStateOf(q.ID) == protocol.QuestStateAvailable {
			if _, err := p.AcceptQuest(i); err == nil {
				accepted++
			}
		}
	}
	if accepted == 0 && cat == data.QuestCatWorld {
		// Allow replaying completed World Quests if none are currently active or ready.
		anyActiveOrReady := false
		for _, q := range quests {
			if data.MetaForQuest(q.ID).Category != data.QuestCatWorld {
				continue
			}
			st := p.QuestStateOf(q.ID)
			if st == protocol.QuestStateActive || st == protocol.QuestStateReadyClaim {
				anyActiveOrReady = true
				break
			}
		}
		if !anyActiveOrReady {
			p.resetCategoryCycle(data.QuestCatWorld)
			for i, q := range quests {
				meta := data.MetaForQuest(q.ID)
				if meta.Category != data.QuestCatWorld || (allow != nil && !allow(meta)) {
					continue
				}
				if _, err := p.AcceptQuest(i); err == nil {
					accepted++
				}
			}
		}
	}
	return accepted
}

// RefreshDailyQuests synchronizes the Daily Commissions with the server clock now: when the UTC day rolled over since the last reset it resets the dailies and the milestone chest and returns how many dailies were reset; within the same day it returns 0, so the reset cannot be repeated on demand.
func (p *Profile) RefreshDailyQuests(now time.Time) int {
	if p.DailyCycle == DailyCycleKey(now) {
		return 0
	}
	before := p.categoryCount(data.QuestCatDaily)
	p.EnsureQuestCycles(now)
	return before
}

// RefreshWeeklyQuests synchronizes the Weekly Challenges with the server clock now: it resets them only when the UTC ISO week rolled over since the last reset and returns how many were reset, otherwise 0.
func (p *Profile) RefreshWeeklyQuests(now time.Time) int {
	if p.WeeklyCycle == WeeklyCycleKey(now) {
		return 0
	}
	before := p.categoryCount(data.QuestCatWeekly)
	p.EnsureQuestCycles(now)
	return before
}

func (p *Profile) categoryCount(cat data.QuestCategory) int {
	n := 0
	for _, q := range p.questDefs() {
		if data.MetaForQuest(q.ID).Category == cat {
			n++
		}
	}
	return n
}

// DailyCompletedCount returns (claimedDailyCount, totalDailyQuests).
func (p *Profile) DailyCompletedCount() (done, total int) {
	if p.bundle == nil || p.bundle.Quests == nil {
		return 0, 0
	}
	for _, q := range p.bundle.Quests.Quests {
		if data.MetaForQuest(q.ID).Category != data.QuestCatDaily {
			continue
		}
		total++
		if p.DailyDoneIDs[q.ID] {
			done++
		}
	}
	return done, total
}

// WeeklyCompletedCount returns (claimedWeeklyCount, totalWeeklyQuests).
func (p *Profile) WeeklyCompletedCount() (done, total int) {
	if p.bundle == nil || p.bundle.Quests == nil {
		return 0, 0
	}
	for _, q := range p.bundle.Quests.Quests {
		if data.MetaForQuest(q.ID).Category != data.QuestCatWeekly {
			continue
		}
		total++
		if p.WeeklyDoneIDs[q.ID] {
			done++
		}
	}
	return done, total
}

// ClaimDailyCommissionBonus awards the daily milestone chest once per server day, after DailyBonusRequired Daily Commissions were turned in that day.
func (p *Profile) ClaimDailyCommissionBonus() (gold, xp, shards int, leveledUp bool, err error) {
	done, total := p.DailyCompletedCount()
	if total == 0 || done < min(DailyBonusRequired, total) {
		return 0, 0, 0, false, fmt.Errorf("progression: turn in %d daily commissions first (%d done)", DailyBonusRequired, done)
	}
	if p.DailyBonusClaimed {
		return 0, 0, 0, false, fmt.Errorf("progression: daily commission bonus already claimed")
	}
	p.DailyBonusClaimed = true
	p.creditGold(DailyBonusGold)
	p.grantItem("aether-shard", DailyBonusShards, "每日委托", "每日委托奖励补发")
	p.grantItem(DailyBonusGemItem, 1, "每日委托", "每日委托奖励补发")
	leveledUp = p.AddXP(DailyBonusXP)
	return DailyBonusGold, DailyBonusXP, DailyBonusShards, leveledUp, nil
}

// RecordQuestEvent feeds a quest.Event into the character's quest log and applies
// any auto-claimed XP rewards, returning IDs of quests completed by this event.
func (p *Profile) RecordQuestEvent(ev quest.Event) []string {
	if p.Quests == nil {
		return nil
	}
	p.pendingCompleted = nil
	p.pendingXP = 0
	p.Quests.Handle(ev)
	if p.pendingXP > 0 {
		p.AddXP(p.pendingXP)
		p.pendingXP = 0
	}
	return append([]string(nil), p.pendingCompleted...)
}

// OnTalkNPC advances talk objectives matching npcNode (e.g. "ClassTrainer", "QuestKeeper").
func (p *Profile) OnTalkNPC(npcNode string) []string {
	if npcNode == "" {
		return nil
	}
	return p.RecordQuestEvent(quest.Talked{Character: npcNode}.Event())
}

// OnTrainerService advances Class Trainer mastery objectives (skill upgrade or blessing).
func (p *Profile) OnTrainerService() []string {
	return p.RecordQuestEvent(quest.Collected{Item: "trainer-session", Amount: 1}.Event())
}

// OnOverworldKillCamp grants Gold, XP, and Aether Shards for defeating a specific
// overworld monster camp and advances Daily, Weekly, and World Quest defeat objectives.
func (p *Profile) OnOverworldKillCamp(campID string, campKind uint8, gold, xp, shards int) RewardSummary {
	p.pendingCompleted = nil
	p.pendingXP = 0
	p.creditGold(gold)
	p.Achievements.Stats.TotalKills++
	if campKind >= 4 {
		p.Achievements.Stats.WorldBossKills++
	}
	if gold > 0 {
		p.Achievements.Stats.TotalGoldEarned += uint64(gold)
	}
	p.AddSeasonXP(25)
	if shards > 0 {
		p.AddBagItemOrMail("aether-shard", shards, "野外狩猎", "野怪战利品补发")
		p.Quests.Handle(quest.Collected{Item: "aether-shard", Amount: shards}.Event())
	}
	p.Quests.Handle(quest.Defeated{Enemy: "any-wild-mob", Amount: 1}.Event())
	if campID != "" {
		p.Quests.Handle(quest.Defeated{Enemy: campID, Amount: 1}.Event())
	}
	if campKind >= 4 && !strings.HasPrefix(campID, "worldboss-") {
		p.Quests.Handle(quest.Defeated{Enemy: "windrise-elite", Amount: 1}.Event())
	}
	totalXP := xp + p.pendingXP
	leveled := p.AddXP(totalXP)
	return RewardSummary{
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		GoldGained:      gold,
		XPGained:        totalXP,
		LeveledUp:       leveled,
	}
}

// OnOverworldKillPackFollower credits the kill of a camp pack member other than its leader: only its share of the camp's gold and XP. Season XP, shards, loot and quest kill credit are paid once per camp through the leader's OnOverworldKillCamp, so a pack of several monsters pays what one camp did.
func (p *Profile) OnOverworldKillPackFollower(gold, xp int) RewardSummary {
	p.pendingCompleted = nil
	p.pendingXP = 0
	got := p.creditGold(gold)
	p.Achievements.Stats.TotalKills++
	if got > 0 {
		p.Achievements.Stats.TotalGoldEarned += uint64(got)
	}
	leveled := p.AddXP(xp)
	return RewardSummary{GoldGained: got, XPGained: xp, LeveledUp: leveled}
}

// QuestSummaryText builds a concise human-readable objective progress string for def.
// The client rebuilds the same text with data.QuestSummary for quests carried in the compact extension field.
func (p *Profile) QuestSummaryText(def quest.Quest) string {
	return data.QuestSummary(def, p.QuestStateOf(def.ID), p.QuestProgress(def.ID))
}

// QuestRewardPreview formats Gold, XP, and Item rewards for quest card display.
func (p *Profile) QuestRewardPreview(def quest.Quest) string {
	parts := make([]string, 0, len(def.Rewards))
	for _, rew := range def.Rewards {
		qty := rew.Quantity()
		switch rew.Kind {
		case "gold":
			parts = append(parts, fmt.Sprintf("%d 金币", qty))
		case "xp":
			parts = append(parts, fmt.Sprintf("%d 经验", qty))
		case "item":
			name := rew.ID
			if p != nil && p.bundle != nil {
				if itemDef, ok := p.bundle.Items.Item(rew.ID); ok && itemDef.Name != "" {
					name = itemDef.Name
				}
			}
			if qty > 1 {
				parts = append(parts, fmt.Sprintf("%s x%d", name, qty))
			} else {
				parts = append(parts, name)
			}
		}
	}
	return strings.Join(parts, " · ")
}
