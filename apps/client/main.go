// Command client runs the cross-platform 3D Toon MMORPG client built with NSGo
// and NSGo Game. By default it starts an embedded in-process authoritative
// server over netplay loopback with AI trinity companions so `go tool nsgo dev`
// launches straight into a 3-role dungeon encounter; pass -ws to connect to a
// dedicated server instead.
package main

import (
	"flag"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	wsURL := flag.String("ws", "", "dedicated server WebSocket URL (empty runs an embedded local authoritative server)")
	room := flag.String("room", "spire-01", "dungeon room tag to join")
	name := flag.String("name", "Traveler", "character display name")
	classIdx := flag.Uint("class", 2, "character class index (0=Vanguard, 1=Cleric, 2=Arcanist)")
	fillBots := flag.Bool("bots", true, "fill missing Tank/Healer/DPS roles with AI companions in local server mode")
	startHub := flag.Bool("hub", false, "start in the safe Sanctuary Hub plaza before entering the Spire Portal")
	flag.Parse()

	opts := appOptions{
		wsURL:      *wsURL,
		room:       *room,
		name:       *name,
		classIdx:   uint8(*classIdx),
		fillBots:   *fillBots,
		startInHub: *startHub,
	}

	nsgo.Run(
		func(cx *core.Scope) core.Node {
			_, node := newApp(cx, opts)
			return node
		},
		nsgo.WindowSize(windowWidth, windowHeight),
		nsgo.WindowConstraints(core.WindowConstraints{MinWidth: 640, MinHeight: 420}),
		nsgo.Appearance(core.AppearanceDark),
	)
}
