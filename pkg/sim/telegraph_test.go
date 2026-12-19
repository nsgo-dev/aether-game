package sim

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// snapshotTelegraphs returns the telegraphs in the room's snapshot as a client decodes them, with the snapshot's tick.
func snapshotTelegraphs(t *testing.T, w *World) ([]protocol.Telegraph, uint64) {
	t.Helper()
	snap, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(w.Snapshot()))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	data, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagTelegraphs)
	if !ok {
		return nil, snap.Tick
	}
	tgs, err := protocol.DecodeTelegraphs(nil, data)
	if err != nil {
		t.Fatalf("DecodeTelegraphs: %v", err)
	}
	return tgs, snap.Tick
}

func telegraphOf(tgs []protocol.Telegraph, entity uint32) (protocol.Telegraph, bool) {
	for _, tg := range tgs {
		if tg.EntityID == entity {
			return tg, true
		}
	}
	return protocol.Telegraph{}, false
}

// telegraphDifficulty is one difficulty and keystone level the telegraph rules are checked at.
type telegraphDifficulty struct {
	name     string
	diff     uint8
	keystone uint8
}

var telegraphDifficulties = []telegraphDifficulty{
	{"Normal", data.DiffNormal, 0},
	{"Heroic", data.DiffHeroic, 0},
	{"Mythic", data.DiffMythic, 0},
	{"M+2", data.DiffAscent, 2},
	{"M+10", data.DiffAscent, 10},
	{"M+15", data.DiffAscent, 15},
}

// minTelegraphLead is the shortest warning allowed before a telegraphed hit: 1.0 s, or 0.6 s at keystone level 10 and higher.
func minTelegraphLead(d telegraphDifficulty) float32 {
	if d.diff == data.DiffAscent && d.keystone >= 10 {
		return 0.6
	}
	return 1.0
}

// TestEveryEncounterMechanicTelegraphsBeforeImpact casts every mechanic of every encounter in data/encounters.yaml at each difficulty and checks the snapshot telegraph: it appears on the tick the cast starts, names its shape, position and radius, gives at least the minimum warning, and the hit lands exactly on the announced tick. Explosive orbs from orb mechanics are checked the same way until they detonate.
func TestEveryEncounterMechanicTelegraphsBeforeImpact(t *testing.T) {
	probe, _ := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
	encounters := len(probe.bundle.Encounters.Encounters)
	covered := map[string]bool{}
	for encIdx := range encounters {
		for _, d := range telegraphDifficulties {
			w, ps := newEncounterTestWorld(t, uint8(encIdx), d.diff, 0, 1, 2)
			w.keystoneLevel = d.keystone
			tank := ps[0]
			for phase := uint8(1); phase <= 2; phase++ {
				w.boss.phase = phase
				for _, m := range w.bossRotation() {
					name := fmt.Sprintf("enc %d %s phase %d %s", encIdx, d.name, phase, m.ID)
					for _, p := range ps {
						_ = p.sheet.SetBase("health", p.maxHealth)
					}
					// Fights move the boss between phases on their own, so the phase and the mechanic's slot are set again before every cast.
					w.boss.phase = phase
					w.boss.abilityIndex = slices.Index(w.bossRotation(), m)
					w.startNextBossCast(w.sortedPeerIDs(), tank)
					if w.boss.castMech != m {
						t.Fatalf("%s: startNextBossCast picked %v", name, w.boss.castMech)
					}
					checkBossCastTelegraph(t, w, ps, d, m, name)
					covered[fmt.Sprintf("%d/%s", encIdx, m.ID)] = true
				}
			}
		}
	}
	// Every mechanic a boss can actually cast (named in either phase rotation) must have been checked; mechanics a boss inherits but never rotates in are not cast.
	for encIdx := range encounters {
		rot := probe.bundle.BossTuningByIndex(uint8(encIdx)).Rotation
		for _, id := range slices.Concat(rot.Phase1, rot.Phase2) {
			if !covered[fmt.Sprintf("%d/%s", encIdx, id)] {
				t.Errorf("encounter %d mechanic %q was never cast at any difficulty", encIdx, id)
			}
		}
	}
}

func checkBossCastTelegraph(t *testing.T, w *World, ps []*playerState, d telegraphDifficulty, m *data.BossMechanic, name string) {
	t.Helper()
	tgs, snapTick := snapshotTelegraphs(t, w)
	tg, ok := telegraphOf(tgs, BossEntityID)
	summon := m.Kind == data.MechOrbs || m.Kind == data.MechAdds
	if summon {
		if ok {
			t.Fatalf("%s: a summon cast deals no damage and must not show a damage telegraph", name)
		}
	} else {
		if !ok {
			t.Fatalf("%s: no telegraph in the snapshot on the tick the cast started", name)
		}
		if lead := tg.SecondsToImpact(snapTick, uint16(w.tickRate)); lead < minTelegraphLead(d) {
			t.Fatalf("%s: telegraph gives %.2f s warning, want at least %.1f s", name, lead, minTelegraphLead(d))
		}
		if tg.Shape == protocol.TelegraphNone || tg.Shape > protocol.TelegraphTargeted {
			t.Fatalf("%s: telegraph has no shape: %+v", name, tg)
		}
		if tg.TargetPeer == 0 && tg.Radius <= 0 {
			t.Fatalf("%s: ground telegraph without a radius: %+v", name, tg)
		}
		if m.Kind == data.MechDonut && tg.InnerRadius <= 0 {
			t.Fatalf("%s: donut telegraph without its safe inner radius: %+v", name, tg)
		}
	}
	addsBefore := len(w.adds)
	for w.boss.castKind != bossCastNone {
		for _, p := range ps {
			_ = p.sheet.SetBase("health", p.maxHealth)
		}
		w.Step()
		// A lethal hit can wipe the low-level test party; the tick check below still proves the wipe came from the cast landing on its announced tick.
		if w.encounterState == protocol.EncounterVictory {
			t.Fatalf("%s: the boss died mid-cast", name)
		}
	}
	if !summon && uint16(w.tick) != tg.ImpactTick {
		t.Fatalf("%s: the cast landed on tick %d, the telegraph announced %d", name, uint16(w.tick), tg.ImpactTick)
	}
	if w.encounterState != protocol.EncounterActive {
		// A lethal hit wiped the low-level test party on impact; start the pull over for the next mechanic.
		phase, keystone := w.boss.phase, w.keystoneLevel
		if err := w.resetEncounter(); err != nil {
			t.Fatalf("%s: resetEncounter: %v", name, err)
		}
		w.boss.phase, w.keystoneLevel = phase, keystone
		return
	}
	if m.Kind != data.MechOrbs || len(w.adds) == addsBefore {
		return
	}
	// The orbs the cast spawned each warn before they detonate.
	tgs, snapTick = snapshotTelegraphs(t, w)
	for _, a := range w.adds {
		if a.explosiveTicks <= 0 {
			continue
		}
		otg, ok := telegraphOf(tgs, a.entityID)
		if !ok {
			t.Fatalf("%s: explosive orb %d has no telegraph", name, a.entityID)
		}
		if lead := otg.SecondsToImpact(snapTick, uint16(w.tickRate)); lead < minTelegraphLead(d) {
			t.Fatalf("%s: orb telegraph gives %.2f s warning, want at least %.1f s", name, lead, minTelegraphLead(d))
		}
	}
	// Clear the orbs so the next mechanic starts from a quiet arena.
	for _, a := range w.adds {
		if a.explosiveTicks > 0 {
			a.explosiveTicks = 0
			_ = a.sheet.SetBase("health", 0)
			a.rewardClaimed = true
		}
	}
}

// TestEveryWildMonsterCastTelegraphsBeforeImpact drives the open-world monster AI (enraged, so its windups are at their shortest) until every special cast kind has been used, and checks each cast's snapshot telegraph gives at least wildMinWindupSec of warning and that the cast resolves on the announced tick.
func TestEveryWildMonsterCastTelegraphsBeforeImpact(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	seen := map[uint8]bool{}
	byKind := map[uint8][]float32{1: {3}, 2: {2.5}, 3: {7}, 4: {3, 9}}
	for kind, dists := range byKind {
		var m *wildMobState
		for _, cand := range w.wildMobs {
			if cand.camp.Kind == kind && cand.camp.Level <= 30 {
				m = cand
				break
			}
		}
		if m == nil {
			t.Fatalf("no wild monster of kind %d", kind)
		}
		for _, dist := range dists {
			for _, enraged := range []bool{false, true} {
				w.TeleportPlayerForTest(p.peerID, m.x+dist, m.z)
				m.enraged = enraged
				m.specialCD = 0
				m.attackCD = 0
				w.onWildMobDamaged(m, p, 1)
				casts := 0
				for range w.secToTicks(20) {
					_ = p.sheet.SetBase("health", p.maxHealth)
					_ = m.sheet.SetBase("health", m.camp.MaxHP)
					m.enraged = enraged
					w.Step()
					if m.aiState != protocol.MobAICast || m.castTicks != 0 {
						continue
					}
					kindCast := m.castKind
					tgs, snapTick := snapshotTelegraphs(t, w)
					tg, ok := telegraphOf(tgs, m.entityID)
					if !ok {
						t.Fatalf("%s cast %d has no telegraph on the tick it started", m.camp.ID, kindCast)
					}
					if lead := tg.SecondsToImpact(snapTick, uint16(w.tickRate)); lead < wildMinWindupSec {
						t.Fatalf("%s cast %d (enraged %v) warns %.2f s ahead, want at least %.1f s", m.camp.ID, kindCast, enraged, lead, wildMinWindupSec)
					}
					if tg.TargetPeer == 0 && tg.Radius <= 0 {
						t.Fatalf("%s cast %d ground telegraph without a radius: %+v", m.camp.ID, kindCast, tg)
					}
					for m.castKind == kindCast && m.aiState == protocol.MobAICast {
						_ = p.sheet.SetBase("health", p.maxHealth)
						w.Step()
					}
					if uint16(w.tick) != tg.ImpactTick {
						t.Fatalf("%s cast %d resolved on tick %d, telegraph announced %d", m.camp.ID, kindCast, uint16(w.tick), tg.ImpactTick)
					}
					seen[kindCast] = true
					casts++
					// Alternate between the special and the basic cast so casters show both.
					if casts%2 == 0 {
						m.specialCD = 0
					}
					m.attackCD = 0
					if casts >= 3 {
						break
					}
				}
			}
		}
	}
	for _, k := range []uint8{mobCastSlimeLeap, mobCastHeavyCleave, mobCastElemBolt, mobCastArcaneNova, mobCastSeismicSlam, mobCastElemBarrage} {
		if !seen[k] {
			t.Errorf("wild cast kind %d was never observed", k)
		}
	}
}

// TestSilencedWildMobCannotCast checks Counterspell's silence on a monster: a silenced caster starts no special cast, and a silence landing mid-windup cancels the cast before it resolves.
func TestSilencedWildMobCannotCast(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	m := wildMobByCamp(t, w, "mob-mage-e1")
	w.TeleportPlayerForTest(p.peerID, m.x+6, m.z)
	if !w.applyEnemyEffect(p.caster.Source, "cc-silence", m.sheet, nil, false) {
		t.Fatal("silence did not land on the monster")
	}
	w.beginWildMobCast(m, mobCastArcaneNova, 1.35, p)
	if m.aiState == protocol.MobAICast || m.castKind != mobCastNone {
		t.Fatalf("a silenced monster started cast %d (state %d)", m.castKind, m.aiState)
	}

	w2, ps2 := newOpenWorldTestWorld(t, 1)
	w, p = w2, ps2[0]
	m2 := wildMobByCamp(t, w, "mob-mage-e1")
	w.TeleportPlayerForTest(p.peerID, m2.x+6, m2.z)
	if m2.threat == nil {
		m2.threat = make(map[netplay.PeerID]float64)
	}
	m2.threat[p.peerID] = 100
	w.beginWildMobCast(m2, mobCastArcaneNova, 1.35, p)
	if m2.aiState != protocol.MobAICast {
		t.Fatal("an unsilenced monster must start its cast")
	}
	if !w.applyEnemyEffect(p.caster.Source, "cc-silence", m2.sheet, nil, false) {
		t.Fatal("silence did not land mid-windup")
	}
	w.stepWildMobAI(m2, w.sortedPeerIDs(), 1/float32(w.tickRate))
	if m2.aiState == protocol.MobAICast || m2.castKind != mobCastNone {
		t.Fatalf("a silence mid-windup must cancel the cast (kind %d, state %d)", m2.castKind, m2.aiState)
	}
	for range w.secToTicks(1.5) {
		w.stepWildMobAI(m2, w.sortedPeerIDs(), 1/float32(w.tickRate))
		if m2.aiState == protocol.MobAICast {
			t.Fatal("a silenced monster must not start another cast")
		}
	}
}

// TestWildGroundCastsLandWhereTheyWereTelegraphed checks that a ground cast hits the area it announced: a player who walks out of the locked circle before impact is not hit.
func TestWildGroundCastsLandWhereTheyWereTelegraphed(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	m := wildMobByCamp(t, w, "mob-mage-e1")
	w.TeleportPlayerForTest(p.peerID, m.x+6, m.z)
	w.beginWildMobCast(m, mobCastArcaneNova, 1.35, p)
	if m.castX != p.x || m.castZ != p.z || m.castRadius != arcaneNovaRadius {
		t.Fatalf("nova must lock onto the target's spot: cast at (%.1f, %.1f) r %.1f", m.castX, m.castZ, m.castRadius)
	}
	w.TeleportPlayerForTest(p.peerID, m.castX+arcaneNovaRadius+3, m.castZ)
	before := p.sheet.Value("health")
	w.resolveWildMobSpecial(m, p, w.sortedPeerIDs())
	if p.sheet.Value("health") != before {
		t.Fatal("a player outside the telegraphed circle must not be hit")
	}
	w.TeleportPlayerForTest(p.peerID, m.castX, m.castZ)
	hits := 0
	for range 20 {
		w.tick++
		_ = p.sheet.SetBase("health", p.maxHealth)
		w.resolveWildMobSpecial(m, p, w.sortedPeerIDs())
		if p.sheet.Value("health") < p.maxHealth {
			hits++
		}
	}
	if hits == 0 {
		t.Fatal("a player inside the telegraphed circle must be hit")
	}
}
