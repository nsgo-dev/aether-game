package sim

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

var (
	// errMailRecipientNotFound reports a recipient with no live profile and no saved character.
	errMailRecipientNotFound = errors.New("收件人不存在")
	// errMailboxFull reports a player letter refused because the recipient's mailbox is full of unclaimed attachments.
	errMailboxFull = errors.New("对方邮箱已满")
)

// mailCourier routes letters between characters across every room that shares one LiveOpsHub and Store.
//
// Each live character is owned by exactly one World, which is the only goroutine allowed to touch its Profile. A letter for a character owned by another World is queued here and handed over by that World on its next Step. A letter for an offline character is written straight into its saved snapshot (Load, PushMail, Save) while holding mu; Worlds claim ownership under the same mutex before loading a profile and release it only after their final save, so an offline write can never race with a login or be overwritten by a live profile.
type mailCourier struct {
	mu      sync.Mutex
	owners  map[string]*World
	pending map[string][]progression.MailRecord
}

func newMailCourier() *mailCourier {
	return &mailCourier{
		owners:  make(map[string]*World),
		pending: make(map[string][]progression.MailRecord),
	}
}

// mailKey is the courier's key of a character: its canonical name, the same key the Store, the SocialHub and the name locks use, so differently normalized spellings (case, width, NFC/NFD) of one name reach the same mailbox.
func mailKey(name string) string { return progression.CanonicalName(name) }

// courier returns the server-shared mail courier attached to w's LiveOpsHub.
func (w *World) courier() *mailCourier {
	return w.ensureOpsHub().mail
}

// claimMailPresence marks w as the owner of character name. It must run before the profile is loaded from the Store.
func (w *World) claimMailPresence(name string) {
	c := w.courier()
	c.mu.Lock()
	c.owners[mailKey(name)] = w
	c.mu.Unlock()
}

// abandonMailPresence gives up ownership of name without saving, used when the profile failed to load. Queued letters stay pending for the next successful login.
func (w *World) abandonMailPresence(name string) {
	c := w.courier()
	key := mailKey(name)
	c.mu.Lock()
	if c.owners[key] == w {
		delete(c.owners, key)
	}
	c.mu.Unlock()
}

// releaseMailPresence hands any queued letters to p, saves p, and gives up ownership, all under the courier lock so no letter is lost between the final save and the next offline delivery. It reports whether it saved p, which it only does when this World owns p's mail.
func (w *World) releaseMailPresence(p *playerState) bool {
	if p == nil || p.isBot || p.profile == nil {
		return false
	}
	c := w.courier()
	key := mailKey(p.name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owners[key] != w {
		return false
	}
	// Letters that no longer fit the capped mail queue stay pending for the character's next login instead of being dropped.
	c.pending[key] = pushMails(p.profile, c.pending[key])
	if len(c.pending[key]) == 0 {
		delete(c.pending, key)
	}
	// Queued (not written) under the lock: once ownership is released an offline delivery's store.Load writes this snapshot first, so ordering holds without blocking the tick on the store.
	w.persistProfileNow(p)
	delete(c.owners, key)
	return true
}

// deliverPendingMail moves letters queued by other rooms into the profiles this World owns.
func (w *World) deliverPendingMail() {
	c := w.courier()
	c.mu.Lock()
	if len(c.pending) == 0 {
		c.mu.Unlock()
		return
	}
	type delivery struct {
		p     *playerState
		mails []progression.MailRecord
	}
	var ready []delivery
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		key := mailKey(p.name)
		if mails := c.pending[key]; len(mails) > 0 && c.owners[key] == w {
			ready = append(ready, delivery{p: p, mails: mails})
			delete(c.pending, key)
		}
	}
	c.mu.Unlock()
	for _, d := range ready {
		left := pushMails(d.p.profile, d.mails)
		delivered := len(d.mails) - len(left)
		if len(left) > 0 {
			// Re-queue what did not fit, ahead of anything that arrived meanwhile, so delivery order is kept.
			key := mailKey(d.p.name)
			c.mu.Lock()
			c.pending[key] = append(left, c.pending[key]...)
			c.mu.Unlock()
		}
		if delivered == 0 {
			continue
		}
		w.persistProfileSoon(d.p)
		w.markProfileDirty(d.p.peerID, fmt.Sprintf("收到 %d 封新邮件", delivered))
	}
}

// pushMails delivers mails in order into prof and returns the ones that did not fit its capped mail queue.
func pushMails(prof *progression.Profile, mails []progression.MailRecord) []progression.MailRecord {
	for i, m := range mails {
		if err := prof.PushMail(m); err != nil {
			return mails[i:]
		}
	}
	return nil
}

// deliverMail delivers letter m to character recipient wherever it is: directly into a live profile in this room, queued for the room that owns it, or written into its saved snapshot when offline. With requireRoom (player-to-player mail) a recipient whose mailbox is full is refused with errMailboxFull where that can be checked synchronously. Any letter, system mail included, is refused with errMailboxFull when the recipient's capped mail queue (progression.MaxMailOverflow) or the cross-room pending queue is full. It returns errMailRecipientNotFound when no such character exists.
func (w *World) deliverMail(recipient string, m progression.MailRecord, requireRoom bool) error {
	// The mail UI shows local characters as "Name-<LocalRealmName>"; that address means the local character Name.
	recipient = progression.StripLocalRealm(recipient)
	key := mailKey(recipient)
	if key == "" {
		return errMailRecipientNotFound
	}
	for _, id := range w.sortedPeerIDs() {
		other := w.players[id]
		if other == nil || other.isBot || other.profile == nil || mailKey(other.name) != key {
			continue
		}
		if requireRoom && !other.profile.CanReceivePlayerMail() {
			return errMailboxFull
		}
		if err := other.profile.PushMail(m); err != nil {
			return errMailboxFull
		}
		w.persistProfileSoon(other)
		w.markProfileDirty(other.peerID, "收到一封新邮件："+m.Subject)
		return nil
	}

	c := w.courier()
	c.mu.Lock()
	defer c.mu.Unlock()
	// owner == w here means this World claimed the character but is still loading it off its goroutine (BeginProfileLoad); the letter waits in the queue like one for another room, because an offline Load/Save now could race that load and be overwritten.
	if _, online := c.owners[key]; online {
		// The cross-room queue is bounded like the profile's own MailOverflow, so a flood of letters to a busy recipient is refused (and refunded by the caller) instead of growing without limit.
		if len(c.pending[key]) >= progression.MaxMailOverflow {
			return errMailboxFull
		}
		c.pending[key] = append(c.pending[key], m)
		return nil
	}
	if w.store == nil {
		return errMailRecipientNotFound
	}
	snap, ok, err := w.store.Load(strings.TrimSpace(recipient))
	if err != nil {
		return fmt.Errorf("读取收件人存档失败：%w", err)
	}
	if !ok {
		return errMailRecipientNotFound
	}
	prof, err := progression.NewProfile(w.bundle, snap.Name, snap.Class)
	if err != nil {
		return fmt.Errorf("加载收件人存档失败：%w", err)
	}
	if err := prof.Restore(snap); err != nil {
		return fmt.Errorf("加载收件人存档失败：%w", err)
	}
	if requireRoom && !prof.CanReceivePlayerMail() {
		return errMailboxFull
	}
	if err := prof.PushMail(m); err != nil {
		return errMailboxFull
	}
	if err := w.store.Save(prof.Snapshot()); err != nil {
		return fmt.Errorf("写入收件人存档失败：%w", err)
	}
	return nil
}
