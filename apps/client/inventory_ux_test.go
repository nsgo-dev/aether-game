package main

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// commandRecorder is the client's real transport with every Command it sends recorded, so a test sees exactly what the UI asked the server for.
type commandRecorder struct {
	netplay.Transport
	mu   sync.Mutex
	cmds []protocol.Command
}

func (r *commandRecorder) Send(to netplay.PeerID, ch netplay.Channel, payload []byte) error {
	if c, err := protocol.DecodeCommand(payload); err == nil {
		r.mu.Lock()
		r.cmds = append(r.cmds, c)
		r.mu.Unlock()
	}
	return r.Transport.Send(to, ch, payload)
}

// since returns the commands sent after the first n.
func (r *commandRecorder) since(n int) []protocol.Command {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]protocol.Command(nil), r.cmds[n:]...)
}

func (r *commandRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.cmds)
}

func TestItemCompareDeltasAgainstEquipped(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	a := &clientApp{bundle: bundle}
	texts := func(ds []tooltipStatDelta) []string {
		out := make([]string, len(ds))
		for i, d := range ds {
			out[i] = d.text
			if d.better != strings.Contains(d.text, "+") {
				t.Errorf("delta %q marked better=%v", d.text, d.better)
			}
		}
		return out
	}
	// celestial-staff (power 24, health 50, mana 25) over starter-blade (power 4, health 10).
	got := texts(a.itemCompareDeltas("celestial-staff", "starter-blade", 0))
	want := []string{"攻击强度 +20", "最大生命值 +40", "最大法力值 +25"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("upgrade deltas = %q, want %q", got, want)
	}
	got = texts(a.itemCompareDeltas("starter-blade", "celestial-staff", 0))
	want = []string{"攻击强度 -20", "最大生命值 -40", "最大法力值 -25"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("downgrade deltas = %q, want %q", got, want)
	}
	// Slot enhancement +2 scales both items the way itemStatLines does: power round(24*1.16)+12=40 vs round(4*1.16)+12=17.
	got = texts(a.itemCompareDeltas("celestial-staff", "starter-blade", 2))
	if len(got) == 0 || got[0] != "攻击强度 +23" {
		t.Fatalf("enhanced slot deltas = %q, want 攻击强度 +23 first", got)
	}
	// A bare slot compares against nothing: every stat is a gain.
	got = texts(a.itemCompareDeltas("starlight-helm", "", 0))
	want = []string{"攻击强度 +10", "最大生命值 +30"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("bare slot deltas = %q, want %q", got, want)
	}
	if d := a.itemCompareDeltas("starter-blade", "starter-blade", 3); len(d) != 0 {
		t.Fatalf("identical items must show no deltas, got %+v", d)
	}
}

func TestBagInventoryUXSendsServerCommands(t *testing.T) {
	lb := startSharedTestServer(t)
	rec := &commandRecorder{Transport: lb.Dial()}
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "BagHero",
			room:          "bag-ux-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
			transport:     rec,
			serverPeer:    lb.LocalID(),
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	prof := func() *protocol.ProfileUpdate { return state.profileSig.Get() }
	bagSlotOf := func(itemID string) int {
		for _, b := range prof().Bag {
			if b.ItemID == itemID && b.Count > 0 {
				return int(b.Slot)
			}
		}
		return -1
	}
	// expectOnly asserts the UI sent exactly one command since mark, and that it is want.
	expectOnly := func(mark int, want protocol.Command, what string) {
		t.Helper()
		got := rec.since(mark)
		if len(got) != 1 || got[0].Kind != want.Kind || got[0].Arg != want.Arg {
			t.Fatalf("%s: sent %+v, want exactly %+v", what, got, want)
		}
	}
	expectNone := func(mark int, what string) {
		t.Helper()
		if got := rec.since(mark); len(got) != 0 {
			t.Fatalf("%s must not send a command, sent %+v", what, got)
		}
	}

	waitFor(func() bool { p := prof(); return state.hasSnap && p != nil && p.Equipped[3] == "starlight-helm" }, "seated with starter gear")
	app.Press("id:dock-bag")
	waitFor(func() bool { return app.Exists("id:bag-equip-3") && app.Exists("id:bag-grid") }, "bag window with equipment column")

	// Hovering an equipped slot explains how to take it off.
	app.Hover("id:bag-equip-3")
	app.Advance(time.Second / 30)
	if got := app.Find("id:item-tooltip-hint").Text; !strings.Contains(got, "卸下") {
		t.Fatalf("equipped slot tooltip hint = %q, want it to mention 卸下", got)
	}

	// Drag the helm from the equipment column onto the bag grid: one unequip command, and the UI follows the server's profile.
	mark := rec.count()
	app.DragTo("id:bag-equip-3", "id:bag-slot-47")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 3}, "drag equipment to bag")
	if prof().Equipped[3] != "starlight-helm" {
		t.Fatal("the drop must not change the profile before the server answers")
	}
	waitFor(func() bool { return prof().Equipped[3] == "" && bagSlotOf("starlight-helm") >= 0 }, "server moved the helm into the bag")
	helm := bagSlotOf("starlight-helm")
	helmSel := "id:bag-slot-" + itoa(helm)

	// Its tooltip compares against the now bare head slot.
	app.Hover(helmSel)
	app.Advance(time.Second / 30)
	if got := app.Find("id:item-tooltip-compare").Text; !strings.Contains(got, "未装备") {
		t.Fatalf("compare line = %q, want the bare head slot", got)
	}
	if got := app.Find("id:item-tooltip-delta-0").Text; got != "攻击强度 +10" {
		t.Fatalf("first delta = %q, want 攻击强度 +10", got)
	}

	// Dropping the helm on the weapon slot is refused locally with a reason and sends nothing.
	mark = rec.count()
	app.DragTo(helmSel, "id:bag-equip-0")
	app.Advance(time.Second / 30)
	expectNone(mark, "dropping a helm on the weapon slot")
	if got := app.Find("id:bag-selected-sub").Text; !strings.Contains(got, "只能穿戴在") {
		t.Fatalf("refused drop note = %q", got)
	}

	// Dropping it on the head slot equips it.
	mark = rec.count()
	app.DragTo(helmSel, "id:bag-equip-3")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: uint8(helm)}, "drag bag item to its slot")
	waitFor(func() bool { return prof().Equipped[3] == "starlight-helm" }, "server equipped the helm")

	// Right-click: on an equipped slot unequips, on bag gear equips.
	mark = rec.count()
	app.RightClick("id:bag-equip-4")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: 4}, "right-click equipped neck")
	waitFor(func() bool { return bagSlotOf("crescent-pendant") >= 0 }, "pendant in bag")
	pendant := bagSlotOf("crescent-pendant")
	mark = rec.count()
	app.RightClick("id:bag-slot-" + itoa(pendant))
	expectOnly(mark, protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: uint8(pendant)}, "right-click bag gear")
	waitFor(func() bool { return prof().Equipped[4] == "crescent-pendant" }, "server equipped the pendant")

	// Right-click on a consumable uses it.
	potion := bagSlotOf("health-potion")
	mark = rec.count()
	app.RightClick("id:bag-slot-" + itoa(potion))
	expectOnly(mark, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(potion)}, "right-click potion")

	// Split a stack, then sort.
	waitFor(func() bool { return bagSlotOf("mana-potion") >= 0 }, "mana potions")
	mana := bagSlotOf("mana-potion")
	app.Press("id:bag-slot-" + itoa(mana))
	app.Advance(time.Second / 30)
	mark = rec.count()
	app.Press("id:bag-act-split")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdSplitBagSlot, Arg: uint8(mana)}, "split stack")
	waitFor(func() bool {
		n := 0
		for _, b := range prof().Bag {
			if b.ItemID == "mana-potion" {
				n++
			}
		}
		return n == 2
	}, "server split the mana potions into two stacks")
	mark = rec.count()
	app.Press("id:bag-sort")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdSortBag}, "sort bag")
	app.Advance(time.Second / 10)

	// Salvaging an epic item asks first; cancel sends nothing, confirm sends the salvage.
	app.RightClick("id:bag-equip-3")
	waitFor(func() bool { return bagSlotOf("starlight-helm") >= 0 }, "helm back in the bag")
	helm = bagSlotOf("starlight-helm")
	app.Press("id:bag-slot-" + itoa(helm))
	app.Advance(time.Second / 30)
	mark = rec.count()
	app.Press("id:bag-act-salvage")
	app.Advance(time.Second / 30)
	expectNone(mark, "salvaging an epic item before confirming")
	if !app.Exists("id:bag-confirm") || !strings.Contains(app.Find("id:bag-confirm-title").Text, "史诗") {
		t.Fatal("salvaging an epic item must open the confirmation naming its rarity")
	}
	app.Press("id:bag-confirm-cancel")
	app.Advance(time.Second / 30)
	if app.Exists("id:bag-confirm") {
		t.Fatal("cancel must close the confirmation")
	}
	expectNone(mark, "cancelled salvage")
	app.Press("id:bag-act-salvage")
	app.Advance(time.Second / 30)
	app.Press("id:bag-confirm-ok")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdSalvageBagSlot, Arg: uint8(helm)}, "confirmed salvage")
	waitFor(func() bool { return bagSlotOf("starlight-helm") < 0 }, "server salvaged the helm")

	// Discarding an ordinary item needs no confirmation; an epic consumable does.
	waitFor(func() bool { return bagSlotOf("iron-ore") >= 0 }, "iron ore")
	ore := bagSlotOf("iron-ore")
	app.Press("id:bag-slot-" + itoa(ore))
	app.Advance(time.Second / 30)
	mark = rec.count()
	app.Press("id:bag-act-discard")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDiscardBagBase + uint8(ore)}, "discard ore")
	waitFor(func() bool { return bagSlotOf("iron-ore") < 0 }, "server discarded the ore")
	feast := bagSlotOf("feast-starlight")
	app.Press("id:bag-slot-" + itoa(feast))
	app.Advance(time.Second / 30)
	mark = rec.count()
	app.Press("id:bag-act-discard")
	app.Advance(time.Second / 30)
	expectNone(mark, "discarding an epic consumable before confirming")
	if !app.Exists("id:bag-confirm") {
		t.Fatal("discarding an epic consumable must ask first")
	}
	app.Press("id:bag-confirm-cancel")
	app.Advance(time.Second / 30)

	// Junk salvage would break down the epic pendant once it is in the bag, so it asks and names it.
	app.RightClick("id:bag-equip-4")
	waitFor(func() bool { return bagSlotOf("crescent-pendant") >= 0 }, "pendant back in the bag")
	mark = rec.count()
	app.Press("id:bag-salvage-junk")
	app.Advance(time.Second / 30)
	expectNone(mark, "junk salvage with epic gear before confirming")
	if !app.Exists("id:bag-confirm") || !strings.Contains(app.Find("id:bag-confirm-body").Text, zhItemByID(state.bundle, "crescent-pendant")) {
		t.Fatal("junk salvage must confirm and name the epic gear it may destroy")
	}
	app.Press("id:bag-confirm-ok")
	expectOnly(mark, protocol.Command{Kind: protocol.CmdSalvageJunk}, "confirmed junk salvage")
}

func itoa(n int) string { return strconv.Itoa(n) }
