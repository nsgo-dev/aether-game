// Command client runs the cross-platform 3D Toon MMORPG client built with NSGo
// and NSGo Game. By default it opens maximized into the 3D Character-Select Lobby
// with Chinese GUI; pass -quick to skip the lobby and connect immediately.
package main

import (
	"flag"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	wsURL := flag.String("ws", "", "dedicated server WebSocket URL (empty runs an embedded local authoritative server)")
	room := flag.String("room", "", "optional room tag override: join this tagged room instead of a remote server's open world (the embedded local server defaults to "+localRoomTag+")")
	name := flag.String("name", "旅行者", "character display name")
	classIdx := flag.Uint("class", 2, "character class index (0=Vanguard, 1=Cleric, 2=Arcanist)")
	gender := flag.Uint("gender", 0, "character gender (0=Female, 1=Male)")
	fillBots := flag.Bool("bots", true, "fill missing Tank/Healer/DPS roles with AI companions in local server mode")
	startHub := flag.Bool("hub", false, "start in the safe Sanctuary Hub plaza before entering the Spire Portal")
	quick := flag.Bool("quick", false, "skip the 3D character-select lobby and connect immediately")
	saveDir := flag.String("save-dir", "", "optional character save directory for local mode (defaults to OS user config dir)")
	dbDSN := flag.String("db", "", "optional database DSN (SQLite file path, sqlite://..., or postgres://...; defaults to <save-dir>/aether.db)")
	avatarGLB := flag.String("avatar", "", "optional path to a custom glTF/VRM .glb character model")
	authToken := flag.String("auth-token", "", "optional signed join token for dedicated server login without the account screen (-quick)")
	authURL := flag.String("auth-url", "", "account API base URL (default: the server address's host on port 8445)")
	flag.Parse()

	opts := appOptions{
		wsURL:           *wsURL,
		authURL:         *authURL,
		authToken:       *authToken,
		room:            *room,
		name:            *name,
		classIdx:        uint8(*classIdx),
		gender:          uint8(*gender % 2),
		fillBots:        *fillBots,
		startInHub:      *startHub,
		showLobby:       !*quick,
		startAtLauncher: !*quick,
		saveDir:         *saveDir,
		dbDSN:           *dbDSN,
		avatarPath:      *avatarGLB,
		touchControls:   true,
	}

	// A panic on this goroutine becomes a redacted crash log; panics in the UI are caught by crashGuardedApp's core.Catch.
	var mainStore crashStore
	if dir := nativeCrashDir(opts.saveDir); dir != "" {
		mainStore = dirCrashStore{dir: dir}
	}
	defer recoverMainPanic(mainStore, &opts)

	nsgo.Run(
		func(cx *core.Scope) core.Node { return crashGuardedApp(cx, opts) },
		nsgo.WindowSize(windowWidth, windowHeight),
		nsgo.WindowMaximized(),
		nsgo.WindowTitleBar(core.TitleBarHidden, 0),
		nsgo.WindowConstraints(core.WindowConstraints{MinWidth: 640, MinHeight: 420}),
		nsgo.Appearance(core.AppearanceDark),
	)
}
