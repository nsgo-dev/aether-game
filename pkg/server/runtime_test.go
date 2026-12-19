package server_test

import (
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
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// selfIn returns the snapshot entry of the session's own character.
func selfIn(s *client.Session) (protocol.PlayerSnapshot, bool) {
	snap, ok := s.Snapshot()
	if !ok {
		return protocol.PlayerSnapshot{}, false
	}
	for _, p := range snap.Players {
		if p.PeerID == s.PeerID() {
			return p, true
		}
	}
	return protocol.PlayerSnapshot{}, false
}

// wounder is a Config.BeforeStep hook that, once armed for a room and peer, sets that character's HP to a quarter of its current value and puts its potion on a 20 s cooldown through the public carry API.
type wounder struct {
	room atomic.Uint64
	peer atomic.Uint64
}

func (wd *wounder) arm(room uint64, peer netplay.PeerID) {
	wd.peer.Store(uint64(peer))
	wd.room.Store(room)
}

func (wd *wounder) hook(roomID uint64, w *sim.World) {
	if roomID == 0 || wd.room.Load() != roomID {
		return
	}
	c, ok := w.CaptureCarry(netplay.PeerID(wd.peer.Load()))
	if !ok {
		return
	}
	c.Health /= 4
	c.PotionCDTicks = 20 * c.TickRate
	w.ApplyCarry(netplay.PeerID(wd.peer.Load()), c)
	wd.room.Store(0)
}

// HP and cooldowns survive the room moves between a hub shard and an instance in both directions; without the carry the destination world would load the save with a full refill and no cooldowns.
func TestRoomMovesCarryHPAndCooldownsBothWays(t *testing.T) {
	wd := &wounder{}
	_, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour, BeforeStep: wd.hook})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer amber.Close()
	stepUntil(t, "amber seated", amber.HasSnapshot, amber)
	hub := amber.RoomID()

	wounded := func(what string) {
		t.Helper()
		stepUntil(t, what, func() bool {
			me, ok := selfIn(amber)
			return ok && me.HP*100 < me.MaxHP*40 && me.PotionCD > 15
		}, amber)
	}
	wd.arm(hub, amber.PeerID())
	wounded("amber wounded in the hub")

	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	var arrived protocol.PlayerSnapshot
	stepUntil(t, "amber seated in her instance", func() bool {
		snap, ok := amber.Snapshot()
		if !ok || amber.RoomID() == hub || snap.Zone != protocol.ZoneDungeon || snap.RoomID != amber.RoomID() {
			return false
		}
		arrived, ok = selfIn(amber)
		return ok
	}, amber)
	if arrived.HP*2 > arrived.MaxHP || arrived.PotionCD < 10 {
		t.Fatalf("instance arrival: HP %d/%d potion cooldown %.1fs, want the hub's wounded HP (< 50%%) and running cooldown", arrived.HP, arrived.MaxHP, arrived.PotionCD)
	}
	stepUntil(t, "instance run started", func() bool {
		snap, ok := amber.Snapshot()
		return ok && snap.EncounterSec > 0
	}, amber)
	if me, _ := selfIn(amber); me.HP*2 > me.MaxHP {
		t.Fatalf("starting the instance run refilled HP to %d/%d", me.HP, me.MaxHP)
	}

	instance := amber.RoomID()
	wd.arm(instance, amber.PeerID())
	wounded("amber wounded in the instance")
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "amber back in the hub", func() bool {
		snap, ok := amber.Snapshot()
		if !ok || amber.RoomID() == instance || snap.Zone != protocol.ZoneHub || snap.RoomID != amber.RoomID() {
			return false
		}
		arrived, ok = selfIn(amber)
		return ok
	}, amber)
	if arrived.HP*2 > arrived.MaxHP || arrived.PotionCD < 10 {
		t.Fatalf("hub arrival: HP %d/%d potion cooldown %.1fs, want the instance's wounded HP (< 50%%) and running cooldown", arrived.HP, arrived.MaxHP, arrived.PotionCD)
	}
}

// An instance whose players all left stays up for the grace period: a party member who disconnected returns to the same run (even through a quick-join reconnect, by its held seat) with the party intact, and the room is torn down only once the grace period has passed with nobody inside.
func TestEmptyInstanceGracePeriodLetsADisconnectedMemberReturn(t *testing.T) {
	clock := newTestClock()
	srv, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour, Now: clock.Now})
	amberTr := lb.Dial()
	amber := client.NewSession(amberTr, lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	defer amber.Close()
	defer bennett.Close()
	stepUntil(t, "both seated", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, amber, bennett)
	hub := amber.RoomID()
	formParty(t, amber, bennett, "Amber", "Bennett", amber, bennett)
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	var instance uint64
	stepUntil(t, "party seated in its instance", func() bool {
		instance = amber.RoomID()
		za, _, oka := snapZone(amber)
		zb, _, okb := snapZone(bennett)
		return instance != hub && bennett.RoomID() == instance && oka && okb && za == protocol.ZoneDungeon && zb == protocol.ZoneDungeon
	}, amber, bennett)

	// Amber's connection drops and Bennett recalls to the open world: the instance is empty.
	lb.Disconnect(amberTr.LocalID())
	if err := bennett.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "bennett back in the hub", func() bool {
		z, _, ok := snapZone(bennett)
		return ok && bennett.RoomID() == hub && z == protocol.ZoneHub
	}, bennett)
	// Most of the grace period passes; the run is still there.
	for range 12 {
		clock.Advance(5 * time.Second)
		stepUntil(t, "a tick on the advanced clock", func() bool { time.Sleep(10 * time.Millisecond); return true }, bennett)
	}
	if !instanceLive(srv, instance) {
		t.Fatal("the empty instance ended before its grace period passed")
	}

	// Amber reconnects without the instance tag (a fresh client): the held seat leads her back into the party's run.
	back := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer back.Close()
	var lastRetry time.Time
	stepUntil(t, "amber back in the instance", func() bool {
		if rej, ok := back.JoinRejected(); ok {
			if rej.Code != protocol.JoinRejectNameOnline {
				t.Fatalf("reconnect rejected: %+v", rej)
			}
			if time.Since(lastRetry) > 100*time.Millisecond {
				lastRetry = time.Now()
				back.RetryJoin()
			}
		}
		z, _, ok := snapZone(back)
		return ok && back.RoomID() == instance && z == protocol.ZoneDungeon
	}, back, bennett)
	stepUntil(t, "amber's party intact", func() bool {
		prof, ok := back.Profile()
		if !ok || prof.Party == nil {
			return false
		}
		for _, m := range prof.Party.Members {
			if m.Name == "Bennett" {
				return true
			}
		}
		return false
	}, back, bennett)

	// She leaves too; now the grace period runs out and the room is torn down.
	if err := back.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "amber back in the hub", func() bool {
		z, _, ok := snapZone(back)
		return ok && back.RoomID() == hub && z == protocol.ZoneHub
	}, back, bennett)
	awaitInstanceEndAfterGrace(t, srv, clock, instance, back, bennett)
	if c := srv.RoomCounts(); c.Instance != 0 || c.Hub != 1 {
		t.Fatalf("rooms after the grace period = %+v, want only the hub shard", c)
	}
}

// panicStore records every profile write so the panic test can see which saves reached the store.
type panicStore struct {
	*progression.MemoryStore
	mu    sync.Mutex
	saves map[string]int
}

func (p *panicStore) Save(snap progression.ProfileSnapshot) error {
	p.mu.Lock()
	p.saves[progression.CanonicalName(snap.Name)]++
	p.mu.Unlock()
	return p.MemoryStore.Save(snap)
}

func (p *panicStore) savesOf(name string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.saves[progression.CanonicalName(name)]
}

// A panic in one room's tick is contained: that room's players are saved and moved to a fresh hub shard, the room ends, the counter and metric increase, and another room keeps ticking throughout.
func TestRoomPanicIsIsolatedSavedAndRehomed(t *testing.T) {
	store := &panicStore{MemoryStore: progression.NewMemoryStore(), saves: make(map[string]int)}
	var boom atomic.Uint64
	var logged atomic.Value
	cfg := server.Config{
		EmptyTimeout: time.Hour,
		Store:        store,
		BeforeStep: func(roomID uint64, _ *sim.World) {
			if roomID != 0 && boom.CompareAndSwap(roomID, 0) {
				panic(errors.New("injected tick failure"))
			}
		},
		Logf: func(format string, args ...any) {
			if strings.Contains(format, "panicked") {
				logged.Store(true)
			}
		},
	}
	srv, lb := startTestServer(t, cfg)
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2, Room: "alpha"})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1, Room: "beta"})
	defer amber.Close()
	defer bennett.Close()
	stepUntil(t, "both seated in their rooms", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, amber, bennett)
	alpha, beta := amber.RoomID(), bennett.RoomID()
	if alpha == beta {
		t.Fatal("the two tags must make two rooms")
	}
	// Give Amber progress the panic must not lose.
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: 1}); err != nil {
		t.Fatal(err)
	}
	savesBefore := store.savesOf("Amber")

	betaTicks := func() uint64 {
		snap, _ := bennett.Snapshot()
		return snap.Tick
	}
	before := betaTicks()
	boom.Store(alpha)
	stepUntil(t, "amber rescued into a fresh hub shard", func() bool {
		z, _, ok := snapZone(amber)
		return ok && amber.RoomID() != alpha && amber.RoomID() != beta && z == protocol.ZoneHub
	}, amber, bennett)
	if got := srv.RoomPanics(); got != 1 {
		t.Fatalf("RoomPanics = %d, want 1", got)
	}
	if logged.Load() == nil {
		t.Fatal("the panic was not logged")
	}
	stepUntil(t, "amber's profile written after the panic", func() bool { return store.savesOf("Amber") > savesBefore }, amber, bennett)
	if _, ok, err := store.MemoryStore.Load("Amber"); !ok || err != nil {
		t.Fatalf("amber's save missing after the panic: ok=%v err=%v", ok, err)
	}
	if instanceLive(srv, alpha) {
		t.Fatal("the failed room must end")
	}
	if c := srv.RoomCounts(); c.Hub != 1 || c.Standalone != 1 {
		t.Fatalf("rooms after the panic = %+v, want beta and one fresh hub shard", c)
	}
	// The other room never stopped: its tick kept advancing while alpha failed and keeps advancing after.
	mid := betaTicks()
	stepUntil(t, "beta keeps ticking", func() bool { return betaTicks() > mid+10 }, amber, bennett)
	if mid <= before || bennett.RoomID() != beta {
		t.Fatalf("beta ticks %d -> %d in room %d, want an uninterrupted room %d", before, mid, bennett.RoomID(), beta)
	}
	var metrics strings.Builder
	server.RuntimeCollector(srv)(&metrics)
	if !strings.Contains(metrics.String(), "aether_room_panics_total 1\n") {
		t.Fatalf("metrics missing the panic counter:\n%s", metrics.String())
	}
}

// Torn-down instances linger as ended rooms until EmptyTimeout closes them. They must not count toward the room hard cap, or a busy server's dungeon churn would fill it with dead rooms and refuse every new run (found by the soak test).
func TestEndedInstancesDoNotFillTheRoomCap(t *testing.T) {
	clock := newTestClock()
	srv, lb := startTestServer(t, server.Config{MaxRooms: 2, EmptyTimeout: time.Hour, Now: clock.Now})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer amber.Close()
	stepUntil(t, "amber seated in the hub", amber.HasSnapshot, amber)
	hub := amber.RoomID()
	for run := range 4 {
		if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
			t.Fatal(err)
		}
		var instance uint64
		stepUntil(t, "amber in a new instance", func() bool {
			z, _, ok := snapZone(amber)
			instance = amber.RoomID()
			return ok && instance != hub && z == protocol.ZoneDungeon
		}, amber)
		if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub}); err != nil {
			t.Fatal(err)
		}
		stepUntil(t, "amber back in the hub", func() bool {
			z, _, ok := snapZone(amber)
			return ok && amber.RoomID() == hub && z == protocol.ZoneHub
		}, amber)
		awaitInstanceEndAfterGrace(t, srv, clock, instance, amber)
		if ended := len(srv.Rooms.List()) - 1; ended != run+1 {
			t.Fatalf("after run %d: %d ended instance rooms still listed, want %d lingering for EmptyTimeout", run+1, ended, run+1)
		}
	}
}
