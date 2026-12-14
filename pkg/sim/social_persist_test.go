package sim

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// flakySocialStore wraps a MemoryStore with injected failures, a blocking switch and profile-load latency.
type flakySocialStore struct {
	*progression.MemoryStore
	mu               sync.Mutex
	failSaveAuction  int
	failListAuctions int
	block            chan struct{} // when set, SaveAuction waits for it to close
	loadDelay        time.Duration
	loads            atomic.Int32
}

var errInjected = errors.New("injected store failure")

func newFlakyStore() *flakySocialStore {
	return &flakySocialStore{MemoryStore: progression.NewMemoryStore()}
}

func (f *flakySocialStore) SaveAuction(a progression.AuctionListing) error {
	f.mu.Lock()
	block := f.block
	if f.failSaveAuction > 0 {
		f.failSaveAuction--
		f.mu.Unlock()
		return errInjected
	}
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	return f.MemoryStore.SaveAuction(a)
}

func (f *flakySocialStore) ListAuctions() ([]progression.AuctionListing, error) {
	f.mu.Lock()
	if f.failListAuctions > 0 {
		f.failListAuctions--
		f.mu.Unlock()
		return nil, errInjected
	}
	f.mu.Unlock()
	return f.MemoryStore.ListAuctions()
}

func (f *flakySocialStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	f.loads.Add(1)
	time.Sleep(f.loadDelay)
	return f.MemoryStore.Load(name)
}

func newTestSocialHub(t *testing.T, store progression.Store) *SocialHub {
	t.Helper()
	s := newSocialHub()
	s.retryBase = time.Millisecond
	if store != nil {
		if err := s.Attach(store); err != nil {
			t.Fatalf("Attach: %v", err)
		}
	}
	return s
}

func online(s *SocialHub, names ...string) {
	for _, n := range names {
		s.SetOnline(nil, 0, Presence{Name: n, Level: 10}, progression.LeaderboardScores{Level: 10})
	}
}

func TestFlushRemovesBarrierBeforeAcknowledgement(t *testing.T) {
	w := newSocialWriter(progression.NewMemoryStore(), nil, time.Millisecond, time.Millisecond)
	social := &SocialHub{writer: w}
	ops := &LiveOpsHub{sanctionWriter: w}
	for _, tc := range []struct {
		name  string
		flush func() error
	}{{"registry", social.Flush}, {"sanctions", ops.FlushSanctions}} {
		t.Run(tc.name, func(t *testing.T) {
			// With no concurrent producer, returning from Flush must imply that its own queue entry is gone.
			for i := range 256 {
				if err := tc.flush(); err != nil {
					t.Fatal(err)
				}
				if stats := w.stats(); stats.Pending != 0 {
					t.Fatalf("flush %d returned with %d pending", i, stats.Pending)
				}
			}
		})
	}
}

// TestSocialWriterRetriesFailedWrites retries a failing registry write until it lands, in order, and counts each failed attempt.
func TestSocialWriterRetriesFailedWrites(t *testing.T) {
	store := newFlakyStore()
	store.failSaveAuction = 2
	s := newTestSocialHub(t, store)
	first, err := s.PostAuction("Seller", "health-potion", 1, 100, 5)
	if err != nil {
		t.Fatalf("PostAuction: %v", err)
	}
	second, _ := s.PostAuction("Seller", "mana-potion", 1, 80, 4)
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rows, _ := store.MemoryStore.ListAuctions()
	if len(rows) != 2 || rows[0].ID != first || rows[1].ID != second {
		t.Fatalf("both listings must be saved after the retries, rows = %+v", rows)
	}
	if st := s.Stats(); st.Failures != 2 || st.Pending != 0 || st.Failing {
		t.Fatalf("stats = %+v, want 2 failures and an empty queue", st)
	}
}

// TestFailingLetterFlushDoesNotBlockSocialWrites keeps a delivered Auction House letter's row while its recipient's profile write keeps failing, without holding up the registry writes queued behind it; the row is deleted once the profile write succeeds.
func TestFailingLetterFlushDoesNotBlockSocialWrites(t *testing.T) {
	store := newFlakyStore()
	s := newTestSocialHub(t, store)
	s.QueueLetter("Buyer", progression.MailRecord{Sender: "拍卖行", Subject: "拍卖成交", Gold: 10})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	letters := s.TakeLetters(1)
	if len(letters) != 1 {
		t.Fatalf("TakeLetters = %+v", letters)
	}
	var healthy atomic.Bool
	flush := func() error {
		if healthy.Load() {
			return nil
		}
		return errInjected
	}
	s.letterDelivered(letters[0], flush)
	id, err := s.PostAuction("Seller", "health-potion", 1, 100, 5)
	if err != nil {
		t.Fatalf("PostAuction: %v", err)
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("a failing letter flush must not block later writes: %v", err)
	}
	if rows, _ := store.MemoryStore.ListAuctions(); len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("the later auction write must land, rows = %+v", rows)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 1 {
		t.Fatalf("the letter row must stay while the recipient's profile is not durable, rows = %+v", rows)
	}
	healthy.Store(true)
	deadline := time.Now().Add(3 * time.Second)
	for {
		_ = s.Flush()
		if rows, _ := store.ListAuctionLetters(); len(rows) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the letter row must be deleted once the profile write succeeds")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestSocialWriterAlertsAfterRepeatedFailures raises one operator alert once a write failed socialWriteAlertAfter times.
func TestSocialWriterAlertsAfterRepeatedFailures(t *testing.T) {
	store := newFlakyStore()
	store.failSaveAuction = socialWriteAlertAfter
	s := newSocialHub()
	s.retryBase = time.Millisecond
	var mu sync.Mutex
	var alerts []string
	s.alert = func(msg string) { mu.Lock(); alerts = append(alerts, msg); mu.Unlock() }
	if err := s.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if _, err := s.PostAuction("Seller", "health-potion", 1, 100, 5); err != nil {
		t.Fatalf("PostAuction: %v", err)
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(alerts) != 1 {
		t.Fatalf("alerts = %v, want exactly one", alerts)
	}
	if rows, _ := store.MemoryStore.ListAuctions(); len(rows) != 1 {
		t.Fatalf("the write must land after the outage, rows = %+v", rows)
	}
}

// TestSocialPersistNeverBlocksTheHub keeps hub operations running while the store is stuck, far past the old 1024-entry channel.
func TestSocialPersistNeverBlocksTheHub(t *testing.T) {
	store := newFlakyStore()
	store.block = make(chan struct{})
	s := newTestSocialHub(t, store)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 1100 {
			if _, err := s.PostAuction(fmt.Sprintf("Seller%d", i), "health-potion", 1, 10, 1); err != nil {
				t.Errorf("PostAuction: %v", err)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("PostAuction blocked while the store was stuck")
	}
	if st := s.Stats(); st.Pending < 1100 {
		t.Fatalf("pending = %d, want the whole backlog queued", st.Pending)
	}
	store.mu.Lock()
	close(store.block)
	store.block = nil
	store.mu.Unlock()
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if rows, _ := store.MemoryStore.ListAuctions(); len(rows) != 1100 {
		t.Fatalf("rows = %d, want 1100", len(rows))
	}
}

// TestAttachFailureDoesNotOverwriteStoredRows keeps a hub whose load failed detached, so listings posted meanwhile never overwrite stored rows, and a retry loads everything.
func TestAttachFailureDoesNotOverwriteStoredRows(t *testing.T) {
	store := newFlakyStore()
	stored := progression.AuctionListing{ID: 1, ItemID: "gem-topaz", Count: 1, Seller: "Old", Bid: 7, Buyout: 10, PostedAt: 1, ExpiresAt: 1 << 40}
	if err := store.MemoryStore.SaveAuction(stored); err != nil {
		t.Fatal(err)
	}
	store.failListAuctions = 1
	s := newSocialHub()
	s.retryBase = time.Millisecond
	if err := s.Attach(store); err == nil {
		t.Fatal("Attach must report the failed load")
	}
	if _, err := s.PostAuction("New", "health-potion", 1, 50, 2); err != nil {
		t.Fatalf("PostAuction: %v", err)
	}
	_ = s.Flush()
	if rows, _ := store.MemoryStore.ListAuctions(); len(rows) != 1 || rows[0].Seller != "Old" {
		t.Fatalf("a detached hub must not write over the stored rows, rows = %+v", rows)
	}
	if err := s.Attach(store); err != nil {
		t.Fatalf("retry Attach: %v", err)
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rows, _ := store.MemoryStore.ListAuctions()
	if len(rows) != 2 || rows[0].Seller != "Old" || rows[1].Seller != "New" || rows[1].ID != 2 {
		t.Fatalf("after the retry both listings must be stored without a collision, rows = %+v", rows)
	}
	if len(s.auctions) != 2 {
		t.Fatalf("hub must hold both listings, got %d", len(s.auctions))
	}
}

// TestForgetCharacterRemovesSocialResidue drops a deleted guild leader from its guild (promoting the next rank), from friend lists and from the leaderboards, and persists it.
func TestForgetCharacterRemovesSocialResidue(t *testing.T) {
	store := progression.NewMemoryStore()
	s := newTestSocialHub(t, store)
	online(s, "Leader", "Officer", "Member", "Pal")
	if _, err := s.RegisterGuild("Leader", "晨星会", "MS", nil); err != nil {
		t.Fatalf("RegisterGuild: %v", err)
	}
	for _, n := range []string{"Member", "Officer"} {
		if _, err := s.JoinGuildByName(n, "晨星会"); err != nil {
			t.Fatalf("join %s: %v", n, err)
		}
	}
	g, _, _ := s.GuildOf("Leader")
	if _, _, err := s.SetGuildMemberRank("Leader", g.Member("officer"), true); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if _, _, err := s.RequestFriend("Leader", "Pal", ""); err != nil {
		t.Fatalf("RequestFriend: %v", err)
	}
	if err := s.RespondFriendRequest("Pal", "Leader", true); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := s.InviteToParty("Leader", "Pal"); err != nil {
		t.Fatalf("InviteToParty: %v", err)
	}
	s.RefreshLeaderboardsNow()
	for _, n := range []string{"Leader", "Officer", "Member", "Pal"} {
		s.SetOffline(nil, n)
	}

	s.ForgetCharacter("leader")
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	g, rank, ok := s.GuildOf("Officer")
	if !ok || rank != progression.GuildRankLeader || g.Member("leader") >= 0 || len(g.Members) != 2 {
		t.Fatalf("the officer must lead the guild without the deleted leader: rank=%d guild=%+v", rank, g)
	}
	if _, _, ok := s.GuildOf("Leader"); ok {
		t.Fatal("the deleted character must not keep a guild")
	}
	if friends, _, _ := s.FriendState("Pal"); len(friends) != 0 {
		t.Fatalf("the deleted character must leave friend lists, got %v", friends)
	}
	if _, err := s.RespondPartyInvite("Pal", 0, 1, true); err == nil {
		t.Fatal("a party invite from the deleted character must be gone")
	}
	boards, ranks := s.Leaderboards("Leader")
	for b := range boards {
		if slices.ContainsFunc(boards[b], func(r LeaderRow) bool { return r.Name == "Leader" }) {
			t.Fatalf("board %d still lists the deleted character: %+v", b, boards[b])
		}
	}
	if ranks != [progression.BoardCount]uint16{} {
		t.Fatalf("the deleted character must be unranked, got %v", ranks)
	}
	s.RefreshLeaderboardsNow()
	if boards, _ := s.Leaderboards("Pal"); slices.ContainsFunc(boards[progression.BoardLevel], func(r LeaderRow) bool { return r.Name == "Leader" }) {
		t.Fatal("a later refresh must not bring the deleted character back")
	}
	if _, err := s.characterExists("Pal", "Leader"); !errors.Is(err, errNoSuchCharacter) {
		t.Fatalf("the deleted character must no longer be found, got %v", err)
	}
	guilds, _ := store.ListGuilds()
	if len(guilds) != 1 || guilds[0].Member("leader") >= 0 || guilds[0].Members[guilds[0].Member("officer")].Rank != progression.GuildRankLeader {
		t.Fatalf("stored guild = %+v", guilds)
	}
	if links, _ := store.ListFriendLinks(); len(links) != 0 {
		t.Fatalf("stored friend links = %+v", links)
	}
}

// TestFriendGiftSurvivesRestart persists a sent gift with its friend link, so it is still claimable (once) after a restart.
func TestFriendGiftSurvivesRestart(t *testing.T) {
	store := progression.NewMemoryStore()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	s := newTestSocialHub(t, store)
	s.SetClock(clock)
	online(s, "Ann", "Ben")
	if _, _, err := s.RequestFriend("Ann", "Ben", ""); err != nil {
		t.Fatalf("RequestFriend: %v", err)
	}
	if err := s.RespondFriendRequest("Ben", "Ann", true); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := s.SendGift("Ann", "Ben"); err != nil {
		t.Fatalf("SendGift: %v", err)
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	restarted := newSocialHub()
	restarted.SetClock(clock)
	if err := restarted.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if _, pending, _ := restarted.FriendState("Ben"); !pending["ann"] {
		t.Fatalf("the gift must still be pending after a restart, got %v", pending)
	}
	if err := restarted.SendGift("Ann", "Ben"); err == nil {
		t.Fatal("a second gift on the same day must be refused after a restart too")
	}
	if err := restarted.ClaimGift("Ben", "Ann"); err != nil {
		t.Fatalf("ClaimGift: %v", err)
	}
	if err := restarted.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	again := newSocialHub()
	again.SetClock(clock)
	if err := again.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := again.ClaimGift("Ben", "Ann"); err == nil {
		t.Fatal("a claimed gift must not be claimable again after another restart")
	}
}

// TestPendingInvitesInboxAndVendorStockSurviveRestart reloads guild and party invites, undelivered chat lines and today's NPC vendor sales from the store, and expires stale party invites.
func TestPendingInvitesInboxAndVendorStockSurviveRestart(t *testing.T) {
	store := progression.NewMemoryStore()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	s := newTestSocialHub(t, store)
	s.SetClock(clock)
	online(s, "Boss", "Recruit", "Host", "Guest")
	if _, err := s.RegisterGuild("Boss", "长夜会", "CY", nil); err != nil {
		t.Fatalf("RegisterGuild: %v", err)
	}
	if _, err := s.InviteToGuild("Boss", "Recruit"); err != nil {
		t.Fatalf("InviteToGuild: %v", err)
	}
	if _, err := s.InviteToParty("Host", "Guest"); err != nil {
		t.Fatalf("InviteToParty: %v", err)
	}
	if _, err := s.Whisper("Boss", "Recruit", "明天开团"); err != nil {
		t.Fatalf("Whisper: %v", err)
	}
	s.SetOffline(nil, "Recruit")
	vendor := func(int) (progression.AuctionRecord, bool) {
		return progression.AuctionRecord{ItemID: "health-potion", Count: 1, Buyout: 40}, true
	}
	name := func(id string) string { return id }
	if _, err := s.BuyoutAuction("Host", vendorAuctionIDBase, name, vendor, func(uint32) error { return nil }); err != nil {
		t.Fatalf("vendor buyout: %v", err)
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	r := newTestSocialHub(t, nil)
	r.SetClock(clock)
	if err := r.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if inv := r.GuildInvites("Recruit"); len(inv) != 1 || inv[0] != "长夜会" {
		t.Fatalf("guild invite must survive a restart, got %v", inv)
	}
	chats := r.TakeChats("Recruit")
	if len(chats) == 0 || !slices.ContainsFunc(chats, func(m protocol.ChatMessage) bool { return m.Text == "明天开团" }) {
		t.Fatalf("undelivered whisper must survive a restart, got %+v", chats)
	}
	if r.vendorSold[0] != 1 || r.vendorDay != progression.DailyCycleKey(now) {
		t.Fatalf("vendor stock must survive a restart: day=%q sold=%v", r.vendorDay, r.vendorSold)
	}
	online(r, "Host", "Guest")
	if inviter, err := r.RespondPartyInvite("Guest", 0, 1, true); err != nil || inviter != "Host" {
		t.Fatalf("party invite must survive a restart: inviter=%q err=%v", inviter, err)
	}
	if _, err := r.RespondGuildInvite("Recruit", 0, true); err != nil {
		t.Fatalf("accept guild invite: %v", err)
	}
	if err := r.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	// The accepted party invite becomes a party registry row, which lives until the party disbands.
	rows, _ := store.ListSocialPending()
	if slices.ContainsFunc(rows, func(p progression.SocialPending) bool {
		return p.Kind != progression.SocialPendingHubState && p.Kind != progression.SocialPendingParty
	}) {
		t.Fatalf("consumed invites and drained chats must be deleted, rows = %+v", rows)
	}
	if !slices.ContainsFunc(rows, func(p progression.SocialPending) bool {
		return p.Kind == progression.SocialPendingParty && p.Target == "host"
	}) {
		t.Fatalf("the accepted invite must persist Host's party, rows = %+v", rows)
	}

	// A party invite older than its TTL is dropped on load.
	if _, err := r.InviteToParty("Host", "Guest"); err != nil {
		t.Fatalf("InviteToParty: %v", err)
	}
	if err := r.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	mu.Lock()
	now = now.Add(time.Hour)
	mu.Unlock()
	late := newTestSocialHub(t, nil)
	late.SetClock(clock)
	if err := late.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	online(late, "Host", "Guest")
	if _, err := late.RespondPartyInvite("Guest", 0, 1, true); err == nil {
		t.Fatal("an expired party invite must not survive a restart")
	}
}

// TestCharacterLookupCachesMissesAndThrottles answers repeated lookups of an unknown name from the negative cache, and bounds the store reads one requester can cause.
func TestCharacterLookupCachesMissesAndThrottles(t *testing.T) {
	store := newFlakyStore()
	store.loadDelay = 5 * time.Millisecond
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	s := newTestSocialHub(t, store)
	s.SetClock(clock)
	for range 10 {
		if _, err := s.characterExists("Asker", "Ghost"); !errors.Is(err, errNoSuchCharacter) {
			t.Fatalf("unknown name: %v", err)
		}
	}
	if n := store.loads.Load(); n != 1 {
		t.Fatalf("repeated unknown-name lookups read the store %d times, want 1", n)
	}
	for i := range lookupBurst - 1 {
		_, _ = s.characterExists("Asker", fmt.Sprintf("Ghost%d", i))
	}
	if _, err := s.characterExists("Asker", "OneTooMany"); !errors.Is(err, errLookupThrottled) {
		t.Fatalf("lookup beyond the burst must be throttled, got %v", err)
	}
	if n := store.loads.Load(); n != lookupBurst {
		t.Fatalf("store reads = %d, want %d", n, lookupBurst)
	}
	if _, err := s.characterExists("Other", "Somebody"); !errors.Is(err, errNoSuchCharacter) {
		t.Fatalf("another requester has its own budget, got %v", err)
	}
	mu.Lock()
	now = now.Add(missingNameTTL + time.Second)
	mu.Unlock()
	if _, err := s.characterExists("Asker", "OneTooMany"); !errors.Is(err, errNoSuchCharacter) {
		t.Fatalf("the budget refills after the window, got %v", err)
	}
	// A character that comes online is found even if its name was cached as unknown.
	online(s, "Ghost")
	if display, err := s.characterExists("Asker", "ghost"); err != nil || display != "Ghost" {
		t.Fatalf("online character not found: %q %v", display, err)
	}
}
