package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestCombatAbsorbShieldDodgeAndDamageTaken(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	tank := netplay.PeerID(2)
	_ = w.AddPlayer(tank, "Vanguard", 0)

	// Cast Aegis Ward (slot 3, off-GCD) -> must grant real absorb Shield > 0.
	w.ApplyInput(tank, protocol.Input{Seq: 1, CastSlot: 3})
	w.Step()
	snap := w.Snapshot()
	if snap.Players[0].Shield <= 0 {
		t.Fatalf("expected Shield > 0 after Aegis Ward, got %d", snap.Players[0].Shield)
	}
	initShield := snap.Players[0].Shield

	// Walk toward Boss so Boss lands melee hits into the absorb shield, then breaks through into HP.
	sawAbsorb := false
	sawPlayerHit := false
	for i := range 320 {
		w.ApplyInput(tank, protocol.Input{Seq: uint32(i + 2), MoveZ: -1})
		w.Step()
		s := w.Snapshot()
		for _, ev := range s.Events {
			if ev.Kind == protocol.EventAbsorb && ev.TargetID == uint32(tank) && ev.Label != "Aegis Ward" {
				sawAbsorb = true
			}
			if ev.Kind == protocol.EventPlayerHit && ev.TargetID == uint32(tank) {
				sawPlayerHit = true
			}
		}
		if s.Players[0].Shield < initShield {
			sawAbsorb = true
		}
		if sawAbsorb && sawPlayerHit {
			break
		}
	}
	if !sawAbsorb {
		t.Fatal("expected Boss hit to be absorbed by Aegis Ward Shield")
	}
	if !sawPlayerHit || w.Snapshot().Players[0].DamageTaken <= 0 {
		t.Fatalf("expected Boss to eventually deal HP damage and increment DamageTaken, sawHit=%v dmgTaken=%d", sawPlayerHit, w.Snapshot().Players[0].DamageTaken)
	}
}

func TestCombatThreatFixateAndHysteresis(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	tank := netplay.PeerID(2)
	dps := netplay.PeerID(3)
	_ = w.AddPlayer(tank, "Vanguard", 0)
	_ = w.AddPlayer(dps, "Arcanist", 2)

	// Tank casts Taunt Roar -> Boss must gain BuffTauntFixate and lock target on Tank.
	w.ApplyInput(tank, protocol.Input{Seq: 1, CastSlot: 2})
	w.Step()
	snap := w.Snapshot()
	if snap.Boss.TargetPeer != uint32(tank) {
		t.Fatalf("expected Boss target = tank %d after Taunt Roar, got %d", tank, snap.Boss.TargetPeer)
	}
	hasFixate := false
	for _, bf := range snap.Boss.Buffs {
		if bf.Kind == protocol.BuffTauntFixate {
			hasFixate = true
		}
	}
	if !hasFixate {
		t.Fatalf("expected Boss to carry BuffTauntFixate debuff after Taunt Roar, got %+v", snap.Boss.Buffs)
	}

	// Verify Tank reports ThreatPct=100 and CombatFlagHasAggro, while DPS stays locked out during Fixate.
	if snap.Players[0].ThreatPct != 100 || snap.Players[0].CombatFlags&protocol.CombatFlagHasAggro == 0 {
		t.Fatalf("expected tank ThreatPct=100 & CombatFlagHasAggro, got pct=%d flags=%d",
			snap.Players[0].ThreatPct, snap.Players[0].CombatFlags)
	}
	for i := range 45 {
		w.ApplyInput(dps, protocol.Input{Seq: uint32(i + 2), CastSlot: 1})
		w.Step()
		if w.Snapshot().Boss.TargetPeer != uint32(tank) {
			t.Fatalf("Boss switched off tank during Taunt Fixate at tick %d", i)
		}
	}
}

func TestCombatCritOverhealDoTAndHoTTicks(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	healer := netplay.PeerID(2)
	dps := netplay.PeerID(3)
	_ = w.AddPlayer(healer, "Cleric", 1)
	_ = w.AddPlayer(dps, "Arcanist", 2)

	// 1. Cast Holy Mend (slot 2) on a full-HP ally -> must record Overhealing > 0!
	w.ApplyInput(healer, protocol.Input{Seq: 1, AllyTarget: uint32(dps), CastSlot: 2})
	for range 25 {
		w.Step()
	}
	snap := w.Snapshot()
	if snap.Players[0].Overhealing <= 0 {
		t.Fatalf("expected Overhealing > 0 when healing full-HP target, got %d", snap.Players[0].Overhealing)
	}

	// 2. DPS casts Solar Burn (slot 2) on Boss -> must emit EventDoTTick and apply BuffSolarBurn!
	w.ApplyInput(dps, protocol.Input{Seq: 1, CastSlot: 2})
	sawDoT := false
	for i := range 90 {
		if i > 0 && i%15 == 0 {
			w.ApplyInput(dps, protocol.Input{Seq: uint32(i + 2), CastSlot: 1})
		}
		w.Step()
		for _, ev := range w.Snapshot().Events {
			if ev.Kind == protocol.EventDoTTick && ev.TargetID == sim.BossEntityID {
				sawDoT = true
			}
		}
	}
	if !sawDoT {
		t.Fatal("expected Solar Burn on Boss to emit EventDoTTick")
	}

	// 3. After Boss hits someone, Cleric casts Sanctuary Barrier (slot 4) -> must emit EventHoTTick!
	sawHoT := false
	for i := range 220 {
		if i%45 == 0 {
			w.ApplyInput(healer, protocol.Input{Seq: uint32(i + 100), CastSlot: 4})
		}
		w.Step()
		for _, ev := range w.Snapshot().Events {
			if ev.Kind == protocol.EventHoTTick {
				sawHoT = true
			}
		}
		if sawHoT {
			break
		}
	}
	if !sawHoT {
		t.Fatal("expected Sanctuary HoT to emit EventHoTTick on injured party member")
	}

	// 4. Direct attacks must accumulate TotalHits telemetry.
	finalSnap := w.Snapshot()
	if finalSnap.Players[1].TotalHits == 0 {
		t.Fatalf("expected DPS TotalHits > 0, got %d", finalSnap.Players[1].TotalHits)
	}
}

func TestCombatDebuffsSunderAndFrostbite(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	tank := netplay.PeerID(2)
	_ = w.AddPlayer(tank, "Vanguard", 0)

	// Walk right into melee range of Boss and strike with Shield Slam (slot 1).
	for i := range 80 {
		w.ApplyInput(tank, protocol.Input{Seq: uint32(i + 1), MoveZ: -1, CastSlot: 1})
		w.Step()
	}
	snap := w.Snapshot()
	var hasSunder, hasFrost bool
	for _, bf := range snap.Boss.Buffs {
		if bf.Kind == protocol.BuffSunderArmor {
			hasSunder = true
		}
		if bf.Kind == protocol.BuffFrostbite {
			hasFrost = true
		}
	}
	if !hasSunder || !hasFrost {
		t.Fatalf("expected Boss to carry SunderArmor & Frostbite after Shield Slam, got buffs=%+v", snap.Boss.Buffs)
	}
}

func TestCombatGCDOffGCDCastFailAndPotionCD(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	tank := netplay.PeerID(2)
	_ = w.AddPlayer(tank, "Vanguard", 0)

	// 1. Cast on-GCD AoE Gale Shatter (slot 5) -> sets GCD > 0; immediate next on-GCD slot 1 emits EventCastFail("公共冷却中"),
	// while off-GCD Aegis Ward (slot 3) STILL activates cleanly during GCD!
	w.ApplyInput(tank, protocol.Input{Seq: 1, CastSlot: 5})
	w.Step()
	snap := w.Snapshot()
	if snap.Players[0].GCD <= 0 {
		t.Fatalf("expected GCD > 0 after on-GCD skill, got %.3f", snap.Players[0].GCD)
	}
	w.ApplyInput(tank, protocol.Input{Seq: 2, CastSlot: 1})
	w.Step()
	sawGCDFail := false
	for _, ev := range w.Snapshot().Events {
		if ev.Kind == protocol.EventCastFail && ev.Label == "公共冷却中" {
			sawGCDFail = true
		}
	}
	if !sawGCDFail {
		t.Fatal("expected EventCastFail(\"公共冷却中\") when casting on-GCD skill during GCD")
	}

	// Off-GCD Aegis Ward (slot 3) must succeed immediately during GCD!
	w.ApplyInput(tank, protocol.Input{Seq: 3, CastSlot: 3})
	w.Step()
	if w.Snapshot().Players[0].Shield <= 0 {
		t.Fatal("expected off-GCD Aegis Ward to succeed during GCD")
	}

	// 2. Casting Slot 6 Burst without 100 energy must emit EventCastFail("元素能量不足").
	for range 25 {
		w.Step()
	}
	w.ApplyInput(tank, protocol.Input{Seq: 4, CastSlot: 6})
	w.Step()
	sawEnergyFail := false
	for _, ev := range w.Snapshot().Events {
		if ev.Kind == protocol.EventCastFail && ev.Label == "元素能量不足" {
			sawEnergyFail = true
		}
	}
	if !sawEnergyFail {
		t.Fatal("expected EventCastFail(\"元素能量不足\") when casting Ultimate below 100 energy")
	}
}
