package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// TestPlayerTradeRefusedPastMaxGold refuses a player trade that would carry one side past MaxGold instead of completing it and letting the next login clamp the excess away.
func TestPlayerTradeRefusedPastMaxGold(t *testing.T) {
	w := newSharedWorld(t, 991, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "Alpha", 0); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(2, "Beta", 1); err != nil {
		t.Fatal(err)
	}
	a, b := w.players[1], w.players[2]
	a.profile.Gold, b.profile.Gold = 300, progression.MaxGold-100
	w.handleTradeAction(a, protocol.TradeActOpenPartnerBase+uint8(len(CrossRealmTraders)))
	w.handleTradeAction(b, protocol.TradeActOpenPartnerBase+uint8(len(CrossRealmTraders)))
	w.handleTradeAction(a, protocol.TradeActAddGold200)
	w.handleTradeAction(a, protocol.TradeActLock)
	w.handleTradeAction(b, protocol.TradeActLock)
	w.handleTradeAction(a, protocol.TradeActConfirm)
	if a.profile.Gold != 300 || b.profile.Gold != progression.MaxGold-100 {
		t.Fatalf("a trade past MaxGold must be refused: alpha=%d beta=%d", a.profile.Gold, b.profile.Gold)
	}
}

// TestLootGoldStopsAtMaxGold credits picked-up gold only up to MaxGold and leaves the rest on the ground.
func TestLootGoldStopsAtMaxGold(t *testing.T) {
	w := newSharedWorld(t, 992, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "Alpha", 0); err != nil {
		t.Fatal(err)
	}
	p := w.players[1]
	p.profile.Gold = progression.MaxGold - 5
	w.lootDrops = append(w.lootDrops, worldLootDrop{dropID: 1, zone: w.zone, x: p.x, z: p.z, gold: 30})
	w.pickupLootDrops(p, 255)
	if p.profile.Gold != progression.MaxGold {
		t.Fatalf("loot gold must cap at MaxGold, got %d", p.profile.Gold)
	}
	if len(w.lootDrops) != 1 || w.lootDrops[0].gold != 25 {
		t.Fatalf("the gold above the cap must stay on the ground, drops = %+v", w.lootDrops)
	}
}
