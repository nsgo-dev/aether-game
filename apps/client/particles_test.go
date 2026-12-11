package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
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
		{Kind: protocol.EventCastHit, ToX: 2, ToZ: 2, Label: "Ember Bolt"},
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

	if len(ps.oneShots) < len(events)+1 {
		t.Fatalf("expected at least %d one-shot emitters (including caster muzzle flashes), got %d", len(events)+1, len(ps.oneShots))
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

func TestParticleSystemActionsPotionsWeaponAndProgression(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}
	peer := netplay.PeerID(7)
	pos := math3d.Vec3{}

	// Initial grounded state + verify all 10 weapon models & magic offhands emit particles!
	ps.UpdatePeer(peer, pos, 0, 0, 0, 0, 0, nil)
	for _, wk := range []string{"sword", "dagger", "frost", "astral", "staff", "wand", "hammer", "axe1h", "bow", "handbow"} {
		ps.UpdatePeerWeaponPose(peer, wk, "grimoire", 0, 1, math3d.Vec3{X: 0.3, Y: 0.9, Z: 0.2}, math3d.Vec3{X: 0.3, Y: 1.5, Z: 0.4}, 0.16, true, math3d.Vec3{X: -0.3, Y: 0.9, Z: 0.2}, true)
		for range 6 {
			ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, pos, right, up, false)
		}
		if ps.addCount == 0 {
			t.Fatalf("weapon %q: expected active weapon + offhand particles, got 0", wk)
		}
	}

	// Trigger Dash -> Jump -> Airborne peak -> Landing -> Down -> Revive
	ps.UpdatePeer(peer, pos, 0, 0, 9.0, protocol.PlayerFlagDashing, 0, nil)
	if len(ps.oneShots) == 0 {
		t.Fatalf("expected dash burst one-shot")
	}
	ps.oneShots = ps.oneShots[:0]
	ps.UpdatePeer(peer, math3d.Vec3{Y: 1.8}, 0, 0, 3.0, protocol.PlayerFlagAirborne, 0, nil)
	if len(ps.oneShots) == 0 {
		t.Fatalf("expected jump takeoff dust burst")
	}
	ps.oneShots = ps.oneShots[:0]
	ps.UpdatePeer(peer, math3d.Vec3{Y: 0}, 0, 0, 0, 0, 0, nil)
	if len(ps.oneShots) == 0 {
		t.Fatalf("expected landing impact dust burst")
	}
	ps.oneShots = ps.oneShots[:0]
	ps.UpdatePeer(peer, pos, 0, 0, 0, protocol.PlayerFlagDown, 0, nil)
	ps.UpdatePeer(peer, pos, 0, 0, 0, 0, 0, nil)
	if len(ps.oneShots) == 0 {
		t.Fatalf("expected revive pillar burst")
	}

	// Potions, Enhancement, Celebration, Teleport, StackResolve & ranged muzzle flash
	ps.SpawnPotionBurst(0, 0, 0, false)
	ps.SpawnPotionBurst(0, 0, 0, true)
	ps.SpawnEnhanceBurst(0, 0, 0)
	ps.SpawnCelebrationBurst(0, 0, 0)
	ps.SpawnTeleportWarpPos(0, 0, 0)
	ps.SpawnVictoryFireworks(0, -6, 0, 0, 0)
	ps.SpawnCombatEvent(protocol.CombatEvent{
		Kind: protocol.EventStackResolve, ToX: 0, ToZ: -4, Label: "Tidal Stack",
	})
	before := len(ps.oneShots)
	ps.SpawnCombatEvent(protocol.CombatEvent{
		Kind: protocol.EventCastHit, FromX: 0, FromZ: 0, ToX: 6, ToZ: 0, Label: "Frost Lance",
	})
	if len(ps.oneShots) < before+2 {
		t.Fatalf("expected both ranged caster muzzle flash and target impact burst")
	}

	for range 10 {
		ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, pos, right, up, false)
	}
	if ps.addCount == 0 {
		t.Fatalf("expected active weapon/action/progression particles")
	}
}

func TestParticleSystemBossTelegraphAndMonsters(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	ps.setupAmbient([3]float32{0, 0, 0}, nil, nil)
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}
	focus := math3d.Vec3{}

	boss := protocol.BossSnapshot{
		HP:                500,
		MaxHP:             1000,
		X:                 0,
		Z:                 -6,
		CastName:          "Abyssal Maelstrom",
		Flags:             protocol.BossFlagInterruptible | protocol.BossFlagShielded | protocol.BossFlagExposed,
		TelegraphKind:     protocol.TelegraphAvoid,
		TelegraphX:        1,
		TelegraphZ:        -3,
		TelegraphRadius:   4.2,
		TelegraphProgress: 0.7,
	}
	ps.UpdateBossAndTelegraph(protocol.ZoneDungeon, 1, boss)

	adds := []protocol.AddSnapshot{
		{EntityID: 101, Kind: 1, Element: protocol.ElementEmber, HP: 100, MaxHP: 100, X: 2, Z: -2},
		{EntityID: 102, Kind: 3, Element: protocol.ElementStorm, HP: 100, MaxHP: 100, X: -2, Z: -2},
		{EntityID: 103, Kind: 4, Element: protocol.ElementFrost, HP: 200, MaxHP: 200, X: 0, Z: -4},
	}
	ps.UpdateAdds(adds, focus)
	for range 10 {
		ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneDungeon, 1, focus, right, up, false)
	}
	if ps.addCount == 0 {
		t.Fatalf("expected Boss, Telegraph, and Monster aura particles")
	}

	// Killing add 101 should spawn an elemental death shatter burst.
	ps.oneShots = ps.oneShots[:0]
	ps.UpdateAdds(adds[1:], focus)
	if len(ps.oneShots) == 0 {
		t.Fatalf("expected monster death shatter burst when add 101 was slain")
	}
}

func TestParticleSystemLandmarksAtmosphereAndPedestal(t *testing.T) {
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatalf("newParticleSystem3D: %v", err)
	}
	ps.setupAmbient([3]float32{0, 0, 0}, nil, nil)
	ps.setupWorldLandmarks(worldLandmarkAnchors{
		ruinsY:        0,
		lanterns:      []math3d.Vec3{{X: 14, Y: 2.8, Z: 0}},
		frostCrystals: []math3d.Vec3{{X: -140, Y: 27, Z: -145}},
		windCurrentY:  make([]float32, len(world.WindCurrents)),
		waypointY:     make([]float32, len(world.Waypoints)),
		skyseedY:      make([]float32, len(world.Skyseeds)),
		chestY:        make([]float32, len(world.Chests)),
	})
	right := math3d.Vec3{X: 1}
	up := math3d.Vec3{Y: 1}

	// Initial masks, then flip waypoint/skyseed/chest bits to verify instant discovery bursts!
	ps.UpdateWorldMasks(0, 0, 0)
	ps.oneShots = ps.oneShots[:0]
	ps.UpdateWorldMasks(1, 1, 1)
	if len(ps.oneShots) < 3 {
		t.Fatalf("expected 3 discovery bursts (waypoint + skyseed + chest), got %d", len(ps.oneShots))
	}

	// Weather atmosphere: Clear biome motes, Snow flurries, and Storm lightning burst.
	ps.UpdateAtmosphere(protocol.ZoneHub, world.BiomeWindrise, weatherBlend{activeSkyKind: WeatherClear}, math3d.Vec3{})
	for range 10 {
		ps.StepAndUpload(nil, 50*time.Millisecond, protocol.ZoneHub, 0, math3d.Vec3{}, right, up, false)
	}
	if ps.addCount == 0 {
		t.Fatalf("expected Hub landmark + biome atmosphere particles")
	}

	ps.oneShots = ps.oneShots[:0]
	ps.UpdateAtmosphere(protocol.ZoneHub, world.BiomeDragonfrost, weatherBlend{activeSkyKind: WeatherStorm, stormFlash: 0.9}, math3d.Vec3{})
	if len(ps.oneShots) == 0 {
		t.Fatalf("expected storm lightning flash electric burst")
	}

	// Character Select / Create Showcase Pedestal mode.
	for range 10 {
		ps.StepAndUploadPedestalOnly(nil, 50*time.Millisecond, math3d.Vec3{}, netplay.PeerID(1), right, up, false)
	}
	if ps.addCount == 0 {
		t.Fatalf("expected showcase pedestal sparkles in char select mode")
	}
}
