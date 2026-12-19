package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// balanceSimSec is the length of every class balance simulation: a 3-minute fight.
const balanceSimSec = 180

// Class balance bands (combat_rules work stream): the test fails, not logs, when tuning leaves a band.
const (
	// balanceDPSLead: the DPS class deals at least 25% more single-target damage than every other class.
	balanceDPSLead = 1.25
	// balanceSupportDamageBand: tank and healer damage stay within ±20% of each other.
	balanceSupportDamageBand = 0.20
	// balanceHealerMargin: the healer's sustained HPS covers at least 110% of the tank's incoming DPS from the Normal final boss.
	balanceHealerMargin = 1.10
	// balanceTankEHPRatio: the tank's effective health is at least 1.8x the DPS class's.
	balanceTankEHPRatio = 1.8
)

const (
	classVanguard uint8 = 0
	classCleric   uint8 = 1
	classArcanist uint8 = 2
)

// slotReady reports whether p could cast slot (1-based) right now: off GCD and cooldown, with the mana and energy it costs.
func slotReady(p *playerState, slot int) bool {
	sk := p.classDef.Skills[slot-1]
	if !isOffGCDSkill(sk) && p.gcdTicks > 0 {
		return false
	}
	if st, ok := p.caster.Status(sk.ID); ok && st.Cooldown > 0 {
		return false
	}
	return p.sheet.Value("mana") >= sk.ManaCost && (sk.EnergyCost <= 0 || float64(p.energy) >= sk.EnergyCost)
}

// dealsDamage reports whether a skill hits the enemy target.
func dealsDamage(sk data.SkillSlotDef) bool {
	switch sk.Kind {
	case data.SkillDamage, data.SkillInterrupt, data.SkillAoE, data.SkillBurst:
		return sk.Power > 0
	}
	return false
}

// healsAlly reports whether a skill restores an ally's health.
func healsAlly(sk data.SkillSlotDef) bool {
	return sk.Heal > 0
}

// rotationSlot picks the cast of a fixed priority rotation: the highest slot (burst first) that is ready and matches want, or 0 while casting.
func rotationSlot(p *playerState, want func(data.SkillSlotDef) bool) uint8 {
	if _, _, _, active := p.caster.Active(); active {
		return 0
	}
	for slot := len(p.classDef.Skills); slot >= 1; slot-- {
		if want(p.classDef.Skills[slot-1]) && slotReady(p, slot) {
			return uint8(slot)
		}
	}
	return 0
}

// dummyWorld is a dungeon room whose boss is a passive target dummy with effectively unlimited health; stepDummy never runs the boss AI.
func dummyWorld(t *testing.T, classes ...uint8) (*World, []*playerState) {
	t.Helper()
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, classes...)
	for _, p := range ps {
		p.x, p.z = w.boss.x, w.boss.z-3
	}
	return w, ps
}

// stepDummy advances the dummy fight one tick: only the players act.
func stepDummy(w *World, inputs map[netplay.PeerID]protocol.Input) {
	w.tick++
	w.pruneEvents()
	dt := float32(1.0 / float64(w.tickRate))
	peerIDs := w.sortedPeerIDs()
	for _, p := range w.sortedPlayers {
		if in, ok := inputs[p.peerID]; ok {
			p.pendingInput = in
			p.hasInput = true
		}
		w.stepPlayer(p, peerIDs, dt)
	}
	_ = w.boss.sheet.SetBase("health", 1e6)
}

// singleTargetDamage is the damage one character of cls deals to the target dummy in balanceSimSec with its damage rotation.
func singleTargetDamage(t *testing.T, cls uint8) float64 {
	w, ps := dummyWorld(t, cls)
	p := ps[0]
	_ = w.boss.sheet.SetBase("health", 1e6)
	for tick := range w.secToTicks(balanceSimSec) {
		in := protocol.Input{Seq: uint32(tick + 1), TargetID: BossEntityID, CastSlot: rotationSlot(p, dealsDamage)}
		stepDummy(w, map[netplay.PeerID]protocol.Input{p.peerID: in})
	}
	return float64(p.damageDone)
}

// healerSustainedHPS is the cleric's effective healing per second over balanceSimSec on an ally kept wounded (no overhealing), with its healing rotation and real mana.
func healerSustainedHPS(t *testing.T) float64 {
	w, ps := dummyWorld(t, classCleric, classVanguard)
	healer, ally := ps[0], ps[1]
	for tick := range w.secToTicks(balanceSimSec) {
		_ = ally.sheet.SetBase("health", ally.maxHealth*0.2)
		healer.allyTarget = ally.peerID
		in := protocol.Input{Seq: uint32(tick + 1), AllyTarget: uint32(ally.peerID), CastSlot: rotationSlot(healer, healsAlly)}
		stepDummy(w, map[netplay.PeerID]protocol.Input{healer.peerID: in, ally.peerID: {Seq: uint32(tick + 1)}})
	}
	return float64(healer.healingDone) / balanceSimSec
}

// tankIncomingDPS is the damage per second the tank takes, after its own mitigation and dodge, tanking the Normal final dungeon boss for balanceSimSec in a full party; nobody dies (health is topped up) so the whole fight is measured.
func tankIncomingDPS(t *testing.T) float64 {
	probe, _ := newEncounterTestWorld(t, 0, data.DiffNormal)
	final := uint8(0)
	for i, enc := range probe.bundle.Encounters.Encounters {
		if !enc.IsRaid {
			final = uint8(i)
		}
	}
	w, ps := newEncounterTestWorld(t, final, data.DiffNormal, classVanguard, classCleric, classArcanist, classArcanist, classArcanist)
	tank := ps[0]
	for tick := range w.secToTicks(balanceSimSec) {
		tank.x, tank.z = w.boss.x, w.boss.z-2
		slot := rotationSlot(tank, func(sk data.SkillSlotDef) bool { return sk.Kind == data.SkillTaunt || dealsDamage(sk) })
		w.ApplyInput(tank.peerID, protocol.Input{Seq: uint32(tick + 1), TargetID: BossEntityID, CastSlot: slot})
		w.Step()
		for _, p := range ps {
			_ = p.sheet.SetBase("health", p.maxHealth)
		}
		_ = w.boss.sheet.SetBase("health", w.bossScaledMaxHP())
		if w.encounterState != protocol.EncounterActive {
			t.Fatalf("encounter left the active state at tick %d", tick)
		}
	}
	return float64(tank.damageTaken) / balanceSimSec
}

func TestClassBalanceBands(t *testing.T) {
	tank := singleTargetDamage(t, classVanguard)
	healer := singleTargetDamage(t, classCleric)
	dps := singleTargetDamage(t, classArcanist)
	t.Logf("3-min single-target damage: vanguard %.0f, cleric %.0f, arcanist %.0f", tank, healer, dps)
	if dps < balanceDPSLead*tank || dps < balanceDPSLead*healer {
		t.Errorf("DPS band broken: arcanist %.0f must be at least %.0f%% above vanguard %.0f and cleric %.0f", dps, (balanceDPSLead-1)*100, tank, healer)
	}
	if ratio := tank / healer; math.Abs(ratio-1) > balanceSupportDamageBand {
		t.Errorf("support damage band broken: vanguard/cleric damage ratio %.2f outside 1 ± %.2f", ratio, balanceSupportDamageBand)
	}

	hps := healerSustainedHPS(t)
	incoming := tankIncomingDPS(t)
	t.Logf("healer sustained HPS %.1f, tank incoming DPS from the Normal final boss %.1f", hps, incoming)
	if incoming <= 0 {
		t.Fatal("the final boss never hit the tank")
	}
	if hps < balanceHealerMargin*incoming {
		t.Errorf("healer band broken: sustained HPS %.1f below %.0f%% of the tank's incoming %.1f DPS", hps, balanceHealerMargin*100, incoming)
	}

	_, tanks := dummyWorld(t, classVanguard, classArcanist)
	tankEHP := progression.EffectiveHealth(tanks[0].maxHealth, tanks[0].mitigation())
	dpsEHP := progression.EffectiveHealth(tanks[1].maxHealth, tanks[1].mitigation())
	t.Logf("effective health: vanguard %.0f, arcanist %.0f", tankEHP, dpsEHP)
	if tankEHP < balanceTankEHPRatio*dpsEHP {
		t.Errorf("tank EHP band broken: vanguard %.0f below %.1fx arcanist %.0f", tankEHP, balanceTankEHPRatio, dpsEHP)
	}
}

// The balance simulation is deterministic: the same fight produces the same numbers.
func TestClassBalanceSimIsDeterministic(t *testing.T) {
	if a, b := singleTargetDamage(t, classArcanist), singleTargetDamage(t, classArcanist); a != b {
		t.Fatalf("arcanist dummy damage %.0f then %.0f", a, b)
	}
}
