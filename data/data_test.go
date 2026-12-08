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
	if len(bundle.Abilities.Abilities) < 4 {
		t.Fatalf("abilities count = %d, want >= 4", len(bundle.Abilities.Abilities))
	}
	if len(bundle.Classes.Classes) != 3 {
		t.Fatalf("classes count = %d, want 3", len(bundle.Classes.Classes))
	}
	sheet, err := bundle.Stats.NewSheet()
	if err != nil {
		t.Fatalf("NewSheet() error: %v", err)
	}
	if hp := sheet.Value("health"); hp <= 0 {
		t.Fatalf("initial health = %v, want > 0", hp)
	}
}
