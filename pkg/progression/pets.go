package progression

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

const (
	DefaultUnlockedBattlePets uint16 = 1 << 0 // Battle Pet #1 (星光幼狐) unlocked by default
	DefaultTamedHunterBeasts  uint8  = 1 << 0 // Hunter Beast #1 (霜牙战狼) tamed by default
	MaxBattlePetLevel         uint8  = 25
	PetFeedGoldCost                  = 15
	PetFeedXPGrant                   = 45
	PetTreatXPGrant                  = 100
)

// BattlePetDef describes one collectible companion Battle Pet with leveling aura & duel stats.
type BattlePetDef struct {
	ID        uint8 // 1..6
	Name      string
	Element   string
	Rarity    string // rare, epic, legendary
	PriceGold int
	ColorRGB  uint32
	AccentRGB uint32
	BaseHP    int
	BaseAtk   int
	AuraDesc  string
	AuraHP    float64
	AuraPower float64
	AuraSpeed float64
	AuraCrit  float64
	AuraCDR   float64
	// Sources lists every named in-game way to obtain the pet (see CollectibleSource).
	Sources []CollectibleSource
}

// petVendor is the named Sanctuary Town vendor that sells Battle Pets for Gold (UnlockBattlePet).
var petVendor = CollectibleSource{Kind: SourceVendor, Name: "圣殿宠物商人 · 灵契小屋", Ref: "vendor-pets"}

// BattlePetCatalog lists all 6 collectible Battle Pets (IDs 1..6).
var BattlePetCatalog = [6]BattlePetDef{
	{
		ID: 1, Name: "星光幼狐", Element: "奥术", Rarity: "rare", PriceGold: 0,
		ColorRGB: 0x93c5fd, AccentRGB: 0xfef08a, BaseHP: 110, BaseAtk: 24,
		AuraDesc: "光环：+20 生命 · +4 攻击（随宠物等级成长）",
		AuraHP:   20, AuraPower: 4,
		Sources: []CollectibleSource{{Kind: SourceStarter, Name: "圣殿新兵礼包", Ref: "starter"}},
	},
	{
		ID: 2, Name: "苍风灵枭", Element: "风系", Rarity: "rare", PriceGold: 120,
		ColorRGB: 0x6ee7b7, AccentRGB: 0xd1fae5, BaseHP: 100, BaseAtk: 26,
		AuraDesc:  "光环：+0.18 移速 · +2% 暴击（随宠物等级成长）",
		AuraSpeed: 0.18, AuraCrit: 0.02,
		Sources: []CollectibleSource{petVendor},
	},
	{
		ID: 3, Name: "冰晶小熊", Element: "冰系", Rarity: "epic", PriceGold: 220,
		ColorRGB: 0x38bdf8, AccentRGB: 0xe0f2fe, BaseHP: 138, BaseAtk: 22,
		AuraDesc: "光环：+45 生命 · +6 攻击（对战击败冰原雪兔可免费收服）",
		AuraHP:   45, AuraPower: 6,
		Sources: []CollectibleSource{petVendor, {Kind: SourceCapture, Name: "宠物对战 · 冰原雪兔", Ref: "duel-1"}},
	},
	{
		ID: 4, Name: "炽焰雏龙", Element: "火系", Rarity: "epic", PriceGold: 320,
		ColorRGB: 0xf97316, AccentRGB: 0xfde047, BaseHP: 122, BaseAtk: 31,
		AuraDesc:  "光环：+12 攻击 · +3% 暴击（随宠物等级成长）",
		AuraPower: 12, AuraCrit: 0.03,
		Sources: []CollectibleSource{petVendor, {Kind: SourceCapture, Name: "宠物对战 · 炽焰幼龙影", Ref: "duel-3"}},
	},
	{
		ID: 5, Name: "翡翠花灵", Element: "生命", Rarity: "epic", PriceGold: 260,
		ColorRGB: 0x4ade80, AccentRGB: 0xf472b6, BaseHP: 128, BaseAtk: 25,
		AuraDesc: "光环：+35 生命 · -3% 技能冷却（对战击败星穹魔偶可免费收服）",
		AuraHP:   35, AuraCDR: 0.03,
		Sources: []CollectibleSource{petVendor, {Kind: SourceCapture, Name: "宠物对战 · 星穹魔偶", Ref: "duel-2"}},
	},
	{
		ID: 6, Name: "虚空星灵", Element: "星穹", Rarity: "legendary", PriceGold: 480,
		ColorRGB: 0xa855f7, AccentRGB: 0x38bdf8, BaseHP: 145, BaseAtk: 35,
		AuraDesc: "传说光环：+60 生命 · +16 攻击 · +4% 暴击",
		AuraHP:   60, AuraPower: 16, AuraCrit: 0.04,
		Sources: []CollectibleSource{petVendor, {Kind: SourceDrop, Name: "【世界首领】琥珀古岩巨像", Ref: "worldboss-amber"}},
	},
}

// WildPetDuelDef defines one wild Pet Battle Arena opponent.
type WildPetDuelDef struct {
	Idx          uint8
	Name         string
	Element      string
	Level        uint8
	MaxHP        uint16
	Attack       uint16
	RewardGold   int
	RewardPetXP  int
	BonusItemID  string // optional bonus material reward on win
	CapturePetID uint8  // optional battle pet ID unlocked on first defeat (0 = none)
}

// WildPetDuelCatalog lists 4 scalable wild opponents for Battle Pet Arena duels.
var WildPetDuelCatalog = [4]WildPetDuelDef{
	{Idx: 0, Name: "荒野史莱姆幼体", Element: "生命", Level: 3, MaxHP: 95, Attack: 15, RewardGold: 45, RewardPetXP: 55, CapturePetID: 0},
	{Idx: 1, Name: "冰原雪兔", Element: "冰系", Level: 6, MaxHP: 135, Attack: 21, RewardGold: 75, RewardPetXP: 80, CapturePetID: 3},
	{Idx: 2, Name: "星穹魔偶", Element: "星穹", Level: 10, MaxHP: 185, Attack: 28, RewardGold: 120, RewardPetXP: 110, CapturePetID: 5},
	{Idx: 3, Name: "炽焰幼龙影", Element: "火系", Level: 14, MaxHP: 235, Attack: 34, RewardGold: 180, RewardPetXP: 150, BonusItemID: "starlight-essence", CapturePetID: 4},
}

// BattlePetAuraScale returns the authoritative level scaling multiplier for Battle Pet passive auras.
func BattlePetAuraScale(lv uint8) float64 {
	if lv < 1 {
		lv = 1
	}
	return 1.0 + float64(lv-1)*0.08
}

// BattlePetDuelStats computes the live level-scaled MaxHP and Attack of a Battle Pet.
func BattlePetDuelStats(def BattlePetDef, lv uint8) (maxHP, atk int) {
	if lv < 1 {
		lv = 1
	}
	return def.BaseHP + int(lv-1)*12, def.BaseAtk + int(lv-1)*3
}

// PetElementMultiplier returns the elemental advantage damage multiplier (1.25 when super-effective).
func PetElementMultiplier(atkElem, defElem string) float64 {
	switch atkElem {
	case "火系":
		if defElem == "冰系" || defElem == "生命" {
			return 1.25
		}
	case "冰系":
		if defElem == "风系" || defElem == "火系" {
			return 1.25
		}
	case "风系":
		if defElem == "生命" {
			return 1.25
		}
	case "生命":
		if defElem == "星穹" {
			return 1.25
		}
	case "奥术", "星穹":
		if defElem == "星穹" || defElem == "火系" {
			return 1.25
		}
	}
	return 1.0
}

// HunterBeastDef describes one tameable combat Hunter Beast with real AI & signature skill.
type HunterBeastDef struct {
	ID          uint8 // 1..4
	Name        string
	Family      string // 狂野 / 坚韧 / 狡诈
	TameCost    int
	ColorRGB    uint32
	AccentRGB   uint32
	MaxHP       int32
	AttackDmg   int32
	AttackCD    float32 // seconds between auto-bites
	TauntsBoss  bool
	SpecialName string
	SpecialDesc string
}

// HunterBeastCatalog lists all 4 tameable Hunter combat beasts (IDs 1..4).
var HunterBeastCatalog = [4]HunterBeastDef{
	{
		ID: 1, Name: "霜牙战狼", Family: "狂野系", TameCost: 0,
		ColorRGB: 0x94a3b8, AccentRGB: 0x38bdf8, MaxHP: 460, AttackDmg: 32, AttackCD: 1.35,
		SpecialName: "霜牙狂嚎", SpecialDesc: "撕咬爆发造成 2.2× 伤害并提升暴击威势",
	},
	{
		ID: 2, Name: "岩甲巨熊", Family: "坚韧系", TameCost: 140,
		ColorRGB: 0x92400e, AccentRGB: 0xf59e0b, MaxHP: 760, AttackDmg: 24, AttackCD: 1.65,
		TauntsBoss: true, SpecialName: "大地咆哮", SpecialDesc: "嘲讽首领与周围怪物，建立高额仇恨并自回 25% 生命",
	},
	{
		ID: 3, Name: "风翼猎隼", Family: "狡诈系", TameCost: 180,
		ColorRGB: 0x0ea5e9, AccentRGB: 0xfef08a, MaxHP: 420, AttackDmg: 36, AttackCD: 1.15,
		SpecialName: "疾风俯冲", SpecialDesc: "高速俯冲突袭目标造成高额穿透伤害",
	},
	{
		ID: 4, Name: "星陨幽豹", Family: "狂野系", TameCost: 260,
		ColorRGB: 0x4c1d95, AccentRGB: 0xc084fc, MaxHP: 520, AttackDmg: 42, AttackCD: 1.20,
		SpecialName: "暗影突袭", SpecialDesc: "瞬移扑杀目标造成 2.5× 暗星斩杀伤害",
	},
}

// CombatSummonDef describes one active timed Combat Summon entity.
type CombatSummonDef struct {
	Idx         uint8 // 0..3
	ModelID     uint8 // 1..4
	Name        string
	Role        string // 远程输出 / 高频炮台 / 群体治疗 / 爆发惩击
	ColorRGB    uint32
	AccentRGB   uint32
	DurationSec int
	CooldownSec int
	IntervalSec float32
	PowerValue  int32 // damage per shot or heal per pulse
	IsHealer    bool
	Desc        string
}

// CombatSummonCatalog lists all 4 active Combat Summons (indices 0..3).
var CombatSummonCatalog = [4]CombatSummonDef{
	{
		Idx: 0, ModelID: 1, Name: "星穹水元素", Role: "远程冰箭",
		ColorRGB: 0x38bdf8, AccentRGB: 0xe0f2fe, DurationSec: 25, CooldownSec: 18, IntervalSec: 1.5, PowerValue: 34,
		Desc: "持续 25 秒 · 每 1.5 秒向目标发射寒冰星箭造成 34 点元素伤害",
	},
	{
		Idx: 1, ModelID: 2, Name: "奥术机枪炮台", Role: "高频火力",
		ColorRGB: 0xf59e0b, AccentRGB: 0xa855f7, DurationSec: 22, CooldownSec: 16, IntervalSec: 0.9, PowerValue: 24,
		Desc: "持续 22 秒 · 工程自动索敌炮台，每 0.9 秒高速倾泻奥术弹幕",
	},
	{
		Idx: 2, ModelID: 3, Name: "圣泉治疗图腾", Role: "群体治疗",
		ColorRGB: 0x22c55e, AccentRGB: 0xfef08a, DurationSec: 20, CooldownSec: 20, IntervalSec: 2.0, PowerValue: 48, IsHealer: true,
		Desc: "持续 20 秒 · 每 2 秒脉冲治愈召唤者及附近友方 48 点生命",
	},
	{
		Idx: 3, ModelID: 4, Name: "暗影女武神", Role: "爆发惩击",
		ColorRGB: 0x7c3aed, AccentRGB: 0xf472b6, DurationSec: 18, CooldownSec: 24, IntervalSec: 1.35, PowerValue: 46,
		Desc: "持续 18 秒 · 召唤星穹女武神降临战场，连续释放高额暗星惩击",
	},
}

// PetState persists unlocked/active Battle Pets, levels, Duel wins, and tamed/active Hunter Beasts.
type PetState struct {
	Initialized        bool     `json:"initialized"`
	UnlockedBattleMask uint16   `json:"unlockedBattleMask"`
	ActiveBattlePet    uint8    `json:"activeBattlePet,omitempty"`
	BattleLevels       [6]uint8 `json:"battleLevels"`
	BattleXPs          [6]uint8 `json:"battleXPs,omitempty"`
	DuelWins           uint16   `json:"duelWins,omitempty"`
	TamedBeastMask     uint8    `json:"tamedBeastMask"`
	ActiveBeast        uint8    `json:"activeBeast,omitempty"`
	BeastStance        uint8    `json:"beastStance,omitempty"`
}

func (p *Profile) initPetState() {
	p.Pets = PetState{
		Initialized:        true,
		UnlockedBattleMask: DefaultUnlockedBattlePets,
		BattleLevels:       [6]uint8{1, 1, 1, 1, 1, 1},
		TamedBeastMask:     DefaultTamedHunterBeasts,
		BeastStance:        protocol.BeastStanceAssist,
	}
}

// EnsurePetsInitialized backfills starter Pet & Beast unlocks on legacy saves.
func (p *Profile) EnsurePetsInitialized() {
	if p.Pets.Initialized {
		p.Pets.UnlockedBattleMask |= DefaultUnlockedBattlePets
		p.Pets.TamedBeastMask |= DefaultTamedHunterBeasts
		for i := range 6 {
			if p.Pets.BattleLevels[i] < 1 {
				p.Pets.BattleLevels[i] = 1
			}
		}
		return
	}
	p.initPetState()
}

func (p *Profile) IsBattlePetUnlocked(id uint8) bool {
	p.EnsurePetsInitialized()
	if id < 1 || int(id) > len(BattlePetCatalog) {
		return false
	}
	return p.Pets.UnlockedBattleMask&(1<<(id-1)) != 0
}

func (p *Profile) UnlockBattlePet(id uint8) (BattlePetDef, error) {
	p.EnsurePetsInitialized()
	if id < 1 || int(id) > len(BattlePetCatalog) {
		return BattlePetDef{}, fmt.Errorf("无效战斗宠物编号")
	}
	def := BattlePetCatalog[id-1]
	if p.IsBattlePetUnlocked(id) {
		return def, nil
	}
	if p.Gold < def.PriceGold {
		return BattlePetDef{}, fmt.Errorf("金币不足（领养 %s 需要 %d 金，当前持有 %d 金）", def.Name, def.PriceGold, p.Gold)
	}
	p.Gold -= def.PriceGold
	p.Pets.UnlockedBattleMask |= 1 << (id - 1)
	p.Pets.ActiveBattlePet = id
	return def, nil
}

func (p *Profile) GrantCapturedBattlePet(id uint8) bool {
	p.EnsurePetsInitialized()
	if id < 1 || int(id) > len(BattlePetCatalog) || p.IsBattlePetUnlocked(id) {
		return false
	}
	p.Pets.UnlockedBattleMask |= 1 << (id - 1)
	return true
}

func (p *Profile) SetActiveBattlePet(id uint8) (string, error) {
	p.EnsurePetsInitialized()
	if id == 0 {
		p.Pets.ActiveBattlePet = 0
		return "已收回战斗宠物", nil
	}
	if !p.IsBattlePetUnlocked(id) {
		return "", fmt.Errorf("尚未解锁该战斗宠物")
	}
	p.Pets.ActiveBattlePet = id
	return fmt.Sprintf("已召唤战斗宠物：%s（%s）", BattlePetCatalog[id-1].Name, BattlePetCatalog[id-1].AuraDesc), nil
}

func (p *Profile) AddBattlePetXP(id uint8, xp int) (newLv uint8, leveled bool) {
	p.EnsurePetsInitialized()
	if id < 1 || int(id) > len(BattlePetCatalog) || xp <= 0 {
		return 1, false
	}
	idx := id - 1
	lv := p.Pets.BattleLevels[idx]
	cur := int(p.Pets.BattleXPs[idx]) + xp
	for lv < MaxBattlePetLevel && cur >= 100 {
		cur -= 100
		lv++
		leveled = true
	}
	if lv >= MaxBattlePetLevel {
		lv = MaxBattlePetLevel
		cur = 0
	}
	p.Pets.BattleLevels[idx] = lv
	p.Pets.BattleXPs[idx] = uint8(cur)
	return lv, leveled
}

func (p *Profile) FeedBattlePet(id uint8) (uint8, bool, error) {
	p.EnsurePetsInitialized()
	if !p.IsBattlePetUnlocked(id) {
		return 0, false, fmt.Errorf("尚未解锁该战斗宠物")
	}
	if p.Pets.BattleLevels[id-1] >= MaxBattlePetLevel {
		return MaxBattlePetLevel, false, fmt.Errorf("该宠物已达满级 Lv.%d", MaxBattlePetLevel)
	}
	if p.Gold < PetFeedGoldCost {
		return 0, false, fmt.Errorf("金币不足（喂食口粮需 %d 金）", PetFeedGoldCost)
	}
	p.Gold -= PetFeedGoldCost
	lv, leveled := p.AddBattlePetXP(id, PetFeedXPGrant)
	return lv, leveled, nil
}

// PetTreatItems lists crafted Cooking dishes accepted as +100 XP pet treats (consumed from Bag or Bank).
var PetTreatItems = [4]string{"cooked-frostfish", "cooked-skewers", "cooked-roast", "feast-starlight"}

// FeedBattlePetWithCookedFood consumes 1 crafted Cooking dish from Bag or Warehouse
// to grant +100 Pet XP (instant level-up) with zero Gold cost.
func (p *Profile) FeedBattlePetWithCookedFood(id uint8) (foodID string, newLv uint8, leveled bool, err error) {
	p.EnsurePetsInitialized()
	if !p.IsBattlePetUnlocked(id) {
		return "", 0, false, fmt.Errorf("尚未解锁该战斗宠物")
	}
	if p.Pets.BattleLevels[id-1] >= MaxBattlePetLevel {
		return "", MaxBattlePetLevel, false, fmt.Errorf("该宠物已达满级 Lv.%d", MaxBattlePetLevel)
	}
	for _, fid := range PetTreatItems {
		if p.TotalMaterialCount(fid) > 0 {
			if _, err := p.consumeMaterial(fid, 1); err != nil {
				return "", 0, false, err
			}
			lv, up := p.AddBattlePetXP(id, PetTreatXPGrant)
			return fid, lv, up, nil
		}
	}
	return "", 0, false, fmt.Errorf("缺少烹饪料理（烤鱼/烤串/烤肉/盛宴），请先在专业工坊烹饪")
}

func (p *Profile) IsHunterBeastTamed(id uint8) bool {
	p.EnsurePetsInitialized()
	if id < 1 || int(id) > len(HunterBeastCatalog) {
		return false
	}
	return p.Pets.TamedBeastMask&(1<<(id-1)) != 0
}

func (p *Profile) TameHunterBeast(id uint8) (HunterBeastDef, error) {
	p.EnsurePetsInitialized()
	if id < 1 || int(id) > len(HunterBeastCatalog) {
		return HunterBeastDef{}, fmt.Errorf("无效战兽编号")
	}
	def := HunterBeastCatalog[id-1]
	if p.IsHunterBeastTamed(id) {
		p.Pets.ActiveBeast = id
		return def, nil
	}
	if p.Gold < def.TameCost {
		return HunterBeastDef{}, fmt.Errorf("驯服 %s 需要 %d 金（诱饵与契约费），当前持有 %d 金", def.Name, def.TameCost, p.Gold)
	}
	p.Gold -= def.TameCost
	p.Pets.TamedBeastMask |= 1 << (id - 1)
	p.Pets.ActiveBeast = id
	return def, nil
}

func (p *Profile) SetActiveHunterBeast(id uint8) (string, error) {
	p.EnsurePetsInitialized()
	if id == 0 {
		p.Pets.ActiveBeast = 0
		return "已解散当前猎人战兽", nil
	}
	if !p.IsHunterBeastTamed(id) {
		return "", fmt.Errorf("尚未驯服该战兽，请先点击驯服")
	}
	p.Pets.ActiveBeast = id
	def := HunterBeastCatalog[id-1]
	return fmt.Sprintf("已召唤猎人战兽：%s（%s · %s）", def.Name, def.Family, def.SpecialName), nil
}

func (p *Profile) SetBeastStance(stance uint8) string {
	p.EnsurePetsInitialized()
	p.Pets.BeastStance = stance % 3
	labels := [3]string{"协助模式（自动协同进攻）", "防御模式（守护主人反击）", "被动模式（仅跟随不主动攻击）"}
	return "战兽姿态已切换：" + labels[p.Pets.BeastStance]
}

// PetStatBonuses returns the active summoned Battle Pet's permanent aura bonuses
// scaled by its level (Lv.1..25). Returns zero when no Battle Pet is summoned.
func (p *Profile) PetStatBonuses() StatBonuses {
	if !p.Pets.Initialized || p.Pets.ActiveBattlePet < 1 || int(p.Pets.ActiveBattlePet) > len(BattlePetCatalog) {
		return StatBonuses{}
	}
	id := p.Pets.ActiveBattlePet
	def := BattlePetCatalog[id-1]
	scale := BattlePetAuraScale(p.Pets.BattleLevels[id-1])
	return StatBonuses{
		MaxHealth:   def.AuraHP * scale,
		PowerBonus:  def.AuraPower * scale,
		MoveSpeed:   def.AuraSpeed,
		CritChance:  def.AuraCrit,
		CooldownPct: def.AuraCDR,
	}
}
