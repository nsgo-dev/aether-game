package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// otCase is one aggro pull check: the challenger stands dist metres from the enemy with pct% of the current target's threat.
type otCase struct {
	name  string
	dist  float32
	pct   float64
	pulls bool
}

// otCases are the pull thresholds every enemy obeys: over 110% in melee range (meleeOTRange), over 130% from range.
var otCases = []otCase{
	{"melee 109%", 3, 109, false},
	{"melee exactly 110%", 3, 110, false},
	{"melee 111%", 3, 111, true},
	{"ranged 129%", 12, 129, false},
	{"ranged exactly 130%", 12, 130, false},
	{"ranged 131%", 12, 131, true},
	{"ranged 111% is not enough", 12, 111, false},
}

func TestBossAggroPullNeedsOver110PercentInMeleeAnd130AtRange(t *testing.T) {
	for _, tc := range otCases {
		t.Run(tc.name, func(t *testing.T) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
			tank, dps := ps[0], ps[1]
			tank.x, tank.z = w.boss.x, w.boss.z+2
			dps.x, dps.z = w.boss.x, w.boss.z+tc.dist
			w.boss.targetPeer = tank.peerID
			tank.threat = 1000
			dps.threat = int32(math.Round(10 * tc.pct))
			got := w.pickBossTarget(w.sortedPeerIDs())
			if (got == dps) != tc.pulls {
				t.Fatalf("dps at %.0f m with %d threat vs tank %d: boss picked %s, pulls=%v", tc.dist, dps.threat, tank.threat, got.name, tc.pulls)
			}
		})
	}
}

// hubThreatWorld seats a tank, a DPS and a healer (peers 1..3) outside Sanctuary Town in the open world, next to the first member of starter camp campID.
func hubThreatWorld(t *testing.T, campID string) (*World, *playerState, *playerState, *wildMobState) {
	t.Helper()
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2, 1)
	w.returnToHub()
	var mob *wildMobState
	for _, m := range w.wildMobs {
		if m.camp.ID == campID {
			mob = m
			break
		}
	}
	if mob == nil {
		t.Fatalf("no wild mob of camp %s", campID)
	}
	// Stand on the side of the camp away from town, so every seat stays outside the safe zone.
	for i, p := range ps {
		w.teleportPlayer(p, mob.camp.X-4-float32(i), mob.camp.Z-4, "test")
	}
	return w, ps[0], ps[1], mob
}

func TestWildMonsterAggroPullNeedsOver110PercentInMeleeAnd130AtRange(t *testing.T) {
	for _, tc := range otCases {
		t.Run(tc.name, func(t *testing.T) {
			w, tank, dps, mob := hubThreatWorld(t, "mob-starter-nw")
			// mob-starter-nw sits north-west of town: step west, away from the safe zone.
			tank.x, tank.z = mob.x-1, mob.z-1
			dps.x, dps.z = mob.x-tc.dist, mob.z
			mob.threat[tank.peerID] = 1000
			mob.threat[dps.peerID] = 10 * tc.pct
			mob.aggroPeer = tank.peerID
			got := w.pickWildMobTarget(mob, w.sortedPeerIDs())
			if (got == dps) != tc.pulls {
				t.Fatalf("dps at %.0f m with %.0f threat: monster picked %v, pulls=%v", tc.dist, mob.threat[dps.peerID], got, tc.pulls)
			}
		})
	}
}

// raidThralls summons the Abyssal Warden's melee thralls in a raid world and returns them.
func raidThralls(t *testing.T, w *World, tank *playerState) []*addState {
	t.Helper()
	forceBossCast(t, w, "abyssal-thralls", tank)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	var out []*addState
	for _, a := range w.adds {
		if a.mechanicID == "abyssal-thralls" && a.meleeDamage > 0 {
			out = append(out, a)
		}
	}
	if len(out) < 2 {
		t.Fatalf("want 2 melee thralls, got %d", len(out))
	}
	return out
}

func TestAddAggroPullNeedsOver110PercentInMeleeAnd130AtRange(t *testing.T) {
	for _, tc := range otCases {
		t.Run(tc.name, func(t *testing.T) {
			w, ps := newEncounterTestWorld(t, 3, data.DiffNormal, 0, 2)
			tank, dps := ps[0], ps[1]
			add := raidThralls(t, w, tank)[0]
			tank.x, tank.z = add.x, add.z+1
			dps.x, dps.z = add.x+tc.dist, add.z
			add.threat = map[netplay.PeerID]float64{tank.peerID: 1000, dps.peerID: 10 * tc.pct}
			add.aggroPeer = tank.peerID
			add.fixateTicks = 0
			got := w.addThreatTarget(add, w.sortedPeerIDs())
			if (got == dps) != tc.pulls {
				t.Fatalf("dps at %.0f m with %.0f threat: add picked %s, pulls=%v", tc.dist, add.threat[dps.peerID], got.name, tc.pulls)
			}
		})
	}
}

func TestEnemiesAttackTheHighestThreatPlayer(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2, 1)
	for i, p := range ps {
		p.x, p.z = w.boss.x+float32(i), w.boss.z+3
		p.threat = int32(100 * (i + 1))
	}
	if got := w.pickBossTarget(w.sortedPeerIDs()); got != ps[2] {
		t.Fatalf("a fresh boss must open on the top-threat player %s, got %s", ps[2].name, got.name)
	}

	w, tank, dps, mob := hubThreatWorld(t, "mob-starter-nw")
	mob.threat[tank.peerID] = 50
	mob.threat[dps.peerID] = 400
	if got := w.pickWildMobTarget(mob, w.sortedPeerIDs()); got != dps {
		t.Fatalf("an unengaged monster must attack its top-threat player, got %v", got)
	}
}

func TestTauntForcesTheBossOntoTheTankForAtLeastThreeSeconds(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	tank, dps := ps[0], ps[1]
	tank.x, tank.z = w.boss.x, w.boss.z+3
	dps.x, dps.z = w.boss.x+2, w.boss.z+3
	w.ApplyInput(tank.peerID, protocol.Input{Seq: 1, CastSlot: 2})
	w.Step()
	if w.boss.targetPeer != tank.peerID || w.boss.fixatePeer != tank.peerID {
		t.Fatalf("Taunt Roar must fixate the boss on the tank, target %d fixate %d", w.boss.targetPeer, w.boss.fixatePeer)
	}
	if w.boss.fixateTicks < w.secToTicks(3.0) {
		t.Fatalf("taunt fixate lasts %d ticks, want at least 3 s (%d)", w.boss.fixateTicks, w.secToTicks(3.0))
	}
	// The DPS now has far more threat than the tank; the boss must still stay on the tank for the whole fixate.
	for i := range w.secToTicks(3.0) {
		dps.threat = tank.threat * 10
		_ = dps.sheet.SetBase("health", dps.maxHealth)
		_ = tank.sheet.SetBase("health", tank.maxHealth)
		w.Step()
		if w.boss.targetPeer != tank.peerID {
			t.Fatalf("boss left the taunting tank after %d ticks (< 3 s)", i+1)
		}
	}
	for range w.secToTicks(1.0) {
		dps.threat = tank.threat * 10
		_ = dps.sheet.SetBase("health", dps.maxHealth)
		_ = tank.sheet.SetBase("health", tank.maxHealth)
		w.Step()
	}
	if w.boss.targetPeer != dps.peerID {
		t.Fatalf("after the fixate the boss must turn to the 10x-threat DPS, target %d", w.boss.targetPeer)
	}
}

func TestHealingAddsThreatOnlyOnEngagedEnemies(t *testing.T) {
	t.Run("boss and raid adds", func(t *testing.T) {
		w, ps := newEncounterTestWorld(t, 3, data.DiffNormal, 0, 1)
		tank, healer := ps[0], ps[1]
		thralls := raidThralls(t, w, tank)
		engaged, idle := thralls[0], thralls[1]
		engaged.threat = map[netplay.PeerID]float64{tank.peerID: 300}
		idle.threat = nil
		_ = tank.sheet.SetBase("health", tank.maxHealth-120)
		before := healer.threat
		actual, _, _ := w.applyDirectHeal(healer, tank, 80, 1, "test", 0)
		if actual <= 0 {
			t.Fatal("the heal restored nothing")
		}
		if healer.threat <= before {
			t.Fatalf("healing during the encounter must add boss threat: %d -> %d", before, healer.threat)
		}
		if engaged.threat[healer.peerID] <= 0 {
			t.Fatal("an add engaged in the fight must gain healer threat")
		}
		if idle.threat[healer.peerID] != 0 {
			t.Fatalf("an add that is not engaged must not gain healer threat, got %.1f", idle.threat[healer.peerID])
		}
	})
	t.Run("open world monsters", func(t *testing.T) {
		w, tank, _, mob := hubThreatWorld(t, "mob-starter-nw")
		healer := w.players[netplay.PeerID(3)]
		var other *wildMobState
		for _, m := range w.wildMobs {
			if m.camp.ID == "mob-starter-ne" {
				other = m
				break
			}
		}
		if other == nil {
			t.Fatal("no mob-starter-ne monster")
		}
		mob.threat[tank.peerID] = 200
		_ = tank.sheet.SetBase("health", tank.maxHealth-120)
		actual, _, _ := w.applyDirectHeal(healer, tank, 80, 1, "test", 0)
		if actual <= 0 {
			t.Fatal("the heal restored nothing")
		}
		if mob.threat[healer.peerID] <= 0 {
			t.Fatal("a monster fighting the healed player must gain healer threat")
		}
		if other.threat[healer.peerID] != 0 {
			t.Fatalf("a monster not fighting the healed player must not gain healer threat, got %.1f", other.threat[healer.peerID])
		}
	})
}

func TestLeashedMonsterEvadesResetsToFullHealthAndReturnsHome(t *testing.T) {
	w, tank, _, mob := hubThreatWorld(t, "mob-starter-nw")
	_ = mob.sheet.SetBase("health", mob.camp.MaxHP*0.4)
	mob.threat[tank.peerID] = 500
	mob.aiState = protocol.MobAIChase
	leash := float32(mob.leashRange())
	// The tank kited the monster west, just past its leash distance from home; the tank itself is still within the monster's pursuit reach, so only the leash ends the chase.
	mob.x, mob.z = mob.camp.X-leash-1, mob.camp.Z
	w.teleportPlayer(tank, mob.x-2, mob.z, "test")
	w.Step()
	if mob.aiState != protocol.MobAIEvade {
		t.Fatalf("a monster pulled %.1f m from home (leash %.1f) must evade, state %d", leash+1, leash, mob.aiState)
	}
	if len(mob.threat) != 0 {
		t.Fatal("evading clears the threat table")
	}
	for i := 0; i < 30*DefaultTickRate && mob.aiState == protocol.MobAIEvade; i++ {
		w.Step()
	}
	if mob.aiState == protocol.MobAIEvade {
		t.Fatal("the monster never got home")
	}
	if d := math.Hypot(float64(mob.x-mob.camp.X), float64(mob.z-mob.camp.Z)); d > 1 {
		t.Fatalf("evade must end at home, monster is %.1f m away", d)
	}
	if hp := mob.sheet.Value("health"); hp != mob.camp.MaxHP {
		t.Fatalf("evade must reset the monster to full health, got %.0f/%.0f", hp, mob.camp.MaxHP)
	}
}
