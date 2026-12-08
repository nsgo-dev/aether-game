// Package progression manages persistent character growth: level & XP,
// inventory bag & equipment slots (pkg/inventory), pity-protected boss drops
// (pkg/loot), quest tracking & rewards (pkg/quest), and derived combat bonuses.
package progression

import (
	"fmt"
	"hash/fnv"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/game/pkg/inventory"
	"github.com/nsgo-dev/game/pkg/loot"
	"github.com/nsgo-dev/game/pkg/quest"
	"github.com/nsgo-dev/game/pkg/random"
)

const (
	// BagSize is the number of item slots in a character's inventory bag.
	BagSize = 16
	// SnapshotVersion is the persisted profile schema version.
	SnapshotVersion = 1
)

// EquipmentSlotNames lists the 3 typed equipment slots in display order.
var EquipmentSlotNames = [3]string{"weapon", "armor", "trinket"}

// StatBonuses aggregates all passive stat bonuses granted by level and equipped gear.
type StatBonuses struct {
	MaxHealth  float64
	MaxMana    float64
	PowerBonus float64 // raw power points; each 100 power adds +100% damage/healing scaling
	MoveSpeed  float64
}

// RewardSummary reports items, XP, and completed quests earned from one action.
type RewardSummary struct {
	Drops           []loot.Drop
	CompletedQuests []string
	XPGained        int
	LeveledUp       bool
}

// ProfileSnapshot is the JSON-serializable save payload for one character.
type ProfileSnapshot struct {
	Version    int                      `json:"version"`
	Name       string                   `json:"name"`
	Class      uint8                    `json:"class"`
	Level      int                      `json:"level"`
	XP         int                      `json:"xp"`
	Clears     int                      `json:"clears"`
	Bag        inventory.ContainerState `json:"bag"`
	Equipment  inventory.EquipmentState `json:"equipment"`
	Quests     quest.Snapshot           `json:"quests"`
	LootPity   loot.State               `json:"lootPity"`
	LootStream random.State             `json:"lootStream"`
}

// Profile holds one character's mutable progression state.
type Profile struct {
	bundle *data.Bundle

	Name   string
	Class  uint8
	Level  int
	XP     int
	Clears int

	Bag    *inventory.Container
	Equip  *inventory.Equipment
	Quests *quest.Log
	Loot   *loot.Roller
	stream *random.Stream

	pendingCompleted []string
	pendingXP        int
}

// NewProfile constructs a fresh level-1 character profile using bundle.
func NewProfile(bundle *data.Bundle, name string, classIdx uint8) (*Profile, error) {
	if bundle == nil {
		return nil, fmt.Errorf("progression: nil data bundle")
	}
	if name == "" {
		name = "Traveler"
	}
	bag, err := inventory.NewContainer(bundle.Items, BagSize)
	if err != nil {
		return nil, fmt.Errorf("progression: bag: %w", err)
	}
	equip, err := inventory.NewEquipment(bundle.Items,
		inventory.EquipSlot{Name: "weapon", Kind: "weapon"},
		inventory.EquipSlot{Name: "armor", Kind: "armor"},
		inventory.EquipSlot{Name: "trinket", Kind: "trinket"},
	)
	if err != nil {
		return nil, fmt.Errorf("progression: equipment: %w", err)
	}
	qlog, err := quest.NewLog(bundle.Quests)
	if err != nil {
		return nil, fmt.Errorf("progression: quest log: %w", err)
	}

	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	seed := h.Sum64() ^ 0x517cc1b727220a95
	streams := random.NewStreams(seed)
	lootStream := streams.Stream("loot")
	roller := loot.NewRoller(bundle.Loot, lootStream)

	p := &Profile{
		bundle: bundle,
		Name:   name,
		Class:  classIdx,
		Level:  1,
		Bag:    bag,
		Equip:  equip,
		Quests: qlog,
		Loot:   roller,
		stream: lootStream,
	}

	qlog.OnUpdate = func(u quest.Update) {
		if u.Kind == quest.QuestCompleted {
			p.pendingCompleted = append(p.pendingCompleted, u.Quest)
			for _, rew := range u.Rewards {
				switch rew.Kind {
				case "xp":
					p.pendingXP += rew.Quantity()
				case "item":
					_, _ = p.Bag.Add(rew.ID, rew.Quantity())
				}
			}
			// Auto-start newly unlocked follow-up quests.
			p.Quests.StartReady()
		}
	}
	qlog.StartReady()

	return p, nil
}

// NextLevelXP returns the XP threshold required to advance past the current level.
func (p *Profile) NextLevelXP() int {
	return 150 + (p.Level-1)*120
}

// AddXP grants experience points and advances Level as needed.
func (p *Profile) AddXP(amount int) bool {
	if amount <= 0 {
		return false
	}
	p.XP += amount
	leveled := false
	for p.XP >= p.NextLevelXP() {
		p.XP -= p.NextLevelXP()
		p.Level++
		leveled = true
	}
	return leveled
}

// StatBonuses sums level scaling and equipped gear stats for combat sheets.
func (p *Profile) StatBonuses() StatBonuses {
	b := StatBonuses{
		MaxHealth:  float64(p.Level-1) * 18,
		MaxMana:    float64(p.Level-1) * 6,
		PowerBonus: float64(p.Level-1) * 5,
	}
	for _, slot := range EquipmentSlotNames {
		itemID, ok := p.Equip.Equipped(slot)
		if !ok {
			continue
		}
		def, ok := p.bundle.Items.Item(itemID)
		if !ok {
			continue
		}
		b.MaxHealth += def.Stats["health"]
		b.MaxMana += def.Stats["mana"]
		b.PowerBonus += def.Stats["power"]
		b.MoveSpeed += def.Stats["move_speed"]
	}
	return b
}

// DamageMultiplier returns the combat damage/healing multiplier from PowerBonus.
func (b StatBonuses) DamageMultiplier() float64 {
	return 1.0 + b.PowerBonus/100.0
}

// OnEnterDungeon advances reach objectives when a player enters the spire.
func (p *Profile) OnEnterDungeon() RewardSummary {
	p.pendingCompleted = nil
	p.pendingXP = 0
	p.Quests.Handle(quest.Reached{Place: "spire-dungeon"}.Event())
	leveled := p.AddXP(p.pendingXP)
	return RewardSummary{
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		XPGained:        p.pendingXP,
		LeveledUp:       leveled,
	}
}

// OnBossDefeated rolls boss loot (with pity), deposits items into Bag,
// advances defeat/collect quests, awards XP, and returns a RewardSummary.
func (p *Profile) OnBossDefeated(bossID, lootTable string) (RewardSummary, error) {
	p.pendingCompleted = nil
	p.pendingXP = 0
	p.Clears++

	drops, err := p.Loot.Roll(lootTable)
	if err != nil {
		return RewardSummary{}, fmt.Errorf("progression: roll loot %q: %w", lootTable, err)
	}
	for _, d := range drops {
		_, _ = p.Bag.Add(d.Item, d.Count)
		p.Quests.Handle(quest.Collected{Item: d.Item, Amount: d.Count}.Event())
	}
	p.Quests.Handle(quest.Defeated{Enemy: bossID, Amount: 1}.Event())

	xp := 90 + p.pendingXP
	leveled := p.AddXP(xp)
	return RewardSummary{
		Drops:           drops,
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		XPGained:        xp,
		LeveledUp:       leveled,
	}, nil
}

// EquipBagSlot equips the item at bagSlot into its matching equipment slot.
func (p *Profile) EquipBagSlot(bagSlot int) (string, error) {
	if bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return "", fmt.Errorf("progression: invalid bag slot %d", bagSlot)
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", fmt.Errorf("progression: bag slot %d is empty", bagSlot)
	}
	def, ok := p.bundle.Items.Item(st.Item)
	if !ok || def.Equip == "" {
		return "", fmt.Errorf("progression: item %q is not equippable", st.Item)
	}
	if err := p.Equip.Equip(def.Equip, p.Bag, bagSlot); err != nil {
		return "", err
	}
	return def.Name, nil
}

// AutoEquipUpgrades scans Bag and equips any gear scoring higher than the
// currently equipped item in its slot. Returns the number of slots upgraded.
func (p *Profile) AutoEquipUpgrades() int {
	upgraded := 0
	for i := range p.Bag.Len() {
		st := p.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok || def.Equip == "" {
			continue
		}
		newScore := p.itemScore(def)
		curScore := -1.0
		if curID, eq := p.Equip.Equipped(def.Equip); eq {
			if curDef, ok := p.bundle.Items.Item(curID); ok {
				curScore = p.itemScore(curDef)
			}
		}
		if newScore > curScore {
			if err := p.Equip.Equip(def.Equip, p.Bag, i); err == nil {
				upgraded++
			}
		}
	}
	return upgraded
}

func (p *Profile) itemScore(def inventory.ItemDef) float64 {
	return def.Stats["power"]*2.2 + def.Stats["health"]*0.35 + def.Stats["mana"]*0.2 + def.Stats["move_speed"]*25.0
}

// CraftableRecipes returns every recipe from the embedded recipe book that the
// player currently has enough materials and bag space to craft.
func (p *Profile) CraftableRecipes() []inventory.CraftableRecipe {
	if p.bundle == nil || p.bundle.Recipes == nil {
		return nil
	}
	return p.bundle.Recipes.Craftable([]*inventory.Container{p.Bag}, "")
}

// Craft executes recipeID atomically against the player's bag and returns the
// crafted output item's display name.
func (p *Profile) Craft(recipeID string) (string, error) {
	if p.bundle == nil || p.bundle.Recipes == nil {
		return "", fmt.Errorf("progression: recipe book unavailable")
	}
	def, ok := p.bundle.Recipes.Recipe(recipeID)
	if !ok {
		return "", fmt.Errorf("progression: unknown recipe %q", recipeID)
	}
	if _, err := p.bundle.Recipes.Craft(recipeID, []*inventory.Container{p.Bag}, nil); err != nil {
		return "", err
	}
	outName := def.Name
	if len(def.Outputs) > 0 {
		if itemDef, ok := p.bundle.Items.Item(def.Outputs[0].Item); ok {
			outName = itemDef.Name
		}
	}
	return outName, nil
}

// CraftByIndex crafts the recipe at index idx in the embedded recipe book.
func (p *Profile) CraftByIndex(idx int) (string, error) {
	if p.bundle == nil || p.bundle.Recipes == nil {
		return "", fmt.Errorf("progression: recipe book unavailable")
	}
	recipes := p.bundle.Recipes.Recipes()
	if idx < 0 || idx >= len(recipes) {
		return "", fmt.Errorf("progression: recipe index %d out of range", idx)
	}
	return p.Craft(recipes[idx].ID)
}

// CraftFirstAvailable crafts the highest-tier affordable recipe in the recipe book
// (preferring gear not yet equipped in its target slot).
func (p *Profile) CraftFirstAvailable() (string, error) {
	craftable := p.CraftableRecipes()
	if len(craftable) == 0 {
		return "", fmt.Errorf("progression: not enough Aether Shards to craft")
	}
	// Walk from highest-tier (last) to lowest-tier, preferring an unequipped output.
	chosen := craftable[len(craftable)-1].Recipe.ID
	for i := len(craftable) - 1; i >= 0; i-- {
		r := craftable[i].Recipe
		if len(r.Outputs) == 0 {
			continue
		}
		outID := r.Outputs[0].Item
		if itemDef, ok := p.bundle.Items.Item(outID); ok && itemDef.Equip != "" {
			if eqID, ok := p.Equip.Equipped(itemDef.Equip); !ok || eqID != outID {
				chosen = r.ID
				break
			}
		}
	}
	return p.Craft(chosen)
}

// Snapshot serializes all character progression into a JSON-ready value.
func (p *Profile) Snapshot() ProfileSnapshot {
	return ProfileSnapshot{
		Version:    SnapshotVersion,
		Name:       p.Name,
		Class:      p.Class,
		Level:      p.Level,
		XP:         p.XP,
		Clears:     p.Clears,
		Bag:        p.Bag.Snapshot(),
		Equipment:  p.Equip.Snapshot(),
		Quests:     p.Quests.Snapshot(),
		LootPity:   p.Loot.State(),
		LootStream: p.stream.State(),
	}
}

// Restore loads a previously persisted ProfileSnapshot into p.
func (p *Profile) Restore(snap ProfileSnapshot) error {
	if snap.Version != SnapshotVersion {
		return fmt.Errorf("progression: unsupported snapshot version %d", snap.Version)
	}
	if snap.Level < 1 {
		snap.Level = 1
	}
	if err := p.Bag.Restore(snap.Bag); err != nil {
		return fmt.Errorf("progression: restore bag: %w", err)
	}
	if err := p.Equip.Restore(snap.Equipment); err != nil {
		return fmt.Errorf("progression: restore equipment: %w", err)
	}
	if err := p.Quests.Restore(snap.Quests); err != nil {
		return fmt.Errorf("progression: restore quests: %w", err)
	}
	if err := p.Loot.SetState(snap.LootPity); err != nil {
		return fmt.Errorf("progression: restore loot pity: %w", err)
	}
	p.stream.SetState(snap.LootStream)
	p.Name = snap.Name
	p.Class = snap.Class
	p.Level = snap.Level
	p.XP = snap.XP
	p.Clears = snap.Clears
	p.Quests.StartReady()
	return nil
}
