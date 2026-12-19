package client_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestProbeRoomListReturnsLiveRoomsWithoutJoining(t *testing.T) {
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	srv := server.New(lb, server.Config{TickRate: sim.DefaultTickRate, HostStep: 2 * time.Millisecond, StartInHub: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	player := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Room: "风鸣港", Name: "探索者"})
	defer player.Close()
	deadline := time.Now().Add(3 * time.Second)
	for player.RoomID() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("player never joined")
		}
		_ = player.Step(protocol.Input{})
		time.Sleep(5 * time.Millisecond)
	}

	rooms, rtt, err := client.ProbeRoomList(lb.Dial(), lb.LocalID(), 2*time.Second)
	if err != nil {
		t.Fatalf("ProbeRoomList: %v", err)
	}
	if rtt <= 0 {
		t.Fatalf("rtt = %v, want a measured round trip", rtt)
	}
	if len(rooms) != 1 || rooms[0].Tag != "风鸣港" || rooms[0].Members != 1 || rooms[0].Capacity == 0 {
		t.Fatalf("rooms = %+v, want the one live room", rooms)
	}
	if got := len(srv.Rooms.List()); got != 1 {
		t.Fatalf("probing must not create rooms, have %d", got)
	}
}

func TestProbeRoomListTimesOut(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	_ = hub.AddPeer(1) // a peer that never answers
	cli := hub.AddPeer(2)
	if _, _, err := client.ProbeRoomList(cli, 1, 30*time.Millisecond); !errors.Is(err, client.ErrRoomListTimeout) {
		t.Fatalf("err = %v, want ErrRoomListTimeout", err)
	}
}
