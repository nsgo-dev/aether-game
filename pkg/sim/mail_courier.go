package sim

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/nsgo-dev/aether-game/data"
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
// Each live character is owned by exactly one World, which is the only goroutine allowed to touch its Profile. A letter for a character owned by another World is queued here and handed over by that World on its next Step. A letter for an offline character is handed to a background job that loads its save, adds the letter and queues the new snapshot (never on a World goroutine, so a slow store cannot stall a tick). While such a job runs the character is marked in-flight: a login claims ownership under mu and then waits for the job (waitOffline) before loading, so the letter either lands in the snapshot the login reads or, once ownership is claimed, goes to the pending queue instead.
type mailCourier struct {
	mu      sync.Mutex
	owners  map[string]*World
	pending map[string][]progression.MailRecord
	// offline holds the letters a background job is writing into offline characters' saves, per character key.
	offline map[string]*offlineMailJob
	// jobs counts running offline delivery jobs (see waitJobs).
	jobs sync.WaitGroup
}

// offlineMailJob is the queue of one offline character's background delivery; done closes when the job finished and queued the character's new snapshot.
type offlineMailJob struct {
	name    string
	letters []offlineLetter
	done    chan struct{}
	env     offlineMailEnv
}

// offlineMailEnv is what a background delivery needs from the World that started it; every World sharing the courier shares the same save queue and data bundle.
type offlineMailEnv struct {
	saves  *progression.SaveQueue
	bundle *data.Bundle
}

type offlineLetter struct {
	mail        progression.MailRecord
	requireRoom bool
	// sender names the character whose held snapshot (SaveQueue.Hold) the delivery is linked to, so both reach the store in one batch; empty for none.
	sender string
	// done receives the outcome on the job goroutine; it must not touch any World.
	done func(error)
}

// mailDelivery describes how deliverMailWith routes one letter.
type mailDelivery struct {
	// requireRoom refuses a player letter when the recipient's mailbox is full of unclaimed attachments.
	requireRoom bool
	// sender is the live character on this World whose change pays for the letter (postage and attachments, COD proceeds). Its snapshot, which must already contain that change, is written atomically with the recipient's when both are known on this goroutine or through SaveQueue.Hold/Release for an offline recipient.
	sender *playerState
	// force skips the cross-room pending queue's cap, for settlement letters whose value already moved (COD proceeds, returned COD items).
	force bool
	// onOffline receives the result of a deferred offline delivery on the courier goroutine. It must not touch any World or Profile; when nil a failed letter is simply dropped.
	onOffline func(error)
}

func newMailCourier() *mailCourier {
	return &mailCourier{
		owners:  make(map[string]*World),
		pending: make(map[string][]progression.MailRecord),
		offline: make(map[string]*offlineMailJob),
	}
}

// mailKey is the courier's key of a character: its canonical name, the same key the Store, the SocialHub and the name locks use, so differently normalized spellings (case, width, NFC/NFD) of one name reach the same mailbox.
func mailKey(name string) string { return progression.CanonicalName(name) }

// courier returns the server-shared mail courier attached to w's LiveOpsHub.
func (w *World) courier() *mailCourier {
	return w.ensureOpsHub().mail
}

// claimMailPresence marks w as the owner of character name. It must run before the profile is loaded from the Store, and the load must call waitOffline first.
func (w *World) claimMailPresence(name string) {
	c := w.courier()
	c.mu.Lock()
	c.owners[mailKey(name)] = w
	c.mu.Unlock()
}

// waitOffline blocks until no background job is writing letters into name's save. Call it after claimMailPresence and before loading the profile: once ownership is claimed no new offline job can start for name, so this only waits for one that started before.
func (c *mailCourier) waitOffline(name string) {
	c.mu.Lock()
	job := c.offline[mailKey(name)]
	c.mu.Unlock()
	if job != nil {
		<-job.done
	}
}

// waitJobs blocks until every offline delivery job has finished.
func (c *mailCourier) waitJobs() {
	c.jobs.Wait()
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
	// Queued (not written) under the lock: once ownership is released an offline delivery reads the save queue first (SaveQueue.Peek), so ordering holds without blocking the tick on the store.
	w.persistProfileNow(p)
	delete(c.owners, key)
	return true
}

// deliverPendingMail moves letters queued by other rooms (and refunds from offline deliveries) into the profiles this World owns.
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

// deliverMail is deliverMailWith without a paying sender or an offline callback.
func (w *World) deliverMail(recipient string, m progression.MailRecord, requireRoom bool) error {
	return w.deliverMailWith(recipient, m, mailDelivery{requireRoom: requireRoom})
}

// deliverMailWith delivers letter m to character recipient wherever it is: directly into a live profile in this room, queued for the room that owns it, or handed to a background job that writes it into the offline character's save. It returns nil once the letter is delivered or accepted for delivery; the outcome of an offline delivery arrives later through d.onOffline. With d.requireRoom (player-to-player mail) a recipient whose mailbox is full is refused with errMailboxFull. Any letter, system mail included, is refused with errMailboxFull when the recipient's capped mail queue (progression.MaxMailOverflow) or the cross-room pending queue is full. It returns errMailRecipientNotFound right away only when the name is empty or there is no store to look the character up in.
func (w *World) deliverMailWith(recipient string, m progression.MailRecord, d mailDelivery) error {
	_, err := w.routeMail(recipient, m, d)
	return err
}

// routeMail is deliverMailWith that also reports whether the letter went to a background offline delivery, whose result arrives through d.onOffline instead.
func (w *World) routeMail(recipient string, m progression.MailRecord, d mailDelivery) (deferred bool, err error) {
	// The mail UI shows local characters as "Name-<LocalRealmName>"; that address means the local character Name.
	recipient = progression.StripLocalRealm(recipient)
	key := mailKey(recipient)
	if key == "" {
		return false, errMailRecipientNotFound
	}
	for _, id := range w.sortedPeerIDs() {
		other := w.players[id]
		if other == nil || other.isBot || other.profile == nil || mailKey(other.name) != key {
			continue
		}
		if d.requireRoom && !other.profile.CanReceivePlayerMail() {
			return false, errMailboxFull
		}
		if err := other.profile.PushMail(m); err != nil {
			if !d.force {
				return false, errMailboxFull
			}
			// A settlement letter is never refused: it waits in the courier queue until the mail queue has room.
			c := w.courier()
			c.mu.Lock()
			c.pending[key] = append(c.pending[key], m)
			c.mu.Unlock()
			return false, nil
		}
		if d.sender != nil && d.sender != other {
			// Both sides are on this goroutine: queue them as one atomic group.
			w.persistProfilesAtomic(d.sender, other)
		} else {
			w.persistProfileSoon(other)
		}
		w.markProfileDirty(other.peerID, "收到一封新邮件："+m.Subject)
		return false, nil
	}

	c := w.courier()
	c.mu.Lock()
	defer c.mu.Unlock()
	// owner == w here means this World claimed the character but is still loading it off its goroutine (BeginProfileLoad); the letter waits in the queue like one for another room, because an offline write now could race that load and be overwritten.
	if _, online := c.owners[key]; online {
		// The cross-room queue is bounded like the profile's own MailOverflow, so a flood of letters to a busy recipient is refused (and refunded by the caller) instead of growing without limit.
		if !d.force && len(c.pending[key]) >= progression.MaxMailOverflow {
			return false, errMailboxFull
		}
		c.pending[key] = append(c.pending[key], m)
		return false, nil
	}
	if w.saves == nil {
		return false, errMailRecipientNotFound
	}
	letter := offlineLetter{mail: m, requireRoom: d.requireRoom, done: d.onOffline}
	if d.sender != nil && !d.sender.isBot && d.sender.profile != nil {
		// Hold the sender's snapshot that already contains the payment until the job links the recipient's new snapshot to it, so neither side reaches the store alone.
		letter.sender = d.sender.name
		w.saves.Hold(d.sender.name)
		w.persistProfileNow(d.sender)
	}
	c.enqueueOfflineLocked(key, strings.TrimSpace(recipient), letter, w.mailEnv())
	return true, nil
}

// enqueueOfflineLocked adds letter to key's background delivery, starting the job when none runs. The caller holds c.mu.
func (c *mailCourier) enqueueOfflineLocked(key, name string, letter offlineLetter, env offlineMailEnv) {
	job := c.offline[key]
	if job == nil {
		job = &offlineMailJob{name: name, done: make(chan struct{}), env: env}
		c.offline[key] = job
		c.jobs.Add(1)
		go c.runOffline(key, job)
	}
	job.letters = append(job.letters, letter)
}

// runOffline drains key's offline letters in batches until none are left, then marks the character as no longer in flight.
func (c *mailCourier) runOffline(key string, job *offlineMailJob) {
	defer c.jobs.Done()
	for {
		c.mu.Lock()
		batch := job.letters
		job.letters = nil
		if len(batch) == 0 {
			delete(c.offline, key)
			close(job.done)
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		c.deliverOffline(job, batch)
	}
}

// deliverOffline writes batch into the offline character's save: it reads the newest snapshot (queued or stored), adds the letters that fit, and queues the new snapshot linked to each paying sender's held snapshot. Results go to each letter's done callback after the snapshot is queued.
func (c *mailCourier) deliverOffline(job *offlineMailJob, batch []offlineLetter) {
	results := make([]error, len(batch))
	fail := func(err error) {
		for i := range results {
			results[i] = err
		}
	}
	var prof *progression.Profile
	snap, ok, err := job.env.saves.Peek(job.name)
	switch {
	case err != nil:
		fail(fmt.Errorf("读取收件人存档失败：%w", err))
	case !ok:
		fail(errMailRecipientNotFound)
	default:
		prof, err = progression.NewProfile(job.env.bundle, snap.Name, snap.Class)
		if err == nil {
			err = prof.Restore(snap)
		}
		if err != nil {
			prof = nil
			fail(fmt.Errorf("加载收件人存档失败：%w", err))
		}
	}
	delivered := false
	if prof != nil {
		for i, l := range batch {
			switch {
			case l.requireRoom && !prof.CanReceivePlayerMail():
				results[i] = errMailboxFull
			case prof.PushMail(l.mail) != nil:
				results[i] = errMailboxFull
			default:
				delivered = true
			}
		}
	}
	linked := false
	var recipientSnap progression.ProfileSnapshot
	if delivered {
		recipientSnap = prof.Snapshot()
	}
	for i, l := range batch {
		if l.sender == "" {
			continue
		}
		if results[i] == nil {
			job.env.saves.Release(l.sender, recipientSnap)
			linked = true
		} else {
			job.env.saves.Release(l.sender)
		}
	}
	if delivered && !linked {
		job.env.saves.Enqueue(recipientSnap)
	}
	for i, l := range batch {
		if l.done != nil {
			l.done(results[i])
		}
	}
}

// returnLetter routes a letter produced by a background job (a refund or a returned item) to character name without touching any World: into the pending queue of the World that owns it, or into a new offline delivery. Value already left its owner, so the pending queue's cap does not apply.
func (c *mailCourier) returnLetter(name string, m progression.MailRecord, env offlineMailEnv, onFail func(error)) {
	key := mailKey(name)
	if key == "" {
		if onFail != nil {
			onFail(errMailRecipientNotFound)
		}
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, online := c.owners[key]; online {
		c.pending[key] = append(c.pending[key], m)
		return
	}
	c.enqueueOfflineLocked(key, name, offlineLetter{mail: m, done: onFail}, env)
}

// mailEnv returns the environment background deliveries started by w use.
func (w *World) mailEnv() offlineMailEnv {
	return offlineMailEnv{saves: w.saves, bundle: w.bundle}
}

// persistProfilesAtomic queues the snapshots of characters whose change moved value between them as one group, so the store writes all of them or none (progression.SaveQueue.EnqueueGroup).
func (w *World) persistProfilesAtomic(ps ...*playerState) {
	if w.saves == nil {
		return
	}
	snaps := make([]progression.ProfileSnapshot, 0, len(ps))
	for _, p := range ps {
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		p.persistDirty = false
		p.persistUrgent = false
		snaps = append(snaps, p.profile.Snapshot())
	}
	w.saves.EnqueueGroup(snaps...)
}
