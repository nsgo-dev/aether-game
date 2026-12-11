package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

type achRuntimeState struct {
	hasPrevPos  bool
	prevX       float32
	prevZ       float32
	distAccum   float32
	glideAccum  float32
	playAccum   float32
	syncedDmg   int32
	syncedHeal  int32
	syncedTaken int32
	syncedCrits uint16
	// questReachAccum throttles quest reach-objective checks to every questReachInterval seconds.
	questReachAccum float32
}

// handleAchievementAction executes authoritative Achievement, Title, and Biome Exploration
// milestone commands sent via protocol.CmdAchievementAction.
func (w *World) handleAchievementAction(p *playerState, arg uint8) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	p.profile.EnsureAchievementsInitialized()
	var notice string

	switch {
	case arg < protocol.MaxAchievements: // AchActClaimBase..+23
		def, err := p.profile.ClaimAchievement(arg)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		extra := ""
		if def.UnlockTitleID > 0 {
			if td, ok := progression.TitleByID(def.UnlockTitleID); ok {
				extra = fmt.Sprintf(" · 解锁称号【%s】", td.Name)
			}
		}
		notice = fmt.Sprintf("领取成就【%s】：+%d 金 · +%d 星辉%s", def.Title, def.RewardGold, def.RewardShards, extra)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventAchievement,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(def.Points),
			Label:      "成就:" + def.Title,
		})

	case arg == protocol.AchActClaimAll:
		cnt, gold, shards := p.profile.ClaimAllAchievements()
		if cnt == 0 {
			w.markProfileDirty(p.peerID, "当前没有待领取的成就奖励")
			return
		}
		notice = fmt.Sprintf("一键领取 %d 项成就奖励：+%d 金 · +%d 星辉", cnt, gold, shards)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventAchievement,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(cnt),
			Label:      "成就领奖",
		})

	case arg >= protocol.AchActEquipTitleBase && arg <= protocol.AchActEquipTitleBase+10:
		titleID := arg - protocol.AchActEquipTitleBase
		msg, err := p.profile.EquipTitle(titleID)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		notice = msg

	case arg >= protocol.AchActClaimExploreBase && arg < protocol.AchActClaimExploreBase+8:
		rel := arg - protocol.AchActClaimExploreBase
		tier := uint8(0)
		biomeIdx := int(rel)
		if rel >= 4 {
			tier = 1
			biomeIdx = int(rel - 4)
		}
		bName, gold, shards, err := p.profile.ClaimBiomeExplorationMilestone(biomeIdx, tier)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		pct := 50
		if tier == 1 {
			pct = 100
		}
		notice = fmt.Sprintf("领取%s %d%% 探索奖励：+%d 金 · +%d 星辉", bName, pct, gold, shards)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventAchievement,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(pct),
			Label:      bName + "探索",
		})

	default:
		return
	}

	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

// stepAchievementsAndStats tracks authoritative lifetime career statistics, automatic
// continent biome discovery, and live achievement unlocks every simulation tick.
func (w *World) stepAchievementsAndStats(peerIDs []netplay.PeerID, dt float32) {
	for _, p := range w.humanPlayers {
		if p.profile == nil {
			continue
		}
		p.profile.EnsureAchievementsInitialized()
		rt := &p.achRT
		st := &p.profile.Achievements.Stats
		dirty := false
		var notice string

		// 1. Travel distance & automatic 4-biome continent discovery.
		statChanged := false
		if !rt.hasPrevPos {
			rt.prevX, rt.prevZ = p.x, p.z
			rt.hasPrevPos = true
			statChanged = true
		} else {
			dx, dz := p.x-rt.prevX, p.z-rt.prevZ
			if dx != 0 || dz != 0 {
				d := float32(math.Sqrt(float64(dx*dx + dz*dz)))
				rt.prevX, rt.prevZ = p.x, p.z
				// Ignore large teleports (> 12m in a single tick).
				if d > 0.005 && d <= 12.0 {
					rt.distAccum += d
					if rt.distAccum >= 1.0 {
						meters := uint32(rt.distAccum)
						rt.distAccum -= float32(meters)
						st.DistanceMeters += meters
						statChanged = true
					}
				}
			}
		}
		if w.zone == protocol.ZoneHub {
			rt.questReachAccum += dt
			if rt.questReachAccum >= questReachInterval {
				rt.questReachAccum = 0
				w.stepQuestLocations(p)
			}
			biome := world.BiomeAt(p.x, p.z)
			if p.profile.MarkBiomeVisited(biome.ID) {
				dirty = true
				statChanged = true
				notice = fmt.Sprintf("探索发现新区域：【%s】！", biome.Name)
			}
		}

		// 2. Wind-gliding duration & total adventure playtime.
		if p.gliding || p.moveMode == protocol.MoveModeGlide {
			rt.glideAccum += dt
			if rt.glideAccum >= 1.0 {
				sec := uint32(rt.glideAccum)
				rt.glideAccum -= float32(sec)
				st.GlideSeconds += sec
				statChanged = true
			}
		}
		rt.playAccum += dt
		if rt.playAccum >= 1.0 {
			sec := uint32(rt.playAccum)
			rt.playAccum -= float32(sec)
			st.PlayTimeSec += sec
			statChanged = true
		}

		// 3. Sync per-encounter combat counters into persistent lifetime CareerStats.
		if p.damageDone < rt.syncedDmg {
			rt.syncedDmg = 0
		}
		if delta := p.damageDone - rt.syncedDmg; delta > 0 {
			st.TotalDamageDealt += uint64(delta)
			rt.syncedDmg = p.damageDone
			statChanged = true
		}
		if p.healingDone < rt.syncedHeal {
			rt.syncedHeal = 0
		}
		if delta := p.healingDone - rt.syncedHeal; delta > 0 {
			st.TotalHealingDone += uint64(delta)
			rt.syncedHeal = p.healingDone
			statChanged = true
		}
		if p.damageTaken < rt.syncedTaken {
			rt.syncedTaken = 0
		}
		if delta := p.damageTaken - rt.syncedTaken; delta > 0 {
			st.TotalDamageTaken += uint64(delta)
			rt.syncedTaken = p.damageTaken
			statChanged = true
		}
		if p.critHits < rt.syncedCrits {
			rt.syncedCrits = 0
		}
		if delta := p.critHits - rt.syncedCrits; delta > 0 {
			st.TotalCrits += uint32(delta)
			rt.syncedCrits = p.critHits
			statChanged = true
		}

		// 4. Evaluate newly completed achievements when stats changed or once per second.
		if statChanged || w.tick%uint64(max(1, w.tickRate)) == 0 {
			if newly := p.profile.EvaluateAchievements(); len(newly) > 0 {
				dirty = true
				first := newly[0]
				if len(newly) == 1 {
					notice = fmt.Sprintf("成就达成：【%s】(+%d 点，可前往成就殿堂领奖)", first.Title, first.Points)
				} else {
					notice = fmt.Sprintf("成就达成：【%s】等 %d 项成就已解锁！", first.Title, len(newly))
				}
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventAchievement,
					SourcePeer: uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      int32(first.Points),
					Label:      "成就:" + first.Title,
				})
			}
		}

		if dirty {
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, notice)
		}
	}
}

func activeTitleIDOf(p *playerState) uint8 {
	if p == nil || p.profile == nil {
		return 0
	}
	return p.profile.Achievements.ActiveTitle
}
