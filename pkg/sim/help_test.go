package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// The merged command list is longer than one chat line, so /help answers in two lines that each fit protocol.MaxChatLen; the social half goes only to the asker.
func TestHelpFitsChatLinesAndListsChannelAndSocialCommands(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleStandalone, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	_ = w.DrainDirectChats()

	core, ok := w.HandleChat(a, protocol.ChatMessage{Text: "/help"})
	if !ok || len(core.Text) > protocol.MaxChatLen {
		t.Fatalf("core help must be one chat line of at most %d bytes, got %d bytes ok=%v", protocol.MaxChatLen, len(core.Text), ok)
	}
	for _, cmd := range []string{"/p", "/world", "/w <name>", "/leader"} {
		if !strings.Contains(core.Text, cmd) {
			t.Fatalf("core help %q lacks %s", core.Text, cmd)
		}
	}
	dcs := w.DrainDirectChats()
	if len(dcs) != 1 || dcs[0].Peer != a {
		t.Fatalf("social help must go to the asker only, got %+v", dcs)
	}
	social := dcs[0].Msg.Text
	if len(social) > protocol.MaxChatLen {
		t.Fatalf("social help is %d bytes, over the %d-byte chat limit", len(social), protocol.MaxChatLen)
	}
	for _, cmd := range []string{"/g", "/guild", "/friend", "/invite", "/duel"} {
		if !strings.Contains(social, cmd) {
			t.Fatalf("social help %q lacks %s", social, cmd)
		}
	}
}
