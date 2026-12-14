package progression

import (
	"fmt"
	"strings"
	"time"
)

// Report statuses (ReportRecord.Status).
const (
	ReportOpen      = "open"
	ReportUpheld    = "upheld"
	ReportDismissed = "dismissed"
)

// ReportChatLine is one chat line the server logged for a player, as captured into a report.
type ReportChatLine struct {
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	To      string    `json:"to,omitempty"`
	Text    string    `json:"text"`
}

// ReportRecord is one player report: who reported whom, for what category (protocol.ReportCategoryKey), the reporter's note, and the last chat lines the server logged for the reported player when the report was filed.
type ReportRecord struct {
	ID         uint32           `json:"id"`
	CreatedAt  time.Time        `json:"createdAt"`
	Reporter   string           `json:"reporter"`
	Target     string           `json:"target"`
	Category   string           `json:"category"`
	Note       string           `json:"note,omitempty"`
	ChatLog    []ReportChatLine `json:"chatLog"`
	Status     string           `json:"status"`
	ResolvedBy string           `json:"resolvedBy,omitempty"`
	ResolvedAt time.Time        `json:"resolvedAt,omitzero"`
	Resolution string           `json:"resolution,omitempty"`
}

// ReportStore persists player reports.
type ReportStore interface {
	// SaveReport inserts r, or replaces the stored report with the same ID.
	SaveReport(r ReportRecord) error
	// ListReports returns up to limit reports with the given status (every report when status is ""), newest (highest ID) first, skipping offset, and how many reports have that status.
	ListReports(status string, offset, limit int) ([]ReportRecord, int, error)
	// LoadReport returns the stored report id, and whether it exists.
	LoadReport(id uint32) (ReportRecord, bool, error)
}

// SettingsStore persists small named server settings (JSON values) such as the message of the day.
type SettingsStore interface {
	LoadSetting(name string) (value []byte, found bool, err error)
	SaveSetting(name string, value []byte) error
}

// MallPackDef defines one Crystal Mall featured bundle pack with purchase limit.
type MallPackDef struct {
	Idx         uint8
	Name        string
	Tag         string
	Desc        string
	CrystalCost int
	Gold        int
	Shards      int
	BonusCryst  int
	ItemID      string
	ItemCnt     int
	Item2ID     string
	Item2Cnt    int
	ColorRGB    uint32
}

// MallPackCatalog lists all 6 official Crystal Mall bundle packs (each limited 1x per character).
var MallPackCatalog = [6]MallPackDef{
	{
		Idx: 0, Name: "新手星辉特惠包", Tag: "3折限购",
		Desc:        "立得 300 金币 + 6 以太碎片 + 狂战合剂 ×2",
		CrystalCost: 120, Gold: 300, Shards: 6, ItemID: "elixir-fury", ItemCnt: 2, ColorRGB: 0x0ea5e9,
	},
	{
		Idx: 1, Name: "秘境开荒战备箱", Tag: "团本热销",
		Desc:        "立得 400 金币 + 星辉盛宴 ×3 + 生命药水 ×5",
		CrystalCost: 240, Gold: 400, ItemID: "feast-starlight", ItemCnt: 3, Item2ID: "health-potion", Item2Cnt: 5, ColorRGB: 0x16a34a,
	},
	{
		Idx: 2, Name: "宗师匠心材料包", Tag: "专业精选",
		Desc:        "立得 8 以太碎片 + 星光精华 ×4 + 星铁磨刀石 ×3",
		CrystalCost: 280, Shards: 8, ItemID: "starlight-essence", ItemCnt: 4, Item2ID: "whetstone-star", Item2Cnt: 3, ColorRGB: 0xd97706,
	},
	{
		Idx: 3, Name: "月卡·星辉祝福凭证", Tag: "超值返利",
		Desc:        "消耗 300 结晶立返 360 星辉结晶 + 500 金币",
		CrystalCost: 300, Gold: 500, BonusCryst: 360, ColorRGB: 0x7c3aed,
	},
	{
		Idx: 4, Name: "星辉强化特惠箱", Tag: "强化必备",
		Desc:        "立得 15 以太碎片 + 600 金币 + 星光精华 ×3",
		CrystalCost: 360, Gold: 600, Shards: 15, ItemID: "starlight-essence", ItemCnt: 3, ColorRGB: 0xeab308,
	},
	{
		Idx: 5, Name: "传说幻光典藏箱", Tag: "赛季限定",
		Desc:        "立得 24 以太碎片 + 1200 金币 + 星光精华 ×6 + 狂战合剂 ×4",
		CrystalCost: 680, Gold: 1200, Shards: 24, ItemID: "starlight-essence", ItemCnt: 6, Item2ID: "elixir-fury", Item2Cnt: 4, ColorRGB: 0xdb2777,
	},
}

// GiftCodeDef describes one official redeemable Live-Ops gift code.
type GiftCodeDef struct {
	Idx      uint8
	Code     string
	Title    string
	Desc     string
	Crystals int
	Gold     int
	Shards   int
	ItemID   string
	ItemCnt  int
}

// GiftCodeCatalog lists all 4 official gift codes redeemable once per character.
var GiftCodeCatalog = [4]GiftCodeDef{
	{Idx: 0, Code: "AETHER2026", Title: "公测庆典礼包码", Desc: "+300 星辉结晶 · +200 金币", Crystals: 300, Gold: 200},
	{Idx: 1, Code: "STARFALL888", Title: "星落之夜福利码", Desc: "+6 以太碎片 · +300 金币", Gold: 300, Shards: 6},
	{Idx: 2, Code: "GUILDVIP", Title: "公会先锋补给码", Desc: "+3 星光精华 · +200 金币", Gold: 200, ItemID: "starlight-essence", ItemCnt: 3},
	{Idx: 3, Code: "WELCOME666", Title: "新手启程礼包码", Desc: "+200 星辉结晶 · 狂战合剂 ×2", Crystals: 200, ItemID: "elixir-fury", ItemCnt: 2},
}

// OpsState persists per-character Mall pack purchases, gift code redemptions,
// and moderation flags (Muted / Banned).
type OpsState struct {
	MallBoughtMask   uint16 `json:"mallBoughtMask,omitempty"`
	GiftRedeemedMask uint8  `json:"giftRedeemedMask,omitempty"`
	Muted            bool   `json:"muted,omitempty"`
	Banned           bool   `json:"banned,omitempty"`
	BanReason        string `json:"banReason,omitempty"`
}

// BuyMallPack purchases MallPackCatalog[idx] using Crystals with 1x purchase limit.
func (p *Profile) BuyMallPack(idx uint8) (MallPackDef, error) {
	p.EnsureEconomyInitialized()
	if int(idx) >= len(MallPackCatalog) {
		return MallPackDef{}, fmt.Errorf("无效商城礼包编号")
	}
	def := MallPackCatalog[idx]
	bit := uint16(1) << idx
	if p.Ops.MallBoughtMask&bit != 0 {
		return def, fmt.Errorf("礼包【%s】已达本角色限购上限", def.Name)
	}
	if err := p.SpendCrystals(def.CrystalCost); err != nil {
		return def, fmt.Errorf("星辉结晶不足（需 %d 枚，当前 %d 枚）", def.CrystalCost, p.Economy.Crystals)
	}
	p.Ops.MallBoughtMask |= bit
	if def.BonusCryst > 0 {
		p.creditCurrency(CurrencyCrystals, def.BonusCryst)
	}
	if def.Gold > 0 {
		p.creditGold(def.Gold)
		p.Achievements.Stats.TotalGoldEarned += uint64(def.Gold)
	}
	if def.Shards > 0 {
		p.grantItem("aether-shard", def.Shards, "星辉商城", "商城礼包补发")
	}
	if def.ItemID != "" && def.ItemCnt > 0 {
		p.grantItem(def.ItemID, def.ItemCnt, "星辉商城", "商城礼包补发")
	}
	if def.Item2ID != "" && def.Item2Cnt > 0 {
		p.grantItem(def.Item2ID, def.Item2Cnt, "星辉商城", "商城礼包补发")
	}
	p.AddSeasonXP(120)
	p.EvaluateAchievements()
	return def, nil
}

// RedeemGiftCodeByIndex redeems GiftCodeCatalog[idx] once per character.
func (p *Profile) RedeemGiftCodeByIndex(idx uint8) (GiftCodeDef, error) {
	p.EnsureEconomyInitialized()
	if int(idx) >= len(GiftCodeCatalog) {
		return GiftCodeDef{}, fmt.Errorf("无效礼包码")
	}
	def := GiftCodeCatalog[idx]
	bit := uint8(1) << idx
	if p.Ops.GiftRedeemedMask&bit != 0 {
		return def, fmt.Errorf("礼包码 %s 已兑换过，每个角色限领一次", def.Code)
	}
	p.Ops.GiftRedeemedMask |= bit
	if def.Crystals > 0 {
		p.creditCurrency(CurrencyCrystals, def.Crystals)
	}
	if def.Gold > 0 {
		p.creditGold(def.Gold)
		p.Achievements.Stats.TotalGoldEarned += uint64(def.Gold)
	}
	if def.Shards > 0 {
		p.grantItem("aether-shard", def.Shards, "礼包码兑换", "礼包码奖励补发")
	}
	if def.ItemID != "" && def.ItemCnt > 0 {
		p.grantItem(def.ItemID, def.ItemCnt, "礼包码兑换", "礼包码奖励补发")
	}
	p.EvaluateAchievements()
	return def, nil
}

// RedeemGiftCode matches code case-insensitively against GiftCodeCatalog and redeems it.
func (p *Profile) RedeemGiftCode(code string) (GiftCodeDef, error) {
	clean := strings.ToUpper(strings.TrimSpace(code))
	for _, def := range GiftCodeCatalog {
		if def.Code == clean {
			return p.RedeemGiftCodeByIndex(def.Idx)
		}
	}
	return GiftCodeDef{}, fmt.Errorf("无效或已过期的礼包码：%s", code)
}
