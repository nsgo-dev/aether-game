package sim

import (
	"bytes"
	"math/bits"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

const (
	// exploreEveryTicks is how often the open world reveals the map cells around each player (3 times a second at the default 30 Hz tick).
	exploreEveryTicks = 10
	// exploreSendEverySec rate limits the profile updates that carry newly explored cells: a player crossing the continent gets at most one every this many seconds.
	exploreSendEverySec = 2
	// questObjectiveDefaultRadius is the area drawn around an objective whose target has no area of its own (a monster camp, a gather node, an NPC).
	questObjectiveDefaultRadius float32 = 18
	// questTurnInRadius is the area drawn around a turn-in NPC.
	questTurnInRadius float32 = 5
)

// exploreRuntime is one player's pending exploration update and the world map state its client already holds.
type exploreRuntime struct {
	// dirty is set when cells were explored since the last profile update that carried them.
	dirty bool
	// sentTick is the tick the last exploration update was queued.
	sentTick uint64
	// sent is the explored mask the client was last sent (valid when sentAny); objectives the last objective list payload (valid when objectivesSent).
	sent           world.ExploreMask
	sentAny        bool
	objectives     []byte
	objectivesSent bool
}

// withWorldMapExt adds the world map state that changed since p's last profile update: the whole explored mask on the first update and when too many cells were added at once (protocol.ExtTagExplored), the newly explored cells otherwise (protocol.ExtTagExploredAdd), and the quest objective areas when the list changed (protocol.ExtTagQuestObjectives). The client keeps what an update leaves out (client.Session), so a steady world map costs no bandwidth.
func (w *World) withWorldMapExt(p *playerState, upd protocol.ProfileUpdate) protocol.ProfileUpdate {
	prof := p.profile
	ex := &p.explore
	if mask := prof.Explored; !ex.sentAny || mask != ex.sent {
		var added []uint16
		if ex.sentAny {
			for i, b := range mask {
				for nb := b &^ ex.sent[i]; nb != 0; nb &= nb - 1 {
					added = append(added, uint16(i*8+bits.TrailingZeros8(nb)))
				}
			}
		}
		if ex.sentAny && len(added) <= protocol.MaxExploredAdd {
			upd.Ext = protocol.ExtSet(upd.Ext, protocol.ExtTagExploredAdd, protocol.AppendExploredAdd(nil, added))
		} else {
			upd.Ext = protocol.ExtSet(upd.Ext, protocol.ExtTagExplored, prof.ExploredPayload())
		}
		ex.sent, ex.sentAny = mask, true
	}
	// Any update carries the cells explored so far, so a pending exploration update is satisfied by it.
	ex.dirty = false
	objectives := protocol.AppendQuestObjectives(nil, w.questObjectiveAreas(p))
	if !ex.objectivesSent || !bytes.Equal(objectives, ex.objectives) {
		upd.Ext = protocol.ExtSet(upd.Ext, protocol.ExtTagQuestObjectives, objectives)
		ex.objectives, ex.objectivesSent = objectives, true
	}
	return upd
}

// stepExploration reveals the world map cells around every human in the open world (progression.Profile.RevealExplored), saves the profile when cells were new, and queues a profile update carrying the new mask at most every exploreSendEverySec.
func (w *World) stepExploration() {
	if w.zone != protocol.ZoneHub || w.tick%exploreEveryTicks != 0 {
		return
	}
	every := uint64(max(1, w.tickRate) * exploreSendEverySec)
	for _, p := range w.humanPlayers {
		if p.profile == nil {
			continue
		}
		if p.profile.RevealExplored(p.x, p.z) > 0 {
			p.explore.dirty = true
			w.persistProfile(p)
		}
		if p.explore.dirty && (p.explore.sentTick == 0 || w.tick >= p.explore.sentTick+every) {
			p.explore.dirty = false
			p.explore.sentTick = w.tick
			w.markProfileNotice(p.peerID, "")
		}
	}
}

// questObjectiveAreas lists where p's quests send it next, for the world map and the minimap arrow (protocol.ExtTagQuestObjectives): the area of every unfinished objective with an overworld location (world.QuestLocation) of each tracked or main-story active quest, and the turn-in NPC of each such quest that is ready to hand in. Tracked quests come first, then catalog order.
func (w *World) questObjectiveAreas(p *playerState) []protocol.QuestObjectiveArea {
	if p == nil || p.profile == nil || w.bundle == nil || w.bundle.Quests == nil {
		return nil
	}
	prof := p.profile
	var out []protocol.QuestObjectiveArea
	for i, q := range w.bundle.Quests.Quests {
		if i >= protocol.MaxQuestCatalog {
			break
		}
		meta := data.MetaForQuest(q.ID)
		tracked := prof.IsQuestTracked(q.ID)
		if !tracked && meta.Category != data.QuestCatMain {
			continue
		}
		switch prof.QuestStateOf(q.ID) {
		case protocol.QuestStateActive:
			progress := prof.QuestProgress(q.ID)
			for oi, o := range q.Objectives {
				if oi >= int(protocol.QuestObjectiveTurnIn) {
					break
				}
				if oi < len(progress) && progress[oi] >= max(o.Count, 1) {
					continue
				}
				x, z, ok := world.QuestLocation(o.Target)
				if !ok {
					continue
				}
				out = append(out, protocol.QuestObjectiveArea{QuestIndex: uint16(i), Objective: uint8(oi), Tracked: tracked, X: x, Z: z, Radius: questObjectiveRadius(o)})
			}
		case protocol.QuestStateReadyClaim:
			if meta.AutoClaim {
				continue
			}
			if x, z, ok := world.QuestLocation(meta.TurnInNPC); ok {
				out = append(out, protocol.QuestObjectiveArea{QuestIndex: uint16(i), Objective: protocol.QuestObjectiveTurnIn, Tracked: tracked, X: x, Z: z, Radius: questTurnInRadius})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.QuestObjectiveArea) int {
		switch {
		case a.Tracked == b.Tracked:
			return 0
		case a.Tracked:
			return -1
		default:
			return 1
		}
	})
	if len(out) > protocol.MaxQuestObjectiveAreas {
		out = out[:protocol.MaxQuestObjectiveAreas]
	}
	return out
}

// questObjectiveRadius is the size of an objective's area on the map: the reach radius for a place to reach, else questObjectiveDefaultRadius around the camp, node or NPC.
func questObjectiveRadius(o quest.Objective) float32 {
	if o.Kind == quest.KindReach {
		return world.QuestReachRadius
	}
	return questObjectiveDefaultRadius
}
