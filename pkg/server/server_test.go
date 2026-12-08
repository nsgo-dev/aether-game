package server_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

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
			if len(s.Players) == 2 && s.Boss.HP < s.Boss.MaxHP {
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
				if m.System && strings.Contains(m.Text, "Mage rolls ") && strings.Contains(m.Text, "(1-100)") {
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
