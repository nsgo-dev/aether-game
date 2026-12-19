package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestWishResultReachesProfileView(t *testing.T) {
	w, err := sim.NewWorld(611, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "祈愿者", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	up := w.DrainProfileUpdates()[peer]
	if up.Economy == nil || up.Economy.Wish == nil {
		t.Fatal("expected the initial ProfileUpdate to carry a Wish view")
	}
	if up.Economy.Wish.Seq != 0 || len(up.Economy.Wish.Pulls) != 0 {
		t.Fatalf("expected no wish result before pulling, got %+v", up.Economy.Wish)
	}
	crystalsBefore := up.Economy.Crystals
	bagCount := func(u protocol.ProfileUpdate, itemID string) int {
		n := 0
		for _, bi := range u.Bag {
			if bi.ItemID == itemID {
				n += int(bi.Count)
			}
		}
		return n
	}
	before := up

	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSpendCrystals1600})
	up = w.DrainProfileUpdates()[peer]
	wv := up.Economy.Wish
	if wv == nil || wv.Seq != 1 || len(wv.Pulls) != 10 {
		t.Fatalf("expected Seq 1 with 10 pulls, got %+v", wv)
	}
	if up.Economy.Crystals != crystalsBefore-1600 {
		t.Fatalf("expected 1600 crystals spent, %d -> %d", crystalsBefore, up.Economy.Crystals)
	}
	gained := map[string]int{}
	for _, pl := range wv.Pulls {
		if pl.Stars < 3 || pl.Stars > 5 || pl.ItemID == "" || pl.Qty == 0 {
			t.Fatalf("malformed pull %+v", pl)
		}
		gained[pl.ItemID] += int(pl.Qty)
	}
	// Every reported reward really landed in the bag (the starter bag has room for 10 pulls).
	for itemID, qty := range gained {
		if got := bagCount(up, itemID) - bagCount(before, itemID); got < qty {
			t.Fatalf("pull reported %d x %s but the bag gained %d", qty, itemID, got)
		}
	}

	// The view survives the wire and a single pull replaces the previous result.
	dec, err := protocol.DecodeProfile(protocol.EncodeProfile(up))
	if err != nil || dec.Economy.Wish.Seq != 1 || len(dec.Economy.Wish.Pulls) != 10 {
		t.Fatalf("wish view did not survive encoding: err=%v wish=%+v", err, dec.Economy.Wish)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSpendCrystals160})
	up = w.DrainProfileUpdates()[peer]
	if up.Economy.Wish.Seq != 2 || len(up.Economy.Wish.Pulls) != 1 {
		t.Fatalf("expected Seq 2 with 1 pull, got %+v", up.Economy.Wish)
	}
}
