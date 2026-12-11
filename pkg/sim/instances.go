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
	explosiveOrbFuseSec = 7.0
	explosiveOrbDamage  = 52.0
)

func (w *World) handleInstanceAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil {
		return
	}
	// Entering/advancing instances and changing difficulty move or reset the whole room; raid lockout reset and weekly chest claims stay personal.
	roomWide := arg < 12 ||
		(arg >= protocol.InstanceActEnterRaidBase && arg < protocol.InstanceActEnterRaidBase+12) ||
		(arg >= protocol.InstanceActEnterRaidResumeBase && arg < protocol.InstanceActEnterRaidResumeBase+4) ||
		arg == protocol.InstanceActNextBoss
	if roomWide && !w.requireRoomLeader(p, "仅队长可开启或推进副本") {
		return
	}
	switch {
	case arg < 12: // InstanceActEnterDungeonBase..+11: wing*4 + diff (5-player Dungeon)
		wing := arg / 4
		diff := arg % 4
		if wing >= data.FivePlayerWingCount {
			return
		}
		if block := w.runEntryBlock(p, wing, diff); block != "" {
			w.markProfileDirty(p.peerID, block)
			return
		}
		w.difficulty = diff
		w.forceFiveMan = true
		if !w.enterDungeon(wing) {
			return
		}
		diffDef := data.DifficultyByID(diff)
		notice := fmt.Sprintf("进入 5 人地下城 · %s", diffDef.Label)
		if w.keystoneLevel > 0 {
			notice = fmt.Sprintf("进入 5 人史诗秘境 +%d", w.keystoneLevel)
		}
		w.markProfileDirty(p.peerID, notice)

	case arg >= protocol.InstanceActEnterRaidBase && arg < protocol.InstanceActEnterRaidBase+12:
		rem := arg - protocol.InstanceActEnterRaidBase
		bossIdx := rem / 4
		diff := rem % 4
		if bossIdx >= data.RaidBossCount {
			return
		}
		if block := w.runEntryBlock(p, data.RaidWingStart+bossIdx, diff); block != "" {
			w.markProfileDirty(p.peerID, block)
			return
		}
		w.difficulty = diff
		w.forceFiveMan = false
		if !w.enterDungeon(data.RaidWingStart + bossIdx) {
			return
		}
		meta := data.RaidBosses[bossIdx]
		w.markProfileDirty(p.peerID, fmt.Sprintf("进入 10 人团本：%s（%d/3 · %s）", meta.Name, bossIdx+1, data.DifficultyByID(diff).Label))

	case arg >= protocol.InstanceActEnterRaidResumeBase && arg < protocol.InstanceActEnterRaidResumeBase+4:
		diff := arg - protocol.InstanceActEnterRaidResumeBase
		bossIdx := p.profile.NextUndefeatedRaidBoss(diff)
		if block := w.runEntryBlock(p, data.RaidWingStart+bossIdx, diff); block != "" {
			w.markProfileDirty(p.peerID, block)
			return
		}
		w.difficulty = diff
		w.forceFiveMan = false
		if !w.enterDungeon(data.RaidWingStart + bossIdx) {
			return
		}
		meta := data.RaidBosses[bossIdx]
		w.markProfileDirty(p.peerID, fmt.Sprintf("继续团本进度：%s（%d/3 · %s）", meta.Name, bossIdx+1, data.DifficultyByID(diff).Label))

	case arg == protocol.InstanceActNextBoss:
		if w.zone != protocol.ZoneDungeon {
			return
		}
		enc := w.currentEncounter()
		if !enc.IsRaid || enc.RaidBossIdx+1 >= data.RaidBossCount {
			w.markProfileDirty(p.peerID, "当前已是团本最终首领")
			return
		}
		nextBoss := uint8(enc.RaidBossIdx + 1)
		if block := w.runEntryBlock(p, data.RaidWingStart+nextBoss, w.difficulty); block != "" {
			w.markProfileDirty(p.peerID, block)
			return
		}
		if !w.enterDungeon(data.RaidWingStart + nextBoss) {
			return
		}
		meta := data.RaidBosses[nextBoss]
		w.markProfileDirty(p.peerID, fmt.Sprintf("推进至下一首领：%s（%d/3）", meta.Name, nextBoss+1))

	case arg == protocol.InstanceActResetRaid:
		newID, err := p.profile.ResetRaidLockout()
		if err != nil {
			w.markProfileDirty(p.peerID, fmt.Sprintf("团本进度重置每周限 %d 次、需 %d 金币且至少击败 1 名首领", progression.MaxRaidResetsPerWeek, progression.RaidLockoutResetCost))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已花费 %d 金币重置本周团本进度（进度 ID #%d）", progression.RaidLockoutResetCost, newID))

	case arg == protocol.InstanceActClaimRaidChest:
		gold, xp, shards, leveled, err := p.profile.ClaimRaidWeeklyChest()
		if err != nil {
			w.markProfileDirty(p.peerID, "需在任意难度全通 3/3 团本首领方可领取宝库")
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := fmt.Sprintf("团队副本每周宝库：+%dG +%dXP +%d碎片 +1星辰钻", gold, xp, shards)
		if leveled {
			notice = fmt.Sprintf("升级 Lv.%d! %s", p.profile.Level, notice)
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(xp),
			Label:      "团本宝库",
		})

	case arg == protocol.InstanceActClaimDungeonVault:
		gold, xp, shards, leveled, err := p.profile.ClaimDungeonWeeklyVault()
		if err != nil {
			w.markProfileDirty(p.peerID, "本周完成 3 次副本通关即可领取秘境周常宝箱")
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := fmt.Sprintf("每周秘境进度宝箱：+%dG +%dXP +%d碎片 +1虚空紫晶", gold, xp, shards)
		if leveled {
			notice = fmt.Sprintf("升级 Lv.%d! %s", p.profile.Level, notice)
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(xp),
			Label:      "秘境宝箱",
		})

	case arg >= protocol.InstanceActSelectKeyBase && arg <= protocol.InstanceActSelectKeyBase+15:
		lvl := arg - protocol.InstanceActSelectKeyBase
		chosen := p.profile.SetKeystoneLevel(lvl)
		if chosen == 0 {
			w.markProfileDirty(p.peerID, "尚未持有史诗钥石：通关史诗难度 5 人地下城即可获得")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("史诗钥石将以 +%d 层开启（持有 +%d）", chosen, p.profile.Instance.KeystoneLevel))
	}
}

func (w *World) bossEnrageLimitSec() float64 {
	return w.enrageLimitSecFor(w.encounterIdx)
}

// enrageLimitSecFor is the difficulty-scaled hard-enrage limit of encounter wing at w.difficulty.
func (w *World) enrageLimitSecFor(wing uint8) float64 {
	enc := w.bundle.EncounterByIndex(wing)
	base := float64(enc.EnrageSec)
	if base <= 0 {
		base = 180
	}
	diffDef := data.DifficultyByID(w.difficulty)
	limit := base * diffDef.EnrageMult
	if limit < 75 {
		limit = 75
	}
	return limit
}

func (w *World) bossEnrageRemainingSec() uint16 {
	if w.zone != protocol.ZoneDungeon || w.boss.enraged {
		return 0
	}
	elapsed := float64(w.encounterTicks) / float64(max(1, w.tickRate))
	rem := w.bossEnrageLimitSec() - elapsed
	if rem <= 0 {
		return 0
	}
	return uint16(math.Ceil(rem))
}

func (w *World) spawnExplosiveOrb() {
	// Keep at most 2 concurrent explosive orbs to avoid overwhelming the arena.
	activeOrbs := 0
	for _, a := range w.adds {
		if a.explosiveTicks > 0 && a.sheet.Value("health") > 0 {
			activeOrbs++
		}
	}
	if activeOrbs >= 2 {
		return
	}
	orbHP := math.Round(150.0 * w.difficultyHPScale())
	if w.affixMask&data.AffixFortified != 0 {
		orbHP = math.Round(orbHP * 1.25)
	}
	sh, err := newCombatSheet(orbHP, 0, 1)
	if err != nil {
		return
	}
	angle := float64(w.tick%12) * (math.Pi / 6.0)
	ox := w.boss.x + float32(math.Cos(angle))*5.5
	oz := w.boss.z + float32(math.Sin(angle))*5.5
	ox, oz = clampArena(ox, oz, w.arenaRadius-2.0)
	nextID := w.allocAddID()
	// Explosive orbs respawn on a timer, so killing one grants XP only (no gold or Aether Shards).
	w.adds = append(w.adds, &addState{
		entityID:       nextID,
		kind:           0,
		element:        protocol.ElementEmber,
		level:          uint8(6 + w.difficulty*2),
		name:           "易爆虚空珠",
		x:              ox,
		y:              0,
		z:              oz,
		maxHP:          orbHP,
		sheet:          sh,
		pulseCooldown:  w.secToTicks(99),
		explosiveTicks: w.secToTicks(explosiveOrbFuseSec),
		shieldsBoss:    false,
		xp:             25,
	})
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPhaseChange,
		TargetID: nextID,
		ToX:      ox,
		ToZ:      oz,
		Label:    "易爆虚空珠出现 · 优先转火!",
	})
}

func (w *World) detonateExplosiveOrb(a *addState, peerIDs []netplay.PeerID) {
	_ = a.sheet.SetBase("health", 0)
	a.rewardClaimed = true
	a.explosiveTicks = 0
	dmg := explosiveOrbDamage
	if a.explodeDamage > 0 {
		dmg = a.explodeDamage
	}
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") <= 0 {
			continue
		}
		w.damagePlayerFrom(p, dmg, a.x, a.z, "易爆宝珠引爆")
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventCastHit,
		TargetID: a.entityID,
		ToX:      a.x,
		ToZ:      a.z,
		Value:    int32(dmg),
		Label:    "易爆虚空珠引爆!",
	})
	w.onCoordinationFailure(a.name)
}

// riftFractureStat is the boss-sheet counter of coordination failures in the current raid pull. It lives on the boss sheet, which resetEncounter rebuilds, so a wipe or re-pull always starts from zero.
const riftFractureStat = "rift_fracture"

// riftFractures returns the Rift Fracture stacks of the current raid pull.
func (w *World) riftFractures() int {
	if w.boss.sheet == nil || !w.boss.sheet.Has(riftFractureStat) {
		return 0
	}
	return int(w.boss.sheet.Value(riftFractureStat))
}

// onCoordinationFailure records a failed raid coordination mechanic (an unsoaked stack, an uninterrupted interrupt cast, an orb left to detonate): it adds one Rift Fracture stack, and the data.RaidFractureLimit-th stack makes the boss cast Rift Collapse, killing every raider. 5-player dungeons keep their per-mechanic penalties only.
func (w *World) onCoordinationFailure(mechanic string) {
	if w.zone != protocol.ZoneDungeon || w.encounterState != protocol.EncounterActive || !w.currentEncounter().IsRaid || w.boss.sheet == nil || w.boss.sheet.Value("health") <= 0 {
		return
	}
	if !w.boss.sheet.Has(riftFractureStat) {
		if err := w.boss.sheet.Define(stats.Def{Name: riftFractureStat}); err != nil {
			return
		}
	}
	n := w.riftFractures() + 1
	_ = w.boss.sheet.SetBase(riftFractureStat, float64(n))
	if n < data.RaidFractureLimit {
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventPhaseChange,
			TargetID: BossEntityID,
			ToX:      w.boss.x,
			ToZ:      w.boss.z,
			Value:    int32(n),
			Label:    fmt.Sprintf("裂隙震荡 %d/%d：%s 处理失败", n, data.RaidFractureLimit, mechanic),
		})
		return
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPhaseChange,
		TargetID: BossEntityID,
		ToX:      w.boss.x,
		ToZ:      w.boss.z,
		Value:    int32(n),
		Label:    "裂隙崩塌！团队机制失败过多，全团覆灭",
	})
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if hp := p.sheet.Value("health"); hp > 0 {
			w.killPlayerUnavoidably(p, hp, "裂隙崩塌")
		}
	}
}

// killPlayerUnavoidably removes amount health from p, ignoring dodge, shields and damage taken (raid-wide wipe mechanics), and reports the hit.
func (w *World) killPlayerUnavoidably(p *playerState, amount float64, label string) {
	if amount <= 0 {
		return
	}
	hp := p.sheet.Value("health")
	dealt := math.Min(hp, math.Round(amount))
	_ = p.sheet.SetBase("health", hp-dealt)
	p.damageTaken += int32(dealt)
	w.markInCombat(p)
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPlayerHit,
		TargetID: uint32(p.peerID),
		FromX:    w.boss.x,
		FromZ:    w.boss.z,
		ToX:      p.x,
		ToZ:      p.z,
		Value:    int32(dealt),
		Label:    label,
	})
}

// stepEncounterPressure runs the timed encounter rules that do not belong to the boss rotation: the raid hard-enrage Annihilation pulse and the keystone Tempest affix gust.
func (w *World) stepEncounterPressure(peerIDs []netplay.PeerID) {
	if w.zone != protocol.ZoneDungeon || w.encounterState != protocol.EncounterActive {
		return
	}
	if w.boss.enraged && w.currentEncounter().IsRaid {
		since := int(w.encounterTicks) - w.secToTicks(w.bossEnrageLimitSec())
		if pulse := w.secToTicks(data.HardEnragePulseSec); since >= 0 && since%pulse == 0 {
			// Pulse n hits for n times the base share, so the fourth pulse is lethal no matter how much healing the raid brings.
			pct := data.HardEnragePulsePct * float64(since/pulse+1)
			for _, id := range peerIDs {
				p := w.players[id]
				if p.sheet.Value("health") > 0 {
					w.killPlayerUnavoidably(p, p.maxHealth*pct, "湮灭脉冲")
				}
			}
		}
	}
	if w.affixMask&data.AffixTempest != 0 {
		if gust := w.secToTicks(data.TempestPulseSec); w.encounterTicks > 0 && int(w.encounterTicks)%gust == 0 {
			for _, id := range peerIDs {
				p := w.players[id]
				if p.sheet.Value("health") > 0 {
					w.damagePlayerFrom(p, p.maxHealth*data.TempestPulsePct, w.boss.x, w.boss.z, "风暴词缀")
				}
			}
			w.emitEvent(protocol.CombatEvent{
				Kind:     protocol.EventPhaseChange,
				TargetID: BossEntityID,
				ToX:      w.boss.x,
				ToZ:      w.boss.z,
				Label:    "风暴词缀：狂风席卷全队",
			})
		}
	}
}

// clearEncounterDebuffs removes every harmful effect from p, so a wipe reset or re-pull starts without the last pull's curses, burns or sunder stacks.
func (w *World) clearEncounterDebuffs(p *playerState) {
	if p != nil && p.sheet != nil {
		p.sheet.RemoveEffectsByTag("status.debuff")
	}
}

// runAffixes is the keystone affix mask of a run at diff and keystone level key in this week of the server clock's affix rotation.
func (w *World) runAffixes(diff, key uint8) uint8 {
	return data.ActiveAffixesForRun(diff, key, data.AffixWeekIndex(w.now()))
}
