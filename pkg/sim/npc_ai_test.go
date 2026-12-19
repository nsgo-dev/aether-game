package sim_test

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestTownNPCPatrolAndPlayerGreeting(t *testing.T) {
	w, err := sim.NewWorld(301, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "Traveler", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	w.Step()
	startSnap := w.Snapshot()
	if len(startSnap.NPCs) != len(world.TownNPCs) {
		t.Fatalf("expected %d living Town NPCs in Snapshot, got %d", len(world.TownNPCs), len(startSnap.NPCs))
	}
	guardStart := startSnap.NPCs[5]

	// Advance 5 seconds (150 ticks) so Sanctuary Guard finishes initial wait and patrols.
	sawPatrol := false
	for range 150 {
		w.Step()
		g := w.Snapshot().NPCs[5]
		if g.State == protocol.NPCStatePatrol && g.MoveSpeed > 1.0 {
			sawPatrol = true
		}
	}
	guardAfter := w.Snapshot().NPCs[5]
	moved := math.Hypot(float64(guardAfter.X-guardStart.X), float64(guardAfter.Z-guardStart.Z))
	if !sawPatrol || moved < 1.5 {
		t.Fatalf("expected Sanctuary Guard to patrol along plaza loop: sawPatrol=%v moved=%.2fm start=(%.1f,%.1f) after=(%.1f,%.1f)",
			sawPatrol, moved, guardStart.X, guardStart.Z, guardAfter.X, guardAfter.Z)
	}

	// Player starts at (0, 8.2) right beside ClassTrainer (NPC 4 at 0, 8.2) -> Trainer should be greeting/talking.
	trainer := w.Snapshot().NPCs[4]
	if trainer.State != protocol.NPCStateTalking {
		t.Fatalf("expected ClassTrainer near player spawn to be in NPCStateTalking, got state=%d", trainer.State)
	}
}

func TestShopAndTrainerAuthoritativeCommands(t *testing.T) {
	w, err := sim.NewWorld(302, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(2)
	if err := w.AddPlayer(peer, "Hero", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	// Open a couple of chests or start with default 100G: buy 1 potion (25G), sell it, buyback!
	w.DrainProfileUpdates()

	// 1. Buy Health Potion (index 0, 25G -> 75G left).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdBuyItem, Arg: 0})
	upd := w.DrainProfileUpdates()[peer]
	if upd.Gold != 75 {
		t.Fatalf("expected 75G after buying 1 potion, got %d", upd.Gold)
	}
	potSlot := -1
	for _, b := range upd.Bag {
		if b.ItemID == "health-potion" {
			potSlot = int(b.Slot)
			break
		}
	}
	if potSlot < 0 {
		t.Fatal("expected health-potion in bag")
	}

	// 2. Sell that bag slot via CmdShopAction -> Gold increases and Buyback[0] appears.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActSellSlotBase + uint8(potSlot)})
	upd = w.DrainProfileUpdates()[peer]
	if upd.Gold <= 75 || len(upd.Buyback) == 0 || upd.Buyback[0].ItemID != "health-potion" {
		t.Fatalf("expected SellBagSlot to grant Gold and populate Buyback, got gold=%d buyback=%+v", upd.Gold, upd.Buyback)
	}
	goldAfterSell := upd.Gold
	bbPrice := uint32(upd.Buyback[0].Price)

	// 3. Buyback index 0 restores the stack at exact sell price.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActBuybackBase + 0})
	upd = w.DrainProfileUpdates()[peer]
	if upd.Gold != goldAfterSell-bbPrice || len(upd.Buyback) != 0 {
		t.Fatalf("expected Buyback to restore stack and clear entry: gold=%d want=%d buyback=%+v", upd.Gold, goldAfterSell-bbPrice, upd.Buyback)
	}

	// 4. Trainer: Grant Sanctuary Blessing -> Energy == 100 and BuffSanctuaryBlessing active.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActGrantBlessing})
	w.Step()
	snap := w.Snapshot()
	if snap.Players[0].Energy < 99.5 {
		t.Fatalf("expected Trainer Blessing to refill Energy to 100, got %.1f", snap.Players[0].Energy)
	}
	hasBlessing := false
	for _, bf := range snap.Players[0].Buffs {
		if bf.Kind == protocol.BuffSanctuaryBlessing {
			hasBlessing = true
			break
		}
	}
	if !hasBlessing {
		t.Fatalf("expected BuffSanctuaryBlessing after Trainer Blessing, buffs=%+v", snap.Players[0].Buffs)
	}

	// 5. Trainer: Switch Class Specialization from Vanguard (0) -> Arcanist (2).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActSwitchClassBase + 2})
	w.Step()
	if got := w.Snapshot().Players[0].Class; got != 2 {
		t.Fatalf("expected Trainer class switch to change PlayerSnapshot.Class to 2, got %d", got)
	}

	// 6. Trainer: Invest talent 0 then reset talents via Trainer. The first talent point comes at level 3, and the respec costs gold.
	w.SetLevelForTest(peer, 3)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActLearnTalentBase + 0})
	upd = w.DrainProfileUpdates()[peer]
	if upd.TalentRanks[0] != 1 {
		t.Fatalf("expected Trainer talent learning to set TalentRanks[0]=1, got %v", upd.TalentRanks)
	}
	w.GrantForTest(peer, 100, nil)
	_ = w.DrainProfileUpdates()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActResetTalents})
	upd = w.DrainProfileUpdates()[peer]
	if upd.TalentRanks[0] != 0 || upd.TalentPoints < 1 {
		t.Fatalf("expected Trainer talent reset to restore points: ranks=%v pts=%d", upd.TalentRanks, upd.TalentPoints)
	}

	// 7. Open nearby chest-town-east (20, -4) or test skill upgrade after gaining shards via chest.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + 0})
	// Walk directly to chest-town-east (20, -4) to collect +80G and +4 Aether Shards.
	ch := world.Chests[0]
	for range 140 {
		p := w.Snapshot().Players[0]
		dx, dz := ch.X-p.X, ch.Z-p.Z
		if dx*dx+dz*dz <= 3.0*3.0 {
			break
		}
		var mx, mz float32
		if dx > 0.4 {
			mx = 1
		} else if dx < -0.4 {
			mx = -1
		}
		if dz > 0.4 {
			mz = 1
		} else if dz < -0.4 {
			mz = -1
		}
		w.ApplyInput(peer, protocol.Input{MoveX: mx, MoveZ: mz})
		w.Step()
	}
	w.ApplyInput(peer, protocol.Input{})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdOpenChest, Arg: 0})
	w.DrainProfileUpdates()

	// Upgrade skill slot 0 via Trainer (costs 50G + 1 shard).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActUpgradeSkillBase + 0})
	upd = w.DrainProfileUpdates()[peer]
	if upd.SkillRanks[0] < 2 {
		t.Fatalf("expected Trainer skill upgrade to raise SkillRanks[0] to >=2, got %v (notice=%q)", upd.SkillRanks, upd.LastNotice)
	}
}

func TestWildMonsterPatrolAlertCastAndEvadeAI(t *testing.T) {
	w, err := sim.NewWorld(303, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(3)
	if err := w.AddPlayer(peer, "Ranger", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}

	// 1. Verify wild monsters actively patrol along their deterministic routes while player stays in Town.
	w.Step()
	before := w.Snapshot().Adds
	if len(before) == 0 {
		t.Fatal("expected overworld wild monsters")
	}
	startX, startZ := before[0].X, before[0].Z
	for range 90 { // 3 seconds
		w.Step()
	}
	after := w.Snapshot().Adds[0]
	patrolDist := math.Hypot(float64(after.X-startX), float64(after.Z-startZ))
	if after.AIState != protocol.MobAIPatrol || patrolDist < 0.8 {
		t.Fatalf("expected wild monster #0 to patrol while player is in safe town: state=%d moved=%.2fm", after.AIState, patrolDist)
	}

	// 2. Walk East out of Sanctuary Town toward mob-starter-e (~17.5, 2.0) to engage combat AI.
	sawAlertOrChase := false
	sawCast := false
	for range 240 {
		snap := w.Snapshot()
		p := snap.Players[0]
		if p.X < 19.5 {
			w.ApplyInput(peer, protocol.Input{MoveX: 1, MoveZ: -0.2})
		} else {
			w.ApplyInput(peer, protocol.Input{})
		}
		w.Step()
		for _, a := range w.Snapshot().Adds {
			if a.AIState == protocol.MobAIAlert || a.AIState == protocol.MobAIChase {
				sawAlertOrChase = true
			}
			if a.AIState == protocol.MobAICast && a.CastProgress > 0 {
				sawCast = true
			}
		}
		if sawAlertOrChase && sawCast {
			break
		}
	}
	if !sawAlertOrChase {
		t.Fatal("expected approaching wild monster outside TownSafeRadius to trigger Alert/Chase AI")
	}
	if !sawCast {
		t.Fatal("expected engaged wild monster to enter MobAICast with CastProgress > 0")
	}

	// 3. Recall back to Sanctuary Town -> engaged monster must enter MobAIEvade and reset to MobAIPatrol!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	sawEvade := false
	for range 120 {
		w.ApplyInput(peer, protocol.Input{})
		w.Step()
		for _, a := range w.Snapshot().Adds {
			if a.AIState == protocol.MobAIEvade {
				sawEvade = true
			}
		}
	}
	if !sawEvade {
		t.Fatal("expected wild monster to enter MobAIEvade when target retreats to Sanctuary Town")
	}
}

// vendorDistances returns how far peer stands from each shop.yaml vendor's NPC, read from the snapshot.
func vendorDistances(t *testing.T, w *sim.World) map[string]float64 {
	t.Helper()
	snap := w.Snapshot()
	if len(snap.Players) == 0 {
		t.Fatal("no player in snapshot")
	}
	me := snap.Players[0]
	out := make(map[string]float64)
	for _, v := range data.Vendors() {
		for _, n := range snap.NPCs {
			if world.TownNPCs[n.NPCIdx].ID == v.NPC {
				out[v.ID] = math.Hypot(float64(n.X-me.X), float64(n.Z-me.Z))
			}
		}
	}
	return out
}

func shopIndex(t *testing.T, item string) uint8 {
	t.Helper()
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for i, e := range b.Shop.Items {
		if e.Item == item {
			return uint8(i)
		}
	}
	t.Fatalf("%s is not in shop.yaml", item)
	return 0
}

// Three vendors (general, profession supplies, Honor/Valor quartermaster) sell their own stock: buying needs the vendor that lists the item within its range, selling pays gold, the last 12 sales can be bought back at the sale price, and every trade is refused out of range.
func TestVendorsBuySellBuybackAndRange(t *testing.T) {
	vendors := data.Vendors()
	ids := map[string]bool{}
	for _, v := range vendors {
		ids[v.ID] = true
	}
	if len(vendors) < 3 || !ids["general"] || !ids["supplies"] || !ids["quartermaster"] {
		t.Fatalf("vendors = %v, want general, supplies and quartermaster", ids)
	}
	w, err := sim.NewWorld(303, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(3)
	if err := w.AddPlayer(peer, "Shopper", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.Step()
	w.DrainProfileUpdates()
	potion, ruby := shopIndex(t, "health-potion"), shopIndex(t, "gem-ruby")

	// At the spawn every town vendor is in range: buy a potion (general) and a ruby (supplies).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdBuyItem, Arg: potion})
	upd := w.DrainProfileUpdates()[peer]
	if upd.Gold != 75 {
		t.Fatalf("gold after buying a potion = %d, want 75", upd.Gold)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdBuyItem, Arg: ruby})
	upd = w.DrainProfileUpdates()[peer]
	if upd.Gold != 15 {
		t.Fatalf("gold after buying a ruby = %d, want 15", upd.Gold)
	}
	// Sell the potion: gold goes up and the sale lands in buyback at its sale price.
	slot := -1
	for _, b := range upd.Bag {
		if b.ItemID == "health-potion" {
			slot = int(b.Slot)
		}
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActSellSlotBase + uint8(slot)})
	upd = w.DrainProfileUpdates()[peer]
	if upd.Gold <= 15 || len(upd.Buyback) != 1 || upd.Buyback[0].ItemID != "health-potion" || uint32(upd.Buyback[0].Price) != upd.Gold-15 {
		t.Fatalf("sell: gold %d buyback %+v", upd.Gold, upd.Buyback)
	}
	afterSell := upd.Gold

	// Walk out of town: every vendor is out of range, so buying, selling and buyback are all refused.
	for i := range 150 {
		w.ApplyInput(peer, protocol.Input{Seq: uint32(i + 1), MoveZ: 1})
		w.Step()
	}
	for id, d := range vendorDistances(t, w) {
		if d <= 15 {
			t.Fatalf("vendor %s still %.1f m away after walking out", id, d)
		}
	}
	w.DrainProfileUpdates()
	for _, cmd := range []protocol.Command{
		{Kind: protocol.CmdBuyItem, Arg: potion},
		{Kind: protocol.CmdShopAction, Arg: protocol.ShopActBuy5Base + potion},
		{Kind: protocol.CmdShopAction, Arg: protocol.ShopActBuybackBase},
		{Kind: protocol.CmdShopAction, Arg: protocol.ShopActSellJunk},
		{Kind: protocol.CmdShopAction, Arg: protocol.ShopActVendorBuyBase, Ref: 1},
	} {
		w.ApplyCommand(peer, cmd)
		upd = w.DrainProfileUpdates()[peer]
		if upd.Gold != afterSell || len(upd.Buyback) != 1 || !strings.Contains(upd.LastNotice, "太远") {
			t.Fatalf("out-of-range %+v: gold %d (want %d), buyback %d, notice %q", cmd, upd.Gold, afterSell, len(upd.Buyback), upd.LastNotice)
		}
	}

	// Back in town the buyback restores the potion at its sale price.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	w.Step()
	w.DrainProfileUpdates()
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActBuybackBase})
	upd = w.DrainProfileUpdates()[peer]
	if upd.Gold != 15 || len(upd.Buyback) != 0 {
		t.Fatalf("buyback: gold %d buyback %+v, want 15 and empty", upd.Gold, upd.Buyback)
	}
	// Currency vendors charge their own currency: the quartermaster refuses a player without Honor/Valor.
	qm := -1
	for i, v := range vendors {
		if v.ID == "quartermaster" {
			qm = i
		}
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActVendorBuyBase, Ref: uint16(qm + 1)})
	upd = w.DrainProfileUpdates()[peer]
	if upd.Gold != 15 || !strings.Contains(upd.LastNotice, "货币不足") {
		t.Fatalf("quartermaster without currency: gold %d notice %q", upd.Gold, upd.LastNotice)
	}
}
