package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A boss victory must not grant client-side currency: the crystal balance only follows the server's Economy view, and the victory edge fires once per win.
func TestBossVictoryGrantsNoLocalCrystals(t *testing.T) {
	var state *clientApp
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "VictoryHero",
			room:          "victory-reward-room",
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	before := state.crystals.Get()
	kills := state.achBossKills
	snap := protocol.Snapshot{EncounterState: protocol.EncounterVictory}
	state.trackVictoryEdge(snap)
	state.trackVictoryEdge(snap)
	if got := state.crystals.Get(); got != before {
		t.Fatalf("a boss victory must not change the local crystal balance: %d -> %d", before, got)
	}
	if state.achBossKills != kills+1 {
		t.Fatalf("the victory edge must count once per win, kills %d -> %d", kills, state.achBossKills)
	}
	for _, m := range state.localSysChat {
		if strings.Contains(m.text, "星辉结晶 ×40") {
			t.Fatal("the client must not announce a reward the server never granted")
		}
	}
}
