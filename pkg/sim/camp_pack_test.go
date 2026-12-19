package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Camps spawn packs of 2-4 monsters for density, but clearing a pack must pay what one camp kill paid: gold and XP are split across the pack, and only the leader carries shards (and rolls loot and quest credit).
func TestCampPackSplitsOneCampsRewards(t *testing.T) {
	const peer netplay.PeerID = 1
	w := newLeaderTestWorld(t, peer)
	type total struct{ gold, xp, shards, members, leaders int }
	sums := map[string]*total{}
	for _, m := range w.wildMobs {
		s := sums[m.camp.ID]
		if s == nil {
			s = &total{}
			sums[m.camp.ID] = s
		}
		s.gold += m.camp.Gold
		s.xp += m.camp.XP
		s.shards += m.camp.Shards
		s.members++
		if !m.packFollower {
			s.leaders++
		}
	}
	packs := 0
	for _, def := range world.MonsterCamps {
		s := sums[def.ID]
		if s == nil {
			t.Fatalf("camp %s spawned no monsters", def.ID)
		}
		if s.gold != def.Gold || s.xp != def.XP || s.shards != def.Shards || s.leaders != 1 {
			t.Fatalf("camp %s pack of %d pays gold %d xp %d shards %d with %d leaders, want one camp's %d/%d/%d and one leader", def.ID, s.members, s.gold, s.xp, s.shards, s.leaders, def.Gold, def.XP, def.Shards)
		}
		if s.members > 1 {
			packs++
		}
	}
	if packs == 0 {
		t.Fatal("no camp spawned a pack")
	}

	var follower *wildMobState
	for _, m := range w.wildMobs {
		if m.packFollower {
			follower = m
			break
		}
	}
	p := w.players[peer]
	p.x, p.z = follower.x+2, follower.z+2
	follower.threat = map[netplay.PeerID]float64{peer: 10}
	follower.lastAttacker = peer
	gold, shards, drops := p.profile.Gold, p.profile.Bag.Count("aether-shard"), len(w.lootDrops)
	w.awardWildMobKill(follower)
	if p.profile.Gold < gold+follower.camp.Gold {
		t.Fatalf("a follower kill must pay its gold share: %d -> %d (share %d)", gold, p.profile.Gold, follower.camp.Gold)
	}
	if p.profile.Bag.Count("aether-shard") != shards || len(w.lootDrops) != drops {
		t.Fatal("a follower kill must not pay shards or roll loot")
	}
}
