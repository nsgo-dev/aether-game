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
)

// Guild rank identifiers.
const (
	GuildRankInitiate uint8 = 0 // 见习
	GuildRankMember   uint8 = 1 // 成员
	GuildRankElite    uint8 = 2 // 精英
	GuildRankOfficer  uint8 = 3 // 副会长
	GuildRankLeader   uint8 = 4 // 会长
)

// GuildState holds one character's persisted guild membership, progression,
// funds, contribution points, daily check-in flag, and 4 passive tech perks.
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

// GuildPresetDef defines one of the Sanctuary's joinable guilds.
type GuildPresetDef struct {
	Name        string
	Tag         string
	Alliance    string
	Motto       string
	Notice      string
	BaseLevel   uint16
	BaseFunds   uint32
	MemberCount int
	BasePerks   [4]uint8
}

// GuildPresets lists the 3 curated Sanctuary guilds players can join immediately.
var GuildPresets = [3]GuildPresetDef{
	{
		Name:        "晨星守望",
		Tag:         "晨星",
		Alliance:    "晨曦联盟",
		Motto:       "每周三、五 20:00 秘境开荒，欢迎萌新与老手同行。",
		Notice:      "本周目标：潮汐神殿与寒霜圣殿英雄全通！每日签到捐献可加速升级圣殿科技。",
		BaseLevel:   3,
		BaseFunds:   220,
		MemberCount: 46,
		BasePerks:   [4]uint8{1, 1, 0, 0},
	},
	{
		Name:        "银翼议会",
		Tag:         "银翼",
		Alliance:    "风鸣远征",
		Motto:       "专注探索、采集、锻造与轻松休闲社交。",
		Notice:      "周末组织风鸣群岛宝箱与神瞳全收集活动，公会商店已补货强化碎片。",
		BaseLevel:   2,
		BaseFunds:   180,
		MemberCount: 38,
		BasePerks:   [4]uint8{1, 0, 1, 0},
	},
	{
		Name:        "星落圣团",
		Tag:         "星落",
		Alliance:    "星穹秘境",
		Motto:       "冲击史诗 M+ 速通榜单，高配坦克治疗齐全。",
		Notice:      "星陨圣殿史诗 M+ 冲榜中，优先点满星辉战意与圣光暴击科技！",
		BaseLevel:   4,
		BaseFunds:   260,
		MemberCount: 52,
		BasePerks:   [4]uint8{1, 1, 0, 1},
	},
}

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

// InGuild reports whether the character currently belongs to a guild.
func (p *Profile) InGuild() bool {
	if p.Guild.Name == "" {
		return false
	}
	return strings.TrimSpace(p.Guild.Name) != ""
}

// addGuildXP adds XP to the character's guild and handles automatic level-ups.
func (p *Profile) addGuildXP(amount uint32) bool {
	if !p.InGuild() || amount == 0 {
		return false
	}
	if p.Guild.Level < 1 {
		p.Guild.Level = 1
	}
	p.Guild.XP += amount
	leveled := false
	for p.Guild.Level < GuildMaxLevel {
		need := GuildXPForNextLevel(p.Guild.Level)
		if p.Guild.XP < need {
			break
		}
		p.Guild.XP -= need
		p.Guild.Level++
		p.Guild.Funds += 100
		leveled = true
	}
	return leveled
}

// JoinGuildPreset joins one of the 3 curated Sanctuary guilds.
func (p *Profile) JoinGuildPreset(idx int) (string, error) {
	if idx < 0 || idx >= len(GuildPresets) {
		return "", fmt.Errorf("progression: invalid guild preset %d", idx)
	}
	pr := GuildPresets[idx]
	today := DailyCycleKey(time.Now())
	starterContrib := uint32(0)
	if !p.GuildStarterGranted {
		starterContrib = 120
		p.GuildStarterGranted = true
	}
	p.Guild = GuildState{
		Name:           pr.Name,
		Tag:            pr.Tag,
		Notice:         pr.Notice,
		Rank:           GuildRankMember,
		Level:          pr.BaseLevel,
		XP:             60,
		Funds:          pr.BaseFunds,
		Contrib:        starterContrib,
		CheckedInToday: p.GuildCheckInDate == today,
		PerkLevels:     pr.BasePerks,
	}
	return pr.Name, nil
}

// CreateGuild founds a new custom guild, promoting the character to Guild Leader.
func (p *Profile) CreateGuild(name, tag string) (string, error) {
	name = strings.TrimSpace(name)
	tag = strings.TrimSpace(tag)
	if name == "" {
		return "", fmt.Errorf("progression: guild name cannot be empty")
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
	if p.Gold < GuildCreateGoldCost {
		return "", fmt.Errorf("progression: need %d gold to create guild", GuildCreateGoldCost)
	}
	p.Gold -= GuildCreateGoldCost
	today := DailyCycleKey(time.Now())
	starterContrib := uint32(0)
	if !p.GuildStarterGranted {
		starterContrib = 150
		p.GuildStarterGranted = true
	}
	p.Guild = GuildState{
		Name:           name,
		Tag:            tag,
		Notice:         fmt.Sprintf("欢迎加入「%s」！每日签到与捐献可提升公会等级并解锁全员科技加成。", name),
		Rank:           GuildRankLeader,
		Level:          1,
		XP:             0,
		Funds:          150,
		Contrib:        starterContrib,
		CheckedInToday: p.GuildCheckInDate == today,
	}
	return name, nil
}

// LeaveGuild exits the character's current guild.
func (p *Profile) LeaveGuild() error {
	if !p.InGuild() {
		return fmt.Errorf("progression: not in a guild")
	}
	p.Guild = GuildState{}
	return nil
}

// GuildCheckIn performs the daily guild check-in, granting Contrib, Funds, XP, and bonus Gold.
func (p *Profile) GuildCheckIn() (leveled bool, err error) {
	if !p.InGuild() {
		return false, fmt.Errorf("progression: not in a guild")
	}
	now := time.Now()
	p.EnsureQuestCycles(now)
	today := DailyCycleKey(now)
	if p.Guild.CheckedInToday || p.GuildCheckInDate == today {
		p.Guild.CheckedInToday = true
		return false, fmt.Errorf("progression: already checked in today")
	}
	p.Guild.CheckedInToday = true
	p.GuildCheckInDate = today
	p.Guild.CheckInCount++
	p.Guild.Contrib += 60
	p.Guild.Funds += 50
	p.Gold += 20
	p.RecordQuestEvent(quest.Collected{Item: "social-act", Amount: 1}.Event())
	return p.addGuildXP(60), nil
}

// GuildDonateGold donates 50 Gold to the guild for +100 Contrib, +90 Funds, and +90 Guild XP.
func (p *Profile) GuildDonateGold() (leveled bool, err error) {
	if !p.InGuild() {
		return false, fmt.Errorf("progression: not in a guild")
	}
	if p.Gold < GuildDonateGoldCost {
		return false, fmt.Errorf("progression: need %d gold to donate", GuildDonateGoldCost)
	}
	p.Gold -= GuildDonateGoldCost
	p.Guild.Contrib += 100
	p.Guild.Funds += 90
	p.Achievements.Stats.GuildDonates++
	return p.addGuildXP(90), nil
}

// GuildUpgradePerk spends Guild Funds to upgrade one of the 4 passive guild tech perks.
func (p *Profile) GuildUpgradePerk(perkIdx int) (string, uint8, error) {
	if !p.InGuild() {
		return "", 0, fmt.Errorf("progression: not in a guild")
	}
	if perkIdx < 0 || perkIdx >= len(GuildPerks) {
		return "", 0, fmt.Errorf("progression: invalid guild perk %d", perkIdx)
	}
	cur := p.Guild.PerkLevels[perkIdx]
	if cur >= GuildMaxPerkLevel {
		return GuildPerks[perkIdx].Name, cur, fmt.Errorf("progression: perk already max level")
	}
	cost := GuildPerkUpgradeCost(cur)
	if p.Guild.Funds < cost {
		return GuildPerks[perkIdx].Name, cur, fmt.Errorf("progression: need %d guild funds", cost)
	}
	p.Guild.Funds -= cost
	p.Guild.PerkLevels[perkIdx] = cur + 1
	p.Guild.Contrib += 30
	_ = p.addGuildXP(40)
	return GuildPerks[perkIdx].Name, cur + 1, nil
}

// GuildBuyShopItem purchases one item from GuildShopItems using personal Guild Contribution.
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

// GuildSetNotice updates the guild announcement (sanitized to 120 runes).
func (p *Profile) GuildSetNotice(text string) error {
	if !p.InGuild() {
		return fmt.Errorf("progression: not in a guild")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("progression: empty guild notice")
	}
	if runes := []rune(text); len(runes) > 120 {
		text = string(runes[:120])
	}
	p.Guild.Notice = text
	return nil
}

// AwardGuildDungeonBonus grants Guild XP, Funds, and personal Contribution upon clearing a dungeon.
func (p *Profile) AwardGuildDungeonBonus(difficulty uint8) {
	if !p.InGuild() {
		return
	}
	d := uint32(difficulty % 3)
	p.Guild.Contrib += 30 + d*20
	p.Guild.Funds += 30 + d*20
	_ = p.addGuildXP(40 + d*25)
}
