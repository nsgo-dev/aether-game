package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestEquipmentForgeCommandsAuthoritativeStats(t *testing.T) {
	w, err := NewWorld(777, 20)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	peer := netplay.PeerID(101)
	if err := w.AddPlayer(peer, "ForgeTester", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.players[peer].profile.Gold = 1500
	_, _ = w.players[peer].profile.Bag.Add("aether-shard", 30)
	_ = w.DrainProfileUpdates()

	// Record baseline profile update.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdSortBag})
	ups := w.DrainProfileUpdates()
	base, ok := ups[peer]
	if !ok {
		t.Fatal("missing baseline ProfileUpdate")
	}

	// 1. Enhance weapon slot 0 to +3 (milestone +1% crit, +36 HP, +18 Power + scaling).
	for range 3 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEnhanceSlot, Arg: 0})
	}
	// 2. Enchant weapon slot 0 with 星穹裂隙 (ID 3: +22 Power, +4% Damage).
	w.ApplyCommand(peer, protocol.Command{
		Kind: protocol.CmdEnchantSlot,
		Arg:  protocol.PackSlotArg(0, 3),
	})
	// 3. Socket 圣辉璀璨钻 (ID 6: +55 HP, +14 Power, +3% Crit, +3% CDR) into slot 0.
	w.ApplyCommand(peer, protocol.Command{
		Kind: protocol.CmdSocketGem,
		Arg:  protocol.PackSlotArg(0, 6),
	})
	ups = w.DrainProfileUpdates()
	after, ok := ups[peer]
	if !ok {
		t.Fatal("missing post-forge ProfileUpdate")
	}
	if after.Enhance[0] != 3 || after.Enchants[0] != 3 || after.Gems[0] != 6 {
		t.Fatalf("unexpected craft fields: enh=%d ench=%d gem=%d", after.Enhance[0], after.Enchants[0], after.Gems[0])
	}
	if after.BonusPower <= base.BonusPower+45 {
		t.Fatalf("expected substantial BonusPower increase: before=%d after=%d", base.BonusPower, after.BonusPower)
	}
	if after.BonusCritPct < base.BonusCritPct+4 {
		t.Fatalf("expected BonusCritPct increase >= +4%%: before=%d after=%d", base.BonusCritPct, after.BonusCritPct)
	}
	if after.BonusCDRPct < base.BonusCDRPct+3 {
		t.Fatalf("expected BonusCDRPct increase >= +3%%: before=%d after=%d", base.BonusCDRPct, after.BonusCDRPct)
	}

	// 4. Unsocket gem returns gem-diamond to Bag and clears slot 0.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUnsocketGem, Arg: 0})
	ups = w.DrainProfileUpdates()
	afterUnsocket := ups[peer]
	if afterUnsocket.Gems[0] != 0 {
		t.Fatalf("expected Gems[0] == 0 after unsocket, got %d", afterUnsocket.Gems[0])
	}
	foundDiamond := false
	for _, bi := range afterUnsocket.Bag {
		if bi.ItemID == "gem-diamond" && bi.Count >= 1 {
			foundDiamond = true
			break
		}
	}
	if !foundDiamond {
		t.Fatal("expected gem-diamond returned to Bag after CmdUnsocketGem")
	}

	// 5. Right-clicking / using a gem in Bag quick-sockets it into an open equipped slot!
	gemBagSlot := -1
	for _, bi := range afterUnsocket.Bag {
		if bi.ItemID == "gem-diamond" {
			gemBagSlot = int(bi.Slot)
			break
		}
	}
	if gemBagSlot < 0 {
		t.Fatal("gem-diamond bag slot not found")
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(gemBagSlot)})
	ups = w.DrainProfileUpdates()
	afterQuick := ups[peer]
	if afterQuick.Gems[0] != 6 {
		t.Fatalf("expected quick-socketed gem-diamond in slot 0, got Gems[0]=%d", afterQuick.Gems[0])
	}
}

func TestLootDropNoDoubleGoldWhenBagAndBankFull(t *testing.T) {
	w, err := NewWorld(778, 20)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(105)
	if err := w.AddPlayer(peer, "FullBagHero", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[peer]
	p.profile.Bag.Clear()
	p.profile.Bank.Clear()
	for range p.profile.Bag.Len() {
		_, _ = p.profile.Bag.Add("starter-blade", 1)
	}
	for range p.profile.Bank.Len() {
		_, _ = p.profile.Bank.Add("starter-blade", 1)
	}
	goldBefore := p.profile.Gold
	w.SpawnLootDrop(p.x, p.z, "zenith-blade", 1, 125, peer)

	// First pickup claims 125G once while item stays on ground because bag+bank are full.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if p.profile.Gold != goldBefore+125 {
		t.Fatalf("first pickup should grant 125G once: got %d want %d", p.profile.Gold, goldBefore+125)
	}
	// Second & third pickups must NOT re-grant the 125G!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if p.profile.Gold != goldBefore+125 {
		t.Fatalf("double-gold exploit detected: got %d want %d", p.profile.Gold, goldBefore+125)
	}
}
