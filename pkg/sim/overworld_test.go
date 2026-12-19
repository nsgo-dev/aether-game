package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestJumpWindGlidingDashAndStamina(t *testing.T) {
	w, err := sim.NewWorld(201, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "Traveler", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	// Jump (Space rising edge) launches the character upward into Airborne state.
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	for range 12 {
		w.Step()
	}
	snap := w.Snapshot()
	if snap.Players[0].Y <= 0.5 || snap.Players[0].Flags&protocol.PlayerFlagAirborne == 0 {
		t.Fatalf("expected airborne player after jump, got Y=%f flags=%b", snap.Players[0].Y, snap.Players[0].Flags)
	}

	// Press Jump again while airborne to open Wind Glider and drain stamina slowly.
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump, MoveZ: -1})
	w.Step()
	w.ApplyInput(peer, protocol.Input{MoveZ: -1})
	for range 5 {
		w.Step()
	}
	snap = w.Snapshot()
	if snap.Players[0].Flags&protocol.PlayerFlagGliding == 0 {
		t.Fatalf("expected PlayerFlagGliding after mid-air jump press, flags=%b", snap.Players[0].Flags)
	}
	if snap.Players[0].Stamina >= snap.Players[0].MaxStamina {
		t.Fatalf("expected gliding to consume stamina, got %f/%f", snap.Players[0].Stamina, snap.Players[0].MaxStamina)
	}

	// Let player land and dash with Shift -> stamina drops by >= 22 and PlayerFlagDashing sets.
	for range 120 {
		w.ApplyInput(peer, protocol.Input{})
		w.Step()
	}
	beforeDash := w.Snapshot().Players[0].Stamina
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagDash, MoveX: 1})
	w.Step()
	afterDash := w.Snapshot().Players[0]
	if afterDash.Flags&protocol.PlayerFlagDashing == 0 {
		t.Fatalf("expected PlayerFlagDashing on Shift press, flags=%b", afterDash.Flags)
	}
	if afterDash.Stamina > beforeDash-20 {
		t.Fatalf("expected dash to spend stamina: before=%f after=%f", beforeDash, afterDash.Stamina)
	}
}

func TestElementalReactionsMythicScalingAndOverworldMobs(t *testing.T) {
	w, err := sim.NewWorld(202, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "Mage", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	// Mythic difficulty (2) scales Aether Sentinel from 1800 -> 3960 HP.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: 2})
	w.Step()
	// The difficulty change restarts the wing run on its first trash pack; this test is about the boss itself.
	w.SkipWingToFinalBossForTest()
	snap := w.Snapshot()
	if snap.Difficulty != 2 || snap.Boss.MaxHP != 3960 {
		t.Fatalf("Mythic boss MaxHP = %d (diff=%d), want 3960 (diff=2)", snap.Boss.MaxHP, snap.Difficulty)
	}

	// Trigger Ember (Solar Burn, slot 2) then Storm (Arcane Bolt, slot 1) -> Flashfire reaction!
	w.ApplyInput(peer, protocol.Input{CastSlot: 2})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	for range 45 {
		w.Step()
	}
	if w.Snapshot().Boss.Element != protocol.ElementEmber {
		t.Fatalf("expected Ember aura on boss after Solar Burn, got %d", w.Snapshot().Boss.Element)
	}
	// Cast Storm (Arcane Bolt, slot 1) to detonate Flashfire!
	w.ApplyInput(peer, protocol.Input{CastSlot: 1})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	sawReaction := false
	for range 45 {
		w.Step()
		for _, ev := range w.Snapshot().Events {
			if ev.Kind == protocol.EventReaction && ev.Label == sim.ReactionFlashfire {
				sawReaction = true
			}
		}
	}
	if !sawReaction {
		t.Fatal("expected Ember + Storm to trigger the Flashfire elemental reaction")
	}

	// Return to Overworld (ZoneHub): every regular camp spawns a pack of 2-4 monsters (2 + camp index mod 3) and every world elite or boss spawns alone.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdReturnHub})
	w.Step()
	hubSnap := w.Snapshot()
	wantMobs := 0
	for i, camp := range world.MonsterCamps {
		if camp.Kind >= 4 {
			wantMobs++
		} else {
			wantMobs += 2 + i%3
		}
	}
	if hubSnap.Zone != protocol.ZoneHub || len(hubSnap.Adds) != wantMobs {
		t.Fatalf("expected %d overworld wild monsters, got %d (zone=%d)", wantMobs, len(hubSnap.Adds), hubSnap.Zone)
	}
	perName := make(map[string]int)
	for _, a := range hubSnap.Adds {
		perName[a.Name]++
	}
	for i, camp := range world.MonsterCamps {
		if camp.Kind < 4 && perName[camp.Name] < 2 {
			t.Fatalf("camp %d %q spawned %d monsters, want a pack", i, camp.Name, perName[camp.Name])
		}
	}

	// Invest the level 3 talent point & buy a potion (25 gold) & teleport to the default Sanctuary waypoint (sim.WaypointTeleportGold).
	w.SetLevelForTest(peer, 3)
	// Waypoint teleports are refused in combat: let the boss fight's combat state run out first.
	for range 7 * 30 {
		w.Step()
	}
	w.DrainProfileUpdates()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInvestTalent, Arg: 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdBuyItem, Arg: 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: 0})
	updates := w.DrainProfileUpdates()
	prof, ok := updates[peer]
	if !ok || prof.TalentRanks[0] != 1 || prof.Gold != 75-sim.WaypointTeleportGold {
		t.Fatalf("unexpected profile after talent+shop: ok=%v gold=%d ranks=%v", ok, prof.Gold, prof.TalentRanks)
	}
}

func TestOverworldWindCurrentUpdraft(t *testing.T) {
	w, err := sim.NewWorld(203, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(20)
	if err := w.AddPlayer(peer, "Amber", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	wc := world.WindCurrents[0]
	// Run NW toward WindCurrents[0] (-18, -8) until inside its updraft column.
	for range 120 {
		snap := w.Snapshot()
		p := snap.Players[0]
		dx := wc.X - p.X
		dz := wc.Z - p.Z
		if dx*dx+dz*dz <= (wc.Radius-1)*(wc.Radius-1) {
			break
		}
		var mx, mz float32
		if dx < -0.5 {
			mx = -1
		} else if dx > 0.5 {
			mx = 1
		}
		if dz < -0.5 {
			mz = -1
		} else if dz > 0.5 {
			mz = 1
		}
		w.ApplyInput(peer, protocol.Input{MoveX: mx, MoveZ: mz})
		w.Step()
	}
	beforeY := w.Snapshot().Players[0].Y
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
	for range 25 {
		w.Step()
	}
	after := w.Snapshot().Players[0]
	if after.Y <= beforeY+4.0 || after.Flags&protocol.PlayerFlagGliding == 0 {
		t.Fatalf("expected Gale updraft to lift player into gliding: beforeY=%.2f y=%.2f flags=%b", beforeY, after.Y, after.Flags)
	}
}

func TestSkillComboAoEBurstAndUpgrade(t *testing.T) {
	w, err := sim.NewWorld(204, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	peer := netplay.PeerID(30)
	if err := w.AddPlayer(peer, "Jiyue", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	// Slot 6 Elemental Burst requires 100 energy; starting energy is 40 so it must be blocked initially.
	startHP := w.Snapshot().Boss.HP
	w.ApplyInput(peer, protocol.Input{CastSlot: 6})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	for range 5 {
		w.Step()
	}
	if w.Snapshot().Boss.HP != startHP {
		t.Fatalf("expected Burst slot 6 to be blocked at 40 energy, boss HP changed %d -> %d", startHP, w.Snapshot().Boss.HP)
	}

	// Cast Slot 5 (Storm Nova AoE, +28 energy) + 3x Slot 1 (Arcane Bolt 3-hit combo, +14/+14/+26 energy) -> reaches 100 energy!
	w.ApplyInput(peer, protocol.Input{CastSlot: 5})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	sawAoE := false
	for range 10 {
		w.Step()
		for _, ev := range w.Snapshot().Events {
			if ev.Kind == protocol.EventSkillBurst && ev.Label == "Storm Nova" {
				sawAoE = true
			}
		}
	}
	if !sawAoE {
		t.Fatal("expected Slot 5 Storm Nova AoE to emit EventSkillBurst")
	}

	// Execute 3-hit Normal Attack combo on Slot 1.
	for hit := 1; hit <= 3; hit++ {
		w.ApplyInput(peer, protocol.Input{CastSlot: 1})
		w.Step()
		w.ApplyInput(peer, protocol.Input{})
		for range 45 {
			w.Step()
		}
	}
	snap := w.Snapshot()
	if snap.Players[0].ComboStep != 3 {
		t.Fatalf("expected ComboStep == 3 after 3 consecutive normal attacks, got %d", snap.Players[0].ComboStep)
	}
	if snap.Players[0].Energy < 99.5 {
		t.Fatalf("expected Energy == 100 after AoE + 3-hit combo, got %.1f", snap.Players[0].Energy)
	}

	// Now unleash Slot 6 Elemental Burst (Celestial Cataclysm)!
	hpBeforeBurst := snap.Boss.HP
	w.ApplyInput(peer, protocol.Input{CastSlot: 6})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	sawBurst := false
	for range 12 {
		w.Step()
		for _, ev := range w.Snapshot().Events {
			if ev.Kind == protocol.EventSkillBurst && ev.Label == "Celestial Cataclysm" {
				sawBurst = true
			}
		}
	}
	afterBurst := w.Snapshot()
	if !sawBurst || afterBurst.Boss.HP >= hpBeforeBurst-150 || afterBurst.Players[0].Energy > 1.0 {
		t.Fatalf("expected Celestial Cataclysm burst to deal massive damage and spend energy: saw=%v hp=%d->%d energy=%.1f",
			sawBurst, hpBeforeBurst, afterBurst.Boss.HP, afterBurst.Players[0].Energy)
	}
}

func TestOverworldSkyseedBoostsMaxStamina(t *testing.T) {
	w, err := sim.NewWorld(205, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(31)
	if err := w.AddPlayer(peer, "Corvin", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	// Walk directly to skyseed-plaza-east (32, -18) and jump to collect it.
	oc := world.Skyseeds[1]
	for range 260 {
		p := w.Snapshot().Players[0]
		dx := oc.X - p.X
		dz := oc.Z - p.Z
		if dx*dx+dz*dz <= 2.2*2.2 {
			break
		}
		var mx, mz float32
		if dx < -0.5 {
			mx = -1
		} else if dx > 0.5 {
			mx = 1
		}
		if dz < -0.5 {
			mz = -1
		} else if dz > 0.5 {
			mz = 1
		}
		w.ApplyInput(peer, protocol.Input{MoveX: mx, MoveZ: mz})
		w.Step()
	}
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
	for range 15 {
		w.Step()
	}
	after := w.Snapshot().Players[0]
	if after.MaxStamina < 109.5 {
		t.Fatalf("expected collecting a Skyseed to raise MaxStamina from 100 -> 110, got %.1f", after.MaxStamina)
	}
}

func TestOverworldPacksSpawnDeterministicallyAroundTheirCamp(t *testing.T) {
	spawn := func() []protocol.AddSnapshot {
		w, err := sim.NewWorld(202, 30)
		if err != nil {
			t.Fatalf("NewWorld: %v", err)
		}
		w.SetStartInHub(true)
		return w.Snapshot().Adds
	}
	a, b := spawn(), spawn()
	if len(a) != len(b) || len(a) <= len(world.MonsterCamps) {
		t.Fatalf("spawned %d and %d monsters for %d camps, want the same packs both times", len(a), len(b), len(world.MonsterCamps))
	}
	seen := make(map[[2]float32]bool, len(a))
	for i := range a {
		if a[i].EntityID != b[i].EntityID || a[i].X != b[i].X || a[i].Z != b[i].Z {
			t.Fatalf("monster %d differs between two worlds: %+v vs %+v", i, a[i], b[i])
		}
		// Pack members fall back to the camp center only next to town or water; every other member stands apart.
		seen[[2]float32{a[i].X, a[i].Z}] = true
	}
	if len(seen) <= len(world.MonsterCamps) {
		t.Fatalf("only %d distinct spawn spots for %d monsters, want packs spread around their camps", len(seen), len(a))
	}
}
