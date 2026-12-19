package data

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/stats"
	"go.yaml.in/yaml/v3"
)

//go:embed combat_rules.yaml
var combatRulesRaw []byte

// CombatRulesVersion is the combat_rules.yaml schema version.
const CombatRulesVersion = 1

// StatRule defines one character stat: its documented formula and the floor, soft cap and hard cap the formula's result obeys.
type StatRule struct {
	ID      string   `yaml:"id"`
	Label   string   `yaml:"label"`
	Kind    string   `yaml:"kind"` // primary | secondary
	Base    float64  `yaml:"base"`
	Floor   *float64 `yaml:"floor,omitempty"`
	SoftCap *float64 `yaml:"softCap,omitempty"`
	// SoftCapRate is the share of the value above SoftCap that still counts (0 makes SoftCap a hard limit on that part).
	SoftCapRate float64            `yaml:"softCapRate,omitempty"`
	Cap         *float64           `yaml:"cap,omitempty"`
	Params      map[string]float64 `yaml:"params,omitempty"`
	Formula     string             `yaml:"formula"`
}

// Bound applies the rule's soft cap, hard cap and floor to v, in that order.
func (r StatRule) Bound(v float64) float64 {
	if r.SoftCap != nil && v > *r.SoftCap {
		v = *r.SoftCap + (v-*r.SoftCap)*r.SoftCapRate
	}
	if r.Cap != nil && v > *r.Cap {
		v = *r.Cap
	}
	if r.Floor != nil && v < *r.Floor {
		v = *r.Floor
	}
	return v
}

// ClassStatProfile holds the class-specific inputs of the stat formulas.
type ClassStatProfile struct {
	Defense    float64 `yaml:"defense,omitempty"`
	Dodge      float64 `yaml:"dodge,omitempty"`
	CritDamage float64 `yaml:"critDamage,omitempty"`
}

// CCKindDef is one crowd control kind: the status tag its effects grant and what it blocks.
type CCKindDef struct {
	ID         string   `yaml:"id"`
	Tag        string   `yaml:"tag"`
	Effects    []string `yaml:"effects"`
	BlocksMove bool     `yaml:"blocksMove,omitempty"`
	BlocksCast bool     `yaml:"blocksCast,omitempty"`
}

// DRRules are the PvP diminishing returns of crowd control.
type DRRules struct {
	Factors     []float64 `yaml:"factors"`
	ImmunitySec float64   `yaml:"immunitySec"`
	ResetSec    float64   `yaml:"resetSec"`
}

// BossCCException documents one crowd control kind bosses are not immune to.
type BossCCException struct {
	Kind   string `yaml:"kind"`
	Reason string `yaml:"reason"`
}

// CrowdControlRules groups the crowd control kinds, PvP diminishing returns and boss immunity.
type CrowdControlRules struct {
	Kinds              []CCKindDef       `yaml:"kinds"`
	DiminishingReturns DRRules           `yaml:"diminishingReturns"`
	BossImmune         bool              `yaml:"bossImmune"`
	BossExceptions     []BossCCException `yaml:"bossExceptions"`
}

// ReactionRule is one elemental reaction.
type ReactionRule struct {
	ID          string    `yaml:"id"`
	Label       string    `yaml:"label"`
	Elements    [2]string `yaml:"elements,flow"`
	DamageMult  float64   `yaml:"damageMult"`
	ApplyEffect string    `yaml:"applyEffect,omitempty"`
	ICDSec      float64   `yaml:"icdSec"`
	Description string    `yaml:"description"`
}

// Matches reports whether an aura of element a hit by element b (or the reverse) triggers r. "any" matches every element other than the rule's other element.
func (r ReactionRule) Matches(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	match := func(x, y string) bool {
		if r.Elements[0] != x {
			return false
		}
		return r.Elements[1] == y || (r.Elements[1] == "any" && y != r.Elements[0])
	}
	return match(a, b) || match(b, a)
}

// ResurrectRules configure the ally resurrection spell.
type ResurrectRules struct {
	Label       string   `yaml:"label"`
	Classes     []string `yaml:"classes"`
	Range       float64  `yaml:"range"`
	ManaCost    float64  `yaml:"manaCost"`
	CooldownSec float64  `yaml:"cooldownSec"`
	HealthPct   float64  `yaml:"healthPct"`
}

// DeathRules configure release, the death cost, respawn protection and resurrection.
type DeathRules struct {
	AutoReleaseSec   float64        `yaml:"autoReleaseSec"`
	ReleaseHealthPct float64        `yaml:"releaseHealthPct"`
	CostEffect       string         `yaml:"costEffect"`
	ImmunitySec      float64        `yaml:"immunitySec"`
	Resurrect        ResurrectRules `yaml:"resurrect"`
}

// CastingRules configure cast validation.
type CastingRules struct {
	EyeHeight float64 `yaml:"eyeHeight"`
	LoSStep   float64 `yaml:"losStep"`
}

// MovementRules configure the server movement speed check.
type MovementRules struct {
	SpeedTolerance float64 `yaml:"speedTolerance"`
}

// CombatRules is the root document of combat_rules.yaml.
type CombatRules struct {
	Version       int                         `yaml:"version"`
	Stats         []StatRule                  `yaml:"stats"`
	ClassProfiles map[string]ClassStatProfile `yaml:"classProfiles"`
	CrowdControl  CrowdControlRules           `yaml:"crowdControl"`
	Reactions     []ReactionRule              `yaml:"reactions"`
	Death         DeathRules                  `yaml:"death"`
	Casting       CastingRules                `yaml:"casting"`
	Movement      MovementRules               `yaml:"movement"`
}

// Stat returns the rule with id; ok is false for an unknown stat.
func (c *CombatRules) Stat(id string) (StatRule, bool) {
	for _, s := range c.Stats {
		if s.ID == id {
			return s, true
		}
	}
	return StatRule{}, false
}

// MustStat returns the rule with id and panics when it is missing; Load guarantees every stat the formulas use exists.
func (c *CombatRules) MustStat(id string) StatRule {
	s, ok := c.Stat(id)
	if !ok {
		panic("data: combat_rules.yaml has no stat " + id)
	}
	return s
}

// CCKind returns the crowd control kind with id.
func (c *CombatRules) CCKind(id string) (CCKindDef, bool) {
	for _, k := range c.CrowdControl.Kinds {
		if k.ID == id {
			return k, true
		}
	}
	return CCKindDef{}, false
}

// CCKindOfEffect returns the crowd control kind an effect inflicts, if any.
func (c *CombatRules) CCKindOfEffect(effect string) (CCKindDef, bool) {
	for _, k := range c.CrowdControl.Kinds {
		if slices.Contains(k.Effects, effect) {
			return k, true
		}
	}
	return CCKindDef{}, false
}

// BossCCAllowed reports whether a boss accepts crowd control kind id (always true when bossImmune is off).
func (c *CombatRules) BossCCAllowed(id string) bool {
	if !c.CrowdControl.BossImmune {
		return true
	}
	for _, e := range c.CrowdControl.BossExceptions {
		if e.Kind == id {
			return true
		}
	}
	return false
}

// RequiredStats lists the stat ids pkg/progression/stats.go implements; Load refuses a file that drops one.
var RequiredStats = []string{"attack", "healing", "max_health", "defense", "crit_chance", "crit_damage", "haste", "elemental_mastery", "dodge"}

var (
	combatRulesOnce sync.Once
	combatRules     *CombatRules
	combatRulesErr  error
)

// LoadCombatRules parses and validates the embedded combat_rules.yaml once and returns the shared, read-only result.
func LoadCombatRules() (*CombatRules, error) {
	combatRulesOnce.Do(func() {
		combatRules, combatRulesErr = parseCombatRules(combatRulesRaw)
	})
	return combatRules, combatRulesErr
}

// CombatRulesData returns the embedded combat rules and panics if they do not load; data tests guarantee they do.
func CombatRulesData() *CombatRules {
	c, err := LoadCombatRules()
	if err != nil {
		panic(err)
	}
	return c
}

func parseCombatRules(raw []byte) (*CombatRules, error) {
	var c CombatRules
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("data: parse combat_rules.yaml: %w", err)
	}
	statsRaw, err := embeddedFS.ReadFile("stats.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read stats.yaml: %w", err)
	}
	sheetRaw, err := StatsSheetYAML(statsRaw)
	if err != nil {
		return nil, err
	}
	statsFile, err := stats.Parse(sheetRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse stats.yaml: %w", err)
	}
	effects := make(map[string]stats.Effect, len(statsFile.Effects))
	for _, e := range statsFile.Effects {
		effects[e.Name] = e
	}
	if err := validateCombatRules(&c, effects); err != nil {
		return nil, fmt.Errorf("data: combat_rules.yaml: %w", err)
	}
	return &c, nil
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func validateCombatRules(c *CombatRules, effects map[string]stats.Effect) error {
	if c.Version != CombatRulesVersion {
		return fmt.Errorf("version %d, want %d", c.Version, CombatRulesVersion)
	}
	seen := map[string]bool{}
	for _, s := range c.Stats {
		if s.ID == "" || seen[s.ID] {
			return fmt.Errorf("stat id %q empty or duplicated", s.ID)
		}
		seen[s.ID] = true
		if s.Kind != "primary" && s.Kind != "secondary" {
			return fmt.Errorf("stat %s: kind %q must be primary or secondary", s.ID, s.Kind)
		}
		if s.Formula == "" || s.Label == "" {
			return fmt.Errorf("stat %s: needs a label and a documented formula", s.ID)
		}
		if !finite(s.Base) || s.SoftCapRate < 0 || s.SoftCapRate > 1 {
			return fmt.Errorf("stat %s: base must be finite and softCapRate within [0, 1]", s.ID)
		}
		if s.Cap != nil && s.Floor != nil && *s.Cap < *s.Floor {
			return fmt.Errorf("stat %s: cap below floor", s.ID)
		}
		if s.SoftCap != nil && s.Cap != nil && *s.SoftCap > *s.Cap {
			return fmt.Errorf("stat %s: softCap above cap", s.ID)
		}
	}
	for _, id := range RequiredStats {
		if !seen[id] {
			return fmt.Errorf("missing stat %q", id)
		}
	}
	// Percentage stats must be capped: an uncapped rate would let gear stacking reach 100%.
	for _, id := range []string{"defense", "crit_chance", "crit_damage", "haste", "elemental_mastery", "dodge"} {
		if s, _ := c.Stat(id); s.Cap == nil {
			return fmt.Errorf("stat %s needs a cap", id)
		}
	}
	if d, _ := c.Stat("defense"); d.Params["k"] <= 0 || d.Params["kPerLevel"] < 0 {
		return errors.New("defense needs params k > 0 and kPerLevel >= 0")
	}
	for id, p := range c.ClassProfiles {
		if p.Defense < 0 || p.Dodge < 0 || p.CritDamage < 0 {
			return fmt.Errorf("class profile %s: negative input", id)
		}
	}

	cc := c.CrowdControl
	kinds := map[string]bool{}
	for _, k := range cc.Kinds {
		if k.ID == "" || kinds[k.ID] || k.Tag == "" || len(k.Effects) == 0 {
			return fmt.Errorf("crowd control kind %q needs a unique id, a tag and effects", k.ID)
		}
		kinds[k.ID] = true
		for _, name := range k.Effects {
			e, ok := effects[name]
			if !ok {
				return fmt.Errorf("crowd control %s: unknown effect %q", k.ID, name)
			}
			if e.EffectiveKind() != stats.EffectTimed || !slices.Contains(e.GrantTags, k.Tag) {
				return fmt.Errorf("crowd control %s: effect %q must be timed and grant %s", k.ID, name, k.Tag)
			}
			if e.Stacking == nil || e.Stacking.Limit != 1 {
				return fmt.Errorf("crowd control %s: effect %q must not stack", k.ID, name)
			}
		}
	}
	for _, want := range []string{"stun", "root", "slow", "silence"} {
		if !kinds[want] {
			return fmt.Errorf("crowd control kind %q missing", want)
		}
	}
	dr := cc.DiminishingReturns
	if len(dr.Factors) == 0 || dr.Factors[0] != 1 || dr.ImmunitySec <= 0 || dr.ResetSec <= 0 {
		return errors.New("diminishingReturns needs factors starting at 1, immunitySec > 0 and resetSec > 0")
	}
	for i := 1; i < len(dr.Factors); i++ {
		if dr.Factors[i] <= 0 || dr.Factors[i] >= dr.Factors[i-1] {
			return errors.New("diminishingReturns factors must strictly decrease and stay above 0")
		}
	}
	for _, e := range cc.BossExceptions {
		if e.Reason == "" || (e.Kind != "interrupt" && !kinds[e.Kind]) {
			return fmt.Errorf("boss exception %q needs a known kind and a documented reason", e.Kind)
		}
	}

	elements := []string{"ember", "frost", "storm", "gale"}
	reactions := map[string]bool{}
	for _, r := range c.Reactions {
		if r.ID == "" || reactions[r.ID] || r.Label == "" || r.Description == "" {
			return fmt.Errorf("reaction %q needs a unique id, a label and a description", r.ID)
		}
		reactions[r.ID] = true
		if !slices.Contains(elements, r.Elements[0]) || (r.Elements[1] != "any" && !slices.Contains(elements, r.Elements[1])) || r.Elements[0] == r.Elements[1] {
			return fmt.Errorf("reaction %s: invalid elements %v", r.ID, r.Elements)
		}
		if !(r.DamageMult > 0) || !finite(r.DamageMult) || !(r.ICDSec > 0) {
			return fmt.Errorf("reaction %s: damageMult and icdSec must be > 0", r.ID)
		}
		if r.ApplyEffect != "" {
			if _, ok := effects[r.ApplyEffect]; !ok {
				return fmt.Errorf("reaction %s: unknown effect %q", r.ID, r.ApplyEffect)
			}
		}
	}
	if len(c.Reactions) < 4 {
		return errors.New("at least 4 reactions are required")
	}
	// Every pair of distinct elements must resolve to exactly one reaction.
	for i, a := range elements {
		for _, b := range elements[i+1:] {
			n := 0
			for _, r := range c.Reactions {
				if r.Matches(a, b) {
					n++
				}
			}
			if n != 1 {
				return fmt.Errorf("element pair %s+%s matches %d reactions, want 1", a, b, n)
			}
		}
	}

	d := c.Death
	if d.AutoReleaseSec <= 0 || d.ReleaseHealthPct <= 0 || d.ReleaseHealthPct > 1 || d.ImmunitySec < 3 {
		return errors.New("death needs autoReleaseSec > 0, releaseHealthPct in (0, 1] and immunitySec >= 3")
	}
	if e, ok := effects[d.CostEffect]; !ok || e.EffectiveKind() != stats.EffectTimed {
		return fmt.Errorf("death costEffect %q must be a timed stats.yaml effect", d.CostEffect)
	}
	rs := d.Resurrect
	if rs.Label == "" || len(rs.Classes) == 0 || rs.Range <= 0 || rs.ManaCost < 0 || rs.CooldownSec <= 0 || rs.HealthPct <= 0 || rs.HealthPct > 1 {
		return errors.New("death.resurrect needs a label, classes, range > 0, cooldownSec > 0 and healthPct in (0, 1]")
	}
	if c.Casting.EyeHeight <= 0 || c.Casting.LoSStep <= 0 {
		return errors.New("casting needs eyeHeight and losStep > 0")
	}
	if c.Movement.SpeedTolerance <= 0 || c.Movement.SpeedTolerance >= 1 {
		return errors.New("movement.speedTolerance must be within (0, 1)")
	}
	return nil
}
