package progression

import (
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/quest"
)

const (
	// MaxDailyFriendGifts caps daily friend gift sends and claims per character across remove/re-add cycles.
	MaxDailyFriendGifts uint8 = 8
)

const (
	// MaxFriends is the maximum number of friends (including blocked ones) per character.
	MaxFriends = 100
	// LegacyFriendSlots is how many friends the fixed ProfileUpdate friend list and the index-based FriendAct* commands address (friend index 0..23); the rest of the list travels in paged protocol.ExtTagFriendPage blocks and is addressed by name (protocol.SocialCmd).
	LegacyFriendSlots = 24
	// MaxFriendRequests is the maximum number of pending incoming friend requests.
	MaxFriendRequests = 8
	// MaxFriendAffinity is the affinity cap per individual friend.
	MaxFriendAffinity uint16 = 500
)

// FriendRecord is this character's side of one real friendship: affinity, today's gift flags and whether the friend is blocked. The friendship itself lives in the server friend registry (FriendLink); SyncFriends keeps this list in step with it. Class, Level, Zone and Online are presence details the server fills in when building the client view.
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

// FriendRequestRecord is one pending incoming friend request from a real character.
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

// SyncFriends makes p.Friends hold exactly the real friends named in friends (in that order), keeping affinity, gift and block state for friends already present and starting new ones at 20 affinity. pendingFrom lists friends with an unclaimed gift for this character today; requests replaces the incoming request list. It reports whether anything changed.
func (p *Profile) SyncFriends(friends []string, pendingFrom map[string]bool, requests []FriendRequestRecord) bool {
	p.ensureFriendGiftCycle(time.Now())
	old := make(map[string]FriendRecord, len(p.Friends))
	for _, f := range p.Friends {
		old[CanonicalName(f.Name)] = f
	}
	next := make([]FriendRecord, 0, min(len(friends), MaxFriends))
	changed := len(friends) != len(p.Friends)
	for i, name := range friends {
		if len(next) >= MaxFriends {
			break
		}
		key := CanonicalName(name)
		rec, ok := old[key]
		if !ok {
			rec = FriendRecord{Name: name, Affinity: 20}
			changed = true
		} else if i < len(p.Friends) && CanonicalName(p.Friends[i].Name) != key {
			changed = true
		}
		pending := pendingFrom[key] && !rec.Blocked
		if rec.GiftPending != pending {
			rec.GiftPending = pending
			changed = true
		}
		next = append(next, rec)
	}
	if len(requests) > MaxFriendRequests {
		requests = requests[:MaxFriendRequests]
	}
	if len(requests) != len(p.FriendRequests) {
		changed = true
	} else {
		for i := range requests {
			if requests[i] != p.FriendRequests[i] {
				changed = true
				break
			}
		}
	}
	p.Friends = next
	p.FriendRequests = append([]FriendRequestRecord(nil), requests...)
	return changed
}

// FriendIndex returns the index of the friend named name (canonical comparison), or -1.
func (p *Profile) FriendIndex(name string) int {
	key := CanonicalName(name)
	for i := range p.Friends {
		if CanonicalName(p.Friends[i].Name) == key {
			return i
		}
	}
	return -1
}

// IsBlocking reports whether name is a friend this character has blocked.
func (p *Profile) IsBlocking(name string) bool {
	if i := p.FriendIndex(name); i >= 0 {
		return p.Friends[i].Blocked
	}
	return false
}

// SyncFriendBlocks sets each friend's Blocked flag from isBlocked (the server block list is authoritative) and reports whether any flag changed. A newly blocked friend's pending gift is dropped.
func (p *Profile) SyncFriendBlocks(isBlocked func(name string) bool) bool {
	changed := false
	for i := range p.Friends {
		b := isBlocked(p.Friends[i].Name)
		if p.Friends[i].Blocked == b {
			continue
		}
		p.Friends[i].Blocked = b
		if b {
			p.Friends[i].GiftPending = false
		}
		changed = true
	}
	return changed
}

// ToggleBlockFriend moves a friend into or out of the blacklist.
func (p *Profile) ToggleBlockFriend(idx int) (name string, blocked bool, err error) {
	if idx < 0 || idx >= len(p.Friends) {
		return "", false, fmt.Errorf("progression: invalid friend index %d", idx)
	}
	p.Friends[idx].Blocked = !p.Friends[idx].Blocked
	if p.Friends[idx].Blocked {
		p.Friends[idx].GiftPending = false
	}
	return p.Friends[idx].Name, p.Friends[idx].Blocked, nil
}

func addAffinityCapped(cur, delta uint16) uint16 {
	if uint32(cur)+uint32(delta) > uint32(MaxFriendAffinity) {
		return MaxFriendAffinity
	}
	return cur + delta
}

func (p *Profile) ensureFriendGiftCycle(now time.Time) {
	today := DailyCycleKey(now)
	if p.FriendGiftDate != today {
		p.FriendGiftDate = today
		p.FriendGiftsSentToday = 0
		p.FriendGiftsClaimedToday = 0
		for i := range p.Friends {
			p.Friends[i].GiftedToday = false
		}
	}
}

// SendFriendGift sends today's friendship gift to real friend idx, raising affinity and awarding reciprocity Gold + Aether Shard. The caller records the gift in the server friend registry so the friend can claim it.
func (p *Profile) SendFriendGift(idx int) (string, error) {
	p.ensureFriendGiftCycle(time.Now())
	if idx < 0 || idx >= len(p.Friends) {
		return "", fmt.Errorf("progression: invalid friend index %d", idx)
	}
	if p.FriendGiftsSentToday >= MaxDailyFriendGifts {
		return "", fmt.Errorf("今日好友赠礼已达上限（%d/%d）", p.FriendGiftsSentToday, MaxDailyFriendGifts)
	}
	f := &p.Friends[idx]
	if f.Blocked {
		return "", fmt.Errorf("progression: friend is blocked")
	}
	if f.GiftedToday {
		return f.Name, fmt.Errorf("progression: already gifted %q today", f.Name)
	}
	f.GiftedToday = true
	p.FriendGiftsSentToday++
	f.Affinity = addAffinityCapped(f.Affinity, 25)
	p.creditGold(15)
	p.AddBagItemOrMail("aether-shard", 1, "好友互赠", "好友回礼补发：以太碎片")
	p.RecordQuestEvent(quest.Collected{Item: "social-act", Amount: 1}.Event())
	return f.Name, nil
}

// ClaimFriendGift claims the gift real friend idx sent today (GiftPending, synced from the server friend registry), granting Gold, a supply item (aether-shard x2 or health-potion x1), and +20 affinity. The caller consumes the gift in the registry first.
func (p *Profile) ClaimFriendGift(idx int) (name string, gold int, itemID string, qty int, err error) {
	p.ensureFriendGiftCycle(time.Now())
	if idx < 0 || idx >= len(p.Friends) {
		return "", 0, "", 0, fmt.Errorf("progression: invalid friend index %d", idx)
	}
	if p.FriendGiftsClaimedToday >= MaxDailyFriendGifts {
		return "", 0, "", 0, fmt.Errorf("今日好友收礼已达上限（%d/%d）", p.FriendGiftsClaimedToday, MaxDailyFriendGifts)
	}
	f := &p.Friends[idx]
	if f.Blocked || !f.GiftPending {
		return f.Name, 0, "", 0, fmt.Errorf("progression: no pending gift from %q", f.Name)
	}
	f.GiftPending = false
	p.FriendGiftsClaimedToday++
	f.Affinity = addAffinityCapped(f.Affinity, 20)
	gold = 25
	p.creditGold(gold)
	if idx%2 == 0 {
		itemID = "aether-shard"
		qty = 2
	} else {
		itemID = "health-potion"
		qty = 1
	}
	p.AddBagItemOrMail(itemID, qty, "好友赠礼", "好友礼物补发")
	return f.Name, gold, itemID, qty, nil
}

// CanClaimFriendGift reports whether ClaimFriendGift(idx) would succeed right now, without changing anything.
func (p *Profile) CanClaimFriendGift(idx int) bool {
	p.ensureFriendGiftCycle(time.Now())
	if idx < 0 || idx >= len(p.Friends) || p.FriendGiftsClaimedToday >= MaxDailyFriendGifts {
		return false
	}
	f := p.Friends[idx]
	return !f.Blocked && f.GiftPending
}

// BoostFriendAffinityByName adds affinity when whispering or interacting with a friend.
func (p *Profile) BoostFriendAffinityByName(name string, delta uint16) bool {
	for i := range p.Friends {
		if !p.Friends[i].Blocked && strings.EqualFold(p.Friends[i].Name, name) {
			p.Friends[i].Affinity = addAffinityCapped(p.Friends[i].Affinity, delta)
			return true
		}
	}
	return false
}
