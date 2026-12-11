package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

const (
	mobCastNone        uint8 = 0
	mobCastSlimeLeap   uint8 = 1
	mobCastHeavyCleave uint8 = 2
	mobCastElemBolt    uint8 = 3
	mobCastArcaneNova  uint8 = 4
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
	m.fullHP = false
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
		adx, adz := ally.x-origin.x, ally.z-origin.z
		if adx*adx+adz*adz <= mobCallForHelpRadius*mobCallForHelpRadius {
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
	// Fast path: when no human players are outside town safe radius and mob has no
	// active combat threat or taunt fixate, skip all scans in O(1).
	if len(w.aggroableHumans) == 0 && len(m.threat) == 0 && m.fixateTicks == 0 {
		return nil
	}
	safeR2 := float32(world.TownSafeRadius * world.TownSafeRadius)
	validPlayer := func(p *playerState) bool {
		if p == nil || p.isBot || p.x*p.x+p.z*p.z < safeR2 {
			return false
		}
		return p.sheet.Value("health") > 0
	}

	// 1. Respect active Tank taunt fixate.
	if m.fixateTicks > 0 && m.fixatePeer != 0 {
		if p, ok := w.players[m.fixatePeer]; ok && validPlayer(p) {
			m.aggroPeer = p.peerID
			return p
		}
	}

	// 2. Highest threat player in combat table (within generous pursuit range), with the 110% melee / 130% ranged pull threshold against the current target.
	if len(m.threat) > 0 {
		leashPlus := float32(m.leashRange() + 4.0)
		leashPlusSq := leashPlus * leashPlus
		inReach := func(p *playerState) bool {
			if !validPlayer(p) {
				return false
			}
			dx, dz := p.x-m.camp.X, p.z-m.camp.Z
			return dx*dx+dz*dz <= leashPlusSq
		}
		if bestThreat := w.pickThreatTarget(m.threat, m.aggroPeer, m.x, m.z, inReach); bestThreat != nil {
			m.aggroPeer = bestThreat.peerID
			return bestThreat
		}
	}

	// 3. Proximity aggro scan over pre-filtered alive outside-town human players.
	var nearest *playerState
	ar := float32(m.aggroRange())
	bestDistSq := ar * ar
	for _, p := range w.aggroableHumans {
		dx, dz := p.x-m.x, p.z-m.z
		dSq := dx*dx + dz*dz
		if dSq < bestDistSq {
			bestDistSq = dSq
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
	m.aggroPeer = 0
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

	hdx, hdz := m.x-m.camp.X, m.z-m.camp.Z
	homeDistSq := hdx*hdx + hdz*hdz

	// Distant-mob AI LOD: patrolling mobs > 85m from all human players advance at 5Hz
	// instead of 30Hz, avoiding unnecessary terrain heightmap samples & trig math.
	if m.aiState == protocol.MobAIPatrol && len(m.threat) == 0 {
		nearHuman := false
		for _, p := range w.humanPlayers {
			dx, dz := p.x-m.x, p.z-m.z
			if dx*dx+dz*dz <= 85*85 {
				nearHuman = true
				break
			}
		}
		if !nearHuman {
			if (w.tick+uint64(m.entityID))%6 != 0 {
				return
			}
			dt *= 6
		}
	}

	// State: Evade — sprint home invulnerable, heal rapidly, then resume Patrol.
	if m.aiState == protocol.MobAIEvade {
		if homeDistSq <= 0.75*0.75 {
			m.x = m.camp.X
			m.z = m.camp.Z
			m.y = world.GroundHeight(w.terrain, m.x, m.z)
			_ = m.sheet.SetBase("health", m.camp.MaxHP)
			m.fullHP = true
			m.aiState = protocol.MobAIPatrol
			m.patrolWait = 0
			m.patrolYawIdx = -1
			return
		}
		dx := m.camp.X - m.x
		dz := m.camp.Z - m.z
		d := float32(math.Sqrt(float64(homeDistSq)))
		m.x += (dx / d) * 5.8 * dt
		m.z += (dz / d) * 5.8 * dt
		m.y = world.GroundHeight(w.terrain, m.x, m.z)
		m.yaw = smoothAngleLerp(m.yaw, float32(math.Atan2(float64(dx), float64(dz))), min(float32(1.0), dt*9.0))
		_ = m.sheet.SetBase("health", math.Min(m.camp.MaxHP, m.sheet.Value("health")+m.camp.MaxHP*0.35*float64(dt)))
		return
	}

	target := w.pickWildMobTarget(m, peerIDs)
	m.targetPeer = 0
	if target != nil {
		m.targetPeer = target.peerID
	}

	// Check leash break or lost target.
	leash := float32(m.leashRange())
	if homeDistSq > leash*leash || (target == nil && m.aiState != protocol.MobAIPatrol) {
		if homeDistSq > 1.2*1.2 || m.sheet.Value("health") < m.camp.MaxHP {
			w.beginWildMobEvade(m)
		} else {
			m.aiState = protocol.MobAIPatrol
			m.patrolYawIdx = -1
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
			distSq := dx*dx + dz*dz
			if distSq <= 0.35*0.35 {
				m.patrolWait += dt
				if m.patrolWait >= wp.WaitSec {
					m.patrolWait = 0
					m.patrolIdx = (m.patrolIdx + 1) % len(m.patrolPts)
				}
			} else {
				dist := float32(math.Sqrt(float64(distSq)))
				spd := m.patrolSpeed()
				step := spd * dt
				if step > dist {
					step = dist
				}
				nx := m.x + (dx/dist)*step
				nz := m.z + (dz/dist)*step
				safeR2 := float32(world.TownSafeRadius * world.TownSafeRadius)
				if nx*nx+nz*nz >= safeR2 {
					m.x, m.z = nx, nz
					m.y = world.GroundHeight(w.terrain, m.x, m.z)
					if m.patrolYawIdx != m.patrolIdx {
						m.patrolYaw = float32(math.Atan2(float64(dx), float64(dz)))
						m.patrolYawIdx = m.patrolIdx
					}
					m.yaw = smoothAngleLerp(m.yaw, m.patrolYaw, min(float32(1.0), dt*6.0))
				} else {
					m.patrolIdx = (m.patrolIdx + 1) % len(m.patrolPts)
					m.patrolYawIdx = -1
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
	case 3: // Void Caster — Ranged Caster + Kiting AI!
		const kiteMin = float32(4.8)
		const castMax = float32(10.5)
		spd := m.chaseSpeed()
		if dist < kiteMin && dist > 0.1 {
			// Kite away from melee rush while staying outside Sanctuary Town.
			nx := m.x - (dx/dist)*spd*dt
			nz := m.z - (dz/dist)*spd*dt
			safeR2 := float32(world.TownSafeRadius * world.TownSafeRadius)
			leashIn := float32(m.leashRange() - 1.0)
			kdx, kdz := nx-m.camp.X, nz-m.camp.Z
			if nx*nx+nz*nz >= safeR2 && kdx*kdx+kdz*kdz < leashIn*leashIn {
				m.x, m.z = nx, nz
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
			}
		} else if dist > castMax {
			nx := m.x + (dx/dist)*spd*dt
			nz := m.z + (dz/dist)*spd*dt
			safeR2 := float32(world.TownSafeRadius * world.TownSafeRadius)
			if nx*nx+nz*nz >= safeR2 {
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
			ddx, ddz := p.x-m.x, p.z-m.z
			if ddx*ddx+ddz*ddz <= 3.6*3.6 {
				w.damagePlayerFrom(p, m.camp.Damage*1.45*dmgScale, m.x, m.z, "元素猛扑")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "元素猛扑"})

	case mobCastHeavyCleave:
		ddx, ddz := target.x-m.x, target.z-m.z
		if ddx*ddx+ddz*ddz <= 4.4*4.4 {
			w.damagePlayerFrom(target, m.camp.Damage*1.65*dmgScale, m.x, m.z, "重盾顺劈")
			w.applyNamedBuff(target, "mob:sunder", "sunder-armor")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "重盾顺劈"})

	case mobCastElemBolt:
		ddx, ddz := target.x-m.x, target.z-m.z
		if ddx*ddx+ddz*ddz <= 13.5*13.5 {
			w.damagePlayerFrom(target, m.camp.Damage*1.15*dmgScale, m.x, m.z, "深渊元素箭")
		}

	case mobCastArcaneNova:
		for _, id := range peerIDs {
			p := w.players[id]
			if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
				continue
			}
			ddx, ddz := p.x-target.x, p.z-target.z
			if ddx*ddx+ddz*ddz <= 4.2*4.2 {
				w.damagePlayerFrom(p, m.camp.Damage*1.55*dmgScale, m.x, m.z, "奥术星环")
				if m.camp.Element == protocol.ElementFrost {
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
			ddx, ddz := p.x-m.x, p.z-m.z
			if ddx*ddx+ddz*ddz <= 5.8*5.8 {
				w.damagePlayerFrom(p, m.camp.Damage*1.85*dmgScale, m.x, m.z, "震地重击")
				w.applyNamedBuff(p, "mob:sunder", "sunder-armor")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "震地重击"})

	case mobCastElemBarrage:
		ddx, ddz := target.x-m.x, target.z-m.z
		if ddx*ddx+ddz*ddz <= 16.0*16.0 {
			w.damagePlayerFrom(target, m.camp.Damage*1.55*dmgScale, m.x, m.z, "首领元素齐射")
			if m.camp.Element == protocol.ElementFrost {
				w.applyNamedBuff(target, "mob:frost", "frostbite")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: target.x, ToZ: target.z, Label: "首领元素齐射"})
	}
}
