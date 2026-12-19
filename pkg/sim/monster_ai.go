package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	mobCastNone        uint8 = 0
	mobCastSlimeLeap   uint8 = 1
	mobCastHeavyCleave uint8 = 2
	mobCastElemBolt    uint8 = 3
	mobCastArcaneNova  uint8 = 4
	mobCastSeismicSlam uint8 = 5
	mobCastElemBarrage uint8 = 6
	mobCastFrostBreath uint8 = 7
	mobCastBlizzard    uint8 = 8
	mobCastMagmaBurst  uint8 = 9
	mobCastVenomSting  uint8 = 10
	mobCastPounce      uint8 = 11
	mobCastTidalPulse  uint8 = 12

	mobCallForHelpRadius = 9.0
)

// wildAbilities maps each camp ID to the signature ability of its enemy type (world.EnemyTypes). World Bosses have no enemy type and keep the elite kit of their Kind.
var wildAbilities = func() map[string]string {
	out := make(map[string]string, len(world.MonsterCamps))
	for _, c := range world.MonsterCamps {
		if t, ok := world.EnemyTypeOfCamp(c); ok {
			out[c.ID] = t.Ability
		}
	}
	return out
}()

// ability returns m's signature special attack: its enemy type's, or for a camp without one the classic kit of its Kind.
func (m *wildMobState) ability() string {
	if a, ok := wildAbilities[m.camp.ID]; ok {
		return a
	}
	switch m.camp.Kind {
	case 1:
		return world.AbilitySlimeLeap
	case 2:
		return world.AbilityShieldCleave
	case 3:
		return world.AbilityArcaneNova
	}
	return world.AbilitySeismicSlam
}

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
	if m.contrib != nil && dmg > 0 {
		m.contrib[attacker.peerID] += dmg
	}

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
	// An evading World Boss heals back to full, so the fight starts over for everyone.
	m.resetWorldBossContribution()
}

// Wild monster special-attack telegraph rules: every windup lasts at least wildMinWindupSec after enrage and frostbite scaling, and its area or target is locked when the windup starts, so the snapshot telegraph (ExtTagTelegraphs) shows exactly where the hit lands. heavyCleaveRadius and elemBoltRange are how far from the monster its locked target may be and still be hit.
const (
	wildMinWindupSec   = 1.0
	slimeLeapRadius    = 3.6
	heavyCleaveRadius  = 4.4
	elemBoltRange      = 13.5
	arcaneNovaRadius   = 4.2
	seismicSlamRadius  = 5.8
	elemBarrageRadius  = 3.2
	elemBarrageMaxDist = 16.0
	// frostBreathReach is how far in front of the monster the frost breath cone (telegraphed as a circle) is centered.
	frostBreathReach  = 2.6
	frostBreathRadius = 2.8
	blizzardRadius    = 4.8
	venomStingRadius  = 4.0
	pounceMinDist     = 4.0
	pounceMaxDist     = 12.0
	pounceRadius      = 2.2
	tidalPulseRadius  = 5.0
)

// beginWildMobCast starts special cast kind against target with windupSec (at least wildMinWindupSec) and locks its telegraph. A silenced monster (enemyCastBlocked) starts nothing; its caller still spends the cooldown, so the silence costs it that cast.
func (w *World) beginWildMobCast(m *wildMobState, kind uint8, windupSec float64, target *playerState) {
	if w.enemyCastBlocked(m.sheet) {
		return
	}
	m.aiState = protocol.MobAICast
	m.castKind = kind
	m.castTicks = 0
	m.castTotal = max(w.secToTicks(windupSec), w.secToTicks(wildMinWindupSec))
	m.castTargetPeer = 0
	m.castShape = protocol.TelegraphAvoid
	switch kind {
	case mobCastSlimeLeap, mobCastMagmaBurst:
		// The landing spot is chosen now: up to 3.2 m toward the target, never inside the town safe zone.
		m.castX, m.castZ = m.x, m.z
		dx, dz := target.x-m.x, target.z-m.z
		if dist := float32(math.Hypot(float64(dx), float64(dz))); dist > 1.0 {
			leap := min(dist-0.8, float32(3.2))
			nx, nz := m.x+(dx/dist)*leap, m.z+(dz/dist)*leap
			if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) {
				m.castX, m.castZ = nx, nz
			}
		}
		m.castRadius = slimeLeapRadius
	case mobCastHeavyCleave:
		// Locked onto the target alone (no splash), who is hit if still within heavyCleaveRadius of the monster when it lands.
		m.castX, m.castZ, m.castRadius = m.x, m.z, 0
		m.castTargetPeer = target.peerID
		m.castShape = protocol.TelegraphTankBuster
	case mobCastElemBolt:
		m.castX, m.castZ, m.castRadius = m.x, m.z, 0
		m.castTargetPeer = target.peerID
		m.castShape = protocol.TelegraphTargeted
	case mobCastArcaneNova:
		m.castX, m.castZ, m.castRadius = target.x, target.z, arcaneNovaRadius
	case mobCastSeismicSlam:
		m.castX, m.castZ, m.castRadius = m.x, m.z, seismicSlamRadius
	case mobCastElemBarrage:
		m.castX, m.castZ, m.castRadius = target.x, target.z, elemBarrageRadius
	case mobCastFrostBreath:
		// The breath fills the space in front of the monster, toward where the target stood when it inhaled.
		m.castX, m.castZ = m.x, m.z
		if dx, dz := target.x-m.x, target.z-m.z; dx != 0 || dz != 0 {
			d := float32(math.Hypot(float64(dx), float64(dz)))
			m.castX, m.castZ = m.x+dx/d*frostBreathReach, m.z+dz/d*frostBreathReach
		}
		m.castRadius = frostBreathRadius
	case mobCastBlizzard:
		m.castX, m.castZ, m.castRadius = target.x, target.z, blizzardRadius
	case mobCastVenomSting:
		m.castX, m.castZ, m.castRadius = m.x, m.z, 0
		m.castTargetPeer = target.peerID
		m.castShape = protocol.TelegraphTargeted
	case mobCastPounce:
		// The monster lands where the target stood when it crouched; the target dodges by leaving that circle. The town safe zone is never entered.
		m.castX, m.castZ, m.castRadius = target.x, target.z, pounceRadius
		if math.Hypot(float64(target.x), float64(target.z)) < float64(world.TownSafeRadius) {
			m.castX, m.castZ = m.x, m.z
		}
	case mobCastTidalPulse:
		m.castX, m.castZ, m.castRadius = m.x, m.z, tidalPulseRadius
	}
}

// wildCastTelegraph returns the telegraph of m's active special cast.
func (w *World) wildCastTelegraph(m *wildMobState) (protocol.Telegraph, bool) {
	if m.aiState != protocol.MobAICast || m.castKind == mobCastNone || m.castTotal <= 0 || m.respawnTicks > 0 {
		return protocol.Telegraph{}, false
	}
	return protocol.Telegraph{
		EntityID:   m.entityID,
		TargetPeer: uint32(m.castTargetPeer),
		Shape:      m.castShape,
		X:          m.castX,
		Z:          m.castZ,
		Radius:     m.castRadius,
		ImpactTick: protocol.TelegraphImpactTick(w.tick + uint64(m.castTotal-m.castTicks)),
		TotalSec:   float32(m.castTotal) / float32(max(1, w.tickRate)),
	}, true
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

	if m.aiState != protocol.MobAIEvade {
		// Crowd control (combat_rules.yaml): stunned mobs skip their turn, rooted ones cannot move.
		stop, restore := w.enemyCC(m.sheet, &m.x, &m.z)
		if stop {
			return
		}
		if restore != nil {
			defer restore()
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
			m.castKind = mobCastNone
			m.castTicks = 0
			m.castTotal = 0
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

	// State: Cast — winding up interruptible archetype special attack. A silence landing mid-windup cancels the cast.
	if m.aiState == protocol.MobAICast && w.enemyCastBlocked(m.sheet) {
		m.castKind = mobCastNone
		m.castTicks = 0
		m.castTotal = 0
		if m.enraged {
			m.aiState = protocol.MobAIEnrage
		} else {
			m.aiState = protocol.MobAIChase
		}
	}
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
				switch m.ability() {
				case world.AbilityBlizzard:
					w.beginWildMobCast(m, mobCastBlizzard, 1.8*cdScale, target)
					m.specialCD = w.secToTicks(8.0 * cdScale)
				case world.AbilityTidalPulse:
					// The pulse rings the caster itself: it fires when its target closed in, and otherwise keeps bolting.
					if dist > tidalPulseRadius {
						w.beginWildMobCast(m, mobCastElemBolt, 0.90*cdScale, target)
						m.specialCD = w.secToTicks(2.2 * cdScale)
						break
					}
					w.beginWildMobCast(m, mobCastTidalPulse, 1.2*cdScale, target)
					m.specialCD = w.secToTicks(7.0 * cdScale)
				default:
					w.beginWildMobCast(m, mobCastArcaneNova, 1.35*cdScale, target)
					m.specialCD = w.secToTicks(6.5 * cdScale)
				}
			} else if m.attackCD == 0 {
				w.beginWildMobCast(m, mobCastElemBolt, 0.90*cdScale, target)
				m.attackCD = w.secToTicks(2.2 * cdScale)
			}
		}

	default: // Melee / Bruiser / World Boss archetypes (Kind 1, 2, 4)
		// Check archetype special casts first.
		if m.specialCD == 0 {
			switch m.ability() {
			case world.AbilitySlimeLeap, world.AbilityMagmaBurst: // Elemental leap slam; the magma slime's landing burns
				if dist <= 5.5 {
					kind := mobCastSlimeLeap
					if m.ability() == world.AbilityMagmaBurst {
						kind = mobCastMagmaBurst
					}
					w.beginWildMobCast(m, kind, 1.0*cdScale, target)
					m.specialCD = w.secToTicks(6.2 * cdScale)
					return
				}
			case world.AbilityShieldCleave: // Heavy shield cleave (sunder armor)
				if dist <= 3.8 {
					w.beginWildMobCast(m, mobCastHeavyCleave, 1.15*cdScale, target)
					m.specialCD = w.secToTicks(6.8 * cdScale)
					return
				}
			case world.AbilityFrostBreath:
				if dist <= frostBreathReach+frostBreathRadius {
					w.beginWildMobCast(m, mobCastFrostBreath, 1.2*cdScale, target)
					m.specialCD = w.secToTicks(7.0 * cdScale)
					return
				}
			case world.AbilityVenomSting:
				if dist <= venomStingRadius-0.4 {
					w.beginWildMobCast(m, mobCastVenomSting, 1.1*cdScale, target)
					m.specialCD = w.secToTicks(7.5 * cdScale)
					return
				}
			case world.AbilityPounce:
				if dist >= pounceMinDist && dist <= pounceMaxDist {
					w.beginWildMobCast(m, mobCastPounce, 1.0*cdScale, target)
					m.specialCD = w.secToTicks(6.5 * cdScale)
					return
				}
			case world.AbilitySeismicSlam: // Field elite / World Boss: Seismic Slam (close) or Elemental Barrage (mid-range)
				if dist <= 5.2 {
					w.beginWildMobCast(m, mobCastSeismicSlam, 1.30*cdScale, target)
					m.specialCD = w.secToTicks(6.0 * cdScale)
					return
				} else if dist <= 13.0 {
					w.beginWildMobCast(m, mobCastElemBarrage, 1.10*cdScale, target)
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
			w.wildHighLevelHit(m, target, m.camp.Damage*dmgScale, m.camp.Name)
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
	case mobCastSlimeLeap, mobCastMagmaBurst:
		// Land on the spot locked at cast start and splash everyone inside its telegraph; the magma slime's landing also burns.
		if m.castX != m.x || m.castZ != m.z {
			m.x, m.z = m.castX, m.castZ
			m.y = world.GroundHeight(w.terrain, m.x, m.z)
		}
		label := "元素猛扑"
		if m.castKind == mobCastMagmaBurst {
			label = "熔岩爆裂"
		}
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.45*dmgScale, label)
			if m.castKind == mobCastMagmaBurst {
				w.applyNamedBuff(p, "mob:burn", "solar-burn")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: label})

	case mobCastFrostBreath:
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.5*dmgScale, "霜龙吐息")
			w.applyNamedBuff(p, "mob:frost", "frostbite")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.castX, ToZ: m.castZ, Label: "霜龙吐息"})

	case mobCastBlizzard:
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.4*dmgScale, "冰穹暴雪")
			w.applyNamedBuff(p, "mob:frost", "frostbite")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.castX, ToZ: m.castZ, Label: "冰穹暴雪"})

	case mobCastVenomSting:
		if victim := w.lockedWildCastVictim(m); victim != nil {
			ddx, ddz := victim.x-m.x, victim.z-m.z
			if ddx*ddx+ddz*ddz <= venomStingRadius*venomStingRadius {
				w.wildHighLevelHit(m, victim, m.camp.Damage*1.35*dmgScale, "麻痹毒刺")
				w.applyNamedBuff(victim, "mob:venom", "cc-stun")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "麻痹毒刺"})

	case mobCastPounce:
		if m.castX != m.x || m.castZ != m.z {
			m.x, m.z = m.castX, m.castZ
			m.y = world.GroundHeight(w.terrain, m.x, m.z)
		}
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.6*dmgScale, "苇荡扑杀")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "苇荡扑杀"})

	case mobCastTidalPulse:
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.3*dmgScale, "潮音涌动")
			w.applyNamedBuff(p, "mob:tide", "cc-root")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.castX, ToZ: m.castZ, Label: "潮音涌动"})

	case mobCastHeavyCleave:
		if victim := w.lockedWildCastVictim(m); victim != nil {
			ddx, ddz := victim.x-m.x, victim.z-m.z
			if ddx*ddx+ddz*ddz <= heavyCleaveRadius*heavyCleaveRadius {
				w.wildHighLevelHit(m, victim, m.camp.Damage*1.65*dmgScale, "重盾顺劈")
				w.applyNamedBuff(victim, "mob:sunder", "sunder-armor")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.x, ToZ: m.z, Label: "重盾顺劈"})

	case mobCastElemBolt:
		if victim := w.lockedWildCastVictim(m); victim != nil {
			ddx, ddz := victim.x-m.x, victim.z-m.z
			if ddx*ddx+ddz*ddz <= elemBoltRange*elemBoltRange {
				w.wildHighLevelHit(m, victim, m.camp.Damage*1.15*dmgScale, "深渊元素箭")
			}
		}

	case mobCastArcaneNova:
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.55*dmgScale, "奥术星环")
			if m.camp.Element == protocol.ElementFrost {
				w.applyNamedBuff(p, "mob:frost", "frostbite")
			} else {
				w.applyNamedBuff(p, "mob:burn", "solar-burn")
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.castX, ToZ: m.castZ, Label: "奥术星环"})

	case mobCastSeismicSlam:
		for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
			w.wildHighLevelHit(m, p, m.camp.Damage*1.85*dmgScale, "震地重击")
			w.applyNamedBuff(p, "mob:sunder", "sunder-armor")
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.castX, ToZ: m.castZ, Label: "震地重击"})

	case mobCastElemBarrage:
		// The barrage lands on the ground circle locked under its target when the windup started; stepping out of the telegraph dodges it.
		ddx, ddz := m.castX-m.x, m.castZ-m.z
		if ddx*ddx+ddz*ddz <= elemBarrageMaxDist*elemBarrageMaxDist {
			for _, p := range w.playersInWildCircle(peerIDs, m.castX, m.castZ, m.castRadius) {
				w.wildHighLevelHit(m, p, m.camp.Damage*1.55*dmgScale, "首领元素齐射")
				if m.camp.Element == protocol.ElementFrost {
					w.applyNamedBuff(p, "mob:frost", "frostbite")
				}
			}
		}
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, ToX: m.castX, ToZ: m.castZ, Label: "首领元素齐射"})
	}
}

// playersInWildCircle returns the alive human players among peerIDs inside the circle at (x, z) with radius r.
func (w *World) playersInWildCircle(peerIDs []netplay.PeerID, x, z, r float32) []*playerState {
	var out []*playerState
	for _, id := range peerIDs {
		p := w.players[id]
		if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
			continue
		}
		dx, dz := p.x-x, p.z-z
		if dx*dx+dz*dz <= r*r {
			out = append(out, p)
		}
	}
	return out
}

// lockedWildCastVictim returns the alive player m's targeted special cast was locked onto, or nil.
func (w *World) lockedWildCastVictim(m *wildMobState) *playerState {
	p, ok := w.players[m.castTargetPeer]
	if !ok || p.sheet.Value("health") <= 0 {
		return nil
	}
	return p
}
