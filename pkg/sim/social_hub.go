package sim

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	// auctionDuration is how long a shared Auction House listing stays up before it expires (sold to the high bidder, or returned to the seller by mail).
	auctionDuration = 24 * time.Hour
	// maxAuctionsPerSeller caps the live listings one character may hold.
	maxAuctionsPerSeller = 8
	// vendorDailyStock is how many of each NPC vendor listing the Auction House sells server-wide per UTC day.
	vendorDailyStock = 3
	// vendorAuctionSeller labels the NPC vendor listings so players never mistake them for player sellers.
	vendorAuctionSeller = "拍卖行商会"
	vendorAuctionRealm  = "NPC 补给"
	// vendorAuctionIDBase is the ID range of the NPC vendor listings (player listing IDs stay far below it).
	vendorAuctionIDBase uint32 = 0xFFFF0000
	// leaderboardRefreshInterval is how often the leaderboards are recomputed from the stored profiles.
	leaderboardRefreshInterval = 60 * time.Second
	// leaderboardRows is the number of rows kept per leaderboard (the top 100).
	leaderboardRows = protocol.MaxBoardRows
	// maxGuildInvites caps pending guild invites per character.
	maxGuildInvites = protocol.MaxGuildInvites
	// maxInboxChats caps undelivered direct chat lines per character.
	maxInboxChats = 32
	// pvpPracticeOfferAfter is how long a PvP queue may stay unfilled before a labelled practice match against AI bots is offered.
	pvpPracticeOfferAfter = 30 * time.Second
	// pvpMatchGatherTimeout cancels a found PvP match whose players have not all arrived in the match room.
	pvpMatchGatherTimeout = 60 * time.Second
	// lfgMaxGroupWait closes an open cross-room LFG group to new humans after this long.
	lfgMaxGroupWait = 45 * time.Second
	// settlementAlertAfter is how many failed delivery attempts an Auction House letter makes before it is reported to the operators. The letter itself is never dropped: it stays queued (and persisted) until the recipient's mailbox has room.
	settlementAlertAfter = 50
	// settlementRetryMax caps the backoff between delivery attempts of a letter whose recipient's mailbox is full.
	settlementRetryMax = 5 * time.Minute
)

var (
	errGuildNotFound   = errors.New("公会不存在")
	errNotInGuild      = errors.New("你不在任何公会中")
	errGuildRank       = errors.New("公会职位不足")
	errNoSuchCharacter = errors.New("找不到该角色")
	errNotOnline       = errors.New("对方不在线")
)

// Presence describes where a character currently is, for friend lists, guild rosters and invites.
type Presence struct {
	Name    string
	Online  bool
	Class   uint8
	Level   uint16
	Zone    string
	RoomTag string
}

type presenceEntry struct {
	Presence
	world  *World
	peer   netplay.PeerID
	scores progression.LeaderboardScores
}

type knownCharacter struct {
	Name   string
	Class  uint8
	Level  uint16
	Scores progression.LeaderboardScores
}

// LeaderRow is one leaderboard row. Rows with equal scores share a Rank (1, 2, 2, 4) and are listed by name.
type LeaderRow struct {
	Rank  uint16
	Name  string
	Class uint8 // character class; on the guild board the member count
	Score uint32
}

type auctionLetter struct {
	id        uint64
	recipient string
	mail      progression.MailRecord
	attempts  int
	retryAt   time.Time
}

// RoomTransfer asks a client to move to another room (a found PvP match or LFG group). Seq increases per character, so the client follows each request once.
type RoomTransfer struct {
	Seq    uint32
	Tag    string
	Reason string
}

type pvpQueueEntry struct {
	key, name string
	rating    uint16
	since     time.Time
	offered   bool
}

type pvpMatch struct {
	id      uint32
	kind    progression.PvPKind
	ratings map[string]uint16 // queued rating per canonical name, for dodge penalties
	tag     string
	teams   [2][]string // canonical names
	names   map[string]string
	origins map[string]string // room tag each player came from, to send it back after a fight in a dedicated match room
	created time.Time
	started bool
}

type lfgEntry struct {
	key, name string
	class     uint8
	role      uint8
	level     uint16
	isRaid    bool
	random    bool
	diff      uint8
	wing      uint8
	since     time.Time
	world     *World
	// members are the real players that joined this entry's open group (only on group leaders).
	members []progression.PartyMemberRecord
}

type partyJoin struct {
	name  string
	class uint8
	level uint16
}

// SocialHub is the server-wide registry behind the MMO layer: online presence, guilds, friends, the shared Auction House, leaderboards, direct chat (whispers and guild chat), PvP queues and cross-room LFG. It is shared by every World attached to the same LiveOpsHub.
//
// Worlds run on separate goroutines, so all hub state is guarded by mu and the hub never touches a playerState or Profile. Worlds pull changes for the characters they own (Version, TakeChats, TakeTransfer, ...) on their own goroutine. Callbacks passed to the hub (auction charges) only touch the calling character's own profile.
type SocialHub struct {
	mu       sync.Mutex
	now      func() time.Time
	store    progression.SocialStore
	profiles progression.Store
	attached bool
	// loading is set while one Attach reads the store, so a concurrent Attach does not load twice; attachRetryAt spaces out retries after a failed load.
	loading       bool
	attachRetryAt time.Time
	writer        *socialWriter
	// alert reports operator alerts (the LiveOpsHub's anti-cheat/ops feed); retryBase overrides the writer's backoff base (tests).
	alert     func(string)
	retryBase time.Duration

	online map[string]*presenceEntry
	known  map[string]knownCharacter
	// missing caches names the store did not know (until the expiry time), and lookups the recent store reads per requesting character, so unknown-name lookups cannot hammer the store from the World goroutines.
	missing map[string]time.Time
	lookups map[string][]time.Time
	// forgotten records when each deleted character was forgotten, so a leaderboard refresh that read the store before the deletion does not bring it back.
	forgotten map[string]time.Time
	versions  map[string]uint64
	inbox     map[string][]protocol.ChatMessage

	guilds   map[string]*progression.GuildRecord
	memberOf map[string]string
	invites  map[string][]string

	links map[[2]string]progression.FriendLink
	gifts map[[2]string]string

	auctions      map[uint32]*progression.AuctionListing
	nextAuctionID uint32
	vendorDay     string
	vendorSold    map[int]int
	letters       []auctionLetter
	nextLetterID  uint64

	boards [progression.AllBoardCount][]LeaderRow
	// ranks is each character's rank per board, boardTotals the ranked entries per board, and guildRanks each guild's rank on the guild board (canonical guild key).
	ranks       map[string][progression.AllBoardCount]uint16
	boardTotals [progression.AllBoardCount]int
	guildRanks  map[string]uint16
	// dungeonIDs are the encounter IDs of the five-player dungeons, one best-time board each (set by the first World that attaches).
	dungeonIDs []string
	// dungeonNames are the display names of dungeonIDs.
	dungeonNames  []string
	lastRefresh   time.Time
	refreshing    bool
	refreshSerial uint64

	pvpQueues   [3][]pvpQueueEntry // 0 rated 1v1 Arena, 1 Battleground, 2 rated 2v2 Arena (pvpQueueIndex)
	pvpDodges   map[string][]PvPDodge
	matches     map[uint32]*pvpMatch
	matchOf     map[string]uint32
	nextMatchID uint32
	transfers   map[string]RoomTransfer
	transferSeq map[string]uint32

	lfg         []*lfgEntry
	lfgLeaderOf map[string]string

	partyInvites map[string]string
	// partyInviteAt is when each pending party invite was sent (unix seconds), kept with the persisted row.
	partyInviteAt map[string]int64
	partyJoins    map[string][]partyJoin
	// parties is the authoritative registry of player parties keyed by the leader's canonical name, persisted like guilds (one SocialPendingParty row per party); partyOf maps every member's key, leader included, to its leader's key. Each member's profile mirrors it on sync (World.syncSocial).
	parties map[string]*progression.PartyRegistryRecord
	partyOf map[string]string
	// inboxStored marks characters whose undelivered chat lines were persisted at logout, so draining them deletes the row.
	inboxStored map[string]bool

	// blocks is every character's server-side block list: blocker key -> blocked key -> blocked display name. Persisted as SocialPendingBlocks rows.
	blocks map[string]map[string]string
	// replyTo is who /r answers for each character: the display name of the last player that whispered it.
	replyTo map[string]string
	// offlineAt records when a party member went offline; members offline longer than partyReconnectGrace leave their party.
	offlineAt map[string]time.Time
	// readyChecks holds the running party ready check per party leader key.
	readyChecks map[string]*partyReadyCheck

	// The role-based group finder (lfg.go).
	roleQueue      []*roleEntry
	proposals      map[uint32]*roleProposal
	proposalOf     map[string]uint32
	nextProposalID uint32
	roleLockouts   map[string]time.Time
	roleWaits      [3][]time.Duration
	roleGroups     map[string]*roleGroup
	roleGroupOf    map[string]string
	roleStepAt     time.Time
}

func newSocialHub() *SocialHub {
	return &SocialHub{
		online:        make(map[string]*presenceEntry),
		known:         make(map[string]knownCharacter),
		missing:       make(map[string]time.Time),
		lookups:       make(map[string][]time.Time),
		forgotten:     make(map[string]time.Time),
		versions:      make(map[string]uint64),
		inbox:         make(map[string][]protocol.ChatMessage),
		guilds:        make(map[string]*progression.GuildRecord),
		memberOf:      make(map[string]string),
		invites:       make(map[string][]string),
		links:         make(map[[2]string]progression.FriendLink),
		gifts:         make(map[[2]string]string),
		auctions:      make(map[uint32]*progression.AuctionListing),
		nextAuctionID: 1,
		vendorSold:    make(map[int]int),
		ranks:         make(map[string][progression.AllBoardCount]uint16),
		guildRanks:    make(map[string]uint16),
		blocks:        make(map[string]map[string]string),
		replyTo:       make(map[string]string),
		offlineAt:     make(map[string]time.Time),
		readyChecks:   make(map[string]*partyReadyCheck),
		proposals:     make(map[uint32]*roleProposal),
		proposalOf:    make(map[string]uint32),
		roleLockouts:  make(map[string]time.Time),
		roleGroups:    make(map[string]*roleGroup),
		roleGroupOf:   make(map[string]string),
		matches:       make(map[uint32]*pvpMatch),
		matchOf:       make(map[string]uint32),
		nextMatchID:   1,
		transfers:     make(map[string]RoomTransfer),
		transferSeq:   make(map[string]uint32),
		lfgLeaderOf:   make(map[string]string),
		partyInvites:  make(map[string]string),
		partyInviteAt: make(map[string]int64),
		partyJoins:    make(map[string][]partyJoin),
		parties:       make(map[string]*progression.PartyRegistryRecord),
		partyOf:       make(map[string]string),
		inboxStored:   make(map[string]bool),
	}
}

// Social returns the server-shared SocialHub of h.
func (h *LiveOpsHub) Social() *SocialHub {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.social == nil {
		h.social = newSocialHub()
		h.social.alert = h.RecordAntiCheatAlert
	}
	return h.social
}

// social returns the SocialHub shared by every World on w's LiveOpsHub, attaching w's store on first use.
func (w *World) social() *SocialHub {
	s := w.ensureOpsHub().Social()
	s.attachFromWorld(w)
	return s
}

func (s *SocialHub) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// SetClock replaces the hub clock (tests).
func (s *SocialHub) SetClock(now func() time.Time) {
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

// socialWriter persists hub changes off the World goroutines, strictly in order. Its queue is unbounded, so enqueueing (done under the hub lock) never blocks a World tick even while the store is down; a failed write is retried with capped exponential backoff and is never skipped, because a later write of the same record must not land before it.
type socialWriter struct {
	store progression.SocialStore
	alert func(string)
	base  time.Duration
	limit time.Duration

	mu       sync.Mutex
	wake     *sync.Cond
	queue    []socialOp
	failures uint64
	failing  bool
}

// A socialOp is either a store write or a flush barrier acknowledged after dequeue.
type socialOp struct {
	desc    string
	run     func(progression.SocialStore) error
	barrier chan struct{}
}

const (
	// socialWriteRetryBase and socialWriteRetryMax bound the backoff between attempts of a failing registry write.
	socialWriteRetryBase = 100 * time.Millisecond
	socialWriteRetryMax  = 10 * time.Second
	// socialWriteAlertAfter is how many failed attempts of one write raise an operator alert (once per write).
	socialWriteAlertAfter = 10
	// socialFlushTimeout bounds how long Flush waits for the queue to drain, so a store outage cannot hang shutdown forever.
	socialFlushTimeout = 30 * time.Second
)

// SocialStats reports the registry writer's state for metrics and readiness.
type SocialStats struct {
	// Pending counts queued registry writes, including one being retried.
	Pending int
	// Failures counts failed write attempts since start.
	Failures uint64
	// Failing reports that the write at the head of the queue last failed and is waiting for a retry.
	Failing bool
}

func newSocialWriter(store progression.SocialStore, alert func(string), base, limit time.Duration) *socialWriter {
	w := &socialWriter{store: store, alert: alert, base: base, limit: limit}
	w.wake = sync.NewCond(&w.mu)
	go w.run()
	return w
}

func (w *socialWriter) enqueue(op socialOp) {
	w.mu.Lock()
	w.queue = append(w.queue, op)
	w.mu.Unlock()
	w.wake.Signal()
}

func (w *socialWriter) flushBarrier() <-chan struct{} {
	done := make(chan struct{})
	w.enqueue(socialOp{barrier: done})
	return done
}

func (w *socialWriter) run() {
	attempts := 0
	for {
		w.mu.Lock()
		for len(w.queue) == 0 {
			w.wake.Wait()
		}
		op := w.queue[0]
		var err error
		if op.barrier == nil {
			w.mu.Unlock()
			err = op.run(w.store)
			w.mu.Lock()
		}
		if err == nil {
			w.queue[0] = socialOp{}
			w.queue = w.queue[1:]
			if op.barrier != nil {
				close(op.barrier)
			}
			recovered := w.failing
			w.failing = false
			w.mu.Unlock()
			if recovered {
				log.Printf("social registry writes recovered after %d failed attempts of %s", attempts, op.desc)
			}
			attempts = 0
			continue
		}
		w.failures++
		first := !w.failing
		w.failing = true
		w.mu.Unlock()
		attempts++
		if first {
			// Logged once per burst of failures; the counter and the pending gauge track the rest.
			log.Printf("social registry write %s failed, retrying with backoff: %v", op.desc, err)
		}
		if attempts == socialWriteAlertAfter && w.alert != nil {
			w.alert(fmt.Sprintf("[社交系统] 数据写入连续失败 %d 次（%s）：%v，写入仍在重试", attempts, op.desc, err))
		}
		time.Sleep(min(w.limit, w.base<<min(attempts-1, 16)))
	}
}

func (w *socialWriter) stats() SocialStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return SocialStats{Pending: len(w.queue), Failures: w.failures, Failing: w.failing}
}

// persist queues a registry write. Callers hold s.mu; enqueueing never blocks.
func (s *SocialHub) persist(desc string, op func(progression.SocialStore) error) {
	if s.store == nil {
		return
	}
	if s.writer == nil {
		base, limit := socialWriteRetryBase, socialWriteRetryMax
		if s.retryBase > 0 {
			base = s.retryBase
		}
		s.writer = newSocialWriter(s.store, s.alert, base, max(base, limit))
	}
	s.writer.enqueue(socialOp{desc: desc, run: op})
}

// Stats reports the registry writer's backlog and failures.
func (s *SocialHub) Stats() SocialStats {
	s.mu.Lock()
	w := s.writer
	s.mu.Unlock()
	if w == nil {
		return SocialStats{}
	}
	return w.stats()
}

// Flush waits until every registry write queued so far has reached the store. It gives up after socialFlushTimeout (the writes stay queued and keep retrying) and reports that as an error.
func (s *SocialHub) Flush() error {
	s.mu.Lock()
	w := s.writer
	s.mu.Unlock()
	if w == nil {
		return nil
	}
	done := w.flushBarrier()
	select {
	case <-done:
		return nil
	case <-time.After(socialFlushTimeout):
		return fmt.Errorf("social registry writes still pending after %s (%d queued)", socialFlushTimeout, w.stats().Pending)
	}
}

// socialStoreOf unwraps a SaveQueue to find a store that also persists the social registries.
func socialStoreOf(store progression.Store) progression.SocialStore {
	for store != nil {
		if ss, ok := store.(progression.SocialStore); ok {
			return ss
		}
		q, ok := store.(*progression.SaveQueue)
		if !ok {
			return nil
		}
		store = q.Inner()
	}
	return nil
}

// socialAttachRetry spaces out the World-driven retries of a failed registry load.
const socialAttachRetry = 5 * time.Second

func (s *SocialHub) attachFromWorld(w *World) {
	now := s.clock()
	s.mu.Lock()
	skip := s.attached || s.loading || now.Before(s.attachRetryAt)
	s.mu.Unlock()
	if skip || w.store == nil {
		return
	}
	if err := s.Attach(w.store); err != nil {
		s.mu.Lock()
		s.attachRetryAt = now.Add(socialAttachRetry)
		s.mu.Unlock()
		w.ensureOpsHub().RecordAntiCheatAlert("[社交系统] 加载公会/拍卖行/好友数据失败，稍后重试：" + err.Error())
	}
}

// socialPendingTTL is how long a persisted pending row of each kind stays valid; older rows are dropped on load.
var socialPendingTTL = map[string]time.Duration{
	progression.SocialPendingGuildInvites: 7 * 24 * time.Hour,
	progression.SocialPendingPartyInvite:  10 * time.Minute,
	progression.SocialPendingInbox:        7 * 24 * time.Hour,
}

// hubStateVendor is the SocialPendingHubState target holding the NPC vendor stock sold today.
const hubStateVendor = "vendor"

type vendorState struct {
	Day  string      `json:"day"`
	Sold map[int]int `json:"sold,omitempty"`
}

// Attach loads the persisted guilds, Auction House listings, letters, friend links (with gifts) and pending invites, chat lines and hub counters from store (when it implements progression.SocialStore, directly or behind a SaveQueue) and persists every later change there. Profiles in store feed the leaderboards and offline character lookups. The hub only switches to the store once every load succeeded: a failed load leaves the hub detached (changes made meanwhile stay in memory and are not written over the stored rows) and a later call retries. After one successful call further calls have no effect.
//
// PvP and LFG queues are deliberately session-only: they only make sense for characters that are online in this process.
func (s *SocialHub) Attach(store progression.Store) error {
	s.mu.Lock()
	if s.attached || s.loading {
		s.mu.Unlock()
		return nil
	}
	if s.profiles == nil {
		s.profiles = store
	}
	ss := socialStoreOf(store)
	if ss == nil {
		s.attached = true
		s.profiles = store
		s.mu.Unlock()
		return nil
	}
	s.loading = true
	s.mu.Unlock()
	loaded, err := loadSocial(ss)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loading = false
	if err != nil {
		return err
	}
	s.attached = true
	s.profiles = store
	s.store = ss
	s.applyLoadedLocked(loaded)
	return nil
}

type socialSnapshot struct {
	guilds   []progression.GuildRecord
	auctions []progression.AuctionListing
	links    []progression.FriendLink
	letters  []progression.AuctionLetter
	pending  []progression.SocialPending
}

func loadSocial(ss progression.SocialStore) (socialSnapshot, error) {
	var out socialSnapshot
	var err error
	if out.guilds, err = ss.ListGuilds(); err != nil {
		return out, fmt.Errorf("load guilds: %w", err)
	}
	if out.auctions, err = ss.ListAuctions(); err != nil {
		return out, fmt.Errorf("load auctions: %w", err)
	}
	if out.links, err = ss.ListFriendLinks(); err != nil {
		return out, fmt.Errorf("load friend links: %w", err)
	}
	if out.letters, err = ss.ListAuctionLetters(); err != nil {
		return out, fmt.Errorf("load auction letters: %w", err)
	}
	if out.pending, err = ss.ListSocialPending(); err != nil {
		return out, fmt.Errorf("load pending social state: %w", err)
	}
	return out, nil
}

func (s *SocialHub) applyLoadedLocked(loaded socialSnapshot) {
	// Letters settled before the last shutdown are delivered first, ahead of any queued since this hub started.
	restored := make([]auctionLetter, 0, len(loaded.letters)+len(s.letters))
	for _, l := range loaded.letters {
		if l.Mail.Ref == "" {
			// Rows queued by an older build: their id is stable, so the same ref is derived on every load.
			l.Mail.Ref = legacyAuctionLetterRef(l.ID)
		}
		restored = append(restored, auctionLetter{id: l.ID, recipient: l.Recipient, mail: l.Mail})
		s.nextLetterID = max(s.nextLetterID, l.ID)
	}
	for _, l := range s.letters {
		// Letters queued before Attach were never persisted: give them fresh ids past the restored rows and persist them now.
		s.nextLetterID++
		l.id = s.nextLetterID
		l.mail.Ref = auctionLetterRef(l.id, s.clock())
		rec := progression.AuctionLetter{ID: l.id, Recipient: l.recipient, Mail: l.mail}
		s.persist(fmt.Sprintf("save auction letter %d", rec.ID), func(st progression.SocialStore) error { return st.SaveAuctionLetter(rec) })
		restored = append(restored, l)
	}
	s.letters = restored
	// Changes made while the hub was detached (a failed or not yet run load) were never written. The stored rows win on conflict; everything else is kept and written now.
	early := s.guilds
	s.guilds = make(map[string]*progression.GuildRecord, len(loaded.guilds)+len(early))
	for i := range loaded.guilds {
		g := loaded.guilds[i].Clone()
		s.guilds[g.Key()] = &g
	}
	for _, gk := range slices.Sorted(maps.Keys(early)) {
		if _, taken := s.guilds[gk]; !taken {
			s.guilds[gk] = early[gk]
			s.saveGuildLocked(early[gk])
		}
	}
	clear(s.memberOf)
	for _, gk := range slices.Sorted(maps.Keys(s.guilds)) {
		for _, m := range s.guilds[gk].Members {
			s.memberOf[progression.CanonicalName(m.Name)] = gk
		}
	}
	earlyAuctions := s.auctions
	s.auctions = make(map[uint32]*progression.AuctionListing, len(loaded.auctions)+len(earlyAuctions))
	s.nextAuctionID = max(s.nextAuctionID, 1)
	for i := range loaded.auctions {
		a := loaded.auctions[i]
		s.auctions[a.ID] = &a
		if a.ID >= s.nextAuctionID {
			s.nextAuctionID = a.ID + 1
		}
	}
	for _, id := range slices.Sorted(maps.Keys(earlyAuctions)) {
		// Listings posted while detached hold escrowed items: renumber them past the stored rows instead of letting a stored row replace them.
		a := earlyAuctions[id]
		a.ID = s.nextAuctionID
		s.nextAuctionID++
		s.auctions[a.ID] = a
		c := *a
		s.persist(fmt.Sprintf("save auction %d", c.ID), func(st progression.SocialStore) error { return st.SaveAuction(c) })
	}
	earlyLinks := s.links
	s.links = make(map[[2]string]progression.FriendLink, len(loaded.links)+len(earlyLinks))
	for _, l := range loaded.links {
		fk, tk := l.FromKey(), l.ToKey()
		s.links[linkKey(fk, tk)] = l
		if v := giftState(l.GiftDay, l.GiftClaimedDay); v != "" {
			s.gifts[linkKey(fk, tk)] = v
		}
		if v := giftState(l.ReturnGiftDay, l.ReturnGiftClaimedDay); v != "" {
			s.gifts[linkKey(tk, fk)] = v
		}
	}
	for _, k := range slices.SortedFunc(maps.Keys(earlyLinks), compareLinkKeys) {
		if _, ok := s.giftLinkLocked(k[0], k[1]); ok {
			continue
		}
		s.links[k] = earlyLinks[k]
		s.saveLinkLocked(k)
	}
	now := s.clock()
	for _, p := range loaded.pending {
		if ttl, ok := socialPendingTTL[p.Kind]; ok && now.Sub(time.Unix(p.CreatedAt, 0)) > ttl {
			kind, target := p.Kind, p.Target
			s.persist("expire pending "+kind, func(st progression.SocialStore) error { return st.DeleteSocialPending(kind, target) })
			continue
		}
		s.applyPendingLocked(p)
	}
}

// applyPendingLocked restores one persisted pending row. Rows that fail to decode are skipped: they only hold short-lived convenience state.
func (s *SocialHub) applyPendingLocked(p progression.SocialPending) {
	switch p.Kind {
	case progression.SocialPendingGuildInvites:
		var keys []string
		if json.Unmarshal(p.Payload, &keys) == nil && len(keys) > 0 {
			merged := slices.Clone(keys)
			for _, k := range s.invites[p.Target] {
				if !slices.Contains(merged, k) {
					merged = append(merged, k)
				}
			}
			if len(merged) > maxGuildInvites {
				merged = merged[len(merged)-maxGuildInvites:]
			}
			s.invites[p.Target] = merged
		}
	case progression.SocialPendingPartyInvite:
		var inviter string
		if json.Unmarshal(p.Payload, &inviter) == nil && inviter != "" {
			if _, ok := s.partyInvites[p.Target]; !ok {
				s.partyInvites[p.Target] = inviter
				s.partyInviteAt[p.Target] = p.CreatedAt
			}
		}
	case progression.SocialPendingInbox:
		var msgs []protocol.ChatMessage
		if json.Unmarshal(p.Payload, &msgs) == nil && len(msgs) > 0 {
			q := append(msgs, s.inbox[p.Target]...)
			if len(q) > maxInboxChats {
				q = q[len(q)-maxInboxChats:]
			}
			s.inbox[p.Target] = q
			s.inboxStored[p.Target] = true
		}
	case progression.SocialPendingParty:
		var rec progression.PartyRegistryRecord
		if json.Unmarshal(p.Payload, &rec) != nil || rec.Leader == "" || p.Target == "" {
			return
		}
		if _, taken := s.partyOf[p.Target]; taken {
			return
		}
		party := &progression.PartyRegistryRecord{Leader: rec.Leader, Raid: rec.Raid}
		s.parties[p.Target] = party
		s.partyOf[p.Target] = p.Target
		// Nobody is online right after a load: every member gets the reconnect grace from now, and the party sweep drops whoever does not come back in time.
		now := s.clock()
		if _, online := s.online[p.Target]; !online {
			s.offlineAt[p.Target] = now
		}
		for _, m := range rec.Members {
			mk := progression.CanonicalName(m.Name)
			if _, taken := s.partyOf[mk]; mk == "" || taken || len(party.Members) >= partyCap(party.Raid)-1 {
				continue
			}
			party.Members = append(party.Members, m)
			s.partyOf[mk] = p.Target
			if _, online := s.online[mk]; !online {
				s.offlineAt[mk] = now
			}
		}
	case progression.SocialPendingBlocks:
		var names []string
		if json.Unmarshal(p.Payload, &names) != nil || p.Target == "" {
			return
		}
		set := s.blocks[p.Target]
		if set == nil {
			set = make(map[string]string, len(names))
			s.blocks[p.Target] = set
		}
		for _, n := range names {
			if k := progression.CanonicalName(n); k != "" && len(set) < maxBlocked {
				set[k] = n
			}
		}
	case progression.SocialPendingHubState:
		if p.Target != hubStateVendor {
			return
		}
		var v vendorState
		if json.Unmarshal(p.Payload, &v) == nil && v.Day != "" && (s.vendorDay == "" || s.vendorDay == v.Day) {
			s.vendorDay = v.Day
			for idx, n := range v.Sold {
				s.vendorSold[idx] = max(s.vendorSold[idx], n)
			}
		}
	}
}

// giftState turns a persisted gift day pair into the hub's gift value: "" (none), day (sent, unclaimed) or "claimed:"+day.
func giftState(day, claimedDay string) string {
	switch {
	case day == "":
		return ""
	case claimedDay == day:
		return "claimed:" + day
	default:
		return day
	}
}

// giftDays is the inverse of giftState.
func giftDays(v string) (day, claimedDay string) {
	if d, ok := strings.CutPrefix(v, "claimed:"); ok {
		return d, d
	}
	return v, ""
}

// auctionLetterRef builds the idempotency ref of Auction House letter id, stored with the persisted letter so every redelivery carries the same ref. Letter ids restart from the highest stored row after a restart (and from zero once the queue was empty), so the ref adds the time the letter was queued: a new letter can never reuse the ref of one delivered before the restart.
func auctionLetterRef(id uint64, queued time.Time) string {
	return "ah:" + strconv.FormatUint(id, 10) + ":" + strconv.FormatInt(queued.UnixNano(), 36)
}

// legacyAuctionLetterRef is the ref derived for a letter row persisted by a build that stored no ref; it is stable across loads of that row.
func legacyAuctionLetterRef(id uint64) string { return "ah:" + strconv.FormatUint(id, 10) }

// savePendingLocked persists (or, with a nil payload, deletes) the pending row kind/target.
func (s *SocialHub) savePendingLocked(kind, target string, payload any, createdAt int64) {
	if payload == nil {
		s.persist("delete pending "+kind, func(st progression.SocialStore) error { return st.DeleteSocialPending(kind, target) })
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	row := progression.SocialPending{Kind: kind, Target: target, Payload: raw, CreatedAt: createdAt}
	s.persist("save pending "+kind, func(st progression.SocialStore) error { return st.SaveSocialPending(row) })
}

// saveGuildInvitesLocked persists target's pending guild invites.
func (s *SocialHub) saveGuildInvitesLocked(target string) {
	if inv := s.invites[target]; len(inv) > 0 {
		s.savePendingLocked(progression.SocialPendingGuildInvites, target, slices.Clone(inv), s.clock().Unix())
		return
	}
	delete(s.invites, target)
	s.savePendingLocked(progression.SocialPendingGuildInvites, target, nil, 0)
}

// clearGuildInvitesLocked drops every pending guild invite of target (and its persisted row, if it had any).
func (s *SocialHub) clearGuildInvitesLocked(target string) {
	if _, ok := s.invites[target]; !ok {
		return
	}
	delete(s.invites, target)
	s.savePendingLocked(progression.SocialPendingGuildInvites, target, nil, 0)
}

// saveVendorLocked persists today's NPC vendor sales.
func (s *SocialHub) saveVendorLocked() {
	s.savePendingLocked(progression.SocialPendingHubState, hubStateVendor, vendorState{Day: s.vendorDay, Sold: maps.Clone(s.vendorSold)}, s.clock().Unix())
}

// saveLinkLocked persists friend link k (keyed by canonical from/to) with the daily gifts in both directions.
func (s *SocialHub) saveLinkLocked(k [2]string) {
	l, ok := s.links[k]
	if !ok {
		return
	}
	l.GiftDay, l.GiftClaimedDay = giftDays(s.gifts[k])
	l.ReturnGiftDay, l.ReturnGiftClaimedDay = giftDays(s.gifts[linkKey(k[1], k[0])])
	s.links[k] = l
	s.persist("save friend link", func(st progression.SocialStore) error { return st.SaveFriendLink(l) })
}

func (s *SocialHub) bumpLocked(keys ...string) {
	for _, k := range keys {
		if k != "" {
			s.versions[k]++
		}
	}
}

// Version returns the change counter of character name; a World resyncs the character's social state when it changes. A leaderboard refresh changes every character's view, so the refresh serial is part of the counter (both parts only grow, so the sum changes whenever either does).
func (s *SocialHub) Version(name string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.versions[progression.CanonicalName(name)] + s.refreshSerial
}

// ---- presence ----

// SetOnline registers character p as online in world w (or refreshes its presence details).
func (s *SocialHub) SetOnline(w *World, peer netplay.PeerID, pres Presence, scores progression.LeaderboardScores) {
	key := progression.CanonicalName(pres.Name)
	if key == "" {
		return
	}
	pres.Online = true
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, was := s.online[key]
	s.online[key] = &presenceEntry{Presence: pres, world: w, peer: peer, scores: scores}
	s.known[key] = knownCharacter{Name: pres.Name, Class: pres.Class, Level: pres.Level, Scores: scores}
	// A character created since its name was cached as unknown (or forgotten) exists now.
	delete(s.missing, key)
	delete(s.forgotten, key)
	if _, away := s.offlineAt[key]; away {
		// Back within the reconnect grace: the party kept the slot.
		delete(s.offlineAt, key)
		if lk, in := s.partyOf[key]; in {
			s.bumpPartyLocked(lk)
		}
	}
	if !was || prev.world != w || prev.Zone != pres.Zone || prev.Level != pres.Level || prev.Class != pres.Class {
		s.bumpFriendsAndGuildLocked(key)
	}
}

// SetOffline removes character name's presence, but only if world w still owns it (a room switch registers the new room first).
func (s *SocialHub) SetOffline(w *World, name string) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.online[key]; ok && e.world == w {
		delete(s.online, key)
		s.removeFromQueuesLocked(key)
		s.bumpFriendsAndGuildLocked(key)
		if lk, in := s.partyOf[key]; in {
			// The party keeps the member's slot for partyReconnectGrace (stepPartiesLocked drops it afterwards).
			s.offlineAt[key] = s.clock()
			s.bumpPartyLocked(lk)
		}
		// Chat lines that arrived after the World's last drain wait for the next login, across a restart too.
		if q := s.inbox[key]; len(q) > 0 {
			s.inboxStored[key] = true
			s.savePendingLocked(progression.SocialPendingInbox, key, slices.Clone(q), s.clock().Unix())
		}
	}
}

func (s *SocialHub) bumpFriendsAndGuildLocked(key string) {
	for k, l := range s.links {
		if !l.Accepted {
			continue
		}
		if k[0] == key {
			s.versions[k[1]]++
		} else if k[1] == key {
			s.versions[k[0]]++
		}
	}
	if gk := s.memberOf[key]; gk != "" {
		if g := s.guilds[gk]; g != nil {
			for _, m := range g.Members {
				s.versions[progression.CanonicalName(m.Name)]++
			}
		}
	}
}

// PresenceOf returns where character name is. Offline characters report their last known class and level.
func (s *SocialHub) PresenceOf(name string) Presence {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presenceLocked(key, name)
}

func (s *SocialHub) presenceLocked(key, name string) Presence {
	if e, ok := s.online[key]; ok {
		return e.Presence
	}
	if k, ok := s.known[key]; ok {
		return Presence{Name: k.Name, Class: k.Class, Level: k.Level, Zone: "离线"}
	}
	return Presence{Name: name, Zone: "离线"}
}

// onlineEntry returns the presence entry of an online character.
func (s *SocialHub) onlineEntry(name string) (presenceEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.online[progression.CanonicalName(name)]
	if !ok {
		return presenceEntry{}, false
	}
	return *e, true
}

const (
	// missingNameTTL is how long a name the store did not know is answered from the negative cache.
	missingNameTTL = 60 * time.Second
	// lookupWindow and lookupBurst throttle the store reads one character's lookups may cause.
	lookupWindow = 10 * time.Second
	lookupBurst  = 5
)

// errLookupThrottled refuses a lookup that would read the store more often than lookupBurst per lookupWindow for one requester.
var errLookupThrottled = errors.New("查询过于频繁，请稍后再试")

// characterExists reports whether name is a real character (online, seen this session, or saved) and returns its display name. Lookups run on World goroutines, so store reads are bounded: a name the store did not know is remembered for missingNameTTL, and requester (a canonical or display character name) may cause at most lookupBurst store reads per lookupWindow (errLookupThrottled beyond that). It returns errNoSuchCharacter for unknown names.
func (s *SocialHub) characterExists(requester, name string) (string, error) {
	key := progression.CanonicalName(name)
	if key == "" {
		return "", errNoSuchCharacter
	}
	now := s.clock()
	rk := progression.CanonicalName(requester)
	s.mu.Lock()
	if e, ok := s.online[key]; ok {
		s.mu.Unlock()
		return e.Name, nil
	}
	if k, ok := s.known[key]; ok {
		s.mu.Unlock()
		return k.Name, nil
	}
	if until, ok := s.missing[key]; ok {
		if now.Before(until) {
			s.mu.Unlock()
			return "", errNoSuchCharacter
		}
		delete(s.missing, key)
	}
	store := s.profiles
	if store == nil {
		s.mu.Unlock()
		return "", errNoSuchCharacter
	}
	recent := slices.DeleteFunc(s.lookups[rk], func(t time.Time) bool { return now.Sub(t) >= lookupWindow })
	if len(recent) >= lookupBurst {
		s.lookups[rk] = recent
		s.mu.Unlock()
		return "", errLookupThrottled
	}
	s.lookups[rk] = append(recent, now)
	s.mu.Unlock()
	load := store.Load
	if q, isQueue := store.(*progression.SaveQueue); isQueue {
		// SaveQueue.Load would first write the character's queued snapshot (or wait for its write in flight or a Hold) on this World goroutine; an existence check only needs to read.
		load = q.Lookup
	}
	snap, ok, err := load(strings.TrimSpace(name))
	if err != nil {
		return "", errNoSuchCharacter
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ok {
		s.pruneMissingLocked(now)
		s.missing[key] = now.Add(missingNameTTL)
		return "", errNoSuchCharacter
	}
	s.known[key] = knownCharacter{Name: snap.Name, Class: snap.Class, Level: uint16(max(1, snap.Level)), Scores: progression.ScoresFromSnapshot(snap)}
	return snap.Name, nil
}

// pruneMissingLocked drops expired negative-cache entries once the cache grows, so probing many names cannot grow it without bound.
func (s *SocialHub) pruneMissingLocked(now time.Time) {
	if len(s.missing) < 1024 {
		return
	}
	for k, until := range s.missing {
		if !now.Before(until) {
			delete(s.missing, k)
		}
	}
}

// ---- direct chat ----

func (s *SocialHub) pushChatLocked(key string, msg protocol.ChatMessage) {
	q := s.inbox[key]
	if len(q) >= maxInboxChats {
		q = q[1:]
	}
	s.inbox[key] = append(q, msg)
}

// TakeChats returns and clears the direct chat lines waiting for character name.
func (s *SocialHub) TakeChats(name string) []protocol.ChatMessage {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.inbox[key]
	delete(s.inbox, key)
	if s.inboxStored[key] {
		delete(s.inboxStored, key)
		s.savePendingLocked(progression.SocialPendingInbox, key, nil, 0)
	}
	return out
}

// Whisper delivers a private message from one online character to another, anywhere on the server.
func (s *SocialHub) Whisper(from, to, text string) (string, error) {
	fk, tk := progression.CanonicalName(from), progression.CanonicalName(to)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.online[tk]
	if !ok {
		return "", errNotOnline
	}
	if s.blockedEitherLocked(fk, tk) {
		return "", errBlocked
	}
	s.pushChatLocked(tk, protocol.ChatMessage{Sender: from, Text: progression.MaskChat(text), Channel: protocol.ChatChannelWhisper, Target: e.Name})
	s.replyTo[tk] = from
	s.bumpLocked(tk)
	return e.Name, nil
}

// CheckWhisper validates a whisper from one character to another before it is routed: the target must be online and neither may have blocked the other. On success it records from as the target's /r reply target and returns the target's display name.
func (s *SocialHub) CheckWhisper(from, to string) (string, error) {
	fk, tk := progression.CanonicalName(from), progression.CanonicalName(to)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.online[tk]
	if !ok {
		return "", errNotOnline
	}
	if s.blockedEitherLocked(fk, tk) {
		return "", errBlocked
	}
	s.replyTo[tk] = from
	s.bumpLocked(tk)
	return e.Name, nil
}

// ReplyTarget returns who name's /r answers (the last player that whispered it), or "".
func (s *SocialHub) ReplyTarget(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replyTo[progression.CanonicalName(name)]
}

// GuildChat sends text to every online member of from's guild, from included. It returns the number of members reached.
func (s *SocialHub) GuildChat(from, text string) (int, error) {
	fk := progression.CanonicalName(from)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[fk]]
	if g == nil {
		return 0, errNotInGuild
	}
	text = progression.MaskChat(text)
	n := 0
	for _, m := range g.Members {
		mk := progression.CanonicalName(m.Name)
		if _, ok := s.online[mk]; ok {
			// ChatTagGuild labels the line as guild chat; older clients show it as a say line from the sender.
			s.pushChatLocked(mk, protocol.ChatMessage{Sender: from, Text: text, Target: ChatTagGuild})
			n++
		}
	}
	return n, nil
}

// ---- guilds ----

// GuildOf returns a copy of the guild character name belongs to and its rank there.
func (s *SocialHub) GuildOf(name string) (progression.GuildRecord, uint8, bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[key]]
	if g == nil {
		return progression.GuildRecord{}, 0, false
	}
	idx := g.Member(key)
	if idx < 0 {
		return progression.GuildRecord{}, 0, false
	}
	return g.Clone(), g.Members[idx].Rank, true
}

func (s *SocialHub) saveGuildLocked(g *progression.GuildRecord) {
	c := g.Clone()
	s.persist("save guild "+c.Name, func(st progression.SocialStore) error { return st.SaveGuild(c) })
	for _, m := range g.Members {
		s.versions[progression.CanonicalName(m.Name)]++
	}
}

// RegisterGuild registers a new guild founded by founder (charge runs under the hub lock and must only touch the founder's own profile). Guild names are unique server-wide.
func (s *SocialHub) RegisterGuild(founder, name, tag string, charge func() error) (progression.GuildRecord, error) {
	name, err := progression.ValidateGuildName(name)
	if err != nil {
		return progression.GuildRecord{}, err
	}
	if tag, err = progression.ValidateGuildTag(tag, name); err != nil {
		return progression.GuildRecord{}, err
	}
	if _, _, err := progression.SanitizeGuildName(name, tag); err != nil {
		return progression.GuildRecord{}, err
	}
	fk := progression.CanonicalName(founder)
	gk := progression.CanonicalName(name)
	nameKey := progression.NameKey(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.memberOf[fk] != "" {
		return progression.GuildRecord{}, fmt.Errorf("已在公会中，请先退出当前公会")
	}
	if _, taken := s.guilds[gk]; taken {
		return progression.GuildRecord{}, fmt.Errorf("公会名「%s」已被使用", name)
	}
	for _, g := range s.guilds {
		// Names that differ only by case or look-alike characters are the same guild name.
		if progression.NameKey(g.Name) == nameKey {
			return progression.GuildRecord{}, fmt.Errorf("公会名「%s」与已有公会「%s」过于相似", name, g.Name)
		}
	}
	if charge != nil {
		if err := charge(); err != nil {
			return progression.GuildRecord{}, err
		}
	}
	now := s.clock().Unix()
	g := &progression.GuildRecord{
		Name: name, Tag: tag, Level: 1, Open: true, CreatedAt: now,
		Members: []progression.GuildMember{{Name: founder, Rank: progression.GuildRankLeader, JoinedAt: now}},
	}
	s.guilds[gk] = g
	s.memberOf[fk] = gk
	s.clearGuildInvitesLocked(fk)
	s.saveGuildLocked(g)
	return g.Clone(), nil
}

// adoptLegacyGuild registers a guild saved privately by an older build (led by its only member) unless the name is taken.
func (s *SocialHub) adoptLegacyGuild(g progression.GuildRecord) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(g.Members) != 1 {
		return false
	}
	fk := progression.CanonicalName(g.Members[0].Name)
	if _, taken := s.guilds[g.Key()]; taken || s.memberOf[fk] != "" {
		return false
	}
	g.Open = true
	rec := g.Clone()
	s.guilds[g.Key()] = &rec
	s.memberOf[fk] = g.Key()
	s.saveGuildLocked(&rec)
	return true
}

func (s *SocialHub) joinGuildLocked(key, display string, g *progression.GuildRecord) error {
	if s.memberOf[key] != "" {
		return fmt.Errorf("已在公会中，请先退出当前公会")
	}
	if len(g.Members) >= progression.GuildMaxMembers {
		return fmt.Errorf("公会「%s」成员已满（%d 人）", g.Name, progression.GuildMaxMembers)
	}
	g.Members = append(g.Members, progression.GuildMember{Name: display, Rank: progression.GuildRankInitiate, JoinedAt: s.clock().Unix()})
	s.memberOf[key] = g.Key()
	s.clearGuildInvitesLocked(key)
	s.saveGuildLocked(g)
	return nil
}

// GuildDirectory lists up to protocol.MaxGuildDirectory guilds (highest level first) for the join browser.
func (s *SocialHub) GuildDirectory() []progression.GuildRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.guildDirectoryLocked()
}

func (s *SocialHub) guildDirectoryLocked() []progression.GuildRecord {
	out := make([]progression.GuildRecord, 0, len(s.guilds))
	for _, g := range s.guilds {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level > out[j].Level
		}
		if len(out[i].Members) != len(out[j].Members) {
			return len(out[i].Members) > len(out[j].Members)
		}
		return out[i].Key() < out[j].Key()
	})
	if len(out) > protocol.MaxGuildDirectory {
		out = out[:protocol.MaxGuildDirectory]
	}
	for i := range out {
		out[i] = out[i].Clone()
	}
	return out
}

// JoinGuildByName joins character name to the open guild guildName (or one that invited it).
func (s *SocialHub) JoinGuildByName(name, guildName string) (progression.GuildRecord, error) {
	key := progression.CanonicalName(name)
	gk := progression.CanonicalName(guildName)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[gk]
	if g == nil {
		return progression.GuildRecord{}, errGuildNotFound
	}
	if !g.Open && !slices.Contains(s.invites[key], gk) {
		return progression.GuildRecord{}, fmt.Errorf("公会「%s」仅限邀请加入", g.Name)
	}
	if err := s.joinGuildLocked(key, name, g); err != nil {
		return progression.GuildRecord{}, err
	}
	return g.Clone(), nil
}

// InviteToGuild invites target to inviter's guild (Officer or Leader only).
func (s *SocialHub) InviteToGuild(inviter, target string) (string, error) {
	display, err := s.characterExists(inviter, target)
	if err != nil {
		return "", err
	}
	ik, tk := progression.CanonicalName(inviter), progression.CanonicalName(display)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[ik]]
	if g == nil {
		return "", errNotInGuild
	}
	if !g.Can(ik, progression.GuildPermInvite) {
		return "", errGuildRank
	}
	if s.blockedEitherLocked(ik, tk) {
		return "", errBlocked
	}
	if s.memberOf[tk] != "" {
		return "", fmt.Errorf("%s 已在公会中", display)
	}
	inv := slices.DeleteFunc(s.invites[tk], func(k string) bool { return k == g.Key() })
	inv = append(inv, g.Key())
	if len(inv) > maxGuildInvites {
		inv = inv[len(inv)-maxGuildInvites:]
	}
	s.invites[tk] = inv
	s.saveGuildInvitesLocked(tk)
	s.bumpLocked(tk)
	if _, online := s.online[tk]; online {
		s.pushChatLocked(tk, protocol.ChatMessage{Sender: "公会", Text: fmt.Sprintf("%s 邀请你加入公会「%s」，打开公会面板接受邀请", inviter, g.Name), System: true})
	}
	return display, nil
}

// GuildInvites returns the names of the guilds that invited character name.
func (s *SocialHub) GuildInvites(name string) []string {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, gk := range s.invites[key] {
		if g := s.guilds[gk]; g != nil {
			out = append(out, g.Name)
		}
	}
	return out
}

// RespondGuildInvite accepts or declines pending guild invite idx of character name.
func (s *SocialHub) RespondGuildInvite(name string, idx int, accept bool) (progression.GuildRecord, error) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	inv := s.invites[key]
	if idx < 0 || idx >= len(inv) {
		return progression.GuildRecord{}, fmt.Errorf("无效的公会邀请")
	}
	gk := inv[idx]
	s.invites[key] = slices.Delete(slices.Clone(inv), idx, idx+1)
	s.saveGuildInvitesLocked(key)
	s.bumpLocked(key)
	g := s.guilds[gk]
	if g == nil {
		return progression.GuildRecord{}, errGuildNotFound
	}
	if !accept {
		return g.Clone(), nil
	}
	if err := s.joinGuildLocked(key, name, g); err != nil {
		return progression.GuildRecord{}, err
	}
	return g.Clone(), nil
}

// errLeaderMustTransfer refuses a leader's leave: the leader first hands leadership over (TransferGuildLeader) or disbands the guild (DisbandGuild).
var errLeaderMustTransfer = errors.New("会长不能直接退出公会，请先转让会长职位或解散公会")

// LeaveGuild removes character name from its guild. The leader cannot leave: it must transfer leadership or disband the guild first.
func (s *SocialHub) LeaveGuild(name string) (string, error) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[key]]
	if g == nil {
		return "", errNotInGuild
	}
	if rank, _ := g.MemberRank(key); rank == progression.GuildRankLeader {
		if len(g.Members) > 1 {
			return "", errLeaderMustTransfer
		}
		// The last member leaving disbands the guild, so the bank must be empty first, as for /guild disband.
		if g.BankGold > 0 || len(g.Bank) > 0 {
			return "", fmt.Errorf("请先取出公会银行中的金币和物品再解散公会")
		}
	}
	s.removeMemberLocked(g, key)
	return g.Name, nil
}

// guildOfLocked returns actor's guild and rank.
func (s *SocialHub) guildOfLocked(actorKey string) (*progression.GuildRecord, uint8, error) {
	g := s.guilds[s.memberOf[actorKey]]
	if g == nil {
		return nil, 0, errNotInGuild
	}
	rank, ok := g.MemberRank(actorKey)
	if !ok {
		return nil, 0, errNotInGuild
	}
	return g, rank, nil
}

// notifyGuildLocked sends a system line to every online member of g.
func (s *SocialHub) notifyGuildLocked(g *progression.GuildRecord, text string) {
	for _, m := range g.Members {
		mk := progression.CanonicalName(m.Name)
		if _, ok := s.online[mk]; ok {
			s.pushChatLocked(mk, protocol.ChatMessage{Sender: "公会", Text: text, System: true})
		}
	}
}

// TransferGuildLeader hands actor's guild leadership to the member named target; actor becomes an officer. Only the leader may.
func (s *SocialHub) TransferGuildLeader(actor, target string) (string, error) {
	ak, tk := progression.CanonicalName(actor), progression.CanonicalName(target)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, rank, err := s.guildOfLocked(ak)
	if err != nil {
		return "", err
	}
	if rank != progression.GuildRankLeader {
		return "", errGuildRank
	}
	ti := g.Member(tk)
	if ti < 0 || tk == ak {
		return "", fmt.Errorf("「%s」不是本公会的其他成员", target)
	}
	g.Members[ti].Rank = progression.GuildRankLeader
	g.Members[g.Member(ak)].Rank = progression.GuildRankOfficer
	s.saveGuildLocked(g)
	s.notifyGuildLocked(g, fmt.Sprintf("%s 将会长职位转让给了 %s", actor, g.Members[ti].Name))
	return g.Members[ti].Name, nil
}

// DisbandGuild dissolves actor's guild (leader only). The guild bank must be emptied first so no gold or item is lost.
func (s *SocialHub) DisbandGuild(actor string) (string, error) {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, rank, err := s.guildOfLocked(ak)
	if err != nil {
		return "", err
	}
	if rank != progression.GuildRankLeader {
		return "", errGuildRank
	}
	if g.BankGold > 0 || len(g.Bank) > 0 {
		return "", fmt.Errorf("请先取出公会银行中的金币和物品再解散公会")
	}
	name := g.Name
	s.notifyGuildLocked(g, fmt.Sprintf("公会「%s」已被会长 %s 解散", name, actor))
	for len(g.Members) > 0 {
		// The leader goes last, so removeMemberLocked never promotes anyone and the final removal deletes the guild.
		last := len(g.Members) - 1
		if g.Members[last].Rank == progression.GuildRankLeader && last > 0 {
			g.Members[0], g.Members[last] = g.Members[last], g.Members[0]
		}
		s.removeMemberLocked(g, progression.CanonicalName(g.Members[len(g.Members)-1].Name))
	}
	return name, nil
}

// SetGuildRankPerm configures what rank may do in actor's guild (leader only): permission flags and the daily bank withdraw limits.
func (s *SocialHub) SetGuildRankPerm(actor string, rank uint8, perm progression.GuildRankPerm) error {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, myRank, err := s.guildOfLocked(ak)
	if err != nil {
		return err
	}
	if myRank != progression.GuildRankLeader {
		return errGuildRank
	}
	if err := g.SetRankPerm(rank, perm); err != nil {
		return err
	}
	s.saveGuildLocked(g)
	return nil
}

// GuildBankDepositGold moves amount gold from actor into its guild bank; charge (run under the hub lock, touching only actor's own profile) takes the gold and fails when actor cannot pay.
func (s *SocialHub) GuildBankDepositGold(actor string, amount uint32, charge func() error) error {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, _, err := s.guildOfLocked(ak)
	if err != nil {
		return err
	}
	if amount == 0 || uint64(g.BankGold)+uint64(amount) > progression.GuildBankMaxGold {
		return progression.ErrGuildBankFull
	}
	if err := charge(); err != nil {
		return err
	}
	if err := g.DepositGold(actor, amount, s.clock()); err != nil {
		return err
	}
	s.saveGuildLocked(g)
	return nil
}

// GuildBankWithdrawGold moves amount gold from actor's guild bank to actor, within its rank's daily limit; credit (under the hub lock, actor's own profile only) pays it out and may refuse (for example at the gold cap) before anything leaves the bank.
func (s *SocialHub) GuildBankWithdrawGold(actor string, amount uint32, credit func() error) error {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, _, err := s.guildOfLocked(ak)
	if err != nil {
		return err
	}
	trial := g.Clone()
	if err := trial.WithdrawGold(actor, amount, s.clock()); err != nil {
		return err
	}
	if err := credit(); err != nil {
		return err
	}
	*g = trial
	s.saveGuildLocked(g)
	return nil
}

// GuildBankDepositItem stores count of itemID that take (under the hub lock, actor's own profile only) removes from actor's bag.
func (s *SocialHub) GuildBankDepositItem(actor string, take func() (string, int, error), giveBack func(string, int)) (string, int, error) {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, _, err := s.guildOfLocked(ak)
	if err != nil {
		return "", 0, err
	}
	itemID, n, err := take()
	if err != nil {
		return "", 0, err
	}
	if err := g.DepositItem(actor, itemID, n, s.clock()); err != nil {
		giveBack(itemID, n)
		return "", 0, err
	}
	s.saveGuildLocked(g)
	return itemID, n, nil
}

// GuildBankWithdrawItem takes count items from guild bank slot for actor within its rank's daily item limit; give (actor's own profile only) puts them in the bag and may refuse (bag full) before anything leaves the bank.
func (s *SocialHub) GuildBankWithdrawItem(actor string, slot, count int, give func(itemID string, n int) error) (string, int, error) {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g, _, err := s.guildOfLocked(ak)
	if err != nil {
		return "", 0, err
	}
	trial := g.Clone()
	itemID, n, err := trial.WithdrawItem(actor, slot, count, s.clock())
	if err != nil {
		return "", 0, err
	}
	if err := give(itemID, n); err != nil {
		return "", 0, err
	}
	*g = trial
	s.saveGuildLocked(g)
	return itemID, n, nil
}

// ForgetCharacter removes every trace of the deleted character name from the shared registries and persists the result: it leaves its guild (a leader hands the guild to the highest-ranked longest-serving member, the last member disbands it), its friendships, friend requests and gifts in both directions are deleted, its pending guild and party invites (received and sent), undelivered chat lines and queued party joins are dropped, it leaves the PvP and LFG queues, and it disappears from the presence cache and the leaderboards. Undelivered Auction House letters to it are left to the letter pump, which reports and drops letters for characters that no longer exist.
func (s *SocialHub) ForgetCharacter(name string) {
	key := progression.CanonicalName(name)
	if key == "" {
		return
	}
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.guilds[s.memberOf[key]]; g != nil {
		s.removeMemberLocked(g, key)
	}
	delete(s.memberOf, key)
	s.clearGuildInvitesLocked(key)
	s.removeFromPartyLocked(key, "队长角色已删除，队伍已解散")
	var peers []string
	for _, k := range slices.SortedFunc(maps.Keys(s.links), compareLinkKeys) {
		switch key {
		case k[0]:
			peers = append(peers, k[1])
		case k[1]:
			peers = append(peers, k[0])
		}
	}
	for _, other := range peers {
		s.dropLinksLocked(key, other)
		s.bumpLocked(other)
	}
	for k := range s.gifts {
		if k[0] == key || k[1] == key {
			delete(s.gifts, k)
		}
	}
	s.dropPartyInviteLocked(key)
	for _, target := range slices.Sorted(maps.Keys(s.partyInvites)) {
		if s.partyInvites[target] == key {
			s.dropPartyInviteLocked(target)
			s.bumpLocked(target)
		}
	}
	delete(s.partyJoins, key)
	for inviter, joins := range s.partyJoins {
		s.partyJoins[inviter] = slices.DeleteFunc(joins, func(j partyJoin) bool { return progression.CanonicalName(j.name) == key })
	}
	delete(s.inbox, key)
	if s.inboxStored[key] {
		delete(s.inboxStored, key)
		s.savePendingLocked(progression.SocialPendingInbox, key, nil, 0)
	}
	s.removeFromQueuesLocked(key)
	delete(s.transfers, key)
	delete(s.known, key)
	delete(s.ranks, key)
	delete(s.replyTo, key)
	delete(s.offlineAt, key)
	if _, ok := s.blocks[key]; ok {
		delete(s.blocks, key)
		s.savePendingLocked(progression.SocialPendingBlocks, key, nil, 0)
	}
	for _, blocker := range slices.Sorted(maps.Keys(s.blocks)) {
		if _, ok := s.blocks[blocker][key]; ok {
			delete(s.blocks[blocker], key)
			s.saveBlocksLocked(blocker)
		}
	}
	for b := range s.boards {
		s.boards[b] = slices.DeleteFunc(slices.Clone(s.boards[b]), func(r LeaderRow) bool { return progression.CanonicalName(r.Name) == key })
	}
	s.forgotten[key] = now
	s.missing[key] = now.Add(missingNameTTL)
	s.refreshSerial++
	s.bumpLocked(key)
}

func compareLinkKeys(a, b [2]string) int {
	if c := strings.Compare(a[0], b[0]); c != 0 {
		return c
	}
	return strings.Compare(a[1], b[1])
}

func (s *SocialHub) removeMemberLocked(g *progression.GuildRecord, key string) {
	idx := g.Member(key)
	if idx < 0 {
		return
	}
	wasLeader := g.Members[idx].Rank == progression.GuildRankLeader
	g.Members = slices.Delete(g.Members, idx, idx+1)
	delete(s.memberOf, key)
	s.bumpLocked(key)
	if len(g.Members) == 0 {
		delete(s.guilds, g.Key())
		name := g.Name
		s.persist("delete guild "+name, func(st progression.SocialStore) error { return st.DeleteGuild(name) })
		for _, k := range slices.Sorted(maps.Keys(s.invites)) {
			inv := s.invites[k]
			if !slices.Contains(inv, g.Key()) {
				continue
			}
			s.invites[k] = slices.DeleteFunc(inv, func(gk string) bool { return gk == g.Key() })
			s.saveGuildInvitesLocked(k)
		}
		return
	}
	if wasLeader {
		best := 0
		for i, m := range g.Members {
			if m.Rank > g.Members[best].Rank {
				best = i
			}
		}
		g.Members[best].Rank = progression.GuildRankLeader
	}
	s.saveGuildLocked(g)
}

// KickGuildMember removes member idx (roster order) from actor's guild. Officers may remove lower ranks; nobody can remove the leader.
func (s *SocialHub) KickGuildMember(actor string, idx int) (string, error) {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[ak]]
	if g == nil {
		return "", errNotInGuild
	}
	if idx < 0 || idx >= len(g.Members) {
		return "", fmt.Errorf("无效的成员编号")
	}
	me := g.Members[g.Member(ak)]
	target := g.Members[idx]
	if !g.RankPerm(me.Rank).Has(progression.GuildPermKick) || target.Rank >= me.Rank {
		return "", errGuildRank
	}
	tk := progression.CanonicalName(target.Name)
	s.removeMemberLocked(g, tk)
	if _, online := s.online[tk]; online {
		s.pushChatLocked(tk, protocol.ChatMessage{Sender: "公会", Text: fmt.Sprintf("你已被 %s 移出公会「%s」", actor, g.Name), System: true})
	}
	return target.Name, nil
}

// SetGuildMemberRank raises (up true) or lowers member idx's rank by one. Only ranks below the actor's can be changed, and promoting to Leader hands leadership over (Leader only).
func (s *SocialHub) SetGuildMemberRank(actor string, idx int, up bool) (string, uint8, error) {
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[ak]]
	if g == nil {
		return "", 0, errNotInGuild
	}
	if idx < 0 || idx >= len(g.Members) {
		return "", 0, fmt.Errorf("无效的成员编号")
	}
	meIdx := g.Member(ak)
	me := g.Members[meIdx]
	t := &g.Members[idx]
	if !g.RankPerm(me.Rank).Has(progression.GuildPermPromote) || t.Rank >= me.Rank || idx == meIdx {
		return "", 0, errGuildRank
	}
	if up && me.Rank != progression.GuildRankLeader && t.Rank+1 >= me.Rank {
		// Only the leader can raise someone to the actor's own rank.
		return "", 0, errGuildRank
	}
	switch {
	case up && t.Rank+1 == progression.GuildRankLeader:
		if me.Rank != progression.GuildRankLeader {
			return "", 0, errGuildRank
		}
		t.Rank = progression.GuildRankLeader
		g.Members[meIdx].Rank = progression.GuildRankOfficer
	case up:
		t.Rank++
	case t.Rank == progression.GuildRankInitiate:
		return "", 0, fmt.Errorf("%s 已是最低职位", t.Name)
	default:
		t.Rank--
	}
	s.saveGuildLocked(g)
	return t.Name, t.Rank, nil
}

// SetGuildNotice updates actor's guild notice (Officer or Leader).
func (s *SocialHub) SetGuildNotice(actor, notice string) error {
	notice = strings.TrimSpace(notice)
	if notice == "" {
		return fmt.Errorf("公告不能为空")
	}
	if r := []rune(notice); len(r) > 60 {
		notice = string(r[:60])
	}
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[ak]]
	if g == nil {
		return errNotInGuild
	}
	if !g.Can(ak, progression.GuildPermEditMOTD) {
		return errGuildRank
	}
	g.Notice = progression.MaskChat(notice)
	s.saveGuildLocked(g)
	return nil
}

// UpgradeGuildPerk spends guild funds to raise perk idx of actor's guild (Officer or Leader).
func (s *SocialHub) UpgradeGuildPerk(actor string, idx int) (string, uint8, error) {
	if idx < 0 || idx >= len(progression.GuildPerks) {
		return "", 0, fmt.Errorf("无效的公会科技")
	}
	ak := progression.CanonicalName(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[ak]]
	if g == nil {
		return "", 0, errNotInGuild
	}
	if g.Members[g.Member(ak)].Rank < progression.GuildRankOfficer {
		return "", 0, errGuildRank
	}
	cur := g.Perks[idx]
	if cur >= progression.GuildMaxPerkLevel {
		return "", 0, fmt.Errorf("该科技已满级")
	}
	if uint8(min(uint16(255), g.Level)) <= cur {
		return "", 0, fmt.Errorf("需要公会等级 %d", cur+1)
	}
	cost := progression.GuildPerkUpgradeCost(cur)
	if g.Funds < cost {
		return "", 0, fmt.Errorf("公会资金不足（需要 %d，当前 %d）", cost, g.Funds)
	}
	g.Funds -= cost
	g.Perks[idx]++
	s.saveGuildLocked(g)
	return progression.GuildPerks[idx].Name, g.Perks[idx], nil
}

// ContributeGuild adds guild XP and funds that character name earned for its guild. It reports whether the guild levelled up.
func (s *SocialHub) ContributeGuild(name string, xp, funds uint32) bool {
	if xp == 0 && funds == 0 {
		return false
	}
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.guilds[s.memberOf[key]]
	if g == nil {
		return false
	}
	g.Funds += funds
	leveled := g.AddGuildXP(xp)
	s.saveGuildLocked(g)
	return leveled
}

// ---- friends ----

func linkKey(a, b string) [2]string { return [2]string{a, b} }

func (s *SocialHub) friendCountLocked(key string) int {
	n := 0
	for k, l := range s.links {
		if l.Accepted && (k[0] == key || k[1] == key) {
			n++
		}
	}
	return n
}

// RequestFriend sends a friend request from one real character to another. A request to someone who already asked you accepts theirs.
func (s *SocialHub) RequestFriend(from, to, message string) (string, bool, error) {
	display, err := s.characterExists(from, to)
	if err != nil {
		return "", false, err
	}
	fk, tk := progression.CanonicalName(from), progression.CanonicalName(display)
	if fk == tk {
		return "", false, fmt.Errorf("不能添加自己为好友")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blockedEitherLocked(fk, tk) {
		return "", false, errBlocked
	}
	if l, ok := s.links[linkKey(fk, tk)]; ok {
		if l.Accepted {
			return display, false, fmt.Errorf("%s 已是你的好友", display)
		}
		return display, false, fmt.Errorf("已向 %s 发送过好友申请", display)
	}
	if l, ok := s.links[linkKey(tk, fk)]; ok {
		if l.Accepted {
			return display, false, fmt.Errorf("%s 已是你的好友", display)
		}
		return display, true, s.acceptLocked(tk, fk)
	}
	if s.friendCountLocked(fk) >= progression.MaxFriends {
		return "", false, fmt.Errorf("好友数量已达上限（%d）", progression.MaxFriends)
	}
	pending := 0
	for k, l := range s.links {
		if !l.Accepted && k[1] == tk {
			pending++
		}
	}
	if pending >= progression.MaxFriendRequests {
		return "", false, fmt.Errorf("%s 的好友申请列表已满", display)
	}
	if r := []rune(strings.TrimSpace(message)); len(r) > 40 {
		message = string(r[:40])
	}
	l := progression.FriendLink{From: from, To: display, Message: progression.MaskChat(strings.TrimSpace(message)), CreatedAt: s.clock().Unix()}
	s.links[linkKey(fk, tk)] = l
	s.saveLinkLocked(linkKey(fk, tk))
	s.bumpLocked(fk, tk)
	if _, online := s.online[tk]; online {
		s.pushChatLocked(tk, protocol.ChatMessage{Sender: "好友", Text: fmt.Sprintf("%s 向你发送了好友申请，打开好友面板处理", from), System: true})
	}
	return display, false, nil
}

func (s *SocialHub) acceptLocked(fromKey, toKey string) error {
	l, ok := s.links[linkKey(fromKey, toKey)]
	if !ok || l.Accepted {
		return fmt.Errorf("好友申请不存在")
	}
	if s.friendCountLocked(fromKey) >= progression.MaxFriends || s.friendCountLocked(toKey) >= progression.MaxFriends {
		return fmt.Errorf("好友数量已达上限（%d）", progression.MaxFriends)
	}
	l.Accepted = true
	s.links[linkKey(fromKey, toKey)] = l
	s.saveLinkLocked(linkKey(fromKey, toKey))
	s.bumpLocked(fromKey, toKey)
	return nil
}

// RespondFriendRequest accepts or declines the pending request fromName sent to character name.
func (s *SocialHub) RespondFriendRequest(name, fromName string, accept bool) error {
	tk, fk := progression.CanonicalName(name), progression.CanonicalName(fromName)
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[linkKey(fk, tk)]
	if !ok || l.Accepted {
		return fmt.Errorf("好友申请不存在")
	}
	if accept {
		return s.acceptLocked(fk, tk)
	}
	delete(s.links, linkKey(fk, tk))
	from, to := l.From, l.To
	s.persist("delete friend link", func(st progression.SocialStore) error { return st.DeleteFriendLink(from, to) })
	s.bumpLocked(fk, tk)
	return nil
}

// RemoveFriend ends the friendship between a and b.
func (s *SocialHub) RemoveFriend(a, b string) error {
	ak, bk := progression.CanonicalName(a), progression.CanonicalName(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dropLinksLocked(ak, bk) {
		return fmt.Errorf("%s 不是你的好友", b)
	}
	s.bumpLocked(ak, bk)
	return nil
}

// dropLinksLocked deletes the friend links (and gifts) between canonical names a and b in both directions and reports whether any existed.
func (s *SocialHub) dropLinksLocked(a, b string) bool {
	found := false
	for _, k := range [][2]string{linkKey(a, b), linkKey(b, a)} {
		delete(s.gifts, k)
		if l, ok := s.links[k]; ok {
			delete(s.links, k)
			from, to := l.From, l.To
			s.persist("delete friend link", func(st progression.SocialStore) error { return st.DeleteFriendLink(from, to) })
			found = true
		}
	}
	return found
}

// giftLinkLocked returns the key of the friend link between canonical names a and b (either direction).
func (s *SocialHub) giftLinkLocked(a, b string) ([2]string, bool) {
	if _, ok := s.links[linkKey(a, b)]; ok {
		return linkKey(a, b), true
	}
	if _, ok := s.links[linkKey(b, a)]; ok {
		return linkKey(b, a), true
	}
	return [2]string{}, false
}

// FriendState returns character name's accepted friends (display names, oldest first), today's unclaimed gifts sent to it (by canonical sender), and its incoming requests.
func (s *SocialHub) FriendState(name string) ([]string, map[string]bool, []progression.FriendRequestRecord) {
	key := progression.CanonicalName(name)
	today := progression.DailyCycleKey(s.clock())
	s.mu.Lock()
	defer s.mu.Unlock()
	type friend struct {
		name string
		at   int64
	}
	var friends []friend
	var reqs []progression.FriendLink
	pending := make(map[string]bool)
	for k, l := range s.links {
		switch {
		case l.Accepted && k[0] == key:
			friends = append(friends, friend{l.To, l.CreatedAt})
		case l.Accepted && k[1] == key:
			friends = append(friends, friend{l.From, l.CreatedAt})
		case !l.Accepted && k[1] == key:
			reqs = append(reqs, l)
		}
	}
	for k, day := range s.gifts {
		if k[1] == key && day == today {
			pending[k[0]] = true
		}
	}
	sort.Slice(friends, func(i, j int) bool {
		if friends[i].at != friends[j].at {
			return friends[i].at < friends[j].at
		}
		return progression.CanonicalName(friends[i].name) < progression.CanonicalName(friends[j].name)
	})
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].CreatedAt < reqs[j].CreatedAt })
	names := make([]string, len(friends))
	for i, f := range friends {
		names[i] = f.name
	}
	out := make([]progression.FriendRequestRecord, 0, len(reqs))
	for _, l := range reqs {
		pres := s.presenceLocked(l.FromKey(), l.From)
		out = append(out, progression.FriendRequestRecord{Name: l.From, Class: pres.Class, Level: pres.Level, Message: l.Message})
	}
	return names, pending, out
}

func (s *SocialHub) areFriendsLocked(a, b string) bool {
	if l, ok := s.links[linkKey(a, b)]; ok && l.Accepted {
		return true
	}
	l, ok := s.links[linkKey(b, a)]
	return ok && l.Accepted
}

// SendGift records today's friendship gift from one real friend to another.
func (s *SocialHub) SendGift(from, to string) error {
	fk, tk := progression.CanonicalName(from), progression.CanonicalName(to)
	today := progression.DailyCycleKey(s.clock())
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.areFriendsLocked(fk, tk) {
		return fmt.Errorf("%s 不是你的好友", to)
	}
	if g := s.gifts[linkKey(fk, tk)]; g == today || g == "claimed:"+today {
		return fmt.Errorf("今天已向 %s 赠礼", to)
	}
	s.gifts[linkKey(fk, tk)] = today
	if k, ok := s.giftLinkLocked(fk, tk); ok {
		s.saveLinkLocked(k)
	}
	s.bumpLocked(tk)
	return nil
}

// ClaimGift consumes the gift from sent to character name today.
func (s *SocialHub) ClaimGift(name, from string) error {
	tk, fk := progression.CanonicalName(name), progression.CanonicalName(from)
	today := progression.DailyCycleKey(s.clock())
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gifts[linkKey(fk, tk)] != today {
		return fmt.Errorf("没有来自 %s 的待领礼物", from)
	}
	s.gifts[linkKey(fk, tk)] = "claimed:" + today
	if k, ok := s.giftLinkLocked(fk, tk); ok {
		s.saveLinkLocked(k)
	}
	s.bumpLocked(tk)
	return nil
}

// ---- block list ----

// maxBlocked caps one character's block list.
const maxBlocked = 100

// errBlocked refuses an interaction one of the two characters blocked. It does not say who blocked whom.
var errBlocked = errors.New("对方拒绝与你互动（屏蔽中）")

// saveBlocksLocked persists blocker's block list (deleting the row when it is empty).
func (s *SocialHub) saveBlocksLocked(blocker string) {
	set := s.blocks[blocker]
	if len(set) == 0 {
		delete(s.blocks, blocker)
		s.savePendingLocked(progression.SocialPendingBlocks, blocker, nil, 0)
		return
	}
	names := make([]string, 0, len(set))
	for _, k := range slices.Sorted(maps.Keys(set)) {
		names = append(names, set[k])
	}
	s.savePendingLocked(progression.SocialPendingBlocks, blocker, names, s.clock().Unix())
}

// Block adds target to name's server-side block list. A blocked character can no longer whisper name, invite it to a party or guild, send it friend requests, trade, duel or mail with it, and the same holds the other way round. Blocking also drops pending friend requests and party invites between the two.
func (s *SocialHub) Block(name, target string) (string, error) {
	display, err := s.characterExists(name, target)
	if err != nil {
		return "", err
	}
	bk, tk := progression.CanonicalName(name), progression.CanonicalName(display)
	if bk == tk {
		return "", fmt.Errorf("不能屏蔽自己")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.blocks[bk]
	if _, ok := set[tk]; ok {
		return display, fmt.Errorf("%s 已在屏蔽列表中", display)
	}
	if len(set) >= maxBlocked {
		return "", fmt.Errorf("屏蔽列表已满（%d）", maxBlocked)
	}
	if set == nil {
		set = make(map[string]string)
		s.blocks[bk] = set
	}
	set[tk] = display
	s.saveBlocksLocked(bk)
	// Pending friend requests between the two are dropped; an existing friendship stays listed (marked blocked) until either side removes it.
	for _, k := range [][2]string{linkKey(bk, tk), linkKey(tk, bk)} {
		if l, ok := s.links[k]; ok && !l.Accepted {
			delete(s.links, k)
			from, to := l.From, l.To
			s.persist("delete friend link", func(st progression.SocialStore) error { return st.DeleteFriendLink(from, to) })
		}
	}
	if s.partyInvites[bk] == tk {
		s.dropPartyInviteLocked(bk)
	}
	if s.partyInvites[tk] == bk {
		s.dropPartyInviteLocked(tk)
	}
	s.bumpLocked(bk, tk)
	return display, nil
}

// Unblock removes target from name's block list.
func (s *SocialHub) Unblock(name, target string) error {
	bk, tk := progression.CanonicalName(name), progression.CanonicalName(target)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.blocks[bk][tk]; !ok {
		return fmt.Errorf("%s 不在屏蔽列表中", target)
	}
	delete(s.blocks[bk], tk)
	s.saveBlocksLocked(bk)
	s.bumpLocked(bk, tk)
	return nil
}

// IsBlocked reports whether blocker has blocked other.
func (s *SocialHub) IsBlocked(blocker, other string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.blocks[progression.CanonicalName(blocker)][progression.CanonicalName(other)]
	return ok
}

// blockedEitherLocked reports whether canonical a blocked b or b blocked a.
func (s *SocialHub) blockedEitherLocked(a, b string) bool {
	if _, ok := s.blocks[a][b]; ok {
		return true
	}
	_, ok := s.blocks[b][a]
	return ok
}

// Blocked reports whether a and b may not interact because either blocked the other.
func (s *SocialHub) Blocked(a, b string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blockedEitherLocked(progression.CanonicalName(a), progression.CanonicalName(b))
}

// BlockList returns the display names name has blocked, sorted.
func (s *SocialHub) BlockList(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.blocks[progression.CanonicalName(name)]
	out := make([]string, 0, len(set))
	for _, k := range slices.Sorted(maps.Keys(set)) {
		out = append(out, set[k])
	}
	return out
}

// ---- auction house ----

// AuctionEntry is one row of a character's Auction House page.
type AuctionEntry struct {
	progression.AuctionListing
	Vendor    bool
	Stock     int
	HoursLeft uint8
}

func (s *SocialHub) rollVendorDayLocked(now time.Time) {
	if day := progression.DailyCycleKey(now); s.vendorDay != day {
		s.vendorDay = day
		clear(s.vendorSold)
	}
}

// AuctionPage returns page (0-based, wrapping) of the shared Auction House as seen by viewer: player listings newest first, then the NPC vendor stock. Each page holds at most protocol.MaxAuctionListings rows.
func (s *SocialHub) AuctionPage(viewer *progression.Profile, page int) ([]AuctionEntry, int) {
	q := protocol.DefaultAuctionQuery()
	rows, pages, _ := s.AuctionSearch(viewer, q, page, nil)
	return rows, pages
}

// AuctionItemInfo is what an Auction House search knows about an item: its catalog name, equipment slot (empty for items that cannot be equipped), AuctionSlot* category, rarity tier (0..4) and item level (0 for items without one).
type AuctionItemInfo struct {
	Name     string
	Slot     string
	Category string
	Rarity   uint8
	Level    uint8
}

// auctionMatches reports whether a listing of an item described by info (with id itemID) posted by seller passes the filters of q. The name text matches the item name, the item id or the seller name.
func auctionMatches(q protocol.AuctionQuery, itemID, seller string, info AuctionItemInfo) bool {
	if q.Name != "" || len(q.IDs) > 0 {
		needle := strings.ToLower(strings.TrimSpace(q.Name))
		hit := slices.Contains(q.IDs, itemID)
		if !hit && needle != "" {
			hit = strings.Contains(strings.ToLower(info.Name), needle) || strings.Contains(strings.ToLower(itemID), needle) || strings.Contains(strings.ToLower(seller), needle)
		}
		if !hit {
			return false
		}
	}
	switch q.Slot {
	case "":
	case protocol.AuctionSlotGear:
		if info.Slot == "" {
			return false
		}
	case protocol.AuctionSlotConsumable, protocol.AuctionSlotMaterial:
		if info.Category != q.Slot {
			return false
		}
	default:
		if info.Slot != q.Slot {
			return false
		}
	}
	if q.Rarity != protocol.AuctionRarityAny && info.Rarity != q.Rarity {
		return false
	}
	if q.MinLevel > 0 && info.Level < q.MinLevel {
		return false
	}
	if q.MaxLevel > 0 && info.Level > q.MaxLevel {
		return false
	}
	return true
}

// AuctionSearch returns page (0-based, wrapping) of the shared Auction House listings matching q as seen by viewer, the page count and the number of matches. describe resolves item metadata for the filters and the name and level sorts (nil filters on ids alone). The default order lists player listings newest first, then the NPC vendor stock; the other orders sort player and vendor rows together and break ties newest first. Each page holds at most protocol.MaxAuctionListings rows. q.Page is ignored in favour of page.
func (s *SocialHub) AuctionSearch(viewer *progression.Profile, q protocol.AuctionQuery, page int, describe func(itemID string) AuctionItemInfo) ([]AuctionEntry, int, int) {
	q = q.Normalize()
	if describe == nil {
		describe = func(itemID string) AuctionItemInfo { return AuctionItemInfo{Name: itemID, Rarity: 0} }
	}
	info := map[string]AuctionItemInfo{}
	infoOf := func(itemID string) AuctionItemInfo {
		v, ok := info[itemID]
		if !ok {
			v = describe(itemID)
			info[itemID] = v
		}
		return v
	}
	now := s.clock()
	vendor := viewer.VendorAuctionStock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollVendorDayLocked(now)
	rows := make([]AuctionEntry, 0, len(s.auctions)+len(vendor))
	for _, a := range s.auctions {
		if !auctionMatches(q, a.ItemID, a.Seller, infoOf(a.ItemID)) {
			continue
		}
		left := max(0, a.ExpiresAt-now.Unix())
		rows = append(rows, AuctionEntry{AuctionListing: *a, HoursLeft: uint8(min(int64(99), (left+3599)/3600))})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID > rows[j].ID })
	for i, v := range vendor {
		left := vendorDailyStock - s.vendorSold[i]
		if left <= 0 || !auctionMatches(q, v.ItemID, vendorAuctionSeller, infoOf(v.ItemID)) {
			continue
		}
		rows = append(rows, AuctionEntry{
			AuctionListing: progression.AuctionListing{ID: vendorAuctionIDBase + uint32(i), ItemID: v.ItemID, Count: v.Count, Seller: vendorAuctionSeller, Buyout: v.Buyout, ExpiresAt: now.Add(24 * time.Hour).Unix()},
			Vendor:         true,
			Stock:          left,
			HoursLeft:      24,
		})
	}
	if q.Sort != protocol.AuctionSortNewest {
		// Vendor rows (IDs from vendorAuctionIDBase) tie-break after player rows, newest first.
		newer := func(a, b AuctionEntry) int {
			if a.Vendor != b.Vendor {
				if a.Vendor {
					return 1
				}
				return -1
			}
			return cmp.Compare(b.ID, a.ID)
		}
		slices.SortStableFunc(rows, func(a, b AuctionEntry) int {
			var c int
			switch q.Sort {
			case protocol.AuctionSortPriceAsc:
				c = cmp.Compare(a.Buyout, b.Buyout)
			case protocol.AuctionSortPriceDesc:
				c = cmp.Compare(b.Buyout, a.Buyout)
			case protocol.AuctionSortName:
				c = strings.Compare(strings.ToLower(infoOf(a.ItemID).Name), strings.ToLower(infoOf(b.ItemID).Name))
			case protocol.AuctionSortLevelDesc:
				c = cmp.Compare(infoOf(b.ItemID).Level, infoOf(a.ItemID).Level)
			case protocol.AuctionSortTimeLeft:
				c = cmp.Compare(a.ExpiresAt, b.ExpiresAt)
			}
			if c != 0 {
				return c
			}
			return newer(a, b)
		})
	}
	total := len(rows)
	pages := max(1, (total+protocol.MaxAuctionListings-1)/protocol.MaxAuctionListings)
	page = ((page % pages) + pages) % pages
	start := page * protocol.MaxAuctionListings
	end := min(total, start+protocol.MaxAuctionListings)
	if start >= end {
		return nil, pages, total
	}
	return rows[start:end], pages, total
}

func (s *SocialHub) queueLetterLocked(recipient string, m progression.MailRecord) {
	if m.Date == "" {
		m.Date = s.clock().Format("01/02")
	}
	s.nextLetterID++
	m.Ref = auctionLetterRef(s.nextLetterID, s.clock())
	l := auctionLetter{id: s.nextLetterID, recipient: recipient, mail: m}
	s.letters = append(s.letters, l)
	rec := progression.AuctionLetter{ID: l.id, Recipient: recipient, Mail: m}
	s.persist(fmt.Sprintf("save auction letter %d", rec.ID), func(st progression.SocialStore) error { return st.SaveAuctionLetter(rec) })
}

// QueueLetter queues (and persists) an Auction House letter for recipient, delivered by the next letter pump.
func (s *SocialHub) QueueLetter(recipient string, m progression.MailRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queueLetterLocked(recipient, m)
}

// TakeLetters returns up to n queued Auction House letters that are due for delivery, for a World to deliver through the mail courier. Letters waiting out a retry backoff stay queued.
func (s *SocialHub) TakeLetters(n int) []auctionLetter {
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []auctionLetter
	kept := s.letters[:0]
	for _, l := range s.letters {
		if len(out) < n && !l.retryAt.After(now) {
			out = append(out, l)
			continue
		}
		kept = append(kept, l)
	}
	clear(s.letters[len(kept):])
	s.letters = kept
	return out
}

// letterDelivered removes a delivered letter from the persisted queue. flush (when set) writes the recipient's profile, which now holds the letter, and runs on the registry writer before the row is deleted: if the server stops before the profile is durable the row survives and the letter is redelivered, and the letter's Ref makes that redelivery a no-op once the profile did reach the store.
func (s *SocialHub) letterDelivered(l auctionLetter, flush func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := l.id
	s.persist(fmt.Sprintf("delete delivered auction letter %d", id), func(st progression.SocialStore) error {
		if flush != nil {
			if err := flush(); err != nil {
				// Retried off the shared registry queue: one recipient whose profile write keeps failing must not stall every guild, auction and friend write queued behind it. The row stays until the profile is durable.
				go s.retryLetterFlush(id, flush, err)
				return nil
			}
		}
		return st.DeleteAuctionLetter(id)
	})
}

// retryLetterFlush keeps writing the profile that holds delivered letter id, with the registry writer's backoff, and queues the row's deletion once it succeeds. It raises one operator alert after socialWriteAlertAfter failed attempts. If the server stops first the row survives and the letter's Ref makes its redelivery a no-op.
func (s *SocialHub) retryLetterFlush(id uint64, flush func() error, err error) {
	s.mu.Lock()
	base, alert := socialWriteRetryBase, s.alert
	if s.retryBase > 0 {
		base = s.retryBase
	}
	s.mu.Unlock()
	limit := max(base, socialWriteRetryMax)
	for attempts := 1; err != nil; attempts++ {
		if attempts == socialWriteAlertAfter && alert != nil {
			alert(fmt.Sprintf("[拍卖行] 邮件 %d 收件人存档连续写入失败 %d 次：%v，仍在重试", id, attempts, err))
		}
		time.Sleep(min(limit, base<<min(attempts-1, 16)))
		err = flush()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.persist(fmt.Sprintf("delete delivered auction letter %d", id), func(st progression.SocialStore) error {
		return st.DeleteAuctionLetter(id)
	})
}

// requeueLetter puts back a letter whose recipient's mailbox was full, retrying after a growing backoff. It never drops the letter; it reports true once, when the letter reaches settlementAlertAfter failed attempts, so the caller can alert the operators.
func (s *SocialHub) requeueLetter(l auctionLetter) bool {
	l.attempts++
	l.retryAt = s.clock().Add(min(settlementRetryMax, time.Duration(l.attempts)*time.Second))
	s.mu.Lock()
	s.letters = append(s.letters, l)
	s.mu.Unlock()
	return l.attempts == settlementAlertAfter
}

// PostAuction registers a listing for an item the seller already moved into escrow (progression.EscrowBagItemForAuction).
func (s *SocialHub) PostAuction(seller, itemID string, count uint16, buyout, deposit uint32) (uint32, error) {
	sk := progression.CanonicalName(seller)
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	mine := 0
	for _, a := range s.auctions {
		if progression.CanonicalName(a.Seller) == sk {
			mine++
		}
	}
	if mine >= maxAuctionsPerSeller {
		return 0, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailSellerLimit, maxAuctionsPerSeller)
	}
	a := &progression.AuctionListing{
		ID: s.nextAuctionID, ItemID: itemID, Count: count, Seller: seller,
		Bid: max(1, buyout*7/10), Buyout: buyout, Deposit: deposit,
		PostedAt: now.Unix(), ExpiresAt: now.Add(auctionDuration).Unix(),
	}
	s.nextAuctionID++
	s.auctions[a.ID] = a
	c := *a
	s.persist(fmt.Sprintf("save auction %d", c.ID), func(st progression.SocialStore) error { return st.SaveAuction(c) })
	return a.ID, nil
}

// adoptLegacyAuction moves a listing saved privately by an older build into the shared Auction House, keeping its prices; it fails when the seller already holds the maximum number of listings.
func (s *SocialHub) adoptLegacyAuction(seller string, a progression.AuctionRecord) bool {
	_, err := s.PostAuction(seller, a.ItemID, a.Count, max(a.Buyout, 1), 0)
	return err == nil
}

func (s *SocialHub) itemLetter(subject, body, itemID string, count uint16) progression.MailRecord {
	return progression.MailRecord{Sender: "拍卖行", Subject: subject, Body: body, ItemID: itemID, ItemCount: count}
}

func (s *SocialHub) goldLetter(subject, body string, gold uint32) progression.MailRecord {
	return progression.MailRecord{Sender: "拍卖行", Subject: subject, Body: body, Gold: gold}
}

func (s *SocialHub) dropAuctionLocked(id uint32) {
	delete(s.auctions, id)
	s.persist(fmt.Sprintf("delete auction %d", id), func(st progression.SocialStore) error { return st.DeleteAuction(id) })
}

// settleSaleLocked completes a sale of a to buyer at price: the item goes to the buyer and the price minus the auction cut to the seller, both by mail.
func (s *SocialHub) settleSaleLocked(a *progression.AuctionListing, buyer string, price uint32, itemName string) {
	cut := progression.AuctionCut(price)
	s.queueLetterLocked(buyer, s.itemLetter(fmt.Sprintf("拍卖成交：%s ×%d", itemName, a.Count), fmt.Sprintf("你以 %d 金买下 %s 寄售的【%s】×%d，请领取附件。", price, a.Seller, itemName, a.Count), a.ItemID, a.Count))
	s.queueLetterLocked(a.Seller, s.goldLetter(fmt.Sprintf("寄售成交：%s ×%d", itemName, a.Count), fmt.Sprintf("%s 以 %d 金买下了你的【%s】×%d，扣除 %d%% 拍卖行手续费（%d 金）后实得 %d 金。", buyer, price, itemName, a.Count, progression.AuctionFeePct, cut, price-cut), price-cut))
	s.dropAuctionLocked(a.ID)
}

func (s *SocialHub) refundBidLocked(a *progression.AuctionListing, reason string) {
	if a.HighBidder == "" {
		return
	}
	s.queueLetterLocked(a.HighBidder, s.goldLetter(fmt.Sprintf("竞价退还：%d 金", a.Bid), reason, a.Bid))
}

// BuyoutAuction buys listing id outright. charge(cost) runs under the hub lock and must only debit the buyer's own profile; vendor listings draw on the daily NPC stock and their gold leaves the economy.
func (s *SocialHub) BuyoutAuction(buyer string, id uint32, itemName func(string) string, vendorPrice func(int) (progression.AuctionRecord, bool), charge func(cost uint32) error) (uint32, error) {
	bk := progression.CanonicalName(buyer)
	s.mu.Lock()
	defer s.mu.Unlock()
	if id >= vendorAuctionIDBase {
		idx := int(id - vendorAuctionIDBase)
		v, ok := vendorPrice(idx)
		if !ok {
			return 0, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailGone)
		}
		s.rollVendorDayLocked(s.clock())
		if s.vendorSold[idx] >= vendorDailyStock {
			return 0, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailVendorSoldOut)
		}
		if err := charge(v.Buyout); err != nil {
			return 0, err
		}
		s.vendorSold[idx]++
		s.saveVendorLocked()
		s.queueLetterLocked(buyer, s.itemLetter(fmt.Sprintf("NPC 补给成交：%s ×%d", itemName(v.ItemID), v.Count), fmt.Sprintf("你以 %d 金购买了拍卖行商会的补给【%s】×%d，请领取附件。", v.Buyout, itemName(v.ItemID), v.Count), v.ItemID, v.Count))
		return v.Buyout, nil
	}
	a := s.auctions[id]
	if a == nil {
		return 0, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailGone)
	}
	if progression.CanonicalName(a.Seller) == bk {
		return 0, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailOwnListing)
	}
	cost := a.Buyout
	ownBid := progression.CanonicalName(a.HighBidder) == bk
	if ownBid {
		cost = a.Buyout - min(a.Buyout, a.Bid)
	}
	if err := charge(cost); err != nil {
		return 0, err
	}
	if !ownBid {
		s.refundBidLocked(a, fmt.Sprintf("拍品 #%d 已被一口价买下，你的出价已全额退还。", a.ID))
	}
	s.settleSaleLocked(a, buyer, a.Buyout, itemName(a.ItemID))
	return a.Buyout, nil
}

// BidAuction raises the bid on listing id by at least 5% (min 1 gold). The bidder's gold is held by the auction house and the previous high bidder is refunded by mail; a bid that reaches the buyout buys the listing.
func (s *SocialHub) BidAuction(bidder string, id uint32, itemName func(string) string, charge func(cost uint32) error) (uint32, bool, error) {
	bk := progression.CanonicalName(bidder)
	s.mu.Lock()
	defer s.mu.Unlock()
	if id >= vendorAuctionIDBase {
		return 0, false, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailVendorBid)
	}
	a := s.auctions[id]
	if a == nil {
		return 0, false, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailGone)
	}
	if progression.CanonicalName(a.Seller) == bk {
		return 0, false, protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailOwnListing)
	}
	newBid := a.Bid
	if a.HighBidder != "" {
		newBid = a.Bid + max(1, a.Bid/20)
	}
	ownBid := progression.CanonicalName(a.HighBidder) == bk
	if newBid >= a.Buyout {
		cost := a.Buyout
		if ownBid {
			cost = a.Buyout - min(a.Buyout, a.Bid)
		}
		if err := charge(cost); err != nil {
			return 0, false, err
		}
		if !ownBid {
			s.refundBidLocked(a, fmt.Sprintf("拍品 #%d 已被一口价买下，你的出价已全额退还。", a.ID))
		}
		s.settleSaleLocked(a, bidder, a.Buyout, itemName(a.ItemID))
		return a.Buyout, true, nil
	}
	cost := newBid
	if ownBid {
		cost = newBid - a.Bid
	}
	if err := charge(cost); err != nil {
		return 0, false, err
	}
	if !ownBid {
		s.refundBidLocked(a, fmt.Sprintf("你在拍品 #%d 上的出价已被 %s 超过，出价已全额退还。", a.ID, bidder))
	}
	a.Bid = newBid
	a.HighBidder = bidder
	c := *a
	s.persist(fmt.Sprintf("save auction %d", c.ID), func(st progression.SocialStore) error { return st.SaveAuction(c) })
	return newBid, false, nil
}

// CancelAuction withdraws seller's listing id (only while nobody has bid); the item comes back by mail and the deposit is kept.
func (s *SocialHub) CancelAuction(seller string, id uint32, itemName func(string) string) error {
	sk := progression.CanonicalName(seller)
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.auctions[id]
	if a == nil || progression.CanonicalName(a.Seller) != sk {
		return protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailNotSeller)
	}
	if a.HighBidder != "" {
		return protocol.ReasonError(protocol.ReasonDomainAuction, protocol.AuctionFailHasBids)
	}
	s.queueLetterLocked(a.Seller, s.itemLetter(fmt.Sprintf("已下架退回：%s ×%d", itemName(a.ItemID), a.Count), "你取消了该件拍品的寄售，原物品已退回（上架押金不退）。", a.ItemID, a.Count))
	s.dropAuctionLocked(id)
	return nil
}

// ExpireAuctions settles every listing past its expiry: sold to the high bidder at the current bid, or returned to the seller by mail.
func (s *SocialHub) ExpireAuctions(itemName func(string) string) int {
	now := s.clock().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, id := range slices.Sorted(maps.Keys(s.auctions)) {
		a := s.auctions[id]
		if a.ExpiresAt > now {
			continue
		}
		n++
		if a.HighBidder != "" {
			s.settleSaleLocked(a, a.HighBidder, a.Bid, itemName(a.ItemID))
			continue
		}
		s.queueLetterLocked(a.Seller, s.itemLetter(fmt.Sprintf("寄售到期退回：%s ×%d", itemName(a.ItemID), a.Count), "你的寄售已到期且无人出价，原物品已退回（上架押金不退）。", a.ItemID, a.Count))
		s.dropAuctionLocked(id)
	}
	return n
}

// ---- leaderboards ----

// MaybeRefreshLeaderboards recomputes the leaderboards from the stored profiles in the background when the cache is older than leaderboardRefreshInterval.
func (s *SocialHub) MaybeRefreshLeaderboards() {
	now := s.clock()
	s.mu.Lock()
	if s.refreshing || (!s.lastRefresh.IsZero() && now.Sub(s.lastRefresh) < leaderboardRefreshInterval) {
		s.mu.Unlock()
		return
	}
	s.refreshing = true
	s.lastRefresh = now
	store := s.profiles
	s.mu.Unlock()
	go s.refreshLeaderboards(store)
}

// RefreshLeaderboardsNow recomputes the leaderboards synchronously (startup and tests).
func (s *SocialHub) RefreshLeaderboardsNow() {
	s.mu.Lock()
	s.refreshing = true
	s.lastRefresh = s.clock()
	store := s.profiles
	s.mu.Unlock()
	s.refreshLeaderboards(store)
}

func (s *SocialHub) refreshLeaderboards(store progression.Store) {
	started := s.clock()
	var snaps []progression.ProfileSnapshot
	if store != nil {
		snaps, _ = store.List()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshing = false
	for k, at := range s.forgotten {
		if at.Before(started) {
			delete(s.forgotten, k)
		}
	}
	for _, snap := range snaps {
		key := progression.CanonicalName(snap.Name)
		if key == "" {
			continue
		}
		if _, online := s.online[key]; online {
			continue
		}
		if at, ok := s.forgotten[key]; ok && !at.Before(started) {
			// Deleted while this refresh was reading the store.
			continue
		}
		delete(s.missing, key)
		s.known[key] = knownCharacter{Name: snap.Name, Class: snap.Class, Level: uint16(max(1, snap.Level)), Scores: progression.ScoresFromSnapshot(snap)}
	}
	for key, e := range s.online {
		s.known[key] = knownCharacter{Name: e.Name, Class: e.Class, Level: e.Level, Scores: e.scores}
	}
	s.rankBoardsLocked()
	s.refreshSerial++
}

// boardEntry is one candidate row while ranking a board: higher sort ranks first, and equal sort values tie.
type boardEntry struct {
	key   string // canonical character or guild key, the final tie-break
	name  string
	class uint8
	score uint32
	sort  uint64
}

// rankEntries orders entries (best first; ties by key), assigns competition ranks (1, 2, 2, 4) and returns the top leaderboardRows rows plus every entry's rank.
func rankEntries(entries []boardEntry) ([]LeaderRow, map[string]uint16) {
	slices.SortFunc(entries, func(a, b boardEntry) int {
		switch {
		case a.sort > b.sort:
			return -1
		case a.sort < b.sort:
			return 1
		}
		return strings.Compare(a.key, b.key)
	})
	rows := make([]LeaderRow, 0, min(len(entries), leaderboardRows))
	ranks := make(map[string]uint16, len(entries))
	rank := 0
	for i, e := range entries {
		if i == 0 || e.sort != entries[i-1].sort {
			rank = i + 1
		}
		r := uint16(min(rank, 65535))
		ranks[e.key] = r
		if len(rows) < leaderboardRows {
			rows = append(rows, LeaderRow{Rank: r, Name: e.name, Class: e.class, Score: e.score})
		}
	}
	return rows, ranks
}

// rankBoardsLocked recomputes every board from s.known (characters) and s.guilds.
func (s *SocialHub) rankBoardsLocked() {
	clear(s.ranks)
	for b := range progression.AllBoardCount {
		var entries []boardEntry
		switch {
		case b < progression.BoardCount:
			for k, c := range s.known {
				sc := c.Scores.Score(b)
				entries = append(entries, boardEntry{key: k, name: c.Name, class: c.Class, score: sc, sort: uint64(sc)})
			}
		case b == progression.BoardGuildLevel:
			for gk, g := range s.guilds {
				// Guilds of equal level are ordered by the experience toward their next level; equal level and experience tie.
				lv := max(1, g.Level)
				entries = append(entries, boardEntry{key: gk, name: g.Name, class: uint8(min(len(g.Members), 255)), score: uint32(lv), sort: uint64(lv)<<32 | uint64(g.XP)})
			}
		default:
			i := b - progression.BoardMythicTime0
			if i >= len(s.dungeonIDs) {
				break
			}
			id := s.dungeonIDs[i]
			for k, c := range s.known {
				sec, ok := c.Scores.MythicSec(id)
				if !ok {
					continue
				}
				// Faster is better: invert the time so the shared descending order applies.
				entries = append(entries, boardEntry{key: k, name: c.Name, class: c.Class, score: sec, sort: uint64(math.MaxUint32 - sec)})
			}
		}
		rows, ranks := rankEntries(entries)
		s.boards[b] = rows
		s.boardTotals[b] = len(entries)
		if b == progression.BoardGuildLevel {
			s.guildRanks = ranks
			continue
		}
		for k, r := range ranks {
			cur := s.ranks[k]
			cur[b] = r
			s.ranks[k] = cur
		}
	}
}

// SetDungeons records the encounter IDs and display names of the five-player dungeons, which get one fastest Mythic Ascent clear board each and are the role finder's dungeons. Only the first call has an effect.
func (s *SocialHub) SetDungeons(ids, names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.dungeonIDs) > 0 {
		return
	}
	s.dungeonIDs = slices.Clone(ids[:min(len(ids), progression.AllBoardCount-progression.BoardMythicTime0)])
	s.dungeonNames = slices.Clone(names[:min(len(names), len(s.dungeonIDs))])
}

// Leaderboards returns the cached legacy character boards and character name's rank on each (0 = unranked).
func (s *SocialHub) Leaderboards(name string) ([progression.BoardCount][]LeaderRow, [progression.BoardCount]uint16) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	var out [progression.BoardCount][]LeaderRow
	var ranks [progression.BoardCount]uint16
	all := s.ranks[key]
	for b := range out {
		out[b] = slices.Clone(s.boards[b])
		ranks[b] = all[b]
	}
	return out, ranks
}

// BoardPage is one page of a leaderboard with the viewer's own standing.
type BoardPage struct {
	Board    int
	Page     int
	Total    int
	OwnRank  uint16
	OwnScore uint32
	Rows     []LeaderRow
	Age      time.Duration
}

// LeaderboardPage returns page (of protocol.MaxBoardPageRows rows) of board for character name: its own rank and score, or on the guild board its guild's.
func (s *SocialHub) LeaderboardPage(name string, board, page int) BoardPage {
	key := progression.CanonicalName(name)
	board = min(max(board, 0), progression.AllBoardCount-1)
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.boards[board]
	pages := max(1, (len(rows)+protocol.MaxBoardPageRows-1)/protocol.MaxBoardPageRows)
	page = min(max(page, 0), pages-1)
	out := BoardPage{Board: board, Page: page, Total: s.boardTotals[board]}
	if !s.lastRefresh.IsZero() {
		out.Age = s.clock().Sub(s.lastRefresh)
	}
	lo := page * protocol.MaxBoardPageRows
	out.Rows = slices.Clone(rows[min(lo, len(rows)):min(lo+protocol.MaxBoardPageRows, len(rows))])
	if board == progression.BoardGuildLevel {
		if g := s.guilds[s.memberOf[key]]; g != nil {
			out.OwnRank, out.OwnScore = s.guildRanks[g.Key()], uint32(max(1, g.Level))
		}
		return out
	}
	out.OwnRank = s.ranks[key][board]
	if c, ok := s.known[key]; ok {
		if board < progression.BoardCount {
			out.OwnScore = c.Scores.Score(board)
		} else if i := board - progression.BoardMythicTime0; i < len(s.dungeonIDs) {
			out.OwnScore, _ = c.Scores.MythicSec(s.dungeonIDs[i])
		}
	}
	return out
}

// ---- room transfers ----

func (s *SocialHub) setTransferLocked(key, tag, reason string) {
	s.transferSeq[key]++
	s.transfers[key] = RoomTransfer{Seq: s.transferSeq[key], Tag: tag, Reason: reason}
	s.bumpLocked(key)
}

// Transfer returns the pending room transfer of character name, if any.
func (s *SocialHub) Transfer(name string) (RoomTransfer, bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.transfers[key]
	return t, ok
}

// clearTransfer drops name's pending transfer once it arrived in the destination room (or the reason went away).
func (s *SocialHub) clearTransfer(name, roomTag string) bool {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.transfers[key]; ok && (roomTag == "" || t.Tag == roomTag) {
		delete(s.transfers, key)
		return true
	}
	return false
}

func (s *SocialHub) removeFromQueuesLocked(key string) {
	for k := range s.pvpQueues {
		s.pvpQueues[k] = slices.DeleteFunc(s.pvpQueues[k], func(e pvpQueueEntry) bool { return e.key == key })
	}
	s.removeLFGLocked(key)
	s.removeRoleLocked(key)
}

// ---- PvP queues ----

func pvpQueueIndex(kind progression.PvPKind) int {
	switch kind {
	case progression.PvPBattleground:
		return 1
	case progression.PvPArena2v2:
		return 2
	}
	return 0
}

// pvpQueueKind is the inverse of pvpQueueIndex.
func pvpQueueKind(qi int) progression.PvPKind {
	switch qi {
	case 1:
		return progression.PvPBattleground
	case 2:
		return progression.PvPArena2v2
	}
	return progression.PvPArena
}

// pvpTeamSize is the players per side: 1v1 arena, 2v2 battleground and 2v2 arena.
func pvpTeamSize(kind progression.PvPKind) int {
	if kind == progression.PvPBattleground || kind == progression.PvPArena2v2 {
		return 2
	}
	return 1
}

// Rated queue matching window: a rated match only forms when the spread between its highest and lowest queued rating fits the window of every member. The window starts at pvpRatingWindowBase and widens by pvpRatingWindowStep for every pvpRatingWindowEvery a player has waited, up to pvpRatingWindowMax, so close ratings match at once and lonely ratings still find a match eventually.
const (
	pvpRatingWindowBase  = 150
	pvpRatingWindowStep  = 50
	pvpRatingWindowEvery = 10 * time.Second
	pvpRatingWindowMax   = 800
)

// pvpRatingWindow is the largest rating spread a player who has waited this long accepts.
func pvpRatingWindow(waited time.Duration) int {
	if waited < 0 {
		waited = 0
	}
	return min(pvpRatingWindowMax, pvpRatingWindowBase+pvpRatingWindowStep*int(waited/pvpRatingWindowEvery))
}

// PvPDodge is a rated match a character dodged: it left the queue after the match was found, or never arrived in the match room before the gather timeout. The World the character is online in settles it as a loss against OppRating (the opposing team's mean queued rating).
type PvPDodge struct {
	kind      progression.PvPKind
	oppRating uint16
}

// TakePvPDodges returns and clears the dodged rated matches of character name.
func (s *SocialHub) TakePvPDodges(name string) []PvPDodge {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.pvpDodges[key]
	delete(s.pvpDodges, key)
	return out
}

// recordDodgeLocked books a loss for key, which dodged rated match m.
func (s *SocialHub) recordDodgeLocked(m *pvpMatch, key string) {
	if !m.kind.Rated() {
		return
	}
	team := -1
	for t, members := range m.teams {
		if slices.Contains(members, key) {
			team = t
		}
	}
	if team < 0 {
		return
	}
	sum, n := 0, 0
	for _, k := range m.teams[1-team] {
		sum += int(m.ratings[k])
		n++
	}
	opp := uint16(progression.ArenaStartRating)
	if n > 0 {
		opp = uint16(sum / n)
	}
	if s.pvpDodges == nil {
		s.pvpDodges = make(map[string][]PvPDodge)
	}
	s.pvpDodges[key] = append(s.pvpDodges[key], PvPDodge{kind: m.kind, oppRating: opp})
}

// formRatedGroups takes groups of need players out of q (sorted by rating) whose rating spread fits every member's pvpRatingWindow, scanning from the lowest rating, and returns the groups and what is left waiting.
func formRatedGroups(q []pvpQueueEntry, need int, now time.Time) (groups [][]pvpQueueEntry, rest []pvpQueueEntry) {
	rest = q
	for i := 0; i+need <= len(rest); {
		group := rest[i : i+need]
		spread := int(group[need-1].rating) - int(group[0].rating)
		fits := true
		for _, e := range group {
			if spread > pvpRatingWindow(now.Sub(e.since)) {
				fits = false
				break
			}
		}
		if !fits {
			i++
			continue
		}
		groups = append(groups, slices.Clone(group))
		rest = append(slices.Clone(rest[:i]), rest[i+need:]...)
	}
	return groups, rest
}

// QueuePvP adds an online character to the arena or battleground queue.
func (s *SocialHub) QueuePvP(name string, kind progression.PvPKind, rating uint16) error {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.online[key]; !ok {
		return errNotOnline
	}
	if _, busy := s.matchOf[key]; busy {
		return fmt.Errorf("你已在一场 PvP 对局中")
	}
	s.removeFromQueuesLocked(key)
	qi := pvpQueueIndex(kind)
	s.pvpQueues[qi] = append(s.pvpQueues[qi], pvpQueueEntry{key: key, name: s.online[key].Name, rating: rating, since: s.clock()})
	s.bumpLocked(key)
	return nil
}

// LeavePvPQueue removes character name from every PvP queue. Leaving after a rated match was found but before it started is a dodge: the match is cancelled for everyone, the leaver is booked a loss (TakePvPDodges) and dodged reports true.
func (s *SocialHub) LeavePvPQueue(name string) (left, dodged bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.pvpQueues {
		before := len(s.pvpQueues[k])
		s.pvpQueues[k] = slices.DeleteFunc(s.pvpQueues[k], func(e pvpQueueEntry) bool { return e.key == key })
		left = left || len(s.pvpQueues[k]) != before
	}
	if id, ok := s.matchOf[key]; ok {
		if m := s.matches[id]; m != nil && !m.started {
			if m.kind.Rated() {
				s.recordDodgeLocked(m, key)
				dodged = true
			}
			s.cancelMatchLocked(id, m.names[key]+" 放弃了已匹配的对局，对局已取消")
			left = true
		}
	}
	s.bumpLocked(key)
	return left, dodged
}

// PvPQueueStatus reports which queue (protocol.PvPQueue*: 0 none, 1 arena, 2 battleground, 3 2v2 arena) character name waits in, for how long, and whether a practice match is on offer.
func (s *SocialHub) PvPQueueStatus(name string) (queue uint8, waited time.Duration, practice bool) {
	key := progression.CanonicalName(name)
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for qi, q := range s.pvpQueues {
		for _, e := range q {
			if e.key == key {
				return uint8(qi + 1), now.Sub(e.since), e.offered
			}
		}
	}
	return 0, 0, false
}

// StepPvP pairs queued players into matches and offers practice matches to queues that stayed unfilled for pvpPracticeOfferAfter. Players of a found match who are not already together in one room are asked to move to the match room. It returns the characters newly offered a practice match.
func (s *SocialHub) StepPvP() []string {
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	var offered []string
	for qi := range s.pvpQueues {
		kind := pvpQueueKind(qi)
		need := 2 * pvpTeamSize(kind)
		q := s.pvpQueues[qi]
		// Drop entries whose character went offline.
		q = slices.DeleteFunc(q, func(e pvpQueueEntry) bool { _, ok := s.online[e.key]; return !ok })
		sort.SliceStable(q, func(i, j int) bool { return q[i].rating < q[j].rating })
		if kind.Rated() {
			// Rated queues match by rating: a group forms only within every member's widening rating window.
			var groups [][]pvpQueueEntry
			groups, q = formRatedGroups(q, need, now)
			for _, group := range groups {
				s.createMatchLocked(kind, group, now)
			}
		} else {
			for len(q) >= need {
				group := slices.Clone(q[:need])
				q = q[need:]
				s.createMatchLocked(kind, group, now)
			}
		}
		for i := range q {
			if !q[i].offered && now.Sub(q[i].since) >= pvpPracticeOfferAfter {
				q[i].offered = true
				offered = append(offered, q[i].name)
				s.bumpLocked(q[i].key)
			}
		}
		s.pvpQueues[qi] = q
	}
	for id, m := range s.matches {
		if !m.started && now.Sub(m.created) > pvpMatchGatherTimeout {
			// A rated match that times out because a player never arrived (went offline, or stayed out of the match room) counts as a dodge for that player.
			for _, team := range m.teams {
				for _, k := range team {
					e, online := s.online[k]
					if !online || (m.tag != "" && e.RoomTag != m.tag) {
						s.recordDodgeLocked(m, k)
					}
				}
			}
			s.cancelMatchLocked(id, "对手未能及时进入对战房间，对局已取消")
		}
	}
	return offered
}

func (s *SocialHub) createMatchLocked(kind progression.PvPKind, group []pvpQueueEntry, now time.Time) {
	m := &pvpMatch{id: s.nextMatchID, kind: kind, created: now, names: make(map[string]string), origins: make(map[string]string), ratings: make(map[string]uint16, len(group))}
	s.nextMatchID++
	m.tag = fmt.Sprintf("pvp-%d", m.id)
	// Alternate by rating so both teams are balanced.
	for i, e := range group {
		team := i % 2
		if (i/2)%2 == 1 {
			team = 1 - team
		}
		m.teams[team] = append(m.teams[team], e.key)
		m.names[e.key] = e.name
		m.ratings[e.key] = e.rating
		m.origins[e.key] = s.online[e.key].RoomTag
	}
	together := true
	var w *World
	for _, e := range group {
		pe := s.online[e.key]
		if w == nil {
			w = pe.world
		} else if pe.world != w {
			together = false
		}
	}
	if together && w != nil {
		m.tag = ""
	}
	s.matches[m.id] = m
	for _, e := range group {
		s.matchOf[e.key] = m.id
		if m.tag != "" {
			s.setTransferLocked(e.key, m.tag, "PvP 匹配成功，正在前往对战房间")
		}
		s.bumpLocked(e.key)
	}
}

func (s *SocialHub) cancelMatchLocked(id uint32, reason string) {
	m := s.matches[id]
	if m == nil {
		return
	}
	delete(s.matches, id)
	for _, team := range m.teams {
		for _, k := range team {
			delete(s.matchOf, k)
			if t, ok := s.transfers[k]; ok && t.Tag == m.tag {
				delete(s.transfers, k)
			}
			if _, online := s.online[k]; online {
				s.pushChatLocked(k, protocol.ChatMessage{Sender: "荣耀殿堂", Text: reason, System: true})
			}
			s.bumpLocked(k)
		}
	}
}

// PvPMatchFor reports the found, not yet started match of character name when every participant is online in world w.
func (s *SocialHub) PvPMatchFor(w *World, name string) (id uint32, kind progression.PvPKind, teams [2][]string, ready bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.matches[s.matchOf[key]]
	if m == nil || m.started {
		return 0, 0, teams, false
	}
	for t, team := range m.teams {
		for _, k := range team {
			e, ok := s.online[k]
			if !ok || e.world != w {
				return 0, 0, teams, false
			}
			teams[t] = append(teams[t], e.Name)
		}
	}
	m.started = true
	for _, team := range m.teams {
		for _, k := range team {
			delete(s.transfers, k)
		}
	}
	return m.id, m.kind, teams, true
}

// FinishPvPMatch closes match id.
func (s *SocialHub) FinishPvPMatch(id uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.matches[id]
	if m == nil {
		return
	}
	delete(s.matches, id)
	for _, team := range m.teams {
		for _, k := range team {
			delete(s.matchOf, k)
			s.bumpLocked(k)
			if origin := m.origins[k]; m.tag != "" && origin != "" && origin != m.tag {
				s.setTransferLocked(k, origin, "对局结束，正在返回原房间")
			}
		}
	}
}

// OtherWorldsOnline reports whether any character is online in a World other than w.
func (s *SocialHub) OtherWorldsOnline(w *World) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.online {
		if e.world != w {
			return true
		}
	}
	return false
}

// InPvPMatch reports whether character name has a found or running PvP match.
func (s *SocialHub) InPvPMatch(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.matchOf[progression.CanonicalName(name)]
	return ok
}

// ---- cross-room LFG ----

func lfgCaps(isRaid bool) (tanks, healers, dps int) {
	if isRaid {
		return 2, 2, 6
	}
	return 1, 1, 3
}

func (e *lfgEntry) compatible(o *lfgEntry) bool {
	return e.isRaid == o.isRaid && e.random == o.random && e.diff == o.diff && (e.random || e.wing == o.wing)
}

func (e *lfgEntry) roleCounts() (t, h, d int) {
	count := func(role uint8) {
		switch role % 3 {
		case 0:
			t++
		case 1:
			h++
		default:
			d++
		}
	}
	count(e.role)
	for _, m := range e.members {
		count(m.Class)
	}
	return t, h, d
}

func (e *lfgEntry) hasRoom(role uint8) bool {
	t, h, d := e.roleCounts()
	ct, ch, cd := lfgCaps(e.isRaid)
	switch role % 3 {
	case 0:
		return t < ct
	case 1:
		return h < ch
	default:
		return d < cd
	}
}

// LFGEnqueue adds a character to the cross-room dungeon/raid finder. When a compatible open group led by another real player has a free slot for the character's role, the character joins it: it leaves the queue and is asked to move to the leader's room. It returns the leader's name when it joined a group.
func (s *SocialHub) LFGEnqueue(w *World, name string, class, role uint8, level uint16, isRaid, random bool, diff, wing uint8) (string, error) {
	key := progression.CanonicalName(name)
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeLFGLocked(key)
	e := &lfgEntry{key: key, name: name, class: class, role: role, level: level, isRaid: isRaid, random: random, diff: diff, wing: wing, since: now, world: w}
	// w is the caller's own World, so reading its shard role here is safe.
	sharedHub := w != nil && w.shard.role == RoleHub
	for _, leader := range s.lfg {
		// Co-queued players in the same standalone room already pair through the room's own ready check (promoteQueueToReady). A hub shard holds many unrelated players and enters dungeons per party, so its players group through the finder like players in other rooms.
		if leader.world == w && !sharedHub {
			continue
		}
		if !leader.compatible(e) || now.Sub(leader.since) > lfgMaxGroupWait || !leader.hasRoom(role) {
			continue
		}
		ct, ch, cd := lfgCaps(isRaid)
		if len(leader.members)+1 >= ct+ch+cd {
			continue
		}
		leader.members = append(leader.members, progression.PartyMemberRecord{Name: name, Realm: progression.LocalRealmName, Class: role, Level: level, Ready: true, Human: true})
		s.lfgLeaderOf[key] = leader.key
		s.bumpLocked(leader.key, key)
		// The leader keeps its queue in its own room; a member elsewhere is asked to move there.
		if lp, ok := s.online[leader.key]; ok && leader.world != w && lp.RoomTag != "" {
			s.setTransferLocked(key, lp.RoomTag, fmt.Sprintf("已加入 %s 的真人队伍，正在前往队长所在房间", leader.name))
		}
		return leader.name, nil
	}
	s.lfg = append(s.lfg, e)
	return "", nil
}

func (s *SocialHub) removeLFGLocked(key string) {
	if lk, ok := s.lfgLeaderOf[key]; ok {
		delete(s.lfgLeaderOf, key)
		for _, l := range s.lfg {
			if l.key == lk {
				l.members = slices.DeleteFunc(l.members, func(m progression.PartyMemberRecord) bool { return progression.CanonicalName(m.Name) == key })
				s.bumpLocked(lk)
			}
		}
	}
	for i, l := range s.lfg {
		if l.key != key {
			continue
		}
		s.lfg = slices.Delete(s.lfg, i, i+1)
		for _, m := range l.members {
			mk := progression.CanonicalName(m.Name)
			delete(s.lfgLeaderOf, mk)
			s.bumpLocked(mk)
		}
		return
	}
}

// LFGLeave removes character name from the finder (as a queued leader or a group member).
func (s *SocialHub) LFGLeave(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeLFGLocked(progression.CanonicalName(name))
}

// LFGGroup returns the real players who joined character name's open group, and whether name is itself a member of someone else's group (with that leader's name).
func (s *SocialHub) LFGGroup(name string) (members []progression.PartyMemberRecord, leader string) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if lk, ok := s.lfgLeaderOf[key]; ok {
		for _, l := range s.lfg {
			if l.key == lk {
				return slices.Clone(l.members), l.name
			}
		}
	}
	for _, l := range s.lfg {
		if l.key == key {
			return slices.Clone(l.members), ""
		}
	}
	return nil, ""
}

// ---- party invites ----

// InviteToParty sends an invite from one online character to another online character, matched by canonical name.
func (s *SocialHub) InviteToParty(from, to string) (string, error) {
	fk, tk := progression.CanonicalName(from), progression.CanonicalName(to)
	if fk == tk {
		return "", fmt.Errorf("不能邀请自己")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.online[tk]
	if !ok {
		return "", fmt.Errorf("「%s」不在线或不存在，只能邀请在线的真实玩家", to)
	}
	if s.blockedEitherLocked(fk, tk) {
		return "", errBlocked
	}
	if lk, in := s.partyOf[fk]; in && lk != fk {
		return "", fmt.Errorf("只有队长可以邀请队员")
	}
	if party := s.parties[fk]; party != nil && len(party.Members) >= partyCap(party.Raid)-1 {
		return "", fmt.Errorf("队伍已满（%d 人）", partyCap(party.Raid))
	}
	s.partyInvites[tk] = fk
	now := s.clock().Unix()
	s.partyInviteAt[tk] = now
	s.savePendingLocked(progression.SocialPendingPartyInvite, tk, fk, now)
	// The invitee's social view shows the pending invite (SocialView.PartyInviteFrom).
	s.bumpLocked(tk)
	s.pushChatLocked(tk, protocol.ChatMessage{Sender: "组队", Text: fmt.Sprintf("%s 邀请你加入队伍，输入 /accept 接受或 /decline 拒绝", from), System: true})
	return e.Name, nil
}

// RespondPartyInvite accepts or declines the pending party invite of character name. On accept the inviter's World adds the member on its next pull, and a member in another room is asked to move to the inviter's room.
func (s *SocialHub) RespondPartyInvite(name string, class uint8, level uint16, accept bool) (string, error) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	ik, ok := s.partyInvites[key]
	if !ok {
		return "", fmt.Errorf("没有待处理的组队邀请")
	}
	at := s.partyInviteAt[key]
	s.dropPartyInviteLocked(key)
	if ttl := socialPendingTTL[progression.SocialPendingPartyInvite]; at > 0 && s.clock().Sub(time.Unix(at, 0)) > ttl {
		return "", fmt.Errorf("组队邀请已过期")
	}
	inviter, online := s.online[ik]
	if !online {
		return "", fmt.Errorf("邀请者已离线")
	}
	if !accept {
		s.pushChatLocked(ik, protocol.ChatMessage{Sender: "组队", Text: name + " 拒绝了你的组队邀请", System: true})
		return inviter.Name, nil
	}
	if _, in := s.partyOf[key]; in {
		return "", fmt.Errorf("你已在队伍中，请先退出当前队伍再接受邀请")
	}
	if lk, in := s.partyOf[ik]; in && lk != ik {
		return "", fmt.Errorf("%s 已加入其他队伍，邀请已失效", inviter.Name)
	}
	if s.blockedEitherLocked(ik, key) {
		return "", errBlocked
	}
	party := s.parties[ik]
	if party != nil && len(party.Members) >= partyCap(party.Raid)-1 {
		return "", fmt.Errorf("%s 的队伍已满（%d 人）", inviter.Name, partyCap(party.Raid))
	}
	if party == nil {
		party = &progression.PartyRegistryRecord{Leader: inviter.Name}
		s.parties[ik] = party
		s.partyOf[ik] = ik
	}
	party.Members = append(party.Members, progression.PartyRegistryMember{Name: name, Class: class, Level: level})
	s.partyOf[key] = ik
	s.savePartyLocked(ik)
	s.bumpPartyLocked(ik)
	s.partyJoins[ik] = append(s.partyJoins[ik], partyJoin{name: name, class: class, level: level})
	s.bumpLocked(ik)
	if me, ok := s.online[key]; ok && me.world != inviter.world && inviter.RoomTag != "" {
		s.setTransferLocked(key, inviter.RoomTag, fmt.Sprintf("已加入 %s 的队伍，正在前往队长所在房间", inviter.Name))
	}
	return inviter.Name, nil
}

// dropPartyInviteLocked clears target's pending party invite and its persisted row.
func (s *SocialHub) dropPartyInviteLocked(target string) {
	if _, ok := s.partyInvites[target]; !ok {
		return
	}
	delete(s.partyInvites, target)
	delete(s.partyInviteAt, target)
	s.bumpLocked(target)
	s.savePendingLocked(progression.SocialPendingPartyInvite, target, nil, 0)
}

// TakePartyJoins returns and clears the accepted invites waiting for inviter name.
func (s *SocialHub) TakePartyJoins(name string) []partyJoin {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.partyJoins[key]
	delete(s.partyJoins, key)
	return out
}

// PartyInviteFrom returns the display name of the character whose party invite to name is pending and not expired, or "".
func (s *SocialHub) PartyInviteFrom(name string) string {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	ik, ok := s.partyInvites[key]
	if !ok {
		return ""
	}
	if ttl := socialPendingTTL[progression.SocialPendingPartyInvite]; s.partyInviteAt[key] > 0 && s.clock().Sub(time.Unix(s.partyInviteAt[key], 0)) > ttl {
		return ""
	}
	if e, online := s.online[ik]; online && e.Name != "" {
		return e.Name
	}
	if k, ok := s.known[ik]; ok && k.Name != "" {
		return k.Name
	}
	return ik
}

// savePartyLocked persists the registry row of the party led by leaderKey, or deletes it when the party is gone.
func (s *SocialHub) savePartyLocked(leaderKey string) {
	party := s.parties[leaderKey]
	if party == nil {
		s.savePendingLocked(progression.SocialPendingParty, leaderKey, nil, 0)
		return
	}
	rec := progression.PartyRegistryRecord{Leader: party.Leader, Raid: party.Raid, Members: slices.Clone(party.Members), LootMode: party.LootMode}
	s.savePendingLocked(progression.SocialPendingParty, leaderKey, rec, s.clock().Unix())
}

// bumpPartyLocked marks every member of the party led by leaderKey (leader included) for a social resync.
func (s *SocialHub) bumpPartyLocked(leaderKey string) {
	party := s.parties[leaderKey]
	if party == nil {
		return
	}
	keys := []string{leaderKey}
	for _, m := range party.Members {
		keys = append(keys, progression.CanonicalName(m.Name))
	}
	s.bumpLocked(keys...)
}

// PartyLeaderName returns the display name of the leader of name's registered player party (name itself when it leads one), or "" when name is in no registered party. Unlike the profile mirror, where every member's party lists all the others, the registry knows who leads.
func (s *SocialHub) PartyLeaderName(name string) string {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[key]
	if !ok {
		return ""
	}
	if party := s.parties[lk]; party != nil && party.Leader != "" {
		return party.Leader
	}
	return lk
}

// PartyMates returns the real players in name's registered party other than name itself (leader first), as profile party members.
func (s *SocialHub) PartyMates(name string) []progression.PartyMemberRecord {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[key]
	if !ok {
		return nil
	}
	party := s.parties[lk]
	if party == nil {
		return nil
	}
	var out []progression.PartyMemberRecord
	if lk != key {
		pres := s.presenceLocked(lk, party.Leader)
		out = append(out, progression.PartyMemberRecord{Name: party.Leader, Class: pres.Class, Level: max(1, pres.Level), Human: true, Ready: s.readyFlagLocked(lk, lk)})
	}
	for _, m := range party.Members {
		mk := progression.CanonicalName(m.Name)
		if mk == key {
			continue
		}
		out = append(out, progression.PartyMemberRecord{Name: m.Name, Class: m.Class, Level: max(1, m.Level), Human: true, Ready: s.readyFlagLocked(lk, mk)})
	}
	return out
}

// readyFlagLocked is the profile Ready flag of member mk of the party led by lk: false while a running ready check has no yes from it, true otherwise.
func (s *SocialHub) readyFlagLocked(lk, mk string) bool {
	rc := s.readyChecks[lk]
	if rc == nil {
		return true
	}
	return rc.answers[mk] == protocol.ReadyYes
}

// PartyIsRaid reports whether name's registered party is a 10-player raid group.
func (s *SocialHub) PartyIsRaid(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[progression.CanonicalName(name)]
	return ok && s.parties[lk] != nil && s.parties[lk].Raid
}

// removeFromPartyLocked takes key out of its registered party; a leaving leader disbands the party. It returns the leader key of the party key was in ("" when none).
func (s *SocialHub) removeFromPartyLocked(key, reason string) string {
	lk, ok := s.partyOf[key]
	if !ok {
		return ""
	}
	party := s.parties[lk]
	s.bumpPartyLocked(lk)
	s.bumpLocked(key)
	delete(s.offlineAt, key)
	if party == nil {
		delete(s.partyOf, key)
		return lk
	}
	if lk == key {
		delete(s.readyChecks, lk)
		for _, m := range party.Members {
			mk := progression.CanonicalName(m.Name)
			delete(s.partyOf, mk)
			delete(s.offlineAt, mk)
			if reason != "" {
				s.pushChatLocked(mk, protocol.ChatMessage{Sender: "组队", Text: reason, System: true})
			}
		}
		delete(s.partyOf, lk)
		delete(s.parties, lk)
		s.savePartyLocked(lk)
		return lk
	}
	delete(s.partyOf, key)
	party.Members = slices.DeleteFunc(party.Members, func(m progression.PartyRegistryMember) bool { return progression.CanonicalName(m.Name) == key })
	if rc := s.readyChecks[lk]; rc != nil {
		delete(rc.answers, key)
	}
	if len(party.Members) == 0 {
		delete(s.partyOf, lk)
		delete(s.parties, lk)
		delete(s.readyChecks, lk)
		delete(s.offlineAt, lk)
	}
	s.savePartyLocked(lk)
	return lk
}

// LeavePlayerParty takes name out of its registered party (a leader disbands it).
func (s *SocialHub) LeavePlayerParty(name string) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if lk, ok := s.partyOf[key]; ok && lk == key {
		s.removeFromPartyLocked(key, name+" 解散了队伍")
		return
	}
	if lk := s.removeFromPartyLocked(key, ""); lk != "" {
		s.pushChatLocked(lk, protocol.ChatMessage{Sender: "组队", Text: name + " 离开了队伍", System: true})
	}
}

// KickFromParty removes member from the party leader leads; it does nothing when member is not a registered member of it.
func (s *SocialHub) KickFromParty(leader, member string) {
	lk, mk := progression.CanonicalName(leader), progression.CanonicalName(member)
	s.mu.Lock()
	defer s.mu.Unlock()
	if mk == lk || s.partyOf[mk] != lk {
		return
	}
	s.removeFromPartyLocked(mk, "")
	s.pushChatLocked(mk, protocol.ChatMessage{Sender: "组队", Text: "你已被移出 " + leader + " 的队伍", System: true})
}

// PartyJoinFailed undoes an accepted invite the leader's World could not apply (for example a full party): the joiner leaves the registry, is told why, and its pending move to the leader's room is cancelled.
func (s *SocialHub) PartyJoinFailed(leader, joiner, reason string) {
	lk, jk := progression.CanonicalName(leader), progression.CanonicalName(joiner)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.partyOf[jk] == lk && jk != lk {
		s.removeFromPartyLocked(jk, "")
	}
	delete(s.transfers, jk)
	s.pushChatLocked(jk, protocol.ChatMessage{Sender: "组队", Text: fmt.Sprintf("加入 %s 的队伍失败：%s", leader, reason), System: true})
	s.bumpLocked(jk)
}

// ---- party leadership, raid groups, ready checks and reconnects ----

const (
	// partyReconnectGrace is how long a disconnected member keeps its party slot.
	partyReconnectGrace = 5 * time.Minute
	// partyReadyCheckTime is how long a party ready check waits for answers.
	partyReadyCheckTime = 30 * time.Second
	// PartyCreditRange is the distance in metres within which party members share kill quest credit and XP.
	PartyCreditRange = 50.0
)

// partyCap is the number of real players a party (5) or raid group (10) holds, leader included.
func partyCap(raid bool) int {
	if raid {
		return progression.MaxRaidCompanions + 1
	}
	return progression.MaxPartyCompanions + 1
}

// partyReadyCheck is a running ready check of one registered party.
type partyReadyCheck struct {
	started time.Time
	// answers maps each member key (leader included) to protocol.ReadyYes or protocol.ReadyNo; missing keys have not answered.
	answers map[string]uint8
}

// partyKeysLocked lists the member keys of the party led by lk, leader first.
func (s *SocialHub) partyKeysLocked(lk string) []string {
	party := s.parties[lk]
	if party == nil {
		return nil
	}
	keys := []string{lk}
	for _, m := range party.Members {
		keys = append(keys, progression.CanonicalName(m.Name))
	}
	return keys
}

// partyNoticeLocked sends a party system line to every member of the party led by lk.
func (s *SocialHub) partyNoticeLocked(lk, text string) {
	for _, k := range s.partyKeysLocked(lk) {
		s.pushChatLocked(k, protocol.ChatMessage{Sender: "组队", Text: text, System: true})
	}
}

// leaderOfLocked returns the leader key of the party key leads, or an error when key leads none.
func (s *SocialHub) leaderOfLocked(key string) (string, error) {
	lk, ok := s.partyOf[key]
	if !ok || s.parties[lk] == nil {
		return "", fmt.Errorf("你不在玩家队伍中")
	}
	if lk != key {
		return "", fmt.Errorf("只有队长可以这样做")
	}
	return lk, nil
}

// transferLeaderLocked makes member tk the leader of the party led by lk: the registry is re-keyed under tk and the old leader becomes a regular member.
func (s *SocialHub) transferLeaderLocked(lk, tk string) {
	party := s.parties[lk]
	if party == nil || lk == tk || s.partyOf[tk] != lk {
		return
	}
	oldPres := s.presenceLocked(lk, party.Leader)
	next := &progression.PartyRegistryRecord{Raid: party.Raid}
	for _, m := range party.Members {
		if progression.CanonicalName(m.Name) == tk {
			next.Leader = m.Name
			continue
		}
		next.Members = append(next.Members, m)
	}
	next.Members = append(next.Members, progression.PartyRegistryMember{Name: party.Leader, Class: oldPres.Class, Level: max(1, oldPres.Level)})
	delete(s.parties, lk)
	s.parties[tk] = next
	for _, k := range s.partyKeysLocked(tk) {
		s.partyOf[k] = tk
	}
	if rc := s.readyChecks[lk]; rc != nil {
		delete(s.readyChecks, lk)
		s.readyChecks[tk] = rc
	}
	if joins := s.partyJoins[lk]; len(joins) > 0 {
		delete(s.partyJoins, lk)
		s.partyJoins[tk] = append(s.partyJoins[tk], joins...)
	}
	s.savePartyLocked(lk)
	s.savePartyLocked(tk)
	s.bumpPartyLocked(tk)
	s.partyNoticeLocked(tk, next.Leader+" 成为了新的队长")
}

// TransferPartyLeader hands leadership of the party leader leads to member target.
func (s *SocialHub) TransferPartyLeader(leader, target string) error {
	key, tk := progression.CanonicalName(leader), progression.CanonicalName(target)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, err := s.leaderOfLocked(key)
	if err != nil {
		return err
	}
	if tk == lk {
		return fmt.Errorf("你已经是队长")
	}
	if s.partyOf[tk] != lk {
		return fmt.Errorf("「%s」不在你的队伍中", target)
	}
	s.transferLeaderLocked(lk, tk)
	return nil
}

// SetPartyRaid converts the party leader leads into a 10-player raid group (raid) or back into a 5-player party; converting back needs at most 5 players.
func (s *SocialHub) SetPartyRaid(leader string, raid bool) error {
	key := progression.CanonicalName(leader)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, err := s.leaderOfLocked(key)
	if err != nil {
		return err
	}
	party := s.parties[lk]
	if party.Raid == raid {
		return nil
	}
	if !raid && len(party.Members)+1 > partyCap(false) {
		return fmt.Errorf("团队超过 %d 人，无法转回小队", partyCap(false))
	}
	party.Raid = raid
	s.savePartyLocked(lk)
	s.bumpPartyLocked(lk)
	if raid {
		s.partyNoticeLocked(lk, "队伍已转为团队（最多 10 人）")
	} else {
		s.partyNoticeLocked(lk, "团队已转回小队（最多 5 人）")
	}
	return nil
}

// StartPartyReadyCheck starts a ready check in the party leader leads. The leader counts as ready; every other member has partyReadyCheckTime to answer with /ready or /notready. It returns how many members it waits for.
func (s *SocialHub) StartPartyReadyCheck(leader string) (int, error) {
	key := progression.CanonicalName(leader)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, err := s.leaderOfLocked(key)
	if err != nil {
		return 0, err
	}
	if rc := s.readyChecks[lk]; rc != nil {
		return 0, fmt.Errorf("就位确认正在进行中")
	}
	s.readyChecks[lk] = &partyReadyCheck{started: s.clock(), answers: map[string]uint8{lk: protocol.ReadyYes}}
	s.bumpPartyLocked(lk)
	party := s.parties[lk]
	s.partyNoticeLocked(lk, fmt.Sprintf("%s 发起了就位确认（%d 秒），输入 /ready 确认或 /notready 拒绝", party.Leader, int(partyReadyCheckTime/time.Second)))
	return len(party.Members), nil
}

// AnswerPartyReadyCheck records name's answer to its party's running ready check.
func (s *SocialHub) AnswerPartyReadyCheck(name string, ready bool) error {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[key]
	rc := s.readyChecks[lk]
	if !ok || rc == nil {
		return fmt.Errorf("当前没有进行中的就位确认")
	}
	answer := protocol.ReadyNo
	if ready {
		answer = protocol.ReadyYes
	}
	rc.answers[key] = answer
	s.bumpPartyLocked(lk)
	if !ready {
		s.partyNoticeLocked(lk, name+" 尚未就位")
	}
	s.finishReadyCheckLocked(lk, false)
	return nil
}

// finishReadyCheckLocked ends the ready check of the party led by lk once every member answered, or when expired is set, and announces the result.
func (s *SocialHub) finishReadyCheckLocked(lk string, expired bool) {
	rc := s.readyChecks[lk]
	party := s.parties[lk]
	if rc == nil || party == nil {
		delete(s.readyChecks, lk)
		return
	}
	var notReady, noAnswer []string
	names := map[string]string{lk: party.Leader}
	for _, m := range party.Members {
		names[progression.CanonicalName(m.Name)] = m.Name
	}
	for _, k := range s.partyKeysLocked(lk) {
		switch rc.answers[k] {
		case protocol.ReadyYes:
		case protocol.ReadyNo:
			notReady = append(notReady, names[k])
		default:
			noAnswer = append(noAnswer, names[k])
		}
	}
	if len(noAnswer) > 0 && !expired {
		return
	}
	delete(s.readyChecks, lk)
	s.bumpPartyLocked(lk)
	switch {
	case len(notReady) == 0 && len(noAnswer) == 0:
		s.partyNoticeLocked(lk, "就位确认完成：全员就位")
	default:
		text := "就位确认结束："
		if len(notReady) > 0 {
			text += "未就位 " + strings.Join(notReady, "、") + "；"
		}
		if len(noAnswer) > 0 {
			text += "未响应 " + strings.Join(noAnswer, "、")
		}
		s.partyNoticeLocked(lk, strings.TrimSuffix(text, "；"))
	}
}

// StepParties expires finished ready checks and drops party members that stayed offline longer than partyReconnectGrace (a leader first hands the party to an online member; with nobody online the party disbands). Worlds call it once a second.
func (s *SocialHub) StepParties() {
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, lk := range slices.Sorted(maps.Keys(s.readyChecks)) {
		if now.Sub(s.readyChecks[lk].started) >= partyReadyCheckTime {
			s.finishReadyCheckLocked(lk, true)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(s.offlineAt)) {
		at := s.offlineAt[key]
		if now.Sub(at) < partyReconnectGrace {
			continue
		}
		delete(s.offlineAt, key)
		if _, online := s.online[key]; online {
			continue
		}
		lk, in := s.partyOf[key]
		if !in || s.parties[lk] == nil {
			continue
		}
		if lk == key {
			heir := ""
			for _, k := range s.partyKeysLocked(lk)[1:] {
				if _, online := s.online[k]; online {
					heir = k
					break
				}
			}
			if heir == "" {
				s.removeFromPartyLocked(lk, "队长离线超过 5 分钟，队伍已解散")
				continue
			}
			s.transferLeaderLocked(lk, heir)
			lk = heir
		}
		display := key
		if k, ok := s.known[key]; ok && k.Name != "" {
			display = k.Name
		}
		s.removeFromPartyLocked(key, "")
		if s.parties[lk] != nil {
			s.partyNoticeLocked(lk, display+" 离线超过 5 分钟，已离开队伍")
		}
	}
}

// PartyDetail builds the party panel view of name's registered party.
func (s *SocialHub) PartyDetail(name string) (protocol.PartyDetail, bool) {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.partyOf[key]
	party := s.parties[lk]
	if !ok || party == nil {
		return protocol.PartyDetail{}, false
	}
	out := protocol.PartyDetail{Leader: party.Leader, Raid: party.Raid, Cap: uint8(partyCap(party.Raid))}
	rc := s.readyChecks[lk]
	if rc != nil {
		left := partyReadyCheckTime - s.clock().Sub(rc.started)
		out.ReadyLeft = uint8(max(1, min(255, int(math.Ceil(left.Seconds())))))
	}
	add := func(k, display string) {
		pres := s.presenceLocked(k, display)
		_, online := s.online[k]
		d := protocol.PartyMemberDetail{Name: display, Class: pres.Class, Level: pres.Level, Online: online, Zone: pres.Zone}
		if rc != nil {
			d.Ready = rc.answers[k]
		}
		out.Members = append(out.Members, d)
	}
	add(lk, party.Leader)
	for _, m := range party.Members {
		add(progression.CanonicalName(m.Name), m.Name)
	}
	return out, true
}
