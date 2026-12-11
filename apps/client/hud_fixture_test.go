package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// hudFixtureQuests is a profile quest list with one ready hand-in, one tracked active region quest and enough active quests to fill the tracker.
func hudFixtureQuests() []protocol.QuestView {
	qs := []protocol.QuestView{
		{ID: "enter-spire", Category: 0, Title: "Enter the Aether Spire", Summary: "进入以太尖塔 (0/1)", State: protocol.QuestStateActive, Tracked: true},
		{ID: "side-trainer-visit", Category: 1, Title: "Visit the Trainer", Summary: "拜访训练师", State: protocol.QuestStateReadyClaim},
		{ID: "side-wind-skyseeds", Category: 1, Title: "Wind Skyseeds", Summary: "收集风之种 (1/3)", State: protocol.QuestStateActive, Tracked: true},
	}
	for i := range 4 {
		qs = append(qs, protocol.QuestView{ID: fmt.Sprintf("fixture-daily-%d", i), Category: 2, Title: fmt.Sprintf("Daily %d", i), Summary: fmt.Sprintf("日常 (%d/5)", i), State: protocol.QuestStateActive})
	}
	return qs
}

// TestHUDCoreRendersFromFixtureSnapshot builds the HUD view model from a fixture snapshot through the production path (buildHUDModel, buildQuestTrackerVM, buildMinimapQuestMarks) and asserts every core HUD element renders: player frame, action bar, target frame with target-of-target, a five-row quest tracker, and the minimap with quest markers.
func TestHUDCoreRendersFromFixtureSnapshot(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "FixtureHero",
			room:          "hud-fixture-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	deadline := time.Now().Add(4 * time.Second)
	for !state.hasSnap && time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		time.Sleep(2 * time.Millisecond)
	}
	if !state.hasSnap {
		t.Fatal("timed out waiting for the first snapshot")
	}

	self := state.session.PeerID()
	const mobID = 7001
	snap := protocol.Snapshot{
		Zone: protocol.ZoneHub,
		Players: []protocol.PlayerSnapshot{
			{PeerID: self, Name: "FixtureHero", HP: 800, MaxHP: 1000, Mana: 300, MaxMana: 400, MaxStamina: 100, Stamina: 100, TargetID: mobID},
			{PeerID: self + 1, Name: "Wingmate", Class: 1, X: 3, Z: 2, HP: 450, MaxHP: 900, MaxStamina: 100, Stamina: 100},
		},
		Adds: []protocol.AddSnapshot{
			{EntityID: mobID, Kind: 2, Level: 4, Name: "Ruin Stalker", X: 6, Z: 4, HP: 120, MaxHP: 300, AIState: protocol.MobAIChase},
		},
	}
	snap.Ext = protocol.ExtSet(nil, protocol.ExtTagAddTargets, protocol.AppendAddTargets(nil, []protocol.AddTarget{{EntityID: mobID, TargetPeer: uint32(self + 1)}}))

	vm := state.buildHUDModel(snap)
	if vm.targetName == "" || vm.totName == "" || vm.totSelf || vm.totHP != 450 || vm.totMaxHP != 900 {
		t.Fatalf("target-of-target not resolved from the snapshot: target=%q tot=%q self=%v hp=%d/%d", vm.targetName, vm.totName, vm.totSelf, vm.totHP, vm.totMaxHP)
	}
	prof := protocol.ProfileUpdate{Level: 3, NextXP: 300, Quests: hudFixtureQuests()}
	vm.mainQuestTitle, vm.questLine, vm.trackedQuests, vm.trackedQuestCount, vm.readyQuestCount = buildQuestTrackerVM(prof)
	if vm.trackedQuestCount != maxTrackedQuests || maxTrackedQuests < 5 {
		t.Fatalf("quest tracker must list %d quests, got %d", maxTrackedQuests, vm.trackedQuestCount)
	}
	if !vm.trackedQuests[0].ready {
		t.Fatalf("a quest ready to hand in must lead the tracker: %+v", vm.trackedQuests[0])
	}
	state.hud.Set(&vm)

	var ms minimapSnapshot
	buildMinimapSnapshotInto(&ms, snap, self, 0, 0)
	ms.questMarks = buildMinimapQuestMarks(nil, prof.Quests, snap.NPCs)
	ready, region := 0, 0
	for _, m := range ms.questMarks {
		if m.ready {
			ready++
		} else {
			region++
		}
	}
	if ready != 1 || region != 1 {
		t.Fatalf("minimap quest markers: %d hand-in and %d region, want 1 and 1: %+v", ready, region, ms.questMarks)
	}
	state.minimap.Set(&ms)
	app.Settle()

	ids := []string{
		"hud-player-frame", "hud-hp-bar", "hud-mp-bar", "hud-xp-bar", "hud-action-bar", "hud-micro-menu",
		"target-unit-frame", "target-hp-bar", "target-of-target-frame", "target-of-target-name", "target-of-target-hp-bar",
		"quest-tracker", "minimap-widget", "minimap-canvas", "chat-frame",
	}
	for i := range maxTrackedQuests {
		ids = append(ids, fmt.Sprintf("quest-tracker-sub-%d", i))
	}
	for _, id := range ids {
		if app.Find("id:"+id) == nil {
			t.Errorf("HUD element %q did not render from the fixture snapshot", id)
		}
	}
	if n := app.Find("id:target-of-target-name"); n != nil && n.Text != "目标的目标：Wingmate" {
		t.Errorf("target-of-target name %q", n.Text)
	}

	// The target attacking the local player turns the frame into "you".
	snap.Ext = protocol.ExtSet(nil, protocol.ExtTagAddTargets, protocol.AppendAddTargets(nil, []protocol.AddTarget{{EntityID: mobID, TargetPeer: uint32(self)}}))
	vm2 := state.buildHUDModel(snap)
	if !vm2.totSelf {
		t.Fatalf("target attacking the local player must mark totSelf")
	}
	// Without the extension field (an older server) the frame stays hidden.
	snap.Ext = nil
	if vm3 := state.buildHUDModel(snap); vm3.totName != "" {
		t.Fatalf("no add-target field must leave the target-of-target empty, got %q", vm3.totName)
	}
}
