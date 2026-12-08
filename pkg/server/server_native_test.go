//go:build !js

package server_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestWebSocketEndToEnd(t *testing.T) {
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	defer ws.Close()

	srv := server.New(ws, server.Config{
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

	url := fmt.Sprintf("ws://%s", ws.Addr())
	tr, err := netplay.DialWebSocket(url, nil)
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	sess := client.NewSession(tr, 1, client.Options{Room: "ws-test", Name: "Cleric", Class: 1})
	defer sess.Close()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := sess.Step(protocol.Input{CastSlot: 2}); err != nil {
			t.Fatalf("sess.Step: %v", err)
		}
		if snap, ok := sess.Snapshot(); ok && len(snap.Players) == 1 && snap.Boss.HP < snap.Boss.MaxHP {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap, _ := sess.Snapshot()
	t.Fatalf("timed out waiting for WebSocket combat snapshot; last=%+v", snap)
}
