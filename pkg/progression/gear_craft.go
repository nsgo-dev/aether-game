package progression

import (
	"fmt"
	"math/bits"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

// GearSlotCategory classifies each of the 18 paperdoll slots into the three
// core RPG equipment pillars: Weapons, Armor, and Accessories.
type GearSlotCategory uint8

const (
	GearCatWeapon    GearSlotCategory = 0
	GearCatArmor     GearSlotCategory = 1
	GearCatAccessory GearSlotCategory = 2
)

// SlotCategory returns the RPG category (Weapon / Armor / Accessory) for slotIdx (0..17).
func SlotCategory(slotIdx int) GearSlotCategory {
	switch slotIdx {
	case 0, 17: // Main Hand, Off Hand
		return GearCatWeapon
	case 2, 4, 14, 15, 16: // Trinket 1, Neck, Ring 1, Ring 2, Trinket 2
		return GearCatAccessory
	default: // Head, Shoulder, Cloak, Chest, Shirt, Tabard, Wrist, Hands, Waist, Legs, Feet
		return GearCatArmor
	}
}

// SlotCategoryLabel returns the localized Chinese category label for slotIdx.
func SlotCategoryLabel(slotIdx int) string {
	switch SlotCategory(slotIdx) {
	case GearCatWeapon:
		return "武器"
	case GearCatAccessory:
		return "饰品"
	default:
		return "防具"
	}
}

// EnhanceCostForLevel returns the Gold and Aether Shard cost to upgrade from lvl -> lvl+1, from the data/enhance.yaml cost table.
func EnhanceCostForLevel(lvl int) (goldCost, shardCost int) {
	return data.EnhanceCurve().Cost(lvl)
}

// EnhanceFlatBonus returns the flat max health and power a slot at enhancement level lvl adds (data/enhance.yaml perLevel gain times lvl).
func EnhanceFlatBonus(lvl int) (health, power float64) {
	if lvl <= 0 {
		return 0, 0
	}
	g := data.EnhanceCurve().PerLevel
	return float64(lvl) * g.Health, float64(lvl) * g.Power
}

// EnhanceItemScale returns the multiplier a slot at enhancement level lvl applies to the stats of the item equipped in it (1 + lvl * perLevel.itemStatPct).
func EnhanceItemScale(lvl int) float64 {
	if lvl <= 0 {
		return 1
	}
	return 1 + float64(lvl)*data.EnhanceCurve().PerLevel.ItemStatPct
}

// EnhanceMilestoneBonus returns the extra milestone bonus unlocked on one slot
// at enhancement tiers +3, +6, and +9.
func EnhanceMilestoneBonus(lvl int) StatBonuses {
	var b StatBonuses
	if lvl >= 3 {
		b.CritChance += 0.01
	}
	if lvl >= 6 {
		b.CritChance += 0.01
		b.CooldownPct += 0.02
	}
	if lvl >= 9 {
		b.CritChance += 0.01
		b.CooldownPct += 0.01
		b.DamagePct += 0.03
		b.HealPct += 0.03
	}
	return b
}

// EnhanceMilestoneSummary describes the current and next milestone for UI display.
func EnhanceMilestoneSummary(lvl int) string {
	switch {
	case lvl >= 9:
		return "已达 +9 巅峰里程碑（暴击+3% · 冷却-3% · 伤害/治疗+3%）"
	case lvl >= 6:
		return "已激活 +6 里程碑（暴击+2% · 冷却-2%），+9 解锁伤害/治疗+3%"
	case lvl >= 3:
		return "已激活 +3 里程碑（暴击+1%），+6 解锁暴击+2% · 冷却-2%"
	default:
		return "+3 暴击+1% · +6 冷却-2% · +9 伤害/治疗+3%"
	}
}

// SetTierBonus describes one piece-count threshold (2pc or 4pc) of an Equipment Set.
type SetTierBonus struct {
	Pieces int
	Label  string
	Bonus  StatBonuses
}

// EquipmentSetDef defines a named RPG equipment set with piece list and 2pc/4pc bonuses.
type EquipmentSetDef struct {
	ID      string
	Name    string
	Pieces  []string
	Bonuses []SetTierBonus
}

// ActiveSetState reports how many pieces of Set are currently equipped.
type ActiveSetState struct {
	Set          EquipmentSetDef
	Equipped     int
	EquippedMask uint8 // bit i set if Set.Pieces[i] is equipped
}

// EquipmentSetCatalog holds all 5 collectible equipment sets across Weapons, Armor, and Accessories.
var EquipmentSetCatalog = []EquipmentSetDef{
	{
		ID:   "starlight-sanctum",
		Name: "星辉圣殿套装",
		Pieces: []string{
			"starlight-helm",
			"knight-cuirass",
			"lionheart-pauldrons",
			"sanctum-greaves",
			"astral-aegis-shield",
		},
		Bonuses: []SetTierBonus{
			{
				Pieces: 2,
				Label:  "生命 +90 · 攻击 +14",
				Bonus:  StatBonuses{MaxHealth: 90, PowerBonus: 14},
			},
			{
				Pieces: 4,
				Label:  "暴击 +6% · 冷却 -6%",
				Bonus:  StatBonuses{CritChance: 0.06, CooldownPct: 0.06},
			},
		},
	},
	{
		ID:   "windwing-strider",
		Name: "风翼游侠套装",
		Pieces: []string{
			"windwing-cloak",
			"mithril-bracers",
			"silverwing-boots",
			"silverwing-crossbow",
		},
		Bonuses: []SetTierBonus{
			{
				Pieces: 2,
				Label:  "移速 +0.6 · 暴击 +5%",
				Bonus:  StatBonuses{MoveSpeed: 0.6, CritChance: 0.05},
			},
			{
				Pieces: 4,
				Label:  "攻击 +24 · 冷却 -8%",
				Bonus:  StatBonuses{PowerBonus: 24, CooldownPct: 0.08},
			},
		},
	},
	{
		ID:   "celestial-reliquary",
		Name: "星辰秘宝饰品套",
		Pieces: []string{
			"crescent-pendant",
			"crimson-signet",
			"amethyst-band",
			"phoenix-ember-charm",
		},
		Bonuses: []SetTierBonus{
			{
				Pieces: 2,
				Label:  "法力 +35 · 伤害/治疗 +5%",
				Bonus:  StatBonuses{MaxMana: 35, DamagePct: 0.05, HealPct: 0.05},
			},
			{
				Pieces: 4,
				Label:  "暴击 +7% · 元素反应 +15%",
				Bonus:  StatBonuses{CritChance: 0.07, ReactionPct: 0.15},
			},
		},
	},
	{
		ID:   "dragonfrost-sovereign",
		Name: "极寒龙脊套装",
		Pieces: []string{
			"valkyrie-diadem",
			"frostweave-mantle",
			"frostfang-pauldrons",
			"glacial-cuisses",
			"glacier-blade",
		},
		Bonuses: []SetTierBonus{
			{
				Pieces: 2,
				Label:  "攻击 +22 · 元素反应 +12%",
				Bonus:  StatBonuses{PowerBonus: 22, ReactionPct: 0.12},
			},
			{
				Pieces: 4,
				Label:  "生命 +140 · 攻击 +28 · 暴击 +8%",
				Bonus:  StatBonuses{MaxHealth: 140, PowerBonus: 28, CritChance: 0.08},
			},
		},
	},
	{
		ID:   "astral-eternity",
		Name: "星穹裁决套装",
		Pieces: []string{
			"astral-crown",
			"astral-plate",
			"astral-greaves",
			"starforged-gauntlets",
			"astral-greatsword",
		},
		Bonuses: []SetTierBonus{
			{
				Pieces: 2,
				Label:  "攻击 +28 · 暴击 +5%",
				Bonus:  StatBonuses{PowerBonus: 28, CritChance: 0.05},
			},
			{
				Pieces: 4,
				Label:  "攻击 +42 · 冷却 -10% · 伤害 +8%",
				Bonus:  StatBonuses{PowerBonus: 42, CooldownPct: 0.10, DamagePct: 0.08},
			},
		},
	},
}

type setPieceRef struct {
	setIdx   uint8
	pieceBit uint8
}

var itemSetIndex = func() map[string]setPieceRef {
	m := make(map[string]setPieceRef, 32)
	for si, s := range EquipmentSetCatalog {
		for pi, pid := range s.Pieces {
			m[pid] = setPieceRef{setIdx: uint8(si), pieceBit: uint8(1 << uint(pi))}
		}
	}
	return m
}()

// SetForItem returns the EquipmentSetDef containing itemID, if any.
func SetForItem(itemID string) (EquipmentSetDef, bool) {
	if itemID == "" {
		return EquipmentSetDef{}, false
	}
	if ref, ok := itemSetIndex[itemID]; ok {
		return EquipmentSetCatalog[ref.setIdx], true
	}
	return EquipmentSetDef{}, false
}

// ActiveEquipmentSets computes equipped piece counts for all sets that have at least 1 piece worn.
func ActiveEquipmentSets(equipped [protocol.EquipSlots]string) []ActiveSetState {
	worn := make(map[string]bool, protocol.EquipSlots)
	for _, id := range equipped {
		if id != "" {
			worn[id] = true
		}
	}
	var out []ActiveSetState
	for _, s := range EquipmentSetCatalog {
		st := ActiveSetState{Set: s}
		for i, pid := range s.Pieces {
			if worn[pid] {
				st.Equipped++
				if i < 8 {
					st.EquippedMask |= 1 << uint(i)
				}
			}
		}
		if st.Equipped > 0 {
			out = append(out, st)
		}
	}
	return out
}

// SumSetBonuses sums all currently active 2pc/4pc set bonuses for equipped items
// in a single pass with zero heap allocations.
func SumSetBonuses(equipped [protocol.EquipSlots]string) StatBonuses {
	var masks [8]uint8
	anySet := false
	for _, eq := range equipped {
		if eq == "" {
			continue
		}
		if ref, ok := itemSetIndex[eq]; ok && int(ref.setIdx) < len(masks) {
			masks[ref.setIdx] |= ref.pieceBit
			anySet = true
		}
	}
	if !anySet {
		return StatBonuses{}
	}
	return sumSetBonusesFromMasks(masks)
}

func sumSetBonusesFromMasks(masks [8]uint8) StatBonuses {
	var total StatBonuses
	for si := range EquipmentSetCatalog {
		if si >= len(masks) || masks[si] == 0 {
			continue
		}
		count := bits.OnesCount8(masks[si])
		if count < 2 {
			continue
		}
		s := &EquipmentSetCatalog[si]
		for _, tier := range s.Bonuses {
			if count >= tier.Pieces {
				total.Add(tier.Bonus)
			}
		}
	}
	return total
}

// Add accumulates other into b.
func (b *StatBonuses) Add(other StatBonuses) {
	b.MaxHealth += other.MaxHealth
	b.MaxMana += other.MaxMana
	b.PowerBonus += other.PowerBonus
	b.MoveSpeed += other.MoveSpeed
	b.DamagePct += other.DamagePct
	b.HealPct += other.HealPct
	b.CritChance += other.CritChance
	b.CooldownPct += other.CooldownPct
	b.ReactionPct += other.ReactionPct
}

// EnchantDef defines one permanent slot enchantment applicable to a specific GearSlotCategory.
type EnchantDef struct {
	ID        uint8
	Name      string
	ShortTag  string
	Category  GearSlotCategory
	Desc      string
	GoldCost  int
	ShardCost int
	AccentRGB uint32
	Bonus     StatBonuses
}

// EnchantCatalog lists all 8 slot-typed enchantments (IDs 1..8).
var EnchantCatalog = []EnchantDef{
	{
		ID:        1,
		Name:      "炽阳铭文",
		ShortTag:  "炽阳",
		Category:  GearCatWeapon,
		Desc:      "攻击 +18 · 暴击 +4%",
		GoldCost:  50,
		ShardCost: 2,
		AccentRGB: 0xef532a,
		Bonus:     StatBonuses{PowerBonus: 18, CritChance: 0.04},
	},
	{
		ID:        2,
		Name:      "极寒附魔",
		ShortTag:  "极寒",
		Category:  GearCatWeapon,
		Desc:      "攻击 +14 · 冷却 -5% · 反应 +10%",
		GoldCost:  50,
		ShardCost: 2,
		AccentRGB: 0x38bdf8,
		Bonus:     StatBonuses{PowerBonus: 14, CooldownPct: 0.05, ReactionPct: 0.10},
	},
	{
		ID:        3,
		Name:      "星穹裂隙",
		ShortTag:  "星穹",
		Category:  GearCatWeapon,
		Desc:      "攻击 +22 · 伤害 +4%",
		GoldCost:  75,
		ShardCost: 3,
		AccentRGB: 0xa855f7,
		Bonus:     StatBonuses{PowerBonus: 22, DamagePct: 0.04},
	},
	{
		ID:        4,
		Name:      "圣辉祝福",
		ShortTag:  "圣辉",
		Category:  GearCatWeapon,
		Desc:      "治疗 +8% · 法力 +25 · 冷却 -4%",
		GoldCost:  60,
		ShardCost: 2,
		AccentRGB: 0x10b981,
		Bonus:     StatBonuses{HealPct: 0.08, MaxMana: 25, CooldownPct: 0.04},
	},
	{
		ID:        5,
		Name:      "泰坦护佑",
		ShortTag:  "泰坦",
		Category:  GearCatArmor,
		Desc:      "生命 +85 · 攻击 +6",
		GoldCost:  45,
		ShardCost: 2,
		AccentRGB: 0xd97706,
		Bonus:     StatBonuses{MaxHealth: 85, PowerBonus: 6},
	},
	{
		ID:        6,
		Name:      "疾风轻盈",
		ShortTag:  "疾风",
		Category:  GearCatArmor,
		Desc:      "移速 +0.45 · 暴击 +3%",
		GoldCost:  45,
		ShardCost: 2,
		AccentRGB: 0x14b8a6,
		Bonus:     StatBonuses{MoveSpeed: 0.45, CritChance: 0.03},
	},
	{
		ID:        7,
		Name:      "奥术共鸣",
		ShortTag:  "奥术",
		Category:  GearCatAccessory,
		Desc:      "元素反应 +14% · 法力 +20",
		GoldCost:  55,
		ShardCost: 2,
		AccentRGB: 0x8b5cf6,
		Bonus:     StatBonuses{ReactionPct: 0.14, MaxMana: 20},
	},
	{
		ID:        8,
		Name:      "鹰眼精准",
		ShortTag:  "鹰眼",
		Category:  GearCatAccessory,
		Desc:      "暴击 +5% · 攻击 +10",
		GoldCost:  55,
		ShardCost: 2,
		AccentRGB: 0xeab308,
		Bonus:     StatBonuses{CritChance: 0.05, PowerBonus: 10},
	},
}

// EnchantByID looks up an EnchantDef by its 1-based protocol ID.
func EnchantByID(id uint8) (EnchantDef, bool) {
	if id == 0 || int(id) > len(EnchantCatalog) {
		return EnchantDef{}, false
	}
	return EnchantCatalog[id-1], true
}

// EnchantsForSlot returns all enchantments valid for paperdoll slotIdx.
func EnchantsForSlot(slotIdx int) []EnchantDef {
	cat := SlotCategory(slotIdx)
	var out []EnchantDef
	for _, e := range EnchantCatalog {
		if e.Category == cat {
			out = append(out, e)
		}
	}
	return out
}

// EnchantValidForSlot reports whether enchantID can be applied to slotIdx.
func EnchantValidForSlot(enchantID uint8, slotIdx int) bool {
	if slotIdx < 0 || slotIdx >= protocol.EquipSlots {
		return false
	}
	e, ok := EnchantByID(enchantID)
	return ok && e.Category == SlotCategory(slotIdx)
}

// GemDef defines one collectible gem socketable into any equipped gear slot.
type GemDef struct {
	ID        uint8
	ItemID    string
	Name      string
	ShortName string
	Desc      string
	GoldCost  int // fallback direct-craft cost if gem is not in Bag
	ShardCost int
	ColorRGB  uint32
	Bonus     StatBonuses
}

// GemCatalog lists all 6 collectible gems (IDs 1..6).
var GemCatalog = []GemDef{
	{
		ID:        1,
		ItemID:    "gem-ruby",
		Name:      "赤炎红宝石",
		ShortName: "红宝石",
		Desc:      "攻击 +16 · 伤害 +3%",
		GoldCost:  60,
		ShardCost: 1,
		ColorRGB:  0xdc2626,
		Bonus:     StatBonuses{PowerBonus: 16, DamagePct: 0.03},
	},
	{
		ID:        2,
		ItemID:    "gem-sapphire",
		Name:      "苍海蓝宝石",
		ShortName: "蓝宝石",
		Desc:      "法力 +30 · 冷却 -4%",
		GoldCost:  60,
		ShardCost: 1,
		ColorRGB:  0x2563eb,
		Bonus:     StatBonuses{MaxMana: 30, CooldownPct: 0.04},
	},
	{
		ID:        3,
		ItemID:    "gem-emerald",
		Name:      "翠风祖母绿",
		ShortName: "祖母绿",
		Desc:      "生命 +75 · 移速 +0.35",
		GoldCost:  60,
		ShardCost: 1,
		ColorRGB:  0x059669,
		Bonus:     StatBonuses{MaxHealth: 75, MoveSpeed: 0.35},
	},
	{
		ID:        4,
		ItemID:    "gem-topaz",
		Name:      "破晓黄玉",
		ShortName: "黄玉",
		Desc:      "暴击 +4% · 攻击 +8",
		GoldCost:  90,
		ShardCost: 2,
		ColorRGB:  0xd97706,
		Bonus:     StatBonuses{CritChance: 0.04, PowerBonus: 8},
	},
	{
		ID:        5,
		ItemID:    "gem-amethyst",
		Name:      "星陨紫晶",
		ShortName: "紫晶",
		Desc:      "元素反应 +12% · 暴击 +2%",
		GoldCost:  90,
		ShardCost: 2,
		ColorRGB:  0x9333ea,
		Bonus:     StatBonuses{ReactionPct: 0.12, CritChance: 0.02},
	},
	{
		ID:        6,
		ItemID:    "gem-diamond",
		Name:      "圣辉璀璨钻",
		ShortName: "璀璨钻",
		Desc:      "生命 +55 · 攻击 +14 · 暴击 +3% · 冷却 -3%",
		GoldCost:  160,
		ShardCost: 3,
		ColorRGB:  0x0284c7,
		Bonus:     StatBonuses{MaxHealth: 55, PowerBonus: 14, CritChance: 0.03, CooldownPct: 0.03},
	},
}

// GemByID looks up a GemDef by its 1-based protocol ID.
func GemByID(id uint8) (GemDef, bool) {
	if id == 0 || int(id) > len(GemCatalog) {
		return GemDef{}, false
	}
	return GemCatalog[id-1], true
}

// GemByItemID looks up a GemDef by its inventory item ID (e.g. "gem-ruby").
func GemByItemID(itemID string) (GemDef, bool) {
	for _, g := range GemCatalog {
		if g.ItemID == itemID {
			return g, true
		}
	}
	return GemDef{}, false
}

// EnchantSlot applies enchantID to equipped slotIdx, consuming Gold & Aether Shards.
func (p *Profile) EnchantSlot(slotIdx int, enchantID uint8) (EnchantDef, error) {
	if slotIdx < 0 || slotIdx >= protocol.EquipSlots {
		return EnchantDef{}, fmt.Errorf("progression: invalid equip slot %d", slotIdx)
	}
	if _, ok := p.Equip.Equipped(EquipmentSlotNames[slotIdx]); !ok {
		return EnchantDef{}, fmt.Errorf("progression: slot %s has no item equipped", EquipmentSlotNames[slotIdx])
	}
	e, ok := EnchantByID(enchantID)
	if !ok {
		return EnchantDef{}, fmt.Errorf("progression: unknown enchant %d", enchantID)
	}
	if e.Category != SlotCategory(slotIdx) {
		return EnchantDef{}, fmt.Errorf("progression: enchant %s requires %s slot", e.Name, SlotCategoryLabel(slotIdx))
	}
	if p.Enchants[slotIdx] == enchantID {
		return e, fmt.Errorf("progression: slot already enchanted with %s", e.Name)
	}
	if p.Gold < e.GoldCost {
		return e, fmt.Errorf("progression: need %d gold", e.GoldCost)
	}
	if p.Bag.Count("aether-shard") < e.ShardCost {
		return e, fmt.Errorf("progression: need %d shards", e.ShardCost)
	}
	if e.ShardCost > 0 {
		if err := p.Bag.Remove("aether-shard", e.ShardCost); err != nil {
			return e, err
		}
	}
	p.Gold -= e.GoldCost
	p.Enchants[slotIdx] = enchantID
	p.RecordQuestEvent(quest.Collected{Item: "gear-refine", Amount: 1}.Event())
	return e, nil
}

// SocketGem sockets gemID into equipped slotIdx. If the character already owns the
// gem in Bag, 1 gem is consumed for free; otherwise it is forged directly using Gold
// and Aether Shards. Any previously socketed gem in slotIdx is safely returned to Bag.
func (p *Profile) SocketGem(slotIdx int, gemID uint8) (GemDef, bool, error) {
	if slotIdx < 0 || slotIdx >= protocol.EquipSlots {
		return GemDef{}, false, fmt.Errorf("progression: invalid equip slot %d", slotIdx)
	}
	if _, ok := p.Equip.Equipped(EquipmentSlotNames[slotIdx]); !ok {
		return GemDef{}, false, fmt.Errorf("progression: slot %s has no item equipped", EquipmentSlotNames[slotIdx])
	}
	g, ok := GemByID(gemID)
	if !ok {
		return GemDef{}, false, fmt.Errorf("progression: unknown gem %d", gemID)
	}
	if p.Gems[slotIdx] == gemID {
		return g, false, fmt.Errorf("progression: %s already socketed in slot", g.Name)
	}
	usedBag := false
	if p.Bag.Count(g.ItemID) > 0 {
		if err := p.Bag.Remove(g.ItemID, 1); err != nil {
			return g, false, err
		}
		usedBag = true
	} else {
		if p.Gold < g.GoldCost {
			return g, false, fmt.Errorf("progression: need %d gold or 1 %s", g.GoldCost, g.Name)
		}
		if p.Bag.Count("aether-shard") < g.ShardCost {
			return g, false, fmt.Errorf("progression: need %d shards", g.ShardCost)
		}
		if g.ShardCost > 0 {
			if err := p.Bag.Remove("aether-shard", g.ShardCost); err != nil {
				return g, false, err
			}
		}
		p.Gold -= g.GoldCost
	}
	if prevID := p.Gems[slotIdx]; prevID != 0 {
		if prevGem, exists := GemByID(prevID); exists {
			p.AddBagItemOrMail(prevGem.ItemID, 1, "圣殿珠宝匠", "替换宝石退还："+prevGem.Name)
		}
	}
	p.Gems[slotIdx] = gemID
	p.RecordQuestEvent(quest.Collected{Item: "gear-refine", Amount: 1}.Event())
	return g, usedBag, nil
}

// UnsocketGem removes the socketed gem from slotIdx and returns it to Bag.
func (p *Profile) UnsocketGem(slotIdx int) (GemDef, error) {
	if slotIdx < 0 || slotIdx >= protocol.EquipSlots {
		return GemDef{}, fmt.Errorf("progression: invalid equip slot %d", slotIdx)
	}
	prevID := p.Gems[slotIdx]
	if prevID == 0 {
		return GemDef{}, fmt.Errorf("progression: slot has no gem socketed")
	}
	g, ok := GemByID(prevID)
	if !ok {
		p.Gems[slotIdx] = 0
		return GemDef{}, fmt.Errorf("progression: unknown gem %d", prevID)
	}
	if err := p.AddBagItemStrict(g.ItemID, 1); err != nil {
		return g, fmt.Errorf("progression: bag full: %w", err)
	}
	p.Gems[slotIdx] = 0
	return g, nil
}

// QuickSocketBagGem sockets a gem located at bagSlot into the first equipped
// slot that has no gem yet (falling back to slot 0 Main Hand if all are socketed).
func (p *Profile) QuickSocketBagGem(bagSlot int) (GemDef, int, error) {
	if bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return GemDef{}, -1, fmt.Errorf("progression: invalid bag slot %d", bagSlot)
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return GemDef{}, -1, fmt.Errorf("progression: bag slot empty")
	}
	g, ok := GemByItemID(st.Item)
	if !ok {
		return GemDef{}, -1, fmt.Errorf("progression: item %q is not a gem", st.Item)
	}
	targetSlot := -1
	for i, name := range EquipmentSlotNames {
		if _, eq := p.Equip.Equipped(name); eq && p.Gems[i] == 0 {
			targetSlot = i
			break
		}
	}
	if targetSlot < 0 {
		for i, name := range EquipmentSlotNames {
			if _, eq := p.Equip.Equipped(name); eq && p.Gems[i] != g.ID {
				targetSlot = i
				break
			}
		}
	}
	if targetSlot < 0 {
		return g, -1, fmt.Errorf("progression: no eligible equipped slot for %s", g.Name)
	}
	res, _, err := p.SocketGem(targetSlot, g.ID)
	return res, targetSlot, err
}
