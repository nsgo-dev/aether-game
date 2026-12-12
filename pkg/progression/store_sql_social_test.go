//go:build !js

package progression

import (
	"path/filepath"
	"testing"
)

func TestSQLiteSocialStoreRoundTripAndReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "aether.db")
	store, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	g := GuildRecord{Name: "星辰旅团", Tag: "STAR", Level: 2, Funds: 300, Perks: [4]uint8{1}, Open: true, Members: []GuildMember{{Name: "Leader", Rank: GuildRankLeader}, {Name: "Member", Rank: GuildRankMember}}}
	if err := store.SaveGuild(g); err != nil {
		t.Fatalf("SaveGuild: %v", err)
	}
	g.Funds = 420
	if err := store.SaveGuild(g); err != nil {
		t.Fatalf("SaveGuild update: %v", err)
	}
	a := AuctionListing{ID: 7, ItemID: "health-potion", Count: 5, Seller: "Leader", Bid: 28, Buyout: 40, HighBidder: "Member", Deposit: 2, PostedAt: 100, ExpiresAt: 200}
	if err := store.SaveAuction(a); err != nil {
		t.Fatalf("SaveAuction: %v", err)
	}
	if err := store.SaveAuction(AuctionListing{ID: 8, ItemID: "mana-potion", Count: 1, Seller: "Leader", Bid: 10, Buyout: 14}); err != nil {
		t.Fatalf("SaveAuction 8: %v", err)
	}
	if err := store.DeleteAuction(8); err != nil {
		t.Fatalf("DeleteAuction: %v", err)
	}
	l := FriendLink{From: "Leader", To: "Member", Accepted: true, CreatedAt: 5}
	if err := store.SaveFriendLink(l); err != nil {
		t.Fatalf("SaveFriendLink: %v", err)
	}
	if err := store.SaveFriendLink(FriendLink{From: "Member", To: "Third"}); err != nil {
		t.Fatalf("SaveFriendLink 2: %v", err)
	}
	if err := store.DeleteFriendLink("member", "THIRD"); err != nil {
		t.Fatalf("DeleteFriendLink: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	guilds, err := reopened.ListGuilds()
	if err != nil || len(guilds) != 1 || guilds[0].Funds != 420 || len(guilds[0].Members) != 2 || guilds[0].Perks[0] != 1 {
		t.Fatalf("guilds = %+v err=%v", guilds, err)
	}
	auctions, err := reopened.ListAuctions()
	if err != nil || len(auctions) != 1 || auctions[0] != a {
		t.Fatalf("auctions = %+v err=%v", auctions, err)
	}
	links, err := reopened.ListFriendLinks()
	if err != nil || len(links) != 1 || links[0] != l {
		t.Fatalf("links = %+v err=%v", links, err)
	}
	if err := reopened.DeleteGuild("星辰旅团"); err != nil {
		t.Fatalf("DeleteGuild: %v", err)
	}
	if guilds, _ := reopened.ListGuilds(); len(guilds) != 0 {
		t.Fatalf("deleted guild still listed: %+v", guilds)
	}
}

// TestSQLiteSocialPendingAndGiftsSurviveReopen round-trips pending social rows (upserted by kind and target) and friend-link gift days through a reopen.
func TestSQLiteSocialPendingAndGiftsSurviveReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "aether.db")
	store, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	rows := []SocialPending{
		{Kind: SocialPendingGuildInvites, Target: "recruit", Payload: []byte(`["old"]`), CreatedAt: 1},
		{Kind: SocialPendingGuildInvites, Target: "recruit", Payload: []byte(`["night","dawn"]`), CreatedAt: 2},
		{Kind: SocialPendingPartyInvite, Target: "guest", Payload: []byte(`"host"`), CreatedAt: 3},
		{Kind: SocialPendingInbox, Target: "gone", Payload: []byte(`[]`), CreatedAt: 4},
	}
	for _, r := range rows {
		if err := store.SaveSocialPending(r); err != nil {
			t.Fatalf("SaveSocialPending: %v", err)
		}
	}
	if err := store.DeleteSocialPending(SocialPendingInbox, "gone"); err != nil {
		t.Fatalf("DeleteSocialPending: %v", err)
	}
	if err := store.SaveSocialPending(SocialPending{Kind: "", Target: "x"}); err == nil {
		t.Fatal("a row without a kind must be refused")
	}
	link := FriendLink{From: "Ann", To: "Ben", Accepted: true, GiftDay: "2026-12-11", ReturnGiftDay: "2026-12-11", ReturnGiftClaimedDay: "2026-12-11"}
	if err := store.SaveFriendLink(link); err != nil {
		t.Fatalf("SaveFriendLink: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	got, err := reopened.ListSocialPending()
	if err != nil {
		t.Fatalf("ListSocialPending: %v", err)
	}
	if len(got) != 2 || got[0].Kind != SocialPendingGuildInvites || string(got[0].Payload) != `["night","dawn"]` || got[0].CreatedAt != 2 || got[1].Kind != SocialPendingPartyInvite || string(got[1].Payload) != `"host"` {
		t.Fatalf("pending rows = %+v", got)
	}
	links, _ := reopened.ListFriendLinks()
	if len(links) != 1 || links[0] != link {
		t.Fatalf("gift days must survive a reopen, links = %+v", links)
	}
}

func TestSQLiteNameKeysClaimReleaseAndReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "aether.db")
	store, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	var ks NameKeyStore = store
	key := NameKey("Rowan")
	if _, ok, err := ks.NameKeyOwner(key); err != nil || ok {
		t.Fatalf("empty index: ok=%v err=%v", ok, err)
	}
	if err := ks.ClaimNameKey(key, "Rowan"); err != nil {
		t.Fatal(err)
	}
	if owner, ok, err := ks.NameKeyOwner(NameKey("R0WAN")); err != nil || !ok || owner != "Rowan" {
		t.Fatalf("look-alike lookup = %q %v %v", owner, ok, err)
	}
	if err := ks.ReleaseNameKey(key, "Someone"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ks.NameKeyOwner(key); !ok {
		t.Fatal("only the holder may release a name key")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if owner, ok, err := reopened.NameKeyOwner(key); err != nil || !ok || owner != "Rowan" {
		t.Fatalf("after reopen = %q %v %v", owner, ok, err)
	}
	if err := reopened.ReleaseNameKey(key, "rowan"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := reopened.NameKeyOwner(key); ok {
		t.Fatal("the holder's release must drop the key")
	}
}
