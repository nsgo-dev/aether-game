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
