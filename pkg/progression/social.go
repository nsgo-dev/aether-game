package progression

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
)

// GuildMember is one real character's membership in a shared server guild.
type GuildMember struct {
	Name     string `json:"name"` // display name as the character logged in
	Rank     uint8  `json:"rank"` // GuildRank* constant
	JoinedAt int64  `json:"joinedAt,omitempty"`
}

// GuildRecord is one server-wide guild shared by every character on the server. Level, XP, funds, perks, notice and the roster are guild-wide; each member's contribution points and daily check-in stay in that member's own save (Profile.Guild).
type GuildRecord struct {
	Name      string        `json:"name"`
	Tag       string        `json:"tag"`
	Notice    string        `json:"notice,omitempty"`
	Level     uint16        `json:"level"`
	XP        uint32        `json:"xp,omitempty"`
	Funds     uint32        `json:"funds,omitempty"`
	Perks     [4]uint8      `json:"perks,omitzero"`
	Open      bool          `json:"open,omitempty"` // anyone may join without an invite
	CreatedAt int64         `json:"createdAt,omitempty"`
	Members   []GuildMember `json:"members,omitempty"`
	// RankPerms configures each rank (index = rank); nil means DefaultGuildRankPerms.
	RankPerms []GuildRankPerm `json:"rankPerms,omitempty"`
	// BankGold and Bank are the shared guild bank; BankLog its newest GuildBankLogCap transactions (oldest first).
	BankGold uint32          `json:"bankGold,omitempty"`
	Bank     []GuildBankSlot `json:"bank,omitempty"`
	BankLog  []GuildBankTx   `json:"bankLog,omitempty"`
	// Withdrawn is each member's (canonical name) bank withdrawals today, for the per-rank daily limits.
	Withdrawn map[string]GuildWithdrawDay `json:"withdrawn,omitempty"`
}

// Key returns the canonical registry key of the guild name.
func (g GuildRecord) Key() string { return CanonicalName(g.Name) }

// Clone returns a deep copy of g.
func (g GuildRecord) Clone() GuildRecord {
	g.Members = slices.Clone(g.Members)
	g.RankPerms = slices.Clone(g.RankPerms)
	g.Bank = slices.Clone(g.Bank)
	g.BankLog = slices.Clone(g.BankLog)
	if g.Withdrawn != nil {
		w := make(map[string]GuildWithdrawDay, len(g.Withdrawn))
		for k, v := range g.Withdrawn {
			w[k] = v
		}
		g.Withdrawn = w
	}
	return g
}

// Member returns the index of the member whose canonical name is key, or -1.
func (g GuildRecord) Member(key string) int {
	for i, m := range g.Members {
		if CanonicalName(m.Name) == key {
			return i
		}
	}
	return -1
}

// AddGuildXP adds amount guild XP, levelling up (each level adds 100 funds) until GuildMaxLevel. It reports whether the guild levelled up.
func (g *GuildRecord) AddGuildXP(amount uint32) bool {
	if g.Level < 1 {
		g.Level = 1
	}
	g.XP += amount
	leveled := false
	for g.Level < GuildMaxLevel {
		need := GuildXPForNextLevel(g.Level)
		if g.XP < need {
			break
		}
		g.XP -= need
		g.Level++
		g.Funds += 100
		leveled = true
	}
	return leveled
}

// AuctionListing is one player listing on the shared server Auction House. The item is held in escrow by the listing, and the highest bid by the auction house, until it sells, expires or is cancelled.
type AuctionListing struct {
	ID         uint32 `json:"id"`
	ItemID     string `json:"itemId"`
	Count      uint16 `json:"count"`
	Seller     string `json:"seller"` // display name
	Bid        uint32 `json:"bid"`    // current highest bid, or the starting bid when HighBidder is empty
	Buyout     uint32 `json:"buyout"`
	HighBidder string `json:"highBidder,omitempty"`
	Deposit    uint32 `json:"deposit,omitempty"`
	PostedAt   int64  `json:"postedAt"`  // unix seconds
	ExpiresAt  int64  `json:"expiresAt"` // unix seconds
}

// FriendLink is a friend request (Accepted false, From asked To) or an accepted friendship between two real characters, keyed by their canonical names.
type FriendLink struct {
	From      string `json:"from"` // display name of the requester
	To        string `json:"to"`   // display name of the recipient
	Accepted  bool   `json:"accepted,omitempty"`
	Message   string `json:"message,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
	// GiftDay is the UTC day key (DailyCycleKey) of the last friendship gift From sent To, and GiftClaimedDay the day To claimed it. ReturnGiftDay and ReturnGiftClaimedDay track the gifts To sent From the same way.
	GiftDay              string `json:"giftDay,omitempty"`
	GiftClaimedDay       string `json:"giftClaimedDay,omitempty"`
	ReturnGiftDay        string `json:"returnGiftDay,omitempty"`
	ReturnGiftClaimedDay string `json:"returnGiftClaimedDay,omitempty"`
}

// Social pending row kinds (SocialPending.Kind).
const (
	// SocialPendingGuildInvites holds the guild keys that invited Target (a JSON string array).
	SocialPendingGuildInvites = "guild_invites"
	// SocialPendingPartyInvite holds the canonical name of the character that invited Target to its party (a JSON string).
	SocialPendingPartyInvite = "party_invite"
	// SocialPendingInbox holds the direct chat lines (whispers, guild and system notices) Target had not received when it went offline (a JSON array of chat messages).
	SocialPendingInbox = "inbox"
	// SocialPendingHubState holds server-wide hub counters such as the NPC vendor stock sold today (Target names the counter set). These rows never expire.
	SocialPendingHubState = "hub_state"
	// SocialPendingParty holds one player party of the hub's party registry (Target is the leader's canonical name, the payload a PartyRegistryRecord). These rows never expire; they are deleted when the party disbands.
	SocialPendingParty = "party"
	// SocialPendingBlocks holds one character's server-side block list (Target is the blocker's canonical name, the payload a JSON array of blocked display names). These rows never expire; they are deleted when the list empties.
	SocialPendingBlocks = "blocks"
)

// PartyRegistryRecord is one player party in the server's authoritative party registry: the leader and the real players who joined it. Raid marks a 10-player raid group (up to MaxRaidCompanions members besides the leader) instead of a 5-player party.
type PartyRegistryRecord struct {
	Leader  string                `json:"leader"`
	Raid    bool                  `json:"raid,omitempty"`
	Members []PartyRegistryMember `json:"members,omitempty"`
	// LootMode is the party's loot rule for trash drops (PartyLootPersonal or PartyLootNeedGreed), set by the leader.
	LootMode uint8 `json:"lootMode,omitempty"`
}

// PartyRegistryMember is one real player in a PartyRegistryRecord (the leader is not listed).
type PartyRegistryMember struct {
	Name  string `json:"name"`
	Class uint8  `json:"class"`
	Level uint16 `json:"level"`
}

// SocialPending is one persisted piece of short-lived social state, keyed by Kind and Target (a canonical character name, or a counter name for SocialPendingHubState). Payload is kind-specific JSON. Rows other than SocialPendingHubState expire: the hub drops them on load once they are older than their kind's TTL.
type SocialPending struct {
	Kind      string          `json:"kind"`
	Target    string          `json:"target"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt int64           `json:"createdAt"` // unix seconds
}

// FromKey and ToKey return the canonical names of the two characters.
func (l FriendLink) FromKey() string { return CanonicalName(l.From) }
func (l FriendLink) ToKey() string   { return CanonicalName(l.To) }

// AuctionLetter is an Auction House letter (a bought item, sale proceeds, a bid refund or a returned listing) that has been settled but not yet delivered to its recipient's mailbox. It is persisted until delivery so a full mailbox or a restart never loses value that already left the buyer or the listing.
type AuctionLetter struct {
	ID        uint64     `json:"id"`
	Recipient string     `json:"recipient"`
	Mail      MailRecord `json:"mail"`
}

// SocialStore persists the server-shared social registries: guilds, Auction House listings and their undelivered letters, friend links (with their daily gifts), and short-lived pending state (invites, undelivered chat lines, hub counters).
type SocialStore interface {
	SaveSocialPending(p SocialPending) error
	DeleteSocialPending(kind, target string) error
	ListSocialPending() ([]SocialPending, error)
	SaveGuild(g GuildRecord) error
	DeleteGuild(name string) error
	ListGuilds() ([]GuildRecord, error)
	SaveAuction(a AuctionListing) error
	DeleteAuction(id uint32) error
	ListAuctions() ([]AuctionListing, error)
	SaveAuctionLetter(l AuctionLetter) error
	DeleteAuctionLetter(id uint64) error
	ListAuctionLetters() ([]AuctionLetter, error)
	SaveFriendLink(l FriendLink) error
	DeleteFriendLink(from, to string) error
	ListFriendLinks() ([]FriendLink, error)
}

// LeaderboardScores are the server leaderboard scores of one character.
type LeaderboardScores struct {
	Level        uint32 // character level
	PvPRating    uint32 // arena rating
	Achievements uint32 // achievement points
	MythicPlus   uint32 // best keystone level completed in time
	// MythicBestSec is the fastest Mythic Ascent clear per dungeon (by encounter ID, zero entries unused). It is an array, not a map, so the scores stay comparable.
	MythicBestSec [data.FivePlayerWingCount]MythicTime
}

// MythicTime is the fastest Mythic Ascent clear of one dungeon in whole seconds.
type MythicTime struct {
	ID  string
	Sec uint32
}

// MythicSec returns the fastest Mythic Ascent clear of dungeon encounter id in whole seconds (ok is false when never cleared).
func (s LeaderboardScores) MythicSec(id string) (uint32, bool) {
	for _, t := range s.MythicBestSec {
		if t.ID == id && t.Sec > 0 {
			return t.Sec, true
		}
	}
	return 0, false
}

// Leaderboard board indices. Boards BoardLevel..BoardMythicPlus are the character boards of the legacy SocialView; BoardGuildLevel ranks guilds, and BoardMythicTime0+i ranks the fastest Mythic Ascent clear of five-player dungeon i (lower is better).
const (
	BoardLevel = iota
	BoardPvPRating
	BoardAchievements
	BoardMythicPlus
	BoardCount
)

const (
	BoardGuildLevel  = BoardCount
	BoardMythicTime0 = BoardCount + 1
	// AllBoardCount is the number of leaderboards: four character boards, the guild board and one best-time board per five-player dungeon.
	AllBoardCount = BoardMythicTime0 + data.FivePlayerWingCount
)

// MythicBestTimes returns the fastest Mythic Ascent clears from a DungeonBestSec map ("<encounterID>:<difficulty>" keys), ordered by encounter ID; at most data.FivePlayerWingCount dungeons are kept.
func MythicBestTimes(best map[string]float32) [data.FivePlayerWingCount]MythicTime {
	suffix := fmt.Sprintf(":%d", data.DiffMythicPlus)
	var all []MythicTime
	for k, sec := range best {
		id, ok := strings.CutSuffix(k, suffix)
		if !ok || id == "" || sec <= 0 {
			continue
		}
		all = append(all, MythicTime{ID: id, Sec: uint32(max(1, min(math.Round(float64(sec)), math.MaxUint32)))})
	}
	slices.SortFunc(all, func(a, b MythicTime) int { return strings.Compare(a.ID, b.ID) })
	var out [data.FivePlayerWingCount]MythicTime
	copy(out[:], all)
	return out
}

// Score returns the board value of s for board idx.
func (s LeaderboardScores) Score(board int) uint32 {
	switch board {
	case BoardPvPRating:
		return s.PvPRating
	case BoardAchievements:
		return s.Achievements
	case BoardMythicPlus:
		return s.MythicPlus
	default:
		return s.Level
	}
}

// ScoresFromSnapshot computes the leaderboard scores of a saved character without restoring the whole profile.
func ScoresFromSnapshot(s ProfileSnapshot) LeaderboardScores {
	var ach uint32
	for _, def := range AchievementCatalog {
		if s.Achievements.CompletedMask&(1<<def.Idx) != 0 {
			ach += uint32(def.Points)
		}
	}
	rating := uint32(s.Realm.ArenaRating)
	if rating == 0 {
		rating = 1200
	}
	return LeaderboardScores{
		Level:         uint32(max(1, s.Level)),
		PvPRating:     rating,
		Achievements:  ach,
		MythicPlus:    uint32(s.Instance.BestKeyLevel),
		MythicBestSec: MythicBestTimes(s.DungeonBestSec),
	}
}

// LeaderboardScores computes the live leaderboard scores of p.
func (p *Profile) LeaderboardScores() LeaderboardScores {
	p.EnsureRealmInitialized()
	return LeaderboardScores{
		Level:         uint32(max(1, p.Level)),
		PvPRating:     uint32(p.Realm.ArenaRating),
		Achievements:  uint32(p.AchievementPoints()),
		MythicPlus:    uint32(p.Instance.BestKeyLevel),
		MythicBestSec: MythicBestTimes(p.DungeonBestSec),
	}
}

// memorySocial is MemoryStore's SocialStore state.
type memorySocial struct {
	guilds   map[string]GuildRecord
	auctions map[uint32]AuctionListing
	letters  map[uint64]AuctionLetter
	links    map[[2]string]FriendLink
	pending  map[[2]string]SocialPending
	// nameKeys is the NameKeyStore index: name skeleton -> character display name.
	nameKeys map[string]string
}

func (m *MemoryStore) socialLocked() *memorySocial {
	if m.social == nil {
		m.social = &memorySocial{
			guilds:   make(map[string]GuildRecord),
			auctions: make(map[uint32]AuctionListing),
			letters:  make(map[uint64]AuctionLetter),
			links:    make(map[[2]string]FriendLink),
			pending:  make(map[[2]string]SocialPending),
			nameKeys: make(map[string]string),
		}
	}
	return m.social
}

// SaveSocialPending implements SocialStore.
func (m *MemoryStore) SaveSocialPending(p SocialPending) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.Payload = slices.Clone(p.Payload)
	m.socialLocked().pending[[2]string{p.Kind, p.Target}] = p
	return nil
}

// DeleteSocialPending implements SocialStore.
func (m *MemoryStore) DeleteSocialPending(kind, target string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.socialLocked().pending, [2]string{kind, target})
	return nil
}

// ListSocialPending implements SocialStore.
func (m *MemoryStore) ListSocialPending() ([]SocialPending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SocialPending, 0, len(m.socialLocked().pending))
	for _, p := range m.social.pending {
		p.Payload = slices.Clone(p.Payload)
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b SocialPending) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Target, b.Target)
	})
	return out, nil
}

// SaveAuctionLetter implements SocialStore.
func (m *MemoryStore) SaveAuctionLetter(l AuctionLetter) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.socialLocked().letters[l.ID] = l
	return nil
}

// DeleteAuctionLetter implements SocialStore.
func (m *MemoryStore) DeleteAuctionLetter(id uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.socialLocked().letters, id)
	return nil
}

// ListAuctionLetters implements SocialStore.
func (m *MemoryStore) ListAuctionLetters() ([]AuctionLetter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AuctionLetter, 0, len(m.socialLocked().letters))
	for _, l := range m.social.letters {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b AuctionLetter) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	return out, nil
}

// SaveGuild implements SocialStore.
func (m *MemoryStore) SaveGuild(g GuildRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.socialLocked().guilds[g.Key()] = g.Clone()
	return nil
}

// DeleteGuild implements SocialStore.
func (m *MemoryStore) DeleteGuild(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.socialLocked().guilds, CanonicalName(name))
	return nil
}

// ListGuilds implements SocialStore.
func (m *MemoryStore) ListGuilds() ([]GuildRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]GuildRecord, 0, len(m.socialLocked().guilds))
	for _, g := range m.social.guilds {
		out = append(out, g.Clone())
	}
	slices.SortFunc(out, func(a, b GuildRecord) int { return strings.Compare(a.Key(), b.Key()) })
	return out, nil
}

// SaveAuction implements SocialStore.
func (m *MemoryStore) SaveAuction(a AuctionListing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.socialLocked().auctions[a.ID] = a
	return nil
}

// DeleteAuction implements SocialStore.
func (m *MemoryStore) DeleteAuction(id uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.socialLocked().auctions, id)
	return nil
}

// ListAuctions implements SocialStore.
func (m *MemoryStore) ListAuctions() ([]AuctionListing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AuctionListing, 0, len(m.socialLocked().auctions))
	for _, a := range m.social.auctions {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b AuctionListing) int { return int(a.ID) - int(b.ID) })
	return out, nil
}

// SaveFriendLink implements SocialStore.
func (m *MemoryStore) SaveFriendLink(l FriendLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.socialLocked().links[[2]string{l.FromKey(), l.ToKey()}] = l
	return nil
}

// DeleteFriendLink implements SocialStore.
func (m *MemoryStore) DeleteFriendLink(from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.socialLocked().links, [2]string{CanonicalName(from), CanonicalName(to)})
	return nil
}

// ListFriendLinks implements SocialStore.
func (m *MemoryStore) ListFriendLinks() ([]FriendLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]FriendLink, 0, len(m.socialLocked().links))
	for _, l := range m.social.links {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b FriendLink) int {
		if c := strings.Compare(a.FromKey(), b.FromKey()); c != 0 {
			return c
		}
		return strings.Compare(a.ToKey(), b.ToKey())
	})
	return out, nil
}

var _ SocialStore = (*MemoryStore)(nil)
