package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestHUDMovementFollowsSnapshots(t *testing.T) {
	state, _ := startPadTestApp(t, "motion-hud")
	state.hasLastHeroPos = false
	snap := protocol.Snapshot{Zone: protocol.ZoneHub, Players: []protocol.PlayerSnapshot{{PeerID: state.session.PeerID(), HP: 100, MaxHP: 100}}}
	check := func(x float32, want string) {
		t.Helper()
		snap.Players[0].X = x
		if got := state.buildHUDModel(snap).movementLabel(); got != want {
			t.Fatalf("x=%v: got %q, want %q", x, got, want)
		}
	}
	check(0, "静止")
	check(1, "奔跑")
	state.lastHeroMotion = state.lastHeroMotion.Add(-time.Second)
	check(1, "静止")
	snap.Players[0].MoveMode = protocol.MoveModeWalk
	check(2, "行走")
	check(200, "静止")
}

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
	vm.mainQuestTitle, vm.questLine, vm.trackedQuests, vm.trackedQuestCount, vm.readyQuestCount = buildQuestTrackerVM(prof, "L")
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

	assertCombatHUDFromFixture(t, app, state, self)
}

// hudText returns the text of the element with test id id, failing the test when it did not render.
func hudText(t *testing.T, app *nsgotest.App, id string) string {
	t.Helper()
	v := app.Find("id:" + id)
	if v == nil {
		t.Fatalf("HUD element %q did not render from the fixture snapshot", id)
	}
	return v.Text
}

// assertCombatHUDFromFixture drives the combat HUD from fixture snapshots through buildHUDModel: party frames, the player's cast bar, buffs and debuffs with timers, the action bar's cooldown sweep and resources, and (inside a dungeon) the boss frame with an interruptible cast and its debuff timers.
func assertCombatHUDFromFixture(t *testing.T, app *nsgotest.App, state *clientApp, self netplay.PeerID) {
	t.Helper()
	cls := state.bundle.ClassByIndex(0)
	manaSlot := -1
	for i := range 4 {
		if cls.Skills[i].ManaCost > 0 {
			manaSlot = i
			break
		}
	}
	const cdSlot = 1 // action slot 2
	hero := func(cdLeft float32) protocol.PlayerSnapshot {
		p := protocol.PlayerSnapshot{
			PeerID: self, Name: "FixtureHero", HP: 800, MaxHP: 1000, Mana: 0, MaxMana: 400, MaxStamina: 100, Stamina: 100, Energy: 64,
			CastingSlot: 3, CastProgress: 0.4,
			Buffs: []protocol.BuffView{
				{Kind: protocol.BuffArcaneSurge, Stacks: 1, RemainingSec: 75},
				{Kind: protocol.BuffAbyssalCurse, Stacks: 2, Flags: protocol.BuffFlagDebuff, RemainingSec: 7},
			},
		}
		p.Cooldowns[cdSlot] = cdLeft
		return p
	}
	party := []protocol.PlayerSnapshot{
		{PeerID: self + 1, Name: "Wingmate", Class: 1, X: 3, Z: 2, HP: 450, MaxHP: 900, MaxStamina: 100, Stamina: 100},
		{PeerID: self + 2, Name: "Emberwright", Class: 2, X: -2, Z: 1, HP: 700, MaxHP: 700, MaxStamina: 100, Stamina: 100},
	}
	show := func(snap protocol.Snapshot) *hudViewModel {
		vm := state.buildHUDModel(snap)
		state.hud.Set(&vm)
		app.Settle()
		return &vm
	}

	// Overworld: party frames, cast bar, buffs/debuffs with timers, action bar.
	baseCD := state.slotBaseCooldown(cdSlot)
	start := max(baseCD, 6)
	vm := show(protocol.Snapshot{Zone: protocol.ZoneHub, Players: append([]protocol.PlayerSnapshot{hero(start)}, party...)})
	for i, name := range []string{"FixtureHero", "Wingmate", "Emberwright"} {
		row := app.Find(fmt.Sprintf("id:party-member-%d", i))
		if row == nil {
			t.Fatalf("party frame %d did not render", i)
		}
		if !strings.Contains(strings.Join(viewTexts(row), " "), name) {
			t.Errorf("party frame %d texts %v do not name %s", i, viewTexts(row), name)
		}
	}
	if got := hudText(t, app, "hud-cast-text"); !strings.Contains(got, "40%") || !strings.Contains(got, vm.skillLabels[2]) {
		t.Errorf("cast bar text %q must name slot 3 at 40%%", got)
	}
	if bar, fill := app.Find("id:hud-cast-bar"), app.Find("id:hud-cast-fill"); bar == nil || fill == nil || fill.Frame.Size.Width < 100 || fill.Frame.Size.Width > 108 {
		t.Errorf("cast bar fill must cover 40%% of the 260pt bar")
	}
	if got := hudText(t, app, "hud-buff-timer-0"); got != "2m" {
		t.Errorf("buff timer = %q, want 2m for 75 s", got)
	}
	if got := hudText(t, app, "hud-buff-timer-1"); got != "7s" {
		t.Errorf("debuff timer = %q, want 7s", got)
	}
	if got := hudText(t, app, "skill-energy"); got != "64%" {
		t.Errorf("burst energy = %q, want 64%%", got)
	}
	if manaSlot >= 0 && app.Find(fmt.Sprintf("id:skill-nomana-%d", manaSlot+1)) == nil {
		t.Errorf("slot %d costs mana and must show the out-of-mana state at 0 mana", manaSlot+1)
	}
	slot := app.Find(fmt.Sprintf("id:skill-btn-%d", cdSlot+1))
	sweep := app.Find(fmt.Sprintf("id:skill-cd-sweep-%d", cdSlot+1))
	if slot == nil || sweep == nil {
		t.Fatalf("slot %d on cooldown must draw a cooldown sweep", cdSlot+1)
	}
	full := sweep.Frame.Size.Height
	if full < slot.Frame.Size.Height*0.9 {
		t.Errorf("a cooldown that just started must sweep the whole slot: sweep %v of slot %v", full, slot.Frame.Size.Height)
	}
	if got := hudText(t, app, fmt.Sprintf("skill-%d", cdSlot+1)); got == "" {
		t.Error("the cooldown timer must show the remaining seconds")
	}
	show(protocol.Snapshot{Zone: protocol.ZoneHub, Players: append([]protocol.PlayerSnapshot{hero(start / 2)}, party...)})
	if half := app.Find(fmt.Sprintf("id:skill-cd-sweep-%d", cdSlot+1)).Frame.Size.Height; half < full*0.4 || half > full*0.6 {
		t.Errorf("half the cooldown left must sweep half the slot: %v of %v", half, full)
	}
	show(protocol.Snapshot{Zone: protocol.ZoneHub, Players: append([]protocol.PlayerSnapshot{hero(0)}, party...)})
	if app.Exists(fmt.Sprintf("id:skill-cd-sweep-%d", cdSlot+1)) {
		t.Error("a finished cooldown must clear the sweep")
	}

	// Dungeon: boss frame with HP, an interruptible cast and boss debuff timers, plus the instance party frames.
	boss := protocol.BossSnapshot{
		HP: 6000, MaxHP: 10000, Phase: 2, CastName: "Tidal Lance", CastProgress: 0.5, Flags: protocol.BossFlagInterruptible,
		Buffs: []protocol.BuffView{{Kind: protocol.BuffBossExposed, Stacks: 1, Flags: protocol.BuffFlagDebuff, RemainingSec: 4}},
	}
	dungeon := protocol.Snapshot{Zone: protocol.ZoneDungeon, Boss: boss, Players: append([]protocol.PlayerSnapshot{hero(0)}, party...)}
	show(dungeon)
	for _, id := range []string{"boss-frame", "boss-hp-bar", "boss-cast-bar", "boss-cast-fill", "hud-boss-debuffs", "raid-10man-frames"} {
		if app.Find("id:"+id) == nil {
			t.Errorf("boss HUD element %q did not render from the fixture snapshot", id)
		}
	}
	if got := hudText(t, app, "boss-cast-text"); !strings.Contains(got, "50%") || !strings.Contains(got, "可打断") {
		t.Errorf("interruptible boss cast text = %q", got)
	}
	if track, fill := app.Find("id:boss-cast-track"), app.Find("id:boss-cast-fill"); track != nil && fill != nil {
		if r := fill.Frame.Size.Width / track.Frame.Size.Width; r < 0.45 || r > 0.55 {
			t.Errorf("boss cast fill covers %.2f of the bar, want 0.5", r)
		}
	}
	if got := hudText(t, app, "boss-buff-text-0"); !strings.HasSuffix(got, "4s") {
		t.Errorf("boss debuff timer = %q, want it to end in 4s", got)
	}
	dungeon.Boss.Flags = 0
	show(dungeon)
	if got := hudText(t, app, "boss-cast-text"); strings.Contains(got, "可打断") {
		t.Errorf("a cast that cannot be interrupted must not be marked interruptible: %q", got)
	}
	if bossCastColor(true) == bossCastColor(false) {
		t.Error("interruptible and uninterruptible casts must use different bar colors")
	}
}

// viewTexts collects the text of v and its descendants.
func viewTexts(v *nsgotest.View) []string {
	var out []string
	if v.Text != "" {
		out = append(out, v.Text)
	}
	for _, c := range v.Children {
		out = append(out, viewTexts(c)...)
	}
	return out
}

func TestCooldownSweepTrackerDrainsFromFull(t *testing.T) {
	var tk cooldownSweepTracker
	if f := tk.fraction(0, 0, 8); f != 0 {
		t.Fatalf("no cooldown = %v", f)
	}
	// First sight of a cooldown shorter than the table's base (cooldown reduction) uses the base.
	if f := tk.fraction(0, 6, 8); f != 0.75 {
		t.Fatalf("first sight = %v, want 0.75", f)
	}
	if f := tk.fraction(0, 3, 8); f != 0.375 {
		t.Fatalf("draining = %v, want 0.375", f)
	}
	// A restart is seen as the remaining time jumping up and becomes the new full length.
	if f := tk.fraction(0, 5, 8); f != 1 {
		t.Fatalf("restart = %v, want 1", f)
	}
	if f := tk.fraction(0, 2.5, 8); f != 0.5 {
		t.Fatalf("after restart = %v, want 0.5", f)
	}
	// Longer than the base (a debuff extended it): never more than full.
	var tr2 cooldownSweepTracker
	if f := tr2.fraction(1, 12, 8); f != 1 {
		t.Fatalf("extended = %v, want 1", f)
	}
	if f := tk.fraction(protocol.AbilitySlots, 3, 8); f != 0 {
		t.Fatalf("out-of-range slot = %v", f)
	}
}
