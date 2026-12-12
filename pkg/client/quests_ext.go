package client

import (
	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// mergeQuestExt appends to prof.Quests the quests the server sent in the compact ExtTagQuestProgress field (catalog entries past the fixed protocol.MaxQuests list), rebuilding each QuestView from the shared quest catalog so the UI sees one complete list. A missing or malformed field leaves prof unchanged.
func mergeQuestExt(prof *protocol.ProfileUpdate) {
	raw, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagQuestProgress)
	if !ok {
		return
	}
	entries, err := protocol.DecodeQuestProgress(raw)
	if err != nil {
		return
	}
	book := data.QuestBook()
	for _, e := range entries {
		if int(e.Index) >= len(book.Quests) || int(e.Index) < len(prof.Quests) {
			continue
		}
		def := book.Quests[e.Index]
		progress := make([]int, len(e.Progress))
		for i, v := range e.Progress {
			progress[i] = int(v)
		}
		prof.Quests = append(prof.Quests, protocol.QuestView{
			ID:        def.ID,
			Category:  uint8(data.MetaForQuest(def.ID).Category),
			Title:     def.Title,
			Summary:   data.QuestSummary(def, e.State, progress),
			State:     e.State,
			Completed: e.State == protocol.QuestStateClaimed,
			Tracked:   e.Tracked,
		})
	}
}
