package data_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
)

func TestLoadEmbeddedData(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load() error: %v", err)
	}
	if len(bundle.Abilities.Abilities) != 12 {
		t.Fatalf("abilities count = %d, want 12 (4 per role)", len(bundle.Abilities.Abilities))
	}
	if len(bundle.Classes.Classes) != 3 {
		t.Fatalf("classes count = %d, want 3", len(bundle.Classes.Classes))
	}
	for _, cls := range bundle.Classes.Classes {
		if len(cls.Skills) != 4 {
			t.Fatalf("class %s skills = %d, want 4", cls.ID, len(cls.Skills))
		}
	}
	for _, reqEffect := range []string{"abyssal-curse", "boss-exposed", "sanctuary-hot", "sanctuary-ward"} {
		if _, ok := bundle.Effects[reqEffect]; !ok {
			t.Fatalf("missing required effect %q in stats.yaml", reqEffect)
		}
	}
	if bundle.Items.Len() < 9 {
		t.Fatalf("items count = %d, want >= 9", bundle.Items.Len())
	}
	if bundle.Recipes == nil || bundle.Recipes.Len() != 3 {
		t.Fatalf("recipes count = %d, want 3", bundle.Recipes.Len())
	}
	if bundle.Loot == nil {
		t.Fatal("expected compiled loot library")
	}
	if len(bundle.Quests.Quests) != 4 {
		t.Fatalf("quests count = %d, want 4", len(bundle.Quests.Quests))
	}
	if len(bundle.Encounters.Encounters) != 2 {
		t.Fatalf("encounters count = %d, want 2", len(bundle.Encounters.Encounters))
	}
	sheet, err := bundle.Stats.NewSheet()
	if err != nil {
		t.Fatalf("NewSheet() error: %v", err)
	}
	if hp := sheet.Value("health"); hp <= 0 {
		t.Fatalf("initial health = %v, want > 0", hp)
	}
}
