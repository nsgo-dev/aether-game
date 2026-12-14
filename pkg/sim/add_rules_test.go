package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

const addTestDT = float32(1.0 / DefaultTickRate)

// killAdds drops every live add matching keep to 0 health and lets stepAdds pay (or skip) its kill reward.
func killAdds(w *World, keep func(a *addState) bool) {
	for _, a := range w.adds {
		if a.sheet.Value("health") > 0 && keep(a) {
			_ = a.sheet.SetBase("health", 0)
		}
	}
	w.stepAdds(w.sortedPeerIDs())
}

// clearAdds removes adds matching drop from the fight without paying them, so a test can watch the rest in isolation.
func clearAdds(w *World, drop func(a *addState) bool) {
	for _, a := range w.adds {
		if drop(a) {
			_ = a.sheet.SetBase("health", 0)
			a.rewardClaimed = true
		}
	}
}

func isVanguard(a *addState) bool {
	return a.paidSlot >= vanguardPaidSlot && a.paidSlot < crystalPaidSlot
}

// The leader may restart a fight before the boss dies, but each restart respawns the vanguard pair: their gold and Aether Shards pay once per run.
func TestVanguardAddsPayOncePerRunAcrossRestarts(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
	p := ps[0]
	gold0, shards0 := p.profile.Gold, p.profile.Bag.Count("aether-shard")
	p.damageDone = 50
	killAdds(w, isVanguard)
	gold1, shards1 := p.profile.Gold, p.profile.Bag.Count("aether-shard")
	if gold1 <= gold0 || shards1 <= shards0 {
		t.Fatalf("first vanguard kills should pay, gold %d->%d shards %d->%d", gold0, gold1, shards0, shards1)
	}
	for i := range 3 {
		w.ApplyInput(p.peerID, protocol.Input{Flags: protocol.InputFlagRestart})
		w.Step()
		vanguards := 0
		for _, a := range w.adds {
			if isVanguard(a) && a.sheet.Value("health") > 0 {
				vanguards++
			}
		}
		if vanguards != 2 {
			t.Fatalf("restart %d should respawn the vanguard pair, got %d", i, vanguards)
		}
		p.damageDone = 50
		killAdds(w, isVanguard)
	}
	if p.profile.Gold != gold1 || p.profile.Bag.Count("aether-shard") != shards1 {
		t.Fatalf("restart loop farmed vanguards: gold %d->%d shards %d->%d", gold1, p.profile.Gold, shards1, p.profile.Bag.Count("aether-shard"))
	}

	// A new instance (entering the wing from outside it) runs the wing route, and its first trash pack pays.
	w.zone = protocol.ZoneHub
	if !w.enterDungeon(w.encounterIdx) {
		t.Fatal("re-entering the wing from the hub should open a new run")
	}
	p.damageDone = 50
	killAdds(w, isWingTrash)
	if p.profile.Gold <= gold1 {
		t.Fatal("a new run should pay its trash adds")
	}
}

func isWingTrash(a *addState) bool {
	return a.paidSlot > wingPackFirstSlot-maxWingPackAdds && a.lootTable != ""
}

// Toggling difficulty inside an instance restarts it as a new run of the wing route from its first trash pack, but the instance already paid that pack: the toggle loop must not pay it again. (Before wing routes the toggle respawned the vanguard pair; a wing run spawns trash packs instead, under the same once-per-instance rule.)
func TestWingTrashPaysOncePerInstanceAcrossDifficultyToggles(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
	p := ps[0]
	first := w.bundle.EncounterByIndex(0).Wing.Packs[0]
	var gold1, shards1 int
	for i, diff := range []uint8{data.DiffHeroic, data.DiffNormal, data.DiffHeroic} {
		w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: diff})
		if w.difficulty != diff {
			t.Fatalf("toggle %d: difficulty change refused, got %d", i, w.difficulty)
		}
		trash := 0
		for _, a := range w.adds {
			if isWingTrash(a) && a.sheet.Value("health") > 0 {
				trash++
			}
		}
		if trash != first.Count {
			t.Fatalf("toggle %d should respawn the first trash pack (%d adds), got %d", i, first.Count, trash)
		}
		p.damageDone = 50
		killAdds(w, isWingTrash)
		if i == 0 {
			gold1, shards1 = p.profile.Gold, p.profile.Bag.Count("aether-shard")
			continue
		}
		if p.profile.Gold != gold1 || p.profile.Bag.Count("aether-shard") != shards1 {
			t.Fatalf("difficulty toggle %d farmed trash: gold %d->%d shards %d->%d", i, gold1, p.profile.Gold, shards1, p.profile.Bag.Count("aether-shard"))
		}
	}
	// Re-entering the same wing from inside the instance is the same instance too.
	w.enterDungeon(w.encounterIdx)
	p.damageDone = 50
	killAdds(w, isWingTrash)
	if p.profile.Gold != gold1 {
		t.Fatalf("re-entering the same wing in place paid the trash again: gold %d->%d", gold1, p.profile.Gold)
	}
}

// Add kills pay only party members who are alive at the kill and contributed damage or healing.
func TestAddKillPaysOnlyAliveContributors(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2, 0, 1)
	killer, afk, dead := ps[0], ps[1], ps[2]
	killer.damageDone = 40
	afk.damageTaken = 300 // standing in hits is not a contribution
	dead.healingDone = 80
	_ = dead.sheet.SetBase("health", 0)
	gold := [3]int{killer.profile.Gold, afk.profile.Gold, dead.profile.Gold}
	xp := [3]int{killer.profile.XP, afk.profile.XP, dead.profile.XP}
	killAdds(w, isVanguard)
	if killer.profile.Gold <= gold[0] {
		t.Fatal("the contributing killer should be paid")
	}
	for i, p := range []*playerState{afk, dead} {
		if p.profile.Gold != gold[i+1] || p.profile.XP != xp[i+1] {
			t.Fatalf("%s leeched an add kill: gold %d->%d xp %d->%d", p.name, gold[i+1], p.profile.Gold, xp[i+1], p.profile.XP)
		}
	}
}

// Summoned cores and explosive orbs respawn every rotation: they grant XP but never gold or Aether Shards.
func TestSummonedCoresAndOrbsPayNoGoldOrShards(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 2, data.DiffNormal, 0)
	p := ps[0]
	p.damageDone = 10
	forceBossCast(t, w, "arbiter-cores", p)
	w.resolveBossCast(w.sortedPeerIDs(), p)
	gold, shards := p.profile.Gold, p.profile.Bag.Count("aether-shard")
	xp, lvl := p.profile.XP, p.profile.Level
	killed := 0
	for _, spawn := range []func(){func() {}, w.spawnExplosiveOrb} {
		spawn()
		for _, a := range w.adds {
			if a.paidSlot == 0 && a.sheet.Value("health") > 0 {
				killed++
			}
		}
		killAdds(w, func(a *addState) bool { return a.paidSlot == 0 })
	}
	if killed != 3 {
		t.Fatalf("expected to kill 2 cores and 1 orb, killed %d summoned adds", killed)
	}
	if p.profile.Gold != gold || p.profile.Bag.Count("aether-shard") != shards {
		t.Fatalf("summons paid gold %d->%d shards %d->%d", gold, p.profile.Gold, shards, p.profile.Bag.Count("aether-shard"))
	}
	if p.profile.XP <= xp && p.profile.Level <= lvl {
		t.Fatal("summon kills should still grant XP")
	}
}

// The phase-2 crystals join the fight; summoned cores already ticking stay alive and still detonate, and no two adds share an entity ID.
func TestPhaseTwoCrystalsKeepLiveCoresAndUniqueIDs(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 2, data.DiffNormal, 0, 2)
	tank := ps[0]
	clearAdds(w, isVanguard)
	forceBossCast(t, w, "arbiter-cores", tank)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	w.boss.castKind, w.boss.castMech, w.boss.castTicks, w.boss.castTotal = bossCastNone, nil, 0, 0
	w.boss.abilityCooldown = 1 << 20
	var core *addState
	for _, a := range w.adds {
		if a.mechanicID == "arbiter-cores" {
			core = a
		}
	}
	if core == nil {
		t.Fatal("no arbiter core spawned")
	}

	_ = w.boss.sheet.SetBase("health", w.bossScaledMaxHP()*0.4)
	w.stepBoss(w.sortedPeerIDs(), addTestDT)
	if w.boss.phase != 2 || !w.hasAliveAdds() {
		t.Fatalf("phase=%d shielded=%v, want phase 2 with crystals", w.boss.phase, w.hasAliveAdds())
	}
	if core.sheet.Value("health") <= 0 || core.explosiveTicks == 0 {
		t.Fatal("the phase-2 transition wiped a live core")
	}

	// Another core cast mid phase 2 still gets fresh IDs.
	forceBossCast(t, w, "arbiter-cores", tank)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	w.boss.castKind, w.boss.castMech, w.boss.castTicks, w.boss.castTotal = bossCastNone, nil, 0, 0
	seen := map[uint32]bool{}
	for _, a := range w.adds {
		if seen[a.entityID] {
			t.Fatalf("add entity ID %d reused in one fight", a.entityID)
		}
		if a.entityID < AddEntityBase || a.entityID >= wildMobEntityBase {
			t.Fatalf("add entity ID %d outside the add range", a.entityID)
		}
		seen[a.entityID] = true
	}

	w.events = w.events[:0]
	for i := 0; i < w.secToTicks(10) && core.explosiveTicks > 0; i++ {
		w.stepAdds(w.sortedPeerIDs())
	}
	detonated := false
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventCastHit && te.ev.TargetID == core.entityID {
			detonated = true
		}
	}
	if !detonated || core.sheet.Value("health") > 0 {
		t.Fatal("a core alive at the phase-2 threshold must still detonate")
	}
}

// Phase 3 keeps the faster phase-2 melee swing.
func TestPhaseThreeBossMeleeKeepsPhaseTwoSpeed(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffHeroic, 0)
	tank := ps[0]
	clearAdds(w, isVanguard)
	w.boss.phase = 3
	w.boss.abilityCooldown = 1 << 20
	w.boss.meleeCooldown = 0
	tank.x, tank.z = w.boss.x, w.boss.z+1.5
	tank.threat = 100
	w.stepBoss(w.sortedPeerIDs(), addTestDT)
	if want := w.secToTicks(w.bossTuning().MeleeP2Sec); w.boss.meleeCooldown != want {
		t.Fatalf("phase-3 melee cooldown %d ticks, want the phase-2 %d", w.boss.meleeCooldown, want)
	}
}

// Pet, beast and summon hits obey the crystal shield like the owner's own attacks.
func TestPetDamageToBossHalvedByCrystalShield(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 1, data.DiffNormal, 2)
	owner := ps[0]
	lose := func() float64 {
		before := w.boss.sheet.Value("health")
		if _, _, hit := w.applyPetDamageToTarget(owner, BossEntityID, 100, "测试宠物", owner.x, owner.z, protocol.ElementNone); !hit {
			t.Fatal("pet hit should land on the boss")
		}
		return before - w.boss.sheet.Value("health")
	}
	if got := lose(); got != 100 && got != 150 {
		t.Fatalf("unshielded pet hit took %.0f, want 100 (150 on crit)", got)
	}
	w.spawnEncounterAdds(w.currentEncounter())
	if !w.hasAliveAdds() {
		t.Fatal("expected shielding crystals")
	}
	if got := lose(); got != 50 && got != 75 {
		t.Fatalf("shielded pet hit took %.0f, want 50 (75 on crit)", got)
	}
}

// The Healing Totem pulses only the owner's group: a party member in range is healed, a stranger and a duel opponent standing in range are not, even when the opponent is in the owner's party.
func TestHealingTotemHealsOnlyTheOwnersGroup(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 1, 0, 0, 2)
	owner, friend, stranger, rival := ps[0], ps[1], ps[2], ps[3]
	w.returnToHub()
	for i, p := range ps {
		w.teleportPlayer(p, 60+float32(i), 60, "test")
	}
	member := func(p *playerState) progression.PartyMemberRecord {
		return progression.PartyMemberRecord{Name: p.name, Class: p.classIdx, Human: true}
	}
	owner.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{member(friend), member(rival)}}
	friend.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{member(owner)}}
	rival.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{member(owner)}}
	w.HandleChat(owner.peerID, protocol.ChatMessage{Text: "/duel " + rival.name})
	w.ApplyCommand(rival.peerID, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActDuelAccept})
	if owner.soc.fight == nil || rival.soc.fight != owner.soc.fight {
		t.Fatal("the duel should start")
	}
	for _, p := range ps {
		_ = p.sheet.SetBase("health", p.maxHealth/2)
	}
	before := []float64{hp(owner), hp(friend), hp(stranger), hp(rival)}
	w.castCombatSummon(owner, 2)
	owner.pets.summons[0].x, owner.pets.summons[0].z = owner.x, owner.z
	for range w.secToTicks(1) {
		w.stepPetsAndSummons(w.sortedPeerIDs(), addTestDT)
	}
	if hp(owner) <= before[0] || hp(friend) <= before[1] {
		t.Fatalf("the totem should heal its owner and party member: owner %.0f->%.0f friend %.0f->%.0f", before[0], hp(owner), before[1], hp(friend))
	}
	expectUntouched(t, stranger, before[2])
	expectUntouched(t, rival, before[3])
}

func tauntSkillID(t *testing.T, p *playerState) string {
	t.Helper()
	for _, sk := range p.classDef.Skills {
		if sk.Kind == data.SkillTaunt {
			return sk.ID
		}
	}
	t.Fatalf("%s has no taunt", p.name)
	return ""
}

func dist2D(ax, az, bx, bz float32) float64 {
	return math.Hypot(float64(ax-bx), float64(az-bz))
}

// A summoned thrall chases its top-threat player into melee range and hits it; a tank's taunt on the thrall pulls it onto the tank.
func TestThrallChasesTopThreatAndTauntPullsItToTheTank(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 3, data.DiffNormal, 0, 1, 2)
	tank, healer, dps := ps[0], ps[1], ps[2]
	clearAdds(w, isVanguard)
	forceBossCast(t, w, "abyssal-thralls", tank)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	var thrall *addState
	for _, a := range w.adds {
		if a.mechanicID == "abyssal-thralls" && a.sheet.Value("health") > 0 {
			thrall = a
			break
		}
	}
	if thrall == nil || thrall.meleeDamage != 16 {
		t.Fatalf("thrall %+v, want a melee add with the encounters.yaml addDamage 16", thrall)
	}
	clearAdds(w, func(a *addState) bool { return a != thrall })

	tank.x, tank.z = -10, 4
	healer.x, healer.z = 0, 10
	dps.x, dps.z = 10, 4
	// The dps hits the thrall and tops its threat table.
	w.applyScaledDamage(dps, thrall.sheet, 20, 1, 1, false, false, 0)
	if thrall.threat[dps.peerID] <= 0 {
		t.Fatal("damage on a thrall must feed its threat table")
	}

	run := func(victim *playerState) {
		t.Helper()
		minHP := hp(victim)
		for range w.secToTicks(12) {
			w.stepAdds(w.sortedPeerIDs())
			minHP = math.Min(minHP, hp(victim))
		}
		if d := dist2D(thrall.x, thrall.z, victim.x, victim.z); d > float64(addMeleeRange)+0.01 {
			t.Fatalf("thrall stopped %.1fm from %s, want melee range", d, victim.name)
		}
		if minHP >= victim.maxHealth {
			t.Fatalf("thrall never hit %s", victim.name)
		}
	}
	run(dps)

	_ = tank.sheet.SetBase("health", tank.maxHealth)
	tank.targetID = thrall.entityID
	w.onAbilityActivated(tank, tauntSkillID(t, tank))
	if thrall.fixatePeer != tank.peerID {
		t.Fatal("taunting a targeted thrall must fixate it on the tank")
	}
	run(tank)
}
