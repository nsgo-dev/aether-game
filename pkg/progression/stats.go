package progression

import (
	"math"

	"github.com/nsgo-dev/aether-game/data"
)

// The character stat formulas documented in data/combat_rules.yaml. Every function here is the single implementation the simulation's damage, healing, mitigation, crit, dodge, cooldown and reaction math calls, and the character panel shows ComputeCombatStats' result as sent by the server.

// BuffInputs are the timed-buff contributions the simulation reads off a character's stat sheet.
type BuffInputs struct {
	DamageMult  float64 // stats.yaml damage_mult (1 = no buff)
	HealMult    float64 // stats.yaml heal_mult (1 = no buff)
	CritBonus   float64 // stats.yaml crit_bonus
	Feast       bool    // Starlight Feast: +10% damage and healing
	Surge       bool    // Arcane Surge: +0.10 crit damage
	HasteBuffs  int     // active haste buffs (Scroll of Haste, Arcane Flask), each x0.90 cooldowns
	ArcaneFlask bool    // Arcane Flask: x1.15 reactions
	Resolve     bool    // Taunt Resolve: +0.04 dodge
}

// NoBuffs is BuffInputs for a character without timed buffs.
var NoBuffs = BuffInputs{DamageMult: 1, HealMult: 1}

const (
	feastMult       = 1.10
	surgeCritDamage = 0.10
	hasteBuffScale  = 0.90
	arcaneFlaskMult = 1.15
	resolveDodge    = 0.04
	// healthPerLevel, manaPerLevel and powerPerLevel mirror the level terms of Profile.StatBonuses; TestLevelBonusesMatchProfile keeps them equal.
	healthPerLevel   = 18.0
	manaPerLevel     = 6.0
	powerPerLevel    = 5.0
	critHealMultBase = 1.50
)

func rules() *data.CombatRules { return data.CombatRulesData() }

func classProfile(classID string) data.ClassStatProfile {
	return rules().ClassProfiles[classID]
}

func positiveOr(v, def float64) float64 {
	if v > 0 {
		return v
	}
	return def
}

// AttackRating is attack = 100 + power, bounded by the attack stat's floor.
func AttackRating(b StatBonuses) float64 {
	r := rules().MustStat("attack")
	return r.Bound(r.Base + b.PowerBonus)
}

// DamageFactor is the outgoing damage multiplier: attack / 100 x (1 + talent damage%) x buff damage_mult x 1.10 with Starlight Feast.
func DamageFactor(b StatBonuses, buffs BuffInputs) float64 {
	f := AttackRating(b) / 100 * (1 + b.DamagePct) * positiveOr(buffs.DamageMult, 1)
	if buffs.Feast {
		f *= feastMult
	}
	return f
}

// HealingRating is healing = 100 + power, bounded by the healing stat's floor.
func HealingRating(b StatBonuses) float64 {
	r := rules().MustStat("healing")
	return r.Bound(r.Base + b.PowerBonus)
}

// HealFactor is the outgoing healing multiplier: healing / 100 x (1 + talent heal%) x buff heal_mult x 1.10 with Starlight Feast.
func HealFactor(b StatBonuses, buffs BuffInputs) float64 {
	f := HealingRating(b) / 100 * (1 + b.HealPct) * positiveOr(buffs.HealMult, 1)
	if buffs.Feast {
		f *= feastMult
	}
	return f
}

// MaxHealthFormula is class max health + b.MaxHealth, where Profile.StatBonuses already folds in 18 per level above 1 and the gear, enhancement, talent, guild and set health.
func MaxHealthFormula(classMaxHealth float64, b StatBonuses) float64 {
	return classMaxHealth + b.MaxHealth
}

// DefenseRating is the class defense from combat_rules.yaml classProfiles.
func DefenseRating(classID string) float64 {
	r := rules().MustStat("defense")
	return r.Base + classProfile(classID).Defense
}

// Mitigation is defense / (defense + k + kPerLevel x level), capped by the defense stat's cap.
func Mitigation(defense float64, level int) float64 {
	if defense <= 0 {
		return 0
	}
	r := rules().MustStat("defense")
	m := defense / (defense + r.Params["k"] + r.Params["kPerLevel"]*float64(max(1, level)))
	if r.Cap != nil && m > *r.Cap {
		m = *r.Cap
	}
	return m
}

// CritChance is 0.15 + gear and talent crit + buff crit_bonus, with diminishing returns above the soft cap, the hard cap and the floor.
func CritChance(b StatBonuses, buffs BuffInputs) float64 {
	r := rules().MustStat("crit_chance")
	return r.Bound(r.Base + b.CritChance + buffs.CritBonus)
}

// CritDamage is 1.65 + class crit damage + 0.10 with Arcane Surge, capped.
func CritDamage(classID string, buffs BuffInputs) float64 {
	r := rules().MustStat("crit_damage")
	v := r.Base + classProfile(classID).CritDamage
	if buffs.Surge {
		v += surgeCritDamage
	}
	return r.Bound(v)
}

// CritHealMultiplier is the flat critical heal multiplier.
func CritHealMultiplier() float64 { return critHealMultBase }

// CooldownScale is (1 - min(gear cooldown reduction, haste soft cap)) x 0.90 per haste buff, never below 1 - haste cap.
func CooldownScale(b StatBonuses, buffs BuffInputs) float64 {
	r := rules().MustStat("haste")
	gear := r.Bound(math.Max(0, b.CooldownPct))
	scale := 1 - gear
	for range buffs.HasteBuffs {
		scale *= hasteBuffScale
	}
	if r.Cap != nil && scale < 1-*r.Cap {
		scale = 1 - *r.Cap
	}
	return scale
}

// Haste is the cooldown reduction 1 - CooldownScale.
func Haste(b StatBonuses, buffs BuffInputs) float64 {
	return 1 - CooldownScale(b, buffs)
}

// ReactionMultiplier is elemental mastery: (1 + gear and talent reaction bonus) x 1.15 with the Arcane Flask, capped.
func ReactionMultiplier(b StatBonuses, buffs BuffInputs) float64 {
	r := rules().MustStat("elemental_mastery")
	v := r.Base + b.ReactionPct
	if buffs.ArcaneFlask {
		v *= arcaneFlaskMult
	}
	return r.Bound(v)
}

// DodgeChance is 0.05 + class dodge + 0.04 with Taunt Resolve, capped.
func DodgeChance(classID string, buffs BuffInputs) float64 {
	r := rules().MustStat("dodge")
	v := r.Base + classProfile(classID).Dodge
	if buffs.Resolve {
		v += resolveDodge
	}
	return r.Bound(v)
}

// CombatStats is a character's full computed stat sheet.
type CombatStats struct {
	Attack           float64
	Healing          float64
	MaxHealth        float64
	Defense          float64
	Mitigation       float64
	CritChance       float64
	CritDamage       float64
	Haste            float64
	ElementalMastery float64
	Dodge            float64
}

// ComputeCombatStats evaluates every stat formula for a character of classID at level with the given class base health, passive bonuses and active buffs.
func ComputeCombatStats(classID string, level int, classMaxHealth float64, b StatBonuses, buffs BuffInputs) CombatStats {
	def := DefenseRating(classID)
	return CombatStats{
		Attack:           AttackRating(b),
		Healing:          HealingRating(b),
		MaxHealth:        MaxHealthFormula(classMaxHealth, b),
		Defense:          def,
		Mitigation:       Mitigation(def, level),
		CritChance:       CritChance(b, buffs),
		CritDamage:       CritDamage(classID, buffs),
		Haste:            Haste(b, buffs),
		ElementalMastery: ReactionMultiplier(b, buffs),
		Dodge:            DodgeChance(classID, buffs),
	}
}

// EffectiveHealth is max health / (1 - mitigation): the raw damage it takes to kill a character, the tank balance band's measure.
func EffectiveHealth(maxHealth, mitigation float64) float64 {
	if mitigation >= 1 {
		return math.Inf(1)
	}
	return maxHealth / (1 - mitigation)
}

// LevelBonusesOnly returns the passive bonuses a character of level gets from leveling alone (no gear, talents or social bonuses), for equal-gear comparisons such as the class balance sim.
func LevelBonusesOnly(level int) StatBonuses {
	return StatBonuses{MaxHealth: float64(level-1) * healthPerLevel, MaxMana: float64(level-1) * manaPerLevel, PowerBonus: float64(level-1) * powerPerLevel}
}
