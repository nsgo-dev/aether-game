package sim

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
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
	pending map[string][]pendingLetter
	// offline holds the letters a background job is writing into offline characters' saves, per character key.
	offline map[string]*offlineMailJob
	// jobs counts running offline delivery jobs (see waitJobs).
	jobs sync.WaitGroup
	// paused counts PauseOfflineMail holds per character key; while one is held, offline letters for the character are parked instead of written into its save.
	paused map[string]int
	// parked holds the offline letters that arrived while their character was paused, delivered when the last pause ends.
	parked map[string][]parkedLetter
	// trash holds soft-deleted characters' saves (AttachCharacterTrash); a letter for a deleted but still restorable character is written into its deletion record so a restore brings it back. Nil when the store keeps no deleted characters.
	trash progression.CharacterTrash
}

// AttachCharacterTrash lets background mail deliveries reach soft-deleted characters: a letter (auction proceeds, a returned item, a refund) for a character whose save sits in t is written into that deletion record instead of being dropped as addressed to nobody, so restoring the character restores the letter. The account service must pause offline mail (PauseOfflineMail) around moving a save into or out of t.
func (h *LiveOpsHub) AttachCharacterTrash(t progression.CharacterTrash) {
	c := h.mail
	if c == nil {
		return
	}
	c.mu.Lock()
	c.trash = t
	c.mu.Unlock()
}

// parkedLetter is an offline letter waiting for its character's PauseOfflineMail to end.
type parkedLetter struct {
	name   string
	letter offlineLetter
	env    offlineMailEnv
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
	// clock is the server clock of the World that started the delivery (nil = wall clock); the offline profile stamps the letter's delivery and expiry on it.
	clock func() time.Time
}

type offlineLetter struct {
	mail        progression.MailRecord
	requireRoom bool
	// force delivers a settlement letter (whose value already moved) past the recipient's capped mail queue instead of failing it, like mailDelivery.force on the live path.
	force bool
	// sender names the character whose held snapshot (SaveQueue.Hold) the delivery is linked to, so both reach the store in one batch; empty for none.
	sender string
	// done receives the outcome on the job goroutine; it must not touch any World.
	done func(error)
}

// pendingLetter is a letter waiting in the courier for the World that owns its recipient.
type pendingLetter struct {
	mail progression.MailRecord
	// sender names the character whose snapshot holding the payment is held (SaveQueue.Hold) until the owning World links the recipient's snapshot with the letter to it; empty for none.
	sender string
	// holder is the save queue the sender's hold was taken on (every World on one database shares it).
	holder *progression.SaveQueue
	// done receives nil once the recipient's snapshot containing the letter is queued (or the outcome of the offline delivery the letter moved to when the owner gave up the character). It runs on whichever goroutine delivers and must not touch any World or Profile.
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
	// onOffline receives the result of a deferred delivery: an offline delivery (on the courier goroutine) or a letter queued for the World that owns the recipient (nil once that World queued the recipient's snapshot with it). It must not touch any World or Profile; when nil a failed letter is simply dropped.
	onOffline func(error)
}

func newMailCourier() *mailCourier {
	return &mailCourier{
		owners:  make(map[string]*World),
		pending: make(map[string][]pendingLetter),
		offline: make(map[string]*offlineMailJob),
		paused:  make(map[string]int),
		parked:  make(map[string][]parkedLetter),
	}
}

// PauseOfflineMail stops background mail deliveries from writing into offline character name's save until the returned resume runs: it waits for a delivery already writing to finish, and letters arriving meanwhile are parked and delivered (onto whatever save the character then has) by resume. Operator tools that rewrite an offline save (a backup restore) use it so a delivery cannot read the old save and queue it back over the rewrite. Pauses nest; resume is idempotent.
func (h *LiveOpsHub) PauseOfflineMail(name string) (resume func()) {
	c := h.mail
	key := mailKey(name)
	if c == nil || key == "" {
		return func() {}
	}
	c.mu.Lock()
	c.paused[key]++
	job := c.offline[key]
	c.mu.Unlock()
	if job != nil {
		<-job.done
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.paused[key]--; c.paused[key] > 0 {
				return
			}
			delete(c.paused, key)
			parked := c.parked[key]
			delete(c.parked, key)
			for _, p := range parked {
				c.enqueueOfflineLocked(key, p.name, p.letter, p.env)
			}
		})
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

// abandonMailPresence gives up ownership of name without saving, used when the profile failed to load or the join was cancelled. Queued letters move to a background offline delivery (which links any held sender), so neither the letters nor a paying sender's held snapshot wait in memory for a login that may never come; without a store they stay pending for the next successful login.
func (w *World) abandonMailPresence(name string) {
	c := w.courier()
	key := mailKey(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owners[key] != w {
		return
	}
	delete(c.owners, key)
	if w.saves == nil {
		return
	}
	for _, l := range c.pending[key] {
		// Pending letters were already accepted for delivery, so the offline job must not refuse them on a full mailbox.
		c.enqueueOfflineLocked(key, strings.TrimSpace(name), offlineLetter{mail: l.mail, sender: l.sender, force: true, done: l.done}, w.mailEnv())
	}
	delete(c.pending, key)
}

// releaseMailPresence hands any queued letters to p, saves p, and gives up ownership, all under the courier lock so no letter is lost between the final save and the next offline delivery. It reports whether it saved p, which it only does when this World owns p's mail.
func (w *World) releaseMailPresence(p *playerState) bool {
	if p == nil || p.isBot || p.profile == nil {
		return false
	}
	c := w.courier()
	key := mailKey(p.name)
	c.mu.Lock()
	if c.owners[key] != w {
		c.mu.Unlock()
		return false
	}
	// Letters that no longer fit the capped mail queue stay pending for the character's next login instead of being dropped.
	delivered, left := pushPending(p.profile, c.pending[key])
	c.pending[key] = releaseHolds(left)
	if len(c.pending[key]) == 0 {
		delete(c.pending, key)
	}
	// Queued (not written) under the lock: once ownership is released an offline delivery reads the save queue first (SaveQueue.Peek), so ordering holds without blocking the tick on the store.
	if !w.linkDelivered(p, delivered) {
		w.persistProfileNow(p)
	}
	delete(c.owners, key)
	c.mu.Unlock()
	reportDelivered(delivered)
	return true
}

// linkDelivered queues p's snapshot, which now holds delivered, in one group with the held snapshot of every paying sender among them (SaveQueue.Release), so payment and letter reach the store together. It reports whether it queued p; when no letter had a held sender it does nothing and the caller persists p.
func (w *World) linkDelivered(p *playerState, delivered []pendingLetter) bool {
	linked := false
	var snap progression.ProfileSnapshot
	for _, l := range delivered {
		if l.sender == "" || l.holder == nil {
			continue
		}
		if !linked {
			p.persistDirty = false
			p.persistUrgent = false
			snap = p.profile.Snapshot()
			linked = true
		}
		l.holder.Release(l.sender, snap)
	}
	return linked
}

// releaseHolds ends the sender hold of letters that stay queued because the recipient's capped mail queue is full, so a paying sender's saves are not blocked until the recipient makes room. It returns letters with their sender links cleared.
func releaseHolds(letters []pendingLetter) []pendingLetter {
	for i := range letters {
		if letters[i].sender != "" && letters[i].holder != nil {
			letters[i].holder.Release(letters[i].sender)
		}
		letters[i].sender = ""
		letters[i].holder = nil
	}
	return letters
}

// reportDelivered tells each delivered letter's callback that the recipient's snapshot holding it is queued.
func reportDelivered(delivered []pendingLetter) {
	for _, l := range delivered {
		if l.done != nil {
			l.done(nil)
		}
	}
}

// hasCallbacks reports whether any letter waits for a delivery callback, which needs the recipient's snapshot queued right away rather than on the next flush.
func hasCallbacks(letters []pendingLetter) bool {
	for _, l := range letters {
		if l.done != nil {
			return true
		}
	}
	return false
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
		mails []pendingLetter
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
		delivered, left := pushPending(d.p.profile, d.mails)
		if len(left) > 0 {
			// Re-queue what did not fit, ahead of anything that arrived meanwhile, so delivery order is kept.
			left = releaseHolds(left)
			key := mailKey(d.p.name)
			c.mu.Lock()
			c.pending[key] = append(left, c.pending[key]...)
			c.mu.Unlock()
		}
		if len(delivered) == 0 {
			continue
		}
		switch {
		case w.linkDelivered(d.p, delivered):
		case hasCallbacks(delivered):
			// A callback (an Auction House letter row) is settled once the snapshot with the letter is queued, so queue it now.
			w.persistProfileNow(d.p)
		default:
			w.persistProfileSoon(d.p)
		}
		reportDelivered(delivered)
		w.markProfileDirty(d.p.peerID, protocol.Noticef("收到 %d 封新邮件", len(delivered)))
	}
}

// pushPending delivers letters in order into prof and returns the ones it delivered and the ones that did not fit its capped mail queue.
func pushPending(prof *progression.Profile, letters []pendingLetter) (delivered, left []pendingLetter) {
	for i, l := range letters {
		if err := prof.PushMail(l.mail); err != nil {
			return letters[:i], letters[i:]
		}
	}
	return letters, nil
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
			c.pending[key] = append(c.pending[key], w.pendingFor(m, d, other))
			c.mu.Unlock()
			return d.onOffline != nil, nil
		}
		if d.sender != nil && d.sender != other {
			// Both sides are on this goroutine: queue them as one atomic group.
			w.persistProfilesAtomic(d.sender, other)
		} else {
			w.persistProfileSoon(other)
		}
		w.markProfileDirty(other.peerID, protocol.Noticef("收到一封新邮件：%s", m.Subject))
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
		c.pending[key] = append(c.pending[key], w.pendingFor(m, d, nil))
		return d.onOffline != nil, nil
	}
	if w.saves == nil {
		return false, errMailRecipientNotFound
	}
	letter := offlineLetter{mail: m, requireRoom: d.requireRoom, force: d.force, done: d.onOffline}
	if d.sender != nil && !d.sender.isBot && d.sender.profile != nil {
		// Hold the sender's snapshot that already contains the payment until the job links the recipient's new snapshot to it, so neither side reaches the store alone.
		letter.sender = d.sender.name
		w.saves.Hold(d.sender.name)
		w.persistProfileNow(d.sender)
	}
	c.enqueueOfflineLocked(key, strings.TrimSpace(recipient), letter, w.mailEnv())
	return true, nil
}

// pendingFor builds the courier queue entry of letter m routed with d. A paying sender's snapshot, which already holds the payment, is queued now but held (SaveQueue.Hold) until the World that owns the recipient links the recipient's snapshot with the letter to it, so a crash cannot persist the payment without the letter. recipient is the live recipient on this World, if any; a sender mailing itself needs no link.
func (w *World) pendingFor(m progression.MailRecord, d mailDelivery, recipient *playerState) pendingLetter {
	l := pendingLetter{mail: m, done: d.onOffline}
	if s := d.sender; s != nil && s != recipient && !s.isBot && s.profile != nil && w.saves != nil {
		l.sender, l.holder = s.name, w.saves
		w.saves.Hold(s.name)
		w.persistProfileNow(s)
	}
	return l
}

// enqueueOfflineLocked adds letter to key's background delivery, starting the job when none runs. The caller holds c.mu.
func (c *mailCourier) enqueueOfflineLocked(key, name string, letter offlineLetter, env offlineMailEnv) {
	if c.paused[key] > 0 {
		c.parked[key] = append(c.parked[key], parkedLetter{name: name, letter: letter, env: env})
		return
	}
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
	// deleted is the recipient's soft-deletion record when the letters go into it instead of a live save.
	var deleted *progression.DeletedCharacter
	c.mu.Lock()
	trash := c.trash
	c.mu.Unlock()
	snap, ok, err := job.env.saves.Peek(job.name)
	if err == nil && !ok && trash != nil {
		var d progression.DeletedCharacter
		d, ok, err = trash.TrashedCharacter(job.name)
		// A character deleted before it ever reached the store has no save to carry the letter; it stays addressed to nobody.
		ok = ok && d.HasSave
		if ok {
			snap, deleted = d.Snapshot, &d
		}
	}
	switch {
	case err != nil:
		fail(fmt.Errorf("读取收件人存档失败：%w", err))
	case !ok:
		fail(errMailRecipientNotFound)
	default:
		prof, err = progression.NewProfileWithClock(job.env.bundle, snap.Name, snap.Class, job.env.clock)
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
			case l.force:
				// A settlement letter is never refused for a full mailbox: its value already moved, and refusing it would refund one side while the other keeps the goods.
				prof.PushSettlementMail(l.mail)
				delivered = true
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
	if delivered && deleted != nil {
		// The deletion record is not in the save queue, so it cannot be linked to a sender's held snapshot: it is written first and the senders are released after, which at worst keeps a sender's payment unwritten (never a letter without its payment) if the process dies in between.
		deleted.Snapshot = recipientSnap
		if err := trash.TrashCharacter(*deleted); err != nil {
			for i := range results {
				if results[i] == nil {
					results[i] = fmt.Errorf("写入已删除角色存档失败：%w", err)
				}
			}
		}
		for _, l := range batch {
			if l.sender != "" {
				job.env.saves.Release(l.sender)
			}
		}
		for i, l := range batch {
			if l.done != nil {
				l.done(results[i])
			}
		}
		return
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

// returnLetterAttempts bounds how often returnLetter retries a refund whose offline delivery failed (for example a store read error) before it gives up and reports the loss through onFail.
const returnLetterAttempts = 3

// returnLetterRetryDelay is the wait before the first retry of a failed refund; each later retry doubles it.
var returnLetterRetryDelay = time.Second

// returnLetter routes a letter produced by a background job (a refund or a returned item) to character name without touching any World: into the pending queue of the World that owns it, or into a new offline delivery. Value already left its owner, so neither the pending queue's cap nor the recipient's mail queue cap applies. A failed offline delivery is retried (returnLetterAttempts in all) unless the character no longer exists; onFail, which must not touch any World, then receives the final error so the loss is never silent.
func (c *mailCourier) returnLetter(name string, m progression.MailRecord, env offlineMailEnv, onFail func(error)) {
	c.returnLetterTry(name, m, env, onFail, 1)
}

func (c *mailCourier) returnLetterTry(name string, m progression.MailRecord, env offlineMailEnv, onFail func(error), attempt int) {
	key := mailKey(name)
	if key == "" {
		if onFail != nil {
			onFail(errMailRecipientNotFound)
		}
		return
	}
	done := func(err error) {
		switch {
		case err == nil:
		case attempt < returnLetterAttempts && !errors.Is(err, errMailRecipientNotFound):
			// Tracked by jobs so shutdown (waitJobs) waits for the retry instead of losing the refund.
			c.jobs.Add(1)
			time.AfterFunc(returnLetterRetryDelay<<(attempt-1), func() {
				defer c.jobs.Done()
				c.returnLetterTry(name, m, env, onFail, attempt+1)
			})
		case onFail != nil:
			onFail(err)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, online := c.owners[key]; online {
		c.pending[key] = append(c.pending[key], pendingLetter{mail: m, done: done})
		return
	}
	c.enqueueOfflineLocked(key, name, offlineLetter{mail: m, force: true, done: done}, env)
}

// mailEnv returns the environment background deliveries started by w use.
func (w *World) mailEnv() offlineMailEnv {
	return offlineMailEnv{saves: w.saves, bundle: w.bundle, clock: w.clockFunc()}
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
