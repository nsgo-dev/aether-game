package world_test

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestFourBiomeContinentTerrainAndLandmarks(t *testing.T) {
	hm := world.OverworldTerrain()
	if hm == nil {
		t.Fatalf("OverworldTerrain returned nil")
	}

	// Sanctuary Town plaza at (0, 0) must stay flat around Y=0.
	if h := world.GroundHeight(hm, 0, 0); math.Abs(float64(h)) > 0.05 {
		t.Fatalf("Sanctuary plaza height = %.3f, want ~0", h)
	}

	// Each biome center must map to its expected BiomeID and normalized weights.
	for _, b := range world.Biomes {
		got := world.BiomeAt(b.CenterX, b.CenterZ)
		if got.ID != b.ID {
			t.Fatalf("BiomeAt(%.1f, %.1f) = %v, want %v", b.CenterX, b.CenterZ, got.ID, b.ID)
		}
		w := world.BiomeWeights(b.CenterX, b.CenterZ)
		sum := w[0] + w[1] + w[2] + w[3]
		if math.Abs(float64(sum-1.0)) > 0.01 {
			t.Fatalf("BiomeWeights sum = %.4f, want 1.0", sum)
		}
	}

	// Dragonfrost Peaks must rise significantly above Sanctuary Town.
	if fh := world.GroundHeight(hm, -175, -175); fh < 10.0 {
		t.Fatalf("Dragonfrost peak height = %.2f, expected elevated alpine peak >= 10m", fh)
	}

	// Verify continent exploration capacities fit cleanly within uint16 bitmasks.
	if len(world.Waypoints) != 8 || len(world.Chests) != 16 || len(world.Skyseeds) != 12 || len(world.WindCurrents) != 6 {
		t.Fatalf("unexpected landmark counts: wp=%d chests=%d skyseeds=%d winds=%d",
			len(world.Waypoints), len(world.Chests), len(world.Skyseeds), len(world.WindCurrents))
	}
	if len(world.MonsterCamps) < 20 {
		t.Fatalf("expected >= 20 monster camps across 4 biomes, got %d", len(world.MonsterCamps))
	}
}

func TestGroundHeightMatchesHeightAt(t *testing.T) {
	hm := world.OverworldTerrain()
	coords := [][2]float32{
		{0, 0}, {12.5, -8.3}, {-36, -24}, {38, 22}, {-175, -175}, {202, -142},
		{-320, -320}, {320, 320}, {-320, 320}, {320, -320}, // exact edges
		{-321, 0}, {0, 321}, {999, -999}, // out of bounds
	}
	for _, pt := range coords {
		got := world.GroundHeight(hm, pt[0], pt[1])
		want, ok := hm.HeightAt(pt[0], pt[1])
		if !ok {
			want = 0
		}
		if math.Abs(float64(got-want)) > 1e-5 {
			t.Fatalf("GroundHeight(%.1f, %.1f) = %g, HeightAt = %g", pt[0], pt[1], got, want)
		}
	}
}

func BenchmarkOverworldTerrain(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = world.OverworldTerrain()
	}
}

func BenchmarkGroundHeight(b *testing.B) {
	hm := world.OverworldTerrain()
	b.ReportAllocs()
	b.ResetTimer()
	var sink float32
	for i := range b.N {
		x := float32((i%120)-60) * 2.3
		z := float32(((i/120)%120)-60) * 2.3
		sink += world.GroundHeight(hm, x, z)
	}
	_ = sink
}

func BenchmarkBiomeAtTown(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = world.BiomeAt(12.5, -8.3)
	}
}

// campMidLevel is the middle of a camp's level range.
func campMidLevel(c world.MonsterCampDef) float64 {
	return (float64(c.Level) + float64(max(c.Level, c.MaxLevel))) / 2
}

func TestMonsterCampsCoverEveryBiomeWithDistanceBandedLevels(t *testing.T) {
	if len(world.MonsterCamps) < 24 {
		t.Fatalf("want at least 24 camps, got %d", len(world.MonsterCamps))
	}
	perBiome := map[world.BiomeID]int{}
	levelSum := map[world.BiomeID]float64{}
	ids := map[string]bool{}
	for _, c := range world.MonsterCamps {
		if ids[c.ID] {
			t.Fatalf("duplicate camp id %q", c.ID)
		}
		ids[c.ID] = true
		if c.Level < 1 || c.MaxLevel < c.Level {
			t.Fatalf("camp %s has level range %d..%d", c.ID, c.Level, c.MaxLevel)
		}
		if c.MaxLevel-c.Level > 3 {
			t.Fatalf("camp %s level range %d..%d is wider than 3 levels", c.ID, c.Level, c.MaxLevel)
		}
		if strings.HasPrefix(c.ID, "worldboss-") {
			continue
		}
		b := world.BiomeAt(c.X, c.Z).ID
		perBiome[b]++
		levelSum[b] += campMidLevel(c)
	}
	for _, b := range world.Biomes {
		if perBiome[b.ID] < 5 {
			t.Fatalf("biome %s has %d camps, want at least 5", b.Key, perBiome[b.ID])
		}
	}
	town := levelSum[world.BiomeWindrise] / float64(perBiome[world.BiomeWindrise])
	for _, b := range world.Biomes[1:] {
		if avg := levelSum[b.ID] / float64(perBiome[b.ID]); avg <= town {
			t.Fatalf("biome %s averages Lv.%.1f, not above the town biome's Lv.%.1f", b.Key, avg, town)
		}
	}

	// Distance bands from Sanctuary Town: each band's average camp level is strictly higher than the band inside it.
	bands := []float32{0, 60, 170, 215}
	var sum [4]float64
	var n [4]int
	for _, c := range world.MonsterCamps {
		if strings.HasPrefix(c.ID, "worldboss-") {
			continue
		}
		d := world.CampDistance(c)
		i := len(bands) - 1
		for i > 0 && d < bands[i] {
			i--
		}
		sum[i] += campMidLevel(c)
		n[i]++
	}
	prev := 0.0
	for i := range bands {
		if n[i] == 0 {
			t.Fatalf("distance band %d (from %.0f m) has no camps", i, bands[i])
		}
		avg := sum[i] / float64(n[i])
		if avg <= prev {
			t.Fatalf("distance band %d (from %.0f m) averages Lv.%.1f, not above the inner band's Lv.%.1f", i, bands[i], avg, prev)
		}
		prev = avg
	}

	bosses := 0
	for _, c := range world.MonsterCamps {
		if strings.HasPrefix(c.ID, "worldboss-") {
			bosses++
			if c.Kind != 4 || c.Level < 25 {
				t.Fatalf("world boss %s must be a Kind-4 Lv.25+ camp, got kind %d Lv.%d", c.ID, c.Kind, c.Level)
			}
		}
	}
	if bosses < 2 {
		t.Fatalf("want at least 2 world bosses, got %d", bosses)
	}
}

// The World Bosses are the two worldboss- camps, whatever their health: re-banded field elites reach boss-sized health pools, so an HP threshold would mark them as bosses on the world map.
func TestWorldBossCampsAreKnownByID(t *testing.T) {
	var bosses []string
	bigElites := 0
	for _, c := range world.MonsterCamps {
		if world.IsWorldBossCamp(c) {
			bosses = append(bosses, c.ID)
			if c.Kind != 4 {
				t.Errorf("world boss %s is not kind 4", c.ID)
			}
		} else if c.MaxHP >= 1000 {
			bigElites++
		}
	}
	if len(bosses) != 2 || bosses[0] != "worldboss-frost" || bosses[1] != "worldboss-amber" {
		t.Errorf("world bosses %v, want worldboss-frost and worldboss-amber", bosses)
	}
	if bigElites == 0 {
		t.Log("no non-boss camp has 1000+ health; the ID rule still decides")
	}
}

func TestCampLevelScaleGrowsWithLevel(t *testing.T) {
	c := world.MonsterCamps[0]
	if hp, dmg := world.CampLevelScale(c, c.Level); hp != 1 || dmg != 1 {
		t.Fatalf("base level must not scale, got hp x%.2f dmg x%.2f", hp, dmg)
	}
	hp1, dmg1 := world.CampLevelScale(c, c.Level+1)
	hp2, dmg2 := world.CampLevelScale(c, c.Level+2)
	if !(hp2 > hp1 && hp1 > 1 && dmg2 > dmg1 && dmg1 > 1) {
		t.Fatalf("scaling must grow with level: +1 hp %.2f dmg %.2f, +2 hp %.2f dmg %.2f", hp1, dmg1, hp2, dmg2)
	}
}

func TestBiomeKeysAreStableAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range world.Biomes {
		if b.Key == "" || seen[b.Key] {
			t.Fatalf("biome %d has empty or duplicate key %q", b.ID, b.Key)
		}
		seen[b.Key] = true
		got, ok := world.BiomeByKey(b.Key)
		if !ok || got.ID != b.ID {
			t.Fatalf("BiomeByKey(%q) = %+v, %v", b.Key, got, ok)
		}
	}
	if _, ok := world.BiomeByKey("atlantis"); ok {
		t.Fatal("unknown biome key must not resolve")
	}
}

func TestGatherNodesSpanBiomesKindsAndRespawnBand(t *testing.T) {
	if len(world.GatherNodes) < 16 {
		t.Fatalf("want at least 16 gather nodes, got %d", len(world.GatherNodes))
	}
	perBiome := map[world.BiomeID]int{}
	kinds := map[world.GatherKind]bool{}
	skills := map[world.GatherSkill]bool{}
	ids := map[string]bool{}
	for _, n := range world.GatherNodes {
		if ids[n.ID] {
			t.Fatalf("duplicate node id %q", n.ID)
		}
		ids[n.ID] = true
		perBiome[world.BiomeAt(n.X, n.Z).ID]++
		kinds[n.Kind] = true
		skills[n.Skill] = true
		if n.RespawnSec < world.GatherRespawnMinSec || n.RespawnSec > world.GatherRespawnMaxSec {
			t.Fatalf("node %s respawns after %d s, want %d..%d", n.ID, n.RespawnSec, world.GatherRespawnMinSec, world.GatherRespawnMaxSec)
		}
		if n.ReqSkill < 1 || n.SkillXP <= 0 || n.MinQty < 1 || n.MaxQty < n.MinQty || n.ItemID == "" {
			t.Fatalf("node %s has invalid skill or yield: %+v", n.ID, n)
		}
	}
	for _, b := range world.Biomes {
		if perBiome[b.ID] < 3 {
			t.Fatalf("biome %s has %d gather nodes, want at least 3", b.Key, perBiome[b.ID])
		}
	}
	if len(kinds) < 3 {
		t.Fatalf("want at least 3 resource kinds, got %d", len(kinds))
	}
	if len(skills) != 3 {
		t.Fatalf("want nodes for all 3 gathering skills, got %d", len(skills))
	}
}

// TestEveryCampHasAnEnemyType checks that every non-boss camp has an enemy type of the biome it stands in, that camps sharing a name (which is how a snapshot names a monster) share a type, and that type ids are unique.
func TestEveryCampHasAnEnemyType(t *testing.T) {
	ids := map[string]bool{}
	for _, et := range world.EnemyTypes {
		if et.ID == "" || et.Name == "" || et.Ability == "" || ids[et.ID] {
			t.Fatalf("bad or duplicate enemy type %+v", et)
		}
		ids[et.ID] = true
	}
	byName := map[string]string{}
	for _, c := range world.MonsterCamps {
		et, ok := world.EnemyTypeOfCamp(c)
		if strings.HasPrefix(c.ID, "worldboss-") {
			if ok {
				t.Fatalf("World Boss %s must not have an enemy type", c.ID)
			}
			continue
		}
		if !ok {
			t.Fatalf("camp %s has no enemy type", c.ID)
		}
		if b := world.BiomeAt(c.X, c.Z); b.ID != et.Biome {
			t.Fatalf("camp %s (%s) stands in %s but its type %s belongs to biome %d", c.ID, c.Name, b.Name, et.ID, et.Biome)
		}
		if prev, seen := byName[c.Name]; seen && prev != et.ID {
			t.Fatalf("camps named %s have types %s and %s", c.Name, prev, et.ID)
		}
		byName[c.Name] = et.ID
		if got, ok := world.EnemyTypeOfName(c.Name); !ok || got.ID != et.ID {
			t.Fatalf("EnemyTypeOfName(%s) = %+v, want %s", c.Name, got, et.ID)
		}
	}
}

func TestRoadWeight(t *testing.T) {
	for _, c := range []struct{ x, z, w float32 }{{0, 0, 1}, {-19, -17, 1}, {-39, -21, 1}, {16, -14, 1}, {-190, 230, 1}, {0, 45, 0}, {-39, -19, 0.7596154}} {
		got := world.RoadWeight(c.x, c.z)
		if d := got - c.w; d > 1e-5 || d < -1e-5 {
			t.Errorf("road (%v,%v) = %v, want %v", c.x, c.z, got, c.w)
		}
	}
}
