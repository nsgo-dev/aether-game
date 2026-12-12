package sim

import (
	"errors"
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// WaypointTeleportGold is the gold price of one waypoint teleport (CmdTeleportWaypoint).
const WaypointTeleportGold = 5

// potionCategory is the consumable category whose cooldown is the legacy shared potion cooldown (playerState.potionCDTicks), which the HP / MP quick-use keys also read.
const potionCategory = "potion"

// consumableCooldownTicks returns the remaining cooldown of consumable category cat for p.
func (w *World) consumableCooldownTicks(p *playerState, cat string) int {
	if cat == potionCategory {
		return p.potionCDTicks
	}
	return p.cr.itemCD[cat]
}

// consumableAllowed applies the data/stats.yaml consumable rules to p using itemID from its bag: a dead player may only use a revive item and a living one may not, food is refused in combat, and every category shares one cooldown. A refusal tells the player why. Items without a consumable rule (gems) are always allowed.
func (w *World) consumableAllowed(p *playerState, itemID string) bool {
	rules := data.CoreLoop().Consumables
	def, ok := rules.Item(itemID)
	if !ok {
		if p.isDead() {
			w.markProfileDirty(p.peerID, protocol.Noticef("阵亡状态下无法使用物品"))
			return false
		}
		return true
	}
	cat, _ := rules.Category(def.Category)
	switch {
	case p.isDead() && !def.Revive:
		w.markProfileDirty(p.peerID, protocol.Noticef("阵亡状态下无法使用物品"))
		return false
	case !p.isDead() && def.Revive:
		w.markProfileDirty(p.peerID, protocol.Noticef("只能在阵亡时使用"))
		return false
	case cat.BlockedInCombat && p.combatTicks > 0:
		w.markProfileDirty(p.peerID, protocol.Noticef("战斗中无法进食"))
		return false
	}
	if left := w.consumableCooldownTicks(p, cat.ID); left > 0 {
		if cat.ID == potionCategory {
			w.emitCastFail(p, protocol.CastFailPotionCooldown)
		}
		w.markProfileDirty(p.peerID, protocol.Noticef("同类物品冷却中 (%.1fs)", float64(left)/float64(max(1, w.tickRate))))
		return false
	}
	return true
}

// afterConsumableUse runs after a CmdUseBagSlot use of itemID from bag slot (which held count of it): when the use consumed the item it starts the category cooldown and removes every other buff of the same category, so food and elixir buffs never stack within a category.
func (w *World) afterConsumableUse(p *playerState, slot int, itemID string, count int) {
	if p.profile == nil {
		return
	}
	after := p.profile.Bag.Slot(slot)
	if after.Item == itemID && after.Count >= count {
		return // refused or failed: nothing was consumed
	}
	rules := data.CoreLoop().Consumables
	def, ok := rules.Item(itemID)
	if !ok {
		return
	}
	cat, _ := rules.Category(def.Category)
	ticks := max(1, w.secToTicks(cat.CooldownSec))
	if cat.ID == potionCategory {
		p.potionCDTicks = ticks
	} else {
		if p.cr.itemCD == nil {
			p.cr.itemCD = make(map[string]int)
		}
		p.cr.itemCD[cat.ID] = ticks
	}
	if def.Buff == "" || p.sheet == nil {
		return
	}
	others := rules.CategoryBuffs(cat.ID)
	for _, ae := range p.sheet.ActiveEffects() {
		if ae.Name != def.Buff && slices.Contains(others, ae.Name) {
			p.sheet.RemoveEffect(ae.Handle)
			p.buffsDirty = true
		}
	}
}

// useReviveItem consumes the revive item in bag slot and brings dead p back where it fell with the item's health share and brief respawn protection.
func (w *World) useReviveItem(p *playerState, slot int) {
	st := p.profile.Bag.Slot(slot)
	def, ok := data.CoreLoop().Consumables.Item(st.Item)
	if !ok || !def.Revive || !p.isDead() {
		return
	}
	if _, used := p.profile.UseConsumableAt(slot); !used {
		return
	}
	w.revivePlayer(p, def.ReviveHealthPct)
	w.placeRespawned(p, p.x, p.z)
	w.grantRespawnProtection(p)
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, protocol.Noticef("复燃余烬：已原地复活"))
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventHeal,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Value:      int32(math.Round(p.sheet.Value("health"))),
		Label:      "复燃余烬",
	})
}

// respecTalents refunds every talent point of p's active class for the gold price in data/talents.yaml points (progression.Profile.TalentRespecCost).
func (w *World) respecTalents(p *playerState) {
	if p.profile == nil {
		return
	}
	cost, refunded, err := p.profile.RespecTalents()
	if err != nil {
		if p.profile.TalentPointsSpent() == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("没有已分配的天赋点"))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("重置天赋需要 %d 金币", cost))
		}
		return
	}
	w.applyProfileStats(p, false)
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, protocol.Noticef("已重置天赋：返还 %d 点，花费 %d 金币", refunded, cost))
}

// repairNPCInRange returns the repair NPC (data/stats.yaml durability.repairNPCs) p stands within repairRange of, and the nearest repair NPC otherwise (nil outside the hub).
func (w *World) repairNPCInRange(p *playerState) (npc *townNPCState, inRange bool) {
	if w.zone != protocol.ZoneHub {
		return nil, false
	}
	rules := data.CoreLoop().Durability
	best := math.MaxFloat64
	for _, n := range w.townNPCs {
		if !slices.Contains(rules.RepairNPCs, n.def.ID) {
			continue
		}
		d := math.Hypot(float64(n.x-p.x), float64(n.z-p.z))
		if d <= rules.RepairRange {
			return n, true
		}
		if d < best {
			best, npc = d, n
		}
	}
	return npc, false
}

// repairGear repairs equipment slot (or every slot when slot < 0) for gold scaled by item level and missing durability, served only next to a repair NPC.
func (w *World) repairGear(p *playerState, slot int) {
	npc, ok := w.repairNPCInRange(p)
	if !ok {
		if npc == nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("附近没有可以修理装备的工匠"))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("距离%s太远（需在 %.0f 米内）", npc.def.Name, data.CoreLoop().Durability.RepairRange))
		}
		return
	}
	var (
		cost int
		err  error
	)
	if slot < 0 {
		cost, err = p.profile.RepairAll()
	} else {
		cost, err = p.profile.RepairSlot(slot)
	}
	if err != nil {
		w.markProfileDirty(p.peerID, repairErrorNotice(err))
		return
	}
	w.applyProfileStats(p, false)
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, protocol.Noticef("装备修理完成，花费 %d 金币", cost))
}

// repairErrorNotice is the player-facing text of a failed repair.
func repairErrorNotice(err error) string {
	switch err {
	case progression.ErrNothingToRepair:
		return protocol.Noticef("装备无需修理")
	case progression.ErrRepairGold:
		return protocol.Noticef("金币不足，无法修理")
	}
	return protocol.Noticef("无法修理该部位")
}

// equipRestrictionNotice is the player-facing text of an equip refused by the item's level or role requirement, "" for other failures.
func equipRestrictionNotice(err error) string {
	switch {
	case errors.Is(err, progression.ErrEquipLevel):
		return protocol.Noticef("等级不足，无法装备该物品")
	case errors.Is(err, progression.ErrEquipRole):
		return protocol.Noticef("你的职业定位无法装备该物品")
	}
	return ""
}

// grantEndgamePiece pays p's endgame ladder piece for the boss of enc just looted at the current difficulty (keyOut is the keystone run it completed), when p is at the level cap and the track's weekly limit allows it.
func (w *World) grantEndgamePiece(p *playerState, enc data.EncounterDef, keyOut keystoneOutcome) (string, bool) {
	if !p.profile.AtLevelCap() {
		return "", false
	}
	var (
		id  string
		err error
	)
	if enc.IsRaid {
		id, err = p.profile.GrantRaidEndgamePiece(enc, w.difficulty)
	} else {
		var key uint8
		if w.difficulty == data.DiffAscent && keyOut.valid {
			key = keyOut.level
		}
		id, err = p.profile.GrantDungeonEndgamePiece(w.difficulty, key)
	}
	return id, err == nil
}

// coreLoopView is p's ExtTagCoreLoop profile-update payload.
func (w *World) coreLoopView(p *playerState) protocol.CoreLoopView {
	prof := p.profile
	v := protocol.CoreLoopView{
		LevelCap:           uint8(min(255, progression.LevelCap())),
		TalentPointsEarned: uint8(min(255, prof.TalentPointsEarned())),
		TalentPointsSpent:  uint8(min(255, prof.TalentPointsSpent())),
		RespecCost:         uint32(max(0, prof.TalentRespecCost())),
		Durability:         prof.DurabilityView(),
		EndgameDungeonLeft: uint8(min(255, prof.EndgameDungeonPiecesLeft())),
	}
	rate := max(1, w.tickRate)
	toDsc := func(ticks int) uint16 { return uint16(min(math.MaxUint16, (ticks*10+rate-1)/rate)) }
	for _, cat := range data.CoreLoop().Consumables.Categories {
		if left := w.consumableCooldownTicks(p, cat.ID); left > 0 {
			v.Cooldowns = append(v.Cooldowns, protocol.ItemCooldownView{Category: cat.ID, RemainingDsc: toDsc(left)})
		}
	}
	return v
}

// appendCoreLoopExt sets p's ExtTagCoreLoop field on a profile update's extension list.
func (w *World) appendCoreLoopExt(p *playerState, ext []protocol.ExtField) []protocol.ExtField {
	return protocol.ExtSet(ext, protocol.ExtTagCoreLoop, protocol.AppendCoreLoop(nil, w.coreLoopView(p)))
}
