package progression

import (
	"errors"
	"fmt"
	"math/bits"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

const (
	// SeasonName is the active seasonal campaign title.
	SeasonName = "S1 · 星穹纪元"
	// SeasonMaxLevel is the cap for the Season Pass track (Lv.1..Lv.10).
	SeasonMaxLevel = 10
	// SeasonXPPerLevel is the Season XP required to gain one Season Pass tier.
	SeasonXPPerLevel = 200
)

// FestivalDef describes one seasonal Festival theme.
type FestivalDef struct {
	ID       uint8 // 0..2
	Name     string
	Subtitle string
	Token    string
	Blessing string
	ColorRGB uint32
}

// FestivalCatalog lists the 3 seasonal Festival themes.
var FestivalCatalog = [3]FestivalDef{
	{ID: 0, Name: "星落之夜", Subtitle: "流星雨祈福盛典 · 登录即领 300 星辉结晶", Token: "星落徽章", Blessing: "星落赐福", ColorRGB: 0x7c3aed},
	{ID: 1, Name: "风花庆典", Subtitle: "风起草原花海巡游与风琴诗会", Token: "风花徽章", Blessing: "风花赐福", ColorRGB: 0x16a34a},
	{ID: 2, Name: "冬幕雪祭", Subtitle: "龙脊星灯暖炉盛宴与雪原寻礼", Token: "雪祭徽章", Blessing: "冬幕赐福", ColorRGB: 0x0284c7},
}

// FestivalCheckInDay describes one day of the 7-day Festival check-in track.
type FestivalCheckInDay struct {
	Day      uint8
	Label    string
	Gold     int
	Crystals int
	Shards   int
	Tokens   int
	ItemID   string
	ItemCnt  int
}

// FestivalCheckInRewards lists the 7-day Festival check-in gifts.
var FestivalCheckInRewards = [7]FestivalCheckInDay{
	{Day: 1, Label: "300 星辉结晶 + 20 徽章", Gold: 150, Crystals: 300, Tokens: 20},
	{Day: 2, Label: "以太碎片 ×4 + 25 徽章", Gold: 100, Shards: 4, Tokens: 25},
	{Day: 3, Label: "星焰烤串 ×2 + 30 徽章", Gold: 120, Tokens: 30, ItemID: "cooked-skewers", ItemCnt: 2},
	{Day: 4, Label: "160 星辉结晶 + 35 徽章", Gold: 150, Crystals: 160, Tokens: 35},
	{Day: 5, Label: "星光精华 ×2 + 40 徽章", Gold: 160, Tokens: 40, ItemID: "starlight-essence", ItemCnt: 2},
	{Day: 6, Label: "以太碎片 ×8 + 45 徽章", Gold: 200, Shards: 8, Tokens: 45},
	{Day: 7, Label: "320 星辉结晶 + 80 徽章", Gold: 300, Crystals: 320, Shards: 6, Tokens: 80},
}

// FestivalQuestDef describes one limited-time Festival mission.
type FestivalQuestDef struct {
	Idx        uint8
	Title      string
	Desc       string
	Target     uint16
	Tokens     int
	SeasonXP   int
	RewardGold int
}

// FestivalQuestCatalog lists the 4 limited-time Festival missions.
var FestivalQuestCatalog = [4]FestivalQuestDef{
	{Idx: 0, Title: "点亮星灯", Desc: "完成节日签到或领取一次节日星辉赐福", Target: 1, Tokens: 30, SeasonXP: 120, RewardGold: 60},
	{Idx: 1, Title: "星辉巡游", Desc: "参与并完成 1 次大世界事件", Target: 1, Tokens: 45, SeasonXP: 180, RewardGold: 100},
	{Idx: 2, Title: "庆典匠艺", Desc: "在专业工坊累计完成 2 次采集或制造", Target: 2, Tokens: 35, SeasonXP: 150, RewardGold: 80},
	{Idx: 3, Title: "群星同游", Desc: "击败 3 名敌人或赢得 1 场战斗宠物对战", Target: 3, Tokens: 50, SeasonXP: 200, RewardGold: 120},
}

// FestivalShopItemDef describes one Festival Token exchange shop offer.
type FestivalShopItemDef struct {
	Idx       uint8
	Name      string
	Desc      string
	CostToken int
	Crystals  int
	Shards    int
	Gold      int
	ItemID    string
	ItemCnt   int
}

// FestivalShopCatalog lists the 4 Festival Token exchange items.
var FestivalShopCatalog = [4]FestivalShopItemDef{
	{Idx: 0, Name: "星辉结晶礼袋", Desc: "立即获得 160 枚星辉结晶（可祈愿 1 次）", CostToken: 35, Crystals: 160},
	{Idx: 1, Name: "以太强化碎片箱", Desc: "立即获得 8 枚以太碎片用于强化与锻造", CostToken: 40, Shards: 8},
	{Idx: 2, Name: "星焰庆典烤串 ×3", Desc: "获得 3 份星焰风味烤串（+6%暴击/+10%移速）", CostToken: 25, ItemID: "cooked-skewers", ItemCnt: 3},
	{Idx: 3, Name: "星光精华宝盒", Desc: "获得 3 份星光精华与 150 金币", CostToken: 50, Gold: 150, ItemID: "starlight-essence", ItemCnt: 3},
}

// WorldEventDef defines one live open-world dynamic event in Windrise Continent.
type WorldEventDef struct {
	Idx          uint8
	Name         string
	Location     string
	Desc         string
	X, Z         float32
	Radius       float32
	Goal         uint16
	DurationSec  uint16
	ColorRGB     uint32
	RewardGold   int
	RewardShards int
	RewardTokens int
	SeasonXP     int
	SeasonRating int
}

// WorldEventCatalog lists the 3 overworld World Events rotating across Windrise Continent.
var WorldEventCatalog = [3]WorldEventDef{
	{
		Idx: 0, Name: "星陨碎片降临", Location: "风起草原东侧",
		Desc: "璀璨星陨降落风起草原，靠近光柱按 E 净化或击退周边魔物收集 3 枚星陨核心",
		X:    26, Z: -6, Radius: 14.0, Goal: 3, DurationSec: 180, ColorRGB: 0xf59e0b,
		RewardGold: 160, RewardShards: 4, RewardTokens: 35, SeasonXP: 180, SeasonRating: 45,
	},
	{
		Idx: 1, Name: "深渊裂隙入侵", Location: "古代遗迹广场",
		Desc: "深渊空间裂隙在古代遗迹撕开，携手封印裂隙或击破入侵魔物达成 5 点稳定度",
		X:    36, Z: 18, Radius: 15.0, Goal: 5, DurationSec: 210, ColorRGB: 0xa855f7,
		RewardGold: 200, RewardShards: 5, RewardTokens: 45, SeasonXP: 220, SeasonRating: 55,
	},
	{
		Idx: 2, Name: "风龙古卫唤醒", Location: "风起高崖祭坛",
		Desc: "沉睡的古代风卫在高崖苏醒，前往祭坛共鸣并迎击强敌达成 5 点压制进度",
		X:    -32, Z: -20, Radius: 15.0, Goal: 5, DurationSec: 240, ColorRGB: 0x06b6d4,
		RewardGold: 240, RewardShards: 6, RewardTokens: 55, SeasonXP: 260, SeasonRating: 65,
	},
}

// SeasonPassTierDef describes one Season Pass level reward (Lv.1..Lv.10).
type SeasonPassTierDef struct {
	Level    uint8 // 1..10
	Label    string
	Gold     int
	Shards   int
	Crystals int
	Tokens   int
	ItemID   string
	ItemCnt  int
}

// SeasonPassCatalog lists all 10 Season Pass tiers for S1「星穹纪元」.
var SeasonPassCatalog = [SeasonMaxLevel]SeasonPassTierDef{
	{Level: 1, Label: "120 金币 + 2 星辉", Gold: 120, Shards: 2},
	{Level: 2, Label: "160 星辉结晶", Crystals: 160},
	{Level: 3, Label: "以太碎片 ×4 + 25 徽章", Shards: 4, Tokens: 25},
	{Level: 4, Label: "狂战合剂 ×2 + 180G", Gold: 180, ItemID: "elixir-fury", ItemCnt: 2},
	{Level: 5, Label: "240 星辉结晶 + 5 星辉", Crystals: 240, Shards: 5},
	{Level: 6, Label: "星光精华 ×3 + 35 徽章", Tokens: 35, ItemID: "starlight-essence", ItemCnt: 3},
	{Level: 7, Label: "260 金币 + 6 星辉", Gold: 260, Shards: 6},
	{Level: 8, Label: "320 星辉结晶", Crystals: 320},
	{Level: 9, Label: "星铁磨刀石 ×3 + 8 星辉", Shards: 8, ItemID: "whetstone-star", ItemCnt: 3},
	{Level: 10, Label: "巅峰礼盒: 500G + 320 结晶 + 12 星辉", Gold: 500, Crystals: 320, Shards: 12},
}

// SeasonChallengeDef describes one Season Campaign milestone challenge.
type SeasonChallengeDef struct {
	Idx          uint8
	Title        string
	Desc         string
	Target       uint16
	SeasonXP     int
	SeasonRating int
	RewardGold   int
}

// SeasonChallengeCatalog lists the 4 Season Challenges.
var SeasonChallengeCatalog = [4]SeasonChallengeDef{
	{Idx: 0, Title: "世界守望者", Desc: "累计完成 1 次大世界动态事件", Target: 1, SeasonXP: 240, SeasonRating: 60, RewardGold: 120},
	{Idx: 1, Title: "星穹先锋", Desc: "累计击败 5 名敌人或通关 1 次副本", Target: 5, SeasonXP: 240, SeasonRating: 60, RewardGold: 120},
	{Idx: 2, Title: "百业兴盛", Desc: "在专业工坊累计采集或制造达 3 次", Target: 3, SeasonXP: 220, SeasonRating: 50, RewardGold: 100},
	{Idx: 3, Title: "荣光见证", Desc: "累计达成 2 项成就或赢得 1 场宠物对战", Target: 2, SeasonXP: 260, SeasonRating: 70, RewardGold: 140},
}

// SeasonRank returns the player's current Season Rank tier name and next threshold.
func SeasonRank(rating int) (rank string, nextThreshold int) {
	switch {
	case rating >= 600:
		return "星穹宗师", 600
	case rating >= 400:
		return "星钻星阶", 600
	case rating >= 240:
		return "黄金星阶", 400
	case rating >= 100:
		return "白银星阶", 240
	default:
		return "青铜星阶", 100
	}
}

// EventState persists Festival check-ins, Festival Tokens, World Event completions,
// and Season Pass level/XP/rating/claims.
type EventState struct {
	Initialized                bool   `json:"initialized"`
	FestivalID                 uint8  `json:"festivalId,omitempty"`
	CheckInDays                uint8  `json:"checkInDays,omitempty"`
	CheckInDate                string `json:"checkInDate,omitempty"`
	FestivalBlessed            bool   `json:"festivalBlessed,omitempty"`
	FestivalTokens             int    `json:"festivalTokens,omitempty"`
	FestQuestClaimedMask       uint8  `json:"festQuestClaimedMask,omitempty"`
	WorldEventsCompleted       int    `json:"worldEventsCompleted,omitempty"`
	WorldEventRewardReady      bool   `json:"worldEventRewardReady,omitempty"`
	PendingWorldEventIdx       uint8  `json:"pendingWorldEventIdx,omitempty"`
	SeasonLevel                uint8  `json:"seasonLevel,omitempty"`
	SeasonXP                   int    `json:"seasonXp,omitempty"`
	SeasonRating               int    `json:"seasonRating,omitempty"`
	SeasonPassClaimedMask      uint16 `json:"seasonPassClaimedMask,omitempty"`
	SeasonChallengeClaimedMask uint8  `json:"seasonChallengeClaimedMask,omitempty"`
	// FestivalWindow keys the data.Festivals occurrence (window id @ opening date) the festival fields above belong to; empty on saves from before festivals were scheduled.
	FestivalWindow string `json:"festivalWindow,omitempty"`
}

// ErrNoFestival is returned by festival claims while no festival window is open on the server clock.
var ErrNoFestival = errors.New("当前没有进行中的节日活动，节日奖励将在下一期节日开启后发放")

// FestivalWindowAt reports the festival window open at now on the server clock, with its exact start and end.
func FestivalWindowAt(now time.Time) (w data.FestivalWindow, start, end time.Time, ok bool) {
	return data.Festivals().Active(now)
}

// SyncFestivalWindow moves the festival state onto the window open at now and reports whether one is open. Entering a new occurrence switches FestivalID to it and starts a fresh check-in track, quest board and blessing, so whatever the previous window left unclaimed lapses with it. A legacy save with no window key adopts the open window and keeps its progress.
func (p *Profile) SyncFestivalWindow(now time.Time) bool {
	p.EnsureEventsInitialized()
	w, start, _, ok := FestivalWindowAt(now)
	if !ok {
		return false
	}
	key := w.ID + "@" + start.Format("2006-01-02")
	if p.Events.FestivalWindow != key {
		if p.Events.FestivalWindow != "" {
			p.Events.CheckInDays = 0
			p.Events.CheckInDate = ""
			p.Events.FestivalBlessed = false
			p.Events.FestQuestClaimedMask = 0
		}
		p.Events.FestivalWindow = key
	}
	p.Events.FestivalID = w.Festival
	return true
}

// EnsureEventsInitialized initializes default Season Lv.1 state on new or legacy saves.
func (p *Profile) EnsureEventsInitialized() {
	if p.Events.Initialized {
		if p.Events.SeasonLevel < 1 {
			p.Events.SeasonLevel = 1
		}
		if int(p.Events.FestivalID) >= len(FestivalCatalog) {
			p.Events.FestivalID = 0
		}
		return
	}
	p.Events = EventState{
		Initialized: true,
		FestivalID:  0,
		SeasonLevel: 1,
	}
}

// AddSeasonXP grants Season Pass XP, advancing SeasonLevel up to SeasonMaxLevel
// and adding bonus Season Rating per level gained.
func (p *Profile) AddSeasonXP(amount int) (newLevel uint8, leveled bool) {
	p.EnsureEventsInitialized()
	if amount <= 0 {
		return p.Events.SeasonLevel, false
	}
	p.Events.SeasonXP += amount
	for p.Events.SeasonLevel < SeasonMaxLevel && p.Events.SeasonXP >= SeasonXPPerLevel {
		p.Events.SeasonXP -= SeasonXPPerLevel
		p.Events.SeasonLevel++
		p.Events.SeasonRating += 30
		leveled = true
	}
	if p.Events.SeasonLevel >= SeasonMaxLevel && p.Events.SeasonXP > SeasonXPPerLevel {
		p.Events.SeasonXP = SeasonXPPerLevel
	}
	return p.Events.SeasonLevel, leveled
}

// ClaimFestivalCheckIn claims the next day's 7-day Festival check-in reward.
func (p *Profile) ClaimFestivalCheckIn(now time.Time) (FestivalCheckInDay, error) {
	p.EnsureEventsInitialized()
	p.EnsureEconomyInitialized()
	if !p.SyncFestivalWindow(now) {
		return FestivalCheckInDay{}, ErrNoFestival
	}
	today := now.UTC().Format("2006-01-02")
	if p.Events.CheckInDate == today && p.Events.CheckInDays > 0 {
		return FestivalCheckInDay{}, fmt.Errorf("今日已完成节日签到，明天再来领取下一日好礼")
	}
	if p.Events.CheckInDays >= 7 {
		return FestivalCheckInDay{}, fmt.Errorf("本期 7 日节日签到好礼已全部领取")
	}
	dayDef := FestivalCheckInRewards[p.Events.CheckInDays]
	p.Events.CheckInDays++
	p.Events.CheckInDate = today
	if dayDef.Gold > 0 {
		p.creditGold(dayDef.Gold)
		p.Achievements.Stats.TotalGoldEarned += uint64(dayDef.Gold)
	}
	if dayDef.Crystals > 0 {
		p.creditCurrency(CurrencyCrystals, dayDef.Crystals)
	}
	if dayDef.Shards > 0 {
		p.grantItem("aether-shard", dayDef.Shards, "节日签到", "节日签到奖励补发")
	}
	if dayDef.Tokens > 0 {
		p.creditCurrency(CurrencyFestivalTokens, dayDef.Tokens)
	}
	if dayDef.ItemID != "" && dayDef.ItemCnt > 0 {
		p.grantItem(dayDef.ItemID, dayDef.ItemCnt, "节日签到", "节日签到奖励补发")
	}
	p.AddSeasonXP(100)
	p.EvaluateAchievements()
	return dayDef, nil
}

// MarkFestivalBlessed records that the player received the blessing of the festival open at now; it fails with ErrNoFestival outside every festival window.
func (p *Profile) MarkFestivalBlessed(now time.Time) error {
	if !p.SyncFestivalWindow(now) {
		return ErrNoFestival
	}
	p.Events.FestivalBlessed = true
	return nil
}

// SwitchFestivalTheme answers a request to celebrate festival id at now. The celebrated festival follows the data/events.yaml schedule, so the request only succeeds for the festival already open; otherwise the error names the festival that is running and when it ends.
func (p *Profile) SwitchFestivalTheme(now time.Time, id uint8) (FestivalDef, error) {
	if int(id) >= len(FestivalCatalog) {
		return FestivalDef{}, fmt.Errorf("无效节日主题")
	}
	if !p.SyncFestivalWindow(now) {
		return FestivalDef{}, ErrNoFestival
	}
	if p.Events.FestivalID != id {
		_, _, end, _ := FestivalWindowAt(now)
		cur := FestivalCatalog[p.Events.FestivalID]
		return FestivalDef{}, fmt.Errorf("节日按服务器日程轮换：当前为【%s】，持续至 %s (UTC)", cur.Name, end.Format("01-02"))
	}
	return FestivalCatalog[id], nil
}

func (p *Profile) festivalQuestProgress(idx uint8) uint16 {
	p.EnsureEventsInitialized()
	p.EnsureProfessionsInitialized()
	p.EnsurePetsInitialized()
	p.EnsureAchievementsInitialized()
	switch idx {
	case 0: // 点亮星灯: check-in or blessing
		if p.Events.CheckInDays > 0 || p.Events.FestivalBlessed {
			return 1
		}
		return 0
	case 1: // 星辉巡游: complete 1 world event
		return uint16(min(p.Events.WorldEventsCompleted, 65535))
	case 2: // 庆典匠艺: gather + craft >= 2
		return uint16(min(p.Professions.TotalGathered+p.Professions.TotalCrafted, 65535))
	case 3: // 群星同游: kills >= 3 or pet duel win >= 1
		if p.Pets.DuelWins >= 1 {
			return 3
		}
		return uint16(min(p.Achievements.Stats.TotalKills, 65535))
	default:
		return 0
	}
}

// FestivalEventWindow describes the festival schedule at now for the ExtTagEventWindow profile field: the open window, or the next one when none is open.
func FestivalEventWindow(now time.Time) (protocol.EventWindow, bool) {
	w, start, end, ok := FestivalWindowAt(now)
	active := ok
	if !ok {
		if w, start, end, ok = data.Festivals().Next(now); !ok {
			return protocol.EventWindow{}, false
		}
	}
	return protocol.EventWindow{ServerNow: now.Unix(), Start: start.Unix(), End: end.Unix(), Festival: w.Festival, Active: active}, true
}

// ClaimFestivalQuest claims the token, Gold, and Season XP reward for Festival Quest idx (0..3) of the festival open at now.
func (p *Profile) ClaimFestivalQuest(now time.Time, idx uint8) (FestivalQuestDef, error) {
	p.EnsureEventsInitialized()
	if int(idx) >= len(FestivalQuestCatalog) {
		return FestivalQuestDef{}, fmt.Errorf("无效节日任务")
	}
	if !p.SyncFestivalWindow(now) {
		return FestivalQuestDef{}, ErrNoFestival
	}
	def := FestivalQuestCatalog[idx]
	bit := uint8(1 << idx)
	if p.Events.FestQuestClaimedMask&bit != 0 {
		return def, fmt.Errorf("节日任务【%s】奖励已领取", def.Title)
	}
	if p.festivalQuestProgress(idx) < def.Target {
		return def, fmt.Errorf("节日任务【%s】尚未达成目标", def.Title)
	}
	p.Events.FestQuestClaimedMask |= bit
	p.creditCurrency(CurrencyFestivalTokens, def.Tokens)
	p.creditGold(def.RewardGold)
	p.Achievements.Stats.TotalGoldEarned += uint64(def.RewardGold)
	p.AddSeasonXP(def.SeasonXP)
	p.EvaluateAchievements()
	return def, nil
}

// BuyFestivalShopItem spends Festival Tokens to purchase FestivalShopCatalog[idx]; the festival shop only trades while a festival window is open at now.
func (p *Profile) BuyFestivalShopItem(now time.Time, idx uint8) (FestivalShopItemDef, error) {
	p.EnsureEventsInitialized()
	p.EnsureEconomyInitialized()
	if int(idx) >= len(FestivalShopCatalog) {
		return FestivalShopItemDef{}, fmt.Errorf("无效兑换商品")
	}
	if !p.SyncFestivalWindow(now) {
		return FestivalShopItemDef{}, ErrNoFestival
	}
	def := FestivalShopCatalog[idx]
	if p.Events.FestivalTokens < def.CostToken {
		return def, fmt.Errorf("节日徽章不足（需要 %d，当前 %d）", def.CostToken, p.Events.FestivalTokens)
	}
	p.Events.FestivalTokens -= def.CostToken
	if def.Crystals > 0 {
		p.creditCurrency(CurrencyCrystals, def.Crystals)
	}
	if def.Shards > 0 {
		p.grantItem("aether-shard", def.Shards, "节日商店", "节日商店兑换补发")
	}
	if def.Gold > 0 {
		p.creditGold(def.Gold)
		p.Achievements.Stats.TotalGoldEarned += uint64(def.Gold)
	}
	if def.ItemID != "" && def.ItemCnt > 0 {
		p.grantItem(def.ItemID, def.ItemCnt, "节日商店", "节日商店兑换补发")
	}
	p.EvaluateAchievements()
	return def, nil
}

// RecordWorldEventCompletion credits one completed World Event and readies its reward chest.
func (p *Profile) RecordWorldEventCompletion(eventIdx uint8) {
	p.EnsureEventsInitialized()
	if int(eventIdx) >= len(WorldEventCatalog) {
		eventIdx = 0
	}
	p.Events.WorldEventsCompleted++
	p.Events.WorldEventRewardReady = true
	p.Events.PendingWorldEventIdx = eventIdx
	p.MarkBiomeVisited(world.BiomeAt(WorldEventCatalog[eventIdx].X, WorldEventCatalog[eventIdx].Z).ID)
}

// ClaimWorldEventReward claims the Gold, Shards, Festival Tokens, Season XP, and Season Rating
// from the most recently completed World Event.
func (p *Profile) ClaimWorldEventReward() (WorldEventDef, error) {
	p.EnsureEventsInitialized()
	if !p.Events.WorldEventRewardReady {
		return WorldEventDef{}, fmt.Errorf("当前没有可领取的世界事件宝箱")
	}
	idx := p.Events.PendingWorldEventIdx
	if int(idx) >= len(WorldEventCatalog) {
		idx = 0
	}
	def := WorldEventCatalog[idx]
	p.Events.WorldEventRewardReady = false
	p.creditGold(def.RewardGold)
	p.Achievements.Stats.TotalGoldEarned += uint64(def.RewardGold)
	p.grantItem("aether-shard", def.RewardShards, "世界事件", "世界事件奖励补发")
	p.creditCurrency(CurrencyFestivalTokens, def.RewardTokens)
	p.Events.SeasonRating += def.SeasonRating
	p.AddSeasonXP(def.SeasonXP)
	p.EvaluateAchievements()
	return def, nil
}

// ClaimSeasonPassTier claims the reward for Season Pass tierIdx (0..9 -> Lv.1..Lv.10).
func (p *Profile) ClaimSeasonPassTier(tierIdx uint8) (SeasonPassTierDef, error) {
	p.EnsureEventsInitialized()
	p.EnsureEconomyInitialized()
	if int(tierIdx) >= len(SeasonPassCatalog) {
		return SeasonPassTierDef{}, fmt.Errorf("无效赛季通行证等级")
	}
	def := SeasonPassCatalog[tierIdx]
	if p.Events.SeasonLevel < def.Level {
		return def, fmt.Errorf("需达到赛季 Lv.%d 才可领取该阶奖励", def.Level)
	}
	bit := uint16(1) << tierIdx
	if p.Events.SeasonPassClaimedMask&bit != 0 {
		return def, fmt.Errorf("赛季 Lv.%d 奖励已领取", def.Level)
	}
	p.Events.SeasonPassClaimedMask |= bit
	if def.Gold > 0 {
		p.creditGold(def.Gold)
		p.Achievements.Stats.TotalGoldEarned += uint64(def.Gold)
	}
	if def.Crystals > 0 {
		p.creditCurrency(CurrencyCrystals, def.Crystals)
	}
	if def.Shards > 0 {
		p.grantItem("aether-shard", def.Shards, "星穹纪元通行证", "通行证奖励补发")
	}
	if def.Tokens > 0 {
		p.creditCurrency(CurrencyFestivalTokens, def.Tokens)
	}
	if def.ItemID != "" && def.ItemCnt > 0 {
		p.grantItem(def.ItemID, def.ItemCnt, "星穹纪元通行证", "通行证奖励补发")
	}
	p.EvaluateAchievements()
	return def, nil
}

// ClaimAllSeasonPassTiers claims every unlocked, unclaimed Season Pass reward tier.
func (p *Profile) ClaimAllSeasonPassTiers() (count int) {
	p.EnsureEventsInitialized()
	for i := range SeasonPassCatalog {
		if p.Events.SeasonLevel >= SeasonPassCatalog[i].Level && p.Events.SeasonPassClaimedMask&(1<<uint(i)) == 0 {
			if _, err := p.ClaimSeasonPassTier(uint8(i)); err == nil {
				count++
			}
		}
	}
	return count
}

func (p *Profile) seasonChallengeProgress(idx uint8) uint16 {
	p.EnsureEventsInitialized()
	p.EnsureProfessionsInitialized()
	p.EnsurePetsInitialized()
	p.EnsureAchievementsInitialized()
	switch idx {
	case 0: // 世界守望者
		return uint16(min(p.Events.WorldEventsCompleted, 65535))
	case 1: // 星穹先锋: 5 kills or 1 dungeon clear
		if p.Clears >= 1 || p.Achievements.Stats.BossKills >= 1 {
			return 5
		}
		return uint16(min(p.Achievements.Stats.TotalKills, 65535))
	case 2: // 百业兴盛: 3 gathers or crafts
		return uint16(min(p.Professions.TotalGathered+p.Professions.TotalCrafted, 65535))
	case 3: // 荣光见证: 2 achievements or 1 pet duel win
		if p.Pets.DuelWins >= 1 {
			return 2
		}
		return uint16(bits.OnesCount64(p.Achievements.CompletedMask))
	default:
		return 0
	}
}

// ClaimSeasonChallenge claims Season XP, Season Rating, and Gold for Season Challenge idx (0..3).
func (p *Profile) ClaimSeasonChallenge(idx uint8) (SeasonChallengeDef, error) {
	p.EnsureEventsInitialized()
	if int(idx) >= len(SeasonChallengeCatalog) {
		return SeasonChallengeDef{}, fmt.Errorf("无效赛季挑战")
	}
	def := SeasonChallengeCatalog[idx]
	bit := uint8(1 << idx)
	if p.Events.SeasonChallengeClaimedMask&bit != 0 {
		return def, fmt.Errorf("赛季挑战【%s】奖励已领取", def.Title)
	}
	if p.seasonChallengeProgress(idx) < def.Target {
		return def, fmt.Errorf("赛季挑战【%s】尚未达成", def.Title)
	}
	p.Events.SeasonChallengeClaimedMask |= bit
	p.Events.SeasonRating += def.SeasonRating
	p.creditGold(def.RewardGold)
	p.Achievements.Stats.TotalGoldEarned += uint64(def.RewardGold)
	p.AddSeasonXP(def.SeasonXP)
	p.EvaluateAchievements()
	return def, nil
}

// EventSystemView builds the replicated wire view for ProfileUpdate.Events.
func (p *Profile) EventSystemView(now time.Time) *protocol.EventSystemView {
	p.SyncFestivalWindow(now)
	today := now.UTC().Format("2006-01-02")
	v := &protocol.EventSystemView{
		FestivalID:                 p.Events.FestivalID,
		CheckInDays:                p.Events.CheckInDays,
		CheckInClaimedToday:        p.Events.CheckInDate == today && p.Events.CheckInDays > 0,
		FestivalTokens:             uint32(max(0, p.Events.FestivalTokens)),
		FestQuestClaimedMask:       p.Events.FestQuestClaimedMask,
		WorldEventsCompleted:       uint16(min(max(0, p.Events.WorldEventsCompleted), 65535)),
		WorldEventRewardReady:      p.Events.WorldEventRewardReady,
		SeasonLevel:                p.Events.SeasonLevel,
		SeasonXP:                   uint16(min(max(0, p.Events.SeasonXP), 65535)),
		SeasonRating:               uint16(min(max(0, p.Events.SeasonRating), 65535)),
		SeasonPassClaimedMask:      p.Events.SeasonPassClaimedMask,
		SeasonChallengeClaimedMask: p.Events.SeasonChallengeClaimedMask,
	}
	for i := range 4 {
		v.FestQuestProg[i] = p.festivalQuestProgress(uint8(i))
		v.SeasonChallengeProg[i] = p.seasonChallengeProgress(uint8(i))
	}
	return v
}
