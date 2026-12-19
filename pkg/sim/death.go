package sim

import (
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// combatRulesState is one player's combat_rules.yaml runtime state.
type combatRulesState struct {
	immuneTicks  int                 // respawn protection: incoming damage is ignored until it runs out or the player attacks
	resCDTicks   int                 // Radiant Resurrection cooldown
	dr           map[string]*drState // PvP diminishing returns per crowd control kind
	lastCastFail uint8               // the latest CastFail* code sent to the player
	speedFlags   int                 // ticks whose horizontal movement was clamped by enforceSpeedLimit
	deathLogged  bool                // the current death is already in the combat event stream
	lastHitLabel string              // the latest hit taken, named as the killing blow in the death event
	// Core loop: combat hits counted toward the next durability wear point, gear that broke since the last profile drain (its cached max health and mana need a rebuild), and the remaining ticks of each consumable cooldown category.
	wearHits       int
	gearStatsStale bool
	itemCD         map[string]int
}

// deathCostSource is the effect source of the death cost debuff.
const deathCostSource = "death"

// emitKill puts an enemy death into the combat event stream: the enemy entityID died at (x, z), killed by sourcePeer (0 when unknown).
func (w *World) emitKill(entityID uint32, sourcePeer netplay.PeerID, x, z float32) {
	w.emitEvent(protocol.CombatEvent{Kind: protocol.EventKill, SourcePeer: uint32(sourcePeer), TargetID: entityID, ToX: x, ToZ: z})
}

// notePlayerDeath logs p's death once per death, naming the killing blow.
func (w *World) notePlayerDeath(p *playerState) {
	if p.cr.deathLogged {
		return
	}
	p.cr.deathLogged = true
	if !p.isBot {
		if p.profile != nil {
			// Dying costs every worn durable item data/stats.yaml durability.deathLossPct of its durability.
			lowBefore := len(p.profile.LowDurabilitySlots())
			w.onDurabilityChanged(p, p.profile.ApplyDeathDurabilityLoss(), lowBefore)
		}
		w.markProfileNotice(p.peerID, "") // ships the death state (release prompt and auto-release countdown) to the client
	}
	w.emitEvent(protocol.CombatEvent{Kind: protocol.EventDeath, TargetID: uint32(p.peerID), ToX: p.x, ToZ: p.z, Label: p.cr.lastHitLabel})
}

// isDead reports whether p has no health left.
func (p *playerState) isDead() bool {
	return p.sheet.Value("health") <= 0
}

// stepCombatRulesTimers counts down p's respawn protection and resurrection cooldown.
func (p *playerState) stepCombatRulesTimers() {
	if p.cr.immuneTicks > 0 {
		p.cr.immuneTicks--
		if p.cr.immuneTicks == 0 {
			p.buffsDirty = true
		}
	}
	if p.cr.resCDTicks > 0 {
		p.cr.resCDTicks--
	}
	for cat, left := range p.cr.itemCD {
		if left <= 1 {
			delete(p.cr.itemCD, cat)
		} else {
			p.cr.itemCD[cat] = left - 1
		}
	}
}

// stepDeadPlayer runs one tick of a dead player: casts are refused with CastFailDead, and in the open world the spirit is released automatically after death.autoReleaseSec. Dungeon and raid deaths wait for a release (outside a boss fight), a resurrection, or the end of the encounter.
func (w *World) stepDeadPlayer(p *playerState) {
	if p.hasInput && p.pendingInput.CastSlot != 0 {
		w.emitCastFail(p, protocol.CastFailDead)
	}
	if w.zone != protocol.ZoneHub {
		return
	}
	if p.respawnTicks == 0 {
		p.respawnTicks = max(1, w.secToTicks(w.rules.Death.AutoReleaseSec))
		return
	}
	p.respawnTicks--
	if p.respawnTicks == 0 {
		w.releaseSpirit(p)
	}
}

// bossFightInProgress reports whether the dungeon boss is engaged, which keeps dead players from releasing back into the instance.
func (w *World) bossFightInProgress() bool {
	if w.zone != protocol.ZoneDungeon || w.encounterState != protocol.EncounterActive || w.boss.sheet == nil {
		return false
	}
	hp := w.boss.sheet.Value("health")
	return hp > 0 && (w.boss.targetPeer != 0 || hp < w.bossScaledMaxHP())
}

// nearestUnlockedWaypoint returns the index of the open-world waypoint p has unlocked (or that starts unlocked) nearest to p, or -1.
func (w *World) nearestUnlockedWaypoint(p *playerState) int {
	best, bestD := -1, math.MaxFloat64
	for i, wp := range world.Waypoints {
		if !wp.DefaultUnlocked && (p.profile == nil || !p.profile.UnlockedWaypoints[wp.ID]) {
			continue
		}
		if d := math.Hypot(float64(wp.X-p.x), float64(wp.Z-p.z)); d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// releaseSpirit brings a dead player back at the respawn point of the zone: the nearest unlocked waypoint in the open world (the town graveyard when none is unlocked), the instance entrance in a dungeon or raid. Releasing costs the death debuff and grants respawn protection. It reports whether p was released.
func (w *World) releaseSpirit(p *playerState) bool {
	if !p.isDead() || w.encounterState == protocol.EncounterWipe {
		return false
	}
	switch w.zone {
	case protocol.ZoneHub:
		if wp := w.nearestUnlockedWaypoint(p); wp >= 0 {
			w.revivePlayer(p, w.rules.Death.ReleaseHealthPct)
			def := world.Waypoints[wp]
			w.placeRespawned(p, def.X, def.Z)
			if !p.isBot {
				w.markProfileDirty(p.peerID, protocol.Noticef("已在%s复活", def.Name))
			}
		} else {
			w.reviveAtGraveyard(p)
		}
	default:
		if w.bossFightInProgress() {
			if !p.isBot {
				w.markProfileDirty(p.peerID, protocol.Noticef("首领战斗进行中，暂时无法释放灵魂"))
			}
			return false
		}
		w.revivePlayer(p, w.rules.Death.ReleaseHealthPct)
		idx := slices.Index(w.sortedPeerIDs(), p.peerID)
		x, z := spawnPosForIndex(max(0, idx))
		w.placeRespawned(p, x, z)
		if !p.isBot {
			w.markProfileDirty(p.peerID, protocol.Noticef("已在副本入口复活"))
		}
	}
	w.applyDeathCost(p)
	w.grantRespawnProtection(p)
	return true
}

// placeRespawned puts a revived player on the ground at (x, z).
func (w *World) placeRespawned(p *playerState, x, z float32) {
	p.x, p.z = x, z
	p.y = 0
	if w.zone == protocol.ZoneHub {
		p.y = world.GroundHeight(w.terrain, x, z)
	}
	p.gliding = false
	p.swimming = false
	p.flying = false
	p.moveMode = protocol.MoveModeGround
}

// applyDeathCost applies the death.costEffect debuff (Weakened) to a player who released their spirit.
func (w *World) applyDeathCost(p *playerState) {
	if eff, ok := w.bundle.Effects[w.rules.Death.CostEffect]; ok && applyStackingEffect(p.sheet, deathCostSource, eff) {
		p.buffsDirty = true
	}
}

// grantRespawnProtection makes a revived player immune to damage for death.immunitySec; their first attack ends it early.
func (w *World) grantRespawnProtection(p *playerState) {
	p.cr.immuneTicks = max(1, w.secToTicks(w.rules.Death.ImmunitySec))
	p.buffsDirty = true
}

// canResurrect reports whether p's class knows Radiant Resurrection.
func (w *World) canResurrect(p *playerState) bool {
	return slices.Contains(w.rules.Death.Resurrect.Classes, p.classDef.ID)
}

// resurrectionTarget picks the dead ally Radiant Resurrection aims at: the selected ally when they are dead, otherwise the nearest dead player in range.
func (w *World) resurrectionTarget(p *playerState) *playerState {
	if ally, ok := w.players[p.allyTarget]; ok && ally != p && ally.isDead() {
		return ally
	}
	rng := w.rules.Death.Resurrect.Range
	var best *playerState
	bestD := math.MaxFloat64
	for _, q := range w.sortedPlayers {
		if q == p || !q.isDead() {
			continue
		}
		if d := math.Hypot(float64(q.x-p.x), float64(q.z-p.z)); d <= rng && d < bestD {
			best, bestD = q, d
		}
	}
	return best
}

// resurrectAlly casts Radiant Resurrection: a healer brings a dead ally back where they fell with resurrect.healthPct of their health, no death cost, and respawn protection. Every refusal is sent as a cast failure code. It reports whether an ally was resurrected.
func (w *World) resurrectAlly(p *playerState) bool {
	res := w.rules.Death.Resurrect
	switch {
	case p.isDead():
		w.emitCastFail(p, protocol.CastFailDead)
		return false
	case !w.canResurrect(p):
		w.emitCastFail(p, protocol.CastFailGeneric)
		return false
	}
	if reason := w.ccCastBlock(p); reason != 0 {
		w.emitCastFail(p, reason)
		return false
	}
	if p.cr.resCDTicks > 0 {
		w.emitCastFail(p, protocol.CastFailCooldown)
		return false
	}
	if p.sheet.Value("mana") < res.ManaCost {
		w.emitCastFail(p, protocol.CastFailNoMana)
		return false
	}
	target := w.resurrectionTarget(p)
	if target == nil {
		w.emitCastFail(p, protocol.CastFailInvalidTarget)
		return false
	}
	if math.Hypot(float64(target.x-p.x), float64(target.z-p.z)) > res.Range {
		w.emitCastFail(p, protocol.CastFailOutOfRange)
		return false
	}
	if !w.hasLineOfSight(p, target.x, target.y, target.z) {
		w.emitCastFail(p, protocol.CastFailLineOfSight)
		return false
	}
	_ = p.sheet.SetBase("mana", p.sheet.Value("mana")-res.ManaCost)
	p.cr.resCDTicks = w.secToTicks(res.CooldownSec)
	w.revivePlayer(target, res.HealthPct)
	w.placeRespawned(target, target.x, target.z)
	w.grantRespawnProtection(target)
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventHeal,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(target.peerID),
		FromX:      p.x,
		FromZ:      p.z,
		ToX:        target.x,
		ToZ:        target.z,
		Value:      int32(math.Round(target.sheet.Value("health"))),
		Label:      res.Label,
	})
	if !target.isBot {
		w.markProfileDirty(target.peerID, protocol.Noticef("%s 将你复活", p.name))
	}
	if !p.isBot {
		w.markProfileNotice(p.peerID, "") // ships the resurrection cooldown in the death state
	}
	return true
}

// deadBlockedCommand reports whether a dead player may not issue cmd: moving, trading, looting, gathering, shopping and opening chests all need a living character.
func deadBlockedCommand(kind uint8) bool {
	switch kind {
	case protocol.CmdTradeAction, protocol.CmdPickupLoot, protocol.CmdOpenChest, protocol.CmdMovementAction,
		protocol.CmdTeleportWaypoint, protocol.CmdMountAction, protocol.CmdProfessionAction, protocol.CmdShopAction, protocol.CmdBuyItem:
		return true
	}
	return false
}

// interceptCombatRulesCommand handles CmdCombatAction and rejects commands a dead player may not issue. It reports whether cmd was consumed.
func (w *World) interceptCombatRulesCommand(p *playerState, cmd protocol.Command) bool {
	if cmd.Kind == protocol.CmdCombatAction {
		switch cmd.Arg {
		case protocol.CombatActRelease:
			w.releaseSpirit(p)
		case protocol.CombatActResurrect:
			w.resurrectAlly(p)
		}
		w.markProfileNotice(p.peerID, "")
		return true
	}
	if p.isDead() && deadBlockedCommand(cmd.Kind) {
		w.markProfileDirty(p.peerID, protocol.Noticef("阵亡状态下无法进行此操作"))
		return true
	}
	if cmd.Kind == protocol.CmdBuyItem && p.profile != nil && !w.requireVendor(p, w.shopItemID(int(cmd.Arg))) {
		return true
	}
	return false
}

// deathStateView is the ExtTagDeathState payload of p's profile update.
func (w *World) deathStateView(p *playerState) protocol.DeathStateView {
	rate := max(1, w.tickRate)
	v := protocol.DeathStateView{Dead: p.isDead()}
	if v.Dead && w.zone == protocol.ZoneHub && p.respawnTicks > 0 {
		v.AutoReleaseSec = uint16(min(math.MaxUint16, (p.respawnTicks+rate-1)/rate))
	}
	if p.cr.resCDTicks > 0 {
		v.ResurrectCDSec = uint16(min(math.MaxUint16, (p.cr.resCDTicks+rate-1)/rate))
	}
	return v
}

// combatStatsView is the ExtTagCombatStats payload: p's server-computed character panel stats.
func (p *playerState) combatStatsView() protocol.CombatStatsView {
	s := p.combatStats()
	return protocol.CombatStatsView{
		Attack:           float32(s.Attack),
		Healing:          float32(s.Healing),
		MaxHealth:        float32(p.maxHealth),
		Defense:          float32(s.Defense),
		Mitigation:       float32(s.Mitigation),
		CritChance:       float32(s.CritChance),
		CritDamage:       float32(s.CritDamage),
		Haste:            float32(s.Haste),
		ElementalMastery: float32(s.ElementalMastery),
		Dodge:            float32(s.Dodge),
	}
}

// appendCombatRulesExt adds the character panel stats and the death state to a profile update's extension block.
func (w *World) appendCombatRulesExt(p *playerState, ext []protocol.ExtField) []protocol.ExtField {
	ext = protocol.ExtSet(ext, protocol.ExtTagCombatStats, protocol.AppendCombatStats(nil, p.combatStatsView()))
	return protocol.ExtSet(ext, protocol.ExtTagDeathState, protocol.AppendDeathState(nil, w.deathStateView(p)))
}

// SpeedViolations returns how many ticks of peer's movement were clamped by the speed limit.
func (w *World) SpeedViolations(peer netplay.PeerID) int {
	if p, ok := w.players[peer]; ok {
		return p.cr.speedFlags
	}
	return 0
}
