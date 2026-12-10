package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

const (
	mobCastNone       uint8 = 0
	mobCastSlimeLeap  uint8 = 1
	mobCastHeavyCleave uint8 = 2
	mobCastElemBolt   uint8 = 3
	mobCastArcaneNova uint8 = 4
	mobCastSeismicSlam uint8 = 5
	mobCastElemBarrage uint8 = 6

	mobCallForHelpRadius = 9.0
)

func (m *wildMobState) aggroRange() float64 {
	switch m.camp.Kind {
	case 1:
		return 9.5
	case 2:
		return 11.0
	case 3:
		return 13.5
	case 4:
		return 15.0
	default:
		return wildMobAggroRange
	}
}

func (m *wildMobState) leashRange() float64 {
	if m.camp.Kind == 4 {
		return 28.0
	}
	return 20.5
}

func (m *wildMobState) patrolSpeed() float32 {
	switch m.camp.Kind {
	case 1:
		return 1.55
	case 2:
		return 1.75
	case 3:
		return 1.60
	case 4:
		return 1.95
	default:
		return 1.65
	}
}

func (m *wildMobState) chaseSpeed() float32 {
	var spd float32 = 3.1
	switch m.camp.Kind {
	case 1:
		spd = 3.05
	case 2:
		spd = 3.35
	case 3:
		spd = 2.95
	case 4:
		spd = 3.65
	}
	if m.enraged {
		spd *= 1.25
	}
	if m.sheet.HasTag("status.debuff.frostbite") {
		spd *= 0.75
	}
	return spd
}

func (m *wildMobState) castProgress() float32 {
	if m.aiState != protocol.MobAICast || m.castTotal <= 0 {
		return 0
	}
	p := float32(m.castTicks) / float32(m.castTotal)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// onWildMobDamaged registers combat threat, wakes patrolling mobs even from ranged
// hits, and triggers pack Call-for-Help alerting nearby allies within 9m.
func (w *World) onWildMobDamaged(m *wildMobState, attacker *playerState, dmg float64) {
	if m == nil || attacker == nil || m.respawnTicks > 0 || m.aiState == protocol.MobAIEvade {
		return
	}
	m.lastAttacker = attacker.peerID
	if m.threat == nil {
		m.threat = make(map[netplay.PeerID]float64)
	}
	mult := attacker.classDef.ThreatMultiplier
	if mult <= 0 {
		mult = 1.0
	}
	m.threat[attacker.peerID] += math.Max(10, dmg) * mult

	if m.aiState == protocol.MobAIPatrol {
		m.aiState = protocol.MobAIAlert
		m.alertTicks = w.secToTicks(0.42)
		m.yaw = float32(math.Atan2(float64(attacker.x-m.x), float64(attacker.z-m.z)))
		w.alertNearbyWildPack(m, attacker)
	}
}

// onWildMobTaunt forces a wild monster to fixate on the taunting Tank for 3.5 seconds.
func (w *World) onWildMobTaunt(m *wildMobState, tank *playerState) {
	if m == nil || tank == nil || m.respawnTicks > 0 || m.aiState == protocol.MobAIEvade {
		return
	}
	if m.threat == nil {
		m.threat = make(map[netplay.PeerID]float64)
	}
	top := 0.0
	for _, v := range m.threat {
		if v > top {
			top = v
		}
	}
	m.threat[tank.peerID] = top + 120
	m.fixatePeer = tank.peerID
	m.fixateTicks = w.secToTicks(3.5)
	m.lastAttacker = tank.peerID
	if m.aiState == protocol.MobAIPatrol {
		m.aiState = protocol.MobAIAlert
		m.alertTicks = w.secToTicks(0.35)
		w.alertNearbyWildPack(m, tank)
	}
}

// tryInterruptWildMob cancels an active monster special windup cast, exposing the mob.
func (w *World) tryInterruptWildMob(m *wildMobState, interrupter *playerState, dmg int32) bool {
	if m == nil || interrupter == nil || m.aiState != protocol.MobAICast || m.castKind == mobCastNone {
		return false
	}
	m.castKind = mobCastNone
	m.castTicks = 0
	m.castTotal = 0
	m.specialCD = w.secToTicks(5.0)
	if m.enraged {
		m.aiState = protocol.MobAIEnrage
	} else {
		m.aiState = protocol.MobAIChase
	}
	if eff, ok := w.bundle.Effects["boss-exposed"]; ok {
		_, _ = m.sheet.Apply(interrupter.caster.Source, eff)
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventInterrupt,
		SourcePeer: uint32(interrupter.peerID),
		TargetID:   m.entityID,
		FromX:      interrupter.x,
		FromZ:      interrupter.z,
		ToX:        m.x,
		ToZ:        m.z,
		Value:      dmg,
		Label:      "打断!",
	})
	return true
}

func (w *World) alertNearbyWildPack(origin *wildMobState, target *playerState) {
	if origin == nil || target == nil {
		return
	}
	for _, ally := range w.wildMobs {
		if ally == origin || ally.respawnTicks > 0 || ally.sheet.Value("health") <= 0 {
			continue
		}
		if ally.aiState != protocol.MobAIPatrol {
			continue
		}
		if math.Hypot(float64(ally.x-origin.x), float64(ally.z-origin.z)) <= mobCallForHelpRadius {
			if ally.threat == nil {
				ally.threat = make(map[netplay.PeerID]float64)
			}
			ally.threat[target.peerID] += 25
			ally.aiState = protocol.MobAIAlert
			ally.alertTicks = w.secToTicks(0.50)
			ally.yaw = float32(math.Atan2(float64(target.x-ally.x), float64(target.z-ally.z)))
		}
	}
}

func (w *World) pickWildMobTarget(m *wildMobState, peerIDs []netplay.PeerID) *playerState {
	validPlayer := func(p *playerState) bool {
		if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
			return false
		}
		if math.Hypot(float64(p.x), float64(p.z)) < float64(world.TownSafeRadius) {
			return false
		}
		return true
	}

	// 1. Respect active Tank taunt fixate.
	if m.fixateTicks > 0 && m.fixatePeer != 0 {
		if p, ok := w.players[m.fixatePeer]; ok && validPlayer(p) {
			return p
		}
	}

	// 2. Highest threat player in combat table (within generous pursuit range).
	var bestThreat *playerState
	bestVal := 0.0
	for peer, th := range m.threat {
		if th <= 0 {
			continue
		}
		p, ok := w.players[peer]
		if !ok || !validPlayer(p) {
			continue
		}
		if math.Hypot(float64(p.x-m.camp.X), float64(p.z-m.camp.Z)) > m.leashRange()+4.0 {
			continue
		}
		if th > bestVal {
			bestVal = th
			bestThreat = p
		}
	}
	if bestThreat != nil {
		return bestThreat
	}

	// 3. Proximity aggro scan when patrolling/idle.
	var nearest *playerState
	bestDist := m.aggroRange()
	for _, id := range peerIDs {
		p := w.players[id]
		if !validPlayer(p) {
			continue
		}
		d := math.Hypot(float64(p.x-m.x), float64(p.z-m.z))
		if d < bestDist {
			bestDist = d
			nearest = p
		}
	}
	return nearest
}

func (w *World) beginWildMobEvade(m *wildMobState) {
	m.aiState = protocol.MobAIEvade
	m.castKind = mobCastNone
	m.castTicks = 0
	m.castTotal = 0
	m.fixatePeer = 0
	m.fixateTicks = 0
	m.enraged = false
	clear(m.threat)
}

func (w *World) stepWildMobAI(m *wildMobState, peerIDs []netplay.PeerID, dt float32) {
	if m.specialCD > 0 {
		m.specialCD--
	}
	if m.fixateTicks > 0 {
		m.fixateTicks--
		if m.fixateTicks == 0 {
			m.fixatePeer = 0
		}
	}

	homeDist := math.Hypot(float64(m.x-m.camp.X), float64(m.z-m.camp.Z))

	// State: Evade — sprint home invulnerable, heal rapidly, then resume Patrol.
	if m.aiState == protocol.MobAIEvade {
		if homeDist <= 0.75 {
			m.x = m.camp.X
			m.z = m.camp.Z
			m.y = world.GroundHeight(w.terrain, m.x, m.z)
			_ = m.sheet.SetBase("health", m.camp.MaxHP)
			m.aiState = protocol.MobAIPatrol
			m.patrolWait = 0
			return
		}
		dx := m.camp.X - m.x
		dz := m.camp.Z - m.z
		d := float32(homeDist)
		m.x += (dx / d) * 5.8 * dt
		m.z += (dz / d) * 5.8 * dt
		m.y = world.GroundHeight(w.terrain, m.x, m.z)
		m.yaw = smoothAngleLerp(m.yaw, float32(math.Atan2(float64(dx), float64(dz))), min(float32(1.0), dt*9.0))
		_ = m.sheet.SetBase("health", math.Min(m.camp.MaxHP, m.sheet.Value("health")+m.camp.MaxHP*0.35*float64(dt)))
		return
	}

	target := w.pickWildMobTarget(m, peerIDs)

	// Check leash break or lost target.
	if homeDist > m.leashRange() || (target == nil && m.aiState != protocol.MobAIPatrol) {
		if homeDist > 1.2 || m.sheet.Value("health") < m.camp.MaxHP {
			w.beginWildMobEvade(m)
		} else {
			m.aiState = protocol.MobAIPatrol
			clear(m.threat)
		}
		return
	}

	// State: Patrol — walk deterministic camp patrol route, scan for players.
	if m.aiState == protocol.MobAIPatrol {
		if target != nil {
			if m.threat == nil {
				m.threat = make(map[netplay.PeerID]float64)
			}
			m.threat[target.peerID] += 20
			m.aiState = protocol.MobAIAlert
			m.alertTicks = w.secToTicks(0.45)
			m.yaw = float32(math.Atan2(float64(target.x-m.x), float64(target.z-m.z)))
			w.alertNearbyWildPack(m, target)
			return
		}
		if len(m.patrolPts) > 0 {
			wp := m.patrolPts[m.patrolIdx%len(m.patrolPts)]
			dx := wp.X - m.x
			dz := wp.Z - m.z
			dist := float32(math.Hypot(float64(dx), float64(dz)))
			if dist <= 0.35 {
				m.patrolWait += dt
				if m.patrolWait >= wp.WaitSec {
					m.patrolWait = 0
					m.patrolIdx = (m.patrolIdx + 1) % len(m.patrolPts)
				}
			} else {
				spd := m.patrolSpeed()
				step := spd * dt
				if step > dist {
					step = dist
				}
				nx := m.x + (dx/dist)*step
				nz := m.z + (dz/dist)*step
				if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) {
					m.x, m.z = nx, nz
					m.y = world.GroundHeight(w.terrain, m.x, m.z)
					wantYaw := float32(math.Atan2(float64(dx), float64(dz)))
					m.yaw = smoothAngleLerp(m.yaw, wantYaw, min(float32(1.0), dt*6.0))
				} else {
					m.patrolIdx = (m.patrolIdx + 1) % len(m.patrolPts)
				}
			}
		}
		return
	}

	// Face combat target smoothly.
	dx := target.x - m.x
	dz := target.z - m.z
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	wantYaw := float32(math.Atan2(float64(dx), float64(dz)))
	m.yaw = smoothAngleLerp(m.yaw, wantYaw, min(float32(1.0), dt*10.0))

	// State: Alert — brief reaction pause before engaging.
	if m.aiState == protocol.MobAIAlert {
		if m.alertTicks > 0 {
			m.alertTicks--
			return
		}
		m.aiState = protocol.MobAIChase
	}

	// World Elites / Bosses trigger Enrage below 35% HP!
	if m.camp.Kind == 4 && !m.enraged && m.sheet.Value("health") <= m.camp.MaxHP*0.35 {
		m.enraged = true
		if m.aiState != protocol.MobAICast {
			m.aiState = protocol.MobAIEnrage
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:  protocol.EventPhaseChange,
			ToX:   m.x,
			ToZ:   m.z,
			Label: m.camp.Name + " 狂暴!",
		})
	}

	// State: Cast — winding up interruptible archetype special attack.
	if m.aiState == protocol.MobAICast {
		m.castTicks++
		if m.castTicks >= m.castTotal {
			w.resolveWildMobSpecial(m, target, peerIDs)
			m.castKind = mobCastNone
			m.castTicks = 0
			m.castTotal = 0
			if m.enraged {
				m.aiState = protocol.MobAIEnrage
			} else {
				m.aiState = protocol.MobAIChase
			}
		}
		return
	}

	// Archetype-specific Combat & Positioning AI.
	dmgScale := 1.0
	cdScale := 1.0
	if m.enraged {
		dmgScale = 1.30
		cdScale = 0.78
	}
	if m.sheet.HasTag("status.debuff.frostbite") {
		cdScale *= 1.25
	}

	switch m.camp.Kind {
	case 3: // Abyss Mage — Ranged Caster + Kiting AI!
		const kiteMin = float32(4.8)
		const castMax = float32(10.5)
		spd := m.chaseSpeed()
		if dist < kiteMin && dist > 0.1 {
			// Kite away from melee rush while staying outside Sanctuary Town.
			nx := m.x - (dx/dist)*spd*dt
			nz := m.z - (dz/dist)*spd*dt
			if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) &&
				math.Hypot(float64(nx-m.camp.X), float64(nz-m.camp.Z)) < m.leashRange()-1.0 {
				m.x, m.z = nx, nz
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
			}
		} else if dist > castMax {
			nx := m.x + (dx/dist)*spd*dt
			nz := m.z + (dz/dist)*spd*dt
			if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) {
				m.x, m.z = nx, nz
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
			}
		}
		if dist <= castMax+1.2 {
			if m.specialCD == 0 {
				m.aiState = protocol.MobAICast
				m.castKind = mobCastArcaneNova
				m.castTicks = 0
				m.castTotal = w.secToTicks(1.35 * cdScale)
				m.specialCD = w.secToTicks(6.5 * cdScale)
			} else if m.attackCD == 0 {
				m.aiState = protocol.MobAICast
				m.castKind = mobCastElemBolt
				m.castTicks = 0
				m.castTotal = w.secToTicks(0.90 * cdScale)
				m.attackCD = w.secToTicks(2.2 * cdScale)
			}
		}

	default: // Melee / Bruiser / World Boss archetypes (Kind 1, 2, 4)
		// Check archetype special casts first.
		if m.specialCD == 0 {
			switch m.camp.Kind {
			case 1: // Slime Elemental Leap Slam
				if dist <= 5.5 {
					m.aiState = protocol.MobAICast
					m.castKind = mobCastSlimeLeap
					m.castTicks = 0
					m.castTotal = w.secToTicks(1.0 * cdScale)
					m.specialCD = w.secToTicks(6.2 * cdScale)
					return
				}
			case 2: // Ruin Stalker Heavy Shield Cleave (Sunder Armor)
				if dist <= 3.8 {
					m.aiState = protocol.MobAICast
					m.castKind = mobCastHeavyCleave
					m.castTicks = 0
					m.castTotal = w.secToTicks(1.15 * cdScale)
					m.specialCD = w.secToTicks(6.8 * cdScale)
					return
				}
			case 4: // World Elite / World Boss: Seismic Slam (close) or Elemental Barrage (mid-range)
				if dist <= 5.2 {
					m.aiState = protocol.MobAICast
					m.castKind = mobCastSeismicSlam
					m.castTicks = 0
					m.castTotal = w.secToTicks(1.30 * cdScale)
					m.specialCD = w.secToTicks(6.0 * cdScale)
					return
				} else if dist <= 13.0 {
					m.aiState = protocol.MobAICast
					m.castKind = mobCastElemBarrage
					m.castTicks = 0
					m.castTotal = w.secToTicks(1.10 * cdScale)
					m.specialCD = w.secToTicks(5.8 * cdScale)
					return
				}
			}
		}

		// Standard melee chase and strike.
		if dist > wildMobMeleeRange {
			spd := m.chaseSpeed()
			nx := m.x + (dx/dist)*spd*dt
			nz := m.z + (dz/dist)*spd*dt
			if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) {
				m.x, m.z = nx, nz
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
			}
		} else if m.attackCD == 0 {
			m.attackCD = w.secToTicks(1.8 * cdScale)
			w.damagePlayerFrom(target, m.camp.Damage*dmgScale, m.x, m.z, m.camp.Name)
		}
	}
}

func (w *World) resolveWildMobSpecial(m *wildMobState, target *playerState, peerIDs []netplay.PeerID) {
	if target == nil {
		return
	}
	dmgScale := 1.0
	if m.enraged {
		dmgScale = 1.30
	}
	switch m.castKind {
	case mobCastSlimeLeap:
		// Hop toward target and splash AoE damage within 3.6m.
		dx := target.x - m.x
		dz := target.z - m.z
		dist := float32(math.Hypot(float64(dx), float64(dz)))
		if dist > 1.0 {
			leap := min(dist-0.8, float32(3.2))
			nx := m.x + (dx/dist)*leap
			nz := m.z + (dz/dist)*leap
			if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) {
				m.x, m.z = nx, nz
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
			}
		}
		for _, id := range peerIDs {
			p := w.players[id]
			if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x-m.x), float64(p.z-m.z)) <= 3.6 {
				w.damagePlayerFrom(p, m.camp.Damage*1.45*dmgScale, m.x, m.z, "元素猛扑")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "元素猛扑"})

	case mobCastHeavyCleave:
		if math.Hypot(float64(target.x-m.x), float64(target.z-m.z)) <= 4.4 {
			w.damagePlayerFrom(target, m.camp.Damage*1.65*dmgScale, m.x, m.z, "重盾顺劈")
			w.applyNamedBuff(target, "mob:sunder", "sunder-armor")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "重盾顺劈"})

	case mobCastElemBolt:
		if math.Hypot(float64(target.x-m.x), float64(target.z-m.z)) <= 13.5 {
			w.damagePlayerFrom(target, m.camp.Damage*1.15*dmgScale, m.x, m.z, "深渊元素箭")
		}

	case mobCastArcaneNova:
		for _, id := range peerIDs {
			p := w.players[id]
			if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x-target.x), float64(p.z-target.z)) <= 4.2 {
				w.damagePlayerFrom(p, m.camp.Damage*1.55*dmgScale, m.x, m.z, "奥术星环")
				if m.camp.Element == protocol.ElementCryo {
					w.applyNamedBuff(p, "mob:frost", "frostbite")
				} else {
					w.applyNamedBuff(p, "mob:burn", "solar-burn")
				}
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: target.x, ToZ: target.z, Label: "奥术星环"})

	case mobCastSeismicSlam:
		for _, id := range peerIDs {
			p := w.players[id]
			if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x-m.x), float64(p.z-m.z)) <= 5.8 {
				w.damagePlayerFrom(p, m.camp.Damage*1.85*dmgScale, m.x, m.z, "震地重击")
				w.applyNamedBuff(p, "mob:sunder", "sunder-armor")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "震地重击"})

	case mobCastElemBarrage:
		if math.Hypot(float64(target.x-m.x), float64(target.z-m.z)) <= 16.0 {
			w.damagePlayerFrom(target, m.camp.Damage*1.55*dmgScale, m.x, m.z, "首领元素齐射")
			if m.camp.Element == protocol.ElementCryo {
				w.applyNamedBuff(target, "mob:frost", "frostbite")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: target.x, ToZ: target.z, Label: "首领元素齐射"})
	}
}
