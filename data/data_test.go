package data_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/nsgo-game/pkg/dialogue"
)

func TestLoadEmbeddedData(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load() error: %v", err)
	}
	if len(bundle.Abilities.Abilities) != 18 {
		t.Fatalf("abilities count = %d, want 18 (6 per role)", len(bundle.Abilities.Abilities))
	}
	if len(bundle.Classes.Classes) != 3 {
		t.Fatalf("classes count = %d, want 3", len(bundle.Classes.Classes))
	}
	for _, cls := range bundle.Classes.Classes {
		if len(cls.Skills) != 6 {
			t.Fatalf("class %s skills = %d, want 6", cls.ID, len(cls.Skills))
		}
	}
	for _, reqEffect := range []string{"abyssal-curse", "boss-exposed", "sanctuary-hot", "sanctuary-ward", "elixir-fury-buff", "elixir-aegis-buff", "feast-starlight-buff", "sanctuary-blessing"} {
		if _, ok := bundle.Effects[reqEffect]; !ok {
			t.Fatalf("missing required effect %q in stats.yaml", reqEffect)
		}
	}
	if bundle.Items.Len() < 12 {
		t.Fatalf("items count = %d, want >= 12", bundle.Items.Len())
	}
	if bundle.Recipes == nil || bundle.Recipes.Len() != 11 {
		t.Fatalf("recipes count = %d, want 11", bundle.Recipes.Len())
	}
	if bundle.Loot == nil {
		t.Fatal("expected compiled loot library")
	}
	if len(bundle.Quests.Quests) < 45 {
		t.Fatalf("quests count = %d, want >= 45 across all 5 categories", len(bundle.Quests.Quests))
	}
	var catCounts [5]int
	for _, q := range bundle.Quests.Quests {
		meta, ok := data.QuestCatalogMeta[q.ID]
		if !ok {
			t.Fatalf("quest %q missing from data.QuestCatalogMeta", q.ID)
		}
		catCounts[meta.Category]++
	}
	for cat, wantMin := range [5]int{6, 4, 4, 3, 3} {
		if catCounts[cat] < wantMin {
			t.Fatalf("quest category %d count = %d, want >= %d", cat, catCounts[cat], wantMin)
		}
	}
	if len(bundle.Encounters.Encounters) != data.TotalEncounterCount {
		t.Fatalf("encounters count = %d, want %d (3 five-player dungeons + 3 ten-player raid bosses)", len(bundle.Encounters.Encounters), data.TotalEncounterCount)
	}
	raidCount := 0
	for _, enc := range bundle.Encounters.Encounters {
		if enc.IsRaid {
			raidCount++
			if enc.PartySize != 10 {
				t.Fatalf("raid encounter %q partySize = %d, want 10", enc.ID, enc.PartySize)
			}
		}
	}
	if raidCount != data.RaidBossCount {
		t.Fatalf("raid encounter count = %d, want %d", raidCount, data.RaidBossCount)
	}
	if len(bundle.Talents.Talents) != 18 {
		t.Fatalf("talents count = %d, want 18 (6 per class)", len(bundle.Talents.Talents))
	}
	if len(bundle.Shop.Items) != 23 {
		t.Fatalf("shop items count = %d, want 23", len(bundle.Shop.Items))
	}
	for _, reqItem := range []string{"gem-ruby", "gem-sapphire", "gem-emerald", "gem-topaz", "gem-amethyst", "gem-diamond", "scroll-haste", "potion-purify", "crystal-hearth"} {
		if _, ok := bundle.Items.Item(reqItem); !ok {
			t.Fatalf("missing required item %q in items.yaml", reqItem)
		}
	}
	if bundle.NPCDialogue == nil || !bundle.NPCDialogue.HasNode("Forgemaster") || !bundle.NPCDialogue.HasNode("Merchant") || !bundle.NPCDialogue.HasNode("ClassTrainer") || !bundle.NPCDialogue.HasNode("SanctuaryGuard") {
		t.Fatal("expected parsed npc.yarn dialogue nodes including ClassTrainer and SanctuaryGuard")
	}
	sheet, err := bundle.Stats.NewSheet()
	if err != nil {
		t.Fatalf("NewSheet() error: %v", err)
	}
	if hp := sheet.Value("health"); hp <= 0 {
		t.Fatalf("initial health = %v, want > 0", hp)
	}
}

func TestDialogueAllNPCNodesRunCleanly(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for _, node := range []string{"Forgemaster", "QuestKeeper", "Merchant", "DungeonGuide", "ClassTrainer", "SanctuaryGuard"} {
		r := dialogue.NewRunner(bundle.NPCDialogue, dialogue.Options{})
		st, err := r.Start(node)
		if err != nil {
			t.Fatalf("Start(%s): %v", node, err)
		}
		steps := 0
		for st.Kind == dialogue.StepLine && steps < 10 {
			st, err = r.Continue()
			if err != nil {
				t.Fatalf("Continue(%s): %v", node, err)
			}
			steps++
		}
		if st.Kind != dialogue.StepChoices || len(st.Choices) == 0 {
			t.Fatalf("%s did not reach choices: kind=%v choices=%d", node, st.Kind, len(st.Choices))
		}
		if _, err := r.Choose(0); err != nil {
			t.Fatalf("Choose(0) on %s: %v", node, err)
		}
	}
}
