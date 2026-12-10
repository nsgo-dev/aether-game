package sim_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func findQuestView(qs []protocol.QuestView, id string) (protocol.QuestView, int, bool) {
	for i, q := range qs {
		if q.ID == id {
			return q, i, true
		}
	}
	return protocol.QuestView{}, -1, false
}

func TestSimQuestSystemCommandsAndGameplayTriggers(t *testing.T) {
	w, err := sim.NewWorld(1, 30)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "QuestRunner", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.Step()
	updates := w.DrainProfileUpdates()
	prof, ok := updates[peer]
	if !ok {
		t.Fatal("expected initial ProfileUpdate")
	}
	if len(prof.Quests) != 20 {
		t.Fatalf("ProfileUpdate.Quests = %d, want 20", len(prof.Quests))
	}

	// Verify Side Quest end-to-end via CmdQuestAction + NPC talk + Trainer Blessing -> Claim!
	sideQ, sideIdx, ok := findQuestView(prof.Quests, "side-trainer-visit")
	if !ok || sideQ.State != protocol.QuestStateAvailable {
		t.Fatalf("side-trainer-visit = (%+v, ok=%v), want Available", sideQ, ok)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptBase + uint8(sideIdx)})
	// TownNPCs[4] is ClassTrainer
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActTalkNPCBase + 4})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActGrantBlessing})
	updates = w.DrainProfileUpdates()
	prof = updates[peer]
	sideQ, _, _ = findQuestView(prof.Quests, "side-trainer-visit")
	if sideQ.State != protocol.QuestStateReadyClaim {
		t.Fatalf("side-trainer-visit after talk+blessing = %d, want ReadyClaim (summary=%q)", sideQ.State, sideQ.Summary)
	}
	goldBefore := prof.Gold
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActClaimBase + uint8(sideIdx)})
	updates = w.DrainProfileUpdates()
	prof = updates[peer]
	sideQ, _, _ = findQuestView(prof.Quests, "side-trainer-visit")
	if sideQ.State != protocol.QuestStateClaimed || !sideQ.Completed || prof.Gold <= goldBefore {
		t.Fatalf("expected claimed side quest + gold gain: q=%+v gold=%d->%d", sideQ, goldBefore, prof.Gold)
	}

	// Verify batch Accept All Daily, Track Toggle, Abandon, and Daily/Weekly Refresh!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllDaily})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllWeekly})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllWorld})
	prof = w.DrainProfileUpdates()[peer]

	activeDaily := 0
	activeWeekly := 0
	activeWorld := 0
	for _, q := range prof.Quests {
		if q.State != protocol.QuestStateActive {
			continue
		}
		switch data.QuestCategory(q.Category) {
		case data.QuestCatDaily:
			activeDaily++
		case data.QuestCatWeekly:
			activeWeekly++
		case data.QuestCatWorld:
			activeWorld++
		}
	}
	if activeDaily != 4 || activeWeekly != 3 || activeWorld != 3 {
		t.Fatalf("active counts = daily:%d weekly:%d world:%d, want 4/3/3", activeDaily, activeWeekly, activeWorld)
	}

	// Track toggle + abandon a daily quest
	dq, dqIdx, _ := findQuestView(prof.Quests, "daily-social-bond")
	wasTracked := dq.Tracked
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActTrackBase + uint8(dqIdx)})
	prof = w.DrainProfileUpdates()[peer]
	dq, _, _ = findQuestView(prof.Quests, "daily-social-bond")
	if dq.Tracked == wasTracked {
		t.Fatalf("expected Track toggle to flip tracked state (was %v)", wasTracked)
	}
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAbandonBase + uint8(dqIdx)})
	prof = w.DrainProfileUpdates()[peer]
	dq, _, _ = findQuestView(prof.Quests, "daily-social-bond")
	if dq.State != protocol.QuestStateAvailable {
		t.Fatalf("expected abandoned daily to be Available, got %d", dq.State)
	}

	// Refresh daily & weekly resets all to Available
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActRefreshDaily})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActRefreshWeekly})
	prof = w.DrainProfileUpdates()[peer]
	for _, q := range prof.Quests {
		cat := data.QuestCategory(q.Category)
		if (cat == data.QuestCatDaily || cat == data.QuestCatWeekly) && q.State != protocol.QuestStateAvailable {
			t.Fatalf("expected refreshed %s to be Available, got %d", q.ID, q.State)
		}
	}
}
