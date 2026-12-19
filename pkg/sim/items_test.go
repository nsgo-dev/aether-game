package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestWorldLootDropsWarehouseStackingAndConsumables(t *testing.T) {
	w, err := NewWorld(888, 20)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(202)
	if err := w.AddPlayer(peer, "LootTester", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[peer]
	p.profile.Gold = 300
	_ = w.DrainProfileUpdates()

	// 1. Spawn glowing world ground loot drops near the player -> visible in Snapshot.Drops -> pickup via CmdPickupLoot!
	w.SpawnLootDrop(p.x+1.2, p.z+0.8, "aether-relic-blade", 1, 80, peer) // Legendary BoP!
	w.SpawnLootDrop(p.x-1.0, p.z+0.5, "gem-diamond", 1, 25, peer)
	snap := w.Snapshot()
	if len(snap.Drops) != 2 || snap.Drops[0].Rarity != 4 {
		t.Fatalf("expected 2 ground loot drops with legendary rarity=4, got %+v", snap.Drops)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	snapAfter := w.Snapshot()
	if len(snapAfter.Drops) != 0 {
		t.Fatalf("expected all nearby drops picked up, remaining=%d", len(snapAfter.Drops))
	}
	ups := w.DrainProfileUpdates()
	up := ups[peer]
	if up.Gold != 405 { // 300 + 80 + 25
		t.Fatalf("Gold after loot pickup = %d, want 405", up.Gold)
	}
	foundRelicBound := false
	for _, bi := range up.Bag {
		if bi.ItemID == "aether-relic-blade" {
			foundRelicBound = bi.Flags&protocol.ItemFlagBound != 0
		}
	}
	if !foundRelicBound {
		t.Fatal("expected picked-up legendary aether-relic-blade to be Soulbound (BoP)")
	}

	// 2. Deposit materials & Gold to Warehouse, verify ProfileUpdate.Bank and BankGold.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositMaterials})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositGold100})
	ups = w.DrainProfileUpdates()
	upBank := ups[peer]
	if upBank.BankGold != 100 || len(upBank.Bank) < 3 { // starter ruby, topaz + picked diamond
		t.Fatalf("expected BankGold=100 and >=3 gems in Bank, got gold=%d bank=%+v", upBank.BankGold, upBank.Bank)
	}

	// 3. New Consumables: scroll-haste applies BuffScrollHaste & reduces cooldownScale; potion-purify cleanses debuffs & starts potion CD; crystal-hearth teleports home at full HP!
	findBagSlot := func(id string) int {
		for i := range p.profile.Bag.Len() {
			if st := p.profile.Bag.Slot(i); !st.Empty() && st.Item == id {
				return i
			}
		}
		return -1
	}

	// Scroll of Haste
	cdBefore := p.cooldownScale()
	hasteSlot := findBagSlot("scroll-haste")
	if hasteSlot < 0 {
		t.Fatal("missing starter scroll-haste")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(hasteSlot)})
	if p.cooldownScale() >= cdBefore {
		t.Fatalf("expected scroll-haste to lower cooldownScale: before=%.3f after=%.3f", cdBefore, p.cooldownScale())
	}
	hasHasteBuff := false
	for _, bf := range w.Snapshot().Players[0].Buffs {
		if bf.Kind == protocol.BuffScrollHaste {
			hasHasteBuff = true
		}
	}
	if !hasHasteBuff {
		t.Fatal("expected BuffScrollHaste in Snapshot")
	}

	// Purify Draught cleanses debuff & sets shared 10s potion cooldown (blocking immediate Health Potion).
	w.applyNamedBuff(p, "boss:curse", "abyssal-curse")
	_ = p.sheet.SetBase("health", p.maxHealth*0.5)
	purifySlot := findBagSlot("potion-purify")
	if purifySlot < 0 {
		t.Fatal("missing starter potion-purify")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(purifySlot)})
	if p.sheet.HasTag("status.debuff.curse") {
		t.Fatal("expected potion-purify to cleanse abyssal-curse")
	}
	if p.potionCDTicks <= 0 {
		t.Fatal("expected potion-purify to trigger shared 10s potion cooldown")
	}
	hpPotBefore := p.profile.Bag.Count("health-potion")
	if hpSlot := findBagSlot("health-potion"); hpSlot >= 0 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(hpSlot)})
	}
	if p.profile.Bag.Count("health-potion") != hpPotBefore {
		t.Fatal("expected health-potion blocked while shared potion cooldown is active")
	}

	// Sanctuary Homestone returns hero from Dungeon to Hub at full HP!
	w.enterDungeon(0)
	_ = p.sheet.SetBase("health", 50)
	hearthSlot := findBagSlot("crystal-hearth")
	if hearthSlot < 0 {
		t.Fatal("missing starter crystal-hearth")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(hearthSlot)})
	if w.Zone() != protocol.ZoneHub || p.sheet.Value("health") < p.maxHealth-1 {
		t.Fatalf("expected crystal-hearth to return to Hub at full HP: zone=%d hp=%.0f/%.0f", w.Zone(), p.sheet.Value("health"), p.maxHealth)
	}
}
