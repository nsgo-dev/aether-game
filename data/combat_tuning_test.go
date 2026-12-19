package data

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/ability"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
)

// TestCombatTuningPinsLegacyNumbers pins the class skill and boss numbers that used to be hardcoded in pkg/sim, so moving them into YAML kept combat numerically identical.
func TestCombatTuningPinsLegacyNumbers(t *testing.T) {
	b, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	skills := map[string]SkillSlotDef{}
	for _, c := range b.Classes.Classes {
		for _, sk := range c.Skills {
			skills[sk.ID] = sk
		}
	}
	wantPower := map[string]float64{
		"shield-slam": 22, "disrupt-bash": 18, "radiant-bolt": 36, "arcane-bolt": 34, "solar-burn": 10,
		"frost-interrupt": 16, "starfall-burst": 76, "gale-shatter": 42, "celestial-bastion": 110,
		"radiant-bloom": 57, "astral-benediction": 72, "storm-nova": 54, "celestial-cataclysm": 148,
	}
	for id, want := range wantPower {
		if got := skills[id].Power; got != want {
			t.Errorf("%s power = %v, want %v", id, got, want)
		}
	}
	wantHeal := map[string]float64{"holy-mend": 74, "purify-pulse": 28, "sanctuary-barrier": 42, "radiant-bloom": 56, "astral-benediction": 120}
	for id, want := range wantHeal {
		if got := skills[id].Heal; got != want {
			t.Errorf("%s heal = %v, want %v", id, got, want)
		}
	}
	wantShield := map[string][2]float64{"aegis-ward": {0.22, 5}, "sanctuary-barrier": {0.18, 5}, "celestial-bastion": {0.26, 6}}
	for id, want := range wantShield {
		if sk := skills[id]; sk.ShieldPct != want[0] || sk.ShieldSec != want[1] {
			t.Errorf("%s shield = %v/%vs, want %v/%vs", id, sk.ShieldPct, sk.ShieldSec, want[0], want[1])
		}
	}
	for _, id := range []string{"shield-slam", "radiant-bolt", "arcane-bolt"} {
		if sk := skills[id]; sk.ComboFinisherMult != 1.45 || sk.ComboFinisherEnergy != 12 || sk.ComboWindowSec != 3.2 {
			t.Errorf("%s combo = %v/%v/%v, want 1.45/12/3.2", id, sk.ComboFinisherMult, sk.ComboFinisherEnergy, sk.ComboWindowSec)
		}
	}
	if !skills["celestial-cataclysm"].GuaranteedCrit {
		t.Error("celestial-cataclysm must always crit")
	}
	if got := strings.Join(skills["shield-slam"].OnHitEffects, ","); got != "sunder-armor,frostbite" {
		t.Errorf("shield-slam onHitEffects = %q", got)
	}
	// Abilities with an instant target effect are reconciled against it; Solar Burn is a DoT and is not.
	for id, want := range map[string]bool{"shield-slam": true, "starfall-burst": true, "solar-burn": false, "disrupt-bash": true, "holy-mend": true, "purify-pulse": true} {
		if got := skills[id].AppliesTargetEffect; got != want {
			t.Errorf("%s AppliesTargetEffect = %v, want %v", id, got, want)
		}
	}

	bt := b.BossTuningByIndex(0)
	if bt.MoveSpeed != 4.2 || bt.MeleeRange != 3.0 || bt.MeleeDamage != 22 || bt.MeleeP1Sec != 2.0 || bt.MeleeP2Sec != 1.6 {
		t.Errorf("boss melee tuning = %+v", bt)
	}
	if bt.AbilityP1Sec != 6.5 || bt.AbilityP2Sec != 5.2 || bt.AbilityP3Mult != 0.80 || bt.OpeningMeleeSec != 1.5 || bt.OpeningAbilitySec != 3.5 || bt.InterruptLockoutSec != 3.2 {
		t.Errorf("boss cadence tuning = %+v", bt)
	}
	if bt.Phase2Pct != 0.50 || bt.Phase2PctHard != 0.65 || bt.Phase3Pct != 0.30 {
		t.Errorf("boss phase thresholds = %v/%v/%v", bt.Phase2Pct, bt.Phase2PctHard, bt.Phase3Pct)
	}
	type mechWant struct {
		cast, dmg, radius, inner float64
	}
	for id, want := range map[string]mechWant{
		"solar-nova":  {2.2, 60, 4.5, 0},
		"void-bolt":   {2.0, 42, 0, 0},
		"convergence": {2.8, 180, 4.2, 0},
		"tank-buster": {1.9, 76, 2.6, 0},
		"shockwave":   {2.3, 56, 10.5, 4.2},
	} {
		m := bt.Mechanic(id)
		if m == nil {
			t.Fatalf("missing default mechanic %q", id)
		}
		if m.CastSec != want.cast || m.Damage != want.dmg || m.Radius != want.radius || m.InnerRadius != want.inner {
			t.Errorf("%s = %+v, want %+v", id, *m, want)
		}
	}
	if m := bt.Mechanic("shockwave"); m.Knockback != 3.8 || !m.HardOnly {
		t.Errorf("shockwave knockback/hardOnly = %v/%v", m.Knockback, m.HardOnly)
	}
	if m := bt.Mechanic("tank-buster"); !m.HardOnly || !m.Sunder {
		t.Error("tank-buster must be hardOnly and apply sunder")
	}
	// Encounters with adds turn the void bolt into a party-wide 28-damage resonance; the Aether Sentinel keeps the single-target 42 bolt.
	for i, enc := range b.Encounters.Encounters {
		vb := b.BossTuningByIndex(uint8(i)).Mechanic("void-bolt")
		if enc.HasAdds != vb.PartyWide || (enc.HasAdds && vb.Damage != 28) || (!enc.HasAdds && vb.Damage != 42) {
			t.Errorf("%s void-bolt = %+v", enc.ID, *vb)
		}
	}
	if !b.BossTuningByIndex(5).ExplosiveOrbs || b.BossTuningByIndex(3).ExplosiveOrbs {
		t.Error("only the raid final boss spawns periodic explosive orbs")
	}
}

// TestEveryBossHasADistinctSignatureMechanic checks that each of the six bosses carries its own signature mechanic, built from a different primitive, that also runs on Normal.
func TestEveryBossHasADistinctSignatureMechanic(t *testing.T) {
	b, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	kinds := map[BossMechanicKind]string{}
	for i, enc := range b.Encounters.Encounters {
		bt := b.BossTuningByIndex(uint8(i))
		var sig *BossMechanic
		for j := range bt.Mechanics {
			if bt.Mechanics[j].Signature {
				sig = &bt.Mechanics[j]
			}
		}
		if sig == nil {
			t.Fatalf("%s has no signature mechanic", enc.ID)
		}
		if sig.HardOnly {
			t.Errorf("%s signature %q is hardOnly; it must run on Normal too", enc.ID, sig.ID)
		}
		for phase, list := range map[string][]string{"phase1": bt.Rotation.Phase1, "phase2": bt.Rotation.Phase2} {
			found := false
			for _, id := range list {
				found = found || id == sig.ID
			}
			if !found {
				t.Errorf("%s signature %q missing from %s rotation", enc.ID, sig.ID, phase)
			}
		}
		if other, dup := kinds[sig.Kind]; dup {
			t.Errorf("%s and %s share signature primitive %q", enc.ID, other, sig.Kind)
		}
		kinds[sig.Kind] = enc.ID
	}
	if len(kinds) != len(b.Encounters.Encounters) {
		t.Fatalf("signature primitives = %d, want %d", len(kinds), len(b.Encounters.Encounters))
	}
}

const tuningTestDefaults = `version: 2
bossDefaults:
  moveSpeed: 4
  meleeRange: 3
  meleeDamage: 20
  meleeP1Sec: 2
  meleeP2Sec: 1.5
  abilityP1Sec: 6
  abilityP2Sec: 5
  abilityP3Mult: 0.8
  openingMeleeSec: 1
  openingAbilitySec: 3
  interruptLockoutSec: 3
  phase2Pct: 0.5
  phase2PctHard: 0.65
  phase3Pct: 0.3
  mechanics:
    - {id: nova, kind: nova, castName: Nova, castSec: 2, radius: 4, damage: 50}
    - {id: buster, kind: tank-buster, castName: Buster, castSec: 2, radius: 2, damage: 70, hardOnly: true}
  rotation:
    phase1: [buster, nova]
    phase2: [nova]
encounters:
`

func TestParseEncountersMergesBossOverrides(t *testing.T) {
	cat, err := parseEncounters([]byte(tuningTestDefaults + `
  - id: a
    bossID: a
    bossMaxHP: 100
    boss:
      meleeDamage: 30
      mechanics:
        - {id: nova, damage: 65, castName: Big Nova}
        - {id: sig, kind: stack, castName: Sig, castSec: 3, radius: 4, damage: 200, signature: true}
      rotation:
        phase2: [nova, sig]
  - id: b
    bossID: b
    bossMaxHP: 100
    boss:
      mechanics:
        - {id: sig-b, kind: orbs, castName: Orbs, castSec: 1, count: 2, addName: Orb, addHP: 50, fuseSec: 5, damage: 30, signature: true}
      rotation:
        phase1: [nova, sig-b]
`))
	if err != nil {
		t.Fatalf("parseEncounters: %v", err)
	}
	a := cat.Encounters[0].Boss
	if a.MeleeDamage != 30 || a.MoveSpeed != 4 {
		t.Errorf("scalar override: melee %v speed %v", a.MeleeDamage, a.MoveSpeed)
	}
	if n := a.Mechanic("nova"); n.Damage != 65 || n.Radius != 4 || n.CastName != "Big Nova" || n.Kind != MechNova {
		t.Errorf("mechanic merge kept/overrode wrong keys: %+v", *n)
	}
	if got := strings.Join(a.Rotation.Phase1, ","); got != "buster,nova" {
		t.Errorf("phase1 should keep the default, got %q", got)
	}
	if got := strings.Join(a.Rotation.Phase2, ","); got != "nova,sig" {
		t.Errorf("phase2 override = %q", got)
	}
	// Overrides on one encounter must not leak into the shared defaults or the next encounter.
	bb := cat.Encounters[1].Boss
	if bb.MeleeDamage != 20 || bb.Mechanic("nova").Damage != 50 || bb.Mechanic("sig") != nil {
		t.Errorf("override leaked into encounter b: %+v", bb)
	}
}

func TestParseEncountersRejectsBadBossData(t *testing.T) {
	enc := func(boss string) string {
		return tuningTestDefaults + "  - id: x\n    bossID: x\n    bossMaxHP: 100\n    boss:\n" + boss
	}
	sig := "      mechanics:\n        - {id: sig, kind: nova, castName: S, castSec: 1, radius: 3, damage: 10, signature: true}\n"
	for name, tc := range map[string]struct {
		doc, want string
	}{
		"no signature":     {enc("      meleeDamage: 25\n"), "no signature"},
		"unknown rotation": {enc(sig + "      rotation:\n        phase1: [nova, sig, ghost]\n"), "unknown mechanic"},
		"hard only phase":  {enc(sig + "      rotation:\n        phase2: [buster]\n        phase1: [nova, sig]\n"), "not hardOnly"},
		"bad kind":         {enc("      mechanics:\n        - {id: sig, kind: laser, castName: S, castSec: 1, damage: 10, signature: true}\n      rotation:\n        phase1: [sig]\n"), "unknown kind"},
		"bad donut":        {enc("      mechanics:\n        - {id: sig, kind: donut, castName: S, castSec: 1, damage: 10, radius: 3, innerRadius: 4, signature: true}\n      rotation:\n        phase1: [sig]\n"), "radius > innerRadius"},
		"zero melee":       {enc(sig + "      meleeDamage: 0\n      rotation:\n        phase1: [nova, sig]\n"), "meleeDamage"},
		"wrong version":    {strings.Replace(enc(sig+"      rotation:\n        phase1: [nova, sig]\n"), "version: 2", "version: 1", 1), "version"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseEncounters([]byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
	// Two encounters may not share one signature mechanic.
	two := tuningTestDefaults + `
  - id: a
    bossID: a
    bossMaxHP: 100
    boss:
      mechanics:
        - {id: sig, kind: nova, castName: S, castSec: 1, radius: 3, damage: 10, signature: true}
      rotation:
        phase1: [nova, sig]
  - id: b
    bossID: b
    bossMaxHP: 100
    boss:
      mechanics:
        - {id: sig, kind: nova, castName: S, castSec: 1, radius: 3, damage: 10, signature: true}
      rotation:
        phase1: [nova, sig]
`
	if _, err := parseEncounters([]byte(two)); err == nil || !strings.Contains(err.Error(), "reuses signature") {
		t.Fatalf("shared signature err = %v", err)
	}
}

func TestValidateSkillTuningRejectsMismatchedPower(t *testing.T) {
	effects := map[string]stats.Effect{
		"hit": {Name: "hit", Kind: stats.EffectInstant, Modifiers: []stats.Modifier{{Stat: "health", Op: stats.OpAdd, Value: -22}}},
	}
	def := ability.Def{ID: "slam", Effects: []ability.EffectRef{{Effect: "hit", To: ability.TargetOther}}}
	sk := SkillSlotDef{ID: "slam", Label: "Slam", Kind: SkillDamage, Power: 22, ComboFinisherMult: 1.45, ComboWindowSec: 3}
	if err := validateSkillTuning(&sk, 0, def, effects); err != nil || !sk.AppliesTargetEffect {
		t.Fatalf("matching power: err=%v applies=%v", err, sk.AppliesTargetEffect)
	}
	sk.Power = 30
	if err := validateSkillTuning(&sk, 0, def, effects); err == nil || !strings.Contains(err.Error(), "disagrees") {
		t.Fatalf("mismatched power err = %v", err)
	}
	sk.Power = 22
	if err := validateSkillTuning(&sk, 1, def, effects); err == nil || !strings.Contains(err.Error(), "only valid on slot 1") {
		t.Fatalf("combo outside slot 1 err = %v", err)
	}
	noPower := SkillSlotDef{ID: "nova", Label: "Nova", Kind: SkillAoE}
	if err := validateSkillTuning(&noPower, 4, ability.Def{ID: "nova"}, effects); err == nil || !strings.Contains(err.Error(), "power") {
		t.Fatalf("missing power err = %v", err)
	}
	badEffect := SkillSlotDef{ID: "ward", Label: "Ward", Kind: SkillPartyBuff, PartyEffects: []string{"missing"}}
	if err := validateSkillTuning(&badEffect, 3, ability.Def{ID: "ward"}, effects); err == nil || !strings.Contains(err.Error(), "unknown effect") {
		t.Fatalf("unknown party effect err = %v", err)
	}
}
