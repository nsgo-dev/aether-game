package sim

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// batchFailStore is a MemoryStore whose SaveBatch fails while failBatches > 0, and whose Load / Save / SaveBatch / DeleteSanction take delay.
type batchFailStore struct {
	*progression.MemoryStore
	mu          sync.Mutex
	failBatches int
	batches     int
	delay       time.Duration
}

func (s *batchFailStore) SaveBatch(snaps []progression.ProfileSnapshot) error {
	s.mu.Lock()
	s.batches++
	fail := s.failBatches > 0
	if fail {
		s.failBatches--
	}
	delay := s.delay
	s.mu.Unlock()
	time.Sleep(delay)
	if fail {
		return errors.New("injected failure on the second row")
	}
	return s.MemoryStore.SaveBatch(snaps)
}

func (s *batchFailStore) Save(snap progression.ProfileSnapshot) error {
	time.Sleep(s.getDelay())
	return s.MemoryStore.Save(snap)
}

func (s *batchFailStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	time.Sleep(s.getDelay())
	return s.MemoryStore.Load(name)
}

func (s *batchFailStore) DeleteSanction(target string, kind uint8) error {
	time.Sleep(s.getDelay())
	return s.MemoryStore.DeleteSanction(target, kind)
}

func (s *batchFailStore) getDelay() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.delay
}

func (s *batchFailStore) setFail(n int) {
	s.mu.Lock()
	s.failBatches = n
	s.mu.Unlock()
}

func storedGold(t *testing.T, st progression.Store, name string) int {
	t.Helper()
	snap, ok, err := st.Load(name)
	if err != nil || !ok {
		t.Fatalf("load %s: ok=%v err=%v", name, ok, err)
	}
	return snap.Gold
}

func TestPlayerTradeIsWrittenAtomically(t *testing.T) {
	st := &batchFailStore{MemoryStore: progression.NewMemoryStore()}
	w := newSharedWorld(t, 951, st, NewLiveOpsHub())
	if err := w.AddPlayer(1, "Alpha", 0); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(2, "Beta", 1); err != nil {
		t.Fatal(err)
	}
	a, b := w.players[1], w.players[2]
	a.profile.Gold, b.profile.Gold = 300, 100
	w.persistProfileNow(a)
	w.persistProfileNow(b)
	if err := w.FlushSaves(); err != nil {
		t.Fatal(err)
	}

	// Alpha requests, Beta accepts, Alpha offers 200 gold, both lock and confirm.
	w.handleTradeAction(a, protocol.TradeActOpenPartnerBase+uint8(len(CrossRealmTraders)))
	w.handleTradeAction(b, protocol.TradeActOpenPartnerBase+uint8(len(CrossRealmTraders)))
	w.handleTradeAction(a, protocol.TradeActAddGold200)
	w.handleTradeAction(a, protocol.TradeActLock)
	w.handleTradeAction(b, protocol.TradeActLock)
	st.setFail(1 << 30)
	w.handleTradeAction(a, protocol.TradeActConfirm)
	if a.profile.Gold != 100 || b.profile.Gold != 300 {
		t.Fatalf("trade did not run: alpha=%d beta=%d", a.profile.Gold, b.profile.Gold)
	}
	if err := w.saves.Flush(); err == nil {
		t.Fatal("the injected batch failure must be reported")
	}
	if storedGold(t, st.MemoryStore, "Alpha") != 300 || storedGold(t, st.MemoryStore, "Beta") != 100 {
		t.Fatal("a failed trade write must change neither character's save")
	}
	st.setFail(0)
	if err := w.saves.Flush(); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if storedGold(t, st.MemoryStore, "Alpha") != 100 || storedGold(t, st.MemoryStore, "Beta") != 300 {
		t.Fatal("the retried trade write must store both sides")
	}
}

func TestOfflineMailIsWrittenAtomicallyWithSender(t *testing.T) {
	st := &batchFailStore{MemoryStore: progression.NewMemoryStore()}
	w := newSharedWorld(t, 952, st, NewLiveOpsHub())
	if err := w.AddPlayer(2, "Reader", 1); err != nil {
		t.Fatal(err)
	}
	w.RemovePlayer(2)
	if err := w.AddPlayer(1, "Writer", 0); err != nil {
		t.Fatal(err)
	}
	sender := w.players[1]
	sender.profile.Gold = 500
	w.persistProfileNow(sender)
	if err := w.FlushSaves(); err != nil {
		t.Fatal(err)
	}
	st.setFail(1 << 30)
	w.HandleChat(1, protocol.ChatMessage{Text: "/mail Reader 100"})
	w.courier().waitJobs()
	if err := w.saves.Flush(); err == nil {
		t.Fatal("the injected batch failure must be reported")
	}
	if storedGold(t, st.MemoryStore, "Writer") != 500 {
		t.Fatal("a failed mail write must not persist the sender's payment alone")
	}
	if snap, _, _ := st.MemoryStore.Load("Reader"); hasMailFrom(snap, "Writer") {
		t.Fatal("a failed mail write must not persist the letter alone")
	}
	st.setFail(0)
	if err := w.saves.Flush(); err != nil {
		t.Fatalf("retry: %v", err)
	}
	snap, _, _ := st.MemoryStore.Load("Reader")
	if storedGold(t, st.MemoryStore, "Writer") != 500-100-progression.MailPostageGold || !hasMailFrom(snap, "Writer") {
		t.Fatal("the retried write must store the payment and the letter together")
	}
}

func hasMailFrom(snap progression.ProfileSnapshot, sender string) bool {
	for _, m := range snap.Economy.Mails {
		if m.SenderName == sender {
			return true
		}
	}
	return false
}

func TestOfflineMailAndSanctionPruneStayOffTheTick(t *testing.T) {
	st := &batchFailStore{MemoryStore: progression.NewMemoryStore()}
	hub := NewLiveOpsHub()
	now := time.Unix(1_750_000_000, 0)
	var clockMu sync.Mutex
	hub.SetClock(func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return now })
	if err := hub.AttachSanctionStore(st); err != nil {
		t.Fatal(err)
	}
	w := newSharedWorld(t, 953, st, hub)
	if err := w.AddPlayer(2, "FarAway", 1); err != nil {
		t.Fatal(err)
	}
	w.RemovePlayer(2)
	if err := w.AddPlayer(1, "Talker", 0); err != nil {
		t.Fatal(err)
	}
	w.players[1].profile.Gold = 500
	hub.MutePlayer("Talker", "test", 1)
	for range 3 {
		w.Step()
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatal(err)
	}
	clockMu.Lock()
	now = now.Add(2 * time.Minute)
	clockMu.Unlock()

	st.mu.Lock()
	st.delay = 300 * time.Millisecond
	st.mu.Unlock()
	tick := time.Second / DefaultTickRate
	start := time.Now()
	// The chat prunes the expired mute and the letter goes to an offline character: neither may touch the slow store on this goroutine.
	w.HandleChat(1, protocol.ChatMessage{Text: "hello"})
	w.HandleChat(1, protocol.ChatMessage{Text: "/mail FarAway 10"})
	w.Step()
	if took := time.Since(start); took > tick {
		t.Fatalf("World tick with offline mail and a sanction prune took %v, want under one tick (%v)", took, tick)
	}
	if _, muted := hub.IsMuted("Talker"); muted {
		t.Fatal("expired mute must be pruned")
	}
	w.courier().waitJobs()
	if err := hub.FlushSanctions(); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListSanctions(); len(list) != 0 {
		t.Fatalf("pruned mute must be deleted from the store in the background: %+v", list)
	}
	st.mu.Lock()
	st.delay = 0
	st.mu.Unlock()
	if err := w.FlushSaves(); err != nil {
		t.Fatal(err)
	}
	if snap, _, _ := st.MemoryStore.Load("FarAway"); !hasMailFrom(snap, "Talker") {
		t.Fatal("offline letter must be delivered by the background job")
	}
}

func TestLoginWaitsForOfflineMailDelivery(t *testing.T) {
	st := &batchFailStore{MemoryStore: progression.NewMemoryStore()}
	w := newSharedWorld(t, 954, st, NewLiveOpsHub())
	if err := w.AddPlayer(2, "Late", 1); err != nil {
		t.Fatal(err)
	}
	w.RemovePlayer(2)
	if err := w.AddPlayer(1, "Early", 0); err != nil {
		t.Fatal(err)
	}
	w.players[1].profile.Gold = 500
	if err := w.FlushSaves(); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	st.delay = 50 * time.Millisecond
	st.mu.Unlock()
	w.HandleChat(1, protocol.ChatMessage{Text: "/mail Late 10"})
	// Logging in while the background delivery runs must still see the letter.
	load := w.BeginProfileLoad("Late", 1)()
	if load.Err() != nil {
		t.Fatal(load.Err())
	}
	if err := w.AddLoadedPlayer(3, load, 0, protocol.DefaultAppearance(1)); err != nil {
		t.Fatal(err)
	}
	if !hasMailSubject(w.players[3].profile, fmt.Sprintf("来自 %s-%s 的信件", "Early", progression.LocalRealmName)) {
		t.Fatalf("login during an offline delivery lost the letter: %+v", w.players[3].profile.Economy.Mails)
	}
}

func TestTradeOpenNeedsConsentAndRefusesBusyTarget(t *testing.T) {
	w := newSharedWorld(t, 955, progression.NewMemoryStore(), NewLiveOpsHub())
	for i, name := range []string{"Ann", "Bob", "Cid"} {
		if err := w.AddPlayer(netplay.PeerID(i+1), name, 0); err != nil {
			t.Fatal(err)
		}
	}
	ann, bob, cid := w.players[1], w.players[2], w.players[3]
	peer := protocol.TradeActOpenPartnerBase + uint8(len(CrossRealmTraders))
	// Peer indices skip the acting player: for Ann, Bob is 0; for Bob, Ann is 0; for Cid, Bob is 1.
	w.handleTradeAction(ann, peer)
	if ann.trade == nil || !ann.trade.requested || ann.trade.active || bob.trade != nil {
		t.Fatalf("opening must only send a request: ann=%+v bob=%+v", ann.trade, bob.trade)
	}
	w.handleTradeAction(bob, peer)
	if ann.trade == nil || !ann.trade.active || bob.trade == nil || !bob.trade.active || ann.trade.partnerPeer != bob.peerID || bob.trade.partnerPeer != ann.peerID {
		t.Fatalf("accepting must open both sessions: ann=%+v bob=%+v", ann.trade, bob.trade)
	}
	w.handleTradeAction(ann, protocol.TradeActAddGold50)
	before := *bob.trade
	w.handleTradeAction(cid, peer+1)
	if cid.trade != nil {
		t.Fatalf("a request to a player mid-trade must be refused, cid=%+v", cid.trade)
	}
	if bob.trade == nil || bob.trade.partnerPeer != before.partnerPeer || bob.trade.partnerGold != before.partnerGold || !bob.trade.active {
		t.Fatalf("the busy target's session must stay unchanged: before=%+v after=%+v", before, bob.trade)
	}
}

func TestMailActionsAddressLettersByIDAndCODNeedsExplicitPay(t *testing.T) {
	w := newSharedWorld(t, 956, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "Mailer", 0); err != nil {
		t.Fatal(err)
	}
	p := w.players[1]
	prof := p.profile
	prof.Economy.Mails = nil
	prof.Gold = 1000
	econ := func(arg uint8, ref uint16) {
		w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: arg, Ref: ref})
	}
	if err := prof.PushMail(progression.MailRecord{Sender: "NPC", Subject: "gold", Gold: 10}); err != nil {
		t.Fatal(err)
	}
	if err := prof.PushMail(progression.MailRecord{Sender: "NPC", Subject: "cod", ItemID: "health-potion", ItemCount: 1, CODGold: 40}); err != nil {
		t.Fatal(err)
	}
	for _, m := range prof.Economy.Mails {
		if m.ID == 0 {
			t.Fatalf("every letter needs a non-zero ID: %+v", prof.Economy.Mails)
		}
	}
	// Newest first: [cod, gold].
	goldID, codID := prof.Economy.Mails[1].ID, prof.Economy.Mails[0].ID

	// Deleting a letter with unclaimed attachments is refused.
	econ(protocol.EconActDeleteMailBase, goldID)
	if prof.MailIndexByID(goldID) < 0 {
		t.Fatal("deleting a letter with an unclaimed attachment must be refused")
	}

	// A new letter arrives in between: the ID still addresses the intended letter, not whatever moved to the old index.
	if err := prof.PushMail(progression.MailRecord{Sender: "NPC", Subject: "newer", Crystals: 5}); err != nil {
		t.Fatal(err)
	}
	econ(protocol.EconActClaimMailBase+1, goldID)
	if m := prof.Economy.Mails[prof.MailIndexByID(goldID)]; !m.Claimed {
		t.Fatalf("claim by ID must hit the gold letter: %+v", prof.Economy.Mails)
	}
	if newer := prof.Economy.Mails[0]; newer.Claimed {
		t.Fatal("claim by ID must not touch the letter now at the old index")
	}
	econ(protocol.EconActDeleteMailBase+0, goldID)
	if prof.MailIndexByID(goldID) >= 0 {
		t.Fatal("delete by ID must remove the claimed gold letter")
	}
	econ(protocol.EconActDeleteMailBase, goldID)
	if len(prof.Economy.Mails) != 2 {
		t.Fatalf("an action addressed to a missing letter must be refused, mails=%+v", prof.Economy.Mails)
	}

	// A plain claim never pays COD; the explicit pay action does.
	gold := prof.Gold
	econ(protocol.EconActClaimMailBase, codID)
	if prof.Gold != gold || prof.Economy.Mails[prof.MailIndexByID(codID)].Claimed {
		t.Fatal("a plain claim must not charge a COD letter")
	}
	econ(protocol.EconActPayCODMailBase, codID)
	if prof.Gold != gold-40 || !prof.Economy.Mails[prof.MailIndexByID(codID)].Claimed {
		t.Fatalf("explicit pay must charge the COD and claim: gold %d->%d", gold, prof.Gold)
	}
}
