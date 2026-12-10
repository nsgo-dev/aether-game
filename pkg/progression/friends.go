package progression

import (
	"fmt"
	"strings"
)

const (
	// MaxFriends is the maximum number of friends + blocked entries stored per character.
	MaxFriends = 24
	// MaxFriendRequests is the maximum number of pending incoming friend requests.
	MaxFriendRequests = 8
	// MaxFriendAffinity is the affinity cap per individual friend.
	MaxFriendAffinity uint16 = 500
)

// FriendRecord is one persisted friend (or blocked user when Blocked == true).
type FriendRecord struct {
	Name        string `json:"name"`
	Class       uint8  `json:"class"`
	Level       uint16 `json:"level"`
	Zone        string `json:"zone"`
	Online      bool   `json:"online"`
	Affinity    uint16 `json:"affinity"`
	GiftedToday bool   `json:"giftedToday,omitempty"`
	GiftPending bool   `json:"giftPending,omitempty"`
	Blocked     bool   `json:"blocked,omitempty"`
}

// FriendRequestRecord is one persisted incoming friend application.
type FriendRequestRecord struct {
	Name    string `json:"name"`
	Class   uint8  `json:"class"`
	Level   uint16 `json:"level"`
	Message string `json:"message"`
}

// FriendBondLevel maps individual affinity (0..500) to bond level 1..4 and Chinese title.
func FriendBondLevel(affinity uint16) (level uint8, title string) {
	switch {
	case affinity >= 300:
		return 4, "灵魂契约"
	case affinity >= 180:
		return 3, "挚友"
	case affinity >= 80:
		return 2, "默契"
	default:
		return 1, "初识"
	}
}

func defaultSeedFriends() []FriendRecord {
	return []FriendRecord{
		{Name: "岚雀", Class: 2, Level: 12, Zone: "风鸣群岛", Online: true, Affinity: 195, GiftPending: true},
		{Name: "白芷", Class: 1, Level: 10, Zone: "晨曦港", Online: true, Affinity: 130, GiftPending: true},
		{Name: "铁砧", Class: 0, Level: 11, Zone: "潮汐神殿", Online: true, Affinity: 95},
		{Name: "绯音", Class: 2, Level: 9, Zone: "寒霜圣殿", Online: true, Affinity: 60},
		{Name: "月见草", Class: 1, Level: 14, Zone: "星陨圣殿", Online: true, Affinity: 45},
		{Name: "霜刃", Class: 0, Level: 8, Zone: "离线 2 小时", Online: false, Affinity: 30},
	}
}

func defaultSeedFriendRequests() []FriendRequestRecord {
	return []FriendRequestRecord{
		{Name: "琥珀糖", Class: 2, Level: 9, Message: "刚才在潮汐神殿配合很默契，加个好友一起刷英雄本？"},
		{Name: "清露", Class: 1, Level: 7, Message: "看你的穿搭好好看，交个朋友常一起互赠礼物吧~"},
	}
}

// EnsureFriendsSeeded populates initial Sanctuary friends and requests for new
// profiles or legacy saves migrated from before the Friend System existed.
func (p *Profile) EnsureFriendsSeeded() {
	if p.FriendsInitialized {
		return
	}
	p.FriendsInitialized = true
	if len(p.Friends) == 0 {
		p.Friends = defaultSeedFriends()
	}
	if len(p.FriendRequests) == 0 {
		p.FriendRequests = defaultSeedFriendRequests()
	}
}

// TotalFriendAffinity sums affinity across all non-blocked friends.
func (p *Profile) TotalFriendAffinity() uint32 {
	var total uint32
	for _, f := range p.Friends {
		if !f.Blocked {
			total += uint32(f.Affinity)
		}
	}
	return total
}

// FriendBondStatBonus returns passive MaxHealth and PowerBonus granted by total
// friend affinity (+10 HP & +2 Power per 100 total affinity, capped at 600).
func (p *Profile) FriendBondStatBonus() (hp float64, power float64) {
	tiers := min(uint32(6), p.TotalFriendAffinity()/100)
	return float64(tiers) * 10, float64(tiers) * 2
}

// AddFriend adds a friend by name (or unblocks if previously blocked).
func (p *Profile) AddFriend(name string) (FriendRecord, error) {
	p.EnsureFriendsSeeded()
	name = strings.TrimSpace(name)
	if name == "" {
		return FriendRecord{}, fmt.Errorf("progression: friend name cannot be empty")
	}
	if runes := []rune(name); len(runes) > 16 {
		name = string(runes[:16])
	}
	if strings.EqualFold(name, p.Name) {
		return FriendRecord{}, fmt.Errorf("progression: cannot add yourself as friend")
	}
	for i := range p.Friends {
		if strings.EqualFold(p.Friends[i].Name, name) {
			if p.Friends[i].Blocked {
				p.Friends[i].Blocked = false
				return p.Friends[i], nil
			}
			return FriendRecord{}, fmt.Errorf("progression: %q is already a friend", name)
		}
	}
	if len(p.Friends) >= MaxFriends {
		return FriendRecord{}, fmt.Errorf("progression: friend list is full (%d)", MaxFriends)
	}
	// If the person already sent us a pending request, accept it cleanly.
	for i, req := range p.FriendRequests {
		if strings.EqualFold(req.Name, name) {
			return p.AcceptFriendRequest(i)
		}
	}
	// Deterministic class/level derived from name so new friends feel varied.
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	rec := FriendRecord{
		Name:        name,
		Class:       uint8(sum % 3),
		Level:       uint16(max(1, p.Level+sum%4)),
		Zone:        "晨曦港",
		Online:      true,
		Affinity:    20,
		GiftPending: true,
	}
	p.Friends = append([]FriendRecord{rec}, p.Friends...)
	return rec, nil
}

// RemoveFriend deletes the friend at idx from the character's persisted list.
func (p *Profile) RemoveFriend(idx int) (string, error) {
	p.EnsureFriendsSeeded()
	if idx < 0 || idx >= len(p.Friends) {
		return "", fmt.Errorf("progression: invalid friend index %d", idx)
	}
	name := p.Friends[idx].Name
	p.Friends = append(p.Friends[:idx], p.Friends[idx+1:]...)
	return name, nil
}

// ToggleBlockFriend moves a friend into or out of the blacklist.
func (p *Profile) ToggleBlockFriend(idx int) (name string, blocked bool, err error) {
	p.EnsureFriendsSeeded()
	if idx < 0 || idx >= len(p.Friends) {
		return "", false, fmt.Errorf("progression: invalid friend index %d", idx)
	}
	p.Friends[idx].Blocked = !p.Friends[idx].Blocked
	if p.Friends[idx].Blocked {
		p.Friends[idx].GiftPending = false
	}
	return p.Friends[idx].Name, p.Friends[idx].Blocked, nil
}

// AcceptFriendRequest promotes incoming request reqIdx into an active friend.
func (p *Profile) AcceptFriendRequest(reqIdx int) (FriendRecord, error) {
	p.EnsureFriendsSeeded()
	if reqIdx < 0 || reqIdx >= len(p.FriendRequests) {
		return FriendRecord{}, fmt.Errorf("progression: invalid friend request index %d", reqIdx)
	}
	if len(p.Friends) >= MaxFriends {
		return FriendRecord{}, fmt.Errorf("progression: friend list is full")
	}
	req := p.FriendRequests[reqIdx]
	p.FriendRequests = append(p.FriendRequests[:reqIdx], p.FriendRequests[reqIdx+1:]...)
	for i := range p.Friends {
		if strings.EqualFold(p.Friends[i].Name, req.Name) {
			p.Friends[i].Blocked = false
			return p.Friends[i], nil
		}
	}
	rec := FriendRecord{
		Name:        req.Name,
		Class:       req.Class % 3,
		Level:       max(uint16(1), req.Level),
		Zone:        "晨曦港",
		Online:      true,
		Affinity:    25,
		GiftPending: true,
	}
	p.Friends = append([]FriendRecord{rec}, p.Friends...)
	return rec, nil
}

// DeclineFriendRequest removes incoming request reqIdx.
func (p *Profile) DeclineFriendRequest(reqIdx int) (string, error) {
	p.EnsureFriendsSeeded()
	if reqIdx < 0 || reqIdx >= len(p.FriendRequests) {
		return "", fmt.Errorf("progression: invalid friend request index %d", reqIdx)
	}
	name := p.FriendRequests[reqIdx].Name
	p.FriendRequests = append(p.FriendRequests[:reqIdx], p.FriendRequests[reqIdx+1:]...)
	return name, nil
}

func addAffinityCapped(cur, delta uint16) uint16 {
	if uint32(cur)+uint32(delta) > uint32(MaxFriendAffinity) {
		return MaxFriendAffinity
	}
	return cur + delta
}

// SendFriendGift sends today's friendship gift to friend idx, raising affinity
// and awarding reciprocity Gold + Aether Shard.
func (p *Profile) SendFriendGift(idx int) (string, error) {
	p.EnsureFriendsSeeded()
	if idx < 0 || idx >= len(p.Friends) {
		return "", fmt.Errorf("progression: invalid friend index %d", idx)
	}
	f := &p.Friends[idx]
	if f.Blocked {
		return "", fmt.Errorf("progression: friend is blocked")
	}
	if f.GiftedToday {
		return f.Name, fmt.Errorf("progression: already gifted %q today", f.Name)
	}
	f.GiftedToday = true
	f.Affinity = addAffinityCapped(f.Affinity, 25)
	p.Gold += 15
	_, _ = p.Bag.Add("aether-shard", 1)
	if f.Online {
		f.GiftPending = true
	}
	return f.Name, nil
}

// ClaimFriendGift claims a pending gift from friend idx, granting Gold, a real
// supply item (aether-shard x2 or health-potion x1), and +20 affinity.
func (p *Profile) ClaimFriendGift(idx int) (name string, gold int, itemID string, qty int, err error) {
	p.EnsureFriendsSeeded()
	if idx < 0 || idx >= len(p.Friends) {
		return "", 0, "", 0, fmt.Errorf("progression: invalid friend index %d", idx)
	}
	f := &p.Friends[idx]
	if f.Blocked || !f.GiftPending {
		return f.Name, 0, "", 0, fmt.Errorf("progression: no pending gift from %q", f.Name)
	}
	f.GiftPending = false
	f.Affinity = addAffinityCapped(f.Affinity, 20)
	gold = 25
	p.Gold += gold
	if idx%2 == 0 {
		itemID = "aether-shard"
		qty = 2
	} else {
		itemID = "health-potion"
		qty = 1
	}
	_, _ = p.Bag.Add(itemID, qty)
	return f.Name, gold, itemID, qty, nil
}

// FriendGiftAll sends today's gift to every un-gifted active friend and claims
// every pending friend gift in one batch.
func (p *Profile) FriendGiftAll() (sent, claimed, totalGold, totalShards int) {
	p.EnsureFriendsSeeded()
	for i := range p.Friends {
		if p.Friends[i].Blocked {
			continue
		}
		if !p.Friends[i].GiftedToday {
			if _, err := p.SendFriendGift(i); err == nil {
				sent++
				totalGold += 15
				totalShards++
			}
		}
		if p.Friends[i].GiftPending {
			if _, g, itemID, qty, err := p.ClaimFriendGift(i); err == nil {
				claimed++
				totalGold += g
				if itemID == "aether-shard" {
					totalShards += qty
				}
			}
		}
	}
	return sent, claimed, totalGold, totalShards
}

// BoostFriendAffinityByName adds affinity when whispering or interacting with a friend.
func (p *Profile) BoostFriendAffinityByName(name string, delta uint16) bool {
	p.EnsureFriendsSeeded()
	for i := range p.Friends {
		if !p.Friends[i].Blocked && strings.EqualFold(p.Friends[i].Name, name) {
			p.Friends[i].Affinity = addAffinityCapped(p.Friends[i].Affinity, delta)
			return true
		}
	}
	return false
}
