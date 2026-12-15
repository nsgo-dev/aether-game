package server_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// enemyDamaged reports whether a dungeon snapshot shows combat damage: on the boss, on a living add, or credited to a player for an add it already killed (a wing run opens on a trash pack while the boss waits sealed, and a strong opener can one-shot a trash add).
func enemyDamaged(s protocol.Snapshot) bool {
	if s.Boss.HP < s.Boss.MaxHP {
		return true
	}
	for _, a := range s.Adds {
		if a.HP < a.MaxHP {
			return true
		}
	}
	for _, p := range s.Players {
		if p.DamageDone > 0 {
			return true
		}
	}
	return false
}

// queueView returns the instance queue trailer of s's latest profile update.
func queueView(s *client.Session) (protocol.InstanceQueueView, protocol.ProfileUpdate, bool) {
	prof, ok := s.Profile()
	if !ok {
		return protocol.InstanceQueueView{}, prof, false
	}
	raw, ok := protocol.ExtGet(prof.Ext, protocol.ExtTagInstanceQueue)
	if !ok {
		return protocol.InstanceQueueView{}, prof, false
	}
	v, err := protocol.DecodeInstanceQueue(raw)
	return v, prof, err == nil
}

// enterInstance sends s's player into a Normal dungeon instance and waits until it is seated there; it returns the instance room.
func enterInstance(t *testing.T, s *client.Session, hub uint64, all ...*client.Session) uint64 {
	t.Helper()
	if err := s.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	var instance uint64
	stepUntil(t, "player seated in its instance", func() bool {
		z, _, ok := snapZone(s)
		instance = s.RoomID()
		return ok && instance != hub && z == protocol.ZoneDungeon
	}, all...)
	return instance
}

// With -max-instance-rooms reached, a party entering a dungeon is not refused: it stays queued in the hub with an "instances full" reason and its position, and moves into an instance as soon as one ends.
func TestInstanceRoomCapQueuesPartyWithReasonUntilARoomFrees(t *testing.T) {
	clock := newTestClock()
	srv, lb := startTestServer(t, server.Config{MaxInstanceRooms: 1, EmptyTimeout: time.Hour, Now: clock.Now})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	all := []*client.Session{amber, bennett}
	for _, s := range all {
		defer s.Close()
	}
	stepUntil(t, "both seated in the hub", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, all...)
	hub := amber.RoomID()
	first := enterInstance(t, amber, hub, all...)

	if err := bennett.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	var queued protocol.InstanceQueueView
	var notice string
	// The host loop queues the move asynchronously, so the room's first update carrying the queue trailer may still hold the "entering" notice of the request tick; the queue notice follows on the next tick.
	stepUntil(t, "Bennett queued with the instances-full reason", func() bool {
		v, prof, ok := queueView(bennett)
		if ok {
			queued, notice = v, prof.LastNotice
		}
		return ok && strings.Contains(notice, "副本房间已满")
	}, all...)
	if queued.Reason != protocol.InstanceQueueFull || queued.Position != 1 {
		t.Fatalf("queue view = %+v, want reason InstanceQueueFull at position 1", queued)
	}
	if !strings.Contains(notice, "副本房间已满") || !strings.Contains(notice, "第 1 位") {
		t.Fatalf("queued notice = %q, want the instances-full reason with the position", notice)
	}
	if bennett.RoomID() != hub {
		t.Fatalf("a queued party must stay in the hub, Bennett is in room %d", bennett.RoomID())
	}
	if srv.InstanceQueueLen() != 1 {
		t.Fatalf("InstanceQueueLen = %d, want 1", srv.InstanceQueueLen())
	}
	// Still queued a while later: the queue keeps the request alive instead of dropping it.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, s := range all {
			_ = s.Step(protocol.Input{})
		}
		time.Sleep(5 * time.Millisecond)
	}
	if srv.InstanceQueueLen() != 1 || bennett.RoomID() != hub {
		t.Fatalf("Bennett must stay queued while the only instance runs (queue %d, room %d)", srv.InstanceQueueLen(), bennett.RoomID())
	}

	// Amber leaves; once her empty instance ends after its grace period, Bennett is moved into a fresh one.
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "Amber back in the hub", func() bool {
		z, _, ok := snapZone(amber)
		return ok && amber.RoomID() == hub && z == protocol.ZoneHub
	}, all...)
	awaitInstanceEndAfterGrace(t, srv, clock, first, all...)
	stepUntil(t, "Bennett moved into an instance from the queue", func() bool {
		z, _, ok := snapZone(bennett)
		return ok && bennett.RoomID() != hub && bennett.RoomID() != first && z == protocol.ZoneDungeon
	}, all...)
	if srv.InstanceQueueLen() != 0 {
		t.Fatalf("InstanceQueueLen = %d after the move, want 0", srv.InstanceQueueLen())
	}
}

// Without -max-instance-rooms (the default) instances are only limited by -max-rooms, as before: two solo players each get their own instance at once.
func TestNoInstanceRoomCapKeepsOpeningInstances(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	all := []*client.Session{amber, bennett}
	for _, s := range all {
		defer s.Close()
	}
	stepUntil(t, "both seated in the hub", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, all...)
	hub := amber.RoomID()
	a := enterInstance(t, amber, hub, all...)
	b := enterInstance(t, bennett, hub, all...)
	if a == b {
		t.Fatalf("each solo player gets its own instance, both are in %d", a)
	}
	if srv.InstanceQueueLen() != 0 {
		t.Fatal("nothing may queue without an instance room cap")
	}
	if _, _, ok := queueView(bennett); ok {
		t.Fatal("no instance queue trailer without a cap")
	}
}

// A draining server (graceful shutdown) refuses new logins but keeps serving players already in the game, and BroadcastSystem reaches every one of them.
func TestDrainRefusesNewLoginsAndBroadcastsToOnlinePlayers(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer amber.Close()
	stepUntil(t, "Amber seated", amber.HasSnapshot, amber)

	srv.BeginDrain()
	if !srv.Draining() {
		t.Fatal("Draining must report BeginDrain")
	}
	late := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Latecomer", Class: 1})
	defer late.Close()
	stepUntil(t, "late login refused", func() bool {
		_, rejected := late.JoinRejected()
		return rejected
	}, amber, late)
	if rej, _ := late.JoinRejected(); rej.Code != protocol.JoinRejectServerFull || rej.Reason != server.DrainJoinReason {
		t.Fatalf("late login reject = %+v, want the drain reason", rej)
	}
	if _, ok := late.Welcome(); ok {
		t.Fatal("a draining server must not welcome a new login")
	}

	if n := srv.BroadcastSystem("服务器将在 9 秒后停机维护"); n != 1 {
		t.Fatalf("BroadcastSystem reached %d players, want 1", n)
	}
	stepUntil(t, "countdown notice delivered", func() bool {
		return hasChat(amber, func(m protocol.ChatMessage) bool { return m.System && m.Text == "服务器将在 9 秒后停机维护" })
	}, amber)
	// Amber keeps playing: snapshots still arrive.
	snap, _ := amber.Snapshot()
	stepUntil(t, "Amber still receives snapshots", func() bool {
		next, ok := amber.Snapshot()
		return ok && next.Tick > snap.Tick
	}, amber)
}

func TestQueueOnlineSavesHandlesStalledInstance(t *testing.T) {
	store := progression.NewMemoryStore()
	q := progression.NewSaveQueue(store)
	t.Cleanup(func() { _ = q.Close() })
	var stall atomic.Bool
	blocked, resume := make(chan struct{}), make(chan struct{})
	srv, lb := startTestServer(t, server.Config{Store: q, BeforeStep: func(_ uint64, w *sim.World) {
		if w.Zone() == protocol.ZoneDungeon && stall.Swap(false) {
			close(blocked)
			<-resume
		}
	}})
	unblock := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(unblock)
	a := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "North"})
	b := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "South"})
	defer a.Close()
	defer b.Close()
	stepUntil(t, "hub login", func() bool { return a.HasSnapshot() && b.HasSnapshot() }, a, b)
	enterInstance(t, a, a.RoomID(), a, b)
	for _, player := range []*client.Session{a, b} {
		if err := player.SendCommand(protocol.Command{Kind: protocol.CmdSetHairColor, Arg: 6}); err != nil {
			t.Fatal(err)
		}
	}
	stepUntil(t, "both appearances updated", func() bool {
		for _, player := range []*client.Session{a, b} {
			snap, ok := player.Snapshot()
			if !ok || len(snap.Players) != 1 || snap.Players[0].Appearance.HairColor != 6 {
				return false
			}
		}
		return true
	}, a, b)
	stall.Store(true)
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("instance never stalled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if err := srv.QueueOnlineSaves(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("incomplete checkpoint: %v", err)
	}
	check := func(name string) {
		t.Helper()
		if err := q.Flush(); err != nil {
			t.Fatal(err)
		}
		saved, ok, err := store.Load(name)
		if err != nil || !ok || saved.Appearance.HairColor != 6 {
			t.Fatalf("missing %s update: found=%v color=%d err=%v", name, ok, saved.Appearance.HairColor, err)
		}
	}
	check("South")
	unblock()
	retry, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if err := srv.QueueOnlineSaves(retry); err != nil {
		t.Fatal(err)
	}
	check("North")
}

// A room whose loop stops ticking (stuck in a step, a store call or a deadlock) is reported by StalledRoom and makes the server unhealthy, which fails /readyz; it recovers once the room ticks again.
func TestStalledRoomLoopFailsHealth(t *testing.T) {
	var stall atomic.Bool
	srv, lb := startTestServer(t, server.Config{BeforeStep: func(_ uint64, _ *sim.World) {
		if stall.Load() {
			time.Sleep(400 * time.Millisecond)
		}
	}})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer amber.Close()
	stepUntil(t, "Amber seated", amber.HasSnapshot, amber)
	const maxStall = 150 * time.Millisecond
	stepUntil(t, "server healthy", func() bool { return srv.Healthy(time.Now(), maxStall) }, amber)
	if _, stalled := srv.StalledRoom(time.Now(), maxStall); stalled {
		t.Fatal("no room is stalled yet")
	}

	stall.Store(true)
	var room uint64
	stepUntil(t, "stalled room detected", func() bool {
		id, stalled := srv.StalledRoom(time.Now(), maxStall)
		room = id
		return stalled && !srv.Healthy(time.Now(), maxStall)
	}, amber)
	if room != amber.RoomID() {
		t.Fatalf("StalledRoom = %d, want Amber's room %d", room, amber.RoomID())
	}
	stall.Store(false)
	stepUntil(t, "health recovers", func() bool { return srv.Healthy(time.Now(), maxStall) }, amber)
}
