package client

import (
	"slices"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// mergeWorldMapState completes a ProfileUpdate with the world map state the server sends only when it changes: the explored cells (a whole protocol.ExtTagExplored mask, or the cells protocol.ExtTagExploredAdd adds to the last one) and the quest objective areas (protocol.ExtTagQuestObjectives). The update the session hands out always carries the full current mask and the latest objective list, so readers never see them flicker away between changes. The caller holds s.mu.
func (s *Session) mergeWorldMapState(prof *protocol.ProfileUpdate) {
	if mask, ok := protocol.MergeExplored(s.explored, s.hasExplored, prof.Ext); ok {
		s.explored, s.hasExplored = mask, true
		prof.Ext = protocol.ExtSet(prof.Ext, protocol.ExtTagExplored, protocol.AppendExplored(make([]byte, 0, protocol.ExploredMaskBytes), mask[:]))
	}
	if raw, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagQuestObjectives); ok {
		s.objectives, s.hasObjectives = slices.Clone(raw), true
	} else if s.hasObjectives {
		prof.Ext = protocol.ExtSet(prof.Ext, protocol.ExtTagQuestObjectives, slices.Clone(s.objectives))
	}
}
