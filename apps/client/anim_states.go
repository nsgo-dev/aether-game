package main

import (
	"sync"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Animation states come from the authoritative snapshot: flags, move mode, mount, combo step, casting slot, health, emote trailer and combat events. The trackers below only remember enough of the previous snapshots to notice transitions (a new combo strike, a health drop, a phase change, a monster leaving the snapshot after taking damage) and how long the current state has been playing.

const (
	// walkSpeedMin and runSpeedMin (m/s) split idle, walk and run.
	walkSpeedMin = 0.35
	runSpeedMin  = 2.4
	// playerHitHoldSec is how long a flinch plays after a player loses health.
	playerHitHoldSec = 0.4
	// mobMoveHoldSec keeps a monster in its move clip between snapshots that moved it.
	mobMoveHoldSec = 0.35
	// mobMoveMinDist (m) is the smallest move between snapshots that counts as travelling.
	mobMoveMinDist = 0.03
	// mobStrikeRadius (m) attributes a player hit to the monster standing where it came from.
	mobStrikeRadius = 1.6
	// bossStrikeRadius (m) attributes a player hit to the dungeon boss.
	bossStrikeRadius = 2.5
	// corpseLingerSec is how long a monster corpse stays after its death clip; World Bosses and dungeon bosses lie for bossCorpseSec.
	corpseLingerSec = 1.0
	bossCorpseSec   = 6.0
	// seenEventTTL (s) is how long a combat event id is remembered, so an event repeated in later snapshots plays once.
	seenEventTTL = 10
)

// playerCast is the kind of cast a player is in.
type playerCast uint8

const (
	castNone    playerCast = iota
	castSpell              // a cast-time spell: plays the cast clip
	castChannel            // a sustained heal, party blessing or burst: plays the channel clip
)

// playerAnimInput is what one snapshot says about a player's body.
type playerAnimInput struct {
	Down, Mounted, Dashing, Gliding, Airborne, Sprint bool
	Speed                                             float32
	// AttackStep is the combo strike (1..3) playing, or 0.
	AttackStep uint8
	Cast       playerCast
	Hit        bool
	// Emote is the protocol emote id playing, or protocol.EmoteNone.
	Emote uint8
}

// classifyPlayerAnim picks the player's animation state, most important first.
func classifyPlayerAnim(in playerAnimInput) toonchar.CharAnimState {
	switch {
	case in.Down:
		return toonchar.CharDeath
	case in.Mounted:
		return toonchar.CharMount
	case in.Dashing:
		return toonchar.CharDash
	case in.Gliding:
		return toonchar.CharGlide
	case in.AttackStep >= 1 && in.AttackStep <= 3:
		return toonchar.CharAttack1 + toonchar.CharAnimState(in.AttackStep-1)
	case in.Cast == castChannel:
		return toonchar.CharChannel
	case in.Cast == castSpell:
		return toonchar.CharCast
	case in.Hit:
		return toonchar.CharHit
	case in.Emote > protocol.EmoteNone && in.Emote < protocol.EmoteCount:
		return toonchar.CharEmote
	case in.Airborne:
		return toonchar.CharJump
	case in.Speed > runSpeedMin || (in.Sprint && in.Speed > walkSpeedMin):
		return toonchar.CharRun
	case in.Speed > walkSpeedMin:
		return toonchar.CharWalk
	}
	return toonchar.CharIdle
}

// emoteClipName is the toonchar emote clip of protocol emote id, or "" for none.
func emoteClipName(id uint8) string {
	if id == protocol.EmoteNone || int(id) > len(toonchar.EmoteNames) {
		return ""
	}
	return toonchar.EmoteNames[id-1]
}

// classChannelSlots marks, per class index, the ability slots whose casts are channels: sustained heals, party blessings and bursts.
var classChannelSlots = sync.OnceValue(func() map[uint8][protocol.AbilitySlots]bool {
	out := map[uint8][protocol.AbilitySlots]bool{}
	b, err := iconBundle()
	if err != nil || b == nil {
		return out
	}
	for ci, c := range b.Classes.Classes {
		var slots [protocol.AbilitySlots]bool
		for si, sk := range c.Skills {
			if si >= protocol.AbilitySlots {
				break
			}
			switch sk.Kind {
			case data.SkillHealAlly, data.SkillPartyBuff, data.SkillBurst:
				slots[si] = true
			}
		}
		out[uint8(ci)] = slots
	}
	return out
})

// playerCastKind classifies the cast of 1-based ability slot of class.
func playerCastKind(class, slot uint8) playerCast {
	if slot == 0 {
		return castNone
	}
	if slot <= protocol.AbilitySlots && classChannelSlots()[class][slot-1] {
		return castChannel
	}
	return castSpell
}

// playerAnimTracker follows one player's animation state across snapshots.
type playerAnimTracker struct {
	started     bool
	lastCombo   uint8
	lastHP      int32
	lastHitSec  float32
	attackStep  uint8
	attackUntil float32
	hitUntil    float32
	restart     bool
	emote       uint8
	emoteStart  float32
	state       toonchar.CharAnimState
	since       float32
}

// observe advances the tracker to the snapshot of p at nowSec and returns the state and how long it has played. emote is p's entry of the emote trailer (hasEmote false without one), hitSec the time of the last combat event that hit p, speed its smoothed ground speed and airborne whether it is off the ground.
func (t *playerAnimTracker) observe(p *protocol.PlayerSnapshot, emote protocol.EmoteState, hasEmote bool, hitSec, speed float32, airborne bool, nowSec float32) (toonchar.CharAnimState, float32) {
	if !t.started {
		t.started, t.lastCombo, t.lastHP, t.lastHitSec = true, p.ComboStep, p.HP, hitSec
		t.state, t.since = toonchar.CharIdle, nowSec
	}
	if p.ComboStep != t.lastCombo {
		if p.ComboStep >= 1 && p.ComboStep <= 3 {
			t.attackStep = p.ComboStep
			clip := toonchar.DefaultVRMMocap().ClipFor(toonchar.CharAttack1+toonchar.CharAnimState(p.ComboStep-1), "")
			hold := float32(0.6)
			if clip != nil {
				hold = clip.Duration
			}
			t.attackUntil = nowSec + hold
			t.restart = true
		}
		t.lastCombo = p.ComboStep
	}
	if (p.HP < t.lastHP && p.HP > 0) || hitSec > t.lastHitSec {
		t.hitUntil = nowSec + playerHitHoldSec
		if t.state == toonchar.CharHit {
			t.restart = true
		}
	}
	t.lastHP, t.lastHitSec = p.HP, max(t.lastHitSec, hitSec)
	if hasEmote && emote.Emote != protocol.EmoteNone {
		if emote.Emote != t.emote {
			// A client that sees the emote late starts it where the server says it is.
			t.emote, t.emoteStart = emote.Emote, nowSec-float32(emote.ElapsedDsc)/10
		}
	} else {
		t.emote = protocol.EmoteNone
	}
	in := playerAnimInput{
		Down:     p.Flags&protocol.PlayerFlagDown != 0 || (p.MaxHP > 0 && p.HP <= 0),
		Mounted:  p.MountID > 0,
		Dashing:  p.Flags&protocol.PlayerFlagDashing != 0,
		Gliding:  p.Flags&protocol.PlayerFlagGliding != 0 || p.MoveMode == protocol.MoveModeGlide,
		Airborne: airborne,
		Sprint:   p.MoveMode == protocol.MoveModeSprint,
		Speed:    speed,
		Cast:     playerCastKind(p.Class, p.CastingSlot),
		Hit:      nowSec < t.hitUntil,
		Emote:    t.emote,
	}
	if nowSec < t.attackUntil {
		in.AttackStep = t.attackStep
	}
	st := classifyPlayerAnim(in)
	if st != t.state || (t.restart && (st.IsAttack() || st == toonchar.CharHit)) {
		t.state, t.since = st, nowSec
	}
	t.restart = false
	if st == toonchar.CharEmote {
		return st, max(nowSec-t.emoteStart, 0)
	}
	return st, nowSec - t.since
}

// playerAnimState fills the animation fields of the character animation input for state.
func playerAnimState(in toonchar.AnimState, state toonchar.CharAnimState, stateSec float32, emote uint8) toonchar.AnimState {
	in.State, in.StateTime = state, stateSec
	if state == toonchar.CharEmote {
		in.Emote = emoteClipName(emote)
	}
	if state.IsAttack() || state == toonchar.CharCast || state == toonchar.CharChannel {
		in.Casting = true
	}
	return in
}

// bossAnimInput is what the snapshot says about a boss.
type bossAnimInput struct {
	Dead, Phase, Casting, Attacking bool
}

// classifyBossAnim picks a boss's animation state, most important first.
func classifyBossAnim(in bossAnimInput) toonchar.BossAnimState {
	switch {
	case in.Dead:
		return toonchar.BossAnimDeath
	case in.Phase:
		return toonchar.BossAnimPhase
	case in.Casting:
		return toonchar.BossAnimCast
	case in.Attacking:
		return toonchar.BossAnimAttack
	}
	return toonchar.BossAnimIdle
}

// bossAnimTracker follows one boss's animation state across snapshots.
type bossAnimTracker struct {
	started     bool
	phase       uint8
	phaseUntil  float32
	attackUntil float32
	state       toonchar.BossAnimState
	since       float32
}

// observe advances the tracker: phase is the boss phase (a World Boss counts enrage as a phase), casting whether it channels a spell, dead whether it is at zero health and struck whether it landed a blow this snapshot. It returns the state and how long it has played.
func (t *bossAnimTracker) observe(phase uint8, casting, dead, struck bool, nowSec float32) (toonchar.BossAnimState, float32) {
	clips := toonchar.BossClips()
	if !t.started {
		t.started, t.phase = true, phase
		t.state, t.since = classifyBossAnim(bossAnimInput{Dead: dead, Casting: casting}), nowSec
		if dead {
			// A boss already dead when first seen lies still instead of dying again.
			t.since = nowSec - clips[toonchar.BossAnimDeath].Duration - bossCorpseSec - 1
		}
	}
	if phase != t.phase {
		if phase > t.phase {
			t.phaseUntil = nowSec + clips[toonchar.BossAnimPhase].Duration
		}
		t.phase = phase
	}
	if struck {
		t.attackUntil = nowSec + clips[toonchar.BossAnimAttack].Duration
	}
	st := classifyBossAnim(bossAnimInput{Dead: dead, Phase: nowSec < t.phaseUntil, Casting: casting, Attacking: nowSec < t.attackUntil})
	if st != t.state {
		t.state, t.since = st, nowSec
	}
	return st, nowSec - t.since
}

// reset forgets the boss (a new encounter or zone).
func (t *bossAnimTracker) reset() { *t = bossAnimTracker{} }

// bossCorpseGone reports whether a dead boss has lain for its whole corpse time and is no longer drawn.
func bossCorpseGone(state toonchar.BossAnimState, stateSec float32) bool {
	return state == toonchar.BossAnimDeath && stateSec > toonchar.BossClips()[toonchar.BossAnimDeath].Duration+bossCorpseSec
}

// monsterAnimInput is what the snapshots say about a monster.
type monsterAnimInput struct {
	Dead, Attacking, Hit, Moving bool
}

// classifyMonsterAnim picks a monster's animation state, most important first.
func classifyMonsterAnim(in monsterAnimInput) toonchar.MonsterAnimState {
	switch {
	case in.Dead:
		return toonchar.MonsterDeath
	case in.Attacking:
		return toonchar.MonsterAttack
	case in.Hit:
		return toonchar.MonsterHit
	case in.Moving:
		return toonchar.MonsterMove
	}
	return toonchar.MonsterIdle
}

// beastEnemyTypes are the open-world enemy types built low on four or more legs.
var beastEnemyTypes = map[string]bool{"frost-wyrmling": true, "sand-scorpion": true, "reed-stalker": true}

// monsterFamilyForAdd returns the clip family of a monster: open-world enemies by their model (slimes hop, adepts and oracles float, wyrmlings, scorpions and stalkers pounce, the rest stomp), dungeon adds by Kind.
func monsterFamilyForAdd(zone uint8, add protocol.AddSnapshot) toonchar.MonsterFamily {
	if et, ok := enemyTypeForAdd(zone, add); ok {
		switch {
		case enemyModelStyles[et.ID].motion == enemyBounce:
			return toonchar.MonsterSlime
		case enemyModelStyles[et.ID].motion == enemyHover:
			return toonchar.MonsterCaster
		case beastEnemyTypes[et.ID]:
			return toonchar.MonsterBeast
		}
		return toonchar.MonsterBrute
	}
	switch add.Kind {
	case 1:
		return toonchar.MonsterSlime
	case 0, 3:
		return toonchar.MonsterCaster
	}
	return toonchar.MonsterBrute
}

// mobAnim follows one monster (or World Boss) across snapshots.
type mobAnim struct {
	add         protocol.AddSnapshot
	family      toonchar.MonsterFamily
	bossModel   int
	seenTick    uint64
	moveUntil   float32
	hitUntil    float32
	attackUntil float32
	deadAt      float32
	dead        bool
	// struck is set when a combat event showed the monster landing a blow, until the World Boss tracker reads it.
	struck    bool
	state     toonchar.MonsterAnimState
	since     float32
	boss      bossAnimTracker
	bossState toonchar.BossAnimState
	bossSince float32
}

// monsterState returns the monster's clip state and how long it has played.
func (m *mobAnim) monsterState(nowSec float32) (toonchar.MonsterAnimState, float32) {
	st := classifyMonsterAnim(monsterAnimInput{Dead: m.dead, Attacking: nowSec < m.attackUntil, Hit: nowSec < m.hitUntil, Moving: nowSec < m.moveUntil})
	if st != m.state {
		m.state, m.since = st, nowSec
	}
	if st == toonchar.MonsterDeath {
		return st, nowSec - m.deadAt
	}
	return st, nowSec - m.since
}

// pose samples the monster's clip.
func (m *mobAnim) pose(nowSec float32) toonchar.MonsterPose {
	st, t := m.monsterState(nowSec)
	return toonchar.MonsterClipFor(m.family, st).Sample(t)
}

// corpseDone reports whether a dead monster has finished its death and linger time.
func (m *mobAnim) corpseDone(nowSec float32) bool {
	if !m.dead {
		return false
	}
	if m.bossModel >= 0 {
		return nowSec-m.deadAt > toonchar.BossClips()[toonchar.BossAnimDeath].Duration+bossCorpseSec
	}
	return nowSec-m.deadAt > toonchar.MonsterClipFor(m.family, toonchar.MonsterDeath).Duration+corpseLingerSec
}

// animWorld turns the snapshot stream into animation states for players, the dungeon boss and monsters.
type animWorld struct {
	started    bool
	zone       uint8
	encounter  uint8
	lastTick   uint64
	seenEvents map[uint32]float32
	peerHitSec map[netplay.PeerID]float32
	mobs       map[uint32]*mobAnim
	// killed holds when the server's EventKill for an enemy entity arrived; a monster that leaves the snapshot is a corpse only if it is here, never because it merely went out of view, evaded or despawned.
	killed    map[uint32]float32
	boss      bossAnimTracker
	bossState toonchar.BossAnimState
	bossSince float32
	// drawAdds is the snapshot's monsters followed by the corpses still dying.
	drawAdds []protocol.AddSnapshot
}

func newAnimWorld() *animWorld {
	return &animWorld{seenEvents: map[uint32]float32{}, peerHitSec: map[netplay.PeerID]float32{}, mobs: map[uint32]*mobAnim{}, killed: map[uint32]float32{}}
}

func (w *animWorld) reset(snap *protocol.Snapshot) {
	w.started, w.zone, w.encounter, w.lastTick = true, snap.Zone, snap.EncounterIndex, 0
	clear(w.seenEvents)
	clear(w.peerHitSec)
	clear(w.mobs)
	clear(w.killed)
	w.boss.reset()
}

// observe ingests snap at nowSec (seconds on the renderer clock). It is called every frame: transitions are read once per new snapshot tick, timers advance every frame.
func (w *animWorld) observe(snap *protocol.Snapshot, nowSec float32) {
	if !w.started || snap.Zone != w.zone || snap.EncounterIndex != w.encounter {
		w.reset(snap)
	}
	newTick := snap.Tick != w.lastTick
	w.lastTick = snap.Tick
	bossAlive := snap.Zone != protocol.ZoneHub && snap.Boss.MaxHP > 0 && snap.Boss.HP > 0
	bossStruck := false
	if newTick {
		for id, at := range w.seenEvents {
			if nowSec-at > seenEventTTL {
				delete(w.seenEvents, id)
			}
		}
		for id, at := range w.killed {
			if nowSec-at > seenEventTTL {
				delete(w.killed, id)
			}
		}
		for _, ev := range snap.Events {
			if _, seen := w.seenEvents[ev.ID]; seen {
				continue
			}
			w.seenEvents[ev.ID] = nowSec
			if ev.Kind == protocol.EventKill {
				w.killed[ev.TargetID] = nowSec
				continue
			}
			if ev.Kind != protocol.EventPlayerHit {
				continue
			}
			w.peerHitSec[netplay.PeerID(ev.TargetID)] = nowSec
			if bossAlive && dist2(ev.FromX, ev.FromZ, snap.Boss.X, snap.Boss.Z) < bossStrikeRadius*bossStrikeRadius {
				bossStruck = true
				continue
			}
			var best *mobAnim
			bestD := float32(mobStrikeRadius * mobStrikeRadius)
			for i := range snap.Adds {
				a := &snap.Adds[i]
				if d := dist2(ev.FromX, ev.FromZ, a.X, a.Z); d < bestD {
					if m := w.mobs[a.EntityID]; m != nil {
						best, bestD = m, d
					}
				}
			}
			if best != nil {
				best.attackUntil = nowSec + toonchar.MonsterClipFor(best.family, toonchar.MonsterAttack).Duration
				best.struck = true
			}
		}
	}
	w.bossState, w.bossSince = w.boss.observe(snap.Boss.Phase, snap.Boss.CastName != "", snap.Boss.MaxHP > 0 && snap.Boss.HP <= 0, bossStruck, nowSec)

	if newTick {
		for _, a := range snap.Adds {
			m := w.mobs[a.EntityID]
			if m == nil || m.dead {
				// New, or respawned under the id of a corpse.
				m = &mobAnim{add: a, family: monsterFamilyForAdd(snap.Zone, a), bossModel: worldBossKilnModel(a)}
				m.state, m.since = toonchar.MonsterIdle, nowSec
				w.mobs[a.EntityID] = m
			} else {
				if dist2(a.X, a.Z, m.add.X, m.add.Z) > mobMoveMinDist*mobMoveMinDist {
					m.moveUntil = nowSec + mobMoveHoldSec
				}
				if a.HP < m.add.HP {
					m.hitUntil = nowSec + toonchar.MonsterClipFor(m.family, toonchar.MonsterHit).Duration
				}
			}
			if a.AIState == protocol.MobAICast {
				m.attackUntil = max(m.attackUntil, nowSec+0.2)
			}
			m.add, m.seenTick = a, snap.Tick
		}
		for id, m := range w.mobs {
			if m.seenTick == snap.Tick || m.dead {
				continue
			}
			if _, killed := w.killed[id]; killed {
				delete(w.killed, id)
				m.dead, m.deadAt = true, nowSec
				m.add.HP, m.add.AIState, m.add.CastProgress = 0, protocol.MobAIPatrol, 0
				continue
			}
			delete(w.mobs, id)
		}
	}
	w.drawAdds = w.drawAdds[:0]
	w.drawAdds = append(w.drawAdds, snap.Adds...)
	for id, m := range w.mobs {
		if m.corpseDone(nowSec) {
			delete(w.mobs, id)
			continue
		}
		if m.dead {
			w.drawAdds = append(w.drawAdds, m.add)
		}
		if m.bossModel >= 0 {
			var phase uint8
			if m.add.AIState == protocol.MobAIEnrage {
				phase = 1
			}
			m.bossState, m.bossSince = m.boss.observe(phase, m.add.AIState == protocol.MobAICast, m.dead, m.struck, nowSec)
		}
		m.struck = false
	}
}

// mob returns the tracker of monster id, or nil.
func (w *animWorld) mob(id uint32) *mobAnim { return w.mobs[id] }

// peerHit returns when the last combat event that hit peer arrived (0 when none).
func (w *animWorld) peerHit(peer netplay.PeerID) float32 { return w.peerHitSec[peer] }

func dist2(ax, az, bx, bz float32) float32 {
	dx, dz := ax-bx, az-bz
	return dx*dx + dz*dz
}
