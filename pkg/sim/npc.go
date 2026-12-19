package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

type townNPCState struct {
	idx          uint8
	def          world.NPCDef
	x, y, z      float32
	yaw          float32
	moveSpeed    float32
	state        uint8
	patrolIdx    int
	patrolWait   float32
	patrolYaw    float32
	patrolYawIdx int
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
			idx:          uint8(i),
			def:          def,
			x:            sx,
			y:            sy,
			z:            sz,
			yaw:          def.Yaw,
			state:        st,
			patrolIdx:    0,
			patrolYawIdx: -1,
		})
	}
}

func smoothAngleLerp(cur, target, alpha float32) float32 {
	const twoPi = 2 * math.Pi
	diff := target - cur
	if diff > math.Pi {
		diff -= twoPi
		if diff > math.Pi {
			diff -= twoPi * float32(math.Floor(float64(diff+math.Pi)/twoPi))
		}
	} else if diff < -math.Pi {
		diff += twoPi
		if diff < -math.Pi {
			diff -= twoPi * float32(math.Floor(float64(diff+math.Pi)/twoPi))
		}
	}
	res := cur + diff*alpha
	if res > math.Pi {
		res -= twoPi
	} else if res < -math.Pi {
		res += twoPi
	}
	return res
}

func (w *World) stepTownNPCs(peerIDs []netplay.PeerID, dt float32) {
	for _, npc := range w.townNPCs {
		// Check if any human player is close enough to greet / converse.
		var nearPlayer *playerState
		bestDistSq := float32(16.0) // 4.0m^2
		for _, p := range w.humanPlayers {
			dx, dz := p.x-npc.x, p.z-npc.z
			dSq := dx*dx + dz*dz
			if dSq < bestDistSq && p.sheet.Value("health") > 0 {
				bestDistSq = dSq
				nearPlayer = p
			}
		}

		if nearPlayer != nil {
			// Pause patrol and smoothly turn to face the approaching player.
			npc.moveSpeed = 0
			npc.state = protocol.NPCStateTalking
			npc.patrolYawIdx = -1
			wantYaw := float32(math.Atan2(float64(nearPlayer.x-npc.x), float64(nearPlayer.z-npc.z)))
			npc.yaw = smoothAngleLerp(npc.yaw, wantYaw, min(float32(1.0), dt*8.0))
			continue
		}

		if len(npc.def.Patrol) > 1 && npc.def.PatrolSpeed > 0 {
			wp := npc.def.Patrol[npc.patrolIdx%len(npc.def.Patrol)]
			dx := wp.X - npc.x
			dz := wp.Z - npc.z
			distSq := dx*dx + dz*dz
			if distSq <= 0.25*0.25 {
				npc.moveSpeed = 0
				npc.state = protocol.NPCStateIdle
				npc.patrolWait += dt
				if npc.patrolWait >= wp.WaitSec {
					npc.patrolWait = 0
					npc.patrolIdx = (npc.patrolIdx + 1) % len(npc.def.Patrol)
				}
			} else {
				dist := float32(math.Sqrt(float64(distSq)))
				step := npc.def.PatrolSpeed * dt
				if step > dist {
					step = dist
				}
				npc.x += (dx / dist) * step
				npc.z += (dz / dist) * step
				npc.y = world.GroundHeight(w.terrain, npc.x, npc.z)
				if npc.patrolYawIdx != npc.patrolIdx {
					npc.patrolYaw = float32(math.Atan2(float64(dx), float64(dz)))
					npc.patrolYawIdx = npc.patrolIdx
				}
				npc.yaw = smoothAngleLerp(npc.yaw, npc.patrolYaw, min(float32(1.0), dt*7.5))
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

func (w *World) npcSnapshotsInto(dst []protocol.NPCSnapshot) []protocol.NPCSnapshot {
	if w.zone != protocol.ZoneHub || len(w.townNPCs) == 0 {
		return dst[:0]
	}
	if cap(dst) < len(w.townNPCs) {
		dst = make([]protocol.NPCSnapshot, len(w.townNPCs))
	} else {
		dst = dst[:len(w.townNPCs)]
	}
	for i, npc := range w.townNPCs {
		dst[i] = protocol.NPCSnapshot{
			NPCIdx:    npc.idx,
			X:         npc.x,
			Y:         npc.y,
			Z:         npc.z,
			Yaw:       npc.yaw,
			MoveSpeed: npc.moveSpeed,
			State:     npc.state,
		}
	}
	return dst
}

// vendorNPC returns the live town NPC that runs vendor v, or nil outside the hub.
func (w *World) vendorNPC(v data.VendorDef) *townNPCState {
	if w.zone != protocol.ZoneHub {
		return nil
	}
	for _, npc := range w.townNPCs {
		if npc.def.ID == v.NPC {
			return npc
		}
	}
	return nil
}

// vendorInRange reports whether p stands within v.Range of v's NPC.
func (w *World) vendorInRange(p *playerState, v data.VendorDef) bool {
	npc := w.vendorNPC(v)
	return npc != nil && math.Hypot(float64(npc.x-p.x), float64(npc.z-p.z)) <= v.Range
}

// requireVendor validates that p stands next to a vendor that serves the request: one selling itemID for a purchase, any vendor for selling and buyback (itemID ""). A refusal tells the player why. It reports whether the trade may go ahead.
func (w *World) requireVendor(p *playerState, itemID string) bool {
	var nearest *data.VendorDef
	for i := range w.vendors {
		v := &w.vendors[i]
		if itemID != "" && !v.Sells(itemID) {
			continue
		}
		if w.vendorInRange(p, *v) {
			return true
		}
		if nearest == nil {
			nearest = v
		}
	}
	if nearest == nil || w.zone != protocol.ZoneHub {
		w.markProfileDirty(p.peerID, "附近没有商人")
		return false
	}
	w.markProfileDirty(p.peerID, fmt.Sprintf("距离%s太远（需在 %.0f 米内）", nearest.Name, nearest.Range))
	return false
}

// shopItemID returns the shop.yaml item at index idx, or "".
func (w *World) shopItemID(idx int) string {
	if idx < 0 || idx >= len(w.bundle.Shop.Items) {
		return ""
	}
	return w.bundle.Shop.Items[idx].Item
}

// buyVendorOffer buys one unit of offer offerIdx from the vendor whose index+1 is ref, paying the offer's currency (gold, Honor or Valor).
func (w *World) buyVendorOffer(p *playerState, ref uint16, offerIdx int) {
	vi := int(ref) - 1
	if vi < 0 || vi >= len(w.vendors) || offerIdx < 0 || offerIdx >= len(w.vendors[vi].Offers) {
		w.markProfileDirty(p.peerID, "该商品不存在")
		return
	}
	v := w.vendors[vi]
	if !w.vendorInRange(p, v) {
		w.markProfileDirty(p.peerID, fmt.Sprintf("距离%s太远（需在 %.0f 米内）", v.Name, v.Range))
		return
	}
	name, added, err := p.profile.BuyVendorOffer(v.Offers[offerIdx], 1)
	if err != nil {
		w.markProfileDirty(p.peerID, "货币不足或背包空间不够")
		return
	}
	w.persistProfile(p)
	notice := fmt.Sprintf("从%s购入 %s ×%d", v.Name, name, added)
	w.markProfileDirty(p.peerID, notice)
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventLootDrop,
		SourcePeer: uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Label:      notice,
	})
}

func (w *World) handleShopAction(p *playerState, arg uint8, ref uint16) {
	if p == nil || p.profile == nil {
		return
	}
	switch {
	case arg >= protocol.ShopActVendorBuyBase && arg < protocol.ShopActVendorBuyBase+protocol.MaxVendorOffers:
		w.buyVendorOffer(p, ref, int(arg-protocol.ShopActVendorBuyBase))
		return
	case arg == protocol.ShopActRepairAll:
		w.repairGear(p, -1)
		return
	case arg >= protocol.ShopActRepairSlotBase && arg < protocol.ShopActRepairSlotBase+protocol.EquipSlots:
		w.repairGear(p, int(arg-protocol.ShopActRepairSlotBase))
		return
	case arg < 32:
		if !w.requireVendor(p, w.shopItemID(int(arg-protocol.ShopActBuy5Base))) {
			return
		}
	default:
		if !w.requireVendor(p, "") {
			return
		}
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
		w.respecTalents(p)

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
