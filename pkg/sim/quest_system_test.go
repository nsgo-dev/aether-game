package sim

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

func findQuestView(qs []protocol.QuestView, id string) (protocol.QuestView, int, bool) {
	for i, q := range qs {
		if q.ID == id {
			return q, i, true
		}
	}
	return protocol.QuestView{}, -1, false
}

// standByNPC places p one metre from the live position of the NPC whose Yarn node is node.
func standByNPC(t *testing.T, w *World, p *playerState, node string) {
	t.Helper()
	for _, npc := range w.townNPCs {
		if npc.def.YarnNode == node {
			p.x, p.z = npc.x+1, npc.z
			return
		}
	}
	t.Fatalf("no live NPC %q", node)
}

func questCmd(base uint8, idx int) protocol.Command {
	return protocol.Command{Kind: protocol.CmdQuestAction, Arg: base, Ref: protocol.QuestRef(idx)}
}

func TestQuestAcceptAndTurnInRequireStandingAtTheNPC(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 961)
	idx := p.profile.QuestIndexByID("side-trainer-visit")
	trainer, _ := world.FindNPCByYarnNode("ClassTrainer")
	trainerIdx := world.NPCIndexByYarnNode("ClassTrainer")

	// Out of range: accept, talk and turn-in are all refused.
	p.x, p.z = trainer.X+world.NPCInteractRadius+2, trainer.Z
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	if st := p.profile.QuestStateOf("side-trainer-visit"); st != protocol.QuestStateAvailable {
		t.Fatalf("quest accepted %.1f m from its giver (state %d)", world.NPCInteractRadius+2, st)
	}
	if notice := w.dirtyProfiles[p.peerID]; !strings.Contains(notice, trainer.Name) {
		t.Fatalf("out-of-range accept notice %q does not name the giver", notice)
	}

	standByNPC(t, w, p, "ClassTrainer")
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	if st := p.profile.QuestStateOf("side-trainer-visit"); st != protocol.QuestStateActive {
		t.Fatalf("accept next to the giver: state %d, want Active", st)
	}

	p.x += world.NPCInteractRadius + 2
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActTalkNPCBase + uint8(trainerIdx)})
	if objs := p.profile.Quests.Objectives("side-trainer-visit"); objs[0].Progress != 0 {
		t.Fatal("talking from out of range advanced the talk objective")
	}
	standByNPC(t, w, p, "ClassTrainer")
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActTalkNPCBase + uint8(trainerIdx)})
	p.profile.OnTrainerService()
	if st := p.profile.QuestStateOf("side-trainer-visit"); st != protocol.QuestStateReadyClaim {
		t.Fatalf("after talk + training: state %d, want ReadyClaim", st)
	}

	p.x += world.NPCInteractRadius + 2
	gold := p.profile.Gold
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActClaimBase, idx))
	if p.profile.QuestStateOf("side-trainer-visit") != protocol.QuestStateReadyClaim || p.profile.Gold != gold {
		t.Fatal("quest turned in out of range of its turn-in NPC")
	}
	standByNPC(t, w, p, "ClassTrainer")
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActClaimBase, idx))
	if p.profile.QuestStateOf("side-trainer-visit") != protocol.QuestStateClaimed || p.profile.Gold <= gold {
		t.Fatalf("turn-in next to the NPC: state %d gold %d->%d", p.profile.QuestStateOf("side-trainer-visit"), gold, p.profile.Gold)
	}
}

func TestQuestTurnInGoesToTheTurnInNPCNotTheGiver(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 962)
	// side-frost-scout is given in town by the Quest Keeper and handed in at the Dragonfrost outpost.
	idx := p.profile.QuestIndexByID("side-frost-scout")
	meta := data.MetaForQuest("side-frost-scout")
	if meta.GiverNPC == meta.TurnInNPC {
		t.Fatalf("side-frost-scout giver and turn-in are both %q", meta.GiverNPC)
	}
	standByNPC(t, w, p, meta.GiverNPC)
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	if p.profile.QuestStateOf("side-frost-scout") != protocol.QuestStateActive {
		t.Fatal("accept at the giver failed")
	}
	def := w.bundle.Quests.Quest("side-frost-scout")
	for _, o := range def.Objectives {
		switch o.Kind {
		case quest.KindReach:
			p.profile.RecordQuestEvent(quest.Reached{Place: o.Target}.Event())
		case quest.KindTalk:
			p.profile.OnTalkNPC(o.Target)
		}
	}
	if p.profile.QuestStateOf("side-frost-scout") != protocol.QuestStateReadyClaim {
		t.Fatalf("side-frost-scout not ready: %d", p.profile.QuestStateOf("side-frost-scout"))
	}
	standByNPC(t, w, p, meta.GiverNPC)
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActClaimBase, idx))
	if p.profile.QuestStateOf("side-frost-scout") != protocol.QuestStateReadyClaim {
		t.Fatal("quest turned in at its giver instead of its turn-in NPC")
	}
	standByNPC(t, w, p, meta.TurnInNPC)
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActClaimBase, idx))
	if p.profile.QuestStateOf("side-frost-scout") != protocol.QuestStateClaimed {
		t.Fatal("turn-in at the turn-in NPC failed")
	}
}

func TestQuestAbandonAndReacceptAndRefAddressing(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 963)
	// A quest past the fixed wire list is addressed by Command.Ref.
	idx := p.profile.QuestIndexByID("side-ranger-supplies")
	if idx < protocol.MaxQuests {
		t.Fatalf("side-ranger-supplies is catalog index %d; the test needs one past %d", idx, protocol.MaxQuests)
	}
	standByNPC(t, w, p, "PlainsRanger")
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	if p.profile.QuestStateOf("side-ranger-supplies") != protocol.QuestStateActive {
		t.Fatal("Ref-addressed accept failed")
	}
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAbandonBase, idx))
	if p.profile.QuestStateOf("side-ranger-supplies") != protocol.QuestStateAvailable {
		t.Fatal("abandon did not return the quest to Available")
	}
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	if p.profile.QuestStateOf("side-ranger-supplies") != protocol.QuestStateActive {
		t.Fatal("re-accept after abandon failed")
	}
	// The legacy Arg-folded index still works for the first MaxQuests quests.
	daily := p.profile.QuestIndexByID("daily-wild-patrol")
	standByNPC(t, w, p, "QuestKeeper")
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptBase + uint8(daily)})
	if p.profile.QuestStateOf("daily-wild-patrol") != protocol.QuestStateActive {
		t.Fatal("legacy index accept failed")
	}
}

func TestQuestBatchAcceptOnlyTakesQuestsFromGiversInRange(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 964)
	p.x, p.z = 300, 300
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllDaily})
	if n := p.profile.ActiveQuestCount(); n != 1 { // the story intro only
		t.Fatalf("batch accept far from every giver: %d active quests, want 1", n)
	}
	standByNPC(t, w, p, "QuestKeeper")
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllDaily})
	for _, q := range w.bundle.Quests.Quests {
		meta := data.MetaForQuest(q.ID)
		if meta.Category != data.QuestCatDaily {
			continue
		}
		active := p.profile.QuestStateOf(q.ID) == protocol.QuestStateActive
		if active != (meta.GiverNPC == "QuestKeeper") {
			t.Errorf("daily %q (giver %s) active=%v after batch accept at the Quest Keeper", q.ID, meta.GiverNPC, active)
		}
	}
}

func TestQuestRefreshFollowsTheServerClock(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 965)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) // a Wednesday
	w.SetClock(func() time.Time { return now })
	p.profile.EnsureQuestCycles(now)
	standByNPC(t, w, p, "QuestKeeper")
	idx := p.profile.QuestIndexByID("daily-wild-patrol")
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	for range 3 {
		p.profile.OnOverworldKillCamp("mob-slime-e1", 1, 20, 30, 1)
	}
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActClaimBase, idx))
	if p.profile.QuestStateOf("daily-wild-patrol") != protocol.QuestStateClaimed {
		t.Fatal("daily turn-in failed")
	}
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActRefreshDaily})
	if p.profile.QuestStateOf("daily-wild-patrol") != protocol.QuestStateClaimed {
		t.Fatal("a same-day refresh reset a turned-in daily")
	}
	now = now.Add(15 * time.Hour) // past 00:00 UTC
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActRefreshDaily})
	if p.profile.QuestStateOf("daily-wild-patrol") != protocol.QuestStateAvailable {
		t.Fatal("the daily did not reset after the server day rolled over")
	}
}

func TestQuestReachObjectivesCompleteAtTheirLocation(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 966)
	idx := p.profile.QuestIndexByID("side-windmill-updraft")
	standByNPC(t, w, p, data.MetaForQuest("side-windmill-updraft").GiverNPC)
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	if p.profile.QuestStateOf("side-windmill-updraft") != protocol.QuestStateActive {
		t.Fatal("accept failed")
	}
	def := w.bundle.Quests.Quest("side-windmill-updraft")
	first := def.Objectives[0]
	x, z, ok := world.QuestLocation(first.Target)
	if !ok {
		t.Fatalf("reach target %q has no location", first.Target)
	}
	p.x, p.z = x+world.QuestReachRadius+3, z
	w.stepQuestLocations(p)
	if objs := p.profile.Quests.Objectives(def.ID); objs[0].Progress != 0 {
		t.Fatal("reach objective counted from outside its radius")
	}
	p.x, p.z = x+world.QuestReachRadius-1, z
	w.stepQuestLocations(p)
	if objs := p.profile.Quests.Objectives(def.ID); objs[0].State != quest.ObjectiveDone {
		t.Fatal("reach objective not completed inside its radius")
	}
	// The hub tick evaluates reach objectives on its own.
	second := def.Objectives[1]
	x, z, _ = world.QuestLocation(second.Target)
	p.x, p.z = x, z
	for range int(questReachInterval*float32(w.tickRate)) + 2 {
		w.stepAchievementsAndStats(w.sortedPeerIDs(), 1/float32(w.tickRate))
	}
	if p.profile.QuestStateOf(def.ID) != protocol.QuestStateReadyClaim {
		t.Fatalf("side-windmill-updraft after both places: state %d, want ReadyClaim", p.profile.QuestStateOf(def.ID))
	}
}

func TestProfileUpdateCarriesQuestsPastTheFixedListInTheExtension(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 967)
	idx := p.profile.QuestIndexByID("side-ranger-supplies")
	standByNPC(t, w, p, "PlainsRanger")
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
	p.profile.RecordQuestEvent(quest.Collected{Item: "wild-meat", Amount: 2}.Event())

	pu := w.buildProfileUpdate(p, "")
	dec, err := protocol.DecodeProfile(protocol.EncodeProfile(pu))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	if len(dec.Quests) != protocol.MaxQuests {
		t.Fatalf("decoded fixed list has %d quests, want %d", len(dec.Quests), protocol.MaxQuests)
	}
	payload, ok := protocol.ExtGet(dec.Ext, protocol.ExtTagQuestProgress)
	if !ok {
		t.Fatal("ProfileUpdate has no ExtTagQuestProgress field")
	}
	entries, err := protocol.DecodeQuestProgress(payload)
	if err != nil {
		t.Fatalf("DecodeQuestProgress: %v", err)
	}
	if want := len(w.bundle.Quests.Quests) - protocol.MaxQuests; len(entries) != want {
		t.Fatalf("extension carries %d quests, want %d", len(entries), want)
	}
	found := false
	for _, e := range entries {
		if int(e.Index) == idx {
			found = true
			if e.State != protocol.QuestStateActive || len(e.Progress) == 0 || e.Progress[0] != 2 {
				t.Fatalf("side-ranger-supplies entry = %+v, want Active with 2 wild meat", e)
			}
		}
	}
	if !found {
		t.Fatal("side-ranger-supplies missing from the extension")
	}
}
