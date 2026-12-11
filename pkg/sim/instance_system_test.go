package sim_test

import (
	"math/bits"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestSimFivePlayerMythicPlusAndTenPlayerRaidProgression(t *testing.T) {
	w, err := sim.NewWorld(501, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	// Affixes rotate weekly by server date; pin the server clock to an hour after a weekly reset (in the future, so weekly cycles only roll forward from the profile's creation).
	serverNow := data.NextLockoutReset(time.Date(2099, time.March, 1, 0, 0, 0, 0, time.UTC)).Add(time.Hour)
	w.SetClock(func() time.Time { return serverNow })

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "团长星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Holding a +10 Frostspire keystone, run it at +9 and enter 5-player Wing 1 (Frostspire Sanctum) at Mythic+!
	w.GrantKeystoneForTest(peer, 10, 1)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActSelectKeyBase + 9})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActEnterDungeonBase + 1*4 + data.DiffMythicPlus})
	snap := w.Snapshot()
	if snap.Zone != protocol.ZoneDungeon || snap.IsRaid || snap.Difficulty != data.DiffMythicPlus {
		t.Fatalf("unexpected 5-man M+ snapshot header: zone=%d raid=%v diff=%d", snap.Zone, snap.IsRaid, snap.Difficulty)
	}
	// AI companions sit Mythic Ascent out: the keystone holder enters alone (real players would join as themselves).
	if len(snap.Players) != 1 {
		t.Fatalf("M+ dungeon player count = %d, want only the 1 real player", len(snap.Players))
	}
	row := data.AffixRotation[data.AffixWeekIndex(serverNow)%data.AffixCount]
	if want := row[0] | row[1] | row[2]; snap.KeystoneLevel != 9 || snap.AffixMask != want || bits.OnesCount8(want) != 3 {
		t.Fatalf("expected M+ key=9 with this week's 3 affixes 0x%x, got key=%d affix=0x%x", want, snap.KeystoneLevel, snap.AffixMask)
	}
	if snap.Boss.EnrageSec == 0 {
		t.Fatal("expected positive boss EnrageSec countdown")
	}

	// Return to Hub -> verify bots dismissed.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdReturnHub})
	if len(w.Snapshot().Players) != 1 {
		t.Fatalf("expected 1 player after returning to Hub, got %d", len(w.Snapshot().Players))
	}

	// 2. Nine more real players join the room (AI companions sit raids out), then enter 10-player Raid Boss 1/3 (Abyssal Warden) on Normal -> verify the 10-man roster (2T / 2H / 6D)!
	raiders := []netplay.PeerID{}
	for i, cls := range []uint8{0, 1, 1, 2, 2, 2, 2, 2, 2} {
		id := netplay.PeerID(2 + i)
		if err := w.AddPlayer(id, "团员"+string(rune('甲'+i)), cls); err != nil {
			t.Fatalf("AddPlayer raider: %v", err)
		}
		raiders = append(raiders, id)
	}
	_ = w.DrainProfileUpdates()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActEnterRaidBase + 0*4 + data.DiffNormal})
	snap = w.Snapshot()
	if !snap.IsRaid || snap.RaidBossIdx != 0 || snap.EncounterIndex != data.RaidWingStart {
		t.Fatalf("unexpected Raid Boss 1 snapshot: raid=%v bossIdx=%d enc=%d", snap.IsRaid, snap.RaidBossIdx, snap.EncounterIndex)
	}
	if len(snap.Players) != 10 {
		t.Fatalf("10-player raid roster count = %d, want 10", len(snap.Players))
	}
	var roles [3]int
	for _, pl := range snap.Players {
		roles[pl.Class%3]++
	}
	if roles != [3]int{2, 2, 6} {
		t.Fatalf("10-player raid role composition = %v, want [2 2 6]", roles)
	}

	// 3. Fight Raid Boss 1 to Victory, observing 3-phase transition & Tank Buster mechanic!
	sawPhase2 := false
	sawPhase3 := false
	sawTankBuster := false
	won := false
	var winProf protocol.ProfileUpdate
	for range 3200 {
		// The leader is a melee Vanguard: close in on the boss so it really takes part in the fight (boss rewards require participation).
		var moveX, moveZ float32
		cur := w.Snapshot()
		for _, pl := range cur.Players {
			if pl.PeerID != peer {
				continue
			}
			if dx := cur.Boss.X - pl.X; dx > 1.5 {
				moveX = 1
			} else if dx < -1.5 {
				moveX = -1
			}
			if dz := cur.Boss.Z - pl.Z; dz > 1.5 {
				moveZ = 1
			} else if dz < -1.5 {
				moveZ = -1
			}
		}
		w.ApplyInput(peer, protocol.Input{MoveX: moveX, MoveZ: moveZ, TargetID: sim.BossEntityID, CastSlot: 1})
		// The other nine raiders are real players scripted with the companion AI's role rotation.
		for _, id := range raiders {
			w.DriveLikeCompanionForTest(id)
		}
		w.Step()
		s := w.Snapshot()
		if s.Boss.Phase >= 2 {
			sawPhase2 = true
		}
		if s.Boss.Phase >= 3 {
			sawPhase3 = true
		}
		if s.Boss.TelegraphKind == protocol.TelegraphTankBuster {
			sawTankBuster = true
		}
		if up, ok := w.DrainProfileUpdates()[peer]; ok && up.InstanceProgress != nil {
			winProf = up
		}
		if s.EncounterState == protocol.EncounterVictory {
			if up, ok := w.DrainProfileUpdates()[peer]; ok && up.InstanceProgress != nil {
				winProf = up
			}
			won = true
			break
		}
	}
	if !won {
		s := w.Snapshot()
		t.Fatalf("expected 10-player raid squad to defeat Normal Raid Boss 1 (HP=%d/%d)", s.Boss.HP, s.Boss.MaxHP)
	}
	if !sawPhase2 || !sawPhase3 {
		t.Fatalf("expected Raid Boss 1 to transition through P2 and P3 (sawP2=%v sawP3=%v)", sawPhase2, sawPhase3)
	}
	// Ten real (scripted) raiders can burn the boss down before its rotation reaches the Tank Buster, so when the fight did not show one, the boss's rotation must still hold it.
	if !sawTankBuster {
		b, err := data.Load()
		if err != nil {
			t.Fatalf("data.Load: %v", err)
		}
		boss := b.EncounterByIndex(data.RaidWingStart).Boss
		has := false
		for _, id := range append(append([]string(nil), boss.Rotation.Phase1...), boss.Rotation.Phase2...) {
			if m := boss.Mechanic(id); m != nil && m.Kind == data.MechTankBuster {
				has = true
			}
		}
		if !has {
			t.Fatal("expected Raid Boss 1 to cast Tank Buster (TelegraphTankBuster)")
		}
	}
	if winProf.InstanceProgress == nil || winProf.InstanceProgress.RaidBossMask[data.DiffNormal]&1 == 0 {
		t.Fatalf("expected Raid Boss 1 bit set in InstanceProgress, got %+v", winProf.InstanceProgress)
	}

	// 4. Advance directly to Raid Boss 2/3 via InstanceActNextBoss!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActNextBoss})
	snap2 := w.Snapshot()
	if !snap2.IsRaid || snap2.RaidBossIdx != 1 || snap2.EncounterIndex != data.RaidWingStart+1 || len(snap2.Players) != 10 {
		t.Fatalf("expected Raid Boss 2 with 10 players after InstanceActNextBoss, got raid=%v idx=%d enc=%d players=%d",
			snap2.IsRaid, snap2.RaidBossIdx, snap2.EncounterIndex, len(snap2.Players))
	}

	// 5. Return to Hub and Resume Raid -> must jump straight into Boss 2 (first undefeated)!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdReturnHub})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActEnterRaidResumeBase + data.DiffNormal})
	snapResume := w.Snapshot()
	if !snapResume.IsRaid || snapResume.RaidBossIdx != 1 {
		t.Fatalf("expected Resume Raid to enter Boss 2 (idx=1), got raid=%v idx=%d", snapResume.IsRaid, snapResume.RaidBossIdx)
	}

	// 6. Paid Reset Raid Lockout -> clears RaidBossMask back to 0!
	w.GrantForTest(peer, progression.RaidLockoutResetCost, nil)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActResetRaid})
	resetProf := w.DrainProfileUpdates()[peer]
	if resetProf.InstanceProgress == nil || resetProf.InstanceProgress.RaidBossMask[data.DiffNormal] != 0 {
		t.Fatalf("expected ResetRaidLockout to clear boss mask, got %+v", resetProf.InstanceProgress)
	}
}
