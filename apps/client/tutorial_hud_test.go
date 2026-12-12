package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func startOpenWorldTestApp(t *testing.T, room string) (*clientApp, *nsgotest.App, func(func() bool, string)) {
	t.Helper()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          room,
			name:          "星澜",
			classIdx:      0,
			startInHub:    true,
			showLobby:     false,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	return state, app, waitFor
}

// TestTutorialCardShowsServerStepInBothLocalesAndSkipsForGood checks that a new character sees the tutorial card with the step the server reports, in zh-CN and en, and that skipping needs a confirming second press, reaches the server and removes the card.
func TestTutorialCardShowsServerStepInBothLocalesAndSkipsForGood(t *testing.T) {
	prev := currentLocale()
	t.Cleanup(func() { setCurrentLocale(prev) })
	state, app, waitFor := startOpenWorldTestApp(t, "tutorial-ui-room")

	waitFor(func() bool { return app.Exists("id:tutorial-card") }, "the tutorial card for a new character")
	tv, ok := state.tutorialState()
	if !ok || !tv.Active() || tv.Step != protocol.TutorialStepMove {
		t.Fatalf("server tutorial state = %+v ok=%v, want step 0 active", tv, ok)
	}
	if got := app.Find("id:tutorial-step").Text; got != "移动" {
		t.Fatalf("zh-CN step text = %q", got)
	}
	if got := app.Find("id:tutorial-hint").Text; !strings.Contains(got, "W A S D") {
		t.Fatalf("zh-CN hint = %q, want the movement keys", got)
	}
	if !state.setLocale(localeEn) {
		t.Fatal("setLocale(en) refused")
	}
	app.Settle()
	if got := app.Find("id:tutorial-step").Text; got != "Move" {
		t.Fatalf("en step text = %q", got)
	}
	state.setLocale(localeZhCN)
	app.Settle()

	// An open window hides the card so it never covers the window's controls.
	state.bagOpen.Set(true)
	app.Settle()
	if app.Exists("id:tutorial-card") {
		t.Fatal("the tutorial card stayed on top of the open bag")
	}
	state.bagOpen.Set(false)
	app.Settle()
	if !app.Exists("id:tutorial-card") {
		t.Fatal("the tutorial card did not come back after closing the bag")
	}

	app.Press("id:tutorial-skip-btn")
	app.Advance(time.Second / 30)
	if !app.Exists("id:tutorial-card") {
		t.Fatal("one press must only ask for confirmation")
	}
	if got := app.Find("id:tutorial-skip-label").Text; got != tr("tutorial.skip-confirm") {
		t.Fatalf("skip label after one press = %q", got)
	}
	app.Press("id:tutorial-skip-btn")
	waitFor(func() bool {
		tv, ok := state.tutorialState()
		return ok && tv.Flags&protocol.TutorialFlagSkipped != 0
	}, "the server marking the tutorial skipped")
	waitFor(func() bool { return !app.Exists("id:tutorial-card") }, "the tutorial card to disappear")
}

// TestProfessionWorkshopShowsGatheringProfessionsFromTheExtension checks the eight profession tabs, that the Herbalism tab reads its level from protocol.ExtTagProfessions (ProfessionView has no slot for it), and that choosing a Herbalism specialization uses the high spec range and reaches the server.
func TestProfessionWorkshopShowsGatheringProfessionsFromTheExtension(t *testing.T) {
	state, app, waitFor := startOpenWorldTestApp(t, "professions-ext-room")
	waitFor(func() bool { return state.activeProfessions() != nil }, "initial professions sync")

	app.Press("id:hud-prof-btn")
	app.Advance(time.Second / 30)
	for i := range int(data.ProfessionCount) {
		if !app.Exists(fmt.Sprintf("id:prof-tab-%d", i)) {
			t.Fatalf("missing profession tab prof-tab-%d", i)
		}
	}
	app.Press(fmt.Sprintf("id:prof-tab-%d", data.ProfHerbalism))
	app.Advance(time.Second / 30)
	if !app.Exists("id:prof-refresh-nodes-btn") || !app.Exists("id:gather-node-1") {
		t.Fatal("the Herbalism tab should show the gathering node list")
	}
	if got := app.Find("id:prof-active-title").Text; !strings.Contains(got, data.ProfessionCatalog[data.ProfHerbalism].Name) {
		t.Fatalf("Herbalism tab title = %q", got)
	}
	app.Press("id:prof-spec-1")
	waitFor(func() bool {
		_, _, spec := state.professionSkill(int(data.ProfHerbalism))
		return spec == 1
	}, "selecting the first Herbalism specialization")
	if _, _, spec := state.professionSkill(int(data.ProfMining)); spec != 0 {
		t.Fatalf("the Herbalism spec leaked into Mining: %d", spec)
	}
}

func TestProfessionCommandArgsCoverEveryProfessionAndRecipe(t *testing.T) {
	seen := map[uint8]string{}
	for idx := range int(data.ProfessionCount) {
		for spec := uint8(0); spec <= 2; spec++ {
			arg := professionSpecArg(idx, spec)
			if prev, dup := seen[arg]; dup {
				t.Fatalf("spec arg %d for profession %d spec %d collides with %s", arg, idx, spec, prev)
			}
			seen[arg] = fmt.Sprintf("spec %d/%d", idx, spec)
		}
	}
	for idx := range len(data.ProfessionRecipes) {
		for _, times := range []int{1, 3, 5} {
			arg, ok := protocol.ProfessionCraftArg(idx, times)
			if !ok {
				t.Fatalf("recipe %d x%d has no craft arg", idx, times)
			}
			if prev, dup := seen[arg]; dup {
				t.Fatalf("craft arg %d for recipe %d x%d collides with %s", arg, idx, times, prev)
			}
			seen[arg] = fmt.Sprintf("craft %d x%d", idx, times)
		}
	}
}

// TestDropOnlyMountShowsItsSourceInsteadOfAPrice checks that the World Boss mount names where it drops and offers no purchase.
func TestDropOnlyMountShowsItsSourceInsteadOfAPrice(t *testing.T) {
	state, app, waitFor := startOpenWorldTestApp(t, "mount-sources-room")
	waitFor(func() bool { return state.profileSig.Get() != nil }, "initial profile sync")
	drop, ok := progression.MountByID(6)
	if !ok || drop.Purchasable() {
		t.Fatalf("mount 6 should be drop-only: %+v", drop)
	}
	if _, ok := mountVisualSpecFor(6); !ok {
		t.Fatal("mount 6 has no 3D model spec")
	}
	app.Press("id:hud-mount-panel-btn")
	app.Advance(time.Second / 30)
	app.Press("id:mount-card-6")
	app.Advance(time.Second / 30)
	if app.Exists("id:mount-unlock-btn") {
		t.Fatal("a drop-only mount must not offer a gold purchase")
	}
	if !app.Exists("id:mount-drop-only") {
		t.Fatal("missing the drop-only notice")
	}
	if got := app.Find("id:mount-detail-sources").Text; !strings.Contains(got, drop.Sources[0].Name) {
		t.Fatalf("mount sources = %q, want %q", got, drop.Sources[0].Name)
	}
	app.Press("id:mount-card-4")
	app.Advance(time.Second / 30)
	if !app.Exists("id:mount-unlock-btn") {
		t.Fatal("a vendor mount should still offer the purchase")
	}
}

// TestTutorialCardStacksBelowTheCenterHUD checks that the tutorial card sits under the top-center HUD stack (boss bar, target frame, notice toast, announcement) rather than overlapping it, which happened while the card was pinned at a fixed screen height and the dungeon stack grew past it.
func TestTutorialCardStacksBelowTheCenterHUD(t *testing.T) {
	// A short window keeps the stack tall relative to the screen, as the dungeon boss bar and target frame do on a full-size one.
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "tutorial-stack-room", name: "星澜", startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1024, 600), nsgotest.NoGPU())
	waitFor := func(cond func() bool, desc string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	waitFor(func() bool { return app.Exists("id:tutorial-card") }, "the tutorial card for a new character")
	state.showServerNotice("进入 5 人地下城 · 普通", time.Now())
	waitFor(func() bool { return app.Exists("id:notice-toast") }, "the notice toast")

	card := app.Find("id:tutorial-card").Bounds()
	checked := 0
	for _, id := range []string{"notice-toast", "hud-announcement-bar", "target-unit-frame", "hud-enter-dungeon-pill"} {
		if !app.Exists("id:" + id) {
			continue
		}
		checked++
		b := app.Find("id:" + id).Bounds()
		if bottom := b.Origin.Y + b.Size.Height; card.Origin.Y < bottom {
			t.Errorf("tutorial card top %.1f overlaps %s ending at %.1f (card=%+v other=%+v)", float64(card.Origin.Y), id, float64(bottom), card, b)
		}
	}
	if checked < 2 {
		t.Fatalf("only %d center HUD elements were on screen; the test no longer exercises the stack", checked)
	}
}
