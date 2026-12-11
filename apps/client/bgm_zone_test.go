package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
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
		if got := bgmZoneKey(&tc.snap); got != tc.want {
			t.Errorf("%s: bgmZoneKey = %v, want %v", tc.name, got, tc.want)
		}
	}
}
