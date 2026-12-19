package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// lastDropTier returns the ladder rung of the last drop of p's last clear: the endgame piece is appended after the boss's loot table, so it is the last drop whenever the clear paid one.
func lastDropTier(t *testing.T, w *World, p *playerState) progression.EndgameTier {
	t.Helper()
	if p.lastClear == nil || len(p.lastClear.Drops) == 0 {
		t.Fatal("no clear drops recorded")
	}
	id := p.lastClear.Drops[len(p.lastClear.Drops)-1].ItemID
	m, ok := w.bundle.ItemMeta(id)
	if !ok {
		t.Fatalf("last drop %s is not gear", id)
	}
	for tier, r := range progression.EndgameLadder {
		if m.ItemLevel >= r.MinLevel && m.ItemLevel <= r.MaxLevel && m.UsableBy(w.bundle.RoleForClass(p.profile.Class)) {
			return progression.EndgameTier(tier)
		}
	}
	t.Fatalf("last drop %s (item level %d) is on no ladder rung", id, m.ItemLevel)
	return 0
}

// At the level cap three independent tracks pay gear from the item-level ladder: 5-player runs (keystones included) up to a weekly cap, raid bosses once per weekly lockout, and weekly quests (pkg/progression TestEndgameWeeklyQuestTrack). Each higher tier pays a higher rung.
func TestEndgameTracksPayLadderGearAtTheCap(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]
	hub := func() { w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub}) }

	// Below the cap a boss pays its loot table only.
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffNormal)
	forceBossKill(w, nil)
	if p.profile.Endgame.DungeonPieces != 0 {
		t.Fatal("endgame ladder gear must start at the level cap")
	}
	hub()

	w.SetLevelForTest(leader, progression.LevelCap())
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffNormal)
	forceBossKill(w, nil)
	if p.profile.Endgame.DungeonPieces != 1 || lastDropTier(t, w, p) != progression.EndgameTierNormal {
		t.Fatalf("a Normal dungeon at the cap must pay a Normal rung piece (pieces %d)", p.profile.Endgame.DungeonPieces)
	}
	hub()

	// Keystone +10: the top rung.
	p.profile.GrantKeystone(progression.HighKeystoneLevel, 0)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffAscent)
	if !w.rewards.run.active {
		t.Fatal("expected an active keystone run")
	}
	forceBossKill(w, nil)
	if p.profile.Endgame.DungeonPieces != 2 || lastDropTier(t, w, p) != progression.EndgameTierMythic {
		t.Fatalf("a +%d keystone must pay a Mythic rung piece", progression.HighKeystoneLevel)
	}
	hub()

	// The raid: a Raid rung piece on Normal, nothing on a boss already looted this week.
	enterInstance(w, leader, protocol.InstanceActEnterRaidBase+0*4+data.DiffNormal)
	if w.EncounterIndex() != data.RaidWingStart {
		t.Fatalf("expected raid boss 1, encounter %d", w.EncounterIndex())
	}
	forceBossKill(w, nil)
	if lastDropTier(t, w, p) != progression.EndgameTierRaid {
		t.Fatal("a Normal raid boss must pay a Raid rung piece")
	}
	_ = w.resetEncounter()
	forceBossKill(w, nil)
	if len(p.lastClear.Drops) != 1 || p.lastClear.Drops[0].ItemID != "aether-shard" {
		t.Fatalf("a raid boss looted this week must pay only the shard token, got %+v", p.lastClear.Drops)
	}
	hub()

	// The dungeon track stops at its weekly cap.
	p.profile.Endgame.DungeonPieces = progression.EndgameDungeonWeeklyCap
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+1*4+data.DiffHeroic)
	forceBossKill(w, nil)
	if p.profile.Endgame.DungeonPieces != progression.EndgameDungeonWeeklyCap || p.profile.EndgameDungeonPiecesLeft() != 0 {
		t.Fatal("past the weekly cap 5-player runs must not pay ladder gear")
	}
}
