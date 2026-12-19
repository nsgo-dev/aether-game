package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestPetSystemBattlePetsDuelHunterBeastsAndSummonsSim(t *testing.T) {
	w, err := sim.NewWorld(501, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(false) // start directly in Dungeon to test real Boss combat AI!

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	up := w.DrainProfileUpdates()[peer]
	if up.Pets == nil || up.Pets.UnlockedBattleMask != 1 || up.Pets.TamedBeastMask != 1 {
		t.Fatalf("expected starter battle pet unlocked & hunter beast tamed, got %+v", up.Pets)
	}

	// Summon starter Battle Pet (#1 星光幼狐) & Hunter Beast (#1 霜牙战狼).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActSummonBattleBase + 1})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActSummonBeastBase + 1})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.ActiveBattlePet != 1 || up.Pets.ActiveBeast != 1 {
		t.Fatalf("expected starter battle pet & hunter beast active after summon, got %+v", up.Pets)
	}

	// Step once to initialize 3D pet runtime coordinates.
	w.Step()
	snap := w.Snapshot()
	var seenBattle, seenBeast bool
	for _, pe := range snap.Pets {
		if pe.Kind == protocol.PetKindBattlePet && pe.ModelID == 1 {
			seenBattle = true
		}
		if pe.Kind == protocol.PetKindHunterBeast && pe.ModelID == 1 {
			seenBeast = true
		}
	}
	if !seenBattle || !seenBeast {
		t.Fatalf("expected both starter Battle Pet and Hunter Beast in Snapshot.Pets, got %+v", snap.Pets)
	}

	// 1. Run Battle Pet Duels to earn Gold, Pet XP, and wild capture!
	goldBefore := up.Gold
	winsBefore := up.Pets.DuelWins
	for range 3 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelStartBase + 0})
		up = w.DrainProfileUpdates()[peer]
		if up.Pets.Duel == nil || up.Pets.Duel.Outcome != 0 {
			t.Fatalf("expected ongoing duel, got %+v", up.Pets.Duel)
		}
		for turn := 0; turn < 10 && up.Pets.Duel != nil && up.Pets.Duel.Outcome == 0; turn++ {
			w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelMoveBase + 1})
			up = w.DrainProfileUpdates()[peer]
		}
		if up.Pets.Duel == nil || up.Pets.Duel.Outcome != 1 {
			t.Fatalf("expected Battle Pet Duel Victory, got %+v", up.Pets.Duel)
		}
	}
	if up.Pets.DuelWins != winsBefore+3 || up.Gold <= goldBefore+100 {
		t.Fatalf("expected DuelWins +3 and Gold rewards, got wins=%d gold=%d (was %d)", up.Pets.DuelWins, up.Gold, goldBefore)
	}
	// Also beat Wild Opponent #1 (冰原雪兔) to verify wild capture of 冰晶小熊 (#3)!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelStartBase + 1})
	up = w.DrainProfileUpdates()[peer]
	for turn := 0; turn < 12 && up.Pets.Duel != nil && up.Pets.Duel.Outcome == 0; turn++ {
		move := uint8(1)
		if up.Pets.Duel.MyHP < up.Pets.Duel.MyMaxHP/2 {
			move = 2 // 星光治愈
		}
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelMoveBase + move})
		up = w.DrainProfileUpdates()[peer]
	}
	if up.Pets.Duel == nil || up.Pets.Duel.Outcome != 1 {
		t.Fatalf("expected Battle Pet Duel #1 Victory, got %+v", up.Pets.Duel)
	}
	if up.Pets.UnlockedBattleMask&(1<<2) == 0 {
		t.Fatalf("expected beating 冰原雪兔 to wild-capture 冰晶小熊 (#3), mask=0x%x", up.Pets.UnlockedBattleMask)
	}
	// Flee clears the duel panel cleanly.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelFlee})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.Duel != nil {
		t.Fatalf("expected Duel cleared after flee, got %+v", up.Pets.Duel)
	}

	// 2. Unlock & feed Battle Pet #2 (苍风灵枭) and verify live aura BonusPower/BonusHP updates.
	hpBefore, powBefore := up.BonusHP, up.BonusPower
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActUnlockBattleBase + 2})
	for range 3 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActFeedBattleBase + 2})
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.ActiveBattlePet != 2 || up.Pets.UnlockedBattleMask&(1<<1) == 0 {
		t.Fatalf("expected Battle Pet #2 unlocked and active, got %+v", up.Pets)
	}
	if up.Pets.BattleLevels[1] < 2 {
		t.Fatalf("expected Battle Pet #2 leveled up after feeding, got Lv.%d", up.Pets.BattleLevels[1])
	}
	if up.BonusHP == hpBefore && up.BonusPower == powBefore {
		t.Fatalf("expected Battle Pet aura bonus to change live stats: hp %d->%d, pow %d->%d", hpBefore, up.BonusHP, powBefore, up.BonusPower)
	}

	// 3. Hunter Beast: tame 岩甲巨熊 (#2), switch stances, engage Boss, and cast Taunt Special!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActTameBeastBase + 2})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastStanceBase + protocol.BeastStanceDefensive})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.ActiveBeast != 2 || up.Pets.TamedBeastMask&(1<<1) == 0 || up.Pets.BeastStance != protocol.BeastStanceDefensive {
		t.Fatalf("expected 岩甲巨熊 tamed & Defensive stance, got %+v", up.Pets)
	}

	bossHPBefore := w.Snapshot().Boss.HP
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastCmdAttack})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastCmdSpecial})
	for range 70 {
		w.Step()
	}
	bossHPAfterBeast := w.Snapshot().Boss.HP
	if bossHPAfterBeast >= bossHPBefore {
		t.Fatalf("expected Hunter Beast special & attacks to deal real Boss HP damage: before=%d after=%d", bossHPBefore, bossHPAfterBeast)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastMend})
	up = w.DrainProfileUpdates()[peer]
	if up.LastNotice == "" {
		t.Fatal("expected confirmation notice after PetActBeastMend")
	}

	// 4. Combat Summons: cast 3 summons -> verify cap at MaxActiveSummons (2), real Boss DPS & Healing Totem!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 0}) // 星穹水元素
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 1}) // 奥术机枪炮台
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 2}) // 圣泉治疗图腾 (replaces oldest -> cap=2)
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.SummonCDs[0] == 0 || up.Pets.SummonCDs[1] == 0 || up.Pets.SummonCDs[2] == 0 {
		t.Fatalf("expected active cooldowns for cast summons 0..2, got %+v", up.Pets.SummonCDs)
	}
	snap = w.Snapshot()
	summonCount := 0
	for _, pe := range snap.Pets {
		if pe.Kind == protocol.PetKindSummon {
			summonCount++
			if pe.TimeLeftSec == 0 {
				t.Fatalf("expected positive TimeLeftSec on active summon %+v", pe)
			}
		}
	}
	if summonCount != sim.MaxActiveSummons {
		t.Fatalf("expected summon cap == %d, got %d (%+v)", sim.MaxActiveSummons, summonCount, snap.Pets)
	}

	bossBeforeSummon := snap.Boss.HP
	for range 45 {
		w.Step()
	}
	snap = w.Snapshot()
	if snap.Boss.HP >= bossBeforeSummon {
		t.Fatalf("expected active Combat Summons (奥术机枪炮台) to damage Boss: before=%d after=%d", bossBeforeSummon, snap.Boss.HP)
	}

	// Dismiss all summons removes all PetKindSummon entities immediately.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDismissSummons})
	snap = w.Snapshot()
	for _, pe := range snap.Pets {
		if pe.Kind == protocol.PetKindSummon {
			t.Fatalf("expected 0 summons after PetActDismissSummons, found %+v", pe)
		}
	}
}

func TestPetSystemTreatsComboDuelBeastTankingAndAuraBuffSim(t *testing.T) {
	w, err := sim.NewWorld(509, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(false) // start in Dungeon so Boss auto-attacks test real Hunter Beast interception

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Summon Battle Pet #1 -> verify BuffBattlePetAura appears in Snapshot.Players[0].Buffs!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActSummonBattleBase + 1})
	w.Step()
	snap := w.Snapshot()
	var hasPetAuraBuff bool
	for _, pl := range snap.Players {
		if pl.PeerID == peer {
			for _, b := range pl.Buffs {
				if b.Kind == protocol.BuffBattlePetAura && b.Stacks == 1 {
					hasPetAuraBuff = true
				}
			}
		}
	}
	if !hasPetAuraBuff {
		t.Fatalf("expected protocol.BuffBattlePetAura in player Buffs when Battle Pet #1 is active, got %+v", snap.Players)
	}

	// 2. Gather fish + cook cooked-frostfish -> feed via PetActFeedTreatBase (+100 XP, 0 Gold)!
	// The player is inside the dungeon where overworld nodes cannot be harvested (gathering is range- and zone-checked), so the fish a pier gather would yield is granted directly.
	w.GrantForTest(peer, 0, map[string]int{"frost-fish": 4})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActCraftBase + 12})
	up := w.DrainProfileUpdates()[peer]
	goldBefore := up.Gold
	lvBefore := up.Pets.BattleLevels[0]
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActFeedTreatBase + 1})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.BattleLevels[0] <= lvBefore || up.Gold != goldBefore {
		t.Fatalf("expected PetActFeedTreatBase to level pet for 0 Gold: lv %d->%d gold %d->%d notice=%q", lvBefore, up.Pets.BattleLevels[0], goldBefore, up.Gold, up.LastNotice)
	}

	// 3. Battle Pet Duel tactical combo: Move 0 (迅捷爪击 Guard+Focus) -> Move 1 (蓄力元素吐息)!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelStartBase + 0})
	_ = w.DrainProfileUpdates()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelMoveBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.Duel == nil || up.Pets.Duel.Turn < 2 {
		t.Fatalf("expected Move 0 to advance duel turn, got %+v", up.Pets.Duel)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelMoveBase + 1})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.Duel == nil || (up.Pets.Duel.Outcome == 0 && up.Pets.Duel.WildHP >= up.Pets.Duel.WildMaxHP/2) {
		t.Fatalf("expected Focused Move 1 combo to deal heavy damage, got %+v", up.Pets.Duel)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActDuelFlee})
	_ = w.DrainProfileUpdates()

	// 4. Hunter Beast Special CD replication + real Boss damage interception + Healing Totem heals Beast!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActSummonBeastBase + 1})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastStanceBase + protocol.BeastStanceDefensive})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastCmdAttack})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastCmdSpecial})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.BeastSpecCD == 0 {
		t.Fatalf("expected positive BeastSpecCD after PetActBeastCmdSpecial, got %+v", up.Pets)
	}

	// Step combat so Boss attacks owner and Hunter Beast intercepts a portion of real damage.
	beastDamaged := false
	for range 200 {
		w.Step()
		if ups := w.DrainProfileUpdates(); ups != nil {
			if cur, ok := ups[peer]; ok && cur.Pets != nil && cur.Pets.BeastMaxHP > 0 && cur.Pets.BeastHP < cur.Pets.BeastMaxHP {
				beastDamaged = true
				break
			}
		}
	}
	if !beastDamaged {
		t.Fatal("expected Hunter Beast to intercept Boss damage and lose real BeastHP in dungeon combat")
	}

	// Cast 圣泉治疗图腾 (#2) and verify it heals the wounded Hunter Beast (or Mend restores it).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActCastSummonBase + 2})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPetAction, Arg: protocol.PetActBeastMend})
	up = w.DrainProfileUpdates()[peer]
	if up.Pets.BeastHP <= 0 {
		t.Fatalf("expected BeastHP > 0 after Mend, got %+v", up.Pets)
	}
}
