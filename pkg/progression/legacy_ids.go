package progression

import (
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

// This file is the only place that still spells the content IDs used before Aether renamed its collectibles and quests to original names (see the "Naming" section of README.md). Saves written by earlier builds carry those IDs, so Profile.Restore maps them here; internal/repocheck allows the legacy spellings in this file and nowhere else.

// legacySnapshotFields holds save fields whose JSON keys predate the rename. It is embedded in ProfileSnapshot so encoding/json still decodes old saves; Snapshot never writes it.
type legacySnapshotFields struct {
	// LegacyCollectedSkyseeds is the pre-rename key of CollectedSkyseeds.
	LegacyCollectedSkyseeds map[string]bool `json:"collectedOculi,omitempty"`
}

// legacySkyseedPrefix is the ID prefix every Skyseed had before the rename; the suffix (location) did not change.
const legacySkyseedPrefix = "oculus-"

// legacyQuestIDs maps renamed quest IDs to their current IDs.
var legacyQuestIDs = map[string]string{
	"side-wind-oculi": "side-wind-skyseeds",
}

// legacyObjectiveIDs maps renamed quest objective IDs (per current quest ID) to their current IDs.
var legacyObjectiveIDs = map[string]map[string]string{
	"side-wind-skyseeds": {"collect-oculi": "collect-skyseeds"},
}

// currentSkyseedID returns the current Skyseed ID for a saved ID, mapping the legacy prefix.
func currentSkyseedID(id string) string {
	if rest, ok := strings.CutPrefix(id, legacySkyseedPrefix); ok {
		return "skyseed-" + rest
	}
	return id
}

// currentQuestID returns the current quest ID for a saved quest ID.
func currentQuestID(id string) string {
	if to, ok := legacyQuestIDs[id]; ok {
		return to
	}
	return id
}

// migrateLegacyIDs rewrites the pre-rename content IDs of snap in place so Restore sees only current IDs. It is idempotent: a save that already uses current IDs is left unchanged.
func migrateLegacyIDs(snap *ProfileSnapshot) {
	if len(snap.LegacyCollectedSkyseeds) > 0 {
		if snap.CollectedSkyseeds == nil {
			snap.CollectedSkyseeds = make(map[string]bool, len(snap.LegacyCollectedSkyseeds))
		}
		for k, v := range snap.LegacyCollectedSkyseeds {
			if v {
				snap.CollectedSkyseeds[currentSkyseedID(k)] = true
			}
		}
		snap.LegacyCollectedSkyseeds = nil
	}
	if len(snap.CollectedSkyseeds) > 0 {
		mapped := make(map[string]bool, len(snap.CollectedSkyseeds))
		for k, v := range snap.CollectedSkyseeds {
			if v {
				mapped[currentSkyseedID(k)] = true
			}
		}
		snap.CollectedSkyseeds = mapped
	}
	if len(snap.Quests.Quests) > 0 {
		recs := make([]quest.QuestRecord, len(snap.Quests.Quests))
		for i, rec := range snap.Quests.Quests {
			rec.ID = currentQuestID(rec.ID)
			if objMap := legacyObjectiveIDs[rec.ID]; objMap != nil && len(rec.Progress) > 0 {
				prog := make(map[string]int, len(rec.Progress))
				for obj, n := range rec.Progress {
					if to, ok := objMap[obj]; ok {
						obj = to
					}
					prog[obj] += n
				}
				rec.Progress = prog
			}
			recs[i] = rec
		}
		snap.Quests.Quests = recs
	}
	for _, m := range []*map[string]bool{&snap.TrackedQuests, &snap.ClaimedQuests, &snap.ReadyQuests, &snap.DailyDoneIDs, &snap.WeeklyDoneIDs, &snap.WorldDoneIDs} {
		if len(*m) == 0 {
			continue
		}
		mapped := make(map[string]bool, len(*m))
		for k, v := range *m {
			mapped[currentQuestID(k)] = v
		}
		*m = mapped
	}
}
