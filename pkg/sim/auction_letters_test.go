package sim

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// TestAuctionLettersSurviveFullMailboxAndRestart keeps an Auction House letter for a recipient with a full mail queue: it is never dropped however many delivery attempts fail, it is persisted so a fresh hub (a restart) reloads it, and it is delivered once the mailbox has room.
func TestAuctionLettersSurviveFullMailboxAndRestart(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	hub.Social().SetClock(func() time.Time { return now })
	w := newSharedWorld(t, 840, store, hub)
	if err := w.AddPlayer(1, "Buyer", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	p.profile.EnsureEconomyInitialized()
	p.profile.Economy.MailOverflow = make([]progression.MailRecord, progression.MaxMailOverflow)
	social := hub.Social()
	if err := social.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}

	// A full mail queue refuses the purchase before any gold moves.
	p.profile.Gold = 500
	vendor := func(int) (progression.AuctionRecord, bool) {
		return progression.AuctionRecord{ItemID: "health-potion", Count: 1, Buyout: 40}, true
	}
	if _, err := social.BuyoutAuction(p.name, vendorAuctionIDBase, w.itemDisplayName, vendor, w.auctionCharge(p)); err == nil || p.profile.Gold != 500 {
		t.Fatalf("buyout with a full mail queue must be refused before charging: err=%v gold=%d", err, p.profile.Gold)
	}

	social.QueueLetter("Buyer", progression.MailRecord{Sender: "拍卖行", Subject: "拍卖成交", ItemID: "gem-topaz", ItemCount: 1})
	for range settlementAlertAfter * 2 {
		now = now.Add(settlementRetryMax)
		w.pumpAuctionLetters()
	}
	social.Flush()
	if len(social.letters) != 1 {
		t.Fatalf("undeliverable letter must stay queued, queue = %d", len(social.letters))
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 1 || rows[0].Mail.ItemID != "gem-topaz" {
		t.Fatalf("queued letter must be persisted, rows = %+v", rows)
	}
	fresh := newSocialHub()
	if err := fresh.Attach(store); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if len(fresh.letters) != 1 || fresh.letters[0].recipient != "Buyer" {
		t.Fatalf("a restarted hub must reload the pending letter, got %+v", fresh.letters)
	}

	// Free the mailbox: the next due attempt delivers the letter and clears it from the store.
	p.profile.Economy.MailOverflow = nil
	now = now.Add(settlementRetryMax)
	w.pumpAuctionLetters()
	social.Flush()
	if len(social.letters) != 0 {
		t.Fatalf("delivered letter still queued: %+v", social.letters)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 0 {
		t.Fatalf("delivered letter still persisted: %+v", rows)
	}
	found := false
	for _, m := range p.profile.Economy.Mails {
		if m.ItemID == "gem-topaz" {
			found = true
		}
	}
	if !found {
		t.Fatal("the buyer never received the letter")
	}
}
