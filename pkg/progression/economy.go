package progression

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/random"
)

const (
	DefaultStartCrystals = 2400
	DefaultStartValor    = 120
	DefaultStartHonor    = 80
	MailPostageGold      = 5
	AuctionFeePct        = 5
	// MaxMailOverflow caps the persisted MailOverflow queue so no sender can grow a character's save without bound.
	MaxMailOverflow = 200
	// QuickMailGold is the gold a quick trader letter carries (postage is charged on top).
	QuickMailGold = 50
	// MaxDailyQuickMails caps quick trader letters (and their thank-you gifts) per character per UTC day.
	MaxDailyQuickMails uint8 = 3
)

// ErrMailQueueFull reports a letter refused because the visible mailbox and the MailOverflow queue are both full.
var ErrMailQueueFull = errors.New("邮箱与待收队列均已满，请先领取或删除邮件")

// CurrencyExchangeDef describes one authoritative currency conversion or supply exchange.
type CurrencyExchangeDef struct {
	ID          string
	Title       string
	Desc        string
	CostKind    string // "valor" | "honor" | "crystals" | "gold"
	CostAmount  int
	RewardKind  string // "gold" | "crystals" | "item" | "bundle"
	RewardItem  string
	RewardCount int
	ExtraItem   string
	ExtraCount  int
}

// CurrencyExchangeCatalog holds the 5 authoritative economy currency exchange offers.
var CurrencyExchangeCatalog = [5]CurrencyExchangeDef{
	{
		ID:          "valor-to-gold",
		Title:       "勇气点数 → 帝国金币袋",
		Desc:        "消耗 50 勇气点数兑换 120 金币",
		CostKind:    "valor",
		CostAmount:  50,
		RewardKind:  "gold",
		RewardCount: 120,
	},
	{
		ID:          "valor-to-shards",
		Title:       "勇气点数 → 以太碎片礼盒",
		Desc:        "消耗 40 勇气点数兑换 以太碎片 ×6（强化必备）",
		CostKind:    "valor",
		CostAmount:  40,
		RewardKind:  "item",
		RewardItem:  "aether-shard",
		RewardCount: 6,
	},
	{
		ID:          "honor-to-consumables",
		Title:       "荣誉徽章 → 战备药剂包",
		Desc:        "消耗 35 荣誉徽章兑换 狂怒药剂 ×2 + 强效生命药水 ×3",
		CostKind:    "honor",
		CostAmount:  35,
		RewardKind:  "bundle",
		RewardItem:  "elixir-fury",
		RewardCount: 2,
		ExtraItem:   "health-potion",
		ExtraCount:  3,
	},
	{
		ID:          "crystals-to-gold",
		Title:       "星辉结晶 → 金币兑换",
		Desc:        "消耗 100 星辉结晶兑换 150 金币",
		CostKind:    "crystals",
		CostAmount:  100,
		RewardKind:  "gold",
		RewardCount: 150,
	},
	{
		ID:          "gold-to-crystals",
		Title:       "金币 → 星辉结晶兑换",
		Desc:        "消耗 200 金币兑换 100 星辉结晶",
		CostKind:    "gold",
		CostAmount:  200,
		RewardKind:  "crystals",
		RewardCount: 100,
	},
}

// AuctionRecord is one persisted Auction House listing.
type AuctionRecord struct {
	ID            uint16 `json:"id"`
	ItemID        string `json:"itemId"`
	Count         uint16 `json:"count"`
	Seller        string `json:"seller"`
	Realm         string `json:"realm"`
	Bid           uint32 `json:"bid"`
	Buyout        uint32 `json:"buyout"`
	HighestBidder string `json:"highestBidder,omitempty"`
	HoursLeft     uint8  `json:"hoursLeft"`
	IsMine        bool   `json:"isMine,omitempty"`
}

// MailRecord is one persisted mailbox letter with optional currency/item/COD attachments.
type MailRecord struct {
	ID        uint16 `json:"id"`
	Sender    string `json:"sender"`
	Date      string `json:"date"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	Gold      uint32 `json:"gold,omitempty"`
	Crystals  uint16 `json:"crystals,omitempty"`
	ItemID    string `json:"itemId,omitempty"`
	ItemCount uint16 `json:"itemCount,omitempty"`
	CODGold   uint32 `json:"codGold,omitempty"`
	// ItemBound marks a soulbound item attachment (e.g. an overflowed BoP reward); claiming re-applies the bind.
	ItemBound bool `json:"itemBound,omitempty"`
	// SenderName is the sending character's name for player mail, used to pay COD proceeds and return unpaid COD items. Empty for system/NPC mail.
	SenderName string `json:"senderName,omitempty"`
	Read       bool   `json:"read,omitempty"`
	Claimed    bool   `json:"claimed,omitempty"`
}

// hasAttachment reports whether m still carries unclaimed currency or items.
func (m MailRecord) hasAttachment() bool {
	return !m.Claimed && (m.Gold > 0 || m.Crystals > 0 || (m.ItemID != "" && m.ItemCount > 0))
}

// EconomyState persists multi-currency balances, Auction House market state, and Mailbox.
type EconomyState struct {
	Initialized   bool            `json:"initialized"`
	Crystals      int             `json:"crystals"`
	Valor         int             `json:"valor"`
	Honor         int             `json:"honor"`
	WishPity5     uint8           `json:"wishPity5,omitempty"`
	WishPity4     uint8           `json:"wishPity4,omitempty"`
	NextAuctionID uint16          `json:"nextAuctionId"`
	NextMailID    uint16          `json:"nextMailId"`
	Auctions      []AuctionRecord `json:"auctions,omitempty"`
	Mails         []MailRecord    `json:"mails,omitempty"`
	// MailOverflow queues letters (oldest first) that arrived while every mailbox slot held unclaimed attachments; they move into Mails as slots free up.
	MailOverflow []MailRecord `json:"mailOverflow,omitempty"`
	// AuctionSeedDay is the UTC day key (DailyCycleKey) the NPC listings were last seeded; they restock at most once per UTC day and bought listings stay gone until then.
	AuctionSeedDay string `json:"auctionSeedDay,omitempty"`
	// QuickMailDay / QuickMailsToday count quick trader letters sent on that UTC day (capped at MaxDailyQuickMails).
	QuickMailDay    string `json:"quickMailDay,omitempty"`
	QuickMailsToday uint8  `json:"quickMailsToday,omitempty"`
}

func defaultSeedAuctions() []AuctionRecord {
	return []AuctionRecord{
		{ID: 1, ItemID: "dragonscale-gauntlets", Count: 1, Seller: "铁砧", Realm: "风鸣群岛", Bid: 240, Buyout: 320, HoursLeft: 12},
		{ID: 2, ItemID: "phoenix-ember-charm", Count: 1, Seller: "星语", Realm: "星陨之巅", Bid: 520, Buyout: 680, HoursLeft: 36},
		{ID: 3, ItemID: "crimson-signet", Count: 1, Seller: "霜刃", Realm: "龙脊雪域", Bid: 195, Buyout: 260, HoursLeft: 24},
		{ID: 4, ItemID: "windwing-cloak", Count: 1, Seller: "岚雀", Realm: "风鸣群岛", Bid: 105, Buyout: 140, HoursLeft: 18},
		{ID: 5, ItemID: "aether-shard", Count: 5, Seller: "白芷", Realm: "翡翠圣域", Bid: 55, Buyout: 75, HoursLeft: 6},
		{ID: 6, ItemID: "health-potion", Count: 5, Seller: "月见草", Realm: "翡翠圣域", Bid: 28, Buyout: 40, HoursLeft: 24},
		{ID: 7, ItemID: "mana-potion", Count: 5, Seller: "清露", Realm: "龙脊雪域", Bid: 28, Buyout: 40, HoursLeft: 24},
		{ID: 8, ItemID: "astral-greatsword", Count: 1, Seller: "刻晴", Realm: "星陨之巅", Bid: 330, Buyout: 420, HoursLeft: 8},
	}
}

func defaultSeedMails() []MailRecord {
	return []MailRecord{
		{
			ID:       1,
			Sender:   "系统",
			Date:     "12/11",
			Subject:  "3.2 版本更新维护补偿",
			Body:     "旅者您好，3.2 版本维护已完成，感谢您的耐心等待。附件为维护补偿，请及时领取。",
			Crystals: 300,
		},
		{
			ID:      2,
			Sender:  "拍卖行",
			Date:    "12/10",
			Subject: "出售成功：以太强化碎片 ×12",
			Body:    "你的跨服拍品已由风鸣群岛冒险者拍下，扣除 5% 手续费后所得金币见附件。",
			Gold:    240,
		},
		{
			ID:      3,
			Sender:  "公会 · 晨星守望",
			Date:    "12/11",
			Subject: "今晚 20:00 开荒星穹深渊圣殿",
			Body:    "集合石在晨曦港，请带好狂怒药剂、星光大餐和修理费，双坦请提前 10 分钟进组。",
		},
		{
			ID:      4,
			Sender:  "岚雀",
			Date:    "12/10",
			Subject: "周末一起刷潮汐神殿 M+？",
			Body:    "我手里有一把 +7 钥匙，你来当主坦的话掉落装备都优先让你~",
		},
		{
			ID:        5,
			Sender:    "铁砧-风鸣群岛",
			Date:      "12/11",
			Subject:   "【付费取件】以太碎片 ×4",
			Body:      "刚在星陨之巅挖到的以太碎片，按行会优惠价 50 金寄给你，付清即刻入包！",
			ItemID:    "aether-shard",
			ItemCount: 4,
			CODGold:   50,
		},
	}
}

func (p *Profile) initEconomyState() {
	p.Economy = EconomyState{
		Initialized:    true,
		Crystals:       DefaultStartCrystals,
		Valor:          DefaultStartValor,
		Honor:          DefaultStartHonor,
		NextAuctionID:  100,
		NextMailID:     100,
		Auctions:       p.seedAuctions(),
		Mails:          defaultSeedMails(),
		AuctionSeedDay: DailyCycleKey(time.Now()),
	}
}

// seedAuctions returns the NPC seed listings with each buyout lifted to at least 125% of the merchant buy-back price (plus 1), so buying a seeded listing and selling it to a vendor or the auction-house NPC buyer can never turn a profit.
func (p *Profile) seedAuctions() []AuctionRecord {
	seeds := defaultSeedAuctions()
	for i := range seeds {
		s := &seeds[i]
		vendor := uint32(ItemSellPrice(p.bundle, s.ItemID)) * uint32(s.Count)
		s.Buyout = max(s.Buyout, vendor+vendor/4+1)
		s.Bid = min(max(s.Bid, s.Buyout*7/10), s.Buyout-1)
	}
	return seeds
}

// npcAuctionBuyerPrice is the gross gold the auction-house NPC buyer pays for count of itemID: never above the merchant buy-back price nor the cheapest seeded NPC listing per unit, so after the AuctionFeePct cut and the listing deposit a buy-then-relist loop always loses gold.
func (p *Profile) npcAuctionBuyerPrice(itemID string, count int) int {
	unit := ItemSellPrice(p.bundle, itemID)
	for _, s := range p.seedAuctions() {
		if s.ItemID == itemID && s.Count > 0 {
			unit = min(unit, int(s.Buyout)/int(s.Count))
		}
	}
	return max(1, unit*max(1, count))
}

// EnsureEconomyInitialized backfills default economy balances, Auction House
// listings, and starter Mailbox for legacy profiles saved before economy existed.
func (p *Profile) EnsureEconomyInitialized() {
	if p.Economy.Initialized {
		if p.Economy.NextAuctionID < 100 {
			p.Economy.NextAuctionID = 100
		}
		if p.Economy.NextMailID < 100 {
			p.Economy.NextMailID = 100
		}
		return
	}
	p.initEconomyState()
}

func cloneEconomyState(src EconomyState) EconomyState {
	dst := src
	if len(src.Auctions) > 0 {
		dst.Auctions = make([]AuctionRecord, len(src.Auctions))
		copy(dst.Auctions, src.Auctions)
	} else {
		dst.Auctions = nil
	}
	if len(src.Mails) > 0 {
		dst.Mails = make([]MailRecord, len(src.Mails))
		copy(dst.Mails, src.Mails)
	} else {
		dst.Mails = nil
	}
	if len(src.MailOverflow) > 0 {
		dst.MailOverflow = make([]MailRecord, len(src.MailOverflow))
		copy(dst.MailOverflow, src.MailOverflow)
	} else {
		dst.MailOverflow = nil
	}
	return dst
}

// ItemMarketValue computes a fair Auction House / Player Trade baseline value in Gold.
func (p *Profile) ItemMarketValue(itemID string, count int) int {
	if count < 1 {
		count = 1
	}
	unit := ItemSellPrice(p.bundle, itemID)
	if unit < 6 {
		unit = 6
	}
	return unit * count * 2
}

// GrantDungeonCurrencies awards Valor Points and Honor Marks upon Dungeon/Raid clears.
func (p *Profile) GrantDungeonCurrencies(diff uint8, isRaid bool) (valor, honor int) {
	p.EnsureEconomyInitialized()
	switch diff % data.DifficultyCount {
	case data.DiffHeroic:
		valor, honor = 75, 45
	case data.DiffMythic:
		valor, honor = 120, 75
	case data.DiffMythicPlus:
		valor, honor = 160, 100
	default:
		valor, honor = 40, 25
	}
	if isRaid {
		valor = valor * 3 / 2
		honor = honor * 3 / 2
	}
	p.Economy.Valor += valor
	p.Economy.Honor += honor
	return valor, honor
}

// SpendCrystals authoritatively deducts Starlight Crystals (e.g. for Starlight Wish).
func (p *Profile) SpendCrystals(amount int) error {
	p.EnsureEconomyInitialized()
	if amount <= 0 {
		return fmt.Errorf("progression: invalid crystal spend %d", amount)
	}
	if p.Economy.Crystals < amount {
		return fmt.Errorf("progression: need %d crystals, have %d", amount, p.Economy.Crystals)
	}
	p.Economy.Crystals -= amount
	return nil
}

// OutfitCrystalCost returns the canonical server-authoritative Starlight Crystal
// price required to unlock cosmetic outfit outfitIdx (0..11).
func OutfitCrystalCost(outfitIdx uint8) int {
	switch outfitIdx % 12 {
	case 0, 1, 2, 3:
		return 0
	case 4, 5, 8, 9:
		return 600
	case 6, 7, 10, 11:
		return 800
	default:
		return 800
	}
}

// UnlockOutfit authoritatively verifies & deducts Starlight Crystals on the server
// before unlocking cosmetic outfit outfitIdx. Already unlocked outfits cost 0.
func (p *Profile) UnlockOutfit(outfitIdx uint8) (int, error) {
	p.EnsureEconomyInitialized()
	idx := outfitIdx % 12
	if p.UnlockedOutfits&(1<<idx) != 0 {
		return 0, nil
	}
	cost := OutfitCrystalCost(idx)
	if cost > 0 {
		if err := p.SpendCrystals(cost); err != nil {
			return 0, fmt.Errorf("星辉结晶不足，解锁该外观需要 %d 枚（当前 %d 枚）", cost, p.Economy.Crystals)
		}
	}
	p.UnlockedOutfits |= 1 << idx
	return cost, nil
}

// WishPullItem describes one server-rolled Starlight Wish reward.
type WishPullItem struct {
	Stars  uint8
	ItemID string
	Name   string
	Qty    int
}

// WishResult summarizes one authoritative 1-pull or 10-pull Starlight Wish.
type WishResult struct {
	Pulls       []WishPullItem
	BestStars   uint8
	BestName    string
	Pity5       uint8
	MailedCount int
}

var (
	wishPool5Items = []struct {
		id   string
		name string
	}{
		{id: "aether-relic-blade", name: "星穹裁决之刃"},
		{id: "astral-greatsword", name: "苍穹巨剑"},
		{id: "celestial-staff", name: "潮汐圣典法杖"},
	}
	wishPool4Items = []struct {
		id   string
		name string
	}{
		{id: "skyward-blade", name: "天空之刃"},
		{id: "gem-ruby", name: "炽炎红宝石"},
		{id: "gem-topaz", name: "星耀黄宝石"},
	}
	wishPool3Items = []struct {
		id   string
		name string
		qty  int
	}{
		{id: "aether-shard", name: "以太碎片", qty: 2},
		{id: "health-potion", name: "强效生命药水", qty: 2},
		{id: "mana-potion", name: "强效法力药水", qty: 2},
	}
)

// WishPoolItemIDs returns the item IDs a Starlight Wish can award at stars (3, 4 or 5), in pool order, so clients display the real pool.
func WishPoolItemIDs(stars int) []string {
	var out []string
	switch stars {
	case 5:
		for _, it := range wishPool5Items {
			out = append(out, it.id)
		}
	case 4:
		for _, it := range wishPool4Items {
			out = append(out, it.id)
		}
	case 3:
		for _, it := range wishPool3Items {
			out = append(out, it.id)
		}
	}
	return out
}

// wishSeedSource seeds each profile's Starlight Wish RNG stream. It draws from crypto/rand so gacha outcomes cannot be predicted from the public character name (unlike the loot stream); tests in this package may swap it for a fixed seed.
var wishSeedSource = func() uint64 {
	var b [8]byte
	_, _ = crand.Read(b[:]) // crypto/rand.Read never fails since Go 1.24
	return binary.LittleEndian.Uint64(b[:])
}

// PullWish executes an authoritative server-side Starlight Wish (count=1 or 10):
// atomically deducts Crystals, advances persisted pity counters, rolls rewards via
// an unpredictable per-session server RNG stream, and delivers all real items to Bag (or Mailbox if full).
func (p *Profile) PullWish(count int) (WishResult, error) {
	p.EnsureEconomyInitialized()
	if count != 1 && count != 10 {
		return WishResult{}, fmt.Errorf("progression: invalid wish pull count %d", count)
	}
	cost := 160 * count
	if err := p.SpendCrystals(cost); err != nil {
		return WishResult{}, fmt.Errorf("星辉结晶不足（需要 %d 枚，当前 %d 枚）", cost, p.Economy.Crystals)
	}
	p.Achievements.Stats.TotalWishes += uint32(count)
	res := WishResult{
		Pulls: make([]WishPullItem, 0, count),
	}
	if p.wishStream == nil {
		p.wishStream = random.New(wishSeedSource())
	}
	nextRand := p.wishStream.Float64
	for range count {
		p.Economy.WishPity5++
		p.Economy.WishPity4++
		p5 := 0.006
		if p.Economy.WishPity5 >= 74 {
			p5 += float64(p.Economy.WishPity5-73) * 0.06
		}
		r := nextRand()
		var item WishPullItem
		switch {
		case r < p5 || p.Economy.WishPity5 >= 90:
			pick := wishPool5Items[int(nextRand()*float64(len(wishPool5Items)))%len(wishPool5Items)]
			item = WishPullItem{Stars: 5, ItemID: pick.id, Name: pick.name, Qty: 1}
			p.Economy.WishPity5 = 0
			p.Economy.WishPity4 = 0
			if p.AddBagItemOrMail(pick.id, 1, "星光祈愿", "5★ 祈愿奖励补发："+pick.name) {
				res.MailedCount++
			}
			if p.AddBagItemOrMail("aether-shard", 10, "星光祈愿", "5★ 祈愿附赠碎片") {
				res.MailedCount++
			}
		case r < p5+0.051 || p.Economy.WishPity4 >= 10:
			pick := wishPool4Items[int(nextRand()*float64(len(wishPool4Items)))%len(wishPool4Items)]
			item = WishPullItem{Stars: 4, ItemID: pick.id, Name: pick.name, Qty: 1}
			p.Economy.WishPity4 = 0
			if p.AddBagItemOrMail(pick.id, 1, "星光祈愿", "4★ 祈愿奖励补发："+pick.name) {
				res.MailedCount++
			}
			if p.AddBagItemOrMail("aether-shard", 3, "星光祈愿", "4★ 祈愿附赠碎片") {
				res.MailedCount++
			}
		default:
			pick := wishPool3Items[int(nextRand()*float64(len(wishPool3Items)))%len(wishPool3Items)]
			item = WishPullItem{Stars: 3, ItemID: pick.id, Name: pick.name, Qty: pick.qty}
			if p.AddBagItemOrMail(pick.id, pick.qty, "星光祈愿", "祈愿补给补发："+pick.name) {
				res.MailedCount++
			}
		}
		res.Pulls = append(res.Pulls, item)
		if item.Stars > res.BestStars {
			res.BestStars = item.Stars
			res.BestName = item.Name
		}
	}
	res.Pity5 = p.Economy.WishPity5
	return res, nil
}

// ExchangeCurrency executes one authoritative Currency Exchange offer.
func (p *Profile) ExchangeCurrency(offerIdx int) (string, error) {
	p.EnsureEconomyInitialized()
	if offerIdx < 0 || offerIdx >= len(CurrencyExchangeCatalog) {
		return "", fmt.Errorf("progression: invalid currency exchange index %d", offerIdx)
	}
	ex := CurrencyExchangeCatalog[offerIdx]
	switch ex.CostKind {
	case "valor":
		if p.Economy.Valor < ex.CostAmount {
			return "", fmt.Errorf("勇气点数不足（需要 %d，当前 %d）", ex.CostAmount, p.Economy.Valor)
		}
		p.Economy.Valor -= ex.CostAmount
	case "honor":
		if p.Economy.Honor < ex.CostAmount {
			return "", fmt.Errorf("荣誉徽章不足（需要 %d，当前 %d）", ex.CostAmount, p.Economy.Honor)
		}
		p.Economy.Honor -= ex.CostAmount
	case "crystals":
		if p.Economy.Crystals < ex.CostAmount {
			return "", fmt.Errorf("星辉结晶不足（需要 %d，当前 %d）", ex.CostAmount, p.Economy.Crystals)
		}
		p.Economy.Crystals -= ex.CostAmount
	case "gold":
		if p.Gold < ex.CostAmount {
			return "", fmt.Errorf("金币不足（需要 %d，当前 %d）", ex.CostAmount, p.Gold)
		}
		p.Gold -= ex.CostAmount
	default:
		return "", fmt.Errorf("progression: unsupported cost currency %q", ex.CostKind)
	}

	switch ex.RewardKind {
	case "gold":
		p.Gold += ex.RewardCount
		return fmt.Sprintf("兑换成功：+%d 金币", ex.RewardCount), nil
	case "crystals":
		p.Economy.Crystals += ex.RewardCount
		return fmt.Sprintf("兑换成功：+%d 星辉结晶", ex.RewardCount), nil
	case "item":
		if p.AddBagItemOrMail(ex.RewardItem, ex.RewardCount, "货币兑换官", "兑换补发："+ex.Title) {
			return "兑换成功：背包已满，已发至邮箱", nil
		}
		return fmt.Sprintf("兑换成功：%s", ex.Title), nil
	case "bundle":
		mailed := p.AddBagItemOrMail(ex.RewardItem, ex.RewardCount, "货币兑换官", "兑换补发："+ex.Title)
		if ex.ExtraItem != "" && ex.ExtraCount > 0 {
			if p.AddBagItemOrMail(ex.ExtraItem, ex.ExtraCount, "货币兑换官", "兑换补发："+ex.Title) {
				mailed = true
			}
		}
		if mailed {
			return fmt.Sprintf("兑换成功：%s（部分已发至邮箱）", ex.Title), nil
		}
		return fmt.Sprintf("兑换成功：%s", ex.Title), nil
	}
	return "兑换成功", nil
}

// CanQueueMail reports whether n more letters fit: the visible mailbox plus the persisted MailOverflow queue (capped at MaxMailOverflow). Callers that charge or remove something before mailing check this first.
func (p *Profile) CanQueueMail(n int) bool {
	p.EnsureEconomyInitialized()
	return len(p.Economy.MailOverflow)+n <= MaxMailOverflow
}

// PushMail delivers a new mail to the front of the character's mailbox, keeping at most protocol.MaxMailItems visible letters. Only claimed or attachment-free letters are ever evicted; when every slot still holds unclaimed attachments the new letter waits in the persisted MailOverflow queue and moves in as soon as a slot frees up. When that queue already holds MaxMailOverflow letters the letter is refused with ErrMailQueueFull and nothing changes.
func (p *Profile) PushMail(m MailRecord) error {
	p.EnsureEconomyInitialized()
	if !p.CanQueueMail(1) {
		return ErrMailQueueFull
	}
	if m.ID == 0 {
		m.ID = p.Economy.NextMailID
		p.Economy.NextMailID++
	}
	if m.Date == "" {
		m.Date = time.Now().Format("01/02")
	}
	p.Economy.MailOverflow = append(p.Economy.MailOverflow, m)
	p.refillMailbox()
	return nil
}

// refillMailbox moves queued overflow letters (oldest first) into the visible mailbox, evicting the oldest claimed or attachment-free letter when the mailbox is full. It never evicts a letter with unclaimed attachments.
func (p *Profile) refillMailbox() {
	for len(p.Economy.MailOverflow) > 0 {
		if len(p.Economy.Mails) >= protocol.MaxMailItems {
			dropIdx := p.evictableMailIndex()
			if dropIdx < 0 {
				return
			}
			p.Economy.Mails = append(p.Economy.Mails[:dropIdx], p.Economy.Mails[dropIdx+1:]...)
			continue
		}
		next := p.Economy.MailOverflow[0]
		p.Economy.MailOverflow = p.Economy.MailOverflow[1:]
		p.Economy.Mails = append([]MailRecord{next}, p.Economy.Mails...)
	}
	p.Economy.MailOverflow = nil
}

// evictableMailIndex returns the index of the oldest letter without unclaimed attachments or COD, or -1.
func (p *Profile) evictableMailIndex() int {
	for i := len(p.Economy.Mails) - 1; i >= 0; i-- {
		if !p.Economy.Mails[i].hasAttachment() {
			return i
		}
	}
	return -1
}

// CanReceivePlayerMail reports whether a player-to-player letter would land in the visible mailbox right now (no overflow backlog and a free or evictable slot). Player mail to a full mailbox is rejected before charging the sender.
func (p *Profile) CanReceivePlayerMail() bool {
	p.EnsureEconomyInitialized()
	if len(p.Economy.MailOverflow) > 0 {
		return false
	}
	return len(p.Economy.Mails) < protocol.MaxMailItems || p.evictableMailIndex() >= 0
}

// BuyoutAuction purchases listing idx at its Buyout price, deducting Gold on the
// server and delivering the real item directly to the character's Mailbox!
func (p *Profile) BuyoutAuction(idx int) (AuctionRecord, error) {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Auctions) {
		return AuctionRecord{}, fmt.Errorf("无效拍品编号")
	}
	rec := p.Economy.Auctions[idx]
	if rec.IsMine {
		return AuctionRecord{}, fmt.Errorf("无法拍下自己上架的商品")
	}
	cost := int(rec.Buyout)
	if strings.EqualFold(rec.HighestBidder, p.Name) && rec.Bid < rec.Buyout {
		cost = int(rec.Buyout - rec.Bid)
	}
	if p.Gold < cost {
		return AuctionRecord{}, fmt.Errorf("金币不足（需 %d 金，当前持有 %d 金）", cost, p.Gold)
	}
	itemName := rec.ItemID
	if def, ok := p.bundle.Items.Item(rec.ItemID); ok {
		itemName = def.Name
	}
	// Mail the item first: a full mail queue refuses the purchase before any gold moves.
	if err := p.PushMail(MailRecord{
		Sender:    "拍卖行",
		Date:      time.Now().Format("01/02"),
		Subject:   fmt.Sprintf("一口价成交：%s ×%d", itemName, rec.Count),
		Body:      fmt.Sprintf("你以 %d 金拍下来自 %s-%s 的【%s】×%d，请领取附件入包。", rec.Buyout, rec.Seller, rec.Realm, itemName, rec.Count),
		ItemID:    rec.ItemID,
		ItemCount: rec.Count,
	}); err != nil {
		return AuctionRecord{}, err
	}
	p.Gold -= cost
	p.Economy.Auctions = append(p.Economy.Auctions[:idx], p.Economy.Auctions[idx+1:]...)
	return rec, nil
}

// BidAuction places a +10% competitive bid on listing idx. If the new bid reaches
// Buyout, it completes immediately and delivers the item to Mail.
func (p *Profile) BidAuction(idx int) (AuctionRecord, bool, error) {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Auctions) {
		return AuctionRecord{}, false, fmt.Errorf("无效拍品编号")
	}
	rec := p.Economy.Auctions[idx]
	if rec.IsMine {
		return AuctionRecord{}, false, fmt.Errorf("无法对自己上架的商品竞价")
	}
	inc := max(uint32(10), rec.Bid/10)
	newBid := rec.Bid + inc
	if newBid >= rec.Buyout {
		won, err := p.BuyoutAuction(idx)
		return won, true, err
	}
	charge := int(newBid)
	if strings.EqualFold(rec.HighestBidder, p.Name) {
		charge = int(newBid - rec.Bid)
	}
	if p.Gold < charge {
		return AuctionRecord{}, false, fmt.Errorf("金币不足（竞价需 %d 金，当前持有 %d 金）", charge, p.Gold)
	}
	p.Gold -= charge
	rec.Bid = newBid
	rec.HighestBidder = p.Name
	p.Economy.Auctions[idx] = rec
	return rec, false, nil
}

// PostAuctionFromBag lists an unbound Bag item on the Auction House at the NPC buyer's price (npcAuctionBuyerPrice), charging a 5% deposit (min 2 Gold) and removing the stack from the Bag.
func (p *Profile) PostAuctionFromBag(bagSlot int) (AuctionRecord, error) {
	p.EnsureEconomyInitialized()
	if len(p.Economy.Auctions) >= protocol.MaxAuctionListings {
		return AuctionRecord{}, fmt.Errorf("拍卖行当前挂单已满（最多 %d 件）", protocol.MaxAuctionListings)
	}
	if bagSlot < 0 || bagSlot >= BagSize {
		return AuctionRecord{}, fmt.Errorf("无效背包格子")
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return AuctionRecord{}, fmt.Errorf("该背包格为空")
	}
	if p.BagBound[bagSlot] {
		return AuctionRecord{}, fmt.Errorf("已绑定物品无法上架拍卖行")
	}
	buyout := p.npcAuctionBuyerPrice(st.Item, st.Count)
	bid := buyout * 80 / 100
	deposit := max(2, buyout*AuctionFeePct/100)
	if p.Gold < deposit {
		return AuctionRecord{}, fmt.Errorf("押金不足（上架需 %d 金押金）", deposit)
	}
	itemID := st.Item
	qty := st.Count
	if _, err := p.Bag.RemoveAt(bagSlot, qty); err != nil {
		return AuctionRecord{}, err
	}
	p.Gold -= deposit
	rec := AuctionRecord{
		ID:        p.Economy.NextAuctionID,
		ItemID:    itemID,
		Count:     uint16(qty),
		Seller:    p.Name,
		Realm:     LocalRealmName,
		Bid:       uint32(bid),
		Buyout:    uint32(buyout),
		HoursLeft: 24,
		IsMine:    true,
	}
	p.Economy.NextAuctionID++
	p.Economy.Auctions = append([]AuctionRecord{rec}, p.Economy.Auctions...)
	return rec, nil
}

// CancelAuction cancels a player-owned listing and returns the item via Mail.
func (p *Profile) CancelAuction(idx int) (AuctionRecord, error) {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Auctions) {
		return AuctionRecord{}, fmt.Errorf("无效拍品编号")
	}
	rec := p.Economy.Auctions[idx]
	if !rec.IsMine {
		return AuctionRecord{}, fmt.Errorf("只能下架自己的寄售商品")
	}
	itemName := rec.ItemID
	if def, ok := p.bundle.Items.Item(rec.ItemID); ok {
		itemName = def.Name
	}
	if err := p.PushMail(MailRecord{
		Sender:    "拍卖行",
		Date:      time.Now().Format("01/02"),
		Subject:   fmt.Sprintf("已下架退回：%s ×%d", itemName, rec.Count),
		Body:      "你取消了该件拍品的寄售，原物品已通过邮件退回。",
		ItemID:    rec.ItemID,
		ItemCount: rec.Count,
	}); err != nil {
		return AuctionRecord{}, err
	}
	p.Economy.Auctions = append(p.Economy.Auctions[:idx], p.Economy.Auctions[idx+1:]...)
	return rec, nil
}

// SettlePlayerAuction sells the player's listing to the auction-house NPC buyer. The NPC pays at most npcAuctionBuyerPrice (also for listings posted before that cap existed), minus the AuctionFeePct cut, and the net Gold arrives via Mail. There is no fictitious player buyer paying above market.
func (p *Profile) SettlePlayerAuction(idx int) (AuctionRecord, int, error) {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Auctions) {
		return AuctionRecord{}, 0, fmt.Errorf("无效拍品编号")
	}
	rec := p.Economy.Auctions[idx]
	if !rec.IsMine {
		return AuctionRecord{}, 0, fmt.Errorf("只能结算自己的寄售商品")
	}
	gross := min(int(rec.Buyout), p.npcAuctionBuyerPrice(rec.ItemID, int(rec.Count)))
	fee := gross * AuctionFeePct / 100
	netGold := max(1, gross-fee)
	itemName := rec.ItemID
	if def, ok := p.bundle.Items.Item(rec.ItemID); ok {
		itemName = def.Name
	}
	if err := p.PushMail(MailRecord{
		Sender:  "拍卖行",
		Date:    time.Now().Format("01/02"),
		Subject: fmt.Sprintf("寄售成交：%s ×%d", itemName, rec.Count),
		Body:    fmt.Sprintf("拍卖行收购商以 %d 金收购了你的【%s】×%d，扣除 %d%% 手续费（%d 金）后实得 %d 金。", gross, itemName, rec.Count, AuctionFeePct, fee, netGold),
		Gold:    uint32(netGold),
	}); err != nil {
		return AuctionRecord{}, 0, err
	}
	p.Economy.Auctions = append(p.Economy.Auctions[:idx], p.Economy.Auctions[idx+1:]...)
	return rec, netGold, nil
}

// RefreshAuctionMarket restocks the NPC listings at most once per UTC day (see refreshAuctionMarketAt). It reports whether a restock happened.
func (p *Profile) RefreshAuctionMarket() (bool, error) {
	return p.refreshAuctionMarketAt(time.Now())
}

// refreshAuctionMarketAt keeps player-owned listings and, when the UTC day has changed since AuctionSeedDay, replaces the NPC listings with a fresh seed, refunding any escrowed bids this character placed on the replaced listings via Mail. Within the same UTC day it changes nothing, so listings bought today stay sold out. A restock that cannot mail every refund is refused before anything changes.
func (p *Profile) refreshAuctionMarketAt(now time.Time) (bool, error) {
	p.EnsureEconomyInitialized()
	today := DailyCycleKey(now)
	if p.Economy.AuctionSeedDay == today {
		return false, nil
	}
	var mine []AuctionRecord
	var refunds []MailRecord
	for _, a := range p.Economy.Auctions {
		if a.IsMine {
			mine = append(mine, a)
			continue
		}
		if strings.EqualFold(a.HighestBidder, p.Name) && a.Bid > 0 {
			refunds = append(refunds, MailRecord{
				Sender:  "拍卖行",
				Date:    now.Format("01/02"),
				Subject: fmt.Sprintf("竞价退还：%d 金", a.Bid),
				Body:    fmt.Sprintf("你在拍品 #%d 上的领先出价（%d 金）因行情刷新/竞拍结束已全额退还。", a.ID, a.Bid),
				Gold:    a.Bid,
			})
		}
	}
	if !p.CanQueueMail(len(refunds)) {
		return false, ErrMailQueueFull
	}
	for _, m := range refunds {
		if err := p.PushMail(m); err != nil {
			return false, err
		}
	}
	seeded := p.seedAuctions()
	out := make([]AuctionRecord, 0, len(mine)+len(seeded))
	out = append(out, mine...)
	for _, s := range seeded {
		if len(out) >= protocol.MaxAuctionListings {
			break
		}
		out = append(out, s)
	}
	p.Economy.Auctions = out
	p.Economy.AuctionSeedDay = today
	return true, nil
}

// MailClaim reports the outcome of claiming one letter.
type MailClaim struct {
	Notice string
	// CODPaid is the Cash-on-Delivery gold the claimant paid. When CODSender is non-empty the server must forward it to that character.
	CODPaid   uint32
	CODSender string
}

// MailAt returns a copy of mailbox letter idx.
func (p *Profile) MailAt(idx int) (MailRecord, bool) {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Mails) {
		return MailRecord{}, false
	}
	return p.Economy.Mails[idx], true
}

// PrepareClaimMail validates, without mutating anything, that mail idx can be claimed right now (attachments present, enough Gold for COD, Bag room for the item). The server calls it before forwarding COD proceeds so the claim cannot fail afterwards.
func (p *Profile) PrepareClaimMail(idx int) (MailRecord, error) {
	m, ok := p.MailAt(idx)
	if !ok {
		return MailRecord{}, fmt.Errorf("无效邮件编号")
	}
	if !m.hasAttachment() {
		return m, fmt.Errorf("该邮件没有可领取的附件")
	}
	if m.CODGold > 0 && p.Gold < int(m.CODGold) {
		return m, fmt.Errorf("付费取件金币不足（需支付 %d 金，当前持有 %d 金）", m.CODGold, p.Gold)
	}
	if m.ItemID != "" && m.ItemCount > 0 {
		if _, known := p.bundle.Items.Item(m.ItemID); !known {
			return m, fmt.Errorf("progression: unknown mail item %q", m.ItemID)
		}
		if p.boundRoom(p.Bag, &p.BagBound, m.ItemID, m.ItemBound) < int(m.ItemCount) {
			return m, fmt.Errorf("行囊已满，请先整理背包再领取物品附件")
		}
	}
	return m, nil
}

// ClaimMail collects Gold, Crystals, and Item attachments from mail idx (charging CODGold if the letter is Cash-on-Delivery). Bound item attachments stay soulbound. The returned MailClaim tells the server how much COD gold to forward to the sender.
func (p *Profile) ClaimMail(idx int) (MailClaim, error) {
	claim, err := p.claimMail(idx)
	if err != nil {
		return MailClaim{}, err
	}
	p.refillMailbox()
	return claim, nil
}

func (p *Profile) claimMail(idx int) (MailClaim, error) {
	m, err := p.PrepareClaimMail(idx)
	if idx >= 0 && idx < len(p.Economy.Mails) {
		p.Economy.Mails[idx].Read = true
	}
	if err != nil {
		return MailClaim{}, err
	}
	var parts []string
	if m.ItemID != "" && m.ItemCount > 0 {
		if err := p.addBagStrict(m.ItemID, int(m.ItemCount), m.ItemBound); err != nil {
			return MailClaim{}, fmt.Errorf("行囊已满，请先整理背包再领取物品附件")
		}
		itemName := m.ItemID
		if def, ok := p.bundle.Items.Item(m.ItemID); ok {
			itemName = def.Name
		}
		parts = append(parts, fmt.Sprintf("%s ×%d", itemName, m.ItemCount))
	}
	claim := MailClaim{}
	if m.CODGold > 0 {
		p.Gold -= int(m.CODGold)
		claim.CODPaid = m.CODGold
		claim.CODSender = m.SenderName
	}
	if m.Gold > 0 {
		p.Gold += int(m.Gold)
		parts = append([]string{fmt.Sprintf("+%d 金", m.Gold)}, parts...)
	}
	if m.Crystals > 0 {
		p.Economy.Crystals += int(m.Crystals)
		parts = append(parts, fmt.Sprintf("+%d 星辉结晶", m.Crystals))
	}
	p.Economy.Mails[idx].Claimed = true
	p.Achievements.Stats.MailsClaimed++
	if m.Gold > 0 {
		p.Achievements.Stats.TotalGoldEarned += uint64(m.Gold)
	}
	if m.CODGold > 0 {
		claim.Notice = fmt.Sprintf("付费取件成功（-%d 金）：%s", m.CODGold, strings.Join(parts, " · "))
	} else {
		claim.Notice = "已领取邮件附件：" + strings.Join(parts, " · ")
	}
	return claim, nil
}

// ClaimAllMails claims every non-COD mail with unclaimed attachments.
func (p *Profile) ClaimAllMails() (claimed, totalGold, totalCrystals, totalItems int) {
	p.EnsureEconomyInitialized()
	for i := range p.Economy.Mails {
		m := p.Economy.Mails[i]
		if m.CODGold > 0 || !m.hasAttachment() {
			continue
		}
		if _, err := p.claimMail(i); err == nil {
			claimed++
			totalGold += int(m.Gold)
			totalCrystals += int(m.Crystals)
			totalItems += int(m.ItemCount)
		}
	}
	p.refillMailbox()
	return claimed, totalGold, totalCrystals, totalItems
}

// DeleteMail removes mail idx and lets a queued overflow letter move in. An unpaid player COD letter is returned: the caller forwards the returned record's item back to SenderName (see CODReturnMail). Unpaid COD from NPC/system senders is simply discarded with no charge.
func (p *Profile) DeleteMail(idx int) error {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Mails) {
		return fmt.Errorf("无效邮件编号")
	}
	p.Economy.Mails = append(p.Economy.Mails[:idx], p.Economy.Mails[idx+1:]...)
	p.refillMailbox()
	return nil
}

// IsUnpaidPlayerCOD reports whether m is an unclaimed Cash-on-Delivery letter from a real player whose item must go back to the sender if refused.
func (m MailRecord) IsUnpaidPlayerCOD() bool {
	return m.CODGold > 0 && !m.Claimed && m.SenderName != "" && m.ItemID != "" && m.ItemCount > 0
}

// CODReturnMail builds the system letter that returns refused COD letter m's item to its sender.
func CODReturnMail(m MailRecord, refusedBy string) MailRecord {
	return MailRecord{
		Sender:    "跨服驿站",
		Date:      time.Now().Format("01/02"),
		Subject:   "付费取件被拒收退回",
		Body:      fmt.Sprintf("%s 拒收了你的付费取件邮件，附件物品已原样退回。", refusedBy),
		ItemID:    m.ItemID,
		ItemCount: m.ItemCount,
		ItemBound: m.ItemBound,
	}
}

// CODPaymentMail builds the system letter paying COD proceeds gold to the sender after paidBy claimed the item.
func CODPaymentMail(gold uint32, paidBy string) MailRecord {
	return MailRecord{
		Sender:  "跨服驿站",
		Date:    time.Now().Format("01/02"),
		Subject: fmt.Sprintf("付费取件货款：%d 金", gold),
		Body:    fmt.Sprintf("%s 已支付你的付费取件货款，金币见附件。", paidBy),
		Gold:    gold,
	}
}

// SendMail deducts postage (5G), optional Gold, and optional unbound Bag item,
// returning the sent MailRecord payload so the server can deliver it to a live
// peer or generate an NPC cross-realm receipt.
func (p *Profile) SendMail(recipient string, gold int, bagSlot int, codGold int) (MailRecord, error) {
	p.EnsureEconomyInitialized()
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return MailRecord{}, fmt.Errorf("收件人不能为空")
	}
	if strings.EqualFold(recipient, p.Name) || strings.EqualFold(recipient, p.Name+"-"+LocalRealmName) {
		return MailRecord{}, fmt.Errorf("不能给自己寄信")
	}
	if gold < 0 || codGold < 0 {
		return MailRecord{}, fmt.Errorf("金额无效")
	}
	if codGold > 0 && bagSlot < 0 {
		return MailRecord{}, fmt.Errorf("付费取件必须附带一件背包物品")
	}
	totalCost := MailPostageGold + gold
	if p.Gold < totalCost {
		return MailRecord{}, fmt.Errorf("金币不足（邮资 %d 金 + 附带 %d 金，当前持有 %d 金）", MailPostageGold, gold, p.Gold)
	}
	var itemID string
	var itemQty uint16
	if bagSlot >= 0 {
		if bagSlot >= BagSize {
			return MailRecord{}, fmt.Errorf("无效背包格子")
		}
		st := p.Bag.Slot(bagSlot)
		if st.Empty() {
			return MailRecord{}, fmt.Errorf("所选背包格为空")
		}
		if p.BagBound[bagSlot] {
			return MailRecord{}, fmt.Errorf("已绑定物品无法邮寄")
		}
		itemID = st.Item
		itemQty = uint16(st.Count)
		if _, err := p.Bag.RemoveAt(bagSlot, st.Count); err != nil {
			return MailRecord{}, err
		}
	}
	p.Gold -= totalCost
	subject := fmt.Sprintf("来自 %s-%s 的信件", p.Name, LocalRealmName)
	body := fmt.Sprintf("冒险者 %s 通过跨服驿站寄来一封信件。", p.Name)
	if codGold > 0 {
		subject = fmt.Sprintf("【付费取件】来自 %s", p.Name)
		body = fmt.Sprintf("需支付 %d 金领取附件道具。", codGold)
	}
	return MailRecord{
		Sender:     p.Name + "-" + LocalRealmName,
		SenderName: p.Name,
		Date:       time.Now().Format("01/02"),
		Subject:    subject,
		Body:       body,
		Gold:       uint32(gold),
		ItemID:     itemID,
		ItemCount:  itemQty,
		CODGold:    uint32(codGold),
	}, nil
}

// SendTraderQuickMail sends a quick letter carrying QuickMailGold (plus postage) to NPC trader recipient and queues the trader's thank-you letter. The gift of giftItem is sized so its market value (ItemMarketValue, the best price a trader pays for it) stays strictly below the letter's cost, possibly zero items. At most MaxDailyQuickMails letters per UTC day; a capped letter or a full mail queue is refused before any gold moves. It returns the gift quantity.
func (p *Profile) SendTraderQuickMail(recipient, giftItem string, now time.Time) (int, error) {
	p.EnsureEconomyInitialized()
	today := DailyCycleKey(now)
	if p.Economy.QuickMailDay != today {
		p.Economy.QuickMailDay = today
		p.Economy.QuickMailsToday = 0
	}
	if p.Economy.QuickMailsToday >= MaxDailyQuickMails {
		return 0, fmt.Errorf("今日快捷寄信已达上限（每日 %d 封，UTC 0 点重置）", MaxDailyQuickMails)
	}
	if !p.CanQueueMail(1) {
		return 0, ErrMailQueueFull
	}
	cost := QuickMailGold + MailPostageGold
	giftQty := 0
	if _, ok := p.bundle.Items.Item(giftItem); ok {
		giftQty = (cost - 1) / max(1, p.ItemMarketValue(giftItem, 1))
	}
	sent, err := p.SendMail(recipient, QuickMailGold, -1, 0)
	if err != nil {
		return 0, err
	}
	reply := MailRecord{
		Sender:  recipient,
		Date:    now.Format("01/02"),
		Subject: fmt.Sprintf("回信：收到你的 %d 金资助！", sent.Gold),
		Body:    fmt.Sprintf("多谢 %s 寄来的 %d 金！祝开荒顺利。", p.Name, sent.Gold),
	}
	if giftQty > 0 {
		reply.Body = fmt.Sprintf("多谢 %s 寄来的 %d 金！回赠一份冒险补给，祝开荒顺利。", p.Name, sent.Gold)
		reply.ItemID = giftItem
		reply.ItemCount = uint16(giftQty)
	}
	if err := p.PushMail(reply); err != nil {
		p.RefundSentMail(sent)
		return 0, err
	}
	p.Economy.QuickMailsToday++
	return giftQty, nil
}

// RefundSentMail reverses a SendMail whose delivery failed: postage and attached Gold go back to the sender and the item returns to the Bag (or Mailbox if the Bag filled up meanwhile).
func (p *Profile) RefundSentMail(m MailRecord) {
	p.Gold += MailPostageGold + int(m.Gold)
	if m.ItemID != "" && m.ItemCount > 0 {
		p.AddBagItemOrMail(m.ItemID, int(m.ItemCount), "跨服驿站", "邮件投递失败退回")
	}
}
