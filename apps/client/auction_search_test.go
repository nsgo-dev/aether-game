package main

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestParseItemLevel(t *testing.T) {
	for in, want := range map[string]uint8{"": 0, " 42 ": 42, "abc": 0, "4a": 0, "999": 255, "0": 0, "120": 120} {
		if got := parseItemLevel(in); got != want {
			t.Fatalf("parseItemLevel(%q) = %d, want %d", in, got, want)
		}
	}
}

// TestAuctionPanelSearchesOnTheServer drives the Auction House panel against the loopback server: the category, name (localized), sort and level controls send a search, and the rows shown are exactly the server's filtered, sorted page.
func TestAuctionPanelSearchesOnTheServer(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "auction-search-room",
			name:          "检索者",
			classIdx:      0,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())

	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		dl := time.Now().Add(5 * time.Second)
		for time.Now().Before(dl) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	waitFor(func() bool { return state.hasSnap && state.hud.Get().connected && state.activeEconomy() != nil }, "hub session and economy sync")

	app.Press("id:dock-auction")
	app.Advance(time.Second / 30)
	if app.Find("id:auction-modal") == nil || app.Find("id:auction-rarity-255") == nil || app.Find("id:auction-sort-btn") == nil || app.Find("id:auction-min-level") == nil {
		t.Fatal("the Auction House browse view must show the rarity, level and sort search controls")
	}
	result := func() protocol.AuctionResult {
		res, _ := state.auctionResult()
		return res
	}

	// Category: every row of the server's answer is a consumable.
	app.Press("id:auction-cat-消耗品")
	waitFor(func() bool { return result().Query.Slot == protocol.AuctionSlotConsumable }, "consumable search result")
	rows := state.activeAuctions()
	if len(rows) == 0 || int(result().Total) < len(rows) {
		t.Fatalf("consumable search: %d rows, total %d", len(rows), result().Total)
	}
	for _, r := range rows {
		if state.itemCategoryLabel(r.ItemID) != "消耗品" {
			t.Fatalf("consumable search returned %s", r.ItemID)
		}
	}
	if app.Find("id:auction-row-0") == nil {
		t.Fatal("the first matching row must be shown")
	}

	// Sort: cheapest first.
	app.Press("id:auction-sort-btn")
	waitFor(func() bool { return result().Query.Sort == protocol.AuctionSortPriceAsc }, "price sort result")
	rows = state.activeAuctions()
	if !slices.IsSortedFunc(rows, func(a, b protocol.AuctionListingView) int { return int(a.Buyout) - int(b.Buyout) }) {
		t.Fatalf("price sort rows are not cheapest first: %+v", rows)
	}

	// Name: the localized name resolves to item ids the server matches.
	target := rows[0].ItemID
	state.auctionQuery.Set(zhItemByID(state.bundle, target))
	q := state.auctionSearchQuery()
	if !slices.Contains(q.IDs, target) {
		t.Fatalf("localized name %q must resolve to %s, got ids %v", q.Name, target, q.IDs)
	}
	app.Press("id:auction-search-btn")
	waitFor(func() bool { return result().Query.Name == q.Name }, "name search result")
	rows = state.activeAuctions()
	if len(rows) == 0 {
		t.Fatalf("name search for %q found nothing", q.Name)
	}
	for _, r := range rows {
		if !slices.Contains(q.IDs, r.ItemID) {
			t.Fatalf("name search for %q returned %s", q.Name, r.ItemID)
		}
	}

	// Level range on gear only: no row is outside the bounds.
	state.auctionQuery.Set("")
	state.auctionFilter.Set(auctionFilter{Rarity: protocol.AuctionRarityAny, MinLevel: "200"})
	app.Press("id:auction-cat-装备")
	waitFor(func() bool { return result().Query.MinLevel == 200 && result().Query.Slot == protocol.AuctionSlotGear }, "level search result")
	if n := len(state.activeAuctions()); n != 0 || result().Total != 0 {
		t.Fatalf("no item reaches level 200, yet the search returned %d rows (total %d)", n, result().Total)
	}
}
