package sim

import (
	"slices"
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
		if mailItemCount(m, "gem-topaz") > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("the buyer never received the letter")
	}
}

func lettersWithRef(snap progression.ProfileSnapshot, ref string) int {
	n := 0
	for _, m := range append(slices.Clone(snap.Economy.Mails), snap.Economy.MailOverflow...) {
		if m.Ref == ref {
			n++
		}
	}
	return n
}

// TestAuctionLetterDeliveryIsIdempotent credits a letter delivered twice only once, makes the live recipient's profile durable before the letter row is deleted, and gives every letter a distinct ref.
func TestAuctionLetterDeliveryIsIdempotent(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 861, store, hub)
	if err := w.AddPlayer(1, "Buyer", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	social := w.social()
	social.QueueLetter("Buyer", progression.MailRecord{Sender: "拍卖行", Subject: "寄售成交", Gold: 300})
	social.QueueLetter("Buyer", progression.MailRecord{Sender: "拍卖行", Subject: "寄售成交", Gold: 300})
	letters := social.TakeLetters(2)
	if len(letters) != 2 || letters[0].mail.Ref == "" || letters[0].mail.Ref == letters[1].mail.Ref {
		t.Fatalf("each letter needs its own ref: %+v", letters)
	}
	l := letters[0]
	for range 2 {
		if err := w.deliverMail(l.recipient, l.mail, false); err != nil {
			t.Fatalf("deliverMail: %v", err)
		}
	}
	if n := lettersWithRef(w.players[1].profile.Snapshot(), l.mail.Ref); n != 1 {
		t.Fatalf("a letter delivered twice must arrive once, got %d copies", n)
	}

	// Through the pump (the first letter a second time): once the rows are gone the recipient's stored profile already holds the letters, each once.
	social.requeueLetter(letters[0])
	social.requeueLetter(letters[1])
	social.mu.Lock()
	for i := range social.letters {
		social.letters[i].retryAt = time.Time{}
	}
	social.mu.Unlock()
	w.pumpAuctionLetters()
	if err := social.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 0 {
		t.Fatalf("delivered letter rows must be deleted, got %+v", rows)
	}
	snap, ok, err := store.Load("Buyer")
	if err != nil || !ok || lettersWithRef(snap, letters[0].mail.Ref) != 1 || lettersWithRef(snap, letters[1].mail.Ref) != 1 {
		t.Fatalf("the stored profile must hold the letter before its row is deleted: ok=%v err=%v", ok, err)
	}
}

// TestPauseOfflineMailKeepsARewrittenSave parks a letter for an offline character whose save an operator is rewriting (a backup restore): the delivery does not read the old save and write it back over the rewrite, and the letter lands on the rewritten save when the pause ends.
func TestPauseOfflineMailKeepsARewrittenSave(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 864, store, hub)
	if err := w.AddPlayer(1, "Seller", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.RemovePlayer(1)
	if err := w.saves.Flush(); err != nil {
		t.Fatalf("flush saves: %v", err)
	}
	resume := hub.PauseOfflineMail("seller")
	if err := w.deliverMail("Seller", progression.MailRecord{Sender: "拍卖行", Subject: "寄售成交", Gold: 700, Ref: "pause-test"}, true); err != nil {
		t.Fatalf("deliverMail: %v", err)
	}
	w.courier().waitJobs()
	if err := w.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	if snap, _, _ := store.Load("Seller"); lettersWithRef(snap, "pause-test") != 0 {
		t.Fatal("a paused character's save must not be written by a delivery")
	}
	// The operator rewrites the save straight in the store.
	restored, _, _ := store.Load("Seller")
	restored.Gold = 4321
	if err := store.Save(restored); err != nil {
		t.Fatal(err)
	}
	resume()
	resume() // idempotent
	w.courier().waitJobs()
	if err := w.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	snap, _, _ := store.Load("Seller")
	if snap.Gold != 4321 {
		t.Fatalf("the delivery overwrote the rewritten save: gold %d", snap.Gold)
	}
	if lettersWithRef(snap, "pause-test") != 1 {
		t.Fatal("the parked letter must be delivered onto the rewritten save when the pause ends")
	}
}

// TestAuctionLetterReachesASoftDeletedCharacter sells for a character that is then soft-deleted: the proceeds go into its deletion record instead of being dropped as addressed to nobody, so restoring the character restores the letter, and the Auction House row is settled once.
func TestAuctionLetterReachesASoftDeletedCharacter(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	hub.AttachCharacterTrash(store)
	w := newSharedWorld(t, 865, store, hub)
	if err := w.AddPlayer(1, "Seller", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.RemovePlayer(1)
	if err := w.saves.Flush(); err != nil {
		t.Fatalf("flush saves: %v", err)
	}
	// The account service's soft delete: the save moves into the trash under a mail pause.
	resume := hub.PauseOfflineMail("Seller")
	snap, ok, err := w.saves.Load("Seller")
	if err != nil || !ok {
		t.Fatalf("load before delete: ok=%v err=%v", ok, err)
	}
	if err := store.TrashCharacter(progression.DeletedCharacter{Name: "Seller", Account: "acct", DeletedAt: time.Now(), HasSave: true, Snapshot: snap}); err != nil {
		t.Fatal(err)
	}
	if err := w.saves.Delete("Seller"); err != nil {
		t.Fatal(err)
	}
	resume()

	social := w.social()
	social.QueueLetter("Seller", progression.MailRecord{Sender: "拍卖行", Subject: "寄售成交", Gold: 900})
	if err := social.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rows, _ := store.ListAuctionLetters()
	if len(rows) != 1 {
		t.Fatalf("letter must be persisted, rows = %+v", rows)
	}
	ref := rows[0].Mail.Ref
	w.pumpAuctionLetters()
	w.courier().waitJobs()
	if err := social.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if _, ok, _ := store.Load("Seller"); ok {
		t.Fatal("a delivery must not bring a deleted character's save back")
	}
	d, found, _ := store.TrashedCharacter("Seller")
	if !found || lettersWithRef(d.Snapshot, ref) != 1 {
		t.Fatalf("the proceeds must wait in the deletion record (found %v)", found)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 0 {
		t.Fatalf("the delivered Auction House row must be settled, rows = %+v", rows)
	}

	// Restore: the deletion record's snapshot becomes the save again, letter included.
	if err := store.Save(d.Snapshot); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveTrashed("Seller"); err != nil {
		t.Fatal(err)
	}
	restored, _, _ := store.Load("Seller")
	if lettersWithRef(restored, ref) != 1 {
		t.Fatal("restoring the character must restore its Auction House letter")
	}
}

// TestAuctionLetterRedeliveryAfterRestartIsNoOp simulates a crash between delivering a letter to an offline character and deleting its row: the restarted server redelivers it, and the recipient still ends up with one copy.
func TestAuctionLetterRedeliveryAfterRestartIsNoOp(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 862, store, hub)
	if err := w.AddPlayer(1, "Seller", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.RemovePlayer(1)
	if err := w.saves.Flush(); err != nil {
		t.Fatalf("flush saves: %v", err)
	}
	social := w.social()
	social.QueueLetter("Seller", progression.MailRecord{Sender: "拍卖行", Subject: "寄售成交", Gold: 500})
	if err := social.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rows, _ := store.ListAuctionLetters()
	if len(rows) != 1 {
		t.Fatalf("letter must be persisted, rows = %+v", rows)
	}
	pending := rows[0]
	w.pumpAuctionLetters()
	// Seller is offline, so the courier delivers on a background job and only then queues the row's deletion; Flush alone can run before that.
	w.courier().waitJobs()
	if err := social.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	// The crash: the delete never happened.
	if err := store.SaveAuctionLetter(pending); err != nil {
		t.Fatal(err)
	}
	before, _, _ := store.Load("Seller")
	goldBefore := before.Gold

	restarted := NewLiveOpsHub()
	w2 := newSharedWorld(t, 863, store, restarted)
	w2.pumpAuctionLetters()
	w2.courier().waitJobs()
	if err := w2.social().Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	snap, _, _ := store.Load("Seller")
	if n := lettersWithRef(snap, pending.Mail.Ref); n != 1 {
		t.Fatalf("redelivery after a restart duplicated the letter: %d copies", n)
	}
	if snap.Gold != goldBefore {
		t.Fatalf("redelivery changed gold: %d -> %d", goldBefore, snap.Gold)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 0 {
		t.Fatalf("the redelivered row must be deleted, rows = %+v", rows)
	}
}
