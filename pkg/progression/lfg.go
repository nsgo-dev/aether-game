package progression

import (
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Extended Sanctuary adventurer roster used by Dungeon Finder to always form a
// full 5-player trinity squad (1 Tank, 1 Healer, 3 DPS) without duplicate names.
var lfgAdventurerPool = []PartyRecruitDef{
	{Name: "诺艾尔", Class: 0, Level: 12, Specialty: "铁壁嘲讽 · 精准打断"},
	{Name: "铁砧", Class: 0, Level: 11, Specialty: "重盾格挡 · 高额护盾"},
	{Name: "霜刃", Class: 0, Level: 10, Specialty: "寒冰守卫 · 稳固仇恨"},
	{Name: "芭芭拉", Class: 1, Level: 12, Specialty: "群体圣疗 · 秒解诅咒"},
	{Name: "白芷", Class: 1, Level: 10, Specialty: "持续回春 · 稳血护航"},
	{Name: "月见草", Class: 1, Level: 13, Specialty: "圣光护盾 · 救急抬血"},
	{Name: "清露", Class: 1, Level: 9, Specialty: "水镜净疗 · 群体回蓝"},
	{Name: "莫娜", Class: 2, Level: 12, Specialty: "星陨爆发 · 快速转火"},
	{Name: "岚雀", Class: 2, Level: 12, Specialty: "高暴击输出 · 机动走位"},
	{Name: "绯音", Class: 2, Level: 11, Specialty: "烈焰连携 · 爆发清场"},
	{Name: "琥珀糖", Class: 2, Level: 10, Specialty: "奥术箭雨 · 远程压制"},
	{Name: "青羽", Class: 2, Level: 11, Specialty: "疾风骤雨 · 持续输出"},
}

var lfgWingShortNames = [3]string{
	"潮汐神殿",
	"寒霜圣殿",
	"星陨圣殿",
}

// CallToArmsMask returns the in-demand role bitmask currently offering bonus
// Call-to-Arms supplies in Random Dungeon Finder (Tank and Healer).
func CallToArmsMask() uint8 {
	return protocol.QueueRoleTank | protocol.QueueRoleHealer
}

// AssignQueueRole chooses the player's effective role (0=Tank, 1=Healer, 2=DPS)
// from roleMask, preferring the character's natural class role when selected,
// otherwise preferring an in-demand Call-to-Arms role.
func AssignQueueRole(classIdx, roleMask, callToArms uint8) uint8 {
	mask := roleMask & 0x07
	nat := classIdx % 3
	if mask == 0 {
		return nat
	}
	if mask&(1<<nat) != 0 {
		return nat
	}
	if cta := mask & callToArms; cta != 0 {
		for r := uint8(0); r < 3; r++ {
			if cta&(1<<r) != 0 {
				return r
			}
		}
	}
	for r := uint8(0); r < 3; r++ {
		if mask&(1<<r) != 0 {
			return r
		}
	}
	return nat
}

// RandomDungeonBonus computes the authoritative extra rewards for clearing a
// Random Dungeon at diff (0=Normal, 1=Heroic, 2=Mythic, 3=Mythic+), accounting for the
// daily first-clear bonus (1.5x Gold/XP + 2 extra shards) and Call-to-Arms bonus.
func RandomDungeonBonus(diff uint8, dailyFirst bool, callToArms bool) (gold, xp, shards int) {
	switch diff % 4 {
	case 1:
		gold, xp, shards = 140, 140, 3
	case 2:
		gold, xp, shards = 220, 200, 5
	case 3:
		gold, xp, shards = 320, 280, 7
	default:
		gold, xp, shards = 80, 90, 2
	}
	if dailyFirst {
		gold = gold * 3 / 2
		xp = xp * 3 / 2
		shards += 2
	}
	if callToArms {
		gold += 60
		shards++
	}
	return gold, xp, shards
}

// RollRandomWing picks a dungeon wing (0..2) for Random Dungeon matchmaking,
// avoiding repeating the immediately previous random roll when possible.
func (p *Profile) RollRandomWing(entropy uint64) uint8 {
	var r uint64
	if p.stream != nil {
		r = p.stream.Uint64()
	}
	r ^= entropy * 0x9e3779b97f4a7c15
	wing := uint8(r % 3)
	if p.LastRandomWing >= 0 && int8(wing) == p.LastRandomWing {
		wing = (wing + 1 + uint8((r>>3)%2)) % 3
	}
	p.LastRandomWing = int8(wing)
	return wing
}

// BuildMatchedSquad assembles up to 4 companions so the player plus companions
// form a balanced 5-player trinity squad (1 Tank, 1 Healer, 3 DPS).
// Any real matched humans (extraHumans) and existing party members are preserved first;
// remaining slots prefer online friends before Sanctuary adventurers.
func (p *Profile) BuildMatchedSquad(assignedRole uint8, entropy uint64, extraHumans []PartyMemberRecord) []PartyMemberRecord {
	out := make([]PartyMemberRecord, 0, MaxPartyCompanions)
	used := make(map[string]bool, 8)
	used[strings.ToLower(strings.TrimSpace(p.Name))] = true

	var counts [3]int
	counts[assignedRole%3]++

	addMember := func(m PartyMemberRecord) bool {
		if len(out) >= MaxPartyCompanions {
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
		m.Ready = true
		out = append(out, m)
		counts[m.Class]++
		return true
	}

	// 1. Real matched human teammates from the same room come first.
	for _, hm := range extraHumans {
		addMember(hm)
	}
	// 2. Preserve existing party companions if the player queued with a partial party.
	if p.Party.Active {
		for _, pm := range p.Party.Members {
			addMember(pm)
		}
	}

	// Build candidate list per role: online friends first, then Sanctuary adventurer pool
	// rotated by entropy so consecutive matches bring fresh faces.
	fillRole := func(role uint8, target int) {
		for counts[role] < target && len(out) < MaxPartyCompanions {
			picked := false
			for _, f := range p.Friends {
				if f.Blocked || !f.Online || f.Class%3 != role {
					continue
				}
				if addMember(PartyMemberRecord{Name: f.Name, Realm: LocalRealmName, Class: f.Class, Level: f.Level, Ready: true}) {
					picked = true
					break
				}
			}
			if picked {
				continue
			}
			n := len(lfgAdventurerPool)
			start := int((entropy + uint64(len(out)*3+int(role))) % uint64(n))
			for off := range n {
				c := lfgAdventurerPool[(start+off)%n]
				if c.Class%3 != role {
					continue
				}
				lvl := c.Level
				if uint16(p.Level) > lvl {
					lvl = uint16(p.Level)
				}
				realm := ConnectedRealms[1+((start+off)%(len(ConnectedRealms)-1))]
				if addMember(PartyMemberRecord{Name: c.Name, Realm: realm, Class: c.Class, Level: lvl, Ready: true}) {
					picked = true
					break
				}
			}
			if !picked {
				break
			}
		}
	}

	// Target classic 5-player trinity: 1 Tank, 1 Healer, 3 DPS.
	fillRole(0, 1)
	fillRole(1, 1)
	fillRole(2, 3)
	// Fallback fill if existing party already over-indexed on one role.
	for len(out) < MaxPartyCompanions {
		prev := len(out)
		fillRole(2, 5)
		fillRole(0, 5)
		fillRole(1, 5)
		if len(out) == prev {
			break
		}
	}
	return out
}

// ApplyMatchedSquad activates p.Party with the matched 5-player dungeon squad so
// HUD party frames, Trinity Resonance stats, and in-dungeon 3D VRM companions all sync.
func (p *Profile) ApplyMatchedSquad(wing, diff uint8, isRandom bool, members []PartyMemberRecord) {
	w := wing % 3
	d := diff % 4
	lootMode := uint8(PartyLootNeed)
	if p.Party.Active {
		lootMode = p.Party.LootMode % 3
	}
	prefix := "跨服匹配 · "
	if isRandom {
		prefix = "随机秘境小队 · "
	}
	n := min(len(members), MaxPartyCompanions)
	copied := make([]PartyMemberRecord, n)
	copy(copied, members[:n])
	hasCrossRealm := false
	for i := range copied {
		copied[i].Ready = true
		if copied[i].Realm != "" && copied[i].Realm != LocalRealmName {
			hasCrossRealm = true
		}
	}
	p.Party = PartyState{
		Active:     true,
		Name:       prefix + lfgWingShortNames[w],
		Realm:      LocalRealmName,
		TargetWing: w,
		TargetDiff: d,
		LootMode:   lootMode,
		ReadyCheck: true,
		CrossRealm: hasCrossRealm,
		IsRaid:     false,
		Members:    copied,
	}
}

// GrantRandomDungeonBonus awards the authoritative Random Dungeon clear bonus
// (Gold, XP, Aether Shards), increments RandomDungeonClears, and marks the
// daily first-clear bonus as claimed.
func (p *Profile) GrantRandomDungeonBonus(diff uint8, callToArms bool) (gold, xp, shards int, leveled bool) {
	dailyFirst := !p.DailyRandomClaimed
	gold, xp, shards = RandomDungeonBonus(diff, dailyFirst, callToArms)
	p.Gold += gold
	leveled = p.AddXP(xp)
	if shards > 0 {
		p.AddBagItemOrMail("aether-shard", shards, "随机地下城", "随机地下城奖励补发")
	}
	p.RandomDungeonClears++
	p.DailyRandomClaimed = true
	return gold, xp, shards, leveled
}
