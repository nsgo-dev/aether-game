package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + node})
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.TotalGathered != 4 || up.Professions.GatheredMask&0x0F != 0x0F {
		t.Fatalf("expected 4 gathered nodes with mask 0x0F, got %+v", up.Professions)
	}

	// 2. Refresh gather nodes clears GatheredMask.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActResetGather})
	up = w.DrainProfileUpdates()[peer]
	if up.Professions.GatheredMask != 0 {
		t.Fatalf("expected GatheredMask cleared, got 0x%x", up.Professions.GatheredMask)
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

	// 1. Harvest node 0 -> step 45s in Overworld -> verify automatic timed node respawn!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
	up := w.DrainProfileUpdates()[peer]
	if up.Professions.GatheredMask&1 == 0 {
		t.Fatalf("expected node 0 harvested, mask=0x%x", up.Professions.GatheredMask)
	}
	for range 45*sim.DefaultTickRate + 2 {
		w.Step()
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Professions == nil || up.Professions.GatheredMask&1 != 0 {
		t.Fatalf("expected node 0 to auto-respawn after 45s, got %+v", up.Professions)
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
	for range 60 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 0})
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 1})
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 2})
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + 3})
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActResetGather})
	}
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

	// Detonate Arcane Concussion Bomb in Dungeon near Boss -> verify real damage dealt!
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
