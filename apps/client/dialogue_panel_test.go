package main

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/dialogue"
)

func TestYarnCommandsMapToServerCommandsOnly(t *testing.T) {
	cases := []struct {
		ev   dialogue.Event
		want []protocol.Command
	}{
		{dialogue.Event{Command: "accept_daily_quests"}, []protocol.Command{{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllDaily}}},
		{dialogue.Event{Command: "accept_world_quests"}, []protocol.Command{{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptAllWorld}}},
		{dialogue.Event{Command: "npc_bless"}, []protocol.Command{{Kind: protocol.CmdTrainerAction, Arg: protocol.TrainerActGrantBlessing}}},
		{dialogue.Event{Command: "enter_dungeon", Args: []string{"1", "2"}}, []protocol.Command{
			{Kind: protocol.CmdSetDifficulty, Arg: 2},
			{Kind: protocol.CmdEnterDungeon, Arg: 1},
		}},
		{dialogue.Event{Command: "enter_dungeon", Args: []string{"x", "2"}}, nil},
		{dialogue.Event{Command: "enter_dungeon", Args: []string{"1"}}, nil},
		// Panel commands only open UI and send nothing.
		{dialogue.Event{Command: "open_npc_quests"}, nil},
		{dialogue.Event{Command: "open_quests"}, nil},
		{dialogue.Event{Command: "open_shop"}, nil},
	}
	for _, c := range cases {
		if got := yarnServerCommands(c.ev); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %v -> %+v, want %+v", c.ev.Command, c.ev.Args, got, c.want)
		}
	}
}

// Every command a Yarn line can run either maps to server commands or is a known UI command; a dialogue never changes the profile on the client.
func TestEveryYarnCommandInTheScriptsIsHandled(t *testing.T) {
	uiOnly := map[string]bool{
		"open_npc_quests": true, "open_bag": true, "open_forge": true, "open_warehouse": true, "open_professions": true,
		"open_pets": true, "open_achievements": true, "open_events": true, "open_quests": true, "open_map": true,
		"open_shop": true, "open_shop_sell": true, "open_talents": true, "open_trainer": true,
	}
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	for lang, script := range map[string]*dialogue.Script{"zh": bundle.NPCDialogue, "en": data.NPCDialogueEN()} {
		for _, node := range script.Nodes() {
			var seen []dialogue.Event
			r := dialogue.NewRunner(script, dialogue.Options{OnCommand: func(ev dialogue.Event) { seen = append(seen, ev) }})
			st, err := r.Start(node)
			if err != nil {
				t.Fatalf("%s Start(%s): %v", lang, node, err)
			}
			for st.Kind == dialogue.StepLine {
				st, _ = r.Continue()
			}
			for i := range st.Choices {
				r := dialogue.NewRunner(script, dialogue.Options{OnCommand: func(ev dialogue.Event) { seen = append(seen, ev) }})
				st, _ := r.Start(node)
				for st.Kind == dialogue.StepLine {
					st, _ = r.Continue()
				}
				_, _ = r.Choose(i)
			}
			for _, ev := range seen {
				if !uiOnly[ev.Command] && yarnServerCommands(ev) == nil {
					t.Errorf("%s node %s runs <<%s>>, which is neither a UI command nor a server command", lang, node, ev.Command)
				}
			}
		}
	}
}

func TestNPCQuestOffersListAcceptsAndTurnInsWithRefCommands(t *testing.T) {
	book := data.QuestBook()
	views := make([]protocol.QuestView, len(book.Quests))
	idxOf := map[string]int{}
	for i, q := range book.Quests {
		views[i] = protocol.QuestView{ID: q.ID, Title: q.Title, State: protocol.QuestStateAvailable}
		idxOf[q.ID] = i
	}
	set := func(id string, st uint8) { views[idxOf[id]].State = st }
	set("main-01-awakening", protocol.QuestStateClaimed)
	set("side-frost-scout", protocol.QuestStateReadyClaim) // given by QuestKeeper, turned in at FrostWarden
	set("daily-wild-patrol", protocol.QuestStateActive)    // QuestKeeper, in progress
	set("daily-treasure-hunt", protocol.QuestStateClaimed) // done for today: not listed
	set("main-03-windcliff", protocol.QuestStateAvailable) // SanctuaryGuard; locked behind main-02

	keeper := map[string]npcQuestOffer{}
	for _, o := range npcQuestOffers(views, "QuestKeeper") {
		keeper[o.ID] = o
	}
	if _, ok := keeper["side-frost-scout"]; ok {
		t.Error("QuestKeeper lists side-frost-scout for turn-in, but FrostWarden takes it")
	}
	if _, ok := keeper["daily-treasure-hunt"]; ok {
		t.Error("a quest already turned in today is listed")
	}
	if o, ok := keeper["daily-wild-patrol"]; !ok {
		t.Error("the giver does not list its quest in progress")
	} else if _, has := o.Command(); has {
		t.Error("a quest in progress offers a button")
	}
	main2 := keeper["main-02-rim-patrol"]
	cmd, ok := main2.Command()
	if !ok || cmd != (protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActAcceptBase, Ref: protocol.QuestRef(idxOf["main-02-rim-patrol"])}) {
		t.Errorf("main-02-rim-patrol accept command = %+v, %v", cmd, ok)
	}

	warden := npcQuestOffers(views, "FrostWarden")
	found := false
	for _, o := range warden {
		if o.ID == "side-frost-scout" {
			found = true
			cmd, ok := o.Command()
			want := protocol.Command{Kind: protocol.CmdQuestAction, Arg: protocol.QuestActClaimBase, Ref: protocol.QuestRef(idxOf["side-frost-scout"])}
			if !o.TurnIn || !ok || cmd != want {
				t.Errorf("FrostWarden turn-in row = %+v, command %+v", o, cmd)
			}
		}
	}
	if !found {
		t.Error("FrostWarden does not list side-frost-scout for turn-in")
	}

	for _, o := range npcQuestOffers(views, "SanctuaryGuard") {
		if o.ID == "main-03-windcliff" {
			if !o.Locked {
				t.Error("main-03-windcliff is not shown as locked before main-02 is turned in")
			}
			if _, ok := o.Command(); ok {
				t.Error("a locked quest offers an accept button")
			}
		}
	}
}

func TestDialogueScriptFollowsTheLocale(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := &clientApp{bundle: bundle}
	defer setCurrentLocale(localeZhCN)
	if a.dialogueScript() != bundle.NPCDialogue {
		t.Fatal("zh-CN does not use npc.yarn")
	}
	if !setCurrentLocale(localeEn) {
		t.Fatal("en locale not registered")
	}
	if a.dialogueScript() != data.NPCDialogueEN() {
		t.Fatal("en does not use npc_en.yarn")
	}
}
