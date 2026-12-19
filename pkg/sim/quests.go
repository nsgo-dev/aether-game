package sim

import (
	"errors"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

// questReachInterval is how often (seconds) the hub checks players against the locations of their reach objectives.
const questReachInterval float32 = 0.5

// npcInRange reports whether p stands within world.NPCInteractRadius of the live position of the NPC whose Yarn node is node. NPCs only exist in the hub, so any other zone is out of range.
func (w *World) npcInRange(p *playerState, node string) bool {
	if p == nil || node == "" || w.zone != protocol.ZoneHub {
		return false
	}
	for _, npc := range w.townNPCs {
		if npc.def.YarnNode != node {
			continue
		}
		dx, dz := p.x-npc.x, p.z-npc.z
		return dx*dx+dz*dz <= world.NPCInteractRadius*world.NPCInteractRadius
	}
	return false
}

// questCommandIndex resolves the catalog index a quest command addresses: Ref-1 when the client sent a stable reference, else the index folded into arg above base.
func questCommandIndex(arg, base uint8, ref uint16) int {
	if ref != 0 {
		return int(ref) - 1
	}
	return int(arg - base)
}

func (w *World) questDefAt(idx int) (quest.Quest, bool) {
	b := w.bundle
	if b == nil || b.Quests == nil || idx < 0 || idx >= len(b.Quests.Quests) {
		return quest.Quest{}, false
	}
	return b.Quests.Quests[idx], true
}

func npcDisplayName(node string) string {
	if def, ok := world.FindNPCByYarnNode(node); ok {
		return def.Name
	}
	return node
}

// handleQuestAction executes a CmdQuestAction. Accepting a quest requires standing within world.NPCInteractRadius of its giver and turning one in requires standing that close to its turn-in NPC; reporting a conversation requires standing next to that NPC. ref (Command.Ref) addresses quests past the first protocol.MaxQuests of the catalog.
func (w *World) handleQuestAction(p *playerState, arg uint8, ref uint16) {
	if p == nil || p.profile == nil {
		return
	}
	switch {
	case arg < protocol.MaxQuests: // QuestActAcceptBase..+23, or the base with a Ref
		idx := questCommandIndex(arg, protocol.QuestActAcceptBase, ref)
		def, ok := w.questDefAt(idx)
		if !ok {
			return
		}
		meta := data.MetaForQuest(def.ID)
		if !w.npcInRange(p, meta.GiverNPC) {
			w.markProfileDirty(p.peerID, protocol.Noticef("请前往【%s】身边接取任务：%s", npcDisplayName(meta.GiverNPC), def.Title))
			return
		}
		title, err := p.profile.AcceptQuest(idx)
		if err != nil {
			if errors.Is(err, progression.ErrQuestLogFull) {
				w.markProfileDirty(p.peerID, protocol.Noticef("任务日志已满（上限 %d 项），请先交付或放弃任务", data.MaxActiveQuests))
				return
			}
			w.markProfileDirty(p.peerID, protocol.Noticef("无法接取该任务：%s", title))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已接取任务：%s", title))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "接取任务",
		})

	case arg >= protocol.QuestActAbandonBase && arg < protocol.QuestActAbandonBase+protocol.MaxQuests:
		idx := questCommandIndex(arg, protocol.QuestActAbandonBase, ref)
		title, err := p.profile.AbandonQuest(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("该任务未在进行中，无法放弃"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已放弃任务：%s（可回到任务发布人处重新接取）", title))

	case arg >= protocol.QuestActClaimBase && arg < protocol.QuestActClaimBase+protocol.MaxQuests:
		idx := questCommandIndex(arg, protocol.QuestActClaimBase, ref)
		def, ok := w.questDefAt(idx)
		if !ok {
			return
		}
		meta := data.MetaForQuest(def.ID)
		if p.profile.QuestStateOf(def.ID) != protocol.QuestStateReadyClaim {
			w.markProfileDirty(p.peerID, protocol.Noticef("任务目标尚未完成，暂无法交付"))
			return
		}
		if !w.npcInRange(p, meta.TurnInNPC) {
			w.markProfileDirty(p.peerID, protocol.Noticef("请前往【%s】身边交付任务：%s", npcDisplayName(meta.TurnInNPC), def.Title))
			return
		}
		title, gold, xp, items, leveled, err := p.profile.ClaimQuest(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("任务目标尚未完成，暂无法交付"))
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := protocol.Noticef("完成「%s」：+%d 金币 +%d 经验 · %d 件物品", title, gold, xp, len(items))
		if leveled {
			notice = protocol.Noticef("升级 Lv.%d! %s", p.profile.Level, notice)
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(xp),
			Label:      "任务奖励",
		})

	case arg >= protocol.QuestActTrackBase && arg < protocol.QuestActTrackBase+protocol.MaxQuests:
		idx := questCommandIndex(arg, protocol.QuestActTrackBase, ref)
		title, tracked, err := p.profile.ToggleTrackQuest(idx)
		if err != nil {
			return
		}
		w.persistProfile(p)
		if tracked {
			w.markProfileDirty(p.peerID, protocol.Noticef("已追踪任务：%s", title))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("已取消追踪：%s", title))
		}

	case arg >= protocol.QuestActTalkNPCBase && arg < protocol.QuestActTalkNPCBase+16:
		npcIdx := int(arg - protocol.QuestActTalkNPCBase)
		if npcIdx < 0 || npcIdx >= len(world.TownNPCs) {
			return
		}
		npc := world.TownNPCs[npcIdx]
		if !w.npcInRange(p, npc.YarnNode) {
			return
		}
		completed := p.profile.OnTalkNPC(npc.YarnNode)
		w.persistProfile(p)
		if len(completed) > 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("对话任务目标已达成 · 请前往交付人处交付"))
		} else {
			w.markProfileDirty(p.peerID, "")
		}

	case arg == protocol.QuestActAcceptAllDaily:
		n := p.profile.AcceptAllByCategory(data.QuestCatDaily, w.giverInRange(p))
		w.persistProfile(p)
		if n > 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("已一键接取 %d 项日常委托", n))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("附近的任务发布人没有可接取的日常委托"))
		}

	case arg == protocol.QuestActAcceptAllWeekly:
		n := p.profile.AcceptAllByCategory(data.QuestCatWeekly, w.giverInRange(p))
		w.persistProfile(p)
		if n > 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("已一键接取 %d 项周常挑战", n))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("附近的任务发布人没有可接取的周常挑战"))
		}

	case arg == protocol.QuestActAcceptAllWorld:
		n := p.profile.AcceptAllByCategory(data.QuestCatWorld, w.giverInRange(p))
		w.persistProfile(p)
		if n > 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("已接取 %d 项大陆世界悬赏", n))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("附近的任务发布人没有可接取的世界悬赏"))
		}

	case arg == protocol.QuestActRefreshDaily:
		n := p.profile.RefreshDailyQuests(w.now())
		if n > 0 {
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("新的一天：已刷新 %d 项日常委托", n))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("日常委托每日 0:00 (UTC) 按服务器时间刷新"))
		}

	case arg == protocol.QuestActRefreshWeekly:
		n := p.profile.RefreshWeeklyQuests(w.now())
		if n > 0 {
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("新的一周：已刷新 %d 项周常挑战", n))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("周常挑战每周一 0:00 (UTC) 按服务器时间刷新"))
		}

	case arg == protocol.QuestActClaimDailyBonus:
		gold, xp, shards, leveled, err := p.profile.ClaimDailyCommissionBonus()
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("请先交付 %d 项日常委托", progression.DailyBonusRequired))
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := protocol.Noticef("每日委托宝箱：+%dG +%dXP +%d碎片 +1星辰钻", gold, xp, shards)
		if leveled {
			notice = protocol.Noticef("升级 Lv.%d! %s", p.profile.Level, notice)
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(xp),
			Label:      "全勤宝箱",
		})
	}
}

// giverInRange returns the batch-accept filter that admits only quests whose giver stands within interaction range of p.
func (w *World) giverInRange(p *playerState) func(data.QuestMeta) bool {
	return func(m data.QuestMeta) bool { return w.npcInRange(p, m.GiverNPC) }
}

// stepQuestLocations completes the reach objectives of p's active quests whose overworld location (world.QuestLocation) lies within world.QuestReachRadius. Locations without an overworld position, such as dungeon entrances, are credited by their own hooks.
func (w *World) stepQuestLocations(p *playerState) {
	if p == nil || p.profile == nil || p.profile.Quests == nil || w.zone != protocol.ZoneHub {
		return
	}
	var reached []string
	for _, id := range p.profile.Quests.Quests(quest.Active) {
		for _, o := range p.profile.Quests.Objectives(id) {
			if o.Kind != quest.KindReach || o.State == quest.ObjectiveDone {
				continue
			}
			x, z, ok := world.QuestLocation(o.Target)
			if !ok {
				continue
			}
			dx, dz := p.x-x, p.z-z
			if dx*dx+dz*dz <= world.QuestReachRadius*world.QuestReachRadius {
				reached = append(reached, o.Target)
			}
		}
	}
	if len(reached) == 0 {
		return
	}
	var completed []string
	for _, place := range reached {
		completed = append(completed, p.profile.RecordQuestEvent(quest.Reached{Place: place}.Event())...)
	}
	w.persistProfile(p)
	notice := ""
	if len(completed) > 0 {
		notice = protocol.Noticef("探索任务目标已达成 · 请前往交付人处交付")
	}
	w.markProfileDirty(p.peerID, notice)
}

// questsStoryExt builds the quests-and-story extension fields (ExtRangeQuestsStory) of p's ProfileUpdate.
func (w *World) questsStoryExt(p *playerState) []protocol.ExtField {
	if p == nil || p.profile == nil {
		return nil
	}
	var ext []protocol.ExtField
	if w.bundle != nil && w.bundle.Quests != nil {
		if payload := questProgressExt(p.profile, w.bundle.Quests.Quests); payload != nil {
			ext = protocol.ExtSet(ext, protocol.ExtTagQuestProgress, payload)
		}
	}
	ext = protocol.ExtSet(ext, protocol.ExtTagAchievements, p.profile.AchievementExtPayload())
	if win, ok := progression.FestivalEventWindow(w.now()); ok {
		ext = protocol.ExtSet(ext, protocol.ExtTagEventWindow, protocol.AppendEventWindow(nil, win))
	}
	return ext
}

// questProgressExt builds the ExtTagQuestProgress payload for the catalog entries past the fixed ProfileUpdate.Quests list, or nil when the catalog fits.
func questProgressExt(prof *progression.Profile, quests []quest.Quest) []byte {
	if len(quests) <= protocol.MaxQuests {
		return nil
	}
	entries := make([]protocol.QuestProgressEntry, 0, len(quests)-protocol.MaxQuests)
	for i := protocol.MaxQuests; i < len(quests) && i < protocol.MaxQuestCatalog; i++ {
		id := quests[i].ID
		e := protocol.QuestProgressEntry{Index: uint16(i), State: prof.QuestStateOf(id), Tracked: prof.IsQuestTracked(id)}
		if e.State == protocol.QuestStateActive {
			for _, v := range prof.QuestProgress(id) {
				e.Progress = append(e.Progress, uint16(min(max(v, 0), 0xFFFF)))
			}
		}
		entries = append(entries, e)
	}
	return protocol.AppendQuestProgress(nil, entries)
}
