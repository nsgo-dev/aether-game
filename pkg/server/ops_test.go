package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestServerRejectsBannedPlayerOnJoin(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	ops.BanPlayer("外挂账号", "反作弊永久封禁", 1440)

	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
		Ops:          ops,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{
		Room:  "ban-test",
		Name:  "外挂账号",
		Class: 0,
	})
	defer sess.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := sess.Step(protocol.Input{}); err != nil {
			t.Fatalf("sess.Step: %v", err)
		}
		if sess.RoomID() != 0 {
			t.Fatal("banned player must NOT be admitted to a room")
		}
		for _, msg := range sess.ChatLog() {
			if msg.System && strings.Contains(msg.Text, "封禁") {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for system ban rejection notice")
}

// A ban is issued against one character but covers the account: another character of the same account is refused, a character of another account is not.
func TestServerRejectsOtherCharactersOfABannedAccount(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	ops.BanPlayer("Griefer", "恶意破坏", 1440)
	accounts := map[string][]string{
		"griefer":   {"griefer", "griefer2"},
		"griefer2":  {"griefer", "griefer2"},
		"bystander": {"bystander"},
	}
	_, lb := startTestServer(t, server.Config{
		Ops: ops,
		AccountCharacters: func(name string) []string {
			return accounts[progression.CanonicalName(name)]
		},
	})
	_, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "alt", "Griefer2")
	if rej == nil || !strings.Contains(rej.Reason, "封禁") {
		t.Fatalf("an alt of a banned account must be refused, got %+v", rej)
	}
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "alt", "Bystander"); rej != nil {
		t.Fatalf("another account must not be affected, got %+v", rej)
	}
}

func TestServerAuthVerifyAndDuplicateLoginProtection(t *testing.T) {
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	locks := server.NewNameLocks()
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
		NameLocks:    locks,
		RequireAuth:  true,
		AuthVerify: func(name, token string) error {
			if token != "valid-"+name {
				return errors.New("bad token")
			}
			return nil
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	// 1. Invalid token rejected
	badSess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{
		Room:      "auth-room",
		Name:      "星澜",
		AuthToken: "wrong-token",
	})
	defer badSess.Close()
	rejected := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = badSess.Step(protocol.Input{})
		if badSess.RoomID() != 0 {
			t.Fatal("unauthenticated client must not join room")
		}
		for _, msg := range badSess.ChatLog() {
			if msg.System && strings.Contains(msg.Text, "凭证") {
				if strings.Contains(msg.Text, "bad token") {
					t.Fatalf("auth rejection must not leak verifier error text: %q", msg.Text)
				}
				rejected = true
				break
			}
		}
		if rejected {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !rejected {
		t.Fatal("expected auth failure system notice")
	}

	// 2. Valid token admitted
	s1 := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{
		Room:      "auth-room",
		Name:      "星澜",
		AuthToken: "valid-星澜",
	})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = s1.Step(protocol.Input{})
		if s1.RoomID() != 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s1.RoomID() == 0 {
		t.Fatal("valid authenticated session failed to join")
	}

	// 3. Same-name concurrent login rejected while s1 is online
	s2 := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{
		Room:      "auth-room",
		Name:      "星澜",
		AuthToken: "valid-星澜",
	})
	defer s2.Close()
	dupRejected := false
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = s1.Step(protocol.Input{})
		_ = s2.Step(protocol.Input{})
		if s2.RoomID() != 0 {
			t.Fatal("duplicate concurrent login must be rejected")
		}
		for _, msg := range s2.ChatLog() {
			if msg.System && strings.Contains(msg.Text, "重复登录") {
				dupRejected = true
				break
			}
		}
		if dupRejected {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !dupRejected {
		t.Fatal("expected duplicate-login rejection notice")
	}

	// 4. After s1 disconnects, a new session with the same name can log in again
	w1, _ := s1.Welcome()
	_ = s1.Close()
	lb.Disconnect(w1.PeerID)
	// The lock is released only after the room's world has removed and persisted the player (next match tick).
	waitUntil(t, "name lock release after disconnect", func() bool { return !locks.Held("星澜") })
	s3 := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{
		Room:      "auth-room",
		Name:      "星澜",
		AuthToken: "valid-星澜",
	})
	defer s3.Close()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = s3.Step(protocol.Input{})
		if s3.RoomID() != 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expected re-login after original peer disconnected")
}

type failingLoadStore struct {
	err       error
	saveCalls int
}

func (f *failingLoadStore) Load(_ string) (progression.ProfileSnapshot, bool, error) {
	return progression.ProfileSnapshot{}, false, f.err
}
func (f *failingLoadStore) Save(_ progression.ProfileSnapshot) error {
	f.saveCalls++
	return nil
}
func (f *failingLoadStore) List() ([]progression.ProfileSnapshot, error) { return nil, nil }
func (f *failingLoadStore) Delete(_ string) error                        { return nil }

func TestServerRejectsJoinOnProfileStoreErrorWithoutOverwriting(t *testing.T) {
	st := &failingLoadStore{err: errors.New("db connection dropped")}
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
		Store:        st,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{
		Room: "save-err-room",
		Name: "珍贵存档",
	})
	defer sess.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = sess.Step(protocol.Input{})
		if sess.RoomID() != 0 {
			t.Fatal("player with failing Store.Load must NOT be admitted to room")
		}
		for _, msg := range sess.ChatLog() {
			if msg.System && strings.Contains(msg.Text, "存档") {
				if st.saveCalls != 0 {
					t.Fatalf("Store.Save must never be called on Load error, got %d", st.saveCalls)
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for profile-load rejection notice")
}

func TestServerMaxRoomsCapRejectsExcessRooms(t *testing.T) {
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		MaxRooms:     2,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	join := func(room, name string) *client.Session {
		s := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: room, Name: name})
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			_ = s.Step(protocol.Input{})
			if s.RoomID() != 0 {
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("session %s failed to join room %s", name, room)
		return nil
	}
	s1 := join("cap-1", "玩家一")
	defer s1.Close()
	s2 := join("cap-2", "玩家二")
	defer s2.Close()

	// 3rd room exceeds MaxRooms=2 and must be rejected cleanly.
	s3 := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "cap-3", Name: "玩家三"})
	defer s3.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = s3.Step(protocol.Input{})
		if s3.RoomID() != 0 {
			t.Fatal("3rd room should have been rejected when MaxRooms=2")
		}
		for _, msg := range s3.ChatLog() {
			if msg.System && strings.Contains(msg.Text, "limit") {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for MaxRooms rejection notice")
}
