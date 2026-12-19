package data

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/ability"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
	"go.yaml.in/yaml/v3"
)

// EncountersVersion is the encounters.yaml schema version: version 2 adds bossDefaults and per-encounter boss mechanics and rotations.
const EncountersVersion = 2

// BossTuningByIndex returns the resolved boss tuning of an indexed encounter, falling back to the first encounter when out of range. The returned pointer aliases the bundle, which callers must treat as read-only.
func (b *Bundle) BossTuningByIndex(index uint8) *BossTuning {
	if int(index) < len(b.Encounters.Encounters) {
		return &b.Encounters.Encounters[index].Boss
	}
	return &b.Encounters.Encounters[0].Boss
}

func finiteNonNegative(v float64) bool {
	return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finitePositive(v float64) bool {
	return v > 0 && !math.IsInf(v, 0)
}

// validateSkillTuning checks one class skill's combat coefficients and records whether its ability already applies Power or Heal to the target through an instant effect, refusing values that disagree with that effect. The coefficients sit on SkillSlotDef in classes.yaml instead of on the ability because ability.Parse decodes with KnownFields and rejects game-specific numeric params on ability.Def (https://github.com/nsgo-dev/nsgo-game/issues/3908); move them onto the ability and drop this cross-check once that lands.
func validateSkillTuning(sk *SkillSlotDef, slot int, def ability.Def, effects map[string]stats.Effect) error {
	for _, v := range []float64{sk.Power, sk.Heal, sk.ShieldPct, sk.ShieldSec, sk.ComboFinisherMult, sk.ComboFinisherEnergy, sk.ComboWindowSec} {
		if !finiteNonNegative(v) {
			return errors.New("tuning values must be finite and non-negative")
		}
	}
	switch sk.Element {
	case "", "ember", "frost", "storm", "gale":
	default:
		return fmt.Errorf("unknown element %q", sk.Element)
	}
	switch sk.Kind {
	case SkillDamage, SkillInterrupt, SkillAoE, SkillBurst:
		if sk.Power <= 0 {
			return fmt.Errorf("%s skill needs power > 0", sk.Kind)
		}
	case SkillHealAlly, SkillDispel:
		if sk.Heal <= 0 {
			return fmt.Errorf("%s skill needs heal > 0", sk.Kind)
		}
	}
	if sk.ShieldPct > 1 {
		return fmt.Errorf("shieldPct %.2f exceeds 1", sk.ShieldPct)
	}
	if (sk.ShieldPct > 0) != (sk.ShieldSec > 0) {
		return errors.New("shieldPct and shieldSec must be set together")
	}
	if slot == 0 {
		if sk.Kind != SkillDamage || sk.ComboFinisherMult < 1 || sk.ComboWindowSec <= 0 {
			return errors.New("slot 1 must be a damage skill with comboFinisherMult >= 1 and comboWindowSec > 0")
		}
	} else if sk.ComboFinisherMult != 0 || sk.ComboFinisherEnergy != 0 || sk.ComboWindowSec != 0 {
		return errors.New("combo finisher tuning is only valid on slot 1")
	}
	for _, name := range slices.Concat(sk.OnHitEffects, sk.PartyEffects) {
		if _, ok := effects[name]; !ok {
			return fmt.Errorf("unknown effect %q", name)
		}
	}

	// The ability's instant `to: target` health effect is applied by ability.Caster before the simulation resolves the skill, so it must equal the tuned amount the simulation reconciles against.
	applied, found := 0.0, false
	for _, ref := range def.Effects {
		if ref.To != ability.TargetOther {
			continue
		}
		eff, ok := effects[ref.Effect]
		if !ok || eff.Kind != stats.EffectInstant {
			continue
		}
		for _, m := range eff.Modifiers {
			if m.Stat == "health" && m.Op == stats.OpAdd {
				applied += m.Value
				found = true
			}
		}
	}
	if !found {
		return nil
	}
	switch sk.Kind {
	case SkillDamage, SkillInterrupt:
		if -applied != sk.Power {
			return fmt.Errorf("power %.0f disagrees with the ability's instant target damage %.0f", sk.Power, -applied)
		}
		sk.AppliesTargetEffect = true
	case SkillHealAlly, SkillDispel:
		if applied != sk.Heal {
			return fmt.Errorf("heal %.0f disagrees with the ability's instant target heal %.0f", sk.Heal, applied)
		}
		sk.AppliesTargetEffect = true
	}
	return nil
}

// parseEncounters decodes encounters.yaml, merges every encounter's boss overrides onto bossDefaults and validates the result.
func parseEncounters(raw []byte) (EncounterCatalog, error) {
	var doc encounterFileDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return EncounterCatalog{}, fmt.Errorf("data: parse encounters.yaml: %w", err)
	}
	if doc.Version != EncountersVersion || len(doc.Encounters) == 0 {
		return EncounterCatalog{}, fmt.Errorf("data: invalid encounters.yaml version %d or empty encounters", doc.Version)
	}
	if doc.BossDefaults.Kind == 0 {
		return EncounterCatalog{}, errors.New("data: encounters.yaml has no bossDefaults")
	}
	var defaults BossTuning
	if err := doc.BossDefaults.Decode(&defaults); err != nil {
		return EncounterCatalog{}, fmt.Errorf("data: parse encounters.yaml bossDefaults: %w", err)
	}
	cat := EncounterCatalog{Version: doc.Version, Encounters: make([]EncounterDef, 0, len(doc.Encounters))}
	signatureOwner := make(map[string]string)
	for i := range doc.Encounters {
		ed := &doc.Encounters[i]
		enc := ed.EncounterDef
		tuning, err := mergeBossTuning(defaults, &ed.BossNode)
		if err != nil {
			return EncounterCatalog{}, fmt.Errorf("data: encounter %q boss: %w", enc.ID, err)
		}
		if err := validateBossTuning(&tuning); err != nil {
			return EncounterCatalog{}, fmt.Errorf("data: encounter %q boss: %w", enc.ID, err)
		}
		hasSignature := false
		for _, id := range slices.Concat(tuning.Rotation.Phase1, tuning.Rotation.Phase2) {
			m := tuning.Mechanic(id)
			if !m.Signature {
				continue
			}
			hasSignature = true
			if owner, dup := signatureOwner[m.ID]; dup && owner != enc.ID {
				return EncounterCatalog{}, fmt.Errorf("data: encounter %q reuses signature mechanic %q of %q", enc.ID, m.ID, owner)
			}
			signatureOwner[m.ID] = enc.ID
		}
		if !hasSignature {
			return EncounterCatalog{}, fmt.Errorf("data: encounter %q has no signature mechanic in its rotation", enc.ID)
		}
		enc.Boss = tuning
		cat.Encounters = append(cat.Encounters, enc)
	}
	return cat, nil
}

// mergeBossTuning applies one encounter's `boss:` mapping onto a copy of defaults. Scalar keys and rotation phases replace the default; mechanics merge by id, so an entry with an existing id overrides only the keys it sets and a new id adds a mechanic.
func mergeBossTuning(defaults BossTuning, node *yaml.Node) (BossTuning, error) {
	out := defaults
	out.Mechanics = slices.Clone(defaults.Mechanics)
	out.Rotation = BossRotation{
		Phase1: slices.Clone(defaults.Rotation.Phase1),
		Phase2: slices.Clone(defaults.Rotation.Phase2),
	}
	if node.Kind == 0 {
		return out, nil
	}
	if node.Kind != yaml.MappingNode {
		return out, errors.New("boss must be a mapping")
	}
	rest := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	var mechNode *yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		k, v := node.Content[i], node.Content[i+1]
		if k.Value == "mechanics" {
			mechNode = v
			continue
		}
		rest.Content = append(rest.Content, k, v)
	}
	if err := rest.Decode(&out); err != nil {
		return out, err
	}
	if mechNode == nil {
		return out, nil
	}
	if mechNode.Kind != yaml.SequenceNode {
		return out, errors.New("mechanics must be a list")
	}
	for _, mn := range mechNode.Content {
		var head struct {
			ID string `yaml:"id"`
		}
		if err := mn.Decode(&head); err != nil {
			return out, err
		}
		if head.ID == "" {
			return out, errors.New("mechanic without id")
		}
		if existing := out.Mechanic(head.ID); existing != nil {
			if err := mn.Decode(existing); err != nil {
				return out, err
			}
			continue
		}
		var m BossMechanic
		if err := mn.Decode(&m); err != nil {
			return out, err
		}
		out.Mechanics = append(out.Mechanics, m)
	}
	return out, nil
}

func validateBossTuning(t *BossTuning) error {
	for name, v := range map[string]float64{
		"moveSpeed":           t.MoveSpeed,
		"meleeRange":          t.MeleeRange,
		"meleeDamage":         t.MeleeDamage,
		"meleeP1Sec":          t.MeleeP1Sec,
		"meleeP2Sec":          t.MeleeP2Sec,
		"abilityP1Sec":        t.AbilityP1Sec,
		"abilityP2Sec":        t.AbilityP2Sec,
		"abilityP3Mult":       t.AbilityP3Mult,
		"openingMeleeSec":     t.OpeningMeleeSec,
		"openingAbilitySec":   t.OpeningAbilitySec,
		"interruptLockoutSec": t.InterruptLockoutSec,
	} {
		if !finitePositive(v) {
			return fmt.Errorf("%s must be finite and > 0", name)
		}
	}
	if !finiteNonNegative(t.AddDamage) {
		return errors.New("addDamage must be finite and non-negative")
	}
	for name, v := range map[string]float64{"phase2Pct": t.Phase2Pct, "phase2PctHard": t.Phase2PctHard, "phase3Pct": t.Phase3Pct} {
		if !(v > 0 && v < 1) {
			return fmt.Errorf("%s must be between 0 and 1", name)
		}
	}
	if t.Phase3Pct >= t.Phase2Pct || t.Phase3Pct >= t.Phase2PctHard {
		return errors.New("phase3Pct must be below phase2Pct and phase2PctHard")
	}
	seen := make(map[string]bool, len(t.Mechanics))
	for i := range t.Mechanics {
		m := &t.Mechanics[i]
		if seen[m.ID] {
			return fmt.Errorf("duplicate mechanic %q", m.ID)
		}
		seen[m.ID] = true
		if err := validateBossMechanic(m); err != nil {
			return fmt.Errorf("mechanic %q: %w", m.ID, err)
		}
	}
	for phase, list := range map[string][]string{"phase1": t.Rotation.Phase1, "phase2": t.Rotation.Phase2} {
		normalOK := false
		for _, id := range list {
			m := t.Mechanic(id)
			if m == nil {
				return fmt.Errorf("rotation %s references unknown mechanic %q", phase, id)
			}
			if !m.HardOnly {
				normalOK = true
			}
		}
		if !normalOK {
			return fmt.Errorf("rotation %s needs at least one mechanic that is not hardOnly", phase)
		}
	}
	return nil
}

func validateBossMechanic(m *BossMechanic) error {
	if !m.Kind.Valid() {
		return fmt.Errorf("unknown kind %q", m.Kind)
	}
	if m.CastName == "" || !finitePositive(m.CastSec) {
		return errors.New("needs castName and castSec > 0")
	}
	for _, v := range []float64{m.Damage, m.Radius, m.InnerRadius, m.Knockback, m.FailDamage, m.AddHP, m.FuseSec, m.AddDamage} {
		if !finiteNonNegative(v) {
			return errors.New("values must be finite and non-negative")
		}
	}
	if m.Count < 0 || m.MinSoakers < 0 {
		return errors.New("count and minSoakers must be non-negative")
	}
	switch m.Target {
	case "", MechTargetThreat:
	case MechTargetFarthest:
		if m.Kind != MechNova {
			return errors.New("target farthest is only valid on nova")
		}
	default:
		return fmt.Errorf("unknown target %q", m.Target)
	}
	switch m.Kind {
	case MechNova, MechStack, MechTankBuster:
		if m.Damage <= 0 || m.Radius <= 0 {
			return errors.New("needs damage > 0 and radius > 0")
		}
		if m.MinSoakers > 0 && (m.Kind != MechStack || m.FailDamage <= 0) {
			return errors.New("minSoakers needs a stack with failDamage > 0")
		}
	case MechInterrupt:
		if m.Damage <= 0 {
			return errors.New("needs damage > 0")
		}
	case MechDonut:
		if m.Damage <= 0 || m.Radius <= m.InnerRadius {
			return errors.New("needs damage > 0 and radius > innerRadius")
		}
	case MechOrbs:
		if m.Count <= 0 || m.AddHP <= 0 || m.FuseSec <= 0 || m.Damage <= 0 || m.AddName == "" {
			return errors.New("needs count, addName, addHP, fuseSec and damage")
		}
	case MechAdds:
		if m.Count <= 0 || m.AddHP <= 0 || m.AddName == "" {
			return errors.New("needs count, addName and addHP")
		}
	}
	return nil
}
