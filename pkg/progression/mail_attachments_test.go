package progression

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// mailTestItems are six distinct stackable items used as attachments.
var mailTestItems = []string{"aether-shard", "health-potion", "mana-potion", "elixir-fury", "elixir-aegis", "scroll-haste"}

// stockSixStacks empties p's bag and gives it one unbound stack of each mailTestItems item, returning their slots.
func stockSixStacks(t *testing.T, p *Profile) []int {
	t.Helper()
	p.Bag.Clear()
	p.BagBound = [BagSize]bool{}
	slots := make([]int, 0, len(mailTestItems))
	for i, id := range mailTestItems {
		if _, err := p.Bag.Add(id, i+2); err != nil {
			t.Fatalf("stock %s: %v", id, err)
		}
		for s := range BagSize {
			if st := p.Bag.Slot(s); !st.Empty() && st.Item == id {
				slots = append(slots, s)
				break
			}
		}
	}
	return slots
}

func TestSendMailItemsCarriesSixStacksAtomically(t *testing.T) {
	p := newHardeningProfile(t, "Sender")
	p.Gold = 1000
	slots := stockSixStacks(t, p)

	// A seventh slot refuses the whole letter before anything moves.
	if _, err := p.Bag.Add("potion-purify", 1); err != nil {
		t.Fatal(err)
	}
	seven := append(append([]int(nil), slots...), 6)
	if _, err := p.SendMailItems("Friend", 10, seven, 0); !errors.Is(err, ErrTooManyAttachments) {
		t.Fatalf("seven attachments: err = %v", err)
	}
	// A repeated or empty slot refuses the letter too.
	if _, err := p.SendMailItems("Friend", 0, []int{slots[0], slots[0]}, 0); err == nil {
		t.Fatal("a repeated slot must be refused")
	}
	if _, err := p.SendMailItems("Friend", 0, []int{slots[0], BagSize - 1}, 0); err == nil {
		t.Fatal("an empty slot must be refused")
	}
	if p.Gold != 1000 || p.Bag.Count("aether-shard") != 2 {
		t.Fatalf("a refused letter must not charge or remove anything: gold %d shards %d", p.Gold, p.Bag.Count("aether-shard"))
	}

	m, err := p.SendMailItems("Friend", 10, slots, 0)
	if err != nil {
		t.Fatalf("SendMailItems: %v", err)
	}
	if len(m.Items) != MaxMailAttachments || p.Gold != 1000-10-MailPostageGold {
		t.Fatalf("letter items %d gold %d", len(m.Items), p.Gold)
	}
	for i, id := range mailTestItems {
		if p.Bag.Count(id) != 0 || m.Items[i].ItemID != id || int(m.Items[i].Count) != i+2 {
			t.Fatalf("attachment %d = %+v, bag still holds %d", i, m.Items[i], p.Bag.Count(id))
		}
	}
}

func TestClaimSixItemMailIsAllOrNothingAndOnce(t *testing.T) {
	sender := newHardeningProfile(t, "Sender")
	sender.Gold = 1000
	m, err := sender.SendMailItems("Reader", 25, stockSixStacks(t, sender), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newHardeningProfile(t, "Reader")
	r.Economy.Mails = nil
	if err := r.PushMail(m); err != nil {
		t.Fatal(err)
	}

	// Only five free slots: the claim is refused and nothing moves.
	fillBagWithGear(t, r)
	for i := range 5 {
		if _, err := r.Bag.RemoveAt(i, 1); err != nil {
			t.Fatal(err)
		}
	}
	gold := r.Gold
	if _, err := r.ClaimMail(0); err == nil {
		t.Fatal("six stacks into five free slots must be refused")
	}
	for _, id := range mailTestItems {
		if r.Bag.Count(id) != 0 {
			t.Fatalf("a refused claim leaked %s into the bag", id)
		}
	}
	if got, _ := r.MailAt(0); got.Claimed || len(got.Attachments()) != MaxMailAttachments || r.Gold != gold {
		t.Fatalf("a refused claim must keep every attachment: %+v gold %d", got, r.Gold)
	}

	// With room the whole letter is claimed once; a second claim takes nothing.
	if _, err := r.Bag.RemoveAt(5, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ClaimMail(0); err != nil {
		t.Fatalf("ClaimMail: %v", err)
	}
	for i, id := range mailTestItems {
		if r.Bag.Count(id) != i+2 {
			t.Fatalf("%s: bag holds %d, want %d", id, r.Bag.Count(id), i+2)
		}
	}
	if r.Gold != gold+25 {
		t.Fatalf("gold %d, want %d", r.Gold, gold+25)
	}
	if _, err := r.ClaimMail(0); err == nil {
		t.Fatal("a claimed letter must not be claimable again")
	}
	if claimed, _, _, _ := r.ClaimAllMails(); claimed != 0 {
		t.Fatal("ClaimAllMails must not reclaim a claimed letter")
	}
	for i, id := range mailTestItems {
		if r.Bag.Count(id) != i+2 || r.Gold != gold+25 {
			t.Fatalf("double claim duplicated %s or gold", id)
		}
	}
}

func TestMailExpiryReturnsPlayerMailOnlyOnce(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	r, err := NewProfileWithClock(b, "Reader", 0, clock)
	if err != nil {
		t.Fatal(err)
	}
	r.Economy.Mails = nil
	player := MailRecord{Sender: "Sender-" + LocalRealmName, SenderName: "Sender", Subject: "礼物", Gold: 40, Items: []MailItem{{ItemID: "mana-potion", Count: 3}, {ItemID: "aether-shard", Count: 5}}}
	system := MailRecord{Sender: "系统", Subject: "补发", Items: []MailItem{{ItemID: "health-potion", Count: 1}}}
	if err := r.PushMail(player); err != nil {
		t.Fatal(err)
	}
	if err := r.PushMail(system); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.MailAt(0); !got.ExpiresAt().Equal(now.Add(MailExpiry)) {
		t.Fatalf("expiry = %v, want %v", got.ExpiresAt(), now.Add(MailExpiry))
	}

	now = now.Add(MailExpiry - time.Second)
	if out := r.SweepExpiredMail(); len(out) != 0 || len(r.Economy.Mails) != 2 {
		t.Fatalf("letters expired early: %+v", out)
	}
	now = now.Add(time.Second)
	out := r.SweepExpiredMail()
	if len(out) != 2 || len(r.Economy.Mails) != 0 {
		t.Fatalf("both letters must expire at 30 days: %+v, left %d", out, len(r.Economy.Mails))
	}
	var ret MailRecord
	for _, e := range out {
		switch {
		case e.Letter.IsSystemMail():
			if e.Recipient != "" {
				t.Fatalf("system mail must not be returned, got recipient %q", e.Recipient)
			}
		default:
			if e.Recipient != "Sender" || !e.Return.Returned || e.Return.Gold != 40 || len(e.Return.Items) != 2 {
				t.Fatalf("player letter return = %+v", e)
			}
			ret = e.Return
		}
	}
	if out := r.SweepExpiredMail(); len(out) != 0 {
		t.Fatalf("a second sweep must not return again: %+v", out)
	}

	// The returned letter expires in turn without bouncing back.
	s, err := NewProfileWithClock(b, "Sender", 0, clock)
	if err != nil {
		t.Fatal(err)
	}
	s.Economy.Mails = nil
	if err := s.PushMail(ret); err != nil {
		t.Fatal(err)
	}
	now = now.Add(MailExpiry)
	back := s.SweepExpiredMail()
	if len(back) != 1 || back[0].Recipient != "" {
		t.Fatalf("an expired returned letter must be deleted, got %+v", back)
	}
}

// TestQueuedMailExpiresOnlyAfterItBecomesVisible keeps a settlement letter that waits in the mail queue behind a mailbox full of unclaimed attachments: it never expires while queued, and its 30 days start when it reaches the visible mailbox.
func TestQueuedMailExpiresOnlyAfterItBecomesVisible(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r, err := NewProfileWithClock(b, "Reader", 0, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	r.Economy.Mails = nil
	for i := range protocol.MaxMailItems {
		if err := r.PushMail(MailRecord{Sender: "系统", Subject: fmt.Sprintf("补发 %d", i), Items: []MailItem{{ItemID: "health-potion", Count: 1}}}); err != nil {
			t.Fatal(err)
		}
	}
	// The visible letters expire later than the queued one would if its clock had started at queue time.
	now = now.Add(time.Hour)
	r.PushSettlementMail(MailRecord{Sender: "拍卖行", Subject: "寄售成交", Gold: 30000})
	if len(r.Economy.MailOverflow) != 1 {
		t.Fatalf("the settlement letter must wait in the queue, overflow = %d", len(r.Economy.MailOverflow))
	}
	// 40 days on: the visible letters expired, the queued one must not have.
	now = now.Add(40 * 24 * time.Hour)
	out := r.SweepExpiredMail()
	for _, e := range out {
		if e.Letter.Gold == 30000 {
			t.Fatal("a queued letter the player never saw must not expire")
		}
	}
	var proceeds *MailRecord
	for i := range r.Economy.Mails {
		if r.Economy.Mails[i].Gold == 30000 {
			proceeds = &r.Economy.Mails[i]
		}
	}
	if proceeds == nil {
		t.Fatalf("the queued letter must move into the mailbox once room frees up: mails %d overflow %d", len(r.Economy.Mails), len(r.Economy.MailOverflow))
	}
	if !proceeds.ExpiresAt().Equal(now.Add(MailExpiry)) {
		t.Fatalf("the letter's expiry must start when it became visible: %v, want %v", proceeds.ExpiresAt(), now.Add(MailExpiry))
	}
}

func TestSnapshotV6MailMigratesToItems(t *testing.T) {
	p := newHardeningProfile(t, "Legacy")
	snap := p.Snapshot()
	snap.Version = 6
	snap.Economy.Mails = []MailRecord{{ID: 100, Sender: "Old", SenderName: "Old", ItemID: "mana-potion", ItemCount: 4, ItemBound: true}}
	mig, err := MigrateSnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	m := mig.Economy.Mails[0]
	if m.ItemID != "" || len(m.Items) != 1 || m.Items[0] != (MailItem{ItemID: "mana-potion", Count: 4, Bound: true}) {
		t.Fatalf("migrated letter = %+v", m)
	}
	if len(m.Attachments()) != 1 {
		t.Fatalf("migration must not duplicate the attachment: %+v", m.Attachments())
	}
}
