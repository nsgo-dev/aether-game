package sim

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

const (
	// cycleCheckIntervalSec is how often online players' daily/weekly cycles are checked against the wall clock.
	cycleCheckIntervalSec = 60
	// rewardMinPresentPct is the share of a boss fight a player must have been seated for (present at the pull or joined in the first half) to earn its rewards.
	rewardMinPresentPct = 50
	// rewardMinAlivePct is the share of a boss fight a player must have spent alive to earn its rewards.
	rewardMinAlivePct = 35
	// keystoneTimerMult scales an encounter's effective (difficulty-scaled) enrage limit into its Mythic Ascent keystone run timer.
	keystoneTimerMult = 1.15
	// runBlockedNoticeSec throttles repeated "cannot enter" notices (e.g. while standing in a portal).
	runBlockedNoticeSec = 2.0
)

// rewardRuntimeState holds the World's wall clock, cycle check schedule, and the active Mythic Ascent keystone run.
type rewardRuntimeState struct {
	clock func() time.Time
	run   keystoneRunState
}

// keystoneRunState is one timed Mythic Ascent run started from the room leader's owned keystone.
type keystoneRunState struct {
	active    bool // a keystone run was started in this instance
	done      bool // the run finished (boss killed) or was abandoned; no further keystone rewards
	timeUp    bool // the timer ran out (notice sent)
	ownerPeer netplay.PeerID
	ownerName string
	level     uint8
	wing      uint8
	startTick uint64
	endTick   uint64
	limitSec  float64
}

// encounterParticipation counts how long a player was seated and alive during the active boss fight.
type encounterParticipation struct {
	presentTicks uint64
	aliveTicks   uint64
}

// keystoneOutcome summarizes a finished keystone run for victory rewards and notices.
type keystoneOutcome struct {
	valid    bool // the kill completed an active keystone run
	timed    bool
	level    uint8
	upgrade  uint8
	newLevel uint8
	owner    netplay.PeerID
}

// SetClock replaces the wall clock used for daily/weekly cycle rollovers (tests). nil restores time.Now.
func (w *World) SetClock(now func() time.Time) { w.rewards.clock = now }

func (w *World) now() time.Time {
	if w.rewards.clock != nil {
		return w.rewards.clock()
	}
	return time.Now()
}

// stepCycleRollover advances online players' daily/weekly quest cycles, weekly raid/dungeon lockouts and vaults, and the weekly leaderboard claim by wall clock, so a session that stays online across UTC midnight or the ISO week boundary is reset without relogging.
func (w *World) stepCycleRollover() {
	now := w.now()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		daily, weekly := p.profile.EnsureQuestCycles(now)
		instance := p.profile.EnsureInstanceCycle(now)
		rank := p.profile.EnsureRealmWeeklyCycle(now)
		if !daily && !weekly && !instance && !rank {
			continue
		}
		w.persistProfile(p)
		notice := "新的一天：每日任务与每日奖励已刷新"
		if weekly || instance || rank {
			notice = "新的一周：周常任务、团本锁定、周宝库与排行榜奖励已重置"
		}
		w.markProfileDirty(p.peerID, notice)
	}
}

// trackEncounterParticipation runs once per active boss-fight tick: it records who was seated and alive for reward eligibility and announces an expired keystone timer.
func (w *World) trackEncounterParticipation() {
	for _, p := range w.sortedPlayers {
		p.part.presentTicks++
		if p.sheet.Value("health") > 0 {
			p.part.aliveTicks++
		}
	}
	r := &w.rewards.run
	if r.active && !r.done && !r.timeUp && w.keystoneElapsedSec() > r.limitSec {
		r.timeUp = true
		for _, p := range w.humanPlayers {
			w.markProfileDirty(p.peerID, fmt.Sprintf("秘境钥石 +%d 计时结束：完成后钥石将降级", r.level))
		}
	}
}

// rewardEligible reports whether p took enough part in the boss fight that just ended to earn its rewards, with the reason when not: present for at least half of the fight, alive for at least rewardMinAlivePct of it, and some damage dealt or healing done.
func (w *World) rewardEligible(p *playerState) (bool, string) {
	total := max(uint64(1), w.encounterTicks)
	if p.part.presentTicks*100 < total*rewardMinPresentPct {
		return false, "加入战斗过晚，未获得首领奖励"
	}
	if p.part.aliveTicks*100 < total*rewardMinAlivePct {
		return false, "战斗中阵亡时间过长，未获得首领奖励"
	}
	// Damage taken alone does not count: an AFK player standing in boss swings would otherwise qualify.
	if int64(p.damageDone)+int64(p.healingDone) <= 0 {
		return false, "未对首领战作出贡献，未获得首领奖励"
	}
	return true, ""
}

// runLeader returns the human whose keystone and lockouts gate the room's instance runs: the room leader, or the longest-seated human when there is none.
func (w *World) runLeader() *playerState {
	if lp := w.players[w.leaderPeer]; lp != nil && !lp.isBot && lp.profile != nil {
		return lp
	}
	if p := w.earliestJoinedHuman(0, false); p != nil && p.profile != nil {
		return p
	}
	return nil
}

// runEntryBlock returns why leader may not open encounter wing on diff, or "" when allowed. Mythic Ascent 5-player runs need the leader's own keystone for that wing; raid bosses and Mythic 5-player wings already looted in the leader's weekly lockout stay closed until the weekly reset (or a paid raid reset).
func (w *World) runEntryBlock(leader *playerState, wing, diff uint8) string {
	if leader == nil || leader.profile == nil {
		return ""
	}
	diff %= data.DifficultyCount
	enc := w.bundle.EncounterByIndex(wing)
	prof := leader.profile
	if diff == data.DiffMythicPlus && !enc.IsRaid {
		lvl, kw, ok := prof.Keystone()
		if !ok {
			return "史诗秘境需要持有钥石：通关史诗难度 5 人地下城即可获得"
		}
		if kw != wing {
			return fmt.Sprintf("你的 +%d 钥石对应地下城：%s", lvl, w.bundle.EncounterByIndex(kw).Name)
		}
		return ""
	}
	if !prof.BossLootLocked(enc, diff) {
		return ""
	}
	label := data.DifficultyByID(diff).Label
	if enc.IsRaid {
		if prof.RaidDefeatedCount(diff) >= data.RaidBossCount {
			return fmt.Sprintf("本周团本（%s）已全部通关，等待每周重置", label)
		}
		return fmt.Sprintf("本周已击败 %s（%s），首领已锁定", enc.BossName, label)
	}
	return fmt.Sprintf("本周已通关 %s（%s），副本已锁定", enc.Name, label)
}

// restartBlock reports why leader may not reset an encounter that was already won, or "" when it may. Re-fighting a boss whose lockout the kill just set (or a keystone run that already settled) would farm the locked-kill shards and boss-kill quest credit without new content.
func (w *World) restartBlock(leader *playerState) string {
	if w.encounterState != protocol.EncounterVictory || leader == nil || leader.profile == nil {
		return ""
	}
	enc := w.bundle.EncounterByIndex(w.encounterIdx)
	if w.difficulty == data.DiffMythicPlus && !enc.IsRaid {
		if r := &w.rewards.run; !r.active || r.done {
			return "钥石挑战已结算，无法重置首领战，请返回主城开启新的挑战"
		}
		return ""
	}
	if leader.profile.BossLootLocked(enc, w.difficulty) {
		return "首领已击败并锁定，无法重置战斗再次挑战"
	}
	return ""
}

// notifyRunBlocked tells leader why the run could not start, throttled so a leader standing in a portal is not spammed every tick.
func (w *World) notifyRunBlocked(leader *playerState, notice string) {
	if leader == nil || leader.isBot {
		return
	}
	interval := uint64(w.secToTicks(runBlockedNoticeSec))
	if leader.portalNoticeTick != 0 && w.tick-leader.portalNoticeTick < interval {
		return
	}
	leader.portalNoticeTick = w.tick
	w.markProfileDirty(leader.peerID, notice)
}

// keystoneTimerSec is the Mythic Ascent run timer for encounter wing: a margin over the boss's effective, difficulty-scaled enrage, so the timer can actually expire before the enrage wipes the party.
func (w *World) keystoneTimerSec(wing uint8) float64 {
	return math.Round(w.enrageLimitSecFor(wing)*keystoneTimerMult + wingRouteTimerSec(w.bundle.EncounterByIndex(wing)))
}

func (w *World) keystoneElapsedSec() float64 {
	r := &w.rewards.run
	end := w.tick
	if r.done && r.endTick > 0 {
		end = r.endTick
	}
	if end < r.startTick {
		return 0
	}
	return float64(end-r.startTick) / float64(max(1, w.tickRate))
}

// configureRun sets the keystone level and affixes for a run of wing on w.difficulty led by leader, abandoning any unfinished keystone run first. A 5-player Mythic Ascent run consumes the leader's owned keystone (validated by runEntryBlock) and starts its timer; a Mythic Ascent raid has no keystone and uses the base tier.
func (w *World) configureRun(leader *playerState, wing uint8) {
	w.abandonKeystoneRun()
	w.rewards.run = keystoneRunState{}
	w.keystoneLevel = 0
	if w.difficulty == data.DiffMythicPlus {
		enc := w.bundle.EncounterByIndex(wing)
		w.keystoneLevel = progression.MinKeystoneLevel
		if !enc.IsRaid && leader != nil && leader.profile != nil && leader.profile.HasKeystone() {
			lvl := leader.profile.ActiveKeystoneLevel()
			w.keystoneLevel = lvl
			w.rewards.run = keystoneRunState{
				active:    true,
				ownerPeer: leader.peerID,
				ownerName: leader.name,
				level:     lvl,
				wing:      wing,
				startTick: w.tick,
				limitSec:  w.keystoneTimerSec(wing),
			}
		}
	}
	w.affixMask = w.runAffixes(w.difficulty, w.keystoneLevel)
	w.beginWingRun(wing)
}

// abandonKeystoneRun depletes the owner's keystone when an unfinished keystone run is left (recall, new instance, difficulty change, or the owner disconnecting).
func (w *World) abandonKeystoneRun() {
	r := &w.rewards.run
	if !r.active || r.done {
		return
	}
	r.done = true
	r.endTick = w.tick
	owner := w.players[r.ownerPeer]
	if owner == nil || owner.isBot || owner.profile == nil {
		return
	}
	newLevel := owner.profile.DepleteKeystone(r.level)
	w.persistProfile(owner)
	w.markProfileDirty(owner.peerID, fmt.Sprintf("放弃秘境钥石 +%d：钥石降级为 +%d", r.level, newLevel))
}

// onRunMemberLeave settles state tied to a departing player: the keystone owner leaving abandons the run.
func (w *World) onRunMemberLeave(p *playerState) {
	if p == nil || p.isBot {
		return
	}
	if r := &w.rewards.run; r.active && !r.done && r.ownerPeer == p.peerID {
		w.abandonKeystoneRun()
	}
}

// settleKeystoneRun completes the active keystone run when its boss dies: the owner's key upgrades by KeystoneUpgradeLevels when timed, or depletes one level when over time, and moves to a newly rolled dungeon.
func (w *World) settleKeystoneRun() keystoneOutcome {
	r := &w.rewards.run
	if !r.active || r.done || w.difficulty != data.DiffMythicPlus || w.encounterIdx != r.wing {
		return keystoneOutcome{}
	}
	r.done = true
	r.endTick = w.tick
	up := progression.KeystoneUpgradeLevels(w.keystoneElapsedSec(), r.limitSec)
	out := keystoneOutcome{valid: true, timed: up > 0, level: r.level, upgrade: up, owner: r.ownerPeer}
	if owner := w.players[r.ownerPeer]; owner != nil && !owner.isBot && owner.profile != nil {
		out.newLevel = owner.profile.CompleteKeystone(r.level, up, w.rollKeystoneWing())
		w.persistProfile(owner)
	}
	return out
}

// rollKeystoneWing picks the 5-player wing a new or upgraded keystone opens.
func (w *World) rollKeystoneWing() uint8 {
	return uint8(w.nextRoll(data.FivePlayerWingCount) - 1)
}

// keystoneSnapshot reports the keystone run timer for the room snapshot.
func (w *World) keystoneSnapshot() (active bool, limitSec, elapsedSec uint16) {
	r := &w.rewards.run
	if !r.active || w.zone != protocol.ZoneDungeon {
		return false, 0, 0
	}
	el := math.Min(w.keystoneElapsedSec(), 65535)
	return true, uint16(math.Min(r.limitSec, 65535)), uint16(el)
}

// keystoneClearNotice describes a finished keystone run for the victory notice of player p.
func (w *World) keystoneClearNotice(out keystoneOutcome, p *playerState) string {
	if !out.valid {
		return ""
	}
	var s string
	if out.timed {
		s = fmt.Sprintf("钥石 +%d 限时完成（+%d）", out.level, out.upgrade)
	} else {
		s = fmt.Sprintf("钥石 +%d 超时完成", out.level)
	}
	if p.peerID == out.owner && out.newLevel > 0 {
		s += fmt.Sprintf(" · 新钥石 +%d %s", out.newLevel, w.bundle.EncounterByIndex(p.profile.Instance.KeystoneWing).Name)
	}
	return s
}
