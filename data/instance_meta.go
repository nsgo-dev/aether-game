package data

// Instance catalog layout constants shared by simulation, progression, and client UI.
const (
	FivePlayerWingCount = 3 // Wings 0..2: 5-Player Dungeons
	RaidWingStart       = 3 // Wings 3..5: 10-Player Raid ("星穹深渊圣殿")
	RaidBossCount       = 3
	TotalEncounterCount = FivePlayerWingCount + RaidBossCount
	DifficultyCount     = 4 // 0=Normal, 1=Heroic, 2=Mythic, 3=Mythic+
)

// Difficulty tier identifiers.
const (
	DiffNormal     uint8 = 0
	DiffHeroic     uint8 = 1
	DiffMythic     uint8 = 2
	DiffMythicPlus uint8 = 3
)

// Mythic+ weekly affix bitmask flags.
const (
	AffixEnrage    uint8 = 1 << 0 // 狂暴: 首领血量低于 30% 时伤害 +30%
	AffixExplosive uint8 = 1 << 1 // 易爆: 周期性刷出易爆虚空珠，未转火击破将引爆全团
	AffixFortified uint8 = 1 << 2 // 坚韧: 小怪与晶柱生命 +35%，首领施法更快
)

// DifficultyDef describes tuning and presentation for one instance difficulty tier.
type DifficultyDef struct {
	ID         uint8
	Label      string
	ShortTag   string
	HPMult     float64
	DamageMult float64
	RewardMult float64
	EnrageMult float64
	Summary    string
	AccentRGB  uint32
}

// DifficultyCatalog lists all 4 authoritative dungeon & raid difficulty tiers.
var DifficultyCatalog = [DifficultyCount]DifficultyDef{
	{
		ID:         DiffNormal,
		Label:      "普通",
		ShortTag:   "1.0×",
		HPMult:     1.0,
		DamageMult: 1.0,
		RewardMult: 1.0,
		EnrageMult: 1.0,
		Summary:    "标准首领机制 · 适合开荒熟悉流程",
		AccentRGB:  0x15803d,
	},
	{
		ID:         DiffHeroic,
		Label:      "英雄",
		ShortTag:   "1.5×",
		HPMult:     1.5,
		DamageMult: 1.25,
		RewardMult: 1.55,
		EnrageMult: 0.88,
		Summary:    "解锁坦克破甲重击与冲击波 · 高额金币与碎片",
		AccentRGB:  0x1d4ed8,
	},
	{
		ID:         DiffMythic,
		Label:      "史诗",
		ShortTag:   "2.2×",
		HPMult:     2.2,
		DamageMult: 1.55,
		RewardMult: 2.25,
		EnrageMult: 0.78,
		Summary:    "三阶段首领机制 · 周期性易爆虚空珠与史诗掉落",
		AccentRGB:  0x7e22ce,
	},
	{
		ID:         DiffMythicPlus,
		Label:      "史诗秘境 M+",
		ShortTag:   "2.8×+",
		HPMult:     2.8,
		DamageMult: 1.85,
		RewardMult: 3.10,
		EnrageMult: 0.68,
		Summary:    "钥石层数 (+2~+15) · 激活周词缀（狂暴/易爆/坚韧）",
		AccentRGB:  0xb45309,
	},
}

// DifficultyByID returns the DifficultyDef for diff (clamped to Normal).
func DifficultyByID(diff uint8) DifficultyDef {
	if int(diff) < len(DifficultyCatalog) {
		return DifficultyCatalog[diff]
	}
	return DifficultyCatalog[0]
}

// ActiveAffixesForRun computes the active affix bitmask for a difficulty and M+ keystone level.
func ActiveAffixesForRun(diff, keyLevel uint8) uint8 {
	if diff != DiffMythicPlus {
		return 0
	}
	if keyLevel < 2 {
		keyLevel = 2
	}
	mask := AffixEnrage
	if keyLevel >= 5 {
		mask |= AffixExplosive
	}
	if keyLevel >= 9 {
		mask |= AffixFortified
	}
	return mask
}

// AffixSummary formats active affix bits into concise Chinese pill labels.
func AffixLabels(mask uint8) []string {
	var out []string
	if mask&AffixEnrage != 0 {
		out = append(out, "狂暴")
	}
	if mask&AffixExplosive != 0 {
		out = append(out, "易爆")
	}
	if mask&AffixFortified != 0 {
		out = append(out, "坚韧")
	}
	return out
}

// RaidBossMeta holds presentation and mechanic handbook info for each boss of
// the 10-player Raid "星穹深渊圣殿".
type RaidBossMeta struct {
	WingIdx       uint8
	BossIdx       uint8
	EncounterID   string
	Name          string
	Title         string
	RecommendedLv int
	Mechanics     []string
	Summary       string
}

// RaidName is the display title of the 10-player Raid instance.
const RaidName = "星穹深渊圣殿"

// RaidBosses lists the 3 sequential Raid bosses in progression order.
var RaidBosses = [RaidBossCount]RaidBossMeta{
	{
		WingIdx:       3,
		BossIdx:       0,
		EncounterID:   "raid-abyssal-warden",
		Name:          "深渊守门者·墨洛克",
		Title:         "一号首领 · 圣殿外庭",
		RecommendedLv: 5,
		Mechanics:     []string{"碎盾破甲（换坦）", "深渊晶柱护盾", "虚空箭（打断）"},
		Summary:       "主坦叠满 2 层破甲时副坦嘲讽换坦，P2 优先转火击破两座深渊晶柱。",
	},
	{
		WingIdx:       4,
		BossIdx:       1,
		EncounterID:   "raid-frostfire-twins",
		Name:          "霜焰双子·艾拉与索尔",
		Title:         "二号首领 · 冰火回廊",
		RecommendedLv: 7,
		Mechanics:     []string{"星阵分摊", "内圈安全冲击波", "霜蚀驱散", "晶柱转火"},
		Summary:       "团队集合分摊星阵陨石；释放星穹冲击波时全团贴近首领内圈规避击退。",
	},
	{
		WingIdx:       5,
		BossIdx:       2,
		EncounterID:   "raid-eclipse-emperor",
		Name:          "蚀星主宰·阿斯特拉",
		Title:         "终极首领 · 星穹王座",
		RecommendedLv: 9,
		Mechanics:     []string{"三阶段狂暴", "易爆虚空珠", "碎盾破甲", "全团分摊", "冲击波"},
		Summary:       "完整三阶段首领战：P3 阶段刷出易爆虚空珠并加速狂暴，务必打断审判并转火宝珠。",
	},
}
