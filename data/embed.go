// Package data embeds and validates the shared YAML gameplay configuration used
// by both the authoritative simulation server and the client HUD.
package data

import (
	"embed"
	"fmt"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/ability"
	"github.com/nsgo-dev/nsgo-game/pkg/dialogue"
	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
	"go.yaml.in/yaml/v3"
)

//go:embed stats.yaml abilities.yaml classes.yaml items.yaml item_meta.yaml loot.yaml quests.yaml encounters.yaml recipes.yaml talents.yaml shop.yaml npc.yarn enhance.yaml
var embeddedFS embed.FS

// EnhanceCost is the price of one enhancement from level From to From+1.
type EnhanceCost struct {
	From   int `yaml:"from"`
	Gold   int `yaml:"gold"`
	Shards int `yaml:"shards"`
}

// EnhanceGain is the stat gain one enhancement level adds to its slot.
type EnhanceGain struct {
	Health      float64 `yaml:"health"`
	Power       float64 `yaml:"power"`
	ItemStatPct float64 `yaml:"itemStatPct"`
}

// EnhanceCurveDef is enhance.yaml: the per-level cost table, the per-level stat gain and the failure rule of equipment slot enhancement.
type EnhanceCurveDef struct {
	Version     int           `yaml:"version"`
	FailureRule string        `yaml:"failureRule"`
	MaxLevel    int           `yaml:"maxLevel"`
	Costs       []EnhanceCost `yaml:"costs"`
	PerLevel    EnhanceGain   `yaml:"perLevel"`
}

// Cost returns the gold and shard price of raising a slot from lvl to lvl+1 (lvl clamped into the table).
func (c EnhanceCurveDef) Cost(lvl int) (gold, shards int) {
	lvl = min(max(lvl, 0), len(c.Costs)-1)
	return c.Costs[lvl].Gold, c.Costs[lvl].Shards
}

func parseEnhanceCurve() (EnhanceCurveDef, error) {
	raw, err := embeddedFS.ReadFile("enhance.yaml")
	if err != nil {
		return EnhanceCurveDef{}, fmt.Errorf("data: read enhance.yaml: %w", err)
	}
	var c EnhanceCurveDef
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return EnhanceCurveDef{}, fmt.Errorf("data: parse enhance.yaml: %w", err)
	}
	if c.Version != 1 || c.FailureRule != "none" || c.MaxLevel <= 0 || len(c.Costs) != c.MaxLevel {
		return EnhanceCurveDef{}, fmt.Errorf("data: invalid enhance.yaml (version %d, failureRule %q, maxLevel %d, %d cost rows)", c.Version, c.FailureRule, c.MaxLevel, len(c.Costs))
	}
	for i, row := range c.Costs {
		if row.From != i || row.Gold <= 0 || row.Shards <= 0 {
			return EnhanceCurveDef{}, fmt.Errorf("data: enhance.yaml cost row %d is %+v", i, row)
		}
		if i > 0 && (row.Gold <= c.Costs[i-1].Gold || row.Shards < c.Costs[i-1].Shards) {
			return EnhanceCurveDef{}, fmt.Errorf("data: enhance.yaml costs must rise with level (row %d)", i)
		}
	}
	if c.PerLevel.Health <= 0 || c.PerLevel.Power <= 0 || c.PerLevel.ItemStatPct <= 0 {
		return EnhanceCurveDef{}, fmt.Errorf("data: enhance.yaml perLevel gains must be positive")
	}
	return c, nil
}

var (
	enhanceOnce  sync.Once
	enhanceCurve EnhanceCurveDef
	enhanceErr   error
)

// EnhanceCurve returns the validated enhance.yaml table. The file is embedded and checked by Load and the data tests, so an invalid table is a build defect and panics here.
func EnhanceCurve() EnhanceCurveDef {
	enhanceOnce.Do(func() { enhanceCurve, enhanceErr = parseEnhanceCurve() })
	if enhanceErr != nil {
		panic(enhanceErr)
	}
	return enhanceCurve
}

// SkillKind classifies how a skill chooses its target and triggers extra encounter rules.
type SkillKind string

const (
	SkillDamage    SkillKind = "damage"
	SkillTaunt     SkillKind = "taunt"
	SkillSelfBuff  SkillKind = "self-buff"
	SkillInterrupt SkillKind = "interrupt"
	SkillHealAlly  SkillKind = "heal-ally"
	SkillDispel    SkillKind = "dispel"
	SkillPartyBuff SkillKind = "party-buff"
	SkillAoE       SkillKind = "aoe"
	SkillBurst     SkillKind = "burst"
)

// Valid reports whether k is a recognized skill kind.
func (k SkillKind) Valid() bool {
	switch k {
	case SkillDamage, SkillTaunt, SkillSelfBuff, SkillInterrupt, SkillHealAlly, SkillDispel, SkillPartyBuff, SkillAoE, SkillBurst:
		return true
	default:
		return false
	}
}

// SkillSlotDef binds one of a class's 6 action-bar slots to an ability ID and combat tuning.
//
// Cooldowns and cast times live on the ability in abilities.yaml. The numeric coefficients the simulation applies on top of the ability (base power, heal, shield, combo finisher, on-hit and party effects) live here because ability.Parse refuses unknown fields, so abilities.yaml cannot carry game-specific tuning (https://github.com/nsgo-dev/nsgo-game/issues/3908).
type SkillSlotDef struct {
	ID          string    `yaml:"id"`
	Label       string    `yaml:"label"`
	Kind        SkillKind `yaml:"kind"`
	Element     string    `yaml:"element,omitempty"`
	ManaCost    float64   `yaml:"manaCost"`
	EnergyCost  float64   `yaml:"energyCost,omitempty"`
	EnergyGain  float64   `yaml:"energyGain,omitempty"`
	Threat      int32     `yaml:"threat"`
	Range       float64   `yaml:"range"`
	AoERadius   float64   `yaml:"aoeRadius,omitempty"`
	Description string    `yaml:"description,omitempty"`

	// Power is the base damage of one hit before damage multipliers, rank, combo, variance and crit. Damage, interrupt, aoe and burst skills need it.
	Power float64 `yaml:"power,omitempty"`
	// Heal is the base direct heal before heal multipliers, rank and crit. Heal-ally and dispel skills heal their target; party-buff skills heal the caster; aoe and burst skills heal every group member in range.
	Heal float64 `yaml:"heal,omitempty"`
	// ShieldPct grants an absorb shield worth this fraction of max health for ShieldSec seconds: to the caster for self-buff skills, to every group member in range for party-buff, aoe and burst skills.
	ShieldPct float64 `yaml:"shieldPct,omitempty"`
	ShieldSec float64 `yaml:"shieldSec,omitempty"`
	// GuaranteedCrit makes every hit of the skill a critical hit.
	GuaranteedCrit bool `yaml:"guaranteedCrit,omitempty"`
	// Cleanse removes curses from every group member the skill heals.
	Cleanse bool `yaml:"cleanse,omitempty"`
	// OnHitEffects are stats.yaml effects applied to every enemy the skill damages, in order.
	OnHitEffects []string `yaml:"onHitEffects,omitempty,flow"`
	// PartyEffects are stats.yaml effects applied to every group member in range, in order.
	PartyEffects []string `yaml:"partyEffects,omitempty,flow"`
	// ComboFinisherMult, ComboFinisherEnergy and ComboWindowSec tune the 3-hit normal-attack chain of slot 1: the third hit within the window deals ComboFinisherMult damage and grants ComboFinisherEnergy extra energy.
	ComboFinisherMult   float64 `yaml:"comboFinisherMult,omitempty"`
	ComboFinisherEnergy float64 `yaml:"comboFinisherEnergy,omitempty"`
	ComboWindowSec      float64 `yaml:"comboWindowSec,omitempty"`

	// AppliesTargetEffect reports whether the ability's abilities.yaml definition subtracts (damage) or adds (heal) exactly Power or Heal on its target through an instant `to: target` effect before the simulation resolves the skill. Load computes it.
	AppliesTargetEffect bool `yaml:"-"`
}

// SupportRadius returns the radius around the caster in which a group heal, buff, shield or cleanse from this skill reaches allies: AoERadius when set, otherwise Range.
func (s SkillSlotDef) SupportRadius() float64 {
	if s.AoERadius > 0 {
		return s.AoERadius
	}
	return s.Range
}

// ClassDef defines a playable combat role and its starting tuning values.
type ClassDef struct {
	ID               string         `yaml:"id"`
	Name             string         `yaml:"name"`
	Role             string         `yaml:"role"`
	MaxHealth        float64        `yaml:"maxHealth"`
	MaxMana          float64        `yaml:"maxMana"`
	MoveSpeed        float64        `yaml:"moveSpeed"`
	ThreatMultiplier float64        `yaml:"threatMultiplier"`
	AccentHex        string         `yaml:"accentHex"`
	Skills           []SkillSlotDef `yaml:"skills"`
}

// AbilityIDs returns the 6 ability IDs configured for this class.
func (c ClassDef) AbilityIDs() [6]string {
	var out [6]string
	for i := range min(6, len(c.Skills)) {
		out[i] = c.Skills[i].ID
	}
	return out
}

// ClassCatalog is the root document of classes.yaml.
type ClassCatalog struct {
	Version int        `yaml:"version"`
	Classes []ClassDef `yaml:"classes"`
}

// EncounterDef defines one playable dungeon or raid boss encounter, its loot table, and boss mechanics.
type EncounterDef struct {
	ID          string  `yaml:"id"`
	Name        string  `yaml:"name"`
	BossID      string  `yaml:"bossID"`
	BossName    string  `yaml:"bossName"`
	BossMaxHP   float64 `yaml:"bossMaxHP"`
	LootTable   string  `yaml:"lootTable"`
	Theme       string  `yaml:"theme"`
	HasAdds     bool    `yaml:"hasAdds"`
	AddName     string  `yaml:"addName"`
	AddMaxHP    float64 `yaml:"addMaxHP"`
	AddCount    int     `yaml:"addCount"`
	IsRaid      bool    `yaml:"isRaid,omitempty"`
	PartySize   int     `yaml:"partySize,omitempty"`
	RaidBossIdx int     `yaml:"raidBossIdx,omitempty"`
	EnrageSec   int     `yaml:"enrageSec,omitempty"`
	// TrashLootTable is rolled by every eligible killer of the encounter's once-per-run adds outside a wing's own packs: the vanguard pair and the phase crystals.
	TrashLootTable string `yaml:"trashLootTable"`
	// Boss is the resolved boss tuning: bossDefaults with this encounter's `boss:` overrides applied. Load fills it.
	Boss BossTuning `yaml:"-"`
	// Wing is the ordered trash-pack and boss route of a 5-player wing (the encounter's `wing:` block); nil for raid bosses. Load fills it.
	Wing *WingRoute `yaml:"-"`
}

// BossMechanicKind names the reusable boss mechanic primitive a mechanic is built from.
type BossMechanicKind string

const (
	// MechNova is a telegraphed circle on a player that hits everyone still inside when the cast ends.
	MechNova BossMechanicKind = "nova"
	// MechInterrupt is an interruptible cast that hits its target, or the whole party when PartyWide, if nobody interrupts it.
	MechInterrupt BossMechanicKind = "interrupt"
	// MechStack is a soak circle on a marked player whose Damage is split among everyone inside.
	MechStack BossMechanicKind = "stack"
	// MechTankBuster is a heavy hit on the boss's current threat target.
	MechTankBuster BossMechanicKind = "tank-buster"
	// MechDonut is an expanding ring around the boss: players inside InnerRadius or beyond Radius are safe.
	MechDonut BossMechanicKind = "donut"
	// MechOrbs spawns Count explosive orbs that detonate on the whole party after FuseSec unless killed.
	MechOrbs BossMechanicKind = "orbs"
	// MechAdds summons Count extra adds that fight alongside the boss.
	MechAdds BossMechanicKind = "adds"
)

// Valid reports whether k is a recognized mechanic primitive.
func (k BossMechanicKind) Valid() bool {
	switch k {
	case MechNova, MechInterrupt, MechStack, MechTankBuster, MechDonut, MechOrbs, MechAdds:
		return true
	default:
		return false
	}
}

// Nova target selectors.
const (
	MechTargetThreat   = "threat"
	MechTargetFarthest = "farthest"
)

// BossMechanic is one boss cast in a rotation: a primitive plus its parameters.
type BossMechanic struct {
	ID       string           `yaml:"id"`
	Kind     BossMechanicKind `yaml:"kind"`
	CastName string           `yaml:"castName"`
	CastSec  float64          `yaml:"castSec"`
	// Damage is the hit per player; for stack it is the total split among soakers; for orbs it is each orb's detonation.
	Damage float64 `yaml:"damage,omitempty"`
	// Radius is the nova, stack or tank-buster telegraph radius, or the donut's outer radius.
	Radius float64 `yaml:"radius,omitempty"`
	// InnerRadius is the donut's safe inner radius; snapshots carry it as BossSnapshot.TelegraphInnerRadius so the client draws the safe ring at this size.
	InnerRadius float64 `yaml:"innerRadius,omitempty"`
	// Knockback pushes donut victims outward by this many meters.
	Knockback float64 `yaml:"knockback,omitempty"`
	// Target selects the nova's victim: "threat" (default) or "farthest" alive player.
	Target string `yaml:"target,omitempty"`
	// PartyWide makes an interrupt cast hit every alive player instead of its target.
	PartyWide bool `yaml:"partyWide,omitempty"`
	// Curse applies abyssal-curse to every player an interrupt cast hits.
	Curse bool `yaml:"curse,omitempty"`
	// Sunder applies sunder-armor to the tank-buster victim.
	Sunder bool `yaml:"sunder,omitempty"`
	// MinSoakers, when > 0, makes a stack with fewer soakers fail: every alive player takes FailDamage instead of the split.
	MinSoakers int     `yaml:"minSoakers,omitempty"`
	FailDamage float64 `yaml:"failDamage,omitempty"`
	// Count, AddName, AddHP and FuseSec configure orbs and adds. AddHP is scaled by difficulty.
	Count   int     `yaml:"count,omitempty"`
	AddName string  `yaml:"addName,omitempty"`
	AddHP   float64 `yaml:"addHP,omitempty"`
	FuseSec float64 `yaml:"fuseSec,omitempty"`
	// AddDamage is the melee swing of each helper an adds mechanic summons; 0 uses the boss tuning's addDamage.
	AddDamage float64 `yaml:"addDamage,omitempty"`
	// HardOnly limits the mechanic to raids and Heroic or harder difficulties.
	HardOnly bool `yaml:"hardOnly,omitempty"`
	// Signature marks the boss-specific mechanic that sets this encounter apart.
	Signature bool `yaml:"signature,omitempty"`
	// Role marks a must-handle role check (MechRoleInterrupt or MechRoleSoak). From Heroic up, failing it costs every alive player FailPct of their max health on top of the mechanic's own damage.
	Role    string  `yaml:"role,omitempty"`
	FailPct float64 `yaml:"failPct,omitempty"`
}

// Role mechanic kinds (BossMechanic.Role).
const (
	// MechRoleInterrupt is an interruptible cast that must be interrupted.
	MechRoleInterrupt = "interrupt"
	// MechRoleSoak is a stack that needs at least MinSoakers players inside it.
	MechRoleSoak = "soak"
	// MinRoleFailPct is the smallest group penalty (share of max health) a role mechanic may carry.
	MinRoleFailPct = 0.25
)

// BossRotation lists mechanic IDs cast in order; Phase2 is used from phase 2 on.
type BossRotation struct {
	Phase1 []string `yaml:"phase1"`
	Phase2 []string `yaml:"phase2"`
}

// BossTuning holds every number the simulation uses to run one boss.
type BossTuning struct {
	MoveSpeed           float64 `yaml:"moveSpeed"`
	MeleeRange          float64 `yaml:"meleeRange"`
	MeleeDamage         float64 `yaml:"meleeDamage"`
	MeleeP1Sec          float64 `yaml:"meleeP1Sec"`
	MeleeP2Sec          float64 `yaml:"meleeP2Sec"`
	AbilityP1Sec        float64 `yaml:"abilityP1Sec"`
	AbilityP2Sec        float64 `yaml:"abilityP2Sec"`
	AbilityP3Mult       float64 `yaml:"abilityP3Mult"`
	OpeningMeleeSec     float64 `yaml:"openingMeleeSec"`
	OpeningAbilitySec   float64 `yaml:"openingAbilitySec"`
	InterruptLockoutSec float64 `yaml:"interruptLockoutSec"`
	// Phase2Pct is the HP fraction for phase 2 on Normal 5-player runs; Phase2PctHard on raids and Heroic+. Phase3Pct starts phase 3 on raids and Heroic+.
	Phase2Pct     float64 `yaml:"phase2Pct"`
	Phase2PctHard float64 `yaml:"phase2PctHard"`
	Phase3Pct     float64 `yaml:"phase3Pct"`
	// AddDamage is the melee swing of the encounter's vanguard adds and the default for summoned adds (before difficulty scaling); 0 uses the simulation default.
	AddDamage float64 `yaml:"addDamage,omitempty"`
	// ExplosiveOrbs spawns periodic explosive orbs from phase 2 on every difficulty.
	ExplosiveOrbs bool           `yaml:"explosiveOrbs,omitempty"`
	Mechanics     []BossMechanic `yaml:"mechanics"`
	Rotation      BossRotation   `yaml:"rotation"`
}

// Mechanic returns the mechanic with id, or nil.
func (t *BossTuning) Mechanic(id string) *BossMechanic {
	for i := range t.Mechanics {
		if t.Mechanics[i].ID == id {
			return &t.Mechanics[i]
		}
	}
	return nil
}

// EncounterCatalog is the root document of encounters.yaml.
type EncounterCatalog struct {
	Version    int            `yaml:"version"`
	Encounters []EncounterDef `yaml:"encounters"`
}

// encounterDoc and encounterFileDoc mirror encounters.yaml before boss overrides are merged onto bossDefaults.
type encounterDoc struct {
	EncounterDef `yaml:",inline"`
	BossNode     yaml.Node `yaml:"boss"`
}

type encounterFileDoc struct {
	Version      int            `yaml:"version"`
	BossDefaults yaml.Node      `yaml:"bossDefaults"`
	Encounters   []encounterDoc `yaml:"encounters"`
}

// TalentDef describes one investable node in a class's 6-talent skill tree.
type TalentDef struct {
	ID          string  `yaml:"id"`
	Class       string  `yaml:"class"`
	Branch      int     `yaml:"branch"`
	Name        string  `yaml:"name"`
	Description string  `yaml:"description"`
	MaxRank     int     `yaml:"maxRank"`
	HealthBonus float64 `yaml:"healthBonus,omitempty"`
	ManaBonus   float64 `yaml:"manaBonus,omitempty"`
	DamagePct   float64 `yaml:"damagePct,omitempty"`
	HealPct     float64 `yaml:"healPct,omitempty"`
	CritChance  float64 `yaml:"critChance,omitempty"`
	CooldownPct float64 `yaml:"cooldownPct,omitempty"`
	ReactionPct float64 `yaml:"reactionPct,omitempty"`
}

// TalentCatalog is the root document of talents.yaml.
type TalentCatalog struct {
	Version int         `yaml:"version"`
	Talents []TalentDef `yaml:"talents"`
}

// ShopEntry defines one item sold by the Sanctuary Town Merchant.
type ShopEntry struct {
	Item  string `yaml:"item"`
	Price int    `yaml:"price"`
}

// ShopCatalog is the root document of shop.yaml.
type ShopCatalog struct {
	Version int         `yaml:"version"`
	Items   []ShopEntry `yaml:"items"`
}

// ItemStatRow caches immutable scalar stat bonuses for one item ID so
// Profile.StatBonuses never clones inventory.ItemDef maps or tag slices.
type ItemStatRow struct {
	Health    float64
	Mana      float64
	Power     float64
	MoveSpeed float64
	Crit      float64
	CDR       float64
	Reaction  float64
}

// Bundle holds all validated static game data tables loaded from embedded YAML & Yarn.
type Bundle struct {
	Stats          *stats.File
	Abilities      *ability.Set
	Classes        ClassCatalog
	Encounters     EncounterCatalog
	Talents        TalentCatalog
	Shop           ShopCatalog
	NPCDialogue    *dialogue.Script
	Effects        map[string]stats.Effect
	Items          *inventory.Catalog
	Recipes        *inventory.Book
	Loot           *loot.Library
	LootDoc        *loot.Document
	Quests         *quest.Book
	itemStats      map[string]ItemStatRow
	talentsByClass map[string][]TalentDef
	itemMeta       map[string]ItemMeta
	itemBindings   map[string]string
}

var (
	sharedOnce   sync.Once
	sharedBundle *Bundle
	sharedErr    error
)

// Shared returns one Bundle parsed by Load on first use and shared by every caller after that. Parsing every table costs about 30 ms and 9 MB per call, and gameserver.Host builds each room's match on its packet-routing goroutine, so a burst of dungeon instances re-parsing the data stalled every player on the server (https://github.com/nsgo-dev/nsgo-game/issues/3937). The Bundle and everything reachable from it must be treated as read-only; callers that need to change it must use Load.
func Shared() (*Bundle, error) {
	sharedOnce.Do(func() { sharedBundle, sharedErr = Load() })
	return sharedBundle, sharedErr
}

// Load parses and cross-validates all embedded YAML game data files.
func Load() (*Bundle, error) {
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

	abilitiesRaw, err := embeddedFS.ReadFile("abilities.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read abilities.yaml: %w", err)
	}
	abilitySet, err := ability.Parse(abilitiesRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse abilities.yaml: %w", err)
	}

	classesRaw, err := embeddedFS.ReadFile("classes.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read classes.yaml: %w", err)
	}
	var classes ClassCatalog
	if err := yaml.Unmarshal(classesRaw, &classes); err != nil {
		return nil, fmt.Errorf("data: parse classes.yaml: %w", err)
	}
	if classes.Version != 1 || len(classes.Classes) == 0 {
		return nil, fmt.Errorf("data: invalid classes.yaml version %d or empty classes", classes.Version)
	}

	itemsRaw, err := embeddedFS.ReadFile("items.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read items.yaml: %w", err)
	}
	itemsCat, err := inventory.Parse(itemsRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse items.yaml: %w", err)
	}
	itemMetaRaw, err := embeddedFS.ReadFile("item_meta.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read item_meta.yaml: %w", err)
	}
	itemMeta, itemBindings, err := parseItemMeta(itemMetaRaw, itemsCat)
	if err != nil {
		return nil, err
	}

	recipesRaw, err := embeddedFS.ReadFile("recipes.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read recipes.yaml: %w", err)
	}
	recipeBook, err := inventory.ParseRecipes(recipesRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse recipes.yaml: %w", err)
	}
	if err := recipeBook.ValidateCatalog(itemsCat); err != nil {
		return nil, fmt.Errorf("data: validate recipes.yaml against items.yaml: %w", err)
	}

	lootRaw, err := embeddedFS.ReadFile("loot.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read loot.yaml: %w", err)
	}
	lootDoc, err := loot.Parse(lootRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse loot.yaml: %w", err)
	}
	for _, tbl := range lootDoc.Tables {
		for _, g := range tbl.Guaranteed {
			if g.Item != "" && !itemsCat.Has(g.Item) {
				return nil, fmt.Errorf("data: loot table %q guaranteed item %q missing from items.yaml", tbl.Name, g.Item)
			}
		}
		for _, e := range tbl.Entries {
			if e.Item != "" && !itemsCat.Has(e.Item) {
				return nil, fmt.Errorf("data: loot table %q entry item %q missing from items.yaml", tbl.Name, e.Item)
			}
		}
	}

	questsRaw, err := embeddedFS.ReadFile("quests.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read quests.yaml: %w", err)
	}
	questBook, err := quest.Parse(questsRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse quests.yaml: %w", err)
	}
	for _, q := range questBook.Quests {
		for _, rew := range q.Rewards {
			if rew.Kind == "item" && !itemsCat.Has(rew.ID) {
				return nil, fmt.Errorf("data: quest %q reward item %q missing from items.yaml", q.ID, rew.ID)
			}
		}
	}

	encRaw, err := embeddedFS.ReadFile("encounters.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read encounters.yaml: %w", err)
	}
	encounters, err := parseEncounters(encRaw)
	if err != nil {
		return nil, err
	}
	lootTables := make(map[string]struct{}, len(lootDoc.Tables))
	for _, tbl := range lootDoc.Tables {
		lootTables[tbl.Name] = struct{}{}
	}
	for _, enc := range encounters.Encounters {
		if enc.ID == "" || enc.BossID == "" || enc.BossMaxHP <= 0 {
			return nil, fmt.Errorf("data: invalid encounter %q", enc.ID)
		}
		if _, ok := lootTables[enc.LootTable]; !ok {
			return nil, fmt.Errorf("data: encounter %q references unknown loot table %q", enc.ID, enc.LootTable)
		}
		if _, ok := lootTables[enc.TrashLootTable]; !ok {
			return nil, fmt.Errorf("data: encounter %q references unknown trash loot table %q", enc.ID, enc.TrashLootTable)
		}
	}
	if err := attachWingRoutes(encRaw, &encounters, lootTables); err != nil {
		return nil, err
	}
	if err := validateRoleMechanics(&encounters); err != nil {
		return nil, err
	}
	for kind, table := range WildMobLootTables {
		if _, ok := lootTables[table]; !ok {
			return nil, fmt.Errorf("data: wild monster kind %d references unknown loot table %q", kind, table)
		}
	}
	if err := addPersonalLootTables(lootDoc, encounters.BossLootTables(), itemsCat, itemMeta); err != nil {
		return nil, err
	}
	lootLib, err := loot.New(lootDoc)
	if err != nil {
		return nil, fmt.Errorf("data: compile loot.yaml: %w", err)
	}

	knownAbilities := make(map[string]ability.Def, len(abilitySet.Abilities))
	for _, a := range abilitySet.Abilities {
		knownAbilities[a.ID] = a
	}
	effectsByName := make(map[string]stats.Effect, len(statsFile.Effects))
	for _, e := range statsFile.Effects {
		effectsByName[e.Name] = e
	}

	for ci := range classes.Classes {
		c := &classes.Classes[ci]
		if c.ID == "" || c.Name == "" || c.MaxHealth <= 0 || len(c.Skills) != 6 {
			return nil, fmt.Errorf("data: invalid class %q", c.ID)
		}
		for si := range c.Skills {
			sk := &c.Skills[si]
			def, ok := knownAbilities[sk.ID]
			if !ok {
				return nil, fmt.Errorf("data: class %q references unknown ability %q", c.ID, sk.ID)
			}
			if sk.Label == "" || !sk.Kind.Valid() || sk.ManaCost < 0 || sk.Range < 0 {
				return nil, fmt.Errorf("data: class %q has invalid skill %q", c.ID, sk.ID)
			}
			if err := validateSkillTuning(sk, si, def, effectsByName); err != nil {
				return nil, fmt.Errorf("data: class %q skill %q: %w", c.ID, sk.ID, err)
			}
		}
	}

	talentsRaw, err := embeddedFS.ReadFile("talents.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read talents.yaml: %w", err)
	}
	var talents TalentCatalog
	if err := yaml.Unmarshal(talentsRaw, &talents); err != nil {
		return nil, fmt.Errorf("data: parse talents.yaml: %w", err)
	}
	if talents.Version != 1 || len(talents.Talents) == 0 {
		return nil, fmt.Errorf("data: invalid talents.yaml")
	}

	shopRaw, err := embeddedFS.ReadFile("shop.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read shop.yaml: %w", err)
	}
	var shop ShopCatalog
	if err := yaml.Unmarshal(shopRaw, &shop); err != nil {
		return nil, fmt.Errorf("data: parse shop.yaml: %w", err)
	}
	if shop.Version != 1 || len(shop.Items) == 0 {
		return nil, fmt.Errorf("data: invalid shop.yaml")
	}
	for _, se := range shop.Items {
		if !itemsCat.Has(se.Item) || se.Price <= 0 {
			return nil, fmt.Errorf("data: invalid shop item %q price %d", se.Item, se.Price)
		}
	}

	if _, err := parseEnhanceCurve(); err != nil {
		return nil, err
	}

	yarnRaw, err := embeddedFS.ReadFile("npc.yarn")
	if err != nil {
		return nil, fmt.Errorf("data: read npc.yarn: %w", err)
	}
	npcScript, err := dialogue.ParseYarn(string(yarnRaw))
	if err != nil {
		return nil, fmt.Errorf("data: parse npc.yarn: %w", err)
	}

	allItems := itemsCat.Items()
	itemStats := make(map[string]ItemStatRow, len(allItems))
	for _, it := range allItems {
		itemStats[it.ID] = ItemStatRow{
			Health:    it.Stats["health"],
			Mana:      it.Stats["mana"],
			Power:     it.Stats["power"],
			MoveSpeed: it.Stats["move_speed"],
			Crit:      it.Stats["crit"],
			CDR:       it.Stats["cdr"],
			Reaction:  it.Stats["reaction"],
		}
	}
	talentsByClass := make(map[string][]TalentDef, len(classes.Classes))
	for _, td := range talents.Talents {
		talentsByClass[td.Class] = append(talentsByClass[td.Class], td)
	}

	bundle := &Bundle{
		Stats:          statsFile,
		Abilities:      abilitySet,
		Classes:        classes,
		Encounters:     encounters,
		Talents:        talents,
		Shop:           shop,
		NPCDialogue:    npcScript,
		Effects:        effectsByName,
		Items:          itemsCat,
		Recipes:        recipeBook,
		Loot:           lootLib,
		LootDoc:        lootDoc,
		Quests:         questBook,
		itemStats:      itemStats,
		talentsByClass: talentsByClass,
		itemMeta:       itemMeta,
		itemBindings:   itemBindings,
	}
	coreLoop, err := parseCoreLoop()
	if err != nil {
		return nil, err
	}
	if err := validateConsumableItems(coreLoop.Consumables, bundle); err != nil {
		return nil, err
	}
	return bundle, nil
}

// ItemStats returns the pre-indexed zero-allocation scalar stat row for itemID.
func (b *Bundle) ItemStats(itemID string) (ItemStatRow, bool) {
	if b == nil || b.itemStats == nil {
		return ItemStatRow{}, false
	}
	row, ok := b.itemStats[itemID]
	return row, ok
}

// TalentsForClass returns the ordered talent definitions belonging to classID.
func (b *Bundle) TalentsForClass(classID string) []TalentDef {
	if b != nil && b.talentsByClass != nil {
		return b.talentsByClass[classID]
	}
	var out []TalentDef
	for _, td := range b.Talents.Talents {
		if td.Class == classID {
			out = append(out, td)
		}
	}
	return out
}

// EncounterByIndex returns the dungeon encounter definition for an indexed wing.
func (b *Bundle) EncounterByIndex(index uint8) EncounterDef {
	if int(index) < len(b.Encounters.Encounters) {
		return b.Encounters.Encounters[index]
	}
	return b.Encounters.Encounters[0]
}

// ClassByIndex returns the class definition for an indexed class ID, falling
// back to the first class when out of range.
func (b *Bundle) ClassByIndex(index uint8) ClassDef {
	if int(index) < len(b.Classes.Classes) {
		return b.Classes.Classes[index]
	}
	return b.Classes.Classes[0]
}

// LootPreviewItems returns the deduplicated item IDs droppable from tableName
// (following nested sub-tables), ordered highest rarity first for UI display.
func (b *Bundle) LootPreviewItems(tableName string) []string {
	if b == nil || b.LootDoc == nil {
		return nil
	}
	byName := make(map[string]loot.Table, len(b.LootDoc.Tables))
	for _, tbl := range b.LootDoc.Tables {
		byName[tbl.Name] = tbl
	}
	seenTables := make(map[string]bool)
	seenItems := make(map[string]bool)
	var ordered []string
	var collect func(name string)
	collect = func(name string) {
		if seenTables[name] {
			return
		}
		seenTables[name] = true
		tbl, ok := byName[name]
		if !ok {
			return
		}
		for _, e := range tbl.Entries {
			if e.Table != "" {
				collect(e.Table)
			}
			if e.Item != "" && !seenItems[e.Item] {
				seenItems[e.Item] = true
				ordered = append(ordered, e.Item)
			}
		}
		for _, g := range tbl.Guaranteed {
			if g.Table != "" {
				collect(g.Table)
			}
			if g.Item != "" && !seenItems[g.Item] {
				seenItems[g.Item] = true
				ordered = append(ordered, g.Item)
			}
		}
	}
	collect(tableName)
	// Bucket by rarity (legendary > epic > rare > common) while keeping deterministic order.
	var buckets [4][]string
	for _, id := range ordered {
		rank := 3
		if def, ok := b.Items.Item(id); ok {
			switch {
			case def.HasTag("legendary"):
				rank = 0
			case def.HasTag("epic"):
				rank = 1
			case def.HasTag("rare"):
				rank = 2
			}
		}
		buckets[rank] = append(buckets[rank], id)
	}
	out := make([]string, 0, len(ordered))
	for _, bucket := range buckets {
		out = append(out, bucket...)
	}
	return out
}
