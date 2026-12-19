package sim

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
)

// Respawn delays: a cleared camp is back within 30..300 s (world.MonsterCamps level bands rely on cleared camps refilling).
const (
	wildMobEntityBase   uint32 = 100
	wildMobRespawnSec          = 45.0
	wildEliteRespawnSec        = 120.0 // Kind-4 field elites
	worldBossRespawnSec        = 300.0 // World Bosses (camp IDs prefixed "worldboss-")
	wildKillCreditRange        = 60.0  // players who tagged the monster must be this close to the kill for credit; their untagged party members must be within PartyCreditRange
	wildMobAggroRange          = 10.5
	wildMobLeashRange          = 18.0
	wildMobMeleeRange          = 2.6
	// worldBossContributionPct is the share of a World Boss's max health a player must deal or heal during the fight to earn kill credit, personal loot and quest credit.
	worldBossContributionPct = 0.01
)

// Monster level rules. XP for a kill scales with the monster's level minus the killer's (wildXPMultiplier): a monster wildGrayLevelGap or more levels below the player is gray and gives no XP. A monster wildHighLevelGap or more levels above its target has the high-level advantage (wildHighLevelHit): its hits deal wildHighLevelDmgStep more damage per level past wildHighLevelGap-1 (capped at wildHighLevelDmgCap) and can land crushing blows for wildCrushingMult damage, with wildCrushingBasePct chance plus wildCrushingStepPct per level past wildHighLevelGap (capped at wildCrushingCapPct).
const (
	wildGrayLevelGap     = 8
	wildHighLevelGap     = 5
	wildHighLevelDmgStep = 0.08
	wildHighLevelDmgCap  = 1.6
	wildCrushingBasePct  = 10
	wildCrushingStepPct  = 2
	wildCrushingCapPct   = 25
	wildCrushingMult     = 1.5
)

// wildXPTable is the kill XP multiplier indexed by monster level minus player level + 7, for gaps -7..+5; gaps of -8 or lower give 0 and +5 or higher give the last entry.
var wildXPTable = [13]float64{0.2, 0.3, 0.4, 0.55, 0.7, 0.85, 0.95, 1.0, 1.05, 1.10, 1.15, 1.20, 1.25}

// wildXPMultiplier returns the kill XP multiplier for a monster of mobLevel killed by a player of playerLevel.
func wildXPMultiplier(mobLevel, playerLevel int) float64 {
	gap := mobLevel - playerLevel
	if gap <= -wildGrayLevelGap {
		return 0
	}
	return wildXPTable[min(gap, wildHighLevelGap)+7]
}

// scaledWildXP returns a kill's XP after the level-gap multiplier.
func scaledWildXP(xp, mobLevel, playerLevel int) int {
	return int(math.Round(float64(xp) * wildXPMultiplier(mobLevel, playerLevel)))
}

// wildHighLevelDamageMult is the damage multiplier for a monster level gap above its target (1 below wildHighLevelGap).
func wildHighLevelDamageMult(gap int) float64 {
	if gap < wildHighLevelGap {
		return 1
	}
	return math.Min(wildHighLevelDmgCap, 1+wildHighLevelDmgStep*float64(gap-wildHighLevelGap+1))
}

// wildCrushingChancePct is the crushing blow chance for a monster level gap above its target (0 below wildHighLevelGap).
func wildCrushingChancePct(gap int) int {
	if gap < wildHighLevelGap {
		return 0
	}
	return min(wildCrushingCapPct, wildCrushingBasePct+wildCrushingStepPct*(gap-wildHighLevelGap))
}

// wildHighLevelHit deals dmg from monster m to p through damagePlayerFrom, adding the high-level advantage when m is wildHighLevelGap or more levels above p.
func (w *World) wildHighLevelHit(m *wildMobState, p *playerState, dmg float64, label string) {
	gap := 0
	if p.profile != nil {
		gap = int(m.camp.Level) - p.profile.Level
	}
	dmg *= wildHighLevelDamageMult(gap)
	if chance := wildCrushingChancePct(gap); chance > 0 {
		h := w.tick*0x9e3779b97f4a7c15 ^ uint64(m.entityID)*0xbf58476d1ce4e5b9 ^ uint64(p.peerID)*0x94d049bb133111eb
		h ^= h >> 29
		if int(h%100) < chance {
			dmg *= wildCrushingMult
			label += " · 碾压"
		}
	}
	w.damagePlayerFrom(p, dmg, m.x, m.z, label)
}

type wildMobState struct {
	entityID uint32
	// camp is the monster's live definition: base with the level rolled at its last spawn and the health and damage of that level (applyWildMobLevel).
	camp          world.MonsterCampDef
	base          world.MonsterCampDef
	spawnSeq      uint32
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

	// The active special cast's telegraph, locked when the windup starts (beginWildMobCast): a ground circle at castX/castZ with castRadius, or an attack locked onto castTargetPeer.
	castX, castZ   float32
	castRadius     float32
	castTargetPeer netplay.PeerID
	castShape      uint8

	// contrib is each player's damage dealt plus healing done during a World Boss fight; healSeen is the healing meter baseline it reads healing deltas from. Both reset when the boss resets or respawns.
	contrib  map[netplay.PeerID]float64
	healSeen map[netplay.PeerID]int32
}

// applyWildMobLevel rolls m's level in its camp's [Level, MaxLevel] range for spawn number m.spawnSeq and scales its health and damage to that level. The roll is deterministic in the entity ID and spawn count.
func (m *wildMobState) applyWildMobLevel() {
	lvl := m.base.Level
	if span := int(m.base.MaxLevel) - int(m.base.Level); span > 0 {
		h := uint64(m.entityID)*0x9e3779b97f4a7c15 ^ uint64(m.spawnSeq+1)*0xbf58476d1ce4e5b9
		h ^= h >> 31
		h *= 0x94d049bb133111eb
		h ^= h >> 29
		lvl += uint8(h % uint64(span+1))
	}
	hpMult, dmgMult := world.CampLevelScale(m.base, lvl)
	m.camp.Level = lvl
	m.camp.MaxHP = math.Round(m.base.MaxHP * hpMult)
	m.camp.Damage = m.base.Damage * dmgMult
	m.maxHPInt = int32(m.camp.MaxHP)
}

// resetWorldBossContribution forgets every player's contribution to m's fight.
func (m *wildMobState) resetWorldBossContribution() {
	clear(m.contrib)
	clear(m.healSeen)
}

func (w *World) initOverworldMobs() {
	w.wildMobs = make([]*wildMobState, 0, len(world.MonsterCamps)*maxCampPack)
	for i, camp := range world.MonsterCamps {
		for j := range campPackSize(camp, i) {
			// Each pack member keeps the camp's identity but has its own home spot, so leashing, patrols and respawns stay around that spot; the camp's rewards are split across the pack.
			home := campPackRewards(campPackHome(camp, i, j), campPackSize(camp, i), j)
			// The sheet's health cap is the camp's top level health, so every level rolled on respawn fits under it; applyWildMobLevel sets the live maximum.
			topHP, _ := world.CampLevelScale(home, max(home.Level, home.MaxLevel))
			sh, err := newCombatSheet(math.Round(home.MaxHP*topHP), 0, 3.2)
			if err != nil {
				continue
			}
			idx := len(w.wildMobs)
			m := &wildMobState{
				// findAliveWildMob relies on entityID - wildMobEntityBase being the mob's index in w.wildMobs.
				entityID:     wildMobEntityBase + uint32(idx),
				camp:         home,
				base:         home,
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
			}
			m.applyWildMobLevel()
			_ = m.sheet.SetBase("health", m.camp.MaxHP)
			if isWorldBossCamp(home) {
				m.contrib = make(map[netplay.PeerID]float64)
				m.healSeen = make(map[netplay.PeerID]int32)
			}
			w.wildMobs = append(w.wildMobs, m)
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

func (w *World) stepDistrictPortal(p *playerState) bool {
	if p.isBot || p.flying || p.gliding || p.swimming || p.sheet.Value("health") <= 0 {
		return false
	}
	for _, gate := range world.DistrictPortals {
		dx, dz := p.x-gate.X, p.z-gate.Z
		if dx*dx+dz*dz > 1 || p.y > world.GroundHeight(w.terrain, gate.X, gate.Z)+2.6 {
			continue
		}
		dest := world.FastTravelSpots[gate.Destination]
		w.teleportPlayer(p, dest.X, dest.Z, dest.Name)
		return true
	}
	return false
}

func (w *World) stepOverworld(peerIDs []netplay.PeerID, dt float32) {
	enteredWing := -1
	for _, p := range w.humanPlayers {
		w.stepPlayer(p, peerIDs, dt)
		w.stepGatherRespawn(p)
		w.stepTutorialMotion(p)

		// Travel within the overworld is personal, including for non-leaders. Skip interactions at the arrival point until the next tick.
		if w.stepDistrictPortal(p) {
			continue
		}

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
							// The blessing renews whenever it lapses near a statue, so it must not replace a gameplay notice pending on the same tick (a trade request the player would otherwise never see).
							w.markProfileNotice(p.peerID, "Blessed by Statue: 神像赐福 (+10% 移速, -8% 承伤)")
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
	w.stepHubZoneTracking()
	w.stepExploration()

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
				m.spawnSeq++
				m.applyWildMobLevel()
				m.resetWorldBossContribution()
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

		if m.contrib != nil && len(m.threat) > 0 {
			w.trackWorldBossHealing(m)
		}
		w.stepWildMobAI(m, peerIDs, dt)
	}
}

// trackWorldBossHealing credits the healing each player within wildKillCreditRange of World Boss m did since the last tick to their fight contribution. Healing is read from the healing meter (healingDone); the first tick a player is seen only records the baseline, and a meter reset re-baselines.
func (w *World) trackWorldBossHealing(m *wildMobState) {
	for _, p := range w.humanPlayers {
		if p.profile == nil {
			continue
		}
		dx, dz := float64(p.x-m.x), float64(p.z-m.z)
		if dx*dx+dz*dz > wildKillCreditRange*wildKillCreditRange {
			continue
		}
		seen, ok := m.healSeen[p.peerID]
		m.healSeen[p.peerID] = p.healingDone
		if ok && p.healingDone > seen {
			m.contrib[p.peerID] += float64(p.healingDone - seen)
		}
	}
}

// worldBossCreditThreshold is the contribution a player needs on World Boss m to earn credit.
func worldBossCreditThreshold(m *wildMobState) float64 {
	return m.camp.MaxHP * worldBossContributionPct
}

// worldBossRecipients returns the players credited with killing World Boss m: everyone still in the room whose damage plus healing reached worldBossCreditThreshold and who is not flagged away from keyboard (StepAFK). Party members who did not contribute get nothing. Sorted by PeerID.
func (w *World) worldBossRecipients(m *wildMobState) []*playerState {
	need := worldBossCreditThreshold(m)
	var out []*playerState
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil || m.contrib[id] < need || p.ac.afk {
			continue
		}
		out = append(out, p)
	}
	return out
}

// appendTelegraphExt lists every active telegraph in the room in the snapshot's ExtTagTelegraphs field: wild monster special casts in the hub; the dungeon boss's damaging cast and every ticking explosive orb in an instance. Each entry carries its shape, position, radius and the time left to impact.
func (w *World) appendTelegraphExt(dst *protocol.Snapshot) {
	tgs := w.collectTelegraphs(nil)
	if len(tgs) == 0 {
		return
	}
	dst.Ext = protocol.ExtSet(dst.Ext, protocol.ExtTagTelegraphs, protocol.AppendTelegraphs(nil, tgs))
}

// collectTelegraphs appends the room's active telegraphs to dst, at most protocol.MaxTelegraphs.
func (w *World) collectTelegraphs(dst []protocol.Telegraph) []protocol.Telegraph {
	invTick := 1 / float32(max(1, w.tickRate))
	add := func(t protocol.Telegraph) {
		if len(dst) < protocol.MaxTelegraphs {
			dst = append(dst, t)
		}
	}
	if w.zone == protocol.ZoneHub {
		for _, m := range w.wildMobs {
			if t, ok := w.wildCastTelegraph(m); ok {
				add(t)
			}
		}
		return dst
	}
	if m := w.boss.castMech; m != nil && w.boss.castTotal > 0 && w.boss.castKind != bossCastNone && w.boss.castKind != bossCastSummon {
		t := protocol.Telegraph{
			EntityID:   BossEntityID,
			X:          w.boss.telegraphX,
			Z:          w.boss.telegraphZ,
			Radius:     float32(m.Radius),
			ImpactTick: protocol.TelegraphImpactTick(w.tick + uint64(w.boss.castTotal-w.boss.castTicks)),
			TotalSec:   float32(w.boss.castTotal) * invTick,
		}
		switch w.boss.castKind {
		case bossCastSolarNova:
			t.Shape = protocol.TelegraphAvoid
		case bossCastStack:
			t.Shape = protocol.TelegraphStack
			t.TargetPeer = uint32(w.boss.castTargetPeer)
		case bossCastTankBuster:
			t.Shape = protocol.TelegraphTankBuster
			t.TargetPeer = uint32(w.boss.castTargetPeer)
		case bossCastShockwave:
			t.Shape = protocol.TelegraphShockwave
			t.InnerRadius = float32(m.InnerRadius)
		case bossCastVoidBolt:
			t.Shape = protocol.TelegraphTargeted
			t.TargetPeer = uint32(w.boss.castTargetPeer)
			t.Radius = 0
		}
		if t.TargetPeer != 0 {
			// Locked telegraphs follow their target on the client; X, Z is the casting boss, who stands still while casting.
			t.X, t.Z = w.boss.x, w.boss.z
		}
		add(t)
	}
	for _, a := range w.adds {
		if a.explosiveTicks <= 0 || a.sheet.Value("health") <= 0 {
			continue
		}
		// An orb that is not killed in time hits the whole party, so its telegraph covers the arena.
		add(protocol.Telegraph{
			EntityID:   a.entityID,
			Shape:      protocol.TelegraphAvoid,
			X:          a.x,
			Z:          a.z,
			Radius:     w.arenaRadius * 2,
			ImpactTick: protocol.TelegraphImpactTick(w.tick + uint64(a.explosiveTicks)),
		})
	}
	return dst
}

// isWorldBossCamp reports whether camp is one of the open-world World Bosses.
func isWorldBossCamp(camp world.MonsterCampDef) bool {
	return world.IsWorldBossCamp(camp)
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

// wildKillRecipients returns every human who earns credit for killing m: each player who tagged it (damaged or taunted it, tracked in its threat table, plus the final hitter) within wildKillCreditRange of the kill, and the party members of those taggers who did not tag it themselves within PartyCreditRange of the kill. Everyone must be in the room. Sorted by PeerID for deterministic rewards.
func (w *World) wildKillRecipients(m *wildMobState) []*playerState {
	within := func(p *playerState, r float64) bool {
		dx, dz := float64(p.x-m.x), float64(p.z-m.z)
		return dx*dx+dz*dz <= r*r
	}
	human := func(p *playerState) bool {
		return p != nil && !p.isBot && p.profile != nil
	}
	eligible := func(p *playerState) bool {
		return human(p) && within(p, wildKillCreditRange)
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
		if chosen[id] || !human(p) || !within(p, PartyCreditRange) {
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

// awardWildMobKill grants kill credit, XP, gold, and personal loot to every player in wildKillRecipients (worldBossRecipients for World Bosses). Kill XP scales with the level gap (wildXPMultiplier). World Boss loot goes straight into each credited player's own bag (or mail), so nobody can pick up another player's World Boss drop, and the boss's collectibles drop on the first credited kill a player does not own them yet.
func (w *World) awardWildMobKill(m *wildMobState) {
	w.emitKill(m.entityID, m.lastAttacker, m.x, m.z)
	worldBoss := isWorldBossCamp(m.camp)
	recipients := w.wildKillRecipients(m)
	if worldBoss {
		recipients = w.worldBossRecipients(m)
	}
	for _, p := range recipients {
		var res progression.RewardSummary
		var drops []loot.Drop
		xp := scaledWildXP(m.camp.XP, int(m.camp.Level), p.profile.Level)
		if m.packFollower {
			// A follower pays only its share of the camp's gold and XP; the pack leader's kill gives the shards, loot and quest credit once per camp.
			res = p.profile.OnOverworldKillPackFollower(m.camp.Gold, xp)
		} else {
			res = p.profile.OnOverworldKillCamp(m.camp.ID, m.camp.Kind, m.camp.Gold, xp, m.camp.Shards)
			// Roll real overworld monster item drops and spawn glowing 3D ground loot drops.
			drops = p.profile.RollOverworldDrops(m.camp.Kind)
		}
		w.onOverworldKillNearWorldEvent(p, m.x, m.z)
		w.onRealmWildMobKill(p, m.camp.Kind, m.x, m.z)
		if worldBoss {
			w.grantWorldBossPersonalLoot(p, m, drops, res)
			continue
		}
		for i, d := range drops {
			angle := float64(i)*2.1 + float64(w.tick%13)*0.4
			dist := float32(0.55 + float64(i%3)*0.30)
			dx := m.x + float32(math.Cos(angle))*dist
			dz := m.z + float32(math.Sin(angle))*dist
			goldDrop := uint16(0)
			if i == 0 {
				goldDrop = uint16(max(5, m.camp.Gold/2))
			}
			w.spawnKillDrop(p, dx, dz, d.Item, uint16(max(1, d.Count)), goldDrop)
		}
		w.ensureTutorialLoot(p, m.x, m.z, m.camp.Gold, len(drops))
		w.applyProfileStats(p, res.LeveledUp)
		w.persistProfile(p)
		notice := fmt.Sprintf("+%dXP +%dG", res.XPGained, m.camp.Gold)
		if res.XPGained == 0 && m.camp.XP > 0 {
			notice = fmt.Sprintf("灰色怪物（低你 %d 级以上）不再提供经验 · +%dG", wildGrayLevelGap, m.camp.Gold)
		}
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

// grantWorldBossPersonalLoot delivers a credited player's World Boss rewards: the rolled drops go straight into their bag (mail when it is full) instead of onto the ground, and any of the boss's collectibles (mount, pet, outfit) they do not own yet are unlocked.
func (w *World) grantWorldBossPersonalLoot(p *playerState, m *wildMobState, drops []loot.Drop, res progression.RewardSummary) {
	names := make([]string, 0, len(drops)+3)
	for _, d := range drops {
		qty := max(1, d.Count)
		p.profile.AddBagItemOrMail(d.Item, qty, "世界首领", "世界首领个人战利品："+m.camp.Name)
		names = append(names, fmt.Sprintf("%s×%d", w.itemDisplayName(d.Item), qty))
	}
	names = append(names, p.profile.GrantWorldBossCollectibles(m.camp.ID)...)
	w.applyProfileStats(p, res.LeveledUp)
	w.persistProfileSoon(p)
	notice := fmt.Sprintf("击败%s：+%dXP +%dG", m.camp.Name, res.XPGained, m.camp.Gold)
	if len(names) > 0 {
		notice += " · 个人战利品：" + strings.Join(names, "、")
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
