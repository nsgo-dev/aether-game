package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// newRoleTestWorld seats one real test player per class in classes (no AI companions) and opens encounter encIdx's final or raid boss at diff.
func newRoleTestWorld(t *testing.T, encIdx, diff uint8, classes []uint8) (*World, []*playerState) {
	t.Helper()
	w, err := NewWorld(4242, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	for i, cls := range classes {
		if err := w.AddPlayer(netplay.PeerID(i+1), "职责"+string(rune('A'+i)), cls); err != nil {
			t.Fatalf("AddPlayer: %v", err)
		}
	}
	w.zone = protocol.ZoneDungeon
	w.encounterIdx = encIdx
	w.difficulty = diff
	if err := w.resetEncounter(); err != nil {
		t.Fatalf("resetEncounter: %v", err)
	}
	ps := make([]*playerState, len(classes))
	for i := range classes {
		ps[i] = w.players[netplay.PeerID(i+1)]
	}
	return w, ps
}

// startRoleCast puts the boss mid-cast of m, aimed at target, with its telegraph on the boss.
func startRoleCast(w *World, m *data.BossMechanic, target *playerState, done bool) {
	w.boss.castKind = bossCastKindFor(m.Kind)
	w.boss.castMech = m
	w.boss.castTotal = w.secToTicks(m.CastSec)
	w.boss.castTicks = 0
	if done {
		w.boss.castTicks = w.boss.castTotal
	}
	w.boss.castTargetPeer = target.peerID
	w.boss.telegraphX, w.boss.telegraphZ = w.boss.x, w.boss.z
}

func partyClasses(enc data.EncounterDef) []uint8 {
	if enc.IsRaid {
		return []uint8{0, 0, 1, 1, 2, 2, 2, 2, 2, 2}
	}
	return []uint8{0, 1, 2, 2, 2}
}

func hasMechanic(seq []*data.BossMechanic, m *data.BossMechanic) bool {
	for _, s := range seq {
		if s.ID == m.ID {
			return true
		}
	}
	return false
}

// TestRoleMechanicsHeroicSuccessAndFailure covers every 5-player final boss and raid boss: from Heroic up it casts at least one must-interrupt or soak mechanic; handling it (the tank's interrupt, the party stacking) costs nobody the penalty, and failing it costs every alive player at least 25% of max health.
func TestRoleMechanicsHeroicSuccessAndFailure(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for idx, enc := range b.Encounters.Encounters {
		mechs := data.RoleMechanics(&enc.Boss)
		if len(mechs) == 0 {
			t.Errorf("%s has no role mechanic", enc.ID)
			continue
		}
		for _, m := range mechs {
			t.Run(enc.ID+"/"+m.ID, func(t *testing.T) {
				if m.FailPct < data.MinRoleFailPct {
					t.Fatalf("failPct %.2f below %.2f", m.FailPct, data.MinRoleFailPct)
				}
				// The mechanic is in the Heroic rotation.
				w, _ := newRoleTestWorld(t, uint8(idx), data.DiffHeroic, partyClasses(enc))
				inRotation := hasMechanic(w.bossRotation(), m)
				w.boss.phase = 2
				inRotation = inRotation || hasMechanic(w.bossRotation(), m)
				if !inRotation {
					t.Fatalf("%s is not cast at Heroic", m.ID)
				}

				t.Run("failure", func(t *testing.T) {
					w, ps := newRoleTestWorld(t, uint8(idx), data.DiffHeroic, partyClasses(enc))
					// Everyone stands well away from the boss: nobody interrupts, nobody soaks.
					for i, p := range ps {
						p.x, p.z = float32(i)-4.5, 10
					}
					before := make([]float64, len(ps))
					for i, p := range ps {
						before[i] = p.sheet.Value("health")
					}
					startRoleCast(w, m, ps[0], true)
					w.resolveBossCast(w.sortedPeerIDs(), ps[0])
					for i, p := range ps {
						lost := before[i] - p.sheet.Value("health")
						if p.sheet.Value("health") > 0 && lost < p.maxHealth*m.FailPct-1 {
							t.Errorf("%s lost %.0f of %.0f health on a failed %s, want >= %.0f%%", p.name, lost, p.maxHealth, m.ID, m.FailPct*100)
						}
					}
				})

				t.Run("success", func(t *testing.T) {
					w, ps := newRoleTestWorld(t, uint8(idx), data.DiffHeroic, partyClasses(enc))
					tank := ps[0]
					before := make([]float64, len(ps))
					switch m.Role {
					case data.MechRoleInterrupt:
						for i, p := range ps {
							p.x, p.z = float32(i)-4.5, 10
						}
						tank.x, tank.z = w.boss.x, w.boss.z+2
						for i, p := range ps {
							before[i] = p.sheet.Value("health")
						}
						startRoleCast(w, m, tank, false)
						w.ApplyInput(tank.peerID, protocol.Input{TargetID: BossEntityID, CastSlot: 4})
						w.Step()
						if w.boss.castMech != nil && w.boss.castMech.ID == m.ID {
							t.Fatalf("the tank's interrupt did not stop %s", m.ID)
						}
					case data.MechRoleSoak:
						startRoleCast(w, m, tank, true)
						for i, p := range ps {
							p.x, p.z = w.boss.telegraphX+float32(i%3)*0.3, w.boss.telegraphZ+float32(i/3)*0.3
							before[i] = p.sheet.Value("health")
						}
						w.resolveBossCast(w.sortedPeerIDs(), tank)
					}
					for range w.secToTicks(m.CastSec) + 2 {
						w.Step()
					}
					for i, p := range ps {
						if lost := before[i] - p.sheet.Value("health"); lost >= p.maxHealth*m.FailPct {
							t.Errorf("%s lost %.0f of %.0f health though %s was handled", p.name, lost, p.maxHealth, m.ID)
						}
					}
				})
			})
		}
	}
}

// Below Heroic a missed role mechanic keeps only its own damage: the group penalty starts at Heroic.
func TestRoleMechanicPenaltyStartsAtHeroic(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	enc := b.EncounterByIndex(0)
	m := data.RoleMechanics(&enc.Boss)[0]
	w, ps := newRoleTestWorld(t, 0, data.DiffNormal, partyClasses(enc))
	for i, p := range ps {
		p.x, p.z = float32(i)-4.5, 10
	}
	healer := ps[1]
	before := healer.sheet.Value("health")
	startRoleCast(w, m, ps[0], true)
	w.resolveBossCast(w.sortedPeerIDs(), ps[0])
	if healer.sheet.Value("health") != before {
		t.Fatalf("Normal %s cost the untargeted healer %.0f health", m.ID, before-healer.sheet.Value("health"))
	}
}
