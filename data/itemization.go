package data

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"go.yaml.in/yaml/v3"
)

// Class roles, as named by classes.yaml and item_meta.yaml.
const (
	RoleTank   = "tank"
	RoleHealer = "healer"
	RoleDPS    = "dps"
)

// ItemRoles lists every class role in a stable order.
var ItemRoles = []string{RoleTank, RoleHealer, RoleDPS}

// EquipmentSlotKinds lists the 18 equipment slot kinds items.yaml gear fits (inventory ItemDef.Equip), in paper-doll order.
var EquipmentSlotKinds = []string{"weapon", "armor", "trinket", "head", "neck", "shoulder", "cloak", "shirt", "tabard", "wrist", "hands", "waist", "legs", "feet", "ring1", "ring2", "trinket2", "offhand"}

// ItemTier is an item-level band of the itemization ladder.
type ItemTier uint8

// The four item-level tiers: gear from leveling and the overworld, Normal 5-player wings, Heroic and Mythic wings, and raids plus Mythic Ascent keystones.
const (
	ItemTierLeveling ItemTier = iota
	ItemTierNormalDungeon
	ItemTierHeroicMythic
	ItemTierRaidMPlus
	ItemTierCount
)

// ItemTierNames are the tier names item_meta.yaml documents, indexed by ItemTier.
var ItemTierNames = [ItemTierCount]string{"leveling", "normal-dungeon", "heroic-mythic", "raid-mplus"}

// ItemTierMinLevel is the lowest item level of each tier; a tier runs up to the next tier's minimum minus one, and the last tier is open-ended.
var ItemTierMinLevel = [ItemTierCount]int{1, 30, 50, 70}

// MaxItemLevel bounds the item level item_meta.yaml may declare.
const MaxItemLevel = 120

// ItemTierFor returns the tier an item level falls in.
func ItemTierFor(itemLevel int) ItemTier {
	for t := ItemTierCount - 1; t > 0; t-- {
		if itemLevel >= ItemTierMinLevel[t] {
			return t
		}
	}
	return ItemTierLeveling
}

// Rarity is an item's quality grade, read from its rarity tag in items.yaml; an item without one is common.
type Rarity uint8

// The five rarities, lowest first.
const (
	RarityCommon Rarity = iota
	RarityUncommon
	RarityRare
	RarityEpic
	RarityLegendary
	RarityCount
)

// RarityNames are the rarity tag names, indexed by Rarity ("common" is the untagged default).
var RarityNames = [RarityCount]string{"common", "uncommon", "rare", "epic", "legendary"}

// ItemRarity returns def's rarity: its highest rarity tag, or common.
func ItemRarity(def inventory.ItemDef) Rarity {
	for r := RarityLegendary; r > RarityCommon; r-- {
		if def.HasTag(RarityNames[r]) {
			return r
		}
	}
	return RarityCommon
}

// rarityBudgetMult scales the stat budget of an item level by rarity.
var rarityBudgetMult = [RarityCount]float64{0.8, 0.9, 1.0, 1.15, 1.35}

// slotBudgetMult scales the stat budget of an item level by equipment slot: two-handed-feel weapons and chest pieces carry the most, shirts and tabards are mostly cosmetic.
var slotBudgetMult = map[string]float64{
	"weapon": 3.0, "armor": 3.0, "trinket": 3.0, "trinket2": 2.6,
	"offhand": 2.4, "head": 2.4, "legs": 2.4, "cloak": 2.2,
	"neck": 2.0, "ring1": 2.0, "ring2": 2.0,
	"shoulder": 1.8, "hands": 1.8, "waist": 1.8, "feet": 1.8, "wrist": 1.8,
	"shirt": 0.3, "tabard": 0.3,
}

// statPointWeight is the budget cost of one unit of each item stat.
var statPointWeight = map[string]float64{
	"health": 1, "mana": 1, "power": 4,
	"crit": 1000, "cdr": 1000, "move_speed": 50, "reaction": 300,
}

// ItemBudgetTolerance is how far an item's stat points may stray from its budget (a fraction of the budget).
const ItemBudgetTolerance = 0.10

// ItemStatBudget is the stat points an item of itemLevel, rarity r and equipment slot kind is meant to carry: itemLevel x rarity multiplier x slot multiplier. It is 0 for an unknown slot.
func ItemStatBudget(itemLevel int, r Rarity, slot string) float64 {
	if r >= RarityCount {
		return 0
	}
	return float64(itemLevel) * rarityBudgetMult[r] * slotBudgetMult[slot]
}

// ItemStatPoints sums an item's stats weighted by their budget cost; it errors on a stat the budget does not price.
func ItemStatPoints(stats map[string]float64) (float64, error) {
	var sum float64
	for k, v := range stats {
		w, ok := statPointWeight[k]
		if !ok {
			return 0, fmt.Errorf("stat %q has no budget weight", k)
		}
		sum += w * v
	}
	return sum, nil
}

// ItemMeta is an equippable item's itemization metadata from item_meta.yaml.
type ItemMeta struct {
	ItemLevel int      `yaml:"itemLevel"`
	Roles     []string `yaml:"roles,flow"`
	// Bind is the item's binding rule (BindPickup, BindEquip, BindAccount, BindNone); empty means BindEquip.
	Bind string `yaml:"bind,omitempty"`
	// RequiredLevel is the character level needed to equip the item; 0 means the tier default (TierRequiredLevel).
	RequiredLevel int `yaml:"requiredLevel,omitempty"`
}

// Item binding rules item_meta.yaml may name.
const (
	BindNone    = "none"
	BindPickup  = "pickup"
	BindEquip   = "equip"
	BindAccount = "account"
)

// TierRequiredLevel is the character level an item of each item-level tier needs when item_meta.yaml sets no requiredLevel: leveling gear is free, Normal dungeon gear needs level 10, Heroic and Mythic gear level 20 and raid and Mythic Ascent keystone gear the level cap.
var TierRequiredLevel = [ItemTierCount]int{1, 10, 20, 30}

// Tier is the item-level tier of the item.
func (m ItemMeta) Tier() ItemTier { return ItemTierFor(m.ItemLevel) }

// UsableBy reports whether the item is built for role.
func (m ItemMeta) UsableBy(role string) bool { return slices.Contains(m.Roles, role) }

// EquipLevel is the character level needed to equip the item.
func (m ItemMeta) EquipLevel() int {
	if m.RequiredLevel > 0 {
		return m.RequiredLevel
	}
	return TierRequiredLevel[m.Tier()]
}

// BindRule is the item's binding rule, BindEquip when item_meta.yaml sets none.
func (m ItemMeta) BindRule() string {
	if m.Bind == "" {
		return BindEquip
	}
	return m.Bind
}

type itemMetaFile struct {
	Version int                 `yaml:"version"`
	Items   map[string]ItemMeta `yaml:"items"`
	// Bindings names the binding rule of unequippable items; an unequippable item missing here is not bound.
	Bindings map[string]string `yaml:"bindings"`
}

func validBindRule(r string) bool {
	return r == BindNone || r == BindPickup || r == BindEquip || r == BindAccount
}

// parseItemMeta parses item_meta.yaml and checks it against the item catalog: every equippable item has an entry and no other item does, every entry has an item level in [1, MaxItemLevel] and known, distinct roles, and every item's stat points stay within ItemBudgetTolerance of ItemStatBudget. It also returns the binding rules of unequippable items.
func parseItemMeta(raw []byte, cat *inventory.Catalog) (map[string]ItemMeta, map[string]string, error) {
	var f itemMetaFile
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, nil, fmt.Errorf("data: parse item_meta.yaml: %w", err)
	}
	if f.Version != 1 {
		return nil, nil, fmt.Errorf("data: item_meta.yaml version %d, want 1", f.Version)
	}
	for id, r := range f.Bindings {
		def, ok := cat.Item(id)
		if !ok || def.Equip != "" || !validBindRule(r) || r == BindEquip {
			return nil, nil, fmt.Errorf("data: item_meta.yaml binding %q for %q needs a known unequippable item and a rule none, pickup or account", r, id)
		}
	}
	for id, m := range f.Items {
		def, ok := cat.Item(id)
		if !ok {
			return nil, nil, fmt.Errorf("data: item_meta.yaml names unknown item %q", id)
		}
		if def.Equip == "" {
			return nil, nil, fmt.Errorf("data: item_meta.yaml names item %q, which is not equippable", id)
		}
		if m.ItemLevel < 1 || m.ItemLevel > MaxItemLevel {
			return nil, nil, fmt.Errorf("data: item %q item level %d outside [1, %d]", id, m.ItemLevel, MaxItemLevel)
		}
		if m.Bind != "" && !validBindRule(m.Bind) {
			return nil, nil, fmt.Errorf("data: item %q has unknown bind rule %q", id, m.Bind)
		}
		if m.RequiredLevel < 0 {
			return nil, nil, fmt.Errorf("data: item %q has negative requiredLevel", id)
		}
		if len(m.Roles) == 0 {
			return nil, nil, fmt.Errorf("data: item %q lists no roles", id)
		}
		for i, r := range m.Roles {
			if !slices.Contains(ItemRoles, r) || slices.Contains(m.Roles[:i], r) {
				return nil, nil, fmt.Errorf("data: item %q has unknown or repeated role %q", id, r)
			}
		}
		if _, ok := slotBudgetMult[def.Equip]; !ok {
			return nil, nil, fmt.Errorf("data: item %q fits unknown slot %q", id, def.Equip)
		}
		points, err := ItemStatPoints(def.Stats)
		if err != nil {
			return nil, nil, fmt.Errorf("data: item %q: %w", id, err)
		}
		budget := ItemStatBudget(m.ItemLevel, ItemRarity(def), def.Equip)
		if math.Abs(points-budget) > budget*ItemBudgetTolerance {
			return nil, nil, fmt.Errorf("data: item %q has %.1f stat points, budget at item level %d is %.1f (±%.0f%%)", id, points, m.ItemLevel, budget, ItemBudgetTolerance*100)
		}
	}
	for _, def := range cat.Items() {
		if _, ok := f.Items[def.ID]; def.Equip != "" && !ok {
			return nil, nil, fmt.Errorf("data: equippable item %q missing from item_meta.yaml", def.ID)
		}
	}
	return f.Items, f.Bindings, nil
}

// ItemBindRule returns the binding rule of itemID: its item_meta.yaml bind for equippable items (BindEquip when unset), its item_meta.yaml bindings entry for other items (BindNone when absent).
func (b *Bundle) ItemBindRule(itemID string) string {
	if m, ok := b.itemMeta[itemID]; ok {
		return m.BindRule()
	}
	if r, ok := b.itemBindings[itemID]; ok {
		return r
	}
	return BindNone
}

// ItemMeta returns the itemization metadata of an equippable item.
func (b *Bundle) ItemMeta(itemID string) (ItemMeta, bool) {
	m, ok := b.itemMeta[itemID]
	return m, ok
}

// RoleForClass returns the role of the class at index classIdx (tank, healer or dps).
func (b *Bundle) RoleForClass(classIdx uint8) string {
	return b.ClassByIndex(classIdx).Role
}

// ---- Personal boss loot ----

// EpicPityKills is the most kills of one boss a player can go without an epic-or-better item: every boss loot table has a pity rule that forces its epic gear sub-table on the EpicPityKills-th pick without one, and each kill makes at least one pick.
const EpicPityKills = 8

// personalLootSep separates a boss table's name from the role of its personal copy.
const personalLootSep = "@"

// PersonalLootTableName is the name of the role's personal copy of a boss loot table.
func PersonalLootTableName(table, role string) string {
	return table + personalLootSep + role
}

// PersonalLootTable returns the personal copy of table for role when the loot library has one (boss tables), else table itself.
func (b *Bundle) PersonalLootTable(table, role string) string {
	if role == "" || b.Loot == nil {
		return table
	}
	if name := PersonalLootTableName(table, role); b.Loot.Has(name) {
		return name
	}
	return table
}

// addPersonalLootTables appends to doc a personal copy of every boss table in bossTables (and of every table they nest) for each role: gear whose item_meta roles exclude the role is dropped, nested tables point at their own personal copies, and pity rules follow their targets. It then checks every personal boss table holds an epic pity rule within EpicPityKills over an epic-or-better gear sub-table.
func addPersonalLootTables(doc *loot.Document, bossTables []string, cat *inventory.Catalog, meta map[string]ItemMeta) error {
	byName := make(map[string]loot.Table, len(doc.Tables))
	for _, t := range doc.Tables {
		byName[t.Name] = t
	}
	keep := func(item, role string) bool {
		m, ok := meta[item]
		return !ok || m.UsableBy(role)
	}
	made := make(map[string]bool)
	var derive func(name, role string) error
	derive = func(name, role string) error {
		pname := PersonalLootTableName(name, role)
		if made[pname] {
			return nil
		}
		src, ok := byName[name]
		if !ok {
			return fmt.Errorf("data: loot table %q missing", name)
		}
		made[pname] = true
		t := loot.Table{Name: pname, Rolls: src.Rolls}
		filter := func(in []loot.Entry) ([]loot.Entry, error) {
			var out []loot.Entry
			for _, e := range in {
				switch {
				case e.Table != "":
					if err := derive(e.Table, role); err != nil {
						return nil, err
					}
					e.Table = PersonalLootTableName(e.Table, role)
				case e.Item != "" && !keep(e.Item, role):
					continue
				}
				out = append(out, e)
			}
			return out, nil
		}
		var err error
		if t.Guaranteed, err = filter(src.Guaranteed); err != nil {
			return err
		}
		if t.Entries, err = filter(src.Entries); err != nil {
			return err
		}
		if len(src.Entries) > 0 && len(t.Entries) == 0 {
			return fmt.Errorf("data: loot table %q has nothing for role %s", name, role)
		}
		for _, p := range src.Pity {
			if p.Table != "" {
				p.Table = PersonalLootTableName(p.Table, role)
			} else if !keep(p.Item, role) {
				continue
			}
			t.Pity = append(t.Pity, p)
		}
		doc.Tables = append(doc.Tables, t)
		byName[pname] = t
		return nil
	}
	seen := make(map[string]bool)
	for _, name := range bossTables {
		if seen[name] {
			continue
		}
		seen[name] = true
		for _, role := range ItemRoles {
			if err := derive(name, role); err != nil {
				return err
			}
			if err := checkEpicPity(byName, PersonalLootTableName(name, role), cat); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkEpicPity reports an error unless table has a pity rule with guaranteeAt in [1, EpicPityKills] whose target sub-table only yields equippable epic-or-better items.
func checkEpicPity(byName map[string]loot.Table, table string, cat *inventory.Catalog) error {
	t := byName[table]
	for _, p := range t.Pity {
		if p.Table == "" || p.GuaranteeAt < 1 || p.GuaranteeAt > EpicPityKills {
			continue
		}
		items := lootTableItems(byName, p.Table)
		if len(items) == 0 {
			continue
		}
		epic := true
		for _, id := range items {
			def, ok := cat.Item(id)
			if !ok || def.Equip == "" || ItemRarity(def) < RarityEpic {
				epic = false
				break
			}
		}
		if epic {
			return nil
		}
	}
	return fmt.Errorf("data: boss loot table %q has no epic pity rule within %d picks", table, EpicPityKills)
}

// lootTableItems lists the distinct items table can yield, following nested tables, sorted.
func lootTableItems(byName map[string]loot.Table, table string) []string {
	seenT := map[string]bool{}
	seenI := map[string]bool{}
	var walk func(string)
	walk = func(name string) {
		if seenT[name] {
			return
		}
		seenT[name] = true
		t := byName[name]
		for _, list := range [][]loot.Entry{t.Guaranteed, t.Entries} {
			for _, e := range list {
				if e.Table != "" {
					walk(e.Table)
				} else if e.Item != "" {
					seenI[e.Item] = true
				}
			}
		}
	}
	walk(table)
	out := make([]string, 0, len(seenI))
	for id := range seenI {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// BossLootTables lists every boss loot table: each encounter's final boss and each wing mini-boss.
func (c EncounterCatalog) BossLootTables() []string {
	var out []string
	for _, enc := range c.Encounters {
		out = append(out, enc.LootTable)
		if enc.Wing != nil {
			for _, mb := range enc.Wing.MiniBosses {
				out = append(out, mb.LootTable)
			}
		}
	}
	return out
}

// WildMobLootTables maps each overworld monster kind (1 slime, 2 ruin stalker, 3 void caster, 4 world elite) to the loot table its kills roll.
var WildMobLootTables = map[uint8]string{
	1: "wild-mob-common",
	2: "wild-mob-common",
	3: "wild-mob-caster",
	4: "wild-mob-elite",
}
