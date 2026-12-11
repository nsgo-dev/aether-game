package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func hasMailSubject(p *progression.Profile, subject string) bool {
	for _, m := range p.Economy.Mails {
		if m.Subject == subject {
			return true
		}
	}
	for _, m := range p.Economy.MailOverflow {
		if m.Subject == subject {
			return true
		}
	}
	return false
}

// TestMailRecipientKeyIsCanonical routes a letter addressed with a differently normalized (NFD, lower case) spelling, or with the local realm suffix the mail UI shows, to the online character in another room.
func TestMailRecipientKeyIsCanonical(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	home := newSharedWorld(t, 871, store, hub)
	other := newSharedWorld(t, 872, store, hub)
	// nfc spells the name with U+00EB, nfd the address with "e" + U+0308; an editor that renormalizes this file would make the test vacuous, so the check below guards it.
	const nfc = "Zoë"
	const nfd = "zoë"
	if len(nfc) != 4 || len(nfd) != 5 {
		t.Fatal("test spellings were renormalized")
	}
	if err := home.AddPlayer(1, nfc, 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	for i, addr := range []string{nfd, nfc + "-" + progression.LocalRealmName} {
		subject := "letter " + string(rune('A'+i))
		if err := other.deliverMail(addr, progression.MailRecord{Sender: "system", Subject: subject}, false); err != nil {
			t.Fatalf("deliverMail(%q): %v", addr, err)
		}
		c := other.courier()
		c.mu.Lock()
		queued := len(c.pending[mailKey(nfc)])
		c.mu.Unlock()
		if queued != 1 {
			t.Fatalf("letter to %q must wait in the owner's pending queue, queued=%d", addr, queued)
		}
		home.deliverPendingMail()
		if !hasMailSubject(home.players[1].profile, subject) {
			t.Fatalf("letter to %q never reached the online character", addr)
		}
	}
}

// TestMailToLocalRealmSuffixReachesLiveCharacter delivers "Name-<local realm>" to the character Name in the same room.
func TestMailToLocalRealmSuffixReachesLiveCharacter(t *testing.T) {
	store := progression.NewMemoryStore()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 873, store, hub)
	if err := w.AddPlayer(1, "Sender", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.AddPlayer(2, "Name", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	sender := w.players[1].profile
	sender.Gold = 100
	m, err := sender.SendMail("Name-"+progression.LocalRealmName, 10, -1, 0)
	if err != nil {
		t.Fatalf("SendMail: %v", err)
	}
	if err := w.deliverMail("Name-"+progression.LocalRealmName, m, true); err != nil {
		t.Fatalf("deliverMail: %v", err)
	}
	if !hasMailSubject(w.players[2].profile, m.Subject) {
		t.Fatal("letter to Name-<local realm> must reach Name")
	}
}
