package sim

import (
	"fmt"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

const (
	lfgSearchSecondsFull = 3
	lfgSearchSecondsFast = 2
	lfgReadyCheckSeconds = 25
	// lfgHumanWaitSeconds is how long the finder waits for real players from other rooms before AI companions fill the open slots.
	lfgHumanWaitSeconds = 15
	// lfgGatherSeconds is how long a ready group waits for matched real players to arrive in the leader's room.
	lfgGatherSeconds = 30
)

type lfgQueueState struct {
	state        uint8
	random       bool
	isRaid       bool
	crossRealm   bool
	wing         uint8
	diff         uint8
	roleMask     uint8
	assignedRole uint8
	callToArms   uint8
	ctaEligible  bool
	searchTicks  int
	readyTicks   int
	targetTicks  int
	baseMembers  int // members already present at queue join (partial party + co-queued humans)
	tanksFound   uint8
	healersFound uint8
	dpsFound     uint8
	bonusGold    uint16
	bonusXP      uint16
	bonusShards  uint8
	matched      []progression.PartyMemberRecord
}

func (w *World) handleQueueAction(p *playerState, arg uint8) {
	if p.profile == nil || p.isBot {
		return
	}
	if arg == protocol.QueueActCancel || ((arg == protocol.QueueActDecline || arg == protocol.QueueActAccept) && p.queue.state == protocol.QueueStateReady) {
		// Cancelling or answering the ready check takes the character out of the cross-room finder; an accepted group is complete.
		defer w.social().LFGLeave(p.name)
	}
	switch arg {
	case protocol.QueueActCancel:
		if p.queue.state == protocol.QueueStateIdle {
			return
		}
		wasRaid := p.queue.isRaid
		p.queue = lfgQueueState{}
		if wasRaid {
			w.markProfileDirty(p.peerID, "已取消 10 人团队查找器匹配")
		} else {
			w.markProfileDirty(p.peerID, "Left dungeon matchmaking queue")
		}
		return

	case protocol.QueueActDecline:
		if p.queue.state != protocol.QueueStateReady {
			return
		}
		p.queue = lfgQueueState{}
		w.markProfileDirty(p.peerID, "Declined ready check; left dungeon queue")
		return

	case protocol.QueueActAccept:
		if p.queue.state != protocol.QueueStateReady {
			return
		}
		// Accepting teleports the whole room into the instance, so only the leader may; a non-leader's popped queue is cleared.
		if !w.isRoomLeader(p) {
			p.queue = lfgQueueState{}
			w.markProfileDirty(p.peerID, "仅队长可确认进入副本，已退出匹配队列")
			return
		}
		q := p.queue
		diff := q.diff % data.DifficultyCount
		p.queue = lfgQueueState{}
		wing := q.wing % data.FivePlayerWingCount
		if q.isRaid {
			wing = data.RaidWingStart + (q.wing % data.RaidBossCount)
		}
		if block := w.runEntryBlock(p, wing, diff); block != "" {
			w.markProfileDirty(p.peerID, block+"，已退出匹配队列")
			return
		}
		w.difficulty = diff
		if q.isRaid {
			p.profile.ApplyMatchedRaidSquad(q.wing, diff, q.random, q.matched)
			w.forceFiveMan = false
			w.persistProfile(p)
			w.enterDungeonWithMatch(data.RaidWingStart+(q.wing%data.RaidBossCount), q.random, q.ctaEligible)
		} else {
			p.profile.ApplyMatchedSquad(q.wing, diff, q.random, q.matched)
			w.forceFiveMan = true
			w.persistProfile(p)
			w.enterDungeonWithMatch(q.wing%data.FivePlayerWingCount, q.random, q.ctaEligible)
		}
		return
	}

	var isRaid bool
	var target, diff, roleMask uint8
	if wIdx, d, rm, ok := protocol.UnpackQueueJoin(arg); ok {
		isRaid = false
		target, diff, roleMask = wIdx, d, rm
	} else if bIdx, d, rm, ok := protocol.UnpackRaidQueueJoin(arg); ok {
		isRaid = true
		target, diff, roleMask = bIdx, d, rm
	} else {
		return
	}

	diff = diff % data.DifficultyCount
	isRandom := (!isRaid && target == protocol.QueueWingRandom) || (isRaid && target == protocol.QueueRaidRandom)
	if !isRaid && diff == data.DiffMythicPlus {
		// Mythic Ascent runs the queuer's own keystone: refuse up front instead of failing at the ready check.
		checkWing := target
		if _, kw, ok := p.profile.Keystone(); ok && isRandom {
			checkWing = kw
		}
		if block := w.runEntryBlock(p, checkWing%data.FivePlayerWingCount, diff); block != "" {
			w.markProfileDirty(p.peerID, block)
			return
		}
	}
	ctaMask := progression.CallToArmsMask()
	assigned := progression.AssignQueueRole(p.classIdx, roleMask, ctaMask)
	ctaEligible := isRandom && (ctaMask&(1<<assigned) != 0)

	var bonusGold, bonusXP, bonusShards int
	if isRandom {
		if isRaid {
			bonusGold, bonusXP, bonusShards = progression.RaidFinderBonus(diff, !p.profile.DailyRandomClaimed, ctaEligible)
		} else {
			bonusGold, bonusXP, bonusShards = progression.RandomDungeonBonus(diff, !p.profile.DailyRandomClaimed, ctaEligible)
		}
	}

	// Include any other human peers currently queued in this room for the same mode & difficulty.
	var coHumans []progression.PartyMemberRecord
	for _, id := range w.sortedPeerIDs() {
		other := w.players[id]
		if other == nil || other.isBot || other.peerID == p.peerID || other.profile == nil {
			continue
		}
		if other.queue.state == protocol.QueueStateSearching &&
			other.queue.isRaid == isRaid &&
			other.queue.random == isRandom &&
			other.queue.diff == diff {
			coHumans = append(coHumans, progression.PartyMemberRecord{
				Name:  other.name,
				Realm: progression.LocalRealmName,
				Class: other.queue.assignedRole,
				Level: uint16(max(1, other.profile.Level)),
				Ready: true,
			})
		}
	}

	entropy := w.tick ^ (uint64(p.peerID) * 0x9e3779b97f4a7c15) ^ uint64(p.profile.RandomDungeonClears)*31
	var matched []progression.PartyMemberRecord
	if isRaid {
		matched = p.profile.BuildMatchedRaidSquad(assigned, entropy, coHumans)
	} else {
		matched = p.profile.BuildMatchedSquad(assigned, entropy, coHumans)
	}
	matched = dropFinderCompanions(isRaid, diff, matched)

	baseMembers := len(coHumans)
	if p.profile.Party.Active {
		baseMembers += len(p.profile.Party.Members)
	}
	if baseMembers > len(matched) {
		baseMembers = len(matched)
	}

	searchSec := lfgSearchSecondsFull
	if baseMembers >= 2 {
		searchSec = lfgSearchSecondsFast
	}
	targetTicks := max(1, searchSec*max(1, w.tickRate))

	selectedWing := target
	if isRandom {
		selectedWing = 0
	}
	// The [跨服] tag means real players from other rooms are in the group; AI companion fill never counts.
	hasCrossRealm := false
	for _, m := range matched {
		if m.Human {
			hasCrossRealm = true
			break
		}
	}

	q := lfgQueueState{
		state:        protocol.QueueStateSearching,
		random:       isRandom,
		isRaid:       isRaid,
		crossRealm:   hasCrossRealm,
		wing:         selectedWing,
		diff:         diff,
		roleMask:     roleMask,
		assignedRole: assigned,
		callToArms:   ctaMask,
		ctaEligible:  ctaEligible,
		searchTicks:  0,
		targetTicks:  targetTicks,
		baseMembers:  baseMembers,
		bonusGold:    uint16(max(0, bonusGold)),
		bonusXP:      uint16(max(0, bonusXP)),
		bonusShards:  uint8(max(0, bonusShards)),
		matched:      matched,
	}
	q.tanksFound, q.healersFound, q.dpsFound = countQueueRoles(isRaid, assigned, matched[:baseMembers])
	p.queue = q

	// Cross-room finder: join an open group led by a real player elsewhere on the server, or open one others can join. AI companions only fill the slots no real player took.
	hub := w.social()
	if leader, err := hub.LFGEnqueue(w, p.name, p.classIdx, assigned, uint16(max(1, p.profile.Level)), isRaid, isRandom, diff, selectedWing); err == nil && leader != "" {
		p.queue = lfgQueueState{}
		w.markProfileDirty(p.peerID, fmt.Sprintf("已加入真人玩家 %s 的队伍，由队长确认进入副本", leader))
		return
	}
	if hub.OtherWorldsOnline(w) || (w.shard.role == RoleHub && w.HumanCount() > 1) {
		p.queue.targetTicks = max(p.queue.targetTicks, lfgHumanWaitSeconds*max(1, w.tickRate))
	}

	modeLabel := "Dungeon"
	if isRaid {
		if isRandom {
			modeLabel = "Random 10-Player Raid"
		} else {
			modeLabel = "10-Player Raid Finder"
		}
	} else if isRandom {
		modeLabel = "Random Dungeon"
	}
	w.markProfileDirty(p.peerID, fmt.Sprintf("Queued for %s (%s)", modeLabel, difficultyName(diff)))
}

// dropFinderCompanions removes AI companion fill from a raid or Mythic Ascent finder group: companions sit those out (World.companionsDisabled), so the finder groups only real players there instead of promising teammates who would never arrive.
func dropFinderCompanions(isRaid bool, diff uint8, matched []progression.PartyMemberRecord) []progression.PartyMemberRecord {
	if !isRaid && diff != data.DiffMythicPlus {
		return matched
	}
	return slices.DeleteFunc(matched, func(m progression.PartyMemberRecord) bool {
		return !m.Human && m.Realm == progression.AICompanionRealm
	})
}

func countQueueRoles(isRaid bool, playerRole uint8, members []progression.PartyMemberRecord) (tanks, healers, dps uint8) {
	maxT, maxH, maxD := uint8(1), uint8(1), uint8(3)
	if isRaid {
		maxT, maxH, maxD = 2, 2, 6
	}
	inc := func(role uint8) {
		switch role % 3 {
		case 0:
			if tanks < maxT {
				tanks++
			}
		case 1:
			if healers < maxH {
				healers++
			}
		default:
			if dps < maxD {
				dps++
			}
		}
	}
	inc(playerRole)
	for _, m := range members {
		inc(m.Class)
	}
	return tanks, healers, dps
}

func difficultyName(diff uint8) string {
	switch diff % data.DifficultyCount {
	case data.DiffHeroic:
		return "Heroic"
	case data.DiffMythic:
		return "Mythic"
	case data.DiffMythicPlus:
		return "Mythic Ascent"
	default:
		return "Normal"
	}
}

// stepDungeonQueue advances server-authoritative matchmaking timers, progressive
// role-slot fills, multi-human room pairing, and ready-check countdowns.
func (w *World) stepDungeonQueue() {
	rate := max(1, w.tickRate)
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		switch p.queue.state {
		case protocol.QueueStateSearching:
			p.queue.searchTicks++
			prevT, prevH, prevD := p.queue.tanksFound, p.queue.healersFound, p.queue.dpsFound

			// Progressively reveal matched teammates across the search window so the
			// player sees Tank / Healer / DPS slots fill organically.
			total := len(p.queue.matched)
			remaining := max(0, total-p.queue.baseMembers)
			visible := p.queue.baseMembers
			if remaining > 0 && p.queue.targetTicks > 0 {
				filled := (p.queue.searchTicks * (remaining + 1)) / p.queue.targetTicks
				if filled > remaining {
					filled = remaining
				}
				visible += filled
			}
			if visible > total {
				visible = total
			}
			p.queue.tanksFound, p.queue.healersFound, p.queue.dpsFound = countQueueRoles(p.queue.isRaid, p.queue.assignedRole, p.queue.matched[:visible])

			if p.queue.searchTicks >= p.queue.targetTicks {
				// Matched real players from other rooms get lfgGatherSeconds to arrive; no-shows are replaced by AI companions.
				if w.lfgHumansMissing(p) && p.queue.searchTicks < p.queue.targetTicks+lfgGatherSeconds*rate {
					if p.queue.searchTicks%rate == 0 {
						w.markProfileDirty(p.peerID, "等待真人队友进入房间…")
					}
					continue
				}
				w.dropAbsentLFGHumans(p)
				w.promoteQueueToReady(p)
				continue
			}
			if p.queue.searchTicks%rate == 0 || p.queue.tanksFound != prevT || p.queue.healersFound != prevH || p.queue.dpsFound != prevD {
				w.markProfileDirty(p.peerID, "")
			}

		case protocol.QueueStateReady:
			if p.queue.readyTicks > 0 {
				p.queue.readyTicks--
			}
			if p.queue.readyTicks <= 0 {
				w.social().LFGLeave(p.name)
				p.queue = lfgQueueState{}
				w.markProfileDirty(p.peerID, "Ready check timed out; left dungeon queue")
				continue
			}
			if p.queue.readyTicks%rate == 0 {
				w.markProfileDirty(p.peerID, "")
			}
		}
	}
}

func (w *World) promoteQueueToReady(p *playerState) {
	q := &p.queue
	entropy := w.tick ^ (uint64(p.peerID) * 1315423911)
	if q.random {
		if q.isRaid {
			q.wing = p.profile.RollRandomRaidBoss(q.diff, entropy)
		} else if _, kw, ok := p.profile.Keystone(); ok && q.diff == data.DiffMythicPlus {
			// A random Mythic Ascent match runs the queuer's own keystone, so it lands in the keystone's dungeon.
			q.wing = kw
		} else {
			q.wing = p.profile.RollRandomWing(entropy)
		}
	}
	q.tanksFound, q.healersFound, q.dpsFound = countQueueRoles(q.isRaid, q.assignedRole, q.matched)
	q.state = protocol.QueueStateReady
	q.readyTicks = lfgReadyCheckSeconds * max(1, w.tickRate)
	readyMsg := "Dungeon match ready!"
	if q.isRaid {
		readyMsg = "10-Player Raid match ready!"
	}
	w.markProfileDirty(p.peerID, readyMsg)

	// Pair any co-queued human in the same room into the same rolled wing & ready check. A hub shard enters dungeons per party, so pairing every searching stranger there would only pop unrelated ready checks; hub players group through the cross-room finder instead (SocialHub.LFGEnqueue).
	if w.shard.role == RoleHub {
		return
	}
	for _, id := range w.sortedPeerIDs() {
		if id == p.peerID {
			continue
		}
		other := w.players[id]
		if other == nil || other.isBot || other.profile == nil {
			continue
		}
		if other.queue.state == protocol.QueueStateSearching &&
			other.queue.isRaid == q.isRaid &&
			other.queue.random == q.random &&
			other.queue.diff == q.diff {
			other.queue.wing = q.wing
			other.queue.tanksFound, other.queue.healersFound, other.queue.dpsFound = countQueueRoles(other.queue.isRaid, other.queue.assignedRole, other.queue.matched)
			other.queue.state = protocol.QueueStateReady
			other.queue.readyTicks = lfgReadyCheckSeconds * max(1, w.tickRate)
			w.markProfileDirty(other.peerID, readyMsg)
		}
	}
}

func (w *World) enterDungeonWithMatch(wing uint8, isRandom bool, ctaEligible bool) {
	// A hub shard hands the match flags to the new instance through its request instead of keeping them on the shard.
	w.shard.matchRandom, w.shard.matchCTA = isRandom, ctaEligible
	entered := w.enterDungeon(wing)
	w.shard.matchRandom, w.shard.matchCTA = false, false
	if !entered || w.shard.role == RoleHub {
		return
	}
	w.activeRandomRun = isRandom
	w.activeRandomCTA = ctaEligible
}

func (w *World) buildQueueView(p *playerState) *protocol.DungeonQueueView {
	if p == nil || p.queue.state == protocol.QueueStateIdle {
		return nil
	}
	rate := max(1, w.tickRate)
	q := p.queue
	var readySec uint8
	if q.state == protocol.QueueStateReady {
		sec := (q.readyTicks + rate - 1) / rate
		if sec > 255 {
			sec = 255
		}
		readySec = uint8(max(0, sec))
	}
	var matched []protocol.PartyMemberView
	if q.state == protocol.QueueStateReady && len(q.matched) > 0 {
		matched = make([]protocol.PartyMemberView, len(q.matched))
		for i, m := range q.matched {
			matched[i] = protocol.PartyMemberView{
				Name:  m.Name,
				Realm: m.Realm,
				Class: m.Class,
				Level: m.Level,
				Ready: m.Ready,
			}
		}
	}
	return &protocol.DungeonQueueView{
		State:        q.state,
		Random:       q.random,
		IsRaid:       q.isRaid,
		CrossRealm:   q.crossRealm,
		Wing:         q.wing,
		Difficulty:   q.diff,
		RoleMask:     q.roleMask,
		AssignedRole: q.assignedRole,
		ElapsedSec:   uint16(q.searchTicks / rate),
		ReadyLeftSec: readySec,
		TanksFound:   q.tanksFound,
		HealersFound: q.healersFound,
		DPSFound:     q.dpsFound,
		CallToArms:   q.callToArms,
		BonusGold:    q.bonusGold,
		BonusXP:      q.bonusXP,
		BonusShards:  q.bonusShards,
		Matched:      matched,
	}
}
