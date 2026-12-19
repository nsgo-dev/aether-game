package sim_test

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestOpsSystemGMAnnounceReportBanMuteAntiCheatAndMallSim(t *testing.T) {
	w, err := sim.NewWorld(77, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	hub := sim.NewLiveOpsHub()
	hub.SetGMNames("星澜")
	w.SetLiveOpsHub(hub)

	peer := netplay.PeerID(101)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. GM currency & level grants + Mall Pack buy + Gift Code redemption
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMGold500})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMCrystals500})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMLevelUp})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActRedeemGiftBase + 0})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActMallBuyPackBase + 0})
	up := w.DrainProfileUpdates()[peer]
	if up.Ops == nil {
		t.Fatal("expected ProfileUpdate.Ops populated")
	}
	if up.Level < 2 {
		t.Fatalf("expected GM level up >= 2, got %d", up.Level)
	}
	if up.Ops.GiftRedeemedMask&1 == 0 {
		t.Fatalf("expected gift code 0 redeemed, mask=0x%x", up.Ops.GiftRedeemedMask)
	}
	if up.Ops.MallBoughtMask&1 == 0 {
		t.Fatalf("expected mall pack 0 purchased, mask=0x%x", up.Ops.MallBoughtMask)
	}

	// 2. Live Server Announcement broadcast via GM command
	prevAnn := len(up.Ops.Announcements)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMAnnounceBase + 2})
	up = w.DrainProfileUpdates()[peer]
	if len(up.Ops.Announcements) < prevAnn || up.Ops.Announcements[0].Title != sim.PresetGMAnnouncements[2].Title {
		t.Fatalf("expected latest announcement %q, got %+v", sim.PresetGMAnnouncements[2].Title, up.Ops.Announcements)
	}

	// 3. Player Report -> GM Review & Ban -> Ban enforced on Hub
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActReportBase + 1*4 + 0}) // target 1 ("霜语·暗星"), reason 0
	up = w.DrainProfileUpdates()[peer]
	if len(up.Ops.Reports) == 0 || up.Ops.Reports[0].Target != sim.PresetOpsTargets[1] {
		t.Fatalf("expected new report against %q, got %+v", sim.PresetOpsTargets[1], up.Ops.Reports)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMReportBan0 + 0})
	if _, banned := hub.IsBanned(sim.PresetOpsTargets[1]); !banned {
		t.Fatalf("expected %q banned after GM report uphold", sim.PresetOpsTargets[1])
	}

	// 4. Chat Commands: /redeem, /report, /gm announce, /gm mute -> Mute blocks normal HandleChat
	resp, ok := w.HandleChat(peer, protocol.ChatMessage{Text: "/redeem WELCOME666"})
	if !ok || !resp.System || !strings.Contains(resp.Text, "WELCOME666") {
		t.Fatalf("expected /redeem WELCOME666 success, got %+v ok=%v", resp, ok)
	}
	resp, ok = w.HandleChat(peer, protocol.ChatMessage{Text: "/gm announce 临时停机维护通知"})
	if !ok || !resp.System {
		t.Fatalf("expected /gm announce broadcast, got %+v ok=%v", resp, ok)
	}
	hub.MutePlayer("星澜", "测试禁言", 30)
	resp, ok = w.HandleChat(peer, protocol.ChatMessage{Text: "hello world"})
	if !ok || !resp.System || !strings.Contains(resp.Text, "禁言") {
		t.Fatalf("expected muted player chat blocked with system notice, got %+v ok=%v", resp, ok)
	}
	hub.UnmutePlayer("星澜")

	// 5. Anti-Cheat: NaN/out-of-range Input injection + Identical Command Flood + Reset
	w.ApplyInput(peer, protocol.Input{MoveX: float32(math.NaN()), MoveZ: 9.5})
	up = w.DrainProfileUpdates()[peer]
	if up.Ops == nil || up.Ops.AntiCheatFlags&protocol.AntiCheatFlagInvalid == 0 || up.Ops.AntiCheatScore < 20 {
		t.Fatalf("expected AntiCheatFlagInvalid & score>=20 on NaN input, got %+v", up.Ops)
	}
	for range 65 {
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMFullHeal})
	}
	up = w.DrainProfileUpdates()[peer]
	if up.Ops == nil || up.Ops.AntiCheatFlags&protocol.AntiCheatFlagFlood == 0 {
		t.Fatalf("expected AntiCheatFlagFlood on rapid identical command flood, got %+v", up.Ops)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMClearAntiCheat})
	up = w.DrainProfileUpdates()[peer]
	if up.Ops == nil || up.Ops.AntiCheatScore != 0 || up.Ops.AntiCheatFlags != 0 {
		t.Fatalf("expected anti-cheat cleared to 0, got %+v", up.Ops)
	}
}

func TestNonGMBlockedFromOpsAndChatCommands(t *testing.T) {
	w, err := sim.NewWorld(78, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	hub := sim.NewLiveOpsHub()
	w.SetLiveOpsHub(hub)

	peer := netplay.PeerID(102)
	if err := w.AddPlayer(peer, "普通玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	initUp := w.DrainProfileUpdates()[peer]
	if initUp.Ops == nil || initUp.Ops.IsGM {
		t.Fatalf("expected non-GM IsGM=false, got %+v", initUp.Ops)
	}
	startGold := initUp.Gold

	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMGold500})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMBanToggleBase + 1})
	up := w.DrainProfileUpdates()[peer]
	if up.Gold != startGold {
		t.Fatalf("non-GM must not grant gold via CmdOpsAction: got %d want %d", up.Gold, startGold)
	}
	if _, banned := hub.IsBanned(sim.PresetOpsTargets[1]); banned {
		t.Fatalf("non-GM must not ban players via CmdOpsAction")
	}

	resp, ok := w.HandleChat(peer, protocol.ChatMessage{Text: "/gm gold 9999"})
	if !ok || !resp.System || !strings.Contains(resp.Text, "权限不足") {
		t.Fatalf("expected /gm gold rejected for non-GM, got %+v ok=%v", resp, ok)
	}
	resp, ok = w.HandleChat(peer, protocol.ChatMessage{Text: "/gm ban 路人甲"})
	if !ok || !resp.System || !strings.Contains(resp.Text, "权限不足") {
		t.Fatalf("expected /gm ban rejected for non-GM, got %+v ok=%v", resp, ok)
	}
	if _, banned := hub.IsBanned("路人甲"); banned {
		t.Fatal("non-GM must not ban players via /gm chat")
	}
}

// The admin API reads online players from the presence registry the rooms keep, and holds a character offline through the ban check every join already runs.
func TestLiveOpsHubOnlinePlayersHoldsAndReports(t *testing.T) {
	hub := sim.NewLiveOpsHub()
	social := hub.Social()
	social.SetOnline(nil, 0, sim.Presence{Name: "Zed", Level: 9, Zone: "风起平原", RoomTag: "hub-1"}, progression.LeaderboardScores{})
	social.SetOnline(nil, 0, sim.Presence{Name: "Ann", Level: 3, Zone: "圣所城镇", RoomTag: "hub-2"}, progression.LeaderboardScores{})
	players := hub.OnlinePlayers()
	if len(players) != 2 || players[0].Name != "Ann" || players[1].RoomTag != "hub-1" || players[1].Level != 9 {
		t.Fatalf("OnlinePlayers = %+v", players)
	}
	if p, ok := hub.OnlinePlayer("zed"); !ok || p.Zone != "风起平原" {
		t.Fatalf("OnlinePlayer(zed) = %+v %v", p, ok)
	}
	social.SetOffline(nil, "Zed")
	if _, ok := hub.OnlinePlayer("Zed"); ok {
		t.Fatal("an offline character must leave the online list")
	}

	release := hub.HoldCharacter("Ann", "维护中")
	inner := hub.HoldCharacter("ann", "second")
	if reason, held := hub.IsBanned("ANN"); !held || reason != "维护中" {
		t.Fatalf("a held character must be refused like a ban: %q %v", reason, held)
	}
	release()
	release()
	if _, held := hub.IsBanned("Ann"); !held {
		t.Fatal("nested holds must keep the character held until the last release")
	}
	inner()
	if _, held := hub.IsBanned("Ann"); held {
		t.Fatal("releasing every hold must lift it")
	}
	if len(hub.Sanctions()) != 1 {
		t.Fatalf("holds must not be recorded as sanctions: %+v", hub.Sanctions())
	}

	if len(hub.Reports()) == 0 {
		t.Fatal("NewLiveOpsHub seeds a sample report for the offline demo")
	}
	hub.ResetReports()
	if len(hub.Reports()) != 0 {
		t.Fatal("ResetReports must empty the moderation queue")
	}
	if _, err := hub.SubmitReport("Ann", "Zed", protocol.ReportCategoryChat, "spam"); err != nil {
		t.Fatal(err)
	}
	if r := hub.Reports(); len(r) != 1 || r[0].Target != "Zed" {
		t.Fatalf("Reports = %+v", r)
	}
	hub.MutePlayer("Zed", "spam", 30)
	sn := hub.Sanctions()
	found := false
	for _, s := range sn {
		if s.Target == "Zed" {
			found = s.Kind == 1 && !s.ExpiresAt.IsZero()
		}
	}
	if len(sn) != 2 || !found {
		t.Fatalf("Sanctions = %+v", sn)
	}
}
