package progression

import (
	"fmt"
	"math/bits"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// AchievementCategory groups achievements into clean filter tabs.
const (
	AchCatGrowth     = "成长"
	AchCatCombat     = "战斗"
	AchCatExplore    = "探索"
	AchCatProfession = "专业"
	AchCatCompanion  = "伙伴"
	AchCatCollection = "收藏"
	AchCatDungeon    = "副本"
	AchCatPvP        = "竞技"
	AchCatSocial     = "社交"
)

// AchievementCount is the size of the achievement catalog. Indices below protocol.MaxAchievements travel in the fixed AchievementSystemView; the rest travel in the ExtTagAchievements profile field. Claim commands address every index directly (protocol.AchActClaimBase+idx), so the catalog must stay below protocol.AchActClaimAll.
const AchievementCount = 50

// AchievementDef defines one server-authoritative achievement and its claimable reward.
type AchievementDef struct {
	Idx           uint8 // 0..AchievementCount-1
	ID            string
	Category      string
	Title         string
	Desc          string
	Target        uint32
	Points        uint16
	RewardGold    int
	RewardShards  int
	UnlockTitleID uint8 // 0 = none, 1..len(TitleCatalog) = TitleDef.ID
	RewardMount   uint8 // 0 = none, else MountDef.ID granted when the reward is claimed
	RewardPet     uint8 // 0 = none, else BattlePetDef.ID granted when the reward is claimed
	RewardOutfit  uint8 // 0 = none, else wardrobe outfit index+1 granted when the reward is claimed
	// RewardOutfitName is the wardrobe display name of RewardOutfit (the client test pins it to the wardrobe catalog).
	RewardOutfitName string
}

// GrantsCosmetic reports whether the achievement rewards a title, mount, pet or outfit on top of gold and shards.
func (d AchievementDef) GrantsCosmetic() bool {
	return d.UnlockTitleID > 0 || d.RewardMount > 0 || d.RewardPet > 0 || d.RewardOutfit > 0
}

// AchievementCatalog lists every server-authoritative achievement in index order. Indices 0..23 keep their original order and meaning so saved masks stay valid; new achievements are only ever appended.
var AchievementCatalog = [AchievementCount]AchievementDef{
	{Idx: 0, ID: "lv2", Category: AchCatGrowth, Title: "初出茅庐", Desc: "角色等级达到 2 级", Target: 2, Points: 10, RewardGold: 60, RewardShards: 2},
	{Idx: 1, ID: "kills", Category: AchCatCombat, Title: "荒野猎手", Desc: "累计击败 5 名敌人", Target: 5, Points: 15, RewardGold: 100, RewardShards: 3, UnlockTitleID: 2},
	{Idx: 2, ID: "boss", Category: AchCatCombat, Title: "深渊终结者", Desc: "击败任意一位副本首领", Target: 1, Points: 25, RewardGold: 180, RewardShards: 5, UnlockTitleID: 3},
	{Idx: 3, ID: "glide", Category: AchCatExplore, Title: "风之旅者", Desc: "使用滑翔翼累计滑翔 15 秒", Target: 15, Points: 10, RewardGold: 80, RewardShards: 2},
	{Idx: 4, ID: "wp", Category: AchCatExplore, Title: "群岛巡礼", Desc: "激活 3 座传送锚点", Target: 3, Points: 15, RewardGold: 120, RewardShards: 3},
	{Idx: 5, ID: "pulls", Category: AchCatCollection, Title: "祈愿者", Desc: "完成 10 次星辉祈愿", Target: 10, Points: 10, RewardGold: 100, RewardShards: 3, UnlockTitleID: 7},
	{Idx: 6, ID: "gear", Category: AchCatGrowth, Title: "整装待发", Desc: "同时穿戴 3 件及以上装备", Target: 3, Points: 10, RewardGold: 80, RewardShards: 2, UnlockTitleID: 1},
	{Idx: 7, ID: "guild", Category: AchCatCollection, Title: "同伴的力量", Desc: "完成公会捐献或领取邮件附件", Target: 1, Points: 10, RewardGold: 80, RewardShards: 2},
	{Idx: 8, ID: "gold", Category: AchCatCollection, Title: "行商巨贾", Desc: "累计持有或获得 500 金币", Target: 500, Points: 15, RewardGold: 100, RewardShards: 3},

	{Idx: 9, ID: "lv5", Category: AchCatGrowth, Title: "巅峰进阶", Desc: "角色等级达到 5 级", Target: 5, Points: 20, RewardGold: 160, RewardShards: 4},
	{Idx: 10, ID: "enhance3", Category: AchCatGrowth, Title: "神兵锻造", Desc: "任意装备槽强化达到 +3", Target: 3, Points: 15, RewardGold: 120, RewardShards: 3},
	{Idx: 11, ID: "kills20", Category: AchCatCombat, Title: "百战老兵", Desc: "累计击败 20 名敌人", Target: 20, Points: 20, RewardGold: 160, RewardShards: 4},
	{Idx: 12, ID: "react10", Category: AchCatCombat, Title: "元素大师", Desc: "累计触发 10 次元素反应", Target: 10, Points: 20, RewardGold: 150, RewardShards: 4, UnlockTitleID: 4},
	{Idx: 13, ID: "worldboss", Category: AchCatCombat, Title: "世界猎龙者", Desc: "击败 1 名大世界精英或世界首领", Target: 1, Points: 30, RewardGold: 240, RewardShards: 6},
	{Idx: 14, ID: "chest4", Category: AchCatExplore, Title: "秘境寻宝家", Desc: "开启 4 个大世界宝箱", Target: 4, Points: 15, RewardGold: 140, RewardShards: 4, UnlockTitleID: 8},
	{Idx: 15, ID: "skyseeds4", Category: AchCatExplore, Title: "灵种眷顾", Desc: "收集 4 枚散失的灵种", Target: 4, Points: 20, RewardGold: 180, RewardShards: 5},
	{Idx: 16, ID: "biomes4", Category: AchCatExplore, Title: "大陆踏勘者", Desc: "踏足全部 4 座大陆生态区", Target: 4, Points: 25, RewardGold: 220, RewardShards: 6, UnlockTitleID: 5},
	{Idx: 17, ID: "gather5", Category: AchCatProfession, Title: "巧手采撷", Desc: "累计采集 5 次野外资源点", Target: 5, Points: 15, RewardGold: 100, RewardShards: 2},
	{Idx: 18, ID: "craft5", Category: AchCatProfession, Title: "星辉工匠", Desc: "累计制造 5 件专业成品", Target: 5, Points: 20, RewardGold: 150, RewardShards: 4, UnlockTitleID: 6},
	{Idx: 19, ID: "prof5", Category: AchCatProfession, Title: "专业精通", Desc: "任意专业技能等级达到 Lv.5", Target: 5, Points: 20, RewardGold: 160, RewardShards: 4},
	{Idx: 20, ID: "petduel3", Category: AchCatCompanion, Title: "萌宠决斗士", Desc: "在宠物对战中累计获胜 3 场", Target: 3, Points: 20, RewardGold: 150, RewardShards: 4},
	{Idx: 21, ID: "petmaster", Category: AchCatCompanion, Title: "御兽统领", Desc: "累计收集战斗宠物与猎人战兽达 4 只", Target: 4, Points: 20, RewardGold: 160, RewardShards: 4, UnlockTitleID: 9},
	{Idx: 22, ID: "mounts2", Category: AchCatCollection, Title: "铁蹄行者", Desc: "解锁 2 匹及以上奇幻坐骑", Target: 2, Points: 15, RewardGold: 120, RewardShards: 3},
	{Idx: 23, ID: "legend", Category: AchCatGrowth, Title: "以太传奇", Desc: "累计获得 150 点成就总分", Target: 150, Points: 50, RewardGold: 500, RewardShards: 12, UnlockTitleID: 10},

	{Idx: 24, ID: "dungeon-first", Category: AchCatDungeon, Title: "初探秘境", Desc: "通关任意副本 1 次", Target: 1, Points: 10, RewardGold: 80, RewardShards: 2},
	{Idx: 25, ID: "dungeon-10", Category: AchCatDungeon, Title: "秘境常客", Desc: "累计通关副本 10 次", Target: 10, Points: 20, RewardGold: 180, RewardShards: 4},
	{Idx: 26, ID: "dungeon-wings3", Category: AchCatDungeon, Title: "三翼巡礼", Desc: "通关 3 座不同的副本", Target: 3, Points: 25, RewardGold: 220, RewardShards: 5, UnlockTitleID: 11},
	{Idx: 27, ID: "dungeon-mythic", Category: AchCatDungeon, Title: "史诗挑战者", Desc: "以史诗或更高难度通关副本 1 次", Target: 1, Points: 25, RewardGold: 240, RewardShards: 6},
	{Idx: 28, ID: "dungeon-random3", Category: AchCatDungeon, Title: "随机应变", Desc: "完成 3 次随机副本", Target: 3, Points: 15, RewardGold: 140, RewardShards: 3},
	{Idx: 29, ID: "keystone2", Category: AchCatDungeon, Title: "钥石先锋", Desc: "限时完成 2 层及以上的秘境钥石", Target: 2, Points: 25, RewardGold: 260, RewardShards: 6},
	{Idx: 30, ID: "raid-clear", Category: AchCatDungeon, Title: "团队之光", Desc: "通关团队副本 1 次", Target: 1, Points: 30, RewardGold: 300, RewardShards: 8, RewardMount: 2},
	{Idx: 31, ID: "boss25", Category: AchCatDungeon, Title: "首领克星", Desc: "累计击败 25 名副本首领", Target: 25, Points: 30, RewardGold: 280, RewardShards: 7},

	{Idx: 32, ID: "arena-first", Category: AchCatPvP, Title: "竞技首胜", Desc: "赢得 1 场竞技场对决", Target: 1, Points: 10, RewardGold: 80, RewardShards: 2},
	{Idx: 33, ID: "arena-10", Category: AchCatPvP, Title: "竞技老手", Desc: "累计赢得 10 场竞技场对决", Target: 10, Points: 25, RewardGold: 220, RewardShards: 5, UnlockTitleID: 12},
	{Idx: 34, ID: "arena-1500", Category: AchCatPvP, Title: "积分攀登者", Desc: "竞技场赛季积分达到 1500", Target: 1500, Points: 30, RewardGold: 260, RewardShards: 6, UnlockTitleID: 13},
	{Idx: 35, ID: "bg-3", Category: AchCatPvP, Title: "战场勇士", Desc: "赢得 3 场战场", Target: 3, Points: 20, RewardGold: 180, RewardShards: 4},
	{Idx: 36, ID: "duel-5", Category: AchCatPvP, Title: "决斗大师", Desc: "赢得 5 场玩家决斗", Target: 5, Points: 15, RewardGold: 140, RewardShards: 3, RewardOutfit: 8, RewardOutfitName: "暗影夜行"},

	{Idx: 37, ID: "friend-1", Category: AchCatSocial, Title: "萍水相逢", Desc: "结识 1 位好友", Target: 1, Points: 10, RewardGold: 60, RewardShards: 2},
	{Idx: 38, ID: "friend-5", Category: AchCatSocial, Title: "知交满天下", Desc: "结识 5 位好友", Target: 5, Points: 20, RewardGold: 160, RewardShards: 4, UnlockTitleID: 14},
	{Idx: 39, ID: "guild-join", Category: AchCatSocial, Title: "公会之盟", Desc: "加入或创建一个公会", Target: 1, Points: 10, RewardGold: 80, RewardShards: 2},
	{Idx: 40, ID: "guild-donate5", Category: AchCatSocial, Title: "慷慨之心", Desc: "向公会捐献 5 次", Target: 5, Points: 20, RewardGold: 160, RewardShards: 4, RewardOutfit: 11, RewardOutfitName: "蔷薇秘法"},
	{Idx: 41, ID: "mail-5", Category: AchCatSocial, Title: "鸿雁传书", Desc: "领取 5 封邮件附件", Target: 5, Points: 10, RewardGold: 80, RewardShards: 2},

	{Idx: 42, ID: "wp-all", Category: AchCatExplore, Title: "锚点全开", Desc: "激活全部 8 座传送锚点", Target: 8, Points: 25, RewardGold: 220, RewardShards: 6, RewardMount: 3},
	{Idx: 43, ID: "chest-all", Category: AchCatExplore, Title: "宝藏猎人", Desc: "开启全部 16 个大世界宝箱", Target: 16, Points: 30, RewardGold: 260, RewardShards: 7, UnlockTitleID: 15},
	{Idx: 44, ID: "skyseed-all", Category: AchCatExplore, Title: "灵种守护者", Desc: "收集全部 12 枚灵种", Target: 12, Points: 30, RewardGold: 260, RewardShards: 7, RewardPet: 5},
	{Idx: 45, ID: "kills100", Category: AchCatCombat, Title: "千锤百炼", Desc: "累计击败 100 名敌人", Target: 100, Points: 25, RewardGold: 220, RewardShards: 5},
	{Idx: 46, ID: "crits200", Category: AchCatCombat, Title: "致命一击", Desc: "累计打出 200 次暴击", Target: 200, Points: 20, RewardGold: 180, RewardShards: 4},
	{Idx: 47, ID: "gather50", Category: AchCatProfession, Title: "采集达人", Desc: "累计采集 50 次野外资源点", Target: 50, Points: 20, RewardGold: 180, RewardShards: 4},
	{Idx: 48, ID: "craft25", Category: AchCatProfession, Title: "匠心独运", Desc: "累计制造 25 件专业成品", Target: 25, Points: 25, RewardGold: 220, RewardShards: 5, UnlockTitleID: 16},
	{Idx: 49, ID: "harvest10", Category: AchCatProfession, Title: "家园丰收", Desc: "在家园累计收获 10 次", Target: 10, Points: 15, RewardGold: 140, RewardShards: 3},
}

// TitleDef describes one equippable prestige Title unlocked via achievements.
type TitleDef struct {
	ID          uint8 // 1..10
	Name        string
	SourceAchID string
	SourceLabel string
	ColorRGB    uint32
	BonusHP     float64
	BonusPower  float64
	BonusSpeed  float64
	BonusCrit   float64
	BonusCDR    float64
	BonusReact  float64
	BonusText   string
}

// TitleCatalog lists all 16 equippable prestige Titles (IDs 1..16); AchievementState.UnlockedTitleMask holds one bit per title, so the catalog cannot grow past 16.
var TitleCatalog = [16]TitleDef{
	{ID: 1, Name: "风起旅者", SourceAchID: "gear", SourceLabel: "成就【整装待发】", ColorRGB: 0x38bdf8, BonusHP: 15, BonusText: "+15 生命"},
	{ID: 2, Name: "荒野猎手", SourceAchID: "kills", SourceLabel: "成就【荒野猎手】", ColorRGB: 0x22c55e, BonusPower: 5, BonusText: "+5 攻击"},
	{ID: 3, Name: "深渊终结者", SourceAchID: "boss", SourceLabel: "成就【深渊终结者】", ColorRGB: 0xa855f7, BonusHP: 30, BonusPower: 7, BonusText: "+30 生命 · +7 攻击"},
	{ID: 4, Name: "元素织梦者", SourceAchID: "react10", SourceLabel: "成就【元素大师】", ColorRGB: 0x6366f1, BonusReact: 0.08, BonusText: "+8% 元素反应"},
	{ID: 5, Name: "大陆开拓者", SourceAchID: "biomes4", SourceLabel: "成就【大陆踏勘者】", ColorRGB: 0x0ea5e9, BonusHP: 20, BonusSpeed: 0.22, BonusText: "+20 生命 · +0.22 移速"},
	{ID: 6, Name: "宗师匠人", SourceAchID: "craft5", SourceLabel: "成就【星辉工匠】", ColorRGB: 0xd97706, BonusPower: 6, BonusCrit: 0.02, BonusText: "+6 攻击 · +2% 暴击"},
	{ID: 7, Name: "星辉祈愿者", SourceAchID: "pulls", SourceLabel: "成就【祈愿者】", ColorRGB: 0xeab308, BonusCrit: 0.03, BonusText: "+3% 暴击"},
	{ID: 8, Name: "秘境探宝王", SourceAchID: "chest4", SourceLabel: "成就【秘境寻宝家】", ColorRGB: 0xf59e0b, BonusPower: 5, BonusSpeed: 0.18, BonusText: "+5 攻击 · +0.18 移速"},
	{ID: 9, Name: "驯兽大师", SourceAchID: "petmaster", SourceLabel: "成就【御兽统领】", ColorRGB: 0x10b981, BonusHP: 25, BonusCDR: 0.04, BonusText: "+25 生命 · -4% 冷却"},
	{ID: 10, Name: "以太传奇", SourceAchID: "legend", SourceLabel: "成就【以太传奇】", ColorRGB: 0xf43f5e, BonusHP: 50, BonusPower: 10, BonusCrit: 0.03, BonusSpeed: 0.20, BonusText: "+50 生命 · +10 攻击 · +3% 暴击 · +0.20 移速"},
	{ID: 11, Name: "秘境行者", SourceAchID: "dungeon-wings3", SourceLabel: "成就【三翼巡礼】", ColorRGB: 0x7c3aed, BonusHP: 25, BonusPower: 4, BonusText: "+25 生命 · +4 攻击"},
	{ID: 12, Name: "竞技老手", SourceAchID: "arena-10", SourceLabel: "成就【竞技老手】", ColorRGB: 0xdc2626, BonusPower: 6, BonusText: "+6 攻击"},
	{ID: 13, Name: "荣耀角斗士", SourceAchID: "arena-1500", SourceLabel: "成就【积分攀登者】", ColorRGB: 0xb91c1c, BonusPower: 7, BonusCrit: 0.02, BonusText: "+7 攻击 · +2% 暴击"},
	{ID: 14, Name: "挚友之星", SourceAchID: "friend-5", SourceLabel: "成就【知交满天下】", ColorRGB: 0xec4899, BonusHP: 30, BonusText: "+30 生命"},
	{ID: 15, Name: "宝藏猎人", SourceAchID: "chest-all", SourceLabel: "成就【宝藏猎人】", ColorRGB: 0xca8a04, BonusSpeed: 0.25, BonusText: "+0.25 移速"},
	{ID: 16, Name: "匠心大师", SourceAchID: "craft25", SourceLabel: "成就【匠心独运】", ColorRGB: 0xea580c, BonusCDR: 0.05, BonusText: "-5% 冷却"},
}

// TitleByID returns the TitleDef for id (1..len(TitleCatalog)), or false when 0 or out of range.
func TitleByID(id uint8) (TitleDef, bool) {
	if id < 1 || int(id) > len(TitleCatalog) {
		return TitleDef{}, false
	}
	return TitleCatalog[id-1], true
}

// AchievementRank returns the player's current achievement rank tier name and next-tier threshold.
func AchievementRank(points int) (rank string, nextThreshold int) {
	switch {
	case points >= 280:
		return "以太宗师", 280
	case points >= 180:
		return "星穹传奇", 280
	case points >= 100:
		return "大陆开拓者", 180
	case points >= 40:
		return "星辉冒险家", 100
	default:
		return "见习旅者", 40
	}
}

// CareerStats persists lifetime character statistics across sessions.
type CareerStats struct {
	TotalKills       uint32 `json:"totalKills,omitempty"`
	BossKills        uint32 `json:"bossKills,omitempty"`
	WorldBossKills   uint32 `json:"worldBossKills,omitempty"`
	TotalDamageDealt uint64 `json:"totalDamageDealt,omitempty"`
	TotalHealingDone uint64 `json:"totalHealingDone,omitempty"`
	TotalDamageTaken uint64 `json:"totalDamageTaken,omitempty"`
	TotalCrits       uint32 `json:"totalCrits,omitempty"`
	TotalReactions   uint32 `json:"totalReactions,omitempty"`
	DistanceMeters   uint32 `json:"distanceMeters,omitempty"`
	GlideSeconds     uint32 `json:"glideSeconds,omitempty"`
	PlayTimeSec      uint32 `json:"playTimeSec,omitempty"`
	TotalWishes      uint32 `json:"totalWishes,omitempty"`
	TotalGoldEarned  uint64 `json:"totalGoldEarned,omitempty"`
	GuildDonates     uint32 `json:"guildDonates,omitempty"`
	MailsClaimed     uint32 `json:"mailsClaimed,omitempty"`
}

// AchievementState persists completed/claimed achievements, unlocked/equipped titles,
// visited continent biomes, exploration milestone claims, and career stats.
type AchievementState struct {
	Initialized        bool        `json:"initialized"`
	CompletedMask      uint64      `json:"completedMask,omitempty"` // bit i: AchievementCatalog[i] completed (saves written with the old uint32 mask decode unchanged)
	ClaimedMask        uint64      `json:"claimedMask,omitempty"`
	UnlockedTitleMask  uint16      `json:"unlockedTitleMask,omitempty"`
	ActiveTitle        uint8       `json:"activeTitle,omitempty"`
	VisitedBiomeMask   uint8       `json:"visitedBiomeMask,omitempty"`
	ExploreClaimedMask uint8       `json:"exploreClaimedMask,omitempty"`
	Stats              CareerStats `json:"stats,omitempty"`
}

// BiomeExplorationBreakdown summarizes real exploration collectibles within one continent biome.
type BiomeExplorationBreakdown struct {
	BiomeID       world.BiomeID
	Visited       bool
	WaypointsDone int
	WaypointsTot  int
	ChestsDone    int
	ChestsTot     int
	SkyseedsDone  int
	SkyseedsTot   int
	GatherDone    int
	GatherTot     int
	Percent       uint8
}

// BiomeExploration returns the live exploration breakdown for biomeIdx (0..3).
func (p *Profile) BiomeExploration(biomeIdx int) BiomeExplorationBreakdown {
	if biomeIdx < 0 || biomeIdx >= len(world.Biomes) {
		return BiomeExplorationBreakdown{}
	}
	p.EnsureAchievementsInitialized()
	bid := world.BiomeID(biomeIdx)
	out := BiomeExplorationBreakdown{
		BiomeID: bid,
		Visited: p.Achievements.VisitedBiomeMask&(1<<uint(biomeIdx)) != 0,
	}
	for _, wp := range world.Waypoints {
		if wp.Region == bid {
			out.WaypointsTot++
			if p.UnlockedWaypoints[wp.ID] {
				out.WaypointsDone++
			}
		}
	}
	for _, ch := range world.Chests {
		if world.BiomeAt(ch.X, ch.Z).ID == bid {
			out.ChestsTot++
			if p.OpenedChests[ch.ID] {
				out.ChestsDone++
			}
		}
	}
	for _, oc := range world.Skyseeds {
		if world.BiomeAt(oc.X, oc.Z).ID == bid {
			out.SkyseedsTot++
			if p.CollectedSkyseeds[oc.ID] {
				out.SkyseedsDone++
			}
		}
	}
	for i, gn := range world.GatherNodes {
		if world.BiomeAt(gn.X, gn.Z).ID == bid {
			out.GatherTot++
			if p.Professions.GatheredMask&(1<<uint(i)) != 0 {
				out.GatherDone++
			}
		}
	}

	// Weighted sum across active categories in this biome so every biome reaches 100%.
	var num, den float64
	den += 15.0
	if out.Visited {
		num += 15.0
	}
	if out.WaypointsTot > 0 {
		den += 30.0
		num += 30.0 * float64(out.WaypointsDone) / float64(out.WaypointsTot)
	}
	if out.ChestsTot > 0 {
		den += 30.0
		num += 30.0 * float64(out.ChestsDone) / float64(out.ChestsTot)
	}
	if out.SkyseedsTot > 0 {
		den += 15.0
		num += 15.0 * float64(out.SkyseedsDone) / float64(out.SkyseedsTot)
	}
	if out.GatherTot > 0 {
		den += 10.0
		num += 10.0 * float64(out.GatherDone) / float64(out.GatherTot)
	}
	if den > 0 {
		pct := int(num*100.0/den + 0.5)
		if pct > 100 {
			pct = 100
		}
		if pct < 0 {
			pct = 0
		}
		out.Percent = uint8(pct)
	}
	return out
}

// BiomeExplorationSummary computes live exploration breakdown directly from replicated profile masks.
// Useful for client UI rendering without duplicating exploration formulas.
func BiomeExplorationSummary(biomeIdx int, visitedMask uint8, wpMask, chestMask, skyseedMask, gatherMask uint16) BiomeExplorationBreakdown {
	if biomeIdx < 0 || biomeIdx >= len(world.Biomes) {
		return BiomeExplorationBreakdown{}
	}
	bid := world.BiomeID(biomeIdx)
	out := BiomeExplorationBreakdown{
		BiomeID: bid,
		Visited: visitedMask&(1<<uint(biomeIdx)) != 0,
	}
	for i, wp := range world.Waypoints {
		if wp.Region == bid {
			out.WaypointsTot++
			if wpMask&(1<<uint(i)) != 0 {
				out.WaypointsDone++
			}
		}
	}
	for i, ch := range world.Chests {
		if world.BiomeAt(ch.X, ch.Z).ID == bid {
			out.ChestsTot++
			if chestMask&(1<<uint(i)) != 0 {
				out.ChestsDone++
			}
		}
	}
	for i, oc := range world.Skyseeds {
		if world.BiomeAt(oc.X, oc.Z).ID == bid {
			out.SkyseedsTot++
			if skyseedMask&(1<<uint(i)) != 0 {
				out.SkyseedsDone++
			}
		}
	}
	for i, gn := range world.GatherNodes {
		if world.BiomeAt(gn.X, gn.Z).ID == bid {
			out.GatherTot++
			if gatherMask&(1<<uint(i)) != 0 {
				out.GatherDone++
			}
		}
	}
	var num, den float64
	den += 15.0
	if out.Visited {
		num += 15.0
	}
	if out.WaypointsTot > 0 {
		den += 30.0
		num += 30.0 * float64(out.WaypointsDone) / float64(out.WaypointsTot)
	}
	if out.ChestsTot > 0 {
		den += 30.0
		num += 30.0 * float64(out.ChestsDone) / float64(out.ChestsTot)
	}
	if out.SkyseedsTot > 0 {
		den += 15.0
		num += 15.0 * float64(out.SkyseedsDone) / float64(out.SkyseedsTot)
	}
	if out.GatherTot > 0 {
		den += 10.0
		num += 10.0 * float64(out.GatherDone) / float64(out.GatherTot)
	}
	if den > 0 {
		pct := int(num*100.0/den + 0.5)
		if pct > 100 {
			pct = 100
		}
		out.Percent = uint8(pct)
	}
	return out
}

// EnsureAchievementsInitialized initializes default discovery state for new or legacy profiles.
func (p *Profile) EnsureAchievementsInitialized() {
	if p.Achievements.Initialized {
		if p.Achievements.VisitedBiomeMask == 0 {
			p.Achievements.VisitedBiomeMask = 1 << uint(world.BiomeWindrise)
		}
		return
	}
	p.Achievements.Initialized = true
	p.Achievements.VisitedBiomeMask = 1 << uint(world.BiomeWindrise)
	if p.Achievements.Stats.TotalGoldEarned < uint64(max(0, p.Gold)) {
		p.Achievements.Stats.TotalGoldEarned = uint64(max(0, p.Gold))
	}
	if p.Clears > 0 && p.Achievements.Stats.BossKills < uint32(p.Clears) {
		p.Achievements.Stats.BossKills = uint32(p.Clears)
	}
}

// MarkBiomeVisited records discovery of a continent biome (0..3), returning true on first discovery.
func (p *Profile) MarkBiomeVisited(bid world.BiomeID) bool {
	p.EnsureAchievementsInitialized()
	if int(bid) >= len(world.Biomes) {
		return false
	}
	bit := uint8(1 << uint(bid))
	if p.Achievements.VisitedBiomeMask&bit != 0 {
		return false
	}
	p.Achievements.VisitedBiomeMask |= bit
	return true
}

// AchievementPoints returns the total Achievement Points earned across all completed achievements.
func (p *Profile) AchievementPoints() uint16 {
	var total uint16
	for _, def := range AchievementCatalog {
		if p.Achievements.CompletedMask&(1<<def.Idx) != 0 {
			total += def.Points
		}
	}
	return total
}

func (p *Profile) achievementProgressValue(idx uint8) uint32 {
	p.EnsureAchievementsInitialized()
	p.EnsureProfessionsInitialized()
	p.EnsurePetsInitialized()
	return p.achievementProgressValueReady(idx, -1)
}

func (p *Profile) achievementProgressValueReady(idx uint8, precomputedPoints int) uint32 {
	st := &p.Achievements.Stats
	switch idx {
	case 0: // lv2
		return uint32(max(1, p.Level))
	case 1: // kills 5
		return st.TotalKills
	case 2: // boss kill 1
		return max(st.BossKills, uint32(max(0, p.Clears)))
	case 3: // glide 15s
		return st.GlideSeconds
	case 4: // 3 waypoints
		if len(p.UnlockedWaypoints) == 0 {
			return 0
		}
		return uint32(bits.OnesCount16(p.WaypointMask()))
	case 5: // 10 wishes
		return st.TotalWishes
	case 6: // 3 equipped items
		eq := 0
		if p.Equip != nil {
			if !p.equipCacheValid {
				p.syncEquipCache()
			}
			for i := range p.equipCache {
				if p.equipCache[i].itemID != "" {
					eq++
				}
			}
		}
		return uint32(eq)
	case 7: // guild donate or mail claim
		return st.GuildDonates + st.MailsClaimed
	case 8: // 500 gold (current or cumulative earned)
		cur := uint64(max(0, p.Gold)) + uint64(max(0, p.BankGold))
		if st.TotalGoldEarned > cur {
			cur = st.TotalGoldEarned
		}
		if cur > 0xffffffff {
			return 0xffffffff
		}
		return uint32(cur)
	case 9: // lv5
		return uint32(max(1, p.Level))
	case 10: // enhance +3
		mx := 0
		for _, lv := range p.Enhance {
			if lv > mx {
				mx = lv
			}
		}
		return uint32(mx)
	case 11: // kills 20
		return st.TotalKills
	case 12: // 10 elemental reactions
		return st.TotalReactions
	case 13: // world boss kill
		return st.WorldBossKills
	case 14: // 4 chests
		if len(p.OpenedChests) == 0 {
			return 0
		}
		return uint32(bits.OnesCount16(p.OpenedChestMask()))
	case 15: // 4 skyseeds
		if len(p.CollectedSkyseeds) == 0 {
			return 0
		}
		return uint32(bits.OnesCount16(p.SkyseedMask()))
	case 16: // 4 biomes visited
		return uint32(bits.OnesCount8(p.Achievements.VisitedBiomeMask & 0x0f))
	case 17: // 5 gathers
		return p.Professions.TotalGathered
	case 18: // 5 crafts
		return p.Professions.TotalCrafted
	case 19: // any profession Lv.5
		var mx uint16
		for _, lv := range p.Professions.Levels {
			if lv > mx {
				mx = lv
			}
		}
		return uint32(mx)
	case 20: // 3 pet duel wins
		return uint32(p.Pets.DuelWins)
	case 21: // 4 collected battle pets + hunter beasts
		return uint32(bits.OnesCount16(p.Pets.UnlockedBattleMask&0x3f) + bits.OnesCount8(p.Pets.TamedBeastMask&0x0f))
	case 22: // 2 mounts unlocked
		return uint32(bits.OnesCount16(p.UnlockedMounts | DefaultUnlockedMounts))
	case 23: // 150 achievement points
		if precomputedPoints >= 0 {
			return uint32(precomputedPoints)
		}
		return uint32(p.AchievementPoints())
	case 24, 25: // total dungeon clears
		var n int
		for _, c := range p.DungeonClears {
			n += c
		}
		return uint32(min(n, 1<<30))
	case 26: // distinct dungeons cleared
		seen := map[string]bool{}
		for key, c := range p.DungeonClears {
			if c <= 0 {
				continue
			}
			if i := strings.LastIndexByte(key, ':'); i > 0 {
				seen[key[:i]] = true
			}
		}
		return uint32(len(seen))
	case 27: // clears at DiffMythic or DiffAscent
		var n int
		for key, c := range p.DungeonClears {
			if strings.HasSuffix(key, fmt.Sprintf(":%d", data.DiffMythic)) || strings.HasSuffix(key, fmt.Sprintf(":%d", data.DiffAscent)) {
				n += c
			}
		}
		return uint32(min(n, 1<<30))
	case 28: // random dungeon clears
		return uint32(max(0, p.RandomDungeonClears))
	case 29: // best timed keystone level
		return uint32(p.Instance.BestKeyLevel)
	case 30: // raid clears across difficulties
		var n uint32
		for _, c := range p.Instance.RaidClears {
			n += uint32(c)
		}
		return n
	case 31: // boss kills
		return max(st.BossKills, uint32(max(0, p.Clears)))
	case 32, 33: // arena wins
		return uint32(p.Realm.ArenaWins)
	case 34: // arena rating reached this season
		return uint32(max(p.Realm.ArenaRating, p.Realm.SeasonBestRating))
	case 35: // battleground wins
		return uint32(p.Realm.BGWins)
	case 36: // duel wins
		return uint32(p.Realm.DuelWins)
	case 37, 38: // friends
		return uint32(len(p.Friends))
	case 39: // guild membership
		if p.Guild.Name != "" {
			return 1
		}
		return 0
	case 40: // guild donations
		return st.GuildDonates
	case 41: // mail attachments claimed
		return st.MailsClaimed
	case 42: // all waypoints
		return uint32(bits.OnesCount16(p.WaypointMask()))
	case 43: // all chests
		return uint32(bits.OnesCount16(p.OpenedChestMask()))
	case 44: // all skyseeds
		return uint32(bits.OnesCount16(p.SkyseedMask()))
	case 45: // kills
		return st.TotalKills
	case 46: // critical hits
		return st.TotalCrits
	case 47: // gathers
		return p.Professions.TotalGathered
	case 48: // crafts
		return p.Professions.TotalCrafted
	case 49: // homestead harvests
		return uint32(p.Realm.HomeHarvestCount)
	default:
		return 0
	}
}

// AchievementProgress returns the server-side progress counter of achievement idx (compare with AchievementCatalog[idx].Target), or 0 for an unknown index.
func (p *Profile) AchievementProgress(idx uint8) uint32 {
	if int(idx) >= AchievementCount {
		return 0
	}
	return p.achievementProgressValue(idx)
}

// EvaluateAchievements checks all 24 achievements against live profile & career stats,
// marking newly satisfied achievements as completed and unlocking their associated Titles.
// Returns the list of newly completed AchievementDefs (in catalog order).
func (p *Profile) EvaluateAchievements() []AchievementDef {
	p.EnsureAchievementsInitialized()
	p.EnsureProfessionsInitialized()
	p.EnsurePetsInitialized()
	if uint64(max(0, p.Gold)) > p.Achievements.Stats.TotalGoldEarned {
		p.Achievements.Stats.TotalGoldEarned = uint64(max(0, p.Gold))
	}
	var newly []AchievementDef
	// Two passes so Ach #23 (150 total points) can complete in the same evaluation if points cross 150.
	for range 2 {
		added := false
		var earnedPoints int
		for i := range AchievementCatalog {
			def := &AchievementCatalog[i]
			bit := uint64(1) << def.Idx
			if p.Achievements.CompletedMask&bit != 0 {
				earnedPoints += int(def.Points)
				if def.UnlockTitleID > 0 {
					p.Achievements.UnlockedTitleMask |= 1 << (def.UnlockTitleID - 1)
				}
				continue
			}
			// Fast skip: waypoint/chest/skyseed maps cannot satisfy Target if fewer entries exist.
			if ((def.Idx == 4 || def.Idx == 42) && len(p.UnlockedWaypoints) < int(def.Target)) ||
				((def.Idx == 14 || def.Idx == 43) && len(p.OpenedChests) < int(def.Target)) ||
				((def.Idx == 15 || def.Idx == 44) && len(p.CollectedSkyseeds) < int(def.Target)) {
				continue
			}
			pts := -1
			if def.Idx == 23 {
				pts = earnedPoints
			}
			if p.achievementProgressValueReady(def.Idx, pts) >= def.Target {
				p.Achievements.CompletedMask |= bit
				earnedPoints += int(def.Points)
				if def.UnlockTitleID > 0 {
					p.Achievements.UnlockedTitleMask |= 1 << (def.UnlockTitleID - 1)
				}
				newly = append(newly, *def)
				added = true
			}
		}
		if !added {
			break
		}
	}
	return newly
}

// ClaimAchievement claims the Gold & Aether Shard reward for one completed achievement.
func (p *Profile) ClaimAchievement(idx uint8) (AchievementDef, error) {
	p.EnsureAchievementsInitialized()
	if int(idx) >= len(AchievementCatalog) {
		return AchievementDef{}, fmt.Errorf("无效成就编号")
	}
	p.EvaluateAchievements()
	def := AchievementCatalog[idx]
	bit := uint64(1) << def.Idx
	if p.Achievements.CompletedMask&bit == 0 {
		return def, fmt.Errorf("成就【%s】尚未达成", def.Title)
	}
	if p.Achievements.ClaimedMask&bit != 0 {
		return def, fmt.Errorf("成就【%s】奖励已领取", def.Title)
	}
	p.Achievements.ClaimedMask |= bit
	if def.RewardGold > 0 {
		p.creditGold(def.RewardGold)
		p.Achievements.Stats.TotalGoldEarned += uint64(def.RewardGold)
	}
	if def.RewardShards > 0 {
		p.grantItem("aether-shard", def.RewardShards, "成就系统", "成就奖励补发")
	}
	if def.UnlockTitleID > 0 {
		p.Achievements.UnlockedTitleMask |= 1 << (def.UnlockTitleID - 1)
	}
	if def.RewardMount > 0 && int(def.RewardMount) <= len(MountCatalog) {
		p.UnlockedMounts |= 1 << (def.RewardMount - 1)
	}
	if def.RewardPet > 0 {
		p.GrantCapturedBattlePet(def.RewardPet)
	}
	if def.RewardOutfit > 0 && int(def.RewardOutfit) <= protocol.OutfitCount {
		p.UnlockedOutfits |= 1 << (def.RewardOutfit - 1)
	}
	p.EvaluateAchievements()
	return def, nil
}

// AchievementRewardText describes everything claiming def grants, e.g. "+80G · +2星辉 · 坐骑「极寒霜狼」".
func AchievementRewardText(def AchievementDef) string {
	s := fmt.Sprintf("+%dG · +%d星辉", def.RewardGold, def.RewardShards)
	if td, ok := TitleByID(def.UnlockTitleID); ok {
		s += fmt.Sprintf(" · 称号「%s」", td.Name)
	}
	if m, ok := MountByID(def.RewardMount); ok {
		s += fmt.Sprintf(" · 坐骑「%s」", m.Name)
	}
	if def.RewardPet > 0 && int(def.RewardPet) <= len(BattlePetCatalog) {
		s += fmt.Sprintf(" · 宠物「%s」", BattlePetCatalog[def.RewardPet-1].Name)
	}
	if def.RewardOutfit > 0 {
		s += fmt.Sprintf(" · 外观「%s」", def.RewardOutfitName)
	}
	return s
}

// ClaimAllAchievements claims rewards for all completed, unclaimed achievements at once.
func (p *Profile) ClaimAllAchievements() (count int, totalGold int, totalShards int) {
	p.EnsureAchievementsInitialized()
	p.EvaluateAchievements()
	for _, def := range AchievementCatalog {
		bit := uint64(1) << def.Idx
		if p.Achievements.CompletedMask&bit != 0 && p.Achievements.ClaimedMask&bit == 0 {
			if _, err := p.ClaimAchievement(def.Idx); err == nil {
				count++
				totalGold += def.RewardGold
				totalShards += def.RewardShards
			}
		}
	}
	return count, totalGold, totalShards
}

// IsTitleUnlocked reports whether prestige Title id (1..10) has been unlocked.
func (p *Profile) IsTitleUnlocked(id uint8) bool {
	if id < 1 || int(id) > len(TitleCatalog) {
		return false
	}
	return p.Achievements.UnlockedTitleMask&(1<<(id-1)) != 0
}

// EquipTitle equips an unlocked prestige Title (1..len(TitleCatalog)) or unequips when id == 0.
func (p *Profile) EquipTitle(id uint8) (string, error) {
	p.EnsureAchievementsInitialized()
	p.EvaluateAchievements()
	if id == 0 {
		p.Achievements.ActiveTitle = 0
		return "已卸下当前称号", nil
	}
	def, ok := TitleByID(id)
	if !ok {
		return "", fmt.Errorf("无效称号编号")
	}
	if !p.IsTitleUnlocked(id) {
		return "", fmt.Errorf("称号【%s】尚未解锁（需完成%s）", def.Name, def.SourceLabel)
	}
	p.Achievements.ActiveTitle = id
	return fmt.Sprintf("已佩戴称号【%s】（%s）", def.Name, def.BonusText), nil
}

// ClaimBiomeExplorationMilestone claims the 50% (tier=0) or 100% (tier=1) exploration milestone
// reward for biomeIdx (0..3).
func (p *Profile) ClaimBiomeExplorationMilestone(biomeIdx int, tier uint8) (biomeName string, gold int, shards int, err error) {
	p.EnsureAchievementsInitialized()
	if biomeIdx < 0 || biomeIdx >= len(world.Biomes) || tier > 1 {
		return "", 0, 0, fmt.Errorf("无效区域探索里程碑")
	}
	bd := p.BiomeExploration(biomeIdx)
	biomeName = world.Biomes[biomeIdx].Name
	reqPct := uint8(50)
	bit := uint8(1 << uint(biomeIdx))
	gold, shards = 120, 3
	if tier == 1 {
		reqPct = 100
		bit = uint8(1 << uint(biomeIdx+4))
		gold, shards = 260, 8
	}
	if bd.Percent < reqPct {
		return biomeName, 0, 0, fmt.Errorf("%s探索度需达到 %d%%（当前 %d%%）", biomeName, reqPct, bd.Percent)
	}
	if p.Achievements.ExploreClaimedMask&bit != 0 {
		return biomeName, 0, 0, fmt.Errorf("%s %d%% 探索奖励已领取", biomeName, reqPct)
	}
	p.Achievements.ExploreClaimedMask |= bit
	p.creditGold(gold)
	p.Achievements.Stats.TotalGoldEarned += uint64(gold)
	p.grantItem("aether-shard", shards, "探索奖励", "探索奖励补发")
	p.EvaluateAchievements()
	return biomeName, gold, shards, nil
}

// TitleStatBonuses returns the passive combat bonus granted by the currently equipped prestige Title.
func (p *Profile) TitleStatBonuses() StatBonuses {
	def, ok := TitleByID(p.Achievements.ActiveTitle)
	if !ok || !p.IsTitleUnlocked(def.ID) {
		return StatBonuses{}
	}
	return StatBonuses{
		MaxHealth:   def.BonusHP,
		PowerBonus:  def.BonusPower,
		MoveSpeed:   def.BonusSpeed,
		CritChance:  def.BonusCrit,
		CooldownPct: def.BonusCDR,
		ReactionPct: def.BonusReact,
	}
}

// AchievementSystemView builds the replicated wire view for ProfileUpdate.Achievements.
func (p *Profile) AchievementSystemView() *protocol.AchievementSystemView {
	p.EnsureAchievementsInitialized()
	p.EvaluateAchievements()
	const fixedMask = uint64(1)<<protocol.MaxAchievements - 1
	v := &protocol.AchievementSystemView{
		CompletedMask:      uint32(p.Achievements.CompletedMask & fixedMask),
		ClaimedMask:        uint32(p.Achievements.ClaimedMask & fixedMask),
		UnlockedTitleMask:  p.Achievements.UnlockedTitleMask,
		ActiveTitle:        p.Achievements.ActiveTitle,
		VisitedBiomeMask:   p.Achievements.VisitedBiomeMask,
		ExploreClaimedMask: p.Achievements.ExploreClaimedMask,
		TotalPoints:        p.AchievementPoints(),
		Stats: protocol.CareerStatsView{
			TotalKills:       p.Achievements.Stats.TotalKills,
			BossKills:        p.Achievements.Stats.BossKills,
			WorldBossKills:   p.Achievements.Stats.WorldBossKills,
			TotalDamageDealt: p.Achievements.Stats.TotalDamageDealt,
			TotalHealingDone: p.Achievements.Stats.TotalHealingDone,
			TotalDamageTaken: p.Achievements.Stats.TotalDamageTaken,
			TotalCrits:       p.Achievements.Stats.TotalCrits,
			TotalReactions:   p.Achievements.Stats.TotalReactions,
			DistanceMeters:   p.Achievements.Stats.DistanceMeters,
			GlideSeconds:     p.Achievements.Stats.GlideSeconds,
			PlayTimeSec:      p.Achievements.Stats.PlayTimeSec,
			TotalWishes:      p.Achievements.Stats.TotalWishes,
			TotalGoldEarned:  p.Achievements.Stats.TotalGoldEarned,
			GuildDonates:     p.Achievements.Stats.GuildDonates,
			MailsClaimed:     p.Achievements.Stats.MailsClaimed,
		},
	}
	for i := range protocol.MaxAchievements {
		v.Progress[i] = p.achievementProgressValue(uint8(i))
	}
	for b := range 4 {
		v.BiomePct[b] = p.BiomeExploration(b).Percent
	}
	return v
}

// AchievementExtPayload returns the protocol.ExtTagAchievements payload: the full completed/claimed masks plus the progress of every achievement past the fixed protocol.MaxAchievements slots of AchievementSystemView.
func (p *Profile) AchievementExtPayload() []byte {
	p.EvaluateAchievements()
	extra := make([]uint32, 0, AchievementCount-protocol.MaxAchievements)
	for i := protocol.MaxAchievements; i < AchievementCount; i++ {
		extra = append(extra, p.achievementProgressValue(uint8(i)))
	}
	return protocol.AppendAchievementExt(nil, p.Achievements.CompletedMask, p.Achievements.ClaimedMask, extra, protocol.MaxAchievements)
}
