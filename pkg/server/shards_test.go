package server_test

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
)

// stepUntil steps every session until cond holds, failing after a generous deadline (room moves save and reload characters on background jobs).
func stepUntil(t *testing.T, what string, cond func() bool, sessions ...*client.Session) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, s := range sessions {
			_ = s.Step(protocol.Input{})
		}
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func snapZone(s *client.Session) (uint8, int, bool) {
	snap, ok := s.Snapshot()
	return snap.Zone, len(snap.Players), ok
}

func hasChat(s *client.Session, match func(protocol.ChatMessage) bool) bool {
	for _, m := range s.ChatLog() {
		if match(m) {
			return true
		}
	}
	return false
}

func TestHubShardMovesOnlyThePartyIntoItsOwnInstanceAndBack(t *testing.T) {
	locks := server.NewNameLocks()
	clock := newTestClock()
	srv, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour, NameLocks: locks, Now: clock.Now})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	calder := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Calder", Class: 0})
	all := []*client.Session{amber, bennett, calder}
	for _, s := range all {
		defer s.Close()
	}

	stepUntil(t, "everyone seated", func() bool {
		return amber.HasSnapshot() && bennett.HasSnapshot() && calder.HasSnapshot()
	}, all...)
	hub := amber.RoomID()
	if bennett.RoomID() != hub || calder.RoomID() != hub {
		t.Fatalf("quick-join should fill one hub shard: rooms %d %d %d", hub, bennett.RoomID(), calder.RoomID())
	}
	for _, info := range srv.Rooms.List() {
		if info.ID == hub && (info.Capacity != server.DefaultHubCapacity || info.Label["kind"] != "hub") {
			t.Fatalf("hub shard info = %+v, want a %d-player hub", info, server.DefaultHubCapacity)
		}
	}

	// Party invites go through the shared SocialHub: the invitee has to accept before the leader's party holds them.
	// The hub learns who is online once per second, so the invite is retried until Bennett is known.
	var lastInvite time.Time
	stepUntil(t, "invite sent", func() bool {
		if time.Since(lastInvite) > 500*time.Millisecond {
			lastInvite = time.Now()
			_ = amber.SendChat("/party invite Bennett")
		}
		return hasChat(bennett, func(m protocol.ChatMessage) bool {
			return m.System && strings.Contains(m.Text, "Amber") && strings.Contains(m.Text, "/accept")
		})
	}, all...)
	if err := bennett.SendChat("/accept"); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "party formed", func() bool {
		return hasChat(amber, func(m protocol.ChatMessage) bool {
			return m.System && strings.Contains(m.Text, "Bennett 加入了你的队伍")
		})
	}, all...)

	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	sawLoading := false
	var instance uint64
	stepUntil(t, "party seated in its instance", func() bool {
		if zt, moving := amber.Transferring(); moving && zt.Kind == protocol.ZoneTransferToInstance {
			sawLoading = true
		}
		if _, moving := calder.Transferring(); moving {
			t.Fatal("a player outside the party must not be moved")
		}
		instance = amber.RoomID()
		za, _, oka := snapZone(amber)
		zb, _, okb := snapZone(bennett)
		return instance != hub && bennett.RoomID() == instance && oka && okb && za == protocol.ZoneDungeon && zb == protocol.ZoneDungeon
	}, all...)
	if !sawLoading {
		t.Fatal("the leader should have been told about the room switch")
	}
	stepUntil(t, "hub shard shows only the bystander", func() bool {
		z, n, ok := snapZone(calder)
		return ok && z == protocol.ZoneHub && n == 1 && calder.RoomID() == hub
	}, all...)
	if !locks.Held("Amber") || !locks.Held("Bennett") {
		t.Fatal("moving between rooms must keep the characters' name locks")
	}
	for _, info := range srv.Rooms.List() {
		if info.ID == instance && !info.Private {
			t.Fatalf("instance room must be private so quick-join and the room list skip it: %+v", info)
		}
	}

	// Chat crosses rooms: a whisper from the hub into the instance, world chat from the instance into the hub, and party chat stays with the party.
	_ = calder.SendChat("/w Amber need a hand?")
	_ = bennett.SendChat("/world LFG healer here")
	_ = amber.SendChat("/p pull on three")
	stepUntil(t, "cross-room chat", func() bool {
		whisper := hasChat(amber, func(m protocol.ChatMessage) bool {
			return m.Channel == protocol.ChatChannelWhisper && m.Sender == "Calder" && m.Text == "need a hand?"
		})
		worldLine := hasChat(calder, func(m protocol.ChatMessage) bool {
			return m.Channel == protocol.ChatChannelWorld && m.Sender == "Bennett"
		})
		party := hasChat(bennett, func(m protocol.ChatMessage) bool {
			return m.Channel == protocol.ChatChannelParty && m.Text == "pull on three"
		})
		return whisper && worldLine && party
	}, all...)
	if hasChat(calder, func(m protocol.ChatMessage) bool { return m.Channel == protocol.ChatChannelParty }) {
		t.Fatal("party chat leaked to a player outside the party")
	}

	// Bennett recalls on its own: only Bennett returns to the hub shard it came from, at the recall spot.
	if err := bennett.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall}); err != nil {
		t.Fatal(err)
	}
	spot := world.FastTravelSpots[0]
	stepUntil(t, "Bennett back in the hub shard", func() bool {
		snap, ok := bennett.Snapshot()
		if !ok || bennett.RoomID() != hub || snap.Zone != protocol.ZoneHub {
			return false
		}
		for _, p := range snap.Players {
			if p.Name == "Bennett" {
				dx, dz := p.X-spot.X, p.Z-spot.Z
				return dx*dx+dz*dz < 4
			}
		}
		return false
	}, all...)
	if amber.RoomID() != instance {
		t.Fatal("a personal recall must not pull the rest of the party out")
	}

	// The leader ends the run: the empty instance room is closed once the instance grace period has passed (not right away, so a disconnected member could still have come back), instead of waiting for EmptyTimeout.
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "Amber back in the hub", func() bool {
		z, _, ok := snapZone(amber)
		return ok && amber.RoomID() == hub && z == protocol.ZoneHub
	}, all...)
	awaitInstanceEndAfterGrace(t, srv, clock, instance, all...)
}

// testClock is a manually advanced Config.Now.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock { return &testClock{now: time.Unix(1_800_000_000, 0)} }

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func instanceLive(srv *server.Server, id uint64) bool {
	for _, info := range srv.Rooms.List() {
		if info.ID == id && info.State != gameserver.RoomEnded {
			return true
		}
	}
	return false
}

// awaitInstanceEndAfterGrace advances clock in steps until the empty instance room ends, and fails if that happened before DefaultInstanceGrace (give or take one step) had passed on the clock.
func awaitInstanceEndAfterGrace(t *testing.T, srv *server.Server, clock *testClock, instance uint64, sessions ...*client.Session) {
	t.Helper()
	const step = 5 * time.Second
	var advanced time.Duration
	stepUntil(t, "empty instance torn down after the grace period", func() bool {
		if !instanceLive(srv, instance) {
			return true
		}
		clock.Advance(step)
		advanced += step
		time.Sleep(20 * time.Millisecond) // let the instance's match tick on the new time
		return false
	}, sessions...)
	if advanced < server.DefaultInstanceGrace-step {
		t.Fatalf("empty instance ended after %v on the clock, want at least the %v grace period", advanced, server.DefaultInstanceGrace)
	}
}

// Social transfers (party invites, LFG groups, the trip back after a PvP match) name rooms by their automatic "room-<id>" tag, and hub instances end as soon as they empty. A tag whose room is gone must lead back to the open world instead of a fresh, empty standalone room.
func TestClosedAutoRoomTagFallsBackToTheHub(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber"})
	dorian := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Dorian", Room: "room-99999"})
	defer amber.Close()
	defer dorian.Close()

	stepUntil(t, "amber seated", amber.HasSnapshot, amber)
	hub := amber.RoomID()
	stepUntil(t, "dorian seated", dorian.HasSnapshot, amber, dorian)
	if dorian.RoomID() != hub {
		t.Fatalf("a closed automatic tag must quick-join the hub %d, got room %d", hub, dorian.RoomID())
	}
	if n := len(srv.Rooms.List()); n != 1 {
		t.Fatalf("no extra room may be created for a closed automatic tag, have %d rooms", n)
	}

	// A player already in the hub who follows a stale transfer stays where they are.
	amber.SwitchRoom("room-99998")
	stepUntil(t, "amber welcomed back", func() bool {
		_, moving := amber.Transferring()
		return !moving && amber.HasSnapshot()
	}, amber, dorian)
	if amber.RoomID() != hub {
		t.Fatalf("a stale transfer must keep the player in hub %d, got room %d", hub, amber.RoomID())
	}
	if n := len(srv.Rooms.List()); n != 1 {
		t.Fatalf("a stale transfer must not create a room, have %d rooms", n)
	}
}

// Room IDs restart at 1 with the process, so an automatic tag a client kept across a server restart (another boot nonce, or the old "room-<id>" form) must not name the room that now has that ID: the reconnect lands in the open world.
func TestAutoRoomTagFromEarlierServerLifetimeFallsBackToTheHub(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer amber.Close()
	stepUntil(t, "amber seated", amber.HasSnapshot, amber)
	hub := amber.RoomID()
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "amber in her instance", func() bool {
		z, _, ok := snapZone(amber)
		return ok && amber.RoomID() != hub && z == protocol.ZoneDungeon
	}, amber)
	id := strconv.FormatUint(amber.RoomID(), 10)
	for i, stale := range []string{"room-" + id, "room-0old0-" + id} {
		name := []string{"Dorian", "Kestrel"}[i]
		s := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: name, Room: stale})
		defer s.Close()
		stepUntil(t, name+" seated", s.HasSnapshot, amber, s)
		if s.RoomID() != hub {
			t.Fatalf("stale tag %q must quick-join the hub %d, got room %d", stale, hub, s.RoomID())
		}
	}
	if n := len(srv.Rooms.List()); n != 2 {
		t.Fatalf("stale tags must not create rooms, have %d rooms", n)
	}
}

// A per-party instance is private: an outsider naming its automatic "room-<id>" tag in Join is refused and never seated in the party's run.
func TestOutsiderCannotJoinAPartyInstanceByTag(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	defer amber.Close()
	stepUntil(t, "amber seated", amber.HasSnapshot, amber)
	hub := amber.RoomID()
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "amber in her instance", func() bool {
		z, _, ok := snapZone(amber)
		return ok && amber.RoomID() != hub && z == protocol.ZoneDungeon
	}, amber)
	instance := amber.RoomID()

	tag := amber.Room()
	if !strings.HasPrefix(tag, "room-") || !strings.HasSuffix(tag, "-"+strconv.FormatUint(instance, 10)) {
		t.Fatalf("instance tag = %q, want an automatic tag of room %d", tag, instance)
	}
	dorian := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Dorian", Room: tag})
	defer dorian.Close()
	stepUntil(t, "dorian refused", func() bool {
		_, rejected := dorian.JoinRejected()
		return rejected
	}, amber, dorian)
	for _, info := range srv.Rooms.List() {
		if info.ID == instance && info.Members != 1 {
			t.Fatalf("the outsider must not be seated in the instance: %+v", info)
		}
	}
	if dorian.HasSnapshot() {
		t.Fatal("the outsider must not receive a snapshot of the instance")
	}
}

func TestWhisperToOfflinePlayerGetsPrivateNotice(t *testing.T) {
	_, lb := startTestServer(t, server.Config{})
	a := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber"})
	b := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett"})
	defer a.Close()
	defer b.Close()
	stepUntil(t, "seated", func() bool { return a.HasSnapshot() && b.HasSnapshot() }, a, b)
	_ = a.SendChat("/w Nobody hello")
	_ = a.SendChat("/p anyone?")
	stepUntil(t, "offline notice", func() bool {
		return hasChat(a, func(m protocol.ChatMessage) bool { return m.System && strings.Contains(m.Text, "Nobody") }) &&
			hasChat(a, func(m protocol.ChatMessage) bool {
				r, ok := protocol.ReasonOf(m.Text)
				return m.System && ok && r.Domain == protocol.ReasonDomainParty && r.Code == protocol.PartyFailNotInParty
			})
	}, a, b)
	// A say-channel sentinel sent after both lines reaches b on the same ordered channel, so once b has it, any broadcast of the private replies would already have arrived.
	_ = a.SendChat("sentinel after private replies")
	stepUntil(t, "sentinel delivered", func() bool {
		return hasChat(b, func(m protocol.ChatMessage) bool {
			return m.Sender == "Amber" && m.Text == "sentinel after private replies"
		})
	}, a, b)
	if hasChat(b, func(m protocol.ChatMessage) bool {
		return strings.Contains(m.Text, "Nobody") || strings.Contains(m.Text, "队伍")
	}) {
		t.Fatal("private system replies must not be broadcast to the room")
	}
}

// formParty has leader invite member through chat and member accept, stepping every session until the party exists.
func formParty(t *testing.T, leader, member *client.Session, leaderName, memberName string, all ...*client.Session) {
	t.Helper()
	var lastInvite time.Time
	stepUntil(t, "invite sent", func() bool {
		if time.Since(lastInvite) > 500*time.Millisecond {
			lastInvite = time.Now()
			_ = leader.SendChat("/party invite " + memberName)
		}
		return hasChat(member, func(m protocol.ChatMessage) bool {
			return m.System && strings.Contains(m.Text, leaderName) && strings.Contains(m.Text, "/accept")
		})
	}, all...)
	if err := member.SendChat("/accept"); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "party formed", func() bool {
		return hasChat(leader, func(m protocol.ChatMessage) bool {
			return m.System && strings.Contains(m.Text, memberName+" 加入了你的队伍")
		})
	}, all...)
}

// A party member who disconnects while the party is being moved must not hold the instance for the whole assembly timeout: the run starts as soon as the members who did move are seated.
func TestInstanceStartsPromptlyWhenAPartyMemberDisconnectsDuringTheMove(t *testing.T) {
	_, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennettTr := lb.Dial()
	bennett := client.NewSession(bennettTr, lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	defer amber.Close()
	defer bennett.Close()
	stepUntil(t, "both seated", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, amber, bennett)
	hub := amber.RoomID()
	formParty(t, amber, bennett, "Amber", "Bennett", amber, bennett)

	// Bennett's connection drops right as Amber opens the instance: the hub world still lists Bennett in the party it asks to move, but the server can no longer move Bennett.
	lb.Disconnect(bennettTr.LocalID())
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "amber seated in her instance", func() bool {
		z, _, ok := snapZone(amber)
		return ok && amber.RoomID() != hub && z == protocol.ZoneDungeon
	}, amber)
	seatedAt := time.Now()
	stepUntil(t, "instance run started", func() bool {
		snap, ok := amber.Snapshot()
		return ok && snap.EncounterSec > 0
	}, amber)
	if waited := time.Since(seatedAt); waited > time.Second {
		t.Fatalf("instance started %v after Amber was seated, want under 1s (it waited for the disconnected member)", waited)
	}
}

// The zone transfer names the instance's join tag, so a party member who loses the connection rejoins the party's instance with the tag its session now reports.
func TestInstanceMemberReconnectsIntoTheInstance(t *testing.T) {
	_, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour})
	amberTr := lb.Dial()
	amber := client.NewSession(amberTr, lb.LocalID(), client.Options{Name: "Amber", Class: 2})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	defer amber.Close()
	defer bennett.Close()
	stepUntil(t, "both seated", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, amber, bennett)
	hub := amber.RoomID()

	var lastInvite time.Time
	stepUntil(t, "invite sent", func() bool {
		if time.Since(lastInvite) > 500*time.Millisecond {
			lastInvite = time.Now()
			_ = amber.SendChat("/party invite Bennett")
		}
		return hasChat(bennett, func(m protocol.ChatMessage) bool {
			return m.System && strings.Contains(m.Text, "Amber") && strings.Contains(m.Text, "/accept")
		})
	}, amber, bennett)
	if err := bennett.SendChat("/accept"); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "party formed", func() bool {
		return hasChat(amber, func(m protocol.ChatMessage) bool {
			return m.System && strings.Contains(m.Text, "Bennett 加入了你的队伍")
		})
	}, amber, bennett)
	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	var instance uint64
	stepUntil(t, "party seated in its instance", func() bool {
		instance = amber.RoomID()
		za, _, oka := snapZone(amber)
		return instance != 0 && instance != hub && bennett.RoomID() == instance && oka && za == protocol.ZoneDungeon
	}, amber, bennett)
	tag := amber.Room()
	if !strings.HasPrefix(tag, "room-") || !strings.HasSuffix(tag, "-"+strconv.FormatUint(instance, 10)) {
		t.Fatalf("session room after the zone transfer = %q, want the automatic tag of instance %d", tag, instance)
	}

	// Amber's connection drops; the client redials with the room its session reports.
	lb.Disconnect(amberTr.LocalID())
	back := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 2, Room: tag})
	defer back.Close()
	var lastRetry time.Time
	stepUntil(t, "amber back in the instance", func() bool {
		if rej, ok := back.JoinRejected(); ok {
			if rej.Code != protocol.JoinRejectNameOnline {
				t.Fatalf("reconnect rejected: %+v", rej)
			}
			// The old connection is still being removed and saved; retry after a pause like the client does.
			if time.Since(lastRetry) > 100*time.Millisecond {
				lastRetry = time.Now()
				back.RetryJoin()
			}
		}
		z, _, ok := snapZone(back)
		return ok && back.RoomID() == instance && z == protocol.ZoneDungeon
	}, back, bennett)
}
