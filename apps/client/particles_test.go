package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/particles"
)

func TestParticleSystemAllMountsAndSummonBurst(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}
	pos := math3d.Vec3{X: 0, Y: 0, Z: 0}
	peer := netplay.PeerID(1)
	// First call initializes peer tracking without a spurious join burst.
	ps.UpdatePeer(peer, pos, 0, 0, 0, 0, 0, nil)

	for mountID := uint8(1); mountID <= 5; mountID++ {
		ps.oneShots = ps.oneShots[:0]
		ps.UpdatePeer(peer, pos, 0, 0, 6.5, 0, mountID, nil)
		// Mounting from another ID must spawn an immediate summon burst.
		if len(ps.oneShots) == 0 {
			t.Fatalf("mount %d: expected summon burst one-shot emitter", mountID)
		}
		for range 12 {
			ps.UpdatePeer(peer, pos, 0, 0, 6.5, 0, mountID, nil)
			ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, pos, right, up, false)
		}
		total := ps.addCount + ps.alphaCount
		if total == 0 {
			t.Fatalf("mount %d: expected active mount particles, got 0", mountID)
		}
		if len(ps.addScratch) != int(ps.addCount)*particles.ParticleInstanceStride {
			t.Fatalf("mount %d: addScratch len=%d want %d", mountID, len(ps.addScratch), int(ps.addCount)*particles.ParticleInstanceStride)
		}
		if len(ps.alphaScratch) != int(ps.alphaCount)*particles.ParticleInstanceStride {
			t.Fatalf("mount %d: alphaScratch len=%d want %d", mountID, len(ps.alphaScratch), int(ps.alphaCount)*particles.ParticleInstanceStride)
		}
	}

	// Dismounting must also spawn a burst and clear continuous mount emitters.
	ps.oneShots = ps.oneShots[:0]
	ps.UpdatePeer(peer, pos, 0, 0, 0, 0, 0, nil)
	if len(ps.oneShots) == 0 {
		t.Fatalf("dismount: expected dismount burst one-shot emitter")
	}
}

func TestParticleSystemBuffAuras(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}
	pos := math3d.Vec3{}

	kinds := []uint8{
		protocol.BuffAbyssalCurse,
		protocol.BuffSolarBurn,
		protocol.BuffElixirFury,
		protocol.BuffArcaneSurge,
		protocol.BuffSanctuaryHoT,
		protocol.BuffAegisShield,
		protocol.BuffSanctuaryBlessing,
	}
	for i, kind := range kinds {
		peer := netplay.PeerID(10 + i)
		buffs := []protocol.BuffView{{Kind: kind, RemainingSec: 8}}
		for range 10 {
			ps.UpdatePeer(peer, pos, 0, 0, 0, 0, 0, buffs)
			ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, pos, right, up, false)
		}
		if ps.addCount+ps.alphaCount == 0 {
			t.Fatalf("buff kind %d: expected aura particles, got 0", kind)
		}
	}
}

func TestParticleSystemCombatAndLevelUpAutoPrune(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}
	focus := math3d.Vec3{}

	events := []protocol.CombatEvent{
		{Kind: protocol.EventCastHit, ToX: 2, ToZ: 2, Label: "Pyro Bolt"},
		{Kind: protocol.EventCritHit, ToX: 3, ToZ: 1, Label: "Frost Lance"},
		{Kind: protocol.EventReaction, ToX: 4, ToZ: 0, Label: "Vaporize"},
		{Kind: protocol.EventSkillBurst, ToX: 0, ToZ: -2, Label: "Astral Nova"},
		{Kind: protocol.EventHeal, ToX: -1, ToZ: 1, Label: "Sanctuary"},
		{Kind: protocol.EventTaunt, FromX: 0, FromZ: 0, Label: "Vanguard Roar"},
		{Kind: protocol.EventLootDrop, ToX: 1, ToZ: -1, Label: "Relic"},
	}
	for _, ev := range events {
		ps.SpawnCombatEvent(ev)
	}
	ps.SpawnLevelUpPos(0, 0, 0)

	if len(ps.oneShots) != len(events)+1 {
		t.Fatalf("expected %d one-shot emitters, got %d", len(events)+1, len(ps.oneShots))
	}

	ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneDungeon, 0, focus, right, up, false)
	if ps.addCount == 0 {
		t.Fatalf("expected active combat burst particles immediately after spawn")
	}

	// Step past maximum one-shot lifetime (~2s) and verify every emitter auto-prunes.
	for range 60 {
		ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneDungeon, 0, focus, right, up, false)
	}
	if len(ps.oneShots) != 0 {
		t.Fatalf("expected all one-shot emitters to auto-prune, %d remain", len(ps.oneShots))
	}
}

func TestParticleSystemWorldAmbientZoneSwitchAndVFXOff(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	ps.setupAmbient(
		[3]float32{0, 0, 0},
		[]math3d.Vec3{{X: -3.2, Y: 1.95, Z: -3.8}, {X: 3.2, Y: 1.95, Z: -3.8}},
		[]math3d.Vec3{{X: 8, Y: 4.1, Z: -6}},
	)
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}
	hubFocus := math3d.Vec3{X: 0, Y: 1, Z: -3.8}

	for range 15 {
		ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, hubFocus, right, up, false)
	}
	if ps.addCount == 0 || ps.alphaCount == 0 {
		t.Fatalf("hub ambient: expected both additive and alpha particles, got add=%d alpha=%d", ps.addCount, ps.alphaCount)
	}

	// Switching to Dungeon wings 0, 1, 2 should emit wing-specific ambient particles.
	for wing := uint8(0); wing < 3; wing++ {
		for range 12 {
			ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneDungeon, wing, math3d.Vec3{}, right, up, false)
		}
		if ps.addCount+ps.alphaCount == 0 {
			t.Fatalf("dungeon wing %d: expected ambient particles, got 0", wing)
		}
	}

	// Turning VFX off must immediately suppress all emitted GPU instances.
	ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, hubFocus, right, up, true)
	if ps.addCount != 0 || ps.alphaCount != 0 {
		t.Fatalf("vfxOff=true: expected 0 particles, got add=%d alpha=%d", ps.addCount, ps.alphaCount)
	}
}
