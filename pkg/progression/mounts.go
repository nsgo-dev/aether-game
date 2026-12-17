package progression

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

const (
	// DefaultUnlockedMounts unlocks Mount 1 (Windrunner Steed / 风鸣白驹) for all adventurers.
	DefaultUnlockedMounts uint16 = 1 << 0
	// MinMountSpeedPct is the smallest speed bonus any mount grants: a mounted character always moves at least 1.6x its unmounted speed.
	MinMountSpeedPct = 60
)

// CollectibleSourceKind classifies where a collectible mount, battle pet or wardrobe appearance comes from.
type CollectibleSourceKind uint8

const (
	SourceStarter     CollectibleSourceKind = 1 // granted to every new character by the server
	SourceVendor      CollectibleSourceKind = 2 // bought from a vendor (gold or Starlight Crystals)
	SourceDrop        CollectibleSourceKind = 3 // dropped by a named monster or World Boss
	SourceAchievement CollectibleSourceKind = 4 // reward of a named achievement
	SourceQuest       CollectibleSourceKind = 5 // reward of a named quest
	SourceCapture     CollectibleSourceKind = 6 // captured by defeating a named wild battle pet
)

// CollectibleSource names one in-game way to obtain a collectible. Ref is the id of the source (vendor key, monster camp id, wild pet duel name, quest or achievement id); Name is the player-facing name.
type CollectibleSource struct {
	Kind CollectibleSourceKind
	Name string
	Ref  string
}

// SourceKindName returns the zh-CN label of a source kind for UI and notices.
func SourceKindName(k CollectibleSourceKind) string {
	switch k {
	case SourceStarter:
		return "初始赠予"
	case SourceVendor:
		return "商人购买"
	case SourceDrop:
		return "首领掉落"
	case SourceAchievement:
		return "成就奖励"
	case SourceQuest:
		return "任务奖励"
	case SourceCapture:
		return "宠物对战收服"
	default:
		return "未知"
	}
}

// MountDef describes one collectible fantasy mount with speed boost, unlock source, and riding style.
type MountDef struct {
	ID         uint8  // 1..6
	Key        string // model stem, e.g. "mount_steed"
	Name       string
	Subtitle   string
	Rarity     string // rare, epic, legendary
	SpeedPct   int    // +60..+85 movement speed bonus percentage; at least MinMountSpeedPct
	PriceGold  int    // gold price at the mount vendor; 0 when the mount is not sold (starter or drop-only)
	IsHover    bool   // floats smoothly above ground with banking
	IsStanding bool   // hero stands atop blade (flying sword) instead of straddling
	Desc       string
	// Sources lists every way to obtain the mount; UnlockMount only sells mounts with a SourceVendor entry.
	Sources []CollectibleSource
}

// Purchasable reports whether the mount is sold for gold at the mount vendor.
func (m MountDef) Purchasable() bool {
	for _, s := range m.Sources {
		if s.Kind == SourceVendor {
			return true
		}
	}
	return false
}

// mountVendor is the named vendor that sells mounts for gold.
var mountVendor = CollectibleSource{Kind: SourceVendor, Name: "圣殿马厩 · 坐骑商人", Ref: "vendor-stable"}

// MountCatalog lists all 6 collectible mounts in protocol ID order (1..6).
var MountCatalog = [6]MountDef{
	{
		ID:        1,
		Key:       "mount_steed",
		Name:      "圣殿战驹",
		Subtitle:  "地面疾驰 · 皇家重甲战马",
		Rarity:    "rare",
		SpeedPct:  60,
		PriceGold: 0,
		Desc:      "风起草原圣殿骑士团驯养的重甲栗色战马，配以精钢马面甲、猩红锦鞍与全套马镫缰绳，可随心驰骋于艾洛利亚大陆。",
		Sources:   []CollectibleSource{{Kind: SourceStarter, Name: "圣殿骑士团 · 新兵配发", Ref: "starter"}},
	},
	{
		ID:        2,
		Key:       "mount_wolf",
		Name:      "极寒霜狼",
		Subtitle:  "地面疾驰 · 冰原雪狼",
		Rarity:    "epic",
		SpeedPct:  65,
		PriceGold: 280,
		Desc:      "栖息于龙脊雪原的银白巨狼，背生寒冰晶鬃，奔行迅捷稳健，踏雪无痕。",
		Sources:   []CollectibleSource{mountVendor},
	},
	{
		ID:        3,
		Key:       "mount_broom",
		Name:      "星辉飞帚",
		Subtitle:  "浮空御行 · 秘法魔帚",
		Rarity:    "epic",
		SpeedPct:  70,
		PriceGold: 420,
		IsHover:   true,
		Desc:      "由星穹议会附魔的古木飞帚，前端悬有星辉提灯与黄金星环，低空滑行轻盈灵动。",
		Sources:   []CollectibleSource{mountVendor},
	},
	{
		ID:         4,
		Key:        "mount_sword",
		Name:       "以太御剑",
		Subtitle:   "御剑飞行 · 仙穹圣刃",
		Rarity:     "legendary",
		SpeedPct:   78,
		PriceGold:  580,
		IsHover:    true,
		IsStanding: true,
		Desc:       "凝聚纯净以太符文的巨型浮空圣剑，踏剑凌风御空而行，剑气拖尾璀璨夺目。",
		Sources:    []CollectibleSource{mountVendor},
	},
	{
		ID:        5,
		Key:       "mount_phoenix",
		Name:      "天穹星鸾",
		Subtitle:  "展翼翱翔 · 炽焰灵禽",
		Rarity:    "legendary",
		SpeedPct:  85,
		PriceGold: 800,
		IsHover:   true,
		Desc:      "沐浴晨曦圣火的金红星鸾，展翼近三米，乘之御风驰行享有最高移速加成。",
		Sources:   []CollectibleSource{mountVendor},
	},
	{
		ID:        6,
		Key:       "mount_skyray",
		Name:      "霜翼天鳐",
		Subtitle:  "浮空滑翔 · 冰穹灵鳐",
		Rarity:    "legendary",
		SpeedPct:  80,
		PriceGold: 0,
		IsHover:   true,
		Desc:      "盘旋于龙脊雪原上空的冰穹灵鳐，双鳍如霜翼舒展，只追随击退霜龙守卫的勇者。",
		Sources:   []CollectibleSource{{Kind: SourceDrop, Name: "【世界首领】龙脊霜龙守卫", Ref: "worldboss-frost"}},
	},
}

// MountByID looks up a mount definition by its 1-based protocol ID (1..6).
func MountByID(id uint8) (MountDef, bool) {
	if id < 1 || int(id) > len(MountCatalog) {
		return MountDef{}, false
	}
	return MountCatalog[id-1], true
}

// IsMountUnlocked reports whether mountID (1..5) is unlocked on p.
func (p *Profile) IsMountUnlocked(mountID uint8) bool {
	if mountID < 1 || int(mountID) > len(MountCatalog) {
		return false
	}
	mask := p.UnlockedMounts | DefaultUnlockedMounts
	return mask&(1<<(mountID-1)) != 0
}

// ActiveMountDef returns the currently selected unlocked mount (defaulting to Mount 1).
func (p *Profile) ActiveMountDef() MountDef {
	if p.IsMountUnlocked(p.SelectedMount) {
		if m, ok := MountByID(p.SelectedMount); ok {
			return m
		}
	}
	return MountCatalog[0]
}

// SelectMount switches the character's default mount to mountID (must be unlocked).
func (p *Profile) SelectMount(mountID uint8) (MountDef, error) {
	m, ok := MountByID(mountID)
	if !ok {
		return MountDef{}, fmt.Errorf("progression: invalid mount id %d", mountID)
	}
	if !p.IsMountUnlocked(mountID) {
		return MountDef{}, fmt.Errorf("progression: mount %q is locked", m.Name)
	}
	p.SelectedMount = mountID
	return m, nil
}

// UnlockMount purchases mountID with Gold, permanently unlocks it, and selects it.
func (p *Profile) UnlockMount(mountID uint8) (MountDef, error) {
	m, ok := MountByID(mountID)
	if !ok {
		return MountDef{}, fmt.Errorf("progression: invalid mount id %d", mountID)
	}
	if p.IsMountUnlocked(mountID) {
		p.SelectedMount = mountID
		return m, nil
	}
	if !m.Purchasable() {
		return MountDef{}, fmt.Errorf("progression: %s is not sold; it drops from %s", m.Name, m.Sources[0].Name)
	}
	if p.Gold < m.PriceGold {
		return MountDef{}, fmt.Errorf("progression: need %d gold to unlock %s (have %d)", m.PriceGold, m.Name, p.Gold)
	}
	p.Gold -= m.PriceGold
	p.UnlockedMounts |= DefaultUnlockedMounts | (1 << (mountID - 1))
	p.SelectedMount = mountID
	return m, nil
}

// OutfitDef is one wardrobe appearance (protocol.Appearance.OutfitColor index). Outfits change only how the character looks: they carry no stats.
type OutfitDef struct {
	Idx     uint8
	Name    string
	Sources []CollectibleSource
}

// crystalVendor is the named vendor that sells wardrobe outfits for Starlight Crystals (OutfitCrystalCost).
var crystalVendor = CollectibleSource{Kind: SourceVendor, Name: "星辉衣橱 · 结晶商店", Ref: "vendor-wardrobe"}

// OutfitCatalog lists the protocol.OutfitCount wardrobe appearances in OutfitColor order with every source that grants them. Outfits 0..3 are protocol.DefaultUnlockedOutfits.
var OutfitCatalog = [protocol.OutfitCount]OutfitDef{
	{Idx: 0, Name: "晨曦圣殿", Sources: []CollectibleSource{{Kind: SourceStarter, Name: "圣殿新兵礼装", Ref: "starter"}}},
	{Idx: 1, Name: "绯红骑士", Sources: []CollectibleSource{{Kind: SourceStarter, Name: "圣殿新兵礼装", Ref: "starter"}}},
	{Idx: 2, Name: "潮汐礼装 · 星澜", Sources: []CollectibleSource{{Kind: SourceStarter, Name: "圣殿新兵礼装", Ref: "starter"}}},
	{Idx: 3, Name: "翡翠林语", Sources: []CollectibleSource{{Kind: SourceStarter, Name: "圣殿新兵礼装", Ref: "starter"}}},
	{Idx: 4, Name: "星落礼服", Sources: []CollectibleSource{crystalVendor}},
	{Idx: 5, Name: "霜雪圣使", Sources: []CollectibleSource{crystalVendor, {Kind: SourceDrop, Name: "【世界首领】龙脊霜龙守卫", Ref: "worldboss-frost"}}},
	{Idx: 6, Name: "曜金王庭", Sources: []CollectibleSource{crystalVendor, {Kind: SourceDrop, Name: "【世界首领】琥珀古岩巨像", Ref: "worldboss-amber"}}},
	{Idx: 7, Name: "暗影夜行", Sources: []CollectibleSource{crystalVendor}},
	{Idx: 8, Name: "绯樱星舞", Sources: []CollectibleSource{crystalVendor}},
	{Idx: 9, Name: "圣殿学园", Sources: []CollectibleSource{crystalVendor}},
	{Idx: 10, Name: "蔷薇秘法", Sources: []CollectibleSource{crystalVendor}},
	{Idx: 11, Name: "苍蓝星澜", Sources: []CollectibleSource{crystalVendor}},
	{Idx: 12, Name: "星径游侠", Sources: []CollectibleSource{crystalVendor}},
}

// WorldBossCollectible lists the collectibles a World Boss drops to every player it credits with the kill (contribution above the threshold), as personal loot: each one drops on the first credited kill that the player does not own it yet.
type WorldBossCollectible struct {
	CampID    string
	MountID   uint8 // 0 = none
	PetID     uint8 // 0 = none
	OutfitIdx int   // -1 = none
}

// WorldBossCollectibles is the World Boss personal-loot collectible table; every entry is also listed in the matching catalog's Sources.
var WorldBossCollectibles = []WorldBossCollectible{
	{CampID: "worldboss-frost", MountID: 6, OutfitIdx: 5},
	{CampID: "worldboss-amber", PetID: 6, OutfitIdx: 6},
}

// GrantWorldBossCollectibles gives p the collectibles of World Boss campID it does not own yet and returns their names. Only the server calls it, for players it credited with the kill.
func (p *Profile) GrantWorldBossCollectibles(campID string) []string {
	var got []string
	for _, wb := range WorldBossCollectibles {
		if wb.CampID != campID {
			continue
		}
		if wb.MountID != 0 && !p.IsMountUnlocked(wb.MountID) {
			p.UnlockedMounts |= DefaultUnlockedMounts | (1 << (wb.MountID - 1))
			got = append(got, "坐骑·"+MountCatalog[wb.MountID-1].Name)
		}
		if wb.PetID != 0 && p.GrantCapturedBattlePet(wb.PetID) {
			got = append(got, "宠物·"+BattlePetCatalog[wb.PetID-1].Name)
		}
		if wb.OutfitIdx >= 0 && wb.OutfitIdx < len(OutfitCatalog) && p.UnlockedOutfits&(1<<uint(wb.OutfitIdx)) == 0 {
			p.UnlockedOutfits |= 1 << uint(wb.OutfitIdx)
			got = append(got, "外观·"+OutfitCatalog[wb.OutfitIdx].Name)
		}
	}
	return got
}
