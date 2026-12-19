package main

import (
	"context"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// startSharedTestServer runs an in-process authoritative server that several sessions can join, so social features are tested between real characters.
func startSharedTestServer(t *testing.T) *server.LoopbackTransport {
	t.Helper()
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		StartInHub:   true,
		Store:        progression.NewMemoryStore(),
		HostStep:     2 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return lb
}

// dialTestPeer joins a second real character to the shared test server; the test drives it with Step.
func dialTestPeer(t *testing.T, lb *server.LoopbackTransport, room, name string, class uint8) *client.Session {
	t.Helper()
	sess := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: room, Name: name, Class: class})
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}
