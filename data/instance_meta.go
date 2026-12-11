package data

import (
	"fmt"
	"time"
)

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
	AffixEnrage    uint8 = 1 << 0 // Frenzied (怒潮): boss phase 3 deals +30% damage
	AffixExplosive uint8 = 1 << 1 // Volatile (动荡): unstable orbs spawn from phase 2 and detonate on the party unless killed
	AffixFortified uint8 = 1 << 2 // Hardened (硬化): adds and crystals +35% health, the boss casts faster
	AffixTempest   uint8 = 1 << 3 // Tempest (风暴): every TempestPulseSec a storm gust hits every player for TempestPulsePct of max health
	// AffixCount is the number of distinct Mythic+ affixes in the weekly rotation.
	AffixCount = 4
)

// Tempest affix tuning: the gust period in seconds and the share of each player's max health it deals (before difficulty scaling and damage taken).
const (
	TempestPulseSec = 15.0
	TempestPulsePct = 0.05
)

// AffixRotation is the weekly Mythic+ affix schedule. Week w (AffixWeekIndex) uses row w % len(AffixRotation): a keystone at +2 or higher gets the first affix, +5 adds the second and +9 the third. Every affix leads one week of the four-week cycle.
var AffixRotation = [AffixCount][3]uint8{
	{AffixEnrage, AffixExplosive, AffixFortified},
	{AffixFortified, AffixTempest, AffixEnrage},
	{AffixExplosive, AffixEnrage, AffixTempest},
	{AffixTempest, AffixFortified, AffixExplosive},
}

// Keystone levels at which the second and third weekly affixes join the run.
const (
	AffixSecondKeyLevel uint8 = 5
	AffixThirdKeyLevel  uint8 = 9
)

// Weekly reset schedule shared by raid lockouts, the Mythic+ affix rotation and the weekly vaults: every week resets at LockoutResetWeekday LockoutResetHourUTC:00 UTC.
const (
	LockoutResetWeekday = time.Wednesday
	LockoutResetHourUTC = 4
)

// lockoutEpoch is a Monday 00:00 UTC; week indexes count whole reset weeks since the first reset after it.
var lockoutEpoch = time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)

// lockoutResetOffset is how far after Monday 00:00 UTC the weekly reset happens.
func lockoutResetOffset() time.Duration {
	days := (int(LockoutResetWeekday) + 6) % 7 // Monday = 0
	return time.Duration(days)*24*time.Hour + time.Duration(LockoutResetHourUTC)*time.Hour
}

// LockoutCycleKey names the weekly reset cycle containing now ("2026-W50"): the ISO week of now shifted back by the reset offset, so the key changes exactly at LockoutResetWeekday LockoutResetHourUTC:00 UTC. Keys of later cycles sort after earlier ones.
func LockoutCycleKey(now time.Time) string {
	year, week := now.UTC().Add(-lockoutResetOffset()).ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

// AffixWeekIndex is the number of whole weekly reset cycles between the epoch and now; it drives the Mythic+ affix rotation.
func AffixWeekIndex(now time.Time) int {
	d := now.UTC().Add(-lockoutResetOffset()).Sub(lockoutEpoch)
	if d < 0 {
		return 0
	}
	return int(d / (7 * 24 * time.Hour))
}

// NextLockoutReset returns the first weekly reset strictly after now.
func NextLockoutReset(now time.Time) time.Time {
	week := AffixWeekIndex(now)
	next := lockoutEpoch.Add(lockoutResetOffset()).Add(time.Duration(week+1) * 7 * 24 * time.Hour)
	for !next.After(now) {
		next = next.Add(7 * 24 * time.Hour)
	}
	return next
}

// PvP rating seasons: season n runs from PvPSeasonEpoch + n*PvPSeasonLengthDays days, and a new season resets every character's arena rating and season record.
const PvPSeasonLengthDays = 28

// PvPSeasonEpoch is the start of PvP season 1.
var PvPSeasonEpoch = time.Date(2026, time.January, 7, 4, 0, 0, 0, time.UTC)

// PvPSeasonID returns the 1-based PvP season number containing now (season 1 for any time before the epoch).
func PvPSeasonID(now time.Time) uint16 {
	d := now.UTC().Sub(PvPSeasonEpoch)
	if d < 0 {
		return 1
	}
	return uint16(d/(PvPSeasonLengthDays*24*time.Hour)) + 1
}

// PvPSeasonEnd returns when season id ends (the start of the next season).
func PvPSeasonEnd(id uint16) time.Time {
	return PvPSeasonEpoch.Add(time.Duration(max(1, int(id))) * PvPSeasonLengthDays * 24 * time.Hour)
}

// Raid encounter rules. Every raid boss carries coordination mechanics (soaks, interrupt chains, orbs to kill); each one the raid fails adds a Rift Fracture stack, and at RaidFractureLimit stacks the boss casts Rift Collapse, killing every raider, so ignoring a coordination mechanic wipes the pull. A wipe resets the stacks with the encounter. After the hard enrage timer a raid boss also pulses Annihilation every HardEnragePulseSec whose n-th pulse deals n times HardEnragePulsePct of every raider's max health (the fourth pulse is lethal), so a raid that cannot kill the boss in time always wipes.
const (
	RaidFractureLimit  = 3
	HardEnragePulseSec = 2.0
	HardEnragePulsePct = 0.25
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
		Summary:    "钥石层数 (+2~+15) · 每周轮换词缀（怒潮/动荡/硬化/风暴）",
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

// ActiveAffixesForRun computes the active affix bitmask for a difficulty and M+ keystone level in rotation week (AffixWeekIndex of the server date).
func ActiveAffixesForRun(diff, keyLevel uint8, week int) uint8 {
	if diff != DiffMythicPlus {
		return 0
	}
	if keyLevel < 2 {
		keyLevel = 2
	}
	row := AffixRotation[((week%AffixCount)+AffixCount)%AffixCount]
	mask := row[0]
	if keyLevel >= AffixSecondKeyLevel {
		mask |= row[1]
	}
	if keyLevel >= AffixThirdKeyLevel {
		mask |= row[2]
	}
	return mask
}

// AffixLabels formats active affix bits into concise Chinese pill labels.
func AffixLabels(mask uint8) []string {
	var out []string
	if mask&AffixEnrage != 0 {
		out = append(out, "怒潮")
	}
	if mask&AffixExplosive != 0 {
		out = append(out, "动荡")
	}
	if mask&AffixFortified != 0 {
		out = append(out, "硬化")
	}
	if mask&AffixTempest != 0 {
		out = append(out, "风暴")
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
