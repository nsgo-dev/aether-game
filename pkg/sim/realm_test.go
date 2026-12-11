package sim_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestRealmSystemPvPFactionsHomesteadLeaderboardCodexSim(t *testing.T) {
	w, err := sim.NewWorld(88, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	hub := sim.NewLiveOpsHub()
	hub.SetGMNames("星澜")
	w.SetLiveOpsHub(hub)

	peer := netplay.PeerID(202)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	// Grant test gold via GM so we can test commissions & Homestead builds.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMGold500})
	_ = w.DrainProfileUpdates()

	// 1. PvP: Arena + Battleground + Duel + Honor Quartermaster purchase
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaMatchBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActBattleground})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActDuelBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActHonorBuyBase + 0})
	up := w.DrainProfileUpdates()[peer]
	if up.Realm == nil {
		t.Fatal("expected ProfileUpdate.Realm populated")
	}
	if up.Realm.BGWins != 1 || up.Realm.DuelWins != 1 || up.Realm.HonorBoughtMask&1 == 0 {
		t.Fatalf("unexpected PvP state: %+v", up.Realm)
	}

	// 2. Factions: Commission + Claim Friendly tier 0
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActFactionDonateBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActFactionClaimBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if up.Realm.FactionRep[0] < 300 || up.Realm.FactionClaimedMask&1 == 0 {
		t.Fatalf("expected Faction 0 rep>=300 & tier 0 claimed, got %+v", up.Realm)
	}

	// 3. Homestead: Build facility + Harvest + Activate Rested Buff -> verify live Snapshot Buff!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActHomeBuildBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActHomeHarvest})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActHomeRestBuff})
	w.Step()
	up = w.DrainProfileUpdates()[peer]
	if up.Realm.HomeFurniture[0] != 1 || up.Realm.HomeHarvestCount < 1 {
		t.Fatalf("expected Homestead facility 0 built & harvested, got %+v", up.Realm)
	}
	snap := w.Snapshot()
	hasRested := false
	for _, pl := range snap.Players {
		if pl.PeerID == peer {
			for _, bf := range pl.Buffs {
				if bf.Kind == protocol.BuffHomesteadRested {
					hasRested = true
				}
			}
		}
	}
	if !hasRested {
		t.Fatal("expected BuffHomesteadRested active in Snapshot after RealmActHomeRestBuff")
	}

	// 4. Leaderboard Weekly Claim + Bestiary Codex Study
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActLeaderboardClaim})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActCodexStudyBase + 0})
	up = w.DrainProfileUpdates()[peer]
	if !up.Realm.WeeklyRankClaimed || up.Realm.CodexClaimedMask&1 == 0 {
		t.Fatalf("expected WeeklyRankClaimed & Codex 0 studied, got %+v", up.Realm)
	}

	// 5. Chat slash commands: /duel, /pvp, /rep, /home
	for _, cmd := range []string{"/duel", "/pvp", "/rep", "/home"} {
		msg, ok := w.HandleChat(peer, protocol.ChatMessage{Text: cmd})
		if !ok || !msg.System || strings.TrimSpace(msg.Text) == "" {
			t.Fatalf("chat command %q failed: ok=%v msg=%+v", cmd, ok, msg)
		}
	}
}
