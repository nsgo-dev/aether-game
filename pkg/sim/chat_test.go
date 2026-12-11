package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

const chatAmber, chatBennett netplay.PeerID = 1, 2

func newChatTestWorld(t *testing.T) (*World, *LiveOpsHub) {
	t.Helper()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 961, progression.NewMemoryStore(), hub)
	w.SetFillBots(false)
	if err := w.AddPlayer(chatAmber, "Amber", 2); err != nil {
		t.Fatalf("AddPlayer Amber: %v", err)
	}
	if err := w.AddPlayer(chatBennett, "Bennett", 1); err != nil {
		t.Fatalf("AddPlayer Bennett: %v", err)
	}
	_ = w.DrainDirectChats()
	return w, hub
}

// isPrivateTo reports whether msg is a system line the server delivers only to name.
func isPrivateTo(msg protocol.ChatMessage, name string) bool {
	return msg.System && msg.Channel == protocol.ChatChannelWhisper && msg.Target == name
}

// A returned chat line without a channel is broadcast to the whole room by the server, so replies that only concern the asker (report, mail, help, mute notice, usage errors, GM grants, realm stats) must come back as whispers to the asker or not at all.
func TestAskerOnlyChatRepliesArePrivate(t *testing.T) {
	w, hub := newChatTestWorld(t)
	w.players[chatAmber].profile.Gold = 500
	hub.AddGMName("Amber")
	for _, line := range []string{
		"/report Bennett 外挂",
		"/mail Bennett 5",
		"/mail Bennett",
		"/help",
		"/duel",
		"/pvp",
		"/rep",
		"/trade nobody",
		"/leader",
		"/leader nobody",
		"/redeem NOT-A-CODE",
		"/gm",
		"/gm gold 10",
		"/gm heal",
		"/gm mute Nobody",
		"/gm nonsense",
		"/w Bennett",
	} {
		stepSecond(w)
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if ok && !isPrivateTo(out, "Amber") {
			t.Fatalf("%q reply would be broadcast to the room: %+v", line, out)
		}
	}
	for _, dc := range w.DrainDirectChats() {
		if dc.Peer != chatAmber && strings.Contains(dc.Msg.Text, "外挂") {
			t.Fatalf("the report reason reached %d: %+v", dc.Peer, dc.Msg)
		}
	}

	// The /gm announce broadcast stays public.
	stepSecond(w)
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/gm announce 维护通知"})
	if !ok || out.Channel != protocol.ChatChannelSay || out.Target != "" {
		t.Fatalf("/gm announce must stay a room broadcast, got %+v ok=%v", out, ok)
	}
}

func TestMutedNoticeAndBroadcastCommandsStayPrivate(t *testing.T) {
	w, hub := newChatTestWorld(t)
	hub.MutePlayer("Amber", "刷屏", 30)
	for _, line := range []string{"hello", "/ready", "/roll", "/leader Bennett", "/duel Bennett", "/p hi", "/world hi"} {
		stepSecond(w)
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if !ok || !isPrivateTo(out, "Amber") || !strings.Contains(out.Text, "禁言") {
			t.Fatalf("muted %q must get a private mute notice, got %+v ok=%v", line, out, ok)
		}
		if line == "hello" && !strings.Contains(out.Text, "刷屏") {
			t.Fatalf("the mute notice should tell the muted player the reason, got %q", out.Text)
		}
	}
	if w.LeaderPeer() != chatAmber {
		t.Fatalf("a muted /leader must not hand over leadership, leader=%d", w.LeaderPeer())
	}
	// Purely private commands still work while muted.
	stepSecond(w)
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/help"})
	if !ok || !isPrivateTo(out, "Amber") || !strings.Contains(out.Text, "/roll") {
		t.Fatalf("muted /help = %+v ok=%v, want the private command list", out, ok)
	}
}

func TestRollAndReadyGoToThePartyWhenGrouped(t *testing.T) {
	w, _ := newChatTestWorld(t)
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/roll"})
	if !ok || out.Channel != protocol.ChatChannelSay || !strings.Contains(out.Text, "rolls") {
		t.Fatalf("solo /roll = %+v ok=%v, want a room line", out, ok)
	}
	if _, err := w.players[chatAmber].profile.InvitePartyMember("Bennett", 0, 10); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"/roll 20", "/ready"} {
		out, ok = w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if !ok || out.Channel != protocol.ChatChannelParty || !out.System {
			t.Fatalf("grouped %q = %+v ok=%v, want a party-channel system line", line, out, ok)
		}
	}
}

func TestChatFloodLimitRefusesPrivatelyAndRefills(t *testing.T) {
	w, _ := newChatTestWorld(t)
	for i := range chatBurstLines {
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "spam"})
		if !ok || out.System || out.Text != "spam" {
			t.Fatalf("line %d inside the burst = %+v ok=%v", i+1, out, ok)
		}
	}
	for _, line := range []string{"spam", "/roll", "/ready"} {
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if !ok || !isPrivateTo(out, "Amber") || !strings.Contains(out.Text, "频繁") {
			t.Fatalf("%q past the burst = %+v ok=%v, want a private flood notice", line, out, ok)
		}
	}
	// Another player's bucket is independent.
	if out, _ := w.HandleChat(chatBennett, protocol.ChatMessage{Text: "hi"}); out.System {
		t.Fatalf("Bennett was throttled by Amber's flood: %+v", out)
	}
	stepSecond(w)
	if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "again"}); out.System || out.Text != "again" {
		t.Fatalf("after a second one line should be back, got %+v", out)
	}
	if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "again"}); !isPrivateTo(out, "Amber") {
		t.Fatalf("one second refills one line only, got %+v", out)
	}
}

func TestWhisperPerTargetCooldown(t *testing.T) {
	w, _ := newChatTestWorld(t)
	out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w Bennett one"})
	if out.Channel != protocol.ChatChannelWhisper || out.System || out.Target != "Bennett" {
		t.Fatalf("first whisper = %+v", out)
	}
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w bennett two"})
	if !isPrivateTo(out, "Amber") || !strings.Contains(out.Text, "频繁") {
		t.Fatalf("second whisper to the same target inside the cooldown = %+v, want a private refusal", out)
	}
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "@Bennett three"})
	if !isPrivateTo(out, "Amber") || !strings.Contains(out.Text, "频繁") {
		t.Fatalf("@whisper shares the per-target cooldown, got %+v", out)
	}
	stepSecond(w)
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w Bennett four"})
	if out.System || out.Target != "Bennett" {
		t.Fatalf("whisper after the cooldown = %+v", out)
	}
}
