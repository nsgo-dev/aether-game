package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func cellExplored(mask [protocol.ExploredMaskBytes]byte, x, z float32) bool {
	cx, cz, ok := world.ExploreCellAt(x, z)
	m := world.ExploreMask(mask)
	return ok && m.Has(world.ExploreCellIndex(cx, cz))
}

// Walking into a biome explores the map cells around the player on the server; the owning client gets them in its profile update, and they survive logging out and back in on another shard of the same store.
func TestExplorationIsMarkedServerSideAndSurvivesReconnect(t *testing.T) {
	store := progression.NewMemoryStore()
	w, err := NewWorld(4301, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(false)
	w.SetStore(store)
	peer := netplay.PeerID(7)
	if err := w.AddPlayer(peer, "绘图师", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	// The client's view of the explored cells: every update folded in as client.Session does.
	var mask [protocol.ExploredMaskBytes]byte
	var known bool
	merge := func(upd protocol.ProfileUpdate) {
		mask, known = protocol.MergeExplored(mask, known, upd.Ext)
	}
	first, ok := w.DrainProfileUpdates()[peer]
	if !ok {
		t.Fatal("joining must queue a profile update")
	}
	if _, full := protocol.ProfileExplored(first); !full {
		t.Fatal("the first profile update must carry the whole explored mask")
	}
	merge(first)
	frost := world.Biomes[world.BiomeDragonfrost]
	if cellExplored(mask, frost.CenterX, frost.CenterZ) {
		t.Fatal("Dragonfrost must start fogged for a new character")
	}
	w.TeleportPlayerForTest(peer, frost.CenterX, frost.CenterZ)
	w.DrainProfileUpdates()
	for range exploreEveryTicks {
		w.Step()
	}
	p := w.players[peer]
	if p.profile.ExploredCells() == 0 {
		t.Fatal("standing in Dragonfrost explored no cell")
	}
	upd, ok := w.DrainProfileUpdates()[peer]
	if !ok {
		t.Fatal("newly explored cells must queue a profile update for their owner")
	}
	if _, full := protocol.ProfileExplored(upd); full {
		t.Fatal("a few new cells must be sent as an addition, not the whole mask again")
	}
	merge(upd)
	if !known || !cellExplored(mask, frost.CenterX, frost.CenterZ) {
		t.Fatal("the profile update must carry the explored Dragonfrost cell")
	}
	if cellExplored(mask, world.Biomes[world.BiomeWetlands].CenterX, world.Biomes[world.BiomeWetlands].CenterZ) {
		t.Fatal("the unvisited Wetlands must stay fogged")
	}
	if world.ExploreMask(mask) != p.profile.Explored {
		t.Fatal("the client's merged mask must equal the server's")
	}
	// Standing still explores nothing new, so exploration queues nothing more (other systems may still send their own profile updates, which then carry no exploration field).
	cells, sent := p.profile.ExploredCells(), p.explore.sentTick
	for range 3 * DefaultTickRate {
		w.Step()
	}
	if p.profile.ExploredCells() == cells && (p.explore.dirty || p.explore.sentTick != sent) {
		t.Fatal("standing still must not resend the explored cells")
	}
	if again, ok := w.DrainProfileUpdates()[peer]; ok && p.profile.ExploredCells() == cells {
		if _, full := protocol.ExtGet(again.Ext, protocol.ExtTagExplored); full {
			t.Fatal("an update with no new cells must not resend the mask")
		}
		if _, add := protocol.ExtGet(again.Ext, protocol.ExtTagExploredAdd); add {
			t.Fatal("an update with no new cells must not list added cells")
		}
	}

	w.RemovePlayer(peer)
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	w2, err := NewWorld(4302, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w2.SetStartInHub(true)
	w2.SetFillBots(false)
	w2.SetStore(store)
	if err := w2.AddPlayer(peer, "绘图师", 0); err != nil {
		t.Fatalf("AddPlayer after reconnect: %v", err)
	}
	if got, want := w2.players[peer].profile.Explored, p.profile.Explored; got != want {
		t.Fatalf("explored cells after reconnect: %d, want %d", w2.players[peer].profile.ExploredCells(), p.profile.ExploredCells())
	}
	w2.markProfileDirty(peer, "")
	upd2 := w2.DrainProfileUpdates()[peer]
	if mask2, ok := protocol.ProfileExplored(upd2); !ok || !cellExplored(mask2, frost.CenterX, frost.CenterZ) {
		t.Fatal("the first profile update after reconnecting must carry the saved explored cells")
	}
}

// A tracked quest's unfinished objectives with an overworld location are listed with their areas, tracked quests first, and a quest ready to hand in points at its turn-in NPC.
func TestQuestObjectiveAreasListTrackedObjectivesAndTurnIns(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	prof := p.profile
	var located string
	var objIdx int
	var wantX, wantZ float32
	for i, q := range w.bundle.Quests.Quests {
		if data.MetaForQuest(q.ID).Category == data.QuestCatMain || len(q.Requires) > 0 || q.AutoStart {
			continue
		}
		oi := -1
		for j, o := range q.Objectives {
			if x, z, ok := world.QuestLocation(o.Target); ok {
				oi, wantX, wantZ = j, x, z
				break
			}
		}
		if oi < 0 {
			continue
		}
		if _, err := prof.AcceptQuest(i); err != nil {
			continue
		}
		located, objIdx = q.ID, oi
		break
	}
	if located == "" {
		t.Fatal("no startable side quest has an objective with an overworld location")
	}
	delete(prof.TrackedQuests, located)
	if got := w.questObjectiveAreas(p); containsArea(got, located, w) {
		t.Fatalf("an untracked side quest must not be listed: %+v", got)
	}
	prof.TrackedQuests[located] = true
	areas := w.questObjectiveAreas(p)
	if len(areas) == 0 || !areas[0].Tracked {
		t.Fatalf("the tracked quest must be listed first: %+v", areas)
	}
	a := areas[0]
	if w.bundle.Quests.Quests[a.QuestIndex].ID != located || int(a.Objective) != objIdx || a.X != wantX || a.Z != wantZ || a.Radius <= 0 {
		t.Fatalf("first area = %+v, want %s objective %d at (%v, %v)", a, located, objIdx, wantX, wantZ)
	}

	if prof.ReadyQuests == nil {
		prof.ReadyQuests = map[string]bool{}
	}
	prof.ReadyQuests[located] = true
	areas = w.questObjectiveAreas(p)
	if len(areas) == 0 || areas[0].Objective != protocol.QuestObjectiveTurnIn {
		t.Fatalf("a quest ready to hand in must point at its turn-in NPC: %+v", areas)
	}
	nx, nz, _ := world.QuestLocation(data.MetaForQuest(located).TurnInNPC)
	if areas[0].X != nx || areas[0].Z != nz {
		t.Fatalf("turn-in area at (%v, %v), want the NPC at (%v, %v)", areas[0].X, areas[0].Z, nx, nz)
	}
	w.markProfileDirty(p.peerID, "")
	upd := w.DrainProfileUpdates()[p.peerID]
	if wire, ok := protocol.ProfileQuestObjectives(upd); !ok || len(wire) != len(areas) {
		t.Fatalf("the profile update carries %d objective areas (ok %v), want %d", len(wire), ok, len(areas))
	}
	// An unchanged list is not sent again; the client keeps the last one.
	w.markProfileDirty(p.peerID, "")
	if _, ok := protocol.ProfileQuestObjectives(w.DrainProfileUpdates()[p.peerID]); ok {
		t.Fatal("an unchanged objective list must not be resent")
	}
}

func containsArea(areas []protocol.QuestObjectiveArea, id string, w *World) bool {
	for _, a := range areas {
		if w.bundle.Quests.Quests[a.QuestIndex].ID == id {
			return true
		}
	}
	return false
}
