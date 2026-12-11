package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
}
