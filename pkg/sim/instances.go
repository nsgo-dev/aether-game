package sim

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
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
	if roomWide && !w.requireRoomLeader(p, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotLeader)) {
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
		notice := protocol.Noticef("进入 5 人地下城 · %s", diffDef.Label)
		if w.keystoneLevel > 0 {
			notice = protocol.Noticef("进入 5 人史诗秘境 +%d", w.keystoneLevel)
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
		w.markProfileDirty(p.peerID, protocol.Noticef("进入 10 人团本：%s（%d/3 · %s）", meta.Name, bossIdx+1, data.DifficultyByID(diff).Label))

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
		w.markProfileDirty(p.peerID, protocol.Noticef("继续团本进度：%s（%d/3 · %s）", meta.Name, bossIdx+1, data.DifficultyByID(diff).Label))

	case arg == protocol.InstanceActNextBoss:
		if w.zone != protocol.ZoneDungeon {
			return
		}
		enc := w.currentEncounter()
		if !enc.IsRaid || enc.RaidBossIdx+1 >= data.RaidBossCount {
			w.markProfileDirty(p.peerID, protocol.Noticef("当前已是团本最终首领"))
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
		w.markProfileDirty(p.peerID, protocol.Noticef("推进至下一首领：%s（%d/3）", meta.Name, nextBoss+1))

	case arg == protocol.InstanceActResetRaid:
		newID, err := p.profile.ResetRaidLockout()
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("团本进度重置每周限 %d 次、需 %d 金币且至少击败 1 名首领", progression.MaxRaidResetsPerWeek, progression.RaidLockoutResetCost))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已花费 %d 金币重置本周团本进度（进度 ID #%d）", progression.RaidLockoutResetCost, newID))

	case arg == protocol.InstanceActClaimRaidChest:
		gold, xp, shards, leveled, err := p.profile.ClaimRaidWeeklyChest()
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("需在任意难度全通 3/3 团本首领方可领取宝库"))
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := protocol.Noticef("团队副本每周宝库：+%dG +%dXP +%d碎片 +1星辰钻", gold, xp, shards)
		if leveled {
			notice = protocol.Noticef("升级 Lv.%d! %s", p.profile.Level, notice)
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
			w.markProfileDirty(p.peerID, protocol.Noticef("本周完成 3 次副本通关即可领取秘境周常宝箱"))
			return
		}
		w.applyProfileStats(p, leveled)
		w.persistProfile(p)
		notice := protocol.Noticef("每周秘境进度宝箱：+%dG +%dXP +%d碎片 +1虚空紫晶", gold, xp, shards)
		if leveled {
			notice = protocol.Noticef("升级 Lv.%d! %s", p.profile.Level, notice)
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
			w.markProfileDirty(p.peerID, protocol.Noticef("尚未持有秘境钥石：通关史诗难度 5 人地下城即可获得"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("秘境钥石将以 +%d 层开启（持有 +%d）", chosen, p.profile.Instance.KeystoneLevel))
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
	if w.affixMask&data.AffixHardened != 0 {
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

// onCoordinationFailure records a failed coordination mechanic (an unsoaked stack, an uninterrupted interrupt cast, an orb left to detonate). A failed role mechanic (data.BossMechanic.Role) on Heroic or harder first costs every alive player its FailPct of max health. In raids every failure then adds one Rift Fracture stack, and the data.RaidFractureLimit-th stack makes the boss cast Rift Collapse, killing every raider; 5-player dungeons keep their per-mechanic penalties only.
func (w *World) onCoordinationFailure(mechanic string) {
	if w.zone != protocol.ZoneDungeon || w.encounterState != protocol.EncounterActive || w.boss.sheet == nil || w.boss.sheet.Value("health") <= 0 {
		return
	}
	w.applyRoleMechanicFailure(mechanic)
	if !w.currentEncounter().IsRaid {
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

// applyRoleMechanicFailure punishes a failed role mechanic (an interrupt nobody interrupted, a soak without enough soakers) on Heroic or harder: every alive player loses the mechanic's FailPct of max health, ignoring shields and dodge. mechanic is the cast name onCoordinationFailure reports; only the boss cast resolving right now counts, so an orb detonating mid-cast never blames the cast in progress.
func (w *World) applyRoleMechanicFailure(mechanic string) {
	m := w.boss.castMech
	if m == nil || m.Role == "" || m.FailPct <= 0 || m.CastName != mechanic || w.boss.castTotal <= 0 || w.boss.castTicks < w.boss.castTotal {
		return
	}
	if w.difficulty < data.DiffHeroic {
		return
	}
	label := fmt.Sprintf("职责机制失败：%s", m.CastName)
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p.sheet.Value("health") > 0 {
			w.killPlayerUnavoidably(p, p.maxHealth*m.FailPct, label)
		}
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPhaseChange,
		TargetID: BossEntityID,
		ToX:      w.boss.x,
		ToZ:      w.boss.z,
		Value:    int32(w.boss.phase),
		Label:    fmt.Sprintf("%s · 全队损失 %d%% 生命", label, int(math.Round(m.FailPct*100))),
	})
}

// ---- 5-player wing routes ----

// wingRunState is a run's progress through a 5-player wing route (data.WingRoute): the stage the party is on, the adds of the trash pack in play, and what fell so far. A World that has not started a wing run (raids, a fresh World before its first entry) fights its encounter boss alone, with the vanguard pair.
type wingRunState struct {
	active bool
	wing   uint8
	stage  int
	// packAdds are the entity IDs of the current trash pack's adds.
	packAdds []uint32
	// packsCleared and bossesDown count the trash packs cleared and bosses (mini-bosses and the final boss) killed on this route run.
	packsCleared int
	bossesDown   int
}

// wingPackFirstSlot is the World.runPaidAdds bit (1-based) of the first trash-pack add of a wing route; later adds count down from it. Wing runs spawn no vanguard pair, so the vanguard bits (1..8) hold the mini-bosses' once-per-run rewards, and the crystal bits at the low end stay free for the final boss's phase-2 crystals.
const (
	wingPackFirstSlot  = 64
	maxWingPackAdds    = 40
	wingStageStartNote = "第 %d/%d 波 · %s ×%d"
)

// wingRouteTimerSec is the Mythic Ascent timer allowance a 5-player wing's trash packs and mini-bosses add on top of its final boss's timer.
func wingRouteTimerSec(enc data.EncounterDef) float64 {
	if enc.Wing == nil {
		return 0
	}
	return float64(len(enc.Wing.Stages)-1) * data.WingStageTimerSec
}

// wingRoute returns the route of the wing run in progress, or nil when the room is not on a wing route.
func (w *World) wingRoute() *data.WingRoute {
	if !w.wing.active || w.zone != protocol.ZoneDungeon || w.encounterIdx != w.wing.wing {
		return nil
	}
	return w.currentEncounter().Wing
}

// beginWingRun starts a fresh run of wing's route (from its first trash pack). configureRun calls it for every new run; raid encounters have no route.
func (w *World) beginWingRun(wing uint8) {
	w.wing = wingRunState{active: w.bundle.EncounterByIndex(wing).Wing != nil, wing: wing}
}

// StartWingRoute restarts the current 5-player encounter as a full wing run (trash packs, mini-boss, final boss) instead of the lone final-boss fight a new World opens with. The server calls it for dungeon-only rooms; it does nothing for raid encounters.
func (w *World) StartWingRoute() {
	w.beginWingRun(w.encounterIdx)
	if w.wingRoute() != nil {
		w.runPaidAdds = 0
		_ = w.resetEncounter()
	}
}

// currentWingStage returns the current stage of the wing run in progress and its route (nil when there is none).
func (w *World) currentWingStage() (data.WingStage, *data.WingRoute) {
	route := w.wingRoute()
	if route == nil || w.wing.stage >= len(route.Stages) {
		return data.WingStage{}, nil
	}
	return route.Stages[w.wing.stage], route
}

// stageMiniBoss returns the mini-boss the party fights at, or is sealed off from by, the current stage; nil when that boss is the encounter's final boss or there is no wing run.
func (w *World) stageMiniBoss() *data.WingBossDef {
	route := w.wingRoute()
	if route == nil {
		return nil
	}
	for i := w.wing.stage; i < len(route.Stages); i++ {
		if s := route.Stages[i]; s.Kind == data.WingStageBoss {
			if s.Final() {
				return nil
			}
			return &route.MiniBosses[s.Index]
		}
	}
	return nil
}

// wingBossTuning is the boss tuning of the current stage's mini-boss, or nil for the encounter's own boss.
func (w *World) wingBossTuning() *data.BossTuning {
	if mb := w.stageMiniBoss(); mb != nil {
		return &mb.Boss
	}
	return nil
}

// stageBossBaseHP is the unscaled max health of the boss the current stage fights or seals: a mini-boss's, else the encounter boss's.
func (w *World) stageBossBaseHP() float64 {
	if mb := w.stageMiniBoss(); mb != nil {
		return mb.MaxHP
	}
	return w.currentEncounter().BossMaxHP
}

// stageBossName is the display name of the boss the current stage fights or seals.
func (w *World) stageBossName() string {
	if mb := w.stageMiniBoss(); mb != nil {
		return mb.Name
	}
	return w.currentEncounter().BossName
}

// bossSealed reports whether the party is clearing a trash pack: the next boss waits sealed and immune until the pack is dead.
func (w *World) bossSealed() bool {
	s, route := w.currentWingStage()
	return route != nil && s.Kind == data.WingStagePack
}

// sealedTargetFallback returns the living add of the current trash pack nearest to p while the boss is sealed, or 0. A player without a valid target falls back to it instead of the sealed boss, whose seal would absorb every hit.
func (w *World) sealedTargetFallback(p *playerState) uint32 {
	if !w.bossSealed() {
		return 0
	}
	var best uint32
	bestD := math.MaxFloat64
	for _, id := range w.wing.packAdds {
		a := w.wingAdd(id)
		if a == nil || a.sheet.Value("health") <= 0 {
			continue
		}
		if d := math.Hypot(float64(a.x-p.x), float64(a.z-p.z)); d < bestD {
			best, bestD = id, d
		}
	}
	return best
}

// setupEncounterStage spawns the adds an encounter (re)starts with: the current trash pack of a wing run, nothing for a wing run's boss stage, and the vanguard pair otherwise.
func (w *World) setupEncounterStage() {
	s, route := w.currentWingStage()
	if route == nil {
		w.spawnVanguardAdds()
		return
	}
	w.adds = nil
	w.wing.packAdds = w.wing.packAdds[:0]
	if s.Kind == data.WingStagePack {
		w.spawnWingPack(route, w.wing.stage)
	}
}

// wingPackSlot is the runPaidAdds bit of add i of the pack at route stage stageIdx, so every trash add pays its XP, gold and loot once per run however often a wipe respawns its pack.
func wingPackSlot(route *data.WingRoute, stageIdx, i int) uint8 {
	k := i
	for _, s := range route.Stages[:stageIdx] {
		if s.Kind == data.WingStagePack {
			k += route.Packs[s.Index].Count
		}
	}
	return uint8(wingPackFirstSlot - min(k, maxWingPackAdds-1))
}

// spawnWingPack spawns the trash pack of route stage stageIdx in front of the sealed boss.
func (w *World) spawnWingPack(route *data.WingRoute, stageIdx int) {
	pack := route.Packs[route.Stages[stageIdx].Index]
	hp := math.Round(pack.HP * w.difficultyHPScale())
	if w.affixMask&data.AffixHardened != 0 {
		hp = math.Round(hp * 1.35)
	}
	elem := skillElement(data.SkillSlotDef{Element: pack.Element})
	for i := range pack.Count {
		sh, err := newCombatSheet(hp, 0, 1)
		if err != nil {
			continue
		}
		x := (float32(i) - float32(pack.Count-1)/2) * 3.2
		z := float32(-1.5)
		if i%2 == 1 {
			z = -3.6
		}
		id := w.allocAddID()
		w.adds = append(w.adds, &addState{
			entityID:      id,
			paidSlot:      wingPackSlot(route, stageIdx, i),
			meleeDamage:   pack.Damage,
			kind:          pack.Kind,
			level:         pack.Level + w.difficulty*2,
			name:          pack.Name,
			x:             x,
			z:             z,
			maxHP:         hp,
			sheet:         sh,
			element:       elem,
			pulseCooldown: w.secToTicks(4.2),
			shieldsBoss:   true,
			xp:            pack.XP,
			gold:          pack.Gold,
			shards:        1,
			lootTable:     pack.LootTable,
		})
		w.wing.packAdds = append(w.wing.packAdds, id)
	}
	packNo := 0
	for _, s := range route.Stages[:stageIdx+1] {
		if s.Kind == data.WingStagePack {
			packNo++
		}
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPhaseChange,
		TargetID: BossEntityID,
		ToX:      0,
		ToZ:      -2,
		Value:    1,
		Label:    fmt.Sprintf(wingStageStartNote, packNo, route.PackCount(), pack.Name, pack.Count),
	})
}

// wingAdd returns the add with entity ID id, alive or dead.
func (w *World) wingAdd(id uint32) *addState {
	for _, a := range w.adds {
		if a.entityID == id {
			return a
		}
	}
	return nil
}

// stepSealedBoss runs one tick of a trash-pack stage in place of the boss: the seal keeps the waiting boss at full health and idle, the pack's adds fight (stepAdds pays each trash kill's XP, gold and loot roll once per run), and the stage advances once the whole pack is dead. It reports false when the room is not on a trash-pack stage.
func (w *World) stepSealedBoss(peerIDs []netplay.PeerID) bool {
	s, route := w.currentWingStage()
	if route == nil || s.Kind != data.WingStagePack {
		return false
	}
	// The seal absorbs every hit: whatever reached the boss (a DoT, an AoE) is undone and its debuffs are dropped.
	w.boss.sheet.Step()
	w.boss.sheet.RemoveEffectsByTag("status.debuff")
	_ = w.boss.sheet.SetBase("health", w.bossScaledMaxHP())
	w.boss.targetPeer = 0
	w.boss.castKind = bossCastNone
	w.boss.castMech = nil
	w.boss.castTicks = 0
	w.boss.castTotal = 0
	w.stepEncounterPressure(peerIDs)
	w.stepAdds(peerIDs)
	for _, id := range w.wing.packAdds {
		if a := w.wingAdd(id); a != nil && a.sheet.Value("health") > 0 {
			return true
		}
	}
	w.advanceWingStage(peerIDs)
	return true
}

// rollAddLoot rolls a once-per-run add's loot table for p, whose kill awardDungeonAddKill is paying right now, and returns the notice suffix naming the drops (empty when nothing dropped). Adds that pay on every kill (summoned thralls, orbs) carry no loot, so restarts cannot farm them.
func (w *World) rollAddLoot(p *playerState, a *addState) string {
	if a.paidSlot == 0 || a.lootTable == "" || p.profile == nil {
		return ""
	}
	names, err := w.rollTrashLoot(p, a.lootTable)
	if err != nil || len(names) == 0 {
		return ""
	}
	w.persistProfile(p)
	return " · 战利品：" + strings.Join(names, "、")
}

// itemName is an item's display name, or its ID when the catalog has none.
func (w *World) itemName(itemID string) string {
	if def, ok := w.bundle.Items.Item(itemID); ok && def.Name != "" {
		return def.Name
	}
	return itemID
}

// advanceWingStage moves the wing run past its cleared stage: fallen party members get back up, and the next trash pack spawns (the next boss stays sealed) or the next boss breaks its seal and engages.
func (w *World) advanceWingStage(peerIDs []netplay.PeerID) {
	s, route := w.currentWingStage()
	if route == nil || w.wing.stage+1 >= len(route.Stages) {
		return
	}
	if s.Kind == data.WingStagePack {
		w.wing.packsCleared++
	} else {
		w.wing.bossesDown++
	}
	w.wing.stage++
	w.reviveFallenAfterVictory(peerIDs)
	w.adds = nil
	w.wing.packAdds = w.wing.packAdds[:0]
	next := route.Stages[w.wing.stage]
	if next.Kind == data.WingStagePack {
		w.rebuildStageBoss()
		w.spawnWingPack(route, w.wing.stage)
		return
	}
	w.rebuildStageBoss()
	w.encounterTicks = 0
	for _, id := range peerIDs {
		p := w.players[id]
		p.threat = 0
		p.part = encounterParticipation{}
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPhaseChange,
		TargetID: BossEntityID,
		ToX:      w.boss.x,
		ToZ:      w.boss.z,
		Value:    1,
		Label:    "封印破碎 · 首领现身：" + w.stageBossName(),
	})
}

// rebuildStageBoss gives the boss of the current stage a fresh sheet and state at its throne (the same start resetEncounter gives the encounter boss).
func (w *World) rebuildStageBoss() {
	t := w.bossTuning()
	sheet, err := newCombatSheet(w.bossScaledMaxHP(), 0, t.MoveSpeed)
	if err != nil {
		return
	}
	w.boss = bossState{
		z:               -6,
		sheet:           sheet,
		phase:           1,
		meleeCooldown:   w.secToTicks(t.OpeningMeleeSec),
		abilityCooldown: w.secToTicks(t.OpeningAbilitySec),
	}
}

// onWingBossDefeated handles a boss kill on a wing run. A mini-boss pays its rewards and the run moves on to the next stage, so it reports true and the encounter stays active; the final boss only counts toward the run and reports false, so the regular victory follows.
func (w *World) onWingBossDefeated(peerIDs []netplay.PeerID) bool {
	s, route := w.currentWingStage()
	if route == nil || s.Kind != data.WingStageBoss {
		return false
	}
	if s.Final() {
		w.wing.bossesDown++
		return false
	}
	w.awardMiniBossRewards(&route.MiniBosses[s.Index], s.Index)
	w.advanceWingStage(peerIDs)
	return true
}

// awardMiniBossRewards pays a mini-boss kill once per run (by its vanguard-range paid bit): every human who took part, and whose weekly lockout on the wing has not closed its loot, rolls the mini-boss's personal loot and gets its XP and gold.
func (w *World) awardMiniBossRewards(mb *data.WingBossDef, idx int) {
	bit := uint64(1) << uint(idx)
	repeat := w.runPaidAdds&bit != 0
	w.runPaidAdds |= bit
	enc := w.currentEncounter()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p.isBot || p.profile == nil {
			continue
		}
		if repeat {
			w.markProfileDirty(p.peerID, protocol.Noticef("击败 %s · 本次副本已领取该首领奖励", mb.Name))
			continue
		}
		if ok, reason := w.rewardEligible(p); !ok {
			w.markProfileDirty(p.peerID, reason)
			continue
		}
		if p.profile.BossLootLocked(enc, w.difficulty) {
			w.markProfileDirty(p.peerID, protocol.Noticef("击败 %s · 本周已获得该副本奖励", mb.Name))
			continue
		}
		res, err := p.profile.OnMiniBossDefeated(mb.ID, mb.LootTable, w.difficulty)
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainLootRoll, protocol.LootRollFailGeneric, err))
			continue
		}
		w.applyProfileStats(p, res.LeveledUp)
		w.persistProfile(p)
		parts := []string{protocol.Noticef("击败 %s · +%dXP +%dG", mb.Name, res.XPGained, res.GoldGained)}
		for _, d := range res.Drops {
			parts = append(parts, protocol.Noticef("战利品：%s ×%d", d.Item, d.Count))
		}
		notice := protocol.JoinNotices(parts...)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        w.boss.x,
			ToZ:        w.boss.z,
			Value:      int32(res.XPGained),
			// The floating label stays plain text within protocol.MaxEventLabelLen; the coded notice goes to the profile.
			Label: mb.Name,
		})
	}
}

// appendWingStageExt adds the wing route progress to a snapshot (protocol.ExtTagWingStage), so clients can show the stage, the trash left and the name of the boss in play.
func (w *World) appendWingStageExt(dst *protocol.Snapshot) {
	s, route := w.currentWingStage()
	if route == nil {
		return
	}
	v := protocol.WingStageView{
		Stage:        uint8(w.wing.stage),
		Stages:       uint8(len(route.Stages)),
		Kind:         uint8(s.Kind),
		PacksCleared: uint8(w.wing.packsCleared),
		Packs:        uint8(route.PackCount()),
		BossesDown:   uint8(w.wing.bossesDown),
		Bosses:       uint8(route.BossCount()),
		BossName:     w.stageBossName(),
	}
	if s.Kind == data.WingStagePack {
		v.PackName = route.Packs[s.Index].Name
		for _, id := range w.wing.packAdds {
			if a := w.wingAdd(id); a != nil && a.sheet.Value("health") > 0 {
				v.AddsLeft++
			}
		}
	}
	dst.Ext = protocol.ExtSet(dst.Ext, protocol.ExtTagWingStage, protocol.AppendWingStage(nil, v))
}

// NoteInstanceQueued keeps the pending instance move of peers alive while their server waits for a free instance room (its instance room cap is reached), so the move neither times out nor lets the party start another request, and shows each of them notice. The server refreshes it every few seconds for as long as the party stays queued and cancels the move (CancelTransfer) if the wait runs out.
func (w *World) NoteInstanceQueued(peers []netplay.PeerID, notice string) {
	timeout := w.secToTicks(transferTimeoutSec)
	for _, id := range peers {
		p := w.players[id]
		if p == nil || p.isBot {
			continue
		}
		p.shard.transferTicks = timeout
		if notice != "" {
			w.markProfileDirty(p.peerID, notice)
		}
	}
}
