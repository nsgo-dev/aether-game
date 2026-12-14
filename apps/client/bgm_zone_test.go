package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func TestBGMZoneKeyPlaysTheBossThemeOnlyWhileABossIsEngaged(t *testing.T) {
	cases := []struct {
		name string
		snap protocol.Snapshot
		want sfx.ZoneKey
	}{
		{"hub", protocol.Snapshot{Zone: protocol.ZoneHub, Boss: protocol.BossSnapshot{HP: 50, MaxHP: 100, TargetPeer: 1}}, sfx.ZoneKeyHub},
		{"dungeon boss idle", protocol.Snapshot{Zone: protocol.ZoneDungeon, Boss: protocol.BossSnapshot{HP: 100, MaxHP: 100}}, sfx.ZoneKeyDungeon},
		{"dungeon boss targeting", protocol.Snapshot{Zone: protocol.ZoneDungeon, Boss: protocol.BossSnapshot{HP: 100, MaxHP: 100, TargetPeer: 3}}, sfx.ZoneKeyBoss},
		{"dungeon boss damaged", protocol.Snapshot{Zone: protocol.ZoneDungeon, Boss: protocol.BossSnapshot{HP: 60, MaxHP: 100}}, sfx.ZoneKeyBoss},
		{"dungeon boss dead", protocol.Snapshot{Zone: protocol.ZoneDungeon, Boss: protocol.BossSnapshot{HP: 0, MaxHP: 100, TargetPeer: 3}}, sfx.ZoneKeyDungeon},
		{"dungeon without boss", protocol.Snapshot{Zone: protocol.ZoneDungeon}, sfx.ZoneKeyDungeon},
	}
	for _, tc := range cases {
		if got := bgmZoneKey(&tc.snap, bgmPlace{}); got != tc.want {
			t.Errorf("%s: bgmZoneKey = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The open world plays the town theme around Sanctuary Town and each biome's own theme beyond it; a running PvP match overrides everything.
func TestBGMZoneKeyFollowsBiomeTownAndPvP(t *testing.T) {
	hub := protocol.Snapshot{Zone: protocol.ZoneHub}
	wantBiome := map[world.BiomeID]sfx.ZoneKey{
		world.BiomeWindrise:    sfx.ZoneKeyPlains,
		world.BiomeDragonfrost: sfx.ZoneKeyPeaks,
		world.BiomeAmberCanyon: sfx.ZoneKeyCanyon,
		world.BiomeWetlands:    sfx.ZoneKeyWetlands,
	}
	if got := bgmZoneKey(&hub, bgmPlace{x: 3, z: -4, hasPos: true}); got != sfx.ZoneKeyHub {
		t.Fatalf("town center plays %v", got)
	}
	seen := map[sfx.ZoneKey]bool{}
	for _, b := range world.Biomes {
		x, z := b.CenterX, b.CenterZ
		if x*x+z*z <= bgmTownRadius*bgmTownRadius {
			// The Windrise biome is centered on the town; sample the plains west of it.
			x, z = -90, 40
		}
		if world.BiomeAt(x, z).ID != b.ID {
			t.Fatalf("sample point for %s is in another biome", b.Key)
		}
		got := bgmZoneKey(&hub, bgmPlace{x: x, z: z, hasPos: true})
		if got != wantBiome[b.ID] {
			t.Errorf("%s plays %v, want %v", b.Key, got, wantBiome[b.ID])
		}
		seen[got] = true
	}
	if len(seen) != 4 {
		t.Fatalf("biomes share themes: %v", seen)
	}
	dungeon := protocol.Snapshot{Zone: protocol.ZoneDungeon, Boss: protocol.BossSnapshot{HP: 60, MaxHP: 100}}
	if got := bgmZoneKey(&dungeon, bgmPlace{inPvP: true}); got != sfx.ZoneKeyPvP {
		t.Fatalf("a PvP match plays %v", got)
	}
	// Every zone key the client can pick has its own rendered track.
	for _, k := range []sfx.ZoneKey{sfx.ZoneKeyHub, sfx.ZoneKeyDungeon, sfx.ZoneKeyBoss, sfx.ZoneKeyPlains, sfx.ZoneKeyPeaks, sfx.ZoneKeyCanyon, sfx.ZoneKeyWetlands, sfx.ZoneKeyPvP} {
		if !sfx.HasTrack(k) {
			t.Errorf("zone key %v has no track", k)
		}
	}
}
