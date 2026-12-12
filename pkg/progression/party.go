package progression

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
)

const (
	// MaxPartyCompanions is the maximum number of recruited companions alongside the player (5-person party).
	MaxPartyCompanions = 4
)

// Party loot rules for open-world and dungeon trash drops, chosen by the party leader. With PartyLootPersonal every credited member gets their own drops; with PartyLootNeedGreed uncommon-or-better trash drops go to a need/greed roll among the party members near the kill (pkg/sim loot_rolls.go). Boss loot is always personal.
const (
	PartyLootPersonal  uint8 = 0 // 个人拾取
	PartyLootNeedGreed uint8 = 1 // 需求/贪婪
	// PartyLootModes is the number of loot rules.
	PartyLootModes uint8 = 2
)

// Loot rule values older saves and listings used: free-for-all (0) and master looter (2) read as personal loot, need-before-greed (1) as need/greed. They keep the byte compatible with the old three-mode field.
const (
	PartyLootFree         = PartyLootPersonal
	PartyLootNeed         = PartyLootNeedGreed
	PartyLootMaster uint8 = 2
)

// NormalizePartyLootMode maps a stored or received loot rule byte onto PartyLootPersonal or PartyLootNeedGreed: only the old need-before-greed value means need/greed, every other value (free-for-all, master looter, unknown) means personal loot.
func NormalizePartyLootMode(mode uint8) uint8 {
	if mode == PartyLootNeedGreed {
		return PartyLootNeedGreed
	}
	return PartyLootPersonal
}

// PartyLootModeLabel is the English label the server sends for a loot rule (the client translates it).
func PartyLootModeLabel(mode uint8) string {
	if NormalizePartyLootMode(mode) == PartyLootNeedGreed {
		return "Need Before Greed"
	}
	return "Personal Loot"
}

// CanNeedItem reports whether the character may roll need on itemID: the item is equipment the character can wear (CanEquip: its class role and level), so need goes only to players who can use the item.
func (p *Profile) CanNeedItem(itemID string) bool {
	def, ok := p.bundle.Items.Item(itemID)
	if !ok || def.Equip == "" {
		return false
	}
	return p.CanEquip(itemID) == nil
}

// PartyMemberRecord is one persisted party or raid companion alongside the local hero.
type PartyMemberRecord struct {
	Name  string `json:"name"`
	Realm string `json:"realm,omitempty"`
	Class uint8  `json:"class"` // 0=Vanguard(Tank), 1=Cleric(Healer), 2=Arcanist(DPS)
	Level uint16 `json:"level"`
	Ready bool   `json:"ready,omitempty"`
	// Human marks a real character (invited online player or a human matched by the group finder). Members without it are AI companions that the dungeon spawns as bots.
	Human bool `json:"human,omitempty"`
}

// AICompanionRealm is the realm label every AI companion carries in party and group-finder rosters, so the client shows it as an AI teammate rather than a player from another server.
const AICompanionRealm = "AI 同伴"

// PartyState holds one character's persisted party or 10-player cross-realm raid state.
type PartyState struct {
	Active           bool                `json:"active,omitempty"`
	Name             string              `json:"name,omitempty"`
	Realm            string              `json:"realm,omitempty"`
	TargetWing       uint8               `json:"targetWing,omitempty"`
	TargetDiff       uint8               `json:"targetDiff,omitempty"`
	LootMode         uint8               `json:"lootMode,omitempty"`
	ReadyCheck       bool                `json:"readyCheck,omitempty"`
	CrossRealm       bool                `json:"crossRealm,omitempty"`
	IsRaid           bool                `json:"isRaid,omitempty"`
	ListedCrossRealm bool                `json:"listedCrossRealm,omitempty"`
	Members          []PartyMemberRecord `json:"members,omitempty"`
}

// PartyRecruitDef describes one Sanctuary AI companion available for party recruitment.
type PartyRecruitDef struct {
	Name      string
	Class     uint8
	Level     uint16
	Specialty string
}

// PartyRecruitPool lists the 6 recruitable Sanctuary companions (2 per role).
var PartyRecruitPool = [6]PartyRecruitDef{
	{Name: "薇洛", Class: 0, Level: 12, Specialty: "铁壁嘲讽 · 精准打断"},
	{Name: "铁砧", Class: 0, Level: 11, Specialty: "重盾格挡 · 高额护盾"},
	{Name: "塞拉菲", Class: 1, Level: 12, Specialty: "群体圣疗 · 秒解诅咒"},
	{Name: "白芷", Class: 1, Level: 10, Specialty: "持续回春 · 稳血护航"},
	{Name: "星璃", Class: 2, Level: 12, Specialty: "星陨爆发 · 快速转火"},
	{Name: "岚雀", Class: 2, Level: 12, Specialty: "高暴击输出 · 机动走位"},
}

// PublicPartyDef describes one pre-formed public recruitment listing players can join.
type PublicPartyDef struct {
	Title      string
	TargetWing uint8
	TargetDiff uint8
	LootMode   uint8
	Desc       string
	Members    []PartyMemberRecord
}

// PublicParties lists 3 active Sanctuary recruitment board squads.
var PublicParties = [3]PublicPartyDef{
	{
		Title:      "潮汐神殿 · 速刷小队",
		TargetWing: 0,
		TargetDiff: 0,
		LootMode:   PartyLootNeed,
		Desc:       "日常速刷潮汐女妖，缺 1 位冒险者直接开车！",
		Members: []PartyMemberRecord{
			{Name: "铁砧", Class: 0, Level: 11, Ready: true},
			{Name: "白芷", Class: 1, Level: 10, Ready: true},
			{Name: "岚雀", Class: 2, Level: 12, Ready: true},
		},
	},
	{
		Title:      "寒霜圣殿 · 英雄开荒队",
		TargetWing: 1,
		TargetDiff: 1,
		LootMode:   PartyLootNeed,
		Desc:       "稳定转火冰霜晶柱，高配双奶坦护航。",
		Members: []PartyMemberRecord{
			{Name: "薇洛", Class: 0, Level: 12, Ready: true},
			{Name: "塞拉菲", Class: 1, Level: 12, Ready: true},
			{Name: "星璃", Class: 2, Level: 12, Ready: true},
		},
	},
	{
		Title:      "星陨圣殿 · 史诗冲层队",
		TargetWing: 2,
		TargetDiff: 2,
		LootMode:   PartyLootMaster,
		Desc:       "冲击星陨圣殿史诗 M+ S 评级，来强力队友！",
		Members: []PartyMemberRecord{
			{Name: "薇洛", Class: 0, Level: 14, Ready: true},
			{Name: "白芷", Class: 1, Level: 13, Ready: true},
			{Name: "星璃", Class: 2, Level: 14, Ready: true},
			{Name: "岚雀", Class: 2, Level: 13, Ready: true},
		},
	},
}

// InParty reports whether the character is currently in an active party.
func (p *Profile) InParty() bool {
	return p.Party.Active
}

// PartyRoleCoverage returns which trinity roles (Tank=0, Healer=1, DPS=2) are covered
// by the local hero plus all active party members.
func (p *Profile) PartyRoleCoverage() (hasTank, hasHealer, hasDPS bool) {
	if !p.Party.Active {
		return false, false, false
	}
	mark := func(cls uint8) {
		switch cls % 3 {
		case 0:
			hasTank = true
		case 1:
			hasHealer = true
		default:
			hasDPS = true
		}
	}
	mark(p.Class)
	for _, m := range p.Party.Members {
		mark(m.Class)
	}
	return hasTank, hasHealer, hasDPS
}

// HasPartyTrinity reports whether the active party covers Tank, Healer, and DPS.
func (p *Profile) HasPartyTrinity() bool {
	t, h, d := p.PartyRoleCoverage()
	return t && h && d
}

// PartySynergyBonus returns passive HP, Power, and Crit bonuses granted by active party synergy.
// Each companion grants +15 HP and +3 Power; a complete Tank+Healer+DPS trinity adds
// Trinity Resonance (+40 HP, +10 Power, +3% Crit).
func (p *Profile) PartySynergyBonus() (hp, power, crit float64) {
	if !p.Party.Active || len(p.Party.Members) == 0 {
		return 0, 0, 0
	}
	n := float64(min(MaxPartyCompanions, len(p.Party.Members)))
	hp = n * 15
	power = n * 3
	if p.HasPartyTrinity() {
		hp += 40
		power += 10
		crit += 0.03
	}
	return hp, power, crit
}

// CreateParty forms a new party with the local player as Party Leader.
func (p *Profile) CreateParty(wing, diff uint8) {
	w := wing % data.TotalEncounterCount
	d := diff % data.DifficultyCount
	p.Party = PartyState{
		Active:     true,
		Name:       p.Name + "的冒险小队",
		Realm:      LocalRealmName,
		TargetWing: w,
		TargetDiff: d,
		LootMode:   PartyLootNeed,
		IsRaid:     w >= data.RaidWingStart,
	}
}

// JoinPublicParty joins one of the 3 curated public recruitment parties.
func (p *Profile) JoinPublicParty(idx int) (string, error) {
	if idx < 0 || idx >= len(PublicParties) {
		return "", fmt.Errorf("progression: invalid public party %d", idx)
	}
	pub := PublicParties[idx]
	members := make([]PartyMemberRecord, len(pub.Members))
	copy(members, pub.Members)
	p.Party = PartyState{
		Active:     true,
		Name:       pub.Title,
		TargetWing: pub.TargetWing,
		TargetDiff: pub.TargetDiff,
		LootMode:   pub.LootMode,
		ReadyCheck: true,
		Members:    members,
	}
	return pub.Title, nil
}

// LeaveParty exits or disbands the current party.
func (p *Profile) LeaveParty() error {
	if !p.Party.Active {
		return fmt.Errorf("progression: not in a party")
	}
	p.Party = PartyState{}
	return nil
}

// RecruitPartyCompanion adds one Sanctuary companion from PartyRecruitPool.
func (p *Profile) RecruitPartyCompanion(poolIdx int) (string, error) {
	if poolIdx < 0 || poolIdx >= len(PartyRecruitPool) {
		return "", fmt.Errorf("progression: invalid companion index %d", poolIdx)
	}
	c := PartyRecruitPool[poolIdx]
	return p.InvitePartyMember(c.Name, c.Class, c.Level)
}

// InvitePartyMember adds a named companion or friend into the active party (auto-creating
// a party if not yet formed).
func (p *Profile) InvitePartyMember(name string, classIdx uint8, level uint16) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("progression: empty member name")
	}
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	for _, m := range p.Party.Members {
		if strings.EqualFold(m.Name, name) {
			return name, fmt.Errorf("progression: %q already in party", name)
		}
	}
	if len(p.Party.Members) >= MaxPartyCompanions {
		return "", fmt.Errorf("progression: party is full (5/5)")
	}
	if level < 1 {
		level = uint16(max(1, p.Level))
	}
	p.Party.Members = append(p.Party.Members, PartyMemberRecord{
		Name:  name,
		Realm: AICompanionRealm,
		Class: classIdx % 3,
		Level: level,
		Ready: true,
	})
	return name, nil
}

// InviteOnlinePlayer adds a real online character (looked up and validated by the server) to the party as a human member. Raid groups take up to MaxRaidCompanions members, parties MaxPartyCompanions.
func (p *Profile) InviteOnlinePlayer(name string, classIdx uint8, level uint16) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("邀请对象不能为空")
	}
	if CanonicalName(name) == CanonicalName(p.Name) {
		return fmt.Errorf("不能邀请自己")
	}
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	limit := MaxPartyCompanions
	if p.Party.IsRaid {
		limit = MaxRaidCompanions
	}
	for _, m := range p.Party.Members {
		if CanonicalName(m.Name) == CanonicalName(name) {
			return fmt.Errorf("「%s」已在队伍中", name)
		}
	}
	if len(p.Party.Members) >= limit {
		return fmt.Errorf("队伍已满")
	}
	p.Party.Members = append(p.Party.Members, PartyMemberRecord{
		Name:  name,
		Realm: LocalRealmName,
		Class: classIdx % 3,
		Level: max(1, level),
		Ready: true,
		Human: true,
	})
	return nil
}

// KickPartyMember removes the companion at memberIdx from the party.
// SyncPartyRegistry mirrors the server's party registry into p's party: real players in mates (p's registered party mates) that p's party does not list are added, creating the party when needed, and real players named in prev (the previous mirror, canonical names) that are no longer mates are removed. AI companions and real players the registry never listed are kept. It reports whether the party changed.
func (p *Profile) SyncPartyRegistry(mates []PartyMemberRecord, prev []string) bool {
	return p.SyncPartyRegistryMode(mates, prev, false)
}

// SyncPartyRegistryMode is SyncPartyRegistry for a registry party that is a 10-player raid group when raid is set: the mirrored party switches to raid mode before members are added (so up to MaxRaidCompanions fit), and each mirrored real player's Ready flag follows its registry ready check answer.
func (p *Profile) SyncPartyRegistryMode(mates []PartyMemberRecord, prev []string, raid bool) bool {
	changed := false
	want := make(map[string]bool, len(mates))
	ready := make(map[string]bool, len(mates))
	for _, m := range mates {
		want[CanonicalName(m.Name)] = true
		ready[CanonicalName(m.Name)] = m.Ready
	}
	if len(mates) > 0 {
		if !p.Party.Active {
			p.CreateParty(0, 0)
			changed = true
		}
		if p.Party.IsRaid != raid {
			if raid {
				p.Party.IsRaid = true
				if p.Party.TargetWing < data.RaidWingStart {
					p.Party.TargetWing = data.RaidWingStart
				}
			} else if len(p.Party.Members) <= MaxPartyCompanions {
				p.Party.IsRaid = false
				if p.Party.TargetWing >= data.RaidWingStart {
					p.Party.TargetWing = 0
				}
			}
			changed = true
		}
		for i := range p.Party.Members {
			m := &p.Party.Members[i]
			if key := CanonicalName(m.Name); m.Human && want[key] && m.Ready != ready[key] {
				m.Ready = ready[key]
				changed = true
			}
		}
	}
	if p.Party.Active {
		kept := p.Party.Members[:0]
		for _, m := range p.Party.Members {
			key := CanonicalName(m.Name)
			if m.Human && !want[key] && slices.Contains(prev, key) {
				changed = true
				continue
			}
			kept = append(kept, m)
		}
		p.Party.Members = kept
	}
	for _, m := range mates {
		key := CanonicalName(m.Name)
		if key == "" || key == CanonicalName(p.Name) || p.hasPartyMember(key) {
			continue
		}
		if err := p.InviteOnlinePlayer(m.Name, m.Class, m.Level); err == nil {
			p.Party.Members[len(p.Party.Members)-1].Ready = m.Ready
			changed = true
		}
	}
	return changed
}

func (p *Profile) hasPartyMember(key string) bool {
	for _, m := range p.Party.Members {
		if CanonicalName(m.Name) == key {
			return true
		}
	}
	return false
}

func (p *Profile) KickPartyMember(memberIdx int) (string, error) {
	if !p.Party.Active || memberIdx < 0 || memberIdx >= len(p.Party.Members) {
		return "", fmt.Errorf("progression: invalid party member index %d", memberIdx)
	}
	name := p.Party.Members[memberIdx].Name
	p.Party.Members = append(p.Party.Members[:memberIdx], p.Party.Members[memberIdx+1:]...)
	return name, nil
}

// AutoFillPartyTrinity forms a party if needed and recruits missing Tank / Healer / DPS roles.
func (p *Profile) AutoFillPartyTrinity() int {
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	added := 0
	t, h, d := p.PartyRoleCoverage()
	need := [3]bool{!t, !h, !d}
	defaults := [3]int{0, 2, 4} // 薇洛 (Tank), 塞拉菲 (Healer), 星璃 (DPS)
	for role := range 3 {
		if !need[role] || len(p.Party.Members) >= MaxPartyCompanions {
			continue
		}
		if _, err := p.RecruitPartyCompanion(defaults[role]); err == nil {
			added++
		} else if _, err2 := p.RecruitPartyCompanion(defaults[role] + 1); err2 == nil {
			added++
		}
	}
	return added
}

// CyclePartyLootMode switches the character's party loot rule between personal loot and need/greed. The server only lets the party leader change it (pkg/sim cyclePartyLootMode).
func (p *Profile) CyclePartyLootMode() uint8 {
	if !p.Party.Active {
		p.CreateParty(0, 0)
	}
	p.Party.LootMode = (NormalizePartyLootMode(p.Party.LootMode) + 1) % PartyLootModes
	return p.Party.LootMode
}

// TriggerPartyReadyCheck starts a ready check in the profile's own view of the party: AI companions answer at once (they are always ready), while real players are reset to not ready until their own answer arrives through the server's party registry (SyncPartyRegistry). It returns how many real players still have to answer.
func (p *Profile) TriggerPartyReadyCheck() (int, error) {
	if !p.Party.Active {
		return 0, fmt.Errorf("progression: not in a party")
	}
	p.Party.ReadyCheck = true
	waiting := 0
	for i := range p.Party.Members {
		human := p.Party.Members[i].Human
		p.Party.Members[i].Ready = !human
		if human {
			waiting++
		}
	}
	return waiting, nil
}

// SetPartyTarget updates the party's target dungeon/raid wing and/or difficulty.
func (p *Profile) SetPartyTarget(wing, diff uint8) {
	if !p.Party.Active {
		p.CreateParty(wing, diff)
		return
	}
	w := wing % data.TotalEncounterCount
	p.Party.TargetWing = w
	p.Party.TargetDiff = diff % data.DifficultyCount
	if w >= data.RaidWingStart {
		p.Party.IsRaid = true
	}
}
