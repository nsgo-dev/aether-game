package data

import (
	"fmt"
	"strings"
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

// QuestCategory classifies a quest into one of the five core MMO quest tiers.
type QuestCategory uint8

const (
	QuestCatMain   QuestCategory = 0 // 主线任务
	QuestCatSide   QuestCategory = 1 // 支线任务
	QuestCatDaily  QuestCategory = 2 // 日常任务
	QuestCatWeekly QuestCategory = 3 // 周常任务
	QuestCatWorld  QuestCategory = 4 // 世界任务
)

// MaxActiveQuests caps how many quests a character's quest log holds at once: quests in progress plus completed quests waiting to be turned in. Accepting another quest is refused until one is turned in or abandoned.
const MaxActiveQuests = 20

// QuestMeta carries the giver, turn-in NPC, level, region and tracker metadata of a quest alongside its pkg/quest YAML definition (pkg/quest refuses unknown YAML fields, so these cannot live in quests.yaml).
type QuestMeta struct {
	ID       string
	Category QuestCategory
	Region   string // Biome or hub name displayed on quest card
	// GiverNPC is the pkg/world NPC YarnNode that offers the quest; the server accepts it only within world.NPCInteractRadius of that NPC. The autoStart story intro starts by itself on a new character and has a giver too, so it can be re-accepted after being abandoned.
	GiverNPC string
	// TurnInNPC is the pkg/world NPC YarnNode the finished quest is handed in to; the server pays the rewards only within world.NPCInteractRadius of that NPC.
	TurnInNPC     string
	RecommendedLv int
	FastTravelIdx int  // >= 0 maps to world.FastTravelSpots index for one-click navigation
	AutoTrack     bool // Pinned by default on HUD tracker when accepted
	// AutoClaim pays the rewards the moment the objectives complete, without a turn-in. No quest uses it: every quest, the autoStart intro included, is handed in to its TurnInNPC.
	AutoClaim bool
}

// QuestCatalogMeta maps every quest ID in data/quests.yaml to its MMO metadata.
var QuestCatalogMeta = map[string]QuestMeta{
	// --- 以太尖塔编年 (Spire Chronicles: the original dungeon chain, now a side chain from the Dungeon Guide) ---
	"enter-spire":        {ID: "enter-spire", Category: QuestCatSide, Region: "以太尖塔", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: true},
	"slay-sentinel":      {ID: "slay-sentinel", Category: QuestCatSide, Region: "以太尖塔", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 3, FastTravelIdx: 0, AutoTrack: true},
	"master-spire":       {ID: "master-spire", Category: QuestCatSide, Region: "以太尖塔", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 9, FastTravelIdx: 0},
	"conquer-frostspire": {ID: "conquer-frostspire", Category: QuestCatSide, Region: "寒霜圣殿", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 10, FastTravelIdx: 0},
	"forge-first-gear":   {ID: "forge-first-gear", Category: QuestCatSide, Region: "晨曦港锻炉", GiverNPC: "Forgemaster", TurnInNPC: "Forgemaster", RecommendedLv: 2, FastTravelIdx: 0},
	"conquer-astral":     {ID: "conquer-astral", Category: QuestCatSide, Region: "星陨圣殿", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 14, FastTravelIdx: 0},

	// --- 支线任务 (Side Quests) ---
	"side-trainer-visit":      {ID: "side-trainer-visit", Category: QuestCatSide, Region: "晨曦港演武坪", GiverNPC: "ClassTrainer", TurnInNPC: "ClassTrainer", RecommendedLv: 1, FastTravelIdx: 0},
	"side-merchant-supply":    {ID: "side-merchant-supply", Category: QuestCatSide, Region: "晨曦港集市", GiverNPC: "Merchant", TurnInNPC: "Merchant", RecommendedLv: 1, FastTravelIdx: 0},
	"side-wind-skyseeds":      {ID: "side-wind-skyseeds", Category: QuestCatSide, Region: "风起草原", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 4, FastTravelIdx: 1},
	"side-blacksmith-mastery": {ID: "side-blacksmith-mastery", Category: QuestCatSide, Region: "晨曦港锻炉", GiverNPC: "Forgemaster", TurnInNPC: "Forgemaster", RecommendedLv: 4, FastTravelIdx: 0},
	"side-frost-expedition":   {ID: "side-frost-expedition", Category: QuestCatSide, Region: "龙脊雪原", GiverNPC: "QuestKeeper", TurnInNPC: "FrostWarden", RecommendedLv: 12, FastTravelIdx: 2},
	"side-amber-sentinels":    {ID: "side-amber-sentinels", Category: QuestCatSide, Region: "琥珀峡谷", GiverNPC: "CanyonScholar", TurnInNPC: "CanyonScholar", RecommendedLv: 17, FastTravelIdx: 3},
	"side-wetland-temple":     {ID: "side-wetland-temple", Category: QuestCatSide, Region: "翡翠湖泽 · 沉没神庙", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 23, FastTravelIdx: 1},

	// --- 日常任务 (Daily Commissions) ---
	"daily-wild-patrol":   {ID: "daily-wild-patrol", Category: QuestCatDaily, Region: "风起草原", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 2, FastTravelIdx: 1, AutoTrack: true},
	"daily-treasure-hunt": {ID: "daily-treasure-hunt", Category: QuestCatDaily, Region: "风鸣群岛", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 3, FastTravelIdx: 1},
	"daily-dungeon-run":   {ID: "daily-dungeon-run", Category: QuestCatDaily, Region: "圣殿秘境", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 8, FastTravelIdx: 0},
	"daily-social-bond":   {ID: "daily-social-bond", Category: QuestCatDaily, Region: "晨曦港", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 1, FastTravelIdx: 0},

	// --- 周常任务 (Weekly Challenges) ---
	"weekly-dungeon-master":  {ID: "weekly-dungeon-master", Category: QuestCatWeekly, Region: "团队秘境", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 10, FastTravelIdx: 0, AutoTrack: true},
	"weekly-wild-slayer":     {ID: "weekly-wild-slayer", Category: QuestCatWeekly, Region: "风起大陆", GiverNPC: "SanctuaryGuard", TurnInNPC: "SanctuaryGuard", RecommendedLv: 12, FastTravelIdx: 1},
	"weekly-gear-forger":     {ID: "weekly-gear-forger", Category: QuestCatWeekly, Region: "晨曦港锻炉", GiverNPC: "Forgemaster", TurnInNPC: "Forgemaster", RecommendedLv: 16, FastTravelIdx: 0},
	"weekly-abyssal-sanctum": {ID: "weekly-abyssal-sanctum", Category: QuestCatWeekly, Region: "星穹深渊圣殿", GiverNPC: "DungeonGuide", TurnInNPC: "DungeonGuide", RecommendedLv: 28, FastTravelIdx: 0},

	// --- 世界任务 (World Quests / Continental Bounties) ---
	"world-windrise-elites":  {ID: "world-windrise-elites", Category: QuestCatWorld, Region: "风起草原 · 遗迹", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 7, FastTravelIdx: 1, AutoTrack: true},
	"world-dragonfrost-boss": {ID: "world-dragonfrost-boss", Category: QuestCatWorld, Region: "龙脊雪原", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 15, FastTravelIdx: 2},
	"world-amber-colossus":   {ID: "world-amber-colossus", Category: QuestCatWorld, Region: "琥珀峡谷", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 19, FastTravelIdx: 3},

	// --- 主线：以太裂变 (Main Story: The Sundered Aether) ---
	"main-01-awakening":       {ID: "main-01-awakening", Category: QuestCatMain, Region: "晨曦港", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 1, FastTravelIdx: 0, AutoTrack: true},
	"main-02-rim-patrol":      {ID: "main-02-rim-patrol", Category: QuestCatMain, Region: "晨曦港结界外缘", GiverNPC: "QuestKeeper", TurnInNPC: "SanctuaryGuard", RecommendedLv: 2, FastTravelIdx: 0, AutoTrack: true},
	"main-03-windcliff":       {ID: "main-03-windcliff", Category: QuestCatMain, Region: "风起高崖", GiverNPC: "SanctuaryGuard", TurnInNPC: "PlainsRanger", RecommendedLv: 4, FastTravelIdx: 0, AutoTrack: true},
	"main-04-ruin-echo":       {ID: "main-04-ruin-echo", Category: QuestCatMain, Region: "古代遗迹", GiverNPC: "PlainsRanger", TurnInNPC: "PlainsRanger", RecommendedLv: 6, FastTravelIdx: 0, AutoTrack: true},
	"main-05-spire-whisper":   {ID: "main-05-spire-whisper", Category: QuestCatMain, Region: "以太尖塔", GiverNPC: "PlainsRanger", TurnInNPC: "DungeonGuide", RecommendedLv: 8, FastTravelIdx: 0, AutoTrack: true},
	"main-06-frost-road":      {ID: "main-06-frost-road", Category: QuestCatMain, Region: "龙脊雪原", GiverNPC: "DungeonGuide", TurnInNPC: "FrostWarden", RecommendedLv: 11, FastTravelIdx: 2, AutoTrack: true},
	"main-07-frost-heart":     {ID: "main-07-frost-heart", Category: QuestCatMain, Region: "龙脊雪原", GiverNPC: "FrostWarden", TurnInNPC: "FrostWarden", RecommendedLv: 13, FastTravelIdx: 2, AutoTrack: true},
	"main-08-frostspire":      {ID: "main-08-frostspire", Category: QuestCatMain, Region: "寒霜圣殿", GiverNPC: "FrostWarden", TurnInNPC: "DungeonGuide", RecommendedLv: 15, FastTravelIdx: 0, AutoTrack: true},
	"main-09-amber-trail":     {ID: "main-09-amber-trail", Category: QuestCatMain, Region: "琥珀峡谷", GiverNPC: "DungeonGuide", TurnInNPC: "CanyonScholar", RecommendedLv: 17, FastTravelIdx: 3, AutoTrack: true},
	"main-10-colossus-runes":  {ID: "main-10-colossus-runes", Category: QuestCatMain, Region: "琥珀峡谷", GiverNPC: "CanyonScholar", TurnInNPC: "CanyonScholar", RecommendedLv: 19, FastTravelIdx: 3, AutoTrack: true},
	"main-11-tide-temple":     {ID: "main-11-tide-temple", Category: QuestCatMain, Region: "翡翠湖泽", GiverNPC: "CanyonScholar", TurnInNPC: "TempleKeeper", RecommendedLv: 22, FastTravelIdx: 1, AutoTrack: true},
	"main-12-sunken-seal":     {ID: "main-12-sunken-seal", Category: QuestCatMain, Region: "翡翠湖泽 · 沉没神庙", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 24, FastTravelIdx: 1, AutoTrack: true},
	"main-13-astral-judgment": {ID: "main-13-astral-judgment", Category: QuestCatMain, Region: "星陨圣殿", GiverNPC: "TempleKeeper", TurnInNPC: "DungeonGuide", RecommendedLv: 27, FastTravelIdx: 0, AutoTrack: true},
	"main-14-eclipse-end":     {ID: "main-14-eclipse-end", Category: QuestCatMain, Region: "星穹深渊圣殿", GiverNPC: "DungeonGuide", TurnInNPC: "QuestKeeper", RecommendedLv: 30, FastTravelIdx: 0, AutoTrack: true},
	"side-ranger-supplies":    {ID: "side-ranger-supplies", Category: QuestCatSide, Region: "风起高崖", GiverNPC: "PlainsRanger", TurnInNPC: "PlainsRanger", RecommendedLv: 5, FastTravelIdx: 0},
	"side-windmill-updraft":   {ID: "side-windmill-updraft", Category: QuestCatSide, Region: "风起草原", GiverNPC: "SanctuaryGuard", TurnInNPC: "SanctuaryGuard", RecommendedLv: 3, FastTravelIdx: 0},
	"daily-herb-gather":       {ID: "daily-herb-gather", Category: QuestCatDaily, Region: "风起草原", GiverNPC: "QuestKeeper", TurnInNPC: "QuestKeeper", RecommendedLv: 6, FastTravelIdx: 0},
	"side-starlit-ridge":      {ID: "side-starlit-ridge", Category: QuestCatSide, Region: "星辉岭", GiverNPC: "PlainsRanger", TurnInNPC: "PlainsRanger", RecommendedLv: 7, FastTravelIdx: 0},
	"side-frost-scout":        {ID: "side-frost-scout", Category: QuestCatSide, Region: "龙脊雪原", GiverNPC: "QuestKeeper", TurnInNPC: "FrostWarden", RecommendedLv: 10, FastTravelIdx: 2},
	"daily-frost-hunt":        {ID: "daily-frost-hunt", Category: QuestCatDaily, Region: "龙脊雪原", GiverNPC: "FrostWarden", TurnInNPC: "FrostWarden", RecommendedLv: 12, FastTravelIdx: 2},
	"side-frost-summit":       {ID: "side-frost-summit", Category: QuestCatSide, Region: "寒霜峰顶", GiverNPC: "FrostWarden", TurnInNPC: "FrostWarden", RecommendedLv: 14, FastTravelIdx: 2},
	"side-frost-lantern":      {ID: "side-frost-lantern", Category: QuestCatSide, Region: "龙脊冰谷", GiverNPC: "FrostWarden", TurnInNPC: "FrostWarden", RecommendedLv: 16, FastTravelIdx: 2},
	"weekly-peak-vigil":       {ID: "weekly-peak-vigil", Category: QuestCatWeekly, Region: "龙脊雪原", GiverNPC: "FrostWarden", TurnInNPC: "FrostWarden", RecommendedLv: 18, FastTravelIdx: 2},
	"side-amber-notes":        {ID: "side-amber-notes", Category: QuestCatSide, Region: "琥珀峡谷", GiverNPC: "QuestKeeper", TurnInNPC: "CanyonScholar", RecommendedLv: 16, FastTravelIdx: 3},
	"daily-amber-watch":       {ID: "daily-amber-watch", Category: QuestCatDaily, Region: "琥珀峡谷", GiverNPC: "CanyonScholar", TurnInNPC: "CanyonScholar", RecommendedLv: 18, FastTravelIdx: 3},
	"side-amber-relics":       {ID: "side-amber-relics", Category: QuestCatSide, Region: "丹霞高台", GiverNPC: "CanyonScholar", TurnInNPC: "CanyonScholar", RecommendedLv: 20, FastTravelIdx: 3},
	"weekly-canyon-purge":     {ID: "weekly-canyon-purge", Category: QuestCatWeekly, Region: "琥珀峡谷", GiverNPC: "CanyonScholar", TurnInNPC: "CanyonScholar", RecommendedLv: 21, FastTravelIdx: 3},
	"side-amber-gate":         {ID: "side-amber-gate", Category: QuestCatSide, Region: "赤岩古战场", GiverNPC: "CanyonScholar", TurnInNPC: "CanyonScholar", RecommendedLv: 23, FastTravelIdx: 3},
	"side-wet-herbalist":      {ID: "side-wet-herbalist", Category: QuestCatSide, Region: "翡翠湖泽", GiverNPC: "QuestKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 20, FastTravelIdx: 1},
	"side-wet-isle":           {ID: "side-wet-isle", Category: QuestCatSide, Region: "碧波湖心岛", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 21, FastTravelIdx: 1},
	"daily-wetland-patrol":    {ID: "daily-wetland-patrol", Category: QuestCatDaily, Region: "翡翠湖泽", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 22, FastTravelIdx: 1},
	"side-wet-lighthouse":     {ID: "side-wet-lighthouse", Category: QuestCatSide, Region: "南岸灯塔", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 24, FastTravelIdx: 1},
	"world-wetland-tide":      {ID: "world-wetland-tide", Category: QuestCatWorld, Region: "沉没神庙", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 25, FastTravelIdx: 1},
	"weekly-tide-warden":      {ID: "weekly-tide-warden", Category: QuestCatWeekly, Region: "沉没神庙", GiverNPC: "TempleKeeper", TurnInNPC: "TempleKeeper", RecommendedLv: 26, FastTravelIdx: 1},
}

// MetaForQuest returns the QuestMeta for questID. An ID missing from the catalog (a data defect the data tests reject) gets an untracked side-quest entry with no giver, so it can never be accepted.
func MetaForQuest(questID string) QuestMeta {
	if m, ok := QuestCatalogMeta[questID]; ok {
		return m
	}
	return QuestMeta{
		ID:            questID,
		Category:      QuestCatSide,
		Region:        "晨曦港",
		RecommendedLv: 1,
		FastTravelIdx: -1,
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

var (
	questBookOnce sync.Once
	questBook     *quest.Book
	questBookErr  error
)

// QuestBook returns the parsed quests.yaml without loading the rest of the bundle, for code (pkg/client) that only needs quest titles and objectives. The file is embedded and checked by Load and the data tests, so a parse failure is a build defect and panics here.
func QuestBook() *quest.Book {
	questBookOnce.Do(func() {
		raw, err := embeddedFS.ReadFile("quests.yaml")
		if err != nil {
			questBookErr = fmt.Errorf("data: read quests.yaml: %w", err)
			return
		}
		questBook, questBookErr = quest.Parse(raw)
	})
	if questBookErr != nil {
		panic(questBookErr)
	}
	return questBook
}

// QuestSummary formats the one-line objective summary shown on quest cards for a quest in protocol.QuestState* state, given the progress of each objective in definition order (nil for a quest that is not in progress). The server builds ProfileUpdate summaries with it and the client rebuilds summaries for quests sent in the compact extension field, so both read the same.
func QuestSummary(def quest.Quest, state uint8, progress []int) string {
	switch state {
	case protocol.QuestStateClaimed:
		return "已完成"
	case protocol.QuestStateReadyClaim:
		return "目标已达成 · 前往交付人领奖"
	}
	parts := make([]string, 0, len(def.Objectives))
	for i, obj := range def.Objectives {
		label := obj.Text
		if label == "" {
			label = obj.Target
		}
		need := obj.Required()
		if state != protocol.QuestStateActive {
			if need > 1 {
				parts = append(parts, fmt.Sprintf("%s (0/%d)", label, need))
			} else {
				parts = append(parts, label)
			}
			continue
		}
		got := 0
		if i < len(progress) {
			got = min(progress[i], need)
		}
		if got >= need {
			parts = append(parts, fmt.Sprintf("%s (%d/%d) ✓", label, got, need))
		} else {
			parts = append(parts, fmt.Sprintf("%s (%d/%d)", label, got, need))
		}
	}
	return strings.Join(parts, " · ")
}
