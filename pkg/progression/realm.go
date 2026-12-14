package progression

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/data"
)

const (
	// MaxDailyArenaRewards caps rewarded Arena matches per UTC day.
	MaxDailyArenaRewards uint8 = 5
	// MaxDailyBGRewards caps rewarded Battleground matches per UTC day.
	MaxDailyBGRewards uint8 = 3
	// MaxDailyDuelRewards caps rewarded open-world duels per UTC day.
	MaxDailyDuelRewards uint8 = 5
	// MaxDailyHomesteadHarvests caps daily Homestead resource harvests per UTC day.
	MaxDailyHomesteadHarvests uint8 = 3
)

// PvPKind identifies the kind of a finished PvP fight for RecordPvPResult.
type PvPKind uint8

// PvP fight kinds. Practice kinds are fights against clearly labeled AI sparring bots offered when a queue cannot fill; they never change rating or win counts.
const (
	PvPDuel PvPKind = iota
	PvPArena
	PvPBattleground
	PvPPracticeArena
	PvPPracticeBattleground
	// PvPArena2v2 is the rated 2v2 Arena: teams are matched by rating and every fighter's personal season rating moves by EloDelta against the opposing team's mean rating.
	PvPArena2v2
)

// Rated reports whether fights of kind move the season arena rating.
func (k PvPKind) Rated() bool { return k == PvPArena || k == PvPArena2v2 }

// ArenaStartRating is the rating every character starts each PvP season with.
const ArenaStartRating = 1200

// ArenaMinRating is the floor of the persisted Elo arena rating.
const ArenaMinRating = 800

// EloDelta returns the Elo rating change (K = 32) for a player rated rating who won or lost against opp.
func EloDelta(rating, opp uint16, won bool) int {
	expected := 1 / (1 + math.Pow(10, (float64(opp)-float64(rating))/400))
	score := 0.0
	if won {
		score = 1
	}
	return int(math.Round(32 * (score - expected)))
}

// HonorShopDef describes one PvP Honor Quartermaster reward item.
type HonorShopDef struct {
	Idx       uint8
	Name      string
	Desc      string
	HonorCost int
	Gold      int
	Shards    int
	Crystals  int
	ItemID    string
	ItemCnt   int
}

// HonorShopCatalog lists 4 PvP Honor Quartermaster rewards purchasable with Economy.Honor.
var HonorShopCatalog = [4]HonorShopDef{
	{Idx: 0, Name: "角斗士战备药箱", Desc: "狂战合剂 ×3 + 生命药水 ×5", HonorCost: 80, ItemID: "elixir-fury", ItemCnt: 3},
	{Idx: 1, Name: "荣誉以太碎片袋", Desc: "立得 10 以太碎片 + 200 金币", HonorCost: 120, Gold: 200, Shards: 10},
	{Idx: 2, Name: "统帅精锻材料箱", Desc: "星光精华 ×4 + 星铁磨刀石 ×3", HonorCost: 180, ItemID: "starlight-essence", ItemCnt: 4},
	{Idx: 3, Name: "大元帅荣耀典藏匣", Desc: "立得 260 星辉结晶 + 16 以太碎片", HonorCost: 260, Crystals: 260, Shards: 16},
}

// PvPRankNames lists the 7 military PvP ranks from Recruit to Grand Marshal.
var PvPRankNames = [7]string{
	"新兵",
	"列兵",
	"军士",
	"骑士",
	"指挥官",
	"统帅",
	"大元帅",
}

// PvPRankForRating maps an Arena rating and BG wins into PvP Rank 0..6.
func PvPRankForRating(rating uint16, bgWins uint16) uint8 {
	score := int(rating) + int(bgWins)*25
	switch {
	case score >= 1900:
		return 6
	case score >= 1720:
		return 5
	case score >= 1560:
		return 4
	case score >= 1420:
		return 3
	case score >= 1300:
		return 2
	case score >= 1220:
		return 1
	default:
		return 0
	}
}

// FactionDef describes one of the 4 continent factions with Reputation progression.
type FactionDef struct {
	Idx      uint8
	Name     string
	Region   string
	Desc     string
	ColorRGB uint32
	Rewards  [3]FactionTierReward // 0=友善(300), 1=尊敬(900), 2=崇拜(3000)
}

// FactionTierReward describes one claimable faction reputation milestone.
type FactionTierReward struct {
	TierLabel string
	ReqRep    uint16
	Desc      string
	Gold      int
	Crystals  int
	Shards    int
	ItemID    string
	ItemCnt   int
}

// FactionCatalog defines the 4 major factions aligned with Windrise's 4 biomes.
var FactionCatalog = [4]FactionDef{
	{
		Idx: 0, Name: "晨曦骑士团", Region: "风起草原",
		Desc: "守卫晨曦港与星辉圣坛的先锋军团，击杀野外魔物或提交委派提升声望", ColorRGB: 0x0284c7,
		Rewards: [3]FactionTierReward{
			{TierLabel: "友善", ReqRep: 300, Desc: "+200 金币 · 生命药水 ×4", Gold: 200, ItemID: "health-potion", ItemCnt: 4},
			{TierLabel: "尊敬", ReqRep: 900, Desc: "+8 以太碎片 · 狂战合剂 ×2", Shards: 8, ItemID: "elixir-fury", ItemCnt: 2},
			{TierLabel: "崇拜", ReqRep: 3000, Desc: "+300 星辉结晶 · 15 以太碎片", Crystals: 300, Shards: 15},
		},
	},
	{
		Idx: 1, Name: "凛冬秘社", Region: "龙脊雪峰",
		Desc: "研究星穹奥术与元素共鸣的霜峰学者团，通关秘境或捐献物资提升声望", ColorRGB: 0x7c3aed,
		Rewards: [3]FactionTierReward{
			{TierLabel: "友善", ReqRep: 300, Desc: "+200 金币 · 法力药水 ×4", Gold: 200, ItemID: "mana-potion", ItemCnt: 4},
			{TierLabel: "尊敬", ReqRep: 900, Desc: "星光精华 ×4 · 奥能合剂 ×2", ItemID: "starlight-essence", ItemCnt: 4},
			{TierLabel: "崇拜", ReqRep: 3000, Desc: "+300 星辉结晶 · 星光精华 ×6", Crystals: 300, ItemID: "starlight-essence", ItemCnt: 6},
		},
	},
	{
		Idx: 2, Name: "琥珀商盟", Region: "琥珀峡谷",
		Desc: "横跨大陆的商会与锻造工匠行会，捐献商路补给或参与活动提升声望", ColorRGB: 0xd97706,
		Rewards: [3]FactionTierReward{
			{TierLabel: "友善", ReqRep: 300, Desc: "+350 金币 · 铁矿石 ×6", Gold: 350, ItemID: "iron-ore", ItemCnt: 6},
			{TierLabel: "尊敬", ReqRep: 900, Desc: "+600 金币 · 10 以太碎片", Gold: 600, Shards: 10},
			{TierLabel: "崇拜", ReqRep: 3000, Desc: "+300 星辉结晶 · 1200 金币", Crystals: 300, Gold: 1200},
		},
	},
	{
		Idx: 3, Name: "翡翠议会", Region: "翡翠湿地",
		Desc: "守护古树林泽与灵脉生态的德鲁伊议会，采集与净化世界事件提升声望", ColorRGB: 0x15803d,
		Rewards: [3]FactionTierReward{
			{TierLabel: "友善", ReqRep: 300, Desc: "+200 金币 · 阳叶草 ×6", Gold: 200, ItemID: "sunleaf-herb", ItemCnt: 6},
			{TierLabel: "尊敬", ReqRep: 900, Desc: "星辉盛宴 ×3 · 8 以太碎片", Shards: 8, ItemID: "feast-starlight", ItemCnt: 3},
			{TierLabel: "崇拜", ReqRep: 3000, Desc: "+300 星辉结晶 · 狂战合剂 ×4", Crystals: 300, ItemID: "elixir-fury", ItemCnt: 4},
		},
	},
}

// FactionStandingLabel returns the reputation standing label (hostile through exalted tiers) for rep points.
func FactionStandingLabel(rep uint16) string {
	switch {
	case rep >= 3000:
		return "崇拜"
	case rep >= 1800:
		return "崇敬"
	case rep >= 900:
		return "尊敬"
	case rep >= 300:
		return "友善"
	default:
		return "中立"
	}
}

// HomesteadFacilityDef describes one constructible/upgradeable facility in the player's Homestead.
type HomesteadFacilityDef struct {
	Idx        uint8
	Name       string
	Tag        string
	Desc       string
	BaseGold   int
	Prosperity uint16
	YieldLabel string
	ColorRGB   uint32
}

// HomesteadFacilityCatalog lists 6 Starlight Homestead facilities (each Lv.0..Lv.3).
var HomesteadFacilityCatalog = [6]HomesteadFacilityDef{
	{Idx: 0, Name: "星辉壁炉", Tag: "休憩", Desc: "温暖庄园大厅，激活休憩赐福并提高基础繁荣度", BaseGold: 80, Prosperity: 140, YieldLabel: "+60 金币/次", ColorRGB: 0xea580c},
	{Idx: 1, Name: "秘法炼金台", Tag: "炼金", Desc: "自动提纯魔力晶尘，收获时产出额外星光精华", BaseGold: 100, Prosperity: 160, YieldLabel: "+1 星光精华/级", ColorRGB: 0x7c3aed},
	{Idx: 2, Name: "宗师锻造砧", Tag: "锻造", Desc: "精炼以太矿脉，收获时稳定产出强化以太碎片", BaseGold: 100, Prosperity: 160, YieldLabel: "+2 以太碎片/级", ColorRGB: 0x0284c7},
	{Idx: 3, Name: "冥想喷泉", Tag: "灵脉", Desc: "汇聚风鸣灵泉，显著提升庄园整体繁荣评分", BaseGold: 120, Prosperity: 220, YieldLabel: "+220 繁荣度/级", ColorRGB: 0x0d9488},
	{Idx: 4, Name: "灵草温室", Tag: "种植", Desc: "培育阳叶草与稀有灵材，收获附带炼金药草", BaseGold: 90, Prosperity: 150, YieldLabel: "+2 阳叶草/级", ColorRGB: 0x16a34a},
	{Idx: 5, Name: "演武木桩", Tag: "战备", Desc: "庄园专属试炼场，提升战备金币与荣誉收益", BaseGold: 110, Prosperity: 180, YieldLabel: "+80 金币/级", ColorRGB: 0xdc2626},
}

// CodexEntryDef describes one Monster or Raid/Dungeon Boss entry in the Bestiary Codex.
type CodexEntryDef struct {
	Idx       uint8
	Name      string
	Category  string // "野外魔物" or "秘境首领"
	Zone      string
	Element   string
	Weakness  string
	Drops     string
	Lore      string
	RewardCry int
}

// CodexCatalog lists 8 iconic creatures & bosses in the Monster Bestiary Codex.
var CodexCatalog = [8]CodexEntryDef{
	{Idx: 0, Name: "风史莱姆", Category: "野外魔物", Zone: "风起草原", Element: "风", Weakness: "火 / 雷扩散", Drops: "金币 · 阳叶草 · 治疗药水", Lore: "由风起草原游离风元素凝结而成，成群游荡于晨曦港外围。", RewardCry: 50},
	{Idx: 1, Name: "遗迹斥候", Category: "野外魔物", Zone: "翡翠古遗迹", Element: "雷", Weakness: "冰超导 / 火超载", Drops: "金币 · 奥术齿轮 · 以太碎片", Lore: "失落纪元遗留的自律侦察构装体，仍在巡视古老列柱廊。", RewardCry: 50},
	{Idx: 2, Name: "霜语雪狼", Category: "野外魔物", Zone: "龙脊雪峰", Element: "冰", Weakness: "火融化", Drops: "野兽鲜肉 · 冰鳞矿 · 金币", Lore: "栖息在雪线之上的敏捷群居掠食者，常以冻伤吐息减速猎物。", RewardCry: 50},
	{Idx: 3, Name: "星岭守卫", Category: "野外精英", Zone: "琥珀峡谷", Element: "雷", Weakness: "冰 / 破甲", Drops: "以太碎片 · 星光精华 · 宝石", Lore: "身披琥珀晶甲的重装守护者，是峡谷商路的最大威胁。", RewardCry: 60},
	{Idx: 4, Name: "龙脊冰魔像", Category: "世界首领", Zone: "龙脊雪峰", Element: "冰", Weakness: "火融化爆发", Drops: "史诗装备 · 大量以太碎片", Lore: "沉睡在冰川核心的远古巨像，苏醒时会引发大范围冰霜震荡。", RewardCry: 80},
	{Idx: 5, Name: "潮汐女妖 · 艾瑟琳", Category: "秘境首领", Zone: "以太尖塔", Element: "冰 / 水", Weakness: "打断读条 / 破盾", Drops: "史诗武器 · 幻化时装 · 勇气点", Lore: "以太尖塔深处的潮汐歌者，二阶段会召唤晶柱护盾并释放深渊诅咒。", RewardCry: 100},
	{Idx: 6, Name: "霜焰领主 · 维克多", Category: "秘境首领", Zone: "霜塔圣殿", Element: "火 / 冰", Weakness: "分摊光环 / 驱散灼烧", Drops: "霜纹套装 · 冰川利刃", Lore: "同时驾驭极寒与烈焰的堕落统帅，考验小队走位与坦克换嘲。", RewardCry: 100},
	{Idx: 7, Name: "星穹仲裁官 · 奥瑞安", Category: "秘境首领", Zone: "星界堡垒", Element: "雷 / 星辉", Weakness: "团队爆发 / 减伤覆盖", Drops: "传说饰品 · 大量星辉结晶", Lore: "星界堡垒的终极守门人，以审判之光考验每位踏足星穹的冒险者。", RewardCry: 120},
}

// RealmState persists PvP, Faction Reputation, Starlight Homestead, Leaderboard & Bestiary Codex progress.
type RealmState struct {
	ArenaRating        uint16    `json:"arenaRating,omitempty"`
	ArenaWins          uint16    `json:"arenaWins,omitempty"`
	ArenaLosses        uint16    `json:"arenaLosses,omitempty"`
	ArenaStreak        uint8     `json:"arenaStreak,omitempty"`
	BGWins             uint16    `json:"bgWins,omitempty"`
	DuelWins           uint16    `json:"duelWins,omitempty"`
	PvPRewardDate      string    `json:"pvpRewardDate,omitempty"`
	ArenaMatchesToday  uint8     `json:"arenaMatchesToday,omitempty"`
	BGMatchesToday     uint8     `json:"bgMatchesToday,omitempty"`
	DuelMatchesToday   uint8     `json:"duelMatchesToday,omitempty"`
	LastArenaUnix      int64     `json:"lastArenaUnix,omitempty"`
	HonorBoughtMask    uint8     `json:"honorBoughtMask,omitempty"`
	LastPvPSummary     string    `json:"lastPvpSummary,omitempty"`
	FactionRep         [4]uint16 `json:"factionRep,omitempty"`
	FactionClaimedMask uint16    `json:"factionClaimedMask,omitempty"`
	HomeLevel          uint8     `json:"homeLevel,omitempty"`
	HomeFurniture      [6]uint8  `json:"homeFurniture,omitempty"`
	HomeHarvestCount   uint16    `json:"homeHarvestCount,omitempty"`
	HomeHarvestDate    string    `json:"homeHarvestDate,omitempty"`
	HomeHarvestsToday  uint8     `json:"homeHarvestsToday,omitempty"`
	WeeklyRankClaimed  bool      `json:"weeklyRankClaimed,omitempty"`
	WeeklyRankCycle    string    `json:"weeklyRankCycle,omitempty"` // ISO week (WeeklyCycleKey) WeeklyRankClaimed belongs to
	CodexUnlockedMask  uint16    `json:"codexUnlockedMask,omitempty"`
	CodexClaimedMask   uint16    `json:"codexClaimedMask,omitempty"`
	CodexKills         [8]uint16 `json:"codexKills,omitempty"`
	// ArenaSeason is the PvP season (data.PvPSeasonID) ArenaRating and the Season* record belong to; 0 on saves from before seasons.
	ArenaSeason       uint16 `json:"arenaSeason,omitempty"`
	SeasonWins        uint16 `json:"seasonWins,omitempty"`
	SeasonLosses      uint16 `json:"seasonLosses,omitempty"`
	SeasonBestRating  uint16 `json:"seasonBestRating,omitempty"`
	PrevSeasonRating  uint16 `json:"prevSeasonRating,omitempty"`
	Arena2v2Wins      uint16 `json:"arena2v2Wins,omitempty"`
	Arena2v2Losses    uint16 `json:"arena2v2Losses,omitempty"`
	ArenaDodgePenalty uint16 `json:"arenaDodgePenalty,omitempty"` // rated matches lost by dodging a found match or leaving a running one
}

// EnsurePvPSeason moves the character into the PvP season containing now and reports whether it rolled over. A new season stores the final rating of the last one in PrevSeasonRating, resets ArenaRating to ArenaStartRating and clears the season record and streak; lifetime win counters stay. Seasons only move forward, so a clock reading an earlier season never resets anything. A save from before seasons adopts the current season without a reset.
func (p *Profile) EnsurePvPSeason(now time.Time) bool {
	p.EnsureRealmInitialized()
	id := data.PvPSeasonID(now)
	if p.Realm.ArenaSeason == 0 {
		p.Realm.ArenaSeason = id
		p.Realm.SeasonBestRating = max(p.Realm.SeasonBestRating, p.Realm.ArenaRating)
		return false
	}
	if id <= p.Realm.ArenaSeason {
		return false
	}
	p.Realm.PrevSeasonRating = p.Realm.ArenaRating
	p.Realm.ArenaSeason = id
	p.Realm.ArenaRating = ArenaStartRating
	p.Realm.SeasonBestRating = ArenaStartRating
	p.Realm.SeasonWins = 0
	p.Realm.SeasonLosses = 0
	p.Realm.ArenaStreak = 0
	return true
}

// EnsureRealmInitialized guarantees sensible starter values for new and migrated profiles.
func (p *Profile) EnsureRealmInitialized() {
	if p.Realm.ArenaRating == 0 {
		p.Realm.ArenaRating = ArenaStartRating
	}
	if p.Realm.HomeLevel == 0 {
		p.Realm.HomeLevel = 1
	}
	if p.Realm.CodexUnlockedMask == 0 {
		// Starter Windrise bestiary entries observed upon entering Dawnport.
		p.Realm.CodexUnlockedMask = (1 << 0) | (1 << 1) | (1 << 2)
		p.Realm.CodexKills[0] = 3
		p.Realm.CodexKills[1] = 1
	}
	if p.Realm.FactionRep[0] == 0 && p.Realm.FactionRep[1] == 0 && p.Realm.FactionRep[2] == 0 && p.Realm.FactionRep[3] == 0 {
		p.Realm.FactionRep[0] = 150 // Dawn Knights welcome standing
	}
}

// CombatPowerScore returns a deterministic unified combat rating used by PvP & Leaderboards.
func (p *Profile) CombatPowerScore() uint32 {
	bonus := p.StatBonuses()
	score := int(p.Level*65) + int(bonus.PowerBonus*4) + int(bonus.MaxHealth/6) + int(bonus.CritChance*500) + int(bonus.CooldownPct*400) + p.Clears*35
	if score < 120 {
		score = 120
	}
	return uint32(score)
}

// HomesteadProsperity computes total Homestead Prosperity from estate level & built facilities.
func (p *Profile) HomesteadProsperity() uint16 {
	p.EnsureRealmInitialized()
	total := uint16(p.Realm.HomeLevel) * 150
	for i, lv := range p.Realm.HomeFurniture {
		total += uint16(lv) * HomesteadFacilityCatalog[i].Prosperity
	}
	return total
}

// EnsureRealmWeeklyCycle clears the weekly leaderboard reward claim when the UTC ISO week advances, and reports whether it did. A save without a recorded week (from before the cycle was tracked) is assigned the current week and keeps its claim, so it frees up at the next rollover.
func (p *Profile) EnsureRealmWeeklyCycle(now time.Time) bool {
	wk := WeeklyCycleKey(now)
	if p.Realm.WeeklyRankCycle == "" {
		p.Realm.WeeklyRankCycle = wk
		return false
	}
	if p.Realm.WeeklyRankCycle == wk {
		return false
	}
	p.Realm.WeeklyRankCycle = wk
	if !p.Realm.WeeklyRankClaimed {
		return false
	}
	p.Realm.WeeklyRankClaimed = false
	return true
}

func (p *Profile) ensurePvPDailyCycle(now time.Time) {
	today := DailyCycleKey(now)
	if p.Realm.PvPRewardDate != today {
		p.Realm.PvPRewardDate = today
		p.Realm.ArenaMatchesToday = 0
		p.Realm.BGMatchesToday = 0
		p.Realm.DuelMatchesToday = 0
	}
}

// RecordPvPResult applies the outcome of a PvP fight the simulation actually played out (no dice): opponents is a display label for the summary and oppRating the opponents' average arena rating. Arena fights move the persisted Elo rating (EloDelta) and win/loss counters; battlegrounds and duels count wins; practice fights against AI bots only pay honor. Honor and gold are paid for at most the daily reward cap of each mode (MaxDailyArenaRewards, MaxDailyBGRewards, MaxDailyDuelRewards), so repeated fights cannot be farmed.
func (p *Profile) RecordPvPResult(kind PvPKind, won bool, oppRating uint16, opponents string) (ratingDelta, honorGain int, summary string) {
	return p.RecordPvPResultAt(p.Now(), kind, won, oppRating, opponents)
}

// RecordPvPResultAt is RecordPvPResult on the server clock now: the result first rolls the character into the PvP season containing now (EnsurePvPSeason), so a rated fight always moves the current season's rating. Rated 1v1 and 2v2 Arena fights share the personal season rating; oppRating is the opposing team's mean rating.
func (p *Profile) RecordPvPResultAt(now time.Time, kind PvPKind, won bool, oppRating uint16, opponents string) (ratingDelta, honorGain int, summary string) {
	p.EnsureRealmInitialized()
	p.EnsurePvPSeason(now)
	p.ensurePvPDailyCycle(now)
	outcome := "败北"
	if won {
		outcome = "胜利"
	}
	switch kind {
	case PvPArena, PvPArena2v2:
		ratingDelta = EloDelta(p.Realm.ArenaRating, oppRating, won)
		p.Realm.ArenaRating = uint16(max(ArenaMinRating, int(p.Realm.ArenaRating)+ratingDelta))
		p.Realm.SeasonBestRating = max(p.Realm.SeasonBestRating, p.Realm.ArenaRating)
		if won {
			p.Realm.ArenaWins++
			p.Realm.SeasonWins++
			if kind == PvPArena2v2 {
				p.Realm.Arena2v2Wins++
			}
			if p.Realm.ArenaStreak < 99 {
				p.Realm.ArenaStreak++
			}
		} else {
			p.Realm.ArenaLosses++
			p.Realm.SeasonLosses++
			if kind == PvPArena2v2 {
				p.Realm.Arena2v2Losses++
			}
			p.Realm.ArenaStreak = 0
		}
		if p.Realm.ArenaMatchesToday < MaxDailyArenaRewards {
			p.Realm.ArenaMatchesToday++
			honorGain = 20
			if won {
				honorGain = 60 + int(min(p.Realm.ArenaStreak, 10))*5
				p.creditGold(60)
			}
		}
		mode := "1v1 竞技场"
		if kind == PvPArena2v2 {
			mode = "2v2 竞技场"
		}
		summary = fmt.Sprintf("%s对阵【%s】%s，S%d 赛季积分 %+d（%d）", mode, opponents, outcome, p.Realm.ArenaSeason, ratingDelta, p.Realm.ArenaRating)
	case PvPBattleground:
		if won {
			p.Realm.BGWins++
		}
		if p.Realm.BGMatchesToday < MaxDailyBGRewards {
			p.Realm.BGMatchesToday++
			honorGain = 40
			if won {
				honorGain = 115 + min(45, int(p.Level)*5)
				p.creditGold(120)
				p.AddXP(80)
			}
		}
		summary = fmt.Sprintf("战场对阵【%s】%s", opponents, outcome)
	case PvPDuel:
		if won {
			p.Realm.DuelWins++
			if p.Realm.DuelMatchesToday < MaxDailyDuelRewards {
				p.Realm.DuelMatchesToday++
				honorGain = 30
			}
		}
		summary = fmt.Sprintf("切磋对决【%s】%s", opponents, outcome)
	case PvPPracticeArena, PvPPracticeBattleground:
		used, limit := &p.Realm.ArenaMatchesToday, MaxDailyArenaRewards
		if kind == PvPPracticeBattleground {
			used, limit = &p.Realm.BGMatchesToday, MaxDailyBGRewards
		}
		if won && *used < limit {
			*used++
			honorGain = 25
		}
		summary = fmt.Sprintf("AI 陪练赛对阵【%s】%s（陪练赛不计积分）", opponents, outcome)
	}
	honorCapped := false
	if honorGain > 0 {
		credited := p.creditCurrency(CurrencyHonor, honorGain)
		honorCapped = credited < honorGain
		honorGain = credited
	}
	if honorGain > 0 {
		summary += fmt.Sprintf("，荣誉 +%d", honorGain)
	} else if honorCapped {
		summary += fmt.Sprintf("（荣誉已达上限 %d）", CurrencyCap(CurrencyHonor))
	} else if won || kind.Rated() || kind == PvPBattleground {
		summary += "（今日赏金次数已用完）"
	}
	p.Realm.LastPvPSummary = summary
	return ratingDelta, honorGain, summary
}

// BuyHonorReward spends Economy.Honor to claim HonorShopCatalog[idx].
func (p *Profile) BuyHonorReward(idx int) (HonorShopDef, error) {
	p.EnsureRealmInitialized()
	if idx < 0 || idx >= len(HonorShopCatalog) {
		return HonorShopDef{}, fmt.Errorf("无效的荣誉军需商品")
	}
	item := HonorShopCatalog[idx]
	bit := uint8(1 << uint(idx))
	if p.Realm.HonorBoughtMask&bit != 0 {
		return HonorShopDef{}, fmt.Errorf("【%s】本周已兑换过", item.Name)
	}
	if p.Economy.Honor < item.HonorCost {
		return HonorShopDef{}, fmt.Errorf("荣誉点数不足（需 %d，当前 %d）", item.HonorCost, p.Economy.Honor)
	}
	p.Economy.Honor -= item.HonorCost
	p.Realm.HonorBoughtMask |= bit
	p.creditGold(item.Gold)
	p.creditCurrency(CurrencyCrystals, item.Crystals)
	if item.Shards > 0 {
		p.AddBagItemOrMail("aether-shard", item.Shards, "荣誉军需官", "军需奖励补发："+item.Name)
	}
	if item.ItemID != "" && item.ItemCnt > 0 {
		p.AddBagItemOrMail(item.ItemID, item.ItemCnt, "荣誉军需官", "军需奖励补发："+item.Name)
	}
	if idx == 0 {
		p.AddBagItemOrMail("health-potion", 5, "荣誉军需官", "军需补给补发")
	}
	if idx == 2 {
		p.AddBagItemOrMail("whetstone-star", 3, "荣誉军需官", "军需磨刀石补发")
	}
	return item, nil
}

// AddFactionRep adds reputation points to factionIdx (0..3), capped at 3000 (Exalted).
func (p *Profile) AddFactionRep(factionIdx int, delta int) uint16 {
	p.EnsureRealmInitialized()
	if factionIdx < 0 || factionIdx >= 4 || delta <= 0 {
		return 0
	}
	next := int(p.Realm.FactionRep[factionIdx]) + delta
	if next > 3000 {
		next = 3000
	}
	p.Realm.FactionRep[factionIdx] = uint16(next)
	return p.Realm.FactionRep[factionIdx]
}

// CompleteFactionCommission completes a commission / supply donation for factionIdx (+250 Rep).
func (p *Profile) CompleteFactionCommission(factionIdx int) (FactionDef, uint16, error) {
	p.EnsureRealmInitialized()
	if factionIdx < 0 || factionIdx >= len(FactionCatalog) {
		return FactionDef{}, 0, fmt.Errorf("无效阵营")
	}
	fac := FactionCatalog[factionIdx]
	if p.Realm.FactionRep[factionIdx] >= 3000 {
		return fac, 3000, fmt.Errorf("【%s】声望已达崇拜上限", fac.Name)
	}
	if p.Gold < 30 {
		return fac, p.Realm.FactionRep[factionIdx], fmt.Errorf("阵营物资委派需要 30 金币")
	}
	p.Gold -= 30
	rep := p.AddFactionRep(factionIdx, 250)
	p.AddXP(55)
	return fac, rep, nil
}

// ClaimFactionTierReward claims milestone tierIdx (0=友善, 1=尊敬, 2=崇拜) for factionIdx (0..3).
func (p *Profile) ClaimFactionTierReward(factionIdx, tierIdx int) (string, error) {
	p.EnsureRealmInitialized()
	if factionIdx < 0 || factionIdx >= len(FactionCatalog) || tierIdx < 0 || tierIdx >= 3 {
		return "", fmt.Errorf("无效阵营奖励")
	}
	fac := FactionCatalog[factionIdx]
	rew := fac.Rewards[tierIdx]
	bit := uint16(1 << uint(factionIdx*3+tierIdx))
	if p.Realm.FactionClaimedMask&bit != 0 {
		return "", fmt.Errorf("【%s · %s】奖励已领取", fac.Name, rew.TierLabel)
	}
	if p.Realm.FactionRep[factionIdx] < rew.ReqRep {
		return "", fmt.Errorf("声望未达 %s（需 %d，当前 %d）", rew.TierLabel, rew.ReqRep, p.Realm.FactionRep[factionIdx])
	}
	p.Realm.FactionClaimedMask |= bit
	p.creditGold(rew.Gold)
	p.creditCurrency(CurrencyCrystals, rew.Crystals)
	if rew.Shards > 0 {
		p.AddBagItemOrMail("aether-shard", rew.Shards, fac.Name, "阵营声望奖励补发")
	}
	if rew.ItemID != "" && rew.ItemCnt > 0 {
		p.AddBagItemOrMail(rew.ItemID, rew.ItemCnt, fac.Name, "阵营声望奖励补发")
	}
	return fmt.Sprintf("已领取【%s · %s】奖励：%s", fac.Name, rew.TierLabel, rew.Desc), nil
}

// BuildOrUpgradeFacility constructs or upgrades HomesteadFacilityCatalog[idx] up to Lv.3.
func (p *Profile) BuildOrUpgradeFacility(idx int) (HomesteadFacilityDef, uint8, error) {
	p.EnsureRealmInitialized()
	if idx < 0 || idx >= len(HomesteadFacilityCatalog) {
		return HomesteadFacilityDef{}, 0, fmt.Errorf("无效庄园设施")
	}
	fac := HomesteadFacilityCatalog[idx]
	cur := p.Realm.HomeFurniture[idx]
	if cur >= 3 {
		return fac, cur, fmt.Errorf("【%s】已满级 Lv.3", fac.Name)
	}
	cost := fac.BaseGold * int(cur+1)
	if p.Gold < cost {
		return fac, cur, fmt.Errorf("金币不足（建造/升级需 %d G）", cost)
	}
	p.Gold -= cost
	p.Realm.HomeFurniture[idx] = cur + 1
	return fac, cur + 1, nil
}

// UpgradeHomesteadLevel upgrades the Starlight Homestead estate tier (Lv.1..Lv.5).
func (p *Profile) UpgradeHomesteadLevel() (uint8, error) {
	p.EnsureRealmInitialized()
	if p.Realm.HomeLevel >= 5 {
		return p.Realm.HomeLevel, fmt.Errorf("星穹庄园已达最高等级 Lv.5")
	}
	reqProsp := uint16(p.Realm.HomeLevel) * 350
	if cur := p.HomesteadProsperity(); cur < reqProsp {
		return p.Realm.HomeLevel, fmt.Errorf("庄园繁荣度不足（升级需 %d，当前 %d）", reqProsp, cur)
	}
	cost := int(p.Realm.HomeLevel) * 120
	if p.Gold < cost {
		return p.Realm.HomeLevel, fmt.Errorf("金币不足（升级庄园需 %d G）", cost)
	}
	p.Gold -= cost
	p.Realm.HomeLevel++
	return p.Realm.HomeLevel, nil
}

// HarvestHomestead collects passive resources scaled by Homestead level and built facilities.
func (p *Profile) HarvestHomestead() (gold int, shards int, essence int) {
	p.EnsureRealmInitialized()
	today := DailyCycleKey(p.Now())
	if p.Realm.HomeHarvestDate != today {
		p.Realm.HomeHarvestDate = today
		p.Realm.HomeHarvestsToday = 0
	}
	if p.Realm.HomeHarvestsToday >= MaxDailyHomesteadHarvests {
		return 0, 0, 0
	}
	p.Realm.HomeHarvestsToday++
	gold = 80 + int(p.Realm.HomeLevel)*40 + int(p.Realm.HomeFurniture[0])*60 + int(p.Realm.HomeFurniture[5])*80
	shards = 2 + int(p.Realm.HomeFurniture[2])*2
	essence = int(p.Realm.HomeFurniture[1])
	herbs := int(p.Realm.HomeFurniture[4]) * 2
	p.creditGold(gold)
	if shards > 0 {
		p.AddBagItemOrMail("aether-shard", shards, "星穹庄园", "庄园收获补发：以太碎片")
	}
	if essence > 0 {
		p.AddBagItemOrMail("starlight-essence", essence, "星穹庄园", "庄园收获补发：星光精华")
	}
	if herbs > 0 {
		p.AddBagItemOrMail("sunleaf-herb", herbs, "星穹庄园", "庄园收获补发：阳叶草")
	}
	p.Realm.HomeHarvestCount++
	return gold, shards, essence
}

// ClaimWeeklyLeaderboardReward claims the weekly Leaderboard Crystals & Gold bonus based on best rank.
func (p *Profile) ClaimWeeklyLeaderboardReward(bestRank uint8) (crystals int, gold int, err error) {
	p.EnsureRealmInitialized()
	p.EnsureRealmWeeklyCycle(p.Now())
	if p.Realm.WeeklyRankClaimed {
		return 0, 0, fmt.Errorf("本周全服排行榜结算奖励已领取")
	}
	p.Realm.WeeklyRankClaimed = true
	switch {
	case bestRank <= 1:
		crystals, gold = 360, 600
	case bestRank <= 3:
		crystals, gold = 240, 400
	default:
		crystals, gold = 160, 260
	}
	p.creditCurrency(CurrencyCrystals, crystals)
	p.creditGold(gold)
	return crystals, gold, nil
}

// RecordCodexKill unlocks Codex entry idx and increments its authoritative kill counter.
func (p *Profile) RecordCodexKill(idx int) {
	p.EnsureRealmInitialized()
	if idx < 0 || idx >= len(CodexCatalog) {
		return
	}
	p.Realm.CodexUnlockedMask |= uint16(1 << uint(idx))
	if p.Realm.CodexKills[idx] < 65000 {
		p.Realm.CodexKills[idx]++
	}
}

// StudyCodexEntry claims the one-time Crystal research reward for an unlocked Bestiary entry.
func (p *Profile) StudyCodexEntry(idx int) (CodexEntryDef, error) {
	p.EnsureRealmInitialized()
	if idx < 0 || idx >= len(CodexCatalog) {
		return CodexEntryDef{}, fmt.Errorf("无效图鉴条目")
	}
	entry := CodexCatalog[idx]
	bit := uint16(1 << uint(idx))
	if p.Realm.CodexUnlockedMask&bit == 0 {
		// Allow field observation unlock when studying directly from the Codex encyclopedia.
		p.Realm.CodexUnlockedMask |= bit
	}
	if p.Realm.CodexClaimedMask&bit != 0 {
		return entry, fmt.Errorf("【%s】图鉴研习奖励已领取", entry.Name)
	}
	p.Realm.CodexClaimedMask |= bit
	p.creditCurrency(CurrencyCrystals, entry.RewardCry)
	return entry, nil
}
