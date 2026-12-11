package data

// QuestCategory classifies a quest into one of the five core MMO quest tiers.
type QuestCategory uint8

const (
	QuestCatMain   QuestCategory = 0 // 主线任务
	QuestCatSide   QuestCategory = 1 // 支线任务
	QuestCatDaily  QuestCategory = 2 // 日常任务
	QuestCatWeekly QuestCategory = 3 // 周常任务
	QuestCatWorld  QuestCategory = 4 // 世界任务
)

// QuestMeta carries rich presentation, region, giver NPC, and fast-travel metadata
// alongside the core pkg/quest YAML definitions.
type QuestMeta struct {
	ID            string
	Category      QuestCategory
	Region        string // Biome or hub name displayed on quest card
	GiverNPC      string // Yarn node / NPC role offering this quest
	RecommendedLv int
	FastTravelIdx int  // >= 0 maps to world.FastTravelSpots index for one-click navigation
	AutoTrack     bool // Pinned by default on HUD tracker when accepted
	AutoClaim     bool // True for chained Main Story quests that grant rewards immediately on completion
}

// QuestCatalogMeta maps every quest ID in data/quests.yaml to its MMO metadata.
var QuestCatalogMeta = map[string]QuestMeta{
	// --- 主线任务 (Main Story) ---
	"enter-spire":        {ID: "enter-spire", Category: QuestCatMain, Region: "晨曦港圣殿", GiverNPC: "QuestKeeper", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: true, AutoClaim: true},
	"slay-sentinel":      {ID: "slay-sentinel", Category: QuestCatMain, Region: "以太尖塔", GiverNPC: "QuestKeeper", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: true, AutoClaim: true},
	"forge-first-gear":   {ID: "forge-first-gear", Category: QuestCatMain, Region: "晨曦港锻炉", GiverNPC: "Forgemaster", RecommendedLv: 2, FastTravelIdx: 0, AutoTrack: true, AutoClaim: true},
	"conquer-frostspire": {ID: "conquer-frostspire", Category: QuestCatMain, Region: "寒霜圣殿", GiverNPC: "DungeonGuide", RecommendedLv: 3, FastTravelIdx: 0, AutoTrack: true, AutoClaim: true},
	"conquer-astral":     {ID: "conquer-astral", Category: QuestCatMain, Region: "星陨圣殿", GiverNPC: "DungeonGuide", RecommendedLv: 5, FastTravelIdx: 0, AutoTrack: true, AutoClaim: true},
	"master-spire":       {ID: "master-spire", Category: QuestCatMain, Region: "以太尖塔", GiverNPC: "DungeonGuide", RecommendedLv: 4, FastTravelIdx: 0, AutoTrack: false, AutoClaim: true},

	// --- 支线任务 (Side Quests) ---
	"side-trainer-visit":      {ID: "side-trainer-visit", Category: QuestCatSide, Region: "晨曦港演武坪", GiverNPC: "ClassTrainer", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: false},
	"side-merchant-supply":    {ID: "side-merchant-supply", Category: QuestCatSide, Region: "晨曦港集市", GiverNPC: "Merchant", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: false},
	"side-wind-skyseeds":      {ID: "side-wind-skyseeds", Category: QuestCatSide, Region: "风起草原", GiverNPC: "QuestKeeper", RecommendedLv: 2, FastTravelIdx: 1, AutoTrack: false},
	"side-blacksmith-mastery": {ID: "side-blacksmith-mastery", Category: QuestCatSide, Region: "晨曦港锻炉", GiverNPC: "Forgemaster", RecommendedLv: 2, FastTravelIdx: 0, AutoTrack: false},
	"side-frost-expedition":   {ID: "side-frost-expedition", Category: QuestCatSide, Region: "龙脊雪原", GiverNPC: "QuestKeeper", RecommendedLv: 7, FastTravelIdx: 2, AutoTrack: false},
	"side-amber-sentinels":    {ID: "side-amber-sentinels", Category: QuestCatSide, Region: "琥珀峡谷", GiverNPC: "QuestKeeper", RecommendedLv: 8, FastTravelIdx: 3, AutoTrack: false},
	"side-wetland-temple":     {ID: "side-wetland-temple", Category: QuestCatSide, Region: "翡翠湖泽 · 沉没神庙", GiverNPC: "QuestKeeper", RecommendedLv: 9, FastTravelIdx: 1, AutoTrack: false},

	// --- 日常任务 (Daily Commissions) ---
	"daily-wild-patrol":   {ID: "daily-wild-patrol", Category: QuestCatDaily, Region: "风起草原", GiverNPC: "SanctuaryGuard", RecommendedLv: 1, FastTravelIdx: 1, AutoTrack: true},
	"daily-treasure-hunt": {ID: "daily-treasure-hunt", Category: QuestCatDaily, Region: "风鸣群岛", GiverNPC: "QuestKeeper", RecommendedLv: 1, FastTravelIdx: 1, AutoTrack: false},
	"daily-dungeon-run":   {ID: "daily-dungeon-run", Category: QuestCatDaily, Region: "圣殿秘境", GiverNPC: "DungeonGuide", RecommendedLv: 2, FastTravelIdx: 0, AutoTrack: false},
	"daily-social-bond":   {ID: "daily-social-bond", Category: QuestCatDaily, Region: "晨曦港", GiverNPC: "Merchant", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: false},

	// --- 周常任务 (Weekly Challenges) ---
	"weekly-dungeon-master":  {ID: "weekly-dungeon-master", Category: QuestCatWeekly, Region: "团队秘境", GiverNPC: "DungeonGuide", RecommendedLv: 3, FastTravelIdx: 0, AutoTrack: true},
	"weekly-wild-slayer":     {ID: "weekly-wild-slayer", Category: QuestCatWeekly, Region: "风起大陆", GiverNPC: "SanctuaryGuard", RecommendedLv: 3, FastTravelIdx: 1, AutoTrack: false},
	"weekly-gear-forger":     {ID: "weekly-gear-forger", Category: QuestCatWeekly, Region: "晨曦港锻炉", GiverNPC: "Forgemaster", RecommendedLv: 2, FastTravelIdx: 0, AutoTrack: false},
	"weekly-abyssal-sanctum": {ID: "weekly-abyssal-sanctum", Category: QuestCatWeekly, Region: "星穹深渊圣殿", GiverNPC: "DungeonGuide", RecommendedLv: 10, FastTravelIdx: 0, AutoTrack: false},

	// --- 世界任务 (World Quests / Continental Bounties) ---
	"world-windrise-elites":  {ID: "world-windrise-elites", Category: QuestCatWorld, Region: "风起草原 · 遗迹", GiverNPC: "SanctuaryGuard", RecommendedLv: 4, FastTravelIdx: 1, AutoTrack: true},
	"world-dragonfrost-boss": {ID: "world-dragonfrost-boss", Category: QuestCatWorld, Region: "龙脊雪原", GiverNPC: "QuestKeeper", RecommendedLv: 8, FastTravelIdx: 2, AutoTrack: false},
	"world-amber-colossus":   {ID: "world-amber-colossus", Category: QuestCatWorld, Region: "琥珀峡谷", GiverNPC: "QuestKeeper", RecommendedLv: 9, FastTravelIdx: 3, AutoTrack: false},
}

// MetaForQuest returns the QuestMeta for questID (falling back to Main Story defaults).
func MetaForQuest(questID string) QuestMeta {
	if m, ok := QuestCatalogMeta[questID]; ok {
		return m
	}
	return QuestMeta{
		ID:            questID,
		Category:      QuestCatMain,
		Region:        "晨曦港",
		RecommendedLv: 1,
		FastTravelIdx: -1,
		AutoClaim:     true,
	}
}

// QuestCategoryName returns the concise Chinese display badge for cat.
func QuestCategoryName(cat QuestCategory) string {
	switch cat {
	case QuestCatMain:
		return "主线"
	case QuestCatSide:
		return "支线"
	case QuestCatDaily:
		return "日常"
	case QuestCatWeekly:
		return "周常"
	case QuestCatWorld:
		return "世界"
	default:
		return "任务"
	}
}
