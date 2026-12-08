package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// skillElement returns the Genshin-style elemental affinity of one ability ID.
func skillElement(abilityID string) uint8 {
	switch abilityID {
	case "solar-burn", "starfall-burst":
		return protocol.ElementPyro
	case "frost-interrupt":
		return protocol.ElementCryo
	case "arcane-bolt", "radiant-bolt":
		return protocol.ElementElectro
	case "shield-slam", "disrupt-bash":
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
	if p.profile == nil {
		return 0.15
	}
	return p.profile.StatBonuses().TotalCritChance()
}

func (p *playerState) reactionMultiplier() float64 {
	if p.profile == nil {
		return 1.0
	}
	return p.profile.StatBonuses().ReactionMultiplier()
}

func (p *playerState) healMultiplier() float64 {
	if p.profile == nil {
		return 1.0
	}
	return p.profile.StatBonuses().HealMultiplier()
}
