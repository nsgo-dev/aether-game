package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func findBuff(list []protocol.BuffView, kind uint8) (protocol.BuffView, bool) {
	for _, b := range list {
		if b.Kind == kind {
			return b, true
		}
	}
	return protocol.BuffView{}, false
}

func TestBuffSystemElixirsPreservationCancelPassivesAndBossDebuffs(t *testing.T) {
	w, err := sim.NewWorld(201, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil { // Vanguard (Tank)
		t.Fatalf("AddPlayer: %v", err)
	}
	up := w.DrainProfileUpdates()[peer]

	// 1. Starter bag contains elixir-fury, elixir-aegis, feast-starlight; using them grants timed Buffs!
	useByID := func(itemID string) {
		t.Helper()
		for _, bi := range up.Bag {
			if bi.ItemID == itemID {
				w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: bi.Slot})
				if next, ok := w.DrainProfileUpdates()[peer]; ok {
					up = next
				}
				return
			}
		}
		t.Fatalf("item %q not found in starter bag", itemID)
	}

	useByID("elixir-fury")
	snap := w.Snapshot()
	if bf, ok := findBuff(snap.Players[0].Buffs, protocol.BuffElixirFury); !ok || bf.RemainingSec < 295 {
		t.Fatalf("expected BuffElixirFury ~300s, got %+v", snap.Players[0].Buffs)
	}
	// Elixirs share one category (data/stats.yaml consumables): after the category cooldown a second elixir replaces the first instead of stacking with it.
	for range 4 * sim.DefaultTickRate {
		w.Step()
	}
	useByID("elixir-aegis")
	useByID("feast-starlight")

	snap = w.Snapshot()
	if len(snap.Players) != 1 {
		t.Fatalf("expected 1 player, got %d", len(snap.Players))
	}
	pBuffs := snap.Players[0].Buffs
	if _, ok := findBuff(pBuffs, protocol.BuffElixirFury); ok {
		t.Fatalf("a second elixir must replace BuffElixirFury, got %+v", pBuffs)
	}
	if _, ok := findBuff(pBuffs, protocol.BuffElixirAegis); !ok {
		t.Fatalf("expected BuffElixirAegis in snapshot, got %+v", pBuffs)
	}
	if _, ok := findBuff(pBuffs, protocol.BuffFeastStarlight); !ok {
		t.Fatalf("expected BuffFeastStarlight in snapshot, got %+v", pBuffs)
	}
	// Friends are real characters: befriend a second online player (mutual /friend add accepts), then raise affinity >= 100 so passive BuffFriendBond becomes active.
	friendPeer := netplay.PeerID(2)
	if err := w.AddPlayer(friendPeer, "岚雀", 1); err != nil {
		t.Fatalf("AddPlayer friend: %v", err)
	}
	w.HandleChat(peer, protocol.ChatMessage{Text: "/friend add 岚雀"})
	w.HandleChat(friendPeer, protocol.ChatMessage{Text: "/friend add 星澜"})
	w.Step()
	if !w.SetFriendAffinityForTest(peer, "岚雀", 120) {
		t.Fatal("岚雀 must be a real friend after mutual requests")
	}
	snap = w.Snapshot()
	pBuffs = nil
	for _, pl := range snap.Players {
		if pl.PeerID == peer {
			pBuffs = pl.Buffs
		}
	}
	if bf, ok := findBuff(pBuffs, protocol.BuffFriendBond); !ok || bf.Flags&protocol.BuffFlagPassive == 0 {
		t.Fatalf("expected passive BuffFriendBond aura, got %+v", pBuffs)
	}
	// The friendship (and its bond) survives the friend logging off.
	w.RemovePlayer(friendPeer)
	w.Step()

	// 2. Rebuilding combat sheet (e.g. forming Trinity party / joining guild) preserves active timed elixirs
	//    AND activates passive BuffPartyTrinity + BuffGuildBlessing!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActAutoFill})
	w.GrantForTest(peer, 200, nil)
	w.HandleChat(peer, protocol.ChatMessage{Text: "/guild create 星辰旅团 STAR"})
	_ = w.DrainProfileUpdates()

	snap = w.Snapshot()
	for _, pl := range snap.Players {
		if pl.PeerID == peer {
			pBuffs = pl.Buffs
		}
	}
	if _, ok := findBuff(pBuffs, protocol.BuffElixirAegis); !ok {
		t.Fatalf("expected BuffElixirAegis preserved after applyProfileStats rebuild, got %+v", pBuffs)
	}
	if bf, ok := findBuff(pBuffs, protocol.BuffPartyTrinity); !ok || bf.Flags&protocol.BuffFlagPassive == 0 {
		t.Fatalf("expected passive BuffPartyTrinity aura, got %+v", pBuffs)
	}
	if bf, ok := findBuff(pBuffs, protocol.BuffGuildBlessing); !ok || bf.Flags&protocol.BuffFlagPassive == 0 {
		t.Fatalf("expected passive BuffGuildBlessing aura, got %+v", pBuffs)
	}

	// 3. CmdCancelBuff cancels a timed beneficial buff cleanly, while ignoring passive auras.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdCancelBuff, Arg: protocol.BuffElixirAegis})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdCancelBuff, Arg: protocol.BuffPartyTrinity})
	snap = w.Snapshot()
	if _, ok := findBuff(snap.Players[0].Buffs, protocol.BuffElixirAegis); ok {
		t.Fatal("expected BuffElixirAegis removed after CmdCancelBuff")
	}
	if _, ok := findBuff(snap.Players[0].Buffs, protocol.BuffPartyTrinity); !ok {
		t.Fatal("expected passive BuffPartyTrinity not cancelled by CmdCancelBuff")
	}

	// 4. Entering Frostspire Sanctum (Wing 1): casting Vanguard Aegis Ward (slot 3) adds BuffAegisShield,
	//    and fighting into Boss combat triggers Boss debuffs/buffs (BuffBossExposed / BuffSolarBurn / BuffBossShielded).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 1})
	w.ApplyInput(peer, protocol.Input{Seq: 1, TargetID: sim.BossEntityID, CastSlot: 3})
	for range 10 {
		w.Step()
	}
	snap = w.Snapshot()
	var local protocol.PlayerSnapshot
	for _, pl := range snap.Players {
		if pl.PeerID == peer {
			local = pl
			break
		}
	}
	if bf, ok := findBuff(local.Buffs, protocol.BuffAegisShield); !ok || bf.RemainingSec == 0 {
		t.Fatalf("expected BuffAegisShield on player after casting slot 3, got %+v", local.Buffs)
	}
	seenBossBuffOrDebuff := false
	for tick := range 600 {
		slot := uint8(1)
		if tick%45 == 0 {
			slot = 4 // Disrupt Bash interrupt -> applies BuffBossExposed
		}
		w.ApplyInput(peer, protocol.Input{Seq: uint32(tick + 2), TargetID: sim.BossEntityID, CastSlot: slot})
		w.Step()
		if len(w.Snapshot().Boss.Buffs) > 0 {
			seenBossBuffOrDebuff = true
			break
		}
	}
	if !seenBossBuffOrDebuff {
		t.Fatal("expected Boss to carry active buff or debuff (Exposed/Burn/Shielded) during combat")
	}
}
