package sim

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Party loot rules (progression.PartyLoot*): with need/greed, every uncommon-or-better drop of an open-world monster or a dungeon trash pack goes to a roll among the party members in this room near the kill instead of to the player who rolled it. Each member answers need, greed or pass within protocol.LootRollTimeoutSec; a member who does not answer passes. Need is allowed only for an item the member can use (progression.Profile.CanNeedItem). Need beats greed; among the players who chose the best choice the highest d100 wins, and a tie re-rolls among the tied players (after lootRollMaxRerolls tied re-rolls the lowest PeerID wins). When everyone passes the item drops on the ground free for anyone to pick up. Boss and World Boss loot stays personal.
const (
	// lootRollMinRarity is the lowest rarity tier (progression.ItemRarityTier: 1 = uncommon) that is rolled for; commoner drops stay personal.
	lootRollMinRarity = 1
	// lootRollRange is how close (meters) to the drop a party member must be to take part in its roll: the kill credit range.
	lootRollRange = wildKillCreditRange
	// lootRollMaxRerolls bounds the tie re-rolls before the lowest PeerID among the tied players wins.
	lootRollMaxRerolls = 8
	// maxOpenLootRolls caps the rolls open in one room; past it new drops stay personal.
	maxOpenLootRolls = 32
)

// lootRoll is one open need/greed roll.
type lootRoll struct {
	id       uint16
	itemID   string
	count    int
	x, z     float32
	deadline uint64 // tick at which unanswered members pass
	members  []lootRollMember
}

// lootRollMember is one party member taking part in a roll.
type lootRollMember struct {
	peer    netplay.PeerID
	name    string
	canNeed bool
	choice  uint8 // protocol.LootChoice*
}

// lootRollEntry is one member's final answer and d100 roll when a roll resolves.
type lootRollEntry struct {
	peer   netplay.PeerID
	name   string
	choice uint8
	roll   int
}

// ---- party registry loot rule ----

// PartyLootMode returns the loot rule of name's registered player party, and whether name is in one.
func (s *SocialHub) PartyLootMode(name string) (mode uint8, inParty bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[progression.CanonicalName(name)]
	if !ok || s.parties[lk] == nil {
		return progression.PartyLootPersonal, false
	}
	return progression.NormalizePartyLootMode(s.parties[lk].LootMode), true
}

// errNotPartyLeader refuses a loot rule change by a member who does not lead the party.
var errNotPartyLeader = protocol.ReasonError(protocol.ReasonDomainParty, protocol.PartyFailNotLeader)

// SetPartyLootMode sets the loot rule of the party leader leads, persists it and resyncs every member. Only the leader may change it.
func (s *SocialHub) SetPartyLootMode(leader string, mode uint8) error {
	key := progression.CanonicalName(leader)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[key]
	if !ok || s.parties[lk] == nil {
		return protocol.ReasonError(protocol.ReasonDomainParty, protocol.PartyFailNotInParty)
	}
	if lk != key {
		return errNotPartyLeader
	}
	s.parties[lk].LootMode = progression.NormalizePartyLootMode(mode)
	s.savePartyLocked(lk)
	s.bumpPartyLocked(lk)
	return nil
}

// partyLootModeOf is the loot rule that governs p's drops: its registered party's rule, or personal loot outside a party.
func (w *World) partyLootModeOf(p *playerState) uint8 {
	mode, _ := w.social().PartyLootMode(p.name)
	return mode
}

// cyclePartyLootMode switches p's party between personal loot and need/greed when p leads the party (or has no registered party, which only affects its own AI-companion party label), announces the new rule to the party, and returns p's notice.
func (w *World) cyclePartyLootMode(p *playerState) string {
	if p.profile == nil {
		return ""
	}
	cur, inParty := w.social().PartyLootMode(p.name)
	if !inParty {
		mode := p.profile.CyclePartyLootMode()
		return protocol.Noticef("拾取模式：%s", lootModeNotice(mode))
	}
	next := (cur + 1) % progression.PartyLootModes
	if err := w.social().SetPartyLootMode(p.name, next); err != nil {
		return refusalNotice(protocol.ReasonDomainParty, protocol.PartyFailRefused, err)
	}
	p.profile.Party.LootMode = next
	for _, q := range w.lootPartyHere(p) {
		if q != p {
			w.pushDirectChat(q.peerID, protocol.ChatMessage{Sender: "System", Channel: protocol.ChatChannelParty, System: true, Text: protocol.Noticef("%s 将队伍拾取方式改为：%s", p.name, lootModeNotice(next))})
			w.markProfileDirty(q.peerID, protocol.Noticef("拾取模式：%s", lootModeNotice(next)))
		}
	}
	return protocol.Noticef("拾取模式：%s", lootModeNotice(next))
}

// lootModeNotice names a loot rule (a nested notice the client localizes).
func lootModeNotice(mode uint8) string {
	if progression.NormalizePartyLootMode(mode) == progression.PartyLootNeedGreed {
		return protocol.Noticef("需求优先（需求/贪婪/放弃掷骰）")
	}
	return protocol.Noticef("个人拾取")
}

// lootPartyHere returns p and the human members of p's party seated in this room, in PeerID order.
func (w *World) lootPartyHere(p *playerState) []*playerState {
	out := []*playerState{p}
	for _, q := range w.humans() {
		if q != p && q.profile != nil && inSameParty(p, q) {
			out = append(out, q)
		}
	}
	slices.SortFunc(out, func(a, b *playerState) int { return int(a.peerID) - int(b.peerID) })
	return out
}

// ---- opening rolls ----

// spawnKillDrop places one drop of an open-world kill for owner: under need/greed an eligible item goes to a party roll (its gold still drops for owner), otherwise the whole drop lands on the ground owned by owner.
func (w *World) spawnKillDrop(owner *playerState, x, z float32, itemID string, count, gold uint16) {
	if itemID != "" && w.offerPartyLoot(owner, itemID, int(count), x, z) {
		if gold > 0 {
			w.SpawnLootDrop(x, z, "", 0, gold, owner.peerID)
		}
		return
	}
	w.SpawnLootDrop(x, z, itemID, count, gold, owner.peerID)
}

// rollTrashLoot rolls a dungeon trash add's loot table for p; under need/greed each eligible drop goes to a party roll instead of p's bag.
func (w *World) rollTrashLoot(p *playerState, table string) ([]string, error) {
	var rolled []string
	drops, err := p.profile.RollTrashLootWith(table, func(itemID string, count int) bool {
		if w.offerPartyLoot(p, itemID, count, p.x, p.z) {
			rolled = append(rolled, itemID)
			return true
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(drops))
	for _, d := range drops {
		label := fmt.Sprintf("%s×%d", w.itemName(d.Item), d.Count)
		if i := slices.Index(rolled, d.Item); i >= 0 {
			rolled = slices.Delete(rolled, i, i+1)
			label += "（队伍掷骰）"
		}
		names = append(names, label)
	}
	return names, nil
}

// offerPartyLoot opens a need/greed roll for count of itemID dropped at (x, z) by a kill owner took part in, when owner's party uses need/greed, the item is uncommon or better, and at least one other party member is in this room within lootRollRange. It reports whether the roll took the item; otherwise the caller delivers it as personal loot.
func (w *World) offerPartyLoot(owner *playerState, itemID string, count int, x, z float32) bool {
	if owner == nil || owner.isBot || owner.profile == nil || count <= 0 || itemID == "" {
		return false
	}
	if w.partyLootModeOf(owner) != progression.PartyLootNeedGreed {
		return false
	}
	if progression.ItemRarityTier(w.bundle, itemID) < lootRollMinRarity || len(w.lootRolls) >= maxOpenLootRolls {
		return false
	}
	var members []lootRollMember
	for _, q := range w.lootPartyHere(owner) {
		if math.Hypot(float64(q.x-x), float64(q.z-z)) > lootRollRange {
			continue
		}
		members = append(members, lootRollMember{peer: q.peerID, name: q.name, canNeed: q.profile.CanNeedItem(itemID)})
	}
	if len(members) < 2 {
		return false
	}
	w.nextLootRollID++
	if w.nextLootRollID == 0 || w.nextLootRollID > math.MaxUint16 {
		w.nextLootRollID = 1
	}
	r := &lootRoll{
		id:       uint16(w.nextLootRollID),
		itemID:   itemID,
		count:    count,
		x:        x,
		z:        z,
		deadline: w.tick + uint64(w.secToTicks(protocol.LootRollTimeoutSec)),
		members:  members,
	}
	w.lootRolls = append(w.lootRolls, r)
	line := protocol.Noticef("战利品掷骰：%s ×%d（%d 秒内选择需求/贪婪/放弃）", itemID, count, protocol.LootRollTimeoutSec)
	for _, m := range members {
		w.pushDirectChat(m.peer, protocol.ChatMessage{Sender: "System", Channel: protocol.ChatChannelParty, System: true, Text: line})
		w.markProfileNotice(m.peer, line)
	}
	return true
}

// ---- answering and resolving ----

// handleLootRollCommand records p's choice (Arg) on the open roll Ref.
func (w *World) handleLootRollCommand(p *playerState, cmd protocol.Command) {
	if err := w.AnswerLootRoll(p.peerID, cmd.Ref, cmd.Arg); err != nil {
		w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainLootRoll, protocol.LootRollFailGeneric, err))
		return
	}
	w.markProfileDirty(p.peerID, "")
}

// AnswerLootRoll records peer's need/greed/pass choice on open roll id. Need on an item peer cannot use is refused, as is a second answer. The roll resolves at once when every member answered. Refusals are loot roll reason errors (protocol.ReasonDomainLootRoll).
func (w *World) AnswerLootRoll(peer netplay.PeerID, id uint16, choice uint8) error {
	if choice == protocol.LootChoiceNone || choice >= protocol.LootChoiceCount {
		return protocol.ReasonError(protocol.ReasonDomainLootRoll, protocol.LootRollFailBadChoice)
	}
	i := slices.IndexFunc(w.lootRolls, func(r *lootRoll) bool { return r.id == id })
	if i < 0 {
		return protocol.ReasonError(protocol.ReasonDomainLootRoll, protocol.LootRollFailEnded)
	}
	r := w.lootRolls[i]
	mi := slices.IndexFunc(r.members, func(m lootRollMember) bool { return m.peer == peer })
	if mi < 0 {
		return protocol.ReasonError(protocol.ReasonDomainLootRoll, protocol.LootRollFailNotMember)
	}
	m := &r.members[mi]
	if m.choice != protocol.LootChoiceNone {
		return protocol.ReasonError(protocol.ReasonDomainLootRoll, protocol.LootRollFailAnswered)
	}
	if choice == protocol.LootChoiceNeed && !m.canNeed {
		return protocol.ReasonError(protocol.ReasonDomainLootRoll, protocol.LootRollFailNeedClass)
	}
	m.choice = choice
	for _, mm := range r.members {
		if mm.choice == protocol.LootChoiceNone {
			return nil
		}
	}
	w.resolveLootRoll(i)
	return nil
}

// stepLootRolls resolves every roll whose time ran out; unanswered members pass.
func (w *World) stepLootRolls() {
	for i := 0; i < len(w.lootRolls); {
		if w.tick < w.lootRolls[i].deadline {
			i++
			continue
		}
		w.resolveLootRoll(i)
	}
}

// resolveAbandonedLootRolls resolves at once every open roll none of whose members is still seated in this room: nobody is left to answer it, and the room may be torn down before its deadline. RemovePlayer calls it after a player leaves, so the last member leaving (including every player leaving when the room stops) settles the roll and a member who answered need or greed gets its item by mail.
func (w *World) resolveAbandonedLootRolls() {
	for i := 0; i < len(w.lootRolls); {
		present := slices.ContainsFunc(w.lootRolls[i].members, func(m lootRollMember) bool {
			q := w.players[m.peer]
			return q != nil && q.name == m.name
		})
		if present {
			i++
			continue
		}
		w.resolveLootRoll(i)
	}
}

// pickLootWinner returns the index in entries of the roll's winner, or -1 when everyone passed. Need beats greed; among the players who chose the best choice the highest roll wins. Tied players re-roll with reroll (each gets a fresh d100 through it) up to lootRollMaxRerolls times, after which the lowest PeerID among them wins. It updates the winning entry's roll to the roll that decided it.
func pickLootWinner(entries []lootRollEntry, reroll func() int) int {
	best := protocol.LootChoicePass
	for _, e := range entries {
		if e.choice == protocol.LootChoiceNeed || (e.choice == protocol.LootChoiceGreed && best == protocol.LootChoicePass) {
			best = e.choice
		}
	}
	if best == protocol.LootChoicePass {
		return -1
	}
	var tied []int
	for i, e := range entries {
		if e.choice == best {
			tied = append(tied, i)
		}
	}
	for attempt := 0; ; attempt++ {
		top := -1
		var leaders []int
		for _, i := range tied {
			switch {
			case entries[i].roll > top:
				top = entries[i].roll
				leaders = append(leaders[:0], i)
			case entries[i].roll == top:
				leaders = append(leaders, i)
			}
		}
		if len(leaders) == 1 {
			return leaders[0]
		}
		if attempt >= lootRollMaxRerolls {
			return slices.MinFunc(leaders, func(a, b int) int { return int(entries[a].peer) - int(entries[b].peer) })
		}
		tied = leaders
		for _, i := range tied {
			entries[i].roll = reroll()
		}
	}
}

// resolveLootRoll settles open roll i: it rolls d100 for each member who chose need or greed, picks the winner (pickLootWinner), hands the item over (or drops it on the ground for anyone when everyone passed), and announces the result to every member in party chat and in their roll results.
func (w *World) resolveLootRoll(i int) {
	r := w.lootRolls[i]
	w.lootRolls = slices.Delete(w.lootRolls, i, i+1)
	entries := make([]lootRollEntry, 0, len(r.members))
	for _, m := range r.members {
		e := lootRollEntry{peer: m.peer, name: m.name, choice: m.choice}
		if e.choice == protocol.LootChoiceNone {
			// A member who did not answer in time passes. A member who answered need or greed and then left the room keeps its answer: if it wins, deliverRolledLoot mails the item to it.
			e.choice = protocol.LootChoicePass
		}
		if e.choice != protocol.LootChoicePass {
			e.roll = w.nextRoll(100)
		}
		entries = append(entries, e)
	}
	win := pickLootWinner(entries, func() int { return w.nextRoll(100) })
	res := protocol.LootRollResult{ID: r.id, ItemID: r.itemID, Count: uint16(min(r.count, math.MaxUint16)), Choice: protocol.LootChoicePass}
	var line string
	if win < 0 {
		// Everyone passed: the item drops for anyone to pick up.
		w.SpawnLootDrop(r.x, r.z, r.itemID, res.Count, 0, 0)
		line = protocol.Noticef("所有人放弃了 %s ×%d，物品已掉落在地面，任何人均可拾取", r.itemID, r.count)
	} else {
		e := entries[win]
		res.Winner, res.Choice, res.Roll = e.name, e.choice, uint8(e.roll)
		w.deliverRolledLoot(e.peer, e.name, r.itemID, r.count)
		line = protocol.Noticef("%s 以%s %d 点赢得 %s ×%d", e.name, lootChoiceNotice(e.choice), e.roll, r.itemID, r.count)
	}
	// Each member's own answer follows as far as the line has room; the loot roll panel lists every roll in full (LootRollResult).
	parts := []string{line}
	for _, e := range entries {
		if e.choice == protocol.LootChoicePass {
			parts = append(parts, protocol.Noticef("%s 放弃", e.name))
		} else {
			parts = append(parts, protocol.Noticef("%s %s %d 点", e.name, lootChoiceNotice(e.choice), e.roll))
		}
	}
	line = protocol.JoinNotices(parts...)
	for _, m := range r.members {
		q := w.players[m.peer]
		if q == nil {
			continue
		}
		w.pushDirectChat(m.peer, protocol.ChatMessage{Sender: "System", Channel: protocol.ChatChannelParty, System: true, Text: line})
		q.lootResults = append(q.lootResults, res)
		if n := len(q.lootResults); n > protocol.MaxLootRollResults {
			q.lootResults = slices.Delete(q.lootResults, 0, n-protocol.MaxLootRollResults)
		}
		w.markProfileDirty(m.peer, "")
	}
}

// deliverRolledLoot gives the roll's item to the winner: into its bag (warehouse, mailbox) when it is still in this room, by mail wherever it is otherwise.
func (w *World) deliverRolledLoot(peer netplay.PeerID, name, itemID string, count int) {
	if q := w.players[peer]; q != nil && q.profile != nil && q.name == name {
		q.profile.GrantRolledLoot(itemID, count)
		w.applyProfileStats(q, false)
		w.persistProfileSoon(q)
		return
	}
	letter := progression.MailRecord{Sender: "队伍拾取", Subject: "需求/贪婪战利品", Body: "你在队伍掷骰中赢得的战利品已寄到邮箱。", Items: []progression.MailItem{{ItemID: itemID, Count: uint16(min(count, math.MaxUint16))}}}
	alert := w.lostReturnAlert(name, letter)
	if err := w.deliverMailWith(name, letter, mailDelivery{force: true, onOffline: func(err error) {
		if err != nil {
			alert(err)
		}
	}}); err != nil {
		alert(err)
	}
}

// lootChoiceNotice names a roll choice in party chat (a nested notice the client localizes).
func lootChoiceNotice(choice uint8) string {
	switch choice {
	case protocol.LootChoiceNeed:
		return protocol.Noticef("需求")
	case protocol.LootChoiceGreed:
		return protocol.Noticef("贪婪")
	default:
		return protocol.Noticef("放弃")
	}
}

// lootRollViews returns the open rolls p takes part in, with whether p may need and its answer so far.
func (w *World) lootRollViews(p *playerState) []protocol.LootRollView {
	var out []protocol.LootRollView
	for _, r := range w.lootRolls {
		for _, m := range r.members {
			if m.peer != p.peerID {
				continue
			}
			left := 0
			if r.deadline > w.tick {
				left = int(math.Ceil(float64(r.deadline-w.tick) / float64(max(1, w.tickRate))))
			}
			out = append(out, protocol.LootRollView{ID: r.id, ItemID: r.itemID, Count: uint16(min(r.count, math.MaxUint16)), CanNeed: m.canNeed, MyChoice: m.choice, SecondsLeft: uint8(min(left, math.MaxUint8))})
		}
	}
	return out
}

// LootRollsFor returns the open rolls and recent results peer sees (the ExtTagLootRolls payload).
func (w *World) LootRollsFor(peer netplay.PeerID) protocol.LootRolls {
	p := w.players[peer]
	if p == nil {
		return protocol.LootRolls{}
	}
	return protocol.LootRolls{Open: w.lootRollViews(p), Results: slices.Clone(p.lootResults)}
}

// appendLootRollExt adds p's open rolls and recent results to its profile update.
func (w *World) appendLootRollExt(p *playerState, ext []protocol.ExtField) []protocol.ExtField {
	v := w.LootRollsFor(p.peerID)
	if len(v.Open) == 0 && len(v.Results) == 0 {
		return ext
	}
	return protocol.ExtSet(ext, protocol.ExtTagLootRolls, protocol.AppendLootRolls(nil, v))
}
