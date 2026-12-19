package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/particles"
	"github.com/nsgo-dev/nsgo/core"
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

// Every skill in data/classes.yaml and every reaction in data/combat_rules.yaml has its own effect: a color pair no other entry uses and a valid silhouette.
func TestSkillVFXTableCoversEverySkillAndReaction(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := data.LoadCombatRules()
	if err != nil {
		t.Fatal(err)
	}
	skills := map[string]bool{}
	for _, c := range b.Classes.Classes {
		for _, sk := range c.Skills {
			skills[sk.ID] = true
			if _, ok := skillVFX[sk.ID]; !ok {
				t.Errorf("skill %q (%s) has no VFX definition", sk.ID, sk.Label)
			}
		}
	}
	if len(skills) != 18 || len(skillVFX) != len(skills) {
		t.Errorf("classes.yaml has %d skills, skillVFX has %d entries; want 18 each", len(skills), len(skillVFX))
	}
	for id := range skillVFX {
		if !skills[id] {
			t.Errorf("skillVFX entry %q is not a skill in classes.yaml", id)
		}
	}
	for _, r := range rules.Reactions {
		if _, ok := reactionVFX[r.ID]; !ok {
			t.Errorf("reaction %q has no VFX definition", r.ID)
		}
	}
	if len(reactionVFX) != len(rules.Reactions) {
		t.Errorf("reactionVFX has %d entries, combat_rules.yaml %d reactions", len(reactionVFX), len(rules.Reactions))
	}

	type colors struct{ core, edge uint32 }
	seen := map[colors]string{}
	check := func(key string, d vfxDef) {
		if d.Shape < vfxSpark || d.Shape > vfxBeam || d.Count <= 0 || d.Radius <= 0 {
			t.Errorf("%s: invalid definition %+v", key, d)
		}
		if d.Core == d.Edge {
			t.Errorf("%s: core and edge colors are the same", key)
		}
		c := colors{d.Core, d.Edge}
		if other, dup := seen[c]; dup {
			t.Errorf("%s and %s share the color pair %06x/%06x", key, other, d.Core, d.Edge)
		}
		seen[c] = key
	}
	for id, d := range skillVFX {
		check("skill "+id, d)
	}
	for id, d := range reactionVFX {
		check("reaction "+id, d)
	}
	// Within one class every skill also reads differently by silhouette or trail.
	for _, c := range b.Classes.Classes {
		type look struct {
			shape vfxShape
			trail bool
		}
		looks := map[look]string{}
		for _, sk := range c.Skills {
			d := skillVFX[sk.ID]
			l := look{d.Shape, d.Trail}
			if other, dup := looks[l]; dup {
				t.Errorf("class %s: %s and %s share silhouette %d (trail %v)", c.ID, sk.ID, other, d.Shape, d.Trail)
			}
			looks[l] = sk.ID
		}
	}
}

// The labels the server puts on combat events resolve to the right table entry, and spawning one plays its effect.
func TestVFXForEventResolvesServerLabels(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	kindFor := map[data.SkillKind]uint8{
		data.SkillDamage: protocol.EventCastHit, data.SkillTaunt: protocol.EventTaunt, data.SkillSelfBuff: protocol.EventAbsorb,
		data.SkillInterrupt: protocol.EventInterrupt, data.SkillHealAlly: protocol.EventHeal, data.SkillDispel: protocol.EventDispel,
		data.SkillPartyBuff: protocol.EventHeal, data.SkillAoE: protocol.EventSkillBurst, data.SkillBurst: protocol.EventSkillBurst,
	}
	ps, err := newParticleSystem3D(nil, nil, nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range b.Classes.Classes {
		for _, sk := range c.Skills {
			ev := protocol.CombatEvent{Kind: kindFor[sk.Kind], FromX: 0, FromZ: 0, ToX: 6, ToZ: 2, Label: sk.Label}
			def, key, ok := vfxForEvent(ev)
			if !ok || key != sk.ID || def != skillVFX[sk.ID] {
				t.Errorf("event %q (kind %d) resolved to %q ok=%v, want %q", sk.Label, ev.Kind, key, ok, sk.ID)
			}
			before := len(ps.oneShots)
			ps.SpawnCombatEvent(ev)
			if len(ps.oneShots) == before {
				t.Errorf("%s: SpawnCombatEvent spawned no effect", sk.ID)
			}
			ps.oneShots = ps.oneShots[:0]
		}
		// The combo finisher carries a " III" suffix.
		first := c.Skills[0]
		if _, key, ok := vfxForEvent(protocol.CombatEvent{Kind: protocol.EventCritHit, Label: first.Label + " III"}); !ok || key != first.ID {
			t.Errorf("combo finisher of %q resolved to %q ok=%v", first.Label, key, ok)
		}
	}
	if _, key, ok := vfxForEvent(protocol.CombatEvent{Kind: protocol.EventDispel, Label: "Dispelled x2"}); !ok || key != "purify-pulse" {
		t.Errorf("dispel event resolved to %q ok=%v, want purify-pulse", key, ok)
	}
	rules, err := data.LoadCombatRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules.Reactions {
		def, key, ok := vfxForEvent(protocol.CombatEvent{Kind: protocol.EventReaction, Label: r.Label})
		if !ok || key != r.ID || def != reactionVFX[r.ID] {
			t.Errorf("reaction %q resolved to %q ok=%v", r.Label, key, ok)
		}
	}
	// Monster casts and periodic ticks keep their generic effects.
	if _, _, ok := vfxForEvent(protocol.CombatEvent{Kind: protocol.EventSkillBurst, Label: "震地重击"}); ok {
		t.Errorf("a monster cast label must not resolve to a player skill effect")
	}
	if _, _, ok := vfxForEvent(protocol.CombatEvent{Kind: protocol.EventDoTTick, Label: "Solar Burn"}); ok {
		t.Errorf("a DoT tick must keep the generic tick effect")
	}
}

// Each silhouette builds a differently shaped emitter: cones and beams start at the caster, meteors fall from above, rings and columns sit on the ground, and the colors come from the definition.
func TestVFXEmitterConfigFollowsShape(t *testing.T) {
	ev := protocol.CombatEvent{Kind: protocol.EventCastHit, FromX: 1, FromZ: 1, ToX: 9, ToZ: 5}
	for id, def := range skillVFX {
		cfg := vfxEmitterConfig(def, ev, false, 1)
		if got := cfg.ColorCurve[1].Color; got != core.RGBA(def.Core, 0.92) {
			t.Errorf("%s: core color %v, want %06x", id, got, def.Core)
		}
		if got := cfg.ColorCurve[2].Color; got != core.RGBA(def.Edge, 0.7) {
			t.Errorf("%s: edge color %v, want %06x", id, got, def.Edge)
		}
		if def.Trail != (cfg.Billboard == particles.BillboardStretched) {
			t.Errorf("%s: trail %v but billboard %v", id, def.Trail, cfg.Billboard)
		}
		switch def.Shape {
		case vfxCone:
			if cfg.Position.X != ev.FromX || cfg.Position.Z != ev.FromZ || cfg.Direction.X <= 0 {
				t.Errorf("%s: cone must start at the caster aimed at the target, got pos %v dir %v", id, cfg.Position, cfg.Direction)
			}
		case vfxMeteor:
			if cfg.Position.Y < 5 || cfg.Direction.Y >= 0 {
				t.Errorf("%s: meteor must fall from above, got pos %v dir %v", id, cfg.Position, cfg.Direction)
			}
		case vfxRing, vfxColumn, vfxDome, vfxSpiral:
			if cfg.Position.Y > 0.5 || cfg.Position.X != ev.ToX {
				t.Errorf("%s: ground effect must sit on the ground at the target, got %v", id, cfg.Position)
			}
		}
	}
	crit := vfxEmitterConfig(skillVFX["arcane-bolt"], ev, true, 1)
	normal := vfxEmitterConfig(skillVFX["arcane-bolt"], ev, false, 1)
	if crit.MaxParticles <= normal.MaxParticles || crit.SizeMax <= normal.SizeMax {
		t.Errorf("a critical hit must spawn a larger effect")
	}
}

// Ground decals use the shape, center and radii the server sent (after wire rounding), follow the player a locked telegraph targets, and size their meshes to those radii.
func TestTelegraphDecalsMatchTelegraphData(t *testing.T) {
	const tick = 1000
	sent := []protocol.Telegraph{
		{EntityID: 9000, Shape: protocol.TelegraphAvoid, X: 12.34, Z: -7.81, Radius: 6.5, ImpactTick: protocol.TelegraphImpactTick(tick + 45), TotalSec: 3},
		{EntityID: 9000, Shape: protocol.TelegraphShockwave, X: 0, Z: 0, Radius: 14, InnerRadius: 5.2, ImpactTick: protocol.TelegraphImpactTick(tick + 30), TotalSec: 2},
		{EntityID: 9000, TargetPeer: 2, Shape: protocol.TelegraphStack, X: 1, Z: 1, Radius: 3, ImpactTick: protocol.TelegraphImpactTick(tick + 60), TotalSec: 4},
		{EntityID: 9000, TargetPeer: 3, Shape: protocol.TelegraphTankBuster, Radius: 4, ImpactTick: protocol.TelegraphImpactTick(tick + 15), TotalSec: 2},
		{EntityID: 9000, TargetPeer: 2, Shape: protocol.TelegraphTargeted, ImpactTick: protocol.TelegraphImpactTick(tick + 20), TotalSec: 1.5},
		{EntityID: 4242, Shape: protocol.TelegraphAvoid, X: 80, Z: 120, Radius: 4, ImpactTick: protocol.TelegraphImpactTick(tick + 30)},
		{EntityID: 4243, TargetPeer: 99, Shape: protocol.TelegraphTankBuster, Radius: 2, ImpactTick: protocol.TelegraphImpactTick(tick + 30), TotalSec: 2},
	}
	tgs, err := protocol.DecodeTelegraphs(nil, protocol.AppendTelegraphs(nil, sent))
	if err != nil {
		t.Fatal(err)
	}
	players := []protocol.PlayerSnapshot{{PeerID: 2, X: 3.5, Z: -2}, {PeerID: 3, X: -6, Z: 4}}
	decals := telegraphDecals(nil, tgs, players, tick, 30)
	if len(decals) != len(tgs)-1 {
		t.Fatalf("got %d decals for %d telegraphs (one target missing)", len(decals), len(tgs))
	}
	for i, d := range decals {
		tg := tgs[i]
		if d.Shape != tg.Shape || d.EntityID != tg.EntityID || d.InnerRadius != tg.InnerRadius {
			t.Errorf("decal %d: %+v does not match telegraph %+v", i, d, tg)
		}
		wantX, wantZ, wantR := tg.X, tg.Z, tg.Radius
		for _, p := range players {
			if tg.TargetPeer != 0 && uint32(p.PeerID) == tg.TargetPeer {
				wantX, wantZ = p.X, p.Z
			}
		}
		if tg.TargetPeer != 0 && wantR == 0 {
			wantR = targetedMarkerRadius
		}
		if d.X != wantX || d.Z != wantZ || d.Radius != wantR {
			t.Errorf("decal %d at (%v,%v) r=%v, want (%v,%v) r=%v", i, d.X, d.Z, d.Radius, wantX, wantZ, wantR)
		}
		wantFill := float32(0.5)
		if tg.TotalSec > 0 {
			wantFill = 1 - tg.SecondsToImpact(tick, 30)/tg.TotalSec
		}
		if math.Abs(float64(d.Fill-wantFill)) > 1e-5 {
			t.Errorf("decal %d fill %v, want %v", i, d.Fill, wantFill)
		}

		g := decalGeometryFor(d, 2)
		if g.EdgeRadius != d.Radius || g.Edge[0] != d.Radius || g.Edge[6] != d.Radius || g.Edge[12] != d.X || g.Edge[14] != d.Z {
			t.Errorf("decal %d edge ring %v does not match radius %v at (%v,%v)", i, g.Edge, d.Radius, d.X, d.Z)
		}
		if d.Shape == protocol.TelegraphTargeted {
			if g.HasDisc {
				t.Errorf("decal %d: a targeted ability without splash must not fill a disc", i)
			}
		} else if !g.HasDisc || g.Disc[0] != d.Radius || g.Disc[10] != d.Radius || g.Disc[12] != d.X || g.Disc[14] != d.Z {
			t.Errorf("decal %d disc %v does not match radius %v at (%v,%v)", i, g.Disc, d.Radius, d.X, d.Z)
		}
		if d.Shape == protocol.TelegraphShockwave {
			if !g.HasSafe || g.SafeRadius != d.InnerRadius || g.Safe[0] != d.InnerRadius {
				t.Errorf("decal %d: donut safe ring %v, want inner radius %v", i, g.SafeRadius, d.InnerRadius)
			}
			if g.ProgressRadius < d.InnerRadius || g.ProgressRadius > d.Radius {
				t.Errorf("decal %d: donut progress ring %v outside [%v, %v]", i, g.ProgressRadius, d.InnerRadius, d.Radius)
			}
		} else if g.HasSafe {
			t.Errorf("decal %d: only a donut has a safe ring", i)
		}
		if g.Disc[13] != 2+0.045 && g.HasDisc {
			t.Errorf("decal %d: disc height %v, want the ground height", i, g.Disc[13])
		}
	}
	if !hasDecalFor(decals, 4242) || hasDecalFor(decals, 4243) {
		t.Errorf("hasDecalFor must report the wild monster's decal and skip the one whose target left")
	}
}
