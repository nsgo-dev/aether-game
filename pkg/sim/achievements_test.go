package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestAchievementTitlesExplorationAndCareerStatsSim(t *testing.T) {
	w, err := sim.NewWorld(601, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	up := w.DrainProfileUpdates()[peer]
	if up.Achievements == nil {
		t.Fatal("expected initial ProfileUpdate.Achievements view")
	}
	if up.Achievements.CompletedMask&(1<<6) == 0 {
		t.Fatalf("expected starter Ach #6 completed, mask=0x%x", up.Achievements.CompletedMask)
	}

	// 1. Claim Ach #6 & equip Title #1 (风起旅者) -> verify Gold reward, BonusHP +15, and PlayerSnapshot.TitleID == 1!
	goldBefore := up.Gold
	hpBefore := up.BonusHP
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdAchievementAction, Arg: protocol.AchActClaimBase + 6})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdAchievementAction, Arg: protocol.AchActEquipTitleBase + 1})
	up = w.DrainProfileUpdates()[peer]
	if up.Gold <= goldBefore || up.Achievements.ClaimedMask&(1<<6) == 0 {
		t.Fatalf("expected Ach #6 claimed with Gold gain: gold %d->%d claimed=0x%x", goldBefore, up.Gold, up.Achievements.ClaimedMask)
	}
	if up.Achievements.ActiveTitle != 1 || up.BonusHP != hpBefore+15 {
		t.Fatalf("expected Title #1 active with +15 BonusHP: title=%d hp %d->%d", up.Achievements.ActiveTitle, hpBefore, up.BonusHP)
	}
	w.Step()
	snap := w.Snapshot()
	if len(snap.Players) == 0 || snap.Players[0].TitleID != 1 {
		t.Fatalf("expected PlayerSnapshot.TitleID == 1, got %+v", snap.Players)
	}

	// 2. 10-pull Wish via CmdEconomyAction tracks TotalWishes == 10 and unlocks Ach #5 (祈愿者) + Title #7!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSpendCrystals1600})
	up = w.DrainProfileUpdates()[peer]
	if up.Achievements.Stats.TotalWishes != 10 {
		t.Fatalf("expected TotalWishes == 10, got %d", up.Achievements.Stats.TotalWishes)
	}
	if up.Achievements.CompletedMask&(1<<5) == 0 || up.Achievements.UnlockedTitleMask&(1<<6) == 0 {
		t.Fatalf("expected Ach #5 & Title #7 unlocked after 10 wishes, got %+v", up.Achievements)
	}

	// 3. Gather Windrise nodes, walk to chest-town-east (20, -4) and wp-ruins (38, 22)
	//    to push Windrise exploration >= 50% via real gameplay, then claim 50% milestone!
	//    Gathering is range-checked, so stand at each node and return to the start afterwards.
	startX, startZ := w.Snapshot().Players[0].X, w.Snapshot().Players[0].Z
	for i, gn := range world.GatherNodes {
		if world.BiomeAt(gn.X, gn.Z).ID == world.BiomeWindrise {
			w.TeleportPlayerForTest(peer, gn.X, gn.Z)
			w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActGatherBase + uint8(i)})
		}
	}
	w.TeleportPlayerForTest(peer, startX, startZ)
	walkTo := func(tx, tz float32) {
		for range 260 {
			snap := w.Snapshot()
			if len(snap.Players) == 0 {
				break
			}
			dx := tx - snap.Players[0].X
			dz := tz - snap.Players[0].Z
			if dx*dx+dz*dz <= 9.0 {
				break
			}
			mx, mz := float32(0), float32(0)
			if dx > 1 {
				mx = 1
			} else if dx < -1 {
				mx = -1
			}
			if dz > 1 {
				mz = 1
			} else if dz < -1 {
				mz = -1
			}
			w.ApplyInput(peer, protocol.Input{MoveX: mx, MoveZ: mz})
			w.Step()
		}
		w.ApplyInput(peer, protocol.Input{})
	}
	walkTo(world.Chests[0].X, world.Chests[0].Z)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpenChest, Arg: 0})
	walkTo(world.Waypoints[2].X, world.Waypoints[2].Z) // wp-ruins auto-unlocks by proximity
	w.Step()
	up = w.DrainProfileUpdates()[peer]
	if up.Achievements.BiomePct[0] < 50 {
		t.Fatalf("expected Windrise exploration >= 50%%, got %d%%", up.Achievements.BiomePct[0])
	}
	goldPreExp := up.Gold
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdAchievementAction, Arg: protocol.AchActClaimExploreBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Achievements.ExploreClaimedMask&1 == 0 || up.Gold < goldPreExp+120 {
		t.Fatalf("expected Windrise 50%% milestone claimed (+120G), mask=0x%x gold %d->%d", up.Achievements.ExploreClaimedMask, goldPreExp, up.Gold)
	}

	// 4. Claim remaining achievements & verify PlayTimeSec and DistanceMeters accumulated authoritatively!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdAchievementAction, Arg: protocol.AchActClaimAll})
	up = w.DrainProfileUpdates()[peer]
	if up.Achievements.Stats.DistanceMeters < 20 || up.Achievements.Stats.PlayTimeSec == 0 {
		t.Fatalf("expected DistanceMeters >= 20 and PlayTimeSec > 0 after walking to Ruins, got %+v", up.Achievements.Stats)
	}
}
