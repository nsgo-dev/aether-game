package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

type townNPCState struct {
	idx        uint8
	def        world.NPCDef
	x, y, z    float32
	yaw        float32
	moveSpeed  float32
	state      uint8
	patrolIdx  int
	patrolWait float32
}

func (w *World) initTownNPCs() {
	w.townNPCs = make([]*townNPCState, 0, len(world.TownNPCs))
	for i, def := range world.TownNPCs {
		sx, sz := def.X, def.Z
		if len(def.Patrol) > 0 {
			sx, sz = def.Patrol[0].X, def.Patrol[0].Z
		}
		sy := world.GroundHeight(w.terrain, sx, sz)
		st := protocol.NPCStateIdle
		if len(def.Patrol) > 1 && def.PatrolSpeed > 0 {
			st = protocol.NPCStatePatrol
		}
		w.townNPCs = append(w.townNPCs, &townNPCState{
			idx:       uint8(i),
			def:       def,
			x:         sx,
			y:         sy,
			z:         sz,
			yaw:       def.Yaw,
			state:     st,
			patrolIdx: 0,
		})
	}
}

func smoothAngleLerp(cur, target, alpha float32) float32 {
	diff := float32(math.Mod(float64(target-cur)+math.Pi, 2*math.Pi) - math.Pi)
	if diff < -math.Pi {
		diff += 2 * math.Pi
	}
	return cur + diff*alpha
}

func (w *World) stepTownNPCs(peerIDs []netplay.PeerID, dt float32) {
	for _, npc := range w.townNPCs {
		// Check if any human player is close enough to greet / converse.
		var nearPlayer *playerState
		bestDist := float64(4.0)
		for _, id := range peerIDs {
			p := w.players[id]
			if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
				continue
			}
			d := math.Hypot(float64(p.x-npc.x), float64(p.z-npc.z))
			if d < bestDist {
				bestDist = d
				nearPlayer = p
			}
		}

		if nearPlayer != nil {
			// Pause patrol and smoothly turn to face the approaching player.
			npc.moveSpeed = 0
			npc.state = protocol.NPCStateTalking
			wantYaw := float32(math.Atan2(float64(nearPlayer.x-npc.x), float64(nearPlayer.z-npc.z)))
			npc.yaw = smoothAngleLerp(npc.yaw, wantYaw, min(float32(1.0), dt*8.0))
			continue
		}

		if len(npc.def.Patrol) > 1 && npc.def.PatrolSpeed > 0 {
			wp := npc.def.Patrol[npc.patrolIdx%len(npc.def.Patrol)]
			dx := wp.X - npc.x
			dz := wp.Z - npc.z
			dist := float32(math.Hypot(float64(dx), float64(dz)))
			if dist <= 0.25 {
				npc.moveSpeed = 0
				npc.state = protocol.NPCStateIdle
				npc.patrolWait += dt
				if npc.patrolWait >= wp.WaitSec {
					npc.patrolWait = 0
					npc.patrolIdx = (npc.patrolIdx + 1) % len(npc.def.Patrol)
				}
			} else {
				step := npc.def.PatrolSpeed * dt
				if step > dist {
					step = dist
				}
				npc.x += (dx / dist) * step
				npc.z += (dz / dist) * step
				npc.y = world.GroundHeight(w.terrain, npc.x, npc.z)
				wantYaw := float32(math.Atan2(float64(dx), float64(dz)))
				npc.yaw = smoothAngleLerp(npc.yaw, wantYaw, min(float32(1.0), dt*7.5))
				npc.moveSpeed = npc.def.PatrolSpeed
				npc.state = protocol.NPCStatePatrol
			}
		} else {
			npc.moveSpeed = 0
			npc.state = protocol.NPCStateIdle
			npc.yaw = smoothAngleLerp(npc.yaw, npc.def.Yaw, min(float32(1.0), dt*4.0))
		}
	}
}

func (w *World) npcSnapshots() []protocol.NPCSnapshot {
	if w.zone != protocol.ZoneHub || len(w.townNPCs) == 0 {
		return nil
	}
	out := make([]protocol.NPCSnapshot, len(w.townNPCs))
	for i, npc := range w.townNPCs {
		out[i] = protocol.NPCSnapshot{
			NPCIdx:    npc.idx,
			X:         npc.x,
			Y:         npc.y,
			Z:         npc.z,
			Yaw:       npc.yaw,
			MoveSpeed: npc.moveSpeed,
			State:     npc.state,
		}
	}
	return out
}

func (w *World) handleShopAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil {
		return
	}
	switch {
	case arg < 32: // ShopActBuy5Base..+31: buy 5x stackable shop item
		idx := int(arg - protocol.ShopActBuy5Base)
		name, bought, err := p.profile.BuyShopIndexQty(idx, 5)
		if err != nil {
			w.markProfileDirty(p.peerID, "金币不足或背包空间不够")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("批量购入 %s ×%d", name, bought)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case arg >= protocol.ShopActSellSlotBase && arg < protocol.ShopActSellSlotBase+progression.BagSize:
		slot := int(arg - protocol.ShopActSellSlotBase)
		name, cnt, gold, err := p.profile.SellBagSlot(slot)
		if err != nil {
			w.markProfileDirty(p.peerID, "该槽位物品无法出售")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("出售 %s ×%d（+%d 金币）", name, cnt, gold)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(gold),
			Label:      fmt.Sprintf("+%dG", gold),
		})

	case arg >= protocol.ShopActBuybackBase && arg < protocol.ShopActBuybackBase+protocol.MaxBuybackItems:
		idx := int(arg - protocol.ShopActBuybackBase)
		name, cnt, price, err := p.profile.BuybackIndex(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, "金币不足或背包已满，无法回购")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("已回购 %s ×%d（-%d 金币）", name, cnt, price)
		w.markProfileDirty(p.peerID, notice)

	case arg == protocol.ShopActSellJunk:
		sold, gold := p.profile.SellJunkGear()
		if sold == 0 {
			w.markProfileDirty(p.peerID, "背包中没有可出售的闲置装备")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("已出售 %d 件闲置装备（+%d 金币）", sold, gold)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(gold),
			Label:      fmt.Sprintf("+%dG", gold),
		})
	}
}

func (w *World) handleTrainerAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil {
		return
	}
	switch {
	case arg < 6: // TrainerActUpgradeSkillBase..+5
		label, rank, err := p.profile.UpgradeSkill(int(arg - protocol.TrainerActUpgradeSkillBase))
		if err != nil {
			w.markProfileDirty(p.peerID, "金币或星辉碎片不足，无法进修该技能")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("导师进修：%s 升至 Lv.%d", label, rank)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case arg == protocol.TrainerActUpgradeAll:
		upgraded := p.profile.UpgradeAllAffordableSkills()
		if upgraded == 0 {
			w.markProfileDirty(p.peerID, "当前金币/碎片不足或技能已满级")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("导师一键进修完成：提升 %d 级技能", upgraded)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "技能全阶提升",
		})

	case arg >= protocol.TrainerActLearnTalentBase && arg < protocol.TrainerActLearnTalentBase+6:
		idx := int(arg - protocol.TrainerActLearnTalentBase)
		name, err := p.profile.InvestTalent(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, "无可用天赋点")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "导师指点：习得天赋「"+name+"」")

	case arg == protocol.TrainerActResetTalents:
		p.profile.ResetTalents()
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "职业导师已为你重置全部天赋点")

	case arg == protocol.TrainerActGrantBlessing:
		w.applyNamedBuff(p, "npc:trainer-blessing", "sanctuary-blessing")
		_ = p.sheet.SetBase("health", p.maxHealth)
		_ = p.sheet.SetBase("mana", p.maxMana)
		p.stamina = p.maxStamina()
		p.energy = 100
		p.profile.OnTrainerService()
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "获得圣殿战备赐福：生命/法力/充能全满 + 移速减伤增益")
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(p.maxHealth),
			Label:      "圣殿赐福",
		})

	case arg >= protocol.TrainerActSwitchClassBase && arg < protocol.TrainerActSwitchClassBase+3:
		if w.zone != protocol.ZoneHub {
			w.markProfileDirty(p.peerID, "仅可在圣殿主城向职业导师切换专精")
			return
		}
		nextCls := arg - protocol.TrainerActSwitchClassBase
		clsName, err := p.profile.SwitchClass(nextCls)
		if err != nil {
			w.markProfileDirty(p.peerID, "当前已是该职业专精")
			return
		}
		p.classIdx = p.profile.Class
		p.classDef = w.bundle.ClassByIndex(p.classIdx)
		w.applyProfileStats(p, true)
		w.persistProfile(p)
		w.syncBots()
		notice := fmt.Sprintf("导师转职成功：当前专精「%s」", clsName)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "专精切换",
		})
	}
}
