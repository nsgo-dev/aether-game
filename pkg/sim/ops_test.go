package sim_test

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestOpsSystemGMAnnounceReportBanMuteAntiCheatAndMallSim(t *testing.T) {
	w, err := sim.NewWorld(77, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	hub := sim.NewLiveOpsHub()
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
