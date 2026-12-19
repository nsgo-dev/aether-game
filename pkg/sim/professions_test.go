package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestProfessionsGatheringCraftingTrainingAndFoodUseSim(t *testing.T) {
	w, err := sim.NewWorld(401, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	up := w.DrainProfileUpdates()[peer]
	if up.Professions == nil || up.Professions.Levels[0] != 1 {
		t.Fatalf("expected initial Professions view, got %+v", up.Professions)
	}

	// 1. Gather Dawnport nodes 0..3 (Ore, Herb, Fish, Arcane Gear).
	for node := uint8(0); node < 4; node++ {
		gn := world.GatherNodes[node]
		w.TeleportPlayerForTest(peer, gn.X, gn.Z)
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + node})
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.TotalGathered != 4 || up.Professions.GatheredMask&0x0F != 0x0F {
		t.Fatalf("expected 4 gathered nodes with mask 0x0F, got %+v", up.Professions)
	}

	// 2. Refresh gather nodes clears GatheredMask (once per UTC day).
	if up.Professions.GatherResetUsed {
		t.Fatal("expected today's node refresh to be available before first use")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActResetGather})
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.GatheredMask != 0 || !up.Professions.GatherResetUsed {
		t.Fatalf("expected GatheredMask cleared and daily refresh spent, got 0x%x used=%v", up.Professions.GatheredMask, up.Professions.GatherResetUsed)
	}

	// 3. Craft across all 5 disciplines: Alchemy(0), Blacksmithing(4), Engineering(8), Cooking(12), Artificing(16).
	for _, recIdx := range []uint8{0, 4, 8, 12, 16} {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraftBase + recIdx})
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.TotalCrafted != 5 {
		t.Fatalf("expected TotalCrafted == 5, got %d", up.Professions.TotalCrafted)
	}

	// 4. Consume crafted cooked-frostfish via CmdUseBagSlot!
	fishSlot := -1
	for _, bi := range up.Bag {
		if bi.ItemID == "cooked-frostfish" {
			fishSlot = int(bi.Slot)
			break
		}
	}
	if fishSlot < 0 {
		t.Fatal("expected cooked-frostfish in Bag after Cooking craft")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(fishSlot)})
	afterEat := w.DrainProfileUpdates()[peer]
	if afterEat.LastNotice == "" {
		t.Fatal("expected confirmation notice after eating cooked-frostfish")
	}

	// 5. Train Blacksmithing & Alchemy -> verify live BonusPower and BonusHP increase!
	hpBefore, powBefore := afterEat.BonusHP, afterEat.BonusPower
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActTrainBase + data.ProfBlacksmithing})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActTrainBase + data.ProfAlchemy})
	afterTrain := w.DrainProfileUpdates()[peer]
	if afterTrain.Professions.Levels[data.ProfBlacksmithing] < 2 || afterTrain.Professions.Levels[data.ProfAlchemy] < 2 {
		t.Fatalf("expected Blacksmithing & Alchemy >= Lv.2, got %+v", afterTrain.Professions.Levels)
	}
	if afterTrain.BonusPower <= powBefore || afterTrain.BonusHP <= hpBefore {
		t.Fatalf("expected Profession passives to boost live stats: hp %d->%d, pow %d->%d", hpBefore, afterTrain.BonusHP, powBefore, afterTrain.BonusPower)
	}
}

func TestProfessionsSpecsAutoRespawnGadgetsAndRoyalBanquetSim(t *testing.T) {
	w, err := sim.NewWorld(409, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Harvest node 0 -> step its RespawnSec in Overworld -> verify automatic timed node respawn!
	w.TeleportPlayerForTest(peer, world.GatherNodes[0].X, world.GatherNodes[0].Z)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
	up := w.DrainProfileUpdates()[peer]
	if up.Professions.GatheredMask&1 == 0 {
		t.Fatalf("expected node 0 harvested, mask=0x%x", up.Professions.GatheredMask)
	}
	for range world.GatherNodes[0].RespawnSec*sim.DefaultTickRate + 2 {
		w.Step()
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Professions == nil || up.Professions.GatheredMask&1 != 0 {
		t.Fatalf("expected node 0 to auto-respawn after %ds, got %+v", world.GatherNodes[0].RespawnSec, up.Professions)
	}

	// 2. Select Engineering Spec 1 & Blacksmithing Spec 1 via ProfActSetSpecBase.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActSetSpecBase + data.ProfEngineering*3 + 1})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActSetSpecBase + data.ProfBlacksmithing*3 + 1})
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.Specs[data.ProfEngineering] != 1 || up.Professions.Specs[data.ProfBlacksmithing] != 1 {
		t.Fatalf("expected Engineering & Blacksmithing Spec 1, got %+v", up.Professions.Specs)
	}

	// 3. Train professions up so we can craft & test signature high-tier items:
	//    flask-arcane (20), whetstone-star (22), arcane-bomb (24), rocket-boots (25), cooked-skewers (26), feast-royal (27).
	// Node refreshes are limited to one per UTC day, so the materials and gold this used to farm with 60 gather+reset loops are granted directly.
	w.GrantForTest(peer, 5000, map[string]int{
		"iron-ore":          80,
		"sunleaf-herb":      80,
		"frost-fish":        80,
		"arcane-gear":       80,
		"wild-meat":         40,
		"starlight-essence": 40,
		"aether-shard":      40,
	})
	// Train Alchemy(1), Blacksmithing(2), Engineering(3), Cooking(4) to Lv.10+
	for _, prof := range []uint8{data.ProfAlchemy, data.ProfBlacksmithing, data.ProfEngineering, data.ProfCooking} {
		for range 14 {
			w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActTrainBase + prof})
		}
	}
	// Craft transmutation for starlight-essence (recipe 21) first so we have plenty for all high-tier crafts!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraft5Base + 21})
	for _, recIdx := range []uint8{20, 22, 24, 25, 26, 27} {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraftBase + recIdx})
	}
	up = w.DrainProfileUpdates()[peer]

	findSlot := func(u protocol.ProfileUpdate, id string) int {
		for _, bi := range u.Bag {
			if bi.ItemID == id {
				return int(bi.Slot)
			}
		}
		return -1
	}

	// 4. Use flask-arcane, whetstone-star, rocket-boots, cooked-skewers -> verify live timed BuffViews!
	for _, itemID := range []string{"flask-arcane", "whetstone-star", "rocket-boots", "cooked-skewers"} {
		slot := findSlot(up, itemID)
		if slot < 0 {
			t.Fatalf("expected crafted %q in bag", itemID)
		}
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(slot)})
		up = w.DrainProfileUpdates()[peer]
	}
	snap := w.Snapshot()
	hasBuff := func(kind uint8) bool {
		for _, p := range snap.Players {
			if p.PeerID == peer {
				for _, bf := range p.Buffs {
					if bf.Kind == kind {
						return true
					}
				}
			}
		}
		return false
	}
	for _, wantBuff := range []uint8{protocol.BuffFlaskArcane, protocol.BuffWhetstoneStar, protocol.BuffRocketBoots, protocol.BuffCookedSkewers} {
		if !hasBuff(wantBuff) {
			t.Fatalf("expected active buff kind %d in player snapshot", wantBuff)
		}
	}

	// Food and gadgets each share one category cooldown (data/stats.yaml consumables): wait out the skewers' and rocket boots' cooldowns before the banquet and the bomb.
	for range 9 * sim.DefaultTickRate {
		w.Step()
	}

	// 5. Enter Dungeon (spawns AI teammates & Boss) -> use Royal Banquet & Arcane Bomb!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	w.Step()
	feastSlot := findSlot(up, "feast-royal")
	if feastSlot < 0 {
		t.Fatal("expected feast-royal in bag")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(feastSlot)})
	up = w.DrainProfileUpdates()[peer]
	if !hasBuff(protocol.BuffFeastStarlight) {
		// Re-fetch snapshot after Royal Banquet!
		snap = w.Snapshot()
		if !hasBuff(protocol.BuffFeastStarlight) {
			t.Fatal("expected Royal Banquet to apply BuffFeastStarlight to player")
		}
	}

	// Detonate Arcane Concussion Bomb in Dungeon near Boss -> verify real damage dealt! The boss is sealed while the wing's trash packs stand, so go straight to it.
	w.SkipWingToFinalBossForTest()
	bossHPBefore := w.Snapshot().Boss.HP
	bombSlot := findSlot(up, "arcane-bomb")
	if bombSlot < 0 {
		t.Fatal("expected arcane-bomb in bag")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(bombSlot)})
	w.Step()
	bossHPAfter := w.Snapshot().Boss.HP
	if bossHPAfter >= bossHPBefore {
		t.Fatalf("expected Arcane Concussion Bomb to damage Boss: before=%d after=%d", bossHPBefore, bossHPAfter)
	}
}

func TestGatherRequiresProximityAndDailyRefreshIsCapped(t *testing.T) {
	w, err := sim.NewWorld(411, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// A node 60m away cannot be harvested remotely: no items, gold or counters change.
	far := world.GatherNodes[11]
	w.TeleportPlayerForTest(peer, far.X+60, far.Z)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
	up := w.DrainProfileUpdates()[peer]
	if up.Professions == nil || up.Professions.TotalGathered != 0 || up.Professions.GatheredMask != 0 {
		t.Fatalf("remote gather must be refused, got %+v notice=%q", up.Professions, up.LastNotice)
	}

	// Standing next to the node works.
	gn := world.GatherNodes[0]
	w.TeleportPlayerForTest(peer, gn.X+1, gn.Z)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.TotalGathered != 1 || up.Professions.GatheredMask&1 == 0 {
		t.Fatalf("adjacent gather should succeed, got %+v notice=%q", up.Professions, up.LastNotice)
	}

	// First refresh of the UTC day works, the second one is refused and the node stays harvested.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActResetGather})
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.GatheredMask != 0 || !up.Professions.GatherResetUsed {
		t.Fatalf("first daily refresh should clear the mask, got %+v", up.Professions)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActResetGather})
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.TotalGathered != 2 || up.Professions.GatheredMask&1 == 0 {
		t.Fatalf("second refresh on the same UTC day must be refused, got %+v notice=%q", up.Professions, up.LastNotice)
	}
}

// TestGatheredNodeRespawnsAfterReseat drops and re-seats a player right after a harvest (a relog or a hub <-> instance transfer): the persisted harvested bit must still count down and clear instead of staying locked for the rest of the day.
func TestGatheredNodeRespawnsAfterReseat(t *testing.T) {
	w, err := sim.NewWorld(410, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStore(progression.NewMemoryStore())
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.TeleportPlayerForTest(peer, world.GatherNodes[0].X, world.GatherNodes[0].Z)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
	if up := w.DrainProfileUpdates()[peer]; up.Professions == nil || up.Professions.GatheredMask&1 == 0 {
		t.Fatalf("expected node 0 harvested, got %+v", up.Professions)
	}
	w.RemovePlayer(peer)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("re-seat: %v", err)
	}
	if up := w.DrainProfileUpdates()[peer]; up.Professions == nil || up.Professions.GatheredMask&1 == 0 {
		t.Fatalf("expected the harvested bit to survive the re-seat, got %+v", up.Professions)
	}
	for range (world.GatherNodes[0].RespawnSec+1)*sim.DefaultTickRate + 2 {
		w.Step()
	}
	up := w.DrainProfileUpdates()[peer]
	if up.Professions == nil || up.Professions.GatheredMask&1 != 0 {
		t.Fatalf("expected node 0 to respawn after the re-seat, got %+v", up.Professions)
	}
}
