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
