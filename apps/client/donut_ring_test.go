package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestDonutSafeRingUsesTheSnapshotInnerRadius(t *testing.T) {
	boss := protocol.BossSnapshot{
		TelegraphKind:        protocol.TelegraphShockwave,
		TelegraphX:           3,
		TelegraphZ:           -7,
		TelegraphRadius:      10.5,
		TelegraphInnerRadius: 6.5,
	}
	got, ok := donutSafeRingMat4(boss)
	if !ok {
		t.Fatal("a shockwave with an inner radius must draw its safe ring")
	}
	if want := groundRingMat4(3, 0.11, -7, 6.5, 0); got != want {
		t.Fatalf("safe ring transform = %v, want the ring at the snapshot's 6.5 m inner radius %v", got, want)
	}
	// Scale lives on the X and Z basis vectors of the ring transform.
	if got[0] != 6.5 || got[6] != 6.5 {
		t.Fatalf("safe ring scale = (%v, %v), want 6.5", got[0], got[6])
	}

	boss.TelegraphInnerRadius = 0
	if _, ok := donutSafeRingMat4(boss); ok {
		t.Fatal("no safe ring may be drawn when the snapshot carries no inner radius")
	}
	boss.TelegraphInnerRadius = 4
	boss.TelegraphKind = protocol.TelegraphAvoid
	if _, ok := donutSafeRingMat4(boss); ok {
		t.Fatal("only a shockwave donut draws a safe ring")
	}
}
