package server_test

import (
	"context"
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
}
