package sim

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// gatherNodeRespawnSec is how long node idx stays harvested for the player who gathered it, clamped to the world's 60..600 s band.
func gatherNodeRespawnSec(idx int) float64 {
	return float64(min(max(world.GatherNodes[idx].RespawnSec, world.GatherRespawnMinSec), world.GatherRespawnMaxSec))
}

const (
	gadgetCDSec     = 8.0
	arcaneBombRange = 14.5
	royalFeastRange = 15.0
	// gatherRange is the server-side harvest radius around a node: the client prompt radius (4.2m) plus slack for snapshot latency.
	gatherRange = 6.0
)

func (w *World) stepGatherRespawn(p *playerState) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	mask := p.profile.Professions.GatheredMask
	if mask == 0 {
		return
	}
	var respawnedNames []string
	for i := range world.GatherNodes {
		if mask&(1<<uint(i)) != 0 && p.gatherRespawnTicks[i] == 0 {
			// The harvested mask is persisted but the countdown is not: a node restored from a save (relog or a hub <-> instance transfer) starts a fresh respawn timer instead of staying harvested forever.
			p.gatherRespawnTicks[i] = w.secToTicks(gatherNodeRespawnSec(i))
			continue
		}
		if p.gatherRespawnTicks[i] > 0 {
			p.gatherRespawnTicks[i]--
			if p.gatherRespawnTicks[i] == 0 {
				if p.profile.RespawnGatherNode(i) {
					respawnedNames = append(respawnedNames, world.GatherNodes[i].Name)
				}
			}
		}
	}
	if len(respawnedNames) > 0 {
		w.persistProfile(p)
		notice := fmt.Sprintf("野外资源点「%s」已自然再生", respawnedNames[0])
		if len(respawnedNames) > 1 {
			notice = fmt.Sprintf("野外 %d 处资源点已自然再生", len(respawnedNames))
		}
		w.markProfileDirty(p.peerID, notice)
	}
}

func (w *World) handleProfessionAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	p.profile.EnsureProfessionsInitialized()
	entropy := w.tick ^ (uint64(p.peerID) * 0x9e3779b97f4a7c15)

	switch {
	case arg < uint8(len(world.GatherNodes)): // ProfActGatherBase..+11
		nodeIdx := int(arg - protocol.ProfActGatherBase)
		node := world.GatherNodes[nodeIdx]
		if w.zone != protocol.ZoneHub || math.Hypot(float64(p.x-node.X), float64(p.z-node.Z)) > gatherRange {
			w.markProfileDirty(p.peerID, fmt.Sprintf("距离「%s」太远，请走到资源点旁再采集", node.Name))
			return
		}
		res, err := p.profile.GatherNode(nodeIdx, entropy)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		p.gatherRespawnTicks[nodeIdx] = w.secToTicks(gatherNodeRespawnSec(nodeIdx))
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
		profName := data.ProfessionCatalog[res.Profession].Name
		lvlTag := ""
		if res.LeveledUp {
			lvlTag = fmt.Sprintf(" · %s升至 Lv.%d!", profName, res.NewLevel)
		}
		skillTag := fmt.Sprintf("+%d %s熟练", res.SkillXP, profName)
		if !res.SkillUp {
			skillTag = fmt.Sprintf("%s熟练未提升（提升几率 %d%%）", profName, res.SkillUpChance)
		}
		notice := fmt.Sprintf("%s采集 %s：%s×%d%s (+%d金 %s)%s",
			tag, res.NodeName, itemName, res.Quantity, bonusTag, res.GoldGained, skillTag, lvlTag)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(res.SkillXP),
			Label:      fmt.Sprintf("+%d %s", res.Quantity, itemName),
		})

	case arg == protocol.ProfActTutorialSkip:
		w.skipTutorial(p)

	case isProfessionCraftArg(arg):
		idx, times, _ := protocol.ProfessionCraftFromArg(arg)
		w.handleProfessionCraft(p, idx, times, entropy)

	case arg == protocol.ProfActResetGather:
		if err := p.profile.ResetGatherNodesDaily(time.Now()); err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		p.gatherRespawnTicks = [len(world.GatherNodes)]int{}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已巡回刷新全部 %d 处野外采集资源点！（今日次数已用完）", len(world.GatherNodes)))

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

	case (arg >= protocol.ProfActSetSpecBase && arg < protocol.ProfActSetSpecBase+data.ProfessionViewSlots*3) ||
		(arg >= protocol.ProfActSetSpecHiBase && arg < protocol.ProfActSetSpecHiBase+(data.ProfessionCount-data.ProfessionViewSlots)*3):
		var profIdx, spec uint8
		if arg >= protocol.ProfActSetSpecHiBase {
			rel := arg - protocol.ProfActSetSpecHiBase
			profIdx, spec = data.ProfessionViewSlots+rel/3, rel%3
		} else {
			rel := arg - protocol.ProfActSetSpecBase
			profIdx, spec = rel/3, rel%3
		}
		specName, err := p.profile.SelectProfessionSpec(profIdx, spec)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		meta := data.ProfessionCatalog[profIdx]
		notice := fmt.Sprintf("%s专精已切换为「%s」（专业被动与制造加成已生效）", meta.Name, specName)
		w.markProfileDirty(p.peerID, notice)
	}
}

// isProfessionCraftArg reports whether a CmdProfessionAction Arg is one of the craft ranges (recipes 0..31 low ranges, 32..47 high ranges).
func isProfessionCraftArg(arg uint8) bool {
	_, _, ok := protocol.ProfessionCraftFromArg(arg)
	return ok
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
	shardTag := ""
	if res.MasterworkShards > 0 {
		shardTag = fmt.Sprintf(" + 以太碎片×%d", res.MasterworkShards)
	}
	bankTag := ""
	if res.UsedBankMats {
		bankTag = "（已联动仓库原料）"
	}
	lvlTag := ""
	if res.LeveledUp {
		lvlTag = fmt.Sprintf(" · %s升至 Lv.%d!", meta.Name, res.NewLevel)
	}
	notice := fmt.Sprintf("%s%s制造：%s×%d%s (+%d熟练)%s%s",
		critTag, meta.Name, outName, res.OutputQty, shardTag, res.SkillXP, bankTag, lvlTag)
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

func (w *World) useArcaneBomb(p *playerState, slot int) {
	if p == nil || p.profile == nil {
		return
	}
	if p.gadgetCDTicks > 0 {
		w.markProfileDirty(p.peerID, fmt.Sprintf("工程装置冷却中 (%.1fs)", float64(p.gadgetCDTicks)/float64(w.tickRate)))
		return
	}
	if _, used := p.profile.UseConsumableAt(slot); !used {
		return
	}
	p.gadgetCDTicks = w.secToTicks(gadgetCDSec)
	w.markInCombat(p)

	engLv := int(p.profile.Professions.Levels[data.ProfEngineering])
	baseDmg := 55.0 + p.profile.StatBonuses().PowerBonus*1.1 + float64(engLv)*3.0
	if p.profile.Professions.Specs[data.ProfEngineering] == 1 { // 爆破奇匠: +35% bomb damage
		baseDmg *= 1.35
	}

	hits := 0
	interrupted := 0
	totalDmg := int32(0)

	if w.zone == protocol.ZoneDungeon {
		if w.boss.sheet != nil && w.boss.sheet.Value("health") > 0 {
			if math.Hypot(float64(w.boss.x-p.x), float64(w.boss.z-p.z)) <= arcaneBombRange {
				dmg, isCrit := w.applyScaledDamage(p, w.boss.sheet, baseDmg, 1.0, 1.0, true, false, 0)
				hits++
				totalDmg += dmg
				if w.interruptBossCast(p, dmg, "奥术震荡打断!") {
					interrupted++
				} else {
					evKind := protocol.EventCastHit
					if isCrit {
						evKind = protocol.EventCritHit
					}
					w.emitEvent(protocol.CombatEvent{
						Kind:       evKind,
						SourcePeer: uint32(p.peerID),
						TargetID:   BossEntityID,
						FromX:      p.x,
						FromZ:      p.z,
						ToX:        w.boss.x,
						ToZ:        w.boss.z,
						Value:      dmg,
						Label:      "奥术炸弹",
					})
				}
			}
		}
		for _, add := range w.adds {
			if add.sheet == nil || add.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(add.x-p.x), float64(add.z-p.z)) > arcaneBombRange {
				continue
			}
			dmg, isCrit := w.applyScaledDamage(p, add.sheet, baseDmg, 1.0, 1.0, false, false, 0)
			hits++
			totalDmg += dmg
			evKind := protocol.EventCastHit
			if isCrit {
				evKind = protocol.EventCritHit
			}
			w.emitEvent(protocol.CombatEvent{
				Kind:       evKind,
				SourcePeer: uint32(p.peerID),
				TargetID:   add.entityID,
				FromX:      p.x,
				FromZ:      p.z,
				ToX:        add.x,
				ToZ:        add.z,
				Value:      dmg,
				Label:      "奥术炸弹",
			})
		}
	} else {
		for _, wm := range w.wildMobs {
			if wm.respawnTicks > 0 || wm.sheet == nil || wm.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(wm.x-p.x), float64(wm.z-p.z)) > arcaneBombRange {
				continue
			}
			dmg, isCrit := w.applyScaledDamage(p, wm.sheet, baseDmg, 1.0, 1.0, false, false, 0)
			w.onWildMobDamaged(wm, p, float64(dmg))
			hits++
			totalDmg += dmg
			if w.tryInterruptWildMob(wm, p, dmg) {
				interrupted++
			} else {
				evKind := protocol.EventCastHit
				if isCrit {
					evKind = protocol.EventCritHit
				}
				w.emitEvent(protocol.CombatEvent{
					Kind:       evKind,
					SourcePeer: uint32(p.peerID),
					TargetID:   wm.entityID,
					FromX:      p.x,
					FromZ:      p.z,
					ToX:        wm.x,
					ToZ:        wm.z,
					Value:      dmg,
					Label:      "奥术炸弹",
				})
			}
		}
	}

	w.persistProfile(p)
	if hits == 0 {
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventCastHit,
			SourcePeer: uint32(p.peerID),
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "奥术炸弹",
		})
		w.markProfileDirty(p.peerID, "投掷奥术震荡炸弹（周围 14m 内无敌对目标）")
		return
	}
	intTag := ""
	if interrupted > 0 {
		intTag = fmt.Sprintf(" · 成功打断 %d 个施法!", interrupted)
	}
	w.markProfileDirty(p.peerID, fmt.Sprintf("奥术震荡炸弹命中 %d 个目标（共 %d 伤害）%s", hits, totalDmg, intTag))
}

func (w *World) useRoyalBanquet(p *playerState, slot int) {
	if p == nil || p.profile == nil {
		return
	}
	if _, used := p.profile.UseConsumableAt(slot); !used {
		return
	}
	selfHeal := math.Round(p.maxHealth * 0.60)
	selfMana := math.Round(p.maxMana * 0.50)
	_ = p.sheet.SetBase("health", math.Min(p.maxHealth, p.sheet.Value("health")+selfHeal))
	_ = p.sheet.SetBase("mana", math.Min(p.maxMana, p.sheet.Value("mana")+selfMana))
	w.applyNamedBuff(p, "item:feast-royal", "feast-starlight-buff")
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventHeal,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Value:      int32(selfHeal),
		Label:      "皇家海陆大餐",
	})

	alliesBuffed := 0
	for _, other := range w.players {
		if other.peerID == p.peerID || other.sheet == nil || other.sheet.Value("health") <= 0 {
			continue
		}
		if math.Hypot(float64(other.x-p.x), float64(other.z-p.z)) > royalFeastRange {
			continue
		}
		allyHeal := math.Round(other.maxHealth * 0.35)
		_ = other.sheet.SetBase("health", math.Min(other.maxHealth, other.sheet.Value("health")+allyHeal))
		w.applyNamedBuff(other, "item:feast-royal", "feast-starlight-buff")
		alliesBuffed++
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(other.peerID),
			ToX:        other.x,
			ToZ:        other.z,
			Value:      int32(allyHeal),
			Label:      "盛宴共享",
		})
	}
	w.persistProfile(p)
	notice := fmt.Sprintf("摆设晨曦港皇家大餐：恢复 %.0f 生命与 %.0f 法力并激活盛宴增益", selfHeal, selfMana)
	if alliesBuffed > 0 {
		notice = fmt.Sprintf("摆设晨曦港皇家大餐：全队 %d 名友军共享回血与星辉盛宴增益！", alliesBuffed+1)
	}
	w.markProfileDirty(p.peerID, notice)
}
