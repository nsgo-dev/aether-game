package main

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// classSlotOfKind finds a class and 1-based ability slot whose skill is of kind.
func classSlotOfKind(t *testing.T, kinds ...data.SkillKind) (uint8, uint8) {
	t.Helper()
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	for ci, c := range b.Classes.Classes {
		for si, sk := range c.Skills {
			for _, k := range kinds {
				if sk.Kind == k && si < protocol.AbilitySlots {
					return uint8(ci), uint8(si + 1)
				}
			}
		}
	}
	t.Fatalf("no class has a %v skill", kinds)
	return 0, 0
}

// Every player animation state is reachable from snapshot data, and every state resolves to a clip of the embedded mocap library.
func TestPlayerAnimStatesComeFromTheSnapshot(t *testing.T) {
	spellClass, spellSlot := classSlotOfKind(t, data.SkillDamage, data.SkillTaunt, data.SkillAoE)
	chanClass, chanSlot := classSlotOfKind(t, data.SkillHealAlly, data.SkillPartyBuff, data.SkillBurst)
	base := protocol.PlayerSnapshot{PeerID: 7, HP: 100, MaxHP: 100}
	type step struct {
		name     string
		edit     func(p *protocol.PlayerSnapshot)
		speed    float32
		airborne bool
		emote    uint8
		want     toonchar.CharAnimState
	}
	cases := []step{
		{name: "idle", want: toonchar.CharIdle},
		{name: "walk", speed: 1.2, want: toonchar.CharWalk},
		{name: "run", speed: 5, want: toonchar.CharRun},
		{name: "sprint", speed: 1.2, edit: func(p *protocol.PlayerSnapshot) { p.MoveMode = protocol.MoveModeSprint }, want: toonchar.CharRun},
		{name: "jump", airborne: true, want: toonchar.CharJump},
		{name: "glide", airborne: true, edit: func(p *protocol.PlayerSnapshot) { p.Flags |= protocol.PlayerFlagGliding }, want: toonchar.CharGlide},
		{name: "dash", speed: 9, edit: func(p *protocol.PlayerSnapshot) { p.Flags |= protocol.PlayerFlagDashing }, want: toonchar.CharDash},
		{name: "mount", speed: 6, edit: func(p *protocol.PlayerSnapshot) { p.MountID = 2; p.MoveMode = protocol.MoveModeMountGround }, want: toonchar.CharMount},
		{name: "cast", edit: func(p *protocol.PlayerSnapshot) { p.Class, p.CastingSlot = spellClass, spellSlot }, want: toonchar.CharCast},
		{name: "channel", edit: func(p *protocol.PlayerSnapshot) { p.Class, p.CastingSlot = chanClass, chanSlot }, want: toonchar.CharChannel},
		{name: "emote", emote: protocol.EmoteDance, want: toonchar.CharEmote},
		{name: "death", edit: func(p *protocol.PlayerSnapshot) { p.Flags |= protocol.PlayerFlagDown; p.HP = 0 }, want: toonchar.CharDeath},
	}
	for _, c := range cases {
		var tr playerAnimTracker
		p := base
		if c.edit != nil {
			c.edit(&p)
		}
		emote := protocol.EmoteState{PeerID: uint32(p.PeerID), Emote: c.emote}
		got, _ := tr.observe(&p, emote, c.emote != protocol.EmoteNone, 0, c.speed, c.airborne, 1)
		if got != c.want {
			t.Fatalf("%s: state %s, want %s", c.name, got, c.want)
		}
	}

	// The combo step counts strikes 1, 2, 3: each new step plays its own strike, then the player returns to idle.
	var tr playerAnimTracker
	p := base
	now := float32(1)
	tr.observe(&p, protocol.EmoteState{}, false, 0, 0, false, now)
	for step := uint8(1); step <= 3; step++ {
		p.ComboStep = step
		now += 0.1
		got, sec := tr.observe(&p, protocol.EmoteState{}, false, 0, 0, false, now)
		if want := toonchar.CharAttack1 + toonchar.CharAnimState(step-1); got != want || sec != 0 {
			t.Fatalf("combo step %d: state %s at %.2fs, want %s from 0", step, got, sec, want)
		}
	}
	now += 3
	if got, _ := tr.observe(&p, protocol.EmoteState{}, false, 0, 0, false, now); got != toonchar.CharIdle {
		t.Fatalf("after the strike the player idles, got %s", got)
	}
	// The chain restarting at strike 1 replays it from the start.
	p.ComboStep = 0
	tr.observe(&p, protocol.EmoteState{}, false, 0, 0, false, now)
	p.ComboStep = 1
	if got, sec := tr.observe(&p, protocol.EmoteState{}, false, 0, 0, false, now+0.05); got != toonchar.CharAttack1 || sec != 0 {
		t.Fatalf("restarted combo: %s at %.2f", got, sec)
	}

	// A health drop or a hit event makes the player flinch.
	var hitTr playerAnimTracker
	q := base
	hitTr.observe(&q, protocol.EmoteState{}, false, 0, 0, false, 1)
	q.HP = 80
	if got, _ := hitTr.observe(&q, protocol.EmoteState{}, false, 0, 0, false, 1.05); got != toonchar.CharHit {
		t.Fatalf("health drop: %s", got)
	}
	if got, _ := hitTr.observe(&q, protocol.EmoteState{}, false, 0, 0, false, 2); got != toonchar.CharIdle {
		t.Fatalf("the flinch ends: %s", got)
	}
	if got, _ := hitTr.observe(&q, protocol.EmoteState{}, false, 2.05, 0, false, 2.05); got != toonchar.CharHit {
		t.Fatalf("hit event: %s", got)
	}

	// A late-joining observer starts an emote where the server says it is.
	var emTr playerAnimTracker
	e := protocol.EmoteState{PeerID: 7, Emote: protocol.EmoteWave, ElapsedDsc: 15}
	got, sec := emTr.observe(&base, e, true, 0, 0, false, 10)
	if got != toonchar.CharEmote || math.Abs(float64(sec-1.5)) > 1e-4 {
		t.Fatalf("emote: %s at %.2fs, want emote at 1.5s", got, sec)
	}
	in := playerAnimState(toonchar.AnimState{}, got, sec, e.Emote)
	if in.State != toonchar.CharEmote || in.Emote != "wave" || in.StateTime != sec {
		t.Fatalf("animation input %+v", in)
	}
	if atk := playerAnimState(toonchar.AnimState{}, toonchar.CharAttack2, 0.1, 0); !atk.Casting {
		t.Fatal("a combo strike drives the combat clip")
	}
}

// Every character animation state resolves to a clip with the embedded mocap library loaded, and the three combo strikes are distinct clips.
func TestEveryCharacterStateMapsToAClip(t *testing.T) {
	lib := toonchar.DefaultVRMMocap()
	if lib == nil {
		t.Fatal("the embedded mocap library did not load")
	}
	names := map[string]toonchar.CharAnimState{}
	for st := range toonchar.CharAnimStateCount {
		emote := ""
		if st == toonchar.CharEmote {
			emote = "wave"
		}
		clip := lib.ClipFor(st, emote)
		if clip == nil || clip.Duration <= 0 || len(clip.Frames) == 0 {
			t.Fatalf("state %s has no clip", st)
		}
		if prev, ok := names[clip.Name]; ok {
			t.Fatalf("states %s and %s share clip %s", prev, st, clip.Name)
		}
		names[clip.Name] = st
	}
}

// Every protocol emote id has its own clip, and the emote a peer's snapshot carries is the one its character plays.
func TestEveryProtocolEmoteHasADistinctClip(t *testing.T) {
	lib := toonchar.DefaultVRMMocap()
	if len(toonchar.EmoteNames) != int(protocol.EmoteCount)-1 {
		t.Fatalf("%d emote clips for %d protocol emotes", len(toonchar.EmoteNames), protocol.EmoteCount-1)
	}
	seen := map[*toonchar.VRMMocapClip]uint8{}
	for id := protocol.EmoteNone + 1; id < protocol.EmoteCount; id++ {
		name := emoteClipName(id)
		clip := lib.ClipFor(toonchar.CharEmote, name)
		if name == "" || clip == nil || len(clip.Frames) == 0 {
			t.Fatalf("emote %d has no clip", id)
		}
		if prev, ok := seen[clip]; ok {
			t.Fatalf("emotes %d and %d share a clip", prev, id)
		}
		seen[clip] = id
		var tr playerAnimTracker
		p := protocol.PlayerSnapshot{PeerID: 3, HP: 1, MaxHP: 1}
		st, sec := tr.observe(&p, protocol.EmoteState{PeerID: 3, Emote: id}, true, 0, 0, false, 5)
		if in := playerAnimState(toonchar.AnimState{}, st, sec, id); in.State != toonchar.CharEmote || in.Emote != name {
			t.Fatalf("emote %d plays %q in state %s", id, in.Emote, in.State)
		}
	}
	if emoteClipName(protocol.EmoteNone) != "" || emoteClipName(protocol.EmoteCount) != "" {
		t.Fatal("ids outside the emote table have no clip")
	}
}

func dungeonSnap(tick uint64) protocol.Snapshot {
	return protocol.Snapshot{Tick: tick, Zone: protocol.ZoneDungeon, EncounterIndex: 1, Boss: protocol.BossSnapshot{X: 0, Z: 10, HP: 1000, MaxHP: 1000, Phase: 1}}
}

// The dungeon boss plays idle, cast, phase transition, attack and death from its snapshot, and its corpse goes away after it has lain.
func TestBossAnimStatesComeFromTheSnapshot(t *testing.T) {
	w := newAnimWorld()
	s := dungeonSnap(1)
	w.observe(&s, 1)
	if w.bossState != toonchar.BossAnimIdle {
		t.Fatalf("idle boss: %s", w.bossState)
	}
	s = dungeonSnap(2)
	s.Boss.CastName = "Frost Nova"
	w.observe(&s, 1.1)
	if w.bossState != toonchar.BossAnimCast {
		t.Fatalf("casting boss: %s", w.bossState)
	}
	s = dungeonSnap(3)
	s.Boss.Phase = 2
	w.observe(&s, 1.2)
	if w.bossState != toonchar.BossAnimPhase || w.bossSince != 0 {
		t.Fatalf("phase change: %s at %.2f", w.bossState, w.bossSince)
	}
	s = dungeonSnap(4)
	s.Boss.Phase = 2
	s.Events = []protocol.CombatEvent{{ID: 9, Kind: protocol.EventPlayerHit, TargetID: 7, FromX: 0.3, FromZ: 9.8}}
	w.observe(&s, 4)
	if w.bossState != toonchar.BossAnimAttack {
		t.Fatalf("boss blow: %s", w.bossState)
	}
	if w.peerHit(netplay.PeerID(7)) != 4 {
		t.Fatal("the blow marks its target hit")
	}
	// The same event repeated in the next snapshot plays once.
	s.Tick = 5
	w.observe(&s, 6)
	if w.bossState != toonchar.BossAnimIdle {
		t.Fatalf("a repeated event replays the blow: %s", w.bossState)
	}
	s = dungeonSnap(6)
	s.Boss.HP = 0
	w.observe(&s, 7)
	if w.bossState != toonchar.BossAnimDeath || bossCorpseGone(w.bossState, w.bossSince) {
		t.Fatalf("dying boss: %s", w.bossState)
	}
	w.observe(&s, 7+toonchar.BossClips()[toonchar.BossAnimDeath].Duration+bossCorpseSec+0.1)
	if !bossCorpseGone(w.bossState, w.bossSince) {
		t.Fatal("the corpse goes away after it has lain")
	}
	// A boss already dead when the client arrives does not die again.
	fresh := newAnimWorld()
	fresh.observe(&s, 100)
	if !bossCorpseGone(fresh.bossState, fresh.bossSince) {
		t.Fatal("a boss seen dead first stays down")
	}
}

func hubSnap(tick uint64, adds ...protocol.AddSnapshot) protocol.Snapshot {
	return protocol.Snapshot{Tick: tick, Zone: protocol.ZoneHub, Adds: adds}
}

// Monsters move, strike, flinch and die from the snapshot stream; a damaged monster that leaves the snapshot nearby stays as a corpse until its death clip ends.
func TestMonsterAnimStatesComeFromTheSnapshot(t *testing.T) {
	var camp world.MonsterCampDef
	for _, c := range world.MonsterCamps {
		if c.Kind == 2 {
			camp = c
			break
		}
	}
	a := protocol.AddSnapshot{EntityID: 41, Kind: camp.Kind, Name: camp.Name, X: 5, Z: 5, HP: 100, MaxHP: 100}
	w := newAnimWorld()
	state := func(now float32) toonchar.MonsterAnimState {
		st, _ := w.mob(41).monsterState(now)
		return st
	}
	s := hubSnap(1, a)
	w.observe(&s, 1)
	if state(1) != toonchar.MonsterIdle {
		t.Fatalf("standing monster: %s", state(1))
	}
	a.X += 0.4
	s = hubSnap(2, a)
	w.observe(&s, 1.05)
	if state(1.05) != toonchar.MonsterMove {
		t.Fatalf("moving monster: %s", state(1.05))
	}
	a.HP = 70
	s = hubSnap(3, a)
	w.observe(&s, 2)
	if state(2) != toonchar.MonsterHit {
		t.Fatalf("damaged monster: %s", state(2))
	}
	s = hubSnap(4, a)
	s.Events = []protocol.CombatEvent{{ID: 3, Kind: protocol.EventPlayerHit, TargetID: 2, FromX: a.X, FromZ: a.Z}}
	w.observe(&s, 3)
	if state(3) != toonchar.MonsterAttack {
		t.Fatalf("striking monster: %s", state(3))
	}
	a.AIState = protocol.MobAICast
	s = hubSnap(5, a)
	w.observe(&s, 5)
	if state(5) != toonchar.MonsterAttack {
		t.Fatalf("casting monster: %s", state(5))
	}
	// It dies: the server announces the kill (EventKill) and drops it from the snapshot.
	s = hubSnap(6)
	s.Events = []protocol.CombatEvent{{ID: 4, Kind: protocol.EventKill, TargetID: 41, ToX: a.X, ToZ: a.Z}}
	w.observe(&s, 6)
	if w.mob(41) == nil || state(6) != toonchar.MonsterDeath || len(w.drawAdds) != 1 || w.drawAdds[0].HP != 0 {
		t.Fatalf("a killed monster that left the snapshot is a corpse: %+v", w.drawAdds)
	}
	s = hubSnap(7)
	w.observe(&s, 6+toonchar.MonsterClipFor(w.mob(41).family, toonchar.MonsterDeath).Duration+corpseLingerSec+0.1)
	if w.mob(41) != nil || len(w.drawAdds) != 0 {
		t.Fatal("the corpse goes away after its death clip")
	}
	// An unhurt monster that leaves the snapshot walked out of view.
	b := protocol.AddSnapshot{EntityID: 42, Kind: camp.Kind, Name: camp.Name, X: 5, Z: 5, HP: 100, MaxHP: 100}
	s = hubSnap(8, b)
	w.observe(&s, 20)
	s = hubSnap(9)
	w.observe(&s, 20.1)
	if w.mob(42) != nil {
		t.Fatal("an unhurt monster leaving the snapshot is no corpse")
	}
	// A wounded monster that leaves the snapshot without a kill (it fled out of view or the server despawned it) is no corpse either, however close it was.
	c := protocol.AddSnapshot{EntityID: 43, Kind: camp.Kind, Name: camp.Name, X: 1, Z: 1, HP: 100, MaxHP: 100}
	s = hubSnap(10, c)
	w.observe(&s, 21)
	c.HP = 15
	s = hubSnap(11, c)
	w.observe(&s, 21.1)
	s = hubSnap(12)
	w.observe(&s, 21.2)
	if w.mob(43) != nil || len(w.drawAdds) != 0 {
		t.Fatal("a wounded monster that left the snapshot without EventKill is no corpse")
	}

	// A World Boss plays boss clips: enraging is its phase transition.
	var boss world.MonsterCampDef
	for _, c := range world.MonsterCamps {
		if c.ID == "worldboss-amber" {
			boss = c
		}
	}
	wb := protocol.AddSnapshot{EntityID: 90, Kind: 4, Name: boss.Name, HP: 1000, MaxHP: 1000}
	s = hubSnap(10, wb)
	w.observe(&s, 30)
	if m := w.mob(90); m == nil || m.bossModel != kilnBossColossus || m.bossState != toonchar.BossAnimIdle {
		t.Fatalf("world boss: %+v", w.mob(90))
	}
	wb.AIState = protocol.MobAIEnrage
	s = hubSnap(11, wb)
	w.observe(&s, 31)
	if w.mob(90).bossState != toonchar.BossAnimPhase {
		t.Fatalf("enraging world boss: %s", w.mob(90).bossState)
	}
	wb.AIState = protocol.MobAICast
	s = hubSnap(12, wb)
	w.observe(&s, 40)
	if w.mob(90).bossState != toonchar.BossAnimCast {
		t.Fatalf("casting world boss: %s", w.mob(90).bossState)
	}
	wb.AIState, wb.HP = protocol.MobAIChase, 10
	s = hubSnap(13, wb)
	s.Events = []protocol.CombatEvent{{ID: 4, Kind: protocol.EventPlayerHit, TargetID: 2, FromX: wb.X, FromZ: wb.Z}}
	w.observe(&s, 41)
	if w.mob(90).bossState != toonchar.BossAnimAttack {
		t.Fatalf("world boss blow: %s", w.mob(90).bossState)
	}
	s = hubSnap(14)
	s.Events = []protocol.CombatEvent{{ID: 5, Kind: protocol.EventKill, TargetID: 90, ToX: wb.X, ToZ: wb.Z}}
	w.observe(&s, 45)
	if w.mob(90) == nil || w.mob(90).bossState != toonchar.BossAnimDeath {
		t.Fatal("a slain world boss plays its death clip")
	}
	// Changing zone forgets everything.
	d := dungeonSnap(1)
	w.observe(&d, 46)
	if len(w.mobs) != 0 {
		t.Fatal("a zone change clears the monsters")
	}
}

// Every open-world enemy type and dungeon add kind has a monster family whose every state has a clip.
func TestMonsterFamiliesCoverEveryEnemy(t *testing.T) {
	want := map[toonchar.MonsterFamily]bool{}
	for _, c := range world.MonsterCamps {
		if c.Kind == 4 {
			continue
		}
		et, ok := world.EnemyTypeOfName(c.Name)
		if !ok {
			continue
		}
		f := monsterFamilyForAdd(protocol.ZoneHub, protocol.AddSnapshot{Kind: c.Kind, Name: c.Name})
		switch {
		case enemyModelStyles[et.ID].motion == enemyBounce && f != toonchar.MonsterSlime,
			enemyModelStyles[et.ID].motion == enemyHover && f != toonchar.MonsterCaster,
			beastEnemyTypes[et.ID] && f != toonchar.MonsterBeast:
			t.Fatalf("%s: family %s", et.ID, f)
		}
		want[f] = true
	}
	for kind, fam := range map[uint8]toonchar.MonsterFamily{0: toonchar.MonsterCaster, 1: toonchar.MonsterSlime, 2: toonchar.MonsterBrute, 3: toonchar.MonsterCaster, 4: toonchar.MonsterBrute} {
		if got := monsterFamilyForAdd(protocol.ZoneDungeon, protocol.AddSnapshot{Kind: kind}); got != fam {
			t.Fatalf("dungeon add kind %d: family %s, want %s", kind, got, fam)
		}
		want[fam] = true
	}
	if len(want) != int(toonchar.MonsterFamilyCount) {
		t.Fatalf("families in use: %v", want)
	}
	for f := range toonchar.MonsterFamilyCount {
		for st := range toonchar.MonsterAnimStateCount {
			if c := toonchar.MonsterClipFor(f, st); c == nil || len(c.Keys) < 2 {
				t.Fatalf("%s has no %s clip", f, st)
			}
		}
	}
}
