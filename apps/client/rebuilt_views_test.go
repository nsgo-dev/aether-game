package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A Dynamic hands its scroll views on to what it builds next, so each tab's needs a name of its own to open at the top.
func TestTabsOpenScrolledToTheTop(t *testing.T) {
	state, app := startSettingsTestApp(t)
	for _, panel := range []struct {
		open     *core.Signal[bool]
		tabs     string
		from, to string
	}{
		{state.realmOpen, "realm-tab-", "realm-scroll-pvp", "realm-scroll-factions"},
		{state.opsOpen, "ops-tab-", "ops-scroll-announce", "ops-scroll-report"},
	} {
		state.closeAllModals()
		panel.open.Set(true)
		app.Advance(time.Second / 30)
		app.ScrollTo("id:"+panel.from, core.Point{Y: 40})
		if y := app.Find("id:" + panel.from).Offset.Y; y <= 0 {
			t.Fatalf("%s did not scroll (offset %v), so the switch proves nothing", panel.from, y)
		}
		app.Press("id:" + panel.tabs + "1")
		app.Advance(time.Second / 30)
		if y := app.Find("id:" + panel.to).Offset.Y; y != 0 {
			t.Errorf("%s opened at offset %v, want 0", panel.to, y)
		}
	}
}

// The focus must not pass from a removed row's button to the next player's, where a second Enter would act on them too.
func TestFocusStaysOffTheNextRowWhenOneIsRemoved(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		state, _ = newApp(cx, appOptions{room: "rows", name: "Rows", ephemeralSave: true, showLobby: true})
		return core.View{Children: []core.Node{state.friendPageList(), state.blockPageList()}}
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}), nsgotest.Size(1280, 800), nsgotest.NoGPU())
	show := func(names ...string) {
		page := protocol.FriendPage{Total: uint16(len(names)), BlockedTotal: uint16(len(names)), Blocked: names}
		for _, n := range names {
			page.Rows = append(page.Rows, protocol.FriendRow{Name: n})
		}
		state.profileSig.Set(&protocol.ProfileUpdate{Ext: []protocol.ExtField{{Tag: protocol.ExtTagFriendPage, Data: protocol.AppendFriendPage(nil, page)}}})
		app.Advance(time.Second / 30)
	}
	for _, button := range []string{"id:friend-del-0", "id:friend-unblock-0"} {
		show("Ada", "Bert")
		for range 30 {
			if app.Find(button).Focused {
				break
			}
			app.Key("Tab")
		}
		if !app.Find(button).Focused {
			t.Fatalf("Tab never reached %s", button)
		}
		show("Bert")
		if app.Find(button).Focused {
			t.Errorf("%s kept the focus after Ada's row went, and is now Bert's", button)
		}
	}
}
