package sim

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/loot"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/stats"
)

const (
	wildMobEntityBase   uint32 = 100
	wildMobRespawnSec          = 18.0
	wildEliteRespawnSec        = 90.0  // Kind-4 field elites
	worldBossRespawnSec        = 600.0 // World Bosses (camp IDs prefixed "worldboss-")
	wildKillCreditRange        = 60.0  // tagged players and their party members must be this close to the kill to share credit
	wildMobAggroRange          = 10.5
	wildMobLeashRange          = 18.0
	wildMobMeleeRange          = 2.6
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
	// packFollower marks a camp pack member other than its leader: it pays only its share of the camp's gold and XP (campPackRewards), while shards, loot, season XP and quest kill credit come once per camp, from the leader.
	packFollower bool

	aiState      uint8
	patrolPts    []world.PatrolWaypoint
	patrolIdx    int
	patrolWait   float32
	patrolYaw    float32
	patrolYawIdx int
	alertTicks   int
	castKind     uint8
	castTicks    int
	castTotal    int
	enraged      bool
	threat       map[netplay.PeerID]float64
	fixatePeer   netplay.PeerID
	fixateTicks  int
	aggroPeer    netplay.PeerID // player the monster is attacking; keeps aggro until out-threatened past the OT ratio (pickThreatTarget)
	// targetPeer is the player the AI picked to attack on its last full tick (0 = none); snapshots publish it for the target-of-target frame.
	targetPeer netplay.PeerID
}

func (w *World) initOverworldMobs() {
	w.wildMobs = make([]*wildMobState, 0, len(world.MonsterCamps)*maxCampPack)
	for i, camp := range world.MonsterCamps {
		for j := range campPackSize(camp, i) {
			// Each pack member keeps the camp's identity but has its own home spot, so leashing, patrols and respawns stay around that spot; the camp's rewards are split across the pack.
			home := campPackRewards(campPackHome(camp, i, j), campPackSize(camp, i), j)
			sh, err := newCombatSheet(home.MaxHP, 0, 3.2)
			if err != nil {
				continue
			}
			idx := len(w.wildMobs)
			w.wildMobs = append(w.wildMobs, &wildMobState{
				// findAliveWildMob relies on entityID - wildMobEntityBase being the mob's index in w.wildMobs.
				entityID:     wildMobEntityBase + uint32(idx),
				camp:         home,
				x:            home.X,
				y:            world.GroundHeight(w.terrain, home.X, home.Z),
				z:            home.Z,
				sheet:        sh,
				element:      home.Element,
				fullHP:       true,
				maxHPInt:     int32(math.Round(home.MaxHP)),
				packFollower: j > 0,
				aiState:      protocol.MobAIPatrol,
				patrolPts:    world.MonsterPatrolRoute(home, idx),
				patrolYawIdx: -1,
				threat:       make(map[netplay.PeerID]float64),
			})
		}
	}
}

const (
	// minCampPack and maxCampPack bound how many monsters a regular camp spawns; world elites and world bosses (Kind >= 4) stay alone.
	minCampPack = 2
	maxCampPack = 4
	// campPackSpacing is how far (in meters) pack members stand from the camp center.
	campPackSpacing = 3.2
)

// campPackSize is the deterministic number of monsters camp i spawns.
func campPackSize(camp world.MonsterCampDef, i int) int {
	if camp.Kind >= 4 {
		return 1
	}
	return minCampPack + i%(maxCampPack-minCampPack+1)
}

// campPackRewards returns camp with pack member j's share of the camp rewards, so clearing a pack of n pays what one camp kill paid before packs: gold and XP are split evenly (the leader, j = 0, takes the remainder), and the leader keeps every shard (its kill also rolls the loot and gives the quest credit).
func campPackRewards(camp world.MonsterCampDef, n, j int) world.MonsterCampDef {
	if n <= 1 {
		return camp
	}
	gold, xp := camp.Gold/n, camp.XP/n
	if j == 0 {
		camp.Gold -= gold * (n - 1)
		camp.XP -= xp * (n - 1)
		return camp
	}
	camp.Gold, camp.XP, camp.Shards = gold, xp, 0
	return camp
}

// campPackHome returns camp with X and Z moved to pack member j's home spot: the leader (j = 0) stands at the camp center and the others on a ring around it, kept out of the town safe zone and deep water and inside the continent like patrol points.
func campPackHome(camp world.MonsterCampDef, i, j int) world.MonsterCampDef {
	if j == 0 {
		return camp
	}
	n := campPackSize(camp, i) - 1
	ang := float64(i)*1.37 + float64(j-1)*2*math.Pi/float64(n)
	x := camp.X + float32(math.Cos(ang))*campPackSpacing
	z := camp.Z + float32(math.Sin(ang))*campPackSpacing
	if d := float32(math.Hypot(float64(x), float64(z))); d < world.TownSafeRadius+1.4 {
		return camp
	}
	for _, wb := range world.WaterBodies {
		if float32(math.Hypot(float64(x-wb.X), float64(z-wb.Z))) < wb.Radius-0.8 {
			return camp
		}
	}
	limit := float32(world.OverworldHalfExtent - 6.0)
	camp.X = clampF32(x, -limit, limit)
	camp.Z = clampF32(z, -limit, limit)
	return camp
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

		// Gale updrafts lift players smoothly upward into Wind-Gliding!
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

		// Auto-unlock overworld Teleport Waypoints & Aether Obelisks on approach.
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
			// Auto-collect floating Skyseeds (+10 permanent Max Stamina each).
			// Check squared horizontal distance BEFORE sampling terrain height!
			for ocIdx, oc := range world.Skyseeds {
				dx, dz := p.x-oc.X, p.z-oc.Z
				if dx*dx+dz*dz <= 3.6*3.6 {
					ocY := world.GroundHeight(w.terrain, oc.X, oc.Z) + oc.Y
					if math.Abs(float64(p.y+1.0-ocY)) <= 4.2 {
						if collected, ok := p.profile.CollectSkyseed(ocIdx); ok {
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
			if w.shard.role == RoleHub {
				// Each player's own party goes into its own instance; nobody else in the shard moves.
				w.enterPortal(p, uint8(portalWing))
			} else if w.isRoomLeader(p) {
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
			// Practice sparring bots (pvp.go) pay no monster rewards; their fight ends on the next PvP step.
			if !m.rewardClaimed {
				m.rewardClaimed = true
				if !isPracticeBot(m) {
					w.awardWildMobKill(m)
				}
			}
			// A dead practice bot stays dead until removePracticeBots despawns it with its fight; respawning at full health would make a slow practice match unwinnable.
			if !isPracticeBot(m) {
				m.respawnTicks = w.secToTicks(wildMobRespawnSecFor(m.camp))
			}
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

// isWorldBossCamp reports whether camp is one of the open-world World Bosses.
func isWorldBossCamp(camp world.MonsterCampDef) bool {
	return strings.HasPrefix(camp.ID, "worldboss-")
}

// wildMobRespawnSecFor returns the respawn delay for camp: minutes for World Bosses, longer for field elites, short for regular mobs.
func wildMobRespawnSecFor(camp world.MonsterCampDef) float64 {
	switch {
	case isWorldBossCamp(camp):
		return worldBossRespawnSec
	case camp.Kind == 4:
		return wildEliteRespawnSec
	default:
		return wildMobRespawnSec
	}
}

// partyLinked reports whether humans a and b are in the same party: both active rosters must list the other as a human member. A one-sided entry (a stale roster after a kick) or an AI companion record that happens to share a character's name never links two players.
func partyLinked(a, b *playerState) bool {
	if a == nil || b == nil || a.profile == nil || b.profile == nil {
		return false
	}
	has := func(owner *playerState, name string) bool {
		if !owner.profile.Party.Active {
			return false
		}
		key := progression.CanonicalName(name)
		for _, m := range owner.profile.Party.Members {
			if m.Human && progression.CanonicalName(m.Name) == key {
				return true
			}
		}
		return false
	}
	return has(a, b.name) && has(b, a.name)
}

// wildKillRecipients returns every human who earns credit for killing m: each player who tagged it (damaged or taunted it, tracked in its threat table, plus the final hitter) and their party members, as long as they are in the room and within wildKillCreditRange of the kill. Sorted by PeerID for deterministic rewards.
func (w *World) wildKillRecipients(m *wildMobState) []*playerState {
	inRange := func(p *playerState) bool {
		dx, dz := float64(p.x-m.x), float64(p.z-m.z)
		return dx*dx+dz*dz <= wildKillCreditRange*wildKillCreditRange
	}
	eligible := func(p *playerState) bool {
		return p != nil && !p.isBot && p.profile != nil && inRange(p)
	}
	chosen := make(map[netplay.PeerID]bool, len(m.threat)+1)
	var taggers []*playerState
	addTagger := func(id netplay.PeerID) {
		if p := w.players[id]; !chosen[id] && eligible(p) {
			chosen[id] = true
			taggers = append(taggers, p)
		}
	}
	for id := range m.threat {
		addTagger(id)
	}
	addTagger(m.lastAttacker)
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if chosen[id] || !eligible(p) {
			continue
		}
		for _, t := range taggers {
			if partyLinked(t, p) {
				chosen[id] = true
				break
			}
		}
	}
	out := make([]*playerState, 0, len(chosen))
	for _, id := range w.sortedPeerIDs() {
		if chosen[id] {
			out = append(out, w.players[id])
		}
	}
	return out
}

// awardWildMobKill grants kill credit, XP, gold, and personal loot to every player in wildKillRecipients.
func (w *World) awardWildMobKill(m *wildMobState) {
	for _, p := range w.wildKillRecipients(m) {
		var res progression.RewardSummary
		var drops []loot.Drop
		if m.packFollower {
			// A follower pays only its share of the camp's gold and XP; the pack leader's kill gives the shards, loot and quest credit once per camp.
			res = p.profile.OnOverworldKillPackFollower(m.camp.Gold, m.camp.XP)
		} else {
			res = p.profile.OnOverworldKillCamp(m.camp.ID, m.camp.Kind, m.camp.Gold, m.camp.XP, m.camp.Shards)
			// Roll real overworld monster item drops and spawn glowing 3D ground loot drops.
			drops = p.profile.RollOverworldDrops(m.camp.Kind)
		}
		w.onOverworldKillNearWorldEvent(p, m.x, m.z)
		w.onRealmWildMobKill(p, m.camp.Kind, m.x, m.z)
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
