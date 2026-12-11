package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// skillElement returns the Genshin-style elemental affinity of one ability ID.
func skillElement(abilityID string) uint8 {
	switch abilityID {
	case "solar-burn", "celestial-bastion", "celestial-cataclysm":
		return protocol.ElementPyro
	case "frost-interrupt", "shield-slam", "radiant-bloom":
		return protocol.ElementCryo
	case "arcane-bolt", "starfall-burst", "storm-nova", "disrupt-bash":
		return protocol.ElementElectro
	case "radiant-bolt", "gale-shatter", "astral-benediction":
		return protocol.ElementAnemo
	default:
		return protocol.ElementNone
	}
}

// resolveElementalReaction combines an existing aura on a target with an
// incoming elemental hit, returning the resulting aura, bonus reaction damage,
// reaction label, and whether Superconduct exposed the target's defenses.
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
	case a == protocol.ElementPyro && b == protocol.ElementCryo:
		return protocol.ElementNone, math.Round(baseDmg * 0.80 * reactionMult), "Melt", false
	case a == protocol.ElementPyro && b == protocol.ElementElectro:
		return protocol.ElementNone, math.Round(baseDmg * 0.65 * reactionMult), "Overload", false
	case a == protocol.ElementCryo && b == protocol.ElementElectro:
		return protocol.ElementNone, math.Round(baseDmg * 0.45 * reactionMult), "Superconduct", true
	case b == protocol.ElementAnemo:
		return protocol.ElementNone, math.Round(baseDmg * 0.50 * reactionMult), "Swirl", false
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
