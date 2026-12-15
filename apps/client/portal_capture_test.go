//go:build !js

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestDistrictPortalViews(t *testing.T) {
	dir := os.Getenv("AETHER_PORTAL_DIR")
	if dir == "" {
		t.Skip("set AETHER_PORTAL_DIR for district portal screenshots")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	restoreGlobals(t)
	var state *clientApp
	var ui *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ui = cx
		var node core.Node
		state, node = newApp(cx, appOptions{room: "district-preview", name: "旅行者", classIdx: 0, fillBots: true, startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760))
	waitApp(t, app, "hub", func() bool { return state.hasSnap && app.Exists("id:hud-player-frame") })
	shot := func(name string, yaw, dist float32) {
		ui.Post(func() {
			state.camYaw = yaw
			state.camDist = dist
			state.camPitch = .22
		})
		for range 6 {
			app.Advance(time.Second / 30)
		}
		if state.session == nil {
			t.Fatalf("%s: %s", name, state.lobbyError.Get())
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), app.CapturePNG(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	shot("plaza", 1.22, 9.5)
	shot("west", 1.68, 7)
	for i := world.FirstDistrict; i < len(world.FastTravelSpots); i++ {
		if err := state.session.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + uint8(i)}); err != nil {
			t.Fatal(err)
		}
		dest := world.FastTravelSpots[i]
		waitApp(t, app, dest.Name, func() bool {
			x, _, z, ok := state.localHeroPos()
			return ok && (x-dest.X)*(x-dest.X)+(z-dest.Z)*(z-dest.Z) < 1
		})
		shot(dest.ID, -2.48, 7)
	}
}
