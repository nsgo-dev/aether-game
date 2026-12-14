//go:build !js

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// phoneW and phoneH are the smallest phone viewport the client supports, in dp.
const phoneW, phoneH core.Points = 360, 640

// panelLayoutCase opens one panel and names the test id of its root.
type panelLayoutCase struct {
	name string
	root string
	open func(a *clientApp)
}

// gamePanels is every in-game panel window, opened through the signal its HUD button or hotkey sets.
var gamePanels = []panelLayoutCase{
	{"bag", "bag-modal", func(a *clientApp) { a.bagOpen.Set(true) }},
	{"character", "character-modal", func(a *clientApp) { a.charOpen.Set(true) }},
	{"quest log", "quest-modal", func(a *clientApp) { a.questOpen.Set(true) }},
	{"world map", "worldmap-modal", func(a *clientApp) { a.worldMapOpen.Set(true) }},
	{"skills", "skill-modal", func(a *clientApp) { a.skillOpen.Set(true) }},
	{"trainer", "trainer-modal", func(a *clientApp) { a.trainerOpen.Set(true) }},
	{"talents", "talent-modal", func(a *clientApp) { a.talentOpen.Set(true) }},
	{"shop", "shop-modal", func(a *clientApp) { a.shopOpen.Set(true) }},
	{"meter", "meter-modal", func(a *clientApp) { a.meterOpen.Set(true) }},
	{"combat log", "combat-log-modal", func(a *clientApp) { a.combatUI.logOpen.Set(true) }},
	{"social", "social-modal", func(a *clientApp) { a.socialOpen.Set(true) }},
	{"guild", "guild-modal", func(a *clientApp) { a.guildOpen.Set(true) }},
	{"party", "party-modal", func(a *clientApp) { a.partyOpen.Set(true) }},
	{"auction", "auction-modal", func(a *clientApp) { a.auctionOpen.Set(true) }},
	{"professions", "prof-modal", func(a *clientApp) { a.profOpen.Set(true) }},
	{"pets", "pet-modal", func(a *clientApp) { a.petOpen.Set(true) }},
	{"achievements", "ach-modal", func(a *clientApp) { a.achOpen.Set(true) }},
	{"events", "event-modal", func(a *clientApp) { a.eventOpen.Set(true) }},
	{"addons", "addon-modal", func(a *clientApp) { a.addonOpen.Set(true) }},
	{"security center", "ops-modal", func(a *clientApp) { a.opsOpen.Set(true) }},
	{"realm", "realm-modal", func(a *clientApp) { a.realmOpen.Set(true) }},
	{"dungeon finder", "lfg-modal", func(a *clientApp) { a.lfgOpen.Set(true) }},
	{"mounts", "mount-modal", func(a *clientApp) { a.mountOpen.Set(true) }},
	{"settings", "settings-modal", func(a *clientApp) { a.settingsOpen.Set(true) }},
}

// panelFrameView is the view that draws the panel: a FloatingWindow's test id sits on its full-bleed layer, whose only child is the window frame.
func panelFrameView(root *nsgotest.View, viewport core.Bounds) *nsgotest.View {
	if len(root.Children) == 1 && boundsWithin(viewport, root.WindowFrame(), 0.5) && boundsWithin(root.WindowFrame(), viewport, 0.5) {
		return root.Children[0]
	}
	return root
}

// boundsWithin reports whether inner lies inside outer, allowing tol points for rounding.
func boundsWithin(outer, inner core.Bounds, tol core.Points) bool {
	return inner.Origin.X >= outer.Origin.X-tol &&
		inner.Origin.Y >= outer.Origin.Y-tol &&
		inner.Origin.X+inner.Size.Width <= outer.Origin.X+outer.Size.Width+tol &&
		inner.Origin.Y+inner.Size.Height <= outer.Origin.Y+outer.Size.Height+tol
}

// pannableViews are views the player drags and zooms like a scroll view, whose content therefore extends past their bounds by design.
var pannableViews = map[string]bool{"worldmap-viewport": true}

// clippedTexts lists text views below v that are not inside a scroll view and stick out of frame: content a phone player could neither see nor scroll to. Scroll views must themselves sit inside frame.
func clippedTexts(v *nsgotest.View, frame core.Bounds, inScroll bool, out []string) []string {
	if pannableViews[v.Props.TestID] {
		// A pannable view (dragged and zoomed like a scroll view) must fit, while its content legitimately extends past it.
		b := v.WindowFrame()
		if inScroll {
			// Inside a vertical scroll view only its width has to fit.
			b.Origin.Y, b.Size.Height = frame.Origin.Y, 0
		}
		if !boundsWithin(frame, b, 1) {
			out = append(out, fmt.Sprintf("pannable %s %v outside the panel", v.Props.TestID, v.WindowFrame()))
		}
		return out
	}
	if v.Kind == nsgotest.KindScroll {
		if !inScroll && !boundsWithin(frame, v.WindowFrame(), 1) {
			out = append(out, fmt.Sprintf("scroll view %v outside the panel", v.WindowFrame()))
		}
		inScroll = true
	}
	if !inScroll && v.Kind == nsgotest.KindText && v.Text != "" {
		if b := v.WindowFrame(); b.Size.Width > 0 && !boundsWithin(frame, b, 1) {
			out = append(out, fmt.Sprintf("%q at %v", v.Text, b))
		}
	}
	for _, c := range v.Children {
		out = clippedTexts(c, frame, inScroll, out)
	}
	return out
}

// assertPanelFits opens a panel and checks that its frame lies inside the phone viewport and nothing in it is clipped outside a scroll view.
func assertPanelFits(t *testing.T, app *nsgotest.App, state *clientApp, pc panelLayoutCase) {
	t.Helper()
	viewport := core.Bounds{Size: core.Size{Width: phoneW, Height: phoneH}}
	state.closeAllModals()
	app.Advance(time.Second / 30)
	pc.open(state)
	for range 3 {
		app.Advance(time.Second / 30)
	}
	root := app.Find("id:" + pc.root)
	if root == nil {
		t.Errorf("%s: %s did not open", pc.name, pc.root)
		return
	}
	frameView := panelFrameView(root, viewport)
	frame := frameView.WindowFrame()
	if frame.Size.Width <= 0 || frame.Size.Height <= 0 {
		t.Errorf("%s: empty panel frame %v", pc.name, frame)
		return
	}
	if !boundsWithin(viewport, frame, 0.5) {
		t.Errorf("%s: panel frame %v leaves the %vx%v viewport", pc.name, frame, phoneW, phoneH)
	}
	if clipped := clippedTexts(frameView, frame, false, nil); len(clipped) > 0 {
		if len(clipped) > 6 {
			clipped = append(clipped[:6], fmt.Sprintf("… %d more", len(clipped)-6))
		}
		t.Errorf("%s: content clipped outside a scroll view: %v", pc.name, clipped)
	}
}

// Every panel fits a 360x640 dp phone screen: its frame stays inside the viewport and content that does not fit scrolls instead of being clipped.
func TestPanelsFitPhoneViewport(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "phone-panels-room", name: "PocketHero", classIdx: 0, ephemeralSave: true, touchControls: true})
		return node
	}, nsgotest.Size(phoneW, phoneH), nsgotest.NoGPU())
	waitApp(t, app, "the first snapshot", func() bool { return state.hasSnap })
	for _, pc := range gamePanels {
		assertPanelFits(t, app, state, pc)
	}
}

// findScroll returns the first scroll view below v with test id id.
func findScroll(v *nsgotest.View, id string) *nsgotest.View {
	if v.Kind == nsgotest.KindScroll && v.Props.TestID == id {
		return v
	}
	for _, c := range v.Children {
		if s := findScroll(c, id); s != nil {
			return s
		}
	}
	return nil
}

// On a desktop window the phone-safe panel body is exactly as wide as the panel's designed content, so nothing scrolls sideways and the layout is the designed one.
func TestPanelsKeepDesignedWidthOnDesktop(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "desktop-panels-room", name: "DeskHero", classIdx: 0, ephemeralSave: true})
		return node
	}, nsgotest.Size(1440, 900), nsgotest.NoGPU())
	waitApp(t, app, "the first snapshot", func() bool { return state.hasSnap })
	for _, pc := range gamePanels {
		if pc.root == "worldmap-modal" {
			continue
		}
		state.closeAllModals()
		app.Advance(time.Second / 30)
		pc.open(state)
		for range 3 {
			app.Advance(time.Second / 30)
		}
		root := app.Find("id:" + pc.root)
		body := findScroll(root, "panel-scroll")
		if body == nil {
			t.Errorf("%s: no phone-safe scroll body", pc.name)
			continue
		}
		if body.Content.Width > body.Frame.Size.Width+1 {
			t.Errorf("%s: body content %v is wider than the panel body %v on a desktop window", pc.name, body.Content.Width, body.Frame.Size.Width)
		}
		if len(body.Children) == 0 || len(body.Children[0].Children) == 0 {
			continue
		}
		if inner := findScroll(body, ""); inner != nil && inner.Content.Width > inner.Frame.Size.Width+1 {
			t.Errorf("%s: content %v scrolls sideways in a %v wide body on a desktop window", pc.name, inner.Content.Width, inner.Frame.Size.Width)
		}
	}
}
