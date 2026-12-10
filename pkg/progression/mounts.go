package progression

import "fmt"

const (
	// DefaultUnlockedMounts unlocks Mount 1 (Windrunner Steed / 风鸣白驹) for all adventurers.
	DefaultUnlockedMounts uint16 = 1 << 0
)

// MountDef describes one collectible fantasy mount with speed boost, unlock price, and riding style.
type MountDef struct {
	ID         uint8  // 1..5
	Key        string // model stem, e.g. "mount_steed"
	Name       string
	Subtitle   string
	Rarity     string // rare, epic, legendary
	SpeedPct   int    // +45..+75 movement speed bonus percentage
	PriceGold  int    // 0 for starter free mount
	IsHover    bool   // floats smoothly above ground with banking
	IsStanding bool   // hero stands atop blade (flying sword) instead of straddling
	Desc       string
}

// MountCatalog lists all 5 collectible mounts in protocol ID order (1..5).
var MountCatalog = [5]MountDef{
	{
		ID:        1,
		Key:       "mount_steed",
		Name:      "圣殿战驹",
		Subtitle:  "地面疾驰 · 皇家重甲战马",
		Rarity:    "rare",
		SpeedPct:  45,
		PriceGold: 0,
		Desc:      "风起草原圣殿骑士团驯养的重甲栗色战马，配以精钢马面甲、猩红锦鞍与全套马镫缰绳，可随心驰骋于艾洛利亚大陆。",
	},
	{
		ID:        2,
		Key:       "mount_wolf",
		Name:      "极寒霜狼",
		Subtitle:  "地面疾驰 · 冰原雪狼",
		Rarity:    "epic",
		SpeedPct:  55,
		PriceGold: 280,
		Desc:      "栖息于龙脊雪原的银白巨狼，背生寒冰晶鬃，奔行迅捷稳健，踏雪无痕。",
	},
	{
		ID:        3,
		Key:       "mount_broom",
		Name:      "星辉飞帚",
		Subtitle:  "浮空御行 · 秘法魔帚",
		Rarity:    "epic",
		SpeedPct:  60,
		PriceGold: 420,
		IsHover:   true,
		Desc:      "由星穹议会附魔的古木飞帚，前端悬有星辉提灯与黄金星环，低空滑行轻盈灵动。",
	},
	{
		ID:         4,
		Key:        "mount_sword",
		Name:       "以太御剑",
		Subtitle:   "御剑飞行 · 仙穹圣刃",
		Rarity:     "legendary",
		SpeedPct:   68,
		PriceGold:  580,
		IsHover:    true,
		IsStanding: true,
		Desc:       "凝聚纯净以太符文的巨型浮空圣剑，踏剑凌风御空而行，剑气拖尾璀璨夺目。",
	},
	{
		ID:        5,
		Key:       "mount_phoenix",
		Name:      "天穹星鸾",
		Subtitle:  "展翼翱翔 · 炽焰灵禽",
		Rarity:    "legendary",
		SpeedPct:  75,
		PriceGold: 800,
		IsHover:   true,
		Desc:      "沐浴晨曦圣火的金红星鸾，展翼近三米，乘之御风驰行享有最高移速加成。",
	},
}

// MountByID looks up a mount definition by its 1-based protocol ID (1..5).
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
	if p.Gold < m.PriceGold {
		return MountDef{}, fmt.Errorf("progression: need %d gold to unlock %s (have %d)", m.PriceGold, m.Name, p.Gold)
	}
	p.Gold -= m.PriceGold
	p.UnlockedMounts |= DefaultUnlockedMounts | (1 << (mountID - 1))
	p.SelectedMount = mountID
	return m, nil
}
