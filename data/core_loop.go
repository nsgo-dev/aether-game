package data

import (
	"bytes"
	"fmt"
	"slices"
	"sync"

	"go.yaml.in/yaml/v3"
)

// statsExtensionKeys are the top-level sections of stats.yaml that hold Aether core-loop rules instead of stat definitions. pkg/stats parses its file strictly and has no extension field (https://github.com/nsgo-dev/nsgo-game/issues/3908), so these sections are removed before stats.Parse sees the file (StatsSheetYAML) and parsed here instead.
var statsExtensionKeys = []string{"leveling", "consumables", "durability"}

// StatsSheetYAML returns stats.yaml without the Aether core-loop sections (statsExtensionKeys), ready for stats.Parse. A file without those sections is returned unchanged.
func StatsSheetYAML(raw []byte) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("data: parse stats.yaml: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return raw, nil
	}
	m := root.Content[0]
	kept := m.Content[:0:0]
	removed := false
	for i := 0; i+1 < len(m.Content); i += 2 {
		if slices.Contains(statsExtensionKeys, m.Content[i].Value) {
			removed = true
			continue
		}
		kept = append(kept, m.Content[i], m.Content[i+1])
	}
	if !removed {
		return raw, nil
	}
	m.Content = kept
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&root); err != nil {
		return nil, fmt.Errorf("data: rewrite stats.yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("data: rewrite stats.yaml: %w", err)
	}
	return buf.Bytes(), nil
}

// LevelingDef is the leveling section of stats.yaml: the level cap and the XP needed to advance from each level to the next.
type LevelingDef struct {
	// Cap is the highest character level.
	Cap int `yaml:"cap"`
	// XPToNext[i] is the XP needed to go from level i+1 to level i+2; it has Cap-1 entries and rises at every level.
	XPToNext []int `yaml:"xpToNext,flow"`
}

// XPToNextLevel returns the XP needed to advance past level, or 0 at or above the cap.
func (l LevelingDef) XPToNextLevel(level int) int {
	if level < 1 {
		level = 1
	}
	if level >= l.Cap {
		return 0
	}
	return l.XPToNext[level-1]
}

// TotalXPToCap returns the XP needed to go from level 1 to the cap.
func (l LevelingDef) TotalXPToCap() int {
	n := 0
	for _, v := range l.XPToNext {
		n += v
	}
	return n
}

// ConsumableCategory is one shared cooldown category of consumables: using any item of the category starts the cooldown for all of them. Buffs granted by items of one category replace each other instead of stacking.
type ConsumableCategory struct {
	ID          string  `yaml:"id"`
	CooldownSec float64 `yaml:"cooldownSec"`
	// BlockedInCombat refuses the category's items while the player is in combat.
	BlockedInCombat bool `yaml:"blockedInCombat,omitempty"`
}

// ConsumableDef binds one consumable item to its cooldown category and names the timed buff (a stats.yaml effect) it grants, if any.
type ConsumableDef struct {
	Category string `yaml:"category"`
	Buff     string `yaml:"buff,omitempty"`
	// Revive marks an item that brings its dead user back; it is the only consumable usable while dead.
	Revive bool `yaml:"revive,omitempty"`
	// ReviveHealthPct is the share of maximum health a revive item restores.
	ReviveHealthPct float64 `yaml:"reviveHealthPct,omitempty"`
}

// ConsumableRules is the consumables section of stats.yaml.
type ConsumableRules struct {
	Categories []ConsumableCategory     `yaml:"categories"`
	Items      map[string]ConsumableDef `yaml:"items"`
}

// Category returns the cooldown category named id.
func (c ConsumableRules) Category(id string) (ConsumableCategory, bool) {
	for _, cat := range c.Categories {
		if cat.ID == id {
			return cat, true
		}
	}
	return ConsumableCategory{}, false
}

// Item returns the consumable rules of itemID.
func (c ConsumableRules) Item(itemID string) (ConsumableDef, bool) {
	d, ok := c.Items[itemID]
	return d, ok
}

// CategoryBuffs lists the distinct buffs granted by the items of category, sorted.
func (c ConsumableRules) CategoryBuffs(category string) []string {
	var out []string
	for _, d := range c.Items {
		if d.Category == category && d.Buff != "" && !slices.Contains(out, d.Buff) {
			out = append(out, d.Buff)
		}
	}
	slices.Sort(out)
	return out
}

// DurabilityRules is the durability section of stats.yaml. Durability belongs to an equipment slot, like slot enhancement: the item worn in a slot uses the slot's durability, so swapping items never repairs anything.
type DurabilityRules struct {
	// Max is the durability of a fully repaired slot.
	Max int `yaml:"max"`
	// DeathLossPct is the share of Max every durable slot loses when its owner dies.
	DeathLossPct float64 `yaml:"deathLossPct"`
	// WearEveryHits is how many combat hits (dealt or taken) wear one point off every occupied durable slot.
	WearEveryHits int `yaml:"wearEveryHits"`
	// LowPct is the durability share at or under which the client warns about a slot.
	LowPct float64 `yaml:"lowPct"`
	// RepairGoldPerPointIlvl prices a repair: each missing point of a slot costs this much gold per item level of the item worn in it (rounded up per slot, at least 1 gold).
	RepairGoldPerPointIlvl float64 `yaml:"repairGoldPerPointIlvl"`
	// RepairNPCs are the town NPC ids (pkg/world TownNPCs) that repair, and RepairRange is how close in metres a player must stand.
	RepairNPCs  []string `yaml:"repairNPCs,flow"`
	RepairRange float64  `yaml:"repairRange"`
	// Slots are the equipment slot kinds that have durability; the rest (rings, neck, trinkets, shirt, tabard) never wear.
	Slots []string `yaml:"slots,flow"`
}

// Durable reports whether equipment slot kind slot has durability.
func (d DurabilityRules) Durable(slot string) bool { return slices.Contains(d.Slots, slot) }

// CoreLoopRules holds the leveling, consumable and durability sections of stats.yaml and the talent point rules of talents.yaml.
type CoreLoopRules struct {
	Leveling    LevelingDef      `yaml:"leveling"`
	Consumables ConsumableRules  `yaml:"consumables"`
	Durability  DurabilityRules  `yaml:"durability"`
	Talents     TalentPointRules `yaml:"-"`
}

// TalentPointRules is the points and respec part of talents.yaml.
type TalentPointRules struct {
	// FirstPointLevel is the level that grants the first talent point; one more point comes every LevelsPerPoint levels after it.
	FirstPointLevel int `yaml:"firstPointLevel"`
	LevelsPerPoint  int `yaml:"levelsPerPoint"`
	// RespecBaseGold + RespecGoldPerPoint x spent points is the gold price of refunding every talent point.
	RespecBaseGold     int `yaml:"respecBaseGold"`
	RespecGoldPerPoint int `yaml:"respecGoldPerPoint"`
}

// PointsAtLevel returns the talent points a character of level has earned.
func (t TalentPointRules) PointsAtLevel(level int) int {
	if level < t.FirstPointLevel || t.LevelsPerPoint <= 0 {
		return 0
	}
	return (level-t.FirstPointLevel)/t.LevelsPerPoint + 1
}

// RespecCost returns the gold price of refunding spent talent points.
func (t TalentPointRules) RespecCost(spent int) int {
	if spent <= 0 {
		return 0
	}
	return t.RespecBaseGold + t.RespecGoldPerPoint*spent
}

type talentPointsDoc struct {
	Points TalentPointRules `yaml:"points"`
}

func parseCoreLoop() (CoreLoopRules, error) {
	raw, err := embeddedFS.ReadFile("stats.yaml")
	if err != nil {
		return CoreLoopRules{}, fmt.Errorf("data: read stats.yaml: %w", err)
	}
	var rules CoreLoopRules
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		return CoreLoopRules{}, fmt.Errorf("data: parse stats.yaml core-loop sections: %w", err)
	}
	talentsRaw, err := embeddedFS.ReadFile("talents.yaml")
	if err != nil {
		return CoreLoopRules{}, fmt.Errorf("data: read talents.yaml: %w", err)
	}
	var tp talentPointsDoc
	if err := yaml.Unmarshal(talentsRaw, &tp); err != nil {
		return CoreLoopRules{}, fmt.Errorf("data: parse talents.yaml points: %w", err)
	}
	rules.Talents = tp.Points
	if err := validateCoreLoop(rules); err != nil {
		return CoreLoopRules{}, err
	}
	return rules, nil
}

func validateCoreLoop(r CoreLoopRules) error {
	lv := r.Leveling
	if lv.Cap < 30 || len(lv.XPToNext) != lv.Cap-1 {
		return fmt.Errorf("data: stats.yaml leveling: cap %d needs cap-1 xpToNext entries, has %d", lv.Cap, len(lv.XPToNext))
	}
	for i, v := range lv.XPToNext {
		if v <= 0 || (i > 0 && v <= lv.XPToNext[i-1]) {
			return fmt.Errorf("data: stats.yaml leveling: xpToNext must be positive and rise at every level (level %d: %d)", i+1, v)
		}
	}
	tp := r.Talents
	if tp.FirstPointLevel < 1 || tp.LevelsPerPoint < 1 || tp.RespecBaseGold < 0 || tp.RespecGoldPerPoint <= 0 {
		return fmt.Errorf("data: talents.yaml points: invalid rules %+v", tp)
	}
	seen := map[string]bool{}
	for _, c := range r.Consumables.Categories {
		if c.ID == "" || seen[c.ID] || c.CooldownSec <= 0 {
			return fmt.Errorf("data: stats.yaml consumables: invalid or repeated category %+v", c)
		}
		seen[c.ID] = true
	}
	for id, d := range r.Consumables.Items {
		if !seen[d.Category] {
			return fmt.Errorf("data: stats.yaml consumables: item %q names unknown category %q", id, d.Category)
		}
		if d.Revive != (d.ReviveHealthPct > 0) || d.ReviveHealthPct > 1 {
			return fmt.Errorf("data: stats.yaml consumables: item %q revive settings are inconsistent", id)
		}
	}
	du := r.Durability
	if du.Max <= 0 || du.Max > 255 || du.DeathLossPct <= 0 || du.DeathLossPct > 1 || du.WearEveryHits <= 0 || du.LowPct <= 0 || du.LowPct >= 1 || du.RepairGoldPerPointIlvl <= 0 || du.RepairRange <= 0 || len(du.RepairNPCs) == 0 || len(du.Slots) == 0 {
		return fmt.Errorf("data: stats.yaml durability: invalid rules %+v", du)
	}
	for _, s := range du.Slots {
		if !slices.Contains(EquipmentSlotKinds, s) {
			return fmt.Errorf("data: stats.yaml durability: unknown slot %q", s)
		}
	}
	return nil
}

// validateConsumableItems checks the consumables section against the item catalog and the stats.yaml effects: every item is a known consumable, every buff a known effect.
func validateConsumableItems(r ConsumableRules, b *Bundle) error {
	for id, d := range r.Items {
		def, ok := b.Items.Item(id)
		if !ok || !def.HasTag("consumable") {
			return fmt.Errorf("data: stats.yaml consumables: %q is not a consumable item", id)
		}
		if d.Buff != "" {
			if _, ok := b.Effects[d.Buff]; !ok {
				return fmt.Errorf("data: stats.yaml consumables: item %q buff %q is not a stats.yaml effect", id, d.Buff)
			}
		}
	}
	return nil
}

var (
	coreLoopOnce  sync.Once
	coreLoopRules CoreLoopRules
	coreLoopErr   error
)

// CoreLoop returns the validated core-loop rules. The files are embedded and checked by Load and the data tests, so invalid rules are a build defect and panic here.
func CoreLoop() CoreLoopRules {
	coreLoopOnce.Do(func() { coreLoopRules, coreLoopErr = parseCoreLoop() })
	if coreLoopErr != nil {
		panic(coreLoopErr)
	}
	return coreLoopRules
}
