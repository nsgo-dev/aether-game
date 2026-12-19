package progression

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/random"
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

// ---- gold faucets and sinks ----

// GoldSellBackPct caps what a merchant pays for an item it also sells for Gold: at most this percentage of the cheapest Gold price (ItemSellPrice).
const GoldSellBackPct = 25

// Gold income band of a fresh Lv.30 character over its first ten hours of open-world play (pkg/sim TestTenHourMaxLevelGoldBalance models them with the real reward and cost functions): net gold per hour after every sink, and the minimum share of the gross income the sinks take back. About 60% of the gross income is camp gold, 30% ground gold and 10% vendor sales; gear enhancement is the largest sink while the character climbs to +10, potions, Auction House fees, postage, commissions and the raid reset are the recurring ones.
const (
	GoldNetPerHourMin = 5000
	GoldNetPerHourMax = 9000
	GoldSinkShareMin  = 30 // percent of gross gold income
)

// GoldFlowKind says whether a GoldFlow creates or destroys gold. Transfers between players (trade, mail gold, Auction House payouts, guild bank) move gold without creating or destroying it and are not flows.
type GoldFlowKind uint8

const (
	GoldFaucet GoldFlowKind = iota + 1
	GoldSink
)

// GoldFlow documents one way gold enters or leaves the economy and the code that moves it.
type GoldFlow struct {
	ID        string
	Kind      GoldFlowKind
	Source    string // the function that credits or charges the gold
	Recurring bool   // repeats in steady play rather than being a one-time purchase or capped progression
}

// GoldFlows is the authoritative table of gold faucets and sinks. Every Profile path that adds or removes gold outside player-to-player transfers belongs here.
var GoldFlows = []GoldFlow{
	// Faucets.
	{ID: "camp-kill", Kind: GoldFaucet, Source: "Profile.OnOverworldKillCamp / OnOverworldKillPackFollower (world.MonsterCamps Gold)", Recurring: true},
	{ID: "loot-gold", Kind: GoldFaucet, Source: "sim pickupLootDrops (half the camp gold on the first ground drop)", Recurring: true},
	{ID: "dungeon-kill", Kind: GoldFaucet, Source: "Profile.OnOverworldKill (dungeon adds and bosses)", Recurring: true},
	{ID: "quest-reward", Kind: GoldFaucet, Source: "Profile.ClaimQuest, ClaimFestivalQuest", Recurring: true},
	{ID: "vendor-sell", Kind: GoldFaucet, Source: "Profile.SellBagSlot, SellJunkGear, SalvageJunk (ItemSellPrice, capped at GoldSellBackPct)", Recurring: true},
	{ID: "achievement", Kind: GoldFaucet, Source: "Profile.ClaimAllAchievements", Recurring: false},
	{ID: "homestead-harvest", Kind: GoldFaucet, Source: "Profile.HarvestHomestead", Recurring: true},
	{ID: "leaderboard", Kind: GoldFaucet, Source: "Profile.ClaimWeeklyLeaderboardReward", Recurring: true},
	// Sinks.
	{ID: "vendor-goods", Kind: GoldSink, Source: "Profile.BuyShopIndexQty, BuyVendorOffer, BuybackIndex", Recurring: true},
	{ID: "auction-deposit", Kind: GoldSink, Source: "Profile.EscrowBagItemForAuction (AuctionDeposit, non-refundable)", Recurring: true},
	{ID: "auction-cut", Kind: GoldSink, Source: "sim SocialHub sale settlement (AuctionCut, AuctionFeePct of the price)", Recurring: true},
	{ID: "mail-postage", Kind: GoldSink, Source: "Profile.SendMail (MailPostageGold)", Recurring: true},
	{ID: "profession-craft", Kind: GoldSink, Source: "Profile.CraftProfessionRecipe (EffectiveRecipeGoldCost)", Recurring: true},
	{ID: "profession-train", Kind: GoldSink, Source: "Profile.TrainProfession (ProfessionTrainGoldCost)", Recurring: false},
	{ID: "enhancement", Kind: GoldSink, Source: "Profile.EnhanceSlot (data/enhance.yaml cost curve)", Recurring: false},
	{ID: "enchant-gem", Kind: GoldSink, Source: "Profile.EnchantSlot, SocketGem", Recurring: true},
	{ID: "skill-rank", Kind: GoldSink, Source: "Profile.UpgradeSkill (SkillUpgradeCost)", Recurring: false},
	{ID: "raid-reset", Kind: GoldSink, Source: "Profile.ResetRaidLockout (RaidLockoutResetCost)", Recurring: true},
	{ID: "mounts-pets", Kind: GoldSink, Source: "Profile.UnlockMount, UnlockBattlePet, FeedBattlePet, TameHunterBeast", Recurring: false},
	{ID: "guild", Kind: GoldSink, Source: "Profile.ChargeGuildFounding, GuildDonateGold", Recurring: true},
	{ID: "homestead-build", Kind: GoldSink, Source: "Profile.BuildOrUpgradeFacility, UpgradeHomesteadLevel", Recurring: false},
	{ID: "faction-commission", Kind: GoldSink, Source: "Profile.CompleteFactionCommission (supply donation)", Recurring: true},
	{ID: "currency-exchange", Kind: GoldSink, Source: "Profile.ExchangeCurrency (gold-priced offers)", Recurring: true},
}

// GoldFlowByID returns the GoldFlows entry id.
func GoldFlowByID(id string) (GoldFlow, bool) {
	for _, f := range GoldFlows {
		if f.ID == id {
			return f, true
		}
	}
	return GoldFlow{}, false
}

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

// MaxMailAttachments is the most item stacks one letter carries (protocol.MaxMailAttachments on the wire).
const MaxMailAttachments = protocol.MaxMailAttachments

// MailExpiry is how long a letter stays in the mailbox after it was delivered. An expired player letter that still carries attachments goes back to its sender as a returned letter (ReturnedMail); an expired system letter, a returned letter, or a letter with nothing left to claim is deleted. Returned letters are never returned again.
const MailExpiry = 30 * 24 * time.Hour

// MailItem is one item stack attached to a letter. Bound marks a soulbound stack (e.g. an overflowed BoP reward); claiming re-applies the bind.
type MailItem struct {
	ItemID string `json:"itemId"`
	Count  uint16 `json:"count"`
	Bound  bool   `json:"bound,omitempty"`
}

// MailRecord is one persisted mailbox letter with optional currency/item/COD attachments.
type MailRecord struct {
	ID       uint16 `json:"id"`
	Sender   string `json:"sender"`
	Date     string `json:"date"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Gold     uint32 `json:"gold,omitempty"`
	Crystals uint16 `json:"crystals,omitempty"`
	// ItemID, ItemCount and ItemBound are the single item attachment of letters built or saved before multi-item mail; PushMail and the v7 snapshot migration fold them into Items, and Attachments reads both.
	ItemID    string `json:"itemId,omitempty"`
	ItemCount uint16 `json:"itemCount,omitempty"`
	CODGold   uint32 `json:"codGold,omitempty"`
	ItemBound bool   `json:"itemBound,omitempty"`
	// Items are the letter's item attachments, at most MaxMailAttachments stacks.
	Items []MailItem `json:"items,omitempty"`
	// SenderName is the sending character's name for player mail, used to pay COD proceeds and return unpaid COD items or expired letters. Empty for system/NPC mail, which is never returned.
	SenderName string `json:"senderName,omitempty"`
	Read       bool   `json:"read,omitempty"`
	Claimed    bool   `json:"claimed,omitempty"`
	// Returned marks a letter that came back to its sender after expiring unclaimed; it is deleted instead of returned when it expires in turn.
	Returned bool `json:"returned,omitempty"`
	// SentAt is when the letter reached this mailbox, in Unix seconds on the server clock; it expires MailExpiry later. 0 on letters saved before expiry existed until the migration stamps them.
	SentAt int64 `json:"sentAt,omitempty"`
	// Ref identifies a letter that may be delivered more than once (an Auction House letter is "ah:<letterID>"). PushMail accepts each non-empty Ref once per character, remembered in EconomyState.DeliveredRefs, so a redelivery after a crash cannot duplicate the attachment.
	Ref string `json:"ref,omitempty"`
}

// Attachments returns every item stack of m: the legacy single attachment (if any) followed by Items.
func (m MailRecord) Attachments() []MailItem {
	if m.ItemID == "" || m.ItemCount == 0 {
		return m.Items
	}
	out := make([]MailItem, 0, 1+len(m.Items))
	out = append(out, MailItem{ItemID: m.ItemID, Count: m.ItemCount, Bound: m.ItemBound})
	return append(out, m.Items...)
}

// AttachedItemCount is the total item quantity attached to m.
func (m MailRecord) AttachedItemCount() int {
	n := 0
	for _, it := range m.Attachments() {
		n += int(it.Count)
	}
	return n
}

// normalized returns m with the legacy single attachment folded into Items and empty stacks dropped.
func (m MailRecord) normalized() MailRecord {
	all := m.Attachments()
	items := make([]MailItem, 0, len(all))
	for _, it := range all {
		if it.ItemID != "" && it.Count > 0 {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		items = nil
	}
	m.Items = items
	m.ItemID, m.ItemCount, m.ItemBound = "", 0, false
	return m
}

// IsSystemMail reports whether m came from the game rather than a player; system mail is never returned.
func (m MailRecord) IsSystemMail() bool { return m.SenderName == "" }

// ExpiresAt is when m expires (SentAt + MailExpiry); the zero time when m was never stamped.
func (m MailRecord) ExpiresAt() time.Time {
	if m.SentAt == 0 {
		return time.Time{}
	}
	return time.Unix(m.SentAt, 0).UTC().Add(MailExpiry)
}

// hasAttachment reports whether m still carries unclaimed currency or items.
func (m MailRecord) hasAttachment() bool {
	return !m.Claimed && (m.Gold > 0 || m.Crystals > 0 || len(m.Attachments()) > 0)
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
	// DeliveredRefs remembers the MailRecord.Ref of the last MaxDeliveredMailRefs idempotent letters delivered (oldest first), so PushMail skips a redelivered copy.
	DeliveredRefs []string `json:"deliveredRefs,omitempty"`
}

// MaxDeliveredMailRefs bounds EconomyState.DeliveredRefs. A letter is only redelivered when the server stopped between delivering it and deleting it from its persisted queue, so the window only has to cover the letters delivered in one such gap.
const MaxDeliveredMailRefs = 128

func defaultSeedAuctions() []AuctionRecord {
	return []AuctionRecord{
		{ID: 1, ItemID: "dragonscale-gauntlets", Count: 1, Seller: "铁砧", Realm: "风鸣群岛", Bid: 240, Buyout: 320, HoursLeft: 12},
		{ID: 2, ItemID: "phoenix-ember-charm", Count: 1, Seller: "星语", Realm: "星陨之巅", Bid: 520, Buyout: 680, HoursLeft: 36},
		{ID: 3, ItemID: "crimson-signet", Count: 1, Seller: "霜刃", Realm: "龙脊雪域", Bid: 195, Buyout: 260, HoursLeft: 24},
		{ID: 4, ItemID: "windwing-cloak", Count: 1, Seller: "岚雀", Realm: "风鸣群岛", Bid: 105, Buyout: 140, HoursLeft: 18},
		{ID: 5, ItemID: "aether-shard", Count: 5, Seller: "白芷", Realm: "翡翠圣域", Bid: 55, Buyout: 75, HoursLeft: 6},
		{ID: 6, ItemID: "health-potion", Count: 5, Seller: "月见草", Realm: "翡翠圣域", Bid: 28, Buyout: 40, HoursLeft: 24},
		{ID: 7, ItemID: "mana-potion", Count: 5, Seller: "清露", Realm: "龙脊雪域", Bid: 28, Buyout: 40, HoursLeft: 24},
		{ID: 8, ItemID: "astral-greatsword", Count: 1, Seller: "霁月", Realm: "星陨之巅", Bid: 330, Buyout: 420, HoursLeft: 8},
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
	}
}

// initEconomyState starts a fresh economy. The Auction House is shared server-wide (sim.SocialHub), so no private listings are seeded into the save; Economy.Auctions only survives for migrating saves from older builds (TakeLegacyAuctions).
func (p *Profile) initEconomyState() {
	p.Economy = EconomyState{
		Initialized:   true,
		Crystals:      DefaultStartCrystals,
		Valor:         DefaultStartValor,
		Honor:         DefaultStartHonor,
		NextAuctionID: 100,
		NextMailID:    100,
		Mails:         defaultSeedMails(),
	}
}

// seedAuctions returns the NPC vendor listings with each buyout lifted to at least 125% of the merchant buy-back price (plus 1), so buying a vendor listing and selling it to a merchant can never turn a profit.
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
		p.ensureMailIDs()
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
	dst.Mails = cloneMails(src.Mails)
	dst.MailOverflow = cloneMails(src.MailOverflow)
	dst.DeliveredRefs = slices.Clone(src.DeliveredRefs)
	return dst
}

// cloneMails deep-copies letters, including each letter's attachment list; nil for none.
func cloneMails(src []MailRecord) []MailRecord {
	if len(src) == 0 {
		return nil
	}
	dst := make([]MailRecord, len(src))
	copy(dst, src)
	for i := range dst {
		dst[i].Items = slices.Clone(src[i].Items)
	}
	return dst
}

// migrateMailV7 folds every letter's legacy single attachment into Items (snapshot v7).
func migrateMailV7(ec *EconomyState) {
	ec.Mails = cloneMails(ec.Mails)
	ec.MailOverflow = cloneMails(ec.MailOverflow)
	for _, list := range [][]MailRecord{ec.Mails, ec.MailOverflow} {
		for i := range list {
			list[i] = list[i].normalized()
		}
	}
}

// stampMailSentAt gives letters without a delivery time (saved before expiry existed) the time now, so their MailExpiry starts at the migration instead of expiring them at once.
func (p *Profile) stampMailSentAt(now time.Time) {
	for _, list := range [][]MailRecord{p.Economy.Mails, p.Economy.MailOverflow} {
		for i := range list {
			if list[i].SentAt == 0 {
				list[i].SentAt = now.Unix()
			}
		}
	}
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
	case data.DiffAscent:
		valor, honor = 160, 100
	default:
		valor, honor = 40, 25
	}
	if isRaid {
		valor = valor * 3 / 2
		honor = honor * 3 / 2
	}
	// The returned amounts are what was actually credited under MaxValor / MaxHonor; a refused remainder queues a cap notice.
	valor = p.creditCurrency(CurrencyValor, valor)
	honor = p.creditCurrency(CurrencyHonor, honor)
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
	switch outfitIdx % protocol.OutfitCount {
	case 0, 1, 2, 3:
		return 0
	case 4, 5, 8, 9:
		return 600
	case 6, 7, 10, 11, 12:
		return 800
	default:
		return 800
	}
}

// UnlockOutfit authoritatively verifies & deducts Starlight Crystals on the server
// before unlocking cosmetic outfit outfitIdx. Already unlocked outfits cost 0.
func (p *Profile) UnlockOutfit(outfitIdx uint8) (int, error) {
	p.EnsureEconomyInitialized()
	idx := outfitIdx % protocol.OutfitCount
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
		{id: "zenith-blade", name: "天穹之刃"},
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
	rules := data.Gacha()
	cost := rules.CostPerPull * count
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
		stars := rules.Roll(nextRand(), int(p.Economy.WishPity5), int(p.Economy.WishPity4))
		var item WishPullItem
		switch stars {
		case 5:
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
		case 4:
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
	// A currency reward that would pass its cap refuses the whole exchange before anything is paid.
	if c, ok := currencyByKind(ex.RewardKind); ok {
		after := p.Balance(c) + ex.RewardCount
		if ex.CostKind == ex.RewardKind {
			after -= ex.CostAmount
		}
		if after > CurrencyCap(c) {
			return "", fmt.Errorf("%s将超过上限 %d，无法兑换", CurrencyName(c), CurrencyCap(c))
		}
	}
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
		p.creditGold(ex.RewardCount)
		return fmt.Sprintf("兑换成功：+%d 金币", ex.RewardCount), nil
	case "crystals":
		p.Credit(CurrencyCrystals, ex.RewardCount)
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

// ItemQty is a quantity of one item, for capacity checks over several deliveries at once.
type ItemQty struct {
	ItemID string
	Qty    int
}

// ErrNoRoomForDelivery refuses an action whose item rewards would fit neither the Bag nor the mail queue: nothing is charged or consumed, so the reward is never lost.
var ErrNoRoomForDelivery = errors.New("行囊已满且邮箱待收队列已满，无法接收物品：请先整理背包或领取邮件")

// CanDeliverItems reports whether every entry of items can be delivered without loss by the bag-then-mail grant path (AddBagItemOrMail, grantItem): either the mail queue has room for the letters the whole delivery could need, or everything fits the Bag outright, counting freeSlots more empty slots the caller is about to free (a trade's own outgoing stacks). Each item stacks up to its own max stack (items.yaml maxStack) and never into a stack of the other bind state. Unknown items do not fit.
func (p *Profile) CanDeliverItems(items []ItemQty, freeSlots int) bool {
	letters := 0
	for _, it := range items {
		if it.Qty > 0 {
			letters += (it.Qty + maxMailItemCount - 1) / maxMailItemCount
		}
	}
	if letters == 0 {
		return true
	}
	if p.CanQueueMail(letters) {
		return true
	}
	return p.bagFitsAll(items, freeSlots)
}

// bagFitsAll reports whether all of items fit the Bag at once: partial stacks of the same item and bind state are topped up first, then each item needs ceil(rest / maxStack) empty slots out of the empty slots plus freeSlots.
func (p *Profile) bagFitsAll(items []ItemQty, freeSlots int) bool {
	if p.Bag == nil {
		return false
	}
	empty := freeSlots
	for i := range p.Bag.Len() {
		if p.Bag.Slot(i).Empty() {
			empty++
		}
	}
	// Several entries of one item share its partial stacks, so they are summed first.
	merged := make([]ItemQty, 0, len(items))
	for _, it := range items {
		if it.Qty <= 0 {
			continue
		}
		if i := slices.IndexFunc(merged, func(m ItemQty) bool { return m.ItemID == it.ItemID }); i >= 0 {
			merged[i].Qty += it.Qty
			continue
		}
		merged = append(merged, it)
	}
	need := 0
	for _, it := range merged {
		def, ok := p.bundle.Items.Item(it.ItemID)
		if !ok {
			return false
		}
		maxStack := def.EffectiveMaxStack()
		bound := p.effectiveSoulbound(it.ItemID, false)
		rest := it.Qty
		for i := range p.Bag.Len() {
			st := p.Bag.Slot(i)
			if rest > 0 && !st.Empty() && st.Item == it.ItemID && p.BagBound[i] == bound && st.Count < maxStack {
				rest -= min(rest, maxStack-st.Count)
			}
		}
		need += (rest + maxStack - 1) / maxStack
	}
	return need <= empty
}

// HasDeliveredMail reports whether an idempotent letter with MailRecord.Ref ref was already delivered to p.
func (p *Profile) HasDeliveredMail(ref string) bool {
	return ref != "" && slices.Contains(p.Economy.DeliveredRefs, ref)
}

// PushMail delivers a new mail to the front of the character's mailbox, keeping at most protocol.MaxMailItems visible letters. Only claimed or attachment-free letters are ever evicted; when every slot still holds unclaimed attachments the new letter waits in the persisted MailOverflow queue and moves in as soon as a slot frees up. When that queue already holds MaxMailOverflow letters the letter is refused with ErrMailQueueFull and nothing changes.
func (p *Profile) PushMail(m MailRecord) error {
	return p.pushMail(m, false)
}

// PushSettlementMail is PushMail for a settlement letter whose value already left another character (COD proceeds, a returned COD item, a refund): it is never refused, so it may grow the MailOverflow queue past MaxMailOverflow. Only the courier's forced deliveries use it; each one is paid for by a real trade, which bounds the growth.
func (p *Profile) PushSettlementMail(m MailRecord) {
	_ = p.pushMail(m, true)
}

func (p *Profile) pushMail(m MailRecord, force bool) error {
	p.EnsureEconomyInitialized()
	if m.Ref != "" && p.HasDeliveredMail(m.Ref) {
		// Already delivered (a redelivery after a restart): report success so the sender drops its copy.
		return nil
	}
	if !force && !p.CanQueueMail(1) {
		return ErrMailQueueFull
	}
	if m.Ref != "" {
		refs := append(p.Economy.DeliveredRefs, m.Ref)
		if len(refs) > MaxDeliveredMailRefs {
			refs = slices.Clone(refs[len(refs)-MaxDeliveredMailRefs:])
		}
		p.Economy.DeliveredRefs = refs
	}
	if m.ID == 0 || p.mailIDInUse(m.ID) {
		m.ID = p.nextFreeMailID()
	}
	m = m.normalized()
	now := p.Now()
	if m.Date == "" {
		m.Date = now.Format("01/02")
	}
	// The MailExpiry clock starts when the letter reaches this mailbox; a returned letter starts a fresh 30 days at its sender.
	m.SentAt = now.Unix()
	p.Economy.MailOverflow = append(p.Economy.MailOverflow, m)
	p.refillMailbox()
	return nil
}

// mailIDInUse reports whether a visible or queued letter already has id.
func (p *Profile) mailIDInUse(id uint16) bool {
	for _, m := range p.Economy.Mails {
		if m.ID == id {
			return true
		}
	}
	for _, m := range p.Economy.MailOverflow {
		if m.ID == id {
			return true
		}
	}
	return false
}

// nextFreeMailID hands out the next non-zero mail ID not used by any letter, wrapping from 65535 back to 100.
func (p *Profile) nextFreeMailID() uint16 {
	for {
		if p.Economy.NextMailID < 100 {
			p.Economy.NextMailID = 100
		}
		id := p.Economy.NextMailID
		p.Economy.NextMailID++
		if !p.mailIDInUse(id) {
			return id
		}
	}
}

// ensureMailIDs gives letters saved without an ID (by older builds) a fresh non-zero ID, so every letter can be addressed by ID.
func (p *Profile) ensureMailIDs() {
	for _, list := range [][]MailRecord{p.Economy.Mails, p.Economy.MailOverflow} {
		for i := range list {
			if list[i].ID == 0 {
				list[i].ID = p.nextFreeMailID()
			}
		}
	}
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
		// The MailExpiry clock runs only while the player can see the letter: a letter that waited in the queue starts its 30 days when it becomes visible.
		next.SentAt = p.Now().Unix()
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

// AuctionDeposit is the non-refundable listing fee (a gold sink) for a shared Auction House listing with the given buyout: AuctionFeePct of the buyout, at least 2 Gold.
func AuctionDeposit(buyout uint32) uint32 {
	return max(2, buyout*AuctionFeePct/100)
}

// AuctionCut is the auction house's AuctionFeePct cut (a gold sink) taken from a sale price before the seller is paid.
func AuctionCut(price uint32) uint32 {
	return price * AuctionFeePct / 100
}

// DefaultAuctionBuyout is the buyout the Auction House suggests for count of itemID when the seller does not name a price: the item's market value (ItemMarketValue).
func (p *Profile) DefaultAuctionBuyout(itemID string, count int) uint32 {
	return uint32(p.ItemMarketValue(itemID, count))
}

// EscrowBagItemForAuction takes the whole unbound stack in bagSlot out of the Bag into Auction House escrow and charges the AuctionDeposit for buyout. The caller registers the listing in the shared Auction House; if that fails it must call ReturnAuctionEscrow.
func (p *Profile) EscrowBagItemForAuction(bagSlot int, buyout uint32) (itemID string, qty uint16, deposit uint32, err error) {
	if bagSlot < 0 || bagSlot >= BagSize {
		return "", 0, 0, fmt.Errorf("无效背包格子")
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", 0, 0, fmt.Errorf("该背包格为空")
	}
	if p.BagBound[bagSlot] {
		return "", 0, 0, fmt.Errorf("已绑定物品无法上架拍卖行")
	}
	if buyout < 1 {
		return "", 0, 0, fmt.Errorf("一口价必须大于 0")
	}
	deposit = AuctionDeposit(buyout)
	if p.Gold < int(deposit) {
		return "", 0, 0, fmt.Errorf("押金不足（上架需 %d 金押金）", deposit)
	}
	itemID, count := st.Item, st.Count
	if _, err := p.Bag.RemoveAt(bagSlot, count); err != nil {
		return "", 0, 0, err
	}
	p.Gold -= int(deposit)
	return itemID, uint16(count), deposit, nil
}

// ReturnAuctionEscrow undoes EscrowBagItemForAuction when the listing could not be registered: the deposit is refunded and the item goes back to the Bag (or Mailbox).
func (p *Profile) ReturnAuctionEscrow(itemID string, qty uint16, deposit uint32) {
	p.creditGold(int(deposit))
	p.AddBagItemOrMail(itemID, int(qty), "拍卖行", "上架失败退回")
}

// VendorAuctionStock returns the NPC vendor listings the shared Auction House offers in limited daily supply, priced so buying one and selling it to a merchant can never turn a profit.
func (p *Profile) VendorAuctionStock() []AuctionRecord {
	return p.seedAuctions()
}

// TakeLegacyAuctions empties the private Auction House copy older builds kept in each save. It returns the character's own listings (to move into the shared Auction House or mail back) and refund letters for gold this character had bid on the private NPC listings.
func (p *Profile) TakeLegacyAuctions() (mine []AuctionRecord, refunds []MailRecord) {
	for _, a := range p.Economy.Auctions {
		if a.IsMine {
			mine = append(mine, a)
			continue
		}
		if strings.EqualFold(a.HighestBidder, p.Name) && a.Bid > 0 {
			refunds = append(refunds, MailRecord{
				Sender:  "拍卖行",
				Subject: fmt.Sprintf("竞价退还：%d 金", a.Bid),
				Body:    "拍卖行已升级为全服共享交易，你在旧行情拍品上的领先出价已全额退还。",
				Gold:    a.Bid,
			})
		}
	}
	p.Economy.Auctions = nil
	return mine, refunds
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

// MailIndexByID returns the current mailbox index of the visible letter with the given ID, or -1. IDs are stable while letters move, so a client action addressed by ID cannot hit a different letter after new mail arrived.
func (p *Profile) MailIndexByID(id uint16) int {
	p.EnsureEconomyInitialized()
	if id == 0 {
		return -1
	}
	for i, m := range p.Economy.Mails {
		if m.ID == id {
			return i
		}
	}
	return -1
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
	if m.Gold > 0 && p.Gold-int(m.CODGold) > MaxGold-int(m.Gold) {
		return m, fmt.Errorf("持有金币将超过上限 %d，请先存入仓库再领取", MaxGold)
	}
	if !p.CreditFits(CurrencyCrystals, int(m.Crystals)) {
		return m, fmt.Errorf("星辉结晶将超过上限 %d，暂时无法领取", MaxCrystals)
	}
	items := m.Attachments()
	for _, it := range items {
		if _, known := p.bundle.Items.Item(it.ItemID); !known {
			return m, fmt.Errorf("progression: unknown mail item %q", it.ItemID)
		}
	}
	if !p.mailItemsFit(items) {
		return m, fmt.Errorf("行囊空间不足以容纳全部 %d 组附件，请先整理背包再领取", len(items))
	}
	return m, nil
}

// mailItemsFit reports, without changing anything, whether every stack of items fits the Bag at once (each with its own bind state), by adding them all to the Bag and rolling the Bag back.
func (p *Profile) mailItemsFit(items []MailItem) bool {
	if len(items) == 0 {
		return true
	}
	if p.Bag == nil {
		return false
	}
	saved, savedBound := p.Bag.Snapshot(), p.BagBound
	err := p.addMailItems(items)
	if rerr := p.Bag.Restore(saved); rerr != nil {
		panic(fmt.Sprintf("progression: roll back bag after mail fit check: %v", rerr))
	}
	p.BagBound = savedBound
	return err == nil
}

// addMailItems adds every stack of items to the Bag, all or nothing: when one stack does not fit, the Bag is rolled back to its state before the call and the error returned.
func (p *Profile) addMailItems(items []MailItem) error {
	if len(items) == 0 {
		return nil
	}
	saved, savedBound := p.Bag.Snapshot(), p.BagBound
	for _, it := range items {
		if err := p.addBagStrict(it.ItemID, int(it.Count), it.Bound); err != nil {
			if rerr := p.Bag.Restore(saved); rerr != nil {
				panic(fmt.Sprintf("progression: roll back bag after failed mail claim: %v", rerr))
			}
			p.BagBound = savedBound
			return err
		}
	}
	return nil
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
	// Every item stack lands in the Bag or none does, before any currency moves, so a claim is all-or-nothing.
	items := m.Attachments()
	if err := p.addMailItems(items); err != nil {
		return MailClaim{}, fmt.Errorf("行囊空间不足以容纳全部附件，请先整理背包再领取")
	}
	for _, it := range items {
		itemName := it.ItemID
		if def, ok := p.bundle.Items.Item(it.ItemID); ok {
			itemName = def.Name
		}
		parts = append(parts, fmt.Sprintf("%s ×%d", itemName, it.Count))
	}
	claim := MailClaim{}
	if m.CODGold > 0 {
		p.Gold -= int(m.CODGold)
		claim.CODPaid = m.CODGold
		claim.CODSender = m.SenderName
	}
	if m.Gold > 0 {
		p.creditGold(int(m.Gold))
		parts = append([]string{fmt.Sprintf("+%d 金", m.Gold)}, parts...)
	}
	if m.Crystals > 0 {
		p.Credit(CurrencyCrystals, int(m.Crystals))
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
			totalItems += m.AttachedItemCount()
		}
	}
	p.refillMailbox()
	return claimed, totalGold, totalCrystals, totalItems
}

// ErrMailHasAttachment refuses deleting a letter whose gold, crystals or items were not claimed yet.
var ErrMailHasAttachment = errors.New("请先领取附件")

// DeleteMail removes mail idx and lets a queued overflow letter move in. A letter that still carries unclaimed attachments is refused with ErrMailHasAttachment, except an unpaid Cash-on-Delivery letter: deleting it refuses the delivery. An unpaid player COD letter is returned: the caller forwards the record's item back to SenderName (see CODReturnMail). Unpaid COD from NPC/system senders is simply discarded with no charge.
func (p *Profile) DeleteMail(idx int) error {
	p.EnsureEconomyInitialized()
	if idx < 0 || idx >= len(p.Economy.Mails) {
		return fmt.Errorf("无效邮件编号")
	}
	if m := p.Economy.Mails[idx]; m.hasAttachment() && m.CODGold == 0 {
		return ErrMailHasAttachment
	}
	p.Economy.Mails = append(p.Economy.Mails[:idx], p.Economy.Mails[idx+1:]...)
	p.refillMailbox()
	return nil
}

// IsUnpaidPlayerCOD reports whether m is an unclaimed Cash-on-Delivery letter from a real player whose item must go back to the sender if refused.
func (m MailRecord) IsUnpaidPlayerCOD() bool {
	return m.CODGold > 0 && !m.Claimed && m.SenderName != "" && len(m.Attachments()) > 0
}

// CODReturnMail builds the system letter that returns refused COD letter m's items to its sender. The letter's date and expiry are stamped when it is delivered.
func CODReturnMail(m MailRecord, refusedBy string) MailRecord {
	return MailRecord{
		Sender:  "跨服驿站",
		Subject: "付费取件被拒收退回",
		Body:    fmt.Sprintf("%s 拒收了你的付费取件邮件，附件物品已原样退回。", refusedBy),
		Items:   slices.Clone(m.Attachments()),
	}
}

// ReturnedMail builds the letter that carries expired player letter m's gold and items back to its sender (m.SenderName) after recipient left it unclaimed for MailExpiry. An unpaid Cash-on-Delivery price is dropped: nothing was paid. The returned letter is marked Returned and has no player sender, so it is deleted rather than returned again when it expires in turn.
func ReturnedMail(m MailRecord, recipient string) MailRecord {
	return MailRecord{
		Sender:   "跨服驿站",
		Subject:  fmt.Sprintf("退信：寄给 %s 的邮件逾期未领取", recipient),
		Body:     fmt.Sprintf("你寄给 %s 的邮件 %d 天内未被领取，金币与附件已原样退回。", recipient, int(MailExpiry/(24*time.Hour))),
		Gold:     m.Gold,
		Crystals: m.Crystals,
		Items:    slices.Clone(m.Attachments()),
		Returned: true,
	}
}

// SentMailRefund builds the system letter returning the postage, gold and items of sent letter m (as returned by SendMail) to its sender after delivering it to recipient failed for reason.
func SentMailRefund(m MailRecord, recipient, reason string) MailRecord {
	return MailRecord{
		Sender:  "跨服驿站",
		Subject: "邮件投递失败退回",
		Body:    fmt.Sprintf("寄给 %s 的邮件未能送达（%s），邮资与附件已退回。", recipient, reason),
		Gold:    min(m.Gold, uint32(MaxGold)) + MailPostageGold,
		Items:   slices.Clone(m.Attachments()),
	}
}

// CODRefundMail builds the system letter returning COD gold paidBy paid when the proceeds could not reach seller (for example a deleted character).
func CODRefundMail(gold uint32, seller, reason string) MailRecord {
	return MailRecord{
		Sender:  "跨服驿站",
		Subject: fmt.Sprintf("付费取件货款退回：%d 金", gold),
		Body:    fmt.Sprintf("付费取件货款无法送达寄件人 %s（%s），已原路退回。", seller, reason),
		Gold:    gold,
	}
}

// RefundCOD credits COD gold back to the claimant (capped at MaxGold) when the proceeds could not be forwarded right away.
func (p *Profile) RefundCOD(gold uint32) {
	p.creditGold(int(min(gold, uint32(MaxGold))))
}

// CODPaymentMail builds the system letter paying COD proceeds gold to the sender after paidBy claimed the item.
func CODPaymentMail(gold uint32, paidBy string) MailRecord {
	return MailRecord{
		Sender:  "跨服驿站",
		Subject: fmt.Sprintf("付费取件货款：%d 金", gold),
		Body:    fmt.Sprintf("%s 已支付你的付费取件货款，金币见附件。", paidBy),
		Gold:    gold,
	}
}

// StripLocalRealm trims recipient and removes a trailing "-"+LocalRealmName, the suffix the mail UI shows after local characters, so "Name-晨曦之境" addresses the local character Name.
func StripLocalRealm(recipient string) string {
	recipient = strings.TrimSpace(recipient)
	if base, ok := strings.CutSuffix(recipient, "-"+LocalRealmName); ok {
		return strings.TrimSpace(base)
	}
	return recipient
}

// SendMail is SendMailItems with at most one Bag slot (bagSlot < 0 attaches no item).
func (p *Profile) SendMail(recipient string, gold int, bagSlot int, codGold int) (MailRecord, error) {
	var slots []int
	if bagSlot >= 0 {
		slots = []int{bagSlot}
	}
	return p.SendMailItems(recipient, gold, slots, codGold)
}

// ErrTooManyAttachments refuses a letter with more than MaxMailAttachments item stacks.
var ErrTooManyAttachments = fmt.Errorf("每封邮件最多附带 %d 组物品", MaxMailAttachments)

// SendMailItems deducts postage (MailPostageGold), optional Gold, and the whole unbound stacks in up to MaxMailAttachments distinct Bag slots, returning the sent MailRecord payload so the server can deliver it to a live, cross-room or offline character. Every slot is validated before anything moves, so an invalid slot (empty, bound, repeated, out of range) refuses the whole letter and nothing is removed or charged. Gold and codGold must lie in [0, MaxGold]; a Cash-on-Delivery letter must carry at least one item.
func (p *Profile) SendMailItems(recipient string, gold int, bagSlots []int, codGold int) (MailRecord, error) {
	p.EnsureEconomyInitialized()
	recipient = StripLocalRealm(recipient)
	if recipient == "" {
		return MailRecord{}, fmt.Errorf("收件人不能为空")
	}
	if CanonicalName(recipient) == CanonicalName(p.Name) {
		return MailRecord{}, fmt.Errorf("不能给自己寄信")
	}
	// Both amounts end up in uint32 mail fields and gold is added to the postage, so anything outside [0, MaxGold] is refused before any arithmetic can overflow.
	if gold < 0 || codGold < 0 || gold > MaxGold || codGold > MaxGold {
		return MailRecord{}, fmt.Errorf("金额无效")
	}
	if len(bagSlots) > MaxMailAttachments {
		return MailRecord{}, ErrTooManyAttachments
	}
	if codGold > 0 && len(bagSlots) == 0 {
		return MailRecord{}, fmt.Errorf("付费取件必须附带一件背包物品")
	}
	// Compared as gold > Gold-postage so the check itself cannot overflow.
	if p.Gold < MailPostageGold || gold > p.Gold-MailPostageGold {
		return MailRecord{}, fmt.Errorf("金币不足（邮资 %d 金 + 附带 %d 金，当前持有 %d 金）", MailPostageGold, gold, p.Gold)
	}
	totalCost := MailPostageGold + gold
	items := make([]MailItem, 0, len(bagSlots))
	for i, slot := range bagSlots {
		if slot < 0 || slot >= BagSize {
			return MailRecord{}, fmt.Errorf("无效背包格子")
		}
		if slices.Contains(bagSlots[:i], slot) {
			return MailRecord{}, fmt.Errorf("同一背包格不能重复附带")
		}
		st := p.Bag.Slot(slot)
		if st.Empty() {
			return MailRecord{}, fmt.Errorf("所选背包格 %d 为空", slot+1)
		}
		if p.BagBound[slot] {
			return MailRecord{}, fmt.Errorf("已绑定物品无法邮寄")
		}
		items = append(items, MailItem{ItemID: st.Item, Count: uint16(st.Count)})
	}
	// Every slot was validated above, so the removals below take exactly the stacks recorded in items.
	for _, slot := range bagSlots {
		if _, err := p.Bag.RemoveAt(slot, p.Bag.Slot(slot).Count); err != nil {
			panic(fmt.Sprintf("progression: remove validated mail slot %d: %v", slot, err))
		}
	}
	if len(items) == 0 {
		items = nil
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
		Date:       p.Now().Format("01/02"),
		Subject:    subject,
		Body:       body,
		Gold:       uint32(gold),
		Items:      items,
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
	// Gold is a uint32 bounded by SendMail; it is converted before the add (never MailPostageGold+uint32 wrapping) and credited with the MaxGold cap.
	p.creditGold(MailPostageGold)
	p.creditGold(int(min(m.Gold, uint32(MaxGold))))
	for _, it := range m.Attachments() {
		p.AddBagItemOrMail(it.ItemID, int(it.Count), "跨服驿站", "邮件投递失败退回")
	}
}

// ExpiredMail is one letter an expiry sweep took out of the mailbox: Return is the letter to deliver to Recipient (the original sender), or Recipient is empty when the letter was simply deleted.
type ExpiredMail struct {
	Letter    MailRecord
	Recipient string
	Return    MailRecord
}

// SweepExpiredMail removes every visible letter whose MailExpiry has passed at the profile's server clock (Now) and lets queued letters move in. Queued (MailOverflow) letters never expire: the player has not seen them yet, and refillMailbox restarts their clock when they become visible. An expired player letter that still carries gold or items yields a ReturnedMail for its sender; an expired system letter, a returned letter, and a letter with nothing left to claim are deleted and never returned. Unstamped letters (SentAt 0) are stamped now instead of expiring.
func (p *Profile) SweepExpiredMail() []ExpiredMail {
	p.EnsureEconomyInitialized()
	now := p.Now()
	var out []ExpiredMail
	sweep := func(list []MailRecord) []MailRecord {
		kept := list[:0]
		for _, m := range list {
			if m.SentAt == 0 {
				m.SentAt = now.Unix()
			}
			if now.Before(m.ExpiresAt()) {
				kept = append(kept, m)
				continue
			}
			e := ExpiredMail{Letter: m}
			if !m.IsSystemMail() && !m.Returned && (m.hasAttachment() || (!m.Claimed && m.CODGold > 0)) {
				e.Recipient = m.SenderName
				e.Return = ReturnedMail(m, p.Name)
			}
			out = append(out, e)
		}
		return kept
	}
	p.Economy.Mails = sweep(p.Economy.Mails)
	if len(out) > 0 {
		p.refillMailbox()
	}
	return out
}
