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
	sheet         *stats.Sheet
	element       uint8
	elementTicks  int
	attackCD      int
	respawnTicks  int
	lastAttacker  netplay.PeerID
	rewardClaimed bool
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
			entityID: wildMobEntityBase + uint32(i),
			camp:     camp,
			x:        camp.X,
			y:        y,
			z:        camp.Z,
			sheet:    sh,
			element:  camp.Element,
		})
	}
}

func (w *World) findAliveWildMob(entityID uint32) *wildMobState {
	if w.zone != protocol.ZoneHub {
		return nil
	}
	for _, m := range w.wildMobs {
		if m.entityID == entityID && m.respawnTicks == 0 && m.sheet.Value("health") > 0 {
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
	bestDist := maxRange
	for _, m := range w.wildMobs {
		if m.respawnTicks > 0 || m.sheet.Value("health") <= 0 {
			continue
		}
		d := math.Hypot(float64(m.x-x), float64(m.z-z))
		if d <= bestDist {
			best = m
			bestDist = d
		}
	}
	return best
}

func (w *World) stepOverworld(peerIDs []netplay.PeerID, dt float32) {
	enteredWing := -1
	for _, id := range peerIDs {
		p := w.players[id]
		if p.isBot {
			continue
		}
		w.stepPlayer(p, peerIDs, dt)

		// Anemo Wind Currents lift players smoothly skyward into Wind-Gliding!
		for _, wc := range world.WindCurrents {
			if math.Hypot(float64(p.x-wc.X), float64(p.z-wc.Z)) <= float64(wc.Radius) {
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
				if math.Hypot(float64(p.x-wp.X), float64(p.z-wp.Z)) <= 5.0 {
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
			for ocIdx, oc := range world.Oculi {
				ocY := world.GroundHeight(w.terrain, oc.X, oc.Z) + oc.Y
				if math.Hypot(float64(p.x-oc.X), float64(p.z-oc.Z)) <= 3.6 && math.Abs(float64(p.y+1.0-ocY)) <= 4.2 {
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

		if math.Hypot(float64(p.x-HubPortalX), float64(p.z-HubPortalZ)) <= float64(HubPortalRadius) {
			enteredWing = 0
		} else if math.Hypot(float64(p.x-FrostPortalX), float64(p.z-FrostPortalZ)) <= float64(HubPortalRadius) {
			enteredWing = 1
		} else if math.Hypot(float64(p.x-AstralPortalX), float64(p.z-AstralPortalZ)) <= float64(HubPortalRadius) {
			enteredWing = 2
		}
	}

	// Step roaming wild monsters outside Sanctuary Town safe zone.
	w.stepWildMobs(peerIDs, dt)

	if enteredWing >= 0 {
		w.enterDungeon(uint8(enteredWing))
	}
}

func (w *World) stepWildMobs(peerIDs []netplay.PeerID, dt float32) {
	for _, m := range w.wildMobs {
		if m.respawnTicks > 0 {
			m.respawnTicks--
			if m.respawnTicks == 0 {
				_ = m.sheet.SetBase("health", m.camp.MaxHP)
				m.x = m.camp.X
				m.z = m.camp.Z
				m.y = world.GroundHeight(w.terrain, m.x, m.z)
				m.element = m.camp.Element
				m.elementTicks = 0
				m.lastAttacker = 0
				m.rewardClaimed = false
			}
			continue
		}

		m.sheet.Step()
		if m.sheet.Value("health") <= 0 {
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

		// Find nearest alive human player outside Sanctuary Town safe radius within aggro range.
		var target *playerState
		bestDist := wildMobAggroRange
		for _, id := range peerIDs {
			p := w.players[id]
			if p.isBot || p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x), float64(p.z)) < float64(world.TownSafeRadius) {
				continue
			}
			d := math.Hypot(float64(p.x-m.x), float64(p.z-m.z))
			if d < bestDist {
				bestDist = d
				target = p
			}
		}

		homeDist := math.Hypot(float64(m.x-m.camp.X), float64(m.z-m.camp.Z))
		if target != nil && homeDist < wildMobLeashRange {
			dx := target.x - m.x
			dz := target.z - m.z
			dist := float32(math.Hypot(float64(dx), float64(dz)))
			if dist > wildMobMeleeRange {
				spd := float32(3.1)
				if m.sheet.HasTag("status.debuff.frostbite") {
					spd *= 0.75
				}
				nx := m.x + (dx/dist)*spd*dt
				nz := m.z + (dz/dist)*spd*dt
				// Never step inside Sanctuary Town safe zone.
				if math.Hypot(float64(nx), float64(nz)) >= float64(world.TownSafeRadius) {
					m.x, m.z = nx, nz
					m.y = world.GroundHeight(w.terrain, m.x, m.z)
				}
			} else if m.attackCD == 0 {
				cdSec := 1.8
				if m.sheet.HasTag("status.debuff.frostbite") {
					cdSec = 2.25
				}
				m.attackCD = w.secToTicks(cdSec)
				w.damagePlayerFrom(target, m.camp.Damage, m.x, m.z, m.camp.Name)
			}
		} else if homeDist > 0.6 {
			// Return smoothly to home camp and regenerate HP.
			dx := m.camp.X - m.x
			dz := m.camp.Z - m.z
			d := float32(homeDist)
			m.x += (dx / d) * 3.5 * dt
			m.z += (dz / d) * 3.5 * dt
			m.y = world.GroundHeight(w.terrain, m.x, m.z)
			_ = m.sheet.SetBase("health", math.Min(m.camp.MaxHP, m.sheet.Value("health")+20*float64(dt)))
		}
	}
}

func (w *World) awardWildMobKill(m *wildMobState) {
	if p, ok := w.players[m.lastAttacker]; ok && !p.isBot && p.profile != nil {
		res := p.profile.OnOverworldKill(m.camp.Gold, m.camp.XP, m.camp.Shards)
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
