package sim

import (
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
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
	// castFailThrottleSec spaces out repeated cast failure events of one player.
	castFailThrottleSec = 0.75
)

func isOffGCDSkill(sk data.SkillSlotDef) bool {
	return sk.Kind == data.SkillTaunt || sk.Kind == data.SkillInterrupt || sk.Kind == data.SkillSelfBuff
}

// bonuses returns p's passive stat bonuses (level, gear, talents, social); AI companions without a profile have none.
func (p *playerState) bonuses() progression.StatBonuses {
	if p.profile == nil {
		return progression.StatBonuses{}
	}
	return p.profile.StatBonuses()
}

// level returns p's character level (1 for AI companions).
func (p *playerState) level() int {
	if p.profile == nil {
		return 1
	}
	return max(1, p.profile.Level)
}

// buffInputs reads the timed-buff inputs of the stat formulas off p's sheet.
func (p *playerState) buffInputs() progression.BuffInputs {
	in := progression.NoBuffs
	s := p.sheet
	if s == nil {
		return in
	}
	in.DamageMult = s.Value("damage_mult")
	in.HealMult = s.Value("heal_mult")
	in.CritBonus = s.Value("crit_bonus")
	in.Feast = s.HasTag("status.buff.feast")
	in.Surge = s.HasTag("status.buff.surge")
	in.ArcaneFlask = s.HasTag("status.buff.flask.arcane")
	in.Resolve = s.HasTag("status.buff.resolve")
	if s.HasTag("status.buff.haste") {
		in.HasteBuffs++
	}
	if in.ArcaneFlask {
		in.HasteBuffs++
	}
	return in
}

// combatStats evaluates every stat formula (pkg/progression/stats.go) for p.
func (p *playerState) combatStats() progression.CombatStats {
	return progression.ComputeCombatStats(p.classDef.ID, p.level(), p.classDef.MaxHealth, p.bonuses(), p.buffInputs())
}

func (p *playerState) cooldownScale() float64 {
	return progression.CooldownScale(p.bonuses(), p.buffInputs())
}

func (p *playerState) critDamageMult() float64 {
	return progression.CritDamage(p.classDef.ID, p.buffInputs())
}

func (p *playerState) dodgeChance() float64 {
	return progression.DodgeChance(p.classDef.ID, p.buffInputs())
}

// mitigation is the share of incoming damage p's defense removes.
func (p *playerState) mitigation() float64 {
	return progression.Mitigation(progression.DefenseRating(p.classDef.ID), p.level())
}

// outgoingDamageFactor is the attack formula's damage multiplier for p.
func (p *playerState) outgoingDamageFactor() float64 {
	return progression.DamageFactor(p.bonuses(), p.buffInputs())
}

// markInCombat records one combat hit p dealt or took (every damage path, DoT ticks included, calls it): p stays in combat for combatHoldSec, is knocked off its mount, and its gear wears (wearFromCombatHit).
func (w *World) markInCombat(p *playerState) {
	if p == nil {
		return
	}
	p.combatTicks = w.secToTicks(combatHoldSec)
	if p.mountedID > 0 {
		w.dismountPlayer(p, "进入战斗，已从坐骑上下来")
	}
	w.wearFromCombatHit(p)
}

// wearFromCombatHit counts p's combat hits and wears one durability point off every occupied durable slot each data.DurabilityRules.WearEveryHits hits.
func (w *World) wearFromCombatHit(p *playerState) {
	if p.isBot || p.profile == nil {
		return
	}
	p.cr.wearHits++
	if p.cr.wearHits < data.CoreLoop().Durability.WearEveryHits {
		return
	}
	p.cr.wearHits = 0
	lowBefore := len(p.profile.LowDurabilitySlots())
	w.onDurabilityChanged(p, p.profile.WearFromUse(), lowBefore)
}

// onDurabilityChanged refreshes p's stats and client view after its gear lost durability; broke lists the slots that just broke and lowBefore is how many slots were at low durability before the loss, so crossing the warning threshold sends a repair warning.
func (w *World) onDurabilityChanged(p *playerState, broke []int, lowBefore int) {
	if len(broke) == 0 {
		if len(p.profile.LowDurabilitySlots()) > lowBefore {
			w.markProfileNotice(p.peerID, protocol.Noticef("装备耐久度过低，请尽快到铁匠或商人处修理"))
			return
		}
		w.markProfileNotice(p.peerID, "")
		return
	}
	// Damage and healing read the gear bonuses live (playerState.bonuses), so a broken item stops counting at once; the cached maximum health and mana are rebuilt at the next profile drain, because this runs inside damage resolution that still holds p's stat sheet.
	p.cr.gearStatsStale = true
	names := make([]string, 0, len(broke))
	for _, i := range broke {
		names = append(names, progression.EquipmentSlotNames[i])
	}
	w.markProfileDirty(p.peerID, protocol.Noticef("装备已损坏（%s），失去全部属性，请到铁匠或商人处修理", strings.Join(names, "、")))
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
	// Attacking ends respawn protection.
	p.cr.immuneTicks = 0
	mult := p.outgoingDamageFactor() * rankMult * comboMult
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
		total *= progression.CritHealMultiplier()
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

// applyCombatDebuffs applies the skill's onHitEffects (Sunder Armor, Frostbite, stuns, ...) onto the struck enemy target sheet: crowd control goes through applyCrowdControl (boss immunity), the rest through applyStackingEffect (stack limits and refresh).
func (w *World) applyCombatDebuffs(p *playerState, sk data.SkillSlotDef, targetSheet *stats.Sheet) {
	if p == nil || targetSheet == nil {
		return
	}
	isBoss := w.zone == protocol.ZoneDungeon && targetSheet == w.boss.sheet
	for _, name := range sk.OnHitEffects {
		w.applyEnemyEffect(p.caster.Source, name, targetSheet, nil, isBoss)
	}
}

// applyOnHitToPlayer applies the skill's onHitEffects to a PvP victim: crowd control with diminishing returns, other debuffs with their stacking rules.
func (w *World) applyOnHitToPlayer(p, victim *playerState, sk data.SkillSlotDef) {
	if p == nil || victim == nil || victim.sheet.Value("health") <= 0 {
		return
	}
	for _, name := range sk.OnHitEffects {
		w.applyEnemyEffect(p.caster.Source, name, victim.sheet, victim, false)
	}
}

// applyEnemyEffect applies the stats.yaml effect name from source onto an enemy sheet, routing crowd control through applyCrowdControl.
func (w *World) applyEnemyEffect(source, name string, sheet *stats.Sheet, victim *playerState, isBoss bool) bool {
	eff, ok := w.bundle.Effects[name]
	if !ok || sheet == nil {
		return false
	}
	fresh := !effectActive(sheet, name)
	var applied bool
	if kind, isCC := w.rules.CCKindOfEffect(name); isCC {
		applied = w.applyCrowdControl(source, kind, eff, sheet, victim, isBoss)
	} else {
		applied = applyStackingEffect(sheet, source, eff)
		if applied && victim != nil {
			victim.buffsDirty = true
		}
	}
	if applied && fresh {
		w.noteEffectStarted(source, sheet, eff)
	}
	return applied
}

// castFailLabels are the Chinese fallback labels of each cast failure code, for clients that predate the codes.
var castFailLabels = [protocol.CastFailReasonCount]string{
	protocol.CastFailGeneric:        "无法施放",
	protocol.CastFailOutOfRange:     "超出射程",
	protocol.CastFailLineOfSight:    "视线受阻",
	protocol.CastFailCooldown:       "技能冷却中",
	protocol.CastFailGlobalCooldown: "公共冷却中",
	protocol.CastFailNoMana:         "法力不足",
	protocol.CastFailNoEnergy:       "元素能量不足",
	protocol.CastFailDead:           "已阵亡，无法施法",
	protocol.CastFailStunned:        "处于昏迷，无法施法",
	protocol.CastFailSilenced:       "处于沉默，无法施法",
	protocol.CastFailInvalidTarget:  "没有可攻击目标",
	protocol.CastFailSafeZone:       "安全区内无法攻击",
	protocol.CastFailPotionCooldown: "药水冷却中",
}

// emitCastFail tells p (and only p's client shows it) why a cast or quick-use was refused: the reason code travels in Value, a Chinese fallback in Label. Repeated failures are throttled to one per castFailThrottleSec.
func (w *World) emitCastFail(p *playerState, reason uint8) {
	if p == nil || p.isBot || p.castFailCDTicks > 0 {
		return
	}
	if reason >= protocol.CastFailReasonCount {
		reason = protocol.CastFailGeneric
	}
	p.castFailCDTicks = w.secToTicks(castFailThrottleSec)
	p.cr.lastCastFail = reason
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventCastFail,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Value:      int32(reason),
		Label:      castFailLabels[reason],
	})
}

// lineOfSight reports whether nothing on the open-world heightmap rises above the straight line from eyeHeight over (ax, ay, az) to eyeHeight over (bx, by, bz). Instances are flat arenas, so it is always true outside the hub.
func (w *World) lineOfSight(ax, ay, az, bx, by, bz float32) bool {
	if w.zone != protocol.ZoneHub || w.terrain == nil {
		return true
	}
	eye := float32(w.rules.Casting.EyeHeight)
	step := float32(w.rules.Casting.LoSStep)
	dx, dz := bx-ax, bz-az
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	if dist <= step {
		return true
	}
	n := min(int(dist/step), 400)
	y0, y1 := ay+eye, by+eye
	for i := 1; i < n; i++ {
		t := float32(i) / float32(n)
		ground := world.GroundHeight(w.terrain, ax+dx*t, az+dz*t)
		if ground > y0+(y1-y0)*t {
			return false
		}
	}
	return true
}

// hasLineOfSight is lineOfSight between two players' or a player's and a target's feet.
func (w *World) hasLineOfSight(p *playerState, tx, ty, tz float32) bool {
	return w.lineOfSight(p.x, p.y, p.z, tx, ty, tz)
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
		return protocol.Noticef("技能槽位 %d 不存在", slot+1)
	}
	if rank >= progression.MaxSkillRank {
		return protocol.Noticef("%s 已达最高等级 Lv.%d", label, progression.MaxSkillRank)
	}
	gold, shards := prof.SkillUpgradeCost(slot)
	return protocol.Noticef("升级 %s 至 Lv.%d 需要 %d 金币与 %d 以太碎片（当前 %d 金币 / %d 碎片）", label, rank+1, gold, shards, prof.Gold, prof.Bag.Count("aether-shard"))
}
