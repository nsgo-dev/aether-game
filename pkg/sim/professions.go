package sim

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func (w *World) handleProfessionAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	p.profile.EnsureProfessionsInitialized()
	entropy := w.tick ^ (uint64(p.peerID) * 0x9e3779b97f4a7c15)

	switch {
	case arg < uint8(len(world.GatherNodes)): // ProfActGatherBase..+11
		nodeIdx := int(arg - protocol.ProfActGatherBase)
		res, err := p.profile.GatherNode(nodeIdx, entropy)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		itemName := w.itemDisplayName(res.ItemID)
		tag := ""
		if res.Critical {
			tag = "【暴击双倍！】"
		}
		bonusTag := ""
		if res.BonusQty > 0 && res.BonusItem != "" {
			bonusTag = fmt.Sprintf(" + %s×%d", w.itemDisplayName(res.BonusItem), res.BonusQty)
		}
		lvlTag := ""
		if res.LeveledUp {
			lvlTag = fmt.Sprintf(" · 采集升至 Lv.%d!", res.NewLevel)
		}
		notice := fmt.Sprintf("%s采集 %s：%s×%d%s (+%d金 +%d熟练)%s",
			tag, res.NodeName, itemName, res.Quantity, bonusTag, res.GoldGained, res.SkillXP, lvlTag)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(res.SkillXP),
			Label:      fmt.Sprintf("+%d %s", res.Quantity, itemName),
		})

	case arg >= protocol.ProfActCraftBase && arg < protocol.ProfActCraftBase+32:
		w.handleProfessionCraft(p, int(arg-protocol.ProfActCraftBase), 1, entropy)

	case arg >= protocol.ProfActCraft3Base && arg < protocol.ProfActCraft3Base+32:
		w.handleProfessionCraft(p, int(arg-protocol.ProfActCraft3Base), 3, entropy)

	case arg == protocol.ProfActResetGather:
		p.profile.RefreshGatherNodes()
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "已巡回刷新全部 12 处野外采集资源点！")

	case arg >= protocol.ProfActTrainBase && arg < protocol.ProfActTrainBase+data.ProfessionCount:
		profIdx := arg - protocol.ProfActTrainBase
		newLv, leveled, err := p.profile.TrainProfession(profIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		meta := data.ProfessionCatalog[profIdx]
		notice := fmt.Sprintf("专业进修：%s +100 熟练度（当前 Lv.%d）", meta.Name, newLv)
		if leveled {
			notice = fmt.Sprintf("专业突破！%s 升至 Lv.%d（永久属性被动已增强）", meta.Name, newLv)
		}
		w.markProfileDirty(p.peerID, notice)
	}
}

func (w *World) handleProfessionCraft(p *playerState, recipeIdx, times int, entropy uint64) {
	res, err := p.profile.CraftProfessionRecipe(recipeIdx, times, entropy)
	if err != nil {
		w.markProfileDirty(p.peerID, err.Error())
		return
	}
	w.applyProfileStats(p, false)
	w.persistProfile(p)
	meta := data.ProfessionCatalog[res.Profession]
	outName := w.itemDisplayName(res.OutputItem)
	critTag := ""
	if res.Critical {
		critTag = "【大成功！】"
	}
	lvlTag := ""
	if res.LeveledUp {
		lvlTag = fmt.Sprintf(" · %s升至 Lv.%d!", meta.Name, res.NewLevel)
	}
	notice := fmt.Sprintf("%s%s制造：%s×%d (+%d熟练)%s",
		critTag, meta.Name, outName, res.OutputQty, res.SkillXP, lvlTag)
	w.markProfileDirty(p.peerID, notice)
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventLootDrop,
		SourcePeer: uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Value:      int32(res.SkillXP),
		Label:      fmt.Sprintf("%s ×%d", outName, res.OutputQty),
	})
}
