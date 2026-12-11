package progression

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/quest"
)

const (
	// GuildMaxLevel is the maximum level a guild can reach.
	GuildMaxLevel uint16 = 10
	// GuildMaxPerkLevel is the maximum rank for each of the 4 Guild Tech perks.
	GuildMaxPerkLevel uint8 = 5
	// GuildCreateGoldCost is the gold cost to found a custom guild.
	GuildCreateGoldCost = 100
	// GuildDonateGoldCost is the gold cost per guild donation.
	GuildDonateGoldCost = 50
	// GuildMaxMembers caps the roster of one shared guild.
	GuildMaxMembers = 40
)

// Guild rank identifiers.
const (
	GuildRankInitiate uint8 = 0 // 见习
	GuildRankMember   uint8 = 1 // 成员
	GuildRankElite    uint8 = 2 // 精英
	GuildRankOfficer  uint8 = 3 // 副会长
	GuildRankLeader   uint8 = 4 // 会长
)

// GuildRankCount is the number of guild ranks (GuildRankInitiate..GuildRankLeader).
const GuildRankCount = 5

// Guild rank permission flags (GuildRankPerm.Flags). The leader always holds every permission without withdraw limits.
const (
	GuildPermInvite uint8 = 1 << iota
	GuildPermKick
	GuildPermPromote
	GuildPermEditMOTD
	GuildPermBankWithdraw
	// GuildPermAll is every configurable permission.
	GuildPermAll = GuildPermInvite | GuildPermKick | GuildPermPromote | GuildPermEditMOTD | GuildPermBankWithdraw
)

// GuildRankPerm is what one guild rank may do: the permission flags and the guild bank withdraw limits per member per UTC day (gold and item count).
type GuildRankPerm struct {
	Flags       uint8  `json:"flags"`
	GoldPerDay  uint32 `json:"goldPerDay,omitempty"`
	ItemsPerDay uint16 `json:"itemsPerDay,omitempty"`
}

// Has reports whether the rank holds every flag in want.
func (r GuildRankPerm) Has(want uint8) bool { return r.Flags&want == want }

// DefaultGuildRankPerms are the permissions of a guild whose leader never configured its ranks (index = rank).
var DefaultGuildRankPerms = [GuildRankCount]GuildRankPerm{
	GuildRankInitiate: {},
	GuildRankMember:   {Flags: GuildPermBankWithdraw, GoldPerDay: 50, ItemsPerDay: 1},
	GuildRankElite:    {Flags: GuildPermInvite | GuildPermBankWithdraw, GoldPerDay: 200, ItemsPerDay: 3},
	GuildRankOfficer:  {Flags: GuildPermAll, GoldPerDay: 1000, ItemsPerDay: 10},
	GuildRankLeader:   {Flags: GuildPermAll, GoldPerDay: math.MaxUint32, ItemsPerDay: math.MaxUint16},
}

// Guild bank limits.
const (
	// GuildBankSlots is the number of item stacks the guild bank holds.
	GuildBankSlots = 32
	// GuildBankStackMax caps one guild bank stack.
	GuildBankStackMax = 999
	// GuildBankMaxGold caps the guild bank's gold.
	GuildBankMaxGold = 100_000_000
	// GuildBankLogCap is how many bank transactions the guild keeps (oldest dropped first).
	GuildBankLogCap = 100
)

// Guild bank transaction kinds (GuildBankTx.Kind).
const (
	GuildTxDeposit  uint8 = 1
	GuildTxWithdraw uint8 = 2
)

// GuildBankSlot is one item stack in the guild bank.
type GuildBankSlot struct {
	ItemID string `json:"itemId"`
	Count  uint16 `json:"count"`
}

// GuildBankTx is one guild bank transaction: who moved how much gold (ItemID empty) or how many of an item, and when (unix seconds).
type GuildBankTx struct {
	At     int64  `json:"at"`
	Member string `json:"member"`
	Kind   uint8  `json:"kind"`
	ItemID string `json:"itemId,omitempty"`
	Count  uint32 `json:"count"`
}

// GuildWithdrawDay is one member's guild bank withdrawals on UTC day Day.
type GuildWithdrawDay struct {
	Day   string `json:"day"`
	Gold  uint32 `json:"gold,omitempty"`
	Items uint16 `json:"items,omitempty"`
}

// GuildState is one character's view of its shared guild. Name, Tag, Notice, Rank, Level, XP, Funds and PerkLevels mirror the server guild registry (see ApplyGuildRecord); Contrib, CheckInCount and CheckedInToday are this character's own progress.
type GuildState struct {
	Name           string   `json:"name,omitempty"`
	Tag            string   `json:"tag,omitempty"`
	Notice         string   `json:"notice,omitempty"`
	Rank           uint8    `json:"rank,omitempty"`
	Level          uint16   `json:"level,omitempty"`
	XP             uint32   `json:"xp,omitempty"`
	Funds          uint32   `json:"funds,omitempty"`
	Contrib        uint32   `json:"contrib,omitempty"`
	CheckInCount   uint16   `json:"checkInCount,omitempty"`
	CheckedInToday bool     `json:"checkedInToday,omitempty"`
	PerkLevels     [4]uint8 `json:"perkLevels,omitempty"`
}

// legacyPresetGuildNames are the NPC guilds older builds let every character "join" privately. They never existed as shared guilds, so saved memberships in them are dropped on login.
var legacyPresetGuildNames = [...]string{"晨星守望", "银翼议会", "星落圣团"}

// GuildPerkDef describes one passive guild technology bonus applied to StatBonuses.
type GuildPerkDef struct {
	ID         string
	Name       string
	Desc       string
	BonusLabel string
	HPPerLv    float64
	PowerPerLv float64
	SpeedPerLv float64
	CritPerLv  float64
}

// GuildPerks defines the 4 authoritative guild technologies (indices 0..3).
var GuildPerks = [4]GuildPerkDef{
	{
		ID:         "sanctuary-vitality",
		Name:       "圣殿庇佑",
		Desc:       "强化全员生命上限，显著提升高难秘境容错率。",
		BonusLabel: "最大生命 +35 / 级",
		HPPerLv:    35,
	},
	{
		ID:         "starlight-might",
		Name:       "星辉战意",
		Desc:       "提升全员攻击与治疗强度，加快首领击杀速度。",
		BonusLabel: "攻击强度 +8 / 级",
		PowerPerLv: 8,
	},
	{
		ID:         "windrunner-stride",
		Name:       "疾风步履",
		Desc:       "增强全员基础移动速度，便于跑图与躲避首领红圈。",
		BonusLabel: "移动速度 +0.15 / 级",
		SpeedPerLv: 0.15,
	},
	{
		ID:         "radiant-precision",
		Name:       "圣光暴击",
		Desc:       "提高全员技能暴击率，触发更高爆发伤害。",
		BonusLabel: "暴击率 +1.5% / 级",
		CritPerLv:  0.015,
	},
}

// GuildShopItemDef defines one real item purchasable with Guild Contribution points.
type GuildShopItemDef struct {
	ItemID      string
	Count       int
	ContribCost uint32
	MinGuildLv  uint16
}

// GuildShopItems is the authoritative guild store inventory (indices 0..5).
var GuildShopItems = [6]GuildShopItemDef{
	{ItemID: "health-potion", Count: 3, ContribCost: 50, MinGuildLv: 1},
	{ItemID: "mana-potion", Count: 3, ContribCost: 50, MinGuildLv: 1},
	{ItemID: "aether-shard", Count: 5, ContribCost: 80, MinGuildLv: 1},
	{ItemID: "sakura-bow", Count: 1, ContribCost: 220, MinGuildLv: 2},
	{ItemID: "ribbon-cape", Count: 1, ContribCost: 260, MinGuildLv: 2},
	{ItemID: "royal-tower-shield", Count: 1, ContribCost: 320, MinGuildLv: 3},
}

// GuildXPForNextLevel returns the XP required to advance from level to level+1.
func GuildXPForNextLevel(level uint16) uint32 {
	if level < 1 {
		level = 1
	}
	return 200 + uint32(level-1)*140
}

// GuildPerkUpgradeCost returns the Guild Funds cost to raise a perk from curLv to curLv+1.
func GuildPerkUpgradeCost(curLv uint8) uint32 {
	return 120 + uint32(curLv)*80
}

// SanitizeGuildName trims and clamps a guild name (16 runes) and tag (4 runes; defaults to the first two runes of the name).
func SanitizeGuildName(name, tag string) (string, string, error) {
	name = strings.TrimSpace(name)
	tag = strings.TrimSpace(tag)
	if name == "" {
		return "", "", fmt.Errorf("公会名不能为空")
	}
	if len([]rune(name)) > 16 {
		name = string([]rune(name)[:16])
	}
	if tag == "" {
		runes := []rune(name)
		if len(runes) > 2 {
			runes = runes[:2]
		}
		tag = string(runes)
	} else if len([]rune(tag)) > 4 {
		tag = string([]rune(tag)[:4])
	}
	for _, legacy := range legacyPresetGuildNames {
		if CanonicalName(name) == CanonicalName(legacy) {
			return "", "", fmt.Errorf("公会名「%s」为保留名称", name)
		}
	}
	return name, tag, nil
}

// InGuild reports whether the character currently belongs to a guild.
func (p *Profile) InGuild() bool {
	return strings.TrimSpace(p.Guild.Name) != ""
}

// contributeGuild queues guild-wide XP and funds this character earned for its guild.
func (p *Profile) contributeGuild(xp, funds uint32) {
	if !p.InGuild() {
		return
	}
	p.guildXPDelta += xp
	p.guildFundsDelta += funds
}

// TakeGuildContribution returns and clears the guild XP and funds queued since the last call, for the server to add to the shared guild.
func (p *Profile) TakeGuildContribution() (xp, funds uint32) {
	xp, funds = p.guildXPDelta, p.guildFundsDelta
	p.guildXPDelta, p.guildFundsDelta = 0, 0
	return xp, funds
}

// ApplyGuildRecord mirrors the shared guild g (where the character holds rank) into p.Guild, keeping the character's own contribution and check-in progress while it stays in the same guild. A nil g clears the membership.
func (p *Profile) ApplyGuildRecord(g *GuildRecord, rank uint8) {
	if g == nil {
		if p.InGuild() {
			p.Guild = GuildState{}
			p.guildXPDelta, p.guildFundsDelta = 0, 0
		}
		return
	}
	same := CanonicalName(p.Guild.Name) == g.Key()
	contrib, count := p.Guild.Contrib, p.Guild.CheckInCount
	if !same {
		contrib, count = 0, 0
		p.guildXPDelta, p.guildFundsDelta = 0, 0
		if !p.GuildStarterGranted {
			p.GuildStarterGranted = true
			contrib = 120
			if rank == GuildRankLeader {
				contrib = 150
			}
		}
	}
	p.Guild = GuildState{
		Name:           g.Name,
		Tag:            g.Tag,
		Notice:         g.Notice,
		Rank:           rank,
		Level:          max(1, g.Level),
		XP:             g.XP,
		Funds:          g.Funds,
		Contrib:        contrib,
		CheckInCount:   count,
		CheckedInToday: p.GuildCheckInDate == DailyCycleKey(time.Now()),
		PerkLevels:     g.Perks,
	}
}

// LegacyGuild reports the guild membership saved by older builds, where every guild was a private copy inside one character's save. A custom guild this character led is returned as a GuildRecord (with this character as its only member) so the server can register it as a real shared guild; preset NPC guilds and non-leader memberships return ok false.
func (p *Profile) LegacyGuild() (GuildRecord, bool) {
	if !p.InGuild() || p.Guild.Rank != GuildRankLeader {
		return GuildRecord{}, false
	}
	for _, legacy := range legacyPresetGuildNames {
		if CanonicalName(p.Guild.Name) == CanonicalName(legacy) {
			return GuildRecord{}, false
		}
	}
	return GuildRecord{
		Name:      p.Guild.Name,
		Tag:       p.Guild.Tag,
		Notice:    p.Guild.Notice,
		Level:     max(1, p.Guild.Level),
		XP:        p.Guild.XP,
		Funds:     p.Guild.Funds,
		Perks:     p.Guild.PerkLevels,
		CreatedAt: time.Now().Unix(),
		Members:   []GuildMember{{Name: p.Name, Rank: GuildRankLeader, JoinedAt: time.Now().Unix()}},
	}, true
}

// ChargeGuildFounding deducts GuildCreateGoldCost (a gold sink) for founding a guild.
func (p *Profile) ChargeGuildFounding() error {
	if p.InGuild() {
		return fmt.Errorf("已在公会中，请先退出当前公会")
	}
	if p.Gold < GuildCreateGoldCost {
		return fmt.Errorf("创建公会需要 %d 金币", GuildCreateGoldCost)
	}
	p.Gold -= GuildCreateGoldCost
	return nil
}

// GuildCheckIn performs the daily guild check-in: the character earns Contrib and bonus Gold, and queues guild XP and funds for the shared guild.
func (p *Profile) GuildCheckIn() error {
	if !p.InGuild() {
		return fmt.Errorf("progression: not in a guild")
	}
	now := time.Now()
	p.EnsureQuestCycles(now)
	today := DailyCycleKey(now)
	if p.Guild.CheckedInToday || p.GuildCheckInDate == today {
		p.Guild.CheckedInToday = true
		return fmt.Errorf("progression: already checked in today")
	}
	p.Guild.CheckedInToday = true
	p.GuildCheckInDate = today
	p.Guild.CheckInCount++
	p.Guild.Contrib += 60
	p.creditGold(20)
	p.contributeGuild(60, 50)
	p.RecordQuestEvent(quest.Collected{Item: "social-act", Amount: 1}.Event())
	return nil
}

// GuildDonateGold donates 50 Gold: +100 personal Contrib, and +90 funds and +90 XP queued for the shared guild.
func (p *Profile) GuildDonateGold() error {
	if !p.InGuild() {
		return fmt.Errorf("progression: not in a guild")
	}
	if p.Gold < GuildDonateGoldCost {
		return fmt.Errorf("progression: need %d gold to donate", GuildDonateGoldCost)
	}
	p.Gold -= GuildDonateGoldCost
	p.Guild.Contrib += 100
	p.Achievements.Stats.GuildDonates++
	p.contributeGuild(90, 90)
	return nil
}

// GuildBuyShopItem purchases one item from GuildShopItems using personal Guild Contribution; the shared guild's level gates the stock.
func (p *Profile) GuildBuyShopItem(shopIdx int) (string, int, error) {
	if !p.InGuild() {
		return "", 0, fmt.Errorf("progression: not in a guild")
	}
	if shopIdx < 0 || shopIdx >= len(GuildShopItems) {
		return "", 0, fmt.Errorf("progression: invalid guild shop index %d", shopIdx)
	}
	entry := GuildShopItems[shopIdx]
	if p.Guild.Level < entry.MinGuildLv {
		return "", 0, fmt.Errorf("progression: requires guild level %d", entry.MinGuildLv)
	}
	if p.Guild.Contrib < entry.ContribCost {
		return "", 0, fmt.Errorf("progression: need %d contribution", entry.ContribCost)
	}
	if err := p.AddBagItemStrict(entry.ItemID, entry.Count); err != nil {
		return "", 0, err
	}
	p.Guild.Contrib -= entry.ContribCost
	name := entry.ItemID
	if def, ok := p.bundle.Items.Item(entry.ItemID); ok && def.Name != "" {
		name = def.Name
	}
	return name, entry.Count, nil
}

// AwardGuildDungeonBonus grants personal Contribution upon clearing a dungeon and queues guild XP and funds for the shared guild.
func (p *Profile) AwardGuildDungeonBonus(difficulty uint8) {
	if !p.InGuild() {
		return
	}
	d := uint32(difficulty % 3)
	p.Guild.Contrib += 30 + d*20
	p.contributeGuild(40+d*25, 30+d*20)
}

// ---- guild ranks, permissions and bank ----

// Guild permission and bank errors.
var (
	ErrGuildPermission    = errors.New("公会职位权限不足")
	ErrGuildWithdrawLimit = errors.New("已达今日公会银行取出上限")
	ErrGuildBankEmpty     = errors.New("公会银行余额不足")
	ErrGuildBankFull      = errors.New("公会银行已满")
)

// RankPerm returns the permissions of rank in g: the leader holds every permission without limits, other ranks use g.RankPerms or DefaultGuildRankPerms.
func (g GuildRecord) RankPerm(rank uint8) GuildRankPerm {
	if rank >= GuildRankLeader {
		return DefaultGuildRankPerms[GuildRankLeader]
	}
	if len(g.RankPerms) == GuildRankCount {
		return g.RankPerms[rank]
	}
	return DefaultGuildRankPerms[rank]
}

// SetRankPerm configures rank (below the leader) with perm.
func (g *GuildRecord) SetRankPerm(rank uint8, perm GuildRankPerm) error {
	if rank >= GuildRankLeader {
		return fmt.Errorf("会长权限不可修改")
	}
	if len(g.RankPerms) != GuildRankCount {
		g.RankPerms = append([]GuildRankPerm(nil), DefaultGuildRankPerms[:]...)
	}
	perm.Flags &= GuildPermAll
	g.RankPerms[rank] = perm
	return nil
}

// MemberRank returns the rank of the member with canonical name key.
func (g GuildRecord) MemberRank(key string) (uint8, bool) {
	if i := g.Member(key); i >= 0 {
		return g.Members[i].Rank, true
	}
	return 0, false
}

// Can reports whether the member with canonical name key holds permission flag want.
func (g GuildRecord) Can(key string, want uint8) bool {
	rank, ok := g.MemberRank(key)
	return ok && g.RankPerm(rank).Has(want)
}

func (g *GuildRecord) logTx(now time.Time, member string, kind uint8, itemID string, count uint32) {
	g.BankLog = append(g.BankLog, GuildBankTx{At: now.Unix(), Member: member, Kind: kind, ItemID: itemID, Count: count})
	if over := len(g.BankLog) - GuildBankLogCap; over > 0 {
		g.BankLog = append(g.BankLog[:0:0], g.BankLog[over:]...)
	}
}

// withdrawnToday returns key's withdrawals on now's UTC day.
func (g GuildRecord) withdrawnToday(key string, now time.Time) GuildWithdrawDay {
	day := DailyCycleKey(now)
	if w, ok := g.Withdrawn[key]; ok && w.Day == day {
		return w
	}
	return GuildWithdrawDay{Day: day}
}

// WithdrawRemaining returns how much gold and how many items member key may still take out of the bank today.
func (g GuildRecord) WithdrawRemaining(key string, now time.Time) (gold uint32, items uint16) {
	rank, ok := g.MemberRank(key)
	if !ok {
		return 0, 0
	}
	perm := g.RankPerm(rank)
	if !perm.Has(GuildPermBankWithdraw) {
		return 0, 0
	}
	used := g.withdrawnToday(key, now)
	if used.Gold < perm.GoldPerDay {
		gold = perm.GoldPerDay - used.Gold
	}
	if used.Items < perm.ItemsPerDay {
		items = perm.ItemsPerDay - used.Items
	}
	return gold, items
}

func (g *GuildRecord) noteWithdraw(key string, now time.Time, gold uint32, items uint16) {
	used := g.withdrawnToday(key, now)
	used.Gold += gold
	used.Items += items
	if g.Withdrawn == nil {
		g.Withdrawn = make(map[string]GuildWithdrawDay)
	}
	day := used.Day
	for k, w := range g.Withdrawn {
		if w.Day != day {
			delete(g.Withdrawn, k)
		}
	}
	g.Withdrawn[key] = used
}

// DepositGold adds amount gold to the bank on behalf of member display (any member may deposit).
func (g *GuildRecord) DepositGold(display string, amount uint32, now time.Time) error {
	if amount == 0 {
		return fmt.Errorf("存入金额必须大于 0")
	}
	if g.Member(CanonicalName(display)) < 0 {
		return ErrGuildPermission
	}
	if uint64(g.BankGold)+uint64(amount) > GuildBankMaxGold {
		return ErrGuildBankFull
	}
	g.BankGold += amount
	g.logTx(now, display, GuildTxDeposit, "", amount)
	return nil
}

// WithdrawGold takes amount gold out of the bank for member display, enforcing its rank's withdraw permission and daily gold limit.
func (g *GuildRecord) WithdrawGold(display string, amount uint32, now time.Time) error {
	key := CanonicalName(display)
	if amount == 0 {
		return fmt.Errorf("取出金额必须大于 0")
	}
	if !g.Can(key, GuildPermBankWithdraw) {
		return ErrGuildPermission
	}
	if left, _ := g.WithdrawRemaining(key, now); amount > left {
		return fmt.Errorf("%w（今日剩余 %d 金）", ErrGuildWithdrawLimit, left)
	}
	if amount > g.BankGold {
		return ErrGuildBankEmpty
	}
	g.BankGold -= amount
	g.noteWithdraw(key, now, amount, 0)
	g.logTx(now, display, GuildTxWithdraw, "", amount)
	return nil
}

// BankRoomFor reports whether count of itemID fits into the bank.
func (g GuildRecord) BankRoomFor(itemID string, count int) bool {
	room := 0
	for _, s := range g.Bank {
		if s.ItemID == itemID {
			room += GuildBankStackMax - int(s.Count)
		}
	}
	room += (GuildBankSlots - len(g.Bank)) * GuildBankStackMax
	return count > 0 && room >= count
}

// DepositItem stores count of itemID in the bank on behalf of member display, topping up existing stacks first.
func (g *GuildRecord) DepositItem(display, itemID string, count int, now time.Time) error {
	if itemID == "" || count <= 0 {
		return fmt.Errorf("无效的存入物品")
	}
	if g.Member(CanonicalName(display)) < 0 {
		return ErrGuildPermission
	}
	if !g.BankRoomFor(itemID, count) {
		return ErrGuildBankFull
	}
	left := count
	for i := range g.Bank {
		if left == 0 {
			break
		}
		if g.Bank[i].ItemID != itemID {
			continue
		}
		add := min(left, GuildBankStackMax-int(g.Bank[i].Count))
		g.Bank[i].Count += uint16(add)
		left -= add
	}
	for left > 0 {
		add := min(left, GuildBankStackMax)
		g.Bank = append(g.Bank, GuildBankSlot{ItemID: itemID, Count: uint16(add)})
		left -= add
	}
	g.logTx(now, display, GuildTxDeposit, itemID, uint32(count))
	return nil
}

// WithdrawItem takes count items (0 or more than the stack = the whole stack) from bank slot for member display, enforcing its rank's withdraw permission and daily item limit. It returns the item ID and the number taken.
func (g *GuildRecord) WithdrawItem(display string, slot, count int, now time.Time) (string, int, error) {
	key := CanonicalName(display)
	if slot < 0 || slot >= len(g.Bank) {
		return "", 0, fmt.Errorf("无效的公会银行格子")
	}
	if count <= 0 || count > int(g.Bank[slot].Count) {
		count = int(g.Bank[slot].Count)
	}
	if !g.Can(key, GuildPermBankWithdraw) {
		return "", 0, ErrGuildPermission
	}
	if _, left := g.WithdrawRemaining(key, now); count > int(left) {
		return "", 0, fmt.Errorf("%w（今日剩余 %d 件）", ErrGuildWithdrawLimit, left)
	}
	itemID := g.Bank[slot].ItemID
	g.Bank[slot].Count -= uint16(count)
	if g.Bank[slot].Count == 0 {
		g.Bank = append(g.Bank[:slot:slot], g.Bank[slot+1:]...)
	}
	g.noteWithdraw(key, now, 0, uint16(count))
	g.logTx(now, display, GuildTxWithdraw, itemID, uint32(count))
	return itemID, count, nil
}

// TakeBagStackForGuildBank removes count items (0 = the whole stack) of the unbound stack in bagSlot for a guild bank deposit. The caller must give them back with AddBagItemOrMail if the deposit fails.
func (p *Profile) TakeBagStackForGuildBank(bagSlot, count int) (string, int, error) {
	if bagSlot < 0 || bagSlot >= BagSize {
		return "", 0, fmt.Errorf("无效背包格子")
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", 0, fmt.Errorf("该背包格为空")
	}
	if p.BagBound[bagSlot] {
		return "", 0, fmt.Errorf("已绑定物品无法存入公会银行")
	}
	if count <= 0 || count > st.Count {
		count = st.Count
	}
	itemID := st.Item
	if _, err := p.Bag.RemoveAt(bagSlot, count); err != nil {
		return "", 0, err
	}
	return itemID, count, nil
}
