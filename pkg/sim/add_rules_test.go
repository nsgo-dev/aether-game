package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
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

	// A new run (configureRun on entry or difficulty change) pays the vanguards again.
	w.configureRun(p, w.encounterIdx)
	_ = w.resetEncounter()
	p.damageDone = 50
	killAdds(w, isVanguard)
	if p.profile.Gold <= gold1 {
		t.Fatal("a new run should pay its vanguard adds")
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
