package sim_test

import (
	"errors"
	"math"
	"sync"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestTrinityAbilitiesTauntAndHealAlly(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	tank := netplay.PeerID(2)
	healer := netplay.PeerID(3)
	dps := netplay.PeerID(4)
	_ = w.AddPlayer(tank, "Vanguard", 0)
	_ = w.AddPlayer(healer, "Cleric", 1)
	_ = w.AddPlayer(dps, "Arcanist", 2)

	initialBossHP := w.Snapshot().Boss.HP

	// DPS casts Arcane Bolt (slot 1), Tank casts Taunt Roar (slot 2) + Aegis Ward (slot 3).
	w.ApplyInput(dps, protocol.Input{Seq: 1, CastSlot: 1})
	w.ApplyInput(tank, protocol.Input{Seq: 1, CastSlot: 2})
	for range 20 {
		w.Step()
	}
	w.ApplyInput(tank, protocol.Input{Seq: 2, CastSlot: 3})
	w.Step()

	snap := w.Snapshot()
	if snap.Boss.HP >= initialBossHP {
		t.Fatalf("boss HP = %d, want < %d after Arcane Bolt", snap.Boss.HP, initialBossHP)
	}
	if snap.Boss.TargetPeer != uint32(tank) {
		t.Fatalf("boss target = %d, want tank %d after Taunt Roar", snap.Boss.TargetPeer, tank)
	}
	if snap.Players[0].Flags&protocol.PlayerFlagShielded == 0 || snap.Players[0].Shield <= 0 {
		t.Fatalf("expected tank to carry PlayerFlagShielded and Shield > 0 after Aegis Ward, flags=%d shield=%d", snap.Players[0].Flags, snap.Players[0].Shield)
	}
	if snap.Players[2].DamageDone <= 0 {
		t.Fatalf("expected DPS DamageDone > 0, got %d", snap.Players[2].DamageDone)
	}

	// Let boss break through Aegis Ward absorb shield and deal HP damage, then verify Cleric Holy Mend heals the tank directly.
	var tankDamagedHP int32
	for range 260 {
		w.Step()
		cur := w.Snapshot().Players[0].HP
		if cur < w.Snapshot().Players[0].MaxHP {
			tankDamagedHP = cur
			break
		}
	}
	if tankDamagedHP == 0 {
		t.Fatal("expected boss to deal melee damage to tank")
	}

	w.ApplyInput(healer, protocol.Input{Seq: 1, AllyTarget: uint32(tank), CastSlot: 2})
	for range 25 {
		w.Step()
	}
	after := w.Snapshot()
	if after.Players[1].HealingDone <= 0 {
		t.Fatalf("expected healer HealingDone > 0 after Holy Mend")
	}
	if after.Players[0].HP <= tankDamagedHP && after.Players[0].HP != after.Players[0].MaxHP {
		t.Fatalf("expected tank HP to rise after heal: before=%d after=%d", tankDamagedHP, after.Players[0].HP)
	}
}

func TestInterruptBossVoidBoltAppliesExposed(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	dps := netplay.PeerID(2)
	_ = w.AddPlayer(dps, "Arcanist", 2)

	// Wait until Boss begins casting interruptible Void Bolt.
	sawInterruptible := false
	for range 200 {
		w.Step()
		if w.Snapshot().Boss.Flags&protocol.BossFlagInterruptible != 0 {
			sawInterruptible = true
			break
		}
	}
	if !sawInterruptible {
		t.Fatal("expected boss to begin interruptible Void Bolt cast")
	}

	// Arcanist uses slot 3 (Counterspell) to interrupt.
	w.ApplyInput(dps, protocol.Input{Seq: 1, CastSlot: 3})
	w.Step()

	snap := w.Snapshot()
	if snap.Boss.CastName != "" {
		t.Fatalf("expected boss cast to be interrupted, still casting %q", snap.Boss.CastName)
	}
	if snap.Boss.Flags&protocol.BossFlagExposed == 0 {
		t.Fatal("expected BossFlagExposed after successful interrupt")
	}
	foundInterruptEvent := false
	for _, ev := range snap.Events {
		if ev.Kind == protocol.EventInterrupt {
			foundInterruptEvent = true
			break
		}
	}
	if !foundInterruptEvent {
		t.Fatal("expected EventInterrupt in combat event stream")
	}
}

func TestClericPurifyDispelsAbyssalCurse(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	healer := netplay.PeerID(2)
	_ = w.AddPlayer(healer, "Cleric", 1)

	// Let Void Bolt finish uninterrupted so healer receives Abyssal Curse.
	cursed := false
	for range 260 {
		w.Step()
		if w.Snapshot().Players[0].Flags&protocol.PlayerFlagCursed != 0 {
			cursed = true
			break
		}
	}
	if !cursed {
		t.Fatal("expected uninterrupted Void Bolt to apply PlayerFlagCursed")
	}

	// Cleric casts slot 3 (Purify Pulse) to dispel the curse.
	w.ApplyInput(healer, protocol.Input{Seq: 1, AllyTarget: uint32(healer), CastSlot: 3})
	w.Step()

	if w.Snapshot().Players[0].Flags&protocol.PlayerFlagCursed != 0 {
		t.Fatal("expected Purify Pulse to dispel PlayerFlagCursed")
	}
}

func TestFillBotsCompletesTrinityAndSoloClearsOrTransitionsPhase2(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld error: %v", err)
	}
	w.SetFillBots(true)

	// One human DPS joins -> Tank AI and Healer AI spawn automatically.
	human := netplay.PeerID(2)
	_ = w.AddPlayer(human, "Traveler", 2)
	if w.PlayerCount() != 3 {
		t.Fatalf("player count with FillBots = %d, want 3", w.PlayerCount())
	}

	// Second human joins as Tank -> Tank AI is replaced seamlessly.
	humanTank := netplay.PeerID(3)
	_ = w.AddPlayer(humanTank, "FriendTank", 0)
	if w.PlayerCount() != 3 {
		t.Fatalf("player count after human Tank replaces bot = %d, want 3", w.PlayerCount())
	}
	botCount := 0
	for _, p := range w.Snapshot().Players {
		if p.Flags&protocol.PlayerFlagBot != 0 {
			botCount++
		}
	}
	if botCount != 1 {
		t.Fatalf("expected 1 remaining bot (Healer), got %d", botCount)
	}

	// Run encounter with AI party assisting and confirm Phase 2 or Victory is reached.
	reachedPhase2 := false
	for range 1200 {
		w.ApplyInput(human, protocol.Input{CastSlot: 1})
		w.ApplyInput(humanTank, protocol.Input{CastSlot: 1})
		w.Step()
		snap := w.Snapshot()
		if snap.Boss.Phase == 2 || snap.EncounterState == protocol.EncounterVictory {
			reachedPhase2 = true
			break
		}
	}
	if !reachedPhase2 {
		snap := w.Snapshot()
		t.Fatalf("expected party + AI bots to push boss to Phase 2; boss HP=%d/%d phase=%d",
			snap.Boss.HP, snap.Boss.MaxHP, snap.Boss.Phase)
	}
}

func TestHubPortalTransitionLootAndEquipUpgrades(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(true)

	hero := netplay.PeerID(2)
	_ = w.AddPlayer(hero, "AetherHero", 2)
	if w.Zone() != protocol.ZoneHub {
		t.Fatalf("initial zone = %d, want ZoneHub", w.Zone())
	}
	if w.PlayerCount() != 1 {
		t.Fatalf("expected no AI bots in safe hub, got %d players", w.PlayerCount())
	}

	// Walk north into the Spire Portal at (0, -9.5).
	entered := false
	for range 120 {
		w.ApplyInput(hero, protocol.Input{MoveZ: -1})
		w.Step()
		if w.Zone() == protocol.ZoneDungeon {
			entered = true
			break
		}
	}
	if !entered {
		t.Fatal("expected walking into northern hub portal to enter ZoneDungeon")
	}
	if w.PlayerCount() != 3 {
		t.Fatalf("expected AI trinity companions to spawn upon entering dungeon, got %d", w.PlayerCount())
	}

	// Verify initial quest completion update was queued.
	updates := w.DrainProfileUpdates()
	prof, ok := updates[hero]
	if !ok || len(prof.Bag) == 0 {
		t.Fatalf("expected profile update with quest reward shards after entering spire, got ok=%v prof=%+v", ok, prof)
	}

	// Fight through the whole wing (three trash packs, the mini-boss, the final boss) until Victory so the boss drops gear and completes slay-sentinel (rewarding Zenith Blade).
	victory := false
	for range 12000 {
		w.ApplyInput(hero, protocol.Input{CastSlot: 1})
		w.Step()
		if w.Snapshot().EncounterState == protocol.EncounterVictory {
			victory = true
			break
		}
	}
	if !victory {
		snap := w.Snapshot()
		t.Fatalf("expected trinity party to defeat boss: boss HP=%d/%d state=%d", snap.Boss.HP, snap.Boss.MaxHP, snap.EncounterState)
	}
	// Verify Victory settlement payload & per-wing clear record were queued,
	// and that victory persists cleanly while the player inspects loot (no 5s auto-reset).
	winUpdates := w.DrainProfileUpdates()
	winProf, ok := winUpdates[hero]
	if !ok || winProf.LastClear == nil || winProf.WingClears[0][0] != 1 || len(winProf.LastClear.Drops) == 0 {
		t.Fatalf("expected victory LastClear & WingClears[0][0]=1 with drops, got ok=%v prof=%+v", ok, winProf)
	}
	for range 300 {
		w.Step()
	}
	if w.Snapshot().EncounterState != protocol.EncounterVictory {
		t.Fatalf("expected EncounterVictory to remain open for settlement overlay, got state=%d", w.Snapshot().EncounterState)
	}

	// Auto-equip dropped/rewarded gear and verify hero MaxHP increases in combat snapshot. Dungeon gear has an equip level, so the hero first reaches it.
	w.SetLevelForTest(hero, progression.LevelCap())
	w.Step()
	baseMaxHP := w.Snapshot().Players[0].MaxHP
	w.ApplyCommand(hero, protocol.Command{Kind: protocol.CmdAutoEquip})
	w.Step()
	afterMaxHP := w.Snapshot().Players[0].MaxHP
	if afterMaxHP <= baseMaxHP {
		t.Fatalf("expected auto-equip to raise hero MaxHP: before=%d after=%d", baseMaxHP, afterMaxHP)
	}

	// Return to Hub cleanly via command.
	w.ApplyCommand(hero, protocol.Command{Kind: protocol.CmdReturnHub})
	if w.Zone() != protocol.ZoneHub {
		t.Fatalf("zone after CmdReturnHub = %d, want ZoneHub", w.Zone())
	}
}

func TestFrostspireAddsShieldBossAndTabTargetShattersThem(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(true)

	hero := netplay.PeerID(2)
	_ = w.AddPlayer(hero, "FrostSlayer", 2)

	// Enter Wing 1 (Frostspire Sanctum) via command.
	w.ApplyCommand(hero, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 1})
	if w.EncounterIndex() != 1 || w.Zone() != protocol.ZoneDungeon {
		t.Fatalf("expected Wing 1 Dungeon, got idx=%d zone=%d", w.EncounterIndex(), w.Zone())
	}

	// Push Glacial Sovereign into Phase 2 so Frost Crystals spawn and shield the boss.
	sawAddsAndShield := false
	for range 1500 {
		w.ApplyInput(hero, protocol.Input{CastSlot: 1})
		w.Step()
		snap := w.Snapshot()
		// Vanguard adds still alive at the threshold stay in the fight next to the 2 crystals (phase 2 no longer wipes them).
		if len(snap.Adds) >= 2 && snap.Boss.Flags&protocol.BossFlagShielded != 0 {
			sawAddsAndShield = true
			break
		}
	}
	if !sawAddsAndShield {
		snap := w.Snapshot()
		t.Fatalf("expected Phase 2 Frost Crystals to spawn and shield boss: phase=%d adds=%d flags=%d",
			snap.Boss.Phase, len(snap.Adds), snap.Boss.Flags)
	}

	// Tab picks hostiles in front of the camera, so turn the camera toward a Frost Crystal before pressing it (camera forward is (-sin yaw, -cos yaw)).
	crystal := func(snap protocol.Snapshot) (protocol.AddSnapshot, bool) {
		for _, a := range snap.Adds {
			if a.Kind == 0 {
				return a, true
			}
		}
		return protocol.AddSnapshot{}, false
	}
	yawToward := func(snap protocol.Snapshot, a protocol.AddSnapshot) float32 {
		me := snap.Players[0]
		return float32(math.Atan2(float64(me.X-a.X), float64(me.Z-a.Z)))
	}
	// Press Tab to target the first Frost Crystal, then verify shattering the crystals strips the shield (the vanguard slimes do not hold it up).
	snap0 := w.Snapshot()
	c0, _ := crystal(snap0)
	w.ApplyInput(hero, protocol.Input{Yaw: yawToward(snap0, c0), Flags: protocol.InputFlagTabTarget})
	w.Step()
	if w.Snapshot().Players[0].TargetID == sim.BossEntityID {
		t.Fatalf("expected Tab to cycle target to Frost Crystal, still targeting Boss")
	}

	shieldCleared := false
	for range 1000 {
		// Re-tab onto a living crystal when the current target is no crystal.
		snap := w.Snapshot()
		c, ok := crystal(snap)
		if ok && snap.Players[0].TargetID != c.EntityID {
			w.ApplyInput(hero, protocol.Input{Yaw: yawToward(snap, c), Flags: protocol.InputFlagTabTarget})
		} else {
			w.ApplyInput(hero, protocol.Input{CastSlot: 1})
		}
		w.Step()
		snap = w.Snapshot()
		if _, left := crystal(snap); !left && snap.Boss.Flags&protocol.BossFlagShielded == 0 {
			shieldCleared = true
			break
		}
	}
	if !shieldCleared {
		snap := w.Snapshot()
		t.Fatalf("expected party to shatter all Frost Crystals and clear BossFlagShielded: adds=%d flags=%d",
			len(snap.Adds), snap.Boss.Flags)
	}
}

func TestDungeonVanguardAddsAndKillGrantsXP(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(false)
	w.SetFillBots(false)

	hero := netplay.PeerID(1)
	if err := w.AddPlayer(hero, "XPSeeker", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	snap := w.Snapshot()
	if len(snap.Adds) < 2 {
		t.Fatalf("expected >= 2 vanguard adds in Phase 1 dungeon, got %d", len(snap.Adds))
	}
	if snap.Adds[0].Level == 0 {
		t.Fatalf("expected dungeon add to have Level > 0, got %+v", snap.Adds[0])
	}

	// Target the first vanguard add and defeat it -> must award XP to the hero.
	targetAdd := snap.Adds[0].EntityID
	gainedXP := false
	var lastProf protocol.ProfileUpdate
	for range 800 {
		w.ApplyInput(hero, protocol.Input{TargetID: targetAdd, CastSlot: 1})
		w.Step()
		if updates := w.DrainProfileUpdates(); updates != nil {
			if prof, ok := updates[hero]; ok {
				lastProf = prof
				if prof.XP > 0 || prof.Level > 1 {
					gainedXP = true
					break
				}
			}
		}
	}
	if !gainedXP {
		t.Fatalf("expected killing dungeon vanguard add to award XP, got lvl=%d xp=%d", lastProf.Level, lastProf.XP)
	}
}

func TestOverworldStarterMobsNearSpawnAutoTargetAndGrantXP(t *testing.T) {
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(false)

	hero := netplay.PeerID(1)
	if err := w.AddPlayer(hero, "SlimeHunter", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.Step()
	snap := w.Snapshot()
	if len(snap.Players) == 0 || snap.Players[0].TargetID == 0 {
		t.Fatalf("expected player in ZoneHub to auto-target nearest starter mob, got %+v", snap.Players)
	}
	if len(snap.Adds) < 25 {
		t.Fatalf("expected 29 overworld mobs in snapshot, got %d", len(snap.Adds))
	}

	// Move toward the targeted starter slime and defeat it to earn XP.
	gainedXP := false
	var lastProf protocol.ProfileUpdate
	for range 1200 {
		s := w.Snapshot()
		p := s.Players[0]
		var mx, mz float32
		for _, a := range s.Adds {
			if a.EntityID == p.TargetID {
				mx, mz = a.X, a.Z
				break
			}
		}
		dx, dz := mx-p.X, mz-p.Z
		var moveX, moveZ float32
		if dx > 1 {
			moveX = 1
		} else if dx < -1 {
			moveX = -1
		}
		if dz > 1 {
			moveZ = 1
		} else if dz < -1 {
			moveZ = -1
		}
		w.ApplyInput(hero, protocol.Input{MoveX: moveX, MoveZ: moveZ, CastSlot: 1})
		w.Step()
		if updates := w.DrainProfileUpdates(); updates != nil {
			if prof, ok := updates[hero]; ok {
				lastProf = prof
				if prof.XP > 0 || prof.Level > 1 {
					gainedXP = true
					break
				}
			}
		}
	}
	if !gainedXP {
		t.Fatalf("expected defeating overworld starter mob to award XP, got lvl=%d xp=%d", lastProf.Level, lastProf.XP)
	}
}

// faultInjectStore is safe for concurrent use: the World's save queue calls Save from its background writer while the test reads the counters.
type faultInjectStore struct {
	mu        sync.Mutex
	loadErr   error
	saveErr   error
	snap      progression.ProfileSnapshot
	hasSnap   bool
	saveCalls int
}

func (f *faultInjectStore) Load(_ string) (progression.ProfileSnapshot, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadErr != nil {
		return progression.ProfileSnapshot{}, false, f.loadErr
	}
	return f.snap, f.hasSnap, nil
}

func (f *faultInjectStore) Save(snap progression.ProfileSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.snap = snap
	f.hasSnap = true
	return nil
}

func (f *faultInjectStore) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saveCalls
}

func (f *faultInjectStore) saved() (progression.ProfileSnapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, f.hasSnap
}

func (f *faultInjectStore) setSaveErr(err error) {
	f.mu.Lock()
	f.saveErr = err
	f.mu.Unlock()
}

func (f *faultInjectStore) List() ([]progression.ProfileSnapshot, error) { return nil, nil }
func (f *faultInjectStore) Delete(_ string) error                        { return nil }

func TestPersistenceSafetyNeverOverwritesOnLoadOrRestoreFailure(t *testing.T) {
	// 1. Store.Load error rejects AddPlayer and NEVER calls Store.Save
	stLoadErr := &faultInjectStore{loadErr: errors.New("sqlite busy")}
	w, err := sim.NewWorld(90, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStore(stLoadErr)
	if err := w.AddPlayer(netplay.PeerID(10), "老玩家", 0); err == nil {
		t.Fatal("expected AddPlayer to fail when Store.Load fails")
	}
	if stLoadErr.saveCalls != 0 {
		t.Fatalf("Store.Save must NOT be called after Load failure, got %d calls", stLoadErr.saveCalls)
	}
	if w.PlayerCount() != 0 {
		t.Fatalf("failed player must not remain seated, count=%d", w.PlayerCount())
	}

	// 2. Unsupported snapshot version (Restore failure) rejects AddPlayer and NEVER overwrites DB
	stBadVer := &faultInjectStore{
		hasSnap: true,
		snap:    progression.ProfileSnapshot{Version: progression.SnapshotVersion + 5, Name: "老玩家", Level: 50, Gold: 99999},
	}
	w2, _ := sim.NewWorld(91, sim.DefaultTickRate)
	w2.SetStore(stBadVer)
	if err := w2.AddPlayer(netplay.PeerID(11), "老玩家", 0); err == nil {
		t.Fatal("expected AddPlayer to fail on unsupported snapshot version")
	}
	if stBadVer.saveCalls != 0 {
		t.Fatalf("Store.Save must NOT overwrite unsupported snapshot, got %d calls", stBadVer.saveCalls)
	}
	if stBadVer.snap.Level != 50 || stBadVer.snap.Gold != 99999 {
		t.Fatalf("existing snapshot was mutated: %+v", stBadVer.snap)
	}

	// 3. Store.Save error is recorded and surfaced instead of silently ignored
	stSaveErr := &faultInjectStore{saveErr: errors.New("disk full")}
	w3, _ := sim.NewWorld(92, sim.DefaultTickRate)
	w3.SetStore(stSaveErr)
	if err := w3.AddPlayer(netplay.PeerID(12), "新玩家", 0); err != nil {
		t.Fatalf("AddPlayer on new profile with save error should still load in memory: %v", err)
	}
	// Saves are write-behind now: flush to force the write that fails.
	if err := w3.FlushSaves(); err == nil {
		t.Fatal("FlushSaves must report the failed write")
	}
	if w3.SaveErrorCount() == 0 || w3.LastSaveError() == nil {
		t.Fatalf("expected save error recorded, count=%d err=%v", w3.SaveErrorCount(), w3.LastSaveError())
	}
}

func TestRoomLeaderPermissionsAoENoSelfDamageSafeZoneAndTabPersistence(t *testing.T) {
	// 1. Room leader permissions & leadership transfer
	w, err := sim.NewWorld(95, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	leader := netplay.PeerID(1)
	member := netplay.PeerID(2)
	if err := w.AddPlayer(leader, "队长", 2); err != nil {
		t.Fatalf("AddPlayer leader: %v", err)
	}
	if err := w.AddPlayer(member, "队员", 2); err != nil {
		t.Fatalf("AddPlayer member: %v", err)
	}
	if w.LeaderPeer() != leader {
		t.Fatalf("LeaderPeer = %d, want %d", w.LeaderPeer(), leader)
	}

	// Non-leader cannot enter dungeon or switch difficulty.
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: 2})
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 1})
	if w.Zone() != protocol.ZoneHub || w.Snapshot().Difficulty != 0 {
		t.Fatalf("non-leader must not change room zone/difficulty: zone=%d diff=%d", w.Zone(), w.Snapshot().Difficulty)
	}

	// Leader enters dungeon and damages boss; non-leader pressing R must NOT reset boss HP!
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatalf("leader should enter dungeon, zone=%d", w.Zone())
	}
	// The boss is sealed behind the wing's trash packs; this test is about restarting a boss fight.
	w.SkipWingToFinalBossForTest()
	bossMax := w.Snapshot().Boss.HP
	for range 30 {
		w.ApplyInput(leader, protocol.Input{CastSlot: 1})
		w.Step()
	}
	damagedHP := w.Snapshot().Boss.HP
	if damagedHP >= bossMax {
		t.Fatalf("expected boss damaged before restart test: hp=%d/%d", damagedHP, bossMax)
	}
	w.ApplyInput(member, protocol.Input{Flags: protocol.InputFlagRestart})
	w.Step()
	if w.Snapshot().Boss.HP > damagedHP {
		t.Fatalf("non-leader InputFlagRestart must NOT reset encounter: hp=%d > %d", w.Snapshot().Boss.HP, damagedHP)
	}
	// Non-leader cannot return room to hub either.
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdReturnHub})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("non-leader must not pull room back to Hub")
	}
	// When leader disconnects, member becomes leader and can return to hub.
	w.RemovePlayer(leader)
	if w.LeaderPeer() != member {
		t.Fatalf("expected leadership transfer to %d, got %d", member, w.LeaderPeer())
	}
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdReturnHub})
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("promoted leader should be able to return to hub")
	}

	// 2. AoE must NEVER deal self-damage to caster, and safe-zone casts must NOT damage wild mobs.
	w2, _ := sim.NewWorld(96, sim.DefaultTickRate)
	w2.SetStartInHub(true)
	hero := netplay.PeerID(10)
	_ = w2.AddPlayer(hero, "奥术师", 2)
	hpBefore := w2.Snapshot().Players[0].HP
	w2.ApplyInput(hero, protocol.Input{CastSlot: 5}) // Storm Nova AoE with no target in range
	for range 10 {
		w2.Step()
	}
	if hpAfter := w2.Snapshot().Players[0].HP; hpAfter < hpBefore {
		t.Fatalf("AoE skill dealt self-damage to caster: %d -> %d", hpBefore, hpAfter)
	}
	// In TownSafeZone (0,0), normal/AoE casts cannot damage wild mobs.
	snap2 := w2.Snapshot()
	for _, add := range snap2.Adds {
		if add.HP < add.MaxHP {
			t.Fatalf("safe-zone AoE must not damage wild mob %s (%d/%d)", add.Name, add.HP, add.MaxHP)
		}
	}

	// 3. Tab target persists when subsequent frames send TargetID == 0.
	w3, _ := sim.NewWorld(97, sim.DefaultTickRate)
	w3.SetStartInHub(false)
	w3.SetFillBots(false)
	p := netplay.PeerID(20)
	_ = w3.AddPlayer(p, "霜刃", 2)
	w3.ApplyCommand(p, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 1})
	// Drive boss until adds spawn (or verify Tab keeps selected target when TargetID=0).
	w3.ApplyInput(p, protocol.Input{Flags: protocol.InputFlagTabTarget})
	w3.Step()
	tabTarget := w3.Snapshot().Players[0].TargetID
	for range 5 {
		w3.ApplyInput(p, protocol.Input{TargetID: 0})
		w3.Step()
	}
	if got := w3.Snapshot().Players[0].TargetID; got != tabTarget {
		t.Fatalf("TargetID=0 frame must preserve server Tab target: got %d want %d", got, tabTarget)
	}
}
