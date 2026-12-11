package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/stats"
)

const (
	wildMobEntityBase uint32 = 100
	wildMobRespawnSec        = 18.0
	wildMobAggroRange        = 10.5
	wildMobLeashRange        = 18.0
	wildMobMeleeRange        = 2.6
)

type wildMobState struct {
	entityID      uint32
	camp          world.MonsterCampDef
	x, y, z       float32
	yaw           float32
	sheet         *stats.Sheet
	element       uint8
	elementTicks  int
	attackCD      int
	specialCD     int
	respawnTicks  int
	lastAttacker  netplay.PeerID
	rewardClaimed bool
	fullHP        bool
	maxHPInt      int32

	aiState      uint8
	patrolPts    []world.PatrolWaypoint
	patrolIdx    int
	patrolWait   float32
	patrolYaw    float32
	patrolYawIdx int
	alertTicks   int
	castKind    uint8
	castTicks   int
	castTotal   int
	enraged     bool
	threat      map[netplay.PeerID]float64
	fixatePeer  netplay.PeerID
	fixateTicks int
}

func (w *World) initOverworldMobs() {
	w.wildMobs = make([]*wildMobState, 0, len(world.MonsterCamps))
	for i, camp := range world.MonsterCamps {
		sh, err := newCombatSheet(camp.MaxHP, 0, 3.2)
		if err != nil {
			continue
		}
		y := world.GroundHeight(w.terrain, camp.X, camp.Z)
		w.wildMobs = append(w.wildMobs, &wildMobState{
			entityID:  wildMobEntityBase + uint32(i),
			camp:      camp,
			x:         camp.X,
			y:         y,
			z:         camp.Z,
			sheet:    sh,
			element:  camp.Element,
			fullHP:   true,
			maxHPInt: int32(math.Round(camp.MaxHP)),
			aiState:      protocol.MobAIPatrol,
			patrolPts:    world.MonsterPatrolRoute(camp, i),
			patrolYawIdx: -1,
			threat:       make(map[netplay.PeerID]float64),
		})
	}
}

func (w *World) findAliveWildMob(entityID uint32) *wildMobState {
	if w.zone != protocol.ZoneHub {
		return nil
	}
	if entityID >= wildMobEntityBase {
		idx := int(entityID - wildMobEntityBase)
		if idx < len(w.wildMobs) {
			m := w.wildMobs[idx]
			if m.entityID == entityID {
				if m.respawnTicks == 0 && (m.fullHP || m.sheet.Value("health") > 0) {
					return m
				}
				return nil
			}
		}
	}
	for _, m := range w.wildMobs {
		if m.entityID == entityID && m.respawnTicks == 0 && (m.fullHP || m.sheet.Value("health") > 0) {
			return m
		}
	}
	return nil
}

func (w *World) nearestAliveWildMob(x, z float32, maxRange float64) *wildMobState {
	if w.zone != protocol.ZoneHub {
		return nil
	}
	var best *wildMobState
	bestDistSq := float32(maxRange * maxRange)
	for _, m := range w.wildMobs {
		if m.respawnTicks > 0 {
			continue
		}
		dx, dz := m.x-x, m.z-z
		dSq := dx*dx + dz*dz
		if dSq <= bestDistSq && m.sheet.Value("health") > 0 {
			best = m
			bestDistSq = dSq
		}
	}
	return best
}

func (w *World) stepOverworld(peerIDs []netplay.PeerID, dt float32) {
	enteredWing := -1
	for _, p := range w.humanPlayers {
		w.stepPlayer(p, peerIDs, dt)
		w.stepGatherRespawn(p)

		// Anemo Wind Currents lift players smoothly skyward into Wind-Gliding!
		for _, wc := range world.WindCurrents {
			dx, dz := p.x-wc.X, p.z-wc.Z
			if dx*dx+dz*dz <= wc.Radius*wc.Radius {
				ground := world.GroundHeight(w.terrain, p.x, p.z)
				if p.y < ground+wc.LiftHeight && (p.y > ground+0.08 || p.gliding || p.pendingInput.Flags&protocol.InputFlagJump != 0) {
					p.gliding = true
					if p.vy < 9.5 {
						p.vy = 9.5
					}
					p.y += p.vy * dt * 0.45
					if p.y > ground+wc.LiftHeight {
						p.y = ground + wc.LiftHeight
					}
				}
				break
			}
		}

		// Auto-unlock overworld Teleport Waypoints & Statues of The Seven on approach.
		if p.profile != nil {
			for wpIdx, wp := range world.Waypoints {
				dx, dz := p.x-wp.X, p.z-wp.Z
				if dx*dx+dz*dz <= 25.0 {
					if p.profile.UnlockWaypoint(wpIdx) {
						w.applyProfileStats(p, false)
						w.persistProfile(p)
						notice := fmt.Sprintf("Unlocked %s", wp.Name)
						w.markProfileDirty(p.peerID, notice)
						w.emitEvent(protocol.CombatEvent{
							Kind:       protocol.EventLootDrop,
							SourcePeer: uint32(p.peerID),
							ToX:        wp.X,
							ToZ:        wp.Z,
							Label:      notice,
						})
					}
					if wp.IsStatue && !p.sheet.HasTag("status.buff.blessing") {
						if w.applyNamedBuff(p, "statue:"+wp.ID, "sanctuary-blessing") {
							_ = p.sheet.SetBase("health", p.maxHealth)
							_ = p.sheet.SetBase("mana", p.maxMana)
							w.markProfileDirty(p.peerID, "Blessed by Statue: 神像赐福 (+10% 移速, -8% 承伤)")
						}
					}
				}
			}
			// Auto-collect floating Anemoculi (+10 permanent Max Stamina each).
			// Check squared horizontal distance BEFORE sampling terrain height!
			for ocIdx, oc := range world.Oculi {
				dx, dz := p.x-oc.X, p.z-oc.Z
				if dx*dx+dz*dz <= 3.6*3.6 {
					ocY := world.GroundHeight(w.terrain, oc.X, oc.Z) + oc.Y
					if math.Abs(float64(p.y+1.0-ocY)) <= 4.2 {
						if collected, ok := p.profile.CollectOculus(ocIdx); ok {
							p.stamina = p.maxStamina()
							w.applyProfileStats(p, false)
							w.persistProfile(p)
							notice := fmt.Sprintf("Collected %s (+10 Max Stamina)", collected.Name)
							w.markProfileDirty(p.peerID, notice)
							w.emitEvent(protocol.CombatEvent{
								Kind:       protocol.EventLootDrop,
								SourcePeer: uint32(p.peerID),
								ToX:        oc.X,
								ToZ:        oc.Z,
								Label:      notice,
							})
						}
					}
				}
			}
		}

		portalWing := -1
		portalR2 := HubPortalRadius * HubPortalRadius
		if dx, dz := p.x-HubPortalX, p.z-HubPortalZ; dx*dx+dz*dz <= portalR2 {
			portalWing = 0
		} else if dx, dz := p.x-FrostPortalX, p.z-FrostPortalZ; dx*dx+dz*dz <= portalR2 {
			portalWing = 1
		} else if dx, dz := p.x-AstralPortalX, p.z-AstralPortalZ; dx*dx+dz*dz <= portalR2 {
			portalWing = 2
		}
		if portalWing >= 0 {
			if w.isRoomLeader(p) {
				enteredWing = portalWing
			} else if !p.isBot {
				w.notifyPortalNeedsLeader(p)
			}
		}
	}

	// Step living Sanctuary Town NPCs (patrol routes + facing approaching players).
	w.stepTownNPCs(peerIDs, dt)

	// Step roaming wild monsters outside Sanctuary Town safe zone.
	w.stepWildMobs(peerIDs, dt)

	if enteredWing >= 0 {
		w.enterDungeon(uint8(enteredWing))
	}
}

func (w *World) stepWildMobs(peerIDs []netplay.PeerID, dt float32) {
	safeR2 := float32(world.TownSafeRadius * world.TownSafeRadius)
	w.aggroableHumans = w.aggroableHumans[:0]
	for _, p := range w.humanPlayers {
		if p.x*p.x+p.z*p.z < safeR2 {
			continue
		}
		if p.sheet.Value("health") > 0 {
			w.aggroableHumans = append(w.aggroableHumans, p)
		}
	}

	for _, m := range w.wildMobs {
		if m.respawnTicks > 0 {
			m.respawnTicks--
			if m.respawnTicks == 0 {
				_ = m.sheet.SetBase("health", m.camp.MaxHP)
				m.fullHP = true
				m.x = m.camp.X
				m.z = m.camp.Z
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
				m.element = m.camp.Element
				m.elementTicks = 0
				m.lastAttacker = 0
				m.rewardClaimed = false
				m.aiState = protocol.MobAIPatrol
				m.patrolIdx = 0
				m.patrolWait = 0
				m.patrolYawIdx = -1
				m.alertTicks = 0
				m.castKind = mobCastNone
				m.castTicks = 0
				m.castTotal = 0
				m.specialCD = 0
				m.enraged = false
				m.fixatePeer = 0
				m.fixateTicks = 0
				clear(m.threat)
			}
			continue
		}

		idlePatrol := m.aiState == protocol.MobAIPatrol && len(m.threat) == 0 && m.elementTicks == 0
		if !idlePatrol {
			m.sheet.Step()
		}
		if (!idlePatrol || !m.fullHP) && m.sheet.Value("health") <= 0 {
			if !m.rewardClaimed {
				m.rewardClaimed = true
				w.awardWildMobKill(m)
			}
			m.respawnTicks = w.secToTicks(wildMobRespawnSec)
			continue
		}

		if m.elementTicks > 0 {
			m.elementTicks--
			if m.elementTicks == 0 {
				m.element = m.camp.Element
			}
		}
		if m.attackCD > 0 {
			m.attackCD--
		}

		w.stepWildMobAI(m, peerIDs, dt)
	}
}

func (w *World) awardWildMobKill(m *wildMobState) {
	if p, ok := w.players[m.lastAttacker]; ok && !p.isBot && p.profile != nil {
		res := p.profile.OnOverworldKillCamp(m.camp.ID, m.camp.Kind, m.camp.Gold, m.camp.XP, m.camp.Shards)
		w.onOverworldKillNearWorldEvent(p, m.x, m.z)
		w.onRealmWildMobKill(p, m.camp.Kind, m.x, m.z)
		// Roll real overworld monster item drops and spawn glowing 3D ground loot drops.
		drops := p.profile.RollOverworldDrops(m.camp.Kind)
		for i, d := range drops {
			angle := float64(i)*2.1 + float64(w.tick%13)*0.4
			dist := float32(0.55 + float64(i%3)*0.30)
			dx := m.x + float32(math.Cos(angle))*dist
			dz := m.z + float32(math.Sin(angle))*dist
			goldDrop := uint16(0)
			if i == 0 {
				goldDrop = uint16(max(5, m.camp.Gold/2))
			}
			w.SpawnLootDrop(dx, dz, d.Item, uint16(max(1, d.Count)), goldDrop, p.peerID)
		}
		w.applyProfileStats(p, res.LeveledUp)
		w.persistProfile(p)
		notice := fmt.Sprintf("+%dXP +%dG", res.XPGained, m.camp.Gold)
		if len(drops) > 0 {
			notice += fmt.Sprintf(" · 掉落×%d", len(drops))
		}
		if res.LeveledUp {
			notice = fmt.Sprintf("升级 Lv.%d! +%dXP", p.profile.Level, res.XPGained)
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        m.x,
			ToZ:        m.z,
			Value:      int32(res.XPGained),
			Label:      notice,
		})
	}
}
