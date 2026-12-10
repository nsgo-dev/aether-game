package sim

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func (w *World) handleQuestAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil {
		return
	}
	switch {
	case arg < protocol.MaxQuests: // QuestActAcceptBase..+23
		idx := int(arg - protocol.QuestActAcceptBase)
		title, err := p.profile.AcceptQuest(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, "无法接取该任务："+title)
			return
		}
		w.persistProfile(p)
		notice := "已接取任务：" + title
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "接取任务",
		})

	case arg >= protocol.QuestActAbandonBase && arg < protocol.QuestActAbandonBase+protocol.MaxQuests:
		idx := int(arg - protocol.QuestActAbandonBase)
		title, err := p.profile.AbandonQuest(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, "主线任务不可放弃或该任务未在进行中")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "已放弃任务："+title)

	case arg >= protocol.QuestActClaimBase && arg < protocol.QuestActClaimBase+protocol.MaxQuests:
		idx := int(arg - protocol.QuestActClaimBase)
		title, gold, xp, items, leveled, err := p.profile.ClaimQuest(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, "任务目标尚未完成，暂无法领奖")
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		var parts []string
		if gold > 0 {
			parts = append(parts, fmt.Sprintf("+%dG", gold))
		}
		if xp > 0 {
			parts = append(parts, fmt.Sprintf("+%dXP", xp))
		}
		if len(items) > 0 {
			parts = append(parts, strings.Join(items, " "))
		}
		notice := fmt.Sprintf("完成「%s」：%s", title, strings.Join(parts, " "))
		if leveled {
			notice = fmt.Sprintf("升级 Lv.%d! %s", p.profile.Level, notice)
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
		idx := int(arg - protocol.QuestActTrackBase)
		title, tracked, err := p.profile.ToggleTrackQuest(idx)
		if err != nil {
			return
		}
		w.persistProfile(p)
		if tracked {
			w.markProfileDirty(p.peerID, "已追踪任务："+title)
		} else {
			w.markProfileDirty(p.peerID, "已取消追踪："+title)
		}

	case arg >= protocol.QuestActTalkNPCBase && arg < protocol.QuestActTalkNPCBase+16:
		npcIdx := int(arg - protocol.QuestActTalkNPCBase)
		if npcIdx < 0 || npcIdx >= len(world.TownNPCs) {
			return
		}
		npc := world.TownNPCs[npcIdx]
		completed := p.profile.OnTalkNPC(npc.YarnNode)
		w.persistProfile(p)
		if len(completed) > 0 {
			w.markProfileDirty(p.peerID, "对话任务目标已达成 · 请前往任务日志领奖")
		} else {
			w.markProfileDirty(p.peerID, "")
		}

	case arg == protocol.QuestActAcceptAllDaily:
		n := p.profile.AcceptAllByCategory(data.QuestCatDaily)
		w.persistProfile(p)
		if n > 0 {
			w.markProfileDirty(p.peerID, fmt.Sprintf("已一键接取 %d 项日常委托", n))
		} else {
			w.markProfileDirty(p.peerID, "今日全部日常委托均已接取或完成")
		}

	case arg == protocol.QuestActAcceptAllWeekly:
		n := p.profile.AcceptAllByCategory(data.QuestCatWeekly)
		w.persistProfile(p)
		if n > 0 {
			w.markProfileDirty(p.peerID, fmt.Sprintf("已一键接取 %d 项周常挑战", n))
		} else {
			w.markProfileDirty(p.peerID, "本周全部周常挑战均已接取或完成")
		}

	case arg == protocol.QuestActAcceptAllWorld:
		n := p.profile.AcceptAllByCategory(data.QuestCatWorld)
		w.persistProfile(p)
		if n > 0 {
			w.markProfileDirty(p.peerID, fmt.Sprintf("已接取 %d 项大陆世界悬赏", n))
		} else {
			w.markProfileDirty(p.peerID, "当前全部世界悬赏均已在进行中")
		}

	case arg == protocol.QuestActRefreshDaily:
		n := p.profile.RefreshDailyQuests()
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已刷新 %d 项日常委托（全勤宝箱已重置）", n))

	case arg == protocol.QuestActRefreshWeekly:
		n := p.profile.RefreshWeeklyQuests()
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已刷新 %d 项周常挑战", n))

	case arg == protocol.QuestActClaimDailyBonus:
		gold, xp, shards, leveled, err := p.profile.ClaimDailyCommissionBonus()
		if err != nil {
			w.markProfileDirty(p.peerID, "请先完成并领取全部 4 项日常委托")
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := fmt.Sprintf("每日全勤宝箱：+%dG +%dXP +%d碎片 +1星辰钻", gold, xp, shards)
		if leveled {
			notice = fmt.Sprintf("升级 Lv.%d! %s", p.profile.Level, notice)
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
