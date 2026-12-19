package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// newOpenWorldTestWorld builds a hub world with n human players (no bots) and a memory store.
func newOpenWorldTestWorld(t *testing.T, n int) (*World, []*playerState) {
	t.Helper()
	w, err := NewWorld(4242, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(false)
	w.SetStore(progression.NewMemoryStore())
	names := []string{"晨星", "暮雨", "青岚", "赤焰", "霜华", "流云"}
	ps := make([]*playerState, n)
	for i := range n {
		if err := w.AddPlayer(netplay.PeerID(i+1), names[i], uint8(i%3)); err != nil {
			t.Fatalf("AddPlayer: %v", err)
		}
		ps[i] = w.players[netplay.PeerID(i+1)]
	}
	return w, ps
}

// wildMobByCamp returns the first monster (the pack leader) of camp id.
func wildMobByCamp(t *testing.T, w *World, id string) *wildMobState {
	t.Helper()
	for _, m := range w.wildMobs {
		if m.camp.ID == id {
			return m
		}
	}
	t.Fatalf("no wild monster for camp %q", id)
	return nil
}

func TestWildXPMultiplierTableAndGrayMonsters(t *testing.T) {
	want := map[int]float64{-20: 0, -9: 0, -8: 0, -7: 0.2, -5: 0.4, -3: 0.7, -1: 0.95, 0: 1, 1: 1.05, 4: 1.2, 5: 1.25, 12: 1.25}
	for gap, m := range want {
		if got := wildXPMultiplier(30+gap, 30); got != m {
			t.Fatalf("XP multiplier for level gap %+d = %.2f, want %.2f", gap, got, m)
		}
	}
	prev := -1.0
	for gap := -15; gap <= 15; gap++ {
		got := wildXPMultiplier(30+gap, 30)
		if got < prev {
			t.Fatalf("XP multiplier must not fall as the monster's level rises: gap %+d gives %.2f after %.2f", gap, got, prev)
		}
		prev = got
	}
	if scaledWildXP(100, 10, 18) != 0 || scaledWildXP(100, 10, 17) != 20 || scaledWildXP(100, 10, 10) != 100 {
		t.Fatalf("scaledWildXP gives %d / %d / %d", scaledWildXP(100, 10, 18), scaledWildXP(100, 10, 17), scaledWildXP(100, 10, 10))
	}
}

// killForXP has a player at playerLevel(monster level), with 0 XP, kill camp's pack leader and returns the XP it earned and the leader's unscaled kill XP.
func killForXP(t *testing.T, campID string, playerLevel func(mobLevel int) int) (gained, baseXP int) {
	t.Helper()
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	m := wildMobByCamp(t, w, campID)
	mobLevel := int(m.camp.Level)
	baseXP = m.camp.XP
	p.profile.Level = playerLevel(mobLevel)
	p.profile.XP = 0
	w.TeleportPlayerForTest(p.peerID, m.x+2, m.z)
	w.onWildMobDamaged(m, p, m.camp.MaxHP)
	_ = m.sheet.SetBase("health", 0)
	m.fullHP = false
	w.Step()
	if !m.rewardClaimed {
		t.Fatal("the kill was not credited")
	}
	return p.profile.XP, baseXP
}

func TestGrayMonstersGiveNoKillXP(t *testing.T) {
	// A level 14 camp: the gray-level killer (14 + wildGrayLevelGap) stays below the level cap, where kill XP is discarded.
	const camp = "mob-wet-slime1"
	even, base := killForXP(t, camp, func(l int) int { return l })
	gray, _ := killForXP(t, camp, func(l int) int { return l + wildGrayLevelGap })
	nearGray, _ := killForXP(t, camp, func(l int) int { return l + wildGrayLevelGap - 1 })
	if got := even - gray; got != base {
		t.Fatalf("an even-level kill must pay the full %d XP more than a gray kill, got %d (even %d, gray %d)", base, got, even, gray)
	}
	if got := nearGray - gray; got != scaledWildXP(base, 30, 30+wildGrayLevelGap-1) {
		t.Fatalf("a kill %d levels below pays %d XP, want %d", wildGrayLevelGap-1, got, scaledWildXP(base, 30, 30+wildGrayLevelGap-1))
	}
}

func TestHighLevelMonstersHitHarderAndLandCrushingBlows(t *testing.T) {
	for gap, want := range map[int]float64{0: 1, 4: 1, 5: 1.08, 8: 1.32, 20: wildHighLevelDmgCap} {
		if got := wildHighLevelDamageMult(gap); math.Abs(got-want) > 1e-9 {
			t.Fatalf("damage multiplier for gap %d = %.2f, want %.2f", gap, got, want)
		}
	}
	for gap, want := range map[int]int{4: 0, 5: wildCrushingBasePct, 9: wildCrushingBasePct + 4*wildCrushingStepPct, 30: wildCrushingCapPct} {
		if got := wildCrushingChancePct(gap); got != want {
			t.Fatalf("crushing chance for gap %d = %d%%, want %d%%", gap, got, want)
		}
	}

	// The same blows from a Lv.30 world boss land much harder on a Lv.20 player than on a Lv.30 one.
	w, ps := newOpenWorldTestWorld(t, 2)
	low, even := ps[0], ps[1]
	boss := wildMobByCamp(t, w, "worldboss-frost")
	low.profile.Level, even.profile.Level = 20, 30
	for _, p := range ps {
		w.TeleportPlayerForTest(p.peerID, boss.x+3, boss.z)
	}
	taken := func(p *playerState) float64 {
		total := 0.0
		for range 400 {
			w.tick++
			before := p.sheet.Value("health")
			w.wildHighLevelHit(boss, p, 10, "测试")
			total += before - p.sheet.Value("health")
			_ = p.sheet.SetBase("health", before)
		}
		return total
	}
	lowTaken, evenTaken := taken(low), taken(even)
	if evenTaken <= 0 || lowTaken < evenTaken*1.3 {
		t.Fatalf("a player 10 levels below must take far more damage: low %.0f vs even %.0f", lowTaken, evenTaken)
	}
}

func TestCampLevelsRollInsideTheirRangeAndScaleStats(t *testing.T) {
	w, _ := newOpenWorldTestWorld(t, 0)
	varied := map[string]map[uint8]bool{}
	for round := range 12 {
		for _, m := range w.wildMobs {
			if m.camp.Level < m.base.Level || m.camp.Level > max(m.base.Level, m.base.MaxLevel) {
				t.Fatalf("round %d: %s rolled Lv.%d outside %d..%d", round, m.camp.ID, m.camp.Level, m.base.Level, m.base.MaxLevel)
			}
			hpMult, dmgMult := world.CampLevelScale(m.base, m.camp.Level)
			if m.camp.MaxHP != math.Round(m.base.MaxHP*hpMult) || math.Abs(m.camp.Damage-m.base.Damage*dmgMult) > 1e-9 {
				t.Fatalf("%s Lv.%d has hp %.0f dmg %.1f, want %.0f / %.1f", m.camp.ID, m.camp.Level, m.camp.MaxHP, m.camp.Damage, m.base.MaxHP*hpMult, m.base.Damage*dmgMult)
			}
			if m.camp.XP != m.base.XP || m.camp.Gold != m.base.Gold {
				t.Fatalf("%s level roll must not change its rewards", m.camp.ID)
			}
			if varied[m.camp.ID] == nil {
				varied[m.camp.ID] = map[uint8]bool{}
			}
			varied[m.camp.ID][m.camp.Level] = true
			m.spawnSeq++
			m.applyWildMobLevel()
		}
	}
	if len(varied["mob-frost-oracle"]) < 2 {
		t.Fatalf("a Lv.26-28 camp must roll different levels across respawns, saw %v", varied["mob-frost-oracle"])
	}
	snap := w.Snapshot()
	for _, a := range snap.Adds {
		m := w.findAliveWildMob(a.EntityID)
		if m != nil && a.Level != m.camp.Level {
			t.Fatalf("snapshot shows %s at Lv.%d, server has Lv.%d", m.camp.ID, a.Level, m.camp.Level)
		}
	}
}

func TestClearedCampsRespawnWithinTheirWindow(t *testing.T) {
	for _, c := range world.MonsterCamps {
		if sec := wildMobRespawnSecFor(c); sec < 30 || sec > 300 {
			t.Fatalf("camp %s respawns after %.0f s, want 30..300", c.ID, sec)
		}
	}
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	for _, id := range []string{"mob-slime-e1", "mob-elite-ruins", "worldboss-amber"} {
		var pack []*wildMobState
		for _, m := range w.wildMobs {
			if m.camp.ID == id {
				pack = append(pack, m)
			}
		}
		for _, m := range pack {
			w.onWildMobDamaged(m, p, m.camp.MaxHP)
			_ = m.sheet.SetBase("health", 0)
			m.fullHP = false
		}
		w.Step()
		start := w.tick
		want := uint64(w.secToTicks(wildMobRespawnSecFor(pack[0].camp)))
		for _, m := range pack {
			if m.respawnTicks == 0 {
				t.Fatalf("%s did not start its respawn timer", id)
			}
		}
		for w.tick-start < want-1 {
			w.Step()
			for _, m := range pack {
				if m.respawnTicks == 0 {
					t.Fatalf("%s respawned after %d ticks, before its %d-tick window", id, w.tick-start, want)
				}
			}
		}
		w.Step()
		for _, m := range pack {
			if m.respawnTicks != 0 || m.sheet.Value("health") != m.camp.MaxHP {
				t.Fatalf("%s is not back at full health %d ticks after it was cleared", id, w.tick-start)
			}
		}
	}
}

func TestWorldBossCreditRequiresContributionAndGivesPersonalLoot(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 5)
	boss := wildMobByCamp(t, w, "worldboss-frost")
	need := worldBossCreditThreshold(boss)
	if need != boss.camp.MaxHP*0.01 {
		t.Fatalf("credit threshold %.1f, want 1%% of %.0f", need, boss.camp.MaxHP)
	}
	dps1, dps2, dps3, leech, healer := ps[0], ps[1], ps[2], ps[3], ps[4]
	for i, p := range ps {
		w.TeleportPlayerForTest(p.peerID, boss.x+3+float32(i), boss.z+2)
	}
	// The leech is partied with a contributor, which must not earn it anything on a world boss.
	for _, pair := range [][2]*playerState{{dps1, leech}, {leech, dps1}} {
		pair[0].profile.Party.Active = true
		pair[0].profile.Party.Members = append(pair[0].profile.Party.Members, progression.PartyMemberRecord{Name: pair[1].name, Human: true})
	}
	for _, p := range []*playerState{dps1, dps2, dps3} {
		w.onWildMobDamaged(boss, p, need*1.5)
	}
	w.onWildMobDamaged(boss, leech, need*0.5)
	// The healer is credited through the healing meter while the boss is engaged.
	w.Step()
	healer.healingDone += int32(math.Ceil(need * 1.2))
	w.Step()
	if boss.contrib[healer.peerID] < need {
		t.Fatalf("healing %.0f was not credited to the fight (contribution %.0f)", need*1.2, boss.contrib[healer.peerID])
	}

	gold := map[netplay.PeerID]int{}
	kills := map[netplay.PeerID]uint32{}
	for _, p := range ps {
		gold[p.peerID] = p.profile.Gold
		kills[p.peerID] = p.profile.Achievements.Stats.WorldBossKills
	}
	drops := len(w.lootDrops)
	_ = boss.sheet.SetBase("health", 0)
	boss.fullHP = false
	w.Step()

	for _, p := range []*playerState{dps1, dps2, dps3, healer} {
		if p.profile.Gold <= gold[p.peerID] {
			t.Fatalf("%s contributed but got no gold", p.name)
		}
		if p.profile.Achievements.Stats.WorldBossKills != kills[p.peerID]+1 {
			t.Fatalf("%s contributed but got no world boss kill credit", p.name)
		}
		if !p.profile.IsMountUnlocked(6) || p.profile.UnlockedOutfits&(1<<5) == 0 {
			t.Fatalf("%s must receive the frost boss's mount and outfit as personal loot", p.name)
		}
	}
	if leech.profile.Gold != gold[leech.peerID] || leech.profile.Achievements.Stats.WorldBossKills != kills[leech.peerID] {
		t.Fatal("a player below the contribution threshold must get nothing")
	}
	if leech.profile.IsMountUnlocked(6) {
		t.Fatal("a player below the contribution threshold must not get the boss's mount")
	}
	if len(w.lootDrops) != drops {
		t.Fatalf("world boss loot must go straight to each credited player, %d ground drops appeared", len(w.lootDrops)-drops)
	}

	// A second credited kill does not hand out the same collectible again.
	if got := dps1.profile.GrantWorldBossCollectibles("worldboss-frost"); len(got) != 0 {
		t.Fatalf("already-owned collectibles granted again: %v", got)
	}

	// The boss respawns at full health after its timer, with every contribution forgotten.
	if boss.respawnTicks != w.secToTicks(worldBossRespawnSec) {
		t.Fatalf("respawn timer %d ticks, want %d", boss.respawnTicks, w.secToTicks(worldBossRespawnSec))
	}
	for boss.respawnTicks > 0 {
		w.Step()
	}
	if boss.sheet.Value("health") != boss.camp.MaxHP || len(boss.contrib) != 0 {
		t.Fatalf("respawned boss has %.0f/%.0f health and %d stale contributions", boss.sheet.Value("health"), boss.camp.MaxHP, len(boss.contrib))
	}
}

func TestLastZoneFollowsBiomeAndInstance(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	step := func() {
		for range zoneTrackEveryTicks + 1 {
			w.Step()
		}
	}
	step()
	if p.profile.LastZone != "windrise" {
		t.Fatalf("LastZone in town = %q, want windrise", p.profile.LastZone)
	}
	for _, c := range []struct {
		x, z float32
		key  string
	}{{-150, -150, "dragonfrost"}, {170, -60, "amber-canyon"}, {15, 180, "emerald-wetlands"}} {
		w.TeleportPlayerForTest(p.peerID, c.x, c.z)
		step()
		if p.profile.LastZone != c.key {
			t.Fatalf("LastZone at (%.0f, %.0f) = %q, want %q", c.x, c.z, p.profile.LastZone, c.key)
		}
		if got := p.profile.Snapshot().LastZone; got != c.key {
			t.Fatalf("persisted LastZone = %q, want %q", got, c.key)
		}
	}

	w.enterDungeon(0)
	step()
	if want := "instance:" + w.currentEncounter().ID; p.profile.LastZone != want {
		t.Fatalf("LastZone in a dungeon = %q, want %q", p.profile.LastZone, want)
	}
}

func TestOutfitSwitchIsCosmeticAndBroadcast(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 2)
	wearer, viewer := ps[0], ps[1]
	before := wearer.profile.StatBonuses()
	maxHP := wearer.maxHealth
	w.ApplyCommand(wearer.peerID, protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 2})
	w.Step()
	if wearer.profile.StatBonuses() != before || wearer.maxHealth != maxHP {
		t.Fatal("switching outfits must not change stats")
	}
	seen := false
	for _, snap := range w.Snapshot().Players {
		if snap.PeerID == wearer.peerID {
			seen = snap.Appearance.OutfitColor == 2 && snap.Appearance.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
		}
	}
	if !seen {
		t.Fatalf("player %d must see the new outfit in the snapshot", viewer.peerID)
	}

	// A locked outfit cannot be worn until a named source grants it.
	w.ApplyCommand(wearer.peerID, protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 5})
	if wearer.appearance.OutfitColor == 5 {
		t.Fatal("a locked outfit must be refused")
	}
	if got := wearer.profile.GrantWorldBossCollectibles("worldboss-frost"); len(got) == 0 {
		t.Fatal("the frost world boss must grant its collectibles")
	}
	w.ApplyCommand(wearer.peerID, protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 5})
	if wearer.appearance.OutfitColor != 5 {
		t.Fatal("a granted outfit must be wearable")
	}
}
