package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
)

// skillElement returns the elemental affinity (Ember, Frost, Storm, Gale) a skill's hits apply, from its classes.yaml element.
func skillElement(sk data.SkillSlotDef) uint8 {
	return elementByName(sk.Element)
}

func elementByName(name string) uint8 {
	switch name {
	case "ember":
		return protocol.ElementEmber
	case "frost":
		return protocol.ElementFrost
	case "storm":
		return protocol.ElementStorm
	case "gale":
		return protocol.ElementGale
	default:
		return protocol.ElementNone
	}
}

func elementName(e uint8) string {
	switch e {
	case protocol.ElementEmber:
		return "ember"
	case protocol.ElementFrost:
		return "frost"
	case protocol.ElementStorm:
		return "storm"
	case protocol.ElementGale:
		return "gale"
	default:
		return ""
	}
}

// Elemental reaction labels carried by protocol.EventReaction events (combat_rules.yaml reactions[].label).
const (
	ReactionSteamburst    = "Steamburst"    // Ember + Frost
	ReactionFlashfire     = "Flashfire"     // Ember + Storm, adds a Sunder Armor stack
	ReactionBrittlecharge = "Brittlecharge" // Frost + Storm, exposes defenses
	ReactionGalespread    = "Galespread"    // Gale + any other element, slows
)

// reactionRuleFor returns the combat_rules.yaml reaction an incoming element triggers on an aura, and its index.
func reactionRuleFor(rules *data.CombatRules, aura, incoming uint8) (int, *data.ReactionRule) {
	a, b := elementName(aura), elementName(incoming)
	for i := range rules.Reactions {
		if rules.Reactions[i].Matches(a, b) {
			return i, &rules.Reactions[i]
		}
	}
	return -1, nil
}

// resolveElementalReaction combines an existing aura with an incoming elemental hit without any internal cooldown, returning the resulting aura (none after a reaction consumes it), the bonus damage (damageMult x hit x reaction multiplier), the reaction label and the effect the reaction applies. Live hits go through World.reactWithICD.
func resolveElementalReaction(curElem, incoming uint8, baseDmg, reactionMult float64) (newElem uint8, bonusDmg float64, label string, applyEffect string) {
	if incoming == protocol.ElementNone || baseDmg <= 0 {
		return curElem, 0, "", ""
	}
	_, r := reactionRuleFor(data.CombatRulesData(), curElem, incoming)
	if r == nil {
		return incoming, 0, "", ""
	}
	return protocol.ElementNone, math.Round(baseDmg * r.DamageMult * reactionMult), r.Label, r.ApplyEffect
}

// reactionKey identifies one reaction's internal cooldown on one target.
type reactionKey struct {
	target   uint32
	reaction int
}

// reactWithICD is resolveElementalReaction with each reaction's per-target internal cooldown: while the reaction is cooling down on targetID the incoming element only replaces the aura, so reactions cannot be chained without limit.
func (w *World) reactWithICD(targetID uint32, curElem, incoming uint8, baseDmg, reactionMult float64) (newElem uint8, bonusDmg float64, label string, applyEffect string) {
	if incoming == protocol.ElementNone || baseDmg <= 0 {
		return curElem, 0, "", ""
	}
	idx, r := reactionRuleFor(w.rules, curElem, incoming)
	if r == nil {
		return incoming, 0, "", ""
	}
	key := reactionKey{target: targetID, reaction: idx}
	if w.tick < w.reactionICD[key] {
		return incoming, 0, "", ""
	}
	if w.reactionICD == nil {
		w.reactionICD = make(map[reactionKey]uint64)
	}
	w.reactionICD[key] = w.tick + uint64(w.secToTicks(r.ICDSec))
	return protocol.ElementNone, math.Round(baseDmg * r.DamageMult * reactionMult), r.Label, r.ApplyEffect
}

// pruneReactionICD drops expired reaction cooldowns.
func (w *World) pruneReactionICD() {
	for k, until := range w.reactionICD {
		if until <= w.tick {
			delete(w.reactionICD, k)
		}
	}
}

// elementalTarget is the enemy an elemental hit lands on.
type elementalTarget struct {
	entityID    uint32
	x, z        float32
	sheet       *stats.Sheet
	elem        *uint8
	elemTicks   *int
	hittingBoss bool
}

// applyElementalHit resolves p's elemental hit of dmg on t: it refreshes or consumes the target's aura, and a triggered reaction (outside its internal cooldown) deals its bonus damage, applies its effect and is emitted as an EventReaction.
func (w *World) applyElementalHit(p *playerState, inElem uint8, t elementalTarget, dmg float64) {
	if inElem == protocol.ElementNone || dmg <= 0 {
		return
	}
	newElem, reactDmg, reactLabel, effect := w.reactWithICD(t.entityID, *t.elem, inElem, dmg, p.reactionMultiplier())
	*t.elem = newElem
	if newElem != protocol.ElementNone {
		*t.elemTicks = w.secToTicks(8.0)
	} else {
		*t.elemTicks = 0
	}
	if reactDmg <= 0 {
		return
	}
	_ = t.sheet.SetBase("health", math.Max(0, t.sheet.Value("health")-reactDmg))
	p.damageDone += int32(reactDmg)
	w.addCombatThreat(p, reactDmg)
	if effect != "" {
		w.applyEnemyEffect(p.caster.Source, effect, t.sheet, nil, t.hittingBoss)
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventReaction,
		SourcePeer: uint32(p.peerID),
		TargetID:   t.entityID,
		FromX:      p.x,
		FromZ:      p.z,
		ToX:        t.x,
		ToZ:        t.z,
		Value:      int32(reactDmg),
		Label:      reactLabel,
	})
}

func (w *World) rollCrit(critChance float64) bool {
	if critChance <= 0 {
		return false
	}
	r := float64(w.nextRoll(1000)) / 1000.0
	return r <= critChance
}

func (p *playerState) critChance() float64 {
	return progression.CritChance(p.bonuses(), p.buffInputs())
}

func (p *playerState) reactionMultiplier() float64 {
	return progression.ReactionMultiplier(p.bonuses(), p.buffInputs())
}

func (p *playerState) healMultiplier() float64 {
	return progression.HealFactor(p.bonuses(), p.buffInputs())
}

func (p *playerState) skillRankMultiplier(skillID string) float64 {
	if p.profile == nil {
		return 1.0
	}
	r := p.profile.SkillRank(skillID)
	return 1.0 + float64(r-1)*0.12
}

func (p *playerState) maxStamina() float32 {
	if p.profile == nil {
		return maxPlayerStamina
	}
	return maxPlayerStamina + p.profile.MaxStaminaBonus()
}
