package sim

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
)

const (
	// pvpDefeatHP is the health a defeated PvP fighter is left on: duels, arenas and battlegrounds are never lethal.
	pvpDefeatHP = 1.0
	// pvpMaxSeconds ends a fight that drags on: the side with more remaining health wins.
	pvpMaxSeconds = 180
	// pvpTargetRange is the auto-target range for single-target attacks against an opponent.
	pvpTargetRange = 14.0
	// practiceBotPrefix labels practice opponents as AI bots on every client.
	practiceBotPrefix  = "AI 陪练·"
	practiceCampPrefix = "practice-"
	// Practice bots get IDs from their own range below PetEntityBase: they are appended to and removed from w.wildMobs, so an index-derived wildMobEntityBase ID could collide with a later bot (findAliveWildMob falls back to a scan for them).
	practiceBotEntityBase uint32 = 40000
	practiceBotEntitySpan        = 10000
)

// pvpFight is one PvP fight running in this World: a consented duel, a matched arena or battleground, or a labelled practice match against AI bots (practice bots are temporary wild monsters fought with the normal combat pipeline).
type pvpFight struct {
	matchID  uint32
	kind     progression.PvPKind
	teams    [2][]netplay.PeerID
	ratings  map[netplay.PeerID]uint16
	names    map[netplay.PeerID]string
	defeated map[netplay.PeerID]bool
	bots     []uint32
	endTick  uint64
}

func (f *pvpFight) practice() bool {
	return f.kind == progression.PvPPracticeArena || f.kind == progression.PvPPracticeBattleground
}

func (f *pvpFight) teamOf(peer netplay.PeerID) int {
	for t, team := range f.teams {
		for _, id := range team {
			if id == peer {
				return t
			}
		}
	}
	return -1
}

func pvpKindLabel(k progression.PvPKind) string {
	switch k {
	case progression.PvPArena:
		return "1v1 竞技场"
	case progression.PvPArena2v2:
		return "2v2 竞技场"
	case progression.PvPBattleground:
		return "2v2 战场"
	case progression.PvPPracticeArena:
		return "AI 陪练竞技场"
	case progression.PvPPracticeBattleground:
		return "AI 陪练战场"
	default:
		return "切磋"
	}
}

// pvpScratchSheet is a throwaway target sheet for PvP casts: ability.Caster applies its target effects there, and the real hit reaches the opponent through damagePlayerFrom (dodge, shields, damage_taken).
func (w *World) pvpScratchSheet() *stats.Sheet {
	sh, err := newCombatSheet(1e9, 0, 0)
	if err != nil {
		return nil
	}
	return sh
}

// pvpOpponents returns the live, undefeated opponents of p in its current fight.
func (w *World) pvpOpponents(p *playerState) []*playerState {
	f := p.soc.fight
	if f == nil || f.defeated[p.peerID] || w.zone != protocol.ZoneHub {
		return nil
	}
	t := f.teamOf(p.peerID)
	if t < 0 {
		return nil
	}
	var out []*playerState
	for _, id := range f.teams[1-t] {
		if o := w.players[id]; o != nil && !f.defeated[id] && o.sheet.Value("health") > 0 {
			out = append(out, o)
		}
	}
	return out
}

// isPvPOpponentTarget reports whether p's current target is one of its live PvP opponents.
func (w *World) isPvPOpponentTarget(p *playerState) bool {
	if p.soc.fight == nil || p.targetID == 0 {
		return false
	}
	for _, o := range w.pvpOpponents(p) {
		if uint32(o.peerID) == p.targetID {
			return true
		}
	}
	return false
}

// pvpTarget picks p's opponent for a single-target attack: the targeted opponent when in range, otherwise the nearest one within rng, unless p deliberately targeted a live monster (an auto-picked nearby mob does not take priority over the opponent).
func (w *World) pvpTarget(p *playerState, rng float64) *playerState {
	opps := w.pvpOpponents(p)
	if len(opps) == 0 {
		return nil
	}
	if rng <= 0 {
		rng = pvpTargetRange
	}
	for _, o := range opps {
		if uint32(o.peerID) == p.targetID && math.Hypot(float64(o.x-p.x), float64(o.z-p.z)) <= rng {
			return o
		}
	}
	if !p.targetAuto && w.findAliveWildMob(p.targetID) != nil {
		return nil
	}
	var best *playerState
	bestD := rng
	for _, o := range opps {
		if d := math.Hypot(float64(o.x-p.x), float64(o.z-p.z)); d <= bestD {
			best, bestD = o, d
		}
	}
	return best
}

// pvpLockedTarget returns the opponent p's current cast was aimed at (tryCastSlot records it in castPvPTarget), if that opponent is still a live one.
func (w *World) pvpLockedTarget(p *playerState) *playerState {
	if p.castPvPTarget == 0 {
		return nil
	}
	for _, o := range w.pvpOpponents(p) {
		if o.peerID == p.castPvPTarget {
			return o
		}
	}
	return nil
}

// pvpMaxHitPct is the PvP anti-burst modifier: no single PvP hit takes more than this share of the victim's max health, after the victim's damage taken modifiers.
const pvpMaxHitPct = 0.40

// inSanctuaryTown reports whether p stands inside the Sanctuary Town safe zone.
func inSanctuaryTown(p *playerState) bool {
	return p.x*p.x+p.z*p.z < world.TownSafeRadius*world.TownSafeRadius
}

// pvpHitCap returns the largest raw hit (before the victim's damage_taken, which damagePlayerFrom applies) that keeps the final damage within pvpMaxHitPct of victim's max health.
func pvpHitCap(victim *playerState) float64 {
	limit := math.Floor(victim.maxHealth * pvpMaxHitPct)
	if mult := victim.sheet.Value("damage_taken"); mult > 0 {
		return limit / mult
	}
	return limit
}

// resolvePvPHit applies one authoritative PvP hit from attacker to victim with the normal damage formula (power, rank, combo, crit) and the victim's dodge, shields and damage_taken, capped at pvpMaxHitPct of the victim's max health so nobody can be one-shot. Duels never land inside Sanctuary Town.
func (w *World) resolvePvPHit(attacker, victim *playerState, base, rankMult, comboMult float64, guaranteedCrit bool, label string) bool {
	if f := victim.soc.fight; f != nil && f.kind == progression.PvPDuel && (inSanctuaryTown(attacker) || inSanctuaryTown(victim)) {
		w.emitCastFail(attacker, protocol.CastFailSafeZone)
		return false
	}
	est, isCrit := w.applyScaledDamage(attacker, w.pvpScratchSheet(), base, rankMult, comboMult, false, guaranteedCrit, 0)
	if est <= 0 {
		return false
	}
	raw := math.Min(float64(est), pvpHitCap(victim))
	kind := protocol.EventCastHit
	if isCrit {
		kind = protocol.EventCritHit
	}
	w.emitEvent(protocol.CombatEvent{Kind: kind, SourcePeer: uint32(attacker.peerID), TargetID: uint32(victim.peerID), FromX: attacker.x, FromZ: attacker.z, ToX: victim.x, ToZ: victim.z, Value: int32(math.Round(raw)), Label: label})
	w.damagePlayerFrom(victim, raw, attacker.x, attacker.z, label)
	w.checkPvPDefeat(victim)
	return true
}

// pvpAoEHits hits every opponent of p within rad of (cx, cz) with an AoE / Burst skill.
func (w *World) pvpAoEHits(p *playerState, base, rankMult float64, cx, cz float32, rad float64, label string) {
	if base <= 0 {
		return
	}
	for _, o := range w.pvpOpponents(p) {
		if math.Hypot(float64(o.x-cx), float64(o.z-cz)) <= rad {
			w.resolvePvPHit(p, o, base, rankMult, 1.0, false, label)
		}
	}
}

// checkPvPDefeat marks a fighter knocked down to the non-lethal floor as defeated and ends the fight when a side has nobody left.
func (w *World) checkPvPDefeat(victim *playerState) {
	f := victim.soc.fight
	if f == nil || f.defeated[victim.peerID] {
		return
	}
	if victim.sheet.Value("health") > pvpDefeatHP {
		return
	}
	_ = victim.sheet.SetBase("health", pvpDefeatHP)
	f.defeated[victim.peerID] = true
	w.emitEvent(protocol.CombatEvent{Kind: protocol.EventPhaseChange, TargetID: uint32(victim.peerID), ToX: victim.x, ToZ: victim.z, Label: victim.name + " 被击败"})
	t := f.teamOf(victim.peerID)
	for _, id := range f.teams[t] {
		if !f.defeated[id] {
			return
		}
	}
	w.finishPvPFight(f, 1-t)
}

// pvpEntryBlock reports why p cannot enter a PvP fight right now, or "" when it can. A fight starts every fighter at full health and mana, so a dead player or one still in combat must not be able to start one as a free revive or heal.
func pvpEntryBlock(p *playerState) string {
	if p.sheet.Value("health") <= 0 || p.respawnTicks > 0 {
		return "阵亡状态无法开始 PvP 对局"
	}
	if p.combatTicks > 0 {
		return "战斗中无法开始 PvP 对局，请先脱离战斗"
	}
	return ""
}

// startPvPFight seats the players of teams into a new fight. Callers check pvpEntryBlock for every fighter first.
func (w *World) startPvPFight(kind progression.PvPKind, matchID uint32, teams [2][]*playerState) *pvpFight {
	f := &pvpFight{
		matchID:  matchID,
		kind:     kind,
		ratings:  make(map[netplay.PeerID]uint16),
		names:    make(map[netplay.PeerID]string),
		defeated: make(map[netplay.PeerID]bool),
		endTick:  w.tick + uint64(w.secToTicks(pvpMaxSeconds)),
	}
	for t, team := range teams {
		for _, p := range team {
			f.teams[t] = append(f.teams[t], p.peerID)
			f.names[p.peerID] = p.name
			p.profile.EnsureRealmInitialized()
			p.profile.EnsurePvPSeason(w.now())
			f.ratings[p.peerID] = p.profile.Realm.ArenaRating
			p.soc.fight = f
			p.soc.duelFrom = 0
			// Both sides start the fight at full health and mana; every fighter is alive and out of combat (pvpEntryBlock).
			_ = p.sheet.SetBase("health", p.maxHealth)
			_ = p.sheet.SetBase("mana", p.maxMana)
			w.markProfileDirty(p.peerID, fmt.Sprintf("%s开始！击败对手即可获胜（非致命）", pvpKindLabel(kind)))
		}
	}
	w.soc.fights = append(w.soc.fights, f)
	return f
}

func (w *World) pvpTeamLabel(f *pvpFight, t int) string {
	if f.practice() && t == 1 {
		return "AI 陪练机器人"
	}
	names := make([]string, 0, len(f.teams[t]))
	for _, id := range f.teams[t] {
		names = append(names, f.names[id])
	}
	return strings.Join(names, "、")
}

func (f *pvpFight) avgRating(t int) uint16 {
	if len(f.teams[t]) == 0 {
		return 1200
	}
	sum := 0
	for _, id := range f.teams[t] {
		sum += int(f.ratings[id])
	}
	return uint16(sum / len(f.teams[t]))
}

// finishPvPFight pays out a fight won by team winner: rating, honor and gold go through RecordPvPResult, which caps daily rewards.
func (w *World) finishPvPFight(f *pvpFight, winner int) {
	for i, other := range w.soc.fights {
		if other == f {
			w.soc.fights = append(w.soc.fights[:i], w.soc.fights[i+1:]...)
			break
		}
	}
	for t, team := range f.teams {
		for _, id := range team {
			p := w.players[id]
			if p == nil || p.soc.fight != f {
				continue
			}
			p.soc.fight = nil
			if p.profile == nil {
				continue
			}
			if p.ac.afk {
				// A player flagged away from keyboard (StepAFK) earns no rating, honor, gold or reputation from the fight.
				notice := "你处于暂离状态，本场 PvP 不计奖励"
				w.markProfileDirty(p.peerID, notice)
				w.pushDirectChat(p.peerID, protocol.ChatMessage{Sender: "荣耀殿堂", Text: notice, System: true})
				continue
			}
			won := t == winner
			_, honor, summary := p.profile.RecordPvPResultAt(w.now(), f.kind, won, f.avgRating(1-t), w.pvpTeamLabel(f, 1-t))
			// Faction reputation follows the same daily reward cap as honor, so capped fights cannot farm it.
			if won && honor > 0 && f.kind.Rated() {
				p.profile.AddFactionRep(0, 40)
			}
			if won && honor > 0 && f.kind == progression.PvPBattleground {
				p.profile.AddFactionRep(0, 60)
				p.profile.AddFactionRep(2, 40)
			}
			// Lift a fighter knocked to the non-lethal floor back to 30%, but never raise a player who actually died (a practice player killed by a bot or a monster): the dead go through the normal graveyard respawn.
			if hp := p.sheet.Value("health"); hp > 0 && hp < p.maxHealth*0.3 {
				_ = p.sheet.SetBase("health", p.maxHealth*0.3)
			}
			p.profile.EvaluateAchievements()
			w.applyProfileStats(p, false)
			w.persistProfileSoon(p)
			w.markProfileDirty(p.peerID, summary)
			w.pushDirectChat(p.peerID, protocol.ChatMessage{Sender: "荣耀殿堂", Text: summary, System: true})
		}
	}
	w.removePracticeBots(f)
	if f.matchID != 0 {
		w.social().FinishPvPMatch(f.matchID)
	}
}

// abandonPvPFight ends p's fight as a loss for p's side when p leaves the room.
func (w *World) abandonPvPFight(p *playerState) {
	f := p.soc.fight
	if f == nil {
		return
	}
	f.defeated[p.peerID] = true
	t := f.teamOf(p.peerID)
	// The leaver takes the loss now (rating, losses, streak): finishPvPFight only pays players still in the fight, so leaving a losing match must not protect the leaver's record. The caller (RemovePlayer) saves the profile right after.
	p.soc.fight = nil
	if p.profile != nil {
		_, _, _ = p.profile.RecordPvPResultAt(w.now(), f.kind, false, f.avgRating(1-t), w.pvpTeamLabel(f, 1-t))
	}
	for _, id := range f.teams[t] {
		if !f.defeated[id] && w.players[id] != nil && id != p.peerID {
			return
		}
	}
	w.finishPvPFight(f, 1-t)
}

// stepPvPFights ends fights that ran out of time (more remaining health share wins) and practice fights whose player fell.
func (w *World) stepPvPFights() {
	for _, f := range append([]*pvpFight(nil), w.soc.fights...) {
		if f.practice() {
			if len(f.teams[0]) == 0 {
				continue
			}
			p := w.players[f.teams[0][0]]
			if p == nil || p.sheet.Value("health") <= 0 {
				if p != nil {
					w.finishPvPFight(f, 1)
				} else {
					w.removePracticeBots(f)
					w.soc.fights = removeFight(w.soc.fights, f)
				}
				continue
			}
			alive := false
			for _, id := range f.bots {
				if w.findAliveWildMob(id) != nil {
					alive = true
				}
			}
			if !alive {
				w.finishPvPFight(f, 0)
				continue
			}
		}
		if w.tick >= f.endTick {
			share := [2]float64{}
			for t, team := range f.teams {
				for _, id := range team {
					if p := w.players[id]; p != nil && !f.defeated[id] {
						share[t] += p.sheet.Value("health") / math.Max(1, p.maxHealth)
					}
				}
			}
			if f.practice() {
				w.finishPvPFight(f, 1)
				continue
			}
			winner := 0
			if share[1] > share[0] {
				winner = 1
			}
			w.finishPvPFight(f, winner)
		}
	}
}

func removeFight(list []*pvpFight, f *pvpFight) []*pvpFight {
	for i, o := range list {
		if o == f {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

// ---- practice bots ----

// isPracticeBot reports whether m is a temporary AI sparring opponent (never respawns, never pays monster rewards).
func isPracticeBot(m *wildMobState) bool {
	return strings.HasPrefix(m.camp.ID, practiceCampPrefix)
}

// startPracticeMatch spawns count labelled AI sparring bots next to p, scaled to p's level, and starts a practice fight. They are wild monsters fought with the normal combat pipeline: no dice and no automatic win.
func (w *World) startPracticeMatch(p *playerState, kind progression.PvPKind, count int) error {
	if w.zone != protocol.ZoneHub {
		return fmt.Errorf("陪练赛只能在野外地图进行")
	}
	if p.soc.fight != nil {
		return fmt.Errorf("你已在一场 PvP 对局中")
	}
	if w.inTownSafeZone(p) {
		return fmt.Errorf("请先离开主城安全区再开始陪练赛")
	}
	if why := pvpEntryBlock(p); why != "" {
		return errors.New(why)
	}
	f := w.startPvPFight(kind, 0, [2][]*playerState{{p}, nil})
	lvl := float64(max(1, p.profile.Level))
	names := [...]string{"剑士", "法师", "游侠"}
	for i := range count {
		w.soc.nextPracticeID++
		angle := float64(i)*2.4 + 0.6
		x := p.x + float32(math.Sin(angle))*6
		z := p.z + float32(math.Cos(angle))*6
		camp := world.MonsterCampDef{
			ID:      fmt.Sprintf("%s%d", practiceCampPrefix, w.soc.nextPracticeID),
			Name:    practiceBotPrefix + names[i%len(names)],
			Kind:    2,
			Element: uint8(1 + i%4),
			Level:   uint8(min(255, int(lvl))),
			X:       x,
			Z:       z,
			MaxHP:   p.maxHealth * 1.2,
			Damage:  6 + lvl*1.5,
		}
		sh, err := newCombatSheet(camp.MaxHP, 0, 3.2)
		if err != nil {
			continue
		}
		m := &wildMobState{
			entityID:     practiceBotEntityBase + uint32(w.soc.nextPracticeID%practiceBotEntitySpan),
			camp:         camp,
			x:            x,
			y:            world.GroundHeight(w.terrain, x, z),
			z:            z,
			sheet:        sh,
			element:      camp.Element,
			maxHPInt:     int32(math.Round(camp.MaxHP)),
			aiState:      protocol.MobAIPatrol,
			patrolPts:    []world.PatrolWaypoint{{X: x, Z: z, WaitSec: 1}},
			patrolYawIdx: -1,
			threat:       map[netplay.PeerID]float64{p.peerID: 100},
		}
		w.wildMobs = append(w.wildMobs, m)
		f.bots = append(f.bots, m.entityID)
	}
	return nil
}

// removePracticeBots despawns the sparring bots of f.
func (w *World) removePracticeBots(f *pvpFight) {
	if len(f.bots) == 0 {
		return
	}
	drop := make(map[uint32]bool, len(f.bots))
	for _, id := range f.bots {
		drop[id] = true
	}
	kept := w.wildMobs[:0]
	for _, m := range w.wildMobs {
		if !drop[m.entityID] {
			kept = append(kept, m)
		}
	}
	for i := len(kept); i < len(w.wildMobs); i++ {
		w.wildMobs[i] = nil
	}
	w.wildMobs = kept
	f.bots = nil
}

// ---- duels ----

// duelCandidates lists the other humans in the room p can challenge.
func (w *World) duelCandidates(p *playerState) []*playerState {
	var out []*playerState
	for _, o := range w.humans() {
		if o == p || o.profile == nil || o.soc.fight != nil {
			continue
		}
		out = append(out, o)
		if len(out) >= protocol.MaxDuelCandidates {
			break
		}
	}
	return out
}

func (w *World) challengeDuel(p, target *playerState) string {
	if w.zone != protocol.ZoneHub {
		return "副本内无法发起切磋"
	}
	if p.soc.fight != nil || target.soc.fight != nil {
		return "你或对方正在进行 PvP 对局"
	}
	if why := pvpEntryBlock(p); why != "" {
		return why
	}
	if pvpEntryBlock(target) != "" {
		return "对方阵亡或正在战斗中，暂时无法切磋"
	}
	if inSanctuaryTown(p) || inSanctuaryTown(target) {
		return duelTownBlock
	}
	if math.Hypot(float64(target.x-p.x), float64(target.z-p.z)) > 40 {
		return "对方距离太远（需在 40 米内）"
	}
	if target.soc.duelFrom == p.peerID {
		return "已向对方发出切磋邀请，等待对方接受"
	}
	if p.soc.duelFrom == target.peerID {
		w.acceptDuel(p)
		return "已接受 " + target.name + " 的切磋邀请"
	}
	target.soc.duelFrom = p.peerID
	w.markProfileDirty(target.peerID, p.name+" 向你发起切磋，打开 PvP 面板接受（或输入 /duel "+p.name+"）")
	w.pushDirectChat(target.peerID, protocol.ChatMessage{Sender: "荣耀殿堂", Text: p.name + " 向你发起切磋！输入 /duel " + p.name + " 或在 PvP 面板接受", System: true})
	return "已向 " + target.name + " 发起切磋邀请"
}

// challengeDuelByName handles "/duel <name>": challenge (or accept a challenge from) a real player in this room.
func (w *World) challengeDuelByName(p *playerState, name string) string {
	if name == "" {
		if p.soc.duelFrom != 0 {
			w.acceptDuel(p)
			return "已接受切磋邀请"
		}
		return "用法：/duel <同房间玩家名>"
	}
	key := progression.CanonicalName(name)
	for _, o := range w.humans() {
		if o != p && progression.CanonicalName(o.name) == key {
			return w.challengeDuel(p, o)
		}
	}
	return "当前房间没有名为「" + name + "」的玩家"
}

func (w *World) acceptDuel(p *playerState) {
	from := w.players[p.soc.duelFrom]
	p.soc.duelFrom = 0
	if from == nil || from.isBot || from.profile == nil || from.soc.fight != nil || p.soc.fight != nil {
		w.markProfileDirty(p.peerID, "切磋邀请已失效")
		return
	}
	if why := pvpEntryBlock(p); why != "" {
		w.markProfileDirty(p.peerID, why)
		return
	}
	if pvpEntryBlock(from) != "" {
		w.markProfileDirty(p.peerID, "对方阵亡或正在战斗中，暂时无法切磋")
		return
	}
	if inSanctuaryTown(p) || inSanctuaryTown(from) {
		w.markProfileDirty(p.peerID, duelTownBlock)
		return
	}
	w.startPvPFight(progression.PvPDuel, 0, [2][]*playerState{{from}, {p}})
}

// duelTownBlock is the notice for a duel challenged or accepted inside the Sanctuary Town safe zone.
const duelTownBlock = "主城安全区内禁止切磋，请先离开主城"

// handlePvPAction handles the PvP RealmAct sub-actions.
func (w *World) handlePvPAction(p *playerState, arg uint8) {
	hub := w.social()
	notice := ""
	switch {
	case arg == protocol.RealmActArenaQueue || arg == protocol.RealmActBattleground || arg == protocol.RealmActArena2v2Queue:
		kind := progression.PvPArena
		switch arg {
		case protocol.RealmActBattleground:
			kind = progression.PvPBattleground
		case protocol.RealmActArena2v2Queue:
			kind = progression.PvPArena2v2
		}
		if p.soc.fight != nil {
			notice = "你已在一场 PvP 对局中"
			break
		}
		p.profile.EnsureRealmInitialized()
		p.profile.EnsurePvPSeason(w.now())
		if err := hub.QueuePvP(p.name, kind, p.profile.Realm.ArenaRating); err != nil {
			notice = "加入队列失败：" + err.Error()
			break
		}
		notice = fmt.Sprintf("已加入全服%s队列，正在匹配真实玩家", pvpKindLabel(kind))
		if kind.Rated() {
			notice = fmt.Sprintf("已加入全服%s队列，按赛季积分（%d）匹配真实玩家", pvpKindLabel(kind), p.profile.Realm.ArenaRating)
		}
	case arg == protocol.RealmActPvPLeaveQueue:
		left, dodged := hub.LeavePvPQueue(p.name)
		switch {
		case dodged:
			// Dodging a found rated match is settled as a loss right away (applyPvPDodges).
			w.applyPvPDodges(p)
			return
		case left:
			notice = "已退出 PvP 匹配队列"
		default:
			notice = "当前不在 PvP 匹配队列中"
		}
	case arg == protocol.RealmActArenaPractice || arg == protocol.RealmActBGPractice:
		kind, count := progression.PvPPracticeArena, 1
		if arg == protocol.RealmActBGPractice {
			kind, count = progression.PvPPracticeBattleground, 2
		}
		if hub.InPvPMatch(p.name) {
			notice = "你已匹配到真实对手，无法开始陪练赛"
			break
		}
		if err := w.startPracticeMatch(p, kind, count); err != nil {
			notice = err.Error()
			break
		}
		hub.LeavePvPQueue(p.name)
		notice = fmt.Sprintf("%s开始：击败标注为「%s」的 AI 机器人（真实战斗，不计积分）", pvpKindLabel(kind), practiceBotPrefix)
	case arg >= protocol.RealmActDuelBase && arg < protocol.RealmActDuelBase+protocol.MaxDuelCandidates:
		cands := w.duelCandidates(p)
		idx := int(arg - protocol.RealmActDuelBase)
		if idx >= len(cands) {
			notice = "该玩家已不在房间中"
			break
		}
		notice = w.challengeDuel(p, cands[idx])
	case arg == protocol.RealmActDuelAccept:
		if p.soc.duelFrom == 0 {
			notice = "没有待接受的切磋邀请"
			break
		}
		w.acceptDuel(p)
		return
	case arg == protocol.RealmActDuelDecline:
		if from := w.players[p.soc.duelFrom]; from != nil {
			w.pushDirectChat(from.peerID, protocol.ChatMessage{Sender: "荣耀殿堂", Text: p.name + " 拒绝了你的切磋邀请", System: true})
		}
		p.soc.duelFrom = 0
		notice = "已拒绝切磋邀请"
	default:
		return
	}
	w.markProfileDirty(p.peerID, notice)
}

// applyPvPDodges settles the rated matches p dodged (left the queue after a match was found, or never arrived before the gather timeout) as losses against the opposing team's mean rating, then saves the profile.
func (w *World) applyPvPDodges(p *playerState) {
	if p == nil || p.profile == nil {
		return
	}
	dodges := w.social().TakePvPDodges(p.name)
	if len(dodges) == 0 {
		return
	}
	for _, d := range dodges {
		_, _, summary := p.profile.RecordPvPResultAt(w.now(), d.kind, false, d.oppRating, "逃避对局")
		if p.profile.Realm.ArenaDodgePenalty < 65535 {
			p.profile.Realm.ArenaDodgePenalty++
		}
		w.markProfileDirty(p.peerID, "放弃已匹配的排位对局，按败北结算："+summary)
	}
	w.persistProfile(p)
}

// startReadyPvPMatches settles dodged rated matches and starts hub matches whose players have all arrived in this World.
func (w *World) startReadyPvPMatches() {
	for _, p := range w.humans() {
		if p.profile != nil {
			w.applyPvPDodges(p)
		}
	}
	if w.zone != protocol.ZoneHub {
		return
	}
	hub := w.social()
	for _, p := range w.humans() {
		if p.soc.fight != nil || p.profile == nil {
			continue
		}
		id, kind, names, ready := hub.PvPMatchFor(w, p.name)
		if !ready {
			continue
		}
		var teams [2][]*playerState
		for t, team := range names {
			for _, n := range team {
				for _, o := range w.humans() {
					if progression.CanonicalName(o.name) == progression.CanonicalName(n) {
						teams[t] = append(teams[t], o)
					}
				}
			}
		}
		if len(teams[0]) == 0 || len(teams[1]) == 0 {
			hub.FinishPvPMatch(id)
			continue
		}
		// Wait (up to the match gather timeout) while any fighter is dead or still in combat, so the match start is never a free revive or heal.
		blocked := false
		for _, team := range teams {
			for _, o := range team {
				if pvpEntryBlock(o) != "" {
					blocked = true
				}
			}
		}
		if blocked {
			continue
		}
		w.startPvPFight(kind, id, teams)
	}
}

func (w *World) pvpMatchStatus(p *playerState) string {
	f := p.soc.fight
	if f == nil {
		return ""
	}
	t := f.teamOf(p.peerID)
	left := 0
	if f.endTick > w.tick {
		left = int((f.endTick - w.tick) / uint64(max(1, w.tickRate)))
	}
	return fmt.Sprintf("%s 对阵 %s · 剩余 %d 秒", pvpKindLabel(f.kind), w.pvpTeamLabel(f, 1-t), left)
}
