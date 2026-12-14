package progression_test

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestStatFormulaAttackAndHealing(t *testing.T) {
	b := progression.StatBonuses{PowerBonus: 35, DamagePct: 0.10, HealPct: 0.20}
	if got := progression.AttackRating(b); got != 135 {
		t.Fatalf("attack = %v, want 100 + 35", got)
	}
	if got := progression.DamageFactor(b, progression.NoBuffs); !near(got, 1.35*1.10) {
		t.Fatalf("damage factor = %v, want 1.35 x 1.10", got)
	}
	buffed := progression.NoBuffs
	buffed.DamageMult, buffed.Feast = 1.20, true
	if got := progression.DamageFactor(b, buffed); !near(got, 1.35*1.10*1.20*1.10) {
		t.Fatalf("buffed damage factor = %v", got)
	}
	if got := progression.HealFactor(b, progression.NoBuffs); !near(got, 1.35*1.20) {
		t.Fatalf("heal factor = %v, want 1.35 x 1.20", got)
	}
	// Floor: a huge negative power never drops attack below 25.
	if got := progression.AttackRating(progression.StatBonuses{PowerBonus: -500}); got != 25 {
		t.Fatalf("floored attack = %v, want 25", got)
	}
}

func TestStatFormulaDefenseMitigationAndCap(t *testing.T) {
	if got := progression.DefenseRating("vanguard"); got != 110 {
		t.Fatalf("vanguard defense = %v, want 110", got)
	}
	if got := progression.DefenseRating("arcanist"); got != 0 {
		t.Fatalf("arcanist defense = %v, want 0", got)
	}
	// 60 / (60 + 200 + 20 x 1)
	if got := progression.Mitigation(60, 1); !near(got, 60.0/280.0) {
		t.Fatalf("mitigation(60, 1) = %v", got)
	}
	// 60 / (60 + 200 + 20 x 10): mitigation shrinks as the level rises.
	if got := progression.Mitigation(60, 10); !near(got, 60.0/460.0) {
		t.Fatalf("mitigation(60, 10) = %v", got)
	}
	if got := progression.Mitigation(1e6, 1); got != 0.60 {
		t.Fatalf("mitigation cap = %v, want 0.60", got)
	}
	if got := progression.Mitigation(0, 1); got != 0 {
		t.Fatalf("mitigation without defense = %v", got)
	}
	if got := progression.EffectiveHealth(360, 0.25); got != 480 {
		t.Fatalf("effective health = %v, want 360 / 0.75", got)
	}
}

func TestStatFormulaCritChanceSoftCapCapAndFloor(t *testing.T) {
	if got := progression.CritChance(progression.StatBonuses{CritChance: 0.10}, progression.NoBuffs); !near(got, 0.25) {
		t.Fatalf("crit = %v, want 0.15 + 0.10", got)
	}
	buffs := progression.NoBuffs
	buffs.CritBonus = 0.06
	if got := progression.CritChance(progression.StatBonuses{}, buffs); !near(got, 0.21) {
		t.Fatalf("buffed crit = %v, want 0.21", got)
	}
	// Above the 50% soft cap only half the excess counts: 0.15 + 0.55 = 0.70 -> 0.50 + 0.10.
	if got := progression.CritChance(progression.StatBonuses{CritChance: 0.55}, progression.NoBuffs); !near(got, 0.60) {
		t.Fatalf("soft-capped crit = %v, want 0.60", got)
	}
	if got := progression.CritChance(progression.StatBonuses{CritChance: 5}, progression.NoBuffs); got != 0.75 {
		t.Fatalf("crit cap = %v, want the documented 0.75", got)
	}
	buffs.CritBonus = -1
	if got := progression.CritChance(progression.StatBonuses{}, buffs); got != 0.05 {
		t.Fatalf("crit floor = %v, want 0.05", got)
	}
}

func TestStatFormulaCritDamageHasteMasteryDodge(t *testing.T) {
	surge := progression.NoBuffs
	surge.Surge = true
	if got := progression.CritDamage("vanguard", progression.NoBuffs); !near(got, 1.65) {
		t.Fatalf("vanguard crit damage = %v", got)
	}
	if got := progression.CritDamage("arcanist", surge); !near(got, 1.85) {
		t.Fatalf("arcanist crit damage with surge = %v, want 1.65 + 0.10 + 0.10", got)
	}
	if r := data.CombatRulesData().MustStat("crit_damage"); *r.Cap != 2.5 || r.Bound(9) != 2.5 {
		t.Fatal("crit damage is not capped at 2.50")
	}

	if got := progression.CooldownScale(progression.StatBonuses{CooldownPct: 0.20}, progression.NoBuffs); !near(got, 0.80) {
		t.Fatalf("cooldown scale = %v, want 0.80", got)
	}
	// Gear reduction stops at 35%, each haste buff multiplies by 0.90, and the total is capped at 45% haste.
	if got := progression.CooldownScale(progression.StatBonuses{CooldownPct: 0.90}, progression.NoBuffs); !near(got, 0.65) {
		t.Fatalf("gear-capped cooldown scale = %v, want 0.65", got)
	}
	haste := progression.NoBuffs
	haste.HasteBuffs = 1
	if got := progression.CooldownScale(progression.StatBonuses{CooldownPct: 0.10}, haste); !near(got, 0.81) {
		t.Fatalf("cooldown scale with one haste buff = %v, want 0.90 x 0.90", got)
	}
	haste.HasteBuffs = 2
	if got := progression.Haste(progression.StatBonuses{CooldownPct: 0.35}, haste); !near(got, 0.45) {
		t.Fatalf("haste = %v, want the 45%% cap", got)
	}

	flask := progression.NoBuffs
	flask.ArcaneFlask = true
	if got := progression.ReactionMultiplier(progression.StatBonuses{ReactionPct: 0.20}, flask); !near(got, 1.2*1.15) {
		t.Fatalf("elemental mastery = %v", got)
	}
	if got := progression.ReactionMultiplier(progression.StatBonuses{ReactionPct: 9}, progression.NoBuffs); got != 2.5 {
		t.Fatalf("elemental mastery cap = %v, want 2.50", got)
	}

	resolve := progression.NoBuffs
	resolve.Resolve = true
	if got := progression.DodgeChance("vanguard", resolve); !near(got, 0.13) {
		t.Fatalf("vanguard dodge with resolve = %v, want 0.05 + 0.04 + 0.04", got)
	}
	if got := progression.DodgeChance("cleric", progression.NoBuffs); !near(got, 0.05) {
		t.Fatalf("cleric dodge = %v", got)
	}
	if r := data.CombatRulesData().MustStat("dodge"); r.Bound(1) != 0.30 {
		t.Fatal("dodge is not capped at 30%")
	}
}

func TestComputeCombatStatsMatchesProfile(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "StatSheet", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Level = 5
	b := p.StatBonuses()
	cls := bundle.ClassByIndex(0)
	st := progression.ComputeCombatStats(cls.ID, p.Level, cls.MaxHealth, b, progression.NoBuffs)
	if st.MaxHealth != cls.MaxHealth+b.MaxHealth || st.Attack != 100+b.PowerBonus || st.Defense != 110 {
		t.Fatalf("stat sheet %+v does not follow the profile bonuses %+v", st, b)
	}
	if !near(st.Mitigation, progression.Mitigation(110, 5)) || !near(st.CritChance, progression.CritChance(b, progression.NoBuffs)) {
		t.Fatalf("stat sheet %+v disagrees with the formulas", st)
	}
}

func TestLevelBonusesMatchProfile(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Leveler", 2)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	// The starter gear is the same at both levels, so the difference is the level terms alone.
	lv1 := p.StatBonuses()
	p.Level = 7
	lv7 := p.StatBonuses()
	want := progression.LevelBonusesOnly(7)
	if !near(lv7.MaxHealth-lv1.MaxHealth, want.MaxHealth) || !near(lv7.MaxMana-lv1.MaxMana, want.MaxMana) || !near(lv7.PowerBonus-lv1.PowerBonus, want.PowerBonus) {
		t.Fatalf("level 1 -> 7 bonus delta (%v hp, %v mana, %v power), LevelBonusesOnly %+v", lv7.MaxHealth-lv1.MaxHealth, lv7.MaxMana-lv1.MaxMana, lv7.PowerBonus-lv1.PowerBonus, want)
	}
}
