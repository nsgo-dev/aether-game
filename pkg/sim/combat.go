package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/stats"
)

const (
	baseGCDSec     = 0.30
	potionCDSec    = 10.0
	combatHoldSec  = 6.0
	tauntFixateSec = 3.5
	// Melee adds (vanguards, summoned thralls): swing damage default when encounters.yaml sets no addDamage, reach, chase speed, swing interval, and the threat lead a taunt grants.
	defaultAddMeleeDamage         = 10.0
	addMeleeRange         float32 = 2.4
	addMoveSpeed          float32 = 4.4
	addMeleeSec                   = 2.4
	addTauntThreat                = 120.0
	meleeOTRatio                  = 1.10 // 110% threat required to pull aggro in melee range
	rangedOTRatio                 = 1.30 // 130% threat required to pull aggro at range
	meleeOTRange                  = 6.0
	baseCritDmgMult               = 1.65
	baseCritHealMult              = 1.50
)

func isOffGCDSkill(sk data.SkillSlotDef) bool {
	return sk.Kind == data.SkillTaunt || sk.Kind == data.SkillInterrupt || sk.Kind == data.SkillSelfBuff
}

func (p *playerState) cooldownScale() float64 {
	scale := 1.0
	if p.profile != nil {
		scale = p.profile.StatBonuses().CooldownScale()
	}
	if p.sheet != nil && p.sheet.HasTag("status.buff.haste") {
		scale *= 0.90
	}
	if p.sheet != nil && p.sheet.HasTag("status.buff.flask.arcane") {
		scale *= 0.90
	}
	if scale < 0.55 {
		scale = 0.55
	}
	return scale
}

func (p *playerState) critDamageMult() float64 {
	mult := baseCritDmgMult
	if p.classIdx == 2 { // Arcanist: sharper spell crit multiplier
		mult += 0.10
	}
	if p.sheet != nil && p.sheet.HasTag("status.buff.surge") {
		mult += 0.10
	}
	return mult
}

func (p *playerState) dodgeChance() float64 {
	chance := 0.05
	if p.classIdx == 0 { // Vanguard: nimble shield parry/dodge bonus
		chance += 0.04
	}
	if p.sheet != nil && p.sheet.HasTag("status.buff.resolve") {
		chance += 0.04
	}
	return chance
}

func (w *World) markInCombat(p *playerState) {
	if p == nil {
		return
	}
	p.combatTicks = w.secToTicks(combatHoldSec)
}

func (w *World) grantShield(p *playerState, amount float64, durSec float64) {
	if p == nil || amount <= 0 || p.sheet.Value("health") <= 0 {
		return
	}
	rounded := math.Round(amount)
	if rounded > p.shield {
		p.shield = rounded
	}
	ticks := w.secToTicks(durSec)
	if ticks > p.shieldTicks {
		p.shieldTicks = ticks
	}
}

func (w *World) addCombatThreat(p *playerState, amount float64) {
	if p == nil || amount <= 0 {
		return
	}
	scaled := int32(math.Round(amount * p.classDef.ThreatMultiplier))
	if scaled > 0 {
		p.threat += scaled
	}
}

// pickThreatTarget applies the aggro rule every threat-table enemy (wild monsters, melee adds) shares with the boss (pickBossTarget): the enemy attacks its highest-threat valid player, but the player it is already attacking (cur) keeps aggro until someone's threat is over meleeOTRatio (110%) of cur's while within meleeOTRange of the enemy at (ex, ez), or over rangedOTRatio (130%) from farther away. Equal threats go to the lower peer ID so the choice never depends on map order. Returns nil when no valid player has threat.
func (w *World) pickThreatTarget(threat map[netplay.PeerID]float64, cur netplay.PeerID, ex, ez float32, valid func(*playerState) bool) *playerState {
	var best *playerState
	bestVal := 0.0
	for peer, th := range threat {
		if th <= 0 {
			continue
		}
		p := w.players[peer]
		if p == nil || !valid(p) {
			continue
		}
		if best == nil || th > bestVal || (th == bestVal && p.peerID < best.peerID) {
			best, bestVal = p, th
		}
	}
	if best == nil || best.peerID == cur {
		return best
	}
	holder := w.players[cur]
	if holder == nil || !valid(holder) || threat[cur] <= 0 {
		return best
	}
	ratio := rangedOTRatio
	if math.Hypot(float64(best.x-ex), float64(best.z-ez)) <= meleeOTRange {
		ratio = meleeOTRatio
	}
	if bestVal <= threat[cur]*ratio {
		return holder
	}
	return best
}

// addWildHealThreat gives healer threat on every open-world monster already fighting target (target is on its threat table and it is not evading home), the way a heal draws the attention of the enemies engaged with the healed ally. Monsters that are not engaged with target gain nothing.
func (w *World) addWildHealThreat(healer, target *playerState, amount float64) {
	if w.zone != protocol.ZoneHub || healer == nil || target == nil || amount <= 0 {
		return
	}
	mult := healer.classDef.ThreatMultiplier
	if mult <= 0 {
		mult = 1.0
	}
	for _, m := range w.wildMobs {
		if m.respawnTicks > 0 || m.aiState == protocol.MobAIEvade || m.sheet.Value("health") <= 0 {
			continue
		}
		if m.threat[target.peerID] <= 0 {
			continue
		}
		m.threat[healer.peerID] += amount * mult
	}
}

// applyTargetDamageModifiers applies the target-side modifiers every hit on a boss or add obeys, without crit or variance: the 0.5x crystal shield on the boss while a shieldsBoss add lives, and the target's damage_taken stat (boss-exposed +30%, sunder-armor +10%/stack, taunt-fixate +5%).
func (w *World) applyTargetDamageModifiers(targetSheet *stats.Sheet, hittingBoss bool, dmg float64) float64 {
	if hittingBoss && w.hasAliveAdds() {
		dmg *= 0.50
	}
	if dt := targetSheet.Value("damage_taken"); dt > 0 {
		dmg *= dt
	}
	return dmg
}

// applyScaledDamage executes the unified authoritative damage formula:
// base * damageMultiplier * rankMult * comboMult * targetVuln * variance * crit,
// records CritHits/TotalHits telemetry, applies target HP delta, and adds damage-proportional threat.
func (w *World) applyScaledDamage(
	p *playerState,
	targetSheet *stats.Sheet,
	baseRaw float64,
	rankMult, comboMult float64,
	hittingBoss bool,
	guaranteedCrit bool,
	alreadyAppliedBase float64,
) (finalDmg int32, isCrit bool) {
	if baseRaw <= 0 || targetSheet == nil {
		return 0, false
	}
	mult := p.damageMultiplier() * rankMult * comboMult
	if mult < 0.25 {
		mult = 0.25
	}
	dmg := baseRaw * mult

	dmg = w.applyTargetDamageModifiers(targetSheet, hittingBoss, dmg)

	// Deterministic ±6% combat variance so hits feel organic rather than static constants.
	varRoll := 0.94 + float64(w.nextRoll(121))/1000.0
	dmg *= varRoll

	p.totalHits++
	if guaranteedCrit || w.rollCrit(p.critChance()) {
		isCrit = true
		p.critHits++
		dmg *= p.critDamageMult()
	}

	final := math.Max(1, math.Round(dmg))
	// Reconcile against any base instant-effect amount already subtracted by ability.Caster.
	delta := final - alreadyAppliedBase
	if delta > 0 {
		_ = targetSheet.SetBase("health", math.Max(0, targetSheet.Value("health")-delta))
	} else if delta < 0 {
		capHP := targetSheet.Value("health") - delta
		if hittingBoss {
			capHP = math.Min(w.bossScaledMaxHP(), capHP)
		}
		_ = targetSheet.SetBase("health", capHP)
	}

	finalDmg = int32(final)
	p.damageDone += finalDmg
	w.addCombatThreat(p, float64(finalDmg)*1.15)
	if w.zone == protocol.ZoneDungeon {
		w.addAddThreat(w.addBySheet(targetSheet), p, float64(finalDmg)*1.15)
	}
	w.markInCombat(p)
	return finalDmg, isCrit
}

// applyDirectHeal resolves a direct heal with critical heal rolls (1.50x),
// effective-heal vs overhealing split, healer threat generation, and combat event emission.
func (w *World) applyDirectHeal(
	healer, target *playerState,
	rawHeal float64,
	rankMult float64,
	label string,
	alreadyAppliedBase float64,
) (actual int32, overheal int32, isCrit bool) {
	if healer == nil || target == nil || target.sheet.Value("health") <= 0 || rawHeal <= 0 {
		return 0, 0, false
	}
	total := rawHeal * healer.healMultiplier() * rankMult
	healer.totalHits++
	if w.rollCrit(healer.critChance()) {
		isCrit = true
		healer.critHits++
		total *= baseCritHealMult
	}
	total = math.Max(1, math.Round(total))

	curHP := target.sheet.Value("health")
	// Account for any base instant heal already added by ability.Caster before this callback.
	preHP := math.Max(0, curHP-alreadyAppliedBase)
	targetAfter := math.Min(target.maxHealth, preHP+total)
	_ = target.sheet.SetBase("health", targetAfter)

	restored := math.Max(0, targetAfter-preHP)
	over := math.Max(0, total-restored)
	actual = int32(math.Round(restored))
	overheal = int32(math.Round(over))

	healer.healingDone += actual
	healer.overhealing += overheal
	if actual > 0 {
		w.addCombatThreat(healer, float64(actual)*0.45)
		w.addHealThreat(healer, float64(actual)*0.45)
		w.addWildHealThreat(healer, target, float64(actual)*0.45)
	}
	if target.combatTicks > 0 || w.zone == protocol.ZoneDungeon {
		w.markInCombat(healer)
	}

	evKind := protocol.EventHeal
	if isCrit {
		evKind = protocol.EventCritHeal
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:       evKind,
		SourcePeer: uint32(healer.peerID),
		TargetID:   uint32(target.peerID),
		FromX:      healer.x,
		FromZ:      healer.z,
		ToX:        target.x,
		ToZ:        target.z,
		Value:      int32(total),
		Label:      label,
	})
	return actual, overheal, isCrit
}

// applyCombatDebuffs applies the skill's onHitEffects (Sunder Armor, Frostbite, ...) onto the struck enemy target sheet.
func (w *World) applyCombatDebuffs(p *playerState, sk data.SkillSlotDef, targetSheet *stats.Sheet) {
	if p == nil || targetSheet == nil {
		return
	}
	for _, name := range sk.OnHitEffects {
		if eff, ok := w.bundle.Effects[name]; ok {
			_, _ = targetSheet.Apply(p.caster.Source, eff)
		}
	}
}

func (w *World) emitCastFail(p *playerState, reason string) {
	if p == nil || p.isBot || p.castFailCDTicks > 0 {
		return
	}
	p.castFailCDTicks = w.secToTicks(0.75)
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventCastFail,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Label:      reason,
	})
}

func (w *World) applyCDRToAbility(p *playerState, abilityID string) {
	if p == nil || abilityID == "" {
		return
	}
	scale := p.cooldownScale()
	if scale >= 0.999 {
		return
	}
	st := p.caster.Snapshot()
	for i := range st.Abilities {
		if st.Abilities[i].ID == abilityID && st.Abilities[i].Cooldown > 1 {
			scaled := int(math.Round(float64(st.Abilities[i].Cooldown) * scale))
			if scaled < 1 {
				scaled = 1
			}
			st.Abilities[i].Cooldown = scaled
			_ = p.caster.Restore(&st)
			p.hasActiveCD = true
			return
		}
	}
}

func (w *World) computePlayerThreatPct(p *playerState) (pct uint8, hasAggro, highWarn bool) {
	if w.zone != protocol.ZoneDungeon || w.boss.sheet.Value("health") <= 0 || p.sheet.Value("health") <= 0 {
		return 0, false, false
	}
	if w.boss.targetPeer == p.peerID {
		return 100, true, false
	}
	tgt, ok := w.players[w.boss.targetPeer]
	if !ok || tgt.threat <= 0 {
		if p.threat > 0 {
			return 100, false, true
		}
		return 0, false, false
	}
	ratio := float64(p.threat) / float64(tgt.threat) * 100.0
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 255 {
		ratio = 255
	}
	pct = uint8(math.Round(ratio))
	highWarn = pct >= 85 && p.classIdx != 0
	return pct, false, highWarn
}

// skillUpgradeFailNotice explains why upgrading skill slot (0-based) was refused: an unknown slot, a skill already at MaxSkillRank, or the exact Gold and Aether Shards still missing for the next rank.
func skillUpgradeFailNotice(prof *progression.Profile, slot int, label string, rank int) string {
	if label == "" {
		return fmt.Sprintf("技能槽位 %d 不存在", slot+1)
	}
	if rank >= progression.MaxSkillRank {
		return fmt.Sprintf("%s 已达最高等级 Lv.%d", label, progression.MaxSkillRank)
	}
	gold, shards := prof.SkillUpgradeCost(slot)
	return fmt.Sprintf("升级 %s 至 Lv.%d 需要 %d 金币与 %d 以太碎片（当前 %d 金币 / %d 碎片）", label, rank+1, gold, shards, prof.Gold, prof.Bag.Count("aether-shard"))
}
