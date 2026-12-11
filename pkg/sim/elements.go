package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// skillElement returns the elemental affinity (Ember, Frost, Storm, Gale) a skill's hits apply, from its classes.yaml element.
func skillElement(sk data.SkillSlotDef) uint8 {
	switch sk.Element {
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

// Elemental reaction labels carried by protocol.EventReaction events.
const (
	ReactionSteamburst    = "Steamburst"    // Ember + Frost
	ReactionFlashfire     = "Flashfire"     // Ember + Storm
	ReactionBrittlecharge = "Brittlecharge" // Frost + Storm, exposes defenses
	ReactionGalespread    = "Galespread"    // Gale + any other element
)

// resolveElementalReaction combines an existing aura on a target with an incoming elemental hit, returning the resulting aura, bonus reaction damage, reaction label, and whether Brittlecharge exposed the target's defenses.
func resolveElementalReaction(curElem, incoming uint8, baseDmg, reactionMult float64) (newElem uint8, bonusDmg float64, label string, expose bool) {
	if incoming == protocol.ElementNone || baseDmg <= 0 {
		return curElem, 0, "", false
	}
	if curElem == protocol.ElementNone || curElem == incoming {
		return incoming, 0, "", false
	}
	// Ordered pair match.
	a, b := curElem, incoming
	if a > b {
		a, b = b, a
	}
	switch {
	case a == protocol.ElementEmber && b == protocol.ElementFrost:
		return protocol.ElementNone, math.Round(baseDmg * 0.80 * reactionMult), ReactionSteamburst, false
	case a == protocol.ElementEmber && b == protocol.ElementStorm:
		return protocol.ElementNone, math.Round(baseDmg * 0.65 * reactionMult), ReactionFlashfire, false
	case a == protocol.ElementFrost && b == protocol.ElementStorm:
		return protocol.ElementNone, math.Round(baseDmg * 0.45 * reactionMult), ReactionBrittlecharge, true
	case b == protocol.ElementGale:
		return protocol.ElementNone, math.Round(baseDmg * 0.50 * reactionMult), ReactionGalespread, false
	default:
		return incoming, 0, "", false
	}
}

func (w *World) rollCrit(critChance float64) bool {
	if critChance <= 0 {
		return false
	}
	r := float64(w.nextRoll(1000)) / 1000.0
	return r <= critChance
}

func (p *playerState) critChance() float64 {
	base := 0.15
	if p.profile != nil {
		base = p.profile.StatBonuses().TotalCritChance()
	}
	if p.sheet != nil {
		base += p.sheet.Value("crit_bonus")
	}
	if base < 0.05 {
		base = 0.05
	}
	if base > 0.90 {
		base = 0.90
	}
	return base
}

func (p *playerState) reactionMultiplier() float64 {
	mult := 1.0
	if p.profile != nil {
		mult = p.profile.StatBonuses().ReactionMultiplier()
	}
	if p.sheet != nil && p.sheet.HasTag("status.buff.flask.arcane") {
		mult *= 1.15
	}
	return mult
}

func (p *playerState) healMultiplier() float64 {
	mult := 1.0
	if p.profile != nil {
		mult = p.profile.StatBonuses().HealMultiplier()
	}
	if p.sheet != nil {
		if hm := p.sheet.Value("heal_mult"); hm > 0 {
			mult *= hm
		}
		if p.sheet.HasTag("status.buff.feast") {
			mult *= 1.10
		}
	}
	return mult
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
