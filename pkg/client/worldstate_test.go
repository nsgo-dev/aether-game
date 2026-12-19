package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// The server sends the explored mask whole once, then only added cells, and the objective list only when it changes; every profile the session hands out still carries the full mask and the latest list.
func TestSessionKeepsTheWorldMapStateBetweenChanges(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Room: "map", Name: "Cartographer"})
	defer sess.Close()
	send := func(ext []protocol.ExtField) protocol.ProfileUpdate {
		t.Helper()
		if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeProfile(protocol.ProfileUpdate{Level: 3, Ext: ext})); err != nil {
			t.Fatal(err)
		}
		sess.Poll()
		prof, ok := sess.Profile()
		if !ok {
			t.Fatal("no profile")
		}
		return prof
	}
	has := func(mask [protocol.ExploredMaskBytes]byte, cell int) bool { return mask[cell>>3]&(1<<(cell&7)) != 0 }

	var full [protocol.ExploredMaskBytes]byte
	full[0] = 0b101 // cells 0 and 2
	areas := []protocol.QuestObjectiveArea{{QuestIndex: 4, Objective: 0, Tracked: true, X: 10, Z: -20, Radius: 8}}
	ext := protocol.ExtSet(nil, protocol.ExtTagExplored, protocol.AppendExplored(nil, full[:]))
	ext = protocol.ExtSet(ext, protocol.ExtTagQuestObjectives, protocol.AppendQuestObjectives(nil, areas))
	prof := send(ext)
	mask, ok := protocol.ProfileExplored(prof)
	if !ok || !has(mask, 0) || !has(mask, 2) || has(mask, 1) {
		t.Fatalf("mask after the first update: %v (ok %v)", mask[:2], ok)
	}

	prof = send(protocol.ExtSet(nil, protocol.ExtTagExploredAdd, protocol.AppendExploredAdd(nil, []uint16{1, 700})))
	mask, ok = protocol.ProfileExplored(prof)
	if !ok || !has(mask, 0) || !has(mask, 1) || !has(mask, 2) || !has(mask, 700) {
		t.Fatal("added cells must join the known mask")
	}
	if got, ok := protocol.ProfileQuestObjectives(prof); !ok || len(got) != 1 || got[0] != areas[0] {
		t.Fatalf("an update without objectives must keep the last list, got %+v (ok %v)", got, ok)
	}

	prof = send(nil)
	if mask2, ok := protocol.ProfileExplored(prof); !ok || mask2 != mask {
		t.Fatal("an update without exploration fields must keep the known mask")
	}
	prof = send(protocol.ExtSet(nil, protocol.ExtTagQuestObjectives, protocol.AppendQuestObjectives(nil, nil)))
	if got, ok := protocol.ProfileQuestObjectives(prof); !ok || len(got) != 0 {
		t.Fatalf("an empty objective list must replace the old one, got %+v", got)
	}
}

// A server that never sends exploration leaves the profile without a mask, so the map falls back to its obelisk fog.
func TestSessionWithoutExplorationReportsNoMask(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Room: "old", Name: "Elder"})
	defer sess.Close()
	if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeProfile(protocol.ProfileUpdate{Level: 1, Ext: protocol.ExtSet(nil, protocol.ExtTagExploredAdd, protocol.AppendExploredAdd(nil, []uint16{3}))})); err != nil {
		t.Fatal(err)
	}
	sess.Poll()
	prof, _ := sess.Profile()
	if _, ok := protocol.ProfileExplored(prof); ok {
		t.Fatal("cells added to an unknown mask must not invent one")
	}
}
