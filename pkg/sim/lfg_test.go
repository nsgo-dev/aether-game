package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestRandomDungeonMatchmakingEndToEndAndVictoryBonus(t *testing.T) {
	w, err := sim.NewWorld(101, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Join Random Dungeon Heroic queue as Tank (Call to Arms eligible).
	joinArg := protocol.PackQueueJoin(protocol.QueueWingRandom, 1, protocol.QueueRoleTank)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: joinArg})
	updates := w.DrainProfileUpdates()
	pu, ok := updates[peer]
	if !ok || pu.Queue == nil || pu.Queue.State != protocol.QueueStateSearching || !pu.Queue.Random {
		t.Fatalf("expected Searching Random queue update, got %+v", pu.Queue)
	}
	if pu.Queue.TanksFound != 1 || pu.Queue.BonusGold == 0 || pu.Queue.BonusShards == 0 {
		t.Fatalf("expected Tank filled and Random+CTA bonus computed, got %+v", pu.Queue)
	}

	// 2. Cancel queue returns to idle.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActCancel})
	updates = w.DrainProfileUpdates()
	if updates[peer].Queue != nil {
		t.Fatalf("expected nil Queue after cancel, got %+v", updates[peer].Queue)
	}

	// 3. Re-queue and step until server promotes to Ready Check.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: joinArg})
	_ = w.DrainProfileUpdates()

	var readyView *protocol.DungeonQueueView
	for range 4 * sim.DefaultTickRate {
		w.Step()
		if up, ok := w.DrainProfileUpdates()[peer]; ok && up.Queue != nil && up.Queue.State == protocol.QueueStateReady {
			readyView = up.Queue
			break
		}
	}
	if readyView == nil {
		t.Fatal("expected server matchmaking to reach QueueStateReady within 4s")
	}
	if !readyView.Random || readyView.Wing > 2 || readyView.Difficulty != 1 || len(readyView.Matched) != 4 || readyView.ReadyLeftSec == 0 {
		t.Fatalf("unexpected Ready Check payload: %+v", readyView)
	}
	if readyView.TanksFound != 1 || readyView.HealersFound != 1 || readyView.DPSFound != 3 {
		t.Fatalf("expected full 1T/1H/3D matched slots, got T=%d H=%d D=%d", readyView.TanksFound, readyView.HealersFound, readyView.DPSFound)
	}

	// 4. Decline Ready Check cancels cleanly.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActDecline})
	if up := w.DrainProfileUpdates()[peer]; up.Queue != nil {
		t.Fatalf("expected Queue cleared after decline, got %+v", up.Queue)
	}

	// 5. Re-queue -> Ready Check -> Accept enters rolled dungeon with 5-person Trinity party & AI bots!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, 0, protocol.QueueRoleTank)})
	_ = w.DrainProfileUpdates()
	var secondReady *protocol.DungeonQueueView
	for range 4 * sim.DefaultTickRate {
		w.Step()
		if up, ok := w.DrainProfileUpdates()[peer]; ok && up.Queue != nil && up.Queue.State == protocol.QueueStateReady {
			secondReady = up.Queue
			break
		}
	}
	if secondReady == nil {
		t.Fatal("expected second queue to reach Ready Check")
	}
	if secondReady.Wing == readyView.Wing {
		t.Fatalf("expected anti-repeat random wing, got same wing %d twice", secondReady.Wing)
	}

	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActAccept})
	if w.Zone() != protocol.ZoneDungeon || w.EncounterIndex() != secondReady.Wing {
		t.Fatalf("expected to enter rolled dungeon wing %d, got zone=%d wing=%d", secondReady.Wing, w.Zone(), w.EncounterIndex())
	}
	acceptUp := w.DrainProfileUpdates()[peer]
	if acceptUp.Party == nil || !acceptUp.Party.HasTrinity || len(acceptUp.Party.Members) != 4 {
		t.Fatalf("expected 5-player Trinity party formed on Accept, got %+v", acceptUp.Party)
	}
	if snap := w.Snapshot(); len(snap.Players) != 5 {
		t.Fatalf("expected 5 players (1 human + 4 matched AI companions) in dungeon, got %d", len(snap.Players))
	}

	// 6. Fight to Victory and verify Random Dungeon Bonus is awarded & reported in LastClear.
	var clearUp protocol.ProfileUpdate
	won := false
	for range 2400 {
		w.ApplyInput(peer, protocol.Input{TargetID: sim.BossEntityID, CastSlot: 1})
		w.Step()
		if up, ok := w.DrainProfileUpdates()[peer]; ok && up.LastClear != nil {
			clearUp = up
		}
		if w.Snapshot().EncounterState == protocol.EncounterVictory {
			if up, ok := w.DrainProfileUpdates()[peer]; ok && up.LastClear != nil {
				clearUp = up
			}
			won = true
			break
		}
	}
	if !won {
		t.Fatal("expected matched 5-player party to defeat Normal random dungeon boss")
	}
	if clearUp.LastClear == nil || !clearUp.LastClear.RandomBonus || clearUp.LastClear.RandomGold == 0 || clearUp.LastClear.RandomXP == 0 || clearUp.LastClear.RandomShards == 0 {
		t.Fatalf("expected Random Dungeon Bonus on Victory LastClear, got %+v", clearUp.LastClear)
	}
	if clearUp.RandomClears != 1 || !clearUp.DailyRandomClaimed {
		t.Fatalf("expected RandomClears=1 DailyRandomClaimed=true, got (%d,%v)", clearUp.RandomClears, clearUp.DailyRandomClaimed)
	}
}

func TestDungeonQueueReadyCheckTimeoutAndMultiHumanPairing(t *testing.T) {
	w, err := sim.NewWorld(102, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	p1 := netplay.PeerID(1)
	p2 := netplay.PeerID(2)
	if err := w.AddPlayer(p1, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer p1: %v", err)
	}
	if err := w.AddPlayer(p2, "清风", 1); err != nil {
		t.Fatalf("AddPlayer p2: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// Both humans queue for Random Normal; they should pair on the same rolled wing!
	w.ApplyCommand(p1, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, 0, protocol.QueueRoleTank)})
	w.ApplyCommand(p2, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, 0, protocol.QueueRoleHealer)})
	_ = w.DrainProfileUpdates()

	var r1, r2 *protocol.DungeonQueueView
	for range 4 * sim.DefaultTickRate {
		w.Step()
		ups := w.DrainProfileUpdates()
		if u, ok := ups[p1]; ok && u.Queue != nil && u.Queue.State == protocol.QueueStateReady {
			r1 = u.Queue
		}
		if u, ok := ups[p2]; ok && u.Queue != nil && u.Queue.State == protocol.QueueStateReady {
			r2 = u.Queue
		}
		if r1 != nil && r2 != nil {
			break
		}
	}
	if r1 == nil || r2 == nil {
		t.Fatalf("expected both co-queued humans to reach Ready Check, got r1=%v r2=%v", r1, r2)
	}
	if r1.Wing != r2.Wing {
		t.Fatalf("expected paired humans to receive same rolled wing, got %d vs %d", r1.Wing, r2.Wing)
	}

	// Let Ready Check expire (25s + buffer) and verify server auto-cancels cleanly.
	timedOut := false
	for range 26 * sim.DefaultTickRate {
		w.Step()
		if u, ok := w.DrainProfileUpdates()[p1]; ok && u.Queue == nil {
			timedOut = true
			break
		}
	}
	if !timedOut {
		t.Fatal("expected Ready Check to expire after 25s and clear queue state")
	}
}
