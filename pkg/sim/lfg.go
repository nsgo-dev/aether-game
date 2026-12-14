package sim

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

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
			w.markProfileDirty(p.peerID, protocol.JoinNotices(block, protocol.Noticef("已退出匹配队列")))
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
	if !isRaid && diff == data.DiffAscent {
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
	if !isRaid && diff != data.DiffAscent {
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
	case data.DiffAscent:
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
		} else if _, kw, ok := p.profile.Keystone(); ok && q.diff == data.DiffAscent {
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

// ---- real-player role finder (server-wide, across every hub shard) ----

const (
	// roleProposalTime is how long a found group's ready check waits for every member.
	roleProposalTime = 30 * time.Second
	// roleDeclineLockout is the queue lockout of a player who declined (or ignored) a found group.
	roleDeclineLockout = 60 * time.Second
	// roleGatherTime is how long a formed group's leader waits for the members moving into its shard before the instance opens without them.
	roleGatherTime = 30 * time.Second
	// roleWaitSamples is how many recent waits per role feed the estimated wait.
	roleWaitSamples = 20
	// roleBucketScan caps how many queued players one dungeon's matcher considers (the longest waiting first).
	roleBucketScan = 64
)

// roleNeed is a five-player group: one tank, one healer and three DPS (indexed like progression.AssignQueueRole: 0 tank, 1 healer, 2 DPS).
var roleNeed = [3]int{1, 1, 3}

// roleEntry is one solo player queued in the role finder.
type roleEntry struct {
	key, name string
	class     uint8
	level     uint16
	roles     uint8 // protocol.QueueRole* bits
	wing      uint8 // 0..data.FivePlayerWingCount-1, or protocol.QueueWingRandom
	diff      uint8
	since     time.Time
}

// roleSlot is one member of a proposed group with the role it fills.
type roleSlot struct {
	entry *roleEntry
	role  uint8
}

// roleProposal is a found group waiting for its members to accept.
type roleProposal struct {
	id      uint32
	wing    uint8
	diff    uint8
	random  bool
	started time.Time
	slots   []roleSlot
	answers map[string]uint8 // member key -> 1 accepted, 2 declined
}

// roleGroup is a group every member accepted: its members move to the leader's hub shard, and the leader's World opens a fresh instance for them.
type roleGroup struct {
	leader  string   // leader key
	keys    []string // member keys, leader first
	names   []string // display names, leader first
	tag     string   // the leader's room tag when the group formed
	wing    uint8
	diff    uint8
	random  bool
	formed  time.Time
	pending bool // the instance has not been requested yet
}

// RoleQueueJoin queues solo character name for the role finder: dungeon wing (or protocol.QueueWingRandom) on diff, as any non-empty subset of tank, healer and DPS.
func (s *SocialHub) RoleQueueJoin(name string, class uint8, level uint16, roles, wing, diff uint8) error {
	key := progression.CanonicalName(name)
	roles &= protocol.QueueRoleTank | protocol.QueueRoleHealer | protocol.QueueRoleDPS
	switch {
	case roles == 0:
		return fmt.Errorf("请至少选择一个职责（坦克 / 治疗 / 输出）")
	case wing >= data.FivePlayerWingCount && wing != protocol.QueueWingRandom:
		return fmt.Errorf("无效的副本")
	case diff >= data.DifficultyCount || diff == data.DiffAscent:
		return fmt.Errorf("秘境挑战需使用自己的钥石组队，不能通过真人匹配排队")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	if _, ok := s.online[key]; !ok {
		return errNotOnline
	}
	if until, ok := s.roleLockouts[key]; ok {
		if now.Before(until) {
			return fmt.Errorf("你刚刚拒绝了匹配到的队伍，%d 秒后才能重新排队", int(math.Ceil(until.Sub(now).Seconds())))
		}
		delete(s.roleLockouts, key)
	}
	if lk, in := s.partyOf[key]; in && s.parties[lk] != nil {
		return fmt.Errorf("真人匹配只接受单人排队，请先离开队伍")
	}
	if _, in := s.proposalOf[key]; in {
		return fmt.Errorf("已找到队伍，请先确认或拒绝")
	}
	if _, in := s.roleGroupOf[key]; in {
		return fmt.Errorf("你的匹配队伍正在集合")
	}
	since := now
	for i, e := range s.roleQueue {
		if e.key == key {
			// Changing roles or dungeon keeps the place in the queue.
			since = e.since
			s.roleQueue = slices.Delete(s.roleQueue, i, i+1)
			break
		}
	}
	s.roleQueue = append(s.roleQueue, &roleEntry{key: key, name: name, class: class, level: max(1, level), roles: roles, wing: wing, diff: diff, since: since})
	s.bumpLocked(key)
	return nil
}

// RoleQueueLeave takes name out of the role finder (a pending found group counts as declined, without a lockout).
func (s *SocialHub) RoleQueueLeave(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeRoleLocked(progression.CanonicalName(name))
}

// removeRoleLocked drops key from the role queue and answers its pending proposal with a decline (no lockout).
func (s *SocialHub) removeRoleLocked(key string) {
	for i, e := range s.roleQueue {
		if e.key == key {
			s.roleQueue = slices.Delete(s.roleQueue, i, i+1)
			s.bumpLocked(key)
			break
		}
	}
	if id, ok := s.proposalOf[key]; ok {
		if pr := s.proposals[id]; pr != nil {
			pr.answers[key] = 2
			s.resolveProposalLocked(pr, s.clock(), false)
		}
	}
}

// RoleQueueAnswer records name's answer to its found group.
func (s *SocialHub) RoleQueueAnswer(name string, accept bool) error {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.proposalOf[key]
	pr := s.proposals[id]
	if !ok || pr == nil {
		return fmt.Errorf("当前没有待确认的匹配队伍")
	}
	if accept {
		pr.answers[key] = 1
	} else {
		pr.answers[key] = 2
	}
	for _, sl := range pr.slots {
		s.bumpLocked(sl.entry.key)
	}
	s.resolveProposalLocked(pr, s.clock(), false)
	return nil
}

// StepRoleFinder expires answered or timed-out found groups and matches queued players into new ones. Worlds call it once a second.
func (s *SocialHub) StepRoleFinder() {
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range slices.Sorted(maps.Keys(s.proposals)) {
		s.resolveProposalLocked(s.proposals[id], now, now.Sub(s.proposals[id].started) >= roleProposalTime)
	}
	for _, lk := range slices.Sorted(maps.Keys(s.roleGroups)) {
		if g := s.roleGroups[lk]; !g.pending && now.Sub(g.formed) > roleGatherTime {
			s.dropRoleGroupLocked(lk)
		}
	}
	for len(s.roleQueue) >= len(roleNeed) {
		pr := s.matchRoleLocked(now)
		if pr == nil {
			break
		}
		s.nextProposalID++
		pr.id = s.nextProposalID
		s.proposals[pr.id] = pr
		label := s.dungeonLabelLocked(pr.wing)
		for _, sl := range pr.slots {
			k := sl.entry.key
			s.proposalOf[k] = pr.id
			s.roleQueue = slices.DeleteFunc(s.roleQueue, func(e *roleEntry) bool { return e.key == k })
			s.bumpLocked(k)
			s.pushChatLocked(k, protocol.ChatMessage{Sender: "地下城查找器", Text: fmt.Sprintf("已找到队伍（%s · %s），你的职责：%s。请在 %d 秒内确认", label, data.DifficultyByID(pr.diff).Label, roleLabel(sl.role), int(roleProposalTime/time.Second)), System: true})
		}
	}
}

func roleLabel(role uint8) string {
	switch role {
	case 0:
		return "坦克"
	case 1:
		return "治疗"
	}
	return "输出"
}

func (s *SocialHub) dungeonLabelLocked(wing uint8) string {
	if int(wing) < len(s.dungeonNames) {
		return s.dungeonNames[wing]
	}
	return fmt.Sprintf("副本 %d", wing+1)
}

// matchRoleLocked finds one group of 1 tank, 1 healer and 3 DPS among the queued players of one dungeon and difficulty, preferring the longest waiting players. Players who block each other are never grouped.
func (s *SocialHub) matchRoleLocked(now time.Time) *roleProposal {
	queue := slices.Clone(s.roleQueue)
	slices.SortStableFunc(queue, func(a, b *roleEntry) int {
		if c := a.since.Compare(b.since); c != 0 {
			return c
		}
		return strings.Compare(a.key, b.key)
	})
	tried := map[[2]uint8]bool{}
	for _, head := range queue {
		wings := []uint8{head.wing}
		if head.wing == protocol.QueueWingRandom {
			wings = []uint8{0, 1, 2}
		}
		for _, wing := range wings {
			if tried[[2]uint8{wing, head.diff}] {
				continue
			}
			tried[[2]uint8{wing, head.diff}] = true
			var bucket []*roleEntry
			for _, e := range queue {
				if e.diff == head.diff && (e.wing == wing || e.wing == protocol.QueueWingRandom) {
					bucket = append(bucket, e)
					if len(bucket) >= roleBucketScan {
						break
					}
				}
			}
			if slots := s.fillRolesLocked(bucket); slots != nil {
				random := true
				for _, sl := range slots {
					random = random && sl.entry.wing == protocol.QueueWingRandom
				}
				return &roleProposal{wing: wing, diff: head.diff, random: random, started: now, slots: slots, answers: map[string]uint8{}}
			}
		}
	}
	return nil
}

// fillRolesLocked picks players from bucket (in order) for every slot of roleNeed by depth-first search: each player takes one of its queued roles or is skipped. It returns nil when bucket cannot fill the group.
func (s *SocialHub) fillRolesLocked(bucket []*roleEntry) []roleSlot {
	total := roleNeed[0] + roleNeed[1] + roleNeed[2]
	var have [3]int
	picked := make([]roleSlot, 0, total)
	var dfs func(i int) bool
	dfs = func(i int) bool {
		if len(picked) == total {
			return true
		}
		if len(bucket)-i < total-len(picked) {
			return false
		}
		e := bucket[i]
		compatible := true
		for _, sl := range picked {
			if s.blockedEitherLocked(sl.entry.key, e.key) {
				compatible = false
				break
			}
		}
		if compatible {
			for role := uint8(0); role < 3; role++ {
				if e.roles&(1<<role) == 0 || have[role] >= roleNeed[role] {
					continue
				}
				have[role]++
				picked = append(picked, roleSlot{entry: e, role: role})
				if dfs(i + 1) {
					return true
				}
				picked = picked[:len(picked)-1]
				have[role]--
			}
		}
		return dfs(i + 1)
	}
	if !dfs(0) {
		return nil
	}
	return picked
}

// resolveProposalLocked ends proposal pr once every member accepted (the group forms), once anyone declined, or when expired: then the members who accepted go back into the queue with their original queue time, and the members who declined or never answered are locked out for roleDeclineLockout.
func (s *SocialHub) resolveProposalLocked(pr *roleProposal, now time.Time, expired bool) {
	if pr == nil {
		return
	}
	accepted, declined := 0, 0
	for _, sl := range pr.slots {
		switch pr.answers[sl.entry.key] {
		case 1:
			accepted++
		case 2:
			declined++
		}
	}
	if accepted == len(pr.slots) {
		s.formRoleGroupLocked(pr, now)
		return
	}
	if declined == 0 && !expired {
		return
	}
	delete(s.proposals, pr.id)
	for _, sl := range pr.slots {
		k := sl.entry.key
		delete(s.proposalOf, k)
		s.bumpLocked(k)
		// Accepters, and members who had not answered yet when someone else declined, go back to the queue; decliners, and non-answerers once the time ran out, are locked out.
		if a := pr.answers[k]; a == 1 || a == 0 && !expired {
			if _, online := s.online[k]; online {
				s.roleQueue = append(s.roleQueue, sl.entry)
				s.pushChatLocked(k, protocol.ChatMessage{Sender: "地下城查找器", Text: "有队员未确认，你已自动回到队列（保留原排队时间）", System: true})
			}
			continue
		}
		if _, online := s.online[k]; online {
			s.roleLockouts[k] = now.Add(roleDeclineLockout)
			s.pushChatLocked(k, protocol.ChatMessage{Sender: "地下城查找器", Text: fmt.Sprintf("你未确认匹配到的队伍，%d 秒内无法重新排队", int(roleDeclineLockout/time.Second)), System: true})
		}
	}
}

// formRoleGroupLocked turns an accepted proposal into a group: the tank leads when it is in a hub shard (otherwise the first member that is), the members form a real party, and everyone outside the leader's shard is sent there.
func (s *SocialHub) formRoleGroupLocked(pr *roleProposal, now time.Time) {
	delete(s.proposals, pr.id)
	for _, sl := range pr.slots {
		delete(s.proposalOf, sl.entry.key)
		s.roleWaits[sl.role] = append(s.roleWaits[sl.role], now.Sub(sl.entry.since))
		if n := len(s.roleWaits[sl.role]); n > roleWaitSamples {
			s.roleWaits[sl.role] = s.roleWaits[sl.role][n-roleWaitSamples:]
		}
	}
	slots := slices.Clone(pr.slots)
	slices.SortStableFunc(slots, func(a, b roleSlot) int { return int(a.role) - int(b.role) })
	leaderIdx := -1
	for i, sl := range slots {
		if e, ok := s.online[sl.entry.key]; ok && e.world != nil && e.world.shard.role == RoleHub && e.RoomTag != "" {
			leaderIdx = i
			break
		}
	}
	if leaderIdx < 0 {
		// Nobody is in a hub shard any more: the accepters wait for the next group.
		for _, sl := range slots {
			if _, online := s.online[sl.entry.key]; online {
				s.roleQueue = append(s.roleQueue, sl.entry)
			}
			s.bumpLocked(sl.entry.key)
		}
		return
	}
	slots[0], slots[leaderIdx] = slots[leaderIdx], slots[0]
	leader := s.online[slots[0].entry.key]
	g := &roleGroup{leader: slots[0].entry.key, tag: leader.RoomTag, wing: pr.wing, diff: pr.diff, random: pr.random, formed: now, pending: true}
	party := &progression.PartyRegistryRecord{Leader: slots[0].entry.name}
	for i, sl := range slots {
		k := sl.entry.key
		g.keys = append(g.keys, k)
		g.names = append(g.names, sl.entry.name)
		s.roleGroupOf[k] = g.leader
		s.removeFromPartyLocked(k, "")
		if i > 0 {
			party.Members = append(party.Members, progression.PartyRegistryMember{Name: sl.entry.name, Class: sl.entry.class, Level: sl.entry.level})
		}
	}
	s.roleGroups[g.leader] = g
	s.parties[g.leader] = party
	for _, k := range g.keys {
		s.partyOf[k] = g.leader
	}
	s.savePartyLocked(g.leader)
	s.bumpPartyLocked(g.leader)
	for _, sl := range slots[1:] {
		k := sl.entry.key
		if e, ok := s.online[k]; ok && e.world != leader.world {
			s.setTransferLocked(k, g.tag, "匹配成功，正在前往队长 "+party.Leader+" 所在分线")
		}
	}
	s.partyNoticeLocked(g.leader, fmt.Sprintf("全员确认！队伍由 %s 带领，正在集合进入 %s", party.Leader, s.dungeonLabelLocked(g.wing)))
}

// dropRoleGroupLocked forgets the role group led by lk (the party it formed stays).
func (s *SocialHub) dropRoleGroupLocked(lk string) {
	g := s.roleGroups[lk]
	if g == nil {
		return
	}
	delete(s.roleGroups, lk)
	for _, k := range g.keys {
		if s.roleGroupOf[k] == lk {
			delete(s.roleGroupOf, k)
		}
		s.bumpLocked(k)
	}
}

// RoleGroupLaunch is a formed role group whose instance the leader's World should open now.
type RoleGroupLaunch struct {
	Leader  string
	Members []string // display names, leader first
	Wing    uint8
	Diff    uint8
	Random  bool
}

// TakeRoleGroupLaunch returns the role group led by name once its members are all seated in world w (seated reports whether a display name is) or the gather time is over, and marks it launched; ok is false while it should keep waiting.
func (s *SocialHub) TakeRoleGroupLaunch(name string, seated func(string) bool) (RoleGroupLaunch, bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.roleGroups[key]
	if g == nil || !g.pending {
		return RoleGroupLaunch{}, false
	}
	all := true
	for _, n := range g.names {
		if !seated(n) {
			all = false
			break
		}
	}
	if !all && s.clock().Sub(g.formed) < roleGatherTime {
		return RoleGroupLaunch{}, false
	}
	g.pending = false
	out := RoleGroupLaunch{Leader: g.names[0], Members: slices.Clone(g.names), Wing: g.wing, Diff: g.diff, Random: g.random}
	s.dropRoleGroupLocked(key)
	return out, true
}

// roleEstimateLocked is the estimated total wait for a player queued as roles: the shortest average recent wait among its roles (RoleQueueWaitUnknown without data).
func (s *SocialHub) roleEstimateLocked(roles uint8) uint16 {
	best := -1.0
	for role := range 3 {
		samples := s.roleWaits[role]
		if roles&(1<<role) == 0 || len(samples) == 0 {
			continue
		}
		var sum time.Duration
		for _, d := range samples {
			sum += d
		}
		avg := sum.Seconds() / float64(len(samples))
		if best < 0 || avg < best {
			best = avg
		}
	}
	if best < 0 {
		return protocol.RoleQueueWaitUnknown
	}
	return uint16(min(math.Round(best), float64(protocol.RoleQueueWaitUnknown-1)))
}

// RoleQueueStatus returns name's role finder state for the client (ok is false when name is neither queued, matched, locked out nor gathering).
func (s *SocialHub) RoleQueueStatus(name string) (protocol.RoleQueueView, bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	var v protocol.RoleQueueView
	if until, ok := s.roleLockouts[key]; ok && now.Before(until) {
		v.LockoutSec = uint16(math.Ceil(until.Sub(now).Seconds()))
	}
	if id, ok := s.proposalOf[key]; ok && s.proposals[id] != nil {
		pr := s.proposals[id]
		v.State = protocol.RoleQueueProposal
		v.Wing, v.Difficulty, v.Random = pr.wing, pr.diff, pr.random
		v.ProposalSize = uint8(len(pr.slots))
		v.ProposalLeft = uint8(max(0, math.Ceil((roleProposalTime - now.Sub(pr.started)).Seconds())))
		for _, sl := range pr.slots {
			if pr.answers[sl.entry.key] == 1 {
				v.ProposalAccept++
			}
			if sl.entry.key == key {
				v.AssignedRole, v.Roles = sl.role, sl.entry.roles
				v.MyAnswer = pr.answers[key]
				v.WaitedSec = uint16(min(now.Sub(sl.entry.since).Seconds(), math.MaxUint16))
			}
		}
		return v, true
	}
	if lk, ok := s.roleGroupOf[key]; ok && s.roleGroups[lk] != nil {
		g := s.roleGroups[lk]
		v.State = protocol.RoleQueueForming
		v.Wing, v.Difficulty, v.Random = g.wing, g.diff, g.random
		v.ProposalSize, v.ProposalAccept, v.MyAnswer = uint8(len(g.keys)), uint8(len(g.keys)), 1
		return v, true
	}
	for _, e := range s.roleQueue {
		if e.key != key {
			continue
		}
		v.State, v.Roles, v.Wing, v.Difficulty, v.Random = protocol.RoleQueueQueued, e.roles, e.wing, e.diff, e.wing == protocol.QueueWingRandom
		v.WaitedSec = uint16(min(now.Sub(e.since).Seconds(), math.MaxUint16))
		v.EstWaitSec = s.roleEstimateLocked(e.roles)
		for _, o := range s.roleQueue {
			if o.diff != e.diff || (o.wing != e.wing && o.wing != protocol.QueueWingRandom && e.wing != protocol.QueueWingRandom) {
				continue
			}
			for role := range 3 {
				if o.roles&(1<<role) != 0 {
					v.Queued[role]++
				}
			}
		}
		return v, true
	}
	return v, v.LockoutSec > 0
}

// roleQueueView is p's role finder view.
func (w *World) roleQueueView(p *playerState) (protocol.RoleQueueView, bool) {
	return w.social().RoleQueueStatus(p.name)
}

// handleRoleQueueCmd applies a role finder command of p.
func (w *World) handleRoleQueueCmd(p *playerState, c protocol.SocialCmd) (string, error) {
	hub := w.social()
	switch c.Op {
	case protocol.SocialOpRoleQueueJoin:
		if w.shard.role != RoleHub {
			return "", fmt.Errorf("真人匹配只能在野外分线排队")
		}
		wing, diff, roles := protocol.UnpackRoleQueueJoin(c.A)
		if err := hub.RoleQueueJoin(p.name, p.classIdx, uint16(max(1, p.profile.Level)), roles, wing, diff); err != nil {
			return "", err
		}
		return "已加入真人匹配队列", nil
	case protocol.SocialOpRoleQueueLeave:
		hub.RoleQueueLeave(p.name)
		return "已离开真人匹配队列", nil
	case protocol.SocialOpRoleQueueAnswer:
		if err := hub.RoleQueueAnswer(p.name, c.A != 0); err != nil {
			return "", err
		}
		if c.A != 0 {
			return "已确认匹配队伍", nil
		}
		return fmt.Sprintf("已拒绝匹配队伍（%d 秒内无法重新排队）", int(roleDeclineLockout/time.Second)), nil
	}
	return "", fmt.Errorf("未知的匹配操作")
}

// stepRoleGroups opens a fresh instance for every role group led from this hub shard once its members arrived (or the gather time ran out).
func (w *World) stepRoleGroups() {
	if w.shard.role != RoleHub {
		return
	}
	hub := w.social()
	for _, leader := range w.humans() {
		launch, ok := hub.TakeRoleGroupLaunch(leader.name, w.humanSeated)
		if !ok {
			continue
		}
		spec := InstanceSpec{Wing: launch.Wing % data.FivePlayerWingCount, Difficulty: launch.Diff % data.DifficultyCount, ForceFiveMan: true, Random: launch.Random, Leader: leader.name}
		t := ShardTransfer{Kind: protocol.ZoneTransferToInstance}
		timeout := w.secToTicks(transferTimeoutSec)
		notice := "正在进入副本：" + w.bundle.EncounterByIndex(spec.Wing).Name
		for _, name := range launch.Members {
			q := w.humanByName(name)
			if q == nil || q.shard.transferTicks > 0 {
				continue
			}
			q.shard.transferTicks = timeout
			spec.Members = append(spec.Members, q.name)
			t.Peers = append(t.Peers, q.peerID)
			w.markProfileDirty(q.peerID, notice)
		}
		if len(t.Peers) == 0 {
			continue
		}
		t.Spec = spec
		w.shard.transfers = append(w.shard.transfers, t)
	}
}
