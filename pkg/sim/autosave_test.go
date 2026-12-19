package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// autosaveBoundSec is the most progress a crash (kill -9) may lose: a changed profile must reach the store within this many seconds of game time even if its player does nothing else and never logs out.
const autosaveBoundSec = 60

// A profile change that only marks the profile dirty is written by the periodic autosave, without a logout or FlushSaves, well within the 60 s crash-loss bound; and the write carries the change.
func TestAutosaveWritesIdleDirtyProfileWithinSixtySeconds(t *testing.T) {
	st := &faultInjectStore{}
	w, err := sim.NewWorld(131, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	queue := progression.NewSaveQueue(st)
	w.SetStore(queue)
	peer := netplay.PeerID(41)
	if err := w.AddPlayer(peer, "挂机玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	before := st.calls()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdSetHairColor, Arg: 6})

	savedAt := -1
	for tick := 1; tick <= autosaveBoundSec*sim.DefaultTickRate; tick++ {
		w.Step()
		if tick%sim.DefaultTickRate == 0 {
			// Writes run on the queue's goroutine; give it a moment once per second of game time.
			waitFor(t, "save queue idle", func() bool {
				s := queue.Stats()
				return s.Pending == 0 && s.InFlight == 0
			})
			if st.calls() > before {
				savedAt = tick
				break
			}
		}
	}
	if savedAt < 0 {
		t.Fatalf("the dirty profile was not autosaved within %d s of game time", autosaveBoundSec)
	}
	if snap, ok := st.saved(); !ok || snap.Appearance.HairColor != 6 {
		t.Fatalf("autosaved hair color = %d (saved %v), want 6", snap.Appearance.HairColor, ok)
	}
	t.Logf("autosaved after %.1f s of game time", float64(savedAt)/sim.DefaultTickRate)
}
