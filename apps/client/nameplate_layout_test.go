package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestPatrolPlateRange(t *testing.T) {
	const local netplay.PeerID = 1
	snap := protocol.Snapshot{Zone: protocol.ZoneHub,
		Players: []protocol.PlayerSnapshot{{PeerID: local, X: 30, TargetID: 102}},
		Adds: []protocol.AddSnapshot{
			{EntityID: 100, X: 32, HP: 10, MaxHP: 10},
			{EntityID: 101, X: 50, HP: 10, MaxHP: 10},
			{EntityID: 102, X: 50, HP: 10, MaxHP: 10},
			{EntityID: 103, X: 50, HP: 10, MaxHP: 10, AIState: protocol.MobAICast},
			{EntityID: 104, X: 50, HP: 5, MaxHP: 10},
		}}
	var passive, target, active int
	for _, pl := range buildWorldPlates(snap, local, nil) {
		if pl.hpFrac < 0 {
			continue
		}
		switch {
		case pl.passive:
			passive++
		case pl.targeted:
			target++
		default:
			active++
		}
	}
	if passive != 1 || target != 1 || active != 2 {
		t.Fatalf("want nearby patrol, target and two threats, got %d / %d / %d", passive, target, active)
	}
}

func TestCrowdedCombatPlates(t *testing.T) {
	var layout plateLayout
	for i := 0; i < 3; i++ {
		y, ok := layout.place(300, 220, i != 0)
		if !ok || y != 220-float32(i)*38 {
			t.Fatalf("plate %d placed at %v, visible=%v", i, y, ok)
		}
	}
	if _, ok := layout.place(310, 218, false); ok {
		t.Error("ambient label covered target")
	}
	if y, ok := layout.place(500, 218, false); !ok || y != 218 {
		t.Error("unobstructed label lost")
	}
}
