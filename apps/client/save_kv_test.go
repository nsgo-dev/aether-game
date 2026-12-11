package main

import (
	"errors"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

type fakeKV struct {
	items  map[string]string
	setErr error
}

func (f *fakeKV) GetItem(key string) (string, bool) { v, ok := f.items[key]; return v, ok }
func (f *fakeKV) SetItem(key, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.items[key] = value
	return nil
}
func (f *fakeKV) RemoveItem(key string) { delete(f.items, key) }
func (f *fakeKV) Keys() []string {
	keys := make([]string, 0, len(f.items))
	for k := range f.items {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func runNow(fn func()) { fn() }

func TestKVProfileStorePersistsAcrossReloads(t *testing.T) {
	kv := &fakeKV{items: map[string]string{"unrelated": "x"}}
	s, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(progression.ProfileSnapshot{Name: "Alice", Class: 1, Level: 7}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(progression.ProfileSnapshot{Name: "Bob", Class: 2, Level: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(progression.ProfileSnapshot{Name: "Alice", Class: 1, Level: 8}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	snap, ok, err := reloaded.Load("alice")
	if err != nil || !ok || snap.Level != 8 || snap.Class != 1 {
		t.Fatalf("expected Alice Lv.8 after reload, got ok=%v snap=%+v err=%v", ok, snap, err)
	}
	list, _ := reloaded.List()
	if len(list) != 2 || list[0].Name != "Alice" || list[1].Name != "Bob" {
		t.Fatalf("expected most recently saved first (Alice, Bob), got %+v", list)
	}

	if err := reloaded.Delete("Bob"); err != nil {
		t.Fatal(err)
	}
	again, _ := newKVProfileStore(kv, runNow)
	if _, ok, _ := again.Load("Bob"); ok {
		t.Fatal("deleted save came back after reload")
	}
	if _, ok := kv.items["unrelated"]; !ok {
		t.Fatal("store must not touch keys outside its prefix")
	}
	if err := again.Save(progression.ProfileSnapshot{Name: "  "}); err == nil {
		t.Fatal("expected empty-name save to fail")
	}
}

func TestKVProfileStoreReportsWriteFailuresAndCorruptEntries(t *testing.T) {
	kv := &fakeKV{items: map[string]string{kvSavePrefix + "broken": "{not json"}}
	s, err := newKVProfileStore(kv, runNow)
	if err == nil || s == nil {
		t.Fatalf("expected a usable store and an error naming the corrupt save, got store=%v err=%v", s, err)
	}
	var got error
	s.onWriteErr = func(e error) { got = e }
	kv.setErr = errors.New("quota exceeded")
	if err := s.Save(progression.ProfileSnapshot{Name: "Carol"}); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("expected the write failure to reach onWriteErr")
	}
	if _, ok, _ := s.Load("Carol"); !ok {
		t.Fatal("the in-memory copy must survive a failed backend write")
	}
}

// The web build's kv store must carry the social registries too, otherwise guilds, auctions and friends vanish on every page reload.
func TestKVProfileStorePersistsSocialRegistries(t *testing.T) {
	kv := &fakeKV{items: map[string]string{}}
	s, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	guild := progression.GuildRecord{Name: "Wind Riders", Tag: "WR", Level: 2, Members: []progression.GuildMember{{Name: "Alice", Rank: 2}}}
	auction := progression.AuctionListing{ID: 7, ItemID: "iron_sword", Count: 1, Seller: "Alice", Bid: 40, Buyout: 90}
	letter := progression.AuctionLetter{ID: 11, Recipient: "bob", Mail: progression.MailRecord{ID: 3, Gold: 90}}
	link := progression.FriendLink{From: "Alice", To: "Bob/Two", Accepted: true}
	pending := progression.SocialPending{Kind: progression.SocialPendingParty, Target: "alice", Payload: []byte(`{"leader":"Alice"}`), CreatedAt: 5}
	for _, err := range []error{s.SaveGuild(guild), s.SaveAuction(auction), s.SaveAuction(progression.AuctionListing{ID: 8, ItemID: "potion", Count: 1, Seller: "Bob"}), s.SaveAuctionLetter(letter), s.SaveFriendLink(link), s.SaveSocialPending(pending)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteAuction(8); err != nil {
		t.Fatal(err)
	}

	reloaded, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	guilds, _ := reloaded.ListGuilds()
	if len(guilds) != 1 || guilds[0].Name != guild.Name || len(guilds[0].Members) != 1 || guilds[0].Members[0].Name != "Alice" {
		t.Fatalf("guilds after reload = %+v", guilds)
	}
	auctions, _ := reloaded.ListAuctions()
	if len(auctions) != 1 || auctions[0] != auction {
		t.Fatalf("auctions after reload = %+v, want only %+v", auctions, auction)
	}
	letters, _ := reloaded.ListAuctionLetters()
	if len(letters) != 1 || letters[0].ID != letter.ID || letters[0].Mail.Gold != 90 {
		t.Fatalf("auction letters after reload = %+v", letters)
	}
	links, _ := reloaded.ListFriendLinks()
	if len(links) != 1 || links[0] != link {
		t.Fatalf("friend links after reload = %+v", links)
	}
	rows, _ := reloaded.ListSocialPending()
	if len(rows) != 1 || rows[0].Kind != pending.Kind || string(rows[0].Payload) != string(pending.Payload) {
		t.Fatalf("pending rows after reload = %+v", rows)
	}

	for _, err := range []error{reloaded.DeleteGuild("wind riders"), reloaded.DeleteAuctionLetter(11), reloaded.DeleteFriendLink("alice", "bob/two"), reloaded.DeleteSocialPending(pending.Kind, pending.Target)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	empty, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := empty.ListGuilds()
	l, _ := empty.ListAuctionLetters()
	f, _ := empty.ListFriendLinks()
	p, _ := empty.ListSocialPending()
	if len(g)+len(l)+len(f)+len(p) != 0 {
		t.Fatalf("deleted rows came back: guilds=%v letters=%v links=%v pending=%v", g, l, f, p)
	}
}

func TestKVProfileStoreSaveBatchWritesEverySnapshot(t *testing.T) {
	kv := &fakeKV{items: map[string]string{}}
	s, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBatch([]progression.ProfileSnapshot{{Name: "Alice"}, {Name: " "}}); err == nil {
		t.Fatal("a batch with an empty name must be refused as a whole")
	}
	if _, ok, _ := s.Load("Alice"); ok {
		t.Fatal("a refused batch must not store any of its snapshots")
	}
	if err := s.SaveBatch([]progression.ProfileSnapshot{{Name: "Alice"}, {Name: "Bob"}}); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := newKVProfileStore(kv, runNow)
	for _, name := range []string{"Alice", "Bob"} {
		if _, ok, _ := reloaded.Load(name); !ok {
			t.Fatalf("%s missing after batch save and reload", name)
		}
	}
}

var (
	_ progression.SocialStore = (*kvProfileStore)(nil)
	_ progression.BatchStore  = (*kvProfileStore)(nil)
)
