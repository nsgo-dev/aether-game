package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// A statue's blessing, which renews whenever it lapses near the statue, does not replace a gameplay notice pending on the same tick: a trade request raised that tick still reaches the player.
func TestStatueBlessingKeepsAPendingNotice(t *testing.T) {
	w, err := NewWorld(913, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(9)
	if err := w.AddPlayer(peer, "Frost", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[peer]
	statue := -1
	for i, wp := range world.Waypoints {
		if wp.IsStatue {
			statue = i
			break
		}
	}
	if statue < 0 {
		t.Skip("the overworld has no statue")
	}
	// Unlock it first so the step only blesses.
	p.profile.UnlockWaypoint(statue)
	p.x, p.z = world.Waypoints[statue].X, world.Waypoints[statue].Z
	w.DrainProfileUpdates()

	request := protocol.Noticef("%s 请求与你交易：输入 /trade %s 或在交易面板选择对方即可接受", "Ember", "Ember")
	w.markProfileDirty(peer, request)
	w.Step()
	if !p.sheet.HasTag("status.buff.blessing") {
		t.Fatal("standing at the statue did not bless the player")
	}
	if got := w.DrainProfileUpdates()[peer].LastNotice; got != request {
		t.Fatalf("notice after the blessing = %q, want the pending trade request", protocol.RenderNotice(got))
	}
}
