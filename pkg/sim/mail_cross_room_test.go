package sim

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// TestCrossRoomMailHoldsSenderUntilOwnerQueuesLetter mails a character who is online in another room: the sender's paid snapshot must not reach the store while the letter exists only in the courier's memory, and both are written once the owning room has the letter.
func TestCrossRoomMailHoldsSenderUntilOwnerQueuesLetter(t *testing.T) {
	store := progression.NewMemoryStore()
	q := progression.NewSaveQueue(store)
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 971, q, hub)
	w2 := newSharedWorld(t, 972, q, hub)
	if err := w2.AddPlayer(1, "Reader", 1); err != nil {
		t.Fatal(err)
	}
	if err := w1.AddPlayer(1, "Writer", 0); err != nil {
		t.Fatal(err)
	}
	sender := w1.players[1]
	sender.profile.Gold = 500
	w1.persistProfileNow(sender)
	w2.persistProfileNow(w2.players[1])
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}

	w1.HandleChat(1, protocol.ChatMessage{Text: "/mail Reader 100"})
	if sender.profile.Gold != 500-100-progression.MailPostageGold {
		t.Fatalf("the mail was not sent: gold %d", sender.profile.Gold)
	}
	if err := q.FlushNames("Reader"); err != nil {
		t.Fatal(err)
	}
	if !q.Queued("Writer") || storedGold(t, store, "Writer") != 500 {
		t.Fatal("the sender's payment must stay held while the letter waits in the courier")
	}

	w2.deliverPendingMail()
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	snap, _, _ := store.Load("Reader")
	if storedGold(t, store, "Writer") != 500-100-progression.MailPostageGold || !hasMailFrom(snap, "Writer") {
		t.Fatal("the owning room must write the letter together with the sender's payment")
	}
}

// TestCrossRoomAuctionLetterRowKeptUntilOwnerDelivers pumps an Auction House letter on one room for a buyer online in another: the letter row stays in the store until the owning room queued the buyer's snapshot holding it.
func TestCrossRoomAuctionLetterRowKeptUntilOwnerDelivers(t *testing.T) {
	store := progression.NewMemoryStore()
	q := progression.NewSaveQueue(store)
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 973, q, hub)
	w2 := newSharedWorld(t, 974, q, hub)
	if err := w2.AddPlayer(1, "Buyer", 0); err != nil {
		t.Fatal(err)
	}
	social := w1.social()
	social.QueueLetter("Buyer", progression.MailRecord{Sender: "拍卖行", Subject: "拍卖成交", ItemID: "gem-topaz", ItemCount: 1})
	if err := social.Flush(); err != nil {
		t.Fatal(err)
	}
	w1.pumpAuctionLetters()
	if err := social.Flush(); err != nil {
		t.Fatal(err)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 1 {
		t.Fatalf("the letter row must stay while the letter is only in the courier, rows = %+v", rows)
	}

	w2.deliverPendingMail()
	if err := social.Flush(); err != nil {
		t.Fatal(err)
	}
	if rows, _ := store.ListAuctionLetters(); len(rows) != 0 {
		t.Fatalf("the delivered letter row must be deleted, rows = %+v", rows)
	}
	snap, ok, err := store.Load("Buyer")
	if err != nil || !ok {
		t.Fatalf("load Buyer: ok=%v err=%v", ok, err)
	}
	found := false
	for _, m := range append(snap.Economy.Mails, snap.Economy.MailOverflow...) {
		found = found || mailItemCount(m, "gem-topaz") > 0
	}
	if !found {
		t.Fatal("the buyer's stored profile must hold the letter before its row is deleted")
	}
}

// TestAbandonedOwnerHandsPendingLettersToOfflineDelivery cancels a login after a paid letter was queued for it: the letter moves to an offline delivery that links the held sender, instead of staying in memory with the sender's saves blocked.
func TestAbandonedOwnerHandsPendingLettersToOfflineDelivery(t *testing.T) {
	store := progression.NewMemoryStore()
	q := progression.NewSaveQueue(store)
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 975, q, hub)
	w2 := newSharedWorld(t, 976, q, hub)
	if err := w2.AddPlayer(1, "Reader", 1); err != nil {
		t.Fatal(err)
	}
	w2.RemovePlayer(1)
	if err := w1.AddPlayer(1, "Writer", 0); err != nil {
		t.Fatal(err)
	}
	w1.players[1].profile.Gold = 500
	w1.persistProfileNow(w1.players[1])
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	w2.claimMailPresence("Reader") // a login started loading Reader
	w1.HandleChat(1, protocol.ChatMessage{Text: "/mail Reader 100"})
	w2.AbandonProfileLoad("Reader")
	w1.courier().waitJobs()
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	snap, _, _ := store.Load("Reader")
	if storedGold(t, store, "Writer") != 500-100-progression.MailPostageGold || !hasMailFrom(snap, "Writer") {
		t.Fatal("the abandoned login's letter must reach the offline save together with the payment")
	}
}

// TestForcedOfflineLetterIgnoresFullMailbox pays COD proceeds to an offline seller whose mail queue is full: a settlement letter is never refused, so the buyer is not refunded while keeping the item.
func TestForcedOfflineLetterIgnoresFullMailbox(t *testing.T) {
	store := progression.NewMemoryStore()
	w := newSharedWorld(t, 977, store, NewLiveOpsHub())
	if err := w.AddPlayer(1, "Seller", 0); err != nil {
		t.Fatal(err)
	}
	seller := w.players[1]
	seller.profile.EnsureEconomyInitialized()
	for seller.profile.CanQueueMail(1) {
		if err := seller.profile.PushMail(progression.MailRecord{Sender: "系统", Subject: "附件", Gold: 1}); err != nil {
			t.Fatalf("fill mailbox: %v", err)
		}
	}
	w.RemovePlayer(1)
	if err := w.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	var got error = errors.New("callback never ran")
	pay := progression.CODPaymentMail(120, "Buyer")
	if err := w.deliverMailWith("Seller", pay, mailDelivery{force: true, onOffline: func(err error) { got = err }}); err != nil {
		t.Fatalf("deliverMailWith: %v", err)
	}
	w.courier().waitJobs()
	if got != nil {
		t.Fatalf("a forced offline letter must not be refused: %v", got)
	}
	if err := w.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	snap, _, _ := store.Load("Seller")
	if n := len(snap.Economy.MailOverflow) + len(snap.Economy.Mails); n <= progression.MaxMailOverflow {
		t.Fatalf("the COD proceeds were not added to the seller's save: %d letters", n)
	}
}

// loadFailStore is a MemoryStore whose Load fails for one character, counting the attempts.
type loadFailStore struct {
	*progression.MemoryStore
	name  string
	loads atomic.Int32
}

func (s *loadFailStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	if progression.CanonicalName(name) == progression.CanonicalName(s.name) {
		s.loads.Add(1)
		return progression.ProfileSnapshot{}, false, errors.New("injected load failure")
	}
	return s.MemoryStore.Load(name)
}

// TestReturnLetterRetriesThenAlerts retries a refund whose offline delivery keeps failing and records an operator alert instead of dropping it silently.
func TestReturnLetterRetriesThenAlerts(t *testing.T) {
	old := returnLetterRetryDelay
	returnLetterRetryDelay = time.Millisecond
	t.Cleanup(func() { returnLetterRetryDelay = old })
	store := &loadFailStore{MemoryStore: progression.NewMemoryStore(), name: "Ghost"}
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 978, store, hub)
	refund := progression.MailRecord{Sender: "跨服驿站", Subject: "退款", Gold: 77}
	w.courier().returnLetter("Ghost", refund, w.mailEnv(), w.lostReturnAlert("Ghost", refund))
	w.courier().waitJobs()
	if n := store.loads.Load(); n != returnLetterAttempts {
		t.Fatalf("the refund should be tried %d times, got %d", returnLetterAttempts, n)
	}
	_, _, _, alerts := hub.Snapshot()
	if len(alerts) == 0 || !strings.Contains(alerts[0], "Ghost") || !strings.Contains(alerts[0], "77") {
		t.Fatalf("a lost refund must raise an operator alert, alerts = %v", alerts)
	}
}
