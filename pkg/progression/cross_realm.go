package progression

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
)

const (
	// LocalRealmName is the player's home server realm.
	LocalRealmName = "晨曦之境"
	// MaxRaidCompanions is the maximum number of teammates alongside the player in a 10-player Raid.
	MaxRaidCompanions = 9
)

// ConnectedRealms lists all 5 realms connected in the cross-realm battle-group.
var ConnectedRealms = [5]string{
	LocalRealmName,
	"风鸣群岛",
	"龙脊雪域",
	"星陨之巅",
	"翡翠圣域",
}

// CrossRealmListingCategory classifies a premade group on the Cross-Realm Recruitment Board.
type CrossRealmListingCategory uint8

const (
	XRealmCatDungeon CrossRealmListingCategory = 0 // 五人地下城
	XRealmCatMPlus   CrossRealmListingCategory = 1 // 史诗秘境 M+
	XRealmCatRaid    CrossRealmListingCategory = 2 // 十人团队副本
)

// CrossRealmListingDef describes one active premade squad listed from another server realm.
type CrossRealmListingDef struct {
	ID         string
	Title      string
	Realm      string
	Leader     string
	Category   CrossRealmListingCategory
	IsRaid     bool
	TargetWing uint8
	TargetDiff uint8
	KeyLevel   uint8
	LootMode   uint8
	MinLv      uint16
	PingMs     uint16
	Desc       string
	Members    []PartyMemberRecord
}

// CrossRealmListings holds 6 active cross-realm premade groups across 5-player
// Dungeons, Mythic+ Keystones, and 10-player Raid wings.
var CrossRealmListings = [6]CrossRealmListingDef{
	{
		ID:         "xr-spire-normal",
		Title:      "潮汐神殿 · 跨服速通车",
		Realm:      "风鸣群岛",
		Leader:     "铁砧",
		Category:   XRealmCatDungeon,
		IsRaid:     false,
		TargetWing: 0,
		TargetDiff: data.DiffNormal,
		LootMode:   PartyLootNeed,
		MinLv:      1,
		PingMs:     24,
		Desc:       "跨服日常速刷潮汐女妖，缺 1~2 位直接开打，不挑职业！",
		Members: []PartyMemberRecord{
			{Name: "铁砧", Realm: "风鸣群岛", Class: 0, Level: 11, Ready: true},
			{Name: "白芷", Realm: "翡翠圣域", Class: 1, Level: 10, Ready: true},
			{Name: "岚雀", Realm: "风鸣群岛", Class: 2, Level: 12, Ready: true},
		},
	},
	{
		ID:         "xr-frost-heroic",
		Title:      "寒霜圣殿 · 英雄转火稳过队",
		Realm:      "龙脊雪域",
		Leader:     "诺艾尔",
		Category:   XRealmCatDungeon,
		IsRaid:     false,
		TargetWing: 1,
		TargetDiff: data.DiffHeroic,
		LootMode:   PartyLootNeed,
		MinLv:      3,
		PingMs:     31,
		Desc:       "P2 秒转冰霜晶柱、及时驱散霜蚀，欢迎跨服萌新与老手。",
		Members: []PartyMemberRecord{
			{Name: "诺艾尔", Realm: "龙脊雪域", Class: 0, Level: 12, Ready: true},
			{Name: "芭芭拉", Realm: "风鸣群岛", Class: 1, Level: 12, Ready: true},
			{Name: "绯音", Realm: "星陨之巅", Class: 2, Level: 11, Ready: true},
		},
	},
	{
		ID:         "xr-astral-mplus",
		Title:      "星陨圣殿 +7 层 · 跨服限时冲层",
		Realm:      "星陨之巅",
		Leader:     "霜刃",
		Category:   XRealmCatMPlus,
		IsRaid:     false,
		TargetWing: 2,
		TargetDiff: data.DiffMythicPlus,
		KeyLevel:   7,
		LootMode:   PartyLootNeed,
		MinLv:      5,
		PingMs:     28,
		Desc:       "本周狂暴 + 易爆词缀，优先转火易爆虚空珠，冲击 S 级速通！",
		Members: []PartyMemberRecord{
			{Name: "霜刃", Realm: "星陨之巅", Class: 0, Level: 13, Ready: true},
			{Name: "月见草", Realm: "龙脊雪域", Class: 1, Level: 14, Ready: true},
			{Name: "莫娜", Realm: "星陨之巅", Class: 2, Level: 13, Ready: true},
			{Name: "琥珀糖", Realm: "风鸣群岛", Class: 2, Level: 12, Ready: true},
		},
	},
	{
		ID:         "xr-raid-b1",
		Title:      "星穹深渊 · 10 人跨服教学团 (1/3)",
		Realm:      "翡翠圣域",
		Leader:     "诺艾尔",
		Category:   XRealmCatRaid,
		IsRaid:     true,
		TargetWing: 3,
		TargetDiff: data.DiffNormal,
		LootMode:   PartyLootNeed,
		MinLv:      5,
		PingMs:     26,
		Desc:       "一号首领深渊守门者，双坦换坦教学 + 语音指挥，缺最后 1 人发车！",
		Members: []PartyMemberRecord{
			{Name: "诺艾尔", Realm: "翡翠圣域", Class: 0, Level: 12, Ready: true},
			{Name: "铁砧", Realm: "风鸣群岛", Class: 0, Level: 11, Ready: true},
			{Name: "芭芭拉", Realm: "翡翠圣域", Class: 1, Level: 12, Ready: true},
			{Name: "白芷", Realm: "龙脊雪域", Class: 1, Level: 11, Ready: true},
			{Name: "莫娜", Realm: "星陨之巅", Class: 2, Level: 12, Ready: true},
			{Name: "岚雀", Realm: "风鸣群岛", Class: 2, Level: 12, Ready: true},
			{Name: "绯音", Realm: "翡翠圣域", Class: 2, Level: 11, Ready: true},
			{Name: "星语", Realm: "龙脊雪域", Class: 2, Level: 11, Ready: true},
		},
	},
	{
		ID:         "xr-raid-b2",
		Title:      "霜焰双子 · 英雄 10 人跨服开荒团 (2/3)",
		Realm:      "龙脊雪域",
		Leader:     "铁砧",
		Category:   XRealmCatRaid,
		IsRaid:     true,
		TargetWing: 4,
		TargetDiff: data.DiffHeroic,
		LootMode:   PartyLootNeed,
		MinLv:      7,
		PingMs:     33,
		Desc:       "已过老一，直推二号首领霜焰双子，会分摊与贴内圈躲冲击波即来！",
		Members: []PartyMemberRecord{
			{Name: "铁砧", Realm: "龙脊雪域", Class: 0, Level: 13, Ready: true},
			{Name: "霜刃", Realm: "星陨之巅", Class: 0, Level: 13, Ready: true},
			{Name: "月见草", Realm: "龙脊雪域", Class: 1, Level: 14, Ready: true},
			{Name: "清露", Realm: "风鸣群岛", Class: 1, Level: 12, Ready: true},
			{Name: "刻晴", Realm: "星陨之巅", Class: 2, Level: 14, Ready: true},
			{Name: "莫娜", Realm: "翡翠圣域", Class: 2, Level: 13, Ready: true},
			{Name: "岚雀", Realm: "风鸣群岛", Class: 2, Level: 13, Ready: true},
			{Name: "青羽", Realm: "龙脊雪域", Class: 2, Level: 12, Ready: true},
		},
	},
	{
		ID:         "xr-raid-b3",
		Title:      "蚀星主宰 · 史诗 10 人全通冲榜团 (3/3)",
		Realm:      "星陨之巅",
		Leader:     "刻晴",
		Category:   XRealmCatRaid,
		IsRaid:     true,
		TargetWing: 5,
		TargetDiff: data.DiffMythic,
		LootMode:   PartyLootMaster,
		MinLv:      9,
		PingMs:     29,
		Desc:       "终极首领蚀星主宰三阶段狂暴伐木，稳定打断审判 + 速清易爆虚空珠！",
		Members: []PartyMemberRecord{
			{Name: "诺艾尔", Realm: "星陨之巅", Class: 0, Level: 15, Ready: true},
			{Name: "霜刃", Realm: "龙脊雪域", Class: 0, Level: 14, Ready: true},
			{Name: "芭芭拉", Realm: "星陨之巅", Class: 1, Level: 15, Ready: true},
			{Name: "月见草", Realm: "翡翠圣域", Class: 1, Level: 14, Ready: true},
			{Name: "刻晴", Realm: "星陨之巅", Class: 2, Level: 15, Ready: true},
			{Name: "莫娜", Realm: "风鸣群岛", Class: 2, Level: 15, Ready: true},
			{Name: "绯音", Realm: "龙脊雪域", Class: 2, Level: 14, Ready: true},
			{Name: "星语", Realm: "翡翠圣域", Class: 2, Level: 14, Ready: true},
			{Name: "琥珀糖", Realm: "风鸣群岛", Class: 2, Level: 14, Ready: true},
		},
	},
}

// Extended cross-realm adventurer pool for 10-player Raid Finder & Cross-Realm Auto-Fill.
var crossRealmAdventurerPool = []struct {
	Name  string
	Realm string
	Class uint8
	Level uint16
}{
	{Name: "诺艾尔", Realm: "风鸣群岛", Class: 0, Level: 12},
	{Name: "铁砧", Realm: "龙脊雪域", Class: 0, Level: 12},
	{Name: "霜刃", Realm: "星陨之巅", Class: 0, Level: 13},
	{Name: "磐石", Realm: "翡翠圣域", Class: 0, Level: 11},
	{Name: "芭芭拉", Realm: "风鸣群岛", Class: 1, Level: 12},
	{Name: "白芷", Realm: "翡翠圣域", Class: 1, Level: 11},
	{Name: "月见草", Realm: "龙脊雪域", Class: 1, Level: 13},
	{Name: "清露", Realm: "星陨之巅", Class: 1, Level: 11},
	{Name: "莫娜", Realm: "星陨之巅", Class: 2, Level: 13},
	{Name: "岚雀", Realm: "风鸣群岛", Class: 2, Level: 12},
	{Name: "绯音", Realm: "龙脊雪域", Class: 2, Level: 12},
	{Name: "星语", Realm: "翡翠圣域", Class: 2, Level: 11},
	{Name: "刻晴", Realm: "星陨之巅", Class: 2, Level: 14},
	{Name: "琥珀糖", Realm: "风鸣群岛", Class: 2, Level: 12},
	{Name: "青羽", Realm: "龙脊雪域", Class: 2, Level: 12},
	{Name: "千织", Realm: "翡翠圣域", Class: 2, Level: 13},
}

// RaidFinderBonus computes authoritative Raid Finder (10-player LFR) completion rewards.
func RaidFinderBonus(diff uint8, dailyFirst bool, callToArms bool) (gold, xp, shards int) {
	switch diff % data.DifficultyCount {
	case data.DiffHeroic:
		gold, xp, shards = 240, 250, 6
	case data.DiffMythic:
		gold, xp, shards = 340, 320, 9
	case data.DiffMythicPlus:
		gold, xp, shards = 440, 400, 12
	default:
		gold, xp, shards = 160, 180, 4
	}
	if dailyFirst {
		gold = gold * 3 / 2
		xp = xp * 3 / 2
		shards += 3
	}
	if callToArms {
		gold += 90
		shards += 2
	}
	return gold, xp, shards
}

// RollRandomRaidBoss rolls a Raid Boss index (0..2) for Random Raid Finder,
// preferring an undefeated boss in the current lockout when available.
func (p *Profile) RollRandomRaidBoss(diff uint8, entropy uint64) uint8 {
	mask := p.Instance.RaidBossMask[diff%data.DifficultyCount]
	var undefeated []uint8
	for b := uint8(0); b < data.RaidBossCount; b++ {
		if mask&(1<<b) == 0 {
			undefeated = append(undefeated, b)
		}
	}
	if len(undefeated) > 0 {
		return undefeated[int(entropy%uint64(len(undefeated)))]
	}
	return uint8(entropy % data.RaidBossCount)
}

// BuildMatchedRaidSquad assembles 9 cross-realm matched teammates so the player
// plus teammates form an exact 10-player Raid roster (2 Tanks, 2 Healers, 6 DPS).
func (p *Profile) BuildMatchedRaidSquad(assignedRole uint8, entropy uint64, extraHumans []PartyMemberRecord) []PartyMemberRecord {
	out := make([]PartyMemberRecord, 0, MaxRaidCompanions)
	used := make(map[string]bool, 16)
	used[strings.ToLower(strings.TrimSpace(p.Name))] = true

	var counts [3]int
	counts[assignedRole%3]++

	addMember := func(m PartyMemberRecord) bool {
		if len(out) >= MaxRaidCompanions {
			return false
		}
		key := strings.ToLower(strings.TrimSpace(m.Name))
		if key == "" || used[key] {
			return false
		}
		used[key] = true
		m.Class = m.Class % 3
		if m.Level < 1 {
			m.Level = uint16(max(1, p.Level))
		}
		if m.Realm == "" {
			m.Realm = LocalRealmName
		}
		m.Ready = true
		out = append(out, m)
		counts[m.Class]++
		return true
	}

	for _, hm := range extraHumans {
		addMember(hm)
	}
	if p.Party.Active {
		for _, pm := range p.Party.Members {
			addMember(pm)
		}
	}

	fillRole := func(role uint8, target int) {
		n := len(crossRealmAdventurerPool)
		for counts[role] < target && len(out) < MaxRaidCompanions {
			picked := false
			start := int((entropy + uint64(len(out)*5+int(role)*3)) % uint64(n))
			for off := range n {
				c := crossRealmAdventurerPool[(start+off)%n]
				if c.Class%3 != role {
					continue
				}
				lvl := c.Level
				if uint16(p.Level) > lvl {
					lvl = uint16(p.Level)
				}
				if addMember(PartyMemberRecord{Name: c.Name, Realm: c.Realm, Class: c.Class, Level: lvl, Ready: true}) {
					picked = true
					break
				}
			}
			if !picked {
				break
			}
		}
	}

	// Target classic 10-player Raid composition: 2 Tanks, 2 Healers, 6 DPS.
	fillRole(0, 2)
	fillRole(1, 2)
	fillRole(2, 6)
	for len(out) < MaxRaidCompanions {
		prev := len(out)
		fillRole(2, 10)
		fillRole(0, 10)
		fillRole(1, 10)
		if len(out) == prev {
			break
		}
	}
	return out
}

// ApplyMatchedRaidSquad activates p.Party as a 10-player Cross-Realm Raid group
// targeting Raid Boss bossIdx (0..2) at difficulty diff (0..3).
func (p *Profile) ApplyMatchedRaidSquad(bossIdx, diff uint8, isRandom bool, members []PartyMemberRecord) {
	b := bossIdx % data.RaidBossCount
	d := diff % data.DifficultyCount
	lootMode := uint8(PartyLootNeed)
	if p.Party.Active {
		lootMode = p.Party.LootMode % 3
	}
	prefix := "团本匹配 · "
	if isRandom {
		prefix = "随机团本 · "
	}
	n := min(len(members), MaxRaidCompanions)
	copied := make([]PartyMemberRecord, n)
	copy(copied, members[:n])
	for i := range copied {
		copied[i].Ready = true
		if copied[i].Realm == "" {
			copied[i].Realm = ConnectedRealms[(i+1)%len(ConnectedRealms)]
		}
	}
	p.Party = PartyState{
		Active:     true,
		Name:       prefix + data.RaidBosses[b].Name,
		Realm:      LocalRealmName,
		TargetWing: data.RaidWingStart + b,
		TargetDiff: d,
		LootMode:   lootMode,
		ReadyCheck: true,
		CrossRealm: true,
		IsRaid:     true,
		Members:    copied,
	}
}

// JoinCrossRealmListing joins one of the active Cross-Realm premade squads.
func (p *Profile) JoinCrossRealmListing(idx int) (CrossRealmListingDef, error) {
	if idx < 0 || idx >= len(CrossRealmListings) {
		return CrossRealmListingDef{}, fmt.Errorf("progression: invalid cross-realm listing %d", idx)
	}
	l := CrossRealmListings[idx]
	maxComp := MaxPartyCompanions
	if l.IsRaid {
		maxComp = MaxRaidCompanions
	}
	n := min(len(l.Members), maxComp)
	members := make([]PartyMemberRecord, n)
	copy(members, l.Members[:n])
	p.Party = PartyState{
		Active:     true,
		Name:       l.Title,
		Realm:      l.Realm,
		TargetWing: l.TargetWing,
		TargetDiff: l.TargetDiff,
		LootMode:   l.LootMode,
		ReadyCheck: true,
		CrossRealm: true,
		IsRaid:     l.IsRaid,
		Members:    members,
	}
	if l.TargetDiff == data.DiffMythicPlus && l.KeyLevel >= MinKeystoneLevel {
		p.SetKeystoneLevel(l.KeyLevel)
	}
	return l, nil
}

// ToggleCrossRealmListing publishes or delists the character's current squad on
// the Cross-Realm Recruitment Board (creating a party first if needed).
func (p *Profile) ToggleCrossRealmListing() bool {
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	p.Party.ListedCrossRealm = !p.Party.ListedCrossRealm
	if p.Party.ListedCrossRealm {
		p.Party.CrossRealm = true
		if p.Party.Realm == "" {
			p.Party.Realm = LocalRealmName
		}
	}
	return p.Party.ListedCrossRealm
}

// TogglePartyRaidMode converts the active squad between a 5-player Dungeon party
// and a 10-player Raid group, updating TargetWing cleanly when switching.
func (p *Profile) TogglePartyRaidMode() bool {
	if !p.Party.Active {
		p.CreateParty(data.RaidWingStart, 0)
		p.Party.IsRaid = true
		p.Party.CrossRealm = true
		return true
	}
	p.Party.IsRaid = !p.Party.IsRaid
	if p.Party.IsRaid {
		if p.Party.TargetWing < data.RaidWingStart {
			p.Party.TargetWing = data.RaidWingStart
		}
	} else {
		if p.Party.TargetWing >= data.RaidWingStart {
			p.Party.TargetWing = 0
		}
		if len(p.Party.Members) > MaxPartyCompanions {
			p.Party.Members = p.Party.Members[:MaxPartyCompanions]
		}
	}
	return p.Party.IsRaid
}

// CrossRealmAutoFill fills missing slots in the current 5-player Dungeon party
// or 10-player Raid group with cross-realm adventurers matching required roles.
func (p *Profile) CrossRealmAutoFill(entropy uint64) int {
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	p.Party.CrossRealm = true
	if p.Party.Realm == "" {
		p.Party.Realm = LocalRealmName
	}
	before := len(p.Party.Members)
	if p.Party.IsRaid {
		p.Party.Members = p.BuildMatchedRaidSquad(p.Class, entropy, nil)
	} else {
		p.Party.Members = p.BuildMatchedSquad(p.Class, entropy, nil)
	}
	p.Party.ReadyCheck = true
	return max(0, len(p.Party.Members)-before)
}

// InviteCrossRealmPlayer parses "Name-Realm" (or "Name") and recruits the player
// into the current party/raid, marking CrossRealm=true when from another realm.
func (p *Profile) InviteCrossRealmPlayer(spec string) (name, realm string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", "", fmt.Errorf("progression: empty invite target")
	}
	name = spec
	realm = LocalRealmName
	if before, after, ok := strings.Cut(spec, "-"); ok {
		name = strings.TrimSpace(before)
		if r := strings.TrimSpace(after); r != "" {
			realm = r
		}
	}
	if name == "" {
		return "", "", fmt.Errorf("progression: empty player name")
	}
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	maxComp := MaxPartyCompanions
	if p.Party.IsRaid {
		maxComp = MaxRaidCompanions
	}
	if len(p.Party.Members) >= maxComp {
		return name, realm, fmt.Errorf("progression: squad is full")
	}
	for _, m := range p.Party.Members {
		if strings.EqualFold(m.Name, name) {
			return name, realm, fmt.Errorf("progression: %q already in squad", name)
		}
	}
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	p.Party.Members = append(p.Party.Members, PartyMemberRecord{
		Name:  name,
		Realm: realm,
		Class: uint8(sum % 3),
		Level: uint16(max(1, p.Level+sum%3)),
		Ready: true,
	})
	if realm != LocalRealmName {
		p.Party.CrossRealm = true
	}
	return name, realm, nil
}
