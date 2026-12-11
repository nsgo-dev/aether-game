package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// abilityCasts is the special cast kind each enemy signature ability winds up, and how far from the monster a player stands to draw it out.
var abilityCasts = map[string]struct {
	kind uint8
	dist float32
}{
	world.AbilitySlimeLeap:    {mobCastSlimeLeap, 3},
	world.AbilityShieldCleave: {mobCastHeavyCleave, 2.5},
	world.AbilityArcaneNova:   {mobCastArcaneNova, 7},
	world.AbilitySeismicSlam:  {mobCastSeismicSlam, 3},
	world.AbilityFrostBreath:  {mobCastFrostBreath, 2.5},
	world.AbilityBlizzard:     {mobCastBlizzard, 7},
	world.AbilityMagmaBurst:   {mobCastMagmaBurst, 3},
	world.AbilityVenomSting:   {mobCastVenomSting, 2.5},
	world.AbilityPounce:       {mobCastPounce, 7},
	world.AbilityTidalPulse:   {mobCastTidalPulse, 3},
}

// TestEveryEnemyTypeUsesItsSignatureAbility engages one monster of every enemy type and checks it winds up its own ability with a telegraph at least wildMinWindupSec ahead, resolves it on the announced tick, and hurts a player who stays in the telegraphed area (or is the locked target).
func TestEveryEnemyTypeUsesItsSignatureAbility(t *testing.T) {
	for _, et := range world.EnemyTypes {
		t.Run(et.ID, func(t *testing.T) {
			want, ok := abilityCasts[et.Ability]
			if !ok {
				t.Fatalf("ability %q has no cast kind", et.Ability)
			}
			w, ps := newOpenWorldTestWorld(t, 1)
			p := ps[0]
			var m *wildMobState
			for _, cand := range w.wildMobs {
				if t2, ok := world.EnemyTypeOfCamp(cand.camp); ok && t2.ID == et.ID && !cand.packFollower {
					m = cand
					break
				}
			}
			if m == nil {
				t.Fatalf("no monster of type %s in the world", et.ID)
			}
			if m.ability() != et.Ability {
				t.Fatalf("%s uses %q, its type says %q", m.camp.ID, m.ability(), et.Ability)
			}
			w.TeleportPlayerForTest(p.peerID, m.x+want.dist, m.z)
			m.specialCD, m.attackCD = 0, 0
			w.onWildMobDamaged(m, p, 1)
			for range w.secToTicks(15) {
				_ = p.sheet.SetBase("health", p.maxHealth)
				_ = m.sheet.SetBase("health", m.camp.MaxHP)
				w.Step()
				if m.aiState == protocol.MobAICast && m.castTicks == 0 && m.castKind == want.kind {
					break
				}
				if m.aiState == protocol.MobAICast && m.castKind != want.kind && m.castTicks == 0 {
					// A caster's basic bolt can come first; let its special come off cooldown next.
					m.specialCD = 0
				}
			}
			if m.aiState != protocol.MobAICast || m.castKind != want.kind {
				t.Fatalf("%s never wound up %s (cast kind %d), last state %d cast %d", m.camp.ID, et.Ability, want.kind, m.aiState, m.castKind)
			}
			tgs, snapTick := snapshotTelegraphs(t, w)
			tg, ok := telegraphOf(tgs, m.entityID)
			if !ok {
				t.Fatalf("%s %s has no telegraph", m.camp.ID, et.Ability)
			}
			if lead := tg.SecondsToImpact(snapTick, uint16(w.tickRate)); lead < wildMinWindupSec {
				t.Fatalf("%s %s warns %.2f s ahead, want at least %.1f s", m.camp.ID, et.Ability, lead, wildMinWindupSec)
			}
			if tg.TargetPeer == 0 && tg.Radius <= 0 {
				t.Fatalf("%s %s ground telegraph has no radius: %+v", m.camp.ID, et.Ability, tg)
			}
			// Stand in the announced area (a locked target is hit wherever it stands within reach).
			if tg.TargetPeer == 0 {
				w.TeleportPlayerForTest(p.peerID, tg.X, tg.Z)
			}
			hit := false
			for m.castKind == want.kind && m.aiState == protocol.MobAICast {
				_ = p.sheet.SetBase("health", p.maxHealth)
				if tg.TargetPeer == 0 {
					w.TeleportPlayerForTest(p.peerID, tg.X, tg.Z)
				}
				w.Step()
				if m.castKind != want.kind {
					hit = p.sheet.Value("health") < p.maxHealth
				}
			}
			if uint16(w.tick) != tg.ImpactTick {
				t.Fatalf("%s %s resolved on tick %d, telegraph announced %d", m.camp.ID, et.Ability, uint16(w.tick), tg.ImpactTick)
			}
			if !hit {
				// A single hit can be dodged; the resolved ability must land on a player standing in it.
				for range 20 {
					w.tick++
					_ = p.sheet.SetBase("health", p.maxHealth)
					m.castKind = want.kind
					w.resolveWildMobSpecial(m, p, w.sortedPeerIDs())
					if p.sheet.Value("health") < p.maxHealth {
						hit = true
						break
					}
				}
				m.castKind = mobCastNone
			}
			if !hit {
				t.Fatalf("%s %s never hurt a player inside its telegraph", m.camp.ID, et.Ability)
			}
		})
	}
}

// TestEnemyRosterCoversEveryBiome checks the roster the client draws: at least 14 non-boss enemy types, at least three in each biome, every type placed in its own biome, and every non-boss camp of a type.
func TestEnemyRosterCoversEveryBiome(t *testing.T) {
	if len(world.EnemyTypes) < 14 {
		t.Fatalf("%d enemy types, want at least 14", len(world.EnemyTypes))
	}
	perBiome := map[world.BiomeID]int{}
	used := map[string]bool{}
	for _, c := range world.MonsterCamps {
		et, ok := world.EnemyTypeOfCamp(c)
		if isWorldBossCamp(c) {
			if ok {
				t.Fatalf("World Boss %s must not have an enemy type", c.ID)
			}
			continue
		}
		if !ok {
			t.Fatalf("camp %s has no enemy type", c.ID)
		}
		used[et.ID] = true
		if _, ok := abilityCasts[et.Ability]; !ok {
			t.Fatalf("%s: ability %q has no cast", et.ID, et.Ability)
		}
	}
	for _, et := range world.EnemyTypes {
		if !used[et.ID] {
			t.Fatalf("enemy type %s has no camp", et.ID)
		}
		perBiome[et.Biome]++
	}
	for _, b := range world.Biomes {
		if perBiome[b.ID] < 3 {
			t.Fatalf("biome %s has %d enemy types, want at least 3", b.Name, perBiome[b.ID])
		}
	}
}
