package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestEventSystemFestivalWorldEventsAndSeasonSim(t *testing.T) {
	w, err := sim.NewWorld(701, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Live World Event is active immediately in Hub Snapshot.
	w.Step()
	snap := w.Snapshot()
	if snap.WorldEvent == nil || !snap.WorldEvent.Active || snap.WorldEvent.Goal != 3 {
		t.Fatalf("expected active World Event #0 in Hub Snapshot, got %+v", snap.WorldEvent)
	}

	// 2. Festival check-in + Festival Blessing -> verify BuffFestivalBlessing replicates in Player Buffs!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestCheckIn})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestBless})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestQuestClaimBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestShopBase + 0})
	up := w.DrainProfileUpdates()[peer]
	if up.Events == nil || up.Events.CheckInDays != 1 || up.Events.FestQuestClaimedMask&1 == 0 {
		t.Fatalf("expected Festival check-in & quest #0 claimed, got %+v", up.Events)
	}
	w.Step()
	snap = w.Snapshot()
	hasFestBuff := false
	for _, b := range snap.Players[0].Buffs {
		if b.Kind == protocol.BuffFestivalBlessing {
			hasFestBuff = true
		}
	}
	if !hasFestBuff {
		t.Fatalf("expected BuffFestivalBlessing in player Buffs, got %+v", snap.Players[0].Buffs)
	}

	// 3. Teleport to active World Event #0 & contribute 3 times (spacing >1s CD) -> completes World Event!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActWETeleport})
	for stepIdx := range 3 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActWEContribute})
		if stepIdx < 2 {
			for range 32 { // advance > 1.0s interaction cooldown at DefaultTickRate (30Hz)
				w.Step()
			}
		}
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Events == nil || !up.Events.WorldEventRewardReady || up.Events.WorldEventsCompleted != 1 {
		t.Fatalf("expected World Event #0 completed and reward ready, got %+v", up.Events)
	}
	goldPre := up.Gold
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActWEClaimReward})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActSeasonChallengeClaim0 + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActSeasonPassClaimAll})
	up = w.DrainProfileUpdates()[peer]
	if up.Gold <= goldPre+200 || up.Events.SeasonLevel < 3 || up.Events.SeasonPassClaimedMask&0x07 != 0x07 {
		t.Fatalf("expected World Event chest, Season Challenge #0 & Pass Lv.1-3 claimed, gold %d->%d events=%+v", goldPre, up.Gold, up.Events)
	}
}
