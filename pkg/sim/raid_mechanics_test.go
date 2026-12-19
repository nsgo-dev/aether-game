package sim

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// raidComposition is a 10-player raid: 2 tanks, 2 healers, 6 DPS.
var raidComposition = []uint8{0, 0, 1, 1, 2, 2, 2, 2, 2, 2}

// newRaidTestWorld seats the 10-player raidComposition (peers 1..10) inside raid encounter encIdx on Normal, with no AI companions.
func newRaidTestWorld(t *testing.T, encIdx uint8) (*World, []*playerState) {
	t.Helper()
	w, err := NewWorld(920, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	for i, cls := range raidComposition {
		if err := w.AddPlayer(netplay.PeerID(i+1), fmt.Sprintf("团员%d", i+1), cls); err != nil {
			t.Fatalf("AddPlayer %d: %v", i+1, err)
		}
	}
	w.zone = protocol.ZoneDungeon
	w.encounterIdx = encIdx
	w.difficulty = data.DiffNormal
	if err := w.resetEncounter(); err != nil {
		t.Fatalf("resetEncounter: %v", err)
	}
	if !w.currentEncounter().IsRaid {
		t.Fatalf("encounter %d is not a raid", encIdx)
	}
	ps := make([]*playerState, len(raidComposition))
	for i := range raidComposition {
		ps[i] = w.players[netplay.PeerID(i+1)]
	}
	return w, ps
}

// healRaidToFull models the raid's healers topping everyone up between two casts of a mechanic.
func healRaidToFull(ps []*playerState) {
	for _, p := range ps {
		if hp(p) > 0 {
			_ = p.sheet.SetBase("health", p.maxHealth)
		}
	}
}

// coordinationCase is one raid boss's coordination mechanic: setup positions the raid either ignoring or handling it, and cast runs one cast of it (resolving or interrupting it).
type coordinationCase struct {
	boss     string
	encIdx   uint8
	mechanic string
	phase    uint8
	// run casts the mechanic once with the raid ignoring it (handle=false) or handling it (handle=true).
	run func(t *testing.T, w *World, ps []*playerState, handle bool)
}

// stackCast places soakers players inside a stack circle at (6, 6) and the rest far away, then resolves the cast.
func stackCast(id string, soakers int) func(t *testing.T, w *World, ps []*playerState, handle bool) {
	return func(t *testing.T, w *World, ps []*playerState, handle bool) {
		forceBossCast(t, w, id, ps[4])
		w.boss.telegraphX, w.boss.telegraphZ = 6, 6
		inside := 0
		if handle {
			inside = soakers
		}
		for i, p := range ps {
			if i < inside {
				p.x, p.z = 6, 6
			} else {
				p.x, p.z = -10+float32(i%3), -4-float32(i/3)
			}
		}
		w.resolveBossCast(w.sortedPeerIDs(), ps[0])
	}
}

var raidCoordinationCases = []coordinationCase{
	{boss: "Abyssal Warden", encIdx: 3, mechanic: "abyssal-rupture", phase: 2, run: stackCast("abyssal-rupture", 3)},
	{boss: "Frostfire Twins", encIdx: 4, mechanic: "twin-flame-meteor", phase: 1, run: stackCast("twin-flame-meteor", 4)},
	{boss: "Eclipse Emperor", encIdx: 5, mechanic: "eclipse-judgment", phase: 1, run: func(t *testing.T, w *World, ps []*playerState, handle bool) {
		forceBossCast(t, w, "eclipse-judgment", ps[0])
		if handle {
			ps[0].x, ps[0].z = w.boss.x, w.boss.z+2
			if !w.interruptBossCast(ps[0], 0, "test") {
				t.Fatal("Eclipse Judgment must be interruptible")
			}
			return
		}
		w.resolveBossCast(w.sortedPeerIDs(), ps[0])
	}},
}

func TestRaidCoordinationMechanicWipesARaidThatIgnoresIt(t *testing.T) {
	for _, tc := range raidCoordinationCases {
		t.Run(tc.boss, func(t *testing.T) {
			w, ps := newRaidTestWorld(t, tc.encIdx)
			w.boss.phase = tc.phase
			for i := 1; i <= data.RaidFractureLimit; i++ {
				healRaidToFull(ps)
				tc.run(t, w, ps, false)
				if got := w.riftFractures(); got != i {
					t.Fatalf("after %d ignored %s casts the raid has %d fracture stacks", i, tc.mechanic, got)
				}
				if i < data.RaidFractureLimit && w.aliveCount(w.sortedPeerIDs()) == 0 {
					t.Fatalf("a healed raid must survive %d failed %s casts", i, tc.mechanic)
				}
			}
			if alive := w.aliveCount(w.sortedPeerIDs()); alive != 0 {
				t.Fatalf("ignoring %s %d times must wipe the raid, %d raiders still alive", tc.mechanic, data.RaidFractureLimit, alive)
			}
			w.Step()
			if w.encounterState != protocol.EncounterWipe {
				t.Fatalf("encounter state %d, want wipe", w.encounterState)
			}
		})
	}
}

func TestRaidCoordinationMechanicHandledKeepsTheRaidAlive(t *testing.T) {
	for _, tc := range raidCoordinationCases {
		t.Run(tc.boss, func(t *testing.T) {
			w, ps := newRaidTestWorld(t, tc.encIdx)
			w.boss.phase = tc.phase
			for range 3 * data.RaidFractureLimit {
				healRaidToFull(ps)
				tc.run(t, w, ps, true)
				if alive := w.aliveCount(w.sortedPeerIDs()); alive != len(ps) {
					t.Fatalf("handling %s must keep the raid alive, %d/%d alive", tc.mechanic, alive, len(ps))
				}
			}
			if w.riftFractures() != 0 {
				t.Fatalf("a handled %s must not add fracture stacks, got %d", tc.mechanic, w.riftFractures())
			}
		})
	}
}

func TestEveryRaidBossHasTwoPhasesAHardEnrageAndACoordinationMechanic(t *testing.T) {
	for _, meta := range data.RaidBosses {
		t.Run(meta.EncounterID, func(t *testing.T) {
			w, ps := newRaidTestWorld(t, meta.WingIdx)
			enc := w.currentEncounter()
			if enc.ID != meta.EncounterID || enc.PartySize != 10 || enc.EnrageSec <= 0 {
				t.Fatalf("raid boss %s: id %s party %d enrage %d s", meta.Name, enc.ID, enc.PartySize, enc.EnrageSec)
			}
			tuning := w.bossTuning()
			if len(tuning.Rotation.Phase1) == 0 || len(tuning.Rotation.Phase2) == 0 {
				t.Fatalf("raid boss %s needs a phase 1 and a phase 2 rotation", meta.Name)
			}
			coordination := false
			for _, id := range append(append([]string(nil), tuning.Rotation.Phase1...), tuning.Rotation.Phase2...) {
				m := tuning.Mechanic(id)
				if m == nil {
					continue
				}
				if (m.Kind == data.MechStack && m.MinSoakers > 0) || m.Kind == data.MechInterrupt || m.Kind == data.MechOrbs {
					coordination = true
				}
			}
			if !coordination {
				t.Fatalf("raid boss %s has no soak, interrupt or orb mechanic", meta.Name)
			}
			_ = w.boss.sheet.SetBase("health", w.bossScaledMaxHP()*tuning.Phase2PctHard-1)
			for _, p := range ps {
				p.x, p.z = 0, 8
			}
			w.Step()
			if w.boss.phase != 2 {
				t.Fatalf("raid boss %s at %.0f%% health is in phase %d, want 2", meta.Name, 100*tuning.Phase2PctHard, w.boss.phase)
			}
		})
	}
}

func TestRaidHardEnrageWipesARaidThatCannotKillTheBoss(t *testing.T) {
	for _, meta := range data.RaidBosses {
		t.Run(meta.EncounterID, func(t *testing.T) {
			w, ps := newRaidTestWorld(t, meta.WingIdx)
			limit := w.secToTicks(w.bossEnrageLimitSec())
			w.encounterTicks = uint64(limit - 1)
			// A generous healer model: every raider gets 10% of max health back each second.
			healPerTick := 0.10 / float64(DefaultTickRate)
			for tick := 0; tick < 20*DefaultTickRate; tick++ {
				for _, p := range ps {
					if hp(p) > 0 {
						_ = p.sheet.SetBase("health", min(p.maxHealth, hp(p)+p.maxHealth*healPerTick))
					}
				}
				w.Step()
				if w.encounterState == protocol.EncounterWipe {
					if !w.boss.enraged && w.encounterTicks < uint64(limit) {
						t.Fatal("the raid wiped before the enrage timer")
					}
					return
				}
			}
			t.Fatalf("%s: a healed raid survived 20 s past the hard enrage (%d alive)", meta.Name, w.aliveCount(w.sortedPeerIDs()))
		})
	}
}

func TestRaidWipeResetsTheEncounterForARePull(t *testing.T) {
	w, ps := newRaidTestWorld(t, 3)
	freshAdds := len(w.adds)
	tank := ps[0]

	// Mid-pull state: phase 2, boss at 30%, thralls up, cursed raiders, two fracture stacks, enraged.
	w.boss.phase = 2
	_ = w.boss.sheet.SetBase("health", w.bossScaledMaxHP()*0.3)
	forceBossCast(t, w, "abyssal-thralls", tank)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	curse := w.bundle.Effects["abyssal-curse"]
	for _, p := range ps {
		_, _ = p.sheet.Apply("boss-test", curse)
	}
	w.onCoordinationFailure("test")
	w.onCoordinationFailure("test")
	w.boss.enraged = true
	w.encounterTicks = 9000
	if w.riftFractures() != 2 || len(w.adds) <= freshAdds || !ps[3].sheet.HasTag("status.debuff.curse") {
		t.Fatalf("setup: fractures %d adds %d/%d", w.riftFractures(), len(w.adds), freshAdds)
	}

	for _, p := range ps {
		_ = p.sheet.SetBase("health", 0)
	}
	w.Step()
	if w.encounterState != protocol.EncounterWipe {
		t.Fatalf("encounter state %d, want wipe", w.encounterState)
	}
	for range w.secToTicks(wipeResetSec) {
		w.Step()
	}
	if w.encounterState != protocol.EncounterActive {
		t.Fatalf("encounter state %d, want active after the wipe reset", w.encounterState)
	}
	if got := w.boss.sheet.Value("health"); got != w.bossScaledMaxHP() {
		t.Fatalf("boss health %.0f after the wipe, want full %.0f", got, w.bossScaledMaxHP())
	}
	if w.boss.phase != 1 || w.boss.enraged || w.encounterTicks > 2 {
		t.Fatalf("boss after the wipe: phase %d enraged %v encounter ticks %d", w.boss.phase, w.boss.enraged, w.encounterTicks)
	}
	if w.riftFractures() != 0 {
		t.Fatalf("fracture stacks survived the wipe: %d", w.riftFractures())
	}
	if len(w.adds) != freshAdds {
		t.Fatalf("adds after the wipe = %d, want the fresh pull's %d", len(w.adds), freshAdds)
	}
	for _, a := range w.adds {
		if a.mechanicID == "abyssal-thralls" {
			t.Fatal("summoned thralls survived the wipe")
		}
	}
	for _, p := range ps {
		if hp(p) != p.maxHealth {
			t.Fatalf("%s at %.0f/%.0f after the wipe", p.name, hp(p), p.maxHealth)
		}
		if p.sheet.HasTag("status.debuff.curse") {
			t.Fatalf("%s is still cursed after the wipe", p.name)
		}
	}

	// Re-pull: the tank walks up and hits the boss.
	tank.x, tank.z = w.boss.x, w.boss.z+2
	before := w.boss.sheet.Value("health")
	for i := range DefaultTickRate {
		w.ApplyInput(tank.peerID, protocol.Input{Seq: uint32(i + 1), CastSlot: 1})
		w.Step()
	}
	if w.boss.sheet.Value("health") >= before || w.encounterState != protocol.EncounterActive {
		t.Fatalf("re-pull: boss health %.0f -> %.0f, state %d", before, w.boss.sheet.Value("health"), w.encounterState)
	}
}
