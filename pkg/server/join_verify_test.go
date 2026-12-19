package server_test

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// blockingVerifier blocks AuthVerify for name until released, then returns the configured verdict.
type blockingVerifier struct {
	name    string
	started atomic.Int64
	release chan struct{}
	once    sync.Once
	fail    atomic.Bool
}

func newBlockingVerifier(name string) *blockingVerifier {
	return &blockingVerifier{name: name, release: make(chan struct{})}
}

func (b *blockingVerifier) verify(name, _ string) error {
	if name == b.name {
		b.started.Add(1)
		<-b.release
		if b.fail.Load() {
			return errors.New("character not owned by token account")
		}
	}
	return nil
}

func (b *blockingVerifier) unblock() { b.once.Do(func() { close(b.release) }) }

func sendJoin(t *testing.T, tr netplay.Transport, serverPeer netplay.PeerID, room, name string) {
	t.Helper()
	if err := tr.Send(serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeJoin(protocol.Join{Room: room, Name: name})); err != nil {
		t.Fatalf("send join: %v", err)
	}
}

// The name lock is reserved before the first Join's ownership check starts, so the account service's delete (which refuses while the name is held) cannot run between the check and the admit; a failed verification frees the name again.
func TestFirstJoinReservesNameDuringVerification(t *testing.T) {
	v := newBlockingVerifier("Amber")
	defer v.unblock()
	locks := server.NewNameLocks()
	_, lb := startTestServer(t, server.Config{AuthVerify: v.verify, NameLocks: locks, EmptyTimeout: time.Hour})
	tr := lb.Dial()
	sendJoin(t, tr, lb.LocalID(), "amber-room", "Amber")
	waitUntil(t, "verification started", func() bool { return v.started.Load() == 1 })
	if !locks.Held("Amber") {
		t.Fatal("the name must be held while its join verification runs, so a concurrent delete refuses")
	}
	// A second connection for the same name is refused at once, without another verification.
	if _, rej := awaitAfterJoin(t, lb, "amber-room", "Amber"); rej == nil || rej.Code != protocol.JoinRejectNameOnline {
		t.Fatalf("a second join while the first is verified = %+v, want NameOnline", rej)
	}
	if n := v.started.Load(); n != 1 {
		t.Fatalf("the refused join started a verification (%d runs)", n)
	}
	v.fail.Store(true)
	v.unblock()
	if _, rej := awaitJoinReply(t, tr, "amber-room"); rej == nil {
		t.Fatal("the failed verification must be rejected")
	}
	waitUntil(t, "the reserved name to be released", func() bool { return !locks.Held("Amber") })
}

func awaitAfterJoin(t *testing.T, lb *server.LoopbackTransport, room, name string) (protocol.Welcome, *protocol.JoinReject) {
	t.Helper()
	tr := lb.Dial()
	sendJoin(t, tr, lb.LocalID(), room, name)
	return awaitJoinReply(t, tr, room)
}

// A ban issued while a first Join is being verified refuses the join: the kick found no seated peer, so the admit must check the ban again.
func TestBanDuringJoinVerificationRefusesJoin(t *testing.T) {
	v := newBlockingVerifier("Amber")
	defer v.unblock()
	ops := sim.NewLiveOpsHub()
	_, lb := startTestServer(t, server.Config{AuthVerify: v.verify, Ops: ops, EmptyTimeout: time.Hour})
	tr := lb.Dial()
	sendJoin(t, tr, lb.LocalID(), "amber-room", "Amber")
	waitUntil(t, "verification started", func() bool { return v.started.Load() == 1 })
	ops.BanPlayer("Amber", "外挂", 0)
	v.unblock()
	_, rej := awaitJoinReply(t, tr, "amber-room")
	if rej == nil || !strings.Contains(rej.Reason, "封禁") {
		t.Fatalf("a ban issued during verification must refuse the join, got %+v", rej)
	}
}

// Verifications in flight are capped across connections, and one that outlives AuthVerifyTimeout is rejected and frees its name.
func TestJoinVerificationCapAndTimeout(t *testing.T) {
	v := newBlockingVerifier("Slow")
	defer v.unblock()
	locks := server.NewNameLocks()
	_, lb := startTestServer(t, server.Config{AuthVerify: v.verify, NameLocks: locks, MaxAuthPending: 1, AuthVerifyTimeout: 300 * time.Millisecond, EmptyTimeout: time.Hour})
	slow := lb.Dial()
	sendJoin(t, slow, lb.LocalID(), "slow-room", "Slow")
	waitUntil(t, "verification started", func() bool { return v.started.Load() == 1 })
	if _, rej := awaitAfterJoin(t, lb, "other-room", "Other"); rej == nil || rej.Code != protocol.JoinRejectRateLimited {
		t.Fatalf("a join past the verification cap = %+v, want RateLimited", rej)
	}
	if _, rej := awaitJoinReply(t, slow, "slow-room"); rej == nil {
		t.Fatal("a verification past the timeout must be rejected")
	}
	if locks.Held("Slow") {
		t.Fatal("a timed-out verification must free the reserved name")
	}
	// The hung verifier still holds the only slot until it returns.
	v.unblock()
	waitUntil(t, "the slot to free up", func() bool {
		_, rej := awaitAfterJoin(t, lb, "other-room", "Other")
		return rej == nil
	})
}
