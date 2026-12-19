package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func waypointIndex(t *testing.T, id string) int {
	t.Helper()
	for i, wp := range world.Waypoints {
		if wp.ID == id {
			return i
		}
	}
	t.Fatalf("no waypoint %s", id)
	return -1
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// The world map shows every biome by name with its explored share, fogs the cells the character has not explored, lists only discovered waypoints, draws the quest objective areas (the tracked one active), the party members the snapshot places in the open world, and the custom pins.
func TestWorldMapMarkersFromProfileAndSnapshot(t *testing.T) {
	var mask world.ExploreMask
	frost := world.Biomes[world.BiomeDragonfrost]
	mask.Reveal(frost.CenterX, frost.CenterZ, world.ExploreRevealRadius)
	statue := waypointIndex(t, "wp-dragonfrost-statue")
	sw := world.Waypoints[statue]
	mask.Reveal(sw.X, sw.Z, 1)
	windcliff := waypointIndex(t, "wp-windcliff")
	wetStatue := waypointIndex(t, "wp-wetlands-statue")

	areas := []protocol.QuestObjectiveArea{
		{QuestIndex: 2, Objective: 0, X: 12, Z: 10, Radius: 8},
		{QuestIndex: 5, Objective: 1, Tracked: true, X: -150, Z: -140, Radius: 18},
		{QuestIndex: 5, Objective: protocol.QuestObjectiveTurnIn, Tracked: true, X: 200, Z: 200, Radius: 5},
	}
	ext := protocol.ExtSet(nil, protocol.ExtTagExplored, protocol.AppendExplored(nil, mask[:]))
	ext = protocol.ExtSet(ext, protocol.ExtTagQuestObjectives, protocol.AppendQuestObjectives(nil, areas))
	prof := &protocol.ProfileUpdate{
		WaypointMask: 1 | 1<<uint(windcliff),
		Party:        &protocol.PartyView{Members: []protocol.PartyMemberView{{Name: "Me"}, {Name: "Lyra"}, {Name: "Faraway"}}},
		Ext:          ext,
	}
	players := []protocol.PlayerSnapshot{
		{PeerID: 1, Name: "Me", X: 5, Z: 5},
		{PeerID: 2, Name: "Lyra", X: -120, Z: -100},
		{PeerID: 3, Name: "Stranger", X: 30, Z: 30},
	}
	pins := []worldMapPin{{x: 40, z: -60}, {x: -10, z: 90}}
	titles := func(idx int) string { return map[int]string{2: "风车修缮", 5: "雪原密信"}[idx] }
	m := buildWorldMapMarkers(prof, players, 1, 5, 5, pins, titles)

	if !m.hasFog || m.explored != mask {
		t.Fatal("the map must fog by the profile's explored cells")
	}
	if len(m.biomes) != len(world.Biomes) {
		t.Fatalf("%d biome labels, want %d", len(m.biomes), len(world.Biomes))
	}
	for i, b := range m.biomes {
		if b.name != world.Biomes[i].Name || b.total == 0 {
			t.Fatalf("biome label %d = %+v", i, b)
		}
	}
	if m.biomes[world.BiomeDragonfrost].explored == 0 || m.biomes[world.BiomeWetlands].explored != 0 {
		t.Fatalf("explored shares: Dragonfrost %d, Wetlands %d", m.biomes[world.BiomeDragonfrost].explored, m.biomes[world.BiomeWetlands].explored)
	}
	if !containsInt(m.waypoints, 0) || !containsInt(m.waypoints, windcliff) {
		t.Fatal("unlocked waypoints must be shown")
	}
	if !containsInt(m.waypoints, statue) {
		t.Fatal("a waypoint in an explored cell is discovered even before it is unlocked")
	}
	if containsInt(m.waypoints, wetStatue) {
		t.Fatal("a locked waypoint under the fog must stay hidden")
	}
	if len(m.objectives) != len(areas) || m.objectives[1].label != "雪原密信" {
		t.Fatalf("objectives = %+v", m.objectives)
	}
	if m.active != 1 {
		t.Fatalf("active objective %d, want the nearest tracked one (1)", m.active)
	}
	if len(m.party) != 1 || m.party[0].name != "Lyra" || m.party[0].x != -120 {
		t.Fatalf("party markers = %+v, want only Lyra (the local player and strangers are not party markers)", m.party)
	}
	if len(m.pins) != 2 {
		t.Fatalf("pins = %+v", m.pins)
	}

	// An older server without explored cells: no cell fog, every waypoint listed.
	old := buildWorldMapMarkers(&protocol.ProfileUpdate{WaypointMask: 1}, nil, 1, 0, 0, nil, nil)
	if old.hasFog || len(old.waypoints) != len(world.Waypoints) || old.active != -1 {
		t.Fatalf("fallback markers: fog %v, %d waypoints, active %d", old.hasFog, len(old.waypoints), old.active)
	}
}

// The minimap and its compass line point at the nearest objective of a tracked quest, else at the nearest objective.
func TestActiveObjectiveAndCompassLine(t *testing.T) {
	areas := []protocol.QuestObjectiveArea{
		{QuestIndex: 1, X: 10, Z: 0, Radius: 8},
		{QuestIndex: 2, X: 0, Z: -300, Radius: 8, Tracked: true},
		{QuestIndex: 3, X: 0, Z: -100, Radius: 8, Tracked: true},
	}
	if i, ok := activeQuestObjective(areas, 0, 0); !ok || i != 2 {
		t.Fatalf("active = %d, want the nearest tracked objective (2)", i)
	}
	if i, ok := activeQuestObjective(areas[:1], 0, 0); !ok || i != 0 {
		t.Fatalf("active = %d, want the only objective", i)
	}
	if _, ok := activeQuestObjective(nil, 0, 0); ok {
		t.Fatal("no objectives, no active one")
	}
	line := objectiveCompassLine(worldMapObjective{area: areas[2], label: "雪原密信"}, 0, 0)
	if !strings.Contains(line, "雪原密信") || !strings.Contains(line, "北") || !strings.Contains(line, "100 米") {
		t.Fatalf("compass line %q, want the quest, north and 100 m", line)
	}
	if line := objectiveCompassLine(worldMapObjective{area: areas[0]}, 9, 1); !strings.Contains(line, "已到达") {
		t.Fatalf("compass line inside the area = %q", line)
	}
	// Drawing the arrow (far) and the area (near) must not panic on either path.
	ms := &minimapSnapshot{zone: protocol.ZoneHub, players: []minimapEntity{{x: 0, z: 0, isLocal: true}}}
	d := &core.Drawing{}
	drawMinimapObjective(d, 156, 156, ms, 1, false, areas[1])
	drawMinimapObjective(d, 156, 156, ms, 1, true, areas[0])
}

// Custom pins: every click on open map drops one more (up to worldMapMaxPins, oldest dropped first), a click on a pin removes it, and the clear button removes all.
func TestWorldMapKeepsSeveralCustomPins(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{name: "PinHero", room: "pin-room", startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	app.Advance(time.Second / 30)
	defer delete(worldMapPinSets, state)

	at := func(x, z float32) (float32, float32) {
		return state.worldToMapScreen(x, z, worldMapViewportW, worldMapViewportH)
	}
	spots := [][2]float32{{-200, -40}, {-150, 60}, {-100, 160}, {60, -200}, {120, -60}, {160, 100}, {250, 250}}
	for _, s := range spots {
		sx, sy := at(s[0], s[1])
		state.handleWorldMapClick(sx, sy)
	}
	pins := state.worldMapPins()
	if len(pins) != worldMapMaxPins {
		t.Fatalf("%d pins after %d clicks, want %d", len(pins), len(spots), worldMapMaxPins)
	}
	near := func(p worldMapPin, s [2]float32) bool {
		return (p.x-s[0])*(p.x-s[0])+(p.z-s[1])*(p.z-s[1]) < 4
	}
	if near(pins[0], spots[0]) || !near(pins[len(pins)-1], spots[len(spots)-1]) {
		t.Fatalf("pins %+v: the oldest must be dropped and the newest kept last", pins)
	}
	// Clicking the third pin removes only it.
	sx, sy := at(pins[2].x, pins[2].z)
	state.handleWorldMapClick(sx, sy)
	if got := state.worldMapPins(); len(got) != worldMapMaxPins-1 || near(got[2], [2]float32{pins[2].x, pins[2].z}) {
		t.Fatalf("pins after removing one: %+v", got)
	}
	// Clicking the newest pin removes it and the next newest takes its place.
	last := pins[len(pins)-1]
	sx, sy = at(last.x, last.z)
	state.handleWorldMapClick(sx, sy)
	if got := state.worldMapPins(); len(got) != worldMapMaxPins-2 || !state.mapPinActive.Get() || near(got[len(got)-1], [2]float32{last.x, last.z}) {
		t.Fatalf("pins after removing the newest: %+v", got)
	}
	state.clearWorldMapPins()
	if len(state.worldMapPins()) != 0 || state.mapPinActive.Get() {
		t.Fatal("clear must remove every pin")
	}
}

// The live client gets its explored cells and objective areas from the server: right after joining, the town around the spawn is explored and the distant Wetlands are fogged on the world map.
func TestWorldMapFogComesFromTheServer(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{name: "FogHero", room: "fog-room", startInHub: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	var m worldMapMarkers
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if state.hasSnap {
			m = state.currentWorldMapMarkers()
			if m.hasFog && m.explored.Count() > 0 {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !m.hasFog || m.explored.Count() == 0 {
		t.Fatal("the server's explored cells must reach the world map")
	}
	_, peer, x, z := state.localOverworldPlayers()
	if peer == netplay.PeerID(0) {
		t.Fatal("no local player in the open world")
	}
	cx, cz, _ := world.ExploreCellAt(x, z)
	if !m.explored.Has(world.ExploreCellIndex(cx, cz)) {
		t.Fatal("the cell the hero stands in must be explored")
	}
	wet := world.Biomes[world.BiomeWetlands]
	wx, wz, _ := world.ExploreCellAt(wet.CenterX, wet.CenterZ)
	if m.explored.Has(world.ExploreCellIndex(wx, wz)) {
		t.Fatal("the far Wetlands must still be fogged")
	}
}
