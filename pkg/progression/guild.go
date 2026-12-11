package progression

import (
	"fmt"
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
