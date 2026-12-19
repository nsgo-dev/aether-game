package server_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// joinWithToken sends a Join carrying token and waits for a Welcome or a JoinReject, skipping snapshots and other traffic.
func joinWithToken(t *testing.T, tr netplay.Transport, serverPeer netplay.PeerID, room, name, token string) (protocol.Welcome, *protocol.JoinReject) {
	t.Helper()
	if err := tr.Send(serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeJoin(protocol.Join{Room: room, Name: name, AuthToken: token})); err != nil {
		t.Fatalf("send join: %v", err)
	}
	return awaitJoinReply(t, tr, room)
}

// awaitJoinReply waits on tr for the next Welcome or JoinReject.
func awaitJoinReply(t *testing.T, tr netplay.Transport, room string) (protocol.Welcome, *protocol.JoinReject) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pkt, ok := tr.Recv()
		if !ok {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if len(pkt.Payload) == 0 {
			continue
		}
		switch pkt.Payload[0] {
		case protocol.MsgWelcome:
			w, err := protocol.DecodeWelcome(pkt.Payload)
			if err != nil {
				t.Fatalf("DecodeWelcome: %v", err)
			}
			return w, nil
		case protocol.MsgJoinReject:
			rej, err := protocol.DecodeJoinReject(pkt.Payload)
			if err != nil {
				t.Fatalf("DecodeJoinReject: %v", err)
			}
			return protocol.Welcome{}, &rej
		}
	}
	t.Fatalf("timed out waiting for join reply to room %q", room)
	return protocol.Welcome{}, nil
}

// countingAccounts counts the account-store reads join verification makes.
type countingAccounts struct {
	*progression.MemoryStore
	reads atomic.Int64
}

func (c *countingAccounts) LoadAccount(name string) (progression.Account, bool, error) {
	c.reads.Add(1)
	return c.MemoryStore.LoadAccount(name)
}

func (c *countingAccounts) CharacterOwner(character string) (string, bool, error) {
	c.reads.Add(1)
	return c.MemoryStore.CharacterOwner(character)
}

func newCountingAccounts(t *testing.T, account string, characters ...string) *countingAccounts {
	t.Helper()
	c := &countingAccounts{MemoryStore: progression.NewMemoryStore()}
	if err := c.CreateAccount(progression.Account{Name: account}); err != nil {
		t.Fatal(err)
	}
	for _, ch := range characters {
		if err := c.BindCharacter(account, ch, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// The default remote realm entry joins with an empty room tag; with StartInHub that must land in an open-world hub shard of HubCapacity, reported as a hub in the room list.
func TestEmptyTagJoinLandsInHubShard(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{HubCapacity: 40, EmptyTimeout: time.Hour})
	welcome, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "", "Amber")
	if rej != nil {
		t.Fatalf("empty-tag join rejected: %+v", *rej)
	}
	var found bool
	for _, info := range srv.Rooms.List() {
		if info.ID != welcome.RoomID {
			continue
		}
		found = true
		if info.Label["kind"] != "hub" || info.Capacity != 40 {
			t.Fatalf("empty-tag join landed in %+v, want a hub shard of capacity 40", info)
		}
	}
	if !found {
		t.Fatalf("welcome names unknown room %d", welcome.RoomID)
	}
	rooms, _, err := client.ProbeRoomList(lb.Dial(), lb.LocalID(), 2*time.Second)
	if err != nil {
		t.Fatalf("ProbeRoomList: %v", err)
	}
	if len(rooms) != 1 || rooms[0].RoomID != welcome.RoomID || rooms[0].Kind != protocol.RoomKindHub || rooms[0].Tag != "" || rooms[0].Capacity != 40 {
		t.Fatalf("room list = %+v, want the one untagged hub shard", rooms)
	}
}

// A repeated Join from the connection that already holds the name (a room switch or a re-sent handshake) must not query the account store again.
func TestRepeatedJoinOnSameConnectionSkipsAccountStore(t *testing.T) {
	const secret = "repeat-secret"
	accounts := newCountingAccounts(t, "pilot", "Amber", "AmberAlt")
	_, lb := startTestServer(t, server.Config{
		RequireAuth:       true,
		AuthVerify:        auth.JoinVerifier(secret, accounts, nil),
		AccountCharacters: auth.AccountCharacters(accounts),
		EmptyTimeout:      time.Hour,
	})
	token := auth.SignJoinToken(secret, "pilot", "Amber", time.Now().Add(time.Hour).Unix())
	tr := lb.Dial()
	first, rej := joinWithToken(t, tr, lb.LocalID(), "spire", "Amber", token)
	if rej != nil {
		t.Fatalf("first join rejected: %+v", *rej)
	}
	if accounts.reads.Load() == 0 {
		t.Fatal("the first join must verify against the account store")
	}
	accounts.reads.Store(0)
	again, rej := joinWithToken(t, tr, lb.LocalID(), "spire", "Amber", token)
	if rej != nil {
		t.Fatalf("repeated join rejected: %+v", *rej)
	}
	if again.RoomID != first.RoomID {
		t.Fatalf("repeated join moved rooms: %d -> %d", first.RoomID, again.RoomID)
	}
	if n := accounts.reads.Load(); n != 0 {
		t.Fatalf("repeated join made %d account-store reads, want 0", n)
	}
}

// A join token expiring mid-session must not lock the player out of switching rooms on the connection that already holds the name, while a new connection still needs a valid token.
func TestExpiredTokenStillSwitchesRoomsOnSameConnection(t *testing.T) {
	const secret = "expiry-secret"
	accounts := newCountingAccounts(t, "pilot", "Amber")
	var clock atomic.Int64
	base := time.Now()
	clock.Store(base.Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0) }
	srv, lb := startTestServer(t, server.Config{
		RequireAuth:  true,
		AuthVerify:   auth.JoinVerifier(secret, accounts, now),
		EmptyTimeout: time.Hour,
	})
	token := auth.SignJoinToken(secret, "pilot", "Amber", base.Add(time.Minute).Unix())
	tr := lb.Dial()
	first, rej := joinWithToken(t, tr, lb.LocalID(), "first-room", "Amber", token)
	if rej != nil {
		t.Fatalf("first join rejected: %+v", *rej)
	}
	clock.Store(base.Add(time.Hour).Unix())
	second, rej := joinWithToken(t, tr, lb.LocalID(), "second-room", "Amber", token)
	if rej != nil {
		t.Fatalf("room switch with an expired token rejected: %+v", *rej)
	}
	if info, ok := roomByTag(srv, "second-room"); !ok || second.RoomID == first.RoomID || info.ID != second.RoomID || info.Members != 1 {
		t.Fatalf("switch did not seat the player in second-room: welcome=%d info=%+v ok=%v", second.RoomID, info, ok)
	}

	lb.Disconnect(tr.LocalID())
	waitUntil(t, "second-room to empty", func() bool {
		info, ok := roomByTag(srv, "second-room")
		return ok && info.Members == 0
	})
	if _, rej := joinWithToken(t, lb.Dial(), lb.LocalID(), "second-room", "Amber", token); rej == nil {
		t.Fatal("a new connection with an expired token must be rejected")
	}
}

// Verifying a first Join must not run on the routing loop: a slow verifier may not hold up packets of players in other rooms, and a Join re-sent while its verification runs starts no second one.
func TestSlowJoinVerificationDoesNotStallOtherRooms(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	var slowCalls atomic.Int64
	_, lb := startTestServer(t, server.Config{
		AuthVerify: func(name, _ string) error {
			if name == "Slow" {
				slowCalls.Add(1)
				<-release
			}
			return nil
		},
		EmptyTimeout: time.Hour,
	})
	amber := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Room: "amber-room"})
	defer amber.Close()
	stepUntil(t, "amber seated", amber.HasSnapshot, amber)

	slow := lb.Dial()
	for range 3 {
		if err := slow.Send(lb.LocalID(), netplay.ChannelReliableOrdered, protocol.EncodeJoin(protocol.Join{Room: "slow-room", Name: "Slow"})); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "slow verification started", func() bool { return slowCalls.Load() == 1 })

	if err := amber.SendChat("still responsive"); err != nil {
		t.Fatal(err)
	}
	stepUntil(t, "amber's chat routed while another join is being verified", func() bool {
		return hasChat(amber, func(m protocol.ChatMessage) bool { return m.Sender == "Amber" && m.Text == "still responsive" })
	}, amber)

	unblock()
	if _, rej := awaitJoinReply(t, slow, "slow-room"); rej != nil {
		t.Fatalf("slow join rejected after verification: %+v", *rej)
	}
	if n := slowCalls.Load(); n != 1 {
		t.Fatalf("verifier ran %d times for one connection, want 1", n)
	}
}

// A full tagged room refuses the next Join instead of re-pointing its tag at a new room, so the tag keeps leading to the original room once a seat frees up.
func TestFullTaggedRoomRejectsWithoutRepointingTag(t *testing.T) {
	srv, lb := startTestServer(t, server.Config{RoomCapacity: 2, EmptyTimeout: time.Hour})
	first, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "lobby-x", "甲")
	if rej != nil {
		t.Fatalf("first join rejected: %+v", *rej)
	}
	second := lb.Dial()
	if _, rej := rawJoin(t, second, lb.LocalID(), "lobby-x", "乙"); rej != nil {
		t.Fatalf("second join rejected: %+v", *rej)
	}
	_, rej = rawJoin(t, lb.Dial(), lb.LocalID(), "lobby-x", "丙")
	if rej == nil || rej.Code != protocol.JoinRejectServerFull {
		t.Fatalf("join to a full tagged room = %+v, want a ServerFull reject", rej)
	}
	if n := len(srv.Rooms.List()); n != 1 {
		t.Fatalf("a refused join must not create a room, have %d", n)
	}

	lb.Disconnect(second.LocalID())
	waitUntil(t, "a seat to free up", func() bool {
		info, ok := roomByTag(srv, "lobby-x")
		return ok && info.Members == 1
	})
	again, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "lobby-x", "丁")
	if rej != nil {
		t.Fatalf("join after a seat freed up rejected: %+v", *rej)
	}
	if again.RoomID != first.RoomID {
		t.Fatalf("tag lobby-x now leads to room %d, want the original room %d", again.RoomID, first.RoomID)
	}
}

func TestLoopbackTwoPlayerDungeonSync(t *testing.T) {
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	c1 := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "spire", Name: "Tank", Class: 0})
	c2 := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "spire", Name: "Mage", Class: 2})
	defer c1.Close()
	defer c2.Close()

	deadline := time.Now().Add(3 * time.Second)
	var snap protocol.Snapshot
	var bossDamaged bool
	castSent := false

	for time.Now().Before(deadline) {
		in1 := protocol.Input{MoveX: 0, MoveZ: 0}
		in2 := protocol.Input{}
		if !castSent && c2.RoomID() != 0 {
			in1.CastSlot = 3 // Aegis Ward
			in2.CastSlot = 1 // Arcane Bolt
			castSent = true
		}
		if err := c1.Step(in1); err != nil {
			t.Fatalf("c1.Step: %v", err)
		}
		if err := c2.Step(in2); err != nil {
			t.Fatalf("c2.Step: %v", err)
		}
		if s, ok := c1.Snapshot(); ok {
			snap = s
			// A dungeon-only room opens on its wing's first trash pack (the boss waits sealed), so the first damage lands on the pack or, past it, on the boss.
			if len(s.Players) == 2 && enemyDamaged(s) {
				bossDamaged = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !bossDamaged {
		t.Fatalf("timed out waiting for 2-player dungeon damage sync; last snapshot=%+v", snap)
	}
	if c1.RoomID() == 0 || c1.RoomID() != c2.RoomID() {
		t.Fatalf("room mismatch: c1=%d c2=%d", c1.RoomID(), c2.RoomID())
	}

	// Verify room-scoped party chat and server-side /roll broadcast to both clients.
	if err := c1.SendChat("Pulling boss now!"); err != nil {
		t.Fatalf("c1.SendChat: %v", err)
	}
	if err := c2.SendChat("/roll"); err != nil {
		t.Fatalf("c2.SendChat(/roll): %v", err)
	}
	chatDeadline := time.Now().Add(2 * time.Second)
	gotBoth := false
	for time.Now().Before(chatDeadline) {
		_ = c1.Step(protocol.Input{})
		_ = c2.Step(protocol.Input{})
		log1 := c1.ChatLog()
		log2 := c2.ChatLog()
		if len(log1) >= 2 && len(log2) >= 2 {
			hasSay := false
			hasRoll := false
			for _, m := range log2 {
				if m.Sender == "Tank" && m.Text == "Pulling boss now!" && !m.System {
					hasSay = true
				}
				if text := protocol.RenderNotice(m.Text); m.System && strings.Contains(text, "Mage 掷出 ") && strings.Contains(text, "（1-100）") {
					hasRoll = true
				}
			}
			if hasSay && hasRoll {
				gotBoth = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gotBoth {
		t.Fatalf("chat/roll did not broadcast to both peers: c1=%+v c2=%+v", c1.ChatLog(), c2.ChatLog())
	}

	// Verify MsgRoomList returns the active room summary.
	if err := c1.RequestRoomList(); err != nil {
		t.Fatalf("RequestRoomList: %v", err)
	}
	rlDeadline := time.Now().Add(2 * time.Second)
	gotRooms := false
	for time.Now().Before(rlDeadline) {
		_ = c1.Step(protocol.Input{})
		if rooms := c1.Rooms(); len(rooms) > 0 && rooms[0].Tag == "spire" && rooms[0].Members == 2 {
			gotRooms = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gotRooms {
		t.Fatalf("expected MsgRoomList to report active spire room, got %+v", c1.Rooms())
	}
}
